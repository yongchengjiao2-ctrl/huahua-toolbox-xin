package petagent

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
)

// ResolveActorFunc extracts the authenticated Actor from an incoming HTTP/WS request.
type ResolveActorFunc func(w http.ResponseWriter, r *http.Request) (Actor, bool)

// RegisterRoutes mounts all Pet AI Agent REST, SSE, Voice, and Realtime WebSocket endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux, resolveActor ResolveActorFunc) {
	writeJSON := func(w http.ResponseWriter, status int, payload any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(payload)
	}
	writeErr := func(w http.ResponseWriter, status int, msg string) {
		writeJSON(w, status, map[string]any{"ok": false, "error": msg})
	}

	withActor := func(fn func(w http.ResponseWriter, r *http.Request, actor Actor)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			actor, ok := resolveActor(w, r)
			if !ok {
				return
			}
			actor.Token = auth.ExtractTokenFromRequest(r)
			actor.MachineID = strings.TrimSpace(r.Header.Get("X-Huahua-Machine-Id"))
			fn(w, r, actor)
		}
	}

	// 1. Config & Capabilities
	mux.HandleFunc("/api/v1/pet-agent/config", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		switch r.Method {
		case http.MethodGet:
			cfg := s.GetConfigView(actor)
			caps := s.ProbeVoiceCapabilities(r.Context(), actor)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"config":            cfg,
				"voiceCapabilities": caps,
			})
		case http.MethodPost, http.MethodPut:
			var in AgentConfigUpdateInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&in); err != nil {
				writeErr(w, http.StatusBadRequest, "配置参数格式无效: "+err.Error())
				return
			}
			updated, err := s.UpdateConfig(actor, in)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			caps := s.ProbeVoiceCapabilities(r.Context(), actor)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"config":            updated,
				"voiceCapabilities": caps,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, POST or PUT required")
		}
	}))

	// 2. All 45+ Toolbox Agent Tools Registry & Direct Execution
	mux.HandleFunc("/api/v1/pet-agent/tools", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		tools := s.ListTools()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"count": len(tools),
			"tools": tools,
		})
	}))

	mux.HandleFunc("/api/v1/pet-agent/tools/execute", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		out, err := s.ExecuteTool(r.Context(), actor, req.Name, req.Arguments)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, out)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}))

	// 3. Conversation Sessions
	mux.HandleFunc("/api/v1/pet-agent/sessions", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		switch r.Method {
		case http.MethodGet:
			list := s.ListSessions(actor.UserID)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sessions": list})
		case http.MethodPost:
			var req struct {
				Title string `json:"title"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			sess := s.CreateNewSession(actor.UserID, req.Title)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess})
		case http.MethodDelete:
			sid := strings.TrimSpace(r.URL.Query().Get("sessionId"))
			removed := s.DeleteSession(actor.UserID, sid)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, POST or DELETE required")
		}
	}))

	// 4. Synchronous Chat Turn
	mux.HandleFunc("/api/v1/pet-agent/chat", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req ChatRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		resp, err := s.RunChatTurn(r.Context(), actor, req, nil)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	// 5. Real-Time SSE Streaming Chat + Live Tool Execution Stream
	mux.HandleFunc("/api/v1/pet-agent/chat/stream", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req ChatRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			resp, err := s.RunChatTurn(r.Context(), actor, req, nil)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, resp)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		sendSSE := func(ev StreamEvent) {
			raw, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		}

		_, err := s.RunChatTurn(r.Context(), actor, req, sendSSE)
		if err != nil {
			sendSSE(StreamEvent{Type: "error", Error: err.Error()})
		}
	}))

	// 6. Voice Status, ASR Transcription & TTS Synthesis
	mux.HandleFunc("/api/v1/pet-agent/voice/status", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		caps := s.ProbeVoiceCapabilities(r.Context(), actor)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "capabilities": caps})
	}))

	mux.HandleFunc("/api/v1/pet-agent/voice/transcribe", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var in AudioTranscribeInput
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if strings.HasPrefix(ct, "multipart/form-data") {
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				writeErr(w, http.StatusBadRequest, "解析音频表单失败: "+err.Error())
				return
			}
			f, hdr, err := r.FormFile("file")
			if err != nil {
				writeErr(w, http.StatusBadRequest, "缺少音频文件字段 file")
				return
			}
			defer f.Close()
			raw, err := io.ReadAll(f)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取音频数据失败")
				return
			}
			in.AudioBytes = raw
			in.FileName = hdr.Filename
			in.MimeType = hdr.Header.Get("Content-Type")
			in.Language = r.FormValue("language")
			in.Prompt = r.FormValue("prompt")
		} else {
			var body struct {
				AudioBase64 string `json:"audioBase64"`
				FileName    string `json:"fileName"`
				MimeType    string `json:"mimeType"`
				Language    string `json:"language"`
				Prompt      string `json:"prompt"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&body); err != nil {
				writeErr(w, http.StatusBadRequest, "请求参数格式无效")
				return
			}
			rawB64 := strings.TrimSpace(body.AudioBase64)
			if idx := strings.Index(rawB64, ","); idx >= 0 && strings.HasPrefix(rawB64, "data:") {
				rawB64 = rawB64[idx+1:]
			}
			decoded, err := base64.StdEncoding.DecodeString(rawB64)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "音频 Base64 解码失败")
				return
			}
			in.AudioBytes = decoded
			in.FileName = body.FileName
			in.MimeType = body.MimeType
			in.Language = body.Language
			in.Prompt = body.Prompt
		}

		res, err := s.TranscribeAudio(r.Context(), actor, in)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/pet-agent/voice/synthesize", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var in SpeechSynthesizeInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		res, err := s.SynthesizeSpeech(r.Context(), actor, in)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	// 7. Live LLM API Connectivity & Function-Calling Probe + Local Folder Browser
	mux.HandleFunc("/api/v1/pet-agent/test-llm", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var in LLMTestInput
		_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in)
		res, err := s.TestLLMConnection(r.Context(), actor, in)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/pet-agent/browse-dirs", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		res, err := s.BrowseLocalDirectories(actor, r.URL.Query().Get("path"))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	// 8. Full-Duplex Real-Time Voice & Tool Execution WebSocket
	mux.HandleFunc("/ws/pet-agent/realtime", withActor(func(w http.ResponseWriter, r *http.Request, actor Actor) {
		s.ServeRealtimeWS(w, r, actor)
	}))
}
