package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
)

// Retime all targets as a single operation. Sequential moves used to
// produce intermediate collisions (and sometimes extra tracks). Calculate
// the complete layout before touching a companion track.
type mainTiming struct {
	ClipIDs  []string   `json:"clipIds"`
	Speed    *float64   `json:"speed"`
	Ramp     *SpeedRamp `json:"ramp"`
	Close    bool       `json:"close"`
	FromZero bool       `json:"fromZero"`
}

type clipTime struct {
	before Clip
	after  *Clip
}

func captureMain(t *Track) []clipTime {
	rows := make([]clipTime, len(t.Clips))
	for i, c := range t.Clips {
		rows[i] = clipTime{*c, c}
	}
	return rows
}

func companionOf(a, v *Clip) bool {
	return a.Kind == "audio" && v.Kind == "video" && a.MediaID != "" && a.MediaID == v.MediaID &&
		a.StartUs == v.StartUs && a.InUs == v.InUs && a.DurationUs == v.DurationUs &&
		a.Reversed == v.Reversed && a.Speed == v.Speed && reflect.DeepEqual(a.Ramp, v.Ramp)
}
func pairedDialogue(p *Project, v *Clip) (*Track, *Clip, error) {
	var tr *Track
	var pair *Clip
	for _, t := range p.Tracks {
		if t.Kind != TrackAudio || (t.AudioRole != "" && t.AudioRole != "dialogue") {
			continue
		}
		for _, a := range t.Clips {
			if !companionOf(a, v) {
				continue
			}
			if pair != nil {
				return nil, nil, errors.New("同一画面有多条对应原声，请明确选中目标音频")
			}
			tr, pair = t, a
		}
	}
	return tr, pair, nil
}

func (r clipTime) changed() bool {
	a, b := r.before, r.after
	return a.StartUs != b.StartUs || a.DurationUs != b.DurationUs || a.Speed != b.Speed || !reflect.DeepEqual(a.Ramp, b.Ramp)
}

// Use the same source position as preview/render for ramped clips. Preserve
// exact joins instead of rounding the two sides of a seam independently.
func (r clipTime) projectTime(us int64) int64 {
	a, b := &r.before, r.after
	if us <= a.StartUs {
		return b.StartUs
	}
	if us >= a.EndUs() {
		return b.EndUs()
	}
	if a.DurationUs == b.DurationUs && reflect.DeepEqual(a.Ramp, b.Ramp) {
		return b.StartUs + us - a.StartUs
	}
	if a.Ramp != nil || b.Ramp != nil {
		src := srcAt(a, float64(us-a.StartUs))
		return min(b.EndUs(), max(b.StartUs, sourceToTimeline(b, src)))
	}
	return b.StartUs + int64(math.Round(float64(us-a.StartUs)*float64(b.DurationUs)/float64(a.DurationUs)))
}
func timedLabel(tr *Track, c *Clip) bool {
	return tr.Kind == TrackText && (c.Kind == "caption" || c.Kind == "text" && (c.LinkedTo != "" || subtitleTrackName.MatchString(tr.Name)))
}
func mapSubtitle(rows []clipTime, c *Clip) (int64, int64, bool) {
	first, last := -1, -1
	for i, x := range rows {
		if c.EndUs() <= x.before.StartUs {
			break
		}
		if c.StartUs >= x.before.EndUs() {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	if first < 0 {
		return 0, 0, false
	}
	a, b := rows[first], rows[last]
	if !a.changed() && !b.changed() {
		return 0, 0, false
	}
	start := a.projectTime(c.StartUs) - max(int64(0), a.before.StartUs-c.StartUs)
	end := b.projectTime(c.EndUs()) + max(int64(0), c.EndUs()-b.before.EndUs())
	return max(int64(0), start), end, true
}

func syncMainTiming(p *Project, rows []clipTime) (int, int, error) {
	voices, captions := 0, 0
	touched := map[*Track]bool{}
	// Match once, before moving any of the audio. A repeated take may have
	// the same source and in-point as an earlier one.
	type original struct {
		t *Track
		c *Clip
		x clipTime
	}
	var pairs []original
	for _, x := range rows {
		if !x.changed() {
			continue
		}
		tr, c, err := pairedDialogue(p, &x.before)
		if err != nil {
			return 0, 0, err
		}
		if c == nil {
			continue
		}
		if tr.Locked {
			return 0, 0, fmt.Errorf("原声轨「%s」已锁定，未调整画面和声音", tr.Name)
		}
		pairs = append(pairs, original{tr, c, x})
	}
	for _, q := range pairs {
		next, c := q.x.after, q.c
		if next.Speed != c.Speed || !reflect.DeepEqual(next.Ramp, c.Ramp) {
			patch := map[string]any{"speed": next.Speed}
			if next.Ramp != nil {
				patch = map[string]any{"ramp": next.Ramp}
			}
			if _, err := opSetClip(p, mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": patch}).Args); err != nil {
				return 0, 0, err
			}
		}
		c.StartUs = next.StartUs
		if c.DurationUs != next.DurationUs {
			return 0, 0, errors.New("无法保证对应原声时长一致，已取消这组变更")
		}
		touched[q.t] = true
		voices++
	}
	for _, tr := range p.Tracks {
		if tr.Kind != TrackText {
			continue
		}
		for _, c := range tr.Clips {
			if !timedLabel(tr, c) {
				continue
			}
			a, b, ok := mapSubtitle(rows, c)
			if !ok || a == c.StartUs && b == c.EndUs() {
				continue
			}
			if tr.Locked {
				return 0, 0, fmt.Errorf("字幕轨「%s」已锁定，未调整时间线", tr.Name)
			}
			if b <= a {
				return 0, 0, errors.New("变速会使字幕时长为零，请调整选区")
			}
			if b-a != c.DurationUs && c.DurationUs > 0 {
				for i, k := range c.Keyframes {
					c.Keyframes[i].AtUs = int64(math.Round(float64(k.AtUs) * float64(b-a) / float64(c.DurationUs)))
				}
			}
			c.StartUs, c.DurationUs = a, b-a
			touched[tr] = true
			captions++
		}
	}
	for tr := range touched {
		sortClips(tr)
		if err := checkSeams(tr); err != nil {
			return 0, 0, err
		}
	}
	return voices, captions, nil
}

func checkSeams(t *Track) error {
	for i, c := range t.Clips {
		if i > 0 && t.Clips[i-1].EndUs() > c.StartUs {
			return fmt.Errorf("新位置会覆盖「%s」的相邻片段，请扩大选区或预留空间", t.Name)
		}
	}
	return nil
}

func opRetimeMain(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[mainTiming](raw)
	if err != nil {
		return nil, err
	}
	t := p.MainTrack()
	if t == nil || t.Locked || len(a.ClipIDs) == 0 {
		return nil, errors.New("请选择未锁定的主轨画面")
	}
	if a.Speed != nil && (*a.Speed < .1 || *a.Speed > 100 || a.Ramp != nil) {
		return nil, errors.New("播放倍率应在 0.1 到 100 之间")
	}
	if a.Ramp != nil && normRampPoints(a.Ramp) == nil {
		return nil, errors.New("变速曲线无效")
	}
	rows := captureMain(t)
	wanted := map[string]bool{}
	for _, id := range a.ClipIDs {
		wanted[id] = true
	}
	if len(wanted) != len(a.ClipIDs) {
		return nil, errors.New("有重复片段，请重新选择")
	}
	first := -1
	var count int
	previous := -1
	for i, r := range rows {
		c := r.after
		if !wanted[c.ID] {
			continue
		}
		if (a.Speed != nil || a.Ramp != nil) && c.Kind != "video" && c.Kind != "compound" {
			return nil, errors.New("只能对视频或复合片段变速")
		}
		if first < 0 {
			first = i
		}
		if a.Close && previous != -1 && previous != i-1 {
			return nil, errors.New("首尾相接需要连续的主轨片段，请重新选择")
		}
		previous = i
		count++
	}
	if count != len(a.ClipIDs) || first < 0 {
		return nil, errors.New("请只选择主轨上的画面")
	}
	if a.FromZero && first != 0 {
		return nil, errors.New("只能从主轨开头合拢")
	}
	if !a.Close && t.magnetic() && (a.Speed != nil || a.Ramp != nil) {
		return nil, errors.New("保留位置前请关闭主轨联动")
	}
	magnetic := t.magnetic()
	func() {
		free := t.Free
		t.Free = true
		defer func() { t.Free = free }()
		for _, r := range rows {
			if !wanted[r.before.ID] || a.Speed == nil && a.Ramp == nil {
				continue
			}
			patch := map[string]any{"speed": a.Speed}
			if a.Ramp != nil {
				patch = map[string]any{"ramp": a.Ramp}
			}
			if _, err = opSetClip(p, mustOp("set_clip", map[string]any{"clipId": r.before.ID, "patch": patch}).Args); err != nil {
				return
			}
		}
	}()
	if err != nil {
		return nil, err
	}
	at := rows[first].before.StartUs
	if a.FromZero || magnetic && first == 0 {
		at = 0
	}
	affected, gaps := 0, 0
	for i, x := range rows {
		if i < first || !wanted[x.before.ID] && !magnetic {
			continue
		}
		if a.Close {
			if i > first && rows[i-1].before.EndUs() < x.before.StartUs {
				gaps++
			}
			x.after.StartUs = at
		}
		at = x.after.EndUs()
		if x.changed() {
			affected++
		}
	}
	if err := checkSeams(t); err != nil {
		return nil, err
	}
	if affected == 0 {
		return &OpResult{TrackID: t.ID, Info: "主轨已符合要求"}, nil
	}
	voices, subs, err := syncMainTiming(p, rows)
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		if x.after.Transition != nil {
			limitTransition(t, x.after)
		}
	}
	result := &OpResult{TrackID: t.ID, ClipIDs: slices.Clone(a.ClipIDs), AtUs: rows[first].after.StartUs}
	result.Info = fmt.Sprintf("调整 %d 段画面，补齐 %d 处原有空隙，同步 %d 段分离原声、%d 条字幕。", affected, gaps, voices, subs)
	return result, nil
}
