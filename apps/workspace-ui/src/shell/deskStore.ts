import { create } from "zustand";
import { effectiveUserId, useConn } from "@/core/conn";
import { isInDesktopShell, openCodexEditStandalone } from "@/core/desktop";
import { setActiveTool, setMainNavHandler, syncUrl, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { useWindows } from "@/core/window";
import { resolveTools, TOOL_DEF_MAP, type ResolvedTool, type SpaceId } from "@/registry/tools";
import type { SettingsTab } from "@/modules/settings/SettingsCenter";
import { toast } from "@/ui";

export type DeskView = "home" | "settings" | SpaceId;

/** 各创作板块默认直出的主力工具（若不在可用列表中自动回退该板块首个可见工具） */
export const DEFAULT_TOOL_BY_SPACE: Partial<Record<SpaceId, string>> = {
  data: "overseas-drama-ranking",
  create: "yingce-collab-canvas",
  aiedit: "huahua-edit",
  post: "series-workflow",
  skills: "skill-hub",
  lounge: "entertainment-suite",
  script: "831-episode-download",
};

const CREATIVE_SPACES = new Set<SpaceId>(["data", "create", "script", "aiedit", "post", "skills", "lounge", "more"]);

/** 桌面客户端内点击「花花剪辑」直接弹出独立任务栏窗口，不内置遮挡主工作台 */
export function launchHuahuaEditIfDesktop(): boolean {
  if (!isInDesktopShell()) return false;
  openCodexEditStandalone();
  toast.success("已打开独立「花花剪辑」软件窗口（可在底部任务栏切换）");
  return true;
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
          if (!def?.hidden) {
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

/** 进入某分类总览（或首页 / 设置）：单工具板块（花花画布 / 资产与 Skill / 831 工具箱）与休闲娱乐均直出主体界面 */
export function showDesk(view: DeskView) {
  if (view === "create") {
    useDesk.getState().setView("create");
    useWindows.getState().open("yingce-collab-canvas");
    return;
  }
  if (view === "skills") {
    useDesk.getState().setView("skills");
    useWindows.getState().open("skill-hub");
    return;
  }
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
  if (spaceId === "create" || spaceId === "skills" || spaceId === "lounge" || spaceId === "script") {
    showDesk(spaceId);
    return;
  }
  const tools = resolveTools(useSession.getState().tools);
  const target = getPreferredToolForSpace(spaceId, tools, useDesk.getState().lastToolBySpace);
  if (!target) {
    showDesk(spaceId);
    return;
  }
  if ((target.id === "huahua-edit" || target.id === "codex-edit") && isInDesktopShell()) {
    launchHuahuaEditIfDesktop();
    // 主窗体不嵌入遮挡，直接切到花花剪辑配套步骤（如封面生成）以便随时配合使用
    const companion = tools.find((t) => t.space === "aiedit" && !t.hidden && t.id !== "huahua-edit");
    if (companion) {
      useDesk.getState().setView("aiedit");
      useWindows.getState().open(companion.id);
    } else {
      showDesk("aiedit");
    }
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
    const normalizedId = toolId === "codex-edit" ? "huahua-edit" : toolId;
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
    if (normalizedId === "huahua-edit" && launchHuahuaEditIfDesktop()) {
      return;
    }
    useWindows.getState().open(normalizedId);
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
  const rawInitial = useRoute.getState().toolId;
  const initialTool = rawInitial === "codex-edit" ? "huahua-edit" : rawInitial;
  if (useRoute.getState().form === "main" && initialTool && initialTool !== "home") {
    useRoute.setState({ toolId: "home" });
    queueMicrotask(() => {
      if (initialTool === "admin-settings") showSettings("admin");
      else if (initialTool === "huahua-edit" && launchHuahuaEditIfDesktop()) return;
      else useWindows.getState().open(initialTool);
    });
  }
}
