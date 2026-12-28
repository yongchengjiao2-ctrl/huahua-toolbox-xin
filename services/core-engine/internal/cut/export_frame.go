package cut

import (
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
)

// 导出时换画面比例。只影响这一次导出，工程不动。
//
// 做法：画面仍按工程的画幅合成，只是合成得刚好够大（裁切）或够小（完整显示），再放到新画幅的正中间，
// 所以画中画、蒙版、特效、转场、复合片段之间的位置关系都不变。文字和贴纸不跟着裁，按新画幅重新摆放。

const (
	fitCrop  = "crop"    // 裁切填满：居中放大铺满，多出来的裁掉
	fitWhole = "contain" // 完整显示：缩小放进去，四周留空
	fillBlur = "blur"
)

// textSafe：换比例后文字离画面中心最远到半宽、半高的这个比例，四边各留 5%。
const textSafe = 0.9

// normalizeFrame 核对比例、画面处理、留白。写错了直接报错，不悄悄导出一条比例不对的成片。
func normalizeFrame(o *ExportOptions, p *Project) error {
	if o.Ratio == "" || o.Ratio == p.Ratio || o.Format == "mp3" || o.Format == "wav" {
		o.Ratio, o.Fit, o.Fill = "", "", ""
		return nil
	}
	if _, ok := ratioDims[o.Ratio]; !ok {
		return fmt.Errorf("不支持的画面比例 %s，可以用 16:9、9:16、1:1、4:3、3:4、21:9", o.Ratio)
	}
	switch o.Fit {
	case "":
		o.Fit = fitCrop
	case fitCrop, fitWhole:
	default:
		return fmt.Errorf("不支持的画面处理 %s，可以用 crop（裁切填满）、contain（完整显示）", o.Fit)
	}
	if o.Fit == fitCrop {
		o.Fill = ""
		return nil
	}
	switch o.Fill {
	case "":
		o.Fill = "black"
	case "black", fillBlur:
	default:
		return fmt.Errorf("不支持的留白 %s，可以用 black（黑色）、blur（模糊背景）", o.Fill)
	}
	return nil
}

// exportDims：成片的宽高。换了比例时短边和同一档分辨率一致，1080P 的 9:16 是 1080×1920；原画按工程的短边。
func exportDims(p *Project, o ExportOptions) (int, int) {
	d, ok := ratioDims[o.Ratio]
	if !ok {
		return outputDims(p, o.Resolution)
	}
	res := o.Resolution
	if short := min(outputDims(p, res)); res == "" || res == "source" {
		return shortDims(d[0], d[1], short)
	}
	return outputDims(&Project{Width: d[0], Height: d[1]}, res)
}

func shortDims(w, h, short int) (int, int) {
	k := float64(short) / float64(min(w, h))
	return even(float64(w) * k), even(float64(h) * k)
}

// reframe 描述画面怎么放进新画幅：W×H 是成片，SW×SH 是按工程画幅合成的画面，X、Y 是两者左上角的距离。
type reframe struct {
	W, H, SW, SH, X, Y int
	crop, blur         bool
}

// newReframe 不用换比例时返回 nil，渲染走原来的路，和以前逐帧一致。
func newReframe(p *Project, o ExportOptions, w, h int) *reframe {
	if o.Ratio == "" || p.Width <= 0 || p.Height <= 0 {
		return nil
	}
	if pw, ph := shortDims(p.Width, p.Height, min(w, h)); pw == w && ph == h { // 「原始」画幅正好就是这个比例
		return nil
	}
	f := &reframe{W: w, H: h, crop: o.Fit != fitWhole, blur: o.Fill == fillBlur}
	kw, kh := float64(w)/float64(p.Width), float64(h)/float64(p.Height)
	k := math.Min(kw, kh)
	if f.crop {
		k = math.Max(kw, kh)
	}
	f.SW, f.SH = even(float64(p.Width)*k), even(float64(p.Height)*k)
	f.X, f.Y = abs(f.W-f.SW)/2, abs(f.H-f.SH)/2
	return f
}

func abs(v int) int { return max(v, -v) }

// barSigma：模糊背景的模糊程度，和片段「背景填充 → 模糊」的默认值一样。
func (f *reframe) barSigma() float64 { return float64(f.H) / 40 }

// ---------- 滤镜图 ----------

// stage 记着画到哪一步了。画面类图层都画在工程画幅的画面上（inner）；文字、贴纸和整幅画面的特效要画在成片范围里。
// 裁切时成片范围是画面中间的一块，完整显示时画面是成片中间的一块。
type stage struct {
	g     *graph
	f     *reframe
	fps   int
	outer string // 画面从成片里取出来画的时候，成片放在这里等着
	open  bool   // cur 现在是成片范围（只有完整显示会停在这一步）
	made  bool   // 已经加过四周的留白
}

func cropAt(w, h, x, y int) string { return fmt.Sprintf("crop=%d:%d:%d:%d", w, h, x, y) }

// whole 换到成片范围。
func (s *stage) whole(cur string) string {
	if s.f == nil || s.f.crop || s.open {
		return cur
	}
	s.open = true
	f, nx := s.f, s.g.lbl("c")
	switch {
	case s.made:
		s.g.add(fmt.Sprintf("[%s][%s]overlay=%d:%d:format=rgb:eof_action=pass[%s]", s.outer, cur, f.X, f.Y, nx))
	case f.blur:
		a, b, bg := s.g.lbl("s"), s.g.lbl("s"), s.g.lbl("bg")
		s.g.add(fmt.Sprintf("[%s]split[%s][%s]", cur, a, b))
		s.g.add(fmt.Sprintf("[%s]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,gblur=sigma=%s,format=rgba[%s]", b, f.W, f.H, f.W, f.H, ff(f.barSigma()), bg))
		s.g.add(fmt.Sprintf("[%s][%s]overlay=%d:%d:format=rgb:eof_action=pass[%s]", bg, a, f.X, f.Y, nx))
	default:
		s.g.add(fmt.Sprintf("[%s]pad=%d:%d:%d:%d:color=black[%s]", cur, f.W, f.H, f.X, f.Y, nx))
	}
	s.made = true
	return nx
}

// picture 换回工程画幅的画面，接着往上叠片段。
func (s *stage) picture(cur string) string {
	if s.f == nil || !s.open {
		return cur
	}
	s.open = false
	in, nx := s.g.lbl("s"), s.g.lbl("c")
	s.outer = s.g.lbl("ot")
	s.g.add(fmt.Sprintf("[%s]split[%s][%s]", cur, s.outer, in))
	s.g.add(fmt.Sprintf("[%s]%s[%s]", in, cropAt(s.f.SW, s.f.SH, s.f.X, s.f.Y), nx))
	return nx
}

// text 叠一层文字，文字画面和成片一样大。
func (s *stage) text(cur, list string) string {
	f := s.f
	t := s.g.lbl("t")
	cur = s.whole(cur)
	s.g.add(fmt.Sprintf("movie=filename=%s:f=concat,setpts=PTS-STARTPTS,fps=%d,scale=%d:%d,format=rgba[%s]", fq(list), s.fps, f.W, f.H, t))
	x, y := 0, 0
	if f.crop {
		x, y = f.X, f.Y
	}
	nx := s.g.lbl("c")
	s.g.add(fmt.Sprintf("[%s][%s]overlay=%d:%d:format=rgb:eof_action=pass[%s]", cur, t, x, y, nx))
	return nx
}

// effect 做整幅画面的特效：没有指定区域的做在成片看得见的范围里（暗角落在成片四角），指定了区域的跟着画面走。
func (s *stage) effect(cur string, c *Clip, do func(in string, w, h int) string) string {
	f := s.f
	if c.Mask != nil {
		return do(s.picture(cur), f.SW, f.SH)
	}
	if !f.crop {
		return do(s.whole(cur), f.W, f.H)
	}
	a, b, in, nx := s.g.lbl("s"), s.g.lbl("s"), s.g.lbl("c"), s.g.lbl("c")
	s.g.add(fmt.Sprintf("[%s]split[%s][%s]", cur, a, b))
	s.g.add(fmt.Sprintf("[%s]%s[%s]", b, cropAt(f.W, f.H, f.X, f.Y), in))
	s.g.add(fmt.Sprintf("[%s][%s]overlay=%d:%d:format=rgb:eof_action=pass[%s]", a, do(in, f.W, f.H), f.X, f.Y, nx))
	return nx
}

// finish 收尾，得到成片大小的画面。
func (s *stage) finish(cur string) string {
	if s.f == nil {
		return cur
	}
	if !s.f.crop {
		return s.whole(cur)
	}
	nx := s.g.lbl("c")
	s.g.add(fmt.Sprintf("[%s]%s[%s]", cur, cropAt(s.f.W, s.f.H, s.f.X, s.f.Y), nx))
	return nx
}

// ---------- 文字和贴纸重新摆放 ----------

// runeWidth：一个字大约占多宽（相对字号）。宁可估宽一点，估窄了会被裁掉。
func runeWidth(r rune) float64 {
	switch {
	case r >= 0x1F000:
		return 1.4 // 表情
	case r >= 0x2000:
		return 1
	case r == ' ':
		return 0.32
	case strings.ContainsRune("iIjl.,:;'|!", r):
		return 0.36
	case strings.ContainsRune("mwMW@%", r):
		return 1
	case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return 0.74
	}
	return 0.62
}

// textBox：文字不算缩放时的宽高，单位是画布高。
func textBox(c *Clip) (w, h float64) {
	st := textStyleOf(c)
	lines := strings.Split(c.Text, "\n")
	for _, ln := range lines {
		v := 0.0
		for _, r := range ln {
			v += runeWidth(r) + st.Spacing
		}
		w = math.Max(w, v)
	}
	lh := st.LineHeight
	if lh <= 0 {
		lh = 1.25
	}
	pad := 0.0
	if st.Background != "" {
		pad = 0.6
	} else if st.Stroke != "" {
		pad = st.StrokeW
	}
	return (w + pad) * st.Size, float64(len(lines)) * lh * st.Size
}

func textStyleOf(c *Clip) TextStyle {
	st := TextStyle{Size: 0.055, Color: "#FFFFFF"}
	if c.Style != nil {
		st = *c.Style
	}
	if st.Size <= 0 {
		st.Size = 0.055
	}
	return st
}

// textPose 是文字在某一刻的位置和占地（相对画布半宽、半高）。
type textPose struct{ x, y, hw, hh float64 }

// textPoses 取文字完整待在画面里的那些时刻；从画面外飞进来的途中不算。一直都有一部分在外面的，取中间一刻。
func textPoses(c *Clip, aspect float64) []textPose {
	at := []int64{c.DurationUs / 2}
	if hasKeys(c, "x", "y", "scale", "rotation") {
		for _, prop := range []string{"x", "y", "scale", "rotation"} {
			for _, b := range keyBreakpointsOf(c, prop) {
				at = append(at, min(max(0, b), c.DurationUs))
			}
		}
		for i := int64(0); i <= 16; i++ {
			at = append(at, c.DurationUs*i/16)
		}
	}
	w, h := textBox(c)
	var all []textPose
	for _, t := range at {
		s, a := AnimValue(c, "scale", t), AnimValue(c, "rotation", t)*math.Pi/180
		cs, sn := math.Abs(math.Cos(a)), math.Abs(math.Sin(a))
		all = append(all, textPose{AnimValue(c, "x", t), AnimValue(c, "y", t), (w*cs + h*sn) * s / aspect, (w*sn + h*cs) * s})
	}
	in := slices.DeleteFunc(slices.Clone(all), func(q textPose) bool {
		return math.Abs(q.x)+q.hw > 1.15 || math.Abs(q.y)+q.hh > 1.15
	})
	if len(in) == 0 && math.Abs(all[0].x) <= 1 && math.Abs(all[0].y) <= 1 {
		in = all[:1]
	}
	return in
}

// reframeText 按 w×h 的画幅重新摆放最外层的文字、字幕和贴纸，返回副本，其余内容和原来共用。
//   - 字的大小相对短边不变；会让上下几行挤在一起时改为相对画面高不变；
//   - 位置按比例照搬，放不下的往中间收，太宽的整体缩小，不折行、不变形；
//   - 同一条轨道上同样大小、同样高度的字幕一起缩，前后句不会忽大忽小。
func reframeText(p *Project, w, h int) *Project {
	oldA, newA := float64(p.Width)/float64(p.Height), float64(w)/float64(h)
	short := func(a float64) float64 { return math.Min(a, 1) } // 短边相对画布高
	g := math.Min(1, short(newA)/short(oldA))
	out := *p
	out.Tracks = slices.Clone(p.Tracks)
	for ti, t := range out.Tracks {
		if !textLike(t.Kind) {
			continue
		}
		n := *t
		n.Clips = slices.Clone(t.Clips)
		type look struct{ size, y, scale float64 }
		shared := map[look]float64{}
		poses, need := make([][]textPose, len(n.Clips)), make([]float64, len(n.Clips))
		keyOf := func(c *Clip) look { return look{textStyleOf(c).Size, c.Transform.Y, c.Transform.Scale} }
		for i, c := range n.Clips {
			if need[i] = 1; c.Kind != "text" && c.Kind != "caption" {
				continue
			}
			k := *withAnim(c) // 入场、出场先展开成关键帧，再一起换算
			k.Anim = nil
			n.Clips[i] = &k
			poses[i] = textPoses(&k, oldA)
			for _, q := range poses[i] {
				need[i] = min(need[i], textSafe/(q.hw*oldA/newA*g), textSafe/(q.hh*g))
			}
			if v, ok := shared[keyOf(c)]; !ok || need[i] < v {
				shared[keyOf(c)] = need[i]
			}
		}
		for i, c := range n.Clips {
			if c.Kind != "text" && c.Kind != "caption" {
				continue
			}
			k := g * math.Min(need[i], math.Max(0.7, shared[keyOf(c)])) // 个别特别长的单独缩，不拖累整条
			var x, y warp
			for _, q := range poses[i] {
				x.add(q.x, q.hw, q.hw*oldA/newA*k)
				y.add(q.y, q.hh, q.hh*k)
			}
			st := textStyleOf(c)
			st.Size *= k
			c.Style = &st
			c.Transform.X, c.Transform.Y = x.at(c.Transform.X), y.at(c.Transform.Y)
			c.Keyframes = slices.Clone(c.Keyframes)
			for j := range c.Keyframes {
				switch kf := &c.Keyframes[j]; kf.Property {
				case "x":
					kf.Value = x.at(kf.Value)
				case "y":
					kf.Value = y.at(kf.Value)
				}
			}
		}
		out.Tracks[ti] = &n
	}
	return &out
}

// warp 换算一个方向上的位置：画面里的按同一个倍数往中间收，画面外的仍然在画面外。
type warp struct {
	edge, half, next float64 // 画面里最远到哪，原来和现在的半宽
	k                float64 // 收多少，0 = 没有加过
}

func (w *warp) add(v, half, next float64) {
	if w.k == 0 {
		w.k = 1
	}
	if v = math.Abs(v); v > 1e-9 {
		w.k = math.Min(w.k, math.Max(0, textSafe-next)/v)
	}
	w.edge, w.half, w.next = math.Max(w.edge, v), math.Max(w.half, half), math.Max(w.next, next)
}

func (w *warp) at(v float64) float64 {
	d := math.Abs(v)
	if w.k == 0 || d <= w.edge+1e-9 {
		if w.k == 0 {
			return v
		}
		return v * w.k
	}
	from, to, off := w.edge*w.k, 1+w.next, 1+w.half // 正好出画面的地方对正好出画面的地方
	if off <= w.edge {
		return math.Copysign(from+d-w.edge, v)
	}
	return math.Copysign(from+(d-w.edge)*(to-from)/(off-w.edge), v)
}

// bakedText：摊不平的复合片段里有没有文字，这些字会跟着画面一起裁。
func bakedText(p *Project) bool {
	if !hasCompound(p.Tracks) {
		return false
	}
	q := cloneProject(p)
	for expandPlain(q) {
	}
	found := false
	for _, t := range q.Tracks {
		for _, c := range t.Clips {
			if c.Compound != nil && !t.Hidden {
				eachClipIn(c.Compound.Tracks, func(x *Track, k *Clip) {
					found = found || !x.Hidden && textLike(x.Kind) && strings.TrimSpace(k.Text) != ""
				})
			}
		}
	}
	return found
}

const bakedTextNote = "复合片段里的文字和里面的画面是一体的，会跟着画面一起裁切，请核对有没有被裁到"

// ---------- 给导出页看的 ----------

// ExportFrame 是导出页预览要画的东西：成片大小，和按新画幅摆好文字的轨道。
type ExportFrame struct {
	Width  int      `json:"width"`
	Height int      `json:"height"`
	Tracks []*Track `json:"tracks"`
	Notes  []string `json:"notes,omitempty"`
}

func (e *Engine) ExportFrame(projectID string, o ExportOptions) (*ExportFrame, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	normalizeOptions(&o, p)
	if err := normalizeFrame(&o, p); err != nil {
		return nil, err
	}
	w, h := exportDims(p, o)
	out := &ExportFrame{Width: w, Height: h, Tracks: p.Tracks}
	f := newReframe(p, o, w, h)
	if f == nil {
		return out, nil
	}
	if f.crop && bakedText(p) {
		out.Notes = append(out.Notes, bakedTextNote)
	}
	if hasCompound(p.Tracks) {
		p = cloneProject(p)
		for expandPlain(p) {
		}
	}
	out.Tracks = reframeText(p, w, h).Tracks
	return out, nil
}

// SourceFPS：时间线上用到的视频里最高的帧率，0 = 没有视频或读不出来。
func (e *Engine) SourceFPS(ctx context.Context, projectID string) (float64, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return 0, err
	}
	paths := map[string]bool{}
	p.eachClip(func(t *Track, c *Clip) {
		if m := p.FindMedia(c.MediaID); m != nil && m.Kind == "video" && c.Kind == "video" && t.Kind == TrackVideo && !t.Hidden {
			paths[m.Path] = true
		}
	})
	var mu sync.Mutex
	var wg sync.WaitGroup
	best, slots := 0.0, make(chan struct{}, 4)
	for path := range paths {
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, ok := fpsSeen.Load(key)
			if !ok {
				slots <- struct{}{}
				defer func() { <-slots }()
				info, err := e.probeSrc(ctx, path)
				if err != nil || info.FPSDen <= 0 {
					return
				}
				v = float64(info.FPSNum) / float64(info.FPSDen)
				fpsSeen.Store(key, v)
			}
			mu.Lock()
			best = math.Max(best, v.(float64))
			mu.Unlock()
		}()
	}
	wg.Wait()
	return best, nil
}

var fpsSeen sync.Map // 文件 → 帧率，只探测一次
