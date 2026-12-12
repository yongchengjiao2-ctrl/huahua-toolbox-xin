package dramaintel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// AuthGuardFunc protects write/config/collection/import endpoints when configured by the router layer.
type AuthGuardFunc func(w http.ResponseWriter, r *http.Request) (userID string, role string, ok bool)

// RouteOptions configures optional auth guards when mounting HTTP routes.
type RouteOptions struct {
	RequireWriteAuth AuthGuardFunc
	RequireReadAuth  AuthGuardFunc
}

// ServiceOption customizes Service creation.
type ServiceOption func(*serviceOptions)

type serviceOptions struct {
	nowFn              func() time.Time
	tickInterval       time.Duration
	writeAuthGuard     AuthGuardFunc
	readAuthGuard      AuthGuardFunc
	disablePublicFeeds bool
	allowPrivateSrc    bool
}

// WithNowFunc overrides the wall-clock provider (useful for deterministic scheduling tests).
func WithNowFunc(fn func() time.Time) ServiceOption {
	return func(o *serviceOptions) {
		if fn != nil {
			o.nowFn = fn
		}
	}
}

// WithTickInterval overrides the scheduler check interval.
func WithTickInterval(d time.Duration) ServiceOption {
	return func(o *serviceOptions) {
		if d > 0 {
			o.tickInterval = d
		}
	}
}

// WithWriteAuthGuard installs an authentication callback on mutating/collection/config/import endpoints.
func WithWriteAuthGuard(fn AuthGuardFunc) ServiceOption {
	return func(o *serviceOptions) {
		o.writeAuthGuard = fn
	}
}

// WithReadAuthGuard optionally installs an authentication callback on read endpoints (default: public read).
func WithReadAuthGuard(fn AuthGuardFunc) ServiceOption {
	return func(o *serviceOptions) {
		o.readAuthGuard = fn
	}
}

// Service is the main backend facade for domestic & overseas short drama intelligence,
// viral short drama music discovery, rolling daily/weekly/monthly analytics, and daily scheduled collection.
type Service struct {
	dataDir      string
	intelDir     string
	snapshotsDir string
	nowFn        func() time.Time

	mu          sync.RWMutex
	snapshots   map[string]DailySnapshot
	sortedDates []string

	collector *LiveCollector
	scheduler *DailyScheduler

	authMu         sync.RWMutex
	writeAuthGuard AuthGuardFunc
	readAuthGuard  AuthGuardFunc
}

// NewService initializes persistent storage under <dataDir>/drama_intel, seeds 30 days of
// DataEye 「剧查查」-aligned historical snapshots on first run, and initializes DailyScheduler.
func NewService(dataDir string, opts ...ServiceOption) (*Service, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("%w: dataDir 不能为空", ErrInvalidInput)
	}
	var cfg serviceOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.nowFn == nil {
		cfg.nowFn = time.Now
	}

	intelDir := filepath.Join(dataDir, "drama_intel")
	snapshotsDir := filepath.Join(intelDir, "snapshots")
	if err := os.MkdirAll(snapshotsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create drama_intel directories: %w", err)
	}

	collector := NewLiveCollector()
	if cfg.allowPrivateSrc {
		collector.allowPrivateForTest = true
		collector.httpClient = collector.buildHTTPClient(true)
	}

	svc := &Service{
		dataDir:        dataDir,
		intelDir:       intelDir,
		snapshotsDir:   snapshotsDir,
		nowFn:          cfg.nowFn,
		snapshots:      make(map[string]DailySnapshot),
		collector:      collector,
		writeAuthGuard: cfg.writeAuthGuard,
		readAuthGuard:  cfg.readAuthGuard,
	}

	if err := svc.loadSnapshotsFromDisk(); err != nil {
		return nil, err
	}
	if len(svc.sortedDates) == 0 {
		// Seed 30 days of historical baseline ending yesterday (Asia/Shanghai),
		// leaving today's scheduled task cleanly pending for AutoCatchUp or RunNow.
		loc := loadLocationSafe("Asia/Shanghai")
		yesterday := svc.nowFn().In(loc).AddDate(0, 0, -1)
		baseline := generateBaselineSnapshots(yesterday, 30)
		for _, snap := range baseline {
			if err := svc.saveSnapshot(snap); err != nil {
				return nil, fmt.Errorf("seed baseline snapshot %s: %w", snap.Date, err)
			}
		}
	}

	sched, err := newDailyScheduler(
		intelDir,
		collector,
		svc.latestSnapshotCopy,
		svc.saveSnapshot,
		svc.nowFn,
		cfg.tickInterval,
	)
	if err != nil {
		return nil, err
	}
	if cfg.disablePublicFeeds {
		c := sched.Config()
		c.EnablePublicFeeds = false
		_, _, _ = sched.UpdateConfig(c)
	}
	svc.scheduler = sched
	return svc, nil
}

// SetWriteAuthGuard updates the write-endpoint auth guard callback dynamically.
func (s *Service) SetWriteAuthGuard(fn AuthGuardFunc) {
	s.authMu.Lock()
	s.writeAuthGuard = fn
	s.authMu.Unlock()
}

// Scheduler returns the underlying DailyScheduler instance.
func (s *Service) Scheduler() *DailyScheduler {
	return s.scheduler
}

// StartScheduler starts the background daily forced collection scheduler (with startup AutoCatchUp).
func (s *Service) StartScheduler(ctx context.Context) {
	if s.scheduler != nil {
		s.scheduler.Start(ctx)
	}
}

// StopScheduler stops the background daily scheduler gracefully.
func (s *Service) StopScheduler() {
	if s.scheduler != nil {
		s.scheduler.Stop()
	}
}

func (s *Service) snapshotPath(dateStr string) string {
	return filepath.Join(s.snapshotsDir, dateStr+".json")
}

func (s *Service) loadSnapshotsFromDisk() error {
	entries, err := os.ReadDir(s.snapshotsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read snapshots dir: %w", err)
	}

	loaded := make(map[string]DailySnapshot)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.snapshotsDir, entry.Name()))
		if err != nil {
			continue
		}
		var snap DailySnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			continue
		}
		if snap.Date == "" {
			snap.Date = strings.TrimSuffix(entry.Name(), ".json")
		}
		if _, err := time.Parse("2006-01-02", snap.Date); err != nil {
			continue
		}
		for i := range snap.Dramas {
			NormalizeDramaItem(&snap.Dramas[i])
		}
		for i := range snap.Music {
			NormalizeMusicItem(&snap.Music[i])
		}
		loaded[snap.Date] = snap
	}

	dates := make([]string, 0, len(loaded))
	for d := range loaded {
		dates = append(dates, d)
	}
	sort.Strings(dates)

	s.mu.Lock()
	s.snapshots = loaded
	s.sortedDates = dates
	s.mu.Unlock()
	return nil
}

func (s *Service) saveSnapshot(snap DailySnapshot) error {
	if _, err := time.Parse("2006-01-02", snap.Date); err != nil {
		return fmt.Errorf("%w: 快照日期格式非法 %q", ErrInvalidInput, snap.Date)
	}
	if err := writeJSONAtomic(s.snapshotPath(snap.Date), snap); err != nil {
		return err
	}
	s.mu.Lock()
	s.snapshots[snap.Date] = snap
	s.rebuildSortedDatesLocked()
	s.mu.Unlock()
	return nil
}

func (s *Service) rebuildSortedDatesLocked() {
	dates := make([]string, 0, len(s.snapshots))
	for d := range s.snapshots {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	s.sortedDates = dates
}

func (s *Service) sortedSnapshotsCopy() []DailySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]DailySnapshot, 0, len(s.sortedDates))
	for _, d := range s.sortedDates {
		if snap, ok := s.snapshots[d]; ok {
			out = append(out, snap)
		}
	}
	return out
}

func (s *Service) latestSnapshotCopy() *DailySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.sortedDates) == 0 {
		return nil
	}
	latestDate := s.sortedDates[len(s.sortedDates)-1]
	snap, ok := s.snapshots[latestDate]
	if !ok {
		return nil
	}
	cp := DailySnapshot{
		Date:        snap.Date,
		GeneratedAt: snap.GeneratedAt,
		Trigger:     snap.Trigger,
		Dramas:      make([]DramaItem, len(snap.Dramas)),
		Music:       make([]MusicItem, len(snap.Music)),
	}
	for i, d := range snap.Dramas {
		cp.Dramas[i] = cloneDrama(d)
	}
	for i, m := range snap.Music {
		cp.Music[i] = cloneMusic(m)
	}
	return &cp
}

// SnapshotDates returns all persisted snapshot dates sorted ascending.
func (s *Service) SnapshotDates() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.sortedDates...)
}

// Dashboard builds the full daily/weekly/monthly DataDirectionReport.
func (s *Service) Dashboard(period Period, market string, anchorDate string) DataDirectionReport {
	period = NormalizePeriod(string(period))
	market = NormalizeMarket(market)
	win := resolveSnapshotWindow(s.sortedSnapshotsCopy(), period, strings.TrimSpace(anchorDate))
	return BuildDataDirectionReport(win, period, market, s.scheduler.Brief())
}

// QueryCharts returns DataEye 「剧查查」-aligned chart items with multi-dimensional filters & facets.
func (s *Service) QueryCharts(q DramaQuery) ChartsResponse {
	q.Period = NormalizePeriod(string(q.Period))
	q.Chart = NormalizeChartType(string(q.Chart))
	q.Market = NormalizeMarket(q.Market)

	win := resolveSnapshotWindow(s.sortedSnapshotsCopy(), q.Period, strings.TrimSpace(q.Date))
	allDramas := aggregateDramas(win, q.Period)
	filtered := FilterAndSortDramas(allDramas, q)

	return ChartsResponse{
		OK:            true,
		Brand:         BrandName,
		Chart:         q.Chart,
		ChartName:     ChartName(q.Chart),
		Period:        q.Period,
		PeriodLabel:   PeriodLabel(q.Period),
		Market:        q.Market,
		StartDate:     win.StartDate,
		EndDate:       win.EndDate,
		SnapshotDays:  win.SnapshotDays,
		Total:         len(filtered),
		AllTotal:      len(allDramas),
		Items:         filtered,
		ChartTabs:     buildChartSummaries(allDramas),
		FilterOptions: buildDramaFilterOptions(allDramas),
	}
}

// QueryMusic returns domestic & overseas viral short drama BGM rankings and mood stats.
func (s *Service) QueryMusic(q MusicQuery) MusicResponse {
	q.Period = NormalizePeriod(string(q.Period))
	q.Market = NormalizeMarket(q.Market)

	win := resolveSnapshotWindow(s.sortedSnapshotsCopy(), q.Period, strings.TrimSpace(q.Date))
	allMusic := aggregateMusic(win, q.Period)
	if q.RealOnly {
		allMusic = libraryMusic(allMusic)
		q.SortBy = "rank"
		q.SortDir = ""
	}
	filtered := FilterAndSortMusic(allMusic, q)

	return MusicResponse{
		OK:            true,
		Brand:         BrandName,
		Period:        q.Period,
		PeriodLabel:   PeriodLabel(q.Period),
		Market:        q.Market,
		StartDate:     win.StartDate,
		EndDate:       win.EndDate,
		SnapshotDays:  win.SnapshotDays,
		Total:         len(filtered),
		AllTotal:      len(allMusic),
		Items:         filtered,
		MoodStats:     buildMusicMoodStats(allMusic),
		FilterOptions: buildMusicFilterOptions(allMusic),
	}
}

// QueryCompanies returns producer/publisher company library statistics.
func (s *Service) QueryCompanies(q CompanyQuery) CompaniesResponse {
	q.Period = NormalizePeriod(string(q.Period))
	q.Market = NormalizeMarket(q.Market)

	win := resolveSnapshotWindow(s.sortedSnapshotsCopy(), q.Period, strings.TrimSpace(q.Date))
	allDramas := aggregateDramas(win, q.Period)
	items := BuildCompanyRanking(allDramas, q)

	return CompaniesResponse{
		OK:           true,
		Brand:        BrandName,
		Period:       q.Period,
		PeriodLabel:  PeriodLabel(q.Period),
		Market:       q.Market,
		StartDate:    win.StartDate,
		EndDate:      win.EndDate,
		SnapshotDays: win.SnapshotDays,
		Total:        len(items),
		Items:        items,
	}
}

// SchedulerStatus returns the complete scheduler config, state, and persisted snapshot catalog.
func (s *Service) SchedulerStatus() SchedulerStatusResponse {
	dates := s.SnapshotDates()
	return SchedulerStatusResponse{
		OK:            true,
		Brand:         BrandName,
		Config:        s.scheduler.Config(),
		State:         s.scheduler.State(),
		SnapshotCount: len(dates),
		SnapshotDates: dates,
	}
}

// RunCollectionNow manually triggers an immediate full collection run.
func (s *Service) RunCollectionNow(ctx context.Context, trigger string) (SchedulerRunLog, SchedulerState, error) {
	runLog, err := s.scheduler.RunNow(ctx, trigger)
	return runLog, s.scheduler.State(), err
}

// UpdateSchedulerConfig validates and persists scheduler config changes.
func (s *Service) UpdateSchedulerConfig(cfg SchedulerConfig) (SchedulerConfig, SchedulerState, error) {
	return s.scheduler.UpdateConfig(cfg)
}

// ImportData imports external DataEye/剧查查 or custom JSON/CSV drama or music items into a snapshot.
func (s *Service) ImportData(req ImportRequest) (ImportResult, error) {
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		if len(req.Music) > 0 && len(req.Dramas) == 0 {
			kind = "music"
		} else {
			kind = "drama"
		}
	}
	if kind != "drama" && kind != "music" {
		return ImportResult{}, fmt.Errorf("%w: kind 仅支持 drama 或 music", ErrInvalidInput)
	}

	targetDate := strings.TrimSpace(req.Date)
	if targetDate != "" {
		if _, err := time.Parse("2006-01-02", targetDate); err != nil {
			return ImportResult{}, fmt.Errorf("%w: date 格式必须为 YYYY-MM-DD", ErrInvalidInput)
		}
	} else {
		dates := s.SnapshotDates()
		if len(dates) > 0 {
			targetDate = dates[len(dates)-1]
		} else {
			targetDate = s.nowFn().In(loadLocationSafe("Asia/Shanghai")).Format("2006-01-02")
		}
	}

	format := strings.ToLower(strings.TrimSpace(req.Format))
	var (
		inDramas []DramaItem
		inMusic  []MusicItem
		parseErr []string
	)

	if kind == "drama" {
		if len(req.Dramas) > 0 {
			inDramas = append(inDramas, req.Dramas...)
		}
		if strings.TrimSpace(req.Content) != "" {
			if format == "csv" || (format == "" && !strings.HasPrefix(strings.TrimSpace(req.Content), "{") && !strings.HasPrefix(strings.TrimSpace(req.Content), "[")) {
				parsed, errs, err := ParseDramasCSV(req.Content, "外部导入", targetDate)
				if err != nil {
					return ImportResult{}, err
				}
				inDramas = append(inDramas, parsed...)
				parseErr = append(parseErr, errs...)
			} else {
				dList, _, err := parseCustomJSONFeed([]byte(req.Content), "drama", MarketAll, "外部导入", "", targetDate)
				if err != nil {
					return ImportResult{}, fmt.Errorf("%w: JSON 导入解析失败: %v", ErrInvalidInput, err)
				}
				inDramas = append(inDramas, dList...)
			}
		}
		if len(inDramas) == 0 {
			return ImportResult{}, fmt.Errorf("%w: 未检测到有效短剧数据", ErrInvalidInput)
		}
	} else {
		if len(req.Music) > 0 {
			inMusic = append(inMusic, req.Music...)
		}
		if strings.TrimSpace(req.Content) != "" {
			if format == "csv" || (format == "" && !strings.HasPrefix(strings.TrimSpace(req.Content), "{") && !strings.HasPrefix(strings.TrimSpace(req.Content), "[")) {
				parsed, errs, err := ParseMusicCSV(req.Content, "外部导入", targetDate)
				if err != nil {
					return ImportResult{}, err
				}
				inMusic = append(inMusic, parsed...)
				parseErr = append(parseErr, errs...)
			} else {
				_, mList, err := parseCustomJSONFeed([]byte(req.Content), "music", MarketAll, "外部导入", "", targetDate)
				if err != nil {
					return ImportResult{}, fmt.Errorf("%w: JSON 导入解析失败: %v", ErrInvalidInput, err)
				}
				inMusic = append(inMusic, mList...)
			}
		}
		if len(inMusic) == 0 {
			return ImportResult{}, fmt.Errorf("%w: 未检测到有效音乐数据", ErrInvalidInput)
		}
	}

	// Load existing snapshot for targetDate or start fresh from latest snapshot structure
	s.mu.RLock()
	snap, exists := s.snapshots[targetDate]
	s.mu.RUnlock()
	if !exists {
		if latest := s.latestSnapshotCopy(); latest != nil {
			snap = *latest
			snap.Date = targetDate
		} else {
			snap = DailySnapshot{Date: targetDate}
		}
	} else {
		snap.Dramas = append([]DramaItem(nil), snap.Dramas...)
		snap.Music = append([]MusicItem(nil), snap.Music...)
	}
	snap.GeneratedAt = s.nowFn().Format(time.RFC3339)
	if snap.Trigger == "" {
		snap.Trigger = "import"
	}

	imported, updated, skipped := 0, 0, 0
	if kind == "drama" {
		idxByID := make(map[string]int, len(snap.Dramas))
		for i, d := range snap.Dramas {
			idxByID[d.ID] = i
		}
		for _, item := range inDramas {
			if strings.TrimSpace(item.Title) == "" && strings.TrimSpace(item.OriginalTitle) == "" {
				skipped++
				continue
			}
			if item.Title == "" {
				item.Title = item.OriginalTitle
			}
			item.SnapshotDate = targetDate
			if item.ReleaseDate == "" {
				item.ReleaseDate = targetDate
			}
			if item.SourceName == "" {
				item.SourceName = "外部导入"
			}
			NormalizeDramaItem(&item)
			if pos, ok := idxByID[item.ID]; ok {
				snap.Dramas[pos] = item
				updated++
			} else {
				idxByID[item.ID] = len(snap.Dramas)
				snap.Dramas = append(snap.Dramas, item)
				imported++
			}
		}
		sort.SliceStable(snap.Dramas, func(i, j int) bool {
			if snap.Dramas[i].HeatScore != snap.Dramas[j].HeatScore {
				return snap.Dramas[i].HeatScore > snap.Dramas[j].HeatScore
			}
			return snap.Dramas[i].ID < snap.Dramas[j].ID
		})
		for i := range snap.Dramas {
			snap.Dramas[i].Rank = i + 1
		}
	} else {
		idxByID := make(map[string]int, len(snap.Music))
		for i, m := range snap.Music {
			idxByID[m.ID] = i
		}
		for _, item := range inMusic {
			if strings.TrimSpace(item.Title) == "" {
				skipped++
				continue
			}
			item.SnapshotDate = targetDate
			if item.SourceName == "" {
				item.SourceName = "外部导入"
			}
			NormalizeMusicItem(&item)
			if pos, ok := idxByID[item.ID]; ok {
				snap.Music[pos] = item
				updated++
			} else {
				idxByID[item.ID] = len(snap.Music)
				snap.Music = append(snap.Music, item)
				imported++
			}
		}
		sort.SliceStable(snap.Music, func(i, j int) bool {
			if snap.Music[i].HeatScore != snap.Music[j].HeatScore {
				return snap.Music[i].HeatScore > snap.Music[j].HeatScore
			}
			return snap.Music[i].ID < snap.Music[j].ID
		})
		for i := range snap.Music {
			snap.Music[i].Rank = i + 1
		}
	}

	if err := s.saveSnapshot(snap); err != nil {
		return ImportResult{}, err
	}

	totalInSnap := len(snap.Dramas)
	if kind == "music" {
		totalInSnap = len(snap.Music)
	}
	return ImportResult{
		OK:              true,
		Kind:            kind,
		SnapshotDate:    targetDate,
		Imported:        imported,
		Updated:         updated,
		Skipped:         skipped + len(parseErr),
		TotalInSnapshot: totalInSnap,
		Errors:          parseErr,
	}, nil
}

// ExportData exports filtered drama or music intelligence as sanitized CSV or structured JSON.
func (s *Service) ExportData(kind string, period Period, format string, dramaQ DramaQuery, musicQ MusicQuery) ([]byte, string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = "drama"
	}
	if kind != "drama" && kind != "music" {
		return nil, "", "", fmt.Errorf("%w: kind 仅支持 drama 或 music", ErrInvalidInput)
	}
	period = NormalizePeriod(string(period))
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		return nil, "", "", fmt.Errorf("%w: format 仅支持 csv 或 json", ErrInvalidInput)
	}

	dateTag := s.nowFn().In(loadLocationSafe("Asia/Shanghai")).Format("20060102")
	if kind == "music" {
		musicQ.Period = period
		resp := s.QueryMusic(musicQ)
		if format == "json" {
			b, err := ExportJSON("music", period, resp.Market, resp.Items, resp.Total)
			return b, "application/json; charset=utf-8", fmt.Sprintf("huahua-toolbox-music-%s-%s.json", period, dateTag), err
		}
		b, err := ExportMusicCSV(resp.Items, period)
		return b, "text/csv; charset=utf-8", fmt.Sprintf("huahua-toolbox-music-%s-%s.csv", period, dateTag), err
	}

	dramaQ.Period = period
	resp := s.QueryCharts(dramaQ)
	if format == "json" {
		b, err := ExportJSON("drama", period, resp.Market, resp.Items, resp.Total)
		return b, "application/json; charset=utf-8", fmt.Sprintf("huahua-toolbox-drama-%s-%s.json", period, dateTag), err
	}
	b, err := ExportDramasCSV(resp.Items, period)
	return b, "text/csv; charset=utf-8", fmt.Sprintf("huahua-toolbox-drama-%s-%s.csv", period, dateTag), err
}
