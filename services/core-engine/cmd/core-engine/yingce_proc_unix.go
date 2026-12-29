//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func configureYingceSidecarProcess(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	setYingceParentDeathSignal(cmd)
}

// attachYingceSidecarProcess 在 Unix 上不需要额外处理（Windows 版把进程放进作业对象）。
func attachYingceSidecarProcess(_ *exec.Cmd) {}

// requestYingceSidecarExit 发 SIGTERM，引擎走上游的优雅停机。
func requestYingceSidecarExit(cmd *exec.Cmd) error {
	return cmd.Process.Signal(syscall.SIGTERM)
}
