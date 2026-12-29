import { create } from "zustand";
import { effectiveUserId, useConn } from "@/core/conn";
import { openHuahuaCut, isInDesktopShell, isCanvasTool, openStandaloneCanvas, setDesktopWindowPreset } from "@/core/desktop";
import { usePrefs } from "@/core/prefs";
import { setActiveTool, setMainNavHandler, syncUrl, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { useWindows } from "@/core/window";
import { resolveTools, TOOL_DEF_MAP, type ResolvedTool, type SpaceId } from "@/registry/tools";
import type { SettingsTab } from "@/modules/settings/SettingsCenter";
import { toast } from "@/ui";

export type DeskView = "home" | "settings" | "all" | SpaceId;

/** 多窗口工作台布局模式：单窗口全铺 | 苹果 Mac 台前调度切屏 | 自由分屏位置任选 */
export type MultiLayoutMode = "single" | "stage" | "split";

/** 自由分屏 5 大布局预设 */
export type SplitPreset = "lr-2" | "tb-2" | "l1-r2" | "l2-r1" | "grid-4";

/** 自由分屏具名方位（用于一键「移至左侧 / 右侧 / 左上 / 右上 / 左下 / 右下」位置按钮） */
export type NamedSlotPosition =
  | "left"
  | "right"
  | "top"
  | "bottom"
  | "top-left"
  | "top-right"
  | "bottom-left"
  | "bottom-right";

export interface SplitSlotCellDef {
  index: number;
  title: string;
  shortPos: string;
  moveLabel: string;
  posKey: NamedSlotPosition;
  gridColumn: string;
  gridRow: string;
}

export interface SplitPresetDef {
  id: SplitPreset;
  label: string;
  shortLabel: string;
  slotCount: number;
  gridTemplateColumns: string;
  gridTemplateRows: string;
  slots: SplitSlotCellDef[];
}

export const SPLIT_PRESETS: SplitPresetDef[] = [
  {
    id: "lr-2",
    label: "左右双分屏",
    shortLabel: "左右双屏",
    slotCount: 2,
    gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)",
    gridTemplateRows: "minmax(0, 1fr)",
    slots: [
      {
        index: 0,
        title: "槽位 1: 左侧",
        shortPos: "左侧",
        moveLabel: "移至左侧",
        posKey: "left",
        gridColumn: "1 / 2",
        gridRow: "1 / 2",
      },
      {
        index: 1,
        title: "槽位 2: 右侧",
        shortPos: "右侧",
        moveLabel: "移至右侧",
        posKey: "right",
        gridColumn: "2 / 3",
        gridRow: "1 / 2",
      },
    ],
  },
  {
    id: "tb-2",
    label: "上下双分屏",
    shortLabel: "上下双屏",
    slotCount: 2,
    gridTemplateColumns: "minmax(0, 1fr)",
    gridTemplateRows: "minmax(0, 1fr) minmax(0, 1fr)",
    slots: [
      {
        index: 0,
        title: "槽位 1: 上侧",
        shortPos: "上侧",
        moveLabel: "移至上侧",
        posKey: "top",
        gridColumn: "1 / 2",
        gridRow: "1 / 2",
      },
      {
        index: 1,
        title: "槽位 2: 下侧",
        shortPos: "下侧",
        moveLabel: "移至下侧",
        posKey: "bottom",
        gridColumn: "1 / 2",
        gridRow: "2 / 3",
      },
    ],
  },
  {
    id: "l1-r2",
    label: "左一右二",
    shortLabel: "左一右二",
    slotCount: 3,
    gridTemplateColumns: "minmax(0, 1.12fr) minmax(0, 1fr)",
    gridTemplateRows: "minmax(0, 1fr) minmax(0, 1fr)",
    slots: [
      {
        index: 0,
        title: "槽位 1: 左侧",
        shortPos: "左侧",
        moveLabel: "移至左侧",
        posKey: "left",
        gridColumn: "1 / 2",
        gridRow: "1 / 3",
      },
      {
        index: 1,
        title: "槽位 2: 右上",
        shortPos: "右上",
        moveLabel: "移至右上",
        posKey: "top-right",
        gridColumn: "2 / 3",
        gridRow: "1 / 2",
      },
      {
        index: 2,
        title: "槽位 3: 右下",
        shortPos: "右下",
        moveLabel: "移至右下",
        posKey: "bottom-right",
        gridColumn: "2 / 3",
        gridRow: "2 / 3",
      },
    ],
  },
  {
    id: "l2-r1",
    label: "左二右一",
    shortLabel: "左二右一",
    slotCount: 3,
    gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1.12fr)",
    gridTemplateRows: "minmax(0, 1fr) minmax(0, 1fr)",
    slots: [
      {
        index: 0,
        title: "槽位 1: 左上",
        shortPos: "左上",
        moveLabel: "移至左上",
        posKey: "top-left",
        gridColumn: "1 / 2",
        gridRow: "1 / 2",
      },
      {
        index: 1,
        title: "槽位 2: 右侧",
        shortPos: "右侧",
        moveLabel: "移至右侧",
        posKey: "right",
        gridColumn: "2 / 3",
        gridRow: "1 / 3",
      },
      {
        index: 2,
        title: "槽位 3: 左下",
        shortPos: "左下",
        moveLabel: "移至左下",
        posKey: "bottom-left",
        gridColumn: "1 / 2",
        gridRow: "2 / 3",
      },
    ],
  },
  {
    id: "grid-4",
    label: "田字四宫格",
    shortLabel: "田字四屏",
    slotCount: 4,
    gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)",
    gridTemplateRows: "minmax(0, 1fr) minmax(0, 1fr)",
    slots: [
      {
        index: 0,
        title: "槽位 1: 左上",
        shortPos: "左上",
        moveLabel: "移至左上",
        posKey: "top-left",
        gridColumn: "1 / 2",
        gridRow: "1 / 2",
      },
      {
        index: 1,
        title: "槽位 2: 右上",
        shortPos: "右上",
        moveLabel: "移至右上",
        posKey: "top-right",
        gridColumn: "2 / 3",
        gridRow: "1 / 2",
      },
      {
        index: 2,
        title: "槽位 3: 左下",
        shortPos: "左下",
        moveLabel: "移至左下",
        posKey: "bottom-left",
        gridColumn: "1 / 2",
        gridRow: "2 / 3",
      },
      {
        index: 3,
        title: "槽位 4: 右下",
        shortPos: "右下",
        moveLabel: "移至右下",
        posKey: "bottom-right",
        gridColumn: "2 / 3",
        gridRow: "2 / 3",
      },
    ],
  },
];

export const SPLIT_PRESET_MAP = new Map<SplitPreset, SplitPresetDef>(
  SPLIT_PRESETS.map((p) => [p.id, p])
);

export type WindowSizePreset = "medium" | "maximized";

const WINDOW_PRESET_STORAGE_KEY = "huahua_v65_window_preset";

function loadInitialWindowPreset(): WindowSizePreset {
  if (typeof window === "undefined") return "maximized";
  try {
    const saved = window.localStorage.getItem(WINDOW_PRESET_STORAGE_KEY);
    if (saved === "medium" || saved === "maximized") return saved;
  } catch {
    /* ignore */
  }
  return "maximized";
}

function applyWindowPresetToDom(preset: WindowSizePreset) {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-window-preset", preset);
}

/** 各创作板块默认直出的主力工具（若不在可用列表中自动回退该板块首个可见工具） */
export const DEFAULT_TOOL_BY_SPACE: Partial<Record<SpaceId, string>> = {
  preselect: "tiktok-drama-downloader",
  data: "overseas-drama-ranking",
  create: "yingce-collab-canvas",
  aiedit: "huahua-edit",
  post: "series-workflow",
  skills: "skill-hub",
  lounge: "entertainment-suite",
  script: "831-episode-download",
};

const CREATIVE_SPACES = new Set<SpaceId>([
  "preselect",
  "data",
  "script",
  "aiedit",
  "post",
  "skills",
  "lounge",
  "more",
]);

/** 统一启动独立花花剪辑窗口 */
export function launchHuahuaEditIfDesktop(): boolean {
  return isInDesktopShell() && openHuahuaCut();
}

function lastToolStorageKey() {
  return `huahua_v7_last_tool_by_space_${effectiveUserId()}`;
}

function loadLastToolBySpace(): Partial<Record<SpaceId, string>> {
  try {
    const raw = localStorage.getItem(lastToolStorageKey());
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === "object") {
      const out: Partial<Record<SpaceId, string>> = {};
      for (const [k, v] of Object.entries(parsed)) {
        if (CREATIVE_SPACES.has(k as SpaceId) && typeof v === "string" && v && v !== "home") {
          const def = TOOL_DEF_MAP.get(v);
          if (!def?.hidden && !def?.comingSoon) {
            out[k as SpaceId] = v;
          }
        }
      }
      return out;
    }
  } catch {
    /* ignore */
  }
  return {};
}

function saveLastToolBySpace(map: Partial<Record<SpaceId, string>>) {
  try {
    localStorage.setItem(lastToolStorageKey(), JSON.stringify(map));
  } catch {
    /* ignore */
  }
}

function ensureWinOpenInPool(toolId: string, focusIt = false) {
  if (!toolId || toolId === "home") return;
  const winSt = useWindows.getState();
  const existing = winSt.wins.find((w) => w.id === toolId);
  if (!existing || existing.mode === "min") {
    const prevFocus = winSt.focusedId;
    winSt.open(toolId);
    if (!focusIt && prevFocus && prevFocus !== toolId && useWindows.getState().wins.some((w) => w.id === prevFocus)) {
      useWindows.getState().focus(prevFocus);
    }
    return;
  }
  if (focusIt) {
    winSt.focus(toolId);
  }
}

/** 桌面当前显示的视图、多窗模式（台前调度 & 自由分屏）与中窗预设 */
interface DeskStore {
  view: DeskView;
  settingsTab: SettingsTab;
  lastToolBySpace: Partial<Record<SpaceId, string>>;
  layoutMode: MultiLayoutMode;
  splitPreset: SplitPreset;
  splitSlots: Array<string | null>;
  activeSlotIndex: number;
  stageSwapSeq: number;
  windowPreset: WindowSizePreset;
  setView: (v: DeskView) => void;
  setSettingsTab: (t: SettingsTab) => void;
  rememberSpaceTool: (spaceId: SpaceId, toolId: string) => void;
  reloadLastTools: () => void;

  // 多窗口调度 API
  enterStageMode: (seedToolId?: string) => void;
  swapStageMain: (toolId: string) => void;
  enterSplitMode: (preset?: SplitPreset, seedToolId?: string) => void;
  setSplitPreset: (preset: SplitPreset) => void;
  setSplitSlotTool: (slotIndex: number, toolId: string | null) => void;
  swapSplitSlots: (fromIndex: number, toIndex: number) => void;
  moveSplitSlotToNamedPos: (fromIndex: number, targetPos: NamedSlotPosition) => void;
  setActiveSlotIndex: (slotIndex: number) => void;
  maximizeSlotAsMain: (slotIndex: number) => void;
  exitMultiMode: (keepFocusToolId?: string | null) => void;

  // 中窗 / 大窗切换
  setWindowPresetMode: (preset: WindowSizePreset) => void;
  toggleWindowPresetMode: () => void;
}

const VALID: string[] = [
  "home",
  "all",
  "settings",
  "preselect",
  "data",
  "script",
  "aiedit",
  "post",
  "skills",
  "lounge",
  "eco",
  "more",
];

const initialWinPreset = loadInitialWindowPreset();
applyWindowPresetToDom(initialWinPreset);

export const useDesk = create<DeskStore>((set, get) => ({
  view: (VALID.includes(useRoute.getState().initialSpace) ? useRoute.getState().initialSpace : "home") as DeskView,
  settingsTab: "general",
  lastToolBySpace: loadLastToolBySpace(),
  layoutMode: "single",
  splitPreset: "lr-2",
  splitSlots: [null, null, null, null],
  activeSlotIndex: 0,
  stageSwapSeq: 0,
  windowPreset: initialWinPreset,

  setView: (v) => {
    set({ view: v });
    syncDeskUrl();
  },
  setSettingsTab: (t) => set({ settingsTab: t }),
  rememberSpaceTool: (spaceId, toolId) => {
    if (!CREATIVE_SPACES.has(spaceId) || !toolId || toolId === "home") return;
    const def = TOOL_DEF_MAP.get(toolId);
    if (def?.hidden || def?.comingSoon) return;
    if (get().lastToolBySpace[spaceId] === toolId) return;
    const next = { ...get().lastToolBySpace, [spaceId]: toolId };
    set({ lastToolBySpace: next });
    saveLastToolBySpace(next);
  },
  reloadLastTools: () => {
    set({ lastToolBySpace: loadLastToolBySpace() });
  },

  enterStageMode: (seedToolId) => {
    if (isCanvasTool(seedToolId)) { openStandaloneCanvas(); return; }
    useWindows.getState().exitMultiFrame();
    const winSt = useWindows.getState();
    let targetFocus = seedToolId || winSt.focusedId || "";
    if (!targetFocus || targetFocus === "home") {
      const openVisible = winSt.wins.find((w) => w.id !== "home" && !TOOL_DEF_MAP.get(w.id)?.hidden);
      targetFocus = openVisible?.id || "cover-generator";
    }
    ensureWinOpenInPool(targetFocus, true);
    set((st) => ({
      layoutMode: "stage",
      stageSwapSeq: st.stageSwapSeq + 1,
    }));
  },

  swapStageMain: (toolId) => {
    if (isCanvasTool(toolId)) { openStandaloneCanvas(); return; }
    if (!toolId || toolId === "home") return;
    ensureWinOpenInPool(toolId, true);
    set((st) => ({
      layoutMode: "stage",
      stageSwapSeq: st.stageSwapSeq + 1,
    }));
  },

  enterSplitMode: (preset, seedToolId) => {
    if (isCanvasTool(seedToolId)) { openStandaloneCanvas(); return; }
    useWindows.getState().exitMultiFrame();
    const nextPreset = preset || get().splitPreset || "lr-2";
    const presetDef = SPLIT_PRESET_MAP.get(nextPreset) || SPLIT_PRESETS[0];
    const winSt = useWindows.getState();

    const curSlots = [...get().splitSlots];
    const openCandidates: string[] = [];
    const primary = seedToolId || winSt.focusedId || "";
    if (primary && primary !== "home" && !TOOL_DEF_MAP.get(primary)?.hidden) {
      openCandidates.push(primary);
    }
    for (const w of winSt.wins) {
      if (w.id !== "home" && !TOOL_DEF_MAP.get(w.id)?.hidden && !openCandidates.includes(w.id)) {
        openCandidates.push(w.id);
      }
    }

    // 保留已有有效槽位；若首次进入空槽位，则把当前激活工具填入槽位 1，其余已开工具依次填入空槽位
    const hasAnyVisible = curSlots.slice(0, presetDef.slotCount).some((id) => Boolean(id));
    const nextSlots: Array<string | null> = [null, null, null, null];
    const used = new Set<string>();

    if (hasAnyVisible) {
      for (let i = 0; i < 4; i++) {
        const sid = curSlots[i];
        if (sid && !used.has(sid) && !TOOL_DEF_MAP.get(sid)?.hidden) {
          nextSlots[i] = sid;
          used.add(sid);
        }
      }
    } else {
      for (let i = 0; i < Math.min(presetDef.slotCount, openCandidates.length); i++) {
        nextSlots[i] = openCandidates[i];
        used.add(openCandidates[i]);
      }
    }

    for (let i = 0; i < presetDef.slotCount; i++) {
      const tid = nextSlots[i];
      if (tid) ensureWinOpenInPool(tid, i === 0);
    }

    const firstTool = nextSlots.slice(0, presetDef.slotCount).find(Boolean) || null;
    if (firstTool) ensureWinOpenInPool(firstTool, true);

    set({
      layoutMode: "split",
      splitPreset: nextPreset,
      splitSlots: nextSlots,
      activeSlotIndex: 0,
    });
  },

  setSplitPreset: (preset) => {
    const presetDef = SPLIT_PRESET_MAP.get(preset) || SPLIT_PRESETS[0];
    const nextSlots = [...get().splitSlots];
    for (let i = 0; i < presetDef.slotCount; i++) {
      const tid = nextSlots[i];
      if (tid) ensureWinOpenInPool(tid, false);
    }
    const nextActive = Math.min(get().activeSlotIndex, presetDef.slotCount - 1);
    set({
      layoutMode: "split",
      splitPreset: preset,
      activeSlotIndex: Math.max(0, nextActive),
    });
  },

  setSplitSlotTool: (slotIndex, toolId) => {
    if (isCanvasTool(toolId)) { openStandaloneCanvas(); return; }
    if (slotIndex < 0 || slotIndex > 3) return;
    const nextSlots = [...get().splitSlots];
    if (!toolId || toolId === "home") {
      const removed = nextSlots[slotIndex];
      nextSlots[slotIndex] = null;
      set({ splitSlots: nextSlots, activeSlotIndex: slotIndex });
      if (removed && useWindows.getState().focusedId === removed) {
        const fallback = nextSlots.find(Boolean) || null;
        if (fallback) useWindows.getState().focus(fallback);
      }
      return;
    }

    const existingIdx = nextSlots.findIndex((id, idx) => idx !== slotIndex && id === toolId);
    if (existingIdx >= 0) {
      // 该工具已在另一槽位时自动互换位置，保证每个保活实例唯一且状态零丢失
      nextSlots[existingIdx] = nextSlots[slotIndex];
    }
    nextSlots[slotIndex] = toolId;
    ensureWinOpenInPool(toolId, true);
    set({
      layoutMode: "split",
      splitSlots: nextSlots,
      activeSlotIndex: slotIndex,
    });
  },

  swapSplitSlots: (fromIndex, toIndex) => {
    if (fromIndex === toIndex || fromIndex < 0 || fromIndex > 3 || toIndex < 0 || toIndex > 3) return;
    const nextSlots = [...get().splitSlots];
    const tmp = nextSlots[fromIndex];
    nextSlots[fromIndex] = nextSlots[toIndex];
    nextSlots[toIndex] = tmp;
    const movedTool = nextSlots[toIndex];
    if (movedTool) ensureWinOpenInPool(movedTool, true);
    set({
      splitSlots: nextSlots,
      activeSlotIndex: toIndex,
    });
  },

  moveSplitSlotToNamedPos: (fromIndex, targetPos) => {
    if (fromIndex < 0 || fromIndex > 3) return;
    const curPresetDef = SPLIT_PRESET_MAP.get(get().splitPreset) || SPLIT_PRESETS[0];
    const matchedCell = curPresetDef.slots.find((c) => c.posKey === targetPos);
    if (matchedCell) {
      get().swapSplitSlots(fromIndex, matchedCell.index);
      return;
    }

    // 当前分屏预设不含该具名方位（例如左右双屏下点击「移至左下」），自动升级至对应布局并放入目标槽位
    const nextPreset: SplitPreset =
      targetPos === "top" || targetPos === "bottom"
        ? "tb-2"
        : targetPos === "left" || targetPos === "right"
          ? "lr-2"
          : "grid-4";
    const nextPresetDef = SPLIT_PRESET_MAP.get(nextPreset)!;
    const targetCell = nextPresetDef.slots.find((c) => c.posKey === targetPos) || nextPresetDef.slots[0];
    const nextSlots = [...get().splitSlots];
    const tmp = nextSlots[fromIndex];
    nextSlots[fromIndex] = nextSlots[targetCell.index];
    nextSlots[targetCell.index] = tmp;
    if (tmp) ensureWinOpenInPool(tmp, true);
    set({
      layoutMode: "split",
      splitPreset: nextPreset,
      splitSlots: nextSlots,
      activeSlotIndex: targetCell.index,
    });
  },

  setActiveSlotIndex: (slotIndex) => {
    if (slotIndex < 0 || slotIndex > 3) return;
    set({ activeSlotIndex: slotIndex });
    const tid = get().splitSlots[slotIndex];
    if (tid) ensureWinOpenInPool(tid, true);
  },

  maximizeSlotAsMain: (slotIndex) => {
    const tid = get().splitSlots[slotIndex];
    useWindows.getState().exitMultiFrame();
    set({ layoutMode: "single" });
    if (tid) ensureWinOpenInPool(tid, true);
  },

  exitMultiMode: (keepFocusToolId) => {
    useWindows.getState().exitMultiFrame();
    const fallback =
      keepFocusToolId ||
      useWindows.getState().focusedId ||
      get().splitSlots.find(Boolean) ||
      null;
    set({ layoutMode: "single" });
    if (fallback) {
      ensureWinOpenInPool(fallback, true);
    }
  },

  setWindowPresetMode: (preset) => {
    try {
      window.localStorage.setItem(WINDOW_PRESET_STORAGE_KEY, preset);
    } catch {
      /* ignore */
    }
    applyWindowPresetToDom(preset);
    usePrefs.getState().setStageSize(preset === "medium" ? "medium" : "full");
    setDesktopWindowPreset(preset);
    set({ windowPreset: preset });
  },

  toggleWindowPresetMode: () => {
    const next: WindowSizePreset = get().windowPreset === "medium" ? "maximized" : "medium";
    get().setWindowPresetMode(next);
  },
}));

function syncDeskUrl() {
  const { focusedId } = useWindows.getState();
  const view = useDesk.getState().view;
  syncUrl(focusedId || "home", focusedId ? useRoute.getState().sub : {}, !focusedId && view !== "home" ? { space: view } : {});
}

/** 计算指定创作板块应直出的首选工具（优先上次活跃可见工具 → 默认主力 → 板块首个可见工具） */
export function getPreferredToolForSpace(
  spaceId: SpaceId,
  tools: ResolvedTool[],
  lastToolBySpace: Partial<Record<SpaceId, string>>
): ResolvedTool | undefined {
  const spaceTools = tools.filter((t) => t.space === spaceId && t.id !== "home" && !t.hidden);
  if (spaceTools.length === 0) return undefined;

  if (spaceId === "preselect") {
    const tt = spaceTools.find((t) => t.id === "tiktok-drama-downloader");
    if (tt) return tt;
  }
  if (spaceId === "create") {
    const canvas = spaceTools.find((t) => t.id === "yingce-collab-canvas");
    if (canvas) return canvas;
  }
  if (spaceId === "lounge") {
    const ent = spaceTools.find((t) => t.id === "entertainment-suite");
    if (ent) return ent;
  }
  if (spaceId === "script") {
    const t831 = spaceTools.find((t) => t.id === "831-episode-download");
    if (t831) return t831;
  }
  if (spaceId === "skills") {
    const hub = spaceTools.find((t) => t.id === "skill-hub");
    if (hub) return hub;
  }

  const activeTools = spaceTools.filter((t) => !t.comingSoon);
  const candidates = activeTools.length > 0 ? activeTools : spaceTools;

  const rememberedId = lastToolBySpace[spaceId];
  if (rememberedId) {
    const remembered = candidates.find((t) => t.id === rememberedId);
    if (remembered) return remembered;
  }

  const defaultId = DEFAULT_TOOL_BY_SPACE[spaceId];
  if (defaultId) {
    const defTool = candidates.find((t) => t.id === defaultId);
    if (defTool) return defTool;
  }

  return candidates.find((t) => t.id !== "team-chat") || candidates[0];
}

function routeToolOpenRespectingLayout(toolId: string) {
  if (toolId === "huahua-edit" && launchHuahuaEditIfDesktop()) return;
  const desk = useDesk.getState();
  if (desk.layoutMode === "split") {
    const presetDef = SPLIT_PRESET_MAP.get(desk.splitPreset) || SPLIT_PRESETS[0];
    const existingSlot = desk.splitSlots
      .slice(0, presetDef.slotCount)
      .findIndex((id) => id === toolId);
    if (existingSlot >= 0) {
      desk.setActiveSlotIndex(existingSlot);
      return;
    }
    const emptySlot = desk.splitSlots
      .slice(0, presetDef.slotCount)
      .findIndex((id) => !id);
    const targetSlot = emptySlot >= 0 ? emptySlot : Math.min(desk.activeSlotIndex, presetDef.slotCount - 1);
    desk.setSplitSlotTool(targetSlot, toolId);
    return;
  }
  if (desk.layoutMode === "stage") {
    desk.swapStageMain(toolId);
    return;
  }
  useWindows.getState().open(toolId);
}

/** 进入某分类总览（或首页 / 设置）：单工具板块（前期选片 / 花花画布 / 资产与 Skill / 831 工具箱）与休闲娱乐均直出主体界面 */
export function showDesk(view: DeskView) {
  if (view === "preselect") {
    useDesk.getState().setView("preselect");
    routeToolOpenRespectingLayout("tiktok-drama-downloader");
    return;
  }
  if (view === "create") {
    openStandaloneCanvas();
    return;
  }
  if (view === "skills") {
    useDesk.getState().setView("skills");
    routeToolOpenRespectingLayout("skill-hub");
    return;
  }
  if (view === "lounge") {
    useDesk.getState().setView("lounge");
    routeToolOpenRespectingLayout("entertainment-suite");
    return;
  }
  if (view === "script") {
    useDesk.getState().setView("script");
    routeToolOpenRespectingLayout("831-episode-download");
    return;
  }
  if (useDesk.getState().layoutMode !== "single") {
    useDesk.setState({ layoutMode: "single" });
  }
  useWindows.getState().minimizeAll();
  useDesk.getState().setView(view);
}

/**
 * 板块直出真实工具内容：
 * 点击任意创作板块时，直接打开并聚焦该板块上次使用或默认主力的真实工具。
 */
export function openSpaceDirect(spaceId: SpaceId) {
  if (spaceId === "home") {
    showDesk("home");
    return;
  }
  if (spaceId === "eco") {
    showSettings("general");
    return;
  }
  if (
    spaceId === "preselect" ||
    spaceId === "create" ||
    spaceId === "skills" ||
    spaceId === "lounge" ||
    spaceId === "script"
  ) {
    showDesk(spaceId);
    return;
  }
  const tools = resolveTools(useSession.getState().tools);
  const target = getPreferredToolForSpace(spaceId, tools, useDesk.getState().lastToolBySpace);
  if (!target) {
    showDesk(spaceId);
    return;
  }
  const resolvedId = ["codex-edit", "drama-roughcut"].includes(target.id) ? "huahua-edit" : target.id;
  useDesk.getState().setView(spaceId);
  routeToolOpenRespectingLayout(resolvedId);
}

/** 直接打开主流设置界面并定位到指定分组 */
export function showSettings(tab: SettingsTab = "general") {
  const safeTab: SettingsTab = tab === "admin" && useConn.getState().user?.role !== "admin" ? "general" : tab;
  useDesk.getState().setSettingsTab(safeTab);
  showDesk("settings");
}

function resolveSpaceForToolId(toolId: string): SpaceId | null {
  const def = TOOL_DEF_MAP.get(toolId);
  if (def) return def.space;
  const catalog = useSession.getState().tools;
  if (catalog.some((t) => t.id === toolId)) return "more";
  return null;
}

let installed = false;
let pendingNavSubToolId = "";
/** 安装主工作台导航行为（App 启动时调用一次） */
export function installWindowNavigation() {
  if (installed) return;
  installed = true;
  window.addEventListener("huahua:canvas-popup-blocked", () => toast.error("请允许此网站打开弹窗，然后再点一次「花花画布」。"));
  setMainNavHandler((toolId, opts) => {
    const normalizedId = ["codex-edit", "drama-roughcut"].includes(toolId) ? "huahua-edit" : toolId;
    pendingNavSubToolId = opts.sub ? normalizedId : "";
    if (normalizedId === "home") {
      useRoute.setState({ sub: {} });
      showDesk("home");
      return;
    }
    if (normalizedId === "admin-settings") {
      useRoute.setState({ sub: opts.sub || {} });
      showSettings("admin");
      return;
    }
    routeToolOpenRespectingLayout(normalizedId);
  });

  // 同步窗口关闭/最小化到自由分屏槽位，并记录上次活跃工具与 URL
  useWindows.subscribe((s, prev) => {
    if (s.wins !== prev.wins) {
      const aliveSet = new Set(s.wins.filter((w) => w.mode !== "min").map((w) => w.id));
      const desk = useDesk.getState();
      if (desk.splitSlots.some((sid) => Boolean(sid && !aliveSet.has(sid)))) {
        const cleaned = desk.splitSlots.map((sid) => (sid && aliveSet.has(sid) ? sid : null));
        useDesk.setState({ splitSlots: cleaned });
      }
      if (s.wins.length === 0 && desk.layoutMode !== "single") {
        useDesk.setState({ layoutMode: "single" });
      }
    }

    if (s.focusedId === prev.focusedId) return;
    if (s.focusedId && s.focusedId !== "home" && s.focusedId !== "team-chat") {
      const sp = resolveSpaceForToolId(s.focusedId);
      if (sp && CREATIVE_SPACES.has(sp)) {
        useDesk.getState().rememberSpaceTool(sp, s.focusedId);
      }
    }
    if (!s.focusedId || (prev.focusedId && s.focusedId !== pendingNavSubToolId)) {
      useRoute.setState({ sub: {} });
    }
    pendingNavSubToolId = "";
    setActiveTool(s.focusedId || "home");
    syncDeskUrl();
  });

  // 启动时 URL 带 ?tool=xxx：直接打开该工具窗口
  const rawInitial = useRoute.getState().toolId;
  const initialTool = ["codex-edit", "drama-roughcut"].includes(rawInitial) ? "huahua-edit" : rawInitial;
  if (useRoute.getState().form === "main" && (isCanvasTool(initialTool) || (initialTool === "home" && useRoute.getState().initialSpace === "create"))) {
    const sub = useRoute.getState().sub;
    useRoute.setState({ toolId: "home", sub: {} });
    syncUrl("home");
    queueMicrotask(() => openStandaloneCanvas({ sub }));
    return;
  }
  if (useRoute.getState().form === "main" && initialTool && initialTool !== "home") {
    useRoute.setState({ toolId: "home" });
    queueMicrotask(() => {
      if (initialTool === "admin-settings") showSettings("admin");
      else useWindows.getState().open(initialTool);
    });
  }
}
