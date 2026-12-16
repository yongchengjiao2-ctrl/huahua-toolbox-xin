//go:build !windows

package cut

import "os"

func musicLink(fi os.FileInfo) bool { return fi.Mode()&os.ModeSymlink != 0 }
