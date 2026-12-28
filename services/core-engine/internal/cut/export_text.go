package cut

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

// 换画面比例时文字、字幕、贴纸怎么摆。预览、MP4、剪映草稿都用这里算好的结果，三处一致。
//   - 字的大小相对短边不变；会让上下几行挤在一起时改为相对画面高不变；
//   - 一行放不下先折成两行（双语的每种语言各自折），断在标点后或词之间；
//   - 折了还放不下才缩小，不小于原来的 80%；再放不下的数出来提醒；
//   - 位置按比例照搬，靠边放不下的往中间收；折行以后和别的文字叠在一起的，往画面中间让开。

const textShrink = 0.8

func longTextNote(n int) string {
	return fmt.Sprintf("有 %d 条文字偏长，折成两行、缩小以后仍然超出安全区，建议拆短一点", n)
}

func lineEm(s string, spacing float64) (w float64) {
	for _, r := range s {
		if r >= 0x1F000 {
			w += 1.4 // 表情
		} else if r != 0xFE0F {
			w += textEm(string(r))
		}
		w += spacing
	}
	return w
}

// 折行时尽量不拆开的常用词。没有收进来的词可能被拆开，标点处优先断，影响不大。
var keepWords = strings.Fields(`我们 你们 他们 她们 它们 咱们 大家 自己 别人 什么 怎么 怎样 这么 那么 多少 为什么 这个 那个 哪个 这些 那些 这里 那里 哪里 这样 那样 这种 那种 一个 一些 一下 一点 一样 一直 一定 一起 一般 一次 两个 有些 有点 有人 没有 不是 不会 不能 不要 不用 不过 不同 不管 不仅 只是 只要 只有 只能 还是 还有 或者 但是 可是 而且 因为 所以 如果 虽然 然后 接着 最后 首先 其实 当然 已经 正在 曾经 刚刚 马上 现在 今天 明天 昨天 以前 以后 之前 之后 时候 时间 开始 结束 可以 可能 能够 应该 必须 需要 希望 觉得 认为 知道 看到 看见 听到 听说 发现 告诉 喜欢 明白 记得 忘记 相信 选择 决定 准备 继续 完成 成为 变成 使用 利用 通过 根据 关于 对于 由于 为了 除了 比如 例如 特别 非常 真的 真正 简单 重要 主要 直接 容易 问题 方法 办法 事情 东西 地方 朋友 孩子 老师 学生 妈妈 爸爸 父母 先生 女士 公司 工作 生活 学习 世界 国家 中国 城市 社会 故事 视频 音乐 声音 画面 字幕 产品 价格 质量 手机 电脑 软件 功能 效果 内容 信息 数据 技术 设计 制作 剪辑 导出 分享 关注 点赞 评论 收藏 欢迎 谢谢 感谢 对不起 没关系 起来 出来 下来 过来 回来 进来 上去 下去 出去 过去 回去 心里 眼睛 身体 感觉 感情 爱情 幸福 快乐 高兴 难过 害怕 担心 努力 成功 失败 机会 经验 能力 情况 结果 原因 目的 关系 部分 方面 全部 所有 每个 每天 任何 其他 另外 更加 越来越 比较 差不多 突然 终于 永远 安静 离开 等待 回家 吃饭 睡觉 说话`)

const (
	badHead  = "的了着过吗呢吧啊呀嘛们地得里上下中边么子儿者性化" // 不放在行首
	badTail  = "在把被和与跟对向从给让是不很就也都还又再才没这那第每各最太更可会能要想老大小新旧好"
	goodHead = "这那我你他她它但而却就" // 适合放在行首
)

// wrapLine 把一行折成两行，每行不超过 room（字号的倍数）；折不了返回原样。room 不够时取最短的折法。
func wrapLine(s string, room, spacing float64) []string {
	tokens := breakTokens(s)
	if len(tokens) < 2 {
		return []string{s}
	}
	inWord := map[int]bool{} // 第几个字之前是词的中间
	rs := []rune(s)
	for i := range rs {
		for _, w := range keepWords {
			if k := []rune(w); i+len(k) <= len(rs) && slices.Equal(rs[i:i+len(k)], k) {
				for j := 1; j < len(k); j++ {
					inWord[i+j] = true
				}
			}
		}
	}
	best, score, at := []string{s}, math.Inf(1), 0
	for i := 0; i < len(tokens)-1; i++ {
		at += len([]rune(tokens[i]))
		a, b := strings.TrimSpace(string(rs[:at])), strings.TrimSpace(string(rs[at:]))
		if a == "" || b == "" {
			continue
		}
		wide := math.Max(lineEm(a, spacing), lineEm(b, spacing))
		cost := wide
		if wide > room {
			cost += 100 + 10*(wide-room)
		}
		last, next := []rune(a)[len([]rune(a))-1], []rune(b)[0]
		switch {
		case strings.ContainsRune("，。！？；：、…,.!?;:", last):
			cost -= 5
		case unicode.IsSpace(rs[at-1]):
		default:
			if inWord[at] {
				cost += 6
			}
			if strings.ContainsRune(badHead, next) {
				cost += 4
			}
			if !inWord[at] && strings.ContainsRune(goodHead, next) {
				cost -= 2.5
			}
			if strings.ContainsRune(badTail, last) || strings.ContainsRune("“‘《（【「(", last) {
				cost += 3
			}
		}
		if cost < score {
			best, score = []string{a, b}, cost
		}
	}
	return best
}

// wrapText 把放不下的行折开。每种语言原来只占一行的才折，折完最多两行；本来就有两行以上的不动。
func wrapText(text string, room, spacing float64) string {
	lines := strings.Split(text, "\n")
	han := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x2E80 && r < 0x1F000 })
	}
	count := map[bool]int{}
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			count[han(ln)]++
		}
	}
	var out []string
	for _, ln := range lines {
		if count[han(ln)] == 1 && lineEm(ln, spacing) > room {
			out = append(out, wrapLine(ln, room, spacing)...)
		} else {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// textPose 是文字在某一刻的位置和占地（相对画布半宽、半高），hw、hh 是原来的，nw、nh 是换比例以后、没有缩小时的。
type textPose struct{ x, y, hw, hh, nw, nh float64 }

type textItem struct {
	c     *Clip
	free  bool // 贴纸：没有字要看清，缩多少都行
	poses []textPose
	need  float64
}

// newTextItem 折好行、量好大小。o 是原来的片段，c 是要改的副本；oldA、newA 是宽高比，g 是字号倍数。
func newTextItem(o, c *Clip, sticker bool, oldA, newA, g float64) *textItem {
	it := &textItem{c: c, free: sticker, need: 1}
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
	w, h := textBox(o)
	half := func(w, h, asp float64, t int64) (float64, float64) {
		s, a := AnimValue(c, "scale", t), AnimValue(c, "rotation", t)*math.Pi/180
		cs, sn := math.Abs(math.Cos(a)), math.Abs(math.Sin(a))
		return (w*cs + h*sn) * s / asp, (w*sn + h*cs) * s
	}
	var all []textPose
	var big float64
	for _, t := range at {
		q := textPose{x: AnimValue(c, "x", t), y: AnimValue(c, "y", t)}
		q.hw, q.hh = half(w, h, oldA, t)
		all = append(all, q)
	}
	// 只看完整待在画面里的那些时刻，从画面外飞进来的途中不算。一直都有一部分在外面的，取中间一刻
	keep := func(q textPose) bool { return math.Abs(q.x)+q.hw <= 1.15 && math.Abs(q.y)+q.hh <= 1.15 }
	var times []int64
	for i, q := range all {
		if keep(q) {
			it.poses, times = append(it.poses, q), append(times, at[i])
		}
	}
	if len(it.poses) == 0 && math.Abs(all[0].x) <= 1 && math.Abs(all[0].y) <= 1 {
		it.poses, times = all[:1], at[:1]
	}
	st := textStyleOf(c)
	for _, t := range times {
		if a := math.Mod(math.Abs(AnimValue(c, "rotation", t)), 180); a < 10 || a > 170 {
			big = math.Max(big, AnimValue(c, "scale", t))
		}
	}
	if big > 0 && !sticker {
		pad := w/st.Size - maxLineEm(o.Text, st.Spacing)
		c.Text = wrapText(c.Text, textSafe*newA/(st.Size*g*big)-pad, st.Spacing)
	}
	w, h = textBox(c)
	for i := range it.poses {
		q := &it.poses[i]
		q.nw, q.nh = half(w*g, h*g, newA, times[i])
		it.need = min(it.need, textSafe/q.nw, textSafe/q.nh)
	}
	return it
}

func maxLineEm(text string, spacing float64) (w float64) {
	for _, ln := range strings.Split(text, "\n") {
		w = math.Max(w, lineEm(ln, spacing))
	}
	return w
}

// textGroup 是同一条轨道上同样大小、同样高度的文字：一起缩、一起让位，前后句不会忽大忽小、忽高忽低。
type textGroup struct {
	items []*textItem
	k     float64
	y     float64 // 原来的高度，用来分上下
	shift float64
}

// reframeText 按 w×h 的画幅重新摆放最外层的文字、字幕和贴纸，返回副本（其余内容和原来共用）和放不下的条数。
func reframeText(p *Project, w, h int) (*Project, int) {
	oldA, newA := float64(p.Width)/float64(p.Height), float64(w)/float64(h)
	short := func(a float64) float64 { return math.Min(a, 1) } // 短边相对画布高
	g := math.Min(1, short(newA)/short(oldA))
	out := *p
	out.Tracks = slices.Clone(p.Tracks)
	var groups []*textGroup
	long := 0
	for ti, t := range out.Tracks {
		if !textLike(t.Kind) {
			continue
		}
		n := *t
		n.Clips = slices.Clone(t.Clips)
		type look struct{ size, y, scale float64 }
		same := map[look]*textGroup{}
		for i, o := range n.Clips {
			if o.Kind != "text" && o.Kind != "caption" {
				continue
			}
			c := *withAnim(o) // 入场、出场先展开成关键帧，再一起换算
			c.Anim = nil
			c.Keyframes = slices.Clone(c.Keyframes)
			st := textStyleOf(o)
			c.Style = &st
			n.Clips[i] = &c
			it := newTextItem(o, &c, t.Kind == TrackSticker, oldA, newA, g)
			key := look{st.Size, c.Transform.Y, c.Transform.Scale}
			gr := same[key]
			if gr == nil {
				gr = &textGroup{k: 1, y: c.Transform.Y}
				same[key], groups = gr, append(groups, gr)
			}
			gr.items = append(gr.items, it)
			if it.need < textShrink-1e-9 && !it.free && !t.Hidden {
				long++
			}
			gr.k = min(gr.k, it.need)
		}
		out.Tracks[ti] = &n
	}
	for _, gr := range groups {
		for _, it := range gr.items {
			k := math.Max(textShrink, gr.k)
			if it.free {
				k = it.need
			}
			c := it.c
			var x, y warp
			for i := range it.poses {
				q := &it.poses[i]
				q.nw, q.nh = q.nw*k, q.nh*k
				x.add(q.x, q.hw, q.nw)
				y.add(q.y, q.hh, q.nh)
			}
			c.Style.Size *= g * k
			c.Transform.X, c.Transform.Y = x.at(c.Transform.X), y.at(c.Transform.Y)
			for j := range c.Keyframes {
				switch kf := &c.Keyframes[j]; kf.Property {
				case "x":
					kf.Value = x.at(kf.Value)
				case "y":
					kf.Value = y.at(kf.Value)
				}
			}
		}
	}
	separate(groups)
	return &out, long
}

// separate 让开折行以后才叠到一起的文字：下半屏的往上让，上半屏的往下让。本来就叠着的不管。
func separate(groups []*textGroup) {
	low := slices.DeleteFunc(slices.Clone(groups), func(g *textGroup) bool { return g.y >= 0 })
	high := slices.DeleteFunc(slices.Clone(groups), func(g *textGroup) bool { return g.y < 0 })
	slices.SortStableFunc(low, func(a, b *textGroup) int { return cmpFloat(a.y, b.y) })
	slices.SortStableFunc(high, func(a, b *textGroup) int { return cmpFloat(b.y, a.y) })
	for dir, side := range map[float64][]*textGroup{1: low, -1: high} {
		for i, g := range side {
			for range 4 { // 让开这一个可能又碰到下一个
				need := 0.0
				for _, o := range side[:i] {
					need = math.Max(need, clash(o, g, dir))
				}
				if need < 1e-6 {
					break
				}
				g.shift += need * dir
			}
			if g.shift == 0 {
				continue
			}
			for _, it := range g.items {
				it.c.Transform.Y += g.shift
				for j := range it.c.Keyframes {
					if it.c.Keyframes[j].Property == "y" {
						it.c.Keyframes[j].Value += g.shift
					}
				}
			}
		}
	}
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// clash：b 要往 dir 方向挪多少才不压着 a。只看静止不动、同时出现、原来没有叠着的。
func clash(a, b *textGroup, dir float64) (need float64) {
	for _, p := range a.items {
		for _, q := range b.items {
			if len(p.poses) != 1 || len(q.poses) != 1 || p.c.StartUs >= q.c.EndUs() || q.c.StartUs >= p.c.EndUs() {
				continue
			}
			u, v := p.poses[0], q.poses[0]
			if math.Abs(u.x-v.x) < (u.hw+v.hw)*0.95 && math.Abs(u.y-v.y) < (u.hh+v.hh)*0.85 {
				continue
			}
			if math.Abs(p.c.Transform.X-q.c.Transform.X) >= u.nw+v.nw {
				continue
			}
			gap := (q.c.Transform.Y + b.shift - p.c.Transform.Y) * dir // a 已经挪好了
			if gap < u.nh+v.nh {
				need = math.Max(need, u.nh+v.nh-gap)
			}
		}
	}
	return need
}

// cutPictures：裁切填满时会被裁到的画中画有几段。铺满画面的不算，裁的就是它们。
func cutPictures(p *Project, f *reframe) (n int) {
	wx, wy := float64(f.W)/float64(f.SW), float64(f.H)/float64(f.SH) // 看得见的范围，相对工程画面的半宽、半高
	for _, t := range p.Tracks {
		if t.Kind != TrackVideo || t.Hidden {
			continue
		}
		for _, o := range t.Clips {
			c := withAnim(o)
			sw, sh := float64(p.Width), float64(p.Height)
			if c.Compound != nil {
				sw, sh = float64(c.Compound.Width), float64(c.Compound.Height)
			} else if m := p.FindMedia(c.MediaID); m != nil && m.Width > 0 && m.Height > 0 {
				sw, sh = float64(m.Width), float64(m.Height)
			}
			if cr := c.Crop; cr != nil {
				sw, sh = sw*(1-cr.L-cr.R), sh*(1-cr.T-cr.B)
			}
			fit := math.Min(float64(p.Width)/sw, float64(p.Height)/sh)
			at := c.DurationUs / 2
			s, a := AnimValue(c, "scale", at)*fit, AnimValue(c, "rotation", at)*math.Pi/180
			mw, mh := 1.0, 1.0 // 蒙版外面看不见
			var mx, my float64
			if m := c.Mask; m != nil && !m.Invert && (m.Shape == "rect" || m.Shape == "circle") && m.W > 0 && m.H > 0 {
				mw, mh, mx, my = math.Min(1, m.W), math.Min(1, m.H), m.X, m.Y
			}
			cs, sn := math.Abs(math.Cos(a)), math.Abs(math.Sin(a))
			hw, hh := (sw*mw*cs+sh*mh*sn)*s/float64(p.Width), (sw*mw*sn+sh*mh*cs)*s/float64(p.Height)
			if hw >= 0.97 || hh >= 0.97 || AnimValue(c, "opacity", at) <= 0 {
				continue
			}
			x, y := math.Abs(AnimValue(c, "x", at)+mx*sw*s/float64(p.Width)), math.Abs(AnimValue(c, "y", at)+my*sh*s/float64(p.Height))
			if x+hw > wx+0.01 && wx < 0.999 && x-hw < 1 || y+hh > wy+0.01 && wy < 0.999 && y-hh < 1 {
				n++
			}
		}
	}
	return n
}
