// 声音片段上直接调：两端上角的圆点拖出淡入、淡出，波形上的横线上下拖是音量。
// 只有已经选中的片段才能调，没选中时按哪里都是选中和移动；横线上先往左右拖仍是移动片段。
import { isCompound } from "@/lib/compound";
import type { Clip, Op, Project, Track } from "@/lib/types";
import { US } from "@/lib/util";
import { animClamped, propKeys } from "../anim";
import { DB_MAX, DB_MIN, toDb, toGain } from "../db";
import { hasSound } from "./clips";
import { fadeFactor } from "./level";
import type { Patches } from "../stage/live";

export interface Box { x: number; y: number; w: number; h: number; /** 底部被特效条占了多高，音量线让到它上面 */ up?: number }
export type Part = "in" | "out" | "vol";

const MIN_W = 52, MIN_H = 30, DOT = 4, INSET = 11;
/** 太窄、太矮时收起 */
export const roomy = (b: Box) => b.w >= MIN_W && b.h >= MIN_H;

// 横线的高度（画面轨上的复合片段只用底下一截，不占着中间）：推子的刻度，0 分贝在中间偏上，越往下越密
const lineY = (b: Box, gain: number, h = b.h - (b.up || 0)) => b.y + h - 2 - Math.cbrt(Math.min(4, Math.max(0, gain)) / 4) * Math.min(23, h - 16);
const dotX = (b: Box, c: Clip, side: "in" | "out") => {
  const px = ((side === "in" ? c.fadeInUs : c.fadeOutUs) || 0) * (b.w / Math.max(1, c.durationUs)), d = Math.min(b.w - INSET, Math.max(INSET, px));
  return side === "in" ? b.x + d : b.x + b.w - d;
};

/** 指着哪个把手。边缘 7 像素留给修剪 */
export function soundHit(c: Clip, b: Box, x: number, y: number): Part | undefined {
  if (!roomy(b) || x < b.x + 7 || x > b.x + b.w - 7) return undefined;
  if (y <= b.y + 13) {
    const a = Math.abs(x - dotX(b, c, "in")), z = Math.abs(x - dotX(b, c, "out"));
    if (Math.min(a, z) <= 7) return a <= z ? "in" : "out";
  }
  const at = ((x - b.x) / b.w) * c.durationUs;
  return Math.abs(y - lineY(b, animClamped(c, "volume", at))) <= 4 ? "vol" : undefined;
}

export interface SoundDrag { part: Part; clip: Clip; /** 一起改的，含 clip */ all: Clip[]; x0: number; y0: number; /** 已经分清是在拖把手 */ on: boolean; patches: Patches; say: string; /** 按下的地方离这一行上下边各多远；出了这一行就改成换轨道 */ room?: { up: number; down: number } }

/** 能在时间线上直接调声音的：声音轨上的片段，以及带声音的复合片段 */
export const tunable = (p: Project, t: Track, c: Clip) => (t.kind === "audio" && (c.kind === "audio" || isCompound(c))) || (t.kind === "video" && isCompound(c) && hasSound(p, c));
/** 选中的、没锁的里面能调的 */
export const soundsOf = (p: Project, ids: string[]) => p.tracks.filter((t) => !t.locked).flatMap((t) => t.clips.filter((c) => ids.includes(c.id) && tunable(p, t, c)));

/** 音量曲线整体乘一个倍数：有关键帧时每个都乘，形状不变；最高点不超过 +12 分贝 */
function scaled(c: Clip, k: number): Record<string, unknown> {
  const keys = propKeys(c, "volume");
  if (!keys.length) return { volume: Math.min(toGain(DB_MAX), (c.volume ?? 1) * k) };
  const top = Math.max(...keys.map((x) => x.value)), m = top > 0 ? Math.min(k, toGain(DB_MAX) / top) : 1;
  return { keyframes: (c.keyframes || []).map((x) => (x.property === "volume" ? { ...x, value: x.value * m } : x)) };
}
const peakOf = (c: Clip) => { const keys = propKeys(c, "volume"); return keys.length ? Math.max(...keys.map((x) => x.value)) : c.volume ?? 1; };

// 拖动时每像素 0.5 分贝；−20 以下每像素 2 分贝，往下一拉就能到静音
const KNEE = -20;
const toPx = (db: number) => (db >= KNEE ? -db * 2 : -KNEE * 2 + (KNEE - db) / 2);
const fromPx = (px: number) => (px <= -KNEE * 2 ? -px / 2 : KNEE - (px + KNEE * 2) * 2);

const sayDb = (g: number) => (g <= 0 ? "静音" : `${toDb(g) > 0.04 ? "+" : ""}${toDb(g).toFixed(1).replace("-", "−")} dB`);
const many = (n: number) => (n > 1 ? ` · ${n} 段` : "");
export const maxFade = (c: Clip) => Math.min(10 * US, Math.floor(c.durationUs / 2));

/** 只能在这一行里拖：前十几像素照旧，越靠近行边走得越快，到边上正好是静音（往上是 +12 分贝） */
function inRow(dy: number, from: number, room?: SoundDrag["room"]) {
  if (!room) return dy;
  const down = dy > 0, a = Math.abs(dy), end = (down ? room.down : room.up) - 2, need = down ? toPx(DB_MIN) - toPx(from) + 1 : toPx(from) - toPx(DB_MAX), free = Math.min(13, end * 0.7);
  if (need <= end || a <= free) return dy;
  const k = Math.min(1, (a - free) / (end - free));
  return Math.sign(dy) * (a + (need - end) * k * k);
}

/** 拖到 (x, y)：算出临时改动。fine：按住 Shift，慢十倍 */
export function dragSound(d: SoundDrag, x: number, y: number, pxPerUs: number, fine: boolean) {
  const slow = fine ? 0.1 : 1;
  d.patches = {};
  if (d.part === "vol") {
    const was = peakOf(d.clip), from = was > 0 ? Math.max(DB_MIN, toDb(was)) : DB_MIN;
    let db = Math.min(DB_MAX, fromPx(toPx(from) + (fine ? (y - d.y0) * slow : inRow(y - d.y0, from, d.room))));
    if (!fine && Math.abs(db) < 0.8) db = 0; // 0 分贝附近吸住
    db = Math.round(db * 10) / 10;
    const to = db < DB_MIN ? 0 : toGain(db);
    for (const c of d.all) {
      if (c.id === d.clip.id && was <= 0) d.patches[c.id] = propKeys(c, "volume").length ? {} : { volume: to };
      else d.patches[c.id] = scaled(c, was > 0 ? to / was : 1);
    }
    const g = d.patches[d.clip.id], now = propKeys(d.clip, "volume").length ? peakOf({ ...d.clip, ...g } as Clip) : (g.volume as number) ?? 0;
    d.say = `${propKeys(d.clip, "volume").length ? "最高处 " : "音量 "}${sayDb(now)}${many(d.all.length)}`;
    return;
  }
  const key = d.part === "in" ? "fadeInUs" : "fadeOutUs", to = d.part === "in" ? 1 : -1;
  const own = Math.max(0, Math.min(maxFade(d.clip), (d.clip[key] || 0) + ((x - d.x0) * to * slow) / pxPerUs));
  const us = Math.round(own / 10_000) * 10_000; // 百分之一秒一格
  for (const c of d.all) d.patches[c.id] = { [key]: Math.min(us, maxFade(c)) };
  d.say = `${d.part === "in" ? "淡入" : "淡出"} ${(us / US).toFixed(2)} 秒${many(d.all.length)}`;
}

/** 松手要提交的操作；没有变化时为空 */
export function dragOps(d: SoundDrag): Op[] {
  return d.all.filter((c) => Object.entries(d.patches[c.id] || {}).some(([k, v]) => JSON.stringify(v) !== JSON.stringify((c as unknown as Record<string, unknown>)[k] ?? (k === "volume" ? 1 : 0))))
    .map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: d.patches[c.id] } }));
}
export const dragLabel = (d: SoundDrag) => (d.part === "vol" ? "音量" : d.part === "in" ? "淡入" : "淡出");

/** 双击还原：音量回到 0 分贝（有关键帧时最高处回到 0），淡入淡出清掉 */
export function resetOps(all: Clip[], part: Part): Op[] {
  const patch = (c: Clip): Record<string, unknown> => part === "in" ? { fadeInUs: 0 } : part === "out" ? { fadeOutUs: 0 } : propKeys(c, "volume").length ? (peakOf(c) > 0 ? scaled(c, 1 / peakOf(c)) : {}) : { volume: 1 };
  return all.map((c) => ({ c, p: patch(c) })).filter(({ c, p }) => Object.keys(p).length && dragOps({ part, clip: c, all: [c], x0: 0, y0: 0, on: true, patches: { [c.id]: p }, say: "" }).length)
    .map(({ c, p }) => ({ type: "set_clip", args: { clipId: c.id, patch: p } }));
}

/** 画在片段上面：音量线、淡化曲线；选中的再画圆点 */
export function drawHandles(ctx: CanvasRenderingContext2D, c: Clip, b: Box, selected: boolean, active?: Part) {
  if (!roomy(b)) return;
  const ppx = b.w / Math.max(1, c.durationUs), keys = propKeys(c, "volume").length > 0;
  const from = Math.max(0, -b.x), to = Math.min(b.w, ctx.canvas.width - b.x);
  if (to <= from) return;
  ctx.save();
  ctx.beginPath();
  ctx.rect(b.x, b.y, b.w, b.h);
  ctx.clip();
  // 淡化曲线：从最响处往两头落下
  ctx.strokeStyle = selected ? "rgba(255,255,255,0.75)" : "rgba(255,255,255,0.35)";
  ctx.lineWidth = 1;
  for (const side of ["in", "out"] as const) {
    const us = (side === "in" ? c.fadeInUs : c.fadeOutUs) || 0;
    if (!us) continue;
    const e = side === "in" ? b.x : b.x + b.w, k = side === "in" ? 1 : -1;
    ctx.beginPath();
    for (let i = 0; i <= 12; i++) {
      const at = side === "in" ? (us * i) / 12 : c.durationUs - (us * i) / 12, px = e + (k * us * ppx * i) / 12;
      const py = b.y + b.h - 1 - fadeFactor(c, at) * (b.h - 1 - 4.5);
      if (i) ctx.lineTo(px, py); else ctx.moveTo(px, py);
    }
    ctx.stroke();
  }
  // 音量线
  ctx.strokeStyle = active === "vol" ? "#ffffff" : selected ? "rgba(255,255,255,0.9)" : "rgba(255,255,255,0.28)";
  ctx.lineWidth = active === "vol" ? 2 : 1;
  ctx.beginPath();
  for (let q = from, first = true; first || q < to; q += keys ? 3 : to - from, first = false) {
    const y = lineY(b, animClamped(c, "volume", q / ppx));
    if (first) ctx.moveTo(b.x + q, y); else ctx.lineTo(b.x + q, y);
  }
  ctx.lineTo(b.x + to, lineY(b, animClamped(c, "volume", to / ppx)));
  ctx.stroke();
  if (selected) {
    for (const side of ["in", "out"] as const) {
      ctx.beginPath();
      ctx.arc(dotX(b, c, side), b.y + 6, active === side ? DOT + 1 : DOT, 0, Math.PI * 2);
      ctx.fillStyle = "#ffffff";
      ctx.fill();
      ctx.strokeStyle = "rgba(0,0,0,0.75)";
      ctx.lineWidth = 1.5;
      ctx.stroke();
    }
  }
  ctx.restore();
}

/** 拖动时的数值，跟着指针 */
export function drawSay(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, W: number) {
  ctx.save();
  ctx.font = '600 11px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  ctx.textBaseline = "middle";
  const w = ctx.measureText(text).width + 16, px = Math.max(4, Math.min(W - w - 4, x + 14)), py = Math.max(30, y - 34);
  ctx.fillStyle = "#f2f2f0";
  ctx.beginPath();
  ctx.roundRect(px, py, w, 22, 6);
  ctx.fill();
  ctx.fillStyle = "#0a0a0a";
  ctx.fillText(text, px + 8, py + 11.5);
  ctx.restore();
}
