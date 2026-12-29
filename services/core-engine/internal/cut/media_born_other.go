//go:build !windows && !darwin

package cut

import "os"

// bornAt：这里取不到文件的创建时间。
func bornAt(os.FileInfo) int64 { return 0 }
