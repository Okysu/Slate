package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/gitx"
	"github.com/git-slate/git-slate/core/redact"
	"github.com/git-slate/git-slate/core/state"
)

// Reachability represents the 3-state SSH probe classification.
type Reachability string

const (
	Reachable   Reachability = "reachable"
	Unreachable Reachability = "unreachable"
	AuthFailed  Reachability = "auth_failed"
)

// ProbeResult captures the outcome of probing a single target.
type ProbeResult struct {
	Target  config.Target `json:"target"`
	Status  Reachability  `json:"status"`
	Latency int64         `json:"latency_ms"`
	Reason  string        `json:"reason,omitempty"`
}

// ExecResult holds the output of a remote command execution.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Runner abstracts SSH execution so integration tests can plug in mock or container runners.
type Runner interface {
	Exec(ctx context.Context, target config.Target, script string, stdin io.Reader) (ExecResult, error)
	ExecStream(ctx context.Context, target config.Target, remoteCmd string, stdin io.Reader) (ExecResult, error)
	Probe(ctx context.Context, target config.Target, timeout time.Duration) ProbeResult
}

// SSHRunner invokes the system OpenSSH client using argument arrays (never via shell).
type SSHRunner struct {
	SSHBin              string
	DefaultIdentityFile string
}

// NewSSHRunner creates an SSHRunner with an optional user-level default identity file.
func NewSSHRunner(defaultIdentity string) *SSHRunner {
	return &SSHRunner{
		SSHBin:              "ssh",
		DefaultIdentityFile: defaultIdentity,
	}
}

func (r *SSHRunner) baseArgs(target config.Target, connectTimeoutSec int) []string {
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ForwardAgent=no",
		"-o", "ClearAllForwardings=yes",
		"-o", fmt.Sprintf("ConnectTimeout=%d", connectTimeoutSec),
	}
	if target.Port > 0 && target.Port != 22 {
		args = append(args, "-p", strconv.Itoa(target.Port))
	}
	idFile := target.IdentityFile
	if idFile == "" {
		idFile = r.DefaultIdentityFile
	}
	if idFile != "" {
		args = append(args, "-i", idFile)
	}
	for _, opt := range target.SSHOptions {
		low := strings.ToLower(strings.ReplaceAll(opt, " ", ""))
		if strings.Contains(low, "forwardagent=yes") || strings.TrimSpace(opt) == "-A" {
			continue
		}
		args = append(args, "-o", opt)
	}
	args = append(args, target.SSH, "--")
	return args
}

// Exec runs a POSIX sh script on the target by piping script to `sh -s`.
func (r *SSHRunner) Exec(ctx context.Context, target config.Target, script string, stdin io.Reader) (ExecResult, error) {
	if stdin != nil {
		return r.ExecStream(ctx, target, script, stdin)
	}
	return r.ExecStream(ctx, target, "sh -s", strings.NewReader(script))
}

// ExecStream runs remoteCmd over ssh while streaming stdin directly to the remote process.
func (r *SSHRunner) ExecStream(ctx context.Context, target config.Target, remoteCmd string, stdin io.Reader) (ExecResult, error) {
	bin := r.SSHBin
	if bin == "" {
		bin = "ssh"
	}
	args := append(r.baseArgs(target, 10), remoteCmd)
	cmd := exec.CommandContext(ctx, bin, args...)
	gitx.HideWindow(cmd)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return ExecResult{
		Stdout:   stdout.String(),
		Stderr:   redact.Text(stderr.String()),
		ExitCode: exitCode,
	}, err
}

// Probe performs a fast reachability check (default 5s) and classifies into reachable/unreachable/auth_failed.
func (r *SSHRunner) Probe(ctx context.Context, target config.Target, timeout time.Duration) ProbeResult {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	pCtx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
	defer cancel()

	start := time.Now()
	bin := r.SSHBin
	if bin == "" {
		bin = "ssh"
	}
	sec := int(timeout.Seconds())
	if sec < 1 {
		sec = 1
	}
	args := append(r.baseArgs(target, sec), "sh -c 'command -v tar >/dev/null 2>&1 && echo SLATE_OK || echo SLATE_NO_TAR'")
	cmd := exec.CommandContext(pCtx, bin, args...)
	gitx.HideWindow(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	lat := time.Since(start).Milliseconds()
	errText := redact.Text(strings.TrimSpace(stderr.String()))

	if err == nil && strings.Contains(stdout.String(), "SLATE_OK") {
		return ProbeResult{Target: target, Status: Reachable, Latency: lat}
	}
	if err == nil && strings.Contains(stdout.String(), "SLATE_NO_TAR") {
		return ProbeResult{Target: target, Status: Unreachable, Latency: lat, Reason: "交付机缺少 tar 命令"}
	}
	if isAuthFailure(errText) {
		return ProbeResult{Target: target, Status: AuthFailed, Latency: lat, Reason: errText}
	}
	reason := errText
	if reason == "" && err != nil {
		reason = err.Error()
	}
	return ProbeResult{Target: target, Status: Unreachable, Latency: lat, Reason: reason}
}

// ProbeAll probes all targets concurrently with a short timeout so unreachable hosts do not stall operations.
func ProbeAll(ctx context.Context, runner Runner, targets []config.Target, timeout time.Duration) []ProbeResult {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	results := make([]ProbeResult, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(idx int, tgt config.Target) {
			defer wg.Done()
			results[idx] = runner.Probe(ctx, tgt, timeout)
		}(i, t)
	}
	wg.Wait()
	return results
}

func isAuthFailure(stderr string) bool {
	low := strings.ToLower(stderr)
	indicators := []string{
		"permission denied",
		"authentication failed",
		"host key verification failed",
		"too many authentication failures",
		"publickey",
		"bad permissions",
	}
	for _, ind := range indicators {
		if strings.Contains(low, ind) {
			return true
		}
	}
	return false
}

// HostState represents the live directory & history state read from a reachable target.
type HostState struct {
	CurrentTarget string                `json:"current_target"` // e.g. "releases/v1.0.0-abc1234"
	CurrentName   string                `json:"current_name"`   // e.g. "v1.0.0-abc1234"
	Releases      []string              `json:"releases"`       // actual directories under releases/
	History       []state.HistoryRecord `json:"history"`
}

// ReadHostState queries live current symlink, releases/ entries, and history.log in one SSH call.
func ReadHostState(ctx context.Context, runner Runner, target config.Target) (*HostState, error) {
	script := BuildReadStateScript(target.Base)
	res, err := runner.Exec(ctx, target, script, nil)
	if err != nil {
		return nil, slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"读取交付机状态失败", res.Stderr, "请检查目标目录权限与 SSH 连接", err)
	}
	return parseHostStateOutput(res.Stdout), nil
}

func parseHostStateOutput(out string) *HostState {
	hs := &HostState{}
	section := ""
	var histLines []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch line {
		case "===CURRENT===":
			section = "current"
			continue
		case "===RELEASES===":
			section = "releases"
			continue
		case "===HISTORY===":
			section = "history"
			continue
		}
		switch section {
		case "current":
			if t := strings.TrimSpace(line); t != "" {
				hs.CurrentTarget = t
				parts := strings.Split(strings.TrimSuffix(t, "/"), "/")
				hs.CurrentName = parts[len(parts)-1]
			}
		case "releases":
			if d := strings.TrimSpace(line); d != "" {
				hs.Releases = append(hs.Releases, d)
			}
		case "history":
			histLines = append(histLines, line)
		}
	}
	hs.History = state.ParseHistoryLog(strings.Join(histLines, "\n"))
	return hs
}

// AcquireLock attempts to create the mkdir atomic lock on the target.
func AcquireLock(ctx context.Context, runner Runner, target config.Target, owner string) error {
	script := BuildAcquireLockScript(target.Base, owner, time.Now().Format(time.RFC3339))
	res, err := runner.Exec(ctx, target, script, nil)
	if err == nil {
		return nil
	}
	if res.ExitCode == 42 {
		holder := strings.TrimSpace(res.Stdout)
		return slateerr.NewT(slateerr.CodeNetLockConflict, slateerr.ExitNetworkOrRemote,
			"error.lock_held", map[string]any{"target": target.Name, "detail": holder}, err)
	}
	return slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
		"获取远端锁失败", res.Stderr, "", err)
}

// BreakLock forcefully removes the remote lock directory after user confirmation.
func BreakLock(ctx context.Context, runner Runner, target config.Target) error {
	script := fmt.Sprintf("rm -rf %s\n", ShellQuote(target.Base+"/.git-slate/lock"))
	res, err := runner.Exec(ctx, target, script, nil)
	if err != nil {
		return slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"解除远端锁失败", res.Stderr, "", err)
	}
	return nil
}

// ReleaseLock removes the remote lock directory using a short detached context so cleanup finishes even on cancel.
func ReleaseLock(runner Runner, target config.Target) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	script := fmt.Sprintf("rm -rf %s\n", ShellQuote(target.Base+"/.git-slate/lock"))
	_, _ = runner.Exec(ctx, target, script, nil)
}

// AppendHistory appends a validated single line to remote .git-slate/history.log.
func AppendHistory(ctx context.Context, runner Runner, target config.Target, rec state.HistoryRecord) error {
	line, err := state.FormatHistoryLine(rec)
	if err != nil {
		return err
	}
	script := fmt.Sprintf("mkdir -p %s && printf '%%s\\n' %s >> %s\n",
		ShellQuote(target.Base+"/.git-slate"),
		ShellQuote(line),
		ShellQuote(target.Base+"/.git-slate/history.log"),
	)
	res, err := runner.Exec(ctx, target, script, nil)
	if err != nil {
		return slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"写入远端 history.log 失败", res.Stderr, "", err)
	}
	return nil
}
