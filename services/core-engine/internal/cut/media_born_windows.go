package cut

import (
	"os"
	"syscall"
)

// bornAt 文件的创建时间（毫秒），取不到是 0。
func bornAt(st os.FileInfo) int64 {
	if d, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
		if ns := d.CreationTime.Nanoseconds(); ns > 0 {
			return ns / 1e6
		}
	}
	return 0
}
