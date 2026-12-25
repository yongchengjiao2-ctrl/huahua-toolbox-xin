package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// 特效有两种放法：
//   - 放在特效轨上：一段 kind = effect 的片段，作用于它下面的整幅画面；
//   - 附在一个片段上：同样的结构放在片段的 fx 里，只作用于这一段画面，跟着片段移动、裁剪、分割、复制。
// 附着的特效 startUs 相对片段起点；startUs 和 durationUs 都是 0 表示从头到尾，片段变长它也跟着变长。
// 范围可以超出片段，只有落在片段里的部分生效，所以裁短再拉长时范围还在。
// 区域用 mask 表示，和蒙版同一套几何、关键帧；特效轨上相对整幅画面，附着时相对片段画面。
// 滤镜条、调节条也是特效：effects 为 filter、adjust，参数在 grade 里。

const (
	fxFilter = "filter"
	fxAdjust = "adjust"
	fxMin    = Second / 10
	trPrefix = "tr:" // 界面和删除、修剪操作里用「tr:片段编号」指这个片段的入场转场
	fxPrefix = "fx:" // 「fx:片段编号:特效名」指写在 effects 列表里的片段特效
)

// fxLevel 是特效的强弱 0..1，没设过是 0.5。
func fxLevel(c *Clip) float64 {
	if c.Strength == nil {
		return 0.5
	}
	return math.Max(0, math.Min(1, *c.Strength))
}

func fxKind(c *Clip) string {
	if len(c.Effects) == 0 {
		return ""
	}
	return c.Effects[0]
}

func newFX(kind, look string, grade *Grade) (*Clip, error) {
	name, ok := EffectNames[kind]
	if !ok {
		return nil, fmt.Errorf("没有这个特效：%s", kind)
	}
	c := &Clip{ID: newID("c"), Kind: "effect", Name: name, Effects: []string{kind}, Speed: 1, Volume: 1, Transform: defaultTransform()}
	if kind == fxFilter || kind == fxAdjust {
		g := Grade{Intensity: 1}
		if grade != nil {
			g = *grade
		}
		if look != "" {
			g.Look = look
		}
		if kind == fxFilter {
			if lookNames[g.Look] == "" {
				return nil, fmt.Errorf("没有这个滤镜：%s", firstNonEmpty(g.Look, "（没写 look）"))
			}
			c.Name = lookNames[g.Look]
		}
		c.Grade = &g
	}
	return c, nil
}

// canFX：这种片段能不能附特效。
func canFX(t *Track, c *Clip) bool {
	return t.Kind == TrackVideo && c.Kind != "effect" && (canMask(c) || c.Kind == "compound")
}

func fxWhole(f *Clip) bool { return f.DurationUs <= 0 }

// fxSpan 是附着的特效在片段里生效的范围；b <= a 表示已经不在片段里。
func fxSpan(host, f *Clip) (a, b int64) {
	if fxWhole(f) {
		return 0, host.DurationUs
	}
	return max(0, f.StartUs), min(host.DurationUs, f.EndUs())
}

// renewFX 复制出来的一份：附着的特效换新编号。
func renewFX(c *Clip) {
	for _, f := range c.FX {
		f.ID = newID("c")
	}
}

// fxAbs 把附着的特效写成时间线上的一段：时间是时间线时间，关键帧相对它的起点。
func fxAbs(host, f *Clip) *Clip {
	a, b := fxSpan(host, f)
	n := *f
	n.Keyframes = shiftKeys(slices.Clone(f.Keyframes), a-f.StartUs, max(0, b-a))
	n.StartUs, n.DurationUs = host.StartUs+a, max(0, b-a)
	return &n
}

// fxSettle 把范围写实成现在看得见的样子，再改它的起止和关键帧。
func fxSettle(host, f *Clip) {
	if fxWhole(f) {
		return
	}
	n := fxAbs(host, f)
	f.StartUs, f.DurationUs, f.Keyframes = n.StartUs-host.StartUs, n.DurationUs, n.Keyframes
}

// fxPut 设定附着特效的范围；正好从头到尾时记成整段。
func fxPut(host, f *Clip, a, b int64) {
	if a <= joinSlack && b >= host.DurationUs-joinSlack {
		f.Keyframes = shiftKeys(f.Keyframes, -a, host.DurationUs)
		f.StartUs, f.DurationUs = 0, 0
		return
	}
	f.StartUs, f.DurationUs = a, b-a
}

// shiftFX：片段改为原来的 [l0, l0+dur] 这一段时，附着的特效跟着内容走。
func shiftFX(c *Clip, l0, dur int64) {
	for _, f := range c.FX {
		if fxWhole(f) {
			f.Keyframes = shiftKeys(f.Keyframes, l0, dur)
		} else {
			f.StartUs -= l0
		}
	}
}

func scaleFX(c *Clip, k float64) {
	at := func(v *int64) { *v = int64(math.Round(float64(*v) * k)) }
	for _, f := range c.FX {
		if !fxWhole(f) {
			at(&f.StartUs)
			at(&f.DurationUs)
			f.DurationUs = max(1, f.DurationUs)
		}
		for i := range f.Keyframes {
			at(&f.Keyframes[i].AtUs)
		}
	}
}

// dropHiddenFX 去掉已经完全不在片段里的。
func dropHiddenFX(c *Clip) {
	c.FX = slices.DeleteFunc(c.FX, func(f *Clip) bool { a, b := fxSpan(c, f); return b <= a })
	if len(c.FX) == 0 {
		c.FX = nil
	}
}

// oldFXLevel：写在 effects 列表里的片段特效，换成可调的以后，用多大的强弱最接近原来的样子。
var oldFXLevel = map[string]float64{"blur": 0.387, "rgb": 0.375, "glitch": 0.375, "grain": 0.3, "pulse": 0.4}

// findFX 按编号找附着的特效。写在 effects 列表里的也找得到，open 为真时换成可调的一份再返回。
func (p *Project) findFX(id string, open bool) (*Track, *Clip, *Clip) {
	if id == "" {
		return nil, nil, nil
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			for _, f := range c.FX {
				if f.ID == id {
					if open {
						fxSettle(c, f)
					}
					return t, c, f
				}
			}
		}
	}
	rest, ok := strings.CutPrefix(id, fxPrefix)
	if !ok {
		return nil, nil, nil
	}
	hostID, name, _ := strings.Cut(rest, ":")
	t, _, c := p.FindClip(hostID)
	if c == nil || !canFX(t, c) || !slices.Contains(c.Effects, name) {
		return nil, nil, nil
	}
	f, err := newFX(name, "", nil)
	if err != nil {
		return nil, nil, nil
	}
	f.ID = id
	if v := oldFXLevel[name]; v > 0 {
		f.Strength = &v
	}
	if open {
		c.Effects = slices.DeleteFunc(c.Effects, func(e string) bool { return e == name })
		c.FX = append(c.FX, f)
	}
	return t, c, f
}

// findTransition：「tr:片段编号」指的那个转场。
func (p *Project) findTransition(id string) (*Track, *Clip) {
	hostID, ok := strings.CutPrefix(id, trPrefix)
	if !ok {
		return nil, nil
	}
	t, _, c := p.FindClip(hostID)
	if c == nil || c.Transition == nil {
		return nil, nil
	}
	return t, c
}

// locate 按编号找片段、附着的特效或转场，返回所在轨道和时间线上的范围；没有返回 nil。
func (p *Project) locate(id string) (*Track, *Clip) {
	if t, _, c := p.FindClip(id); c != nil {
		return t, c
	}
	if t, host, f := p.findFX(id, false); f != nil {
		return t, fxAbs(host, f)
	}
	if t, host := p.findTransition(id); host != nil {
		return t, &Clip{ID: id, Kind: "transition", StartUs: host.StartUs, DurationUs: min(host.Transition.DurationUs, host.DurationUs)}
	}
	return nil, nil
}

// loneFX 把附着的特效当成特效轨上的一段（复制、粘贴用），区域换算到整幅画面。
func loneFX(p *Project, id string) (*Track, *Clip) {
	_, host, f := p.findFX(id, false)
	if f == nil {
		return nil, nil
	}
	n := cloneClip(fxAbs(host, f))
	moveArea(p, n, host, nil)
	return defaultTrackFor(p, "effect"), n
}

// openClip 找要修改的片段或附着的特效。
func (p *Project) openClip(id string) (*Track, *Clip) {
	if t, _, c := p.FindClip(id); c != nil {
		return t, c
	}
	t, _, f := p.findFX(id, true)
	return t, f
}

// normalizeFX 收拾一段特效的参数。
func normalizeFX(f *Clip) error {
	if len(f.Effects) == 0 {
		return errors.New("特效要写明 effects")
	}
	f.Effects = f.Effects[:1]
	if _, ok := EffectNames[f.Effects[0]]; !ok {
		return fmt.Errorf("没有这个特效：%s", f.Effects[0])
	}
	if f.Strength != nil {
		v := fxLevel(f)
		f.Strength = &v
	}
	if m := f.Mask; m != nil {
		if maskNames[m.Shape] == "" {
			return errors.New("区域形状要填 rect（矩形）或 circle（圆形）")
		}
		normalizeMask(m)
	}
	if k := f.Effects[0]; k == fxFilter || k == fxAdjust {
		if f.Grade == nil {
			f.Grade = &Grade{Intensity: 1}
		}
		normalizeTone(f.Grade)
	} else {
		f.Grade = nil
	}
	f.FX, f.Transition, f.Anim, f.Ramp = nil, nil, nil, nil
	return nil
}

// normalizeAttached 收拾 set_clip 整体写入的 fx 列表。
func normalizeAttached(t *Track, c *Clip) error {
	c.FX = slices.DeleteFunc(c.FX, func(f *Clip) bool { return f == nil })
	if len(c.FX) == 0 {
		c.FX = nil
		return nil
	}
	if !canFX(t, c) {
		return errors.New("只有画面片段可以加特效")
	}
	seen := map[string]bool{}
	for _, f := range c.FX {
		if err := normalizeFX(f); err != nil {
			return err
		}
		if f.ID == "" || seen[f.ID] {
			f.ID = newID("c")
		}
		seen[f.ID] = true
		f.Kind, f.Speed, f.Volume, f.Transform = "effect", 1, 1, defaultTransform()
		f.Name = firstNonEmpty(f.Name, EffectNames[f.Effects[0]])
		if f.DurationUs <= 0 {
			f.StartUs, f.DurationUs = 0, 0
		}
		f.Keyframes = cleanKeys(f.Keyframes)
	}
	return nil
}

// ---------- 操作 ----------

// opAddEffect：不给 clipId 时放在特效轨上，作用于它下面的全部画面；给了就附在那个片段上，不写时间 = 整段。
func opAddEffect(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Effect     string          `json:"effect"`
		TrackID    string          `json:"trackId"`
		ClipID     string          `json:"clipId"`
		StartUs    *int64          `json:"startUs"`
		DurationUs int64           `json:"durationUs"`
		Strength   *float64        `json:"strength"`
		Look       string          `json:"look"`
		Grade      *Grade          `json:"grade"`
		Mask       json.RawMessage `json:"mask"`
	}](raw)
	if err != nil {
		return nil, err
	}
	c, err := newFX(a.Effect, a.Look, a.Grade)
	if err != nil {
		return nil, err
	}
	c.Strength = a.Strength
	if len(a.Mask) > 0 {
		if err := patchMask(c, a.Mask); err != nil {
			return nil, err
		}
	}
	if err := normalizeFX(c); err != nil {
		return nil, err
	}
	start := int64(0)
	if a.StartUs != nil {
		start = max(0, *a.StartUs)
	}
	if a.ClipID != "" {
		t, _, host := p.FindClip(a.ClipID)
		switch {
		case host == nil:
			return nil, errors.New("片段不存在")
		case t.Locked:
			return nil, errors.New("轨道已锁定")
		case !canFX(t, host):
			return nil, errors.New("特效只能加到画面片段上")
		}
		if a.StartUs != nil || a.DurationUs > 0 {
			from := max(0, start-host.StartUs)
			to := host.DurationUs
			if a.DurationUs > 0 {
				to = min(to, from+a.DurationUs)
			}
			if to-from < 1 {
				return nil, errors.New("特效的时间不在这个片段里")
			}
			fxPut(host, c, from, to)
		}
		host.FX = append(host.FX, c)
		s, _ := fxSpan(host, c)
		return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: host.StartUs + s}, nil
	}
	c.StartUs, c.DurationUs = start, a.DurationUs
	if c.DurationUs <= 0 {
		c.DurationUs = 2 * Second
	}
	var t *Track
	if a.TrackID != "" {
		if t = p.FindTrack(a.TrackID); t != nil && t.Kind != TrackEffect {
			return nil, errors.New("特效只能放在特效轨上；要加到片段上请给 clipId")
		}
		if t != nil && t.Locked {
			return nil, errors.New("轨道已锁定")
		}
	}
	if t == nil {
		t = defaultTrackFor(p, "effect")
	}
	t = placeOnTrack(p, t, c, true)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

// takeFX 把一段特效取下来（特效轨上的，或附在片段上的），返回时间线时间的一份和它原来贴着的片段。
func takeFX(p *Project, id string, dropEmpty bool) (f, host *Clip, err error) {
	if t, i, c := p.FindClip(id); c != nil {
		if c.Kind != "effect" {
			return nil, nil, errors.New("这不是特效")
		}
		if t.Locked {
			return nil, nil, errors.New("轨道已锁定")
		}
		t.Clips = slices.Delete(t.Clips, i, i+1)
		if dropEmpty && len(t.Clips) == 0 {
			p.Tracks = slices.DeleteFunc(p.Tracks, func(x *Track) bool { return x == t })
		}
		return c, nil, nil
	}
	t, host, f := p.findFX(id, true)
	if f == nil {
		return nil, nil, errors.New("特效不存在")
	}
	if t.Locked {
		return nil, nil, errors.New("轨道已锁定")
	}
	host.FX = slices.DeleteFunc(host.FX, func(x *Clip) bool { return x == f })
	if len(host.FX) == 0 {
		host.FX = nil
	}
	return fxAbs(host, f), host, nil
}

// opAttachEffect 把特效加到一个片段上，成为这一段自己的特效。区域按画面上原来的位置换算，强弱、时间一起带过去。
func opAttachEffect(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID    string `json:"clipId"`
		ToClipID  string `json:"toClipId"`
		StartUs   *int64 `json:"startUs"`
		DropEmpty bool   `json:"removeEmptyTrack"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t, _, to := p.FindClip(a.ToClipID)
	switch {
	case to == nil:
		return nil, errors.New("目标片段不存在")
	case t.Locked:
		return nil, errors.New("目标轨道已锁定")
	case !canFX(t, to):
		return nil, errors.New("特效只能加到画面片段上")
	}
	f, from, err := takeFX(p, a.ClipID, a.DropEmpty)
	if err != nil {
		return nil, err
	}
	if a.StartUs != nil {
		f.StartUs = *a.StartUs
	}
	if f.StartUs >= to.EndUs() || f.EndUs() <= to.StartUs {
		return nil, errors.New("特效和这个片段的时间没有重叠")
	}
	if from != to {
		moveArea(p, f, from, to)
	}
	fxPut(to, f, f.StartUs-to.StartUs, f.EndUs()-to.StartUs)
	to.FX = append(to.FX, f)
	s, _ := fxSpan(to, f)
	return &OpResult{ClipIDs: []string{f.ID}, TrackID: t.ID, AtUs: to.StartUs + s}, nil
}

// opDetachEffect 把附在片段上的特效拆回特效轨。
func opDetachEffect(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID  string `json:"clipId"`
		TrackID string `json:"trackId"`
		StartUs *int64 `json:"startUs"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t := p.FindTrack(a.TrackID)
	if t != nil && (t.Kind != TrackEffect || t.Locked) {
		return nil, errors.New("请选择没有锁定的特效轨")
	}
	ht, _, now := p.findFX(a.ClipID, false)
	if now == nil {
		return nil, errors.New("这个特效没有附在片段上")
	}
	f, host, err := takeFX(p, a.ClipID, false)
	if err != nil {
		return nil, err
	}
	if f.Mask == nil && !ht.Main { // 画中画只占一块画面，拆出来以后仍只作用于那一块
		if b := boxAt(p, host, f.StartUs+f.DurationUs/2-host.StartUs); math.Abs(b.rot) > 0.01 || b.w < float64(p.Width)-1 || b.h < float64(p.Height)-1 || b.x != 0 || b.y != 0 {
			f.Mask = &Mask{Shape: "rect", W: 1, H: 1}
		}
	}
	moveArea(p, f, host, nil)
	if a.StartUs != nil {
		f.StartUs = max(0, *a.StartUs)
	}
	if strings.HasPrefix(f.ID, fxPrefix) {
		f.ID = newID("c")
	}
	if t == nil {
		t = defaultTrackFor(p, "effect")
	}
	t = placeOnTrack(p, t, f, true)
	return &OpResult{ClipIDs: []string{f.ID}, TrackID: t.ID, AtUs: f.StartUs}, nil
}

// trimAttached 改附着特效的起止，不能超出片段。
func trimAttached(host, f *Clip, side string, toUs int64) error {
	a, b := fxSpan(host, f)
	at := toUs - host.StartUs
	least := min(fxMin, b-a, host.DurationUs)
	na, nb := a, b
	switch side {
	case "left":
		na = max(0, min(at, b-least))
	case "right":
		nb = min(host.DurationUs, max(at, a+least))
	default:
		return errors.New("side 只能是 left 或 right")
	}
	f.Keyframes = shiftKeys(f.Keyframes, na-a, nb-na)
	fxPut(host, f, na, nb)
	return nil
}

// trimTransition 拖转场的两端改时长：转场总是从接缝开始，拖左端往外是加长。
func trimTransition(t *Track, c *Clip, side string, toUs int64) (string, error) {
	d := min(c.Transition.DurationUs, c.DurationUs)
	switch side {
	case "left":
		d += c.StartUs - toUs
	case "right":
		d = toUs - c.StartUs
	default:
		return "", errors.New("side 只能是 left 或 right")
	}
	c.Transition.DurationUs = max(fxMin, d)
	return limitTransition(t, c), nil
}

// transitionMax：转场最长多少，和它受哪一段限制。
func transitionMax(t *Track, c *Clip) (int64, string) {
	limit, why := c.DurationUs, "后一段"
	for _, x := range t.Clips {
		if x != c && abs64(x.EndUs()-c.StartUs) <= joinSlack && x.DurationUs < limit {
			limit, why = x.DurationUs, "前一段"
		}
	}
	return limit, why
}

// limitTransition 把转场收进两边片段允许的长度，返回收短的原因。
func limitTransition(t *Track, c *Clip) string {
	if c.Transition == nil {
		return ""
	}
	limit, why := transitionMax(t, c)
	if c.Transition.DurationUs <= limit {
		return ""
	}
	c.Transition.DurationUs = limit
	return fmt.Sprintf("转场最长 %.1f 秒，%s只有这么长", float64(limit)/1e6, why)
}

// ---------- 区域换算 ----------

// picBox 是一幅画面放在画布上的样子：中心离画布正中多少像素（y 向下），宽高，顺时针角度。
type picBox struct{ x, y, w, h, rot float64 }

// boxAt 是片段在 local 时刻的画面；host 为空就是整幅画布。
func boxAt(p *Project, host *Clip, local int64) picBox {
	W, H := float64(p.Width), float64(p.Height)
	if host == nil {
		return picBox{w: W, h: H}
	}
	c := withAnim(host)
	v := func(prop string) float64 { return clampProp(prop, AnimValue(c, prop, local)) }
	w, h := W, H
	if c.Compound != nil && c.Compound.Width > 0 && c.Compound.Height > 0 {
		w, h = float64(c.Compound.Width), float64(c.Compound.Height)
	} else if m := p.FindMedia(c.MediaID); m != nil && m.Width > 0 && m.Height > 0 && c.Kind != "solid" {
		w, h = float64(m.Width), float64(m.Height)
	}
	if c.Kind != "solid" {
		if cr := c.Crop; cr != nil {
			w, h = w*(1-cr.L-cr.R), h*(1-cr.T-cr.B)
		}
		k := math.Min(W/w, H/h)
		w, h = w*k, h*k
	}
	s := math.Max(0.01, v("scale"))
	return picBox{v("x") * W / 2, -v("y") * H / 2, w * s, h * s, v("rotation")}
}

func (m Mask) moved(from, to picBox) Mask {
	turn := func(x, y, deg float64) (float64, float64) {
		s, c := math.Sincos(deg * math.Pi / 180)
		return x*c - y*s, x*s + y*c
	}
	x, y := turn(m.X*from.w/2, -m.Y*from.h/2, from.rot)
	x, y = turn(x+from.x-to.x, y+from.y-to.y, -to.rot)
	m.X, m.Y = x/(to.w/2), -y/(to.h/2)
	m.W, m.H = m.W*from.w/to.w, m.H*from.h/to.h
	m.Rotation += from.rot - to.rot
	m.Feather *= math.Min(from.w, from.h) / math.Min(to.w, to.h)
	normalizeMask(&m)
	return m
}

// moveArea 换算特效的区域，让它在画面上的位置、大小、角度不变。from、to 为空表示整幅画布。f 用时间线时间。
func moveArea(p *Project, f, from, to *Clip) {
	if f.Mask == nil {
		return
	}
	at := func(host *Clip, local int64) picBox {
		if host == nil {
			return boxAt(p, nil, 0)
		}
		return boxAt(p, host, max(0, min(host.DurationUs, f.StartUs+local-host.StartUs)))
	}
	geo := []string{"x", "y", "scale", "rotation"}
	moving := from != nil && hasKeys(withAnim(from), geo...) || to != nil && hasKeys(withAnim(to), geo...)
	a, b := at(from, f.DurationUs/2), at(to, f.DurationUs/2)
	base := f.Mask.moved(a, b)
	if !moving && !hasKeys(f, MaskProps...) {
		if m := base; m.Shape == "rect" && !m.Invert && m.Feather == 0 && m.Round == 0 && m.W > 0.995 && m.H > 0.995 && math.Abs(m.X)+math.Abs(m.Y) < 0.01 && math.Abs(m.Rotation) < 0.1 {
			f.Mask = nil // 正好是整幅画面
			return
		}
		f.Mask = &base
		return
	}
	if !moving && a.rot == 0 && b.rot == 0 { // 各参数互不牵连：逐个换算，缓动照旧
		for i, k := range f.Keyframes {
			if isMaskProp(k.Property) {
				one := Clip{Mask: f.Mask, Keyframes: []Keyframe{k}}
				m := maskAt(&one, k.AtUs).moved(a, b)
				f.Keyframes[i].Value = maskBase(&m, k.Property)
			}
		}
		f.Mask = &base
		return
	}
	// 画面自己在动，或者转过角度：按时刻取样，重新打一串关键帧
	marks := map[int64]bool{0: true, f.DurationUs: true}
	mark := func(host *Clip, keys []Keyframe, off int64) {
		for _, k := range keys {
			if t := k.AtUs + off; t > 0 && t < f.DurationUs && (host == nil && isMaskProp(k.Property) || host != nil && slices.Contains(geo, k.Property)) {
				marks[t] = true
			}
		}
	}
	mark(nil, f.Keyframes, 0)
	for _, h := range []*Clip{from, to} {
		if h != nil {
			mark(h, withAnim(h).Keyframes, h.StartUs-f.StartUs)
		}
	}
	var times []int64
	for t := range marks {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	parts := int64(max(1, min(8, 96/max(1, len(times)-1))))
	var all []int64
	for i := 0; i+1 < len(times); i++ {
		for j := range parts {
			all = append(all, times[i]+(times[i+1]-times[i])*j/parts)
		}
	}
	all = append(all, f.DurationUs)
	step := (len(all) + 98) / 99
	var keys []Keyframe
	first := map[string]float64{}
	varies := map[string]bool{}
	for i := 0; i < len(all); i += step {
		m := maskAt(f, all[i]).moved(at(from, all[i]), at(to, all[i]))
		for _, prop := range MaskProps {
			if !maskUses(m.Shape, prop) {
				continue
			}
			v := maskBase(&m, prop)
			if i == 0 {
				first[prop] = v
			}
			varies[prop] = varies[prop] || math.Abs(v-first[prop]) > 1e-4
			keys = append(keys, Keyframe{AtUs: all[i], Property: prop, Value: v})
		}
	}
	base = maskAt(f, 0).moved(at(from, 0), at(to, 0))
	f.Mask = &base
	f.Keyframes = cleanKeys(slices.DeleteFunc(keys, func(k Keyframe) bool { return !varies[k.Property] }))
}
