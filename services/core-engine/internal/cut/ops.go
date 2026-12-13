package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Op 是对时间线的一次原子编辑。界面、MCP、Agent 剪辑计划全部走同一套 Op，
// 所以任何编程工具通过 MCP 做的修改，与人在界面上的操作完全等价，可撤销、可回放。
type Op struct {
	Type string          `json:"type"`
	Args json.RawMessage `json:"args,omitempty"`
}

// OpResult 返回受影响的对象，以及界面上光标动画应该落在哪里。
type OpResult struct {
	ClipIDs []string `json:"clipIds,omitempty"`
	TrackID string   `json:"trackId,omitempty"`
	AtUs    int64    `json:"atUs"`
	Info    string   `json:"info,omitempty"`
}

var ErrUnknownOp = errors.New("未知操作")

// OpTypes 列出所有可用操作（供 MCP 和文档使用）。
var OpTypes = []string{
	"add_track", "set_track", "add_clip", "add_text", "add_solid", "set_captions",
	"move_clip", "trim_clip", "split_clip", "delete_clips", "duplicate_clip", "freeze_frame",
	"set_clip", "set_project", "add_marker", "delete_markers",
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("参数格式错误: %w", err)
	}
	return v, nil
}

// Apply 在工程上执行一个操作。调用方负责快照（撤销）与持久化。
func Apply(p *Project, op Op) (*OpResult, error) {
	switch op.Type {
	case "add_track":
		return opAddTrack(p, op.Args)
	case "set_track":
		return opSetTrack(p, op.Args)
	case "add_clip":
		return opAddClip(p, op.Args)
	case "add_text":
		return opAddText(p, op.Args)
	case "add_solid":
		return opAddSolid(p, op.Args)
	case "set_captions":
		return opSetCaptions(p, op.Args)
	case "move_clip":
		return opMoveClip(p, op.Args)
	case "trim_clip":
		return opTrimClip(p, op.Args)
	case "split_clip":
		return opSplitClip(p, op.Args)
	case "delete_clips":
		return opDeleteClips(p, op.Args)
	case "duplicate_clip":
		return opDuplicateClip(p, op.Args)
	case "freeze_frame":
		return opFreezeFrame(p, op.Args)
	case "set_clip":
		return opSetClip(p, op.Args)
	case "set_project":
		return opSetProject(p, op.Args)
	case "add_marker":
		return opAddMarker(p, op.Args)
	case "delete_markers":
		return opDeleteMarkers(p, op.Args)
	}
	return nil, fmt.Errorf("%w: %s", ErrUnknownOp, op.Type)
}

// ---------- 轨道 ----------

func opAddTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Kind TrackKind `json:"kind"`
		Name string    `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t := addTrack(p, a.Kind, a.Name)
	return &OpResult{TrackID: t.ID}, nil
}

func addTrack(p *Project, kind TrackKind, name string) *Track {
	if kind != TrackAudio && kind != TrackText {
		kind = TrackVideo
	}
	if name == "" {
		name = map[TrackKind]string{TrackVideo: "画中画", TrackAudio: "音频", TrackText: "文本"}[kind]
	}
	t := &Track{ID: newID("t"), Kind: kind, Name: name, Clips: []*Clip{}}
	// 视觉/文本轨插在主轨上方，音频轨放在最下方。
	if kind == TrackAudio {
		p.Tracks = append(p.Tracks, t)
		return t
	}
	idx := 0
	for i, tr := range p.Tracks {
		if tr.Main {
			idx = i
			break
		}
	}
	p.Tracks = append(p.Tracks[:idx], append([]*Track{t}, p.Tracks[idx:]...)...)
	return t
}

func opSetTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		TrackID string  `json:"trackId"`
		Name    *string `json:"name"`
		Muted   *bool   `json:"muted"`
		Locked  *bool   `json:"locked"`
		Hidden  *bool   `json:"hidden"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t := p.FindTrack(a.TrackID)
	if t == nil {
		return nil, errors.New("轨道不存在")
	}
	if a.Name != nil {
		t.Name = *a.Name
	}
	if a.Muted != nil {
		t.Muted = *a.Muted
	}
	if a.Locked != nil {
		t.Locked = *a.Locked
	}
	if a.Hidden != nil {
		t.Hidden = *a.Hidden
	}
	return &OpResult{TrackID: t.ID}, nil
}

// ---------- 放置片段 ----------

func trackEnd(t *Track) int64 {
	var end int64
	for _, c := range t.Clips {
		if e := c.EndUs(); e > end {
			end = e
		}
	}
	return end
}

func overlaps(t *Track, start, dur int64, ignore string) bool {
	for _, c := range t.Clips {
		if c.ID == ignore {
			continue
		}
		if start < c.EndUs() && c.StartUs < start+dur {
			return true
		}
	}
	return false
}

// placeOnTrack 把片段放到轨道上：主轨磁吸插入；其他轨道重叠时自动新建同类轨道（与剪映一致）。
func placeOnTrack(p *Project, t *Track, c *Clip, explicitStart bool) *Track {
	if t.Main {
		if !explicitStart {
			c.StartUs = trackEnd(t)
		}
		t.Clips = append(t.Clips, c)
		packMain(t, c.ID)
		return t
	}
	if !explicitStart {
		c.StartUs = trackEnd(t)
	}
	if c.StartUs < 0 {
		c.StartUs = 0
	}
	if overlaps(t, c.StartUs, c.DurationUs, c.ID) {
		// 找一条同类且空闲的轨道，没有就新建
		for _, other := range p.Tracks {
			if other.Kind == t.Kind && !other.Main && !other.Locked && !overlaps(other, c.StartUs, c.DurationUs, c.ID) {
				other.Clips = append(other.Clips, c)
				sortClips(other)
				return other
			}
		}
		nt := addTrack(p, t.Kind, "")
		nt.Clips = append(nt.Clips, c)
		return nt
	}
	t.Clips = append(t.Clips, c)
	sortClips(t)
	return t
}

func sortClips(t *Track) {
	sort.SliceStable(t.Clips, func(i, j int) bool { return t.Clips[i].StartUs < t.Clips[j].StartUs })
}

// packMain 让主轨片段首尾相接（磁吸）。moved 片段以它的 StartUs 决定插入顺序。
func packMain(t *Track, moved string) {
	var mv *Clip
	others := make([]*Clip, 0, len(t.Clips))
	for _, c := range t.Clips {
		if c.ID == moved && moved != "" {
			mv = c
			continue
		}
		others = append(others, c)
	}
	sort.SliceStable(others, func(i, j int) bool { return others[i].StartUs < others[j].StartUs })
	if mv != nil {
		// 落点越过某片段中点，就排在它后面
		idx := 0
		for _, c := range others {
			if mv.StartUs > c.StartUs+c.DurationUs/2 {
				idx++
			}
		}
		others = append(others[:idx], append([]*Clip{mv}, others[idx:]...)...)
	}
	t.Clips = others
	var at int64
	for _, c := range t.Clips {
		c.StartUs = at
		at += c.DurationUs
	}
}

func defaultTrackFor(p *Project, kind string) *Track {
	want := TrackVideo
	switch kind {
	case "audio":
		want = TrackAudio
	case "text", "caption":
		want = TrackText
	}
	if want == TrackVideo {
		if m := p.MainTrack(); m != nil {
			return m
		}
	}
	for _, t := range p.Tracks {
		if t.Kind == want && !t.Locked {
			return t
		}
	}
	return addTrack(p, want, "")
}

func opAddClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MediaID    string `json:"mediaId"`
		TrackID    string `json:"trackId"`
		StartUs    *int64 `json:"startUs"`
		InUs       int64  `json:"inUs"`
		DurationUs int64  `json:"durationUs"`
		AsAudio    bool   `json:"asAudio"`
	}](raw)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(a.MediaID)
	if m == nil {
		return nil, errors.New("素材不存在，先调用 import_media")
	}
	kind := m.Kind
	if a.AsAudio && m.HasAudio {
		kind = "audio"
	}
	dur := a.DurationUs
	if m.Kind == "image" {
		if dur <= 0 {
			dur = 3 * Second
		}
	} else {
		avail := m.DurationUs - a.InUs
		if avail <= 0 {
			return nil, errors.New("入点超出素材时长")
		}
		if dur <= 0 || dur > avail {
			dur = avail
		}
	}
	c := &Clip{ID: newID("c"), MediaID: m.ID, Kind: kind, Name: m.Name, InUs: a.InUs, DurationUs: dur, Speed: 1, Volume: 1, Transform: defaultTransform()}
	var t *Track
	if a.TrackID != "" {
		t = p.FindTrack(a.TrackID)
	}
	if t == nil {
		t = defaultTrackFor(p, kind)
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	if a.StartUs != nil {
		c.StartUs = *a.StartUs
	}
	t = placeOnTrack(p, t, c, a.StartUs != nil)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

func defaultTextStyle() *TextStyle {
	return &TextStyle{Size: 0.055, Color: "#FFFFFF", Stroke: "#000000", StrokeW: 0.12, Align: "center", Bold: true}
}

func opAddText(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Text       string     `json:"text"`
		TrackID    string     `json:"trackId"`
		StartUs    int64      `json:"startUs"`
		DurationUs int64      `json:"durationUs"`
		Style      *TextStyle `json:"style"`
		Y          *float64   `json:"y"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Text) == "" {
		a.Text = "默认文本"
	}
	if a.DurationUs <= 0 {
		a.DurationUs = 3 * Second
	}
	c := &Clip{ID: newID("c"), Kind: "text", Text: a.Text, StartUs: a.StartUs, DurationUs: a.DurationUs, Speed: 1, Volume: 1, Transform: defaultTransform(), Style: defaultTextStyle()}
	if a.Style != nil {
		c.Style = a.Style
	}
	if a.Y != nil {
		c.Transform.Y = *a.Y
	} else {
		c.Transform.Y = -0.45
	}
	var t *Track
	if a.TrackID != "" {
		t = p.FindTrack(a.TrackID)
	}
	if t == nil {
		t = defaultTrackFor(p, "text")
	}
	t = placeOnTrack(p, t, c, true)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

func opAddSolid(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Color      string `json:"color"`
		StartUs    *int64 `json:"startUs"`
		DurationUs int64  `json:"durationUs"`
		TrackID    string `json:"trackId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.Color == "" {
		a.Color = "#000000"
	}
	if a.DurationUs <= 0 {
		a.DurationUs = 2 * Second
	}
	c := &Clip{ID: newID("c"), Kind: "solid", Name: "色块", Color: a.Color, DurationUs: a.DurationUs, Speed: 1, Volume: 1, Transform: defaultTransform()}
	if a.StartUs != nil {
		c.StartUs = *a.StartUs
	}
	t := p.FindTrack(a.TrackID)
	if t == nil {
		t = defaultTrackFor(p, "video")
	}
	t = placeOnTrack(p, t, c, a.StartUs != nil)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

type CaptionCue struct {
	StartUs    int64  `json:"startUs"`
	DurationUs int64  `json:"durationUs"`
	Text       string `json:"text"`
	LinkedTo   string `json:"linkedTo,omitempty"`
}

func opSetCaptions(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Cues    []CaptionCue `json:"cues"`
		Style   *TextStyle   `json:"style"`
		Replace bool         `json:"replace"`
	}](raw)
	if err != nil {
		return nil, err
	}
	var t *Track
	for _, tr := range p.Tracks {
		if tr.Kind == TrackText && tr.Name == "字幕" {
			t = tr
		}
	}
	if t == nil {
		t = addTrack(p, TrackText, "字幕")
	}
	if a.Replace {
		t.Clips = []*Clip{}
	}
	style := a.Style
	if style == nil {
		style = defaultTextStyle()
	}
	ids := []string{}
	for _, cue := range a.Cues {
		if strings.TrimSpace(cue.Text) == "" || cue.DurationUs <= 0 {
			continue
		}
		st := *style
		c := &Clip{ID: newID("c"), Kind: "caption", Text: cue.Text, StartUs: cue.StartUs, DurationUs: cue.DurationUs, Speed: 1, Volume: 1, Transform: defaultTransform(), Style: &st, LinkedTo: cue.LinkedTo}
		c.Transform.Y = -0.62
		t.Clips = append(t.Clips, c)
		ids = append(ids, c.ID)
	}
	sortClips(t)
	var at int64
	if len(a.Cues) > 0 {
		at = a.Cues[0].StartUs
	}
	return &OpResult{ClipIDs: ids, TrackID: t.ID, AtUs: at, Info: fmt.Sprintf("%d 条字幕", len(ids))}, nil
}

// ---------- 编辑 ----------

func opMoveClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID  string `json:"clipId"`
		StartUs int64  `json:"startUs"`
		TrackID string `json:"trackId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	src, idx, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if src.Locked {
		return nil, errors.New("轨道已锁定")
	}
	dst := src
	if a.TrackID != "" && a.TrackID != src.ID {
		dst = p.FindTrack(a.TrackID)
		if dst == nil {
			return nil, errors.New("目标轨道不存在")
		}
		if dst.Locked {
			return nil, errors.New("目标轨道已锁定")
		}
	}
	src.Clips = append(src.Clips[:idx], src.Clips[idx+1:]...)
	if src.Main {
		packMain(src, "")
	}
	if a.StartUs < 0 {
		a.StartUs = 0
	}
	c.StartUs = a.StartUs
	dst = placeOnTrack(p, dst, c, true)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: dst.ID, AtUs: c.StartUs}, nil
}

func sourceSpan(c *Clip) int64 {
	sp := c.Speed
	if sp <= 0 {
		sp = 1
	}
	return int64(float64(c.DurationUs) * sp)
}

func opTrimClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string `json:"clipId"`
		Side   string `json:"side"` // left | right
		ToUs   int64  `json:"toUs"` // 时间线上的新边界
	}](raw)
	if err != nil {
		return nil, err
	}
	t, _, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	sp := c.Speed
	if sp <= 0 {
		sp = 1
	}
	m := p.FindMedia(c.MediaID)
	minDur := Second / 30
	switch a.Side {
	case "left":
		delta := a.ToUs - c.StartUs // 正数 = 向右收
		if c.DurationUs-delta < minDur {
			delta = c.DurationUs - minDur
		}
		newIn := c.InUs + int64(float64(delta)*sp)
		if m != nil && m.Kind != "image" && newIn < 0 {
			delta = -int64(float64(c.InUs) / sp)
			newIn = 0
		}
		if c.StartUs+delta < 0 {
			delta = -c.StartUs
			newIn = c.InUs + int64(float64(delta)*sp)
		}
		if c.MediaID != "" {
			c.InUs = newIn
		}
		c.StartUs += delta
		c.DurationUs -= delta
	case "right":
		nd := a.ToUs - c.StartUs
		if nd < minDur {
			nd = minDur
		}
		if m != nil && m.Kind != "image" {
			maxDur := int64(float64(m.DurationUs-c.InUs) / sp)
			if nd > maxDur {
				nd = maxDur
			}
		}
		c.DurationUs = nd
	default:
		return nil, errors.New("side 只能是 left 或 right")
	}
	if t.Main {
		packMain(t, "")
	}
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: a.ToUs}, nil
}

func cloneClip(c *Clip) *Clip {
	b, _ := json.Marshal(c)
	var n Clip
	_ = json.Unmarshal(b, &n)
	n.ID = newID("c")
	return &n
}

func splitAt(t *Track, idx int, c *Clip, at int64) *Clip {
	sp := c.Speed
	if sp <= 0 {
		sp = 1
	}
	left := at - c.StartUs
	right := cloneClip(c)
	right.StartUs = at
	right.DurationUs = c.DurationUs - left
	if c.MediaID != "" {
		right.InUs = c.InUs + int64(float64(left)*sp)
	}
	right.Transition = nil
	right.FadeInUs = 0
	c.DurationUs = left
	c.FadeOutUs = 0
	t.Clips = append(t.Clips[:idx+1], append([]*Clip{right}, t.Clips[idx+1:]...)...)
	return right
}

func opSplitClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID  string `json:"clipId"`
		TrackID string `json:"trackId"`
		AtUs    int64  `json:"atUs"`
	}](raw)
	if err != nil {
		return nil, err
	}
	res := &OpResult{AtUs: a.AtUs}
	for _, t := range p.Tracks {
		if t.Locked || (a.TrackID != "" && t.ID != a.TrackID) {
			continue
		}
		for i := 0; i < len(t.Clips); i++ {
			c := t.Clips[i]
			if a.ClipID != "" && c.ID != a.ClipID {
				continue
			}
			if a.AtUs > c.StartUs && a.AtUs < c.EndUs() {
				r := splitAt(t, i, c, a.AtUs)
				res.ClipIDs = append(res.ClipIDs, c.ID, r.ID)
				res.TrackID = t.ID
				i++
			}
		}
	}
	if len(res.ClipIDs) == 0 {
		return nil, errors.New("播放头不在任何片段内")
	}
	return res, nil
}

func opDeleteClips(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
		Ripple  bool     `json:"ripple"`
	}](raw)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range a.ClipIDs {
		want[id] = true
	}
	res := &OpResult{}
	for _, t := range p.Tracks {
		if t.Locked {
			continue
		}
		kept := t.Clips[:0]
		var removedSpans [][2]int64
		for _, c := range t.Clips {
			if want[c.ID] {
				res.ClipIDs = append(res.ClipIDs, c.ID)
				removedSpans = append(removedSpans, [2]int64{c.StartUs, c.DurationUs})
				if res.TrackID == "" {
					res.TrackID, res.AtUs = t.ID, c.StartUs
				}
				continue
			}
			kept = append(kept, c)
		}
		t.Clips = kept
		if t.Main {
			packMain(t, "")
		} else if a.Ripple {
			for _, span := range removedSpans {
				for _, c := range t.Clips {
					if c.StartUs >= span[0] {
						c.StartUs -= span[1]
					}
				}
			}
		}
	}
	if len(res.ClipIDs) == 0 {
		return nil, errors.New("没有可删除的片段")
	}
	return res, nil
}

func opDuplicateClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string `json:"clipId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t, _, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	n := cloneClip(c)
	n.StartUs = c.EndUs()
	t = placeOnTrack(p, t, n, true)
	return &OpResult{ClipIDs: []string{n.ID}, TrackID: t.ID, AtUs: n.StartUs}, nil
}

func opFreezeFrame(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID     string `json:"clipId"`
		AtUs       int64  `json:"atUs"`
		DurationUs int64  `json:"durationUs"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t, idx, c := p.FindClip(a.ClipID)
	if c == nil || c.MediaID == "" {
		return nil, errors.New("只能对视频片段定格")
	}
	if a.DurationUs <= 0 {
		a.DurationUs = 3 * Second
	}
	if a.AtUs <= c.StartUs || a.AtUs >= c.EndUs() {
		a.AtUs = c.StartUs + c.DurationUs/2
	}
	right := splitAt(t, idx, c, a.AtUs)
	sp := c.Speed
	if sp <= 0 {
		sp = 1
	}
	fr := cloneClip(c)
	fr.Kind = "freeze"
	fr.Name = "定格"
	fr.InUs = right.InUs
	fr.StartUs = a.AtUs
	fr.DurationUs = a.DurationUs
	fr.Speed = 0
	fr.Volume = 0
	fr.Transition = nil // 定格紧接着前一段，不重复入场转场
	fr.FadeInUs, fr.FadeOutUs = 0, 0
	t.Clips = append(t.Clips[:idx+1], append([]*Clip{fr}, t.Clips[idx+1:]...)...)
	if t.Main {
		var at int64
		for _, x := range t.Clips {
			x.StartUs = at
			at += x.DurationUs
		}
	} else {
		for _, x := range t.Clips[idx+2:] {
			x.StartUs += a.DurationUs
		}
	}
	return &OpResult{ClipIDs: []string{fr.ID}, TrackID: t.ID, AtUs: fr.StartUs}, nil
}

// opSetClip 局部更新片段属性（变速、音量、淡入淡出、变换、调色、特效、转场、文字、样式…）。
func opSetClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string          `json:"clipId"`
		Patch  json.RawMessage `json:"patch"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t, _, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(a.Patch, &probe); err != nil {
		return nil, fmt.Errorf("patch 格式错误: %w", err)
	}
	for _, forbidden := range []string{"id", "mediaId", "startUs", "inUs", "durationUs"} {
		delete(probe, forbidden)
	}
	oldSpan := sourceSpan(c)
	oldSpeed := c.Speed
	cleaned, _ := json.Marshal(probe)
	if err := json.Unmarshal(cleaned, c); err != nil {
		return nil, fmt.Errorf("patch 字段错误: %w", err)
	}
	if c.Speed != oldSpeed {
		if c.Speed < 0.1 {
			c.Speed = 0.1
		}
		if c.Speed > 100 {
			c.Speed = 100
		}
		c.DurationUs = int64(float64(oldSpan) / c.Speed)
		if t.Main {
			packMain(t, "")
		}
	}
	if c.Volume < 0 {
		c.Volume = 0
	}
	if c.Transition != nil && c.Transition.DurationUs <= 0 {
		c.Transition.DurationUs = Second / 2
	}
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
}

func opSetProject(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Name  *string `json:"name"`
		Ratio *string `json:"ratio"`
		FPS   *int    `json:"fps"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.Name != nil && strings.TrimSpace(*a.Name) != "" {
		p.Name = strings.TrimSpace(*a.Name)
	}
	if a.Ratio != nil {
		p.Ratio, p.Width, p.Height = dimsForRatio(*a.Ratio)
	}
	if a.FPS != nil && (*a.FPS == 24 || *a.FPS == 25 || *a.FPS == 30 || *a.FPS == 50 || *a.FPS == 60) {
		p.FPS = *a.FPS
	}
	return &OpResult{}, nil
}

func opAddMarker(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[Marker](raw)
	if err != nil {
		return nil, err
	}
	a.ID = newID("m")
	if a.Color == "" {
		a.Color = "#FF5FA2"
	}
	p.Markers = append(p.Markers, &a)
	return &OpResult{AtUs: a.AtUs, Info: a.ID}, nil
}

func opDeleteMarkers(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		MarkerIDs []string `json:"markerIds"`
	}](raw)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range a.MarkerIDs {
		want[id] = true
	}
	kept := p.Markers[:0]
	for _, m := range p.Markers {
		if !want[m.ID] {
			kept = append(kept, m)
		}
	}
	p.Markers = kept
	return &OpResult{}, nil
}
