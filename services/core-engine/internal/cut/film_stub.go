package cut

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 先顶着用的字幕和配乐。OC-02 的 filmSound、OC-03 的 filmCaptions 合并后，整个文件删掉即可
// （filmTranslate 若对方要用，挪过去）。

func (e *Engine) filmCaptions(ctx context.Context, d *dialogDraft, login soundSession, lines []filmLine, stage func(string)) ([]string, error) {
	var cues []CaptionCue
	for _, l := range lines {
		part := []CaptionCue{{StartUs: l.StartUs, DurationUs: l.EndUs - l.StartUs, Text: l.Text}}
		if len([]rune(l.Text)) > 22 && subtitleScript(l.Text) == "zh" {
			part = captionChunks(l.Text, l.StartUs, l.EndUs-l.StartUs)
		}
		for _, c := range part {
			if c.DurationUs >= captionMinUs {
				c.LinkedTo = l.ClipID
				cues = append(cues, c)
			}
		}
	}
	for i := range cues { // 多留一会儿方便看完，不盖住下一句
		stop := d.p.DurationUs()
		if i+1 < len(cues) {
			stop = cues[i+1].StartUs
		}
		cues[i].DurationUs = max(captionMinUs, min(stop-cues[i].StartUs, cues[i].DurationUs+200_000))
	}
	n := len(cues)
	var busy []dialogSpan
	for _, t := range d.p.Tracks {
		for _, c := range t.Clips {
			if t.Kind == TrackText && !t.Hidden && timedLabel(t, c) {
				busy = append(busy, dialogSpan{c.StartUs, c.EndUs()})
			}
		}
	}
	cues = slices.DeleteFunc(cues, func(c CaptionCue) bool {
		return slices.ContainsFunc(busy, func(s dialogSpan) bool { return c.StartUs < s.end && s.start < c.StartUs+c.DurationUs })
	})
	var notes []string
	if k := n - len(cues); k > 0 {
		notes = append(notes, fmt.Sprintf("%d 处已有你自己的字幕，没有叠加。", k))
	}
	if len(cues) == 0 {
		if n > 0 {
			return notes, nil
		}
		return nil, errors.New("没有可以写成字幕的台词")
	}
	if login.Token != "" {
		both, err := e.filmTranslate(ctx, login, d.p, cues, stage)
		if err == nil {
			err = d.add(mustOp("set_bilingual_captions", map[string]any{"cues": both, "exact": true, "wrap": true}), fmt.Sprintf("加 %d 条中英字幕", len(both)))
			if err == nil {
				return append(notes, fmt.Sprintf("加了 %d 条中英字幕。", len(both))), nil
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		notes = append(notes, "英文没有加上："+err.Error()+"。先放中文字幕，之后说「生成中英双语字幕」可以补。")
	}
	style := defaultTextStyle()
	if d.p.Height > 0 {
		style.Size = float64(min(d.p.Height, d.p.Width)) * .047 / float64(d.p.Height)
	}
	if err := d.add(mustOp("set_captions", map[string]any{"cues": cues, "style": style, "exact": true, "y": -0.57}), fmt.Sprintf("加 %d 条字幕", len(cues))); err != nil {
		return nil, err
	}
	return append(notes, fmt.Sprintf("加了 %d 条字幕。", len(cues))), nil
}

// filmTranslate 翻译字幕。译过的句子记在内存里，换一条备选时不再请求。
func (e *Engine) filmTranslate(ctx context.Context, login soundSession, p *Project, cues []CaptionCue, stage func(string)) ([]BilingualCue, error) {
	key := func(s string) string { return "text|" + login.owner() + "|" + s }
	var todo []CaptionCue
	for _, c := range cues {
		if _, ok := e.film.get(key(c.Text)); !ok && !slices.ContainsFunc(todo, func(t CaptionCue) bool { return t.Text == c.Text }) {
			todo = append(todo, c)
		}
	}
	got, err := e.translateDialog(ctx, login, p, todo, stage)
	if err != nil {
		return nil, err
	}
	for i, v := range got {
		e.film.put(key(todo[i].Text), v)
	}
	out := make([]BilingualCue, len(cues))
	for i, c := range cues {
		v, ok := e.film.get(key(c.Text))
		if !ok {
			return nil, errors.New("译文不完整")
		}
		out[i] = v.(BilingualCue)
		out[i].StartUs, out[i].DurationUs = c.StartUs, c.DurationUs
	}
	return out, nil
}

func (e *Engine) filmSound(ctx context.Context, d *dialogDraft, scenes []filmScene, stage func(string)) ([]string, error) {
	if d.skipMusic {
		return []string{"站长关闭了音乐。音效还没有加。"}, nil
	}
	end := d.p.DurationUs()
	if existingMusic(d.p, 0, end) {
		return []string{"已有你自己加的音乐，保留不动。"}, nil
	}
	if e.Music == nil {
		return nil, errors.New("音乐库还没有准备好")
	}
	events, note := e.planScore(d.p, 0, end, nil, autoSoundLimit)
	if len(events) == 0 {
		return nil, errors.New(firstNonEmpty(note, "没有可配乐的画面"))
	}
	built := 0
	for _, v := range events {
		var ops []draftOp
		var err error
		if v.Score == nil {
			had := len(d.p.Media)
			var m *Media
			if m, err = e.stageAutoSound(ctx, d.p, v.LibraryID, v.Name, "音乐"); err == nil {
				if len(d.p.Media) > had {
					d.p.Media = d.p.Media[:had]
					ops = append(ops, draftOp{"导入「" + clip(m.Name, 16) + "」", mustOp(opAddMedia, map[string]any{"media": m})})
				}
				ops = append(ops, draftOp{"配乐：" + clip(m.Name, 16), mustOp("place_music", map[string]any{"mediaId": m.ID, "startUs": v.TargetUs, "durationUs": min(v.DurationUs, m.DurationUs), "volume": dbGain(-14), "fadeInUs": min(v.DurationUs, m.DurationUs) / 8, "fadeOutUs": min(v.DurationUs, m.DurationUs) / 8, "duckDb": cutjob.DuckDB})})
			} else {
				cue := scoreCue{"氛围", palettes["氛围"].tempo, built % 128}
				v.Score = &cue
			}
		}
		if v.Score != nil {
			had := len(d.p.Media)
			if ops, err = e.scoreOps(ctx, d.p, v.TargetUs, v.TargetUs+v.DurationUs, *v.Score, nil, dbGain(-14), cutjob.DuckDB); err != nil {
				return nil, err
			}
			d.p.Media = d.p.Media[:had] // 由下面的步骤登记
			built++
		}
		for _, o := range ops {
			if err = d.add(o.op, o.label); err != nil {
				return nil, err
			}
		}
	}
	text := fmt.Sprintf("配了 %d 段音乐，说话时自动压低。", len(events))
	if built > 0 {
		text += fmt.Sprintf("其中 %d 段是内置声音，绑定音乐库后可以换。", built)
	}
	return []string{text, "音效没有加。"}, nil
}
