// 关键帧与曲线变速的求值：与引擎 internal/cut/anim.go 同一套算法（testdata/anim_vectors.json 逐项对照），
// 保证预览与导出一致。时间单位均为微秒；local 为相对片段起点的时间线时间。
import type { Clip, Keyframe, KeyProp, RampPoint, SpeedRamp } from "@/lib/types";
import { clampMaskProp, maskBase } from "./mask/shape.ts";

export const KEY_PROPS: KeyProp[] = ["x", "y", "scale", "rotation", "opacity", "volume"];

export const EASES: { id: string; name: string }[] = [
  { id: "linear", name: "线性" },
  { id: "inout", name: "缓入缓出" },
  { id: "in", name: "缓入" },
  { id: "out", name: "缓出" },
  { id: "hold", name: "定格" },
];

export function normEase(e?: string): string {
  switch ((e || "").trim().toLowerCase()) {
    case "in": case "ease-in": case "easein": return "in";
    case "out": case "ease-out": case "easeout": return "out";
    case "inout": case "in-out": case "ease-in-out": case "easeinout": case "smooth": return "inout";
    case "hold": case "step": case "constant": return "hold";
  }
  return "linear";
}

export function easeK(e: string, k: number): number {
  switch (e) {
    case "in": return k * k;
    case "out": return 1 - (1 - k) * (1 - k);
    case "inout": return k < 0.5 ? 2 * k * k : 1 - ((-2 * k + 2) * (-2 * k + 2)) / 2;
    case "hold": return 0;
  }
  return k;
}

export function clampProp(prop: string, v: number): number {
  switch (prop) {
    case "opacity": return Math.max(0, Math.min(1, v));
    case "scale": return Math.max(0, Math.min(20, v));
    case "volume": return Math.max(0, Math.min(4, v));
    case "x": case "y": return Math.max(-10, Math.min(10, v));
    case "rotation": return Math.max(-3600, Math.min(3600, v));
  }
  return clampMaskProp(prop, v);
}

export function propKeys(c: Clip, prop: string): Keyframe[] {
  const out = (c.keyframes || []).filter((k) => k.property === prop);
  return out.map((k, i) => [k, i] as const).sort((a, b) => a[0].atUs - b[0].atUs || a[1] - b[1]).map((x) => x[0]);
}

export function hasKeys(c: Clip, ...props: string[]): boolean {
  return (c.keyframes || []).some((k) => props.includes(k.property));
}

export function baseValue(c: Clip, prop: string): number {
  const t = c.transform;
  switch (prop) {
    case "x": return t?.x || 0;
    case "y": return t?.y || 0;
    case "scale": return t?.scale ?? 1;
    case "rotation": return t?.rotation || 0;
    case "opacity": return t?.opacity ?? 1;
    case "volume": return c.volume ?? 1;
  }
  return maskBase(c.mask, prop);
}

function keysValue(keys: Keyframe[], local: number): number {
  if (local <= keys[0].atUs) return keys[0].value;
  const last = keys[keys.length - 1];
  if (local >= last.atUs) return last.value;
  for (let i = 0; i < keys.length - 1; i++) {
    const a = keys[i], b = keys[i + 1];
    if (local < b.atUs) {
      if (b.atUs === a.atUs) return b.value;
      const k = (local - a.atUs) / (b.atUs - a.atUs);
      return a.value + (b.value - a.value) * easeK(normEase(a.ease), k);
    }
  }
  return last.value;
}

/** 属性在片段内 local 时刻的值：有关键帧按关键帧，否则为静态值（未限幅，与引擎一致）。 */
export function animValue(c: Clip, prop: string, local: number): number {
  const keys = propKeys(c, prop);
  if (!keys.length) return baseValue(c, prop);
  return keysValue(keys, local);
}

/** 预览用：限幅后的值 */
export function animClamped(c: Clip, prop: string, local: number): number {
  return clampProp(prop, animValue(c, prop, local));
}

// ---------- 曲线变速 ----------

export const RAMP_PRESETS: Record<string, RampPoint[]> = {
  montage: [{ t: 0, speed: 1.6 }, { t: 0.25, speed: 0.6 }, { t: 0.5, speed: 1.6 }, { t: 0.75, speed: 0.6 }, { t: 1, speed: 1.6 }],
  hero: [{ t: 0, speed: 2 }, { t: 0.4, speed: 0.3 }, { t: 0.6, speed: 0.3 }, { t: 1, speed: 2 }],
  bullet: [{ t: 0, speed: 1.5 }, { t: 0.3, speed: 1.5 }, { t: 0.45, speed: 0.2 }, { t: 0.75, speed: 0.2 }, { t: 1, speed: 1.5 }],
  jump: [{ t: 0, speed: 1 }, { t: 0.42, speed: 1 }, { t: 0.5, speed: 5 }, { t: 0.58, speed: 1 }, { t: 1, speed: 1 }],
  flash_in: [{ t: 0, speed: 5 }, { t: 0.3, speed: 1 }, { t: 1, speed: 1 }],
  flash_out: [{ t: 0, speed: 1 }, { t: 0.7, speed: 1 }, { t: 1, speed: 5 }],
};

export const RAMP_NAMES: { id: string; name: string }[] = [
  { id: "montage", name: "蒙太奇" },
  { id: "hero", name: "英雄时刻" },
  { id: "bullet", name: "子弹时间" },
  { id: "jump", name: "跳接" },
  { id: "flash_in", name: "闪进" },
  { id: "flash_out", name: "闪出" },
];

const MIN_RAMP = 0.1, MAX_RAMP = 10, MAX_PTS = 16;

export function normRampPoints(r?: SpeedRamp | null): RampPoint[] | null {
  if (!r) return null;
  let pts: RampPoint[];
  if (r.points && r.points.length) pts = r.points.map((p) => ({ ...p }));
  else if (r.preset && RAMP_PRESETS[r.preset]) pts = RAMP_PRESETS[r.preset].map((p) => ({ ...p }));
  else if ((r.startSpeed || 0) > 0 && (r.endSpeed || 0) > 0) {
    const mid = (r.midSpeed || 0) > 0 ? r.midSpeed! : (r.startSpeed! + r.endSpeed!) / 2;
    pts = [{ t: 0, speed: r.startSpeed! }, { t: 0.5, speed: mid }, { t: 1, speed: r.endSpeed! }];
  } else return null;
  let ok = pts
    .filter((p) => !Number.isNaN(p.t) && !Number.isNaN(p.speed) && p.speed > 0)
    .map((p) => ({ t: Math.max(0, Math.min(1, p.t)), speed: Math.max(MIN_RAMP, Math.min(MAX_RAMP, p.speed)) }));
  if (!ok.length) return null;
  ok = ok.map((p, i) => [p, i] as const).sort((a, b) => a[0].t - b[0].t || a[1] - b[1]).map((x) => x[0]);
  if (ok[0].t > 0) ok.unshift({ t: 0, speed: ok[0].speed });
  if (ok[ok.length - 1].t < 1) ok.push({ t: 1, speed: ok[ok.length - 1].speed });
  if (ok.length > MAX_PTS) ok = [...ok.slice(0, MAX_PTS - 1), ok[ok.length - 1]];
  return ok;
}

export function rampSpeedAt(pts: RampPoint[], u: number): number {
  if (u <= pts[0].t) return pts[0].speed;
  for (let i = 0; i < pts.length - 1; i++) {
    const a = pts[i], b = pts[i + 1];
    if (u < b.t) {
      if (b.t <= a.t) return b.speed;
      return a.speed + ((b.speed - a.speed) * (u - a.t)) / (b.t - a.t);
    }
  }
  return pts[pts.length - 1].speed;
}

export function rampIntegral(pts: RampPoint[], u: number): number {
  if (u <= 0) return u * pts[0].speed;
  let area = 0;
  for (let i = 0; i < pts.length - 1; i++) {
    const a = pts[i], b = pts[i + 1];
    if (u <= a.t) break;
    const hi = Math.min(u, b.t);
    const w = hi - a.t;
    if (w > 0 && b.t > a.t) {
      const sh = a.speed + ((b.speed - a.speed) * w) / (b.t - a.t);
      area += ((a.speed + sh) / 2) * w;
    }
  }
  const last = pts[pts.length - 1];
  if (u > last.t) area += (u - last.t) * last.speed;
  return area;
}

export function rampArea(pts: RampPoint[]) {
  return rampIntegral(pts, 1);
}

export function clipRamp(c: Clip): RampPoint[] | null {
  return c.ramp ? normRampPoints(c.ramp) : null;
}

function constSpeed(c: Clip) {
  return c.speed > 0 ? c.speed : 1;
}

export function sourceSpan(c: Clip) {
  return Math.trunc(c.durationUs * constSpeed(c));
}

/** 片段内 local 对应、自入点起的正向素材时长 */
export function srcOffset(c: Clip, local: number): number {
  const pts = clipRamp(c);
  if (pts && c.durationUs > 0) return c.durationUs * rampIntegral(pts, local / c.durationUs);
  return local * constSpeed(c);
}

export function speedAt(c: Clip, local: number): number {
  const pts = clipRamp(c);
  if (pts && c.durationUs > 0) return rampSpeedAt(pts, local / c.durationUs);
  return constSpeed(c);
}

/** 片段内 local 对应的素材时间（微秒），已考虑倒放 */
export function srcAt(c: Clip, local: number): number {
  const off = srcOffset(c, local);
  if (c.reversed) return c.inUs + sourceSpan(c) - off;
  return c.inUs + off;
}
