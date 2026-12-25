// 附在片段上的特效和转场，换算成时间线上可以单独选中的一段。规则同引擎 internal/cut/fx.go。
// 编号：附着的特效用它自己的编号；写在 effects 列表里的是「fx:片段:特效名」；转场是「tr:片段」。
import type { Clip, Project, Track } from "./types";

const SLACK = 1000;
export const FX_NAMES: Record<string, string> = {
  shake: "抖动", blur: "模糊", mosaic: "马赛克", glow: "光晕", glitch: "故障", vignette: "暗角", pulse: "心跳", rgb: "RGB 分离", grain: "颗粒", filter: "滤镜", adjust: "调节",
};
/** effects 列表里的特效换成可调的以后，最接近原来样子的强弱 */
const OLD_LEVEL: Record<string, number> = { blur: 0.387, rgb: 0.375, glitch: 0.375, grain: 0.3, pulse: 0.4 };

export const canFx = (t: Track, c: Clip) => t.kind === "video" && ["video", "image", "freeze", "solid", "compound"].includes(c.kind);
/** 附着的特效从头到尾 */
export const fxWhole = (f: Clip) => f.durationUs <= 0;
export function fxSpan(host: Clip, f: Clip): [number, number] {
  return fxWhole(f) ? [0, host.durationUs] : [Math.max(0, f.startUs), Math.min(host.durationUs, f.startUs + f.durationUs)];
}

/** 附着的特效写成时间线上的一段：时间是时间线时间，关键帧相对它的起点。host 是它所在的片段 */
function fxAbs(host: Clip, f: Clip): Clip {
  const [a, b] = fxSpan(host, f), by = a - f.startUs;
  return { ...f, host, startUs: host.startUs + a, durationUs: b - a, keyframes: by ? f.keyframes?.map((k) => ({ ...k, atUs: k.atUs - by })) : f.keyframes };
}

const seen = new WeakMap<Clip, Clip[]>();
/** 这一段画面上附着的全部特效，按先后；已经不在片段里的不算 */
export function clipFx(c: Clip): Clip[] {
  if (!c.fx?.length && (!c.effects?.length || c.kind === "effect")) return [];
  let list = seen.get(c);
  if (!list) {
    const old = c.kind === "effect" ? [] : [...new Set(c.effects || [])].filter((e) => FX_NAMES[e]).map((e): Clip => ({
      id: `fx:${c.id}:${e}`, kind: "effect", name: FX_NAMES[e], effects: [e], strength: OLD_LEVEL[e], old: true, host: c,
      startUs: c.startUs, inUs: 0, durationUs: c.durationUs, speed: 1, volume: 1, transform: { x: 0, y: 0, scale: 1, rotation: 0, opacity: 1 },
    }));
    list = [...old, ...(c.fx || []).map((f) => fxAbs(c, f)).filter((f) => f.durationUs > 0)];
    seen.set(c, list);
  }
  return list;
}

/** 把其中一个特效换成 to（时间线时间），返回新的片段。拖动时临时显示用 */
export function withFx(host: Clip, to: Clip): Clip {
  const rel: Clip = { ...to, startUs: to.startUs - host.startUs, old: undefined, host: undefined };
  const at = (host.fx || []).findIndex((f) => f.id === to.id);
  if (at >= 0) return { ...host, fx: host.fx!.map((f, i) => (i === at ? rel : f)) };
  return { ...host, effects: (host.effects || []).filter((e) => `fx:${host.id}:${e}` !== to.id), fx: [...(host.fx || []), rel] };
}

export function transClip(c: Clip, name = "转场"): Clip | undefined {
  const tr = c.transitionIn;
  if (!tr || !(tr.durationUs > 0)) return undefined;
  return { ...c, id: `tr:${c.id}`, kind: "transition", name, durationUs: Math.min(tr.durationUs, c.durationUs), mediaId: undefined, fx: undefined, effects: undefined, mask: undefined, keyframes: undefined, transitionIn: undefined, compound: undefined,
    grade: undefined, speed: 1, ramp: undefined, reversed: false, fadeInUs: 0, fadeOutUs: 0, host: c };
}

/** 片段、附着的特效、转场，都按编号找 */
export function locate(p: Project, id: string): { track: Track; clip: Clip } | undefined {
  const tr = id.startsWith("tr:") ? id.slice(3) : undefined;
  for (const track of p.tracks) for (const c of track.clips) {
    if (c.id === id) return { track, clip: c };
    if (tr) {
      const clip = c.id === tr ? transClip(c) : undefined;
      if (clip) return { track, clip };
    } else if (c.fx?.length || c.effects?.length) {
      const clip = clipFx(c).find((f) => f.id === id);
      if (clip) return { track, clip };
    }
  }
  return undefined;
}

/** 转场最长多少，受哪一段限制 */
export function transitionMax(track: Track, c: Clip): { us: number; why: string } {
  let us = c.durationUs, why = "后一段";
  for (const x of track.clips) if (x !== c && Math.abs(x.startUs + x.durationUs - c.startUs) <= SLACK && x.durationUs < us) { us = x.durationUs; why = "前一段"; }
  return { us, why };
}
export const limitText = (m: { us: number; why: string }) => `最长 ${(Math.floor(m.us / 1e4) / 100).toFixed(1)} 秒，${m.why}只有这么长`;

export const isStrip = (c: Clip) => c.effects?.[0] === "filter" || c.effects?.[0] === "adjust";
