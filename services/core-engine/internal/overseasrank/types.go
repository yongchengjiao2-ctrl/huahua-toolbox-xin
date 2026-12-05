package overseasrank

import "errors"

var (
	ErrNotFound     = errors.New("overseas drama ranking entry not found")
	ErrInvalidInput = errors.New("invalid overseas drama ranking input")
)

// DramaRankEntry represents a single overseas short drama entry on a platform chart.
type DramaRankEntry struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	OriginalTitle    string   `json:"originalTitle"`
	Platform         string   `json:"platform"`
	Region           string   `json:"region"`
	Language         string   `json:"language"`
	Rank             int      `json:"rank"`
	HeatScore        float64  `json:"heatScore"`
	ViewsEst         int64    `json:"viewsEst"`
	Episodes         int      `json:"episodes"`
	PaywallEpisode   int      `json:"paywallEpisode"`
	AvgEpisodeSec    int      `json:"avgEpisodeSec"`
	TotalDurationMin float64  `json:"totalDurationMin"`
	Theme            string   `json:"theme"`
	SubThemes        []string `json:"subThemes"`
	ReleaseDate      string   `json:"releaseDate"`
	RankDate         string   `json:"rankDate"`
	Notes            string   `json:"notes"`
	CreatedAt        string   `json:"createdAt"`
	UpdatedAt        string   `json:"updatedAt"`
}

// Clone returns a deep copy of DramaRankEntry so callers cannot mutate service internals.
func (e DramaRankEntry) Clone() DramaRankEntry {
	cp := e
	if len(e.SubThemes) > 0 {
		cp.SubThemes = append([]string(nil), e.SubThemes...)
	} else {
		cp.SubThemes = []string{}
	}
	return cp
}

// FilterParams defines multi-dimensional filtering and sorting criteria.
type FilterParams struct {
	Platform    string `json:"platform,omitempty"`
	Theme       string `json:"theme,omitempty"`
	Region      string `json:"region,omitempty"`
	Language    string `json:"language,omitempty"`
	MinEpisodes int    `json:"minEpisodes,omitempty"`
	MaxEpisodes int    `json:"maxEpisodes,omitempty"`
	MinEpSec    int    `json:"minEpSec,omitempty"`
	MaxEpSec    int    `json:"maxEpSec,omitempty"`
	Search      string `json:"search,omitempty"`
	DateFrom    string `json:"dateFrom,omitempty"`
	DateTo      string `json:"dateTo,omitempty"`
	SortBy      string `json:"sortBy,omitempty"`
	SortDir     string `json:"sortDir,omitempty"`
}

// AnalyticsReport is the four-dimensional real-time aggregation payload rendered by the frontend.
type AnalyticsReport struct {
	Summary              AnalyticsSummary    `json:"summary"`
	ByPlatform           []PlatformStat      `json:"byPlatform"`
	ByTheme              []ThemeStat         `json:"byTheme"`
	EpisodeBuckets       []BucketStat        `json:"episodeBuckets"`
	DurationBuckets      []BucketStat        `json:"durationBuckets"`
	TotalDurationBuckets []BucketStat        `json:"totalDurationBuckets"`
	PlatformThemeMatrix  PlatformThemeMatrix `json:"platformThemeMatrix"`
	Insights             []InsightItem       `json:"insights"`
	FilterOptions        FilterOptions       `json:"filterOptions"`
}

// AnalyticsSummary aggregates headline KPI metrics for the filtered dataset.
type AnalyticsSummary struct {
	TotalShows          int     `json:"totalShows"`
	PlatformCount       int     `json:"platformCount"`
	ThemeCount          int     `json:"themeCount"`
	AvgEpisodes         float64 `json:"avgEpisodes"`
	MedianEpisodes      float64 `json:"medianEpisodes"`
	AvgPaywallEpisode   float64 `json:"avgPaywallEpisode"`
	AvgEpisodeSec       float64 `json:"avgEpisodeSec"`
	MedianEpisodeSec    float64 `json:"medianEpisodeSec"`
	AvgTotalDurationMin float64 `json:"avgTotalDurationMin"`
	TopPlatform         string  `json:"topPlatform"`
	TopPlatformShare    float64 `json:"topPlatformShare"`
	TopTheme            string  `json:"topTheme"`
	TopThemeShare       float64 `json:"topThemeShare"`
	AvgHeatScore        float64 `json:"avgHeatScore"`
}

// PlatformStat aggregates ranking metrics grouped by overseas platform.
type PlatformStat struct {
	Platform      string  `json:"platform"`
	Count         int     `json:"count"`
	SharePct      float64 `json:"sharePct"`
	AvgRank       float64 `json:"avgRank"`
	AvgHeat       float64 `json:"avgHeat"`
	AvgEpisodes   float64 `json:"avgEpisodes"`
	AvgEpisodeSec float64 `json:"avgEpisodeSec"`
	AvgTotalMin   float64 `json:"avgTotalMin"`
	TopTheme      string  `json:"topTheme"`
}

// ThemeStat aggregates ranking metrics grouped by primary drama theme.
type ThemeStat struct {
	Theme         string  `json:"theme"`
	Count         int     `json:"count"`
	SharePct      float64 `json:"sharePct"`
	AvgHeat       float64 `json:"avgHeat"`
	AvgEpisodes   float64 `json:"avgEpisodes"`
	AvgEpisodeSec float64 `json:"avgEpisodeSec"`
	AvgTotalMin   float64 `json:"avgTotalMin"`
	TopPlatform   string  `json:"topPlatform"`
}

// BucketStat represents distribution metrics for episode count, episode duration, or total duration buckets.
type BucketStat struct {
	Label      string  `json:"label"`
	Min        int     `json:"min"`
	Max        int     `json:"max"`
	Count      int     `json:"count"`
	SharePct   float64 `json:"sharePct"`
	AvgHeat    float64 `json:"avgHeat"`
	AvgPaywall float64 `json:"avgPaywall"`
}

// PlatformThemeMatrix represents the platform x theme cross heatmap matrix.
type PlatformThemeMatrix struct {
	Platforms []string     `json:"platforms"`
	Themes    []string     `json:"themes"`
	Cells     []MatrixCell `json:"cells"`
}

// MatrixCell stores aggregated metrics for a specific (platform, theme) intersection.
type MatrixCell struct {
	Platform      string  `json:"platform"`
	Theme         string  `json:"theme"`
	Count         int     `json:"count"`
	AvgHeat       float64 `json:"avgHeat"`
	AvgEpisodes   float64 `json:"avgEpisodes"`
	AvgEpisodeSec float64 `json:"avgEpisodeSec"`
}

// InsightItem captures an automated greenlight/selection strategy insight.
type InsightItem struct {
	Category    string `json:"category"` // "platform" | "episodes" | "duration" | "theme"
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	MetricBadge string `json:"metricBadge"`
}

// FilterOptions holds deduplicated dropdown values across the entire dataset.
type FilterOptions struct {
	Platforms []string `json:"platforms"`
	Themes    []string `json:"themes"`
	Regions   []string `json:"regions"`
	Languages []string `json:"languages"`
}

// ImportRequest is the payload for bulk CSV/TSV/JSON import.
type ImportRequest struct {
	Format  string `json:"format"`
	Content string `json:"content"`
}

// ImportResult reports outcomes from a bulk import operation.
type ImportResult struct {
	Imported int      `json:"imported"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors"`
}

// persistedState is the on-disk JSON envelope stored in data-dir/overseas_ranking.json.
type persistedState struct {
	Version   int              `json:"version"`
	UpdatedAt string           `json:"updatedAt"`
	Entries   []DramaRankEntry `json:"entries"`
}
