package remote

import (
	"fmt"
	"strings"

	"github.com/git-slate/git-slate/core/config"
)

// ShellQuote safely single-quotes an arbitrary string for POSIX sh.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// JoinCommand safely quotes an argv slice into a single POSIX sh command line.
func JoinCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = ShellQuote(a)
	}
	return strings.Join(quoted, " ")
}

// BuildSetupHostScript creates the idempotent POSIX sh script for `setup-host`:
// adds the public key with `restrict` (and optional `from=`) to authorized_keys,
// and initializes base directories (releases, shared, .git-slate/logs with 0700).
func BuildSetupHostScript(base, pubKey, fromCIDR string) string {
	var b strings.Builder
	b.WriteString("set -eu\n")
	b.WriteString(fmt.Sprintf("mkdir -p %s %s %s\n",
		ShellQuote(base+"/releases"),
		ShellQuote(base+"/shared"),
		ShellQuote(base+"/.git-slate/logs"),
	))
	b.WriteString(fmt.Sprintf("chmod 700 %s\n", ShellQuote(base+"/.git-slate/logs")))

	if strings.TrimSpace(pubKey) != "" {
		opts := "restrict"
		if strings.TrimSpace(fromCIDR) != "" {
			opts = fmt.Sprintf(`from="%s",restrict`, fromCIDR)
		}
		entry := opts + " " + strings.TrimSpace(pubKey)
		// Key body (second whitespace field) is used for idempotent dedup
		fields := strings.Fields(strings.TrimSpace(pubKey))
		keyNeedle := strings.TrimSpace(pubKey)
		if len(fields) >= 2 {
			keyNeedle = fields[1]
		}
		b.WriteString("mkdir -p \"$HOME/.ssh\" && chmod 700 \"$HOME/.ssh\"\n")
		b.WriteString("touch \"$HOME/.ssh/authorized_keys\" && chmod 600 \"$HOME/.ssh/authorized_keys\"\n")
		b.WriteString(fmt.Sprintf("if ! grep -Fq %s \"$HOME/.ssh/authorized_keys\"; then\n", ShellQuote(keyNeedle)))
		b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> \"$HOME/.ssh/authorized_keys\"\n", ShellQuote(entry)))
		b.WriteString("fi\n")
	}
	b.WriteString("echo SLATE_SETUP_OK\n")
	return b.String()
}

// BuildReadStateScript reads current symlink, releases/ directory names, and history.log.
func BuildReadStateScript(base string) string {
	qBase := ShellQuote(base)
	return fmt.Sprintf(`set -u
echo "===CURRENT==="
if [ -L %s/current ]; then
  readlink %s/current 2>/dev/null || true
fi
echo "===RELEASES==="
if [ -d %s/releases ]; then
  for d in %s/releases/*; do
    [ -d "$d" ] && basename "$d"
  done
fi
echo "===HISTORY==="
if [ -f %s/.git-slate/history.log ]; then
  cat %s/.git-slate/history.log
fi
`, qBase, qBase, qBase, qBase, qBase, qBase)
}

// BuildAcquireLockScript atomically acquires <base>/.git-slate/lock via mkdir.
func BuildAcquireLockScript(base, owner, startedAt string) string {
	lockDir := ShellQuote(base + "/.git-slate/lock")
	slateDir := ShellQuote(base + "/.git-slate")
	info := ShellQuote(fmt.Sprintf("holder=%s started_at=%s", owner, startedAt))
	return fmt.Sprintf(`set -eu
mkdir -p %s
if mkdir %s 2>/dev/null; then
  printf '%%s\n' %s > %s/owner.txt
  exit 0
else
  cat %s/owner.txt 2>/dev/null || echo "unknown"
  exit 42
fi
`, slateDir, lockDir, info, lockDir, lockDir)
}

// BuildExtractCmd builds the remote command that receives a gzipped tar stream on stdin.
func BuildExtractCmd(base, releaseName string) string {
	relDir := ShellQuote(base + "/releases/" + releaseName)
	return fmt.Sprintf("rm -rf %s && mkdir -p %s && tar -xzf - -C %s", relDir, relDir, relDir)
}

// BuildPreSwitchScript links shared files, validates required_shared, and runs install + preflight
// inside the candidate release directory BEFORE switching `current`.
func BuildPreSwitchScript(base string, env *config.Environment, releaseName, logName string) string {
	var b strings.Builder
	relDir := base + "/releases/" + releaseName
	logDir := base + "/.git-slate/logs"
	logFile := logDir + "/" + logName + ".log"

	b.WriteString("set -eu\n")
	b.WriteString("umask 077\n")
	b.WriteString(fmt.Sprintf("mkdir -p %s && chmod 700 %s\n", ShellQuote(logDir), ShellQuote(logDir)))
	b.WriteString(fmt.Sprintf("LOG_FILE=%s\n", ShellQuote(logFile)))
	b.WriteString("touch \"$LOG_FILE\" && chmod 600 \"$LOG_FILE\"\n")

	// Validate required_shared
	for _, rf := range env.RequiredShared {
		src := ShellQuote(base + "/shared/" + rf)
		b.WriteString(fmt.Sprintf("if [ ! -e %s ]; then echo %s | tee -a \"$LOG_FILE\" >&2; exit 10; fi\n",
			src, ShellQuote("missing required shared file: shared/"+rf)))
	}

	// Symlink shared_files
	for _, sf := range env.SharedFiles {
		src := ShellQuote(base + "/shared/" + sf)
		dst := ShellQuote(relDir + "/" + sf)
		b.WriteString(fmt.Sprintf("if [ -e %s ]; then mkdir -p \"$(dirname %s)\" && rm -rf %s && ln -s %s %s; fi\n",
			src, dst, dst, src, dst))
	}

	b.WriteString(fmt.Sprintf("cd %s\n", ShellQuote(relDir)))

	if len(env.Install) > 0 {
		cmdStr := JoinCommand(env.Install)
		b.WriteString(fmt.Sprintf("echo %s >> \"$LOG_FILE\"\n", ShellQuote("[install] "+cmdStr)))
		b.WriteString(fmt.Sprintf("%s 2>&1 | tee -a \"$LOG_FILE\"\n", cmdStr))
	}
	if len(env.Preflight) > 0 {
		cmdStr := JoinCommand(env.Preflight)
		b.WriteString(fmt.Sprintf("echo %s >> \"$LOG_FILE\"\n", ShellQuote("[preflight] "+cmdStr)))
		b.WriteString(fmt.Sprintf("%s 2>&1 | tee -a \"$LOG_FILE\"\n", cmdStr))
	}
	return b.String()
}

// BuildAtomicSwitchScript runs the non-cancellable switch phase (ignoring HUP, logging to 0600 file):
// 1. Atomic symlink switch `current -> releases/<releaseName>`
// 2. Run `restart`
// 3. Run `healthcheck` (with retries/interval)
// 4. On restart/healthcheck failure: auto-rollback to previous `current` (or remove `current` on first deploy)
//    and run `restart` again.
// Exit codes:
//   0 -> success
//   7 -> failed-after-switch-rolled-back
//   8 -> rollback-failed
func BuildAtomicSwitchScript(base string, env *config.Environment, releaseName, logName, successLine, rolledBackLine, rollbackFailLine string) string {
	var b strings.Builder
	logDir := base + "/.git-slate/logs"
	logFile := logDir + "/" + logName + ".log"
	statusFile := logDir + "/" + logName + ".status"
	histFile := base + "/.git-slate/history.log"
	relTarget := "releases/" + releaseName

	b.WriteString("trap '' HUP\n")
	b.WriteString("set -u\n")
	b.WriteString("umask 077\n")
	b.WriteString(fmt.Sprintf("mkdir -p %s && chmod 700 %s\n", ShellQuote(logDir), ShellQuote(logDir)))
	b.WriteString(fmt.Sprintf("LOG_FILE=%s\n", ShellQuote(logFile)))
	b.WriteString(fmt.Sprintf("STATUS_FILE=%s\n", ShellQuote(statusFile)))
	b.WriteString("touch \"$LOG_FILE\" && chmod 600 \"$LOG_FILE\"\n")
	b.WriteString("echo running > \"$STATUS_FILE\"\n")

	// Save previous symlink target if any
	b.WriteString(fmt.Sprintf("PREV=\"\"\nif [ -L %s ]; then PREV=$(readlink %s 2>/dev/null || true); fi\n",
		ShellQuote(base+"/current"), ShellQuote(base+"/current")))

	// Helper to atomically switch current symlink
	b.WriteString(fmt.Sprintf(`switch_current() {
  _tgt="$1"
  _tmp=%s/current.tmp.$$
  rm -f "$_tmp"
  ln -s "$_tgt" "$_tmp" || return 1
  mv -Tf "$_tmp" %s/current 2>/dev/null || { rm -f "$_tmp"; ln -sfn "$_tgt" %s/current; }
}
`, ShellQuote(base), ShellQuote(base), ShellQuote(base)))

	// Perform atomic switch
	b.WriteString(fmt.Sprintf("if ! switch_current %s; then\n", ShellQuote(relTarget)))
	b.WriteString("  echo '[switch] failed to switch current symlink' | tee -a \"$LOG_FILE\" >&2\n")
	b.WriteString("  echo rollback-failed > \"$STATUS_FILE\"\n")
	b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> %s\n", ShellQuote(rollbackFailLine), ShellQuote(histFile)))
	b.WriteString("  exit 8\nfi\n")

	// Run restart + healthcheck
	b.WriteString("DEPLOY_OK=1\n")
	b.WriteString(fmt.Sprintf("cd %s\n", ShellQuote(base+"/current")))

	if len(env.Restart) > 0 {
		restartCmd := JoinCommand(env.Restart)
		b.WriteString(fmt.Sprintf("echo %s >> \"$LOG_FILE\"\n", ShellQuote("[restart] "+restartCmd)))
		b.WriteString(fmt.Sprintf("if ! (%s) >> \"$LOG_FILE\" 2>&1; then DEPLOY_OK=0; fi\n", restartCmd))
	}

	if env.Healthcheck != nil && len(env.Healthcheck.Cmd) > 0 {
		hcCmd := JoinCommand(env.Healthcheck.Cmd)
		b.WriteString("if [ \"$DEPLOY_OK\" -eq 1 ]; then\n")
		b.WriteString("  HC_OK=0\n  _i=1\n")
		b.WriteString(fmt.Sprintf("  while [ \"$_i\" -le %d ]; do\n", env.Healthcheck.Retries))
		b.WriteString(fmt.Sprintf("    if (%s) >> \"$LOG_FILE\" 2>&1; then HC_OK=1; break; fi\n", hcCmd))
		b.WriteString(fmt.Sprintf("    sleep %d\n    _i=$((_i + 1))\n  done\n", env.Healthcheck.IntervalSec))
		b.WriteString("  if [ \"$HC_OK\" -ne 1 ]; then echo '[healthcheck] failed' >> \"$LOG_FILE\"; DEPLOY_OK=0; fi\n")
		b.WriteString("fi\n")
	}

	// Branch on DEPLOY_OK
	b.WriteString("if [ \"$DEPLOY_OK\" -eq 1 ]; then\n")
	b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> %s\n", ShellQuote(successLine), ShellQuote(histFile)))
	// Prune old releases beyond keep_releases (never removing current target)
	b.WriteString(fmt.Sprintf(`  _keep=%d
  _cur_base=$(basename %s)
  _count=0
  for _d in $(ls -1t %s/releases 2>/dev/null); do
    if [ "$_d" = "$_cur_base" ]; then
      _count=$((_count + 1))
      continue
    fi
    _count=$((_count + 1))
    if [ "$_count" -gt "$_keep" ]; then
      rm -rf %s/releases/"$_d"
    fi
  done
`, env.KeepReleases, ShellQuote(releaseName), ShellQuote(base), ShellQuote(base)))
	b.WriteString("  echo success > \"$STATUS_FILE\"\n")
	b.WriteString("  exit 0\n")
	b.WriteString("fi\n")

	// Auto-rollback path
	b.WriteString("if [ -z \"$PREV\" ]; then\n")
	// First deployment: remove current symlink so host returns to clean undeployed state
	b.WriteString(fmt.Sprintf("  rm -f %s/current\n", ShellQuote(base)))
	b.WriteString("  echo '[rollback] first deploy had no previous release; removed current symlink' >> \"$LOG_FILE\"\n")
	b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> %s\n", ShellQuote(rolledBackLine), ShellQuote(histFile)))
	b.WriteString("  echo failed-after-switch-rolled-back > \"$STATUS_FILE\"\n")
	b.WriteString("  exit 7\n")
	b.WriteString("fi\n")

	b.WriteString("echo \"[rollback] restoring previous release: $PREV\" >> \"$LOG_FILE\"\n")
	b.WriteString("if ! switch_current \"$PREV\"; then\n")
	b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> %s\n", ShellQuote(rollbackFailLine), ShellQuote(histFile)))
	b.WriteString("  echo rollback-failed > \"$STATUS_FILE\"\n")
	b.WriteString("  exit 8\nfi\n")

	if len(env.Restart) > 0 {
		restartCmd := JoinCommand(env.Restart)
		b.WriteString(fmt.Sprintf("cd %s\n", ShellQuote(base+"/current")))
		b.WriteString(fmt.Sprintf("if ! (%s) >> \"$LOG_FILE\" 2>&1; then\n", restartCmd))
		b.WriteString("  echo '[rollback] restart after rollback failed; manual intervention required' >> \"$LOG_FILE\"\n")
		b.WriteString(fmt.Sprintf("  printf '%%s\\n' %s >> %s\n", ShellQuote(rollbackFailLine), ShellQuote(histFile)))
		b.WriteString("  echo rollback-failed > \"$STATUS_FILE\"\n")
		b.WriteString("  exit 8\nfi\n")
	}

	b.WriteString(fmt.Sprintf("printf '%%s\\n' %s >> %s\n", ShellQuote(rolledBackLine), ShellQuote(histFile)))
	b.WriteString("echo failed-after-switch-rolled-back > \"$STATUS_FILE\"\n")
	b.WriteString("exit 7\n")
	return b.String()
}

// BuildReadLogStatusScript reads the remote status file and log tail for reconnect/resume.
func BuildReadLogStatusScript(base, logName string) string {
	statusFile := ShellQuote(base + "/.git-slate/logs/" + logName + ".status")
	logFile := ShellQuote(base + "/.git-slate/logs/" + logName + ".log")
	return fmt.Sprintf(`set -u
echo "===STATUS==="
cat %s 2>/dev/null || echo "unknown"
echo "===LOG==="
tail -n 100 %s 2>/dev/null || true
`, statusFile, logFile)
}
