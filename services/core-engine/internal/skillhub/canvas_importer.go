package skillhub

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// BuildCanvasImportPayload materializes a Skill or Workflow SOP into a ready-to-drop set of
// Yingce infinite canvas nodes and edges translated by (anchorX, anchorY) with globally unique IDs.
//
// If the Skill already declares CanvasNodes, its topology is preserved with fresh unique node/edge IDs,
// coordinate translation (+anchorX, +anchorY), remapped Storyboard first/last frame references, and
// strict separation between SelectedModel (选用模型) and OutputModel/ProducedModel (产出模型).
//
// If the Skill is a free-uploaded plain-text Skill/SOP without CanvasNodes, an executable Yingce
// canvas pipeline is automatically synthesized so every Skill can be imported and run in one click.
func (s *Service) BuildCanvasImportPayload(skillID, targetRoomID string, anchorX, anchorY float64) (*CanvasImportPayload, error) {
	id := strings.TrimSpace(skillID)
	if id == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "skillId 不能为空", nil)
	}
	roomID := strings.TrimSpace(targetRoomID)
	if roomID == "" {
		roomID = "default"
	}

	s.mu.RLock()
	skill, ok := s.skills[id]
	if !ok {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"skillId": id})
	}
	snapshot := cloneSkillItem(skill)
	s.mu.RUnlock()

	return buildCanvasPayloadFromSkill(snapshot, roomID, anchorX, anchorY, s.now()), nil
}

// ImportSkillToCanvas builds the canvas import payload, injects nodes & edges into the target
// Yingce collaboration room via onImport (or the Service default callback), and increments ImportsCount.
func (s *Service) ImportSkillToCanvas(actor Actor, req CanvasImportRequest, onImport OnImportToRoomFunc) (*CanvasImportPayload, error) {
	id := strings.TrimSpace(req.SkillID)
	if id == "" {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "skillId 不能为空", nil)
	}
	roomID := strings.TrimSpace(req.TargetRoomID)
	if roomID == "" {
		roomID = "default"
	}
	// 和详情接口同一套权限：别人的本地私存技能不能借「入画布」读到。
	if _, err := s.GetSkill(actor, id); err != nil {
		return nil, err
	}

	s.mu.RLock()
	skill, ok := s.skills[id]
	if !ok {
		s.mu.RUnlock()
		return nil, newSkillError(http.StatusNotFound, ErrCodeNotFound, "指定的 Skill 或流程规范不存在", map[string]string{"skillId": id})
	}
	snapshot := cloneSkillItem(skill)
	defaultCallback := s.onImportToRoom
	s.mu.RUnlock()

	// Cloud-core skills may only be invoked by authenticated users via controlled cloud canvas import.
	if snapshot.Visibility == VisibilityPaidCloudOnly && !actor.LoggedIn {
		return nil, newSkillError(http.StatusUnauthorized, ErrCodeUnauthorized, "云端核心受控规范需登录后方可在花花画布中受控调用", nil)
	}

	if req.RecordOnly {
		payload := &CanvasImportPayload{SkillID: snapshot.ID, SkillName: snapshot.Name, SkillKind: snapshot.Kind, NodeIDMap: map[string]string{}, Nodes: []CanvasImportNode{}, Edges: []CanvasImportEdge{}, ImportedAt: s.now()}
		s.mu.Lock()
		defer s.mu.Unlock()
		if cur, exists := s.skills[id]; exists {
			cur.ImportsCount++
			payload.ImportsCount = cur.ImportsCount
			_ = s.persistLocked()
		}
		return payload, nil
	}

	payload := buildCanvasPayloadFromSkill(snapshot, roomID, req.AnchorX, req.AnchorY, s.now())
	updatedBy := actor.DisplayName()
	for i := range payload.Nodes {
		payload.Nodes[i].UpdatedBy = updatedBy
	}

	cb := onImport
	if cb == nil {
		cb = defaultCallback
	}
	if cb != nil {
		nodesCopy := cloneImportNodes(payload.Nodes)
		edgesCopy := cloneImportEdges(payload.Edges)
		if err := cb(roomID, actor.UserID, nodesCopy, edgesCopy); err != nil {
			return nil, newSkillError(http.StatusBadGateway, ErrCodeImportFailed, fmt.Sprintf("写入花花画布房间失败: %v", err), map[string]string{
				"skillId":      id,
				"targetRoomId": roomID,
			})
		}
		payload.ImportedToRoom = true
	}

	// Also sync eligible Skill packages to native YingceCanvas\data\skill-packages\<slug>\<md5>.zip
	wantSync := req.SyncYingce == nil || *req.SyncYingce
	if wantSync && (snapshot.Visibility != VisibilityPaidCloudOnly || actor.IsAdmin()) {
		if syncRes, syncErr := s.writeSkillPackageToYingceDirs(snapshot); syncErr == nil && syncRes != nil {
			payload.SyncedToYingce = true
			payload.YingcePackagePath = syncRes.PackagePath
			payload.YingceSyncedPaths = syncRes.SyncedPaths
		} else if syncErr != nil {
			payload.YingceSyncWarning = syncErr.Error()
		}
	}

	s.mu.Lock()
	if cur, exists := s.skills[id]; exists {
		cur.ImportsCount++
		payload.ImportsCount = cur.ImportsCount
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	return payload, nil
}

func buildCanvasPayloadFromSkill(skill *SkillItem, targetRoomID string, anchorX, anchorY float64, now time.Time) *CanvasImportPayload {
	payload := &CanvasImportPayload{
		SkillID:          skill.ID,
		SkillName:        skill.Name,
		SkillKind:        skill.Kind,
		TargetRoomID:     targetRoomID,
		AnchorX:          anchorX,
		AnchorY:          anchorY,
		MediaInfoVisible: true,
		NodeIDMap:        make(map[string]string),
		Nodes:            make([]CanvasImportNode, 0),
		Edges:            make([]CanvasImportEdge, 0),
		ImportedAt:       now,
	}

	if len(skill.CanvasNodes) > 0 {
		materializeTemplateGraph(skill, anchorX, anchorY, payload)
		return payload
	}

	payload.AutoSynthesized = true
	if len(skill.SOPSteps) > 0 {
		synthesizeFromSOPSteps(skill, anchorX, anchorY, payload)
	} else {
		synthesizeFromPlainTextSkill(skill, anchorX, anchorY, payload)
	}
	return payload
}

// materializeTemplateGraph instantiates explicit template nodes & edges with unique IDs and offset translation.
func materializeTemplateGraph(skill *SkillItem, anchorX, anchorY float64, out *CanvasImportPayload) {
	tplKeys := make([]string, len(skill.CanvasNodes))
	for i, tpl := range skill.CanvasNodes {
		tplKey := strings.TrimSpace(tpl.ID)
		if tplKey == "" {
			tplKey = fmt.Sprintf("tpl_%d", i+1)
		}
		// Handle duplicate template IDs safely if any exist in external uploads.
		if _, exists := out.NodeIDMap[tplKey]; exists {
			tplKey = fmt.Sprintf("%s_%d", tplKey, i+1)
		}
		newID := "yc_node_" + randHex(8)
		tplKeys[i] = tplKey
		out.NodeIDMap[tplKey] = newID
	}

	for i, tpl := range skill.CanvasNodes {
		tplKey := tplKeys[i]
		newID := out.NodeIDMap[tplKey]

		kind := normalizeCanvasNodeKind(tpl.Kind)
		title := strings.TrimSpace(tpl.Title)
		if title == "" {
			title = fmt.Sprintf("%s · 节点 %d", skill.Name, i+1)
		}

		// Strictly separate SelectedModel (选用模型) vs OutputModel/ProducedModel (产出模型).
		// NEVER copy SelectedModel into OutputModel!
		selectedModel := strings.TrimSpace(tpl.SelectedModel)
		outputModel := strings.TrimSpace(tpl.OutputModel)
		if outputModel == "" {
			outputModel = strings.TrimSpace(tpl.ProducedModel)
		}

		status := normalizeImportNodeStatus(tpl.Status)

		var metaCopy *MediaMeta
		if tpl.MediaMeta != nil {
			cp := *tpl.MediaMeta
			metaCopy = &cp
		}

		var sbCopy *StoryboardSpec
		if tpl.Storyboard != nil {
			cp := *tpl.Storyboard
			if cp.FirstFrameNodeID != "" {
				if mapped, ok := out.NodeIDMap[cp.FirstFrameNodeID]; ok {
					cp.FirstFrameNodeID = mapped
				}
			}
			if cp.LastFrameNodeID != "" {
				if mapped, ok := out.NodeIDMap[cp.LastFrameNodeID]; ok {
					cp.LastFrameNodeID = mapped
				}
			}
			sbCopy = &cp
		}

		out.Nodes = append(out.Nodes, CanvasImportNode{
			ID:                   newID,
			Kind:                 kind,
			Title:                title,
			Prompt:               tpl.Prompt,
			SelectedModel:        selectedModel,
			SelectedChannelID:    strings.TrimSpace(tpl.SelectedChannelID),
			OutputModel:          outputModel,
			ProducedModel:        outputModel,
			MediaURL:             strings.TrimSpace(tpl.MediaURL),
			TextContent:          tpl.TextContent,
			MediaMeta:            metaCopy,
			Storyboard:           sbCopy,
			X:                    tpl.X + anchorX,
			Y:                    tpl.Y + anchorY,
			Status:               status,
			SourceSkillID:        skill.ID,
			SourceTemplateNodeID: tplKey,
		})
	}

	for _, edge := range skill.CanvasEdges {
		fromNew, okFrom := out.NodeIDMap[strings.TrimSpace(edge.FromID)]
		toNew, okTo := out.NodeIDMap[strings.TrimSpace(edge.ToID)]
		if !okFrom || !okTo || fromNew == toNew {
			continue
		}
		out.Edges = append(out.Edges, CanvasImportEdge{
			ID:     "yc_edge_" + randHex(8),
			FromID: fromNew,
			ToID:   toNew,
			Label:  strings.TrimSpace(edge.Label),
		})
	}
}

// synthesizeFromSOPSteps converts a plain SOP checklist (no explicit CanvasNodes) into an executable
// multi-node Yingce infinite canvas chain with tidy grid coordinates and sequential edges.
func synthesizeFromSOPSteps(skill *SkillItem, anchorX, anchorY float64, out *CanvasImportPayload) {
	const (
		colSpacing = 360.0
		rowSpacing = 260.0
		maxCols    = 4
	)

	// Node 0: SOP Input / Project Brief anchor
	inputID := "yc_node_" + randHex(8)
	out.NodeIDMap["auto_sop_input"] = inputID
	out.Nodes = append(out.Nodes, CanvasImportNode{
		ID:                   inputID,
		Kind:                 "script",
		Title:                fmt.Sprintf("规范输入 · %s", skill.Name),
		Prompt:               fmt.Sprintf("依据《%s》填写项目原始剧本、参考图或业务输入参数。", skill.Name),
		SelectedModel:        "deepseek-r1",
		OutputModel:          "",
		ProducedModel:        "",
		TextContent:          fmt.Sprintf("【用途】%s\n\n【使用方法】\n%s", skill.Purpose, truncateRunes(skill.UsageGuide, 1200)),
		X:                    anchorX,
		Y:                    anchorY,
		Status:               "idle",
		SourceSkillID:        skill.ID,
		SourceTemplateNodeID: "auto_sop_input",
	})

	prevID := inputID
	prevLabel := "原始需求与素材输入"

	for i, step := range skill.SOPSteps {
		stepNo := step.StepNo
		if stepNo <= 0 {
			stepNo = i + 1
		}
		tplKey := fmt.Sprintf("auto_sop_step_%d", stepNo)
		nodeID := "yc_node_" + randHex(8)
		out.NodeIDMap[tplKey] = nodeID

		gridIdx := i + 1
		col := gridIdx % maxCols
		row := gridIdx / maxCols

		kind := inferNodeKindFromText(step.Title+" "+step.ActionDetail+" "+step.OutputSpec+" "+step.RecommendedModel, skill.Category)
		model := strings.TrimSpace(step.RecommendedModel)
		if model == "" {
			model = defaultModelForCanvasKind(kind)
		}

		var pb strings.Builder
		pb.WriteString(fmt.Sprintf("【SOP Step %d · %s】\n", stepNo, strings.TrimSpace(step.Title)))
		if r := strings.TrimSpace(step.Role); r != "" {
			pb.WriteString("执行角色: " + r + "\n")
		}
		if in := strings.TrimSpace(step.InputSpec); in != "" {
			pb.WriteString("输入规范: " + in + "\n")
		}
		if act := strings.TrimSpace(step.ActionDetail); act != "" {
			pb.WriteString("制作细则: " + act + "\n")
		}
		if outSpec := strings.TrimSpace(step.OutputSpec); outSpec != "" {
			pb.WriteString("期望输出: " + outSpec + "\n")
		}
		if gate := strings.TrimSpace(step.QualityGate); gate != "" {
			pb.WriteString("质检门禁: " + gate + "\n")
		}
		if i == 0 && strings.TrimSpace(skill.PromptTemplate) != "" {
			pb.WriteString("\n【核心提示词模板】\n" + strings.TrimSpace(skill.PromptTemplate))
		}

		node := CanvasImportNode{
			ID:                   nodeID,
			Kind:                 kind,
			Title:                fmt.Sprintf("Step %d · %s", stepNo, defaultString(step.Title, fmt.Sprintf("工序 %d", stepNo))),
			Prompt:               pb.String(),
			SelectedModel:        model,
			OutputModel:          "",
			ProducedModel:        "",
			MediaMeta:            defaultMediaMetaForKind(kind),
			Storyboard:           defaultStoryboardForKind(kind),
			X:                    anchorX + float64(col)*colSpacing,
			Y:                    anchorY + float64(row)*rowSpacing,
			Status:               "idle",
			SourceSkillID:        skill.ID,
			SourceTemplateNodeID: tplKey,
		}
		out.Nodes = append(out.Nodes, node)

		out.Edges = append(out.Edges, CanvasImportEdge{
			ID:     "yc_edge_" + randHex(8),
			FromID: prevID,
			ToID:   nodeID,
			Label:  prevLabel,
		})

		prevID = nodeID
		prevLabel = truncateRunes(defaultString(step.OutputSpec, fmt.Sprintf("Step %d 产物交接", stepNo)), 36)
	}
}

// synthesizeFromPlainTextSkill builds a ready-to-run 3-node standard Yingce pipeline:
// [1. 输入/剧本节点] -> [2. Skill 提示词/规则处理节点] -> [3. 模型生成产出节点]
func synthesizeFromPlainTextSkill(skill *SkillItem, anchorX, anchorY float64, out *CanvasImportPayload) {
	inputID := "yc_node_" + randHex(8)
	processID := "yc_node_" + randHex(8)
	outputID := "yc_node_" + randHex(8)

	out.NodeIDMap["auto_input"] = inputID
	out.NodeIDMap["auto_processor"] = processID
	out.NodeIDMap["auto_output"] = outputID

	outputKind := inferTargetOutputKind(skill)
	outputModel := defaultModelForCanvasKind(outputKind)
	processorKind := "storyboard"
	if outputKind == "audio" || outputKind == "script" {
		processorKind = "script"
	}

	rulePrompt := strings.TrimSpace(skill.PromptTemplate)
	if rulePrompt == "" {
		rulePrompt = fmt.Sprintf("请严格遵循 Skill《%s》的方法规范执行任务：\n\n【核心用途】\n%s\n\n【执行细则】\n%s",
			skill.Name, skill.Purpose, truncateRunes(skill.UsageGuide, 1600))
	}

	// 1. Input / Script Node
	out.Nodes = append(out.Nodes, CanvasImportNode{
		ID:                   inputID,
		Kind:                 "script",
		Title:                fmt.Sprintf("输入/剧本节点 · %s", skill.Name),
		Prompt:               "请输入原始剧情大纲、人物设定、分镜需求或参考素材说明。",
		SelectedModel:        "deepseek-r1",
		OutputModel:          "",
		ProducedModel:        "",
		TextContent:          fmt.Sprintf("Skill: %s\n用途: %s\n\n使用指南:\n%s", skill.Name, skill.Purpose, truncateRunes(skill.UsageGuide, 1200)),
		X:                    anchorX,
		Y:                    anchorY,
		Status:               "idle",
		SourceSkillID:        skill.ID,
		SourceTemplateNodeID: "auto_input",
	})

	// 2. Skill Prompt / Rule Processor Node
	out.Nodes = append(out.Nodes, CanvasImportNode{
		ID:                   processID,
		Kind:                 processorKind,
		Title:                fmt.Sprintf("Skill 提示词/规则处理 · %s", skill.Name),
		Prompt:               rulePrompt,
		SelectedModel:        "deepseek-r1",
		OutputModel:          "",
		ProducedModel:        "",
		Storyboard:           defaultStoryboardForKind(processorKind),
		X:                    anchorX + 360,
		Y:                    anchorY,
		Status:               "idle",
		SourceSkillID:        skill.ID,
		SourceTemplateNodeID: "auto_processor",
	})

	// 3. Model Generation Output Node
	out.Nodes = append(out.Nodes, CanvasImportNode{
		ID:                   outputID,
		Kind:                 outputKind,
		Title:                fmt.Sprintf("模型生成产出 · %s", skill.Name),
		Prompt:               fmt.Sprintf("承接上游 Skill《%s》结构化提示词，生成最终高质量交付成果。", skill.Name),
		SelectedModel:        outputModel,
		OutputModel:          "",
		ProducedModel:        "",
		MediaMeta:            defaultMediaMetaForKind(outputKind),
		X:                    anchorX + 720,
		Y:                    anchorY,
		Status:               "idle",
		SourceSkillID:        skill.ID,
		SourceTemplateNodeID: "auto_output",
	})

	out.Edges = append(out.Edges,
		CanvasImportEdge{
			ID:     "yc_edge_" + randHex(8),
			FromID: inputID,
			ToID:   processID,
			Label:  "原始需求输入",
		},
		CanvasImportEdge{
			ID:     "yc_edge_" + randHex(8),
			FromID: processID,
			ToID:   outputID,
			Label:  "Skill 规则与提示词注入",
		},
	)
}

func inferTargetOutputKind(skill *SkillItem) string {
	switch strings.TrimSpace(skill.Category) {
	case "打戏提示词", "海外漫剧规范":
		return "video"
	case "角色一致性":
		return "character"
	}
	combined := strings.ToLower(skill.Name + " " + skill.Purpose + " " + strings.Join(skill.Tags, " "))
	if kind := inferNodeKindOnly(combined); kind != "" {
		return kind
	}
	if kind := inferNodeKindOnly(strings.ToLower(skill.Category)); kind != "" {
		return kind
	}
	return "video"
}

func inferNodeKindFromText(text, category string) string {
	if kind := inferNodeKindOnly(strings.ToLower(text)); kind != "" {
		return kind
	}
	if kind := inferNodeKindOnly(strings.ToLower(category)); kind != "" {
		return kind
	}
	return "script"
}

func inferNodeKindOnly(lower string) string {
	switch {
	case containsAny(lower, "配音", "配乐", "tts", "bgm", "音效", "克隆音色", "audio", "voice", "sound", "cosyvoice", "suno", "wav"):
		return "audio"
	case containsAny(lower, "三视图", "定妆", "人设", "character", "人物一致性", "角色一致性"):
		return "character"
	case containsAny(lower, "场景", "环境", "空镜", "scene", "光影空间"):
		return "scene"
	case containsAny(lower, "视频", "打戏", "seedance", "成片", "动效", "粗剪", "生视频", "video", "clip", "motion", "mp4"):
		return "video"
	case containsAny(lower, "封面", "首帧", "尾帧", "海报", "生图", "关键帧", "九宫格", "image", "flux", "midjourney", "png"):
		return "image"
	case containsAny(lower, "分镜", "storyboard", "831", "景别", "运镜"):
		return "storyboard"
	case containsAny(lower, "剧本", "台词", "对白", "大纲", "脚本", "字幕", "srt", "script", "deepseek"):
		return "script"
	default:
		return ""
	}
}

func defaultModelForCanvasKind(kind string) string {
	switch kind {
	case "video":
		return "seedance-2.0"
	case "image", "character", "scene":
		return "flux-pro-1.1"
	case "audio":
		return "cosyvoice-v2"
	case "storyboard":
		return "deepseek-r1"
	default:
		return "deepseek-r1"
	}
}

func defaultMediaMetaForKind(kind string) *MediaMeta {
	switch kind {
	case "video":
		return &MediaMeta{Width: 1080, Height: 1920, DurationSec: 10, MIMEType: "video/mp4", Format: "mp4"}
	case "image", "character", "scene":
		return &MediaMeta{Width: 1080, Height: 1920, MIMEType: "image/png", Format: "png"}
	case "audio":
		return &MediaMeta{DurationSec: 15, MIMEType: "audio/wav", Format: "wav"}
	default:
		return nil
	}
}

func defaultStoryboardForKind(kind string) *StoryboardSpec {
	if kind != "storyboard" {
		return nil
	}
	return &StoryboardSpec{
		CameraMotion: "推镜头",
		ShotSize:     "中景",
		DurationSec:  5,
		AspectRatio:  "9:16",
	}
}

func normalizeCanvasNodeKind(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if ValidCanvasNodeKinds[k] {
		return k
	}
	return "script"
}

func normalizeImportNodeStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ready", "failed":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "idle"
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

func cloneImportNodes(in []CanvasImportNode) []CanvasImportNode {
	out := make([]CanvasImportNode, len(in))
	for i, n := range in {
		cp := n
		if n.MediaMeta != nil {
			m := *n.MediaMeta
			cp.MediaMeta = &m
		}
		if n.Storyboard != nil {
			sb := *n.Storyboard
			cp.Storyboard = &sb
		}
		out[i] = cp
	}
	return out
}

func cloneImportEdges(in []CanvasImportEdge) []CanvasImportEdge {
	out := make([]CanvasImportEdge, len(in))
	copy(out, in)
	return out
}
