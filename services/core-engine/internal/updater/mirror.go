package updater

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Anonymous public mirror. Never forward site credentials. A failed attempt
// falls back to the authenticated origin, which retains its resume logic.
func tryMirror(ctx context.Context, c *http.Client, target string, size int64, digest string, write func([]byte) error) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(15*time.Second, cancel)
	defer timer.Stop()
	req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
	if e != nil {
		return false
	}
	res, e := c.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || (res.ContentLength >= 0 && res.ContentLength != size) {
		return false
	}
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var got int64
	for {
		n, e := res.Body.Read(buf)
		if n > 0 {
			timer.Reset(15 * time.Second)
			got += int64(n)
			if got > size || write(buf[:n]) != nil {
				return false
			}
			h.Write(buf[:n])
		}
		if e != nil {
			return e == io.EOF && got == size && strings.EqualFold(fmt.Sprintf("%x", h.Sum(nil)), digest)
		}
	}
}
