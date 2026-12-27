package yingce

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ===== HC-13：演练网关的画布 Agent =====
//
// 画布 Agent 每一步都带 tools 请求 /v1/chat/completions。演练网关原来不看 tools，只回一句回声，
// 无外网时 Agent 永远不会动手。这里按最近一条用户消息的关键词走固定的两三步剧本：
// 需要时先读画布，再调用一个工具，最后用工具的真实回执收尾。每个工具每轮最多调一次，不会循环。
// 只在 local_synth 渠道生效，真实上游原样透传。

type rehearsalToolCall struct {
	Name string
	Args map[string]any
}

type rehearsalAgentTurn struct {
	prompt  string            // 本轮用户消息
	images  int               // 本轮用户消息带的图片数
	called  map[string]bool   // 本轮已经调用过的工具
	results map[string]string // 工具名 -> 回执正文
	last    string            // 最近一次调用的工具
	focus   []string          // 画布目录里的节点 ID（按目录顺序）
	tools   map[string]bool   // 本步开放的工具
	resumed string            // 引擎代发的续跑提示（非空时本步只收尾）
}

func rehearsalMessageText(content any) (string, int) {
	switch value := content.(type) {
	case string:
		return value, 0
	case []any:
		var text []string
		images := 0
		for _, item := range value {
			part, _ := item.(map[string]any)
			if s, ok := part["text"].(string); ok {
				text = append(text, s)
			} else if t, _ := part["type"].(string); strings.Contains(t, "image") {
				images++
			}
		}
		return strings.Join(text, "\n"), images
	}
	return "", 0
}

func parseRehearsalAgentTurn(payload map[string]any) (*rehearsalAgentTurn, bool) {
	tools, _ := payload["tools"].([]any)
	if len(tools) == 0 {
		return nil, false
	}
	turn := &rehearsalAgentTurn{called: map[string]bool{}, results: map[string]string{}, tools: map[string]bool{}}
	for _, item := range tools {
		tool, _ := item.(map[string]any)
		fn, _ := tool["function"].(map[string]any)
		if name, _ := fn["name"].(string); name != "" {
			turn.tools[name] = true
		}
	}
	msgs, _ := payload["messages"].([]any)
	callNames := map[string]string{}
	for _, item := range msgs {
		msg, _ := item.(map[string]any)
		role, _ := msg["role"].(string)
		text, images := rehearsalMessageText(msg["content"])
		switch role {
		case "user":
			if strings.HasPrefix(text, "本轮画布目录") {
				turn.focus = nil
				for _, m := range rehearsalNodeIDRe.FindAllStringSubmatch(text, -1) {
					turn.focus = append(turn.focus, m[1])
				}
			}
			if strings.HasPrefix(text, "上一步 canvas_inspect_image") {
				turn.images += images // 看图工具的画面由引擎以用户消息补发，仍属于本轮原来的要求
				continue
			}
			turn.resumed = rehearsalResumed(text)
			if turn.resumed != "" {
				continue // 审批恢复、待办催办等由引擎代发的续跑提示：不是用户的新要求，直接按回执收尾
			}
			turn.prompt, turn.images = text, images
			turn.called, turn.results, turn.last = map[string]bool{}, map[string]string{}, ""
		case "assistant":
			calls, _ := msg["tool_calls"].([]any)
			for _, c := range calls {
				call, _ := c.(map[string]any)
				fn, _ := call["function"].(map[string]any)
				name, _ := fn["name"].(string)
				id, _ := call["id"].(string)
				callNames[id] = name
				turn.called[name], turn.last = true, name
			}
		case "tool":
			id, _ := msg["tool_call_id"].(string)
			turn.results[callNames[id]] = text
		}
	}
	return turn, true
}

var (
	rehearsalNodeIDRe   = regexp.MustCompile(`"id":"([^"]+)"`)
	rehearsalSnapshotRe = regexp.MustCompile(`"(?:canvasSnapshotHash|snapshotHash)":"([0-9a-f]{16,})"`)
	rehearsalQuotedRe   = regexp.MustCompile(`[「“"]([^」”"]{1,200})[」”"]`)
	rehearsalMentionRe  = regexp.MustCompile(`@\[[^\]]*\]`)
)

func rehearsalResumed(text string) string {
	for _, prefix := range []string{"用户已批准", "用户拒绝", "用户已拒绝", "【运行状态】"} {
		if strings.HasPrefix(text, prefix) {
			return text
		}
	}
	return ""
}

func containsAny(text string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func (t *rehearsalAgentTurn) quoted(fallback string) string {
	if m := rehearsalQuotedRe.FindStringSubmatch(t.prompt); m != nil {
		return m[1]
	}
	return fallback
}

// call 在工具开放且本轮没调过时返回一次调用。
func (t *rehearsalAgentTurn) call(name string, args map[string]any) *rehearsalToolCall {
	if !t.tools[name] || t.called[name] {
		return nil
	}
	return &rehearsalToolCall{Name: name, Args: args}
}

// snapshot 取本轮读到的画布版本；没有就先读一次画布。
func (t *rehearsalAgentTurn) snapshot() (string, *rehearsalToolCall) {
	if m := rehearsalSnapshotRe.FindStringSubmatch(t.results["canvas_get_state"]); m != nil {
		return m[1], nil
	}
	return "", t.call("canvas_get_state", map[string]any{})
}

// next 决定这一步调哪个工具；返回 nil 表示直接回复。
func (t *rehearsalAgentTurn) next() *rehearsalToolCall {
	if t.resumed != "" {
		return nil
	}
	text := rehearsalMentionRe.ReplaceAllString(t.prompt, "")
	switch {
	case containsAny(text, "记住", "记一下"):
		return t.call("memory_update", map[string]any{"reason": "用户要求记住", "operations": []any{
			map[string]any{"action": "add", "section": "user", "text": truncateRunes(t.quoted(strings.TrimSpace(text)), 200)},
		}})
	case containsAny(text, "先问我", "让我选", "给我选项"):
		return t.call("ask_user", map[string]any{"question": "这一版想用哪种画面风格？", "options": []any{
			map[string]any{"label": "写实电影感", "detail": "自然光、浅景深", "recommended": true},
			map[string]any{"label": "国风水墨", "detail": "留白、淡彩"},
		}})
	case containsAny(text, "任务清单", "列计划", "列个计划"):
		return t.call("plan_update", map[string]any{"items": []any{
			map[string]any{"id": "1", "title": "读取画布现状", "status": "done"},
			map[string]any{"id": "2", "title": "整理故事梗概", "status": "doing"},
			map[string]any{"id": "3", "title": "生成关键帧", "status": "pending"},
		}})
	case containsAny(text, "世界引擎", "预演台"):
		// 与真实 Agent 相同的顺序：先看图，再读场景目录取画布版本，最后建场景。
		if len(t.focus) > 0 {
			if look := t.call("canvas_inspect_image", map[string]any{"nodeIds": t.focus[len(t.focus)-1:], "purpose": "复现构图"}); look != nil && t.images == 0 {
				return look
			}
		}
		if read := t.call("previs_scene_read", map[string]any{}); read != nil {
			return read
		}
		m := rehearsalSnapshotRe.FindStringSubmatch(t.results["previs_scene_read"])
		if m == nil {
			return nil
		}
		return t.call("previs_scene_create", map[string]any{"canvasSnapshotHash": m[1], "sceneId": "agent-scene-" + randHex(4), "title": "按图生成的场景", "templateId": "empty"})
	case containsAny(text, "看图", "看看这张图", "图里有什么") && len(t.focus) > 0:
		return t.call("canvas_inspect_image", map[string]any{"nodeIds": t.focus[len(t.focus)-1:], "purpose": "描述画面内容"})
	case containsAny(text, "查技能", "找技能"):
		return t.call("skill_search", map[string]any{"keyword": t.quoted("分镜"), "limit": 5})
	case containsAny(text, "新建一张画布", "新建画布"):
		return t.call("workspace_canvas_create", map[string]any{"title": t.quoted("Agent 新建的画布"), "open": false})
	case containsAny(text, "整理", "排列", "对齐"):
		hash, read := t.snapshot()
		if hash == "" {
			return read
		}
		return t.call("canvas_arrange_nodes", map[string]any{"snapshotHash": hash})
	case containsAny(text, "分镜表", "分镜脚本"):
		hash, read := t.snapshot()
		if hash == "" {
			return read
		}
		return t.call("canvas_create_storyboard", map[string]any{"snapshotHash": hash, "nodeId": "agent-board-" + randHex(4), "title": t.quoted("演练分镜"), "rows": []any{
			map[string]any{"durationSeconds": 4, "plotDescription": "城门前，晨光照在脸上", "shotSize": "中景"},
			map[string]any{"durationSeconds": 4, "plotDescription": "回头望向城楼", "shotSize": "近景"},
		}})
	case containsAny(text, "生成", "画一张", "出图") && containsAny(text, "图", "视频"):
		mode := "image"
		if strings.Contains(text, "视频") {
			mode = "video"
		}
		if read := t.call("model_list", map[string]any{"mode": mode, "referenceNodeIds": []any{}}); read != nil {
			return read
		}
		args := map[string]any{"mode": mode, "prompt": t.quoted(truncateRunes(strings.TrimSpace(text), 300)), "referenceNodeIds": []any{}, "title": "Agent 生成"}
		for key, value := range rehearsalFirstSelection(t.results["model_list"]) {
			args[key] = value
		}
		return t.call("generate_media", args)
	case containsAny(text, "便签", "文本节点", "记到画布", "写到画布", "放到画布"):
		hash, read := t.snapshot()
		if hash == "" {
			return read
		}
		return t.call("canvas_apply_ops", map[string]any{"snapshotHash": hash, "ops": []any{
			map[string]any{"type": "add_node", "id": "agent-note-" + randHex(4), "nodeType": "text", "title": "Agent 便签", "content": t.quoted("由花花画布 Agent 写入（演练）")},
		}})
	case containsAny(text, "画布上有什么", "看看画布", "读一下画布"):
		return t.call("canvas_get_state", map[string]any{})
	}
	return nil
}

// rehearsalFirstSelection 取 model_list 回执里第一个候选的 selection，原样传给 generate_media。
func rehearsalFirstSelection(raw string) map[string]any {
	var doc any
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return nil
	}
	var find func(value any) map[string]any
	find = func(value any) map[string]any {
		switch v := value.(type) {
		case map[string]any:
			if selection, ok := v["selection"].(map[string]any); ok {
				return selection
			}
			for _, key := range []string{"models", "items", "options", "data", "result"} {
				if found := find(v[key]); found != nil {
					return found
				}
			}
		case []any:
			for _, item := range v {
				if found := find(item); found != nil {
					return found
				}
			}
		}
		return nil
	}
	out := map[string]any{}
	for key, value := range find(doc) {
		if s, ok := value.(string); ok && s != "" && (key == "logicalModelId" || key == "channelId" || key == "channelModelKey") {
			out[key] = s
		}
	}
	return out
}

func (t *rehearsalAgentTurn) reply(model string) string {
	head := "【演练回复 · " + model + "】"
	switch {
	case t.resumed != "" && strings.HasPrefix(t.resumed, "【运行状态】"):
		return head + "本轮处理完毕，剩下的步骤等你下一条消息再继续。"
	case t.resumed != "":
		return head + truncateRunes(t.resumed, 160)
	case t.last != "":
		return fmt.Sprintf("%s已执行 `%s`，工具回执：\n\n%s", head, t.last, truncateRunes(t.results[t.last], 200))
	case strings.Contains(t.prompt, "长一点"):
		var b strings.Builder
		b.WriteString(head)
		lines := 24 // 约 5 秒
		if strings.Contains(t.prompt, "很长") {
			lines = 120 // 约 25 秒：走查「排队移出」「插话」要连着操作几步，机器忙时 5 秒不够
		}
		for i := 1; i <= lines; i++ {
			fmt.Fprintf(&b, "\n\n%d. 雨夜，城门缓缓合上，主角提着灯笼从人群里挤出来，回头望了一眼城楼。", i)
		}
		return b.String()
	case t.images > 0:
		return fmt.Sprintf("%s收到 %d 张图片和这句话：%s", head, t.images, truncateRunes(t.prompt, 120))
	}
	return head + "收到：" + truncateRunes(t.prompt, 200) + "\n\n当前没有接入真实文本模型，这是花花官方算力网关的演练回复。可以试试「在画布上加一张便签」「生成一张雨夜城门的图」「记住我喜欢写实风格」。"
}

// rehearsalUsage 按字符数粗估用量，让画布的「上下文用量」有数可看。
func rehearsalUsage(rawBody []byte, completion string) map[string]any {
	in, out := utf8.RuneCount(rawBody)/2+1, utf8.RuneCountInString(completion)+1
	return map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out}
}

// writeRehearsalAgentStep 以 OpenAI chat.completion(.chunk) 格式输出演练 Agent 的一步。
func writeRehearsalAgentStep(w http.ResponseWriter, r *http.Request, rawBody []byte, turn *rehearsalAgentTurn, reqID, model string, stream bool) {
	text, finish := "", "stop"
	var calls []map[string]any
	if call := turn.next(); call != nil {
		args, _ := json.Marshal(call.Args)
		finish = "tool_calls"
		calls = []map[string]any{{"index": 0, "id": "call_" + randHex(8), "type": "function", "function": map[string]any{"name": call.Name, "arguments": string(args)}}}
	} else {
		text = turn.reply(model)
	}
	usage := rehearsalUsage(rawBody, text)
	base := map[string]any{"id": "chatcmpl-" + reqID, "created": time.Now().Unix(), "model": model}
	if !stream {
		message := map[string]any{"role": "assistant", "content": text}
		if calls != nil {
			delete(calls[0], "index")
			message["tool_calls"] = calls
		}
		base["object"], base["usage"] = "chat.completion", usage
		base["choices"] = []map[string]any{{"index": 0, "message": message, "finish_reason": finish}}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(base)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	send := func(delta map[string]any, finishReason any, extra map[string]any) {
		chunk := map[string]any{"id": base["id"], "object": "chat.completion.chunk", "created": base["created"], "model": model,
			"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finishReason}}}
		for k, v := range extra {
			chunk[k] = v
		}
		raw, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	if calls != nil {
		send(map[string]any{"role": "assistant", "tool_calls": calls}, nil, nil)
	}
	// 分段输出，和真实模型一样逐字出现，也留出「停止」「插话」的时间窗。
	runes := []rune(text)
	for start := 0; start < len(runes); start += 12 {
		send(map[string]any{"role": "assistant", "content": string(runes[start:min(start+12, len(runes))])}, nil, nil)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(60 * time.Millisecond):
		}
	}
	send(map[string]any{}, finish, map[string]any{"usage": usage})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
