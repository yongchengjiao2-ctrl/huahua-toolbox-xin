package cut

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

// 几段一起换轨道。规则和界面 groupMove.ts 完全一样（testdata/group_lanes.json 两边都跑），拖动时看到的就是松手后的结果：
//   - 只有和按住的那一段同类的轨道一起上下走，其余选中的留在原轨道，只跟着左右移动；
//   - 声音只在同用途的轨道之间走：指着用途不同的轨道时，改放最近的同用途轨道，没有就新建；几种用途一起选中时各走各的；
//   - 几条轨道一起走时层数相同，上下顺序不变，超出边缘就新建；画面不能到主轨下面；
//   - 放不下时不覆盖、不推开别人：朝拖动的方向找最近一条放得下的（主轨不算，要放主轨得直接拖上去），没有就在目标旁边新建；
//   - 整条轨道都拖走时搬的是轨道本身，名字、静音、音量、「在它有声时压低」都还在；只拖走一部分时新轨道照抄原轨道的设置。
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

// laneTake 一条轨道上选中的几段，以及它在同用途轨道里的序号
type laneTake struct {
	src   *Track
	order int // src 在全部轨道里的位置
	lane  int
	clips []*Clip
}

// laneRole 同类、同用途、没锁定的轨道，以及要从中拿走的片段
type laneRole struct {
	role  string
	lanes []*Track
	takes []laneTake
}

// laneUse 声音轨的用途，相同的才能互相放。声音设计的分轨还要同一类，静音的和没静音的也不混放（和 placeOnTrack 一致）。
func laneUse(t *Track) string {
	if t.SoundKind != "" {
		return fmt.Sprintf("%s/%s/%v", t.AudioRole, t.SoundKind, t.Muted)
	}
	return t.AudioRole
}

// laneLike 片段从 src 搬到新建的轨道 t 时，照抄会影响画面和声音的设置。
func laneLike(t, src *Track) {
	t.AudioRole, t.Muted, t.Solo, t.Hidden, t.VolumeDB = src.AudioRole, src.Muted, src.Solo, src.Hidden, src.VolumeDB
	keepSoundTrack(t, src)
}

func moveAcross(p *Project, a groupMove, ids map[string]bool) (*OpResult, error) {
	if len(ids) != len(a.ClipIDs) {
		return nil, errors.New("请选择多个不同片段")
	}
	home, _, _ := p.FindClip(a.AnchorClipID)
	var slide, from []*Track
	var roles []*laneRole
	delta, found := a.DeltaUs, 0
	for i, t := range p.Tracks {
		n, room := groupRoom(t, ids)
		found += n
		if n > 0 && t.Locked {
			return nil, errors.New("所选片段包含锁定轨道")
		}
		if t.Kind != home.Kind || t.Locked {
			if n > 0 {
				delta = max(delta, -room)
				slide = append(slide, t)
			}
			continue
		}
		at := slices.IndexFunc(roles, func(r *laneRole) bool { return r.role == laneUse(t) })
		if at < 0 {
			at, roles = len(roles), append(roles, &laneRole{role: laneUse(t)})
		}
		r := roles[at]
		if n > 0 {
			k := laneTake{src: t, order: i, lane: len(r.lanes)}
			for _, c := range t.Clips {
				if ids[c.ID] {
					k.clips = append(k.clips, c)
				}
			}
			delta = max(delta, -k.clips[0].StartUs) // 换轨道的只受时间线起点限制
			r.takes = append(r.takes, k)
			from = append(from, t)
		}
		r.lanes = append(r.lanes, t)
	}
	if found != len(ids) {
		return nil, errors.New("选择已失效，请重新框选")
	}
	if tooFar(from, delta) || tooFar(slide, delta) {
		return nil, errors.New("移动超出时间范围")
	}

	// 去哪几条轨道：want 是上下走几层，at 是新轨道插在第几条前面
	want, at := 0, slotDefault(p, home.Kind)
	if a.NewTrack {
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
		case dst.Locked:
			return nil, errors.New("目标轨道已锁定")
		}
		at = slices.Index(p.Tracks, dst)
		if laneUse(dst) != laneUse(home) { // 用途不同：从同一方向上最近的同用途轨道找起
			want = 1
			if at < slices.Index(p.Tracks, home) {
				want = -1
			}
		} else {
			r := roles[slices.IndexFunc(roles, func(r *laneRole) bool { return r.role == laneUse(home) })]
			i := slices.Index(r.lanes, home)
			want = slices.Index(r.lanes, dst) - i
			if home.Kind == TrackVideo { // 主轨下面没有画面轨
				want = min(want, len(r.lanes)-1-r.takes[len(r.takes)-1].lane)
				at = slices.Index(p.Tracks, r.lanes[i+want])
			}
		}
		if want == 0 {
			return nil, errors.New("主轨已经在最下面，选中的画面不能再往下移")
		}
		if home.Kind == TrackAudio && want > 0 {
			at++
		}
	}
	at = slotFor(p, home.Kind, at)
	split := joinedPairs(p)

	type fresh struct {
		laneTake
		at int
	}
	var news []fresh
	into := map[*Track][]*Clip{} // 放进已有的轨道
	landed := map[*Track]*Track{}
	for _, r := range roles {
		if len(r.takes) == 0 {
			continue
		}
		top, bottom := slices.Index(p.Tracks, r.lanes[0]), slices.Index(p.Tracks, r.lanes[len(r.lanes)-1])+1
		shift := 0
		if !a.NewTrack {
			shift = laneShift(r.lanes, r.takes, ids, want, delta)
		}
		for _, k := range r.takes {
			j := k.lane + shift
			switch {
			case shift != 0 && j >= 0 && j < len(r.lanes):
				into[r.lanes[j]], landed[k.src] = k.clips, r.lanes[j]
			case shift == 0 && (a.NewTrack || r.role == laneUse(home)):
				news = append(news, fresh{k, at})
			case want < 0:
				news = append(news, fresh{k, top})
			default:
				news = append(news, fresh{k, bottom})
			}
		}
	}
	slices.SortStableFunc(news, func(x, y fresh) int { return cmp.Or(cmp.Compare(x.at, y.at), cmp.Compare(x.order, y.order)) })

	gone := map[*Track]bool{} // 拖空了、要从原处拿掉的
	for _, r := range roles {
		for _, k := range r.takes {
			k.src.Clips = slices.DeleteFunc(slices.Clone(k.src.Clips), func(c *Clip) bool { return ids[c.ID] })
			gone[k.src] = a.RemoveEmptyTrack && !k.src.Main && len(k.src.Clips) == 0 && into[k.src] == nil
			for _, c := range k.clips {
				c.StartUs += delta
			}
		}
	}
	if delta != 0 {
		for _, t := range slide {
			slideTrack(t, ids, delta)
		}
	}
	for t, clips := range into {
		putGroup(t, clips)
	}
	var tracks []*Track
	for i := 0; i <= len(p.Tracks); i++ {
		for ; len(news) > 0 && news[0].at == i; news = news[1:] {
			src := news[0].src
			t := src
			if !gone[src] {
				t = addTrack(&Project{}, src.Kind, "")
				laneLike(t, src)
			}
			t.Clips, landed[src] = news[0].clips, t
			tracks = append(tracks, t)
		}
		if i < len(p.Tracks) && !gone[p.Tracks[i]] {
			tracks = append(tracks, p.Tracks[i])
		}
	}
	p.Tracks = tracks
	for src := range landed {
		if src.Main {
			packMain(src, "")
		}
	}
	followDuck(p, landed, gone)

	res := &OpResult{ClipIDs: a.ClipIDs, AtUs: math.MaxInt64, TrackID: landed[home].ID}
	for _, r := range roles {
		for _, k := range r.takes {
			res.AtUs = min(res.AtUs, k.clips[0].StartUs)
		}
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

// followDuck 指定在某条轨道有声时压低的音乐，那条轨道的片段换走以后，跟着新的轨道压低。
func followDuck(p *Project, landed map[*Track]*Track, gone map[*Track]bool) {
	to := map[string][]string{}
	for src, t := range landed {
		if t != src {
			to[src.ID] = []string{src.ID, t.ID}
			if gone[src] {
				to[src.ID] = []string{t.ID}
			}
		}
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			var under []string
			for _, id := range c.DuckUnder {
				next, moved := to[id]
				if !moved {
					next = []string{id}
				}
				for _, x := range next {
					if !slices.Contains(under, x) {
						under = append(under, x)
					}
				}
			}
			c.DuckUnder = under
		}
	}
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
