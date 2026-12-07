package service_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/gitx"
	"github.com/git-slate/git-slate/core/release"
	"github.com/git-slate/git-slate/core/remote"
	"github.com/git-slate/git-slate/core/service"
)

type mockHost struct {
	reachability remote.Reachability
	authReason   string
	currentName  string
	releases     []string
	historyLines []string
	failPreSw    bool
	deployCalls  int
}

type mockRunner struct {
	mu    sync.Mutex
	hosts map[string]*mockHost
}

func (m *mockRunner) Probe(_ context.Context, target config.Target, _ time.Duration) remote.ProbeResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hosts[target.Name]
	if h == nil {
		return remote.ProbeResult{Target: target, Status: remote.Unreachable, Reason: "no route"}
	}
	return remote.ProbeResult{Target: target, Status: h.reachability, Reason: h.authReason}
}

func (m *mockRunner) ExecStream(_ context.Context, target config.Target, remoteCmd string, stdin io.Reader) (remote.ExecResult, error) {
	if stdin != nil {
		_, _ = io.Copy(io.Discard, stdin)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hosts[target.Name]
	if h == nil || h.reachability != remote.Reachable {
		return remote.ExecResult{ExitCode: 255, Stderr: "unreachable"}, fmt.Errorf("unreachable")
	}
	if strings.Contains(remoteCmd, "tar -xzf") {
		h.deployCalls++
	}
	return remote.ExecResult{ExitCode: 0}, nil
}

func (m *mockRunner) Exec(_ context.Context, target config.Target, script string, _ io.Reader) (remote.ExecResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hosts[target.Name]
	if h == nil || h.reachability != remote.Reachable {
		return remote.ExecResult{ExitCode: 255, Stderr: "unreachable"}, fmt.Errorf("unreachable")
	}
	// ReadHostState
	if strings.Contains(script, "===CURRENT===") {
		var b strings.Builder
		b.WriteString("===CURRENT===\n")
		if h.currentName != "" {
			b.WriteString("releases/" + h.currentName + "\n")
		}
		b.WriteString("===RELEASES===\n")
		for _, r := range h.releases {
			b.WriteString(r + "\n")
		}
		b.WriteString("===HISTORY===\n")
		for _, l := range h.historyLines {
			b.WriteString(l + "\n")
		}
		return remote.ExecResult{Stdout: b.String(), ExitCode: 0}, nil
	}
	// PreSwitch
	if strings.Contains(script, "LOG_FILE=") && !strings.Contains(script, "STATUS_FILE=") {
		if h.failPreSw {
			return remote.ExecResult{ExitCode: 1, Stderr: "preflight failed"}, fmt.Errorf("preflight failed")
		}
		return remote.ExecResult{ExitCode: 0}, nil
	}
	// AtomicSwitch
	if strings.Contains(script, "STATUS_FILE=") {
		// Extract releaseName from `switch_current 'releases/<name>'`
		idx := strings.Index(script, "switch_current 'releases/")
		if idx >= 0 {
			rest := script[idx+len("switch_current 'releases/"):]
			if end := strings.Index(rest, "'"); end > 0 {
				relName := rest[:end]
				h.currentName = relName
				h.releases = append(h.releases, relName)
			}
		}
		h.historyLines = append(h.historyLines, "2026-12-07T10:00:00+08:00\tTester\trelease\tv1.0.0\t1234567890ab\tsuccess")
		return remote.ExecResult{ExitCode: 0}, nil
	}
	return remote.ExecResult{ExitCode: 0}, nil
}

func setupTestRepo(t *testing.T, tomlCfg string) (string, string) {
	t.Helper()
	ctx := context.Background()
	originDir := filepath.Join(t.TempDir(), "origin.git")
	repoDir := filepath.Join(t.TempDir(), "repo")
	_ = os.MkdirAll(repoDir, 0o755)

	gOrigin := gitx.NewClient("")
	if _, stderr, err := gOrigin.Run(ctx, "init", "--bare", originDir); err != nil {
		t.Fatalf("init origin: %v %s", err, stderr)
	}
	g := gitx.NewClient(repoDir)
	must := func(args ...string) {
		if _, stderr, err := g.Run(ctx, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, stderr)
		}
	}
	must("init", "-b", "main")
	must("config", "user.name", "Tester")
	must("config", "user.email", "tester@example.com")
	must("remote", "add", "origin", originDir)
	_ = os.WriteFile(filepath.Join(repoDir, "app.txt"), []byte("v1"), 0o600)
	_ = os.WriteFile(filepath.Join(repoDir, "git-slate.toml"), []byte(tomlCfg), 0o600)
	must("add", ".")
	must("commit", "-m", "init")
	must("tag", "v1.0.0")
	must("push", "origin", "main", "v1.0.0")
	return repoDir, filepath.Join(t.TempDir(), "status-cache.json")
}

// TestReachabilityAndIncrementalRedeploy covers v1.4 Acceptance Scenarios 1, 2, 3, 4, 5, 6, 7.
func TestReachabilityAndIncrementalRedeploy(t *testing.T) {
	ctx := context.Background()
	tomlCfg := `
[environments.prod]
keep_releases = 5

[[environments.prod.targets]]
name = "robot-a1"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
network = "lab-a"

[[environments.prod.targets]]
name = "robot-b1"
ssh = "deploy@10.2.0.11"
base = "/srv/app"
network = "lab-b"
`
	repoDir, cachePath := setupTestRepo(t, tomlCfg)
	runner := &mockRunner{
		hosts: map[string]*mockHost{
			"robot-a1": {reachability: remote.Reachable},
			"robot-b1": {reachability: remote.Unreachable},
		},
	}
	svc := service.New(repoDir, "")
	svc.CachePath = cachePath
	svc.RunnerFactory = func(string) remote.Runner { return runner }

	// Acceptance 1: lab-b unreachable -> deploys only lab-a, skips lab-b, exit code 0
	sum1, err := svc.Release(ctx, service.ReleaseRequest{Env: "prod", Tag: "v1.0.0", Yes: true}, nil)
	if err != nil {
		t.Fatalf("Scenario 1 failed: %v", err)
	}
	if sum1.ExitCode != 0 || len(sum1.SkippedUnreachable) != 1 || sum1.SkippedUnreachable[0] != "robot-b1" {
		t.Fatalf("Scenario 1 unexpected summary: %+v", sum1)
	}
	if runner.hosts["robot-a1"].deployCalls != 1 || runner.hosts["robot-b1"].deployCalls != 0 {
		t.Fatalf("Scenario 1 unexpected deploy calls: a1=%d b1=%d", runner.hosts["robot-a1"].deployCalls, runner.hosts["robot-b1"].deployCalls)
	}

	// Acceptance 2: lab-b recovers -> second release deploys ONLY lab-b, does NOT redeploy lab-a
	runner.hosts["robot-b1"].reachability = remote.Reachable
	sum2, err := svc.Release(ctx, service.ReleaseRequest{Env: "prod", Tag: "v1.0.0", Yes: true}, nil)
	if err != nil {
		t.Fatalf("Scenario 2 failed: %v", err)
	}
	if sum2.ExitCode != 0 {
		t.Fatalf("Scenario 2 expected exit 0, got %d", sum2.ExitCode)
	}
	if runner.hosts["robot-a1"].deployCalls != 1 || runner.hosts["robot-b1"].deployCalls != 1 {
		t.Fatalf("Scenario 2 expected a1=1 (no redeploy) and b1=1, got a1=%d b1=%d", runner.hosts["robot-a1"].deployCalls, runner.hosts["robot-b1"].deployCalls)
	}

	// Acceptance 5 & 6: robot-a1 becomes unreachable -> status shows cached version with Stale=true; after clear shows "未知"
	runner.hosts["robot-a1"].reachability = remote.Unreachable
	st, err := svc.Status(ctx, "prod", nil)
	if err != nil {
		t.Fatalf("Scenario 5 status failed: %v", err)
	}
	foundA1 := false
	for _, ts := range st.Targets {
		if ts.Target == "robot-a1" {
			foundA1 = true
			if !ts.Stale || !strings.HasPrefix(ts.Current, "v1.0.0-") || ts.CachedAt == "" {
				t.Fatalf("Scenario 5 expected stale cached status for robot-a1, got %+v", ts)
			}
		}
	}
	if !foundA1 {
		t.Fatal("robot-a1 missing from status")
	}
	// Scenario 6: cache file contains no origin or secrets
	rawCache, _ := os.ReadFile(cachePath)
	if strings.Contains(string(rawCache), "origin.git") {
		t.Fatalf("Scenario 6 cache leaked origin info: %s", string(rawCache))
	}
	_ = svc.ClearStatusCache()
	stAfterClear, _ := svc.Status(ctx, "prod", nil)
	for _, ts := range stAfterClear.Targets {
		if ts.Target == "robot-a1" && ts.Current != "未知" {
			t.Fatalf("Scenario 5 after cache clear expected 未知, got %q", ts.Current)
		}
	}

	// Acceptance 3: All targets unreachable -> exit code 4 with VPN/network hint
	runner.hosts["robot-b1"].reachability = remote.Unreachable
	_, err = svc.Release(ctx, service.ReleaseRequest{Env: "prod", Tag: "v1.0.0", Yes: true}, nil)
	if slateerr.ExitCodeOf(err) != slateerr.ExitNetworkOrRemote {
		t.Fatalf("Scenario 3 expected exit code 4, got %d (%v)", slateerr.ExitCodeOf(err), err)
	}
	if se, ok := slateerr.As(err); !ok || !strings.Contains(se.Hint, "内网") {
		t.Fatalf("Scenario 3 expected network/VPN hint in SlateError.Hint, got: %+v", err)
	}

	// Acceptance 4: auth_failed distinct from unreachable in Status
	runner.hosts["robot-a1"].reachability = remote.AuthFailed
	runner.hosts["robot-a1"].authReason = "Permission denied (publickey)"
	stAuth, _ := svc.Status(ctx, "prod", nil)
	for _, ts := range stAuth.Targets {
		if ts.Target == "robot-a1" && ts.Reachability != remote.AuthFailed {
			t.Fatalf("Scenario 4 expected auth_failed for robot-a1, got %s", ts.Reachability)
		}
		if ts.Target == "robot-b1" && ts.Reachability != remote.Unreachable {
			t.Fatalf("Scenario 4 expected unreachable for robot-b1, got %s", ts.Reachability)
		}
	}
}

// TestFailFastOnlyOnReachableFailure covers Acceptance Scenario 7.
func TestFailFastOnlyOnReachableFailure(t *testing.T) {
	ctx := context.Background()
	tomlCfg := `
[environments.prod]
keep_releases = 5

[[environments.prod.targets]]
name = "robot-unreach"
ssh = "deploy@10.0.0.1"
base = "/srv/app"
network = "lab-x"

[[environments.prod.targets]]
name = "robot-fail"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
network = "lab-a"

[[environments.prod.targets]]
name = "robot-next"
ssh = "deploy@10.1.0.12"
base = "/srv/app"
network = "lab-a"
`
	repoDir, cachePath := setupTestRepo(t, tomlCfg)
	runner := &mockRunner{
		hosts: map[string]*mockHost{
			"robot-unreach": {reachability: remote.Unreachable},
			"robot-fail":    {reachability: remote.Reachable, failPreSw: true},
			"robot-next":    {reachability: remote.Reachable},
		},
	}
	svc := service.New(repoDir, "")
	svc.CachePath = cachePath
	svc.RunnerFactory = func(string) remote.Runner { return runner }

	sum, err := svc.Release(ctx, service.ReleaseRequest{Env: "prod", Tag: "v1.0.0", Yes: true}, nil)
	if slateerr.ExitCodeOf(err) != slateerr.ExitFailedBeforeSw {
		t.Fatalf("expected exit code 6, got %d (%v)", slateerr.ExitCodeOf(err), err)
	}
	if runner.hosts["robot-fail"].deployCalls != 1 {
		t.Fatalf("expected robot-fail to be attempted despite robot-unreach being unreachable")
	}
	if runner.hosts["robot-next"].deployCalls != 0 {
		t.Fatalf("expected robot-next to be aborted after robot-fail failed, got %d calls", runner.hosts["robot-next"].deployCalls)
	}
	foundAborted := false
	for _, r := range sum.Results {
		if r.Target == "robot-next" && r.Outcome == release.OutcomeAbortedAfterError {
			foundAborted = true
		}
	}
	if !foundAborted {
		t.Fatalf("expected robot-next outcome %s, got %+v", release.OutcomeAbortedAfterError, sum.Results)
	}
}
