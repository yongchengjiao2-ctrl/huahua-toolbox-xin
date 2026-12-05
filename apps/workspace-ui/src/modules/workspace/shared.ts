/**
 * 办公与首页模块共享工具函数（对齐旧版 app.js m5State 辅助函数）。
 */
import { api } from "@/core/api";

function pad(n: number) {
  return String(n).padStart(2, "0");
}

/** 本地日期 YYYY-MM-DD（offsetDays 可为负） */
export function todayStr(offsetDays = 0): string {
  const d = new Date(Date.now() + offsetDays * 86400000);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** 分钟数 → HH:MM（旧版 minToHHMM） */
export function minToHHMM(mins: number | null | undefined): string {
  const m = ((Number(mins || 0) % 1440) + 1440) % 1440;
  return `${pad(Math.floor(m / 60))}:${pad(m % 60)}`;
}

/** HH:MM → 分钟数（旧版 hhmmToMin） */
export function hhmmToMin(hhmm: string, fallback = 540): number {
  const parts = String(hhmm || "").split(":");
  if (parts.length !== 2) return fallback;
  const h = parseInt(parts[0], 10);
  const m = parseInt(parts[1], 10);
  if (Number.isNaN(h) || Number.isNaN(m)) return fallback;
  return h * 60 + m;
}

/** 指标数字：亿 / 万缩写；预约缺失记 0 时标注「未核验」（旧版 fmtMetricNum） */
export function fmtMetricNum(val: number | null | undefined, unverified = false): string {
  if (val === null || val === undefined) return "—";
  const n = Number(val);
  if (n === 0 && unverified) return "0（未核验）";
  if (n >= 100000000) return (n / 100000000).toFixed(2) + "亿";
  if (n >= 10000) return (n / 10000).toFixed(1).replace(/\.0$/, "") + "万";
  return String(n);
}

/** 时间戳 → HH:mm:ss（未记录返回空串） */
export function fmtClockTime(ts: string | null | undefined): string {
  if (!ts) return "";
  const d = new Date(ts);
  if (isNaN(d.getTime())) return "";
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 本地日期时间 yyyy-MM-dd HH:mm */
export function fmtLocal(ts: string | null | undefined): string {
  if (!ts) return "—";
  const d = new Date(ts);
  if (isNaN(d.getTime())) return String(ts);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** multipart 上传（api 客户端会自动附带鉴权头与机器码） */
export function uploadForm<T = any>(path: string, fields: Record<string, string>, file: Blob, fileName: string): Promise<T> {
  const fd = new FormData();
  for (const [k, v] of Object.entries(fields)) fd.append(k, v);
  fd.append("file", file, fileName);
  return api<T>(path, { method: "POST", body: fd });
}

/** 仅允许 http/https 外链（旧版 safeHttpHref） */
export function safeHttpHref(rawUrl: string | null | undefined, fallback = "https://quickconnect.cn/zzdy-nas"): string {
  const s = String(rawUrl || "").trim();
  if (!/^https?:\/\/[^\s"'<>]+$/i.test(s)) return fallback;
  try {
    const u = new URL(s);
    if (u.protocol === "http:" || u.protocol === "https:") return u.href;
  } catch {
    /* ignore */
  }
  return fallback;
}
