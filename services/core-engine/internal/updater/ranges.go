package updater

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const rangeBlock = 2 << 20

// Workers only own memory. A pause, a late response or a crash must never
// leave a sparse .part whose length would be mistaken for a valid prefix.
func downloadRanges(ctx context.Context, c *http.Client, src line, start, total int64, sha, version string, commit func([]byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	// Probe with the first useful request. Don't start four full GETs against
	// a server that ignores Range.
	supported := make(chan bool, 1)
	type block struct{ ready chan []byte }
	launch := func(pos int64) block {
		b := block{make(chan []byte, 1)}
		workers.Add(1)
		go func() {
			defer workers.Done()
			if pos == start {
				defer close(supported)
			}
			defer close(b.ready)
			sub, stop := context.WithTimeout(ctx, 32*time.Second)
			defer stop()
			end := min(pos+rangeBlock, total) - 1
			r, err := src.get(sub, c, pos, end)
			if err != nil {
				return
			}
			defer r.Body.Close()
			if r.StatusCode != http.StatusPartialContent || r.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", pos, end, total) || r.ContentLength >= 0 && r.ContentLength != end-pos+1 {
				return
			}
			if v := r.Header.Get("X-Huahua-Release-Version"); v != "" && version != "latest" && v != version {
				return
			}
			if h := r.Header.Get("X-Huahua-SHA256"); h != "" && !strings.EqualFold(h, sha) {
				return
			}
			if pos == start {
				supported <- true
			}
			data := make([]byte, end-pos+1)
			if _, err = io.ReadFull(r.Body, data); err != nil {
				return
			}
			var extra [1]byte
			if n, err := r.Body.Read(extra[:]); n != 0 || err != io.EOF {
				return
			}
			b.ready <- data
		}()
		return b
	}
	first := launch(start)
	if !<-supported {
		return nil
	}
	pending := []block{first}
	next := start + rangeBlock
	for next < total || len(pending) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for len(pending) < 4 && next < total {
			pending = append(pending, launch(next))
			next += rangeBlock
		}
		data := <-pending[0].ready
		if data == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := commit(data); err != nil {
			return err
		}
		pending = pending[1:]
	}
	return nil
}

const sampleBytes = 512 << 10

// Keep the existing connection for fast links and very weak links where
// competing streams risk timeouts. Only try ranges on the middle band.
func useParallel(n int64, elapsed time.Duration) bool {
	rate := float64(n) / elapsed.Seconds()
	return rate >= 256<<10 && rate < 2<<20
}
