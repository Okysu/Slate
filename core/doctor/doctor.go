package doctor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/git-slate/git-slate/core/config"
	"github.com/git-slate/git-slate/core/gitx"
	"github.com/git-slate/git-slate/core/version"
)

// CheckItem represents a single diagnostic check result.
type CheckItem struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | warn | error
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// Report is the aggregated doctor output.
type Report struct {
	Version version.BuildInfo `json:"version"`
	Checks  []CheckItem       `json:"checks"`
}

// Run executes all local environment, git integration, and configuration checks.
func Run(ctx context.Context, workDir, customCfgPath string) *Report {
	rep := &Report{
		Version: version.Current(),
	}
	git := gitx.NewClient(workDir)

	// 1. Git version (>= 2.30)
	verStr, maj, min, err := git.Version(ctx)
	if err != nil {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "git", Status: "error", Detail: "未找到 git", Hint: "请安装 Git >= 2.30",
		})
	} else if maj < 2 || (maj == 2 && min < 30) {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "git", Status: "warn", Detail: verStr, Hint: "建议升级至 Git >= 2.30",
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "git", Status: "ok", Detail: verStr,
		})
	}

	// 2. OpenSSH client
	sshPath, sshErr := exec.LookPath("ssh")
	if sshErr != nil {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "ssh", Status: "error", Detail: "未找到 ssh 客户端", Hint: "请安装或启用系统 OpenSSH 客户端",
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "ssh", Status: "ok", Detail: sshPath,
		})
	}

	// 3. Git user identity (or user-level override)
	userCfg, _, _ := config.LoadUserConfig()
	gName, gEmail := git.UserIdentity(ctx)
	if userCfg != nil && userCfg.AuthorName != "" {
		gName = userCfg.AuthorName
	}
	if userCfg != nil && userCfg.AuthorEmail != "" {
		gEmail = userCfg.AuthorEmail
	}
	if gName == "" {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "identity", Status: "error", Detail: "未配置发布者署名（git config user.name 为空）",
			Hint: "请执行 git config --global user.name \"你的名字\" && git config --global user.email \"你的邮箱\"",
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "identity", Status: "ok", Detail: fmt.Sprintf("%s <%s>", gName, gEmail),
		})
	}

	// 4. Repository & git-slate.toml
	root, rootErr := git.RepoRoot(ctx)
	if rootErr != nil {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "repo_config", Status: "warn", Detail: "当前不在 Git 仓库中",
		})
	} else {
		cfgPathArg := customCfgPath
		if cfgPathArg == "" && workDir != "" {
			candidate := filepath.Join(workDir, config.RepoConfigFileName)
			if _, statErr := os.Stat(candidate); statErr == nil {
				cfgPathArg = candidate
			}
		}
		_, cfgPath, cfgErr := config.LoadRepoConfig(root, cfgPathArg)
		if cfgErr != nil {
			rep.Checks = append(rep.Checks, CheckItem{
				Name: "repo_config", Status: "error", Detail: cfgErr.Error(),
			})
		} else {
			rep.Checks = append(rep.Checks, CheckItem{
				Name: "repo_config", Status: "ok", Detail: cfgPath,
			})
		}
	}

	// 5. alias.slate conflict check
	aliasVal, _, aliasErr := git.Run(ctx, "config", "--get", "alias.slate")
	if aliasErr == nil && strings.TrimSpace(aliasVal) != "" {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "alias.slate", Status: "warn",
			Detail: fmt.Sprintf("检测到 git alias.slate = %q，会覆盖外部子命令 git slate", aliasVal),
			Hint:   "请执行 git config --global --unset alias.slate",
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "alias.slate", Status: "ok", Detail: "无 alias.slate 冲突",
		})
	}

	// 6. Multiple git-slate binaries in PATH
	cliMatches := findAllInPATH("git-slate")
	if len(cliMatches) > 1 {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "path_duplicates", Status: "warn",
			Detail: "PATH 中存在多个 git-slate: " + strings.Join(cliMatches, ", "),
			Hint:   "建议只保留一个安装路径以免版本不一致",
		})
	} else if len(cliMatches) == 1 {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "path_cli", Status: "ok", Detail: cliMatches[0],
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "path_cli", Status: "warn", Detail: "PATH 中未找到 git-slate",
			Hint: "将安装目录加入用户 PATH 后即可直接使用 git slate",
		})
	}

	// 7. git-slate-desktop must NOT be in PATH
	guiMatches := findAllInPATH("git-slate-desktop")
	if len(guiMatches) > 0 {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "gui_not_in_path", Status: "warn",
			Detail: "检测到桌面程序 git-slate-desktop 位于 PATH 中: " + strings.Join(guiMatches, ", "),
			Hint:   "请将 git-slate-desktop 移出 PATH，仅保留 bin/ 目录中的 git-slate",
		})
	} else {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "gui_not_in_path", Status: "ok", Detail: "git-slate-desktop 未进入 PATH",
		})
	}

	// 8. Windows help tip
	if runtime.GOOS == "windows" {
		rep.Checks = append(rep.Checks, CheckItem{
			Name: "help_hint", Status: "ok",
			Detail: "Windows 下查看帮助请使用 git slate -h 或 git slate help <cmd>",
		})
	}

	return rep
}

func findAllInPATH(baseName string) []string {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return nil
	}
	names := []string{baseName}
	if runtime.GOOS == "windows" {
		names = []string{baseName + ".exe", baseName}
	}
	seen := make(map[string]bool)
	var found []string
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		for _, n := range names {
			full := filepath.Join(dir, n)
			info, err := os.Stat(full)
			if err == nil && !info.IsDir() {
				clean := filepath.Clean(full)
				if !seen[clean] {
					seen[clean] = true
					found = append(found, clean)
				}
			}
		}
	}
	return found
}
