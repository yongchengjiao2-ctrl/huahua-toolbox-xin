import { createContext, useContext } from "react";
import { create } from "zustand";

/**
 * 窗口管理器：每个工具在工作区内以「可自由拖动 / 缩放 / 最小化 / 最大化」的窗口打开。
 * 拖动与缩放时直接操作 DOM transform（不触发 React 重渲染），松手时才写回 store，保证不卡顿。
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

function topVisible(wins: WinState[]): string | null {
  const vis = wins.filter((w) => w.mode !== "min").sort((a, b) => b.z - a.z);
  return vis.length ? vis[0].id : null;
}

export const useWindows = create<WinStore>((set, get) => ({
  wins: [],
  focusedId: null,
  zTop: 10,
  desk: { width: 1200, height: 760 },
  setDesk: (r) =>
    set((s) => {
      if (r.width <= 0 || r.height <= 0) return { desk: r };
      const usableH = Math.max(MIN_H, r.height - 64);
      const maxW = Math.max(MIN_W, r.width - 16);
      let changed = false;
      const wins = s.wins.map((w) => {
        if (w.mode !== "normal") return w;
        const nw = Math.min(w.w, maxW);
        const nh = Math.min(w.h, usableH);
        const nx = Math.max(8, Math.min(w.x, Math.max(8, r.width - nw - 8)));
        const ny = Math.max(8, Math.min(w.y, Math.max(8, usableH - nh)));
        if (nw !== w.w || nh !== w.h || nx !== w.x || ny !== w.y) {
          changed = true;
          return { ...w, x: nx, y: ny, w: nw, h: nh };
        }
        return w;
      });
      return changed ? { desk: r, wins } : { desk: r };
    }),

  open: (id, opts = {}) => {
    const s = get();
    const ex = s.wins.find((w) => w.id === id);
    const z = s.zTop + 1;
    if (ex) {
      set({
        wins: s.wins.map((w) => (w.id === id ? { ...w, z, mode: w.mode === "min" ? w.prevMode : opts.mode && opts.mode !== "min" ? opts.mode : w.mode } : w)),
        focusedId: id,
        zTop: z,
      });
      return;
    }
    const { width, height } = s.desk;
    const dockReserve = 64;
    const usableH = Math.max(MIN_H, height - dockReserve);
    const w = Math.max(MIN_W, Math.min(1160, Math.round(width * 0.86)));
    const h = Math.max(MIN_H, Math.min(780, Math.round(usableH * 0.92)));
    const n = s.wins.filter((x) => x.mode !== "min").length % 6;
    const x = Math.max(8, Math.min(width - w - 8, Math.round((width - w) / 2) - 40 + n * 26));
    const y = Math.max(8, Math.min(usableH - h, Math.round((usableH - h) / 2) - 16 + n * 22));
    const mode: Exclude<WinMode, "min"> = opts.mode === "max" ? "max" : "normal";
    set({
      wins: [...s.wins, { id, x, y, w, h, z, mode, prevMode: mode, openedAt: Date.now() }],
      focusedId: id,
      zTop: z,
    });
  },

  close: (id) => {
    const wins = get().wins.filter((w) => w.id !== id);
    set({ wins, focusedId: get().focusedId === id ? topVisible(wins) : get().focusedId });
  },

  focus: (id) => {
    const s = get();
    if (s.focusedId === id) {
      const w = s.wins.find((x) => x.id === id);
      if (w && w.z === s.zTop) return;
    }
    const z = s.zTop + 1;
    set({ wins: s.wins.map((w) => (w.id === id ? { ...w, z, mode: w.mode === "min" ? w.prevMode : w.mode } : w)), focusedId: id, zTop: z });
  },

  minimize: (id) => {
    const wins = get().wins.map((w) => (w.id === id ? { ...w, prevMode: w.mode === "min" ? w.prevMode : w.mode, mode: "min" as WinMode } : w));
    set({ wins, focusedId: get().focusedId === id ? topVisible(wins) : get().focusedId });
  },

  toggleMax: (id) => {
    const s = get();
    const z = s.zTop + 1;
    set({
      wins: s.wins.map((w) => (w.id === id ? { ...w, z, mode: w.mode === "max" ? "normal" : "max", prevMode: w.mode === "max" ? "normal" : "max" } : w)),
      focusedId: id,
      zTop: z,
    });
  },

  restore: (id) => get().focus(id),

  setRect: (id, r) => set({ wins: get().wins.map((w) => (w.id === id ? { ...w, ...r } : w)) }),

  minimizeAll: () =>
    set({
      wins: get().wins.map((w) => (w.mode === "min" ? w : { ...w, prevMode: w.mode as Exclude<WinMode, "min">, mode: "min" })),
      focusedId: null,
    }),

  closeAll: () => set({ wins: [], focusedId: null }),
}));

/* ------------------------------------------------------------------ Context（工具页内部使用） */
export interface WindowCtx {
  id: string;
  /** 窗口标题栏右侧的操作区（PageActions 渲染目标） */
  actionsHost: HTMLElement | null;
}
export const WindowContext = createContext<WindowCtx | null>(null);

/** 当前组件所在窗口的信息（独立窗口模式下返回 null） */
export function useWindowCtx(): WindowCtx | null {
  return useContext(WindowContext);
}

/**
 * 当前工具窗口是否处于激活（最前）状态。
 * 键盘快捷键（Ctrl+Z、空格平移、游戏方向键等）只应在激活窗口中响应：
 *   const active = useIsActiveWindow();  useEffect(() => { if (!active) return; ...注册监听... }, [active]);
 * 独立窗口模式（?detached=1）或非窗口环境下恒为 true。
 */
export function useIsActiveWindow(): boolean {
  const ctx = useContext(WindowContext);
  const focused = useWindows((s) => s.focusedId);
  if (!ctx) return true;
  return focused === ctx.id;
}
