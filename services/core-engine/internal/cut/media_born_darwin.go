package cut

import (
	"os"
	"syscall"
)

// bornAt 文件的创建时间（毫秒），取不到是 0。
func bornAt(st os.FileInfo) int64 {
	if d, ok := st.Sys().(*syscall.Stat_t); ok && d.Birthtimespec.Sec > 0 {
		return d.Birthtimespec.Sec*1000 + d.Birthtimespec.Nsec/1e6
	}
	return 0
}
