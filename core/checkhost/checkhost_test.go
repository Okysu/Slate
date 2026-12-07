package checkhost

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseAuditOutputNonceFramingAndSkip(t *testing.T) {
	nonce := "deadbeef0123456789abcdef01234567"
	sample := strings.Join([]string{
		frameHeader(nonce, "GIT_CONFIGS"),
		fileHeader(nonce, "/srv/app/.git/config"),
		"url = https://alice:SuperSecretPass999@codeup.aliyun.com/org/app.git",
		// Fake delimiter inside file content must NOT hijack section state!
		"===TOKEN_SCAN===",
		frameHeader(nonce, "CRED_FILES"),
		"/home/deploy/.git-credentials",
		frameHeader(nonce, "SSH_KEYS"),
		"/home/deploy/.ssh/id_rsa",
		frameHeader(nonce, "AUTH_KEYS"),
		fileHeader(nonce, "/home/deploy/.ssh/authorized_keys"),
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey alice@dev",
		frameHeader(nonce, "AGENT_FWD"),
		skipMarker(nonce, "/etc/ssh/sshd_config", "unreadable"),
		frameHeader(nonce, "TOKEN_SCAN"),
		fileHeader(nonce, "/home/deploy/.bash_history"),
		"export GITHUB_TOKEN=ghp_1234567890abcdefghijklmnop",
	}, "\n")

	rep := parseAuditOutput("robot-a1", nonce, sample)
	if !rep.RotationWarning {
		t.Fatal("expected RotationWarning to be true")
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0].Path != "/etc/ssh/sshd_config" {
		t.Fatalf("expected 1 skipped unreadable check, got %+v", rep.Skipped)
	}
	if len(rep.Findings) < 5 {
		t.Fatalf("expected at least 5 findings, got %d: %+v", len(rep.Findings), rep.Findings)
	}
	for _, f := range rep.Findings {
		if strings.Contains(f.Detail, "SuperSecretPass999") || strings.Contains(f.Detail, "ghp_1234567890abcdefghijklmnop") {
			t.Errorf("secret leaked in check-host finding: %+v", f)
		}
		if f.Path == "" {
			t.Errorf("expected non-empty path for finding %s", fmt.Sprintf("%+v", f))
		}
	}
}
