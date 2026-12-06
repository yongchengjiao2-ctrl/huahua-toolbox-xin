//go:build windows

package runtimehub

import (
	"math"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL           = syscall.NewLazyDLL("kernel32.dll")
	procGetDriveTypeW     = kernel32DLL.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceW = kernel32DLL.NewProc("GetDiskFreeSpaceExW")
)

const driveTypeFixed = 3

// SystemDriveLetter returns the uppercase Windows system drive letter with colon (e.g. "C:").
func SystemDriveLetter() string {
	if sd := strings.TrimSpace(os.Getenv("SystemDrive")); len(sd) >= 2 && sd[1] == ':' {
		return strings.ToUpper(sd[:2])
	}
	if sr := strings.TrimSpace(os.Getenv("SystemRoot")); len(sr) >= 2 && sr[1] == ':' {
		return strings.ToUpper(sr[:2])
	}
	return "C:"
}

// IsPathOnSystemDrive reports whether path resides on the Windows system drive (usually C:).
func IsPathOnSystemDrive(path string) bool {
	trimmed := strings.TrimSpace(path)
	if len(trimmed) < 2 || trimmed[1] != ':' {
		return false
	}
	return strings.EqualFold(trimmed[:2], SystemDriveLetter())
}

// EnumerateNonSystemFixedDrives scans D:\ .. Z:\ (skipping the OS system drive)
// and returns all ready fixed local disks with their total and free space.
func EnumerateNonSystemFixedDrives() []DriveSpaceInfo {
	sysDrive := SystemDriveLetter()
	var out []DriveSpaceInfo
	for ch := 'D'; ch <= 'Z'; ch++ {
		letter := string(ch) + ":"
		if strings.EqualFold(letter, sysDrive) {
			continue
		}
		root := letter + `\`
		rootPtr, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		if uint32(dt) != driveTypeFixed {
			continue
		}
		var freeAvail, totalBytes, totalFree uint64
		ret, _, _ := procGetDiskFreeSpaceW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if ret == 0 || totalBytes == 0 {
			continue
		}
		out = append(out, DriveSpaceInfo{
			Root:       root,
			Drive:      letter,
			FreeBytes:  int64(freeAvail),
			TotalBytes: int64(totalBytes),
			FreeGB:     math.Round(float64(freeAvail)/(1024*1024*1024)*100) / 100,
			TotalGB:    math.Round(float64(totalBytes)/(1024*1024*1024)*100) / 100,
		})
	}
	return out
}
