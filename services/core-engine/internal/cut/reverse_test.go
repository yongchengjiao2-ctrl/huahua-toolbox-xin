package cut

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func pcmOf(t *testing.T, path string, args ...string) []float64 {
	t.Helper()
	b, err := exec.Command("ffmpeg", append(append([]string{"-v", "error"}, args...), "-i", path, "-vn", "-ac", "1", "-ar", "48000", "-f", "s16le", "-")...).Output()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]float64, len(b)/2)
	for i := range out {
		out[i] = float64(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return out
}

// revError 倒放结果再倒回来，和原声逐采样比：每 10 毫秒一格的最大误差，以及误差超过 0.05 的格数。
func revError(got, want []float64) (worst float64, bad int) {
	n := min(len(got), len(want))
	for a := 0; a < n; a += 480 {
		e := 0.0
		for i := a; i < min(n, a+480); i++ {
			e = math.Max(e, math.Abs(got[i]-want[len(want)-1-i]))
		}
		if worst = math.Max(worst, e); e > 0.05 {
			bad++
		}
	}
	return
}

// 倒放：块和块之间不能有缝、不能重复，画面和声音一样长。
// HH_REV_VOICE 给一段真人声的文件时，用它再验证一次。
func TestReverseSeamless(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	srcs := map[string][]string{"扫频": {"-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*(200+60*t)*t)':d=14:s=44100"}}
	if v := os.Getenv("HH_REV_VOICE"); v != "" {
		srcs["人声"] = []string{"-t", "14", "-i", v}
	}
	for name, in := range srcs {
		for _, rate := range []string{"25", "30000/1001"} {
			t.Run(name+strings.ReplaceAll(rate, "/", "_"), func(t *testing.T) {
				src := filepath.Join(dir, name+strings.ReplaceAll(rate, "/", "_")+".mp4")
				args := append([]string{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=14:r=" + rate}, in...)
				if b, err := exec.Command("ffmpeg", append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "256k", "-t", "14", src)...).CombinedOutput(); err != nil {
					t.Fatal(string(b))
				}
				info, err := e.probeSrc(context.Background(), src)
				if err != nil {
					t.Fatal(err)
				}
				const in0, span = 0.7, 12.4
				out, err := e.reverseSegment(context.Background(), src, info, in0, span, filepath.Join(dir, "rev"))
				if err != nil {
					t.Fatal(err)
				}
				got := pcmOf(t, out)
				all := pcmOf(t, src)
				want := all[int(in0*48000):int(math.Round((in0+span)*48000))]
				worst, bad := revError(got, want)
				b, _ := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v", "-show_entries", "stream=nb_read_frames,duration", "-of", "csv=p=0", out).Output()
				f := strings.Split(strings.TrimSpace(string(b)), ",")
				frames, _ := strconv.Atoi(f[len(f)-1])
				fps := 25.0
				if rate != "25" {
					fps = 30000.0 / 1001
				}
				extra := float64(len(got)-len(want)) / 48
				t.Logf("声音长度差 %.2f 毫秒，画面 %d 帧（应 %.0f），逐采样最大误差 %.4f，对不上的 10 毫秒格 %d/%d", extra, frames, span*fps, worst, bad, len(want)/480)
				if math.Abs(extra) > 0.05 || frames != int(math.Round(span*fps)) || bad > 0 {
					t.Error("倒放有缝、有重复或长度不对")
				}
			})
		}
	}
}

// 预览用的倒放文件：后台做好，一段素材切成几段共用一个，声音和画面对得上。
func TestReverseProxy(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=9:r=25", "-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*(200+60*t)*t)':d=9:s=48000", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "256k", src).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	p, _ := e.CreateProject("倒放", "16:9")
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "m", Name: "a", Path: src, Kind: "video", DurationUs: 9 * Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "m", "inUs": Second, "durationUs": 7 * Second}), op("split_clip", map[string]any{"atUs": 3 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	var ops []Op
	for _, c := range p.MainTrack().Clips {
		ops = append(ops, op("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"reversed": true}}))
	}
	if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", ops); err != nil {
		t.Fatal(err)
	}
	files := map[string]RevProxy{}
	for i := 0; i < 300 && len(files) == 0; i++ {
		list, err := e.ReverseProxies(p.ID)
		if err != nil || len(list) != 2 {
			t.Fatal(err, list)
		}
		for _, v := range list {
			if v.Status == "ready" {
				files[v.File] = v
			} else if v.Status == "failed" {
				t.Fatal(v.Error)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(files) != 1 {
		t.Fatal("切开的两段应共用一个文件", files)
	}
	for name, v := range files {
		got, all := pcmOf(t, filepath.Join(e.cacheDir(p.ID), "rev", name)), pcmOf(t, src)
		want := all[v.FromUs*48/1000 : min(int64(len(all)), v.ToUs*48/1000)]
		worst, bad := revError(got, want)
		t.Logf("%d–%d，最大误差 %.3f，对不上的格 %d/%d", v.FromUs, v.ToUs, worst, bad, len(want)/480)
		if bad > 8 { // 两头各有几格受压缩影响
			t.Error("预览的倒放声音对不上")
		}
	}
}
