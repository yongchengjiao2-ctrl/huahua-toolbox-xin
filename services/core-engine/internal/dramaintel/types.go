package dramaintel

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	// BrandName is the unified product brand used across reports and exports.
	BrandName = "花花工具箱"
)

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrUnsafeSourceURL = errors.New("unsafe external source URL")
	ErrRunInProgress   = errors.New("collection run already in progress")
)

// ChartType aligns with DataEye 「剧查查」 mini-program ranking tabs.
type ChartType string

const (
	ChartAll        ChartType = "all"
	ChartHeat       ChartType = "heat"        // 热力榜
	ChartRising     ChartType = "rising"      // 飙升榜
	ChartNewRelease ChartType = "new_release" // 新剧榜
	ChartNativeHot  ChartType = "native_hot"  // 端原生热播榜
	ChartFreeDrama  ChartType = "free_drama"  // 免费短剧榜
	ChartOverseas   ChartType = "overseas"    // 海外短剧榜（出海榜）
)

// Period represents the aggregation window.
type Period string

const (
	PeriodDaily   Period = "daily"
	PeriodWeekly  Period = "weekly"
	PeriodMonthly Period = "monthly"
)

// Market scope constants.
const (
	MarketAll      = "all"
	MarketDomestic = "domestic"
	MarketOverseas = "overseas"
)

// BusinessModel constants matching domestic & overseas short drama monetization.
const (
	ModelIAP    = "付费IAP"
	ModelIAA    = "免费IAA"
	ModelNative = "端原生"
)

// ProductionType distinguishes domestic original, overseas native, and overseas dubbed/translated dramas.
const (
	ProdDomesticOriginal  = "国内原创"
	ProdOverseasLocal     = "海外本土剧"
	ProdOverseasDubbed    = "海外译制剧"
)

// MoodCategory classifies viral short drama BGM by dramatic beat-drop emotion.
type MoodCategory string

const (
	MoodReverseEpic   MoodCategory = "reverse_epic"   // 逆袭打脸·高燃卡点
	MoodSuspenseTwist MoodCategory = "suspense_twist" // 悬疑反转·暗黑压迫
	MoodEmotionalTear MoodCategory = "emotional_tear" // 虐心泪点·抒情氛围
	MoodSweetComedy   MoodCategory = "sweet_comedy"   // 甜宠搞笑·反差洗脑
)

// ChartMeta describes a single DataEye 「剧查查」 ranking board.
type ChartMeta struct {
	Code          ChartType `json:"code"`
	Name          string    `json:"name"`
	ShortLabel    string    `json:"shortLabel"`
	Description   string    `json:"description"`
	DefaultMarket string    `json:"defaultMarket"`
}

// MoodMeta describes a viral short drama music mood category.
type MoodMeta struct {
	Code        MoodCategory `json:"code"`
	Name        string       `json:"name"`
	ShortLabel  string       `json:"shortLabel"`
	Description string       `json:"description"`
}

// AllChartMeta lists the 6 canonical DataEye 「剧查查」 boards in display order.
var AllChartMeta = []ChartMeta{
	{
		Code:          ChartHeat,
		Name:          "热力榜",
		ShortLabel:    "热力榜",
		Description:   "国内短剧投流与综合热力值榜，追踪热力值、持续投放天数与排名升降趋势",
		DefaultMarket: MarketDomestic,
	},
	{
		Code:          ChartRising,
		Name:          "飙升榜",
		ShortLabel:    "飙升榜",
		Description:   "日/周环比爆发增长黑马榜，快速识别起量拐点与高增爆款",
		DefaultMarket: MarketAll,
	},
	{
		Code:          ChartNewRelease,
		Name:          "新剧榜",
		ShortLabel:    "新剧榜",
		Description:   "近期上新首发表现榜，跟踪首日/首周跑量与付费转化表现",
		DefaultMarket: MarketAll,
	},
	{
		Code:          ChartNativeHot,
		Name:          "端原生热播榜",
		ShortLabel:    "端原生热播",
		Description:   "抖音端原生、快手星芒等自然流量账号播放增量与互动热播榜",
		DefaultMarket: MarketDomestic,
	},
	{
		Code:          ChartFreeDrama,
		Name:          "免费短剧榜",
		ShortLabel:    "免费短剧",
		Description:   "红果短剧、番茄短剧、七猫短剧、河马剧场等 IAA 免费短剧热度榜",
		DefaultMarket: MarketDomestic,
	},
	{
		Code:          ChartOverseas,
		Name:          "海外短剧榜",
		ShortLabel:    "海外短剧",
		Description:   "ReelShort、DramaBox、ShortMax、NetShort 等出海短剧榜，区分海外本土剧与译制剧及多语种表现",
		DefaultMarket: MarketOverseas,
	},
}

// AllMoodMeta lists the 4 viral short drama music emotion categories.
var AllMoodMeta = []MoodMeta{
	{
		Code:        MoodReverseEpic,
		Name:        "逆袭打脸·高燃卡点",
		ShortLabel:  "逆袭高燃",
		Description: "亮明身份、绝地反击、当众打脸、豪门撑腰等强节奏爆发卡点配乐",
	},
	{
		Code:        MoodSuspenseTwist,
		Name:        "悬疑反转·暗黑压迫",
		ShortLabel:  "悬疑反转",
		Description: "阴谋揭露、身份危机、追杀博弈、黑化复仇与暗黑氛围铺垫配乐",
	},
	{
		Code:        MoodEmotionalTear,
		Name:        "虐心泪点·抒情氛围",
		ShortLabel:  "虐心抒情",
		Description: "误会决裂、追妻火葬场、生死离别、年代温情与泪点升华配乐",
	},
	{
		Code:        MoodSweetComedy,
		Name:        "甜宠搞笑·反差洗脑",
		ShortLabel:  "甜宠搞笑",
		Description: "契约闪婚撒糖、萌宝助攻、沙雕反差、轻喜剧转场与洗脑节奏配乐",
	},
}

// AllDramaThemes strictly covers DataEye 「剧查查」 21+ mainstream themes.
var AllDramaThemes = []string{
	"女频情感",
	"男频逆袭",
	"霸总甜宠",
	"虐恋情深",
	"战神归来",
	"穿越重生",
	"萌宝复仇",
	"真假千金",
	"年代剧",
	"悬疑反转",
	"权谋古装",
	"科幻系统",
	"狼人吸血鬼",
	"闪婚豪门",
	"家庭伦理",
	"都市职场",
	"神医下山",
	"文旅定制",
	"青春校园",
	"复仇爽剧",
	"乡村喜剧",
	"银发情感",
}

// DramaItem is a unified domestic & overseas short drama intelligence entity.
type DramaItem struct {
	ID               string      `json:"id"`
	Title            string      `json:"title"`
	OriginalTitle    string      `json:"originalTitle"`
	Market           string      `json:"market"`
	Region           string      `json:"region"`
	Language         string      `json:"language"`
	ChartTypes       []ChartType `json:"chartTypes"`
	Rank             int         `json:"rank"`
	RankDelta        int         `json:"rankDelta"`
	RankDeltaLabel   string      `json:"rankDeltaLabel"`
	IsNew            bool        `json:"isNew"`
	Platform         string      `json:"platform"`
	BusinessModel    string      `json:"businessModel"`
	ProductionType   string      `json:"productionType"`
	Episodes         int         `json:"episodes"`
	AvgEpisodeSec    int         `json:"avgEpisodeSec"`
	AvgEpisodeLabel  string      `json:"avgEpisodeLabel"`
	TotalDurationMin float64     `json:"totalDurationMin"`
	PaywallEpisode   int         `json:"paywallEpisode"`
	Theme            string      `json:"theme"`
	SubThemes        []string    `json:"subThemes"`
	Producer         string      `json:"producer"`
	Publisher        string      `json:"publisher"`
	HeatScore        float64     `json:"heatScore"`
	HeatDisplay      string      `json:"heatDisplay"`
	GrowthPct        float64     `json:"growthPct"`
	ViewsDelta       int64       `json:"viewsDelta"`
	RunningDays      int         `json:"runningDays"`
	ReleaseDate      string      `json:"releaseDate"`
	SnapshotDate     string      `json:"snapshotDate"`
	SourceName       string      `json:"sourceName"`
	SourceURL        string      `json:"sourceUrl"`
}

// MusicItem represents a domestic or overseas viral short drama BGM track.
type MusicItem struct {
	ID             string       `json:"id"`
	Rank           int          `json:"rank"`
	RankDelta      int          `json:"rankDelta"`
	RankDeltaLabel string       `json:"rankDeltaLabel"`
	IsNew          bool         `json:"isNew"`
	Title          string       `json:"title"`
	Artist         string       `json:"artist"`
	Market         string       `json:"market"`
	Language       string       `json:"language"`
	SourcePlatform string       `json:"sourcePlatform"`
	MoodCategory   MoodCategory `json:"moodCategory"`
	MoodLabel      string       `json:"moodLabel"`
	PlotScenes     []string     `json:"plotScenes"`
	DropHookHint   string       `json:"dropHookHint"`
	BPM            int          `json:"bpm"`
	DurationSec    int          `json:"durationSec"`
	CommercialSafe bool         `json:"commercialSafe"`
	HeatScore      float64      `json:"heatScore"`
	HeatDisplay    string       `json:"heatDisplay"`
	GrowthPct      float64      `json:"growthPct"`
	LinkedDramas   []string     `json:"linkedDramas"`
	PreviewURL     string       `json:"previewUrl"`
	SnapshotDate   string       `json:"snapshotDate"`
	SourceName     string       `json:"sourceName"`
}

// DailySnapshot stores a full day's domestic & overseas drama + music intelligence.
type DailySnapshot struct {
	Date        string      `json:"date"`
	GeneratedAt string      `json:"generatedAt"`
	Trigger     string      `json:"trigger"`
	Dramas      []DramaItem `json:"dramas"`
	Music       []MusicItem `json:"music"`
}

// DramaQuery defines multi-dimensional filters for short drama charts.
type DramaQuery struct {
	Chart          ChartType
	Period         Period
	Market         string
	Date           string
	Platform       string
	Theme          string
	Language       string
	Region         string
	BusinessModel  string
	ProductionType string
	Producer       string
	Search         string
	MinEpisodes    int
	MaxEpisodes    int
	MinEpSec       int
	MaxEpSec       int
	SortBy         string
	SortDir        string
	Limit          int
}

// MusicQuery defines filters for domestic & overseas viral short drama music.
type MusicQuery struct {
	RealOnly       bool
	Period         Period
	Market         string
	Date           string
	Mood           MoodCategory
	Platform       string
	Language       string
	CommercialOnly bool
	Search         string
	SortBy         string
	SortDir        string
	Limit          int
}

// CompanyQuery defines filters for producer / publisher company library ranking.
type CompanyQuery struct {
	Period Period
	Market string
	Date   string
	Role   string
	Search string
	Limit  int
}

// MarketOverview summarizes key metrics for domestic or overseas short drama market.
type MarketOverview struct {
	Market             string  `json:"market"`
	MarketLabel        string  `json:"marketLabel"`
	DramaCount         int     `json:"dramaCount"`
	TotalHeat          float64 `json:"totalHeat"`
	TotalHeatDisplay   string  `json:"totalHeatDisplay"`
	AvgHeat            float64 `json:"avgHeat"`
	AvgEpisodes        float64 `json:"avgEpisodes"`
	AvgEpisodeSec      int     `json:"avgEpisodeSec"`
	AvgEpisodeLabel    string  `json:"avgEpisodeLabel"`
	AvgTotalMinutes    float64 `json:"avgTotalMinutes"`
	TopPlatform        string  `json:"topPlatform"`
	TopTheme           string  `json:"topTheme"`
	NewReleaseCount    int     `json:"newReleaseCount"`
	AvgGrowthPct       float64 `json:"avgGrowthPct"`
	TotalViewsDelta    int64   `json:"totalViewsDelta"`
	LocalDramaCount    int     `json:"localDramaCount,omitempty"`
	DubbedDramaCount   int     `json:"dubbedDramaCount,omitempty"`
}

// EpisodeBucketStat aggregates drama distribution by episode count bucket.
type EpisodeBucketStat struct {
	Label    string  `json:"label"`
	Min      int     `json:"min"`
	Max      int     `json:"max"`
	Count    int     `json:"count"`
	SharePct float64 `json:"sharePct"`
	AvgHeat  float64 `json:"avgHeat"`
	TopTheme string  `json:"topTheme"`
}

// DurationBucketStat aggregates drama distribution by single-episode duration bucket.
type DurationBucketStat struct {
	Label       string  `json:"label"`
	MinSec      int     `json:"minSec"`
	MaxSec      int     `json:"maxSec"`
	Count       int     `json:"count"`
	SharePct    float64 `json:"sharePct"`
	AvgHeat     float64 `json:"avgHeat"`
	TopPlatform string  `json:"topPlatform"`
}

// PlatformStat summarizes a publishing platform's share, pacing, and strength.
type PlatformStat struct {
	Platform        string  `json:"platform"`
	Market          string  `json:"market"`
	BusinessModel   string  `json:"businessModel"`
	DramaCount      int     `json:"dramaCount"`
	SharePct        float64 `json:"sharePct"`
	AvgEpisodes     float64 `json:"avgEpisodes"`
	AvgEpisodeSec   int     `json:"avgEpisodeSec"`
	AvgEpisodeLabel string  `json:"avgEpisodeLabel"`
	AvgHeat         float64 `json:"avgHeat"`
	TotalHeat       float64 `json:"totalHeat"`
	TopTheme        string  `json:"topTheme"`
}

// ThemeTrend captures heat, share, growth momentum, and blue/red-ocean signal per theme.
type ThemeTrend struct {
	Theme        string  `json:"theme"`
	DramaCount   int     `json:"dramaCount"`
	SharePct     float64 `json:"sharePct"`
	TotalHeat    float64 `json:"totalHeat"`
	AvgHeat      float64 `json:"avgHeat"`
	AvgGrowthPct float64 `json:"avgGrowthPct"`
	Signal       string  `json:"signal"` // 高增蓝海 / 头部稳健 / 竞争红海
	TopPlatform  string  `json:"topPlatform"`
}

// CompanyStat aggregates producer / publisher studio strength.
type CompanyStat struct {
	Name                string   `json:"name"`
	Role                string   `json:"role"` // 承制方 / 出品方 / 出品兼承制
	Market              string   `json:"market"`
	WorkCount           int      `json:"workCount"`
	TotalHeat           float64  `json:"totalHeat"`
	TotalHeatDisplay    string   `json:"totalHeatDisplay"`
	AvgHeat             float64  `json:"avgHeat"`
	HitRatePct          float64  `json:"hitRatePct"`
	TopThemes           []string `json:"topThemes"`
	RepresentativeWorks []string `json:"representativeWorks"`
	Platforms           []string `json:"platforms"`
}

// MusicMoodStat compares domestic vs overseas viral BGM mood trends.
type MusicMoodStat struct {
	MoodCategory        MoodCategory `json:"moodCategory"`
	MoodLabel           string       `json:"moodLabel"`
	DomesticCount       int          `json:"domesticCount"`
	OverseasCount       int          `json:"overseasCount"`
	TotalCount          int          `json:"totalCount"`
	SharePct            float64      `json:"sharePct"`
	AvgHeat             float64      `json:"avgHeat"`
	AvgGrowthPct        float64      `json:"avgGrowthPct"`
	CommercialSafeCount int          `json:"commercialSafeCount"`
	TopTracks           []string     `json:"topTracks"`
}

// ChartSummaryItem gives quick per-chart counts & leader for dashboard tabs.
type ChartSummaryItem struct {
	Chart      ChartType `json:"chart"`
	Name       string    `json:"name"`
	Count      int       `json:"count"`
	TopTitle   string    `json:"topTitle"`
	TopHeat    string    `json:"topHeat"`
	AvgGrowth  float64   `json:"avgGrowthPct"`
}

// DailyTrendPoint tracks day-by-day domestic & overseas heat across the period window.
type DailyTrendPoint struct {
	Date         string  `json:"date"`
	DomesticHeat float64 `json:"domesticHeat"`
	OverseasHeat float64 `json:"overseasHeat"`
	DramaCount   int     `json:"dramaCount"`
	MusicCount   int     `json:"musicCount"`
}

// DirectionInsight provides actionable content/music direction commentary.
type DirectionInsight struct {
	Dimension string `json:"dimension"`
	Headline  string `json:"headline"`
	Detail    string `json:"detail"`
	ActionTip string `json:"actionTip"`
}

// SchedulerBrief embeds lightweight daily task status into dashboard responses.
type SchedulerBrief struct {
	Enabled         bool   `json:"enabled"`
	RunTime         string `json:"runTime"`
	Timezone        string `json:"timezone"`
	TodayCompleted  bool   `json:"todayCompleted"`
	LastSuccessDate string `json:"lastSuccessDate"`
	NextRunAt       string `json:"nextRunAt"`
	ConsecutiveDays int    `json:"consecutiveDays"`
	Running         bool   `json:"running"`
}

// DataDirectionReport is the full daily/weekly/monthly intelligence overview.
type DataDirectionReport struct {
	OK               bool                 `json:"ok"`
	Brand            string               `json:"brand"`
	Period           Period               `json:"period"`
	PeriodLabel      string               `json:"periodLabel"`
	Market           string               `json:"market"`
	MarketLabel      string               `json:"marketLabel"`
	StartDate        string               `json:"startDate"`
	EndDate          string               `json:"endDate"`
	SnapshotDays     int                  `json:"snapshotDays"`
	TotalDramas      int                  `json:"totalDramas"`
	TotalMusic       int                  `json:"totalMusic"`
	DomesticOverview MarketOverview       `json:"domesticOverview"`
	OverseasOverview MarketOverview       `json:"overseasOverview"`
	EpisodeBuckets   []EpisodeBucketStat  `json:"episodeBuckets"`
	DurationBuckets  []DurationBucketStat `json:"durationBuckets"`
	PlatformStats    []PlatformStat       `json:"platformStats"`
	ThemeTrends      []ThemeTrend         `json:"themeTrends"`
	CompanyRanking   []CompanyStat        `json:"companyRanking"`
	MusicMoodStats   []MusicMoodStat      `json:"musicMoodStats"`
	ChartSummary     []ChartSummaryItem   `json:"chartSummary"`
	DailyTrend       []DailyTrendPoint    `json:"dailyTrend"`
	Insights         []DirectionInsight   `json:"insights"`
	Scheduler        SchedulerBrief       `json:"scheduler"`
	ChartMeta        []ChartMeta          `json:"chartMeta"`
	MoodMeta         []MoodMeta           `json:"moodMeta"`
	AllThemes        []string             `json:"allThemes"`
}

// FilterOptions exposes available facet values for chart filtering UI.
type FilterOptions struct {
	Platforms       []string `json:"platforms"`
	Themes          []string `json:"themes"`
	Languages       []string `json:"languages"`
	Regions         []string `json:"regions"`
	Producers       []string `json:"producers"`
	BusinessModels  []string `json:"businessModels"`
	ProductionTypes []string `json:"productionTypes"`
}

// MusicFilterOptions exposes available facet values for music filtering UI.
type MusicFilterOptions struct {
	Platforms []string   `json:"platforms"`
	Languages []string   `json:"languages"`
	Moods     []MoodMeta `json:"moods"`
}

// ChartsResponse is returned by GET /api/v1/drama-intel/charts.
type ChartsResponse struct {
	OK            bool               `json:"ok"`
	Brand         string             `json:"brand"`
	Chart         ChartType          `json:"chart"`
	ChartName     string             `json:"chartName"`
	Period        Period             `json:"period"`
	PeriodLabel   string             `json:"periodLabel"`
	Market        string             `json:"market"`
	StartDate     string             `json:"startDate"`
	EndDate       string             `json:"endDate"`
	SnapshotDays  int                `json:"snapshotDays"`
	Total         int                `json:"total"`
	AllTotal      int                `json:"allTotal"`
	Items         []DramaItem        `json:"items"`
	ChartTabs     []ChartSummaryItem `json:"chartTabs"`
	FilterOptions FilterOptions      `json:"filterOptions"`
}

// MusicResponse is returned by GET /api/v1/drama-intel/music.
type MusicResponse struct {
	OK            bool               `json:"ok"`
	Brand         string             `json:"brand"`
	Period        Period             `json:"period"`
	PeriodLabel   string             `json:"periodLabel"`
	Market        string             `json:"market"`
	StartDate     string             `json:"startDate"`
	EndDate       string             `json:"endDate"`
	SnapshotDays  int                `json:"snapshotDays"`
	Total         int                `json:"total"`
	AllTotal      int                `json:"allTotal"`
	Items         []MusicItem        `json:"items"`
	MoodStats     []MusicMoodStat    `json:"moodStats"`
	FilterOptions MusicFilterOptions `json:"filterOptions"`
}

// CompaniesResponse is returned by GET /api/v1/drama-intel/companies.
type CompaniesResponse struct {
	OK           bool          `json:"ok"`
	Brand        string        `json:"brand"`
	Period       Period        `json:"period"`
	PeriodLabel  string        `json:"periodLabel"`
	Market       string        `json:"market"`
	StartDate    string        `json:"startDate"`
	EndDate      string        `json:"endDate"`
	SnapshotDays int           `json:"snapshotDays"`
	Total        int           `json:"total"`
	Items        []CompanyStat `json:"items"`
}

// ExternalSource represents a user-configured external JSON/RSS/CSV drama or music feed.
type ExternalSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`   // "drama" | "music" | "mixed"
	Market  string `json:"market"` // "domestic" | "overseas" | "all"
	Format  string `json:"format"` // "json" | "rss" | "csv" | "auto"
	Enabled bool   `json:"enabled"`
}

// SchedulerConfig is persisted to scheduler_config.json.
type SchedulerConfig struct {
	Enabled           bool             `json:"enabled"`
	RunHour           int              `json:"runHour"`
	RunMinute         int              `json:"runMinute"`
	Timezone          string           `json:"timezone"`
	AutoCatchUp       bool             `json:"autoCatchUp"`
	EnablePublicFeeds bool             `json:"enablePublicFeeds"`
	CustomSources     []ExternalSource `json:"customSources"`
}

// SourceCollectStatus captures the result of fetching one upstream source.
type SourceCollectStatus struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	URL        string `json:"url"`
	Kind       string `json:"kind"`
	Market     string `json:"market"`
	OK         bool   `json:"ok"`
	ItemsCount int    `json:"itemsCount"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

// SchedulerRunLog records a single daily or manual collection execution.
type SchedulerRunLog struct {
	RunID           string                `json:"runId"`
	Trigger         string                `json:"trigger"`
	TargetDate      string                `json:"targetDate"`
	StartedAt       string                `json:"startedAt"`
	FinishedAt      string                `json:"finishedAt"`
	DurationMs      int64                 `json:"durationMs"`
	Success         bool                  `json:"success"`
	PartialFailure  bool                  `json:"partialFailure"`
	DramasCollected int                   `json:"dramasCollected"`
	MusicCollected  int                   `json:"musicCollected"`
	LiveItemsMerged int                   `json:"liveItemsMerged"`
	Summary         string                `json:"summary"`
	Error           string                `json:"error,omitempty"`
	Sources         []SourceCollectStatus `json:"sources"`
}

// SchedulerState is persisted to scheduler_state.json.
type SchedulerState struct {
	LastRunAt       string            `json:"lastRunAt"`
	LastSuccessDate string            `json:"lastSuccessDate"`
	NextRunAt       string            `json:"nextRunAt"`
	TotalRuns       int               `json:"totalRuns"`
	ConsecutiveDays int               `json:"consecutiveDays"`
	TodayCompleted  bool              `json:"todayCompleted"`
	Running         bool              `json:"running"`
	LastRunSummary  string            `json:"lastRunSummary"`
	RecentRuns      []SchedulerRunLog `json:"recentRuns"`
}

// SchedulerStatusResponse is returned by GET /api/v1/drama-intel/scheduler/status.
type SchedulerStatusResponse struct {
	OK            bool            `json:"ok"`
	Brand         string          `json:"brand"`
	Config        SchedulerConfig `json:"config"`
	State         SchedulerState  `json:"state"`
	SnapshotCount int             `json:"snapshotCount"`
	SnapshotDates []string        `json:"snapshotDates"`
}

// ImportRequest supports JSON or CSV import for drama or music records.
type ImportRequest struct {
	Kind    string      `json:"kind"`    // "drama" | "music"
	Format  string      `json:"format"`  // "json" | "csv"
	Date    string      `json:"date"`    // optional YYYY-MM-DD
	Content string      `json:"content"` // raw CSV or JSON string
	Dramas  []DramaItem `json:"dramas"`
	Music   []MusicItem `json:"music"`
}

// ImportResult summarizes an import operation.
type ImportResult struct {
	OK              bool     `json:"ok"`
	Kind            string   `json:"kind"`
	SnapshotDate    string   `json:"snapshotDate"`
	Imported        int      `json:"imported"`
	Updated         int      `json:"updated"`
	Skipped         int      `json:"skipped"`
	TotalInSnapshot int      `json:"totalInSnapshot"`
	Errors          []string `json:"errors,omitempty"`
}

// NormalizePeriod returns a validated Period (defaults to daily).
func NormalizePeriod(raw string) Period {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "weekly", "week", "7d", "周榜":
		return PeriodWeekly
	case "monthly", "month", "30d", "月榜":
		return PeriodMonthly
	default:
		return PeriodDaily
	}
}

// PeriodLabel returns the Chinese display name for a Period.
func PeriodLabel(p Period) string {
	switch p {
	case PeriodWeekly:
		return "周榜（近7日汇总）"
	case PeriodMonthly:
		return "月榜（近30日汇总）"
	default:
		return "日榜"
	}
}

// NormalizeMarket returns a validated market scope ("all", "domestic", or "overseas").
func NormalizeMarket(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "domestic", "cn", "china", "国内", "中国", "中国大陆":
		return MarketDomestic
	case "overseas", "global", "abroad", "出海", "海外":
		return MarketOverseas
	default:
		return MarketAll
	}
}

// MarketLabel returns Chinese display label for market.
func MarketLabel(m string) string {
	switch m {
	case MarketDomestic:
		return "国内短剧"
	case MarketOverseas:
		return "海外短剧"
	default:
		return "国内外全域"
	}
}

// NormalizeChartType maps query parameters or Chinese labels to canonical ChartType.
func NormalizeChartType(raw string) ChartType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "heat", "热力榜":
		return ChartHeat
	case "rising", "飙升榜":
		return ChartRising
	case "new_release", "new", "新剧榜":
		return ChartNewRelease
	case "native_hot", "native", "端原生热播榜", "端原生":
		return ChartNativeHot
	case "free_drama", "free", "免费短剧榜", "免费榜":
		return ChartFreeDrama
	case "overseas", "出海榜", "海外短剧榜", "海外榜":
		return ChartOverseas
	default:
		return ChartAll
	}
}

// ChartName returns the Chinese label of a ChartType.
func ChartName(ct ChartType) string {
	for _, m := range AllChartMeta {
		if m.Code == ct {
			return m.Name
		}
	}
	return "全榜单汇总"
}

// NormalizeMoodCategory maps query params or Chinese labels to MoodCategory.
func NormalizeMoodCategory(raw string) MoodCategory {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "reverse_epic" || strings.Contains(s, "逆袭") || strings.Contains(s, "高燃") || strings.Contains(s, "打脸"):
		return MoodReverseEpic
	case s == "suspense_twist" || strings.Contains(s, "悬疑") || strings.Contains(s, "暗黑") || strings.Contains(s, "反转"):
		return MoodSuspenseTwist
	case s == "emotional_tear" || strings.Contains(s, "虐心") || strings.Contains(s, "泪点") || strings.Contains(s, "抒情"):
		return MoodEmotionalTear
	case s == "sweet_comedy" || strings.Contains(s, "甜宠") || strings.Contains(s, "搞笑") || strings.Contains(s, "洗脑"):
		return MoodSweetComedy
	default:
		return ""
	}
}

// MoodLabel returns the official label for a MoodCategory.
func MoodLabel(cat MoodCategory) string {
	for _, m := range AllMoodMeta {
		if m.Code == cat {
			return m.Name
		}
	}
	return "逆袭打脸·高燃卡点"
}

// FormatEpisodeDuration converts single-episode seconds into readable Chinese duration.
func FormatEpisodeDuration(sec int) string {
	if sec <= 0 {
		return "未知"
	}
	if sec < 60 {
		return fmt.Sprintf("%d秒", sec)
	}
	mins := sec / 60
	rem := sec % 60
	if rem == 0 {
		return fmt.Sprintf("%d分钟", mins)
	}
	return fmt.Sprintf("%d分%02d秒", mins, rem)
}

// FormatHeatScore formats heat score (in 10k/万 units) e.g. 861.8W.
func FormatHeatScore(heat float64) string {
	if heat < 0 {
		heat = 0
	}
	return fmt.Sprintf("%.1fW", round1(heat))
}

// FormatRankDelta produces a clean UI label for rank change.
func FormatRankDelta(delta int, isNew bool) string {
	if isNew {
		return "新上榜"
	}
	if delta > 0 {
		return fmt.Sprintf("+%d", delta)
	}
	if delta < 0 {
		return fmt.Sprintf("%d", delta)
	}
	return "持平"
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// NormalizeDramaItem fills derived display fields and defaults cleanly.
func NormalizeDramaItem(d *DramaItem) {
	d.ID = strings.TrimSpace(d.ID)
	d.Title = strings.TrimSpace(d.Title)
	d.OriginalTitle = strings.TrimSpace(d.OriginalTitle)
	d.Market = NormalizeMarket(d.Market)
	if d.Market == MarketAll {
		if isOverseasPlatform(d.Platform) {
			d.Market = MarketOverseas
		} else {
			d.Market = MarketDomestic
		}
	}
	if d.Region == "" {
		if d.Market == MarketOverseas {
			d.Region = "北美"
		} else {
			d.Region = "中国大陆"
		}
	}
	if d.Language == "" {
		if d.Market == MarketOverseas {
			d.Language = "英语"
		} else {
			d.Language = "中文"
		}
	}
	if d.Platform == "" {
		if d.Market == MarketOverseas {
			d.Platform = "ReelShort"
		} else {
			d.Platform = "抖音小程序"
		}
	}
	if d.BusinessModel == "" {
		switch {
		case strings.Contains(d.Platform, "红果") || strings.Contains(d.Platform, "番茄") || strings.Contains(d.Platform, "七猫") || strings.Contains(d.Platform, "河马"):
			d.BusinessModel = ModelIAA
		case strings.Contains(d.Platform, "端原生") || strings.Contains(d.Platform, "星芒"):
			d.BusinessModel = ModelNative
		default:
			d.BusinessModel = ModelIAP
		}
	}
	if d.ProductionType == "" {
		if d.Market == MarketOverseas {
			d.ProductionType = ProdOverseasLocal
		} else {
			d.ProductionType = ProdDomesticOriginal
		}
	}
	if d.Theme == "" {
		d.Theme = "女频情感"
	}
	if d.Producer == "" {
		d.Producer = "独立制作团队"
	}
	if d.Publisher == "" {
		d.Publisher = d.Producer
	}
	if d.Episodes <= 0 {
		d.Episodes = 60
	}
	if d.AvgEpisodeSec <= 0 {
		d.AvgEpisodeSec = 90
	}
	d.AvgEpisodeLabel = FormatEpisodeDuration(d.AvgEpisodeSec)
	d.TotalDurationMin = round1(float64(d.Episodes*d.AvgEpisodeSec) / 60.0)
	if d.HeatScore < 0 {
		d.HeatScore = 0
	}
	d.HeatScore = round1(d.HeatScore)
	d.HeatDisplay = FormatHeatScore(d.HeatScore)
	d.GrowthPct = round1(d.GrowthPct)
	d.RankDeltaLabel = FormatRankDelta(d.RankDelta, d.IsNew)
	if d.RunningDays <= 0 {
		d.RunningDays = 1
	}
	if len(d.ChartTypes) == 0 {
		if d.Market == MarketOverseas {
			d.ChartTypes = []ChartType{ChartOverseas}
		} else if d.BusinessModel == ModelIAA {
			d.ChartTypes = []ChartType{ChartFreeDrama, ChartHeat}
		} else if d.BusinessModel == ModelNative {
			d.ChartTypes = []ChartType{ChartNativeHot, ChartHeat}
		} else {
			d.ChartTypes = []ChartType{ChartHeat}
		}
	} else {
		d.ChartTypes = dedupeChartTypes(d.ChartTypes)
	}
	if d.SubThemes == nil {
		d.SubThemes = []string{}
	}
	if d.ID == "" {
		d.ID = makeStableID("drama", d.Market, d.Platform, d.Title)
	}
}

// NormalizeMusicItem fills derived display fields and defaults for a MusicItem.
func NormalizeMusicItem(m *MusicItem) {
	m.ID = strings.TrimSpace(m.ID)
	m.Title = strings.TrimSpace(m.Title)
	m.Artist = strings.TrimSpace(m.Artist)
	if m.Artist == "" {
		m.Artist = "群星 / 热门短剧原声"
	}
	m.Market = NormalizeMarket(m.Market)
	if m.Market == MarketAll {
		if isOverseasMusicPlatform(m.SourcePlatform) {
			m.Market = MarketOverseas
		} else {
			m.Market = MarketDomestic
		}
	}
	if m.Language == "" {
		if m.Market == MarketOverseas {
			m.Language = "英语"
		} else {
			m.Language = "中文"
		}
	}
	if m.SourcePlatform == "" {
		if m.Market == MarketOverseas {
			m.SourcePlatform = "TikTok Creative Center"
		} else {
			m.SourcePlatform = "抖音热歌榜"
		}
	}
	normMood := NormalizeMoodCategory(string(m.MoodCategory))
	if normMood == "" {
		normMood = MoodReverseEpic
	}
	m.MoodCategory = normMood
	m.MoodLabel = MoodLabel(normMood)
	if m.BPM <= 0 {
		m.BPM = defaultBPMForMood(normMood)
	}
	if m.DurationSec <= 0 {
		m.DurationSec = 135
	}
	if m.HeatScore < 0 {
		m.HeatScore = 0
	}
	m.HeatScore = round1(m.HeatScore)
	m.HeatDisplay = FormatHeatScore(m.HeatScore)
	m.GrowthPct = round1(m.GrowthPct)
	m.RankDeltaLabel = FormatRankDelta(m.RankDelta, m.IsNew)
	if m.PlotScenes == nil {
		m.PlotScenes = []string{}
	}
	if m.LinkedDramas == nil {
		m.LinkedDramas = []string{}
	}
	if m.DropHookHint == "" {
		m.DropHookHint = defaultHookHintForMood(normMood)
	}
	if m.ID == "" {
		m.ID = makeStableID("music", m.Market, m.SourcePlatform, m.Title+"-"+m.Artist)
	}
}

func isOverseasPlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	for _, kw := range []string{"reelshort", "dramabox", "shortmax", "netshort", "flextv", "goodshort", "kalostv", "flickreels", "moboreels", "tiktok", "youtube"} {
		if strings.Contains(p, kw) {
			return true
		}
	}
	return false
}

func isOverseasMusicPlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	for _, kw := range []string{"tiktok", "spotify", "apple music"} {
		if strings.Contains(p, kw) {
			return true
		}
	}
	return false
}

func defaultBPMForMood(mood MoodCategory) int {
	switch mood {
	case MoodReverseEpic:
		return 128
	case MoodSuspenseTwist:
		return 104
	case MoodEmotionalTear:
		return 76
	case MoodSweetComedy:
		return 118
	default:
		return 120
	}
}

func defaultHookHintForMood(mood MoodCategory) string {
	switch mood {
	case MoodReverseEpic:
		return "0:15 强鼓点落拍，适配亮明身份与当众反杀镜头切入"
	case MoodSuspenseTwist:
		return "0:08 低频脉冲渐强，适配悬念揭晓与黑化眼神特写"
	case MoodEmotionalTear:
		return "0:22 钢琴转弦乐副歌，适配情绪爆发与回忆闪回泪点"
	case MoodSweetComedy:
		return "0:06 轻快节拍切入，适配甜蜜互动与反差搞笑转场"
	default:
		return "0:12 节奏卡点切入主镜头"
	}
}

func dedupeChartTypes(in []ChartType) []ChartType {
	order := []ChartType{ChartHeat, ChartRising, ChartNewRelease, ChartNativeHot, ChartFreeDrama, ChartOverseas}
	seen := make(map[ChartType]bool, len(in))
	for _, ct := range in {
		norm := NormalizeChartType(string(ct))
		if norm != ChartAll {
			seen[norm] = true
		}
	}
	out := make([]ChartType, 0, len(seen))
	for _, ct := range order {
		if seen[ct] {
			out = append(out, ct)
		}
	}
	if len(out) == 0 {
		return []ChartType{ChartHeat}
	}
	return out
}

func makeStableID(prefix string, parts ...string) string {
	var h uint64 = 14695981039346656037
	for _, p := range parts {
		s := strings.ToLower(strings.TrimSpace(p))
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= '|'
		h *= 1099511628211
	}
	return fmt.Sprintf("%s_%012x", prefix, h&0xffffffffffff)
}
