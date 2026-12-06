import { create } from "zustand";
import { api, setAfterMutationHook } from "./api";
import {
  useConn,
  apiBase,
  effectiveUserId,
  setKnownMachineIds,
  setServerModeKnown,
  STORAGE_CLOUD_LEASE_KEY,
} from "./conn";
import { useUi } from "./ui-store";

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

  bootstrap: () => Promise<void>;
  refreshMe: () => Promise<any>;
  refreshMembership: () => Promise<any>;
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

      const [cat] = await Promise.all([
        api<{ tools: CatalogTool[] }>("/api/v1/catalog"),
        get().refreshMembership().catch(() => null),
        get().refreshLicense({ silent: true }),
      ]);
      set({ tools: (cat && cat.tools) || [], phase: "ready", bootError: "" });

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

  refreshMembership: async () => {
    const uid = encodeURIComponent(effectiveUserId());
    const data = await api(`/api/v1/membership/state?userId=${uid}`);
    set({ membership: data });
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

// 任意业务 POST 成功后，节流刷新一次授权额度（与旧版行为一致）
setAfterMutationHook(() => {
  if (licenseRefreshTimer) window.clearTimeout(licenseRefreshTimer);
  licenseRefreshTimer = window.setTimeout(() => {
    useSession.getState().refreshLicense({ silent: true });
  }, 300);
});

/** 会员总积分（订阅 + 充值），单位为点数 */
export function totalPoints(membership: any): number {
  if (!membership || !membership.user) return 0;
  const micros = (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0);
  return micros / (membership.scale || 1000000);
}

export function isServerMode(): boolean {
  const h = useSession.getState().health;
  return Boolean(h && h.mode === "server");
}
