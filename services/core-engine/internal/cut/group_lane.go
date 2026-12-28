package cut

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// 几段一起换轨道。规则和界面 groupMove.ts 完全一样（testdata/group_lanes.json 两边都跑），拖动时看到的就是松手后的结果：
//   - 只有和按住的那一段同类（声音还要同用途）的轨道一起上下走，其余选中的留在原轨道，只跟着左右移动；
//   - 几条轨道一起走时层数相同，上下顺序不变，超出边缘就新建；画面不能到主轨下面；
//   - 放不下时不覆盖、不推开别人：朝拖动的方向找最近一条放得下的（主轨不算，要放主轨得直接拖上去），没有就在目标旁边新建。
type groupMove struct {
	ClipIDs []string `json:"clipIds"`
	DeltaUs int64    `json:"deltaUs"`
	// AnchorClipID：拖动时按住的那一段，trackId 是给它的；不写 = 第一段
	AnchorClipID string `json:"anchorClipId"`
	TrackID      string `json:"trackId"`
	// NewTrack：放进新建的同类轨道，从几条轨道来就建几条。Above、Below 指定建在哪条轨道的上面或下面
	NewTrack bool   `json:"newTrack"`
	Above    string `json:"aboveTrackId"`
	Below    string `json:"belowTrackId"`
	// RemoveEmptyTrack：原来的轨道空了就一起删掉（主轨除外），默认不删
	RemoveEmptyTrack bool `json:"removeEmptyTrack"`
}

func (a *groupMove) across(p *Project) (bool, error) {
	if !a.NewTrack && a.TrackID == "" {
		return false, nil
	}
	if a.NewTrack && a.TrackID != "" || a.Above != "" && a.Below != "" {
		return false, errors.New("trackId 和 newTrack 只能给一个，aboveTrackId 和 belowTrackId 也只能给一个")
	}
	if a.AnchorClipID == "" && len(a.ClipIDs) > 0 {
		a.AnchorClipID = a.ClipIDs[0]
	}
	t, _, _ := p.FindClip(a.AnchorClipID)
	if t == nil || !slices.Contains(a.ClipIDs, a.AnchorClipID) {
		return false, errors.New("选择已失效，请重新框选")
	}
	return a.NewTrack || a.TrackID != t.ID, nil
}

// laneTake 一条轨道上选中的几段，以及它在同类轨道里的序号
type laneTake struct {
	src   *Track
	lane  int
	clips []*Clip
}

func moveAcross(p *Project, a groupMove, ids map[string]bool) (*OpResult, error) {
	if len(ids) != len(a.ClipIDs) {
		return nil, errors.New("请选择多个不同片段")
	}
	home, _, _ := p.FindClip(a.AnchorClipID)
	var lanes, slide, from []*Track
	var takes []laneTake
	delta, found, homeLane := a.DeltaUs, 0, 0
	for _, t := range p.Tracks {
		n, room := groupRoom(t, ids)
		found += n
		if n > 0 && t.Locked {
			return nil, errors.New("所选片段包含锁定轨道")
		}
		if t.Kind != home.Kind || t.AudioRole != home.AudioRole || t.Locked {
			if n > 0 {
				delta = max(delta, -room)
				slide = append(slide, t)
			}
			continue
		}
		if t == home {
			homeLane = len(lanes)
		}
		if n > 0 {
			k := laneTake{src: t, lane: len(lanes)}
			for _, c := range t.Clips {
				if ids[c.ID] {
					k.clips = append(k.clips, c)
				}
			}
			delta = max(delta, -k.clips[0].StartUs) // 换轨道的只受时间线起点限制
			takes = append(takes, k)
			from = append(from, t)
		}
		lanes = append(lanes, t)
	}
	if found != len(ids) {
		return nil, errors.New("选择已失效，请重新框选")
	}
	if tooFar(from, delta) || tooFar(slide, delta) {
		return nil, errors.New("移动超出时间范围")
	}

	// 去哪几条轨道
	shift, fresh, at := 0, a.NewTrack, slotDefault(p, home.Kind)
	if fresh {
		if id := a.Above + a.Below; id != "" {
			i := slices.IndexFunc(p.Tracks, func(t *Track) bool { return t.ID == id })
			if i < 0 {
				return nil, errors.New("目标轨道不存在")
			}
			if at = i; a.Below != "" {
				at++
			}
		}
	} else {
		dst := p.FindTrack(a.TrackID)
		switch {
		case dst == nil:
			return nil, errors.New("目标轨道不存在")
		case dst.Kind != home.Kind:
			return nil, errors.New("只能移到同类轨道")
		case dst.AudioRole != home.AudioRole:
			return nil, errors.New("不能跨音频角色移动")
		case dst.Locked:
			return nil, errors.New("目标轨道已锁定")
		}
		want := slices.Index(lanes, dst) - homeLane
		if home.Kind == TrackVideo { // 主轨下面没有画面轨
			want = min(want, len(lanes)-1-takes[len(takes)-1].lane)
		}
		if want == 0 {
			return nil, errors.New("主轨已经在最下面，选中的画面不能再往下移")
		}
		if shift = laneShift(lanes, takes, ids, want, delta); shift == 0 {
			fresh, at = true, slices.Index(p.Tracks, lanes[homeLane+want])
			if home.Kind == TrackAudio {
				at++
			}
		}
	}
	at = slotFor(p, home.Kind, at)
	split := joinedPairs(p)

	for _, k := range takes {
		k.src.Clips = slices.DeleteFunc(slices.Clone(k.src.Clips), func(c *Clip) bool { return ids[c.ID] })
		for _, c := range k.clips {
			c.StartUs += delta
		}
	}
	if delta != 0 {
		for _, t := range slide {
			slideTrack(t, ids, delta)
		}
	}
	top, bottom := at, at // 新轨道插在哪里
	if !fresh {
		top, bottom = slices.Index(p.Tracks, lanes[0]), slices.Index(p.Tracks, lanes[len(lanes)-1])+1
	}
	added := 0
	for _, k := range takes {
		j := k.lane + shift
		if !fresh && j >= 0 && j < len(lanes) {
			putGroup(lanes[j], k.clips)
			continue
		}
		where := top
		if j >= len(lanes) {
			where = bottom
		}
		t := addTrack(p, home.Kind, "")
		t.AudioRole, t.Clips = home.AudioRole, k.clips
		p.Tracks = slices.DeleteFunc(p.Tracks, func(x *Track) bool { return x == t })
		p.Tracks = slices.Insert(p.Tracks, where+added, t)
		added++
	}
	for _, k := range takes {
		if k.src.Main {
			packMain(k.src, "")
		} else if a.RemoveEmptyTrack && len(k.src.Clips) == 0 {
			p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == k.src })
		}
	}

	res := &OpResult{ClipIDs: a.ClipIDs, AtUs: math.MaxInt64}
	t, _, _ := p.FindClip(a.AnchorClipID)
	res.TrackID = t.ID
	for _, k := range takes {
		res.AtUs = min(res.AtUs, k.clips[0].StartUs)
	}
	lost, now := 0, joinedPairs(p)
	for id := range split {
		if !now[id] {
			lost++
		}
	}
	if lost > 0 {
		res.Info = fmt.Sprintf("%d 个转场和前一段分开了，改为从下层画面过渡进来", lost)
	}
	return res, nil
}

// laneShift 从 want 起朝同一方向找最近的、每条轨道都放得下的层数；0 = 没有，要新建。
func laneShift(lanes []*Track, takes []laneTake, ids map[string]bool, want int, delta int64) int {
	step := 1
	if want < 0 {
		step = -1
	}
	for s := want; ; s += step {
		used, ok := false, true
		for _, k := range takes {
			j := k.lane + s
			if j < 0 || j >= len(lanes) { // 超出边缘的新建，画面不能建到主轨下面
				ok = ok && !(j >= len(lanes) && k.src.Kind == TrackVideo)
				continue
			}
			used = true
			ok = ok && (s == want || !lanes[j].Main) && (lanes[j].magnetic() || roomFor(lanes[j], k.clips, ids, delta))
		}
		if !used {
			return 0
		}
		if ok {
			return s
		}
	}
}

// roomFor 几段移动 delta 后放到这条轨道上会不会压到别人。两边都按时间排好，一起往后走。
func roomFor(t *Track, clips []*Clip, ids map[string]bool, delta int64) bool {
	i := 0
	for _, o := range t.Clips {
		if ids[o.ID] {
			continue
		}
		for i < len(clips) && clips[i].EndUs()+delta <= o.StartUs {
			i++
		}
		if i < len(clips) && clips[i].StartUs+delta < o.EndUs() {
			return false
		}
	}
	return true
}

// putGroup 主轨联动时整组插到一处：最前面那段按单段的插入规则定位置，其余依次跟在后面。
func putGroup(t *Track, clips []*Clip) {
	if !t.magnetic() {
		t.Clips = append(t.Clips, clips...)
		sortClips(t)
		return
	}
	i := 0
	for _, c := range t.Clips {
		if clips[0].StartUs > c.StartUs+c.DurationUs/2 {
			i++
		}
	}
	t.Clips = slices.Insert(t.Clips, i, slices.Clone(clips)...)
	var at int64
	for _, c := range t.Clips {
		c.StartUs = at
		at += c.DurationUs
	}
}

// slotDefault 不指定位置时新轨道建在哪里，和 addTrack 一致。
func slotDefault(p *Project, kind TrackKind) int {
	if kind == TrackAudio {
		return len(p.Tracks)
	}
	return max(0, slices.IndexFunc(p.Tracks, func(t *Track) bool { return t.Main || textLike(kind) && t.Kind == TrackVideo }))
}

// slotFor 把位置收到这类轨道该在的范围：声音在画面下面；画面紧贴在某条画面轨上面，不盖住字幕；字幕、贴纸在所有画面上面。
func slotFor(p *Project, kind TrackKind, at int) int {
	first := func(from int, is func(*Track) bool) int {
		if i := slices.IndexFunc(p.Tracks[from:], is); i >= 0 {
			return from + i
		}
		return len(p.Tracks)
	}
	video := func(t *Track) bool { return t.Kind == TrackVideo }
	if kind == TrackAudio {
		for i, t := range p.Tracks {
			if t.Kind != TrackAudio {
				at = max(at, i+1)
			}
		}
		return at
	}
	at = min(at, first(0, func(t *Track) bool { return t.Main || t.Kind == TrackAudio }))
	if textLike(kind) {
		return min(at, first(0, video))
	}
	if v := first(at, video); kind == TrackVideo && v < len(p.Tracks) {
		return v
	}
	return at
}

// joinedPairs 有转场、并且紧挨着前一段的片段。
func joinedPairs(p *Project) map[string]bool {
	out := map[string]bool{}
	for _, t := range p.Tracks {
		if t.Kind != TrackVideo {
			continue
		}
		for i, c := range t.Clips { // 片段按时间排好、不重叠，前一段就是紧挨着的那段
			if i > 0 && joined(t.Clips[i-1], c) {
				out[c.ID] = true
			}
		}
	}
	return out
}
