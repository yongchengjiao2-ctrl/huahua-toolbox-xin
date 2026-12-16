//go:build !windows

package runtimehub

// SystemDriveLetter returns empty on non-Windows platforms.
func SystemDriveLetter() string {
	return ""
}

// IsPathOnSystemDrive returns false on non-Windows platforms.
func IsPathOnSystemDrive(path string) bool {
	return false
}

// EnumerateNonSystemFixedDrives returns nil on non-Windows platforms.
func EnumerateNonSystemFixedDrives() []DriveSpaceInfo {
	return nil
}

func checkSpace(root, comp string) error { return nil }
