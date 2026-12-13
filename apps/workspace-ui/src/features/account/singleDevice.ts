import { passwordChangePending, CLOUD_SESSION_EVENT, DEFAULT_OFFICIAL_CLOUD_URL, STORAGE_CLOUD_SESSION_KEY, cloudChatRoute, setChatLoginReason, resolveClientMachineId, useConn, type AuthUser } from "@/core/conn";
import { useUi } from "@/core/ui-store";

/**
 * 一次只允许一台主机在线：
 * 登录成功后把官网（云端）登录令牌记在本机；每分钟向官网自检一次，
 * 账号在另一台电脑登录后，官网返回 SESSION_REPLACED，本机立即退出登录并提示。
 */
const KEY = STORAGE_CLOUD_SESSION_KEY;
const CHECK_MS = 60_000;
export const SESSION_REPLACED_MESSAGE = "该账号已在另一台电脑登录，本机已自动退出。如需继续使用请重新登录。";

interface CloudSession {
  base: string;
  token: string;
}

function announce() {
  try {
    window.dispatchEvent(new Event(CLOUD_SESSION_EVENT));
  } catch {
    /* ignore */
  }
}

export function saveCloudSession(base: string, token: string, user?: AuthUser | null) {
  const b = String(base || "").replace(/\/+$/, "");
  if (!b || !token) return;
  try {
    setChatLoginReason("");
    localStorage.setItem(KEY, JSON.stringify({ base: b, token, user: user || null }));
  } catch {
    /* ignore */
  }
  announce();
}

export function clearCloudSession() {
  try {
    setChatLoginReason("");
    localStorage.removeItem(KEY);
  } catch {
    /* ignore */
  }
  announce();
}

function readCloudSession(): CloudSession | null {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return null;
    const v = JSON.parse(raw);
    if (v && typeof v.base === "string" && typeof v.token === "string" && v.base && v.token) return v;
  } catch {
    /* ignore */
  }
  return null;
}

/** 当前应自检的会话：优先记下的官网会话；直连远程服务器时用当前令牌。 */
function currentSession(): CloudSession | null {
  const saved = readCloudSession();
  if (saved) return saved;
  const c = useConn.getState();
  if (c.mode === "remote" && c.remoteUrl && c.token) return { base: c.remoteUrl.replace(/\/+$/, ""), token: c.token };
  return null;
}

export function handleSessionReplaced() {
  clearCloudSession();
  useConn.getState().clearAuth();
  useUi.getState().openLogin(SESSION_REPLACED_MESSAGE);
}

let checking = false;
export async function checkSingleDeviceSession(): Promise<void> {
  if (checking) return;
  if (!useConn.getState().token) return;
  const s = currentSession();
  if (!s) return;
  checking = true;
  try {
    const res = await fetch(`${s.base}/api/v1/auth/session-check`, {
      headers: { Authorization: `Bearer ${s.token}` },
      cache: "no-store",
    });
    if (res.status === 401) {
      let code = "";
      try {
        code = String((await res.json())?.errorCode || "");
      } catch {
        /* ignore */
      }
      if (code === "SESSION_REPLACED" && !passwordChangePending() && currentSession()?.token === s.token) handleSessionReplaced();
    }
  } catch {
    /* 离线或官网不可达时不打扰用户 */
  } finally {
    checking = false;
  }
}

let started = false;
export function startSingleDeviceWatch() {
  if (started || typeof window === "undefined") return;
  started = true;
  window.setInterval(() => void checkSingleDeviceSession(), CHECK_MS);
  window.addEventListener("focus", () => void checkSingleDeviceSession());
  window.setTimeout(() => void checkSingleDeviceSession(), 5_000);
}

export const OFFICIAL_CLOUD_URL = DEFAULT_OFFICIAL_CLOUD_URL;

/** 仅恢复当前桌面用户的官网会话，不改变本机内核连接或保存密码。 */
export async function connectDesktopChat(account: string, password: string) {
  const local = useConn.getState();
  if (local.mode !== "local" || !local.token || cloudChatRoute()) return;
  try {
    const signal = AbortSignal.timeout(20000);
    const { loginAgainstBase, extractAuthToken } = await import("./portal");
    const base = DEFAULT_OFFICIAL_CLOUD_URL;
    const data = await loginAgainstBase(base, account.trim(), password, resolveClientMachineId(), signal);
    const token = extractAuthToken(data);
    if (!token) throw new Error("官网没有返回登录凭证");
    const current = useConn.getState();
    if (current.mode !== "local" || current.token !== local.token || signal.aborted) return;
    const username = local.user?.username;
    if (username && username !== "local-admin" && data.user?.username &&
        username.toLowerCase() !== data.user.username.toLowerCase() &&
        username.toLowerCase() !== account.trim().toLowerCase()) {
      throw new Error("请使用与本机账号对应的花花账号");
    }
    saveCloudSession(base, token, data.user);
    if (!cloudChatRoute()) throw new Error("无法保存官网会话，请检查本机存储");
  } catch (err) {
    const current = useConn.getState();
    if (current.mode !== "local" || current.token !== local.token || cloudChatRoute()) return;
    const reason = err instanceof DOMException && /Timeout|Abort/.test(err.name)
      ? "连接云端聊天服务超时"
      : err instanceof TypeError ? "无法连接云端聊天服务，请检查网络"
      : err instanceof Error && err.message || "云端聊天登录失败";
    setChatLoginReason(reason);
    announce();
  }
}
