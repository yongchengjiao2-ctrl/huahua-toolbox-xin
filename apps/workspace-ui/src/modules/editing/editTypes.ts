/**
 * 剪辑与成片模块：共享类型与帧精确有理数时间工具。
 * 字段与后端 internal/timeline、internal/editing 的 JSON 保持一致。
 */

export interface RationalTime {
  value: number;
  rate: number;
}

export type TrackKind = "video" | "voice" | "caption" | "caption_en" | "bgm" | "sfx";

/* ------------------------------------------------------------------ 自由画幅与双行独立字幕样式 (M27) */

export type SubtitleMode = "zh_only" | "en_only" | "bilingual";

export interface SubtitleLineStyle {
  fontFamily: string;
  fontSize: number;
  lineHeight: number;
  posX: number;
  posY: number;
  bold: boolean;
  italic: boolean;
  textColor: string;
  strokeColor: string;
  strokeWidth: number;
  backgroundColor: string;
  backgroundAlpha: number;
  letterSpacing: number;
}

export interface SubtitleStyleConfig {
  aspectRatio: string;
  canvasWidth: number;
  canvasHeight: number;
  line1: SubtitleLineStyle;
  line2: SubtitleLineStyle;
}

export interface AspectRatioPreset {
  value: string;
  label: string;
  shortLabel: string;
  width: number;
  height: number;
  desc: string;
}

export const ASPECT_RATIO_PRESETS: AspectRatioPreset[] = [
  { value: "9:16", label: "9:16 (1080×1920)", shortLabel: "9:16 竖屏", width: 1080, height: 1920, desc: "竖屏短剧/短视频" },
  { value: "16:9", label: "16:9 (1920×1080)", shortLabel: "16:9 横屏", width: 1920, height: 1080, desc: "横屏漫剧/长视频" },
  { value: "4:5", label: "4:5 (1080×1350)", shortLabel: "4:5 信息流", width: 1080, height: 1350, desc: "海外信息流/社媒" },
  { value: "1:1", label: "1:1 (1080×1080)", shortLabel: "1:1 方形", width: 1080, height: 1080, desc: "方形社媒/封面" },
  { value: "3:4", label: "3:4 (1080×1440)", shortLabel: "3:4 竖版", width: 1080, height: 1440, desc: "竖版图文/图文剧" },
  { value: "4:3", label: "4:3 (1440×1080)", shortLabel: "4:3 经典", width: 1440, height: 1080, desc: "经典横屏画幅" },
  { value: "21:9", label: "21:9 (2560×1080)", shortLabel: "21:9 影院", width: 2560, height: 1080, desc: "超宽影院画幅" },
  { value: "custom", label: "自定义分辨率", shortLabel: "自定义", width: 1080, height: 1920, desc: "自由指定偶数宽高 (240~7680)" },
];

export const SUBTITLE_FONT_PRESETS = [
  "思源黑体",
  "微软雅黑",
  "阿里巴巴普惠体",
  "方正兰亭黑",
  "Arial",
  "Inter",
] as const;

export const DEFAULT_LINE1_STYLE: SubtitleLineStyle = {
  fontFamily: "思源黑体",
  fontSize: 13,
  lineHeight: 1.2,
  posX: 0,
  posY: -0.58,
  bold: true,
  italic: false,
  textColor: "#FFFFFF",
  strokeColor: "#000000",
  strokeWidth: 1.5,
  backgroundColor: "#000000",
  backgroundAlpha: 0,
  letterSpacing: 0,
};

export const DEFAULT_LINE2_STYLE: SubtitleLineStyle = {
  fontFamily: "Arial",
  fontSize: 9.5,
  lineHeight: 1.2,
  posX: 0,
  posY: -0.76,
  bold: false,
  italic: false,
  textColor: "#FFE45E",
  strokeColor: "#000000",
  strokeWidth: 1.2,
  backgroundColor: "#000000",
  backgroundAlpha: 0,
  letterSpacing: 0,
};

export function createDefaultSubtitleStyleConfig(aspectRatio = "9:16", customWidth?: number, customHeight?: number): SubtitleStyleConfig {
  const { width, height, ratio } = resolveCanvasDimensions(aspectRatio, customWidth, customHeight);
  return {
    aspectRatio: ratio,
    canvasWidth: width,
    canvasHeight: height,
    line1: { ...DEFAULT_LINE1_STYLE },
    line2: { ...DEFAULT_LINE2_STYLE },
  };
}

export function normalizeEvenDimension(raw: number, fallback = 1080): number {
  let v = Number.isFinite(raw) && raw > 0 ? Math.round(raw) : fallback;
  if (v < 240) v = 240;
  if (v > 7680) v = 7680;
  if (v % 2 !== 0) {
    v = v < 7680 ? v + 1 : v - 1;
  }
  return v;
}

export function resolveCanvasDimensions(
  aspectRatio: string,
  customWidth?: number,
  customHeight?: number
): { width: number; height: number; ratio: string } {
  const r = String(aspectRatio || "9:16").trim().toLowerCase();
  const hasCustom = Boolean(customWidth && customWidth > 0 && customHeight && customHeight > 0);
  if (r === "custom") {
    return {
      width: normalizeEvenDimension(hasCustom ? customWidth! : 1080, 1080),
      height: normalizeEvenDimension(hasCustom ? customHeight! : 1920, 1920),
      ratio: "custom",
    };
  }
  const preset = ASPECT_RATIO_PRESETS.find((p) => p.value === r);
  if (preset) {
    return {
      width: hasCustom ? normalizeEvenDimension(customWidth!, preset.width) : preset.width,
      height: hasCustom ? normalizeEvenDimension(customHeight!, preset.height) : preset.height,
      ratio: preset.value,
    };
  }
  if (hasCustom) {
    return {
      width: normalizeEvenDimension(customWidth!, 1080),
      height: normalizeEvenDimension(customHeight!, 1920),
      ratio: "custom",
    };
  }
  const parts = r.split(":").map(Number);
  if (parts.length === 2 && parts[0] > 0 && parts[1] > 0) {
    if (parts[0] >= parts[1]) {
      return {
        width: normalizeEvenDimension(Math.round((1080 * parts[0]) / parts[1]), 1920),
        height: 1080,
        ratio: `${parts[0]}:${parts[1]}`,
      };
    }
    return {
      width: 1080,
      height: normalizeEvenDimension(Math.round((1080 * parts[1]) / parts[0]), 1920),
      ratio: `${parts[0]}:${parts[1]}`,
    };
  }
  return { width: 1080, height: 1920, ratio: "9:16" };
}

export function normalizeSubtitleStyleConfig(
  incoming?: Partial<SubtitleStyleConfig> | null,
  fallbackRatio = "9:16",
  fallbackW?: number,
  fallbackH?: number
): SubtitleStyleConfig {
  const ratio = incoming?.aspectRatio || fallbackRatio || "9:16";
  const w = incoming?.canvasWidth || fallbackW;
  const h = incoming?.canvasHeight || fallbackH;
  const dims = resolveCanvasDimensions(ratio, w, h);
  return {
    aspectRatio: dims.ratio,
    canvasWidth: dims.width,
    canvasHeight: dims.height,
    line1: { ...DEFAULT_LINE1_STYLE, ...(incoming?.line1 || {}) },
    line2: { ...DEFAULT_LINE2_STYLE, ...(incoming?.line2 || {}) },
  };
}

/* ------------------------------------------------------------------ 字幕对齐结果 (M27) */

export interface AlignedBilingualCue {
  index: number;
  startMs: number;
  endMs: number;
  zhText: string;
  enText: string;
  line1Text?: string;
  line2Text?: string;
  iou: number;
  driftMs: number;
  confidence: number;
  zhCps: number;
  enCps: number;
  matchKind: string;
  needsReview: boolean;
  reviewReasons?: string[];
}

export interface BilingualAlignStats {
  totalZhInput: number;
  totalEnInput: number;
  alignedPairs: number;
  matchedBothCount: number;
  mergedManyToOneCount: number;
  splitOneToManyCount: number;
  missingTranslationCount: number;
  needsReviewCount: number;
  avgConfidence: number;
  avgIou: number;
  splitLongLineCount?: number;
  overlapFixedCount?: number;
  minDurationFixedCount?: number;
}

export interface BilingualAlignResult {
  ok: boolean;
  error?: string;
  resolvedMode: SubtitleMode | string;
  anchorMode: string;
  aspectRatio: string;
  resolvedWidth: number;
  resolvedHeight: number;
  styleConfig: SubtitleStyleConfig;
  detectedZhFormat?: string;
  detectedEnFormat?: string;
  splitFromSingleFile?: boolean;
  calibrationMode?: string;
  estimatedOffsetMs: number;
  items: AlignedBilingualCue[];
  stats: BilingualAlignStats;
  bilingualSrt: string;
  zhSrt: string;
  enSrt: string;
  assContent: string;
}

/* ------------------------------------------------------------------ 5 模式自由分集 (M16) */

export type FlexibleSplitMode =
  | "by_count"
  | "by_duration"
  | "by_markers"
  | "by_chapters"
  | "by_company_preset";

export interface FlexibleEpisodeRow {
  episodeNumber: number;
  title: string;
  chapterKey?: string;
  startUs: number;
  endUs: number;
  startTimecode: string;
  endTimecode: string;
  durationSec: number;
  clipCount: number;
  clipIds?: string[];
  clipNames?: string[];
  ranges?: Array<{ startUs: number; endUs: number }>;
  boundaryPreview: string;
  dialogueProtected: boolean;
  snapKind?: string;
  snapShiftMs?: number;
  tailMerged?: boolean;
  state: string;
  reason: string;
}

export interface FlexibleSplitPlan {
  mode: FlexibleSplitMode | string;
  dramaTitle: string;
  sourceName: string;
  sourcePath?: string;
  totalUs: number;
  totalDurationSec: number;
  totalClips: number;
  seamCount: number;
  cutSeamsUs: number[];
  dialogueProtectedCount: number;
  episodeCount: number;
  episodes: FlexibleEpisodeRow[];
}

export interface FlexibleSplitExecuteResult {
  mode: string;
  dramaTitle: string;
  generatedCount: number;
  outputRoot: string;
  draftNames: string[];
  draftDirs: string[];
  manifestJsonPath: string;
  manifestCsvPath: string;
  episodes: FlexibleEpisodeRow[];
  plan?: FlexibleSplitPlan;
}

/* ------------------------------------------------------------------ Codex 三模引擎 (M16) */

export type CodexDriverMode = "auto" | "cli" | "llm_api" | "builtin_nle";

export interface CodexConnectionStatus {
  ready: boolean;
  requestedMode: string;
  activeDriver: "cli" | "llm_api" | "builtin_nle" | string;
  cliDetected: boolean;
  cliPath?: string;
  cliVersion?: string;
  cliError?: string;
  apiConfigured: boolean;
  apiProvider?: string;
  apiEndpoint?: string;
  apiModel?: string;
  apiReachable?: boolean;
  apiError?: string;
  builtinReady: boolean;
  latencyMs: number;
  diagnosticMessage: string;
  recommendations?: string[];
}

export interface CodexPlannedAction {
  type: string;
  description: string;
  params?: Record<string, any>;
  executed: boolean;
  outcome?: string;
}

export interface CodexTimelineDiff {
  beforeClipCount: number;
  afterClipCount: number;
  beforeVideoClips: number;
  afterVideoClips: number;
  beforeDurationMs: number;
  afterDurationMs: number;
  durationDeltaMs: number;
  beforeRatio: string;
  afterRatio: string;
  beforeRevision: number;
  afterRevision: number;
  addedClipIds?: string[];
  removedClipIds?: string[];
  modifiedClipIds?: string[];
  summaryText: string;
}

/* ------------------------------------------------------------------ 时间线与工程类型 */

export interface TimelineClip {
  id: string;
  assetId?: string;
  name: string;
  track: TrackKind;
  linkGroupId?: string;
  unlinked?: boolean;
  timelineIn: RationalTime;
  sourceIn?: RationalTime;
  duration: RationalTime;
  text?: string;
  textEn?: string;
  shotSize?: string;
  gainDb?: number;
  speed?: number;
  transition?: string;
}

export interface ShotReviewMark {
  id: string;
  at: RationalTime;
  kind: string;
  decision?: string;
  evidence?: string;
  text: string;
}

export interface CanonicalTimeline {
  id: string;
  name: string;
  ratio: string;
  aspectRatio?: string;
  canvasWidth?: number;
  canvasHeight?: number;
  subtitleStyle?: SubtitleStyleConfig;
  language: "zh" | "en" | "both" | string;
  baseRate: number;
  fpsNum: number;
  fpsDen: number;
  quality2k: boolean;
  protectDialogue: boolean;
  dialogueThresholdMs?: number;
  stripPunctuation: boolean;
  separateBilingualTracks?: boolean;
  revision: number;
  clips: TimelineClip[];
  shotReviews?: ShotReviewMark[];
  canUndo: boolean;
  canRedo: boolean;
  undoDepth: number;
  redoDepth: number;
}

export interface ProbedMedia {
  id: string;
  name: string;
  path?: string;
  displayPath?: string;
  kind: "video" | "audio" | "image" | string;
  width?: number;
  height?: number;
  durationUs?: number;
  durationSec?: number;
  hasAudio?: boolean;
  sizeBytes?: number;
}

export interface CodexRunRecord {
  id: string;
  instruction: string;
  preset?: string;
  status: string; // settled | refunded | byok_free
  summary: string;
  activeDriver?: string;
  fallbackReason?: string;
  replyText?: string;
  plannedActions?: CodexPlannedAction[];
  appliedDiff?: CodexTimelineDiff;
  canUndo?: boolean;
  canRedo?: boolean;
  latencyMs?: number;
  chargedMicros: number;
  refundedMicros: number;
  createdAt?: string;
}

export interface EditProject {
  id: string;
  createdAt?: string;
  updatedAt?: string;
  lastActionLabel?: string;
  assets: Record<string, ProbedMedia>;
  timeline: CanonicalTimeline;
  codexLogs?: CodexRunRecord[];
}

export interface EditingRuntime {
  mode?: string;
  sandboxEnforced?: boolean;
  workspaceRoot?: string;
  ffmpegAvailable?: boolean;
  supportedRatios?: string[];
}

export interface ExportDraftInfo {
  draftDir: string;
  durationUs: number;
  videoSegments: number;
  audioSegments: number;
  textSegments: number;
}

/* ------------------------------------------------------------------ 常量 */
export const RATIOS = ["9:16", "16:9", "4:5", "1:1", "3:4", "4:3", "21:9", "custom"] as const;
export const RATIO_OPTIONS = ASPECT_RATIO_PRESETS.map((p) => ({ value: p.value, label: p.label }));

/* ------------------------------------------------------------------ 有理数时间工具 */
export function rationalToUs(rt: RationalTime | null | undefined): number {
  if (!rt || !rt.rate || rt.rate <= 0) return 0;
  return Math.round((Number(rt.value || 0) * 1000000) / Number(rt.rate));
}

export function rationalToFrames(rt: RationalTime | null | undefined, tl: CanonicalTimeline | null | undefined): number {
  if (!rt || !tl) return 0;
  const baseRate = Number(tl.baseRate || 30);
  const step = Number(tl.fpsDen || 1);
  const ticks = rt.rate === baseRate ? Number(rt.value || 0) : Math.round((Number(rt.value || 0) * baseRate) / Number(rt.rate || 1));
  return step > 1 ? Math.round(ticks / step) : ticks;
}

/** 时间线帧率（每秒帧数，可能为小数，如 23.976） */
export function fpsOf(tl: CanonicalTimeline | null | undefined): number {
  if (!tl) return 30;
  if (tl.fpsNum && tl.fpsDen) return tl.fpsNum / tl.fpsDen;
  return tl.baseRate || 30;
}

export function fmtUsToSec(us: number | null | undefined): string {
  return (Number(us || 0) / 1000000).toFixed(2) + "s";
}

export function fmtMsToSrtTime(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const h = Math.floor(safe / 3600000);
  const m = Math.floor((safe % 3600000) / 60000);
  const s = Math.floor((safe % 60000) / 1000);
  const rem = safe % 1000;
  return `${pad2(h)}:${pad2(m)}:${pad2(s)},${String(rem).padStart(3, "0")}`;
}

export function fpsLabelOf(tl: CanonicalTimeline | null | undefined): string {
  if (!tl) return "30 FPS";
  if (tl.fpsDen && tl.fpsDen !== 1) return `${(tl.fpsNum / tl.fpsDen).toFixed(3)} FPS`;
  return `${tl.fpsNum || tl.baseRate || 30} FPS`;
}

function pad2(n: number) {
  return String(n).padStart(2, "0");
}

/** 微秒 → 时间码 HH:MM:SS:FF */
export function fmtTimecode(us: number, fps: number): string {
  const totalSec = Math.max(0, us) / 1000000;
  const sec = Math.floor(totalSec);
  const ff = Math.floor((totalSec - sec) * fps + 1e-6);
  return `${pad2(Math.floor(sec / 3600))}:${pad2(Math.floor((sec % 3600) / 60))}:${pad2(sec % 60)}:${pad2(ff)}`;
}

/** 微秒 → HH:MM:SS.mmm */
export function fmtUsToTimecodeMs(us: number): string {
  const totalMs = Math.max(0, Math.round(us / 1000));
  const h = Math.floor(totalMs / 3600000);
  const m = Math.floor((totalMs % 3600000) / 60000);
  const s = Math.floor((totalMs % 60000) / 1000);
  const ms = totalMs % 1000;
  return `${pad2(h)}:${pad2(m)}:${pad2(s)}.${String(ms).padStart(3, "0")}`;
}

/** 刻度尺短标签：mm:ss 或 ss.s */
export function fmtRulerLabel(sec: number, step: number): string {
  const m = Math.floor(sec / 60);
  const s = sec - m * 60;
  if (step < 1) return `${m}:${s.toFixed(1).padStart(4, "0")}`;
  return `${m}:${pad2(Math.round(s))}`;
}

/** 按扩展名决定上传到沙箱的子目录 */
export function sandboxSubdirOf(fileName: string): "covers" | "scripts" | "media" {
  const ext = (fileName.split(".").pop() || "").toLowerCase();
  if (["png", "jpg", "jpeg", "webp", "bmp"].includes(ext)) return "covers";
  if (["txt", "md", "srt", "vtt", "ass", "ssa"].includes(ext)) return "scripts";
  return "media";
}

export const SANDBOX_ACCEPT = ".mp4,.mov,.m4v,.mkv,.webm,.wav,.mp3,.m4a,.aac,.png,.jpg,.jpeg,.webp,.txt,.md,.srt,.ass,.vtt";
