package cut

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// A one-off, previewable position change. Neither magnetic packing nor the
// ordinary "spill to another lane" behavior is appropriate for a pinned plan.
func (d *dialogDraft) pinClip(tr *Track, c *Clip, start int64, title string) error {
	if c.StartUs == start {
		return nil
	}
	if start < 0 || tr.Locked || tr.magnetic() || overlaps(tr, start, c.DurationUs, c.ID) {
		return errors.New("新的剪点会与其他片段重叠或改变锁定轨道，请缩小选区后再试")
	}
	if err := d.add(mustOp("move_clip", map[string]any{"clipId": c.ID, "trackId": tr.ID, "startUs": start}), title+"移至 "+secs(start)); err != nil {
		return err
	}
	if moved, _, cur := d.p.FindClip(c.ID); moved != tr || cur == nil || cur.StartUs != start {
		return errors.New("未能把片段放到准确位置，已取消本轮修改")
	}
	return nil
}

// joinSpeed only touches a contiguous selection and keeps the first start.
// Shrink before moving, move right from the end and left from the beginning,
// then grow into the reserved space. No intermediate move may change lanes.
func (d *dialogDraft) joinSpeed(tr *Track, ids []string, rate float64) error {
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	type target struct {
		clip         *Clip
		at, duration int64
	}
	var layout []target
	var at int64
	for i, c := range tr.Clips {
		if !selected[c.ID] {
			continue
		}
		if len(layout) == 0 {
			at = c.StartUs
		} else if !selected[tr.Clips[i-1].ID] {
			return errors.New("首尾相接需要连续的主轨片段，请重新选择")
		}
		dur := int64(math.Round(float64(sourceSpan(c)) / rate))
		if dur < 1 {
			return errors.New("变速后片段过短，请降低播放倍率")
		}
		layout = append(layout, target{c, at, dur})
		at += dur
	}
	if len(layout) != len(ids) {
		return errors.New("请只选中要首尾相接的主轨视频")
	}
	for _, c := range tr.Clips {
		if !selected[c.ID] && c.StartUs < at && c.EndUs() > layout[0].at {
			return errors.New("变速后会占用未选中的片段位置，请缩小选区或预留空间")
		}
	}
	change := func(c *Clip) error {
		return d.add(mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"speed": rate}}), fmt.Sprintf("%s 处改为 %g 倍速", secs(c.StartUs), rate))
	}
	for _, x := range layout {
		if x.duration <= x.clip.DurationUs && (x.clip.Speed != rate || x.clip.Ramp != nil) {
			if err := change(x.clip); err != nil {
				return err
			}
		}
	}
	for _, x := range slices.Backward(layout) {
		if x.at > x.clip.StartUs {
			if err := d.pinClip(tr, x.clip, x.at, "主轨片段"); err != nil {
				return err
			}
		}
	}
	for _, x := range layout {
		if err := d.pinClip(tr, x.clip, x.at, "主轨片段"); err != nil {
			return err
		}
		if x.duration > x.clip.DurationUs {
			if err := change(x.clip); err != nil {
				return err
			}
		}
		if x.duration != x.clip.DurationUs || overlaps(tr, x.at, x.duration, x.clip.ID) {
			return errors.New("变速后无法保证剪点连续，已取消本轮修改")
		}
	}
	d.notes = append(d.notes, "按指令逐段指定变速后的位置，主轨联动保持关闭。")
	return nil
}
