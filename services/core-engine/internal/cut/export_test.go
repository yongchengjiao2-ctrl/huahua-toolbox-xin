package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGradeFiltersAndEscaping(t *testing.T) {
	if got := gradeFilters(nil, ""); len(got) != 0 {
		t.Fatalf("空调色应无滤镜: %v", got)
	}
	fs := gradeFilters(&Grade{Look: "mono", Intensity: 1, Exposure: 0.2}, "")
	if len(fs) != 2 || !strings.HasPrefix(fs[0], "colorchannelmixer=") || !strings.HasPrefix(fs[1], "lutrgb=") {
		t.Fatalf("黑白+曝光: %v", fs)
	}
	if !strings.Contains(fs[1], `\,`) {
		t.Fatalf("表达式逗号需转义: %s", fs[1])
	}
	if got := fq(`C:\a b\x'y,[z].mp4`); got != `\'C:\\a b\\x\'\\\'\'y\,\[z\].mp4\'` {
		t.Fatalf("路径转义: %s", got)
	}
	p := NewProject("x", "9:16")
	if w, h := outputDims(p, "720"); w != 720 || h != 1280 {
		t.Fatalf("竖屏 720: %dx%d", w, h)
	}
	p2 := NewProject("x", "16:9")
	if w, h := outputDims(p2, "720"); w != 1280 || h != 720 {
		t.Fatalf("横屏 720: %dx%d", w, h)
	}
}

func TestPlanSegmentsRespectsTransitions(t *testing.T) {
	var layers []*layer
	// 30 个 1 秒片段首尾相接，每个都有 0.5 秒入场转场
	for i := 0; i < 30; i++ {
		s := int64(i) * Second
		layers = append(layers, &layer{startUs: s, endUs: s + Second, transIn: &Transition{Kind: "dissolve", DurationUs: Second / 2}})
	}
	segs := planSegments(layers, 30*30, 30)
	if len(segs) < 3 {
		t.Fatalf("应切成多段: %v", segs)
	}
	var prev int64
	for _, s := range segs {
		if s.a != prev || s.b <= s.a {
			t.Fatalf("段不连续: %v", segs)
		}
		if s.a%30 != 0 { // 只能切在片段边界（转场窗口外）
			t.Fatalf("段边界落在转场里: %v", segs)
		}
		prev = s.b
	}
	if prev != 900 {
		t.Fatalf("没有覆盖整条时间线: %v", segs)
	}
}

func synth(t *testing.T, e *Engine, path string, args ...string) {
	t.Helper()
	a := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
	a = append(a, path)
	if out, err := exec.Command(e.FFmpeg.FFmpegPath, a...).CombinedOutput(); err != nil {
		t.Skipf("cannot synth %s: %v %s", path, err, out)
	}
}

type probeOut struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		NbFrames  string `json:"nb_frames"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func ffprobe(t *testing.T, e *Engine, path string) probeOut {
	t.Helper()
	b, err := exec.Command(e.FFmpeg.FFprobePath, "-v", "error", "-print_format", "json", "-show_streams", "-show_format", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var p probeOut
	_ = json.Unmarshal(b, &p)
	return p
}

func waitExport(t *testing.T, e *Engine, id string) *ExportJob {
	t.Helper()
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		j, err := e.Export.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.finished() {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("导出超时")
	return nil
}

// 需要 ffmpeg：覆盖变速、倒放、定格、图片、色块、调色、特效、转场、音频淡入淡出、文字画面上传。
func TestExportFullTimeline(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	v1 := filepath.Join(dir, "a 视频,1.mp4")
	synth(t, e, v1, "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30:duration=6", "-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest")
	v2 := filepath.Join(dir, "b'竖.mp4")
	synth(t, e, v2, "-f", "lavfi", "-i", "testsrc=size=360x640:rate=25:duration=5", "-c:v", "libx264", "-preset", "ultrafast")
	img := filepath.Join(dir, "c.png")
	synth(t, e, img, "-f", "lavfi", "-i", "color=c=red:s=400x400", "-frames:v", "1")
	mus := filepath.Join(dir, "d.wav")
	synth(t, e, mus, "-f", "lavfi", "-i", "sine=frequency=220:duration=10")

	p, _ := e.CreateProject("导出测试", "9:16")
	_ = e.SetActive(p.ID)
	p, added, fails, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{v1, v2, img, mus})
	if err != nil || len(added) != 4 {
		t.Fatalf("导入失败: %v %v", err, fails)
	}
	id := map[string]string{}
	for _, m := range added {
		id[m.Name[:1]] = m.ID
	}
	ui := Actor{Kind: "ui"}
	must := func(ops ...Op) []*OpResult {
		_, res, err := e.Do(p.ID, ui, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	// 主轨：a(0-3s, 第一段带入场转场) | b(倒放 2s) | a(2 倍速) | 图片 1.5s
	r := must(op("add_clip", map[string]any{"mediaId": id["a"], "inUs": 0, "durationUs": 3 * Second}))
	c1 := r[0].ClipIDs[0]
	r = must(op("add_clip", map[string]any{"mediaId": id["b"], "inUs": Second, "durationUs": 2 * Second}))
	c2 := r[0].ClipIDs[0]
	r = must(op("add_clip", map[string]any{"mediaId": id["a"], "inUs": 0, "durationUs": 2 * Second}))
	c3 := r[0].ClipIDs[0]
	r = must(op("add_clip", map[string]any{"mediaId": id["c"], "durationUs": 1500000}))
	c4 := r[0].ClipIDs[0]
	must(
		op("set_clip", map[string]any{"clipId": c1, "patch": map[string]any{"transitionIn": map[string]any{"kind": "fade_black", "durationUs": 500000},
			"grade": map[string]any{"look": "film", "intensity": 1, "exposure": 0.1}, "effects": []string{"vignette", "grain"}}}),
		op("set_clip", map[string]any{"clipId": c2, "patch": map[string]any{"reversed": true, "transitionIn": map[string]any{"kind": "dissolve", "durationUs": 400000},
			"effects": []string{"glow", "rgb", "blur"}}}),
		op("set_clip", map[string]any{"clipId": c3, "patch": map[string]any{"speed": 2, "effects": []string{"shake", "pulse"},
			"transitionIn": map[string]any{"kind": "wipe_left", "durationUs": 300000}}}),
		op("set_clip", map[string]any{"clipId": c4, "patch": map[string]any{"transform": map[string]any{"x": 0.2, "y": -0.1, "scale": 0.8, "rotation": 15, "opacity": 0.8}}}),
		op("freeze_frame", map[string]any{"clipId": c1, "atUs": Second, "durationUs": Second}),
	)
	// 画中画色块 + 背景音乐（淡入淡出）+ 文字
	must(op("add_solid", map[string]any{"color": "#22D3EE", "startUs": 500000, "durationUs": Second}))
	pp, _ := e.GetProject(p.ID)
	for _, tr := range pp.Tracks {
		for _, c := range tr.Clips {
			if c.Kind == "solid" {
				must(op("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"transform": map[string]any{"x": 0.5, "y": 0.5, "scale": 1, "rotation": 30, "opacity": 0.6}}}))
			}
		}
	}
	r = must(op("add_clip", map[string]any{"mediaId": id["d"], "asAudio": true, "startUs": 0, "durationUs": 6 * Second}))
	must(op("set_clip", map[string]any{"clipId": r[0].ClipIDs[0], "patch": map[string]any{"volume": 0.5, "fadeInUs": Second, "fadeOutUs": Second}}))
	must(op("add_text", map[string]any{"text": "花花剪辑 ✨", "startUs": 0, "durationUs": 2 * Second}))
	pp, _ = e.GetProject(p.ID)
	total := pp.DurationUs()

	// 模拟界面：收到文字画面请求后画一张图并交回时间表
	ch, unsub := e.Hub.Subscribe()
	defer unsub()
	go func() {
		for b := range ch {
			var ev struct {
				Type string        `json:"type"`
				Data SpriteRequest `json:"data"`
			}
			if json.Unmarshal(b, &ev) != nil || ev.Type != "export.sprites" {
				continue
			}
			req := ev.Data
			im := image.NewNRGBA(image.Rect(0, 0, req.Width, req.Height))
			for y := req.Height / 2; y < req.Height/2+40; y++ {
				for x := 20; x < req.Width-20; x++ {
					im.Set(x, y, color.NRGBA{255, 255, 255, 255})
				}
			}
			var buf bytes.Buffer
			_ = png.Encode(&buf, im)
			for _, g := range req.Groups {
				if err := e.Export.PutSprite(req.JobID, g.Key, "f0.png", buf.Bytes(), 1); err != nil {
					t.Errorf("上传: %v", err)
				}
				if err := e.Export.FinishSprites(req.JobID, g.Key, []SpriteFrame{{File: "f0.png", DurUs: 2 * Second}, {DurUs: req.DurationUs - 2*Second}}); err != nil {
					t.Errorf("时间表: %v", err)
				}
			}
		}
	}()

	out := t.TempDir()
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: out, Resolution: "480", Quality: "low", FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	j := waitExport(t, e, job.ID)
	if j.Status != "done" {
		t.Fatalf("导出失败: %s / %v", j.Error, j.Warnings)
	}
	if len(j.Warnings) != 0 {
		t.Fatalf("不应有警告: %v", j.Warnings)
	}
	if keep := os.Getenv("HUAHUA_EXPORT_KEEP"); keep != "" { // 人工检查画面
		data, _ := os.ReadFile(j.Output)
		_ = os.WriteFile(keep, data, 0o644)
	}
	// 图片片段（8–9.5s，红色）必须出现在画面中
	redAt := filepath.Join(out, "red.png")
	if o, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", "8.7", "-i", j.Output, "-frames:v", "1", "-y", redAt).CombinedOutput(); err != nil {
		t.Fatalf("取帧: %v %s", err, o)
	}
	rb, _ := os.ReadFile(redAt)
	rim, err := png.Decode(bytes.NewReader(rb))
	if err != nil {
		t.Fatal(err)
	}
	if r0, g0, b0, _ := rim.At(240+48, 427+43).RGBA(); r0 < 0x9000 || g0 > 0x5000 || b0 > 0x5000 {
		t.Fatalf("图片片段没有画出来: %x %x %x", r0, g0, b0)
	}
	pr := ffprobe(t, e, j.Output)
	var hasV, hasA bool
	for _, s := range pr.Streams {
		if s.CodecType == "video" {
			hasV = true
			if s.Width != 480 || s.Height != 854 || s.CodecName != "h264" {
				t.Fatalf("画面参数: %+v", s)
			}
			want := int((total*30 + Second - 1) / Second)
			if n, _ := strconv.Atoi(s.NbFrames); n < want-1 || n > want+1 {
				t.Fatalf("帧数 %d, 期望 %d", n, want)
			}
		}
		if s.CodecType == "audio" {
			hasA = true
		}
	}
	d, _ := strconv.ParseFloat(pr.Format.Duration, 64)
	if !hasV || !hasA || d < float64(total)/1e6-0.1 || d > float64(total)/1e6+0.15 {
		t.Fatalf("输出: v=%v a=%v dur=%.3f 期望 %.3f", hasV, hasA, d, float64(total)/1e6)
	}
	// 文字区域应为白色（第 1 秒）
	frame := filepath.Join(out, "f.png")
	if o, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", "1", "-i", j.Output, "-frames:v", "1", "-y", frame).CombinedOutput(); err != nil {
		t.Fatalf("取帧: %v %s", err, o)
	}
	fb, _ := os.ReadFile(frame)
	fim, err := png.Decode(bytes.NewReader(fb))
	if err != nil {
		t.Fatal(err)
	}
	rr, gg, bb, _ := fim.At(240, 854/2+10).RGBA()
	if rr < 0xE000 || gg < 0xE000 || bb < 0xE000 {
		t.Fatalf("文字画面没有叠加上: %x %x %x", rr, gg, bb)
	}
	if _, err := os.Stat(filepath.Join(e.Export.jobDir(j.ID), "work")); err == nil {
		t.Fatal("临时目录没有清理")
	}

	// 只导声音
	job2, err := e.Export.Enqueue(p.ID, "mcp", ExportOptions{Dir: out, Format: "wav", Name: "声音"})
	if err != nil {
		t.Fatal(err)
	}
	j2 := waitExport(t, e, job2.ID)
	if j2.Status != "done" || !strings.HasSuffix(j2.Output, "声音.wav") {
		t.Fatalf("导出声音: %+v", j2)
	}
	pr2 := ffprobe(t, e, j2.Output)
	d2, _ := strconv.ParseFloat(pr2.Format.Duration, 64)
	if d2 < float64(total)/1e6-0.05 {
		t.Fatalf("声音时长 %.3f", d2)
	}

	// 同名再导出不覆盖
	job3, _ := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: out, Format: "wav", Name: "声音"})
	if !strings.HasSuffix(job3.Output, "声音 (2).wav") {
		t.Fatalf("同名应自动编号: %s", job3.Output)
	}
	_ = e.Export.Cancel(job3.ID)
	j3 := waitExport(t, e, job3.ID)
	if j3.Status != "canceled" && j3.Status != "done" {
		t.Fatalf("取消: %+v", j3)
	}

	// 给 Skill 用：提取时间线声音
	wav, dur, err := e.ExtractAudio(context.Background(), p.ID, "", 0, 2*Second, 16000)
	if err != nil || dur != 2*Second {
		t.Fatalf("提取声音: %v %d", err, dur)
	}
	pr3 := ffprobe(t, e, wav)
	if d3, _ := strconv.ParseFloat(pr3.Format.Duration, 64); d3 < 1.95 || d3 > 2.05 {
		t.Fatalf("提取时长 %.3f", d3)
	}
}

// 没有界面时导出仍然成功，只是跳过文字并提示。
func TestExportWithoutUIWarns(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p, _ := e.CreateProject("无界面", "16:9")
	_, _, err := e.Do(p.ID, Actor{Kind: "mcp"}, "", []Op{
		op("add_solid", map[string]any{"color": "#FF5FA2", "durationUs": Second}),
		op("add_text", map[string]any{"text": "hi", "durationUs": Second}),
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := e.Export.Enqueue(p.ID, "mcp", ExportOptions{Dir: t.TempDir(), Resolution: "480", Quality: "low"})
	if err != nil {
		t.Fatal(err)
	}
	j := waitExport(t, e, job.ID)
	if j.Status != "done" || len(j.Warnings) == 0 {
		t.Fatalf("应成功并提示: %+v", j)
	}
	if j.Width != 854 || j.Height != 480 {
		t.Fatalf("尺寸: %dx%d", j.Width, j.Height)
	}
}
