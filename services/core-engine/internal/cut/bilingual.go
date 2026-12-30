package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// 中英双语字幕：两条独立的文本轨，英文在上、中文在下，每条时间完全一致，每种语言各占一行。
// 文字不会自动换行，所以在这里按画幅定字号，放不下的长句两种语言同步拆开。

const (
	trackEnglish = "English"
	trackChinese = "中文"

	bilingualEN   = 46.0 // 字号，以短边 1080 的画面计
	bilingualZH   = 60.0
	bilingualY    = 0.80 // 中文那行的中心，0 最上
	bilingualWide = 0.86 // 一行最多占画面宽度的多少
	bilingualLine = 1.25 // 和 textdraw.ts 的行高一致
	bilingualPart = 500_000
	bilingualMin  = 0.55 // 时间太短拆不开时，最多缩到这个比例
)

type BilingualCue struct {
	StartUs    int64  `json:"startUs"`
	DurationUs int64  `json:"durationUs"`
	EN         string `json:"en"`
	ZH         string `json:"zh"`
}

// textEm 估算粗体文字的宽度，单位是字号。宁可估宽一点，也不能画出画面。
func textEm(s string) (w float64) {
	for _, r := range s {
		switch {
		case r == ' ':
			w += 0.3
		case strings.ContainsRune("iIljtfr.,;:'|!()[]’‘", r):
			w += 0.4
		case strings.ContainsRune("mwMW@%", r):
			w += 1
		case r < 0x250:
			if unicode.IsUpper(r) {
				w += 0.78
			} else {
				w += 0.64
			}
		default:
			w += 1.02
		}
	}
	return w
}

// breakTokens 把一句话切成不能再拆的小块：英文按词，中文按字，标点跟着前一块。
func breakTokens(s string) (out []string) {
	const closing = "，。！？；：、）》」』”’…,.!?;:)]%"
	word := false
	for _, r := range s {
		latin := r < 0x2E80 && !unicode.IsSpace(r)
		switch {
		case len(out) == 0:
			out = append(out, string(r))
		case unicode.IsSpace(r):
			out[len(out)-1] += string(r)
			latin = false
		case strings.ContainsRune(closing, r) || latin && word:
			out[len(out)-1] += string(r)
		default:
			out = append(out, string(r))
		}
		word = latin
	}
	return out
}

// splitText 拆成 n 份，尽量一样长；pause 越大越愿意为了断在标点后而不一样长。拆不出 n 份时返回空。
func splitText(s string, n int, pause float64) []string {
	tokens := breakTokens(s)
	if n < 2 {
		return []string{s}
	}
	if len(tokens) < n {
		return nil
	}
	ends := make([]float64, len(tokens))
	at := 0.0
	for i, t := range tokens {
		at += textEm(t)
		ends[i] = at
	}
	out, from := []string{}, 0
	for i := 1; i < n; i++ {
		target := at * float64(i) / float64(n)
		best, score := -1, math.Inf(1)
		for j := from; j < len(tokens)-(n-i); j++ { // 后面每份至少留一块
			d := math.Abs(ends[j]-target) / at * float64(n)
			if last := []rune(strings.TrimSpace(tokens[j])); len(last) > 0 && strings.ContainsRune("，。！？；：、…,.!?;:", last[len(last)-1]) {
				d -= pause
			}
			if d < score {
				best, score = j, d
			}
		}
		out = append(out, strings.TrimSpace(strings.Join(tokens[from:best+1], "")))
		from = best + 1
	}
	return append(out, strings.TrimSpace(strings.Join(tokens[from:], "")))
}

func bilingualSizes(p *Project) (en, zh float64) {
	k := float64(min(p.Width, p.Height)) / 1080
	return bilingualEN * k, bilingualZH * k
}

type bilingualPiece struct {
	BilingualCue
	scale float64
}

// layoutBilingual 逐条检查宽度，放不下就两种语言一起拆成同样多份。
func layoutBilingual(p *Project, cues []BilingualCue) []bilingualPiece {
	enPx, zhPx := bilingualSizes(p)
	room := bilingualWide * float64(p.Width)
	var out []bilingualPiece
	for _, cue := range cues {
		fits := func(parts []string, px float64) bool {
			return !slices.ContainsFunc(parts, func(s string) bool { return textEm(s)*px > room })
		}
		limit := int(max(1, min(12, cue.DurationUs/bilingualPart)))
		n, en, zh := 1, []string{cue.EN}, []string{cue.ZH}
		for i := 1; i <= limit; i++ {
			// 先试断在标点上，那样放不下再往平均里收
			split := func(s string, px float64) (parts []string) {
				for _, pause := range []float64{0.6, 0.3, 0} {
					if parts = splitText(s, i, pause); parts == nil || fits(parts, px) {
						break
					}
				}
				return parts
			}
			a, b := split(cue.EN, enPx), split(cue.ZH, zhPx)
			// 一种语言太短拆不开时，整句停留到这几条结束
			if a == nil && fits([]string{cue.EN}, enPx) {
				a = slices.Repeat([]string{cue.EN}, i)
			}
			if b == nil && fits([]string{cue.ZH}, zhPx) {
				b = slices.Repeat([]string{cue.ZH}, i)
			}
			if a == nil || b == nil {
				break
			}
			n, en, zh = i, a, b
			if fits(a, enPx) && fits(b, zhPx) {
				break
			}
		}
		// 按读出来的长短分时间
		weight, total := make([]float64, n), 0.0
		for i := range n {
			weight[i] = max(textEm(en[i])/textEm(cue.EN), textEm(zh[i])/textEm(cue.ZH), 0.05)
			total += weight[i]
		}
		start, done := cue.StartUs, 0.0
		for i := range n {
			done += weight[i]
			end := cue.StartUs + int64(math.Round(float64(cue.DurationUs)*done/total))
			widest := max(textEm(en[i])*enPx, textEm(zh[i])*zhPx)
			out = append(out, bilingualPiece{BilingualCue{start, end - start, en[i], zh[i]}, min(1, max(bilingualMin, room/widest))})
			start = end
		}
	}
	return out
}

func opSetBilingualCaptions(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Cues    []BilingualCue `json:"cues"`
		Replace bool           `json:"replace"`
		Y       *float64       `json:"y"` // 中文那行的位置，0 最上，1 最下
		Exact   bool           `json:"exact"`
		Wrap    bool           `json:"wrap,omitempty"` // 对话字幕保留听写断句，只在同一条里换行。
	}](raw)
	if err != nil {
		return nil, err
	}
	if len(a.Cues) == 0 {
		return nil, errors.New("没有字幕内容")
	}
	cues := slices.Clone(a.Cues)
	for i := range cues {
		c := &cues[i]
		c.EN, c.ZH = strings.Join(strings.Fields(c.EN), " "), strings.Join(strings.Fields(c.ZH), " ")
		if c.EN == "" || c.ZH == "" {
			return nil, fmt.Errorf("第 %d 条字幕要同时有英文和中文", i+1)
		}
		if c.StartUs < 0 || c.DurationUs < 100_000 {
			return nil, fmt.Errorf("第 %d 条字幕的时间不对", i+1)
		}
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].StartUs < cues[j].StartUs })
	for i := 1; i < len(cues); i++ {
		if prev := cues[i-1]; prev.StartUs+prev.DurationUs > cues[i].StartUs {
			if prev.StartUs+prev.DurationUs > cues[i].StartUs+50_000 {
				return nil, fmt.Errorf("%.2f 秒处两条字幕时间重叠", sec(cues[i].StartUs))
			}
			cues[i-1].DurationUs = cues[i].StartUs - prev.StartUs // 只差一点点是取整造成的
		}
	}
	if !a.Exact {
		leadCues(p, nil, len(cues), func(i int) (int64, int64) { return cues[i].StartUs, cues[i].DurationUs },
			func(i int, s, d int64) { cues[i].StartUs, cues[i].DurationUs = s, d })
	}
	y := bilingualY
	if a.Y != nil {
		y = min(0.92, max(0.3, *a.Y))
	}
	var tracks [2]*Track
	for i, name := range []string{trackEnglish, trackChinese} {
		for _, t := range p.Tracks {
			if t.Kind == TrackText && t.Name == name {
				tracks[i] = t
			}
		}
		if tracks[i] == nil {
			tracks[i] = addTrack(p, TrackText, name)
		}
		if tracks[i].Locked {
			return nil, fmt.Errorf("「%s」字幕轨已锁定", name)
		}
		if a.Replace {
			tracks[i].Clips = []*Clip{}
		}
		tracks[i].Hidden = false
	}
	for _, t := range p.Tracks {
		if t.Kind != TrackText || t.Hidden {
			continue
		}
		for _, c := range cues {
			if t != tracks[0] && t != tracks[1] && !slices.ContainsFunc(t.Clips, func(x *Clip) bool { return x.Kind == "caption" }) {
				continue
			}
			if overlaps(t, c.StartUs, c.DurationUs, "") {
				return nil, fmt.Errorf("%.2f 秒处「%s」轨已有字幕，会叠在一起。先删掉重叠的，或者用 replace 整轨替换", sec(c.StartUs), t.Name)
			}
		}
	}
	// 放到最上层：后加的空镜、画中画都盖不住字幕
	p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == tracks[0] || t == tracks[1] })
	p.Tracks = append([]*Track{tracks[0], tracks[1]}, p.Tracks...)

	enPx, zhPx := bilingualSizes(p)
	h := float64(max(p.Height, 1))
	enY := y - (enPx+zhPx)*bilingualLine/2/h
	res := &OpResult{TrackID: tracks[0].ID, AtUs: cues[0].StartUs}
	var pieces []bilingualPiece
	if a.Wrap {
		pieces, err = wrapDialogBilingual(p, cues)
		if err != nil {
			return nil, err
		}
	} else {
		pieces = layoutBilingual(p, cues)
	}
	for _, v := range pieces {
		yZH, yEN := y, enY
		if a.Wrap {
			// Anchor the bottom line. An English line break should never
			// push the Chinese reading position up and down.
			zhExtra := float64(strings.Count(v.ZH, "\n")) * zhPx * bilingualLine * v.scale / h
			enExtra := float64(strings.Count(v.EN, "\n")) * enPx * bilingualLine * v.scale / h
			yZH -= zhExtra / 2
			yEN -= zhExtra + enExtra/2
		}
		for i, line := range []struct {
			text  string
			px, y float64
		}{{v.EN, enPx, yEN}, {v.ZH, zhPx, yZH}} {
			st := defaultTextStyle()
			st.Size = line.px * v.scale / h
			c := &Clip{ID: newID("c"), Kind: "caption", Text: line.text, StartUs: v.StartUs, DurationUs: v.DurationUs, Speed: 1, Volume: 1, Transform: defaultTransform(), Style: st}
			c.Transform.Y = 1 - 2*line.y
			tracks[i].Clips = append(tracks[i].Clips, c)
			res.ClipIDs = append(res.ClipIDs, c.ID)
		}
	}
	sortClips(tracks[0])
	sortClips(tracks[1])
	res.Info = fmt.Sprintf("%d 条中英字幕", len(pieces))
	return res, nil
}

// A long English sentence can fit beside a short Chinese translation by
// wrapping it in place. Splitting both at equal character counts would
// flash fragments of a Chinese word on separate frames. Retain the exact
// speech boundaries and give the two languages independent line breaks.
func wrapDialogBilingual(p *Project, cues []BilingualCue) ([]bilingualPiece, error) {
	enPx, zhPx := bilingualSizes(p)
	room := bilingualWide * float64(p.Width)
	wrap := func(s string, px float64, limit int) (string, float64) {
		best, scale := s, min(1.0, room/(px*textEm(s)))
		if scale >= .93 {
			return best, scale
		}
		for n := 2; n <= limit; n++ {
			for _, pause := range []float64{.45, .15, 0} {
				parts := splitText(s, n, pause)
				if len(parts) == 0 {
					break
				}
				widest := 0.
				for _, l := range parts {
					widest = max(widest, textEm(l)*px)
				}
				k := min(1., room/widest)
				if k > scale {
					best, scale = strings.Join(parts, "\n"), k
				}
				if scale >= .95 {
					return best, scale
				}
			}
			if scale >= .80 {
				break
			}
		}
		return best, scale
	}
	pieces := make([]bilingualPiece, 0, len(cues))
	for _, cue := range cues {
		en, ke := wrap(cue.EN, enPx, 3)
		zh, kz := wrap(cue.ZH, zhPx, 2)
		scale := min(ke, kz)
		if scale < bilingualMin {
			return nil, fmt.Errorf("%.2f 秒处的字幕过长，请缩短这句对白再试", sec(cue.StartUs))
		}
		cue.EN, cue.ZH = en, zh
		pieces = append(pieces, bilingualPiece{cue, scale})
	}
	return pieces, nil
}
