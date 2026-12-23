package cut

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

// wholeWave 是改动前的算法：整段读进内存再算。新算法要和它逐项一致。
func wholeWave(raw []byte, win int) []float32 {
	n := len(raw) / 2
	peaks := make([]float32, 0, n/win+1)
	var mx float64
	for i := 0; i < n; i += win {
		end := i + win
		if end > n {
			end = n
		}
		var pk float64
		for j := i; j < end; j++ {
			v := math.Abs(float64(int16(binary.LittleEndian.Uint16(raw[j*2:]))) / 32768)
			if v > pk {
				pk = v
			}
		}
		if pk > mx {
			mx = pk
		}
		peaks = append(peaks, float32(pk))
	}
	if mx > 0 {
		for i := range peaks {
			peaks[i] = float32(float64(peaks[i]) / mx)
		}
	}
	return peaks
}

func TestWavePeaksMatchWholeFile(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for _, win := range []int{80, 160, 800, 8000} {
		for _, n := range []int{0, 1, 2, 3, win*2 - 1, win * 2, win*2 + 1, win*2 + 2, win*7 + 5} {
			raw := make([]byte, n)
			r.Read(raw)
			if n > 100 { // 最响的负数：绝对值比最大正数多 1
				binary.LittleEndian.PutUint16(raw[40:], 0x8000)
			}
			want := wholeWave(raw, win)
			for name, src := range map[string]io.Reader{"整块": bytes.NewReader(raw), "零碎": iotest.OneByteReader(bytes.NewReader(raw))} {
				if got, err := wavePeaks(src, win); err != nil || !slices.Equal(got, want) {
					t.Fatalf("win %d、%d 字节（%s）不一致 %v", win, n, name, err)
				}
			}
		}
	}
	if got, _ := wavePeaks(bytes.NewReader(make([]byte, 640)), 160); !slices.Equal(got, []float32{0, 0}) {
		t.Fatal("静音", got)
	}
	if _, err := wavePeaks(io.MultiReader(bytes.NewReader(make([]byte, 999)), iotest.ErrReader(errors.New("断了"))), 160); err == nil {
		t.Fatal("读到一半断了却算成功")
	}
}

func waveProject(t *testing.T, sec int) (*Engine, *Project, *Media) {
	t.Helper()
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 FFmpeg")
	}
	path := filepath.Join(t.TempDir(), "声音.wav")
	if b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=300:duration=%d,volume='0.2+0.6*abs(sin(t))':eval=frame", sec), "-ac", "2", "-ar", "44100", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	p, err := e.CreateProject("波形", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	m := &Media{ID: "w", Name: "声音", Path: path, Kind: "audio", DurationUs: int64(sec) * Second, HasAudio: true}
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{m}); err != nil {
		t.Fatal(err)
	}
	return e, p, m
}

func TestWaveformMatchesOldResult(t *testing.T) {
	e, p, m := waveProject(t, 21)
	raw, err := exec.Command(e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-i", m.Path, "-vn", "-ac", "1", "-ar", "8000", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, pps := range []int{0, 7, 50, 100} {
		want := wholeWave(raw, 8000/map[bool]int{true: pps, false: 50}[pps > 0])
		for _, from := range []string{"新算", "缓存"} {
			got, err := e.Waveform(context.Background(), p.ID, m.ID, pps)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("%s 每秒 %d 点不一致：%d 和 %d 个，%v", from, pps, len(got), len(want), err)
			}
		}
	}
}

// 用一个会记次数的假 FFmpeg 检查：同时来的只算一次；第一个请求走了不影响别人；失败能重试，不留坏缓存。
func TestWaveformOnceAndRetry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用到 shell 脚本")
	}
	e, p, m := waveProject(t, 1)
	dir := t.TempDir()
	real, fake, log := e.FFmpeg.FFmpegPath, filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "log")
	install := func(body string) {
		if err := os.WriteFile(fake, []byte("#!/bin/sh\necho x >> '"+log+"'\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runs := func() int { b, _ := os.ReadFile(log); return len(b) / 2 }
	cached := func() int { f, _ := filepath.Glob(filepath.Join(e.cacheDir(p.ID), "wave", "*")); return len(f) }
	e.FFmpeg.FFmpegPath = fake

	install("head -c 4000 /dev/zero | tr '\\0' 'A'; exit 1\n") // 给了一半数据后出错
	if _, err := e.Waveform(context.Background(), p.ID, m.ID, 50); err == nil {
		t.Fatal("出错却返回了波形")
	}
	if runs() != 1 || cached() != 0 {
		t.Fatal("失败后留下了缓存", runs(), cached())
	}
	install("sleep 0.5; exec '" + real + "' \"$@\"\n")
	early, stop := context.WithCancel(context.Background())
	left := make(chan error, 1)
	go func() { _, err := e.Waveform(early, p.ID, m.ID, 50); left <- err }()
	time.Sleep(150 * time.Millisecond)
	stop()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([][]float32, 8)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i], _ = e.Waveform(context.Background(), p.ID, m.ID, 50) }()
	}
	wg.Wait()
	for _, v := range got {
		if len(v) != 50 || !slices.Equal(v, got[0]) {
			t.Fatal("结果不一致", len(v))
		}
	}
	if runs() != 2 || cached() != 1 {
		t.Fatal("应该只重算一次", runs(), cached())
	}
}

func TestScanTimeGrows(t *testing.T) {
	const day = 24 * 3600 * Second
	if scanTime(time.Minute, 0) != time.Minute || scanTime(time.Minute, -5) != time.Minute {
		t.Fatal("基础时间变了")
	}
	if got := scanTime(2*time.Minute, 2*3600*Second); got < 2*time.Hour {
		t.Fatal("两小时素材给的时间不够", got)
	}
	if scanTime(0, day) <= 0 || seekTime(20*time.Second, day) <= 20*time.Second {
		t.Fatal("溢出或没有放宽")
	}
}

// 片尾之后的时刻取最后一帧，不能取成开头；声音比画面长时往前找。
func TestThumbnailAtEnd(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 FFmpeg")
	}
	path := filepath.Join(t.TempDir(), "红到蓝.mp4")
	if b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-f", "lavfi", "-i", "color=red:s=64x64:r=25:d=2", "-f", "lavfi", "-i", "color=blue:s=64x64:r=25:d=2", "-f", "lavfi", "-i", "sine=d=4.8",
		"-filter_complex", "[0][1]concat[v]", "-map", "[v]", "-map", "2:a", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	p, _ := e.CreateProject("片尾", "9:16")
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "v", Name: "v", Path: path, Kind: "video", DurationUs: 4800000, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	for at, blue := range map[int64]bool{0: false, -5: false, Second: false, 3 * Second: true, 4700000: true, 4800000: true, 99 * Second: true} {
		out, err := e.Thumbnail(context.Background(), p.ID, "v", at, 64)
		if err != nil {
			t.Fatal(at, err)
		}
		f, err := os.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		im, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if r, _, b, _ := im.At(32, 32).RGBA(); (b > r) != blue {
			t.Fatalf("%d 取错了画面", at)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(e.cacheDir(p.ID), "thumb", "*.t_*")); len(left) != 0 {
		t.Fatal("留下了临时文件", left)
	}
}
