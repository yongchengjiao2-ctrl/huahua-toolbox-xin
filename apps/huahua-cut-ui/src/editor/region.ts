import type { Op, Project } from "@/lib/types";
import { timelineEnd, useCut, type Region } from "@/lib/store";
import { US } from "@/lib/util";
import { clipsAt } from "./ops";
import { openExport } from "./ExportModal";

// 选定区域：时间线上的入点、出点。只存在界面里，不写进草稿；出点这一刻不包含在内。

const frameOf = (us: number, fps: number) => Math.round((us * fps) / US);
export const snapFrame = (us: number, fps: number) => Math.round((frameOf(us, fps) * US) / fps);

/** 实际生效的区域：只设了一个点时，另一头是片头或片尾；不到一帧算没有 */
export function regionOf(p: Project | undefined, r: Region | undefined): { startUs: number; endUs: number } | undefined {
  if (!p || !r || (r.inUs === undefined && r.outUs === undefined)) return undefined;
  const end = timelineEnd(p), fps = p.fps || 30;
  const startUs = Math.max(0, r.inUs ?? 0), endUs = Math.min(end, r.outUs ?? end);
  return frameOf(endUs, fps) > frameOf(startUs, fps) ? { startUs, endUs } : undefined;
}

/** 0:03.5 */
export const stamp = (us: number) => {
  const t = Math.round(us / (US / 10));
  return `${Math.floor(t / 600)}:${String(Math.floor(t / 10) % 60).padStart(2, "0")}.${t % 10}`;
};

const here = () => {
  const s = useCut.getState(), p = s.project!;
  return { s, p, r: s.regions[p.id] || {}, set: (r?: Region) => s.setRegion(p.id, r) };
};

/** 设入点；落在原来的出点之后时，出点作废，改到片尾 */
export function markIn(atUs?: number) {
  const { s, p, r, set } = here();
  const at = snapFrame(atUs ?? s.playheadUs, p.fps || 30);
  if (at >= timelineEnd(p)) return s.toast("已经在片尾，入点要往前放", "info");
  set({ inUs: at, outUs: r.outUs !== undefined && r.outUs > at ? r.outUs : undefined });
}

export function markOut(atUs?: number) {
  const { s, p, r, set } = here();
  const at = Math.min(timelineEnd(p), snapFrame(atUs ?? s.playheadUs, p.fps || 30));
  if (at <= 0) return s.toast("已经在片头，出点要往后放", "info");
  set({ inUs: r.inUs !== undefined && r.inUs < at ? r.inUs : undefined, outUs: at });
}

export const clearRegion = () => here().set(undefined);

export function exportRegionOf(ids: string[]) {
  const { p, set } = here();
  const list = clipsAt(p).filter((c) => ids.includes(c.id));
  if (!list.length) return;
  set({ inUs: Math.min(...list.map((c) => c.startUs)), outUs: Math.max(...list.map((c) => c.startUs + c.durationUs)) });
  openExport();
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
  const list = clipsAt(p).filter((c) => ids.includes(c.id) && c.mediaId && c.kind !== "audio");
  const under = list.filter((c) => at > c.startUs && at < c.startUs + c.durationUs);
  const todo = under.length ? under : list.filter((c) => c.id === (fallback ?? (list.length === 1 ? list[0].id : "")));
  return todo.map((c) => ({ type: "freeze_frame", args: { clipId: c.id, atUs: at } }));
}

/** 倒放：全都已经倒放时一起取消，否则一起倒放 */
export function reverseOps(p: Project, ids: string[]): Op[] {
  const list = clipsAt(p).filter((c) => ids.includes(c.id) && (c.kind === "video" || c.kind === "audio"));
  const reversed = !list.every((c) => c.reversed);
  return list.filter((c) => !!c.reversed !== reversed).map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: { reversed } } }));
}

/** 分离原声：几段或整条轨道，一步撤销；跳过了哪些由引擎说明 */
export function detach(args: { clipIds: string[] } | { trackId: string }) {
  const s = useCut.getState();
  void s.apply([{ type: "detach_audio", args }], "分离原声", (r) => s.toast(r[0]?.info || "已分离原声", "ok"));
}
