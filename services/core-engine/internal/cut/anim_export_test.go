package cut

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 需要 ffmpeg：曲线变速（含倒放、被分段切开）逐帧核对素材时间；位置 / 缩放 / 旋转 / 不透明度 / 音量关键帧核对画面和声音。
func TestExportKeyframesAndSpeedRamp(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	old := maxClipsPerSegment
	maxClipsPerSegment = 1 // 每个边界都分段，覆盖片段从中间开始的情况
	defer func() { maxClipsPerSegment = old }()

	dir := t.TempDir()
	// 素材：黑底上一根白条，白条左边缘 x = 素材帧号（30fps），从画面上就能读出播放的是素材哪一刻
	bar := filepath.Join(dir, "bar.mp4")
	synth(t, e, bar, "-filter_complex", "color=c=black:s=400x64:r=30:d=12[b];color=c=white:s=4x64:r=30:d=12[w];[b][w]overlay=x='t*30':y=0:eval=frame:format=yuv444",
		"-c:v", "libx264", "-preset", "ultrafast", "-qp", "0", "-pix_fmt", "yuv444p")
	sq := filepath.Join(dir, "sq.png")
	synth(t, e, sq, "-f", "lavfi", "-i", "color=c=red:s=100x100", "-frames:v", "1")
	tone := filepath.Join(dir, "tone.wav")
	synth(t, e, tone, "-f", "lavfi", "-i", "sine=frequency=440:duration=12:sample_rate=48000")

	p, _ := e.CreateProject("关键帧", "16:9")
	_ = e.SetActive(p.ID)
	p, added, fails, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{bar, sq, tone})
	if err != nil || len(added) != 3 {
		t.Fatalf("导入失败: %v %v", err, fails)
	}
	mid := map[string]string{}
	for _, m := range added {
		mid[m.Name[:2]] = m.ID
	}
	ui := Actor{Kind: "ui"}
	j := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, ui, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	var mainID, audioID string
	for _, tr := range p.Tracks {
		if tr.Main {
			mainID = tr.ID
		}
		if tr.Kind == TrackAudio {
			audioID = tr.ID
		}
	}
	// 主轨：A 子弹时间（素材 1–7s），B 倒放 + 闪进（素材 5–8s）
	r := do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["ba"], "trackId": mainID, "inUs": 1 * Second, "durationUs": 6 * Second})},
		Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["ba"], "trackId": mainID, "inUs": 5 * Second, "durationUs": 3 * Second})})
	aID, bID := r[0].ClipIDs[0], r[1].ClipIDs[0]
	do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": aID, "patch": map[string]any{"ramp": map[string]any{"preset": "bullet"}}})},
		Op{Type: "set_clip", Args: j(map[string]any{"clipId": bID, "patch": map[string]any{"reversed": true, "ramp": map[string]any{"preset": "flash_in"}}})})
	// 画中画：红方块 0.5–2.5s，位置线性、缩放缓入缓出、旋转在 1s 处跳到 45°
	r = do(Op{Type: "add_track", Args: j(map[string]any{"kind": "video", "name": "画中画"})})
	pipID := r[0].TrackID
	r = do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["sq"], "trackId": pipID, "startUs": Second / 2, "durationUs": 2 * Second})})
	sqID := r[0].ClipIDs[0]
	do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": sqID, "patch": map[string]any{"keyframes": []Keyframe{
		{AtUs: 0, Property: "x", Value: -0.5}, {AtUs: 2 * Second, Property: "x", Value: 0.5},
		{AtUs: 0, Property: "y", Value: 0.2}, {AtUs: 2 * Second, Property: "y", Value: -0.2},
		{AtUs: 0, Property: "scale", Value: 0.5, Ease: "inout"}, {AtUs: 2 * Second, Property: "scale", Value: 0.25},
		{AtUs: 0, Property: "rotation", Value: 0, Ease: "hold"}, {AtUs: Second, Property: "rotation", Value: 45},
	}}})})
	// 白色色块 3–4s，不透明度 0 → 1
	r = do(Op{Type: "add_track", Args: j(map[string]any{"kind": "video", "name": "色块"})})
	r = do(Op{Type: "add_solid", Args: j(map[string]any{"color": "#FFFFFF", "trackId": r[0].TrackID, "startUs": 3 * Second, "durationUs": Second})})
	solidID := r[0].ClipIDs[0]
	do(Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": solidID, "property": "opacity", "atUs": 0, "value": 0})},
		Op{Type: "add_keyframe", Args: j(map[string]any{"clipId": solidID, "property": "opacity", "atUs": Second, "value": 1})})
	// 音频：0–4s，蒙太奇曲线 + 音量 0 → 1
	r = do(Op{Type: "add_clip", Args: j(map[string]any{"mediaId": mid["to"], "trackId": audioID, "startUs": 0, "durationUs": 4 * Second})})
	auID := r[0].ClipIDs[0]
	do(Op{Type: "set_clip", Args: j(map[string]any{"clipId": auID, "patch": map[string]any{"ramp": map[string]any{"preset": "montage"},
		"keyframes": []Keyframe{{AtUs: 0, Property: "volume", Value: 0}, {AtUs: 2 * Second, Property: "volume", Value: 1}}}})})

	p, _ = e.GetProject(p.ID)
	_, _, a := p.FindClip(aID)
	_, _, b := p.FindClip(bID)
	_, _, sqc := p.FindClip(sqID)
	_, _, au := p.FindClip(auID)
	total := p.DurationUs()

	out := t.TempDir()
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: out, Resolution: "480", Quality: "high", FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatalf("导出失败: %s / %v", jb.Error, jb.Warnings)
	}
	if keep := os.Getenv("HUAHUA_EXPORT_KEEP"); keep != "" {
		data, _ := os.ReadFile(jb.Output)
		_ = os.WriteFile(keep, data, 0o644)
	}
	const W, H = 854, 480
	raw, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", jb.Output, "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	nf := len(raw) / (W * H * 3)
	if want := int(math.Ceil(float64(total) * 30 / 1e6)); nf < want-1 || nf > want+1 {
		t.Fatalf("帧数 %d，期望 %d", nf, want)
	}
	px := func(f, x, y int) (int, int, int) {
		o := (f*W*H + y*W + x) * 3
		return int(raw[o]), int(raw[o+1]), int(raw[o+2])
	}
	sf := float64(W) / 400 // 素材 400 宽 → 画布 854 宽

	// 1. 曲线变速：每帧读白条位置，与 srcAt 比较
	checked := 0
	for f := 0; f < nf; f++ {
		tl := int64(math.Round(float64(f) * 1e6 / 30))
		var c *Clip
		switch {
		case tl >= a.StartUs && tl < a.EndUs()-Second/30:
			c = a
		case tl >= b.StartUs+Second/30 && tl < b.EndUs()-Second/30:
			c = b
		default:
			continue
		}
		if tl >= 3*Second && tl < 4*Second { // 色块盖住
			continue
		}
		if tl >= sqc.StartUs && tl < sqc.EndUs() { // 红方块可能盖住白条
			continue
		}
		y := H/2 - 60
		xs := -1
		for x := 0; x < W; x++ {
			r0, g0, b0 := px(f, x, y)
			if r0 > 160 && g0 > 160 && b0 > 160 {
				xs = x
				break
			}
		}
		if xs < 0 {
			t.Fatalf("第 %d 帧找不到白条", f)
		}
		gotSrc := (float64(xs)/sf + 0.5) / 30 // 白条左缘 → 素材秒（取像素中点）
		local := float64(tl - c.StartUs)
		want := srcAt(c, local) / 1e6
		if c.Reversed {
			want -= 1.0 / 30 // 倒放文件第 0 帧是区间末端的前一帧（帧量化），差一帧内
		}
		tol := (0.6*speedAt(c, local) + 1.6) / 30
		if math.Abs(gotSrc-want) > tol {
			t.Fatalf("第 %d 帧（时间线 %.3fs，片段 %s）素材时间 %.3f，期望 %.3f（容差 %.3f）", f, float64(tl)/1e6, c.ID, gotSrc, want, tol)
		}
		checked++
	}
	if checked < 150 {
		t.Fatalf("只核对了 %d 帧", checked)
	}

	// 2. 红方块：中心与尺寸（避开关键帧跳变附近）
	for _, sec := range []float64{0.7, 1.2, 1.9, 2.3} {
		f := int(math.Round(sec * 30))
		local := int64(math.Round(float64(f)*1e6/30)) - sqc.StartUs
		minX, minY, maxX, maxY, n := W, H, -1, -1, 0
		var sx, sy float64
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				r0, g0, b0 := px(f, x, y)
				if r0 > 150 && g0 < 90 && b0 < 90 {
					minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
					sx += float64(x)
					sy += float64(y)
					n++
				}
			}
		}
		if n == 0 {
			t.Fatalf("%.1fs 没有红方块", sec)
		}
		cx, cy := sx/float64(n), sy/float64(n)
		wantX := float64(W)/2 + AnimValue(sqc, "x", local)*float64(W)/2
		wantY := float64(H)/2 - AnimValue(sqc, "y", local)*float64(H)/2
		side := 480 * AnimValue(sqc, "scale", local) // 100px 方块适配到 480 高
		box := side
		if AnimValue(sqc, "rotation", local) > 1 {
			box = side * math.Sqrt2
		}
		if math.Abs(cx-wantX) > 3 || math.Abs(cy-wantY) > 3 {
			t.Fatalf("%.1fs 方块中心 (%.1f,%.1f)，期望 (%.1f,%.1f)", sec, cx, cy, wantX, wantY)
		}
		if bw := float64(maxX - minX + 1); math.Abs(bw-box) > 4 {
			t.Fatalf("%.1fs 方块外框宽 %.1f，期望 %.1f", sec, bw, box)
		}
		if bh := float64(maxY - minY + 1); math.Abs(bh-box) > 4 {
			t.Fatalf("%.1fs 方块外框高 %.1f，期望 %.1f", sec, bh, box)
		}
	}

	// 3. 白色色块不透明度：左上角（原本黑色）亮度 ≈ 不透明度 × 255
	for _, sec := range []float64{3.2, 3.5, 3.8} {
		f := int(math.Round(sec * 30))
		r0, _, _ := px(f, 20, 20)
		want := (sec - 3) * 255
		if math.Abs(float64(r0)-want) > 14 {
			t.Fatalf("%.1fs 色块亮度 %d，期望约 %.0f", sec, r0, want)
		}
	}

	// 4. 声音：长度与时间线一致；音量关键帧使前段明显更轻
	pcm, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", jb.Output, "-ac", "1", "-ar", "8000", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	rms := func(a, b float64) float64 {
		var s float64
		i0, i1 := int(a*8000), int(b*8000)
		for i := i0; i < i1; i++ {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
			s += v * v
		}
		return math.Sqrt(s / float64(i1-i0))
	}
	if d := float64(len(pcm)/2) / 8000; math.Abs(d-float64(total)/1e6) > 0.12 {
		t.Fatalf("声音时长 %.3f，期望 %.3f", d, float64(total)/1e6)
	}
	vol := func(sec float64) float64 { return AnimValue(au, "volume", int64(sec*1e6)) }
	const amp = 0.125 / math.Sqrt2 // sine 源幅度 1/8 → rms 1/8/√2；单声道放到左右两边都是原来的大小，和预览、剪映一致
	for _, sec := range []float64{0.4, 1.15, 2.0, 3.0} {
		got, want := rms(sec-0.08, sec+0.08), amp*vol(sec)
		if math.Abs(got-want) > 0.15*want+0.004 {
			t.Fatalf("%.2fs 音量 rms %.4f，期望 %.4f（音量 %.2f）", sec, got, want, vol(sec))
		}
	}
	if after := rms(float64(au.EndUs())/1e6+0.2, float64(total)/1e6-0.05); au.EndUs() < total-Second/2 && after > 0.01 {
		t.Fatalf("音频片段结束后仍有声音：%.3f", after)
	}
	fmt.Fprintf(os.Stderr, "ramp ok: %d 帧核对；A %.2fs B %.2fs\n", checked, float64(a.DurationUs)/1e6, float64(b.DurationUs)/1e6)
}
