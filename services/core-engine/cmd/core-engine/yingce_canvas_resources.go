package main

// 花花画布大资源按需下载（HC-19）。
//
// 完整安装包自带全部前端文件，不含 huahua-resources.json，本文件不起作用。
// 精简安装包由 packaging/canvas-resources.mjs 去掉几类大文件，并在 <webDir>/yingce-canvas/ 留下清单
// huahua-resources.json（路径、大小、SHA-256、中文名称、下载地址）。浏览器第一次请求这些文件时，
// 由这里下载到 <dataDir>/canvas-resources/<sha256>，校验通过后再返回，之后离线也能用。
//
// 下载地址：环境变量 HUAHUA_CANVAS_RESOURCE_URL 优先，其次是清单里的 baseUrl。
// 服务器上的文件名就是 SHA-256，所以不同版本可以放在同一个目录里，互不覆盖。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	canvasResourceManifestName = "huahua-resources.json"
	canvasResourceStatusPath   = "/yingce-canvas/hh-resources/status"
	canvasResourceURLEnv       = "HUAHUA_CANVAS_RESOURCE_URL"
	canvasResourceAttempts     = 3
	canvasResourceIdleTimeout  = 30 * time.Second
	canvasResourceRetryAfter   = 5 * time.Second // 失败后这段时间内不再重连，避免一页图片反复撞同一个错误
)

var canvasResourceSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

type canvasResource struct {
	Path   string `json:"path"` // 相对 /yingce-canvas/，用 / 分隔
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Label  string `json:"label"`
}

type canvasResourceManifest struct {
	Version int              `json:"version"`
	BaseURL string           `json:"baseUrl"`
	Files   []canvasResource `json:"files"`
}

type canvasResourceJob struct {
	done     chan struct{}
	received int64 // 受 store.mu 保护
	err      error
	failedAt time.Time
}

type canvasResourceStore struct {
	manifestPath string
	cacheDir     string
	client       *http.Client
	retryDelay   time.Duration
	slots        chan struct{} // 限制同时下载的文件数

	mu       sync.Mutex
	loadedAt time.Time // 清单的修改时间
	baseURL  string
	files    map[string]canvasResource
	verified map[string]bool // 本进程内校验过哈希的缓存文件
	jobs     map[string]*canvasResourceJob
}

func newCanvasResourceStore(webDir, dataDir string) *canvasResourceStore {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = canvasResourceIdleTimeout
	return &canvasResourceStore{
		manifestPath: filepath.Join(webDir, "yingce-canvas", canvasResourceManifestName),
		cacheDir:     filepath.Join(dataDir, "canvas-resources"),
		client:       &http.Client{Transport: transport},
		retryDelay:   time.Second,
		slots:        make(chan struct{}, 4),
		verified:     map[string]bool{},
		jobs:         map[string]*canvasResourceJob{},
	}
}

// lookup 按请求路径找清单里的文件；没有清单（完整安装包）时一律找不到。
func (s *canvasResourceStore) lookup(path string) (canvasResource, bool) {
	info, err := os.Stat(s.manifestPath)
	if err != nil {
		return canvasResource{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil || !info.ModTime().Equal(s.loadedAt) {
		var manifest canvasResourceManifest
		raw, err := os.ReadFile(s.manifestPath)
		if err == nil {
			err = json.Unmarshal(raw, &manifest)
		}
		if err != nil {
			log.Printf("[花花画布] 资源清单读取失败：%v", err)
			return canvasResource{}, false
		}
		s.files = make(map[string]canvasResource, len(manifest.Files))
		for _, f := range manifest.Files {
			if canvasResourceSHA.MatchString(f.SHA256) && f.Size > 0 && f.Path != "" {
				s.files[f.Path] = f
			}
		}
		s.baseURL, s.loadedAt = manifest.BaseURL, info.ModTime()
	}
	f, ok := s.files[path]
	return f, ok
}

func (s *canvasResourceStore) source(f canvasResource) (string, error) {
	base := strings.TrimSpace(os.Getenv(canvasResourceURLEnv))
	if base == "" {
		s.mu.Lock()
		base = strings.TrimSpace(s.baseURL)
		s.mu.Unlock()
	}
	if base == "" {
		return "", fmt.Errorf("%s还没有下载，也没有配置下载地址。请安装完整版花花工具箱，或联系站长配置下载地址", f.Label)
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%s的下载地址配置有误，请联系站长检查", f.Label)
	}
	return u.JoinPath(f.SHA256).String(), nil
}

func (s *canvasResourceStore) cachePath(f canvasResource) string {
	return filepath.Join(s.cacheDir, f.SHA256)
}

// cached 判断本机是否已有校验通过的文件；大小或哈希不对的会删掉重新下载。
func (s *canvasResourceStore) cached(f canvasResource) bool {
	path := s.cachePath(f)
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	s.mu.Lock()
	ok := s.verified[f.SHA256] && info.Size() == f.Size
	s.mu.Unlock()
	if ok {
		return true
	}
	if info.Size() != f.Size || verifyCanvasResource(path, f) != nil {
		_ = os.Remove(path)
		return false
	}
	s.mu.Lock()
	s.verified[f.SHA256] = true
	s.mu.Unlock()
	return true
}

func verifyCanvasResource(path string, f canvasResource) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errCanvasResourceHash
	}
	return nil
}

// start 返回正在进行（或刚失败）的下载；同一个文件同时只下载一次。
// 下载不跟随某个请求取消：用户关掉面板后继续下完，下次就能直接用。
func (s *canvasResourceStore) start(f canvasResource) *canvasResourceJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	if job := s.jobs[f.SHA256]; job != nil {
		select {
		case <-job.done:
			if job.err != nil && time.Since(job.failedAt) < canvasResourceRetryAfter {
				return job
			}
		default:
			return job
		}
	}
	job := &canvasResourceJob{done: make(chan struct{})}
	s.jobs[f.SHA256] = job
	go func() {
		s.slots <- struct{}{}
		err := s.download(f, job)
		<-s.slots
		if err != nil {
			log.Printf("[花花画布] %s（%s）下载失败：%v", f.Label, f.Path, err)
		}
		s.mu.Lock()
		job.err, job.failedAt = err, time.Now()
		if err == nil {
			s.verified[f.SHA256] = true
		}
		s.mu.Unlock()
		close(job.done)
	}()
	return job
}

var (
	errCanvasResourceHash    = errors.New("SHA-256 校验失败")
	errCanvasResourceMissing = errors.New("下载服务器上没有这个文件")
)

func (s *canvasResourceStore) download(f canvasResource, job *canvasResourceJob) error {
	source, err := s.source(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.cacheDir, 0o755); err != nil {
		return fmt.Errorf("%s保存失败，请检查磁盘空间和目录权限", f.Label)
	}
	part := s.cachePath(f) + ".part"
	var last error
	for attempt := 0; attempt < canvasResourceAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(s.retryDelay * time.Duration(attempt))
		}
		last = s.fetch(source, part, f, job)
		if last == nil {
			last = verifyCanvasResource(part, f)
			if last == nil {
				if err := os.Rename(part, s.cachePath(f)); err != nil {
					return fmt.Errorf("%s保存失败，请检查磁盘空间和目录权限", f.Label)
				}
				return nil
			}
			_ = os.Remove(part) // 内容不对，从头再下
		}
		if errors.Is(last, errCanvasResourceMissing) {
			break
		}
	}
	var pathErr *os.PathError
	switch {
	case errors.Is(last, errCanvasResourceMissing):
		return fmt.Errorf("%s下载失败：下载服务器上没有这个文件，请联系站长", f.Label)
	case errors.Is(last, errCanvasResourceHash):
		return fmt.Errorf("%s下载后校验不通过，已丢弃，请稍后重试；反复出现请联系站长", f.Label)
	case errors.As(last, &pathErr):
		return fmt.Errorf("%s保存失败，请检查磁盘空间和目录权限", f.Label)
	}
	log.Printf("[花花画布] %s 下载中断：%v", f.Path, last)
	return fmt.Errorf("%s下载失败，请检查网络后重试（已下载的部分会保留，重试时接着下）", f.Label)
}

// fetch 从 .part 已有的位置接着下载，直到写满 f.Size。
func (s *canvasResourceStore) fetch(source, part string, f canvasResource, job *canvasResourceJob) error {
	var have int64
	if info, err := os.Stat(part); err == nil {
		have = info.Size()
	}
	if have > f.Size {
		have = 0
	}
	s.setReceived(job, have)
	if have == f.Size {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	idle := time.AfterFunc(canvasResourceIdleTimeout, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "huahua-toolbox")
	req.Header.Set("Accept-Encoding", "identity")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flag := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var start, end, total int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil || start != have || total != f.Size {
			_ = os.Remove(part)
			return errors.New("服务器返回的续传位置不对")
		}
		flag |= os.O_APPEND
	case http.StatusOK: // 服务器不支持续传，从头下
		have = 0
		flag |= os.O_TRUNC
	case http.StatusNotFound:
		return errCanvasResourceMissing
	case http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(part)
		return errors.New("服务器上的文件与清单大小不一致")
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(part, flag, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	buf := make([]byte, 256<<10)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			idle.Reset(canvasResourceIdleTimeout)
			if have+int64(n) > f.Size {
				_ = file.Truncate(0)
				return errCanvasResourceHash
			}
			if _, err := file.Write(buf[:n]); err != nil {
				return err
			}
			have += int64(n)
			s.setReceived(job, have)
		}
		if have == f.Size {
			return file.Close()
		}
		if readErr != nil {
			return readErr
		}
	}
}

func (s *canvasResourceStore) setReceived(job *canvasResourceJob, n int64) {
	s.mu.Lock()
	job.received = n
	s.mu.Unlock()
}

// serve 处理清单里的文件；返回 false 表示不归它管。
func (s *canvasResourceStore) serve(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/yingce-canvas/")
	f, ok := s.lookup(path)
	if !ok {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "只支持读取", http.StatusMethodNotAllowed)
		return true
	}
	if !s.cached(f) {
		job := s.start(f)
		select {
		case <-job.done:
		case <-r.Context().Done():
			return true
		}
		s.mu.Lock()
		err := job.err
		s.mu.Unlock()
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return true
		}
	}
	file, err := os.Open(s.cachePath(f))
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, f.Label+"读取失败，请重试", http.StatusServiceUnavailable)
		return true
	}
	defer file.Close()
	if strings.HasPrefix(path, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("ETag", `"`+f.SHA256+`"`)
	http.ServeContent(w, r, filepath.Base(path), time.Time{}, file)
	return true
}

type canvasResourceStatus struct {
	State    string `json:"state"` // bundled 随安装包 | ready 已下载 | missing 未下载 | downloading | failed
	Label    string `json:"label,omitempty"`
	Received int64  `json:"received,omitempty"`
	Total    int64  `json:"total,omitempty"`
	Message  string `json:"message,omitempty"`
}

// serveStatus：GET ?path=<相对 /yingce-canvas/ 的路径>，只查询，不触发下载。
func (s *canvasResourceStore) serveStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Query().Get("path"), "/yingce-canvas/")
	f, ok := s.lookup(path)
	if ok { // 用户自己把文件放回安装目录时，直接用安装目录里的
		if info, err := os.Stat(filepath.Join(filepath.Dir(s.manifestPath), filepath.FromSlash(f.Path))); err == nil && !info.IsDir() {
			ok = false
		}
	}
	if !ok {
		writeJSON(w, http.StatusOK, canvasResourceStatus{State: "bundled"})
		return
	}
	out := canvasResourceStatus{State: "missing", Label: f.Label, Total: f.Size}
	s.mu.Lock()
	job := s.jobs[f.SHA256]
	if job != nil {
		select {
		case <-job.done:
			if job.err != nil {
				out.State, out.Message = "failed", job.err.Error()
			}
		default:
			out.State, out.Received = "downloading", job.received
		}
	}
	s.mu.Unlock()
	if out.State == "missing" && s.cached(f) {
		out.State, out.Received = "ready", f.Size
	}
	writeJSON(w, http.StatusOK, out)
}
