//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	cpUTF8                           = 65001
	enableVirtualTerminalProcessing = 0x0004
)

// setupConsoleUTF8 configures Windows consoles (cmd.exe, PowerShell 5.1/7, Windows Terminal)
// for UTF-8 output and ANSI virtual terminal colors ONLY when attached to a real console.
// Pipes and file redirections are left untouched. Returns a restore callback to defer on exit.
func setupConsoleUTF8() func() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getConsoleMode := kernel32.NewProc("GetConsoleMode")
	setConsoleMode := kernel32.NewProc("SetConsoleMode")
	getOutputCP := kernel32.NewProc("GetConsoleOutputCP")
	setOutputCP := kernel32.NewProc("SetConsoleOutputCP")

	var restorers []func()

	enableVT := func(f *os.File) bool {
		h := syscall.Handle(f.Fd())
		var origMode uint32
		r1, _, _ := getConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&origMode)))
		if r1 == 0 {
			return false // Not a console (pipe/file)
		}
		if origMode&enableVirtualTerminalProcessing == 0 {
			_, _, _ = setConsoleMode.Call(uintptr(h), uintptr(origMode|enableVirtualTerminalProcessing))
			restorers = append(restorers, func() {
				_, _, _ = setConsoleMode.Call(uintptr(h), uintptr(origMode))
			})
		}
		return true
	}

	stdoutIsConsole := enableVT(os.Stdout)
	_ = enableVT(os.Stderr)

	if stdoutIsConsole {
		origCP, _, _ := getOutputCP.Call()
		if origCP != 0 && origCP != cpUTF8 {
			_, _, _ = setOutputCP.Call(cpUTF8)
			restorers = append(restorers, func() {
				_, _, _ = setOutputCP.Call(origCP)
			})
		}
	}

	return func() {
		for i := len(restorers) - 1; i >= 0; i-- {
			restorers[i]()
		}
	}
}
