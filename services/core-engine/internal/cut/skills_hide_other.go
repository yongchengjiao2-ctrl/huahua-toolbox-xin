//go:build !windows

package cut

// hideDir 在类 Unix 系统上无需处理：目录名以点开头即为隐藏。
func hideDir(string) {}
