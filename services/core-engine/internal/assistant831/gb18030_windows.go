//go:build windows

package assistant831

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procMultiByteToWideChar  = modKernel32.NewProc("MultiByteToWideChar")
)

// decodeGB18030Bytes converts GB18030 / GBK encoded bytes to UTF-8 string using native Windows code page 54936 (fallback 936).
func decodeGB18030Bytes(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	for _, cp := range []uintptr{54936, 936} {
		n, _, _ := procMultiByteToWideChar.Call(
			cp,
			0,
			uintptr(unsafe.Pointer(&raw[0])),
			uintptr(len(raw)),
			0,
			0,
		)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n)
		written, _, _ := procMultiByteToWideChar.Call(
			cp,
			0,
			uintptr(unsafe.Pointer(&raw[0])),
			uintptr(len(raw)),
			uintptr(unsafe.Pointer(&buf[0])),
			n,
		)
		if written > 0 {
			return string(utf16.Decode(buf[:written])), true
		}
	}
	return "", false
}
