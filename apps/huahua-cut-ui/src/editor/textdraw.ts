import type { Clip } from "@/lib/types";
import { animClamped } from "./anim";
import { withAnim } from "./clipanim";

// 文字 / 字幕 / 贴纸的绘制：预览（主线程 canvas）与导出（Worker 里的 OffscreenCanvas）共用同一份代码，保证所见即所得。
// 这里不能依赖 DOM 与 React。

export type Ctx2D = CanvasRenderingContext2D | OffscreenCanvasRenderingContext2D;

const US = 1_000_000;

function easeOutBack(x: number) {
  const c1 = 1.70158, c3 = c1 + 1;
  return 1 + c3 * Math.pow(x - 1, 3) + c1 * Math.pow(x - 1, 2);
}

/** 逐字动画此刻的缩放、不透明度、上下位移和已经打出来的字 */
export function textMotion(c: Clip, t: number, H: number) {
  const local = (t - c.startUs) / US;
  const total = c.durationUs / US;
  let text = c.text || "";
  let scale = 1, alpha = 1, dy = 0;
  switch (c.style?.animation) {
    case "pop": scale = local < 0.35 ? Math.max(0.01, easeOutBack(local / 0.35)) : 1; break;
    case "bounce": dy = local < 0.6 ? -Math.abs(Math.sin(local * 10)) * (0.6 - local) * 0.12 * H : 0; break;
    case "fade": alpha = Math.min(1, local / 0.4, (total - local) / 0.4); break;
    case "typewriter": text = text.slice(0, Math.ceil(text.length * Math.min(1, local / Math.max(0.3, total * 0.6)))); break;
  }
  return { text, scale, alpha, dy };
}

export const FALLBACK_FONTS = '"HarmonyOS Sans SC","Microsoft YaHei UI",sans-serif';

/** 设好字体并排版：每行的宽度和中心位置，坐标以文字的锚点为原点。绘制、选框、画面改字共用 */
export function layoutText(ctx: Ctx2D, c: Clip, text: string, H: number) {
  const st = c.style || { size: 0.055, color: "#fff" };
  const size = Math.max(1, st.size * H); // 不设更大的下限，小窗口里和成片的比例才一样
  const family = st.font ? `"${st.font}",` : "";
  ctx.font = `${st.italic ? "italic " : ""}${st.bold ? 800 : 500} ${size}px ${family}${FALLBACK_FONTS}`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  if ("letterSpacing" in ctx) (ctx as any).letterSpacing = `${(st.letterSpacing || 0) * size}px`;
  const lh = size * (st.lineHeight || 1.25);
  const lines = text.split("\n");
  // 对齐：多行文字按最宽一行左 / 右对齐，整体仍以位置为中心
  const sizes = lines.map((ln) => ctx.measureText(ln));
  const maxW = Math.max(0, ...sizes.map((m) => m.width));
  const xOf = (w: number) => (st.align === "left" ? -maxW / 2 + w / 2 : st.align === "right" ? maxW / 2 - w / 2 : 0);
  return { st, size, lh, maxW, rows: lines.map((text, i) => ({ text, m: sizes[i], w: sizes[i].width, x: xOf(sizes[i].width), y: (i - (lines.length - 1) / 2) * lh })) };
}

/** 文字真正画出来的范围（含描边和底色，不含阴影），坐标以锚点为原点，没有算片段的缩放 */
export function textInk(ctx: Ctx2D, c: Clip, text: string, H: number) {
  const fine = 8; // 浏览器量字形时往外取整到 1 像素，放大量再除回来才准
  const { st, size, lh, rows } = layoutText(ctx, c, text, H * fine);
  const line = st.stroke && st.strokeWidth ? (st.strokeWidth * size) / 2 : 0;
  const pad = size * 0.3;
  let l = Infinity, t = Infinity, r = -Infinity, b = -Infinity;
  for (const { m, w, x, y, text: s } of rows) {
    if (st.background) { l = Math.min(l, x - w / 2 - pad); r = Math.max(r, x + w / 2 + pad); t = Math.min(t, y - lh / 2); b = Math.max(b, y + lh / 2); }
    if (!s.trim()) continue;
    l = Math.min(l, x - m.actualBoundingBoxLeft - line); r = Math.max(r, x + m.actualBoundingBoxRight + line);
    t = Math.min(t, y - m.actualBoundingBoxAscent - line); b = Math.max(b, y + m.actualBoundingBoxDescent + line);
  }
  if (l >= r) { l = t = -size / 2; r = b = size / 2; }
  return { l: l / fine, t: t / fine, r: r / fine, b: b / fine };
}

export function drawText(ctx: Ctx2D, c0: Clip, t: number, W: number, H: number) {
  const c = withAnim(c0);
  const { text, scale, alpha, dy } = textMotion(c, t, H);
  const prog = Math.min(1, (t - c.startUs) / Math.max(0.01 * US, c.durationUs));
  ctx.save();
  const lu = t - c.startUs; // 关键帧（与视频片段同一套求值）
  const kv = (p: string) => animClamped(c, p, lu);
  ctx.globalAlpha *= Math.max(0, alpha) * kv("opacity");
  const x = W / 2 + kv("x") * W / 2;
  const y = H / 2 - kv("y") * H / 2 + dy;
  ctx.translate(x, y);
  ctx.rotate((kv("rotation") * Math.PI) / 180);
  const ks = kv("scale") * scale;
  ctx.scale(c.transform?.flipX ? -ks : ks, c.transform?.flipY ? -ks : ks);
  const { st, size, lh, rows } = layoutText(ctx, c, text, H);
  rows.forEach(({ text: ln, w, x: lx, y: ly }) => {
    if (st.background) {
      ctx.fillStyle = st.background;
      const pad = size * 0.3;
      ctx.fillRect(lx - w / 2 - pad, ly - lh / 2, w + pad * 2, lh);
    }
    if (st.shadow) {
      ctx.shadowColor = st.shadow;
      ctx.shadowBlur = (st.shadowBlur ?? 0.3) * size;
      ctx.shadowOffsetX = ctx.shadowOffsetY = size * 0.06;
    }
    if (st.stroke && st.strokeWidth) {
      ctx.lineJoin = "round";
      ctx.lineWidth = st.strokeWidth * size;
      ctx.strokeStyle = st.stroke;
      ctx.strokeText(ln, lx, ly);
      ctx.shadowColor = "transparent"; // 阴影只投一次
    }
    ctx.fillStyle = st.color;
    ctx.fillText(ln, lx, ly);
    ctx.shadowColor = "transparent";
    if (st.animation === "karaoke" && st.highlight) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(lx - w / 2, ly - lh / 2, w * prog, lh);
      ctx.clip();
      ctx.fillStyle = st.highlight;
      ctx.fillText(ln, lx, ly);
      ctx.restore();
    }
  });
  ctx.restore();
}
