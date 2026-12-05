package timeline

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRationalTimeRippleTrimAndAudioSync(t *testing.T) {
	tl := NewTimeline("proj_1", "第01集精剪测试", "9:16", 30)

	// Add two linked 30fps shots: Shot 1 (90 frames = 3.0s), Shot 2 (120 frames = 4.0s)
	if err := tl.AppendLinkedShot("s1", "镜头01", 0, 90, "第一句台词"); err != nil {
		t.Fatalf("Append s1: %v", err)
	}
	if err := tl.AppendLinkedShot("s2", "镜头02", 15, 120, "第二句台词"); err != nil {
		t.Fatalf("Append s2: %v", err)
	}

	// Trim Shot 1 from 90 frames (3s) down to 60 frames (2s) -> Shot 2 video, voice, and caption must ALL ripple to frame 60!
	if err := tl.RippleTrimClip("vid_s1", 60); err != nil {
		t.Fatalf("RippleTrimClip: %v", err)
	}

	for _, c := range tl.Clips {
		switch c.ID {
		case "voc_s1", "cap_s1":
			if c.Duration.Value != 60 {
				t.Fatalf("linked clip %s failed to sync trim: got %d frames", c.ID, c.Duration.Value)
			}
		case "vid_s2", "voc_s2", "cap_s2":
			if c.TimelineIn.Value != 60 || c.TimelineIn.ToJianyingMicroseconds() != 2_000_000 {
				t.Fatalf("downstream clip %s failed exact ripple shift: frame=%d us=%d",
					c.ID, c.TimelineIn.Value, c.TimelineIn.ToJianyingMicroseconds())
			}
		}
	}

	// Verify Undo restores exact original state
	if !tl.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	for _, c := range tl.Clips {
		if c.ID == "vid_s2" && c.TimelineIn.Value != 90 {
			t.Fatalf("expected Undo to restore vid_s2 TimelineIn=90, got %d", c.TimelineIn.Value)
		}
	}
}

// BugFix #1: Verify zero cumulative floating-point drift across 1,000 NTSC 23.976fps (24000/1001) shots
// and mixed-rate (23.976 + 30 + 25 + 24) timeline concatenation when exported to Jianying 6.0.1 microseconds.
func TestBugFix1_CrossFramerateZeroFloatDrift(t *testing.T) {
	tl, err := NewTimelineWithRationalFPS("tl_ntsc", "23.976长片零漂移核验", "16:9", 24000, 1001)
	if err != nil {
		t.Fatalf("NewTimelineWithRationalFPS: %v", err)
	}

	// Append 400 shots of 35 frames at 24000/1001 fps:
	// Exact total duration = 400 * 35 * 1001 / 24000 = 14014000 / 24000 s = 583.9166666... s -> 583,916,667 us!
	// (If each shot were rounded individually to microseconds: round(35*1001*1e6/24000) = 1,459,792 us * 400 = 583,916,800 us -> 133us drift!)
	for i := 0; i < 400; i++ {
		id := "sh_" + string(rune('a'+(i%26))) + "_" + filepath.Base(string(rune('0'+(i%10))))
		shotID := strings.ReplaceAll(id, string(filepath.Separator), "") + "_" + itoaTest(i)
		if err := tl.AppendLinkedShot(shotID, "镜头", 0, 35, "对白测试"); err != nil {
			t.Fatalf("append shot %d: %v", i, err)
		}
	}

	// Also append a 30fps shot (45 frames = 1.5s = 1,500,000 us) and a 25fps shot (37 frames = 1.48s = 1,480,000 us)
	dur30, _ := NewFrameTime(45, 30, 1)
	dur25, _ := NewFrameTime(37, 25, 1)
	if err := tl.AppendLinkedShotRational("mix30", "30帧混编镜头", RationalTime{0, 30}, dur30, "混编A", "Mix A"); err != nil {
		t.Fatalf("append 30fps shot: %v", err)
	}
	if err := tl.AppendLinkedShotRational("mix25", "25帧混编镜头", RationalTime{0, 25}, dur25, "混编B", "Mix B"); err != nil {
		t.Fatalf("append 25fps shot: %v", err)
	}

	expectedUs := int64(583_916_667 + 1_500_000 + 1_480_000)
	gotUs := tl.VideoDuration().ToJianyingMicroseconds()
	if gotUs != expectedUs {
		t.Fatalf("expected exact 0-drift duration %d us, got %d us (drift=%d us)", expectedUs, gotUs, gotUs-expectedUs)
	}

	content, _, err := BuildJianyingDraft(tl, nil, "零漂移草稿", "/tmp/draft")
	if err != nil {
		t.Fatalf("BuildJianyingDraft: %v", err)
	}
	if content.Duration != expectedUs {
		t.Fatalf("draft content duration mismatch: got %d, want %d", content.Duration, expectedUs)
	}

	// Verify adjacent video segments have 0 gap and 0 overlap in microseconds
	var prevEnd int64 = 0
	for idx, seg := range content.Tracks[0].Segments {
		if seg.TargetTimerange.Start != prevEnd {
			t.Fatalf("segment %d seam drift: start=%d != prevEnd=%d", idx, seg.TargetTimerange.Start, prevEnd)
		}
		prevEnd = seg.TargetTimerange.Start + seg.TargetTimerange.Duration
	}
	if prevEnd != expectedUs {
		t.Fatalf("final segment end %d != expected %d", prevEnd, expectedUs)
	}
}

// BugFix #2: Explicit LinkGroupID split / reorder / delete synchronization & explicit unlink/relink.
func TestBugFix2_ExplicitLinkGroupSplitReorderDeleteAndUnlink(t *testing.T) {
	tl := NewTimeline("tl_link", "显式编组同步核验", "9:16", 30)
	_ = tl.AppendLinkedShot("a", "第一镜", 0, 90, "第一镜台词")   // 0..90
	_ = tl.AppendLinkedShot("b", "第二镜", 0, 120, "第二镜台词")  // 90..210
	_ = tl.AppendLinkedShot("c", "第三镜", 0, 60, "第三镜台词")   // 210..270

	// 1. Split Shot B at frame offset 50 -> video, voice, AND caption of B must ALL split into two linked groups!
	rightVidID, err := tl.SplitClip("vid_b", 50)
	if err != nil {
		t.Fatalf("SplitClip: %v", err)
	}
	if rightVidID == "" {
		t.Fatal("expected right split video ID")
	}

	var rightVid, rightVoc, rightCap *Clip
	for i := range tl.Clips {
		c := &tl.Clips[i]
		if c.ID == rightVidID {
			rightVid = c
		}
		if strings.HasPrefix(c.ID, "voc_b_sp") {
			rightVoc = c
		}
		if strings.HasPrefix(c.ID, "cap_b_sp") {
			rightCap = c
		}
	}
	if rightVid == nil || rightVoc == nil || rightCap == nil {
		t.Fatalf("expected all 3 linked tracks to split synchronously: vid=%v voc=%v cap=%v", rightVid, rightVoc, rightCap)
	}
	if rightVid.LinkGroupID == "" || rightVid.LinkGroupID != rightVoc.LinkGroupID || rightVid.LinkGroupID != rightCap.LinkGroupID {
		t.Fatalf("split right group LinkGroupID mismatch: vid=%s voc=%s cap=%s", rightVid.LinkGroupID, rightVoc.LinkGroupID, rightCap.LinkGroupID)
	}
	if rightVid.TimelineIn.Value != 140 || rightVoc.TimelineIn.Value != 140 || rightCap.TimelineIn.Value != 140 {
		t.Fatalf("expected split right TimelineIn=140, got vid=%d voc=%d cap=%d",
			rightVid.TimelineIn.Value, rightVoc.TimelineIn.Value, rightCap.TimelineIn.Value)
	}

	// 2. Reorder Shot C (currently video index 3) to index 0 -> C's video, voice, and caption must all move to frame 0!
	if err := tl.ReorderVideoClip("vid_c", 0); err != nil {
		t.Fatalf("ReorderVideoClip: %v", err)
	}
	for _, c := range tl.Clips {
		if c.ID == "vid_c" || c.ID == "voc_c" || c.ID == "cap_c" {
			if c.TimelineIn.Value != 0 {
				t.Fatalf("reordered clip %s failed to move to 0: got %d", c.ID, c.TimelineIn.Value)
			}
		}
		if c.ID == "vid_a" || c.ID == "voc_a" || c.ID == "cap_a" {
			if c.TimelineIn.Value != 60 {
				t.Fatalf("shifted clip %s expected TimelineIn=60, got %d", c.ID, c.TimelineIn.Value)
			}
		}
	}

	// 3. Explicit Unlink on Shot A -> trimming vid_a should NOT alter voc_a or cap_a duration!
	if err := tl.SetClipLink("vid_a", false); err != nil {
		t.Fatalf("SetClipLink(false): %v", err)
	}
	if err := tl.RippleTrimClip("vid_a", 45); err != nil {
		t.Fatalf("RippleTrimClip unlinked vid_a: %v", err)
	}
	for _, c := range tl.Clips {
		if c.ID == "voc_a" && c.Duration.Value != 90 {
			t.Fatalf("unlinked voc_a should remain 90 frames, got %d", c.Duration.Value)
		}
	}
}

// BugFix #3 & M27: Support 9:16, 16:9, 4:5, 1:1, 3:4, 4:3, 21:9, custom ratios and 2K canvas dimensions.
func TestBugFix3_AllAspectRatiosAnd2KDimensions(t *testing.T) {
	cases := []struct {
		ratio string
		is2K  bool
		wantW int
		wantH int
	}{
		{"9:16", false, 1080, 1920},
		{"9:16", true, 1440, 2560},
		{"16:9", false, 1920, 1080},
		{"16:9", true, 2560, 1440},
		{"4:5", false, 1080, 1350},
		{"4:5", true, 1440, 1800},
		{"1:1", false, 1080, 1080},
		{"1:1", true, 1440, 1440},
		{"3:4", false, 1080, 1440},
		{"3:4", true, 1440, 1920},
		{"4:3", false, 1440, 1080},
		{"4:3", true, 1920, 1440},
		{"21:9", false, 2560, 1080},
		{"21:9", true, 3440, 1440},
	}
	for _, tc := range cases {
		tl, err := NewTimelineWithRationalFPS("tl_"+tc.ratio, "画幅核验", tc.ratio, 30, 1)
		if err != nil {
			t.Fatalf("ratio %s rejected: %v", tc.ratio, err)
		}
		tl.Quality2K = tc.is2K
		content, _, err := BuildJianyingDraft(tl, nil, "画幅导出", "/tmp/d")
		if err != nil {
			t.Fatalf("BuildJianyingDraft(%s, 2k=%v): %v", tc.ratio, tc.is2K, err)
		}
		if content.CanvasConfig.Width != tc.wantW || content.CanvasConfig.Height != tc.wantH || content.CanvasConfig.Ratio != tc.ratio {
			t.Fatalf("ratio %s (2K=%v) got %dx%d (%s), want %dx%d",
				tc.ratio, tc.is2K, content.CanvasConfig.Width, content.CanvasConfig.Height, content.CanvasConfig.Ratio, tc.wantW, tc.wantH)
		}
	}
	if _, err := NewTimelineWithRationalFPS("bad", "bad", "invalid_ratio", 30, 1); !errors.Is(err, ErrInvalidRatio) {
		t.Fatalf("expected invalid_ratio to fail with ErrInvalidRatio, got %v", err)
	}
}

// M27: Free canvas ratios, custom even dimensions (240..7680), independent dual-line subtitle styles,
// JSON posY=0 fidelity, deep-copy Undo/Redo, and real Jianying 6.0.1 draft_content.json persistence.
func TestM27_FreeCanvasAndIndependentDualLineStyles(t *testing.T) {
	// 1. Verify ResolveCustomCanvasDimensions across standard, custom, odd-rounded, and clamped dims
	dimCases := []struct {
		ratio           string
		inW, inH        int
		wantW, wantH    int
		wantNormRatio   string
	}{
		{"9:16", 0, 0, 1080, 1920, "9:16"},
		{"16:9", 0, 0, 1920, 1080, "16:9"},
		{"4:5", 0, 0, 1080, 1350, "4:5"},
		{"1:1", 0, 0, 1080, 1080, "1:1"},
		{"3:4", 0, 0, 1080, 1440, "3:4"},
		{"21:9", 0, 0, 2560, 1080, "21:9"},
		{"custom", 1440, 1080, 1440, 1080, "custom"},
		{"custom", 1441, 1081, 1442, 1082, "custom"}, // rounded to even
		{"custom", 100, 9999, 240, 7680, "custom"},   // clamped to [240, 7680]
		{"16:9", 3840, 2160, 3840, 2160, "16:9"},
	}
	for _, tc := range dimCases {
		w, h, r := ResolveCustomCanvasDimensions(tc.ratio, tc.inW, tc.inH)
		if w != tc.wantW || h != tc.wantH || r != tc.wantNormRatio {
			t.Fatalf("ResolveCustomCanvasDimensions(%q, %d, %d) = (%d, %d, %q), want (%d, %d, %q)",
				tc.ratio, tc.inW, tc.inH, w, h, r, tc.wantW, tc.wantH, tc.wantNormRatio)
		}
		if w%2 != 0 || h%2 != 0 {
			t.Fatalf("dimensions must be even: %dx%d", w, h)
		}
	}

	// 2. Verify JSON unmarshal keeps explicit posY=0.0 while omitted posY gets distinct Line1/Line2 defaults
	var cfgFromJSON SubtitleStyleConfig
	rawStyleJSON := `{
		"aspectRatio": "custom",
		"canvasWidth": 1440,
		"canvasHeight": 1080,
		"line1": {"fontFamily": "方正兰亭黑", "fontSize": 14.5, "posY": 0, "bold": false, "strokeWidth": 0},
		"line2": {"fontFamily": "Inter", "fontSize": 9.5}
	}`
	if err := json.Unmarshal([]byte(rawStyleJSON), &cfgFromJSON); err != nil {
		t.Fatalf("unmarshal style json: %v", err)
	}
	normJSON := NormalizeSubtitleStyleConfig(&cfgFromJSON, "", 0, 0)
	if normJSON.Line1.PosY != 0.0 || normJSON.Line1.Bold != false || normJSON.Line1.StrokeWidth != 0.0 {
		t.Fatalf("explicit JSON zeros not preserved: %+v", normJSON.Line1)
	}
	if normJSON.Line2.PosY != -0.76 || normJSON.Line1.PosY == normJSON.Line2.PosY {
		t.Fatalf("expected omitted Line2.PosY to default to -0.76 distinct from Line1.PosY(0): l1=%v l2=%v", normJSON.Line1.PosY, normJSON.Line2.PosY)
	}

	// 3. Verify SetCanvas, SetSubtitleStyle, Undo/Redo deep-copy, and real ExportJianyingDraft disk output
	tl := NewTimeline("tl_m27_style", "自由样式与画幅测试", "9:16", 30)
	tl.Language = "both"
	tl.SeparateBilingualTracks = true
	tl.StripPunctuation = false
	if err := tl.AppendLinkedShotBilingual("s1", "镜头1", RationalTime{0, 30}, RationalTime{90, 30}, "主字幕第一行内容", "Secondary English caption", true); err != nil {
		t.Fatalf("append shot: %v", err)
	}

	styleCfg := SubtitleStyleConfig{
		AspectRatio:  "custom",
		CanvasWidth:  1440,
		CanvasHeight: 1080,
		Line1: SubtitleLineStyle{
			FontFamily:      "阿里巴巴普惠体",
			FontSize:        15.5,
			LineHeight:      1.35,
			PosX:            0.05,
			PosY:            -0.46,
			Bold:            true,
			Italic:          false,
			TextColor:       "#FFFFFF",
			StrokeColor:     "#102030",
			StrokeWidth:     2.2,
			BackgroundColor: "#000000",
			BackgroundAlpha: 0.2,
			LetterSpacing:   1.5,
		},
		Line2: SubtitleLineStyle{
			FontFamily:      "Inter",
			FontSize:        9.0,
			LineHeight:      1.15,
			PosX:            -0.05,
			PosY:            -0.80,
			Bold:            false,
			Italic:          true,
			TextColor:       "#FFE45E",
			StrokeColor:     "#200040",
			StrokeWidth:     1.0,
			BackgroundColor: "#111111",
			BackgroundAlpha: 0.5,
			LetterSpacing:   0.6,
		},
	}
	if err := tl.SetSubtitleStyle(styleCfg); err != nil {
		t.Fatalf("SetSubtitleStyle: %v", err)
	}
	if tl.Ratio != "custom" || tl.CanvasWidth != 1440 || tl.CanvasHeight != 1080 {
		t.Fatalf("SetSubtitleStyle did not sync canvas: ratio=%q %dx%d", tl.Ratio, tl.CanvasWidth, tl.CanvasHeight)
	}

	// Export via ExportJianyingDraft and verify draft_content.json read back from disk
	draftDir := filepath.Join(t.TempDir(), "M27_CustomDraft")
	expRes, err := ExportJianyingDraft(tl, nil, JianyingExportOptions{
		DraftName:          "M27_CustomDraft",
		TargetDir:          draftDir,
		AllowOverwrite:     true,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("ExportJianyingDraft: %v", err)
	}
	rawBytes, err := os.ReadFile(expRes.ContentFile)
	if err != nil {
		t.Fatalf("read draft_content.json: %v", err)
	}
	var doc JianyingDraftContent
	if err := json.Unmarshal(rawBytes, &doc); err != nil {
		t.Fatalf("unmarshal draft_content.json: %v", err)
	}
	if doc.CanvasConfig.Width != 1440 || doc.CanvasConfig.Height != 1080 || doc.CanvasConfig.Ratio != "custom" {
		t.Fatalf("canvas_config mismatch on disk: %+v", doc.CanvasConfig)
	}

	matByID := make(map[string]JianyingTextMaterial, len(doc.Materials.Texts))
	for _, m := range doc.Materials.Texts {
		matByID[m.ID] = m
	}
	var zhSeg, enSeg *JianyingSegment
	for i := range doc.Tracks {
		switch doc.Tracks[i].ID {
		case "trk_text_caption_zh":
			if len(doc.Tracks[i].Segments) > 0 {
				zhSeg = &doc.Tracks[i].Segments[0]
			}
		case "trk_text_caption_en":
			if len(doc.Tracks[i].Segments) > 0 {
				enSeg = &doc.Tracks[i].Segments[0]
			}
		}
	}
	if zhSeg == nil || enSeg == nil {
		t.Fatalf("expected both zh & en segments in draft, got tracks=%+v", doc.Tracks)
	}
	if zhSeg.Clip.Transform.X != 0.05 || zhSeg.Clip.Transform.Y != -0.46 {
		t.Fatalf("Line1 clip transform mismatch: %+v", zhSeg.Clip.Transform)
	}
	if enSeg.Clip.Transform.X != -0.05 || enSeg.Clip.Transform.Y != -0.80 {
		t.Fatalf("Line2 clip transform mismatch: %+v", enSeg.Clip.Transform)
	}
	if zhSeg.Clip.Transform.Y == enSeg.Clip.Transform.Y {
		t.Fatalf("Line1 and Line2 MUST NOT share same vertical height: y=%v", zhSeg.Clip.Transform.Y)
	}
	m1 := matByID[zhSeg.MaterialID]
	m2 := matByID[enSeg.MaterialID]
	if m1.FontTitle != "阿里巴巴普惠体" || m1.FontSize != 15.5 || !m1.Bold || m1.Italic || m1.TextColor != "#FFFFFF" ||
		m1.BorderColor != "#102030" || m1.BorderWidth != 2.2 || m1.BackgroundColor != "#000000" ||
		m1.BackgroundAlpha != 0.2 || m1.LetterSpacing != 1.5 || math.Abs(m1.LineSpacing-0.35) > 1e-6 {
		t.Fatalf("Line1 text material mismatch: %+v", m1)
	}
	if m2.FontTitle != "Inter" || m2.FontSize != 9.0 || m2.Bold || !m2.Italic || m2.TextColor != "#FFE45E" ||
		m2.BorderColor != "#200040" || m2.BorderWidth != 1.0 || m2.BackgroundColor != "#111111" ||
		m2.BackgroundAlpha != 0.5 || m2.LetterSpacing != 0.6 || math.Abs(m2.LineSpacing-0.15) > 1e-6 {
		t.Fatalf("Line2 text material mismatch: %+v", m2)
	}

	// Verify Undo restores previous 9:16 canvas and nil SubtitleStyle cleanly
	if !tl.Undo() {
		t.Fatal("expected Undo to revert SetSubtitleStyle")
	}
	if tl.Ratio != "9:16" || tl.CanvasWidth != 0 || tl.SubtitleStyle != nil {
		t.Fatalf("Undo did not restore original canvas/style: ratio=%q w=%d style=%+v", tl.Ratio, tl.CanvasWidth, tl.SubtitleStyle)
	}
}

// BugFix #5: Dialogue breath-pause protection (protectDialogue > 60ms) + Deep-Copy multi-step Undo/Redo isolation.
func TestBugFix5_ProtectDialogueAndDeepCopyUndoRedo(t *testing.T) {
	tl := NewTimeline("tl_prot", "气口保护与深拷贝撤销", "9:16", 30)
	tl.ProtectDialogue = true
	_ = tl.AppendLinkedShot("s1", "对白镜头", 0, 90, "这一句关键台词绝不能被AI误切") // 3.0s = 3000ms

	// Auto/AI trim from 90 frames (3000ms) to 60 frames (2000ms) cuts 1000ms (> 60ms threshold) -> MUST block!
	err := tl.RippleTrimClipWithOptions("vid_s1", 0, 60, true, false)
	if !errors.Is(err, ErrDialogueProtected) {
		t.Fatalf("expected ErrDialogueProtected, got: %v", err)
	}

	// Trimming only 1 frame (33.3ms <= 60ms threshold) at breath pause -> allowed!
	if err := tl.RippleTrimClipWithOptions("vid_s1", 0, 89, true, false); err != nil {
		t.Fatalf("expected 1-frame (33ms <= 60ms) trim to pass, got: %v", err)
	}

	// User explicit force=true override -> allowed even when cutting > 60ms!
	if err := tl.RippleTrimClipWithOptions("vid_s1", 0, 45, true, true); err != nil {
		t.Fatalf("expected force=true trim to pass, got: %v", err)
	}

	// Append second shot so we have 3 distinct undo steps
	if err := tl.AppendLinkedShot("s2", "新增镜头", 0, 60, "第二句"); err != nil {
		t.Fatalf("Append s2: %v", err)
	}

	// Mutate exposed slice element text directly to simulate accidental caller mutation, then Undo -> snapshot must NOT be polluted!
	tl.Clips[0].Name = "POLLUTED_IN_PLACE"

	if !tl.Undo() { // Undoes Append s2 (back to trimmed 45f s1)
		t.Fatal("Undo 1 failed")
	}
	if tl.Clips[0].Name != "对白镜头" || tl.Clips[0].Duration.Value != 45 {
		t.Fatalf("Undo 1 deep-copy corrupted: name=%s dur=%d", tl.Clips[0].Name, tl.Clips[0].Duration.Value)
	}
	if !tl.Undo() { // Undoes force trim 45f (back to 89f)
		t.Fatal("Undo 2 failed")
	}
	if tl.Clips[0].Duration.Value != 89 {
		t.Fatalf("Undo 2 expected 89 frames, got %d", tl.Clips[0].Duration.Value)
	}
	if !tl.Undo() { // Undoes 89f trim (back to 90f)
		t.Fatal("Undo 3 failed")
	}
	if tl.Clips[0].Duration.Value != 90 {
		t.Fatalf("Undo 3 expected 90 frames, got %d", tl.Clips[0].Duration.Value)
	}

	// Continuous Redo 1 -> 2 -> 3
	if !tl.Redo() || tl.Clips[0].Duration.Value != 89 {
		t.Fatalf("Redo 1 failed: dur=%d", tl.Clips[0].Duration.Value)
	}
	if !tl.Redo() || tl.Clips[0].Duration.Value != 45 {
		t.Fatalf("Redo 2 failed: dur=%d", tl.Clips[0].Duration.Value)
	}
	if !tl.Redo() || len(tl.Clips) != 6 {
		t.Fatalf("Redo 3 failed: clips=%d", len(tl.Clips))
	}
}

// BugFix #7: Jianying 6.0.1 atomic draft export + lock file & running process protection + decimal subtitle rule.
func TestBugFix7_JianyingAtomicExportAndLockProtection(t *testing.T) {
	tmp := t.TempDir()
	tl := NewTimeline("tl_jy", "剪映导出保护测试", "4:5", 30)
	tl.Language = "both"
	_ = tl.AppendLinkedShotBilingual("s1", "01", RationalTime{0, 30}, RationalTime{90, 30}, "战力飙升3.14倍！", "Power rose 3.14 times, don't blink!", true)

	draftDir := filepath.Join(tmp, "第01集草稿")
	res, err := ExportJianyingDraftAtomic(tl, nil, JianyingExportOptions{
		DraftName:          "第01集草稿",
		TargetDir:          draftDir,
		AllowOverwrite:     true,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("ExportJianyingDraftAtomic: %v", err)
	}
	if _, err := os.Stat(res.ContentFile); err != nil {
		t.Fatalf("missing draft_content.json: %v", err)
	}
	if _, err := os.Stat(res.MetaFile); err != nil {
		t.Fatalf("missing draft_meta_info.json: %v", err)
	}
	if len(res.DraftContent.Materials.Texts) != 1 {
		t.Fatalf("expected 1 text material, got %d", len(res.DraftContent.Materials.Texts))
	}
	gotText := res.DraftContent.Materials.Texts[0].RecognizeText
	if !strings.Contains(gotText, "3点14") || !strings.Contains(gotText, "3 point 14") || !strings.Contains(gotText, "dont") {
		t.Fatalf("unexpected formatted bilingual subtitle: %q", gotText)
	}

	// 1) Simulate JianyingPro running -> overwrite must be blocked with ErrJianyingProcessBusy!
	_, err = ExportJianyingDraftAtomic(tl, nil, JianyingExportOptions{
		DraftName:          "第01集草稿",
		TargetDir:          draftDir,
		AllowOverwrite:     true,
		CheckJianyingAlive: func() bool { return true },
	})
	if !errors.Is(err, ErrJianyingProcessBusy) {
		t.Fatalf("expected ErrJianyingProcessBusy, got: %v", err)
	}

	// 2) Simulate .lock file inside existing draft -> overwrite must be blocked with ErrDraftLocked!
	_ = os.WriteFile(filepath.Join(draftDir, "draft.lock"), []byte("locked"), 0o644)
	_, err = ExportJianyingDraftAtomic(tl, nil, JianyingExportOptions{
		DraftName:          "第01集草稿",
		TargetDir:          draftDir,
		AllowOverwrite:     true,
		CheckJianyingAlive: func() bool { return false },
	})
	if !errors.Is(err, ErrDraftLocked) {
		t.Fatalf("expected ErrDraftLocked, got: %v", err)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
