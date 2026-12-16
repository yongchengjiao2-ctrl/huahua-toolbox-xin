import type { Clip, Keyframe } from "../lib/types.ts";
import { clampProp, hasKeys } from "./anim.ts";

// 片段动画（入场 / 出场 / 组合）展开成关键帧。与引擎 internal/cut/clipanim.go 同一套算法，
// scripts/check-anim.ts 用 testdata/anim_vectors.json 逐项对照。

const US = 1_000_000;

export const ANIM_IN: { id: string; name: string }[] = [
  { id: "fade_in", name: "渐显" }, { id: "zoom_in", name: "放大" }, { id: "zoom_out", name: "缩小" }, { id: "slide_left", name: "向左滑入" },
  { id: "slide_right", name: "向右滑入" }, { id: "slide_up", name: "向上滑入" }, { id: "slide_down", name: "向下滑入" },
  { id: "rotate_in", name: "旋转进入" }, { id: "pop", name: "弹入" },
];
export const ANIM_OUT: { id: string; name: string }[] = [
  { id: "fade_out", name: "渐隐" }, { id: "zoom_in", name: "放大消失" }, { id: "zoom_out", name: "缩小消失" }, { id: "slide_left", name: "向左滑出" },
  { id: "slide_right", name: "向右滑出" }, { id: "slide_up", name: "向上滑出" }, { id: "slide_down", name: "向下滑出" }, { id: "rotate_out", name: "旋转消失" },
];
export const ANIM_COMBO: { id: string; name: string }[] = [
  { id: "zoom_slow", name: "缓慢放大" }, { id: "zoom_slow_out", name: "缓慢缩小" }, { id: "pan_left", name: "镜头左移" },
  { id: "pan_right", name: "镜头右移" }, { id: "swing", name: "左右摇摆" }, { id: "float", name: "上下浮动" },
];

type AK = [number, number, string]; // at, value, ease
type Add = (prop: string, ...ks: AK[]) => void;

function inKeys(kind: string, d: number, b: Record<string, number>, add: Add) {
  const { scale: S, opacity: O, x: X, y: Y, rotation: R } = b;
  const fade = () => add("opacity", [0, 0, "out"], [d, O, ""]);
  switch (kind) {
    case "fade_in": fade(); break;
    case "zoom_in": add("scale", [0, S * 0.5, "out"], [d, S, ""]); fade(); break;
    case "zoom_out": add("scale", [0, S * 1.5, "out"], [d, S, ""]); fade(); break;
    case "slide_left": add("x", [0, X + 2, "out"], [d, X, ""]); break;
    case "slide_right": add("x", [0, X - 2, "out"], [d, X, ""]); break;
    case "slide_up": add("y", [0, Y - 2, "out"], [d, Y, ""]); break;
    case "slide_down": add("y", [0, Y + 2, "out"], [d, Y, ""]); break;
    case "rotate_in": add("rotation", [0, R - 180, "out"], [d, R, ""]); add("scale", [0, S * 0.3, "out"], [d, S, ""]); fade(); break;
    case "pop": { const m = Math.round(d * 0.7); add("scale", [0, 0, "out"], [m, S * 1.12, "inout"], [d, S, ""]); break; }
  }
}

function outKeys(kind: string, a: number, D: number, b: Record<string, number>, add: Add) {
  const { scale: S, opacity: O, x: X, y: Y, rotation: R } = b;
  const fade = () => add("opacity", [a, O, "in"], [D, 0, ""]);
  switch (kind) {
    case "fade_out": fade(); break;
    case "zoom_in": add("scale", [a, S, "in"], [D, S * 1.5, ""]); fade(); break;
    case "zoom_out": add("scale", [a, S, "in"], [D, S * 0.5, ""]); fade(); break;
    case "slide_left": add("x", [a, X, "in"], [D, X - 2, ""]); break;
    case "slide_right": add("x", [a, X, "in"], [D, X + 2, ""]); break;
    case "slide_up": add("y", [a, Y, "in"], [D, Y + 2, ""]); break;
    case "slide_down": add("y", [a, Y, "in"], [D, Y - 2, ""]); break;
    case "rotate_out": add("rotation", [a, R, "in"], [D, R + 180, ""]); add("scale", [a, S, "in"], [D, S * 0.3, ""]); fade(); break;
  }
}

/** 动画生成的关键帧（不含用户关键帧） */
export function animKeys(c: Clip): Keyframe[] {
  const a = c.anim;
  const D = c.durationUs;
  if (!a || D <= 0) return [];
  const tr = c.transform;
  const base: Record<string, number> = { x: tr.x, y: tr.y, scale: tr.scale, rotation: tr.rotation, opacity: tr.opacity };
  const gen: Record<string, AK[]> = {};
  const add: Add = (prop, ...ks) => { (gen[prop] ||= []).push(...ks); };
  if (a.combo) {
    const { scale: S, x: X, y: Y, rotation: R } = base;
    switch (a.combo) {
      case "zoom_slow": add("scale", [0, S, ""], [D, S * 1.15, ""]); break;
      case "zoom_slow_out": add("scale", [0, S * 1.15, ""], [D, S, ""]); break;
      case "pan_left":
      case "pan_right": {
        const d = a.combo === "pan_right" ? -0.15 : 0.15;
        add("scale", [0, S * 1.2, ""], [D, S * 1.2, ""]);
        add("x", [0, X + d, ""], [D, X - d, ""]);
        break;
      }
      case "swing":
      case "float": {
        let prop = "rotation", amp = 4, step = US / 2, b = R;
        if (a.combo === "float") { prop = "y"; amp = 0.03; step = (US * 6) / 10; b = Y; }
        let sign = 1;
        for (let at = 0; ; at += step) {
          if (at >= D) { add(prop, [D, b + sign * amp, ""]); break; }
          add(prop, [at, b + sign * amp, "inout"]);
          sign = -sign;
        }
        break;
      }
    }
  } else {
    let inn = a.in ? a.inUs || 0 : 0;
    let out = a.out ? a.outUs || 0 : 0;
    if (inn > D) inn = D;
    if (out > D - inn) out = D - inn;
    if (a.in && inn > 0) inKeys(a.in, inn, base, add);
    if (a.out && out > 0) outKeys(a.out, D - out, D, base, add);
  }
  const keys: Keyframe[] = [];
  for (const prop of ["x", "y", "scale", "rotation", "opacity"]) {
    if (!gen[prop]?.length || hasKeys(c, prop)) continue;
    for (const [at, v, ease] of gen[prop]) keys.push({ atUs: at, property: prop, value: clampProp(prop, v), ease });
  }
  return keys;
}

const cache = new WeakMap<Clip, Clip>();
/** 把动画展开进关键帧后的片段（只用于求值和绘制，不写回草稿）。按片段对象缓存。 */
export function withAnim(c: Clip): Clip {
  if (!c.anim) return c;
  let r = cache.get(c);
  if (!r) {
    const ks = animKeys(c);
    r = ks.length ? { ...c, keyframes: [...(c.keyframes || []), ...ks] } : c;
    cache.set(c, r);
  }
  return r;
}
