package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fxBench struct {
	*testing.T
	p *Project
}

func (b fxBench) try(typ string, args map[string]any) (*OpResult, error) {
	b.Helper()
	raw, _ := json.Marshal(args)
	return Apply(b.p, Op{Type: typ, Args: raw})
}
func (b fxBench) do(typ string, args map[string]any) *OpResult {
	b.Helper()
	r, err := b.try(typ, args)
	if err != nil {
		b.Fatalf("%s %v: %v", typ, args, err)
	}
	return r
}
func (b fxBench) clip(id string) *Clip {
	b.Helper()
	_, _, c := b.p.FindClip(id)
	if c == nil {
		b.Fatalf("片段 %s 不见了", id)
	}
	return c
}

// span 是编号所指的东西在时间线上的范围（秒）。
func (b fxBench) span(id string) (float64, float64) {
	b.Helper()
	_, c := b.p.locate(id)
	if c == nil {
		b.Fatalf("%s 不见了", id)
	}
	return float64(c.StartUs) / 1e6, float64(c.EndUs()) / 1e6
}
func (b fxBench) want(what, id string, s, e float64) {
	b.Helper()
	if gs, ge := b.span(id); math.Abs(gs-s) > 1e-3 || math.Abs(ge-e) > 1e-3 {
		b.Fatalf("%s：在 %.2f–%.2f 秒，期望 %.2f–%.2f", what, gs, ge, s, e)
	}
}

func fxProject(t *testing.T) (fxBench, string, string) {
	b := fxBench{t, NewProject("特效", "16:9")}
	b.p.Media = []*Media{{ID: "m", Name: "m.mp4", Kind: "video", DurationUs: 60 * Second, Width: 1920, Height: 1080}}
	x := b.do("add_clip", map[string]any{"mediaId": "m", "inUs": 10 * Second, "durationUs": 8 * Second}).ClipIDs[0]
	y := b.do("add_clip", map[string]any{"mediaId": "m", "inUs": 30 * Second, "durationUs": 4 * Second}).ClipIDs[0]
	return b, x, y
}

// 附在片段上的特效跟着片段裁剪、移动、分割、复制、变速；裁短再拉长，范围还在。
func TestAttachedFollowsClip(t *testing.T) {
	b, x, y := fxProject(t)
	f := b.do("add_effect", map[string]any{"effect": "blur", "clipId": x, "startUs": 2 * Second, "durationUs": 3 * Second, "strength": 0.8, "mask": map[string]any{"shape": "circle", "h": 0.4}}).ClipIDs[0]
	all := b.do("add_effect", map[string]any{"effect": "grain", "clipId": x}).ClipIDs[0]
	b.want("加上", f, 2, 5)
	b.want("整段", all, 0, 8)
	b.do("add_keyframe", map[string]any{"clipId": f, "property": "maskX", "atUs": 0, "value": -1})
	b.do("add_keyframe", map[string]any{"clipId": f, "property": "maskX", "atUs": 3 * Second, "value": 1})
	x0 := func(id string, at float64) float64 {
		_, c := b.p.locate(id)
		return maskAt(c, int64(at*1e6)-c.StartUs).X
	}
	b.do("trim_clip", map[string]any{"clipId": x, "side": "right", "toUs": 4 * Second})
	b.want("裁短", f, 2, 4)
	b.want("裁短", all, 0, 4)
	b.do("trim_clip", map[string]any{"clipId": x, "side": "right", "toUs": 8 * Second})
	b.want("再拉长", f, 2, 5)
	b.want("再拉长", all, 0, 8)
	b.do("trim_clip", map[string]any{"clipId": x, "side": "left", "toUs": 3 * Second}) // 主轨补位，片段从 0 开始
	b.want("裁开头", f, 0, 2)
	if v := x0(f, 0.5); math.Abs(v) > 1e-6 {
		t.Fatalf("裁开头后关键帧错位 %.3f", v)
	}
	b.do("trim_clip", map[string]any{"clipId": x, "side": "left", "toUs": -3 * Second})
	if b.clip(x).DurationUs == 5*Second { // 起点已经在 0，拉不回去时用移动后的位置验证
		b.do("set_track", map[string]any{"trackId": b.p.MainTrack().ID, "free": true})
		b.do("move_clip", map[string]any{"clipId": y, "startUs": 40 * Second})
		b.do("move_clip", map[string]any{"clipId": x, "startUs": 20 * Second})
		b.want("移动", f, 20, 22)
		b.do("trim_clip", map[string]any{"clipId": x, "side": "left", "toUs": 17 * Second})
	}
	b.want("开头拉回来", f, 19, 22)
	r := b.do("split_clip", map[string]any{"clipId": x, "atUs": 20 * Second}).ClipIDs
	b.want("分割左", f, 19, 20)
	right := b.clip(r[1])
	if len(right.FX) != 2 || right.FX[0].ID == f || right.FX[1].ID == all {
		t.Fatalf("分割右半应各带一份、换新编号：%+v", right.FX)
	}
	b.want("分割右", right.FX[0].ID, 20, 22)
	if v := x0(right.FX[0].ID, 20.5); math.Abs(v) > 1e-6 {
		t.Fatalf("分割后关键帧错位 %.3f", v)
	}
	n := b.do("duplicate_clip", map[string]any{"clipId": r[1]}).ClipIDs[0]
	if c := b.clip(n); len(c.FX) != 2 || c.FX[0].ID == right.FX[0].ID || c.FX[0].Mask == right.FX[0].Mask || fxLevel(c.FX[0]) != 0.8 {
		t.Fatal("复制出来的特效要独立")
	}
	d := right.DurationUs
	b.do("set_clip", map[string]any{"clipId": r[1], "patch": map[string]any{"speed": 2}})
	b.want("变速", right.FX[0].ID, 20, 21)
	if v := x0(right.FX[0].ID, 20.25); math.Abs(v) > 1e-6 || right.DurationUs != d/2 {
		t.Fatalf("变速后关键帧错位 %.3f", v)
	}
	fr := b.do("freeze_frame", map[string]any{"clipId": r[1], "atUs": 20*Second + Second/4, "durationUs": Second}).ClipIDs[0]
	if c := b.clip(fr); len(c.FX) != 2 || math.Abs(c.FX[0].Mask.X) > 1e-3 || len(c.FX[0].Keyframes) != 0 || !fxWhole(c.FX[0]) {
		t.Fatalf("定格要带着这一刻的特效：%+v", c.FX)
	}
}

// 单独改、修剪、分割、复制、删除附着的特效；effects 列表里的老特效也一样能改。
func TestAttachedEditing(t *testing.T) {
	b, x, _ := fxProject(t)
	b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"effects": []string{"blur", "vignette"}}})
	if c := b.clip(x); len(c.Effects) != 2 || c.FX != nil {
		t.Fatal("effects 照旧保存")
	}
	old := "fx:" + x + ":blur"
	b.want("老特效", old, 0, 8)
	b.do("trim_clip", map[string]any{"clipId": old, "side": "right", "toUs": 3 * Second})
	b.do("set_clip", map[string]any{"clipId": old, "patch": map[string]any{"effects": []string{"mosaic"}, "strength": 7, "name": "马赛克", "speed": 3}})
	b.want("改过的老特效", old, 0, 3)
	c := b.clip(x)
	if len(c.Effects) != 1 || len(c.FX) != 1 || c.FX[0].Effects[0] != "mosaic" || fxLevel(c.FX[0]) != 1 {
		t.Fatalf("%+v %+v", c.Effects, c.FX)
	}
	b.do("trim_clip", map[string]any{"clipId": old, "side": "right", "toUs": 90 * Second})
	b.want("拉过头停在片段末尾", old, 0, 8)
	if !fxWhole(c.FX[0]) {
		t.Fatal("拉满以后是整段")
	}
	two := b.do("split_clip", map[string]any{"clipId": old, "atUs": 5 * Second}).ClipIDs
	b.want("切开", two[0], 0, 5)
	b.want("切开", two[1], 5, 8)
	lone := b.do("duplicate_clip", map[string]any{"clipId": two[0]})
	if tr := b.p.FindTrack(lone.TrackID); tr.Kind != TrackEffect || b.clip(lone.ClipIDs[0]).StartUs != 5*Second {
		t.Fatal("复制附着的特效，放在特效轨上")
	}
	b.do("delete_clips", map[string]any{"clipIds": []string{two[0], two[1], "fx:" + x + ":vignette"}})
	if c.FX != nil || len(c.Effects) != 0 {
		t.Fatalf("没删干净 %+v %+v", c.FX, c.Effects)
	}
	if _, err := b.try("delete_clips", map[string]any{"clipIds": []string{two[0]}}); err == nil {
		t.Fatal("删不存在的应当报错")
	}
	for _, bad := range []map[string]any{{"effect": "nope", "clipId": x}, {"effect": "blur", "clipId": "no"}, {"effect": "filter"}, {"effect": "filter", "look": "x"}, {"effect": "blur", "clipId": x, "startUs": 50 * Second}, {"effect": "blur", "mask": map[string]any{"shape": "x"}}} {
		if _, err := b.try("add_effect", bad); err == nil {
			t.Fatalf("应当拒绝 %v", bad)
		}
	}
	b.do("set_track", map[string]any{"trackId": b.p.MainTrack().ID, "locked": true})
	if _, err := b.try("add_effect", map[string]any{"effect": "blur", "clipId": x}); err == nil {
		t.Fatal("锁定的轨道不能加")
	}
}

// 从特效轨拖到片段上，再拆回去：时间、强弱、区域在画面上的位置都不变。片段缩放、旋转、裁剪过，或自己在动也一样。
func TestAttachDetachKeepsPlace(t *testing.T) {
	spot := func(p *Project, id string, at int64) picBox { // 区域在画布上的位置和大小
		t.Helper()
		if _, _, c := p.FindClip(id); c != nil {
			m := maskAt(c, at-c.StartUs)
			return picBox{m.X * float64(p.Width) / 2, -m.Y * float64(p.Height) / 2, m.W * float64(p.Width), m.H * float64(p.Height), m.Rotation}
		}
		_, host, f := p.findFX(id, false)
		m, b := maskAt(fxAbs(host, f), at-fxAbs(host, f).StartUs), boxAt(p, host, at-host.StartUs)
		s, c := math.Sincos(b.rot * math.Pi / 180)
		x, y := m.X*b.w/2, -m.Y*b.h/2
		return picBox{b.x + x*c - y*s, b.y + x*s + y*c, m.W * b.w, m.H * b.h, m.Rotation + b.rot}
	}
	for name, change := range map[string]func(b fxBench, x string){
		"原样": func(fxBench, string) {},
		"缩放旋转": func(b fxBench, x string) {
			b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"transform": map[string]any{"x": 0.2, "y": -0.3, "scale": 0.6, "rotation": 25}}})
		},
		"裁剪": func(b fxBench, x string) {
			b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"crop": map[string]any{"l": 0.3, "r": 0.2}}})
		},
		"自己在动": func(b fxBench, x string) {
			for _, k := range []struct {
				p    string
				a, b float64
			}{{"x", -0.4, 0.4}, {"scale", 0.5, 1}, {"rotation", 0, 40}} {
				b.do("add_keyframe", map[string]any{"clipId": x, "property": k.p, "atUs": 0, "value": k.a})
				b.do("add_keyframe", map[string]any{"clipId": x, "property": k.p, "atUs": 8 * Second, "value": k.b})
			}
		},
	} {
		for _, keyed := range []bool{false, true} {
			b, x, y := fxProject(t)
			change(b, x)
			f := b.do("add_effect", map[string]any{"effect": "blur", "startUs": 1 * Second, "durationUs": 4 * Second, "strength": 0.7, "mask": map[string]any{"shape": "rect", "w": 0.2, "h": 0.3, "x": 0.1, "y": 0.2, "rotation": 10}}).ClipIDs[0]
			if keyed {
				b.do("add_keyframe", map[string]any{"clipId": f, "property": "maskX", "atUs": 0, "value": -0.1})
				b.do("add_keyframe", map[string]any{"clipId": f, "property": "maskX", "atUs": 4 * Second, "value": 0.3, "ease": "inout"})
			}
			at := []int64{Second, 2 * Second, 3*Second + 700_000, 5*Second - 1000}
			var was []picBox
			for _, s := range at {
				was = append(was, spot(b.p, f, s))
			}
			same := func(what string) {
				t.Helper()
				b.want(name+what, f, 1, 5)
				for i, s := range at {
					g, w := spot(b.p, f, s), was[i]
					if math.Hypot(g.x-w.x, g.y-w.y) > 3 || math.Abs(g.w-w.w) > 3 || math.Abs(g.h-w.h) > 3 || math.Abs(g.rot-w.rot) > 0.5 {
						t.Fatalf("%s%s（关键帧 %v）%.1f 秒：%+v，原来 %+v", name, what, keyed, float64(s)/1e6, g, w)
					}
				}
			}
			b.do("attach_effect", map[string]any{"clipId": f, "toClipId": x, "removeEmptyTrack": true})
			if len(b.clip(x).FX) != 1 || slices.ContainsFunc(b.p.Tracks, func(t *Track) bool { return t.Kind == TrackEffect }) {
				t.Fatal("没有加到片段上，或空的特效轨还在")
			}
			same("加上")
			b.do("detach_effect", map[string]any{"clipId": f})
			if b.clip(x).FX != nil || fxLevel(b.clip(f)) != 0.7 {
				t.Fatal("没有拆下来，或强弱丢了")
			}
			same("拆回")
			if _, err := b.try("attach_effect", map[string]any{"clipId": f, "toClipId": y}); err == nil {
				t.Fatal("时间没有重叠应当拒绝")
			}
		}
	}
	// 画中画上的整段特效，拆出来仍只作用于画中画那一块；放回去又是整段
	b, x, _ := fxProject(t)
	b.do("move_clip", map[string]any{"clipId": x, "startUs": 0, "newTrack": true})
	b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"transform": map[string]any{"x": 0.5, "y": 0.5, "scale": 0.4}}})
	f := b.do("add_effect", map[string]any{"effect": "mosaic", "clipId": x}).ClipIDs[0]
	b.do("detach_effect", map[string]any{"clipId": f})
	if m := b.clip(f).Mask; m == nil || math.Abs(m.W-0.4) > 1e-3 || math.Abs(m.X-0.5) > 1e-3 {
		t.Fatalf("%+v", m)
	}
	b.do("attach_effect", map[string]any{"clipId": f, "toClipId": x})
	if g := b.clip(x).FX[0]; g.Mask != nil || !fxWhole(g) {
		t.Fatalf("%+v", g)
	}
}

// 转场：按编号改时长、换、删；超过两边片段时收短并说明。
func TestTransitionEditing(t *testing.T) {
	b, x, y := fxProject(t)
	r := b.do("set_clip", map[string]any{"clipId": y, "patch": map[string]any{"transitionIn": map[string]any{"kind": "flash", "durationUs": 9 * Second}}})
	if b.clip(y).Transition.DurationUs != 4*Second || !strings.Contains(r.Info, "后一段") {
		t.Fatalf("%+v %q", b.clip(y).Transition, r.Info)
	}
	b.do("trim_clip", map[string]any{"clipId": x, "side": "right", "toUs": 3 * Second})
	r = b.do("trim_clip", map[string]any{"clipId": "tr:" + y, "side": "right", "toUs": 9 * Second})
	if b.clip(y).Transition.DurationUs != 3*Second || !strings.Contains(r.Info, "前一段") {
		t.Fatalf("%+v %q", b.clip(y).Transition, r.Info)
	}
	b.do("trim_clip", map[string]any{"clipId": "tr:" + y, "side": "right", "toUs": 4 * Second})
	b.want("右端", "tr:"+y, 3, 4)
	b.do("trim_clip", map[string]any{"clipId": "tr:" + y, "side": "left", "toUs": 2*Second + Second/2})
	b.want("左端往外拖是加长", "tr:"+y, 3, 4.5)
	b.do("trim_clip", map[string]any{"clipId": "tr:" + y, "side": "right", "toUs": 0})
	b.want("最短 0.1 秒", "tr:"+y, 3, 3.1)
	b.do("delete_clips", map[string]any{"clipIds": []string{"tr:" + y}})
	if b.clip(y).Transition != nil {
		t.Fatal("没删掉")
	}
}

// 特效条的两端不会压到前后的特效上。
func TestEffectTrimStops(t *testing.T) {
	b, _, _ := fxProject(t)
	f := b.do("add_effect", map[string]any{"effect": "filter", "look": "mono", "startUs": 0}).ClipIDs[0]
	g := b.do("add_effect", map[string]any{"effect": "adjust", "grade": map[string]any{"exposure": 0.5}, "startUs": 5 * Second}).ClipIDs[0]
	b.do("trim_clip", map[string]any{"clipId": f, "side": "right", "toUs": 9 * Second})
	b.want("后面有特效", f, 0, 5)
	b.do("trim_clip", map[string]any{"clipId": g, "side": "left", "toUs": 0})
	b.want("前面有特效", g, 5, 7)
}

// 画面：区域里变、区域外不变；时间外不变；附在片段上的跟着片段的位置走；滤镜条按强度。
func TestFXPicture(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "v.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=4", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	pr, _ := e.CreateProject("画面", "16:9")
	pr, _, _, err := e.ImportPaths(context.Background(), pr.ID, Actor{Kind: "ui"}, []string{vid})
	if err != nil {
		t.Fatal(err)
	}
	b := fxBench{t, pr}
	x := b.do("add_clip", map[string]any{"mediaId": pr.Media[0].ID}).ClipIDs[0]
	still := func(at float64) image.Image {
		t.Helper()
		pic, _, err := e.renderStill(context.Background(), b.p, int64(at*1e6))
		if err != nil {
			t.Fatal(err)
		}
		im, _, err := image.Decode(bytes.NewReader(pic))
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	// 两张图在相对位置 (x0,y0)-(x1,y1) 里的平均差
	diff := func(p, q image.Image, x0, y0, x1, y1 float64) float64 {
		B := p.Bounds()
		sum, n := 0.0, 0.0
		for y := int(y0 * float64(B.Dy())); y < int(y1*float64(B.Dy())); y += 2 {
			for x := int(x0 * float64(B.Dx())); x < int(x1*float64(B.Dx())); x += 2 {
				r, g, bl, _ := p.At(x, y).RGBA()
				r2, g2, b2, _ := q.At(x, y).RGBA()
				sum += math.Abs(float64(r)-float64(r2)) + math.Abs(float64(g)-float64(g2)) + math.Abs(float64(bl)-float64(b2))
				n += 3 * 257
			}
		}
		return sum / n
	}
	base := still(1.5)
	check := func(what string, im, was image.Image, in [4]float64, out [][4]float64) {
		t.Helper()
		if d := diff(im, was, in[0], in[1], in[2], in[3]); d < 4 && !(strings.HasPrefix(what, "glow") && d > 0.5) { // 彩条已经很艳，光晕能加的不多
			t.Errorf("%s：区域里没有变（差 %.2f）", what, d)
		}
		for _, o := range out {
			if d := diff(im, was, o[0], o[1], o[2], o[3]); d > 1.5 {
				t.Errorf("%s：区域外 %v 变了（差 %.2f）", what, o, d)
			}
		}
	}
	area := map[string]any{"shape": "rect", "w": 0.4, "h": 0.4, "x": -0.4, "y": 0.4}
	outside := [][4]float64{{0.52, 0, 1, 1}, {0, 0.52, 1, 1}, {0, 0, 0.09, 1}}
	for _, kind := range []string{"blur", "mosaic", "glow", "rgb", "glitch", "grain", "vignette", "shake", "pulse"} {
		for _, on := range []string{"", x} {
			a := map[string]any{"effect": kind, "startUs": Second, "durationUs": Second, "strength": 1, "mask": area}
			if on != "" {
				a["clipId"] = on
			}
			id := b.do("add_effect", a).ClipIDs[0]
			im := still(1.5)
			if kind != "vignette" { // 暗角中间本来就不变
				check(kind+on, im, base, [4]float64{0.12, 0.12, 0.48, 0.48}, outside)
			}
			if d := diff(still(2.5), func() image.Image { b.do("delete_clips", map[string]any{"clipIds": []string{id}}); return still(2.5) }(), 0, 0, 1, 1); d > 0.5 {
				t.Errorf("%s：时间外也变了（%.2f）", kind, d)
			}
		}
	}
	// 反选
	id := b.do("add_effect", map[string]any{"effect": "mosaic", "mask": map[string]any{"shape": "rect", "w": 0.4, "h": 0.4, "x": -0.4, "y": 0.4, "invert": true}}).ClipIDs[0]
	check("反选", still(1.5), base, [4]float64{0.55, 0.1, 0.95, 0.9}, [][4]float64{{0.12, 0.12, 0.48, 0.48}})
	b.do("delete_clips", map[string]any{"clipIds": []string{id}})
	// 附在缩小的片段上：区域跟着片段缩到左上角
	b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"transform": map[string]any{"scale": 0.5, "x": -0.5, "y": 0.5}}})
	small := still(1.5)
	b.do("add_effect", map[string]any{"effect": "blur", "clipId": x, "mask": area})
	check("跟着片段", still(1.5), small, [4]float64{0.06, 0.06, 0.24, 0.24}, [][4]float64{{0.27, 0, 1, 1}, {0, 0.27, 1, 1}})
	b.clip(x).FX = nil
	b.do("set_clip", map[string]any{"clipId": x, "patch": map[string]any{"transform": map[string]any{"scale": 1, "x": 0, "y": 0}}})
	// 滤镜条的强度
	id = b.do("add_effect", map[string]any{"effect": "filter", "look": "mono"}).ClipIDs[0]
	full := diff(still(1.5), base, 0, 0, 1, 1)
	b.do("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"grade": map[string]any{"intensity": 0.5}}})
	if half := diff(still(1.5), base, 0, 0, 1, 1); full < 10 || half < full*0.35 || half > full*0.65 {
		t.Errorf("滤镜强度 50%% 应约为一半：%.1f / %.1f", half, full)
	}
}

// 复合片段里外都能加特效；复制一份以后互不影响，里面附着的特效换了编号。
func TestFXInCompound(t *testing.T) {
	b, x, y := fxProject(t)
	in := b.do("add_effect", map[string]any{"effect": "blur", "clipId": x, "startUs": Second, "durationUs": 2 * Second}).ClipIDs[0]
	c := b.do("create_compound", map[string]any{"clipIds": []string{x, y}}).ClipIDs[0]
	b.do("trim_clip", map[string]any{"compoundId": c, "clipId": in, "side": "right", "toUs": 2 * Second})
	b.do("set_clip", map[string]any{"compoundId": c, "clipId": in, "patch": map[string]any{"strength": 0.9}})
	inside := func(id string) *Clip {
		_, _, f := b.p.inside(b.clip(id)).findFX(b.clip(id).Compound.Tracks[0].Clips[0].FX[0].ID, false)
		return f
	}
	if f := inside(c); f.ID != in || f.DurationUs != Second || fxLevel(f) != 0.9 {
		t.Fatalf("在里面改特效 %+v", f)
	}
	b.do("add_effect", map[string]any{"effect": "mosaic", "clipId": c, "mask": map[string]any{"shape": "circle"}})
	if plainOuter(b.clip(c)) {
		t.Fatal("外面加了特效就不能直接摊平")
	}
	n := b.do("duplicate_clip", map[string]any{"clipId": c}).ClipIDs[0]
	if inside(n).ID == in || b.clip(n).FX[0].ID == b.clip(c).FX[0].ID {
		t.Fatal("复制出来的特效要换编号")
	}
	b.do("delete_clips", map[string]any{"compoundId": c, "clipIds": []string{in}})
	if b.clip(c).Compound.Tracks[0].Clips[0].FX != nil || inside(n) == nil {
		t.Fatal("删一份不影响另一份")
	}
}

// 有透明处的画面加只改颜色的特效：要做足，不能只做九成；透明的地方照旧透明。
func TestFXFullOnAlpha(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	pic := filepath.Join(t.TempDir(), "a.png")
	synth(t, e, pic, "-f", "lavfi", "-i", "color=red@0:s=640x360,format=rgba,drawbox=x=160:y=90:w=320:h=180:color=orange@1:t=fill:replace=1", "-frames:v", "1")
	pr, _ := e.CreateProject("透明", "16:9")
	pr, _, _, err := e.ImportPaths(context.Background(), pr.ID, Actor{Kind: "ui"}, []string{pic})
	if err != nil {
		t.Fatal(err)
	}
	b := fxBench{t, pr}
	x := b.do("add_clip", map[string]any{"mediaId": pr.Media[0].ID}).ClipIDs[0]
	b.do("add_effect", map[string]any{"effect": "filter", "look": "mono", "clipId": x})
	raw, _, err := e.renderStill(context.Background(), b.p, Second)
	if err != nil {
		t.Fatal(err)
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	B := im.Bounds()
	r, g, bl, _ := im.At(B.Dx()/2, B.Dy()/2).RGBA()
	if hi, lo := max(r, g, bl)>>8, min(r, g, bl)>>8; hi-lo > 4 || lo < 100 {
		t.Errorf("黑白没做足：%d %d %d", r>>8, g>>8, bl>>8)
	}
	if r, g, bl, _ = im.At(B.Dx()/20, B.Dy()/20).RGBA(); max(r, g, bl)>>8 > 4 {
		t.Errorf("透明的地方变了：%d %d %d", r>>8, g>>8, bl>>8)
	}
}

// 复合片段里面的滤镜条只管里面：外面垫着的画面颜色不变。
func TestStripInsideCompoundStaysInside(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	pr, _ := e.CreateProject("里外", "16:9")
	b := fxBench{t, pr}
	b.do("add_solid", map[string]any{"durationUs": 2 * Second, "color": "#4060C0"})
	b.do("add_track", map[string]any{"kind": "video", "name": "上"})
	var up string
	for _, tr := range b.p.Tracks {
		if tr.Name == "上" {
			up = tr.ID
		}
	}
	s := b.do("add_solid", map[string]any{"trackId": up, "durationUs": 2 * Second, "color": "#FF8800"}).ClipIDs[0]
	b.do("set_clip", map[string]any{"clipId": s, "patch": map[string]any{"transform": map[string]any{"scale": 0.4}}})
	f := b.do("add_effect", map[string]any{"effect": "filter", "look": "mono", "startUs": 0, "durationUs": 2 * Second}).ClipIDs[0]
	for _, tr := range b.p.Tracks {
		if tr.Kind == "effect" { // 新的特效轨默认在画中画下面，挪到上面才管得到它
			b.do("move_track", map[string]any{"trackId": tr.ID, "aboveTrackId": up})
			break
		}
	}
	b.do("create_compound", map[string]any{"clipIds": []string{s, f}})
	raw, _, err := e.renderStill(context.Background(), b.p, Second)
	if err != nil {
		t.Fatal(err)
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	B := im.Bounds()
	at := func(x, y int) (int, int, int) {
		r, g, bl, _ := im.At(x, y).RGBA()
		return int(r >> 8), int(g >> 8), int(bl >> 8)
	}
	if r, g, bl := at(B.Dx()/2, B.Dy()/2); max(r, g, bl)-min(r, g, bl) > 6 {
		t.Errorf("里面没变黑白：%d %d %d", r, g, bl)
	}
	if r, _, bl := at(B.Dx()/20, B.Dy()/20); bl-r < 110 {
		t.Errorf("外面的蓝色被带着变了：%d %d", r, bl)
	}
}
