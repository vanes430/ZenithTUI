//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// detachProcess starts cmd in its own session so terminal signals (Ctrl+C)
// and parent exit do not stop the background backend.
func detachProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
