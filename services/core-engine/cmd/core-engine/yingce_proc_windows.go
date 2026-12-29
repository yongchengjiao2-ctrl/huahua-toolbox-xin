//go:build windows

package main

import (
	"log"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

func configureYingceSidecarProcess(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

// requestYingceSidecarExit：Windows 控制台程序没有可靠的 SIGTERM，直接返回错误让 Stop 走 Kill。
// SQLite 用 WAL，强制结束不会损坏数据库。
func requestYingceSidecarExit(_ *exec.Cmd) error {
	return syscall.EWINDOWS
}

// ---- 作业对象：core-engine 进程结束（含被任务管理器强杀）时，系统自动结束引擎及其 node 子进程 ----

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = modKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = modKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = modKernel32.NewProc("AssignProcessToJobObject")

	yingceJobOnce   sync.Once
	yingceJobHandle syscall.Handle
)

const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x2000
	processSetQuota                        = 0x0100
	processTerminate                       = 0x0001
)

// 与 Windows SDK 的 JOBOBJECT_EXTENDED_LIMIT_INFORMATION 布局一致（同 golang.org/x/sys/windows）。
type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func yingceKillOnCloseJob() syscall.Handle {
	yingceJobOnce.Do(func() {
		h, _, err := procCreateJobObjectW.Call(0, 0)
		if h == 0 {
			log.Printf("[yingce-canvas] CreateJobObject 失败：%v", err)
			return
		}
		var info jobObjectExtendedLimitInformation
		info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
		r, _, err := procSetInformationJobObject.Call(h, jobObjectExtendedLimitInformationClass,
			uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
		if r == 0 {
			log.Printf("[yingce-canvas] SetInformationJobObject 失败：%v", err)
			_ = syscall.CloseHandle(syscall.Handle(h))
			return
		}
		// 句柄故意不关：core-engine 退出时由系统关闭，作业里的进程随之结束。
		yingceJobHandle = syscall.Handle(h)
	})
	return yingceJobHandle
}

// attachYingceSidecarProcess 把刚启动的引擎放进 KILL_ON_JOB_CLOSE 作业对象。
// 引擎之后拉起的 node（画布 Agent）默认继承作业，也会一起结束。
func attachYingceSidecarProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	job := yingceKillOnCloseJob()
	if job == 0 {
		return
	}
	ph, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(cmd.Process.Pid))
	if err != nil {
		log.Printf("[yingce-canvas] OpenProcess(%d) 失败：%v", cmd.Process.Pid, err)
		return
	}
	defer syscall.CloseHandle(ph)
	if r, _, err := procAssignProcessToJobObject.Call(uintptr(job), uintptr(ph)); r == 0 {
		log.Printf("[yingce-canvas] AssignProcessToJobObject 失败：%v", err)
	}
}
