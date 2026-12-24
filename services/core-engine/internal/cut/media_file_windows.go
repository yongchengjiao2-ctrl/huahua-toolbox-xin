package cut

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	errSharing              = syscall.Errno(32)
	errLock                 = syscall.Errno(33)
	attrOffline             = 0x1000
	attrRecallOnOpen        = 0x40000
	attrRecallOnRead        = 0x400000
	driveRemote             = 4
	cloudOnlyAttrs   uint32 = attrOffline | attrRecallOnOpen | attrRecallOnRead
)

// fileInUse：别的程序正独占着这个文件，通常是还在拷贝或录制。
func fileInUse(err error) bool { return errors.Is(err, errSharing) || errors.Is(err, errLock) }

// cloudOnly：OneDrive 等网盘的占位文件，内容还没有下载。
func cloudOnly(p string) bool {
	n, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	a, err := syscall.GetFileAttributes(n)
	return err == nil && a&cloudOnlyAttrs != 0
}

var getDriveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

func mappedDrive(p string) bool {
	v := filepath.VolumeName(p)
	if len(v) != 2 || !strings.HasSuffix(v, ":") {
		return false
	}
	n, err := syscall.UTF16PtrFromString(v + `\`)
	if err != nil {
		return false
	}
	r, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(n)))
	return r == driveRemote
}
