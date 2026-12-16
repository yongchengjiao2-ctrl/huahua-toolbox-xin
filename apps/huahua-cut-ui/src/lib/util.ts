export const US = 1_000_000;

export function tc(us: number, fps = 30): string {
  const neg = us < 0;
  us = Math.abs(us);
  const s = Math.floor(us / US);
  const f = Math.floor(((us % US) * fps) / US);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${neg ? "-" : ""}${p(Math.floor(s / 3600))}:${p(Math.floor((s % 3600) / 60))}:${p(s % 60)}:${p(f)}`;
}

export function shortDur(us: number): string {
  const s = Math.round(us / US);
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
}

export function ago(iso: string): string {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (d < 60) return "刚刚";
  if (d < 3600) return `${Math.floor(d / 60)} 分钟前`;
  if (d < 86400) return `${Math.floor(d / 3600)} 小时前`;
  const t = new Date(iso);
  return `${t.getMonth() + 1}-${t.getDate()}`;
}

export const clamp = (v: number, a: number, b: number) => Math.min(b, Math.max(a, v));

export const CURSOR_COLORS = ["#FF5FA2", "#7C5CFF", "#22D3EE", "#FFB020", "#34D399", "#F472B6", "#60A5FA", "#F97316",
  "#A78BFA", "#2DD4BF", "#FACC15", "#FB7185", "#38BDF8", "#4ADE80", "#E879F9", "#FDBA74"];

export const CLIP_COLORS: Record<string, [string, string]> = {
  video: ["#3b2a6b", "#5b3fa8"],
  image: ["#2d3d6b", "#4062b8"],
  freeze: ["#4b3a1d", "#8a6a2e"],
  solid: ["#333", "#555"],
  audio: ["#123d3a", "#1d6b62"],
  text: ["#6b2a4d", "#a83f7a"],
  caption: ["#6b4a1a", "#b8802a"],
  effect: ["#1d4a5c", "#2f8fae"],
  transition: ["#5c4210", "#b07d1c"],
};
