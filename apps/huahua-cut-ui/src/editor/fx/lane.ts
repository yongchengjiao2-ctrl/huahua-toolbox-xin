// 时间线上画面片段底部的特效条：每个附着的特效一条，可以单独点中、拖动、拉两端。
import type { Clip, Project, Track } from "@/lib/types";
import { canFx, clipFx, limitText, transitionMax } from "@/lib/fx";
import { US } from "@/lib/util";

export const FX_DRAG = "application/x-cut-fx";
/** 拖的是预设：什么片段都可以放，不只画面。悬停时读不到内容，靠这个类型分辨 */
export const PRESET_DRAG = "application/x-cut-preset";
/** 从素材面板拖出来的东西 */
export interface FxCard { effect?: string; look?: string; grade?: object; transition?: string; preset?: string; name: string }

const BAR = 14, GAP = 2, ROWS = 2;
export interface FxBar { fx: Clip; /** 相对片段顶边 */ y: number; h: number }

/** 片段高 h 时，各条特效放在哪一行。最多两行，放不下的在属性栏「片段特效」里看 */
export function fxBars(c: Clip, h: number): { bars: FxBar[]; more: number } {
  const bars: FxBar[] = [], ends: number[] = [];
  let more = 0;
  if (h < 34) return { bars, more };
  for (const fx of clipFx(c)) {
    let row = ends.findIndex((e) => e <= fx.startUs + 1000);
    if (row < 0) row = ends.length;
    if (row >= ROWS) { more++; continue; }
    ends[row] = fx.startUs + fx.durationUs;
    bars.push({ fx, y: h - 3 - (row + 1) * BAR - row * GAP, h: BAR });
  }
  return { bars, more };
}

/** 特效条占了片段底部多高 */
export const fxRoom = (c: Clip, h: number) => h - Math.min(h, ...fxBars(c, h).bars.map((b) => b.y));

/** 指着这一点的是哪条轨道上的哪个片段，能不能把特效加上去 */
export function fxTarget(track: Track | undefined, at: number): Clip | undefined {
  if (!track || track.locked || track.kind !== "video") return undefined;
  return track.clips.find((c) => canFx(track, c) && at >= c.startUs && at < c.startUs + c.durationUs);
}

/** 拖两端时能拉到哪里，到头时说明原因。返回收好的边界 */
export function trimLimit(p: Project, track: Track, c: Clip, side: "left" | "right", to: number): { to: number; why?: string } {
  const least = US / 10, end = c.startUs + c.durationUs;
  if (c.kind === "transition") {
    const owner = p.tracks.find((t) => t.clips.some((x) => x.id === c.host!.id))!, max = transitionMax(owner, c.host!);
    const d = Math.max(least, side === "right" ? to - c.startUs : c.durationUs + c.startUs - to), got = Math.min(d, max.us);
    return { to: side === "right" ? c.startUs + got : c.startUs + c.durationUs - got, why: d >= max.us ? limitText(max) : undefined };
  }
  let lo = 0, hi = Infinity, why = "";
  if (c.host) { lo = c.host.startUs; hi = c.host.startUs + c.host.durationUs; why = "已到片段边上"; }
  else for (const x of track.clips) {
    if (x.id === c.id) continue;
    if (x.startUs >= end - 1000) hi = Math.min(hi, x.startUs);
    if (x.startUs + x.durationUs <= c.startUs + 1000) lo = Math.max(lo, x.startUs + x.durationUs);
    why = "已碰到旁边的特效";
  }
  if (side === "right") { const got = Math.min(hi, Math.max(to, c.startUs + Math.min(least, c.durationUs))); return { to: got, why: to > hi ? why : undefined }; }
  const got = Math.max(lo, Math.min(to, end - Math.min(least, c.durationUs)));
  return { to: got, why: to < lo && lo > 0 ? why : undefined };
}
