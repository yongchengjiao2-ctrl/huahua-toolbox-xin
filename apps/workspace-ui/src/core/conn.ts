import { create } from "zustand";

/** 连接状态（本机微内核 / 远程云服务器）。localStorage 键与旧版完全一致。 */
export const STORAGE_CONN_KEY = "huahua_v6_conn_state";
export const STORAGE_CLOUD_LEASE_KEY = "huahua_v6_cloud_lease_cache";
export const STORAGE_BROWSER_MACHINE_KEY = "huahua_v6_browser_machine_id";
export const DEFAULT_OFFICIAL_CLOUD_URL = "https://huahua-toolbox.duckdns.org";
/** 官网登录会话（桌面端登录时一并登录官网）。 */
export const STORAGE_CLOUD_SESSION_KEY = "huahua_cloud_session_v1";
export const CLOUD_SESSION_EVENT = "huahua:cloud-session";

export interface AuthUser {
  id: string;
  username: string;
  displayName?: string;
  role?: string; // "admin" | "member" | ...
  avatarUrl?: string;
  signature?: string;
  friendCode?: string;
  phone?: string;
  phoneMasked?: string;
  tokenVersion?: number;
  [k: string]: any;
}

export interface ConnState {
  mode: "local" | "remote";
  remoteUrl: string;
  token: string;
  user: AuthUser | null;
}

function loadSavedConn(): ConnState {
  try {
    if (typeof window !== "undefined" && (location.hostname === "127.0.0.1" || location.hostname === "localhost")) {
      const hash = String(location.hash || "");
      const m = hash.match(/(?:^|[#&])hh_local_token=([^&]+)/);
      if (m && m[1]) {
        const hashTok = decodeURIComponent(m[1]).trim();
        const cleanedHash = hash
          .replace(/^#/, "")
          .split("&")
          .filter((part) => part && !part.startsWith("hh_local_token="))
          .join("&");
        history.replaceState(null, "", location.pathname + location.search + (cleanedHash ? "#" + cleanedHash : ""));
        if (hashTok) {
          const seeded: ConnState = { mode: "local", remoteUrl: "", token: hashTok, user: null };
          localStorage.setItem(STORAGE_CONN_KEY, JSON.stringify(seeded));
          return seeded;
        }
      }
    }
    const raw = localStorage.getItem(STORAGE_CONN_KEY);
    if (raw) {
      const p = JSON.parse(raw);
      return {
        mode: p.mode === "remote" ? "remote" : "local",
        remoteUrl: String(p.remoteUrl || "").replace(/\/+$/, ""),
        token: String(p.token || ""),
        user: p.user || null,
      };
    }
  } catch {
    /* ignore */
  }
  return { mode: "local", remoteUrl: "", token: "", user: null };
}

interface ConnStore extends ConnState {
  setConn: (patch: Partial<ConnState>) => void;
  clearAuth: () => void;
}

export const useConn = create<ConnStore>((set, get) => ({
  ...loadSavedConn(),
  setConn: (patch) => {
    set(patch);
    persist(get());
  },
  clearAuth: () => {
    setChatLoginReason("");
    set({ token: "", user: null });
    persist(get());
  },
}));

function persist(s: ConnState) {
  try {
    localStorage.setItem(
      STORAGE_CONN_KEY,
      JSON.stringify({ mode: s.mode, remoteUrl: s.remoteUrl, token: s.token, user: s.user })
    );
  } catch {
    /* ignore */
  }
}

/** API 基础地址：远程模式返回远程服务器地址，本机模式返回空串（同源）。 */
export function apiBase(): string {
  const c = useConn.getState();
  if (c.mode === "remote" && c.remoteUrl) return c.remoteUrl.replace(/\/+$/, "");
  return "";
}

/** 当前生效的用户 ID（未登录时为本机管理员 local-admin）。 */
export function effectiveUserId(): string {
  const u = useConn.getState().user;
  return (u && u.id) || "local-admin";
}

let serverModeKnown = false;
export function setServerModeKnown(v: boolean) {
  serverModeKnown = v;
}

/** 与旧版 isCurrentUserAdmin 一致：已登录看角色；未登录时，本机微内核视为管理员。 */
export function isAdmin(): boolean {
  const u = useConn.getState().user;
  if (u) return u.role === "admin";
  return !serverModeKnown;
}

export interface CloudChatRoute {
  base: string;
  token: string;
  user: AuthUser | null;
}

/**
 * 桌面端聊天走官网服务器：不同电脑上的用户才能互相搜到、加好友、实时聊天。
 * 服务器只中转消息，不保存聊天内容；聊天记录保存在本机（见 chatArchive）。
 * 网页端本来就连官网，不需要改道；未登录官网时退回本机。
 */
export function cloudChatRoute(): CloudChatRoute | null {
  const c = useConn.getState();
  if (c.mode !== "local" || !c.token) return null;
  try {
    const v = JSON.parse(localStorage.getItem(STORAGE_CLOUD_SESSION_KEY) || "null");
    if (v && typeof v.base === "string" && typeof v.token === "string" && v.base && v.token) {
      return { base: v.base.replace(/\/+$/, ""), token: v.token, user: v.user || null };
    }
  } catch {
    /* ignore */
  }
  return null;
}

/** 记下官网账号信息（聊天里的“我”是官网账号）。 */
export function saveCloudChatUser(user: AuthUser | null) {
  try {
    const v = JSON.parse(localStorage.getItem(STORAGE_CLOUD_SESSION_KEY) || "null");
    if (!v || !user) return;
    localStorage.setItem(STORAGE_CLOUD_SESSION_KEY, JSON.stringify({ ...v, user }));
  } catch {
    /* ignore */
  }
}

/**
 * 桌面端好友聊天只走官网服务器，不再退回本机：没有官网登录（老版本升级后沿用的登录、离线登录）时需要重新登录。
 */
export function chatNeedsCloudLogin(): boolean {
  const c = useConn.getState();
  return c.mode === "local" && Boolean(c.token) && !cloudChatRoute();
}

/** 官网聊天令牌失效：丢掉记下的官网会话，聊天界面随即提示重新登录。 */
export function dropCloudChatSession(reason = "") {
  setChatLoginReason(reason);
  try {
    localStorage.removeItem(STORAGE_CLOUD_SESSION_KEY);
  } catch {
    /* ignore */
  }
  if (typeof window !== "undefined") window.dispatchEvent(new Event(CLOUD_SESSION_EVENT));
}

/** 聊天相关的接口与实时连接。 */
export function isChatPath(path: string): boolean {
  return path.startsWith("/api/v1/chat/") || path.startsWith("/ws/chat");
}

/** 聊天接口实际使用的地址与令牌。 */
export function chatEndpoint(): { base: string; token: string; cloud: boolean } {
  const r = cloudChatRoute();
  if (r) return { base: r.base, token: r.token, cloud: true };
  return { base: apiBase(), token: useConn.getState().token, cloud: false };
}

/** 聊天里“我”的用户 ID。 */
export function chatUserId(): string {
  const r = cloudChatRoute();
  if (r) return (r.user && r.user.id) || "";
  return effectiveUserId();
}

/** 聊天里“我”的账号信息。 */
export function chatUser(): AuthUser | null {
  const r = cloudChatRoute();
  if (r && r.user) return r.user;
  return useConn.getState().user;
}

/** 构造带 token 的 WebSocket 地址。 */
export function buildWsUrl(pathWithQuery: string): string {
  const route = isChatPath(pathWithQuery) ? chatEndpoint() : null;
  const base = (route ? route.base : apiBase()) || location.origin;
  const wsOrigin = base.replace(/^http:/i, "ws:").replace(/^https:/i, "wss:");
  const sep = pathWithQuery.includes("?") ? "&" : "?";
  const tok = route ? route.token : useConn.getState().token;
  const tokPart = tok ? `${sep}token=${encodeURIComponent(tok)}` : "";
  return `${wsOrigin}${pathWithQuery}${tokPart}`;
}

/** 媒体/文件地址：相对路径补全为 API 基址，并附带 token（用于 <img>/<video>/<audio> 直接引用）。 */
export function authMediaUrl(raw: string | null | undefined): string {
  if (!raw) return "";
  const s = String(raw);
  if (/^(data:|blob:)/i.test(s)) return s;
  const rel = s.startsWith("/") ? s : "/" + s;
  const route = !/^https?:\/\//i.test(s) && isChatPath(rel) ? chatEndpoint() : null;
  let url = /^https?:\/\//i.test(s) ? s : (route ? route.base : apiBase()) + rel;
  const tok = route ? route.token : useConn.getState().token;
  if (tok && !/[?&]token=/.test(url)) url += (url.includes("?") ? "&" : "?") + "token=" + encodeURIComponent(tok);
  return url;
}

/** 聊天里的头像/图片/语音地址：相对地址指向聊天服务器（本机记录里的附件仍指向本机）。 */
export function chatMediaUrl(raw: string | null | undefined): string {
  if (!raw) return "";
  const s = String(raw);
  if (/^(data:|blob:|https?:)/i.test(s)) return authMediaUrl(s);
  const rel = s.startsWith("/") ? s : "/" + s;
  if (rel.startsWith("/api/v1/chat-archive/")) return authMediaUrl(rel);
  const ep = chatEndpoint();
  let url = ep.base + rel;
  if (ep.token && !/[?&]token=/.test(url)) url += (url.includes("?") ? "&" : "?") + "token=" + encodeURIComponent(ep.token);
  return url;
}

/** 本机硬件机器码：桌面壳注入 > 内核 health > 授权状态 > 浏览器持久化随机码。 */
let healthMachineId = "";
let licenseMachineId = "";
export function setKnownMachineIds(ids: { health?: string; license?: string }) {
  if (ids.health) healthMachineId = ids.health;
  if (ids.license) licenseMachineId = ids.license;
}

export function resolveClientMachineId(): string {
  const w = window as any;
  if (w.__HUAHUA_NATIVE_MACHINE_ID__) return String(w.__HUAHUA_NATIVE_MACHINE_ID__).trim().toUpperCase();
  if (healthMachineId) return healthMachineId.trim().toUpperCase();
  if (licenseMachineId) return licenseMachineId.trim().toUpperCase();
  try {
    const saved = localStorage.getItem(STORAGE_BROWSER_MACHINE_KEY);
    if (saved && /^HHM-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(saved)) return saved;
    const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";
    const bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    let out = "HHM-";
    for (let i = 0; i < 16; i++) {
      if (i > 0 && i % 4 === 0) out += "-";
      out += chars[bytes[i] % chars.length];
    }
    localStorage.setItem(STORAGE_BROWSER_MACHINE_KEY, out);
    return out;
  } catch {
    return "HHM-WEB0-CLNT-0000-0001";
  }
}

/** 令牌失效的原因服务器不细分：过期、别处改了密码、账号被停用都会走到这里。 */
export const AUTH_EXPIRED_MESSAGE = "登录已失效，可能是登录过期，或密码在别处修改过。请用最新的密码重新登录。";
export const CLOUD_EXPIRED_MESSAGE = "云端登录已失效，可能是登录过期，或密码在别处修改过。请退出登录，再用最新的密码重新登录。";

const CHAT_REASON_KEY = "huahua_chat_login_reason";

export function setChatLoginReason(reason: string) {
  try {
    if (reason) localStorage.setItem(CHAT_REASON_KEY, reason);
    else localStorage.removeItem(CHAT_REASON_KEY);
  } catch { /* 存储不可用时仍可显示默认原因 */ }
}

export function chatLoginReason() {
  const fallback = "当前仅登录了本机工作台，没有可用的云端聊天会话。";
  try {
    return localStorage.getItem(CHAT_REASON_KEY) || fallback;
  } catch {
    return fallback;
  }
}

// 改密接口在响应返回前会撤销旧令牌，独立窗口需等新令牌写入后再判断。
const PASSWORD_CHANGE_KEY = "hh.password.changing";
export function passwordChangePending() {
  try { return Number(localStorage.getItem(PASSWORD_CHANGE_KEY)) > Date.now(); }
  catch { return false; }
}
export function setPasswordChangePending(active: boolean) {
  try {
    if (active) localStorage.setItem(PASSWORD_CHANGE_KEY, String(Date.now() + 45000));
    else localStorage.removeItem(PASSWORD_CHANGE_KEY);
  } catch { /* storage unavailable */ }
}
