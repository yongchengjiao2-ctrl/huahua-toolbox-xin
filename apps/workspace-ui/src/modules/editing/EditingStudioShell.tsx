import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  Activity,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  Download,
  ExternalLink,
  Film,
  Flag,
  FolderPlus,
  GitCompareArrows,
  Layers,
  Link2,
  List,
  LogIn,
  Maximize2,
  MessageSquare,
  Mic,
  Music,
  Palette,
  PanelRightClose,
  PanelRightOpen,
  Pause,
  Play,
  Plus,
  Redo2,
  RefreshCw,
  RotateCcw,
  Save,
  Scissors,
  Send,
  Settings2,
  SkipBack,
  SkipForward,
  SlidersHorizontal,
  Sparkles,
  SplitSquareHorizontal,
  Square,
  Subtitles,
  Trash2,
  Undo2,
  Unlink,
  Upload,
  Video,
  Volume2,
  VolumeX,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { apiBase, useConn } from "@/core/conn";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  measureElementBounds,
  onDesktopMessage,
  postDesktopShellMessage,
  type NativeCapabilities,
} from "@/core/desktop";
import { clsx } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import {
  Alert,
  Badge,
  Button,
  Card,
  Checkbox,
  Dialog,
  Divider,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  IconButton,
  Input,
  KeyValue,
  LoadingBlock,
  Page,
  PasswordInput,
  Segmented,
  Select,
  Switch,
  Table,
  Tabs,
  Textarea,
  Tooltip,
  confirm,
  hasOpenLayer,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import {
  ASPECT_RATIO_PRESETS,
  RATIO_OPTIONS,
  fmtRulerLabel,
  fmtTimecode,
  fmtUsToSec,
  fpsLabelOf,
  fpsOf,
  normalizeEvenDimension,
  rationalToFrames,
  rationalToUs,
  resolveCanvasDimensions,
  sandboxSubdirOf,
  type CanonicalTimeline,
  type CodexConnectionStatus,
  type CodexDriverMode,
  type CodexRunRecord,
  type EditProject,
  type ProbedMedia,
  type SubtitleStyleConfig,
  type TimelineClip,
  type TrackKind,
} from "./editTypes";
import { useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { SubtitleStyleStudio, buildSubtitlePreviewCss } from "./SubtitleStyleStudio";
import { useEditTask } from "./useEditTask";
import s from "./HuahuaEdit.module.css";

const LANE_HEAD_W = 140;

interface LaneDef {
  kind: TrackKind;
  match: (t: TrackKind) => boolean;
  label: string;
  colorVar: string;
  Icon: typeof Film;
}

const LANES: LaneDef[] = [
  { kind: "video", match: (t) => t === "video", label: "视频画面轨", colorVar: "var(--chart-1)", Icon: Film },
  { kind: "voice", match: (t) => t === "voice", label: "原声对白轨", colorVar: "var(--chart-2)", Icon: Mic },
  { kind: "caption", match: (t) => t === "caption" || t === "caption_en", label: "双语字幕轨", colorVar: "var(--chart-3)", Icon: Subtitles },
  { kind: "bgm", match: (t) => t === "bgm", label: "背景音乐轨", colorVar: "var(--chart-4)", Icon: Music },
  { kind: "sfx", match: (t) => t === "sfx", label: "动作音效轨", colorVar: "var(--chart-5)", Icon: Volume2 },
];

const FPS_OPTIONS = [
  { value: "30", label: "30 FPS" },
  { value: "23.976", label: "23.976 FPS (24000/1001)" },
  { value: "24", label: "24 FPS" },
  { value: "25", label: "25 FPS" },
  { value: "29.97", label: "29.97 FPS (30000/1001)" },
  { value: "60", label: "60 FPS" },
];

const LANG_OPTIONS = [
  { value: "both", label: "中英双语同屏" },
  { value: "zh", label: "仅中文字幕" },
  { value: "en", label: "仅英文字幕" },
];

const RATIO_DETAIL_OPTIONS = ASPECT_RATIO_PRESETS.map((p) => ({
  value: p.value,
  label: `${p.label} · ${p.desc}`,
}));

const DRIVER_MODE_OPTIONS = [
  { value: "auto", label: "自动优先 (Codex CLI → 云端 API → 内置 NLE)" },
  { value: "cli", label: "强制本机 Codex CLI (MCP 13 工具)" },
  { value: "llm_api", label: "强制自有云端 LLM API" },
  { value: "builtin_nle", label: "内置离线中文 NLE 引擎" },
];

const PROVIDER_OPTIONS = [
  { value: "compatible", label: "OpenAI 兼容接口" },
  { value: "openai", label: "OpenAI" },
  { value: "deepseek", label: "DeepSeek" },
  { value: "claude", label: "Claude (Anthropic)" },
];

const DRIVER_LABEL: Record<string, string> = {
  cli: "本机 Codex CLI",
  llm_api: "云端 LLM API",
  builtin_nle: "内置离线 NLE",
};

const QUICK_CODEX_CHIPS = [
  "裁掉超过0.5秒的静音，保护60ms人声",
  "整体加速1.15倍",
  "切换9:16竖屏并缩放105%",
  "添加0.5秒叠化转场",
  "对齐中英文字幕并清洗标点",
  "按每90秒自由分成多集",
  "导出剪映草稿",
];

interface LiveStreamEvent {
  seq: number;
  kind: string;
  text: string;
  payload?: any;
}

interface RenderMp4Info {
  filename: string;
  outputPath: string;
  displayPath: string;
  downloadUrl: string;
  sizeBytes: number;
  width: number;
  height: number;
  aspectRatio: string;
  durationSec: number;
  captionCount: number;
  assPath?: string;
}

function buildAuthMediaUrl(path: string): string {
  const tok = useConn.getState().token;
  const sep = path.includes("?") ? "&" : "?";
  const authQuery = tok ? `${sep}token=${encodeURIComponent(tok)}` : "";
  return `${apiBase()}${path}${authQuery}`;
}

function ratioToAspect(ratio: string, canvasWidth?: number, canvasHeight?: number): number {
  if (canvasWidth && canvasHeight && canvasWidth > 0 && canvasHeight > 0) {
    return canvasWidth / canvasHeight;
  }
  const parts = String(ratio || "9:16").split(":").map(Number);
  if (parts.length === 2 && parts[0] > 0 && parts[1] > 0) return parts[0] / parts[1];
  return 9 / 16;
}

function trackLabel(track: TrackKind): string {
  const found = LANES.find((l) => l.match(track));
  return found ? found.label : track;
}

function clipDisplayLabel(c: TimelineClip): string {
  if (c.track === "caption" || c.track === "caption_en") {
    const zh = c.text || "";
    const en = c.textEn || "";
    return `${zh}${zh && en ? " / " : ""}${en}` || c.name || "字幕";
  }
  return `${c.shotSize ? `[${c.shotSize}] ` : ""}${c.name}`;
}

function rulerStepForZoom(pxPerSec: number): { major: number; minor: number } {
  if (pxPerSec >= 180) return { major: 1, minor: 0.2 };
  if (pxPerSec >= 90) return { major: 1, minor: 0.5 };
  if (pxPerSec >= 45) return { major: 2, minor: 1 };
  if (pxPerSec >= 20) return { major: 5, minor: 1 };
  return { major: 10, minor: 2 };
}

function snapUsToFrame(us: number, fps: number, maxUs: number): number {
  const clamped = Math.max(0, Math.min(maxUs, us));
  const frameUs = 1000000 / Math.max(1, fps);
  return Math.round(clamped / frameUs) * Math.round(frameUs);
}

function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(2)} MB`;
}

export interface EditingStudioShellProps {
  tool: ToolPageProps["tool"];
  initialMode: "edit" | "codex";
}

export function EditingStudioShell({ tool: _tool, initialMode }: EditingStudioShellProps) {
  useEditingRuntime();

  const inShell = isInDesktopShell();
  const active = useIsActiveWindow();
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

  const projects = useEditStore((st) => st.projects);
  const activeProject = useEditStore((st) => st.activeProject);
  const selectedClipId = useEditStore((st) => st.selectedClipId);
  const lastExportDraft = useEditStore((st) => st.lastExportDraft);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const codexStatus = useEditStore((st) => st.codexStatus);
  const setStyleConfig = useEditStore((st) => st.setSubtitleStyleConfig);
  const loadProjects = useEditStore((st) => st.loadProjects);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const patchStore = useEditStore((st) => st.patch);

  const membership = useSession((st) => st.membership);
  const refreshMembership = useSession((st) => st.refreshMembership);
  const defaultByok = Boolean(membership?.user?.byokModeEnabled);

  const task = useEditTask();

  // Desktop native Python Codex engine state (auto-docked when entering codex-edit on desktop with engine detected)
  const [nativeCaps, setNativeCaps] = useState<(NativeCapabilities & Record<string, any>) | null>(
    () => getCachedNativeCapabilities() as any
  );
  const [nativeEngineAvailable, setNativeEngineAvailable] = useState<boolean>(() =>
    Boolean((getCachedNativeCapabilities() as any)?.codexEditDetected)
  );
  const [engineMode, setEngineMode] = useState<"builtin" | "native">(() =>
    initialMode === "codex" && inShell && Boolean((getCachedNativeCapabilities() as any)?.codexEditDetected)
      ? "native"
      : "builtin"
  );
  const [nativePoppedOut, setNativePoppedOut] = useState(false);
  const [portalLayerOpen, setPortalLayerOpen] = useState(false);
  const nativeStageRef = useRef<HTMLDivElement | null>(null);
  const nativeMountedRef = useRef(false);
  const nativeRectKeyRef = useRef("");
  const userToggledModeRef = useRef(false);

  const [bootLoading, setBootLoading] = useState(!activeProject);
  const [bootError, setBootError] = useState<unknown>(null);

  // NLE layout & inspector state
  const rootRef = useRef<HTMLDivElement>(null);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const [inspectorTab, setInspectorTab] = useState<"codex" | "clip" | "caption" | "project">(
    initialMode === "codex" ? "codex" : "clip"
  );
  useEffect(() => {
    const el = rootRef.current;
    if (initialMode !== "codex" && el && el.clientWidth > 0 && el.clientWidth < 920) {
      setInspectorOpen(false);
    }
  }, [initialMode]);

  const [tlView, setTlView] = useState<"tracks" | "table">("tracks");
  const [pxPerSec, setPxPerSec] = useState(64);
  const [playheadUs, setPlayheadUs] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [muted, setMuted] = useState(false);
  const [volume, setVolume] = useState(0.95);
  const [compatAssetIds, setCompatAssetIds] = useState<Record<string, boolean>>({});
  const [videoLoadingCompat, setVideoLoadingCompat] = useState(false);
  const [waveforms, setWaveforms] = useState<Record<string, number[]>>({});

  // Real HTML5 <video> and companion <audio> refs
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const audioPoolRef = useRef<Map<string, HTMLAudioElement>>(new Map());
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const pendingAudioTrackRef = useRef<"bgm" | "sfx" | null>(null);

  // Inspector form state
  const [trimFrames, setTrimFrames] = useState("30");
  const [splitOffset, setSplitOffset] = useState("15");
  const [capZh, setCapZh] = useState("战力飙升3.14倍！");
  const [capEn, setCapEn] = useState("Power surged 3.14 times, don't blink!");
  const [capStart, setCapStart] = useState("0");
  const [capDur, setCapDur] = useState("60");
  const [importPath, setImportPath] = useState("media/第4章.mp4");

  // New project dialog
  const [newDlgOpen, setNewDlgOpen] = useState(false);
  const [newName, setNewName] = useState("第02集·花花剪辑精剪工程");
  const [newRatio, setNewRatio] = useState("9:16");
  const [newCustomW, setNewCustomW] = useState("1080");
  const [newCustomH, setNewCustomH] = useState("1920");
  const [newFps, setNewFps] = useState("30");
  const [newLang, setNewLang] = useState("both");
  const [new2k, setNew2k] = useState(false);
  const [newSeed, setNewSeed] = useState(false);

  // M27 Free Canvas & Dual-Line Subtitle Studio dialog
  const [styleStudioOpen, setStyleStudioOpen] = useState(false);
  const [customWField, setCustomWField] = useState(String(styleConfig.canvasWidth));
  const [customHField, setCustomHField] = useState(String(styleConfig.canvasHeight));
  const monitorFrameRef = useRef<HTMLDivElement>(null);
  const [monitorBox, setMonitorBox] = useState<{ w: number; h: number }>({ w: 220, h: 390 });

  // MP4 Render & Jianying 6.0.1 Register dialogs
  const [renderResult, setRenderResult] = useState<RenderMp4Info | null>(null);
  const [renderDlgOpen, setRenderDlgOpen] = useState(false);
  const [jyDlgOpen, setJyDlgOpen] = useState(false);
  const [jyRootInput, setJyRootInput] = useState("");
  const [jyLaunchAfter, setJyLaunchAfter] = useState(false);
  const [jyEnvInfo, setJyEnvInfo] = useState<{ draftRoot?: string; installed?: boolean } | null>(null);

  // Codex Direct panel state
  const [codexPrompt, setCodexPrompt] = useState("");
  const [useByok, setUseByok] = useState(defaultByok);
  const [dryRun, setDryRun] = useState(false);
  const [driverMode, setDriverMode] = useState<CodexDriverMode>("auto");
  const [showBridgeConfig, setShowBridgeConfig] = useState(false);
  const [cliPath, setCliPath] = useState("");
  const [apiProvider, setApiProvider] = useState("compatible");
  const [apiBaseUrl, setApiBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [apiModel, setApiModel] = useState("");
  const [probingStatus, setProbingStatus] = useState(false);
  const [loggingInCodex, setLoggingInCodex] = useState(false);
  const [latestRecord, setLatestRecord] = useState<CodexRunRecord | null>(null);
  const [liveEvents, setLiveEvents] = useState<LiveStreamEvent[]>([]);
  const [activeRunId, setActiveRunId] = useState("");
  const [codexStreaming, setCodexStreaming] = useState(false);
  const streamAbortRef = useRef<AbortController | null>(null);

  // Compact duplicate resolver & shot review drawer inside Codex panel
  const [showReviewTools, setShowReviewTools] = useState(false);
  const [dupFirstId, setDupFirstId] = useState("");
  const [dupAltId, setDupAltId] = useState("");
  const [dupKeep, setDupKeep] = useState<"first" | "alt">("first");
  const [dupEvidence, setDupEvidence] = useState("候选A人物眼神更凌厉、口型与原声重音严丝合缝，候选B末尾有轻微晃动");
  const [srKind, setSrKind] = useState("continuity");
  const [srAtFrames, setSrAtFrames] = useState("30");
  const [srText, setSrText] = useState("");

  useEffect(() => {
    setUseByok(defaultByok);
  }, [defaultByok]);

  useEffect(() => {
    setCustomWField(String(styleConfig.canvasWidth));
    setCustomHField(String(styleConfig.canvasHeight));
  }, [styleConfig.canvasWidth, styleConfig.canvasHeight]);

  // Monitor native desktop capabilities (detecting tools\huahua-edit\engine\server.py or codex-edit\server.py)
  useEffect(() => {
    if (!inShell) return;
    let alive = true;
    getNativeCapabilities().then((caps) => {
      if (!alive || !caps) return;
      const ext = caps as any;
      setNativeCaps(ext);
      const detected = Boolean(ext.codexEditDetected);
      setNativeEngineAvailable(detected);
      if (initialMode === "codex" && detected && !userToggledModeRef.current) {
        setEngineMode("native");
      }
    });
    const unsubCaps = onDesktopMessage("native_capabilities", (msg) => {
      setNativeCaps(msg);
      const detected = Boolean(msg?.codexEditDetected);
      setNativeEngineAvailable(detected);
      if (initialMode === "codex" && detected && !userToggledModeRef.current) {
        setEngineMode("native");
      }
    });
    const unsubOverlay = onDesktopMessage("native_overlay_state", (msg) => {
      if (msg?.target === "codex" || msg?.target === "codex-edit") {
        if (typeof msg.detected === "boolean") setNativeEngineAvailable(msg.detected);
        if (msg.mode === "window" && msg.visible) setNativePoppedOut(true);
        else if (msg.mode === "dock" && msg.visible) setNativePoppedOut(false);
        else if (msg.mode === "window" && !msg.visible) setNativePoppedOut(false);
      }
    });
    const unsubApp = onDesktopMessage("native_app_launched", (msg) => {
      if (msg?.app === "weftcut") {
        if (msg.ok) toast.success("已启动专业桌面版花花剪辑 (WeftCut)");
        else toast.warning(msg.error || "未能启动专业桌面版花花剪辑 (WeftCut)");
      }
    });
    return () => {
      alive = false;
      unsubCaps();
      unsubOverlay();
      unsubApp();
    };
  }, [inShell, initialMode]);

  // Poll UI portal layers when in desktop native mode so native WebView2 yields cleanly to dialogs/popovers
  useEffect(() => {
    if (!inShell || engineMode !== "native") return;
    const check = () => {
      const open = hasOpenLayer();
      setPortalLayerOpen((prev) => (prev === open ? prev : open));
    };
    check();
    const timer = window.setInterval(check, 180);
    return () => window.clearInterval(timer);
  }, [inShell, engineMode]);

  const hideNativeCodexOverlay = useCallback(() => {
    if (!inShell) return;
    postDesktopShellMessage({
      type: "hide_embedded_overlays",
      action: "hide_embedded_overlays",
      target: "codex",
    });
    nativeMountedRef.current = false;
    nativeRectKeyRef.current = "";
  }, [inShell]);

  const winMinimized = winState?.mode === "min";
  const nativeBlocked =
    styleStudioOpen ||
    newDlgOpen ||
    renderDlgOpen ||
    jyDlgOpen ||
    globalOverlayOpen ||
    portalLayerOpen ||
    !active ||
    winMinimized;
  const shouldDockNative = inShell && engineMode === "native" && !nativePoppedOut && !nativeBlocked;

  // Dock / sync bounds / auto-hide native CodexEditHost WebView2
  useEffect(() => {
    if (!inShell) return;
    const el = nativeStageRef.current;
    if (!shouldDockNative || !el) {
      if (nativeMountedRef.current) {
        hideNativeCodexOverlay();
      }
      return;
    }

    let rafId = 0;
    let debounceTimer: number | null = null;
    let disposed = false;

    const syncBounds = (forceOpen: boolean) => {
      if (disposed || !nativeStageRef.current) return;
      const b = measureElementBounds(nativeStageRef.current);
      if (b.width < 40 || b.height < 40) return;
      const key = `${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && key === nativeRectKeyRef.current) return;
      nativeRectKeyRef.current = key;
      if (forceOpen || !nativeMountedRef.current) {
        postDesktopShellMessage({
          type: "open_codex_edit",
          action: "open_codex_edit",
          mode: "dock",
          bounds: b,
        });
        nativeMountedRef.current = true;
      } else {
        postDesktopShellMessage({
          type: "update_overlay_bounds",
          action: "update_overlay_bounds",
          target: "codex",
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
    window.addEventListener("resize", scheduleSync);
    window.addEventListener("scroll", scheduleSync, true);

    let lastTick = 0;
    const trackLoop = (ts: number) => {
      if (disposed) return;
      if (ts - lastTick >= 48) {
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
      window.removeEventListener("resize", scheduleSync);
      window.removeEventListener("scroll", scheduleSync, true);
    };
  }, [inShell, shouldDockNative, hideNativeCodexOverlay, winState?.x, winState?.y, winState?.w, winState?.h, winState?.mode]);

  // Always hide native docked overlay on unmount
  useEffect(() => {
    return () => {
      if (isInDesktopShell()) {
        postDesktopShellMessage({
          type: "hide_embedded_overlays",
          action: "hide_embedded_overlays",
          target: "codex",
        });
      }
      streamAbortRef.current?.abort();
      audioPoolRef.current.forEach((el) => {
        try {
          el.pause();
        } catch {
          /* ignore */
        }
      });
      audioPoolRef.current.clear();
    };
  }, []);

  // Measure monitor container box for M27 subtitle proportional scaling
  useEffect(() => {
    const el = monitorFrameRef.current;
    if (!el) return;
    const sync = () => {
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0) setMonitorBox({ w: r.width, h: r.height });
    };
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, [activeProject?.id, styleConfig.canvasWidth, styleConfig.canvasHeight, engineMode]);

  const scrollerRef = useRef<HTMLDivElement>(null);
  const scrubbingRef = useRef(false);

  const probeCodexStatus = useCallback(
    async (opts?: { probeApi?: boolean; silent?: boolean }) => {
      setProbingStatus(true);
      try {
        const hasInline = Boolean(cliPath.trim() || apiKey.trim() || apiBaseUrl.trim() || apiModel.trim());
        let res: { ok: boolean; status: CodexConnectionStatus & Record<string, any> };
        if (hasInline) {
          res = await api("/api/v1/editing/codex/status", {
            method: "POST",
            body: {
              driverMode,
              cliPath: cliPath.trim() || undefined,
              provider: apiProvider,
              baseUrl: apiBaseUrl.trim() || undefined,
              apiKey: apiKey.trim() || undefined,
              model: apiModel.trim() || undefined,
              probeApi: Boolean(opts?.probeApi),
            },
          });
        } else {
          const qs = new URLSearchParams();
          qs.set("driverMode", driverMode);
          if (opts?.probeApi) qs.set("probeApi", "true");
          res = await api(`/api/v1/editing/codex/status?${qs.toString()}`);
        }
        if (res?.status) {
          patchStore({ codexStatus: res.status });
          if (!opts?.silent) {
            toast.success(
              `Codex 探测完成：${DRIVER_LABEL[res.status.activeDriver] || res.status.activeDriver} (${res.status.latencyMs}ms)`
            );
          }
        }
      } catch (e: any) {
        if (!opts?.silent) toast.error(e?.message || "探测 Codex 状态失败");
      } finally {
        setProbingStatus(false);
      }
    },
    [driverMode, cliPath, apiProvider, apiBaseUrl, apiKey, apiModel, patchStore]
  );

  const reloadAll = useCallback(async () => {
    setBootError(null);
    setBootLoading(true);
    try {
      await Promise.all([loadProjects(), probeCodexStatus({ silent: true })]);
    } catch (e) {
      setBootError(e);
    } finally {
      setBootLoading(false);
    }
  }, [loadProjects, probeCodexStatus]);

  useEffect(() => {
    reloadAll();
  }, [reloadAll]);

  const tl: CanonicalTimeline | null = activeProject?.timeline || null;
  const clips: TimelineClip[] = useMemo(() => tl?.clips || [], [tl]);
  const fps = fpsOf(tl);

  const totalUs = useMemo(() => {
    return Math.max(1000000, ...clips.map((c) => rationalToUs(c.timelineIn) + rationalToUs(c.duration)));
  }, [clips]);

  const selected = useMemo(
    () => clips.find((c) => c.id === selectedClipId) || clips[0] || null,
    [clips, selectedClipId]
  );

  const videoClips = useMemo(
    () =>
      clips
        .filter((c) => c.track === "video")
        .sort((a, b) => rationalToUs(a.timelineIn) - rationalToUs(b.timelineIn)),
    [clips]
  );
  const selectedVidIdx = selected && selected.track === "video" ? videoClips.findIndex((v) => v.id === selected.id) : -1;

  // Sync duplicate resolver dropdowns
  useEffect(() => {
    if (videoClips.length === 0) {
      setDupFirstId("");
      setDupAltId("");
      return;
    }
    setDupFirstId((prev) => (videoClips.some((c) => c.id === prev) ? prev : videoClips[1]?.id || videoClips[0].id));
    setDupAltId((prev) => (videoClips.some((c) => c.id === prev) ? prev : videoClips[2]?.id || videoClips[1]?.id || videoClips[0].id));
  }, [videoClips]);

  // Sync inspector fields
  useEffect(() => {
    if (!selected || !tl) return;
    const durF = rationalToFrames(selected.duration, tl);
    const inF = rationalToFrames(selected.timelineIn, tl);
    setTrimFrames(String(Math.max(1, durF - 15)));
    setSplitOffset(String(Math.max(1, Math.floor(durF / 2))));
    if (selected.track === "caption" || selected.track === "caption_en") {
      setCapZh(selected.text || "");
      setCapEn(selected.textEn || "");
    }
    setCapStart(String(inF));
    setCapDur(String(Math.max(1, durF)));
  }, [selected?.id, tl?.revision]);

  useEffect(() => {
    setPlayheadUs((prev) => Math.min(prev, totalUs));
  }, [totalUs]);

  useEffect(() => {
    if ((!active || engineMode === "native") && playing) {
      setPlaying(false);
    }
  }, [active, engineMode, playing]);

  // Active video & caption clips at playhead
  const activeVideoAtPlayhead = useMemo(() => {
    return videoClips.find((c) => {
      const st = rationalToUs(c.timelineIn);
      const ed = st + rationalToUs(c.duration);
      return playheadUs >= st && playheadUs < ed;
    });
  }, [videoClips, playheadUs]);

  const activeCaptionAtPlayhead = useMemo(() => {
    return clips.find((c) => {
      if (c.track !== "caption" && c.track !== "caption_en") return false;
      const st = rationalToUs(c.timelineIn);
      const ed = st + rationalToUs(c.duration);
      return playheadUs >= st && playheadUs < ed;
    });
  }, [clips, playheadUs]);

  const activeVideoAsset: ProbedMedia | null = useMemo(() => {
    if (!activeProject || !activeVideoAtPlayhead?.assetId) return null;
    return activeProject.assets?.[activeVideoAtPlayhead.assetId] || null;
  }, [activeProject, activeVideoAtPlayhead]);

  const activeVideoSrc = useMemo(() => {
    if (!activeProject || !activeVideoAsset) return "";
    const compat = compatAssetIds[activeVideoAsset.id] ? "?compat=1" : "";
    return buildAuthMediaUrl(`/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/media/${encodeURIComponent(activeVideoAsset.id)}${compat}`);
  }, [activeProject, activeVideoAsset, compatAssetIds]);

  // Fetch real 16kHz PCM audio waveforms for real project assets
  useEffect(() => {
    if (!activeProject) return;
    const assets = Object.values(activeProject.assets || {});
    const needed = assets.filter((a) => (a.kind === "audio" || a.hasAudio) && !waveforms[a.id]);
    if (needed.length === 0) return;
    let cancelled = false;
    needed.slice(0, 8).forEach((asset) => {
      api<{ ok: boolean; peaks?: number[] }>(
        `/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/waveform/${encodeURIComponent(asset.id)}?buckets=64`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      )
        .then((res) => {
          if (!cancelled && res?.peaks && res.peaks.length > 0) {
            setWaveforms((prev) => ({ ...prev, [asset.id]: res.peaks! }));
          }
        })
        .catch(() => undefined);
    });
    return () => {
      cancelled = true;
    };
  }, [activeProject, waveforms]);

  // Sync real HTML5 <video> element source, mute, volume, speed, and scrub seeking
  useEffect(() => {
    const vid = videoRef.current;
    if (!vid) return;
    vid.muted = muted;
    vid.volume = volume;
  }, [muted, volume, activeVideoSrc]);

  useEffect(() => {
    const vid = videoRef.current;
    if (!vid || !activeVideoAtPlayhead || !activeVideoAsset) return;
    const speed = activeVideoAtPlayhead.speed && activeVideoAtPlayhead.speed > 0 ? activeVideoAtPlayhead.speed : 1;
    vid.playbackRate = Math.max(0.25, Math.min(4, speed));

    const clipInUs = rationalToUs(activeVideoAtPlayhead.timelineIn);
    const srcInSec = activeVideoAtPlayhead.sourceIn ? rationalToUs(activeVideoAtPlayhead.sourceIn) / 1000000 : 0;
    const desiredSec = Math.max(0, srcInSec + ((playheadUs - clipInUs) / 1000000) * speed);
    const maxSec = activeVideoAsset.durationSec && activeVideoAsset.durationSec > 0 ? activeVideoAsset.durationSec : desiredSec + 1;
    const clampedSec = Math.min(desiredSec, Math.max(0, maxSec - 0.02));

    if (!playing || Math.abs(vid.currentTime - clampedSec) > 0.25) {
      if (vid.readyState >= 1) {
        try {
          vid.currentTime = clampedSec;
        } catch {
          /* ignore seek before metadata */
        }
      }
    }
  }, [activeVideoAtPlayhead, activeVideoAsset, playheadUs, playing]);

  // Sync companion <audio> clips (BGM / SFX / detached Voice) with real asset files
  const syncCompanionAudios = useCallback(
    (atUs: number, isPlayingNow: boolean) => {
      if (!activeProject) return;
      const pool = audioPoolRef.current;
      const activeAudioClips = clips.filter((c) => {
        if (c.track !== "bgm" && c.track !== "sfx" && c.track !== "voice") return false;
        if (!c.assetId || !activeProject.assets?.[c.assetId]) return false;
        const st = rationalToUs(c.timelineIn);
        const ed = st + rationalToUs(c.duration);
        return atUs >= st && atUs < ed;
      });
      const activeIds = new Set(activeAudioClips.map((c) => c.id));

      pool.forEach((el, id) => {
        if (!activeIds.has(id) || !isPlayingNow) {
          if (!el.paused) el.pause();
        }
      });

      if (!isPlayingNow) return;
      for (const c of activeAudioClips) {
        const asset = activeProject.assets[c.assetId!];
        if (!asset) continue;
        const url = buildAuthMediaUrl(
          `/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/media/${encodeURIComponent(asset.id)}`
        );
        let el = pool.get(c.id);
        if (!el) {
          el = new Audio(url);
          el.preload = "auto";
          pool.set(c.id, el);
        } else if (el.src !== new URL(url, window.location.origin).href) {
          el.src = url;
        }
        el.muted = muted;
        const gainLinear = c.gainDb ? Math.pow(10, c.gainDb / 20) : 1;
        el.volume = Math.max(0, Math.min(1, volume * gainLinear));
        const speed = c.speed && c.speed > 0 ? c.speed : 1;
        const srcInSec = c.sourceIn ? rationalToUs(c.sourceIn) / 1000000 : 0;
        const targetSec = Math.max(0, srcInSec + ((atUs - rationalToUs(c.timelineIn)) / 1000000) * speed);
        if (Math.abs(el.currentTime - targetSec) > 0.35 && el.readyState >= 1) {
          try {
            el.currentTime = targetSec;
          } catch {
            /* ignore */
          }
        }
        if (el.paused) {
          el.play().catch(() => undefined);
        }
      }
    },
    [activeProject, clips, muted, volume]
  );

  // Master playback loop driving real <video> + companion <audio> + playhead smoothly
  useEffect(() => {
    const vid = videoRef.current;
    if (!playing) {
      if (vid && !vid.paused) vid.pause();
      syncCompanionAudios(playheadUs, false);
      return;
    }

    if (vid && activeVideoAsset && activeVideoSrc) {
      vid.play().catch(() => undefined);
    }
    syncCompanionAudios(playheadUs, true);

    let raf = 0;
    let last = performance.now();
    const tick = (now: number) => {
      const dtUs = (now - last) * 1000;
      last = now;
      setPlayheadUs((prev) => {
        let next = prev + dtUs;
        // If playing a real video clip, lock playhead tightly to the decoded video clock!
        const liveVid = videoRef.current;
        if (liveVid && !liveVid.paused && liveVid.readyState >= 2 && activeVideoAtPlayhead && activeVideoAsset) {
          const speed = activeVideoAtPlayhead.speed && activeVideoAtPlayhead.speed > 0 ? activeVideoAtPlayhead.speed : 1;
          const clipStartUs = rationalToUs(activeVideoAtPlayhead.timelineIn);
          const clipEndUs = clipStartUs + rationalToUs(activeVideoAtPlayhead.duration);
          const srcInSec = activeVideoAtPlayhead.sourceIn ? rationalToUs(activeVideoAtPlayhead.sourceIn) / 1000000 : 0;
          const computedUs = clipStartUs + ((liveVid.currentTime - srcInSec) / speed) * 1000000;
          if (Number.isFinite(computedUs) && computedUs >= clipStartUs - 50000 && computedUs <= clipEndUs + 150000) {
            next = Math.max(prev, computedUs);
          }
        }
        if (next >= totalUs) {
          setPlaying(false);
          return totalUs;
        }
        syncCompanionAudios(next, true);
        return next;
      });
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [playing, totalUs, activeVideoAtPlayhead, activeVideoAsset, activeVideoSrc, syncCompanionAudios]);

  const runHuahuaOp = useCallback(
    async (payload: Record<string, any>, label = "执行时间线操作", successMsg?: string) => {
      const pid = useEditStore.getState().activeProject?.id || "";
      if (!pid) return;
      const res = await task.run(
        `op:${payload.op}`,
        label,
        () => api<{ project: EditProject }>("/api/v1/editing/projects/op", { method: "POST", body: { projectId: pid, ...payload } }),
        { success: successMsg }
      );
      if (res?.project) setActiveProject(res.project);
      return res?.project;
    },
    [task, setActiveProject]
  );

  // Keyboard shortcuts (Ctrl+Z undo, Ctrl+Y redo, Space play/pause, Left/Right frame step, Ctrl+Shift+E float Codex)
  useEffect(() => {
    if (!active) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.code === "KeyE") {
        if (inShell) {
          e.preventDefault();
          postDesktopShellMessage({ type: "float_codex_edit", action: "float_codex_edit" });
          return;
        }
      }
      if (engineMode === "native") return;
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName || "";
      const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || Boolean(el?.isContentEditable);
      if (inInput) return;

      const mod = e.ctrlKey || e.metaKey;
      const key = e.key.toLowerCase();
      if (mod && key === "z" && !e.shiftKey) {
        if (tl?.canUndo) {
          e.preventDefault();
          runHuahuaOp({ op: "undo" }, "撤销", "已撤销上一步操作");
        }
        return;
      }
      if ((mod && key === "y") || (mod && key === "z" && e.shiftKey)) {
        if (tl?.canRedo) {
          e.preventDefault();
          runHuahuaOp({ op: "redo" }, "重做", "已重做操作");
        }
        return;
      }
      if (!mod && !e.altKey && e.code === "Space") {
        e.preventDefault();
        setPlaying((p) => {
          if (!p && playheadUs >= totalUs) setPlayheadUs(0);
          return !p;
        });
        return;
      }
      if (!mod && !e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        e.preventDefault();
        setPlaying(false);
        const stepUs = Math.round(1000000 / Math.max(1, fps));
        setPlayheadUs((prev) => Math.max(0, Math.min(totalUs, prev + (e.key === "ArrowRight" ? stepUs : -stepUs))));
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [active, inShell, engineMode, tl?.canUndo, tl?.canRedo, fps, totalUs, playheadUs, runHuahuaOp]);

  const selectClip = useCallback(
    (clip: TimelineClip, movePlayhead = false) => {
      patchStore({ selectedClipId: clip.id });
      if (movePlayhead) {
        setPlaying(false);
        setPlayheadUs(rationalToUs(clip.timelineIn));
      }
    },
    [patchStore]
  );

  const switchProject = async (projectId: string) => {
    const res = await task.run("switch", "切换工程", () =>
      api<{ project: EditProject }>(`/api/v1/editing/projects/detail?projectId=${encodeURIComponent(projectId)}`)
    );
    if (res?.project) {
      setPlaying(false);
      setPlayheadUs(0);
      setActiveProject(res.project);
    }
  };

  const createProject = async () => {
    const name = newName.trim();
    if (!name) return toast.warning("请填写工程名称");
    const dims =
      newRatio === "custom"
        ? resolveCanvasDimensions("custom", Number(newCustomW || 1080), Number(newCustomH || 1920))
        : resolveCanvasDimensions(newRatio);
    const nextStyle: SubtitleStyleConfig = {
      ...styleConfig,
      aspectRatio: dims.ratio,
      canvasWidth: dims.width,
      canvasHeight: dims.height,
    };
    const res = await task.run(
      "create",
      "新建工程",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/projects", {
          method: "POST",
          body: {
            name,
            ratio: dims.ratio,
            aspectRatio: dims.ratio,
            canvasWidth: dims.width,
            canvasHeight: dims.height,
            styleConfig: nextStyle,
            fps: newFps,
            language: newLang,
            quality2k: new2k,
            protectDialogue: true,
            seedSampleShots: newSeed,
          },
        }),
      { success: "新建剪辑工程成功" }
    );
    if (res?.project) {
      setNewDlgOpen(false);
      setPlaying(false);
      setPlayheadUs(0);
      setStyleConfig(nextStyle);
      setActiveProject(res.project);
    }
  };

  const saveStyleToProject = useCallback(
    async (cfg: SubtitleStyleConfig) => {
      setStyleConfig(cfg);
      await runHuahuaOp(
        {
          op: "set_settings",
          ratio: cfg.aspectRatio,
          aspectRatio: cfg.aspectRatio,
          canvasWidth: cfg.canvasWidth,
          canvasHeight: cfg.canvasHeight,
          styleConfig: cfg,
          quality2k: Boolean(tl?.quality2k),
        },
        "同步画幅与双行字幕样式",
        `已保存画幅 ${cfg.aspectRatio} (${cfg.canvasWidth}×${cfg.canvasHeight}) 与双行独立字幕样式`
      );
    },
    [runHuahuaOp, setStyleConfig, tl?.quality2k]
  );

  // Drag Line 1 / Line 2 subtitles independently vertically directly on the real <video> monitor!
  const startMonitorCaptionDrag = (which: "line1" | "line2", e: React.MouseEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const frameEl = monitorFrameRef.current;
    if (!frameEl) return;
    const rect = frameEl.getBoundingClientRect();
    const startY = e.clientY;
    const startPosY = styleConfig[which].posY;
    const baseCfg = styleConfig;
    let latestCfg = baseCfg;
    const onMove = (ev: MouseEvent) => {
      const dy = ev.clientY - startY;
      const nextPosY = Math.round(Math.max(-1, Math.min(1, startPosY - (dy / Math.max(1, rect.height)) * 2)) * 100) / 100;
      latestCfg = {
        ...baseCfg,
        [which]: {
          ...baseCfg[which],
          posY: nextPosY,
        },
      };
      setStyleConfig(latestCfg);
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
      if (latestCfg[which].posY !== startPosY) {
        saveStyleToProject(latestCfg).catch(() => undefined);
      }
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  // Real OS File Picker for importing local videos & audios
  const triggerLocalFileImport = (audioTargetTrack: "bgm" | "sfx" | null = null) => {
    pendingAudioTrackRef.current = audioTargetTrack;
    if (fileInputRef.current) {
      fileInputRef.current.value = "";
      fileInputRef.current.accept = audioTargetTrack
        ? ".wav,.mp3,.m4a,.aac,.ogg,.flac,audio/*"
        : ".mp4,.mov,.m4v,.mkv,.webm,.avi,.ts,.wav,.mp3,.m4a,.aac,.ogg,.flac,.png,.jpg,.jpeg,video/*,audio/*";
      fileInputRef.current.click();
    }
  };

  const handleLocalFilesSelected = async (files: FileList | null) => {
    if (!files || files.length === 0 || !activeProject) return;
    const audioTrack = pendingAudioTrackRef.current;
    pendingAudioTrackRef.current = null;

    await task.run(
      "import-files",
      `导入 ${files.length} 个真实媒体文件`,
      async () => {
        const uploadedPaths: string[] = [];
        for (let i = 0; i < files.length; i++) {
          const f = files[i];
          const fd = new FormData();
          fd.append("subdir", sandboxSubdirOf(f.name));
          fd.append("file", f, f.name);
          const up = await api<{ displayPath: string }>("/api/v1/editing/sandbox/upload", {
            method: "POST",
            body: fd,
          });
          if (up?.displayPath) {
            uploadedPaths.push(up.displayPath);
            useEditStore.getState().addRecentPath(up.displayPath);
          }
        }
        if (uploadedPaths.length === 0) return;

        const imp = await api<{ project: EditProject; imported: ProbedMedia[] }>("/api/v1/editing/projects/import-media", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            paths: uploadedPaths,
            appendToTimeline: !audioTrack,
          },
        });
        let latestProj = imp?.project || activeProject;
        if (imp?.project) setActiveProject(imp.project);

        // If user clicked "铺设 BGM" / "插入音效" and imported real audio, place it onto that audio track!
        if (audioTrack && imp?.imported?.length) {
          const aud = imp.imported.find((m) => m.kind === "audio") || imp.imported[0];
          const durF = Math.max(15, Math.round((aud.durationSec || 3) * fps));
          const startF = audioTrack === "sfx" ? Math.round((playheadUs / 1000000) * fps) : 0;
          const placed = await api<{ project: EditProject }>("/api/v1/editing/projects/op", {
            method: "POST",
            body: {
              projectId: latestProj.id,
              op: "upsert_audio",
              track: audioTrack,
              assetId: aud.id,
              name: aud.name,
              startFrames: startF,
              durationFrames: durF,
              gainDb: audioTrack === "sfx" ? -6 : -14,
            },
          });
          if (placed?.project) setActiveProject(placed.project);
        }
        return imp;
      },
      {
        success: (r: any) =>
          audioTrack
            ? `已导入并落轨真实${audioTrack === "bgm" ? "背景音乐" : "动作音效"}`
            : `已探测并导入 ${(r?.imported || []).length} 个真实媒体素材，可直接点击播放`,
      }
    );
  };

  const handleImportMediaByPath = async () => {
    const p = importPath.trim();
    if (!p || !activeProject) return toast.warning("请填写素材路径");
    const res = await task.run(
      "import",
      "导入素材",
      () =>
        api<{ project: EditProject; imported: ProbedMedia[] }>("/api/v1/editing/projects/import-media", {
          method: "POST",
          body: { projectId: activeProject.id, paths: [p], appendToTimeline: true },
        }),
      { success: (r) => `已探测并导入 ${(r.imported || []).length} 个真实素材` }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const handlePlaceRealAudioTrack = (track: "bgm" | "sfx") => {
    const realAudios = Object.values(activeProject?.assets || {}).filter((a) => a.kind === "audio");
    if (realAudios.length === 0) {
      toast.info(`请从系统文件管理器选择真实${track === "bgm" ? "配乐 (BGM)" : "音效 (SFX)"}音频文件`);
      triggerLocalFileImport(track);
      return;
    }
    const chosen = track === "bgm" ? realAudios[0] : realAudios[realAudios.length - 1];
    const durF = Math.max(15, Math.round((chosen.durationSec || 3) * fps));
    const startF = track === "sfx" ? Math.round((playheadUs / 1000000) * fps) : 0;
    runHuahuaOp(
      {
        op: "upsert_audio",
        track,
        assetId: chosen.id,
        name: chosen.name,
        startFrames: startF,
        durationFrames: durF,
        gainDb: track === "sfx" ? -6 : -14,
      },
      track === "sfx" ? "插入真实音效" : "铺设真实 BGM",
      `已落轨真实音频「${chosen.name}」`
    );
  };

  // Real FFmpeg MP4 Export with M27 Dual-Line Independent ASS Burn-in
  const handleRenderMP4 = async () => {
    if (!activeProject || !tl) return;
    const res = await task.run(
      "render-mp4",
      "FFmpeg 渲染真实 MP4 成片（含 M27 双行字幕）",
      () =>
        api<{ ok: boolean; render: RenderMp4Info }>(
          `/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/render-mp4`,
          {
            method: "POST",
            body: {
              projectId: activeProject.id,
              aspectRatio: styleConfig.aspectRatio,
              canvasWidth: styleConfig.canvasWidth,
              canvasHeight: styleConfig.canvasHeight,
              styleConfig,
              burnSubtitles: true,
            },
          }
        ),
      {
        success: (r) =>
          `真实 MP4 成片已输出：${r.render?.filename} (${r.render?.width}×${r.render?.height} · ${formatBytes(r.render?.sizeBytes || 0)})`,
      }
    );
    if (res?.render) {
      setRenderResult(res.render);
      setRenderDlgOpen(true);
    }
  };

  // Open Jianying 6.0.1 Export & Register Dialog
  const openJianyingRegisterDialog = async () => {
    setJyDlgOpen(true);
    try {
      const env = await api<{ draftRoot?: string; installed?: boolean }>("/api/v1/editing/jianying/env", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      setJyEnvInfo(env || null);
      if (env?.draftRoot && !jyRootInput.trim()) {
        setJyRootInput(env.draftRoot);
      }
    } catch {
      /* ignore */
    }
  };

  const handleExportAndRegisterJianying = async (registerToRoot: boolean) => {
    if (!activeProject || !tl) return;
    if (!registerToRoot) {
      const res = await task.run(
        "export",
        "导出剪映 6.0.1 草稿",
        () =>
          api<{ export: any }>("/api/v1/editing/projects/export-jianying", {
            method: "POST",
            body: {
              projectId: activeProject.id,
              draftName: tl.name,
              outputParentDir: "drafts",
              allowOverwrite: true,
              allowWhileRunning: false,
              aspectRatio: styleConfig.aspectRatio,
              canvasWidth: styleConfig.canvasWidth,
              canvasHeight: styleConfig.canvasHeight,
              styleConfig,
            },
          }),
        {
          errorTitle: "导出保护拦截",
          success: (r) =>
            `剪映 6.0.1 草稿已原子写入 (${styleConfig.aspectRatio} · ${styleConfig.canvasWidth}×${styleConfig.canvasHeight})：${r.export?.draftDir || ""}`,
        }
      );
      if (res?.export) {
        patchStore({ lastExportDraft: res.export });
        useEditStore.getState().addRecentPath(res.export.draftDir);
        setJyDlgOpen(false);
      }
      return;
    }

    const res = await task.run(
      "register-jy",
      "导出并登记到剪映 6.0.1 草稿列表",
      () =>
        api<{ ok: boolean; export?: any; registeredDir: string; launched?: boolean; launchNote?: string }>(
          `/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/register-jianying`,
          {
            method: "POST",
            body: {
              projectId: activeProject.id,
              draftName: tl.name,
              outputParentDir: "drafts",
              jianyingRootDir: jyRootInput.trim() || undefined,
              allowOverwrite: true,
              allowWhileRunning: true,
              launchApp: jyLaunchAfter,
              aspectRatio: styleConfig.aspectRatio,
              canvasWidth: styleConfig.canvasWidth,
              canvasHeight: styleConfig.canvasHeight,
              styleConfig,
            },
          }
        ),
      {
        errorTitle: "剪映 6.0.1 登记失败",
        success: (r) =>
          `已写入并登记至剪映 6.0.1 草稿列表：${r.registeredDir}${r.launched ? "（已自动拉起剪映专业版）" : ""}`,
      }
    );
    if (res?.export) {
      patchStore({ lastExportDraft: res.export });
    }
    if (res?.ok) {
      setJyDlgOpen(false);
    }
  };

  // Launch WeftCut Professional Desktop NLE
  const handleLaunchWeftCut = () => {
    if (!inShell) {
      toast.info("专业桌面版花花剪辑 (WeftCut) 需在桌面端 HuahuaToolbox.exe 中一键拉起。");
      return;
    }
    postDesktopShellMessage({ type: "open_weftcut", action: "open_weftcut" });
  };

  // Trigger real `codex login` OAuth window
  const handleTriggerCodexLogin = async () => {
    setLoggingInCodex(true);
    try {
      const res = await api<{ ok: boolean; status?: CodexConnectionStatus; error?: string }>("/api/v1/editing/codex/login", {
        method: "POST",
        body: { cliPath: cliPath.trim() || undefined },
      });
      if (res?.status) patchStore({ codexStatus: res.status });
      toast.success(res?.status?.diagnosticMessage || "已打开 Codex CLI 登录窗口，完成登录后请点击「探测」");
    } catch (e: any) {
      toast.error(e?.message || "启动 Codex 登录失败");
    } finally {
      setLoggingInCodex(false);
    }
  };

  // Live Codex instruction execution (SSE streaming with instant fallback to /codex/execute)
  const runCodexStreamOrExecute = async (instructionText: string, presetKey = "") => {
    if (!activeProject) return;
    const trimmed = instructionText.trim();
    if (!trimmed && !presetKey) {
      toast.warning("请输入自然语言剪辑指令");
      return;
    }

    streamAbortRef.current?.abort();
    const abortCtrl = new AbortController();
    streamAbortRef.current = abortCtrl;

    setCodexStreaming(true);
    setLiveEvents([
      {
        seq: 0,
        kind: "stage",
        text: dryRun ? "正在预览剪辑动作规划…" : "正在提交至 Codex MCP 剪辑引擎并保存改前快照…",
      },
    ]);

    const body = {
      projectId: activeProject.id,
      preset: presetKey || undefined,
      instruction: trimmed || undefined,
      useByok,
      driverMode,
      cliPath: cliPath.trim() || undefined,
      provider: apiProvider,
      baseUrl: apiBaseUrl.trim() || undefined,
      apiKey: apiKey.trim() || undefined,
      model: apiModel.trim() || undefined,
      dryRun,
    };

    try {
      const headers: Record<string, string> = { "Content-Type": "application/json" };
      const tok = useConn.getState().token;
      if (tok) headers["Authorization"] = "Bearer " + tok;

      const resp = await fetch(`${apiBase()}/api/v1/editing/codex/stream`, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
        signal: abortCtrl.signal,
      });

      const contentType = resp.headers.get("content-type") || "";
      if (resp.ok && contentType.includes("text/event-stream") && resp.body) {
        const hdrRunId = resp.headers.get("x-codex-run-id") || "";
        if (hdrRunId) setActiveRunId(hdrRunId);

        const reader = resp.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const frames = buffer.split("\n\n");
          buffer = frames.pop() || "";
          for (const frame of frames) {
            const dataLine = frame
              .split("\n")
              .find((l) => l.startsWith("data:"))
              ?.slice(5)
              .trim();
            if (!dataLine) continue;
            try {
              const ev: LiveStreamEvent = JSON.parse(dataLine);
              if (ev?.payload?.runId) setActiveRunId(String(ev.payload.runId));
              setLiveEvents((prev) => [...prev.slice(-24), ev]);
              if (ev.kind === "done") {
                if (ev.payload?.record) setLatestRecord(ev.payload.record);
                if (ev.payload?.project) {
                  setActiveProject(ev.payload.project);
                  if (trimmed) setCodexPrompt("");
                }
                toast.success(ev.text || "Codex 剪辑执行完成");
              } else if (ev.kind === "error") {
                if (ev.payload?.record) setLatestRecord(ev.payload.record);
                toast.error(ev.text || "Codex 执行失败");
              }
            } catch {
              /* ignore malformed SSE frame */
            }
          }
        }
        refreshMembership().catch(() => undefined);
        return;
      }

      // Fallback to standard JSON /api/v1/editing/codex/execute if stream route is not mounted
      const res = await api<{ project: EditProject; record: CodexRunRecord }>("/api/v1/editing/codex/execute", {
        method: "POST",
        body,
      });
      if (res?.record) {
        setLatestRecord(res.record);
        setLiveEvents([
          ...(res.record.plannedActions || []).map((a, idx) => ({
            seq: idx + 1,
            kind: "tool_done",
            text: `${a.description}${a.outcome ? ` · ${a.outcome}` : ""}`,
          })),
          { seq: 99, kind: "done", text: res.record.replyText || res.record.summary || "执行完成" },
        ]);
      }
      if (res?.project) {
        setActiveProject(res.project);
        if (trimmed) setCodexPrompt("");
      }
      toast.success(res?.record?.replyText || "Codex 剪辑执行完成");
      refreshMembership().catch(() => undefined);
    } catch (e: any) {
      if (e?.name !== "AbortError") {
        setLiveEvents((prev) => [...prev, { seq: prev.length + 1, kind: "error", text: e?.message || "执行失败" }]);
        toast.error(e?.message || "Codex 执行失败");
      }
    } finally {
      setCodexStreaming(false);
    }
  };

  const handleCancelCodexRun = async (rollback: boolean) => {
    streamAbortRef.current?.abort();
    setCodexStreaming(false);
    if (activeRunId) {
      try {
        const res = await api<{ ok: boolean; project?: EditProject }>("/api/v1/editing/codex/cancel", {
          method: "POST",
          body: { runId: activeRunId, rollback },
        });
        if (res?.project) setActiveProject(res.project);
        toast.info(rollback ? "已中止并一键回滚至改前快照" : "已中止 Codex 执行");
        setActiveRunId("");
        return;
      } catch {
        /* fallback to undo below */
      }
    }
    if (rollback && tl?.canUndo) {
      await runHuahuaOp({ op: "undo" }, "回滚改前快照", "已撤销上一步时间线修改");
    }
  };

  const handleResolveDuplicate = async () => {
    if (!activeProject) return;
    const evidence = dupEvidence.trim();
    if (evidence.length < 12 || evidence.length > 350) {
      return toast.warning("取舍依据需在 12~350 字之间");
    }
    const keepClipId = dupKeep === "first" ? dupFirstId : dupAltId;
    const res = await task.run(
      "resolve-dup",
      "比对优选重复镜头",
      () =>
        api<{ project: EditProject; decision: { keptName: string; discardedName: string } }>(
          "/api/v1/editing/codex/resolve-duplicate",
          {
            method: "POST",
            body: {
              projectId: activeProject.id,
              firstClipId: dupFirstId,
              alternateClipId: dupAltId,
              keepClipId,
              evidence,
            },
          }
        ),
      { success: (r) => `已保留「${r.decision?.keptName}」并移除「${r.decision?.discardedName}」` }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const handleAddShotReview = async () => {
    if (!activeProject) return;
    const description = srText.trim();
    if (!description) return toast.warning("请填写复核说明");
    const res = await task.run(
      "sr-add",
      "添加复核标记",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/codex/shot-review", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            action: "add",
            kind: srKind,
            atFrames: Math.max(0, Number(srAtFrames || 0)),
            description,
          },
        }),
      { success: "已添加镜头复核标记" }
    );
    if (res?.project) {
      setActiveProject(res.project);
      setSrText("");
    }
  };

  const toggleLink = (clipId: string, linked: boolean) => {
    runHuahuaOp(
      { op: "link_toggle", clipId, linked },
      linked ? "重绑音画组" : "解绑音画组",
      linked ? "已重新绑定同组音画与字幕同步" : "已显式解绑：该组视频与原声/字幕现可独立编辑"
    );
  };

  const handleDeleteClip = async (force: boolean) => {
    if (!selected) return;
    const ok = await confirm({
      title: force ? "强制波纹删除片段？" : "波纹删除选中片段？",
      message: `将删除「${clipDisplayLabel(selected)}」并自动合拢后续时间线（可随时 Ctrl+Z 撤销）。`,
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    await runHuahuaOp({ op: "delete", clipId: selected.id, force }, "波纹删除片段", "已波纹删除片段");
  };

  const handleSaveCaption = (asNew: boolean) => {
    const isSelectedCap = selected && (selected.track === "caption" || selected.track === "caption_en");
    const useExisting = !asNew && isSelectedCap;
    runHuahuaOp(
      {
        op: "upsert_caption",
        clipId: useExisting ? selected!.id : "",
        linkGroupId: useExisting ? selected!.linkGroupId || "" : "",
        startFrames: Number(capStart || 0),
        durationFrames: Math.max(1, Number(capDur || 60)),
        textZh: capZh,
        textEn: capEn,
      },
      useExisting ? "更新字幕" : "新增字幕",
      useExisting ? "双语字幕已更新" : "已新增独立双语字幕"
    );
  };

  const handleSeedDemoMedia = async () => {
    await task.run(
      "seed-demo",
      "初始化实拍样片并导入轨道",
      async () => {
        const res = await api<any>("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
        const proj = res?.activeProject || activeProject;
        if (proj?.id) {
          const imp = await api<{ project: EditProject }>("/api/v1/editing/projects/import-media", {
            method: "POST",
            body: { projectId: proj.id, paths: ["media/第4章.mp4", "media/4-1.mp4"], appendToTimeline: true },
          });
          if (imp?.project) setActiveProject(imp.project);
        }
        return res;
      },
      { success: "已生成并导入可播放样片视频，立即点击播放预览！" }
    );
  };

  // Timeline ruler & zoom helpers
  const totalSec = totalUs / 1000000;
  const trackWidthPx = Math.max(480, Math.ceil((totalSec + 2) * pxPerSec));
  const { major: majorStep, minor: minorStep } = rulerStepForZoom(pxPerSec);

  const ticks = useMemo(() => {
    const out: Array<{ sec: number; major: boolean }> = [];
    const maxSec = Math.ceil(totalSec + 2);
    const count = Math.floor(maxSec / minorStep);
    for (let i = 0; i <= count; i++) {
      const sec = Number((i * minorStep).toFixed(4));
      const isMajor = Math.abs(sec % majorStep) < 1e-4 || Math.abs(majorStep - (sec % majorStep)) < 1e-4;
      out.push({ sec, major: isMajor });
    }
    return out;
  }, [totalSec, majorStep, minorStep]);

  const fitZoom = () => {
    const wrap = scrollerRef.current;
    if (!wrap) return;
    const avail = Math.max(240, wrap.clientWidth - LANE_HEAD_W - 32);
    const next = Math.max(12, Math.min(240, Math.floor(avail / Math.max(2, totalSec + 1))));
    setPxPerSec(next);
  };

  const scrubFromClientX = useCallback(
    (clientX: number, trackEl: HTMLElement) => {
      const rect = trackEl.getBoundingClientRect();
      const x = Math.max(0, clientX - rect.left);
      const rawUs = (x / pxPerSec) * 1000000;
      setPlayheadUs(snapUsToFrame(rawUs, fps, totalUs));
    },
    [pxPerSec, fps, totalUs]
  );

  const startScrub = (e: React.MouseEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    const trackEl = e.currentTarget;
    setPlaying(false);
    scrubbingRef.current = true;
    scrubFromClientX(e.clientX, trackEl);
    const onMove = (ev: MouseEvent) => {
      if (!scrubbingRef.current) return;
      scrubFromClientX(ev.clientX, trackEl);
    };
    const onUp = () => {
      scrubbingRef.current = false;
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  const setSplitAtPlayhead = () => {
    if (!selected || !tl) return;
    const stUs = rationalToUs(selected.timelineIn);
    const durF = rationalToFrames(selected.duration, tl);
    const deltaUs = playheadUs - stUs;
    const offsetF = Math.round((deltaUs / 1000000) * fps);
    if (offsetF <= 0 || offsetF >= durF) {
      toast.warning("请先将播放头移到选中片段内部");
      return;
    }
    setSplitOffset(String(offsetF));
  };

  const assetsArr = useMemo(() => Object.values(activeProject?.assets || {}), [activeProject]);
  const playheadFrame = Math.round((playheadUs / 1000000) * fps);
  const codexAuthState = (codexStatus as any)?.cliAuthState || (codexStatus?.cliDetected ? "ready" : "missing");
  const codexLogs = activeProject?.codexLogs || [];
  const shownRecord = latestRecord || codexLogs[0] || null;

  // Shared M27 Style Studio Dialog (available in BOTH native docked mode & built-in NLE mode!)
  const m27StyleDialog = (
    <Dialog
      open={styleStudioOpen}
      onClose={() => setStyleStudioOpen(false)}
      title="自由画幅比例 & 双行独立字幕样式工作室 (M27)"
      description="自由调整画幅比例与自定义分辨率，独立定制第一行/第二行字体、字号与垂直高度，实时作用于真实 MP4 硬烧录与剪映 6.0.1 导出"
      icon={<Palette />}
      size="xl"
      footer={
        <>
          <Button onClick={() => setStyleStudioOpen(false)}>关闭</Button>
          <Button
            variant="primary"
            icon={<Save />}
            onClick={async () => {
              await saveStyleToProject(styleConfig);
              setStyleStudioOpen(false);
            }}
          >
            保存到当前工程并关闭
          </Button>
        </>
      }
    >
      <SubtitleStyleStudio
        styleConfig={styleConfig}
        onStyleConfigChange={setStyleConfig}
        projectId={activeProject?.id}
        onSaveToProject={saveStyleToProject}
        onProjectApplied={(proj) => {
          if (proj) setActiveProject(proj);
        }}
        previewLine1Text={activeCaptionAtPlayhead?.text || capZh || undefined}
        previewLine2Text={activeCaptionAtPlayhead?.textEn || capEn || undefined}
        defaultMode={tl?.language === "zh" ? "zh_only" : tl?.language === "en" ? "en_only" : "bilingual"}
      />
    </Dialog>
  );

  // =========================================================================
  // Mode A: Native Desktop Docked Original Huahua Edit / Codex Python Engine
  // =========================================================================
  if (inShell && engineMode === "native") {
    return (
      <Page width="flush">
        <div className={s.nativeRoot}>
          <div className={s.nativeBar}>
            <div className={s.nativeBarLeft}>
              <span className={s.nativeBarTitle}>
                <Sparkles size={15} />
                花花剪辑 · AI 剪辑工作台（三栏 + 7 轨）
              </span>
              <Badge tone="success" dot>
                {nativePoppedOut ? "独立大窗运行中" : "原版引擎直出停靠"}
              </Badge>
              {(nativeCaps as any)?.codexEditPath && (
                <Badge>{String((nativeCaps as any).codexEditPath).split(/[\\/]/).slice(-2).join("/")}</Badge>
              )}
            </div>
            <div className={s.nativeBarActions}>
              <Button size="sm" variant="soft" icon={<Palette />} onClick={() => setStyleStudioOpen(true)}>
                M27 画幅与双行字幕
              </Button>
              <Button
                size="sm"
                icon={<MessageSquare />}
                onClick={() => postDesktopShellMessage({ type: "float_codex_edit", action: "float_codex_edit" })}
              >
                弹出置顶浮窗
              </Button>
              {nativePoppedOut ? (
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Layers />}
                  onClick={() => {
                    setNativePoppedOut(false);
                    nativeRectKeyRef.current = "";
                  }}
                >
                  停靠回工作台
                </Button>
              ) : (
                <Button
                  size="sm"
                  icon={<Maximize2 />}
                  onClick={() => {
                    setNativePoppedOut(true);
                    nativeMountedRef.current = false;
                    postDesktopShellMessage({ type: "open_codex_edit", action: "open_codex_edit", mode: "window" });
                  }}
                >
                  独立大窗
                </Button>
              )}
              <Button size="sm" icon={<Clapperboard />} onClick={handleLaunchWeftCut}>
                专业桌面版 (WeftCut)
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<Scissors />}
                onClick={() => {
                  userToggledModeRef.current = true;
                  hideNativeCodexOverlay();
                  setEngineMode("builtin");
                }}
              >
                切换内置工作台
              </Button>
            </div>
          </div>

          <div ref={nativeStageRef} className={s.nativeStage}>
            {nativePoppedOut ? (
              <Card className={s.nativePlaceholder} padding="lg">
                <div className="hh-col hh-gap-3" style={{ alignItems: "center" }}>
                  <ExternalLink size={26} />
                  <strong>花花剪辑 · AI 剪辑引擎已在独立大窗中运行</strong>
                  <span className="hh-small hh-muted">
                    本地流媒体与 AI 对话剪辑会话保持热运行，可随时停靠回工作台或按 Ctrl+Shift+E 唤起置顶指令浮窗。
                  </span>
                  <div className="hh-row hh-gap-2">
                    <Button variant="primary" onClick={() => setNativePoppedOut(false)}>
                      停靠回工作台
                    </Button>
                    <Button
                      onClick={() => {
                        userToggledModeRef.current = true;
                        setEngineMode("builtin");
                      }}
                    >
                      切换到内置剪辑工作台
                    </Button>
                  </div>
                </div>
              </Card>
            ) : nativeBlocked ? (
              <Card className={s.nativePlaceholder} padding="lg">
                <div className="hh-col hh-gap-2" style={{ alignItems: "center" }}>
                  <Layers size={24} />
                  <strong>原版引擎视口已临时让位给前景弹层</strong>
                  <span className="hh-small hh-muted">关闭当前弹窗或返回本窗口后将自动恢复停靠，剪辑进度不会丢失。</span>
                </div>
              </Card>
            ) : (
              <div className={s.nativeHostingHint}>
                <CheckCircle2 size={18} />
                <span>正在与桌面宿主同步原版花花剪辑三栏 + 7 轨视口…</span>
              </div>
            )}
          </div>
        </div>
        {m27StyleDialog}
      </Page>
    );
  }

  // =========================================================================
  // Mode B: Unified Built-in Real-Video NLE Studio (Huahua Edit + AI Cut)
  // =========================================================================
  if (bootLoading && !activeProject) {
    return (
      <Page width="flush">
        <div className={s.empty}>
          <div style={{ width: 360, maxWidth: "90%" }}>
            <LoadingBlock rows={5} label="加载花花剪辑工程" />
          </div>
        </div>
      </Page>
    );
  }

  if (bootError && !activeProject) {
    return (
      <Page width="flush">
        <div className={s.empty}>
          <div style={{ width: 460, maxWidth: "92%" }}>
            <ErrorState error={bootError} onRetry={reloadAll} />
          </div>
        </div>
      </Page>
    );
  }

  const newProjectDialog = (
    <Dialog
      open={newDlgOpen}
      onClose={() => setNewDlgOpen(false)}
      title="新建帧精确多画幅剪辑工程"
      icon={<FolderPlus />}
      size="md"
      footer={
        <>
          <Button onClick={() => setNewDlgOpen(false)}>取消</Button>
          <Button variant="primary" loading={task.isBusy("create")} onClick={createProject}>
            立即创建
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-3">
        <Field label="工程名称" hint="1~64 字" required>
          <Input value={newName} onChange={(e) => setNewName(e.target.value)} maxLength={64} />
        </Field>
        <FormGrid cols={3}>
          <Field label="画幅比例">
            <Select
              value={newRatio}
              onChange={(e) => {
                const v = e.target.value;
                setNewRatio(v);
                if (v !== "custom") {
                  const d = resolveCanvasDimensions(v);
                  setNewCustomW(String(d.width));
                  setNewCustomH(String(d.height));
                }
              }}
              options={RATIO_DETAIL_OPTIONS}
            />
          </Field>
          <Field label="基准帧率">
            <Select value={newFps} onChange={(e) => setNewFps(e.target.value)} options={FPS_OPTIONS} />
          </Field>
          <Field label="字幕语言">
            <Select value={newLang} onChange={(e) => setNewLang(e.target.value)} options={LANG_OPTIONS} />
          </Field>
        </FormGrid>
        {newRatio === "custom" && (
          <FormGrid cols={2}>
            <Field label="自定义宽度 (px，偶数 240~7680)">
              <Input type="number" min={240} max={7680} step={2} mono value={newCustomW} onChange={(e) => setNewCustomW(e.target.value)} />
            </Field>
            <Field label="自定义高度 (px，偶数 240~7680)">
              <Input type="number" min={240} max={7680} step={2} mono value={newCustomH} onChange={(e) => setNewCustomH(e.target.value)} />
            </Field>
          </FormGrid>
        )}
        <Checkbox label="启用 2K 分辨率画布" checked={new2k} onChange={setNew2k} />
        <Checkbox label="预置示例分镜结构（创建后可随时导入真实视频）" checked={newSeed} onChange={setNewSeed} />
      </div>
    </Dialog>
  );

  if (!activeProject || !tl) {
    return (
      <Page width="flush">
        <div className={s.root} style={{ gridTemplateRows: "minmax(0, 1fr)" }}>
          <div className={s.empty}>
            <EmptyState
              cat
              title="花花剪辑 · AI 剪辑工作台"
              description="新建一个多画幅剪辑工程后即可导入本地视频/音频，实时播放预览、多轨精剪与 AI 对话剪辑。"
              action={
                <Button variant="primary" icon={<FolderPlus />} onClick={() => setNewDlgOpen(true)}>
                  新建多画幅工程
                </Button>
              }
            />
          </div>
        </div>
        {newProjectDialog}
      </Page>
    );
  }

  const showZh = tl.language === "zh" || tl.language === "both";
  const showEn = tl.language === "en" || tl.language === "both";

  return (
    <Page width="flush">
      {/* Hidden native OS file picker for real video & audio import */}
      <input
        ref={fileInputRef}
        type="file"
        multiple
        style={{ display: "none" }}
        onChange={(e) => handleLocalFilesSelected(e.target.files)}
      />

      <div className={s.root} ref={rootRef}>
        {/* -------------------------------------------------------- Top Toolbar */}
        <div className={s.toolbar}>
          <span className={s.brandTitle}>
            <Scissors size={13} />
            <span>{initialMode === "codex" ? "花花剪辑 · AI 剪辑工作台" : "花花剪辑"}</span>
          </span>
          <Select
            size="sm"
            className={s.projectSelect}
            value={activeProject.id}
            onChange={(e) => switchProject(e.target.value)}
            options={projects.map((p) => ({
              value: p.id,
              label: `${p.timeline.name} (${p.timeline.ratio} · Rev#${p.timeline.revision})`,
            }))}
          />
          <Button size="sm" icon={<FolderPlus />} onClick={() => setNewDlgOpen(true)}>
            <span className={s.btnText}>新建</span>
          </Button>
          <Button
            size="sm"
            variant="soft"
            icon={<Upload />}
            loading={task.isBusy("import-files")}
            onClick={() => triggerLocalFileImport(null)}
          >
            <span className={s.btnText}>导入视频/音频</span>
          </Button>
          <div className={s.badges}>
            <Badge tone="accent">
              {styleConfig.aspectRatio} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
            </Badge>
            <Badge>{fpsLabelOf(tl)}</Badge>
            <Badge>Rev #{tl.revision}</Badge>
          </div>
          <span className={s.spacer} />
          <IconButton
            size="sm"
            label="撤销 (Ctrl+Z)"
            disabled={!tl.canUndo || task.busy}
            onClick={() => runHuahuaOp({ op: "undo" }, "撤销", "已撤销上一步操作")}
          >
            <Undo2 />
          </IconButton>
          <span className={s.undoCount}>{tl.undoDepth || 0}</span>
          <IconButton
            size="sm"
            label="重做 (Ctrl+Y)"
            disabled={!tl.canRedo || task.busy}
            onClick={() => runHuahuaOp({ op: "redo" }, "重做", "已重做操作")}
          >
            <Redo2 />
          </IconButton>
          <span className={s.undoCount}>{tl.redoDepth || 0}</span>
          <span className={s.sep} />
          <Button size="sm" variant="soft" icon={<Palette />} onClick={() => setStyleStudioOpen(true)}>
            <span className={s.btnText}>画幅与双行字幕</span>
          </Button>
          <Button
            size="sm"
            variant="soft"
            icon={<Video />}
            loading={task.isBusy("render-mp4")}
            onClick={handleRenderMP4}
          >
            <span className={s.btnText}>导出 MP4</span>
          </Button>
          <Button
            size="sm"
            variant="primary"
            icon={<Download />}
            loading={task.isBusy("register-jy") || task.isBusy("export")}
            onClick={openJianyingRegisterDialog}
          >
            <span className={s.btnText}>导出并登记剪映 6.0.1</span>
          </Button>
          <Tooltip content="一键启动原版专业桌面非编 WeftCut.exe">
            <Button size="sm" icon={<Clapperboard />} onClick={handleLaunchWeftCut}>
              <span className={s.btnText}>专业桌面版</span>
            </Button>
          </Tooltip>
          {inShell && (
            <Tooltip content={nativeEngineAvailable ? "切换至原版三栏 + 7 轨花花剪辑实时引擎" : "尝试连接本机原版花花剪辑实时引擎"}>
              <Button
                size="sm"
                variant={nativeEngineAvailable ? "soft" : "ghost"}
                icon={<Sparkles />}
                onClick={() => {
                  userToggledModeRef.current = true;
                  setPlaying(false);
                  setEngineMode("native");
                }}
              >
                <span className={s.btnText}>原版引擎</span>
              </Button>
            </Tooltip>
          )}
          <Button
            size="sm"
            variant={inspectorOpen && inspectorTab === "codex" ? "primary" : "ghost"}
            icon={<Sparkles />}
            onClick={() => {
              if (inspectorOpen && inspectorTab === "codex") {
                setInspectorTab("clip");
              } else {
                setInspectorOpen(true);
                setInspectorTab("codex");
              }
            }}
          >
            <span className={s.btnText}>AI 剪辑助手</span>
          </Button>
          <IconButton
            size="sm"
            label={inspectorOpen ? "收起右侧面板" : "展开右侧面板"}
            active={inspectorOpen}
            onClick={() => setInspectorOpen((v) => !v)}
          >
            {inspectorOpen ? <PanelRightClose /> : <PanelRightOpen />}
          </IconButton>
        </div>

        {/* -------------------------------------------------------- Middle: Real <video> Monitor + Switchable Inspector / Codex Stream */}
        <div
          className={clsx(
            s.main,
            !inspectorOpen && s.mainNoInspector,
            inspectorOpen && inspectorTab === "codex" && s.mainCodex
          )}
        >
          <div className={s.monitor}>
            <div className={s.stage}>
              <div
                ref={monitorFrameRef}
                className={s.frame}
                style={
                  {
                    ["--ar" as any]: ratioToAspect(styleConfig.aspectRatio, styleConfig.canvasWidth, styleConfig.canvasHeight),
                  } as CSSProperties
                }
              >
                {activeVideoAsset && activeVideoSrc ? (
                  <>
                    <video
                      ref={videoRef}
                      key={activeVideoSrc}
                      className={s.monitorVideo}
                      src={activeVideoSrc}
                      playsInline
                      preload="auto"
                      onLoadedMetadata={(e) => {
                        setVideoLoadingCompat(false);
                        if (!activeVideoAtPlayhead) return;
                        const speed = activeVideoAtPlayhead.speed && activeVideoAtPlayhead.speed > 0 ? activeVideoAtPlayhead.speed : 1;
                        const srcInSec = activeVideoAtPlayhead.sourceIn ? rationalToUs(activeVideoAtPlayhead.sourceIn) / 1000000 : 0;
                        const target = Math.max(0, srcInSec + ((playheadUs - rationalToUs(activeVideoAtPlayhead.timelineIn)) / 1000000) * speed);
                        try {
                          e.currentTarget.currentTime = target;
                        } catch {
                          /* ignore */
                        }
                        if (playing) e.currentTarget.play().catch(() => undefined);
                      }}
                      onError={() => {
                        if (activeVideoAsset && !compatAssetIds[activeVideoAsset.id]) {
                          setVideoLoadingCompat(true);
                          setCompatAssetIds((prev) => ({ ...prev, [activeVideoAsset.id]: true }));
                        }
                      }}
                    />
                    {videoLoadingCompat && (
                      <div className={s.compatBadge}>正在转为浏览器兼容 H.264 预览流…</div>
                    )}
                  </>
                ) : (
                  <div className={s.emptyStageCard}>
                    <Film size={20} style={{ opacity: 0.72, flexShrink: 0 }} />
                    <div className={s.emptyStageTitle}>
                      {activeVideoAtPlayhead ? `片段「${activeVideoAtPlayhead.name}」尚未绑定本地实拍视频` : "当前播放头处无实拍视频"}
                    </div>
                    <div className={s.emptyStageHint}>
                      导入任意本地 MP4 / MOV / MKV 视频即可在监视器实时播放音画、叠加拖拽 M27 双行字幕，并导出真实 MP4 成片。
                    </div>
                    <div className={s.emptyStageActions}>
                      <Button size="sm" variant="primary" icon={<Upload />} onClick={() => triggerLocalFileImport(null)}>
                        导入本地视频
                      </Button>
                      <Button size="sm" variant="soft" loading={task.isBusy("seed-demo")} onClick={handleSeedDemoMedia}>
                        一键生成实拍样片
                      </Button>
                    </div>
                  </div>
                )}

                <div className={s.safe} />
                <div className={s.hud}>
                  <span>
                    {styleConfig.aspectRatio} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
                  </span>
                  <span>
                    {fmtTimecode(playheadUs, fps)} · F{playheadFrame}
                  </span>
                </div>

                {/* M27 Independent Draggable Dual-Line Subtitles over real <video> (hidden on empty placeholder card) */}
                {Boolean(activeVideoAsset && activeVideoSrc) && activeCaptionAtPlayhead && showZh && activeCaptionAtPlayhead.text && (
                  <div
                    className={s.captionLine}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line1,
                      monitorBox.w,
                      monitorBox.h,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title={`第一行字幕 (Y: ${styleConfig.line1.posY.toFixed(2)}) · 上下拖动可独立调整高度`}
                    onMouseDown={(e) => startMonitorCaptionDrag("line1", e)}
                  >
                    {activeCaptionAtPlayhead.text}
                  </div>
                )}
                {Boolean(activeVideoAsset && activeVideoSrc) && activeCaptionAtPlayhead && showEn && activeCaptionAtPlayhead.textEn && (
                  <div
                    className={s.captionLine}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line2,
                      monitorBox.w,
                      monitorBox.h,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title={`第二行字幕 (Y: ${styleConfig.line2.posY.toFixed(2)}) · 上下拖动可独立调整高度`}
                    onMouseDown={(e) => startMonitorCaptionDrag("line2", e)}
                  >
                    {activeCaptionAtPlayhead.textEn}
                  </div>
                )}
              </div>
            </div>

            <div className={s.transport}>
              <span className={s.tc}>{fmtTimecode(playheadUs, fps)}</span>
              <div className={s.transportBtns}>
                <IconButton
                  size="sm"
                  label="回到开头"
                  onClick={() => {
                    setPlaying(false);
                    setPlayheadUs(0);
                  }}
                >
                  <SkipBack />
                </IconButton>
                <IconButton
                  size="sm"
                  label="上一帧 (←)"
                  onClick={() => {
                    setPlaying(false);
                    const stepUs = Math.round(1000000 / Math.max(1, fps));
                    setPlayheadUs((p) => Math.max(0, p - stepUs));
                  }}
                >
                  <ChevronLeft />
                </IconButton>
                <IconButton
                  size="sm"
                  className={s.playBtn}
                  label={playing ? "暂停 (Space)" : "播放真视频与原声 (Space)"}
                  onClick={() =>
                    setPlaying((p) => {
                      if (!p && playheadUs >= totalUs) setPlayheadUs(0);
                      return !p;
                    })
                  }
                >
                  {playing ? <Pause /> : <Play />}
                </IconButton>
                <IconButton
                  size="sm"
                  label="下一帧 (→)"
                  onClick={() => {
                    setPlaying(false);
                    const stepUs = Math.round(1000000 / Math.max(1, fps));
                    setPlayheadUs((p) => Math.min(totalUs, p + stepUs));
                  }}
                >
                  <ChevronRight />
                </IconButton>
                <IconButton
                  size="sm"
                  label="跳到结尾"
                  onClick={() => {
                    setPlaying(false);
                    setPlayheadUs(totalUs);
                  }}
                >
                  <SkipForward />
                </IconButton>
                <div className={s.volumeGroup}>
                  <IconButton size="sm" label={muted ? "取消静音" : "静音"} onClick={() => setMuted((m) => !m)}>
                    {muted ? <VolumeX /> : <Volume2 />}
                  </IconButton>
                  <input
                    type="range"
                    className={s.volumeSlider}
                    min={0}
                    max={1}
                    step={0.05}
                    value={muted ? 0 : volume}
                    onChange={(e) => {
                      const v = Number(e.target.value);
                      setVolume(v);
                      if (v > 0 && muted) setMuted(false);
                    }}
                  />
                </div>
              </div>
              <span className={s.tcTotal}>{fmtTimecode(totalUs, fps)}</span>
            </div>
          </div>

          {inspectorOpen && (
            <aside className={s.inspector}>
              <Tabs
                className={s.inspectorTabs}
                value={inspectorTab}
                onChange={setInspectorTab}
                items={[
                  { value: "codex", label: "AI 剪辑", icon: <Sparkles size={13} /> },
                  { value: "clip", label: "片段", icon: <Scissors size={13} /> },
                  { value: "caption", label: "字幕", icon: <Subtitles size={13} /> },
                  { value: "project", label: "工程", icon: <SlidersHorizontal size={13} /> },
                ]}
              />

              <div className={s.inspectorBody}>
                {/* ------------------------------------------------ Tab 1: AI Editing Live MCP Stream */}
                {inspectorTab === "codex" && (
                  <>
                    <div className={s.codexStatusCard}>
                      <div className={s.codexStatusRow}>
                        <div className="hh-row hh-gap-1">
                          <Activity size={14} />
                          <strong className="hh-small">AI 剪辑引擎直连状态</strong>
                        </div>
                        <Badge tone={codexAuthState === "ready" ? "success" : codexAuthState === "signed_out" ? "warning" : "info"}>
                          {codexAuthState === "ready"
                            ? "CLI 已登录就绪"
                            : codexAuthState === "signed_out"
                              ? "CLI 未登录"
                              : codexStatus
                                ? DRIVER_LABEL[codexStatus.activeDriver] || codexStatus.activeDriver
                                : "探测中…"}
                        </Badge>
                      </div>
                      <div className="hh-xs hh-muted">
                        {codexStatus?.diagnosticMessage || "正在扫描本机 AI 剪辑 CLI / MCP 13 工具与云端 API…"}
                      </div>
                      <div className="hh-row hh-gap-1" style={{ flexWrap: "wrap" }}>
                        <Button size="sm" variant="ghost" icon={<RefreshCw />} loading={probingStatus} onClick={() => probeCodexStatus({ probeApi: true })}>
                          探测
                        </Button>
                        {(codexAuthState === "signed_out" || codexStatus?.cliDetected) && (
                          <Button size="sm" variant="soft" icon={<LogIn />} loading={loggingInCodex} onClick={handleTriggerCodexLogin}>
                            登录 CLI 引擎
                          </Button>
                        )}
                        {inShell && (
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<MessageSquare />}
                            onClick={() => postDesktopShellMessage({ type: "float_codex_edit", action: "float_codex_edit" })}
                          >
                            浮窗
                          </Button>
                        )}
                        <Button size="sm" variant="ghost" icon={<Settings2 />} onClick={() => setShowBridgeConfig((v) => !v)}>
                          {showBridgeConfig ? "收起配置" : "驱动配置"}
                        </Button>
                      </div>
                    </div>

                    {showBridgeConfig && (
                      <Card variant="inset">
                        <div className="hh-col hh-gap-2">
                          <Field label="执行驱动模式">
                            <Select size="sm" value={driverMode} onChange={(e) => setDriverMode(e.target.value as CodexDriverMode)} options={DRIVER_MODE_OPTIONS} />
                          </Field>
                          <Field label="自定义本地 CLI 路径（留空自动探测）">
                            <Input size="sm" value={cliPath} onChange={(e) => setCliPath(e.target.value)} placeholder="如 C:\...\codex.exe" />
                          </Field>
                          <FormGrid cols={2}>
                            <Field label="云端提供商">
                              <Select size="sm" value={apiProvider} onChange={(e) => setApiProvider(e.target.value)} options={PROVIDER_OPTIONS} />
                            </Field>
                            <Field label="模型">
                              <Input size="sm" value={apiModel} onChange={(e) => setApiModel(e.target.value)} placeholder="gpt-4o-mini / deepseek-chat" />
                            </Field>
                          </FormGrid>
                          <Field label="Base URL">
                            <Input size="sm" value={apiBaseUrl} onChange={(e) => setApiBaseUrl(e.target.value)} placeholder="https://api.openai.com/v1" />
                          </Field>
                          <Field label="API Key">
                            <PasswordInput size="sm" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="sk-..." />
                          </Field>
                          <Switch label="BYOK 零扣分模式" checked={useByok} onChange={setUseByok} />
                          <Switch label="仅预览规划（不改时间线）" checked={dryRun} onChange={setDryRun} />
                        </div>
                      </Card>
                    )}

                    <Field label="自然语言剪辑指令（直连 13 项 MCP 剪辑工具）">
                      <Textarea
                        rows={3}
                        value={codexPrompt}
                        onChange={(e) => setCodexPrompt(e.target.value)}
                        placeholder="例：裁掉超过0.5秒的静音保护60ms人声，然后切换9:16竖屏并添加0.5秒叠化转场"
                        onKeyDown={(e) => {
                          if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                            e.preventDefault();
                            runCodexStreamOrExecute(codexPrompt);
                          }
                        }}
                      />
                    </Field>

                    <div className="hh-row hh-gap-1">
                      <Button
                        size="sm"
                        variant="primary"
                        className="hh-grow"
                        icon={<Send />}
                        loading={codexStreaming}
                        onClick={() => runCodexStreamOrExecute(codexPrompt)}
                      >
                        {dryRun ? "预览动作规划" : "发送剪辑指令"}
                      </Button>
                      {codexStreaming ? (
                        <Button size="sm" variant="danger-ghost" icon={<Square />} onClick={() => handleCancelCodexRun(false)}>
                          中止
                        </Button>
                      ) : (
                        <Tooltip content="一键回滚至本次 AI 剪辑修改前的时间线快照">
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<RotateCcw />}
                            disabled={!tl.canUndo && !activeRunId}
                            onClick={() => handleCancelCodexRun(true)}
                          >
                            撤销改前
                          </Button>
                        </Tooltip>
                      )}
                    </div>

                    <div className={s.codexChipRow}>
                      {QUICK_CODEX_CHIPS.map((chip) => (
                        <button
                          key={chip}
                          type="button"
                          className={s.codexChip}
                          disabled={codexStreaming}
                          onClick={() => runCodexStreamOrExecute(chip)}
                        >
                          {chip}
                        </button>
                      ))}
                    </div>

                    {(liveEvents.length > 0 || shownRecord) && (
                      <>
                        <Divider label="MCP 工具执行流与实时 Diff" />
                        {liveEvents.length > 0 && (
                          <div className={s.codexStreamList}>
                            {liveEvents.map((ev, idx) => (
                              <div
                                key={`${ev.seq}-${idx}`}
                                className={clsx(
                                  s.codexEvent,
                                  ev.kind === "warning" && s.codexEventWarn,
                                  ev.kind === "error" && s.codexEventErr,
                                  ev.kind === "done" && s.codexEventDone
                                )}
                              >
                                <span className="hh-strong">{ev.text}</span>
                              </div>
                            ))}
                          </div>
                        )}
                        {shownRecord && (
                          <div className={s.codexDiffBox}>
                            <div className="hh-row hh-between hh-xs">
                              <strong>{DRIVER_LABEL[shownRecord.activeDriver || ""] || shownRecord.activeDriver || "执行记录"}</strong>
                              <span className="hh-mono hh-muted">{shownRecord.latencyMs || 0}ms</span>
                            </div>
                            <div className="hh-small" style={{ marginTop: 4 }}>
                              {shownRecord.replyText || shownRecord.summary}
                            </div>
                            {shownRecord.appliedDiff && (
                              <div className="hh-xs hh-mono hh-muted" style={{ marginTop: 4 }}>
                                {shownRecord.appliedDiff.summaryText}
                              </div>
                            )}
                          </div>
                        )}
                      </>
                    )}

                    <Divider label="镜头优选与连戏复核" />
                    <Button size="sm" variant="ghost" icon={<GitCompareArrows />} onClick={() => setShowReviewTools((v) => !v)}>
                      {showReviewTools ? "收起镜头优选与复核工具" : `展开镜头优选 / 复核标记 (${(tl.shotReviews || []).length})`}
                    </Button>
                    {showReviewTools && (
                      <Card variant="inset">
                        <div className="hh-col hh-gap-2">
                          <FormGrid cols={2}>
                            <Field label="候选镜头 A">
                              <Select
                                size="sm"
                                value={dupFirstId}
                                onChange={(e) => setDupFirstId(e.target.value)}
                                options={videoClips.map((c) => ({ value: c.id, label: c.name }))}
                              />
                            </Field>
                            <Field label="候选镜头 B">
                              <Select
                                size="sm"
                                value={dupAltId}
                                onChange={(e) => setDupAltId(e.target.value)}
                                options={videoClips.map((c) => ({ value: c.id, label: c.name }))}
                              />
                            </Field>
                          </FormGrid>
                          <Segmented
                            value={dupKeep}
                            onChange={(v) => setDupKeep(v as "first" | "alt")}
                            items={[
                              { value: "first", label: "保留候选 A" },
                              { value: "alt", label: "保留候选 B" },
                            ]}
                          />
                          <Input size="sm" value={dupEvidence} onChange={(e) => setDupEvidence(e.target.value)} placeholder="填写 12 字以上声画取舍依据" />
                          <Button size="sm" variant="soft" disabled={videoClips.length < 2} onClick={handleResolveDuplicate}>
                            执行重复候选优选
                          </Button>
                          <Divider />
                          <FormGrid cols={2}>
                            <Field label="复核类型">
                              <Select
                                size="sm"
                                value={srKind}
                                onChange={(e) => setSrKind(e.target.value)}
                                options={[
                                  { value: "continuity", label: "连戏复核" },
                                  { value: "visual", label: "画面瑕疵" },
                                  { value: "cut", label: "待确认切点" },
                                ]}
                              />
                            </Field>
                            <Field label="帧位置">
                              <Input size="sm" type="number" min={0} value={srAtFrames} onChange={(e) => setSrAtFrames(e.target.value)} />
                            </Field>
                          </FormGrid>
                          <div className={s.inlineField}>
                            <Input size="sm" value={srText} onChange={(e) => setSrText(e.target.value)} placeholder="复核说明…" />
                            <Button size="sm" icon={<Flag />} onClick={handleAddShotReview}>
                              打标
                            </Button>
                          </div>
                        </div>
                      </Card>
                    )}
                  </>
                )}

                {/* ------------------------------------------------ Tab 2: Clip Inspector */}
                {inspectorTab === "clip" && (
                  <>
                    {selected ? (
                      <>
                        <div className={s.clipHead}>
                          <Badge tone="accent">{trackLabel(selected.track)}</Badge>
                          <span className={clsx(s.clipName, "hh-ellipsis")}>{clipDisplayLabel(selected)}</span>
                        </div>
                        <KeyValue
                          items={[
                            ["片段 ID", <code className="hh-mono">{selected.id}</code>],
                            [
                              "音画编组",
                              selected.linkGroupId ? (
                                <Badge tone="success" icon={<Link2 />}>
                                  {selected.linkGroupId}
                                </Badge>
                              ) : (
                                <Badge tone="warning" icon={<Unlink />}>
                                  已解绑独立
                                </Badge>
                              ),
                            ],
                            [
                              "入点 / 帧长",
                              <span className="hh-mono">
                                F{rationalToFrames(selected.timelineIn, tl)} · {rationalToFrames(selected.duration, tl)} 帧 ({fmtUsToSec(rationalToUs(selected.duration))})
                              </span>,
                            ],
                          ]}
                        />

                        <Divider label="波纹裁剪" />
                        <Field label="目标新帧长" hint="开启对白保护时，若切掉台词超 60ms 将自动拦截">
                          <div className={s.inlineField}>
                            <Input size="sm" type="number" min={1} value={trimFrames} onChange={(e) => setTrimFrames(e.target.value)} />
                            <Button
                              size="sm"
                              variant="soft"
                              icon={<Scissors />}
                              loading={task.isBusy("op:trim")}
                              onClick={() =>
                                runHuahuaOp(
                                  { op: "trim", clipId: selected.id, durationFrames: Math.max(1, Number(trimFrames || 30)), force: false },
                                  "波纹裁剪",
                                  "波纹裁剪完成"
                                )
                              }
                            >
                              裁剪
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() =>
                                runHuahuaOp(
                                  { op: "trim", clipId: selected.id, durationFrames: Math.max(1, Number(trimFrames || 30)), force: true },
                                  "强制波纹裁剪",
                                  "已强制波纹裁剪"
                                )
                              }
                            >
                              强制
                            </Button>
                          </div>
                        </Field>

                        <Divider label="帧精确拆分" />
                        <Field label="片内帧偏移" hint="同组音画与字幕将同步分割">
                          <div className={s.inlineField}>
                            <Input size="sm" type="number" min={1} value={splitOffset} onChange={(e) => setSplitOffset(e.target.value)} />
                            <Button size="sm" variant="ghost" onClick={setSplitAtPlayhead}>
                              取播放头
                            </Button>
                            <Button
                              size="sm"
                              icon={<SplitSquareHorizontal />}
                              loading={task.isBusy("op:split")}
                              onClick={() =>
                                runHuahuaOp(
                                  { op: "split", clipId: selected.id, splitOffsetFrames: Math.max(1, Number(splitOffset || 15)) },
                                  "帧精确拆分",
                                  "片段已帧精确拆分"
                                )
                              }
                            >
                              拆分
                            </Button>
                          </div>
                        </Field>

                        <Divider label="快捷编辑" />
                        <div className={s.btnGrid}>
                          {selected.track === "video" && (
                            <>
                              <Button
                                size="sm"
                                disabled={selectedVidIdx <= 0 || task.busy}
                                icon={<ChevronLeft />}
                                onClick={() =>
                                  runHuahuaOp({ op: "reorder", clipId: selected.id, targetIndex: selectedVidIdx - 1 }, "前移分镜", "已前移一镜")
                                }
                              >
                                前移一镜
                              </Button>
                              <Button
                                size="sm"
                                disabled={selectedVidIdx < 0 || selectedVidIdx >= videoClips.length - 1 || task.busy}
                                iconRight={<ChevronRight />}
                                onClick={() =>
                                  runHuahuaOp({ op: "reorder", clipId: selected.id, targetIndex: selectedVidIdx + 1 }, "后移分镜", "已后移一镜")
                                }
                              >
                                后移一镜
                              </Button>
                            </>
                          )}
                          <Button
                            size="sm"
                            icon={selected.linkGroupId ? <Unlink /> : <Link2 />}
                            onClick={() => toggleLink(selected.id, !Boolean(selected.linkGroupId))}
                          >
                            {selected.linkGroupId ? "解绑音画组" : "重绑音画组"}
                          </Button>
                          <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={() => handleDeleteClip(false)}>
                            波纹删除
                          </Button>
                        </div>
                      </>
                    ) : (
                      <EmptyState compact title="未选中片段" description="在下方时间线点击任意片段查看属性" />
                    )}

                    {lastExportDraft && (
                      <Alert tone="success" title="剪映 6.0.1 草稿导出就绪">
                        <div className="hh-xs hh-mono" style={{ wordBreak: "break-all" }}>
                          {lastExportDraft.draftDir}
                        </div>
                        <div className="hh-xs hh-muted" style={{ marginTop: 4 }}>
                          {fmtUsToSec(lastExportDraft.durationUs)} · 视频 {lastExportDraft.videoSegments} / 音频 {lastExportDraft.audioSegments} / 字幕 {lastExportDraft.textSegments}
                        </div>
                      </Alert>
                    )}
                  </>
                )}

                {/* ------------------------------------------------ Tab 3: Subtitle + M27 Dual-Line Quick Heights */}
                {inspectorTab === "caption" && (
                  <>
                    <Field label="中文字幕" hint="开启去标点后，如 3.14 自动转写为「3点14」">
                      <Input size="sm" value={capZh} onChange={(e) => setCapZh(e.target.value)} placeholder="输入中文字幕内容" />
                    </Field>
                    <Field label="英文字幕" hint="如 3.14 自动转写为「3 point 14」">
                      <Input size="sm" value={capEn} onChange={(e) => setCapEn(e.target.value)} placeholder="输入英文字幕内容" />
                    </Field>
                    <FormGrid cols={2}>
                      <Field label="入点帧">
                        <Input size="sm" type="number" min={0} value={capStart} onChange={(e) => setCapStart(e.target.value)} />
                      </Field>
                      <Field label="持续帧数">
                        <Input size="sm" type="number" min={1} value={capDur} onChange={(e) => setCapDur(e.target.value)} />
                      </Field>
                    </FormGrid>
                    <div className="hh-row hh-gap-1">
                      {selected && (selected.track === "caption" || selected.track === "caption_en") ? (
                        <>
                          <Button size="sm" variant="soft" className="hh-grow" icon={<Save />} loading={task.isBusy("op:upsert_caption")} onClick={() => handleSaveCaption(false)}>
                            更新选中字幕
                          </Button>
                          <Button size="sm" icon={<Plus />} onClick={() => handleSaveCaption(true)}>
                            新增独立
                          </Button>
                        </>
                      ) : (
                        <Button size="sm" variant="soft" block icon={<Plus />} loading={task.isBusy("op:upsert_caption")} onClick={() => handleSaveCaption(true)}>
                          新增独立双语字幕
                        </Button>
                      )}
                    </div>

                    <Divider label="M27 双行独立高度快调" />
                    <Card variant="inset">
                      <div className="hh-col hh-gap-2">
                        <div className="hh-row hh-between hh-xs">
                          <span className="hh-strong">第一行 (Line 1)</span>
                          <span className="hh-mono hh-muted">
                            {styleConfig.line1.fontFamily} · {styleConfig.line1.fontSize}pt · Y {styleConfig.line1.posY.toFixed(2)}
                          </span>
                        </div>
                        <input
                          type="range"
                          min={-1}
                          max={1}
                          step={0.01}
                          style={{ width: "100%", accentColor: "var(--accent)" }}
                          value={styleConfig.line1.posY}
                          onChange={(e) =>
                            setStyleConfig({
                              ...styleConfig,
                              line1: { ...styleConfig.line1, posY: Math.round(Number(e.target.value) * 100) / 100 },
                            })
                          }
                        />
                        <div className="hh-row hh-between hh-xs">
                          <span className="hh-strong">第二行 (Line 2)</span>
                          <span className="hh-mono hh-muted">
                            {styleConfig.line2.fontFamily} · {styleConfig.line2.fontSize}pt · Y {styleConfig.line2.posY.toFixed(2)}
                          </span>
                        </div>
                        <input
                          type="range"
                          min={-1}
                          max={1}
                          step={0.01}
                          style={{ width: "100%", accentColor: "var(--accent)" }}
                          value={styleConfig.line2.posY}
                          onChange={(e) =>
                            setStyleConfig({
                              ...styleConfig,
                              line2: { ...styleConfig.line2, posY: Math.round(Number(e.target.value) * 100) / 100 },
                            })
                          }
                        />
                        <div className="hh-row hh-gap-1" style={{ marginTop: 4 }}>
                          <Button size="sm" variant="primary" className="hh-grow" icon={<Palette />} onClick={() => setStyleStudioOpen(true)}>
                            打开完整 M27 样式工作室
                          </Button>
                          <Button size="sm" variant="soft" icon={<Save />} onClick={() => saveStyleToProject(styleConfig)}>
                            保存
                          </Button>
                        </div>
                      </div>
                    </Card>
                  </>
                )}

                {/* ------------------------------------------------ Tab 4: Project Canvas & Real Media Library */}
                {inspectorTab === "project" && (
                  <>
                    <FormGrid cols={2}>
                      <Field label="自由画幅比例 (M27)">
                        <Select
                          size="sm"
                          value={styleConfig.aspectRatio}
                          options={RATIO_OPTIONS}
                          onChange={(e) => {
                            const nextR = e.target.value;
                            const dims =
                              nextR === "custom"
                                ? resolveCanvasDimensions("custom", Number(customWField || styleConfig.canvasWidth), Number(customHField || styleConfig.canvasHeight))
                                : resolveCanvasDimensions(nextR);
                            saveStyleToProject({
                              ...styleConfig,
                              aspectRatio: dims.ratio,
                              canvasWidth: dims.width,
                              canvasHeight: dims.height,
                            });
                          }}
                        />
                      </Field>
                      <Field label="字幕模式">
                        <Select
                          size="sm"
                          value={tl.language}
                          options={LANG_OPTIONS}
                          onChange={(e) => runHuahuaOp({ op: "set_settings", language: e.target.value }, "更新字幕模式", "字幕显示模式已更新")}
                        />
                      </Field>
                    </FormGrid>
                    <FormGrid cols={2}>
                      <Field label="画布宽 (px)">
                        <Input
                          size="sm"
                          type="number"
                          min={240}
                          max={7680}
                          step={2}
                          mono
                          value={customWField}
                          onChange={(e) => setCustomWField(e.target.value)}
                          onBlur={() => {
                            const w = normalizeEvenDimension(Number(customWField), styleConfig.canvasWidth);
                            const h = normalizeEvenDimension(Number(customHField), styleConfig.canvasHeight);
                            saveStyleToProject({ ...styleConfig, aspectRatio: "custom", canvasWidth: w, canvasHeight: h });
                          }}
                        />
                      </Field>
                      <Field label="画布高 (px)">
                        <Input
                          size="sm"
                          type="number"
                          min={240}
                          max={7680}
                          step={2}
                          mono
                          value={customHField}
                          onChange={(e) => setCustomHField(e.target.value)}
                          onBlur={() => {
                            const w = normalizeEvenDimension(Number(customWField), styleConfig.canvasWidth);
                            const h = normalizeEvenDimension(Number(customHField), styleConfig.canvasHeight);
                            saveStyleToProject({ ...styleConfig, aspectRatio: "custom", canvasWidth: w, canvasHeight: h });
                          }}
                        />
                      </Field>
                    </FormGrid>
                    <Switch
                      label="2K 超清画布"
                      checked={Boolean(tl.quality2k)}
                      onChange={(checked) => runHuahuaOp({ op: "set_settings", ratio: tl.ratio, quality2k: checked }, "切换画布分辨率", checked ? "已启用 2K 超清画布" : "已切换为 1080P 画布")}
                    />
                    <Switch
                      label="去标点及小数点转「点/point」"
                      checked={Boolean(tl.stripPunctuation)}
                      onChange={(checked) => runHuahuaOp({ op: "set_settings", stripPunctuation: checked }, "更新字幕规范", "字幕规范配置已保存")}
                    />
                    <Switch
                      label="对白气口保护 (60ms)"
                      checked={Boolean(tl.protectDialogue)}
                      onChange={(checked) => runHuahuaOp({ op: "set_settings", protectDialogue: checked }, "切换对白保护", checked ? "已开启 60ms 对白气口保护" : "已关闭对白气口保护")}
                    />

                    <Divider label="真实素材库 (FFprobe)" />
                    <Button size="sm" variant="soft" block icon={<Upload />} onClick={() => triggerLocalFileImport(null)}>
                      打开系统文件管理器导入视频 / 音频
                    </Button>
                    <div className={s.inlineField}>
                      <SandboxPathInput
                        size="sm"
                        value={importPath}
                        onChange={setImportPath}
                        placeholder="沙箱相对路径如 media/第4章.mp4"
                        suggestions={["media/第4章.mp4"]}
                      />
                      <Button size="sm" loading={task.isBusy("import")} onClick={handleImportMediaByPath}>
                        路径入轨
                      </Button>
                    </div>
                    <div>
                      {assetsArr.length > 0 ? (
                        assetsArr.map((a) => (
                          <div key={a.id} className={s.assetItem}>
                            {a.kind === "audio" ? <Music /> : <Film />}
                            <span className="hh-ellipsis hh-strong">{a.name}</span>
                            <span className="hh-xs hh-subtle hh-mono" style={{ marginLeft: "auto", flexShrink: 0 }}>
                              {a.kind === "video" ? `${a.width || "-"}×${a.height || "-"} · ` : ""}
                              {Number(a.durationSec || 0).toFixed(2)}s
                            </span>
                          </div>
                        ))
                      ) : (
                        <div className="hh-xs hh-subtle">暂未导入真实素材，点击上方按钮从本地选择视频或音频</div>
                      )}
                    </div>
                  </>
                )}
              </div>
            </aside>
          )}
        </div>

        {/* -------------------------------------------------------- Bottom: Multi-Track Timeline w/ Real Thumbnails & 16kHz Waveforms */}
        <div className={s.timeline}>
          <div className={s.tlBar}>
            <Segmented
              value={tlView}
              onChange={setTlView}
              items={[
                { value: "tracks", label: "多轨时间线", icon: <Film size={13} /> },
                { value: "table", label: "5 轨核验表", icon: <List size={13} />, count: clips.length },
              ]}
            />
            <span className={s.sep} />
            <Button size="sm" variant="ghost" icon={<Upload />} onClick={() => triggerLocalFileImport(null)}>
              <span className={s.btnText}>导入视频</span>
            </Button>
            <Button size="sm" variant="ghost" icon={<Music />} onClick={() => handlePlaceRealAudioTrack("bgm")}>
              <span className={s.btnText}>铺设真实 BGM</span>
            </Button>
            <Button size="sm" variant="ghost" icon={<Volume2 />} onClick={() => handlePlaceRealAudioTrack("sfx")}>
              <span className={s.btnText}>插入真实音效</span>
            </Button>
            <span className={s.spacer} />
            <span className={s.tlMeta}>
              有理数时基 {tl.fpsNum}/{tl.fpsDen} · 总长 {fmtUsToSec(totalUs)} ({totalUs} μs)
            </span>
            {tlView === "tracks" && (
              <>
                <span className={s.sep} />
                <IconButton size="sm" label="缩小时间线" onClick={() => setPxPerSec((z) => Math.max(12, Math.round(z * 0.75)))}>
                  <ZoomOut />
                </IconButton>
                <span className={s.zoomVal}>{pxPerSec}px/s</span>
                <IconButton size="sm" label="放大时间线" onClick={() => setPxPerSec((z) => Math.min(320, Math.round(z * 1.33)))}>
                  <ZoomIn />
                </IconButton>
                <IconButton size="sm" label="适配全片宽度" onClick={fitZoom}>
                  <Maximize2 />
                </IconButton>
              </>
            )}
          </div>

          {tlView === "tracks" ? (
            <div ref={scrollerRef} className={s.scroller}>
              <div className={s.inner} style={{ width: LANE_HEAD_W + trackWidthPx }}>
                <div className={s.rulerRow}>
                  <div className={s.corner}>F{playheadFrame}</div>
                  <div className={s.ruler} onMouseDown={startScrub}>
                    {ticks.map((t) => (
                      <div key={t.sec} className={clsx(s.tick, t.major ? s.tickMajor : s.tickMinor)} style={{ left: t.sec * pxPerSec }}>
                        {t.major && <span className={s.tickLabel}>{fmtRulerLabel(t.sec, majorStep)}</span>}
                      </div>
                    ))}
                    {(tl.shotReviews || []).map((m) => {
                      const left = (rationalToUs(m.at) / 1000000) * pxPerSec;
                      return (
                        <Tooltip key={m.id} content={`[${m.kind}] ${m.text}${m.decision ? ` (${m.decision})` : " (待复核)"}`}>
                          <div className={clsx(s.marker, m.decision && s.markerDone)} style={{ left }} />
                        </Tooltip>
                      );
                    })}
                  </div>
                </div>

                {LANES.map((lane) => {
                  const lClips = clips.filter((c) => lane.match(c.track));
                  const Icon = lane.Icon;
                  return (
                    <div key={lane.kind} className={s.lane} style={{ ["--lane-c" as any]: lane.colorVar } as CSSProperties}>
                      <div className={s.laneHead}>
                        <Icon />
                        <span className="hh-ellipsis">{lane.label}</span>
                        <span className={s.laneCount}>{lClips.length}</span>
                      </div>
                      <div className={s.laneTrack} onMouseDown={startScrub}>
                        {lClips.map((c) => {
                          const stUs = rationalToUs(c.timelineIn);
                          const durUs = Math.max(10000, rationalToUs(c.duration));
                          const left = (stUs / 1000000) * pxPerSec;
                          const width = Math.max(24, (durUs / 1000000) * pxPerSec);
                          const isSel = selected?.id === c.id;
                          const label = clipDisplayLabel(c);
                          const realAsset = c.assetId ? activeProject.assets?.[c.assetId] : undefined;
                          const thumbUrl =
                            c.track === "video" && realAsset && width >= 64
                              ? buildAuthMediaUrl(
                                  `/api/v1/editing/projects/${encodeURIComponent(activeProject.id)}/frame?assetId=${encodeURIComponent(realAsset.id)}&at=${((c.sourceIn ? rationalToUs(c.sourceIn) : 0) / 1000000 + 0.1).toFixed(2)}`
                                )
                              : "";
                          const wavePeaks =
                            (c.track === "voice" || c.track === "bgm" || c.track === "sfx") && realAsset
                              ? waveforms[realAsset.id]
                              : undefined;
                          return (
                            <div
                              key={c.id}
                              className={clsx(s.clip, isSel && s.clipSel)}
                              style={{ left, width }}
                              title={`${label} (${fmtUsToSec(stUs)} ~ ${fmtUsToSec(stUs + durUs)})`}
                              onMouseDown={(e) => e.stopPropagation()}
                              onClick={() => selectClip(c, true)}
                            >
                              {wavePeaks && wavePeaks.length > 0 && (
                                <div className={s.clipWave}>
                                  {wavePeaks.slice(0, 48).map((pk, wi) => (
                                    <span
                                      key={wi}
                                      className={s.clipWaveBar}
                                      style={{ height: `${Math.max(12, Math.round(pk * 100))}%` }}
                                    />
                                  ))}
                                </div>
                              )}
                              {thumbUrl && (
                                <img
                                  className={s.clipThumb}
                                  src={thumbUrl}
                                  alt=""
                                  loading="lazy"
                                  onError={(ev) => {
                                    ev.currentTarget.style.display = "none";
                                  }}
                                />
                              )}
                              <span className={s.clipLabel}>{label}</span>
                              {c.linkGroupId ? <Link2 /> : <Unlink />}
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  );
                })}

                <div className={s.playhead} style={{ left: LANE_HEAD_W + (playheadUs / 1000000) * pxPerSec }}>
                  <div className={s.playheadCap} />
                </div>
              </div>
            </div>
          ) : (
            <div className={s.listWrap}>
              <Table
                compact
                flush
                data={clips}
                rowKey={(c) => c.id}
                selectedKey={selected?.id}
                onRowClick={(c) => selectClip(c, true)}
                empty="时间线为空，请点击「导入视频/音频」"
                columns={[
                  { key: "track", title: "轨道", width: 110, render: (c) => <Badge>{trackLabel(c.track)}</Badge> },
                  { key: "name", title: "名称 / 双语字幕", render: (c) => <span className="hh-strong">{clipDisplayLabel(c)}</span> },
                  {
                    key: "link",
                    title: "编组状态",
                    width: 140,
                    render: (c) =>
                      c.linkGroupId ? (
                        <Badge tone="success" icon={<Link2 />}>
                          {c.linkGroupId}
                        </Badge>
                      ) : (
                        <Badge tone="warning" icon={<Unlink />}>
                          已解绑独立
                        </Badge>
                      ),
                  },
                  {
                    key: "in",
                    title: "时间线入点",
                    width: 160,
                    numeric: true,
                    sortValue: (c) => rationalToUs(c.timelineIn),
                    render: (c) => {
                      const us = rationalToUs(c.timelineIn);
                      return (
                        <span className="hh-mono">
                          {us} μs ({fmtUsToSec(us)})
                        </span>
                      );
                    },
                  },
                  {
                    key: "frames",
                    title: "帧长",
                    width: 90,
                    numeric: true,
                    sortValue: (c) => rationalToFrames(c.duration, tl),
                    render: (c) => <span className="hh-mono">{rationalToFrames(c.duration, tl)} 帧</span>,
                  },
                  {
                    key: "act",
                    title: "操作",
                    width: 110,
                    render: (c) => (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={(e) => {
                          e.stopPropagation();
                          toggleLink(c.id, !Boolean(c.linkGroupId));
                        }}
                      >
                        {c.linkGroupId ? "解绑音画" : "重绑同步"}
                      </Button>
                    ),
                  },
                ]}
              />
            </div>
          )}
        </div>
      </div>

      {newProjectDialog}
      {m27StyleDialog}

      {/* Real Rendered MP4 Preview & Download Dialog */}
      <Dialog
        open={renderDlgOpen}
        onClose={() => setRenderDlgOpen(false)}
        title="真实 MP4 成片已生成（已烧录 M27 双行字幕）"
        icon={<Video />}
        size="md"
        footer={
          <>
            <Button onClick={() => setRenderDlgOpen(false)}>关闭</Button>
            {renderResult && (
              <Button
                variant="primary"
                icon={<Download />}
                onClick={() => {
                  window.open(buildAuthMediaUrl(`${renderResult.downloadUrl}?download=1`), "_blank");
                }}
              >
                下载 MP4 文件
              </Button>
            )}
          </>
        }
      >
        {renderResult && (
          <div className="hh-col hh-gap-3">
            <video
              controls
              playsInline
              src={buildAuthMediaUrl(renderResult.downloadUrl)}
              style={{ width: "100%", maxHeight: 360, borderRadius: 6, background: "#000" }}
            />
            <KeyValue
              items={[
                ["文件名", <code className="hh-mono">{renderResult.filename}</code>],
                ["分辨率 / 画幅", `${renderResult.width}×${renderResult.height} (${renderResult.aspectRatio})`],
                ["时长 / 大小", `${renderResult.durationSec.toFixed(2)}s · ${formatBytes(renderResult.sizeBytes)}`],
                ["硬烧录字幕条数", `${renderResult.captionCount} 条（M27 双行独立 ASS）`],
                ["输出路径", <span className="hh-xs hh-mono">{renderResult.outputPath}</span>],
              ]}
            />
          </div>
        )}
      </Dialog>

      {/* Jianying 6.0.1 Export & root_meta_info.json Registration Dialog */}
      <Dialog
        open={jyDlgOpen}
        onClose={() => setJyDlgOpen(false)}
        title="导出并登记到剪映专业版 6.0.1"
        description="按剪映 6.0.1 Schema (new_version=75.0.0) 生成草稿 + draft_virtual_store.json + M27 自由画幅与双行字幕，自动备份并写入 root_meta_info.json"
        icon={<Download />}
        size="md"
        footer={
          <>
            <Button onClick={() => setJyDlgOpen(false)}>取消</Button>
            <Button loading={task.isBusy("export")} onClick={() => handleExportAndRegisterJianying(false)}>
              仅导出至沙箱 drafts
            </Button>
            <Button
              variant="primary"
              icon={<CheckCircle2 />}
              loading={task.isBusy("register-jy")}
              onClick={() => handleExportAndRegisterJianying(true)}
            >
              导出并登记剪映 6.0.1
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field
            label="剪映 6.0.1 草稿根目录 (com.lveditor.draft)"
            hint={
              jyEnvInfo?.draftRoot
                ? `已自动探测到本机剪映目录：${jyEnvInfo.draftRoot}`
                : "留空将自动探测本机剪映目录；云端模式自动登记在个人沙箱内"
            }
          >
            <Input
              value={jyRootInput}
              onChange={(e) => setJyRootInput(e.target.value)}
              placeholder="如 C:\Users\...\AppData\Local\JianyingPro\User Data\Projects\com.lveditor.draft"
            />
          </Field>
          <Checkbox
            label={jyEnvInfo?.installed ? "登记完成后立即打开剪映专业版 6.0.1" : "登记完成后尝试拉起剪映专业版"}
            checked={jyLaunchAfter}
            onChange={setJyLaunchAfter}
          />
          <Alert tone="info">
            本次导出将完整保留当前画幅 <strong>{styleConfig.aspectRatio}</strong> ({styleConfig.canvasWidth}×{styleConfig.canvasHeight}) 与第一行 (Y={styleConfig.line1.posY.toFixed(2)}) / 第二行 (Y={styleConfig.line2.posY.toFixed(2)}) 独立样式。
          </Alert>
        </div>
      </Dialog>
    </Page>
  );
}
