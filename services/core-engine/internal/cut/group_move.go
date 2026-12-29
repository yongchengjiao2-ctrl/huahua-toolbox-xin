package cut

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
)

// Group drags preserve offsets across tracks. Only push neighbours when the
// intervening gap runs out. Match the preview in groupMove.ts.
// 给了 trackId 或 newTrack 时连同轨道一起换，见 group_lane.go；都不给就只左右移动。
func moveClips(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[groupMove](raw)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, id := range a.ClipIDs {
		ids[id] = true
	}
	if across, err := a.across(p); err != nil {
		return nil, err
	} else if across {
		return moveAcross(p, a, ids)
	}
	if len(ids) < 2 || len(ids) != len(a.ClipIDs) {
		return nil, errors.New("请选择多个不同片段")
	}
	found := 0
	delta := a.DeltaUs
	var tracks []*Track
	for _, t := range p.Tracks {
		n, room := groupRoom(t, ids)
		if n == 0 {
			continue
		}
		if t.Locked {
			return nil, errors.New("所选片段包含锁定轨道")
		}
		found += n
		delta = max(delta, -room)
		tracks = append(tracks, t)
	}
	if found != len(ids) {
		return nil, errors.New("选择已失效，请重新框选")
	}
	if delta == 0 {
		return nil, errors.New("没有移动空间")
	}
	if tooFar(tracks, delta) {
		return nil, errors.New("移动超出时间范围")
	}
	result := &OpResult{ClipIDs: a.ClipIDs, AtUs: math.MaxInt64}
	for _, t := range tracks {
		result.AtUs = min(result.AtUs, slideTrack(t, ids, delta))
	}
	return result, nil
}

// groupRoom 这条轨道上选中了几段，最多能一起往左移多少。
func groupRoom(t *Track, ids map[string]bool) (n int, room int64) {
	var gap, end int64
	room = math.MaxInt64
	for _, c := range t.Clips {
		gap += max(0, c.StartUs-end)
		end = c.EndUs()
		if ids[c.ID] {
			n++
			room = min(room, gap)
		}
	}
	return n, room
}

func tooFar(tracks []*Track, delta int64) bool {
	return delta > 0 && slices.ContainsFunc(tracks, func(t *Track) bool { return trackEnd(t) > math.MaxInt64-delta })
}

// slideTrack 选中的片段在本轨上移动 delta，空隙用完才推着旁边的走。返回选中片段里最早的新起点。
func slideTrack(t *Track, ids map[string]bool, delta int64) int64 {
	var shift, boundary int64
	first := int64(math.MaxInt64)
	for j := range t.Clips {
		i := j
		if delta < 0 {
			i = len(t.Clips) - 1 - j
		}
		c := t.Clips[i]
		start, end := c.StartUs, c.EndUs()
		if ids[c.ID] {
			shift = delta
			first = min(first, start+shift)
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
	return first
}
