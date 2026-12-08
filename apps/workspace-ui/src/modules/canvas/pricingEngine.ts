import { create } from "zustand";
import type { Capability, NodeKind } from "./types";

export type BillingMode = "sandbox_free_prod_paid" | "enforced" | "preview_free" | "flat_per_node";
export type NodeDisplayPolicy = "show_all_with_badge" | "connected_only";

export interface FlatNodeRates {
  textPoints: number;
  imagePoints: number;
  videoPoints: number;
  audioPoints: number;
}

export interface ModelPricingRule {
  modelId: string;
  label: string;
  capability: Capability;
  providerId?: string;
  enabled: boolean;
  basePoints: number;
  unitLabel?: string;
  baseDurationSec?: number;
  perExtraSecPts?: number;
  resMultipliers?: Record<string, number>;
  modeSurcharges?: Record<string, number>;
  qualityMults?: Record<string, number>;
  audioSyncPoints?: number;
  multiRefPoints?: number;
  freeCharsLimit?: number;
  extraCharsStep?: number;
  extraCharsPoints?: number;
  maxPointsCap?: number;
  description?: string;
}

export interface PricingConfig {
  billingMode: BillingMode;
  nodeDisplayPolicy: NodeDisplayPolicy;
  enabledNodeKinds: Record<string, boolean>;
  flatRates: FlatNodeRates;
  categoryFallbacks: ModelPricingRule[];
  modelRules: ModelPricingRule[];
  currencyUnitName: string;
  updatedBy?: string;
  updatedAt?: string;
}

export interface NodeConnectionStatus {
  kind: NodeKind | string;
  label: string;
  capability: Capability;
  enabled: boolean;
  visible: boolean;
  apiConnected: boolean;
  executionMode: "upstream" | "local_synth" | string;
  statusBadge: string;
  connectedChannelCount: number;
  channelNames?: string[];
  availableModelCount: number;
  recommendedModel: string;
}

export interface CanvasModelSpec {
  modelId: string;
  label: string;
  capability: Capability;
  providerId: string;
  basePoints: number;
  unitLabel: string;
  description?: string;
  apiConnected: boolean;
  executionMode: "upstream" | "local_synth" | string;
  statusBadge: string;
  channelIds?: string[];
  channelNames?: string[];
  rateMultiplier: number;
  rule: ModelPricingRule;
}

export interface CanvasNodesMatrix {
  connectionStage: "before_api" | "partial_api" | "full_api" | string;
  stageSummary: string;
  upstreamChannelCount: number;
  connectedCaps: Record<string, boolean>;
  billingMode: BillingMode;
  nodeDisplayPolicy: NodeDisplayPolicy;
  nodes: NodeConnectionStatus[];
  models: CanvasModelSpec[];
}

export interface QuoteLineItem {
  label: string;
  detail: string;
}

export interface PriceQuote {
  modelId: string;
  capability: Capability;
  billingMode: BillingMode;
  executionMode: string;
  apiConnected: boolean;
  formalPoints: number;
  discountBps: number;
  discountedPoints: number;
  payablePoints: number;
  waived: boolean;
  waivedReason?: string;
  accountScope: string;
  ruleSummary: string;
  lineItems: QuoteLineItem[];
}

export interface CanvasBootstrapResponse {
  ok: boolean;
  mode: string;
  isAdmin: boolean;
  pricing: PricingConfig;
  matrix: CanvasNodesMatrix;
  channels: any[];
  plugins: any[];
  providers: any[];
  stats: any;
  wallet?: {
    authenticated?: boolean;
    userId?: string;
    user?: any;
    plan?: any;
    teams?: any[];
    activeTeam?: any;
    discountBps?: number;
    scale?: number;
  };
}

export const BILLING_MODE_META: Record<
  BillingMode,
  { label: string; short: string; desc: string; tone: "success" | "accent" | "info" | "warning" }
> = {
  sandbox_free_prod_paid: {
    label: "智能双轨模式（未接 API 沙盒免扣 · 接入 API 正式扣点）",
    short: "智能双轨计费",
    desc: "后台未连接真实 API 前走本地沙盒 0 积分体验（同步预览正式单价）；接入真实 API 节点后自动按多维积分规则扣费，失败 100% 自动退回。",
    tone: "accent",
  },
  enforced: {
    label: "正式全量扣点模式（按模型与参数矩阵严格计费）",
    short: "正式扣点",
    desc: "所有生成任务严格按模型基准分、清晰度倍率、时长、首尾帧/多参考模式与会员折扣预冻并结算积分。",
    tone: "warning",
  },
  preview_free: {
    label: "全开放体验免扣模式（展示积分估算但实扣 0 分）",
    short: "体验免扣",
    desc: "适合内测或免单活动期：节点上照常展示预估积分明细并记录调用流水，但实际扣减 0 积分。",
    tone: "success",
  },
  flat_per_node: {
    label: "按节点类型一口价模式（极简固定单次积分）",
    short: "节点一口价",
    desc: "忽略清晰度、时长与出图张数倍率，按文本、图片、视频、配音四大类节点固定单次积分计费。",
    tone: "info",
  },
};

export const GEN_MODES_BY_KIND: Record<string, Array<{ value: string; label: string; hint: string }>> = {
  script: [
    { value: "standard", label: "常规剧本创作", hint: "续写/扩写/润色台词" },
    { value: "storyboard_split", label: "智能拆场分镜", hint: "拆解场次并衍生下游分镜流" },
    { value: "combat_choreo", label: "打戏镜头精排", hint: "Seedance 连续动作编排" },
  ],
  character: [
    { value: "character_sheet", label: "角色三视图设定", hint: "正视/侧视/全身一致性参考卡" },
    { value: "txt2img", label: "单张立绘概念", hint: "标准角色定妆照" },
    { value: "ref2img", label: "垫图换装衍生", hint: "读取上游参考图保持五官一致" },
  ],
  scene: [
    { value: "txt2img", label: "场景空镜原画", hint: "光影空间概念设定" },
    { value: "ref2img", label: "参考风格延展", hint: "继承上游场景色调与气氛" },
  ],
  image: [
    { value: "txt2img", label: "文生关键帧", hint: "纯提示词构图生成" },
    { value: "ref2img", label: "多参考一致性生图", hint: "融合上游角色与场景参考图" },
  ],
  storyboard: [
    { value: "t2v", label: "文生动态分镜", hint: "纯文本驱动镜头预演" },
    { value: "i2v_first", label: "首帧图生视频", hint: "锁定首帧关键画面动态化" },
    { value: "flf_control", label: "首尾帧精准控制", hint: "绑定首帧与尾帧平滑过渡" },
    { value: "multi_ref", label: "多主体参考一致性", hint: "读取多个上游角色/场景节点同框" },
  ],
  video: [
    { value: "t2v", label: "文生视频", hint: "文本直出成片镜头" },
    { value: "i2v_first", label: "首帧图生视频", hint: "以首帧参考图生成动态视频" },
    { value: "flf_control", label: "首尾帧控制", hint: "首尾双关键帧精准运镜衔接" },
    { value: "multi_ref", label: "多主体参考", hint: "多角色与场景资产一致性成片" },
  ],
  audio: [
    { value: "standard", label: "标准角色配音", hint: "自然流畅旁白与对白" },
    { value: "emotion_pro", label: "高张力多情绪", hint: "哭腔/嘶吼/冷笑戏剧表现" },
    { value: "voice_clone", label: "参考音色克隆", hint: "绑定声音库参考音色复刻" },
  ],
};

export const RESOLUTIONS_BY_CAP: Record<Capability, Array<{ value: string; label: string }>> = {
  text: [],
  image: [
    { value: "1k", label: "1K 标准" },
    { value: "2k", label: "2K 高清" },
    { value: "4k", label: "4K 超清" },
  ],
  video: [
    { value: "720p", label: "720P 标清" },
    { value: "1080p", label: "1080P 全高清" },
    { value: "2k", label: "2K 影院级" },
  ],
  audio: [],
};

export const QUALITIES_BY_CAP: Record<Capability, Array<{ value: string; label: string }>> = {
  text: [],
  image: [
    { value: "standard", label: "标准均衡" },
    { value: "hd", label: "高清精绘" },
    { value: "master", label: "大师质感" },
  ],
  video: [
    { value: "fast", label: "极速预演" },
    { value: "standard", label: "标准品质" },
    { value: "master", label: "大师精渲" },
  ],
  audio: [],
};

export function inferCapFromKind(kind: string): Capability {
  switch ((kind || "").toLowerCase()) {
    case "script":
    case "text":
      return "text";
    case "character":
    case "scene":
    case "image":
      return "image";
    case "audio":
    case "tts":
      return "audio";
    default:
      return "video";
  }
}

function fmtPtsNum(v: number): string {
  const r = Math.round(v * 100) / 100;
  if (Math.abs(r - Math.round(r)) < 1e-6) return String(Math.round(r));
  return r.toFixed(2).replace(/0+$/, "").replace(/\.$/, "");
}

function normalizeResKey(res?: string): string {
  const s = String(res || "").trim().toLowerCase();
  if (!s || s === "auto") return "";
  if (s.includes("4k") || s.includes("4096") || s.includes("2160")) return "4k";
  if (s.includes("2k") || s.includes("2048") || s.includes("1440")) return "2k";
  if (s.includes("1080")) return "1080p";
  if (s.includes("720")) return "720p";
  if (s.includes("1k") || s.includes("1024")) return "1k";
  return s;
}

function lookupCI(map: Record<string, number> | undefined, key: string): number | undefined {
  if (!map || !key) return undefined;
  if (typeof map[key] === "number") return map[key];
  const lk = key.toLowerCase();
  for (const [k, v] of Object.entries(map)) {
    if (k.toLowerCase() === lk) return v;
  }
  return undefined;
}

function humanizeMode(mode: string): string {
  for (const arr of Object.values(GEN_MODES_BY_KIND)) {
    const hit = arr.find((x) => x.value === mode);
    if (hit) return hit.label;
  }
  return mode;
}

/**
 * 0ms instant client-side quote estimator matching services/core-engine/internal/yingce/pricing.go 1:1.
 */
export function estimateLocalQuote(
  pricing: PricingConfig | null,
  matrix: CanvasNodesMatrix | null,
  params: {
    nodeKind: string;
    selectedModel: string;
    genMode?: string;
    resolution?: string;
    quality?: string;
    imageCount?: number;
    durationSec?: number;
    generateAudio?: boolean;
    promptChars?: number;
    refImageCount?: number;
    discountBps?: number;
    accountScope?: string;
  }
): PriceQuote {
  const cap = inferCapFromKind(params.nodeKind);
  const unit = pricing?.currencyUnitName || "积分";
  const billingMode: BillingMode = pricing?.billingMode || "sandbox_free_prod_paid";
  const cleanModel = (params.selectedModel || "").split("::").pop()?.trim() || "";

  const modelSpec = (matrix?.models || []).find(
    (m) => m.modelId.toLowerCase() === cleanModel.toLowerCase()
  );
  const apiConnected = modelSpec
    ? Boolean(modelSpec.apiConnected)
    : Boolean(matrix?.connectedCaps?.[cap]);
  const executionMode = apiConnected ? "upstream" : "local_synth";
  const chanRateMult = modelSpec?.rateMultiplier && modelSpec.rateMultiplier > 0 ? modelSpec.rateMultiplier : 1.0;

  let rule: ModelPricingRule | undefined =
    modelSpec?.rule ||
    (pricing?.modelRules || []).find((r) => r.modelId.toLowerCase() === cleanModel.toLowerCase()) ||
    (pricing?.categoryFallbacks || []).find((r) => r.capability === cap);

  if (!rule) {
    const defBase = cap === "text" ? 2 : cap === "image" ? 6 : cap === "audio" ? 5 : 15;
    rule = {
      modelId: cleanModel || cap,
      label: cleanModel || cap,
      capability: cap,
      enabled: true,
      basePoints: defBase,
      baseDurationSec: 5,
    };
  }

  const lineItems: QuoteLineItem[] = [];
  let points = 0;

  if (billingMode === "flat_per_node" && pricing?.flatRates) {
    points =
      cap === "text"
        ? pricing.flatRates.textPoints
        : cap === "image"
          ? pricing.flatRates.imagePoints
          : cap === "audio"
            ? pricing.flatRates.audioPoints
            : pricing.flatRates.videoPoints;
    lineItems.push({
      label: "按节点一口价模式",
      detail: `${cap} 节点固定 ${fmtPtsNum(points)} ${unit}`,
    });
  } else {
    points = Number(rule.basePoints || 0);
    lineItems.push({
      label: `模型基准价 (${rule.label || rule.modelId})`,
      detail: `${fmtPtsNum(points)} ${unit} / ${rule.unitLabel || "次"}`,
    });

    if (cap === "video") {
      const baseDur = rule.baseDurationSec && rule.baseDurationSec > 0 ? rule.baseDurationSec : 5;
      const dur = params.durationSec && params.durationSec > 0 ? params.durationSec : baseDur;
      if (dur !== baseDur) {
        if (rule.perExtraSecPts && rule.perExtraSecPts > 0 && dur > baseDur) {
          const extra = (dur - baseDur) * rule.perExtraSecPts;
          points += extra;
          lineItems.push({ label: `视频时长 (${dur}秒)`, detail: `+${fmtPtsNum(extra)} ${unit}` });
        } else {
          const ratio = dur / baseDur;
          const prev = points;
          points = points * ratio;
          lineItems.push({
            label: `时长折算 (${dur}秒 / ${baseDur}秒 ×${Number(ratio.toFixed(2))})`,
            detail: `${fmtPtsNum(prev)} → ${fmtPtsNum(points)} ${unit}`,
          });
        }
      }
    }

    const resKey = normalizeResKey(params.resolution);
    const resMult = lookupCI(rule.resMultipliers, resKey);
    if (resMult && resMult > 0 && Math.abs(resMult - 1) > 1e-6) {
      const prev = points;
      points = points * resMult;
      lineItems.push({
        label: `清晰度倍率 (${resKey.toUpperCase()} ×${resMult})`,
        detail: `${fmtPtsNum(prev)} → ${fmtPtsNum(points)} ${unit}`,
      });
    }

    const qKey = String(params.quality || "").trim().toLowerCase();
    const qMult = lookupCI(rule.qualityMults, qKey);
    if (qMult && qMult > 0 && Math.abs(qMult - 1) > 1e-6) {
      const prev = points;
      points = points * qMult;
      lineItems.push({
        label: `质量档位 (${qKey} ×${qMult})`,
        detail: `${fmtPtsNum(prev)} → ${fmtPtsNum(points)} ${unit}`,
      });
    }

    const modeKey = String(params.genMode || "").trim().toLowerCase();
    const modeAdd = lookupCI(rule.modeSurcharges, modeKey);
    if (modeAdd && modeAdd > 0) {
      points += modeAdd;
      lineItems.push({
        label: `模式加成 (${humanizeMode(modeKey)})`,
        detail: `+${fmtPtsNum(modeAdd)} ${unit}`,
      });
    }

    const refCnt = Number(params.refImageCount || 0);
    if (refCnt >= 2 && rule.multiRefPoints && rule.multiRefPoints > 0 && modeKey !== "multi_ref" && modeKey !== "ref2img") {
      points += rule.multiRefPoints;
      lineItems.push({
        label: `多参考图融合 (${refCnt}张)`,
        detail: `+${fmtPtsNum(rule.multiRefPoints)} ${unit}`,
      });
    }

    if (cap === "video" && params.generateAudio && rule.audioSyncPoints && rule.audioSyncPoints > 0) {
      points += rule.audioSyncPoints;
      lineItems.push({
        label: "原生音画同出 (对白/音效)",
        detail: `+${fmtPtsNum(rule.audioSyncPoints)} ${unit}`,
      });
    }

    if ((cap === "text" || cap === "audio") && rule.extraCharsStep && rule.extraCharsPoints) {
      const limit = rule.freeCharsLimit && rule.freeCharsLimit > 0 ? rule.freeCharsLimit : rule.extraCharsStep;
      const chars = Number(params.promptChars || 0);
      if (chars > limit) {
        const steps = Math.min(15, Math.ceil((chars - limit) / rule.extraCharsStep));
        const extra = steps * rule.extraCharsPoints;
        points += extra;
        lineItems.push({
          label: `长文本/台词阶梯 (${chars} 字)`,
          detail: `+${fmtPtsNum(extra)} ${unit}`,
        });
      }
    }

    if (cap === "image" && params.imageCount && params.imageCount > 1) {
      const cnt = Math.min(8, params.imageCount);
      const prev = points;
      points = points * cnt;
      lineItems.push({
        label: `批量出图张数 (×${cnt} 张)`,
        detail: `${fmtPtsNum(prev)} → ${fmtPtsNum(points)} ${unit}`,
      });
    }

    if (chanRateMult > 0 && Math.abs(chanRateMult - 1) > 1e-6) {
      const prev = points;
      points = points * chanRateMult;
      lineItems.push({
        label: `API 线路倍率 (×${chanRateMult})`,
        detail: `${fmtPtsNum(prev)} → ${fmtPtsNum(points)} ${unit}`,
      });
    }
  }

  const maxCap = rule.maxPointsCap && rule.maxPointsCap > 0 ? rule.maxPointsCap : 500;
  points = Math.max(0, Math.min(maxCap, points));
  const formalPoints = Math.round(points * 100) / 100;

  const discBps = params.discountBps && params.discountBps > 0 && params.discountBps <= 10000 ? params.discountBps : 10000;
  const discountedPoints = Math.round(((formalPoints * discBps) / 10000) * 100) / 100;
  if (discBps < 10000) {
    lineItems.push({
      label: `会员/团队折扣 (${(discBps / 1000).toFixed(1)} 折)`,
      detail: `${fmtPtsNum(formalPoints)} → ${fmtPtsNum(discountedPoints)} ${unit}`,
    });
  }

  let waived = false;
  let waivedReason = "";
  let payablePoints = discountedPoints;

  if (billingMode === "preview_free") {
    waived = true;
    waivedReason = "当前为「全开放体验免扣模式」，本次生成免扣积分";
    payablePoints = 0;
  } else if (billingMode === "sandbox_free_prod_paid" && !apiConnected) {
    waived = true;
    waivedReason = "后台尚未连接该模态真实 API（当前本地沙盒预演 0 积分免扣）";
    payablePoints = 0;
  }

  const ruleSummary = waived
    ? `免扣 0 ${unit}（正式价 ${fmtPtsNum(discountedPoints)} ${unit}）`
    : `预计消耗 ${fmtPtsNum(payablePoints)} ${unit}`;

  return {
    modelId: rule.modelId,
    capability: cap,
    billingMode,
    executionMode,
    apiConnected,
    formalPoints,
    discountBps: discBps,
    discountedPoints,
    payablePoints,
    waived,
    waivedReason,
    accountScope: params.accountScope || "personal",
    ruleSummary,
    lineItems,
  };
}

/* =========================================================================
   In-Canvas Built-in Settings Store ("画布设置就在画布中")
   ========================================================================= */
export type CanvasStudioTheme = "dark-studio" | "warm-paper" | "slate-focus";
export type CanvasSurfacePattern = "dots" | "cross" | "clean";
export type CanvasWireStyle = "bezier" | "smoothstep";

export interface CanvasLocalSettings {
  canvasTheme: CanvasStudioTheme;
  surfacePattern: CanvasSurfacePattern;
  wireStyle: CanvasWireStyle;
  snapToGrid: boolean;
  wheelBehavior: "zoom" | "pan";
  showMinimap: boolean;
  showCostOnNode: boolean;
  showComposer: boolean;
  autoArchiveLocal: boolean;
  defaultAspectRatio: string;
  defaultVideoDuration: number;
  defaultImageRes: string;
  defaultVideoRes: string;
  preferredModels: {
    text: string;
    image: string;
    video: string;
    audio: string;
  };
}

const SETTINGS_STORAGE_KEY = "huahua_standalone_canvas_settings_v2";

const DEFAULT_SETTINGS: CanvasLocalSettings = {
  canvasTheme: "dark-studio",
  surfacePattern: "dots",
  wireStyle: "bezier",
  snapToGrid: true,
  wheelBehavior: "zoom",
  showMinimap: true,
  showCostOnNode: true,
  showComposer: true,
  autoArchiveLocal: false,
  defaultAspectRatio: "9:16",
  defaultVideoDuration: 5,
  defaultImageRes: "1k",
  defaultVideoRes: "720p",
  preferredModels: {
    text: "deepseek-chat",
    image: "jimeng-image-3.0",
    video: "doubao-seedance-2.0",
    audio: "gpt-4o-mini-tts",
  },
};

function loadStoredCanvasSettings(): CanvasLocalSettings {
  try {
    const raw = localStorage.getItem(SETTINGS_STORAGE_KEY);
    if (!raw) return DEFAULT_SETTINGS;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return DEFAULT_SETTINGS;
    return {
      ...DEFAULT_SETTINGS,
      ...parsed,
      preferredModels: {
        ...DEFAULT_SETTINGS.preferredModels,
        ...(parsed.preferredModels || {}),
      },
    };
  } catch {
    return DEFAULT_SETTINGS;
  }
}

interface CanvasSettingsStore extends CanvasLocalSettings {
  patchSettings: (patch: Partial<CanvasLocalSettings>) => void;
  setPreferredModel: (cap: Capability, modelId: string) => void;
  resetLocalSettings: () => void;
}

export const useCanvasSettings = create<CanvasSettingsStore>((set, get) => ({
  ...loadStoredCanvasSettings(),
  patchSettings: (patch) => {
    const next: CanvasLocalSettings = {
      canvasTheme: patch.canvasTheme ?? get().canvasTheme,
      surfacePattern: patch.surfacePattern ?? get().surfacePattern,
      wireStyle: patch.wireStyle ?? get().wireStyle,
      snapToGrid: patch.snapToGrid ?? get().snapToGrid,
      wheelBehavior: patch.wheelBehavior ?? get().wheelBehavior,
      showMinimap: patch.showMinimap ?? get().showMinimap,
      showCostOnNode: patch.showCostOnNode ?? get().showCostOnNode,
      showComposer: patch.showComposer ?? get().showComposer,
      autoArchiveLocal: patch.autoArchiveLocal ?? get().autoArchiveLocal,
      defaultAspectRatio: patch.defaultAspectRatio ?? get().defaultAspectRatio,
      defaultVideoDuration: patch.defaultVideoDuration ?? get().defaultVideoDuration,
      defaultImageRes: patch.defaultImageRes ?? get().defaultImageRes,
      defaultVideoRes: patch.defaultVideoRes ?? get().defaultVideoRes,
      preferredModels: patch.preferredModels
        ? { ...get().preferredModels, ...patch.preferredModels }
        : get().preferredModels,
    };
    set(next);
    try {
      localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(next));
    } catch {
      /* ignore */
    }
  },
  setPreferredModel: (cap, modelId) => {
    const nextModels = { ...get().preferredModels, [cap]: modelId };
    get().patchSettings({ preferredModels: nextModels });
  },
  resetLocalSettings: () => {
    set({ ...DEFAULT_SETTINGS });
    try {
      localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(DEFAULT_SETTINGS));
    } catch {
      /* ignore */
    }
  },
}));
