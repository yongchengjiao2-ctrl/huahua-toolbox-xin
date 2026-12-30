import type { Grade } from "@/lib/types";
import { toneFilter } from "./tone";

/** 内置滤镜：名称 → 预览用 CSS filter（导出时由引擎换成等效 FFmpeg 滤镜 / LUT） */
export const LOOKS: { id: string; name: string; css: string }[] = [
  { id: "clear", name: "清透", css: "brightness(1.06) contrast(1.05) saturate(1.15)" },
  { id: "film", name: "胶片", css: "sepia(0.25) contrast(1.1) saturate(0.9)" },
  { id: "cyber", name: "赛博", css: "hue-rotate(-25deg) saturate(1.5) contrast(1.15)" },
  { id: "warm", name: "暖阳", css: "sepia(0.18) saturate(1.25) brightness(1.04)" },
  { id: "cool", name: "冷蓝", css: "hue-rotate(15deg) saturate(0.95) brightness(1.02)" },
  { id: "mono", name: "黑白", css: "grayscale(1) contrast(1.15)" },
  { id: "retro", name: "复古", css: "sepia(0.45) hue-rotate(-12deg) contrast(0.95)" },
  { id: "sakura", name: "樱花", css: "hue-rotate(-12deg) saturate(1.2) brightness(1.06)" },
  { id: "noir", name: "暗调", css: "brightness(0.85) contrast(1.35) saturate(0.7)" },
];

export const TRANSITIONS = [
  { id: "dissolve", name: "叠化" },
  { id: "fade_black", name: "闪黑" },
  { id: "flash", name: "闪白" },
  { id: "wipe_left", name: "左擦除" },
  { id: "wipe_right", name: "右擦除" },
  { id: "zoom", name: "拉近" },
  { id: "glitch", name: "故障" },
];

export const EFFECTS = [
  { id: "shake", name: "抖动" },
  { id: "blur", name: "模糊" },
  { id: "mosaic", name: "马赛克" },
  { id: "glow", name: "光晕" },
  { id: "glitch", name: "故障" },
  { id: "vignette", name: "暗角" },
  { id: "pulse", name: "心跳" },
  { id: "rgb", name: "RGB 分离" },
  { id: "grain", name: "颗粒" },
];

/** 「调节」里的常用几组：只写要改的项，数值和右侧滑杆是同一套 */
export const ADJUSTS: { id: string; name: string; patch: Partial<Grade>; css: string }[] = [
  { id: "bright", name: "提亮", patch: { exposure: 0.25, shadows: 0.15 }, css: "brightness(1.2)" },
  { id: "dim", name: "压暗", patch: { exposure: -0.25, highlights: -0.15 }, css: "brightness(0.8)" },
  { id: "punch", name: "增强对比", patch: { contrast: 0.3 }, css: "contrast(1.25)" },
  { id: "soft", name: "柔和", patch: { contrast: -0.2, highlights: -0.1 }, css: "contrast(0.82)" },
  { id: "vivid", name: "鲜艳", patch: { saturation: 0.3 }, css: "saturate(1.4)" },
  { id: "pale", name: "素淡", patch: { saturation: -0.35 }, css: "saturate(0.55)" },
];

export const TEXT_PRESETS = [
  { name: "默认", style: { size: 0.055, color: "#FFFFFF", stroke: "#000000", strokeWidth: 0.12, bold: true } },
  { name: "霓虹", style: { size: 0.065, color: "#FFFFFF", stroke: "#FF5FA2", strokeWidth: 0.16, bold: true, animation: "pop" } },
  { name: "金字", style: { size: 0.07, color: "#FFD27A", stroke: "#5A2A00", strokeWidth: 0.16, bold: true, animation: "bounce" } },
  { name: "综艺", style: { size: 0.075, color: "#FFF04D", stroke: "#1A1A1A", strokeWidth: 0.2, bold: true, animation: "pop" } },
  { name: "清新", style: { size: 0.05, color: "#E7FFF6", stroke: "#0E6B57", strokeWidth: 0.1, bold: false, animation: "fade" } },
  { name: "打字机", style: { size: 0.05, color: "#FFFFFF", background: "rgba(0,0,0,.55)", bold: false, animation: "typewriter" } },
  { name: "卡拉OK", style: { size: 0.06, color: "#FFFFFF", stroke: "#000000", strokeWidth: 0.12, bold: true, animation: "karaoke", highlight: "#FF5FA2" } },
  { name: "电影", style: { size: 0.042, color: "#F2F2F2", bold: false, animation: "fade" } },
];

export const STICKERS = ["✨", "💥", "❤️", "🔥", "😂", "😱", "👍", "🎉", "⭐", "💯", "👀", "⚡"];

/** 滤镜按强度打折：每一项都往「不变」退，和引擎 stripOps 一致 */
export function lookCss(id: string | undefined, k: number): string {
  const css = LOOKS.find((l) => l.id === id)?.css;
  if (!css || k <= 0) return "";
  if (k >= 1) return css;
  return css.replace(/([\w-]+)\((-?[\d.]+)(deg)?\)/g, (_, fn: string, v: string, unit = "") => {
    const from = fn === "sepia" || fn === "grayscale" || fn === "hue-rotate" ? 0 : 1;
    return `${fn}(${+(from + (Number(v) - from) * k).toFixed(4)}${unit})`;
  });
}

/** 片段上的滤镜实际生效的强度。老数据没有 lookMix 标记，大于 0 就是全强度，和引擎 look.go 一致 */
export const lookLevel = (g: Grade) => (g.intensity <= 0 ? 0 : g.lookMix ? Math.min(1, g.intensity) : 1);

/** strip：滤镜条一直按数值打折 */
export function gradeCss(g?: Grade, strip = false): string {
  if (!g) return "";
  const parts: string[] = [];
  const look = lookCss(g.look, strip ? g.intensity : lookLevel(g));
  if (look) parts.push(look);
  if (g.exposure) parts.push(`brightness(${1 + g.exposure * 0.6})`);
  const tone = toneFilter(g); // 三段调色，顺序与引擎 gradeOps 相同
  if (tone) parts.push(tone);
  if (g.contrast) parts.push(`contrast(${1 + g.contrast * 0.6})`);
  if (g.saturation) parts.push(`saturate(${1 + g.saturation})`);
  if (g.temperature) parts.push(`sepia(${Math.max(0, g.temperature) * 0.35}) hue-rotate(${-g.temperature * 12}deg)`);
  if (g.tint) parts.push(`hue-rotate(${g.tint * 25}deg)`);
  return parts.join(" ");
}

export const DEFAULT_GRADE: Grade = { intensity: 1, exposure: 0, contrast: 0, saturation: 0, temperature: 0, tint: 0, highlights: 0, shadows: 0,
  // 引擎按字段合并，重置时要把这些也写回去
  midtones: 0, shadowWheel: null, midtoneWheel: null, highlightWheel: null, sharpen: 0, vignette: 0, beauty: 0 };
