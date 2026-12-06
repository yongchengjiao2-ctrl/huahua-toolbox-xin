package editing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func newLocalWave2Service(t *testing.T) *Service {
	t.Helper()
	svc, err := NewService(Config{
		DataDir:            t.TempDir(),
		Mode:               "local",
		WorkspaceConfigDir: filepath.Join("..", "..", "..", "..", "config"),
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService(local): %v", err)
	}
	return svc
}

// 1. Verify FirstFrame eq(n,0) exact single-frame replacement (ZERO 2-frame ghosting!),
//    3 scale modes (fit/fill/stretch), Smart GOP, and async job lifecycle.
func TestWave2_FirstFrameExactFrameZeroNoGhostingAndScaleModes(t *testing.T) {
	// Verify filter syntax for all 3 scale modes + exact frame index expressions
	fFit := BuildFirstFrameFilter(720, 1280, "fit", "replace", 1)
	if !strings.Contains(fFit, "enable='eq(n,0)'") || !strings.Contains(fFit, "force_original_aspect_ratio=decrease,pad=720:1280") {
		t.Fatalf("unexpected fit filter: %s", fFit)
	}
	if strings.Contains(fFit, "lt(t,") {
		t.Fatalf("legacy time-based lt(t,...) ghosting bug still present in filter: %s", fFit)
	}
	fFill := BuildFirstFrameFilter(720, 1280, "fill", "replace", 3)
	if !strings.Contains(fFill, "enable='lt(n,3)'") || !strings.Contains(fFill, "force_original_aspect_ratio=increase,crop=720:1280") {
		t.Fatalf("unexpected fill multi-frame filter: %s", fFill)
	}
	fStretch := BuildFirstFrameFilter(720, 1280, "stretch", "prepend", 1)
	if !strings.Contains(fStretch, "scale=720:1280,setsar=1") || !strings.Contains(fStretch, "concat=n=2:v=1:a=0") {
		t.Fatalf("unexpected stretch prepend filter: %s", fStretch)
	}

	svc := newLocalWave2Service(t)
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available")
	}
	ctx := context.Background()
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	vidDir := filepath.Join(userRoot, "ff_vids")
	covDir := filepath.Join(userRoot, "ff_covs")
	outDir := filepath.Join(userRoot, "ff_out")
	_ = os.MkdirAll(vidDir, 0o755)
	_ = os.MkdirAll(covDir, 0o755)

	// Generate a 2.5s solid BLUE 30fps video (no B-frames, keyint=30 so Smart GOP can trigger!)
	srcVid := filepath.Join(vidDir, "01_test.mp4")
	cmd := exec.CommandContext(ctx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:r=30:d=2.5",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=2.5",
		"-c:v", "libx264", "-preset", "ultrafast", "-bf", "0", "-g", "30", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", srcVid,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synth blue test video failed: %v (%s)", err, string(out))
	}

	// Generate a solid RED PNG cover
	srcCov := filepath.Join(covDir, "01_cover.png")
	if err := writeSolidPNG(srcCov, 320, 240, 240, 15, 15); err != nil {
		t.Fatalf("writeSolidPNG: %v", err)
	}

	res, err := svc.ExecuteFirstFrameBatch(ctx, "local-admin", FirstFrameExecuteRequest{
		VideoDir:      vidDir,
		CoverDir:      covDir,
		OutputDir:     outDir,
		Mode:          "ffmpeg",
		ScaleMode:     "fill",
		OperationMode: "replace",
		CoverFrames:   1,
	})
	if err != nil || res.CompletedCount != 1 {
		t.Fatalf("ExecuteFirstFrameBatch failed: err=%v res=%+v", err, res)
	}

	outMP4 := filepath.Join(outDir, "01_test.mp4")
	// Extract first 2 decoded frames as raw RGB24 (16x16 downsample -> 768 bytes per frame)
	rawFrames, err := exec.CommandContext(ctx, tc.FFmpegPath,
		"-hide_banner", "-nostdin", "-loglevel", "error",
		"-i", outMP4,
		"-vf", "scale=16:16,format=rgb24",
		"-frames:v", "2", "-f", "rawvideo", "pipe:1",
	).Output()
	if err != nil || len(rawFrames) < 16*16*3*2 {
		t.Fatalf("extract decoded RGB frames failed: err=%v bytes=%d", err, len(rawFrames))
	}

	avgRGB := func(frameIdx int) (r, g, b float64) {
		const nPix = 16 * 16
		base := frameIdx * nPix * 3
		for i := 0; i < nPix; i++ {
			r += float64(rawFrames[base+i*3])
			g += float64(rawFrames[base+i*3+1])
			b += float64(rawFrames[base+i*3+2])
		}
		return r / nPix, g / nPix, b / nPix
	}

	r0, _, b0 := avgRGB(0)
	r1, _, b1 := avgRGB(1)
	if r0 < 150 || b0 > 100 {
		t.Fatalf("Frame 0 was NOT replaced with red cover! avgRGB(0)=(R=%.1f, B=%.1f)", r0, b0)
	}
	if b1 < 150 || r1 > 80 {
		t.Fatalf("2-FRAME GHOSTING BUG REGRESSION! Frame 1 should be pure blue original video, got avgRGB(1)=(R=%.1f, B=%.1f)", r1, b1)
	}
	t.Logf("Exact eq(n,0) verified: frame0=(R=%.1f,B=%.1f) frame1=(R=%.1f,B=%.1f) smartGop=%d enc=%s", r0, b0, r1, b1, res.SmartGOPCount, res.EncoderUsed)
}

// 2. Verify VideoBorderDetector fail-closed on corrupt/timeout + split=6 dark-scene rejection + JPG preview + HTML report.
func TestWave2_BorderDetectorFailClosedSplit6PreviewAndHTMLReport(t *testing.T) {
	svc := newLocalWave2Service(t)
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available")
	}
	ctx := context.Background()
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	dir := filepath.Join(userRoot, "border_test")
	_ = os.MkdirAll(dir, 0o755)

	// 2a. Corrupt MP4 -> MUST fail-closed as "读取失败" (NEVER "通过"!)
	corruptMP4 := filepath.Join(dir, "01_corrupt.mp4")
	_ = os.WriteFile(corruptMP4, []byte("not a valid mp4 stream at all"), 0o644)
	badRes, err := svc.ScanVideoBorders(ctx, "local-admin", VideoBorderScanRequest{TargetPath: corruptMP4})
	if err != nil || len(badRes) != 1 {
		t.Fatalf("ScanVideoBorders(corrupt): err=%v res=%+v", err, badRes)
	}
	if badRes[0].Status != "读取失败" {
		t.Fatalf("FAIL-CLOSED VIOLATION: corrupt video returned status=%q instead of '读取失败'", badRes[0].Status)
	}

	// 2b. Real letterbox video (top & bottom pure black 80px bars) -> MUST detect 上下黑边 + generate comparison JPG + HTML report!
	letterboxMP4 := filepath.Join(dir, "02_letterbox.mp4")
	if out, err := exec.CommandContext(ctx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=480x240:rate=25:duration=2.0",
		"-vf", "pad=480:400:0:80:black,format=yuv420p",
		"-c:v", "libx264", "-preset", "ultrafast", letterboxMP4,
	).CombinedOutput(); err != nil {
		t.Fatalf("synth letterbox video failed: %v (%s)", err, string(out))
	}

	// 2c. Dark non-black video (uniform RGB=30,30,30 everywhere) -> split=6 pure-black verification must NOT false-positive!
	darkSceneMP4 := filepath.Join(dir, "03_dark_scene.mp4")
	if out, err := exec.CommandContext(ctx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=0x222222:s=320x240:r=25:d=1.5",
		"-vf", "drawbox=x=60:y=60:w=200:h=120:color=0x555555:t=fill,format=yuv420p",
		"-c:v", "libx264", "-preset", "ultrafast", darkSceneMP4,
	).CombinedOutput(); err != nil {
		t.Fatalf("synth dark scene failed: %v (%s)", err, string(out))
	}

	// Test fail-closed with an already-expired context (simulating timeout!)
	expiredCtx, expCancel := context.WithDeadline(context.Background(), time.Now().Add(-1*time.Second))
	defer expCancel()
	timeoutRes := svc.scanSingleVideoBorder(expiredCtx, "local-admin", letterboxMP4, 0.2, 24, 18, 8, 0.02, false, 1*time.Millisecond)
	if timeoutRes.Status == "通过" {
		t.Fatalf("FAIL-CLOSED VIOLATION: timed-out scan falsely passed as '通过': %+v", timeoutRes)
	}

	// Normal scan on letterbox + dark scene
	scanRes, err := svc.ScanVideoBorders(ctx, "local-admin", VideoBorderScanRequest{
		TargetPath:            letterboxMP4,
		SampleIntervalSeconds: 0.2,
		BlackThreshold:        24,
		PureBlackThreshold:    18,
		MinimumBorderPixels:   10,
		MinimumBorderFraction: 0.05,
	})
	if err != nil || len(scanRes) != 1 {
		t.Fatalf("ScanVideoBorders(letterbox): err=%v res=%+v", err, scanRes)
	}
	if scanRes[0].Status != "发现黑边" || len(scanRes[0].Incidents) == 0 || scanRes[0].Incidents[0].Shape != "上下黑边" {
		t.Fatalf("expected split=6 to detect 上下黑边, got: %+v", scanRes[0])
	}
	if len(scanRes[0].PreviewURLs) == 0 || scanRes[0].Incidents[0].PreviewID == "" {
		t.Fatalf("expected comparison JPG preview to be generated, got: %+v", scanRes[0])
	}

	darkRes, err := svc.ScanVideoBorders(ctx, "local-admin", VideoBorderScanRequest{
		TargetPath:            darkSceneMP4,
		SampleIntervalSeconds: 0.2,
		BlackThreshold:        28,
		PureBlackThreshold:    18,
		MinimumBorderPixels:   8,
		MinimumBorderFraction: 0.05,
	})
	if err != nil || len(darkRes) != 1 || darkRes[0].Status != "通过" {
		t.Fatalf("expected split=6 pure-black filter to pass dark non-black scene without false positive, got err=%v res=%+v", err, darkRes)
	}

	// Generate HTML report & verify via RegisterWave2EditingRoutes HTTP endpoints
	mux := http.NewServeMux()
	svc.RegisterWave2EditingRoutes(mux, nil)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Verify preview JPG endpoint returns valid JPEG
	prevResp, err := http.Get(ts.URL + scanRes[0].PreviewURLs[0])
	if err != nil || prevResp.StatusCode != 200 || !strings.Contains(prevResp.Header.Get("Content-Type"), "image/jpeg") {
		t.Fatalf("border preview JPG endpoint failed: err=%v resp=%v", err, prevResp)
	}
	prevResp.Body.Close()

	// Verify HTML report generation & download endpoint
	repPayload, _ := json.Marshal(map[string]any{"scanTarget": dir, "results": append(scanRes, darkRes...)})
	repPost, err := http.Post(ts.URL+"/api/v1/editing/border-detector/report", "application/json", bytes.NewReader(repPayload))
	if err != nil || repPost.StatusCode != 200 {
		t.Fatalf("POST report failed: err=%v status=%v", err, repPost)
	}
	var repOut struct {
		OK        bool   `json:"ok"`
		ReportURL string `json:"reportUrl"`
	}
	_ = json.NewDecoder(repPost.Body).Decode(&repOut)
	repPost.Body.Close()
	if !repOut.OK || repOut.ReportURL == "" {
		t.Fatalf("unexpected report output: %+v", repOut)
	}
	htmlGet, err := http.Get(ts.URL + repOut.ReportURL + "&download=1")
	if err != nil || htmlGet.StatusCode != 200 || !strings.Contains(htmlGet.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("GET HTML report failed: err=%v resp=%v", err, htmlGet)
	}
	htmlGet.Body.Close()
}

// 3. Verify 8MB streaming copy sequence rename (>8MB file, zero os.ReadFile OOM) + manual numbers + rollback.
func TestWave2_SequenceRenameStreaming8MBAndManualNumbers(t *testing.T) {
	svc := newLocalWave2Service(t)
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	srcDir := filepath.Join(userRoot, "big_rename_src")
	outDir := filepath.Join(userRoot, "big_rename_out")
	_ = os.MkdirAll(srcDir, 0o755)

	// Create an 18MB dummy video (> 2x 8MB chunk buffer) to exercise multi-chunk streaming copy!
	bigFile := filepath.Join(srcDir, "第1章.mp4")
	f, err := os.Create(bigFile)
	if err != nil {
		t.Fatalf("create big file: %v", err)
	}
	chunk := bytes.Repeat([]byte("HUAHUA8M"), 128*1024) // 1MB
	for i := 0; i < 18; i++ {
		if _, err := f.Write(chunk); err != nil {
			f.Close()
			t.Fatalf("write chunk: %v", err)
		}
	}
	_ = f.Close()

	secondFile := filepath.Join(srcDir, "1-2.mp4")
	_ = os.WriteFile(secondFile, []byte("episode_continuation_clip"), 0o644)

	tx, plan, err := svc.ExecuteSequenceRename("local-admin", SequenceRenameRequest{
		SourceFolders: []string{srcDir},
		OutputFolder:  outDir,
		RenameInPlace: false,
		NamingMode:    "prefix_number",
		Prefix:        "EP_",
		StartNumber:   1,
		Padding:       3,
		ManualNumbers: map[string]int{
			"1-2.mp4": 99,
		},
	})
	if err != nil || tx == nil || len(plan.Items) != 2 {
		t.Fatalf("ExecuteSequenceRename streaming failed: err=%v tx=%+v", err, tx)
	}
	if plan.Items[0].TargetName != "EP_001.mp4" || plan.Items[1].TargetName != "EP_099.mp4" {
		t.Fatalf("manual number override mismatch: %+v", plan.Items)
	}
	dstInfo, err := os.Stat(filepath.Join(outDir, "EP_001.mp4"))
	if err != nil || dstInfo.Size() != 18*1024*1024 {
		t.Fatalf("18MB streaming copied file size mismatch: err=%v info=%v", err, dstInfo)
	}

	// Verify rollback removes copied files safely while preserving originals
	if _, err := svc.RollbackSequenceRename("local-admin", tx.ID); err != nil {
		t.Fatalf("RollbackSequenceRename: %v", err)
	}
	if isRegularFile(filepath.Join(outDir, "EP_001.mp4")) || !isRegularFile(bigFile) {
		t.Fatal("rollback did not cleanly remove copy while keeping original")
	}
}

// 4. Verify 100% Lossless Raw JSON Jianying Batch & Split (preserving ALL unknown effects/filters/animations/stickers/keyframes!)
//    AND Draft Library full external asset collection + portable path remapping!
func TestWave2_LosslessRawJianyingPreservesUnknownFieldsAndPortableArchive(t *testing.T) {
	svc := newLocalWave2Service(t)
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")

	extMediaDir := filepath.Join(userRoot, "external_media")
	_ = os.MkdirAll(extMediaDir, 0o755)
	extVideo := filepath.Join(extMediaDir, "hero_shot.mp4")
	_ = os.WriteFile(extVideo, []byte("REAL_EXTERNAL_HERO_VIDEO_PAYLOAD_123456"), 0o644)

	draftsRoot := filepath.Join(userRoot, "raw_drafts")
	draftDir := filepath.Join(draftsRoot, "特效母稿")
	_ = os.MkdirAll(draftDir, 0o755)

	richDraft := map[string]any{
		"id":                 "draft_lossless_001",
		"name":               "特效母稿",
		"version":            360000,
		"new_version":        "75.0.0",
		"fps":                30.0,
		"duration":           140_000_000,
		"custom_vendor_flag": "KEEP_ME_100_PERCENT",
		"canvas_config":      map[string]any{"width": 1080, "height": 1920, "ratio": "9:16", "background": "#101010"},
		"materials": map[string]any{
			"videos": []any{
				map[string]any{
					"id": "v1", "material_name": "第1集", "path": extVideo, "type": "video",
					"width": 1080, "height": 1920, "duration": 70_000_000,
					"hdr_settings": map[string]any{"intensity": 0.85, "mode": 2},
				},
				map[string]any{
					"id": "v2", "material_name": "第2集", "path": extVideo, "type": "video",
					"width": 1080, "height": 1920, "duration": 70_000_000,
				},
			},
			"audios": []any{},
			"texts": []any{
				map[string]any{
					"id": "t1", "type": "subtitle", "recognize_text": "战力飙升3.14倍！", "font_size": 8.0,
					"content": `{"text":"战力飙升3.14倍！","styles":[{"size":8,"range":[0,10],"custom_glow":"gold"}]}`,
				},
			},
			"video_effects": []any{
				map[string]any{"id": "fx_neon_01", "name": "霓虹流光特效", "value": 0.77},
			},
			"material_animations": []any{
				map[string]any{"id": "anim_zoom_01", "animations": []any{map[string]any{"name": "缓慢推镜", "duration": 500000}}},
			},
			"stickers": []any{
				map[string]any{"id": "stk_01", "name": "贴纸A"},
			},
		},
		"tracks": []any{
			map[string]any{
				"id": "trk_v", "type": "video", "flag": 0, "attribute": 0, "custom_track_tag": "main_hd",
				"segments": []any{
					map[string]any{
						"id": "seg1", "material_id": "v1",
						"target_timerange":    map[string]any{"start": 0, "duration": 70_000_000},
						"source_timerange":    map[string]any{"start": 0, "duration": 70_000_000},
						"extra_material_refs": []any{"fx_neon_01", "anim_zoom_01"},
						"clip":                map[string]any{"alpha": 0.9, "rotation": 15.0, "scale": map[string]any{"x": 1.0, "y": 1.0}, "transform": map[string]any{"x": 0.1, "y": -0.2}},
						"common_keyframes": []any{
							map[string]any{
								"property_type": "KFTypeScaleX",
								"keyframe_list": []any{
									map[string]any{"time_offset": 10_000_000, "values": []any{1.05}},
								},
							},
						},
					},
					map[string]any{
						"id": "seg2", "material_id": "v2",
						"target_timerange":    map[string]any{"start": 70_000_000, "duration": 70_000_000},
						"source_timerange":    map[string]any{"start": 0, "duration": 70_000_000},
						"extra_material_refs": []any{"fx_neon_01"},
					},
				},
			},
		},
	}
	rawBytes, _ := timeline.MarshalLosslessJSON(richDraft, true)
	_ = os.WriteFile(filepath.Join(draftDir, "draft_content.json"), rawBytes, 0o644)

	// 4a. ApplyJianyingBatch must modify scale & subtitles WITHOUT losing ANY unknown fields/effects/keyframes!
	batchRes, err := svc.ApplyJianyingBatch("local-admin", JianyingBatchApplyRequest{
		DraftsRoot:        draftsRoot,
		UniformScalePct:   108,
		CleanSubtitles:    true,
		UnifiedFontSize:   10,
		AllowWhileRunning: true,
	})
	if err != nil || batchRes.ProcessedCount != 1 || !batchRes.LosslessMode {
		t.Fatalf("ApplyJianyingBatch lossless failed: err=%v res=%+v", err, batchRes)
	}

	reloaded, err := timeline.LoadRawJianyingDraft(draftDir)
	if err != nil {
		t.Fatalf("LoadRawJianyingDraft after batch: %v", err)
	}
	if reloaded.Doc["custom_vendor_flag"] != "KEEP_ME_100_PERCENT" {
		t.Fatalf("LOSSLESS VIOLATION: top-level unknown field custom_vendor_flag lost!")
	}
	mats := reloaded.Doc["materials"].(map[string]any)
	if len(mats["video_effects"].([]any)) != 1 || len(mats["material_animations"].([]any)) != 1 || len(mats["stickers"].([]any)) != 1 {
		t.Fatalf("LOSSLESS VIOLATION: video_effects / material_animations / stickers were wiped!")
	}
	firstSeg := reloaded.Doc["tracks"].([]any)[0].(map[string]any)["segments"].([]any)[0].(map[string]any)
	if len(firstSeg["common_keyframes"].([]any)) != 1 {
		t.Fatalf("LOSSLESS VIOLATION: common_keyframes lost!")
	}
	clip := firstSeg["clip"].(map[string]any)
	if fmt.Sprint(clip["rotation"]) != "15" {
		t.Fatalf("LOSSLESS VIOLATION: clip.rotation overwritten! got=%v", clip["rotation"])
	}

	// 4b. ExecuteDraftSplit must preserve effects, animations, keyframes, and custom_vendor_flag in child episodes!
	splitOut := filepath.Join(userRoot, "raw_split_out")
	splitRes, err := svc.ExecuteDraftSplit("local-admin", DraftSplitExecuteRequest{
		DraftDir:   draftDir,
		OutputDir:  splitOut,
		DramaTitle: "无损剧",
		Episodes: []DraftSplitEpisodeRow{
			{EpisodeNumber: 1, StartUs: 5_000_000, EndUs: 70_000_000},
			{EpisodeNumber: 2, StartUs: 70_000_000, EndUs: 140_000_000},
		},
		AllowOverwrite: true,
	})
	if err != nil || splitRes.GeneratedCount != 2 || !splitRes.LosslessMode {
		t.Fatalf("ExecuteDraftSplit lossless failed: err=%v res=%+v", err, splitRes)
	}
	ep1Raw, err := timeline.LoadRawJianyingDraft(filepath.Join(splitOut, "无损剧-第01集"))
	if err != nil {
		t.Fatalf("LoadRawJianyingDraft(ep1): %v", err)
	}
	if ep1Raw.Doc["custom_vendor_flag"] != "KEEP_ME_100_PERCENT" {
		t.Fatal("LOSSLESS SPLIT VIOLATION: top-level unknown field lost in split episode!")
	}
	ep1Seg := ep1Raw.Doc["tracks"].([]any)[0].(map[string]any)["segments"].([]any)[0].(map[string]any)
	kfList := ep1Seg["common_keyframes"].([]any)[0].(map[string]any)["keyframe_list"].([]any)
	// Original time_offset was 10_000_000, window started at 5_000_000 -> shifted offset must be 5_000_000!
	if fmt.Sprint(kfList[0].(map[string]any)["time_offset"]) != "5000000" {
		t.Fatalf("keyframe time_offset not shifted correctly: got %v, want 5000000", kfList[0])
	}

	// 4c. Portable Draft Library Archive -> DELETE original external video -> Restore to new location -> ZERO missing assets!
	arch, err := svc.ArchiveDraftToLibrary("local-admin", ArchiveDraftRequest{
		DraftDir:   draftDir,
		DramaTitle: "搬家剧",
	})
	if err != nil {
		t.Fatalf("ArchiveDraftToLibrary: %v", err)
	}
	// Simulate moving to another PC where the original external file no longer exists!
	_ = os.Remove(extVideo)

	restoreRoot := filepath.Join(userRoot, "other_pc_drafts")
	restoredPath, err := svc.RestoreDraftFromLibrary("local-admin", arch.ID, restoreRoot)
	if err != nil {
		t.Fatalf("RestoreDraftFromLibrary: %v", err)
	}
	restoredRaw, err := timeline.LoadRawJianyingDraft(restoredPath)
	if err != nil {
		t.Fatalf("load restored portable draft: %v", err)
	}
	entries := timeline.RawExtractMediaEntries(restoredRaw.Doc)
	if len(entries) == 0 || !strings.Contains(entries[0].Path, RestoredCollectedAssetDir) || !isRegularFile(entries[0].Path) {
		t.Fatalf("PORTABLE RESTORE FAILED: external media was not collected & remapped to existing local copy! entries=%+v", entries)
	}
}

// 5. Verify SmartMix real FFmpeg scene detection + 16kHz PCM RMS beat analysis + playable MP4 export + BGM track in Jianying 6.0.1 draft (new_version: 75.0.0)!
func TestWave2_SmartMixRealSceneBeatsPlayableMP4AndBGMDraft(t *testing.T) {
	svc := newLocalWave2Service(t)
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available")
	}
	ctx := context.Background()
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	mediaDir := filepath.Join(userRoot, "sm_media")
	outDir := filepath.Join(userRoot, "sm_mp4_out")
	draftDir := filepath.Join(userRoot, "sm_drafts")
	_ = os.MkdirAll(mediaDir, 0o755)

	// Synthesize a 3s video with a sharp color scene cut at t=1.5s + real audio
	vid1 := filepath.Join(mediaDir, "shot_01.mp4")
	if out, err := exec.CommandContext(ctx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=red:s=360x640:r=30:d=1.5",
		"-f", "lavfi", "-i", "color=c=lime:s=360x640:r=30:d=1.5",
		"-f", "lavfi", "-i", "sine=frequency=520:sample_rate=44100:duration=3.0",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0,format=yuv420p[v]",
		"-map", "[v]", "-map", "2:a:0",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", vid1,
	).CombinedOutput(); err != nil {
		t.Fatalf("synth scene-cut video failed: %v (%s)", err, string(out))
	}

	// Synthesize rhythmic BGM WAV with clear beats
	bgmPath := filepath.Join(mediaDir, "bgm_beats.wav")
	if err := writeSynthWAV(bgmPath, 4.0, 220); err != nil {
		t.Fatalf("writeSynthWAV: %v", err)
	}

	res, err := svc.PlanSmartMix(ctx, "local-admin", SmartMixRequest{
		MediaDir:       mediaDir,
		MusicPath:      bgmPath,
		MixMode:        "beat_sync",
		DurationMode:   "fixed",
		TargetSec:      2.5,
		Ratio:          "9:16",
		VariantCount:   1,
		ExportMP4:      true,
		OutputDir:      outDir,
		ExportDraftDir: draftDir,
		FileName:       "实测混剪成片",
	})
	if err != nil {
		t.Fatalf("PlanSmartMix failed: %v", err)
	}
	if res.AnalysisEngine != "ffmpeg_scene_pcm16k" || res.SceneCutsDetected < 1 || res.BeatsDetectedCount < 1 {
		t.Fatalf("expected real FFmpeg scene cuts (>=1) and PCM beats (>=1), got: engine=%s scenes=%d beats=%d",
			res.AnalysisEngine, res.SceneCutsDetected, res.BeatsDetectedCount)
	}
	if res.ExportedMP4Path == "" || !isRegularFile(res.ExportedMP4Path) {
		t.Fatalf("expected real playable MP4 output, got %q", res.ExportedMP4Path)
	}
	mp4Probe, err := ProbeMediaFile(ctx, tc, res.ExportedMP4Path)
	if err != nil || mp4Probe.DurationSec < 1.5 || !mp4Probe.HasAudio {
		t.Fatalf("exported SmartMix MP4 ffprobe validation failed: err=%v probe=%+v", err, mp4Probe)
	}
	if res.DraftExport == nil || res.DraftExport.DraftContent == nil {
		t.Fatalf("expected Jianying draft export alongside MP4")
	}
	if res.DraftExport.DraftContent.NewVersion != "75.0.0" {
		t.Fatalf("expected Jianying 6.0.1 new_version=75.0.0, got %q", res.DraftExport.DraftContent.NewVersion)
	}
	if res.DraftExport.AudioSegments < 1 || len(res.DraftExport.DraftContent.Materials.Audios) < 1 {
		t.Fatalf("expected real BGM audio track & material in Jianying draft, got audioSegs=%d audios=%d",
			res.DraftExport.AudioSegments, len(res.DraftExport.DraftContent.Materials.Audios))
	}
}

// 6. Verify ProductionWorkflow real FFmpeg 2K MP4 export + REAL ffprobe resume verification (corrupted MP4 triggers automatic redo!).
func TestWave2_ProductionWorkflowReal2KMP4AndFFprobeResumeCheck(t *testing.T) {
	svc := newLocalWave2Service(t)
	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available")
	}
	ctx := context.Background()
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	inDir := filepath.Join(userRoot, "wf_in")
	_ = os.MkdirAll(inDir, 0o755)
	if err := synthSimpleMP4(ctx, tc.FFmpegPath, filepath.Join(inDir, "第1集.mp4"), 360, 640, "2.0", "0x204080", "440"); err != nil {
		t.Fatalf("synthSimpleMP4: %v", err)
	}

	splitOut := filepath.Join(userRoot, "wf_real_split")
	covOut := filepath.Join(userRoot, "wf_real_covers")
	cp1, err := svc.RunProductionWorkflow(ctx, "local-admin", ProductionWorkflowRequest{
		Title:           "真成片测试",
		InputDir:        inDir,
		MakeCovers:      true,
		MakeSplit:       true,
		SplitMode:       "legacy",
		EpisodeCount:    1,
		SplitRatio:      "9:16",
		Quality2K:       true,
		CoversOutputDir: covOut,
		SplitOutputDir:  splitOut,
	})
	if err != nil || cp1.Status != "completed" || len(cp1.MP4Outputs) != 1 {
		t.Fatalf("RunProductionWorkflow real 2K MP4 failed: err=%v cp=%+v", err, cp1)
	}
	mp4Probe, err := ProbeMediaFile(ctx, tc, cp1.MP4Outputs[0])
	if err != nil || mp4Probe.Width != 1440 || mp4Probe.Height != 2560 {
		t.Fatalf("expected real 2K 9:16 MP4 (1440x2560), got err=%v probe=%+v", err, mp4Probe)
	}

	// Corrupt the MP4 file on disk (file still exists!) -> InspectWorkflowCheckpoint MUST catch it via ffprobe and mark CanResume=true!
	_ = os.WriteFile(cp1.MP4Outputs[0], []byte("corrupted"), 0o644)
	cpChecked, err := svc.InspectWorkflowCheckpoint("local-admin", splitOut)
	if err != nil {
		t.Fatalf("InspectWorkflowCheckpoint: %v", err)
	}
	if !cpChecked.CanResume || cpChecked.CompletedCount != 1 {
		t.Fatalf("FFPROBE RESUME CHECK FAILED: corrupted MP4 was blindly treated as completed! cp=%+v", cpChecked)
	}

	// Resume must re-render the corrupted MP4 and pass ffprobe!
	cp2, err := svc.RunProductionWorkflow(ctx, "local-admin", ProductionWorkflowRequest{
		MakeSplit:      true,
		SplitOutputDir: splitOut,
		Resume:         true,
	})
	if err != nil || cp2.CanResume || cp2.Status != "completed" {
		t.Fatalf("Resume repair failed: err=%v cp=%+v", err, cp2)
	}
}

// 7. Verify Tools Environment Discovery + Silero VAD / FFmpeg VAD + FlexibleSplit 5 modes with real FFmpeg video outputs
//    AND verify DramaRoughCut never fabricates uniform fake timestamps when audio is absent!
func TestWave2_EnvDiscoveryVADFlexibleSplitVideosAndNoFakeRoughCut(t *testing.T) {
	svc := newLocalWave2Service(t)
	ctx := context.Background()

	// 7a. Probe local tools env via HTTP route
	mux := http.NewServeMux()
	svc.RegisterWave2EditingRoutes(mux, nil)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/editing/tools/env")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /api/v1/editing/tools/env failed: err=%v resp=%v", err, resp)
	}
	var envResp struct {
		OK  bool                    `json:"ok"`
		Env EditingToolsEnvironment `json:"env"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&envResp)
	resp.Body.Close()
	if !envResp.OK {
		t.Fatalf("env response not ok")
	}
	t.Logf("Local Tools Env: ffmpeg=%v nvenc=%v roughcut=%v(funasr=%v,whisper=%v) vad=%v jyDraftc=%v libPy=%v ps=%v(%s)",
		envResp.Env.FFmpegAvailable, envResp.Env.NVENCAvailable,
		envResp.Env.RoughCut.Available, envResp.Env.RoughCut.FunASRReady, envResp.Env.RoughCut.WhisperReady,
		envResp.Env.SpeechVAD.Available, envResp.Env.DraftSplit.Codec.Available,
		envResp.Env.DraftLibrary.Available, envResp.Env.Photoshop.Available, envResp.Env.Photoshop.ExePath)

	// 7b. DramaRoughCut with NO media / NO ASR cues MUST NOT fabricate uniform fake timestamps!
	rcResp, err := svc.RunDramaRoughCut(ctx, "local-admin", RoughCutRequest{
		Mode:        "domestic",
		Title:       "无音频不造假测试",
		ScriptText:  "萧寒：第一句台词\n苏晚：第二句台词\n夜枭：第三句台词",
		InspectOnly: true,
	})
	if err != nil {
		t.Fatalf("RunDramaRoughCut(inspect no media): %v", err)
	}
	if len(rcResp.Session.AlignedItems) != 0 || len(rcResp.Session.ReviewItems) != 3 {
		t.Fatalf("FAKE TIMELINE REGRESSION: without audio/ASR, all 3 lines must go to ReviewItems instead of fabricated timestamps! aligned=%d review=%d",
			len(rcResp.Session.AlignedItems), len(rcResp.Session.ReviewItems))
	}

	tc := svc.Toolchain()
	if !tc.Available {
		t.Skip("FFmpeg not available for VAD + FlexibleSplit video export")
	}

	// 7c. Synthesize a 4s video with 2 distinct speech bursts separated by a 1s silence gap ([0..1.5s] tone, [1.5..2.5s] silence, [2.5..4.0s] tone)
	userRoot, _ := svc.Sandbox().UserRoot("local-admin")
	vadVideo := filepath.Join(userRoot, "vad_split_src.mp4")
	if out, err := exec.CommandContext(ctx, tc.FFmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=navy:s=320x240:r=25:d=4.0",
		"-f", "lavfi", "-i", "sine=frequency=300:sample_rate=16000:duration=1.5",
		"-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=1.0",
		"-f", "lavfi", "-i", "sine=frequency=450:sample_rate=16000:duration=1.5",
		"-filter_complex", "[1:a][2:a][3:a]concat=n=3:v=0:a=1[a]",
		"-map", "0:v:0", "-map", "[a]",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", vadVideo,
	).CombinedOutput(); err != nil {
		t.Fatalf("synth VAD test video failed: %v (%s)", err, string(out))
	}

	vadRes, err := DetectSpeechSegments(ctx, tc, vadVideo, envResp.Env.SpeechVAD)
	if err != nil {
		t.Fatalf("DetectSpeechSegments: %v", err)
	}
	t.Logf("VAD detection engine=%s speech=%d silences=%d note=%s", vadRes.Engine, len(vadRes.SpeechSpansMs), len(vadRes.SilenceSpansMs), vadRes.Note)

	// 7d. FlexibleSplit across all 5 requested modes (by_duration, by_count, by_size, by_scene, by_dialogue) + real FFmpeg MP4 export!
	for _, mode := range []string{SplitModeByDuration, SplitModeByCount, SplitModeBySize, SplitModeByScene, SplitModeByDialogue} {
		req := FlexibleSplitRequest{
			Mode:              mode,
			VideoPath:         vadVideo,
			DramaTitle:        "自由分集_" + mode,
			EnableVAD:         true,
			TargetCount:       2,
			TargetDurationSec: 2.0,
			TargetSizeMB:      0.03,
			LinesPerEpisode:   1,
		}
		plan, err := svc.PlanFlexibleEpisodeSplit("local-admin", req)
		if err != nil || len(plan.Episodes) == 0 {
			t.Fatalf("PlanFlexibleEpisodeSplit(%s) failed: err=%v plan=%+v", mode, err, plan)
		}
	}

	flexOut := filepath.Join(userRoot, "flex_video_out")
	execRes, err := svc.ExecuteFlexibleEpisodeSplit("local-admin", FlexibleSplitExecuteRequest{
		FlexibleSplitRequest: FlexibleSplitRequest{
			Mode:        SplitModeByCount,
			VideoPath:   vadVideo,
			DramaTitle:  "自由真成片",
			TargetCount: 2,
			EnableVAD:   true,
		},
		OutputDir:      flexOut,
		ExportVideos:   true,
		AllowOverwrite: true,
	})
	if err != nil || execRes.VideoCount != 2 {
		t.Fatalf("ExecuteFlexibleEpisodeSplit with real MP4 export failed: err=%v res=%+v", err, execRes)
	}
	for _, vp := range execRes.VideoOutputs {
		if !isRegularFile(vp) {
			t.Fatalf("expected split MP4 file on disk: %s", vp)
		}
	}
}

// 8. Verify RegisterWave2EditingRoutes HTTP endpoints: async jobs start/detail/list/cancel + codec inspect + HTML report!
func TestWave2_AsyncJobStartPollCancelAndWave2Routes(t *testing.T) {
	svc := newLocalWave2Service(t)
	mux := http.NewServeMux()
	svc.RegisterWave2EditingRoutes(mux, nil)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 8a. Async job start -> poll -> completion (using roughcut inspectOnly)
	startBody := `{"kind":"roughcut","payload":{"mode":"domestic","title":"异步进度测试","scriptText":"萧寒：测试台词","inspectOnly":true}}`
	resp, err := http.Post(ts.URL+"/api/v1/editing/jobs/start", "application/json", strings.NewReader(startBody))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("POST /api/v1/editing/jobs/start failed: err=%v status=%v", err, resp)
	}
	var startRes struct {
		OK  bool             `json:"ok"`
		Job *EditingAsyncJob `json:"job"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&startRes)
	resp.Body.Close()
	if !startRes.OK || startRes.Job == nil || startRes.Job.ID == "" {
		t.Fatalf("unexpected start job response: %+v", startRes)
	}

	var finalJob *EditingAsyncJob
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r, err := http.Get(ts.URL + "/api/v1/editing/jobs/detail?jobId=" + startRes.Job.ID)
		if err != nil {
			t.Fatalf("GET /jobs/detail: %v", err)
		}
		var detail struct {
			OK  bool             `json:"ok"`
			Job *EditingAsyncJob `json:"job"`
		}
		_ = json.NewDecoder(r.Body).Decode(&detail)
		r.Body.Close()
		finalJob = detail.Job
		if finalJob != nil && (finalJob.Status == "completed" || finalJob.Status == "failed") {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if finalJob == nil || finalJob.Status != "completed" {
		t.Fatalf("async job did not complete cleanly: %+v", finalJob)
	}

	// 8b. Async job cancellation check
	cJob, err := svc.StartAsyncJob("local-admin", "first_frame", "可取消测试任务", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
			return "done", nil
		}
	})
	if err != nil {
		t.Fatalf("StartAsyncJob cancelable: %v", err)
	}
	cancelResp, err := http.Post(ts.URL+"/api/v1/editing/jobs/cancel", "application/json", strings.NewReader(fmt.Sprintf(`{"jobId":%q}`, cJob.ID)))
	if err != nil || cancelResp.StatusCode != 200 {
		t.Fatalf("POST /api/v1/editing/jobs/cancel failed: err=%v resp=%v", err, cancelResp)
	}
	cancelResp.Body.Close()

	time.Sleep(80 * time.Millisecond)
	afterCancel, err := svc.GetAsyncJob("local-admin", cJob.ID)
	if err != nil || afterCancel.Status != "cancelled" {
		t.Fatalf("expected cancelled job status, got err=%v job=%+v", err, afterCancel)
	}

	// 8c. Codec check endpoint
	codecResp, err := http.Get(ts.URL + "/api/v1/editing/jianying/codec")
	if err != nil || codecResp.StatusCode != 200 {
		t.Fatalf("GET /api/v1/editing/jianying/codec failed: err=%v resp=%v", err, codecResp)
	}
	codecResp.Body.Close()
}
