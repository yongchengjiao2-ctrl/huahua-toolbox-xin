package editing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/timeline"
)

func buildSampleLongTimeline() *timeline.CanonicalTimeline {
	// 300 seconds total (10 shots x 30s each), with deliberate dialogues spanning theoretical cut points!
	tl := timeline.NewTimeline("tl_flex_test", "寒江长歌", "9:16", 30)
	for i := 0; i < 10; i++ {
		name := "EP01_shot"
		switch {
		case i < 3:
			name = "EP01_片段" + string(rune('A'+i))
		case i < 6:
			name = "EP02_片段" + string(rune('A'+i-3))
		default:
			name = "EP03_片段" + string(rune('A'+i-6))
		}
		_ = tl.AppendLinkedShotBilingual(
			"s"+string(rune('0'+i)),
			name,
			timeline.RationalTime{Value: 0, Rate: 30},
			timeline.RationalTime{Value: 30 * 30, Rate: 30}, // 30s each
			"", "", true,
		)
	}
	// Place explicit dialogue spanning t=98s..103s (directly across t=100s theoretical cut for 3-episode split!)
	_, _ = tl.UpsertCaption("cap_d1", 98*30, 5*30, "这一句关键台词横跨100秒切点，绝不能腰斩！", "Critical line across 100s!", "")
	// Place explicit dialogue spanning t=197s..202s (directly across t=200s!)
	_, _ = tl.UpsertCaption("cap_d2", 197*30, 5*30, "第二处横跨200秒切点的对白！", "Second line across 200s!", "")
	return tl
}

func TestFlexibleSplit_Mode1_ByCountWithDialogueProtection(t *testing.T) {
	tl := buildSampleLongTimeline() // 300s total

	plan, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:              SplitModeByCount,
		Timeline:          tl,
		DramaTitle:        "寒江长歌",
		TargetCount:       3, // ideal cuts at 100s and 200s -> BOTH hit dialogues [98..103] and [197..202]!
		SnapToSilenceMs:   4000,
		ProtectDialogueMs: 60,
	})
	if err != nil {
		t.Fatalf("PlanFlexibleEpisodeSplit(by_count): %v", err)
	}
	if plan.EpisodeCount != 3 || len(plan.Episodes) != 3 {
		t.Fatalf("expected 3 episodes, got %d", plan.EpisodeCount)
	}
	if plan.DialogueProtectedCount < 2 {
		t.Fatalf("expected >=2 dialogue-protected cuts avoiding 100s & 200s vocal slices, got %d: %+v", plan.DialogueProtectedCount, plan.Episodes)
	}

	// Verify neither cut lands strictly inside (98.06s, 102.94s) or (197.06s, 201.94s)!
	cut1 := plan.Episodes[0].EndUs
	cut2 := plan.Episodes[1].EndUs
	if cut1 > 98_060_000 && cut1 < 102_940_000 {
		t.Fatalf("DIALOGUE SLICED at cut1=%d us (inside 98s..103s)!", cut1)
	}
	if cut2 > 197_060_000 && cut2 < 201_940_000 {
		t.Fatalf("DIALOGUE SLICED at cut2=%d us (inside 197s..202s)!", cut2)
	}
	if plan.Episodes[2].EndUs != 300_000_000 {
		t.Fatalf("final episode must reach exact total 300s, got %d us", plan.Episodes[2].EndUs)
	}

	// Also verify dividing into 10 episodes works cleanly
	plan10, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:        SplitModeByCount,
		Timeline:    tl,
		TargetCount: 10,
	})
	if err != nil || len(plan10.Episodes) != 10 {
		t.Fatalf("expected 10 episodes, got err=%v len=%d", err, len(plan10.Episodes))
	}
}

func TestFlexibleSplit_Mode2_ByDurationWithMinTailMerge(t *testing.T) {
	// Total 185s: split by 90s with minTailSec=15s -> 90s + 90s leaves 5s embarrassing stub -> MUST merge into Ep2 (95s)!
	tl := timeline.NewTimeline("tl_dur", "尾集防碎测试", "9:16", 30)
	_ = tl.AppendLinkedShot("a", "段1", 0, 90*30, "")
	_ = tl.AppendLinkedShot("b", "段2", 0, 90*30, "")
	_ = tl.AppendLinkedShot("c", "碎尾段", 0, 5*30, "")

	minTail := 15.0
	plan, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:              SplitModeByDuration,
		Timeline:          tl,
		TargetDurationSec: 90,
		MinTailSec:        &minTail,
	})
	if err != nil {
		t.Fatalf("PlanFlexibleEpisodeSplit(by_duration): %v", err)
	}
	if len(plan.Episodes) != 2 {
		t.Fatalf("expected 5s tail merged into 2 episodes (90s + 95s), got %d: %+v", len(plan.Episodes), plan.Episodes)
	}
	if !plan.Episodes[1].TailMerged || plan.Episodes[1].EndUs != 185_000_000 {
		t.Fatalf("expected Ep2 TailMerged=true & EndUs=185s, got %+v", plan.Episodes[1])
	}

	// With minTailSec=0, 5s tail stays a 3rd episode
	zeroTail := 0.0
	plan3, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:              SplitModeByDuration,
		Timeline:          tl,
		TargetDurationSec: 90,
		MinTailSec:        &zeroTail,
	})
	if err != nil || len(plan3.Episodes) != 3 {
		t.Fatalf("expected 3 episodes when minTailSec=0, got err=%v len=%d", err, len(plan3.Episodes))
	}
}

func TestFlexibleSplit_Mode3_ByMarkersParseSortDedupAndBounds(t *testing.T) {
	tl := buildSampleLongTimeline() // 300s

	// Pass unsorted, duplicated markers across HH:MM:SS.mmm, MM:SS, seconds, and microseconds!
	plan, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:          SplitModeByMarkers,
		Timeline:      tl,
		Markers:       []string{"03:00", "01:30.000", "00:01:30.002"}, // 01:30 & 01:30.002 deduplicate within 10ms!
		MarkerSeconds: []float64{60.0},
		MarkerUs:      []int64{180_000_000}, // duplicate of 03:00
	})
	if err != nil {
		t.Fatalf("PlanFlexibleEpisodeSplit(by_markers): %v", err)
	}
	// Unique sorted markers: 60s, 90s, 180s -> 4 episodes: [0..60], [60..90], [90..180], [180..300]
	if len(plan.Episodes) != 4 {
		t.Fatalf("expected 4 episodes after sorting & deduping markers, got %d: %+v", len(plan.Episodes), plan.Episodes)
	}
	if plan.Episodes[0].EndUs != 60_000_000 || plan.Episodes[1].EndUs != 90_000_000 || plan.Episodes[2].EndUs != 180_000_000 || plan.Episodes[3].EndUs != 300_000_000 {
		t.Fatalf("marker boundaries mismatch: %+v", plan.Episodes)
	}

	// Out-of-bounds marker (> 300s) MUST fail validation!
	if _, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:     SplitModeByMarkers,
		Timeline: tl,
		Markers:  []string{"05:30"},
	}); err == nil {
		t.Fatal("expected out-of-bounds marker 05:30 (>300s) to fail")
	}
	// Negative marker MUST fail validation!
	if _, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:          SplitModeByMarkers,
		Timeline:      tl,
		MarkerSeconds: []float64{-5},
	}); err == nil {
		t.Fatal("expected negative marker to fail")
	}
}

func TestFlexibleSplit_Mode4_ByChaptersRegexCustomGroupsAndExport(t *testing.T) {
	tl := buildSampleLongTimeline()

	// 4a) Custom Regex `EP(\d+)` -> 3 episodes: EP01 (3 clips = 90s), EP02 (3 clips = 90s), EP03 (4 clips = 120s)
	planRe, err := PlanFlexibleEpisodeSplit(FlexibleSplitRequest{
		Mode:         SplitModeByChapters,
		Timeline:     tl,
		ChapterRegex: `EP(\d+)`,
	})
	if err != nil {
		t.Fatalf("PlanFlexibleEpisodeSplit(by_chapters regex): %v", err)
	}
	if len(planRe.Episodes) != 3 || planRe.Episodes[0].ClipCount != 3 || planRe.Episodes[1].ClipCount != 3 || planRe.Episodes[2].ClipCount != 4 {
		t.Fatalf("regex chapter grouping mismatch: %+v", planRe.Episodes)
	}

	// 4b) Non-contiguous CustomGroups: [["vid_s0", "vid_s5"], ["vid_s2"]] -> splices s0+s5 into Ep1 (60s) and s2 into Ep2 (30s)!
	outDir := filepath.Join(t.TempDir(), "custom_out")
	execRes, err := ExecuteFlexibleEpisodeSplit(FlexibleSplitExecuteRequest{
		FlexibleSplitRequest: FlexibleSplitRequest{
			Mode:       SplitModeByChapters,
			Timeline:   tl,
			DramaTitle: "自由拼集",
			CustomGroups: [][]string{
				{"vid_s0", "vid_s5"},
				{"vid_s2"},
			},
		},
		OutputDir:          outDir,
		AllowOverwrite:     true,
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("ExecuteFlexibleEpisodeSplit(customGroups): %v", err)
	}
	if execRes.GeneratedCount != 2 {
		t.Fatalf("expected 2 exported drafts, got %d", execRes.GeneratedCount)
	}
	// Verify Ep1 draft_content.json has exact 60s gapless duration (s0 30s + s5 30s)
	ep1ContentPath := filepath.Join(execRes.DraftDirs[0], "draft_content.json")
	raw, err := os.ReadFile(ep1ContentPath)
	if err != nil {
		t.Fatalf("read Ep1 draft_content.json: %v", err)
	}
	var ep1Doc timeline.JianyingDraftContent
	if err := json.Unmarshal(raw, &ep1Doc); err != nil {
		t.Fatalf("unmarshal Ep1 draft_content.json: %v", err)
	}
	if ep1Doc.Duration != 60_000_000 || len(ep1Doc.Tracks[0].Segments) != 2 {
		t.Fatalf("non-contiguous splice Ep1 expected 60s & 2 segments, got dur=%d segs=%d", ep1Doc.Duration, len(ep1Doc.Tracks[0].Segments))
	}
	if ep1Doc.Tracks[0].Segments[0].TargetTimerange.Start != 0 || ep1Doc.Tracks[0].Segments[1].TargetTimerange.Start != 30_000_000 {
		t.Fatalf("Ep1 spliced segments not gapless: %+v", ep1Doc.Tracks[0].Segments)
	}

	// Verify both JSON and UTF-8 BOM CSV checklists exist on disk
	csvBytes, err := os.ReadFile(execRes.ManifestCSVPath)
	if err != nil || !strings.HasPrefix(string(csvBytes), "\xef\xbb\xbf") || !strings.Contains(string(csvBytes), "自由拼集-第01集") {
		t.Fatalf("CSV checklist invalid: err=%v content=%q", err, string(csvBytes))
	}
	if _, err := os.Stat(execRes.ManifestJSONPath); err != nil {
		t.Fatalf("JSON checklist missing: %v", err)
	}
}

func TestFlexibleSplit_Mode5_CompanyPresetCompatibilityAndServiceSandbox(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(Config{
		DataDir:            dataDir,
		Mode:               "server",
		CheckJianyingAlive: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	_, err = svc.SeedDemoWorkspace(t.Context(), "u_flex")
	if err != nil {
		t.Fatalf("SeedDemoWorkspace: %v", err)
	}

	// Mode 5 (by_company_preset) MUST reproduce exact legacy Ep1 (45s + 35s "1-2 下半部分" = 80s) + Ep2 + Ep3 = 3 episodes!
	plan, err := svc.PlanFlexibleEpisodeSplit("u_flex", FlexibleSplitRequest{
		Mode:     SplitModeByCompanyPreset,
		DraftDir: "drafts/风雪长歌_合集母稿",
	})
	if err != nil {
		t.Fatalf("PlanFlexibleEpisodeSplit(by_company_preset): %v", err)
	}
	if len(plan.Episodes) != 3 || plan.Episodes[0].DurationSec != 80.0 {
		t.Fatalf("by_company_preset expected 3 episodes with Ep1=80s, got: %+v", plan.Episodes)
	}

	// Execute export through sandboxed Service
	execRes, err := svc.ExecuteFlexibleEpisodeSplit("u_flex", FlexibleSplitExecuteRequest{
		FlexibleSplitRequest: FlexibleSplitRequest{
			Mode:       SplitModeByCompanyPreset,
			DraftDir:   "drafts/风雪长歌_合集母稿",
			DramaTitle: "风雪长歌自由版",
		},
		OutputDir:      "drafts_flex_company",
		AllowOverwrite: true,
	})
	if err != nil || execRes.GeneratedCount != 3 {
		t.Fatalf("Service ExecuteFlexibleEpisodeSplit failed: err=%v res=%+v", err, execRes)
	}

	// Verify sandbox traversal block in server mode
	if _, err := svc.ExecuteFlexibleEpisodeSplit("u_flex", FlexibleSplitExecuteRequest{
		FlexibleSplitRequest: FlexibleSplitRequest{
			Mode:     SplitModeByCount,
			DraftDir: `../other_user/drafts/x`,
		},
		OutputDir: "drafts_evil",
	}); err == nil {
		t.Fatal("expected server sandbox to reject traversal DraftDir")
	}
}
