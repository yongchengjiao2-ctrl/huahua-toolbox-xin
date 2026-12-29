package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/releaseblocks"
)

// A resumable sidecar is kept separately from the contiguous .part installer.
// Only full-file SHA-256 and PE verification can make the result installable.
func (m *Manager) patch(ctx context.Context, c *http.Client, target, auth string, out *os.File, sha string, size int64, version string, progress func(int64, int64, float64)) (reused int64, ok bool) {
	u, err := url.Parse(target)
	if err != nil || u.Path != "/api/v1/site/download/latest" || size < 1<<20 || size > releaseblocks.MaxInstaller ||
		!strings.EqualFold(u.Query().Get("sha256"), sha) || m.currentVersion == version ||
		releaseblocks.FileName(m.currentVersion, sha) == "" || releaseblocks.FileName(version, sha) == "" {
		return 0, false
	}
	q := u.Query()
	if q.Get("version") != "" && q.Get("version") != version {
		return 0, false
	}
	q.Set("version", version)
	q.Set("blockmap", "1")
	q.Set("deltaFrom", m.currentVersion)
	u.RawQuery = q.Encode()
	basePath := filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-"+m.currentVersion+".exe")
	st, err := os.Lstat(basePath)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > releaseblocks.MaxInstaller {
		return 0, false
	}
	old, err := os.Open(basePath)
	if err != nil {
		return 0, false
	}
	defer old.Close()
	partial := out.Name() + ".hhd"
	if info, err := os.Lstat(partial); err == nil && (!info.Mode().IsRegular() || info.Size() >= size*9/10) {
		return 0, false
	}
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return 0, false
	}
	defer func() {
		f.Close()
		if ok || ctx.Err() == nil {
			_ = os.Remove(partial)
		}
	}()
	// Never follow a patch redirect with the user's update authorization.
	client := *c
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	d := patchTransfer{src: line{"origin", u.String(), auth}, sha: sha, size: size, version: version, from: m.currentVersion, progress: progress}
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		complete, retry := d.fetch(ctx, &client, f)
		if complete {
			break
		}
		if !retry {
			return 0, false
		}
	}
	if ctx.Err() != nil || d.total <= 0 {
		return 0, false
	}
	sum := sha256.New()
	n, err := io.Copy(sum, io.NewSectionReader(f, 0, d.total))
	if err != nil || n != d.total || !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), d.digest) {
		return 0, false
	}
	progress(d.total, d.total, 0)
	reader := bufio.NewReader(io.NewSectionReader(f, 0, d.total))
	reused, err = releaseblocks.ApplyPatch(ctx, old, st.Size(), reader, out, sha, size)
	return reused, err == nil
}

type patchTransfer struct {
	src                        line
	sha, version, from, digest string
	size, total                int64
	progress                   func(int64, int64, float64)
}

// Distinguish transient disconnects from a server with no usable patch.
func (d *patchTransfer) fetch(ctx context.Context, client *http.Client, f *os.File) (complete, retry bool) {
	offset, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return false, false
	}
	sub, cancel := context.WithCancel(ctx)
	watch := time.AfterFunc(20*time.Second, cancel)
	defer cancel()
	defer watch.Stop()
	r, err := d.src.get(sub, client, offset, -1)
	if err != nil {
		return false, offset > 0
	}
	defer r.Body.Close()
	h := r.Header
	length, err := strconv.ParseInt(h.Get("X-Huahua-Delta-Size"), 10, 64)
	checksum := h.Get("X-Huahua-Delta-SHA256")
	if err != nil || length <= releaseblocks.HeaderSize || length >= d.size*9/10 || !digestPattern.MatchString(checksum) ||
		!strings.EqualFold(h.Get("X-Huahua-SHA256"), d.sha) || h.Get("X-Huahua-Release-Version") != d.version ||
		h.Get("X-Huahua-Delta-From") != d.from || (d.digest != "" && !strings.EqualFold(d.digest, checksum)) {
		return false, false
	}
	d.digest, d.total = checksum, length
	switch r.StatusCode {
	case http.StatusPartialContent:
		if offset <= 0 || offset >= length || h.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, length-1, length) {
			return false, false
		}
	case http.StatusOK:
		if offset > 0 {
			if f.Truncate(0) != nil {
				return false, false
			}
			if _, err := f.Seek(0, 0); err != nil {
				return false, false
			}
			offset = 0
		}
	case http.StatusRequestedRangeNotSatisfiable:
		return offset == length, false
	default:
		return false, false
	}
	if r.ContentLength >= 0 && r.ContentLength != length-offset {
		return false, false
	}
	start, base := time.Now(), offset
	d.progress(offset, length, 0)
	buf := make([]byte, 128<<10)
	for offset < length {
		n, err := r.Body.Read(buf[:min(int64(len(buf)), length-offset)])
		if n > 0 {
			watch.Reset(20 * time.Second)
			nw, we := f.Write(buf[:n])
			if we != nil || nw != n {
				return false, false
			}
			offset += int64(n)
			if elapsed := time.Since(start); elapsed >= 250*time.Millisecond || offset == length {
				d.progress(offset, length, float64(offset-base)/max(elapsed.Seconds(), 0.001))
				start, base = time.Now(), offset
			}
		}
		if err != nil {
			break
		}
	}
	return offset == length, offset > 0
}
