package cut

import (
	"math"
	"slices"
	"sort"
)

// 剪映草稿换帧率、换画面比例。剪映自己会渲染，所以这里只换算数字：时间点对齐到新的帧，片段的位置和缩放换到新画布上。

type jyShape struct {
	fps   int
	frame *reframe // nil = 画布不变
}

// regrid 返回换成新帧率的副本：画面、文字、特效的起止、关键帧、转场、标记都落在新的帧上，紧挨着的仍然紧挨着。
// 片段挪动不到半帧时，入点跟着挪同样多，画面和声音的内容仍在原来的时刻；速度不变。纯声音的片段不用对齐到帧，原样保留。
func regrid(p *Project, fps int) *Project {
	out := cloneProject(p)
	out.FPS = fps
	snap := func(us int64) int64 { return frameUs(frameOf(us, fps), fps) }
	keys := func(ks []Keyframe, start int64) {
		for i := range ks {
			ks[i].AtUs = snap(start+ks[i].AtUs) - start
		}
	}
	for _, t := range out.Tracks {
		if t.Kind == TrackAudio {
			continue
		}
		kept := t.Clips[:0]
		for _, c := range t.Clips {
			s, e := snap(c.StartUs), snap(c.EndUs())
			if e <= s { // 不到半帧，新帧率里显示不出来
				continue
			}
			n := *withAnim(c)
			n.Anim = nil
			c = &n
			if s != c.StartUs || e != c.EndUs() {
				retime(c, s-c.StartUs, e-c.StartUs)
				if c.MediaID != "" || c.Compound != nil {
					end := int64(math.MaxInt64)
					if m := out.FindMedia(c.MediaID); m != nil && m.Kind != "image" && m.DurationUs > 0 {
						end = m.DurationUs
					}
					c.InUs = max(0, min(c.InUs, end-sourceSpan(c)))
				}
				c.StartUs = s
			}
			keys(c.Keyframes, c.StartUs)
			for _, f := range c.FX {
				if !fxWhole(f) {
					a := c.StartUs + f.StartUs
					f.DurationUs = max(frameUs(1, fps), snap(a+f.DurationUs)-snap(a))
					f.StartUs = snap(a) - c.StartUs
				}
				keys(f.Keyframes, c.StartUs+f.StartUs)
			}
			if tr := c.Transition; tr != nil && tr.DurationUs > 0 {
				c.Transition = &Transition{Kind: tr.Kind, DurationUs: frameUs(max(1, frameOf(tr.DurationUs, fps)), fps)}
			}
			kept = append(kept, c)
		}
		t.Clips = kept
	}
	for _, m := range out.Markers {
		m.AtUs = snap(m.AtUs)
	}
	sort.SliceStable(out.Markers, func(i, j int) bool { return out.Markers[i].AtUs < out.Markers[j].AtUs })
	return out
}

// reframe 把草稿换到新画布上。画面片段之间的相对位置不变，文字重新摆放。
func (w *jyWriter) reframe(infos func(string) (*srcInfo, error)) error {
	f, old := w.shape.frame, w.p
	p, long := reframeText(old, f.W, f.H)
	if long > 0 {
		w.note(longTextNote(long))
	}
	p.Width, p.Height = f.W, f.H
	w.solids = map[string][2]int{}
	pw, ph := float64(old.Width), float64(old.Height)
	k := float64(f.SW) / pw
	for ti, t := range p.Tracks {
		if t.Kind != TrackVideo {
			continue
		}
		n := *t
		n.Clips = slices.Clone(t.Clips)
		for i, c := range n.Clips {
			sw, sh := pw, ph
			if c.Kind != "solid" {
				m := old.FindMedia(c.MediaID)
				if m == nil {
					continue
				}
				info, err := infos(m.Path)
				if err != nil {
					return err
				}
				if info.W <= 0 || info.H <= 0 {
					continue
				}
				sw, sh = float64(info.W), float64(info.H)
				if cr := c.Crop; cr != nil {
					sw, sh = sw*(1-cr.L-cr.R), sh*(1-cr.T-cr.B)
				}
			}
			q := *withAnim(c)
			q.Anim = nil
			q.Keyframes = slices.Clone(q.Keyframes)
			if !f.crop {
				sw, sh = w.trimToPicture(&q, sw, sh, pw, ph)
				if bg := q.Background; t.Main && f.blur && bg == nil && q.Kind != "solid" {
					q.Background = &Background{Kind: "blur", Blur: 0.5}
					w.note("模糊背景写成了剪映主轨片段的「背景填充 → 模糊」，模糊程度和 MP4 会有差别，主轨空着的地方是黑色")
				} else if bg != nil && !f.blur {
					w.note("有片段自带背景填充，在剪映里会铺满整个画布，上下或左右的留白处也会有")
				}
			}
			if q.Kind == "solid" {
				w.solids[q.ID] = [2]int{even(sw), even(sh)}
			}
			// 同样的素材在新旧画布上「缩放 1」对应的大小不同，补上这个差
			r := k * math.Min(pw/sw, ph/sh) / math.Min(float64(f.W)/sw, float64(f.H)/sh)
			for prop, v := range map[string]float64{"x": pw * k / float64(f.W), "y": ph * k / float64(f.H), "scale": r} {
				for j := range q.Keyframes {
					if q.Keyframes[j].Property == prop {
						q.Keyframes[j].Value *= v
					}
				}
			}
			q.Transform.X *= pw * k / float64(f.W)
			q.Transform.Y *= ph * k / float64(f.H)
			if q.Transform.Scale <= 0 {
				q.Transform.Scale = 1
			}
			q.Transform.Scale *= r
			n.Clips[i] = &q
		}
		p.Tracks[ti] = &n
	}
	w.p = p
	return nil
}

// trimToPicture 完整显示时，把伸出原画面的部分裁掉，不然在剪映里会露到留白处。返回裁完的素材大小。
func (w *jyWriter) trimToPicture(c *Clip, sw, sh, pw, ph float64) (float64, float64) {
	tr := &c.Transform
	s := tr.Scale
	if s <= 0 {
		s = 1
	}
	px := math.Min(pw/sw, ph/sh) * s // 素材一个像素在画布上多大
	hw, hh := sw*px/pw, sh*px/ph
	moving := hasKeys(c, "x", "y", "scale", "rotation")
	spill := func(x, y, hw, hh float64) bool { return math.Abs(x)+hw > 1.002 || math.Abs(y)+hh > 1.002 }
	if moving || math.Abs(tr.Rotation) > 0.01 {
		out := false
		for i := int64(0); i <= 20 && !out; i++ {
			at := c.DurationUs * i / 20
			a, g := AnimValue(c, "rotation", at)*math.Pi/180, AnimValue(c, "scale", at)/s
			cs, sn := math.Abs(math.Cos(a)), math.Abs(math.Sin(a))
			out = spill(AnimValue(c, "x", at), AnimValue(c, "y", at), (hw*cs+hh*ph/pw*sn)*g, (hh*cs+hw*pw/ph*sn)*g)
		}
		if out {
			w.note("有旋转或带位移、缩放动画的片段伸到了原画面外，在剪映里会露到留白处，可在剪映里加蒙版遮住")
		}
		return sw, sh
	}
	if !spill(tr.X, tr.Y, hw, hh) {
		return sw, sh
	}
	l, r := math.Max(tr.X-hw, -1), math.Min(tr.X+hw, 1)
	b, t := math.Max(tr.Y-hh, -1), math.Min(tr.Y+hh, 1)
	if r-l < 1e-3 || t-b < 1e-3 { // 整个都在画面外
		tr.Opacity = 0
		c.Keyframes = slices.DeleteFunc(c.Keyframes, func(k Keyframe) bool { return k.Property == "opacity" })
		return sw, sh
	}
	if c.Mask != nil {
		w.note("带蒙版的片段伸到了原画面外，在剪映里会露到留白处，请在剪映里核对")
		return sw, sh
	}
	cut := Crop{L: (l - (tr.X - hw)) / (2 * hw), R: (tr.X + hw - r) / (2 * hw), T: (tr.Y + hh - t) / (2 * hh), B: (b - (tr.Y - hh)) / (2 * hh)}
	if tr.FlipX {
		cut.L, cut.R = cut.R, cut.L
	}
	if tr.FlipY {
		cut.T, cut.B = cut.B, cut.T
	}
	if c.Kind != "solid" {
		o := Crop{}
		if c.Crop != nil {
			o = *c.Crop
		}
		kw, kh := 1-o.L-o.R, 1-o.T-o.B
		c.Crop = &Crop{L: o.L + cut.L*kw, R: o.R + cut.R*kw, T: o.T + cut.T*kh, B: o.B + cut.B*kh}
	}
	nw, nh := sw*(1-cut.L-cut.R), sh*(1-cut.T-cut.B)
	tr.X, tr.Y, tr.Scale = (l+r)/2, (b+t)/2, px/math.Min(pw/nw, ph/nh)
	return nw, nh
}
