package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Op 是对时间线的一次原子编辑。界面、MCP、Agent 剪辑计划全部走同一套 Op，
// 所以任何编程工具通过 MCP 做的修改，与人在界面上的操作完全等价，可撤销、可回放。
type Op struct {
	Type string          `json:"type"`
	Args json.RawMessage `json:"args,omitempty"`
	// hand：用户自己在界面上做的
	hand bool
}

// OpResult 返回受影响的对象，以及界面上光标动画应该落在哪里。
type OpResult struct {
	ClipIDs []string `json:"clipIds,omitempty"`
	TrackID string   `json:"trackId,omitempty"`
	AtUs    int64    `json:"atUs"`
	Info    string   `json:"info,omitempty"`
	// Kept：有几处字幕的左右位置没有照改，见 caption_center.go
	Kept int `json:"keptCentered,omitempty"`
	// Faded：有几处字幕的左右滑动换成了淡入淡出
	Faded int `json:"fadedInstead,omitempty"`
}

var ErrUnknownOp = errors.New("未知操作")

// OpTypes 列出所有可用操作（供 MCP 和文档使用）。
var OpTypes = []string{
	"add_track", "set_track", "move_track", "delete_track", "add_clip", "add_text", "add_solid", "set_captions", "shift_captions",
	"move_clip", "move_clips", "split_voice", "trim_clip", "detach_audio", "fix_echoes", "split_clip", "delete_clips", "duplicate_clip", "freeze_frame",
	"set_clip", "set_project", "add_marker", "delete_markers", "add_keyframe", "delete_keyframes", "replace_clip",
	"mix_audio", "close_gaps", "retime_main", "complete_subtitles", "note_media", "set_bilingual_captions", "add_overlay", "place_music",
	"place_sfx", "paste_clips", "add_effect", "attach_effect", "detach_effect", "create_compound", "dissolve_compound", "create_folder", "rename_folder", "delete_folder", "move_media", "delete_media",
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		// 时间字段（…Us）传了小数（如播放中的播放头）：四舍五入后再试一次
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			if fixed, ok := roundUsFields(raw); ok {
				var v2 T
				if json.Unmarshal(fixed, &v2) == nil {
					return v2, nil
				}
			}
		}
		return v, fmt.Errorf("参数格式错误: %w", err)
	}
	return v, nil
}

// roundUsFields 把 JSON 里键名以 Us 结尾的小数取整（数组元素沿用所在键名）。
func roundUsFields(raw json.RawMessage) (json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var x any
	if dec.Decode(&x) != nil {
		return nil, false
	}
	changed := false
	var walk func(v any, key string) any
	walk = func(v any, key string) any {
		switch t := v.(type) {
		case json.Number:
			if strings.HasSuffix(key, "Us") {
				if f, err := t.Float64(); err == nil && f != math.Trunc(f) {
					changed = true
					return json.Number(strconv.FormatInt(int64(math.Round(f)), 10))
				}
			}
		case []any:
			for i := range t {
				t[i] = walk(t[i], key)
			}
		case map[string]any:
			for k := range t {
				t[k] = walk(t[k], k)
			}
		}
		return v
	}
	x = walk(x, "")
	if !changed {
		return nil, false
	}
	b, err := json.Marshal(x)
	return b, err == nil
}

// Apply 在工程上执行一个操作。调用方负责快照（撤销）与持久化。
func Apply(p *Project, op Op) (*OpResult, error) {
	if hugeTimes(op.Args) {
		return nil, errTooLong
	}
	before := timelineEnd(p)
	res, err := centred(p, op, func() (*OpResult, error) { return applyPlaced(p, op) })
	// 每个参数都不大，叠起来也可能过长；旧草稿本来就过长的，允许往短里改
	if after := timelineEnd(p); err == nil && after > float64(maxTimeUs) && after > before {
		return nil, errTooLong
	}
	return res, err
}

func apply(p *Project, op Op) (*OpResult, error) {
	if id := scopeOf(op.Args); id != "" {
		return applyInside(p, id, op)
	}
	switch op.Type {
	case "create_compound":
		return opCreateCompound(p, op.Args)
	case "dissolve_compound":
		return opDissolveCompound(p, op.Args)
	case "add_track":
		return opAddTrack(p, op.Args)
	case "delete_track":
		return opDeleteTrack(p, op.Args)
	case "complete_subtitles":
		return opCompleteSubtitles(p, op.Args)
	case "retime_main":
		return opRetimeMain(p, op.Args)
	case "set_track":
		return opSetTrack(p, op.Args)
	case "move_track":
		return opMoveTrack(p, op.Args)
	case "place_sfx":
		return opPlaceSFX(p, op.Args)
	case "add_clip":
		return opAddClip(p, op.Args)
	case "add_text":
		return opAddText(p, op.Args)
	case "add_solid":
		return opAddSolid(p, op.Args)
	case "add_effect":
		return opAddEffect(p, op.Args)
	case "attach_effect":
		return opAttachEffect(p, op.Args)
	case "detach_effect":
		return opDetachEffect(p, op.Args)
	case "set_captions":
		return opSetCaptions(p, op.Args)
	case "shift_captions":
		return opShiftCaptions(p, op.Args)
	case "split_voice":
		return splitVoice(p, op.Args)
	case "move_clips":
		return moveClips(p, op.Args)
	case "move_clip":
		return opMoveClip(p, op.Args)
	case "trim_clip":
		return opTrimClip(p, op.Args)
	case "detach_audio":
		return opDetachAudio(p, op.Args)
	case "fix_echoes":
		return opFixEchoes(p, op.Args)
	case "split_clip":
		return opSplitClip(p, op.Args)
	case "delete_clips":
		return opDeleteClips(p, op.Args)
	case "duplicate_clip":
		return opDuplicateClip(p, op.Args)
	case "paste_clips":
		return opPasteClips(p, op.Args)
	case "create_folder":
		return opCreateFolder(p, op.Args)
	case "rename_folder":
		return opRenameFolder(p, op.Args)
	case "delete_folder":
		return opDeleteFolder(p, op.Args)
	case "move_media":
		return opMoveMedia(p, op.Args)
	case "delete_media":
		return opDeleteMedia(p, op.Args)
	case "freeze_frame":
		return opFreezeFrame(p, op.Args)
	case "set_clip":
		return opSetClip(p, op.Args)
	case "set_project":
		return opSetProject(p, op.Args)
	case "add_marker":
		return opAddMarker(p, op.Args)
	case "add_keyframe":
		return opAddKeyframe(p, op.Args)
	case "delete_keyframes":
		return opDeleteKeyframes(p, op.Args)
	case "delete_markers":
		return opDeleteMarkers(p, op.Args)
	case "replace_clip":
		return opReplaceClip(p, op.Args)
	case "mix_audio":
		return opMixAudio(p, op.Args)
	case "close_gaps":
		return opCloseGaps(p, op.Args)
	case "note_media":
		return opNoteMedia(p, op.Args)
	case "set_bilingual_captions":
		return opSetBilingualCaptions(p, op.Args)
	case "add_overlay":
		return opAddOverlay(p, op.Args)
	case "place_music":
		return opPlaceMusic(p, op.Args)
	case opAddMedia:
		return applyAddMedia(p, op.Args)
	case opFilm:
		return applyFilm(p, op.Args)
	case opExport:
		return &OpResult{AtUs: p.DurationUs(), Info: "剪辑执行完后导出"}, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrUnknownOp, op.Type)
}

// ---------- 轨道 ----------

func opAddTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		AudioRole string    `json:"audioRole"`
		Kind      TrackKind `json:"kind"`
		Name      string    `json:"name"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if !validAudioRole(a.Kind, a.AudioRole) {
		return nil, errors.New("音频轨角色无效")
	}
	t := addTrack(p, a.Kind, a.Name)
	t.AudioRole = a.AudioRole
	return &OpResult{TrackID: t.ID}, nil
}

func addTrack(p *Project, kind TrackKind, name string) *Track {
	switch kind {
	case TrackAudio, TrackText, TrackSticker, TrackEffect:
	default:
		kind = TrackVideo
	}
	if name == "" {
		name = map[TrackKind]string{TrackVideo: "画中画", TrackAudio: "音频", TrackText: "文本", TrackSticker: "贴纸", TrackEffect: "特效"}[kind]
	}
	t := &Track{ID: newID("t"), Kind: kind, Name: name, Clips: []*Clip{}}
	// 音频轨放在最下方；视频、特效轨插在主轨上方；文本、贴纸轨插在所有视频轨上方，不会被画面盖住。
	// 只决定新轨的位置，已有轨道的先后不动。
	if kind == TrackAudio {
		p.Tracks = append(p.Tracks, t)
		return t
	}
	idx := max(0, slices.IndexFunc(p.Tracks, func(tr *Track) bool { return tr.Main || textLike(kind) && tr.Kind == TrackVideo }))
	p.Tracks = append(p.Tracks[:idx], append([]*Track{t}, p.Tracks[idx:]...)...)
	return t
}

func opDeleteTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct{ TrackID string }](raw)
	if err != nil {
		return nil, err
	}
	for i, t := range p.Tracks {
		if t.ID != a.TrackID || a.TrackID == "" {
			continue
		}
		if t.Main || t.Locked {
			return nil, errors.New("主轨或锁定轨道无法删除")
		}
		removed := map[string]bool{}
		for _, c := range t.Clips {
			removed[c.ID] = true
		}
		for _, other := range p.Tracks {
			if other == t {
				continue
			}
			for _, c := range other.Clips {
				if removed[c.LinkedTo] && other.Locked {
					return nil, errors.New("关联片段已锁定，请先解锁")
				}
			}
		}
		p.Tracks = append(p.Tracks[:i], p.Tracks[i+1:]...)
		for _, other := range p.Tracks {
			for _, c := range other.Clips {
				if removed[c.LinkedTo] {
					c.LinkedTo = ""
				}
			}
		}
		return &OpResult{TrackID: t.ID}, nil
	}
	return nil, errors.New("轨道不存在")
}

func opSetTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		TrackID   string   `json:"trackId"`
		Name      *string  `json:"name"`
		Muted     *bool    `json:"muted"`
		AudioRole *string  `json:"audioRole"`
		Locked    *bool    `json:"locked"`
		Hidden    *bool    `json:"hidden"`
		Linkage   *bool    `json:"linkage"`
		Free      *bool    `json:"free"` // 主轨：关掉磁吸
		Solo      *bool    `json:"solo"`
		VolumeDB  *float64 `json:"volumeDb"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.VolumeDB != nil && !(*a.VolumeDB >= trackMinDB && *a.VolumeDB <= trackMaxDB) {
		return nil, errors.New("整轨音量须在 −60 到 12 dB 之间")
	}
	t := p.FindTrack(a.TrackID)
	if t == nil {
		return nil, errors.New("轨道不存在")
	}
	if a.AudioRole != nil {
		if t.Locked || !validAudioRole(t.Kind, *a.AudioRole) {
			return nil, errors.New("轨道已锁定或音频角色无效")
		}
		t.AudioRole = *a.AudioRole
	}
	if a.Name != nil {
		t.Name = *a.Name
	}
	if a.Muted != nil {
		t.Muted = *a.Muted
	}
	if (a.Solo != nil || a.VolumeDB != nil) && t.Kind != TrackAudio && t.Kind != TrackVideo {
		return nil, errors.New("这条轨道没有声音")
	}
	if a.Solo != nil {
		t.Solo = *a.Solo
	}
	if a.VolumeDB != nil {
		t.VolumeDB = *a.VolumeDB
	}
	if a.Locked != nil {
		t.Locked = *a.Locked
	}
	if a.Hidden != nil {
		t.Hidden = *a.Hidden
	}
	if a.Linkage != nil {
		if !t.Main || t.Locked || a.Free != nil {
			return nil, errors.New("请先选择未锁定的主轨再切换联动")
		}
		if *a.Linkage && !t.AutoJoin && len(t.Clips) > 0 {
			var ids []string
			for _, c := range t.Clips {
				ids = append(ids, c.ID)
			}
			if _, err := opRetimeMain(p, mustOp("retime_main", mainTiming{ClipIDs: ids, Close: true, FromZero: true}).Args); err != nil {
				return nil, err
			}
		}
		t.AutoJoin = *a.Linkage
		t.Free, t.FreeOnly = !*a.Linkage, !*a.Linkage
	}
	if a.Free != nil && *a.Free && t.Main && t.AutoJoin {
		t.AutoJoin = false
		t.FreeOnly = true
	}
	if a.Free != nil && t.Main && t.FreeOnly && !*a.Free {
		return nil, errors.New("当前主轨联动已关闭，请直接指定片段位置")
	}
	if a.Free != nil && t.Main && t.Free != *a.Free {
		t.Free = *a.Free
		if !t.Free {
			packMain(t, "") // 重新打开磁吸：合拢空隙
		}
	}
	return &OpResult{TrackID: t.ID}, nil
}

// opMoveTrack 换轨道的上下位置。画面类轨道（画中画、贴纸、特效、文字）越靠上越盖在前面，主轨固定在它们最下面；
// 声音轨只在声音轨之间换。只动这一条轨道，其他轨道的先后、所有片段的内容和时间都不变。
func opMoveTrack(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		TrackID   string `json:"trackId"`
		Direction string `json:"direction"` // up | down：和相邻的一条互换
		Above     string `json:"aboveTrackId"`
		Below     string `json:"belowTrackId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	given := 0
	for _, s := range []string{a.Direction, a.Above, a.Below} {
		if s != "" {
			given++
		}
	}
	if given != 1 {
		return nil, errors.New("请在 direction、aboveTrackId、belowTrackId 里给一个")
	}
	t := p.FindTrack(a.TrackID)
	if t == nil {
		return nil, errors.New("轨道不存在")
	}
	if t.Main {
		return nil, errors.New("主轨固定在画面轨道的最下面")
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定，请先解锁")
	}
	peer := func(o *Track) bool { return !o.Main && (o.Kind == TrackAudio) == (t.Kind == TrackAudio) }
	target, after := a.Above, false
	switch a.Direction {
	case "":
		if a.Below != "" {
			target, after = a.Below, true
		}
	case "up", "down":
		at, step := slices.Index(p.Tracks, t), -1
		if a.Direction == "down" {
			step, after = 1, true
		}
		for i := at + step; i >= 0 && i < len(p.Tracks) && target == ""; i += step {
			if peer(p.Tracks[i]) {
				target = p.Tracks[i].ID
			}
		}
		if target == "" {
			return nil, errors.New("轨道已经在最" + map[string]string{"up": "上", "down": "下"}[a.Direction] + "面")
		}
	default:
		return nil, errors.New("direction 只能是 up 或 down")
	}
	o := p.FindTrack(target)
	switch {
	case o == nil:
		return nil, errors.New("目标轨道不存在")
	case o == t:
		return nil, errors.New("不能以自己为准")
	case o.Main && after && t.Kind != TrackAudio:
		return nil, errors.New("主轨固定在画面轨道的最下面")
	case !peer(o) && !(o.Main && t.Kind != TrackAudio):
		return nil, errors.New("声音轨只能在声音轨之间换位，画面轨只能在画面轨之间换位")
	}
	rest := slices.DeleteFunc(slices.Clone(p.Tracks), func(x *Track) bool { return x == t })
	at := slices.Index(rest, o)
	if after {
		at++
	}
	p.Tracks = slices.Insert(rest, at, t)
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
	if t.magnetic() {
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
			if other.Kind == t.Kind && other.AudioRole == t.AudioRole && other.SoundKind == t.SoundKind && (t.SoundKind == "" || other.Muted == t.Muted) && !other.Main && !other.Locked && !overlaps(other, c.StartUs, c.DurationUs, c.ID) {
				other.Clips = append(other.Clips, c)
				sortClips(other)
				return other
			}
		}
		nt := addTrack(p, t.Kind, "")
		nt.AudioRole = t.AudioRole
		keepSoundTrack(nt, t)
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
	if t.Free || t.FreeOnly { // 磁吸关掉时只排序，不合拢
		sortClips(t)
		return
	}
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
	case "sticker":
		want = TrackSticker
	case "effect":
		want = TrackEffect
	}
	if want == TrackVideo {
		if m := p.MainTrack(); m != nil {
			return m
		}
	}
	for _, t := range p.Tracks {
		if t.Kind == want && t.AudioRole == "" && !t.Locked {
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
			dur = defaultImageDur.Load()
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
		Sticker    bool       `json:"sticker"` // 贴纸：默认放到贴纸轨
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
		if a.Sticker {
			t = defaultTrackFor(p, "sticker")
		} else {
			t = defaultTrackFor(p, "text")
		}
	}
	if a.Sticker {
		c.Name = "贴纸"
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
		Y       *float64     `json:"y"`     // 垂直位置，-1（底）到 1（顶）
		Exact   bool         `json:"exact"` // 时间照给的写，不对齐开口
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
		// 新草稿自带一条空的文字轨，直接用它，不再多出一条
		for _, tr := range p.Tracks {
			if tr.Kind == TrackText && tr.Name == "文本" && len(tr.Clips) == 0 && !tr.Locked && !tr.Hidden {
				t, tr.Name = tr, "字幕"
				break
			}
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
	led := 0
	if !a.Exact {
		a.Cues = slices.Clone(a.Cues)
		sort.SliceStable(a.Cues, func(i, j int) bool { return a.Cues[i].StartUs < a.Cues[j].StartUs })
		led = leadCues(p, t.Clips, len(a.Cues), func(i int) (int64, int64) { return a.Cues[i].StartUs, a.Cues[i].DurationUs },
			func(i int, s, d int64) { a.Cues[i].StartUs, a.Cues[i].DurationUs = s, d })
	}
	for _, cue := range a.Cues {
		if strings.TrimSpace(cue.Text) == "" || cue.DurationUs <= 0 {
			continue
		}
		st := *style
		c := &Clip{ID: newID("c"), Kind: "caption", Text: cue.Text, StartUs: cue.StartUs, DurationUs: cue.DurationUs, Speed: 1, Volume: 1, Transform: defaultTransform(), Style: &st, LinkedTo: cue.LinkedTo}
		c.Transform.Y = -0.62
		if a.Y != nil {
			c.Transform.Y = min(1, max(-1, *a.Y))
		}
		t.Clips = append(t.Clips, c)
		ids = append(ids, c.ID)
	}
	sortClips(t)
	var at int64
	if len(a.Cues) > 0 {
		at = a.Cues[0].StartUs
	}
	info := fmt.Sprintf("%d 条字幕", len(ids))
	if led > 0 {
		info += fmt.Sprintf("，其中 %d 条按人声提前到开口处", led)
	}
	return &OpResult{ClipIDs: ids, TrackID: t.ID, AtUs: at, Info: info}, nil
}

// ---------- 编辑 ----------

func opMoveClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID string `json:"clipId"`
		// ClipIDs：和 newTrack 一起用，几段一起移到新轨道，时间不变
		ClipIDs []string `json:"clipIds"`
		StartUs int64    `json:"startUs"`
		TrackID string   `json:"trackId"`
		// NewTrack：放到一条新建的同类轨道上（视频即画中画轨，建在主轨上方）
		NewTrack bool `json:"newTrack"`
		// RemoveEmptyTrack：原来的轨道因此空了就一起删掉（主轨除外）。界面上拖动时用；
		// 默认不删，免得同一批操作里后面还要用到那条轨道
		RemoveEmptyTrack bool `json:"removeEmptyTrack"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if len(a.ClipIDs) > 0 {
		if !a.NewTrack {
			return nil, errors.New("几段一起移动时只能移到新轨道")
		}
		return moveToNewTracks(p, a.ClipIDs, a.RemoveEmptyTrack)
	}
	src, idx, c := p.FindClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if src.Locked {
		return nil, errors.New("轨道已锁定")
	}
	dst := src
	if a.NewTrack {
		dst = addTrack(p, src.Kind, "")
		dst.AudioRole = src.AudioRole
		keepSoundTrack(dst, src)
	} else if a.TrackID != "" && a.TrackID != src.ID {
		dst = p.FindTrack(a.TrackID)
		if dst == nil {
			return nil, errors.New("目标轨道不存在")
		}
		if dst.AudioRole != src.AudioRole {
			return nil, errors.New("不能跨音频角色移动")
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
	if a.RemoveEmptyTrack && !src.Main && len(src.Clips) == 0 {
		p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == src })
	}
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: dst.ID, AtUs: c.StartUs}, nil
}

// moveToNewTracks 把几段移到新轨道：同一条轨道来的放在同一条新轨道，各段在时间线上的位置不变。
func moveToNewTracks(p *Project, ids []string, removeEmpty bool) (*OpResult, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	res := &OpResult{}
	for _, src := range slices.Clone(p.Tracks) {
		var take, stay []*Clip
		for _, c := range src.Clips {
			if want[c.ID] {
				take = append(take, c)
			} else {
				stay = append(stay, c)
			}
		}
		if len(take) == 0 {
			continue
		}
		if src.Locked {
			return nil, errors.New("轨道已锁定")
		}
		dst := addTrack(p, src.Kind, "")
		dst.AudioRole = src.AudioRole
		keepSoundTrack(dst, src)
		dst.Clips = take
		sortClips(dst)
		src.Clips = append([]*Clip{}, stay...)
		if src.Main {
			packMain(src, "")
		} else if removeEmpty && len(stay) == 0 {
			p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == src })
		}
		for _, c := range dst.Clips {
			res.ClipIDs = append(res.ClipIDs, c.ID)
		}
		if res.TrackID == "" {
			res.TrackID, res.AtUs = dst.ID, dst.Clips[0].StartUs
		}
	}
	if len(res.ClipIDs) == 0 {
		return nil, errors.New("片段不存在")
	}
	return res, nil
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
		info := ""
		if ft, host, f := p.findFX(a.ClipID, true); f != nil && !ft.Locked {
			t, err = ft, trimAttached(host, f, a.Side, a.ToUs)
		} else if tt, host := p.findTransition(a.ClipID); host != nil && !tt.Locked {
			t = tt
			info, err = trimTransition(tt, host, a.Side, a.ToUs)
		} else if f != nil || host != nil {
			err = errors.New("轨道已锁定")
		} else {
			err = errors.New("片段不存在")
		}
		if err != nil {
			return nil, err
		}
		return &OpResult{ClipIDs: []string{a.ClipID}, TrackID: t.ID, AtUs: a.ToUs, Info: info}, nil
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	if t.Kind == TrackEffect { // 特效条不压到前后的特效上
		for _, x := range t.Clips {
			if a.Side == "right" && x != c && x.StartUs >= c.EndUs() {
				a.ToUs = min(a.ToUs, x.StartUs)
			} else if a.Side == "left" && x != c && x.EndUs() <= c.StartUs {
				a.ToUs = max(a.ToUs, x.EndUs())
			}
		}
	}
	m := p.FindMedia(c.MediaID)
	minDur := Second / 30
	bounded := m != nil && m.Kind != "image" && c.MediaID != ""
	var length int64
	if bounded {
		length = m.DurationUs
	} else if c.Kind == "compound" && c.Compound != nil {
		bounded, length = true, c.Compound.endUs()
	}
	span := float64(sourceSpan(c))
	in := float64(c.InUs)
	// 新范围 [l0,l1]（原片段内时间）对应的素材区间不能超出素材本身
	okRange := func(l0, l1 int64) bool {
		if !bounded {
			return true
		}
		o0, o1 := srcOffset(c, float64(l0)), srcOffset(c, float64(l1))
		lo, hi := in+o0, in+o1
		if c.Reversed {
			lo, hi = in+span-o1, in+span-o0
		}
		return lo >= -0.5 && hi <= float64(length)+0.5
	}
	switch a.Side {
	case "left":
		delta := a.ToUs - c.StartUs // 正数 = 向右收
		if c.DurationUs-delta < minDur {
			delta = c.DurationUs - minDur
		}
		if c.StartUs+delta < 0 {
			delta = -c.StartUs
		}
		delta = clampToward(0, delta, func(d int64) bool { return okRange(d, c.DurationUs) })
		dur := c.DurationUs
		retime(c, delta, dur)
		c.StartUs += delta
	case "right":
		nd := a.ToUs - c.StartUs
		if nd < minDur {
			nd = minDur
		}
		nd = clampToward(c.DurationUs, nd, func(d int64) bool { return okRange(0, d) })
		retime(c, 0, nd)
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
	renewFX(&n)
	renewCompound(&n)
	return &n
}

// clampToward 从 safe（满足 ok）向 target 移动，返回最接近 target 且满足 ok 的值。
func clampToward(safe, target int64, ok func(int64) bool) int64 {
	if ok(target) {
		return target
	}
	lo, hi := safe, target // ok(lo) 成立，ok(hi) 不成立
	for i := 0; i < 48 && lo != hi; i++ {
		mid := lo + (hi-lo)/2
		if mid == lo {
			break
		}
		if ok(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

func splitAt(t *Track, idx int, c *Clip, at int64) *Clip {
	left := at - c.StartUs
	dur := c.DurationUs
	right := cloneClip(c)
	right.StartUs = at
	retime(right, left, dur)
	right.Transition = nil
	right.FadeInUs = 0
	retime(c, 0, left)
	c.FadeOutUs = 0
	// 动画：入场留在左半，出场留在右半；组合动画两半各自保留
	if c.Anim != nil && c.Anim.Combo == "" {
		c.Anim.Out, c.Anim.OutUs = "", 0
		right.Anim.In, right.Anim.InUs = "", 0
		normalizeClipLook(c)
		normalizeClipLook(right)
	}
	dropHiddenFX(c)
	dropHiddenFX(right)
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
	if len(res.ClipIDs) == 0 && a.ClipID != "" { // 附在片段上的特效
		if t, host, f := p.findFX(a.ClipID, true); f != nil && !t.Locked {
			s, e := fxSpan(host, f)
			if at := a.AtUs - host.StartUs; at > s && at < e {
				right := cloneClip(f)
				right.Keyframes = shiftKeys(right.Keyframes, at-s, e-at)
				right.StartUs, right.DurationUs = at, e-at
				f.Keyframes = shiftKeys(f.Keyframes, 0, at-s)
				f.StartUs, f.DurationUs = s, at-s
				host.FX = slices.Insert(host.FX, slices.Index(host.FX, f)+1, right)
				res.ClipIDs, res.TrackID = []string{f.ID, right.ID}, t.ID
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
		if len(removedSpans) == 0 {
			continue
		}
		if t.magnetic() {
			packMain(t, "")
		} else if a.Ripple && !t.FreeOnly {
			for _, c := range t.Clips { // 一次删几段时都按原来的位置比较，后面的片段前移总长
				start := c.StartUs
				for _, span := range removedSpans {
					if start >= span[0] {
						c.StartUs -= span[1]
					}
				}
			}
		}
	}
	for _, id := range a.ClipIDs { // 转场、附在片段上的特效
		if t, host := p.findTransition(id); host != nil && !t.Locked {
			host.Transition = nil
			res.ClipIDs = append(res.ClipIDs, id)
			res.TrackID, res.AtUs = t.ID, host.StartUs
		} else if t, _, f := p.findFX(id, false); f != nil && !t.Locked {
			gone, _, err := takeFX(p, id, false)
			if err != nil {
				return nil, err
			}
			res.ClipIDs = append(res.ClipIDs, id)
			res.TrackID, res.AtUs = t.ID, gone.StartUs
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
		if t, c = loneFX(p, a.ClipID); c == nil {
			return nil, errors.New("片段不存在")
		}
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	n := cloneClip(c)
	n.Film = "" // 复制出来的算用户自己的
	n.StartUs = c.EndUs()
	t = placeOnTrack(p, t, n, true)
	return &OpResult{ClipIDs: []string{n.ID}, TrackID: t.ID, AtUs: n.StartUs}, nil
}

// opPasteClips 粘贴（Ctrl+C / Ctrl+V）：把这些片段复制一份，保持彼此的相对位置，最早的一段落在 atUs；
// 默认各回各的轨道（主轨磁吸时插入到 atUs 处），传 trackId 时都放到那条轨道。
func opPasteClips(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
		AtUs    int64    `json:"atUs"`
		TrackID string   `json:"trackId"`
	}](raw)
	if err != nil {
		return nil, err
	}
	type item struct {
		t *Track
		c *Clip
	}
	var items []item
	for _, id := range a.ClipIDs {
		if t, _, c := p.FindClip(id); c != nil {
			items = append(items, item{t, c})
		} else if t, c := loneFX(p, id); c != nil {
			items = append(items, item{t, c})
		}
	}
	if len(items) == 0 {
		return nil, errors.New("没有可粘贴的片段（原片段可能已删除）")
	}
	var dst *Track
	if a.TrackID != "" {
		if dst = p.FindTrack(a.TrackID); dst == nil {
			return nil, errors.New("目标轨道不存在")
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].c.StartUs < items[j].c.StartUs })
	base := items[0].c.StartUs
	at := max(0, a.AtUs)
	res := &OpResult{AtUs: at}
	for _, it := range items {
		t := it.t
		if dst != nil {
			t = dst
		}
		if t.Locked {
			return nil, errors.New("轨道已锁定")
		}
		if t.AudioRole != it.t.AudioRole {
			return nil, errors.New("不能跨音频角色粘贴")
		}
		n := cloneClip(it.c)
		n.Film = ""
		n.StartUs = at + (it.c.StartUs - base)
		n.LinkedTo = ""
		t = placeOnTrack(p, t, n, true)
		res.ClipIDs = append(res.ClipIDs, n.ID)
		if res.TrackID == "" {
			res.TrackID = t.ID
		}
	}
	return res, nil
}

// opReplaceClip 换素材：片段的位置、时长、变速、调色、动画等全部保留，只换画面来源和入点。
// 新素材不够长时从能放下的最晚入点开始；仍不够时缩短片段（主轨自动补位）。
func opReplaceClip(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID  string `json:"clipId"`
		MediaID string `json:"mediaId"`
		InUs    int64  `json:"inUs"`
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
	if c.MediaID == "" {
		return nil, errors.New("只能给视频 / 图片 / 音频片段换素材")
	}
	m := p.FindMedia(a.MediaID)
	if m == nil {
		return nil, errors.New("素材不存在")
	}
	wantAudio := c.Kind == "audio"
	if wantAudio != (m.Kind == "audio") && !(wantAudio && m.HasAudio) {
		return nil, errors.New("画面片段只能换成视频 / 图片，音频片段只能换成有声音的素材")
	}
	in := a.InUs
	if in < 0 {
		in = 0
	}
	if m.Kind == "image" {
		in = 0
		c.Kind = "image"
		c.Ramp, c.Reversed = nil, false
	} else {
		if !wantAudio {
			c.Kind = "video"
		}
		span := sourceSpan(c)
		if in+span > m.DurationUs {
			in = m.DurationUs - span
		}
		if in < 0 {
			in = 0
			sp := c.Speed
			if sp <= 0 {
				sp = 1
			}
			c.DurationUs = int64(float64(m.DurationUs) / sp)
			if c.DurationUs <= 0 {
				return nil, errors.New("素材时长为 0")
			}
		}
	}
	c.MediaID, c.Name, c.InUs = m.ID, m.Name, in
	if t.Main {
		packMain(t, "")
	}
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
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
	if c == nil || c.MediaID == "" && c.Compound == nil {
		return nil, errors.New("只能对视频片段定格")
	}
	if a.DurationUs <= 0 {
		a.DurationUs = 3 * Second
	}
	if a.AtUs <= c.StartUs || a.AtUs >= c.EndUs() {
		a.AtUs = c.StartUs + c.DurationUs/2
	}
	frameAt := int64(math.Round(srcAt(c, float64(a.AtUs-c.StartUs))))
	var fx []*Clip // 特效也停在这一刻的样子，作用于整段定格
	for _, f := range c.FX {
		if s, e := fxSpan(c, f); a.AtUs-c.StartUs >= s && a.AtUs-c.StartUs < e {
			n := cloneClip(fxAbs(c, f))
			if n.Mask != nil {
				m := maskAt(n, a.AtUs-n.StartUs)
				n.Mask = &m
			}
			n.StartUs, n.DurationUs, n.Keyframes = 0, 0, nil
			fx = append(fx, n)
		}
	}
	var mask *Mask
	if c.Mask != nil { // 定格画面没有关键帧，蒙版停在这一刻的样子
		m := maskAt(c, a.AtUs-c.StartUs)
		mask = &m
	}
	rest := splitAt(t, idx, c, a.AtUs)
	fr := cloneClip(c)
	fr.Kind = "freeze"
	fr.Name = "定格"
	fr.InUs = frameAt
	fr.Ramp = nil
	fr.Reversed = false
	fr.Keyframes = nil
	fr.Mask, fr.FX = mask, fx
	fr.StartUs = a.AtUs
	fr.DurationUs = a.DurationUs
	fr.Speed = 0
	fr.Volume = 0
	fr.Transition = nil // 定格紧接着前一段，不重复入场转场
	fr.FadeInUs, fr.FadeOutUs = 0, 0
	t.Clips = append(t.Clips[:idx+1], append([]*Clip{fr}, t.Clips[idx+1:]...)...)
	if t.magnetic() {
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
	// 第二个是定格后面的那一段，后续步骤要能引用它
	return &OpResult{ClipIDs: []string{fr.ID, rest.ID}, TrackID: t.ID, AtUs: fr.StartUs}, nil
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
	t, c := p.openClip(a.ClipID)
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
	for _, forbidden := range []string{"id", "mediaId", "startUs", "inUs", "durationUs", "compound"} {
		delete(probe, forbidden)
	}
	if c.Kind == "effect" { // 特效没有速度，时长用 trim_clip 改
		for _, k := range []string{"speed", "ramp", "reversed", "fx", "transitionIn"} {
			delete(probe, k)
		}
	}
	if _, ok := probe["fx"]; ok {
		c.FX = nil // 整体替换
	}
	was := *c
	if c.Compound != nil {
		delete(probe, "kind")
	}
	oldSpan := sourceSpan(c)
	oldSpeed := c.Speed
	oldDur := c.DurationUs
	_, hasRamp := probe["ramp"]
	_, hasSpeed := probe["speed"]
	// An explicit linkage opt-in applies to inspector edits as well.
	// retime_main suspends magnetic packing while constructing the layout,
	// then synchronizes all matching companions in a single pass.
	var linked []clipTime
	if (hasSpeed || hasRamp) && t.AutoJoin && t.magnetic() {
		linked = captureMain(t)
	}
	if hasRamp {
		c.Ramp = nil // 整体替换，不与旧曲线合并
	}
	if _, ok := probe["keyframes"]; ok {
		c.Keyframes = nil // 整体替换。留着旧的，新列表里没写的缓动会沿用原来同一位置的
	}
	for k, v := range probe {
		if strings.EqualFold(k, "mask") {
			delete(probe, k)
			if err := patchMask(c, v); err != nil {
				return nil, err
			}
		}
	}
	var oldGrade *Grade // 合并会直接改在原来那份上，先留一份
	if c.Grade != nil {
		g := *c.Grade
		oldGrade = &g
	}
	cleaned, _ := json.Marshal(probe)
	if err := json.Unmarshal(cleaned, c); err != nil {
		return nil, fmt.Errorf("patch 字段错误: %w", err)
	}
	for k, v := range probe {
		if strings.EqualFold(k, "grade") && c.Kind != "effect" {
			markLook(c.Grade, oldGrade, v)
		}
	}
	if hasSpeed && !hasRamp {
		c.Ramp = nil // 改常规变速即取消曲线
	}
	retimed := false
	if c.Ramp != nil {
		if c.Kind != "video" && c.Kind != "audio" && c.Kind != "compound" {
			c.Ramp = nil
		} else if pts := normRampPoints(c.Ramp); pts == nil {
			c.Ramp = nil
			c.Speed = 1
			retimed = true
		} else {
			c.Ramp = &SpeedRamp{Preset: c.Ramp.Preset, Points: pts}
			c.Speed = rampArea(pts)
			retimed = true
		}
	}
	if c.Speed != oldSpeed || retimed {
		if c.Speed < 0.1 {
			c.Speed = 0.1
		}
		if c.Speed > 100 {
			c.Speed = 100
		}
		c.DurationUs = int64(math.Round(float64(oldSpan) / c.Speed))
		if c.DurationUs < 1 {
			c.DurationUs = 1
		}
		// 关键帧跟随画面内容一起伸缩
		if oldDur > 0 && c.DurationUs != oldDur {
			k := float64(c.DurationUs) / float64(oldDur)
			for i := range c.Keyframes {
				c.Keyframes[i].AtUs = int64(math.Round(float64(c.Keyframes[i].AtUs) * k))
			}
			scaleFX(c, k)
		}
		if t.Main {
			packMain(t, "")
		}
	}
	if _, ok := probe["keyframes"]; ok {
		c.Keyframes = cleanKeys(c.Keyframes)
	}
	if c.Volume < 0 {
		c.Volume = 0
	}
	if c.Transition != nil && c.Transition.DurationUs <= 0 {
		c.Transition.DurationUs = defaultTransitionDur.Load()
	}
	normalizeClipLook(c)
	if _, ok := probe["fx"]; ok {
		if err := normalizeAttached(t, c); err != nil {
			return nil, err
		}
	}
	if c.Kind == "effect" {
		if err := normalizeFX(c); err != nil {
			return nil, err
		}
	}
	info := ""
	if len(linked) > 0 {
		if _, _, err := syncMainTiming(p, linked); err != nil {
			return nil, err
		}
		for _, row := range linked {
			if row.after.Transition != nil {
				limitTransition(t, row.after)
			}
		}
	}
	if c.Reversed != was.Reversed {
		info = turnDetached(p, &was, c)
	}
	if _, ok := probe["transitionIn"]; ok {
		if why := limitTransition(t, c); why != "" {
			info = strings.TrimPrefix(info+"；"+why, "；")
		}
	}
	at := c.StartUs
	if _, now := p.locate(c.ID); now != nil {
		at = now.StartUs // 附着的特效记的是相对片段的时间
	}
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: at, Info: info}, nil
}

func opSetProject(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		Name      *string `json:"name"`
		Ratio     *string `json:"ratio"`
		FPS       *int    `json:"fps"`
		ShortSide *int    `json:"shortSide"`
		Script    *string `json:"script"`
		Template  *string `json:"template"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.Name != nil && strings.TrimSpace(*a.Name) != "" {
		p.Name = strings.TrimSpace(*a.Name)
	}
	if a.Ratio != nil || a.ShortSide != nil {
		ratio, short := p.Ratio, min(p.Width, p.Height)
		if a.Ratio != nil {
			ratio = *a.Ratio
		}
		if a.ShortSide != nil {
			short = *a.ShortSide
		}
		if ratio == RatioOriginal {
			p.Ratio = RatioOriginal
			sh := 0
			if a.ShortSide != nil {
				sh = *a.ShortSide
			}
			if w, h, ok := canvasFromMedia(firstVisualMedia(p), sh); ok {
				p.Width, p.Height, p.AutoCanvas = w, h, false
			} else {
				p.AutoCanvas = true
			}
		} else {
			p.Ratio, p.Width, p.Height = dimsForRatioShort(ratio, short)
			p.AutoCanvas = false
		}
	}
	if a.FPS != nil && validFPS(*a.FPS) {
		p.FPS = *a.FPS
	}
	if a.Script != nil {
		p.Script = strings.TrimSpace(*a.Script)
	}
	if a.Template != nil {
		if _, ok := Templates[*a.Template]; ok || *a.Template == "" {
			p.Template = *a.Template
		}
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

// cleanKeys 校验关键帧：只保留支持的属性，规整缓动与取值，按属性、时间排序，同一时刻只留一个。
func cleanKeys(keys []Keyframe) []Keyframe {
	var out []Keyframe
	seen := map[string]int{}
	for _, k := range keys {
		if !isKeyframeProp(k.Property) || math.IsNaN(k.Value) || math.IsInf(k.Value, 0) {
			continue
		}
		k.Ease = normEase(k.Ease)
		if k.Ease == "linear" {
			k.Ease = ""
		}
		k.Value = clampProp(k.Property, k.Value)
		key := fmt.Sprintf("%s@%d", k.Property, k.AtUs)
		if i, ok := seen[key]; ok {
			out[i] = k
			continue
		}
		seen[key] = len(out)
		out = append(out, k)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Property != out[j].Property {
			return out[i].Property < out[j].Property
		}
		return out[i].AtUs < out[j].AtUs
	})
	if len(out) > 600 {
		out = out[:600]
	}
	return out
}

func opAddKeyframe(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID   string   `json:"clipId"`
		Property string   `json:"property"`
		AtUs     int64    `json:"atUs"` // 相对片段起点
		Value    *float64 `json:"value"`
		Ease     string   `json:"ease"`
	}](raw)
	if err != nil {
		return nil, err
	}
	t, c := p.openClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	_, span := p.locate(a.ClipID) // 附着的特效没写时长时是整段
	if !isKeyframeProp(a.Property) {
		return nil, fmt.Errorf("不支持的关键帧属性：%s（可用 %s）", a.Property, strings.Join(append(append([]string{}, KeyframeProps...), MaskProps...), " / "))
	}
	if err := maskKeyable(c, a.Property); err != nil {
		return nil, err
	}
	if a.Property == "volume" && (c.Kind == "image" || c.Kind == "solid" || c.Kind == "text" || c.Kind == "caption" || c.Kind == "freeze") {
		return nil, errors.New("这个片段没有声音")
	}
	if a.AtUs < 0 || a.AtUs > span.DurationUs {
		return nil, errors.New("关键帧时间要在片段范围内（相对片段起点，微秒）")
	}
	v := AnimValue(c, a.Property, a.AtUs) // 不给值 = 记录当前值
	if a.Value != nil {
		v = *a.Value
	}
	c.Keyframes = cleanKeys(append(c.Keyframes, Keyframe{AtUs: a.AtUs, Property: a.Property, Value: v, Ease: a.Ease}))
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: span.StartUs + a.AtUs}, nil
}

func opDeleteKeyframes(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipID   string `json:"clipId"`
		Property string `json:"property"` // 空 = 所有属性
		AtUs     *int64 `json:"atUs"`     // 空 = 该属性全部；否则删除这一时刻（±半帧）
	}](raw)
	if err != nil {
		return nil, err
	}
	t, c := p.openClip(a.ClipID)
	if c == nil {
		return nil, errors.New("片段不存在")
	}
	if t.Locked {
		return nil, errors.New("轨道已锁定")
	}
	_, span := p.locate(a.ClipID)
	var keep []Keyframe
	for _, k := range c.Keyframes {
		match := (a.Property == "" || k.Property == a.Property) && (a.AtUs == nil || abs64(k.AtUs-*a.AtUs) <= Second/60)
		if !match {
			keep = append(keep, k)
		}
	}
	c.Keyframes = keep
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: span.StartUs}, nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

var blendModes = map[string]bool{"": true, "normal": true, "multiply": true, "screen": true, "overlay": true, "lighten": true, "darken": true, "add": true}
var voiceKinds = map[string]bool{"": true, "chipmunk": true, "deep": true, "robot": true, "echo": true}

// normalizeClipLook 把画面 / 音频 / 动画的新参数收进合法范围，空值清成 nil，避免存一堆默认值。
func normalizeClipLook(c *Clip) {
	if c.Crop != nil {
		cl := func(v float64) float64 { return math.Max(0, math.Min(0.9, v)) }
		c.Crop.L, c.Crop.T, c.Crop.R, c.Crop.B = cl(c.Crop.L), cl(c.Crop.T), cl(c.Crop.R), cl(c.Crop.B)
		if c.Crop.L+c.Crop.R > 0.9 {
			c.Crop.R = 0.9 - c.Crop.L
		}
		if c.Crop.T+c.Crop.B > 0.9 {
			c.Crop.B = 0.9 - c.Crop.T
		}
		if c.Crop.L == 0 && c.Crop.T == 0 && c.Crop.R == 0 && c.Crop.B == 0 {
			c.Crop = nil
		}
	}
	if !blendModes[c.Blend] {
		c.Blend = ""
	}
	if c.Blend == "normal" {
		c.Blend = ""
	}
	if b := c.Background; b != nil {
		switch b.Kind {
		case "blur":
			if b.Blur <= 0 {
				b.Blur = 0.5
			}
			b.Blur = math.Min(1, b.Blur)
		case "color":
			if b.Color == "" {
				b.Color = "#000000"
			}
		default:
			c.Background = nil
		}
	}
	if g := c.Grade; g != nil {
		normalizeTone(g)
		g.Beauty = min(1, max(0, g.Beauty))
		g.Sharpen = math.Max(0, math.Min(1, g.Sharpen))
		g.Vignette = math.Max(0, math.Min(1, g.Vignette))
	}
	if !(c.DuckDB >= duckMinDB && c.DuckDB <= 0) {
		c.DuckDB = math.Max(duckMinDB, math.Min(0, c.DuckDB))
	}
	if !voiceKinds[c.Voice] {
		c.Voice = ""
	}
	if a := c.Anim; a != nil {
		if _, ok := clipAnimIn[a.In]; !ok {
			a.In = ""
		}
		if _, ok := clipAnimOut[a.Out]; !ok {
			a.Out = ""
		}
		if _, ok := clipAnimCombo[a.Combo]; !ok {
			a.Combo = ""
		}
		if a.Combo != "" { // 组合动画占满整段，与入场 / 出场互斥
			a.In, a.Out = "", ""
		}
		if a.In == "" {
			a.InUs = 0
		} else if a.InUs <= 0 {
			a.InUs = Second / 2
		}
		if a.Out == "" {
			a.OutUs = 0
		} else if a.OutUs <= 0 {
			a.OutUs = Second / 2
		}
		if a.In == "" && a.Out == "" && a.Combo == "" {
			c.Anim = nil
		}
	}
	if c.Style != nil {
		st := c.Style
		st.ShadowBlur = math.Max(0, math.Min(1, st.ShadowBlur))
		if st.LineHeight != 0 {
			st.LineHeight = math.Max(0.8, math.Min(3, st.LineHeight))
		}
		st.Spacing = math.Max(-0.2, math.Min(1, st.Spacing))
	}
}
