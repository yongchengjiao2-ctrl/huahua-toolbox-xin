//go:build !windows

package speech

import (
	"os/exec"
	"syscall"
)

const exeSuffix = ""

// prepare 让识别程序单独成组，才能整组降低优先级。
func prepare(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// lower 降低优先级，识别时不和界面、播放、导出抢 CPU。
func lower(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, 10)
	}
}

func freeSpace(dir string) (int64, bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0, false
	}
	return int64(uint64(s.Bavail) * uint64(s.Bsize)), true
}

func isDiskFull(err error) bool { return errorIs(err, syscall.ENOSPC) || errorIs(err, syscall.EDQUOT) }
