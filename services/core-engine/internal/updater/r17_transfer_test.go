package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/releaseblocks"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func r17manager(t *testing.T) *Manager {
	m, e := NewManager(ManagerOptions{DataDir: t.TempDir(), CurrentVersion: "1.0.0", Mode: "local"})
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(m.downloadsDir, 0700); e != nil {
		t.Fatal(e)
	}
	return m
}
func TestR17SlowSwitch(t *testing.T) {
	m := r17manager(t)
	data, sha := makeFakePE("abcd", 256<<10)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			http.ServeContent(w, r, "a", time.Time{}, bytes.NewReader(data))
			return
		}
		for off := 0; off+3072 < len(data); off += 3072 {
			if _, e := w.Write(data[off : off+3072]); e != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}))
	defer slow.Close()
	var resumed atomic.Bool
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credential leaked")
		}
		if strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
			time.Sleep(150 * time.Millisecond)
		} else if r.Header.Get("Range") != "" {
			resumed.Store(true)
		}
		http.ServeContent(w, r, "a", time.Time{}, bytes.NewReader(data))
	}))
	defer fast.Close()
	done := make(chan error, 1)
	go func() {
		_, e := m.transfer(context.Background(), 0, fast.URL, slow.URL, "Bearer local-only", sha, int64(len(data)), "2", filepath.Join(m.downloadsDir, "slow.part"))
		done <- e
	}()
	time.Sleep(1400 * time.Millisecond)
	st := m.GetStatus()
	if st.SpeedBytesPerSec <= 0 || st.ETASeconds <= 0 || st.Percent <= 0 {
		t.Error(st)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	stats := m.GetStatus().Transfer
	if !resumed.Load() || stats.Switches != 1 || stats.Failures["origin/slow"] != 1 || stats.MirrorBPS <= 0 {
		t.Fatal(stats)
	}
	t.Logf("30KiB/s speed=%.0f eta=%ds stats=%+v", st.SpeedBytesPerSec, st.ETASeconds, stats)
}
func TestR17PauseResume(t *testing.T) {
	m := r17manager(t)
	data, sha := makeFakePE("abcd", 128<<10)
	var resumed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "" {
			w.Write(data[:32768])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		resumed.Store(true)
		http.ServeContent(w, r, "a", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	req := DownloadRequest{DownloadURL: srv.URL, Version: "2", ExpectedSHA256: sha, FileSizeBytes: int64(len(data))}
	if _, e := m.StartDownload(context.Background(), req); e != nil {
		t.Fatal(e)
	}
	defer m.CancelDownload()
	for i := 0; i < 100; i++ {
		if st, e := os.Stat(filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-2.exe."+sha+".part")); e == nil && st.Size() > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mux := http.NewServeMux()
	m.RegisterRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/updater/download/pause", nil))
	if w.Code != 200 || m.GetStatus().State != StatePaused {
		t.Fatal(w.Code)
	}
	if _, e := m.StartDownload(context.Background(), DownloadRequest{}); e != nil {
		t.Fatal(e)
	}
	st := waitUntilTerminalState(t, m, 4*time.Second)
	if st.State != StateReadyToInstall || !resumed.Load() {
		t.Fatal(st)
	}
}
func TestR17Corruption(t *testing.T) {
	m := r17manager(t)
	data, sha := makeFakePE("payload", 10000)
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			wrong := bytes.Clone(data)
			wrong[21]++
			w.Write(wrong)
			return
		}
		w.Write(data)
	}))
	defer srv.Close()
	_, e := m.StartDownload(context.Background(), DownloadRequest{DownloadURL: srv.URL, ExpectedSHA256: sha, FileSizeBytes: int64(len(data))})
	if e != nil {
		t.Fatal(e)
	}
	st := waitUntilTerminalState(t, m, 4*time.Second)
	if st.VerifiedSHA256 != sha || st.Transfer.Failures["origin/checksum"] != 1 || count.Load() != 2 {
		t.Fatal(st)
	}
}
func TestR17Delta(t *testing.T) {
	m := r17manager(t)
	old, _ := makeFakePE("XXXX", 2<<20)
	data := bytes.Clone(old)
	data[600]++
	sha := fmt.Sprintf("%x", sha256.Sum256(data))
	if e := os.WriteFile(filepath.Join(m.downloadsDir, "HuahuaToolbox-Setup-1.0.0.exe"), old, 0600); e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("blockmap") == "1" {
			w.Header().Set("Content-Type", "application/json")
			blocks, _ := releaseblocks.Index(bytes.NewReader(data))
			json.NewEncoder(w).Encode(map[string]any{"sha256": sha, "blocks": blocks})
			return
		}
		if r.Header.Get("Range") == "" {
			t.Error("unnecessary full download")
		}
		w.Header().Set("X-Huahua-SHA256", sha)
		w.Header().Set("X-Huahua-Release-Version", "2")
		http.ServeContent(w, r, "a", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	_, e := m.StartDownload(context.Background(), DownloadRequest{Version: "2", DownloadURL: srv.URL + "/api/v1/site/download/latest?sha256=" + sha, ExpectedSHA256: sha, FileSizeBytes: int64(len(data))})
	if e != nil {
		t.Fatal(e)
	}
	st := waitUntilTerminalState(t, m, 5*time.Second)
	if st.VerifiedSHA256 != sha || st.Transfer.Reused < 4<<20 {
		t.Fatal(st)
	}
	t.Logf("verified %d reused %d", len(data), st.Transfer.Reused)
}
func TestR17LockedSlowAndPersistentResume(t *testing.T) {
	m := r17manager(t)
	data, sha := makeFakePE("abcdefgh", 128<<10)
	prev := downloadRetryDelay
	downloadRetryDelay = func(int) time.Duration { return 0 }
	defer func() { downloadRetryDelay = prev }()
	var speedup atomic.Bool
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing login")
			w.WriteHeader(401)
			return
		}
		n := calls.Add(1)
		if speedup.Load() {
			if r.Header.Get("Range") == "" {
				t.Error("missing resume")
			}
			http.ServeContent(w, r, "a", time.Time{}, bytes.NewReader(data))
			return
		}
		if n < 4 {
			w.WriteHeader(503)
			return
		}
		for off := 0; off+3072 < len(data); off += 3072 {
			w.Write(data[off : off+3072])
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	req := DownloadRequest{Version: "2", DownloadURL: srv.URL, AuthHeader: "Bearer fixture", ExpectedSHA256: sha, FileSizeBytes: int64(len(data))}
	if _, e := m.StartDownload(context.Background(), req); e != nil {
		t.Fatal(e)
	}
	st := waitUntilTerminalState(t, m, 6*time.Second)
	if st.State != StateError || st.Transfer.Failures["origin/slow"] != 1 || st.DownloadedBytes < 3072 {
		t.Fatal(st)
	}
	t.Log("single gated last attempt retained bytes", st.DownloadedBytes)
	fresh, e := NewManager(ManagerOptions{DataDir: m.dataDir, CurrentVersion: "1.0.0", Mode: "local"})
	if e != nil {
		t.Fatal(e)
	}
	speedup.Store(true)
	if _, e = fresh.StartDownload(context.Background(), req); e != nil {
		t.Fatal(e)
	}
	if done := waitUntilTerminalState(t, fresh, 3*time.Second); done.VerifiedSHA256 != sha {
		t.Fatal(done)
	}
}

func TestR17TamperAfterDownload(t *testing.T) {
	m := r17manager(t)
	data, sha := makeFakePE("R17", 3000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	_, err := m.StartDownload(context.Background(), DownloadRequest{Version: "2", DownloadURL: srv.URL, ExpectedSHA256: sha, FileSizeBytes: int64(len(data))})
	if err != nil {
		t.Fatal(err)
	}
	st := waitUntilTerminalState(t, m, 4*time.Second)
	if st.State != StateReadyToInstall {
		t.Fatal(st)
	}
	data[20]++
	if e := os.WriteFile(st.LocalFilePath, data, 0600); e != nil {
		t.Fatal(e)
	}
	if after, e := m.MarkInstalling(); e == nil || after.State != StateError {
		t.Fatal("tampered installer reached handoff")
	}
}
