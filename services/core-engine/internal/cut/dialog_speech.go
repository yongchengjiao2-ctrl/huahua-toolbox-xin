package cut

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func (e *Engine) hearDialog(ctx context.Context, p *Project, m *Media, stage func(string)) ([]SpeechSeg, error) {
	if a := e.analysisOf(p.ID, m.ID); a != nil && a.has("speech") && a.SpeechBy == e.Speech.Status().Engine {
		return a.Speech, nil
	}
	if !e.Speech.Ready() {
		return nil, errors.New(speechReason(e.Speech.Status()) + "，请安装完成后重试这条指令")
	}
	got, err := e.localSpeech(ctx, p.ID, m, func(text string, v float64) {
		if ctx.Err() == nil {
			stage(fmt.Sprintf("本机语音识别 · %s %.0f%%", text, v*100))
		}
	})
	if err != nil {
		return nil, fmt.Errorf("本机听写失败，%w", err)
	}
	return got, nil
}

// A repeated take must be covered by an earlier take, not just share its
// opening. Prefer keeping material to losing a unique ending or a silent shot.
func speechShingles(lines []SpeechSeg) map[string]bool {
	var words []rune
	for _, l := range lines {
		for _, r := range l.Text {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				words = append(words, unicode.ToLower(r))
			}
		}
	}
	sig := map[string]bool{}
	for i := 4; i <= len(words); i++ {
		sig[string(words[i-4:i])] = true
	}
	return sig
}
func coveredTake(earlier []map[string]bool, next map[string]bool) bool {
	if len(next) < 32 {
		return false
	}
	for _, prev := range earlier {
		n := 0
		for gram := range next {
			if prev[gram] {
				n++
			}
		}
		if n*100 >= len(next)*91 {
			return true
		}
	}
	return false
}

func (e *Engine) dialogAssembly(ctx context.Context, d *dialogDraft, t cutjob.DialogTurn, dedupe bool, stage func(string)) error {
	if d.p.DurationUs() != 0 || len(t.Bin) == 0 {
		return errors.New("自动排片仅用于已导入视频的空时间线")
	}
	var used []map[string]bool
	var skipped []string
	var at int64
	for i, f := range t.Bin {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m := d.p.FindMedia(f.ID)
		if m == nil || m.Kind != "video" || m.DurationUs != f.Duration {
			return errChanged
		}
		if dedupe && m.HasAudio && len(t.Bin) > 1 {
			stage(fmt.Sprintf("本机核对重复对白 %d/%d", i+1, len(t.Bin)))
			lines, err := e.hearDialog(ctx, d.p, m, stage)
			if err != nil {
				return err
			}
			sig := speechShingles(lines)
			if coveredTake(used, sig) {
				skipped = append(skipped, fmt.Sprint(i+1))
				continue
			}
			used = append(used, sig)
		}
		if err := d.add(mustOp("add_clip", map[string]any{"mediaId": m.ID, "startUs": at}), fmt.Sprintf("将第 %d 份视频放在 %s，时长 %s", i+1, secs(at), secs(m.DurationUs))); err != nil {
			return err
		}
		at += m.DurationUs
	}
	if len(skipped) > 0 {
		d.notes = append(d.notes, fmt.Sprintf("第 %s 份视频的对白与前面重复，本次跳过。原素材仍在素材库。", strings.Join(skipped, "、")))
	}
	return nil
}

// A scene split doesn't cut a sentence. Join adjacent runs on a throwaway
// mapping copy only; cuts that skip source time remain distinct.
func captionTimeline(p *Project, want map[string]bool) *Project {
	view := onlyClips(p, want)
	for _, t := range view.Tracks {
		clips := t.Clips[:0]
		for _, c := range t.Clips {
			if n := len(clips); n > 0 {
				a := clips[n-1]
				if a.MediaID == c.MediaID && a.EndUs() == c.StartUs && a.Speed == c.Speed && a.Ramp == nil && c.Ramp == nil &&
					!a.Reversed && !c.Reversed && a.Volume == c.Volume && math.Abs(float64(a.InUs+sourceSpan(a)-c.InUs)) <= 2 {
					a.DurationUs += c.DurationUs
					continue
				}
			}
			clips = append(clips, c)
		}
		t.Clips = clips
	}
	return view
}

func (e *Engine) dialogCaptions(ctx context.Context, d *dialogDraft, login soundSession, ids []string, language string, stage func(string)) error {
	p := d.p
	want := map[string]bool{}
	seen := map[string]bool{}
	var segments []timedSeg
	for _, id := range ids {
		t, _, c := p.FindClip(id)
		if c == nil || c.Reversed || !(clipAudible(p, t, c) || voiceElsewhere(p, c)) {
			continue
		}
		m := p.FindMedia(c.MediaID)
		if m == nil || !(m.HasAudio || m.Kind == "audio") {
			continue
		}
		want[c.ID] = true
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		got, err := e.hearDialog(ctx, p, m, stage)
		if err != nil {
			return err
		}
		segments = append(segments, cueSegs(m.ID, speechLines(got))...)
	}
	if len(want) == 0 {
		return errors.New("没有可听写的正向有声片段，请检查选区、静音和音轨")
	}
	cues := timedCues(captionTimeline(p, want), segments, p.DurationUs())
	if len(cues) == 0 {
		return errors.New("所选时段未听到人声，没有添加字幕")
	}
	if len(cues) > 4000 {
		return errors.New("本次字幕超过 4000 条，请分段处理")
	}
	for i := range cues {
		q := &cues[i]
		// Keep the subtitle on screen through a short breath without covering the next sentence.
		stop := p.DurationUs()
		if i+1 < len(cues) {
			stop = cues[i+1].StartUs
		}
		q.DurationUs = min(stop-q.StartUs, q.DurationUs+120000)
		if stop-q.StartUs-q.DurationUs < 180000 {
			q.DurationUs = stop - q.StartUs
		}
		if _, _, c := p.FindClip(q.LinkedTo); c == nil || c.StartUs > q.StartUs || q.StartUs+q.DurationUs > c.EndUs() {
			q.LinkedTo = ""
		}
	}
	if language != "bilingual" {
		before := len(cues)
		cues = uncoveredDialogCues(p, cues)
		if len(cues) < before {
			d.notes = append(d.notes, fmt.Sprintf("%d 处已有字幕，保留原文、样式和时间码，未叠加。需要补译可说「生成中英双语字幕」，清理原文可说「字幕去标点」。", before-len(cues)))
		}
		if len(cues) == 0 {
			return nil
		}
	}
	if language == "zh" || language == "bilingual" {
		lines, err := e.translateDialog(ctx, login, cues, stage)
		if err != nil {
			return err
		}
		if language == "bilingual" {
			if d.cleanSpeech {
				for i := range lines {
					lines[i].ZH, lines[i].EN = cleanStudioText(lines[i].ZH), cleanStudioText(lines[i].EN)
					if lines[i].ZH == "" || lines[i].EN == "" {
						return errors.New("部分中英字幕去掉标点后为空，未写入草稿，请改用保留标点的双语字幕")
					}
				}
			}
			return d.add(mustOp("set_bilingual_captions", map[string]any{"cues": lines, "exact": true, "wrap": true}), fmt.Sprintf("本机听写，添加 %d 组中英双语字幕", len(lines)))
		}
		for i := range cues {
			cues[i].Text = lines[i].ZH
		}
	}
	if d.cleanSpeech {
		for i := range cues {
			cues[i].Text = cleanStudioText(cues[i].Text)
		}
		cues = slices.DeleteFunc(cues, func(c CaptionCue) bool { return c.Text == "" })
		if len(cues) == 0 {
			return errors.New("听写结果去标点后没有可用文字，未改动草稿")
		}
	}
	// Use a short-side-relative font. Keep whole words together and pre-wrap
	// for both the canvas player and the native export renderer.
	style := defaultTextStyle()
	px := float64(min(p.Height, p.Width)) * .047
	room := float64(p.Width) * .87
	for i := range cues {
		s := cues[i].Text
		for n := 2; n <= 5 && textEm(s)*px > room; n++ {
			lines := splitText(s, n, .1)
			if lines == nil {
				break
			}
			if !slices.ContainsFunc(lines, func(l string) bool { return textEm(l)*px > room }) || n == 5 {
				s = strings.Join(lines, "\n")
				break
			}
		}
		cues[i].Text = s
	}
	style.Size = px / float64(max(1, p.Height))
	ops := captionOps(p, cues)
	for _, op := range ops[:len(ops)-1] {
		if err := d.add(op, "另建字幕轨，保留原有字幕"); err != nil {
			return err
		}
	}
	label := "本机听写，添加 %d 条原声字幕"
	if language == "zh" {
		label = "本机听写，添加 %d 条中文字幕"
	}
	return d.add(mustOp("set_captions", map[string]any{"cues": cues, "style": style, "exact": true, "y": -0.57}), fmt.Sprintf(label, len(cues)))
}

func (e *Engine) translateDialog(ctx context.Context, login soundSession, cues []CaptionCue, stage func(string)) ([]BilingualCue, error) {
	var out []BilingualCue
	// A response is atomic per batch. Retry a truncated stream in smaller
	// batches, never replay already completed rows or retry quota/auth errors.
	batch, retryEnd := 12, 0
	for start := 0; start < len(cues); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if start >= retryEnd {
			batch = 12
		}
		var text []string
		n := 0
		for i := start; i < len(cues) && len(text) < batch && (start >= retryEnd || i < retryEnd); i++ {
			line := cues[i].Text
			if n+len(line) > 7800 {
				break
			}
			n += len(line)
			text = append(text, line)
		}
		stage(fmt.Sprintf("正在翻译第 %d 至 %d 条字幕，共 %d 条", start+1, start+len(text), len(cues)))
		lines, err := e.requestCaptionRows(ctx, login, text)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			interrupted := errors.Is(err, errDialogCutOff) || strings.Contains(err.Error(), "流式响应不完整") || strings.Contains(err.Error(), "流式输出已中断")
			if interrupted && start >= retryEnd {
				retryEnd = start + len(text)
				batch = max(1, len(text)/2)
				stage("翻译流中断，保留已完成的部分，正在分小批重试")
				continue
			}
			if interrupted {
				return nil, fmt.Errorf("第 %d 至 %d 条字幕翻译仍未完整返回，本轮原字幕与时间线都已保留，请稍后重试", start+1, start+len(text))
			}
			return nil, err
		}
		// A complete stream can still echo Chinese into the English field.
		// Retry only those rows once, preserving all good translations and
		// original timecodes. No partial timeline writes on a second failure.
		var retry []string
		var positions []int
		for j, l := range lines {
			if !validTranslatedRow(text[j], l) {
				retry = append(retry, text[j])
				positions = append(positions, j)
			}
		}
		if len(retry) > 0 {
			stage(fmt.Sprintf("正在重新补译 %d 条语言不符的字幕", len(retry)))
			fixed, err := e.requestCaptionRows(ctx, login, retry)
			if err != nil {
				return nil, err
			}
			for i, l := range fixed {
				j := positions[i]
				if !validTranslatedRow(text[j], l) {
					return nil, fmt.Errorf("第 %d 条没有收到有效的中英译文，原字幕与时间线已保留，请重试", start+j+1)
				}
				l.Index = j
				lines[j] = l
			}
		}
		for j, l := range lines {
			cue := cues[start+j]
			out = append(out, BilingualCue{StartUs: cue.StartUs, DurationUs: cue.DurationUs, EN: l.EN, ZH: l.ZH})
		}
		start += len(text)
	}
	return out, nil
}

func validTranslatedRow(original string, line cutjob.DialogLine) bool {
	if subtitleScript(original) == "" {
		return true
	} // dates, numbers, and punctuation
	return translatedLanguage(line.EN, "en") && translatedLanguage(line.ZH, "zh")
}

func (e *Engine) requestCaptionRows(ctx context.Context, login soundSession, text []string) ([]cutjob.DialogLine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req := cutjob.DialogTurn{EditVersion: cutjob.DialogV2, Translate: true, Lines: text}
	if !req.Valid() {
		return nil, errors.New("字幕段落过长，请缩短选区后重试")
	}
	if active, err := e.AI.currentDialogLogin(); err != nil || active != login {
		return nil, errSoundExpired
	}
	var res cutjob.DialogResult
	if err := e.AI.dialogRequest(ctx, login, &req, &res); err != nil {
		return nil, err
	}
	if len(res.Lines) != len(text) || res.Reply != "" || len(res.Actions) > 0 {
		return nil, errDialogCutOff
	}
	for j, l := range res.Lines {
		if !l.Valid(j) {
			return nil, errors.New("字幕顺序异常，未写入时间线")
		}
	}
	return res.Lines, nil
}

// Repeating "add captions" must not create a second copy over existing
// speech. Timed subtitles count, unrelated title cards do not. A neighboring
// caption may only touch the short reading pause added above.
func uncoveredDialogCues(p *Project, cues []CaptionCue) []CaptionCue {
	var occupied []dialogSpan
	for _, tr := range p.Tracks {
		if tr.Kind != TrackText || tr.Hidden {
			continue
		}
		for _, c := range tr.Clips {
			if timedLabel(tr, c) && dialogueText(c) != "" && c.DurationUs > 0 {
				occupied = append(occupied, dialogSpan{c.StartUs, c.EndUs()})
			}
		}
	}
	occupied = mergeDialogSpans(occupied)
	if len(occupied) == 0 {
		return cues
	}
	out := cues[:0]
	for _, v := range cues {
		start, end := v.StartUs, v.StartUs+v.DurationUs
		allowance := min(int64(180000), v.DurationUs/5)
		i := sort.Search(len(occupied), func(i int) bool { return occupied[i].end > start })
		if i < len(occupied) && occupied[i].start <= start && occupied[i].end-start <= allowance {
			start = occupied[i].end
			i++
		}
		if i < len(occupied) && occupied[i].start < end {
			if end-occupied[i].start > allowance {
				continue
			}
			end = occupied[i].start
		}
		if start < end {
			v.StartUs, v.DurationUs = start, end-start
			out = append(out, v)
		}
	}
	return out
}
