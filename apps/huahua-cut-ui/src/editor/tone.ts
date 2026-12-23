// 三段调色：阴影、中间调、高光各一个偏色轮和一个明暗。与引擎 internal/cut/tone.go 同一套算法（testdata/tone_vectors.json 逐项对照）。
// 公式和系数搬自 AIYOUMOVIE（MIT，yubowen123/AIYOUMOVIE@d5729aa，Editroom/Model/ColorGrade.swift，
// 许可见 services/core-engine/internal/cutgw/agentskills/LICENSE-AIYOUMOVIE）。数值不要改。
import type { Grade, WheelPoint } from "@/lib/types";

const WHEEL = 0.22, LEVEL = 0.2;
type RGB = [number, number, number];

function offset(w?: WheelPoint | null): RGB {
  if (!w) return [0, 0, 0];
  const m = Math.min(1, Math.sqrt(w.x * w.x + w.y * w.y)) * WHEEL;
  if (!(m > 0)) return [0, 0, 0];
  const a = Math.atan2(w.y, w.x), third = (2 * Math.PI) / 3;
  return [Math.cos(a) * m, Math.cos(a - third) * m, Math.cos(a + third) * m];
}

/** [阴影, 中间调, 高光] 各通道偏移；都没动过时返回空 */
export function toneOf(g?: Grade | null): [RGB, RGB, RGB] | undefined {
  if (!g) return;
  const part = (w: WheelPoint | null | undefined, level = 0): RGB => {
    const l = Math.min(1, Math.max(-1, level)) * LEVEL;
    return offset(w).map((v) => v + l) as RGB;
  };
  const t: [RGB, RGB, RGB] = [part(g.shadowWheel, g.shadows), part(g.midtoneWheel, g.midtones), part(g.highlightWheel, g.highlights)];
  return t.some((p) => p.some((v) => v !== 0)) ? t : undefined;
}

/** 某个亮度下一个通道要加的量 */
export const toneShift = (t: [RGB, RGB, RGB], ch: number, l: number) => t[0][ch] * (1 - l) + t[1][ch] * 4 * l * (1 - l) + t[2][ch] * l;

const POINTS = 65;

/**
 * 预览用的 SVG 滤镜内容。偏移量只取决于亮度，所以：先算亮度，查表得到偏移，再加回原色。
 * 中间先把透明度补满，最后按原图裁回，半透明边缘的颜色才算得对。
 */
export function toneSvg(t: [RGB, RGB, RGB]): string {
  let range = 0;
  const curves = [0, 1, 2].map((ch) => Array.from({ length: POINTS }, (_, i) => {
    const v = toneShift(t, ch, i / (POINTS - 1));
    range = Math.max(range, Math.abs(v));
    return v;
  }));
  const table = (c: number[]) => c.map((v) => ((v / range + 1) / 2).toFixed(5)).join(" ");
  const luma = "0.2126 0.7152 0.0722 0 0";
  return `<feColorMatrix in="SourceGraphic" result="o" values="1 0 0 0 0 0 1 0 0 0 0 0 1 0 0 0 0 0 0 1"/>` +
    `<feColorMatrix in="o" values="${luma} ${luma} ${luma} 0 0 0 0 1"/>` +
    `<feComponentTransfer result="d"><feFuncR type="table" tableValues="${table(curves[0])}"/><feFuncG type="table" tableValues="${table(curves[1])}"/><feFuncB type="table" tableValues="${table(curves[2])}"/></feComponentTransfer>` +
    `<feComposite in="o" in2="d" operator="arithmetic" k1="0" k2="1" k3="${2 * range}" k4="${-range}"/>` +
    `<feComposite in2="SourceGraphic" operator="in"/>`;
}

const KEEP = 48; // 拖动时每个位置一个滤镜，旧的及时清掉
const made: string[] = [];

/** 画布 filter 里引用的滤镜；没动过三段调色时返回空串，旧草稿的滤镜串一个字都不变 */
export function toneFilter(g?: Grade | null): string {
  const t = toneOf(g);
  if (!t || typeof document === "undefined") return "";
  const id = "hh-tone-" + t.flat().map((v) => Math.round(v * 1e5).toString(36)).join("_");
  if (!document.getElementById(id)) {
    const ns = "http://www.w3.org/2000/svg";
    let svg = document.getElementById("hh-tone-svg");
    if (!svg) {
      svg = document.createElementNS(ns, "svg") as unknown as HTMLElement;
      svg.id = "hh-tone-svg";
      svg.setAttribute("width", "0");
      svg.setAttribute("height", "0");
      svg.style.position = "absolute";
      document.body.appendChild(svg);
    }
    // 默认在线性光里计算，会和导出对不上
    svg.insertAdjacentHTML("beforeend", `<filter id="${id}" color-interpolation-filters="sRGB" x="0" y="0" width="100%" height="100%">${toneSvg(t)}</filter>`);
    made.push(id);
    if (made.length > KEEP) document.getElementById(made.shift()!)?.remove();
  }
  return `url(#${id})`;
}
