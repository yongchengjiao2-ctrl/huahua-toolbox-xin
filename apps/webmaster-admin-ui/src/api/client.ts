/* 接口客户端：沿用旧后台 app.js 的鉴权与存储方式
 * - token 存 localStorage「hh-webmaster-admin-token」，服务器地址存「hh-admin-api-base」（与旧版同名，切换不用重新登录）
 * - 请求头 Authorization: Bearer <token>
 * - 写操作（有 body 或 DELETE）带 X-Admin-Reason，站长取 maintenance（与旧版 duties 规则一致）
 */

export const TOKEN_KEY = "hh-webmaster-admin-token";
export const BASE_KEY = "hh-admin-api-base";

export class ApiError extends Error {
  status: number;
  data: unknown;
  constructor(message: string, status: number, data: unknown) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

function read(key: string): string {
  try {
    return localStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

export const session = {
  token: read(TOKEN_KEY),
  apiBase: read(BASE_KEY).replace(/\/+$/, ""),
  /** 岗位：super / support / finance / content / release / ai */
  role: "",
};

export function persistAuth(token: string, apiBase?: string) {
  session.token = token || "";
  if (typeof apiBase === "string") session.apiBase = apiBase.trim().replace(/\/+$/, "");
  try {
    localStorage.setItem(BASE_KEY, session.apiBase);
    if (session.token) localStorage.setItem(TOKEN_KEY, session.token);
    else localStorage.removeItem(TOKEN_KEY);
  } catch {
    /* 隐私模式：只在内存中保留 */
  }
}

/** 旧版地址带 ?token= 时（例如桌面端管理入口）取下来并从地址栏清掉，与旧版一致 */
export function adoptTokenFromUrl() {
  const url = new URL(location.href);
  const t = url.searchParams.get("token");
  const base = url.searchParams.get("apiBase");
  if (!t && !base) return;
  persistAuth(t?.trim() || session.token, base ?? undefined);
  url.searchParams.delete("token");
  history.replaceState(history.state, document.title, url.pathname + url.search + url.hash);
}

export interface RequestOptions {
  method?: string;
  json?: unknown;
  body?: BodyInit;
  headers?: Record<string, string>;
  query?: Record<string, string | number | boolean | undefined | null>;
  signal?: AbortSignal;
  redirect?: RequestRedirect;
}

export function buildUrl(path: string, query?: RequestOptions["query"]) {
  let url = (session.apiBase || "") + path;
  if (query) {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null && v !== "") q.set(k, String(v));
    const s = q.toString();
    if (s) url += (url.includes("?") ? "&" : "?") + s;
  }
  return url;
}

export async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...(opts.headers || {}) };
  if (session.token && !headers.Authorization) headers.Authorization = "Bearer " + session.token;
  let body = opts.body;
  if (opts.json !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.json);
  }
  const method = opts.method || (body ? "POST" : "GET");
  if (body || method === "DELETE") headers["X-Admin-Reason"] ||= reasonFor(session.role);
  // 读取最多等 30 秒，免得页面一直停在「正在读取」；写入不设时限，避免误报失败后重复提交
  const signal = opts.signal || (method === "GET" ? AbortSignal.timeout(30_000) : undefined);
  let res: Response;
  let data: unknown = {};
  try {
    res = await fetch(buildUrl(path, opts.query), { method, headers, body, signal, cache: "no-store", redirect: opts.redirect });
    data = await res.json().catch((e) => {
      if ((e as Error).name === "TimeoutError") throw e;
      return {}; // 非 JSON 响应
    });
  } catch (e) {
    if ((e as Error).name === "TimeoutError") throw new ApiError("服务器 30 秒没有响应，请稍后重试", 0, null);
    throw e;
  }
  if (!res.ok) {
    const d = data as { error?: string | { message?: string }; message?: string };
    const msg = (typeof d.error === "object" ? d.error?.message : d.error) || d.message || (res.status === 404 ? "服务器上没有这个功能，可能还没更新到和后台相同的版本" : `请求失败（${res.status}）`);
    throw new ApiError(msg, res.status, data);
  }
  return data as T;
}

/** 与旧版 duties 表一致：岗位 → 审计原因 */
function reasonFor(role: string) {
  return (
    { support: "support", finance: "billing", content: "publishing", release: "publishing", ai: "configuration" } as Record<string, string>
  )[role] || "maintenance";
}

/** 下载 CSV 等附件（带鉴权头，不经过地址栏暴露 token） */
export async function download(path: string, query: RequestOptions["query"], filename: string) {
  const res = await fetch(buildUrl(path, query), { headers: { Authorization: "Bearer " + session.token }, cache: "no-store" });
  if (!res.ok || !(res.headers.get("Content-Type") || "").startsWith("text/csv")) throw new ApiError("导出失败，请核对权限和日期", res.status, null);
  const blob = await res.blob();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
}
