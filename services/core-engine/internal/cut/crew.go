package cut

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"time"
)

// 工种：光标的颜色和标签由界面按 role 决定，引擎只说明是谁、在做什么、落在哪里。
var crewRoleNames = map[string]string{
	"media": "素材", "edit": "剪辑", "sound": "声音", "color": "调色", "title": "标题", "caption": "字幕", "deliver": "交付",
}

const (
	crewLand       = 0.78 // 单步的 78% 用来移动，到点写入；剩下 22% 停留
	crewPlaceMs    = 1040
	crewCaptionMs  = 850
	crewDefaultMs  = 900
	crewTravelling = "travel"
	crewLanded     = "land"
)

// CrewTarget 光标的落点。trackId 为空表示轨道要等写入时才新建，此时用 trackKind 估计位置。
// clipId 只在针对单个片段时给出：同轨的其他步骤可能同时挪动它，界面按它的实时位置画。
type CrewTarget struct {
	ClipID    string    `json:"clipId,omitempty"`
	TrackID   string    `json:"trackId,omitempty"`
	TrackKind TrackKind `json:"trackKind,omitempty"`
	StartUs   int64     `json:"startUs"`
	EndUs     int64     `json:"endUs"`
	AtUs      int64     `json:"atUs"`
}

// CrewStep 描述一个光标动作，计划步骤和 MCP 单步修改共用。
type CrewStep struct {
	Role       string      `json:"role"`
	RoleName   string      `json:"roleName"`
	Verb       string      `json:"verb"`
	From       string      `json:"from,omitempty"` // 素材编号：从素材卡片出发
	Target     *CrewTarget `json:"target,omitempty"`
	DurationMs int64       `json:"durationMs,omitempty"`
	Phase      string      `json:"phase,omitempty"` // travel | land
}

// crewDuration 单步总时长（移动 + 停留）。
func crewDuration(c CrewStep, op Op, pace float64) time.Duration {
	ms := crewDefaultMs
	switch {
	case op.Type == "add_clip" || op.Type == "place_sfx" || op.Type == "add_overlay" || op.Type == "place_music":
		ms = crewPlaceMs
	case c.Role == "caption":
		ms = crewCaptionMs
	}
	if pace <= 0 {
		pace = 1
	}
	return time.Duration(float64(ms) / pace * float64(time.Millisecond))
}

// crewAction 由操作和它作用的对象得出工种与中文动作。p 是执行这一步之前的工程，找不到对象时给出笼统说法。
func crewAction(p *Project, op Op) CrewStep {
	var a struct {
		MediaID string          `json:"mediaId"`
		ClipID  string          `json:"clipId"`
		ClipIDs []string        `json:"clipIds"`
		TrackID string          `json:"trackId"`
		Kind    TrackKind       `json:"kind"`
		Side    string          `json:"side"`
		Action  string          `json:"action"`
		AsAudio bool            `json:"asAudio"`
		Sticker bool            `json:"sticker"`
		Ripple  bool            `json:"ripple"`
		Prop    string          `json:"property"`
		Patch   json.RawMessage `json:"patch"`
	}
	_ = json.Unmarshal(op.Args, &a)
	do := func(role, verb string) CrewStep {
		return CrewStep{Role: role, RoleName: crewRoleNames[role], Verb: verb}
	}
	id := a.ClipID
	if id == "" && len(a.ClipIDs) > 0 {
		id = a.ClipIDs[0]
	}
	p = p.scoped(op.Args)
	track, clip := p.locate(id)
	sound := track != nil && track.Kind == TrackAudio
	switch op.Type {
	case "add_clip":
		out := do("media", "拖入画面")
		if m := p.FindMedia(a.MediaID); a.AsAudio || m != nil && m.Kind == "audio" {
			out = do("sound", "放入声音")
		}
		out.From = a.MediaID
		return out
	case "add_overlay":
		out := do("media", "盖上空镜")
		out.From = a.MediaID
		return out
	case "place_music":
		out := do("sound", "放入配乐")
		out.From = a.MediaID
		return out
	case "set_bilingual_captions":
		return do("caption", "写入中英字幕")
	case "place_sfx":
		out := do("sound", "放入音效")
		out.From = a.MediaID
		return out
	case "replace_clip":
		out := do("media", "替换素材")
		out.From = a.MediaID
		return out
	case opAddMedia:
		return do("sound", "导入声音")
	case opFilm:
		return do("media", "按台词排片")
	case opExport:
		return do("deliver", "导出成片")
	case "add_solid":
		return do("media", "放入色块")
	case "create_folder", "rename_folder", "delete_folder", "move_media", "note_media":
		return do("media", "整理素材")
	case "delete_media":
		return do("media", "移除素材")
	case "add_text":
		if a.Sticker {
			return do("title", "添加贴纸")
		}
		return do("title", "添加标题")
	case "set_captions":
		return do("caption", "写入字幕")
	case "add_effect", "attach_effect":
		return do("color", "添加特效")
	case "detach_effect":
		return do("color", "拆出特效")
	case "trim_clip":
		if a.Side == "left" {
			return do("edit", "修剪开头")
		}
		return do("edit", "修剪结尾")
	case "split_clip":
		return do("edit", "切开片段")
	case "move_clip", "move_clips":
		return do("edit", "移动片段")
	case "delete_clips":
		if a.Ripple {
			return do("edit", "删除并补位")
		}
		return do("edit", "删除片段")
	case "duplicate_clip", "paste_clips":
		return do("edit", "复制片段")
	case "create_compound":
		return do("edit", "合成复合片段")
	case "dissolve_compound":
		return do("edit", "解除复合片段")
	case "freeze_frame":
		return do("edit", "定格画面")
	case "complete_subtitles":
		return do("edit", "补译已有字幕")
	case "retime_main":
		return do("edit", "调整主轨节奏")
	case "close_gaps":
		return do("edit", "补上空位")
	case "split_voice":
		return do("sound", "切开原声")
	case "detach_audio":
		return do("sound", "分离原声")
	case "shift_captions":
		return do("caption", "挪动字幕时间")
	case "fix_echoes":
		return do("sound", "去掉重复的原声")
	case "mix_audio":
		switch a.Action {
		case "unduck":
			return do("sound", "恢复音乐音量")
		case "normalize":
			return do("sound", "统一响度")
		}
		return do("sound", "压低音乐")
	case "add_track":
		return do("sound", "新建轨道")
	case "delete_track":
		return do("sound", "删除轨道")
	case "move_track":
		return do("edit", "轨道换位")
	case "set_track":
		return do("sound", "调整轨道")
	case "add_keyframe", "delete_keyframes":
		if a.Prop == "volume" || sound {
			return do("sound", "调整音量变化")
		}
		return do("edit", "调整关键帧")
	case "add_marker", "delete_markers":
		return do("edit", "整理标记")
	case "set_project":
		return do("edit", "调整草稿设置")
	case "set_clip":
		var patch map[string]json.RawMessage
		_ = json.Unmarshal(a.Patch, &patch)
		has := func(keys ...string) bool {
			for _, k := range keys {
				if _, ok := patch[k]; ok {
					return true
				}
			}
			return false
		}
		switch {
		case has("text", "style"):
			if clip != nil && clip.Kind == "caption" {
				return do("caption", "修改字幕")
			}
			return do("title", "修改文字")
		case has("grade"):
			return do("color", "调整颜色")
		case has("effects"):
			return do("color", "添加特效")
		case has("transitionIn"):
			return do("edit", "添加转场")
		case has("speed", "ramp"):
			return do("edit", "调整速度")
		case has("volume"):
			return do("sound", "调整音量")
		case has("fadeInUs", "fadeOutUs"):
			return do("sound", "调整淡入淡出")
		case has("denoise", "enhance", "voice"):
			return do("sound", "处理人声")
		case clip != nil && clip.Kind == "effect":
			return do("color", "调整特效")
		case has("fx"):
			return do("color", "添加特效")
		case has("mask"):
			return do("edit", "调整蒙版")
		case has("anim"):
			return do("edit", "添加动画")
		}
		return do("edit", "调整画面")
	}
	return do("edit", "修改时间线")
}

func (s *PlanStep) setCrew(c CrewStep) { s.Role, s.RoleName, s.Verb = c.Role, c.RoleName, c.Verb }

// nameCrew 给每一步标上工种和动作。边预演边看，后面的步骤才认得出前面新建的是字幕还是标题。
func nameCrew(p *Project, steps []*PlanStep) {
	work := cloneProject(p)
	for _, s := range steps {
		s.setCrew(crewAction(work, s.Op))
	}
	_, _, _ = previewPlan(work, steps, func(i int, op Op, apply func() (*OpResult, error)) (*OpResult, error) {
		steps[i].setCrew(crewAction(work, op))
		return apply()
	})
}

// crewTarget 由写入后的工程和结果得出落点。
func crewTarget(p *Project, r *OpResult) *CrewTarget {
	if r == nil {
		return nil
	}
	out := &CrewTarget{TrackID: r.TrackID, StartUs: r.AtUs, EndUs: r.AtUs, AtUs: r.AtUs}
	found := false
	for _, id := range r.ClipIDs {
		t, c := p.locate(id)
		if c == nil {
			if t, c = p.hostOf(id); c == nil { // 在复合片段里面改的，落在外面那一段上
				continue
			}
			id = c.ID
		}
		out.ClipID = id
		if !found {
			found = true
			out.TrackID, out.StartUs, out.EndUs = t.ID, c.StartUs, c.EndUs()
		} else if t.ID == out.TrackID {
			out.StartUs, out.EndUs = min(out.StartUs, c.StartUs), max(out.EndUs, c.EndUs())
		}
	}
	if !found && p.FindTrack(r.TrackID) == nil {
		if t, c := p.hostOf(r.TrackID); c != nil {
			found, out.TrackID, out.StartUs, out.EndUs, out.ClipID = true, t.ID, c.StartUs, c.EndUs(), c.ID
		}
	} else if !found || len(r.ClipIDs) != 1 {
		out.ClipID = ""
	}
	if found {
		out.AtUs = min(max(out.AtUs, out.StartUs), out.EndUs)
	}
	if t := p.FindTrack(out.TrackID); t != nil {
		out.TrackKind = t.Kind
	}
	return out
}

// crewFor：已经写入的单步修改（MCP）对应的光标动作。
func crewFor(before, after *Project, op Op, r *OpResult) *CrewStep {
	c := crewAction(before, op)
	c.Target, c.Phase = crewTarget(after, r), crewLanded
	return &c
}

// ---------- 步骤之间的先后关系 ----------

// access 是一步对某个对象的使用方式。share 只与自己相容：在不同片段上切开互不影响，
// 但切开改变了片段的边界，所以仍要和移动、放入这类改动排先后。
type access uint8

const (
	accessRead access = iota + 1
	accessShare
	accessWrite
)

type footprint struct {
	barrier bool // 结构性改动：等前面全部完成，后面的再继续
	use     map[string]access
}

func (f *footprint) add(a access, keys ...string) {
	if f.use == nil {
		f.use = map[string]access{}
	}
	for _, k := range keys {
		if old, ok := f.use[k]; ok && old != a {
			f.use[k] = accessWrite
			continue
		}
		f.use[k] = a
	}
}

const (
	resTracks = "tracks"     // 轨道列表与顺序
	resProps  = "trackprops" // 会影响自动选轨的轨道属性
)

func clipRes(id string) string { return "clip:" + id }
func geoRes(id string) string  { return "geo:" + id } // 轨道上片段的位置与顺序
func propRes(id string) string { return "props:" + id }

// existingDefaultTrack 与 defaultTrackFor 的选择一致，但不新建轨道。
func existingDefaultTrack(p *Project, kind TrackKind) *Track {
	if kind == TrackVideo {
		if m := p.MainTrack(); m != nil {
			return m
		}
	}
	for _, t := range p.Tracks {
		if t.Kind == kind && t.AudioRole == "" && !t.Locked {
			return t
		}
	}
	return nil
}

// stepFootprint 在执行前读一次工程，返回的函数在执行后补全（落在哪条轨道只有执行后才知道）。
// 规则：一步的结果只由它登记过的对象决定。拿不准的一律当结构性改动，宁可排队也不能改变结果。
func stepFootprint(p *Project, op Op) func(*Project, *OpResult) footprint {
	var f footprint
	var a struct {
		ClipID    string          `json:"clipId"`
		ClipIDs   []string        `json:"clipIds"`
		TrackID   string          `json:"trackId"`
		MediaID   string          `json:"mediaId"`
		Kind      TrackKind       `json:"kind"`
		NewTrack  bool            `json:"newTrack"`
		AsAudio   bool            `json:"asAudio"`
		Sticker   bool            `json:"sticker"`
		Ripple    bool            `json:"ripple"`
		DropEmpty bool            `json:"removeEmptyTrack"`
		Replace   bool            `json:"replace"`
		Under     []string        `json:"under"`
		ReplaceID string          `json:"replaceClipId"`
		Patch     json.RawMessage `json:"patch"`
	}
	done := func(*Project, *OpResult) footprint { return f }
	barrier := func() func(*Project, *OpResult) footprint { f.barrier = true; return done }
	if scopeOf(op.Args) != "" { // 在复合片段里面改：外面的长度和位置都可能跟着变
		return barrier()
	}
	if json.Unmarshal(op.Args, &a) != nil && len(op.Args) > 0 {
		return barrier() // 例如时间写成了小数，执行时会取整；不为它单独分析
	}
	onClip := func(id string, mode access) *Track {
		t, c := p.locate(id)
		f.add(mode, clipRes(id))
		if c != nil && (c.Kind == "effect" || c.Kind == "transition") {
			if _, host, _ := p.findFX(id, false); host != nil { // 附着的特效、转场写在它所在的片段里
				f.add(mode, clipRes(host.ID))
			} else if _, host := p.findTransition(id); host != nil {
				f.add(mode, clipRes(host.ID))
			}
		}
		if t != nil {
			f.add(accessRead, propRes(t.ID))
		}
		return t
	}
	had := map[string]bool{}
	for _, t := range p.Tracks {
		had[t.ID] = true
	}
	// place：片段放到 want 上；放不下会改放到同类轨道或新建轨道，那就依赖所有同类轨道的现状。
	place := func(want *Track, explicit bool, kind TrackKind) func(*Project, *OpResult) footprint {
		if want != nil {
			kind = want.Kind
			f.add(accessRead, propRes(want.ID))
		}
		if !explicit {
			f.add(accessRead, resTracks, resProps)
		}
		return func(after *Project, r *OpResult) footprint {
			for _, id := range r.ClipIDs {
				f.add(accessWrite, clipRes(id))
				landed, _, _ := after.FindClip(id)
				if landed == nil {
					f.barrier = true
					return f
				}
				if want == nil || landed.ID != want.ID {
					f.add(accessRead, resTracks, resProps)
					for _, t := range p.Tracks {
						if t.Kind == kind {
							f.add(accessRead, geoRes(t.ID))
						}
					}
					if !had[landed.ID] {
						f.add(accessWrite, resTracks)
					}
				}
				f.add(accessWrite, geoRes(landed.ID))
			}
			return f
		}
	}
	explicitTrack := func() *Track {
		if a.TrackID == "" {
			return nil
		}
		return p.FindTrack(a.TrackID)
	}
	placeNew := func(kind TrackKind) func(*Project, *OpResult) footprint {
		if t := explicitTrack(); t != nil {
			return place(t, true, t.Kind)
		}
		return place(existingDefaultTrack(p, kind), false, kind)
	}

	switch op.Type {
	case "add_clip":
		kind := TrackVideo
		if m := p.FindMedia(a.MediaID); m != nil && (m.Kind == "audio" || a.AsAudio && m.HasAudio) {
			kind = TrackAudio
		}
		return placeNew(kind)
	case "add_overlay":
		return place(nil, false, TrackVideo)
	case "place_music":
		return place(nil, false, TrackAudio)
	case "add_solid":
		return placeNew(TrackVideo)
	case "add_effect":
		if a.ClipID != "" {
			onClip(a.ClipID, accessWrite)
			return func(_ *Project, r *OpResult) footprint {
				for _, id := range r.ClipIDs {
					f.add(accessWrite, clipRes(id))
				}
				return f
			}
		}
		return placeNew(TrackEffect)
	case "add_text":
		if a.Sticker {
			return placeNew(TrackSticker)
		}
		return placeNew(TrackText)
	case "place_sfx":
		if a.ReplaceID != "" {
			if t := onClip(a.ReplaceID, accessWrite); t != nil {
				f.add(accessWrite, geoRes(t.ID))
			}
			return done
		}
		return place(explicitTrack(), a.TrackID != "", TrackAudio)
	case "duplicate_clip":
		t := onClip(a.ClipID, accessRead)
		if t == nil {
			return barrier()
		}
		f.add(accessRead, geoRes(t.ID))
		return place(t, true, t.Kind)
	case "move_clip":
		src := onClip(a.ClipID, accessWrite)
		if src == nil || a.DropEmpty || len(a.ClipIDs) > 0 { // 可能连轨道一起删
			return barrier()
		}
		f.add(accessWrite, geoRes(src.ID))
		dst := src
		if a.NewTrack {
			dst = nil
		} else if t := explicitTrack(); t != nil {
			dst = t
		}
		return place(dst, true, src.Kind)
	case "trim_clip", "replace_clip":
		if t := onClip(a.ClipID, accessWrite); t != nil {
			f.add(accessWrite, geoRes(t.ID))
		}
		return done
	case "split_clip":
		if a.ClipID == "" {
			return barrier()
		}
		t := onClip(a.ClipID, accessWrite)
		if t != nil {
			f.add(accessShare, geoRes(t.ID))
		}
		return func(_ *Project, r *OpResult) footprint {
			for _, id := range r.ClipIDs {
				f.add(accessWrite, clipRes(id))
			}
			return f
		}
	case "delete_clips":
		if a.Ripple {
			return barrier()
		}
		for _, id := range a.ClipIDs {
			if t := onClip(id, accessWrite); t != nil {
				f.add(accessWrite, geoRes(t.ID))
			}
		}
		return done
	case "detach_audio":
		src := onClip(a.ClipID, accessWrite)
		if src == nil || len(a.ClipIDs) > 0 || a.TrackID != "" {
			return barrier()
		}
		f.add(accessRead, geoRes(src.ID))
		return place(nil, false, TrackAudio)
	case "set_clip":
		t := onClip(a.ClipID, accessWrite)
		var patch map[string]json.RawMessage
		_ = json.Unmarshal(a.Patch, &patch)
		_, speed := patch["speed"]
		_, ramp := patch["ramp"]
		_, _, c := p.FindClip(a.ClipID)
		if t == nil || c == nil {
			return done
		}
		length := c.DurationUs
		return func(after *Project, _ *OpResult) footprint {
			// 字段名大小写不同也会生效，所以再看一眼时长有没有真的变
			if _, _, now := after.FindClip(a.ClipID); speed || ramp || now == nil || now.DurationUs != length {
				f.add(accessWrite, geoRes(t.ID))
			}
			return f
		}
	case "add_keyframe", "delete_keyframes":
		onClip(a.ClipID, accessWrite)
		return done
	case "set_captions":
		f.add(accessRead, resTracks, resProps)
		for _, t := range p.Tracks { // 字幕会对齐人声，取决于声音放在哪里
			if (t.Kind == TrackAudio || t.Kind == TrackVideo) && slices.ContainsFunc(t.Clips, func(c *Clip) bool {
				m := p.FindMedia(c.MediaID)
				return c.Compound != nil || m != nil && peaksOf(m) != nil
			}) {
				f.add(accessRead, geoRes(t.ID))
			}
		}
		captions := ""
		for _, t := range p.Tracks {
			if t.Kind == TrackText && t.Name == "字幕" {
				captions = t.ID
			}
		}
		if captions == "" { // 还没有字幕轨：空的文字轨会改名来用，所以取决于它们现在是不是空的
			for _, t := range p.Tracks {
				if t.Kind == TrackText {
					f.add(accessRead, geoRes(t.ID))
				}
			}
		}
		return func(after *Project, r *OpResult) footprint {
			if !had[r.TrackID] {
				f.add(accessWrite, resTracks)
			} else if captions == "" {
				f.add(accessWrite, resTracks, resProps, propRes(r.TrackID))
			} else if a.Replace {
				f.barrier = true // 整轨替换
			}
			f.add(accessWrite, geoRes(r.TrackID))
			for _, id := range r.ClipIDs {
				f.add(accessWrite, clipRes(id))
			}
			return f
		}
	case "mix_audio":
		if len(a.Under) > 0 { // 指定的轨道要先建好
			f.add(accessRead, resTracks)
		}
		if len(a.ClipIDs) == 0 { // 自动找音乐：依赖当时有哪些声音片段
			f.add(accessRead, resTracks, resProps)
			for _, t := range p.Tracks {
				f.add(accessRead, geoRes(t.ID))
			}
		}
		return func(after *Project, r *OpResult) footprint {
			for _, id := range r.ClipIDs {
				f.add(accessWrite, clipRes(id))
				if t, _, _ := after.FindClip(id); t != nil {
					f.add(accessRead, propRes(t.ID))
				}
			}
			return f
		}
	case "add_track":
		return func(_ *Project, r *OpResult) footprint {
			f.add(accessWrite, resTracks, geoRes(r.TrackID), propRes(r.TrackID))
			return f
		}
	case "set_track":
		var props map[string]json.RawMessage
		_ = json.Unmarshal(op.Args, &props)
		f.add(accessWrite, propRes(a.TrackID))
		for k := range props {
			switch k {
			case "trackId", "solo", "volumeDb":
			case "free", "linkage":
				f.barrier = true // 重新打开磁吸会合拢空隙
			default:
				f.add(accessWrite, resProps)
			}
		}
		return done
	case "add_marker", "delete_markers":
		f.add(accessWrite, "markers")
		return done
	case "create_folder", "rename_folder", "delete_folder", "move_media", "note_media":
		f.add(accessWrite, "bin")
		return done
	}
	return barrier() // 删轨、轨道换位、补空位、整体移动、定格、切原声、改草稿设置，以及以后新增但还没分析过的操作
}

// stepLayout 是开始执行前算好的安排。
type stepLayout struct {
	deps  [][]int     // 每一步要等哪些步骤完成
	soft  [][]int     // 只需要排在这些步骤后面写入：都是往时间线上放新东西，可以同时在路上
	cues  [][]cueSpot // 一次放上去很多段（字幕、分离的原声）：逐段出现的先后和落点
	crew  []CrewStep  // 工种、动作、预计落点（编号来自预演）
	preds []*OpResult // 预演结果，用来把预演编号换成真实编号
}

// cueSpot 同一时刻开始的一段，或一组字幕（中英双语是一组）。clips 是在 OpResult.ClipIDs 里的下标。
type cueSpot struct {
	clips  []int
	target *CrewTarget
}

// maxCueSpots：段数再多也只分这么多次写入，每次多写几条。
const maxCueSpots = 80

func cueSpots(p *Project, op Op, r *OpResult) []cueSpot {
	if !manyPieces(op) {
		return nil
	}
	byStart := map[int64][]int{}
	var starts []int64
	for i, id := range r.ClipIDs {
		_, _, c := p.FindClip(id)
		if c == nil {
			return nil
		}
		if byStart[c.StartUs] == nil {
			starts = append(starts, c.StartUs)
		}
		byStart[c.StartUs] = append(byStart[c.StartUs], i)
	}
	if len(starts) < 2 {
		return nil
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	size := (len(starts) + maxCueSpots - 1) / maxCueSpots
	var out []cueSpot
	for from := 0; from < len(starts); from += size {
		var s cueSpot
		for _, at := range starts[from:min(from+size, len(starts))] {
			s.clips = append(s.clips, byStart[at]...)
		}
		s.target = crewTarget(p, &OpResult{ClipIDs: []string{r.ClipIDs[s.clips[0]]}})
		out = append(out, s)
	}
	return out
}

// manyPieces：一步里可能放上去很多段的操作：成批的字幕、一次分离好几段原声。
func manyPieces(op Op) bool {
	switch op.Type {
	case "set_captions", "set_bilingual_captions":
		return true
	case "detach_audio":
		return bytes.Contains(op.Args, []byte(`"clipIds"`)) || bytes.Contains(op.Args, []byte(`"trackId"`))
	}
	return false
}

// placesNew：只往时间线上放新东西的步骤。前后两步都是这一类时，后一个光标不用等前一个停留结束就能出发，
// 只要写入仍按原来的先后，结果就和逐步执行相同。
func placesNew(op Op) bool {
	switch op.Type {
	case "add_clip", "add_overlay", "add_text", "add_solid", "add_effect", "place_music", "add_marker", "set_captions":
		return true
	case "place_sfx":
		return !bytes.Contains(op.Args, []byte(`"replaceClipId"`))
	}
	return false
}

// layoutPlan 在副本上按顺序预演整份计划，得出先后关系。
// 任何两步只要使用同一对象且不相容，就保持原来的先后；其余可以同时做，结果与逐步执行相同。
// refs 是同一次剪辑里前面几批已经得到的引用。
func layoutPlan(work *Project, steps []*PlanStep, refs map[string]*OpResult) (*stepLayout, int, error) {
	n := len(steps)
	out := &stepLayout{deps: make([][]int, n), soft: make([][]int, n), cues: make([][]cueSpot, n), crew: make([]CrewStep, n)}
	type usage struct {
		last  []int // 最近一批相容的使用者
		mode  access
		prior []int // 再往前的一批，新来的同类使用者也要等它们
	}
	seen := map[string]*usage{}
	lastBarrier := -1
	preds, at, err := previewPlanFrom(work, steps, refs, func(i int, op Op, apply func() (*OpResult, error)) (*OpResult, error) {
		out.crew[i] = crewAction(work, op)
		finish := echoFootprint(work, op, stepFootprint(work, op))
		r, err := apply()
		if err != nil {
			return nil, err
		}
		out.crew[i].Target = crewTarget(work, r)
		out.cues[i] = cueSpots(work, op, r)
		f := finish(work, r)
		wait := map[int]bool{} // true = 等它做完，false = 只排在它后面写入
		for _, d := range steps[i].DependsOn {
			wait[d] = true
		}
		if f.barrier {
			for j := lastBarrier; j < i; j++ {
				if j >= 0 {
					wait[j] = true
				}
			}
			lastBarrier = i
			seen = map[string]*usage{}
		} else {
			if lastBarrier >= 0 {
				wait[lastBarrier] = true
			}
			for key, mode := range f.use {
				u := seen[key]
				if u == nil {
					seen[key] = &usage{last: []int{i}, mode: mode}
					continue
				}
				if mode == accessWrite || mode != u.mode {
					u.prior, u.last, u.mode = u.last, []int{i}, mode
				} else {
					u.last = append(u.last, i)
				}
				for _, j := range u.prior {
					wait[j] = wait[j] || !placesNew(op) || !placesNew(steps[j].Op)
				}
			}
		}
		for j, whole := range wait {
			if whole {
				out.deps[i] = append(out.deps[i], j)
			} else {
				out.soft[i] = append(out.soft[i], j)
			}
		}
		return r, nil
	})
	out.preds = preds
	return out, at, err
}
