package editing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/timeline"
)

func buildCodexTestTimeline() *timeline.CanonicalTimeline {
	tl := timeline.NewTimeline("tl_codex", "风雪第01集", "16:9", 30)
	_ = tl.AppendLinkedShotBilingual("s1", "第1集开场", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 100 * 30, Rate: 30}, "风雪已至，全员戒备！", "The blizzard is here, stay alert!", true)
	_ = tl.AppendLinkedShotBilingual("s2", "第2段对峙", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 100 * 30, Rate: 30}, "战力飙升3.14倍！", "Power rose 3.14 times!", true)
	_ = tl.AppendLinkedShotBilingual("s3", "第3段反击", timeline.RationalTime{Value: 0, Rate: 30}, timeline.RationalTime{Value: 100 * 30, Rate: 30}, "凭你也配拦我？", "You're no match for me!", true)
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

func makeRealTestMP4(t *testing.T, tc FFmpegToolchain, outPath string, width, height int, durSec string) {
	t.Helper()
	if !tc.Available {
		t.Skip("FFmpeg not available on host")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := synthSimpleMP4(ctx, tc.FFmpegPath, outPath, width, height, durSec, "0x1d4ed8", "440"); err != nil {
		t.Fatalf("synthSimpleMP4 failed: %v", err)
	}
}

func TestR4_MediaStreamHTTP206AndFrameAndWaveform(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available on host")
	}

	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	mediaPath := filepath.Join(userRoot, "media", "real_r4_clip.mp4")
	_ = os.MkdirAll(filepath.Dir(mediaPath), 0o755)
	makeRealTestMP4(t, tc, mediaPath, 640, 360, "2.5")

	proj, err := svc.CreateProject("local-admin", CreateProjectRequest{
		Name:            "R4真实流与波形测试",
		Ratio:           "16:9",
		Language:        "both",
		SeedSampleShots: false,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	proj, imported, err := svc.ImportProjectMedia(ctx, "local-admin", proj.ID, []string{mediaPath}, true)
	if err != nil || len(imported) != 1 {
		t.Fatalf("ImportProjectMedia: err=%v count=%d", err, len(imported))
	}
	assetID := imported[0].ID

	mux := http.NewServeMux()
	svc.RegisterMediaAndRenderRoutes(mux, nil)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. Real HTTP 206 Partial Content Range streaming
	reqRange, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/editing/projects/"+proj.ID+"/media/"+assetID, nil)
	reqRange.Header.Set("Range", "bytes=0-1023")
	respRange, err := http.DefaultClient.Do(reqRange)
	if err != nil {
		t.Fatalf("Range request failed: %v", err)
	}
	bodyRange, _ := io.ReadAll(respRange.Body)
	respRange.Body.Close()
	if respRange.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected HTTP 206 Partial Content, got %d", respRange.StatusCode)
	}
	if len(bodyRange) != 1024 || !strings.HasPrefix(respRange.Header.Get("Content-Range"), "bytes 0-1023/") {
		t.Fatalf("unexpected Range payload: len=%d header=%q", len(bodyRange), respRange.Header.Get("Content-Range"))
	}

	// 2. Real FFmpeg JPEG frame extraction
	respFrame, err := http.Get(ts.URL + "/api/v1/editing/projects/" + proj.ID + "/frame?at=0.6")
	if err != nil {
		t.Fatalf("Frame request failed: %v", err)
	}
	jpgBytes, _ := io.ReadAll(respFrame.Body)
	respFrame.Body.Close()
	if respFrame.StatusCode != http.StatusOK || !strings.Contains(respFrame.Header.Get("Content-Type"), "image/jpeg") {
		t.Fatalf("expected 200 image/jpeg, got status=%d ct=%q", respFrame.StatusCode, respFrame.Header.Get("Content-Type"))
	}
	if len(jpgBytes) < 200 || jpgBytes[0] != 0xFF || jpgBytes[1] != 0xD8 {
		t.Fatalf("invalid JPEG frame output: len=%d", len(jpgBytes))
	}

	// 3. Real 16kHz PCM audio waveform peaks
	respWave, err := http.Get(ts.URL + "/api/v1/editing/projects/" + proj.ID + "/waveform/" + assetID + "?buckets=64")
	if err != nil {
		t.Fatalf("Waveform request failed: %v", err)
	}
	var wavePayload struct {
		OK    bool      `json:"ok"`
		Peaks []float64 `json:"peaks"`
	}
	_ = json.NewDecoder(respWave.Body).Decode(&wavePayload)
	respWave.Body.Close()
	if respWave.StatusCode != http.StatusOK || !wavePayload.OK || len(wavePayload.Peaks) != 64 {
		t.Fatalf("unexpected waveform response: status=%d payload=%+v", respWave.StatusCode, wavePayload)
	}
	nonZero := 0
	for _, pk := range wavePayload.Peaks {
		if pk > 0.05 {
			nonZero++
		}
	}
	if nonZero < 10 {
		t.Fatalf("expected genuine non-zero PCM audio peaks, got nonZero=%d", nonZero)
	}
}

func TestR4_RenderProjectMP4WithM27DualLineASSAndFFprobe(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available on host")
	}

	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	vidPath := filepath.Join(userRoot, "media", "m27_source.mp4")
	_ = os.MkdirAll(filepath.Dir(vidPath), 0o755)
	makeRealTestMP4(t, tc, vidPath, 720, 1280, "2.2")

	proj, err := svc.CreateProject("local-admin", CreateProjectRequest{
		Name:            "M27双行样式MP4成片测试",
		Ratio:           "4:5",
		Language:        "both",
		SeedSampleShots: false,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	proj, _, err = svc.ImportProjectMedia(ctx, "local-admin", proj.ID, []string{vidPath}, true)
	if err != nil {
		t.Fatalf("ImportProjectMedia: %v", err)
	}

	// Add bilingual subtitle clip
	proj, err = svc.ApplyProjectOperation("local-admin", TimelineOpRequest{
		ProjectID:      proj.ID,
		Op:             "upsert_caption",
		StartFrames:    5,
		DurationFrames: 50,
		TextZh:         "第一行独立中文主字幕",
		TextEn:         "Independent Second Line Subtitle",
	})
	if err != nil {
		t.Fatalf("upsert_caption: %v", err)
	}

	// Apply M27 custom canvas (1080x1350) + independent Line 1 & Line 2 heights and typography
	styleCfg := timeline.SubtitleStyleConfig{
		AspectRatio:  "4:5",
		CanvasWidth:  1080,
		CanvasHeight: 1350,
		Line1: timeline.SubtitleLineStyle{
			FontFamily:  "Microsoft YaHei",
			FontSize:    15.0,
			LineHeight:  1.25,
			PosX:        0,
			PosY:        -0.45,
			Bold:        true,
			TextColor:   "#FFFFFF",
			StrokeColor: "#000000",
			StrokeWidth: 2.0,
		},
		Line2: timeline.SubtitleLineStyle{
			FontFamily:  "Arial",
			FontSize:    9.5,
			LineHeight:  1.2,
			PosX:        0,
			PosY:        -0.82,
			Bold:        false,
			TextColor:   "#FFE45E",
			StrokeColor: "#000000",
			StrokeWidth: 1.2,
		},
	}

	renderRes, err := svc.RenderProjectMP4(ctx, "local-admin", RenderMP4Request{
		ProjectID:   proj.ID,
		StyleConfig: &styleCfg,
	})
	if err != nil {
		t.Fatalf("RenderProjectMP4 failed: %v", err)
	}
	if !renderRes.OK || renderRes.SizeBytes < 4096 || !isRegularFile(renderRes.OutputPath) {
		t.Fatalf("rendered MP4 missing or too small: %+v", renderRes)
	}
	if !strings.Contains(renderRes.ASSContent, "PlayResX: 1080") ||
		!strings.Contains(renderRes.ASSContent, "PlayResY: 1350") ||
		!strings.Contains(renderRes.ASSContent, "Style: Line1,") ||
		!strings.Contains(renderRes.ASSContent, "Style: Line2,") {
		t.Fatalf("M27 dual-line ASS content invalid:\n%s", renderRes.ASSContent)
	}

	// Verify real output MP4 with ffprobe!
	probed, err := ProbeMediaFile(ctx, tc, renderRes.OutputPath)
	if err != nil {
		t.Fatalf("ffprobe failed on rendered MP4: %v", err)
	}
	if probed.Width != 1080 || probed.Height != 1350 || !probed.HasAudio || probed.DurationSec < 1.5 {
		t.Fatalf("ffprobe mismatch on rendered MP4: %+v", probed)
	}
}

func TestR4_Jianying601SchemaVirtualStoreAndRootRegistration(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available on host")
	}

	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	vidPath := filepath.Join(userRoot, "media", "jy601_real.mp4")
	_ = os.MkdirAll(filepath.Dir(vidPath), 0o755)
	makeRealTestMP4(t, tc, vidPath, 720, 1280, "2.0")

	proj, err := svc.CreateProject("local-admin", CreateProjectRequest{
		Name:            "剪映601真登记测试",
		Ratio:           "custom",
		CanvasWidth:     1440,
		CanvasHeight:    1080,
		Language:        "both",
		SeedSampleShots: false,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	proj, _, err = svc.ImportProjectMedia(ctx, "local-admin", proj.ID, []string{vidPath}, true)
	if err != nil {
		t.Fatalf("ImportProjectMedia: %v", err)
	}
	proj, err = svc.ApplyProjectOperation("local-admin", TimelineOpRequest{
		ProjectID:      proj.ID,
		Op:             "upsert_caption",
		StartFrames:    0,
		DurationFrames: 45,
		TextZh:         "第一行独立高度",
		TextEn:         "Second Line Independent Height",
	})
	if err != nil {
		t.Fatalf("upsert_caption: %v", err)
	}

	styleCfg := timeline.DefaultSubtitleStyleConfig()
	styleCfg.AspectRatio = "custom"
	styleCfg.CanvasWidth = 1440
	styleCfg.CanvasHeight = 1080
	styleCfg.Line1.PosY = -0.44
	styleCfg.Line2.PosY = -0.81

	// Create simulated Jianying 6.0.1 draft root with pre-existing root_meta_info.json
	jyRoot := filepath.Join(t.TempDir(), "com.lveditor.draft")
	_ = os.MkdirAll(jyRoot, 0o755)
	seedIdx := `{"all_draft_store":[{"draft_id":"old_1","draft_name":"历史草稿"}],"draft_ids":1,"root_path":"` + filepath.ToSlash(jyRoot) + `"}`
	if err := os.WriteFile(filepath.Join(jyRoot, "root_meta_info.json"), []byte(seedIdx), 0o644); err != nil {
		t.Fatalf("write seed root_meta_info.json: %v", err)
	}

	regRes, err := svc.RegisterProjectDraftToJianying(ctx, "local-admin", RegisterJianyingRequest{
		ProjectID:         proj.ID,
		DraftName:         "剪映601真登记测试",
		JianyingRootDir:   jyRoot,
		AllowOverwrite:    true,
		AllowWhileRunning: true,
		StyleConfig:       &styleCfg,
	})
	if err != nil {
		t.Fatalf("RegisterProjectDraftToJianying failed: %v", err)
	}
	if !regRes.OK || regRes.Export == nil {
		t.Fatalf("unexpected register result: %+v", regRes)
	}

	// Verify draft_content.json has new_version="75.0.0", app_version="6.0.1", M27 canvas & dual-line Y heights, and stable copied media
	rawContent, err := os.ReadFile(filepath.Join(regRes.RegisteredDir, "draft_content.json"))
	if err != nil {
		t.Fatalf("read registered draft_content.json: %v", err)
	}
	var doc timeline.JianyingDraftContent
	if err := json.Unmarshal(rawContent, &doc); err != nil {
		t.Fatalf("unmarshal draft_content.json: %v", err)
	}
	if doc.NewVersion != "75.0.0" || doc.Platform["app_version"] != "6.0.1" {
		t.Fatalf("expected Jianying 6.0.1 schema (new_version=75.0.0, app_version=6.0.1), got ver=%q plat=%+v", doc.NewVersion, doc.Platform)
	}
	if doc.CanvasConfig.Width != 1440 || doc.CanvasConfig.Height != 1080 || doc.CanvasConfig.Ratio != "custom" {
		t.Fatalf("M27 custom canvas not preserved: %+v", doc.CanvasConfig)
	}
	if len(doc.Materials.Videos) == 0 || !isRegularFile(filepath.FromSlash(doc.Materials.Videos[0].Path)) {
		t.Fatalf("expected stably copied media inside registered draft, got: %+v", doc.Materials.Videos)
	}
	if !strings.HasPrefix(strings.ToLower(filepath.ToSlash(doc.Materials.Videos[0].Path)), strings.ToLower(filepath.ToSlash(regRes.RegisteredDir))) {
		t.Fatalf("expected relocated media path under registered draft dir %s, got %s", regRes.RegisteredDir, doc.Materials.Videos[0].Path)
	}

	// Verify draft_virtual_store.json & draft_meta_info.json groups
	if !isRegularFile(filepath.Join(regRes.RegisteredDir, "draft_virtual_store.json")) {
		t.Fatal("draft_virtual_store.json was not generated")
	}
	rawMeta, _ := os.ReadFile(filepath.Join(regRes.RegisteredDir, "draft_meta_info.json"))
	var meta timeline.JianyingDraftMetaInfo
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatalf("unmarshal draft_meta_info.json: %v", err)
	}
	if meta.DraftNewVersion != "75.0.0" || len(meta.DraftMaterials) < 7 {
		t.Fatalf("expected full draft_materials groups & draft_new_version=75.0.0, got ver=%q groups=%d", meta.DraftNewVersion, len(meta.DraftMaterials))
	}

	// Verify root_meta_info.json updated atomically AND backup created!
	backups, _ := filepath.Glob(filepath.Join(jyRoot, ".huahua-index-backup", "root_meta_info_*.json"))
	if len(backups) == 0 {
		t.Fatal("expected backup of previous root_meta_info.json")
	}
	rawRootIdx, err := os.ReadFile(filepath.Join(jyRoot, "root_meta_info.json"))
	if err != nil {
		t.Fatalf("read updated root_meta_info.json: %v", err)
	}
	var rootIdx map[string]any
	if err := json.Unmarshal(rawRootIdx, &rootIdx); err != nil {
		t.Fatalf("unmarshal root_meta_info.json: %v", err)
	}
	store, _ := rootIdx["all_draft_store"].([]any)
	if len(store) != 2 {
		t.Fatalf("expected 2 drafts in root_meta_info.json (new + historical), got %d", len(store))
	}
	first, _ := store[0].(map[string]any)
	if first["draft_name"] != "剪映601真登记测试" {
		t.Fatalf("expected newly registered draft at index 0, got: %+v", first)
	}
}

func TestR4_Codex6PathDiscoveryLoginStatesMCPAndRealSilenceDetect(t *testing.T) {
	ctx := context.Background()

	// 1. Verify 6-path discovery finds OpenAI\Codex\bin\*\codex.exe, WinGet, and npm in priority order
	fakeLocal := t.TempDir()
	fakeAppData := t.TempDir()
	pOpenAI := filepath.Join(fakeLocal, "OpenAI", "Codex", "bin", "0.2.1", "codex.exe")
	pWinGet := filepath.Join(fakeLocal, "Microsoft", "WinGet", "Links", "codex.exe")
	pNpm := filepath.Join(fakeAppData, "npm", "codex.exe")
	for _, p := range []string{pOpenAI, pWinGet, pNpm} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("stub"), 0o755)
	}
	t.Setenv("LOCALAPPDATA", fakeLocal)
	t.Setenv("APPDATA", fakeAppData)
	t.Setenv("HUAHUA_CODEX_CLI", "")
	t.Setenv("CODEX_CLI_PATH", "")

	cands := DiscoverCodexCLICandidates("", false)
	if len(cands) < 3 {
		t.Fatalf("expected >=3 discovered codex.exe candidates, got: %v", cands)
	}
	if !strings.EqualFold(cands[0], pOpenAI) {
		t.Fatalf("expected OpenAI Codex bin first, got: %v", cands)
	}

	// 2. Verify codex login status state machine (ready / signed_out / login_error / missing)
	stReady := CheckCodexConnection(ctx, CodexBridgeConfig{
		DriverMode:         CodexDriverCLI,
		CLIPath:            pOpenAI,
		SkipEnvFallback:    true,
		CLIProbeFunc:       func(context.Context, string) (string, error) { return "codex-cli 0.2.1", nil },
		CLILoginStatusFunc: func(context.Context, string) (string, string, error) { return "ready", "ok", nil },
	})
	if !stReady.Ready || !stReady.CLILoggedIn || stReady.CLIAuthState != "ready" || stReady.MCPToolsCount != 13 {
		t.Fatalf("expected ready CLI state with 13 MCP tools, got: %+v", stReady)
	}

	stSignedOut := CheckCodexConnection(ctx, CodexBridgeConfig{
		DriverMode:      CodexDriverAuto,
		CLIPath:         pOpenAI,
		SkipEnvFallback: true,
		CLIProbeFunc:    func(context.Context, string) (string, error) { return "codex-cli 0.2.1", nil },
		CLILoginStatusFunc: func(context.Context, string) (string, string, error) {
			return "signed_out", "not logged in", context.DeadlineExceeded
		},
	})
	if !stSignedOut.CLIDetected || stSignedOut.CLILoggedIn || stSignedOut.CLIAuthState != "signed_out" || stSignedOut.ActiveDriver != CodexDriverBuiltinNLE {
		t.Fatalf("expected signed_out with graceful auto fallback to builtin_nle, got: %+v", stSignedOut)
	}

	// 3. Verify BuildCodexExecCommandArgs mounts all 13 MCP tools with 600s timeout
	cmdArgs := BuildCodexExecCommandArgs(t.TempDir(), "core-engine.exe", []string{"mcp"}, "", nil)
	joinedArgs := strings.Join(cmdArgs, " ")
	if !strings.Contains(joinedArgs, "mcp_servers.huahua_edit.tool_timeout_sec=600") ||
		!strings.Contains(joinedArgs, "set_canvas_and_subtitle_style") ||
		!strings.Contains(joinedArgs, "export_jianying_draft") {
		t.Fatalf("unexpected Codex MCP exec args: %s", joinedArgs)
	}

	// 4. Verify Go MCP JSON-RPC 2.0 (both direct HTTP handler and stdio loop) + real preview_frame + M27 style tool
	svc, err := NewService(Config{
		DataDir:            t.TempDir(),
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	tc := svc.Toolchain()
	proj, err := svc.CreateProject("local-admin", CreateProjectRequest{
		Name:            "MCP工具链验证",
		Ratio:           "9:16",
		Language:        "both",
		SeedSampleShots: true,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Test stdio MCP initialize + tools/list + set_canvas_and_subtitle_style
	stdioIn := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_canvas_and_subtitle_style","arguments":{"aspectRatio":"16:9","canvasWidth":1920,"canvasHeight":1080,"line1":{"posY":-0.48},"line2":{"posY":-0.82}}}}`,
	}, "\n") + "\n"
	var stdioOut bytes.Buffer
	if err := ServeCodexMCPStdio(ctx, strings.NewReader(stdioIn), &stdioOut, svc, "local-admin", proj.ID); err != nil {
		t.Fatalf("ServeCodexMCPStdio failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(stdioOut.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC replies, got %d: %s", len(lines), stdioOut.String())
	}
	var listResp struct {
		Result struct {
			Tools []CodexMCPToolDef `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(lines[1]), &listResp)
	if len(listResp.Result.Tools) != 13 {
		t.Fatalf("expected 13 MCP tools in tools/list, got %d", len(listResp.Result.Tools))
	}
	updatedProj, _ := svc.GetProject("local-admin", proj.ID)
	if updatedProj.Timeline.Ratio != "16:9" || updatedProj.Timeline.SubtitleStyle == nil || updatedProj.Timeline.SubtitleStyle.Line1.PosY != -0.48 || updatedProj.Timeline.SubtitleStyle.Line2.PosY != -0.82 {
		t.Fatalf("MCP set_canvas_and_subtitle_style did not persist: %+v", updatedProj.Timeline.SubtitleStyle)
	}

	// 5. Verify natural-language auto_bgm_sfx NEVER inserts fake bgm_epic/sfx_sword IDs when project has no audio!
	noFakeRes, err := RunCodexSession(ctx, CodexSessionRequest{
		Timeline:    buildCodexTestTimeline(),
		Instruction: "帮我自动加配乐和音效",
		Bridge:      CodexBridgeConfig{DriverMode: CodexDriverBuiltinNLE, SkipEnvFallback: true},
	})
	if err != nil {
		t.Fatalf("RunCodexSession auto_bgm_sfx: %v", err)
	}
	for _, c := range noFakeRes.Timeline.Clips {
		if c.AssetID == "bgm_epic" || c.AssetID == "sfx_sword" {
			t.Fatalf("FORBIDDEN fake asset ID inserted into timeline: %+v", c)
		}
	}

	// 6. Verify real FFmpeg silencedetect + MCP preview_frame when FFmpeg is available
	if tc.Available {
		// Create audio with 1.0s tone + 1.2s pure silence + 1.0s tone
		silWav := filepath.Join(t.TempDir(), "tone_silence_tone.wav")
		cmd := exec.CommandContext(ctx, tc.FFmpegPath,
			"-nostdin", "-hide_banner", "-v", "error", "-y",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=1.0",
			"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=1.2",
			"-f", "lavfi", "-i", "sine=frequency=523:duration=1.0",
			"-filter_complex", "[0:a][1:a][2:a]concat=n=3:v=0:a=1[a]",
			"-map", "[a]", silWav,
		)
		if err := cmd.Run(); err != nil {
			t.Fatalf("create tone_silence_tone.wav: %v", err)
		}
		spans, err := DetectAudioSilencesFFmpeg(ctx, tc.FFmpegPath, silWav, -35.0, 0.5)
		if err != nil || len(spans) == 0 {
			t.Fatalf("expected FFmpeg silencedetect to detect real 1.2s silence span, err=%v spans=%+v", err, spans)
		}
		if spans[0].DurationSec < 0.9 || spans[0].DurationSec > 1.5 {
			t.Fatalf("unexpected detected silence duration: %+v", spans[0])
		}

		// Also test MCP preview_frame returns valid base64 JPEG
		userRoot, _ := svc.Sandbox().UserRoot("local-admin")
		vidPath := filepath.Join(userRoot, "media", "mcp_frame_test.mp4")
		_ = os.MkdirAll(filepath.Dir(vidPath), 0o755)
		makeRealTestMP4(t, tc, vidPath, 480, 270, "2.0")
		proj2, _ := svc.CreateProject("local-admin", CreateProjectRequest{Name: "MCP看帧测试", Ratio: "16:9", Language: "zh", SeedSampleShots: false})
		_, _, err = svc.ImportProjectMedia(ctx, "local-admin", proj2.ID, []string{vidPath}, true)
		if err != nil {
			t.Fatalf("ImportProjectMedia for MCP frame: %v", err)
		}
		frameRPC, err := svc.HandleCodexMCPJSONRPC(ctx, "local-admin", proj2.ID, []byte(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"preview_frame","arguments":{"at":0.5}}}`))
		if err != nil {
			t.Fatalf("MCP preview_frame RPC error: %v", err)
		}
		var frameResp struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Type     string `json:"type"`
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"content"`
			} `json:"result"`
		}
		_ = json.Unmarshal(frameRPC, &frameResp)
		if frameResp.Result.IsError || len(frameResp.Result.Content) < 2 || frameResp.Result.Content[1].MimeType != "image/jpeg" {
			t.Fatalf("unexpected MCP preview_frame response: %s", string(frameRPC))
		}
		rawJpg, decErr := base64.StdEncoding.DecodeString(frameResp.Result.Content[1].Data)
		if decErr != nil || len(rawJpg) < 200 || rawJpg[0] != 0xFF || rawJpg[1] != 0xD8 {
			t.Fatalf("MCP preview_frame returned invalid JPEG base64: err=%v len=%d", decErr, len(rawJpg))
		}
	}
}
