import { useConn, apiBase, chatEndpoint, chatNeedsCloudLogin, chatLoginReason, dropCloudChatSession, isChatPath, resolveClientMachineId, AUTH_EXPIRED_MESSAGE, CLOUD_EXPIRED_MESSAGE } from "./conn";
import { useUi } from "./ui-store";
import { isInDesktopShell } from "./desktop";

// The desktop downloader owns the local login, proxy and destination folder,
// even when the workspace is connected to a remote account server.
export function usesDesktopVideoEngine(): boolean {
  return isInDesktopShell() && ["127.0.0.1", "localhost", "[::1]"].includes(location.hostname);
}

export interface ApiOptions extends Omit<RequestInit, "body"> {
  /** JSON 对象会自动序列化；也可传 string / FormData / Blob。 */
  body?: any;
  /** 401 时不弹出登录框（静默探测类请求）。 */
  skipAuthPrompt?: boolean;
  /** 402/403 授权类错误时不弹出设备授权框。 */
  skipLicensePrompt?: boolean;
  /** 返回原始 Response（用于下载文件等）。 */
  raw?: boolean;
}

export class ApiError extends Error {
  status: number;
  errorCode: string;
  payload: any;
  diagnostic: any;
  constructor(message: string, status: number, errorCode: string, payload: any) {
    super(message);
    this.status = status;
    this.errorCode = errorCode;
    this.payload = payload;
    this.diagnostic = (payload && (payload.diagnostic || (payload.task && payload.task.diagnostic))) || null;
  }
}

const LICENSE_CODES_403 = new Set([
  "MACHINE_MISMATCH",
  "ACCOUNT_MACHINE_BOUND",
  "MACHINE_FROZEN",
  "LICENSE_EXPIRED",
  "LICENSE_REVOKED",
]);

/** POST 成功后刷新授权额度的钩子（由 session 注册，避免循环依赖）。 */
let afterMutationHook: (() => void) | null = null;
export function setAfterMutationHook(fn: () => void) {
  afterMutationHook = fn;
}

/** 团队模式席位与工作空间模式请求头提供器（由 core/team 注册，避免循环依赖）。 */
let teamHeadersProvider:
  | (() => { memberId?: string; seatToken?: string; workspaceMode?: "personal" | "team" } | null)
  | null = null;
export function setTeamHeadersProvider(
  fn: () => { memberId?: string; seatToken?: string; workspaceMode?: "personal" | "team" } | null
) {
  teamHeadersProvider = fn;
}

// Desktop local-admin is shared by users on this PC. Personal reports must
// use the signed-in account, including direct CSV downloads.
function reportRoute(path: string) {
  if (!/^\/api\/v1\/studio\/(?:drama-metrics|drama-registry|dramas)(?:[/?]|$)/.test(path)
      && path !== "/api/v1/studio/home-dashboard?reports=1") return null;
  const route = chatEndpoint();
  if (useConn.getState().mode === "local" && !route.cloud && ["127.0.0.1", "localhost", "[::1]"].includes(location.hostname))
    throw new ApiError("请登录花花账号后访问个人剧集日报", 401, "REPORT_ACCOUNT_REQUIRED", {});
  return route;
}

function buildHeaders(opts: ApiOptions, isJsonBody: boolean, tokenOverride?: string): Record<string, string> {
  const headers: Record<string, string> = { ...((opts.headers as Record<string, string>) || {}) };
  if (isJsonBody && !headers["Content-Type"]) headers["Content-Type"] = "application/json";
  const tok = tokenOverride !== undefined ? tokenOverride : useConn.getState().token;
  if (tok) headers["Authorization"] = "Bearer " + tok;
  const mid = resolveClientMachineId();
  if (mid && !headers["X-Huahua-Machine-Id"]) headers["X-Huahua-Machine-Id"] = mid;
  const teamSeat = teamHeadersProvider?.();
  if (teamSeat?.workspaceMode && !headers["X-Huahua-Workspace-Mode"]) {
    headers["X-Huahua-Workspace-Mode"] = teamSeat.workspaceMode;
  }
  if (teamSeat?.workspaceMode !== "personal") {
    if (teamSeat?.memberId && !headers["X-Huahua-Team-Member-Id"]) {
      headers["X-Huahua-Team-Member-Id"] = teamSeat.memberId;
    }
    if (teamSeat?.seatToken && !headers["X-Huahua-Team-Seat-Token"]) {
      headers["X-Huahua-Team-Seat-Token"] = teamSeat.seatToken;
    }
  }
  return headers;
}

/**
 * 统一 API 客户端（行为与旧版 api() 完全一致）：
 * - 自动附带 Bearer Token 与 X-Huahua-Machine-Id
 * - 401 → 清除登录态并弹出登录对话框
 * - 402 TRIAL_EXHAUSTED / 403 授权类错误 → 弹出设备授权对话框
 * - 非 2xx 抛出 ApiError（message 为后端 error 字段）
 */
export async function api<T = any>(path: string, opts: ApiOptions = {}): Promise<T> {
  const { body, skipAuthPrompt, skipLicensePrompt, raw, ...rest } = opts;
  let finalBody: BodyInit | undefined;
  let isJson = false;
  if (body === undefined || body === null) {
    finalBody = undefined;
    isJson = true; // 与旧版一致：默认始终携带 JSON Content-Type
  } else if (typeof body === "string") {
    finalBody = body;
    isJson = true;
  } else if (body instanceof FormData || body instanceof Blob || body instanceof ArrayBuffer || body instanceof URLSearchParams) {
    finalBody = body as BodyInit;
    isJson = false;
  } else {
    finalBody = JSON.stringify(body);
    isJson = true;
  }

  // 桌面端的聊天接口发往官网服务器（只中转、不保存聊天内容）
  if (isChatPath(path) && chatNeedsCloudLogin()) {
    throw new ApiError(chatLoginReason(), 401, "CHAT_CLOUD_LOGIN_REQUIRED", {});
  }
  const report = reportRoute(path);
  const route = isChatPath(path) ? chatEndpoint() : report;
  const cloudChat = Boolean(!report && route?.cloud);
  const localVideo = path.startsWith("/api/v1/creation/video/") && usesDesktopVideoEngine();
  const res = await fetch((localVideo ? location.origin : route ? route.base : apiBase()) + path, {
    ...rest,
    body: finalBody,
    headers: buildHeaders(opts, isJson, localVideo && apiBase() ? "" : route?.token),
  });

  if (report && report.token !== chatEndpoint().token)
    throw new ApiError("账号已切换，请刷新个人日报", 401, "REPORT_ACCOUNT_CHANGED", {});
  if (raw && res.ok) return res as any;

  let data: any = {};
  const ctype = res.headers.get("content-type") || "";
  try {
    if (ctype.includes("application/json")) data = await res.json();
    else {
      const txt = await res.text();
      try {
        data = JSON.parse(txt);
      } catch {
        data = { text: txt };
      }
    }
  } catch {
    data = {};
  }

  if (res.status === 401 && cloudChat && route?.token !== chatEndpoint().token) {
    throw new ApiError("聊天登录状态已更新", 401, "CHAT_SESSION_CHANGED", {});
  }
  if (res.status === 401 && cloudChat && data.errorCode !== "SESSION_REPLACED") {
    // 官网聊天令牌过期：不影响本机登录，聊天界面改为提示重新登录
    dropCloudChatSession(CLOUD_EXPIRED_MESSAGE);
    throw new ApiError(chatLoginReason(), 401, data.errorCode || "CHAT_CLOUD_EXPIRED", data);
  }

  if (res.status === 401 && !skipAuthPrompt) {
    useConn.getState().clearAuth();
    useUi.getState().openLogin(
      data.errorCode === "SESSION_REPLACED"
        ? "该账号已在另一台电脑登录，本机已自动退出。如需继续使用请重新登录。"
        : AUTH_EXPIRED_MESSAGE
    );
    throw new ApiError(data.error || "未登录或访问令牌已失效", 401, data.errorCode || "", data);
  }

  if (!res.ok) {
    const errCode = data.errorCode || data.code || "";
    if (
      !skipLicensePrompt &&
      ((res.status === 402 && errCode === "TRIAL_EXHAUSTED") || (res.status === 403 && LICENSE_CODES_403.has(errCode)))
    ) {
      useUi.getState().openLicense({
        alertCode: errCode,
        alertMessage: data.error || "当前设备需要完成授权核验",
        quotaData: data,
      });
    }
    throw new ApiError(data.error || `请求失败 (${res.status})`, res.status, errCode, data);
  }

  const method = (rest.method || "GET").toUpperCase();
  if (
    method === "POST" &&
    !path.startsWith("/api/v1/license/") &&
    !path.startsWith("/api/v1/chat/") &&
    !path.startsWith("/api/v1/auth/")
  ) {
    afterMutationHook?.();
  }
  return data as T;
}

/** 便捷方法 */
api.get = <T = any>(path: string, opts: ApiOptions = {}) => api<T>(path, { ...opts, method: "GET" });
api.post = <T = any>(path: string, body?: any, opts: ApiOptions = {}) => api<T>(path, { ...opts, method: "POST", body });
api.put = <T = any>(path: string, body?: any, opts: ApiOptions = {}) => api<T>(path, { ...opts, method: "PUT", body });
api.patch = <T = any>(path: string, body?: any, opts: ApiOptions = {}) => api<T>(path, { ...opts, method: "PATCH", body });
api.del = <T = any>(path: string, body?: any, opts: ApiOptions = {}) => api<T>(path, { ...opts, method: "DELETE", body });

/** 构造查询串：自动忽略 undefined / null / 空串 */
export function qs(params: Record<string, any>): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "") continue;
    sp.set(k, String(v));
  }
  const s = sp.toString();
  return s ? "?" + s : "";
}

/**
 * 下载文件（GET 或 POST），带鉴权头；自动解析 Content-Disposition 文件名并触发浏览器保存。
 */
export async function downloadFile(path: string, fallbackName = "download", opts: ApiOptions = {}): Promise<void> {
  const { body, ...rest } = opts;
  const isJson = body !== undefined && !(body instanceof FormData);
  const report = reportRoute(path);
  const res = await fetch((report?.base ?? apiBase()) + path, {
    ...rest,
    body: body === undefined ? undefined : isJson ? JSON.stringify(body) : body,
    headers: buildHeaders(opts, isJson, report?.token),
  });
  if (!res.ok) {
    let msg = `下载失败 (${res.status})`;
    try {
      const j = await res.json();
      if (j && j.error) msg = j.error;
    } catch {
      /* ignore */
    }
    throw new ApiError(msg, res.status, "", null);
  }
  const blob = await res.blob();
  let name = fallbackName;
  const cd = res.headers.get("content-disposition") || "";
  const m1 = /filename\*=UTF-8''([^;]+)/i.exec(cd);
  const m2 = /filename="?([^";]+)"?/i.exec(cd);
  if (m1) name = decodeURIComponent(m1[1]);
  else if (m2) name = m2[1];
  saveBlob(blob, name);
}

export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}

/** 把 File 读成 base64 dataURL（部分上传接口使用 JSON base64） */
export function readFileAsDataUrl(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result || ""));
    r.onerror = () => reject(r.error || new Error("读取文件失败"));
    r.readAsDataURL(file);
  });
}

export function errMsg(e: unknown): string {
  if (!e) return "未知错误";
  if (e instanceof Error) return e.message;
  return String(e);
}
