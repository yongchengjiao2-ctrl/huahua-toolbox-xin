package cut

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type toneCase struct {
	Grade   *Grade `json:"grade"`
	Samples []struct {
		In  [3]float64 `json:"in"`
		Out [3]float64 `json:"out"`
	} `json:"samples"`
}

func toneCases(t *testing.T) []toneCase {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "tone_vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Cases []toneCase }
	if err := json.Unmarshal(b, &v); err != nil || len(v.Cases) == 0 {
		t.Fatal(err)
	}
	return v.Cases
}

// 向量由参考源码的公式原文求值得出，不是用这里的实现生成的。
func TestToneMatchesReference(t *testing.T) {
	for _, c := range toneCases(t) {
		curve, ok := toneOf(c.Grade)
		if !ok {
			t.Fatal("没有识别到三段调色")
		}
		for _, s := range c.Samples {
			got := curve.apply(s.In)
			for i := range got {
				if math.Abs(got[i]-s.Out[i]) > 1e-9 {
					g, _ := json.Marshal(c.Grade)
					t.Fatalf("%s %v → %v，应为 %v", g, s.In, got, s.Out)
				}
			}
		}
	}
}

// 没用过三段调色的旧草稿：滤镜串与改动前逐字相同，存盘内容也不变。
func TestToneLeavesOldGradesAlone(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "grade_legacy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Grade   json.RawMessage
		Filters []string
	}
	if err := json.Unmarshal(b, &rows); err != nil || len(rows) < 14 {
		t.Fatal(err, len(rows))
	}
	for _, r := range rows {
		var g Grade
		if err := json.Unmarshal(r.Grade, &g); err != nil {
			t.Fatal(err)
		}
		if got := gradeFilters(&g, t.TempDir()); len(got)+len(r.Filters) > 0 && !reflect.DeepEqual(got, r.Filters) {
			t.Fatalf("%s\n现在 %v\n原来 %v", r.Grade, got, r.Filters)
		}
		normalizeTone(&g)
		var before, after any
		now, _ := json.Marshal(&g)
		_, _ = json.Unmarshal(r.Grade, &before), json.Unmarshal(now, &after)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("存盘内容变了 %s → %s", r.Grade, now)
		}
	}
}

func TestToneClipPatch(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5)
	p, res, _ := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	id := res[0].ClipIDs[0]
	set := func(grade map[string]any) *Grade {
		t.Helper()
		var err error
		if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"grade": grade}})}); err != nil {
			t.Fatal(err)
		}
		_, _, c := p.FindClip(id)
		return c.Grade
	}
	g := set(map[string]any{"exposure": .2, "shadowWheel": map[string]any{"x": 3, "y": 4}, "midtones": -5})
	if math.Abs(g.ShadowWheel.X-.6) > 1e-9 || math.Abs(g.ShadowWheel.Y-.8) > 1e-9 || g.Midtones != -1 {
		t.Fatalf("应收进圆内和范围内 %+v %+v", g, g.ShadowWheel)
	}
	if g = set(map[string]any{"highlights": .5}); g.ShadowWheel == nil || g.Exposure != .2 || g.Midtones != -1 {
		t.Fatal("只改传入的项")
	}
	if g = set(map[string]any{"shadowWheel": nil, "midtones": 0, "highlights": 0}); g.ShadowWheel != nil || g.Exposure != .2 {
		t.Fatal("复位")
	}
	if _, ok := toneOf(g); ok {
		t.Fatal("复位后不应再有三段调色")
	}
	if g = set(map[string]any{"highlightWheel": map[string]any{"x": 0, "y": 0}}); g.HighlightWheel != nil {
		t.Fatal("归零的轮不留在草稿里")
	}
}

// 真实 ffmpeg：导出用的滤镜逐像素等于公式，透明度不变；和曝光、对比叠加时顺序正确。
func TestToneFilterPixels(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || !e.caps(t.Context(), false).Filters["lut3d"] {
		t.Skip("需要带 lut3d 的 ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < 64*64; i++ { // 4096 种颜色，含灰阶和半透明
		img.SetNRGBA(i%64, i/64, color.NRGBA{uint8(i % 16 * 17), uint8(i / 16 % 16 * 17), uint8(i / 256 * 17), uint8(255 - i%3*60)})
	}
	f, _ := os.Create(src)
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	run := func(g *Grade) []byte {
		t.Helper()
		fs := strings.Join(append([]string{"format=rgba"}, gradeFilters(g, dir)...), ",")
		script := filepath.Join(dir, "g")
		if err := os.WriteFile(script, []byte("[0:v]"+fs+"[o]"), 0o644); err != nil {
			t.Fatal(err)
		}
		args := append([]string{"-v", "error", "-i", src}, scriptArgs(e.caps(t.Context(), false), script)...)
		out, err := exec.Command(e.FFmpeg.FFmpegPath, append(args, "-map", "[o]", "-f", "rawvideo", "-pix_fmt", "rgba", "-")...).Output()
		if err != nil || len(out) != 64*64*4 {
			t.Fatal(err, len(out), fs)
		}
		return out
	}
	level := func(v float64) float64 { return math.Round(math.Min(1, math.Max(0, v)) * 255) }
	worst := 0.0
	for _, c := range toneCases(t) {
		curve, _ := toneOf(c.Grade)
		out := run(c.Grade)
		for i := 0; i < 64*64; i++ {
			in := img.Pix[i*4 : i*4+4]
			want := curve.apply([3]float64{float64(in[0]) / 255, float64(in[1]) / 255, float64(in[2]) / 255})
			for ch := range want {
				worst = math.Max(worst, math.Abs(float64(out[i*4+ch])-level(want[ch])))
			}
			if out[i*4+3] != in[3] {
				t.Fatal("透明度变了")
			}
		}
	}
	t.Logf("与公式最大相差 %.0f 级", worst)
	if worst > 1 {
		t.Fatal("导出与公式不一致")
	}
	// 曝光 → 三段 → 对比
	g := &Grade{Exposure: .5, Contrast: .5, Shadows: .5, HighlightWheel: &WheelPoint{X: -1}}
	curve, _ := toneOf(g)
	out := run(g)
	for i := 0; i < 64*64; i++ {
		in := img.Pix[i*4 : i*4+4]
		var v [3]float64
		for ch := range v {
			v[ch] = math.Min(1, float64(in[ch])/255*1.3)
		}
		v = curve.apply(v)
		for ch := range v {
			if want := level((math.Min(1, math.Max(0, v[ch]))-.5)*1.3 + .5); math.Abs(float64(out[i*4+ch])-want) > 3 {
				t.Fatalf("叠加顺序不对 %v → %v，应为 %v", in, out[i*4:i*4+3], want)
			}
		}
	}
}

// 同一份草稿：导出的视频、Agent 看的成片画面、公式三者一致；剪映草稿给出提醒。
func TestToneExportAndStillAgree(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || !e.caps(t.Context(), false).Filters["lut3d"] {
		t.Skip("需要带 lut3d 的 ffmpeg")
	}
	const cols, rows = 8, 4
	img := image.NewNRGBA(image.Rect(0, 0, 640, 360))
	patch := func(i int) color.NRGBA {
		return color.NRGBA{uint8(i * 8), uint8(i * 37 % 256), uint8(255 - i*61%256), 255}
	}
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			img.SetNRGBA(x, y, patch(y*rows/360*cols+x*cols/640))
		}
	}
	src := filepath.Join(t.TempDir(), "patches.png")
	f, _ := os.Create(src)
	_ = png.Encode(f, img)
	f.Close()
	p, _ := e.CreateProject("三段", "16:9")
	p, added, _, err := e.ImportPaths(t.Context(), p.ID, Actor{Kind: "ui"}, []string{src})
	if err != nil {
		t.Fatal(err)
	}
	grade := map[string]any{"intensity": 1, "shadows": .6, "midtoneWheel": map[string]any{"x": .5, "y": -.4}, "highlights": -.5}
	var g Grade
	raw, _ := json.Marshal(grade)
	_ = json.Unmarshal(raw, &g)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": added[0].ID, "durationUs": Second})})
	if err != nil {
		t.Fatal(err)
	}
	if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_clip", map[string]any{"clipId": res[0].ClipIDs[0], "patch": map[string]any{"grade": grade}})}); err != nil {
		t.Fatal(err)
	}
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Resolution: "720", Quality: "max", FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	done := waitMix(t, e, job.ID)
	video, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", "0.5", "-i", done.Output, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	pic, _, err := e.renderStill(t.Context(), p, Second/2)
	if err != nil {
		t.Fatal(err)
	}
	still, _, err := image.Decode(strings.NewReader(string(pic)))
	if err != nil {
		t.Fatal(err)
	}
	curve, _ := toneOf(&g)
	sb := still.Bounds()
	for i := 0; i < cols*rows; i++ {
		c := patch(i)
		want := curve.apply([3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255})
		fx, fy := (float64(i%cols)+.5)/cols, (float64(i/cols)+.5)/rows
		at := (int(fy*720)*1280 + int(fx*1280)) * 3
		r, gr, b, _ := still.At(int(fx*float64(sb.Dx())), int(fy*float64(sb.Dy()))).RGBA()
		shot := [3]int{int(r >> 8), int(gr >> 8), int(b >> 8)}
		for ch := range want {
			w := int(math.Round(math.Min(1, math.Max(0, want[ch])) * 255))
			if d := shot[ch] - w; d < -2 || d > 2 {
				t.Fatalf("成片画面 %d：%v，应为 %v", i, shot, want)
			}
			if d := int(video[at+ch]) - w; d < -6 || d > 6 { // 视频多一次 YUV 4:2:0 转换
				t.Fatalf("导出 %d：%v，应为 %v", i, video[at:at+3], want)
			}
		}
	}
	draft, err := e.WriteJianyingDraft(t.Context(), p, filepath.Join(t.TempDir(), "draft"), t.TempDir(), false, "", func(string, float64) {})
	if err != nil || !strings.Contains(strings.Join(draft.Warnings, "\n"), "中间调") {
		t.Fatal("剪映导出没有提醒", err, draft)
	}
}
