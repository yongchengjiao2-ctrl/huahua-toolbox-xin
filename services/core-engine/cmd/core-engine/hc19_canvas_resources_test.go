package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type hc19Env struct {
	store *canvasResourceStore
	file  canvasResource
	body  []byte
	web   string
}

func newHC19Env(t *testing.T, base string) *hc19Env {
	t.Helper()
	t.Setenv(canvasResourceURLEnv, "")
	web, data := t.TempDir(), t.TempDir()
	body := bytes.Repeat([]byte("huahua-canvas-"), 80_000)
	sum := sha256.Sum256(body)
	f := canvasResource{Path: "assets/ffmpeg-core-X.wasm", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Label: "视频处理组件"}
	if err := os.MkdirAll(filepath.Join(web, "yingce-canvas", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(canvasResourceManifest{Version: 1, BaseURL: base, Files: []canvasResource{f}})
	if err := os.WriteFile(filepath.Join(web, "yingce-canvas", canvasResourceManifestName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newCanvasResourceStore(web, data)
	s.retryDelay = time.Millisecond
	return &hc19Env{store: s, file: f, body: body, web: web}
}

func (e *hc19Env) get(t *testing.T, path string, header ...string) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/yingce-canvas/"+path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	return w, e.store.serve(w, r)
}

func (e *hc19Env) status(t *testing.T) canvasResourceStatus {
	t.Helper()
	w := httptest.NewRecorder()
	e.store.serveStatus(w, httptest.NewRequest(http.MethodGet, canvasResourceStatusPath+"?path=/yingce-canvas/"+e.file.Path, nil))
	var out canvasResourceStatus
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// 多个请求同时要同一个文件只下载一次；下完后服务器关掉仍能用，MIME 与 Range 正常。
func TestHC19DownloadOnceThenOffline(t *testing.T) {
	var hits atomic.Int32
	var e *hc19Env
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/res/"+e.file.SHA256 {
			t.Errorf("path = %s", r.URL.Path)
		}
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write(e.body)
	}))
	e = newHC19Env(t, srv.URL+"/res/")
	if st := e.status(t); st.State != "missing" || st.Label != "视频处理组件" {
		t.Fatalf("status = %+v", st)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			w, ok := e.get(t, e.file.Path)
			if !ok || w.Code != 200 || !bytes.Equal(w.Body.Bytes(), e.body) {
				t.Errorf("ok=%v code=%d", ok, w.Code)
			}
		})
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("下载了 %d 次", hits.Load())
	}
	srv.Close()
	w, _ := e.get(t, e.file.Path, "Range", "bytes=0-5")
	if w.Code != http.StatusPartialContent || w.Body.String() != "huahua" || w.Header().Get("Content-Type") != "application/wasm" {
		t.Fatalf("code=%d type=%q", w.Code, w.Header().Get("Content-Type"))
	}
	if st := e.status(t); st.State != "ready" {
		t.Fatalf("status = %+v", st)
	}
	// 重启后缓存仍有效；缓存被改坏则丢弃
	restarted := newCanvasResourceStore(e.web, filepath.Dir(e.store.cacheDir))
	if !restarted.cached(e.file) {
		t.Fatal("重启后缓存失效")
	}
	bad := append([]byte("X"), e.body[1:]...)
	_ = os.WriteFile(e.store.cachePath(e.file), bad, 0o644)
	if newCanvasResourceStore(e.web, filepath.Dir(e.store.cacheDir)).cached(e.file) {
		t.Fatal("损坏的缓存被当成可用")
	}
}

// 连接中途断开后从断点接着下，不重下已有部分；环境变量优先于清单地址。
func TestHC19ResumeAndEnvOverride(t *testing.T) {
	var ranges []string
	var e *hc19Env
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		if len(ranges) == 1 {
			w.Header().Set("Content-Length", fmt.Sprint(len(e.body)))
			_, _ = w.Write(e.body[:500_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(e.body))
	}))
	defer srv.Close()
	e = newHC19Env(t, "http://127.0.0.1:1/")
	t.Setenv(canvasResourceURLEnv, srv.URL)
	w, _ := e.get(t, e.file.Path)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), e.body) {
		t.Fatalf("code=%d %s", w.Code, w.Body.String())
	}
	if len(ranges) != 2 || ranges[0] != "" || !strings.HasPrefix(ranges[1], "bytes=") || ranges[1] == "bytes=0-" {
		t.Fatalf("ranges = %q", ranges)
	}
}

func TestHC19Failures(t *testing.T) {
	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 1_120_000))
	}))
	defer wrong.Close()
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	for name, c := range map[string]struct{ base, want string }{
		"没配置地址": {"", "没有配置下载地址"},
		"地址写错":  {"ftp://x", "下载地址配置有误"},
		"离线":    {"http://127.0.0.1:1/", "请检查网络后重试"},
		"服务器没有": {missing.URL, "下载服务器上没有这个文件"},
		"内容不对":  {wrong.URL, "校验不通过"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHC19Env(t, c.base)
			w, ok := e.get(t, e.file.Path)
			if !ok || w.Code != 503 || !strings.Contains(w.Body.String(), c.want) || !strings.Contains(w.Body.String(), "视频处理组件") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
			}
			if st := e.status(t); st.State != "failed" || !strings.Contains(st.Message, c.want) {
				t.Fatalf("status = %+v", st)
			}
			if _, err := os.Stat(e.store.cachePath(e.file)); err == nil {
				t.Fatal("失败的文件不应进缓存")
			}
		})
	}
}

// 完整安装包没有清单：不接管任何请求。不在清单里的路径也不接管（前端路由照旧）。
func TestHC19NoManifestAndOtherPaths(t *testing.T) {
	e := newHC19Env(t, "")
	if _, ok := e.get(t, "canvas/abc"); ok {
		t.Fatal("不该接管前端路由")
	}
	full := &hc19Env{store: newCanvasResourceStore(t.TempDir(), t.TempDir()), file: e.file}
	if _, ok := full.get(t, e.file.Path); ok {
		t.Fatal("完整安装包不该接管")
	}
	if st := full.status(t); st.State != "bundled" {
		t.Fatalf("status = %+v", st)
	}
}
