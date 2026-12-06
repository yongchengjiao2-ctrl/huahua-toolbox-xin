import { create } from "zustand";
import { api } from "@/core/api";

/* ============================================================================
 * 831 助手与剧本模块 — 真实 831 官网（主站 w2.831xz.com / 备用 www.831xz.com）登录态、作品列表与共享状态
 * ========================================================================== */

export const DEFAULT_831_BASE_URL = "https://w2.831xz.com";
export const DEFAULT_831_HOME_URL = "https://w2.831xz.com/";
export const FALLBACK_831_BASE_URL = "https://www.831xz.com";
export const FALLBACK_831_HOME_URL = "https://www.831xz.com/";

export interface Session831Info {
  connected: boolean;
  verified: boolean;
  baseUrl: string;
  hasToken: boolean;
  hasCookie: boolean;
  source?: string;
  currentCreationId?: string;
  accountId?: string;
  accountName?: string;
  phone?: string;
  balance?: string;
  lastError?: string;
  syncedAt?: string;
  verifiedAt?: string;
}

export interface RemoteWork {
  id: string;
  name: string;
  wordCount?: number;
  chapterCount?: number;
}

export interface RemoteChapter {
  id: string;
  creationId?: string;
  name: string;
  content?: string;
  wordCount?: number;
  analysisStatus?: number;
  shotAnalysisStatus?: number;
  aiRunStatus?: number;
}

export interface RemoteShotVideo {
  id: string;
  status: number;
  videoUrl?: string;
  failReason?: string;
}

export interface RemoteShotDetail {
  id: string;
  chapterId: string;
  title?: string;
  content?: string;
  videoPrompt?: string;
  seqId?: number;
  refImageCount: number;
  refImageBusy?: boolean;
  totalDuration?: number;
  videoUrls: RemoteShotVideo[];
}

export interface RemoteChapterView {
  chapter: RemoteChapter;
  lines: ScriptDialogueLine[];
  shots: RemoteShotDetail[];
}

export interface VideoModelSupplierPrice {
  supplierId: string;
  supplierName?: string;
  defaultFlag: boolean;
  resolutions: string[];
}

export interface RemoteVideoModel {
  id: string;
  name: string;
  prices: VideoModelSupplierPrice[];
}

export interface RemoteTextModel {
  id: string;
  name: string;
}

export interface RemotePromptTemplate {
  id: string;
  title: string;
  description?: string;
}

export interface RemoteModelField {
  id: string;
  sign: string;
  label?: string;
  content: string;
  placeholder?: string;
  required?: boolean;
}

export interface RemoteSupplierPrice {
  id: string;
  modelId: string;
  supplierId: string;
  supplierName: string;
  priceLabel?: string;
}

export interface RemoteGenerationOptions {
  creationId: string;
  chapters: RemoteChapter[];
  videoModels: RemoteVideoModel[];
  templates: StoryboardTemplate[];
}

export interface RemoteGenShotState {
  shotId: string;
  chapterId: string;
  chapterTitle: string;
  title: string;
  state: "ready" | "pending" | "success" | "blocked" | "uncertain" | string;
  serverState?: string;
  seconds?: number | null;
  duration?: number;
  refImageCount: number;
  attempts: number;
  failures: number;
  reason?: string;
  lastError?: string;
  videoUrl?: string;
}

export interface RemoteGenerationJob {
  id: string;
  ownerUserId: string;
  creationId: string;
  workTitle?: string;
  templateId: string;
  modelId: string;
  modelName: string;
  supplierId: string;
  resolution: string;
  ratio: string;
  startChapter: string;
  endChapter: string;
  concurrency: number;
  continuousRetry: boolean;
  scheduledAt?: string | null;
  state: "scheduled" | "running" | "checking" | "paused" | "complete" | string;
  message: string;
  successCount: number;
  pendingCount: number;
  failedCount: number;
  blockedCount: number;
  uncertainCount: number;
  totalCount: number;
  progressPercent: number;
  items: RemoteGenShotState[];
  createdAt?: string;
  updatedAt?: string;
}

export interface RemoteEpisodeChapterSummary {
  id: string;
  chapterId: string;
  name: string;
  episodeNumber?: number;
  readyCount: number;
  totalCount: number;
  totalSizeEstimate: number;
}

export interface RemoteEpisodeVideoItem {
  chapterId: string;
  chapterName: string;
  shotId: string;
  shotIndex: number;
  videoSeq: number;
  videoUrl: string;
  fileName: string;
  destPath?: string;
  status: "pending" | "downloading" | "done" | "skipped_dup" | "failed" | "cancelled" | string;
  bytesWritten?: number;
  sha256?: string;
  error?: string;
}

export interface RemoteEpisodeDownloadJob {
  id: string;
  ownerUserId: string;
  creationId: string;
  workTitle?: string;
  destDir: string;
  reportPath?: string;
  state: "running" | "completed" | "cancelled" | "failed" | string;
  totalCount: number;
  doneCount: number;
  skippedDupCount: number;
  failedCount: number;
  progressPercent: number;
  message: string;
  items: RemoteEpisodeVideoItem[];
  createdAt?: string;
  updatedAt?: string;
}

export interface SegmentChapterRow {
  id: string;
  title: string;
  wordCount: number;
  state: string;
  status: string;
  analysisStatus: number;
}

export interface RemoteSegmentOptions {
  creationId: string;
  chapters: SegmentChapterRow[];
  prompts: RemotePromptTemplate[];
  models: RemoteTextModel[];
  suppliers: RemoteSupplierPrice[];
}

export interface RemoteSegmentJob {
  id: string;
  creationId: string;
  state: string;
  submitted: number;
  completed: number;
  failures: string[];
  message: string;
  chapters: SegmentChapterRow[];
  updatedAt?: string;
}

export interface MaterialChapterRow {
  id: string;
  title: string;
  wordCount: number;
  state: string;
  status: string;
}

export interface RemoteMaterialOptions {
  creationId: string;
  chapters: MaterialChapterRow[];
  prompts: RemotePromptTemplate[];
  models: RemoteTextModel[];
  suppliers: RemoteSupplierPrice[];
}

export interface RemoteMaterialJob {
  id: string;
  creationId: string;
  mode: string;
  state: string;
  submitted: number;
  completed: number;
  failures: string[];
  message: string;
  chapters: MaterialChapterRow[];
  updatedAt?: string;
}

export interface ParsedUploadChapter {
  title: string;
  content: string;
  wordCount: number;
  episode: number;
  scene: number;
  part: number;
  parts: number;
}

export interface ParsedUploadScript {
  chapters: ParsedUploadChapter[];
  stats: {
    sourceUnits: number;
    outputChapters: number;
    splitUnits: number;
    totalWordCount: number;
    maximumCount: number;
    preserveChapters: boolean;
    oversizedUnits: Array<{ title: string; wordCount: number; parts: number }>;
    sceneMappings: Array<{ sourceMarker: string; title: string }>;
  };
}

export interface UploadRemoteScriptResult {
  creationId: string;
  continueMode: boolean;
  latestExisting?: string;
  skippedCount: number;
  uploadedCount: number;
  verifiedCount: number;
  fallbackCount: number;
  outcomes: Array<{
    title: string;
    chapterId?: string;
    wordCount: number;
    state: string;
    verified: boolean;
    message?: string;
  }>;
  message: string;
}

export interface RemoteAssetCard {
  id: string;
  groupId: string;
  groupName: string;
  creationId: string;
  category: string;
  categoryLabel: string;
  name: string;
  isStyle: boolean;
  hasImage: boolean;
  busy: boolean;
  selectedImg?: string;
  imageCount: number;
  imageUrls?: string[];
}

export interface RemoteAssetUploadOutcome {
  cardId: string;
  cardName: string;
  fileName: string;
  state: "success" | "already" | "skipped" | "failed" | string;
  imageUrl?: string;
  markerId?: string;
  totalImageCount?: number;
  verified?: boolean;
  reason?: string;
}

export interface AssetProcessEntry {
  id: string;
  name: string;
  isStyle: boolean;
  parentId?: string;
  imageState: "ready" | "pending" | "missing" | string;
}

export interface AssetProcessGroupSummary {
  entries: AssetProcessEntry[];
  parents: number;
  styles: number;
  ready: number;
  pending: number;
  missing: number;
  duplicates?: string[];
}

export interface AssetProcessSummary {
  projectId: string;
  characters: AssetProcessGroupSummary;
  scenes: AssetProcessGroupSummary;
  formattedText: string;
}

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
  viaPhysicalLanDirect?: boolean;
  connectedIp?: string;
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
  viaPhysicalLanDirect?: boolean;
  physicalLanIp?: string;
  connectedIp?: string;
  httpStatus?: number;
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

export const DEFAULT_SAMPLE_SCRIPT = `场次：1-01
林风：门外风雪这么急，阁下还要藏头露尾吗？
沈青衣：是我，追兵已至断魂崖！
【镜头1】0-6秒：风雪破庙木门震开，林风按刀而立。
【镜头2】0—7.5秒：沈青衣白衣踏雪掠入殿内，剑穗轻颤。

场次：1-02
玄冥长老：留下断魂残卷，留你全尸！
【镜头1】0-8秒：寒江孤舟之上双剑交击，火花四溅。`;

export const ASSET_CATEGORIES = ["角色管理", "场景管理", "道具管理", "生物管理"] as const;
export type AssetCategoryLabel = (typeof ASSET_CATEGORIES)[number];

interface ScriptStore {
  // 真实 831 在线会话与作品
  remoteSession: Session831Info | null;
  remoteWorks: RemoteWork[];
  selectedCreationId: string;
  remoteLoading: boolean;
  remoteError: string;

  // 本地共享文库（离线兜底，默认不优先选中假种子 scp_seed_831）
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

  loadRemoteSession: (opts?: { verify?: boolean }) => Promise<Session831Info | null>;
  loadRemoteWorks: () => Promise<RemoteWork[]>;
  syncRemoteSession: (payload: { token: string; cookie?: string; baseUrl?: string }) => Promise<Session831Info>;
  clearRemoteSession: () => Promise<void>;
  setSelectedCreationId: (id: string) => void;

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
  remoteSession: null,
  remoteWorks: [],
  selectedCreationId: "",
  remoteLoading: false,
  remoteError: "",

  meta: null,
  metaLoading: false,
  metaError: null,

  selectedProjectId: "",
  selectedTemplateId: "831-general-7.2",

  analysisMpp: 30,
  analysisResult: null,

  addDraftTitle: "",
  addDraftBody: "",
  addPreview: null,

  viewerChapterId: "",
  viewerFontSize: 16,
  viewerSearchQuery: "",
  viewerSearchHits: [],

  assetCategory: "角色管理",

  loadRemoteSession: async (opts = {}) => {
    set({ remoteLoading: true, remoteError: "" });
    try {
      const res = await api.get<{ session: Session831Info }>(
        `/api/v1/831/session/status${opts.verify ? "?verify=1" : ""}`,
        { skipAuthPrompt: true }
      );
      const sess = res.session || null;
      set({ remoteSession: sess, remoteLoading: false });
      if (sess?.connected) {
        if (sess.currentCreationId && !get().selectedCreationId) {
          set({ selectedCreationId: sess.currentCreationId });
        }
        await get().loadRemoteWorks();
      } else {
        set({ remoteWorks: [] });
      }
      return sess;
    } catch (e: any) {
      set({ remoteLoading: false, remoteError: String(e?.message || "") });
      return null;
    }
  },

  loadRemoteWorks: async () => {
    try {
      const res = await api.get<{ works: RemoteWork[] }>("/api/v1/831/remote/works", { skipAuthPrompt: true });
      const works = res.works || [];
      let nextCid = get().selectedCreationId;
      const hintCid = get().remoteSession?.currentCreationId || "";
      if (!nextCid || !works.some((w) => w.id === nextCid)) {
        if (hintCid && works.some((w) => w.id === hintCid)) {
          nextCid = hintCid;
        } else {
          nextCid = works[0]?.id || "";
        }
      }
      set({ remoteWorks: works, selectedCreationId: nextCid, remoteError: "" });
      return works;
    } catch (e: any) {
      set({ remoteError: String(e?.message || "") });
      return [];
    }
  },

  syncRemoteSession: async (payload) => {
    set({ remoteLoading: true, remoteError: "" });
    try {
      const res = await api.post<{ session: Session831Info }>("/api/v1/831/session/sync", {
        baseUrl: payload.baseUrl || DEFAULT_831_BASE_URL,
        token: payload.token,
        cookie: payload.cookie || "",
        source: "manual",
      });
      const sess = res.session;
      set({ remoteSession: sess, remoteLoading: false });
      if (sess?.connected) {
        await get().loadRemoteWorks();
      }
      return sess;
    } catch (e: any) {
      set({ remoteLoading: false, remoteError: String(e?.message || "") });
      throw e;
    }
  },

  clearRemoteSession: async () => {
    try {
      await api.post("/api/v1/831/session/clear", {});
    } catch {
      // ignore
    }
    set({
      remoteSession: { connected: false, verified: false, baseUrl: DEFAULT_831_BASE_URL, hasToken: false, hasCookie: false },
      remoteWorks: [],
      selectedCreationId: "",
      remoteError: "",
    });
  },

  setSelectedCreationId: (id) => set({ selectedCreationId: id }),

  loadMeta: async (opts = {}) => {
    const cur = get();
    if (!opts.force && cur.meta && cur.meta.projects?.length) {
      return cur.meta;
    }
    set({ metaLoading: true, metaError: null });
    try {
      const res = await api.get<Meta831>("/api/v1/831/meta");
      // Filter out fake seed project scp_seed_831 from default selection unless it is the only local project
      const allProjects = res.projects || [];
      const userProjects = allProjects.filter((p) => p.id !== "scp_seed_831");
      let nextProj = get().selectedProjectId;
      if (!nextProj || !allProjects.some((p) => p.id === nextProj)) {
        nextProj = userProjects[0]?.id || "";
      }
      set({
        meta: { ...res, projects: userProjects },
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
    case "complete":
      return { label: "已完成", tone: "success" };
    case "running":
      return { label: "实时执行中", tone: "accent" };
    case "checking":
      return { label: "核查状态中", tone: "info" };
    case "scheduled":
      return { label: "定时待启动", tone: "info" };
    case "continuous_waiting":
      return { label: "持续续点中", tone: "warning" };
    case "paused":
    case "stopped":
      return { label: "已暂停/停止", tone: "neutral" };
    default:
      return { label: state || "未知", tone: "neutral" };
  }
}

export function shotStatusBadge(status: string): { label: string; tone: "neutral" | "accent" | "success" | "warning" | "danger" | "info" } {
  switch (status) {
    case "success":
    case "done":
      return { label: "成功", tone: "success" };
    case "skipped_success":
    case "skipped_dup":
      return { label: "已跳过/去重", tone: "info" };
    case "pending":
    case "downloading":
    case "ready":
      return { label: "进行中/排队", tone: "accent" };
    case "uncertain":
      return { label: "待核查(5分钟防重)", tone: "warning" };
    case "blocked":
      return { label: "预检拦截", tone: "warning" };
    case "failed":
      return { label: "失败", tone: "danger" };
    case "cancelled":
      return { label: "已取消", tone: "neutral" };
    default:
      return { label: status || "未知", tone: "neutral" };
  }
}
