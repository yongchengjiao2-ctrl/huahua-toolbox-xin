package cut

import "math"

// 片段动画（入场 / 出场 / 组合）展开成关键帧。界面 editor/clipanim.ts 是同一套算法，
// testdata/anim_vectors.json 里带动画的片段让两边逐项对照。
//
// 约定：x 以画布半宽为单位（±2 = 完全移出画面），y 向上为正；缩放、透明度按片段静态值的倍数。
// 用户自己给某个属性打了关键帧时，动画不再改这个属性（以用户为准）。

var clipAnimIn = map[string]string{
	"": "", "fade_in": "渐显", "zoom_in": "放大", "zoom_out": "缩小", "slide_left": "向左滑入", "slide_right": "向右滑入",
	"slide_up": "向上滑入", "slide_down": "向下滑入", "rotate_in": "旋转进入", "pop": "弹入",
}
var clipAnimOut = map[string]string{
	"": "", "fade_out": "渐隐", "zoom_in": "放大消失", "zoom_out": "缩小消失", "slide_left": "向左滑出", "slide_right": "向右滑出",
	"slide_up": "向上滑出", "slide_down": "向下滑出", "rotate_out": "旋转消失",
}
var clipAnimCombo = map[string]string{
	"": "", "zoom_slow": "缓慢放大", "zoom_slow_out": "缓慢缩小", "pan_left": "镜头左移", "pan_right": "镜头右移", "swing": "左右摇摆", "float": "上下浮动",
}

type akey struct {
	at   int64
	v    float64
	ease string
}

// animKeys 返回动画生成的关键帧（不含用户关键帧）。
func animKeys(c *Clip) []Keyframe {
	a := c.Anim
	if a == nil || c.DurationUs <= 0 {
		return nil
	}
	D := c.DurationUs
	tr := c.Transform
	base := map[string]float64{"x": tr.X, "y": tr.Y, "scale": tr.Scale, "rotation": tr.Rotation, "opacity": tr.Opacity}
	gen := map[string][]akey{}
	add := func(prop string, ks ...akey) { gen[prop] = append(gen[prop], ks...) }

	if a.Combo != "" {
		S, X, Y, R := base["scale"], base["x"], base["y"], base["rotation"]
		switch a.Combo {
		case "zoom_slow":
			add("scale", akey{0, S, ""}, akey{D, S * 1.15, ""})
		case "zoom_slow_out":
			add("scale", akey{0, S * 1.15, ""}, akey{D, S, ""})
		case "pan_left", "pan_right":
			d := 0.15
			if a.Combo == "pan_right" {
				d = -d
			}
			add("scale", akey{0, S * 1.2, ""}, akey{D, S * 1.2, ""})
			add("x", akey{0, X + d, ""}, akey{D, X - d, ""})
		case "swing", "float":
			prop, amp, step := "rotation", 4.0, int64(Second/2)
			b := R
			if a.Combo == "float" {
				prop, amp, step, b = "y", 0.03, int64(Second*6/10), Y
			}
			sign := 1.0
			for at := int64(0); ; at += step {
				if at >= D {
					add(prop, akey{D, b + sign*amp, ""})
					break
				}
				add(prop, akey{at, b + sign*amp, "inout"})
				sign = -sign
			}
		}
	} else {
		in, out := a.InUs, a.OutUs
		if a.In == "" {
			in = 0
		}
		if a.Out == "" {
			out = 0
		}
		if in > D {
			in = D
		}
		if out > D-in {
			out = D - in
		}
		if a.In != "" && in > 0 {
			inKeys(a.In, in, base, add)
		}
		if a.Out != "" && out > 0 {
			outKeys(a.Out, D-out, D, base, add)
		}
	}
	var keys []Keyframe
	for _, prop := range []string{"x", "y", "scale", "rotation", "opacity"} {
		if len(gen[prop]) == 0 || hasKeys(c, prop) {
			continue
		}
		for _, k := range gen[prop] {
			keys = append(keys, Keyframe{AtUs: k.at, Property: prop, Value: clampProp(prop, k.v), Ease: k.ease})
		}
	}
	return keys
}

func inKeys(kind string, d int64, b map[string]float64, add func(string, ...akey)) {
	S, O, X, Y, R := b["scale"], b["opacity"], b["x"], b["y"], b["rotation"]
	fade := func() { add("opacity", akey{0, 0, "out"}, akey{d, O, ""}) }
	switch kind {
	case "fade_in":
		fade()
	case "zoom_in":
		add("scale", akey{0, S * 0.5, "out"}, akey{d, S, ""})
		fade()
	case "zoom_out":
		add("scale", akey{0, S * 1.5, "out"}, akey{d, S, ""})
		fade()
	case "slide_left":
		add("x", akey{0, X + 2, "out"}, akey{d, X, ""})
	case "slide_right":
		add("x", akey{0, X - 2, "out"}, akey{d, X, ""})
	case "slide_up":
		add("y", akey{0, Y - 2, "out"}, akey{d, Y, ""})
	case "slide_down":
		add("y", akey{0, Y + 2, "out"}, akey{d, Y, ""})
	case "rotate_in":
		add("rotation", akey{0, R - 180, "out"}, akey{d, R, ""})
		add("scale", akey{0, S * 0.3, "out"}, akey{d, S, ""})
		fade()
	case "pop":
		m := int64(math.Round(float64(d) * 0.7))
		add("scale", akey{0, 0, "out"}, akey{m, S * 1.12, "inout"}, akey{d, S, ""})
	}
}

func outKeys(kind string, a, D int64, b map[string]float64, add func(string, ...akey)) {
	S, O, X, Y, R := b["scale"], b["opacity"], b["x"], b["y"], b["rotation"]
	fade := func() { add("opacity", akey{a, O, "in"}, akey{D, 0, ""}) }
	switch kind {
	case "fade_out":
		fade()
	case "zoom_in":
		add("scale", akey{a, S, "in"}, akey{D, S * 1.5, ""})
		fade()
	case "zoom_out":
		add("scale", akey{a, S, "in"}, akey{D, S * 0.5, ""})
		fade()
	case "slide_left":
		add("x", akey{a, X, "in"}, akey{D, X - 2, ""})
	case "slide_right":
		add("x", akey{a, X, "in"}, akey{D, X + 2, ""})
	case "slide_up":
		add("y", akey{a, Y, "in"}, akey{D, Y + 2, ""})
	case "slide_down":
		add("y", akey{a, Y, "in"}, akey{D, Y - 2, ""})
	case "rotate_out":
		add("rotation", akey{a, R, "in"}, akey{D, R + 180, ""})
		add("scale", akey{a, S, "in"}, akey{D, S * 0.3, ""})
		fade()
	}
}

// withAnim 返回把动画展开进关键帧后的片段副本（没有动画时原样返回）。只用于求值和导出，不写回草稿。
func withAnim(c *Clip) *Clip {
	ks := animKeys(c)
	if len(ks) == 0 {
		return c
	}
	cp := *c
	cp.Keyframes = append(append([]Keyframe{}, c.Keyframes...), ks...)
	return &cp
}
