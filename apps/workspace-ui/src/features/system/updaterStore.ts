import { create } from "zustand";
import { api, ApiError, errMsg } from "@/core/api";
import { DEFAULT_OFFICIAL_CLOUD_URL, resolveClientMachineId, useConn } from "@/core/conn";
import { applySelfUpdate, isInDesktopShell } from "@/core/desktop";
import { useSession } from "@/core/session";
import { toast } from "@/ui";

export type UpdateLifecycleState =
  | "idle"
  | "checking"
  | "unconfigured"
  | "up_to_date"
  | "available"
  | "paused"
  | "downloading"
  | "verifying"
  | "ready_to_install"
  | "installing"
  | "error";

export interface LatestReleaseInfo {
  version: string;
  channel: string;
  releaseNotes: string;
  publishedAt: string;
  fileName: string;
  fileSizeBytes: number;
  sha256: string;
  downloadMode: string;
  downloadUrl: string;
  requireLoginToDownload: boolean;
  mandatory: boolean;
  source?: "remote" | "local_file" | string;
}

export interface UpdaterConfig {
  serverUrl: string;
  channel: "stable" | "beta" | string;
  autoCheckOnStartup: boolean;
  ignoredVersion: string;
}

export interface UpdateStatus {
  currentVersion: string;
  mode: "local" | "server" | string;
  state: UpdateLifecycleState;
  hasUpdate: boolean;
  isIgnored: boolean;
  release?: LatestReleaseInfo | null;
  downloadedBytes: number;
  totalBytes: number;
  percent: number;
  transfer?: {source: string; switches: number; reusedBytes: number; deltaBytes?: number; deltaTotal?: number; failures?: Record<string,number>};
  speedBytesPerSec: number;
  etaSeconds: number;
  localFilePath?: string;
  verifiedSha256?: string;
  lastCheckedAt?: string;
  serverUrl: string;
  effectiveServerUrl: string;
  channel: string;
  autoCheckOnStartup: boolean;
  ignoredVersion: string;
  errorMessage?: string;
}

/**
 * 在桌面壳中即便当前切换到远程云端模式，自更新下载与文件落盘也必须由本机同源微内核执行，
 * 同时透传当前登录会话的 Authorization Bearer Token 供远程发布服鉴权。
 */
async function updaterRequest<T = any>(
  path: string,
  opts: { method?: "GET" | "POST"; body?: any } = {}
): Promise<T> {
  if (!isInDesktopShell()) {
    return api<T>(path, {
      method: opts.method || "GET",
      body: opts.body,
      skipAuthPrompt: true,
      skipLicensePrompt: true,
    });
  }

  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  const tok = useConn.getState().token;
  if (tok) headers["X-Huahua-Remote-Authorization"] = `Bearer ${tok}`;
  const mid = resolveClientMachineId();
  if (mid) headers["X-Huahua-Machine-Id"] = mid;

  const res = await fetch(`${location.origin}${path}`, {
    method: opts.method || "GET",
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  });

  let data: any = {};
  try {
    data = await res.json();
  } catch {
    data = {};
  }

  if (!res.ok) {
    throw new ApiError(data?.error || `请求失败 (${res.status})`, res.status, data?.code || "", data);
  }
  return data as T;
}

export function resolveSuggestedServerUrl(): string {
  const conn = useConn.getState();
  if (conn.mode === "remote" && conn.remoteUrl) {
    return conn.remoteUrl.replace(/\/+$/, "");
  }
  const health = useSession.getState().health;
  if (health?.mode === "server" && typeof location !== "undefined" && /^https?:\/\//i.test(location.origin)) {
    return location.origin.replace(/\/+$/, "");
  }
  return DEFAULT_OFFICIAL_CLOUD_URL;
}

interface UpdaterStore {
  status: UpdateStatus | null;
  config: UpdaterConfig | null;
  hasUpdate: boolean;
  latestVersion: string;
  loadingStatus: boolean;
  checking: boolean;
  savingConfig: boolean;
  selectingLocal: boolean;
  applyingUpdate: boolean;
  autoInstallAfterDownload: boolean;
  lastError: string;

  fetchStatus: () => Promise<UpdateStatus | null>;
  fetchConfig: () => Promise<UpdaterConfig | null>;
  saveConfig: (patch: Partial<UpdaterConfig>) => Promise<UpdaterConfig | null>;
  checkNow: (opts?: { serverUrl?: string; channel?: string; silent?: boolean }) => Promise<UpdateStatus | null>;
  startDownload: (opts?: { downloadUrl?: string; expectedSha256?: string; autoInstall?: boolean }) => Promise<UpdateStatus | null>;
  downloadAndInstallNow: () => Promise<void>;
  pauseDownload: () => Promise<void>;
  cancelDownload: () => Promise<UpdateStatus | null>;
  selectLocalPackage: (filePath: string) => Promise<UpdateStatus | null>;
  ignoreVersion: (version: string) => Promise<void>;
  /** 用户确认「暂不更新」：本次运行不再弹窗，但顶部仍显示“有新版本”提示 */
  snoozedVersion: string;
  snoozeVersion: (version: string) => void;
  applyUpdate: () => Promise<boolean>;
  stopPolling: () => void;
}

let pollTimer: number | null = null;

function isActiveTransferState(state?: string): boolean {
  return state === "downloading" || state === "verifying";
}

function stopPollTimer() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer);
    pollTimer = null;
  }
}

export const useUpdaterStore = create<UpdaterStore>((set, get) => {
  const applyStatusSnapshot = (st: UpdateStatus | null | undefined, clearErr = false) => {
    if (!st) return;
    const prev = get().status;
    const shouldAutoApply = get().autoInstallAfterDownload;
    const hasUpdate = Boolean(st.hasUpdate);
    const latestVersion = st.release?.version || "";
    set({
      status: st,
      hasUpdate,
      latestVersion,
      lastError: clearErr ? "" : st.errorMessage || "",
      config: {
        serverUrl: st.serverUrl || "",
        channel: st.channel || "stable",
        autoCheckOnStartup: st.autoCheckOnStartup !== false,
        ignoredVersion: st.ignoredVersion || "",
      },
    });

    if (isActiveTransferState(st.state)) {
      ensurePolling();
    } else {
      stopPollTimer();
      if (st.state === "ready_to_install" && shouldAutoApply) {
        set({ autoInstallAfterDownload: false });
        if (isInDesktopShell()) {
          toast.success("新版本下载并校验完成，正在关闭当前窗口并自动打开新版本…");
          void get().applyUpdate();
          return;
        }
      }
      if (st.state === "error" && shouldAutoApply) {
        set({ autoInstallAfterDownload: false });
      }
      if (prev && isActiveTransferState(prev.state)) {
        if (st.state === "ready_to_install") {
          toast.success("新版安装包下载完成且 SHA-256 校验通过，可立即一键更新重启");
        } else if (st.state === "error" && st.errorMessage) {
          toast.error(st.errorMessage);
        }
      }
    }
  };

  const ensurePolling = () => {
    if (pollTimer !== null) return;
    pollTimer = window.setInterval(() => {
      void get().fetchStatus();
    }, 300);
  };

  return {
    status: null,
    config: null,
    hasUpdate: false,
    latestVersion: "",
    loadingStatus: false,
    checking: false,
    savingConfig: false,
    selectingLocal: false,
    applyingUpdate: false,
    autoInstallAfterDownload: false,
    lastError: "",

    stopPolling: () => stopPollTimer(),

    fetchStatus: async () => {
      set({ loadingStatus: true });
      try {
        const res = await updaterRequest<{ ok?: boolean; status?: UpdateStatus }>("/api/v1/updater/status");
        if (res?.status) {
          applyStatusSnapshot(res.status);
          return res.status;
        }
        return get().status;
      } catch (e) {
        set({ lastError: errMsg(e) });
        return get().status;
      } finally {
        set({ loadingStatus: false });
      }
    },

    fetchConfig: async () => {
      try {
        const res = await updaterRequest<{ ok?: boolean; config?: UpdaterConfig; status?: UpdateStatus }>(
          "/api/v1/updater/config"
        );
        if (res?.status) {
          applyStatusSnapshot(res.status);
        } else if (res?.config) {
          set({ config: res.config });
        }
        return res?.config || get().config;
      } catch {
        return get().config;
      }
    },

    saveConfig: async (patch) => {
      set({ savingConfig: true, lastError: "" });
      try {
        const res = await updaterRequest<{ ok?: boolean; config?: UpdaterConfig; status?: UpdateStatus }>(
          "/api/v1/updater/config",
          {
            method: "POST",
            body: patch,
          }
        );
        if (res?.status) {
          applyStatusSnapshot(res.status, true);
        } else if (res?.config) {
          set({ config: res.config });
        }
        return res?.config || get().config;
      } catch (e) {
        const msg = errMsg(e);
        set({ lastError: msg });
        toast.error(msg);
        return null;
      } finally {
        set({ savingConfig: false });
      }
    },

    checkNow: async (opts = {}) => {
      set({ checking: true, lastError: "" });
      try {
        const curStatus = get().status;
        const explicitUrl = opts.serverUrl?.trim() || "";
        const savedUrl = curStatus?.effectiveServerUrl || get().config?.serverUrl || "";
        const fallbackUrl = !explicitUrl && !savedUrl ? resolveSuggestedServerUrl() : "";

        const body: Record<string, any> = {};
        if (explicitUrl) body.serverUrl = explicitUrl;
        else if (fallbackUrl) body.serverUrl = fallbackUrl;
        if (opts.channel) body.channel = opts.channel;

        const res = await updaterRequest<{ ok?: boolean; status?: UpdateStatus }>("/api/v1/updater/check", {
          method: "POST",
          body,
        });
        if (res?.status) {
          applyStatusSnapshot(res.status, res.status.state !== "error");
          if (!opts.silent) {
            if (res.status.state === "available") {
              toast.success(`发现新版本 v${res.status.release?.version || ""}，支持软件内一键下载更新`);
            } else if (res.status.state === "up_to_date") {
              toast.success("当前已是最新版本");
            } else if (res.status.state === "unconfigured") {
              toast.info("尚未配置更新服务器，可填写服务器地址或直接选择本地安装包");
            }
          }
          return res.status;
        }
        return get().status;
      } catch (e: any) {
        const payloadStatus = e instanceof ApiError ? (e.payload?.status as UpdateStatus | undefined) : undefined;
        if (payloadStatus) {
          applyStatusSnapshot(payloadStatus);
        }
        const msg = errMsg(e);
        set({ lastError: msg });
        if (!opts.silent) {
          toast.error(`检查更新失败：${msg}`);
        }
        return payloadStatus || get().status;
      } finally {
        set({ checking: false });
      }
    },

    startDownload: async (opts = {}) => {
      set({ lastError: "", autoInstallAfterDownload: Boolean(opts.autoInstall) });
      try {
        const body: Record<string, any> = {};
        if (opts.downloadUrl) body.downloadUrl = opts.downloadUrl;
        if (opts.expectedSha256) body.expectedSha256 = opts.expectedSha256;

        const res = await updaterRequest<{ ok?: boolean; status?: UpdateStatus }>("/api/v1/updater/download", {
          method: "POST",
          body,
        });
        if (res?.status) {
          applyStatusSnapshot(res.status, true);
          if (isActiveTransferState(res.status.state)) {
            ensurePolling();
          }
          return res.status;
        }
        return get().status;
      } catch (e: any) {
        set({ autoInstallAfterDownload: false });
        const payloadStatus = e instanceof ApiError ? (e.payload?.status as UpdateStatus | undefined) : undefined;
        if (payloadStatus) applyStatusSnapshot(payloadStatus);
        const msg = errMsg(e);
        set({ lastError: msg });
        toast.error(msg);
        return payloadStatus || null;
      }
    },

    downloadAndInstallNow: async () => {
      const cur = get().status;
      if (cur && cur.state === "ready_to_install" && cur.localFilePath) {
        await get().applyUpdate();
        return;
      }
      if (cur && isActiveTransferState(cur.state)) {
        set({ autoInstallAfterDownload: true });
        ensurePolling();
        toast.info("正在下载新版本，下载完成后将自动关闭当前窗口并打开新版本…");
        return;
      }
      await get().startDownload({ autoInstall: isInDesktopShell() });
    },

    pauseDownload: async () => {
      try {
        const result = await updaterRequest<{status: UpdateStatus}>("/api/v1/updater/download/pause", {method: "POST"});
        if (result?.status) {
          stopPollTimer();
          set({ autoInstallAfterDownload: false });
          applyStatusSnapshot(result.status, true);
        }
      } catch (e) { toast.error(errMsg(e)); }
    },

    cancelDownload: async () => {
      stopPollTimer();
      set({ autoInstallAfterDownload: false });
      try {
        const res = await updaterRequest<{ ok?: boolean; status?: UpdateStatus }>("/api/v1/updater/download/cancel", {
          method: "POST",
        });
        if (res?.status) {
          applyStatusSnapshot(res.status, true);
          toast.info("已取消本次下载并清理临时文件");
          return res.status;
        }
        return get().status;
      } catch (e) {
        toast.error(errMsg(e));
        return get().status;
      }
    },

    selectLocalPackage: async (filePath) => {
      const clean = filePath.trim();
      if (!clean) {
        toast.warning("请先选择本机或共享盘上的 .exe 安装包文件");
        return null;
      }
      set({ selectingLocal: true, lastError: "" });
      try {
        const res = await updaterRequest<{ ok?: boolean; status?: UpdateStatus }>("/api/v1/updater/select-local", {
          method: "POST",
          body: { path: clean },
        });
        if (res?.status) {
          applyStatusSnapshot(res.status, true);
          toast.success("本地安装包 PE 文件头与 SHA-256 校验通过，可立即更新重启");
          return res.status;
        }
        return get().status;
      } catch (e) {
        const msg = errMsg(e);
        set({ lastError: msg });
        toast.error(msg);
        return null;
      } finally {
        set({ selectingLocal: false });
      }
    },

    snoozedVersion: "",
    snoozeVersion: (version) => set({ snoozedVersion: version.trim() }),

    ignoreVersion: async (version) => {
      const clean = version.trim();
      if (!clean) return;
      const saved = await get().saveConfig({ ignoredVersion: clean });
      if (saved) {
        toast.info(`已暂忽略版本 v${clean} 的启动提醒，您随时可在此手动更新`);
      }
    },

    applyUpdate: async () => {
      const st = get().status;
      if (!st || !st.localFilePath) {
        toast.warning("请先完成安装包下载或选择本地安装包");
        return false;
      }
      const verifiedSha = (st.verifiedSha256 || st.release?.sha256 || "").trim();
      if (!/^[a-fA-F0-9]{64}$/.test(verifiedSha)) {
        const msg = "安全拦截：缺少有效的 64 位 SHA-256 校验指纹，请重新下载或校验本地安装包";
        set({ lastError: msg });
        toast.error(msg);
        return false;
      }
      if (!isInDesktopShell()) {
        toast.info("当前为浏览器模式，请直接在本地文件夹双击已下载的安装包完成升级");
        return false;
      }

      set({ applyingUpdate: true, lastError: "" });
      try {
        await updaterRequest("/api/v1/updater/mark-installing", { method: "POST" }).catch(() => undefined);
        const res = await applySelfUpdate({
          installerPath: st.localFilePath,
          expectedSha256: verifiedSha,
          showMiniUi: true,
        });
        if (!res.ok) {
          const msg = res.error || "启动原地更新失败";
          set({ lastError: msg });
          toast.error(msg);
          void get().fetchStatus();
          return false;
        }
        toast.success(res.message || "已启动更新程序，正在关闭窗口并自动重启…", { duration: 6000 });
        return true;
      } catch (e) {
        const msg = errMsg(e);
        set({ lastError: msg });
        toast.error(msg);
        return false;
      } finally {
        set({ applyingUpdate: false });
      }
    },
  };
});
