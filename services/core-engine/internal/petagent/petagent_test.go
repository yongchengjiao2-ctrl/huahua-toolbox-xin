package petagent

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/ws"
)

func TestPathExtractionAndWakeWordAndPCMHelpers(t *testing.T) {
	paths := extractPathsFromText(`花花，帮我把 "D:\短剧素材\霸总第1集" 粗剪导出到 E:\成片输出`, "")
	if len(paths) != 2 || paths[0] != `D:\短剧素材\霸总第1集` || paths[1] != `E:\成片输出` {
		t.Fatalf("unexpected Windows path extraction: %+v", paths)
	}

	unixPaths := extractPathsFromText("请检测 /tmp/review_videos 黑边", "")
	if len(unixPaths) != 1 || unixPaths[0] != "/tmp/review_videos" {
		t.Fatalf("unexpected Unix path extraction: %+v", unixPaths)
	}

	matched, stripped := matchAndStripWakeWord("花花，帮我查一下今天赚了多少秒薪", []string{"花花", "小花"})
	if !matched || stripped != "帮我查一下今天赚了多少秒薪" {
		t.Fatalf("unexpected wake word strip: matched=%v stripped=%q", matched, stripped)
	}
	noMatch, _ := matchAndStripWakeWord("今天天气真不错", []string{"花花"})
	if noMatch {
		t.Fatalf("expected non-wake utterance to be ignored")
	}

	// Verify PCM16 RMS & WAV header
	samples := make([]byte, 3200)
	for i := 0; i < len(samples); i += 2 {
		binary.LittleEndian.PutUint16(samples[i:i+2], uint16(16384))
	}
	rms := ComputePCM16RMS(samples)
	if rms < 0.49 || rms > 0.51 {
		t.Fatalf("expected ~0.50 RMS for half-scale PCM16, got %f", rms)
	}
	wav := WrapPCM16ToWAV(samples, 24000)
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || len(wav) != 44+len(samples) {
		t.Fatalf("invalid WAV wrapper header/len=%d", len(wav))
	}
}

func TestAnthropicToolLoopAndServerModeSSRFGuard(t *testing.T) {
	var step int32
	mockClaude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&step, 1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{{
					"type":  "tool_use",
					"id":    "toolu_01",
					"name":  "memo_knowledge_manage",
					"input": map[string]any{"action": "save", "title": "Claude备忘", "content": "测试通过"},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{
				"type": "text",
				"text": "已通过 Claude 工具调用为您保存备忘录！",
			}},
		})
	}))
	defer mockClaude.Close()

	tmp := t.TempDir()
	stSvc, err := studio.NewService(studio.Config{DataDir: filepath.Join(tmp, "studio"), Mode: "local"})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(Dependencies{
		DataDir: filepath.Join(tmp, "data"),
		Mode:    "local",
		Studio:  stSvc,
	})
	if err != nil {
		t.Fatal(err)
	}

	actor := Actor{UserID: "local-admin", DisplayName: "测试员", IsAdmin: true}
	bm := BrainModeCustomLLM
	prov := "claude"
	baseURL := mockClaude.URL + "/v1"
	model := "claude-3-5-sonnet-latest"
	apiKey := "sk-ant-test123456"
	if _, err := svc.UpdateConfig(actor, AgentConfigUpdateInput{
		BrainMode:   &bm,
		LLMProvider: &prov,
		LLMBaseURL:  &baseURL,
		LLMModel:    &model,
		LLMAPIKey:   &apiKey,
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := svc.RunChatTurn(context.Background(), actor, ChatRequest{
		Message: "记一条 Claude 备忘",
	}, nil)
	if err != nil {
		t.Fatalf("Claude RunChatTurn failed: %v", err)
	}
	if resp.ActiveBrain != "llm_api" || len(resp.ToolResults) != 1 || !resp.ToolResults[0].OK {
		t.Fatalf("unexpected Claude tool execution result: %+v", resp)
	}

	// Verify server mode SSRF protection blocks loopback upstream URL
	srvModeSvc, err := NewService(Dependencies{
		DataDir: filepath.Join(tmp, "srv_data"),
		Mode:    "server",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srvModeSvc.validateUpstreamURL("http://127.0.0.1:11434/v1/chat/completions", false); err == nil {
		t.Fatalf("expected server mode SSRF guard to reject 127.0.0.1")
	}
	if err := srvModeSvc.validateUpstreamURL("http://192.168.1.10:8000/v1/chat/completions", false); err == nil {
		t.Fatalf("expected server mode SSRF guard to reject RFC1918 private IP")
	}
}

func TestOpenAIRealtimeWebSocketBridge_LiveToolCallAndAudioRelay(t *testing.T) {
	// Mock upstream OpenAI Realtime WebSocket server
	mockRealtimeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upConn, err := ws.Upgrade(w, r)
		if err != nil {
			return
		}
		defer upConn.Close()

		// 1. Expect session.update with tools registered
		initMsg, err := upConn.ReadMessage()
		if err != nil || !strings.Contains(string(initMsg), "session.update") || !strings.Contains(string(initMsg), "edit_video_project") {
			t.Errorf("expected session.update with toolbox tools, got: %s (err=%v)", string(initMsg), err)
			return
		}

		// 2. Read client audio or text trigger, then emit function_call_arguments.done
		_, err = upConn.ReadMessage()
		if err != nil {
			return
		}

		fnDone, _ := json.Marshal(map[string]any{
			"type":      "response.function_call_arguments.done",
			"call_id":   "rt_call_99",
			"name":      "memo_knowledge_manage",
			"arguments": `{"action":"save","title":"实时语音备忘","content":"边说话边自动记下"}`,
		})
		_ = upConn.WriteText(fnDone)

		// 3. Expect conversation.item.create (function_call_output) + response.create from core-engine
		itemMsg, err := upConn.ReadMessage()
		if err != nil || !strings.Contains(string(itemMsg), "function_call_output") {
			t.Errorf("expected function_call_output back to upstream, got: %s", string(itemMsg))
			return
		}
		_, _ = upConn.ReadMessage() // response.create

		// 4. Stream PCM24k audio delta + response.done back to client
		pcmDelta := base64.StdEncoding.EncodeToString(make([]byte, 480))
		audioEv, _ := json.Marshal(map[string]any{
			"type":  "response.audio.delta",
			"delta": pcmDelta,
		})
		_ = upConn.WriteText(audioEv)
		doneEv, _ := json.Marshal(map[string]any{"type": "response.done"})
		_ = upConn.WriteText(doneEv)
	}))
	defer mockRealtimeUpstream.Close()

	tmp := t.TempDir()
	stSvc, _ := studio.NewService(studio.Config{DataDir: filepath.Join(tmp, "studio"), Mode: "local"})
	svc, err := NewService(Dependencies{
		DataDir: filepath.Join(tmp, "data"),
		Mode:    "local",
		Studio:  stSvc,
	})
	if err != nil {
		t.Fatal(err)
	}

	actor := Actor{UserID: "local-admin", DisplayName: "测试员", IsAdmin: true}
	rtEng := RealtimeEngineOpenAI
	rtURL := "ws" + strings.TrimPrefix(mockRealtimeUpstream.URL, "http")
	rtKey := "sk-rt-live-key"
	if _, err := svc.UpdateConfig(actor, AgentConfigUpdateInput{
		RealtimeEngine: &rtEng,
		RealtimeURL:    &rtURL,
		RealtimeAPIKey: &rtKey,
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, func(w http.ResponseWriter, r *http.Request) (Actor, bool) {
		return actor, true
	})
	gwSrv := httptest.NewServer(mux)
	defer gwSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	clientConn, err := ws.Dial(ctx, "ws"+strings.TrimPrefix(gwSrv.URL, "http")+"/ws/pet-agent/realtime", nil)
	if err != nil {
		t.Fatalf("dial gateway realtime ws: %v", err)
	}
	defer clientConn.Close()

	// Read session.ready (engine=openai_realtime)
	readyRaw, err := clientConn.ReadMessage()
	if err != nil || !strings.Contains(string(readyRaw), `"openai_realtime"`) {
		t.Fatalf("expected openai_realtime session.ready, got: %s (err=%v)", string(readyRaw), err)
	}

	// Send audio chunk to trigger upstream function call + PCM24k audio response
	appendMsg, _ := json.Marshal(map[string]any{
		"type":  "audio.append",
		"audio": base64.StdEncoding.EncodeToString(make([]byte, 640)),
	})
	_ = clientConn.WriteText(appendMsg)

	var gotToolDone, gotPCMDelta, gotDone bool
	for !(gotToolDone && gotPCMDelta && gotDone) {
		frame, rErr := clientConn.ReadMessage()
		if rErr != nil {
			t.Fatalf("read bridge frame: %v", rErr)
		}
		var ev map[string]any
		_ = json.Unmarshal(frame, &ev)
		switch ev["type"] {
		case "tool_done":
			gotToolDone = true
		case "response.pcm24k.delta":
			gotPCMDelta = true
		case "response.done":
			gotDone = true
		}
	}
}
