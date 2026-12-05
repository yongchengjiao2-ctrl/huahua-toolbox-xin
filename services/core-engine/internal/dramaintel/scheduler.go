package dramaintel

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

const (
	maxRecentRuns           = 60
	defaultSchedulerTick    = 20 * time.Second
	defaultRunTimeout       = 30 * time.Second
	schedulerConfigFilename = "scheduler_config.json"
	schedulerStateFilename  = "scheduler_state.json"
)

// DefaultSchedulerConfig returns the production daily forced schedule (06:00 Asia/Shanghai + AutoCatchUp).
func DefaultSchedulerConfig() SchedulerConfig {
	return SchedulerConfig{
		Enabled:           true,
		RunHour:           6,
		RunMinute:         0,
		Timezone:          "Asia/Shanghai",
		AutoCatchUp:       true,
		EnablePublicFeeds: true,
		CustomSources:     []ExternalSource{},
	}
}

// DailyScheduler manages mandatory daily server-side collection of domestic & overseas drama + music intel.
type DailyScheduler struct {
	intelDir     string
	collector    *LiveCollector
	getLatest    func() *DailySnapshot
	saveSnapshot func(snap DailySnapshot) error

	nowFn        func() time.Time
	tickInterval time.Duration

	mu      sync.RWMutex
	cfg     SchedulerConfig
	state   SchedulerState
	running bool

	lifeMu    sync.Mutex
	started   bool
	cancelFn  context.CancelFunc
	wg        sync.WaitGroup
}

func newDailyScheduler(
	intelDir string,
	collector *LiveCollector,
	getLatest func() *DailySnapshot,
	saveSnapshot func(snap DailySnapshot) error,
	nowFn func() time.Time,
	tickInterval time.Duration,
) (*DailyScheduler, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if tickInterval <= 0 {
		tickInterval = defaultSchedulerTick
	}
	s := &DailyScheduler{
		intelDir:     intelDir,
		collector:    collector,
		getLatest:    getLatest,
		saveSnapshot: saveSnapshot,
		nowFn:        nowFn,
		tickInterval: tickInterval,
		cfg:          DefaultSchedulerConfig(),
		state: SchedulerState{
			RecentRuns: []SchedulerRunLog{},
		},
	}

	if err := s.loadOrInitFiles(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *DailyScheduler) configPath() string {
	return filepath.Join(s.intelDir, schedulerConfigFilename)
}

func (s *DailyScheduler) statePath() string {
	return filepath.Join(s.intelDir, schedulerStateFilename)
}

func (s *DailyScheduler) loadOrInitFiles() error {
	if raw, err := os.ReadFile(s.configPath()); err == nil {
		var loaded SchedulerConfig
		if uErr := json.Unmarshal(raw, &loaded); uErr == nil {
			normalizeSchedulerConfig(&loaded)
			s.cfg = loaded
		}
	} else if os.IsNotExist(err) {
		if wErr := writeJSONAtomic(s.configPath(), s.cfg); wErr != nil {
			return fmt.Errorf("init scheduler config: %w", wErr)
		}
	}

	if raw, err := os.ReadFile(s.statePath()); err == nil {
		var loaded SchedulerState
		if uErr := json.Unmarshal(raw, &loaded); uErr == nil {
			if loaded.RecentRuns == nil {
				loaded.RecentRuns = []SchedulerRunLog{}
			}
			loaded.Running = false
			s.state = loaded
		}
	} else if os.IsNotExist(err) {
		s.refreshDerivedStateLocked()
		if wErr := writeJSONAtomic(s.statePath(), s.state); wErr != nil {
			return fmt.Errorf("init scheduler state: %w", wErr)
		}
	}

	s.mu.Lock()
	s.refreshDerivedStateLocked()
	s.mu.Unlock()
	return nil
}

func normalizeSchedulerConfig(cfg *SchedulerConfig) {
	if cfg.Timezone == "" {
		cfg.Timezone = "Asia/Shanghai"
	}
	if cfg.RunHour < 0 || cfg.RunHour > 23 {
		cfg.RunHour = 6
	}
	if cfg.RunMinute < 0 || cfg.RunMinute > 59 {
		cfg.RunMinute = 0
	}
	if cfg.CustomSources == nil {
		cfg.CustomSources = []ExternalSource{}
	}
	for i := range cfg.CustomSources {
		src := &cfg.CustomSources[i]
		src.Name = strings.TrimSpace(src.Name)
		src.URL = strings.TrimSpace(src.URL)
		src.Kind = strings.ToLower(strings.TrimSpace(src.Kind))
		if src.Kind == "" {
			src.Kind = "mixed"
		}
		src.Market = NormalizeMarket(src.Market)
		src.Format = strings.ToLower(strings.TrimSpace(src.Format))
		if src.Format == "" {
			src.Format = "auto"
		}
		if src.ID == "" {
			src.ID = makeStableID("src", src.Name, src.URL)
		}
	}
}

func loadLocationSafe(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	switch tz {
	case "Asia/Shanghai", "PRC", "Asia/Chongqing":
		return time.FixedZone("Asia/Shanghai", 8*3600)
	case "Asia/Tokyo":
		return time.FixedZone("Asia/Tokyo", 9*3600)
	case "Asia/Seoul":
		return time.FixedZone("Asia/Seoul", 9*3600)
	case "UTC":
		return time.UTC
	default:
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
}

func (s *DailyScheduler) nowInTZ(tz string) time.Time {
	return s.nowFn().In(loadLocationSafe(tz))
}

func computeNextRunAt(cfg SchedulerConfig, now time.Time, todayCompleted bool) time.Time {
	loc := loadLocationSafe(cfg.Timezone)
	n := now.In(loc)
	scheduledToday := time.Date(n.Year(), n.Month(), n.Day(), cfg.RunHour, cfg.RunMinute, 0, 0, loc)
	if !todayCompleted && n.Before(scheduledToday) {
		return scheduledToday
	}
	if !todayCompleted && !n.Before(scheduledToday) && cfg.AutoCatchUp {
		// Due immediately on next tick or catch-up
		return n
	}
	return scheduledToday.AddDate(0, 0, 1)
}

func (s *DailyScheduler) refreshDerivedStateLocked() {
	now := s.nowInTZ(s.cfg.Timezone)
	today := now.Format("2006-01-02")
	s.state.TodayCompleted = s.state.LastSuccessDate == today
	s.state.Running = s.running
	if s.cfg.Enabled {
		s.state.NextRunAt = computeNextRunAt(s.cfg, now, s.state.TodayCompleted).Format(time.RFC3339)
	} else {
		s.state.NextRunAt = ""
	}
}

// Config returns a deep copy of the current SchedulerConfig.
func (s *DailyScheduler) Config() SchedulerConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cfg
	c.CustomSources = append([]ExternalSource(nil), s.cfg.CustomSources...)
	return c
}

// State returns a snapshot copy of the current SchedulerState.
func (s *DailyScheduler) State() SchedulerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshDerivedStateLocked()
	st := s.state
	st.RecentRuns = make([]SchedulerRunLog, len(s.state.RecentRuns))
	for i, r := range s.state.RecentRuns {
		cp := r
		cp.Sources = append([]SourceCollectStatus(nil), r.Sources...)
		st.RecentRuns[i] = cp
	}
	return st
}

// Brief returns compact scheduler status for embedding in dashboards.
func (s *DailyScheduler) Brief() SchedulerBrief {
	cfg := s.Config()
	st := s.State()
	return SchedulerBrief{
		Enabled:         cfg.Enabled,
		RunTime:         fmt.Sprintf("%02d:%02d", cfg.RunHour, cfg.RunMinute),
		Timezone:        cfg.Timezone,
		TodayCompleted:  st.TodayCompleted,
		LastSuccessDate: st.LastSuccessDate,
		NextRunAt:       st.NextRunAt,
		ConsecutiveDays: st.ConsecutiveDays,
		Running:         st.Running,
	}
}

// UpdateConfig validates (including SSRF checks on custom sources) and persists new scheduler configuration.
func (s *DailyScheduler) UpdateConfig(next SchedulerConfig) (SchedulerConfig, SchedulerState, error) {
	if next.RunHour < 0 || next.RunHour > 23 {
		return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("%w: runHour 必须在 0-23 之间", ErrInvalidInput)
	}
	if next.RunMinute < 0 || next.RunMinute > 59 {
		return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("%w: runMinute 必须在 0-59 之间", ErrInvalidInput)
	}
	if strings.TrimSpace(next.Timezone) == "" {
		next.Timezone = "Asia/Shanghai"
	} else if _, err := time.LoadLocation(strings.TrimSpace(next.Timezone)); err != nil {
		if next.Timezone != "Asia/Shanghai" && next.Timezone != "UTC" {
			return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("%w: 无效时区 %q", ErrInvalidInput, next.Timezone)
		}
	}

	normalizeSchedulerConfig(&next)
	for _, src := range next.CustomSources {
		if src.Kind != "drama" && src.Kind != "music" && src.Kind != "mixed" {
			return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("%w: 自定义源 %q 的 kind 必须为 drama/music/mixed", ErrInvalidInput, src.Name)
		}
		if src.Format != "json" && src.Format != "rss" && src.Format != "csv" && src.Format != "auto" {
			return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("%w: 自定义源 %q 的 format 必须为 json/rss/csv/auto", ErrInvalidInput, src.Name)
		}
		if !s.collector.allowPrivateForTest {
			if err := ValidateSourceURL(src.URL); err != nil {
				return SchedulerConfig{}, SchedulerState{}, err
			}
		}
	}

	s.mu.Lock()
	s.cfg = next
	s.refreshDerivedStateLocked()
	cfgCopy := s.cfg
	cfgCopy.CustomSources = append([]ExternalSource(nil), s.cfg.CustomSources...)
	stateCopy := s.state
	s.mu.Unlock()

	if err := writeJSONAtomic(s.configPath(), cfgCopy); err != nil {
		return SchedulerConfig{}, SchedulerState{}, fmt.Errorf("save scheduler config: %w", err)
	}
	_ = writeJSONAtomic(s.statePath(), stateCopy)
	return cfgCopy, s.State(), nil
}

// Start launches the background daily scheduler daemon.
// If today's run has not completed yet and AutoCatchUp is enabled, it triggers an immediate async catch-up run.
func (s *DailyScheduler) Start(parentCtx context.Context) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	s.lifeMu.Lock()
	if s.started {
		s.lifeMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancelFn = cancel
	s.started = true
	s.lifeMu.Unlock()

	// Immediate AutoCatchUp check on startup
	cfg := s.Config()
	st := s.State()
	if cfg.Enabled && cfg.AutoCatchUp && !st.TodayCompleted {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			_, _ = s.RunNow(ctx, "startup_catchup")
		}()
	}

	// Minute/periodic wall-clock daemon loop
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.tickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.checkAndRunScheduled(ctx)
			}
		}
	}()
}

// Stop gracefully terminates the background scheduler loop and waits for in-flight tasks.
func (s *DailyScheduler) Stop() {
	s.lifeMu.Lock()
	if !s.started {
		s.lifeMu.Unlock()
		return
	}
	cancel := s.cancelFn
	s.started = false
	s.cancelFn = nil
	s.lifeMu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *DailyScheduler) checkAndRunScheduled(ctx context.Context) {
	cfg := s.Config()
	if !cfg.Enabled {
		return
	}
	now := s.nowInTZ(cfg.Timezone)
	today := now.Format("2006-01-02")

	s.mu.RLock()
	completed := s.state.LastSuccessDate == today
	isRunning := s.running
	s.mu.RUnlock()

	if completed || isRunning {
		return
	}
	dueToday := now.Hour() > cfg.RunHour || (now.Hour() == cfg.RunHour && now.Minute() >= cfg.RunMinute)
	if dueToday {
		_, _ = s.RunNow(ctx, "daily_schedule")
	}
}

// RunNow executes a full daily collection immediately with re-entrancy protection and atomic persistence.
func (s *DailyScheduler) RunNow(ctx context.Context, trigger string) (SchedulerRunLog, error) {
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return SchedulerRunLog{}, ErrRunInProgress
	}
	s.running = true
	s.state.Running = true
	cfg := s.cfg
	cfg.CustomSources = append([]ExternalSource(nil), s.cfg.CustomSources...)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.refreshDerivedStateLocked()
		s.mu.Unlock()
	}()

	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, defaultRunTimeout)
		defer cancel()
	}

	startedAt := s.nowInTZ(cfg.Timezone)
	targetDate := startedAt.Format("2006-01-02")
	runID := fmt.Sprintf("run_%s_%d", strings.ReplaceAll(targetDate, "-", ""), startedAt.UnixMilli())

	prevSnap := s.getLatest()
	collectRes := s.collector.Collect(runCtx, cfg, prevSnap, targetDate, trigger)

	finishedAt := s.nowInTZ(cfg.Timezone)
	durationMs := finishedAt.Sub(startedAt).Milliseconds()
	if durationMs < 0 {
		durationMs = 0
	}

	partialFail := false
	failedSources := 0
	for _, src := range collectRes.Sources {
		if !src.OK {
			partialFail = true
			failedSources++
		}
	}

	runLog := SchedulerRunLog{
		RunID:           runID,
		Trigger:         trigger,
		TargetDate:      targetDate,
		StartedAt:       startedAt.Format(time.RFC3339),
		FinishedAt:      finishedAt.Format(time.RFC3339),
		DurationMs:      durationMs,
		Success:         true,
		PartialFailure:  partialFail,
		DramasCollected: len(collectRes.Snapshot.Dramas),
		MusicCollected:  len(collectRes.Snapshot.Music),
		LiveItemsMerged: collectRes.LiveItemsMerged,
		Sources:         collectRes.Sources,
	}

	if err := s.saveSnapshot(collectRes.Snapshot); err != nil {
		runLog.Success = false
		runLog.Error = err.Error()
		runLog.Summary = fmt.Sprintf("保存 %s 快照失败: %v", targetDate, err)
		s.recordRunResult(runLog, cfg, finishedAt, targetDate)
		return runLog, err
	}

	if partialFail {
		runLog.Summary = fmt.Sprintf("已完成 %s 日更采集（短剧 %d 部 / 音乐 %d 首，外部源 %d/%d 成功，已自动容错合成当日快照）",
			targetDate, runLog.DramasCollected, runLog.MusicCollected, len(collectRes.Sources)-failedSources, len(collectRes.Sources))
	} else {
		runLog.Summary = fmt.Sprintf("已完成 %s 日更采集（短剧 %d 部 / 音乐 %d 首，实时合并 %d 条外部热榜数据）",
			targetDate, runLog.DramasCollected, runLog.MusicCollected, runLog.LiveItemsMerged)
	}

	s.recordRunResult(runLog, cfg, finishedAt, targetDate)
	return runLog, nil
}

func (s *DailyScheduler) recordRunResult(runLog SchedulerRunLog, cfg SchedulerConfig, finishedAt time.Time, targetDate string) {
	s.mu.Lock()
	s.state.LastRunAt = finishedAt.Format(time.RFC3339)
	s.state.TotalRuns++
	s.state.LastRunSummary = runLog.Summary

	if runLog.Success {
		if s.state.LastSuccessDate != targetDate {
			yesterday := finishedAt.AddDate(0, 0, -1).Format("2006-01-02")
			if s.state.LastSuccessDate == yesterday {
				s.state.ConsecutiveDays++
			} else {
				s.state.ConsecutiveDays = 1
			}
			s.state.LastSuccessDate = targetDate
		}
	}

	s.state.RecentRuns = append([]SchedulerRunLog{runLog}, s.state.RecentRuns...)
	if len(s.state.RecentRuns) > maxRecentRuns {
		s.state.RecentRuns = s.state.RecentRuns[:maxRecentRuns]
	}
	s.running = false
	s.refreshDerivedStateLocked()
	stateCopy := s.state
	s.mu.Unlock()

	_ = writeJSONAtomic(s.statePath(), stateCopy)
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows fallback when target exists and antivirus/handle briefly touches it
		_ = os.Remove(path)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			_ = os.Remove(tmpName)
			return err2
		}
	}
	return nil
}
