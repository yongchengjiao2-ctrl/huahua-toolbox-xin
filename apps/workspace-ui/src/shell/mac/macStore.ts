import { useMemo } from "react";
import { create } from "zustand";
import { House } from "lucide-react";
import { useWindows } from "@/core/window";
import { SPACES, type SpaceDef, type SpaceId } from "@/registry/tools";
import { openSpaceDirect, showDesk, useDesk } from "../deskStore";
import { useTools } from "../useTools";

/** 外壳风格：mac = 苹果式菜单栏 + 程序坞 + 调度中心；classic = 旧版左侧栏 */
export type ShellStyle = "mac" | "classic";

const LS_STYLE = "huahua_shell_style_v2";
// 6.9.6：程序坞默认常驻（自动向下隐藏），键名升级让老用户也默认开启
const LS_DOCK_AUTOHIDE = "huahua_dock_autohide_v2";
const LS_SHOW_DOCK = "huahua_show_dock_v2";
const LS_DOCK_RECENT = "huahua_dock_recent_v1";
const DOCK_RECENT_MAX = 12;

function readRecent(): string[] {
  try {
    const raw = JSON.parse(localStorage.getItem(LS_DOCK_RECENT) || "[]");
    return Array.isArray(raw) ? raw.filter((x) => typeof x === "string").slice(0, DOCK_RECENT_MAX) : [];
  } catch {
    return [];
  }
}

function readLs(key: string, fallback: string) {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
}
function writeLs(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* ignore */
  }
}

interface MacStore {
  shellStyle: ShellStyle;
  dockAutoHide: boolean;
  showDock: boolean;
  setShowDock: (v: boolean) => void;
  /** 用过的工具（最近使用在前），程序坞据此展示，可随时再次打开 */
  dockRecent: string[];
  touchDockRecent: (id: string) => void;
  removeDockRecent: (id: string) => void;
  missionOpen: boolean;
  launchpadOpen: boolean;
  setShellStyle: (s: ShellStyle) => void;
  setDockAutoHide: (v: boolean) => void;
  openMission: (v?: boolean) => void;
  openLaunchpad: (v?: boolean) => void;
}

function applyShellAttr(style: ShellStyle) {
  try {
    document.documentElement.dataset.shell = style;
  } catch {
    /* ignore */
  }
}
applyShellAttr(readLs(LS_STYLE, "mac") === "classic" ? "classic" : "mac");

export const useMac = create<MacStore>((set, get) => ({
  shellStyle: readLs(LS_STYLE, "mac") === "classic" ? "classic" : "mac",
  dockAutoHide: readLs(LS_DOCK_AUTOHIDE, "1") === "1",
  showDock: readLs(LS_SHOW_DOCK, "1") === "1",
  dockRecent: readRecent(),
  touchDockRecent: (id) => {
    if (!id || id === "home") return;
    const cur = get().dockRecent;
    if (cur[0] === id) return;
    const next = [id, ...cur.filter((x) => x !== id)].slice(0, DOCK_RECENT_MAX);
    writeLs(LS_DOCK_RECENT, JSON.stringify(next));
    set({ dockRecent: next });
  },
  removeDockRecent: (id) => {
    const next = get().dockRecent.filter((x) => x !== id);
    writeLs(LS_DOCK_RECENT, JSON.stringify(next));
    set({ dockRecent: next });
  },
  setShowDock: (v) => {
    writeLs(LS_SHOW_DOCK, v ? "1" : "0");
    set({ showDock: v });
    window.dispatchEvent(new Event("resize"));
  },
  missionOpen: false,
  launchpadOpen: false,
  setShellStyle: (s) => {
    writeLs(LS_STYLE, s);
    applyShellAttr(s);
    set({ shellStyle: s, missionOpen: false, launchpadOpen: false });
    window.dispatchEvent(new Event("resize"));
  },
  setDockAutoHide: (v) => {
    writeLs(LS_DOCK_AUTOHIDE, v ? "1" : "0");
    set({ dockAutoHide: v });
    window.dispatchEvent(new Event("resize"));
  },
  openMission: (v) => set({ missionOpen: v ?? !get().missionOpen, launchpadOpen: false }),
  openLaunchpad: (v) => set({ launchpadOpen: v ?? !get().launchpadOpen, missionOpen: false }),
}));

/** 程序坞 / 调度中心中出现的「空间」顺序：首页 + 各创作工作流板块 */
export const MAC_SPACES: SpaceDef[] = (() => {
  const home: SpaceDef = SPACES.find((s) => s.id === "home") || {
    id: "home",
    name: "工作台",
    eyebrow: "HOME",
    desc: "今日概览、核心创作流水线与备忘录。",
    color: "#FFB020",
    color2: "#FF7B3D",
    icon: House,
    inSidebar: true,
  };
  const rest = SPACES.filter((s) => s.id !== "home" && s.id !== "more" && s.id !== "eco" && s.inSidebar);
  return [home, ...rest];
})();

export const MAC_SPACE_INDEX = new Map<string, number>(MAC_SPACES.map((s, i) => [s.id, i]));

/** 进入某个空间（复用原有板块直出逻辑） */
export function goSpace(id: SpaceId) {
  if (id === "home") showDesk("home");
  else openSpaceDirect(id);
}

/** 当前所在空间：聚焦工具所属板块，否则取桌面视图 */
export function useCurrentSpaceId(): SpaceId | "settings" | "all" {
  const tools = useTools();
  const focusedId = useWindows((s) => s.focusedId);
  const view = useDesk((s) => s.view);
  return useMemo(() => {
    if (focusedId) {
      const t = tools.find((x) => x.id === focusedId);
      if (t) return t.space;
    }
    return view;
  }, [focusedId, tools, view]);
}

/** 相邻空间切换（dir = 1 下一个，-1 上一个），循环到头时停住 */
export function stepSpace(current: SpaceId | "settings" | "all", dir: 1 | -1) {
  const idx = current === "settings" || current === "all" ? -1 : MAC_SPACE_INDEX.get(current) ?? -1;
  const next = idx < 0 ? (dir > 0 ? 0 : MAC_SPACES.length - 1) : idx + dir;
  if (next < 0 || next >= MAC_SPACES.length) return false;
  goSpace(MAC_SPACES[next].id);
  return true;
}

/** 当前保活运行中的工具窗口 id（含最小化到后台的），按打开先后排序 */
export function useRunningIds(): string[] {
  const wins = useWindows((s) => s.wins);
  return useMemo(
    () => [...wins].sort((a, b) => a.openedAt - b.openedAt).map((w) => w.id).filter((id) => id !== "home"),
    [wins]
  );
}
