import { create } from "zustand";
import { effectiveUserId } from "@/core/conn";
import { setActiveTool, setMainNavHandler, syncUrl, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { useWindows } from "@/core/window";
import { resolveTools, TOOL_DEF_MAP, type ResolvedTool, type SpaceId } from "@/registry/tools";
import type { SettingsTab } from "@/modules/settings/SettingsCenter";

export type DeskView = "home" | "settings" | SpaceId;

/** 六大板块默认直出的主力工具 */
export const DEFAULT_TOOL_BY_SPACE: Partial<Record<SpaceId, string>> = {
  data: "home",
  create: "yingce-collab-canvas",
  a831: "831-episode-download",
  assets: "skill-hub",
  episode: "series-workflow",
  lounge: "entertainment-suite",
};

const CREATIVE_SPACES = new Set<SpaceId>(["data", "create", "a831", "assets", "episode", "lounge", "more"]);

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
        if (CREATIVE_SPACES.has(k as SpaceId) && typeof v === "string" && v) {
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

interface DeskStore {
  view: DeskView;
  settingsTab: SettingsTab;
  lastToolBySpace: Partial<Record<SpaceId, string>>;
  setView: (v: DeskView) => void;
  setSettingsTab: (t: SettingsTab) => void;
  rememberSpaceTool: (spaceId: SpaceId, toolId: string) => void;
  reloadLastTools: () => void;
}

const VALID: string[] = ["home", "settings", "data", "create", "a831", "assets", "episode", "lounge", "eco", "more"];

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
    if (!CREATIVE_SPACES.has(spaceId) || !toolId) return;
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

export function getPreferredToolForSpace(
  spaceId: SpaceId,
  tools: ResolvedTool[],
  lastToolBySpace: Partial<Record<SpaceId, string>>
): ResolvedTool | undefined {
  const spaceTools = tools.filter((t) => t.space === spaceId);
  if (spaceTools.length === 0) return undefined;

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

/** 切回桌面主页/设置/分类总览 */
export function showDesk(view: DeskView) {
  useWindows.getState().minimizeAll();
  if (view === "home" || view === "data") {
    useDesk.getState().rememberSpaceTool("data", "home");
    useDesk.getState().setView("home");
    return;
  }
  useDesk.getState().setView(view);
}

/** 点击左侧板块直接切入该板块最近使用或主力工具 */
export function openSpaceDirect(spaceId: SpaceId) {
  if (spaceId === "eco") {
    showSettings("general");
    return;
  }
  const tools = resolveTools(useSession.getState().tools);
  const target = getPreferredToolForSpace(spaceId, tools, useDesk.getState().lastToolBySpace);
  if (!target || target.id === "home") {
    showDesk(spaceId === "data" ? "home" : spaceId);
    return;
  }
  useDesk.getState().setView(spaceId);
  useWindows.getState().open(target.id);
}

/** 打开设置中心指定分组 */
export function showSettings(tab: SettingsTab = "general") {
  useDesk.getState().setSettingsTab(tab);
  useWindows.getState().minimizeAll();
  useDesk.getState().setView("settings");
}

function resolveSpaceForToolId(toolId: string): SpaceId | null {
  const def = TOOL_DEF_MAP.get(toolId);
  if (def) return def.space;
  const catalog = useSession.getState().tools;
  if (catalog.some((t) => t.id === toolId)) return "more";
  return null;
}

let installed = false;
export function installWindowNavigation() {
  if (installed) return;
  installed = true;
  setMainNavHandler((toolId) => {
    if (toolId === "home") {
      showDesk("home");
      return;
    }
    if (toolId === "admin-settings") {
      showSettings("admin");
      return;
    }
    useWindows.getState().open(toolId);
  });
  useWindows.subscribe((s, prev) => {
    if (s.focusedId === prev.focusedId) return;
    if (s.focusedId && s.focusedId !== "home") {
      const sp = resolveSpaceForToolId(s.focusedId);
      if (sp && CREATIVE_SPACES.has(sp)) {
        useDesk.getState().rememberSpaceTool(sp, s.focusedId);
      }
    }
    setActiveTool(s.focusedId || "home");
    syncDeskUrl();
  });
  const initialTool = useRoute.getState().toolId;
  if (useRoute.getState().form === "main" && initialTool && initialTool !== "home") {
    useRoute.setState({ toolId: "home" });
    queueMicrotask(() => {
      if (initialTool === "admin-settings") showSettings("admin");
      else useWindows.getState().open(initialTool);
    });
  }
}
