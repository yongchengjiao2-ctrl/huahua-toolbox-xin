package cut

import (
	"encoding/json"
	"errors"
	"math"
)

// Group drags preserve offsets across tracks. Only push neighbours when the
// intervening gap runs out. Match the preview in Timeline.tsx.
func moveClips(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
		DeltaUs int64    `json:"deltaUs"`
	}](raw)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, id := range a.ClipIDs {
		ids[id] = true
	}
	if len(ids) < 2 || len(ids) != len(a.ClipIDs) {
		return nil, errors.New("请选择多个不同片段")
	}
	found := 0
	delta := a.DeltaUs
	var tracks []*Track
	for _, t := range p.Tracks {
		var gap, end int64
		affected := false
		for _, c := range t.Clips {
			gap += max(0, c.StartUs-end)
			end = c.EndUs()
			if ids[c.ID] {
				if t.Locked {
					return nil, errors.New("所选片段包含锁定轨道")
				}
				found++
				affected = true
				delta = max(delta, -gap)
			}
			if delta > 0 && end > math.MaxInt64-delta {
				return nil, errors.New("移动超出时间范围")
			}
		}
		if affected {
			tracks = append(tracks, t)
		}
	}
	if found != len(ids) {
		return nil, errors.New("选择已失效，请重新框选")
	}
	if delta == 0 {
		return nil, errors.New("没有移动空间")
	}
	result := &OpResult{ClipIDs: a.ClipIDs, AtUs: math.MaxInt64}
	for _, t := range tracks {
		var shift, boundary int64
		for j := range t.Clips {
			i := j
			if delta < 0 {
				i = len(t.Clips) - 1 - j
			}
			c := t.Clips[i]
			start, end := c.StartUs, c.EndUs()
			if ids[c.ID] {
				shift = delta
				result.AtUs = min(result.AtUs, start+shift)
			} else if delta > 0 {
				shift = max(0, shift-max(0, start-boundary))
			} else {
				shift = min(0, shift+max(0, boundary-end))
			}
			if delta > 0 {
				boundary = end
			} else {
				boundary = start
			}
			c.StartUs += shift
		}
		if t.magnetic() {
			var end int64
			for _, c := range t.Clips {
				if c.StartUs != end {
					t.Free = true
					break
				}
				end = c.EndUs()
			}
		}
	}
	return result, nil
}
