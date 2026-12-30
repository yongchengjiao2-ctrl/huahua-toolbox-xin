package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// A bilingual upgrade supplies only the missing line for each existing cue.
// It never clears a track, replaces a user's transcript, or reruns ASR just
// to translate a transcript that is already on the timeline.
type missingCaption struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Text     string `json:"text"`
}
type captionTime struct{ start, end int64 }
type captionPair struct{ zh, en *Clip }

func dialogueText(c *Clip) string { return strings.Join(strings.Fields(c.Text), " ") }

func (e *Engine) upgradeSubtitles(ctx context.Context, login soundSession, d *dialogDraft, turn cutjob.DialogTurn, s *studioCommand, stage func(string)) (bool, error) {
	wanted := map[string]bool{}
	var ranges []dialogSpan
	var textOnly bool
	if !s.all {
		for _, id := range d.withSplits(turn.Selected) {
			tr, _, c := d.p.FindClip(id)
			if c == nil {
				continue
			}
			if tr.Kind == TrackText {
				wanted[id] = true
				textOnly = true
				continue
			}
			if c.Kind == "video" || c.Kind == "audio" {
				ranges = append(ranges, dialogSpan{c.StartUs, c.EndUs()})
			}
		}
		if len(turn.Selected) > 0 && !textOnly && len(ranges) == 0 {
			return false, nil
		}
	}
	ranges = mergeDialogSpans(ranges)
	accepted := func(c *Clip) bool {
		if textOnly {
			return wanted[c.ID]
		}
		if len(ranges) == 0 {
			return true
		}
		return slices.ContainsFunc(ranges, func(r dialogSpan) bool { return c.StartUs < r.end && r.start < c.EndUs() })
	}
	pairs := map[captionTime]captionPair{}
	var order []captionTime
	// Include matching counterpart cues when the user selects only one row.
	if textOnly {
		for id := range wanted {
			_, _, c := d.p.FindClip(id)
			pairs[captionTime{c.StartUs, c.EndUs()}] = captionPair{}
		}
	}
	hidden := map[string]int{}
	var visible []*Clip
	for _, tr := range d.p.Tracks {
		if tr.Kind != TrackText {
			continue
		}
		for _, c := range tr.Clips {
			if (!timedLabel(tr, c) && !wanted[c.ID]) || dialogueText(c) == "" {
				continue
			}
			key := captionTime{c.StartUs, c.EndUs()}
			pair, has := pairs[key]
			if !accepted(c) && !(textOnly && has) {
				continue
			}
			if tr.Hidden && !wanted[c.ID] && !subtitleTrackName.MatchString(tr.Name) {
				continue
			}
			if tr.Locked {
				return true, fmt.Errorf("字幕轨「%s」已锁定，请先解锁需要翻译的字幕", tr.Name)
			}
			if !has || pair.en == nil && pair.zh == nil {
				order = append(order, key)
			}
			for _, line := range strings.Split(c.Text, "\n") {
				switch subtitleScript(line) {
				case "zh":
					if pair.zh != nil && pair.zh != c {
						return true, errors.New("同一时间有多条中文字幕，请仅保留希望翻译的一轨可见")
					}
					pair.zh = c
				case "en":
					if pair.en != nil && pair.en != c {
						return true, errors.New("同一时间有多条英文字幕，请仅保留希望翻译的一轨可见")
					}
					pair.en = c
				}
			}
			if tr.Hidden {
				hidden[tr.ID]++
			}
			visible = append(visible, c)
			pairs[key] = pair
		}
	}
	if len(order) == 0 {
		return false, nil
	}
	slices.SortFunc(order, func(a, b captionTime) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	var sources []*Clip
	var cues []CaptionCue
	for i, at := range order {
		if i > 0 && order[i-1].end > at.start {
			return true, errors.New("字幕时间有重叠，请单独选中一轨字幕再补译，现有字幕已保留")
		}
		pair := pairs[at]
		if (pair.zh == nil) == (pair.en == nil) {
			continue
		}
		original := pair.en
		if original == nil {
			original = pair.zh
		}
		sources = append(sources, original)
		cues = append(cues, CaptionCue{StartUs: at.start, DurationUs: at.end - at.start, Text: dialogueText(original)})
	}
	for _, tr := range d.p.Tracks {
		if n := hidden[tr.ID]; n > 0 {
			if n != len(tr.Clips) {
				return true, errors.New("已有对应字幕位于隐藏轨。请先显示该轨，或选中全部字幕后恢复双语")
			}
			if err := d.add(mustOp("set_track", map[string]any{"trackId": tr.ID, "hidden": false}), "恢复已有的另一语言字幕，不重复翻译"); err != nil {
				return true, err
			}
		}
	}
	if len(cues) > 0 {
		if !turn.Translate {
			return true, errors.New("本轮需要补译已有对白。请允许翻译文字后重试，未上传音视频")
		}
		stage(fmt.Sprintf("沿用已有时间码，补译 %d 条字幕", len(cues)))
		lines, err := e.translateDialog(ctx, login, d.p, cues, stage)
		if err != nil {
			return true, err
		}
		additions := make([]missingCaption, len(lines))
		for i, line := range lines {
			v := missingCaption{ID: sources[i].ID, Language: "zh", Text: line.ZH}
			if subtitleScript(cues[i].Text) == "zh" {
				v.Language, v.Text = "en", line.EN
			}
			if s.clean {
				v.Text = cleanStudioText(v.Text)
			}
			if !translatedLanguage(v.Text, v.Language) {
				return true, fmt.Errorf("第 %d 条没有收到有效的另一种语言，原字幕未改动，请重试", i+1)
			}
			additions[i] = v
		}
		if err := d.add(mustOp("complete_subtitles", map[string]any{"lines": additions}), fmt.Sprintf("按原时间码补上 %d 条译文，保留已有字幕", len(lines))); err != nil {
			return true, err
		}
		d.notes = append(d.notes, "只新增缺少的语言，保留原字幕轨、断句和样式。")
	} else {
		d.notes = append(d.notes, "已有对应的双语字幕，未重复添加或请求翻译。")
	}
	if s.clean {
		for _, c := range visible {
			clean := cleanStudioText(c.Text)
			if clean != "" && clean != c.Text {
				if err := d.add(mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"text": clean}}), "仅去除原字幕标点"); err != nil {
					return true, err
				}
			}
		}
	}
	return true, nil
}

func translatedLanguage(text, lang string) bool {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\r\n") {
		return false
	}
	if lang == "zh" {
		return strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	}
	return lang == "en" && strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Latin, r) }) && !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

func textHalfHeight(c *Clip) float64 {
	size, line := .05, bilingualLine
	if c.Style != nil {
		if c.Style.Size > 0 {
			size = c.Style.Size
		}
		if c.Style.LineHeight > 0 {
			line = c.Style.LineHeight
		}
	}
	scale := c.Transform.Scale
	if scale <= 0 {
		scale = 1
	}
	return size * line * scale * float64(strings.Count(c.Text, "\n")+1)
}

func opCompleteSubtitles(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Lines []missingCaption `json:"lines"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if len(a.Lines) == 0 || len(a.Lines) > 4000 {
		return nil, errors.New("请分段选择要补译的字幕")
	}
	byLang := map[string]*Track{}
	result := &OpResult{}
	seen := map[string]bool{}
	en, zh := bilingualSizes(p)
	for _, v := range a.Lines {
		tr, _, src := p.FindClip(v.ID)
		if src == nil || tr.Kind != TrackText || tr.Hidden || tr.Locked || seen[v.ID] || src.DurationUs <= 0 || !translatedLanguage(v.Text, v.Language) || len([]rune(v.Text)) > 400 || v.Language == subtitleScript(src.Text) {
			return nil, errors.New("字幕选区或翻译已变化，请核对原文后重试")
		}
		seen[v.ID] = true
		for _, other := range p.Tracks {
			if other.Kind != TrackText || other.Hidden {
				continue
			}
			for _, c := range other.Clips {
				if c.ID != src.ID && timedLabel(other, c) && c.StartUs < src.EndUs() && src.StartUs < c.EndUs() {
					return nil, errors.New("选区已存在另一条字幕，未重复添加，请先核对相应字幕轨")
				}
			}
		}
		cue := BilingualCue{StartUs: src.StartUs, DurationUs: src.DurationUs, EN: dialogueText(src), ZH: v.Text}
		if v.Language == "en" {
			cue.EN, cue.ZH = v.Text, dialogueText(src)
		}
		pieces, err := wrapDialogBilingual(p, []BilingualCue{cue})
		if err != nil || len(pieces) != 1 {
			return nil, errors.New("字幕太长，无法在原时间码补译，请先缩短单条文字")
		}
		piece := pieces[0]
		text, size, direction, name := piece.ZH, zh, -1., trackChinese+" · 补译"
		if v.Language == "en" {
			text, size, direction, name = piece.EN, en, 1, trackEnglish+" · 补译"
		}
		style := defaultTextStyle()
		style.Size = size * piece.scale / float64(max(1, p.Height))
		c := &Clip{ID: newID("c"), Kind: "caption", Text: text, Style: style, StartUs: src.StartUs, DurationUs: src.DurationUs, LinkedTo: src.LinkedTo, Speed: 1, Volume: 1, Transform: defaultTransform()}
		height := textHalfHeight(c)
		gap := textHalfHeight(src) + height + .012
		y := src.Transform.Y + direction*gap
		if math.Abs(y)+height > .98 {
			y = src.Transform.Y - direction*gap
		}
		if math.Abs(y)+height > .99 {
			return nil, errors.New("字幕空间不足，请先缩小字号或调整原字幕位置")
		}
		c.Transform.Y = y
		dst := byLang[v.Language]
		if dst == nil {
			dst = addTrack(p, TrackText, name)
			byLang[v.Language] = dst
		}
		dst.Clips = append(dst.Clips, c)
		if result.TrackID == "" {
			result.TrackID = dst.ID
			result.AtUs = c.StartUs
		}
		result.ClipIDs = append(result.ClipIDs, c.ID)
	}
	return result, nil
}
