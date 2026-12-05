/* ============================================================================
   剧查查 · 国内外短剧情报与爆款短剧音乐中心 — 类型定义、常量与纯函数工具
   严格对接 /api/v1/drama-intel/* 全部 9 个后端真实接口
   ============================================================================ */

export const INTEL_API_PREFIX = "/api/v1/drama-intel";
export const DRAMA_INTEL_TAB_STORAGE_KEY = "huahua_drama_intel_tab";
export const DRAMA_INTEL_TAB_EVENT = "huahua:drama-intel:tab";

/* ------------------------------------------------------------------ Types */

export type IntelTabId = "dashboard" | "charts" | "music" | "ops" | "legacy-bi";

export type IntelPeriod = "daily" | "weekly" | "monthly";
export type IntelMarket = "all" | "domestic" | "overseas";
export type IntelChartType =
  | "all"
  | "heat"
  | "rising"
  | "new_release"
  | "native_hot"
  | "free_drama"
  | "overseas";
export type IntelMoodCategory =
  | ""
  | "reverse_epic"
  | "suspense_twist"
  | "emotional_tear"
  | "sweet_comedy";

export interface ChartMeta {
  code: IntelChartType;
  name: string;
  shortLabel: string;
  description: string;
  defaultMarket: string;
}

export interface MoodMeta {
  code: Exclude<IntelMoodCategory, "">;
  name: string;
  shortLabel: string;
  description: string;
}

export interface DramaIntelItem {
  id: string;
  title: string;
  originalTitle?: string;
  market: string;
  region: string;
  language: string;
  chartTypes: IntelChartType[];
  rank: number;
  rankDelta: number;
  rankDeltaLabel: string;
  isNew: boolean;
  platform: string;
  businessModel: string;
  productionType: string;
  episodes: number;
  avgEpisodeSec: number;
  avgEpisodeLabel: string;
  totalDurationMin: number;
  paywallEpisode: number;
  theme: string;
  subThemes: string[];
  producer: string;
  publisher: string;
  heatScore: number;
  heatDisplay: string;
  growthPct: number;
  viewsDelta: number;
  runningDays: number;
  releaseDate: string;
  snapshotDate: string;
  sourceName: string;
  sourceUrl: string;
}

export interface MusicIntelItem {
  id: string;
  rank: number;
  rankDelta: number;
  rankDeltaLabel: string;
  isNew: boolean;
  title: string;
  artist: string;
  market: string;
  language: string;
  sourcePlatform: string;
  moodCategory: Exclude<IntelMoodCategory, ""> | string;
  moodLabel: string;
  plotScenes: string[];
  dropHookHint: string;
  bpm: number;
  durationSec: number;
  commercialSafe: boolean;
  heatScore: number;
  heatDisplay: string;
  growthPct: number;
  linkedDramas: string[];
  previewUrl: string;
  snapshotDate: string;
  sourceName: string;
}

export interface MarketOverview {
  market: string;
  marketLabel: string;
  dramaCount: number;
  totalHeat: number;
  totalHeatDisplay: string;
  avgHeat: number;
  avgEpisodes: number;
  avgEpisodeSec: number;
  avgEpisodeLabel: string;
  avgTotalMinutes: number;
  topPlatform: string;
  topTheme: string;
  newReleaseCount: number;
  avgGrowthPct: number;
  totalViewsDelta: number;
  localDramaCount?: number;
  dubbedDramaCount?: number;
}

export interface EpisodeBucketStat {
  label: string;
  min: number;
  max: number;
  count: number;
  sharePct: number;
  avgHeat: number;
  topTheme: string;
}

export interface DurationBucketStat {
  label: string;
  minSec: number;
  maxSec: number;
  count: number;
  sharePct: number;
  avgHeat: number;
  topPlatform: string;
}

export interface IntelPlatformStat {
  platform: string;
  market: string;
  businessModel: string;
  dramaCount: number;
  sharePct: number;
  avgEpisodes: number;
  avgEpisodeSec: number;
  avgEpisodeLabel: string;
  avgHeat: number;
  totalHeat: number;
  topTheme: string;
}

export interface ThemeTrend {
  theme: string;
  dramaCount: number;
  sharePct: number;
  totalHeat: number;
  avgHeat: number;
  avgGrowthPct: number;
  signal: string; // 高增蓝海 / 头部稳健 / 竞争红海
  topPlatform: string;
}

export interface CompanyStat {
  name: string;
  role: string; // 承制方 / 出品方 / 出品兼承制
  market: string;
  workCount: number;
  totalHeat: number;
  totalHeatDisplay: string;
  avgHeat: number;
  hitRatePct: number;
  avgEpisodes?: number;
  avgEpisodeSec?: number;
  topThemes: string[];
  representativeWorks: string[];
  platforms: string[];
}

export interface MusicMoodStat {
  moodCategory: Exclude<IntelMoodCategory, ""> | string;
  moodLabel: string;
  domesticCount: number;
  overseasCount: number;
  totalCount: number;
  sharePct: number;
  avgHeat: number;
  avgGrowthPct: number;
  commercialSafeCount: number;
  topTracks: string[];
}

export interface ChartSummaryItem {
  chart: IntelChartType;
  name: string;
  count: number;
  topTitle: string;
  topHeat: string;
  avgGrowthPct: number;
}

export interface DailyTrendPoint {
  date: string;
  domesticHeat: number;
  overseasHeat: number;
  dramaCount: number;
  musicCount: number;
}

export interface DirectionInsight {
  dimension: string;
  headline: string;
  detail: string;
  actionTip: string;
}

export interface SchedulerBrief {
  enabled: boolean;
  runTime: string;
  timezone: string;
  todayCompleted: boolean;
  lastSuccessDate: string;
  nextRunAt: string;
  consecutiveDays: number;
  running: boolean;
}

export interface DataDirectionReport {
  ok: boolean;
  brand: string;
  period: IntelPeriod;
  periodLabel: string;
  market: IntelMarket;
  marketLabel: string;
  startDate: string;
  endDate: string;
  snapshotDays: number;
  totalDramas: number;
  totalMusic: number;
  domesticOverview: MarketOverview;
  overseasOverview: MarketOverview;
  episodeBuckets: EpisodeBucketStat[];
  durationBuckets: DurationBucketStat[];
  platformStats: IntelPlatformStat[];
  themeTrends: ThemeTrend[];
  companyRanking: CompanyStat[];
  musicMoodStats: MusicMoodStat[];
  chartSummary: ChartSummaryItem[];
  dailyTrend: DailyTrendPoint[];
  insights: DirectionInsight[];
  scheduler: SchedulerBrief;
  chartMeta: ChartMeta[];
  moodMeta: MoodMeta[];
  allThemes: string[];
}

export interface DramaFilterOptions {
  platforms: string[];
  themes: string[];
  languages: string[];
  regions: string[];
  producers: string[];
  businessModels: string[];
  productionTypes: string[];
}

export interface ChartsResponse {
  ok: boolean;
  brand: string;
  chart: IntelChartType;
  chartName: string;
  period: IntelPeriod;
  periodLabel: string;
  market: IntelMarket;
  startDate: string;
  endDate: string;
  snapshotDays: number;
  total: number;
  allTotal: number;
  items: DramaIntelItem[];
  chartTabs: ChartSummaryItem[];
  filterOptions: DramaFilterOptions;
}

export interface MusicFilterOptions {
  platforms: string[];
  languages: string[];
  moods: MoodMeta[];
}

export interface MusicResponse {
  ok: boolean;
  brand: string;
  period: IntelPeriod;
  periodLabel: string;
  market: IntelMarket;
  startDate: string;
  endDate: string;
  snapshotDays: number;
  total: number;
  allTotal: number;
  items: MusicIntelItem[];
  moodStats: MusicMoodStat[];
  filterOptions: MusicFilterOptions;
}

export interface CompaniesResponse {
  ok: boolean;
  brand: string;
  period: IntelPeriod;
  periodLabel: string;
  market: IntelMarket;
  startDate: string;
  endDate: string;
  snapshotDays: number;
  total: number;
  items: CompanyStat[];
}

export interface ExternalSource {
  id: string;
  name: string;
  url: string;
  kind: "drama" | "music" | "mixed";
  market: "domestic" | "overseas" | "all";
  format: "auto" | "json" | "rss" | "csv";
  enabled: boolean;
}

export interface SchedulerConfig {
  enabled: boolean;
  runHour: number;
  runMinute: number;
  timezone: string;
  autoCatchUp: boolean;
  enablePublicFeeds: boolean;
  customSources: ExternalSource[];
}

export interface SourceCollectStatus {
  sourceId: string;
  sourceName: string;
  url: string;
  kind: string;
  market: string;
  ok: boolean;
  itemsCount: number;
  durationMs: number;
  error?: string;
}

export interface SchedulerRunLog {
  runId: string;
  trigger: string;
  targetDate: string;
  startedAt: string;
  finishedAt: string;
  durationMs: number;
  success: boolean;
  partialFailure: boolean;
  dramasCollected: number;
  musicCollected: number;
  liveItemsMerged: number;
  summary: string;
  error?: string;
  sources: SourceCollectStatus[];
}

export interface SchedulerState {
  lastRunAt: string;
  lastSuccessDate: string;
  nextRunAt: string;
  totalRuns: number;
  consecutiveDays: number;
  todayCompleted: boolean;
  running: boolean;
  lastRunSummary: string;
  recentRuns: SchedulerRunLog[];
}

export interface SchedulerStatusResponse {
  ok: boolean;
  brand: string;
  config: SchedulerConfig;
  state: SchedulerState;
  snapshotCount: number;
  snapshotDates: string[];
}

export interface SchedulerRunResponse {
  ok: boolean;
  brand: string;
  run: SchedulerRunLog;
  state: SchedulerState;
}

export interface SchedulerConfigSaveResponse {
  ok: boolean;
  brand: string;
  config: SchedulerConfig;
  state: SchedulerState;
}

export interface IntelImportResult {
  ok: boolean;
  kind: "drama" | "music";
  snapshotDate: string;
  imported: number;
  updated: number;
  skipped: number;
  totalInSnapshot: number;
  errors?: string[];
}

/** 跨页签跳转短剧榜单的预置筛选参数 */
export interface ChartDrillPreset {
  chart?: IntelChartType;
  period?: IntelPeriod;
  market?: IntelMarket;
  platform?: string;
  theme?: string;
  producer?: string;
  search?: string;
  minEpisodes?: string;
  maxEpisodes?: string;
  minEpSec?: string;
  maxEpSec?: string;
}

/* ------------------------------------------------------------------ Constants */

export const PERIOD_OPTIONS: Array<{ value: IntelPeriod; label: string; fullLabel: string }> = [
  { value: "daily", label: "日榜", fullLabel: "日榜（每日）" },
  { value: "weekly", label: "周榜", fullLabel: "周榜（每周）" },
  { value: "monthly", label: "月榜", fullLabel: "月榜（每月）" },
];

export const MARKET_OPTIONS: Array<{ value: IntelMarket; label: string }> = [
  { value: "all", label: "全部" },
  { value: "domestic", label: "国内短剧" },
  { value: "overseas", label: "海外短剧" },
];

export const MUSIC_MARKET_OPTIONS: Array<{ value: IntelMarket; label: string }> = [
  { value: "all", label: "全部" },
  { value: "domestic", label: "国内爆款音乐" },
  { value: "overseas", label: "海外爆款音乐" },
];

/** 严格对齐 DataEye 剧查查 6 大短剧榜单分类 */
export const DRAMA_CHART_BOARDS: Array<{
  code: Exclude<IntelChartType, "all">;
  name: string;
  shortLabel: string;
  desc: string;
  defaultMarket: IntelMarket;
}> = [
  {
    code: "heat",
    name: "热力榜",
    shortLabel: "热力榜",
    desc: "国内短剧投流与综合热力值榜，追踪热力值、持续投放天数与排名升降趋势",
    defaultMarket: "domestic",
  },
  {
    code: "rising",
    name: "飙升榜",
    shortLabel: "飙升榜",
    desc: "日/周环比爆发增长黑马榜，快速识别起量拐点与高增爆款",
    defaultMarket: "all",
  },
  {
    code: "new_release",
    name: "新剧榜",
    shortLabel: "新剧榜",
    desc: "近期上新首发表现榜，跟踪首日/首周跑量与付费转化表现",
    defaultMarket: "all",
  },
  {
    code: "native_hot",
    name: "端原生热播榜",
    shortLabel: "端原生热播榜",
    desc: "抖音端原生、快手星芒等自然流量账号播放增量与互动热播榜",
    defaultMarket: "domestic",
  },
  {
    code: "free_drama",
    name: "免费短剧榜",
    shortLabel: "免费短剧榜",
    desc: "红果短剧、番茄短剧、七猫短剧、河马剧场等 IAA 免费短剧热度榜",
    defaultMarket: "domestic",
  },
  {
    code: "overseas",
    name: "海外短剧榜（出海榜）",
    shortLabel: "海外短剧榜",
    desc: "ReelShort、DramaBox、ShortMax、NetShort 等出海短剧榜，区分本土剧与译制剧",
    defaultMarket: "overseas",
  },
];

/** 爆款短剧音乐 4 大情绪卡点分类 */
export const MUSIC_MOOD_OPTIONS: Array<{
  code: IntelMoodCategory;
  label: string;
  shortLabel: string;
  desc: string;
  tone: "neutral" | "danger" | "info" | "accent" | "warning";
}> = [
  { code: "", label: "全部情绪", shortLabel: "全部", desc: "全品类短剧爆款配乐", tone: "neutral" },
  {
    code: "reverse_epic",
    label: "逆袭打脸·高燃卡点",
    shortLabel: "逆袭打脸·高燃卡点",
    desc: "亮明身份、绝地反击、当众打脸、豪门撑腰强节奏卡点",
    tone: "danger",
  },
  {
    code: "suspense_twist",
    label: "悬疑反转·暗黑压迫",
    shortLabel: "悬疑反转·暗黑压迫",
    desc: "阴谋揭露、身份危机、黑化复仇、低频压迫铺垫",
    tone: "accent",
  },
  {
    code: "emotional_tear",
    label: "虐心泪点·抒情氛围",
    shortLabel: "虐心泪点·抒情氛围",
    desc: "误会决裂、追妻火葬场、生死离别、年代温情催泪",
    tone: "info",
  },
  {
    code: "sweet_comedy",
    label: "甜宠搞笑·反差洗脑",
    shortLabel: "甜宠搞笑·反差洗脑",
    desc: "契约闪婚撒糖、萌宝助攻、沙雕反差、轻喜剧转场",
    tone: "warning",
  },
];

export const DEFAULT_DRAMA_THEMES = [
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
];

export const DEFAULT_DRAMA_PLATFORMS = [
  "红果短剧",
  "抖音小程序",
  "抖音端原生",
  "番茄短剧",
  "七猫短剧",
  "河马剧场",
  "快手星芒",
  "点众",
  "九州",
  "麦芽",
  "ReelShort",
  "DramaBox",
  "ShortMax",
  "FlexTV",
  "GoodShort",
  "NetShort",
  "MoboReels",
  "Kalos TV",
  "Vigloo",
];

export const DEFAULT_LANGUAGES = ["中文", "英语", "日语", "韩语", "泰语", "西班牙语", "印尼语", "葡萄牙语"];

export const DEFAULT_MUSIC_PLATFORMS = [
  "抖音热歌",
  "汽水音乐",
  "剪映热门",
  "TikTok Trending",
  "Spotify Viral",
  "Apple Music",
];

export const EPISODE_PRESET_BUCKETS = [
  { key: "all", label: "全部", min: "", max: "" },
  { key: "lt40", label: "<40集", min: "", max: "39" },
  { key: "40_59", label: "40-59集", min: "40", max: "59" },
  { key: "60_79", label: "60-79集", min: "60", max: "79" },
  { key: "80_99", label: "80-99集", min: "80", max: "99" },
  { key: "100p", label: "100集+", min: "100", max: "" },
];

export const DURATION_PRESET_BUCKETS = [
  { key: "all", label: "全部", min: "", max: "" },
  { key: "lt60", label: "<60秒", min: "", max: "59" },
  { key: "60_90", label: "60-90秒", min: "60", max: "90" },
  { key: "91_120", label: "91-120秒", min: "91", max: "120" },
  { key: "121_180", label: "121-180秒", min: "121", max: "180" },
  { key: "gt180", label: ">180秒", min: "181", max: "" },
];

export const TIMEZONE_OPTIONS = [
  { value: "Asia/Shanghai", label: "Asia/Shanghai（北京时间 UTC+8）" },
  { value: "Asia/Tokyo", label: "Asia/Tokyo（东京 UTC+9）" },
  { value: "Asia/Seoul", label: "Asia/Seoul（首尔 UTC+9）" },
  { value: "UTC", label: "UTC（协调世界时）" },
  { value: "America/Los_Angeles", label: "America/Los_Angeles（美西）" },
  { value: "America/New_York", label: "America/New_York（美东）" },
];

export const SAMPLE_IMPORT_DRAMA_JSON = JSON.stringify(
  [
    {
      title: "离婚后她惊艳全球",
      originalTitle: "",
      market: "domestic",
      region: "中国大陆",
      language: "中文",
      platform: "红果短剧",
      chartTypes: ["heat", "free_drama"],
      businessModel: "免费IAA",
      productionType: "国内原创",
      episodes: 82,
      avgEpisodeSec: 92,
      paywallEpisode: 0,
      theme: "女频情感",
      subThemes: ["都市职场", "复仇爽剧"],
      producer: "听花岛",
      publisher: "红果短剧",
      heatScore: 642.5,
      growthPct: 38.6,
      runningDays: 14,
    },
    {
      title: "月下狼王的契约新娘",
      originalTitle: "The Alpha's Contract Bride",
      market: "overseas",
      region: "北美",
      language: "英语",
      platform: "ReelShort",
      chartTypes: ["overseas"],
      businessModel: "付费IAP",
      productionType: "海外本土剧",
      episodes: 78,
      avgEpisodeSec: 86,
      paywallEpisode: 10,
      theme: "狼人吸血鬼",
      subThemes: ["闪婚豪门", "复仇爽剧"],
      producer: "Crazy Maple Studio",
      publisher: "ReelShort",
      heatScore: 518.0,
      growthPct: 24.1,
      runningDays: 21,
    },
  ],
  null,
  2
);

export const SAMPLE_IMPORT_DRAMA_CSV = [
  "title,originalTitle,market,region,language,platform,businessModel,productionType,episodes,avgEpisodeSec,theme,producer,publisher,heatScore,growthPct,runningDays",
  '"闪婚后亿万总裁宠上天","",domestic,中国大陆,中文,红果短剧,免费IAA,国内原创,80,90,霸总甜宠,麦芽传媒,红果短剧,528.0,26.5,12',
  '"黑帮教父的契约恋人","Mafia Boss Contract Lover",overseas,北美,英语,DramaBox,付费IAP,海外本土剧,72,85,闪婚豪门,点众海外,DramaBox,438.5,31.2,16',
].join("\n");

export const SAMPLE_IMPORT_MUSIC_JSON = JSON.stringify(
  [
    {
      title: "破晓反击战鼓",
      artist: "剧音工坊",
      market: "domestic",
      language: "中文",
      sourcePlatform: "剪映热门",
      moodCategory: "reverse_epic",
      plotScenes: ["身份揭晓", "当众打脸", "逆袭反杀"],
      dropHookHint: "0:16 强鼓点进副歌切特写",
      bpm: 132,
      durationSec: 118,
      commercialSafe: true,
      heatScore: 186.4,
      growthPct: 44.2,
      linkedDramas: ["离婚后她惊艳全球"],
      previewUrl: "https://www.douyin.com/",
    },
  ],
  null,
  2
);

export const SAMPLE_IMPORT_MUSIC_CSV = [
  "title,artist,market,language,sourcePlatform,moodCategory,plotScenes,dropHookHint,bpm,durationSec,commercialSafe,heatScore,growthPct,linkedDramas,previewUrl",
  '"破晓反击战鼓","剧音工坊",domestic,中文,剪映热门,reverse_epic,"身份揭晓/当众打脸","0:16 强鼓点切反杀特写",132,118,true,186.4,44.2,"离婚后她惊艳全球","https://www.douyin.com/"',
].join("\n");

/* ------------------------------------------------------------------ Helpers */

export function isValidIntelTab(v: string | null | undefined): v is IntelTabId {
  return v === "dashboard" || v === "charts" || v === "music" || v === "ops" || v === "legacy-bi";
}

export function sanitizeHttpUrl(raw: unknown): string {
  const s = String(raw ?? "").trim();
  if (!s) return "";
  if (!/^https?:\/\//i.test(s)) return "";
  if (/[\s"'<>`]/.test(s)) return "";
  return s;
}

export function formatHeatW(val: number | undefined, preformatted?: string): string {
  if (preformatted && preformatted.trim()) return preformatted.trim();
  const n = Number(val ?? 0);
  if (!Number.isFinite(n) || n <= 0) return "0.0W";
  if (n >= 10000) return `${(n / 10000).toFixed(2)}亿`;
  return `${n.toFixed(1)}W`;
}

export function formatEpDuration(sec: number | undefined, preformatted?: string): string {
  if (preformatted && preformatted.trim() && preformatted.trim() !== "未知") {
    return preformatted.trim();
  }
  const s = Math.round(Number(sec ?? 0));
  if (!Number.isFinite(s) || s <= 0) return "—";
  if (s < 60) return `${s}秒`;
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return rem > 0 ? `${m}分${String(rem).padStart(2, "0")}秒` : `${m}分钟`;
}

export function formatTotalMinReadable(totalMin: number | undefined, episodes?: number, avgEpSec?: number): string {
  let mins = Number(totalMin ?? 0);
  if ((!Number.isFinite(mins) || mins <= 0) && episodes && avgEpSec) {
    mins = (episodes * avgEpSec) / 60;
  }
  if (!Number.isFinite(mins) || mins <= 0) return "—";
  const r = Math.round(mins);
  if (r < 60) return `${r}分钟`;
  const h = Math.floor(r / 60);
  const rem = r % 60;
  return rem > 0 ? `${h}小时${rem}分` : `${h}小时`;
}

export function formatViewsDelta(val: number | undefined): string {
  const n = Number(val ?? 0);
  if (!Number.isFinite(n) || n <= 0) return "—";
  if (n >= 1e8) return `${(n / 1e8).toFixed(2)}亿`;
  if (n >= 1e4) return `${(n / 1e4).toFixed(1)}万`;
  return String(Math.round(n));
}

export function formatGrowthText(pct: number | undefined): { text: string; dir: "up" | "down" | "flat" } {
  const n = Number(pct ?? 0);
  if (!Number.isFinite(n)) return { text: "—", dir: "flat" };
  if (n > 0.05) return { text: `+${n.toFixed(1)}%`, dir: "up" };
  if (n < -0.05) return { text: `${n.toFixed(1)}%`, dir: "down" };
  return { text: "0.0%", dir: "flat" };
}

export function formatDateTimeLocal(raw: string | undefined): string {
  const s = String(raw || "").trim();
  if (!s) return "—";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return s;
  const pad = (x: number) => String(x).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatDurationMs(ms: number | undefined): string {
  const n = Number(ms ?? 0);
  if (!Number.isFinite(n) || n <= 0) return "—";
  if (n < 1000) return `${Math.round(n)}ms`;
  return `${(n / 1000).toFixed(2)}s`;
}

export function formatTriggerLabel(trigger: string | undefined): string {
  switch (String(trigger || "").toLowerCase()) {
    case "daily_schedule":
      return "每日定时";
    case "startup_catchup":
      return "开机缺跑补跑";
    case "manual":
      return "手动立即执行";
    case "import":
      return "外部导入";
    default:
      return trigger || "定时采集";
  }
}

export function getMoodMeta(code: string | undefined, fallbackLabel?: string) {
  const found = MUSIC_MOOD_OPTIONS.find((m) => m.code && m.code === code);
  if (found) return found;
  const text = `${fallbackLabel || ""} ${code || ""}`.toLowerCase();
  if (text.includes("逆袭") || text.includes("高燃") || text.includes("reverse")) return MUSIC_MOOD_OPTIONS[1];
  if (text.includes("悬疑") || text.includes("反转") || text.includes("suspense")) return MUSIC_MOOD_OPTIONS[2];
  if (text.includes("虐") || text.includes("泪") || text.includes("emotion")) return MUSIC_MOOD_OPTIONS[3];
  if (text.includes("甜") || text.includes("搞笑") || text.includes("sweet")) return MUSIC_MOOD_OPTIONS[4];
  return {
    code: "" as IntelMoodCategory,
    label: fallbackLabel || code || "综合氛围",
    shortLabel: fallbackLabel || "综合",
    desc: "",
    tone: "neutral" as const,
  };
}

export function getThemeSignalTone(signal: string): "info" | "success" | "danger" | "neutral" {
  if (signal.includes("蓝海") || signal.includes("高增")) return "info";
  if (signal.includes("红海")) return "danger";
  if (signal.includes("稳健")) return "success";
  return "neutral";
}

export function getBusinessModelTone(mode: string): "warning" | "success" | "info" | "neutral" {
  const low = String(mode || "").toLowerCase();
  if (low.includes("iap") || mode.includes("付费")) return "warning";
  if (low.includes("iaa") || mode.includes("免费")) return "success";
  if (low.includes("native") || mode.includes("端原生")) return "info";
  return "neutral";
}

export function mergeUnique(primary: string[] | undefined, fallback: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const s of [...(primary || []), ...fallback]) {
    const v = String(s || "").trim();
    if (v && !seen.has(v)) {
      seen.add(v);
      out.push(v);
    }
  }
  return out;
}

export function intelChartName(code: IntelChartType): string {
  if (code === "all") return "全榜单汇总";
  const found = DRAMA_CHART_BOARDS.find((b) => b.code === code);
  return found ? found.name : code;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false;
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fallback below */
  }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "readonly");
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}
