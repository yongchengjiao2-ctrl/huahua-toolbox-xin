import { create } from "zustand";
import { effectiveUserId, useConn } from "@/core/conn";
import { setActiveTool, setMainNavHandler, syncUrl, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { useWindows } from "@/core/window";
import { resolveTools, TOOL_DEF_MAP, type ResolvedTool, type SpaceId } from "@/registry/tools";
import type { SettingsTab } from "@/modules/settings/SettingsCenter";

export type DeskView = "home" | "settings" | SpaceId;

/** 各创作板块默认直出的主力工具（若不在可用列表中自动回退该板块首个可见工具） */
export const DEFAULT_TOOL_BY_SPACE: Partial<Record<SpaceId, string>> = {
  data: "overseas-drama-ranking",
  create: "yingce-collab-canvas",
  script: "831-episode-download",
  aiedit: "codex-edit",
  post: "series-workflow",
  skills: "skill-hub",
  lounge: "entertainment-suite",
};

const CREATIVE_SPACES = new Set<SpaceId>(["data", "create", "script", "aiedit", "post", "skills", "lounge", "more"]);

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
          out[k as SpaceId] = v;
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

/** 桌面当前显示的视图：首页、设置界面 或 某个创作分类的板块总览 */
interface DeskStore {
  view: DeskView;
  settingsTab: SettingsTab;
  lastToolBySpace: Partial<Record<SpaceId, string>>;
  setView: (v: DeskView) => void;
  setSettingsTab: (t: SettingsTab) => void;
  rememberSpaceTool: (spaceId: SpaceId, toolId: string) => void;
  reloadLastTools: () => void;
}

const VALID: string[] = ["home", "settings", "data", "create", "script", "aiedit", "post", "skills", "lounge", "eco", "more"];

export const useDesk = create<DeskStore>((set, get) => ({
  view: (VALID.includes(useRoute.getState().initialSpace) ? useRoute.getState().initialSpace : "home") as DeskView,
  settingsTab: "general",
  lastToolBySpace: loadLastToolBySpace(),
  setView: (v) => {
    set({ view: v });
    syncDeskUrl();
  },
  setSettingsTab: (t) => set({ settingsTab: t }),
  rememberSpaceTool: (spaceId, toolId) => {
    if (!CREATIVE_SPACES.has(spaceId) || !toolId || toolId === "home") return;
    const def = TOOL_DEF_MAP.get(toolId);
    if (def?.hidden) return;
    if (get().lastToolBySpace[spaceId] === toolId) return;
    const next = { ...get().lastToolBySpace, [spaceId]: toolId };
    set({ lastToolBySpace: next });
    saveLastToolBySpace(next);
  },
  reloadLastTools: () => {
    set({ lastToolBySpace: loadLastToolBySpace() });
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

  if (spaceId === "lounge") {
    const ent = spaceTools.find((t) => t.id === "entertainment-suite");
    if (ent) return ent;
  }
  if (spaceId === "script") {
    const t831 = spaceTools.find((t) => t.id === "831-episode-download");
    if (t831) return t831;
  }

  const rememberedId = lastToolBySpace[spaceId];
  if (rememberedId) {
    const remembered = spaceTools.find((t) => t.id === rememberedId);
    if (remembered) return remembered;
  }

  const defaultId = DEFAULT_TOOL_BY_SPACE[spaceId];
  if (defaultId) {
    const defTool = spaceTools.find((t) => t.id === defaultId);
    if (defTool) return defTool;
  }

  return spaceTools.find((t) => t.id !== "team-chat") || spaceTools[0];
}

/** 进入某分类总览（或首页 / 设置）：休闲娱乐与 831 工具箱均直接打开主体界面，无需板块总览中间页 */
export function showDesk(view: DeskView) {
  if (view === "lounge") {
    useDesk.getState().setView("lounge");
    useWindows.getState().open("entertainment-suite");
    return;
  }
  if (view === "script") {
    useDesk.getState().setView("script");
    useWindows.getState().open("831-episode-download");
    return;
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
  if (spaceId === "lounge") {
    useDesk.getState().setView("lounge");
    useWindows.getState().open("entertainment-suite");
    return;
  }
  const tools = resolveTools(useSession.getState().tools);
  const target = getPreferredToolForSpace(spaceId, tools, useDesk.getState().lastToolBySpace);
  if (!target) {
    showDesk(spaceId);
    return;
  }
  useDesk.getState().setView(spaceId);
  useWindows.getState().open(target.id);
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
  setMainNavHandler((toolId, opts) => {
    pendingNavSubToolId = opts.sub ? toolId : "";
    if (toolId === "home") {
      useRoute.setState({ sub: {} });
      showDesk("home");
      return;
    }
    if (toolId === "admin-settings") {
      useRoute.setState({ sub: opts.sub || {} });
      showSettings("admin");
      return;
    }
    useWindows.getState().open(toolId);
  });
  // 激活工具变化 → 记录该板块上次使用工具，并同步激活路由与 URL
  useWindows.subscribe((s, prev) => {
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
  const initialTool = useRoute.getState().toolId;
  if (useRoute.getState().form === "main" && initialTool && initialTool !== "home") {
    useRoute.setState({ toolId: "home" });
    queueMicrotask(() => {
      if (initialTool === "admin-settings") showSettings("admin");
      else useWindows.getState().open(initialTool);
    });
  }
}
