package cut

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// 关键帧与曲线变速的求值。界面 editor/anim.ts 是同一套算法，testdata/anim_vectors.json 让两边逐项对照。

var KeyframeProps = []string{"x", "y", "scale", "rotation", "opacity", "volume"}

func isKeyframeProp(p string) bool {
	if isMaskProp(p) {
		return true
	}
	for _, k := range KeyframeProps {
		if k == p {
			return true
		}
	}
	return false
}

func normEase(e string) string {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "in", "ease-in", "easein":
		return "in"
	case "out", "ease-out", "easeout":
		return "out"
	case "inout", "in-out", "ease-in-out", "easeinout", "smooth":
		return "inout"
	case "hold", "step", "constant":
		return "hold"
	}
	return "linear"
}

func easeK(e string, k float64) float64 {
	switch e {
	case "in":
		return k * k
	case "out":
		return 1 - (1-k)*(1-k)
	case "inout":
		if k < 0.5 {
			return 2 * k * k
		}
		return 1 - (-2*k+2)*(-2*k+2)/2
	case "hold":
		return 0
	}
	return k
}

func clampProp(prop string, v float64) float64 {
	switch prop {
	case "opacity":
		return math.Max(0, math.Min(1, v))
	case "scale":
		return math.Max(0, math.Min(20, v))
	case "volume":
		return math.Max(0, math.Min(4, v))
	case "x", "y":
		return math.Max(-10, math.Min(10, v))
	case "rotation":
		return math.Max(-3600, math.Min(3600, v))
	}
	return clampMaskProp(prop, v)
}

// propKeys 返回某个属性按时间排序的关键帧。
func propKeys(c *Clip, prop string) []Keyframe {
	var out []Keyframe
	for _, k := range c.Keyframes {
		if k.Property == prop {
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AtUs < out[j].AtUs })
	return out
}

func hasKeys(c *Clip, props ...string) bool {
	for _, k := range c.Keyframes {
		for _, p := range props {
			if k.Property == p {
				return true
			}
		}
	}
	return false
}

func baseValue(c *Clip, prop string) float64 {
	switch prop {
	case "x":
		return c.Transform.X
	case "y":
		return c.Transform.Y
	case "scale":
		return c.Transform.Scale
	case "rotation":
		return c.Transform.Rotation
	case "opacity":
		return c.Transform.Opacity
	case "volume":
		return c.Volume
	}
	return maskBase(c.Mask, prop)
}

func keysValue(keys []Keyframe, local int64) float64 {
	if local <= keys[0].AtUs {
		return keys[0].Value
	}
	last := keys[len(keys)-1]
	if local >= last.AtUs {
		return last.Value
	}
	for i := 0; i < len(keys)-1; i++ {
		a, b := keys[i], keys[i+1]
		if local < b.AtUs {
			if b.AtUs == a.AtUs {
				return b.Value
			}
			k := float64(local-a.AtUs) / float64(b.AtUs-a.AtUs)
			return a.Value + (b.Value-a.Value)*easeK(normEase(a.Ease), k)
		}
	}
	return last.Value
}

// AnimValue 是属性在片段内某一时刻（相对片段起点，微秒）的值：有关键帧按关键帧，否则为静态值。
func AnimValue(c *Clip, prop string, local int64) float64 {
	keys := propKeys(c, prop)
	if len(keys) == 0 {
		return baseValue(c, prop)
	}
	return keysValue(keys, local)
}

type bp struct{ t, v float64 } // 秒, 值

// keyBreakpoints 把关键帧展开为分段线性折线（缓动段按 12 段采样；hold 用同一时刻的两个点表示跳变）。
func keyBreakpoints(keys []Keyframe) []bp {
	const n = 12
	pts := []bp{{float64(keys[0].AtUs) / 1e6, keys[0].Value}}
	for i := 0; i < len(keys)-1; i++ {
		a, b := keys[i], keys[i+1]
		ta, tb := float64(a.AtUs)/1e6, float64(b.AtUs)/1e6
		switch e := normEase(a.Ease); {
		case tb <= ta:
			pts = append(pts, bp{tb, b.Value})
		case e == "hold":
			pts = append(pts, bp{tb, a.Value}, bp{tb, b.Value})
		case e == "linear":
			pts = append(pts, bp{tb, b.Value})
		default:
			for j := 1; j <= n; j++ {
				k := float64(j) / n
				pts = append(pts, bp{ta + (tb-ta)*k, a.Value + (b.Value-a.Value)*easeK(e, k)})
			}
		}
	}
	return pts
}

// pwlExpr 生成 FFmpeg 表达式：变量 v（片段内秒数）→ 属性值。用叠加形式避免深层嵌套：
// v0 + Σ 斜率·clip(v-tᵢ, 0, dᵢ) + Σ 跳变·gte(v, tᵢ)。scale 把值换算成像素等。
func pwlExpr(keys []Keyframe, v string, scale, offset float64) string {
	pts := keyBreakpoints(keys)
	var b strings.Builder
	b.WriteString(ff(pts[0].v*scale + offset))
	for i := 0; i < len(pts)-1; i++ {
		p, q := pts[i], pts[i+1]
		dv := (q.v - p.v) * scale
		if math.Abs(dv) < 1e-12 {
			continue
		}
		if q.t-p.t < 1e-9 {
			fmt.Fprintf(&b, "+%s*gte(%s,%s)", ff(dv), v, ff(p.t))
			continue
		}
		fmt.Fprintf(&b, "+%s*clip(%s-%s,0,%s)", ff(dv/(q.t-p.t)), v, ff(p.t), ff(q.t-p.t))
	}
	return b.String()
}

// propExpr：有关键帧时为表达式，否则为常数。
func propExpr(c *Clip, prop, v string, scale, offset float64) string {
	keys := propKeys(c, prop)
	if len(keys) == 0 {
		return ff(clampProp(prop, baseValue(c, prop))*scale + offset)
	}
	return "(" + pwlExpr(keys, v, scale, offset) + ")"
}

// ---------- 曲线变速 ----------

var RampPresets = map[string][]RampPoint{
	"montage":   {{0, 1.6}, {0.25, 0.6}, {0.5, 1.6}, {0.75, 0.6}, {1, 1.6}}, // 蒙太奇
	"hero":      {{0, 2}, {0.4, 0.3}, {0.6, 0.3}, {1, 2}},                   // 英雄时刻
	"bullet":    {{0, 1.5}, {0.3, 1.5}, {0.45, 0.2}, {0.75, 0.2}, {1, 1.5}}, // 子弹时间
	"jump":      {{0, 1}, {0.42, 1}, {0.5, 5}, {0.58, 1}, {1, 1}},           // 跳接
	"flash_in":  {{0, 5}, {0.3, 1}, {1, 1}},                                 // 闪进
	"flash_out": {{0, 1}, {0.7, 1}, {1, 5}},                                 // 闪出
}

const (
	minRampSpeed = 0.1
	maxRampSpeed = 10
	maxRampPts   = 16
)

// normRampPoints 规整曲线：排序、限制速度、补齐 t=0 与 t=1。无效返回 nil。
func normRampPoints(r *SpeedRamp) []RampPoint {
	if r == nil {
		return nil
	}
	var pts []RampPoint
	switch {
	case len(r.Points) > 0:
		pts = append(pts, r.Points...)
	case RampPresets[r.Preset] != nil:
		pts = append(pts, RampPresets[r.Preset]...)
	case r.StartSpeed > 0 && r.EndSpeed > 0:
		mid := r.MidSpeed
		if mid <= 0 {
			mid = (r.StartSpeed + r.EndSpeed) / 2
		}
		pts = []RampPoint{{0, r.StartSpeed}, {0.5, mid}, {1, r.EndSpeed}}
	default:
		return nil
	}
	var ok []RampPoint
	for _, p := range pts {
		if math.IsNaN(p.T) || math.IsNaN(p.Speed) || p.Speed <= 0 {
			continue
		}
		p.T = math.Max(0, math.Min(1, p.T))
		p.Speed = math.Max(minRampSpeed, math.Min(maxRampSpeed, p.Speed))
		ok = append(ok, p)
	}
	if len(ok) == 0 {
		return nil
	}
	sort.SliceStable(ok, func(i, j int) bool { return ok[i].T < ok[j].T })
	if ok[0].T > 0 {
		ok = append([]RampPoint{{0, ok[0].Speed}}, ok...)
	}
	if ok[len(ok)-1].T < 1 {
		ok = append(ok, RampPoint{1, ok[len(ok)-1].Speed})
	}
	if len(ok) > maxRampPts {
		ok = append(ok[:maxRampPts-1], ok[len(ok)-1])
	}
	return ok
}

func rampSpeedAt(pts []RampPoint, u float64) float64 {
	if u <= pts[0].T {
		return pts[0].Speed
	}
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if u < b.T {
			if b.T <= a.T {
				return b.Speed
			}
			return a.Speed + (b.Speed-a.Speed)*(u-a.T)/(b.T-a.T)
		}
	}
	return pts[len(pts)-1].Speed
}

// rampIntegral = ∫₀ᵘ speed(x) dx，u 超出 [0,1] 时两端按端点速度延伸。
func rampIntegral(pts []RampPoint, u float64) float64 {
	if u <= 0 {
		return u * pts[0].Speed
	}
	area := 0.0
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if u <= a.T {
			break
		}
		hi := math.Min(u, b.T)
		w := hi - a.T
		if w > 0 && b.T > a.T {
			sh := a.Speed + (b.Speed-a.Speed)*w/(b.T-a.T)
			area += (a.Speed + sh) / 2 * w
		}
	}
	if last := pts[len(pts)-1]; u > last.T {
		area += (u - last.T) * last.Speed
	}
	return area
}

func rampArea(pts []RampPoint) float64 { return rampIntegral(pts, 1) }

// rampSub 截取曲线 [a,b]（可超出 [0,1]）并重新归一到 [0,1]。
func rampSub(pts []RampPoint, a, b float64) []RampPoint {
	if b-a < 1e-9 {
		v := rampSpeedAt(pts, a)
		return []RampPoint{{0, v}, {1, v}}
	}
	out := []RampPoint{{0, rampSpeedAt(pts, a)}}
	for _, p := range pts {
		if p.T > a+1e-9 && p.T < b-1e-9 {
			out = append(out, RampPoint{(p.T - a) / (b - a), p.Speed})
		}
	}
	return append(out, RampPoint{1, rampSpeedAt(pts, b)})
}

// clipRamp 返回片段生效的曲线点（无曲线为 nil）。
func clipRamp(c *Clip) []RampPoint {
	if c.Ramp == nil {
		return nil
	}
	return normRampPoints(c.Ramp)
}

func constSpeed(c *Clip) float64 {
	if c.Speed <= 0 {
		return 1
	}
	return c.Speed
}

// srcOffset：片段内时间线位置 local（微秒，可超出片段）对应、自入点起的正向素材时长（微秒）。
func srcOffset(c *Clip, local float64) float64 {
	if pts := clipRamp(c); pts != nil && c.DurationUs > 0 {
		d := float64(c.DurationUs)
		return d * rampIntegral(pts, local/d)
	}
	return local * constSpeed(c)
}

// speedAt：片段内 local 处的瞬时速度。
func speedAt(c *Clip, local float64) float64 {
	if pts := clipRamp(c); pts != nil && c.DurationUs > 0 {
		return rampSpeedAt(pts, local/float64(c.DurationUs))
	}
	return constSpeed(c)
}

// srcAt：片段内 local 处对应的素材时间（微秒），已考虑倒放。
func srcAt(c *Clip, local float64) float64 {
	off := srcOffset(c, local)
	if c.Reversed {
		return float64(c.InUs) + float64(sourceSpan(c)) - off
	}
	return float64(c.InUs) + off
}

// rampInverseExpr 生成 setpts 表达式：x（自片段入点起的素材秒数）→ 片段内时间线秒数。
// 每段速度线性变化 v = vᵢ + k·w，素材 s = sᵢ + vᵢw + k w²/2，反解 w = 2(s-sᵢ)/(vᵢ+√(vᵢ²+2k(s-sᵢ)))（k=0 时同样成立）。
func rampInverseExpr(pts []RampPoint, durSec float64, x string) string {
	type seg struct{ t, s, v, k float64 }
	var segs []seg
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if b.T <= a.T {
			continue
		}
		ta, tb := a.T*durSec, b.T*durSec
		segs = append(segs, seg{ta, durSec * rampIntegral(pts, a.T), a.Speed, (b.Speed - a.Speed) / (tb - ta)})
	}
	last := pts[len(pts)-1]
	tail := seg{durSec, durSec * rampIntegral(pts, 1), last.Speed, 0}
	f := func(sg seg) string {
		d := fmt.Sprintf("(%s-%s)", x, ff(sg.s))
		if math.Abs(sg.k) < 1e-12 {
			return fmt.Sprintf("(%s+%s/%s)", ff(sg.t), d, ff(sg.v))
		}
		return fmt.Sprintf("(%s+2*%s/(%s+sqrt(max(0,%s+%s*%s))))", ff(sg.t), d, ff(sg.v), ff(sg.v*sg.v), ff(2*sg.k), d)
	}
	expr := f(tail)
	for i := len(segs) - 1; i >= 0; i-- {
		next := tail.s
		if i+1 < len(segs) {
			next = segs[i+1].s
		}
		expr = fmt.Sprintf("if(lt(%s,%s),%s,%s)", x, ff(next), f(segs[i]), expr)
	}
	return expr
}

// ---------- 片段被切开 / 裁剪时同步关键帧与曲线 ----------

// shiftKeys 把关键帧平移 -delta，并只保留 [0,dur] 内的帧以及两侧各一个相邻帧（保证插值不变）。
func shiftKeys(keys []Keyframe, delta, dur int64) []Keyframe {
	if len(keys) == 0 {
		return nil
	}
	byProp := map[string][]Keyframe{}
	var order []string
	for _, k := range keys {
		k.AtUs -= delta
		if _, ok := byProp[k.Property]; !ok {
			order = append(order, k.Property)
		}
		byProp[k.Property] = append(byProp[k.Property], k)
	}
	var out []Keyframe
	for _, p := range order {
		ks := byProp[p]
		sort.SliceStable(ks, func(i, j int) bool { return ks[i].AtUs < ks[j].AtUs })
		lo, hi := -1, -1
		for i, k := range ks {
			if k.AtUs < 0 {
				lo = i
			}
			if k.AtUs > dur && hi < 0 {
				hi = i
			}
		}
		for i, k := range ks {
			if (k.AtUs >= 0 && k.AtUs <= dur) || i == lo || i == hi {
				out = append(out, k)
			}
		}
	}
	return out
}

// retime 把片段改为原片段内 [l0, l1]（微秒，相对原起点，可超出原范围）这一段：
// 同步入点（含倒放）、时长、曲线与关键帧。调用方负责 StartUs。
func retime(c *Clip, l0, l1 int64) {
	pts := clipRamp(c)
	oldDur := float64(c.DurationUs)
	span := float64(sourceSpan(c))
	o0, o1 := srcOffset(c, float64(l0)), srcOffset(c, float64(l1))
	if (c.MediaID != "" || c.Compound != nil) && c.Kind != "image" && c.Kind != "freeze" { // 定格整段是同一帧
		if c.Reversed {
			c.InUs = int64(math.Round(float64(c.InUs) + span - o1))
		} else {
			c.InUs = int64(math.Round(float64(c.InUs) + o0))
		}
	}
	nd := l1 - l0
	if pts != nil && oldDur > 0 {
		sub := rampSub(pts, float64(l0)/oldDur, float64(l1)/oldDur)
		c.Ramp = &SpeedRamp{Points: sub}
		c.Speed = rampArea(sub)
	}
	c.Keyframes = shiftKeys(c.Keyframes, l0, nd)
	shiftFX(c, l0, nd)
	c.DurationUs = nd
}
