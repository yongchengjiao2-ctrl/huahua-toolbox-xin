// 我的预设：片段参数分成几部分存，套用时只动勾选过的部分。纯计算，scripts/presets.test.mjs 有用例。
import type { Clip, Keyframe, Op, Track } from "./types";

export type Part = "picture" | "grade" | "effects" | "anim" | "sound" | "text";
export interface Preset { id: string; name: string; kind?: string; /** 存的时候原片段多长；老预设没有 */ durationUs?: number; parts: Partial<Record<Part, Record<string, unknown>>> }

type Fields = Record<string, unknown>;
const VIS = ["x", "y", "scale", "rotation", "opacity", "maskX", "maskY", "maskW", "maskH", "maskRotation", "maskFeather"];

/** 每部分管哪些字段，和它们「没动过」时的值。引擎按字段合并，所以套用时缺的字段也要写回默认值 */
export const PARTS: { id: Part; name: string; hint: string; fields: Fields; keys?: string[] }[] = [
  { id: "picture", name: "画面", hint: "位置、缩放、旋转、裁剪、混合、背景、蒙版和它们的关键帧", keys: VIS,
    fields: { transform: { x: 0, y: 0, scale: 1, rotation: 0, opacity: 1, flipX: false, flipY: false }, crop: null, blend: "", background: null, mask: null } },
  { id: "grade", name: "调色滤镜", hint: "滤镜、三段调色、曝光、饱和度等", fields: { grade: null } },
  { id: "effects", name: "特效", hint: "加在这一段上的特效", fields: { effects: [], fx: [] } },
  { id: "anim", name: "动画", hint: "入场、出场、组合动画", fields: { anim: null } },
  { id: "sound", name: "声音", hint: "音量、淡入淡出、降噪、变声、压低", keys: ["volume"], fields: { volume: 1, fadeInUs: 0, fadeOutUs: 0, denoise: false, enhance: false, voice: "", duckDb: 0 } },
  { id: "text", name: "文字样式", hint: "字体、字号、颜色、描边、阴影、文字动画", fields: { style: null } },
];
const spec = (id: Part) => PARTS.find((p) => p.id === id)!;
export const partNames = (p: Preset) => PARTS.filter((x) => p.parts[x.id]).map((x) => x.name);

const PICTURE = new Set(["video", "image", "freeze", "solid", "compound"]), TEXT = new Set(["text", "caption"]);
/** 这一段能不能用这部分参数。有画面的声音轨、没有声音的图片分得清 */
export function fits(part: Part, c: Clip, t: Pick<Track, "kind">): boolean {
  const seen = t.kind === "video" && PICTURE.has(c.kind), words = TEXT.has(c.kind);
  switch (part) {
    case "picture": case "anim": return seen || words;
    case "grade": case "effects": return seen;
    case "sound": return c.kind === "audio" || c.kind === "video" || c.kind === "compound";
    case "text": return words;
  }
}

const same = (a: unknown, b: unknown) => JSON.stringify(sorted(a)) === JSON.stringify(sorted(b));
/** 比较时忽略字段顺序，以及等于「没有」的 0、空字符串、false、null */
function sorted(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(sorted);
  if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).filter(([, x]) => x !== null && x !== undefined && x !== 0 && x !== "" && x !== false).sort(([a], [b]) => (a < b ? -1 : 1)).map(([k, x]) => [k, sorted(x)]));
  return v;
}
const NEUTRAL_GRADE = { intensity: 1 };

/** 从片段里取出一部分；keyframes 只带这部分管的 */
export function take(part: Part, c: Clip): Fields {
  const s = spec(part), out: Fields = {};
  for (const [k, d] of Object.entries(s.fields)) out[k] = structuredClone((c as unknown as Fields)[k] ?? d);
  const keys = (c.keyframes || []).filter((k) => s.keys?.includes(k.property));
  if (keys.length) out.keyframes = structuredClone(keys);
  return out;
}
/** 这部分调整过没有：存预设时默认勾上 */
export function touched(part: Part, c: Clip): boolean {
  const v = take(part, c);
  if (part === "text") return !!c.style;
  if (part === "grade") return !!c.grade && !same(c.grade, NEUTRAL_GRADE) && !same(c.grade, {});
  return !!v.keyframes || Object.entries(spec(part).fields).some(([k, d]) => !same(v[k], d));
}

const GRADE0 = { look: "", intensity: 1, lookMix: false, /* 老预设没有这个标记，要写明 false，画面才和存的时候一样 */ exposure: 0, contrast: 0, saturation: 0, temperature: 0, tint: 0, highlights: 0, midtones: 0, shadows: 0, shadowWheel: null, midtoneWheel: null, highlightWheel: null, sharpen: 0, vignette: 0 };
const ANIM0 = { in: "", inUs: 0, out: "", outUs: 0, combo: "" };
const STYLE0 = { font: "", size: 0.055, color: "#FFFFFF", stroke: "", strokeWidth: 0, background: "", bold: false, align: "center", animation: "", highlight: "", italic: false, shadow: "", shadowBlur: 0, lineHeight: 0, letterSpacing: 0 };
const BASE: Fields = { grade: GRADE0, anim: ANIM0, style: STYLE0, background: { kind: "", color: "", blur: 0 }, crop: { l: 0, t: 0, r: 0, b: 0 } };

/** 关键帧时间乘多少：比原片段短时按比例压进来，一样长或更长时不变。老预设没记时长，用最后一个关键帧的时间代替 */
function keyScale(p: Preset, durationUs: number): number {
  const from = p.durationUs || Math.max(0, ...Object.values(p.parts).flatMap((v) => ((v?.keyframes as Keyframe[]) || []).map((k) => k.atUs)));
  return from > durationUs ? durationUs / from : 1;
}

/** 附着的特效每套一次都换新编号；时间和自己的关键帧跟着片段一起压缩 */
const freshFx = (list: Clip[], k: number): Clip[] => list.map((f) => ({
  ...structuredClone(f), id: `c_${Math.random().toString(36).slice(2, 12)}`, startUs: Math.round(f.startUs * k), durationUs: Math.round(f.durationUs * k),
  ...(f.keyframes && { keyframes: f.keyframes.map((x) => ({ ...x, atUs: Math.round(x.atUs * k) })) }),
}));

/** 套到一段上要改的字段；能用上的部分一个都没有时返回空 */
export function patchFor(p: Preset, c: Clip, t: Pick<Track, "kind">): Fields | undefined {
  const patch: Fields = {};
  const k1 = keyScale(p, c.durationUs);
  let keys: Keyframe[] | undefined;
  for (const { id, fields, keys: owned } of PARTS) {
    const v = p.parts[id];
    if (!v || !fits(id, c, t)) continue;
    for (const [k, d] of Object.entries(fields)) {
      if (id === "picture" && TEXT.has(c.kind) && k !== "transform") continue; // 文字只有位置和大小
      const val = v[k] ?? d;
      patch[k] = BASE[k] ? (val ? { ...(BASE[k] as Fields), ...(val as Fields) } : k === "grade" ? GRADE0 : null) : k === "fx" ? freshFx(val as Clip[], k1) : k === "transform" ? { ...(d as Fields), ...(val as Fields) } : val;
    }
    if (owned) {
      keys = (keys ?? c.keyframes ?? []).filter((k) => !owned.includes(k.property));
      for (const k of (v.keyframes as Keyframe[]) || []) {
        if (TEXT.has(c.kind) && k.property.startsWith("mask")) continue;
        keys.push({ ...k, atUs: Math.round(k.atUs * k1) });
      }
    }
  }
  if (!Object.keys(patch).length) return undefined;
  if (keys && (keys.length || c.keyframes?.length)) patch.keyframes = keys;
  return patch;
}

/** 套到几段上，一步撤销。蒙版在引擎里按项合并，先清掉旧的再写新的 */
export function applyOps(p: Preset, list: { clip: Clip; track: Pick<Track, "kind" | "locked"> }[]): { ops: Op[]; ids: string[] } {
  const ops: Op[] = [], ids: string[] = [];
  for (const { clip, track } of list) {
    const patch = track.locked ? undefined : patchFor(p, clip, track);
    if (!patch) continue;
    if (patch.mask && clip.mask) ops.push({ type: "set_clip", args: { clipId: clip.id, patch: { mask: null } } });
    ops.push({ type: "set_clip", args: { clipId: clip.id, patch } });
    ids.push(clip.id);
  }
  return { ops, ids };
}
