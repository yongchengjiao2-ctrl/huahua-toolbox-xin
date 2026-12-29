package cut

import (
	"context"
	"errors"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// Bind every suggestion to the approved revision and local media. Never interpret
// a model string as a file, operation name or patch.
func (e *Engine) applyAgent(ctx context.Context, out cutjob.Output) error {
	p, err := e.GetProject(out.Project)
	if err != nil || out.Task == "" || out.Project == "" || out.Result.Edit == nil {
		return errChanged
	}
	digest := cutjob.Hash(out)
	if seen := p.AppliedTasks[out.Task]; seen != "" {
		if seen == digest {
			return nil
		}
		return errChanged
	}
	if p.Rev != out.Rev {
		return errChanged
	}
	in, err := e.publishedInput(ctx, p, []string{"cut.agent"})
	if err != nil || !out.Result.Edit.Valid(in, "cut.agent") {
		return errChanged
	}
	ops, err := dialogOps(p, *out.Result.Edit)
	if err != nil {
		return err
	}
	_, _, err = e.streamEdits(ctx, p, Actor{Kind: "ai", Name: "对话改片"}, "对话改片", ops, out.Task, digest)
	return err
}

// Translate validated actions to native operations in one place for both
// earlier task receipts and new user-confirmed dialog previews.
func dialogOps(p *Project, edit cutjob.Edit) ([]Op, error) {
	a := edit.Actions
	if len(a) == 0 {
		a = []cutjob.Action{{Kind: "trim", ClipID: edit.ClipID, At: edit.To}}
	}
	ops := make([]Op, 0, len(a))
	for _, s := range a {
		_, _, c := p.FindClip(s.ClipID)
		patch := func(k string, v any) Op {
			return mustOp("set_clip", map[string]any{"clipId": s.ClipID, "patch": map[string]any{k: v}})
		}
		var op Op
		switch s.Kind {
		case "trim":
			op = mustOp("trim_clip", map[string]any{"clipId": s.ClipID, "side": "right", "toUs": s.At})
		case "split":
			op = mustOp("split_clip", map[string]any{"clipId": s.ClipID, "atUs": s.At})
		case "move":
			op = mustOp("move_clip", map[string]any{"clipId": s.ClipID, "startUs": s.At})
		case "delete":
			op = mustOp("delete_clips", map[string]any{"clipIds": []string{s.ClipID}, "ripple": false})
		case "subtitle":
			if c == nil || (c.Kind != "text" && c.Kind != "caption") {
				return nil, errors.New("请选择已有字幕或文本片段")
			}
			op = patch("text", s.Text)
		case "volume":
			if c == nil || (c.Kind != "audio" && c.Kind != "video") {
				return nil, errors.New("请选择音频或视频片段")
			}
			op = patch("volume", *s.Volume)
		case "caption":
			op = mustOp("set_captions", map[string]any{"replace": false, "cues": []any{map[string]any{"text": s.Text, "startUs": s.At, "durationUs": s.Duration}}})
		case "music", "sfx":
			op = mustOp("add_clip", map[string]any{"mediaId": s.MediaID, "startUs": s.At, "durationUs": s.Duration})
		case "transition":
			if c == nil || (c.Kind != "video" && c.Kind != "image") {
				return nil, errors.New("请选择视频或图片片段")
			}
			op = patch("transitionIn", map[string]any{"kind": s.Transition, "durationUs": s.Duration})
		default:
			return nil, errChanged
		}
		ops = append(ops, op)
	}
	return ops, nil
}
