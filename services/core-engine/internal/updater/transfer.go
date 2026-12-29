package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type TransferStats struct {
	Source     string         `json:"source"`
	OriginBPS  int64          `json:"originBps"`
	MirrorBPS  int64          `json:"mirrorBps"`
	Attempts   int            `json:"attempts"`
	Switches   int            `json:"switches"`
	Reused     int64          `json:"reusedBytes"`
	DeltaBytes int64          `json:"deltaBytes,omitempty"`
	DeltaTotal int64          `json:"deltaTotal,omitempty"`
	Failures   map[string]int `json:"failures,omitempty"`
}
type line struct{ name, url, auth string }

var digestPattern = regexp.MustCompile("^[0-9a-fA-F]{64}$")

func (l line) get(ctx context.Context, c *http.Client, offset, end int64) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "HuahuaToolbox-Updater/6")
	if l.auth != "" {
		req.Header.Set("Authorization", l.auth)
	}
	if end >= 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, end))
	} else if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	return c.Do(req)
}

// The probe never saves data. Only a pinned, public package may use a mirror.
func probe(ctx context.Context, c *http.Client, l line, size int64, sha string) int64 {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	n := min(size, 128<<10)
	r, e := l.get(ctx, c, 0, n-1)
	if e != nil {
		return 0
	}
	defer r.Body.Close()
	if r.StatusCode != 206 || r.Header.Get("Content-Range") != fmt.Sprintf("bytes 0-%d/%d", n-1, size) {
		return 0
	}
	if h := r.Header.Get("X-Huahua-SHA256"); h != "" && !strings.EqualFold(h, sha) {
		return 0
	}
	if _, e = io.CopyN(io.Discard, r.Body, n); e != nil {
		return 0
	}
	return int64(float64(n) / time.Since(start).Seconds())
}
func (m *Manager) transfer(ctx context.Context, seq uint64, mirror, target, auth, sha string, size int64, version, path string) (string, error) {
	pinned := digestPattern.MatchString(sha)
	c := m.buildHTTPClient(0)
	lines := []line{{"origin", target, auth}}
	stats := TransferStats{Source: "origin", Failures: map[string]int{}}
	if pinned && mirror != "" && size > 0 {
		lines = append(lines, line{"mirror", mirror, ""})
		results := make(chan int64, 1)
		go func(l line) { results <- probe(ctx, c, l, size, sha) }(lines[1])
		stats.OriginBPS = probe(ctx, c, lines[0], size, sha)
		stats.MirrorBPS = <-results
		if stats.MirrorBPS > stats.OriginBPS {
			slices.Reverse(lines)
		}
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return "", e
	}
	defer f.Close()
	offset, e := f.Seek(0, io.SeekEnd)
	if e != nil {
		return "", e
	}
	reset := func() error {
		offset = 0
		stats.Reused, stats.DeltaBytes, stats.DeltaTotal = 0, 0, 0
		if _, e := f.Seek(0, 0); e != nil {
			return e
		}
		return f.Truncate(0)
	}
	if !pinned || size <= 0 || offset > size {
		if e = reset(); e != nil {
			return "", e
		}
	}
	total := size
	publish := func(speed float64) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if seq != m.activeDownloadSeq {
			return
		}
		s := &m.status
		s.DownloadedBytes = offset
		s.TotalBytes = total
		s.SpeedBytesPerSec = math.Round(speed)
		s.ETASeconds = 0
		s.Percent = 0
		if total > 0 {
			s.Percent = math.Min(100, float64(offset)*100/float64(total))
			if speed > 0 && offset < total {
				s.ETASeconds = int64(math.Ceil(float64(total-offset) / speed))
			}
		}
		s.Transfer = stats
		s.Transfer.Failures = make(map[string]int)
		for k, v := range stats.Failures {
			s.Transfer.Failures[k] = v
		}
	}
	if offset == 0 && pinned && size > 0 && ctx.Err() == nil {
		reused, patched := m.patch(ctx, c, target, auth, f, sha, size, version, func(n, all int64, speed float64) {
			stats.DeltaBytes, stats.DeltaTotal = n, all
			offset, total = n, all
			publish(speed)
		})
		total = size
		if patched {
			stats.Reused = reused
		} else {
			stats.DeltaBytes, stats.DeltaTotal = 0, 0
			if e = reset(); e != nil {
				return "", e
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			publish(0)
			stats.Reused = m.delta(ctx, c, target, auth, f, sha, size, version)
		}
		offset, e = f.Seek(0, io.SeekEnd)
		if e != nil {
			return "", e
		}
		publish(0)
	}
	buf := make([]byte, 256<<10)
	var last string
	measured, accelerate := false, false
	for attempt := 0; attempt < maxDownloadAttempts; attempt++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if attempt > 0 && last != "checksum" && len(lines) == 1 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(downloadRetryDelay(attempt + 1)):
			}
		}
		src := lines[attempt%len(lines)]
		if attempt > 0 && src.name != stats.Source {
			stats.Switches++
		}
		stats.Source = src.name
		stats.Attempts++
		publish(0)
		reason, fatal := func() (string, error) {
			if accelerate {
				accelerate = false
				start, base := time.Now(), offset
				err := downloadRanges(ctx, c, src, offset, total, sha, version, func(data []byte) error {
					n, err := f.Write(data)
					offset += int64(n)
					publish(float64(offset-base) / time.Since(start).Seconds())
					return err
				})
				if err != nil {
					return "range", err
				}
				// On an unsupported or interrupted range, continue via the
				// original single stream without consuming a retry.
			}
			if total > 0 && offset == total {
				return "", nil
			}
			sub, cancel := context.WithCancel(ctx)
			defer cancel()
			timer := time.AfterFunc(12*time.Second, cancel)
			defer timer.Stop()
			r, err := src.get(sub, c, offset, -1)
			if err != nil {
				return "connection", nil
			}
			defer r.Body.Close()
			if v := r.Header.Get("X-Huahua-Release-Version"); v != "" && version != "latest" && v != version {
				if src.name == "origin" {
					return "version", errors.New("下载版本与更新清单不一致")
				}
				return "version", nil
			}
			if h := r.Header.Get("X-Huahua-SHA256"); h != "" {
				if sha != "" && !strings.EqualFold(sha, h) {
					return "checksum", nil
				}
				if sha == "" {
					sha = h
				}
			}
			switch r.StatusCode {
			case 401, 403:
				if src.name == "origin" {
					return "auth", errors.New("更新服务器拒绝下载，请登录统一账号并核对权限")
				}
				return "auth", nil
			case 206:
				if offset == 0 || total <= offset || r.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, total-1, total) {
					return "range", reset()
				}
			case 200:
				if size > 0 && r.ContentLength >= 0 && size != r.ContentLength {
					if len(lines) == 1 {
						return "size", errors.New("安装包大小与更新清单不一致")
					}
					return "size", nil
				}
				if offset > 0 {
					if e := reset(); e != nil {
						return "disk", e
					}
				}
				if r.ContentLength > 0 {
					total = r.ContentLength
				}
			case 416:
				return "range", reset()
			default:
				return fmt.Sprintf("http%d", r.StatusCode), nil
			}
			tick, window := time.Now(), time.Now()
			prev, base := offset, offset
			// Measure useful payload, excluding DNS, TLS and time to first byte.
			sample := attempt == 0 && !measured && pinned && total-offset >= 4*rangeBlock+sampleBytes && (r.StatusCode == 206 || strings.EqualFold(r.Header.Get("Accept-Ranges"), "bytes"))
			firstByte := time.Time{}
			origin := offset
			for {
				n, err := r.Body.Read(buf)
				if n > 0 {
					if firstByte.IsZero() {
						firstByte = time.Now()
					}
					timer.Reset(12 * time.Second)
					if total > 0 && offset+int64(n) > total {
						if e := reset(); e != nil {
							return "disk", e
						}
						return "size", errors.New("安装包大小与更新清单不一致")
					}
					if _, e := f.Write(buf[:n]); e != nil {
						return "disk", e
					}
					offset += int64(n)
					if sample && offset-origin >= sampleBytes {
						sample = false
						measured = true
						if useParallel(offset-origin, time.Since(firstByte)) {
							return "accelerate", nil
						}
					}
					if elapsed := time.Since(tick); elapsed >= 200*time.Millisecond {
						publish(float64(offset-prev) / elapsed.Seconds())
						tick = time.Now()
						prev = offset
					}
					if elapsed := time.Since(window); elapsed >= 3*time.Second && (total <= 0 || offset < total) {
						if float64(offset-base)/elapsed.Seconds() < 64*1024 {
							return "slow", nil
						}
						window = time.Now()
						base = offset
					}
				}
				if err == io.EOF {
					if total > 0 && offset != total {
						return "short", nil
					}
					return "", nil
				}
				if err != nil {
					return "interrupted", nil
				}
			}
		}()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if reason == "accelerate" {
			accelerate = true
			stats.Attempts--
			attempt--
			continue
		}
		if reason == "" {
			actual, e := verifyPEAndHashFile(path)
			if e == nil && (sha == "" || strings.EqualFold(actual, sha)) {
				publish(0)
				log.Printf("updater source=%s attempts=%d switches=%d reused=%d verified=%d", src.name, stats.Attempts, stats.Switches, stats.Reused, offset)
				return actual, f.Close()
			}
			if e != nil && !pinned {
				_ = reset()
				return "", e
			}
			reason = "checksum"
			if e = reset(); e != nil {
				return "", e
			}
		}
		stats.Failures[src.name+"/"+reason]++
		log.Printf("updater source=%s attempt=%d reason=%s bytes=%d", src.name, attempt+1, reason, offset)
		last = reason
		publish(0)
		if fatal != nil {
			return "", fatal
		}
	}
	if last == "slow" {
		return "", errors.New("线路持续低速，已保留已验证清单对应的下载进度，请重试续传")
	}
	if last == "checksum" {
		return "", errors.New("安装包 SHA-256 校验失败，已拒绝安装")
	}
	return "", fmt.Errorf("下载失败 (%s)，可重试续传", last)
}
