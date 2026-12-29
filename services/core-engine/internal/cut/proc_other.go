//go:build !windows

package cut

import (
	"os"
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {}

// startOwned 引擎退出时一起结束，见 proc_windows.go。
func startOwned(cmd *exec.Cmd) error { return cmd.Start() }

// startQuiet 后台慢慢做的：优先级调低，不和播放抢。
func startQuiet(cmd *exec.Cmd) error {
	err := cmd.Start()
	if err == nil {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 15)
	}
	return err
}

// holdProcess 暂停或继续一个进程。
func holdProcess(p *os.Process, stop bool) error {
	if stop {
		return p.Signal(syscall.SIGSTOP)
	}
	return p.Signal(syscall.SIGCONT)
}
