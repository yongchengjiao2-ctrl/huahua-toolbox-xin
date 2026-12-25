// 预览里的特效：和导出（引擎 internal/cut/fx_render.go）逐项对应。所有大小都按画布高度算。
import type { Clip } from "@/lib/types";
import { clipFx } from "@/lib/fx";
import { US } from "@/lib/util";
import { gradeCss } from "../looks";
import { maskAt, maskCanvas } from "../mask/draw";
import { withDraft } from "../mask/edit";

const sheets: HTMLCanvasElement[] = [];
/** 临时画布，清空后返回 */
function sheet(i: number, w: number, h: number) {
  const cv = (sheets[i] ||= document.createElement("canvas")), g = cv.getContext("2d")!;
  if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; } else { g.setTransform(1, 0, 0, 1, 0, 0); g.clearRect(0, 0, w, h); }
  g.globalAlpha = 1;
  g.globalCompositeOperation = "source-over";
  g.filter = "none";
  g.imageSmoothingEnabled = true;
  return { cv, g };
}

/** 锐化：canvas 没有原生锐化，用文档里的 SVG 卷积滤镜（强度分 10 档），与导出的 unsharp 接近 */
export function sharpenFilter(v: number): string {
  const lvl = Math.max(1, Math.min(10, Math.round(v * 10)));
  const id = `hh-sharpen-${lvl}`;
  if (!document.getElementById(id)) {
    let svg = document.getElementById("hh-fx-svg") as SVGSVGElement | null;
    if (!svg) {
      svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      svg.id = "hh-fx-svg";
      svg.setAttribute("width", "0");
      svg.setAttribute("height", "0");
      svg.style.position = "absolute";
      document.body.appendChild(svg);
    }
    const a = (lvl / 10) * 0.6;
    svg.insertAdjacentHTML("beforeend", `<filter id="${id}"><feConvolveMatrix order="3" preserveAlpha="true" kernelMatrix="0 ${-a} 0 ${-a} ${1 + 4 * a} ${-a} 0 ${-a} 0"/></filter>`);
  }
  return `url(#${id})`;
}

/** 暗角：与 FFmpeg vignette 同一条曲线（亮度 × cos⁴），按半对角线归一化。原点在画面正中 */
export function shadeCorners(ctx: CanvasRenderingContext2D, w: number, h: number, ang: number) {
  const g = ctx.createRadialGradient(0, 0, 0, 0, 0, Math.hypot(w, h) / 2);
  for (let i = 0; i <= 16; i++) {
    const d = i / 16, f = Math.pow(Math.cos(Math.min(Math.PI / 2, ang * d)), 4);
    g.addColorStop(d, `rgba(0,0,0,${(1 - f).toFixed(4)})`);
  }
  ctx.fillStyle = g;
  ctx.fillRect(-w / 2, -h / 2, w, h);
}
/** 调色里的暗角强度 → 角度 */
export const gradeAngle = (v: number) => 0.2 + v * 0.9;

/** 画面往外延伸 pad 像素，边上的颜色照着重复，模糊和错位时边缘才不会变黑 */
function extended(src: HTMLCanvasElement, w: number, h: number, pad: number) {
  const { cv, g } = sheet(2, w + 2 * pad, h + 2 * pad);
  g.imageSmoothingEnabled = false;
  for (const [sx, sw, dx, dw] of [[0, 1, 0, pad], [0, w, pad, w], [w - 1, 1, pad + w, pad]])
    for (const [sy, sh, dy, dh] of [[0, 1, 0, pad], [0, h, pad, h], [h - 1, 1, pad + h, pad]])
      if (dw && dh) g.drawImage(src, sx, sy, sw, sh, dx, dy, dw, dh);
  return cv;
}
function blurOnto(g: CanvasRenderingContext2D, src: HTMLCanvasElement, w: number, h: number, sigma: number) {
  if (sigma < 0.05) return void g.drawImage(src, 0, 0);
  const pad = Math.ceil(sigma * 3), from = extended(src, w, h, pad);
  g.filter = `blur(${sigma}px)`;
  g.drawImage(from, -pad, -pad);
  g.filter = "none";
}
/** draw 画好 w×h 的画面，模糊后叠到 g 上，边缘不变黑（背景填充用） */
export function blurred(g: CanvasRenderingContext2D, w: number, h: number, sigma: number, draw: (g: CanvasRenderingContext2D) => void) {
  const s = sheet(0, w, h);
  draw(s.g);
  blurOnto(g, s.cv, w, h, sigma);
}
/** 红、蓝两个通道往两边错开 d 像素 */
function splitOnto(g: CanvasRenderingContext2D, src: HTMLCanvasElement, w: number, h: number, d: number) {
  const pad = Math.ceil(d), from = extended(src, w, h, pad);
  g.fillStyle = "#000";
  g.fillRect(0, 0, w, h);
  for (const [color, dx] of [["#f00", -d], ["#0f0", 0], ["#00f", d]] as const) {
    const ch = sheet(3, w, h);
    ch.g.fillStyle = "#000"; // 先垫黑，不然透明的地方会被下面的纯色填满
    ch.g.fillRect(0, 0, w, h);
    ch.g.drawImage(from, dx - pad, -pad);
    ch.g.globalCompositeOperation = "multiply";
    ch.g.fillStyle = color;
    ch.g.fillRect(0, 0, w, h);
    g.globalCompositeOperation = "lighter";
    g.drawImage(ch.cv, 0, 0);
  }
  g.globalCompositeOperation = "destination-in"; // 透明的地方照旧透明
  g.drawImage(src, 0, 0);
  g.globalCompositeOperation = "source-over";
}

const grains = new Map<number, [HTMLCanvasElement, HTMLCanvasElement]>();
/** 颗粒：每个点随机变亮或变暗，最多 level（0..255）。真正的颗粒每帧都不同，只求疏密和轻重与成片一致。shape 用来还原透明的地方 */
function noiseOnto(g: CanvasRenderingContext2D, shape: HTMLCanvasElement, w: number, h: number, level: number, dot: number) {
  level = Math.max(1, Math.round(level));
  let tiles = grains.get(level);
  if (!tiles) {
    const n = 256, both = [0, 1].map(() => { const cv = document.createElement("canvas"); cv.width = cv.height = n; return cv; }) as [HTMLCanvasElement, HTMLCanvasElement];
    const im = both.map((cv) => cv.getContext("2d")!.createImageData(n, n));
    for (let i = 0; i < n * n; i++) {
      im[0].data[i * 4 + 3] = im[1].data[i * 4 + 3] = 255;
      const by = Math.random() < 0.5 ? 0 : 1;
      for (let c = 0; c < 3; c++) im[by].data[i * 4 + c] = Math.random() * (level + 1);
    }
    both.forEach((cv, i) => cv.getContext("2d")!.putImageData(im[i], 0, 0));
    tiles = both;
    if (grains.size > 12) grains.clear();
    grains.set(level, tiles);
  }
  const side = 256 * Math.max(1, dot), ox = Math.random() * side, oy = Math.random() * side;
  g.save();
  g.imageSmoothingEnabled = false;
  tiles.forEach((tile, i) => {
    g.globalCompositeOperation = i ? "difference" : "lighter"; // 一半的点加亮，一半减暗
    for (let y = -oy; y < h; y += side) for (let x = -ox; x < w; x += side) g.drawImage(tile, x, y, side, side);
  });
  g.globalCompositeOperation = "destination-in";
  g.drawImage(shape, 0, 0);
  g.restore();
}

/** 截取画面的一部分铺满：zoom 倍，ox、oy 是 -1..1 的偏移 */
function zoomOnto(g: CanvasRenderingContext2D, src: HTMLCanvasElement, w: number, h: number, sw: number, sh: number, ox = 0, oy = 0) {
  g.drawImage(src, ((w - sw) / 2) * (1 + ox), ((h - sh) / 2) * (1 + oy), sw, sh, 0, 0, w, h);
}

/** 马赛克：横竖各多少格，和引擎 mosaicGrid 一致 */
function mosaicOnto(g: CanvasRenderingContext2D, src: HTMLCanvasElement, w: number, h: number, block: number) {
  const cols = Math.max(1, Math.round(w / block)), rows = Math.max(1, Math.round(h / block));
  // 先拉到「格数 × 2 的整数次方」，再一次次正好缩一半，缩出来就是整格的平均颜色
  let n = 1;
  while (cols * n * 2 <= w * 1.5 && rows * n * 2 <= h * 1.5) n *= 2;
  let from = src, fw = w, fh = h, i = 3;
  for (; n >= 1; n /= 2) {
    const s = sheet(i, cols * n, rows * n);
    s.g.drawImage(from, 0, 0, fw, fh, 0, 0, cols * n, rows * n);
    from = s.cv; fw = cols * n; fh = rows * n;
    i = i === 3 ? 4 : 3;
  }
  g.imageSmoothingEnabled = false;
  g.drawImage(from, 0, 0, cols, rows, 0, 0, w, h);
  g.imageSmoothingEnabled = true;
}

/** 把 src 加上特效画到 g。H 是画布高；full 是成片画布高，取整的量按它算 */
function paint(g: CanvasRenderingContext2D, src: HTMLCanvasElement, f: Clip, sec: number, w: number, h: number, H: number, full: number): boolean {
  const kind = f.effects?.[0] || "", k = Math.max(0, Math.min(1, f.strength ?? 0.5)) / 0.5, px = H / full;
  if (kind === "filter" || kind === "adjust") {
    const gr = f.grade;
    g.filter = [gradeCss(gr, true), gr?.sharpen ? sharpenFilter(gr.sharpen) : ""].filter(Boolean).join(" ") || "none";
    g.drawImage(src, 0, 0);
    g.filter = "none";
    if (gr?.vignette) corners(g, w, h, gradeAngle(gr.vignette));
    return true;
  }
  if (k <= 0) return false;
  switch (kind) {
    case "blur": blurOnto(g, src, w, h, (H / 60) * k * k); return true;
    case "mosaic": mosaicOnto(g, src, w, h, (H / 24) * k); return true;
    case "glow":
      g.filter = `brightness(${1 + 0.08 * k}) contrast(${1 + 0.05 * k}) saturate(${1 + 0.3 * k})`;
      g.drawImage(src, 0, 0);
      g.filter = "none";
      return true;
    case "rgb": case "glitch":
      splitOnto(g, src, w, h, Math.round(Math.max(3, full / 180) * k * (kind === "glitch" ? 2 : 1)) * px);
      if (kind === "glitch") noiseOnto(g, src, w, h, 9 * k, px);
      return true;
    case "grain": g.drawImage(src, 0, 0); noiseOnto(g, src, w, h, 10 * k, px); return true;
    case "vignette": g.drawImage(src, 0, 0); corners(g, w, h, (Math.PI / 4) * Math.pow(k, 0.75)); return true;
    case "shake": { const m = 1 - 0.06 * k; zoomOnto(g, src, w, h, w * m, h * m, Math.sin(sec * 37), Math.cos(sec * 29)); return true; }
    case "pulse": { const z = 1 + 0.05 * k * Math.abs(Math.sin(Math.PI * sec)); zoomOnto(g, src, w, h, w / z, h / z); return true; }
  }
  return false;
}
function corners(g: CanvasRenderingContext2D, w: number, h: number, ang: number) {
  g.save();
  g.globalCompositeOperation = "source-atop";
  g.translate(w / 2, h / 2);
  shadeCorners(g, w, h, ang);
  g.restore();
}

/** 在 cv 上原地加一段特效；有区域时只改区域里面。clear：画面有透明的地方，区域边上按比例混合，不能叠上去 */
export function applyFx(cv: HTMLCanvasElement, f0: Clip, t: number, H: number, full: number, clear = false) {
  const f = withDraft(f0), w = cv.width, h = cv.height, src = sheet(0, w, h), out = sheet(1, w, h), g = cv.getContext("2d")!;
  src.g.drawImage(cv, 0, 0);
  if (!paint(out.g, src.cv, f, t / US, w, h, H, full)) return;
  const mask = f.mask && maskCanvas(f, maskAt(f, t - f.startUs), w, h);
  if (mask) {
    out.g.globalCompositeOperation = "destination-in";
    out.g.drawImage(mask, 0, 0, w, h);
    out.g.globalCompositeOperation = "source-over";
  }
  g.save();
  g.setTransform(1, 0, 0, 1, 0, 0);
  g.globalAlpha = 1;
  g.filter = "none";
  if (mask && clear) {
    g.globalCompositeOperation = "destination-out";
    g.drawImage(mask, 0, 0, w, h);
  }
  g.globalCompositeOperation = !mask ? "copy" : clear ? "lighter" : "source-over";
  g.drawImage(out.cv, 0, 0);
  g.restore();
}

const frameOf = (us: number, fps: number) => Math.round((us * fps) / US);
/** t 时刻在不在 [a, b) 里：和导出一样按帧算 */
export function fxOn(f: Clip, t: number, fps: number): boolean {
  const n = Math.floor((t * fps) / US + 0.02), host = f.host;
  const last = host && f.startUs + f.durationUs >= host.startUs + host.durationUs; // 垫在下一段转场底下的也带着特效
  return n >= frameOf(f.startUs, fps) && (last || n < frameOf(f.startUs + f.durationUs, fps));
}

/** 写在 effects 列表里的老特效，大小照引擎 segmentGraph 里原来的写法。glow 最后做 */
function applyOld(cv: HTMLCanvasElement, name: string, t: number, H: number, full: number) {
  const w = cv.width, h = cv.height, g = cv.getContext("2d")!, src = sheet(0, w, h), px = H / full, sec = t / US;
  src.g.drawImage(cv, 0, 0);
  const swap = (draw: (o: CanvasRenderingContext2D) => void) => {
    const out = sheet(1, w, h);
    draw(out.g);
    g.save();
    g.setTransform(1, 0, 0, 1, 0, 0);
    g.globalCompositeOperation = "copy";
    g.drawImage(out.cv, 0, 0);
    g.restore();
  };
  switch (name) {
    case "blur": swap((o) => blurOnto(o, src.cv, w, h, H / 100)); break;
    case "rgb": case "glitch":
      swap((o) => { splitOnto(o, src.cv, w, h, Math.floor(Math.max(2, full / 240)) * px * (name === "glitch" ? 2 : 1)); if (name === "glitch") noiseOnto(o, src.cv, w, h, 6, px); });
      break;
    case "pulse": { const z = 1 + 0.04 * Math.abs(Math.sin(2 * Math.PI * sec)); swap((o) => zoomOnto(o, src.cv, w, h, w / z, h / z)); break; }
    case "grain": noiseOnto(g, src.cv, w, h, 6, px); break;
    case "vignette": corners(g, w, h, Math.PI / 4); break;
    case "glow": {
      const soft = sheet(1, w, h);
      blurOnto(soft.g, src.cv, w, h, H / 60);
      g.save();
      g.setTransform(1, 0, 0, 1, 0, 0);
      g.globalAlpha = 0.55;
      g.globalCompositeOperation = "screen";
      g.drawImage(soft.cv, 0, 0);
      g.restore();
    }
  }
}
const OLD_ORDER = ["blur", "rgb", "glitch", "pulse", "grain", "vignette"];

/** 这一刻片段画面上要做的特效（抖动另外处理，它动的是位置） */
export const clipFxNow = (c: Clip, t: number, fps: number) => clipFx(c).filter((f) => !(f.old && f.effects![0] === "shake") && fxOn(f, t, fps));

let pic: HTMLCanvasElement | undefined;
/** 片段画面单独画在一张 w×h 的图上，做完特效返回。draw 照常画画面（含调色） */
export function pictureWithFx(list: Clip[], t: number, w: number, h: number, H: number, full: number, draw: (g: CanvasRenderingContext2D) => void) {
  pic ||= document.createElement("canvas");
  pic.width = Math.max(1, Math.round(w)); // 重设大小顺便清空
  pic.height = Math.max(1, Math.round(h));
  const g = pic.getContext("2d")!;
  g.save();
  draw(g);
  g.restore();
  const old = list.filter((f) => f.old).map((f) => f.effects![0]);
  for (const name of OLD_ORDER) if (old.includes(name)) applyOld(pic, name, t, H, full);
  for (const f of list) if (!f.old) applyFx(pic, f, t, H, full, true);
  if (old.includes("glow")) applyOld(pic, "glow", t, H, full);
  return pic;
}
