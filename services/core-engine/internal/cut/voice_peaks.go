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
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// 人声区间：按真实波形判断。算法与数值参照 AIYOUMOVIE（MIT，yubowen123/AIYOUMOVIE@d5729aa
// 的 Editroom/Engine/Loudness.swift，许可见 internal/cutgw/agentskills/LICENSE-AIYOUMOVIE）：每 0.05 秒取峰值，乘片段音量和淡入淡出，大于 0.03 算有声；
// 停顿短于 0.35 秒视为连续。
// 只在引擎里算一次，导出、剪映换算、预览（/voice-spans）都用这个结果。

const (
	voicePeakRate = 200 // 每秒峰值个数
	voiceStepUs   = 50_000
	voiceLevel    = 0.03
	voicePauseUs  = 350_000
)

type timeSpan struct{ a, b int64 }

type peakSource func(m *Media) []float32

// voicePeaks 素材的原始峰值（0..1，取各声道里最大的），带磁盘缓存。
// 和画时间线用的 Waveform 不同：那份按最大值拉满了，不能拿来判断有没有声音。
// make 为假时只读缓存，没有就返回空。
func (e *Engine) voicePeaks(ctx context.Context, pid string, m *Media, make bool) ([]float32, error) {
	st, err := os.Stat(m.Path)
	if err != nil {
		return nil, err
	}
	out := filepath.Join(e.cacheDir(pid), "wave", cacheKey(m.Path, fmt.Sprint(st.Size(), st.ModTime().UnixNano()), "raw200")+".f32")
	read := func() []float32 {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 && len(b)%4 == 0 {
			return bytesToF32(b)
		}
		return nil
	}
	if v := read(); v != nil || !make {
		return v, nil
	}
	lock, _ := e.peakLocks.LoadOrStore(out, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	if v := read(); v != nil { // 别的请求刚生成好
		return v, nil
	}
	if !e.FFmpeg.Available {
		return nil, errors.New("未找到 FFmpeg")
	}
	ctx, cancel := context.WithTimeout(ctx, scanTime(10*time.Minute, m.DurationUs))
	defer cancel()
	peaks, err := decodePeaks(ctx, e.FFmpeg.FFmpegPath, m.Path)
	if err != nil {
		return nil, err
	}
	if os.MkdirAll(filepath.Dir(out), 0o755) == nil { // 缓存写不进去不影响这次使用
		tmp := out + ".tmp"
		if os.WriteFile(tmp, f32ToBytes(peaks), 0o644) == nil {
			_ = os.Rename(tmp, out)
		}
	}
	return peaks, nil
}

// decodePeaks 边解码边取峰值，不把整段声音放进内存。
func decodePeaks(ctx context.Context, ffmpeg, path string) ([]float32, error) {
	const rate = 48000
	// first_pts=0：声音比画面晚开始时补上静音，时间才对得上
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i", path, "-vn", "-map", "0:a:0", "-af", "aresample=48000:async=1:first_pts=0", "-c:a", "pcm_s16le", "-f", "wav", "-")
	hideWindow(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	peaks, readErr := wavPeaks(bufio.NewReaderSize(pipe, 1<<16), rate/voicePeakRate)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	if err := errors.Join(readErr, cmd.Wait()); err != nil {
		return nil, fmt.Errorf("提取波形失败: %w", err)
	}
	if len(peaks) == 0 {
		return nil, errors.New("没有声音数据")
	}
	return peaks, nil
}

func wavPeaks(r io.Reader, frames int) ([]float32, error) {
	head := make([]byte, 12)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	channels := 0
	for { // 逐块跳到 data；管道输出里 data 的长度是占位值，读到结束为止
		if _, err := io.ReadFull(r, head[:8]); err != nil {
			return nil, err
		}
		if string(head[:4]) == "data" {
			break
		}
		size := int64(binary.LittleEndian.Uint32(head[4:8]))
		if string(head[:4]) == "fmt " && size >= 16 && size < 1024 {
			f := make([]byte, size)
			if _, err := io.ReadFull(r, f); err != nil {
				return nil, err
			}
			channels = int(binary.LittleEndian.Uint16(f[2:]))
			continue
		}
		if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil {
			return nil, err
		}
	}
	if channels <= 0 {
		return nil, errors.New("声道数无效")
	}
	var out []float32
	buf := make([]byte, frames*channels*2)
	for {
		n, err := io.ReadFull(r, buf)
		if n >= 2 {
			top := 0
			for i := 0; i+1 < n; i += 2 {
				v := int(int16(binary.LittleEndian.Uint16(buf[i:])))
				top = max(top, v, -v)
			}
			out = append(out, float32(top)/32768)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// fadeAt 淡入淡出在片段内某一刻的倍数，与导出的两个 afade 相同。
func fadeAt(c *Clip, local int64) float64 {
	g := 1.0
	if c.FadeInUs > 0 {
		g *= math.Max(0, math.Min(1, float64(local)/float64(c.FadeInUs)))
	}
	if fo := min(c.FadeOutUs, c.DurationUs); fo > 0 {
		g *= math.Max(0, math.Min(1, float64(c.DurationUs-local)/float64(fo)))
	}
	return g
}

func clipActivity(c *Clip, peaks []float32) []timeSpan {
	var out []timeSpan
	open := int64(-1)
	for t := int64(0); t < c.DurationUs; t += voiceStepUs {
		a, b := srcAt(c, float64(t)), srcAt(c, float64(min(t+voiceStepUs, c.DurationUs)))
		if a > b {
			a, b = b, a // 倒放
		}
		lo := max(0, int(a/1e6*voicePeakRate))
		hi := min(len(peaks)-1, int(b/1e6*voicePeakRate))
		var peak float32
		for i := lo; i <= hi; i++ {
			peak = max(peak, peaks[i])
		}
		active := float64(peak)*clampProp("volume", AnimValue(c, "volume", t))*fadeAt(c, t) > voiceLevel
		if active && open < 0 {
			open = t
		}
		if !active && open >= 0 {
			out = append(out, timeSpan{c.StartUs + open, c.StartUs + t})
			open = -1
		}
	}
	if open >= 0 {
		out = append(out, timeSpan{c.StartUs + open, c.EndUs()})
	}
	return out
}

func mergeSpans(out []timeSpan) []timeSpan {
	sort.Slice(out, func(i, j int) bool { return out[i].a < out[j].a || out[i].a == out[j].a && out[i].b < out[j].b })
	merged := out[:0]
	for _, s := range out {
		if n := len(merged); n > 0 && s.a-merged[n-1].b < voicePauseUs {
			merged[n-1].b = max(merged[n-1].b, s.b)
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// voiceSpans 时间线上有人声的区间。拿不到波形的片段整段算有声，名字放进 rough。
func voiceSpans(p *Project, peaks peakSource) (spans []timeSpan, rough []string) {
	return activeSpans(p, peaks, func(t *Track, c *Clip) bool { return isVoice(p, t, c) })
}

// voiceMap 每段音乐该在哪里压低：指定了轨道的按那些轨道，其余用自动判断的人声。
type voiceMap struct {
	auto  []timeSpan
	under map[string][]timeSpan
}

func underKey(ids []string) string { return strings.Join(ids, ",") }

// underTracks 指定的轨道里还在的。全被删掉时回到自动判断，不会变成从不压低。
func underTracks(p *Project, c *Clip) []string {
	var ids []string
	for _, id := range c.DuckUnder {
		if p.FindTrack(id) != nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func (v voiceMap) of(c *Clip) []timeSpan {
	if s, ok := v.under[underKey(c.DuckUnder)]; ok {
		return s
	}
	return v.auto
}

func duckVoices(p *Project, peaks peakSource) (voiceMap, []string) {
	out := voiceMap{under: map[string][]timeSpan{}}
	var rough []string
	note := func(names []string) {
		for _, n := range names {
			if !slices.Contains(rough, n) {
				rough = append(rough, n)
			}
		}
	}
	auto := false
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.DuckDB >= 0 {
				continue
			}
			ids := underTracks(p, c)
			if len(ids) == 0 {
				auto = true
				continue
			}
			key := underKey(c.DuckUnder)
			if _, done := out.under[key]; done {
				continue
			}
			spans, names := activeSpans(p, peaks, func(t *Track, c *Clip) bool { return slices.Contains(ids, t.ID) && c.DuckDB == 0 })
			out.under[key] = spans
			note(names)
		}
	}
	if auto {
		spans, names := voiceSpans(p, peaks)
		out.auto = spans
		note(names)
	}
	return out, rough
}

func activeSpans(p *Project, peaks peakSource, want func(*Track, *Clip) bool) (spans []timeSpan, rough []string) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Kind == "compound" && c.Compound != nil {
				if !trackSilent(p, t) && !(t.Kind == TrackVideo && t.Hidden) && want(t, c) {
					in, names := compoundVoice(p, c, peaks)
					spans = append(spans, in...)
					for _, n := range names {
						if !slices.Contains(rough, n) {
							rough = append(rough, n)
						}
					}
				}
				continue
			}
			if !clipAudible(p, t, c) || !want(t, c) {
				continue
			}
			m := p.FindMedia(c.MediaID)
			var wave []float32
			if peaks != nil {
				wave = peaks(m)
			}
			if len(wave) == 0 {
				spans = append(spans, timeSpan{c.StartUs, c.EndUs()})
				if name := firstNonEmpty(m.Name, c.Name, "声音"); !slices.Contains(rough, name) {
					rough = append(rough, name)
				}
				continue
			}
			spans = append(spans, clipActivity(c, wave)...)
		}
	}
	return mergeSpans(spans), rough
}

func ducking(p *Project) bool {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.DuckDB < 0 {
				return true
			}
		}
	}
	return false
}

// duckSpans 压低音乐要用的人声区间；没有要压低的片段时不去读波形。
// wait 为真时没有波形就先生成。不能持有 e.mu。
func (e *Engine) duckSpans(ctx context.Context, p *Project, wait bool) (voiceMap, []string, error) {
	if !ducking(p) {
		return voiceMap{}, nil, nil
	}
	seen := map[string][]float32{}
	spans, rough := duckVoices(p, func(m *Media) []float32 {
		if v, ok := seen[m.ID]; ok {
			return v
		}
		if ctx.Err() != nil {
			return nil
		}
		v, _ := e.voicePeaks(ctx, p.ID, m, wait)
		seen[m.ID] = v
		return v
	})
	return spans, rough, ctx.Err()
}

func roughNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	if len(names) > 3 {
		names = append(slices.Clone(names[:3]), fmt.Sprintf("等 %d 份素材", len(names)))
	}
	return "没有取到「" + strings.Join(names, "、") + "」的波形，这部分按片段范围压低音乐"
}
