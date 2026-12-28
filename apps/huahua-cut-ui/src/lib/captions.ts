// 哪些算字幕、有几句不在中间、怎样一次摆正。纯计算，scripts/captions.test.mjs 有用例；规则和引擎 caption_center.go 相同。
import type { Clip, Op, Project, Track } from "./types";

/** 离中线超过这么多（相对半个画面宽）才算不在中间，取整误差不算 */
const OFF = 0.003;
const NAMED = /字幕|caption|subtitle|英文|中文|english|chinese|^(en|eng|zh|cn|中|英)$/i;
const keyed = (c: Clip, prop: string) => !!c.keyframes?.some((k) => k.property === prop);
const sticker = (c: Clip) => c.name === "贴纸";

/** 一条轨道上的字幕。外接工具一句句加的文字按轨道名认；混在字幕轨里的标题、贴纸不算 */
export function captionsOf(t: Track): Clip[] {
  if (t.kind !== "text") return [];
  const own = t.clips.filter((c) => c.kind === "caption");
  return own.length ? own : NAMED.test(t.name.trim()) ? t.clips.filter((c) => c.kind === "text" && !sticker(c)) : [];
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

/** 这条轨道上的其他字幕跟 main 走：位置、缩放、字号。at 是播放头，main 打了关键帧时取这一刻的值 */
export function unifyOps(t: Track, main: Clip, valueOf: (prop: "x" | "y" | "scale") => number): { ops: Op[]; /** 自己打了位置关键帧、没有动的 */ skipped: number } {
  const list = captionsOf(t).some((c) => c.id === main.id) ? captionsOf(t) : t.clips.filter((c) => c.kind === main.kind && !sticker(c));
  const ops: Op[] = [];
  let skipped = 0;
  for (const c of list) {
    if (c.id === main.id) continue;
    const transform: Record<string, number> = {}, size = main.style?.size ?? 0.055;
    let held = false;
    for (const k of ["x", "y", "scale"] as const) {
      const v = valueOf(k);
      if (keyed(c, k)) held = true;
      else if (Math.abs(c.transform[k] - v) > 1e-6) transform[k] = v;
    }
    if (held) skipped++;
    const style = Math.abs((c.style?.size ?? 0.055) - size) > 1e-6 ? { size } : undefined;
    if (Object.keys(transform).length || style) ops.push({ type: "set_clip", args: { clipId: c.id, patch: { ...(Object.keys(transform).length && { transform }), ...(style && { style }) } } });
  }
  return { ops, skipped };
}
