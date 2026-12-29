package siteadmin

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/releaseblocks"
)

// Called only after the same channel, identity, release and file checks as the
// full installer. A missing sidecar lets older block-based downloads continue.
func (s *Service) serveReleaseDelta(w http.ResponseWriter, r *http.Request, version, sha string, size int64) bool {
	q := r.URL.Query()
	from := q.Get("deltaFrom")
	name := releaseblocks.FileName(from, sha)
	if name == "" || from == version || q.Get("version") != version || !strings.EqualFold(q.Get("sha256"), sha) {
		return false
	}
	path := filepath.Join(s.store.dataDir, "release-deltas", name)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= releaseblocks.HeaderSize || st.Size() >= size*9/10 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !os.SameFile(st, fi) {
		return false
	}
	h, err := releaseblocks.ReadHeader(f, sha, size)
	if err != nil {
		return false
	}
	sum := sha256.New()
	if n, err := io.Copy(sum, io.NewSectionReader(f, 0, st.Size())); err != nil || n != st.Size() {
		return false
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return false
	}
	digest := hex.EncodeToString(sum.Sum(nil))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", strconv.Quote(digest))
	w.Header().Set("X-Huahua-Release-Version", version)
	w.Header().Set("X-Huahua-SHA256", sha)
	w.Header().Set("X-Huahua-Delta-SHA256", digest)
	w.Header().Set("X-Huahua-Delta-From", from)
	w.Header().Set("X-Huahua-Delta-Base-SHA256", hex.EncodeToString(h.OldHash[:]))
	w.Header().Set("X-Huahua-Delta-Size", strconv.FormatInt(st.Size(), 10))
	http.ServeContent(w, r, name, st.ModTime(), f)
	return true
}
