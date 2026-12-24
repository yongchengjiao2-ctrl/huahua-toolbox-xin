package cut

import (
	"errors"
	"math"
	"slices"
	"sort"
)

// 选定区域导出：入点、出点对齐到帧，成片和声音照整条时间线算完再截；剪映草稿没有渲染这一步，要把片段裁到区域里。

// exportRegion 规整导出区域。都不填（或正好是整条）返回 0, 0；对齐到帧，出点不超过片尾。
func exportRegion(p *Project, start, end int64, fps int) (int64, int64, error) {
	total := p.DurationUs()
	if start <= 0 && (end <= 0 || end >= total) {
		return 0, 0, nil
	}
	if end <= 0 || end > total {
		end = total
	}
	if start < 0 {
		start = 0
	}
	if start >= total {
		return 0, 0, errors.New("选定区域在片尾之后，没有内容可以导出")
	}
	grid := func(us int64) int64 { return frameUs(frameOf(us, fps), fps) }
	start = grid(start)
	if end < total {
		end = grid(end)
	}
	if frameOf(end, fps) <= frameOf(start, fps) {
		return 0, 0, errors.New("选定区域不到一帧，请重新选择入点和出点")
	}
	return start, end, nil
}

func frameOf(us int64, fps int) int64 { return int64(math.Round(float64(us) * float64(fps) / 1e6)) }
func frameUs(f int64, fps int) int64  { return int64(math.Round(float64(f) * 1e6 / float64(fps))) }

// regionProject 返回只含 [from, to) 的草稿副本，时间从 0 开始。整轨音量和压低先按整条时间线合进片段，
// 裁在淡入淡出中间的换成音量关键帧，这样切口处的声音和整条导出同一时刻一样。
func regionProject(p *Project, spans voiceMap, from, to int64) (*Project, []string) {
	out := cloneProject(p)
	var notes []string
	for ti, t := range out.Tracks {
		var kept []*Clip
		for i, c := range t.Clips {
			s, e := max(c.StartUs, from), min(c.EndUs(), to)
			if e <= s {
				continue
			}
			l0, l1 := s-c.StartUs, e-c.StartUs
			if tr := c.Transition; tr != nil && tr.DurationUs > 0 && t.Kind == TrackVideo {
				if c.StartUs <= from && from < c.StartUs+tr.DurationUs || to < c.StartUs+min(tr.DurationUs, c.DurationUs) {
					notes = append(notes, "选定区域的边界落在转场中间，剪映草稿里这处转场不完整（MP4 等成片不受影响）")
				}
			}
			n := *mixedClip(p, p.Tracks[ti], p.Tracks[ti].Clips[i], spans.of(p.Tracks[ti].Clips[i]))
			n.DuckDB, n.DuckUnder = 0, nil
			n = *withAnim(&n) // 入场出场按原来的片段长度展开，再裁
			n.Anim = nil
			bakeFades(&n, l0, l1)
			retime(&n, l0, l1)
			n.StartUs = s - from
			if l0 > 0 || s == from {
				n.Transition = nil
			}
			if l0 > 0 && n.Style != nil && n.Style.Animation != "" {
				st := *n.Style
				if a, ok := jyTextIntros[st.Animation]; st.Animation == "karaoke" || ok && l0 < a.durUs {
					notes = append(notes, "选定区域从文字入场动画中间开始，剪映草稿里这段文字不带入场动画（MP4 等成片不受影响）")
				}
				st.Animation = ""
				n.Style = &st
			}
			kept = append(kept, &n)
		}
		t.Clips, t.VolumeDB = append([]*Clip{}, kept...), 0
	}
	marks := []*Marker{}
	for _, m := range out.Markers {
		if m.AtUs >= from && m.AtUs < to {
			m.AtUs -= from
			marks = append(marks, m)
		}
	}
	out.Markers = marks
	return out, notes
}

// bakeFades：只剩一部分的淡入 / 淡出换成音量关键帧；完整保留的不动，整段裁掉的去掉。
func bakeFades(c *Clip, l0, l1 int64) {
	dur, in, out := c.DurationUs, c.FadeInUs, c.FadeOutUs
	if l0 >= in {
		in = 0
	}
	if l1 <= dur-out {
		out = 0
	}
	if (in == 0 || l0 == 0 && l1 >= in) && (out == 0 || l1 == dur && l0 <= dur-out) {
		if l0 > 0 {
			c.FadeInUs = 0
		}
		if l1 < dur {
			c.FadeOutUs = 0
		}
		return
	}
	in, out = c.FadeInUs, c.FadeOutUs
	at := map[int64]bool{0: true, dur: true}
	ramp := func(a, b int64) { // 音量本身也在变时，乘积不是直线，多取几个点
		for i := int64(0); i <= 10; i++ {
			at[a+(b-a)*i/10] = true
		}
	}
	if in > 0 {
		ramp(0, min(in, dur))
	}
	if out > 0 {
		ramp(max(0, dur-out), dur)
	}
	for _, b := range keyBreakpointsOf(c, "volume") {
		if b > 0 && b < dur {
			at[b] = true
		}
	}
	var keys []Keyframe
	for t := range at {
		v := AnimValue(c, "volume", t)
		if in > 0 && t < in {
			v *= float64(t) / float64(in)
		}
		if out > 0 && t > dur-out {
			v *= float64(dur-t) / float64(out)
		}
		keys = append(keys, Keyframe{AtUs: t, Property: "volume", Value: v})
	}
	for _, k := range c.Keyframes {
		if k.Property != "volume" {
			keys = append(keys, k)
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].AtUs < keys[j].AtUs })
	c.Keyframes, c.FadeInUs, c.FadeOutUs = keys, 0, 0
}

func keyBreakpointsOf(c *Clip, prop string) []int64 {
	keys := propKeys(c, prop)
	if len(keys) == 0 {
		return nil
	}
	var out []int64
	for _, b := range keyBreakpoints(keys) {
		out = append(out, int64(math.Round(b.t*1e6)))
	}
	return out
}

// textGroupsIn 只留下 [from, to) 里有文字的分组，别处的文字不用请界面画。
func textGroupsIn(p *Project, from, to int64) ([]string, map[string][]*Track) {
	keys, groups := TextGroups(p)
	kept := keys[:0]
	for _, k := range keys {
		if slices.ContainsFunc(groups[k], func(t *Track) bool {
			return slices.ContainsFunc(t.Clips, func(c *Clip) bool { return c.StartUs < to && c.EndUs() > from })
		}) {
			kept = append(kept, k)
		}
	}
	return kept, groups
}
