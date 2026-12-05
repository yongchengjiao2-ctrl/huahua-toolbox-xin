package dramaintel

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type snapshotWindow struct {
	Current      []DailySnapshot
	Previous     []DailySnapshot
	StartDate    string
	EndDate      string
	SnapshotDays int
}

// resolveSnapshotWindow slices sorted (oldest -> newest) snapshots into current and comparison windows.
func resolveSnapshotWindow(sortedSnaps []DailySnapshot, period Period, anchorDate string) snapshotWindow {
	if len(sortedSnaps) == 0 {
		return snapshotWindow{}
	}

	endIdx := len(sortedSnaps) - 1
	if anchorDate != "" {
		for i := len(sortedSnaps) - 1; i >= 0; i-- {
			if sortedSnaps[i].Date <= anchorDate {
				endIdx = i
				break
			}
		}
	}

	var span int
	switch period {
	case PeriodWeekly:
		span = 7
	case PeriodMonthly:
		span = 30
	default:
		span = 1
	}

	startIdx := endIdx - span + 1
	if startIdx < 0 {
		startIdx = 0
	}
	cur := sortedSnaps[startIdx : endIdx+1]

	prevEnd := startIdx - 1
	var prev []DailySnapshot
	if prevEnd >= 0 {
		prevStart := prevEnd - span + 1
		if prevStart < 0 {
			prevStart = 0
		}
		prev = sortedSnaps[prevStart : prevEnd+1]
	}

	return snapshotWindow{
		Current:      cur,
		Previous:     prev,
		StartDate:    cur[0].Date,
		EndDate:      cur[len(cur)-1].Date,
		SnapshotDays: len(cur),
	}
}

func cloneDrama(d DramaItem) DramaItem {
	out := d
	out.ChartTypes = append([]ChartType(nil), d.ChartTypes...)
	out.SubThemes = append([]string(nil), d.SubThemes...)
	return out
}

func cloneMusic(m MusicItem) MusicItem {
	out := m
	out.PlotScenes = append([]string(nil), m.PlotScenes...)
	out.LinkedDramas = append([]string(nil), m.LinkedDramas...)
	return out
}

func aggregateDramas(win snapshotWindow, period Period) []DramaItem {
	if len(win.Current) == 0 {
		return []DramaItem{}
	}
	if period == PeriodDaily || len(win.Current) == 1 {
		latest := win.Current[len(win.Current)-1]
		out := make([]DramaItem, len(latest.Dramas))
		for i, d := range latest.Dramas {
			out[i] = cloneDrama(d)
		}
		return out
	}

	curAgg := mergeDramaSnapshots(win.Current, win.StartDate, win.EndDate)

	// Build comparison map (either previous window or first-half of current monthly window)
	var prevMap map[string]dramaAggSummary
	if len(win.Previous) > 0 {
		prevMap = buildDramaSummaryMap(win.Previous)
	} else if len(win.Current) >= 10 {
		half := len(win.Current) / 2
		prevMap = buildDramaSummaryMap(win.Current[:half])
		// Compare against late half average scaled cleanly
		lateMap := buildDramaSummaryMap(win.Current[half:])
		for k, late := range lateMap {
			if early, ok := prevMap[k]; ok && early.avgHeat > 0 {
				prevMap[k] = dramaAggSummary{
					rank:    early.rank,
					avgHeat: early.avgHeat,
					lateAvg: late.avgHeat,
					useHalf: true,
				}
			}
		}
	}

	for i := range curAgg {
		d := &curAgg[i]
		if prevMap != nil {
			if p, ok := prevMap[d.ID]; ok {
				d.RankDelta = p.rank - d.Rank
				if p.useHalf && p.avgHeat > 0 {
					d.GrowthPct = round1(((p.lateAvg - p.avgHeat) / p.avgHeat) * 100.0)
				} else if p.totalHeat > 0 {
					d.GrowthPct = round1(((d.HeatScore - p.totalHeat) / p.totalHeat) * 100.0)
				}
			} else {
				d.IsNew = true
				d.RankDelta = 0
			}
		}
		d.RankDeltaLabel = FormatRankDelta(d.RankDelta, d.IsNew)
	}

	return curAgg
}

type dramaAggSummary struct {
	rank      int
	totalHeat float64
	avgHeat   float64
	lateAvg   float64
	useHalf   bool
}

func buildDramaSummaryMap(snaps []DailySnapshot) map[string]dramaAggSummary {
	if len(snaps) == 0 {
		return nil
	}
	merged := mergeDramaSnapshots(snaps, snaps[0].Date, snaps[len(snaps)-1].Date)
	days := float64(maxInt(len(snaps), 1))
	res := make(map[string]dramaAggSummary, len(merged))
	for _, d := range merged {
		res[d.ID] = dramaAggSummary{
			rank:      d.Rank,
			totalHeat: d.HeatScore,
			avgHeat:   d.HeatScore / days,
		}
	}
	return res
}

func mergeDramaSnapshots(snaps []DailySnapshot, startDate, endDate string) []DramaItem {
	type acc struct {
		latest      DramaItem
		totalHeat   float64
		totalViews  int64
		growthSum   float64
		appearDays  int
		maxRunDays  int
		charts      []ChartType
		subThemes   []string
	}
	byID := make(map[string]*acc)
	for _, snap := range snaps {
		for _, d := range snap.Dramas {
			a, ok := byID[d.ID]
			if !ok {
				a = &acc{latest: cloneDrama(d)}
				byID[d.ID] = a
			}
			a.latest = cloneDrama(d) // later snapshot overwrites metadata
			a.totalHeat += d.HeatScore
			a.totalViews += d.ViewsDelta
			a.growthSum += d.GrowthPct
			a.appearDays++
			if d.RunningDays > a.maxRunDays {
				a.maxRunDays = d.RunningDays
			}
			a.charts = append(a.charts, d.ChartTypes...)
			a.subThemes = mergeUniqueStrings(a.subThemes, d.SubThemes)
		}
	}

	out := make([]DramaItem, 0, len(byID))
	for _, a := range byID {
		item := a.latest
		item.HeatScore = round1(a.totalHeat)
		item.HeatDisplay = FormatHeatScore(item.HeatScore)
		item.ViewsDelta = a.totalViews
		item.RunningDays = a.maxRunDays
		item.ChartTypes = dedupeChartTypes(a.charts)
		item.SubThemes = a.subThemes
		if a.appearDays > 0 {
			item.GrowthPct = round1(a.growthSum / float64(a.appearDays))
		}
		item.IsNew = item.ReleaseDate >= startDate && item.ReleaseDate != ""
		item.SnapshotDate = endDate
		NormalizeDramaItem(&item)
		out = append(out, item)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].HeatScore != out[j].HeatScore {
			return out[i].HeatScore > out[j].HeatScore
		}
		return out[i].ID < out[j].ID
	})
	for idx := range out {
		out[idx].Rank = idx + 1
	}
	return out
}

func aggregateMusic(win snapshotWindow, period Period) []MusicItem {
	if len(win.Current) == 0 {
		return []MusicItem{}
	}
	if period == PeriodDaily || len(win.Current) == 1 {
		latest := win.Current[len(win.Current)-1]
		out := make([]MusicItem, len(latest.Music))
		for i, m := range latest.Music {
			out[i] = cloneMusic(m)
		}
		return out
	}

	curAgg := mergeMusicSnapshots(win.Current, win.EndDate)
	var prevMap map[string]dramaAggSummary
	if len(win.Previous) > 0 {
		prevMerged := mergeMusicSnapshots(win.Previous, win.Previous[len(win.Previous)-1].Date)
		prevMap = make(map[string]dramaAggSummary, len(prevMerged))
		for _, m := range prevMerged {
			prevMap[m.ID] = dramaAggSummary{rank: m.Rank, totalHeat: m.HeatScore}
		}
	} else if len(win.Current) >= 10 {
		half := len(win.Current) / 2
		earlyMerged := mergeMusicSnapshots(win.Current[:half], win.Current[half-1].Date)
		lateMerged := mergeMusicSnapshots(win.Current[half:], win.EndDate)
		earlyDays := float64(maxInt(half, 1))
		lateDays := float64(maxInt(len(win.Current)-half, 1))
		lateAvgMap := make(map[string]float64, len(lateMerged))
		for _, m := range lateMerged {
			lateAvgMap[m.ID] = m.HeatScore / lateDays
		}
		prevMap = make(map[string]dramaAggSummary, len(earlyMerged))
		for _, m := range earlyMerged {
			prevMap[m.ID] = dramaAggSummary{
				rank:    m.Rank,
				avgHeat: m.HeatScore / earlyDays,
				lateAvg: lateAvgMap[m.ID],
				useHalf: true,
			}
		}
	}

	for i := range curAgg {
		m := &curAgg[i]
		if prevMap != nil {
			if p, ok := prevMap[m.ID]; ok {
				m.RankDelta = p.rank - m.Rank
				if p.useHalf && p.avgHeat > 0 {
					m.GrowthPct = round1(((p.lateAvg - p.avgHeat) / p.avgHeat) * 100.0)
				} else if p.totalHeat > 0 {
					m.GrowthPct = round1(((m.HeatScore - p.totalHeat) / p.totalHeat) * 100.0)
				}
			} else {
				m.IsNew = true
				m.RankDelta = 0
			}
		}
		m.RankDeltaLabel = FormatRankDelta(m.RankDelta, m.IsNew)
	}
	return curAgg
}

func mergeMusicSnapshots(snaps []DailySnapshot, endDate string) []MusicItem {
	type acc struct {
		latest     MusicItem
		totalHeat  float64
		growthSum  float64
		appearDays int
		scenes     []string
		linked     []string
		wasNew     bool
	}
	byID := make(map[string]*acc)
	for _, snap := range snaps {
		for _, m := range snap.Music {
			a, ok := byID[m.ID]
			if !ok {
				a = &acc{latest: cloneMusic(m)}
				byID[m.ID] = a
			}
			a.latest = cloneMusic(m)
			a.totalHeat += m.HeatScore
			a.growthSum += m.GrowthPct
			a.appearDays++
			if m.IsNew {
				a.wasNew = true
			}
			a.scenes = mergeUniqueStrings(a.scenes, m.PlotScenes)
			a.linked = mergeUniqueStrings(a.linked, m.LinkedDramas)
		}
	}

	out := make([]MusicItem, 0, len(byID))
	for _, a := range byID {
		item := a.latest
		item.HeatScore = round1(a.totalHeat)
		item.HeatDisplay = FormatHeatScore(item.HeatScore)
		item.PlotScenes = a.scenes
		item.LinkedDramas = a.linked
		item.IsNew = a.wasNew && a.appearDays <= 7
		if a.appearDays > 0 {
			item.GrowthPct = round1(a.growthSum / float64(a.appearDays))
		}
		item.SnapshotDate = endDate
		NormalizeMusicItem(&item)
		out = append(out, item)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].HeatScore != out[j].HeatScore {
			return out[i].HeatScore > out[j].HeatScore
		}
		return out[i].ID < out[j].ID
	})
	for idx := range out {
		out[idx].Rank = idx + 1
	}
	return out
}

func hasChart(item DramaItem, chart ChartType) bool {
	if chart == "" || chart == ChartAll {
		return true
	}
	for _, ct := range item.ChartTypes {
		if ct == chart {
			return true
		}
	}
	// Fallback semantic matching so imported records still land in matching charts cleanly
	switch chart {
	case ChartOverseas:
		return item.Market == MarketOverseas
	case ChartFreeDrama:
		return item.BusinessModel == ModelIAA
	case ChartNativeHot:
		return item.BusinessModel == ModelNative
	case ChartNewRelease:
		return item.IsNew
	case ChartRising:
		return item.GrowthPct >= 15.0
	}
	return false
}

// FilterAndSortDramas applies all multi-dimensional filters and chart-aware sorting.
func FilterAndSortDramas(items []DramaItem, q DramaQuery) []DramaItem {
	chart := NormalizeChartType(string(q.Chart))
	market := NormalizeMarket(q.Market)
	platform := strings.ToLower(strings.TrimSpace(q.Platform))
	theme := strings.ToLower(strings.TrimSpace(q.Theme))
	language := strings.ToLower(strings.TrimSpace(q.Language))
	region := strings.ToLower(strings.TrimSpace(q.Region))
	bizModel := strings.ToLower(strings.TrimSpace(q.BusinessModel))
	prodType := strings.ToLower(strings.TrimSpace(q.ProductionType))
	producer := strings.ToLower(strings.TrimSpace(q.Producer))
	search := strings.ToLower(strings.TrimSpace(q.Search))

	out := make([]DramaItem, 0, len(items))
	for _, d := range items {
		if chart != ChartAll && !hasChart(d, chart) {
			continue
		}
		if market != MarketAll && d.Market != market {
			continue
		}
		if platform != "" && !strings.Contains(strings.ToLower(d.Platform), platform) {
			continue
		}
		if theme != "" && !matchesTheme(d, theme) {
			continue
		}
		if language != "" && !strings.Contains(strings.ToLower(d.Language), language) {
			continue
		}
		if region != "" && !strings.Contains(strings.ToLower(d.Region), region) {
			continue
		}
		if bizModel != "" && !strings.Contains(strings.ToLower(d.BusinessModel), bizModel) {
			continue
		}
		if prodType != "" && !strings.Contains(strings.ToLower(d.ProductionType), prodType) {
			continue
		}
		if producer != "" &&
			!strings.Contains(strings.ToLower(d.Producer), producer) &&
			!strings.Contains(strings.ToLower(d.Publisher), producer) {
			continue
		}
		if q.MinEpisodes > 0 && d.Episodes < q.MinEpisodes {
			continue
		}
		if q.MaxEpisodes > 0 && d.Episodes > q.MaxEpisodes {
			continue
		}
		if q.MinEpSec > 0 && d.AvgEpisodeSec < q.MinEpSec {
			continue
		}
		if q.MaxEpSec > 0 && d.AvgEpisodeSec > q.MaxEpSec {
			continue
		}
		if search != "" && !matchesDramaSearch(d, search) {
			continue
		}
		out = append(out, cloneDrama(d))
	}

	sortBy := strings.ToLower(strings.TrimSpace(q.SortBy))
	sortDir := strings.ToLower(strings.TrimSpace(q.SortDir))
	asc := sortDir == "asc"

	if sortBy == "" {
		switch chart {
		case ChartRising:
			sortBy = "growth"
		case ChartNewRelease:
			sortBy = "releasedate"
		case ChartNativeHot:
			sortBy = "views"
		default:
			sortBy = "heat"
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		var less bool
		switch sortBy {
		case "growth", "growthpct":
			if a.GrowthPct != b.GrowthPct {
				less = a.GrowthPct < b.GrowthPct
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "views", "viewsdelta":
			if a.ViewsDelta != b.ViewsDelta {
				less = a.ViewsDelta < b.ViewsDelta
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "episodes":
			if a.Episodes != b.Episodes {
				less = a.Episodes < b.Episodes
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "epsec", "avgepisodesec", "duration":
			if a.AvgEpisodeSec != b.AvgEpisodeSec {
				less = a.AvgEpisodeSec < b.AvgEpisodeSec
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "runningdays":
			if a.RunningDays != b.RunningDays {
				less = a.RunningDays < b.RunningDays
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "releasedate":
			if a.ReleaseDate != b.ReleaseDate {
				less = a.ReleaseDate < b.ReleaseDate
			} else {
				less = a.HeatScore < b.HeatScore
			}
		case "rank":
			if a.Rank != b.Rank {
				if sortDir == "" {
					return a.Rank < b.Rank
				}
				less = a.Rank < b.Rank
			} else {
				less = a.ID < b.ID
			}
		default: // heat
			if a.HeatScore != b.HeatScore {
				less = a.HeatScore < b.HeatScore
			} else {
				less = a.GrowthPct < b.GrowthPct
			}
		}
		if asc {
			return less
		}
		return !less
	})

	for idx := range out {
		out[idx].Rank = idx + 1
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out
}

func matchesTheme(d DramaItem, theme string) bool {
	if strings.Contains(strings.ToLower(d.Theme), theme) {
		return true
	}
	for _, st := range d.SubThemes {
		if strings.Contains(strings.ToLower(st), theme) {
			return true
		}
	}
	return false
}

func matchesDramaSearch(d DramaItem, q string) bool {
	fields := []string{
		d.Title, d.OriginalTitle, d.Platform, d.Theme,
		d.Producer, d.Publisher, d.Region, d.Language,
		d.BusinessModel, d.ProductionType,
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	for _, st := range d.SubThemes {
		if strings.Contains(strings.ToLower(st), q) {
			return true
		}
	}
	return false
}

// FilterAndSortMusic filters & sorts domestic and overseas viral short drama BGMs.
func FilterAndSortMusic(items []MusicItem, q MusicQuery) []MusicItem {
	market := NormalizeMarket(q.Market)
	mood := NormalizeMoodCategory(string(q.Mood))
	platform := strings.ToLower(strings.TrimSpace(q.Platform))
	language := strings.ToLower(strings.TrimSpace(q.Language))
	search := strings.ToLower(strings.TrimSpace(q.Search))

	out := make([]MusicItem, 0, len(items))
	for _, m := range items {
		if market != MarketAll && m.Market != market {
			continue
		}
		if mood != "" && m.MoodCategory != mood {
			continue
		}
		if platform != "" && !strings.Contains(strings.ToLower(m.SourcePlatform), platform) {
			continue
		}
		if language != "" && !strings.Contains(strings.ToLower(m.Language), language) {
			continue
		}
		if q.CommercialOnly && !m.CommercialSafe {
			continue
		}
		if search != "" && !matchesMusicSearch(m, search) {
			continue
		}
		out = append(out, cloneMusic(m))
	}

	sortBy := strings.ToLower(strings.TrimSpace(q.SortBy))
	asc := strings.ToLower(strings.TrimSpace(q.SortDir)) == "asc"
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		var less bool
		switch sortBy {
		case "growth", "growthpct":
			less = a.GrowthPct < b.GrowthPct
		case "bpm":
			less = a.BPM < b.BPM
		case "duration", "durationsec":
			less = a.DurationSec < b.DurationSec
		case "rank":
			if q.SortDir == "" {
				return a.Rank < b.Rank
			}
			less = a.Rank < b.Rank
		default:
			if a.HeatScore != b.HeatScore {
				less = a.HeatScore < b.HeatScore
			} else {
				less = a.GrowthPct < b.GrowthPct
			}
		}
		if asc {
			return less
		}
		return !less
	})

	for idx := range out {
		out[idx].Rank = idx + 1
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out
}

func matchesMusicSearch(m MusicItem, q string) bool {
	for _, f := range []string{m.Title, m.Artist, m.SourcePlatform, m.MoodLabel, m.DropHookHint, m.Language} {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	for _, s := range m.PlotScenes {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	for _, ld := range m.LinkedDramas {
		if strings.Contains(strings.ToLower(ld), q) {
			return true
		}
	}
	return false
}

// BuildCompanyRanking aggregates producer & publisher performance rankings.
func BuildCompanyRanking(items []DramaItem, q CompanyQuery) []CompanyStat {
	market := NormalizeMarket(q.Market)
	roleFilter := strings.TrimSpace(q.Role)
	search := strings.ToLower(strings.TrimSpace(q.Search))

	// Compute hit threshold (median heat across market-filtered dramas)
	var filtered []DramaItem
	for _, d := range items {
		if market != MarketAll && d.Market != market {
			continue
		}
		filtered = append(filtered, d)
	}
	hitThreshold := computeMedianHeat(filtered)

	type compAcc struct {
		name      string
		isProd    bool
		isPub     bool
		markets   map[string]bool
		works     map[string]DramaItem
		themes    map[string]int
		platforms map[string]bool
	}
	byName := make(map[string]*compAcc)
	register := func(name string, isProd, isPub bool, d DramaItem) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		c, ok := byName[name]
		if !ok {
			c = &compAcc{
				name:      name,
				markets:   make(map[string]bool),
				works:     make(map[string]DramaItem),
				themes:    make(map[string]int),
				platforms: make(map[string]bool),
			}
			byName[name] = c
		}
		if isProd {
			c.isProd = true
		}
		if isPub {
			c.isPub = true
		}
		c.markets[d.Market] = true
		c.works[d.ID] = d
		c.themes[d.Theme]++
		c.platforms[d.Platform] = true
	}

	for _, d := range filtered {
		register(d.Producer, true, false, d)
		register(d.Publisher, false, true, d)
	}

	stats := make([]CompanyStat, 0, len(byName))
	for _, c := range byName {
		role := "承制方"
		if c.isProd && c.isPub {
			role = "出品兼承制"
		} else if c.isPub {
			role = "出品方"
		}
		if roleFilter != "" && !strings.Contains(role, roleFilter) {
			continue
		}

		compMarket := MarketDomestic
		if c.markets[MarketDomestic] && c.markets[MarketOverseas] {
			compMarket = MarketAll
		} else if c.markets[MarketOverseas] {
			compMarket = MarketOverseas
		}

		workList := make([]DramaItem, 0, len(c.works))
		var totalHeat float64
		hitCount := 0
		for _, w := range c.works {
			workList = append(workList, w)
			totalHeat += w.HeatScore
			if w.HeatScore >= hitThreshold {
				hitCount++
			}
		}
		sort.SliceStable(workList, func(i, j int) bool {
			return workList[i].HeatScore > workList[j].HeatScore
		})
		repWorks := make([]string, 0, 3)
		for i := 0; i < len(workList) && i < 3; i++ {
			repWorks = append(repWorks, workList[i].Title)
		}
		topThemes := topKeysByCount(c.themes, 3)
		plats := mapKeysSorted(c.platforms)

		if search != "" {
			matched := strings.Contains(strings.ToLower(c.name), search)
			if !matched {
				for _, t := range topThemes {
					if strings.Contains(strings.ToLower(t), search) {
						matched = true
						break
					}
				}
			}
			if !matched {
				for _, rw := range repWorks {
					if strings.Contains(strings.ToLower(rw), search) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}

		cnt := len(workList)
		stats = append(stats, CompanyStat{
			Name:                c.name,
			Role:                role,
			Market:              compMarket,
			WorkCount:           cnt,
			TotalHeat:           round1(totalHeat),
			TotalHeatDisplay:    FormatHeatScore(totalHeat),
			AvgHeat:             round1(totalHeat / float64(maxInt(cnt, 1))),
			HitRatePct:          round1(float64(hitCount) / float64(maxInt(cnt, 1)) * 100.0),
			TopThemes:           topThemes,
			RepresentativeWorks: repWorks,
			Platforms:           plats,
		})
	}

	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].TotalHeat != stats[j].TotalHeat {
			return stats[i].TotalHeat > stats[j].TotalHeat
		}
		return stats[i].WorkCount > stats[j].WorkCount
	})
	if q.Limit > 0 && len(stats) > q.Limit {
		stats = stats[:q.Limit]
	}
	return stats
}

func computeMedianHeat(items []DramaItem) float64 {
	if len(items) == 0 {
		return 0
	}
	vals := make([]float64, len(items))
	for i, d := range items {
		vals[i] = d.HeatScore
	}
	sort.Float64s(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return vals[mid]
	}
	return (vals[mid-1] + vals[mid]) / 2.0
}

// BuildDataDirectionReport constructs the comprehensive daily/weekly/monthly direction analytics.
func BuildDataDirectionReport(win snapshotWindow, period Period, market string, sched SchedulerBrief) DataDirectionReport {
	market = NormalizeMarket(market)
	allDramas := aggregateDramas(win, period)
	allMusic := aggregateMusic(win, period)

	var domesticDramas, overseasDramas, scopedDramas []DramaItem
	for _, d := range allDramas {
		if d.Market == MarketDomestic {
			domesticDramas = append(domesticDramas, d)
		} else {
			overseasDramas = append(overseasDramas, d)
		}
		if market == MarketAll || d.Market == market {
			scopedDramas = append(scopedDramas, d)
		}
	}

	var scopedMusic []MusicItem
	for _, m := range allMusic {
		if market == MarketAll || m.Market == market {
			scopedMusic = append(scopedMusic, m)
		}
	}

	domOverview := buildMarketOverview(MarketDomestic, domesticDramas)
	osOverview := buildMarketOverview(MarketOverseas, overseasDramas)
	epBuckets := buildEpisodeBuckets(scopedDramas)
	durBuckets := buildDurationBuckets(scopedDramas)
	platStats := buildPlatformStats(scopedDramas)
	themeTrends := buildThemeTrends(scopedDramas)
	companies := BuildCompanyRanking(scopedDramas, CompanyQuery{Period: period, Market: market, Limit: 15})
	musicMoods := buildMusicMoodStats(allMusic)
	chartSummary := buildChartSummaries(allDramas)
	dailyTrend := buildDailyTrend(win.Current)
	insights := generateDirectionInsights(period, domOverview, osOverview, epBuckets, durBuckets, platStats, themeTrends, musicMoods)

	return DataDirectionReport{
		OK:               true,
		Brand:            BrandName,
		Period:           period,
		PeriodLabel:      PeriodLabel(period),
		Market:           market,
		MarketLabel:      MarketLabel(market),
		StartDate:        win.StartDate,
		EndDate:          win.EndDate,
		SnapshotDays:     win.SnapshotDays,
		TotalDramas:      len(scopedDramas),
		TotalMusic:       len(scopedMusic),
		DomesticOverview: domOverview,
		OverseasOverview: osOverview,
		EpisodeBuckets:   epBuckets,
		DurationBuckets:  durBuckets,
		PlatformStats:    platStats,
		ThemeTrends:      themeTrends,
		CompanyRanking:   companies,
		MusicMoodStats:   musicMoods,
		ChartSummary:     chartSummary,
		DailyTrend:       dailyTrend,
		Insights:         insights,
		Scheduler:        sched,
		ChartMeta:        AllChartMeta,
		MoodMeta:         AllMoodMeta,
		AllThemes:        AllDramaThemes,
	}
}

func buildMarketOverview(market string, items []DramaItem) MarketOverview {
	ov := MarketOverview{
		Market:      market,
		MarketLabel: MarketLabel(market),
		DramaCount:  len(items),
	}
	if len(items) == 0 {
		ov.AvgEpisodeLabel = "未知"
		ov.TotalHeatDisplay = "0.0W"
		return ov
	}
	var totalHeat, totalEp, totalSec, totalMin, totalGrowth float64
	var totalViews int64
	platHeat := make(map[string]float64)
	themeHeat := make(map[string]float64)
	for _, d := range items {
		totalHeat += d.HeatScore
		totalEp += float64(d.Episodes)
		totalSec += float64(d.AvgEpisodeSec)
		totalMin += d.TotalDurationMin
		totalGrowth += d.GrowthPct
		totalViews += d.ViewsDelta
		if d.IsNew {
			ov.NewReleaseCount++
		}
		if market == MarketOverseas {
			if d.ProductionType == ProdOverseasLocal {
				ov.LocalDramaCount++
			} else if d.ProductionType == ProdOverseasDubbed {
				ov.DubbedDramaCount++
			}
		}
		platHeat[d.Platform] += d.HeatScore
		themeHeat[d.Theme] += d.HeatScore
	}
	n := float64(len(items))
	ov.TotalHeat = round1(totalHeat)
	ov.TotalHeatDisplay = FormatHeatScore(totalHeat)
	ov.AvgHeat = round1(totalHeat / n)
	ov.AvgEpisodes = round1(totalEp / n)
	ov.AvgEpisodeSec = int(math.Round(totalSec / n))
	ov.AvgEpisodeLabel = FormatEpisodeDuration(ov.AvgEpisodeSec)
	ov.AvgTotalMinutes = round1(totalMin / n)
	ov.AvgGrowthPct = round1(totalGrowth / n)
	ov.TotalViewsDelta = totalViews
	ov.TopPlatform = topKeyByWeight(platHeat)
	ov.TopTheme = topKeyByWeight(themeHeat)
	return ov
}

func buildEpisodeBuckets(items []DramaItem) []EpisodeBucketStat {
	defs := []struct {
		label string
		min   int
		max   int
	}{
		{"<40集", 1, 39},
		{"40-59集", 40, 59},
		{"60-79集", 60, 79},
		{"80-99集", 80, 99},
		{"100集+", 100, 99999},
	}
	total := len(items)
	res := make([]EpisodeBucketStat, len(defs))
	for i, def := range defs {
		var cnt int
		var heatSum float64
		themes := make(map[string]int)
		for _, d := range items {
			if d.Episodes >= def.min && d.Episodes <= def.max {
				cnt++
				heatSum += d.HeatScore
				themes[d.Theme]++
			}
		}
		share := 0.0
		avgHeat := 0.0
		if total > 0 {
			share = round1(float64(cnt) / float64(total) * 100.0)
		}
		if cnt > 0 {
			avgHeat = round1(heatSum / float64(cnt))
		}
		topTheme := ""
		if tops := topKeysByCount(themes, 1); len(tops) > 0 {
			topTheme = tops[0]
		}
		res[i] = EpisodeBucketStat{
			Label:    def.label,
			Min:      def.min,
			Max:      def.max,
			Count:    cnt,
			SharePct: share,
			AvgHeat:  avgHeat,
			TopTheme: topTheme,
		}
	}
	return res
}

func buildDurationBuckets(items []DramaItem) []DurationBucketStat {
	defs := []struct {
		label string
		min   int
		max   int
	}{
		{"<60秒", 1, 59},
		{"60-90秒", 60, 90},
		{"91-120秒", 91, 120},
		{"121-180秒", 121, 180},
		{">180秒", 181, 99999},
	}
	total := len(items)
	res := make([]DurationBucketStat, len(defs))
	for i, def := range defs {
		var cnt int
		var heatSum float64
		plats := make(map[string]int)
		for _, d := range items {
			if d.AvgEpisodeSec >= def.min && d.AvgEpisodeSec <= def.max {
				cnt++
				heatSum += d.HeatScore
				plats[d.Platform]++
			}
		}
		share := 0.0
		avgHeat := 0.0
		if total > 0 {
			share = round1(float64(cnt) / float64(total) * 100.0)
		}
		if cnt > 0 {
			avgHeat = round1(heatSum / float64(cnt))
		}
		topPlat := ""
		if tops := topKeysByCount(plats, 1); len(tops) > 0 {
			topPlat = tops[0]
		}
		res[i] = DurationBucketStat{
			Label:       def.label,
			MinSec:      def.min,
			MaxSec:      def.max,
			Count:       cnt,
			SharePct:    share,
			AvgHeat:     avgHeat,
			TopPlatform: topPlat,
		}
	}
	return res
}

func buildPlatformStats(items []DramaItem) []PlatformStat {
	type acc struct {
		platform string
		market   string
		bizModel map[string]int
		count    int
		epSum    int
		secSum   int
		heatSum  float64
		themes   map[string]int
	}
	byPlat := make(map[string]*acc)
	for _, d := range items {
		a, ok := byPlat[d.Platform]
		if !ok {
			a = &acc{
				platform: d.Platform,
				market:   d.Market,
				bizModel: make(map[string]int),
				themes:   make(map[string]int),
			}
			byPlat[d.Platform] = a
		}
		a.count++
		a.epSum += d.Episodes
		a.secSum += d.AvgEpisodeSec
		a.heatSum += d.HeatScore
		a.bizModel[d.BusinessModel]++
		a.themes[d.Theme]++
	}

	total := float64(maxInt(len(items), 1))
	out := make([]PlatformStat, 0, len(byPlat))
	for _, a := range byPlat {
		avgSec := int(math.Round(float64(a.secSum) / float64(a.count)))
		topTheme := ""
		if t := topKeysByCount(a.themes, 1); len(t) > 0 {
			topTheme = t[0]
		}
		topModel := ""
		if m := topKeysByCount(a.bizModel, 1); len(m) > 0 {
			topModel = m[0]
		}
		out = append(out, PlatformStat{
			Platform:        a.platform,
			Market:          a.market,
			BusinessModel:   topModel,
			DramaCount:      a.count,
			SharePct:        round1(float64(a.count) / total * 100.0),
			AvgEpisodes:     round1(float64(a.epSum) / float64(a.count)),
			AvgEpisodeSec:   avgSec,
			AvgEpisodeLabel: FormatEpisodeDuration(avgSec),
			AvgHeat:         round1(a.heatSum / float64(a.count)),
			TotalHeat:       round1(a.heatSum),
			TopTheme:        topTheme,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TotalHeat != out[j].TotalHeat {
			return out[i].TotalHeat > out[j].TotalHeat
		}
		return out[i].DramaCount > out[j].DramaCount
	})
	return out
}

func buildThemeTrends(items []DramaItem) []ThemeTrend {
	type acc struct {
		theme     string
		count     int
		heatSum   float64
		growthSum float64
		plats     map[string]int
	}
	byTheme := make(map[string]*acc)
	for _, d := range items {
		a, ok := byTheme[d.Theme]
		if !ok {
			a = &acc{theme: d.Theme, plats: make(map[string]int)}
			byTheme[d.Theme] = a
		}
		a.count++
		a.heatSum += d.HeatScore
		a.growthSum += d.GrowthPct
		a.plats[d.Platform]++
	}

	total := float64(maxInt(len(items), 1))
	out := make([]ThemeTrend, 0, len(byTheme))
	for _, a := range byTheme {
		share := round1(float64(a.count) / total * 100.0)
		avgGrowth := round1(a.growthSum / float64(a.count))
		signal := "头部稳健"
		if avgGrowth >= 18.0 && share <= 12.0 {
			signal = "高增蓝海"
		} else if share >= 8.0 && avgGrowth < 12.0 {
			signal = "竞争红海"
		}
		topPlat := ""
		if p := topKeysByCount(a.plats, 1); len(p) > 0 {
			topPlat = p[0]
		}
		out = append(out, ThemeTrend{
			Theme:        a.theme,
			DramaCount:   a.count,
			SharePct:     share,
			TotalHeat:    round1(a.heatSum),
			AvgHeat:      round1(a.heatSum / float64(a.count)),
			AvgGrowthPct: avgGrowth,
			Signal:       signal,
			TopPlatform:  topPlat,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TotalHeat != out[j].TotalHeat {
			return out[i].TotalHeat > out[j].TotalHeat
		}
		return out[i].AvgGrowthPct > out[j].AvgGrowthPct
	})
	return out
}

func buildMusicMoodStats(items []MusicItem) []MusicMoodStat {
	total := float64(maxInt(len(items), 1))
	out := make([]MusicMoodStat, 0, len(AllMoodMeta))
	for _, meta := range AllMoodMeta {
		var domCnt, osCnt, safeCnt int
		var heatSum, growthSum float64
		var matched []MusicItem
		for _, m := range items {
			if m.MoodCategory != meta.Code {
				continue
			}
			matched = append(matched, m)
			if m.Market == MarketDomestic {
				domCnt++
			} else {
				osCnt++
			}
			if m.CommercialSafe {
				safeCnt++
			}
			heatSum += m.HeatScore
			growthSum += m.GrowthPct
		}
		sort.SliceStable(matched, func(i, j int) bool {
			return matched[i].HeatScore > matched[j].HeatScore
		})
		topTracks := make([]string, 0, 3)
		for i := 0; i < len(matched) && i < 3; i++ {
			topTracks = append(topTracks, matched[i].Title)
		}
		cnt := len(matched)
		avgHeat := 0.0
		avgGrowth := 0.0
		if cnt > 0 {
			avgHeat = round1(heatSum / float64(cnt))
			avgGrowth = round1(growthSum / float64(cnt))
		}
		out = append(out, MusicMoodStat{
			MoodCategory:        meta.Code,
			MoodLabel:           meta.Name,
			DomesticCount:       domCnt,
			OverseasCount:       osCnt,
			TotalCount:          cnt,
			SharePct:            round1(float64(cnt) / total * 100.0),
			AvgHeat:             avgHeat,
			AvgGrowthPct:        avgGrowth,
			CommercialSafeCount: safeCnt,
			TopTracks:           topTracks,
		})
	}
	return out
}

func buildChartSummaries(allDramas []DramaItem) []ChartSummaryItem {
	out := make([]ChartSummaryItem, 0, len(AllChartMeta))
	for _, meta := range AllChartMeta {
		filtered := FilterAndSortDramas(allDramas, DramaQuery{Chart: meta.Code})
		item := ChartSummaryItem{
			Chart: meta.Code,
			Name:  meta.Name,
			Count: len(filtered),
		}
		if len(filtered) > 0 {
			item.TopTitle = filtered[0].Title
			item.TopHeat = filtered[0].HeatDisplay
			var gSum float64
			for _, d := range filtered {
				gSum += d.GrowthPct
			}
			item.AvgGrowth = round1(gSum / float64(len(filtered)))
		}
		out = append(out, item)
	}
	return out
}

func buildDailyTrend(snaps []DailySnapshot) []DailyTrendPoint {
	out := make([]DailyTrendPoint, 0, len(snaps))
	for _, s := range snaps {
		var domH, osH float64
		for _, d := range s.Dramas {
			if d.Market == MarketDomestic {
				domH += d.HeatScore
			} else {
				osH += d.HeatScore
			}
		}
		out = append(out, DailyTrendPoint{
			Date:         s.Date,
			DomesticHeat: round1(domH),
			OverseasHeat: round1(osH),
			DramaCount:   len(s.Dramas),
			MusicCount:   len(s.Music),
		})
	}
	return out
}

func generateDirectionInsights(
	period Period,
	dom MarketOverview,
	os MarketOverview,
	epBuckets []EpisodeBucketStat,
	durBuckets []DurationBucketStat,
	plats []PlatformStat,
	themes []ThemeTrend,
	moods []MusicMoodStat,
) []DirectionInsight {
	var insights []DirectionInsight

	// 1. Domestic vs Overseas Pacing Comparison
	if dom.DramaCount > 0 && os.DramaCount > 0 {
		insights = append(insights, DirectionInsight{
			Dimension: "国内外节奏对比",
			Headline:  fmt.Sprintf("%s国内均集 %.1f 集（单集 %s），海外均集 %.1f 集（单集 %s）", PeriodLabel(period), dom.AvgEpisodes, dom.AvgEpisodeLabel, os.AvgEpisodes, os.AvgEpisodeLabel),
			Detail:    fmt.Sprintf("国内头号平台为 %s（热力 %s），海外头号平台为 %s（热力 %s，本土剧 %d 部 / 译制剧 %d 部）。", dom.TopPlatform, dom.TotalHeatDisplay, os.TopPlatform, os.TotalHeatDisplay, os.LocalDramaCount, os.DubbedDramaCount),
			ActionTip: "出海立项建议把总集数收紧在 55-75 集、单集 75-95 秒以内，并在第 8-11 集设置强悬念卡点付费。",
		})
	}

	// 2. Episode & Duration Sweet Spot
	var bestEp EpisodeBucketStat
	for _, b := range epBuckets {
		if b.Count > bestEp.Count {
			bestEp = b
		}
	}
	var bestDur DurationBucketStat
	for _, b := range durBuckets {
		if b.Count > bestDur.Count {
			bestDur = b
		}
	}
	if bestEp.Count > 0 && bestDur.Count > 0 {
		insights = append(insights, DirectionInsight{
			Dimension: "集数与时长黄金区间",
			Headline:  fmt.Sprintf("主力爆款集中在 %s（占比 %.1f%%）与单集 %s（占比 %.1f%%）", bestEp.Label, bestEp.SharePct, bestDur.Label, bestDur.SharePct),
			Detail:    fmt.Sprintf("%s 区间均值热力 %.1fW（代表题材：%s）；单集 %s 主力平台为 %s。", bestEp.Label, bestEp.AvgHeat, bestEp.TopTheme, bestDur.Label, bestDur.TopPlatform),
			ActionTip: "新剧剪辑严格把控前 3 秒钩子与 60-120 秒单集高密节奏，避免冗长铺垫导致投流完播下滑。",
		})
	}

	// 3. Blue-ocean Theme Signal
	var blueTheme *ThemeTrend
	for i := range themes {
		if themes[i].Signal == "高增蓝海" {
			if blueTheme == nil || themes[i].AvgGrowthPct > blueTheme.AvgGrowthPct {
				blueTheme = &themes[i]
			}
		}
	}
	if blueTheme != nil {
		insights = append(insights, DirectionInsight{
			Dimension: "题材风向·高增蓝海",
			Headline:  fmt.Sprintf("「%s」呈现高增蓝海信号，平均环比涨幅 +%.1f%%", blueTheme.Theme, blueTheme.AvgGrowthPct),
			Detail:    fmt.Sprintf("当前占比 %.1f%% 尚未过度拥挤，主力起量平台为 %s，均值热力 %.1fW。", blueTheme.SharePct, blueTheme.TopPlatform, blueTheme.AvgHeat),
			ActionTip: fmt.Sprintf("建议优先测试「%s」与强反转/豪门元素的微创新融合，抢占低 CPA 窗口期。", blueTheme.Theme),
		})
	} else if len(themes) > 0 {
		topT := themes[0]
		insights = append(insights, DirectionInsight{
			Dimension: "头部题材风向",
			Headline:  fmt.Sprintf("「%s」稳居总热力榜首（总热力 %.1fW，占比 %.1f%%）", topT.Theme, topT.TotalHeat, topT.SharePct),
			Detail:    fmt.Sprintf("主力平台为 %s，当前市场状态判定为「%s」。", topT.TopPlatform, topT.Signal),
			ActionTip: "头部大盘题材需在人设反差和前 5 集密集爽点上做差异化突破。",
		})
	}

	// 4. Viral Music Direction
	if len(moods) > 0 {
		bestMood := moods[0]
		for _, m := range moods[1:] {
			if m.AvgHeat > bestMood.AvgHeat {
				bestMood = m
			}
		}
		insights = append(insights, DirectionInsight{
			Dimension: "爆款短剧配乐风向",
			Headline:  fmt.Sprintf("「%s」均值热力最高（%.1fW），国内外共上榜 %d 首", bestMood.MoodLabel, bestMood.AvgHeat, bestMood.TotalCount),
			Detail:    fmt.Sprintf("国内 %d 首 / 海外 %d 首，其中 %d 首具备商用免版权/CML 合规标签，代表热曲：%s。", bestMood.DomesticCount, bestMood.OverseasCount, bestMood.CommercialSafeCount, strings.Join(bestMood.TopTracks, "、")),
			ActionTip: "信息流买量素材优先选用带商用免版权/CML 合规标识的强卡点配乐，避免出海投放遭遇版权下架。",
		})
	}

	// 5. Platform Leader
	if len(plats) > 0 {
		topP := plats[0]
		insights = append(insights, DirectionInsight{
			Dimension: "平台格局与变现方向",
			Headline:  fmt.Sprintf("%s 领跑当前周期（上榜 %d 部，占比 %.1f%%，模式：%s）", topP.Platform, topP.DramaCount, topP.SharePct, topP.BusinessModel),
			Detail:    fmt.Sprintf("该平台平均 %.1f 集、单集 %s，强势题材集中在「%s」。", topP.AvgEpisodes, topP.AvgEpisodeLabel, topP.TopTheme),
			ActionTip: "国内可同步采用「红果/番茄免费 IAA + 抖音端原生」双渠道分发，海外主攻北美英语本土剧并辅以东南亚/拉美译制剧放量。",
		})
	}

	return insights
}

func buildDramaFilterOptions(items []DramaItem) FilterOptions {
	plats := make(map[string]bool)
	themes := make(map[string]bool)
	langs := make(map[string]bool)
	regions := make(map[string]bool)
	prods := make(map[string]bool)
	biz := make(map[string]bool)
	ptypes := make(map[string]bool)

	for _, d := range items {
		if d.Platform != "" {
			plats[d.Platform] = true
		}
		if d.Theme != "" {
			themes[d.Theme] = true
		}
		if d.Language != "" {
			langs[d.Language] = true
		}
		if d.Region != "" {
			regions[d.Region] = true
		}
		if d.Producer != "" {
			prods[d.Producer] = true
		}
		if d.Publisher != "" {
			prods[d.Publisher] = true
		}
		if d.BusinessModel != "" {
			biz[d.BusinessModel] = true
		}
		if d.ProductionType != "" {
			ptypes[d.ProductionType] = true
		}
	}
	return FilterOptions{
		Platforms:       mapKeysSorted(plats),
		Themes:          mapKeysSorted(themes),
		Languages:       mapKeysSorted(langs),
		Regions:         mapKeysSorted(regions),
		Producers:       mapKeysSorted(prods),
		BusinessModels:  mapKeysSorted(biz),
		ProductionTypes: mapKeysSorted(ptypes),
	}
}

func buildMusicFilterOptions(items []MusicItem) MusicFilterOptions {
	plats := make(map[string]bool)
	langs := make(map[string]bool)
	for _, m := range items {
		if m.SourcePlatform != "" {
			plats[m.SourcePlatform] = true
		}
		if m.Language != "" {
			langs[m.Language] = true
		}
	}
	return MusicFilterOptions{
		Platforms: mapKeysSorted(plats),
		Languages: mapKeysSorted(langs),
		Moods:     AllMoodMeta,
	}
}

func topKeyByWeight(m map[string]float64) string {
	var bestK string
	var bestV float64 = -1
	for k, v := range m {
		if v > bestV || (v == bestV && k < bestK) {
			bestK = k
			bestV = v
		}
	}
	return bestK
}

func topKeysByCount(m map[string]int, limit int) []string {
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(m))
	for k, v := range m {
		list = append(list, kv{k: k, v: v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.k
	}
	return out
}

func mapKeysSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
