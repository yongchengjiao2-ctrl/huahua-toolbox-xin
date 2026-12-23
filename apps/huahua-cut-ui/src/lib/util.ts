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
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

export function ago(iso: string): string {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (d < 60) return "刚刚";
  if (d < 3600) return `${Math.floor(d / 60)} 分钟前`;
  if (d < 86400 && new Date(iso).toDateString() === new Date().toDateString()) return `${Math.floor(d / 3600)} 小时前`;
  const t = new Date(iso);
  const y = new Date();
  y.setDate(y.getDate() - 1);
  if (t.toDateString() === y.toDateString()) return "昨天";
  return `${t.getMonth() + 1}月${t.getDate()}日`;
}

/** 明细用的时间：今天 14:22 / 昨天 20:16 / 12月20日 11:30 */
export function when(iso: string): string {
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) return "—";
  const hm = `${String(t.getHours()).padStart(2, "0")}:${String(t.getMinutes()).padStart(2, "0")}`;
  const now = new Date();
  if (t.toDateString() === now.toDateString()) return `今天 ${hm}`;
  const y = new Date(now);
  y.setDate(y.getDate() - 1);
  if (t.toDateString() === y.toDateString()) return `昨天 ${hm}`;
  return `${t.getFullYear() === now.getFullYear() ? "" : `${t.getFullYear()}年`}${t.getMonth() + 1}月${t.getDate()}日 ${hm}`;
}

export const clamp = (v: number, a: number, b: number) => Math.min(b, Math.max(a, v));

export const CURSOR_COLORS = ["#FF5FA2", "#7C5CFF", "#22D3EE", "#FFB020", "#34D399", "#F472B6", "#60A5FA", "#F97316",
  "#A78BFA", "#2DD4BF", "#FACC15", "#FB7185", "#38BDF8", "#4ADE80", "#E879F9", "#FDBA74"];

