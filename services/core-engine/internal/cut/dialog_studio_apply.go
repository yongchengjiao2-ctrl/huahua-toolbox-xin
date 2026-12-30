package cut

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Coalesce adjacent, compatible property patches. One inspector update for
// 82 clips stays 82 steps even if several sliders are adjusted together.
func (s *studioCommand) coalesce() []studioEdit {
	var out []studioEdit
	for _, a := range s.edits {
		// In “画面缩放106%，位置X 10，位置Y -5”, the following coordinates
		// belong to the picture, not to simultaneously selected titles.
		if n := len(out); n > 0 && a.kind == "patch" && a.target == "visual" && out[n-1].kind == "patch" && out[n-1].target == "picture" {
			if m, ok := a.args["transform"].(map[string]any); ok && (m["x"] != nil || m["y"] != nil) {
				if prev, _ := out[n-1].args["transform"].(map[string]any); prev["scale"] != nil {
					a.target = "picture"
				}
			}
		}
		if n := len(out); n > 0 && a.kind == "patch" && out[n-1].kind == "patch" && out[n-1].target == a.target {
			prev := &out[n-1]
			for key, value := range a.args {
				left, ok := prev.args[key].(map[string]any)
				right, also := value.(map[string]any)
				if ok && also {
					maps.Copy(left, right)
				} else {
					prev.args[key] = value
				}
			}
			if prev.label != a.label {
				prev.label += "、" + a.label
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func (s *studioCommand) projectEdit(d *dialogDraft, t cutjob.DialogTurn, a studioEdit) error {
	args := maps.Clone(a.args)
	switch a.kind {
	case "set_project":
	case "linkage":
		tr := d.p.MainTrack()
		if tr == nil || tr.Locked {
			return errors.New("请先解锁主轨")
		}
		if on, _ := args["linkage"].(bool); on == tr.magnetic() {
			d.notes = append(d.notes, "主轨联动已是所需状态。")
			return nil
		}
		args["trackId"] = tr.ID
		a.kind = "set_track"
	case "add_marker", "add_text":
		if t.PlayheadUs < 0 || t.PlayheadUs > d.p.DurationUs() {
			return errors.New("请先把播放头移回时间线范围")
		}
		if a.kind == "add_marker" {
			args["atUs"] = t.PlayheadUs
		} else {
			args["startUs"] = t.PlayheadUs
			if left := d.p.DurationUs() - t.PlayheadUs; left > 0 {
				args["durationUs"] = min(3*Second, left)
			}
		}
	default:
		return errors.New("未知画布操作，未修改草稿")
	}
	return d.add(mustOp(a.kind, args), a.label)
}

func (s *studioCommand) applyControl(ctx context.Context, d *dialogDraft, turn cutjob.DialogTurn, a studioEdit, ids []string) error {
	if a.kind == "create_compound" || a.kind == "split_voice" {
		if len(turn.Selected) == 0 {
			return errors.New("请先选中要处理的片段")
		}
		return d.add(mustOp(a.kind, map[string]any{"clipIds": ids}), a.label)
	}
	if a.kind == "setText" && (len(ids) != 1 || len(turn.Selected) != 1 || turn.Selected[0] != ids[0]) {
		return errors.New("请只选中一条字幕，批量替换请说「把“原词”替换为“新词”」")
	}
	if a.kind == "removeFX" {
		return d.add(mustOp("delete_clips", map[string]any{"clipIds": ids}), fmt.Sprintf("删除选中的 %d 个特效，保留原片段", len(ids)))
	}
	if a.kind == "removeTransitions" {
		var pieces []string
		for _, id := range ids {
			_, _, c := d.p.FindClip(id)
			if c != nil && c.Transition != nil {
				pieces = append(pieces, "tr:"+id)
			}
		}
		if len(pieces) == 0 {
			d.notes = append(d.notes, "选区内没有转场。")
			return nil
		}
		return d.add(mustOp("delete_clips", map[string]any{"clipIds": pieces}), fmt.Sprintf("删除 %d 个转场，保留原片段", len(pieces)))
	}
	if a.kind == "speed" || a.kind == "ramp" || a.kind == "close" {
		main := d.p.MainTrack()
		var targets []string
		for _, id := range ids {
			tr, _, _ := d.p.FindClip(id)
			if tr == main && tr != nil {
				targets = append(targets, id)
			}
		}
		if len(targets) > 0 {
			if len(targets) != len(ids) {
				// Selecting both halves of an extracted video should
				// apply the new rate exactly once per source.
				paired := map[string]bool{}
				for _, id := range targets {
					paired[id] = true
					_, _, v := d.p.FindClip(id)
					_, voice, err := pairedDialogue(d.p, v)
					if err != nil {
						return err
					}
					if voice != nil {
						paired[voice.ID] = true
					}
				}
				for _, id := range ids {
					if !paired[id] {
						return errors.New("请只选主轨画面及对应原声。配乐和其他轨道可单独调整")
					}
				}
			}
			close := s.closeGaps || main.magnetic() || len(targets) > 1 && !s.keepGaps
			if s.keepGaps && main.magnetic() {
				return errors.New("请关闭联动后再保留原位置")
			}
			args := maps.Clone(a.args)
			if args == nil {
				args = map[string]any{}
			}
			args["clipIds"], args["close"] = targets, close
			args["fromZero"] = close && len(targets) == len(main.Clips) && s.closeGaps
			suffix := "，保留起点"
			if close {
				suffix = "，首尾相接"
			}
			return d.add(mustOp("retime_main", args), fmt.Sprintf("%d 段主轨%s%s", len(targets), a.label, suffix))
		}
		if a.kind == "close" || s.closeGaps {
			return errors.New("请选择主轨画面来补齐空隙")
		}
	}
	if a.kind == "freeze_frame" && len(ids) != 1 {
		return errors.New("请选中播放头处要定格的一个视频片段")
	}
	if a.kind == "dissolve_compound" && len(turn.Selected) == 0 {
		return errors.New("请先选中要解散的复合片段")
	}
	bounded := 0
	first := map[string]Transform{}
	start := len(d.steps)
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tr, c := d.p.locate(id)
		if c == nil || tr == nil || tr.Locked {
			return errors.New("目标不可编辑，请检查片段和轨道锁定状态")
		}
		args := maps.Clone(a.args)
		if args == nil {
			args = map[string]any{}
		}
		kind := "set_clip"
		label := a.label
		switch a.kind {
		case "patch", "speed", "ramp":
			if !s.allowBorders && a.kind == "patch" && tr.Main {
				if fixed, caption := boundedPictureTransform(d.p, c, args); fixed != nil {
					args["transform"] = fixed
					label = caption
					bounded++
				}
			}
			for _, key := range []string{"fadeInUs", "fadeOutUs"} {
				if dur, ok := args[key].(int64); ok && dur > c.DurationUs/2 {
					return fmt.Errorf("%s 的淡入淡出不能超过片段时长一半", secs(c.StartUs))
				}
			}
			if crop, ok := args["crop"].(map[string]any); ok {
				var current Crop
				if c.Crop != nil {
					current = *c.Crop
				}
				read := func(k string, prior float64) float64 {
					if v, ok := crop[k].(float64); ok {
						return v
					}
					return prior
				}
				if read("l", current.L)+read("r", current.R) > .900001 || read("t", current.T)+read("b", current.B) > .900001 {
					return errors.New("裁剪后每个方向至少保留 10% 画面")
				}
			}
			// Do not erase animation to force a static property onto the clip.
			for _, k := range c.Keyframes {
				tf, _ := args["transform"].(map[string]any)
				if tf[k.Property] != nil || k.Property == "volume" && args["volume"] != nil {
					return fmt.Errorf("%s 的同一属性已有关键帧，请改关键帧或先明确清除它们", secs(c.StartUs))
				}
			}
			if (a.kind == "speed" || a.kind == "ramp") && tr.magnetic() {
				return errors.New("请先关闭主轨联动，再调整速度")
			}
		case "transition":
			i := slices.Index(tr.Clips, c)
			if i < 1 || tr.Clips[i-1].EndUs() != c.StartUs {
				continue
			}
		case "alignText":
			if _, ok := first[tr.ID]; !ok {
				first[tr.ID] = c.Transform
				continue
			}
			ref := first[tr.ID]
			args["transform"] = map[string]any{"x": ref.X, "y": ref.Y}
		case "setText":
		case "replaceText":
			value := strings.ReplaceAll(c.Text, args["old"].(string), args["new"].(string))
			if value == c.Text {
				continue
			}
			args = map[string]any{"text": value}
		case "rotate":
			args = map[string]any{"transform": map[string]any{"rotation": c.Transform.Rotation + args["degrees"].(float64)}}
		case "add_keyframe":
			kind = a.kind
			switch args["atUs"].(int64) {
			case -1:
				args["atUs"] = c.DurationUs
			case -2:
				if turn.PlayheadUs < c.StartUs || turn.PlayheadUs > c.EndUs() {
					continue
				}
				args["atUs"] = turn.PlayheadUs - c.StartUs
			}
		case "delete_keyframes":
			if len(c.Keyframes) == 0 {
				continue
			}
			var kept []Keyframe
			for _, k := range c.Keyframes {
				if strings.Contains(a.label, "音量") && k.Property != "volume" || strings.Contains(a.label, "画面") && k.Property == "volume" {
					kept = append(kept, k)
				}
			}
			args["keyframes"] = kept
		case "add_effect", "dissolve_compound":
			kind = a.kind
		case "freeze_frame":
			if turn.PlayheadUs <= c.StartUs || turn.PlayheadUs >= c.EndUs() {
				return errors.New("请将播放头放在所选片段内部再定格")
			}
			kind = a.kind
			args["atUs"] = turn.PlayheadUs
		default:
			return errors.New("没有匹配到可用的编辑操作")
		}
		if kind == "set_clip" {
			args = map[string]any{"patch": args}
		}
		args["clipId"] = id
		if err := d.add(mustOp(kind, args), secs(c.StartUs)+" "+label); err != nil {
			return err
		}
		if (a.kind == "speed" || a.kind == "ramp") && overlaps(tr, c.StartUs, c.DurationUs, c.ID) {
			return errors.New("变速会覆盖相邻片段，请预留时间或指定主轨片段变速后首尾相接")
		}
		if a.kind == "transition" && c.Transition == nil {
			return errors.New("相邻片段过短，无法添加转场")
		}
	}
	if bounded > 0 {
		d.notes = append(d.notes, fmt.Sprintf("%d 段画面按缩放余量限制了位置，避免移动后露边。实际位置见步骤。需要精确移出画面可补充「允许露边」。", bounded))
	}
	if len(d.steps) == start {
		if a.kind == "transition" {
			return errors.New("未找到相邻的片段，请选中转场后的片段并确认两段首尾相接")
		}
		if a.kind == "add_keyframe" {
			return errors.New("播放头没有落在所选片段上")
		}
		if a.kind == "replaceText" {
			return errors.New("选区内未找到要替换的字幕原词")
		}
		d.notes = append(d.notes, "这部分没有需要修改的内容。")
	}
	return nil
}

// Explicit scale+position requests normally intend a full-frame pan. Keep
// the given zoom and cap only the coordinates supplied in the same command.
// Never change overlay placement, existing keyframes or position-only edits.
func boundedPictureTransform(p *Project, c *Clip, args map[string]any) (map[string]any, string) {
	tf, _ := args["transform"].(map[string]any)
	scale, ok := tf["scale"].(float64)
	if !ok || scale < 1 || (tf["x"] == nil && tf["y"] == nil) || (c.Kind != "video" && c.Kind != "image") || p.Width < 1 || p.Height < 1 {
		return nil, ""
	}
	angle := c.Transform.Rotation
	if v, ok := tf["rotation"].(float64); ok {
		angle = v
	}
	if math.Mod(angle, 360) != 0 {
		return nil, ""
	}
	m := p.FindMedia(c.MediaID)
	if m == nil || m.Width <= 0 || m.Height <= 0 {
		return nil, ""
	}
	var crop Crop
	if c.Crop != nil {
		crop = *c.Crop
	}
	if v, ok := args["crop"].(map[string]any); ok {
		for key, to := range map[string]*float64{"l": &crop.L, "r": &crop.R, "t": &crop.T, "b": &crop.B} {
			if n, ok := v[key].(float64); ok {
				*to = n
			}
		}
	}
	sw, sh := float64(m.Width)*(1-crop.L-crop.R), float64(m.Height)*(1-crop.T-crop.B)
	if sw <= 0 || sh <= 0 {
		return nil, ""
	}
	w, h := float64(p.Width), float64(p.Height)
	fit := math.Min(w/sw, h/sh)
	var out map[string]any
	for axis, bound := range map[string]float64{"x": sw*fit*scale/w - 1, "y": sh*fit*scale/h - 1} {
		value, ok := tf[axis].(float64)
		if !ok || bound < -1e-8 || math.Abs(value) <= bound+1e-8 {
			continue
		}
		if out == nil {
			out = maps.Clone(tf)
		}
		out[axis] = math.Copysign(math.Floor((bound+1e-8)*100)/100, value)
	}
	if out == nil {
		return nil, ""
	}
	label := fmt.Sprintf("缩放 %g%%", math.Round(scale*10000)/100)
	for _, axis := range []string{"x", "y"} {
		if v, ok := out[axis].(float64); ok {
			label += fmt.Sprintf("、位置 %s %g", strings.ToUpper(axis), math.Round(v*10000)/100)
		}
	}
	return out, label
}
