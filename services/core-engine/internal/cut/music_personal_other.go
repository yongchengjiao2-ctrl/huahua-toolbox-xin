//go:build !windows

package cut

import "os"

func localMusicDrive(path string) bool { return true }
func musicLink(fi os.FileInfo) bool    { return fi.Mode()&os.ModeSymlink != 0 }
