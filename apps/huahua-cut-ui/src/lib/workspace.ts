import { create } from "zustand";
import { api } from "./api";
import { defaultLayout, fits, restore, step, type Drop, type Pane, type Side, type Split, type View } from "./layout";

/** 界面状态，存在剪辑引擎里（workspace.json）：换端口、清浏览器缓存后还在 */
export interface Workspace {
  layout?: Split;
  /** 计划面板浮在上面时的宽度（窗口较窄） */
  agentW?: number;
  /** 打开着的草稿和最近在剪的那一份 */
  tabs?: string[];
  last?: string;
  /** 重新打开软件时恢复全部标签；默认只恢复最近在剪的那一份 */
  restoreTabs?: boolean;
}

export const AGENT_DEFAULT = 462;
export const AGENT_MIN = 320;

let saved: Workspace = {};
let ready = false, timer = 0, dirty = false, warned = false;
let sending: Promise<unknown> = Promise.resolve();
let warn: (text: string) => void = () => undefined;

function flush() {
  window.clearTimeout(timer);
  if (!dirty) return;
  dirty = false;
  const now = saved;
  sending = sending.then(() => api.saveWorkspace(now)).catch(() => {
    if (!warned) warn("版面和标签没有保存，重新打开后会回到之前的样子");
    warned = true;
  });
}
/** 改一部分，稍等一下合并着写，依次写入，以最后一次为准 */
export function saveWorkspace(patch: Partial<Workspace>) {
  saved = { ...saved, ...patch };
  if (!ready) return; // 还没读到存的内容，不能拿空的盖掉
  dirty = true;
  window.clearTimeout(timer);
  timer = window.setTimeout(flush, 120);
}
window.addEventListener("pagehide", flush);

const old = (key: string) => Number(localStorage.getItem(key)) || undefined;
export function loadWorkspace(v: Workspace | undefined, onFail: (text: string) => void): Workspace {
  warn = onFail;
  // 界面刚打开、还没连上引擎时已经改过的，以改过的为准
  saved = { ...(v || {}), ...saved };
  ready = true;
  // 以前拖过的宽高沿用
  const tree = restore(saved.layout) ?? defaultLayout({ lib: old("cut-lib-w3"), tl: old("cut-tl-h2"), agent: old("cut-agent-w") });
  useLayout.setState({ tree, agentW: saved.agentW || old("cut-agent-w") || AGENT_DEFAULT, restoreTabs: !!saved.restoreTabs });
  return saved;
}

interface LayoutState {
  tree: Split;
  agentW: number;
  restoreTabs: boolean;
  /** 正在拖的版块。x、y 是鼠标位置；没有 drop 就是放回原位 */
  drag?: { pane: Pane; x: number; y: number; drop?: Drop; next?: Split; full?: boolean };
  menu?: { pane: Pane; x: number; y: number };
  /** 刚移动过的版块，闪一下边框 */
  flash?: { pane: Pane; at: number };
}
export const useLayout = create<LayoutState>(() => ({ tree: defaultLayout(), agentW: AGENT_DEFAULT, restoreTabs: false }));

/** 剪辑台现在多大、收起了哪些版块，由 Editor 更新；active 是最近点过的版块；fixed：手机宽度，版块位置固定 */
export const stage: { view: View; active?: Pane; fixed: boolean } = { view: { w: 1600, h: 946, ratio: 16 / 9 }, fixed: false };

/** save：拖分界线的过程中先不写，松手再写 */
export function setTree(tree: Split, save = true) {
  useLayout.setState({ tree });
  if (save) saveWorkspace({ layout: tree });
}
export function movedTo(tree: Split, pane: Pane) {
  setTree(tree);
  useLayout.setState({ flash: { pane, at: Date.now() } });
}
export function resetLayout() {
  useLayout.setState({ tree: defaultLayout(), agentW: AGENT_DEFAULT });
  for (const k of ["cut-lib-w3", "cut-tl-h2", "cut-agent-w"]) localStorage.removeItem(k);
  saveWorkspace({ layout: undefined, agentW: undefined });
}
export const setAgentW = (w: number) => {
  useLayout.setState({ agentW: w });
  saveWorkspace({ agentW: Math.round(w) });
};
export const setRestoreTabs = (v: boolean) => {
  useLayout.setState({ restoreTabs: v });
  saveWorkspace({ restoreTabs: v });
};
/** 键盘和菜单移动：能放得下才返回新的排法 */
export function stepTo(pane: Pane, side: Side): Split | "edge" | "full" {
  const next = step(useLayout.getState().tree, stage.view, pane, side);
  return !next ? "edge" : fits(next, stage.view) ? next : "full";
}
