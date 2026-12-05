import { create } from "zustand";
import { setActiveTool, setMainNavHandler, syncUrl, useRoute } from "@/core/router";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import type { SettingsTab } from "@/modules/settings/SettingsCenter";

export type DeskView = "home" | "settings" | SpaceId;

/** 桌面当前显示的视图：首页、设置界面 或 某个创作分类的工具启动台 */
interface DeskStore {
  view: DeskView;
  settingsTab: SettingsTab;
  setView: (v: DeskView) => void;
  setSettingsTab: (t: SettingsTab) => void;
}

const VALID: string[] = ["home", "settings", "core", "edit", "script", "create", "eco", "more"];

export const useDesk = create<DeskStore>((set) => ({
  view: (VALID.includes(useRoute.getState().initialSpace) ? useRoute.getState().initialSpace : "home") as DeskView,
  settingsTab: "general",
  setView: (v) => {
    set({ view: v });
    syncDeskUrl();
  },
  setSettingsTab: (t) => set({ settingsTab: t }),
}));

function syncDeskUrl() {
  const { focusedId } = useWindows.getState();
  const view = useDesk.getState().view;
  syncUrl(focusedId || "home", focusedId ? useRoute.getState().sub : {}, !focusedId && view !== "home" ? { space: view } : {});
}

/** 进入某分类（或首页 / 设置）：最小化所有窗口，露出桌面 */
export function showDesk(view: DeskView) {
  useWindows.getState().minimizeAll();
  useDesk.getState().setView(view);
}

/** 直接打开主流设置界面并定位到指定分组 */
export function showSettings(tab: SettingsTab = "general") {
  useDesk.getState().setSettingsTab(tab);
  showDesk("settings");
}

let installed = false;
/** 安装主工作台导航行为（App 启动时调用一次） */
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
  // 激活窗口变化 → 同步激活工具与 URL
  useWindows.subscribe((s, prev) => {
    if (s.focusedId === prev.focusedId) return;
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
