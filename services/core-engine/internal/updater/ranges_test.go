package updater

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDesktopRanges(t *testing.T) {
	data, sha := makeFakePE("abcdefg", 1500000)
	for _, mode := range []string{"parallel", "ignored", "wrong-range", "corrupt", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			m := r17manager(t)
			path := filepath.Join(t.TempDir(), "setup.part")
			const prefixBytes = 567
			const seed = prefixBytes + sampleBytes
			if err := os.WriteFile(path, data[:prefixBytes], 0600); err != nil {
				t.Fatal(err)
			}
			var active, peak, serial atomic.Int32
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h := r.Header.Get("Range")
				if r.Header.Get("Authorization") != "Bearer local" {
					t.Error("missing auth")
				}
				if h == "" || strings.HasSuffix(h, "-") {
					if h == fmt.Sprintf("bytes=%d-", prefixBytes) {
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefixBytes, len(data)-1, len(data)))
						w.WriteHeader(206)
						w.Write(data[prefixBytes : prefixBytes+32768])
						w.(http.Flusher).Flush()
						time.Sleep(400 * time.Millisecond)
						w.Write(data[prefixBytes+32768 : seed])
						w.(http.Flusher).Flush()
						select {
						case <-r.Context().Done():
						case <-time.After(3 * time.Second):
						}
						return
					}
					serial.Add(1)
					if mode == "wrong-range" && h != fmt.Sprintf("bytes=%d-", seed+rangeBlock) {
						t.Error(h)
					}
					http.ServeContent(w, r, "file", time.Time{}, bytes.NewReader(data))
					return
				}
				n := active.Add(1)
				defer active.Add(-1)
				for prev := peak.Load(); prev < n && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
				}
				if mode == "ignored" {
					w.Write(data)
					return
				}
				var a, b int
				if _, err := fmt.Sscanf(h, "bytes=%d-%d", &a, &b); err != nil {
					t.Error(err)
					return
				}
				if mode == "wrong-range" && a == seed+rangeBlock {
					w.Header().Set("Content-Range", "bytes 0-1/2")
					w.WriteHeader(206)
					return
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, b, len(data)))
				w.WriteHeader(206)
				w.(http.Flusher).Flush()
				if mode == "cancel" && ctx.Err() == nil && a != seed {
					for {
						fi, _ := os.Stat(path)
						if fi != nil && fi.Size() > seed {
							cancel()
							return
						}
						select {
						case <-r.Context().Done():
							return
						case <-time.After(time.Millisecond):
						}
					}
				}
				if a == seed {
					time.Sleep(100 * time.Millisecond)
				} else {
					time.Sleep(25 * time.Millisecond)
				}
				payload := data[a : b+1]
				if mode == "corrupt" && a == seed {
					payload = bytes.Clone(payload)
					payload[0] ^= 1
				}
				w.Write(payload)
			}))
			defer srv.Close()
			run := func(ctx context.Context) (string, error) {
				return m.transfer(ctx, 0, "", srv.URL, "Bearer local", sha, int64(len(data)), "test", path)
			}
			got, err := run(ctx)
			if mode == "cancel" {
				prefix, _ := os.ReadFile(path)
				if err == nil || len(prefix) != seed+rangeBlock || !bytes.Equal(prefix, data[:len(prefix)]) {
					t.Fatal("invalid paused prefix", len(prefix), err)
				}
				got, err = run(context.Background())
			}
			if err != nil || got != sha {
				t.Fatal(err, got)
			}
			if mode == "parallel" && (peak.Load() < 2 || peak.Load() > 4 || serial.Load() != 0) {
				t.Fatal("invalid concurrency")
			}
			if mode != "parallel" && mode != "cancel" && serial.Load() != 1 {
				t.Fatal("expected serial fallback")
			}
			if mode == "parallel" {
				again, err := run(context.Background())
				if err != nil || again != sha || serial.Load() != 0 {
					t.Fatal("complete partial file was not verified locally", err)
				}
			}
			t.Log("peak", peak.Load(), "serial", serial.Load())
		})
	}
}

func TestDesktopLinkSelection(t *testing.T) {
	for _, test := range []struct {
		bps      int64
		parallel bool
	}{
		{64 << 10, false}, {255 << 10, false}, {256 << 10, true}, {1 << 20, true}, {2 << 20, false}, {5 << 20, false},
	} {
		if useParallel(test.bps, time.Second) != test.parallel {
			t.Fatal(test)
		}
	}
}
