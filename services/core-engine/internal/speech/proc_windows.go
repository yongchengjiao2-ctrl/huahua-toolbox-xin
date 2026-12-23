//go:build windows

package speech

import (
	"os/exec"
	"syscall"
	"unsafe"
)

const exeSuffix = ".exe"

// 不弹黑窗口（CREATE_NO_WINDOW），优先级低于普通程序（BELOW_NORMAL_PRIORITY_CLASS）。
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00004000}
}

func lower(*exec.Cmd) {}

var diskFree = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func freeSpace(dir string) (int64, bool) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var free uint64
	r, _, _ := diskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return int64(free), r != 0
}

// ERROR_HANDLE_DISK_FULL、ERROR_DISK_FULL
func isDiskFull(err error) bool {
	return errorIs(err, syscall.Errno(39)) || errorIs(err, syscall.Errno(112))
}
