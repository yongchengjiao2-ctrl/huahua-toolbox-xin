import { create } from "zustand";
import { api, setAfterMutationHook } from "./api";
import {
  useConn,
  apiBase,
  effectiveUserId,
  cloudChatRoute,
  setKnownMachineIds,
  setServerModeKnown,
  STORAGE_CLOUD_LEASE_KEY,
} from "./conn";
import { useUi } from "./ui-store";
import { setHuahuaCutSessionProvider, setYingceSessionContextProvider, syncYingceSession } from "./desktop";

export interface CatalogTool {
  id: string;
  group: string;
  name: string;
  icon: string;
  badge?: string;
  localSupported?: boolean;
  creditScene?: string;
  legacySource?: string;
  description?: string;
}

export interface Health {
  mode: "local" | "server";
  version: string;
  dataDir?: string;
  machineId?: string;
  authRequired?: boolean;
  hasPasswordAdmin?: boolean;
  [k: string]: any;
}

interface SessionStore {
  phase: "booting" | "needs-login" | "ready" | "error";
  bootError: string;
  health: Health | null;
  membership: any | null;
  license: any | null;
  tools: CatalogTool[];
  publishedEntries: Set<string> | null;

  bootstrap: () => Promise<void>;
  refreshMe: () => Promise<any>;
  refreshMembership: (history?: boolean) => Promise<any>;
  refreshLicense: (opts?: { silent?: boolean }) => Promise<any>;
  syncCloudLease: (opts?: { silent?: boolean }) => Promise<any>;
}

type BootHook = () => Promise<void> | void;
function getBootHooks(): BootHook[] {
  const g = globalThis as any;
  if (!Array.isArray(g.__hh_bootHooks)) g.__hh_bootHooks = [];
  return g.__hh_bootHooks;
}
/** 业务模块（如聊天）在工作区就绪后需要启动的后台任务 */
export function onWorkspaceReady(fn: BootHook) {
  const hooks = getBootHooks();
  if (!hooks.includes(fn)) hooks.push(fn);
}

let licenseRefreshTimer: number | null = null;

export const useSession = create<SessionStore>((set, get) => ({
  phase: "booting",
  bootError: "",
  health: null,
  membership: null,
  license: null,
  tools: [],
  publishedEntries: null,

  bootstrap: async () => {
    try {
      const health = await api<Health>("/api/v1/health", { skipAuthPrompt: true });
      setKnownMachineIds({ health: health.machineId });
      setServerModeKnown(health.mode === "server");
      set({ health });

      const conn = useConn.getState();
      if (health.mode === "server" && conn.mode === "local" && !conn.remoteUrl) {
        conn.setConn({ mode: "remote", remoteUrl: location.origin });
      }

      // 强制先登录：无论本机还是云端模式，均必须持有有效登录令牌后方可进入工作台
      if (!useConn.getState().token) {
        useUi.getState().closeLogin();
        set({ phase: "needs-login", bootError: "" });
        return;
      }

      try {
        const me = await api<{ user?: any }>("/api/v1/auth/me", { skipAuthPrompt: true });
        if (!me || !me.user) {
          useConn.getState().clearAuth();
          useUi.getState().closeLogin();
          set({ phase: "needs-login", bootError: "" });
          return;
        }
        useConn.getState().setConn({ user: me.user });
      } catch {
        useConn.getState().clearAuth();
        useUi.getState().closeLogin();
        set({ phase: "needs-login", bootError: "" });
        return;
      }

      const [cat, registry] = await Promise.all([
        api<{ tools: CatalogTool[] }>("/api/v1/catalog"),
        // Older local engines have no registry. Canvas is excluded independently in resolveTools.
        api<{ items: { entry: string }[] }>("/api/v1/catalog/applications").catch(() => null),
        get().refreshMembership().catch(() => null),
        get().refreshLicense({ silent: true }),
      ]);
      const publishedEntries = Array.isArray(registry?.items) ? new Set(registry.items.map(a => a.entry)) : null;
      set({ tools: (cat && cat.tools) || [], publishedEntries, phase: "ready", bootError: "" });

      if (health.mode === "server" && useConn.getState().token) {
        get().syncCloudLease({ silent: true });
      }
      for (const fn of getBootHooks()) {
        try {
          await fn();
        } catch (e) {
          console.warn("[huahua] workspace-ready hook failed", e);
        }
      }
    } catch (e: any) {
      set({ phase: "error", bootError: e?.message || String(e) });
    }
  },

  refreshMe: async () => {
    const me = await api<{ user?: any }>("/api/v1/auth/me", { skipAuthPrompt: true });
    if (me && me.user) {
      useConn.getState().setConn({ user: me.user });
      return me.user;
    }
    return null;
  },

  refreshMembership: async (history = false) => {
    const cloud = cloudChatRoute();
    const token = useConn.getState().token;
    let data;
    if (cloud) {
      // 云端按登录凭证识别本人，不能把本机管理员 ID 带到会员接口。
      const response = await fetch(cloud.base + "/api/v1/membership/state" + (history ? "?history=1" : ""), {
        headers: { Authorization: "Bearer " + cloud.token }, cache: "no-store",
        signal: AbortSignal.timeout(15000),
      });
      if (!response.ok) throw new Error("云端会员同步失败 " + response.status);
      data = await response.json();
    } else {
      data = await api("/api/v1/membership/state?userId=" + encodeURIComponent(effectiveUserId()) + (history ? "&history=1" : ""));
    }
    if (token !== useConn.getState().token || cloud?.token !== cloudChatRoute()?.token) return null;
    set({ membership: data });
    const isPersonalPref = data?.user?.billingPreference === "personal_only";
    syncYingceSession({
      token: useConn.getState().token || "",
      userId: effectiveUserId(),
      teamId: isPersonalPref ? "" : data?.activeTeam?.id || data?.user?.activeTeamId || "",
      apiBase: apiBase() || location.origin,
    });
    return data;
  },

  refreshLicense: async (opts = {}) => {
    try {
      const uid = encodeURIComponent(effectiveUserId());
      const st = await api(`/api/v1/license/status?userId=${uid}`, {
        skipAuthPrompt: Boolean(opts.silent),
        skipLicensePrompt: true,
      });
      setKnownMachineIds({ license: st && st.machineId });
      set({ license: st });
      return st;
    } catch {
      return get().license;
    }
  },

  syncCloudLease: async (opts = {}) => {
    try {
      const leaseData = await api("/api/v1/membership/lease", { skipAuthPrompt: true });
      if (!leaseData || !leaseData.lease) return null;
      try {
        localStorage.setItem(STORAGE_CLOUD_LEASE_KEY, JSON.stringify(leaseData));
      } catch {
        /* ignore */
      }
      const remoteBase = apiBase();
      if (remoteBase && !remoteBase.startsWith(location.origin)) {
        await fetch(location.origin + "/api/v1/membership/lease/import", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            lease: leaseData.lease,
            publicKey: leaseData.publicKey || leaseData.lease.publicKey || "",
          }),
        });
      }
      return leaseData;
    } catch (e) {
      if (!opts.silent) throw e;
      return null;
    }
  },
}));

setHuahuaCutSessionProvider(() => {
  const c = useConn.getState();
  // Local workspace sessions and the linked website session are distinct.
  const linked = cloudChatRoute();
  if (linked && linked.user?.username && c.user?.username &&
      linked.user.username.trim().toLowerCase() === c.user.username.trim().toLowerCase()) {
    return {mode:"remote",apiBase:linked.base,token:linked.token,
      username:linked.user.username,displayName:linked.user.displayName || ""};
  }
  return {
    mode: c.mode,
    apiBase: c.mode === "remote" ? c.remoteUrl || apiBase() : "",
    token: c.token || "",
    username: c.user?.username || "",
    displayName: c.user?.displayName || "",
  };
});

setYingceSessionContextProvider(() => {
  const m = useSession.getState().membership;
  const isPersonalPref = m?.user?.billingPreference === "personal_only";
  return {
    token: useConn.getState().token || "",
    userId: effectiveUserId(),
    teamId: isPersonalPref ? "" : m?.activeTeam?.id || m?.user?.activeTeamId || "",
    apiBase: apiBase() || (typeof location !== "undefined" ? location.origin : ""),
  };
});

// 任意业务 POST 成功后，节流刷新一次授权额度与会员/小组余额（与影策画布实时金额联动）
setAfterMutationHook(() => {
  if (licenseRefreshTimer) window.clearTimeout(licenseRefreshTimer);
  licenseRefreshTimer = window.setTimeout(() => {
    useSession.getState().refreshLicense({ silent: true });
    useSession.getState().refreshMembership().catch(() => null);
  }, 300);
});

/** 会员总积分（订阅 + 充值），单位为点数 */
export function totalPoints(membership: any): number {
  if (!membership || !membership.user) return 0;
  const micros = (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0);
  return micros / (membership.scale || 1000000);
}

/** 当前有效可用算力积分（含活跃小组共享算力池联动展示） */
export function effectiveAvailablePoints(membership: any): number {
  if (!membership || !membership.user) return 0;
  const scale = membership.scale || 1000000;
  const personal = ((membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0)) / scale;
  const pref = membership.user.billingPreference || "team_first";
  const teamPool = membership.activeTeam ? (membership.activeTeam.poolAvailableMicros || 0) / scale : 0;
  if (pref === "personal_only") return personal;
  if (pref === "team_only") return teamPool;
  return personal + teamPool;
}

export function isServerMode(): boolean {
  const h = useSession.getState().health;
  return Boolean(h && h.mode === "server");
}

// 登录 / 启动进入工作台后，在本机模式下自动后台预热启动双配音模型（Index-TTS2 + VoxCPM2）
let ttsAutoWarmStarted = false;
onWorkspaceReady(async () => {
  if (ttsAutoWarmStarted || isServerMode()) return;
  ttsAutoWarmStarted = true;
  const localOrigin = typeof location !== "undefined" ? location.origin : "";
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  const tok = useConn.getState().token;
  if (tok) headers["Authorization"] = "Bearer " + tok;
  try {
    const r = await fetch(`${localOrigin}/api/v1/tts/autostart-all`, {
      method: "POST",
      headers,
      body: JSON.stringify({ devicePolicy: "auto" }),
    });
    if (r.ok) return;
  } catch {
    /* fallback to sequential start */
  }
  try {
    const stRes = await fetch(`${localOrigin}/api/v1/tts/status`, { headers });
    if (!stRes.ok) return;
    const st = await stRes.json();
    const tts1 = st?.tts1;
    const tts2 = st?.tts2;
    if (tts1?.preflight?.complete && !tts1?.portAlive && tts1?.state !== "starting") {
      await fetch(`${localOrigin}/api/v1/tts/tts1/start`, {
        method: "POST",
        headers,
        body: JSON.stringify({ devicePolicy: "auto" }),
      }).catch(() => null);
    }
    if (tts2?.preflight?.complete && !tts2?.portAlive && tts2?.state !== "starting") {
      await fetch(`${localOrigin}/api/v1/tts/tts2/start`, {
        method: "POST",
        headers,
        body: JSON.stringify({ devicePolicy: "auto" }),
      }).catch(() => null);
    }
  } catch {
    /* ignore local runtime probe failure */
  }
});
