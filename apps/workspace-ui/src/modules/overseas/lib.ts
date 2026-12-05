/* 海外剧榜单 BI —— 类型、常量与纯函数工具（迁移自旧版 m10_overseas.js） */

export const API_PREFIX = "/api/v1/overseas-ranking";

/* ------------------------------------------------------------------ Types */
export interface Filters {
  platform: string;
  theme: string;
  region: string;
  language: string;
  minEpisodes: string;
  maxEpisodes: string;
  minEpSec: string;
  maxEpSec: string;
  search: string;
}

export const EMPTY_FILTERS: Filters = {
  platform: "",
  theme: "",
  region: "",
  language: "",
  minEpisodes: "",
  maxEpisodes: "",
  minEpSec: "",
  maxEpSec: "",
  search: "",
};

export type SortField = "rank" | "heatScore" | "episodes" | "avgEpisodeSec" | "totalDurationMin" | "rankDate";
export type SortDir = "asc" | "desc";
export interface SortState {
  by: SortField;
  dir: SortDir;
}

export type BucketTab = "episodes" | "duration" | "totalDuration";
export type ChipKey = "platform" | "theme" | "region" | "language" | "episodes" | "duration" | "search";

export interface Summary {
  totalShows?: number;
  platformCount?: number;
  themeCount?: number;
  avgHeatScore?: number;
  avgEpisodes?: number;
  medianEpisodes?: number;
  avgPaywallEpisode?: number;
  avgEpisodeSec?: number;
  medianEpisodeSec?: number;
  avgTotalDurationMin?: number;
  topPlatform?: string;
  topPlatformShare?: number;
  topTheme?: string;
  topThemeShare?: number;
}

export interface PlatformStat {
  platform: string;
  count: number;
  sharePct?: number;
  avgHeat?: number;
  avgRank?: number;
  avgEpisodes?: number;
  avgEpisodeSec?: number;
  avgTotalMin?: number;
  topTheme?: string;
}

export interface ThemeStat {
  theme: string;
  count: number;
  sharePct?: number;
  avgHeat?: number;
  avgEpisodes?: number;
  avgEpisodeSec?: number;
  avgTotalMin?: number;
  topPlatform?: string;
}

export interface Bucket {
  label: string;
  min?: number;
  max?: number;
  count: number;
  sharePct?: number;
  avgHeat?: number;
  avgPaywall?: number;
}

export interface MatrixCell {
  platform: string;
  theme: string;
  count: number;
  avgHeat?: number;
  avgEpisodes?: number;
  avgEpisodeSec?: number;
}

export interface Matrix {
  platforms?: string[];
  themes?: string[];
  cells?: MatrixCell[];
}

export interface Insight {
  category?: string;
  title?: string;
  detail?: string;
  metricBadge?: string;
}

export interface Analytics {
  summary?: Summary;
  filterOptions?: { platforms?: string[]; themes?: string[]; regions?: string[]; languages?: string[] };
  byPlatform?: PlatformStat[];
  byTheme?: ThemeStat[];
  episodeBuckets?: Bucket[];
  durationBuckets?: Bucket[];
  totalDurationBuckets?: Bucket[];
  platformThemeMatrix?: Matrix;
  insights?: Insight[];
}

export interface DramaItem {
  id: string;
  title: string;
  originalTitle?: string;
  platform: string;
  region?: string;
  language?: string;
  rank: number;
  heatScore?: number;
  viewsEst?: string | number;
  episodes?: number;
  paywallEpisode?: number;
  avgEpisodeSec?: number;
  totalDurationMin?: number;
  theme: string;
  subThemes?: string[] | string;
  releaseDate?: string;
  rankDate?: string;
  notes?: string;
  [k: string]: any;
}

export interface ImportResult {
  imported?: number;
  updated?: number;
  skipped?: number;
  errors?: string[];
}

/* ------------------------------------------------------------------ Constants */
export const DEFAULT_PLATFORM_SUGGESTIONS = [
  "ReelShort", "DramaBox", "ShortMax", "FlexTV", "GoodShort",
  "MoboReels", "Kalos TV", "Vigloo", "FlareFlow", "DreameShort", "NetShort",
];

export const DEFAULT_THEME_SUGGESTIONS = [
  "狼人 Werewolf",
  "霸总 Billionaire CEO",
  "闪婚契约 Contract Marriage",
  "复仇逆袭 Revenge",
  "黑帮虐恋 Mafia Romance",
  "校园青春 Campus",
  "吸血鬼奇幻 Vampire",
  "悬疑惊悚 Thriller",
  "穿越重生 Rebirth",
  "家庭伦理 Family Drama",
  "甜宠萌宝 Secret Baby",
  "豪门替身 Hidden Identity",
];

export const DEFAULT_REGION_SUGGESTIONS = ["北美", "欧美", "东南亚", "日韩", "拉美", "中东", "全球"];
export const DEFAULT_LANGUAGE_SUGGESTIONS = ["英语", "日语", "韩语", "泰语", "西班牙语", "印尼语", "葡萄牙语"];

export interface RangePreset {
  key: string;
  label: string;
  min: string;
  max: string;
}

export const EPISODE_PRESETS: RangePreset[] = [
  { key: "all", label: "全部", min: "", max: "" },
  { key: "lt50", label: "<50集", min: "", max: "49" },
  { key: "50_70", label: "50-70集", min: "50", max: "70" },
  { key: "71_90", label: "71-90集", min: "71", max: "90" },
  { key: "91p", label: "91+集", min: "91", max: "" },
];

export const DURATION_PRESETS: RangePreset[] = [
  { key: "all", label: "全部", min: "", max: "" },
  { key: "le60", label: "≤60s", min: "", max: "60" },
  { key: "61_90", label: "61-90s", min: "61", max: "90" },
  { key: "91_120", label: "91-120s", min: "91", max: "120" },
  { key: "gt120", label: ">120s", min: "121", max: "" },
];

export const SORT_LABELS: Record<SortField, string> = {
  rank: "排名",
  heatScore: "热度",
  episodes: "集数",
  avgEpisodeSec: "单集时长",
  totalDurationMin: "整剧总时长",
  rankDate: "榜单日期",
};

export const CSV_TEMPLATE_SAMPLE = [
  "title,originalTitle,platform,region,language,rank,heatScore,viewsEst,episodes,paywallEpisode,avgEpisodeSec,theme,subThemes,releaseDate,rankDate,notes",
  "\"月下狼王的契约新娘\",\"The Alpha's Contract Bride\",ReelShort,北美,英语,2,96.4,58.2M,82,11,88,\"狼人 Werewolf\",\"先婚后爱;强强联合\",2026-09-18,2026-12-01,\"开篇30秒高冲突变身钩子，第11集大反转卡点转化极高\"",
  "\"离婚后亿万继承人跪求复合\",\"Divorced Heiress Strikes Back\",DramaBox,欧美,英语,3,94.1,41.6M,75,10,92,\"复仇逆袭 Revenge\",\"马甲打脸;大女主\",2026-10-05,2026-12-01,\"爽点密集，每3集一个小打脸，北美女性向留存稳健\"",
  "\"黑帮教父的秘密甜心\",\"Mafia Boss's Secret Sweetheart\",ShortMax,北美,英语,5,91.8,29.4M,68,9,85,\"黑帮虐恋 Mafia Romance\",\"禁忌拉扯;替身文学\",2026-10-22,2026-12-01,\"节奏偏快单集85s，欧美TikTok投流CTR表现优异\"",
].join("\n");

export const JSON_TEMPLATE_SAMPLE = JSON.stringify(
  [
    {
      title: "亿万总裁的闪婚萌妻",
      originalTitle: "Flash Marriage to the Billionaire CEO",
      platform: "ReelShort",
      region: "北美",
      language: "英语",
      rank: 4,
      heatScore: 93.6,
      viewsEst: "36.8M",
      episodes: 78,
      paywallEpisode: 10,
      avgEpisodeSec: 90,
      theme: "霸总 Billionaire CEO",
      subThemes: ["先婚后爱", "身份反差"],
      releaseDate: "2026-10-12",
      rankDate: "2026-12-01",
      notes: "经典北美霸总公式，前10集免费钩子节奏紧凑",
    },
    {
      title: "东京复仇千金的华丽逆袭",
      originalTitle: "Tokyo Heiress Revenge",
      platform: "Vigloo",
      region: "日韩",
      language: "日语",
      rank: 6,
      heatScore: 89.5,
      viewsEst: "14.2M",
      episodes: 60,
      paywallEpisode: 8,
      avgEpisodeSec: 95,
      theme: "复仇逆袭 Revenge",
      subThemes: ["财阀恩怨", "悬疑反转"],
      releaseDate: "2026-11-02",
      rankDate: "2026-12-01",
      notes: "日韩本土化制作精良，60集短平快结构完播率高",
    },
  ],
  null,
  2
);

/* ------------------------------------------------------------------ Colors（全部来自 CSS 变量） */
const CHART_VARS = 8;
export function chartVar(i: number): string {
  return `var(--chart-${(((i % CHART_VARS) + CHART_VARS) % CHART_VARS) + 1})`;
}

/** 常见平台固定映射到 --chart-* 系列，未知平台按名称哈希 */
const PLATFORM_INDEX: Record<string, number> = {
  ReelShort: 0,
  DramaBox: 1,
  ShortMax: 2,
  FlexTV: 3,
  GoodShort: 4,
  MoboReels: 5,
  "Kalos TV": 6,
  KalosTV: 6,
  Vigloo: 7,
  FlareFlow: 1,
  DreameShort: 4,
  NetShort: 2,
  StardustTV: 6,
  "My Drama": 3,
  "Sereal+": 7,
};

function hashIndex(name: string): number {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = ((h << 5) - h + name.charCodeAt(i)) | 0;
  return Math.abs(h);
}

export function platformColor(platform: string | undefined): string {
  const key = String(platform || "").trim();
  if (key in PLATFORM_INDEX) return chartVar(PLATFORM_INDEX[key]);
  return chartVar(hashIndex(key));
}

export function themeColor(idx: number): string {
  return chartVar(idx);
}

/* ------------------------------------------------------------------ Formatting */
export function numVal(v: unknown, fallback = 0): number {
  const n = Number(v);
  return Number.isFinite(n) ? n : fallback;
}

export function fmtNum(v: unknown, digits = 1): string {
  const n = numVal(v, 0);
  if (digits === 0) return String(Math.round(n));
  return n.toFixed(digits);
}

export function fmtSecReadable(sec: unknown): string {
  const s = Math.max(0, Math.round(numVal(sec, 0)));
  if (s < 60) return s + "秒";
  const m = Math.floor(s / 60);
  const r = s % 60;
  return r > 0 ? `${m}分${r}秒` : `${m}分钟`;
}

export function fmtHoursMin(totalMin: unknown): string {
  const m = Math.max(0, numVal(totalMin, 0));
  const h = Math.floor(m / 60);
  const rem = Math.round(m - h * 60);
  if (h <= 0) return rem + " 分钟";
  return rem > 0 ? `${h} 小时 ${rem} 分钟` : `${h} 小时`;
}

export function fmtViewsEst(val: unknown): string {
  if (val == null || val === "" || val === 0 || val === "0") return "";
  if (typeof val === "number" || /^\d+$/.test(String(val).trim())) {
    const n = Number(val);
    if (!Number.isFinite(n) || n <= 0) return "";
    if (n >= 1e9) return (n / 1e9).toFixed(2) + "B";
    if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
    if (n >= 1e3) return (n / 1e3).toFixed(1) + "K";
    return String(Math.round(n));
  }
  return String(val);
}

export function todayIso(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function truncateLabel(str: unknown, maxLen: number): string {
  const s = String(str || "");
  if (s.length <= maxLen) return s;
  return s.slice(0, Math.max(1, maxLen - 1)) + "…";
}

export function normalizeSubThemes(val: unknown): string[] {
  if (Array.isArray(val)) return val.map((x) => String(x || "").trim()).filter(Boolean);
  if (typeof val === "string") {
    return val
      .split(/[,，;；、|/]/)
      .map((x) => x.trim())
      .filter(Boolean);
  }
  return [];
}

export function formatRangeLabel(minVal: string, maxVal: string, unit: string): string {
  if (minVal !== "" && maxVal !== "") return `${minVal}-${maxVal}${unit}`;
  if (minVal !== "") return `≥${minVal}${unit}`;
  if (maxVal !== "") return `≤${maxVal}${unit}`;
  return "全部";
}

export function mergeSuggestions(dynamicArr: unknown[] | undefined, defaultsArr: string[]): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const v of [...(dynamicArr || []), ...defaultsArr]) {
    const s = String(v || "").trim();
    if (s && !seen.has(s)) {
      seen.add(s);
      out.push(s);
    }
  }
  return out;
}

/** 下拉选项：去重；当前值不在列表时补到最前（与旧版 fillSelectOptions 一致） */
export function uniqueOptions(list: unknown[] | undefined, current: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const item of list || []) {
    const v = String(item || "").trim();
    if (v && !seen.has(v)) {
      seen.add(v);
      out.push(v);
    }
  }
  if (current && !seen.has(current)) out.unshift(current);
  return out;
}

export interface DurationPreview {
  totalMin: number;
  totalText: string;
  hoursText: string;
  subText: string;
  paywallOverflow: boolean;
}

export function buildDurationPreview(episodes: unknown, avgSec: unknown, paywall: unknown): DurationPreview {
  const ep = Math.max(0, numVal(episodes, 0));
  const sec = Math.max(0, numVal(avgSec, 0));
  const pw = Math.max(0, numVal(paywall, 0));
  const totalMin = (ep * sec) / 60;
  const freeMin = (pw * sec) / 60;
  const freePct = ep > 0 && pw > 0 ? Math.min(100, (pw / ep) * 100) : 0;
  return {
    totalMin: Math.round(totalMin * 10) / 10,
    totalText: fmtNum(totalMin, 1),
    hoursText: fmtHoursMin(totalMin),
    subText:
      pw > 0 && ep > 0
        ? `免费试看约 ${fmtNum(freePct, 1)}%（前 ${pw} 集 · 约 ${fmtNum(freeMin, 1)} 分钟钩子）`
        : "修改集数或单集秒数时自动实时重算",
    paywallOverflow: pw > 0 && ep > 0 && pw > ep,
  };
}

/* ------------------------------------------------------------------ Filters */
export function buildFilterQuery(f: Filters, sort?: SortState, extra?: Record<string, string>): string {
  const p = new URLSearchParams();
  if (f.platform) p.set("platform", f.platform);
  if (f.theme) p.set("theme", f.theme);
  if (f.region) p.set("region", f.region);
  if (f.language) p.set("language", f.language);
  if (f.minEpisodes !== "") p.set("minEpisodes", f.minEpisodes);
  if (f.maxEpisodes !== "") p.set("maxEpisodes", f.maxEpisodes);
  if (f.minEpSec !== "") p.set("minEpSec", f.minEpSec);
  if (f.maxEpSec !== "") p.set("maxEpSec", f.maxEpSec);
  if (f.search.trim()) p.set("search", f.search.trim());
  if (sort) {
    p.set("sortBy", sort.by);
    p.set("sortDir", sort.dir);
  }
  if (extra) for (const [k, v] of Object.entries(extra)) p.set(k, v);
  const s = p.toString();
  return s ? "?" + s : "";
}

export function countActiveFilters(f: Filters): number {
  let c = 0;
  if (f.platform) c++;
  if (f.theme) c++;
  if (f.region) c++;
  if (f.language) c++;
  if (f.minEpisodes !== "" || f.maxEpisodes !== "") c++;
  if (f.minEpSec !== "" || f.maxEpSec !== "") c++;
  if (f.search.trim()) c++;
  return c;
}

export interface FilterChip {
  key: ChipKey;
  label: string;
}

export function buildFilterChips(f: Filters): FilterChip[] {
  const chips: FilterChip[] = [];
  if (f.platform) chips.push({ key: "platform", label: "平台：" + f.platform });
  if (f.theme) chips.push({ key: "theme", label: "主题：" + f.theme });
  if (f.region) chips.push({ key: "region", label: "地区：" + f.region });
  if (f.language) chips.push({ key: "language", label: "语种：" + f.language });
  if (f.minEpisodes !== "" || f.maxEpisodes !== "") chips.push({ key: "episodes", label: "集数：" + formatRangeLabel(f.minEpisodes, f.maxEpisodes, "集") });
  if (f.minEpSec !== "" || f.maxEpSec !== "") chips.push({ key: "duration", label: "单集时长：" + formatRangeLabel(f.minEpSec, f.maxEpSec, "秒") });
  if (f.search.trim()) chips.push({ key: "search", label: `关键词：“${f.search.trim()}”` });
  return chips;
}

export function removeChip(f: Filters, key: ChipKey): Filters {
  switch (key) {
    case "episodes":
      return { ...f, minEpisodes: "", maxEpisodes: "" };
    case "duration":
      return { ...f, minEpSec: "", maxEpSec: "" };
    default:
      return { ...f, [key]: "" };
  }
}

/* ------------------------------------------------------------------ Chart math */
export function computeNiceMax(val: number): number {
  if (val <= 4) return 4;
  if (val <= 8) return 8;
  if (val <= 12) return 12;
  const step = Math.pow(10, Math.floor(Math.log10(val)));
  const norm = val / step;
  let nice = 10;
  if (norm <= 1.2) nice = 1.2;
  else if (norm <= 1.6) nice = 1.6;
  else if (norm <= 2) nice = 2;
  else if (norm <= 2.5) nice = 2.5;
  else if (norm <= 3) nice = 3;
  else if (norm <= 4) nice = 4;
  else if (norm <= 5) nice = 5;
  else if (norm <= 6) nice = 6;
  else if (norm <= 8) nice = 8;
  return Math.ceil(nice * step);
}

/** 热度右轴范围（与旧版一致：留出上下余量，至少 10 分跨度） */
export function computeHeatRange(heats: number[], defMin: number, defMax: number): [number, number] {
  const minRaw = heats.length ? Math.min(...heats) : defMin;
  const maxRaw = heats.length ? Math.max(...heats) : defMax;
  let heatMin = Math.max(0, Math.floor((minRaw - 8) / 5) * 5);
  let heatMax = Math.min(100, Math.ceil((maxRaw + 4) / 5) * 5);
  if (heatMax - heatMin < 10) {
    heatMin = Math.max(0, heatMax - 15);
    if (heatMax - heatMin < 10) heatMax = Math.min(100, heatMin + 15);
  }
  return [heatMin, heatMax];
}

export function describeDonutArc(cx: number, cy: number, rOuter: number, rInner: number, startAngle: number, endAngle: number): string {
  const largeArc = endAngle - startAngle > Math.PI ? 1 : 0;
  const x1 = cx + rOuter * Math.cos(startAngle);
  const y1 = cy + rOuter * Math.sin(startAngle);
  const x2 = cx + rOuter * Math.cos(endAngle);
  const y2 = cy + rOuter * Math.sin(endAngle);
  const x3 = cx + rInner * Math.cos(endAngle);
  const y3 = cy + rInner * Math.sin(endAngle);
  const x4 = cx + rInner * Math.cos(startAngle);
  const y4 = cy + rInner * Math.sin(startAngle);
  return [
    "M", x1.toFixed(2), y1.toFixed(2),
    "A", rOuter, rOuter, 0, largeArc, 1, x2.toFixed(2), y2.toFixed(2),
    "L", x3.toFixed(2), y3.toFixed(2),
    "A", rInner, rInner, 0, largeArc, 0, x4.toFixed(2), y4.toFixed(2),
    "Z",
  ].join(" ");
}
