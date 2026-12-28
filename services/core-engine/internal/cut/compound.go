package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// 复合片段：几段合成一段，内容（完整的几条轨道）直接放在片段里，所以是一棵树，不会循环。
// 外面把它当一段视频用：里面那条时间线就是「素材」，inUs、durationUs、speed 的意思和视频片段一样。
// 里面引用的素材仍在草稿的素材表里。

// Compound 复合片段的内容。Width、Height 是新建时的画布大小。
type Compound struct {
	Width  int      `json:"width"`
	Height int      `json:"height"`
	Tracks []*Track `json:"tracks"`
}

// compoundDepth 最多套几层，防止渲染时一层层套下去。
const compoundDepth = 8

func tracksEnd(tracks []*Track) (end int64) {
	for _, t := range tracks {
		end = max(end, trackEnd(t))
	}
	return end
}

func (c *Compound) endUs() int64 { return tracksEnd(c.Tracks) }

// inside 把复合片段里面当成一个草稿：同一份素材表，轨道是里面的。改完要用 leave 写回。
func (p *Project) inside(c *Clip) *Project {
	return &Project{ID: p.ID, Name: c.Name, Ratio: p.Ratio, Width: c.Compound.Width, Height: c.Compound.Height, FPS: p.FPS,
		Rev: p.Rev, Media: p.Media, Folders: p.Folders, Markers: []*Marker{}, Tracks: c.Compound.Tracks}
}

// eachClip 走遍全部片段，包括复合片段里面的。
func (p *Project) eachClip(f func(t *Track, c *Clip)) { eachClipIn(p.Tracks, f) }

func eachClipIn(tracks []*Track, f func(t *Track, c *Clip)) {
	for _, t := range tracks {
		for _, c := range t.Clips {
			f(t, c)
			if c.Compound != nil {
				eachClipIn(c.Compound.Tracks, f)
			}
		}
	}
}

type compoundStep struct {
	track *Track
	clip  *Clip
}

// compoundPath 从最外层走到编号为 id 的复合片段；没有时返回空。
func compoundPath(tracks []*Track, id string) []compoundStep {
	for _, t := range tracks {
		for _, c := range t.Clips {
			if c.Compound == nil || c.Kind != "compound" {
				continue
			}
			if c.ID == id {
				return []compoundStep{{t, c}}
			}
			if rest := compoundPath(c.Compound.Tracks, id); rest != nil {
				return append([]compoundStep{{t, c}}, rest...)
			}
		}
	}
	return nil
}

// hostOf 编号为 id 的片段或轨道在哪个最外层的复合片段里面。
func (p *Project) hostOf(id string) (*Track, *Clip) {
	if id == "" {
		return nil, nil
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Compound != nil && holds(c.Compound.Tracks, id) {
				return t, c
			}
		}
	}
	return nil, nil
}

func holds(tracks []*Track, id string) bool {
	return slices.ContainsFunc(tracks, func(t *Track) bool {
		return t.ID == id || slices.ContainsFunc(t.Clips, func(c *Clip) bool {
			return c.ID == id || c.Compound != nil && holds(c.Compound.Tracks, id) ||
				id == trPrefix+c.ID || strings.HasPrefix(id, fxPrefix+c.ID+":") || slices.ContainsFunc(c.FX, func(f *Clip) bool { return f.ID == id })
		})
	})
}

func depthOf(tracks []*Track) (n int) {
	for _, t := range tracks {
		for _, c := range t.Clips {
			if c.Compound != nil {
				n = max(n, 1+depthOf(c.Compound.Tracks))
			}
		}
	}
	return n
}

// renewCompound 复制出来的一份：里面的轨道和片段都换新编号，互相的引用跟着换。
func renewCompound(c *Clip) {
	if c.Compound == nil {
		return
	}
	now := map[string]string{}
	for _, t := range c.Compound.Tracks {
		id := newID("t")
		now[t.ID], t.ID = id, id
		for _, x := range t.Clips {
			id := newID("c")
			now[x.ID], x.ID = id, id
			renewFX(x)
			renewCompound(x)
		}
	}
	for _, t := range c.Compound.Tracks {
		for _, x := range t.Clips {
			if id, ok := now[x.LinkedTo]; ok {
				x.LinkedTo = id
			}
			for i, id := range x.DuckUnder {
				if n, ok := now[id]; ok {
					x.DuckUnder[i] = n
				}
			}
		}
	}
}

// ---------- 改里面的内容 ----------

// scopeOf 操作参数里的 compoundId：这一步改的是哪个复合片段里面。
func scopeOf(raw json.RawMessage) string {
	if !bytes.Contains(raw, []byte(`"compoundId"`)) {
		return ""
	}
	var a struct {
		CompoundID string `json:"compoundId"`
	}
	_ = json.Unmarshal(raw, &a)
	return a.CompoundID
}

// scoped 操作作用的那条时间线：没有 compoundId 时就是草稿本身。
func (p *Project) scoped(raw json.RawMessage) *Project {
	if id := scopeOf(raw); id != "" {
		if path := compoundPath(p.Tracks, id); path != nil {
			return p.inside(path[len(path)-1].clip)
		}
	}
	return p
}

// 素材和文件夹是整个草稿共用的，在里面操作也作用于整个草稿。
var sharedOps = map[string]bool{"create_folder": true, "rename_folder": true, "delete_folder": true, "move_media": true, "delete_media": true, "note_media": true, opAddMedia: true}

// 只属于最外层的。
var outerOps = map[string]string{"set_project": "画幅和帧率在主时间线上改", "add_marker": "标记只能打在主时间线上", "delete_markers": "标记在主时间线上删", opExport: "回到主时间线再导出"}

func applyInside(p *Project, id string, op Op) (*OpResult, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(op.Args, &args); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	delete(args, "compoundId")
	clean, _ := json.Marshal(args)
	op.Args = clean
	if sharedOps[op.Type] {
		return apply(p, op)
	}
	if why := outerOps[op.Type]; why != "" {
		return nil, errors.New(why)
	}
	path := compoundPath(p.Tracks, id)
	if path == nil {
		return nil, errors.New("没有这个复合片段，可能已经解除或删除")
	}
	for _, s := range path {
		if s.track.Locked {
			return nil, errors.New("复合片段所在的轨道已锁定")
		}
	}
	ends := make([]int64, len(path))
	for i, s := range path {
		ends[i] = s.clip.Compound.endUs()
	}
	target := path[len(path)-1].clip
	sub := p.inside(target)
	if op.Type == "create_compound" && len(path)+1+depthOf(sub.Tracks) > compoundDepth {
		return nil, fmt.Errorf("复合片段最多套 %d 层", compoundDepth)
	}
	res, err := apply(sub, op)
	if err != nil {
		return nil, err
	}
	if tracksEnd(sub.Tracks) <= 0 {
		return nil, errors.New("复合片段里至少要留一段；不要它了，就回到外面删除整个复合片段")
	}
	target.Compound.Tracks, p.Media, p.Folders = sub.Tracks, sub.Media, sub.Folders
	for i := len(path) - 1; i >= 0; i-- { // 里面变长变短，一层层往外跟着变
		fitCompound(path[i].track, path[i].clip, ends[i])
	}
	return res, nil
}

// fitCompound 里面的长度变了以后调整外面这一段：原来放到结尾的，跟着变长变短；裁过尾巴的不动，只是不能超出内容。
func fitCompound(t *Track, c *Clip, was int64) {
	now := c.Compound.endUs()
	if now == was || now <= 0 {
		return
	}
	span := sourceSpan(c)
	if span <= 0 {
		return
	}
	next := span
	if c.InUs+span >= was-Second/60 {
		next = now - c.InUs
	}
	next = min(next, now-c.InUs)
	if next < Second/30 { // 露出来的那一截已经没有了，改成从头显示
		c.InUs, next = 0, now
	}
	if next == span {
		return
	}
	dur := max(1, int64(math.Round(float64(c.DurationUs)*float64(next)/float64(span))))
	if !t.magnetic() { // 后面紧跟着别的片段时，不压到它上面
		for _, o := range t.Clips {
			if o != c && o.StartUs >= c.EndUs()-joinSlack && o.StartUs < c.StartUs+dur {
				dur = min(dur, max(c.DurationUs, o.StartUs-c.StartUs))
			}
		}
	}
	c.DurationUs = dur
	if t.Main {
		packMain(t, "")
	}
}

// ---------- 新建 ----------

func opCreateCompound(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
		Name    string   `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range a.ClipIDs {
		want[id] = true
	}
	var (
		tracks       []*Track // 里面的轨道，自上而下
		from         = make(map[*Track]*Track)
		start, end   = int64(math.MaxInt64), int64(0)
		found        int
		seen, onMain bool
		newIDs       = map[string]string{}
	)
	for _, t := range p.Tracks {
		var take []*Clip
		for _, c := range t.Clips {
			if want[c.ID] {
				take = append(take, c)
				start, end = min(start, c.StartUs), max(end, c.EndUs())
			}
		}
		if len(take) == 0 {
			continue
		}
		if t.Locked {
			return nil, fmt.Errorf("轨道「%s」已锁定，先解锁", t.Name)
		}
		found += len(take)
		seen = seen || t.Kind != TrackEffect
		onMain = onMain || t.Main
		in := &Track{ID: newID("t"), Kind: t.Kind, Name: t.Name, AudioRole: t.AudioRole, SoundKind: t.SoundKind, Main: t.Main, Muted: t.Muted, Hidden: t.Hidden, Solo: t.Solo, VolumeDB: t.VolumeDB, Clips: take}
		newIDs[t.ID], from[in] = in.ID, t
		tracks = append(tracks, in)
	}
	switch {
	case found == 0:
		return nil, errors.New("先选中要合成的片段")
	case !seen:
		return nil, errors.New("只选了特效，里面没有画面和声音，请连同画面一起选")
	case depthOf(tracks)+1 > compoundDepth:
		return nil, fmt.Errorf("复合片段最多套 %d 层", compoundDepth)
	}
	soundOnly := !slices.ContainsFunc(tracks, func(t *Track) bool { return t.Kind != TrackAudio })
	if len(p.Tracks) > 0 && found == 1 && len(tracks) == 1 && tracks[0].Clips[0].Kind == "compound" {
		return nil, errors.New("这一段已经是复合片段")
	}

	c := &Clip{ID: newID("c"), Kind: "compound", Name: strings.TrimSpace(a.Name), StartUs: start, DurationUs: end - start, Speed: 1, Volume: 1, Transform: defaultTransform()}
	if c.Name == "" {
		n := 1
		p.eachClip(func(_ *Track, o *Clip) {
			if o.Kind == "compound" {
				n++
			}
		})
		c.Name = fmt.Sprintf("复合片段 %d", n)
	}

	// 从原来的轨道上拿走。主轨第一段如果和前面没选中的一段之间有转场，这个转场留在外面。
	place := -1
	for _, in := range tracks {
		t := from[in]
		if first := in.Clips[0]; t.Main {
			place = slices.Index(t.Clips, first)
			if place > 0 && !want[t.Clips[place-1].ID] && joined(t.Clips[place-1], first) {
				c.Transition, first.Transition = first.Transition, nil
			}
		}
		t.Clips = slices.DeleteFunc(slices.Clone(t.Clips), func(o *Clip) bool { return want[o.ID] })
		if t.Clips == nil {
			t.Clips = []*Clip{}
		}
	}
	// 里面的时间从 0 开始；跨到外面的压低指定跟着换成里面的轨道，指不到的去掉
	for _, in := range tracks {
		for _, x := range in.Clips {
			x.StartUs -= start
			var under []string
			for _, id := range x.DuckUnder {
				if n := newIDs[id]; n != "" {
					under = append(under, n)
				}
			}
			x.DuckUnder = under
		}
	}
	tracks = withMain(tracks)
	c.Compound = &Compound{Width: p.Width, Height: p.Height, Tracks: tracks}

	res := &OpResult{ClipIDs: []string{c.ID}}
	var host *Track
	free := func(t *Track) bool { return !overlaps(t, c.StartUs, c.DurationUs, c.ID) }
	switch {
	case onMain:
		host = p.MainTrack()
		if host.magnetic() {
			host.Clips = slices.Insert(host.Clips, place, c)
			packMain(host, "")
			if c.StartUs != start {
				res.Info = "主轨首尾相接，复合片段的位置跟着变了"
			}
		} else if free(host) {
			host.Clips = append(host.Clips, c)
			sortClips(host)
		} else {
			host = nil // 选中的几段中间夹着没选的，放不进原来的位置
		}
	case soundOnly:
		host = pickHost(tracks, from, TrackAudio, free)
	default:
		host = pickHost(tracks, from, TrackVideo, free)
	}
	if host == nil {
		host = &Track{ID: newID("t"), Kind: TrackVideo, Name: "画中画"}
		top := slices.IndexFunc(p.Tracks, func(t *Track) bool { return newIDs[t.ID] != "" })
		if soundOnly {
			host.Kind, host.Name = TrackAudio, "音频"
		}
		host.Clips = nil
		p.Tracks = slices.Insert(p.Tracks, max(0, top), host)
	}
	if !slices.Contains(host.Clips, c) {
		host.Clips = append(host.Clips, c)
		sortClips(host)
	}
	// 拿空了的轨道一起删掉，主轨除外
	p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool {
		return newIDs[t.ID] != "" && t != host && !t.Main && len(t.Clips) == 0
	})
	res.TrackID, res.AtUs = host.ID, c.StartUs
	return res, nil
}

// pickHost 在原来的轨道里找一条放得下的，从下往上找。
func pickHost(tracks []*Track, from map[*Track]*Track, kind TrackKind, free func(*Track) bool) *Track {
	for i := len(tracks) - 1; i >= 0; i-- {
		if t := from[tracks[i]]; t != nil && t.Kind == kind && free(t) {
			return t
		}
	}
	return nil
}

// withMain 里面也要有一条主轨：没选主轨时用最下面的画面轨，再没有就补一条空的。位置原样保留，需要时关掉磁吸。
func withMain(tracks []*Track) []*Track {
	var main *Track
	last := -1
	for i, t := range tracks {
		if t.Main {
			main = t
		}
		if t.Kind == TrackVideo {
			last = i
		}
	}
	if main == nil && last >= 0 {
		main = tracks[last]
		main.Main = true
	}
	if main == nil {
		main = &Track{ID: newID("t"), Kind: TrackVideo, Name: "主轨", Main: true, Clips: []*Clip{}}
		at := slices.IndexFunc(tracks, func(t *Track) bool { return t.Kind == TrackAudio })
		if at < 0 {
			at = len(tracks)
		}
		return slices.Insert(tracks, at, main)
	}
	main.Name = "主轨"
	var at int64
	for _, c := range main.Clips {
		if abs64(c.StartUs-at) > joinSlack {
			main.Free = true
		}
		at = c.EndUs()
	}
	return tracks
}

// ---------- 解除 ----------

// plainOuter 外面没有改过这一段：原速、完整、没有画面和声音上的调整。解除、摊平以后和原来一模一样。
func plainOuter(c *Clip) bool {
	return sameTiming(c) && c.InUs == 0 && abs64(c.DurationUs-c.Compound.endUs()) <= joinSlack && plainLook(c) && c.Transition == nil && plainSound(c)
}

func sameTiming(c *Clip) bool {
	return c.Kind == "compound" && c.Ramp == nil && !c.Reversed && math.Abs(constSpeed(c)-1) < 1e-6
}

func plainLook(c *Clip) bool {
	tr := c.Transform
	g := c.Grade == nil || *c.Grade == (Grade{Intensity: c.Grade.Intensity}) // 没有滤镜时强度不起作用
	return g && tr == defaultTransform() && len(c.Effects) == 0 && len(c.FX) == 0 && c.Crop == nil && c.Blend == "" && c.Background == nil && c.Anim == nil && c.Mask == nil && len(c.Keyframes) == 0
}

func plainSound(c *Clip) bool {
	return c.Volume == 1 && c.FadeInUs == 0 && c.FadeOutUs == 0 && c.DuckDB == 0 && !c.Denoise && !c.Enhance && c.Voice == "" && !hasKeys(c, "volume")
}

// opDissolveCompound 把里面的片段放回时间线。裁掉的部分不放回；恒定变速和音量算进每一段，其余套在整段上的调整没法拆开，如实说明。
func opDissolveCompound(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string `json:"clipId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	host, idx, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if c.Kind != "compound" || c.Compound == nil {
		return nil, errors.New("这一段不是复合片段")
	}
	if host.Locked {
		return nil, errors.New("轨道已锁定")
	}
	var lost []string
	if !plainLook(c) {
		lost = append(lost, "画面调整")
	}
	if c.Ramp != nil || c.Reversed {
		lost = append(lost, "曲线变速和倒放")
	}
	if s := *c; true {
		s.Volume = 1
		if !plainSound(&s) {
			lost = append(lost, "淡入淡出等声音调整")
		}
	}
	speed := constSpeed(c)
	lo, hi := c.InUs, c.InUs+sourceSpan(c)
	res := &OpResult{AtUs: c.StartUs}
	host.Clips = slices.Delete(slices.Clone(host.Clips), idx, idx+1)
	at := slices.Index(p.Tracks, host)
	base := at // 上面的轨道依次插在这里
	remap := map[string]string{}
	inner := c.Compound.Tracks
	for i := len(inner) - 1; i >= 0; i-- { // 自下而上，先放主轨，其余依次往上
		t := inner[i]
		clips := cutClips(t.Clips, lo, hi, speed, c.Volume)
		for _, x := range clips {
			x.StartUs += c.StartUs
			res.ClipIDs = append(res.ClipIDs, x.ID)
		}
		if len(clips) == 0 {
			remap[t.ID] = ""
			continue
		}
		if t.Main && host.Kind == TrackVideo { // 里面的主轨回到原来的位置
			if c.Transition != nil && clips[0].Transition == nil {
				clips[0].Transition = c.Transition
			}
			host.Clips = slices.Insert(host.Clips, idx, clips...)
			host.Muted, host.Hidden = host.Muted || t.Muted && len(host.Clips) == len(clips), host.Hidden || t.Hidden && len(host.Clips) == len(clips)
			if host.Main {
				packMain(host, "")
			} else {
				sortClips(host)
			}
			remap[t.ID] = host.ID
			continue
		}
		fits := func(o *Track) bool {
			if o.Kind != t.Kind || o.Name != t.Name && !(o == host && t.Kind == TrackAudio) || o.AudioRole != t.AudioRole || o.SoundKind != t.SoundKind || o.Main || o.Locked || o.Muted != t.Muted || o.Hidden != t.Hidden || o.Solo != t.Solo || o.VolumeDB != t.VolumeDB {
				return false
			}
			return !slices.ContainsFunc(clips, func(x *Clip) bool { return overlaps(o, x.StartUs, x.DurationUs, "") })
		}
		if k := slices.IndexFunc(p.Tracks, fits); k >= 0 {
			o := p.Tracks[k]
			o.Clips = append(o.Clips, clips...)
			sortClips(o)
			remap[t.ID] = o.ID
			continue
		}
		n := &Track{ID: newID("t"), Kind: t.Kind, Name: t.Name, AudioRole: t.AudioRole, SoundKind: t.SoundKind, Muted: t.Muted, Hidden: t.Hidden, Solo: t.Solo, VolumeDB: t.VolumeDB, Clips: clips}
		if t.Kind == TrackAudio {
			k := slices.IndexFunc(p.Tracks, func(o *Track) bool { return o.Kind == TrackAudio })
			if host.Kind == TrackAudio {
				k = slices.Index(p.Tracks, host)
			}
			if k < 0 {
				k = len(p.Tracks)
			}
			p.Tracks = slices.Insert(p.Tracks, k, n)
			if k <= base {
				base++
			}
		} else {
			p.Tracks = slices.Insert(p.Tracks, base, n)
		}
		remap[t.ID] = n.ID
	}
	eachClipIn(p.Tracks, func(_ *Track, x *Clip) {
		if !slices.Contains(res.ClipIDs, x.ID) || len(x.DuckUnder) == 0 {
			return
		}
		var under []string
		for _, id := range x.DuckUnder {
			if remap[id] != "" {
				under = append(under, remap[id])
			}
		}
		x.DuckUnder = under
	})
	if !host.Main && len(host.Clips) == 0 {
		p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == host })
	}
	if len(res.ClipIDs) == 0 {
		return nil, errors.New("这个复合片段里是空的，直接删除就行")
	}
	res.TrackID = trackIDOf(p, res.ClipIDs[0])
	if len(lost) > 0 {
		res.Info = "套在整个复合片段上的" + strings.Join(lost, "、") + "没有带到每一段上"
	}
	return res, nil
}

func trackIDOf(p *Project, clipID string) string {
	if t, _, _ := p.FindClip(clipID); t != nil {
		return t.ID
	}
	return ""
}

// cutClips 取出 [lo, hi) 里的片段，时间从 0 开始，按倍速压缩，音量乘上 vol。
func cutClips(clips []*Clip, lo, hi int64, speed, vol float64) []*Clip {
	var out []*Clip
	for _, src := range clips {
		s, e := max(src.StartUs, lo), min(src.EndUs(), hi)
		if e-s < 1000 {
			continue
		}
		c := src
		if l0, l1 := s-c.StartUs, e-c.StartUs; l0 > 0 || l1 < c.DurationUs {
			retime(c, l0, l1)
			if l0 > 0 {
				c.Transition, c.FadeInUs = nil, 0
			}
			if e < src.StartUs+src.DurationUs {
				c.FadeOutUs = 0
			}
		}
		c.StartUs = int64(math.Round(float64(s-lo) / speed))
		if math.Abs(speed-1) > 1e-6 {
			scaleTime(c, speed)
		}
		if vol != 1 {
			c.Volume *= vol
			for i := range c.Keyframes {
				if c.Keyframes[i].Property == "volume" {
					c.Keyframes[i].Value = clampProp("volume", c.Keyframes[i].Value*vol)
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// scaleTime 整段加速 k 倍：时长、关键帧、淡入淡出、动画一起缩短。
func scaleTime(c *Clip, k float64) {
	f := func(v int64) int64 { return int64(math.Round(float64(v) / k)) }
	c.DurationUs, c.FadeInUs, c.FadeOutUs = max(1, f(c.DurationUs)), f(c.FadeInUs), f(c.FadeOutUs)
	if c.Kind == "video" || c.Kind == "audio" || c.Kind == "compound" {
		c.Speed *= k
		if c.Ramp != nil {
			for i := range c.Ramp.Points {
				c.Ramp.Points[i].Speed *= k
			}
		}
	}
	for i := range c.Keyframes {
		c.Keyframes[i].AtUs = f(c.Keyframes[i].AtUs)
	}
	scaleFX(c, 1/k)
	if c.Transition != nil {
		c.Transition.DurationUs = f(c.Transition.DurationUs)
	}
	if c.Anim != nil {
		c.Anim.InUs, c.Anim.OutUs = f(c.Anim.InUs), f(c.Anim.OutUs)
	}
}

// withScope 把 compoundId 放回重新生成的参数里。
func withScope(raw json.RawMessage, id string) json.RawMessage {
	if id == "" {
		return raw
	}
	var a map[string]json.RawMessage
	if json.Unmarshal(raw, &a) != nil {
		return raw
	}
	a["compoundId"], _ = json.Marshal(id)
	out, _ := json.Marshal(a)
	return out
}

// compoundVoice 复合片段里有人声的区间，换算到外面的时间线上。
func compoundVoice(p *Project, c *Clip, peaks peakSource) ([]timeSpan, []string) {
	in, rough := voiceSpans(p.inside(c), peaks)
	if len(in) == 0 {
		return nil, rough
	}
	var out []timeSpan
	open := int64(-1)
	for t := int64(0); t < c.DurationUs; t += voiceStepUs {
		at := int64(srcAt(c, float64(t)))
		on := clampProp("volume", AnimValue(c, "volume", t))*fadeAt(c, t) > 0.05 && slices.ContainsFunc(in, func(s timeSpan) bool { return at >= s.a && at < s.b })
		if on && open < 0 {
			open = t
		}
		if !on && open >= 0 {
			out = append(out, timeSpan{c.StartUs + open, c.StartUs + t})
			open = -1
		}
	}
	if open >= 0 {
		out = append(out, timeSpan{c.StartUs + open, c.EndUs()})
	}
	return out, rough
}
