package creation

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVSRResumeAndVerify(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "volume")
	asset := ghAsset{Size: 6, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("abcdef")))}
	cache := filepath.Join(dir, "old")
	if err := os.WriteFile(cache+".part", []byte("abc"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := reuseVSRCache(ctx, cache, dst, asset); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=3-" {
			t.Errorf("lost range: %v", r.Header)
		}
		switch r.URL.Path {
		case "/blocked":
			http.Error(w, "blocked", 403)
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "abcdef")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Range", "bytes 3-5/6")
			if r.URL.Path == "/wrong" {
				w.Header().Set("Content-Range", "bytes 0-2/6")
			}
			w.WriteHeader(206)
			fmt.Fprint(w, "def")
		}
	}))
	defer server.Close()
	if err := downloadVSR(ctx, server.Client(), asset, dst, []string{server.URL + "/blocked", server.URL + "/html", server.URL + "/wrong", server.URL}, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if err := verifyVSR(ctx, dst, asset); err != nil {
		t.Fatal(err)
	}
	if err := downloadVSR(ctx, server.Client(), asset, dst, nil, func(int64) {}); err != nil {
		t.Fatal(err)
	}
}

func TestVSRRejectBadHash(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "volume")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		fmt.Fprint(w, "wrong")
	}))
	defer server.Close()
	asset := ghAsset{Size: 5, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("right")))}
	err := downloadVSR(context.Background(), server.Client(), asset, dst, []string{server.URL}, func(int64) {})
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("unverified file promoted")
	}
}

func TestVSRLiveRange(t *testing.T) {
	if os.Getenv("VSR_LIVE") == "" {
		t.Skip("optional network check")
	}
	asset := vsrAssets("nvidia-cuda-11.8")[1]
	client := http.Client{Timeout: 15 * time.Second}
	sources := vsrSources(asset)
	for attempt := 0; attempt < len(sources)*3; attempt++ {
		source := sources[attempt%len(sources)]
		req, err := http.NewRequest("GET", source, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=689123477-689124500")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 1025))
		resp.Body.Close()
		if err == nil && n == 1024 && resp.StatusCode == 206 && resp.Header.Get("Content-Range") == "bytes 689123477-689124500/2097152000" {
			t.Log("续传成功", req.URL.Host)
			return
		}
	}
	t.Fatal("所有线路均无法续传")
}
