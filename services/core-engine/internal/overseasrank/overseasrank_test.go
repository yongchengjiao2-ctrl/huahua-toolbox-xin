package overseasrank

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 0.05
}

func TestNewServiceSeeds28DramasAndPersists(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Verify persistence file exists on disk.
	jsonPath := filepath.Join(dir, rankingFileName)
	if _, err := os.Stat(jsonPath); err != nil {
		t.Fatalf("expected %s to be created on first init: %v", jsonPath, err)
	}

	items := svc.List(FilterParams{})
	if len(items) != 28 {
		t.Fatalf("expected 28 seeded dramas, got %d", len(items))
	}

	requiredPlatforms := []string{
		"ReelShort", "DramaBox", "ShortMax", "FlexTV", "GoodShort",
		"MoboReels", "NetShort", "KalosTV", "FlickReels", "DramaWave",
	}
	platSet := make(map[string]bool)
	regSet := make(map[string]bool)
	langSet := make(map[string]bool)
	themeSet := make(map[string]bool)
	minEp, maxEp := 9999, 0
	minSec, maxSec := 9999, 0

	for _, it := range items {
		platSet[it.Platform] = true
		regSet[it.Region] = true
		langSet[it.Language] = true
		themeSet[it.Theme] = true
		if it.Episodes < minEp {
			minEp = it.Episodes
		}
		if it.Episodes > maxEp {
			maxEp = it.Episodes
		}
		if it.AvgEpisodeSec < minSec {
			minSec = it.AvgEpisodeSec
		}
		if it.AvgEpisodeSec > maxSec {
			maxSec = it.AvgEpisodeSec
		}
		expectedMin := round1(float64(it.Episodes*it.AvgEpisodeSec) / 60.0)
		if !almostEqual(it.TotalDurationMin, expectedMin) {
			t.Errorf("drama %s totalDurationMin=%v, expected %v", it.ID, it.TotalDurationMin, expectedMin)
		}
		if it.SubThemes == nil {
			t.Errorf("drama %s subThemes should not be nil", it.ID)
		}
	}

	for _, p := range requiredPlatforms {
		if !platSet[p] {
			t.Errorf("seeded data missing required platform %q", p)
		}
	}
	if len(langSet) < 6 {
		t.Errorf("expected >= 6 languages, got %d", len(langSet))
	}
	if len(regSet) < 6 {
		t.Errorf("expected >= 6 regions, got %d", len(regSet))
	}
	if len(themeSet) < 10 {
		t.Errorf("expected >= 10 mainstream themes, got %d", len(themeSet))
	}
	if minEp != 40 || maxEp != 110 {
		t.Errorf("expected episodes range 40..110, got %d..%d", minEp, maxEp)
	}
	if minSec != 55 || maxSec != 150 {
		t.Errorf("expected avgEpisodeSec range 55..150, got %d..%d", minSec, maxSec)
	}

	// Verify analytics buckets on demo dataset are all populated.
	rep := svc.BuildAnalytics(FilterParams{})
	for _, b := range rep.EpisodeBuckets {
		if b.Count == 0 {
			t.Errorf("demo episode bucket %q unexpectedly empty", b.Label)
		}
	}
	for _, b := range rep.DurationBuckets {
		if b.Count == 0 {
			t.Errorf("demo duration bucket %q unexpectedly empty", b.Label)
		}
	}
	for _, b := range rep.TotalDurationBuckets {
		if b.Count == 0 {
			t.Errorf("demo totalDuration bucket %q unexpectedly empty", b.Label)
		}
	}
	if len(rep.Insights) < 4 || len(rep.Insights) > 6 {
		t.Errorf("expected 4..6 insights on demo dataset, got %d", len(rep.Insights))
	}

	// Delete one entry and reload from disk: must NOT re-seed over saved state.
	if err := svc.Delete(items[0].ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	svc2, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService reload failed: %v", err)
	}
	if got := svc2.TotalCount(); got != 27 {
		t.Fatalf("expected 27 persisted entries after reload, got %d", got)
	}
}

func TestAnalyticsFourDimensionsExactArithmetic(t *testing.T) {
	dir := t.TempDir()
	// Pre-populate a deterministic 5-drama dataset on disk.
	seed := []DramaRankEntry{
		{
			ID: "d1", Title: "Alpha One", Platform: "ReelShort", Region: "US", Language: "English",
			Rank: 1, HeatScore: 96.0, ViewsEst: 100000000, Episodes: 40, PaywallEpisode: 6, AvgEpisodeSec: 60,
			Theme: "狼人 Werewolf", RankDate: "2026-03-10",
		},
		{
			ID: "d2", Title: "CEO Two", Platform: "ReelShort", Region: "UK", Language: "English",
			Rank: 3, HeatScore: 90.0, ViewsEst: 80000000, Episodes: 60, PaywallEpisode: 8, AvgEpisodeSec: 80,
			Theme: "霸总 Billionaire CEO", RankDate: "2026-03-12",
		},
		{
			ID: "d3", Title: "CEO Three", Platform: "DramaBox", Region: "SEA", Language: "Thai",
			Rank: 2, HeatScore: 92.0, ViewsEst: 90000000, Episodes: 80, PaywallEpisode: 10, AvgEpisodeSec: 90,
			Theme: "霸总 Billionaire CEO", RankDate: "2026-03-14",
		},
		{
			ID: "d4", Title: "Revenge Four", Platform: "DramaBox", Region: "LATAM", Language: "Spanish",
			Rank: 4, HeatScore: 84.0, ViewsEst: 70000000, Episodes: 100, PaywallEpisode: 12, AvgEpisodeSec: 100,
			Theme: "复仇 Revenge", RankDate: "2026-03-16",
		},
		{
			ID: "d5", Title: "Wolf Five", Platform: "ShortMax", Region: "JP", Language: "Japanese",
			Rank: 5, HeatScore: 88.0, ViewsEst: 60000000, Episodes: 90, PaywallEpisode: 0, AvgEpisodeSec: 130,
			Theme: "狼人 Werewolf", RankDate: "2026-03-18",
		},
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rankingFileName), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	svc, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	rep := svc.BuildAnalytics(FilterParams{})
	s := rep.Summary

	if s.TotalShows != 5 || s.PlatformCount != 3 || s.ThemeCount != 3 {
		t.Fatalf("unexpected counts: %+v", s)
	}
	if !almostEqual(s.AvgEpisodes, 74.0) {
		t.Errorf("AvgEpisodes=%v, want 74.0", s.AvgEpisodes)
	}
	if !almostEqual(s.MedianEpisodes, 80.0) {
		t.Errorf("MedianEpisodes=%v, want 80.0", s.MedianEpisodes)
	}
	// Only 4 entries have paywallEpisode > 0: (6+8+10+12)/4 = 9.0
	if !almostEqual(s.AvgPaywallEpisode, 9.0) {
		t.Errorf("AvgPaywallEpisode=%v, want 9.0", s.AvgPaywallEpisode)
	}
	if !almostEqual(s.AvgEpisodeSec, 92.0) {
		t.Errorf("AvgEpisodeSec=%v, want 92.0", s.AvgEpisodeSec)
	}
	if !almostEqual(s.MedianEpisodeSec, 90.0) {
		t.Errorf("MedianEpisodeSec=%v, want 90.0", s.MedianEpisodeSec)
	}
	// TotalDurationMin: 40.0 + 80.0 + 120.0 + 166.7 + 195.0 = 601.7 / 5 = 120.34 -> 120.3
	if !almostEqual(s.AvgTotalDurationMin, 120.3) {
		t.Errorf("AvgTotalDurationMin=%v, want 120.3", s.AvgTotalDurationMin)
	}
	if !almostEqual(s.AvgHeatScore, 90.0) {
		t.Errorf("AvgHeatScore=%v, want 90.0", s.AvgHeatScore)
	}
	if s.TopPlatform != "ReelShort" || !almostEqual(s.TopPlatformShare, 40.0) {
		t.Errorf("TopPlatform=%s (%v%%), want ReelShort (40.0%%)", s.TopPlatform, s.TopPlatformShare)
	}
	if s.TopTheme != "狼人 Werewolf" || !almostEqual(s.TopThemeShare, 40.0) {
		t.Errorf("TopTheme=%s (%v%%), want 狼人 Werewolf (40.0%%)", s.TopTheme, s.TopThemeShare)
	}

	// Verify ByPlatform exact arithmetic & ordering.
	if len(rep.ByPlatform) != 3 {
		t.Fatalf("expected 3 platforms, got %d", len(rep.ByPlatform))
	}
	p0 := rep.ByPlatform[0]
	if p0.Platform != "ReelShort" || p0.Count != 2 || !almostEqual(p0.SharePct, 40.0) ||
		!almostEqual(p0.AvgRank, 2.0) || !almostEqual(p0.AvgHeat, 93.0) ||
		!almostEqual(p0.AvgEpisodes, 50.0) || !almostEqual(p0.AvgEpisodeSec, 70.0) ||
		!almostEqual(p0.AvgTotalMin, 60.0) || p0.TopTheme != "狼人 Werewolf" {
		t.Errorf("unexpected ByPlatform[0]: %+v", p0)
	}
	p1 := rep.ByPlatform[1]
	if p1.Platform != "DramaBox" || p1.Count != 2 || !almostEqual(p1.AvgHeat, 88.0) ||
		!almostEqual(p1.AvgTotalMin, 143.4) || p1.TopTheme != "霸总 Billionaire CEO" {
		t.Errorf("unexpected ByPlatform[1]: %+v", p1)
	}

	// Verify EpisodeBuckets: <50(1), 50-70(1), 71-90(2), 91+(1).
	wantEpCounts := []int{1, 1, 2, 1}
	for i, want := range wantEpCounts {
		if rep.EpisodeBuckets[i].Count != want {
			t.Errorf("EpisodeBuckets[%d] (%s) count=%d, want %d", i, rep.EpisodeBuckets[i].Label, rep.EpisodeBuckets[i].Count, want)
		}
	}
	// Bucket 71-90 has d3 (heat 92, paywall 10) and d5 (heat 88, paywall 0) -> avgHeat 90.0, avgPaywall 10.0.
	if !almostEqual(rep.EpisodeBuckets[2].AvgHeat, 90.0) || !almostEqual(rep.EpisodeBuckets[2].AvgPaywall, 10.0) {
		t.Errorf("EpisodeBuckets[2] stats mismatch: %+v", rep.EpisodeBuckets[2])
	}

	// Verify DurationBuckets: <=60(1), 61-90(2), 91-120(1), >120(1).
	wantDurCounts := []int{1, 2, 1, 1}
	for i, want := range wantDurCounts {
		if rep.DurationBuckets[i].Count != want {
			t.Errorf("DurationBuckets[%d] (%s) count=%d, want %d", i, rep.DurationBuckets[i].Label, rep.DurationBuckets[i].Count, want)
		}
	}

	// Verify TotalDurationBuckets: <60(1), 60-90(1), 91-120(1), >120(2).
	wantTotCounts := []int{1, 1, 1, 2}
	for i, want := range wantTotCounts {
		if rep.TotalDurationBuckets[i].Count != want {
			t.Errorf("TotalDurationBuckets[%d] (%s) count=%d, want %d", i, rep.TotalDurationBuckets[i].Label, rep.TotalDurationBuckets[i].Count, want)
		}
	}

	// Verify PlatformThemeMatrix axes and cells.
	mx := rep.PlatformThemeMatrix
	if len(mx.Platforms) != 3 || len(mx.Themes) != 3 || len(mx.Cells) != 5 {
		t.Fatalf("unexpected matrix shape: platforms=%v themes=%v cells=%d", mx.Platforms, mx.Themes, len(mx.Cells))
	}
	foundCell := false
	for _, c := range mx.Cells {
		if c.Platform == "ReelShort" && c.Theme == "狼人 Werewolf" {
			foundCell = true
			if c.Count != 1 || !almostEqual(c.AvgHeat, 96.0) || !almostEqual(c.AvgEpisodes, 40.0) || !almostEqual(c.AvgEpisodeSec, 60.0) {
				t.Errorf("unexpected matrix cell ReelShort x Werewolf: %+v", c)
			}
		}
	}
	if !foundCell {
		t.Errorf("expected ReelShort x 狼人 Werewolf cell in matrix")
	}

	// Verify even-count median (filter MaxEpisodes: 95 -> d1, d2, d3, d5 => episodes [40,60,80,90], sec [60,80,90,130]).
	evenRep := svc.BuildAnalytics(FilterParams{MaxEpisodes: 95})
	if evenRep.Summary.TotalShows != 4 {
		t.Fatalf("expected 4 shows for MaxEpisodes=95, got %d", evenRep.Summary.TotalShows)
	}
	if !almostEqual(evenRep.Summary.MedianEpisodes, 70.0) {
		t.Errorf("even MedianEpisodes=%v, want 70.0", evenRep.Summary.MedianEpisodes)
	}
	if !almostEqual(evenRep.Summary.MedianEpisodeSec, 85.0) {
		t.Errorf("even MedianEpisodeSec=%v, want 85.0", evenRep.Summary.MedianEpisodeSec)
	}
	// FilterOptions MUST remain global across all 5 entries (3 platforms, 3 themes, 5 regions, 4 languages).
	if len(evenRep.FilterOptions.Platforms) != 3 || len(evenRep.FilterOptions.Themes) != 3 || len(evenRep.FilterOptions.Regions) != 5 {
		t.Errorf("FilterOptions should remain full-database options even under filter: %+v", evenRep.FilterOptions)
	}
}

func TestMultiConditionFilteringAndSorting(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Combined filter: Platform + Region + Episode range + Duration range.
	res := svc.List(FilterParams{
		Platform:    "ReelShort",
		Region:      "US",
		MinEpisodes: 75,
		MaxEpisodes: 96,
		MinEpSec:    78,
		MaxEpSec:    95,
		SortBy:      "episodes",
		SortDir:     "desc",
	})
	if len(res) != 3 {
		t.Fatalf("expected 3 ReelShort US shows in 75..96 eps, got %d", len(res))
	}
	if !(res[0].Episodes >= res[1].Episodes && res[1].Episodes >= res[2].Episodes) {
		t.Errorf("expected episodes descending order, got %d, %d, %d", res[0].Episodes, res[1].Episodes, res[2].Episodes)
	}

	// Filter by Language + Search + Date range.
	jpRes := svc.List(FilterParams{
		Language: "Japanese",
		Search:   "重生",
		DateFrom: "2026-03-17",
		DateTo:   "2026-03-18",
		SortBy:   "heat",
		SortDir:  "desc",
	})
	if len(jpRes) != 2 {
		t.Fatalf("expected 2 Japanese Rebirth dramas in date window, got %d", len(jpRes))
	}
	if jpRes[0].HeatScore < jpRes[1].HeatScore {
		t.Errorf("expected heat descending: %v < %v", jpRes[0].HeatScore, jpRes[1].HeatScore)
	}

	// Verify all SortBy fields work cleanly in ascending order.
	for _, field := range []string{"rank", "heat", "episodes", "avgEpisodeSec", "totalDurationMin", "rankDate"} {
		list := svc.List(FilterParams{SortBy: field, SortDir: "asc"})
		if len(list) != 28 {
			t.Fatalf("sortBy=%s returned %d items", field, len(list))
		}
	}

	// Verify no-match filter returns empty non-nil slices cleanly.
	emptyItems := svc.List(FilterParams{Platform: "NonExistentPlatform"})
	if emptyItems == nil || len(emptyItems) != 0 {
		t.Errorf("expected empty non-nil slice, got %#v", emptyItems)
	}
	emptyReport := svc.BuildAnalytics(FilterParams{Platform: "NonExistentPlatform"})
	if emptyReport.Summary.TotalShows != 0 || emptyReport.ByPlatform == nil || emptyReport.Insights == nil {
		t.Errorf("expected clean empty analytics report, got %+v", emptyReport)
	}
}

func TestUpsertValidationAndCRUD(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	invalidCases := []struct {
		name  string
		entry DramaRankEntry
	}{
		{"missing title", DramaRankEntry{Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 80, Rank: 1}},
		{"missing platform", DramaRankEntry{Title: "A", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 80, Rank: 1}},
		{"missing theme", DramaRankEntry{Title: "A", Platform: "ReelShort", Episodes: 60, AvgEpisodeSec: 80, Rank: 1}},
		{"episodes too small", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 0, AvgEpisodeSec: 80, Rank: 1}},
		{"episodes too large", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 501, AvgEpisodeSec: 80, Rank: 1}},
		{"avgEpisodeSec too small", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 9, Rank: 1}},
		{"avgEpisodeSec too large", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 3601, Rank: 1}},
		{"rank < 1", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 80, Rank: 0}},
		{"paywall > episodes", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 30, PaywallEpisode: 35, AvgEpisodeSec: 80, Rank: 1}},
		{"negative heat", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 80, Rank: 1, HeatScore: -5}},
		{"bad releaseDate", DramaRankEntry{Title: "A", Platform: "ReelShort", Theme: "狼人 Werewolf", Episodes: 60, AvgEpisodeSec: 80, Rank: 1, ReleaseDate: "not-a-date"}},
	}
	for _, tc := range invalidCases {
		if _, err := svc.Upsert(tc.entry); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("case %q: expected ErrInvalidInput, got %v", tc.name, err)
		}
	}

	// Create valid entry with omitted TotalDurationMin -> auto-calibrated.
	created, err := svc.Upsert(DramaRankEntry{
		Title:          "纽约女继承人逆袭",
		OriginalTitle:  "New York Heiress Strikes Back",
		Platform:       "ReelShort",
		Region:         "US",
		Language:       "English",
		Rank:           3,
		HeatScore:      94.2,
		ViewsEst:       52000000,
		Episodes:       75,
		PaywallEpisode: 9,
		AvgEpisodeSec:  84,
		Theme:          "复仇 Revenge",
		SubThemes:      []string{"商战", "商战", "豪门"},
	})
	if err != nil {
		t.Fatalf("Upsert create failed: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected generated ID")
	}
	if !almostEqual(created.TotalDurationMin, 105.0) {
		t.Errorf("expected auto totalDurationMin 105.0, got %v", created.TotalDurationMin)
	}
	if len(created.SubThemes) != 2 {
		t.Errorf("expected deduplicated subThemes of len 2, got %v", created.SubThemes)
	}

	// Update in place preserving CreatedAt.
	created.HeatScore = 97.5
	created.TotalDurationMin = 0
	created.Episodes = 80
	updated, err := svc.Upsert(created)
	if err != nil {
		t.Fatalf("Upsert update failed: %v", err)
	}
	if updated.CreatedAt != created.CreatedAt {
		t.Errorf("expected CreatedAt preserved: %s vs %s", updated.CreatedAt, created.CreatedAt)
	}
	if !almostEqual(updated.TotalDurationMin, 112.0) {
		t.Errorf("expected recalculated totalDurationMin 112.0, got %v", updated.TotalDurationMin)
	}

	// Delete created item, then verify ErrNotFound on second delete.
	if err := svc.Delete(created.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := svc.Delete(created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound on second delete, got %v", err)
	}

	// ResetDemoData restores 28 curated items.
	restored, err := svc.ResetDemoData()
	if err != nil {
		t.Fatalf("ResetDemoData failed: %v", err)
	}
	if len(restored) != 28 {
		t.Fatalf("expected 28 restored items, got %d", len(restored))
	}
}

func TestImportBulkCSVTSVAndJSON(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// 1. Chinese-header CSV with UTF-8 BOM, units, update match, and 1 invalid row.
	csvContent := "\uFEFF排名,剧名,原名,平台,地区,语种,集数,卡点,单集时长(秒),主题,热度,播放量,子题材,榜单日期,备注\n" +
		"1,巴黎闪婚谜局,Paris Flash Marriage,ReelShort,UK,English,72集,第9集,85秒,闪婚 Contract Marriage,95.4,12.5M,豪门|悬疑,2026-03-19,导入测试新增\n" +
		"2,阿尔法的契约新娘,The Alpha's Contract Bride,ReelShort,US,English,90集,10,84秒,狼人 Werewolf,99.1,190M,宿命伴侣,2026-03-19,更新既有剧目\n" +
		"3,无效集数剧,,DramaBox,US,English,999,8,80,霸总 Billionaire CEO,88,10M,,2026-03-19,应被跳过\n"

	resCSV, err := svc.ImportBulk(ImportRequest{Format: "csv", Content: csvContent})
	if err != nil {
		t.Fatalf("CSV ImportBulk failed: %v", err)
	}
	if resCSV.Imported != 1 || resCSV.Updated != 1 || resCSV.Skipped != 1 || len(resCSV.Errors) != 1 {
		t.Fatalf("unexpected CSV import result: %+v", resCSV)
	}

	// Verify updated viewsEst & episodes on matched entry.
	alphaList := svc.List(FilterParams{Search: "阿尔法的契约新娘"})
	if len(alphaList) != 1 || alphaList[0].Episodes != 90 || alphaList[0].ViewsEst != 190000000 {
		t.Errorf("expected updated alpha entry, got %+v", alphaList)
	}
	parisList := svc.List(FilterParams{Search: "巴黎闪婚谜局"})
	if len(parisList) != 1 || parisList[0].ViewsEst != 12500000 || parisList[0].PaywallEpisode != 9 || len(parisList[0].SubThemes) != 2 {
		t.Errorf("expected imported paris entry, got %+v", parisList)
	}

	// 2. TSV import (auto-detected even when format is empty or csv).
	tsvContent := "title\tplatform\ttheme\tepisodes\tavgEpisodeSec\trank\theatScore\n" +
		"Seoul Time Loop\tShortMax\t重生 Rebirth\t50\t120\t4\t91.2\n"
	resTSV, err := svc.ImportBulk(ImportRequest{Format: "", Content: tsvContent})
	if err != nil {
		t.Fatalf("TSV ImportBulk failed: %v", err)
	}
	if resTSV.Imported != 1 || resTSV.Skipped != 0 {
		t.Fatalf("unexpected TSV import result: %+v", resTSV)
	}

	// 3. JSON import with wrapped object + Chinese keys + totalDurationMin deriving avgEpisodeSec.
	jsonContent := `{
		"items": [
			{
				"剧名": "迈阿密黑帮公主",
				"平台": "FlexTV",
				"主题": "黑帮 Mafia",
				"集数": 60,
				"总时长": 90,
				"热度": 92.6,
				"地区": "US",
				"语种": "English"
			}
		]
	}`
	resJSON, err := svc.ImportBulk(ImportRequest{Format: "json", Content: jsonContent})
	if err != nil {
		t.Fatalf("JSON ImportBulk failed: %v", err)
	}
	if resJSON.Imported != 1 || resJSON.Skipped != 0 {
		t.Fatalf("unexpected JSON import result: %+v", resJSON)
	}
	miami := svc.List(FilterParams{Search: "迈阿密黑帮公主"})
	if len(miami) != 1 || miami[0].AvgEpisodeSec != 90 || !almostEqual(miami[0].TotalDurationMin, 90.0) {
		t.Errorf("expected avgEpisodeSec derived as 90s from 60eps/90min, got %+v", miami)
	}
}

func TestExportCSVFormulaInjectionDefense(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	payloads := []DramaRankEntry{
		{
			ID:             "inj_1",
			Title:          `=CMD|' /C calc'!A0`,
			OriginalTitle:  `  =SUM(A1:A10)`,
			Platform:       `-2+3+cmd|' /C calc'!A0`,
			Region:         "US",
			Language:       "English",
			Rank:           1,
			HeatScore:      95.0,
			Episodes:       60,
			PaywallEpisode: 8,
			AvgEpisodeSec:  80,
			Theme:          `@SUM(1+1)*cmd|' /C calc'!A0`,
			SubThemes:      []string{"\r=1+1"},
			Notes:          `+cmd|' /C notepad'!A0`,
		},
		{
			ID:             "inj_2",
			Title:          "\t=HYPERLINK(\"http://evil.test\",\"click\")",
			OriginalTitle:  "Safe Title",
			Platform:       "ReelShort",
			Region:         "US",
			Language:       "English",
			Rank:           2,
			HeatScore:      90.0,
			Episodes:       70,
			PaywallEpisode: 9,
			AvgEpisodeSec:  85,
			Theme:          "狼人 Werewolf",
			Notes:          "\n  +1+1",
		},
	}

	for _, p := range payloads {
		if _, err := svc.Upsert(p); err != nil {
			t.Fatalf("Upsert payload %s failed: %v", p.ID, err)
		}
	}

	// Verify sanitizeCSVCell directly across all trigger prefixes.
	for _, sample := range []string{
		`=CMD|' /C calc'!A0`,
		`  =SUM(1,2)`,
		`+1+1`,
		`-1+1`,
		`@SUM(A1)`,
		"\t=1+1",
		"\r=1+1",
		"\n  =1+1",
	} {
		got := sanitizeCSVCell(sample)
		if !strings.HasPrefix(got, "'") {
			t.Errorf("sanitizeCSVCell(%q) = %q, expected leading single quote", sample, got)
		}
	}
	if sanitizeCSVCell("Normal Drama Title") != "Normal Drama Title" {
		t.Errorf("safe text should not be altered")
	}

	csvBytes, err := svc.ExportCSV(FilterParams{Search: "inj_"})
	if err != nil {
		t.Fatalf("ExportCSV failed: %v", err)
	}
	// Verify UTF-8 BOM.
	if !bytes.HasPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("ExportCSV missing UTF-8 BOM prefix")
	}

	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF})))
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("failed to parse exported CSV: %v", err)
	}
	if len(records) != 3 { // header + 2 injected rows
		t.Fatalf("expected 3 CSV rows, got %d", len(records))
	}

	row1 := records[1]
	// Columns: 0=id, 1=rank, 2=title, 3=originalTitle, 4=platform, ..., 7=theme, 8=subThemes, ..., 17=notes
	for colName, colIdx := range map[string]int{
		"title":         2,
		"originalTitle": 3,
		"platform":      4,
		"theme":         7,
		"subThemes":     8,
		"notes":         17,
	} {
		if !strings.HasPrefix(row1[colIdx], "'") {
			t.Errorf("row1 %s (%q) was NOT neutralized against CSV formula injection", colName, row1[colIdx])
		}
	}
	row2 := records[2]
	if !strings.HasPrefix(row2[2], "'") || !strings.HasPrefix(row2[17], "'") {
		t.Errorf("row2 tab/newline formula payloads were NOT neutralized: title=%q notes=%q", row2[2], row2[17])
	}
}

func TestExportHTMLXSSDefense(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	xssTitle := `<script>alert("xss-title")</script>`
	xssNotes := `<img src=x onerror="alert(1)">`
	xssTheme := `<b>" onmouseover="alert(2)</b>`
	if _, err := svc.Upsert(DramaRankEntry{
		ID:             "xss_1",
		Title:          xssTitle,
		OriginalTitle:  `</title><script>evil()</script>`,
		Platform:       `ReelShort<script>p()</script>`,
		Region:         "US",
		Language:       "English",
		Rank:           1,
		HeatScore:      99.0,
		Episodes:       65,
		PaywallEpisode: 8,
		AvgEpisodeSec:  80,
		Theme:          xssTheme,
		SubThemes:      []string{`<svg onload=alert(3)>`},
		Notes:          xssNotes,
	}); err != nil {
		t.Fatalf("Upsert XSS payload failed: %v", err)
	}

	htmlBytes, err := svc.ExportHTML(FilterParams{Search: `<script>alert("xss-title")</script>`})
	if err != nil {
		t.Fatalf("ExportHTML failed: %v", err)
	}
	htmlStr := string(htmlBytes)

	// Must contain ZERO unescaped <script> tags or raw injected HTML elements.
	forbidden := []string{
		`<script>`,
		`</script>`,
		`<img src=x`,
		`<svg onload=`,
		`" onmouseover="alert(2)`,
	}
	for _, f := range forbidden {
		if strings.Contains(strings.ToLower(htmlStr), strings.ToLower(f)) {
			t.Errorf("ExportHTML leaked unescaped XSS payload %q", f)
		}
	}
	// Escaped payload text must be preserved safely for analyst visibility.
	if !strings.Contains(htmlStr, `&lt;script&gt;alert(&#34;xss-title&#34;)&lt;/script&gt;`) {
		t.Errorf("expected safely escaped script payload in HTML output")
	}
	if !strings.Contains(htmlStr, `<!DOCTYPE html>`) || !strings.Contains(htmlStr, `海外短剧榜单四维分析报告`) {
		t.Errorf("expected complete HTML5 report structure")
	}
}

func TestHTTPRoutesEndToEndAndAuth401(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if r.Header.Get("Authorization") != "Bearer secret-jwt" {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
				return "", "", false
			}
			return "u_admin", "admin", true
		},
	})

	doReq := func(method, target string, body io.Reader, authed bool, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, body)
		if authed {
			req.Header.Set("Authorization", "Bearer secret-jwt")
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Unauthenticated requests must be rejected with 401 across ALL endpoints.
	unauthEndpoints := [][2]string{
		{http.MethodGet, "/api/v1/overseas-ranking/items"},
		{http.MethodPost, "/api/v1/overseas-ranking/items"},
		{http.MethodDelete, "/api/v1/overseas-ranking/items?id=ovr_demo_01"},
		{http.MethodGet, "/api/v1/overseas-ranking/analytics"},
		{http.MethodPost, "/api/v1/overseas-ranking/import"},
		{http.MethodGet, "/api/v1/overseas-ranking/export?format=csv"},
		{http.MethodPost, "/api/v1/overseas-ranking/reset-demo"},
	}
	for _, ep := range unauthEndpoints {
		rec := doReq(ep[0], ep[1], nil, false, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("unauth %s %s: expected 401, got %d", ep[0], ep[1], rec.Code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("unauth %s %s: missing X-Content-Type-Options: nosniff", ep[0], ep[1])
		}
	}

	// Also test silent RequireAuth returning false without writing -> auto 401 fallback.
	silentMux := http.NewServeMux()
	svc.RegisterRoutes(silentMux, RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			return "", "", false
		},
	})
	silentRec := httptest.NewRecorder()
	silentMux.ServeHTTP(silentRec, httptest.NewRequest(http.MethodGet, "/api/v1/overseas-ranking/analytics", nil))
	if silentRec.Code != http.StatusUnauthorized {
		t.Fatalf("silent RequireAuth fallback expected 401, got %d", silentRec.Code)
	}

	// 2. GET /items -> 28 seeded dramas.
	rec := doReq(http.MethodGet, "/api/v1/overseas-ranking/items?sortBy=heat&sortDir=desc", nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		OK            bool             `json:"ok"`
		Items         []DramaRankEntry `json:"items"`
		Total         int              `json:"total"`
		AllTotal      int              `json:"allTotal"`
		FilterOptions FilterOptions    `json:"filterOptions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode GET /items failed: %v", err)
	}
	if !listResp.OK || listResp.Total != 28 || listResp.AllTotal != 28 || len(listResp.Items) != 28 {
		t.Fatalf("unexpected GET /items payload: total=%d allTotal=%d len=%d", listResp.Total, listResp.AllTotal, len(listResp.Items))
	}
	if listResp.Items[0].HeatScore < listResp.Items[len(listResp.Items)-1].HeatScore {
		t.Errorf("expected heat desc sorting")
	}

	// 3. GET /analytics?platform=ReelShort -> verify full JSON contract.
	rec = doReq(http.MethodGet, "/api/v1/overseas-ranking/analytics?platform=ReelShort", nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /analytics expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var analytics AnalyticsReport
	if err := json.Unmarshal(rec.Body.Bytes(), &analytics); err != nil {
		t.Fatalf("decode GET /analytics failed: %v", err)
	}
	if analytics.Summary.TotalShows != 5 || analytics.Summary.TopPlatform != "ReelShort" {
		t.Errorf("unexpected ReelShort analytics summary: %+v", analytics.Summary)
	}
	if len(analytics.FilterOptions.Platforms) != 10 {
		t.Errorf("expected 10 global platforms in filterOptions, got %d", len(analytics.FilterOptions.Platforms))
	}

	// 4. POST /items -> create drama, verify auto TotalDurationMin.
	createBody := `{"title":"马德里豪门继承人","originalTitle":"Madrid Heir","platform":"DramaBox","region":"LATAM","language":"Spanish","rank":2,"heatScore":93.5,"episodes":70,"paywallEpisode":8,"avgEpisodeSec":90,"theme":"复仇 Revenge"}`
	rec = doReq(http.MethodPost, "/api/v1/overseas-ranking/items", strings.NewReader(createBody), true, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /items expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var upsertResp struct {
		OK   bool           `json:"ok"`
		Item DramaRankEntry `json:"item"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &upsertResp); err != nil {
		t.Fatalf("decode POST /items failed: %v", err)
	}
	if !upsertResp.OK || upsertResp.Item.ID == "" || !almostEqual(upsertResp.Item.TotalDurationMin, 105.0) {
		t.Fatalf("unexpected upsert item: %+v", upsertResp.Item)
	}

	// Invalid POST /items -> 400.
	rec = doReq(http.MethodPost, "/api/v1/overseas-ranking/items", strings.NewReader(`{"title":"","platform":"ReelShort"}`), true, "application/json")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid POST /items expected 400, got %d", rec.Code)
	}

	// 5. DELETE /items via query ?id=... and via JSON body {"id": "..."}.
	rec = doReq(http.MethodDelete, "/api/v1/overseas-ranking/items?id="+upsertResp.Item.ID, nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE ?id=... expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodDelete, "/api/v1/overseas-ranking/items", strings.NewReader(`{"id":"ovr_demo_28"}`), true, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE body {id} expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodDelete, "/api/v1/overseas-ranking/items?id=does_not_exist", nil, true, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("DELETE non-existent expected 404, got %d", rec.Code)
	}

	// 6. POST /import -> CSV bulk import.
	importPayload, _ := json.Marshal(ImportRequest{
		Format:  "csv",
		Content: "剧名,平台,主题,集数,单集时长,排名,热度\n新加坡替嫁逆袭,GoodShort,替嫁 Hidden Identity,66,78,3,91.4\n",
	})
	rec = doReq(http.MethodPost, "/api/v1/overseas-ranking/import", bytes.NewReader(importPayload), true, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /import expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var impRes ImportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &impRes); err != nil {
		t.Fatalf("decode POST /import failed: %v", err)
	}
	if impRes.Imported != 1 || impRes.Skipped != 0 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}

	// 7. GET /export CSV with adversarial filename -> sanitized filename + nosniff + BOM.
	rec = doReq(http.MethodGet, "/api/v1/overseas-ranking/export?format=csv&filename=../../evil%22%0d%0aSet-Cookie.csv", nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /export csv expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("export csv missing nosniff")
	}
	cd := rec.Header().Get("Content-Disposition")
	if strings.Contains(cd, "..") || strings.Contains(cd, "\r") || strings.Contains(cd, "\n") || !strings.HasSuffix(cd, `.csv"`) {
		t.Errorf("unsafe Content-Disposition header: %q", cd)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}) {
		t.Errorf("exported CSV missing UTF-8 BOM")
	}

	// 8. GET /export HTML -> nosniff + CSP + HTML content.
	rec = doReq(http.MethodGet, "/api/v1/overseas-ranking/export?format=html&platform=DramaBox", nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /export html expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("export html missing nosniff")
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("unexpected html content-type: %q", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("expected CSP header on HTML export")
	}
	if !strings.Contains(rec.Body.String(), "DramaBox") {
		t.Errorf("expected DramaBox in exported HTML")
	}

	// Unsupported export format -> 400.
	rec = doReq(http.MethodGet, "/api/v1/overseas-ranking/export?format=exe", nil, true, "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unsupported export format expected 400, got %d", rec.Code)
	}

	// 9. POST /reset-demo -> restores 28 demo items.
	rec = doReq(http.MethodPost, "/api/v1/overseas-ranking/reset-demo", nil, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /reset-demo expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resetResp struct {
		OK    bool             `json:"ok"`
		Total int              `json:"total"`
		Items []DramaRankEntry `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resetResp); err != nil {
		t.Fatalf("decode POST /reset-demo failed: %v", err)
	}
	if !resetResp.OK || resetResp.Total != 28 || len(resetResp.Items) != 28 {
		t.Fatalf("expected 28 reset items, got %+v", resetResp.Total)
	}
}

func TestRoundTripCSVAndConcurrentAccess(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Round-trip: ExportCSV -> ImportBulk into a fresh service should preserve all 28 dramas cleanly.
	exported, err := svc.ExportCSV(FilterParams{})
	if err != nil {
		t.Fatalf("ExportCSV failed: %v", err)
	}

	// Import into same service should update all 28 existing entries with 0 skipped/errors.
	res, err := svc.ImportBulk(ImportRequest{Format: "csv", Content: string(exported)})
	if err != nil {
		t.Fatalf("round-trip ImportBulk failed: %v", err)
	}
	if res.Updated != 28 || res.Imported != 0 || res.Skipped != 0 || len(res.Errors) != 0 {
		t.Fatalf("expected 28 updated / 0 skipped on CSV round-trip, got %+v", res)
	}

	// Concurrent reads + analytics + exports + upserts must never panic or corrupt state.
	errCh := make(chan error, 30)
	for i := 0; i < 6; i++ {
		go func() {
			for j := 0; j < 10; j++ {
				_ = svc.List(FilterParams{SortBy: "heat", SortDir: "desc"})
				_ = svc.BuildAnalytics(FilterParams{})
				if _, err := svc.ExportCSV(FilterParams{Platform: "ReelShort"}); err != nil {
					errCh <- err
					return
				}
				if _, err := svc.ExportHTML(FilterParams{Platform: "DramaBox"}); err != nil {
					errCh <- err
					return
				}
			}
			errCh <- nil
		}()
	}
	for i := 0; i < 6; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("concurrent read/export failed: %v", err)
		}
	}
}
