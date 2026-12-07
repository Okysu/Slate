package release

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/gitx"
	"github.com/git-slate/git-slate/core/redact"
	"github.com/git-slate/git-slate/core/remote"
	"github.com/git-slate/git-slate/core/state"
)

// TargetOutcome represents the final state of a target in a release run.
type TargetOutcome string

const (
	OutcomeSuccess            TargetOutcome = "success"
	OutcomeSkippedUnreachable TargetOutcome = "skipped_unreachable"
	OutcomeSkippedUpToDate    TargetOutcome = "skipped_up_to_date"
	OutcomeAuthFailed         TargetOutcome = "auth_failed"
	OutcomeFailedBeforeSwitch TargetOutcome = "failed-before-switch"
	OutcomeFailedRolledBack   TargetOutcome = "failed-after-switch-rolled-back"
	OutcomeRollbackFailed     TargetOutcome = "rollback-failed"
	OutcomeAbortedAfterError  TargetOutcome = "aborted_after_previous_failure"
)

// TargetReport summarizes the result for one target.
type TargetReport struct {
	Target   string        `json:"target"`
	Network  string        `json:"network,omitempty"`
	Outcome  TargetOutcome `json:"outcome"`
	Detail   string        `json:"detail,omitempty"`
	ExitCode int           `json:"exit_code"`
}

// ReleaseOptions controls a release execution.
type ReleaseOptions struct {
	EnvName      string
	Tag          string
	Targets      []string
	Group        string
	Network      string
	OnlyFailed   bool
	OnlyPending  bool
	Parallel     int
	BreakLock    bool
	Yes          bool
	ProbeTimeout time.Duration
	CachePath    string // optional override for testing
}

// Callbacks decouples release orchestration from service/CLI/GUI event sinks.
type Callbacks struct {
	OnProbeStart   func(total int)
	OnProbeResult  func(res remote.ProbeResult)
	OnProbeSummary func(willDeploy, skippedUnreachable, authFailed []remote.ProbeResult)
	OnStep         func(target, step string, cancellable bool, msg string)
	OnLog          func(target, line string)
	OnTargetDone   func(rep TargetReport)
	ConfirmRelease func(ctx context.Context, willDeploy, skippedUnreachable, authFailed []remote.ProbeResult) (bool, error)
	ConfirmBreak   func(ctx context.Context, envName, targetName, lockDetail string) (bool, error)
}

// ReleaseSummary is the structured result of a release run.
type ReleaseSummary struct {
	Env                string         `json:"env"`
	Tag                string         `json:"tag"`
	SHA                string         `json:"sha"`
	Publisher          string         `json:"publisher"`
	Results            []TargetReport `json:"results"`
	SkippedUnreachable []string       `json:"skipped_unreachable,omitempty"`
	ExitCode           int            `json:"exit_code"`
}

// Engine executes hard checks, reachability probing, streaming archive transfer, and atomic deployment.
type Engine struct {
	Git     *gitx.Client
	Runner  remote.Runner
	RepoCfg *config.RepoConfig
	UserCfg *config.UserConfig
}

// ResolvePublisher resolves publisher identity from UserConfig override or local git config.
// Refuses to proceed if neither is set.
func ResolvePublisher(ctx context.Context, git *gitx.Client, userCfg *config.UserConfig) (string, error) {
	name, email := git.UserIdentity(ctx)
	if userCfg != nil {
		if strings.TrimSpace(userCfg.AuthorName) != "" {
			name = strings.TrimSpace(userCfg.AuthorName)
		}
		if strings.TrimSpace(userCfg.AuthorEmail) != "" {
			email = strings.TrimSpace(userCfg.AuthorEmail)
		}
	}
	if name == "" {
		return "", slateerr.NewT(slateerr.CodeHardNoIdentity, slateerr.ExitHardCheckFailed,
			"error.no_identity", nil, nil)
	}
	raw := name
	if email != "" {
		raw = fmt.Sprintf("%s <%s>", name, email)
	}
	return state.SanitizePublisher(raw)
}

// Execute runs the full v1.4 release workflow.
func (e *Engine) Execute(ctx context.Context, opts ReleaseOptions, cb Callbacks) (*ReleaseSummary, error) {
	env, ok := e.RepoCfg.Environments[opts.EnvName]
	if !ok {
		return nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"未找到环境", fmt.Sprintf("环境 %q 未在 git-slate.toml 中定义", opts.EnvName), "", nil)
	}

	// 1. Hard checks (non-disableable)
	publisher, err := ResolvePublisher(ctx, e.Git, e.UserCfg)
	if err != nil {
		return nil, err
	}
	clean, dirtyOut, err := e.Git.IsWorktreeClean(ctx)
	if err != nil {
		return nil, err
	}
	if !clean {
		return nil, slateerr.NewT(slateerr.CodeHardWorktreeDirty, slateerr.ExitHardCheckFailed,
			"error.worktree_dirty", map[string]any{"detail": redact.Text(dirtyOut)}, nil)
	}
	fullSHA, err := e.Git.ResolveTagCommit(ctx, opts.Tag)
	if err != nil {
		return nil, err
	}
	if err := e.Git.TagExistsOnOrigin(ctx, opts.Tag, fullSHA); err != nil {
		return nil, err
	}
	shortSHA := fullSHA
	if len(shortSHA) > 12 {
		shortSHA = shortSHA[:12]
	}

	// 2. Filter targets
	selected := filterTargets(env.Targets, opts.Targets, opts.Group, opts.Network)
	if len(selected) == 0 {
		return nil, slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
			"没有匹配的目标机器", "请检查 --targets / --group / --network 筛选条件", "", nil)
	}

	// 3. Parallel reachability probe
	if cb.OnProbeStart != nil {
		cb.OnProbeStart(len(selected))
	}
	probes := remote.ProbeAll(ctx, e.Runner, selected, opts.ProbeTimeout)
	var reachable, unreachable, authFailed []remote.ProbeResult
	for _, p := range probes {
		if cb.OnProbeResult != nil {
			cb.OnProbeResult(p)
		}
		switch p.Status {
		case remote.Reachable:
			reachable = append(reachable, p)
		case remote.AuthFailed:
			authFailed = append(authFailed, p)
		default:
			unreachable = append(unreachable, p)
		}
	}
	if cb.OnProbeSummary != nil {
		cb.OnProbeSummary(reachable, unreachable, authFailed)
	}

	summary := &ReleaseSummary{
		Env:       opts.EnvName,
		Tag:       opts.Tag,
		SHA:       shortSHA,
		Publisher: publisher,
	}
	for _, u := range unreachable {
		summary.SkippedUnreachable = append(summary.SkippedUnreachable, u.Target.Name)
		rep := TargetReport{
			Target:  u.Target.Name,
			Network: u.Target.Network,
			Outcome: OutcomeSkippedUnreachable,
			Detail:  "未连接（当前网络不可达）",
		}
		summary.Results = append(summary.Results, rep)
		if cb.OnTargetDone != nil {
			cb.OnTargetDone(rep)
		}
	}
	for _, a := range authFailed {
		rep := TargetReport{
			Target:   a.Target.Name,
			Network:  a.Target.Network,
			Outcome:  OutcomeAuthFailed,
			Detail:   "SSH 认证失败: " + a.Reason,
			ExitCode: slateerr.ExitNetworkOrRemote,
		}
		summary.Results = append(summary.Results, rep)
		if cb.OnTargetDone != nil {
			cb.OnTargetDone(rep)
		}
	}

	// All selected targets unreachable -> exit 4 with clear network/VPN hint
	if len(reachable) == 0 && len(authFailed) == 0 {
		summary.ExitCode = slateerr.ExitNetworkOrRemote
		return summary, slateerr.NewT(slateerr.CodeNetAllUnreachable, slateerr.ExitNetworkOrRemote,
			"error.all_unreachable", map[string]any{"count": len(unreachable)}, nil)
	}
	if len(reachable) == 0 && len(authFailed) > 0 {
		summary.ExitCode = slateerr.ExitNetworkOrRemote
		return summary, slateerr.New(slateerr.CodeNetAuthFailed, slateerr.ExitNetworkOrRemote,
			"目标机器认证失败", "无可执行发布的可达机器，请检查 SSH 密钥与 authorized_keys 配置", "", nil)
	}

	// 4. Confirm before execution unless --yes
	if !opts.Yes && cb.ConfirmRelease != nil {
		ok, err := cb.ConfirmRelease(ctx, reachable, unreachable, authFailed)
		if err != nil {
			return summary, err
		}
		if !ok {
			return summary, slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
				"发布已取消", "用户取消了发布确认", "", nil)
		}
	}

	cache, _ := state.LoadStatusCache(opts.CachePath)
	releaseName := fmt.Sprintf("%s-%s", opts.Tag, shortSHA)

	// 5. Execute on reachable targets (sequential by default; optional --parallel N)
	var (
		deployedCount int
		upToDateCount int
		worstExit     int
	)
	if len(authFailed) > 0 {
		worstExit = slateerr.ExitNetworkOrRemote
	}

	runOne := func(t config.Target) TargetReport {
		rep := e.deploySingleTarget(ctx, opts, env, t, publisher, opts.Tag, shortSHA, releaseName, cb, cache)
		if cb.OnTargetDone != nil {
			cb.OnTargetDone(rep)
		}
		return rep
	}

	if opts.Parallel > 1 {
		sem := make(chan struct{}, opts.Parallel)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, p := range reachable {
			wg.Add(1)
			go func(t config.Target) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				rep := runOne(t)
				mu.Lock()
				summary.Results = append(summary.Results, rep)
				if rep.Outcome == OutcomeSuccess {
					deployedCount++
				} else if rep.Outcome == OutcomeSkippedUpToDate {
					upToDateCount++
				}
				if rep.ExitCode > worstExit {
					worstExit = rep.ExitCode
				}
				mu.Unlock()
			}(p.Target)
		}
		wg.Wait()
	} else {
		stopSubsequent := false
		for _, p := range reachable {
			if stopSubsequent {
				rep := TargetReport{
					Target:  p.Target.Name,
					Network: p.Target.Network,
					Outcome: OutcomeAbortedAfterError,
					Detail:  "因前一台可达机器发布失败而停止",
				}
				summary.Results = append(summary.Results, rep)
				if cb.OnTargetDone != nil {
					cb.OnTargetDone(rep)
				}
				continue
			}
			rep := runOne(p.Target)
			summary.Results = append(summary.Results, rep)
			switch rep.Outcome {
			case OutcomeSuccess:
				deployedCount++
			case OutcomeSkippedUpToDate:
				upToDateCount++
			default:
				// Fail-fast ONLY on reachable targets that fail; unreachable targets never trigger stop
				if rep.ExitCode != 0 {
					stopSubsequent = true
					if rep.ExitCode > worstExit {
						worstExit = rep.ExitCode
					}
				}
			}
		}
	}

	if cache != nil {
		_ = cache.Save()
	}

	// 6. Compute final exit code
	if worstExit > 0 {
		summary.ExitCode = worstExit
		return summary, slateerr.New(slateerr.CodeDeployBeforeSwitch, worstExit,
			"部分或全部可达机器发布失败", "请查看各目标机器的详细结果与日志", "", nil)
	}
	if deployedCount == 0 && upToDateCount > 0 {
		summary.ExitCode = slateerr.ExitNoChanges
		return summary, slateerr.NewT(slateerr.CodeNoChanges, slateerr.ExitNoChanges,
			"error.no_changes", map[string]any{"tag": opts.Tag}, nil)
	}
	summary.ExitCode = slateerr.ExitSuccess
	return summary, nil
}

func (e *Engine) deploySingleTarget(
	ctx context.Context,
	opts ReleaseOptions,
	env *config.Environment,
	target config.Target,
	publisher, tag, shortSHA, releaseName string,
	cb Callbacks,
	cache *state.StatusCache,
) TargetReport {
	emitStep := func(step string, cancellable bool, msg string) {
		if cb.OnStep != nil {
			cb.OnStep(target.Name, step, cancellable, msg)
		}
	}

	// Check live remote state first (never rely on local cache for deploy decisions)
	emitStep("check_state", true, "读取交付机实时状态")
	hs, err := remote.ReadHostState(ctx, e.Runner, target)
	if err != nil {
		return TargetReport{
			Target:   target.Name,
			Network:  target.Network,
			Outcome:  OutcomeFailedBeforeSwitch,
			Detail:   err.Error(),
			ExitCode: slateerr.ExitNetworkOrRemote,
		}
	}

	if opts.OnlyFailed {
		if len(hs.History) == 0 || hs.History[len(hs.History)-1].Result == "success" {
			return TargetReport{
				Target:  target.Name,
				Network: target.Network,
				Outcome: OutcomeSkippedUpToDate,
				Detail:  "上次发布未失败，按 --only-failed 跳过",
			}
		}
	}

	if hs.CurrentName == releaseName {
		// Update cache with live verified state
		if cache != nil {
			cache.Set(state.CacheKey(opts.EnvName, target.Name, target.SSH, target.Base), state.CachedStatus{
				Target:  target.Name,
				Env:     opts.EnvName,
				Network: target.Network,
				Tag:     tag,
				SHA:     shortSHA,
			})
		}
		return TargetReport{
			Target:  target.Name,
			Network: target.Network,
			Outcome: OutcomeSkippedUpToDate,
			Detail:  "已是目标版本 " + tag,
		}
	}

	// Acquire mkdir atomic lock
	emitStep("lock", true, "获取远端发布锁")
	if err := remote.AcquireLock(ctx, e.Runner, target, publisher); err != nil {
		if se, ok := slateerr.As(err); ok && se.Code == slateerr.CodeNetLockConflict && opts.BreakLock {
			approved := opts.Yes
			if !approved && cb.ConfirmBreak != nil {
				approved, _ = cb.ConfirmBreak(ctx, opts.EnvName, target.Name, se.Message)
			}
			if !approved {
				return TargetReport{
					Target:   target.Name,
					Network:  target.Network,
					Outcome:  OutcomeFailedBeforeSwitch,
					Detail:   "用户取消破锁",
					ExitCode: slateerr.ExitNetworkOrRemote,
				}
			}
			_ = state.AppendLocalAudit(state.AuditEntry{
				Publisher: publisher,
				Action:    "break-lock",
				Env:       opts.EnvName,
				Target:    target.Name,
				Tag:       tag,
				Result:    "approved",
				Detail:    se.Message,
			})
			if err := remote.BreakLock(ctx, e.Runner, target); err != nil {
				return TargetReport{Target: target.Name, Network: target.Network, Outcome: OutcomeFailedBeforeSwitch, Detail: err.Error(), ExitCode: slateerr.ExitNetworkOrRemote}
			}
			if err := remote.AcquireLock(ctx, e.Runner, target, publisher); err != nil {
				return TargetReport{Target: target.Name, Network: target.Network, Outcome: OutcomeFailedBeforeSwitch, Detail: err.Error(), ExitCode: slateerr.ExitNetworkOrRemote}
			}
		} else {
			return TargetReport{
				Target:   target.Name,
				Network:  target.Network,
				Outcome:  OutcomeFailedBeforeSwitch,
				Detail:   err.Error(),
				ExitCode: slateerr.ExitNetworkOrRemote,
			}
		}
	}
	defer remote.ReleaseLock(e.Runner, target)

	logName := fmt.Sprintf("%s-%s", time.Now().Format("20060102-150405"), releaseName)

	// Stream filtered git archive over SSH
	emitStep("transfer", true, "打包并流式传输发布物")
	pr, pw := io.Pipe()
	var archiveErr error
	go func() {
		_, archiveErr = e.Git.StreamFilteredArchive(ctx, tag, env.Exclude, pw)
		_ = pw.CloseWithError(archiveErr)
	}()
	extractRes, extractErr := e.Runner.ExecStream(ctx, target, remote.BuildExtractCmd(target.Base, releaseName), pr)
	_ = pr.Close()
	if archiveErr != nil || extractErr != nil {
		detail := extractRes.Stderr
		if archiveErr != nil {
			detail = archiveErr.Error()
		}
		_ = remote.AppendHistory(context.Background(), e.Runner, target, state.HistoryRecord{
			Publisher: publisher, Action: "release", Tag: tag, SHA: shortSHA, Result: "failed-before-switch",
		})
		return TargetReport{
			Target:   target.Name,
			Network:  target.Network,
			Outcome:  OutcomeFailedBeforeSwitch,
			Detail:   "传输或解包失败: " + redact.Text(detail),
			ExitCode: slateerr.ExitFailedBeforeSw,
		}
	}

	// Pre-switch phase: shared symlinks, install, preflight (cancellable)
	emitStep("pre_switch", true, "链接共享文件并执行安装与切换前检查")
	preScript := remote.BuildPreSwitchScript(target.Base, env, releaseName, logName)
	preRes, preErr := e.Runner.Exec(ctx, target, preScript, nil)
	if cb.OnLog != nil && strings.TrimSpace(preRes.Stdout) != "" {
		cb.OnLog(target.Name, redact.Text(preRes.Stdout))
	}
	if preErr != nil {
		_ = remote.AppendHistory(context.Background(), e.Runner, target, state.HistoryRecord{
			Publisher: publisher, Action: "release", Tag: tag, SHA: shortSHA, Result: "failed-before-switch",
		})
		return TargetReport{
			Target:   target.Name,
			Network:  target.Network,
			Outcome:  OutcomeFailedBeforeSwitch,
			Detail:   "切换前步骤失败（旧版本保持运行）: " + redact.Text(preRes.Stderr),
			ExitCode: slateerr.ExitFailedBeforeSw,
		}
	}

	// Atomic switch + restart + healthcheck + auto-rollback (NON-CANCELLABLE)
	emitStep("atomic_switch", false, "原子切换版本并执行重启与健康检查（不可取消）")
	nowStr := time.Now().Format(time.RFC3339)
	okLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "release", Tag: tag, SHA: shortSHA, Result: "success"})
	rbLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "release", Tag: tag, SHA: shortSHA, Result: "failed-after-switch-rolled-back"})
	rfLine, _ := state.FormatHistoryLine(state.HistoryRecord{Time: nowStr, Publisher: publisher, Action: "release", Tag: tag, SHA: shortSHA, Result: "rollback-failed"})

	swScript := remote.BuildAtomicSwitchScript(target.Base, env, releaseName, logName, okLine, rbLine, rfLine)
	// Use background context so local cancel does not interrupt atomic switch/rollback
	swRes, swErr := e.Runner.Exec(context.Background(), target, swScript, nil)
	if cb.OnLog != nil && strings.TrimSpace(swRes.Stdout) != "" {
		cb.OnLog(target.Name, redact.Text(swRes.Stdout))
	}

	// If SSH disconnected mid-switch (exit code -1 or 255), poll remote status file with reconnect
	if swErr != nil && (swRes.ExitCode == 255 || swRes.ExitCode == -1) {
		swRes.ExitCode, swRes.Stderr = e.reconnectWaitStatus(target, logName, cb)
	}

	switch swRes.ExitCode {
	case 0:
		if cache != nil {
			cache.Set(state.CacheKey(opts.EnvName, target.Name, target.SSH, target.Base), state.CachedStatus{
				Target:  target.Name,
				Env:     opts.EnvName,
				Network: target.Network,
				Tag:     tag,
				SHA:     shortSHA,
			})
		}
		_ = state.AppendLocalAudit(state.AuditEntry{
			Publisher: publisher, Action: "release", Env: opts.EnvName, Target: target.Name, Tag: tag, Result: "success",
		})
		return TargetReport{
			Target:  target.Name,
			Network: target.Network,
			Outcome: OutcomeSuccess,
			Detail:  "已成功发布 " + tag,
		}
	case slateerr.ExitFailedRolledBack:
		_ = state.AppendLocalAudit(state.AuditEntry{
			Publisher: publisher, Action: "release", Env: opts.EnvName, Target: target.Name, Tag: tag, Result: "failed-after-switch-rolled-back",
		})
		return TargetReport{
			Target:   target.Name,
			Network:  target.Network,
			Outcome:  OutcomeFailedRolledBack,
			Detail:   "重启或健康检查失败，已自动回滚至上一版本",
			ExitCode: slateerr.ExitFailedRolledBack,
		}
	default:
		_ = state.AppendLocalAudit(state.AuditEntry{
			Publisher: publisher, Action: "release", Env: opts.EnvName, Target: target.Name, Tag: tag, Result: "rollback-failed",
		})
		return TargetReport{
			Target:   target.Name,
			Network:  target.Network,
			Outcome:  OutcomeRollbackFailed,
			Detail:   "严重错误：自动回滚失败，请立即人工介入检查交付机 " + target.Name,
			ExitCode: slateerr.ExitRollbackFailed,
		}
	}
}

func (e *Engine) reconnectWaitStatus(target config.Target, logName string, cb Callbacks) (int, string) {
	script := remote.BuildReadLogStatusScript(target.Base, logName)
	for i := 0; i < 20; i++ {
		time.Sleep(3 * time.Second)
		res, err := e.Runner.Exec(context.Background(), target, script, nil)
		if err != nil {
			continue
		}
		if cb.OnLog != nil && strings.TrimSpace(res.Stdout) != "" {
			cb.OnLog(target.Name, redact.Text(res.Stdout))
		}
		if strings.Contains(res.Stdout, "===STATUS===\nsuccess") {
			return 0, ""
		}
		if strings.Contains(res.Stdout, "===STATUS===\nfailed-after-switch-rolled-back") {
			return slateerr.ExitFailedRolledBack, "自动回滚完成"
		}
		if strings.Contains(res.Stdout, "===STATUS===\nrollback-failed") {
			return slateerr.ExitRollbackFailed, "回滚失败"
		}
	}
	return slateerr.ExitRollbackFailed, "SSH 断线后重连超时，请手工核查交付机状态"
}

func filterTargets(all []config.Target, names []string, group, network string) []config.Target {
	nameSet := make(map[string]bool, len(names))
	for _, n := range names {
		if strings.TrimSpace(n) != "" {
			nameSet[strings.TrimSpace(n)] = true
		}
	}
	var out []config.Target
	for _, t := range all {
		if len(nameSet) > 0 && !nameSet[t.Name] {
			continue
		}
		if group != "" && t.Group != group {
			continue
		}
		if network != "" && t.Network != network {
			continue
		}
		out = append(out, t)
	}
	return out
}
