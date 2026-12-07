package render

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/i18n"
	"github.com/git-slate/git-slate/core/service"
	"github.com/mattn/go-runewidth"
)

// PadRight pads s on the right using East Asian display width (runewidth) so CJK tables align cleanly.
func PadRight(s string, width int) string {
	w := runewidth.StringWidth(s)
	if w >= width {
		return s + " "
	}
	return s + strings.Repeat(" ", width-w)
}

// ColorEnabled reports whether ANSI color output should be used on the given stream.
func ColorEnabled(f *os.File) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	fi, err := f.Stat()
	return err == nil && (fi.Mode()&os.ModeCharDevice) != 0
}

func wrapANSI(enabled bool, code, s string) string {
	if !enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// FormatBadge renders a colored OK / WARN / ERROR status label for doctor output.
func FormatBadge(status string) string {
	enabled := ColorEnabled(os.Stdout)
	switch strings.ToLower(status) {
	case "ok":
		return wrapANSI(enabled, "32;1", "OK   ")
	case "warn":
		return wrapANSI(enabled, "33;1", "WARN ")
	case "error":
		return wrapANSI(enabled, "31;1", "ERROR")
	default:
		return strings.ToUpper(status)
	}
}

// Dim renders muted secondary text (such as actionable hints on a separate line).
func Dim(s string) string {
	return wrapANSI(ColorEnabled(os.Stdout), "90", s)
}

// FormatError formats an error cleanly for human terminal output:
// no raw error codes, no parenthesized hints; prints hint on a new muted line only if present.
func FormatError(err error) string {
	if err == nil {
		return ""
	}
	enabled := ColorEnabled(os.Stderr)
	if se, ok := slateerr.As(err); ok {
		var b strings.Builder
		b.WriteString(wrapANSI(enabled, "31;1", "error:"))
		b.WriteString(" ")
		b.WriteString(se.Error())
		if se.Hint != "" {
			b.WriteString("\n")
			b.WriteString(wrapANSI(enabled, "90", "  -> "+se.Hint))
		}
		return b.String()
	}
	return wrapANSI(enabled, "31;1", "error:") + " " + err.Error()
}

// CLIInteraction renders service events to terminal (or JSON) and handles TTY prompts.
type CLIInteraction struct {
	Out     io.Writer
	ErrOut  io.Writer
	In      io.Reader
	JSON    bool
	NoColor bool
	IsTTY   bool
}

// NewCLIInteraction creates a CLIInteraction configured for the current terminal.
func NewCLIInteraction(jsonMode bool) *CLIInteraction {
	fi, err := os.Stdin.Stat()
	isTTY := err == nil && (fi.Mode()&os.ModeCharDevice) != 0
	noColor := os.Getenv("NO_COLOR") != ""
	return &CLIInteraction{
		Out:     os.Stdout,
		ErrOut:  os.Stderr,
		In:      os.Stdin,
		JSON:    jsonMode,
		NoColor: noColor,
		IsTTY:   isTTY,
	}
}

func (c *CLIInteraction) color(code, s string) string {
	if c.NoColor || !c.IsTTY {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// Emit renders a service event for human consumption (suppressed in --json mode).
func (c *CLIInteraction) Emit(ev service.Event) {
	if c.JSON {
		return
	}
	switch ev.Kind {
	case service.EventProbeStart:
		fmt.Fprintln(c.ErrOut, ev.Message)
	case service.EventStepStart:
		prefix := ""
		if ev.Target != "" {
			prefix = fmt.Sprintf("[%s] ", ev.Target)
		}
		fmt.Fprintf(c.ErrOut, "-> %s%s\n", prefix, ev.Message)
	case service.EventLog:
		for _, line := range strings.Split(strings.TrimRight(ev.Message, "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Fprintf(c.ErrOut, "   [%s] %s\n", ev.Target, line)
			}
		}
	case service.EventTargetDone:
		if ev.Payload != nil {
			b, _ := json.Marshal(ev.Payload)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			outcome, _ := m["outcome"].(string)
			detail, _ := m["detail"].(string)
			label := outcomeLabel(outcome)
			colored := label
			switch outcome {
			case "success":
				colored = c.color("32", label)
			case "skipped_unreachable":
				colored = c.color("90", label)
			case "skipped_up_to_date":
				colored = c.color("36", label)
			default:
				colored = c.color("31", label)
			}
			fmt.Fprintf(c.Out, "  %s %s %s\n", PadRight(ev.Target, 16), PadRight(colored, 24), detail)
		}
	}
}

func outcomeLabel(outcome string) string {
	switch outcome {
	case "success":
		return i18n.T("outcome.success")
	case "skipped_unreachable":
		return i18n.T("outcome.skipped_unreachable")
	case "skipped_up_to_date":
		return i18n.T("outcome.skipped_up_to_date")
	case "auth_failed":
		return i18n.T("outcome.auth_failed")
	case "failed-before-switch":
		return i18n.T("outcome.failed_before_switch")
	case "failed-after-switch-rolled-back":
		return i18n.T("outcome.failed_rolled_back")
	case "rollback-failed":
		return i18n.T("outcome.rollback_failed")
	case "aborted_after_previous_failure":
		return i18n.T("outcome.aborted_after_error")
	default:
		return outcome
	}
}

// Prompt asks the user for confirmation on TTY, or fails cleanly in non-TTY mode.
func (c *CLIInteraction) Prompt(_ context.Context, req service.PromptRequest) (service.PromptResponse, error) {
	if !c.IsTTY {
		return service.PromptResponse{Approved: false}, slateerr.NewT(
			slateerr.CodeArgInvalid, slateerr.ExitConfigOrArgError,
			"error.non_tty", map[string]any{"title": req.Title}, nil)
	}
	fmt.Fprintf(c.ErrOut, "\n%s\n%s\n", req.Title, req.Message)
	for _, d := range req.Details {
		fmt.Fprintf(c.ErrOut, "  %s\n", d)
	}
	if req.RequireEnvName != "" {
		fmt.Fprint(c.ErrOut, i18n.T("prompt.confirm_env_name", map[string]any{"env": req.RequireEnvName}))
		reader := bufio.NewReader(c.In)
		line, _ := reader.ReadString('\n')
		ans := strings.TrimSpace(line)
		return service.PromptResponse{Approved: ans == req.RequireEnvName, Input: ans}, nil
	}
	fmt.Fprint(c.ErrOut, i18n.T("prompt.confirm_continue"))
	reader := bufio.NewReader(c.In)
	line, _ := reader.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	return service.PromptResponse{Approved: ans == "y" || ans == "yes", Input: ans}, nil
}

// PrintJSON writes v as indented JSON to stdout.
func PrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
