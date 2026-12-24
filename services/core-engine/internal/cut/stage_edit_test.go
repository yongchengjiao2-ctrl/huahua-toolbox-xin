package cut

import (
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// 批量改样式：每条只写改动的那一项，别的样式、位置和内容都不动；一次提交一步撤销。
func TestSetClipStyleMergesPerField(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("批量样式", "16:9")
	arg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	do := func(ops ...Op) *Project {
		t.Helper()
		p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	var ops []Op
	for i := range 3 {
		ops = append(ops, Op{Type: "add_text", Args: arg(map[string]any{"text": string(rune('甲' + i)), "startUs": int64(i) * Second, "durationUs": Second,
			"style": map[string]any{"size": 0.04 + float64(i)/100, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": 0.1}})})
	}
	texts := func(p *Project) (out []*Clip) {
		for _, tr := range p.Tracks {
			if tr.Kind == TrackText {
				out = append(out, tr.Clips...)
			}
		}
		return
	}
	before := texts(do(ops...))
	ops = nil
	for _, c := range before {
		ops = append(ops, Op{Type: "set_clip", Args: arg(map[string]any{"clipId": c.ID, "patch": map[string]any{"style": map[string]any{"color": "#FF0000", "stroke": ""}}})})
	}
	for i, c := range texts(do(ops...)) {
		if c.Style.Color != "#FF0000" || c.Style.Stroke != "" || c.Style.StrokeW != 0.1 || math.Abs(c.Style.Size-0.04-float64(i)/100) > 1e-9 || c.Text != string(rune('甲'+i)) || c.Transform.Y != before[i].Transform.Y {
			t.Fatalf("第 %d 条被改坏：%+v %q", i, c.Style, c.Text)
		}
	}
	back, _, err := e.Undo(p.ID, Actor{Kind: "ui"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range texts(back) {
		if c.Style.Color != "#FFFFFF" {
			t.Fatal("应该一步撤销")
		}
	}
}

// 整体替换关键帧时，新列表里没写的缓动不能沿用旧列表同一位置的。
func TestSetClipKeyframesReplaced(t *testing.T) {
	c := &Clip{ID: "c1", Kind: "image", DurationUs: 4 * Second, Speed: 1, Transform: defaultTransform(),
		Keyframes: []Keyframe{{AtUs: 0, Property: "scale", Value: 1, Ease: "in"}, {AtUs: Second, Property: "volume", Value: 1}}}
	p := &Project{Tracks: []*Track{{ID: "t1", Kind: TrackVideo, Clips: []*Clip{c}}}}
	if _, err := Apply(p, mustOp("set_clip", map[string]any{"clipId": "c1", "patch": map[string]any{"keyframes": []any{map[string]any{"atUs": Second, "property": "volume", "value": 1}}}})); err != nil {
		t.Fatal(err)
	}
	if len(c.Keyframes) != 1 || c.Keyframes[0].Ease != "" {
		t.Fatalf("%+v", c.Keyframes)
	}
}

// 纯色片段的缩放在成片里也要生效，和预览、剪映一致。
func TestExportScaledSolid(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	p, _ := e.CreateProject("色块缩放", "16:9")
	_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("add_solid", map[string]any{"color": "#FF0000", "startUs": 0, "durationUs": Second})})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_clip", map[string]any{"clipId": r[0].ClipIDs[0], "patch": map[string]any{"transform": map[string]any{"scale": 0.5, "x": 0.25}}})}); err != nil {
		t.Fatal(err)
	}
	j, err := e.Export.Enqueue(p.ID, "", ExportOptions{Dir: t.TempDir(), Name: "色块", Resolution: "480", FPS: 30, Format: "mp4", Codec: "h264", Quality: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if j = waitExport(t, e, j.ID); j.Status != "done" {
		t.Fatal(j.Error)
	}
	raw, err := exec.CommandContext(context.Background(), e.FFmpeg.FFmpegPath, "-v", "error", "-i", filepath.Clean(j.Output), "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	l, rr, tt, b := j.Width, -1, j.Height, -1
	for y := range j.Height {
		for x := range j.Width {
			if raw[(y*j.Width+x)*3] > 128 {
				l, rr, tt, b = min(l, x), max(rr, x+1), min(tt, y), max(b, y+1)
			}
		}
	}
	W, H := float64(j.Width), float64(j.Height)
	for _, v := range [][2]float64{{float64(l), W * 0.375}, {float64(rr), W * 0.875}, {float64(tt), H * 0.25}, {float64(b), H * 0.75}} {
		if math.Abs(v[0]-v[1]) > 2 {
			t.Fatalf("范围 %d..%d × %d..%d，画布 %d×%d", l, rr, tt, b, j.Width, j.Height)
		}
	}
}
