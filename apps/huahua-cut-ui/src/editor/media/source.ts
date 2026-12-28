// 素材预览开着没有、在看哪个。单击素材卡打开；双击是「接到片尾」，不能先闪一下预览，所以单击要等一小会儿。
import { create } from "zustand";
import { useCut } from "@/lib/store";
import { endTrial } from "../trial";

export interface Source { id: string; /** 每次打开都不同：再点一次同一个素材就从头放 */ run: number }
export const useSource = create<{ open?: Source }>(() => ({}));

const DOUBLE_MS = 240;
/** 系统的双击间隔可以调到半秒以上：第二下来晚了、预览已经开了，就收回去 */
const SLOW_DOUBLE_MS = 900;
let timer = 0, openedAt = 0;

export function openSource(id: string) {
  clearTimeout(timer);
  const s = useCut.getState();
  if (!s.project?.media.some((m) => m.id === id)) return;
  endTrial();
  s.setPlaying(false); // 成片先停下，两边不会一起出声
  openedAt = performance.now();
  useSource.setState((x) => ({ open: { id, run: (x.open?.run || 0) + 1 } }));
}
export function closeSource() {
  clearTimeout(timer);
  if (useSource.getState().open) useSource.setState({ open: undefined });
}
/** 单击素材卡 */
export function clickSource(id: string) {
  clearTimeout(timer);
  timer = window.setTimeout(() => { const s = useCut.getState(); if (s.view === "editor" && s.leftTab === "media" && s.mediaSel.length === 1 && s.mediaSel[0] === id) openSource(id); }, DOUBLE_MS);
}
/** 这一下其实是双击、拖动或多选 */
export function notClick() {
  clearTimeout(timer);
  if (performance.now() - openedAt < SLOW_DOUBLE_MS) closeSource();
}

/** 点时间线退出预览的那一下：只是回到成片，点在空白处不挪播放头 */
let leaving = false;
export const leftSource = () => leaving;
export function leaveByTimeline() {
  leaving = true;
  const off = () => { window.removeEventListener("pointerup", off, true); window.removeEventListener("pointercancel", off, true); setTimeout(() => { leaving = false; }); }; // 时间线处理完这一下再清
  window.addEventListener("pointerup", off, true);
  window.addEventListener("pointercancel", off, true);
  closeSource();
}
