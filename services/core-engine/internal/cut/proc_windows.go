//go:build windows

package cut

import (
	"os"
	"os/exec"
	"syscall"
)

// startQuiet 后台慢慢做的：优先级低一档，不和播放抢。
func startQuiet(cmd *exec.Cmd) error {
	cmd.SysProcAttr.CreationFlags |= 0x00004000 // BELOW_NORMAL_PRIORITY_CLASS
	return cmd.Start()
}

// hideWindow 防止 ffmpeg 弹出黑色控制台窗口。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

var (
	ntdll            = syscall.NewLazyDLL("ntdll.dll")
	ntSuspendProcess = ntdll.NewProc("NtSuspendProcess")
	ntResumeProcess  = ntdll.NewProc("NtResumeProcess")
)

// holdProcess 暂停或继续一个进程。
func holdProcess(p *os.Process, stop bool) error {
	const suspendResume = 0x0800 // PROCESS_SUSPEND_RESUME
	h, err := syscall.OpenProcess(suspendResume, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	call := ntResumeProcess
	if stop {
		call = ntSuspendProcess
	}
	if err := call.Find(); err != nil {
		return err
	}
	if r, _, _ := call.Call(uintptr(h)); r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
