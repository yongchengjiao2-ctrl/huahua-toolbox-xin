package cut

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
)

func designSoundTool() mcpTool {
	return mcpTool{Name: "design_sound", Title: "本地全自动声音设计", Description: "按分镜、字幕、已有镜头分析及音效标记匹配动作音效，按情绪与切镜密度分段作曲，已有配乐受保护。默认仅预览，不导出，不调用云端。先展示方案供用户确认，再用相同选区、previewId 和 confirm=true 应用已匹配项；可整组撤销。", InputSchema: obj(map[string]any{
		"projectId": projectIDProp, "startUs": intg("选区起点，微秒"), "endUs": intg("选区终点，默认整片"), "includeMusic": boo("自动分段配乐，默认开启"), "confirm": boo("仅在用户确认预览后设为 true"), "previewId": str("上次预览编号")}),
		run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
			a, err := decode[struct {
				ProjectID, PreviewID string
				StartUs, EndUs       int64
				IncludeMusic         *bool
				Confirm              bool
			}](args)
			if err != nil {
				return nil, err
			}
			p, err := e.GetProject(firstNonEmpty(a.ProjectID, e.Active()))
			if err != nil {
				return nil, err
			}
			req := autoSoundRequest{ProjectID: p.ID, Mode: "local", StartUs: a.StartUs, EndUs: a.EndUs, IncludeMusic: a.IncludeMusic == nil || *a.IncludeMusic}
			plan, err := e.planAutoSound(ctx, p, req)
			if err != nil {
				return nil, err
			}
			plan["projectId"] = p.ID
			plan["previewId"] = fmt.Sprintf("%x", sha256.Sum256(mustJSON([]any{req, plan})))
			events := plan["events"].([]autoSoundEvent)
			ready := make([]autoSoundEvent, 0, len(events))
			for _, v := range events {
				if v.Score != nil || v.LibraryID != "" || v.MediaID != "" {
					ready = append(ready, v)
				}
			}
			plan["matched"] = len(ready)
			if !a.Confirm {
				return plan, nil
			}
			if a.PreviewID != plan["previewId"] {
				return nil, errors.New("声音设计方案已变化或缺少预览编号，请重新预览并确认")
			}
			if len(ready) == 0 {
				return nil, errors.New("没有已匹配的声音，请检查音效库或补充动作标记")
			}
			ops, placed, err := e.stageAutoSounds(ctx, p, ready)
			if err != nil {
				return nil, err
			}
			j, err := e.startMCP(p.ID, Actor{Kind: "mcp", Name: client}, autoSoundLabel, ops, p, placed)
			if err != nil {
				return nil, err
			}
			return e.answerJob(ctx, j, false, func(j *mcpJob) map[string]any {
				return map[string]any{"projectId": j.project.ID, "rev": j.project.Rev, "placed": len(ready), "unmatched": len(events) - len(ready), "warnings": plan["warnings"]}
			})
		}}
}
