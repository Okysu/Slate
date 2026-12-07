package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	slateerr "github.com/git-slate/git-slate/core/errors"
)

const (
	RepoConfigFileName = "git-slate.toml"
	UserConfigDirName  = "git-slate"
	UserConfigFileName = "config.toml"
)

var (
	reName     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	reAbsPath  = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]+$`)
	reRelPath  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	reSSHHost  = regexp.MustCompile(`^[A-Za-z0-9._@:-]{1,255}$`)
)

// RepoConfig represents the repository-level git-slate.toml shared by the team.
// It must never contain secrets or private key material.
type RepoConfig struct {
	Environments map[string]*Environment `toml:"environments" json:"environments"`
}

// Environment defines deployment settings and targets for a named environment (e.g. prod).
type Environment struct {
	KeepReleases   int          `toml:"keep_releases" json:"keep_releases"`
	SharedFiles    []string     `toml:"shared_files" json:"shared_files"`
	RequiredShared []string     `toml:"required_shared" json:"required_shared"`
	Exclude        []string     `toml:"exclude" json:"exclude"`
	Preflight      []string     `toml:"preflight" json:"preflight"`
	Install        []string     `toml:"install" json:"install"`
	Restart        []string     `toml:"restart" json:"restart"`
	Healthcheck    *Healthcheck `toml:"healthcheck" json:"healthcheck,omitempty"`
	Targets        []Target     `toml:"targets" json:"targets"`
}

// Healthcheck configures the post-restart health verification command.
type Healthcheck struct {
	Cmd         []string `toml:"cmd" json:"cmd"`
	Retries     int      `toml:"retries" json:"retries"`
	IntervalSec int      `toml:"interval_sec" json:"interval_sec"`
}

// Target represents a single deployment host.
type Target struct {
	Name         string   `toml:"name" json:"name"`
	SSH          string   `toml:"ssh" json:"ssh"`
	Port         int      `toml:"port" json:"port"`
	Base         string   `toml:"base" json:"base"`
	Group        string   `toml:"group" json:"group,omitempty"`
	Network      string   `toml:"network" json:"network,omitempty"`
	IdentityFile string   `toml:"identity_file" json:"identity_file,omitempty"`
	SSHOptions   []string `toml:"ssh_options" json:"ssh_options,omitempty"`
}

// UserConfig represents personal settings stored under os.UserConfigDir()/git-slate/config.toml.
type UserConfig struct {
	AuthorName     string   `toml:"author_name" json:"author_name,omitempty"`
	AuthorEmail    string   `toml:"author_email" json:"author_email,omitempty"`
	IdentityFile   string   `toml:"identity_file" json:"identity_file,omitempty"`
	Language       string   `toml:"language" json:"language,omitempty"` // "" / "auto" | "zh-CN" | "en"
	LastProject    string   `toml:"last_project" json:"last_project,omitempty"`
	RecentProjects []string `toml:"recent_projects" json:"recent_projects,omitempty"`
}

// UserDataDir returns the user-level git-slate config/cache directory.
func UserDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"无法定位用户配置目录", err.Error(), "请检查系统环境变量（HOME 或 APPDATA）", err)
	}
	return filepath.Join(base, UserConfigDirName), nil
}

// LoadUserConfig loads personal overrides from the user-level config directory.
// Missing file returns an empty UserConfig without error.
func LoadUserConfig() (*UserConfig, string, error) {
	dir, err := UserDataDir()
	if err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, UserConfigFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &UserConfig{}, path, nil
		}
		return nil, path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"读取用户配置失败", err.Error(), "检查文件权限: "+path, err)
	}
	var cfg UserConfig
	meta, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, path, formatTOMLError(path, err)
	}
	if undec := meta.Undecoded(); len(undec) > 0 {
		return nil, path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"用户配置包含未知字段", fmt.Sprintf("%s 中存在未识别键: %s", path, undec[0].String()),
			"请删除或更正未知配置项", nil)
	}
	return &cfg, path, nil
}

// SaveUserConfig writes personal settings to os.UserConfigDir()/git-slate/config.toml.
func SaveUserConfig(cfg *UserConfig) (string, error) {
	dir, err := UserDataDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"创建用户配置目录失败", err.Error(), "", err)
	}
	path := filepath.Join(dir, UserConfigFileName)
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(cfg); err != nil {
		return path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"序列化用户配置失败", err.Error(), "", err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"写入用户配置失败", err.Error(), "", err)
	}
	return path, nil
}

// DefaultTemplate is the starter git-slate.toml generated by `git slate init`.
const DefaultTemplate = `# git-slate.toml — 团队共用部署清单（提交入库，不含任何密钥，发布时自动排除）

[environments.prod]
keep_releases = 5
shared_files = [".env"]
required_shared = [".env"]
exclude = ["tests/**", "docs/**"]
# preflight = ["node", "scripts/smoke.js"]
# install = ["npm", "ci", "--omit=dev"]
# restart = ["systemctl", "--user", "restart", "app"]
# healthcheck = { cmd = ["curl", "-fsS", "http://127.0.0.1:8080/health"], retries = 10, interval_sec = 3 }

[[environments.prod.targets]]
name = "node-a1"
ssh = "deploy@10.1.0.11"
port = 22
base = "/srv/app"
group = "web"
network = "site-a"
`

// WriteTemplate creates a starter git-slate.toml in dir (refuses overwrite unless force is true).
func WriteTemplate(dir string, force bool) (string, error) {
	path := filepath.Join(dir, RepoConfigFileName)
	if !force {
		if _, err := os.Stat(path); err == nil {
			return path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
				"配置文件已存在", path, "如需覆盖请传入 --force", nil)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"创建目录失败", err.Error(), "", err)
	}
	if err := os.WriteFile(path, []byte(DefaultTemplate), 0o644); err != nil {
		return path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"写入配置文件失败", err.Error(), "", err)
	}
	return path, nil
}

// LoadRepoConfig loads and validates <repoRoot>/git-slate.toml (or customPath if non-empty).
func LoadRepoConfig(repoRoot, customPath string) (*RepoConfig, string, error) {
	path := customPath
	if path == "" {
		path = filepath.Join(repoRoot, RepoConfigFileName)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, path, slateerr.New(slateerr.CodeConfigNotFound, slateerr.ExitConfigOrArgError,
				"未找到配置文件", path, "", err)
		}
		return nil, path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"读取配置文件失败", err.Error(), "检查文件权限: "+path, err)
	}
	var cfg RepoConfig
	meta, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, path, formatTOMLError(path, err)
	}
	if undec := meta.Undecoded(); len(undec) > 0 {
		keys := make([]string, 0, len(undec))
		for _, k := range undec {
			keys = append(keys, k.String())
		}
		return nil, path, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"配置文件包含未知字段", fmt.Sprintf("%s 中存在未识别键: %s", path, strings.Join(keys, ", ")),
			"请对照文档检查键名拼写", nil)
	}
	applyDefaults(&cfg)
	if err := ValidateRepoConfig(&cfg, path); err != nil {
		return nil, path, err
	}
	return &cfg, path, nil
}

func applyDefaults(cfg *RepoConfig) {
	for _, env := range cfg.Environments {
		if env == nil {
			continue
		}
		if env.KeepReleases == 0 {
			env.KeepReleases = 5
		}
		if env.Healthcheck != nil && len(env.Healthcheck.Cmd) > 0 {
			if env.Healthcheck.Retries == 0 {
				env.Healthcheck.Retries = 10
			}
			if env.Healthcheck.IntervalSec == 0 {
				env.Healthcheck.IntervalSec = 3
			}
		}
		for i := range env.Targets {
			if env.Targets[i].Port == 0 {
				env.Targets[i].Port = 22
			}
		}
	}
}

// ValidateRepoConfig validates all environment and target fields.
func ValidateRepoConfig(cfg *RepoConfig, path string) error {
	if cfg == nil || len(cfg.Environments) == 0 {
		return slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"配置缺少环境定义", fmt.Sprintf("%s 中未定义任何 [environments.<name>]", path),
			"请至少配置一个环境与一台目标机器", nil)
	}
	envNames := make([]string, 0, len(cfg.Environments))
	for k := range cfg.Environments {
		envNames = append(envNames, k)
	}
	sort.Strings(envNames)

	for _, envName := range envNames {
		if !reName.MatchString(envName) {
			return cfgErr(path, "environments."+envName, "环境名称仅允许字母、数字、点、横线和下划线")
		}
		env := cfg.Environments[envName]
		if env == nil {
			return cfgErr(path, "environments."+envName, "环境配置为空")
		}
		if env.KeepReleases < 1 {
			return cfgErr(path, fmt.Sprintf("environments.%s.keep_releases", envName), "必须大于等于 1")
		}
		for _, sf := range env.SharedFiles {
			if err := validateRelPath(sf); err != nil {
				return cfgErr(path, fmt.Sprintf("environments.%s.shared_files", envName), err.Error())
			}
		}
		for _, rf := range env.RequiredShared {
			if err := validateRelPath(rf); err != nil {
				return cfgErr(path, fmt.Sprintf("environments.%s.required_shared", envName), err.Error())
			}
		}
		if env.Healthcheck != nil && len(env.Healthcheck.Cmd) > 0 {
			if env.Healthcheck.Retries < 1 {
				return cfgErr(path, fmt.Sprintf("environments.%s.healthcheck.retries", envName), "必须大于等于 1")
			}
			if env.Healthcheck.IntervalSec < 1 {
				return cfgErr(path, fmt.Sprintf("environments.%s.healthcheck.interval_sec", envName), "必须大于等于 1")
			}
		}
		if len(env.Targets) == 0 {
			return cfgErr(path, fmt.Sprintf("environments.%s.targets", envName), "至少需要配置一台目标机器")
		}
		seen := make(map[string]bool)
		for i, t := range env.Targets {
			prefix := fmt.Sprintf("environments.%s.targets[%d]", envName, i)
			if !reName.MatchString(t.Name) {
				return cfgErr(path, prefix+".name", "机器名称无效或为空")
			}
			if seen[t.Name] {
				return cfgErr(path, prefix+".name", fmt.Sprintf("机器名称 %q 重复", t.Name))
			}
			seen[t.Name] = true
			if !reSSHHost.MatchString(t.SSH) || strings.HasPrefix(t.SSH, "-") {
				return cfgErr(path, prefix+".ssh", "SSH 地址格式无效（如 deploy@10.1.0.11）")
			}
			if t.Port < 1 || t.Port > 65535 {
				return cfgErr(path, prefix+".port", "端口必须在 1-65535 之间")
			}
			if !reAbsPath.MatchString(t.Base) || strings.Contains(t.Base, "..") {
				return cfgErr(path, prefix+".base", "远端目录必须是安全的绝对路径且不含 '..'")
			}
			for _, opt := range t.SSHOptions {
				low := strings.ToLower(strings.ReplaceAll(opt, " ", ""))
				if strings.Contains(low, "forwardagent=yes") || strings.TrimSpace(opt) == "-A" {
					return slateerr.New(slateerr.CodeHardUnsafeOption, slateerr.ExitHardCheckFailed,
						"禁止启用 SSH Agent Forwarding",
						fmt.Sprintf("%s.ssh_options 中包含不安全选项 %q", prefix, opt),
						"交付机必须保持零真源凭证，请移除 ForwardAgent=yes / -A", nil)
				}
			}
		}
	}
	return nil
}

// FindTarget locates a target by name across all environments (or within a specific env if non-empty).
func (c *RepoConfig) FindTarget(envName, targetName string) (string, *Environment, *Target, error) {
	if envName != "" {
		env, ok := c.Environments[envName]
		if !ok {
			return "", nil, nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
				"未找到环境", fmt.Sprintf("环境 %q 未在 git-slate.toml 中定义", envName),
				"请检查环境名拼写", nil)
		}
		for i := range env.Targets {
			if env.Targets[i].Name == targetName {
				return envName, env, &env.Targets[i], nil
			}
		}
		return "", nil, nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"未找到目标机器", fmt.Sprintf("环境 %q 下不存在机器 %q", envName, targetName), "", nil)
	}
	var matches []string
	var matchedEnv string
	var matchedE *Environment
	var matchedT *Target
	for eName, env := range c.Environments {
		for i := range env.Targets {
			if env.Targets[i].Name == targetName {
				matches = append(matches, eName)
				matchedEnv = eName
				matchedE = env
				matchedT = &env.Targets[i]
			}
		}
	}
	if len(matches) == 0 {
		return "", nil, nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"未找到目标机器", fmt.Sprintf("所有环境中均不存在机器 %q", targetName), "", nil)
	}
	if len(matches) > 1 {
		sort.Strings(matches)
		return "", nil, nil, slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"目标机器名在多个环境中重复", fmt.Sprintf("机器 %q 同时存在于环境: %s", targetName, strings.Join(matches, ", ")),
			"请通过 --env 指定环境名", nil)
	}
	return matchedEnv, matchedE, matchedT, nil
}

func validateRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "..") || !reRelPath.MatchString(p) {
		return fmt.Errorf("路径 %q 必须是安全的相对路径且不含 '..'", p)
	}
	return nil
}

func cfgErr(path, key, msg string) error {
	return slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
		"配置校验失败", fmt.Sprintf("%s [%s]: %s", path, key, msg),
		"请修正 git-slate.toml 后重试", nil)
}

func formatTOMLError(path string, err error) error {
	if pe, ok := err.(toml.ParseError); ok {
		return slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
			"TOML 语法错误", fmt.Sprintf("%s 第 %d 行: %s", path, pe.Position.Line, pe.Message),
			"请检查该行附近的 TOML 语法", err)
	}
	return slateerr.New(slateerr.CodeConfigInvalid, slateerr.ExitConfigOrArgError,
		"TOML 解析失败", fmt.Sprintf("%s: %s", path, err.Error()),
		"请检查配置文件语法", err)
}
