package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/petagent"
	"huahua-toolbox/core-engine/internal/ws"
)

func TestPetAgent_All45CatalogToolsCovered(t *testing.T) {
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()

	catalogTools := catalog.AllTools()
	if len(catalogTools) != 45 {
		t.Fatalf("expected 45 catalog tools, got %d", len(catalogTools))
	}

	agentTools := app.PetAgent.ListTools()
	covered := make(map[string]string)
	for _, spec := range agentTools {
		for _, cid := range spec.CatalogToolIDs {
			covered[cid] = spec.Name
		}
	}

	for _, ct := range catalogTools {
		if covered[ct.ID] == "" {
			t.Errorf("catalog tool %q (%s) is NOT covered by any Pet Agent tool!", ct.ID, ct.Name)
		}
	}
}

func TestPetAgent_OneSentenceEditingAndMultiDomainExecution(t *testing.T) {
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// Seed demo workspace so real media clips exist on disk, and also create a custom user media directory
	seedResp, err := http.Post(srv.URL+"/api/v1/editing/sandbox/seed", "application/json", strings.NewReader(`{}`))
	if err != nil || seedResp.StatusCode != http.StatusOK {
		t.Fatalf("seed workspace failed: err=%v", err)
	}
	_ = seedResp.Body.Close()

	mediaFolder := filepath.Join(tmp, "user_clips")
	if err := os.MkdirAll(mediaFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	// Create a valid 16kHz WAV file + SRT subtitle inside mediaFolder so Pet Agent scans & imports real media
	pcm := make([]byte, 16000*2*2) // 2 seconds mono 16kHz
	wavData := petagent.WrapPCM16ToWAV(pcm, 16000)
	if err := os.WriteFile(filepath.Join(mediaFolder, "ep01_dialogue.wav"), wavData, 0o644); err != nil {
		t.Fatal(err)
	}
	srtText := "1\n00:00:00,000 --> 00:00:01,800\n三年之期已到，恭迎龙王归位！\n"
	if err := os.WriteFile(filepath.Join(mediaFolder, "ep01.srt"), []byte(srtText), 0o644); err != nil {
		t.Fatal(err)
	}

	postChat := func(msg string) petagent.ChatResponse {
		t.Helper()
		rawReq, _ := json.Marshal(petagent.ChatRequest{Message: msg})
		r, rErr := http.Post(srv.URL+"/api/v1/pet-agent/chat", "application/json", bytes.NewReader(rawReq))
		if rErr != nil {
			t.Fatalf("POST /api/v1/pet-agent/chat error: %v", rErr)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			var errMap map[string]any
			_ = json.NewDecoder(r.Body).Decode(&errMap)
			t.Fatalf("POST /api/v1/pet-agent/chat status=%d err=%v", r.StatusCode, errMap)
		}
		var out petagent.ChatResponse
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("decode ChatResponse: %v", err)
		}
		return out
	}

	// 1. Single sentence telling the Pet Agent a path -> directly edits & exports Jianying 6.0.1 draft!
	editResp := postChat("帮我把 " + mediaFolder + " 里的素材剪辑成 9:16 竖屏并导出剪映草稿")
	if !editResp.OK || len(editResp.ToolResults) == 0 || !editResp.ToolResults[0].OK {
		t.Fatalf("expected successful one-sentence editing execution, got: %+v", editResp)
	}
	if len(editResp.ToolResults[0].OutputPaths) == 0 {
		t.Fatalf("expected Jianying draft output path from edit_video_project, got empty: %s", editResp.ToolResults[0].Summary)
	}
	draftDir := editResp.ToolResults[0].OutputPaths[0]
	if _, stErr := os.Stat(filepath.Join(draftDir, "draft_content.json")); stErr != nil {
		t.Fatalf("expected real draft_content.json exported on disk at %s: %v", draftDir, stErr)
	}

	// 2. Memo creation via single instruction
	memoResp := postChat("记一条备忘录：下午四点复核第8集海外粗剪")
	if len(memoResp.ToolResults) == 0 || memoResp.ToolResults[0].CatalogToolID != "personal-memo" || !memoResp.ToolResults[0].OK {
		t.Fatalf("expected memo tool execution, got: %+v", memoResp.ToolResults)
	}

	// 3. Combat prompt generation
	combatResp := postChat("帮我生成一段竹林夜雨双剑对决 15 秒打戏提示词")
	if len(combatResp.ToolResults) == 0 || combatResp.ToolResults[0].CatalogToolID != "combat-prompt" || !combatResp.ToolResults[0].OK {
		t.Fatalf("expected combat-prompt execution, got: %+v", combatResp.ToolResults)
	}

	// 4. Desktop Pet self-control (switch to Corgi + walk)
	petResp := postChat("把桌宠换成柯基并开启巡逻走路")
	if len(petResp.ToolResults) == 0 || petResp.ToolResults[0].CatalogToolID != "desktop-pet" || !petResp.ToolResults[0].OK {
		t.Fatalf("expected desktop-pet control execution, got: %+v", petResp.ToolResults)
	}

	// 5. Copywriting subtitle extraction directly from file path
	cwResp := postChat("提取文案 " + filepath.Join(mediaFolder, "ep01.srt"))
	if len(cwResp.ToolResults) == 0 || cwResp.ToolResults[0].CatalogToolID != "copywriting" || !cwResp.ToolResults[0].OK {
		t.Fatalf("expected copywriting extraction execution, got: %+v", cwResp.ToolResults)
	}
}

func TestPetAgent_LLMFunctionCalling_VoiceAndRealtimeWebSocket(t *testing.T) {
	// Spin up mock OpenAI LLM + Whisper ASR + Speech TTS server
	var llmStep int32
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			step := atomic.AddInt32(&llmStep, 1)
			w.Header().Set("Content-Type", "application/json")
			if step == 1 {
				// Step 1: LLM decides to call memo_knowledge_manage
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"id":   "call_llm_1",
								"type": "function",
								"function": map[string]any{
									"name":      "memo_knowledge_manage",
									"arguments": `{"action":"save","title":"大模型自动创建的备忘","content":"第15集已完成终审"}`,
								},
							}},
						},
					}},
				})
				return
			}
			// Step 2: LLM summarizes tool execution result
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"role":    "assistant",
						"content": "喵~ 已经通过智能体工具帮您把第15集终审备忘录记好啦！",
					},
				}},
			})
		case "/v1/audio/transcriptions":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"text": "帮我查一下今天赚了多少秒薪"})
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(bytes.Repeat([]byte{0xFF, 0xFB, 0x90, 0x64}, 64))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockUpstream.Close()

	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. Save encrypted LLM + ASR + TTS config and verify secret masking
	cfgBody, _ := json.Marshal(map[string]any{
		"brainMode":   "custom_llm",
		"llmProvider": "openai",
		"llmBaseUrl":  mockUpstream.URL + "/v1",
		"llmModel":    "gpt-4o-mini",
		"llmApiKey":   "sk-test-secret-key-99887766",
		"asrEngine":   "openai_whisper",
		"asrBaseUrl":  mockUpstream.URL + "/v1",
		"ttsEngine":   "openai_tts",
		"ttsBaseUrl":  mockUpstream.URL + "/v1",
	})
	cfgRes, err := http.Post(srv.URL+"/api/v1/pet-agent/config", "application/json", bytes.NewReader(cfgBody))
	if err != nil || cfgRes.StatusCode != http.StatusOK {
		t.Fatalf("save config failed: err=%v", err)
	}
	var cfgPayload struct {
		Config petagent.AgentConfigPublicView `json:"config"`
	}
	_ = json.NewDecoder(cfgRes.Body).Decode(&cfgPayload)
	_ = cfgRes.Body.Close()
	if !cfgPayload.Config.HasLLMKey || strings.Contains(cfgPayload.Config.MaskedLLMKey, "9988") {
		t.Fatalf("expected masked LLM key, got: %+v", cfgPayload.Config)
	}

	// 2. Test multi-step LLM Function Calling + inline TTS synthesis
	chatBody, _ := json.Marshal(petagent.ChatRequest{
		Message:       "帮我记录第15集已经完成终审",
		SynthesizeTTS: true,
	})
	chatHTTP, err := http.Post(srv.URL+"/api/v1/pet-agent/chat", "application/json", bytes.NewReader(chatBody))
	if err != nil || chatHTTP.StatusCode != http.StatusOK {
		t.Fatalf("LLM chat failed: %v", err)
	}
	var chatOut petagent.ChatResponse
	_ = json.NewDecoder(chatHTTP.Body).Decode(&chatOut)
	_ = chatHTTP.Body.Close()
	if chatOut.ActiveBrain != "llm_api" || len(chatOut.ToolResults) != 1 || chatOut.Audio == nil || chatOut.Audio.AudioBase64 == "" {
		t.Fatalf("expected llm_api + 1 tool result + synthesized TTS audio, got: %+v", chatOut)
	}

	// 3. Test ASR voice transcription endpoint
	wavSample := petagent.WrapPCM16ToWAV(make([]byte, 8000), 16000)
	asrBody, _ := json.Marshal(map[string]any{
		"audioBase64": base64.StdEncoding.EncodeToString(wavSample),
		"fileName":    "voice.wav",
	})
	asrHTTP, err := http.Post(srv.URL+"/api/v1/pet-agent/voice/transcribe", "application/json", bytes.NewReader(asrBody))
	if err != nil || asrHTTP.StatusCode != http.StatusOK {
		t.Fatalf("ASR transcribe failed: %v", err)
	}
	var asrOut petagent.AudioTranscribeResult
	_ = json.NewDecoder(asrHTTP.Body).Decode(&asrOut)
	_ = asrHTTP.Body.Close()
	if asrOut.Text != "帮我查一下今天赚了多少秒薪" {
		t.Fatalf("unexpected ASR text: %+v", asrOut)
	}

	// 4. Test Full-Duplex Realtime Voice WebSocket (Cascaded Engine: live command -> tool execution -> sentence audio -> barge-in)
	// Switch brain back to builtin_agent for deterministic multi-turn WS test
	resetBody, _ := json.Marshal(map[string]any{"brainMode": "builtin_agent"})
	_, _ = http.Post(srv.URL+"/api/v1/pet-agent/config", "application/json", bytes.NewReader(resetBody))

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/pet-agent/realtime"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rtConn, err := ws.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("ws.Dial realtime failed: %v", err)
	}
	defer rtConn.Close()

	// Expect session.ready
	firstMsg, err := rtConn.ReadMessage()
	if err != nil || !strings.Contains(string(firstMsg), "session.ready") {
		t.Fatalf("expected session.ready, got %s (err=%v)", string(firstMsg), err)
	}

	// Send live spoken utterance commit
	commitFrame, _ := json.Marshal(map[string]any{
		"type": "asr.commit",
		"text": "查一下我今天赚了多少秒薪",
	})
	if err := rtConn.WriteText(commitFrame); err != nil {
		t.Fatalf("write asr.commit: %v", err)
	}

	var sawToolDone, sawAudioSentence, sawResponseDone bool
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && !sawResponseDone {
		raw, rErr := rtConn.ReadMessage()
		if rErr != nil {
			t.Fatalf("read realtime ws frame: %v", rErr)
		}
		var ev map[string]any
		_ = json.Unmarshal(raw, &ev)
		switch ev["type"] {
		case "tool_done":
			sawToolDone = true
		case "response.audio.sentence":
			sawAudioSentence = true
		case "response.done":
			sawResponseDone = true
		}
	}
	if !sawToolDone || !sawAudioSentence || !sawResponseDone {
		t.Fatalf("realtime ws incomplete flow: toolDone=%v audioSentence=%v responseDone=%v", sawToolDone, sawAudioSentence, sawResponseDone)
	}
}

func TestPetAgent_CrossChannelCompoundAndApiProbe(t *testing.T) {
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. Default pet state should be enabled out of the box so bottom-right Huahua Pet renders immediately
	petResp, err := http.Get(srv.URL + "/api/v1/ecosystem/pets/state")
	if err != nil || petResp.StatusCode != http.StatusOK {
		t.Fatalf("GET pets/state failed: %v", err)
	}
	var petBody struct {
		State struct {
			Enabled bool `json:"enabled"`
		} `json:"state"`
	}
	_ = json.NewDecoder(petResp.Body).Decode(&petBody)
	_ = petResp.Body.Close()
	if !petBody.State.Enabled {
		t.Fatalf("expected default pet state Enabled=true for bottom-right pet button, got false")
	}

	// 2. Prepare media dir and verify /api/v1/pet-agent/browse-dirs
	mediaDir := filepath.Join(tmp, "ep_clips")
	_ = os.MkdirAll(mediaDir, 0o755)
	wav := petagent.WrapPCM16ToWAV(make([]byte, 16000*2), 16000)
	_ = os.WriteFile(filepath.Join(mediaDir, "01.wav"), wav, 0o644)
	_ = os.WriteFile(filepath.Join(mediaDir, "01.srt"), []byte("1\n00:00:00,000 --> 00:00:01,000\n台词\n"), 0o644)

	browseResp, err := http.Get(srv.URL + "/api/v1/pet-agent/browse-dirs?path=" + mediaDir)
	if err != nil || browseResp.StatusCode != http.StatusOK {
		t.Fatalf("browse-dirs failed: %v", err)
	}
	var browseOut petagent.BrowseDirsResult
	_ = json.NewDecoder(browseResp.Body).Decode(&browseOut)
	_ = browseResp.Body.Close()
	if !browseOut.OK || browseOut.AudioCount != 1 || browseOut.SubtitleCount != 1 {
		t.Fatalf("unexpected browse-dirs result: %+v", browseOut)
	}

	// 3. Test live /api/v1/pet-agent/test-llm endpoint against mock OpenAI API
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer mockLLM.Close()

	probePayload, _ := json.Marshal(petagent.LLMTestInput{
		BrainMode: "custom_llm",
		Provider:  "deepseek",
		BaseURL:   mockLLM.URL + "/v1",
		Model:     "deepseek-chat",
		APIKey:    "sk-test-probe-key-123456",
	})
	probeResp, err := http.Post(srv.URL+"/api/v1/pet-agent/test-llm", "application/json", bytes.NewReader(probePayload))
	if err != nil || probeResp.StatusCode != http.StatusOK {
		t.Fatalf("POST test-llm failed: %v", err)
	}
	var probeOut petagent.LLMTestResult
	_ = json.NewDecoder(probeResp.Body).Decode(&probeOut)
	_ = probeResp.Body.Close()
	if !probeOut.OK || !probeOut.ToolCallSupported || probeOut.Mode != "llm_api" {
		t.Fatalf("expected test-llm OK with toolCallSupported, got: %+v", probeOut)
	}

	// 4. Test 3-channel compound background dispatch from a single sentence (autoOpenTool=false)
	autoOpenFalse := false
	compoundReq, _ := json.Marshal(petagent.ChatRequest{
		Message:       "帮我把 " + mediaDir + " 粗剪成 9:16 竖屏，顺便检测一下黑边，再记一条备忘录：跨频道连招测试已完成",
		CurrentToolID: "831-episode-download",
		AutoOpenTool:  &autoOpenFalse,
	})
	compResp, err := http.Post(srv.URL+"/api/v1/pet-agent/chat", "application/json", bytes.NewReader(compoundReq))
	if err != nil || compResp.StatusCode != http.StatusOK {
		t.Fatalf("compound chat failed: %v", err)
	}
	var compOut petagent.ChatResponse
	_ = json.NewDecoder(compResp.Body).Decode(&compOut)
	_ = compResp.Body.Close()
	if len(compOut.ToolResults) != 3 {
		t.Fatalf("expected 3 cross-channel tool executions in 1 turn, got %d: %+v", len(compOut.ToolResults), compOut.ToolResults)
	}
	for _, cmd := range compOut.ClientCommands {
		if cmd.Type == "open_tool" {
			t.Fatalf("expected open_tool suppressed when autoOpenTool=false, got %+v", cmd)
		}
	}
}
