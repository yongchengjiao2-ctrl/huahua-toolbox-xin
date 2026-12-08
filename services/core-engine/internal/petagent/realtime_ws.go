package petagent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/ws"
)

type wsIncomingMsg struct {
	Type            string `json:"type"`
	SessionID       string `json:"sessionId,omitempty"`
	Text            string `json:"text,omitempty"`
	Audio           string `json:"audio,omitempty"` // base64 PCM16 little-endian mono
	SampleRate      int    `json:"sampleRate,omitempty"`
	ContextPath     string `json:"contextPath,omitempty"`
	CurrentToolID   string `json:"currentToolId,omitempty"`
	EngineOverride  string `json:"engine,omitempty"` // optional per-call engine override
	WakeWordEnabled *bool  `json:"wakeWordEnabled,omitempty"`
}

// ServeRealtimeWS handles full-duplex real-time voice & live tool-execution sessions on WS /ws/pet-agent/realtime.
func (s *Service) ServeRealtimeWS(w http.ResponseWriter, r *http.Request, actor Actor) {
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer conn.Close()

	connCtx, connCancel := context.WithCancel(r.Context())
	defer connCancel()

	var sendMu sync.Mutex
	sendJSON := func(payload any) error {
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			return mErr
		}
		sendMu.Lock()
		defer sendMu.Unlock()
		return conn.WriteText(raw)
	}

	s.mu.Lock()
	cfg := s.effectiveRuntimeConfigLocked(actor.UserID)
	s.mu.Unlock()

	requestedEngine := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("engine")))
	if requestedEngine == "" {
		requestedEngine = cfg.Realtime.Engine
	}

	// Attempt native upstream Realtime WebSocket relay when configured as openai_realtime
	if requestedEngine == RealtimeEngineOpenAI {
		rtKey := s.resolveRealtimeKey(actor, &cfg)
		rtURL := chooseNonEmpty(cfg.Realtime.RealtimeURL, "wss://api.openai.com/v1/realtime")
		rtModel := chooseNonEmpty(cfg.Realtime.RealtimeModel, "gpt-4o-realtime-preview")
		fullURL := buildRealtimeModelURL(rtURL, rtModel)

		if rtKey != "" && s.validateUpstreamURL(fullURL, false) == nil {
			upConn, dErr := s.dialUpstreamRealtime(connCtx, fullURL, rtKey)
			if dErr == nil {
				defer upConn.Close()
				s.runOpenAIRealtimeBridge(connCtx, conn, upConn, actor, &cfg, sendJSON)
				return
			}
			_ = sendJSON(map[string]any{
				"type":    "session.notice",
				"message": "原生端到端 Realtime 连接未就绪（" + dErr.Error() + "），已自动无感切换至全双工流式级联实时语音引擎",
			})
		} else {
			_ = sendJSON(map[string]any{
				"type":    "session.notice",
				"message": "尚未配置端到端 Realtime API Key，已启用全双工流式级联实时语音引擎",
			})
		}
	}

	s.runCascadedRealtimeLoop(connCtx, conn, actor, &cfg, sendJSON)
}

func buildRealtimeModelURL(rawURL, model string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return rawURL
	}
	q := u.Query()
	if q.Get("model") == "" && strings.TrimSpace(model) != "" {
		q.Set("model", strings.TrimSpace(model))
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func (s *Service) dialUpstreamRealtime(ctx context.Context, fullURL, apiKey string) (*ws.Conn, error) {
	tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+apiKey)
	hdr.Set("OpenAI-Beta", "realtime=v1")
	return ws.Dial(tctx, fullURL, hdr)
}

// ============================================================================
// Engine A: Cascaded Full-Duplex Realtime Voice Loop (VAD + ASR + Agent + Streaming TTS)
// ============================================================================

func (s *Service) runCascadedRealtimeLoop(
	connCtx context.Context,
	conn *ws.Conn,
	actor Actor,
	initialCfg *AgentConfig,
	sendJSON func(any) error,
) {
	cfg := *initialCfg
	sessionID := ""
	contextPath := ""
	currentToolID := ""
	sampleRate := 16000
	wakeWordEnabled := cfg.Realtime.WakeWordEnabled

	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
		turnSeq    uint64
	)

	cancelActiveTurn := func(notifyClient bool) {
		turnMu.Lock()
		cancel := turnCancel
		turnCancel = nil
		turnSeq++
		turnMu.Unlock()
		if cancel != nil {
			cancel()
			if notifyClient {
				_ = sendJSON(map[string]any{
					"type":      "session.interrupted",
					"petAction": "idle",
				})
			}
		}
	}
	defer cancelActiveTurn(false)

	_ = sendJSON(map[string]any{
		"type":            "session.ready",
		"engine":          RealtimeEngineCascaded,
		"personaName":     cfg.PersonaName,
		"bargeInEnabled":  cfg.Realtime.BargeInEnabled,
		"wakeWordEnabled": wakeWordEnabled,
		"wakeWords":       cfg.Realtime.WakeWords,
		"vadThreshold":    cfg.Realtime.VADThreshold,
	})

	startAgentTurn := func(utterance string) {
		text := strings.TrimSpace(utterance)
		if text == "" {
			return
		}
		if wakeWordEnabled {
			matched, stripped := matchAndStripWakeWord(text, cfg.Realtime.WakeWords)
			if !matched {
				_ = sendJSON(map[string]any{
					"type":    "vad.ignored_no_wakeword",
					"text":    text,
					"message": fmt.Sprintf("等待唤醒词（%s）…", strings.Join(cfg.Realtime.WakeWords, " / ")),
				})
				return
			}
			if stripped != "" {
				text = stripped
			}
		}

		cancelActiveTurn(true)

		turnMu.Lock()
		tctx, tcancel := context.WithCancel(connCtx)
		turnCancel = tcancel
		turnSeq++
		mySeq := turnSeq
		sid := sessionID
		cPath := contextPath
		cTool := currentToolID
		turnMu.Unlock()

		_ = sendJSON(map[string]any{
			"type": "transcript.user",
			"text": text,
		})

		go func() {
			defer tcancel()
			autoOpen := cfg.AutoOpenTool
			resp, err := s.RunChatTurn(tctx, actor, ChatRequest{
				SessionID:     sid,
				Message:       text,
				Source:        "realtime",
				ContextPath:   cPath,
				CurrentToolID: cTool,
				SynthesizeTTS: false, // Sentence-streamed below for minimal time-to-first-audio!
				AutoOpenTool:  &autoOpen,
			}, func(ev StreamEvent) {
				if tctx.Err() != nil {
					return
				}
				_ = sendJSON(ev)
			})
			if err != nil || tctx.Err() != nil || resp == nil {
				if err != nil && tctx.Err() == nil {
					_ = sendJSON(map[string]any{"type": "error", "error": err.Error()})
				}
				return
			}

			turnMu.Lock()
			if sessionID == "" && resp.SessionID != "" {
				sessionID = resp.SessionID
			}
			stillCurrent := (mySeq == turnSeq)
			turnMu.Unlock()
			if !stillCurrent || tctx.Err() != nil {
				return
			}

			// Stream sentence-by-sentence TTS audio so pet starts talking immediately
			sentences := splitIntoSpeechSentences(stripMarkdownForSpeech(resp.Reply))
			for idx, sent := range sentences {
				if tctx.Err() != nil {
					return
				}
				synth, sErr := s.SynthesizeSpeech(tctx, actor, SpeechSynthesizeInput{Text: sent})
				if sErr != nil || tctx.Err() != nil {
					continue
				}
				_ = sendJSON(map[string]any{
					"type":      "response.audio.sentence",
					"sessionId": resp.SessionID,
					"index":     idx,
					"total":     len(sentences),
					"text":      sent,
					"audio":     synth,
				})
			}

			if tctx.Err() == nil {
				_ = sendJSON(map[string]any{
					"type":      "response.done",
					"sessionId": resp.SessionID,
					"response":  resp,
				})
			}
		}()
	}

	// Server-side PCM16 VAD state
	var (
		pcmBuf         []byte
		inSpeech       bool
		lastVoiceAt    time.Time
		speechStarted  time.Time
		vadThreshold   = cfg.Realtime.VADThreshold
		silenceTimeout = time.Duration(cfg.Realtime.SilenceDurationMs) * time.Millisecond
	)
	if vadThreshold <= 0 {
		vadThreshold = 0.022
	}
	if silenceTimeout < 250*time.Millisecond {
		silenceTimeout = 650 * time.Millisecond
	}

	flushPCMUtterance := func() {
		if len(pcmBuf) < sampleRate/2 { // < 0.25s audio ignored as click noise
			pcmBuf = pcmBuf[:0]
			inSpeech = false
			return
		}
		audioCopy := make([]byte, len(pcmBuf))
		copy(audioCopy, pcmBuf)
		pcmBuf = pcmBuf[:0]
		inSpeech = false
		sr := sampleRate

		go func() {
			wav := WrapPCM16ToWAV(audioCopy, sr)
			tr, err := s.TranscribeAudio(connCtx, actor, AudioTranscribeInput{
				AudioBytes: wav,
				FileName:   "realtime_utt.wav",
				MimeType:   "audio/wav",
			})
			if err != nil {
				_ = sendJSON(map[string]any{
					"type":    "asr.fallback_hint",
					"message": err.Error(),
				})
				return
			}
			if strings.TrimSpace(tr.Text) != "" {
				startAgentTurn(tr.Text)
			}
		}()
	}

	for {
		raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var msg wsIncomingMsg
		if jErr := json.Unmarshal(raw, &msg); jErr != nil {
			continue
		}

		switch msg.Type {
		case "ping":
			_ = sendJSON(map[string]any{"type": "pong", "ts": time.Now().UnixMilli()})

		case "session.configure":
			turnMu.Lock()
			if msg.SessionID != "" {
				sessionID = msg.SessionID
			}
			if msg.ContextPath != "" {
				contextPath = msg.ContextPath
			}
			if msg.CurrentToolID != "" {
				currentToolID = msg.CurrentToolID
			}
			if msg.SampleRate >= 8000 && msg.SampleRate <= 48000 {
				sampleRate = msg.SampleRate
			}
			if msg.WakeWordEnabled != nil {
				wakeWordEnabled = *msg.WakeWordEnabled
			}
			turnMu.Unlock()
			_ = sendJSON(map[string]any{"type": "session.configured", "ok": true})

		case "vad.speech_start":
			if cfg.Realtime.BargeInEnabled {
				cancelActiveTurn(true)
			}

		case "response.cancel":
			cancelActiveTurn(true)

		case "asr.interim":
			if cfg.Realtime.BargeInEnabled && strings.TrimSpace(msg.Text) != "" {
				cancelActiveTurn(true)
			}
			_ = sendJSON(map[string]any{
				"type": "transcript.interim",
				"text": msg.Text,
			})

		case "asr.commit", "text.input":
			// Clear any raw PCM buffer to avoid duplicate ASR dispatch when client already committed STT text
			pcmBuf = pcmBuf[:0]
			inSpeech = false
			if msg.ContextPath != "" {
				turnMu.Lock()
				contextPath = msg.ContextPath
				turnMu.Unlock()
			}
			if msg.CurrentToolID != "" {
				turnMu.Lock()
				currentToolID = msg.CurrentToolID
				turnMu.Unlock()
			}
			startAgentTurn(msg.Text)

		case "audio.append":
			if msg.SampleRate >= 8000 && msg.SampleRate <= 48000 {
				sampleRate = msg.SampleRate
			}
			chunk, decErr := base64.StdEncoding.DecodeString(msg.Audio)
			if decErr != nil || len(chunk) == 0 {
				continue
			}
			rms := ComputePCM16RMS(chunk)
			now := time.Now()
			if rms >= vadThreshold {
				if !inSpeech {
					inSpeech = true
					speechStarted = now
					if cfg.Realtime.BargeInEnabled {
						cancelActiveTurn(true)
					}
					_ = sendJSON(map[string]any{"type": "vad.state", "speaking": true, "rms": rms})
				}
				lastVoiceAt = now
				pcmBuf = append(pcmBuf, chunk...)
				// Safety cap: flush if continuous speech exceeds 25 seconds
				if now.Sub(speechStarted) > 25*time.Second {
					flushPCMUtterance()
				}
			} else if inSpeech {
				pcmBuf = append(pcmBuf, chunk...)
				if now.Sub(lastVoiceAt) >= silenceTimeout {
					_ = sendJSON(map[string]any{"type": "vad.state", "speaking": false, "rms": rms})
					flushPCMUtterance()
				}
			}

		case "audio.commit":
			flushPCMUtterance()
		}
	}
}

// ============================================================================
// Engine B: Native End-to-End Multimodal Realtime Relay (OpenAI / Qwen-Omni Realtime)
// ============================================================================

func (s *Service) runOpenAIRealtimeBridge(
	connCtx context.Context,
	clientConn *ws.Conn,
	upConn *ws.Conn,
	actor Actor,
	cfg *AgentConfig,
	sendClientJSON func(any) error,
) {
	var upMu sync.Mutex
	sendUpstream := func(payload any) error {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		upMu.Lock()
		defer upMu.Unlock()
		return upConn.WriteText(raw)
	}

	// Build Realtime function tools from our 46 AgentToolSpec definitions
	specs := s.ListTools()
	rtTools := make([]map[string]any, 0, len(specs))
	for _, sp := range specs {
		params := sp.Parameters
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		rtTools = append(rtTools, map[string]any{
			"type":        "function",
			"name":        sp.Name,
			"description": sp.Description,
			"parameters":  params,
		})
	}

	silenceMs := cfg.Realtime.SilenceDurationMs
	if silenceMs <= 0 {
		silenceMs = 600
	}
	_ = sendUpstream(map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"modalities":                []string{"text", "audio"},
			"instructions":              s.buildSystemPrompt(cfg, "", ""),
			"voice":                     chooseNonEmpty(cfg.Realtime.RealtimeVoice, "shimmer"),
			"input_audio_format":        "pcm16",
			"output_audio_format":       "pcm16",
			"input_audio_transcription": map[string]any{"model": "whisper-1"},
			"turn_detection": map[string]any{
				"type":                "server_vad",
				"threshold":           0.5,
				"prefix_padding_ms":   250,
				"silence_duration_ms": silenceMs,
			},
			"tools":       rtTools,
			"tool_choice": "auto",
		},
	})

	_ = sendClientJSON(map[string]any{
		"type":           "session.ready",
		"engine":         RealtimeEngineOpenAI,
		"personaName":    cfg.PersonaName,
		"bargeInEnabled": true,
		"sampleRate":     24000,
	})

	bridgeCtx, bridgeCancel := context.WithCancel(connCtx)
	defer bridgeCancel()

	// Goroutine reading upstream Realtime events -> client + executing local toolbox functions!
	go func() {
		defer bridgeCancel()
		for {
			raw, err := upConn.ReadMessage()
			if err != nil {
				_ = sendClientJSON(map[string]any{"type": "error", "error": "上游实时语音连接已断开: " + err.Error()})
				_ = clientConn.Close()
				return
			}
			var ev map[string]any
			if json.Unmarshal(raw, &ev) != nil {
				continue
			}
			evType := strField(ev, "type", "")
			switch evType {
			case "input_audio_buffer.speech_started":
				_ = sendClientJSON(map[string]any{"type": "session.interrupted", "petAction": "idle"})

			case "conversation.item.input_audio_transcription.completed":
				if tr := strField(ev, "transcript", ""); tr != "" {
					_ = sendClientJSON(map[string]any{"type": "transcript.user", "text": tr})
				}

			case "response.audio.delta", "response.output_audio.delta":
				if delta := strField(ev, "delta", ""); delta != "" {
					_ = sendClientJSON(map[string]any{
						"type":       "response.pcm24k.delta",
						"audio":      delta,
						"sampleRate": 24000,
					})
				}

			case "response.audio_transcript.delta", "response.text.delta", "response.output_text.delta":
				if delta := strField(ev, "delta", ""); delta != "" {
					_ = sendClientJSON(map[string]any{"type": "delta", "text": delta})
				}

			case "response.function_call_arguments.done":
				callID := strField(ev, "call_id", newShortID("call"))
				fnName := strField(ev, "name", "")
				rawArgs := strField(ev, "arguments", "{}")
				var argMap map[string]any
				_ = json.Unmarshal([]byte(rawArgs), &argMap)
				if argMap == nil {
					argMap = map[string]any{}
				}
				tc := ToolCall{ID: callID, Name: fnName, Arguments: argMap}
				_ = sendClientJSON(StreamEvent{
					Type:      "tool_start",
					PetAction: "focus",
					ToolCall:  &tc,
					Text:      "正在执行工具：" + fnName,
				})
				out, _ := s.ExecuteTool(bridgeCtx, actor, fnName, argMap)
				if out != nil {
					for _, c := range out.ClientCommands {
						if c.Type == "open_tool" && !cfg.AutoOpenTool && fnName != "navigate_workspace_tool" {
							continue
						}
						cc := c
						_ = sendClientJSON(StreamEvent{Type: "client_command", ClientCommand: &cc})
					}
				}
				_ = sendClientJSON(StreamEvent{
					Type:       "tool_done",
					PetAction:  "jump",
					ToolCall:   &tc,
					ToolResult: out,
				})
				outJSON, _ := json.Marshal(map[string]any{
					"ok":          out != nil && out.OK,
					"summary":     out.Summary,
					"outputPaths": out.OutputPaths,
					"error":       out.Error,
				})
				_ = sendUpstream(map[string]any{
					"type": "conversation.item.create",
					"item": map[string]any{
						"type":    "function_call_output",
						"call_id": callID,
						"output":  string(outJSON),
					},
				})
				_ = sendUpstream(map[string]any{"type": "response.create"})

			case "response.done":
				_ = sendClientJSON(map[string]any{"type": "response.done"})

			case "error":
				_ = sendClientJSON(map[string]any{"type": "error", "detail": ev["error"]})
			}
		}
	}()

	// Main loop reading client frames -> upstream Realtime WS
	for {
		raw, err := clientConn.ReadMessage()
		if err != nil {
			return
		}
		var msg wsIncomingMsg
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "ping":
			_ = sendClientJSON(map[string]any{"type": "pong", "ts": time.Now().UnixMilli()})
		case "audio.append":
			if msg.Audio != "" {
				_ = sendUpstream(map[string]any{
					"type":  "input_audio_buffer.append",
					"audio": msg.Audio,
				})
			}
		case "audio.commit":
			_ = sendUpstream(map[string]any{"type": "input_audio_buffer.commit"})
			_ = sendUpstream(map[string]any{"type": "response.create"})
		case "response.cancel", "vad.speech_start":
			_ = sendUpstream(map[string]any{"type": "response.cancel"})
		case "text.input", "asr.commit":
			if strings.TrimSpace(msg.Text) != "" {
				_ = sendClientJSON(map[string]any{"type": "transcript.user", "text": msg.Text})
				_ = sendUpstream(map[string]any{
					"type": "conversation.item.create",
					"item": map[string]any{
						"type": "message",
						"role": "user",
						"content": []map[string]any{
							{"type": "input_text", "text": msg.Text},
						},
					},
				})
				_ = sendUpstream(map[string]any{"type": "response.create"})
			}
		}
	}
}

// ============================================================================
// Wake-Word & Sentence Splitting Helpers
// ============================================================================

func matchAndStripWakeWord(text string, wakeWords []string) (bool, string) {
	trimmed := strings.TrimSpace(text)
	if len(wakeWords) == 0 {
		return true, trimmed
	}
	low := strings.ToLower(trimmed)
	for _, w := range wakeWords {
		wl := strings.ToLower(strings.TrimSpace(w))
		if wl == "" {
			continue
		}
		if idx := strings.Index(low, wl); idx >= 0 {
			after := strings.TrimLeft(trimmed[idx+len(w):], " ，,。！!？?：:、")
			if after == "" {
				return true, "你好"
			}
			return true, after
		}
	}
	return false, trimmed
}

func splitIntoSpeechSentences(text string) []string {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	for _, r := range cleaned {
		cur.WriteRune(r)
		if (r == '。' || r == '！' || r == '？' || r == '；' || r == '\n' || r == '!' || r == '?') && cur.Len() >= 18 {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
		}
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		out = append(out, tail)
	}
	if len(out) > 6 {
		mergedTail := strings.Join(out[5:], " ")
		out = append(out[:5], mergedTail)
	}
	return out
}
