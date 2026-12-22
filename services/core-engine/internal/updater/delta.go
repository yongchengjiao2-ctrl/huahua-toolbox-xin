package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/releaseblocks"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Delta is optional. A legacy server, absent cache or mismatched block falls back
// to a full verified download. No local path, previous hash or file is uploaded.
func (m *Manager) delta(ctx context.Context, c *http.Client, target, auth string, out *os.File, sha string, size int64, version string) int64 {
	u, e := url.Parse(target)
	if e != nil || u.Path != "/api/v1/site/download/latest" || size < 1<<20 || !strings.EqualFold(u.Query().Get("sha256"), sha) {
		return 0
	}
	old, e := os.Open(filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-"+sanitizeVersionToken(m.currentVersion)+".exe"))
	if e != nil {
		return 0
	}
	defer old.Close()
	fi, e := old.Stat()
	if e != nil || !fi.Mode().IsRegular() || fi.Size() > 512<<20 {
		return 0
	}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	q := u.Query()
	q.Set("blockmap", "1")
	u.RawQuery = q.Encode()
	res, e := (line{"origin", u.String(), auth}).get(ctx, c, 0, -1)
	if e != nil {
		return 0
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		return 0
	}
	var plan struct {
		SHA256 string
		Blocks []releaseblocks.Block
	}
	if json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&plan) != nil || !strings.EqualFold(sha, plan.SHA256) {
		return 0
	}
	var total int64
	for _, b := range plan.Blocks {
		if b.Size <= 0 || b.Size > releaseblocks.Max || !digestPattern.MatchString(b.Hash) {
			return 0
		}
		total += int64(b.Size)
	}
	if total != size {
		return 0
	}
	prev, e := releaseblocks.Index(old)
	if e != nil {
		return 0
	}
	positions := map[releaseblocks.Block]int64{}
	var offset int64
	for _, b := range prev {
		positions[b] = offset
		offset += int64(b.Size)
	}
	type span struct{ pos, n int64 }
	var spans []span
	var reused int64
	for _, b := range plan.Blocks {
		pos, ok := positions[b]
		if !ok {
			pos = -1
		} else {
			reused += int64(b.Size)
		}
		if pos < 0 && len(spans) > 0 && spans[len(spans)-1].pos < 0 {
			spans[len(spans)-1].n += int64(b.Size)
		} else {
			spans = append(spans, span{pos, int64(b.Size)})
		}
	}
	if reused < size/4 {
		return 0
	}
	offset = 0
	requests := 0
	reused = 0
	for _, s := range spans {
		if ctx.Err() != nil {
			break
		}
		if s.pos >= 0 {
			n, e := io.CopyN(out, io.NewSectionReader(old, s.pos, s.n), s.n)
			reused += n
			offset += n
			if e != nil {
				break
			}
		} else {
			if offset+s.n == size || requests >= 4 {
				break
			}
			requests++
			r, e := (line{"origin", target, auth}).get(ctx, c, offset, offset+s.n-1)
			if e != nil {
				break
			}
			if r.StatusCode != 206 || r.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, offset+s.n-1, size) || !strings.EqualFold(r.Header.Get("X-Huahua-SHA256"), sha) || r.Header.Get("X-Huahua-Release-Version") != version {
				r.Body.Close()
				break
			}
			n, e := io.CopyN(out, r.Body, s.n)
			r.Body.Close()
			offset += n
			if e != nil {
				break
			}
		}
	}
	return reused
}
