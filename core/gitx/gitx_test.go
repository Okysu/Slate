package gitx

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamFilteredArchiveExcludesMandatoryAndCustom(t *testing.T) {
	ctx := context.Background()
	originDir := filepath.Join(t.TempDir(), "origin.git")
	repoDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	gOrigin := NewClient("")
	if _, stderr, err := gOrigin.Run(ctx, "init", "--bare", originDir); err != nil {
		t.Fatalf("init bare origin: %v %s", err, stderr)
	}

	g := NewClient(repoDir)
	mustRun := func(args ...string) {
		t.Helper()
		if _, stderr, err := g.Run(ctx, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, stderr)
		}
	}
	mustRun("init", "-b", "main")
	mustRun("config", "user.name", "Tester")
	mustRun("config", "user.email", "tester@example.com")
	mustRun("remote", "add", "origin", originDir)

	files := map[string]string{
		"app.txt":           "hello",
		".env":              "SECRET=1",
		"certs/key.pem":     "KEY",
		"git-slate.toml":    "[environments.prod]",
		"tests/unit_test.go": "package tests",
	}
	for rel, content := range files {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte(content), 0o600)
	}
	mustRun("add", ".")
	mustRun("commit", "-m", "initial")
	mustRun("tag", "v1.0.0")
	mustRun("push", "origin", "main", "v1.0.0")

	sha, err := g.ResolveTagCommit(ctx, "v1.0.0")
	if err != nil {
		t.Fatalf("ResolveTagCommit: %v", err)
	}
	if err := g.TagExistsOnOrigin(ctx, "v1.0.0", sha); err != nil {
		t.Fatalf("TagExistsOnOrigin: %v", err)
	}

	var buf bytes.Buffer
	_, err = g.StreamFilteredArchive(ctx, "v1.0.0", []string{"tests/**"}, &buf)
	if err != nil {
		t.Fatalf("StreamFilteredArchive: %v", err)
	}

	gz, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	gotFiles := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		gotFiles[hdr.Name] = true
	}
	if !gotFiles["app.txt"] {
		t.Fatalf("expected app.txt in archive, got %v", gotFiles)
	}
	for _, forbidden := range []string{".env", "certs/key.pem", "git-slate.toml", "tests/unit_test.go"} {
		if gotFiles[forbidden] {
			t.Errorf("forbidden file %s should have been excluded from archive", forbidden)
		}
	}
}
