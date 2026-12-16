//go:build windows

package cut

import "syscall"

// hideDir 给目录加上 Windows 隐藏属性。
func hideDir(path string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if attrs, err := syscall.GetFileAttributes(p); err == nil {
		_ = syscall.SetFileAttributes(p, attrs|syscall.FILE_ATTRIBUTE_HIDDEN)
	}
}
