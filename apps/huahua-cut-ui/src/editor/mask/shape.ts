// 蒙版的几何和透明度：与引擎 internal/cut/mask.go 同一套算法，scripts/mask.test.mjs 用 testdata/mask_vectors.json 逐项对照，
// 保证画面和成片一致。坐标 x 向右、y 向下，单位是像素。
import type { Mask } from "../../lib/types.ts";

export const MASK_SHAPES: { id: string; name: string }[] = [
  { id: "linear", name: "线性" }, { id: "mirror", name: "镜面" }, { id: "circle", name: "圆形" },
  { id: "rect", name: "矩形" }, { id: "heart", name: "爱心" }, { id: "star", name: "星形" },
];
/** 可以打关键帧的蒙版参数 → 蒙版上的字段 */
export const MASK_FIELD: Record<string, "x" | "y" | "w" | "h" | "rotation" | "feather"> = {
  maskX: "x", maskY: "y", maskW: "w", maskH: "h", maskRotation: "rotation", maskFeather: "feather",
};
export const MASK_PROPS = Object.keys(MASK_FIELD);

export function clampMaskProp(prop: string, v: number): number {
  const cl = (a: number, b: number) => Math.max(a, Math.min(b, v));
  switch (prop) {
    case "maskX": case "maskY": return cl(-2, 2);
    case "maskW": case "maskH": return cl(0.01, 5);
    case "maskRotation": return cl(-3600, 3600);
    case "maskFeather": return cl(0, 1);
  }
  return v;
}

export const maskBase = (m: Mask | null | undefined, prop: string): number => (m && MASK_FIELD[prop] ? m[MASK_FIELD[prop]] || 0 : 0);

export interface MaskGeo {
  shape: string; cx: number; cy: number; cos: number; sin: number;
  /** 半宽、半高；半宽小于 0 = 不限 */ hw: number; hh: number;
  /** 圆角半径；星形的外接圆半径；爱心的单位长度 */ r: number;
  /** 边缘往里、往外各过渡多少像素 */ in: number; out: number; feather: number;
  invert: boolean; star: [number, number][];
}

const HEART_H = 0.75 + Math.SQRT2 / 4; // 爱心由边长 √½ 的斜放正方形和两个半圆拼成，这是它的高

export function maskGeo(m: Mask, w: number, h: number): MaskGeo {
  const a = ((m.rotation || 0) * Math.PI) / 180;
  const g: MaskGeo = { shape: m.shape, cx: w / 2 + (m.x * w) / 2, cy: h / 2 - (m.y * h) / 2, cos: Math.cos(a), sin: Math.sin(a), hw: ((m.w || 0) * w) / 2, hh: ((m.h || 0) * h) / 2, r: 0, in: 0, out: 0, feather: 0, invert: !!m.invert, star: [] };
  let deep = Infinity; // 最里面离边缘多远：羽化再大，形状正中也保持不透明
  switch (m.shape) {
    case "mirror":
      deep = g.hh;
      if (!m.w) g.hw = -1;
      else deep = Math.min(g.hw, g.hh);
      break;
    case "circle": deep = g.hh; break;
    case "rect":
      deep = Math.min(g.hw, g.hh);
      g.r = (m.round || 0) * deep;
      break;
    case "heart":
      g.r = (2 * g.hh) / HEART_H;
      deep = g.r * (Math.SQRT2 - 1);
      break;
    case "star": {
      g.r = (2 * g.hh) / (1 + Math.cos(Math.PI / 5));
      const k = Math.cos((2 * Math.PI) / 5) / Math.cos(Math.PI / 5); // 五角星凹角到中心的距离
      deep = g.r * Math.cos((2 * Math.PI) / 5);
      for (let i = 0; i < 10; i++) {
        const r = i % 2 ? g.r * k : g.r, t = (i * Math.PI) / 5;
        g.star.push([r * Math.sin(t), g.r - g.hh - r * Math.cos(t)]);
      }
    }
  }
  const f = ((m.feather || 0) * Math.min(w, h)) / 2;
  g.feather = f;
  g.in = Math.max(0.5, Math.min(f, deep));
  g.out = Math.max(0.5, f);
  return g;
}

function segDist2(px: number, py: number, ax: number, ay: number, bx: number, by: number): number {
  const dx = bx - ax, dy = by - ay, l = dx * dx + dy * dy;
  const t = l > 0 ? Math.max(0, Math.min(1, ((px - ax) * dx + (py - ay) * dy) / l)) : 0;
  const ex = px - ax - t * dx, ey = py - ay - t * dy;
  return ex * ex + ey * ey;
}

/** 点到形状边缘的距离，里面为负 */
export function maskDist(g: MaskGeo, px: number, py: number): number {
  const dx = px - g.cx, dy = py - g.cy;
  const x = dx * g.cos + dy * g.sin, y = dy * g.cos - dx * g.sin;
  switch (g.shape) {
    case "linear": return y; // 默认露出线的上面
    case "mirror": if (g.hw < 0) return Math.abs(y) - g.hh; break;
    case "circle": return Math.sqrt(x * x + y * y) - g.hh;
    case "heart": {
      const u = Math.abs(x) / g.r, v = (g.hh - y) / g.r; // 尖角在原点，v 向上
      if (u + v > 1) return (Math.sqrt((u - 0.25) ** 2 + (v - 0.75) ** 2) - Math.SQRT2 / 4) * g.r;
      const d = Math.sqrt(Math.min(segDist2(u, v, 0, 0, 0.5, 0.5), u * u + (v - 1) * (v - 1))) * g.r;
      return v > u ? -d : d;
    }
    case "star": {
      let d = Infinity, inside = false;
      for (let i = 0; i < 10; i++) {
        const a = g.star[i], b = g.star[(i + 1) % 10];
        d = Math.min(d, segDist2(x, y, a[0], a[1], b[0], b[1]));
        if (a[1] > y !== b[1] > y && x < ((b[0] - a[0]) * (y - a[1])) / (b[1] - a[1]) + a[0]) inside = !inside;
      }
      return inside ? -Math.sqrt(d) : Math.sqrt(d);
    }
  }
  const qx = Math.abs(x) - g.hw + g.r, qy = Math.abs(y) - g.hh + g.r;
  const ox = Math.max(qx, 0), oy = Math.max(qy, 0);
  return Math.min(Math.max(qx, qy), 0) + Math.sqrt(ox * ox + oy * oy) - g.r;
}

/** 离边缘 d 处的不透明度 0..255：边缘正中是一半，往两边平滑过渡 */
export function maskAlpha(g: MaskGeo, d: number): number {
  const t = d < 0 ? Math.min(1, 0.5 - (0.5 * d) / g.in) : Math.max(0, 0.5 - (0.5 * d) / g.out);
  const v = Math.floor(t * t * (3 - 2 * t) * 255 + 0.5);
  return g.invert ? 255 - v : v;
}

/** 画出 w×h 的蒙版，每点一个 32 位颜色，不透明度在最高 8 位。整块在里面或外面的直接填满，只逐点算边缘 */
export function maskRaster(g: MaskGeo, w: number, h: number): Uint32Array {
  const buf = new Uint32Array(w * h);
  const full = maskAlpha(g, -Infinity) * 0x1000000, none = maskAlpha(g, Infinity) * 0x1000000;
  const fill = (bx: number, by: number, n: number) => {
    const x1 = Math.min(bx + n, w), y1 = Math.min(by + n, h), d = maskDist(g, bx + n / 2, by + n / 2), reach = (n / 2) * Math.SQRT2;
    if (d > g.out + reach || d < -g.in - reach) {
      const v = d < 0 ? full : none;
      if (v) for (let y = by; y < y1; y++) buf.fill(v, y * w + bx, y * w + x1);
    } else if (n > 4) {
      for (let y = by; y < y1; y += n / 4) for (let x = bx; x < x1; x += n / 4) fill(x, y, n / 4);
    } else {
      for (let y = by; y < y1; y++) for (let x = bx; x < x1; x++) buf[y * w + x] = maskAlpha(g, maskDist(g, x + 0.5, y + 0.5)) * 0x1000000;
    }
  };
  for (let y = 0; y < h; y += 64) for (let x = 0; x < w; x += 64) fill(x, y, 64);
  return buf;
}
