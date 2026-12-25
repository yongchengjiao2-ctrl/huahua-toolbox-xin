// 片段画在画布的哪里。和 Player 的 drawVisual、textdraw 的 drawText 用同一套位置和缩放，选框才对得上。
import type { Clip, Project, Track } from "@/lib/types";
import { timelineEnd } from "@/lib/store";
import { US } from "@/lib/util";
import { animClamped } from "../anim";
import { withAnim } from "../clipanim";
import { maskAt } from "../mask/draw";
import { maskAlpha, maskDist, maskGeo } from "../mask/shape";
import { textInk, textMotion } from "../textdraw";

/** 画布上的一个矩形（CSS 像素）：中心、宽高、角度；ax、ay 是锚点，缩放和旋转都绕着它 */
export interface Box { cx: number; cy: number; w: number; h: number; rot: number; ax: number; ay: number }
export interface Hit { clip: Clip; track: Track; box: Box }

/** 视频、图片解码后的实际大小，Player 每次画的时候记下来 */
export const drawnSize = new Map<string, readonly [number, number]>();

export const isText = (c: Clip) => c.kind === "text" || c.kind === "caption";
export const onStage = (c: Clip) => isText(c) || c.kind === "video" || c.kind === "image" || c.kind === "freeze" || c.kind === "solid" || c.kind === "compound";

/** 播放器此刻画的是哪一刻：停在结尾时画最后一帧 */
export function shownAt(p: Project, t: number) {
  const end = timelineEnd(p);
  return end > 0 && t >= end ? Math.max(0, end - US / (p.fps || 30) / 2) : t;
}

let pen: CanvasRenderingContext2D | null = null;
export const measurePen = () => (pen ||= document.createElement("canvas").getContext("2d")!);

/** 片段内容在自己坐标里的范围，原点是锚点，没有算缩放 */
function contentRect(c: Clip, t: number, W: number, H: number, p: Project) {
  if (isText(c)) return textInk(measurePen(), c, textMotion(c, t, H).text || c.text || "", H);
  let w = W, h = H;
  if (c.kind !== "solid") {
    const m = p.media.find((x) => x.id === c.mediaId), [mw, mh] = drawnSize.get(c.id) || [m?.width || W, m?.height || H], cr = c.crop;
    const sw = mw * (1 - (cr ? cr.l + cr.r : 0)), sh = mh * (1 - (cr ? cr.t + cr.b : 0)), fit = Math.min(W / sw, H / sh);
    w = sw * fit; h = sh * fit;
  }
  return { l: -w / 2, t: -h / 2, r: w / 2, b: h / 2 };
}

export function clipBox(c0: Clip, t: number, W: number, H: number, p: Project): Box {
  const c = withAnim(c0), kv = (k: string) => animClamped(c, k, t - c.startUs), q = contentRect(c, t, W, H, p);
  const mo = isText(c) ? textMotion(c, t, H) : undefined;
  // 「弹出」刚开始时字缩成一个点，这时框住它展开后的位置
  const k = kv("scale") * (mo && mo.scale > 0.3 ? mo.scale : 1), rot = kv("rotation"), a = (rot * Math.PI) / 180;
  const ax = W / 2 + (kv("x") * W) / 2, ay = H / 2 - (kv("y") * H) / 2 + (mo?.dy || 0);
  const ox = ((q.l + q.r) / 2) * k * (c.transform.flipX ? -1 : 1), oy = ((q.t + q.b) / 2) * k * (c.transform.flipY ? -1 : 1);
  return { cx: ax + ox * Math.cos(a) - oy * Math.sin(a), cy: ay + ox * Math.sin(a) + oy * Math.cos(a), w: (q.r - q.l) * k, h: (q.b - q.t) * k, rot, ax, ay };
}

/** 转正以后的外接范围 */
export function bounds(b: Box) {
  const a = (b.rot * Math.PI) / 180, hw = (Math.abs(b.w * Math.cos(a)) + Math.abs(b.h * Math.sin(a))) / 2, hh = (Math.abs(b.w * Math.sin(a)) + Math.abs(b.h * Math.cos(a))) / 2;
  return { l: b.cx - hw, r: b.cx + hw, t: b.cy - hh, b: b.cy + hh };
}

export function inside(b: Box, x: number, y: number, pad = 0) {
  const a = (-b.rot * Math.PI) / 180, dx = x - b.cx, dy = y - b.cy;
  return Math.abs(dx * Math.cos(a) - dy * Math.sin(a)) <= b.w / 2 + pad && Math.abs(dx * Math.sin(a) + dy * Math.cos(a)) <= b.h / 2 + pad;
}

/** 这一点被蒙版抠掉了，看到的是下层 */
function cutAway(c0: Clip, b: Box, t: number, x: number, y: number) {
  if (!c0.mask || isText(c0)) return false;
  const c = withAnim(c0), a = (-b.rot * Math.PI) / 180, dx = x - b.cx, dy = y - b.cy, g = maskGeo(maskAt(c, t - c.startUs), b.w, b.h);
  return maskAlpha(g, maskDist(g, dx * Math.cos(a) - dy * Math.sin(a) + b.w / 2, dx * Math.sin(a) + dy * Math.cos(a) + b.h / 2)) < 26;
}

/** 这一点上有哪些片段，最上层在前。隐藏、锁定的轨道点不到；locked 为真时只找锁定的，用来提示原因 */
export function hitsAt(p: Project, t: number, x: number, y: number, W: number, H: number, locked = false): Hit[] {
  const out: Hit[] = [];
  for (const track of p.tracks) {
    if (track.hidden || !!track.locked !== locked) continue;
    for (const clip of [...track.clips].reverse()) {
      if (!onStage(clip) || t < clip.startUs || t >= clip.startUs + clip.durationUs) continue;
      const box = clipBox(clip, t, W, H, p);
      if (inside(box, x, y, isText(clip) ? 5 : 0) && !cutAway(clip, box, t, x, y)) out.push({ clip, track, box });
    }
  }
  return out;
}

/** 九宫格对齐：把片段的外接范围贴到画布的左 / 中 / 右、上 / 中 / 下，返回位置要加多少。文字离边留一点空 */
export function alignTo(c: Clip, t: number, p: Project, col: -1 | 0 | 1, row: -1 | 0 | 1) {
  const W = p.width, H = p.height, b = bounds(clipBox(c, t, W, H, p)), gap = isText(c) ? Math.min(W, H) * 0.04 : 0;
  const now = withAnim(c), kv = (k: string) => animClamped(now, k, t - c.startUs);
  return {
    dx: col === 0 ? -kv("x") : (col < 0 ? gap - b.l : W - gap - b.r) / (W / 2),
    dy: row === 0 ? -kv("y") : -(row < 0 ? gap - b.t : H - gap - b.b) / (H / 2),
  };
}
