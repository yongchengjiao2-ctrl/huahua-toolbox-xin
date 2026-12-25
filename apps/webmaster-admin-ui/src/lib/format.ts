/* 展示格式：时间一律按北京时间（与后端 billingZone CST+8 一致） */

const BJ = 8 * 3600_000;

/** 北京时间的 YYYY-MM-DD */
export function bjDate(d: Date | string | number = Date.now()): string {
  const t = typeof d === "object" ? d.getTime() : new Date(d).getTime();
  return new Date(t + BJ).toISOString().slice(0, 10);
}
export function addDays(iso: string, n: number): string {
  const t = Date.parse(iso + "T00:00:00Z") + n * 86400_000;
  return new Date(t).toISOString().slice(0, 10);
}
export function daysBetween(from: string, to: string): string[] {
  const out: string[] = [];
  for (let d = from; d <= to && out.length < 400; d = addDays(d, 1)) out.push(d);
  return out;
}
export function weekday(iso: string) {
  return "周" + "日一二三四五六"[new Date(iso + "T00:00:00Z").getUTCDay()];
}

/** 北京时间的小时（0–23），与浏览器时区无关 */
export function bjHour(t = Date.now()) {
  return new Date(t + BJ).getUTCHours();
}
/** 问候语：5–11 早上好，11–13 中午好，13–18 下午好，其余晚上好（北京时间） */
export function greeting(h = bjHour()) {
  return h >= 5 && h < 11 ? "早上好" : h >= 11 && h < 13 ? "中午好" : h >= 13 && h < 18 ? "下午好" : "晚上好";
}

const pad = (n: number) => String(n).padStart(2, "0");
function parts(v: string | number | Date) {
  const d = new Date(new Date(v).getTime() + BJ);
  return { y: d.getUTCFullYear(), m: d.getUTCMonth() + 1, d: d.getUTCDate(), h: d.getUTCHours(), mi: d.getUTCMinutes() };
}
/** 2026/12/22 09:42 */
export function fmtTime(v?: string | null) {
  if (!v) return "未记录";
  const p = parts(v);
  return `${p.y}/${pad(p.m)}/${pad(p.d)} ${pad(p.h)}:${pad(p.mi)}`;
}
/** 2026/12/22 */
export function fmtDay(v?: string | null) {
  if (!v) return "未记录";
  const p = parts(v);
  return `${p.y}/${pad(p.m)}/${pad(p.d)}`;
}
/** 今天显示 09:31，昨天显示「昨天」，更早显示 12/16 */
export function fmtShort(v?: string | null) {
  if (!v) return "未记录";
  const day = bjDate(v);
  const today = bjDate();
  const p = parts(v);
  if (day === today) return `${pad(p.h)}:${pad(p.mi)}`;
  if (day === addDays(today, -1)) return "昨天";
  return `${pad(p.m)}/${pad(p.d)}`;
}
export function relTime(v?: string | null) {
  if (!v) return "从未登录";
  const s = (Date.now() - new Date(v).getTime()) / 1000;
  if (s < 60) return "刚刚";
  if (s < 3600) return Math.floor(s / 60) + " 分钟前";
  if (s < 86400) return Math.floor(s / 3600) + " 小时前";
  if (s < 86400 * 30) return Math.floor(s / 86400) + " 天前";
  return fmtDay(v);
}

/** 分 → ¥1,286；precise 时保留两位 */
export function yuan(fen: number, precise = false) {
  const v = (fen || 0) / 100;
  return "¥" + v.toLocaleString("zh-CN", precise ? { minimumFractionDigits: 2, maximumFractionDigits: 2 } : { maximumFractionDigits: v % 1 ? 2 : 0 });
}
/** 微积分 → 积分 */
export function points(micros: number) {
  return ((micros || 0) / 1e6).toLocaleString("zh-CN", { maximumFractionDigits: 2 });
}
export function num(n: number) {
  return (n || 0).toLocaleString("zh-CN");
}
/** 环比：返回 { text, trend }；上期为 0 时不给百分比 */
export function change(cur: number, prev: number): { text: string; trend?: "up" | "down" } | null {
  if (!prev) return null;
  const r = ((cur - prev) / Math.abs(prev)) * 100;
  return { text: Math.abs(r).toFixed(1) + "%", trend: r >= 0 ? "up" : "down" };
}

export const SURFACES: Record<string, string> = {
  desktop_app: "桌面端",
  desktop: "桌面端",
  website: "网页端",
  web: "网页端",
  workspace_web: "网页端",
  download_center: "下载页",
};
export const surfaceName = (k?: string) => (k ? SURFACES[k] || k : "未记录");

export const CHANNELS: Record<string, string> = {
  manual: "人工转账",
  wechat_native: "微信支付",
  wechat: "微信支付",
  alipay: "支付宝",
  bank_transfer: "银行转账",
  epay: "易支付",
  crypto: "加密货币",
};
export const channelName = (k?: string) => (k ? CHANNELS[k] || k : "未记录");

export function copy(text: string) {
  return navigator.clipboard?.writeText(text).catch(() => undefined);
}

/** 邮箱打码：li***@example.com */
export function maskEmail(v: string) {
  const at = v.lastIndexOf("@");
  if (at < 1) return "***";
  return v.slice(0, Math.min(2, Math.max(1, at - 1))) + "***" + v.slice(at);
}
