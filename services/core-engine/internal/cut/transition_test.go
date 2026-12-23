package cut

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// 转场时上一段在底下继续播，不是从黑场出来。从导出的文件里取帧核对颜色。
func TestTransitionsOverlap(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir, ctx, ui := t.TempDir(), context.Background(), Actor{Kind: "ui"}
	const fps, W, H = 30, 320, 180
	// parts 秒数和颜色首尾相接，全是关键帧，带声音
	media := func(name string, parts ...any) string {
		path, src, in := filepath.Join(dir, name+".mp4"), "", ""
		for i := 0; i < len(parts); i += 2 {
			src += fmt.Sprintf("color=c=%s:s=%dx%d:r=%d:d=%v[v%d];", parts[i], W, H, fps, parts[i+1], i)
			in += fmt.Sprintf("[v%d]", i)
		}
		synth(t, e, path, "-f", "lavfi", "-i", "sine=frequency=300:duration=9", "-filter_complex", src+in+fmt.Sprintf("concat=n=%d[v]", len(parts)/2),
			"-map", "[v]", "-map", "0:a", "-c:v", "libx264", "-g", "1", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest")
		return path
	}
	long := media("长", "red", 1, "0x00ff00", 2) // 出点在 1 秒，后面是绿色
	short := media("短", "red", 1)               // 出点之后没有素材
	back := media("倒", "0x00ff00", 1, "red", 1) // 倒放从 2 秒到 1 秒，出点之后是绿色
	next := media("后", "blue", 3)
	type shot struct {
		x       float64 // 画面里的横向位置
		at      int     // 转场开始后第几帧，全长 20 帧
		r, g, b float64
	}
	smooth := func(a, b, x float64) float64 { x = max(0, min(1, (x-a)/(b-a))); return x * x * (3 - 2*x) }
	// fadeblack / fadewhite：前后两段各占多少，剩下是黑或白
	thru := func(k, base float64) (float64, float64, float64) {
		p := 1 - k
		a, b := p*smooth(.8, 1, p), k*(1-smooth(.2, 1, p))
		rest := (1 - a - b) * base
		return rest, a*255 + rest, b*255 + rest
	}
	mix := func(at int, base float64) shot { r, g, b := thru(float64(at)/20, base); return shot{.5, at, r, g, b} }
	run := func(name, first string, args, patch map[string]any, kind string, gap int64, shots ...shot) (*Project, string) {
		t.Helper()
		p, _ := e.CreateProject(name, "16:9")
		_, added, fails, err := e.ImportPaths(ctx, p.ID, ui, []string{first, next})
		if err != nil || len(added) != 2 {
			t.Fatal(err, fails)
		}
		do := func(typ string, args map[string]any) *OpResult {
			t.Helper()
			_, r, err := e.Do(p.ID, ui, "", []Op{op(typ, args)})
			if err != nil {
				t.Fatal(name, err)
			}
			return r[0]
		}
		in := map[string]any{"mediaId": added[0].ID, "inUs": 0, "durationUs": Second}
		for k, v := range args {
			in[k] = v
		}
		a := do("add_clip", in).ClipIDs[0]
		b := do("add_clip", map[string]any{"mediaId": added[1].ID, "inUs": 0, "durationUs": 2 * Second}).ClipIDs[0]
		if patch != nil {
			do("set_clip", map[string]any{"clipId": a, "patch": patch})
		}
		if gap > 0 {
			q, _ := e.GetProject(p.ID)
			do("set_track", map[string]any{"trackId": q.MainTrack().ID, "free": true})
			do("move_clip", map[string]any{"clipId": b, "startUs": Second + gap})
		}
		q, _ := e.GetProject(p.ID)
		total := q.DurationUs()
		if kind != "" {
			do("set_clip", map[string]any{"clipId": b, "patch": map[string]any{"transitionIn": map[string]any{"kind": kind, "durationUs": 20 * Second / fps}}})
		}
		q, _ = e.GetProject(p.ID)
		_, _, c := q.FindClip(b)
		if q.DurationUs() != total {
			t.Fatal(name, "总时长变了")
		}
		j, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Resolution: "480", FPS: fps, Quality: "high"})
		if err != nil {
			t.Fatal(err)
		}
		if j = waitExport(t, e, j.ID); j.Status != "done" {
			t.Fatal(name, j.Error)
		}
		want := int(total * fps / Second)
		raw, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", j.Output, "-an", "-vf", "scale=40:20:flags=area", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
		if err != nil || len(raw) != want*2400 {
			t.Fatalf("%s：%d 帧，应是 %d", name, len(raw)/2400, want)
		}
		for _, s := range shots {
			n := int(c.StartUs*fps/Second) + s.at
			px := raw[n*2400+10*40*3+int(s.x*40)*3:][:3]
			for i, v := range []float64{s.r, s.g, s.b} {
				if math.Abs(float64(px[i])-v) > 26 {
					t.Errorf("%s 第 %d 帧 x=%.1f：%v，应是 %.0f %.0f %.0f", name, s.at, s.x, px, s.r, s.g, s.b)
					break
				}
			}
		}
		return q, j.Output
	}
	pcm := func(path string) []byte {
		b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", path, "-vn", "-ar", "8000", "-ac", "1", "-f", "s16le", "-").Output()
		if err != nil || len(b) == 0 {
			t.Fatal(err)
		}
		return b
	}

	half := []shot{{.5, 0, 0, 255, 0}, {.5, 10, 0, 127, 127}, {.5, 19, 0, 13, 242}, {.5, 21, 0, 0, 255}}
	_, plain := run("没有转场", long, nil, nil, "", 0, shot{.5, -1, 255, 0, 0}, shot{.5, 0, 0, 0, 255})
	_, faded := run("叠化", long, nil, nil, "dissolve", 0, append(half, shot{.5, -1, 255, 0, 0})...)
	if !bytes.Equal(pcm(plain), pcm(faded)) {
		t.Error("加了转场，声音变了")
	}
	run("素材不够", short, nil, nil, "dissolve", 0, shot{.5, 1, 242, 0, 13}, shot{.5, 10, 127, 0, 127}, shot{.5, 18, 26, 0, 230})
	run("中间有空隙", long, nil, nil, "dissolve", Second/2, shot{.5, -5, 0, 0, 0}, shot{.5, 10, 0, 0, 127}, shot{.5, 21, 0, 0, 255})
	run("向左擦除", long, nil, nil, "wipe_left", 0, shot{.2, 10, 0, 0, 255}, shot{.8, 10, 0, 255, 0})
	run("向右擦除", long, nil, nil, "wipe_right", 0, shot{.2, 10, 0, 255, 0}, shot{.8, 10, 0, 0, 255})
	run("缩放", long, nil, nil, "zoom", 0, shot{.5, 4, 0, 255, 0}, shot{.5, 15, 0, 127, 127})
	run("故障", long, nil, nil, "glitch", 0, shot{.5, 5, 0, 191, 64}, shot{.5, 15, 0, 64, 191})
	run("闪黑", long, nil, nil, "fade_black", 0, mix(2, 0), mix(10, 0), mix(17, 0))
	run("闪白", long, nil, nil, "flash", 0, mix(2, 255), mix(10, 255), mix(17, 255))
	run("倒放", back, map[string]any{"inUs": Second}, map[string]any{"reversed": true}, "dissolve", 0, half...)
	run("曲线变速", long, map[string]any{"durationUs": Second}, map[string]any{"ramp": map[string]any{"startSpeed": 1, "endSpeed": 1}}, "dissolve", 0, half...)
	run("画面消失的上一段", long, nil, map[string]any{"transform": map[string]any{"opacity": 0, "scale": 1}}, "dissolve", 0, shot{.5, 10, 0, 0, 127})

	// 切成很多小段渲染，结果一样
	old := maxClipsPerSegment
	maxClipsPerSegment = 1
	defer func() { maxClipsPerSegment = old }()
	q, _ := run("分段渲染", short, nil, nil, "dissolve", 0, shot{.5, 1, 242, 0, 13}, shot{.5, 10, 127, 0, 127}, shot{.5, 25, 0, 0, 255})

	// Agent 看到的单帧和成片一致
	b, _, err := e.renderStill(ctx, q, Second+Second/3)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-f", "image2pipe", "-c:v", "png", "-i", "-", "-vf", "scale=1:1:flags=area", "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	cmd.Stdin = bytes.NewReader(b)
	if px, err := cmd.Output(); err != nil || len(px) != 3 || math.Abs(float64(px[0])-127) > 26 || math.Abs(float64(px[2])-127) > 26 {
		t.Fatal("单帧", px, err)
	}
}
