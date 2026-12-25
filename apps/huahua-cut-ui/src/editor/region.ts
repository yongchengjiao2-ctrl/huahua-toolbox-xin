import type { Op, Project } from "@/lib/types";
import { timelineEnd, useCut, type Region } from "@/lib/store";
import { US } from "@/lib/util";
import { isCompound } from "@/lib/compound";
import { clipsAt } from "./ops";
import { openExport } from "./ExportModal";

// 选定区域：时间线上的入点、出点。只存在界面里，不写进草稿；出点这一刻不包含在内。

const frameOf = (us: number, fps: number) => Math.round((us * fps) / US);
export const snapFrame = (us: number, fps: number) => Math.round((frameOf(us, fps) * US) / fps);

/** 实际生效的区域：入点、出点都有才算；不到一帧算没有 */
export function regionOf(p: Project | undefined, r: Region | undefined): { startUs: number; endUs: number } | undefined {
  if (!p || r?.inUs === undefined || r.outUs === undefined) return undefined;
  const fps = p.fps || 30, startUs = Math.max(0, r.inUs), endUs = Math.min(timelineEnd(p), r.outUs);
  return frameOf(endUs, fps) > frameOf(startUs, fps) ? { startUs, endUs } : undefined;
}
/** 设过点没有：只有一个点，或者片子剪短后区域落空了，也要能看见、能取消 */
export const hasMarks = (r: Region | undefined) => r?.inUs !== undefined || r?.outUs !== undefined;

/** 0:03.5 */
export const stamp = (us: number) => {
  const t = Math.round(us / (US / 10));
  return `${Math.floor(t / 600)}:${String(Math.floor(t / 10) % 60).padStart(2, "0")}.${t % 10}`;
};

const here = () => {
  const s = useCut.getState(), p = s.project!;
  return { s, p, r: s.regions[p.id] || {}, set: (r?: Region) => s.setRegion(p.id, r) };
};

/** 设入点；落在原来的出点之后时，出点作废。在同一位置再按一次就取消（右键指定位置时只设不取消） */
/** 选定区域是给导出用的，在复合片段里面没有 */
const nested = () => {
  if (!useCut.getState().inside.length) return false;
  useCut.getState().toast("选定区域在主时间线上设", "info");
  return true;
};

export function markIn(atUs?: number) {
  if (nested()) return;
  const { s, p, r, set } = here();
  const at = snapFrame(atUs ?? s.playheadUs, p.fps || 30);
  if (atUs === undefined && r.inUs === at) return set({ outUs: r.outUs });
  if (at >= timelineEnd(p)) return s.toast("已经在片尾，入点要往前放", "info");
  set({ inUs: at, outUs: r.outUs !== undefined && r.outUs > at ? r.outUs : undefined });
}

export function markOut(atUs?: number) {
  if (nested()) return;
  const { s, p, r, set } = here();
  const at = Math.min(timelineEnd(p), snapFrame(atUs ?? s.playheadUs, p.fps || 30));
  if (atUs === undefined && r.outUs === at) return set({ inUs: r.inUs });
  if (at <= 0) return s.toast("已经在片头，出点要往后放", "info");
  set({ inUs: r.inUs !== undefined && r.inUs < at ? r.inUs : undefined, outUs: at });
}

export const clearRegion = () => here().set(undefined);

/** 把这些片段从头到尾设为区域 */
export function regionFrom(ids: string[]) {
  if (nested()) return false;
  const { s, p, set } = here();
  const list = clipsAt(p).filter((c) => ids.includes(c.id));
  if (!list.length) { s.toast("先选中片段，再设为区域", "info"); return false; }
  set({ inUs: Math.min(...list.map((c) => c.startUs)), outUs: Math.max(...list.map((c) => c.startUs + c.durationUs)) });
  return true;
}

// 区域和选中的片段，哪个是后来弄的：Esc 先取消后来的那个
let regionLast = false;
useCut.subscribe((s, old) => {
  if (s.regions !== old.regions) regionLast = true;
  else if (s.selection !== old.selection && s.selection.length) regionLast = false;
});
/** Esc 一次退一步：选定区域或选中的片段（后弄的先取消），都没有时回到选择工具。deselect 为假时不动选中的片段 */
export function escapeStep(deselect = true) {
  const { s, r } = here(), marks = hasMarks(r), picked = deselect && s.selection.length > 0;
  if (marks && (regionLast || !picked)) clearRegion();
  else if (picked) s.select([]);
  else if (s.tool !== "select") s.setTool("select");
}

export function exportRegionOf(ids: string[]) {
  if (regionFrom(ids)) openExport();
}

// ---------- 对选中的多段一起做 ----------

/** 复制一份放在后面：几段时整组复制，保持先后和间隔 */
export function duplicateOps(p: Project, ids: string[]): Op[] {
  const list = clipsAt(p).filter((c) => ids.includes(c.id));
  if (!list.length) return [];
  if (list.length === 1) return [{ type: "duplicate_clip", args: { clipId: list[0].id } }];
  return [{ type: "paste_clips", args: { clipIds: list.map((c) => c.id), atUs: Math.max(...list.map((c) => c.startUs + c.durationUs)) } }];
}

/** 定格：播放头下选中的每一段；播放头不在它们上面时，只定格 fallback 那一段的中间 */
export function freezeOps(p: Project, ids: string[], at: number, fallback?: string): Op[] {
  const list = clipsAt(p).filter((c) => ids.includes(c.id) && (c.mediaId || isCompound(c)) && c.kind !== "audio");
  const under = list.filter((c) => at > c.startUs && at < c.startUs + c.durationUs);
  const todo = under.length ? under : list.filter((c) => c.id === (fallback ?? (list.length === 1 ? list[0].id : "")));
  return todo.map((c) => ({ type: "freeze_frame", args: { clipId: c.id, atUs: at } }));
}

/** 倒放：全都已经倒放时一起取消，否则一起倒放 */
export function reverseOps(p: Project, ids: string[]): Op[] {
  const list = clipsAt(p).filter((c) => ids.includes(c.id) && (c.kind === "video" || c.kind === "audio" || c.kind === "compound"));
  const reversed = !list.every((c) => c.reversed);
  return list.filter((c) => !!c.reversed !== reversed).map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: { reversed } } }));
}

/** 分离原声：几段或整条轨道，一步撤销；跳过了哪些由引擎说明 */
export function detach(args: { clipIds: string[] } | { trackId: string }) {
  const s = useCut.getState();
  void s.apply([{ type: "detach_audio", args }], "分离原声", (r) => s.toast(r[0]?.info || "已分离原声", "ok"));
}
