package runtimehub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// packManifest describes a runtime pack split into one or more zip parts. Concatenating the parts
// in order gives the original zip. A GitHub release asset is limited to 2 GB, so large packs are
// published as several parts plus this manifest.
type packManifest struct {
	Name   string         `json:"name"`
	SHA256 string         `json:"sha256"`
	Size   int64          `json:"size"`
	Parts  []packManifest `json:"parts"`
	URL    string         `json:"url"`
}

const maxManifestBytes = 1 << 20

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func isPackManifestURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".json")
}

func (m *Manager) fetchPackManifest(ctx context.Context, manifestURL string) (*packManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "HuahuaToolbox/6.0 RuntimeHub")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载连接失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("下载源上还没有这个组件包（HTTP 404）")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载源返回 HTTP %d（%s）", resp.StatusCode, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取组件清单失败: %w", err)
	}
	if len(raw) > maxManifestBytes {
		return nil, fmt.Errorf("%w: 组件清单过大", ErrValidationFailed)
	}
	var mf packManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, fmt.Errorf("%w: 组件清单格式无效", ErrValidationFailed)
	}
	if len(mf.Parts) == 0 {
		return nil, fmt.Errorf("%w: 组件清单里没有分卷", ErrValidationFailed)
	}
	base, _ := url.Parse(manifestURL)
	for i := range mf.Parts {
		p := &mf.Parts[i]
		ref := firstNonEmptyTrimmed(p.URL, p.Name)
		if ref == "" || p.Size <= 0 || len(p.SHA256) != 64 {
			return nil, fmt.Errorf("%w: 第 %d 个分卷信息不完整", ErrValidationFailed, i+1)
		}
		if strings.Contains(ref, "://") {
			p.URL = ref
		} else {
			// Plain file names resolve next to the manifest (same release).
			u := *base
			u.Path = path.Join(path.Dir(base.Path), path.Base(ref))
			u.RawQuery = ""
			p.URL = u.String()
		}
		if err := validateDownloadURL(p.URL); err != nil {
			return nil, err
		}
	}
	return &mf, nil
}

// downloadManifestPack downloads every part listed in the manifest into destPath (concatenated),
// checks each part's size and SHA-256, and returns the SHA-256 of the joined zip.
func (m *Manager) downloadManifestPack(ctx context.Context, taskID, manifestURL, destPath string) (string, error) {
	mf, err := m.fetchPackManifest(ctx, manifestURL)
	if err != nil {
		return "", err
	}
	var total int64
	for _, p := range mf.Parts {
		total += p.Size
	}
	if mf.Size > 0 && mf.Size != total {
		return "", fmt.Errorf("%w: 组件清单里的总大小与分卷不符", ErrValidationFailed)
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", fmt.Errorf("创建临时下载文件失败: %w", err)
	}
	defer out.Close()

	m.updateTask(taskID, func(t *DownloadTask) {
		t.TotalBytes = total
		t.Stage = StageDownloading
	})

	whole := sha256.New()
	var done int64
	start := time.Now()
	for i, p := range mf.Parts {
		if p.Size <= 0 || p.Size > 2<<30 {
			return "", ErrValidationFailed
		}
		var partErr error
		for attempt := 0; attempt <= 4; attempt++ {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if _, err = out.Seek(done, io.SeekStart); err != nil {
				return "", err
			}
			partHash := sha256.New()
			var n int64
			if attempt == 0 {
				n, partErr = io.CopyN(partHash, out, p.Size)
			} else {
				if attempt > 1 {
					select {
					case <-ctx.Done():
						return "", ctx.Err()
					case <-time.After(200 * time.Millisecond << (attempt - 2)):
					}
				}
				if err = out.Truncate(done); err != nil {
					return "", err
				}
				n, partErr = m.streamPart(ctx, taskID, p.URL, io.MultiWriter(out, partHash), done, total, start)
			}
			if partErr == nil && n == p.Size && strings.EqualFold(hex.EncodeToString(partHash.Sum(nil)), p.SHA256) {
				break
			}
			if partErr == nil {
				partErr = ErrSHA256Mismatch
			}
		}
		if partErr != nil {
			return "", fmt.Errorf("第 %d/%d 个分卷: %w", i+1, len(mf.Parts), partErr)
		}
		done += p.Size
	}
	if err = out.Truncate(total); err != nil {
		return "", err
	}
	if err = out.Sync(); err != nil {
		return "", err
	}
	if _, err = out.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err = io.Copy(whole, out); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(whole.Sum(nil))
	if mf.SHA256 != "" && !strings.EqualFold(sum, mf.SHA256) {
		return "", fmt.Errorf("%w：期望 %s，实际 %s", ErrSHA256Mismatch, mf.SHA256, sum)
	}
	return sum, nil
}

func (m *Manager) streamPart(ctx context.Context, taskID, partURL string, out io.Writer, base, total int64, start time.Time) (int64, error) {
	// A stalled connection must not block setup indefinitely. A slow but
	// progressing transfer can take as long as necessary.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(90*time.Second, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, partURL, nil)
	if err != nil {
		return 0, fmt.Errorf("构造下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "HuahuaToolbox/6.0 RuntimeHub")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("下载连接失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("下载源返回 HTTP %d（%s）", resp.StatusCode, resp.Status)
	}
	buf := make([]byte, 64*1024)
	var n int64
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		k, rErr := resp.Body.Read(buf)
		if k > 0 {
			idle.Reset(90 * time.Second)
			if _, wErr := out.Write(buf[:k]); wErr != nil {
				return n, fmt.Errorf("写入下载文件失败: %w", wErr)
			}
			n += int64(k)
			now := time.Now()
			if now.Sub(last) >= 50*time.Millisecond || rErr == io.EOF {
				got := base + n
				speed := 0.0
				if el := now.Sub(start).Seconds(); el > 0 {
					speed = float64(got) / el
				}
				pct := 0.0
				if total > 0 {
					pct = math.Min(99.0, math.Round((float64(got)/float64(total))*1000)/10)
				}
				m.updateTask(taskID, func(t *DownloadTask) {
					t.DownloadedBytes = got
					t.TotalBytes = total
					t.Percent = pct
					t.SpeedBytesPerSec = math.Round(speed)
				})
				last = now
			}
		}
		if rErr == io.EOF {
			return n, nil
		}
		if rErr != nil {
			return n, fmt.Errorf("读取下载流失败: %w", rErr)
		}
	}
}
