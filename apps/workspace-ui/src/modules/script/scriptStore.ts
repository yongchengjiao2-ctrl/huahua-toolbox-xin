import { create } from "zustand";
import { api } from "@/core/api";

/* ============================================================================
 * 831 助手与剧本模块 — 类型定义与共享状态（多窗口间共享当前选中的剧本项目）
 * ========================================================================== */

export interface ScriptDialogueLine {
  lineNo: number;
  character?: string;
  text: string;
  kind: "dialogue" | "action" | "heading" | string;
}

export interface ScriptShot {
  id: string;
  title: string;
  videoPrompt: string;
  refImageCount: number;
  acceptedHistory?: string;
  presetStatus?: string;
}

export interface ScriptChapter {
  id: string;
  code: string;
  name: string;
  rawText: string;
  wordCount?: number;
  lines: ScriptDialogueLine[];
  shots: ScriptShot[];
}

export interface ScriptProject {
  id: string;
  ownerUserId: string;
  title: string;
  templateId: string;
  characters: string[];
  chapters: ScriptChapter[];
  createdAt?: string;
  updatedAt?: string;
}

export interface StoryboardTemplate {
  id: string;
  name: string;
  supported: boolean;
}

export interface Meta831 {
  defaultGateway: string;
  normalizedGateway?: string;
  templates: StoryboardTemplate[];
  supportedId: string;
  projects: ScriptProject[];
}

export interface ShotAnalysisItem {
  shotId: string;
  shotTitle: string;
  seconds: number | null;
  reason: string;
  refImageCount: number;
}

export interface ChapterAnalysisRow {
  chapterId: string;
  title: string;
  shots: ShotAnalysisItem[];
  seconds: number;
  missingCount: number;
  emptyChapter: boolean;
  cumulativeSeconds: number;
  prefixComplete: boolean;
  error?: string;
}

export interface RangeTargetMilestone {
  minutes: number;
  status: "reached" | "exact" | "short" | string;
  reliable: boolean;
  lastFullChapter?: string;
  crossingChapter?: string;
  offsetSeconds?: number;
  shortfallSeconds?: number;
  reachedSeconds: number;
  description: string;
}

export interface PersonAssignmentGroup {
  groupIndex: number;
  assigneeLabel: string;
  startChapter: string;
  endChapter: string;
  chapterCount: number;
  seconds: number;
  formattedTime: string;
  uncertain: boolean;
}

export interface BatchDurationSummary {
  templateId: string;
  templateName: string;
  minutesPerPerson: number;
  totalSeconds: number;
  formattedTotal: string;
  totalShots: number;
  knownShots: number;
  missingShots: number;
  complete: boolean;
  emptyChapters: string[];
  pendingReviewNotes: string[];
  targets: RangeTargetMilestone[];
  groups: PersonAssignmentGroup[];
  chapters: ChapterAnalysisRow[];
}

export interface GenerationShotItem {
  shotId: string;
  chapterCode: string;
  chapterTitle: string;
  shotTitle: string;
  seconds?: number | null;
  roundedSec?: number;
  refImageCount: number;
  status: string;
  failCategory?: string;
  reason?: string;
  clicked?: boolean;
  attempts?: number;
  videoUrl?: string;
}

export interface GenerationBatch {
  id: string;
  ownerUserId: string;
  projectId: string;
  projectTitle: string;
  gatewayUrl: string;
  templateId: string;
  modelName?: string;
  ratio?: string;
  startChapter: string;
  endChapter: string;
  concurrency: number;
  continuousRetry: boolean;
  scheduledAt?: string | null;
  state: "scheduled" | "running" | "continuous_waiting" | "completed" | "stopped" | string;
  byok: boolean;
  reservationId?: string;
  reservedMicros: number;
  settledMicros: number;
  refundedMicros: number;
  successCount: number;
  failedCount: number;
  blockedCount: number;
  totalCount: number;
  completedCount: number;
  progressPercent: number;
  retryRound?: number;
  lastError?: string;
  items: GenerationShotItem[];
  createdAt?: string;
  updatedAt?: string;
}

export interface ScriptSearchHit {
  chapterId: string;
  chapterName: string;
  lineNo: number;
  character?: string;
  snippet: string;
}

export interface AssetCard {
  id: string;
  projectId: string;
  category: string;
  categoryLabel: string;
  name: string;
  hasImage: boolean;
  busy: boolean;
  imageUrl?: string;
  fileId?: string;
  markerId?: string;
  updatedAt?: string;
}

export interface AssetMatchCandidate {
  fileIndex: number;
  fileName: string;
  score: number;
}

export interface AssetMatchRow {
  card: AssetCard;
  candidates: AssetMatchCandidate[];
  selectedIndex: number;
  status: "auto_matched" | "manual_review" | "unmatched" | string;
  reason: string;
}

export interface AssetUploadResultItem {
  cardId: string;
  cardName: string;
  fileName: string;
  state: "success" | "already" | "skipped" | "failed" | string;
  imageUrl?: string;
  markerId?: string;
  reason?: string;
}

export interface EndpointProbeResult {
  featureKey: string;
  featureLabel: string;
  method: string;
  path: string;
  url: string;
  reachable: boolean;
  httpStatus?: number;
  sessionStatus: string;
  latencyMs: number;
  error?: string;
  detail?: string;
}

export interface ConnectivityReport {
  originalUrl: string;
  normalizedOrigin: string;
  domainRewritten: boolean;
  resolvedIps?: string[];
  dnsLatencyMs: number;
  networkReachable: boolean;
  latencyMs: number;
  tlsVersion?: string;
  tlsServerName?: string;
  sessionProvided: boolean;
  sessionValid: boolean;
  errorCode?: string;
  message: string;
  checkedAt?: string;
  endpointsChecked: EndpointProbeResult[];
}

export const DEFAULT_SAMPLE_SCRIPT = `第1章 破庙拔刀
林风：门外何人？
沈青衣：是我，追兵已至断魂崖！
【镜头1】0-6秒：风雪破庙木门震开，@material[char_lin] 按刀而立。
【镜头2】0—7.5秒：沈青衣白衣踏雪掠入殿内，剑穗轻颤。

第2章 寒江截击
玄冥长老：留下残卷！
【镜头1】0-8秒：寒江孤舟之上双剑交击，火花四溅。`;

export const ASSET_CATEGORIES = ["角色管理", "场景管理", "道具管理", "生物管理"] as const;
export type AssetCategoryLabel = (typeof ASSET_CATEGORIES)[number];

interface ScriptStore {
  meta: Meta831 | null;
  metaLoading: boolean;
  metaError: unknown;

  selectedProjectId: string;
  selectedTemplateId: string;

  // 批量分析
  analysisMpp: number;
  analysisResult: BatchDurationSummary | null;

  // 添加剧本草稿与解析预览
  addDraftTitle: string;
  addDraftBody: string;
  addPreview: ScriptProject | null;

  // 剧本查看器
  viewerChapterId: string;
  viewerFontSize: 14 | 16 | 18;
  viewerSearchQuery: string;
  viewerSearchHits: ScriptSearchHit[];

  // 资产上传分类
  assetCategory: AssetCategoryLabel;

  loadMeta: (opts?: { force?: boolean }) => Promise<Meta831 | null>;
  setSelectedProjectId: (id: string) => void;
  setSelectedTemplateId: (id: string) => void;
  setAnalysisMpp: (n: number) => void;
  setAnalysisResult: (r: BatchDurationSummary | null) => void;
  setAddDraft: (patch: { title?: string; body?: string }) => void;
  setAddPreview: (p: ScriptProject | null) => void;
  setViewerChapterId: (id: string) => void;
  setViewerFontSize: (sz: 14 | 16 | 18) => void;
  setViewerSearch: (query: string, hits: ScriptSearchHit[]) => void;
  setAssetCategory: (cat: AssetCategoryLabel) => void;
}

export const useScriptStore = create<ScriptStore>((set, get) => ({
  meta: null,
  metaLoading: false,
  metaError: null,

  selectedProjectId: "",
  selectedTemplateId: "831-general-7.2",

  analysisMpp: 35,
  analysisResult: null,

  addDraftTitle: "《断魂刀外传·新上传剧本》",
  addDraftBody: DEFAULT_SAMPLE_SCRIPT,
  addPreview: null,

  viewerChapterId: "",
  viewerFontSize: 16,
  viewerSearchQuery: "",
  viewerSearchHits: [],

  assetCategory: "角色管理",

  loadMeta: async (opts = {}) => {
    const cur = get();
    if (!opts.force && cur.meta && cur.meta.projects?.length) {
      return cur.meta;
    }
    set({ metaLoading: true, metaError: null });
    try {
      const res = await api.get<Meta831>("/api/v1/831/meta");
      const projects = res.projects || [];
      let nextProj = get().selectedProjectId;
      if (!nextProj || !projects.some((p) => p.id === nextProj)) {
        nextProj = projects[0]?.id || "";
      }
      set({
        meta: res,
        selectedProjectId: nextProj,
        metaLoading: false,
        metaError: null,
      });
      return res;
    } catch (e) {
      set({ metaLoading: false, metaError: e });
      return null;
    }
  },

  setSelectedProjectId: (id) => set({ selectedProjectId: id }),
  setSelectedTemplateId: (id) => set({ selectedTemplateId: id }),
  setAnalysisMpp: (n) => set({ analysisMpp: n }),
  setAnalysisResult: (r) => set({ analysisResult: r }),
  setAddDraft: (patch) =>
    set((s) => ({
      addDraftTitle: patch.title !== undefined ? patch.title : s.addDraftTitle,
      addDraftBody: patch.body !== undefined ? patch.body : s.addDraftBody,
    })),
  setAddPreview: (p) => set({ addPreview: p }),
  setViewerChapterId: (id) => set({ viewerChapterId: id }),
  setViewerFontSize: (sz) => set({ viewerFontSize: sz }),
  setViewerSearch: (query, hits) => set({ viewerSearchQuery: query, viewerSearchHits: hits }),
  setAssetCategory: (cat) => set({ assetCategory: cat }),
}));

export function formatMinutesSeconds(sec: number): string {
  const s = Math.max(0, Number(sec || 0));
  const whole = Math.floor(s);
  const frac = s - whole;
  const mins = Math.floor(whole / 60);
  const rem = (whole % 60) + frac;
  if (Math.abs(frac) < 1e-4) {
    return `${mins}分${String(whole % 60).padStart(2, "0")}秒`;
  }
  return `${mins}分${rem.toFixed(1).padStart(4, "0")}秒`;
}

export function batchStateBadge(state: string): { label: string; tone: "neutral" | "accent" | "success" | "warning" | "danger" | "info" } {
  switch (state) {
    case "completed":
      return { label: "已完成", tone: "success" };
    case "running":
      return { label: "执行中", tone: "accent" };
    case "scheduled":
      return { label: "定时待启动", tone: "info" };
    case "continuous_waiting":
      return { label: "持续续点中", tone: "warning" };
    case "stopped":
      return { label: "已停止", tone: "neutral" };
    default:
      return { label: state || "未知", tone: "neutral" };
  }
}

export function shotStatusBadge(status: string): { label: string; tone: "neutral" | "accent" | "success" | "warning" | "danger" | "info" } {
  switch (status) {
    case "success":
      return { label: "生成成功", tone: "success" };
    case "skipped_success":
      return { label: "已有成片跳过", tone: "success" };
    case "ready":
      return { label: "排队中", tone: "info" };
    case "blocked":
      return { label: "预检拦截", tone: "warning" };
    case "failed":
      return { label: "失败待续点", tone: "danger" };
    case "cancelled":
      return { label: "已取消", tone: "neutral" };
    default:
      return { label: status || "未知", tone: "neutral" };
  }
}
