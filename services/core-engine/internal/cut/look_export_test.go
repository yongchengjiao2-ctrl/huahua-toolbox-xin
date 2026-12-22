package cut

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// 需要 ffmpeg：裁剪、上下翻转、混合模式、背景填充、入场动画、暗角、降噪 / 人声增强 / 变声 在导出里生效。
func TestExportLookParams(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	tall := filepath.Join(dir, "tall.png") // 竖图：左右留空
	synth(t, e, tall, "-f", "lavfi", "-i", "color=c=0x0000FF:s=200x400", "-frames:v", "1")
	halves := filepath.Join(dir, "halves.png") // 左红右绿
	synth(t, e, halves, "-f", "lavfi", "-i", "color=c=red:s=200x400[a];color=c=0x00FF00:s=200x400[b];[a][b]hstack", "-frames:v", "1")
	updown := filepath.Join(dir, "updown.png") // 上红下绿
	synth(t, e, updown, "-f", "lavfi", "-i", "color=c=red:s=400x200[a];color=c=0x00FF00:s=400x200[b];[a][b]vstack", "-frames:v", "1")
	lilac := filepath.Join(dir, "lilac.png")
	synth(t, e, lilac, "-f", "lavfi", "-i", "color=c=0x8080FF:s=400x400", "-frames:v", "1")
	tone := filepath.Join(dir, "tone.wav")
	synth(t, e, tone, "-f", "lavfi", "-i", "sine=frequency=440:duration=12:sample_rate=48000")

	p, _ := e.CreateProject("画面参数", "16:9")
	p, added, fails, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{tall, halves, updown, lilac, tone})
	if err != nil || len(added) != 5 {
		t.Fatalf("导入失败: %v %v", err, fails)
	}
	mid := map[string]string{}
	for _, m := range added {
		mid[m.Name[:2]] = m.ID
	}
	j := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	top := do(Op{Type: "add_track", Args: j(map[string]any{"kind": "video", "name": "上"})})[0].TrackID
	low := do(Op{Type: "add_track", Args: j(map[string]any{"kind": "video", "name": "下"})})[0].TrackID
	var audioID string
	for _, tr := range p.Tracks {
		if tr.Kind == TrackAudio {
			audioID = tr.ID
		}
	}
	clip := func(m, track string, start, dur int64, patch map[string]any) string {
		t.Helper()
		id := do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid[m], "trackId": track, "startUs": start, "durationUs": dur})})[0].ClipIDs[0]
		if patch != nil {
			do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": id, "patch": patch})})
		}
		return id
	}
	solid := func(color, track string, start, dur int64, patch map[string]any) string {
		t.Helper()
		id := do(Op{Type: "add_solid", Args: j(map[string]any{"color": color, "trackId": track, "startUs": start, "durationUs": dur})})[0].ClipIDs[0]
		if patch != nil {
			do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": id, "patch": patch})})
		}
		return id
	}
	clip("ta", low, 0, 2*Second, map[string]any{"background": map[string]any{"kind": "blur"}})
	clip("ta", low, 2*Second, 2*Second, map[string]any{"background": map[string]any{"kind": "color", "color": "#00FF00"}})
	clip("ha", low, 4*Second, 2*Second, map[string]any{"crop": map[string]any{"r": 0.5}})
	solid("#808080", low, 6*Second, 2*Second, nil)
	clip("li", top, 6*Second, 2*Second, map[string]any{"blend": "multiply"})
	clip("up", low, 8*Second, Second, map[string]any{"transform": map[string]any{"x": 0, "y": 0, "scale": 1, "rotation": 0, "opacity": 1, "flipY": true}})
	fadeID := solid("#FFFFFF", low, 9*Second, 2*Second, map[string]any{"anim": map[string]any{"in": "fade_in", "inUs": Second}})
	solid("#FFFFFF", low, 11*Second, Second, map[string]any{"grade": map[string]any{"intensity": 1, "vignette": 1, "sharpen": 0.5}})
	clip("to", audioID, 0, 12*Second, map[string]any{"denoise": true, "enhance": true, "voice": "robot"})

	p, _ = e.GetProject(p.ID)
	_, _, fade := p.FindClip(fadeID)
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Resolution: "480", Quality: "high", FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatalf("导出失败: %s / %v", jb.Error, jb.Warnings)
	}
	const W, H = 854, 480
	raw, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", jb.Output, "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	px := func(sec float64, x, y int) (int, int, int) {
		f := int(math.Round(sec * 30))
		o := (f*W*H + y*W + x) * 3
		return int(raw[o]), int(raw[o+1]), int(raw[o+2])
	}
	near := func(what string, got [3]int, want [3]int, tol int) {
		t.Helper()
		for i := range got {
			if d := got[i] - want[i]; d > tol || d < -tol {
				t.Fatalf("%s：像素 %v，期望约 %v", what, got, want)
			}
		}
	}
	rgb := func(sec float64, x, y int) [3]int { r, g, b := px(sec, x, y); return [3]int{r, g, b} }

	// 背景：模糊（蓝色铺满左右空白）与纯色
	if c := rgb(1, 30, 240); c[2] < 120 || c[0] > 60 {
		t.Fatalf("模糊背景没有铺满：%v", c)
	}
	near("纯色背景", rgb(3, 30, 240), [3]int{0, 255, 0}, 20)
	near("画面本身", rgb(3, W/2, 240), [3]int{0, 0, 255}, 20)
	// 裁剪：只剩左半红色，宽 = 200/400×480 = 240
	n := 0
	for x := 0; x < W; x++ {
		r, g, _ := px(5, x, 240)
		if g > 150 {
			t.Fatalf("裁剪后还有绿色（x=%d）", x)
		}
		if r > 150 {
			n++
		}
	}
	if n < 234 || n > 246 {
		t.Fatalf("裁剪后宽 %d，期望 240", n)
	}
	// 正片叠底：0x8080FF × 0x808080 ≈ (64,64,128)
	near("正片叠底", rgb(7, W/2, 240), [3]int{64, 64, 128}, 10)
	// 上下翻转：上面变绿
	if r, g, _ := px(8.5, W/2, 60); g < 150 || r > 100 {
		t.Fatalf("上下翻转无效：(%d,%d)", r, g)
	}
	// 渐显：亮度跟着派生关键帧走
	for _, sec := range []float64{9.3, 9.6} {
		local := int64(math.Round(sec*30))*Second/30 - fade.StartUs
		want := AnimValue(withAnim(fade), "opacity", local) * 255
		if r, _, _ := px(sec, 30, 30); math.Abs(float64(r)-want) > 16 {
			t.Fatalf("%.1fs 渐显亮度 %d，期望约 %.0f", sec, r, want)
		}
	}
	// 暗角：四角明显比中心暗
	if c, m := rgb(11.5, 4, 4), rgb(11.5, W/2, H/2); c[0] > m[0]-60 {
		t.Fatalf("暗角无效：角 %v 中心 %v", c, m)
	}
	// 声音：处理后仍有声音，时长正确
	pcm, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", jb.Output, "-ac", "1", "-ar", "8000", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var s float64
	for i := 8000; i < 16000; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
		s += v * v
	}
	if rms := math.Sqrt(s / 8000); rms < 0.005 {
		t.Fatalf("变声后没有声音：rms %.4f", rms)
	}
	if d := float64(len(pcm)/2) / 8000; math.Abs(d-12) > 0.15 {
		t.Fatalf("声音时长 %.2f", d)
	}
}
