package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGitSlateExternalSubcommand(t *testing.T) {
	binDir := t.TempDir()
	binName := "git-slate"
	if runtime.GOOS == "windows" {
		binName = "git-slate.exe"
	}
	binPath := filepath.Join(binDir, binName)

	buildCmd := exec.Command("go", "build", "-o", binPath, "../cmd/git-slate")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build git-slate failed: %v\n%s", err, string(out))
	}

	env := append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// 1. Direct invocation: git-slate version --json
	c1 := exec.Command(binPath, "version", "--json")
	c1.Env = env
	out1, err := c1.CombinedOutput()
	if err != nil {
		t.Fatalf("git-slate version failed: %v\n%s", err, string(out1))
	}

	// 2. Git external subcommand: git slate version --json
	c2 := exec.Command("git", "slate", "version", "--json")
	c2.Env = env
	out2, err := c2.CombinedOutput()
	if err != nil {
		t.Fatalf("git slate version failed: %v\n%s", err, string(out2))
	}
	if strings.TrimSpace(string(out1)) != strings.TrimSpace(string(out2)) {
		t.Fatalf("git-slate and git slate output mismatch:\n%s\nvs\n%s", string(out1), string(out2))
	}

	// 3. git -C <subdir> slate version --json
	subDir := filepath.Join(t.TempDir(), "nested", "dir")
	_ = os.MkdirAll(subDir, 0o755)
	c3 := exec.Command("git", "-C", subDir, "slate", "version", "--json")
	c3.Env = env
	out3, err := c3.CombinedOutput()
	if err != nil {
		t.Fatalf("git -C slate version failed: %v\n%s", err, string(out3))
	}
	if strings.TrimSpace(string(out1)) != strings.TrimSpace(string(out3)) {
		t.Fatalf("git -C slate output mismatch:\n%s\nvs\n%s", string(out1), string(out3))
	}

	// 4. Bilingual help via pre-scanned --lang flag & GIT_SLATE_LANG
	cZH := exec.Command(binPath, "--lang", "zh-CN", "-h")
	cZH.Env = env
	outZH, err := cZH.CombinedOutput()
	if err != nil {
		t.Fatalf("--lang zh-CN -h failed: %v\n%s", err, string(outZH))
	}
	if !strings.Contains(string(outZH), "零真源凭证") {
		t.Fatalf("expected zh-CN help output, got:\n%s", string(outZH))
	}

	cEN := exec.Command(binPath, "--lang", "en", "-h")
	cEN.Env = env
	outEN, err := cEN.CombinedOutput()
	if err != nil {
		t.Fatalf("--lang en -h failed: %v\n%s", err, string(outEN))
	}
	if !strings.Contains(string(outEN), "Zero-source-credential") {
		t.Fatalf("expected en help output, got:\n%s", string(outEN))
	}

	// 5. Cross-language --json stability: identical field names & values for version
	jZH, _ := exec.Command(binPath, "--lang", "zh-CN", "version", "--json").CombinedOutput()
	jEN, _ := exec.Command(binPath, "--lang", "en", "version", "--json").CombinedOutput()
	if strings.TrimSpace(string(jZH)) != strings.TrimSpace(string(jEN)) {
		t.Fatalf("--json output differed across languages:\nzh:\n%s\nen:\n%s", string(jZH), string(jEN))
	}
}
