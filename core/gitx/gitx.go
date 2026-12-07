package gitx

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/redact"
)

// MandatoryExcludes are hard-coded exclusion patterns that cannot be disabled by any configuration.
var MandatoryExcludes = []string{
	".env",
	".env.*",
	"**/.env",
	"**/.env.*",
	"*.pem",
	"**/*.pem",
	".git",
	".git/**",
	"**/.git",
	"**/.git/**",
	"git-slate.toml",
}

// inheritedGitVars are stripped before invoking git internally so external subcommand
// invocations (subdirectories, git -C, hooks) do not pollute internal operations.
var inheritedGitVars = map[string]bool{
	"GIT_DIR":                          true,
	"GIT_WORK_TREE":                    true,
	"GIT_INDEX_FILE":                   true,
	"GIT_PREFIX":                       true,
	"GIT_OBJECT_DIRECTORY":             true,
	"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
	"GIT_COMMON_DIR":                   true,
}

// Client wraps system git invocations using argument arrays (never via shell).
type Client struct {
	GitBin  string
	WorkDir string
}

// NewClient constructs a gitx Client rooted at workDir (defaults to current working directory).
func NewClient(workDir string) *Client {
	return &Client{
		GitBin:  "git",
		WorkDir: workDir,
	}
}

// SanitizedEnv returns os.Environ() with inherited GIT_* repository variables removed.
func SanitizedEnv(extra ...string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok && inheritedGitVars[k] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

// Run executes git with the provided arguments and returns stdout, stderr, and error.
func (c *Client) Run(ctx context.Context, args ...string) (string, string, error) {
	bin := c.GitBin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if c.WorkDir != "" {
		cmd.Dir = c.WorkDir
	}
	cmd.Env = SanitizedEnv()
	HideWindow(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return strings.TrimRight(stdout.String(), "\r\n"), redact.Text(strings.TrimRight(stderr.String(), "\r\n")), err
}

// Version returns the installed git version string and parsed major/minor numbers.
func (c *Client) Version(ctx context.Context) (string, int, int, error) {
	out, _, err := c.Run(ctx, "--version")
	if err != nil {
		return "", 0, 0, slateerr.New(slateerr.CodeEnvMissingTool, slateerr.ExitConfigOrArgError,
			"未检测到 Git", "无法执行 git --version", "请先安装 Git (>= 2.30)", err)
	}
	re := regexp.MustCompile(`(\d+)\.(\d+)`)
	m := re.FindStringSubmatch(out)
	if len(m) < 3 {
		return out, 0, 0, nil
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	return out, maj, min, nil
}

// RepoRoot resolves the top-level working tree path (respecting subdirectories and git -C).
func (c *Client) RepoRoot(ctx context.Context) (string, error) {
	out, stderr, err := c.Run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", slateerr.New(slateerr.CodeEnvNotGitRepo, slateerr.ExitConfigOrArgError,
			"当前目录不是 Git 仓库", stderr, "请切换到项目 Git 仓库目录内执行", err)
	}
	return out, nil
}

// IsWorktreeClean verifies that the working tree and index have no uncommitted changes.
func (c *Client) IsWorktreeClean(ctx context.Context) (bool, string, error) {
	out, stderr, err := c.Run(ctx, "status", "--porcelain")
	if err != nil {
		return false, "", slateerr.New(slateerr.CodeEnvNotGitRepo, slateerr.ExitConfigOrArgError,
			"检查工作区状态失败", stderr, "", err)
	}
	return strings.TrimSpace(out) == "", out, nil
}

// UserIdentity reads git config user.name and user.email.
func (c *Client) UserIdentity(ctx context.Context) (name, email string) {
	n, _, _ := c.Run(ctx, "config", "--get", "user.name")
	e, _, _ := c.Run(ctx, "config", "--get", "user.email")
	return strings.TrimSpace(n), strings.TrimSpace(e)
}

// ResolveTagCommit returns the 40-char commit SHA pointed to by a local tag.
func (c *Client) ResolveTagCommit(ctx context.Context, tag string) (string, error) {
	ref := "refs/tags/" + tag + "^{commit}"
	out, stderr, err := c.Run(ctx, "rev-parse", "--verify", ref)
	if err != nil {
		return "", slateerr.New(slateerr.CodeHardTagNotOnOrigin, slateerr.ExitHardCheckFailed,
			"本地不存在该标签", fmt.Sprintf("无法解析标签 %q: %s", tag, stderr),
			"请先 git fetch origin --tags 确认标签存在", err)
	}
	return strings.TrimSpace(out), nil
}

// TagExistsOnOrigin checks read-only via git ls-remote whether the tag exists on origin
// and points to the same commit SHA as the local tag.
func (c *Client) TagExistsOnOrigin(ctx context.Context, tag, localSHA string) error {
	out, stderr, err := c.Run(ctx, "ls-remote", "--tags", "origin", "refs/tags/"+tag, "refs/tags/"+tag+"^{}")
	if err != nil {
		return slateerr.New(slateerr.CodeHardTagNotOnOrigin, slateerr.ExitHardCheckFailed,
			"无法校验真源标签", fmt.Sprintf("查询 origin 标签 %q 失败: %s", tag, stderr),
			"请确认已配置 origin 且网络可访问真源仓库", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var peeledSHA, directSHA string
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "refs/tags/"+tag+"^{}" {
			peeledSHA = fields[0]
		} else if fields[1] == "refs/tags/"+tag {
			directSHA = fields[0]
		}
	}
	remoteSHA := peeledSHA
	if remoteSHA == "" {
		remoteSHA = directSHA
	}
	if remoteSHA == "" {
		return slateerr.New(slateerr.CodeHardTagNotOnOrigin, slateerr.ExitHardCheckFailed,
			"标签未推送至真源", fmt.Sprintf("真源 origin 上不存在标签 %q", tag),
			fmt.Sprintf("请先执行 git push origin %s 将标签推送到真源后再发布", tag), nil)
	}
	if localSHA != "" && remoteSHA != localSHA {
		return slateerr.New(slateerr.CodeHardTagNotOnOrigin, slateerr.ExitHardCheckFailed,
			"本地标签与真源不一致", fmt.Sprintf("本地 %q=%s，但 origin=%s", tag, shortSHA(localSHA), shortSHA(remoteSHA)),
			"请执行 git fetch origin --tags --force 同步真源标签", nil)
	}
	return nil
}

// TagSummary describes a git tag for CLI/GUI selection.
type TagSummary struct {
	Name    string `json:"name"`
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Date    string `json:"date"`
}

// ListTags returns local tags sorted by creator date descending.
func (c *Client) ListTags(ctx context.Context, limit int) ([]TagSummary, error) {
	out, stderr, err := c.Run(ctx, "for-each-ref",
		"--sort=-creatordate",
		"--format=%(refname:short)\t%(*objectname)\t%(objectname)\t%(creatordate:iso-strict)\t%(contents:subject)",
		"refs/tags")
	if err != nil {
		return nil, slateerr.New(slateerr.CodeEnvNotGitRepo, slateerr.ExitConfigOrArgError,
			"读取标签列表失败", stderr, "", err)
	}
	if strings.TrimSpace(out) == "" {
		return []TagSummary{}, nil
	}
	lines := strings.Split(out, "\n")
	res := make([]TagSummary, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 5)
		if len(parts) < 5 {
			continue
		}
		sha := parts[1]
		if sha == "" {
			sha = parts[2]
		}
		res = append(res, TagSummary{
			Name:    parts[0],
			SHA:     shortSHA(sha),
			Date:    parts[3],
			Subject: parts[4],
		})
		if limit > 0 && len(res) >= limit {
			break
		}
	}
	return res, nil
}

// ArchiveStats reports how many files were included/excluded during archive streaming.
type ArchiveStats struct {
	IncludedFiles int
	ExcludedFiles int
	TotalBytes    int64
}

// StreamFilteredArchive runs `git archive --format=tar <tag>`, filters out mandatory
// and user-configured exclude globs using Go's archive/tar + doublestar, and writes
// a gzipped tar stream to dst. It never modifies the working tree and does not need a local tar binary.
func (c *Client) StreamFilteredArchive(ctx context.Context, tag string, excludes []string, dst io.Writer) (ArchiveStats, error) {
	var stats ArchiveStats
	bin := c.GitBin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.CommandContext(ctx, bin, "archive", "--format=tar", "refs/tags/"+tag)
	if c.WorkDir != "" {
		cmd.Dir = c.WorkDir
	}
	cmd.Env = SanitizedEnv()
	HideWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return stats, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return stats, slateerr.New(slateerr.CodeEnvMissingTool, slateerr.ExitConfigOrArgError,
			"启动 git archive 失败", err.Error(), "", err)
	}

	allExcludes := make([]string, 0, len(MandatoryExcludes)+len(excludes))
	allExcludes = append(allExcludes, MandatoryExcludes...)
	allExcludes = append(allExcludes, excludes...)

	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	tr := tar.NewReader(stdout)

	var streamErr error
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			streamErr = fmt.Errorf("读取 git archive 流失败: %w", err)
			break
		}
		cleanName := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if cleanName == "." || cleanName == "" || hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if ShouldExclude(cleanName, allExcludes) {
			stats.ExcludedFiles++
			continue
		}
		hdr.Name = cleanName
		if err := tw.WriteHeader(hdr); err != nil {
			streamErr = fmt.Errorf("写入发布归档头失败: %w", err)
			break
		}
		if hdr.Size > 0 {
			n, err := io.Copy(tw, tr)
			if err != nil {
				streamErr = fmt.Errorf("写入发布归档内容失败: %w", err)
				break
			}
			stats.TotalBytes += n
		}
		if hdr.Typeflag == tar.TypeReg {
			stats.IncludedFiles++
		}
	}

	// Drain any trailing tar padding bytes so `git archive` never blocks on stdout before Wait().
	_, _ = io.Copy(io.Discard, stdout)

	closeTwErr := tw.Close()
	closeGzErr := gz.Close()
	waitErr := cmd.Wait()

	if streamErr != nil {
		return stats, streamErr
	}
	if closeTwErr != nil {
		return stats, closeTwErr
	}
	if closeGzErr != nil {
		return stats, closeGzErr
	}
	if waitErr != nil {
		return stats, slateerr.New(slateerr.CodeHardTagNotOnOrigin, slateerr.ExitHardCheckFailed,
			"git archive 打包失败", redact.Text(strings.TrimSpace(stderr.String())), "", waitErr)
	}
	return stats, nil
}

// ShouldExclude evaluates a forward-slash archive path against glob patterns consistently across OSes.
func ShouldExclude(relPath string, patterns []string) bool {
	p := path.Clean(strings.TrimPrefix(strings.ReplaceAll(relPath, "\\", "/"), "./"))
	base := path.Base(p)
	for _, raw := range patterns {
		pat := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
		if pat == "" {
			continue
		}
		if ok, _ := doublestar.Match(pat, p); ok {
			return true
		}
		// Match basename for simple patterns without slash (e.g. "*.pem", ".env*")
		if !strings.Contains(pat, "/") {
			if ok, _ := doublestar.Match(pat, base); ok {
				return true
			}
		}
		// If pattern ends with "/**" also match the directory itself
		if strings.HasSuffix(pat, "/**") {
			dirPat := strings.TrimSuffix(pat, "/**")
			if ok, _ := doublestar.Match(dirPat, p); ok {
				return true
			}
		}
	}
	return false
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
