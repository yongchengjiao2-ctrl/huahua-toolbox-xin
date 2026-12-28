// 哪些算字幕、有几句不在中间、怎样一次摆正。纯计算，scripts/captions.test.mjs 有用例；规则和引擎 caption_center.go 相同。
import type { Clip, Op, Project, Track } from "./types";

/** 离中线超过这么多（相对半个画面宽）才算不在中间，取整误差不算 */
const OFF = 0.003;
const NAMED = /字幕|caption|subtitle|英文|中文|english|chinese|^(en|eng|zh|cn|中|英)$/i;
const keyed = (c: Clip, prop: string) => !!c.keyframes?.some((k) => k.property === prop);
const sticker = (c: Clip) => c.name === "贴纸";

/** 一条轨道上的字幕。外接工具一句句加的文字也算：轨道名看得出是字幕，或一条轨道上有好些句、多数排在下方。混在字幕轨里的标题、贴纸不算 */
export function captionsOf(t: Track): Clip[] {
  if (t.kind !== "text") return [];
  const own = t.clips.filter((c) => c.kind === "caption");
  if (own.length) return own;
  const words = t.clips.filter((c) => c.kind === "text" && !sticker(c)), low = words.filter((c) => c.transform.y < -0.3).length;
  return NAMED.test(t.name.trim()) || (words.length >= 8 && low * 5 >= words.length * 4) ? words : [];
}
const lopsided = (c: Clip) => !!c.text?.includes("\n") && (c.style?.align === "left" || c.style?.align === "right");
/** 偏左或偏右了。打了位置关键帧的是有意让它动，不算 */
export const offCentre = (c: Clip) => !keyed(c, "x") && (Math.abs(c.transform.x) > OFF || lopsided(c));

export interface Place { off: number; /** 其中在锁定轨道上的 */ locked: number }
export function captionPlace(p: Project | undefined): Place {
  const out = { off: 0, locked: 0 };
  for (const t of p?.tracks || []) { const n = captionsOf(t).filter(offCentre).length; out.off += n; if (t.locked) out.locked += n; }
  return out;
}

/** 所有字幕轨摆到正中。只改左右，不动上下，双语的行距不变 */
export function centreOps(p: Project): { ops: Op[]; /** 因为锁定没动的轨道 */ locked: Track[] } {
  const ops: Op[] = [], locked: Track[] = [];
  for (const t of p.tracks) {
    const off = captionsOf(t).filter(offCentre);
    if (off.length && t.locked) locked.push(t);
    else for (const c of off) ops.push({ type: "set_clip", args: { clipId: c.id, patch: { transform: { x: 0 }, ...(lopsided(c) && { style: { align: "center" } }) } } });
  }
  return { ops, locked };
}

type Read = (c: Clip, prop: "x" | "y" | "scale") => number;
/** 一条轨道上的其他字幕跟 main 走：位置、缩放、字号 */
function follow(t: Track, main: Clip, read: Read) {
  const list = captionsOf(t), ops: Op[] = [], size = main.style?.size ?? 0.055;
  let skipped = 0;
  for (const c of list) {
    if (c.id === main.id) continue;
    const transform: Record<string, number> = {};
    let held = false;
    for (const k of ["x", "y", "scale"] as const) {
      const v = read(main, k);
      if (keyed(c, k)) held = true;
      else if (Math.abs(c.transform[k] - v) > 1e-6) transform[k] = v;
    }
    if (held) skipped++;
    const style = Math.abs((c.style?.size ?? 0.055) - size) > 1e-6 ? { size } : undefined;
    if (Object.keys(transform).length || style) ops.push({ type: "set_clip", args: { clipId: c.id, patch: { ...(Object.keys(transform).length && { transform }), ...(style && { style }) } } });
  }
  return { ops, skipped };
}

/** 双语：别的字幕轨上和这一句同时出现的那句（时间重叠至少占短的一半），每条轨最多一句 */
export function pairsOf(p: Project, main: Clip): { track: Track; clip: Clip }[] {
  const over = (c: Clip) => (Math.min(c.startUs + c.durationUs, main.startUs + main.durationUs) - Math.max(c.startUs, main.startUs)) / Math.max(1, Math.min(c.durationUs, main.durationUs));
  return p.tracks.flatMap((track) => {
    const list = captionsOf(track);
    if (list.some((c) => c.id === main.id)) return [];
    const clip = list.reduce<Clip | undefined>((a, c) => (over(c) >= 0.5 && (!a || over(c) > over(a)) ? c : a), undefined);
    return clip ? [{ track, clip }] : [];
  });
}

export interface Unify { /** 会动的轨道，各跟各的哪一句 */ tracks: { track: Track; clip: Clip; count: number }[]; /** 有配对句、但锁着的 */ locked: Track[]; ops: Op[]; /** 自己打了位置关键帧、没有动的 */ skipped: number }
/** 全部字幕统一位置：以这一句和它的配对句为准，每条轨道跟自己的那句走，所以行距不变 */
export function unifyOps(p: Project, main: Clip, read: Read): Unify {
  const out: Unify = { tracks: [], locked: [], ops: [], skipped: 0 }, own = p.tracks.find((t) => captionsOf(t).some((c) => c.id === main.id));
  if (!own) return out;
  const all = [{ track: own, clip: main }, ...pairsOf(p, main)].sort((a, b) => p.tracks.indexOf(a.track) - p.tracks.indexOf(b.track)); // 和时间线上的先后一致
  for (const { track, clip } of all) {
    if (track.locked) { out.locked.push(track); continue; }
    const r = follow(track, clip, read);
    out.tracks.push({ track, clip, count: captionsOf(track).length });
    out.ops.push(...r.ops);
    out.skipped += r.skipped;
  }
  return out;
}
