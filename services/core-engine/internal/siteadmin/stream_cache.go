package siteadmin

import (
	"os"
	"runtime"
	"sync"
	"time"
)

// One entry per service. Reuse only a full verification for the same local
// inode and change timestamp. Other filesystems take the full-hash path.
type streamCache struct {
	mu    sync.Mutex
	info  os.FileInfo
	sha   string
	until time.Time
}

func (c *streamCache) verify(f *os.File, r *SoftwareRelease) error {
	if runtime.GOOS != "linux" || r.SHA256 == "" || r.SizeBytes <= 0 {
		return verifyStream(f, r)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != r.SizeBytes {
		return mismatch("安装包大小不一致")
	}
	if c.info != nil && c.sha == r.SHA256 && time.Now().Before(c.until) && sameReleaseFile(c.info, st) {
		return nil
	}
	if err := verifyStream(f, r); err != nil {
		return err
	}
	end, err := f.Stat()
	if err != nil || end.Size() != st.Size() || !end.ModTime().Equal(st.ModTime()) {
		return mismatch("校验期间安装包已改变")
	}
	if sameReleaseFile(st, end) {
		c.info = end
		c.sha = r.SHA256
		c.until = time.Now().Add(30 * time.Second)
	}
	return nil
}
