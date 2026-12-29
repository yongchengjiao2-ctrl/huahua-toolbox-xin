//go:build windows

package runtime

import (
	"os"
	"syscall"
)

// 花花画布（HC-13）：Windows 版 Agent 运行时目录检查。
//
// Go 在 Windows 上把目录权限一律报成 0777、普通文件报成 0666，和真实访问控制无关；沿用 Unix 的
// 「组/其他人无权限」判断会让每一轮 Agent 都以 "agent temporary root must be a private directory"
// 失败。用户临时目录（%LOCALAPPDATA%\Temp）由 ACL 限定为本人可访问，这里不再看权限位。

func privateFileMode(os.FileInfo) bool             { return true }
func directoryOwnedByCurrentUser(os.FileInfo) bool { return true }

// runtimeProcessAlive 查不清楚时按「还活着」处理，不去回收别人的目录。
func runtimeProcessAlive(pid int) bool {
	if pid <= 0 {
		return true
	}
	const errorInvalidParameter = syscall.Errno(87) // OpenProcess：没有这个 PID
	handle, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return err != errorInvalidParameter
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	state, err := syscall.WaitForSingleObject(handle, 0)
	return err != nil || state != syscall.WAIT_OBJECT_0
}

// runtimePlatformEnv：Node 在 Windows 上用 TEMP/TMP、USERPROFILE，不看 TMPDIR、HOME。
func runtimePlatformEnv(directory string) []string {
	return []string{"TEMP=" + directory, "TMP=" + directory, "USERPROFILE=" + directory}
}
