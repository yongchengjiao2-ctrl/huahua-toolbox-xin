// 「加上了」的反馈：新片段在时间线上闪一下并选中，时间线滚到看得见的位置。素材面板的「+」、双击都走这里。
import { findClip, livePlan, useCut } from "@/lib/store";
import type { Clip, Media, Op, OpResult, Project, Track } from "@/lib/types";
import { US } from "@/lib/util";

export const LAND_EVENT = "cut-landed";
const FLASH_MS = 1100;
const flashes = new Map<string, number>();
/** 0..1：片段现在闪得多亮；不闪是 0 */
export function flashOf(id: string, now: number): number {
  const at = flashes.get(id);
  if (at === undefined) return 0;
  const k = (now - at) / FLASH_MS;
  if (k >= 1) { flashes.delete(id); return 0; }
  return (1 - k) * (0.55 + 0.45 * Math.cos(k * Math.PI * 4));
}
export const flashing = () => flashes.size > 0;

/** 刚加上、由程序选中的那几段。它们不算「用户选的」：播放头挪开以后，下一次「+」仍按播放头算 */
let auto: { ids: string[]; at: number; endUs?: number } | undefined;

export function landed(ids: string[], extra: string[] = []) {
  const s = useCut.getState(), clips = ids.map((id) => findClip(s.project, id)?.clip).filter((c): c is Clip => !!c);
  if (!clips.length) return;
  s.select(clips.map((c) => c.id));
  auto = { ids: useCut.getState().selection, at: s.playheadUs, endUs: Math.max(...clips.map((c) => c.startUs + c.durationUs)) };
  const now = performance.now();
  for (const id of [...ids, ...extra]) flashes.set(id, now);
  window.dispatchEvent(new CustomEvent(LAND_EVENT, { detail: { ids: clips.map((c) => c.id) } }));
}

/** 用户自己选中的片段；刚加上、播放头又挪开了的不算 */
export function chosen(s = useCut.getState()): string[] {
  return auto && auto.ids === s.selection && auto.at !== s.playheadUs ? [] : s.selection;
}
/** 选中的是刚加上的，不是用户点的 */
export const justAdded = (s = useCut.getState()) => auto?.ids === s.selection;

export const say = (text: string) => useCut.getState().toast(text, "info");

/** 执行一组操作，成功后给反馈 */
export async function place(ops: Op[], label: string): Promise<boolean> {
  let ids: string[] = [];
  const ok = await useCut.getState().apply(ops, label, (results: OpResult[]) => { ids = results.flatMap((r) => r.clipIds || []); });
  if (ok) landed(ids);
  return ok;
}

/** 几个素材从 at 开始依次排好：画面排在一条画面轨上，声音排在一条声音轨上 */
export function layMedia(p: Project, items: Media[], at: number, target?: Track): { ops: Op[]; problem?: string } {
  const image = useCut.getState().settings.imageDurUs || 3 * US, ops: Op[] = [];
  let from = Math.max(0, Math.round(at)), problem: string | undefined; // 画面贴到片段接缝上时，声音跟它从同一处开始
  const lay = (list: Media[], track: Track | undefined, kind: string) => {
    if (!list.length) return;
    if (track?.locked) { problem = `${kind}轨道已锁定，先解锁再放`; return; }
    if (track?.main && !track.free) from = track.clips.reduce((sum, c) => sum + (at > c.startUs + c.durationUs / 2 ? c.durationUs : 0), 0);
    let start = from;
    for (const m of list) {
      ops.push({ type: "add_clip", args: { mediaId: m.id, startUs: start, ...(track ? { trackId: track.id } : {}) } });
      start += m.kind === "image" ? image : m.durationUs;
    }
  };
  const usable = items.filter((m) => m.kind === "image" || m.durationUs > 0);
  lay(usable.filter((m) => m.kind !== "audio"), target?.kind === "video" ? target : p.tracks.find((t) => t.main), "画面");
  lay(usable.filter((m) => m.kind === "audio"), target?.kind === "audio" ? target : undefined, "声音");
  if (!usable.length) problem = "选中的文件夹里没有素材";
  return { ops, problem };
}

/** 素材卡片上的「+」：放到播放头处。接着再点，就排在刚放的那一段后面，不会倒着排 */
let chain: { at: number; selection: string[]; endUs: number } | undefined;
export async function addMediaHere(items: Media[]) {
  const s = useCut.getState(), p = s.project;
  if (!p) return false;
  const pictures = items.some((m) => m.kind !== "audio");
  const on = pictures && chain && chain.at === s.playheadUs && chain.selection === s.selection ? chain.endUs : s.playheadUs;
  const { ops, problem } = layMedia(p, items, on);
  if (problem) say(problem);
  if (!ops.length) return false;
  const ok = await place(ops, ops.length > 1 ? `添加 ${ops.length} 个素材` : "添加素材");
  const now = useCut.getState();
  chain = ok && pictures && auto?.endUs !== undefined ? { at: now.playheadUs, selection: now.selection, endUs: auto.endUs } : undefined;
  return ok;
}

// ---------- 加到片段上的：滤镜、调节、转场 ----------
const PICTURE = new Set(["video", "image", "solid", "freeze", "compound"]);
const isPicture = (t: Track, c: Clip) => t.kind === "video" && PICTURE.has(c.kind);
const under = (t: Track | undefined, at: number) => t?.clips.find((c) => at >= c.startUs && at < c.startUs + c.durationUs);

/** 选着附在片段上的特效、转场时，算它所在的片段；选着独立的特效条时，按播放头算 */
const hostsOf = (p: Project, ids: string[]) => ids.flatMap((id) => { const c = findClip(p, id)?.clip; return c?.host ? [c.host.id] : c?.kind === "effect" ? [] : [id]; });

/** 滤镜、调节加给哪几段：选中的画面片段，没选就是主轨播放头下的那一段。加不上时说明原因 */
export function pictureTargets(p: Project, selection: string[], at: number): { clips: Clip[]; problem?: string } {
  selection = hostsOf(p, selection);
  if (!selection.length) {
    const main = p.tracks.find((t) => t.main), c = under(main, at);
    if (!c) return { clips: [], problem: "播放头下没有画面，先选中一个片段" };
    return main!.locked ? { clips: [], problem: "主轨已锁定，先解锁" } : { clips: [c] };
  }
  const all = p.tracks.flatMap((t) => t.clips.filter((c) => selection.includes(c.id)).map((c) => ({ t, c })));
  const fit = all.filter(({ t, c }) => isPicture(t, c)), free = fit.filter(({ t }) => !t.locked);
  if (free.length) return { clips: free.map(({ c }) => c) };
  return { clips: [], problem: fit.length ? "轨道已锁定，先解锁" : "选中的不是画面片段，先选中视频或图片" };
}

const SLACK = 1000;
/** 转场加在哪几处接缝：返回的是接缝后面那一段（转场写在它上面）。加不上时说明原因 */
export function joinTargets(p: Project, selection: string[], at: number): { clips: Clip[]; problem?: string } {
  selection = hostsOf(p, selection);
  const near = (t: Track, c: Clip, side: "prev" | "next") => t.clips.find((o) => o !== c && Math.abs(side === "prev" ? o.startUs + o.durationUs - c.startUs : c.startUs + c.durationUs - o.startUs) <= SLACK);
  if (!selection.length) {
    const main = p.tracks.find((t) => t.main), c = under(main, at) ?? main?.clips.find((x) => Math.abs(x.startUs + x.durationUs - at) <= SLACK);
    if (!main || !c) return { clips: [], problem: "先把播放头放到两段之间，或选中后一段" };
    if (main.locked) return { clips: [], problem: "主轨已锁定，先解锁" };
    const next = near(main, c, "next"), first = at - c.startUs <= c.startUs + c.durationUs - at;
    const pick = near(main, c, "prev") && (first || !next) ? c : next;
    return pick ? { clips: [pick] } : { clips: [], problem: "只有一段画面，转场要放在两段之间" };
  }
  const all = p.tracks.flatMap((t) => t.clips.filter((c) => selection.includes(c.id)).map((c) => ({ t, c })));
  const fit = all.filter(({ t, c }) => isPicture(t, c));
  if (!fit.length) return { clips: [], problem: "选中的不是画面片段，转场要放在两段画面之间" };
  const free = fit.filter(({ t }) => !t.locked);
  if (!free.length) return { clips: [], problem: "轨道已锁定，先解锁" };
  if (free.length > 1) {
    const inside = free.filter(({ t, c }) => { const b = near(t, c, "prev"); return b && selection.includes(b.id); }).map(({ c }) => c);
    return inside.length ? { clips: inside } : { clips: [], problem: "选中的几段没有挨在一起，转场要放在两段之间" };
  }
  const { t, c } = free[0], pick = near(t, c, "prev") ? c : near(t, c, "next");
  return pick ? { clips: [pick] } : { clips: [], problem: "这一段前后都没有挨着的片段，转场要放在两段之间" };
}

/** 正在执行计划时不能改，也不给预览 */
export const blocked = () => !!livePlan(useCut.getState());
