// 入场转场：「没有这一段」和「有这一段」两幅画面之间的过渡，算法和导出用的 FFmpeg xfade 一致。
// 紧挨着的上一段在转场期间继续播出点之后的素材，素材不够停在最后一帧；规则同引擎 render.go。
import type { Clip, Track } from "@/lib/types";

const SLACK = 1000;
const end = (c: Clip) => c.startUs + c.durationUs;

function joined(c: Clip, next: Clip) {
  return c !== next && (next.transitionIn?.durationUs || 0) > 0 && Math.abs(next.startUs - end(c)) <= SLACK;
}

/** t 时刻要画的片段，按先后。正在转场的，紧挨着的上一段也算上，垫在底下 */
export function visibleAt(track: Track, t: number) {
  const now = track.clips.filter((c) => t >= c.startUs && t < end(c));
  if (track.kind !== "video") return now;
  return now.flatMap((c) => {
    const under = transitionAt(c, t) === null ? undefined : before(track, c);
    return under && !now.includes(under) ? [under, c] : [c];
  });
}

/** 紧挨着的上一段 */
export const before = (track: Track, c: Clip) => track.clips.find((p) => joined(p, c));

/** 转场进度 0..1；不在转场里是 null */
export function transitionAt(c: Clip, t: number) {
  const d = Math.min(c.transitionIn?.durationUs || 0, c.durationUs), k = (t - c.startUs) / d;
  return d > 0 && k >= 0 && k < 1 ? k : null;
}

const smooth = (a: number, b: number, x: number) => {
  const v = Math.max(0, Math.min(1, (x - a) / (b - a)));
  return v * v * (3 - 2 * v);
};

const sheets: HTMLCanvasElement[] = [];
function sheet(i: number, w: number, h: number) {
  const cv = (sheets[i] ||= document.createElement("canvas"));
  if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; }
  const g = cv.getContext("2d")!;
  g.setTransform(1, 0, 0, 1, 0, 0);
  g.globalAlpha = 1;
  return { cv, g };
}

/** 在 ctx 上画出转场进度 k 的画面。draw 照常画这一段（不带转场）。clear：底是透明的（复合片段里面），两幅按透明度相加，不叠出多余的颜色 */
export function drawTransition(ctx: CanvasRenderingContext2D, kind: string, k: number, draw: () => void, clear = false) {
  const { width: w, height: h } = ctx.canvas;
  const a = sheet(0, w, h), b = sheet(1, w, h);
  a.g.drawImage(ctx.canvas, 0, 0);
  draw();
  b.g.drawImage(ctx.canvas, 0, 0);
  const p = 1 - k;
  ctx.save();
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.globalCompositeOperation = "source-over";
  ctx.filter = "none";
  const put = (src: HTMLCanvasElement, alpha: number) => { ctx.globalAlpha = alpha; ctx.drawImage(src, 0, 0); };
  if (clear) ctx.clearRect(0, 0, w, h);
  if (kind === "wipe_left" || kind === "wipe_right") {
    put(a.cv, 1);
    ctx.beginPath();
    ctx.rect(kind === "wipe_left" ? 0 : w * p, 0, w * k, h);
    ctx.clip();
    if (clear) ctx.clearRect(0, 0, w, h);
    put(b.cv, 1);
  } else if (kind === "fade_black" || kind === "flash") {
    const wa = p * smooth(0.8, 1, p), wb = k * (1 - smooth(0.2, 1, p));
    ctx.fillStyle = kind === "flash" ? "#fff" : "#000";
    ctx.fillRect(0, 0, w, h);
    put(a.cv, wa / (1 - wb));
    put(b.cv, wb);
  } else if (kind === "zoom") {
    const z = smooth(0.5, 1, p), sw = Math.max(1, w * z), sh = Math.max(1, h * z);
    ctx.drawImage(a.cv, (w - sw) / 2, (h - sh) / 2, sw, sh, 0, 0, w, h);
    put(b.cv, 1 - smooth(0, 0.5, p));
  } else if (kind === "glitch") {
    const size = (2 * (Math.ceil(Math.min(k, p) * 50) / 50) * Math.min(w, h)) / 20;
    put(a.cv, 1);
    put(b.cv, k);
    if (size > 1) { // 每块取中心那个点的颜色
      const mid = sheet(2, w, h), cols = Math.ceil(w / size), rows = Math.ceil(h / size), small = sheet(3, cols, rows);
      mid.g.drawImage(ctx.canvas, 0, 0);
      small.g.imageSmoothingEnabled = false;
      small.g.drawImage(mid.cv, 0, 0, cols * size, rows * size, 0, 0, cols, rows);
      ctx.globalAlpha = 1;
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(small.cv, 0, 0, cols * size, rows * size);
    }
  } else if (clear) {
    ctx.globalCompositeOperation = "lighter";
    put(a.cv, 1 - k);
    put(b.cv, k);
  } else {
    put(a.cv, 1);
    put(b.cv, k);
  }
  ctx.restore();
}
