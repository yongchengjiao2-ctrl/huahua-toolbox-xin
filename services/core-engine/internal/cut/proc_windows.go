//go:build windows

package cut

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// engineJob 后台的 FFmpeg 都放进这个作业。引擎不管怎么没的，句柄一关，里面的进程（包括正被暂停的）都由系统结束，不会残留。
var engineJob = sync.OnceValue(func() windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return job
})

// startOwned 启动，并让它跟着引擎一起结束。放不进作业（很老的系统）时照常运行。
func startOwned(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	if job := engineJob(); job != 0 {
		if p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
			_ = windows.AssignProcessToJobObject(job, p)
			_ = windows.CloseHandle(p)
		}
	}
	return nil
}

// startQuiet 后台慢慢做的：优先级低一档，不和播放抢。
func startQuiet(cmd *exec.Cmd) error {
	cmd.SysProcAttr.CreationFlags |= 0x00004000 // BELOW_NORMAL_PRIORITY_CLASS
	return startOwned(cmd)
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
