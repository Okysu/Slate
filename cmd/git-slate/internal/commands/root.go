package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/git-slate/git-slate/cmd/git-slate/internal/render"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/i18n"
	"github.com/git-slate/git-slate/core/service"
	"github.com/spf13/cobra"
)

var (
	flagJSON       bool
	flagConfigPath string
	flagLang       string
	lastWasJSON    bool
)

// LastOutputWasJSON reports whether the previous command already emitted structured JSON error output.
func LastOutputWasJSON() bool {
	return lastWasJSON
}

// NewRootCmd constructs the localized `git-slate` cobra command tree using the active i18n language.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "git-slate",
		Short:         i18n.T("cmd.root.short"),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&flagJSON, "json", false, i18n.T("flag.json"))
	root.PersistentFlags().StringVar(&flagConfigPath, "config", "", i18n.T("flag.config"))
	root.PersistentFlags().StringVar(&flagLang, "lang", "", i18n.T("flag.lang"))
	root.InitDefaultHelpFlag()
	if hf := root.Flags().Lookup("help"); hf != nil {
		hf.Usage = i18n.T("flag.help")
	}

	root.AddCommand(
		newInitCmd(),
		newSetupHostCmd(),
		newReleaseCmd(),
		newStatusCmd(),
		newLogCmd(),
		newRollbackCmd(),
		newCheckHostCmd(),
		newAdoptCmd(),
		newDoctorCmd(),
		newGUICmd(),
		newVersionCmd(),
		newCompletionCmd(root),
	)
	root.InitDefaultHelpCmd()
	for _, sub := range root.Commands() {
		if sub.Name() == "help" {
			sub.Short = i18n.T("cmd.help.short")
		}
	}
	return root
}

func newService() *service.Service {
	wd, _ := os.Getwd()
	return service.New(wd, flagConfigPath)
}

func emitResult(data any, err error) error {
	lastWasJSON = false
	if flagJSON {
		lastWasJSON = true
		payload := map[string]any{
			"ok":   err == nil,
			"data": data,
		}
		if err != nil {
			if se, ok := slateerr.As(err); ok {
				payload["error"] = se
			} else {
				payload["error"] = map[string]any{"message": err.Error()}
			}
		}
		_ = render.PrintJSON(os.Stdout, payload)
	}
	return err
}

func newInitCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: i18n.T("cmd.init.short"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := newService().InitConfig(cmd.Context(), force)
			if err == nil && !flagJSON {
				fmt.Fprintln(os.Stdout, i18n.T("cmd.init.done", map[string]any{"path": path}))
			}
			return emitResult(map[string]any{"path": path}, err)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, i18n.T("flag.force"))
	return cmd
}

func newSetupHostCmd() *cobra.Command {
	var envName, pubKeyPath, fromCIDR string
	cmd := &cobra.Command{
		Use:   "setup-host <target>",
		Short: i18n.T("cmd.setup_host.short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			io := render.NewCLIInteraction(flagJSON)
			err := newService().SetupHost(cmd.Context(), service.SetupHostRequest{
				Env:        envName,
				Target:     args[0],
				PubKeyPath: pubKeyPath,
				FromCIDR:   fromCIDR,
			}, io)
			if err == nil && !flagJSON {
				fmt.Fprintln(os.Stdout, i18n.T("cmd.setup_host.done", map[string]any{"target": args[0]}))
			}
			return emitResult(map[string]any{"target": args[0]}, err)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", i18n.T("flag.env"))
	cmd.Flags().StringVar(&pubKeyPath, "pubkey", "", i18n.T("flag.pubkey"))
	cmd.Flags().StringVar(&fromCIDR, "from", "", i18n.T("flag.from_cidr"))
	return cmd
}

func newReleaseCmd() *cobra.Command {
	var (
		targets     string
		group       string
		network     string
		onlyFailed  bool
		onlyPending bool
		parallel    int
		breakLock   bool
		yes         bool
	)
	cmd := &cobra.Command{
		Use:   "release <env> <tag>",
		Short: i18n.T("cmd.release.short"),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			io := render.NewCLIInteraction(flagJSON)
			var tgtList []string
			if strings.TrimSpace(targets) != "" {
				for _, t := range strings.Split(targets, ",") {
					if s := strings.TrimSpace(t); s != "" {
						tgtList = append(tgtList, s)
					}
				}
			}
			sum, err := newService().Release(cmd.Context(), service.ReleaseRequest{
				Env:         args[0],
				Tag:         args[1],
				Targets:     tgtList,
				Group:       group,
				Network:     network,
				OnlyFailed:  onlyFailed,
				OnlyPending: onlyPending,
				Parallel:    parallel,
				BreakLock:   breakLock,
				Yes:         yes,
			}, io)
			if !flagJSON && sum != nil && len(sum.SkippedUnreachable) > 0 {
				fmt.Fprintln(os.Stdout, "\n"+i18n.T("cmd.release.skipped_unreachable", map[string]any{
					"list": strings.Join(sum.SkippedUnreachable, ", "),
				}))
			}
			return emitResult(sum, err)
		},
	}
	cmd.Flags().StringVar(&targets, "targets", "", i18n.T("flag.targets"))
	cmd.Flags().StringVar(&group, "group", "", i18n.T("flag.group"))
	cmd.Flags().StringVar(&network, "network", "", i18n.T("flag.network"))
	cmd.Flags().BoolVar(&onlyFailed, "only-failed", false, i18n.T("flag.only_failed"))
	cmd.Flags().BoolVar(&onlyPending, "only-pending", false, i18n.T("flag.only_pending"))
	cmd.Flags().IntVar(&parallel, "parallel", 1, i18n.T("flag.parallel"))
	cmd.Flags().BoolVar(&breakLock, "break-lock", false, i18n.T("flag.break_lock"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("flag.yes"))
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status [env]",
		Short: i18n.T("cmd.status.short"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			envFilter := ""
			if len(args) == 1 {
				envFilter = args[0]
			}
			io := render.NewCLIInteraction(flagJSON)
			res, err := newService().Status(cmd.Context(), envFilter, io)
			if err == nil && !flagJSON && res != nil {
				if len(res.ReachableNetworks) > 0 {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.status.reachable_networks", map[string]any{
						"networks": strings.Join(res.ReachableNetworks, ", "),
					})+"\n")
				}
				fmt.Fprintf(os.Stdout, "%s %s %s %s %s %s\n",
					render.PadRight(i18n.T("cmd.status.col_env"), 10),
					render.PadRight(i18n.T("cmd.status.col_target"), 14),
					render.PadRight(i18n.T("cmd.status.col_network"), 12),
					render.PadRight(i18n.T("cmd.status.col_conn"), 14),
					render.PadRight(i18n.T("cmd.status.col_current"), 22),
					i18n.T("cmd.status.col_note"),
				)
				for _, t := range res.Targets {
					conn := string(t.Reachability)
					note := ""
					switch t.Reachability {
					case "reachable":
						conn = i18n.T("status.reachable")
						if len(t.Drift) > 0 {
							note = i18n.T("cmd.status.note_drift", map[string]any{"detail": strings.Join(t.Drift, "; ")})
						} else if t.LastPublisher != "" {
							note = i18n.T("cmd.status.note_publisher", map[string]any{"publisher": t.LastPublisher, "time": t.LastTime})
						}
					case "unreachable":
						conn = i18n.T("status.unreachable")
						if t.CachedAt != "" {
							note = i18n.T("cmd.status.note_stale_cached", map[string]any{"time": t.CachedAt})
						} else {
							note = i18n.T("cmd.status.note_stale_none")
						}
					case "auth_failed":
						conn = i18n.T("status.auth_failed")
						note = t.AuthError
					}
					fmt.Fprintf(os.Stdout, "%s %s %s %s %s %s\n",
						render.PadRight(t.Env, 10),
						render.PadRight(t.Target, 14),
						render.PadRight(t.Network, 12),
						render.PadRight(conn, 14),
						render.PadRight(t.Current, 22),
						note,
					)
				}
			}
			return emitResult(res, err)
		},
	}
}

func newLogCmd() *cobra.Command {
	var envName string
	cmd := &cobra.Command{
		Use:   "log <target>",
		Short: i18n.T("cmd.log.short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			recs, err := newService().Log(cmd.Context(), envName, args[0])
			if err == nil && !flagJSON {
				if len(recs) == 0 {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.log.empty"))
				} else {
					fmt.Fprintf(os.Stdout, "%s %s %s %s %s %s\n",
						render.PadRight(i18n.T("cmd.log.col_time"), 26),
						render.PadRight(i18n.T("cmd.log.col_publisher"), 18),
						render.PadRight(i18n.T("cmd.log.col_action"), 10),
						render.PadRight(i18n.T("cmd.log.col_tag"), 16),
						render.PadRight(i18n.T("cmd.log.col_sha"), 14),
						i18n.T("cmd.log.col_result"),
					)
					for _, r := range recs {
						fmt.Fprintf(os.Stdout, "%s %s %s %s %s %s\n",
							render.PadRight(r.Time, 26),
							render.PadRight(r.Publisher, 18),
							render.PadRight(r.Action, 10),
							render.PadRight(r.Tag, 16),
							render.PadRight(r.SHA, 14),
							r.Result,
						)
					}
				}
			}
			return emitResult(recs, err)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", i18n.T("flag.env"))
	return cmd
}

func newRollbackCmd() *cobra.Command {
	var envName string
	var yes bool
	cmd := &cobra.Command{
		Use:   "rollback <target> [<tag>]",
		Short: i18n.T("cmd.rollback.short"),
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			tag := ""
			if len(args) == 2 {
				tag = args[1]
			}
			io := render.NewCLIInteraction(flagJSON)
			err := newService().Rollback(cmd.Context(), service.RollbackRequest{
				Env:        envName,
				Target:     args[0],
				ReleaseTag: tag,
				Yes:        yes,
			}, io)
			if err == nil && !flagJSON {
				fmt.Fprintln(os.Stdout, i18n.T("cmd.rollback.done", map[string]any{"target": args[0]}))
			}
			return emitResult(map[string]any{"target": args[0], "tag": tag}, err)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", i18n.T("flag.env"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("flag.yes"))
	return cmd
}

func newCheckHostCmd() *cobra.Command {
	var envName string
	cmd := &cobra.Command{
		Use:   "check-host <target>",
		Short: i18n.T("cmd.check_host.short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			io := render.NewCLIInteraction(flagJSON)
			rep, err := newService().CheckHost(cmd.Context(), envName, args[0], io)
			if err == nil && !flagJSON && rep != nil {
				for _, sk := range rep.Skipped {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.check_host.skipped", map[string]any{"path": sk.Path, "reason": sk.Reason}))
				}
				if len(rep.Findings) == 0 {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.check_host.clean", map[string]any{"target": rep.Target}))
				} else {
					for _, f := range rep.Findings {
						fmt.Fprintf(os.Stdout, "[%s] %s (%s)\n  %s: %s\n  %s: %s\n",
							strings.ToUpper(f.Severity), f.Category, f.Path,
							i18n.T("cmd.check_host.detail_label"), f.Detail,
							i18n.T("cmd.check_host.advice_label"), f.Advice,
						)
					}
					if rep.RotationWarning {
						fmt.Fprintln(os.Stdout, "\n"+i18n.T("cmd.check_host.rotation_warning"))
					}
				}
			}
			return emitResult(rep, err)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", i18n.T("flag.env"))
	return cmd
}

func newAdoptCmd() *cobra.Command {
	var envName, fromDir string
	var dryRun, yes bool
	cmd := &cobra.Command{
		Use:   "adopt <target>",
		Short: i18n.T("cmd.adopt.short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			io := render.NewCLIInteraction(flagJSON)
			plan, err := newService().Adopt(cmd.Context(), envName, args[0], fromDir, dryRun, yes, io)
			if err == nil && !flagJSON && plan != nil {
				if plan.AlreadyNew {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.adopt.already_new", map[string]any{"target": plan.Target}))
				} else if dryRun {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.adopt.dry_run", map[string]any{
						"src": plan.SourceDir, "backup": plan.BackupDir, "base": plan.BaseDir, "release": plan.ReleaseName,
					}))
				} else {
					fmt.Fprintln(os.Stdout, i18n.T("cmd.adopt.done", map[string]any{"backup": plan.BackupDir}))
				}
			}
			return emitResult(plan, err)
		},
	}
	cmd.Flags().StringVar(&envName, "env", "", i18n.T("flag.env"))
	cmd.Flags().StringVar(&fromDir, "from", "", i18n.T("flag.from_dir"))
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, i18n.T("flag.dry_run"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("flag.yes"))
	return cmd
}

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: i18n.T("cmd.doctor.short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			rep := newService().Doctor(cmd.Context())
			if !flagJSON {
				fmt.Fprintf(os.Stdout, "git-slate %s (%s)\n\n", rep.Version.Version, rep.Version.Commit)
				for _, c := range rep.Checks {
					fmt.Fprintf(os.Stdout, "%s  %s %s\n", render.FormatBadge(c.Status), render.PadRight(c.Name, 16), c.Detail)
					if c.Hint != "" {
						fmt.Fprintf(os.Stdout, "       %s\n", render.Dim("-> "+c.Hint))
					}
				}
			}
			return emitResult(rep, nil)
		},
	}
}

func newGUICmd() *cobra.Command {
	return &cobra.Command{
		Use:   "gui",
		Short: i18n.T("cmd.gui.short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			guiBin := locateDesktopBinary()
			if guiBin == "" {
				return slateerr.New(slateerr.CodeEnvMissingTool, slateerr.ExitConfigOrArgError,
					"git-slate-desktop not found", "missing git-slate-desktop binary",
					"Install the git-slate-desktop distribution", nil)
			}
			c := exec.Command(guiBin)
			if err := c.Start(); err != nil {
				return slateerr.New(slateerr.CodeEnvMissingTool, slateerr.ExitConfigOrArgError,
					"Failed to launch GUI", err.Error(), "", err)
			}
			return nil
		},
	}
}

func locateDesktopBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	name := "git-slate-desktop"
	if runtime.GOOS == "windows" {
		name = "git-slate-desktop.exe"
	}
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(filepath.Dir(dir), name),
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/Git Slate.app/Contents/MacOS/git-slate-desktop")
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: i18n.T("cmd.version.short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			info := newService().VersionInfo()
			if !flagJSON {
				fmt.Fprintln(os.Stdout, i18n.T("cmd.version.output", map[string]any{
					"version": info.Version, "commit": info.Commit, "date": info.BuildDate,
				}))
			}
			return emitResult(info, nil)
		},
	}
}

func newCompletionCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:       "completion <bash|zsh|fish|powershell>",
		Short:     i18n.T("cmd.completion.short"),
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"bash", "zsh", "fish", "powershell"},
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "bash":
				if err := root.GenBashCompletionV2(os.Stdout, true); err != nil {
					return err
				}
				fmt.Fprintln(os.Stdout, "\n# Git external subcommand hook for `git slate <TAB>`\n_git_slate() { __start_git-slate \"$@\"; }")
				return nil
			case "zsh":
				return root.GenZshCompletion(os.Stdout)
			case "fish":
				return root.GenFishCompletion(os.Stdout, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(os.Stdout)
			default:
				return slateerr.New(slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError, "Unsupported shell", args[0], "bash, zsh, fish, powershell", nil)
			}
		},
	}
}
