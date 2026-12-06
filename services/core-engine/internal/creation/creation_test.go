package creation

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestCombatPromptUnder15sContinuityAndBillingRefund(t *testing.T) {
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	svc, err := NewService(Config{DataDir: dir, Mode: "local", Membership: mem})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	uBefore, _, _, _ := mem.GetState("local-admin")
	// 1. Simulated error -> 100% automatic RefundReservation!
	_, err = svc.GenerateCombatPrompts("local-admin", CombatPromptRequest{
		StoryText:    "林风挥剑迎战",
		SimulateFail: true,
	})
	if err == nil {
		t.Fatalf("expected error on SimulateFail")
	}
	uAfterFail, _, _, _ := mem.GetState("local-admin")
	if uAfterFail.TotalAvailableMicros() != uBefore.TotalAvailableMicros() || uAfterFail.ReservedMicros != 0 {
		t.Fatalf("expected 100%% refund on failure, before=%d after=%d reserved=%d",
			uBefore.TotalAvailableMicros(), uAfterFail.TotalAvailableMicros(), uAfterFail.ReservedMicros)
	}

	// 2. Real long fight narrative with TargetTotalSec = 52s & reference materials -> every segment MUST be <= 15s!
	res, err := svc.GenerateCombatPrompts("local-admin", CombatPromptRequest{
		StoryText:      "破庙木门轰然炸碎，林风拔刀横挡黑衣刺客重劈，火星四溅；林风被震退撞裂木柱吐血，单膝撑地借力旋身横扫逼退刺客；沈青衣破窗跃入掷出青霜剑与林风合击，刺穿刺客护盾将其击飞出庙院。",
		Style:          "wuxia_sword",
		TargetTotalSec: 52,
		MaxSegmentSec:  15,
		Materials: []MaterialRef{
			{Name: "char_lin", Usage: "主角林风外貌参考", MediaType: "image"},
			{Name: "scene_temple", Usage: "古刹风雪构图参考", MediaType: "image"},
		},
	})
	if err != nil {
		t.Fatalf("GenerateCombatPrompts: %v", err)
	}
	if len(res.Segments) < 4 {
		t.Fatalf("expected >= 4 segments for 52s fight, got %d", len(res.Segments))
	}
	if res.BillingMode != BillingModeFreeOfflineFallback || res.ChargedMicros != 0 || res.ChargedPoints != 0 {
		t.Fatalf("offline combat prompt template must never deduct real credits: mode=%q micros=%d pts=%v", res.BillingMode, res.ChargedMicros, res.ChargedPoints)
	}
	uAfterCombat, _, _, _ := mem.GetState("local-admin")
	if uAfterCombat.TotalAvailableMicros() != uBefore.TotalAvailableMicros() {
		t.Fatalf("offline combat prompt must not change credit balance: before=%d after=%d", uBefore.TotalAvailableMicros(), uAfterCombat.TotalAvailableMicros())
	}
	for i, seg := range res.Segments {
		if seg.DurationSec < 1 || seg.DurationSec > 15 {
			t.Fatalf("segment %d duration %ds violated <=15s hard rule!", i+1, seg.DurationSec)
		}
		if !strings.Contains(seg.FullPrompt, "@material[char_lin]") || !strings.Contains(seg.FullPrompt, "参考资料清单：") {
			t.Fatalf("segment %d missing mandatory @material reference: %s", i+1, seg.FullPrompt)
		}
		if i > 0 {
			if seg.PrevAnchor != res.Segments[i-1].NextAnchor || !strings.Contains(seg.FullPrompt, "承接上一镜：") {
				t.Fatalf("segment %d broke continuity anchor!", i+1)
			}
		}
	}
}

func TestDocxOpenXMLZipStructureAndCopywritingModes(t *testing.T) {
	cpRes, err := ProcessCopywriting(CopywritingProcessRequest{
		Mode:      "extract_72_dialogue",
		Title:     "第34集对白提取",
		InputText: "0-4秒：[音效：雷鸣] 林风：“谁在暗处窥探？”\n4-8.5秒：[屏幕道具：玉佩发光] 沈青衣：“是我，快随我撤离 <&>！”",
	})
	if err != nil {
		t.Fatalf("ProcessCopywriting: %v", err)
	}
	if cpRes.LineCount != 2 || strings.Contains(cpRes.ProcessedText, "屏幕道具") {
		t.Fatalf("expected 2 clean dialogues without props/SFX, got: %s", cpRes.ProcessedText)
	}

	docxBytes, err := BuildDocxBytes("《风雪断魂刀》台词定稿 <&>", "V6.0 纯正 OpenXML 导出验证", cpRes.Lines)
	if err != nil {
		t.Fatalf("BuildDocxBytes: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("zip.NewReader failed on .docx: %v", err)
	}
	requiredFiles := map[string]bool{
		"[Content_Types].xml":          false,
		"_rels/.rels":                  false,
		"word/_rels/document.xml.rels": false,
		"word/styles.xml":              false,
		"word/document.xml":            false,
	}
	var docXML string
	for _, f := range zr.File {
		if _, ok := requiredFiles[f.Name]; ok {
			requiredFiles[f.Name] = true
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()

		// Parse every XML part strictly with encoding/xml to guarantee 0 malformed tags!
		dec := xml.NewDecoder(bytes.NewReader(raw))
		for {
			_, xErr := dec.Token()
			if xErr == io.EOF {
				break
			}
			if xErr != nil {
				t.Fatalf("invalid XML inside %s: %v", f.Name, xErr)
			}
		}
		if f.Name == "word/document.xml" {
			docXML = string(raw)
		}
	}
	for name, present := range requiredFiles {
		if !present {
			t.Fatalf("missing mandatory OpenXML entry %s in .docx", name)
		}
	}
	if !strings.Contains(docXML, "谁在暗处窥探") || !strings.Contains(docXML, "&lt;&amp;&gt;") {
		t.Fatalf("expected escaped Chinese dialogue inside word/document.xml, got: %s", docXML)
	}
}

func TestTTSWaveCoverMangaBgmAndSubtitleRemovalSandbox(t *testing.T) {
	dir := t.TempDir()
	mem, _ := membership.NewEngine(dir)
	code, _, err := mem.GenerateRedeemCode(500, "pro_monthly", "creation_test_seed")
	if err != nil {
		t.Fatalf("GenerateRedeemCode: %v", err)
	}
	if _, _, err := mem.Redeem("u_tenant1", code); err != nil {
		t.Fatalf("Redeem: %v", err)
	}

	// Prepare local audio index fixture
	idxFile := filepath.Join(dir, "mock_audio_index.json")
	_ = os.WriteFile(idxFile, []byte(`{"UpdatedAt":"2026-12-05","Items":[{"Name":"测试刀剑碰撞音效01","Folder":"音效库\\打斗音效","Extension":"WAV","Kind":"音效","DurationSeconds":1.5}]}`), 0o644)

	editSvc, err := editing.NewService(editing.Config{
		DataDir:            dir,
		Mode:               "server",
		WorkspaceConfigDir: filepath.Join("..", "..", "..", "..", "config"),
		Membership:         mem,
	})
	if err != nil {
		t.Fatalf("editing.NewService: %v", err)
	}

	svc, err := NewService(Config{
		DataDir:    dir,
		Mode:       "server",
		Membership: mem,
		Sandbox:    editSvc.Sandbox(),
		Toolchain:  editSvc.Toolchain(),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	balBeforeOffline, _, _, _ := mem.GetState("u_tenant1")

	// 1. TTS synthesis without a running real engine MUST return an explicit Chinese error (NO fake sine-wave beep!) and deduct 0 credits!
	_, ttsErr := svc.SynthesizeTTSBatch(context.Background(), "u_tenant1", TTSSynthesizeRequest{
		Lines: []TTSLineInput{{Character: "林风", VoiceID: "vc_linfeng", Emotion: "果断", Text: "拔刀吧，今日一决高下！"}},
	})
	if ttsErr == nil || !strings.Contains(ttsErr.Error(), "请先在 TTS 配音工作台启动本机 Index-TTS2 或 VoxCPM2 模型服务") {
		t.Fatalf("expected explicit ErrRealTTSUnavailable when no real TTS engine is running, got err=%v", ttsErr)
	}
	// CloneVoiceFromUpload without a running real engine MUST also reject instead of faking a pitch-hash clone!
	fakeWav := encodePCM16MonoWAV(make([]int16, 1200), 24000)
	if _, cloneErr := svc.CloneVoiceFromUpload("u_tenant1", "假克隆测试", "测试", "ref.wav", bytes.NewReader(fakeWav)); cloneErr == nil || !strings.Contains(cloneErr.Error(), "Index-TTS2") {
		t.Fatalf("expected explicit error from CloneVoiceFromUpload without real engine, got err=%v", cloneErr)
	}

	// 2. Cover generator produces SVG + valid PNG DataURI + Photoshop .jsx (offline template -> 0 charge)
	covRes, err := svc.GenerateCovers("u_tenant1", CoverGenerateRequest{
		DramaTitle:   "断魂刀",
		EpisodeStart: 1,
		EpisodeEnd:   2,
		AspectRatio:  "9:16",
	})
	if err != nil || len(covRes.Posters) != 2 || !strings.HasPrefix(covRes.Posters[0].PNGDataURI, "data:image/png;base64,") || !strings.Contains(covRes.PhotoshopJSX, "#target photoshop") {
		t.Fatalf("GenerateCovers failed: err=%v", err)
	}
	if covRes.BillingMode != BillingModeFreeOfflineFallback || covRes.ChargedMicros != 0 || covRes.ChargedPoints != 0 {
		t.Fatalf("offline cover generator MUST be free_offline_fallback with 0 charge, got %+v", covRes.BillingMode)
	}

	// 3. Manga character consistency & BGM recommender (offline templates -> 0 charge)
	mangaRes, err := svc.GenerateConsistentMangaPrompts("u_tenant1", MangaGenerateRequest{RawShots: []string{"林风迎风而立"}})
	if err != nil || mangaRes.BillingMode != BillingModeFreeOfflineFallback || mangaRes.ChargedMicros != 0 || mangaRes.ChargedPoints != 0 {
		t.Fatalf("GenerateConsistentMangaPrompts failed or falsely charged: res=%+v err=%v", mangaRes, err)
	}
	bgmRes, err := svc.RecommendBGM("u_tenant1", BGMRecommendRequest{ScriptExcerpt: "刀光剑影生死搏杀"})
	if err != nil || bgmRes.BillingMode != BillingModeFreeOfflineFallback || bgmRes.ChargedMicros != 0 || bgmRes.ChargedPoints != 0 {
		t.Fatalf("RecommendBGM failed or falsely charged: res=%+v err=%v", bgmRes, err)
	}

	// Verify 0 credits deducted across ALL offline fallback tools!
	balAfterOffline, _, _, _ := mem.GetState("u_tenant1")
	if balAfterOffline.TotalAvailableMicros() != balBeforeOffline.TotalAvailableMicros() {
		t.Fatalf("P0-13 REGRESSION: offline fallbacks deducted credits! before=%d after=%d", balBeforeOffline.TotalAvailableMicros(), balAfterOffline.TotalAvailableMicros())
	}

	// 4. Subtitle Removal: Server Mode Sandbox Confinement BEFORE Billing!
	uSnapBefore, _, _, _ := mem.GetState("u_tenant1")
	for _, attackPath := range []string{`C:\Windows\System32\cmd.exe`, `\\192.168.1.10\share\v.mp4`, `../../outside.mp4`} {
		_, sErr := svc.ExecuteSubtitleRemoval(context.Background(), "u_tenant1", SubtitleRemovalRequest{
			InputVideoPath: attackPath,
			X:              10, Y: 75, Width: 80, Height: 15,
		})
		if !errors.Is(sErr, editing.ErrSandboxForbidden) && !errors.Is(sErr, editing.ErrSandboxBadPath) {
			t.Fatalf("expected sandbox block on %q, got %v", attackPath, sErr)
		}
	}
	uSnapAfterBlock, _, _, _ := mem.GetState("u_tenant1")
	if uSnapAfterBlock.TotalAvailableMicros() != uSnapBefore.TotalAvailableMicros() {
		t.Fatalf("sandbox rejection must NEVER deduct credits!")
	}

	// Seed real sandbox MP4 for u_tenant1 and run FFmpeg delogo if FFmpeg is available on this machine
	if editSvc.Toolchain().Available {
		if _, err := editSvc.SeedDemoWorkspace(context.Background(), "u_tenant1"); err != nil {
			t.Fatalf("SeedDemoWorkspace: %v", err)
		}
		// Test failure refund first
		balPreFail, _, _, _ := mem.GetState("u_tenant1")
		_, failErr := svc.ExecuteSubtitleRemoval(context.Background(), "u_tenant1", SubtitleRemovalRequest{
			InputVideoPath: "media/ep02_letterbox_test.mp4",
			X:              10, Y: 72, Width: 80, Height: 14,
			SimulateFail: true,
		})
		if failErr == nil {
			t.Fatalf("expected error on SimulateFail")
		}
		balPostFail, _, _, _ := mem.GetState("u_tenant1")
		if balPostFail.TotalAvailableMicros() != balPreFail.TotalAvailableMicros() {
			t.Fatalf("expected 100%% refund on subtitle-removal error")
		}

		// Real FFmpeg delogo execution!
		subOut, err := svc.ExecuteSubtitleRemoval(context.Background(), "u_tenant1", SubtitleRemovalRequest{
			InputVideoPath: "media/ep02_letterbox_test.mp4",
			X:              10, Y: 72, Width: 80, Height: 14,
		})
		if err != nil {
			t.Fatalf("real FFmpeg ExecuteSubtitleRemoval failed: %v", err)
		}
		if !strings.HasPrefix(subOut.OutputDisplayPath, "subtitle_removed/") {
			t.Fatalf("unexpected output display path: %s", subOut.OutputDisplayPath)
		}
	}

	// 5. Local mode audio index mounting verification
	localSvc, _ := NewService(Config{DataDir: dir, Mode: "local", AudioIndexPath: idxFile})
	meta := localSvc.AudioLibraryMeta()
	if meta["mountedIndexCount"].(int) != 1 {
		t.Fatalf("expected 1 mounted local audio index item, got %+v", meta)
	}
}

func TestP013AndP003RealUpstreamTTSBillingFallbackRefundAndBYOKSpoofBlocked(t *testing.T) {
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	code, _, err := mem.GenerateRedeemCode(500, "pro_monthly", "tts_billing_test")
	if err != nil {
		t.Fatalf("GenerateRedeemCode: %v", err)
	}
	if _, _, err := mem.Redeem("u_paid", code); err != nil {
		t.Fatalf("Redeem: %v", err)
	}

	// Spin up mock real VoxCPM upstream server that toggles healthy WAV vs HTTP 500 failure
	failUpstream := false
	sampleWav := synthesizeTestFixtureWAV(24000, 14400)
	voxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream {
			http.Error(w, "upstream overloaded", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(sampleWav)
	}))
	defer voxSrv.Close()

	svc, err := NewService(Config{
		DataDir:                dir,
		Mode:                   "server",
		Membership:             mem,
		PlatformVoxCPMEndpoint: voxSrv.URL,
		BYOKChannelVerifier: func(userID, channelID string) bool {
			return userID == "u_paid" && channelID == "ch_verified_private_1"
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. P0-03: Client spoofs byok=true WITHOUT a verified private channel -> MUST STILL CHARGE real credits!
	bal0, _, _, _ := mem.GetState("u_paid")
	spoofRes, err := svc.SynthesizeTTSBatch(context.Background(), "u_paid", TTSSynthesizeRequest{
		Lines: []TTSLineInput{{Character: "林风", VoiceID: "vc_linfeng", Text: "客户端伪造 BYOK 必须照常扣费"}},
		BYOK:  true, // Spoofed! No channelId!
	})
	if err != nil {
		t.Fatalf("SynthesizeTTSBatch real upstream failed: %v", err)
	}
	bal1, _, _, _ := mem.GetState("u_paid")
	if spoofRes.BillingMode != BillingModeStandardCredits || spoofRes.ChargedMicros <= 0 || spoofRes.ChargedPoints <= 0 {
		t.Fatalf("P0-03 REGRESSION: spoofed byok=true bypassed real TTS billing! mode=%q micros=%d pts=%v", spoofRes.BillingMode, spoofRes.ChargedMicros, spoofRes.ChargedPoints)
	}
	if bal1.TotalAvailableMicros() != bal0.TotalAvailableMicros()-spoofRes.ChargedMicros {
		t.Fatalf("expected exact credit deduction %d, before=%d after=%d", spoofRes.ChargedMicros, bal0.TotalAvailableMicros(), bal1.TotalAvailableMicros())
	}
	if spoofRes.Items[0].EngineUsed != "voxcpm_upstream" {
		t.Fatalf("expected real voxcpm_upstream engine, got %q", spoofRes.Items[0].EngineUsed)
	}

	// 2. Client passes byok=true with an UNOWNED/fake channelId -> verifier rejects -> STILL charges real credits!
	fakeChanRes, err := svc.SynthesizeTTSBatch(context.Background(), "u_paid", TTSSynthesizeRequest{
		Lines:     []TTSLineInput{{Character: "林风", VoiceID: "vc_linfeng", Text: "伪造通道ID必须照常扣费"}},
		BYOK:      true,
		ChannelID: "ch_other_user_or_system",
	})
	if err != nil || fakeChanRes.BillingMode != BillingModeStandardCredits || fakeChanRes.ChargedMicros <= 0 {
		t.Fatalf("expected unverified channelId to charge standard credits, got res=%+v err=%v", fakeChanRes, err)
	}

	// 3. Server-verified private BYOK channel -> allowed as verified_byok with 0 platform deduction!
	balBeforeVerified, _, _, _ := mem.GetState("u_paid")
	byokRes, err := svc.SynthesizeTTSBatch(context.Background(), "u_paid", TTSSynthesizeRequest{
		Lines:     []TTSLineInput{{Character: "林风", VoiceID: "vc_linfeng", Text: "服务端核验通过的私有渠道免扣平台积分"}},
		BYOK:      true,
		ChannelID: "ch_verified_private_1",
	})
	if err != nil || byokRes.BillingMode != BillingModeVerifiedBYOK || byokRes.ChargedMicros != 0 {
		t.Fatalf("expected verified_byok with 0 charge, got res=%+v err=%v", byokRes, err)
	}
	balAfterVerified, _, _, _ := mem.GetState("u_paid")
	if balAfterVerified.TotalAvailableMicros() != balBeforeVerified.TotalAvailableMicros() {
		t.Fatalf("verified_byok should not deduct platform credits")
	}

	// 4. P0-13 + No Fake Beep: Upstream VoxCPM fails -> MUST return real error AND auto-refund 100% (never fake sine-wave success!)
	failUpstream = true
	balBeforeFallback, _, _, _ := mem.GetState("u_paid")
	_, fbErr := svc.SynthesizeTTSBatch(context.Background(), "u_paid", TTSSynthesizeRequest{
		Lines: []TTSLineInput{{Character: "林风", VoiceID: "vc_linfeng", Text: "上游异常必须明确报错并全额退回积分，严禁吐假正弦波"}},
	})
	if fbErr == nil {
		t.Fatalf("REGRESSION: upstream 500 must fail explicitly and NEVER return fake sine-wave beep success!")
	}
	balAfterFallback, _, _, _ := mem.GetState("u_paid")
	if balAfterFallback.TotalAvailableMicros() != balBeforeFallback.TotalAvailableMicros() || balAfterFallback.ReservedMicros != 0 {
		t.Fatalf("expected 100%% refund when real TTS upstream fails: before=%d after=%d reserved=%d",
			balBeforeFallback.TotalAvailableMicros(), balAfterFallback.TotalAvailableMicros(), balAfterFallback.ReservedMicros)
	}

	// 5. P0-03 direct check on withBilling (covers ExecuteSubtitleRemoval video_inpaint path even without FFmpeg)
	balBeforeSub, _, _, _ := mem.GetState("u_paid")
	_, subCharged, subMode, err := svc.withBilling("u_paid", "video_inpaint", 0, true, "", func() error { return nil })
	if err != nil || subMode != BillingModeStandardCredits || subCharged <= 0 {
		t.Fatalf("P0-03 REGRESSION: withBilling trusted spoofed byok=true! mode=%q charged=%d err=%v", subMode, subCharged, err)
	}
	balAfterSub, _, _, _ := mem.GetState("u_paid")
	if balAfterSub.TotalAvailableMicros() != balBeforeSub.TotalAvailableMicros()-subCharged {
		t.Fatalf("expected video_inpaint credits deducted on spoofed byok=true")
	}
}

func TestP016CoverPhotoshopJSXCodeInjectionBlocked(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	maliciousTitle := "测试剧\napp.system(\"calc.exe\");\r\n\"; eval('pwn'); // \u2028alert(1)\u2029*/ /*\x00\x07\x1b../../../evil"
	maliciousSub := "副标题\"; app.system('cmd /c whoami'); 'injected'\u2028\x01"
	maliciousBadge := "角标\\\"\n\r'alert(2)'\u2029\x7f"

	res, err := svc.GenerateCovers("u_sec", CoverGenerateRequest{
		DramaTitle:   maliciousTitle,
		Subtitle:     maliciousSub,
		TagBadge:     maliciousBadge,
		EpisodeStart: 1,
		EpisodeEnd:   2,
		AspectRatio:  "9:16",
	})
	if err != nil {
		t.Fatalf("GenerateCovers: %v", err)
	}
	jsx := res.PhotoshopJSX

	// 1. Raw Unicode line terminators & dangerous control chars MUST NOT exist anywhere in generated .jsx!
	if strings.ContainsRune(jsx, '\u2028') || strings.ContainsRune(jsx, '\u2029') {
		t.Fatalf("P0-16 REGRESSION: raw U+2028/U+2029 line separator leaked into JSX!")
	}
	for _, r := range jsx {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
			t.Fatalf("P0-16 REGRESSION: raw control character 0x%X leaked into JSX!", r)
		}
	}

	// 2. Lines 1..3 MUST remain strictly the two comment lines + #target photoshop (ZERO comment breakout!)
	lines := strings.Split(jsx, "\n")
	if len(lines) < 4 {
		t.Fatalf("unexpected short JSX script")
	}
	if !strings.HasPrefix(lines[0], "// ") || !strings.HasPrefix(lines[1], "// 剧名: ") || strings.TrimSpace(lines[2]) != "#target photoshop" {
		t.Fatalf("P0-16 REGRESSION: comment line breakout detected!\nline0=%q\nline1=%q\nline2=%q", lines[0], lines[1], lines[2])
	}

	// 3. No top-level / standalone injected ExtendScript statements may appear on any line!
	for idx, ln := range lines {
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(trim, "app.system(") || strings.HasPrefix(trim, "eval(") || strings.HasPrefix(trim, "alert(1)") || strings.HasPrefix(trim, "alert(2)") {
			t.Fatalf("P0-16 REGRESSION: executable injected statement found at line %d: %q", idx+1, trim)
		}
	}

	// 4. Verify variable literals properly escape quotes, backslashes, newlines, and U+2028/U+2029
	if !strings.Contains(jsx, `\napp.system(\"calc.exe\");\r\n`) || !strings.Contains(jsx, `\u2028`) || !strings.Contains(jsx, `\u2029`) || !strings.Contains(jsx, `\'pwn\'`) {
		t.Fatalf("expected strict ExtendScript string escaping in dramaTitle literal, got:\n%s", jsx)
	}

	// 5. Verify safeFilePrefix blocks path traversal (.., /, \)
	for _, ln := range lines {
		if strings.Contains(ln, "var safeFilePrefix") {
			if strings.Contains(ln, "..") || strings.Contains(ln, "/") || strings.Contains(ln, `\\`) {
				t.Fatalf("safeFilePrefix must not contain path traversal tokens: %q", ln)
			}
		}
	}
}

func TestRealGradioCloneAndSynthesizeBridge(t *testing.T) {
	realWav := encodePCM16MonoWAV(make([]int16, 4800), 24000)
	var gotUpload, gotGenerate bool
	gradioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/gradio_api/info" || r.URL.Path == "/":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"named_endpoints":{"/generate":{}}}`))
		case r.URL.Path == "/gradio_api/upload" && r.Method == http.MethodPost:
			gotUpload = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`["/tmp/gradio/cloned_ref.wav"]`))
		case r.URL.Path == "/gradio_api/call/generate" && r.Method == http.MethodPost:
			gotGenerate = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"event_id":"ev_real_1"}`))
		case r.URL.Path == "/gradio_api/call/generate/ev_real_1" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: complete\ndata: [{\"path\":\"/tmp/gen.wav\",\"url\":\"/gradio_api/file=/tmp/gen.wav\"}, 1]\n\n"))
		case strings.HasPrefix(r.URL.Path, "/gradio_api/file="):
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(realWav)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gradioSrv.Close()

	svc, err := NewService(Config{
		DataDir:                t.TempDir(),
		Mode:                   "server",
		PlatformVoxCPMEndpoint: gradioSrv.URL,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	prof, err := svc.CloneVoiceFromUpload("u_real", "真声参考音", "沉稳", "voice.wav", bytes.NewReader(realWav))
	if err != nil {
		t.Fatalf("CloneVoiceFromUpload failed with real endpoint: %v", err)
	}
	if prof.RefAudioFile == "" {
		t.Fatalf("expected real normalized reference file stored on cloned profile, got %+v", prof)
	}

	res, err := svc.SynthesizeTTSBatch(context.Background(), "u_real", TTSSynthesizeRequest{
		Lines: []TTSLineInput{{Character: "旁白", VoiceID: prof.ID, Emotion: "沉稳大气", Text: "真实模型语音推理测试。"}},
	})
	if err != nil {
		t.Fatalf("SynthesizeTTSBatch via real Gradio failed: %v", err)
	}
	if !gotUpload || !gotGenerate || len(res.Items) != 1 || res.Items[0].EngineUsed != "voxcpm2_gradio" {
		t.Fatalf("expected genuine Gradio upload+generate flow, got upload=%v gen=%v items=%+v", gotUpload, gotGenerate, res.Items)
	}
}

// synthesizeTestFixtureWAV builds a deterministic 16-bit mono PCM RIFF WAVE fixture strictly for httptest mocks.
func synthesizeTestFixtureWAV(sampleRate, sampleCount int) []byte {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	if sampleCount <= 0 {
		sampleCount = 12000
	}
	pcm := make([]int16, sampleCount)
	const period = 133
	for i := range pcm {
		pcm[i] = int16(((i % period) - period/2) * 240)
	}
	return encodePCM16MonoWAV(pcm, sampleRate)
}
