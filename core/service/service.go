package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/git-slate/git-slate/core/adopt"
	"github.com/git-slate/git-slate/core/checkhost"
	"github.com/git-slate/git-slate/core/config"
	"github.com/git-slate/git-slate/core/doctor"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/gitx"
	"github.com/git-slate/git-slate/core/i18n"
	"github.com/git-slate/git-slate/core/redact"
	"github.com/git-slate/git-slate/core/release"
	"github.com/git-slate/git-slate/core/remote"
	"github.com/git-slate/git-slate/core/state"
	"github.com/git-slate/git-slate/core/version"
)

// EventKind enumerates all events streamed from core/service to CLI and GUI.
type EventKind string

const (
	EventProbeStart   EventKind = "probe_start"
	EventProbeResult  EventKind = "probe_result"
	EventProbeSummary EventKind = "probe_summary"
	EventStepStart    EventKind = "step_start"
	EventLog          EventKind = "log"
	EventPrompt       EventKind = "prompt"
	EventTargetDone   EventKind = "target_done"
	EventSummary      EventKind = "summary"
)

// Event is the single unified event envelope subscribed by CLI and GUI.
type Event struct {
	Timestamp   time.Time          `json:"timestamp"`
	Kind        EventKind          `json:"kind"`
	Target      string             `json:"target,omitempty"`
	Network     string             `json:"network,omitempty"`
	Step        string             `json:"step,omitempty"`
	Cancellable bool               `json:"cancellable"`
	Message     string             `json:"message,omitempty"`
	Payload     any                `json:"payload,omitempty"`
	Error       *slateerr.SlateError `json:"error,omitempty"`
}

// PromptRequest is emitted by core/service when user confirmation is required.
type PromptRequest struct {
	Kind           string   `json:"kind"` // confirm_release | break_lock | confirm_rollback | confirm_adopt
	Title          string   `json:"title"`
	Message        string   `json:"message"`
	Details        []string `json:"details,omitempty"`
	RequireEnvName string   `json:"require_env_name,omitempty"` // For break_lock in GUI
	Danger         bool     `json:"danger"`
}

// PromptResponse carries the user's decision back to core/service.
type PromptResponse struct {
	Approved bool   `json:"approved"`
	Input    string `json:"input,omitempty"`
}

// Interaction connects CLI or GUI to core/service.
type Interaction interface {
	Emit(ev Event)
	Prompt(ctx context.Context, req PromptRequest) (PromptResponse, error)
}

// NopInteraction discards events and declines prompts (safe default).
type NopInteraction struct{}

func (NopInteraction) Emit(Event) {}
func (NopInteraction) Prompt(context.Context, PromptRequest) (PromptResponse, error) {
	return PromptResponse{Approved: false}, nil
}

// Service is the sole public entry point for CLI and GUI.
type Service struct {
	WorkDir       string
	ConfigPath    string
	CachePath     string
	RunnerFactory func(defaultIdentity string) remote.Runner
}

// New creates a Service rooted at workDir.
func New(workDir, configPath string) *Service {
	return &Service{
		WorkDir:    workDir,
		ConfigPath: configPath,
		RunnerFactory: func(defaultIdentity string) remote.Runner {
			return remote.NewSSHRunner(defaultIdentity)
		},
	}
}

func (s *Service) git() *gitx.Client {
	return gitx.NewClient(s.WorkDir)
}

func (s *Service) loadConfigs(ctx context.Context) (*config.RepoConfig, *config.UserConfig, remote.Runner, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, nil, nil, err
	}
	root, err := s.git().RepoRoot(ctx)
	if err != nil {
		return nil, userCfg, nil, err
	}
	cfgPath := s.ConfigPath
	if cfgPath == "" && s.WorkDir != "" {
		candidate := s.WorkDir + string(os.PathSeparator) + config.RepoConfigFileName
		if _, statErr := os.Stat(candidate); statErr == nil {
			cfgPath = candidate
		}
	}
	repoCfg, _, err := config.LoadRepoConfig(root, cfgPath)
	if err != nil {
		return nil, userCfg, nil, err
	}
	runner := s.RunnerFactory(userCfg.IdentityFile)
	return repoCfg, userCfg, runner, nil
}

// InitConfig creates a starter git-slate.toml in WorkDir (or repo root if WorkDir is empty).
func (s *Service) InitConfig(ctx context.Context, force bool) (string, error) {
	dir := s.WorkDir
	if dir == "" {
		if root, err := s.git().RepoRoot(ctx); err == nil {
			dir = root
		} else {
			dir, _ = os.Getwd()
		}
	}
	return config.WriteTemplate(dir, force)
}

// SetupHostRequest configures `setup-host`.
type SetupHostRequest struct {
	Env        string
	Target     string
	PubKeyPath string
	PubKeyRaw  string
	FromCIDR   string
}

// SetupHost idempotently installs the provided public key (with restrict and optional from=) and creates base directories.
func (s *Service) SetupHost(ctx context.Context, req SetupHostRequest, io Interaction) error {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, _, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return err
	}
	_, _, target, err := repoCfg.FindTarget(req.Env, req.Target)
	if err != nil {
		return err
	}

	pubKey := strings.TrimSpace(req.PubKeyRaw)
	if pubKey == "" && req.PubKeyPath != "" {
		raw, err := os.ReadFile(req.PubKeyPath)
		if err != nil {
			return slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
				"读取公钥文件失败", err.Error(), "请确认公钥路径正确（应为 .pub 文件）", err)
		}
		pubKey = strings.TrimSpace(string(raw))
	}
	if pubKey != "" {
		if strings.ContainsAny(pubKey, "\r\n") || !(strings.HasPrefix(pubKey, "ssh-") || strings.HasPrefix(pubKey, "ecdsa-")) {
			return slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
				"公钥格式无效", "请提供单行 OpenSSH 公钥（如 ssh-ed25519 ...），切勿传入私钥", "", nil)
		}
	}

	io.Emit(Event{Timestamp: time.Now(), Kind: EventStepStart, Target: target.Name, Step: "setup_host", Cancellable: true, Message: "初始化交付机目录与公钥"})
	script := remote.BuildSetupHostScript(target.Base, pubKey, req.FromCIDR)
	res, err := runner.Exec(ctx, *target, script, nil)
	if err != nil {
		return slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"初始化交付机失败", res.Stderr, "请确认当前本机 SSH 可登录该机器", err)
	}
	io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Target: target.Name, Message: "交付机初始化完成"})
	return nil
}

// ReleaseRequest controls a release invocation.
type ReleaseRequest struct {
	Env         string
	Tag         string
	Targets     []string
	Group       string
	Network     string
	OnlyFailed  bool
	OnlyPending bool
	Parallel    int
	BreakLock   bool
	Yes         bool
}

// Release runs the full reachability-aware release pipeline.
func (s *Service) Release(ctx context.Context, req ReleaseRequest, io Interaction) (*release.ReleaseSummary, error) {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, userCfg, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return nil, err
	}
	eng := &release.Engine{
		Git:     s.git(),
		Runner:  runner,
		RepoCfg: repoCfg,
		UserCfg: userCfg,
	}
	opts := release.ReleaseOptions{
		EnvName:      req.Env,
		Tag:          req.Tag,
		Targets:      req.Targets,
		Group:        req.Group,
		Network:      req.Network,
		OnlyFailed:   req.OnlyFailed,
		OnlyPending:  req.OnlyPending,
		Parallel:     req.Parallel,
		BreakLock:    req.BreakLock,
		Yes:          req.Yes,
		ProbeTimeout: 5 * time.Second,
		CachePath:    s.CachePath,
	}
	cb := release.Callbacks{
		OnProbeStart: func(total int) {
			io.Emit(Event{Timestamp: time.Now(), Kind: EventProbeStart, Cancellable: true, Message: fmt.Sprintf("正在并行探测 %d 台机器可达性...", total)})
		},
		OnProbeResult: func(res remote.ProbeResult) {
			io.Emit(Event{Timestamp: time.Now(), Kind: EventProbeResult, Target: res.Target.Name, Network: res.Target.Network, Cancellable: true, Payload: res})
		},
		OnProbeSummary: func(willDeploy, skipped, authFail []remote.ProbeResult) {
			io.Emit(Event{
				Timestamp: time.Now(), Kind: EventProbeSummary, Cancellable: true,
				Payload: map[string]any{
					"will_deploy":         willDeploy,
					"skipped_unreachable": skipped,
					"auth_failed":         authFail,
				},
			})
		},
		OnStep: func(target, step string, cancellable bool, msg string) {
			io.Emit(Event{Timestamp: time.Now(), Kind: EventStepStart, Target: target, Step: step, Cancellable: cancellable, Message: msg})
		},
		OnLog: func(target, line string) {
			io.Emit(Event{Timestamp: time.Now(), Kind: EventLog, Target: target, Message: redact.Text(line)})
		},
		OnTargetDone: func(rep release.TargetReport) {
			io.Emit(Event{Timestamp: time.Now(), Kind: EventTargetDone, Target: rep.Target, Network: rep.Network, Payload: rep})
		},
		ConfirmRelease: func(c context.Context, willDeploy, skipped, authFail []remote.ProbeResult) (bool, error) {
			var details []string
			for _, w := range willDeploy {
				details = append(details, fmt.Sprintf("[将发布] %s (%s, 网络: %s)", w.Target.Name, w.Target.SSH, w.Target.Network))
			}
			for _, sk := range skipped {
				details = append(details, fmt.Sprintf("[不可达跳过] %s (网络: %s — 连接该网络后可补发)", sk.Target.Name, sk.Target.Network))
			}
			for _, af := range authFail {
				details = append(details, fmt.Sprintf("[认证失败] %s (%s)", af.Target.Name, af.Reason))
			}
			resp, err := io.Prompt(c, PromptRequest{
				Kind:    "confirm_release",
				Title:   fmt.Sprintf("确认发布 %s 到环境 %s", req.Tag, req.Env),
				Message: fmt.Sprintf("将发布 %d 台可达机器，跳过 %d 台不可达机器", len(willDeploy), len(skipped)),
				Details: details,
			})
			return resp.Approved, err
		},
		ConfirmBreak: func(c context.Context, envName, targetName, lockDetail string) (bool, error) {
			resp, err := io.Prompt(c, PromptRequest{
				Kind:           "break_lock",
				Title:          "确认强制解除远端发布锁",
				Message:        fmt.Sprintf("机器 %s 存在未释放的锁：%s", targetName, lockDetail),
				RequireEnvName: envName,
				Danger:         true,
			})
			return resp.Approved, err
		},
	}

	sum, err := eng.Execute(ctx, opts, cb)
	if sum != nil {
		io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Payload: sum})
	}
	return sum, err
}

// TargetStatus summarizes the live or cached status of one target.
type TargetStatus struct {
	Env          string              `json:"env"`
	Target       string              `json:"target"`
	Network      string              `json:"network,omitempty"`
	Group        string              `json:"group,omitempty"`
	Reachability remote.Reachability `json:"reachability"`
	Current      string              `json:"current"`                // live release dir or cached tag or "未知"
	Stale        bool                `json:"stale"`                  // true when showing cached state for unreachable host
	CachedAt     string              `json:"cached_at,omitempty"`
	LastPublisher string             `json:"last_publisher,omitempty"`
	LastTime     string              `json:"last_time,omitempty"`
	Drift        []string            `json:"drift,omitempty"`
	AuthError    string              `json:"auth_error,omitempty"`
}

// StatusResult aggregates statuses across environments.
type StatusResult struct {
	ReachableNetworks []string       `json:"reachable_networks"`
	Targets           []TargetStatus `json:"targets"`
}

// Status probes targets in parallel, reads live state from reachable hosts,
// and shows cached last-known state (marked "非实时") for unreachable hosts.
func (s *Service) Status(ctx context.Context, envFilter string, io Interaction) (*StatusResult, error) {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, _, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return nil, err
	}
	cache, _ := state.LoadStatusCache(s.CachePath)

	type targetWithEnv struct {
		env string
		t   config.Target
	}
	var all []targetWithEnv
	var flatTargets []config.Target
	for eName, env := range repoCfg.Environments {
		if envFilter != "" && eName != envFilter {
			continue
		}
		for _, t := range env.Targets {
			all = append(all, targetWithEnv{env: eName, t: t})
			flatTargets = append(flatTargets, t)
		}
	}
	if len(all) == 0 {
		return nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"未找到匹配的环境或机器", "", "", nil)
	}

	io.Emit(Event{Timestamp: time.Now(), Kind: EventProbeStart, Cancellable: true, Message: fmt.Sprintf("正在并行探测 %d 台机器...", len(flatTargets))})
	probes := remote.ProbeAll(ctx, runner, flatTargets, 5*time.Second)

	res := &StatusResult{
		ReachableNetworks: []string{},
		Targets:           []TargetStatus{},
	}
	netSeen := make(map[string]bool)

	for i, item := range all {
		p := probes[i]
		io.Emit(Event{Timestamp: time.Now(), Kind: EventProbeResult, Target: item.t.Name, Network: item.t.Network, Payload: p})

		ts := TargetStatus{
			Env:          item.env,
			Target:       item.t.Name,
			Network:      item.t.Network,
			Group:        item.t.Group,
			Reachability: p.Status,
		}
		key := state.CacheKey(item.env, item.t.Name, item.t.SSH, item.t.Base)

		switch p.Status {
		case remote.Reachable:
			if item.t.Network != "" && !netSeen[item.t.Network] {
				netSeen[item.t.Network] = true
				res.ReachableNetworks = append(res.ReachableNetworks, item.t.Network)
			}
			hs, err := remote.ReadHostState(ctx, runner, item.t)
			if err != nil {
				ts.Current = "读取失败"
				ts.Drift = append(ts.Drift, err.Error())
			} else {
				if hs.CurrentName == "" {
					ts.Current = "未部署"
				} else {
					ts.Current = hs.CurrentName
					// Verify current symlink points inside releases/
					foundInReleases := false
					for _, r := range hs.Releases {
						if r == hs.CurrentName {
							foundInReleases = true
							break
						}
					}
					if !foundInReleases {
						ts.Drift = append(ts.Drift, "current 指向不在 releases/ 目录中")
					}
				}
				if len(hs.History) > 0 {
					last := hs.History[len(hs.History)-1]
					ts.LastPublisher = last.Publisher
					ts.LastTime = last.Time
					if cache != nil && hs.CurrentName != "" {
						cache.Set(key, state.CachedStatus{
							Target:  item.t.Name,
							Env:     item.env,
							Network: item.t.Network,
							Tag:     last.Tag,
							SHA:     last.SHA,
						})
					}
				}
			}

		case remote.AuthFailed:
			ts.Current = "认证失败"
			ts.AuthError = p.Reason

		case remote.Unreachable:
			ts.Stale = true
			if cached, ok := cache.Get(key); ok {
				ts.Current = fmt.Sprintf("%s-%s", cached.Tag, cached.SHA)
				ts.CachedAt = cached.UpdatedAt
			} else {
				ts.Current = "未知"
			}
		}
		res.Targets = append(res.Targets, ts)
	}

	if cache != nil {
		_ = cache.Save()
	}
	io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Payload: res})
	return res, nil
}

// Log reads .git-slate/history.log from a single target.
func (s *Service) Log(ctx context.Context, envName, targetName string) ([]state.HistoryRecord, error) {
	repoCfg, _, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return nil, err
	}
	_, _, target, err := repoCfg.FindTarget(envName, targetName)
	if err != nil {
		return nil, err
	}
	p := runner.Probe(ctx, *target, 5*time.Second)
	if p.Status == remote.AuthFailed {
		return nil, slateerr.New(slateerr.CodeNetAuthFailed, slateerr.ExitNetworkOrRemote,
			"SSH 认证失败", p.Reason, "请检查本机 SSH 密钥与目标机 authorized_keys", nil)
	}
	if p.Status == remote.Unreachable {
		return nil, slateerr.New(slateerr.CodeNetUnreachable, slateerr.ExitNetworkOrRemote,
			"目标机器当前不可达", p.Reason, "请确认已连接对应内网/VPN", nil)
	}
	hs, err := remote.ReadHostState(ctx, runner, *target)
	if err != nil {
		return nil, err
	}
	return hs.History, nil
}

// RollbackRequest controls rollback on a single target.
type RollbackRequest struct {
	Env        string
	Target     string
	ReleaseTag string // optional; empty means previous retained release
	Yes        bool
}

// Rollback switches current back to a retained release directory, restarts, and runs healthcheck.
func (s *Service) Rollback(ctx context.Context, req RollbackRequest, io Interaction) error {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, userCfg, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return err
	}
	envName, env, target, err := repoCfg.FindTarget(req.Env, req.Target)
	if err != nil {
		return err
	}
	publisher, err := release.ResolvePublisher(ctx, s.git(), userCfg)
	if err != nil {
		return err
	}
	p := runner.Probe(ctx, *target, 5*time.Second)
	if p.Status != remote.Reachable {
		return slateerr.New(slateerr.CodeNetUnreachable, slateerr.ExitNetworkOrRemote,
			"目标机器不可达，无法回滚", p.Reason, "请确认已连接对应内网/VPN", nil)
	}

	hs, err := remote.ReadHostState(ctx, runner, *target)
	if err != nil {
		return err
	}
	chosen := ""
	if req.ReleaseTag != "" {
		for _, r := range hs.Releases {
			if r == req.ReleaseTag || strings.HasPrefix(r, req.ReleaseTag+"-") {
				chosen = r
				break
			}
		}
	} else {
		// Pick the most recent retained release that is NOT current
		for i := len(hs.Releases) - 1; i >= 0; i-- {
			if hs.Releases[i] != hs.CurrentName {
				chosen = hs.Releases[i]
				break
			}
		}
	}
	if chosen == "" {
		return slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
			"未找到可回滚的历史版本", fmt.Sprintf("当前版本: %s，保留目录数: %d", hs.CurrentName, len(hs.Releases)), "", nil)
	}

	if !req.Yes {
		resp, err := io.Prompt(ctx, PromptRequest{
			Kind:    "confirm_rollback",
			Title:   fmt.Sprintf("确认回滚 %s", target.Name),
			Message: fmt.Sprintf("将 %s 从 %s 回滚到 %s", target.Name, hs.CurrentName, chosen),
			Danger:  true,
		})
		if err != nil || !resp.Approved {
			return slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError, "回滚已取消", "", "", err)
		}
	}

	if err := remote.AcquireLock(ctx, runner, *target, publisher); err != nil {
		return err
	}
	defer remote.ReleaseLock(runner, *target)

	nowStr := time.Now().Format(time.RFC3339)
	okLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "rollback", Tag: chosen, SHA: "-", Result: "success"})
	rbLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "rollback", Tag: chosen, SHA: "-", Result: "failed-after-switch-rolled-back"})
	rfLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "rollback", Tag: chosen, SHA: "-", Result: "rollback-failed"})

	logName := fmt.Sprintf("rollback-%s", time.Now().Format("20060102-150405"))
	io.Emit(Event{Timestamp: time.Now(), Kind: EventStepStart, Target: target.Name, Step: "rollback", Cancellable: false, Message: "正在回滚至 " + chosen})
	script := remote.BuildAtomicSwitchScript(target.Base, env, chosen, logName, okLine, rbLine, rfLine)
	res, _ := runner.Exec(context.Background(), *target, script, nil)
	if res.ExitCode == 0 {
		_ = state.AppendLocalAudit(state.AuditEntry{Publisher: publisher, Action: "rollback", Env: envName, Target: target.Name, Tag: chosen, Result: "success"})
		io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Target: target.Name, Message: "已回滚至 " + chosen})
		return nil
	}
	if res.ExitCode == slateerr.ExitFailedRolledBack {
		return slateerr.New(slateerr.CodeDeployRolledBack, slateerr.ExitFailedRolledBack,
			"回滚目标健康检查失败，已恢复原版本", res.Stderr, "", nil)
	}
	return slateerr.New(slateerr.CodeDeployRollbackFail, slateerr.ExitRollbackFailed,
		"严重错误：回滚失败，请人工介入", res.Stderr, "", nil)
}

// CheckHost executes read-only, redacted credential audit on a target.
func (s *Service) CheckHost(ctx context.Context, envName, targetName string, io Interaction) (*checkhost.Report, error) {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, _, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return nil, err
	}
	_, _, target, err := repoCfg.FindTarget(envName, targetName)
	if err != nil {
		return nil, err
	}
	p := runner.Probe(ctx, *target, 5*time.Second)
	io.Emit(Event{Timestamp: time.Now(), Kind: EventProbeResult, Target: target.Name, Network: target.Network, Payload: p})
	if p.Status == remote.AuthFailed {
		return nil, slateerr.New(slateerr.CodeNetAuthFailed, slateerr.ExitNetworkOrRemote, "SSH 认证失败", p.Reason, "", nil)
	}
	if p.Status == remote.Unreachable {
		return nil, slateerr.New(slateerr.CodeNetUnreachable, slateerr.ExitNetworkOrRemote, "目标机器当前不可达", p.Reason, "请确认已连接对应内网/VPN", nil)
	}
	rep, err := checkhost.Run(ctx, runner, *target)
	if err != nil {
		return nil, err
	}
	io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Target: target.Name, Payload: rep})
	return rep, nil
}

// Adopt performs dry-run inspection and optional confirmed migration of a legacy host directory.
func (s *Service) Adopt(ctx context.Context, envName, targetName, fromDir string, dryRun, yes bool, io Interaction) (*adopt.Plan, error) {
	if io == nil {
		io = NopInteraction{}
	}
	repoCfg, userCfg, runner, err := s.loadConfigs(ctx)
	if err != nil {
		return nil, err
	}
	_, env, target, err := repoCfg.FindTarget(envName, targetName)
	if err != nil {
		return nil, err
	}
	plan, err := adopt.Inspect(ctx, runner, env, *target, fromDir)
	if err != nil {
		return nil, err
	}
	if dryRun || plan.AlreadyNew {
		io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Target: target.Name, Payload: plan})
		return plan, nil
	}
	if !yes {
		resp, err := io.Prompt(ctx, PromptRequest{
			Kind:    "confirm_adopt",
			Title:   fmt.Sprintf("确认迁移旧目录到 git-slate 布局 (%s)", target.Name),
			Message: fmt.Sprintf("原目录 %s 将备份至 %s（绝不删除），并初始化 %s", plan.SourceDir, plan.BackupDir, plan.BaseDir),
		})
		if err != nil || !resp.Approved {
			return plan, slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError, "迁移已取消", "", "", err)
		}
	}
	publisher, err := release.ResolvePublisher(ctx, s.git(), userCfg)
	if err != nil {
		return plan, err
	}
	if err := adopt.Execute(ctx, runner, *target, plan, publisher); err != nil {
		return plan, err
	}
	io.Emit(Event{Timestamp: time.Now(), Kind: EventSummary, Target: target.Name, Payload: plan})
	return plan, nil
}

// Doctor runs local diagnostics.
func (s *Service) Doctor(ctx context.Context) *doctor.Report {
	return doctor.Run(ctx, s.WorkDir, s.ConfigPath)
}

// ListTags returns local git tags for CLI/GUI selection.
func (s *Service) ListTags(ctx context.Context, limit int) ([]gitx.TagSummary, error) {
	return s.git().ListTags(ctx, limit)
}

// GetUserConfig reads user-level personal config.
func (s *Service) GetUserConfig() (*config.UserConfig, string, error) {
	return config.LoadUserConfig()
}

// SaveUserConfig persists user-level personal config.
func (s *Service) SaveUserConfig(cfg *config.UserConfig) (string, error) {
	return config.SaveUserConfig(cfg)
}

// ClearStatusCache removes the local last-known status cache file.
func (s *Service) ClearStatusCache() error {
	return state.ClearStatusCache(s.CachePath)
}

// LocaleCatalog is the full language dictionary snapshot exposed to the desktop GUI.
type LocaleCatalog struct {
	Language string            `json:"language"` // active: "zh-CN" | "en"
	Mode     string            `json:"mode"`     // user setting: "auto" | "zh-CN" | "en"
	Messages map[string]string `json:"messages"`
}

// InitLanguage resolves the active language using the 5-level priority before building the CLI command tree.
func InitLanguage(cliLang string) string {
	userCfg, _, _ := config.LoadUserConfig()
	cfgLang := ""
	if userCfg != nil {
		cfgLang = userCfg.Language
	}
	return i18n.InitFromEnv(cliLang, cfgLang)
}

// GetLocaleCatalog returns the active language catalog for GUI rendering (no duplicate frontend catalog).
func (s *Service) GetLocaleCatalog() (*LocaleCatalog, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	mode := "auto"
	if userCfg != nil && userCfg.Language != "" && userCfg.Language != "auto" {
		mode = userCfg.Language
	}
	lang := i18n.InitFromEnv("", userCfg.Language)
	return &LocaleCatalog{
		Language: lang,
		Mode:     mode,
		Messages: i18n.Catalog(lang),
	}, nil
}

// SetLanguage persists the user's language choice ("auto" | "zh-CN" | "en") and returns the updated catalog.
func (s *Service) SetLanguage(mode string) (*LocaleCatalog, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	if mode == "auto" || mode == "" {
		userCfg.Language = ""
	} else if norm := i18n.Normalize(mode); norm != "" {
		userCfg.Language = norm
	} else {
		return nil, slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
			"Invalid language", mode, "Supported: auto, zh-CN, en", nil)
	}
	if _, err := config.SaveUserConfig(userCfg); err != nil {
		return nil, err
	}
	return s.GetLocaleCatalog()
}

// WorkspaceState holds the persisted open project tabs for the desktop GUI.
type WorkspaceState struct {
	ActiveProject string   `json:"active_project"`
	OpenProjects  []string `json:"open_projects"`
}

// GetWorkspaceState returns persisted open project tabs from user config.
func (s *Service) GetWorkspaceState() (*WorkspaceState, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	open := make([]string, 0, len(userCfg.RecentProjects))
	for _, p := range userCfg.RecentProjects {
		if info, statErr := os.Stat(p); statErr == nil && info.IsDir() {
			open = append(open, p)
		}
	}
	active := userCfg.LastProject
	if active != "" {
		if info, statErr := os.Stat(active); statErr != nil || !info.IsDir() {
			active = ""
		}
	}
	if active == "" && len(open) > 0 {
		active = open[0]
	}
	return &WorkspaceState{ActiveProject: active, OpenProjects: open}, nil
}

// OpenProject adds dir to persisted open project tabs (if not present) and marks it active.
func (s *Service) OpenProject(dir string) (*WorkspaceState, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range userCfg.RecentProjects {
		if p == dir {
			found = true
			break
		}
	}
	if !found && dir != "" {
		userCfg.RecentProjects = append(userCfg.RecentProjects, dir)
	}
	userCfg.LastProject = dir
	if _, err := config.SaveUserConfig(userCfg); err != nil {
		return nil, err
	}
	return s.GetWorkspaceState()
}

// CloseProject removes dir from persisted open project tabs and selects an adjacent tab.
func (s *Service) CloseProject(dir string) (*WorkspaceState, error) {
	userCfg, _, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	next := make([]string, 0, len(userCfg.RecentProjects))
	for _, p := range userCfg.RecentProjects {
		if p != dir {
			next = append(next, p)
		}
	}
	userCfg.RecentProjects = next
	if userCfg.LastProject == dir {
		if len(next) > 0 {
			userCfg.LastProject = next[len(next)-1]
		} else {
			userCfg.LastProject = ""
		}
	}
	if _, err := config.SaveUserConfig(userCfg); err != nil {
		return nil, err
	}
	return s.GetWorkspaceState()
}

// VersionInfo returns build metadata.
func (s *Service) VersionInfo() version.BuildInfo {
	return version.Current()
}
