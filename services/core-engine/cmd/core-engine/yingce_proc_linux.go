//go:build linux

package main

import (
	"os/exec"
	"syscall"
)

// core-engine 被强杀（SIGKILL）时内核给引擎发 SIGTERM。
func setYingceParentDeathSignal(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
}
