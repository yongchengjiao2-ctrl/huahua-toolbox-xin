package overseasrank

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const rankingFileName = "overseas_ranking.json"

// Service manages overseas short drama ranking data, four-dimensional analytics,
// bulk CSV/TSV/JSON import, and security-hardened CSV/HTML reporting.
type Service struct {
	mu       sync.RWMutex
	filePath string
	entries  []DramaRankEntry
}

// NewService initializes the overseas drama ranking service under dataDir.
// On first startup (when overseas_ranking.json does not exist), it automatically
// seeds 28 curated overseas short drama entries covering 10 platforms, 6+ languages/regions,
// and 12 mainstream themes.
func NewService(dataDir string) (*Service, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalidInput)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create overseasrank data dir: %w", err)
	}
	svc := &Service{
		filePath: filepath.Join(dir, rankingFileName),
		entries:  []DramaRankEntry{},
	}
	if err := svc.loadOrSeed(); err != nil {
		return nil, err
	}
	return svc, nil
}

func (s *Service) loadOrSeed() error {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			s.entries = buildDemoSeedEntries()
			return s.saveLocked()
		}
		return fmt.Errorf("read %s: %w", s.filePath, err)
	}

	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		s.entries = buildDemoSeedEntries()
		return s.saveLocked()
	}

	var loaded []DramaRankEntry
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &loaded); err != nil {
			return fmt.Errorf("decode %s array: %w", s.filePath, err)
		}
	} else {
		var env persistedState
		if err := json.Unmarshal(trimmed, &env); err != nil {
			return fmt.Errorf("decode %s envelope: %w", s.filePath, err)
		}
		loaded = env.Entries
	}

	cleaned := make([]DramaRankEntry, 0, len(loaded))
	for _, item := range loaded {
		item = sanitizeLoadedEntry(item)
		cleaned = append(cleaned, item)
	}
	s.entries = cleaned
	return nil
}

func sanitizeLoadedEntry(e DramaRankEntry) DramaRankEntry {
	e = e.Clone()
	if e.Episodes > 0 && e.AvgEpisodeSec > 0 && e.TotalDurationMin <= 0 {
		e.TotalDurationMin = round1(float64(e.Episodes*e.AvgEpisodeSec) / 60.0)
	}
	if e.Region == "" {
		e.Region = "Global"
	}
	if e.Language == "" {
		e.Language = "English"
	}
	return e
}

func (s *Service) saveLocked() error {
	env := persistedState{
		Version:   1,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Entries:   s.entries,
	}
	if env.Entries == nil {
		env.Entries = []DramaRankEntry{}
	}
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal overseas ranking data: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.filePath)
	tmpName := fmt.Sprintf(".%s.tmp.%s", rankingFileName, randomHex(6))
	tmpPath := filepath.Join(dir, tmpName)
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("write temp overseas ranking file: %w", err)
	}
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace overseas ranking file: %w", err)
	}
	return nil
}

// TotalCount returns the total number of entries currently stored (unfiltered).
func (s *Service) TotalCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

// FilterOptions returns deduplicated filter dropdown options across the entire database.
func (s *Service) FilterOptions() FilterOptions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return buildFilterOptions(s.entries)
}

// List returns filtered and sorted overseas drama ranking entries.
func (s *Service) List(filter FilterParams) []DramaRankEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	filtered := filterEntries(s.entries, filter)
	sortEntries(filtered, filter.SortBy, filter.SortDir)
	out := make([]DramaRankEntry, len(filtered))
	for i, item := range filtered {
		out[i] = item.Clone()
	}
	return out
}

// Upsert validates and creates or updates a single overseas drama ranking entry.
func (s *Service) Upsert(entry DramaRankEntry) (DramaRankEntry, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	normalized, err := normalizeAndValidateEntry(entry, now)
	if err != nil {
		return DramaRankEntry{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prev := make([]DramaRankEntry, len(s.entries))
	copy(prev, s.entries)

	if normalized.ID == "" {
		normalized.ID = generateEntryID()
		normalized.CreatedAt = now
		normalized.UpdatedAt = now
		s.entries = append(s.entries, normalized)
	} else {
		foundIdx := -1
		for i := range s.entries {
			if s.entries[i].ID == normalized.ID {
				foundIdx = i
				break
			}
		}
		if foundIdx >= 0 {
			if s.entries[foundIdx].CreatedAt != "" {
				normalized.CreatedAt = s.entries[foundIdx].CreatedAt
			} else {
				normalized.CreatedAt = now
			}
			normalized.UpdatedAt = now
			s.entries[foundIdx] = normalized
		} else {
			if normalized.CreatedAt == "" {
				normalized.CreatedAt = now
			}
			normalized.UpdatedAt = now
			s.entries = append(s.entries, normalized)
		}
	}

	if err := s.saveLocked(); err != nil {
		s.entries = prev
		return DramaRankEntry{}, err
	}
	return normalized.Clone(), nil
}

// Delete removes an entry by ID and persists the updated dataset.
func (s *Service) Delete(id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return fmt.Errorf("%w: id 不能为空", ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i := range s.entries {
		if s.entries[i].ID == cleanID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("%w: id=%s", ErrNotFound, cleanID)
	}

	prev := make([]DramaRankEntry, len(s.entries))
	copy(prev, s.entries)
	s.entries = append(s.entries[:idx], s.entries[idx+1:]...)

	if err := s.saveLocked(); err != nil {
		s.entries = prev
		return err
	}
	return nil
}

// ResetDemoData restores the 28 curated overseas drama demo entries and persists them.
func (s *Service) ResetDemoData() ([]DramaRankEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := make([]DramaRankEntry, len(s.entries))
	copy(prev, s.entries)

	s.entries = buildDemoSeedEntries()
	if err := s.saveLocked(); err != nil {
		s.entries = prev
		return nil, err
	}
	out := make([]DramaRankEntry, len(s.entries))
	for i, item := range s.entries {
		out[i] = item.Clone()
	}
	return out, nil
}

// BuildAnalytics computes the complete four-dimensional analytics report over the filtered dataset.
func (s *Service) BuildAnalytics(filter FilterParams) AnalyticsReport {
	s.mu.RLock()
	allOpts := buildFilterOptions(s.entries)
	items := filterEntries(s.entries, filter)
	s.mu.RUnlock()

	return computeAnalyticsReport(items, allOpts)
}

func computeAnalyticsReport(items []DramaRankEntry, allOpts FilterOptions) AnalyticsReport {
	report := AnalyticsReport{
		ByPlatform:           []PlatformStat{},
		ByTheme:              []ThemeStat{},
		EpisodeBuckets:       buildEpisodeBuckets(items),
		DurationBuckets:      buildDurationBuckets(items),
		TotalDurationBuckets: buildTotalDurationBuckets(items),
		PlatformThemeMatrix: PlatformThemeMatrix{
			Platforms: []string{},
			Themes:    []string{},
			Cells:     []MatrixCell{},
		},
		Insights:      []InsightItem{},
		FilterOptions: allOpts,
	}

	total := len(items)
	if total == 0 {
		return report
	}

	// Accumulators for summary, platforms, themes, and matrix cells.
	type platAgg struct {
		count     int
		rankSum   float64
		heatSum   float64
		epSum     float64
		epSecSum  float64
		totMinSum float64
		themeCnt  map[string]int
		themeHeat map[string]float64
	}
	type themeAgg struct {
		count     int
		heatSum   float64
		epSum     float64
		epSecSum  float64
		totMinSum float64
		platCnt   map[string]int
		platHeat  map[string]float64
	}
	type cellKey struct {
		platform string
		theme    string
	}
	type cellAgg struct {
		count    int
		heatSum  float64
		epSum    float64
		epSecSum float64
	}

	platMap := make(map[string]*platAgg)
	themeMap := make(map[string]*themeAgg)
	cellMap := make(map[cellKey]*cellAgg)

	episodesVals := make([]int, 0, total)
	epSecVals := make([]int, 0, total)
	var epSum, epSecSum, totMinSum, heatSum, paywallSum float64
	paywallCount := 0

	for _, it := range items {
		totMin := effectiveTotalMin(it)
		episodesVals = append(episodesVals, it.Episodes)
		epSecVals = append(epSecVals, it.AvgEpisodeSec)
		epSum += float64(it.Episodes)
		epSecSum += float64(it.AvgEpisodeSec)
		totMinSum += totMin
		heatSum += it.HeatScore
		if it.PaywallEpisode > 0 {
			paywallSum += float64(it.PaywallEpisode)
			paywallCount++
		}

		pa := platMap[it.Platform]
		if pa == nil {
			pa = &platAgg{
				themeCnt:  make(map[string]int),
				themeHeat: make(map[string]float64),
			}
			platMap[it.Platform] = pa
		}
		pa.count++
		pa.rankSum += float64(it.Rank)
		pa.heatSum += it.HeatScore
		pa.epSum += float64(it.Episodes)
		pa.epSecSum += float64(it.AvgEpisodeSec)
		pa.totMinSum += totMin
		pa.themeCnt[it.Theme]++
		pa.themeHeat[it.Theme] += it.HeatScore

		ta := themeMap[it.Theme]
		if ta == nil {
			ta = &themeAgg{
				platCnt:  make(map[string]int),
				platHeat: make(map[string]float64),
			}
			themeMap[it.Theme] = ta
		}
		ta.count++
		ta.heatSum += it.HeatScore
		ta.epSum += float64(it.Episodes)
		ta.epSecSum += float64(it.AvgEpisodeSec)
		ta.totMinSum += totMin
		ta.platCnt[it.Platform]++
		ta.platHeat[it.Platform] += it.HeatScore

		ck := cellKey{platform: it.Platform, theme: it.Theme}
		ca := cellMap[ck]
		if ca == nil {
			ca = &cellAgg{}
			cellMap[ck] = ca
		}
		ca.count++
		ca.heatSum += it.HeatScore
		ca.epSum += float64(it.Episodes)
		ca.epSecSum += float64(it.AvgEpisodeSec)
	}

	// Build ByPlatform sorted by count desc, avgHeat desc, avgRank asc, platform asc.
	byPlatform := make([]PlatformStat, 0, len(platMap))
	for plat, pa := range platMap {
		cnt := float64(pa.count)
		byPlatform = append(byPlatform, PlatformStat{
			Platform:      plat,
			Count:         pa.count,
			SharePct:      round1(cnt * 100.0 / float64(total)),
			AvgRank:       round1(pa.rankSum / cnt),
			AvgHeat:       round1(pa.heatSum / cnt),
			AvgEpisodes:   round1(pa.epSum / cnt),
			AvgEpisodeSec: round1(pa.epSecSum / cnt),
			AvgTotalMin:   round1(pa.totMinSum / cnt),
			TopTheme:      pickTopKey(pa.themeCnt, pa.themeHeat),
		})
	}
	sort.Slice(byPlatform, func(i, j int) bool {
		if byPlatform[i].Count != byPlatform[j].Count {
			return byPlatform[i].Count > byPlatform[j].Count
		}
		if byPlatform[i].AvgHeat != byPlatform[j].AvgHeat {
			return byPlatform[i].AvgHeat > byPlatform[j].AvgHeat
		}
		if byPlatform[i].AvgRank != byPlatform[j].AvgRank {
			return byPlatform[i].AvgRank < byPlatform[j].AvgRank
		}
		return byPlatform[i].Platform < byPlatform[j].Platform
	})

	// Build ByTheme sorted by count desc, avgHeat desc, theme asc.
	byTheme := make([]ThemeStat, 0, len(themeMap))
	for theme, ta := range themeMap {
		cnt := float64(ta.count)
		byTheme = append(byTheme, ThemeStat{
			Theme:         theme,
			Count:         ta.count,
			SharePct:      round1(cnt * 100.0 / float64(total)),
			AvgHeat:       round1(ta.heatSum / cnt),
			AvgEpisodes:   round1(ta.epSum / cnt),
			AvgEpisodeSec: round1(ta.epSecSum / cnt),
			AvgTotalMin:   round1(ta.totMinSum / cnt),
			TopPlatform:   pickTopKey(ta.platCnt, ta.platHeat),
		})
	}
	sort.Slice(byTheme, func(i, j int) bool {
		if byTheme[i].Count != byTheme[j].Count {
			return byTheme[i].Count > byTheme[j].Count
		}
		if byTheme[i].AvgHeat != byTheme[j].AvgHeat {
			return byTheme[i].AvgHeat > byTheme[j].AvgHeat
		}
		return byTheme[i].Theme < byTheme[j].Theme
	})

	// Build PlatformThemeMatrix ordered along ByPlatform and ByTheme axes.
	matrixPlatforms := make([]string, len(byPlatform))
	for i, p := range byPlatform {
		matrixPlatforms[i] = p.Platform
	}
	matrixThemes := make([]string, len(byTheme))
	for i, t := range byTheme {
		matrixThemes[i] = t.Theme
	}
	cells := make([]MatrixCell, 0, len(cellMap))
	for _, p := range matrixPlatforms {
		for _, t := range matrixThemes {
			ca := cellMap[cellKey{platform: p, theme: t}]
			if ca == nil || ca.count == 0 {
				continue
			}
			cnt := float64(ca.count)
			cells = append(cells, MatrixCell{
				Platform:      p,
				Theme:         t,
				Count:         ca.count,
				AvgHeat:       round1(ca.heatSum / cnt),
				AvgEpisodes:   round1(ca.epSum / cnt),
				AvgEpisodeSec: round1(ca.epSecSum / cnt),
			})
		}
	}

	avgPaywall := 0.0
	if paywallCount > 0 {
		avgPaywall = round1(paywallSum / float64(paywallCount))
	}

	summary := AnalyticsSummary{
		TotalShows:          total,
		PlatformCount:       len(byPlatform),
		ThemeCount:          len(byTheme),
		AvgEpisodes:         round1(epSum / float64(total)),
		MedianEpisodes:      calcMedianInt(episodesVals),
		AvgPaywallEpisode:   avgPaywall,
		AvgEpisodeSec:       round1(epSecSum / float64(total)),
		MedianEpisodeSec:    calcMedianInt(epSecVals),
		AvgTotalDurationMin: round1(totMinSum / float64(total)),
		AvgHeatScore:        round1(heatSum / float64(total)),
	}
	if len(byPlatform) > 0 {
		summary.TopPlatform = byPlatform[0].Platform
		summary.TopPlatformShare = byPlatform[0].SharePct
	}
	if len(byTheme) > 0 {
		summary.TopTheme = byTheme[0].Theme
		summary.TopThemeShare = byTheme[0].SharePct
	}

	report.Summary = summary
	report.ByPlatform = byPlatform
	report.ByTheme = byTheme
	report.PlatformThemeMatrix = PlatformThemeMatrix{
		Platforms: matrixPlatforms,
		Themes:    matrixThemes,
		Cells:     cells,
	}
	report.Insights = buildInsights(items, report)
	return report
}

func buildEpisodeBuckets(items []DramaRankEntry) []BucketStat {
	type def struct {
		label string
		min   int
		max   int
		match func(ep int) bool
	}
	defs := []def{
		{label: "<50集", min: 0, max: 49, match: func(ep int) bool { return ep < 50 }},
		{label: "50-70集", min: 50, max: 70, match: func(ep int) bool { return ep >= 50 && ep <= 70 }},
		{label: "71-90集", min: 71, max: 90, match: func(ep int) bool { return ep >= 71 && ep <= 90 }},
		{label: "91+集", min: 91, max: 0, match: func(ep int) bool { return ep >= 91 }},
	}

	total := len(items)
	out := make([]BucketStat, len(defs))
	for i, d := range defs {
		var heatSum, paywallSum float64
		count, paywallCnt := 0, 0
		for _, it := range items {
			if d.match(it.Episodes) {
				count++
				heatSum += it.HeatScore
				if it.PaywallEpisode > 0 {
					paywallSum += float64(it.PaywallEpisode)
					paywallCnt++
				}
			}
		}
		b := BucketStat{
			Label: d.label,
			Min:   d.min,
			Max:   d.max,
			Count: count,
		}
		if total > 0 && count > 0 {
			b.SharePct = round1(float64(count) * 100.0 / float64(total))
			b.AvgHeat = round1(heatSum / float64(count))
		}
		if paywallCnt > 0 {
			b.AvgPaywall = round1(paywallSum / float64(paywallCnt))
		}
		out[i] = b
	}
	return out
}

func buildDurationBuckets(items []DramaRankEntry) []BucketStat {
	type def struct {
		label string
		min   int
		max   int
		match func(sec int) bool
	}
	defs := []def{
		{label: "≤60秒", min: 0, max: 60, match: func(sec int) bool { return sec <= 60 }},
		{label: "61-90秒", min: 61, max: 90, match: func(sec int) bool { return sec >= 61 && sec <= 90 }},
		{label: "91-120秒", min: 91, max: 120, match: func(sec int) bool { return sec >= 91 && sec <= 120 }},
		{label: ">120秒", min: 121, max: 0, match: func(sec int) bool { return sec > 120 }},
	}

	total := len(items)
	out := make([]BucketStat, len(defs))
	for i, d := range defs {
		var heatSum, paywallSum float64
		count, paywallCnt := 0, 0
		for _, it := range items {
			if d.match(it.AvgEpisodeSec) {
				count++
				heatSum += it.HeatScore
				if it.PaywallEpisode > 0 {
					paywallSum += float64(it.PaywallEpisode)
					paywallCnt++
				}
			}
		}
		b := BucketStat{
			Label: d.label,
			Min:   d.min,
			Max:   d.max,
			Count: count,
		}
		if total > 0 && count > 0 {
			b.SharePct = round1(float64(count) * 100.0 / float64(total))
			b.AvgHeat = round1(heatSum / float64(count))
		}
		if paywallCnt > 0 {
			b.AvgPaywall = round1(paywallSum / float64(paywallCnt))
		}
		out[i] = b
	}
	return out
}

func buildTotalDurationBuckets(items []DramaRankEntry) []BucketStat {
	type def struct {
		label string
		min   int
		max   int
		match func(min float64) bool
	}
	defs := []def{
		{label: "<60分钟", min: 0, max: 59, match: func(m float64) bool { return m < 60.0 }},
		{label: "60-90分钟", min: 60, max: 90, match: func(m float64) bool { return m >= 60.0 && m <= 90.0 }},
		{label: "91-120分钟", min: 91, max: 120, match: func(m float64) bool { return m > 90.0 && m <= 120.0 }},
		{label: ">120分钟", min: 121, max: 0, match: func(m float64) bool { return m > 120.0 }},
	}

	total := len(items)
	out := make([]BucketStat, len(defs))
	for i, d := range defs {
		var heatSum, paywallSum float64
		count, paywallCnt := 0, 0
		for _, it := range items {
			if d.match(effectiveTotalMin(it)) {
				count++
				heatSum += it.HeatScore
				if it.PaywallEpisode > 0 {
					paywallSum += float64(it.PaywallEpisode)
					paywallCnt++
				}
			}
		}
		b := BucketStat{
			Label: d.label,
			Min:   d.min,
			Max:   d.max,
			Count: count,
		}
		if total > 0 && count > 0 {
			b.SharePct = round1(float64(count) * 100.0 / float64(total))
			b.AvgHeat = round1(heatSum / float64(count))
		}
		if paywallCnt > 0 {
			b.AvgPaywall = round1(paywallSum / float64(paywallCnt))
		}
		out[i] = b
	}
	return out
}

func buildInsights(items []DramaRankEntry, r AnalyticsReport) []InsightItem {
	if len(items) == 0 {
		return []InsightItem{}
	}
	insights := make([]InsightItem, 0, 6)

	// 1. Platform leadership & high-heat efficiency insight.
	if len(r.ByPlatform) > 0 {
		topP := r.ByPlatform[0]
		detail := fmt.Sprintf(
			"%s 在当前样本中占比 %.1f%%（%d 部上榜，均热 %.1f，平均排名 #%.1f），主力爆款集中在「%s」，平均体量 %.1f 集 / 单集 %.0f 秒。",
			topP.Platform, topP.SharePct, topP.Count, topP.AvgHeat, topP.AvgRank, topP.TopTheme, topP.AvgEpisodes, topP.AvgEpisodeSec,
		)
		if len(r.ByPlatform) > 1 {
			bestHeatPlat := r.ByPlatform[0]
			for _, p := range r.ByPlatform[1:] {
				if p.AvgHeat > bestHeatPlat.AvgHeat {
					bestHeatPlat = p
				}
			}
			if bestHeatPlat.Platform != topP.Platform {
				detail += fmt.Sprintf(" 此外 %s 虽体量略小（%d 部），但单剧均热高达 %.1f，适合精品化投放冲榜。",
					bestHeatPlat.Platform, bestHeatPlat.Count, bestHeatPlat.AvgHeat)
			}
		}
		insights = append(insights, InsightItem{
			Category:    "platform",
			Title:       fmt.Sprintf("主力赛道：%s 领跑海外上榜份额", topP.Platform),
			Detail:      detail,
			MetricBadge: fmt.Sprintf("%s · %.1f%% 占比", topP.Platform, topP.SharePct),
		})
	}

	// 2. Episode count golden zone & paywall placement strategy.
	bestEp := pickLeadingBucket(r.EpisodeBuckets)
	hottestEp := pickHottestBucket(r.EpisodeBuckets)
	epDetail := fmt.Sprintf(
		"「%s」为最核心立项集数带，聚集了 %.1f%%（%d 部）上榜剧，平均热度 %.1f；全样本集数均值 %.1f 集（中位数 %.1f 集），平均付费卡点设在第 %.1f 集。",
		bestEp.Label, bestEp.SharePct, bestEp.Count, bestEp.AvgHeat,
		r.Summary.AvgEpisodes, r.Summary.MedianEpisodes, r.Summary.AvgPaywallEpisode,
	)
	if hottestEp.Count > 0 && hottestEp.Label != bestEp.Label {
		epDetail += fmt.Sprintf(" 值得关注的是「%s」区间均热最高（%.1f，平均第 %.1f 集卡点），适合强剧情反转剧冲刺高 ROI。",
			hottestEp.Label, hottestEp.AvgHeat, hottestEp.AvgPaywall)
	} else if bestEp.AvgPaywall > 0 {
		epDetail += fmt.Sprintf(" 建议新项目将前 %.0f 集打磨成强情绪钩子，在第 %.0f~%.0f 集精准埋设付费卡点。",
			math.Max(1, bestEp.AvgPaywall-1), math.Max(1, bestEp.AvgPaywall-1), bestEp.AvgPaywall+1)
	}
	insights = append(insights, InsightItem{
		Category:    "episodes",
		Title:       fmt.Sprintf("黄金集数带：%s 兼顾转化与续看", bestEp.Label),
		Detail:      epDetail,
		MetricBadge: fmt.Sprintf("%s · 卡点第%.1f集", bestEp.Label, r.Summary.AvgPaywallEpisode),
	})

	// 3. Single-episode & total duration pacing ratio.
	bestDur := pickLeadingBucket(r.DurationBuckets)
	bestTot := pickLeadingBucket(r.TotalDurationBuckets)
	durDetail := fmt.Sprintf(
		"单集时长集中在「%s」（占 %.1f%%，均热 %.1f），全库单集均值 %.1f 秒（中位数 %.1f 秒）；整剧总时长主力落在「%s」（占 %.1f%%，全库均值 %.1f 分钟）。",
		bestDur.Label, bestDur.SharePct, bestDur.AvgHeat,
		r.Summary.AvgEpisodeSec, r.Summary.MedianEpisodeSec,
		bestTot.Label, bestTot.SharePct, r.Summary.AvgTotalDurationMin,
	)
	durDetail += " 建议保持前 3 秒强冲突入戏、每 45 秒设置一次爽点/反转，确保单集完播率与广告回本效率。"
	insights = append(insights, InsightItem{
		Category:    "duration",
		Title:       fmt.Sprintf("时长配比：单集 %s + 整剧 %s", bestDur.Label, bestTot.Label),
		Detail:      durDetail,
		MetricBadge: fmt.Sprintf("均%.0f秒/集 · %.1f分钟", r.Summary.AvgEpisodeSec, r.Summary.AvgTotalDurationMin),
	})

	// 4. Top mainstream theme & hottest platform x theme combination.
	if len(r.ByTheme) > 0 {
		topT := r.ByTheme[0]
		themeDetail := fmt.Sprintf(
			"「%s」位列第一大上榜题材，占比 %.1f%%（%d 部，均热 %.1f），头号承载平台为 %s，标准规格约 %.1f 集 × %.0f 秒。",
			topT.Theme, topT.SharePct, topT.Count, topT.AvgHeat, topT.TopPlatform, topT.AvgEpisodes, topT.AvgEpisodeSec,
		)
		if len(r.PlatformThemeMatrix.Cells) > 0 {
			hotCell := r.PlatformThemeMatrix.Cells[0]
			for _, c := range r.PlatformThemeMatrix.Cells[1:] {
				if c.AvgHeat > hotCell.AvgHeat || (c.AvgHeat == hotCell.AvgHeat && c.Count > hotCell.Count) {
					hotCell = c
				}
			}
			themeDetail += fmt.Sprintf(" 交叉矩阵显示「%s × %s」组合均热高达 %.1f（%d 部，均 %.0f 集），为当前最优打穿路径。",
				hotCell.Platform, hotCell.Theme, hotCell.AvgHeat, hotCell.Count, hotCell.AvgEpisodes)
		}
		insights = append(insights, InsightItem{
			Category:    "theme",
			Title:       fmt.Sprintf("爆款主线：%s 持续占据头部心智", topT.Theme),
			Detail:      themeDetail,
			MetricBadge: fmt.Sprintf("%s · 均热%.1f", topT.Theme, topT.AvgHeat),
		})
	}

	// 5. Blue-ocean / high-heat differentiated theme opportunity (when >= 3 themes exist).
	if len(r.ByTheme) >= 3 {
		topCount := r.ByTheme[0].Count
		candidates := make([]ThemeStat, 0, len(r.ByTheme)-1)
		for _, t := range r.ByTheme[1:] {
			if t.Count < topCount || len(candidates) == 0 {
				candidates = append(candidates, t)
			}
		}
		if len(candidates) > 0 {
			blue := candidates[0]
			for _, c := range candidates[1:] {
				if c.AvgHeat > blue.AvgHeat || (c.AvgHeat == blue.AvgHeat && c.Count < blue.Count) {
					blue = c
				}
			}
			insights = append(insights, InsightItem{
				Category: "theme",
				Title:    fmt.Sprintf("蓝海突围：%s 竞争度低但均热强劲", blue.Theme),
				Detail: fmt.Sprintf(
					"相较头部拥挤题材，「%s」当前仅占 %.1f%%（%d 部），但平均热度达到 %.1f（主力平台 %s，均值 %.1f 集 / %.0f 秒），适合中小制片团队以差异化剧本避开正面买量内卷。",
					blue.Theme, blue.SharePct, blue.Count, blue.AvgHeat, blue.TopPlatform, blue.AvgEpisodes, blue.AvgEpisodeSec,
				),
				MetricBadge: fmt.Sprintf("蓝海均热 %.1f · %d部", blue.AvgHeat, blue.Count),
			})
		}
	}

	// 6. Regional & multi-language localization opportunity (when >= 2 languages or regions exist).
	type marketAgg struct {
		count    int
		heatSum  float64
		epSum    float64
		epSecSum float64
	}
	regMap := make(map[string]*marketAgg)
	langSet := make(map[string]struct{})
	for _, it := range items {
		reg := it.Region
		if reg == "" {
			reg = "Global"
		}
		ma := regMap[reg]
		if ma == nil {
			ma = &marketAgg{}
			regMap[reg] = ma
		}
		ma.count++
		ma.heatSum += it.HeatScore
		ma.epSum += float64(it.Episodes)
		ma.epSecSum += float64(it.AvgEpisodeSec)
		if it.Language != "" {
			langSet[it.Language] = struct{}{}
		}
	}
	if len(regMap) >= 2 && len(langSet) >= 2 {
		type regRow struct {
			region  string
			count   int
			avgHeat float64
			avgEp   float64
			avgSec  float64
		}
		rows := make([]regRow, 0, len(regMap))
		for reg, ma := range regMap {
			c := float64(ma.count)
			rows = append(rows, regRow{
				region:  reg,
				count:   ma.count,
				avgHeat: round1(ma.heatSum / c),
				avgEp:   round1(ma.epSum / c),
				avgSec:  round1(ma.epSecSum / c),
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].count != rows[j].count {
				return rows[i].count > rows[j].count
			}
			if rows[i].avgHeat != rows[j].avgHeat {
				return rows[i].avgHeat > rows[j].avgHeat
			}
			return rows[i].region < rows[j].region
		})
		lead := rows[0]
		alt := rows[1]
		for _, rr := range rows[1:] {
			if rr.avgHeat > alt.avgHeat {
				alt = rr
			}
		}
		insights = append(insights, InsightItem{
			Category: "platform",
			Title:    fmt.Sprintf("出海区域：%s 为基本盘，%s 成高热增量区", lead.region, alt.region),
			Detail: fmt.Sprintf(
				"当前榜单覆盖 %d 个区域、%d 种语种：%s 市场贡献 %d 部（均热 %.1f，均 %.0f 集 × %.0f 秒）；%s 市场均热达 %.1f（均 %.0f 集 × %.0f 秒），可优先布局 AI 配音与本土化字幕二次分发。",
				len(regMap), len(langSet), lead.region, lead.count, lead.avgHeat, lead.avgEp, lead.avgSec,
				alt.region, alt.avgHeat, alt.avgEp, alt.avgSec,
			),
			MetricBadge: fmt.Sprintf("%d区域 · %d语种", len(regMap), len(langSet)),
		})
	}

	return insights
}

// ImportBulk imports drama ranking records from CSV, TSV, or JSON text.
// It auto-detects Chinese and English headers, updates matching entries by ID or
// (title, platform), skips invalid rows with clear error diagnostics, and persists atomically.
func (s *Service) ImportBulk(req ImportRequest) (ImportResult, error) {
	result := ImportResult{Errors: []string{}}
	content := strings.TrimSpace(strings.TrimPrefix(req.Content, "\uFEFF"))
	if content == "" {
		return result, fmt.Errorf("%w: 导入内容不能为空", ErrInvalidInput)
	}

	format := strings.ToLower(strings.TrimSpace(req.Format))
	switch format {
	case "", "auto":
		if strings.HasPrefix(content, "[") || strings.HasPrefix(content, "{") {
			format = "json"
		} else {
			firstLine := firstNonEmptyLine(content)
			if strings.Count(firstLine, "\t") > strings.Count(firstLine, ",") {
				format = "tsv"
			} else {
				format = "csv"
			}
		}
	case "csv", "tsv", "json":
	default:
		return result, fmt.Errorf("%w: 不支持的导入格式 %q（仅支持 csv / tsv / json）", ErrInvalidInput, req.Format)
	}

	type parsedRow struct {
		rowLabel     string
		entry        DramaRankEntry
		rankProvided bool
		parseErr     string
	}

	var rows []parsedRow
	switch format {
	case "json":
		parsed, err := parseJSONImportRows(content)
		if err != nil {
			return result, err
		}
		for _, pr := range parsed {
			rows = append(rows, parsedRow{
				rowLabel:     pr.rowLabel,
				entry:        pr.entry,
				rankProvided: pr.rankProvided,
				parseErr:     pr.parseErr,
			})
		}
	case "csv", "tsv":
		delim := ','
		if format == "tsv" {
			delim = '\t'
		} else {
			firstLine := firstNonEmptyLine(content)
			if strings.Contains(firstLine, "\t") && !strings.Contains(firstLine, ",") {
				delim = '\t'
			}
		}
		parsed, err := parseDelimitedImportRows(content, delim)
		if err != nil {
			return result, err
		}
		for _, pr := range parsed {
			rows = append(rows, parsedRow{
				rowLabel:     pr.rowLabel,
				entry:        pr.entry,
				rankProvided: pr.rankProvided,
				parseErr:     pr.parseErr,
			})
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)

	s.mu.Lock()
	defer s.mu.Unlock()

	prev := make([]DramaRankEntry, len(s.entries))
	copy(prev, s.entries)

	idIndex := make(map[string]int, len(s.entries))
	keyIndex := make(map[string]int, len(s.entries))
	for i, e := range s.entries {
		idIndex[e.ID] = i
		keyIndex[titlePlatformKey(e.Title, e.Platform)] = i
	}

	autoRankSeq := 0
	for _, r := range rows {
		autoRankSeq++
		if r.parseErr != "" {
			result.Skipped++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %s", r.rowLabel, r.parseErr))
			continue
		}

		candidate := r.entry
		if !r.rankProvided && candidate.Rank == 0 {
			candidate.Rank = autoRankSeq
		}
		if candidate.AvgEpisodeSec == 0 && candidate.TotalDurationMin > 0 && candidate.Episodes > 0 {
			candidate.AvgEpisodeSec = int(math.Round(candidate.TotalDurationMin * 60.0 / float64(candidate.Episodes)))
		}

		normalized, err := normalizeAndValidateEntry(candidate, now)
		if err != nil {
			result.Skipped++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %s", r.rowLabel, err.Error()))
			continue
		}

		// Match existing entry by explicit ID first, otherwise by (title, platform).
		matchIdx := -1
		if normalized.ID != "" {
			if idx, ok := idIndex[normalized.ID]; ok {
				matchIdx = idx
			}
		} else {
			if idx, ok := keyIndex[titlePlatformKey(normalized.Title, normalized.Platform)]; ok {
				matchIdx = idx
			}
		}

		if matchIdx >= 0 {
			existing := s.entries[matchIdx]
			if normalized.ID == "" {
				normalized.ID = existing.ID
			}
			if existing.CreatedAt != "" {
				normalized.CreatedAt = existing.CreatedAt
			} else {
				normalized.CreatedAt = now
			}
			normalized.UpdatedAt = now
			// Remove stale title+platform key if changed.
			oldTPKey := titlePlatformKey(existing.Title, existing.Platform)
			newTPKey := titlePlatformKey(normalized.Title, normalized.Platform)
			if oldTPKey != newTPKey {
				delete(keyIndex, oldTPKey)
			}
			s.entries[matchIdx] = normalized
			idIndex[normalized.ID] = matchIdx
			keyIndex[newTPKey] = matchIdx
			result.Updated++
		} else {
			if normalized.ID == "" {
				normalized.ID = generateEntryID()
			}
			if normalized.CreatedAt == "" {
				normalized.CreatedAt = now
			}
			normalized.UpdatedAt = now
			newIdx := len(s.entries)
			s.entries = append(s.entries, normalized)
			idIndex[normalized.ID] = newIdx
			keyIndex[titlePlatformKey(normalized.Title, normalized.Platform)] = newIdx
			result.Imported++
		}
	}

	if result.Imported > 0 || result.Updated > 0 {
		if err := s.saveLocked(); err != nil {
			s.entries = prev
			return ImportResult{Errors: []string{}}, err
		}
	}
	return result, nil
}

// ExportCSV generates a UTF-8 BOM CSV export with strict Excel CSV formula-injection neutralization.
func (s *Service) ExportCSV(filter FilterParams) ([]byte, error) {
	items := s.List(filter)

	var buf bytes.Buffer
	// Write UTF-8 BOM so Microsoft Excel detects UTF-8 Chinese/multilingual characters reliably.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})

	w := csv.NewWriter(&buf)
	headers := []string{
		"id", "rank", "title", "originalTitle", "platform", "region", "language",
		"theme", "subThemes", "episodes", "paywallEpisode", "avgEpisodeSec",
		"totalDurationMin", "heatScore", "viewsEst", "releaseDate", "rankDate", "notes",
	}
	if err := w.Write(headers); err != nil {
		return nil, fmt.Errorf("write csv header: %w", err)
	}

	for _, it := range items {
		row := []string{
			sanitizeCSVCell(it.ID),
			strconv.Itoa(it.Rank),
			sanitizeCSVCell(it.Title),
			sanitizeCSVCell(it.OriginalTitle),
			sanitizeCSVCell(it.Platform),
			sanitizeCSVCell(it.Region),
			sanitizeCSVCell(it.Language),
			sanitizeCSVCell(it.Theme),
			sanitizeCSVCell(strings.Join(it.SubThemes, " | ")),
			strconv.Itoa(it.Episodes),
			strconv.Itoa(it.PaywallEpisode),
			strconv.Itoa(it.AvgEpisodeSec),
			strconv.FormatFloat(effectiveTotalMin(it), 'f', 1, 64),
			strconv.FormatFloat(it.HeatScore, 'f', 1, 64),
			strconv.FormatInt(it.ViewsEst, 10),
			sanitizeCSVCell(it.ReleaseDate),
			sanitizeCSVCell(it.RankDate),
			sanitizeCSVCell(it.Notes),
		}
		if err := w.Write(row); err != nil {
			return nil, fmt.Errorf("write csv row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("flush csv writer: %w", err)
	}
	return buf.Bytes(), nil
}

// sanitizeCSVCell defends against Excel/Calc CSV formula injection by prefixing
// a single quote whenever the first character OR the first non-whitespace character
// is one of '=', '+', '-', '@', '\t', or '\r'.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	isDangerous := func(r rune) bool {
		switch r {
		case '=', '+', '-', '@', '\t', '\r':
			return true
		default:
			return false
		}
	}
	firstRune, _ := utf8.DecodeRuneInString(s)
	if isDangerous(firstRune) {
		return "'" + s
	}
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if trimmed != "" {
		r, _ := utf8.DecodeRuneInString(trimmed)
		if isDangerous(r) {
			return "'" + s
		}
	}
	return s
}

// ExportHTML generates a self-contained offline HTML5 analysis report with strict XSS escaping.
func (s *Service) ExportHTML(filter FilterParams) ([]byte, error) {
	items := s.List(filter)
	report := s.BuildAnalytics(filter)
	generatedAt := time.Now().Format("2006-01-02 15:04:05")

	var b strings.Builder
	b.Grow(16384)

	esc := html.EscapeString

	b.WriteString(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>海外短剧榜单四维分析报告 · 花花工具箱 6.0</title>
<style>
  :root {
    --bg: #0f172a;
    --panel: #1e293b;
    --panel-alt: #162033;
    --border: #334155;
    --text: #f1f5f9;
    --muted: #94a3b8;
    --accent: #38bdf8;
    --accent2: #a78bfa;
    --good: #34d399;
    --warn: #fbbf24;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 28px 20px 48px;
    background: var(--bg);
    color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
    line-height: 1.55;
  }
  .wrap { max-width: 1280px; margin: 0 auto; }
  .header {
    display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end; gap: 16px;
    padding: 24px 28px; background: linear-gradient(135deg, #1e293b 0%, #172554 100%);
    border: 1px solid var(--border); border-radius: 16px; margin-bottom: 22px;
  }
  .header h1 { margin: 0 0 6px; font-size: 24px; letter-spacing: 0.3px; }
  .header .sub { color: var(--muted); font-size: 13px; }
  .pills { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
  .pill {
    display: inline-block; padding: 3px 10px; border-radius: 999px;
    background: rgba(56,189,248,0.14); border: 1px solid rgba(56,189,248,0.35);
    color: #bae6fd; font-size: 12px;
  }
  .kpi-grid {
    display: grid; grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    gap: 14px; margin-bottom: 22px;
  }
  .kpi {
    background: var(--panel); border: 1px solid var(--border); border-radius: 14px; padding: 16px 18px;
  }
  .kpi .label { font-size: 12px; color: var(--muted); margin-bottom: 6px; }
  .kpi .val { font-size: 22px; font-weight: 700; color: var(--text); }
  .kpi .sub { font-size: 12px; color: var(--accent); margin-top: 4px; }
  .section {
    background: var(--panel); border: 1px solid var(--border); border-radius: 16px;
    padding: 20px 22px; margin-bottom: 22px;
  }
  .section h2 { margin: 0 0 14px; font-size: 17px; display: flex; align-items: center; gap: 8px; }
  .insights { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 14px; }
  .insight {
    background: var(--panel-alt); border: 1px solid var(--border); border-radius: 12px; padding: 14px 16px;
  }
  .insight .top { display: flex; justify-content: space-between; align-items: center; gap: 8px; margin-bottom: 6px; }
  .badge {
    font-size: 11px; padding: 2px 8px; border-radius: 999px;
    background: rgba(167,139,250,0.18); color: #ddd6fe; border: 1px solid rgba(167,139,250,0.35);
    white-space: nowrap;
  }
  .insight h3 { margin: 0 0 6px; font-size: 14px; color: #f8fafc; }
  .insight p { margin: 0; font-size: 13px; color: var(--muted); }
  .grid-2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(420px, 1fr)); gap: 18px; }
  .grid-3 { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px; }
  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th, td { padding: 9px 10px; text-align: left; border-bottom: 1px solid var(--border); vertical-align: middle; }
  th { color: #cbd5e1; font-weight: 600; background: rgba(15,23,42,0.55); white-space: nowrap; }
  tr:hover td { background: rgba(56,189,248,0.05); }
  .num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .bar-wrap { display: inline-flex; align-items: center; gap: 8px; min-width: 110px; }
  .bar { height: 7px; border-radius: 999px; background: linear-gradient(90deg, var(--accent), var(--accent2)); }
  .heat-cell { text-align: center; border-radius: 6px; font-size: 12px; white-space: nowrap; }
  .muted { color: var(--muted); }
  .footer { text-align: center; color: var(--muted); font-size: 12px; margin-top: 24px; }
  @media print {
    body { background: #fff; color: #111827; padding: 12px; }
    .header, .kpi, .section, .insight { background: #fff; border-color: #d1d5db; color: #111827; }
    th { background: #f3f4f6; color: #111827; }
    .muted, .header .sub, .kpi .label, .insight p { color: #4b5563; }
  }
</style>
</head>
<body>
<div class="wrap">
`)

	// Header + active filters
	b.WriteString(`<div class="header"><div>`)
	b.WriteString(`<h1>海外短剧榜单四维分析报告</h1>`)
	fmt.Fprintf(&b, `<div class="sub">花花工具箱 6.0 · 平台 × 主题 × 集数 × 时长深度洞察 · 生成时间：%s</div>`, esc(generatedAt))
	filterPills := describeFilterPills(filter)
	if len(filterPills) > 0 {
		b.WriteString(`<div class="pills">`)
		for _, pill := range filterPills {
			fmt.Fprintf(&b, `<span class="pill">%s</span>`, esc(pill))
		}
		b.WriteString(`</div>`)
	}
	fmt.Fprintf(&b, `</div><div class="sub">纳入统计剧目：<strong>%d</strong> 部 · 覆盖平台：<strong>%d</strong> 个 · 覆盖题材：<strong>%d</strong> 类</div></div>`,
		report.Summary.TotalShows, report.Summary.PlatformCount, report.Summary.ThemeCount)

	// KPI Grid
	sm := report.Summary
	b.WriteString(`<div class="kpi-grid">`)
	writeHTMLKPI(&b, "上榜剧目总数", fmt.Sprintf("%d 部", sm.TotalShows), fmt.Sprintf("覆盖 %d 平台 / %d 题材", sm.PlatformCount, sm.ThemeCount))
	writeHTMLKPI(&b, "平均综合热度", fmt.Sprintf("%.1f", sm.AvgHeatScore), fmt.Sprintf("头号平台 %s (%.1f%%)", defaultDash(sm.TopPlatform), sm.TopPlatformShare))
	writeHTMLKPI(&b, "集数均值 / 中位数", fmt.Sprintf("%.1f / %.1f 集", sm.AvgEpisodes, sm.MedianEpisodes), fmt.Sprintf("平均付费卡点 第 %.1f 集", sm.AvgPaywallEpisode))
	writeHTMLKPI(&b, "单集时长均值 / 中位数", fmt.Sprintf("%.1f / %.1f 秒", sm.AvgEpisodeSec, sm.MedianEpisodeSec), fmt.Sprintf("平均整剧 %.1f 分钟", sm.AvgTotalDurationMin))
	writeHTMLKPI(&b, "头号爆款主题", defaultDash(sm.TopTheme), fmt.Sprintf("题材占比 %.1f%%", sm.TopThemeShare))
	b.WriteString(`</div>`)

	// Insights section
	if len(report.Insights) > 0 {
		b.WriteString(`<div class="section"><h2>选品与立项策略洞察</h2><div class="insights">`)
		for _, ins := range report.Insights {
			fmt.Fprintf(&b, `<div class="insight"><div class="top"><span class="badge">%s</span><span class="badge">%s</span></div><h3>%s</h3><p>%s</p></div>`,
				esc(categoryLabel(ins.Category)), esc(ins.MetricBadge), esc(ins.Title), esc(ins.Detail))
		}
		b.WriteString(`</div></div>`)
	}

	// Platform & Theme summary tables side by side
	b.WriteString(`<div class="grid-2">`)

	// Platform table
	b.WriteString(`<div class="section"><h2>维度一：海外平台分布</h2><div class="table-wrap"><table><thead><tr><th>平台</th><th class="num">剧目数</th><th>占比</th><th class="num">均热</th><th class="num">均排名</th><th class="num">均集数</th><th class="num">单集(秒)</th><th class="num">整剧(分)</th><th>主力题材</th></tr></thead><tbody>`)
	for _, p := range report.ByPlatform {
		wPct := clampPct(p.SharePct)
		fmt.Fprintf(&b, `<tr><td><strong>%s</strong></td><td class="num">%d</td><td><span class="bar-wrap"><span class="bar" style="width:%.0fpx"></span><span>%.1f%%</span></span></td><td class="num">%.1f</td><td class="num">#%.1f</td><td class="num">%.1f</td><td class="num">%.1f</td><td class="num">%.1f</td><td>%s</td></tr>`,
			esc(p.Platform), p.Count, math.Max(4, wPct*0.9), p.SharePct, p.AvgHeat, p.AvgRank, p.AvgEpisodes, p.AvgEpisodeSec, p.AvgTotalMin, esc(p.TopTheme))
	}
	b.WriteString(`</tbody></table></div></div>`)

	// Theme table
	b.WriteString(`<div class="section"><h2>维度二：主流题材分布</h2><div class="table-wrap"><table><thead><tr><th>主主题</th><th class="num">剧目数</th><th>占比</th><th class="num">均热</th><th class="num">均集数</th><th class="num">单集(秒)</th><th class="num">整剧(分)</th><th>头号平台</th></tr></thead><tbody>`)
	for _, t := range report.ByTheme {
		wPct := clampPct(t.SharePct)
		fmt.Fprintf(&b, `<tr><td><strong>%s</strong></td><td class="num">%d</td><td><span class="bar-wrap"><span class="bar" style="width:%.0fpx"></span><span>%.1f%%</span></span></td><td class="num">%.1f</td><td class="num">%.1f</td><td class="num">%.1f</td><td class="num">%.1f</td><td>%s</td></tr>`,
			esc(t.Theme), t.Count, math.Max(4, wPct*0.9), t.SharePct, t.AvgHeat, t.AvgEpisodes, t.AvgEpisodeSec, t.AvgTotalMin, esc(t.TopPlatform))
	}
	b.WriteString(`</tbody></table></div></div></div>`)

	// Episode, Single-Episode Duration, and Total Duration Buckets
	b.WriteString(`<div class="grid-3">`)
	writeHTMLBucketSection(&b, "维度三：总集数分布", report.EpisodeBuckets)
	writeHTMLBucketSection(&b, "维度四：单集时长分布", report.DurationBuckets)
	writeHTMLBucketSection(&b, "整剧总时长分布", report.TotalDurationBuckets)
	b.WriteString(`</div>`)

	// Cross Heatmap Matrix (Platform x Theme)
	if len(report.PlatformThemeMatrix.Platforms) > 0 && len(report.PlatformThemeMatrix.Themes) > 0 {
		cellLookup := make(map[string]MatrixCell, len(report.PlatformThemeMatrix.Cells))
		maxCnt := 1
		for _, c := range report.PlatformThemeMatrix.Cells {
			cellLookup[c.Platform+"\x00"+c.Theme] = c
			if c.Count > maxCnt {
				maxCnt = c.Count
			}
		}
		b.WriteString(`<div class="section"><h2>平台 × 主题交叉热力矩阵</h2><div class="table-wrap"><table><thead><tr><th>平台 \ 主题</th>`)
		for _, th := range report.PlatformThemeMatrix.Themes {
			fmt.Fprintf(&b, `<th class="num">%s</th>`, esc(th))
		}
		b.WriteString(`</tr></thead><tbody>`)
		for _, pl := range report.PlatformThemeMatrix.Platforms {
			fmt.Fprintf(&b, `<tr><td><strong>%s</strong></td>`, esc(pl))
			for _, th := range report.PlatformThemeMatrix.Themes {
				c, ok := cellLookup[pl+"\x00"+th]
				if !ok || c.Count == 0 {
					b.WriteString(`<td class="heat-cell muted">-</td>`)
				} else {
					alpha := 0.16 + 0.54*(float64(c.Count)/float64(maxCnt))
					fmt.Fprintf(&b, `<td class="heat-cell" style="background:rgba(56,189,248,%.2f)"><strong>%d部</strong><br><span class="muted">热%.1f</span></td>`,
						alpha, c.Count, c.AvgHeat)
				}
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</tbody></table></div></div>`)
	}

	// Full Ranking Detail Table
	b.WriteString(`<div class="section"><h2>完整海外剧榜单明细</h2><div class="table-wrap"><table><thead><tr><th class="num">排名</th><th>剧名 / 原名</th><th>平台</th><th>地区 / 语种</th><th>主主题 / 子标签</th><th class="num">热度</th><th class="num">预估播放</th><th class="num">集数 / 卡点</th><th class="num">单集 / 总时长</th><th>榜单日期</th><th>分析备注</th></tr></thead><tbody>`)
	for _, it := range items {
		origHTML := ""
		if it.OriginalTitle != "" {
			origHTML = fmt.Sprintf(`<div class="muted">%s</div>`, esc(it.OriginalTitle))
		}
		subHTML := ""
		if len(it.SubThemes) > 0 {
			subHTML = fmt.Sprintf(`<div class="muted">%s</div>`, esc(strings.Join(it.SubThemes, " / ")))
		}
		paywallText := "-"
		if it.PaywallEpisode > 0 {
			paywallText = fmt.Sprintf("第%d集", it.PaywallEpisode)
		}
		fmt.Fprintf(&b, `<tr><td class="num"><strong>#%d</strong></td><td><strong>%s</strong>%s</td><td>%s</td><td>%s / %s</td><td>%s%s</td><td class="num">%.1f</td><td class="num">%s</td><td class="num">%d集 / %s</td><td class="num">%d秒 / %.1f分</td><td>%s</td><td>%s</td></tr>`,
			it.Rank,
			esc(it.Title), origHTML,
			esc(it.Platform),
			esc(it.Region), esc(it.Language),
			esc(it.Theme), subHTML,
			it.HeatScore,
			esc(formatViewsEst(it.ViewsEst)),
			it.Episodes, esc(paywallText),
			it.AvgEpisodeSec, effectiveTotalMin(it),
			esc(it.RankDate),
			esc(it.Notes),
		)
	}
	b.WriteString(`</tbody></table></div></div>`)

	b.WriteString(`<div class="footer">花花工具箱 6.0 · 海外短剧榜单四维分析离线报告（所有字段均已安全转义，支持浏览器离线查阅与打印导出 PDF）</div></div></body></html>`)
	return []byte(b.String()), nil
}

func writeHTMLKPI(b *strings.Builder, label, val, sub string) {
	fmt.Fprintf(b, `<div class="kpi"><div class="label">%s</div><div class="val">%s</div><div class="sub">%s</div></div>`,
		html.EscapeString(label), html.EscapeString(val), html.EscapeString(sub))
}

func writeHTMLBucketSection(b *strings.Builder, title string, buckets []BucketStat) {
	fmt.Fprintf(b, `<div class="section"><h2>%s</h2><div class="table-wrap"><table><thead><tr><th>区间</th><th class="num">数量</th><th>占比</th><th class="num">均热</th><th class="num">均卡点</th></tr></thead><tbody>`,
		html.EscapeString(title))
	for _, bk := range buckets {
		wPct := clampPct(bk.SharePct)
		paywall := "-"
		if bk.AvgPaywall > 0 {
			paywall = fmt.Sprintf("第%.1f集", bk.AvgPaywall)
		}
		fmt.Fprintf(b, `<tr><td><strong>%s</strong></td><td class="num">%d</td><td><span class="bar-wrap"><span class="bar" style="width:%.0fpx"></span><span>%.1f%%</span></span></td><td class="num">%.1f</td><td class="num">%s</td></tr>`,
			html.EscapeString(bk.Label), bk.Count, math.Max(2, wPct*0.75), bk.SharePct, bk.AvgHeat, html.EscapeString(paywall))
	}
	b.WriteString(`</tbody></table></div></div>`)
}

func describeFilterPills(f FilterParams) []string {
	var pills []string
	if v := strings.TrimSpace(f.Platform); v != "" {
		pills = append(pills, "平台: "+v)
	}
	if v := strings.TrimSpace(f.Theme); v != "" {
		pills = append(pills, "主题: "+v)
	}
	if v := strings.TrimSpace(f.Region); v != "" {
		pills = append(pills, "地区: "+v)
	}
	if v := strings.TrimSpace(f.Language); v != "" {
		pills = append(pills, "语种: "+v)
	}
	if f.MinEpisodes > 0 || f.MaxEpisodes > 0 {
		pills = append(pills, fmt.Sprintf("集数: %d~%d", f.MinEpisodes, f.MaxEpisodes))
	}
	if f.MinEpSec > 0 || f.MaxEpSec > 0 {
		pills = append(pills, fmt.Sprintf("单集秒数: %d~%d", f.MinEpSec, f.MaxEpSec))
	}
	if v := strings.TrimSpace(f.Search); v != "" {
		pills = append(pills, "关键词: "+v)
	}
	if v := strings.TrimSpace(f.DateFrom); v != "" {
		pills = append(pills, "起始日期: "+v)
	}
	if v := strings.TrimSpace(f.DateTo); v != "" {
		pills = append(pills, "截止日期: "+v)
	}
	return pills
}

func categoryLabel(cat string) string {
	switch cat {
	case "platform":
		return "平台策略"
	case "episodes":
		return "集数策略"
	case "duration":
		return "时长策略"
	case "theme":
		return "题材策略"
	default:
		return cat
	}
}

func formatViewsEst(v int64) string {
	if v <= 0 {
		return "-"
	}
	if v >= 100_000_000 {
		return fmt.Sprintf("%.2f亿", float64(v)/100_000_000.0)
	}
	if v >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(v)/1_000_000.0)
	}
	if v >= 10_000 {
		return fmt.Sprintf("%.1f万", float64(v)/10_000.0)
	}
	return strconv.FormatInt(v, 10)
}

func defaultDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// =========================================================================
// Validation, Filtering, Sorting & Math Helpers
// =========================================================================

func normalizeAndValidateEntry(in DramaRankEntry, nowRFC3339 string) (DramaRankEntry, error) {
	e := in.Clone()
	e.ID = strings.TrimSpace(e.ID)
	e.Title = strings.TrimSpace(e.Title)
	e.OriginalTitle = strings.TrimSpace(e.OriginalTitle)
	e.Platform = strings.TrimSpace(e.Platform)
	e.Region = strings.TrimSpace(e.Region)
	e.Language = strings.TrimSpace(e.Language)
	e.Theme = strings.TrimSpace(e.Theme)
	e.ReleaseDate = strings.TrimSpace(e.ReleaseDate)
	e.RankDate = strings.TrimSpace(e.RankDate)
	e.Notes = strings.TrimSpace(e.Notes)

	if e.Title == "" {
		return DramaRankEntry{}, fmt.Errorf("%w: title 剧名必填", ErrInvalidInput)
	}
	if e.Platform == "" {
		return DramaRankEntry{}, fmt.Errorf("%w: platform 平台必填", ErrInvalidInput)
	}
	if e.Theme == "" {
		return DramaRankEntry{}, fmt.Errorf("%w: theme 主主题必填", ErrInvalidInput)
	}
	if e.Episodes < 1 || e.Episodes > 500 {
		return DramaRankEntry{}, fmt.Errorf("%w: episodes 总集数必须在 1~500 之间", ErrInvalidInput)
	}
	if e.AvgEpisodeSec < 10 || e.AvgEpisodeSec > 3600 {
		return DramaRankEntry{}, fmt.Errorf("%w: avgEpisodeSec 单集时长必须在 10~3600 秒之间", ErrInvalidInput)
	}
	if e.Rank < 1 {
		return DramaRankEntry{}, fmt.Errorf("%w: rank 榜单排名必须 >= 1", ErrInvalidInput)
	}
	if e.PaywallEpisode < 0 || e.PaywallEpisode > e.Episodes {
		return DramaRankEntry{}, fmt.Errorf("%w: paywallEpisode 付费卡点必须在 0~%d 之间", ErrInvalidInput, e.Episodes)
	}
	if math.IsNaN(e.HeatScore) || math.IsInf(e.HeatScore, 0) || e.HeatScore < 0 {
		return DramaRankEntry{}, fmt.Errorf("%w: heatScore 热度指数不能为负数或非法数值", ErrInvalidInput)
	}
	if e.ViewsEst < 0 {
		return DramaRankEntry{}, fmt.Errorf("%w: viewsEst 预估播放量不能为负数", ErrInvalidInput)
	}
	if math.IsNaN(e.TotalDurationMin) || math.IsInf(e.TotalDurationMin, 0) || e.TotalDurationMin < 0 {
		return DramaRankEntry{}, fmt.Errorf("%w: totalDurationMin 总时长不能为负数或非法数值", ErrInvalidInput)
	}
	if e.TotalDurationMin == 0 {
		e.TotalDurationMin = round1(float64(e.Episodes*e.AvgEpisodeSec) / 60.0)
	} else {
		e.TotalDurationMin = round1(e.TotalDurationMin)
	}
	e.HeatScore = round1(e.HeatScore)

	if e.Region == "" {
		e.Region = "Global"
	}
	if e.Language == "" {
		e.Language = "English"
	}

	if e.ReleaseDate != "" {
		norm, err := normalizeDateString(e.ReleaseDate)
		if err != nil {
			return DramaRankEntry{}, fmt.Errorf("%w: releaseDate 格式需为 YYYY-MM-DD", ErrInvalidInput)
		}
		e.ReleaseDate = norm
	}
	if e.RankDate != "" {
		norm, err := normalizeDateString(e.RankDate)
		if err != nil {
			return DramaRankEntry{}, fmt.Errorf("%w: rankDate 格式需为 YYYY-MM-DD", ErrInvalidInput)
		}
		e.RankDate = norm
	} else {
		if len(nowRFC3339) >= 10 {
			e.RankDate = nowRFC3339[:10]
		} else {
			e.RankDate = time.Now().UTC().Format("2006-01-02")
		}
	}

	// Clean and deduplicate subThemes.
	cleanSubs := make([]string, 0, len(e.SubThemes))
	seenSub := make(map[string]struct{}, len(e.SubThemes))
	for _, st := range e.SubThemes {
		st = strings.TrimSpace(st)
		if st == "" {
			continue
		}
		low := strings.ToLower(st)
		if _, dup := seenSub[low]; dup {
			continue
		}
		seenSub[low] = struct{}{}
		cleanSubs = append(cleanSubs, st)
	}
	e.SubThemes = cleanSubs

	return e, nil
}

func normalizeDateString(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) >= 10 {
		// Accept RFC3339 timestamps by checking prefix first.
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, ".", "-")
	for _, layout := range []string{"2006-01-02", "2006-1-2", "2006-01-2", "2006-1-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("invalid date %q", raw)
}

func filterEntries(entries []DramaRankEntry, f FilterParams) []DramaRankEntry {
	plat := normalizeFilterToken(f.Platform)
	theme := normalizeFilterToken(f.Theme)
	region := normalizeFilterToken(f.Region)
	lang := normalizeFilterToken(f.Language)
	search := strings.ToLower(strings.TrimSpace(f.Search))
	dateFrom := strings.TrimSpace(f.DateFrom)
	dateTo := strings.TrimSpace(f.DateTo)

	out := make([]DramaRankEntry, 0, len(entries))
	for _, it := range entries {
		if plat != "" && !strings.EqualFold(it.Platform, plat) {
			continue
		}
		if theme != "" && !strings.EqualFold(it.Theme, theme) {
			continue
		}
		if region != "" && !strings.EqualFold(it.Region, region) {
			continue
		}
		if lang != "" && !strings.EqualFold(it.Language, lang) {
			continue
		}
		if f.MinEpisodes > 0 && it.Episodes < f.MinEpisodes {
			continue
		}
		if f.MaxEpisodes > 0 && it.Episodes > f.MaxEpisodes {
			continue
		}
		if f.MinEpSec > 0 && it.AvgEpisodeSec < f.MinEpSec {
			continue
		}
		if f.MaxEpSec > 0 && it.AvgEpisodeSec > f.MaxEpSec {
			continue
		}
		if dateFrom != "" || dateTo != "" {
			effDate := it.RankDate
			if effDate == "" {
				effDate = it.ReleaseDate
			}
			if effDate == "" {
				continue
			}
			if dateFrom != "" && effDate < dateFrom {
				continue
			}
			if dateTo != "" && effDate > dateTo {
				continue
			}
		}
		if search != "" && !matchesSearch(it, search) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func normalizeFilterToken(v string) string {
	t := strings.TrimSpace(v)
	if t == "" || strings.EqualFold(t, "all") || t == "全部" {
		return ""
	}
	return t
}

func matchesSearch(it DramaRankEntry, q string) bool {
	fields := []string{
		it.ID, it.Title, it.OriginalTitle, it.Platform,
		it.Region, it.Language, it.Theme, it.Notes,
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	for _, st := range it.SubThemes {
		if strings.Contains(strings.ToLower(st), q) {
			return true
		}
	}
	return false
}

func sortEntries(entries []DramaRankEntry, sortBy, sortDir string) {
	by := strings.ToLower(strings.TrimSpace(sortBy))
	dir := strings.ToLower(strings.TrimSpace(sortDir))
	if by == "" {
		by = "rank"
	}
	if dir != "asc" && dir != "desc" {
		if by == "rank" {
			dir = "asc"
		} else {
			dir = "desc"
		}
	}
	asc := dir == "asc"

	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		var cmp int
		switch by {
		case "rank":
			cmp = cmpInt(a.Rank, b.Rank)
		case "heat", "heatscore", "heat_score":
			cmp = cmpFloat(a.HeatScore, b.HeatScore)
		case "episodes", "episode", "totalepisodes":
			cmp = cmpInt(a.Episodes, b.Episodes)
		case "avgepisodesec", "avg_episode_sec", "episodesec":
			cmp = cmpInt(a.AvgEpisodeSec, b.AvgEpisodeSec)
		case "totaldurationmin", "total_duration_min", "totalmin":
			cmp = cmpFloat(effectiveTotalMin(a), effectiveTotalMin(b))
		case "views", "viewsest", "views_est":
			if a.ViewsEst < b.ViewsEst {
				cmp = -1
			} else if a.ViewsEst > b.ViewsEst {
				cmp = 1
			}
		case "rankdate", "rank_date":
			cmp = strings.Compare(a.RankDate, b.RankDate)
		case "releasedate", "release_date":
			cmp = strings.Compare(a.ReleaseDate, b.ReleaseDate)
		default:
			cmp = cmpInt(a.Rank, b.Rank)
		}
		if cmp != 0 {
			if asc {
				return cmp < 0
			}
			return cmp > 0
		}
		// Deterministic tie-breakers: higher heat, better rank, lexicographical ID.
		if a.HeatScore != b.HeatScore {
			return a.HeatScore > b.HeatScore
		}
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		return a.ID < b.ID
	})
}

func buildFilterOptions(entries []DramaRankEntry) FilterOptions {
	platSet := make(map[string]struct{})
	themeSet := make(map[string]struct{})
	regSet := make(map[string]struct{})
	langSet := make(map[string]struct{})
	for _, e := range entries {
		if e.Platform != "" {
			platSet[e.Platform] = struct{}{}
		}
		if e.Theme != "" {
			themeSet[e.Theme] = struct{}{}
		}
		if e.Region != "" {
			regSet[e.Region] = struct{}{}
		}
		if e.Language != "" {
			langSet[e.Language] = struct{}{}
		}
	}
	return FilterOptions{
		Platforms: sortedSetKeys(platSet),
		Themes:    sortedSetKeys(themeSet),
		Regions:   sortedSetKeys(regSet),
		Languages: sortedSetKeys(langSet),
	}
}

func sortedSetKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func pickTopKey(counts map[string]int, heatSums map[string]float64) string {
	bestKey := ""
	bestCnt := -1
	bestAvgHeat := -1.0
	for k, c := range counts {
		avgH := 0.0
		if c > 0 {
			avgH = heatSums[k] / float64(c)
		}
		if c > bestCnt || (c == bestCnt && avgH > bestAvgHeat) || (c == bestCnt && avgH == bestAvgHeat && (bestKey == "" || k < bestKey)) {
			bestKey = k
			bestCnt = c
			bestAvgHeat = avgH
		}
	}
	return bestKey
}

func pickLeadingBucket(buckets []BucketStat) BucketStat {
	if len(buckets) == 0 {
		return BucketStat{}
	}
	best := buckets[0]
	for _, b := range buckets[1:] {
		if b.Count > best.Count || (b.Count == best.Count && b.AvgHeat > best.AvgHeat) {
			best = b
		}
	}
	return best
}

func pickHottestBucket(buckets []BucketStat) BucketStat {
	var best BucketStat
	for _, b := range buckets {
		if b.Count == 0 {
			continue
		}
		if best.Count == 0 || b.AvgHeat > best.AvgHeat || (b.AvgHeat == best.AvgHeat && b.Count > best.Count) {
			best = b
		}
	}
	return best
}

func effectiveTotalMin(e DramaRankEntry) float64 {
	if e.TotalDurationMin > 0 {
		return round1(e.TotalDurationMin)
	}
	if e.Episodes > 0 && e.AvgEpisodeSec > 0 {
		return round1(float64(e.Episodes*e.AvgEpisodeSec) / 60.0)
	}
	return 0
}

func calcMedianInt(vals []int) float64 {
	n := len(vals)
	if n == 0 {
		return 0
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	if n%2 == 1 {
		return float64(cp[n/2])
	}
	return round1(float64(cp[n/2-1]+cp[n/2]) / 2.0)
}

func round1(v float64) float64 {
	return math.Round(v*10.0) / 10.0
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func cmpFloat(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func titlePlatformKey(title, platform string) string {
	return strings.ToLower(strings.TrimSpace(title)) + "\x00" + strings.ToLower(strings.TrimSpace(platform))
}

func generateEntryID() string {
	return fmt.Sprintf("ovr_%d_%s", time.Now().UnixMilli(), randomHex(4))
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

// =========================================================================
// Bulk Import Parsers (CSV / TSV / JSON with Bilingual Header Recognition)
// =========================================================================

type importedRowSpec struct {
	rowLabel     string
	entry        DramaRankEntry
	rankProvided bool
	parseErr     string
}

func firstNonEmptyLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			return line
		}
	}
	return ""
}

func parseDelimitedImportRows(content string, delim rune) ([]importedRowSpec, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	r := csv.NewReader(strings.NewReader(normalized))
	r.Comma = delim
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%w: 解析 CSV/TSV 失败: %v", ErrInvalidInput, err)
	}
	// Strip completely empty lines.
	nonEmpty := make([][]string, 0, len(records))
	for _, rec := range records {
		if isRecordEmpty(rec) {
			continue
		}
		nonEmpty = append(nonEmpty, rec)
	}
	if len(nonEmpty) < 2 {
		return nil, fmt.Errorf("%w: CSV/TSV 至少需要包含表头和 1 行数据", ErrInvalidInput)
	}

	headerRow := nonEmpty[0]
	colMap := make(map[int]string, len(headerRow))
	recognized := 0
	for idx, rawH := range headerRow {
		if canonical := mapCanonicalField(rawH); canonical != "" {
			colMap[idx] = canonical
			recognized++
		}
	}
	if recognized == 0 {
		return nil, fmt.Errorf("%w: 无法识别 CSV/TSV 表头，请包含如 剧名/title、平台/platform、集数/episodes、单集时长/avgEpisodeSec、主题/theme 等列", ErrInvalidInput)
	}

	out := make([]importedRowSpec, 0, len(nonEmpty)-1)
	for i := 1; i < len(nonEmpty); i++ {
		rec := nonEmpty[i]
		kv := make(map[string]any, len(colMap))
		for colIdx, field := range colMap {
			if colIdx < len(rec) {
				val := strings.TrimSpace(rec[colIdx])
				if val != "" {
					kv[field] = val
				}
			}
		}
		spec := decodeMapToRowSpec(fmt.Sprintf("第 %d 行", i+1), kv)
		out = append(out, spec)
	}
	return out, nil
}

func isRecordEmpty(rec []string) bool {
	for _, cell := range rec {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func parseJSONImportRows(content string) ([]importedRowSpec, error) {
	var rawList []map[string]any
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rawList); err != nil {
			return nil, fmt.Errorf("%w: 解析 JSON 数组失败: %v", ErrInvalidInput, err)
		}
	} else {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("%w: 解析 JSON 对象失败: %v", ErrInvalidInput, err)
		}
		var unwrapped bool
		for _, wrapperKey := range []string{"items", "entries", "data", "list"} {
			if rawArr, ok := obj[wrapperKey]; ok {
				if err := json.Unmarshal(rawArr, &rawList); err != nil {
					return nil, fmt.Errorf("%w: 解析 JSON 字段 %q 失败: %v", ErrInvalidInput, wrapperKey, err)
				}
				unwrapped = true
				break
			}
		}
		if !unwrapped {
			var single map[string]any
			if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
				return nil, fmt.Errorf("%w: 解析 JSON 单条对象失败: %v", ErrInvalidInput, err)
			}
			rawList = []map[string]any{single}
		}
	}

	if len(rawList) == 0 {
		return nil, fmt.Errorf("%w: JSON 数据为空", ErrInvalidInput)
	}

	out := make([]importedRowSpec, 0, len(rawList))
	for idx, rawItem := range rawList {
		kv := make(map[string]any, len(rawItem))
		for k, v := range rawItem {
			if canonical := mapCanonicalField(k); canonical != "" {
				kv[canonical] = v
			}
		}
		out = append(out, decodeMapToRowSpec(fmt.Sprintf("第 %d 条", idx+1), kv))
	}
	return out, nil
}

func decodeMapToRowSpec(rowLabel string, kv map[string]any) importedRowSpec {
	spec := importedRowSpec{rowLabel: rowLabel}
	var e DramaRankEntry

	e.ID = anyToString(kv["id"])
	e.Title = anyToString(kv["title"])
	e.OriginalTitle = anyToString(kv["originalTitle"])
	e.Platform = anyToString(kv["platform"])
	e.Region = anyToString(kv["region"])
	e.Language = anyToString(kv["language"])
	e.Theme = anyToString(kv["theme"])
	e.ReleaseDate = anyToString(kv["releaseDate"])
	e.RankDate = anyToString(kv["rankDate"])
	e.Notes = anyToString(kv["notes"])
	e.SubThemes = anyToStringSlice(kv["subThemes"])

	if raw, ok := kv["rank"]; ok && !isBlankAny(raw) {
		spec.rankProvided = true
		v, err := parseFlexibleInt(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("rank 数值格式错误: %v", raw)
			return spec
		}
		e.Rank = v
	}
	if raw, ok := kv["heatScore"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleFloat(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("heatScore 数值格式错误: %v", raw)
			return spec
		}
		e.HeatScore = v
	}
	if raw, ok := kv["viewsEst"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleViews(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("viewsEst 数值格式错误: %v", raw)
			return spec
		}
		e.ViewsEst = v
	}
	if raw, ok := kv["episodes"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleInt(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("episodes 数值格式错误: %v", raw)
			return spec
		}
		e.Episodes = v
	}
	if raw, ok := kv["paywallEpisode"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleInt(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("paywallEpisode 数值格式错误: %v", raw)
			return spec
		}
		e.PaywallEpisode = v
	}
	if raw, ok := kv["avgEpisodeSec"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleInt(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("avgEpisodeSec 数值格式错误: %v", raw)
			return spec
		}
		e.AvgEpisodeSec = v
	}
	if raw, ok := kv["totalDurationMin"]; ok && !isBlankAny(raw) {
		v, err := parseFlexibleFloat(raw)
		if err != nil {
			spec.parseErr = fmt.Sprintf("totalDurationMin 数值格式错误: %v", raw)
			return spec
		}
		e.TotalDurationMin = v
	}

	spec.entry = e
	return spec
}

var headerCleanupReplacer = strings.NewReplacer(
	" ", "",
	"_", "",
	"-", "",
	"/", "",
	":", "",
	"：", "",
	"\t", "",
)

func mapCanonicalField(rawHeader string) string {
	h := strings.TrimSpace(strings.TrimPrefix(rawHeader, "\uFEFF"))
	h = strings.ToLower(h)
	// Strip bracketed unit hints like (秒), （分钟）, [min]
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}, {"[", "]"}} {
		for {
			l := strings.Index(h, pair[0])
			r := strings.Index(h, pair[1])
			if l >= 0 && r > l {
				h = h[:l] + h[r+len(pair[1]):]
			} else {
				break
			}
		}
	}
	h = headerCleanupReplacer.Replace(h)

	switch h {
	case "id", "编号", "剧目id", "剧id":
		return "id"
	case "title", "剧名", "剧目", "片名", "名称", "中文名", "中文剧名", "剧集名称", "name", "drama", "dramatitle":
		return "title"
	case "originaltitle", "原名", "英文名", "英文剧名", "外文名", "englishname", "englishtitle", "origtitle":
		return "originalTitle"
	case "platform", "平台", "渠道", "app", "播出平台", "海外平台", "上线平台":
		return "platform"
	case "region", "地区", "区域", "市场", "国家", "country", "market":
		return "region"
	case "language", "语种", "语言", "lang":
		return "language"
	case "rank", "排名", "名次", "榜单排名", "ranking", "top", "no", "位次":
		return "rank"
	case "heatscore", "heat", "热度", "热度指数", "综合热度", "指数", "score", "热力值", "热度分":
		return "heatScore"
	case "viewsest", "views", "播放量", "预估播放量", "观看量", "playcount", "播放":
		return "viewsEst"
	case "episodes", "episode", "集数", "总集数", "ep", "eps", "episodecount", "totalepisodes":
		return "episodes"
	case "paywallepisode", "paywall", "卡点", "付费卡点", "卡点集数", "付费集", "付费集数", "解锁集数":
		return "paywallEpisode"
	case "avgepisodesec", "epsec", "单集时长", "单集秒数", "平均单集时长", "单集平均时长", "时长秒", "durationsec", "episodesec", "单集时长秒":
		return "avgEpisodeSec"
	case "totaldurationmin", "totalmin", "总时长", "整剧时长", "整剧总时长", "总时长分钟", "durationmin", "totalduration":
		return "totalDurationMin"
	case "theme", "主题", "题材", "主主题", "主题材", "类型", "genre", "category":
		return "theme"
	case "subthemes", "subtheme", "子题材", "子主题", "标签", "题材标签", "子标签", "tags":
		return "subThemes"
	case "releasedate", "上线日期", "发布日期", "首播日期", "播出日期":
		return "releaseDate"
	case "rankdate", "榜单日期", "采集日期", "上榜日期", "日期", "date", "statdate":
		return "rankDate"
	case "notes", "note", "备注", "分析备注", "说明", "点评", "remark":
		return "notes"
	default:
		return ""
	}
}

func isBlankAny(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func anyToString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

func anyToStringSlice(v any) []string {
	if v == nil {
		return []string{}
	}
	switch t := v.(type) {
	case []string:
		return append([]string(nil), t...)
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s := anyToString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		parts := strings.FieldsFunc(t, func(r rune) bool {
			return r == '|' || r == ';' || r == '；' || r == '、' || r == ',' || r == '，'
		})
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	default:
		return []string{}
	}
}

func parseFlexibleInt(v any) (int, error) {
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return 0, fmt.Errorf("non-finite float")
		}
		return int(math.Round(t)), nil
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case string:
		s := cleanNumericString(t)
		if s == "" {
			return 0, fmt.Errorf("empty")
		}
		if iv, err := strconv.Atoi(s); err == nil {
			return iv, nil
		}
		fv, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, err
		}
		return int(math.Round(fv)), nil
	default:
		return 0, fmt.Errorf("unsupported type")
	}
}

func parseFlexibleFloat(v any) (float64, error) {
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return 0, fmt.Errorf("non-finite float")
		}
		return t, nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	case string:
		s := cleanNumericString(t)
		if s == "" {
			return 0, fmt.Errorf("empty")
		}
		return strconv.ParseFloat(s, 64)
	default:
		return 0, fmt.Errorf("unsupported type")
	}
}

func parseFlexibleViews(v any) (int64, error) {
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return 0, fmt.Errorf("non-finite float")
		}
		return int64(math.Round(t)), nil
	case int:
		return int64(t), nil
	case int64:
		return t, nil
	case string:
		s := strings.TrimSpace(strings.ReplaceAll(t, ",", ""))
		if s == "" {
			return 0, fmt.Errorf("empty")
		}
		mult := 1.0
		upper := strings.ToUpper(s)
		switch {
		case strings.HasSuffix(upper, "B"):
			mult = 1_000_000_000
			s = strings.TrimSpace(s[:len(s)-1])
		case strings.HasSuffix(upper, "M"):
			mult = 1_000_000
			s = strings.TrimSpace(s[:len(s)-1])
		case strings.HasSuffix(upper, "K"):
			mult = 1_000
			s = strings.TrimSpace(s[:len(s)-1])
		case strings.HasSuffix(s, "亿"):
			mult = 100_000_000
			s = strings.TrimSpace(strings.TrimSuffix(s, "亿"))
		case strings.HasSuffix(s, "万"):
			mult = 10_000
			s = strings.TrimSpace(strings.TrimSuffix(s, "万"))
		}
		fv, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, err
		}
		return int64(math.Round(fv * mult)), nil
	default:
		return 0, fmt.Errorf("unsupported type")
	}
}

func cleanNumericString(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "第")
	for _, suffix := range []string{"分钟", "集", "秒", "分", "sec", "SEC", "min", "MIN", "ep", "EP", "s", "S"} {
		s = strings.TrimSuffix(s, suffix)
	}
	return strings.TrimSpace(s)
}

// =========================================================================
// Curated 28-Drama Seed Dataset (10 Platforms, 7 Regions, 6 Languages, 12 Themes)
// =========================================================================

func buildDemoSeedEntries() []DramaRankEntry {
	const seedTS = "2026-03-20T08:00:00Z"
	raw := []DramaRankEntry{
		{
			ID: "ovr_demo_01", Title: "阿尔法的契约新娘", OriginalTitle: "The Alpha's Contract Bride",
			Platform: "ReelShort", Region: "US", Language: "English",
			Rank: 1, HeatScore: 98.6, ViewsEst: 185000000, Episodes: 88, PaywallEpisode: 10, AvgEpisodeSec: 82,
			Theme: "狼人 Werewolf", SubThemes: []string{"宿命伴侣", "怀孕带球跑", "强强虐恋"},
			ReleaseDate: "2026-01-12", RankDate: "2026-03-18",
			Notes: "北美头部狼人王炸模板，第10集身份曝光+狼王护妻直接拉爆付费转化。",
		},
		{
			ID: "ovr_demo_02", Title: "亿万总裁的秘密契约妻", OriginalTitle: "The Billionaire's Secret Contract Wife",
			Platform: "ReelShort", Region: "US", Language: "English",
			Rank: 2, HeatScore: 96.4, ViewsEst: 152000000, Episodes: 76, PaywallEpisode: 9, AvgEpisodeSec: 78,
			Theme: "霸总 Billionaire CEO", SubThemes: []string{"闪婚甜宠", "灰姑娘逆袭"},
			ReleaseDate: "2026-01-24", RankDate: "2026-03-18",
			Notes: "经典霸总+反差身份公式，前9集连环打脸节奏极快。",
		},
		{
			ID: "ovr_demo_03", Title: "伦敦闪婚：侯爵的替身新娘", OriginalTitle: "Flash Marriage with the London Duke",
			Platform: "ReelShort", Region: "UK", Language: "English",
			Rank: 4, HeatScore: 92.8, ViewsEst: 112000000, Episodes: 64, PaywallEpisode: 8, AvgEpisodeSec: 88,
			Theme: "闪婚 Contract Marriage", SubThemes: []string{"贵族豪门", "先婚后爱"},
			ReleaseDate: "2026-02-03", RankDate: "2026-03-18",
			Notes: "英伦庄园质感提升客单价，64集紧凑结构完播率领先。",
		},
		{
			ID: "ovr_demo_04", Title: "暗夜教父的复仇玫瑰", OriginalTitle: "The Mafia Don's Vengeful Rose",
			Platform: "ReelShort", Region: "US", Language: "English",
			Rank: 7, HeatScore: 89.5, ViewsEst: 86000000, Episodes: 95, PaywallEpisode: 12, AvgEpisodeSec: 92,
			Theme: "黑帮 Mafia", SubThemes: []string{"禁忌之恋", "家族火拼"},
			ReleaseDate: "2026-01-08", RankDate: "2026-03-17",
			Notes: "长集数黑帮强冲突线，适合重度氪金用户长尾复购。",
		},
		{
			ID: "ovr_demo_05", Title: "午夜血族伯爵的猎物", OriginalTitle: "Prey of the Midnight Vampire Lord",
			Platform: "ReelShort", Region: "Global", Language: "English",
			Rank: 11, HeatScore: 86.2, ViewsEst: 64000000, Episodes: 58, PaywallEpisode: 8, AvgEpisodeSec: 60,
			Theme: "吸血鬼 Vampire", SubThemes: []string{"哥特奇幻", "宿命羁绊"},
			ReleaseDate: "2026-02-14", RankDate: "2026-03-17",
			Notes: "60秒极速短视频剪辑风格，社媒投流点击率极高。",
		},
		{
			ID: "ovr_demo_06", Title: "离婚后首富前夫跪求复婚", OriginalTitle: "My Billionaire Ex Begs for Me Back",
			Platform: "DramaBox", Region: "US", Language: "English",
			Rank: 1, HeatScore: 97.9, ViewsEst: 168000000, Episodes: 82, PaywallEpisode: 10, AvgEpisodeSec: 85,
			Theme: "霸总 Billionaire CEO", SubThemes: []string{"追妻火葬场", "马甲大佬"},
			ReleaseDate: "2026-01-19", RankDate: "2026-03-18",
			Notes: "DramaBox 英文主榜常青树，追妻火葬场情绪钩子极稳。",
		},
		{
			ID: "ovr_demo_07", Title: "千金归来：雅加达复仇风暴", OriginalTitle: "Heiress Returns: Jakarta Vendetta",
			Platform: "DramaBox", Region: "SEA", Language: "Indonesian",
			Rank: 2, HeatScore: 94.8, ViewsEst: 134000000, Episodes: 72, PaywallEpisode: 8, AvgEpisodeSec: 75,
			Theme: "复仇 Revenge", SubThemes: []string{"豪门夺产", "手撕渣男"},
			ReleaseDate: "2026-02-01", RankDate: "2026-03-18",
			Notes: "印尼语本土化配音大爆款，第8集豪门宴会反杀转化峰值。",
		},
		{
			ID: "ovr_demo_08", Title: "替嫁狂妃的隐秘帝国", OriginalTitle: "La Novia Sustituta del Magnate",
			Platform: "DramaBox", Region: "LATAM", Language: "Spanish",
			Rank: 3, HeatScore: 93.2, ViewsEst: 118000000, Episodes: 68, PaywallEpisode: 9, AvgEpisodeSec: 72,
			Theme: "替嫁 Hidden Identity", SubThemes: []string{"西语肥皂剧张力", "豪门秘辛"},
			ReleaseDate: "2026-02-09", RankDate: "2026-03-18",
			Notes: "拉美西语区高留存案例，契合当地 Telenovela 强戏剧冲突审美。",
		},
		{
			ID: "ovr_demo_09", Title: "保安竟然是华尔街隐形之王", OriginalTitle: "The Guard Is Wall Street's Hidden King",
			Platform: "DramaBox", Region: "Global", Language: "English",
			Rank: 6, HeatScore: 90.4, ViewsEst: 94000000, Episodes: 98, PaywallEpisode: 12, AvgEpisodeSec: 96,
			Theme: "逆袭 Underdog", SubThemes: []string{"男频爽文", "扮猪吃虎"},
			ReleaseDate: "2026-01-15", RankDate: "2026-03-17",
			Notes: "男频逆袭出海代表作，欧美35+男性受众付费意愿超预期。",
		},
		{
			ID: "ovr_demo_10", Title: "曼谷假恋爱：财阀继承人沦陷", OriginalTitle: "Fake Dating the Bangkok Heir",
			Platform: "DramaBox", Region: "SEA", Language: "Thai",
			Rank: 9, HeatScore: 87.6, ViewsEst: 71000000, Episodes: 54, PaywallEpisode: 7, AvgEpisodeSec: 68,
			Theme: "先婚后爱 Fake Dating", SubThemes: []string{"泰式甜虐", "职场恋爱"},
			ReleaseDate: "2026-02-18", RankDate: "2026-03-17",
			Notes: "泰国区高口碑轻喜剧恋爱剧，第7集卡点前置降低买量回本周期。",
		},
		{
			ID: "ovr_demo_11", Title: "被驱逐的月神之女觉醒", OriginalTitle: "Awakening of the Rejected Luna",
			Platform: "ShortMax", Region: "US", Language: "English",
			Rank: 1, HeatScore: 95.5, ViewsEst: 141000000, Episodes: 85, PaywallEpisode: 10, AvgEpisodeSec: 90,
			Theme: "狼人 Werewolf", SubThemes: []string{"退婚逆袭", "双强狼王"},
			ReleaseDate: "2026-01-29", RankDate: "2026-03-18",
			Notes: "ShortMax 狼人赛道顶流，被拒伴侣逆袭成月神后裔情绪爽感拉满。",
		},
		{
			ID: "ovr_demo_12", Title: "东京重生：二十岁改写财阀命运", OriginalTitle: "Reborn in Tokyo: Rewrite My Fate",
			Platform: "ShortMax", Region: "JP", Language: "Japanese",
			Rank: 2, HeatScore: 92.1, ViewsEst: 96000000, Episodes: 48, PaywallEpisode: 6, AvgEpisodeSec: 115,
			Theme: "重生 Rebirth", SubThemes: []string{"职场复仇", "日剧精良制作"},
			ReleaseDate: "2026-02-11", RankDate: "2026-03-18",
			Notes: "日本本土短剧典型结构：48集精短集数+近2分钟单集精致叙事。",
		},
		{
			ID: "ovr_demo_13", Title: "婚礼现场曝光继妹阴谋", OriginalTitle: "Exposed at My Own Wedding",
			Platform: "ShortMax", Region: "US", Language: "English",
			Rank: 5, HeatScore: 89.8, ViewsEst: 83000000, Episodes: 74, PaywallEpisode: 10, AvgEpisodeSec: 80,
			Theme: "复仇 Revenge", SubThemes: []string{"婚礼打脸", "财阀撑腰"},
			ReleaseDate: "2026-02-05", RankDate: "2026-03-17",
			Notes: "开篇3分钟即婚礼背叛名场面，TikTok 信息流完播表现优异。",
		},
		{
			ID: "ovr_demo_14", Title: "墨西哥城首席执行官的秘密宝贝", OriginalTitle: "El Secreto del CEO",
			Platform: "ShortMax", Region: "LATAM", Language: "Spanish",
			Rank: 8, HeatScore: 86.9, ViewsEst: 62000000, Episodes: 62, PaywallEpisode: 8, AvgEpisodeSec: 74,
			Theme: "霸总 Billionaire CEO", SubThemes: []string{"萌宝助攻", "久别重逢"},
			ReleaseDate: "2026-02-20", RankDate: "2026-03-16",
			Notes: "西语区萌宝+霸总组合买量成本低于英语区约35%。",
		},
		{
			ID: "ovr_demo_15", Title: "双生狼王争夺我的冠冕", OriginalTitle: "Claimed by the Twin Alpha Kings",
			Platform: "FlexTV", Region: "US", Language: "English",
			Rank: 2, HeatScore: 93.6, ViewsEst: 108000000, Episodes: 80, PaywallEpisode: 10, AvgEpisodeSec: 86,
			Theme: "狼人 Werewolf", SubThemes: []string{"双男主修罗场", "王座争夺"},
			ReleaseDate: "2026-01-21", RankDate: "2026-03-18",
			Notes: "双狼王修罗场差异化设定，FlexTV 站内复充率排名第一。",
		},
		{
			ID: "ovr_demo_16", Title: "迷雾庄园：第十三位继承人", OriginalTitle: "Misty Manor: The 13th Heir",
			Platform: "FlexTV", Region: "UK", Language: "English",
			Rank: 5, HeatScore: 88.9, ViewsEst: 75000000, Episodes: 92, PaywallEpisode: 11, AvgEpisodeSec: 105,
			Theme: "悬疑 Thriller", SubThemes: []string{"暴风雪山庄", "豪门谋杀"},
			ReleaseDate: "2026-01-30", RankDate: "2026-03-17",
			Notes: "悬疑反转蓝海高分剧，单集105秒承载完整推理钩子。",
		},
		{
			ID: "ovr_demo_17", Title: "闪婚对象竟是全球航空大亨", OriginalTitle: "Accidentally Married the Aviation Tycoon",
			Platform: "FlexTV", Region: "Global", Language: "English",
			Rank: 10, HeatScore: 85.4, ViewsEst: 54000000, Episodes: 66, PaywallEpisode: 9, AvgEpisodeSec: 58,
			Theme: "闪婚 Contract Marriage", SubThemes: []string{"隐婚甜宠", "职场逆袭"},
			ReleaseDate: "2026-02-22", RankDate: "2026-03-16",
			Notes: "58秒快节奏微短剧，适合碎片化通勤场景快速解锁。",
		},
		{
			ID: "ovr_demo_18", Title: "西西里黑手党的禁锢宠爱", OriginalTitle: "Captive of the Sicilian Mafia Boss",
			Platform: "GoodShort", Region: "US", Language: "English",
			Rank: 3, HeatScore: 91.7, ViewsEst: 92000000, Episodes: 78, PaywallEpisode: 10, AvgEpisodeSec: 84,
			Theme: "黑帮 Mafia", SubThemes: []string{"强取豪夺", "救赎爱情"},
			ReleaseDate: "2026-02-02", RankDate: "2026-03-18",
			Notes: "黑帮+救赎经典强情绪张力，欧美女性向高客单赛道。",
		},
		{
			ID: "ovr_demo_19", Title: "替嫁丑女摘下面具惊艳全城", OriginalTitle: "The Disguised Bride's True Face",
			Platform: "GoodShort", Region: "SEA", Language: "Indonesian",
			Rank: 6, HeatScore: 88.2, ViewsEst: 68000000, Episodes: 70, PaywallEpisode: 9, AvgEpisodeSec: 76,
			Theme: "替嫁 Hidden Identity", SubThemes: []string{"颜值反转", "婆家打脸"},
			ReleaseDate: "2026-02-12", RankDate: "2026-03-17",
			Notes: "东南亚市场替嫁+变美强视觉反差素材转化表现突出。",
		},
		{
			ID: "ovr_demo_20", Title: "清迈学院：隐藏学霸的逆转胜", OriginalTitle: "Secret Genius of Chiang Mai Academy",
			Platform: "GoodShort", Region: "SEA", Language: "Thai",
			Rank: 12, HeatScore: 84.1, ViewsEst: 48000000, Episodes: 45, PaywallEpisode: 6, AvgEpisodeSec: 55,
			Theme: "校园 Campus", SubThemes: []string{"青春甜宠", "竞赛逆袭"},
			ReleaseDate: "2026-02-25", RankDate: "2026-03-16",
			Notes: "短平快青春校园实验剧，45集×55秒低成本试水泰国 Z 世代。",
		},
		{
			ID: "ovr_demo_21", Title: "退役兵王隐居洗车行遭退婚", OriginalTitle: "The Retired Commander's Comeback",
			Platform: "MoboReels", Region: "US", Language: "English",
			Rank: 4, HeatScore: 90.2, ViewsEst: 79000000, Episodes: 104, PaywallEpisode: 14, AvgEpisodeSec: 110,
			Theme: "逆袭 Underdog", SubThemes: []string{"战神归来", "全城跪迎"},
			ReleaseDate: "2026-01-10", RankDate: "2026-03-18",
			Notes: "超长百集男频战神剧，第14集后付费深度极高，LTV 领先大盘。",
		},
		{
			ID: "ovr_demo_22", Title: "布宜诺斯艾利斯契约恋人", OriginalTitle: "Amor de Contrato en Buenos Aires",
			Platform: "MoboReels", Region: "LATAM", Language: "Spanish",
			Rank: 9, HeatScore: 85.8, ViewsEst: 51000000, Episodes: 60, PaywallEpisode: 8, AvgEpisodeSec: 65,
			Theme: "先婚后爱 Fake Dating", SubThemes: []string{"假戏真做", "欢喜冤家"},
			ReleaseDate: "2026-02-19", RankDate: "2026-03-16",
			Notes: "拉美高互动恋爱轻喜剧，社媒二创剪辑自带自然流量。",
		},
		{
			ID: "ovr_demo_23", Title: "净身出户后我收购了前夫集团", OriginalTitle: "Divorced and Bought My Ex's Empire",
			Platform: "NetShort", Region: "US", Language: "English",
			Rank: 3, HeatScore: 93.1, ViewsEst: 102000000, Episodes: 75, PaywallEpisode: 9, AvgEpisodeSec: 95,
			Theme: "复仇 Revenge", SubThemes: []string{"商战女强", "身份曝光"},
			ReleaseDate: "2026-02-07", RankDate: "2026-03-18",
			Notes: "NetShort 精品大女主商战复仇代表作，95秒单集质感接近网剧。",
		},
		{
			ID: "ovr_demo_24", Title: "首尔江南顶楼的致命谎言", OriginalTitle: "Fatal Lies of Gangnam Penthouse",
			Platform: "NetShort", Region: "KR", Language: "Korean",
			Rank: 7, HeatScore: 89.4, ViewsEst: 73000000, Episodes: 42, PaywallEpisode: 6, AvgEpisodeSec: 140,
			Theme: "悬疑 Thriller", SubThemes: []string{"财阀暗战", "阶层反转"},
			ReleaseDate: "2026-02-16", RankDate: "2026-03-17",
			Notes: "韩式顶楼风格高定悬疑剧，42集×140秒电影感镜头备受好评。",
		},
		{
			ID: "ovr_demo_25", Title: "血月誓约：吸血鬼始祖的新娘", OriginalTitle: "Blood Moon Oath: The Progenitor's Bride",
			Platform: "KalosTV", Region: "US", Language: "English",
			Rank: 5, HeatScore: 91.0, ViewsEst: 81000000, Episodes: 86, PaywallEpisode: 11, AvgEpisodeSec: 125,
			Theme: "吸血鬼 Vampire", SubThemes: []string{"暗黑奇幻", "千年痴恋"},
			ReleaseDate: "2026-01-27", RankDate: "2026-03-18",
			Notes: "KalosTV 奇幻差异化头牌，125秒单集充分铺垫世界观与服化道。",
		},
		{
			ID: "ovr_demo_26", Title: "京都千金重回订婚前夜", OriginalTitle: "Kyoto Heiress Reborn Before Engagement",
			Platform: "KalosTV", Region: "JP", Language: "Japanese",
			Rank: 8, HeatScore: 87.3, ViewsEst: 58000000, Episodes: 52, PaywallEpisode: 7, AvgEpisodeSec: 132,
			Theme: "重生 Rebirth", SubThemes: []string{"和风世家", "反杀绿茶"},
			ReleaseDate: "2026-02-15", RankDate: "2026-03-17",
			Notes: "日区女性向重生精品，长单集精剪契合日本付费阅读用户习惯。",
		},
		{
			ID: "ovr_demo_27", Title: "隐婚三年后亿万大佬全球官宣", OriginalTitle: "Three Years Secretly Married to the Tycoon",
			Platform: "FlickReels", Region: "Global", Language: "English",
			Rank: 4, HeatScore: 91.5, ViewsEst: 88000000, Episodes: 110, PaywallEpisode: 15, AvgEpisodeSec: 100,
			Theme: "霸总 Billionaire CEO", SubThemes: []string{"隐婚官宣", "豪门护短"},
			ReleaseDate: "2026-01-17", RankDate: "2026-03-18",
			Notes: "FlickReels 超长篇高留存霸总剧，110集长线情绪释放拉高单客收入。",
		},
		{
			ID: "ovr_demo_28", Title: "汉江艺高：顶流练习生的秘密日记", OriginalTitle: "Secret Diary of Han River Idol Academy",
			Platform: "DramaWave", Region: "KR", Language: "Korean",
			Rank: 6, HeatScore: 88.7, ViewsEst: 67000000, Episodes: 40, PaywallEpisode: 6, AvgEpisodeSec: 150,
			Theme: "校园 Campus", SubThemes: []string{"K-Pop选秀", "双向奔赴"},
			ReleaseDate: "2026-02-23", RankDate: "2026-03-17",
			Notes: "DramaWave 韩国青春偶像垂直爆款，40集×150秒贴近韩剧迷你剧体量。",
		},
	}

	out := make([]DramaRankEntry, len(raw))
	for i, e := range raw {
		e.TotalDurationMin = round1(float64(e.Episodes*e.AvgEpisodeSec) / 60.0)
		e.CreatedAt = seedTS
		e.UpdatedAt = seedTS
		out[i] = e.Clone()
	}
	return out
}
