import { DEFAULT_OFFICIAL_CLOUD_URL, useConn } from "@/core/conn";
import { useUi } from "@/core/ui-store";

/**
 * 一次只允许一台主机在线：
 * 登录成功后把官网（云端）登录令牌记在本机；每分钟向官网自检一次，
 * 账号在另一台电脑登录后，官网返回 SESSION_REPLACED，本机立即退出登录并提示。
 */
const KEY = "huahua_cloud_session_v1";
const CHECK_MS = 60_000;
export const SESSION_REPLACED_MESSAGE = "该账号已在另一台电脑登录，本机已自动退出。如需继续使用请重新登录。";

interface CloudSession {
  base: string;
  token: string;
}

export function saveCloudSession(base: string, token: string) {
  const b = String(base || "").replace(/\/+$/, "");
  if (!b || !token) return;
  try {
    localStorage.setItem(KEY, JSON.stringify({ base: b, token }));
    syncPlayer(b,token);
  } catch {
    /* ignore */
  }
}

export function clearCloudSession() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* ignore */
  }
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
let lastPluginCheck=0;
function syncPlayer(base:string,token:string){
  if(base!==DEFAULT_OFFICIAL_CLOUD_URL || !token || Date.now()-lastPluginCheck<60000)return;
  const host=(window as any).chrome?.webview;
  if(host){lastPluginCheck=Date.now();host.postMessage(JSON.stringify({type:"sync_music_plugin",session:token}));}
}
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
    if(res.ok)syncPlayer(s.base,s.token);
    if (res.status === 401) {
      let code = "";
      try {
        code = String((await res.json())?.errorCode || "");
      } catch {
        /* ignore */
      }
      if (code === "SESSION_REPLACED") handleSessionReplaced();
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
