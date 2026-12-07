package config

import (
	"os"
	"path/filepath"
	"testing"

	slateerr "github.com/git-slate/git-slate/core/errors"
)

func TestLoadRepoConfigValid(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[environments.prod]
keep_releases = 5
shared_files = [".env"]
required_shared = [".env"]
exclude = ["tests/**", "docs/dev/**"]
preflight = ["node", "scripts/smoke.js"]
install = ["npm", "ci", "--omit=dev"]
restart = ["systemctl", "--user", "restart", "app"]
healthcheck = { cmd = ["curl", "-fsS", "http://127.0.0.1:8080/health"], retries = 10, interval_sec = 3 }

[[environments.prod.targets]]
name = "robot-a1"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
group = "robot"
network = "lab-a"

[[environments.prod.targets]]
name = "robot-b1"
ssh = "deploy@10.2.0.11"
base = "/srv/app"
group = "robot"
network = "lab-b"
`
	if err := os.WriteFile(filepath.Join(dir, RepoConfigFileName), []byte(tomlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadRepoConfig(dir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	env := cfg.Environments["prod"]
	if env == nil || len(env.Targets) != 2 {
		t.Fatalf("expected 2 targets in prod")
	}
	if env.Targets[0].Network != "lab-a" || env.Targets[0].Port != 22 {
		t.Fatalf("unexpected target[0]: %+v", env.Targets[0])
	}
}

func TestRejectForwardAgent(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[environments.prod]
[[environments.prod.targets]]
name = "robot-a1"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
ssh_options = ["ForwardAgent=yes"]
`
	_ = os.WriteFile(filepath.Join(dir, RepoConfigFileName), []byte(tomlContent), 0o600)
	_, _, err := LoadRepoConfig(dir, "")
	if err == nil {
		t.Fatal("expected error when ForwardAgent=yes is configured")
	}
	if slateerr.ExitCodeOf(err) != slateerr.ExitHardCheckFailed {
		t.Fatalf("expected exit code 3, got %d (%v)", slateerr.ExitCodeOf(err), err)
	}
}

func TestRejectUnknownKey(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[environments.prod]
unknown_field = true
[[environments.prod.targets]]
name = "robot-a1"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
`
	_ = os.WriteFile(filepath.Join(dir, RepoConfigFileName), []byte(tomlContent), 0o600)
	_, _, err := LoadRepoConfig(dir, "")
	if err == nil {
		t.Fatal("expected unknown key error")
	}
	if slateerr.ExitCodeOf(err) != slateerr.ExitConfigOrArgError {
		t.Fatalf("expected exit code 2, got %d", slateerr.ExitCodeOf(err))
	}
}
