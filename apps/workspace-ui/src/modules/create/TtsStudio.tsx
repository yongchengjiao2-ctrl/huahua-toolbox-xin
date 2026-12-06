import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logFilePath, setLogFilePath] = useState("");
  const logPreRef = useRef<HTMLPreElement | null>(null);

  // Embedded native WebView2 / iframe control
  const stageRef = useRef<HTMLDivElement | null>(null);
  const lastRectKeyRef = useRef("");
  const mountedDockRef = useRef(false);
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
      const res = await api.get<{ ok?: boolean; status?: TtsStatusSnapshot }>("/api/v1/tts/status", {
        skipLicensePrompt: true,
        skipAuthPrompt: opts.silent,
      });
      if (res?.status) {
        setSnapshot(res.status);
        if (res.status.tts1?.outputDir) {
          setOutDirDraft((prev) => (prev ? prev : res.status!.tts1.outputDir || ""));
        }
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
      const res = await api.get<{ ok?: boolean; logFile?: string; lines?: string[] }>(
        `/api/v1/tts/${engine}/logs?limit=200`,
        { skipLicensePrompt: true, skipAuthPrompt: true }
      );
      setLogLines(res?.lines || []);
      setLogFilePath(res?.logFile || "");
    } catch {
      /* silent */
    }
  }, []);

  useEffect(() => {
    void fetchStatus();
  }, [fetchStatus]);

  const curStatus: EngineStatus | null = snapshot ? snapshot[activeEngine] : null;
  const isRunning = Boolean(curStatus && (curStatus.state === "running" || curStatus.portAlive));
  const isStarting = Boolean(curStatus && curStatus.state === "starting" && !curStatus.portAlive);
  const isSyncing = Boolean(
    snapshot?.tts1?.sync?.status === "running" || snapshot?.tts2?.sync?.status === "running"
  );

  // Poll status while starting, syncing, or every 6s in background to keep GPU VRAM & port liveness fresh
  useInterval(
    () => {
      void fetchStatus({ silent: true });
      if (logsOpen || isStarting) {
        void fetchLogs(activeEngine);
      }
    },
    isStarting || isSyncing ? 1500 : 6000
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
      const key = `${activeEngine}:${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && key === lastRectKeyRef.current) return;
      lastRectKeyRef.current = key;

      if (forceOpen || !mountedDockRef.current) {
        postDesktopShellMessage({
          type: "open_tts_webview",
          action: "open_tts_webview",
          engine: activeEngine,
          mode: "dock",
          url: curStatus.webUiUrl,
          bounds: b,
        });
        mountedDockRef.current = true;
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

    const initTimer = window.setTimeout(() => syncBounds(true), 40);
    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    const onWinChange = () => scheduleSync();
    window.addEventListener("resize", onWinChange);
    window.addEventListener("scroll", onWinChange, true);

    let lastTick = 0;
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
    curStatus?.webUiUrl,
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
    setBusyAction("start");
    try {
      const payload = activeEngine === "tts2" ? { devicePolicy: tts2Policy } : {};
      const res = await api.post<{ ok?: boolean; reused?: boolean; message?: string }>(
        `/api/v1/tts/${activeEngine}/start`,
        payload,
        { skipLicensePrompt: true }
      );
      toast.success(res?.message || "已触发本机真实模型启动");
      if (!res?.reused) {
        setLogsOpen(true);
        void fetchLogs(activeEngine);
      }
      await fetchStatus({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyAction("");
    }
  };

  const handleStop = async () => {
    setBusyAction("stop");
    try {
      if (mountedDockRef.current) {
        sendTtsHideOverlay();
        mountedDockRef.current = false;
      }
      await api.post(`/api/v1/tts/${activeEngine}/stop`, {}, { skipLicensePrompt: true });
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
    try {
      if (mountedDockRef.current) {
        sendTtsHideOverlay();
        mountedDockRef.current = false;
      }
      const payload = activeEngine === "tts2" ? { devicePolicy: tts2Policy } : {};
      const res = await api.post<{ message?: string }>(
        `/api/v1/tts/${activeEngine}/restart`,
        payload,
        { skipLicensePrompt: true }
      );
      toast.success(res?.message || "正在重启真实模型服务…");
      setLogsOpen(true);
      await fetchStatus({ silent: true });
      void fetchLogs(activeEngine);
    } catch (e) {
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
      const res = await api.post<{ outputDir?: string; message?: string }>(
        "/api/v1/tts/tts1/output-dir",
        { outputDir: dir },
        { skipLicensePrompt: true }
      );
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
      await api.post(`/api/v1/tts/${activeEngine}/open-folder`, { kind }, { skipLicensePrompt: true });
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
      await api.post(`/api/v1/tts/${activeEngine}/link`, { path: target }, { skipLicensePrompt: true });
      toast.success(`已挂载并完成 ${activeEngine.toUpperCase()} 文件级体检`);
      await fetchStatus({ silent: true });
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
      await api.post(
        `/api/v1/tts/${activeEngine}/sync-share`,
        {
          sourcePath: src,
          targetDrive: syncDriveDrafts[activeEngine] || undefined,
        },
        { skipLicensePrompt: true }
      );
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
      postDesktopShellMessage({
        type: "open_tts_webview",
        action: "open_tts_webview",
        engine: activeEngine,
        mode: "window",
        url: curStatus.webUiUrl,
      });
      return;
    }
    window.open(curStatus.webUiUrl, `_blank`, "noopener,noreferrer");
  };

  const handleReDock = () => {
    if (!inShell || !curStatus) return;
    setPoppedOut(false);
    lastRectKeyRef.current = "";
    window.setTimeout(() => {
      if (stageRef.current) {
        postDesktopShellMessage({
          type: "open_tts_webview",
          action: "open_tts_webview",
          engine: activeEngine,
          mode: "dock",
          url: curStatus.webUiUrl,
          bounds: measureElementBounds(stageRef.current),
        });
        mountedDockRef.current = true;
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
  const st1Badge = stateLabel(st1);
  const st2Badge = stateLabel(st2);
  const curBadge = stateLabel(curStatus);
  const preflight = curStatus?.preflight;
  const syncJob = curStatus?.sync;
  const gpu = snapshot?.gpu;
  const drives = snapshot?.dataDrives || [];

  return (
    <div className={s.wrap}>
      {/* Prominent Top Dual Engine Switcher Cards + Live Telemetry Bar */}
      <div className={s.headerCard}>
        <div className={s.engineCardsGrid} role="tablist" aria-label="TTS 配音 1 / 2 引擎切换卡片">
          <button
            type="button"
            role="tab"
            aria-selected={activeEngine === "tts1"}
            className={`${s.engineCard} ${activeEngine === "tts1" ? s.engineCardActive : ""}`}
            onClick={() => setActiveEngine("tts1")}
          >
            <div className={s.engineCardTop}>
              <span className={s.engineCardTitle}>
                <span className={`${s.statusDot} ${st1Badge.dot}`} />
                <Mic size={16} style={{ color: "var(--tts-amber)" }} />
                <span>TTS 配音 1 (Index-TTS2 情感克隆)</span>
              </span>
              <div className="hh-row hh-gap-1">
                <Badge tone={st1Badge.tone} dot>
                  {st1Badge.text}
                </Badge>
                {activeEngine === "tts1" && <Badge tone="accent">当前选中</Badge>}
              </div>
            </div>
            <div className={s.engineCardDesc}>
              <span>情感音色克隆 · 剧情细腻表达 · 改输出目录免重启</span>
              <span className="hh-mono">
                :{st1?.port || 7860}
                {st1?.preflight?.totalSizeGb ? ` · ${st1.preflight.totalSizeGb.toFixed(1)} GB` : ""}
              </span>
            </div>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeEngine === "tts2"}
            className={`${s.engineCard} ${activeEngine === "tts2" ? s.engineCardActive : ""}`}
            onClick={() => setActiveEngine("tts2")}
          >
            <div className={s.engineCardTop}>
              <span className={s.engineCardTitle}>
                <span className={`${s.statusDot} ${st2Badge.dot}`} />
                <Sparkles size={16} style={{ color: "var(--tts-amber)" }} />
                <span>TTS 配音 2 (VoxCPM2 极速合成)</span>
              </span>
              <div className="hh-row hh-gap-1">
                <Badge tone={st2Badge.tone} dot>
                  {st2Badge.text}
                </Badge>
                {activeEngine === "tts2" && <Badge tone="accent">当前选中</Badge>}
              </div>
            </div>
            <div className={s.engineCardDesc}>
              <span>极速配音合成 · 智能显存协同（支持与 TTS 1 共存）</span>
              <span className="hh-mono">
                :{st2?.port || 8808}
                {st2?.preflight?.totalSizeGb ? ` · ${st2.preflight.totalSizeGb.toFixed(1)} GB` : ""}
              </span>
            </div>
          </button>
        </div>

        <div className={s.topRow}>
          <div className={s.telemetryCluster}>
            <Badge tone={curBadge.tone} dot>
              当前引擎：{activeEngine === "tts1" ? "TTS 配音 1 (Index-TTS2)" : "TTS 配音 2 (VoxCPM2)"} · {curBadge.text}
            </Badge>
            {curStatus?.activeDevice && isRunning && (
              <Badge tone={curStatus.activeDevice === "cpu" ? "info" : "accent"}>
                设备: {curStatus.activeDevice.toUpperCase()}
              </Badge>
            )}
            {gpu && (
              <span className={s.vramPill} title={gpu.reason || ""}>
                <Cpu size={13} />
                {gpu.available
                  ? `${gpu.name?.replace(/^NVIDIA GeForce\s+/i, "") || "GPU"} · ${gpu.usedGb}/${gpu.totalGb} GB`
                  : "纯 CPU 环境"}
              </span>
            )}
          </div>

          <div className={s.actionsRow}>
            {!isRunning ? (
              <Button
                size="sm"
                variant="primary"
                icon={<Play size={13} />}
                loading={busyAction === "start" || isStarting}
                disabled={!preflight?.complete}
                onClick={() => void handleStart()}
              >
                {isStarting ? "模型加载中…" : "一键启动"}
              </Button>
            ) : (
              <>
                <Button
                  size="sm"
                  variant="danger-ghost"
                  icon={<Square size={12} />}
                  loading={busyAction === "stop"}
                  onClick={() => void handleStop()}
                >
                  停止
                </Button>
                <Button
                  size="sm"
                  icon={<RotateCcw size={13} />}
                  loading={busyAction === "restart"}
                  onClick={() => void handleRestart()}
                >
                  重启
                </Button>
              </>
            )}

            {isRunning && (
              <>
                <Button size="sm" icon={<RefreshCw size={13} />} onClick={handleReloadView}>
                  刷新界面
                </Button>
                {inShell && poppedOut ? (
                  <Button size="sm" variant="soft" icon={<Layers size={13} />} onClick={handleReDock}>
                    停靠回工作台
                  </Button>
                ) : (
                  <Button size="sm" variant="soft" icon={<Maximize2 size={13} />} onClick={handlePopoutWindow}>
                    独立大窗
                  </Button>
                )}
              </>
            )}

            <Button
              size="sm"
              variant={logsOpen ? "soft" : "ghost"}
              icon={<Terminal size={13} />}
              onClick={() => setLogsOpen((v) => !v)}
            >
              {logsOpen ? "收起日志" : "启动日志"}
            </Button>

            <Button
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={13} />}
              onClick={() => void fetchStatus({ silent: true })}
              title="刷新体检与运行状态"
            >
              刷新
            </Button>
          </div>
        </div>

        {/* Engine-specific control strip */}
        {activeEngine === "tts1" ? (
          <div className={s.subRow}>
            <div className={s.subLeft}>
              <span className={s.pathLabel}>配音输出目录（改目录免重启）：</span>
              {editingOutDir ? (
                <div className={s.inlineEditRow}>
                  <Input
                    size="sm"
                    mono
                    value={outDirDraft}
                    onChange={(e) => setOutDirDraft(e.target.value)}
                    placeholder="例如：D:\花花TTS配音\我的配音"
                  />
                  <Button size="sm" variant="primary" loading={savingOutDir} onClick={() => void handleSaveOutputDir()}>
                    热切换应用
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setEditingOutDir(false)}>
                    取消
                  </Button>
                </div>
              ) : (
                <>
                  <span className={s.pathCode} title={curStatus?.outputDir || ""}>
                    {curStatus?.outputDir || "待设置输出目录"}
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setOutDirDraft(curStatus?.outputDir || "");
                      setEditingOutDir(true);
                    }}
                  >
                    切换目录
                  </Button>
                </>
              )}
              {curStatus?.patchAvailable && (
                <Badge tone="success" title={curStatus.patchPath}>
                  官方热切补丁就绪
                </Badge>
              )}
            </div>
            <div className={s.subRight}>
              <Button size="sm" variant="ghost" icon={<FolderOpen size={13} />} onClick={() => void handleOpenFolder("output")}>
                打开输出目录
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<FolderOpen size={13} />}
                disabled={!curStatus?.activePath}
                onClick={() => void handleOpenFolder("model")}
              >
                打开模型目录
              </Button>
            </div>
          </div>
        ) : (
          <div className={s.subRow}>
            <div className={s.subLeft}>
              <span className={s.pathLabel}>显存协同策略：</span>
              <div className={s.policySelect}>
                <Select
                  size="sm"
                  value={tts2Policy}
                  onChange={(e) => setTts2Policy(e.target.value as DevicePolicy)}
                  options={TTS2_POLICY_OPTIONS}
                />
              </div>
              {preflight?.integrityVerified ? (
                <Badge tone="success">
                  <ShieldCheck size={12} /> distlib SHA-256 校验通过
                </Badge>
              ) : preflight?.integrityError ? (
                <Badge tone="danger">安全校验异常</Badge>
              ) : null}
            </div>
            <div className={s.subRight}>
              <Button
                size="sm"
                variant="ghost"
                icon={<FolderOpen size={13} />}
                disabled={!curStatus?.activePath}
                onClick={() => void handleOpenFolder("model")}
              >
                打开 VoxCPM 目录
              </Button>
            </div>
          </div>
        )}
      </div>

      {/* Collapsible live stdout/stderr log drawer */}
      {logsOpen && (
        <div className={s.logDrawer}>
          <div className={s.logHead}>
            <div className="hh-row hh-gap-2">
              <Terminal size={13} />
              <strong>{activeEngine === "tts1" ? "Index-TTS2 (7860)" : "VoxCPM2 (8808)"} 实时运行日志</strong>
              {logFilePath && <code style={{ opacity: 0.72, fontSize: 11 }}>{logFilePath}</code>}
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
              : "暂无本窗口捕获日志（若为复用的外部已启动模型服务，可直接正常使用原生界面）。"}
          </pre>
        </div>
      )}

      {/* Main Stage: Running WebUI | Ready-to-Start | 4-Item Preflight Onboarding */}
      <div ref={stageRef} className={s.stage}>
        {isRunning && curStatus ? (
          inShell && nativeConfirmed ? (
            poppedOut ? (
              <div className={s.nativeHintStage}>
                <ExternalLink size={28} style={{ color: "var(--tts-amber)" }} />
                <strong>{curStatus.displayName} 已在原生独立大窗中运行</strong>
                <span className="hh-xs hh-muted">
                  原生双 WebView2 保活容器已挂载 FFmpeg 24kHz 单声道参考音自动转码桥，切窗不丢台词与参考音。
                </span>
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
                <Layers size={26} style={{ color: "var(--tts-amber)" }} />
                <strong>原生配音视口已暂时让位给前景弹层 / 日志抽屉</strong>
                <span className="hh-xs hh-muted">收起弹层或日志后将瞬间恢复，页面内已填台词与上传参考音频全程保活。</span>
              </div>
            ) : (
              <div className={s.nativeHintStage}>
                <CheckCircle2 size={22} style={{ color: "#16a34a" }} />
                <span>原生 WebView2 配音引擎（{curStatus.webUiUrl}）已无缝停靠，支持原生参考音频自动转码上传…</span>
              </div>
            )
          ) : (
            <div className={s.iframeWrap}>
              <Button
                size="sm"
                variant="soft"
                icon={<ExternalLink size={13} />}
                className={s.floatingOpenBtn}
                onClick={() => window.open(curStatus.webUiUrl, "_blank", "noopener,noreferrer")}
              >
                新标签打开原生界面
              </Button>
              <iframe
                key={`${activeEngine}-${curStatus.webUiUrl}-${frameNonce}`}
                src={curStatus.webUiUrl}
                title={curStatus.displayName}
                className={s.gradioFrame}
                allow="microphone; autoplay; clipboard-read; clipboard-write"
              />
            </div>
          )
        ) : preflight?.complete ? (
          /* State 2: Complete real local environment detected, waiting to start */
          <div className={s.centerScroll}>
            <div className={s.launchHero}>
              <div className={s.heroTop}>
                <div>
                  <h2 className={s.heroTitle}>
                    {activeEngine === "tts1" ? <Mic size={20} style={{ color: "var(--tts-amber)" }} /> : <Sparkles size={20} style={{ color: "var(--tts-amber)" }} />}
                    {activeEngine === "tts1" ? "Index-TTS2 本地真模型已就绪" : "VoxCPM2 情感克隆真模型已就绪"}
                  </h2>
                  <p className={s.heroDesc}>
                    已通过全部文件级完整性体检（本地纯离线推理，<strong>无云端扣费、无正弦波假配音</strong>）。点击下方按钮即可一键拉起原生 Gradio 配音界面。
                  </p>
                </div>
                <Button
                  className={s.bigLaunchBtn}
                  icon={<Play size={16} />}
                  loading={busyAction === "start" || isStarting}
                  onClick={() => void handleStart()}
                >
                  {isStarting ? "大模型加载中，请稍候…" : "一键启动真模型服务"}
                </Button>
              </div>

              {curStatus?.lastError && (
                <Alert tone="danger" title="上次启动遇到异常">
                  {curStatus.lastError}
                </Alert>
              )}

              {isStarting && (
                <div className="hh-col hh-gap-2">
                  <div className="hh-between hh-xs">
                    <span className="hh-strong">正在后台加载 PyTorch 权重并拉起 http://127.0.0.1:{curStatus?.port} …</span>
                    <span className="hh-subtle">首次冷启动通常需要 20~90 秒，就绪后自动切入原生界面</span>
                  </div>
                  <Progress indeterminate />
                </div>
              )}

              <div className={s.metaGrid}>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>已命中本机模型环境目录</span>
                  <span className={s.metaVal}>{preflight.rootDir}</span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>模型环境实测占用</span>
                  <span className={s.metaVal}>{preflight.totalSizeGb.toFixed(2)} GB · 校验全部通过</span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>Python 虚拟环境</span>
                  <span className={s.metaVal}>{preflight.pythonPath || "已就绪"}</span>
                </div>
                <div className={s.metaBox}>
                  <span className={s.metaKey}>本地服务端口 / 显存策略</span>
                  <span className={s.metaVal}>
                    127.0.0.1:{curStatus?.port} ·{" "}
                    {activeEngine === "tts2"
                      ? TTS2_POLICY_OPTIONS.find((o) => o.value === tts2Policy)?.label || tts2Policy
                      : gpu?.available
                      ? `GPU FP16 (${gpu.name})`
                      : "CPU 推理"}
                  </span>
                </div>
              </div>
            </div>
          </div>
        ) : (
          /* State 3: New workstation / incomplete environment -> 4-item visual preflight wizard */
          <div className={s.centerScroll}>
            <Alert
              tone="warning"
              icon={<AlertTriangle size={16} />}
              title={`${activeEngine === "tts1" ? "Index-TTS2 (7860)" : "VoxCPM2 (8808)"} 尚未就绪 — 请完成以下 4 项本机环境体检`}
            >
              {preflight?.summary || "本机未检测到完整模型包。支持免重装挂载已有模型目录，或一键从局域网共享/离线包同步到非系统数据盘。"}
            </Alert>

            <div className={s.wizardGrid}>
              {/* Check 1: Non-system disk space */}
              <div className={`${s.checkCard} ${curStatus?.diskSpaceOk ? s.checkCardOk : s.checkCardWarn}`}>
                <div className={s.checkHead}>
                  <span className={s.checkTitle}>
                    <HardDrive size={15} /> 1. 非系统盘空间体检
                  </span>
                  <Badge tone={curStatus?.diskSpaceOk ? "success" : "warning"}>
                    {curStatus?.diskSpaceOk ? "空间充足" : `需 >= ${curStatus?.requiredDiskGb || 25} GB`}
                  </Badge>
                </div>
                <div className={s.checkList}>
                  {drives.length === 0 ? (
                    <div className={s.checkRow}>
                      <XCircle size={14} style={{ color: "#ef4444", flexShrink: 0 }} />
                      <span>未检测到除系统盘外的 D/E/F 固定数据盘（严禁将 15GB+ 大模型塞进 C 盘）</span>
                    </div>
                  ) : (
                    drives.map((d) => (
                      <div key={d.drive} className={s.checkRow}>
                        <CheckCircle2
                          size={14}
                          style={{ color: d.freeGb >= (curStatus?.requiredDiskGb || 20) ? "#16a34a" : "#d97706", flexShrink: 0 }}
                        />
                        <span>
                          <strong>{d.drive}</strong> 可用 <strong>{d.freeGb} GB</strong> / 共 {d.totalGb} GB
                        </span>
                      </div>
                    ))
                  )}
                </div>
              </div>

              {/* Check 2: GPU VRAM */}
              <div className={`${s.checkCard} ${gpu?.available ? s.checkCardOk : s.checkCardWarn}`}>
                <div className={s.checkHead}>
                  <span className={s.checkTitle}>
                    <Cpu size={15} /> 2. GPU 显卡与显存体检
                  </span>
                  <Badge tone={gpu?.available ? "success" : "info"}>
                    {gpu?.available ? `${gpu.totalGb} GB VRAM` : "CPU 兼容"}
                  </Badge>
                </div>
                <div className={s.checkList}>
                  <div className={s.checkRow}>
                    <CheckCircle2 size={14} style={{ color: gpu?.available ? "#16a34a" : "#2563eb", flexShrink: 0 }} />
                    <span>{gpu?.available ? `${gpu.name}（空闲 ${gpu.freeGb} GB / 总 ${gpu.totalGb} GB）` : "未检测到 NVIDIA 显卡，将自动回退 CPU 模式"}</span>
                  </div>
                  {gpu?.reason && <div className="hh-xs hh-subtle">{gpu.reason}</div>}
                </div>
              </div>

              {/* Check 3: Python Runtime & Integrity */}
              <div
                className={`${s.checkCard} ${
                  preflight?.pythonPath && preflight?.integrityVerified ? s.checkCardOk : s.checkCardWarn
                }`}
              >
                <div className={s.checkHead}>
                  <span className={s.checkTitle}>
                    <ShieldCheck size={15} /> 3. Python 运行时与安全校验
                  </span>
                  <Badge tone={preflight?.pythonPath && preflight?.integrityVerified ? "success" : "warning"}>
                    {preflight?.pythonPath && preflight?.integrityVerified ? "已通过" : "待补齐"}
                  </Badge>
                </div>
                <div className={s.checkList}>
                  <div className={s.checkRow}>
                    {preflight?.pythonPath ? (
                      <CheckCircle2 size={14} style={{ color: "#16a34a", flexShrink: 0 }} />
                    ) : (
                      <XCircle size={14} style={{ color: "#ef4444", flexShrink: 0 }} />
                    )}
                    <span>{preflight?.pythonPath || "未检测到独立便携 Python / venv 虚拟环境"}</span>
                  </div>
                  {activeEngine === "tts2" && (
                    <div className={s.checkRow}>
                      {preflight?.integrityVerified ? (
                        <CheckCircle2 size={14} style={{ color: "#16a34a", flexShrink: 0 }} />
                      ) : (
                        <XCircle size={14} style={{ color: "#ef4444", flexShrink: 0 }} />
                      )}
                      <span>
                        {preflight?.integrityError || "按当前目录绑定校验 distlib 0.4.0 官方 SHA-256（绝不被其他盘历史故障锁死）"}
                      </span>
                    </div>
                  )}
                </div>
              </div>

              {/* Check 4: File-level model weights */}
              <div className={`${s.checkCard} ${preflight?.complete ? s.checkCardOk : s.checkCardWarn}`}>
                <div className={s.checkHead}>
                  <span className={s.checkTitle}>
                    <Sparkles size={15} /> 4. 核心模型权重明细
                  </span>
                  <Badge tone={preflight?.missingItems?.length ? "danger" : "success"}>
                    {preflight?.missingItems?.length ? `缺 ${preflight.missingItems.length} 项` : "全部齐全"}
                  </Badge>
                </div>
                <div className={s.checkList}>
                  {(preflight?.items || []).map((item) => (
                    <div key={item.key} className={s.checkRow}>
                      {item.ok ? (
                        <CheckCircle2 size={14} style={{ color: "#16a34a", flexShrink: 0, marginTop: 1 }} />
                      ) : (
                        <XCircle size={14} style={{ color: "#ef4444", flexShrink: 0, marginTop: 1 }} />
                      )}
                      <span>{item.label}</span>
                    </div>
                  ))}
                  {(!preflight?.items || preflight.items.length === 0) && (
                    <div className={s.checkRow}>
                      <XCircle size={14} style={{ color: "#ef4444", flexShrink: 0 }} />
                      <span>尚未发现模型权重目录，请在下方挂载已有目录或一键同步离线包</span>
                    </div>
                  )}
                </div>
              </div>
            </div>

            {/* Action cards: Link existing directory | Sync from LAN share or offline drive */}
            <div className={s.actionPanels}>
              <div className={s.actionBox}>
                <h3 className={s.actionTitle}>
                  <Link2 size={15} /> 方式一：挂载本机已有模型目录（免重复复制）
                </h3>
                <p className="hh-xs hh-muted" style={{ margin: 0 }}>
                  如果电脑数据盘已有 {activeEngine === "tts1" ? "Index-TTS2（如 D:\\HuahuaToolboxCache\\<用户>\\tts）" : "VoxCPM2（如 D:\\HuahuaToolboxCache\\<用户>\\tts2-runtime）"}，直接选择即可秒接入并复核完整性。
                </p>
                <div className="hh-row hh-gap-2">
                  <Input
                    size="sm"
                    mono
                    className="hh-grow"
                    value={linkDrafts[activeEngine]}
                    onChange={(e) => setLinkDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                    placeholder={
                      activeEngine === "tts1"
                        ? "例如：D:\\HuahuaToolboxCache\\你的用户名\\tts"
                        : "例如：D:\\HuahuaToolboxCache\\你的用户名\\tts2-runtime"
                    }
                  />
                  {inShell && (
                    <Button size="sm" icon={<FolderOpen size={13} />} onClick={() => void handlePickNativeLinkDir()}>
                      选目录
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

              <div className={s.actionBox}>
                <h3 className={s.actionTitle}>
                  <FolderSync size={15} /> 方式二：从局域网共享 / 离线硬盘一键同步到数据盘
                </h3>
                <p className="hh-xs hh-muted" style={{ margin: 0 }}>
                  自动增量复制模型与独立 Python 环境到非系统数据盘（绝不写入 C 盘），同步完毕自动校验并挂载。
                </p>
                <Input
                  size="sm"
                  mono
                  value={syncSourceDrafts[activeEngine]}
                  onChange={(e) => setSyncSourceDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                  placeholder="粘贴局域网共享路径（如 \\192.168.x.x\...）或移动硬盘模型目录"
                />
                <div className="hh-row hh-gap-2">
                  <div className="hh-grow">
                    <Select
                      size="sm"
                      value={syncDriveDrafts[activeEngine]}
                      onChange={(e) => setSyncDriveDrafts((prev) => ({ ...prev, [activeEngine]: e.target.value }))}
                      options={driveOptions}
                    />
                  </div>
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
            </div>

            <details className={s.guideDetails}>
              <summary>新电脑 3 分钟零配置安装指引（点击展开）</summary>
              <ol style={{ margin: "8px 0 0", paddingLeft: 20 }}>
                <li>
                  准备至少 25 GB（Index-TTS2）或 20 GB（VoxCPM2）空闲空间的非系统盘（D / E / F 盘），无需自行安装 Python 或 CUDA 工具包。
                </li>
                <li>
                  将团队离线整合包解压到 <code>D:\HuahuaToolboxCache\&lt;你的用户名&gt;\tts</code>（Index-TTS2）或{" "}
                  <code>D:\HuahuaToolboxCache\&lt;你的用户名&gt;\tts2-runtime</code>（VoxCPM2），或直接使用上方「方式二」一键同步。
                </li>
                <li>
                  点击右上角「刷新」，4 项体检全部变绿后即可点击「一键启动真模型服务」，打开原生 Gradio 配音界面（参考音上传自动经 FFmpeg 转为 24kHz 单声道 WAV）。
                </li>
              </ol>
            </details>
          </div>
        )}
      </div>
    </div>
  );
}
