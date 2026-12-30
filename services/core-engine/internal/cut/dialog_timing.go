package cut

import (
	"errors"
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
