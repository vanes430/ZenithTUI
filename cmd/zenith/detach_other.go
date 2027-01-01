//go:build !unix

package main

import "os/exec"

// detachProcess is a no-op on platforms without Unix session support.
func detachProcess(cmd *exec.Cmd) {}
