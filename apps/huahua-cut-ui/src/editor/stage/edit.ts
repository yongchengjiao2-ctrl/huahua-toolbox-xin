// 改画面属性（位置、缩放、旋转、不透明度）和文字样式的唯一入口：画面上拖、属性栏调都走这里。
import { create } from "zustand";
import { findClip, useCut } from "@/lib/store";
import type { Clip, Keyframe, KeyProp, Op, Project, TextStyle, Transform } from "@/lib/types";
import { US } from "@/lib/util";
import { animClamped, propKeys } from "../anim";
import { isText } from "./geometry";
import { type ClipPatch, commitLive, type Patches, setLive } from "./live";

export type PicProp = Exclude<KeyProp, "volume">;
export type PicValues = Partial<Record<PicProp, number>>;

// ---------- 应用到：仅这条 / 同轨道全部 ----------
export type TextScope = "one" | "track";
const SCOPE = "cut-text-scope";
export const useTextScope = create<{ scope: TextScope; setScope(s: TextScope): void }>((set) => ({
  scope: localStorage.getItem(SCOPE) === "track" ? "track" : "one",
  setScope: (scope) => { localStorage.setItem(SCOPE, scope); set({ scope }); },
}));
/** 和这条在同一轨道上的文字，含它自己。双语的中英文各在一条轨道，互不影响 */
export function sameTrack(p: Project | undefined, c: Clip): Clip[] {
  const all = isText(c) ? findClip(p, c.id)?.track.clips.filter(isText) : undefined;
  return all?.length ? all : [c];
}
/** 现在改这条会改到哪些 */
export const targetsOf = (p: Project | undefined, c: Clip) => (useTextScope.getState().scope === "track" ? sameTrack(p, c) : [c]);

// ---------- 画面属性 ----------
/** 播放头在片段里的位置，以及这一帧上已有的关键帧 */
export function keyAt(c: Clip, prop: string, t: number, fps: number) {
  const raw = t - c.startUs, local = Math.max(0, Math.min(c.durationUs, Math.round(raw))), keys = propKeys(c, prop), inRange = raw >= 0 && raw <= c.durationUs;
  return { keys, local, inRange, at: inRange ? keys.find((k) => Math.abs(k.atUs - local) <= US / fps / 2) : undefined };
}
export const valueAt = (c: Clip, prop: string, t: number) => animClamped(c, prop, Math.max(0, Math.min(c.durationUs, Math.round(t - c.startUs))));

export interface Edit { ops: Op[]; patches: Patches; /** 打了关键帧、所以没有跟着改的条数 */ skipped: number }

/**
 * 把 main 的几个属性改成 values，onto 里的其余片段一起改成同样的值。
 * 打了关键帧的属性，改的是播放头处的关键帧，这时只改 main；别的片段这个属性有关键帧的跳过。
 */
export function editPicture(main: Clip, onto: Clip[], values: PicValues | ((c: Clip) => PicValues), t: number, fps: number): Edit {
  const out: Edit = { ops: [], patches: {}, skipped: 0 };
  const list = onto.some((c) => c.id === main.id) ? onto : [main, ...onto];
  const alone = new Set(Object.keys(typeof values === "function" ? values(main) : values).filter((k) => propKeys(main, k).length));
  for (const c of list) {
    const still: Partial<Transform> = {};
    let keyframes: Keyframe[] | undefined, skipped = false;
    for (const [prop, value] of Object.entries(typeof values === "function" ? values(c) : values)) {
      if (c.id !== main.id && alone.has(prop)) continue;
      const k = keyAt(c, prop, t, fps);
      if (!k.keys.length) { (still as Record<string, number>)[prop] = value; continue; }
      if (c.id !== main.id || !k.inRange) { skipped ||= c.id !== main.id; continue; }
      const key: Keyframe = { atUs: k.at?.atUs ?? k.local, property: prop, value, ease: k.at?.ease ?? "" };
      out.ops.push({ type: "add_keyframe", args: { clipId: c.id, ...key } });
      keyframes = [...(keyframes || c.keyframes || []).filter((x) => x.property !== prop || x.atUs !== key.atUs), key];
    }
    if (skipped) out.skipped++;
    const patch: ClipPatch = { ...(Object.keys(still).length && { transform: still }), ...(keyframes && { keyframes }) };
    if (patch.transform) out.ops.push({ type: "set_clip", args: { clipId: c.id, patch: { transform: patch.transform } } });
    if (Object.keys(patch).length) out.patches[c.id] = patch;
  }
  return out;
}

export async function commitEdit(e: Edit, label: string) {
  const ok = await commitLive(e.ops, label);
  if (ok && e.skipped) useCut.getState().toast(`${e.skipped} 条这一项打了关键帧，没有改`, "info");
  return ok;
}

// ---------- 文字样式 ----------
export const BASE_STYLE: TextStyle = { size: 0.055, color: "#FFFFFF" };
/** 全部样式项的初始值。引擎按项合并，整套套用时没写的项要明确清掉 */
const BLANK: Required<TextStyle> = {
  font: "", size: 0.055, color: "#FFFFFF", stroke: "", strokeWidth: 0, background: "", bold: false, align: "", animation: "", highlight: "",
  italic: false, shadow: "", shadowBlur: 0, lineHeight: 0, letterSpacing: 0,
};
export const wholeStyle = (st?: TextStyle): Required<TextStyle> => ({ ...BLANK, ...st });
/** 预设是一整套外观：描边、底色、动画、粗细按预设来；字体、对齐、间距、阴影留着 */
export const presetPatch = (st: Partial<TextStyle>): Partial<TextStyle> => ({ stroke: "", strokeWidth: 0, background: "", bold: false, animation: "", highlight: "", ...st });

export type StylePatch = Partial<TextStyle> | ((c: Clip) => Partial<TextStyle>);
export function editStyle(onto: Clip[], patch: StylePatch): Edit {
  const out: Edit = { ops: [], patches: {}, skipped: 0 };
  for (const c of onto) {
    const p = typeof patch === "function" ? patch(c) : patch, style = c.style ? p : { ...BASE_STYLE, ...p };
    out.patches[c.id] = { style };
    out.ops.push({ type: "set_clip", args: { clipId: c.id, patch: { style } } });
  }
  return out;
}
export const showStyle = (onto: Clip[], patch: StylePatch) => setLive(editStyle(onto, patch).patches);

/** 把这条的样式和位置用到同轨道全部，文字不变 */
export function copyLook(c: Clip, all: Clip[]): Edit {
  const others = all.filter((x) => x.id !== c.id), out = editStyle(others, wholeStyle({ ...BASE_STYLE, ...c.style }));
  out.ops = [];
  for (const o of others) {
    const moved: Partial<Transform> = {};
    for (const k of ["x", "y", "scale", "rotation"] as const) {
      if (propKeys(c, k).length) continue;
      if (propKeys(o, k).length) { if (o.transform[k] !== c.transform[k]) out.skipped++; } else moved[k] = c.transform[k];
    }
    out.patches[o.id].transform = moved;
    out.ops.push({ type: "set_clip", args: { clipId: o.id, patch: out.patches[o.id] } });
  }
  return out;
}
