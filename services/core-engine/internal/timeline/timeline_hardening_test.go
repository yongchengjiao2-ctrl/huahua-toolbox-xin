package timeline

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestM16_BoundsAndSameTrackOverlapPolicies(t *testing.T) {
	tl := NewTimeline("tl_m16_bounds", "边界与重叠策略核验", "9:16", 30)
	if err := tl.AppendLinkedShot("s1", "镜头1", 0, 90, "第一句"); err != nil {
		t.Fatalf("append s1: %v", err)
	}
	if err := tl.AppendLinkedShot("s2", "镜头2", 0, 90, "第二句"); err != nil {
		t.Fatalf("append s2: %v", err)
	}

	undoBefore := tl.UndoDepthCount

	// 1. Reject negative start, zero duration, negative duration, negative sourceIn
	badClips := []Clip{
		{ID: "bad1", Track: TrackVideo, TimelineIn: RationalTime{-1, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{30, 30}},
		{ID: "bad2", Track: TrackVideo, TimelineIn: RationalTime{0, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{0, 30}},
		{ID: "bad3", Track: TrackVideo, TimelineIn: RationalTime{0, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{-10, 30}},
		{ID: "bad4", Track: TrackVideo, TimelineIn: RationalTime{0, 30}, SourceIn: RationalTime{-5, 30}, Duration: RationalTime{30, 30}},
	}
	for _, bc := range badClips {
		if _, err := tl.PlaceClip(bc, OverlapReject); !errors.Is(err, ErrInvalidClipBounds) {
			t.Fatalf("expected ErrInvalidClipBounds for %s, got %v", bc.ID, err)
		}
	}
	if err := tl.MoveClip("vid_s2", RationalTime{-10, 30}, OverlapReject); !errors.Is(err, ErrInvalidClipBounds) {
		t.Fatalf("expected negative MoveClip to fail with ErrInvalidClipBounds, got %v", err)
	}
	if tl.UndoDepthCount != undoBefore {
		t.Fatalf("failed operations must not pollute undo stack: before=%d after=%d", undoBefore, tl.UndoDepthCount)
	}

	// 2. OverlapReject blocks overlapping placement on same track
	_, err := tl.PlaceClip(Clip{
		ID: "vid_conflict", AssetID: "x", Name: "冲突镜头", Track: TrackVideo,
		TimelineIn: RationalTime{30, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{30, 30},
	}, OverlapReject)
	if !errors.Is(err, ErrTrackOverlap) {
		t.Fatalf("expected ErrTrackOverlap, got %v", err)
	}

	// 3. OverlapRipple inserts at frame 30 (middle of s1 0..90), splits s1 & companions cleanly, shifts downstream by 45 frames -> zero swallowed content, zero gaps!
	_, err = tl.PlaceClip(Clip{
		ID: "vid_ins", AssetID: "ins", Name: "插播镜头", Track: TrackVideo,
		TimelineIn: RationalTime{30, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{45, 30},
	}, OverlapRipple)
	if err != nil {
		t.Fatalf("PlaceClip(OverlapRipple): %v", err)
	}
	// Total video duration must be 90 + 90 + 45 = 225 frames with zero gaps and zero overlaps
	if tl.VideoDuration().ToJianyingMicroseconds() != 7_500_000 {
		t.Fatalf("expected 7.5s (225f) after ripple insert, got %d us", tl.VideoDuration().ToJianyingMicroseconds())
	}
	vids := tl.OrderedVideoClips()
	if len(vids) != 4 {
		t.Fatalf("expected 4 video segments after middle ripple insert, got %d: %+v", len(vids), vids)
	}
	var cursor int64
	for _, v := range vids {
		if v.TimelineIn.ToJianyingMicroseconds() != cursor {
			t.Fatalf("gap/overlap detected at %s: in=%d want=%d", v.ID, v.TimelineIn.ToJianyingMicroseconds(), cursor)
		}
		cursor = v.TimelineOut().ToJianyingMicroseconds()
	}

	// Undo must cleanly restore exact 2-shot state (6.0s)
	if !tl.Undo() {
		t.Fatal("Undo ripple insert failed")
	}
	if len(tl.OrderedVideoClips()) != 2 || tl.VideoDuration().ToJianyingMicroseconds() != 6_000_000 {
		t.Fatalf("Undo did not restore original 2 shots: count=%d dur=%d", len(tl.OrderedVideoClips()), tl.VideoDuration().ToJianyingMicroseconds())
	}

	// 4. OverlapOverwrite surgically slices covered portion of vid_s1 (0..90) with [20..60] -> leaves left [0..20] & right [60..90] with SourceIn=60!
	_, err = tl.PlaceClip(Clip{
		ID: "vid_over", AssetID: "over", Name: "覆盖镜头", Track: TrackVideo,
		TimelineIn: RationalTime{20, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{40, 30},
	}, OverlapOverwrite)
	if err != nil {
		t.Fatalf("PlaceClip(OverlapOverwrite): %v", err)
	}
	vids = tl.OrderedVideoClips()
	if len(vids) != 4 {
		t.Fatalf("expected 4 video clips after middle overwrite, got %d: %+v", len(vids), vids)
	}
	if vids[0].Duration.Value != 20 || vids[1].ID != "vid_over" || vids[2].TimelineIn.Value != 60 || vids[2].Duration.Value != 30 || vids[2].SourceIn.Value != 60 {
		t.Fatalf("overwrite surgical splice inaccurate: %+v", vids)
	}
}

func TestM16_LinkedDeleteSplitBGMAndUndoRedoAtomic(t *testing.T) {
	tl := NewTimeline("tl_m16_link", "联动删除与多字幕拆分核验", "9:16", 30)
	_ = tl.AppendLinkedShotBilingual("s1", "镜头1", RationalTime{0, 30}, RationalTime{120, 30}, "上半段中文", "First half EN", true)
	_ = tl.AppendLinkedShotBilingual("s2", "镜头2", RationalTime{0, 30}, RationalTime{90, 30}, "第二镜中文", "Second shot EN", true)

	// Add a second caption linked to grp_s1 in the right half (frame 70..110) and a full-length unlinked BGM (0..210)
	_, err := tl.PlaceClip(Clip{
		ID: "cap_s1_right_en", AssetID: "caption", Name: "英文字幕2", Track: TrackCaptionEn,
		LinkGroupID: "grp_s1", TimelineIn: RationalTime{70, 30}, SourceIn: RationalTime{0, 30}, Duration: RationalTime{40, 30},
		TextEn: "Right half English line",
	}, OverlapReject)
	if err != nil {
		t.Fatalf("PlaceClip caption_en: %v", err)
	}
	_, err = tl.UpsertAudioClip("bgm_full", "bgm1", "全程BGM", TrackBGM, 0, 0, 210, -14)
	if err != nil {
		t.Fatalf("UpsertAudioClip BGM: %v", err)
	}

	// Split vid_s1 at frame 60 -> cap_s1_right_en (at 70..110) MUST migrate to right LinkGroupID!
	rightVidID, err := tl.SplitClip("vid_s1", 60)
	if err != nil {
		t.Fatalf("SplitClip: %v", err)
	}
	var rightGroup, capRightGroup string
	for _, c := range tl.Clips {
		if c.ID == rightVidID {
			rightGroup = c.LinkGroupID
		}
		if c.ID == "cap_s1_right_en" {
			capRightGroup = c.LinkGroupID
		}
	}
	if rightGroup == "" || capRightGroup != rightGroup {
		t.Fatalf("right-half companion caption failed to migrate LinkGroupID: rightVid=%s cap=%s", rightGroup, capRightGroup)
	}

	// Ripple delete right half of s1 -> MUST remove right voice, right caption, cap_s1_right_en, ripple s2 to frame 60, AND shorten full BGM from 210 to 150!
	if err := tl.RemoveClipWithOptions(rightVidID, false, true); err != nil {
		t.Fatalf("RemoveClipWithOptions: %v", err)
	}
	for _, c := range tl.Clips {
		if c.ID == "cap_s1_right_en" {
			t.Fatal("linked right-half caption_en should have been deleted with right video clip")
		}
		if c.ID == "vid_s2" && c.TimelineIn.Value != 60 {
			t.Fatalf("expected vid_s2 rippled to frame 60, got %d", c.TimelineIn.Value)
		}
		if c.ID == "bgm_full" && c.Duration.Value != 150 {
			t.Fatalf("expected spanning BGM shortened to 150f (5s), got %d", c.Duration.Value)
		}
	}

	// Verify Undo -> Redo restores everything identically
	if !tl.Undo() {
		t.Fatal("Undo delete failed")
	}
	foundCapRight := false
	for _, c := range tl.Clips {
		if c.ID == "cap_s1_right_en" {
			foundCapRight = true
		}
		if c.ID == "bgm_full" && c.Duration.Value != 210 {
			t.Fatalf("Undo should restore BGM to 210f, got %d", c.Duration.Value)
		}
	}
	if !foundCapRight {
		t.Fatal("Undo failed to restore cap_s1_right_en")
	}
	if !tl.Redo() {
		t.Fatal("Redo delete failed")
	}
	if tl.VideoDuration().Value != 150 {
		t.Fatalf("Redo expected video duration 150f, got %d", tl.VideoDuration().Value)
	}
}

func TestM16_CloseVideoGapsAndGlobalSpeed(t *testing.T) {
	tl := NewTimeline("tl_m16_gap", "闭缝与变速测试", "16:9", 30)
	_ = tl.AppendLinkedShot("s1", "段1", 0, 60, "一")
	_ = tl.AppendLinkedShot("s2", "段2", 0, 60, "二")

	// Move s2 forward by 30 frames to create a black-frame gap [60..90]
	if err := tl.MoveClipFrames("vid_s2", 90, OverlapReject); err != nil {
		t.Fatalf("MoveClipFrames: %v", err)
	}
	if closed := tl.CloseVideoGaps(); closed != 1 {
		t.Fatalf("expected 1 gap closed, got %d", closed)
	}
	for _, c := range tl.Clips {
		if (c.ID == "vid_s2" || c.ID == "voc_s2" || c.ID == "cap_s2") && c.TimelineIn.ToJianyingMicroseconds() != 2_000_000 {
			t.Fatalf("clip %s not snapped to 2s after CloseVideoGaps: %d us", c.ID, c.TimelineIn.ToJianyingMicroseconds())
		}
	}

	// Accelerate 2.0x -> total duration 4s becomes 2s, speed exported to Jianying draft
	if err := tl.SetGlobalSpeed(2.0); err != nil {
		t.Fatalf("SetGlobalSpeed: %v", err)
	}
	if tl.VideoDuration().ToJianyingMicroseconds() != 2_000_000 {
		t.Fatalf("expected 2.0s after 2x speed, got %d us", tl.VideoDuration().ToJianyingMicroseconds())
	}
	draft, _, err := BuildJianyingDraft(tl, nil, "加速草稿", "/tmp/spd")
	if err != nil {
		t.Fatalf("BuildJianyingDraft: %v", err)
	}
	if len(draft.Materials.Speeds) == 0 || draft.Duration != 2_000_000 {
		t.Fatalf("expected speed materials & 2s draft duration, got speeds=%d dur=%d", len(draft.Materials.Speeds), draft.Duration)
	}
	if draft.Tracks[0].Segments[0].SourceTimerange.Duration != 2_000_000 {
		t.Fatalf("expected 2x speed segment source duration=2s for 1s target, got %d", draft.Tracks[0].Segments[0].SourceTimerange.Duration)
	}
}

func TestM16_JianyingExportAllFrameRatesAndBilingualTracks(t *testing.T) {
	fpsCases := []struct {
		fpsStr  string
		wantFPS float64
	}{
		{"23.976", 23.976},
		{"25", 25},
		{"29.97", 29.97},
		{"30", 30},
		{"60", 60},
	}

	for _, fc := range fpsCases {
		num, den, err := ParseFPSString(fc.fpsStr)
		if err != nil {
			t.Fatalf("ParseFPSString(%s): %v", fc.fpsStr, err)
		}
		tl, err := NewTimelineWithRationalFPS("tl_"+fc.fpsStr, "多帧率双语对齐", "9:16", num, den)
		if err != nil {
			t.Fatalf("NewTimelineWithRationalFPS(%s): %v", fc.fpsStr, err)
		}
		tl.Language = "both"
		tl.SeparateBilingualTracks = true
		_ = tl.AppendLinkedShotBilingual("s1", "镜头1", tl.FramesToTime(0), tl.FramesToTime(48), "第一句中文对白", "First English dialogue", true)
		_ = tl.AppendLinkedShotBilingual("s2", "镜头2", tl.FramesToTime(0), tl.FramesToTime(72), "第二句中文对白！", "Second English line!", false)

		assets := map[string]MediaAssetMeta{
			"s1": {ID: "s1", Name: "shot1.mp4", Path: "media/shot1.mp4", Kind: "video", Width: 1080, Height: 1920, DurationUs: 10_000_000, HasAudio: true},
			"s2": {ID: "s2", Name: "shot2.mp4", Path: `D:\studio\shot2.mp4`, Kind: "video", Width: 1080, Height: 1920, DurationUs: 10_000_000, HasAudio: true},
		}

		content, meta, err := BuildJianyingDraft(tl, assets, "导出_"+fc.fpsStr, `/tmp/jy_out`)
		if err != nil {
			t.Fatalf("BuildJianyingDraft(%s): %v", fc.fpsStr, err)
		}
		if math.Abs(content.FPS-fc.wantFPS) > 0.001 {
			t.Fatalf("fps %s: got %.3f, want %.3f", fc.fpsStr, content.FPS, fc.wantFPS)
		}
		expectedDur := tl.TotalDuration().ToJianyingMicroseconds()
		if content.Duration != expectedDur || meta.TmDuration != expectedDur {
			t.Fatalf("fps %s: duration mismatch draft=%d meta=%d want=%d", fc.fpsStr, content.Duration, meta.TmDuration, expectedDur)
		}

		// Verify separate Chinese main track & English sub track exist and are 100% microsecond-aligned with video segments!
		var vidTrk, zhTrk, enTrk *JianyingTrack
		for i := range content.Tracks {
			switch content.Tracks[i].ID {
			case "trk_video_main":
				vidTrk = &content.Tracks[i]
			case "trk_text_caption_zh":
				zhTrk = &content.Tracks[i]
			case "trk_text_caption_en":
				enTrk = &content.Tracks[i]
			}
		}
		if vidTrk == nil || zhTrk == nil || enTrk == nil {
			t.Fatalf("fps %s: missing tracks vid=%v zh=%v en=%v", fc.fpsStr, vidTrk != nil, zhTrk != nil, enTrk != nil)
		}
		if len(zhTrk.Segments) != 2 || len(enTrk.Segments) != 2 {
			t.Fatalf("fps %s: expected 2 zh and 2 en segments, got zh=%d en=%d", fc.fpsStr, len(zhTrk.Segments), len(enTrk.Segments))
		}
		for i := 0; i < 2; i++ {
			if zhTrk.Segments[i].TargetTimerange != vidTrk.Segments[i].TargetTimerange ||
				enTrk.Segments[i].TargetTimerange != vidTrk.Segments[i].TargetTimerange {
				t.Fatalf("fps %s seg %d misaligned: vid=%+v zh=%+v en=%+v",
					fc.fpsStr, i, vidTrk.Segments[i].TargetTimerange, zhTrk.Segments[i].TargetTimerange, enTrk.Segments[i].TargetTimerange)
			}
		}
		// Verify s1 (has linked voice track) has embedded video volume=0, whereas s2 (hasAudio=false -> no separate voice track, asset hasAudio=true) retains embedded audio volume=1.0!
		if vidTrk.Segments[0].Volume != 0.0 {
			t.Fatalf("s1 with dedicated voice track should mute embedded video audio, got %.2f", vidTrk.Segments[0].Volume)
		}
		if vidTrk.Segments[1].Volume != 1.0 {
			t.Fatalf("s2 without dedicated voice track should retain embedded audio volume=1.0, got %.2f", vidTrk.Segments[1].Volume)
		}
		// Verify both relative & absolute paths preserved cleanly in materials
		foundRel, foundAbs := false, false
		for _, vm := range content.Materials.Videos {
			if vm.Path == "media/shot1.mp4" {
				foundRel = true
			}
			if strings.Contains(vm.Path, "shot2.mp4") {
				foundAbs = true
			}
		}
		if !foundRel || !foundAbs {
			t.Fatalf("material paths lost: %+v", content.Materials.Videos)
		}
	}
}
