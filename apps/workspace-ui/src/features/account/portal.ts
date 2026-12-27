import { ApiError, errMsg } from "@/core/api";
import { apiBase, DEFAULT_OFFICIAL_CLOUD_URL, resolveClientMachineId, useConn, STORAGE_CLOUD_LEASE_KEY, type AuthUser } from "@/core/conn";
import { openExternalUrl } from "@/core/desktop";
import { clearCloudSession } from "./singleDevice";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { toast } from "@/ui";

export function normalizeUrl(u: string): string {
  return String(u || "").trim().replace(/\/+$/, "");
}

export interface AuthSuccessPayload {
  coreToken?: string;
  accessToken?: string;
  token?: string;
  coreUserId?: string;
  friendCode?: string;
  user?: AuthUser;
  isNewUser?: boolean;
}

/** 从各类认证响应中统一提取登录凭证 */
export function extractAuthToken(data: AuthSuccessPayload | null | undefined): string {
  if (!data) return "";
  return String(data.coreToken || data.accessToken || data.token || "").trim();
}

/**
 * 直连指定服务器或本机同源引擎（base 为空串时请求当前同源引擎）。
 * 自动附带 X-Huahua-Machine-Id；非 2xx 抛出 ApiError。
 */
export async function remoteJson<T = any>(
  base: string,
  path: string,
  opts: { method?: "GET" | "POST"; body?: any; machine?: boolean; token?: string; signal?: AbortSignal; fallbackError?: string } = {}
): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (opts.token) headers.Authorization = "Bearer " + opts.token;
  if (opts.machine) headers["X-Huahua-Machine-Id"] = resolveClientMachineId();
  const res = await fetch(normalizeUrl(base) + path, {
    signal: opts.signal,
    method: opts.method || (opts.body !== undefined ? "POST" : "GET"),
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  });
  const data: any = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(
      data.error || opts.fallbackError || `请求失败 (${res.status})`,
      res.status,
      data.errorCode || data.code || "",
      data
    );
  }
  return data as T;
}

export async function loginAgainstBase(base: string, account: string, password: string, machineId: string, signal?: AbortSignal): Promise<any> {
  try {
    return await remoteJson(base, "/api/v1/auth/login", {
      body: { username: account, password, machineId },
      machine: true, signal,
      fallbackError: "登录失败，请检查账号或密码",
    });
  } catch (primaryErr) {
    const status = primaryErr instanceof ApiError ? primaryErr.status : 0;
    const code = primaryErr instanceof ApiError ? primaryErr.errorCode : "";
    if (code === "ACCOUNT_MACHINE_BOUND" || code === "MACHINE_FROZEN") {
      throw primaryErr;
    }
    if (status === 401 || status === 404 || status === 400) {
      return await remoteJson(base, "/api/v1/portal/auth/login", {
        body: {
          loginType: "password",
          account,
          username: account,
          password,
          machineId,
        },
        machine: true, signal,
        fallbackError: errMsg(primaryErr) || "登录失败，请检查账号或密码",
      });
    }
    throw primaryErr;
  }
}


/* ------------------------------------------------------------------ 网页门户 */
export function resolvePortalBaseUrl(overrideUrl = ""): string {
  const raw = normalizeUrl(overrideUrl);
  if (raw) return raw;
  const base = apiBase();
  if (base) return base;
  return normalizeUrl(location.origin);
}

/** 官网页面所在的服务器（网页端与桌面端共用一套账号）：本机内核时用官方云端地址 */
function websiteBase(): string {
  const host = typeof location !== "undefined" ? location.hostname.toLowerCase() : "";
  const loopback = host === "127.0.0.1" || host === "localhost" || host === "::1";
  const base = apiBase() || (loopback && DEFAULT_OFFICIAL_CLOUD_URL ? DEFAULT_OFFICIAL_CLOUD_URL : location.origin);
  return normalizeUrl(base);
}

/** 注册统一走网页注册页 */
export function registerPageUrl(): string {
  return websiteBase() + "/website/register.html?from=app";
}

/** 打开官网找回密码页。先确认服务器有这个功能，旧服务器上打开只会是 404。返回空串表示已打开，否则是给用户看的原因。 */
export async function openResetPage(): Promise<string> {
  const base = websiteBase();
  try {
    const info = await remoteJson(base, "/api/v1/portal/site-info", { signal: AbortSignal.timeout(15000) });
    if (info?.passwordResetEnabled !== true) return "暂时不能自助找回密码，请联系客服，由站长帮你重置。";
  } catch (e) {
    return e instanceof ApiError ? "暂时不能自助找回密码，请联系客服，由站长帮你重置。" : "连接不上官网，请检查网络后重试。";
  }
  openExternalUrl(base + "/website/reset.html?from=app");
  return "";
}

export function openRegisterPage() {
  openExternalUrl(registerPageUrl());
}

/** 在浏览器新窗口打开网页门户 */
export function openWebPortalEntry(pathSuffix = "/portal", overrideBase = "") {
  const target = resolvePortalBaseUrl(overrideBase) + pathSuffix;
  window.open(target, "_blank", "noopener");
  toast.info("已在浏览器打开网页门户", { title: target });
}

/* ------------------------------------------------------------------ 登录完成 / 模式切换 */

/** 统一登录/注册收口：提取 coreToken || accessToken || token → 写入会话 → 刷新 /api/v1/auth/me → 重新进入工作区 */
export async function completeAuthLogin(
  mode: "local" | "remote",
  remoteUrl: string,
  data: AuthSuccessPayload
) {
  const tok = extractAuthToken(data);
  if (!tok) throw new Error("服务器没有返回有效的登录凭证");

  const nextRemoteUrl = mode === "remote" ? normalizeUrl(remoteUrl) : "";
  const initialUser: AuthUser | null = data.user
    ? {
        ...data.user,
        id: data.coreUserId || data.user.id,
        friendCode: data.friendCode || data.user.friendCode,
      }
    : null;

  useConn.getState().setConn({
    mode,
    remoteUrl: nextRemoteUrl,
    token: tok,
    user: initialUser,
  });

  // 立即刷新 /api/v1/auth/me 获取完整的个人资料（头像、好友号、签名、手机号等）
  const freshUser = await useSession
    .getState()
    .refreshMe()
    .catch(() => null);
  const finalUser = freshUser || initialUser;

  useUi.getState().closeLogin();
  const displayName = finalUser?.displayName || finalUser?.username || "花花创作者";
  toast.success(data.isNewUser ? `注册成功，欢迎加入花花工具箱，${displayName}` : `欢迎回来，${displayName}`, {
    title: mode === "remote" ? "已连接云端服务" : "登录成功",
  });
  await useSession.getState().bootstrap();
}

/** 兼容旧调用：云端远程登录收口 */
export async function completeRemoteLogin(remoteUrl: string, data: AuthSuccessPayload) {
  const normalized = normalizeUrl(remoteUrl);
  const mode: "local" | "remote" = normalized ? "remote" : "local";
  return completeAuthLogin(mode, normalized, data);
}

/** 切回本机离线模式（免登录）；若本地缓存了云端离线租约，自动导入本机内核以保留会员权益 */
export async function switchToLocalMode() {
  useConn.getState().setConn({ mode: "local", remoteUrl: "", token: "", user: null });
  try {
    const cachedRaw = localStorage.getItem(STORAGE_CLOUD_LEASE_KEY);
    if (cachedRaw) {
      const cached = JSON.parse(cachedRaw);
      if (cached && cached.lease) {
        await fetch("/api/v1/membership/lease/import", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            lease: cached.lease,
            publicKey: cached.publicKey || cached.lease.publicKey || "",
          }),
        });
      }
    }
  } catch {
    /* 租约导入失败不影响切换 */
  }
  useUi.getState().closeLogin();
  toast.success("已切换到本机模式");
  await useSession.getState().bootstrap();
}

/** 退出当前账号 */
export function logoutRemote() {
  const mode = useConn.getState().mode;
  clearCloudSession();
  useConn.getState().clearAuth();
  // 花花画布的登录 Cookie 是 HttpOnly，由服务端一起清掉
  void fetch("/yingce-canvas/session/logout", { method: "POST", credentials: "same-origin", keepalive: true }).catch(() => undefined);
  toast("已退出当前账号");
  if (mode === "local") {
    void useSession.getState().bootstrap();
  }
}
