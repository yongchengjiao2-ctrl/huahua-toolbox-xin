package cut

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// 字幕默认水平居中。外接工具或计划只挪了其中几句时照做，但在返回里提醒，好让它自己发现。
// 哪些算字幕、怎样算不在中间，和界面 lib/captions.ts 是同一套规则。

// captionOff：离中线超过这么多（相对半个画面宽）才算不在中间，取整误差不算。
const captionOff = 0.003

var captionTrackName = regexp.MustCompile(`(?i)字幕|caption|subtitle|英文|中文|english|chinese|^(en|eng|zh|cn|中|英)$`)

// subtitlesIn 一条轨道上的字幕。外接工具用 add_text 一句句写成的字幕，按轨道名字认；混在字幕轨里的标题、贴纸不算。
func subtitlesIn(t *Track) (out []*Clip) {
	if t.Kind != TrackText {
		return nil
	}
	named := captionTrackName.MatchString(strings.TrimSpace(t.Name))
	var words []*Clip
	for _, c := range t.Clips {
		switch {
		case c.Kind == "caption":
			out = append(out, c)
		case c.Kind == "text" && named && c.Name != "贴纸":
			words = append(words, c)
		}
	}
	if len(out) == 0 {
		return words
	}
	return out
}

// offCentre 这句字幕偏左或偏右了。打了位置关键帧的是有意让它动，不算。
func offCentre(c *Clip) bool {
	if hasKeys(c, "x") {
		return false
	}
	return math.Abs(c.Transform.X) > captionOff || strings.Contains(c.Text, "\n") && c.Style != nil && (c.Style.Align == "left" || c.Style.Align == "right")
}

// captionNotice：touched 是这次改过的片段。改完以后它们里面有字幕不在中间、又不是全部字幕统一挪到同一处，就提醒。
func captionNotice(p *Project, touched []string) string {
	if p == nil || len(touched) == 0 {
		return ""
	}
	hit := map[string]bool{}
	for _, id := range touched {
		hit[id] = true
	}
	off, mine, same, first := 0, false, true, math.NaN()
	walkTracks(p.Tracks, func(t *Track) {
		for _, c := range subtitlesIn(t) {
			if hasKeys(c, "x") {
				continue
			}
			if math.IsNaN(first) {
				first = c.Transform.X
			}
			same = same && math.Abs(c.Transform.X-first) <= captionOff
			if offCentre(c) {
				off++
				mine = mine || hit[c.ID]
			}
		}
	})
	if !mine || same && math.Abs(first) > captionOff {
		return ""
	}
	return fmt.Sprintf("有 %d 条字幕不在中间。字幕默认水平居中；不是用户明确要求换位置的话，用 set_clip 把它们的 transform.x 改回 0", off)
}

func walkTracks(tracks []*Track, f func(*Track)) {
	for _, t := range tracks {
		f(t)
		for _, c := range t.Clips {
			if c.Compound != nil {
				walkTracks(c.Compound.Tracks, f)
			}
		}
	}
}

// notePlanLocked 计划做完时写上提醒；外接工具的单步、批量也走这里。
func (e *Engine) notePlanLocked(plan *EditPlan) {
	var ids []string
	for _, s := range plan.Steps {
		if s.Result == nil {
			continue
		}
		switch s.Op.Type {
		case "set_clip", "add_keyframe", "delete_keyframes", "duplicate_clip", "paste_clips", "add_text":
			ids = append(ids, s.Result.ClipIDs...)
		}
	}
	plan.Notice = captionNotice(e.projects[plan.ProjectID], ids)
}
