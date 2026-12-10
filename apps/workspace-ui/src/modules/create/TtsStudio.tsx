import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Cpu,
  ExternalLink,
  FolderOpen,
  FolderSync,
  HardDrive,
  Layers,
  Link2,
  Maximize2,
  Mic,
  Play,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Square,
  Terminal,
  XCircle,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import {
  isInDesktopShell,
  measureElementBounds,
  onDesktopMessage,
  postDesktopShellMessage,
} from "@/core/desktop";
import { copyText } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import {
  Alert,
  Badge,
  Button,
  Input,
  LoadingBlock,
  Progress,
  Select,
  hasOpenLayer,
  toast,
} from "@/ui";
import { useSessionState } from "./shared";
import s from "./TtsStudio.module.css";

type EngineKey = "tts1" | "tts2";
type DevicePolicy = "auto" | "force_cpu" | "force_gpu";

interface DriveSpaceInfo {
  root: string;
  drive: string;
  freeBytes: number;
  totalBytes: number;
  freeGb: number;
  totalGb: number;
}

interface GPUInfo {
  available: boolean;
  name?: string;
  totalMib: number;
  usedMib: number;
  freeMib: number;
  totalGb: number;
  usedGb: number;
  freeGb: number;
  lowVram: boolean;
  recommendedTts2: string;
  reason?: string;
  probeError?: string;
}

interface TTSPreflightItem {
  key: string;
  label: string;
  path?: string;
  ok: boolean;
  required: boolean;
  sizeBytes?: number;
  detail?: string;
}

interface TTSPreflightReport {
  component: string;
  rootDir: string;
  layout: string;
  complete: boolean;
  pythonPath?: string;
  entryScript?: string;
  workingDir?: string;
  modelDir?: string;
  packagesDir?: string;
  hfCacheDir?: string;
  wetextFstsDir?: string;
  totalSizeBytes: number;
  totalSizeGb: number;
  integrityVerified: boolean;
  integrityError?: string;
  missingItems: string[];
  items: TTSPreflightItem[];
  summary: string;
}

interface SyncJobState {
  engine: string;
  status: "idle" | "running" | "completed" | "failed" | string;
  sourcePath?: string;
  targetDir?: string;
  stage?: string;
  copiedFiles: number;
  totalFiles: number;
  copiedBytes: number;
  totalBytes: number;
  percent: number;
  message?: string;
  errorMessage?: string;
}

interface EngineStatus {
  engine: EngineKey;
  displayName: string;
  port: number;
  webUiUrl: string;
  state: "stopped" | "starting" | "running" | "error" | string;
  portAlive: boolean;
  reusedExternal: boolean;
  pid?: number;
  activeDevice?: string;
  devicePolicy?: DevicePolicy | string;
  outputDir?: string;
  patchPath?: string;
  patchAvailable?: boolean;
  activePath?: string;
  managedDir?: string;
  logFile?: string;
  lastError?: string;
  preflight?: TTSPreflightReport;
  sync?: SyncJobState;
  requiredDiskGb: number;
  diskSpaceOk: boolean;
  recommendedDrive?: string;
}

interface TtsStatusSnapshot {
  tts1: EngineStatus;
  tts2: EngineStatus;
  gpu: GPUInfo;
  dataDrives: DriveSpaceInfo[];
  ffmpegAvailable: boolean;
  ffmpegPath?: string;
  outputConfigPath: string;
  checkedAt: string;
}

const TTS2_POLICY_OPTIONS = [
  { value: "auto", label: "智能显存协同（12GB 显卡双开自动 CPU）" },
  { value: "force_cpu", label: "仅 CPU 运行（与 Index-TTS2 稳定共存）" },
  { value: "force_gpu", label: "独占 GPU 加速（先优雅停 TTS1 释放显存）" },
];

function stateLabel(st?: EngineStatus | null): { text: string; tone: "success" | "warning" | "danger" | "neutral"; dot: string } {
  if (!st) return { text: "检测中", tone: "neutral", dot: s.dotStopped };
  if (st.state === "running" || st.portAlive) {
    return {
      text: st.reusedExternal ? "运行中 · 已复用本机服务" : "运行中",
      tone: "success",
      dot: s.dotRunning,
    };
  }
  if (st.state === "starting") {
    return { text: "模型加载中…", tone: "warning", dot: s.dotStarting };
  }
  if (st.state === "error") {
    return { text: "启动异常", tone: "danger", dot: s.dotError };
  }
  if (st.preflight?.complete) {
    return { text: "已就绪 · 待启动", tone: "neutral", dot: s.dotStopped };
  }
  return { text: "环境待配置", tone: "warning", dot: s.dotError };
}

/** 请求桌面壳弹出系统文件夹选择器（兼容 tts1 / tts2 / tts，不依赖改 core/desktop.ts） */
function pickNativeFolder(component: string): Promise<{ ok: boolean; cancelled?: boolean; path?: string; error?: string }> {
  if (!isInDesktopShell()) {
    return Promise.resolve({ ok: false, error: "当前为浏览器模式，请直接粘贴本地目录路径。" });
  }
  return new Promise((resolve) => {
    const requestId = `tts_pick_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
    let done = false;
    const finish = (res: { ok: boolean; cancelled?: boolean; path?: string; error?: string }) => {
      if (done) return;
      done = true;
      window.clearTimeout(timer);
      unsub();
      resolve(res);
    };
    const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
      if (msg?.requestId && msg.requestId !== requestId) return;
      finish({
        ok: Boolean(msg?.ok),
        cancelled: Boolean(msg?.cancelled),
        path: String(msg?.path || ""),
        error: String(msg?.error || ""),
      });
    });
    const timer = window.setTimeout(() => finish({ ok: false, cancelled: true, error: "等待目录选择超时" }), 180_000);
    const sent = postDesktopShellMessage({
      type: "pick_runtime_folder",
      action: "pick_runtime_folder",
      component,
      requestId,
    });
    if (!sent) finish({ ok: false, error: "未能连接桌面宿主" });
  });
}

function sendTtsHideOverlay() {
  if (!isInDesktopShell()) return;
  postDesktopShellMessage({
    type: "hide_embedded_overlays",
    action: "hide_embedded_overlays",
    target: "tts",
  });
}

function getLocalCoreOrigin(): string {
  if (typeof window === "undefined") return "";
  const injected = String(
    (window as unknown as { __HUAHUA_LOCAL_CORE_ORIGIN__?: string }).__HUAHUA_LOCAL_CORE_ORIGIN__ || ""
  )
    .trim()
    .replace(/\/+$/, "");
  if (injected) return injected;
  if (isInDesktopShell()) return "http://127.0.0.1:19831";
  return "";
}

async function fetchDirectJson<T>(url: string, method: "GET" | "POST", body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (method === "POST") {
    headers["Content-Type"] = "application/json";
  }
  const resp = await fetch(url, {
    method,
    headers,
    body: method === "POST" ? JSON.stringify(body ?? {}) : undefined,
  });
  const text = await resp.text();
  let parsed: any = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }
  if (!resp.ok) {
    const msg = parsed?.error?.message || parsed?.error || parsed?.message || `HTTP ${resp.status}`;
    const err = new Error(typeof msg === "string" ? msg : JSON.stringify(msg)) as Error & { status?: number };
    err.status = resp.status;
    throw err;
  }
  return (parsed ?? ({} as unknown)) as T;
}

async function ttsGet<T>(path: string, opts: { silent?: boolean } = {}): Promise<T> {
  const localOrigin = getLocalCoreOrigin();
  if (localOrigin) {
    try {
      return await fetchDirectJson<T>(`${localOrigin}${path}`, "GET");
    } catch (err) {
      const status = (err as { status?: number })?.status;
      if (status && status !== 404 && status !== 502 && status !== 503) {
        throw err;
      }
      // Fallback to global api() if local origin port differs
      return await api.get<T>(path, {
        skipLicensePrompt: true,
        skipAuthPrompt: opts.silent,
      });
    }
  }
  try {
    return await api.get<T>(path, {
      skipLicensePrompt: true,
      skipAuthPrompt: opts.silent,
    });
  } catch (primaryErr) {
    try {
      return await fetchDirectJson<T>(`http://127.0.0.1:19831${path}`, "GET");
    } catch {
      throw primaryErr;
    }
  }
}

async function ttsPost<T>(path: string, body: unknown = {}): Promise<T> {
  const localOrigin = getLocalCoreOrigin();
  if (localOrigin) {
    try {
      return await fetchDirectJson<T>(`${localOrigin}${path}`, "POST", body);
    } catch (err) {
      const status = (err as { status?: number })?.status;
      // Only fallback to api.post on connection failure or 502/503; preserve 404 or real engine 4xx/500 errors
      if (status && status !== 502 && status !== 503) {
        throw err;
      }
      return await api.post<T>(path, body, { skipLicensePrompt: true });
    }
  }
  try {
    return await api.post<T>(path, body, { skipLicensePrompt: true });
  } catch (primaryErr) {
    try {
      return await fetchDirectJson<T>(`http://127.0.0.1:19831${path}`, "POST", body);
    } catch {
      throw primaryErr;
    }
  }
}

function isEngineRunning(st?: EngineStatus | null): boolean {
  return Boolean(st && (st.state === "running" || st.portAlive));
}

function canAutoStartEngine(st?: EngineStatus | null): boolean {
  if (!st) return false;
  if (isEngineRunning(st) || st.state === "starting") return false;
  const extra = st as unknown as { ready?: boolean; installed?: boolean };
  return Boolean(st.preflight?.complete || extra.ready || extra.installed);
}

function getEngineWebUrl(engine: EngineKey, st?: EngineStatus | null): string {
  const raw = String(st?.webUiUrl || "").trim();
  if (raw) return raw;
  const port = st?.port || (engine === "tts2" ? 8808 : 7860);
  return `http://127.0.0.1:${port}`;
}

export default function TtsStudio(_props: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const winCtx = useWindowCtx();
  const winState = useWindows((st) => (winCtx ? st.wins.find((w) => w.id === winCtx.id) || null : null));

  const globalOverlayOpen = useUi(
    (st) =>
      st.login.open ||
      st.license.open ||
      Boolean(st.payOrder) ||
      st.paletteOpen ||
      st.chatDrawerOpen ||
      st.notifyOpen ||
      Boolean(st.sheet)
  );

  const [activeEngine, setActiveEngine] = useSessionState<EngineKey>("tts:real:engine", "tts1");
  const [tts2Policy, setTts2Policy] = useSessionState<DevicePolicy>("tts:real:tts2Policy", "auto");

  const [snapshot, setSnapshot] = useState<TtsStatusSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [busyAction, setBusyAction] = useState<string>("");
  const [autoStarting, setAutoStarting] = useState<Record<EngineKey, boolean>>({ tts1: false, tts2: false });

  // TTS1 hot output dir switching
  const [editingOutDir, setEditingOutDir] = useState(false);
  const [outDirDraft, setOutDirDraft] = useState("");
  const [savingOutDir, setSavingOutDir] = useState(false);

  // Onboarding link & LAN/offline sync drafts
  const [linkDrafts, setLinkDrafts] = useState<Record<EngineKey, string>>({ tts1: "", tts2: "" });
  const [syncSourceDrafts, setSyncSourceDrafts] = useState<Record<EngineKey, string>>({ tts1: "", tts2: "" });
  const [syncDriveDrafts, setSyncDriveDrafts] = useState<Record<EngineKey, string>>({ tts1: "", tts2: "" });

  // Live log drawer
  const [logsOpen, setLogsOpen] = useState(false);
  const [fixTab, setFixTab] = useState<"link" | "sync">("link");
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logFilePath, setLogFilePath] = useState("");
  const logPreRef = useRef<HTMLPreElement | null>(null);

  // Embedded native WebView2 / iframe control
  const stageRef = useRef<HTMLDivElement | null>(null);
  const lastRectKeyRef = useRef("");
  const mountedDockRef = useRef(false);
  const dockedEngineRef = useRef<EngineKey | "">("");
  const autoStartAttemptedRef = useRef(false);
  const prevRunningRef = useRef<Record<EngineKey, boolean>>({ tts1: false, tts2: false });

  const [nativeConfirmed, setNativeConfirmed] = useState(false);
  const [poppedOut, setPoppedOut] = useState(false);
  const [layerOpen, setLayerOpen] = useState(false);
  const [frameNonce, setFrameNonce] = useState(0);

  // Monitor UI modal layers (Dialog / Confirm / Popover) so native WebView2 steps aside
  useEffect(() => {
    if (!inShell) return;
    const check = () => {
      const open = hasOpenLayer();
      setLayerOpen((prev) => (prev === open ? prev : open));
    };
    check();
    const t = window.setInterval(check, 200);
    return () => window.clearInterval(t);
  }, [inShell]);

  // Listen to desktop shell native_overlay_state for target="tts"
  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("native_overlay_state", (msg) => {
      if (String(msg?.target || "") !== "tts") return;
      setNativeConfirmed(true);
      if (msg?.mode === "window" && msg?.visible) {
        setPoppedOut(true);
      } else if (msg?.mode === "dock" && msg?.visible) {
        setPoppedOut(false);
      } else if (!msg?.visible && msg?.mode === "window") {
        setPoppedOut(false);
      }
      if (msg?.engine === "tts1" || msg?.engine === "tts2") {
        setActiveEngine(msg.engine);
      }
    });
  }, [inShell, setActiveEngine]);

  const fetchStatus = useCallback(async (opts: { silent?: boolean } = {}) => {
    if (!opts.silent) setLoading(true);
    setLoadError(null);
    try {
      const res = await ttsGet<{ ok?: boolean; status?: TtsStatusSnapshot }>("/api/v1/tts/status", {
        silent: opts.silent,
      });
      if (res?.status) {
        setSnapshot(res.status);
        if (res.status.tts1?.outputDir) {
          setOutDirDraft((prev) => (prev ? prev : res.status!.tts1.outputDir || ""));
        }
        // Clear autoStarting flags once engine reaches running or error
        setAutoStarting((prev) => ({
          tts1:
            prev.tts1 &&
            !isEngineRunning(res.status!.tts1) &&
            res.status!.tts1?.state !== "error",
          tts2:
            prev.tts2 &&
            !isEngineRunning(res.status!.tts2) &&
            res.status!.tts2?.state !== "error",
        }));
      }
      return res?.status || null;
    } catch (e) {
      if (!opts.silent) setLoadError(e);
      return null;
    } finally {
      if (!opts.silent) setLoading(false);
    }
  }, []);

  const fetchLogs = useCallback(async (engine: EngineKey) => {
    try {
      const res = await ttsGet<{ ok?: boolean; logFile?: string; lines?: string[] }>(
        `/api/v1/tts/${engine}/logs?limit=200`,
        { silent: true }
      );
      setLogLines(res?.lines || []);
      setLogFilePath(res?.logFile || "");
    } catch {
      /* silent */
    }
  }, []);

  const startSpecificEngine = useCallback(
    async (engine: EngineKey, opts: { silent?: boolean } = {}) => {
      setAutoStarting((prev) => ({ ...prev, [engine]: true }));
      if (!opts.silent) setBusyAction("start");
      try {
        const payload = engine === "tts2" ? { devicePolicy: tts2Policy } : {};
        const res = await ttsPost<{ ok?: boolean; reused?: boolean; message?: string }>(
          `/api/v1/tts/${engine}/start`,
          payload
        );
        if (!opts.silent) {
          toast.success(
            res?.message ||
              `正在启动 ${engine === "tts1" ? "Index-TTS2 (7860)" : "VoxCPM2 (8808)"} 配音服务…`
          );
        }
        await fetchStatus({ silent: true });
        void fetchLogs(engine);
      } catch (e) {
        setAutoStarting((prev) => ({ ...prev, [engine]: false }));
        if (!opts.silent) {
          toast.error(errMsg(e));
        }
      } finally {
        if (!opts.silent) setBusyAction("");
      }
    },
    [tts2Policy, fetchStatus, fetchLogs]
  );

  // Initial status fetch + background auto-start of BOTH TTS1 (7860) and TTS2 (8808) when detected/ready!
  useEffect(() => {
    let cancelled = false;
    void fetchStatus().then(async (initial) => {
      if (cancelled || !initial || autoStartAttemptedRef.current) return;
      autoStartAttemptedRef.current = true;

      const need1 = canAutoStartEngine(initial.tts1);
      const need2 = canAutoStartEngine(initial.tts2);
      if (!need1 && !need2) return;

      setAutoStarting({ tts1: need1, tts2: need2 });

      // Try batch autostart-all endpoint first, then verify/fallback to individual starts
      let batchHandled = false;
      try {
        const batchRes = await ttsPost<{ ok?: boolean }>("/api/v1/tts/autostart-all", {
          devicePolicy: tts2Policy,
          tts2DevicePolicy: tts2Policy,
        });
        if (batchRes?.ok) {
          batchHandled = true;
        }
      } catch {
        batchHandled = false;
      }

      if (cancelled) return;
      const afterBatch = await fetchStatus({ silent: true });
      if (cancelled) return;

      const stillNeed1 = need1 && (!batchHandled || canAutoStartEngine(afterBatch?.tts1));
      const stillNeed2 = need2 && (!batchHandled || canAutoStartEngine(afterBatch?.tts2));

      const tasks: Promise<unknown>[] = [];
      if (stillNeed1) {
        tasks.push(
          ttsPost("/api/v1/tts/tts1/start", {}).catch(() => {
            setAutoStarting((prev) => ({ ...prev, tts1: false }));
          })
        );
      }
      if (stillNeed2) {
        tasks.push(
          ttsPost("/api/v1/tts/tts2/start", { devicePolicy: tts2Policy }).catch(() => {
            setAutoStarting((prev) => ({ ...prev, tts2: false }));
          })
        );
      }
      if (tasks.length > 0) {
        await Promise.all(tasks);
        if (!cancelled) {
          await fetchStatus({ silent: true });
        }
      }
    });
    return () => {
      cancelled = true;
    };
  }, [fetchStatus, tts2Policy]);

  // Switch engine card handler: when clicking TTS2 (VoxCPM2 · 8808), auto-start if not yet running!
  const handleSelectEngine = useCallback(
    (nextEngine: EngineKey) => {
      setActiveEngine(nextEngine);
      lastRectKeyRef.current = "";
      const targetSt = snapshot?.[nextEngine];
      if (
        targetSt &&
        !isEngineRunning(targetSt) &&
        targetSt.state !== "starting" &&
        !autoStarting[nextEngine] &&
        canAutoStartEngine(targetSt)
      ) {
        void startSpecificEngine(nextEngine, { silent: false });
      }
    },
    [setActiveEngine, snapshot, autoStarting, startSpecificEngine]
  );

  const curStatus: EngineStatus | null = snapshot ? snapshot[activeEngine] : null;
  const resolvedWebUiUrl = getEngineWebUrl(activeEngine, curStatus);
  const isRunning = isEngineRunning(curStatus);
  const isStarting = Boolean(
    !isRunning && (curStatus?.state === "starting" || autoStarting[activeEngine])
  );
  const anyStarting = Boolean(
    snapshot?.tts1?.state === "starting" ||
      snapshot?.tts2?.state === "starting" ||
      autoStarting.tts1 ||
      autoStarting.tts2
  );
  const isSyncing = Boolean(
    snapshot?.tts1?.sync?.status === "running" || snapshot?.tts2?.sync?.status === "running"
  );

  // When an engine transitions from starting/stopped -> running, auto-refresh WebView/iframe so Gradio opens cleanly!
  useEffect(() => {
    const r1 = isEngineRunning(snapshot?.tts1);
    const r2 = isEngineRunning(snapshot?.tts2);
    const newlyStarted1 = r1 && !prevRunningRef.current.tts1;
    const newlyStarted2 = r2 && !prevRunningRef.current.tts2;
    prevRunningRef.current = { tts1: r1, tts2: r2 };

    const activeJustStarted =
      (activeEngine === "tts1" && newlyStarted1) || (activeEngine === "tts2" && newlyStarted2);
    if (!activeJustStarted) return;

    const timer = window.setTimeout(() => {
      setFrameNonce((n) => n + 1);
      lastRectKeyRef.current = "";
      dockedEngineRef.current = "";
      if (inShell && stageRef.current) {
        const b = measureElementBounds(stageRef.current);
        if (b.width >= 40 && b.height >= 40) {
          postDesktopShellMessage({
            type: "open_tts_webview",
            action: "open_tts_webview",
            engine: activeEngine,
            mode: "dock",
            url: getEngineWebUrl(activeEngine, snapshot?.[activeEngine]),
            bounds: b,
          });
          postDesktopShellMessage({
            type: "reload_tts_webview",
            action: "reload_tts_webview",
            engine: activeEngine,
          });
          mountedDockRef.current = true;
          dockedEngineRef.current = activeEngine;
        }
      }
    }, 400);

    return () => window.clearTimeout(timer);
  }, [snapshot?.tts1, snapshot?.tts2, activeEngine, inShell]);

  // Poll status every 1.5s while any model is starting/syncing, or every 6s in background
  useInterval(
    () => {
      void fetchStatus({ silent: true });
      if (logsOpen || isStarting) {
        void fetchLogs(activeEngine);
      }
    },
    anyStarting || isSyncing ? 1500 : 6000
  );

  useEffect(() => {
    if (logsOpen || isStarting) {
      void fetchLogs(activeEngine);
    }
  }, [activeEngine, logsOpen, isStarting, fetchLogs]);

  useEffect(() => {
    if (logPreRef.current) {
      logPreRef.current.scrollTop = logPreRef.current.scrollHeight;
    }
  }, [logLines]);

  const winMinimized = winState?.mode === "min";
  const blocked = globalOverlayOpen || layerOpen || logsOpen || editingOutDir || !isActiveWindow || winMinimized;
  const shouldDockNative = inShell && isRunning && !poppedOut && !blocked;

  // Dock & ResizeObserver synchronization for TtsHost.cs native WebView2
  useEffect(() => {
    if (!inShell) return;
    const el = stageRef.current;

    if (!shouldDockNative || !el || !curStatus) {
      if (mountedDockRef.current) {
        sendTtsHideOverlay();
        mountedDockRef.current = false;
        dockedEngineRef.current = "";
        lastRectKeyRef.current = "";
      }
      return;
    }

    let rafId = 0;
    let debounceTimer: number | null = null;
    let disposed = false;

    const syncBounds = (forceOpen: boolean) => {
      if (disposed || !stageRef.current) return;
      const b = measureElementBounds(stageRef.current);
      if (b.width < 40 || b.height < 40) return;
      const engineSwitched = dockedEngineRef.current !== activeEngine;
      const key = `${activeEngine}:${resolvedWebUiUrl}:${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && !engineSwitched && key === lastRectKeyRef.current) return;
      lastRectKeyRef.current = key;

      if (forceOpen || !mountedDockRef.current || engineSwitched) {
        postDesktopShellMessage({
          type: "open_tts_webview",
          action: "open_tts_webview",
          engine: activeEngine,
          mode: "dock",
          url: resolvedWebUiUrl,
          bounds: b,
        });
        mountedDockRef.current = true;
        dockedEngineRef.current = activeEngine;
      } else {
        postDesktopShellMessage({
          type: "update_overlay_bounds",
          action: "update_overlay_bounds",
          target: "tts",
          engine: activeEngine,
          bounds: b,
        });
      }
    };

    const scheduleSync = () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => {
        debounceTimer = null;
        syncBounds(false);
      }, 32);
    };

    const initTimer = window.setTimeout(() => syncBounds(true), 30);
    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    const onWinChange = () => scheduleSync();
    window.addEventListener("resize", onWinChange);
    window.addEventListener("scroll", onWinChange, true);

    let lastTick = performance.now();
    const trackLoop = (ts: number) => {
      if (disposed) return;
      if (ts - lastTick >= 60) {
        lastTick = ts;
        syncBounds(false);
      }
      rafId = window.requestAnimationFrame(trackLoop);
    };
    rafId = window.requestAnimationFrame(trackLoop);

    return () => {
      disposed = true;
      window.clearTimeout(initTimer);
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      window.cancelAnimationFrame(rafId);
      ro.disconnect();
      window.removeEventListener("resize", onWinChange);
      window.removeEventListener("scroll", onWinChange, true);
    };
  }, [
    inShell,
    shouldDockNative,
    activeEngine,
    resolvedWebUiUrl,
    curStatus,
    winState?.x,
    winState?.y,
    winState?.w,
    winState?.h,
    winState?.mode,
  ]);

  // Always hide native TTS overlay when leaving this page (keep-alive, never destroyed!)
  useEffect(() => {
    return () => {
      sendTtsHideOverlay();
    };
  }, []);

  const handleStart = async () => {
    await startSpecificEngine(activeEngine, { silent: false });
  };

  const handleStop = async () => {
    setBusyAction("stop");
    setAutoStarting((prev) => ({ ...prev, [activeEngine]: false }));
    try {
      if (mountedDockRef.current) {
        sendTtsHideOverlay();
        mountedDockRef.current = false;
        dockedEngineRef.current = "";
      }
      await ttsPost(`/api/v1/tts/${activeEngine}/stop`, {});
      toast.info(`已停止 ${activeEngine === "tts1" ? "Index-TTS2 (7860)" : "VoxCPM2 (8808)"} 服务`);
      await fetchStatus({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyAction("");
    }
  };

  const handleRestart = async () => {
    setBusyAction("restart");
    setAutoStarting((prev) => ({ ...prev, [activeEngine]: true }));
    try {
      if (mountedDockRef.current) {
        sendTtsHideOverlay();
        mountedDockRef.current = false;
        dockedEngineRef.current = "";
      }
      const payload = activeEngine === "tts2" ? { devicePolicy: tts2Policy } : {};
      const res = await ttsPost<{ message?: string }>(`/api/v1/tts/${activeEngine}/restart`, payload);
      toast.success(res?.message || "正在重启真实模型服务…");
      await fetchStatus({ silent: true });
      void fetchLogs(activeEngine);
    } catch (e) {
      setAutoStarting((prev) => ({ ...prev, [activeEngine]: false }));
      toast.error(errMsg(e));
    } finally {
      setBusyAction("");
    }
  };

  const handleSaveOutputDir = async () => {
    const dir = outDirDraft.trim();
    if (!dir) {
      toast.warning("请输入有效的配音输出目录路径");
      return;
    }
    setSavingOutDir(true);
    try {
      const res = await ttsPost<{ outputDir?: string; message?: string }>("/api/v1/tts/tts1/output-dir", {
        outputDir: dir,
      });
      toast.success(res?.message || "输出目录已即时热切换（无需重启模型）");
      setEditingOutDir(false);
      await fetchStatus({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingOutDir(false);
    }
  };

  const handleOpenFolder = async (kind: "model" | "output") => {
    try {
      await ttsPost(`/api/v1/tts/${activeEngine}/open-folder`, { kind });
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleLinkDir = async (explicitPath?: string) => {
    const target = (explicitPath ?? linkDrafts[activeEngine] ?? "").trim();
    if (!target) {
      toast.warning("请先填写已有本机模型目录路径");
      return;
    }
    setBusyAction("link");
    try {
      await ttsPost(`/api/v1/tts/${activeEngine}/link`, { path: target });
      toast.success(`已挂载并完成 ${activeEngine.toUpperCase()} 文件级体检，正在自动启动…`);
      const next = await fetchStatus({ silent: true });
      if (canAutoStartEngine(next?.[activeEngine])) {
        void startSpecificEngine(activeEngine, { silent: false });
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyAction("");
    }
  };

  const handlePickNativeLinkDir = async () => {
    if (mountedDockRef.current) {
      sendTtsHideOverlay();
      mountedDockRef.current = false;
      dockedEngineRef.current = "";
    }
    const picked = await pickNativeFolder(activeEngine);
    if (picked.cancelled) return;
    if (!picked.ok || !picked.path) {
      if (picked.error) toast.error(picked.error);
      return;
    }
    setLinkDrafts((prev) => ({ ...prev, [activeEngine]: picked.path || "" }));
    await handleLinkDir(picked.path);
  };

  const handleStartSync = async () => {
    const src = (syncSourceDrafts[activeEngine] || "").trim();
    if (!src) {
      toast.warning("请填写局域网共享路径（如 \\\\192.168.x.x\\...）或离线硬盘模型包目录");
      return;
    }
    setBusyAction("sync");
    try {
      await ttsPost(`/api/v1/tts/${activeEngine}/sync-share`, {
        sourcePath: src,
        targetDrive: syncDriveDrafts[activeEngine] || undefined,
      });
      toast.success("已启动增量同步任务到非系统数据盘，请等待进度完成");
      await fetchStatus({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyAction("");
    }
  };

  const handlePopoutWindow = () => {
    if (!curStatus) return;
    if (inShell && nativeConfirmed) {
      setPoppedOut(true);
      mountedDockRef.current = false;
      dockedEngineRef.current = "";
      postDesktopShellMessage({
        type: "open_tts_webview",
        action: "open_tts_webview",
        engine: activeEngine,
        mode: "window",
        url: resolvedWebUiUrl,
      });
      return;
    }
    window.open(resolvedWebUiUrl, `_blank`, "noopener,noreferrer");
  };

  const handleReDock = () => {
    if (!inShell || !curStatus) return;
    setPoppedOut(false);
    lastRectKeyRef.current = "";
    dockedEngineRef.current = "";
    window.setTimeout(() => {
      if (stageRef.current) {
        postDesktopShellMessage({
          type: "open_tts_webview",
          action: "open_tts_webview",
          engine: activeEngine,
          mode: "dock",
          url: resolvedWebUiUrl,
          bounds: measureElementBounds(stageRef.current),
        });
        mountedDockRef.current = true;
        dockedEngineRef.current = activeEngine;
      }
    }, 30);
  };

  const handleReloadView = () => {
    if (inShell && nativeConfirmed) {
      postDesktopShellMessage({
        type: "reload_tts_webview",
        action: "reload_tts_webview",
        engine: activeEngine,
      });
    } else {
      setFrameNonce((n) => n + 1);
    }
  };

  const driveOptions = useMemo(() => {
    const list = snapshot?.dataDrives || [];
    return [
      { value: "", label: list[0] ? `自动选择最大数据盘 (${list[0].drive} 剩 ${list[0].freeGb} GB)` : "自动选择非系统数据盘" },
      ...list.map((d) => ({
        value: d.drive,
        label: `${d.drive} 盘 · 可用 ${d.freeGb} GB / 共 ${d.totalGb} GB`,
      })),
    ];
  }, [snapshot?.dataDrives]);

  if (loading && !snapshot) {
    return (
      <div className={s.wrap}>
        <LoadingBlock rows={6} label="正在执行本机 Index-TTS2 (7860) / VoxCPM2 (8808) 环境体检与显卡显存探测…" />
      </div>
    );
  }

  if (loadError && !snapshot) {
    return (
      <div className={s.wrap}>
        <Alert
          tone="danger"
          title="无法连接本地 TTS 运行时管理接口 (/api/v1/tts/status)"
          actions={
            <Button size="sm" variant="primary" icon={<RefreshCw size={13} />} onClick={() => void fetchStatus()}>
              重新探测
            </Button>
          }
        >
          {errMsg(loadError)}
        </Alert>
      </div>
    );
  }

  const st1 = snapshot?.tts1;
  const st2 = snapshot?.tts2;
  const st1Badge =
    autoStarting.tts1 && !isEngineRunning(st1)
      ? { text: "后台自动启动中…", tone: "warning" as const, dot: s.dotStarting }
      : stateLabel(st1);
  const st2Badge =
    autoStarting.tts2 && !isEngineRunning(st2)
      ? { text: "后台自动启动中…", tone: "warning" as const, dot: s.dotStarting }
      : stateLabel(st2);
  const curBadge =
    isStarting && !isRunning
      ? { text: "自动启动加载中…", tone: "warning" as const, dot: s.dotStarting }
      : stateLabel(curStatus);
  const preflight = curStatus?.preflight;
  const syncJob = curStatus?.sync;
  const gpu = snapshot?.gpu;
  const drives = snapshot?.dataDrives || [];

  const engineMeta: Record<EngineKey, { label: string; model: string; port: number; Icon: typeof Mic; badge: typeof st1Badge }> = {
    tts1: { label: "配音 1", model: "Index-TTS2", port: st1?.port || 7860, Icon: Mic, badge: st1Badge },
    tts2: { label: "配音 2", model: "VoxCPM2", port: st2?.port || 8808, Icon: Sparkles, badge: st2Badge },
  };
  const curMeta = engineMeta[activeEngine];
  const pythonOk = Boolean(preflight?.pythonPath && preflight?.integrityVerified);
  const weightsOk = Boolean(preflight?.complete || (preflight?.items?.length && !preflight?.missingItems?.length));
  const checks: Array<{
    key: string;
    Icon: typeof HardDrive;
    title: string;
    state: "ok" | "warn" | "info";
    badge: string;
    lines: Array<{ ok: boolean | "info"; text: ReactNode }>;
  }> = [
    {
      key: "disk",
      Icon: HardDrive,
      title: "非系统盘空间",
      state: curStatus?.diskSpaceOk ? "ok" : "warn",
      badge: curStatus?.diskSpaceOk ? "空间充足" : `需 ≥ ${curStatus?.requiredDiskGb || 25} GB`,
      lines:
        drives.length === 0
          ? [{ ok: false, text: "未检测到 D / E / F 等非系统数据盘（大模型请勿放在 C 盘）" }]
          : drives.map((d) => ({
              ok: d.freeGb >= (curStatus?.requiredDiskGb || 20),
              text: (
                <>
                  <strong>{d.drive}</strong> 可用 {d.freeGb} GB / 共 {d.totalGb} GB
                </>
              ),
            })),
    },
    {
      key: "gpu",
      Icon: Cpu,
      title: "显卡与显存",
      state: gpu?.available ? "ok" : "info",
      badge: gpu?.available ? `${gpu.totalGb} GB 显存` : "CPU 兼容",
      lines: [
        {
          ok: gpu?.available ? true : "info",
          text: gpu?.available
            ? `${gpu.name}（空闲 ${gpu.freeGb} GB / 共 ${gpu.totalGb} GB）`
            : "未检测到 NVIDIA 显卡，将自动使用 CPU 推理",
        },
      ],
    },
    {
      key: "python",
      Icon: ShieldCheck,
      title: "Python 运行时与校验",
      state: pythonOk ? "ok" : "warn",
      badge: pythonOk ? "已通过" : "待补齐",
      lines: [
        { ok: Boolean(preflight?.pythonPath), text: preflight?.pythonPath || "未检测到独立便携 Python / venv 虚拟环境" },
        ...(activeEngine === "tts2"
          ? [
              {
                ok: Boolean(preflight?.integrityVerified),
                text: preflight?.integrityError || "依赖完整性 SHA-256 校验",
              },
            ]
          : []),
      ],
    },
    {
      key: "weights",
      Icon: Layers,
      title: "核心模型权重",
      state: weightsOk ? "ok" : "warn",
      badge: preflight?.missingItems?.length ? `缺 ${preflight.missingItems.length} 项` : weightsOk ? "全部齐全" : "未发现",
      lines:
        preflight?.items && preflight.items.length > 0
          ? preflight.items.map((item) => ({ ok: item.ok, text: item.label }))
          : [{ ok: false, text: "尚未发现模型权重目录，请在右侧挂载已有目录或同步离线包" }],
    },
  ];
  const passedCount = checks.filter((c) => c.state !== "warn").length;

  return (
    <div className={s.wrap}>
      {/* ───────── 顶部工具条：引擎切换 · 运行状态 · 输出目录 · 操作 ───────── */}
      <div className={s.toolbar}>
        <div className={s.engineSeg} role="tablist" aria-label="TTS 配音 1 / 2 引擎切换">
          {(["tts1", "tts2"] as EngineKey[]).map((key) => {
            const meta = engineMeta[key];
            const Icon = meta.Icon;
            const active = activeEngine === key;
            return (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={active}
                className={`${s.engineBtn} ${active ? s.engineBtnActive : ""}`}
                onClick={() => handleSelectEngine(key)}
                title={`TTS ${meta.label}（${meta.model} · :${meta.port}）· ${meta.badge.text}`}
              >
                <span className={s.engineIcon}>
                  <Icon size={14} />
                </span>
                <span className={s.engineText}>
                  <span className={s.engineName}>{meta.label}</span>
                  <span className={s.engineSub}>
                    {meta.model} · :{meta.port}
                  </span>
                </span>
                <span className={`${s.statusDot} ${meta.badge.dot}`} />
              </button>
            );
          })}
        </div>

        <span className={s.toolbarSep} />

        <div className={s.metaCluster}>
          <Badge tone={curBadge.tone} dot>
            {curBadge.text}
          </Badge>
          {gpu && (
            <span className={s.chip} title={gpu.reason || ""}>
              <Cpu size={12} />
              {gpu.available
                ? `${gpu.name?.replace(/^NVIDIA GeForce\s+/i, "") || "GPU"} · ${gpu.usedGb}/${gpu.totalGb} GB`
                : "CPU 推理"}
            </span>
          )}

          {activeEngine === "tts1" ? (
            editingOutDir ? (
              <div className={s.inlineEditRow}>
                <Input
                  size="sm"
                  mono
                  value={outDirDraft}
                  onChange={(e) => setOutDirDraft(e.target.value)}
                  placeholder="D:\花花TTS配音\我的配音"
                />
                <Button size="sm" variant="primary" loading={savingOutDir} onClick={() => void handleSaveOutputDir()}>
                  保存
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setEditingOutDir(false)}>
                  取消
                </Button>
              </div>
            ) : (
              <span className={s.dirChip} title={`配音输出目录：${curStatus?.outputDir || "未设置"}`}>
                <FolderOpen size={12} />
                <span className={s.dirChipLabel}>输出</span>
                <span className={s.dirChipPath}>{curStatus?.outputDir || "默认目录"}</span>
                <button
                  type="button"
                  className={s.dirChipBtn}
                  onClick={() => {
                    setOutDirDraft(curStatus?.outputDir || "");
                    setEditingOutDir(true);
                  }}
                >
                  修改
                </button>
                <button type="button" className={s.dirChipBtn} onClick={() => void handleOpenFolder("output")}>
                  打开
                </button>
              </span>
            )
          ) : (
            <div className={s.policySelect}>
              <Select
                size="sm"
                value={tts2Policy}
                onChange={(e) => setTts2Policy(e.target.value as DevicePolicy)}
                options={TTS2_POLICY_OPTIONS}
              />
              <Button
                size="sm"
                variant="ghost"
                icon={<FolderOpen size={12} />}
                disabled={!curStatus?.activePath}
                onClick={() => void handleOpenFolder("model")}
                title="打开 VoxCPM2 模型目录"
              >
                模型目录
              </Button>
            </div>
          )}
        </div>

        <div className={s.actionsRow}>
          <Button
            size="sm"
            variant={logsOpen ? "soft" : "ghost"}
            icon={<Terminal size={13} />}
            onClick={() => setLogsOpen((v) => !v)}
          >
            {logsOpen ? "收起日志" : "日志"}
          </Button>
          {!isRunning ? (
            <Button
              size="sm"
              variant="primary"
              icon={<Play size={13} />}
              loading={busyAction === "start" || isStarting}
              disabled={!preflight?.complete && !isStarting}
              onClick={() => void handleStart()}
            >
              {isStarting ? "加载中…" : "一键启动"}
            </Button>
          ) : (
            <>
              <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={handleReloadView}>
                刷新
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<RotateCcw size={13} />}
                loading={busyAction === "restart"}
                onClick={() => void handleRestart()}
              >
                重启
              </Button>
              <Button
                size="sm"
                variant="danger-ghost"
                icon={<Square size={12} />}
                loading={busyAction === "stop"}
                onClick={() => void handleStop()}
              >
                停止
              </Button>
              {inShell && poppedOut ? (
                <Button size="sm" variant="soft" icon={<Layers size={13} />} onClick={handleReDock}>
                  停靠回内嵌
                </Button>
              ) : (
                <Button size="sm" variant="soft" icon={<Maximize2 size={13} />} onClick={handlePopoutWindow}>
                  独立大窗
                </Button>
              )}
            </>
          )}
        </div>
      </div>

      {/* ───────── 运行日志抽屉 ───────── */}
      {logsOpen && (
        <div className={s.logDrawer}>
          <div className={s.logHead}>
            <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
              <Terminal size={13} />
              <strong>
                {curMeta.model} (:{curMeta.port}) 实时运行日志
              </strong>
              {logFilePath && <code className={s.logPath}>{logFilePath}</code>}
            </div>
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="ghost"
                icon={<Copy size={12} />}
                onClick={async () => {
                  await copyText(logLines.join("\n"));
                  toast.success("已复制运行日志");
                }}
              >
                复制
              </Button>
              <Button size="sm" variant="ghost" icon={<RefreshCw size={12} />} onClick={() => void fetchLogs(activeEngine)}>
                刷新
              </Button>
            </div>
          </div>
          <pre ref={logPreRef} className={s.logPre}>
            {logLines.length > 0
              ? logLines.join("\n")
              : "暂无本窗口捕获日志（若为复用的外部已启动模型服务，可直接正常使用配音界面）。"}
          </pre>
        </div>
      )}

      {/* ───────── 主舞台：运行中配音界面 | 启动中 / 待启动 | 环境体检 ───────── */}
      <div ref={stageRef} className={s.stage}>
        {isRunning && curStatus ? (
          inShell && nativeConfirmed ? (
            poppedOut ? (
              <div className={s.nativeHintStage}>
                <span className={s.hintIcon}>
                  <ExternalLink size={22} />
                </span>
                <strong>{curStatus.displayName} 已在独立大窗中运行</strong>
                <span className="hh-xs hh-muted">切换窗口不会丢失已填写的台词与参考音频。</span>
                <div className="hh-row hh-gap-2">
                  <Button variant="primary" icon={<Layers size={14} />} onClick={handleReDock}>
                    停靠回当前工作台
                  </Button>
                  <Button icon={<Maximize2 size={14} />} onClick={handlePopoutWindow}>
                    置顶独立大窗
                  </Button>
                </div>
              </div>
            ) : blocked ? (
              <div className={s.nativeHintStage}>
                <span className={s.hintIcon}>
                  <Layers size={22} />
                </span>
                <strong>配音界面已暂时让位给弹层 / 日志</strong>
                <span className="hh-xs hh-muted">收起弹层或日志后立即恢复，已填台词与参考音频全程保留。</span>
              </div>
            ) : (
              <div className={s.nativeHintStage}>
                <CheckCircle2 size={22} style={{ color: "var(--success)" }} />
                <span className="hh-sm hh-muted">配音界面（{resolvedWebUiUrl}）已停靠，参考音频上传会自动转码…</span>
              </div>
            )
          ) : (
            <div className={s.iframeWrap}>
              <Button
                size="sm"
                variant="soft"
                icon={<ExternalLink size={13} />}
                className={s.floatingOpenBtn}
                onClick={() => window.open(resolvedWebUiUrl, "_blank", "noopener,noreferrer")}
              >
                新标签打开
              </Button>
              <iframe
                key={`${activeEngine}-${resolvedWebUiUrl}-${frameNonce}`}
                src={resolvedWebUiUrl}
                title={curStatus.displayName}
                className={s.gradioFrame}
                allow="microphone; autoplay; clipboard-read; clipboard-write"
              />
            </div>
          )
        ) : isStarting || preflight?.complete ? (
          <div className={s.centerScroll}>
            <div className={s.launchCard}>
              <div className={s.launchIcon}>
                <curMeta.Icon size={26} />
              </div>
              <div className={s.launchEyebrow}>
                TTS {curMeta.label} · {curMeta.model} · 127.0.0.1:{curStatus?.port || curMeta.port}
              </div>
              <h2 className={s.launchTitle}>
                {isStarting ? "正在启动配音模型…" : "本机模型已就绪，可以开始配音"}
              </h2>
              <p className={s.launchDesc}>
                {isStarting
                  ? "正在后台加载模型权重并等待服务端口就绪，完成后自动切入配音界面，无需手动操作。"
                  : "已通过全部本机环境体检，纯离线推理、不扣费。点击下方按钮拉起配音界面。"}
              </p>

              {isStarting ? (
                <div className={s.launchProgress}>
                  <Progress indeterminate />
                  <span className="hh-xs hh-subtle">首次冷启动通常需要 15~60 秒</span>
                  {logLines.length > 0 && <pre className={s.logTail}>{logLines.slice(-5).join("\n")}</pre>}
                </div>
              ) : (
                <Button
                  variant="primary"
                  size="lg"
                  className={s.bigLaunchBtn}
                  icon={<Play size={16} />}
                  loading={busyAction === "start"}
                  onClick={() => void handleStart()}
                >
                  一键启动配音
                </Button>
              )}

              {curStatus?.lastError && !isStarting && (
                <Alert tone="danger" title="上次启动遇到异常">
                  {curStatus.lastError}
                </Alert>
              )}

              <div className={s.metaGrid}>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>模型目录</span>
                  <span className={s.metaVal}>{preflight?.rootDir || curStatus?.activePath || "本机内置目录"}</span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>模型占用</span>
                  <span className={s.metaVal}>
                    {preflight?.totalSizeGb ? `${preflight.totalSizeGb.toFixed(2)} GB · 校验通过` : "校验通过"}
                  </span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>Python 环境</span>
                  <span className={s.metaVal}>{preflight?.pythonPath || "已就绪"}</span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>推理设备</span>
                  <span className={s.metaVal}>
                    {activeEngine === "tts2"
                      ? TTS2_POLICY_OPTIONS.find((o) => o.value === tts2Policy)?.label || tts2Policy
                      : gpu?.available
                        ? `GPU FP16 · ${gpu.name}`
                        : "CPU 推理"}
                  </span>
                </div>
              </div>
            </div>
          </div>
        ) : (
          <div className={s.centerScroll}>
            <div className={s.setupHead}>
              <span className={s.setupHeadIcon}>
                <AlertTriangle size={18} />
              </span>
              <div className={s.setupHeadText}>
                <h2>
                  {curMeta.model} 尚未就绪
                  <span className={s.setupScore}>
                    环境体检 {passedCount}/{checks.length}
                  </span>
                </h2>
                <p>
                  {preflight?.summary ||
                    "本机未检测到完整模型包。可直接挂载已有模型目录，或从局域网共享 / 离线硬盘一键同步到非系统数据盘。"}
                </p>
              </div>
              <Button size="sm" variant="soft" icon={<RefreshCw size={13} />} onClick={() => void fetchStatus()}>
                重新体检
              </Button>
            </div>

            <div className={s.setupGrid}>
              <section className={s.checkPanel} aria-label="本机环境体检">
                {checks.map((c, idx) => {
                  const Icon = c.Icon;
                  return (
                    <div
                      key={c.key}
                      className={`${s.checkItem} ${c.state === "ok" ? s.checkItemOk : c.state === "warn" ? s.checkItemWarn : s.checkItemInfo}`}
                    >
                      <span className={s.checkIdx}>
                        {c.state === "ok" ? <CheckCircle2 size={15} /> : c.state === "warn" ? <XCircle size={15} /> : <Icon size={15} />}
                      </span>
                      <div className={s.checkBody}>
                        <div className={s.checkTitleRow}>
                          <span className={s.checkTitle}>
                            {idx + 1}. {c.title}
                          </span>
                          <Badge tone={c.state === "ok" ? "success" : c.state === "warn" ? "warning" : "info"}>{c.badge}</Badge>
                        </div>
                        <ul className={s.checkLines}>
                          {c.lines.map((line, i) => (
                            <li key={i} data-state={line.ok === "info" ? "info" : line.ok ? "ok" : "bad"}>
                              {line.text}
                            </li>
                          ))}
                        </ul>
                      </div>
                    </div>
                  );
                })}
              </section>

              <section className={s.fixPanel} aria-label="补齐模型环境">
                <div className={s.fixTabs} role="tablist">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={fixTab === "link"}
                    className={`${s.fixTab} ${fixTab === "link" ? s.fixTabActive : ""}`}
                    onClick={() => setFixTab("link")}
                  >
                    <Link2 size={14} /> 挂载已有目录
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={fixTab === "sync"}
                    className={`${s.fixTab} ${fixTab === "sync" ? s.fixTabActive : ""}`}
                    onClick={() => setFixTab("sync")}
                  >
                    <FolderSync size={14} /> 局域网 / 硬盘同步
                  </button>
                </div>

                {fixTab === "link" ? (
                  <div className={s.fixBody}>
                    <p className={s.fixDesc}>
                      电脑数据盘上已有 {curMeta.model} 整合包时，直接选择该目录即可秒接入，并自动复核完整性，免重复复制。
                    </p>
                    <Input
                      size="sm"
                      mono
                      value={linkDrafts[activeEngine]}
                      onChange={(e) => setLinkDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                      placeholder={
                        activeEngine === "tts1"
                          ? "例如：D:\\HuahuaToolboxCache\\你的用户名\\tts"
                          : "例如：D:\\HuahuaToolboxCache\\你的用户名\\tts2-runtime"
                      }
                    />
                    <div className={s.fixActions}>
                      {inShell && (
                        <Button size="sm" icon={<FolderOpen size={13} />} onClick={() => void handlePickNativeLinkDir()}>
                          选择目录
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<Link2 size={13} />}
                        loading={busyAction === "link"}
                        onClick={() => void handleLinkDir()}
                      >
                        验证并挂载
                      </Button>
                    </div>
                  </div>
                ) : (
                  <div className={s.fixBody}>
                    <p className={s.fixDesc}>
                      自动增量复制模型与独立 Python 环境到非系统数据盘（不写入 C 盘），同步完成后自动校验并挂载。
                    </p>
                    <Input
                      size="sm"
                      mono
                      value={syncSourceDrafts[activeEngine]}
                      onChange={(e) => setSyncSourceDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                      placeholder="局域网共享路径（如 \\192.168.x.x\...）或移动硬盘模型目录"
                    />
                    <Select
                      size="sm"
                      value={syncDriveDrafts[activeEngine]}
                      onChange={(e) => setSyncDriveDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                      options={driveOptions}
                    />
                    <div className={s.fixActions}>
                      <Button
                        size="sm"
                        variant="primary"
                        icon={<FolderSync size={13} />}
                        loading={busyAction === "sync" || syncJob?.status === "running"}
                        onClick={() => void handleStartSync()}
                      >
                        开始同步
                      </Button>
                    </div>
                    {syncJob && syncJob.status !== "idle" && (
                      <div className="hh-col hh-gap-1">
                        <div className="hh-between hh-xs">
                          <span>{syncJob.message}</span>
                          <span>{Math.round(syncJob.percent || 0)}%</span>
                        </div>
                        <Progress
                          value={syncJob.percent || 0}
                          tone={syncJob.status === "completed" ? "success" : syncJob.status === "failed" ? "danger" : undefined}
                        />
                        {syncJob.errorMessage && <span className="hh-xs hh-danger">{syncJob.errorMessage}</span>}
                      </div>
                    )}
                  </div>
                )}

                <div className={s.guideBox}>
                  <div className={s.guideTitle}>新电脑 3 分钟安装指引</div>
                  <ol className={s.guideList}>
                    <li>准备一块空闲 ≥ {activeEngine === "tts1" ? 25 : 20} GB 的非系统盘（D / E / F），无需自行安装 Python 或 CUDA。</li>
                    <li>
                      将团队离线整合包解压到 <code>D:\HuahuaToolboxCache\&lt;用户名&gt;\{activeEngine === "tts1" ? "tts" : "tts2-runtime"}</code>，或使用上方「局域网 / 硬盘同步」。
                    </li>
                    <li>点击「重新体检」，全部通过后点击「一键启动配音」。</li>
                  </ol>
                </div>
              </section>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
