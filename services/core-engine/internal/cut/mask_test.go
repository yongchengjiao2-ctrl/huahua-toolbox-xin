package cut

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func maskOp(t *testing.T, p *Project, id string, patch map[string]any) error {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"clipId": id, "patch": patch})
	_, err := Apply(p, Op{Type: "set_clip", Args: b})
	return err
}

func maskProject(t *testing.T) (*Project, *Clip) {
	t.Helper()
	p := NewProject("蒙版", "16:9")
	r, err := Apply(p, Op{Type: "add_solid", Args: json.RawMessage(`{"color":"#ff0000","durationUs":4000000}`)})
	if err != nil {
		t.Fatal(err)
	}
	_, _, c := p.FindClip(r.ClipIDs[0])
	return p, c
}

// 设置、局部修改、换形状、清除，以及取值范围。
func TestMaskPatch(t *testing.T) {
	p, c := maskProject(t)
	if b, _ := json.Marshal(c); strings.Contains(string(b), "mask") {
		t.Fatalf("没有蒙版的片段不该多出字段：%s", b)
	}
	if err := maskOp(t, p, c.ID, map[string]any{"mask": map[string]any{"x": 0.5}}); err == nil {
		t.Fatal("没有形状应当拒绝")
	}
	if err := maskOp(t, p, c.ID, map[string]any{"mask": map[string]any{"shape": "cloud"}}); err == nil || !strings.Contains(err.Error(), "circle") {
		t.Fatalf("不认识的形状应当拒绝并说明可用的：%v", err)
	}
	set := func(m map[string]any, want Mask) {
		t.Helper()
		if err := maskOp(t, p, c.ID, map[string]any{"mask": m}); err != nil {
			t.Fatal(err)
		}
		if *c.Mask != want {
			t.Fatalf("%v → %+v，期望 %+v", m, *c.Mask, want)
		}
	}
	set(map[string]any{"shape": "rect"}, Mask{Shape: "rect", W: 0.5, H: 0.5})
	set(map[string]any{"feather": 9, "round": -1, "x": -7, "y": 0.25, "w": 99, "h": 0.0001}, Mask{Shape: "rect", X: -2, Y: 0.25, W: 5, H: 0.01, Feather: 1})
	set(map[string]any{"shape": "mirror", "h": 0.3, "x": 0, "invert": true}, Mask{Shape: "mirror", Y: 0.25, H: 0.3, Feather: 1, Invert: true}) // 换成镜面，两端不限
	set(map[string]any{"w": 0.6}, Mask{Shape: "mirror", Y: 0.25, W: 0.6, H: 0.3, Feather: 1, Invert: true})
	set(map[string]any{"shape": "heart", "w": 0.4, "round": 0.5}, Mask{Shape: "heart", Y: 0.25, H: 0.3, Feather: 1, Invert: true})

	key := func(prop string, at int64, v float64) error {
		b, _ := json.Marshal(map[string]any{"clipId": c.ID, "property": prop, "atUs": at, "value": v})
		_, err := Apply(p, Op{Type: "add_keyframe", Args: b})
		return err
	}
	if key("maskW", 0, 1) == nil {
		t.Fatal("爱心没有宽度，不能打关键帧")
	}
	for _, e := range []error{key("maskX", 0, -1), key("maskX", Second, 1), key("maskH", 0, 99), key("x", 0, 0.1)} {
		if e != nil {
			t.Fatal(e)
		}
	}
	if m := maskAt(c, Second/2); m.X != 0 || m.H != 5 {
		t.Fatalf("关键帧求值 %+v", m)
	}
	if err := maskOp(t, p, c.ID, map[string]any{"mask": map[string]any{"shape": "linear"}}); err != nil || hasKeys(c, "maskH") || !hasKeys(c, "maskX") {
		t.Fatalf("换成线性后只该去掉大小的关键帧：%v %v", err, c.Keyframes)
	}
	if err := maskOp(t, p, c.ID, map[string]any{"mask": nil}); err != nil || c.Mask != nil || hasKeys(c, MaskProps...) || !hasKeys(c, "x") {
		t.Fatalf("清除蒙版 %v %+v %v", err, c.Mask, c.Keyframes)
	}
	if key("maskX", 0, 0) == nil {
		t.Fatal("没有蒙版不能打蒙版关键帧")
	}
	r, _ := Apply(p, Op{Type: "add_text", Args: json.RawMessage(`{"text":"字"}`)})
	if maskOp(t, p, r.ClipIDs[0], map[string]any{"mask": map[string]any{"shape": "circle"}}) == nil {
		t.Fatal("文字不能加蒙版")
	}
}

// 复制、粘贴、分割、定格、倒放、变速、分离原声、换素材、撤销之后，蒙版和它的关键帧都在。
func TestMaskSurvivesEdits(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 10)
	do := func(typ string, args map[string]any) []string {
		t.Helper()
		b, _ := json.Marshal(args)
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{{Type: typ, Args: b}})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return r[0].ClipIDs
	}
	get := func(id string) *Clip {
		q, _ := e.GetProject(p.ID)
		_, _, c := q.FindClip(id)
		return c
	}
	id := do("add_clip", map[string]any{"mediaId": "ma", "durationUs": 8 * Second})[0]
	do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"mask": map[string]any{"shape": "star", "h": 0.7, "feather": 0.1}}})
	do("add_keyframe", map[string]any{"clipId": id, "property": "maskX", "atUs": 0, "value": -1})
	do("add_keyframe", map[string]any{"clipId": id, "property": "maskX", "atUs": 8 * Second, "value": 1})
	want := Mask{Shape: "star", H: 0.7, Feather: 0.1}
	check := func(what, id string, local int64, x float64) {
		t.Helper()
		c := get(id)
		if c == nil || c.Mask == nil || *c.Mask != want {
			t.Fatalf("%s：蒙版丢了 %+v", what, c)
		}
		if got := maskAt(c, local).X; math.Abs(got-x) > 1e-6 {
			t.Fatalf("%s：%d 处 X=%.3f，期望 %.3f", what, local, got, x)
		}
	}
	check("复制", do("duplicate_clip", map[string]any{"clipId": id})[0], 4*Second, 0)
	check("粘贴", do("paste_clips", map[string]any{"clipIds": []string{id}, "atUs": 30 * Second})[0], 2*Second, -0.5)
	right := do("split_clip", map[string]any{"atUs": 2 * Second, "clipId": id})
	check("分割左", id, Second, -0.75)
	check("分割右", right[len(right)-1], 2*Second, 0)
	do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"reversed": true}})
	check("倒放", id, Second, -0.75)
	do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"speed": 2}})
	check("变速", id, Second/2, -0.75)
	do("replace_clip", map[string]any{"clipId": id, "mediaId": "mb"})
	check("换素材", id, Second/2, -0.75)
	fr := do("freeze_frame", map[string]any{"clipId": id, "atUs": Second / 2, "durationUs": Second})[0]
	if c := get(fr); c.Mask == nil || math.Abs(c.Mask.X+0.75) > 1e-3 || c.Mask.Shape != "star" {
		t.Fatalf("定格要停在这一刻的蒙版：%+v", c.Mask)
	}
	do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"mask": nil}})
	if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	check("撤销清除", id, 0, -1)
	c := get(id)
	a := detachClip(c)
	if a.Mask != nil || hasKeys(a, MaskProps...) || c.Mask == nil || !hasKeys(c, "maskX") {
		t.Fatalf("分离原声：声音不带蒙版，画面保留 %+v %+v", a.Mask, c.Mask)
	}
}

type maskSample struct {
	Mask  Mask  `json:"mask"`
	W     int   `json:"w"`
	H     int   `json:"h"`
	Alpha []int `json:"alpha"` // 每隔 7 个像素取一点
}

func maskCases() []maskSample {
	return []maskSample{
		{Mask: Mask{Shape: "linear"}, W: 160, H: 90}, {Mask: Mask{Shape: "linear", X: 0.2, Y: -0.3, Rotation: 35, Feather: 0.4}, W: 160, H: 90},
		{Mask: Mask{Shape: "mirror", H: 0.3, Rotation: -20}, W: 160, H: 90}, {Mask: Mask{Shape: "mirror", H: 0.4, W: 0.5, Feather: 0.3, Invert: true}, W: 90, H: 160},
		{Mask: Mask{Shape: "circle", H: 0.8}, W: 160, H: 90}, {Mask: Mask{Shape: "circle", H: 0.5, X: -0.6, Y: 0.4, Feather: 1}, W: 160, H: 90},
		{Mask: Mask{Shape: "rect", W: 0.6, H: 0.5}, W: 160, H: 90}, {Mask: Mask{Shape: "rect", W: 0.3, H: 0.8, Rotation: 30, Round: 0.6, Feather: 0.15}, W: 160, H: 90},
		{Mask: Mask{Shape: "heart", H: 0.9}, W: 160, H: 90}, {Mask: Mask{Shape: "heart", H: 0.4, Rotation: 75, Feather: 0.2, Invert: true}, W: 90, H: 160},
		{Mask: Mask{Shape: "star", H: 0.9}, W: 160, H: 90}, {Mask: Mask{Shape: "star", H: 0.6, X: 0.1, Rotation: -50, Feather: 0.25}, W: 161, H: 91},
	}
}

// 逐项对照数据：界面 scripts/mask.test.mjs 用同一份。重新生成：HUAHUA_UPDATE_VECTORS=1 go test -run TestMaskVectors
func TestMaskVectors(t *testing.T) {
	list := maskCases()
	for i, s := range list {
		buf := make([]byte, s.W*s.H)
		g := newMaskGeo(s.Mask, float64(s.W), float64(s.H))
		g.raster(buf, s.W, s.H)
		for y := range s.H {
			for x := range s.W {
				if want := g.alpha(g.dist(float64(x)+0.5, float64(y)+0.5)); buf[y*s.W+x] != want {
					t.Fatalf("%+v 按块跳过算错了 (%d,%d) %d ≠ %d", s.Mask, x, y, buf[y*s.W+x], want)
				}
				if x%7 == 0 && y%7 == 0 {
					list[i].Alpha = append(list[i].Alpha, int(buf[y*s.W+x]))
				}
			}
		}
	}
	path := filepath.Join("testdata", "mask_vectors.json")
	if os.Getenv("HUAHUA_UPDATE_VECTORS") == "1" {
		b, _ := json.Marshal(list)
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var saved []maskSample
	loadJSON(t, path, &saved)
	a, _ := json.Marshal(saved)
	if b, _ := json.Marshal(list); string(a) != string(b) {
		t.Fatal("对照数据和当前算法不一致")
	}
}

// 形状的大小和位置：外框正好是给定的宽高。
func TestMaskShapes(t *testing.T) {
	const w, h = 400, 300
	for shape, aspect := range map[string]float64{"circle": 1, "heart": 1.0938, "star": 1.0515, "rect": 2} {
		m := Mask{Shape: shape, H: 0.5, X: 0.25, Y: 0.5}
		if shape == "rect" {
			m.W = 300.0 / w
		}
		buf := make([]byte, w*h)
		newMaskGeo(m, w, h).raster(buf, w, h)
		x0, y0, x1, y1 := w, h, -1, -1
		for i, v := range buf {
			if v >= 128 {
				x0, x1, y0, y1 = min(x0, i%w), max(x1, i%w), min(y0, i/w), max(y1, i/w)
			}
		}
		cx, cy, bw, bh := float64(x0+x1+1)/2, float64(y0+y1+1)/2, float64(x1-x0+1), float64(y1-y0+1)
		if math.Abs(cx-250) > 1 || math.Abs(cy-75) > 1.6 || math.Abs(bh-150) > 3 || math.Abs(bw-150*aspect) > 3 {
			t.Errorf("%s 外框 中心 %.1f,%.1f 宽高 %.0f×%.0f", shape, cx, cy, bw, bh)
		}
	}
}

func grab(t *testing.T, e *Engine, file string, sec float64, dir string) func(x, y int) [3]int {
	t.Helper()
	out := filepath.Join(dir, fmt.Sprintf("f%.3f.png", sec))
	if b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-y", "-i", file, "-vf", fmt.Sprintf("trim=start=%f,scale=in_color_matrix=bt709,format=rgb24", sec-1e-4), "-frames:v", "1", out).CombinedOutput(); err != nil {
		t.Fatalf("取帧 %v %s", err, b)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return func(x, y int) [3]int {
		r, g, b, _ := img.At(x, y).RGBA()
		return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
	}
}

// 成片里的蒙版：抠掉的地方是下层画面，边缘和算出来的位置差不超过 2 像素；MP4、MOV、H.265、选定区域、关键帧、自带透明的图片都一样。
func TestMaskExport(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	pic := filepath.Join(dir, "pic.png") // 左半不透明、右半透明的白图
	synth(t, e, pic, "-f", "lavfi", "-i", "color=c=white@1:s=427x480,format=rgba[a];color=c=white@0:s=427x480,format=rgba[b];[a][b]hstack", "-frames:v", "1")
	vid := filepath.Join(dir, "vid.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "color=c=white:s=854x480:r=30:d=3", "-c:v", "libx264", "-pix_fmt", "yuv420p")
	p, _ := e.CreateProject("蒙版", "16:9")
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{pic, vid})
	if err != nil || len(added) != 2 {
		t.Fatal(err)
	}
	do := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		b, _ := json.Marshal(args)
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{{Type: typ, Args: b}})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return r[0]
	}
	low := do("add_track", map[string]any{"kind": "video"}).TrackID
	do("add_solid", map[string]any{"color": "#404040", "durationUs": 12 * Second}) // 主轨垫底
	at := int64(0)
	clip := func(m *Media, mask map[string]any, more map[string]any) *Clip {
		id := do("add_clip", map[string]any{"mediaId": m.ID, "trackId": low, "startUs": at, "durationUs": 2 * Second}).ClipIDs[0]
		at += 2 * Second
		patch := map[string]any{"mask": mask}
		for k, v := range more {
			patch[k] = v
		}
		do("set_clip", map[string]any{"clipId": id, "patch": patch})
		q, _ := e.GetProject(p.ID)
		_, _, c := q.FindClip(id)
		return c
	}
	tr := func(x, y, s, r float64) map[string]any {
		return map[string]any{"transform": map[string]any{"x": x, "y": y, "scale": s, "rotation": r, "opacity": 1}}
	}
	clips := []*Clip{
		clip(added[1], map[string]any{"shape": "star", "h": 0.8, "rotation": 15}, nil),
		clip(added[1], map[string]any{"shape": "rect", "w": 0.5, "h": 0.6, "round": 0.4, "invert": true}, tr(0.2, -0.1, 0.8, 25)),
		clip(added[1], map[string]any{"shape": "circle", "h": 0.5, "feather": 0.3}, tr(0, 0, 1, 0)),
		clip(added[0], map[string]any{"shape": "heart", "h": 0.9}, nil), // 右半本来就透明，仍要透明
		clip(added[1], map[string]any{"shape": "circle", "h": 0.4}, nil),
		clip(added[1], map[string]any{"shape": "linear"}, map[string]any{"effects": []string{"glow"}, "blend": "add"}),
	}
	moving := clips[4]
	do("add_keyframe", map[string]any{"clipId": moving.ID, "property": "maskX", "atUs": Second / 2, "value": -0.6})
	do("add_keyframe", map[string]any{"clipId": moving.ID, "property": "maskX", "atUs": 3 * Second / 2, "value": 0.6})
	do("add_keyframe", map[string]any{"clipId": moving.ID, "property": "scale", "atUs": 0, "value": 1})
	do("add_keyframe", map[string]any{"clipId": moving.ID, "property": "scale", "atUs": 2 * Second, "value": 1.5})
	q, _ := e.GetProject(p.ID)
	_, _, clips[4] = q.FindClip(moving.ID)

	const W, H = 854, 480
	verify := func(what, file string, from int64, secs ...float64) {
		for _, sec := range secs {
			px := grab(t, e, file, sec-float64(from)/1e6, dir)
			us := int64(math.Round(sec * 1e6))
			for i, c := range clips {
				if us < c.StartUs || us >= c.EndUs() {
					continue
				}
				local := us - c.StartUs
				s, rot := AnimValue(c, "scale", local), c.Transform.Rotation*math.Pi/180
				g := newMaskGeo(maskAt(c, local), W*s, H*s)
				bad, soft := 0, 0.0
				for y := 2; y < H; y += 3 {
					for x := 2; x < W; x += 3 {
						dx, dy := float64(x)+0.5-W/2-c.Transform.X*W/2, float64(y)+0.5-H/2+c.Transform.Y*H/2
						lx, ly := dx*math.Cos(rot)+dy*math.Sin(rot)+W*s/2, dy*math.Cos(rot)-dx*math.Sin(rot)+H*s/2
						in := math.Min(math.Min(lx, W*s-lx), math.Min(ly, H*s-ly)) // 离片段画面边缘多远
						if c.Kind == "image" {
							in = math.Min(in, W/2-lx)
						}
						d := g.dist(lx, ly)
						want := 0.0
						if in > 0 {
							want = float64(g.alpha(d)) / 255
						}
						v := px(x, y)
						if c.Mask.Feather == 0 && (math.Abs(d) <= 2 || math.Abs(in) <= 2) {
							continue
						}
						if math.Abs(in) <= 2 {
							continue
						}
						if diff := math.Abs((float64(v[1])-64)/191 - want); c.Mask.Feather == 0 && diff > 0.2 {
							bad++
							if bad == 1 {
								t.Logf("%s %.2fs 片段 %d (%d,%d) %v 期望 %.2f", what, sec, i, x, y, v, want)
							}
						} else {
							soft = math.Max(soft, diff)
						}
						if want == 0 && v[1] < 54 {
							bad++ // 抠掉的地方要露出下层的灰，不是黑
						}
					}
				}
				if bad > 0 || soft > 0.06 {
					t.Errorf("%s %.2fs 片段 %d：%d 个点不对，过渡最多差 %.3f", what, sec, i, bad, soft)
				}
			}
		}
	}
	type job struct {
		what string
		o    ExportOptions
		secs []float64
	}
	for _, j := range []job{
		{"mp4", ExportOptions{Format: "mp4"}, []float64{1, 3, 5, 7, 8.2, 9, 9.8, 11}},
		{"mov", ExportOptions{Format: "mov"}, []float64{1, 9}},
		{"h265", ExportOptions{Format: "mp4", Codec: "hevc"}, []float64{3, 9}},
		{"选定区域", ExportOptions{Format: "mp4", StartUs: 8_800_000, EndUs: 9_400_000}, []float64{8.8, 9, 9.3}},
	} {
		j.o.Dir, j.o.Resolution, j.o.Quality, j.o.FPS, j.o.Name = dir, "480", "max", 30, j.what
		x, err := e.Export.Enqueue(p.ID, "ui", j.o)
		if err != nil {
			t.Fatal(err)
		}
		if done := waitExport(t, e, x.ID); done.Status != "done" {
			t.Fatalf("%s 导出失败：%s", j.what, done.Error)
		} else {
			verify(j.what, done.Output, j.o.StartUs, j.secs...)
		}
	}
}

// 没有蒙版的片段，滤镜图里不出现蒙版相关的滤镜。
func TestMaskGraphUntouched(t *testing.T) {
	p, c := maskProject(t)
	c.Effects = []string{"glow"}
	graph := func() string {
		spec := &RenderSpec{Project: p, W: 320, H: 180, FPS: 25, WorkDir: t.TempDir()}
		vis := map[string]*visClip{c.ID: {clip: c, info: &srcInfo{}}}
		return segmentGraph(spec, &ffCaps{Filters: map[string]bool{}}, buildLayers(p, vis, nil), segment{0, 100, 0}, nil)
	}
	if g := graph(); strings.Contains(g, "alphamerge") || strings.Contains(g, "movie") {
		t.Fatalf("没有蒙版也走了蒙版的路：\n%s", g)
	}
	c.Mask = &Mask{Shape: "circle", H: 0.5}
	if g := graph(); strings.Count(g, "alphamerge") != 1 || strings.Count(g, "blend=all_mode=screen") != 1 {
		t.Fatalf("蒙版滤镜图不对：\n%s", g)
	}
}

// 剪映草稿：masks 与 common_mask 都写，片段引用同一个 ID。
func TestMaskJianying(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	p, _ := e.CreateProject("剪映蒙版", "16:9")
	do := func(typ string, args map[string]any) string {
		t.Helper()
		b, _ := json.Marshal(args)
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{{Type: typ, Args: b}})
		if err != nil {
			t.Fatal(err)
		}
		return r[0].ClipIDs[0]
	}
	for _, m := range []map[string]any{nil, {"shape": "linear", "rotation": 30}, {"shape": "mirror", "h": 0.4}, {"shape": "mirror", "h": 0.4, "w": 0.3}, {"shape": "circle", "h": 0.5, "x": 0.1, "y": 0.2, "invert": true},
		{"shape": "rect", "w": 0.3, "h": 0.6, "round": 0.25, "feather": 0.1}, {"shape": "heart"}, {"shape": "star"}} {
		id := do("add_solid", map[string]any{"color": "#123456", "durationUs": Second})
		if m != nil {
			do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"mask": m}})
		}
	}
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Format: "jianying"})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatal(jb.Error)
	}
	var doc struct {
		Materials map[string][]map[string]any `json:"materials"`
		Tracks    []struct {
			Segments []struct {
				Refs []string `json:"extra_material_refs"`
			} `json:"segments"`
		} `json:"tracks"`
	}
	loadJSON(t, filepath.Join(jb.Output, "draft_content.json"), &doc)
	masks, news := doc.Materials["masks"], doc.Materials["common_mask"]
	if len(masks) != 7 || len(news) != 7 {
		t.Fatalf("masks %d、common_mask %d，期望各 7", len(masks), len(news))
	}
	names := []string{"线性", "镜面", "矩形", "圆形", "矩形", "爱心", "星形"}
	for i, m := range masks {
		if m["name"] != names[i] || m["type"] != "mask" || m["id"] != news[i]["id"] || news[i]["category_id"] != "jichu" {
			t.Errorf("第 %d 个：%v / %v", i, m, news[i])
		}
		if refs := strings.Join(doc.Tracks[0].Segments[i+1].Refs, " "); !strings.Contains(refs, m["id"].(string)) {
			t.Errorf("片段 %d 没有引用蒙版", i+1)
		}
	}
	cfg := func(i int) map[string]any { return masks[i]["config"].(map[string]any) }
	near := func(v any, want float64) bool { return math.Abs(v.(float64)-want) < 1e-6 }
	if c := cfg(3); !near(c["centerX"], 0.1) || !near(c["centerY"], 0.2) || !near(c["height"], 0.5) || !near(c["width"], 0.5*1080/1920) || c["invert"] != true {
		t.Errorf("圆形参数 %v", c)
	}
	if c := cfg(4); !near(c["width"], 0.3) || !near(c["height"], 0.6) || !near(c["roundCorner"], 0.25) || !near(c["feather"], 0.1) {
		t.Errorf("矩形参数 %v", c)
	}
}

// 画蒙版要多久：1080p 一秒 30 帧，每帧都在动。
func BenchmarkMaskFrames(b *testing.B) {
	c := &Clip{Kind: "video", DurationUs: Second, Mask: &Mask{Shape: "star", H: 0.6}, Keyframes: []Keyframe{{AtUs: 0, Property: "maskRotation"}, {AtUs: Second, Property: "maskRotation", Value: 90}}}
	path := filepath.Join(b.TempDir(), "m.png")
	start := time.Now()
	for b.Loop() {
		if _, _, _, err := writeMask(context.Background(), path, c, 1920, 1080, 0, 30, 30); err != nil {
			b.Fatal(err)
		}
	}
	st, _ := os.Stat(path)
	b.ReportMetric(float64(time.Since(start).Milliseconds())/float64(b.N)/30, "ms/frame")
	b.ReportMetric(float64(st.Size())/30/1024, "KB/frame")
}
