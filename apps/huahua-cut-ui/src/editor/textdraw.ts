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

export function drawText(ctx: Ctx2D, c0: Clip, t: number, W: number, H: number) {
  const c = withAnim(c0);
  const st = c.style || { size: 0.055, color: "#fff" };
  const local = (t - c.startUs) / US;
  const total = c.durationUs / US;
  const prog = Math.min(1, local / Math.max(0.01, total));
  let text = c.text || "";
  let scale = 1, alpha = 1, dy = 0;
  switch (st.animation) {
    case "pop": scale = local < 0.35 ? Math.max(0.01, easeOutBack(local / 0.35)) : 1; break;
    case "bounce": dy = local < 0.6 ? -Math.abs(Math.sin(local * 10)) * (0.6 - local) * 0.12 * H : 0; break;
    case "fade": alpha = Math.min(1, local / 0.4, (total - local) / 0.4); break;
    case "typewriter": text = text.slice(0, Math.ceil(text.length * Math.min(1, local / Math.max(0.3, total * 0.6)))); break;
  }
  const size = Math.max(8, st.size * H);
  ctx.save();
  const lu = t - c.startUs; // 关键帧（与视频片段同一套求值）
  const kv = (p: string) => animClamped(c, p, lu);
  ctx.globalAlpha *= Math.max(0, alpha) * kv("opacity");
  const x = W / 2 + kv("x") * W / 2;
  const y = H / 2 - kv("y") * H / 2 + dy;
  ctx.translate(x, y);
  ctx.rotate((kv("rotation") * Math.PI) / 180);
  const ks = kv("scale");
  ctx.scale(scale * ks, scale * ks);
  const family = st.font ? `"${st.font}",` : "";
  ctx.font = `${st.italic ? "italic " : ""}${st.bold ? 800 : 500} ${size}px ${family}"HarmonyOS Sans SC","Microsoft YaHei UI",sans-serif`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  if ("letterSpacing" in ctx) (ctx as any).letterSpacing = `${(st.letterSpacing || 0) * size}px`;
  const lines = text.split("\n");
  const lh = size * (st.lineHeight || 1.25);
  // 对齐：多行文字按最宽一行左 / 右对齐，整体仍以位置为中心
  const widths = lines.map((ln) => ctx.measureText(ln).width);
  const maxW = Math.max(0, ...widths);
  const xOf = (w: number) => (st.align === "left" ? -maxW / 2 + w / 2 : st.align === "right" ? maxW / 2 - w / 2 : 0);
  lines.forEach((ln, i) => {
    const ly = (i - (lines.length - 1) / 2) * lh;
    const w = widths[i];
    const lx = xOf(w);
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
