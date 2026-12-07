package main

import (
	"fmt"
	"os"

	"github.com/git-slate/git-slate/cmd/git-slate/internal/commands"
	"github.com/git-slate/git-slate/cmd/git-slate/internal/render"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/i18n"
	"github.com/git-slate/git-slate/core/service"
)

func main() {
	// 1. Pre-scan --lang before constructing cobra commands so help text is localized.
	cliLang := i18n.PrescanLangFlag(os.Args[1:])
	service.InitLanguage(cliLang)

	// 2. Ensure Windows interactive consoles use UTF-8 + ANSI VT colors and restore on exit.
	restoreConsole := setupConsoleUTF8()
	defer restoreConsole()

	// 3. Build and execute cobra command tree.
	rootCmd := commands.NewRootCmd()
	if err := rootCmd.Execute(); err != nil {
		if !commands.LastOutputWasJSON() {
			fmt.Fprintln(os.Stderr, render.FormatError(err))
		}
		restoreConsole()
		os.Exit(slateerr.ExitCodeOf(err))
	}
}
