package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/releaseblocks"
)

func TestUpdateSidecar(t *testing.T) {
	old := make([]byte, 2<<20)
	rnd := rand.New(rand.NewSource(5))
	rnd.Read(old)
	copy(old, "MZ")
	next := bytes.Clone(old)
	rnd.Read(next[4096 : 256<<10])
	sha := fmt.Sprintf("%x", sha256.Sum256(next))
	var buf bytes.Buffer
	if err := releaseblocks.BuildPatch(old, next, &buf); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"good", "restart", "disconnect", "pause", "cancel", "corrupt", "bad-digest", "bad-cache", "missing-cache", "no-patch", "wrong-version", "range"} {
		t.Run(mode, func(t *testing.T) {
			m := r17manager(t)
			base := bytes.Clone(old)
			if mode == "bad-cache" {
				base[123]++
			}
			if mode != "missing-cache" {
				if err := os.WriteFile(filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-1.0.0.exe"), base, 0600); err != nil {
					t.Fatal(err)
				}
			}
			patch := bytes.Clone(buf.Bytes())
			if mode == "corrupt" {
				patch[len(patch)-2]++
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(patch))
			if mode == "bad-digest" {
				patch[101]++
			}
			var full, patches, ranges atomic.Int32
			partial := filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-2.0.0.exe."+sha+".part.hhd")
			if mode == "restart" || mode == "range" {
				if err := os.WriteFile(partial, patch[:100], 0600); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-only" {
					t.Error("lost authentication")
					w.WriteHeader(401)
					return
				}
				w.Header().Set("X-Huahua-SHA256", sha)
				w.Header().Set("X-Huahua-Release-Version", "2.0.0")
				if r.URL.Query().Get("blockmap") != "1" {
					full.Add(1)
					http.ServeContent(w, r, "setup.exe", time.Time{}, bytes.NewReader(next))
					return
				}
				if r.URL.Query().Get("deltaFrom") != "1.0.0" || mode == "no-patch" {
					w.WriteHeader(404)
					return
				}
				n := patches.Add(1)
				if r.Header.Get("Range") != "" {
					ranges.Add(1)
				}
				w.Header().Set("X-Huahua-Delta-From", "1.0.0")
				w.Header().Set("X-Huahua-Delta-SHA256", digest)
				w.Header().Set("X-Huahua-Delta-Size", strconv.Itoa(len(patch)))
				if mode == "wrong-version" {
					w.Header().Set("X-Huahua-Release-Version", "3.0.0")
				}
				if mode == "range" {
					w.Header().Set("Content-Range", "bytes 9-99/999")
					w.WriteHeader(206)
					return
				}
				if n == 1 && (mode == "disconnect" || mode == "pause" || mode == "cancel") {
					w.Header().Set("Content-Length", strconv.Itoa(len(patch)))
					w.Write(patch[:32<<10])
					w.(http.Flusher).Flush()
					if mode != "disconnect" {
						<-r.Context().Done()
					}
					return
				}
				http.ServeContent(w, r, "patch.hhd", time.Time{}, bytes.NewReader(patch))
			}))
			defer srv.Close()
			req := DownloadRequest{Version: "2.0.0", DownloadURL: srv.URL + "/api/v1/site/download/latest?sha256=" + sha, ExpectedSHA256: sha, FileSizeBytes: int64(len(next)), AuthHeader: "Bearer test-only"}
			start := func() {
				if _, err := m.StartDownload(context.Background(), req); err != nil {
					t.Fatal(err)
				}
			}
			start()
			if mode == "pause" || mode == "cancel" {
				deadline := time.Now().Add(4 * time.Second)
				for {
					st, err := os.Stat(partial)
					if err == nil && st.Size() > 0 {
						break
					}
					if time.Now().After(deadline) {
						m.CancelDownload()
						t.Fatal("no partial data")
					}
					time.Sleep(10 * time.Millisecond)
				}
				if mode == "cancel" {
					m.CancelDownload()
					if _, err := os.Stat(partial); !os.IsNotExist(err) {
						t.Fatal("cancel left a partial patch")
					}
					return
				}
				if st := m.PauseDownload(); st.State != StatePaused {
					t.Fatal("not paused")
				}
				start()
			}
			st := waitUntilTerminalState(t, m, 7*time.Second)
			result, err := os.ReadFile(st.LocalFilePath)
			if err != nil || !bytes.Equal(next, result) || st.VerifiedSHA256 != sha {
				t.Fatalf("wrong result %s %s", st.State, st.ErrorMessage)
			}
			if _, err := os.Stat(partial); !os.IsNotExist(err) {
				t.Fatal("patch was not cleaned")
			}
			switch mode {
			case "restart", "pause", "disconnect":
				if ranges.Load() < 1 {
					t.Fatal("missing resume range")
				}
				fallthrough
			case "good":
				if full.Load() != 0 || st.Transfer.DeltaTotal != int64(len(patch)) || st.Transfer.Reused < 1<<20 {
					t.Fatal("failed reuse", full.Load(), st.Transfer)
				}
			default:
				if full.Load() == 0 || st.Transfer.DeltaTotal != 0 {
					t.Fatal("missing fallback")
				}
			}
		})
	}
}
