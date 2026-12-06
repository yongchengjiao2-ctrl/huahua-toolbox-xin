import { createContext, useContext } from "react";
import { create } from "zustand";

/**
 * 全铺单焦点工作区标签管理器：
 * - 工具打开即 100% 铺满主工作区（彻底去除小浮框缩水与底部 Dock 占位）；
 * - 支持多标签保活切换（非激活标签隐藏保活，顶栏标签条一键切回或关闭）；
 * - 完整保持既有 useWindows / WindowContext / useWindowCtx / useIsActiveWindow 导出签名零破坏。
 */
export type WinMode = "normal" | "max" | "min";

export interface WinState {
  id: string; // = toolId
  x: number;
  y: number;
  w: number;
  h: number;
  z: number;
  mode: WinMode;
  /** 最小化前的模式，用于还原 */
  prevMode: Exclude<WinMode, "min">;
  openedAt: number;
}

export interface DeskRect {
  width: number;
  height: number;
}

interface WinStore {
  wins: WinState[];
  focusedId: string | null;
  zTop: number;
  desk: DeskRect;
  setDesk: (r: DeskRect) => void;
  open: (id: string, opts?: { mode?: WinMode }) => void;
  close: (id: string) => void;
  focus: (id: string) => void;
  minimize: (id: string) => void;
  toggleMax: (id: string) => void;
  restore: (id: string) => void;
  setRect: (id: string, r: Partial<Pick<WinState, "x" | "y" | "w" | "h">>) => void;
  minimizeAll: () => void;
  closeAll: () => void;
}

const MIN_W = 420;
const MIN_H = 340;
export const WIN_MIN = { w: MIN_W, h: MIN_H };

function nextActiveTab(wins: WinState[]): string | null {
  if (!wins.length) return null;
  const visible = wins.filter((w) => w.mode !== "min").sort((a, b) => b.z - a.z);
  if (visible.length) return visible[0].id;
  return null;
}

export const useWindows = create<WinStore>((set, get) => ({
  wins: [],
  focusedId: null,
  zTop: 10,
  desk: { width: 1280, height: 800 },

  setDesk: (r) =>
    set((s) => {
      if (r.width <= 0 || r.height <= 0) return { desk: r };
      let changed = false;
      const wins = s.wins.map((w) => {
        if (w.x !== 0 || w.y !== 0 || w.w !== r.width || w.h !== r.height) {
          changed = true;
          return { ...w, x: 0, y: 0, w: r.width, h: r.height };
        }
        return w;
      });
      return changed ? { desk: r, wins } : { desk: r };
    }),

  open: (id) => {
    const s = get();
    const z = s.zTop + 1;
    const { width, height } = s.desk;
    const ex = s.wins.find((w) => w.id === id);
    if (ex) {
      set({
        wins: s.wins.map((w) =>
          w.id === id ? { ...w, x: 0, y: 0, w: width, h: height, z, mode: "max", prevMode: "max" } : w
        ),
        focusedId: id,
        zTop: z,
      });
      return;
    }
    set({
      wins: [
        ...s.wins,
        {
          id,
          x: 0,
          y: 0,
          w: width,
          h: height,
          z,
          mode: "max",
          prevMode: "max",
          openedAt: Date.now(),
        },
      ],
      focusedId: id,
      zTop: z,
    });
  },

  close: (id) => {
    const s = get();
    const wins = s.wins.filter((w) => w.id !== id);
    const nextFocused = s.focusedId === id ? nextActiveTab(wins) : s.focusedId;
    set({ wins, focusedId: nextFocused });
  },

  focus: (id) => {
    const s = get();
    const ex = s.wins.find((x) => x.id === id);
    if (!ex) {
      get().open(id);
      return;
    }
    if (s.focusedId === id && ex.mode === "max" && ex.z === s.zTop) return;
    const z = s.zTop + 1;
    set({
      wins: s.wins.map((w) =>
        w.id === id
          ? { ...w, x: 0, y: 0, w: s.desk.width, h: s.desk.height, z, mode: "max", prevMode: "max" }
          : w
      ),
      focusedId: id,
      zTop: z,
    });
  },

  minimize: (id) => {
    const s = get();
    const wins = s.wins.map((w) =>
      w.id === id ? { ...w, prevMode: "max" as const, mode: "min" as WinMode } : w
    );
    set({ wins, focusedId: s.focusedId === id ? nextActiveTab(wins) : s.focusedId });
  },

  toggleMax: (id) => {
    // 全铺直出模式下始终保持 100% 全铺，调用 toggleMax 直接聚焦该工具
    get().focus(id);
  },

  restore: (id) => get().focus(id),

  setRect: (id, r) => set({ wins: get().wins.map((w) => (w.id === id ? { ...w, ...r } : w)) }),

  minimizeAll: () =>
    set({
      wins: get().wins.map((w) => (w.mode === "min" ? w : { ...w, prevMode: "max", mode: "min" })),
      focusedId: null,
    }),

  closeAll: () => set({ wins: [], focusedId: null }),
}));

/* ------------------------------------------------------------------ Context（工具页内部使用） */
export interface WindowCtx {
  id: string;
  /** 顶栏或窗口标题栏右侧的操作区（PageActions 渲染目标） */
  actionsHost: HTMLElement | null;
}
export const WindowContext = createContext<WindowCtx | null>(null);

/** 当前组件所在窗口的信息（独立窗口模式下返回 null） */
export function useWindowCtx(): WindowCtx | null {
  return useContext(WindowContext);
}

/**
 * 当前工具是否处于激活（前台可见）状态。
 * 键盘快捷键（Ctrl+Z、空格平移、游戏方向键等）只应在激活工具中响应：
 *   const active = useIsActiveWindow();  useEffect(() => { if (!active) return; ...注册监听... }, [active]);
 * 独立窗口模式（?detached=1）或非标签环境下恒为 true。
 */
export function useIsActiveWindow(): boolean {
  const ctx = useContext(WindowContext);
  const focused = useWindows((s) => s.focusedId);
  if (!ctx) return true;
  return focused === ctx.id;
}
