//go:build !windows

package cut

import (
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {}

// startQuiet 后台慢慢做的：优先级调低，不和播放抢。
func startQuiet(cmd *exec.Cmd) error {
	err := cmd.Start()
	if err == nil {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 15)
	}
	return err
}
