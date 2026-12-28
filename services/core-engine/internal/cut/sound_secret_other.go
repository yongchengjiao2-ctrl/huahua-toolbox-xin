//go:build !windows

package cut

import (
	"os"
	"syscall"
)

// 其他系统靠文件权限（0600）保护。
func sealSecret(b []byte) ([]byte, error)   { return b, nil }
func unsealSecret(b []byte) ([]byte, error) { return b, nil }

// ownFile：普通文件、归当前用户、别人不能写，才相信里面的登录信息。
func ownFile(path string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o022 != 0 {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == os.Getuid()
}

func openBrowser(string) error { return errNoBrowser }
