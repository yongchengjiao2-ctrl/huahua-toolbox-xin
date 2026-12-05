package dramaintel

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func withDisablePublicFeeds() ServiceOption {
	return func(o *serviceOptions) {
		o.disablePublicFeeds = true
	}
}

func withAllowPrivateSources() ServiceOption {
	return func(o *serviceOptions) {
		o.allowPrivateSrc = true
	}
}

func TestChartsAndMultiDimensionalFiltering(t *testing.T) {
	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 10, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))
	svc, err := NewService(dir, WithNowFunc(func() time.Time { return fixedNow }), withDisablePublicFeeds())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. All 6 DataEye 「剧查查」 charts must be populated
	for _, meta := range AllChartMeta {
		resp := svc.QueryCharts(DramaQuery{Chart: meta.Code, Period: PeriodDaily})
		if !resp.OK {
			t.Fatalf("chart %s returned ok=false", meta.Code)
		}
		if resp.Total == 0 {
			t.Fatalf("chart %s (%s) returned 0 items", meta.Code, meta.Name)
		}
		if resp.ChartName != meta.Name {
			t.Fatalf("chart %s name mismatch: got %q want %q", meta.Code, resp.ChartName, meta.Name)
		}
		// Verify sequential ranking 1..N
		for i, item := range resp.Items {
			if item.Rank != i+1 {
				t.Fatalf("chart %s rank at index %d = %d, want %d", meta.Code, i, item.Rank, i+1)
			}
			if item.Episodes <= 0 || item.AvgEpisodeSec <= 0 || item.AvgEpisodeLabel == "" || item.Platform == "" {
				t.Fatalf("chart %s item %q missing required episode/duration/platform metadata", meta.Code, item.Title)
			}
		}
	}

	// 2. Verify all 21+ themes (AllDramaThemes) exist and are queryable
	allDaily := svc.QueryCharts(DramaQuery{Chart: ChartAll, Period: PeriodDaily})
	if len(AllDramaThemes) < 21 {
		t.Fatalf("expected >= 21 themes, got %d", len(AllDramaThemes))
	}
	for _, theme := range AllDramaThemes {
		res := svc.QueryCharts(DramaQuery{Chart: ChartAll, Period: PeriodDaily, Theme: theme})
		if res.Total == 0 {
			t.Errorf("theme %q had 0 matching dramas in baseline (total daily=%d)", theme, allDaily.Total)
		}
	}

	// 3. Multi-dimensional filtering: episodes range + duration range + platform + producer + overseas language
	epFiltered := svc.QueryCharts(DramaQuery{
		Chart:       ChartAll,
		Period:      PeriodDaily,
		MinEpisodes: 60,
		MaxEpisodes: 85,
		MinEpSec:    80,
		MaxEpSec:    110,
		SortBy:      "episodes",
		SortDir:     "asc",
	})
	if epFiltered.Total == 0 {
		t.Fatalf("expected dramas in 60-85 episodes & 80-110s duration")
	}
	for i, d := range epFiltered.Items {
		if d.Episodes < 60 || d.Episodes > 85 {
			t.Fatalf("episodes filter violated: %s has %d", d.Title, d.Episodes)
		}
		if d.AvgEpisodeSec < 80 || d.AvgEpisodeSec > 110 {
			t.Fatalf("avgEpisodeSec filter violated: %s has %d", d.Title, d.AvgEpisodeSec)
		}
		if i > 0 && epFiltered.Items[i-1].Episodes > d.Episodes {
			t.Fatalf("episodes asc sort violated")
		}
	}

	// 4. Overseas chart: distinguish 海外本土剧 vs 海外译制剧 and non-English languages
	osLocal := svc.QueryCharts(DramaQuery{
		Chart:          ChartOverseas,
		Period:         PeriodDaily,
		ProductionType: ProdOverseasLocal,
	})
	osDubbed := svc.QueryCharts(DramaQuery{
		Chart:          ChartOverseas,
		Period:         PeriodDaily,
		ProductionType: ProdOverseasDubbed,
	})
	if osLocal.Total == 0 || osDubbed.Total == 0 {
		t.Fatalf("expected both 海外本土剧 (%d) and 海外译制剧 (%d) in overseas chart", osLocal.Total, osDubbed.Total)
	}
	for _, lang := range []string{"英语", "日语", "韩语", "泰语", "印尼语", "西语", "葡语"} {
		langRes := svc.QueryCharts(DramaQuery{Chart: ChartOverseas, Language: lang})
		if langRes.Total == 0 {
			t.Errorf("expected overseas dramas in language %q", lang)
		}
	}

	// 5. Producer/Publisher filtering
	prodRes := svc.QueryCharts(DramaQuery{Chart: ChartAll, Producer: "听花岛"})
	if prodRes.Total < 2 {
		t.Fatalf("expected >= 2 dramas produced by 听花岛, got %d", prodRes.Total)
	}
	for _, d := range prodRes.Items {
		if !strings.Contains(d.Producer, "听花岛") && !strings.Contains(d.Publisher, "听花岛") {
			t.Fatalf("producer filter returned unrelated item %q (%s/%s)", d.Title, d.Producer, d.Publisher)
		}
	}
}

func TestDailyWeeklyMonthlyAggregationAndDataDirection(t *testing.T) {
	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 10, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))
	svc, err := NewService(dir, WithNowFunc(func() time.Time { return fixedNow }), withDisablePublicFeeds())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	dates := svc.SnapshotDates()
	if len(dates) != 30 {
		t.Fatalf("expected 30 initial baseline snapshots, got %d", len(dates))
	}

	dailyRep := svc.Dashboard(PeriodDaily, MarketAll, "")
	weeklyRep := svc.Dashboard(PeriodWeekly, MarketAll, "")
	monthlyRep := svc.Dashboard(PeriodMonthly, MarketAll, "")

	if dailyRep.SnapshotDays != 1 || weeklyRep.SnapshotDays != 7 || monthlyRep.SnapshotDays != 30 {
		t.Fatalf("unexpected snapshotDays: daily=%d weekly=%d monthly=%d",
			dailyRep.SnapshotDays, weeklyRep.SnapshotDays, monthlyRep.SnapshotDays)
	}

	// Verify cumulative rolling heat grows accurately: daily < weekly < monthly
	if !(dailyRep.DomesticOverview.TotalHeat < weeklyRep.DomesticOverview.TotalHeat &&
		weeklyRep.DomesticOverview.TotalHeat < monthlyRep.DomesticOverview.TotalHeat) {
		t.Fatalf("expected daily (%.1f) < weekly (%.1f) < monthly (%.1f) domestic heat",
			dailyRep.DomesticOverview.TotalHeat, weeklyRep.DomesticOverview.TotalHeat, monthlyRep.DomesticOverview.TotalHeat)
	}
	if !(dailyRep.OverseasOverview.TotalHeat < weeklyRep.OverseasOverview.TotalHeat &&
		weeklyRep.OverseasOverview.TotalHeat < monthlyRep.OverseasOverview.TotalHeat) {
		t.Fatalf("expected daily (%.1f) < weekly (%.1f) < monthly (%.1f) overseas heat",
			dailyRep.OverseasOverview.TotalHeat, weeklyRep.OverseasOverview.TotalHeat, monthlyRep.OverseasOverview.TotalHeat)
	}

	// Verify exact 5 episode buckets & 5 duration buckets sum to TotalDramas
	for _, rep := range []DataDirectionReport{dailyRep, weeklyRep, monthlyRep} {
		if rep.Brand != BrandName {
			t.Fatalf("expected Brand=%q, got %q", BrandName, rep.Brand)
		}
		if len(rep.EpisodeBuckets) != 5 {
			t.Fatalf("expected 5 episode buckets, got %d", len(rep.EpisodeBuckets))
		}
		epSum := 0
		for _, b := range rep.EpisodeBuckets {
			epSum += b.Count
		}
		if epSum != rep.TotalDramas {
			t.Fatalf("period %s episode buckets sum=%d != totalDramas=%d", rep.Period, epSum, rep.TotalDramas)
		}

		if len(rep.DurationBuckets) != 5 {
			t.Fatalf("expected 5 duration buckets, got %d", len(rep.DurationBuckets))
		}
		durSum := 0
		for _, b := range rep.DurationBuckets {
			durSum += b.Count
		}
		if durSum != rep.TotalDramas {
			t.Fatalf("period %s duration buckets sum=%d != totalDramas=%d", rep.Period, durSum, rep.TotalDramas)
		}

		if len(rep.PlatformStats) < 10 {
			t.Fatalf("expected rich domestic+overseas platformStats, got %d", len(rep.PlatformStats))
		}
		if len(rep.ThemeTrends) < 21 {
			t.Fatalf("expected >= 21 theme trends, got %d", len(rep.ThemeTrends))
		}
		for _, tt := range rep.ThemeTrends {
			if tt.Signal != "高增蓝海" && tt.Signal != "头部稳健" && tt.Signal != "竞争红海" {
				t.Fatalf("invalid theme signal %q for %s", tt.Signal, tt.Theme)
			}
		}
		if len(rep.CompanyRanking) == 0 {
			t.Fatalf("expected non-empty CompanyRanking")
		}
		if len(rep.MusicMoodStats) != 4 {
			t.Fatalf("expected 4 music mood stats, got %d", len(rep.MusicMoodStats))
		}
		if len(rep.Insights) < 4 {
			t.Fatalf("expected >= 4 actionable insights, got %d", len(rep.Insights))
		}
	}

	// Verify Company library filtering
	compResp := svc.QueryCompanies(CompanyQuery{Period: PeriodMonthly, Market: MarketOverseas})
	if compResp.Total == 0 {
		t.Fatalf("expected overseas companies in monthly ranking")
	}
}

func TestViralShortDramaMusicFiltering(t *testing.T) {
	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 10, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))
	svc, err := NewService(dir, WithNowFunc(func() time.Time { return fixedNow }), withDisablePublicFeeds())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Check all 4 mood categories across both domestic and overseas
	for _, meta := range AllMoodMeta {
		dom := svc.QueryMusic(MusicQuery{Period: PeriodDaily, Market: MarketDomestic, Mood: meta.Code})
		osM := svc.QueryMusic(MusicQuery{Period: PeriodDaily, Market: MarketOverseas, Mood: meta.Code})
		if dom.Total == 0 || osM.Total == 0 {
			t.Fatalf("mood %s missing coverage: domestic=%d overseas=%d", meta.Code, dom.Total, osM.Total)
		}
	}

	// CommercialSafe filtering
	safeRes := svc.QueryMusic(MusicQuery{Period: PeriodWeekly, CommercialOnly: true})
	if safeRes.Total == 0 {
		t.Fatalf("expected commercial-safe tracks")
	}
	for _, m := range safeRes.Items {
		if !m.CommercialSafe {
			t.Fatalf("commercialOnly filter returned non-safe track %q", m.Title)
		}
		if len(m.PlotScenes) == 0 || m.DropHookHint == "" || len(m.LinkedDramas) == 0 {
			t.Fatalf("track %q missing plotScenes/dropHookHint/linkedDramas", m.Title)
		}
	}

	// Period aggregation check for music
	dMusic := svc.QueryMusic(MusicQuery{Period: PeriodDaily})
	wMusic := svc.QueryMusic(MusicQuery{Period: PeriodWeekly})
	mMusic := svc.QueryMusic(MusicQuery{Period: PeriodMonthly})
	if !(dMusic.Items[0].HeatScore < wMusic.Items[0].HeatScore && wMusic.Items[0].HeatScore < mMusic.Items[0].HeatScore) {
		t.Fatalf("expected music top heat daily (%.1f) < weekly (%.1f) < monthly (%.1f)",
			dMusic.Items[0].HeatScore, wMusic.Items[0].HeatScore, mMusic.Items[0].HeatScore)
	}
}

func TestSchedulerAutoCatchUpScheduleAndPersistenceRecovery(t *testing.T) {
	dir := t.TempDir()
	loc := loadLocationSafe("Asia/Shanghai")

	var clockMu sync.RWMutex
	curTime := time.Date(2026, 12, 5, 9, 30, 0, 0, loc)
	nowFn := func() time.Time {
		clockMu.RLock()
		defer clockMu.RUnlock()
		return curTime
	}

	svc, err := NewService(
		dir,
		WithNowFunc(nowFn),
		WithTickInterval(30*time.Millisecond),
		withDisablePublicFeeds(),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Initially today (2026-12-05) is NOT completed because baseline ends on yesterday (2026-12-04)
	if st := svc.Scheduler().State(); st.TodayCompleted {
		t.Fatalf("expected TodayCompleted=false before Start/RunNow")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartScheduler(ctx)

	// Wait for AutoCatchUp to complete today's snapshot
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.Scheduler().State().TodayCompleted {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	st := svc.Scheduler().State()
	if !st.TodayCompleted || st.LastSuccessDate != "2026-12-05" || st.TotalRuns != 1 || st.ConsecutiveDays != 1 {
		t.Fatalf("AutoCatchUp state unexpected: %+v", st)
	}
	if len(st.RecentRuns) != 1 || st.RecentRuns[0].Trigger != "startup_catchup" {
		t.Fatalf("expected startup_catchup run log, got %+v", st.RecentRuns)
	}

	todaySnapPath := filepath.Join(dir, "drama_intel", "snapshots", "2026-12-05.json")
	if _, err := os.Stat(todaySnapPath); err != nil {
		t.Fatalf("expected today's snapshot file %s to exist: %v", todaySnapPath, err)
	}

	// Advance clock to next day 06:05 and verify daily_schedule fires automatically
	clockMu.Lock()
	curTime = time.Date(2026, 12, 6, 6, 5, 0, 0, loc)
	clockMu.Unlock()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.Scheduler().State().LastSuccessDate == "2026-12-06" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	st2 := svc.Scheduler().State()
	if st2.LastSuccessDate != "2026-12-06" || st2.ConsecutiveDays != 2 || st2.TotalRuns != 2 {
		t.Fatalf("expected day-2 scheduled run to complete with ConsecutiveDays=2, got %+v", st2)
	}
	if st2.RecentRuns[0].Trigger != "daily_schedule" {
		t.Fatalf("expected latest trigger daily_schedule, got %q", st2.RecentRuns[0].Trigger)
	}

	svc.StopScheduler()

	// Re-open Service from the same dataDir to verify full persistence recovery
	svcReloaded, err := NewService(dir, WithNowFunc(nowFn), withDisablePublicFeeds())
	if err != nil {
		t.Fatalf("reloaded NewService failed: %v", err)
	}
	reloadedState := svcReloaded.Scheduler().State()
	if reloadedState.LastSuccessDate != "2026-12-06" || reloadedState.ConsecutiveDays != 2 || reloadedState.TotalRuns != 2 || !reloadedState.TodayCompleted {
		t.Fatalf("reloaded scheduler state mismatch: %+v", reloadedState)
	}
	if len(svcReloaded.SnapshotDates()) != 32 {
		t.Fatalf("expected 32 persisted snapshots (30 baseline + 2 daily runs), got %d", len(svcReloaded.SnapshotDates()))
	}
}

func TestLiveCollectorHTTPJSONAndOfflineDegradation(t *testing.T) {
	// Simulated live upstream HTTP server
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dramas.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"dramas": [{
					"id": "live_os_999",
					"title": "实测海外实时采集爆款剧",
					"originalTitle": "Live Collected Billionaire Hit",
					"market": "overseas",
					"region": "北美",
					"language": "英语",
					"chartTypes": ["overseas", "rising", "new_release"],
					"platform": "ReelShort",
					"businessModel": "付费IAP",
					"productionType": "海外本土剧",
					"episodes": 65,
					"avgEpisodeSec": 84,
					"paywallEpisode": 10,
					"theme": "复仇爽剧",
					"producer": "LiveTest Studio",
					"publisher": "ReelShort",
					"heatScore": 955.5,
					"growthPct": 68.4,
					"viewsDelta": 22000000
				}]
			}`))
		case "/apple-rss.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"feed": {
					"title": "Top Songs",
					"results": [
						{
							"id": "99001122",
							"name": "Dark Shadow Battle Anthem",
							"artistName": "Test Global Artist",
							"url": "https://music.apple.com/us/song/99001122",
							"genres": [{"name": "Electronic"}, {"name": "Dance"}]
						}
					]
				}
			}`))
		case "/broken":
			http.Error(w, "upstream service unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 11, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))
	svc, err := NewService(
		dir,
		WithNowFunc(func() time.Time { return fixedNow }),
		withDisablePublicFeeds(),
		withAllowPrivateSources(),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	cfg := svc.Scheduler().Config()
	cfg.EnablePublicFeeds = false
	cfg.CustomSources = []ExternalSource{
		{ID: "src_live_drama", Name: "实时短剧 JSON 源", URL: mockSrv.URL + "/dramas.json", Kind: "drama", Market: MarketOverseas, Format: "json", Enabled: true},
		{ID: "src_live_apple", Name: "Apple RSS 模拟源", URL: mockSrv.URL + "/apple-rss.json", Kind: "music", Market: MarketOverseas, Format: "json", Enabled: true},
		{ID: "src_broken", Name: "离线故障源", URL: mockSrv.URL + "/broken", Kind: "drama", Market: MarketDomestic, Format: "json", Enabled: true},
	}
	if _, _, err := svc.UpdateSchedulerConfig(cfg); err != nil {
		t.Fatalf("UpdateSchedulerConfig failed: %v", err)
	}

	runLog, state, err := svc.RunCollectionNow(context.Background(), "manual")
	if err != nil {
		t.Fatalf("RunCollectionNow should succeed with partial degradation, got error: %v", err)
	}
	if !runLog.Success || !runLog.PartialFailure {
		t.Fatalf("expected Success=true and PartialFailure=true, got %+v", runLog)
	}
	if runLog.LiveItemsMerged != 2 {
		t.Fatalf("expected 2 live items merged (1 drama + 1 music), got %d", runLog.LiveItemsMerged)
	}
	if !state.TodayCompleted || state.LastSuccessDate != "2026-12-05" {
		t.Fatalf("expected TodayCompleted=true for 2026-12-05, got %+v", state)
	}

	// Check individual source statuses
	var sawBrokenFail, sawDramaOK, sawMusicOK bool
	for _, s := range runLog.Sources {
		switch s.SourceID {
		case "src_broken":
			if !s.OK && s.Error != "" {
				sawBrokenFail = true
			}
		case "src_live_drama":
			if s.OK && s.ItemsCount == 1 {
				sawDramaOK = true
			}
		case "src_live_apple":
			if s.OK && s.ItemsCount == 1 {
				sawMusicOK = true
			}
		}
	}
	if !sawBrokenFail || !sawDramaOK || !sawMusicOK {
		t.Fatalf("unexpected source statuses: %+v", runLog.Sources)
	}

	// Verify live collected drama and music are queryable immediately
	dramaRes := svc.QueryCharts(DramaQuery{Chart: ChartOverseas, Period: PeriodDaily, Search: "实测海外实时采集爆款剧"})
	if dramaRes.Total != 1 || dramaRes.Items[0].ID != "live_os_999" {
		t.Fatalf("live collected drama not found in daily overseas chart: %+v", dramaRes.Items)
	}
	musicRes := svc.QueryMusic(MusicQuery{Period: PeriodDaily, Market: MarketOverseas, Search: "Dark Shadow Battle Anthem"})
	if musicRes.Total != 1 || musicRes.Items[0].MoodCategory != MoodReverseEpic {
		t.Fatalf("live collected Apple RSS track not found or misclassified: %+v", musicRes.Items)
	}
}

func TestSSRFProtectionOnCustomSources(t *testing.T) {
	unsafeURLs := []string{
		"http://127.0.0.1:8080/feed.json",
		"http://localhost/feed.json",
		"http://sub.localhost/feed.json",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal.json",
		"http://192.168.1.50/data.csv",
		"http://172.16.0.10/data.json",
		"http://100.64.0.1/cgnat.json",
		"http://[::1]:9000/feed.json",
		"http://0.0.0.0/feed.json",
		"http://metadata.google.internal/computeMetadata/v1/",
		"file:///etc/passwd",
		"ftp://example.com/feed.csv",
		"http://user:pass@example.com/feed.json",
	}

	dir := t.TempDir()
	svc, err := NewService(dir, withDisablePublicFeeds())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	for _, u := range unsafeURLs {
		if err := ValidateSourceURL(u); !errors.Is(err, ErrUnsafeSourceURL) {
			t.Errorf("ValidateSourceURL(%q) = %v, want ErrUnsafeSourceURL", u, err)
		}
		cfg := svc.Scheduler().Config()
		cfg.CustomSources = []ExternalSource{
			{ID: "bad", Name: "Bad", URL: u, Kind: "drama", Market: MarketAll, Format: "json", Enabled: true},
		}
		if _, _, err := svc.UpdateSchedulerConfig(cfg); !errors.Is(err, ErrUnsafeSourceURL) {
			t.Errorf("UpdateSchedulerConfig allowed unsafe URL %q: err=%v", u, err)
		}
	}

	// Public HTTPS URL should pass URL validation cleanly
	if err := ValidateSourceURL("https://rss.applemarketingtools.com/api/v2/us/music/most-played/10/songs.json"); err != nil {
		t.Errorf("expected public Apple RSS URL to pass validation, got: %v", err)
	}
}

func TestHTTPHandlersAuthImportAndCSVFormulaInjectionDefense(t *testing.T) {
	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 14, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))

	authGuard := func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
		if r.Header.Get("X-Admin-Token") == "valid-token" {
			return "admin_1", "admin", true
		}
		return "", "", false
	}

	svc, err := NewService(
		dir,
		WithNowFunc(func() time.Time { return fixedNow }),
		WithWriteAuthGuard(authGuard),
		withDisablePublicFeeds(),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Public GET endpoints work WITHOUT auth token and never mention "6.0"
	for _, path := range []string{
		"/api/v1/drama-intel/dashboard?period=weekly&market=all",
		"/api/v1/drama-intel/charts?chart=overseas&period=daily&limit=5",
		"/api/v1/drama-intel/music?period=monthly&mood=reverse_epic&commercialOnly=true",
		"/api/v1/drama-intel/companies?period=weekly&market=domestic",
		"/api/v1/drama-intel/scheduler/status",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		bodyStr := rec.Body.String()
		if strings.Contains(bodyStr, "6.0") {
			t.Fatalf("GET %s response unexpectedly contains '6.0'", path)
		}
		if !strings.Contains(bodyStr, BrandName) {
			t.Fatalf("GET %s response missing brand %q", path, BrandName)
		}
	}

	// 2. Write endpoints require auth token (401 without token)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/drama-intel/scheduler/run-now", `{}`},
		{http.MethodPut, "/api/v1/drama-intel/scheduler/config", `{"enabled":true,"runHour":7,"runMinute":30}`},
		{http.MethodPost, "/api/v1/drama-intel/import", `{"kind":"drama","dramas":[]}`},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token expected 401, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// 3. PUT /scheduler/config rejects SSRF URL over HTTP with 400
	ssrfBody := `{"enabled":true,"runHour":6,"runMinute":15,"timezone":"Asia/Shanghai","autoCatchUp":true,"enablePublicFeeds":false,"customSources":[{"name":"Evil","url":"http://127.0.0.1:9000/x","kind":"drama","market":"all","format":"json","enabled":true}]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/drama-intel/scheduler/config", strings.NewReader(ssrfBody))
	req.Header.Set("X-Admin-Token", "valid-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT SSRF config expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 4. POST /scheduler/run-now succeeds with token
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/drama-intel/scheduler/run-now", strings.NewReader(`{"trigger":"manual"}`))
	req.Header.Set("X-Admin-Token", "valid-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST run-now expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. POST /import with formula-injection payloads (drama JSON + music CSV)
	maliciousDramas := ImportRequest{
		Kind: "drama",
		Dramas: []DramaItem{
			{
				ID:            "inj_d1",
				Title:         `=CMD|' /C calc'!A0`,
				OriginalTitle: `+SUM(1,2)`,
				Market:        MarketOverseas,
				Platform:      `-ReelShort`,
				Theme:         `@HYPERLINK("http://evil")`,
				Producer:      "\t=1+1",
				Publisher:     "  =2+2",
				Episodes:      70,
				AvgEpisodeSec: 90,
				HeatScore:     999.9,
				ChartTypes:    []ChartType{ChartOverseas},
			},
		},
	}
	payloadBytes, _ := json.Marshal(maliciousDramas)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/drama-intel/import", bytes.NewReader(payloadBytes))
	req.Header.Set("X-Admin-Token", "valid-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST import drama expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var impRes ImportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &impRes); err != nil || !impRes.OK || impRes.Imported != 1 {
		t.Fatalf("unexpected drama import result: %s", rec.Body.String())
	}

	// Import malicious music via text/csv
	musicCSV := "歌曲名,歌手,市场,来源平台,情绪分类,卡点建议,BPM,时长(秒),商用免版权,热力值(万),关联短剧\n" +
		"\"=HYPERLINK(\"\"http://evil\"\")\",\"+Artist\",domestic,剪映热门配乐,reverse_epic,\"-drop at 0:10\",130,120,是,888.8,\"@EvilDrama\"\n"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/drama-intel/import?kind=music", strings.NewReader(musicCSV))
	req.Header.Set("Content-Type", "text/csv; charset=utf-8")
	req.Header.Set("X-Admin-Token", "valid-token")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST import music CSV expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 6. Export drama CSV and verify EVERY formula injection payload is neutralized with leading apostrophe
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/drama-intel/export?kind=drama&period=daily&format=csv&search=CMD", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET export drama CSV expected 200, got %d", rec.Code)
	}
	csvText := strings.TrimPrefix(rec.Body.String(), "\uFEFF")
	if strings.Contains(csvText, "6.0") {
		t.Fatalf("exported drama CSV must not contain '6.0'")
	}
	if !strings.Contains(csvText, BrandName) {
		t.Fatalf("exported drama CSV missing brand %q", BrandName)
	}
	rows, err := csv.NewReader(strings.NewReader(csvText)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("failed to parse exported drama CSV: err=%v rows=%d", err, len(rows))
	}
	row := rows[1]
	// Columns: 4=Title, 5=OriginalTitle, 10=Platform, 18=Theme, 20=Producer, 21=Publisher
	for _, idx := range []int{4, 5, 10, 18, 20, 21} {
		cell := row[idx]
		if !strings.HasPrefix(cell, "'") {
			t.Errorf("drama CSV cell[%d]=%q was NOT escaped against formula injection!", idx, cell)
		}
	}

	// 7. Export music CSV and verify formula neutralization
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/drama-intel/export?kind=music&period=daily&format=csv&search=HYPERLINK", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET export music CSV expected 200, got %d", rec.Code)
	}
	musicCSVText := strings.TrimPrefix(rec.Body.String(), "\uFEFF")
	if strings.Contains(musicCSVText, "6.0") {
		t.Fatalf("exported music CSV must not contain '6.0'")
	}
	mRows, err := csv.NewReader(strings.NewReader(musicCSVText)).ReadAll()
	if err != nil || len(mRows) < 2 {
		t.Fatalf("failed to parse exported music CSV: err=%v rows=%d", err, len(mRows))
	}
	// Columns: 4=Title, 5=Artist, 11=DropHookHint, 18=LinkedDramas
	for _, idx := range []int{4, 5, 11, 18} {
		cell := mRows[1][idx]
		if !strings.HasPrefix(cell, "'") {
			t.Errorf("music CSV cell[%d]=%q was NOT escaped against formula injection!", idx, cell)
		}
	}

	// 8. Export JSON verification
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/drama-intel/export?kind=drama&period=weekly&format=json", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET export JSON expected 200, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "6.0") || !strings.Contains(rec.Body.String(), BrandName) {
		t.Fatalf("exported JSON brand check failed")
	}
}

func TestCustomRSSCSVAndConcurrentRunReentrancyGuard(t *testing.T) {
	slowRelease := make(chan struct{})
	slowEntered := make(chan struct{}, 1)

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Drama RSS</title>
<item><title>RSS实时短剧：归来逆袭</title><link>https://example.com/drama/1</link><description>高燃复仇短剧</description></item>
</channel></rss>`))
		case "/music.csv":
			w.Header().Set("Content-Type", "text/csv")
			_, _ = w.Write([]byte("歌曲名,歌手,市场,来源平台,情绪分类,BPM,商用免版权,热力值(万)\nCSV爆款配乐,测试音乐人,domestic,曲多多短剧库,suspense_twist,104,是,520.5\n"))
		case "/itunes-legacy.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"feed":{"entry":[{"im:name":{"label":"Tears in Rain Ballad"},"im:artist":{"label":"Jane Doe"},"category":{"attributes":{"label":"Ballad"}},"id":{"label":"https://music.apple.com/song/123"}}]}}`))
		case "/slow":
			select {
			case slowEntered <- struct{}{}:
			default:
			}
			<-slowRelease
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"dramas":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	dir := t.TempDir()
	fixedNow := time.Date(2026, 12, 5, 16, 0, 0, 0, loadLocationSafe("Asia/Shanghai"))
	svc, err := NewService(
		dir,
		WithNowFunc(func() time.Time { return fixedNow }),
		withDisablePublicFeeds(),
		withAllowPrivateSources(),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Test RSS XML + CSV + iTunes Legacy JSON collection
	cfg := svc.Scheduler().Config()
	cfg.CustomSources = []ExternalSource{
		{ID: "rss_drama", Name: "RSS短剧源", URL: mockSrv.URL + "/feed.xml", Kind: "drama", Market: MarketDomestic, Format: "rss", Enabled: true},
		{ID: "csv_music", Name: "CSV音乐源", URL: mockSrv.URL + "/music.csv", Kind: "music", Market: MarketDomestic, Format: "csv", Enabled: true},
		{ID: "itunes_legacy", Name: "iTunes传统RSS", URL: mockSrv.URL + "/itunes-legacy.json", Kind: "music", Market: MarketOverseas, Format: "json", Enabled: true},
	}
	if _, _, err := svc.UpdateSchedulerConfig(cfg); err != nil {
		t.Fatalf("UpdateSchedulerConfig failed: %v", err)
	}
	runLog, _, err := svc.RunCollectionNow(context.Background(), "manual")
	if err != nil || !runLog.Success || runLog.PartialFailure {
		t.Fatalf("expected clean RSS+CSV+iTunes run, got err=%v log=%+v", err, runLog)
	}
	if runLog.LiveItemsMerged != 3 {
		t.Fatalf("expected 3 merged live items (RSS+CSV+iTunes), got %d", runLog.LiveItemsMerged)
	}
	if r := svc.QueryCharts(DramaQuery{Search: "RSS实时短剧：归来逆袭"}); r.Total != 1 {
		t.Fatalf("RSS drama not merged: total=%d", r.Total)
	}
	if r := svc.QueryMusic(MusicQuery{Search: "CSV爆款配乐", CommercialOnly: true}); r.Total != 1 {
		t.Fatalf("CSV music not merged: total=%d", r.Total)
	}
	if r := svc.QueryMusic(MusicQuery{Search: "Tears in Rain Ballad", Mood: MoodEmotionalTear}); r.Total != 1 {
		t.Fatalf("iTunes legacy music not merged or mood misclassified: total=%d", r.Total)
	}

	// 2. Test concurrent RunNow re-entrancy mutex (returns ErrRunInProgress / HTTP 409)
	cfg.CustomSources = []ExternalSource{
		{ID: "slow_src", Name: "慢速源", URL: mockSrv.URL + "/slow", Kind: "drama", Market: MarketDomestic, Format: "json", Enabled: true},
	}
	if _, _, err := svc.UpdateSchedulerConfig(cfg); err != nil {
		t.Fatalf("UpdateSchedulerConfig slow failed: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, _ = svc.RunCollectionNow(context.Background(), "manual")
	}()

	select {
	case <-slowEntered:
	case <-time.After(2 * time.Second):
		t.Fatalf("slow collection did not start in time")
	}

	_, _, errConcurrent := svc.RunCollectionNow(context.Background(), "manual")
	if !errors.Is(errConcurrent, ErrRunInProgress) {
		t.Fatalf("expected ErrRunInProgress on overlapping run, got %v", errConcurrent)
	}

	// Verify HTTP handler maps ErrRunInProgress to 409 Conflict
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/drama-intel/scheduler/run-now", strings.NewReader(`{}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected HTTP 409 Conflict during concurrent run, got %d body=%s", rec.Code, rec.Body.String())
	}

	close(slowRelease)
	wg.Wait()
}
