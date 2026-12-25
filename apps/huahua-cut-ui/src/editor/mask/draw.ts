// 预览里的蒙版：片段先单独画在一张透明的图上，用蒙版裁过，再叠到画面上，抠掉的地方露出下层。
import type { Clip, Mask } from "@/lib/types";
import { animClamped, hasKeys } from "../anim";
import { withAnim } from "../clipanim";
import { withDraft } from "./edit";
import { MASK_FIELD, MASK_PROPS, maskGeo, maskRaster } from "./shape";

const BLEND: Record<string, GlobalCompositeOperation> = { multiply: "multiply", screen: "screen", overlay: "overlay", lighten: "lighten", darken: "darken", add: "lighter" };

/** 片段内 local 时刻的蒙版：有关键帧的参数按关键帧 */
export function maskAt(c: Clip, local: number): Mask {
  const m = { ...c.mask! };
  for (const p of MASK_PROPS) if (hasKeys(c, p)) m[MASK_FIELD[p]] = animClamped(c, p, local);
  return m;
}

/** 片段画面在画布上的位置：中心、旋转、宽高（和导出一致） */
export function pictureBox(c0: Clip, t: number, W: number, H: number, sw: number, sh: number): { cx: number; cy: number; rot: number; w: number; h: number } {
  if (c0.kind === "effect") return c0.host ? pictureBox(c0.host, t, W, H, sw, sh) : { cx: W / 2, cy: H / 2, rot: 0, w: W, h: H }; // 特效的区域贴着整幅画面，或它所在的片段
  const c = withAnim(c0), v = (p: string) => animClamped(c, p, t - c.startUs);
  const solid = c.kind === "solid";
  const s = v("scale");
  const fit = solid || !sw || !sh ? 1 : Math.min(W / sw, H / sh);
  return { cx: W / 2 + (v("x") * W) / 2, cy: H / 2 - (v("y") * H) / 2, rot: v("rotation"), w: (solid || !sw ? W : sw * fit) * s, h: (solid || !sh ? H : sh * fit) * s };
}

/** 画过的片段的画面大小（裁剪之后），手柄按它定位 */
export const sourceSize = new Map<string, [number, number]>();

interface Cached { cv: HTMLCanvasElement; key: string; w: number }
const cache = new Map<string, Cached>();
const MAX = 3072;
export function maskCanvas(c: Clip, m: Mask, w: number, h: number): HTMLCanvasElement {
  const shrink = Math.min(1, MAX / Math.max(w, h));
  w = Math.max(1, Math.round(w * shrink));
  h = Math.max(1, Math.round(h * shrink));
  const soft = ((m.feather || 0) * Math.min(w, h)) / 2, k = soft >= 32 ? 4 : soft >= 16 ? 2 : 1; // 边缘很柔和时画小图
  const key = JSON.stringify(m) + (w / h).toFixed(2), old = cache.get(c.id);
  // 缩放动画每帧大小都变：差得不多就拉伸着用
  if (old && old.key === key && (old.w === w || (hasKeys(c, "scale") && old.w / w > 0.75 && old.w / w < 1.34))) return old.cv;
  const cv = old?.cv || document.createElement("canvas");
  const pw = Math.ceil(w / k), ph = Math.ceil(h / k);
  cv.width = pw; cv.height = ph;
  cv.getContext("2d")!.putImageData(new ImageData(new Uint8ClampedArray(maskRaster(maskGeo(m, pw, ph), pw, ph).buffer as ArrayBuffer), pw, ph), 0, 0);
  cache.delete(c.id);
  cache.set(c.id, { cv, key, w });
  if (cache.size > 12) cache.delete(cache.keys().next().value!);
  return cv;
}

let layer: HTMLCanvasElement | null = null;
/** paint 照常画这一段（不带蒙版、混合、不透明度）。src 是裁剪后的画面大小 */
export function drawMasked(ctx: CanvasRenderingContext2D, c0: Clip, t: number, W: number, H: number, src: { sw: number; sh: number }, paint: (g: CanvasRenderingContext2D, c: Clip) => void) {
  const c = withAnim(withDraft(c0)), local = t - c.startUs;
  sourceSize.set(c.id, [src.sw, src.sh]);
  const plain: Clip = { ...c, mask: null, anim: null, blend: "", effects: (c.effects || []).filter((e) => e !== "shake"), transform: { ...c.transform, opacity: 1 }, keyframes: (c.keyframes || []).filter((k) => k.property !== "opacity") };
  const cv = ctx.canvas;
  layer ||= document.createElement("canvas");
  if (layer.width !== cv.width || layer.height !== cv.height) { layer.width = cv.width; layer.height = cv.height; }
  const g = layer.getContext("2d")!;
  g.setTransform(1, 0, 0, 1, 0, 0);
  g.clearRect(0, 0, layer.width, layer.height);
  const base = ctx.getTransform();
  g.setTransform(base);
  paint(g, plain);
  const b = pictureBox(c, t, W, H, src.sw, src.sh);
  g.save();
  g.globalCompositeOperation = "destination-in";
  g.translate(b.cx, b.cy);
  g.rotate((b.rot * Math.PI) / 180);
  if (b.w >= 0.5 && b.h >= 0.5) g.drawImage(maskCanvas(c, maskAt(c, local), b.w * base.a, b.h * base.a), -b.w / 2, -b.h / 2, b.w, b.h);
  else { g.setTransform(1, 0, 0, 1, 0, 0); g.clearRect(0, 0, layer.width, layer.height); }
  g.restore();
  const shake = c.effects?.includes("shake") ? 0.012 : 0;
  ctx.save();
  ctx.globalAlpha = animClamped(c, "opacity", local);
  if (c.blend && BLEND[c.blend]) ctx.globalCompositeOperation = BLEND[c.blend];
  ctx.drawImage(layer, (Math.random() - 0.5) * shake * W, (Math.random() - 0.5) * shake * H, W, H);
  ctx.restore();
}
