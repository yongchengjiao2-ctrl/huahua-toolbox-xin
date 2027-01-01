package cut

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"
)

// 一键成片对素材的机械检查：声音大小、黑场、静帧。只在本机算，结果留在内存里，再做一次不重算。

const filmFrame = 20_000 // 声音每 20 毫秒量一次

type filmScan struct {
	levels []float32
	quiet  float64
	black  []takeRange
	freeze []takeRange
}

type filmCache struct {
	mu   sync.Mutex
	scan map[string]*filmScan
	memo map[string]any
}

const filmCacheMax = 4000

func (c *filmCache) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.memo[key]
	return v, ok
}

func (c *filmCache) put(key string, v any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.memo == nil || len(c.memo) >= filmCacheMax {
		c.memo = map[string]any{}
	}
	c.memo[key] = v
}

// fileKey 认的是文件内容有没有变，不是素材编号。
func fileKey(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
}

// filmScanOf 检查一条素材。有一项查不了就少一项，不影响选片。
func (e *Engine) filmScanOf(ctx context.Context, m *Media) *filmScan {
	key := fileKey(m.Path)
	if key == "" || !e.FFmpeg.Available {
		return nil
	}
	e.film.mu.Lock()
	old := e.film.scan[key]
	e.film.mu.Unlock()
	if old != nil {
		return old
	}
	s := &filmScan{}
	if m.HasAudio {
		if v, err := e.filmLevels(ctx, m); err == nil {
			s.levels = v
			sorted := slices.Clone(v)
			slices.Sort(sorted)
			if n := len(sorted); n > 0 {
				s.quiet = max(0.003, min(0.02, float64(sorted[n*9/10])*0.12))
			}
		}
	}
	if m.Kind == "video" {
		if log, err := e.takeLog(ctx, m); err == nil {
			spans := takeSpans(log, m.DurationUs)
			s.black, s.freeze = spans["black"], spans["freeze"]
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	e.film.mu.Lock()
	if e.film.scan == nil || len(e.film.scan) >= 512 {
		e.film.scan = map[string]*filmScan{}
	}
	e.film.scan[key] = s
	e.film.mu.Unlock()
	return s
}

func (e *Engine) filmLevels(ctx context.Context, m *Media) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, scanTime(2*time.Minute, m.DurationUs))
	defer cancel()
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-v", "error", "-nostdin", "-i", m.Path, "-vn", "-sn", "-dn", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	hideWindow(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	in := bufio.NewReaderSize(pipe, 64<<10)
	buf := make([]byte, filmFrame*8000/Second*2)
	var out []float32
	for {
		n, err := io.ReadFull(in, buf)
		if n >= 2 {
			sum := 0.0
			for i := 0; i+1 < n; i += 2 {
				v := float64(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
				sum += v * v
			}
			out = append(out, float32(math.Sqrt(sum/float64(n/2))))
		}
		if err != nil {
			break
		}
	}
	if err = cmd.Wait(); err != nil {
		return nil, err
	}
	return out, ctx.Err()
}

func (s *filmScan) at(us int64) float64 {
	i := int(us / filmFrame)
	if i < 0 || i >= len(s.levels) {
		return 0
	}
	return float64(s.levels[i])
}

// loudness 这段话平均多响，单位 dB。没有数据时当作正常。
func (s *filmScan) loudness(a, b int64) float64 {
	if len(s.levels) == 0 {
		return -20
	}
	sum, n := 0.0, 0
	for t := a; t < b; t += filmFrame {
		v := s.at(t)
		sum += v * v
		n++
	}
	return 10 * math.Log10(sum/float64(max(1, n))+1e-12)
}

// headCut 找这句话从哪里开始剪：在 t 之前最近的安静处，留一点气口，不早于 lo。
func (s *filmScan) headCut(t, lo int64) int64 {
	if s != nil && len(s.levels) > 0 {
		for x := t; x > lo; x -= filmFrame {
			if s.at(x) < s.quiet && s.at(x-filmFrame) < s.quiet {
				return max(lo, x-100_000)
			}
		}
		return lo
	}
	return max(lo, t-150_000)
}

// tailCut 找这句话剪到哪里：在 t 之后最近的安静处，不晚于 hi。
func (s *filmScan) tailCut(t, hi int64) int64 {
	if s != nil && len(s.levels) > 0 {
		for x := t; x < hi; x += filmFrame {
			if s.at(x) < s.quiet && s.at(x+filmFrame) < s.quiet {
				return min(hi, x+180_000)
			}
		}
		return hi
	}
	return min(hi, t+250_000)
}

// sounding 去掉整条素材头尾的静音。整条都安静时原样返回。
func (s *filmScan) sounding(dur int64) (int64, int64) {
	a, b := -1, -1
	if s != nil {
		for i, v := range s.levels {
			if float64(v) >= s.quiet {
				if a < 0 {
					a = i
				}
				b = i
			}
		}
	}
	if a < 0 {
		return 0, dur
	}
	return max(0, int64(a)*filmFrame-200_000), min(dur, int64(b+1)*filmFrame+300_000)
}
