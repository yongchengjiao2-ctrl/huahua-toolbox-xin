//go:build windows

package creation

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procMultiByteToWide = kernel32DLL.NewProc("MultiByteToWideChar")
)

func decodeGBKCP936(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	const cpGBK = 936
	if err := procMultiByteToWide.Find(); err != nil {
		return "", false
	}
	n, _, _ := procMultiByteToWide.Call(
		uintptr(cpGBK),
		0,
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(len(raw)),
		0,
		0,
	)
	if n == 0 {
		return "", false
	}
	buf := make([]uint16, n)
	written, _, _ := procMultiByteToWide.Call(
		uintptr(cpGBK),
		0,
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(len(raw)),
		uintptr(unsafe.Pointer(&buf[0])),
		n,
	)
	if written == 0 {
		return "", false
	}
	return string(utf16.Decode(buf[:written])), true
}
