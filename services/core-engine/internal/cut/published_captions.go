package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/cutjob"
)

const captionMinUs = 100_000

// asrSegments 取出识别结果里带时间的分段。云端有两种写法：result.segments，
// 或者文字本身是 {"transcript","segmentsSeconds"}。text 是去掉包装后的纯文字。
func asrSegments(r cutjob.Result) (segs []cutjob.Segment, text string) {
	text = strings.TrimSpace(r.Text)
	var v struct {
		Transcript string `json:"transcript"`
		Segments   []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segmentsSeconds"`
	}
	wrapped := strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &v) == nil && len(v.Segments) > 0
	if wrapped {
		text = strings.TrimSpace(v.Transcript)
	}
	if len(r.Segments) > 0 {
		return r.Segments, text
	}
	if wrapped {
		for _, s := range v.Segments {
			segs = append(segs, cutjob.Segment{Start: int64(math.Round(s.Start * 1e6)), End: int64(math.Round(s.End * 1e6)), Text: s.Text})
		}
	}
	return segs, text
}

// captionSentences 按句末标点断句，标点留在句尾。
func captionSentences(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	runes := []rune(s)
	for i, r := range runes {
		if r == '\n' {
			flush()
			continue
		}
		b.WriteRune(r)
		end := strings.ContainsRune("。！？；!?;…", r)
		if r == '.' { // 3.5、example.com 不断开
			end = i+1 == len(runes) || runes[i+1] == ' '
		}
		if end && (i+1 == len(runes) || !strings.ContainsRune("。！？；!?;….”’」』）)\"'", runes[i+1])) {
			flush()
		} else if !end && i > 0 && strings.ContainsRune("”’」』）)\"", r) && strings.ContainsRune("。！？；!?;…", runes[i-1]) {
			flush()
		}
	}
	flush()
	return out
}

// spreadText 把几句话按字数分到一段时间里。
func spreadText(lines []string, a, b int64) []CaptionCue {
	total := 0
	for _, l := range lines {
		total += utf8.RuneCountInString(l)
	}
	if total == 0 || b <= a {
		return nil
	}
	var out []CaptionCue
	at, used := a, 0
	for _, l := range lines {
		used += utf8.RuneCountInString(l)
		end := a + int64(float64(b-a)*float64(used)/float64(total))
		out = append(out, CaptionCue{StartUs: at, DurationUs: end - at, Text: l})
		at = end
	}
	return out
}

// segmentCues 把分段换算成时间线上的字幕。
// 带素材编号的分段是素材时间：每个用到这段素材的片段各写一份，按裁剪和变速换算，超出片段的部分截掉。
// 不带编号的分段来自整条时间线的混音，已经是时间线时间。
func segmentCues(p *Project, segs []cutjob.Segment, limit int64) []CaptionCue {
	var out []CaptionCue
	add := func(a, b int64, text, link string) {
		if b-a < captionMinUs {
			return
		}
		for _, cue := range spreadText(captionSentences(text), a, b) {
			cue.LinkedTo = link
			out = append(out, cue)
		}
	}
	for _, s := range segs {
		if s.End <= s.Start || strings.TrimSpace(s.Text) == "" {
			continue
		}
		if s.MediaID == "" {
			add(max(0, s.Start), min(s.End, limit), s.Text, "")
			continue
		}
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				if c.MediaID != s.MediaID || !clipAudible(p, t, c) {
					continue
				}
				lo, hi := clipSourceRange(c)
				from, to := math.Max(lo, float64(s.Start)), math.Min(hi, float64(s.End))
				// 只剩一个尾巴的不写：裁掉大半的句子写上去也对不上声音
				if to-from < math.Min(float64(s.End-s.Start)/2, 0.3e6) {
					continue
				}
				a, b := sourceToTimeline(c, from), sourceToTimeline(c, to)
				if a > b {
					a, b = b, a
				}
				add(a, b, s.Text, c.ID)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartUs < out[j].StartUs })
	// 同一时刻只留一条：视频原声和分离出来的原声会各算一份；轻微重叠的截短
	kept := out[:0]
	for _, c := range out {
		if n := len(kept); n > 0 {
			prev := &kept[n-1]
			if over := prev.StartUs + prev.DurationUs - c.StartUs; over > 0 {
				if c.Text == prev.Text && over*2 > c.DurationUs {
					continue
				}
				if c.StartUs-prev.StartUs >= captionMinUs {
					prev.DurationUs = c.StartUs - prev.StartUs
				} else {
					end := c.StartUs + c.DurationUs
					c.StartUs = prev.StartUs + prev.DurationUs
					if c.DurationUs = end - c.StartUs; c.DurationUs < captionMinUs {
						continue
					}
				}
			}
		}
		kept = append(kept, c)
	}
	return kept
}

// estimatedCues：云端只给了文字、没有分段时间时，按句拆开，按字数排进有人声的区间。时间是估算的。
func estimatedCues(p *Project, text string, limit int64) []CaptionCue {
	lines := captionSentences(text)
	spans, _ := voiceSpans(p, nil)
	var total int64
	for i := range spans {
		spans[i].b = min(spans[i].b, limit)
		total += max(0, spans[i].b-spans[i].a)
	}
	if total <= 0 {
		spans, total = []timeSpan{{0, limit}}, limit
	}
	// 先排在首尾相接的人声时间上，再映射回时间线；一条字幕不跨过没有人声的空档
	at := func(v int64, end bool) int64 {
		for _, s := range spans {
			n := s.b - s.a
			if n <= 0 {
				continue
			}
			if v < n || end && v == n {
				return s.a + v
			}
			v -= n
		}
		return spans[len(spans)-1].b
	}
	var out []CaptionCue
	for _, cue := range spreadText(lines, 0, total) {
		a, b := at(cue.StartUs, false), at(cue.StartUs+cue.DurationUs, true)
		for _, s := range spans {
			if a >= s.a && a < s.b {
				b = min(b, s.b)
			}
		}
		if b-a < captionMinUs {
			b = min(limit, a+captionMinUs)
		}
		out = append(out, CaptionCue{StartUs: a, DurationUs: b - a, Text: cue.Text})
	}
	return out
}

// captionOps 写入字幕。已有字幕和新字幕时间重叠时另建一条字幕轨，不覆盖用户改过的字幕。
func captionOps(p *Project, cues []CaptionCue) []Op {
	var current *Track
	for _, t := range p.Tracks {
		if t.Kind == TrackText && t.Name == "字幕" {
			current = t
		}
	}
	var ops []Op
	if current != nil && (current.Locked || slices.ContainsFunc(cues, func(c CaptionCue) bool { return overlaps(current, c.StartUs, c.DurationUs, "") })) {
		ops = append(ops, mustOp("add_track", map[string]any{"kind": TrackText, "name": "字幕"}))
	}
	return append(ops, mustOp("set_captions", map[string]any{"cues": cues}))
}

// asrOps 识别结果 → 逐句字幕。estimated 表示时间是估算的。
func asrOps(p *Project, r cutjob.Result) (ops []Op, estimated bool, err error) {
	limit := p.DurationUs()
	if limit <= 0 { // 时间线还是空的：识别的是唯一那份素材
		for _, m := range p.Media {
			limit = max(limit, m.DurationUs)
		}
	}
	segs, text := asrSegments(r)
	cues := segmentCues(p, segs, limit)
	if len(cues) == 0 {
		if text == "" || limit <= 0 {
			return nil, false, errors.New("没有识别到人声")
		}
		cues, estimated = estimatedCues(p, text, limit), true
	}
	if len(cues) == 0 {
		return nil, false, errors.New("没有识别到人声")
	}
	return captionOps(p, cues), estimated, nil
}

// translateScript：有字幕时送去翻译的是带编号的字幕，不是剧本，译文才能对回原来的时间。
func translateScript(p *Project) string {
	var b strings.Builder
	for i, c := range textClips(p, nil) {
		fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(strings.Fields(c.Text), " "))
	}
	return b.String()
}

// translateOps 译文逐条对回原字幕的时间，写到单独一条轨道（直接建在 work 上），原字幕保留。
// 没有字幕时送去翻译的是剧本，仍写成一段文字。
func translateOps(work *Project, text string) ([]Op, error) {
	src := textClips(work, nil)
	if len(src) == 0 {
		return []Op{mustOp("add_text", map[string]any{"text": text, "startUs": 0, "durationUs": max(work.DurationUs(), 3*Second)})}, nil
	}
	var lines []string
	got := map[int]string{}
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		lines = append(lines, line)
		if m := reNumbered.FindStringSubmatch(line); m != nil {
			if n, _ := strconv.Atoi(m[1]); n >= 1 && n <= len(src) && strings.TrimSpace(m[2]) != "" {
				got[n-1] = strings.TrimSpace(m[2])
			}
		}
	}
	if len(got) == 0 { // 完全没按编号返回：行数一致才按顺序对
		if len(lines) != len(src) {
			return nil, fmt.Errorf("译文有 %d 行，字幕有 %d 条，对不上，没有写入", len(lines), len(src))
		}
		for i, l := range lines {
			got[i] = l
		}
	}
	if len(got) < len(src) {
		return nil, fmt.Errorf("译文缺少 %d 条字幕，没有写入", len(src)-len(got))
	}
	track := addTrack(work, TrackText, "译文字幕")
	ops := make([]Op, 0, len(src))
	for i, c := range src {
		style := defaultTextStyle()
		if c.Style != nil {
			cp := *c.Style
			style = &cp
		}
		style.Size *= 0.8
		ops = append(ops, mustOp("add_text", map[string]any{"text": got[i], "trackId": track.ID, "startUs": c.StartUs, "durationUs": c.DurationUs, "style": style, "y": c.Transform.Y - 0.08}))
	}
	return ops, nil
}
