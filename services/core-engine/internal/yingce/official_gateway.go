package yingce

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// OfficialGateway serves an OpenAI-compatible & Yingce-multimodal proxy endpoint backed strictly
// by encrypted ScopeSystem official channels and atomic Personal / TeamGroup credit reservations.
// Raw upstream BaseURLs and API keys NEVER leave the official backend.
type OfficialGateway struct {
	registry   *Registry
	channels   *ChannelStore
	tasks      *TaskManager
	membership *membership.Engine
	httpClient *http.Client
}

func NewOfficialGateway(registry *Registry, channels *ChannelStore, tasks *TaskManager, memberEngine *membership.Engine, httpClient *http.Client) *OfficialGateway {
	if httpClient == nil {
		httpClient = NewResilientHTTPClient(240 * time.Second)
	}
	return &OfficialGateway{
		registry:   registry,
		channels:   channels,
		tasks:      tasks,
		membership: memberEngine,
		httpClient: httpClient,
	}
}

func writeOpenAIError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "huahua_official_gateway_error",
			"code":    code,
		},
	})
}

// ServeSubpath handles requests under /api/v1/yingce/official-gateway/* (e.g. /v1/models, /v1/chat/completions, /v1/images/generations).
func (g *OfficialGateway) ServeSubpath(w http.ResponseWriter, r *http.Request, subpath, userID, actorName, teamID string) {
	cleanPath := "/" + strings.TrimLeft(strings.TrimSpace(subpath), "/")
	switch {
	case (cleanPath == "/v1/models" || cleanPath == "/models") && r.Method == http.MethodGet:
		g.handleListModels(w)
	case (cleanPath == "/v1/chat/completions" || cleanPath == "/chat/completions") && r.Method == http.MethodPost:
		g.handleChatCompletions(w, r, userID, actorName, teamID)
	case (cleanPath == "/v1/responses" || cleanPath == "/responses") && r.Method == http.MethodPost:
		g.handleResponsesAPI(w, r, userID, actorName, teamID)
	case (cleanPath == "/v1/images/generations" || cleanPath == "/images/generations") && r.Method == http.MethodPost:
		g.handleImageGenerations(w, r, userID, actorName, teamID)
	case (cleanPath == "/v1/images/edits" || cleanPath == "/images/edits") && r.Method == http.MethodPost:
		g.handleImageEdits(w, r, userID, actorName, teamID) // HC-11：带参考图的图片生成（画布图生图、工作台商品图）
	case (cleanPath == "/v1/videos/generations" || cleanPath == "/videos/generations") && r.Method == http.MethodPost:
		g.handleVideoGenerations(w, r, userID, actorName, teamID)
	case (cleanPath == "/v1/audio/speech" || cleanPath == "/audio/speech") && r.Method == http.MethodPost:
		g.handleAudioSpeech(w, r, userID, actorName, teamID)
	case r.Method == http.MethodGet && gatewayVideoPathRe.MatchString(cleanPath):
		g.handleVideoQuery(w, r, gatewayVideoPathRe.FindStringSubmatch(cleanPath)[1], userID)
	case (cleanPath == "/v1/huahua/wallet" || cleanPath == "/huahua/wallet") && r.Method == http.MethodGet:
		g.handleHuahuaWallet(w, r, userID)
	case (cleanPath == "/v1/huahua/quote" || cleanPath == "/huahua/quote") && r.Method == http.MethodPost:
		g.handleHuahuaQuote(w, r, userID, teamID)
	case (cleanPath == "/v1/huahua/price-state" || cleanPath == "/huahua/price-state") && r.Method == http.MethodGet:
		g.handlePriceState(w, userID)
	case (cleanPath == "/v1/huahua/price-ack" || cleanPath == "/huahua/price-ack") && r.Method == http.MethodPost:
		g.handlePriceAck(w, r, userID)
	case gatewayMediaPathRe.MatchString(cleanPath) && g.ServeSignedMedia(w, r, cleanPath):
	default:
		writeOpenAIError(w, http.StatusNotFound, "unsupported_endpoint", "花花官方算力网关暂未开放该子路径: "+cleanPath)
	}
}

func (g *OfficialGateway) handleListModels(w http.ResponseWriter) {
	now := time.Now().Unix()
	if g.channels.hasCanvasA6() {
		var pricing *PricingStore
		if g.tasks != nil {
			pricing = g.tasks.PricingStore()
		}
		rows := make([]map[string]any, 0)
		for _, m := range BuildCanvasModelCatalog(pricing, g.channels, g.registry) {
			if m.Listed {
				rows = append(rows, map[string]any{"id": m.ModelKey, "object": "model", "created": now, "owned_by": "huahua-official", "capability": m.Capability, "label": m.DisplayName, "basePoints": m.BasePoints})
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
		return
	}
	var data []map[string]any
	seen := make(map[string]bool)
	if g.registry != nil {
		for _, m := range g.registry.RecommendedModels() {
			if m.ModelID == "" || seen[m.ModelID] {
				continue
			}
			seen[m.ModelID] = true
			data = append(data, map[string]any{
				"id":         m.ModelID,
				"object":     "model",
				"created":    now,
				"owned_by":   "huahua-official",
				"capability": m.Capability,
				"label":      m.Label,
				"basePoints": m.BasePoints,
			})
		}
	}
	for _, fallbackID := range []string{"gpt-4.1", "deepseek-v3", "gemini-2.5-pro", "claude-sonnet-4-20250514", "gpt-image-1", "doubao-seedance-2.0", "gpt-4o-mini-tts"} {
		if !seen[fallbackID] {
			seen[fallbackID] = true
			data = append(data, map[string]any{
				"id":       fallbackID,
				"object":   "model",
				"created":  now,
				"owned_by": "huahua-official",
			})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"object": "list",
		"data":   data,
	})
}

func extractPromptFromMessages(messages []any) string {
	var parts []string
	for _, item := range messages {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		switch content := m["content"].(type) {
		case string:
			if strings.TrimSpace(content) != "" {
				parts = append(parts, strings.TrimSpace(content))
			}
		case []any:
			for _, block := range content {
				if bm, ok := block.(map[string]any); ok {
					if txt, ok := bm["text"].(string); ok && strings.TrimSpace(txt) != "" {
						parts = append(parts, strings.TrimSpace(txt))
					}
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func resolveChatCompletionsURL(baseURL string) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(strings.ToLower(clean), "/chat/completions") {
		return clean
	}
	if strings.HasSuffix(strings.ToLower(clean), "/v1") {
		return clean + "/chat/completions"
	}
	return clean + "/v1/chat/completions"
}

func (g *OfficialGateway) priceForTextModel(model string, promptChars int) int64 {
	baseMicros := 2 * membership.MicrocreditScale
	if g.registry != nil {
		for _, m := range g.registry.RecommendedModels() {
			if strings.EqualFold(m.ModelID, model) && m.BasePoints > 0 {
				baseMicros = m.BasePoints * membership.MicrocreditScale
				break
			}
		}
	}
	// Long-context surcharge (>16k chars) at +1 point per extra 16k chars, capped reasonably
	if promptChars > 16000 {
		extraUnits := int64((promptChars - 1) / 16000)
		if extraUnits > 10 {
			extraUnits = 10
		}
		baseMicros += extraUnits * membership.MicrocreditScale
	}
	return baseMicros
}

func (g *OfficialGateway) resolveOfficialTextChannel(userID, selectedModel string) (*ChannelRecord, map[string]string, error) {
	candidates := make([]string, 0, 6)
	if g.registry != nil {
		for _, m := range g.registry.RecommendedModels() {
			if strings.EqualFold(m.ModelID, selectedModel) && m.ProviderID != "" {
				candidates = append(candidates, m.ProviderID)
				break
			}
		}
		if desc, ok := g.registry.FindProvider(selectedModel); ok && desc.Provider.ID != "" {
			candidates = append(candidates, desc.Provider.ID)
		}
	}
	if selectedModel != "" {
		candidates = append(candidates, selectedModel)
	}
	candidates = append(candidates, "newapi-chat", "openai-chat-completions", "deepseek-chat", "chat-completion")

	var fallbackRec *ChannelRecord
	var fallbackCreds map[string]string
	var lastErr error
	for _, prov := range candidates {
		rec, creds, err := g.channels.ResolveForTaskWithModel(userID, "", prov, selectedModel)
		if err != nil {
			lastErr = err
			continue
		}
		if rec.CanvasA6 {
			var pricing *PricingStore
			if g.tasks != nil {
				pricing = g.tasks.PricingStore()
			}
			if _, err := canvasA6Provider(selectedModel, CapabilityText, pricing); err != nil {
				return nil, nil, err
			}
		}
		if rec.ExecutionMode != "local_synth" {
			return rec, creds, nil
		}
		if fallbackRec == nil {
			fallbackRec = rec
			fallbackCreds = creds
		}
	}
	if fallbackRec != nil {
		return fallbackRec, fallbackCreds, nil
	}
	return nil, nil, lastErr
}

func (g *OfficialGateway) handleChatCompletions(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_body", "读取请求体失败")
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(rawBody, &payload); err != nil || payload == nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "OpenAI chat/completions 请求 JSON 无效")
		return
	}

	// Strip any client-injected routing fields; force official model name normalization
	rawModel, _ := payload["model"].(string)
	selectedModel := SanitizeInputText(rawModel)
	if idx := strings.LastIndex(selectedModel, "::"); idx >= 0 {
		selectedModel = selectedModel[idx+2:]
	}
	if selectedModel == "" {
		selectedModel = "gpt-4.1"
	}
	payload["model"] = selectedModel

	msgs, _ := payload["messages"].([]any)
	promptText := extractPromptFromMessages(msgs)
	if strings.TrimSpace(promptText) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "empty_messages", "messages 内容不能为空")
		return
	}
	stream, _ := payload["stream"].(bool)

	chRec, creds, err := g.resolveOfficialTextChannel(userID, selectedModel)
	if err != nil {
		writeOpenAIError(w, http.StatusServiceUnavailable, "channel_unavailable", err.Error())
		return
	}

	// HC-13：引擎签发的本机素材地址云端上游拿不到，转发前内联；读取失败时还没有冻结积分。
	if chRec.ExecutionMode != "local_synth" {
		if err := inlineChatImages(r.Context(), msgs); err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_image", err.Error())
			return
		}
	}

	reqID := "ogw_" + randHex(8)
	res, err := g.reserveTextCredits(userID, teamID, selectedModel, promptText, reqID, PriceSeenFrom(r.Header))
	if err == errTextQuoteUnavailable {
		writeOpenAIError(w, http.StatusServiceUnavailable, "quote_failed", err.Error())
		return
	}
	if err != nil {
		if writePriceChanged(w, err) {
			return
		}
		writeOpenAIError(w, http.StatusPaymentRequired, "insufficient_quota", insufficientCreditsMessage(err))
		return
	}

	w.Header().Set("X-Huahua-Reservation-Id", res.ID)
	w.Header().Set("X-Huahua-Account-Scope", res.AccountScope)
	if res.TeamID != "" {
		w.Header().Set("X-Huahua-Team-Id", res.TeamID)
	}

	// Local deterministic studio synthesis fallback when no external upstream channel is configured yet
	if chRec.ExecutionMode == "local_synth" {
		synthText := fmt.Sprintf("【花花官方算力网关 · %s】已完成剧本/画布分析与创作响应：\n%s", selectedModel, truncateRunes(promptText, 260))
		if rf, ok := payload["response_format"].(map[string]any); ok && strings.EqualFold(fmt.Sprint(rf["type"]), "json_object") {
			synthText = rehearsalStructuredJSON(promptText)
		} else if rehearsalWantsJSON(msgs) {
			synthText = rehearsalStructuredJSON(promptText) // HC-12：画布短剧流水线的结构化工序（作品圣经、拆集、分镜脚本）
		}
		if doc, ok := rehearsalEcommerceJSON(msgs); ok {
			synthText = doc // HC-17：电商 Agent 的商品理解、创意方向、整套策划
		}
		_, _, _ = g.membership.SettleReservation(res.ID, res.ReservedMicros)
		if turn, ok := parseRehearsalAgentTurn(payload); ok {
			writeRehearsalAgentStep(w, r, rawBody, turn, reqID, selectedModel, stream) // HC-13：画布 Agent（带 tools）
			return
		}
		if stream {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			chunk := map[string]any{
				"id":      "chatcmpl-" + reqID,
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   selectedModel,
				"choices": []map[string]any{
					{"index": 0, "delta": map[string]any{"role": "assistant", "content": synthText}, "finish_reason": nil},
				},
			}
			b, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", string(b))
			doneChunk := map[string]any{
				"id":      "chatcmpl-" + reqID,
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   selectedModel,
				"choices": []map[string]any{
					{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"},
				},
			}
			db, _ := json.Marshal(doneChunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", string(db))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-" + reqID,
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   selectedModel,
			"choices": []map[string]any{
				{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": synthText},
					"finish_reason": "stop",
				},
			},
			"usage": map[string]any{"prompt_tokens": 64, "completion_tokens": 64, "total_tokens": 128},
		})
		return
	}

	// Real encrypted official upstream execution
	upstreamURL := resolveChatCompletionsURL(chRec.BaseURL)
	if chRec.CanvasA6 {
		upstreamURL = strings.TrimRight(chRec.BaseURL, "/") + "/chat/completions"
	}
	if g.tasks != nil && g.tasks.StrictSSRFGuard && !chRec.AllowLocalEndpoint {
		if vErr := ValidateEndpointURL(upstreamURL, false); vErr != nil {
			_, _, _ = g.membership.RefundReservation(res.ID, "官方上游地址安全校验拦截")
			writeOpenAIError(w, http.StatusBadGateway, "upstream_blocked", vErr.Error())
			return
		}
	}

	forwardBytes, _ := json.Marshal(payload)
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(forwardBytes))
	if err != nil {
		_, _, _ = g.membership.RefundReservation(res.ID, "构造上游请求失败")
		writeOpenAIError(w, http.StatusBadGateway, "upstream_request_error", err.Error())
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if stream {
		upReq.Header.Set("Accept", "text/event-stream")
	}
	if apiKey := strings.TrimSpace(creds["apiKey"]); apiKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := g.httpClient
	if chRec.CanvasA6 {
		client = sharedHTTPClient(client, chRec.BaseURL)
	}
	upResp, err := client.Do(upReq)
	if err != nil {
		_, _, _ = g.membership.RefundReservation(res.ID, "官方上游网络连接异常: "+err.Error())
		writeOpenAIError(w, http.StatusBadGateway, "upstream_network_error", "连接花花官方算力节点失败，预冻结积分已全额原路退回")
		return
	}
	defer upResp.Body.Close()

	if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(upResp.Body, 16<<10))
		_, _, _ = g.membership.RefundReservation(res.ID, fmt.Sprintf("上游返回 HTTP %d", upResp.StatusCode))
		// Sanitize upstream error so raw URLs or keys can never leak
		safeMsg := fmt.Sprintf("官方模型节点响应异常 (HTTP %d)，预扣积分已全额退回", upResp.StatusCode)
		if chRec.CanvasA6 && a6NeedsCheckIn(upResp.StatusCode, errBody) {
			writeOpenAIError(w, http.StatusBadGateway, "provider_checkin_required", "模型渠道今天还未打卡，请联系站长。本次未扣积分。")
			return
		}
		var parsedErr map[string]any
		if !chRec.CanvasA6 && json.Unmarshal(errBody, &parsedErr) == nil {
			if em, ok := parsedErr["error"].(map[string]any); ok {
				if mStr, ok := em["message"].(string); ok && mStr != "" && !strings.Contains(strings.ToLower(mStr), "sk-") && !strings.Contains(mStr, "http") {
					safeMsg = mStr + "（预扣积分已全额退回）"
				}
			}
		}
		writeOpenAIError(w, upResp.StatusCode, "upstream_error", safeMsg)
		return
	}

	if chRec.CanvasA6 && stream {
		started, complete := streamCanvasA6(w, upResp.Body, creds["apiKey"])
		if complete {
			_, _, _ = g.membership.SettleReservation(res.ID, res.ReservedMicros)
		} else {
			_, _, _ = g.membership.RefundReservation(res.ID, "A6 流式响应异常")
			if !started {
				writeOpenAIError(w, http.StatusBadGateway, "upstream_error", "模型没有返回有效结果，预扣积分已退回")
			} else {
				_, _ = io.WriteString(w, "data: {\"error\":{\"message\":\"模型响应中断，预扣积分已退回\"}}\n\n")
			}
		}
		return
	}

	if stream {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 8192)
		wroteBytes := 0
		for {
			n, rErr := upResp.Body.Read(buf)
			if n > 0 {
				wroteBytes += n
				_, _ = w.Write(buf[:n])
				if flusher != nil {
					flusher.Flush()
				}
			}
			if rErr != nil {
				if rErr == io.EOF || wroteBytes > 0 {
					_, _, _ = g.membership.SettleReservation(res.ID, res.ReservedMicros)
				} else {
					_, _, _ = g.membership.RefundReservation(res.ID, "流式响应中断未返回内容")
				}
				break
			}
		}
		return
	}

	respBytes, rErr := io.ReadAll(io.LimitReader(upResp.Body, (32<<20)+1))
	if chRec.CanvasA6 {
		if ok, _ := validA6Chat(respBytes, creds["apiKey"], false); !ok || len(respBytes) > 32<<20 {
			_, _, _ = g.membership.RefundReservation(res.ID, "A6 返回内容无效")
			writeOpenAIError(w, http.StatusBadGateway, "upstream_error", "模型没有返回有效结果，预扣积分已退回")
			return
		}
	}
	if rErr != nil {
		_, _, _ = g.membership.RefundReservation(res.ID, "读取上游响应失败")
		writeOpenAIError(w, http.StatusBadGateway, "upstream_read_error", "读取官方模型响应失败，预扣积分已退回")
		return
	}
	_, _, _ = g.membership.SettleReservation(res.ID, res.ReservedMicros)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)
}

func (g *OfficialGateway) handleResponsesAPI(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_body", "读取请求体失败")
		return
	}
	var req map[string]any
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "请求 JSON 格式无效")
		return
	}
	model, _ := req["model"].(string)
	var messages []any
	switch inp := req["input"].(type) {
	case string:
		messages = []any{map[string]any{"role": "user", "content": inp}}
	case []any:
		messages = inp
	}
	if len(messages) == 0 {
		if p, ok := req["prompt"].(string); ok && p != "" {
			messages = []any{map[string]any{"role": "user", "content": p}}
		}
	}
	chatPayload, _ := json.Marshal(map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   false,
	})
	rec := &bufferedResponseWriter{header: make(http.Header)}
	cloneReq := r.Clone(r.Context())
	cloneReq.Body = io.NopCloser(bytes.NewReader(chatPayload))
	g.handleChatCompletions(rec, cloneReq, userID, actorName, teamID)
	for k, vals := range rec.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	if rec.status != http.StatusOK {
		w.WriteHeader(rec.status)
		_, _ = w.Write(rec.body.Bytes())
		return
	}
	var chatOut map[string]any
	_ = json.Unmarshal(rec.body.Bytes(), &chatOut)
	outText := ""
	if choices, ok := chatOut["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				outText, _ = msg["content"].(string)
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":          "resp_" + randHex(8),
		"object":      "response",
		"status":      "completed",
		"model":       defaultStr(model, "gpt-4.1"),
		"output_text": outText,
		"output": []map[string]any{
			{
				"type": "message",
				"role": "assistant",
				"content": []map[string]any{
					{"type": "output_text", "text": outText},
				},
			},
		},
	})
}

func (g *OfficialGateway) handleImageGenerations(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	var req struct {
		Model          string `json:"model"`
		Prompt         string `json:"prompt"`
		Size           string `json:"size"`
		AspectRatio    string `json:"aspectRatio"`
		N              int    `json:"n"`
		ResponseFormat string `json:"response_format"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "图像生成请求参数无效")
		return
	}
	model := req.Model
	if idx := strings.LastIndex(model, "::"); idx >= 0 {
		model = model[idx+2:]
	}
	task, err := g.tasks.Submit(r.Context(), SubmitTaskInput{
		UserID:        userID,
		TeamID:        teamID,
		ActorName:     actorName,
		NodeKind:      "image",
		Prompt:        req.Prompt,
		SelectedModel: model,
		Resolution:    req.Size,
		AspectRatio:   req.AspectRatio,
		ImageCount:    req.N,
		Seen:          PriceSeenFrom(r.Header),
	})
	if writePriceChanged(w, err) {
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "积分") || strings.Contains(err.Error(), "配额") || strings.Contains(err.Error(), "余额") || strings.Contains(err.Error(), "停用") {
			status = http.StatusPaymentRequired
		}
		writeOpenAIError(w, status, "image_generation_failed", insufficientCreditsMessage(err))
		return
	}
	// HC-06：结果给签名绝对地址（引擎下载不带登录态）；演练网关的 SVG 预览换成 PNG；按需附 b64_json
	// HC-11：n 张图都返回（之前只回第一张）
	items := g.imageItemsFor(r, task, req.Size, strings.EqualFold(req.ResponseFormat, "b64_json"), req.N)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"created": time.Now().Unix(),
		"data":    items,
		"task":    task,
	})
}

func (g *OfficialGateway) handleAudioSpeech(w http.ResponseWriter, r *http.Request, userID, actorName, teamID string) {
	var req struct {
		Model string `json:"model"`
		Input string `json:"input"`
		Text  string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "语音合成请求参数无效")
		return
	}
	prompt := strings.TrimSpace(req.Input)
	if prompt == "" {
		prompt = strings.TrimSpace(req.Text)
	}
	model := req.Model
	if idx := strings.LastIndex(model, "::"); idx >= 0 {
		model = model[idx+2:]
	}
	task, err := g.tasks.Submit(r.Context(), SubmitTaskInput{
		UserID:        userID,
		TeamID:        teamID,
		ActorName:     actorName,
		NodeKind:      "audio",
		Prompt:        prompt,
		SelectedModel: model,
		Seen:          PriceSeenFrom(r.Header),
	})
	if writePriceChanged(w, err) {
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "积分") || strings.Contains(err.Error(), "配额") || strings.Contains(err.Error(), "余额") || strings.Contains(err.Error(), "停用") {
			status = http.StatusPaymentRequired
		}
		writeOpenAIError(w, status, "audio_generation_failed", insufficientCreditsMessage(err))
		return
	}
	if g.tasks != nil && strings.HasPrefix(task.MediaURL, "/api/v1/yingce/media/") {
		fn := filepath.Base(task.MediaURL)
		if raw, rErr := os.ReadFile(filepath.Join(g.tasks.MediaDir(), fn)); rErr == nil {
			w.Header().Set("Content-Type", "audio/wav")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"url": task.MediaURL, "task": task})
}

type bufferedResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponseWriter) Header() http.Header { return b.header }
func (b *bufferedResponseWriter) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}
func (b *bufferedResponseWriter) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}
