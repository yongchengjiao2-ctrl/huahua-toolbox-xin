import { create } from "zustand";

/** 连接状态（本机微内核 / 远程云服务器）。localStorage 键与旧版完全一致。 */
export const STORAGE_CONN_KEY = "huahua_v6_conn_state";
export const STORAGE_CLOUD_LEASE_KEY = "huahua_v6_cloud_lease_cache";
export const STORAGE_BROWSER_MACHINE_KEY = "huahua_v6_browser_machine_id";
export const DEFAULT_OFFICIAL_CLOUD_URL = "https://huahua-toolbox.duckdns.org";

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

/** 构造带 token 的 WebSocket 地址。 */
export function buildWsUrl(pathWithQuery: string): string {
  const base = apiBase() || location.origin;
  const wsOrigin = base.replace(/^http:/i, "ws:").replace(/^https:/i, "wss:");
  const sep = pathWithQuery.includes("?") ? "&" : "?";
  const tok = useConn.getState().token;
  const tokPart = tok ? `${sep}token=${encodeURIComponent(tok)}` : "";
  return `${wsOrigin}${pathWithQuery}${tokPart}`;
}

/** 媒体/文件地址：相对路径补全为 API 基址，并附带 token（用于 <img>/<video>/<audio> 直接引用）。 */
export function authMediaUrl(raw: string | null | undefined): string {
  if (!raw) return "";
  const s = String(raw);
  if (/^(data:|blob:)/i.test(s)) return s;
  let url = /^https?:\/\//i.test(s) ? s : apiBase() + (s.startsWith("/") ? s : "/" + s);
  const tok = useConn.getState().token;
  if (tok && !/[?&]token=/.test(url)) url += (url.includes("?") ? "&" : "?") + "token=" + encodeURIComponent(tok);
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
