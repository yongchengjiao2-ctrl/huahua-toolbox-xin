package editing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

func buildCodexTestTimeline() *timeline.CanonicalTimeline {
	tl := timeline.NewTimeline("tl_codex", "风雪第01集", "16:9", 30)
	_ = tl.AppendLinkedShotBilingual("s1", "第1集开场", timeline.RationalTime{0, 30}, timeline.RationalTime{100 * 30, 30}, "风雪已至，全员戒备！", "The blizzard is here, stay alert!", true)
	_ = tl.AppendLinkedShotBilingual("s2", "第2段对峙", timeline.RationalTime{0, 30}, timeline.RationalTime{100 * 30, 30}, "战力飙升3.14倍！", "Power rose 3.14 times!", true)
	_ = tl.AppendLinkedShotBilingual("s3", "第3段反击", timeline.RationalTime{0, 30}, timeline.RationalTime{100 * 30, 30}, "凭你也配拦我？", "You're no match for me!", true)
	return tl // 300s total
}

func TestCodexBridge_CleanMachineZeroConfigInstantReady(t *testing.T) {
	status := CheckCodexConnection(context.Background(), CodexBridgeConfig{
		DriverMode:      CodexDriverAuto,
		SkipEnvFallback: true,
	})
	if !status.Ready || !status.BuiltinReady || status.ActiveDriver != CodexDriverBuiltinNLE {
		t.Fatalf("clean machine MUST be immediately ready with builtin_nle, got: %+v", status)
	}
	if status.CLIDetected || status.APIConfigured {
		t.Fatalf("expected cliDetected=false & apiConfigured=false on simulated clean PC, got: %+v", status)
	}
	if status.DiagnosticMessage == "" {
		t.Fatal("expected clear diagnostic message")
	}
}

func TestCodexBridge_CLIHandshakeFastTimeoutAndAutoFailover(t *testing.T) {
	// Create a real temp executable stub so discoverCodexCLIPath finds it and executes CLIProbeFunc!
	fakeCLI := filepath.Join(t.TempDir(), "codex-stub.cmd")
	if err := os.WriteFile(fakeCLI, []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatalf("write fake CLI: %v", err)
	}
	probeCalled := false
	// Simulate a hung CLI binary taking 5s with strict 120ms handshake timeout -> must abort fast & fail over to builtin_nle!
	start := time.Now()
	res, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "切换9:16竖屏",
		Bridge: CodexBridgeConfig{
			DriverMode:         CodexDriverAuto,
			CLIPath:            fakeCLI,
			HandshakeTimeoutMs: 120,
			SkipEnvFallback:    true,
			CLIProbeFunc: func(ctx context.Context, path string) (string, error) {
				probeCalled = true
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(5 * time.Second):
					return "codex 1.0", nil
				}
			},
		},
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunCodexSession failover failed: %v", err)
	}
	if !probeCalled {
		t.Fatal("expected CLIProbeFunc to be invoked on existing CLIPath")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("CLI handshake hung too long: %v", elapsed)
	}
	if res.ActiveDriver != CodexDriverBuiltinNLE || res.Timeline.Ratio != "9:16" || !res.CanUndo {
		t.Fatalf("expected fast failover to builtin_nle with 9:16 applied, got: %+v", res)
	}
}

func TestCodexBridge_URLDedupBearerSanitizeAndMockLLMDrivers(t *testing.T) {
	// 1. Verify Bearer prefix sanitization
	if got := SanitizeAPIKey("  Bearer  bearer  \"sk-live-abc123\" \r\n"); got != "sk-live-abc123" {
		t.Fatalf("SanitizeAPIKey failed: got %q", got)
	}

	// 2. Verify /v1 deduplication across OpenAI, DeepSeek, Zhipu v4, and Claude endpoints
	urlCases := []struct {
		raw      string
		provider string
		wantEnd  string
		wantAnth bool
	}{
		{"https://api.openai.com/v1/v1/", "openai", "https://api.openai.com/v1/chat/completions", false},
		{"https://api.deepseek.com", "deepseek", "https://api.deepseek.com/v1/chat/completions", false},
		{"https://open.bigmodel.cn/api/paas/v4/", "compatible", "https://open.bigmodel.cn/api/paas/v4/chat/completions", false},
		{"https://api.anthropic.com/v1/v1", "claude", "https://api.anthropic.com/v1/messages", true},
	}
	for _, tc := range urlCases {
		ep, _, isAnth := NormalizeLLMEndpoint(tc.raw, tc.provider)
		if ep != tc.wantEnd || isAnth != tc.wantAnth {
			t.Fatalf("NormalizeLLMEndpoint(%q, %q) = (%q, %v), want (%q, %v)", tc.raw, tc.provider, ep, isAnth, tc.wantEnd, tc.wantAnth)
		}
	}

	// 3. Mock OpenAI-compatible LLM API returning structured JSON tool actions
	var seenAuth, seenPath string
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		seenPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "```json\n{\"reply\":\"云端模型已规划：切换为4:5并整体加速1.25倍\",\"actions\":[{\"type\":\"set_ratio\",\"description\":\"切换4:5\",\"params\":{\"ratio\":\"4:5\",\"quality2k\":true}},{\"type\":\"set_speed\",\"description\":\"整体加速1.25倍\",\"params\":{\"speed\":1.25}}]}\n```",
					},
				},
			},
		})
	}))
	defer oaiSrv.Close()

	res, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "帮我做成小红书4比5高能快节奏版本",
		Bridge: CodexBridgeConfig{
			DriverMode:      CodexDriverAuto,
			BaseURL:         oaiSrv.URL + "/v1/v1/", // deliberate duplicate /v1/v1!
			APIKey:          "Bearer Bearer sk-mock-999",
			Model:           "deepseek-chat",
			SkipEnvFallback: true,
		},
	})
	if err != nil {
		t.Fatalf("mock OpenAI API session failed: %v", err)
	}
	if seenAuth != "Bearer sk-mock-999" {
		t.Fatalf("Authorization header not sanitized cleanly: %q", seenAuth)
	}
	if seenPath != "/v1/chat/completions" {
		t.Fatalf("expected deduplicated path /v1/chat/completions, got %q", seenPath)
	}
	if res.ActiveDriver != CodexDriverLLMAPI || res.Timeline.Ratio != "4:5" || !res.Timeline.Quality2K || len(res.PlannedActions) != 2 {
		t.Fatalf("unexpected llm_api execution result: %+v", res)
	}

	// 4. Mock failing HTTP 500 API -> under auto mode MUST seamlessly fall back to builtin_nle!
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer failSrv.Close()

	resFallback, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "切换9:16竖屏",
		Bridge: CodexBridgeConfig{
			DriverMode:      CodexDriverAuto,
			BaseURL:         failSrv.URL,
			APIKey:          "sk-down",
			SkipEnvFallback: true,
		},
	})
	if err != nil {
		t.Fatalf("expected auto failover on HTTP 500, got error: %v", err)
	}
	if resFallback.ActiveDriver != CodexDriverBuiltinNLE || resFallback.Timeline.Ratio != "9:16" || resFallback.FallbackReason == "" {
		t.Fatalf("expected fallback to builtin_nle with reason, got: %+v", resFallback)
	}

	// 5. Mock Claude / Anthropic API verifying x-api-key header & /v1/messages endpoint
	var claudeKey, claudePath string
	claudeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claudeKey = r.Header.Get("x-api-key")
		claudePath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{
				{
					"type": "text",
					"text": `{"reply":"Claude 已完成画幅切换","actions":[{"type":"set_ratio","description":"切换1:1","params":{"ratio":"1:1"}}]}`,
				},
			},
		})
	}))
	defer claudeSrv.Close()

	resClaude, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "改成方形视频",
		Bridge: CodexBridgeConfig{
			DriverMode:      CodexDriverLLMAPI,
			Provider:        "claude",
			BaseURL:         claudeSrv.URL + "/v1/v1",
			APIKey:          "Bearer sk-ant-xyz",
			SkipEnvFallback: true,
		},
	})
	if err != nil {
		t.Fatalf("mock Claude API session failed: %v", err)
	}
	if claudeKey != "sk-ant-xyz" || claudePath != "/v1/messages" || resClaude.Timeline.Ratio != "1:1" {
		t.Fatalf("Claude API mismatch: key=%q path=%q ratio=%q", claudeKey, claudePath, resClaude.Timeline.Ratio)
	}
}

func TestCodexBridge_All12PlusBuiltinNLEIntentsAndUndo(t *testing.T) {
	cfg := CodexBridgeConfig{DriverMode: CodexDriverBuiltinNLE, SkipEnvFallback: true}

	// 1. 删除第3段
	tl1 := buildCodexTestTimeline()
	r1, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: tl1, Instruction: "删除第3段", Bridge: cfg})
	if err != nil || r1.AppliedDiff.AfterVideoClips != 2 || !r1.CanUndo {
		t.Fatalf("delete_clip failed: err=%v res=%+v", err, r1)
	}

	// 2. 把第1集开头裁掉2秒
	tl2 := buildCodexTestTimeline()
	r2, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: tl2, Instruction: "把第1集开头裁掉2秒", Bridge: cfg})
	if err != nil || r2.AppliedDiff.DurationDeltaMs != -2000 {
		t.Fatalf("trim_clip head failed: err=%v diff=%+v", err, r2.AppliedDiff)
	}

	// 3. 保留前60秒
	tl3 := buildCodexTestTimeline()
	r3, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: tl3, Instruction: "保留前60秒", Bridge: cfg})
	if err != nil || r3.AppliedDiff.AfterDurationMs != 60_000 {
		t.Fatalf("keep_range failed: err=%v diff=%+v", err, r3.AppliedDiff)
	}

	// 4. 裁掉超过0.5秒的静音，保护60ms人声
	tl4 := buildCodexTestTimeline()
	r4, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: tl4, Instruction: "裁掉超过0.5秒的静音，保护60ms人声", Bridge: cfg})
	if err != nil || !r4.Timeline.ProtectDialogue || r4.Timeline.DialogueThresholdMs != 60 {
		t.Fatalf("silence_trim_protect failed: err=%v res=%+v", err, r4)
	}

	// 5. 对齐中英文字幕并按中文时间轴导出
	tl5 := buildCodexTestTimeline()
	r5, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    tl5,
		Instruction: "对齐中英文字幕并按中文时间轴导出",
		Bridge:      cfg,
	})
	if err != nil || r5.ExtraPayload == nil || r5.ExtraPayload["bilingualAlign"] == nil {
		t.Fatalf("align_bilingual_subtitles failed: err=%v res=%+v", err, r5)
	}

	// 6. 自由分集三种方式: 按每90秒(300s->90+90+90+30=4集) / 平均分成10集 / 在01:30和03:00处分集(3集)
	for _, tc := range []struct {
		instr     string
		wantMode  string
		wantCount int
	}{
		{"按每90秒自由分成多集", SplitModeByDuration, 4},
		{"把当前时间线平均分成10集", SplitModeByCount, 10},
		{"在01:30和03:00处分集", SplitModeByMarkers, 3},
	} {
		rSplit, err := RunCodexSession(context.Background(), CodexSessionRequest{
			Timeline:    buildCodexTestTimeline(),
			Instruction: tc.instr,
			Bridge:      cfg,
		})
		if err != nil {
			t.Fatalf("flexible_split %q failed: %v", tc.instr, err)
		}
		plan, ok := rSplit.ExtraPayload["splitPlan"].(*FlexibleSplitPlan)
		if !ok || plan.Mode != tc.wantMode || plan.EpisodeCount != tc.wantCount {
			t.Fatalf("flexible_split %q mismatch: got %+v", tc.instr, plan)
		}
	}

	// 7. 整体加速1.15倍 + 音量 + 转场 + 9:16竖屏 + 导出剪映草稿 + 撤销上一步
	tlCombo := buildCodexTestTimeline()
	rSpd, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: tlCombo, Instruction: "整体加速1.15倍", Bridge: cfg})
	if err != nil || rSpd.AppliedDiff.AfterDurationMs >= rSpd.AppliedDiff.BeforeDurationMs {
		t.Fatalf("set_speed failed: err=%v diff=%+v", err, rSpd.AppliedDiff)
	}
	rVol, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: rSpd.Timeline, Instruction: "原声提高6dB", Bridge: cfg})
	if err != nil || rVol.Timeline.VoiceGainDB != 6.0 {
		t.Fatalf("set_audio_gain failed: err=%v gain=%.1f", err, rVol.Timeline.VoiceGainDB)
	}
	rTr, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: rVol.Timeline, Instruction: "添加0.5秒闪黑转场", Bridge: cfg})
	if err != nil || rTr.Timeline.OrderedVideoClips()[0].Transition != "闪黑" {
		t.Fatalf("set_transition failed: err=%v", err)
	}
	rRat, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: rTr.Timeline, Instruction: "切换9:16竖屏", Bridge: cfg})
	if err != nil || rRat.Timeline.Ratio != "9:16" {
		t.Fatalf("set_ratio failed: err=%v ratio=%s", err, rRat.Timeline.Ratio)
	}
	outDir := filepath.Join(t.TempDir(), "codex_export")
	rExp, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:       rRat.Timeline,
		Instruction:    "导出剪映草稿",
		ExportDraftDir: outDir,
		Bridge:         cfg,
	})
	if err != nil || rExp.ExtraPayload["jianyingExport"] == nil {
		t.Fatalf("export_jianying failed: err=%v res=%+v", err, rExp)
	}
	rUndo, err := RunCodexSession(context.Background(), CodexSessionRequest{Timeline: rRat.Timeline, Instruction: "撤销上一步", Bridge: cfg})
	if err != nil || rUndo.Timeline.Ratio != "16:9" {
		t.Fatalf("undo failed to revert ratio to 16:9: err=%v ratio=%s", err, rUndo.Timeline.Ratio)
	}

	// 8. Compound instruction in one prompt!
	rMulti, err := RunCodexSession(context.Background(), CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "切换9:16竖屏，然后整体加速1.2倍，最后添加叠化转场",
		Bridge:      cfg,
	})
	if err != nil || len(rMulti.PlannedActions) != 3 || rMulti.Timeline.Ratio != "9:16" || rMulti.Timeline.OrderedVideoClips()[0].Transition != "叠化" {
		t.Fatalf("compound instruction failed: err=%v acts=%d res=%+v", err, len(rMulti.PlannedActions), rMulti)
	}
}

func TestCodexBridge_ServiceExecuteEndToEndResponse(t *testing.T) {
	svc, err := NewService(Config{
		DataDir:            t.TempDir(),
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	proj, err := svc.CreateProject("local-admin", CreateProjectRequest{
		Name:            "跨机即连测试工程",
		Ratio:           "16:9",
		Language:        "both",
		SeedSampleShots: true,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	updatedProj, rec, err := svc.ExecuteCodexInstruction("local-admin", CodexExecuteRequest{
		ProjectID:   proj.ID,
		Instruction: "切换9:16竖屏，然后删除第3段",
		DriverMode:  CodexDriverBuiltinNLE,
	})
	if err != nil {
		t.Fatalf("ExecuteCodexInstruction: %v", err)
	}
	if rec.ActiveDriver != CodexDriverBuiltinNLE || rec.ReplyText == "" || len(rec.PlannedActions) != 2 || rec.AppliedDiff == nil || !rec.CanUndo {
		t.Fatalf("incomplete structured response: %+v", rec)
	}
	if updatedProj.Timeline.Ratio != "9:16" || len(updatedProj.Timeline.OrderedVideoClips()) != 3 {
		t.Fatalf("timeline not mutated cleanly: ratio=%s videos=%d", updatedProj.Timeline.Ratio, len(updatedProj.Timeline.OrderedVideoClips()))
	}
	if !strings.Contains(rec.ReplyText, "9:16") {
		t.Fatalf("expected clear Chinese replyText, got: %q", rec.ReplyText)
	}
}
