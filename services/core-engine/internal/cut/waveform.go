package cut

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const waveRate = 8000

// waveJob 同一份波形只算一次，后来的请求等同一个结果。
type waveJob struct {
	done  chan struct{}
	peaks []float32
	err   error
}

// Waveform 返回归一化峰值（0..1），每秒 peaksPerSec 个点，缓存到磁盘。
// 计算不跟着某个请求取消：页面刷新或关掉后接着算完，下次直接用。失败不留缓存，再请求就重算。
func (e *Engine) Waveform(ctx context.Context, projectID, mediaID string, peaksPerSec int) ([]float32, error) {
	m, err := e.mediaFor(projectID, mediaID)
	if err != nil {
		return nil, err
	}
	if m.Kind == "image" || (m.Kind == "video" && !m.HasAudio) {
		return []float32{}, nil
	}
	if peaksPerSec <= 0 || peaksPerSec > 100 {
		peaksPerSec = 50
	}
	out := filepath.Join(e.cacheDir(projectID), "wave", cacheKey(m.cacheID(), fmt.Sprint(peaksPerSec))+".f32")
	read := func() []float32 {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 && len(b)%4 == 0 {
			return bytesToF32(b)
		}
		return nil
	}
	if v := read(); v != nil {
		return v, nil
	}
	job := &waveJob{done: make(chan struct{})}
	if old, busy := e.waveJobs.LoadOrStore(out, job); busy {
		job = old.(*waveJob)
	} else {
		path, dur := m.Path, m.DurationUs
		go func() {
			defer close(job.done)
			defer e.waveJobs.Delete(out)
			if v := read(); v != nil { // 上一次刚好算完
				job.peaks = v
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), scanTime(2*time.Minute, dur))
			defer cancel()
			job.peaks, job.err = e.scanWave(ctx, path, waveRate/peaksPerSec)
			if job.err != nil || len(job.peaks) == 0 {
				return
			}
			if _, err := e.GetProject(projectID); err != nil {
				return // 草稿已经删了，不再写缓存
			}
			if os.MkdirAll(filepath.Dir(out), 0o755) == nil { // 写不进去不影响这次使用
				if tmp := out + ".tmp"; os.WriteFile(tmp, f32ToBytes(job.peaks), 0o644) != nil || os.Rename(tmp, out) != nil {
					_ = os.Remove(tmp)
				}
			}
		}()
	}
	select {
	case <-job.done:
		return job.peaks, job.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e *Engine) scanWave(ctx context.Context, path string, win int) ([]float32, error) {
	if !e.FFmpeg.Available {
		return nil, errors.New("未找到 FFmpeg")
	}
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-i", path, "-vn", "-ac", "1", "-ar", fmt.Sprint(waveRate), "-f", "s16le", "-")
	hideWindow(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := startQuiet(cmd); err != nil {
		return nil, fmt.Errorf("提取波形失败: %w", err)
	}
	peaks, readErr := wavePeaks(bufio.NewReaderSize(pipe, 1<<16), win)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	if err := errors.Join(readErr, cmd.Wait()); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("提取波形失败: %w", err)
	}
	return peaks, nil
}

// wavePeaks 边读边取峰值：每 win 个采样一个点，最后按最大值拉满。不把整段声音放进内存。
func wavePeaks(r io.Reader, win int) ([]float32, error) {
	buf := make([]byte, win*2)
	peaks := []float32{}
	var mx float64
	for {
		n, err := io.ReadFull(r, buf)
		if n >= 2 {
			var pk float64
			for j := 0; j+1 < n; j += 2 {
				pk = max(pk, math.Abs(float64(int16(binary.LittleEndian.Uint16(buf[j:])))/32768))
			}
			mx = max(mx, pk)
			peaks = append(peaks, float32(pk))
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if mx > 0 {
		for i := range peaks {
			peaks[i] = float32(float64(peaks[i]) / mx)
		}
	}
	return peaks, nil
}
