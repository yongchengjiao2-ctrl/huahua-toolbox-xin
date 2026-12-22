package editing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/timeline"
)

// BugFix #6: Verify natural chapter sorting (main chapter "第4章"/"4" before "4-1"/"4-2"/"4-10", "-2" before "-10", Chinese + Arabic numerals)
// and 7.2 dialogue extraction + ASR anomaly isolation.
func TestBugFix6_NaturalChapterSortAnd72ScriptExtraction(t *testing.T) {
	unsorted := []string{
		"4-10.mp4",
		"第十二章.mp4",
		"4-2.mp4",
		"4-1.mp4",
		"第4章.mp4",
		"第十章.mp4",
		"第一章.mp4",
		"第一百零二章.mp4",
		"2.mp4",
	}
	got := SortChapterStrings(unsorted)
	want := []string{
		"第一章.mp4",
		"2.mp4",
		"第4章.mp4",
		"4-1.mp4",
		"4-2.mp4",
		"4-10.mp4",
		"第十章.mp4",
		"第十二章.mp4",
		"第一百零二章.mp4",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("natural chapter sort mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	// Verify ParseEpisodeNumber does NOT misread "04-横版封面-2026.png" as episode 2026!
	if ep, ok := ParseEpisodeNumber("04-横版封面-2026.png"); !ok || ep != 4 {
		t.Fatalf("expected episode 4 for 04-横版封面-2026.png, got %d (ok=%v)", ep, ok)
	}

	// Verify 7.2 script dialogue extraction excludes screen props & strips SFX brackets
	script := `
镜号 7.2-01
画面：暴风雪夜破庙全景
【屏幕字：大乾禁地·闲人免入】
【音效：狂风呼啸】
萧寒：（拔剑冷笑）是谁在门外装神弄鬼？
镜号 7.2-02
[道具字：玄铁令牌]
苏晚（OS）：他的内力竟然暴涨了3.14倍！（倒吸凉气）
镜号 7.2-03
夜枭：交出令牌，饶你不死！
`
	lines := Extract72Dialogues(script, "domestic")
	if len(lines) != 3 {
		t.Fatalf("expected 3 extracted spoken lines (excluding props/SFX), got %d: %+v", len(lines), lines)
	}
	if lines[0].Speaker != "萧寒" || lines[0].TextZh != "是谁在门外装神弄鬼？" {
		t.Fatalf("line 0 unexpected: %+v", lines[0])
	}
	if lines[1].Speaker != "苏晚" || lines[1].TextZh != "他的内力竟然暴涨了3.14倍！" {
		t.Fatalf("line 1 unexpected: %+v", lines[1])
	}

	// Verify ASR anomaly handling: Line 1 valid (0..2000ms), Line 2 overlaps Line 1 (1500..3000ms), Line 3 missing ASR cue!
	// Neither Line 2 nor Line 3 may fabricate overlapping timestamps -> both must go to ReviewItems!
	cues := []ASRCue{
		{Index: 1, StartMs: 0, EndMs: 2000, Confidence: 0.96},
		{Index: 2, StartMs: 1500, EndMs: 3000, Confidence: 0.92}, // overlaps line 1!
	}
	aligned, review := AlignRoughCutDialogues(lines, cues, 10000, false)
	if len(aligned) != 1 || aligned[0].LineIndex != 1 {
		t.Fatalf("expected only line 1 aligned, got %+v", aligned)
	}
	if len(review) != 2 {
		t.Fatalf("expected 2 anomalous lines in ReviewItems, got %+v", review)
	}
	if review[0].ReasonCode != "timestamp_overlap" || review[1].ReasonCode != "missing_asr_timestamp" {
		t.Fatalf("unexpected review reason codes: %+v", review)
	}
}

// BugFix #4: Verify ProductionWorkflow strictly preserves user's trailerRatio ("9:16") & promoteRatio ("4:5"),
// supports skipEpisodeCover & 2K dimensions, saves 花花制作续作.json on interrupt, and completes via resume=true!
func TestBugFix4_ProductionWorkflowRatiosAndCheckpointResume(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "local",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Run workflow with interruptAfterSteps=2 (total steps: 2 split + 1 trailer + 1 promote = 4 steps)
	cp1, err := svc.RunProductionWorkflow(context.Background(), "local-admin", ProductionWorkflowRequest{
		Title:               "寒江孤影",
		MakeSplit:           true,
		SplitMode:           "firstTen",
		FirstTenMin:         120,
		EpisodeCount:        2,
		SkipEpisodeCover:    true,
		MakeCovers:          false,
		SplitRatio:          "9:16",
		Trailer:             true,
		TrailerCount:        1,
		TrailerMinSec:       15,
		TrailerRatio:        "9:16", // Legacy bug forced this to "16:9"!
		Promote:             true,
		PromoteCount:        1,
		PromoteMinSec:       20,
		PromoteRatio:        "4:5", // Legacy bug forced this to "16:9" and rejected "4:5"!
		Quality2K:           true,
		SplitOutputDir:      "wf/split",
		TrailerOutputDir:    "wf/trailer",
		PromoteOutputDir:    "wf/promote",
		InterruptAfterSteps: 2,
	})
	if err != nil {
		t.Fatalf("RunProductionWorkflow (interrupted): %v", err)
	}
	if !cp1.CanResume || cp1.CompletedCount != 2 || cp1.TotalCount != 4 || cp1.Status != "interrupted" {
		t.Fatalf("expected interrupted checkpoint 2/4, got: %+v", cp1)
	}
	if cp1.TrailerRatio != "9:16" || cp1.PromoteRatio != "4:5" {
		t.Fatalf("BugFix #4 regression! ratios overwritten: trailer=%s promote=%s", cp1.TrailerRatio, cp1.PromoteRatio)
	}

	// Resume from 花花制作续作.json without resending ratios -> must inherit saved ratios & finish remaining 2 steps!
	cp2, err := svc.RunProductionWorkflow(context.Background(), "local-admin", ProductionWorkflowRequest{
		MakeSplit:      true,
		SplitOutputDir: "wf/split",
		Resume:         true,
	})
	if err != nil {
		t.Fatalf("RunProductionWorkflow (resume): %v", err)
	}
	if cp2.CanResume || cp2.CompletedCount != 4 || cp2.Status != "completed" {
		t.Fatalf("expected completed 4/4 after resume, got: %+v", cp2)
	}
	if cp2.TrailerRatio != "9:16" || cp2.PromoteRatio != "4:5" {
		t.Fatalf("ratios lost after resume: trailer=%s promote=%s", cp2.TrailerRatio, cp2.PromoteRatio)
	}
	// Verify 2K canvas dimensions on trailer (9:16 -> 1440x2560) and promote (4:5 -> 1440x1800)
	for _, st := range cp2.Steps {
		if st.Lane == "trailer" && (st.Width != 1440 || st.Height != 2560) {
			t.Fatalf("trailer 2K 9:16 expected 1440x2560, got %dx%d", st.Width, st.Height)
		}
		if st.Lane == "promote" && (st.Width != 1440 || st.Height != 1800) {
			t.Fatalf("promote 2K 4:5 expected 1440x1800, got %dx%d", st.Width, st.Height)
		}
	}
}

// Test Server Mode Sandbox Redline & Cross-Tenant Isolation (403)
func TestServerModeSandboxConfinementAndTenantIsolation(t *testing.T) {
	dataDir := t.TempDir()
	mem, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	mem.EnsureUserAccount("user_alice", "Alice")
	mem.EnsureUserAccount("user_bob", "Bob")

	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		Membership:         mem,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService(server): %v", err)
	}

	// 1. Malicious path escape vectors in --mode server MUST all fail with ErrSandboxForbidden or ErrSandboxBadPath!
	attackPaths := []string{
		`C:\Windows\System32\drivers\etc\hosts`,
		`D:\other_drive\video.mp4`,
		`/etc/passwd`,
		`\\192.168.1.10\share\secret.mp4`,
		`//server/share/secret.mp4`,
		`../user_bob/media/a.mp4`,
		`media/../../user_bob/project.json`,
		`media/%2e%2e/secret`,
	}
	for _, atk := range attackPaths {
		_, err := svc.sandbox.ResolvePath("user_alice", atk, "")
		if !errors.Is(err, ErrSandboxForbidden) && !errors.Is(err, ErrSandboxBadPath) {
			t.Fatalf("SECURITY FAILURE: path %q was NOT blocked in --mode server (err=%v)", atk, err)
		}
	}

	// 2. Cross-user project access: Alice creates a project -> Bob MUST receive ErrProjectForbidden!
	aliceProj, err := svc.CreateProject("user_alice", CreateProjectRequest{
		Name:  "Alice私有漫剧精剪",
		Ratio: "4:5",
		FPS:   "23.976",
	})
	if err != nil {
		t.Fatalf("Alice CreateProject: %v", err)
	}

	if _, err := svc.GetProject("user_bob", aliceProj.ID); !errors.Is(err, ErrProjectForbidden) {
		t.Fatalf("SECURITY FAILURE: Bob accessed Alice's project %s (err=%v)", aliceProj.ID, err)
	}
	if _, err := svc.ApplyProjectOperation("user_bob", TimelineOpRequest{ProjectID: aliceProj.ID, Op: "undo"}); !errors.Is(err, ErrProjectForbidden) {
		t.Fatalf("SECURITY FAILURE: Bob mutated Alice's project (err=%v)", err)
	}
}

// Test All Remaining Tools End-to-End (Codex Billing + Duplicate, RoughCut Dual-Mode + Billing,
// SmartMix Dedup, JianyingBatch/Split/Library/.huahua-草稿回收, FirstFrame, BorderDetector, SequenceRename + Rollback)
func TestAll11EditingToolsEndToEndWithRealFFmpeg(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	mem, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	mem.EnsureUserAccount("u_studio", "主剪辑师")

	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		WorkspaceConfigDir: filepath.Join("..", "..", "..", "..", "config"),
		Membership:         mem,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Seed real media, covers, scripts, and mother draft into u_studio's sandbox
	seedRes, err := svc.SeedDemoWorkspace(ctx, "u_studio")
	if err != nil {
		t.Fatalf("SeedDemoWorkspace: %v", err)
	}
	proj := seedRes["activeProject"].(*EditProject)

	// --- Tool 2: codex-edit + M1 Credit Reserve/Settle/Refund/BYOK + ResolveDuplicate ---
	beforeState, _, _, _ := mem.GetState("u_studio")
	startMicros := beforeState.TotalAvailableMicros()

	// 2a) Simulate fail -> 100% credit refund!
	_, recFail, err := svc.ExecuteCodexInstruction("u_studio", CodexExecuteRequest{
		ProjectID: proj.ID,
		Preset:    "simulate_fail",
	})
	if err == nil || recFail == nil || recFail.Status != "refunded" {
		t.Fatalf("expected codex simulate_fail to refund credits, got err=%v rec=%+v", err, recFail)
	}
	afterFail, _, _, _ := mem.GetState("u_studio")
	if afterFail.TotalAvailableMicros() != startMicros {
		t.Fatalf("credits leaked after failed codex run: before=%d after=%d", startMicros, afterFail.TotalAvailableMicros())
	}

	// 2b) Real auto_bgm_sfx preset -> deducts 8 points (8_000_000 micros)!
	projAfterBgm, recOk, err := svc.ExecuteCodexInstruction("u_studio", CodexExecuteRequest{
		ProjectID: proj.ID,
		Preset:    "auto_bgm_sfx",
	})
	if err != nil || recOk.Status != "settled" || recOk.ChargedMicros != 8*membership.MicrocreditScale {
		t.Fatalf("codex auto_bgm_sfx billing mismatch: err=%v rec=%+v", err, recOk)
	}
	if len(projAfterBgm.Timeline.Clips) <= len(proj.Timeline.Clips) {
		t.Fatal("expected BGM & SFX clips added to timeline")
	}

	// 2c) BYOK zero-credit execution
	_, recByok, err := svc.ExecuteCodexInstruction("u_studio", CodexExecuteRequest{
		ProjectID: proj.ID,
		Preset:    "auto_shot_size",
		UseBYOK:   true,
	})
	if err != nil || recByok.ChargedMicros != 0 || recByok.Status != "byok_free" {
		t.Fatalf("expected BYOK 0-credit execution, got err=%v rec=%+v", err, recByok)
	}

	// 2d) ResolveDuplicate: short evidence (<12 chars) must be rejected; valid evidence succeeds & logs ShotReview!
	if _, _, err := svc.CodexResolveDuplicate("u_studio", ResolveDuplicateRequest{
		ProjectID:       proj.ID,
		FirstClipID:     "vid_s02",
		AlternateClipID: "vid_s03",
		KeepClipID:      "vid_s02",
		Evidence:        "太短",
	}); err == nil {
		t.Fatal("expected short evidence (<12 chars) to be rejected")
	}
	_, dupRec, err := svc.CodexResolveDuplicate("u_studio", ResolveDuplicateRequest{
		ProjectID:       proj.ID,
		FirstClipID:     "vid_s02",
		AlternateClipID: "vid_s03",
		KeepClipID:      "vid_s02",
		Evidence:        "第一条眼神情绪更饱满且拔剑动作连贯无抖动，台词咬字清晰",
	})
	if err != nil || dupRec.KeptClipID != "vid_s02" {
		t.Fatalf("CodexResolveDuplicate failed: err=%v rec=%+v", err, dupRec)
	}

	// --- Tool 3: drama-roughcut (Overseas Bilingual Mode + ai_roughcut 15pt billing) ---
	rcRes, err := svc.RunDramaRoughCut(ctx, "u_studio", RoughCutRequest{
		Mode:       "overseas",
		Title:      "海外漫剧第04集双语粗剪",
		Ratio:      "9:16",
		MediaDir:   "media",
		ScriptPath: "scripts/overseas_bilingual.txt",
		// Synthetic timestamps for the three bilingual lines in SeedDemo, no external recognizer.
		ASRCues: []ASRCue{
			{Index: 1, StartMs: 100, EndMs: 1800, Confidence: 0.98},
			{Index: 2, StartMs: 1900, EndMs: 3600, Confidence: 0.97},
			{Index: 3, StartMs: 3700, EndMs: 5400, Confidence: 0.99},
		},
		CreateEditProject: true,
		ExportDraftDir:    "drafts",
	})
	if err != nil {
		t.Fatalf("RunDramaRoughCut(overseas): %v", err)
	}
	// A long line can now span multiple short captions. Check all three source lines.
	lines := map[int]bool{}
	for _, part := range rcRes.Session.AlignedItems {
		if part.TextZh == "" || part.TextEn == "" || part.EndMs <= part.StartMs {
			t.Fatal("invalid bilingual caption", part)
		}
		lines[part.LineIndex] = true
	}
	if rcRes.BillingStatus != "settled" || len(lines) != 3 || !lines[1] || !lines[2] || !lines[3] || rcRes.DraftExport == nil {
		t.Fatalf("unexpected overseas roughcut result: %+v", rcRes.Session.AlignedItems)
	}

	// --- Tool 5: smart-mix (Content-Fingerprint Dedup + Multi-Variant) ---
	userRoot, _ := svc.sandbox.UserRoot("u_studio")
	// Copy 第4章.mp4 to duplicate_copy.mp4 -> SmartMix MUST detect & deduplicate by SHA-256 fingerprint!
	srcMp4 := filepath.Join(userRoot, "media", "第4章.mp4")
	if rawVideo, rErr := os.ReadFile(srcMp4); rErr == nil {
		_ = os.WriteFile(filepath.Join(userRoot, "media", "第4章_重复副本.mp4"), rawVideo, 0o644)
	}
	mixRes, err := svc.PlanSmartMix(ctx, "u_studio", SmartMixRequest{
		MediaDir:          "media",
		MusicPath:         "media/bgm_epic.wav",
		MixMode:           "beat_sync",
		DurationMode:      "fixed",
		TargetSec:         5.0,
		Ratio:             "4:5",
		VariantCount:      2,
		CreateEditProject: true,
	})
	if err != nil {
		t.Fatalf("PlanSmartMix: %v", err)
	}
	if mixRes.DeduplicatedCount < 1 || len(mixRes.Variants) < 1 {
		t.Fatalf("expected SHA-256 deduplication >=1 and variants >=1, got: %+v", mixRes)
	}
	_ = os.Remove(filepath.Join(userRoot, "media", "第4章_重复副本.mp4"))

	// --- Tool 6: jianying-batch (Backup + Scale + Subtitle Clean) ---
	gain := 8.0
	batchRes, err := svc.ApplyJianyingBatch("u_studio", JianyingBatchApplyRequest{
		DraftsRoot:        "drafts",
		TargetDraftNames:  []string{"风雪长歌_合集母稿"},
		CreateBackup:      true,
		TargetRatio:       "9:16",
		UniformScalePct:   105,
		VoiceGainDB:       &gain,
		CleanSubtitles:    true,
		UnifiedFontSize:   9.0,
		AllowWhileRunning: true,
	})
	if err != nil || batchRes.ProcessedCount != 1 || len(batchRes.BackupPaths) != 1 {
		t.Fatalf("ApplyJianyingBatch failed: err=%v res=%+v", err, batchRes)
	}

	// --- Tool 7: jianying-draft-split (Merge Ep1 + "1-2 下半部分" & Generate Independent Drafts) ---
	splitInspect, err := svc.InspectDraftSplit("u_studio", DraftSplitInspectRequest{
		DraftDir:               "drafts/风雪长歌_合集母稿",
		MergeFirstContinuation: true,
		StartEpisodeNumber:     1,
	})
	if err != nil {
		t.Fatalf("InspectDraftSplit: %v", err)
	}
	if len(splitInspect.Episodes) != 3 || splitInspect.Episodes[0].DurationSec != 80.0 {
		t.Fatalf("expected Ep1 (45s + 35s '1-2 下半部分' = 80s) + Ep2 + Ep3 = 3 episodes, got: %+v", splitInspect.Episodes)
	}
	splitExec, err := svc.ExecuteDraftSplit("u_studio", DraftSplitExecuteRequest{
		DraftDir:       "drafts/风雪长歌_合集母稿",
		OutputDir:      "drafts_split",
		DramaTitle:     "风雪长歌",
		Episodes:       splitInspect.Episodes,
		AllowOverwrite: true,
	})
	if err != nil || splitExec.GeneratedCount != 3 {
		t.Fatalf("ExecuteDraftSplit: err=%v res=%+v", err, splitExec)
	}

	// --- Tool 8: jianying-draft-library (SHA-256 Archive + Sync Status + .huahua-草稿回收 + Recover) ---
	lib1, err := svc.ScanDraftLibraryOverview("u_studio", "drafts_split")
	if err != nil || len(lib1.LocalDrafts) != 3 || lib1.LocalDrafts[0].LibraryStatus != "新增" {
		t.Fatalf("ScanDraftLibraryOverview initial: err=%v lib=%+v", err, lib1)
	}
	archEntry, err := svc.ArchiveDraftToLibrary("u_studio", ArchiveDraftRequest{
		DraftDir:   lib1.LocalDrafts[0].DraftPath,
		DramaTitle: "风雪长歌",
	})
	if err != nil || len(archEntry.BundleSHA256) != 64 {
		t.Fatalf("ArchiveDraftToLibrary: err=%v entry=%+v", err, archEntry)
	}
	lib2, _ := svc.ScanDraftLibraryOverview("u_studio", "drafts_split")
	if lib2.LocalDrafts[0].LibraryStatus != "已有同步" {
		t.Fatalf("expected archived draft status '已有同步', got %s", lib2.LocalDrafts[0].LibraryStatus)
	}

	// Recycle draft into .huahua-草稿回收 and then 1-click Recover!
	targetToRecycle := lib2.LocalDrafts[1].DraftPath
	recDraft, err := svc.RecycleDraftSafely("u_studio", targetToRecycle, "测试缺素材安全回收")
	if err != nil {
		t.Fatalf("RecycleDraftSafely: %v", err)
	}
	if _, err := svc.RecoverRecycledDraft("u_studio", recDraft.ID); err != nil {
		t.Fatalf("RecoverRecycledDraft: %v", err)
	}

	// Restore archived draft round-trip into another directory
	restoredPath, err := svc.RestoreDraftFromLibrary("u_studio", archEntry.ID, "drafts_restored")
	if err != nil || restoredPath == "" {
		t.Fatalf("RestoreDraftFromLibrary: err=%v path=%s", err, restoredPath)
	}

	// --- Tool 9: first-frame (Auto-Pair + FFmpeg Synthesis) ---
	pairs, err := svc.PreviewFirstFramePairs("u_studio", "media", "covers")
	if err != nil || len(pairs) == 0 {
		t.Fatalf("PreviewFirstFramePairs: err=%v pairs=%+v", err, pairs)
	}
	ffRes, err := svc.ExecuteFirstFrameBatch(ctx, "u_studio", FirstFrameExecuteRequest{
		VideoDir:  "media",
		CoverDir:  "covers",
		OutputDir: "first_frame_out",
		Mode:      "ffmpeg",
		Ratio:     "9:16",
	})
	if err != nil || ffRes.CompletedCount == 0 {
		t.Fatalf("ExecuteFirstFrameBatch: err=%v res=%+v", err, ffRes)
	}

	// --- Tool 10: video-border-detector (Real FFmpeg cropdetect + blackframe on ep02_letterbox_test.mp4) ---
	if svc.toolchain.Available {
		borderRes, err := svc.ScanVideoBorders(ctx, "u_studio", VideoBorderScanRequest{
			TargetPath:            "media/ep02_letterbox_test.mp4",
			SampleIntervalSeconds: 0.2,
			BlackThreshold:        24,
			MinimumBorderPixels:   10,
			MinimumBorderFraction: 0.05,
		})
		if err != nil || len(borderRes) != 1 {
			t.Fatalf("ScanVideoBorders: err=%v res=%+v", err, borderRes)
		}
		if borderRes[0].Status != "发现黑边" || len(borderRes[0].Incidents) == 0 || borderRes[0].Incidents[0].Shape != "上下黑边" {
			t.Fatalf("expected real FFmpeg cropdetect to detect 上下黑边 on ep02_letterbox_test.mp4, got: %+v", borderRes[0])
		}
	}

	// --- Tool 11: video-sequence-rename (Natural Sort + Atomic Rename + 1-Click Rollback) ---
	renameFolder := filepath.Join(userRoot, "rename_test")
	_ = os.MkdirAll(renameFolder, 0o755)
	origNames := []string{"4-10.mp4", "4-2.mp4", "第4章.mp4", "4-1.mp4"}
	for _, nm := range origNames {
		_ = os.WriteFile(filepath.Join(renameFolder, nm), []byte("dummy_video_"+nm), 0o644)
	}

	tx, plan, err := svc.ExecuteSequenceRename("u_studio", SequenceRenameRequest{
		SourceFolders: []string{"rename_test"},
		RenameInPlace: true,
		NamingMode:    "drama_episode",
		DramaName:     "剑来",
		StartNumber:   1,
	})
	if err != nil {
		t.Fatalf("ExecuteSequenceRename: %v", err)
	}
	// Verify natural sort mapped "第4章.mp4" -> "剑来-第1集.mp4", "4-1.mp4" -> "剑来-第2集.mp4", "4-2.mp4" -> "剑来-第3集.mp4", "4-10.mp4" -> "剑来-第4集.mp4"!
	if plan.Items[0].SourceName != "第4章.mp4" || plan.Items[0].TargetName != "剑来-第1集.mp4" ||
		plan.Items[2].SourceName != "4-2.mp4" || plan.Items[3].SourceName != "4-10.mp4" {
		t.Fatalf("unexpected sequence rename sort mapping: %+v", plan.Items)
	}
	if !isRegularFile(filepath.Join(renameFolder, "剑来-第1集.mp4")) {
		t.Fatal("renamed file missing on disk")
	}

	// One-click Rollback -> MUST restore all 4 exact original filenames!
	rbTx, err := svc.RollbackSequenceRename("u_studio", tx.ID)
	if err != nil || rbTx.Status != "rolled_back" {
		t.Fatalf("RollbackSequenceRename: err=%v tx=%+v", err, rbTx)
	}
	for _, nm := range origNames {
		if !isRegularFile(filepath.Join(renameFolder, nm)) {
			t.Fatalf("rollback failed to restore original file %s", nm)
		}
	}
}

// ============================================================================
// Adversarial Security & Billing Regression Tests (Findings #1 ~ #5)
// ============================================================================

// Critical #1: Verify ApplyJianyingBatch relocateMaterialPath blocks ".." relative traversal
// after stripping oldPrefix, never probes cross-tenant/server files, and never writes host paths.
func TestAdversarialFix1_RelocateMaterialTraversalAndHostPathLeak(t *testing.T) {
	dataDir := t.TempDir()
	// Create sensitive server file & Alice's private media file
	serverSecret := filepath.Join(dataDir, "payment_gateway_v6.json")
	_ = os.WriteFile(serverSecret, []byte(`{"secret":"sensitive"}`), 0o600)

	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	aliceRoot, _ := svc.sandbox.UserRoot("user_alice")
	_ = os.MkdirAll(filepath.Join(aliceRoot, "media"), 0o755)
	_ = os.WriteFile(filepath.Join(aliceRoot, "media", "alice_private.mp4"), []byte("alice"), 0o644)

	bobRoot, _ := svc.sandbox.UserRoot("user_bob")
	_ = os.MkdirAll(filepath.Join(bobRoot, "media"), 0o755)
	_ = os.WriteFile(filepath.Join(bobRoot, "media", "bob_legit.mp4"), []byte("bob_legit"), 0o644)

	draftDir := filepath.Join(bobRoot, "drafts", "evil_reloc")
	_ = os.MkdirAll(draftDir, 0o755)
	evilDraft := `{
  "id": "evil_1",
  "name": "evil_reloc",
  "version": 360000,
  "canvas_config": {"width": 1080, "height": 1920, "ratio": "9:16"},
  "materials": {
    "videos": [
      {"id": "v_cross_tenant", "material_name": "steal_alice", "path": "OLD_ROOT\\..\\..\\user_alice\\media\\alice_private.mp4", "type": "video"},
      {"id": "v_server_cfg", "material_name": "steal_cfg", "path": "OLD_ROOT\\..\\..\\..\\payment_gateway_v6.json", "type": "video"},
      {"id": "v_bob_ok", "material_name": "bob_legit.mp4", "path": "OLD_ROOT\\bob_legit.mp4", "type": "video"}
    ],
    "audios": [],
    "texts": []
  },
  "tracks": [
    {"id": "t1", "type": "video", "segments": [
      {"id": "s1", "material_id": "v_cross_tenant", "target_timerange": {"start": 0, "duration": 1000000}},
      {"id": "s2", "material_id": "v_server_cfg", "target_timerange": {"start": 1000000, "duration": 1000000}},
      {"id": "s3", "material_id": "v_bob_ok", "target_timerange": {"start": 2000000, "duration": 1000000}}
    ]}
  ]
}`
	_ = os.WriteFile(filepath.Join(draftDir, "draft_content.json"), []byte(evilDraft), 0o644)

	res, err := svc.ApplyJianyingBatch("user_bob", JianyingBatchApplyRequest{
		DraftsRoot:        "drafts",
		RelocateOldPrefix: "OLD_ROOT",
		RelocateNewDir:    "media",
		AllowWhileRunning: true,
	})
	if err != nil {
		t.Fatalf("ApplyJianyingBatch: %v", err)
	}
	if res.RelocatedCount != 1 {
		t.Fatalf("CRITICAL #1 REGRESSION: expected ONLY 1 legit relocation, got %d", res.RelocatedCount)
	}

	rawAfter, _ := os.ReadFile(filepath.Join(draftDir, "draft_content.json"))
	var afterDoc timeline.JianyingDraftContent
	_ = json.Unmarshal(rawAfter, &afterDoc)

	for _, vm := range afterDoc.Materials.Videos {
		switch vm.ID {
		case "v_cross_tenant":
			if strings.Contains(vm.Path, "alice_private") && !strings.HasPrefix(vm.Path, "OLD_ROOT") {
				t.Fatalf("CRITICAL #1 REGRESSION: cross-tenant path relocated to %q", vm.Path)
			}
		case "v_server_cfg":
			if !strings.HasPrefix(vm.Path, "OLD_ROOT") {
				t.Fatalf("CRITICAL #1 REGRESSION: server config path relocated to %q", vm.Path)
			}
		case "v_bob_ok":
			if vm.Path != "media/bob_legit.mp4" {
				t.Fatalf("expected sanitized sandbox-relative path 'media/bob_legit.mp4' without host root prefix, got %q", vm.Path)
			}
		}
	}
}

// Critical #2: Verify inspectSingleDraft & ScanDraftLibraryOverview do NOT act as an arbitrary
// host/cross-tenant file-existence oracle when draft_content.json contains external paths.
func TestAdversarialFix2_DraftScanAndLibraryNoExistenceOracle(t *testing.T) {
	dataDir := t.TempDir()
	existingHostFile := filepath.Join(dataDir, "existing_host_secret.ini")
	missingHostFile := filepath.Join(dataDir, "nonexistent_host_secret.ini")
	_ = os.WriteFile(existingHostFile, []byte("secret=1"), 0o600)

	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	aliceRoot, _ := svc.sandbox.UserRoot("user_alice")
	aliceExisting := filepath.Join(aliceRoot, "media", "alice_real.mp4")
	_ = os.MkdirAll(filepath.Dir(aliceExisting), 0o755)
	_ = os.WriteFile(aliceExisting, []byte("alice"), 0o644)

	bobRoot, _ := svc.sandbox.UserRoot("user_bob")
	_ = os.MkdirAll(filepath.Join(bobRoot, "media"), 0o755)
	_ = os.WriteFile(filepath.Join(bobRoot, "media", "bob_own.mp4"), []byte("bob"), 0o644)

	// Build two drafts: one pointing to EXISTING host/Alice files, one pointing to NON-EXISTENT host files.
	// Both MUST produce identical MissingInUseCount and LibraryStatus ("缺在用素材" / "待补素材")!
	writeProbeDraft := func(name, activeExtPath, unusedExtPath string) {
		d := filepath.Join(bobRoot, "drafts", name)
		_ = os.MkdirAll(d, 0o755)
		doc := timeline.JianyingDraftContent{
			ID:           name,
			Name:         name,
			Version:      360000,
			CanvasConfig: timeline.JianyingCanvasConfig{Width: 1080, Height: 1920, Ratio: "9:16"},
			Materials: timeline.JianyingMaterials{
				Videos: []timeline.JianyingVideoMaterial{
					{ID: "v_bob", MaterialName: "bob", Path: "media/bob_own.mp4", Type: "video"},
					{ID: "v_probe_active", MaterialName: "probe1", Path: activeExtPath, Type: "video"},
					{ID: "v_probe_unused", MaterialName: "probe2", Path: unusedExtPath, Type: "video"},
				},
			},
			Tracks: []timeline.JianyingTrack{
				{
					ID:   "t1",
					Type: "video",
					Segments: []timeline.JianyingSegment{
						{ID: "s1", MaterialID: "v_bob", TargetTimerange: timeline.JianyingTimeRange{Start: 0, Duration: 1000000}},
						{ID: "s2", MaterialID: "v_probe_active", TargetTimerange: timeline.JianyingTimeRange{Start: 1000000, Duration: 1000000}},
					},
				},
			},
		}
		b, _ := json.Marshal(&doc)
		_ = os.WriteFile(filepath.Join(d, "draft_content.json"), b, 0o644)
	}

	writeProbeDraft("probe_existing_host", existingHostFile, aliceExisting)
	writeProbeDraft("probe_missing_host", missingHostFile, `\\127.0.0.1\c$\Windows\win.ini`)

	items, err := svc.ScanJianyingDrafts("user_bob", "drafts")
	if err != nil || len(items) != 2 {
		t.Fatalf("ScanJianyingDrafts: err=%v items=%+v", err, items)
	}
	// Both existingHostFile AND missingHostFile MUST be reported as missing (MissingInUseCount == 1), while bob_own.mp4 is NOT missing!
	for _, it := range items {
		if it.MissingInUseCount != 1 {
			t.Fatalf("CRITICAL #2 ORACLE LEAK on %s: expected MissingInUseCount=1 (bob_own found, external rejected), got %d (%v)",
				it.DraftName, it.MissingInUseCount, it.MissingPaths)
		}
	}

	// Also test unused material status ("待补素材"): existing external file in unused slot MUST still be treated as missing!
	dUnused := filepath.Join(bobRoot, "drafts", "probe_unused_oracle")
	_ = os.MkdirAll(dUnused, 0o755)
	unusedDoc := timeline.JianyingDraftContent{
		ID:           "u1",
		Name:         "probe_unused_oracle",
		Version:      360000,
		CanvasConfig: timeline.JianyingCanvasConfig{Width: 1080, Height: 1920, Ratio: "9:16"},
		Materials: timeline.JianyingMaterials{
			Videos: []timeline.JianyingVideoMaterial{
				{ID: "v_bob", MaterialName: "bob", Path: "media/bob_own.mp4", Type: "video"},
				{ID: "v_ext_unused", MaterialName: "ext", Path: existingHostFile, Type: "video"},
			},
		},
		Tracks: []timeline.JianyingTrack{
			{ID: "t1", Type: "video", Segments: []timeline.JianyingSegment{{ID: "s1", MaterialID: "v_bob", TargetTimerange: timeline.JianyingTimeRange{Start: 0, Duration: 1000000}}}},
		},
	}
	ub, _ := json.Marshal(&unusedDoc)
	_ = os.WriteFile(filepath.Join(dUnused, "draft_content.json"), ub, 0o644)

	ov, err := svc.ScanDraftLibraryOverview("user_bob", "drafts/probe_unused_oracle")
	if err != nil || len(ov.LocalDrafts) != 1 || ov.LocalDrafts[0].LibraryStatus != "待补素材" {
		t.Fatalf("CRITICAL #2 ORACLE LEAK on unused material: expected '待补素材' even when host file exists, got %+v (err=%v)", ov, err)
	}
}

// High #3: Verify "." or "" cannot treat userRoot as a single draft or escape .huahua-batch-backups / .huahua-草稿回收 / stage dirs into <dataDir>/workspaces!
func TestAdversarialFix3_RootDirDotCannotEscapeBackupsRecycleOrExport(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	bobRoot, _ := svc.sandbox.UserRoot("user_bob")
	sharedWorkspacesDir := filepath.Dir(bobRoot)

	// Attacker places draft_content.json directly inside userRoot (".")!
	rootDraftJSON := `{"id":"root_d","name":"root_d","version":360000,"canvas_config":{"width":1080,"height":1920,"ratio":"9:16"},"materials":{"videos":[],"audios":[],"texts":[]},"tracks":[{"id":"t1","type":"video","segments":[]}]}`
	_ = os.WriteFile(filepath.Join(bobRoot, "draft_content.json"), []byte(rootDraftJSON), 0o644)

	// 1. RecycleDraftSafely(".") and ("") MUST fail, leaving bobRoot intact!
	if _, err := svc.RecycleDraftSafely("user_bob", ".", "escape attempt"); err == nil {
		t.Fatal("HIGH #3 REGRESSION: RecycleDraftSafely('.') succeeded and moved userRoot!")
	}
	if _, err := svc.RecycleDraftSafely("user_bob", "", "escape attempt"); err == nil {
		t.Fatal("HIGH #3 REGRESSION: RecycleDraftSafely('') succeeded!")
	}
	if _, stErr := os.Stat(bobRoot); stErr != nil {
		t.Fatalf("bobRoot disappeared: %v", stErr)
	}

	// 2. ArchiveDraftToLibrary(".") and InspectDraftSplit(".") MUST fail!
	if _, err := svc.ArchiveDraftToLibrary("user_bob", ArchiveDraftRequest{DraftDir: "."}); err == nil {
		t.Fatal("HIGH #3 REGRESSION: ArchiveDraftToLibrary('.') succeeded!")
	}
	if _, err := svc.InspectDraftSplit("user_bob", DraftSplitInspectRequest{DraftDir: "."}); err == nil {
		t.Fatal("HIGH #3 REGRESSION: InspectDraftSplit('.') succeeded!")
	}

	// 3. Create a top-level child draft `bobRoot/top_draft` and run ApplyJianyingBatch(CreateBackup: true) + RecycleDraftSafely:
	// Backups & recycle bin MUST stay inside `bobRoot`, NEVER in `sharedWorkspacesDir`!
	topDraft := filepath.Join(bobRoot, "top_draft")
	_ = os.MkdirAll(topDraft, 0o755)
	_ = os.WriteFile(filepath.Join(topDraft, "draft_content.json"), []byte(rootDraftJSON), 0o644)

	if _, err := svc.ApplyJianyingBatch("user_bob", JianyingBatchApplyRequest{
		DraftsRoot:        ".",
		CreateBackup:      true,
		AllowWhileRunning: true,
	}); err != nil {
		t.Fatalf("ApplyJianyingBatch on valid child draft under '.': %v", err)
	}
	if _, err := svc.RecycleDraftSafely("user_bob", "top_draft", "cleanup"); err != nil {
		t.Fatalf("RecycleDraftSafely('top_draft'): %v", err)
	}

	// Verify shared `<dataDir>/workspaces` contains ONLY `user_bob` (zero escaped .huahua-* folders)!
	wsEntries, _ := os.ReadDir(sharedWorkspacesDir)
	for _, e := range wsEntries {
		if e.Name() != "user_bob" {
			t.Fatalf("HIGH #3 REGRESSION: directory %q escaped into shared workspaces parent %s!", e.Name(), sharedWorkspacesDir)
		}
	}
}

// High #4: Verify ALL secondary / disabled-lane / unused optional path fields across tools
// are unconditionally validated by SandboxResolver upfront!
func TestAdversarialFix4_AllSecondaryOptionalPathsValidatedUpfront(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc, _ := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		CheckJianyingAlive: func() bool { return false },
	})
	_, _ = svc.SeedDemoWorkspace(ctx, "user_bob")

	// 1. ProductionWorkflow: ManualFirstEp & disabled lanes (MakeCovers=false, Trailer=false, Promote=false)
	wfBadCases := []ProductionWorkflowRequest{
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "wf/s", ManualFirstEp: `C:\Windows\win.ini`},
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "wf/s", MakeCovers: false, ExistingCoversDir: `../user_alice/covers`},
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "wf/s", MakeCovers: false, CoversOutputDir: `/etc/passwd`},
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "wf/s", Trailer: false, TrailerOutputDir: `\\127.0.0.1\share\t`},
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "wf/s", Promote: false, PromoteOutputDir: `../escape`},
		{Title: "剧A", MakeSplit: true, SplitOutputDir: "."},
	}
	for i, tc := range wfBadCases {
		if _, err := svc.RunProductionWorkflow(ctx, "user_bob", tc); err == nil {
			t.Fatalf("HIGH #4 REGRESSION: ProductionWorkflow case #%d allowed unvalidated secondary path!", i)
		}
	}

	// 2. DramaRoughCut: ScriptPath when ScriptText!="", ChineseScriptPath when mode=="domestic", ExportDraftDir when InspectOnly==true
	rcBadCases := []RoughCutRequest{
		{Mode: "domestic", Title: "粗剪", ScriptText: "萧寒：拔剑！", ScriptPath: `C:\Windows\win.ini`, InspectOnly: true},
		{Mode: "domestic", Title: "粗剪", ScriptText: "萧寒：拔剑！", ChineseScriptPath: `../user_alice/zh.txt`, InspectOnly: true},
		{Mode: "domestic", Title: "粗剪", ScriptText: "萧寒：拔剑！", ExportDraftDir: `/etc/shadow`, InspectOnly: true},
	}
	for i, tc := range rcBadCases {
		if _, err := svc.RunDramaRoughCut(ctx, "user_bob", tc); err == nil {
			t.Fatalf("HIGH #4 REGRESSION: DramaRoughCut case #%d allowed unvalidated secondary path!", i)
		}
	}

	// 3. SmartMix: MusicPath when MixMode=="highlight" (not beat_sync)
	if _, err := svc.PlanSmartMix(ctx, "user_bob", SmartMixRequest{
		MediaDir:  "media",
		MixMode:   "highlight",
		MusicPath: `C:\Windows\Media\chimes.wav`,
	}); err == nil {
		t.Fatal("HIGH #4 REGRESSION: PlanSmartMix allowed host MusicPath when MixMode != beat_sync!")
	}

	// 4. SequenceRename: OutputFolder when RenameInPlace==true
	if _, err := svc.PreviewSequenceRename("user_bob", SequenceRenameRequest{
		SourceFolders: []string{"media"},
		RenameInPlace: true,
		OutputFolder:  `../user_alice/out`,
		NamingMode:    "drama_episode",
		DramaName:     "测试",
	}); err == nil {
		t.Fatal("HIGH #4 REGRESSION: PreviewSequenceRename allowed traversal OutputFolder when RenameInPlace == true!")
	}
}

// High #5: Verify RunDramaRoughCut NEVER swallows user credits when downstream draft export fails
// (e.g. .lock conflict 409 or JianyingPro busy 409), and settles ONLY after full export success!
func TestAdversarialFix5_RoughCutExportFailureRefunds100PercentCredits(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	mem, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	mem.EnsureUserAccount("user_bob", "Bob")

	jianyingRunning := false
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		Membership:         mem,
		CheckJianyingAlive: func() bool { return jianyingRunning },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	bobRoot, _ := svc.sandbox.UserRoot("user_bob")

	initialState, _, _, _ := mem.GetState("user_bob")
	startMicros := initialState.TotalAvailableMicros()

	// Create a locked target draft directory `drafts/锁死测试剧`
	lockedDraftDir := filepath.Join(bobRoot, "drafts", "锁死测试剧")
	_ = os.MkdirAll(lockedDraftDir, 0o755)
	_ = os.WriteFile(filepath.Join(lockedDraftDir, "draft.lock"), []byte("busy"), 0o644)

	// 1. Export fails with ErrDraftLocked -> 0 credits may be deducted!
	_, err = svc.RunDramaRoughCut(ctx, "user_bob", RoughCutRequest{
		Mode:           "domestic",
		Title:          "锁死测试剧",
		ScriptText:     "萧寒：谁敢动我的积分！",
		ExportDraftDir: "drafts",
	})
	if !errors.Is(err, timeline.ErrDraftLocked) {
		t.Fatalf("expected ErrDraftLocked, got: %v", err)
	}
	afterLockState, _, _, _ := mem.GetState("user_bob")
	if afterLockState.TotalAvailableMicros() != startMicros || afterLockState.ReservedMicros != 0 {
		t.Fatalf("HIGH #5 REGRESSION: credits swallowed on locked draft export! before=%d after=%d reserved=%d",
			startMicros, afterLockState.TotalAvailableMicros(), afterLockState.ReservedMicros)
	}

	// 2. Remove lock file, but simulate JianyingPro running -> fails with ErrJianyingProcessBusy, 0 credits deducted!
	_ = os.Remove(filepath.Join(lockedDraftDir, "draft.lock"))
	jianyingRunning = true
	_, err = svc.RunDramaRoughCut(ctx, "user_bob", RoughCutRequest{
		Mode:           "domestic",
		Title:          "锁死测试剧",
		ScriptText:     "萧寒：谁敢动我的积分！",
		ExportDraftDir: "drafts",
	})
	if !errors.Is(err, timeline.ErrJianyingProcessBusy) {
		t.Fatalf("expected ErrJianyingProcessBusy, got: %v", err)
	}
	afterBusyState, _, _, _ := mem.GetState("user_bob")
	if afterBusyState.TotalAvailableMicros() != startMicros || afterBusyState.ReservedMicros != 0 {
		t.Fatalf("HIGH #5 REGRESSION: credits swallowed on Jianying busy export! before=%d after=%d reserved=%d",
			startMicros, afterBusyState.TotalAvailableMicros(), afterBusyState.ReservedMicros)
	}

	// 3. JianyingPro closed -> export succeeds AND settles exact 15 points!
	jianyingRunning = false
	okRes, err := svc.RunDramaRoughCut(ctx, "user_bob", RoughCutRequest{
		Mode:           "domestic",
		Title:          "锁死测试剧",
		ScriptText:     "萧寒：谁敢动我的积分！",
		ExportDraftDir: "drafts",
	})
	if err != nil || okRes.BillingStatus != "settled" || okRes.DraftExport == nil {
		t.Fatalf("expected full success after clearing lock & process, got err=%v res=%+v", err, okRes)
	}
	finalState, _, _, _ := mem.GetState("user_bob")
	expectedAfter := startMicros - 15*membership.MicrocreditScale
	if finalState.TotalAvailableMicros() != expectedAfter {
		t.Fatalf("expected %d micros after successful roughcut, got %d", expectedAfter, finalState.TotalAvailableMicros())
	}
}

func TestNoFFmpegCleanMachineSeedMP4AndAllFourVideoTools(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	mem, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	mem.EnsureUserAccount("clean_pc_user", "纯净电脑剪辑师")

	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "local",
		Membership:         mem,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	// Force pure-Go clean PC mode without external FFmpeg / FFprobe
	svc.toolchain = FFmpegToolchain{Available: false}

	seedRes, err := svc.SeedDemoWorkspace(ctx, "clean_pc_user")
	if err != nil {
		t.Fatalf("SeedDemoWorkspace without FFmpeg failed: %v", err)
	}
	if seedRes["ffmpegReady"] != false {
		t.Fatalf("expected ffmpegReady=false, got %v", seedRes["ffmpegReady"])
	}

	userRoot, err := svc.Sandbox().UserRoot("clean_pc_user")
	if err != nil {
		t.Fatalf("UserRoot: %v", err)
	}
	mediaDir := filepath.Join(userRoot, "media")

	expectedMP4s := []struct {
		name  string
		durUs int64
		w, h  int
	}{
		{"第4章.mp4", 3_000_000, 1080, 1920},
		{"4-1.mp4", 2_500_000, 1080, 1920},
		{"4-2.mp4", 2_000_000, 1080, 1920},
		{"4-10.mp4", 2_500_000, 1080, 1920},
		{"ep02_letterbox_test.mp4", 2_400_000, 1920, 1080},
	}

	seenHashes := make(map[string]bool)
	for _, spec := range expectedMP4s {
		fullPath := filepath.Join(mediaDir, spec.name)
		durUs, w, h, mErr := parseMP4HeaderMeta(fullPath)
		if mErr != nil {
			t.Fatalf("parseMP4HeaderMeta(%s) failed: %v", spec.name, mErr)
		}
		if durUs != spec.durUs || w != spec.w || h != spec.h {
			t.Fatalf("MP4 header mismatch for %s: got durUs=%d %dx%d, want durUs=%d %dx%d",
				spec.name, durUs, w, h, spec.durUs, spec.w, spec.h)
		}
		pm, pErr := ProbeMediaFile(ctx, FFmpegToolchain{Available: false}, fullPath)
		if pErr != nil {
			t.Fatalf("ProbeMediaFile(%s) without ffprobe failed: %v", spec.name, pErr)
		}
		if seenHashes[pm.SHA256] {
			t.Fatalf("duplicate SHA256 fingerprint across distinct sample MP4 %s!", spec.name)
		}
		seenHashes[pm.SHA256] = true
	}

	// 1. smart-mix must consume all 5 pure-Go MP4 samples cleanly
	mixResp, err := svc.PlanSmartMix(ctx, "clean_pc_user", SmartMixRequest{
		MediaDir:          "media",
		MusicPath:         "media/bgm_epic.wav",
		MixMode:           "beat_sync",
		DurationMode:      "fixed",
		TargetSec:         8.0,
		Ratio:             "9:16",
		VariantCount:      3,
		CreateEditProject: true,
		ExportDraftDir:    "drafts",
	})
	if err != nil {
		t.Fatalf("PlanSmartMix without FFmpeg failed: %v", err)
	}
	if mixResp.UniqueMediaCount != 5 || mixResp.DeduplicatedCount != 0 || len(mixResp.Variants) == 0 || mixResp.DraftExport == nil {
		t.Fatalf("unexpected SmartMix response without FFmpeg: %+v", mixResp)
	}

	// 2. first-frame must auto-pair and fall back cleanly even if client passes mode="ffmpeg"
	pairs, err := svc.PreviewFirstFramePairs("clean_pc_user", "media", "covers")
	if err != nil || len(pairs) == 0 {
		t.Fatalf("PreviewFirstFramePairs failed: err=%v pairs=%v", err, pairs)
	}
	ffRes, err := svc.ExecuteFirstFrameBatch(ctx, "clean_pc_user", FirstFrameExecuteRequest{
		VideoDir:  "media",
		CoverDir:  "covers",
		OutputDir: "first_frame_out",
		Mode:      "ffmpeg",
		Ratio:     "9:16",
	})
	if err != nil {
		t.Fatalf("ExecuteFirstFrameBatch without FFmpeg failed: %v", err)
	}
	if ffRes.Mode != "jianying_draft" || ffRes.CompletedCount < 1 {
		t.Fatalf("expected jianying_draft fallback with CompletedCount>=1, got %+v", ffRes)
	}

	// 3. video-border-detector must inspect headers of all 5 MP4s without failing
	borderScan, err := svc.ScanVideoBorders(ctx, "clean_pc_user", VideoBorderScanRequest{
		TargetPath: "media",
	})
	if err != nil || len(borderScan) != 5 {
		t.Fatalf("ScanVideoBorders without FFmpeg failed: err=%v len=%d", err, len(borderScan))
	}
	for _, item := range borderScan {
		if item.Status != "通过" || item.Width <= 0 || item.Height <= 0 || item.DurationSeconds <= 0 {
			t.Fatalf("expected border scan '通过' with valid metadata, got %+v", item)
		}
	}

	// 4. video-sequence-rename must preview, execute in-place, and roll back all 5 MP4s
	renTx, renPlan, err := svc.ExecuteSequenceRename("clean_pc_user", SequenceRenameRequest{
		SourceFolders: []string{"media"},
		RenameInPlace: true,
		NamingMode:    "drama_episode",
		DramaName:     "无FFmpeg样片集",
		StartNumber:   1,
		Padding:       2,
	})
	if err != nil || renTx == nil || renTx.ItemCount != 5 || len(renPlan.Items) != 5 {
		t.Fatalf("ExecuteSequenceRename without FFmpeg failed: err=%v tx=%+v", err, renTx)
	}
	if _, rbErr := svc.RollbackSequenceRename("clean_pc_user", renTx.ID); rbErr != nil {
		t.Fatalf("RollbackSequenceRename failed: %v", rbErr)
	}
}
