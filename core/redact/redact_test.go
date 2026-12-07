package redact

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	samples := []string{
		"https://alice:supersecretpass123@codeup.aliyun.com/org/repo.git",
		"token=ghp_1234567890abcdefghijklmnop",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nabcdef123456\n-----END OPENSSH PRIVATE KEY-----",
	}
	secrets := []string{
		"supersecretpass123",
		"ghp_1234567890abcdefghijklmnop",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		"abcdef123456",
	}
	for i, s := range samples {
		got := Text(s)
		if strings.Contains(got, secrets[i]) {
			t.Errorf("sample %d leaked secret %q in output: %s", i, secrets[i], got)
		}
	}
}

func TestMaskToken(t *testing.T) {
	if got := MaskToken("abcdef123456"); got != "ab****56" {
		t.Fatalf("expected ab****56, got %s", got)
	}
	if got := MaskToken("abc"); got != "****" {
		t.Fatalf("expected ****, got %s", got)
	}
}
