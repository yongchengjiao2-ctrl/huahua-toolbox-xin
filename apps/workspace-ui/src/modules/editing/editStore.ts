import { create } from "zustand";
import { api } from "@/core/api";
import {
  createDefaultSubtitleStyleConfig,
  normalizeSubtitleStyleConfig,
  type BilingualAlignResult,
  type CodexConnectionStatus,
  type EditingRuntime,
  type EditProject,
  type ExportDraftInfo,
  type FlexibleSplitExecuteResult,
  type FlexibleSplitPlan,
  type SubtitleStyleConfig,
} from "./editTypes";

/**
 * 剪辑模块共享状态：
 * 多个剪辑窗口可同时打开，工程、运行时、自由画幅与双行字幕样式及各工具的最近结果在此共享。
 */

export const DOMESTIC_SCRIPT =
  "镜号 7.2-01\n【屏幕字：大乾禁地·风雪古庙】\n萧寒：（拔剑音效）是谁在门外装神弄鬼？交出寒冰之冠！\n镜号 7.2-02\n【道具字：玄铁令牌】\n苏晚（内心）：他战力竟然飙升了3.14倍！（倒吸凉气）\n镜号 7.2-03\n夜枭：三息之内不退，休怪剑下无情！";
export const OVERSEAS_SCRIPT =
  "Shot 01\n[On-screen text: Forbidden Temple]\nWho dares hide outside in the snowstorm? Hand over the Frost Crown! | 是谁敢在风雪门外藏头露尾？交出寒冰王冠！\nShot 02\n(gasps) His power surged 3.14 times! Don't blink! | 他的战力暴涨了3.14倍！千万别眨眼！\nShot 03\nStep back in three breaths, or face my blade! | 三息之内退下，否则剑下无情！";

export type CoverStrategy = "generate" | "existing" | "skip";

export interface WorkflowFields {
  title: string;
  inputDir: string;
  makeSplit: boolean;
  splitMode: "firstTen" | "legacy";
  firstTenMin: number;
  episodeCount: number;
  coverStrategy: CoverStrategy;
  existingCoversDir: string;
  coversOutputDir: string;
  splitOutputDir: string;
  splitRatio: string;
  trailer: boolean;
  trailerCount: number;
  trailerMinSec: number;
  trailerRatio: string;
  trailerOutputDir: string;
  promote: boolean;
  promoteCount: number;
  promoteMinSec: number;
  promoteRatio: string;
  promoteOutputDir: string;
  quality2k: boolean;
}

export const DEFAULT_WORKFLOW_FIELDS: WorkflowFields = {
  title: "",
  inputDir: "media",
  makeSplit: true,
  splitMode: "firstTen",
  firstTenMin: 150,
  episodeCount: 3,
  coverStrategy: "generate",
  existingCoversDir: "covers",
  coversOutputDir: "workflow_out/covers",
  splitOutputDir: "workflow_out/split",
  splitRatio: "9:16",
  trailer: true,
  trailerCount: 1,
  trailerMinSec: 15,
  trailerRatio: "9:16",
  trailerOutputDir: "workflow_out/trailer",
  promote: true,
  promoteCount: 1,
  promoteMinSec: 20,
  promoteRatio: "4:5",
  promoteOutputDir: "workflow_out/promote",
  quality2k: true,
};

export interface RoughCutState {
  mode: "domestic" | "overseas";
  scriptText: string;
  session: any | null;
}

interface EditStore {
  runtime: EditingRuntime | null;
  projects: EditProject[];
  activeProject: EditProject | null;
  selectedClipId: string;
  lastExportDraft: ExportDraftInfo | null;
  /** 最近上传 / 生成的沙箱路径（输入框联想） */
  recentPaths: string[];

  /** 自由画幅与双行独立字幕样式（在花花剪辑与剧集粗剪之间共享同步） */
  subtitleStyleConfig: SubtitleStyleConfig;
  subtitleAlignResult: BilingualAlignResult | null;

  /** 5 模式自由分集计划与执行结果 */
  flexibleSplitPlan: FlexibleSplitPlan | null;
  flexibleSplitResult: FlexibleSplitExecuteResult | null;

  /** Codex 三模秒连状态 */
  codexStatus: CodexConnectionStatus | null;

  roughCut: RoughCutState;
  workflowFields: WorkflowFields;
  workflowCheckpoint: any | null;
  smartMixResult: any | null;
  batchDrafts: any[] | null;
  batchLastResult: any | null;
  splitInspect: any | null;
  splitExecResult: any | null;
  libraryOverview: any | null;
  firstFramePairs: any[] | null;
  firstFrameResult: any | null;
  borderResults: any[];
  renamePlan: any | null;

  patch: (p: Partial<EditStore>) => void;
  setSubtitleStyleConfig: (cfg: SubtitleStyleConfig) => void;
  loadRuntime: (force?: boolean) => Promise<EditingRuntime>;
  loadProjects: () => Promise<EditProject | null>;
  setActiveProject: (p: EditProject | null) => void;
  addRecentPath: (p: string) => void;
}

function ensureSelection(p: EditProject | null, current: string): string {
  const clips = (p && p.timeline && p.timeline.clips) || [];
  if (clips.some((c) => c.id === current)) return current;
  const firstVid = clips.find((c) => c.track === "video") || clips[0];
  return firstVid ? firstVid.id : "";
}

function syncStyleFromProject(p: EditProject | null, current: SubtitleStyleConfig): SubtitleStyleConfig {
  const tl = p?.timeline;
  if (!tl) return current;
  if (tl.subtitleStyle) {
    return normalizeSubtitleStyleConfig(
      tl.subtitleStyle,
      tl.aspectRatio || tl.ratio || current.aspectRatio,
      tl.canvasWidth || current.canvasWidth,
      tl.canvasHeight || current.canvasHeight
    );
  }
  const ratio = tl.aspectRatio || tl.ratio;
  if (ratio) {
    return normalizeSubtitleStyleConfig(
      {
        ...current,
        aspectRatio: ratio,
        canvasWidth: tl.canvasWidth || 0,
        canvasHeight: tl.canvasHeight || 0,
      },
      ratio,
      tl.canvasWidth,
      tl.canvasHeight
    );
  }
  return current;
}

const EDIT_WF_STORAGE_KEY = "hh_persist_v1:edit:workflowFields";
const EDIT_RECENT_PATHS_KEY = "hh_persist_v1:edit:recentPaths";

function loadPersistedWorkflowFields(): WorkflowFields {
  if (typeof window === "undefined") return { ...DEFAULT_WORKFLOW_FIELDS };
  try {
    const raw = window.localStorage.getItem(EDIT_WF_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === "object") {
        return { ...DEFAULT_WORKFLOW_FIELDS, ...parsed };
      }
    }
  } catch {
    /* ignore */
  }
  return { ...DEFAULT_WORKFLOW_FIELDS };
}

function loadPersistedRecentPaths(): string[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(EDIT_RECENT_PATHS_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed)) return parsed.filter((x) => typeof x === "string");
    }
  } catch {
    /* ignore */
  }
  return [];
}

export const useEditStore = create<EditStore>((set, get) => ({
  runtime: null,
  projects: [],
  activeProject: null,
  selectedClipId: "",
  lastExportDraft: null,
  recentPaths: loadPersistedRecentPaths(),

  subtitleStyleConfig: createDefaultSubtitleStyleConfig("9:16"),
  subtitleAlignResult: null,

  flexibleSplitPlan: null,
  flexibleSplitResult: null,

  codexStatus: null,

  roughCut: { mode: "domestic", scriptText: "", session: null },
  workflowFields: loadPersistedWorkflowFields(),
  workflowCheckpoint: null,
  smartMixResult: null,
  batchDrafts: null,
  batchLastResult: null,
  splitInspect: null,
  splitExecResult: null,
  libraryOverview: null,
  firstFramePairs: null,
  firstFrameResult: null,
  borderResults: [],
  renamePlan: null,

  patch: (p) => {
    set(p);
    if (typeof window !== "undefined") {
      try {
        if (p.workflowFields) {
          window.localStorage.setItem(EDIT_WF_STORAGE_KEY, JSON.stringify(p.workflowFields));
        }
        if (p.recentPaths) {
          window.localStorage.setItem(EDIT_RECENT_PATHS_KEY, JSON.stringify(p.recentPaths));
        }
      } catch {
        /* ignore */
      }
    }
  },

  setSubtitleStyleConfig: (cfg) => set({ subtitleStyleConfig: cfg }),

  loadRuntime: async (force) => {
    const cur = get().runtime;
    if (cur && !force) return cur;
    const rt = await api<EditingRuntime>("/api/v1/editing/runtime");
    set({ runtime: rt || {} });
    return rt || {};
  },

  loadProjects: async () => {
    const data = await api<{ projects?: EditProject[]; activeProject?: EditProject | null }>("/api/v1/editing/projects");
    const active = data.activeProject || null;
    set((s) => ({
      projects: data.projects || [],
      activeProject: active,
      selectedClipId: ensureSelection(active, s.selectedClipId),
      subtitleStyleConfig: syncStyleFromProject(active, s.subtitleStyleConfig),
    }));
    return active;
  },

  setActiveProject: (p) => {
    set((s) => {
      const projects = p
        ? s.projects.some((x) => x.id === p.id)
          ? s.projects.map((x) => (x.id === p.id ? p : x))
          : [...s.projects, p]
        : s.projects;
      return {
        activeProject: p,
        projects,
        selectedClipId: ensureSelection(p, s.selectedClipId),
        subtitleStyleConfig: syncStyleFromProject(p, s.subtitleStyleConfig),
      };
    });
  },

  addRecentPath: (p) => {
    const v = String(p || "").trim();
    if (!v) return;
    set((s) => ({ recentPaths: [v, ...s.recentPaths.filter((x) => x !== v)].slice(0, 24) }));
  },
}));
