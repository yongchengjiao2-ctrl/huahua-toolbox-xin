package cut

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"syscall"
)

func localMusicDrive(path string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + "\\")
	if err != nil {
		return false
	}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	}
	return false
}
func musicLink(fi os.FileInfo) bool {
	data, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return fi.Mode()&os.ModeSymlink != 0 || ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
