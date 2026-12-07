//go:build windows

package gitx

import (
	"os/exec"
	"syscall"
)

// HideWindow configures child processes on Windows to avoid flashing console windows in GUI mode.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
