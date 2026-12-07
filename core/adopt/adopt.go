package adopt

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/remote"
	"github.com/git-slate/git-slate/core/state"
)

// Plan describes the dry-run migration plan for an existing legacy directory.
type Plan struct {
	Target      string   `json:"target"`
	SourceDir   string   `json:"source_dir"`
	BackupDir   string   `json:"backup_dir"`
	BaseDir     string   `json:"base_dir"`
	ReleaseName string   `json:"release_name"`
	SharedFiles []string `json:"shared_files"`
	AlreadyNew  bool     `json:"already_new_layout"`
}

// Inspect inspects the remote target and produces a dry-run migration plan.
func Inspect(ctx context.Context, runner remote.Runner, env *config.Environment, target config.Target, fromDir string) (*Plan, error) {
	src := fromDir
	if src == "" {
		src = target.Base
	}
	ts := time.Now().Format("20060102-150405")
	plan := &Plan{
		Target:      target.Name,
		SourceDir:   src,
		BackupDir:   fmt.Sprintf("%s.bak-%s", strings.TrimRight(src, "/"), ts),
		BaseDir:     target.Base,
		ReleaseName: fmt.Sprintf("adopted-%s", ts),
		SharedFiles: env.SharedFiles,
	}

	script := fmt.Sprintf(`set -u
if [ -L %s/current ] && [ -d %s/releases ]; then
  echo "ALREADY_NEW"
elif [ -d %s ]; then
  echo "LEGACY_EXISTS"
else
  echo "NOT_FOUND"
fi
`, remote.ShellQuote(target.Base), remote.ShellQuote(target.Base), remote.ShellQuote(src))

	res, err := runner.Exec(ctx, target, script, nil)
	if err != nil {
		return nil, slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"探测旧目录失败", res.Stderr, "", err)
	}
	out := strings.TrimSpace(res.Stdout)
	if strings.Contains(out, "ALREADY_NEW") {
		plan.AlreadyNew = true
	} else if strings.Contains(out, "NOT_FOUND") {
		return nil, slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
			"待迁移目录不存在", fmt.Sprintf("交付机上不存在目录 %s", src),
			"请通过 --from 指定现有部署目录路径", nil)
	}
	return plan, nil
}

// Execute performs the safe migration: backs up the legacy directory to .bak-<ts> (never deletes),
// creates releases/ + shared/ + current layout, copies declared shared_files, and records history.log.
func Execute(ctx context.Context, runner remote.Runner, target config.Target, plan *Plan, publisher string) error {
	if plan.AlreadyNew {
		return nil
	}
	histLine, err := state.FormatHistoryLine(state.HistoryRecord{
		Publisher: publisher,
		Action:    "adopt",
		Tag:       plan.ReleaseName,
		SHA:       "-",
		Result:    "success",
	})
	if err != nil {
		return err
	}

	var b strings.Builder
	b.WriteString("set -eu\n")
	// 1. Move source dir to backup (never delete)
	if plan.SourceDir == plan.BaseDir {
		b.WriteString(fmt.Sprintf("mv %s %s\n", remote.ShellQuote(plan.SourceDir), remote.ShellQuote(plan.BackupDir)))
	} else {
		b.WriteString(fmt.Sprintf("cp -a %s %s\n", remote.ShellQuote(plan.SourceDir), remote.ShellQuote(plan.BackupDir)))
	}
	// 2. Create new layout
	relDir := plan.BaseDir + "/releases/" + plan.ReleaseName
	b.WriteString(fmt.Sprintf("mkdir -p %s %s %s\n",
		remote.ShellQuote(plan.BaseDir+"/releases"),
		remote.ShellQuote(plan.BaseDir+"/shared"),
		remote.ShellQuote(plan.BaseDir+"/.git-slate/logs"),
	))
	b.WriteString(fmt.Sprintf("chmod 700 %s\n", remote.ShellQuote(plan.BaseDir+"/.git-slate/logs")))
	// 3. Copy snapshot into releases/<adopted-ts> excluding any legacy .git directory
	b.WriteString(fmt.Sprintf("cp -a %s %s\n", remote.ShellQuote(plan.BackupDir), remote.ShellQuote(relDir)))
	b.WriteString(fmt.Sprintf("rm -rf %s/.git\n", remote.ShellQuote(relDir)))
	// 4. Preserve declared shared_files into shared/ and symlink back
	for _, sf := range plan.SharedFiles {
		srcFile := remote.ShellQuote(plan.BackupDir + "/" + sf)
		sharedDst := remote.ShellQuote(plan.BaseDir + "/shared/" + sf)
		relLink := remote.ShellQuote(relDir + "/" + sf)
		b.WriteString(fmt.Sprintf("if [ -e %s ]; then mkdir -p \"$(dirname %s)\" && cp -a %s %s && rm -rf %s && ln -s %s %s; fi\n",
			srcFile, sharedDst, srcFile, sharedDst, relLink, sharedDst, relLink))
	}
	// 5. Point current -> releases/<adopted-ts> and append history.log
	b.WriteString(fmt.Sprintf("ln -sfn %s %s\n", remote.ShellQuote("releases/"+plan.ReleaseName), remote.ShellQuote(plan.BaseDir+"/current")))
	b.WriteString(fmt.Sprintf("printf '%%s\\n' %s >> %s\n", remote.ShellQuote(histLine), remote.ShellQuote(plan.BaseDir+"/.git-slate/history.log")))

	res, err := runner.Exec(ctx, target, b.String(), nil)
	if err != nil {
		return slateerr.New(slateerr.CodeNetRemoteFailed, slateerr.ExitNetworkOrRemote,
			"迁移执行失败", res.Stderr, "原目录已保留在 "+plan.BackupDir, err)
	}
	return nil
}
