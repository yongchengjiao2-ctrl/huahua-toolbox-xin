package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 编辑工具只在草案副本上排：先试做，成功才记成计划里的步骤，正式草稿不动。
// 草案里新建的片段编号每次执行都不同，所以步骤里存的是「第几步的第几个片段」。

type draftOp struct {
	label string
	op    Op
}

// stageAgent 一次工具调用可能对应几步，要么全部排进去，要么一步都不排。
func (e *Engine) stageAgent(s *agentSession, ops []draftOp) ([]*OpResult, *Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Status != agentPlanning {
		return nil, nil, context.Canceled
	}
	work := cloneProject(s.work)
	ids := map[string]string{}
	var steps []*PlanStep
	var results []*OpResult
	for _, d := range ops {
		had := map[string]bool{}
		for _, t := range work.Tracks {
			had[t.ID] = true
			for _, c := range t.Clips {
				had[c.ID] = true
			}
		}
		crew := crewAction(work, d.op)
		if target, waiting := loudnessTargets(work, d.op); waiting {
			results = append(results, &OpResult{ClipIDs: target, Info: "执行时测量响度"})
		} else {
			r, err := Apply(work, d.op)
			if err != nil {
				return nil, nil, err
			}
			results = append(results, r)
		}
		ref := fmt.Sprintf("s%d", len(s.Steps)+len(steps)+1)
		args, err := draftRefs(d.op.Args, func(id string) string { return firstNonEmpty(ids[id], s.IDs[id]) })
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, &PlanStep{Label: firstNonEmpty(d.label, crew.Verb), Group: crew.RoleName, Ref: ref, Op: Op{Type: d.op.Type, Args: args}})
		r := results[len(results)-1]
		for i, id := range r.ClipIDs {
			if !had[id] {
				ids[id] = fmt.Sprintf("$%s#%d", ref, i)
			}
		}
		if r.TrackID != "" && !had[r.TrackID] {
			ids[r.TrackID] = "$" + ref + ".track"
		}
	}
	// 从头再演一遍，确认引用都接得上
	current := e.agentBase(s)
	if current == nil {
		return nil, nil, errors.New("草稿不存在")
	}
	all := append(slices.Clone(s.Steps), steps...)
	if _, err := dryRun(current, all); err != nil {
		return nil, nil, err
	}
	for id, ref := range ids {
		s.IDs[id] = ref
	}
	s.Steps, s.work, s.Nudged = all, work, false
	return results, work, nil
}

// agentBase 取正式草稿的副本。只在持有 s.mu 时调用；e.mu 从不反过来等 s.mu。
func (e *Engine) agentBase(s *agentSession) *Project {
	p, err := e.GetProject(s.ProjectID)
	if err != nil {
		return nil
	}
	return p
}

// draftRefs 把参数里的草案编号换成引用。只换整个字符串都是编号的值，不碰文字内容。
func draftRefs(raw json.RawMessage, find func(string) string) (json.RawMessage, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	var walk func(any, string) any
	walk = func(v any, key string) any {
		switch x := v.(type) {
		case string:
			if key == "text" || key == "name" {
				return x
			}
			if ref := find(x); ref != "" {
				return ref
			}
		case []any:
			for i := range x {
				x[i] = walk(x[i], key)
			}
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k], k)
			}
		}
		return v
	}
	return json.Marshal(walk(v, ""))
}

var hexRGB = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func within(name string, v *float64, lo, hi float64) error {
	if v != nil && !(*v >= lo && *v <= hi) {
		return fmt.Errorf("%s 要在 %g 到 %g 之间", name, lo, hi)
	}
	return nil
}

// agentEdit 把工具参数换算成时间线操作。默认值和范围见附录 2 的 4.6，和手动操作的默认值无关。
func (e *Engine) agentEdit(ctx context.Context, s *agentSession, name string, raw json.RawMessage) (out toolOutput, err error) {
	s.mu.Lock()
	p := cloneProject(s.work)
	s.mu.Unlock()
	var ops []draftOp
	extra := map[string]any{}
	say := ""
	add := func(label, typ string, args map[string]any) { ops = append(ops, draftOp{label, mustOp(typ, args)}) }
	title := func(c *Clip) string { return "「" + clip(firstNonEmpty(c.Text, c.Name, "片段"), 16) + "」" }
	find := func(id string) (*Track, *Clip, error) {
		t, _, c := p.FindClip(id)
		if c == nil {
			return nil, nil, fmt.Errorf("没有片段 %s，用 get_project 查看编号", id)
		}
		if t.Locked {
			return nil, nil, fmt.Errorf("%s 所在的轨道已锁定", title(c))
		}
		return t, c, nil
	}
	visual := func(id string) (*Track, *Clip, error) {
		t, c, err := find(id)
		if err == nil && (t.Kind != TrackVideo || c.Kind == "audio") {
			err = errors.New("请选择画面片段")
		}
		return t, c, err
	}
	track := func(id string) (*Track, error) {
		t := p.FindTrack(id)
		if t == nil {
			return nil, fmt.Errorf("没有轨道 %s，用 get_project 查看编号", id)
		}
		return t, nil
	}
	patch := func(label string, c *Clip, v map[string]any) {
		add(label, "set_clip", map[string]any{"clipId": c.ID, "patch": v})
	}
	size := func(px float64) float64 {
		return px * float64(min(p.Width, p.Height)) / 1080 / float64(max(p.Height, 1))
	}

	switch name {
	case "add_clip":
		var a struct {
			MediaID     string   `json:"mediaId"`
			Start       *float64 `json:"start"`
			TrackID     string   `json:"trackId"`
			SourceStart float64  `json:"sourceStart"`
			Duration    float64  `json:"duration"`
			AudioOnly   bool     `json:"audioOnly"`
			Overlay     bool     `json:"overlay"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		m := p.FindMedia(a.MediaID)
		if m == nil {
			return out, errors.New("没有这份素材，用 list_media 查看编号")
		}
		if a.SourceStart < 0 || a.Duration < 0 || a.Start != nil && *a.Start < 0 {
			return out, errors.New("时间不能是负数")
		}
		if m.Kind == "image" {
			a.SourceStart = 0
			if a.Duration == 0 {
				a.Duration = cutjob.PhotoSeconds
			}
		} else if left := float64(m.DurationUs)/1e6 - a.SourceStart; a.Duration > left+0.05 {
			return out, fmt.Errorf("素材只剩 %.2f 秒可用，用不了 %.2f 秒", left, a.Duration)
		}
		if a.Overlay {
			if a.Start == nil || a.TrackID != "" || a.AudioOnly {
				return out, errors.New("当空镜用时要给 start，不要给 trackId 和 audioOnly")
			}
			if m.Kind == "audio" {
				return out, errors.New("声音不能当空镜")
			}
			add("盖上空镜「"+clip(m.Name, 16)+"」", "add_overlay", map[string]any{"mediaId": m.ID, "startUs": micro(*a.Start), "inUs": micro(a.SourceStart), "durationUs": micro(a.Duration)})
			break
		}
		args := map[string]any{"mediaId": m.ID, "inUs": micro(a.SourceStart), "asAudio": a.AudioOnly}
		if a.Duration > 0 {
			args["durationUs"] = micro(a.Duration)
		}
		if a.Start != nil {
			args["startUs"] = micro(*a.Start)
		}
		if a.TrackID != "" {
			t, err := track(a.TrackID)
			if err != nil {
				return out, err
			}
			if sound := m.Kind == "audio" || a.AudioOnly; sound != (t.Kind == TrackAudio) || !sound && t.Kind != TrackVideo {
				return out, errors.New("素材和轨道类型不一致")
			}
			args["trackId"] = t.ID
		}
		add("放入「"+clip(m.Name, 16)+"」", "add_clip", args)
	case "move_clip":
		var a struct {
			ClipID  string   `json:"clipId"`
			Start   *float64 `json:"start"`
			TrackID string   `json:"trackId"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		t, c, err := find(a.ClipID)
		if err != nil {
			return out, err
		}
		if a.Start == nil || *a.Start < 0 {
			return out, errors.New("请给出 start，不能是负数")
		}
		args := map[string]any{"clipId": c.ID, "startUs": micro(*a.Start)}
		if a.TrackID != "" {
			to, err := track(a.TrackID)
			if err != nil {
				return out, err
			}
			if to.Kind != t.Kind {
				return out, errors.New("只能移到同类轨道")
			}
			args["trackId"] = to.ID
		}
		add("移动"+title(c), "move_clip", args)
	case "trim_clip":
		var a struct {
			ClipID     string `json:"clipId"`
			Start, End *float64
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		_, c, err := find(a.ClipID)
		if err != nil {
			return out, err
		}
		if a.Start == nil && a.End == nil {
			return out, errors.New("请给出新的 start 或 end")
		}
		lo, hi := c.StartUs, c.EndUs()
		if a.Start != nil {
			lo = micro(*a.Start)
		}
		if a.End != nil {
			hi = micro(*a.End)
		}
		if lo < 0 || hi-lo < Second/30 {
			return out, fmt.Errorf("修剪后片段太短：这个片段现在是 %.2f 到 %.2f 秒，start 和 end 都按时间线算", sec(c.StartUs), sec(c.EndUs()))
		}
		// 先剪右边：主轨剪掉开头后整段会前移，右边界就不好对了
		if hi != c.EndUs() {
			add("修剪"+title(c)+"结尾", "trim_clip", map[string]any{"clipId": c.ID, "side": "right", "toUs": hi})
		}
		if lo != c.StartUs {
			add("修剪"+title(c)+"开头", "trim_clip", map[string]any{"clipId": c.ID, "side": "left", "toUs": lo})
		}
		if len(ops) == 0 {
			return out, errors.New("新的起止时间和现在一样")
		}
	case "split_clip":
		var a struct {
			ClipID string  `json:"clipId"`
			At     float64 `json:"at"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		_, c, err := find(a.ClipID)
		if err != nil {
			return out, err
		}
		if at := micro(a.At); at <= c.StartUs || at >= c.EndUs() {
			return out, fmt.Errorf("切点要在片段内部：%.2f 到 %.2f 秒", sec(c.StartUs), sec(c.EndUs()))
		}
		add("切开"+title(c), "split_clip", map[string]any{"clipId": c.ID, "atUs": micro(a.At)})
	case "delete_clips":
		var a struct {
			ClipIDs []string `json:"clipIds"`
			Ripple  bool     `json:"ripple"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if len(a.ClipIDs) == 0 {
			return out, errors.New("请指定要删除的片段")
		}
		label := ""
		for _, id := range a.ClipIDs {
			_, c, err := find(id)
			if err != nil {
				return out, err
			}
			label = title(c)
		}
		if len(a.ClipIDs) > 1 {
			label = fmt.Sprintf("%d 个片段", len(a.ClipIDs))
		}
		add("删除"+label, "delete_clips", map[string]any{"clipIds": a.ClipIDs, "ripple": a.Ripple})
	case "set_speed":
		var a struct {
			ClipID string   `json:"clipId"`
			Speed  *float64 `json:"speed"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		_, c, err := find(a.ClipID)
		if err != nil {
			return out, err
		}
		if a.Speed == nil {
			return out, errors.New("请给出 speed")
		}
		if err = within("speed", a.Speed, 0.1, 100); err != nil {
			return out, err
		}
		if c.Kind != "video" && c.Kind != "audio" {
			return out, errors.New("只有视频和声音能变速")
		}
		patch(fmt.Sprintf("%s调到 %g 倍速", title(c), *a.Speed), c, map[string]any{"speed": *a.Speed})
	case "add_title":
		var a struct {
			ClipID   string   `json:"clipId"`
			Text     *string  `json:"text"`
			Start    *float64 `json:"start"`
			Duration *float64 `json:"duration"`
			Size     *float64 `json:"size"`
			Font     *string  `json:"font"`
			Bold     *bool    `json:"bold"`
			Color    *string  `json:"color"`
			X, Y     *float64
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = errors.Join(within("size", a.Size, 12, 600), within("x", a.X, 0, 1), within("y", a.Y, 0, 1), within("start", a.Start, 0, 86400), within("duration", a.Duration, 0.04, 86400)); err != nil {
			return
		}
		if a.Color != nil && !hexRGB.MatchString(*a.Color) {
			return out, errors.New("颜色要写成 #RRGGBB")
		}
		style, move := map[string]any{}, map[string]any{}
		if a.Size != nil {
			style["size"] = size(*a.Size)
		}
		if a.Font != nil {
			style["font"] = *a.Font
		}
		if a.Bold != nil {
			style["bold"] = *a.Bold
		}
		if a.Color != nil {
			style["color"] = *a.Color
		}
		if a.X != nil {
			move["x"] = 2**a.X - 1
		}
		if a.Y != nil {
			move["y"] = 1 - 2**a.Y
		}
		if a.ClipID != "" {
			t, c, err := find(a.ClipID)
			if err != nil {
				return out, err
			}
			if !textLike(t.Kind) || c.Kind == "caption" {
				return out, errors.New("请选择标题片段；改字幕用 set_captions")
			}
			v := map[string]any{}
			if a.Text != nil && strings.TrimSpace(*a.Text) != "" {
				v["text"] = *a.Text
			}
			if len(style) > 0 {
				v["style"] = style
			}
			if len(move) > 0 {
				v["transform"] = move
			}
			if len(v) > 0 {
				patch("修改标题"+title(c), c, v)
			}
			if a.Start != nil {
				add("移动标题"+title(c), "move_clip", map[string]any{"clipId": c.ID, "startUs": micro(*a.Start)})
			}
			if a.Duration != nil {
				start := c.StartUs
				if a.Start != nil {
					start = micro(*a.Start)
				}
				add("调整标题时长", "trim_clip", map[string]any{"clipId": c.ID, "side": "right", "toUs": start + micro(*a.Duration)})
			}
			if len(ops) == 0 {
				return out, errors.New("没有要改的内容")
			}
			break
		}
		if a.Text == nil || strings.TrimSpace(*a.Text) == "" {
			return out, errors.New("请写标题文字")
		}
		st := defaultTextStyle()
		st.Size = size(cutjob.TitleSize)
		b, _ := json.Marshal(style)
		_ = json.Unmarshal(b, st)
		start, dur, y := 0.0, cutjob.TitleSeconds, 0.0
		if a.Start != nil {
			start = *a.Start
		}
		if a.Duration != nil {
			dur = *a.Duration
		}
		if a.Y != nil {
			y = 1 - 2**a.Y
		}
		add("添加标题「"+clip(*a.Text, 16)+"」", "add_text", map[string]any{"text": *a.Text, "startUs": micro(start), "durationUs": micro(dur), "style": st, "y": y})
		if a.X != nil && *a.X != 0.5 { // 水平位置要等片段建好再设
			results, _, err := e.stageAgent(s, ops)
			if err != nil {
				return out, err
			}
			_, work, err := e.stageAgent(s, []draftOp{{"调整标题位置", mustOp("set_clip", map[string]any{"clipId": results[0].ClipIDs[0], "patch": map[string]any{"transform": move}})}})
			if err != nil {
				return out, err
			}
			return toolOutput{Value: agentStaged(work, results, extra), Say: ops[0].label}, nil
		}
	case "set_captions":
		return e.agentCaptions(ctx, s, p, raw, size)
	case "set_grade":
		var a struct {
			ClipIDs                                                      []string `json:"clipIds"`
			Exposure, Contrast, Saturation, Temperature, Tint, Intensity *float64
			Shadows, Midtones, Highlights                                *float64
			Look                                                         *string
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = errors.Join(within("exposure", a.Exposure, -2, 2), within("contrast", a.Contrast, -50, 50), within("saturation", a.Saturation, -100, 100),
			within("temperature", a.Temperature, -50, 50), within("tint", a.Tint, -50, 50), within("intensity", a.Intensity, 0, 1),
			within("shadows", a.Shadows, -100, 100), within("midtones", a.Midtones, -100, 100), within("highlights", a.Highlights, -100, 100)); err != nil {
			return
		}
		grade := map[string]any{}
		for k, v := range map[string]struct {
			p     *float64
			scale float64
		}{"exposure": {a.Exposure, 2}, "contrast": {a.Contrast, 50}, "saturation": {a.Saturation, 100}, "temperature": {a.Temperature, 50}, "tint": {a.Tint, 50}, "intensity": {a.Intensity, 1},
			"shadows": {a.Shadows, 100}, "midtones": {a.Midtones, 100}, "highlights": {a.Highlights, 100}} {
			if v.p != nil {
				grade[k] = *v.p / v.scale
			}
		}
		if a.Look != nil {
			look := *a.Look
			if _, ok := lookOps[look]; !ok && look != "none" {
				return out, errors.New("没有这个滤镜")
			}
			if look == "none" {
				look = ""
			}
			grade["look"] = look
			if a.Intensity == nil {
				grade["intensity"] = 1.0
			}
		}
		if a.Look != nil || a.Intensity != nil {
			grade["lookMix"] = true // 强度按数值生效
		}
		if len(grade) == 0 || len(a.ClipIDs) == 0 {
			return out, errors.New("请指定片段和要调整的项")
		}
		for _, id := range a.ClipIDs {
			_, c, err := visual(id)
			if err != nil {
				return out, err
			}
			patch("调色"+title(c), c, map[string]any{"grade": grade})
		}
	case "set_audio":
		var a struct {
			ClipIDs  []string `json:"clipIds"`
			VolumeDB *float64 `json:"volumeDb"`
			FadeIn   *float64 `json:"fadeIn"`
			FadeOut  *float64 `json:"fadeOut"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = errors.Join(within("volumeDb", a.VolumeDB, -60, 12), within("fadeIn", a.FadeIn, 0, 600), within("fadeOut", a.FadeOut, 0, 600)); err != nil {
			return
		}
		if len(a.ClipIDs) == 0 || a.VolumeDB == nil && a.FadeIn == nil && a.FadeOut == nil {
			return out, errors.New("请指定片段和要调整的项")
		}
		for _, id := range a.ClipIDs {
			_, c, err := find(id)
			if err != nil {
				return out, err
			}
			if m := p.FindMedia(c.MediaID); c.Kind != "audio" && c.Kind != "video" || m == nil || m.Kind != "audio" && !m.HasAudio {
				return out, errors.New("请选择有声音的片段")
			}
			v, label := map[string]any{}, "调整"+title(c)+"淡入淡出"
			if a.VolumeDB != nil {
				gain := dbGain(*a.VolumeDB)
				if *a.VolumeDB <= -60 {
					gain = 0
				}
				v["volume"], label = gain, "调整"+title(c)+"音量"
				if hasKeys(c, "volume") {
					extra["note"] = "片段有音量关键帧，播放时以关键帧为准"
				}
			}
			if a.FadeIn != nil {
				v["fadeInUs"] = min(micro(*a.FadeIn), c.DurationUs)
			}
			if a.FadeOut != nil {
				v["fadeOutUs"] = min(micro(*a.FadeOut), c.DurationUs)
			}
			patch(label, c, v)
		}
	case "mix_audio":
		var a struct {
			Action   string   `json:"action"`
			ClipIDs  []string `json:"clipIds"`
			AmountDB *float64 `json:"amountDb"`
			Under    []string `json:"under"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if a.Action != "duck" && a.Action != "unduck" && a.Action != "normalize" {
			return out, errors.New("action 只能是 duck、unduck 或 normalize")
		}
		if err = within("amountDb", a.AmountDB, -60, 0); err != nil {
			return
		}
		args := map[string]any{"action": a.Action}
		if len(a.ClipIDs) > 0 {
			args["clipIds"] = a.ClipIDs
		}
		for _, id := range a.Under {
			if _, err := track(id); err != nil {
				return out, err
			}
		}
		if len(a.Under) > 0 {
			args["under"] = a.Under
		}
		if a.Action == "duck" {
			args["amountDb"] = cutjob.DuckDB
			if a.AmountDB != nil {
				args["amountDb"] = *a.AmountDB
			}
		}
		if a.Action == "normalize" {
			extra["note"] = "响度在执行时才测量，现在没有数据，不要报具体数值"
		}
		add("", "mix_audio", args)
	case "set_transition":
		var a struct {
			ClipID   string   `json:"clipId"`
			Kind     string   `json:"kind"`
			Duration *float64 `json:"duration"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		_, c, err := visual(a.ClipID)
		if err != nil {
			return out, err
		}
		if a.Kind == "none" {
			patch("去掉"+title(c)+"的转场", c, map[string]any{"transitionIn": nil})
			break
		}
		kind := map[string]string{"dissolve": "dissolve", "fade_black": "fade_black", "wipe": "wipe_left"}[a.Kind]
		if kind == "" {
			return out, errors.New("转场只有 dissolve、fade_black、wipe、none")
		}
		dur := cutjob.FadeSeconds
		if a.Duration != nil {
			dur = *a.Duration
		}
		if err = within("duration", &dur, 0.04, 5); err != nil {
			return out, err
		}
		if micro(dur) > c.DurationUs {
			return out, errors.New("转场比片段还长")
		}
		patch("给"+title(c)+"加转场", c, map[string]any{"transitionIn": map[string]any{"kind": kind, "durationUs": micro(dur)}})
	case "set_transform":
		var a struct {
			ClipID        string `json:"clipId"`
			Scale, X, Y   *float64
			Rotation      *float64
			Opacity       *float64
			Motion        string
			MotionSeconds *float64 `json:"motionSeconds"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = errors.Join(within("scale", a.Scale, 0.05, 10), within("x", a.X, -1, 1), within("y", a.Y, -1, 1), within("rotation", a.Rotation, -360, 360), within("opacity", a.Opacity, 0, 1)); err != nil {
			return
		}
		_, c, err := visual(a.ClipID)
		if err != nil {
			return out, err
		}
		v := map[string]any{}
		for k, x := range map[string]*float64{"scale": a.Scale, "x": a.X, "y": a.Y, "rotation": a.Rotation, "opacity": a.Opacity} {
			if x != nil {
				v[k] = *x
			}
		}
		change := map[string]any{}
		if len(v) > 0 {
			change["transform"] = v
		}
		combo, known := map[string]string{"none": "", "push_in": "zoom_slow", "pull_out": "zoom_slow_out", "pan_left": "pan_left", "pan_right": "pan_right"}[a.Motion]
		if a.Motion != "" && !known {
			return out, errors.New("没有这种推拉方式")
		}
		if a.MotionSeconds != nil && micro(*a.MotionSeconds) < c.DurationUs {
			// 只推一段时间：用缩放关键帧，到点停住
			if a.Motion != "push_in" && a.Motion != "pull_out" {
				return out, errors.New("只有 push_in 和 pull_out 能指定秒数")
			}
			if *a.MotionSeconds < 0.1 {
				return out, errors.New("推拉时间太短")
			}
			base := c.Transform.Scale
			if a.Scale != nil {
				base = *a.Scale
			}
			from, to := base, base*1.12
			if a.Motion == "pull_out" {
				from, to = to, from
			}
			if len(change) > 0 {
				patch("调整"+title(c)+"构图", c, change)
			}
			add("给"+title(c)+"加推拉", "add_keyframe", map[string]any{"clipId": c.ID, "property": "scale", "atUs": 0, "value": from, "ease": "inout"})
			add("给"+title(c)+"加推拉", "add_keyframe", map[string]any{"clipId": c.ID, "property": "scale", "atUs": micro(*a.MotionSeconds), "value": to})
			break
		}
		if a.Motion != "" {
			change["anim"] = map[string]any{"in": "", "out": "", "combo": combo}
		}
		if len(change) == 0 {
			return out, errors.New("没有要调整的项")
		}
		patch("调整"+title(c)+"构图", c, change)
	case "freeze_frame":
		var a struct {
			ClipID   string   `json:"clipId"`
			At       *float64 `json:"at"`
			Duration *float64 `json:"duration"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		_, c, err := visual(a.ClipID)
		if err != nil {
			return out, err
		}
		if c.Kind != "video" {
			return out, errors.New("只能对视频片段定格")
		}
		at, dur := c.StartUs+c.DurationUs/2, cutjob.FreezeSeconds
		if a.At != nil {
			if at = micro(*a.At); at <= c.StartUs || at >= c.EndUs() {
				return out, fmt.Errorf("定格点要在片段内部：%.2f 到 %.2f 秒", sec(c.StartUs), sec(c.EndUs()))
			}
		}
		if a.Duration != nil {
			dur = *a.Duration
		}
		if err = within("duration", &dur, 0.04, 600); err != nil {
			return out, err
		}
		add("定格"+title(c), "freeze_frame", map[string]any{"clipId": c.ID, "atUs": at, "durationUs": micro(dur)})
	case "set_track":
		var a struct {
			TrackID  string   `json:"trackId"`
			Hidden   *bool    `json:"hidden,omitempty"`
			Muted    *bool    `json:"muted,omitempty"`
			Solo     *bool    `json:"solo,omitempty"`
			Locked   *bool    `json:"locked,omitempty"`
			VolumeDB *float64 `json:"volumeDb,omitempty"`
			Move     string   `json:"move,omitempty"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		t, err := track(a.TrackID)
		if err != nil {
			return out, err
		}
		if err = within("volumeDb", a.VolumeDB, -60, 12); err != nil {
			return out, err
		}
		if a.Move != "" && a.Move != "up" && a.Move != "down" {
			return out, errors.New("move 只能是 up 或 down")
		}
		dir := a.Move
		a.Move = ""
		args := map[string]any{}
		b, _ := json.Marshal(a)
		_ = json.Unmarshal(b, &args)
		if len(args) < 2 && dir == "" {
			return out, errors.New("没有要改的项")
		}
		move := func() {
			if dir != "" {
				add("移动轨道「"+clip(t.Name, 16)+"」", "move_track", map[string]any{"trackId": t.ID, "direction": dir})
			}
		}
		unlock := a.Locked != nil && !*a.Locked
		if !unlock { // 同时要锁定时先换位
			move()
		}
		if len(args) > 1 {
			add("设置轨道「"+clip(t.Name, 16)+"」", "set_track", args)
		}
		if unlock {
			move()
		}
	case "close_gaps":
		var a struct {
			TrackIDs []string `json:"trackIds"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		args := map[string]any{}
		if len(a.TrackIDs) > 0 {
			args["trackIds"] = a.TrackIDs
		}
		add("补上空隙", "close_gaps", args)
	case "import_audio":
		var a struct {
			ID string `json:"id"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		m, err := e.agentAudio(ctx, p, a.ID)
		if err != nil {
			return out, err
		}
		extra["mediaId"], extra["name"], extra["duration"] = m.ID, m.Name, sec(m.DurationUs)
		out.Media = m.ID
		if p.FindMedia(m.ID) != nil {
			return toolOutput{Value: ok("mediaId", m.ID, "name", m.Name, "duration", sec(m.DurationUs), "note", "草稿里已经有这份声音"), Media: m.ID, Say: "用已有的「" + clip(m.Name, 24) + "」"}, nil
		}
		add("导入「"+clip(m.Name, 16)+"」", opAddMedia, map[string]any{"media": m})
	case "export":
		var a struct{ Format, Resolution, Codec, Quality string }
		if err = strict(raw, &a); err != nil {
			return
		}
		pick := func(v, def string, all ...string) (string, error) {
			if v == "" {
				return def, nil
			}
			if !slices.Contains(all, v) {
				return "", fmt.Errorf("导出选项 %s 不支持，可选 %s", v, strings.Join(all, "、"))
			}
			return v, nil
		}
		var o ExportOptions
		var bad [4]error
		o.Format, bad[0] = pick(a.Format, "mp4", "mp4", "mov", "mp3", "wav")
		o.Resolution, bad[1] = pick(a.Resolution, "source", "source", "720", "1080", "1440", "2160")
		o.Codec, bad[2] = pick(a.Codec, "h264", "h264", "hevc")
		o.Quality, bad[3] = pick(a.Quality, "high", "high", "web")
		if err = errors.Join(bad[:]...); err != nil {
			return
		}
		if o.Quality == "web" {
			o.Quality = "standard"
		}
		b, _ := json.Marshal(o)
		s.mu.Lock()
		again := slices.IndexFunc(s.Steps, func(v *PlanStep) bool { return v.Op.Type == opExport })
		if again >= 0 { // 再说一次就是改导出设置，不会导出两份
			s.Steps[again].Op.Args = b
		}
		s.mu.Unlock()
		if again >= 0 {
			return toolOutput{Value: ok("note", "已更新导出设置"), Say: "改了导出设置"}, nil
		}
		ops = append(ops, draftOp{"导出成片", Op{Type: opExport, Args: b}})
		extra["note"] = "用户确认、剪辑执行完以后才导出，现在还没有文件"
	default:
		return out, errors.New("没有这个工具")
	}
	if err != nil {
		return out, err
	}
	results, work, err := e.stageAgent(s, ops)
	if err != nil {
		return out, err
	}
	if say == "" {
		say = ops[0].label
		if say == "" {
			say = crewAction(p, ops[0].op).Verb
		}
		if len(ops) > 1 {
			say += fmt.Sprintf("等 %d 步", len(ops))
		}
	}
	return toolOutput{Value: agentStaged(work, results, extra), Media: out.Media, Say: "排好：" + say}, nil
}

// agentStaged 告诉模型改完以后相关片段在哪里，编号可以直接接着用。
func agentStaged(work *Project, results []*OpResult, extra map[string]any) any {
	out := ok("staged", true, "duration", sec(work.DurationUs()))
	clips, seen := []any{}, map[string]bool{}
	more := 0
	for _, r := range results {
		for _, id := range r.ClipIDs {
			t, _, c := work.FindClip(id)
			if c == nil || seen[id] {
				continue
			}
			seen[id] = true
			if len(clips) >= 40 {
				more++
				continue
			}
			clips = append(clips, map[string]any{"id": c.ID, "trackId": t.ID, "start": sec(c.StartUs), "end": sec(c.EndUs())})
		}
		if len(r.ClipIDs) == 0 && r.TrackID != "" {
			out["trackId"] = r.TrackID
		}
	}
	if len(clips) > 0 {
		out["clips"] = clips
	}
	if more > 0 {
		out["moreClips"] = more
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func (e *Engine) agentCaptions(ctx context.Context, s *agentSession, p *Project, raw json.RawMessage, size func(float64) float64) (out toolOutput, err error) {
	var a struct {
		ClipIDs []string `json:"clipIds"`
		Cues    []struct {
			Start, End float64
			Text       string
		} `json:"cues"`
		Edits []struct {
			ClipID string `json:"clipId"`
			Text   string `json:"text"`
		} `json:"edits"`
		Replace   bool     `json:"replace"`
		Size      *float64 `json:"size"`
		Y         *float64 `json:"y"`
		Highlight *bool    `json:"highlight"`
	}
	if err = strict(raw, &a); err != nil {
		return
	}
	if err = errors.Join(within("size", a.Size, 28, 140), within("y", a.Y, 0.1, 0.95)); err != nil {
		return
	}
	ways := 0
	for _, on := range []bool{len(a.ClipIDs) > 0, len(a.Cues) > 0, len(a.Edits) > 0} {
		if on {
			ways++
		}
	}
	if ways != 1 {
		return out, errors.New("clipIds、cues、edits 选一种")
	}
	var ops []draftOp
	extra := map[string]any{}
	if len(a.Edits) > 0 {
		for _, v := range a.Edits {
			t, _, c := p.FindClip(v.ClipID)
			if c == nil || !textLike(t.Kind) {
				return out, fmt.Errorf("%s 不是字幕片段", v.ClipID)
			}
			if t.Locked {
				return out, errors.New("字幕轨道已锁定")
			}
			if strings.TrimSpace(v.Text) == "" {
				return out, errors.New("新文字是空的；要删除字幕用 delete_clips")
			}
			ops = append(ops, draftOp{"改字幕「" + clip(v.Text, 16) + "」", mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"text": v.Text}})})
		}
	} else {
		var cues []CaptionCue
		if len(a.ClipIDs) > 0 {
			var note string
			if cues, note, err = e.agentCues(ctx, s, p, a.ClipIDs); err != nil {
				return
			}
			if note != "" {
				extra["note"] = "识别服务没有给分句时间，字幕时间是按字数估算的，请在总结里提醒用户核对"
			}
			if len(cues) == 0 {
				return out, errors.New("这些片段里没有识别到台词")
			}
		}
		for i, v := range a.Cues {
			if strings.TrimSpace(v.Text) == "" || v.Start < 0 || v.End-v.Start < 0.1 {
				return out, fmt.Errorf("第 %d 条字幕的文字或时间不对", i+1)
			}
			cues = append(cues, CaptionCue{StartUs: micro(v.Start), DurationUs: micro(v.End) - micro(v.Start), Text: strings.TrimSpace(v.Text)})
		}
		slices.SortStableFunc(cues, func(x, y CaptionCue) int { return int(x.StartUs - y.StartUs) })
		for i := 1; i < len(cues); i++ {
			if prev := cues[i-1]; prev.StartUs+prev.DurationUs > cues[i].StartUs+1000 {
				return out, fmt.Errorf("第 %d 条和第 %d 条字幕时间重叠", i, i+1)
			}
		}
		for _, t := range p.Tracks {
			if t.Kind != TrackText || t.Name != "字幕" {
				continue
			}
			if t.Locked {
				return out, errors.New("字幕轨道已锁定")
			}
			if a.Replace {
				continue
			}
			for _, c := range cues {
				if overlaps(t, c.StartUs, c.DurationUs, "") {
					return out, fmt.Errorf("%.2f 秒处已有字幕。先用 delete_clips 删掉重叠的几条，或者用 replace 整轨替换", sec(c.StartUs))
				}
			}
		}
		px, y := cutjob.CaptionSize, cutjob.CaptionY
		if a.Size != nil {
			px = *a.Size
		}
		if a.Y != nil {
			y = *a.Y
		}
		st := defaultTextStyle()
		st.Size = size(px)
		if a.Highlight == nil || *a.Highlight {
			st.Animation, st.Highlight = "karaoke", "#FFD400"
		}
		ops = append(ops, draftOp{fmt.Sprintf("写入 %d 条字幕", len(cues)), mustOp("set_captions", map[string]any{"cues": cues, "style": st, "replace": a.Replace, "y": 1 - 2*y})})
		extra["count"] = len(cues)
	}
	results, work, err := e.stageAgent(s, ops)
	if err != nil {
		return out, err
	}
	say := ops[0].label
	if len(ops) > 1 {
		say = fmt.Sprintf("改 %d 条字幕", len(ops))
	}
	return toolOutput{Value: agentStaged(work, results, extra), Say: "排好：" + say}, nil
}

// agentAudio 把音乐音效准备成本机文件并读出时长。登记到草稿这一步放进计划，用户确认后才发生。
func (e *Engine) agentAudio(ctx context.Context, p *Project, id string) (*Media, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("请传 search_audio 返回的编号")
	}
	path, err := e.Music.fetch(id)
	if err != nil {
		return nil, err
	}
	m, err := e.probe(ctx, path)
	if err != nil {
		return nil, err
	}
	if m.Kind != "audio" {
		return nil, errors.New("这不是声音文件")
	}
	if err = e.persistMusicCache(p.ID, m); err != nil {
		return nil, errors.New("声音文件保存失败，请检查磁盘空间")
	}
	if _, err = os.Stat(m.Path); err != nil {
		return nil, errors.New("声音文件不存在")
	}
	for _, old := range p.Media {
		if old.Path == m.Path {
			return old, nil
		}
	}
	m.Source = "library"
	return m, nil
}
