// 选哪一段：选中片段、入出点、全片。只算时间，不碰界面。
import type { Clip, Project } from "@/lib/types";
const US = 1_000_000;

export interface Range { startUs: number; endUs: number }
export const lenOf = (r: Range) => r.endUs - r.startUs;
export const endOf = (p: Project) => p.tracks.reduce((m, t) => t.clips.reduce((n, c) => Math.max(n, c.startUs + c.durationUs), m), 0);
const PICTURES = new Set(["video", "image", "compound", "freeze", "solid"]);
export const isPicture = (p: Project, c: Clip) => PICTURES.has(c.kind) && p.tracks.some((t) => t.kind === "video" && t.clips.includes(c));

/** 播放头下的画面片段，先看主轨；播放头不在任何片段上时取离得最近的 */
export function nearClip(p: Project, at: number, ok: (c: Clip) => boolean): Clip | undefined {
  const tracks = [...p.tracks].sort((a, b) => Number(!!b.main) - Number(!!a.main));
  const list = tracks.flatMap((t) => t.clips).filter(ok), away = (c: Clip) => Math.max(0, c.startUs - at, at - c.startUs - c.durationUs + 1);
  return list.reduce<Clip | undefined>((best, c) => (!best || away(c) < away(best) ? c : best), undefined);
}

/** 秒数：60、4、9.96 */
export const secs = (us: number) => (us / US).toFixed(2);
export const whole = (us: number) => String(Number((us / US).toFixed(1)));
/** 00:08.00 */
export function stampOf(us: number) {
  const c = Math.round(us / 10_000), m = Math.floor(c / 6000);
  return `${String(m).padStart(2, "0")}:${String(Math.floor(c / 100) % 60).padStart(2, "0")}.${String(c % 100).padStart(2, "0")}`;
}

export interface Trouble { why: string; /** 能点的办法 */ fix?: { label: string; range: Range } }
/** 长度合不合适；不合适时说明原因，并给一个能点的办法。bound 是最多能选到哪 */
export function check(r: Range | undefined, min: number, max: number, bound: Range): Trouble | undefined {
  if (!r) return { why: "先选一段" };
  const long = lenOf(r);
  if (long > max) return { why: `最多 ${whole(max)} 秒，现在是 ${whole(long)} 秒`, fix: { label: `缩到 ${whole(max)} 秒`, range: { startUs: r.startUs, endUs: r.startUs + max } } };
  if (long >= min) return undefined;
  const why = `至少 ${whole(min)} 秒，现在是 ${secs(long)} 秒`;
  if (lenOf(bound) < min) return { why };
  const startUs = Math.max(bound.startUs, Math.min(r.startUs, bound.endUs - min));
  return { why, fix: { label: `延长到 ${whole(min)} 秒`, range: { startUs, endUs: startUs + min } } };
}
/** 拖一头：不越过另一头，至少留 1 帧；拖中间：整段平移 */
export function dragTo(from: Range, part: "start" | "end" | "body", at: number, bound: Range, frame: number): Range {
  const lim = (v: number, a: number, b: number) => Math.round(Math.max(a, Math.min(b, v)));
  if (part === "start") return { startUs: lim(at, bound.startUs, from.endUs - frame), endUs: from.endUs };
  if (part === "end") return { startUs: from.startUs, endUs: lim(at, from.startUs + frame, bound.endUs) };
  const long = lenOf(from), startUs = lim(at, bound.startUs, bound.endUs - long);
  return { startUs, endUs: startUs + long };
}
