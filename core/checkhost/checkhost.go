package checkhost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/redact"
	"github.com/git-slate/git-slate/core/remote"
)

// Finding represents a single read-only, redacted security finding on a delivery host.
type Finding struct {
	Severity string `json:"severity"` // critical | high | medium | info
	Category string `json:"category"`
	Path     string `json:"path"`
	Detail   string `json:"detail"`
	Advice   string `json:"advice"`
}

// SkippedCheck records a check that could not be inspected (e.g. unreadable permission).
type SkippedCheck struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Report is the read-only audit result for a single host.
type Report struct {
	Target          string         `json:"target"`
	Findings        []Finding      `json:"findings"`
	Skipped         []SkippedCheck `json:"skipped,omitempty"`
	RotationWarning bool           `json:"rotation_warning"`
}

func randomNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run executes a strictly read-only credential & SSH hardening audit on target.
// Uses a per-invocation random nonce frame delimiter to prevent section collision/injection,
// explicitly reports unreadable files as skipped, and performs all regex/redaction on the Go side.
func Run(ctx context.Context, runner remote.Runner, target config.Target) (*Report, error) {
	nonce := randomNonce()
	script := buildAuditScript(target.Base, nonce)
	res, err := runner.Exec(ctx, target, script, nil)
	if err != nil {
		return nil, slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"执行主机检查失败", res.Stderr, "请确认目标机器 SSH 可达", err)
	}
	return parseAuditOutput(target.Name, nonce, res.Stdout), nil
}

func frameHeader(nonce, section string) string {
	return fmt.Sprintf("@@SLATE_%s:SEC:%s@@", nonce, section)
}

func fileHeader(nonce, path string) string {
	return fmt.Sprintf("@@SLATE_%s:FILE:%s@@", nonce, path)
}

func skipMarker(nonce, path, reason string) string {
	return fmt.Sprintf("@@SLATE_%s:SKIP:%s:%s@@", nonce, path, reason)
}

func buildAuditScript(base, nonce string) string {
	qBase := remote.ShellQuote(base)
	sec := func(name string) string { return remote.ShellQuote(frameHeader(nonce, name)) }
	filePfx := fmt.Sprintf("@@SLATE_%s:FILE:", nonce)
	skipPfx := fmt.Sprintf("@@SLATE_%s:SKIP:", nonce)
	endM := "@@"

	return fmt.Sprintf(`set -u
emit_file() {
  _f="$1"
  _max="${2:-200}"
  if [ ! -e "$_f" ]; then return 0; fi
  if [ ! -r "$_f" ]; then
    printf '%%s%%s:unreadable%%s\n' %s "$_f" %s
    return 0
  fi
  printf '%%s%%s%%s\n' %s "$_f" %s
  head -n "$_max" "$_f" 2>/dev/null || true
}

printf '%%s\n' %s
emit_file %s/.git/config 200
emit_file %s/current/.git/config 200
emit_file "$HOME/.gitconfig" 200

printf '%%s\n' %s
for _f in "$HOME/.git-credentials" "$HOME/.netrc" "$HOME/.config/git/credentials"; do
  [ -e "$_f" ] && printf '%%s\n' "$_f"
done

printf '%%s\n' %s
if [ -d "$HOME/.ssh" ]; then
  for _f in "$HOME/.ssh"/id_* "$HOME/.ssh"/*.pem "$HOME/.ssh"/*.key; do
    [ -f "$_f" ] || continue
    case "$_f" in *.pub) continue ;; esac
    printf '%%s\n' "$_f"
  done
fi

printf '%%s\n' %s
emit_file "$HOME/.ssh/authorized_keys" 500

printf '%%s\n' %s
emit_file "$HOME/.ssh/known_hosts" 500

printf '%%s\n' %s
emit_file /etc/ssh/sshd_config 500
emit_file "$HOME/.ssh/config" 500

printf '%%s\n' %s
emit_file "$HOME/.bash_history" 500
emit_file "$HOME/.zsh_history" 500
emit_file "$HOME/.profile" 200
emit_file "$HOME/.bashrc" 200
`,
		remote.ShellQuote(skipPfx), remote.ShellQuote(endM),
		remote.ShellQuote(filePfx), remote.ShellQuote(endM),
		sec("GIT_CONFIGS"), qBase, qBase,
		sec("CRED_FILES"),
		sec("SSH_KEYS"),
		sec("AUTH_KEYS"),
		sec("KNOWN_HOSTS"),
		sec("AGENT_FWD"),
		sec("TOKEN_SCAN"),
	)
}

func parseAuditOutput(targetName, nonce, out string) *Report {
	rep := &Report{Target: targetName}
	secPrefix := fmt.Sprintf("@@SLATE_%s:SEC:", nonce)
	filePrefix := fmt.Sprintf("@@SLATE_%s:FILE:", nonce)
	skipPrefix := fmt.Sprintf("@@SLATE_%s:SKIP:", nonce)
	suffix := "@@"

	section := ""
	curFile := ""

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, secPrefix) && strings.HasSuffix(line, suffix) {
			section = strings.TrimSuffix(strings.TrimPrefix(line, secPrefix), suffix)
			curFile = ""
			continue
		}
		if strings.HasPrefix(line, filePrefix) && strings.HasSuffix(line, suffix) {
			curFile = strings.TrimSuffix(strings.TrimPrefix(line, filePrefix), suffix)
			continue
		}
		if strings.HasPrefix(line, skipPrefix) && strings.HasSuffix(line, suffix) {
			body := strings.TrimSuffix(strings.TrimPrefix(line, skipPrefix), suffix)
			p, reason, _ := strings.Cut(body, ":")
			rep.Skipped = append(rep.Skipped, SkippedCheck{Path: p, Reason: reason})
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		switch section {
		case "GIT_CONFIGS":
			low := strings.ToLower(trimmed)
			if strings.Contains(low, "url") && strings.Contains(low, "=") &&
				(strings.Contains(low, "http") || strings.Contains(low, "git@") || strings.Contains(low, "ssh://")) {
				rep.Findings = append(rep.Findings, Finding{
					Severity: "critical",
					Category: "git_remote",
					Path:     curFile,
					Detail:   "发现 Git 远端配置: " + redact.Text(trimmed),
					Advice:   "交付机不应保留指向源码仓库的 git 配置，建议移除 .git 目录或清除 remote 配置",
				})
				rep.RotationWarning = true
			} else if strings.Contains(low, "helper") && strings.Contains(low, "=") {
				rep.Findings = append(rep.Findings, Finding{
					Severity: "high",
					Category: "git_credential_helper",
					Path:     curFile,
					Detail:   "发现 credential.helper 配置: " + redact.Text(trimmed),
					Advice:   "建议在交付机移除 credential.helper 配置",
				})
			}

		case "CRED_FILES":
			rep.Findings = append(rep.Findings, Finding{
				Severity: "critical",
				Category: "credential_file",
				Path:     trimmed,
				Detail:   "发现明文凭证文件",
				Advice:   "请手工核查并删除该文件，同时轮换其中包含的账号令牌",
			})
			rep.RotationWarning = true

		case "SSH_KEYS":
			rep.Findings = append(rep.Findings, Finding{
				Severity: "high",
				Category: "ssh_private_key",
				Path:     trimmed,
				Detail:   "交付机存在出站 SSH 私钥",
				Advice:   "交付机应无出站凭证，请核查是否可安全移除该私钥",
			})
			rep.RotationWarning = true

		case "AUTH_KEYS":
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if !strings.Contains(trimmed, "restrict") {
				rep.Findings = append(rep.Findings, Finding{
					Severity: "medium",
					Category: "authorized_keys_restrict",
					Path:     curFile,
					Detail:   "存在未配置 restrict 限制的公钥条目",
					Advice:   "建议在公钥前添加 restrict（及可选 from=\"<网段>\"）以禁用端口与 agent 转发",
				})
			}

		case "KNOWN_HOSTS":
			low := strings.ToLower(trimmed)
			for _, host := range []string{"codeup.aliyun.com", "github.com", "gitlab.com", "gitee.com"} {
				if strings.Contains(low, host) {
					rep.Findings = append(rep.Findings, Finding{
						Severity: "medium",
						Category: "known_hosts_source",
						Path:     curFile,
						Detail:   fmt.Sprintf("存在疑似源码托管主机记录: %s", host),
						Advice:   "确认交付机不再访问真源后，可清理对应 known_hosts 条目",
					})
					break
				}
			}

		case "AGENT_FWD":
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			fields := strings.Fields(strings.ToLower(trimmed))
			if len(fields) >= 2 && (fields[0] == "allowagentforwarding" || fields[0] == "forwardagent") && fields[1] == "yes" {
				rep.Findings = append(rep.Findings, Finding{
					Severity: "medium",
					Category: "agent_forwarding",
					Path:     curFile,
					Detail:   "检测到允许 SSH Agent Forwarding: " + trimmed,
					Advice:   "建议关闭 AllowAgentForwarding / ForwardAgent",
				})
			}

		case "TOKEN_SCAN":
			matches := redact.FindMatches(trimmed)
			for _, m := range matches {
				rep.Findings = append(rep.Findings, Finding{
					Severity: "critical",
					Category: "token_leak",
					Path:     curFile,
					Detail:   fmt.Sprintf("命中规则 %s（已脱敏: %s）", m.Rule, m.Masked),
					Advice:   "请清理历史/配置文件中的令牌记录，并立即轮换已暴露的令牌",
				})
				rep.RotationWarning = true
			}
		}
	}
	return rep
}
