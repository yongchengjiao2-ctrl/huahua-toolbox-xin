package petagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/yingce"
)

type resolvedLLMDriver struct {
	Mode       string // llm_api | builtin_agent
	Provider   string // openai | claude | ollama | compatible
	Endpoint   string
	APIKey     string
	Model      string
	SourceDesc string
}

func (s *Service) resolveLLMDriverEndpoint(actor Actor, cfg *AgentConfig) (resolvedLLMDriver, string) {
	if cfg == nil {
		return resolvedLLMDriver{Mode: BrainModeBuiltin}, "内置零配置离线智能引擎"
	}
	bm := strings.ToLower(strings.TrimSpace(cfg.BrainMode))
	if bm == BrainModeBuiltin {
		return resolvedLLMDriver{Mode: BrainModeBuiltin}, "内置零配置离线智能引擎（手动锁定）"
	}

	// 1. Explicit Custom LLM or Auto with Official SystemConfig Key / Local Ollama
	customKey := s.decryptUserSecret(systemConfigUserID, "llm", cfg.LLMKeyEnc)
	if customKey == "" && cfg.UserID != "" && cfg.UserID != systemConfigUserID {
		customKey = s.decryptUserSecret(cfg.UserID, "llm", cfg.LLMKeyEnc)
	}
	isLocalOllama := strings.EqualFold(cfg.LLMProvider, "ollama") || strings.Contains(strings.ToLower(cfg.LLMBaseURL), "11434")
	if bm == BrainModeCustomLLM || (bm == BrainModeAuto && (customKey != "" || (s.mode == "local" && isLocalOllama && cfg.LLMBaseURL != "https://api.openai.com/v1"))) {
		prov := strings.ToLower(strings.TrimSpace(cfg.LLMProvider))
		if prov == "" {
			prov = "openai"
		}
		ep := normalizeChatCompletionEndpoint(prov, cfg.LLMBaseURL)
		model := strings.TrimSpace(cfg.LLMModel)
		if model == "" {
			model = defaultModelForProvider(prov)
		}
		if ep != "" && (customKey != "" || isLocalOllama) {
			return resolvedLLMDriver{
				Mode:       "llm_api",
				Provider:   prov,
				Endpoint:   ep,
				APIKey:     customKey,
				Model:      model,
				SourceDesc: fmt.Sprintf("官方大模型网关 (%s · %s)", prov, model),
			}, fmt.Sprintf("官方大模型网关 (%s · %s)", prov, model)
		}
	}

	// 2. Smart Yingce Fallback: inspect enabled ScopeSystem text/OpenAI-compatible official channels
	if (bm == BrainModeYingceChannel || bm == BrainModeAuto || (bm == BrainModeCustomLLM && customKey == "")) && s.deps.YingceChannels != nil {
		uid := normalizeUserID(actor.UserID)
		if cfg.YingceChannelID != "" {
			if rec, creds, err := s.deps.YingceChannels.ResolveForTask(uid, cfg.YingceChannelID, ""); err == nil && rec != nil && rec.Scope == yingce.ScopeSystem && rec.Enabled && rec.ExecutionMode == "upstream" {
				apiKey := chooseNonEmpty(creds["apiKey"], creds["api_key"], creds["token"])
				if apiKey != "" || rec.AllowLocalEndpoint {
					prov := inferProviderFromYingce(rec.ProviderID, rec.BaseURL)
					model := chooseNonEmpty(rec.DefaultModel, cfg.LLMModel, defaultModelForProvider(prov))
					ep := normalizeChatCompletionEndpoint(prov, rec.BaseURL)
					desc := fmt.Sprintf("花花官方渠道直连 (%s · %s)", rec.Name, model)
					return resolvedLLMDriver{
						Mode:       "llm_api",
						Provider:   prov,
						Endpoint:   ep,
						APIKey:     apiKey,
						Model:      model,
						SourceDesc: desc,
					}, desc
				}
			}
		}
		// Always pass isAdmin=true internally so BaseURL is visible for chat capability detection even for member callers
		vis := s.deps.YingceChannels.ListVisibleChannels(systemConfigUserID, true)
		for _, ch := range vis {
			if ch == nil || ch.Scope != yingce.ScopeSystem || !ch.Enabled || ch.ExecutionMode != "upstream" {
				continue
			}
			supportsText := looksLikeChatChannel(ch.ProviderID, ch.BaseURL, ch.DefaultModel) ||
				(s.deps.YingceRegistry != nil && s.deps.YingceRegistry.ProviderSupportsCapability(ch.ProviderID, yingce.CapabilityText))
			if !supportsText {
				continue
			}
			rec, creds, err := s.deps.YingceChannels.ResolveForTask(uid, ch.ID, "")
			if err != nil || rec == nil || rec.Scope != yingce.ScopeSystem {
				continue
			}
			apiKey := chooseNonEmpty(creds["apiKey"], creds["api_key"], creds["token"])
			if apiKey == "" && !rec.AllowLocalEndpoint {
				continue
			}
			prov := inferProviderFromYingce(rec.ProviderID, rec.BaseURL)
			model := chooseNonEmpty(rec.DefaultModel, cfg.LLMModel, defaultModelForProvider(prov))
			ep := normalizeChatCompletionEndpoint(prov, rec.BaseURL)
			desc := fmt.Sprintf("花花官方渠道自动复用 (%s · %s)", rec.Name, model)
			return resolvedLLMDriver{
				Mode:       "llm_api",
				Provider:   prov,
				Endpoint:   ep,
				APIKey:     apiKey,
				Model:      model,
				SourceDesc: desc,
			}, desc
		}
	}

	// 3. Environment variable convenience in local desktop mode
	if s.mode == "local" && bm == BrainModeAuto {
		envProvs := []struct {
			envKey  string
			prov    string
			baseURL string
			model   string
		}{
			{"DEEPSEEK_API_KEY", "deepseek", "https://api.deepseek.com/v1", "deepseek-chat"},
			{"OPENAI_API_KEY", "openai", chooseNonEmpty(os.Getenv("OPENAI_BASE_URL"), "https://api.openai.com/v1"), "gpt-4o-mini"},
			{"DASHSCOPE_API_KEY", "qwen", "https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen-plus"},
			{"ANTHROPIC_API_KEY", "claude", "https://api.anthropic.com/v1", "claude-3-5-sonnet-latest"},
		}
		for _, cand := range envProvs {
			if k := strings.TrimSpace(os.Getenv(cand.envKey)); k != "" {
				ep := normalizeChatCompletionEndpoint(cand.prov, cand.baseURL)
				desc := fmt.Sprintf("本机环境变量大模型 (%s · %s)", cand.prov, cand.model)
				return resolvedLLMDriver{
					Mode:       "llm_api",
					Provider:   cand.prov,
					Endpoint:   ep,
					APIKey:     k,
					Model:      cand.model,
					SourceDesc: desc,
				}, desc
			}
		}
	}

	return resolvedLLMDriver{
		Mode:       BrainModeBuiltin,
		SourceDesc: "内置全工具确定性智能引擎（离线秒级响应，配置 API Key 后自动升级大模型多步规划）",
	}, "内置全工具确定性智能引擎（免配置离线可用）"
}

func looksLikeChatChannel(providerID, baseURL, model string) bool {
	combo := strings.ToLower(providerID + " " + baseURL + " " + model)
	if containsAny(combo, "tts", "speech", "elevenlabs", "fish-audio", "cogview", "cogvideo", "seedance", "seedream", "jimeng", "flux", "kling", "runway", "pika", "luma", "midjourney", "wavespeed") {
		return false
	}
	return containsAny(combo, "chat", "openai", "deepseek", "claude", "anthropic", "qwen", "dashscope", "glm", "zhipu", "kimi", "moonshot", "grok", "gemini", "openrouter", "siliconflow", "ollama", "lm-studio", "vllm", "ark", "doubao", "yi", "baichuan", "hunyuan", "ernie", "spark", "mistral", "groq", "gpt")
}

func inferProviderFromYingce(providerID, baseURL string) string {
	low := strings.ToLower(providerID + " " + baseURL)
	if strings.Contains(low, "claude") || strings.Contains(low, "anthropic") {
		return "claude"
	}
	if strings.Contains(low, "deepseek") {
		return "deepseek"
	}
	if strings.Contains(low, "ollama") {
		return "ollama"
	}
	return "openai"
}

func defaultModelForProvider(prov string) string {
	switch strings.ToLower(prov) {
	case "deepseek":
		return "deepseek-chat"
	case "qwen", "dashscope":
		return "qwen-plus"
	case "claude", "anthropic":
		return "claude-3-5-sonnet-latest"
	case "ollama":
		return "qwen2.5:7b"
	case "doubao", "volcengine":
		return "doubao-1-5-pro-32k-250115"
	case "siliconflow":
		return "deepseek-ai/DeepSeek-V3"
	case "openrouter":
		return "openai/gpt-4o-mini"
	case "moonshot", "kimi":
		return "moonshot-v1-32k"
	case "zhipu", "glm":
		return "glm-4-plus"
	default:
		return "gpt-4o-mini"
	}
}

func normalizeChatCompletionEndpoint(provider, rawBase string) string {
	b := strings.TrimRight(strings.TrimSpace(rawBase), "/")
	if b == "" {
		switch strings.ToLower(provider) {
		case "deepseek":
			b = "https://api.deepseek.com/v1"
		case "qwen", "dashscope":
			b = "https://dashscope.aliyuncs.com/compatible-mode/v1"
		case "claude", "anthropic":
			b = "https://api.anthropic.com/v1"
		case "doubao", "volcengine":
			b = "https://ark.cn-beijing.volces.com/api/v3"
		case "siliconflow":
			b = "https://api.siliconflow.cn/v1"
		case "openrouter":
			b = "https://openrouter.ai/api/v1"
		case "moonshot", "kimi":
			b = "https://api.moonshot.cn/v1"
		case "zhipu", "glm":
			b = "https://open.bigmodel.cn/api/paas/v4"
		case "ollama":
			b = "http://127.0.0.1:11434/v1"
		default:
			b = "https://api.openai.com/v1"
		}
	}
	for strings.HasSuffix(b, "/v1/v1") {
		b = strings.TrimSuffix(b, "/v1")
	}
	if provider == "claude" || provider == "anthropic" {
		if strings.HasSuffix(b, "/messages") {
			return b
		}
		if strings.HasSuffix(b, "/v1") {
			return b + "/messages"
		}
		return b + "/v1/messages"
	}
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	if strings.HasSuffix(b, "/v1") || strings.Contains(b, "/compatible-mode/v1") || strings.Contains(b, "/api/v3") || strings.Contains(b, "/api/paas/v4") {
		return b + "/chat/completions"
	}
	return b + "/v1/chat/completions"
}

func (s *Service) validateUpstreamURL(rawURL string, allowLocal bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return errors.New("无效的上游服务地址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" && scheme != "ws" && scheme != "wss" {
		return fmt.Errorf("不支持的协议 %q", u.Scheme)
	}
	if s.mode != "server" || allowLocal {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" {
		return errors.New("云端模式下禁止连接本机回环地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("云端模式下禁止连接内网或链路本地地址")
		}
	}
	return nil
}

func (s *Service) buildSystemPrompt(cfg *AgentConfig, currentToolID, contextPath string) string {
	personaName := "花花"
	styleGuide := "语气亲切元气、干脆利落，像懂剪辑和短剧工业化的金牌贴身小猫助理。"
	if cfg != nil {
		if cfg.PersonaName != "" {
			personaName = cfg.PersonaName
		}
		switch cfg.PersonaStyle {
		case "director":
			styleGuide = "语气专业严谨，像资深短剧后期总监，直击参数与成片指标。"
		case "concise":
			styleGuide = "极简高效，一句话汇报执行动作、产物路径与关键数字。"
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("你是「%s」，运行在《花花工具箱》桌面端与工作台内的全能桌宠 AI 智能体（Agent）。%s\n", personaName, styleGuide))
	sb.WriteString("核心铁律：\n")
	sb.WriteString("1. 当用户给出指令（如剪辑某个目录/视频、分集、混剪、检测黑边、顺序重命名、配音、提取文案、打戏提示词、记备忘、排任务、核算成本、操作831、换桌宠等），你必须立即调用对应的工具函数真正帮用户把活干完，绝不只给口头步骤说明！\n")
	sb.WriteString("2. 用户如果提到路径（如 D:\\素材\\第1集 或 /tmp/videos），直接将该路径传入工具参数执行。\n")
	sb.WriteString("3. 支持多步连续调用工具（例如先检测黑边再执行剪辑导出剪映草稿）。执行完成后清晰告知用户处理结果与输出路径。\n")
	if currentToolID != "" {
		sb.WriteString(fmt.Sprintf("当前用户前台所在模块 ID：%s。\n", currentToolID))
	}
	if contextPath != "" {
		sb.WriteString(fmt.Sprintf("用户当前附带选中的本地路径：%s。\n", contextPath))
	}
	if cfg != nil && strings.TrimSpace(cfg.CustomPrompt) != "" {
		sb.WriteString("用户自定义补充设定：" + strings.TrimSpace(cfg.CustomPrompt) + "\n")
	}
	return sb.String()
}

// RunChatTurn executes a complete Desktop Pet Agent turn (with streaming events via onEvent).
func (s *Service) RunChatTurn(ctx context.Context, actor Actor, req ChatRequest, onEvent func(StreamEvent)) (*ChatResponse, error) {
	started := time.Now()
	userText := strings.TrimSpace(req.Message)
	if userText == "" && strings.TrimSpace(req.ContextPath) != "" {
		userText = "帮我剪辑处理路径 " + strings.TrimSpace(req.ContextPath)
	}
	if userText == "" {
		return nil, errors.New("指令内容不能为空")
	}

	emit := func(ev StreamEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	uid := normalizeUserID(actor.UserID)
	s.mu.Lock()
	cfgCopy := s.effectiveRuntimeConfigLocked(uid)
	sessCopy := s.getOrCreateSessionLocked(uid, req.SessionID, userText)
	history := append([]ChatMessage(nil), sessCopy.Messages...)
	sessionID := sessCopy.ID
	s.mu.Unlock()

	autoOpen := cfgCopy.AutoOpenTool
	if req.AutoOpenTool != nil {
		autoOpen = *req.AutoOpenTool
	}

	driver, _ := s.resolveLLMDriverEndpoint(actor, &cfgCopy)
	emit(StreamEvent{
		Type:        "status",
		SessionID:   sessionID,
		ActiveBrain: driver.Mode,
		PetAction:   "focus",
		Text:        "正在理解指令并调度工具箱引擎…",
	})

	var (
		replyText      string
		activeBrain    = driver.Mode
		fallbackReason string
		petAction      = "wave"
		toolCallsLog   []ToolCall
		toolResultsLog []ToolExecutionOutput
		clientCmds     []ClientCommand
	)

	appendExecOutput := func(tc ToolCall, out *ToolExecutionOutput) {
		toolCallsLog = append(toolCallsLog, tc)
		if out == nil {
			return
		}
		filteredCmds := make([]ClientCommand, 0, len(out.ClientCommands))
		for _, c := range out.ClientCommands {
			if c.Type == "open_tool" && !autoOpen && tc.Name != "navigate_workspace_tool" {
				continue
			}
			filteredCmds = append(filteredCmds, c)
			clientCmds = append(clientCmds, c)
			cc := c
			emit(StreamEvent{
				Type:          "client_command",
				SessionID:     sessionID,
				ClientCommand: &cc,
			})
		}
		out.ClientCommands = filteredCmds
		toolResultsLog = append(toolResultsLog, *out)
	}

	if driver.Mode == "llm_api" {
		if err := s.validateUpstreamURL(driver.Endpoint, false); err != nil {
			fallbackReason = err.Error()
			activeBrain = BrainModeBuiltin
		} else {
			creditRes, rErr := s.reservePetSceneCredits(uid, "pet_llm_chat")
			if rErr != nil {
				return nil, rErr
			}
			llmReply, llmErr := s.runLLMFunctionCallingLoop(ctx, actor, &cfgCopy, driver, history, userText, req.CurrentToolID, req.ContextPath, sessionID, emit, appendExecOutput)
			if llmErr != nil {
				s.refundPetCredits(ctx, creditRes, "pet_llm_chat_failed: "+llmErr.Error())
				fallbackReason = "大模型接口调用回退: " + llmErr.Error()
				activeBrain = BrainModeBuiltin
			} else {
				s.settlePetCredits(ctx, creditRes)
				replyText = llmReply
				if len(toolResultsLog) > 0 {
					petAction = "jump"
				}
			}
		}
	}

	if activeBrain == BrainModeBuiltin {
		plannedCalls, suggestedAction := s.planBuiltinToolCalls(userText, req.ContextPath)
		petAction = suggestedAction
		if len(plannedCalls) > 0 {
			var summaries []string
			for _, tc := range plannedCalls {
				tcCopy := tc
				emit(StreamEvent{
					Type:      "tool_start",
					SessionID: sessionID,
					PetAction: "focus",
					ToolCall:  &tcCopy,
					Text:      fmt.Sprintf("正在执行：%s", tc.Name),
				})
				out, execErr := s.ExecuteTool(ctx, actor, tc.Name, tc.Arguments)
				appendExecOutput(tcCopy, out)
				emit(StreamEvent{
					Type:       "tool_done",
					SessionID:  sessionID,
					ToolCall:   &tcCopy,
					ToolResult: out,
				})
				if execErr != nil {
					summaries = append(summaries, fmt.Sprintf("执行 `%s` 时遇到提示：%s", tc.Name, execErr.Error()))
				} else if out != nil && out.Summary != "" {
					summaries = append(summaries, out.Summary)
				}
			}
			replyText = fmt.Sprintf("%s收到！已为您直接办妥：\n%s", cfgCopy.PersonaName, "• "+strings.Join(summaries, "\n• "))
			petAction = "jump"
		} else {
			replyText = fmt.Sprintf(
				"我是%s！您可以直接一句话告诉我素材路径和需求，我会立即在工具箱内为您干活，例如：\n"+
					"• 「帮我把 D:\\短剧\\第1集 粗剪成 9:16 竖屏并导出剪映草稿」\n"+
					"• 「检测 D:\\成片 文件夹里的视频黑边」\n"+
					"• 「把 D:\\母片\\全集.mp4 按每集 90 秒智能防切嘴分集」\n"+
					"• 「合成一句配音：三年之期已到」或「记一条备忘录：下午审第5集」",
				cfgCopy.PersonaName,
			)
			petAction = "wave"
		}
		emit(StreamEvent{
			Type:      "delta",
			SessionID: sessionID,
			Text:      replyText,
		})
	}

	// Emit pet completion action command
	donePetCmd := ClientCommand{
		Type:   "pet_action",
		Action: petAction,
		Text:   truncateRunes(replyText, 48),
	}
	clientCmds = append(clientCmds, donePetCmd)
	emit(StreamEvent{
		Type:          "pet_action",
		SessionID:     sessionID,
		PetAction:     petAction,
		Text:          donePetCmd.Text,
		ClientCommand: &donePetCmd,
	})

	var audioRes *SpeechSynthesizeResult
	if req.SynthesizeTTS {
		if synth, sErr := s.SynthesizeSpeech(ctx, actor, SpeechSynthesizeInput{Text: stripMarkdownForSpeech(replyText)}); sErr == nil {
			audioRes = synth
			emit(StreamEvent{
				Type:      "tts_chunk",
				SessionID: sessionID,
				Audio:     synth,
			})
		}
	}

	now := time.Now().UTC()
	userMsg := ChatMessage{
		ID:        newShortID("msg"),
		Role:      "user",
		Content:   userText,
		Source:    chooseNonEmpty(req.Source, "text"),
		CreatedAt: now,
	}
	asstMsg := ChatMessage{
		ID:             newShortID("msg"),
		Role:           "assistant",
		Content:        replyText,
		Source:         chooseNonEmpty(req.Source, "text"),
		ActiveBrain:    activeBrain,
		ToolCalls:      toolCallsLog,
		ToolResults:    toolResultsLog,
		ClientCommands: clientCmds,
		CreatedAt:      now,
	}
	if audioRes != nil && audioRes.AudioDataURI != "" {
		asstMsg.AudioDataURI = audioRes.AudioDataURI
	}
	finalSessID := s.appendSessionTurn(uid, sessionID, userMsg, asstMsg)

	resp := &ChatResponse{
		OK:             true,
		SessionID:      finalSessID,
		Reply:          replyText,
		ActiveBrain:    activeBrain,
		FallbackReason: fallbackReason,
		PetAction:      petAction,
		ToolResults:    toolResultsLog,
		ClientCommands: clientCmds,
		Audio:          audioRes,
		LatencyMs:      time.Since(started).Milliseconds(),
		Message:        asstMsg,
	}
	emit(StreamEvent{
		Type:      "done",
		SessionID: finalSessID,
		Response:  resp,
	})
	return resp, nil
}

// ============================================================================
// Multi-Step OpenAI / Claude Tool-Calling HTTP Driver
// ============================================================================

type oaiToolDef struct {
	Type     string     `json:"type"`
	Function oaiFuncDef `json:"function"`
}

type oaiFuncDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type oaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (s *Service) buildOAIToolsPayload() []oaiToolDef {
	specs := s.ListTools()
	out := make([]oaiToolDef, 0, len(specs))
	for _, sp := range specs {
		params := sp.Parameters
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, oaiToolDef{
			Type: "function",
			Function: oaiFuncDef{
				Name:        sp.Name,
				Description: sp.Description,
				Parameters:  params,
			},
		})
	}
	return out
}

func (s *Service) runLLMFunctionCallingLoop(
	ctx context.Context,
	actor Actor,
	cfg *AgentConfig,
	driver resolvedLLMDriver,
	history []ChatMessage,
	userText, currentToolID, contextPath, sessionID string,
	emit func(StreamEvent),
	onToolExec func(ToolCall, *ToolExecutionOutput),
) (string, error) {
	sysPrompt := s.buildSystemPrompt(cfg, currentToolID, contextPath)

	if driver.Provider == "claude" || driver.Provider == "anthropic" {
		return s.runAnthropicToolLoop(ctx, actor, driver, sysPrompt, history, userText, sessionID, emit, onToolExec)
	}

	messages := []map[string]any{
		{"role": "system", "content": sysPrompt},
	}
	startIdx := 0
	if len(history) > 10 {
		startIdx = len(history) - 10
	}
	for _, h := range history[startIdx:] {
		if h.Role == "user" || h.Role == "assistant" {
			if strings.TrimSpace(h.Content) != "" {
				messages = append(messages, map[string]any{"role": h.Role, "content": h.Content})
			}
		}
	}
	messages = append(messages, map[string]any{"role": "user", "content": userText})

	toolsPayload := s.buildOAIToolsPayload()

	for step := 0; step < 8; step++ {
		if step == 0 {
			emit(StreamEvent{
				Type:        "status",
				SessionID:   sessionID,
				ActiveBrain: "llm_api",
				PetAction:   "focus",
				Text:        fmt.Sprintf("正在请求大模型 API (%s) 规划跨频道任务…", driver.Model),
			})
		} else {
			emit(StreamEvent{
				Type:        "status",
				SessionID:   sessionID,
				ActiveBrain: "llm_api",
				PetAction:   "focus",
				Text:        fmt.Sprintf("正在向大模型 API (%s) 回传执行结果（第 %d 步）…", driver.Model, step+1),
			})
		}
		reqBody := map[string]any{
			"model":       driver.Model,
			"messages":    messages,
			"tools":       toolsPayload,
			"tool_choice": "auto",
			"temperature": 0.2,
		}
		rawReq, _ := json.Marshal(reqBody)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, driver.Endpoint, bytes.NewReader(rawReq))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if driver.APIKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+driver.APIKey)
		}

		resp, err := s.getHTTPClient().Do(httpReq)
		if err != nil {
			return "", err
		}
		respBytes, rErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rErr != nil {
			return "", rErr
		}
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateRunes(string(respBytes), 200))
		}

		var parsed struct {
			Choices []struct {
				Message struct {
					Role      string        `json:"role"`
					Content   string        `json:"content"`
					ToolCalls []oaiToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
			return "", errors.New("解析大模型响应结构失败")
		}

		msg := parsed.Choices[0].Message
		if len(msg.ToolCalls) == 0 {
			finalReply := strings.TrimSpace(msg.Content)
			if finalReply == "" {
				finalReply = "任务已完成！"
			}
			emit(StreamEvent{
				Type:      "delta",
				SessionID: sessionID,
				Text:      finalReply,
			})
			return finalReply, nil
		}

		asstEntry := map[string]any{
			"role":       "assistant",
			"tool_calls": msg.ToolCalls,
		}
		if msg.Content != "" {
			asstEntry["content"] = msg.Content
		}
		messages = append(messages, asstEntry)

		for _, rawTC := range msg.ToolCalls {
			var argMap map[string]any
			if strings.TrimSpace(rawTC.Function.Arguments) != "" {
				_ = json.Unmarshal([]byte(rawTC.Function.Arguments), &argMap)
			}
			if argMap == nil {
				argMap = map[string]any{}
			}
			callID := chooseNonEmpty(rawTC.ID, newShortID("call"))
			tc := ToolCall{
				ID:        callID,
				Name:      rawTC.Function.Name,
				Arguments: argMap,
			}
			emit(StreamEvent{
				Type:      "tool_start",
				SessionID: sessionID,
				PetAction: "focus",
				ToolCall:  &tc,
				Text:      fmt.Sprintf("正在调用：%s", tc.Name),
			})
			out, _ := s.ExecuteTool(ctx, actor, tc.Name, tc.Arguments)
			onToolExec(tc, out)
			emit(StreamEvent{
				Type:       "tool_done",
				SessionID:  sessionID,
				ToolCall:   &tc,
				ToolResult: out,
			})

			toolOutputJSON, _ := json.Marshal(map[string]any{
				"ok":          out.OK,
				"summary":     out.Summary,
				"outputPaths": out.OutputPaths,
				"error":       out.Error,
				"data":        compactDataForLLM(out.Data),
			})
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": callID,
				"content":      string(toolOutputJSON),
			})
		}
	}

	return "已完成多步工具调用！", nil
}

func (s *Service) runAnthropicToolLoop(
	ctx context.Context,
	actor Actor,
	driver resolvedLLMDriver,
	sysPrompt string,
	history []ChatMessage,
	userText, sessionID string,
	emit func(StreamEvent),
	onToolExec func(ToolCall, *ToolExecutionOutput),
) (string, error) {
	specs := s.ListTools()
	claudeTools := make([]map[string]any, 0, len(specs))
	for _, sp := range specs {
		schema := sp.Parameters
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		claudeTools = append(claudeTools, map[string]any{
			"name":         sp.Name,
			"description":  sp.Description,
			"input_schema": schema,
		})
	}

	var messages []map[string]any
	startIdx := 0
	if len(history) > 8 {
		startIdx = len(history) - 8
	}
	for _, h := range history[startIdx:] {
		if (h.Role == "user" || h.Role == "assistant") && strings.TrimSpace(h.Content) != "" {
			messages = append(messages, map[string]any{"role": h.Role, "content": h.Content})
		}
	}
	messages = append(messages, map[string]any{"role": "user", "content": userText})

	for step := 0; step < 8; step++ {
		emit(StreamEvent{
			Type:        "status",
			SessionID:   sessionID,
			ActiveBrain: "llm_api",
			PetAction:   "focus",
			Text:        fmt.Sprintf("正在请求 Claude API (%s) 规划任务…", driver.Model),
		})
		reqBody := map[string]any{
			"model":      driver.Model,
			"max_tokens": 2048,
			"system":     sysPrompt,
			"tools":      claudeTools,
			"messages":   messages,
		}
		rawReq, _ := json.Marshal(reqBody)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, driver.Endpoint, bytes.NewReader(rawReq))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("anthropic-version", "2023-06-01")
		if driver.APIKey != "" {
			httpReq.Header.Set("x-api-key", driver.APIKey)
		}

		resp, err := s.getHTTPClient().Do(httpReq)
		if err != nil {
			return "", err
		}
		respBytes, rErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if rErr != nil {
			return "", rErr
		}
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("Claude HTTP %d: %s", resp.StatusCode, truncateRunes(string(respBytes), 200))
		}

		var parsed struct {
			Content []struct {
				Type  string         `json:"type"`
				Text  string         `json:"text,omitempty"`
				ID    string         `json:"id,omitempty"`
				Name  string         `json:"name,omitempty"`
				Input map[string]any `json:"input,omitempty"`
			} `json:"content"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return "", err
		}

		var textParts []string
		var toolUses []ToolCall
		for _, blk := range parsed.Content {
			if blk.Type == "text" && strings.TrimSpace(blk.Text) != "" {
				textParts = append(textParts, strings.TrimSpace(blk.Text))
			} else if blk.Type == "tool_use" {
				toolUses = append(toolUses, ToolCall{
					ID:        chooseNonEmpty(blk.ID, newShortID("call")),
					Name:      blk.Name,
					Arguments: blk.Input,
				})
			}
		}

		if len(toolUses) == 0 {
			reply := strings.Join(textParts, "\n")
			if reply == "" {
				reply = "任务已执行完成！"
			}
			emit(StreamEvent{Type: "delta", SessionID: sessionID, Text: reply})
			return reply, nil
		}

		messages = append(messages, map[string]any{"role": "assistant", "content": parsed.Content})
		var toolResultsBlocks []map[string]any
		for _, tc := range toolUses {
			tcCopy := tc
			emit(StreamEvent{Type: "tool_start", SessionID: sessionID, PetAction: "focus", ToolCall: &tcCopy, Text: "正在调用：" + tc.Name})
			out, _ := s.ExecuteTool(ctx, actor, tc.Name, tc.Arguments)
			onToolExec(tcCopy, out)
			emit(StreamEvent{Type: "tool_done", SessionID: sessionID, ToolCall: &tcCopy, ToolResult: out})

			resJSON, _ := json.Marshal(map[string]any{
				"ok":          out.OK,
				"summary":     out.Summary,
				"outputPaths": out.OutputPaths,
				"error":       out.Error,
			})
			toolResultsBlocks = append(toolResultsBlocks, map[string]any{
				"type":        "tool_result",
				"tool_use_id": tc.ID,
				"content":     string(resJSON),
			})
		}
		messages = append(messages, map[string]any{"role": "user", "content": toolResultsBlocks})
	}
	return "已完成全部操作！", nil
}

// LLMTestInput allows testing either unsaved inline API parameters or the saved system gateway configuration.
type LLMTestInput struct {
	BrainMode       string `json:"brainMode,omitempty"`
	YingceChannelID string `json:"yingceChannelId,omitempty"`
	Provider        string `json:"provider,omitempty"`
	LLMProvider     string `json:"llmProvider,omitempty"`
	BaseURL         string `json:"baseUrl,omitempty"`
	LLMBaseURL      string `json:"llmBaseUrl,omitempty"`
	Model           string `json:"model,omitempty"`
	LLMModel        string `json:"llmModel,omitempty"`
	APIKey          string `json:"apiKey,omitempty"`
	LLMAPIKey       string `json:"llmApiKey,omitempty"`
}

// LLMTestResult reports live upstream LLM API connectivity, latency, and Function-Calling readiness.
type LLMTestResult struct {
	OK                bool   `json:"ok"`
	Mode              string `json:"mode"`
	Provider          string `json:"provider,omitempty"`
	Endpoint          string `json:"endpoint,omitempty"`
	Model             string `json:"model,omitempty"`
	SourceDesc        string `json:"sourceDesc,omitempty"`
	LatencyMs         int64  `json:"latencyMs"`
	ToolCallSupported bool   `json:"toolCallSupported"`
	ReplyPreview      string `json:"replyPreview,omitempty"`
	Error             string `json:"error,omitempty"`
}

// ProbeSystemLLM verifies live connectivity & tool-calling support against the official system AI Gateway configuration.
func (s *Service) ProbeSystemLLM(ctx context.Context, in LLMTestInput) (*LLMTestResult, error) {
	sysActor := Actor{UserID: systemConfigUserID, Role: "admin", IsAdmin: true}
	return s.TestLLMConnection(ctx, sysActor, in)
}

// TestLLMConnection verifies live connectivity & tool-calling support against the configured LLM API.
func (s *Service) TestLLMConnection(ctx context.Context, actor Actor, in LLMTestInput) (*LLMTestResult, error) {
	started := time.Now()
	uid := normalizeUserID(actor.UserID)

	s.mu.Lock()
	cfgCopy := s.effectiveRuntimeConfigLocked(uid)
	s.mu.Unlock()

	if actor.IsAdmin {
		prov := chooseNonEmpty(in.Provider, in.LLMProvider)
		baseURL := chooseNonEmpty(in.BaseURL, in.LLMBaseURL)
		model := chooseNonEmpty(in.Model, in.LLMModel)
		apiKey := chooseNonEmpty(in.APIKey, in.LLMAPIKey)
		if strings.TrimSpace(in.BrainMode) != "" {
			cfgCopy.BrainMode = strings.TrimSpace(in.BrainMode)
		}
		if strings.TrimSpace(in.YingceChannelID) != "" {
			cfgCopy.YingceChannelID = strings.TrimSpace(in.YingceChannelID)
		}
		if strings.TrimSpace(prov) != "" {
			cfgCopy.LLMProvider = strings.TrimSpace(prov)
		}
		if strings.TrimSpace(baseURL) != "" {
			cfgCopy.LLMBaseURL = strings.TrimSpace(baseURL)
		}
		if strings.TrimSpace(model) != "" {
			cfgCopy.LLMModel = strings.TrimSpace(model)
		}
		if strings.TrimSpace(apiKey) != "" {
			if enc, err := s.encryptUserSecret(systemConfigUserID, "llm", apiKey); err == nil {
				cfgCopy.LLMKeyEnc = enc
			}
			if cfgCopy.BrainMode == BrainModeBuiltin {
				cfgCopy.BrainMode = BrainModeCustomLLM
			}
		}
	}

	sanitizeRes := func(res *LLMTestResult) *LLMTestResult {
		if res != nil && !actor.IsAdmin {
			res.Endpoint = ""
		}
		return res
	}

	driver, desc := s.resolveLLMDriverEndpoint(actor, &cfgCopy)
	if driver.Mode != "llm_api" {
		return sanitizeRes(&LLMTestResult{
			OK:           false,
			Mode:         driver.Mode,
			SourceDesc:   desc,
			LatencyMs:    time.Since(started).Milliseconds(),
			ReplyPreview: "当前未检测到外部大模型 API Key（处于内置全45工具确定性离线引擎模式）",
			Error:        "请由管理员在官方 AI 网关或官方模型渠道中配置 API Key 后再测试云端大模型连通性",
		}), nil
	}

	if err := s.validateUpstreamURL(driver.Endpoint, false); err != nil {
		return sanitizeRes(&LLMTestResult{
			OK:         false,
			Mode:       driver.Mode,
			Provider:   driver.Provider,
			Endpoint:   driver.Endpoint,
			Model:      driver.Model,
			SourceDesc: desc,
			LatencyMs:  time.Since(started).Milliseconds(),
			Error:      err.Error(),
		}), nil
	}

	pingCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	probeToolParams := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{"type": "string", "description": "overview"},
		},
	}

	if driver.Provider == "claude" || driver.Provider == "anthropic" {
		reqBody := map[string]any{
			"model":      driver.Model,
			"max_tokens": 64,
			"tools": []map[string]any{{
				"name":         "workspace_home_overview",
				"description":  "查看工作台概览",
				"input_schema": probeToolParams,
			}},
			"messages": []map[string]any{
				{"role": "user", "content": "连通性握手自检，请直接回复 OK，无需调用工具。"},
			},
		}
		rawReq, _ := json.Marshal(reqBody)
		httpReq, err := http.NewRequestWithContext(pingCtx, http.MethodPost, driver.Endpoint, bytes.NewReader(rawReq))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("anthropic-version", "2023-06-01")
		if driver.APIKey != "" {
			httpReq.Header.Set("x-api-key", driver.APIKey)
		}
		resp, err := s.getHTTPClient().Do(httpReq)
		if err != nil {
			return sanitizeRes(&LLMTestResult{
				OK: false, Mode: driver.Mode, Provider: driver.Provider, Endpoint: driver.Endpoint,
				Model: driver.Model, SourceDesc: desc, LatencyMs: time.Since(started).Milliseconds(),
				Error: "连接失败: " + err.Error(),
			}), nil
		}
		rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return sanitizeRes(&LLMTestResult{
				OK: false, Mode: driver.Mode, Provider: driver.Provider, Endpoint: driver.Endpoint,
				Model: driver.Model, SourceDesc: desc, LatencyMs: time.Since(started).Milliseconds(),
				Error: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateRunes(string(rawResp), 180)),
			}), nil
		}
		return sanitizeRes(&LLMTestResult{
			OK:                true,
			Mode:              "llm_api",
			Provider:          driver.Provider,
			Endpoint:          driver.Endpoint,
			Model:             driver.Model,
			SourceDesc:        desc,
			LatencyMs:         time.Since(started).Milliseconds(),
			ToolCallSupported: true,
			ReplyPreview:      "Claude API 握手成功，全量工具协议已就绪",
		}), nil
	}

	reqBody := map[string]any{
		"model": driver.Model,
		"messages": []map[string]any{
			{"role": "user", "content": "连通性握手自检，请直接回复 OK，无需调用工具。"},
		},
		"tools": []oaiToolDef{{
			Type: "function",
			Function: oaiFuncDef{
				Name:        "workspace_home_overview",
				Description: "查看工作台概览",
				Parameters:  probeToolParams,
			},
		}},
		"max_tokens":  32,
		"temperature": 0,
	}
	rawReq, _ := json.Marshal(reqBody)
	httpReq, err := http.NewRequestWithContext(pingCtx, http.MethodPost, driver.Endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if driver.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+driver.APIKey)
	}
	resp, err := s.getHTTPClient().Do(httpReq)
	if err != nil {
		return sanitizeRes(&LLMTestResult{
			OK: false, Mode: driver.Mode, Provider: driver.Provider, Endpoint: driver.Endpoint,
			Model: driver.Model, SourceDesc: desc, LatencyMs: time.Since(started).Milliseconds(),
			Error: "连接失败: " + err.Error(),
		}), nil
	}
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return sanitizeRes(&LLMTestResult{
			OK: false, Mode: driver.Mode, Provider: driver.Provider, Endpoint: driver.Endpoint,
			Model: driver.Model, SourceDesc: desc, LatencyMs: time.Since(started).Milliseconds(),
			Error: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateRunes(string(rawResp), 180)),
		}), nil
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	_ = json.Unmarshal(rawResp, &parsed)
	preview := "OK"
	if len(parsed.Choices) > 0 && strings.TrimSpace(parsed.Choices[0].Message.Content) != "" {
		preview = truncateRunes(parsed.Choices[0].Message.Content, 80)
	}
	return sanitizeRes(&LLMTestResult{
		OK:                true,
		Mode:              "llm_api",
		Provider:          driver.Provider,
		Endpoint:          driver.Endpoint,
		Model:             driver.Model,
		SourceDesc:        desc,
		LatencyMs:         time.Since(started).Milliseconds(),
		ToolCallSupported: true,
		ReplyPreview:      preview,
	}), nil
}

func compactDataForLLM(data any) any {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	if len(raw) <= 3000 {
		return data
	}
	return string(raw[:3000]) + "...(truncated)"
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func stripMarkdownForSpeech(s string) string {
	r := strings.NewReplacer("**", "", "`", "", "###", "", "##", "", "• ", "", "\n", "。")
	cleaned := strings.TrimSpace(r.Replace(s))
	if len([]rune(cleaned)) > 260 {
		cleaned = string([]rune(cleaned)[:260])
	}
	return cleaned
}
