package cut

import (
	"fmt"
	"math"
	"os"
	"strings"
)

// 特效进成片：和预览 editor/fx/draw.ts 逐项对应。所有大小都按画布高度算，预览和成片分辨率不同也一致。

// fxChain 是一种特效的滤镜。w×h 是要处理的画面，H 是画布高，segT 是这一路第一帧的全局秒数；
// when 是生效的时间条件，能写的滤镜写上，时间之外不白算。
func fxChain(f *Clip, spec *RenderSpec, caps *ffCaps, w, h int, segT float64, when string) []string {
	H, k := float64(spec.H), fxLevel(f)/0.5
	has := func(n string) bool { return caps == nil || caps.Filters[n] }
	on := ""
	if when != "" {
		on = ":enable='" + when + "'"
	}
	gt := fmt.Sprintf("((in-1)/%d+%s)", spec.FPS, ff(segT)) // perspective 的 in 从 1 开始
	kind := fxKind(f)
	if k <= 0 && kind != fxFilter && kind != fxAdjust {
		return nil
	}
	switch kind {
	case "blur":
		return []string{fmt.Sprintf("gblur=sigma=%s:steps=3%s", ff(H/60*k*k), on)}
	case "mosaic":
		cols, rows := mosaicGrid(w, h, H, k)
		return []string{fmt.Sprintf("scale=%d:%d:flags=area", cols, rows), fmt.Sprintf("scale=%d:%d:flags=neighbor", w, h)}
	case "glow":
		return cssFilters([]cssOp{{"brightness", 1 + 0.08*k}, {"contrast", 1 + 0.05*k}, {"saturate", 1 + 0.3*k}}, nil, "")
	case "rgb", "glitch":
		var out []string
		d := math.Max(3, H/180) * k
		noise := 18 * k
		if kind == "glitch" {
			d *= 2
		}
		if n := int(math.Round(d)); n > 0 && has("rgbashift") {
			out = append(out, fmt.Sprintf("rgbashift=rh=%d:bh=%d%s", -n, n, on))
		}
		if n := int(math.Round(noise)); kind == "glitch" && n > 0 {
			out = append(out, fmt.Sprintf("noise=alls=%d:allf=t+u%s", n, on))
		}
		return out
	case "grain":
		if n := int(math.Round(20 * k)); n > 0 {
			return []string{fmt.Sprintf("noise=alls=%d:allf=t+u%s", n, on)}
		}
	case "vignette":
		return []string{fmt.Sprintf("format=rgb24,vignette=angle=%s%s", ff(fxVignette(k)), on)} // 在 YUV 上做会偏暗
	case "shake":
		// 抖动：放大一点，再左右上下晃动
		m := ff(0.06 * k)
		return zoomWindow("(1-"+m+")", fmt.Sprintf("sin(%s*37)", gt), fmt.Sprintf("cos(%s*29)", gt))
	case "pulse":
		// 心跳：每秒一次轻微放大
		return zoomWindow(fmt.Sprintf("(1/(1+%s*abs(sin(PI*%s))))", ff(0.05*k), gt), "0", "0")
	case fxFilter, fxAdjust:
		return lookFilters(cssFilters(stripOps(f.Grade), f.Grade, spec.WorkDir), f.Grade, spec, caps)
	}
	return nil
}

// zoomWindow 把画面中间 part 倍大小的一块铺满，ox、oy 是 -1..1 的偏移。用 perspective 做，逐帧变化时不会一格一格地跳。
func zoomWindow(part, ox, oy string) []string {
	l, t := fmt.Sprintf("(W*(1-%s)/2*(1+%s))", part, ox), fmt.Sprintf("(H*(1-%s)/2*(1+%s))", part, oy)
	r, b := fmt.Sprintf("(%s+W*%s)", l, part), fmt.Sprintf("(%s+H*%s)", t, part)
	return []string{fe(fmt.Sprintf("perspective=x0=%s:y0=%s:x1=%s:y1=%s:x2=%s:y2=%s:x3=%s:y3=%s:sense=source:eval=frame:interpolation=linear", l, t, r, t, l, b, r, b))}
}

// mosaicGrid：马赛克横竖各多少格。按格数算，不按像素算，预览和各种导出分辨率的格子才对得上。
func mosaicGrid(w, h int, H, k float64) (cols, rows int) {
	block := H / 24 * k
	return max(1, int(math.Round(float64(w)/block))), max(1, int(math.Round(float64(h)/block)))
}

// fxVignette 暗角的角度，k = 1 时是 45°。
func fxVignette(k float64) float64 { return math.Pi / 4 * math.Pow(k, 0.75) }

// lookFilters 在调色 chain 后面接上锐化、暗角。
func lookFilters(chain []string, g *Grade, spec *RenderSpec, caps *ffCaps) []string {
	if g == nil {
		return chain
	}
	if g.Sharpen > 0 && caps.Filters["unsharp"] {
		chain = append(chain, fmt.Sprintf("unsharp=5:5:%s", ff(g.Sharpen*1.5)), "format=rgba")
	}
	if g.Vignette > 0 && caps.Filters["vignette"] {
		chain = append(chain, fmt.Sprintf("vignette=angle=%s", ff(vignetteAngle(g.Vignette))), "format=rgba")
	}
	return chain
}

// fxSpatial：会把画面挪动、混合的特效，透明度要跟着一起变；其余只改颜色，透明的地方照旧透明。
func fxSpatial(kind string) bool {
	return kind == "blur" || kind == "mosaic" || kind == "shake" || kind == "pulse"
}

// applyFX 把特效做在 in 这一路画面上，返回新的一路。这一路共 total 帧，特效从第 a 帧到第 b 帧生效（可以超出这一路）；
// segT 是第一帧的全局秒数。see 为真表示画面有透明的地方：只改颜色的特效不动透明度，会挪动画面的连透明度一起算。
func applyFX(g *graph, spec *RenderSpec, caps *ffCaps, in string, f *Clip, w, h int, a, b, total int64, segT float64, see bool) string {
	first := max(0, -a) // 从特效自己的第几帧开始画
	a, b = max(0, a), min(b, total)
	if b <= a {
		return in
	}
	fps := float64(spec.FPS)
	whole, when := a == 0 && b == total, ""
	if !whole {
		when = fmt.Sprintf("between(t,%s,%s)", ff((float64(a)-0.5)/fps), ff((float64(b)-0.5)/fps)) // 取两帧中间，从哪一帧开始画都不会多一帧少一帧
	}
	chain := fxChain(f, spec, caps, w, h, segT, when)
	if len(chain) == 0 {
		return in
	}
	out := g.lbl("fo")
	do := strings.Join(chain, ",")
	planes, end := 7, "format=rgba"
	if see && fxSpatial(fxKind(f)) { // 先乘上透明度再算，边上才不会发黑
		planes, end = 15, "unpremultiply=inplace=1,format=rgba"
		p := g.lbl("fp")
		g.add(fmt.Sprintf("[%s]format=gbrap,premultiply=inplace=1[%s]", in, p))
		in = p
		if f.Mask == nil && whole {
			g.add(fmt.Sprintf("[%s]%s,format=gbrap,%s[%s]", in, do, end, out))
			return out
		}
	}
	if f.Mask == nil && whole && !see {
		g.add(fmt.Sprintf("[%s]%s,format=rgba[%s]", in, do, out))
		return out
	}
	enable := ""
	if when != "" {
		enable = ":enable='" + when + "'"
	}
	s1, s2, e := g.lbl("fa"), g.lbl("fb"), g.lbl("fe")
	g.add(fmt.Sprintf("[%s]split[%s][%s]", in, s1, s2))
	if f.Mask == nil && !see {
		g.add(fmt.Sprintf("[%s]%s,format=rgba[%s]", s2, do, e))
		g.add(fmt.Sprintf("[%s][%s]overlay=0:0:format=rgb%s[%s]", s1, e, enable, out))
		return out
	}
	var m string
	if f.Mask == nil {
		m = g.lbl("mk")
		g.add(fmt.Sprintf("color=c=white:s=%dx%d:r=%d,trim=end_frame=1,tpad=stop_mode=clone:stop=%d,format=gray,lut=c0=255[%s]", w, h, spec.FPS, total-1, m))
	} else {
		m = maskStream(g, spec, f, w, h, first, b-a, a, total)
	}
	base, over, mask := g.lbl("fa"), g.lbl("fb"), g.lbl("mm")
	g.add(fmt.Sprintf("[%s]format=gbrap[%s]", s1, base))
	g.add(fmt.Sprintf("[%s]%s,format=gbrap[%s]", s2, do, over))
	g.add(fmt.Sprintf("[%s]mergeplanes=0x00000000:gbrap[%s]", m, mask)) // 灰度原样铺到每个通道，不经过颜色换算
	g.add(fmt.Sprintf("[%s][%s][%s]maskedmerge=planes=%d%s,%s[%s]", base, over, mask, planes, enable, end, out))
	return out
}

// maskStream 画出 c 的蒙版，变成一路灰度画面：第 pre 帧起是 c 自己的第 from 帧，共 n 帧，前后用首尾两张补到 total 帧。
func maskStream(g *graph, spec *RenderSpec, c *Clip, w, h int, from, n, pre, total int64) string {
	path := maskFile(spec.WorkDir, c.ID, from)
	lead, tail, k, err := writeMask(spec.ctx, path, c, w, h, from, n, spec.FPS)
	if err != nil {
		_ = os.Remove(path) // 文件不在，FFmpeg 会报错停下，不会悄悄导出没有蒙版的画面
	}
	lead += pre
	tail += total - pre - n
	mask := g.lbl("mk")
	load := []string{fmt.Sprintf("movie=filename=%s:f=png_pipe", fq(path)), fmt.Sprintf("settb=1/%d", spec.FPS), "setpts=N"}
	if lead > 0 || tail > 0 {
		load = append(load, fmt.Sprintf("tpad=start_mode=clone:start=%d:stop_mode=clone:stop=%d", lead, tail))
	}
	load = append(load, "format=gray")
	if k > 1 {
		load = append(load, fmt.Sprintf("scale=%d:%d:flags=bilinear", w, h))
	}
	g.add(strings.Join(load, ",") + "[" + mask + "]")
	return mask
}

// clipFX 把附在片段上的特效依次做在片段画面上（蒙版、位置、缩放、旋转之前）。画面 w×h，从片段第 from 帧起画 n 帧。
func clipFX(g *graph, spec *RenderSpec, caps *ffCaps, v *visClip, chain []string, w, h int, from, n int64) []string {
	c := v.clip
	f0 := frameOf(c.StartUs, spec.FPS)
	cur := ""
	for _, f := range c.FX {
		s, e := fxSpan(c, f)
		if e <= s {
			continue
		}
		abs := fxAbs(c, f)
		a, b := frameOf(abs.StartUs, spec.FPS)-f0, frameOf(abs.EndUs(), spec.FPS)-f0
		if e >= c.DurationUs {
			b += frameOf(c.EndUs()+v.tail, spec.FPS) - frameOf(c.EndUs(), spec.FPS) // 垫在下一段转场底下的也带着特效
		}
		if b <= from || a >= from+n {
			continue
		}
		if cur == "" {
			cur = g.lbl("fp")
			g.add(strings.Join(chain, ",") + "[" + cur + "]")
		}
		cur = applyFX(g, spec, caps, cur, abs, w, h, a-from, b-from, n, float64(f0+from)/float64(spec.FPS), v.info.Alpha)
	}
	if cur == "" {
		return chain
	}
	return []string{fmt.Sprintf("[%s]null", cur)}
}
