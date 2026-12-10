import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type DragEvent, type PointerEvent } from "react";
import {
  CheckCircle2,
  Crosshair,
  Download,
  Eraser,
  ExternalLink,
  Film,
  FolderOpen,
  Layers,
  ListVideo,
  Maximize2,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  Upload,
  Volume2,
  VolumeX,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  isInDesktopShell,
  measureElementBounds,
  onDesktopMessage,
  openInExplorer,
  postDesktopShellMessage,
} from "@/core/desktop";
import { useIsActiveWindow } from "@/core/window";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  IconButton,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Progress,
  Segmented,
  Select,
  Tag,
  hasOpenLayer,
  toast,
  useFilePicker,
} from "@/ui";
import { Workbench, useSessionState } from "./shared";
import s from "./create.module.css";

interface SandboxFile {
  name: string;
  displayPath: string;
  kind: string;
  streamUrl: string;
}

interface CropBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

type RepairStrength = "standard" | "fine" | "fast";
type EngineMode = "vsr_native" | "builtin_fast";
type RemovalMethod = "erase" | "blur" | "cover";
type DragMode = "move" | "draw" | "n" | "s" | "e" | "w" | "nw" | "ne" | "sw" | "se";

interface SubtitleRemovalResult {
  inputDisplayPath: string;
  outputDisplayPath: string;
  outputStreamUrl: string;
  frameWidth: number;
  frameHeight: number;
}

interface QueueVideoItem {
  id: string;
  name: string;
  inputPath: string;
  rawFile?: File;
  previewUrl: string;
  isBlobUrl?: boolean;
  status: "pending" | "uploading" | "processing" | "done" | "error";
  errorText?: string;
  result?: SubtitleRemovalResult;
}

function clampBox(next: CropBox): CropBox {
  const x = Math.max(0, Math.min(95, Math.round(next.x * 10) / 10));
  const y = Math.max(0, Math.min(95, Math.round(next.y * 10) / 10));
  const width = Math.max(4, Math.min(100 - x, Math.round(next.width * 10) / 10));
  const height = Math.max(3, Math.min(100 - y, Math.round(next.height * 10) / 10));
  return {
    x: Math.round(x),
    y: Math.round(y),
    width: Math.max(4, Math.round(width)),
    height: Math.max(3, Math.round(height)),
  };
}

function isAbsoluteLocalPath(p: string): boolean {
  return /^[a-zA-Z]:[\\/]/.test(p) || p.startsWith("\\\\") || p.startsWith("/");
}

function baseFileName(p: string): string {
  const clean = p.replace(/[\\/]+$/, "");
  const parts = clean.split(/[\\/]/);
  return parts[parts.length - 1] || clean || "未命名视频.mp4";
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

function buildLocalStreamUrl(localPath: string): string {
  const qs = `/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(localPath)}&transcode=auto`;
  const localOrigin = getLocalCoreOrigin();
  if (localOrigin) return `${localOrigin}${qs}`;
  return authMediaUrl(qs);
}

function resolveStreamUrl(streamOrPath: string): string {
  const raw = (streamOrPath || "").trim();
  if (!raw) return "";
  if (raw.startsWith("blob:") || raw.startsWith("http://") || raw.startsWith("https://")) {
    return raw;
  }
  if (raw.startsWith("/api/v1/studio/reviews/local-stream")) {
    const localOrigin = getLocalCoreOrigin();
    if (localOrigin) return `${localOrigin}${raw}`;
    return authMediaUrl(raw);
  }
  if (isAbsoluteLocalPath(raw)) {
    return buildLocalStreamUrl(raw);
  }
  return authMediaUrl(raw);
}

function fmtSec(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return "00:00";
  const sTotal = Math.floor(sec);
  const m = Math.floor(sTotal / 60);
  const rem = sTotal % 60;
  return `${String(m).padStart(2, "0")}:${String(rem).padStart(2, "0")}`;
}

const BOX_PRESETS: Array<{ label: string; box: CropBox }> = [
  { label: "底部常规短剧字幕区", box: { x: 8, y: 78, width: 84, height: 12 } },
  { label: "偏下双行大字幕区", box: { x: 6, y: 72, width: 88, height: 17 } },
  { label: "居中偏下字幕区", box: { x: 8, y: 64, width: 84, height: 13 } },
  { label: "顶部水印/贴字区", box: { x: 8, y: 5, width: 84, height: 11 } },
  { label: "右上角角标区", box: { x: 72, y: 4, width: 24, height: 10 } },
];

const STRENGTH_ITEMS: Array<{ value: RepairStrength; label: string; desc: string }> = [
  { value: "fine", label: "高画质", desc: "慢速高质量编码，适合成片交付" },
  { value: "standard", label: "均衡", desc: "画质与速度均衡，适合绝大多数短剧" },
  { value: "fast", label: "极速", desc: "最快出片，适合大批量预览" },
];

type MethodCard = { key: RemovalMethod | "ai"; title: string; desc: string; tag: string };
const METHOD_CARDS: MethodCard[] = [
  { key: "erase", title: "无痕擦除", desc: "用周围像素填补字幕区，静态背景最干净", tag: "推荐" },
  { key: "blur", title: "柔化模糊", desc: "仅模糊字幕区，动态背景不出拖影", tag: "稳" },
  { key: "cover", title: "压暗遮挡条", desc: "生成柔和暗条，方便重新压新字幕", tag: "换字幕" },
  { key: "ai", title: "AI 深度重绘", desc: "原版 VSR · STTN / LaMa / ProPainter", tag: "桌面端" },
];

const RESIZE_HANDLES: Array<{ dir: Exclude<DragMode, "move" | "draw">; style: CSSProperties }> = [
  { dir: "nw", style: { left: -6, top: -6, cursor: "nwse-resize" } },
  { dir: "n", style: { left: "calc(50% - 6px)", top: -6, cursor: "ns-resize" } },
  { dir: "ne", style: { right: -6, top: -6, cursor: "nesw-resize" } },
  { dir: "e", style: { right: -6, top: "calc(50% - 6px)", cursor: "ew-resize" } },
  { dir: "se", style: { right: -6, bottom: -6, cursor: "nwse-resize" } },
  { dir: "s", style: { left: "calc(50% - 6px)", bottom: -6, cursor: "ns-resize" } },
  { dir: "sw", style: { left: -6, bottom: -6, cursor: "nesw-resize" } },
  { dir: "w", style: { left: -6, top: "calc(50% - 6px)", cursor: "ew-resize" } },
];

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWin = useIsActiveWindow();

  // 桌面端默认采用原版花花工具箱 VSR 去字幕系统（STTN / LaMa / ProPainter），同时支持一键切到内置视频框选快擦
  const [engineMode, setEngineMode] = useSessionState<EngineMode>("sub:engineMode_v696", "builtin_fast");
  const [method, setMethod] = useSessionState<RemovalMethod>("sub:method_v696", "erase");
  const effectiveEngineMode: EngineMode = inShell ? engineMode : "builtin_fast";

  const [vsrOverlayState, setVsrOverlayState] = useState<{
    visible: boolean;
    poppedOut: boolean;
    available: boolean;
    summary: string;
  }>({
    visible: false,
    poppedOut: false,
    available: true,
    summary: "",
  });
  const [uiBlocked, setUiBlocked] = useState(false);

  const [sandboxVideos, setSandboxVideos] = useState<SandboxFile[]>([]);
  const [queue, setQueue] = useState<QueueVideoItem[]>([]);
  const [activeId, setActiveId] = useState<string>("");
  const [localPathDraft, setLocalPathDraft] = useState<string>("");
  const [stageDragOver, setStageDragOver] = useState(false);

  const [strength, setStrength] = useSessionState<RepairStrength>("sub:strength_v696", "standard");
  const [outputDir, setOutputDir] = useSessionState<string>("sub:outDir", "");
  const [box, setBox] = useSessionState<CropBox>("sub:box", { x: 8, y: 78, width: 84, height: 12 });

  const [runningBatch, setRunningBatch] = useState(false);
  const [batchProgressPct, setBatchProgressPct] = useState(0);
  const [batchStepLabel, setBatchStepLabel] = useState("");
  const [previewMode, setPreviewMode] = useState<"source" | "result">("source");

  // 视频真实宽高与播放传输栏状态（解决原版无法播放、无声音、黑边拉伸导致选框偏移问题）
  const [videoNaturalSize, setVideoNaturalSize] = useState<{ w: number; h: number }>({ w: 1080, h: 1920 });
  const [outerStageSize, setOuterStageSize] = useState<{ w: number; h: number }>({ w: 640, h: 470 });
  const [isPlaying, setIsPlaying] = useState(false);
  const [isMuted, setIsMuted] = useState(false);
  const [curTime, setCurTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [videoLoadError, setVideoLoadError] = useState("");

  const vsrDockRef = useRef<HTMLDivElement | null>(null);
  const outerStageRef = useRef<HTMLDivElement | null>(null);
  const frameRef = useRef<HTMLDivElement | null>(null);
  const previewVideoRef = useRef<HTMLVideoElement | null>(null);
  const resultVideoRef = useRef<HTMLVideoElement | null>(null);
  const blobUrlsRef = useRef<string[]>([]);
  const dragRef = useRef<{
    mode: DragMode;
    startX: number;
    startY: number;
    orig: CropBox;
    moved: boolean;
  } | null>(null);

  // 监听前景弹窗/抽屉，避免原生 VSR 子窗口遮挡弹窗
  useEffect(() => {
    if (!inShell || effectiveEngineMode !== "vsr_native") {
      setUiBlocked(false);
      return;
    }
    const timer = window.setInterval(() => {
      setUiBlocked(hasOpenLayer());
    }, 220);
    return () => window.clearInterval(timer);
  }, [inShell, effectiveEngineMode]);

  // 监听桌面壳 VsrHost 状态回传
  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("native_overlay_state", (msg) => {
      if (msg?.target !== "vsr") return;
      setVsrOverlayState({
        visible: Boolean(msg?.visible),
        poppedOut: msg?.mode === "window",
        available: msg?.available !== false,
        summary: String(msg?.summary || ""),
      });
    });
  }, [inShell]);

  // 原版花花 VSR 系统内嵌停靠与自动尺寸同步
  const syncVsrDock = useCallback(
    (openIfHidden: boolean) => {
      if (!inShell) return;
      const el = vsrDockRef.current;
      if (!el || effectiveEngineMode !== "vsr_native" || !isActiveWin || uiBlocked || vsrOverlayState.poppedOut) {
        return;
      }
      const bounds = measureElementBounds(el);
      if (bounds.width < 120 || bounds.height < 120) return;
      if (openIfHidden) {
        postDesktopShellMessage({
          type: "open_vsr_host",
          action: "open_vsr_host",
          mode: "dock",
          bounds,
        });
      } else {
        postDesktopShellMessage({
          type: "update_overlay_bounds",
          action: "update_overlay_bounds",
          target: "vsr",
          bounds,
        });
      }
    },
    [inShell, effectiveEngineMode, isActiveWin, uiBlocked, vsrOverlayState.poppedOut]
  );

  useEffect(() => {
    if (!inShell) return;
    if (effectiveEngineMode !== "vsr_native" || !isActiveWin || uiBlocked) {
      postDesktopShellMessage({
        type: "hide_embedded_overlays",
        action: "hide_embedded_overlays",
        target: "vsr",
      });
      return;
    }
    const t = window.setTimeout(() => syncVsrDock(true), 60);
    const onResize = () => syncVsrDock(false);
    window.addEventListener("resize", onResize);
    let ro: ResizeObserver | null = null;
    if (vsrDockRef.current && typeof ResizeObserver !== "undefined") {
      ro = new ResizeObserver(() => syncVsrDock(false));
      ro.observe(vsrDockRef.current);
    }
    return () => {
      window.clearTimeout(t);
      window.removeEventListener("resize", onResize);
      ro?.disconnect();
    };
  }, [inShell, effectiveEngineMode, isActiveWin, uiBlocked, syncVsrDock]);

  // 卸载清理
  useEffect(() => {
    return () => {
      if (inShell) {
        postDesktopShellMessage({
          type: "hide_embedded_overlays",
          action: "hide_embedded_overlays",
          target: "vsr",
        });
      }
      blobUrlsRef.current.forEach((u) => URL.revokeObjectURL(u));
      blobUrlsRef.current = [];
      [previewVideoRef.current, resultVideoRef.current].forEach((v) => {
        if (!v) return;
        v.pause();
        v.removeAttribute("src");
        v.load();
      });
    };
  }, [inShell]);

  // 测量内置舞台外框尺寸，精确计算视频真实画幅盒，确保擦除框百分比 1:1 零偏移
  useEffect(() => {
    const el = outerStageRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const measure = () => {
      const r = el.getBoundingClientRect();
      if (r.width > 40 && r.height > 40) {
        setOuterStageSize({ w: r.width, h: r.height });
      }
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [effectiveEngineMode, previewMode]);

  const exactFrameStyle = useMemo<CSSProperties>(() => {
    const vw = Math.max(1, videoNaturalSize.w);
    const vh = Math.max(1, videoNaturalSize.h);
    const sw = Math.max(120, outerStageSize.w);
    const sh = Math.max(120, outerStageSize.h);
    const scale = Math.min(sw / vw, sh / vh);
    const fw = Math.max(80, Math.floor(vw * scale));
    const fh = Math.max(80, Math.floor(vh * scale));
    return {
      position: "relative",
      width: `${fw}px`,
      height: `${fh}px`,
      flexShrink: 0,
      overflow: "visible",
    };
  }, [videoNaturalSize, outerStageSize]);

  const handlePopoutVsrWindow = () => {
    if (!inShell) return;
    postDesktopShellMessage({
      type: "open_vsr_host",
      action: "open_vsr_host",
      mode: "window",
    });
  };

  const handleRedockVsr = () => {
    setVsrOverlayState((prev) => ({ ...prev, poppedOut: false }));
    window.setTimeout(() => syncVsrDock(true), 50);
  };

  const handlePickVsrRuntimeFolder = () => {
    if (!inShell) return;
    const requestId = `vsr_pick_${Date.now()}`;
    const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
      if (msg?.requestId && msg.requestId !== requestId) return;
      unsub();
      if (msg?.ok && msg?.path) {
        toast.success(`已关联原版去字幕组件目录：${msg.path}`);
        syncVsrDock(true);
      } else if (!msg?.cancelled && msg?.error) {
        toast.warning(String(msg.error));
      }
    });
    postDesktopShellMessage({
      type: "pick_runtime_folder",
      action: "pick_runtime_folder",
      component: "vsr",
      requestId,
    });
  };

  const loadSandboxVideos = useCallback(async () => {
    try {
      const res = await api.get<{ files: SandboxFile[] }>("/api/v1/sandbox/files", {
        skipAuthPrompt: true,
      });
      const vids = (res.files || []).filter((f) => f.kind === "video");
      setSandboxVideos(vids);
      setQueue((prev) => {
        if (prev.length > 0 || vids.length === 0) return prev;
        const first = vids[0];
        const initItem: QueueVideoItem = {
          id: `sb_${Date.now()}`,
          name: first.name || baseFileName(first.displayPath),
          inputPath: first.displayPath,
          previewUrl: resolveStreamUrl(first.streamUrl),
          status: "pending",
        };
        setActiveId(initItem.id);
        return [initItem];
      });
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    void loadSandboxVideos();
  }, [loadSandboxVideos]);

  const addLocalFilesToQueue = useCallback((files: File[]) => {
    const valid = files.filter(
      (f) => /\.(mp4|mov|mkv|avi|webm|m4v|flv|ts)$/i.test(f.name) || f.type.startsWith("video/")
    );
    if (valid.length === 0) {
      toast.warning("请选择常见视频格式文件（MP4 / MOV / MKV / AVI / WEBM）");
      return;
    }
    const added: QueueVideoItem[] = valid.map((f, idx) => {
      const blobUrl = URL.createObjectURL(f);
      blobUrlsRef.current.push(blobUrl);
      const nativePath = String((f as unknown as { path?: string }).path || "");
      return {
        id: `file_${Date.now()}_${idx}_${Math.random().toString(36).slice(2, 6)}`,
        name: f.name,
        inputPath: nativePath,
        rawFile: nativePath ? undefined : f,
        previewUrl: blobUrl,
        isBlobUrl: true,
        status: "pending",
      };
    });
    setQueue((prev) => [...prev, ...added]);
    setActiveId(added[0].id);
    setPreviewMode("source");
    setVideoLoadError("");
    toast.success(`已加入 ${added.length} 个视频到去字幕队列`);
  }, []);

  const [pickVideos, uploadInputNode] = useFilePicker(addLocalFilesToQueue, {
    accept: ".mp4,.mov,.mkv,.avi,.webm,.m4v,video/*",
    multiple: true,
  });

  const handleAddPathToQueue = (rawPath: string) => {
    const clean = rawPath.trim();
    if (!clean) return;
    const sbHit = sandboxVideos.find((v) => v.displayPath === clean);
    const stream = sbHit
      ? resolveStreamUrl(sbHit.streamUrl)
      : isAbsoluteLocalPath(clean)
        ? buildLocalStreamUrl(clean)
        : authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(clean)}`);

    const item: QueueVideoItem = {
      id: `path_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      name: sbHit?.name || baseFileName(clean),
      inputPath: clean,
      previewUrl: stream,
      status: "pending",
    };
    setQueue((prev) => [...prev, item]);
    setActiveId(item.id);
    setLocalPathDraft("");
    setPreviewMode("source");
    setVideoLoadError("");
  };

  const handleRemoveQueueItem = (id: string) => {
    setQueue((prev) => {
      const next = prev.filter((item) => item.id !== id);
      if (activeId === id) {
        setActiveId(next[0]?.id || "");
      }
      return next;
    });
  };

  const handleStageDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setStageDragOver(false);
    const dropped = Array.from(e.dataTransfer?.files || []);
    if (dropped.length > 0) {
      addLocalFilesToQueue(dropped);
    }
  };

  const activeItem = useMemo(
    () => queue.find((item) => item.id === activeId) || queue[0] || null,
    [queue, activeId]
  );

  // 切换视频源时重置播放栏时间
  useEffect(() => {
    setIsPlaying(false);
    setCurTime(0);
    setDuration(0);
    setVideoLoadError("");
  }, [activeItem?.id, previewMode]);

  const togglePlayVideo = () => {
    const v = previewMode === "result" ? resultVideoRef.current : previewVideoRef.current;
    if (!v) return;
    if (v.paused) {
      void v.play().catch((err) => {
        setVideoLoadError("播放受阻，尝试静音播放…");
        v.muted = true;
        setIsMuted(true);
        void v.play().catch(() => toast.error("视频无法解码播放：" + errMsg(err)));
      });
    } else {
      v.pause();
    }
  };

  const handleSeekVideo = (nextSec: number) => {
    const v = previewMode === "result" ? resultVideoRef.current : previewVideoRef.current;
    if (!v || !Number.isFinite(nextSec)) return;
    v.currentTime = nextSec;
    setCurTime(nextSec);
  };

  const toggleMuteVideo = () => {
    const next = !isMuted;
    setIsMuted(next);
    if (previewVideoRef.current) previewVideoRef.current.muted = next;
    if (resultVideoRef.current) resultVideoRef.current.muted = next;
  };

  const updateBoxKey = (key: keyof CropBox, val: number) => {
    setBox((prev) => clampBox({ ...prev, [key]: val }));
  };

  // 支持 8 方向自由拉伸 + 框内拖动平移 + 视频画面空白处直接拖拽画新框（单击空白处切换播放/暂停）
  const onFramePointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (!activeItem?.previewUrl || e.button !== 0) return;
    const frame = frameRef.current;
    if (!frame) return;
    const rect = frame.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const px = ((e.clientX - rect.left) / rect.width) * 100;
    const py = ((e.clientY - rect.top) / rect.height) * 100;
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = {
      mode: "draw",
      startX: e.clientX,
      startY: e.clientY,
      orig: { x: px, y: py, width: 4, height: 3 },
      moved: false,
    };
  };

  const onBoxPointerDown = (mode: DragMode) => (e: PointerEvent<HTMLDivElement>) => {
    e.stopPropagation();
    if (e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = { mode, startX: e.clientX, startY: e.clientY, orig: { ...box }, moved: false };
  };

  const onAnyPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const d = dragRef.current;
    const frame = frameRef.current;
    if (!d || !frame) return;
    const rect = frame.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;

    const dxPx = e.clientX - d.startX;
    const dyPx = e.clientY - d.startY;
    if (!d.moved && Math.hypot(dxPx, dyPx) < 4) return;
    d.moved = true;

    const dx = (dxPx / rect.width) * 100;
    const dy = (dyPx / rect.height) * 100;

    if (d.mode === "draw") {
      const curX = ((e.clientX - rect.left) / rect.width) * 100;
      const curY = ((e.clientY - rect.top) / rect.height) * 100;
      const x1 = Math.max(0, Math.min(d.orig.x, curX));
      const y1 = Math.max(0, Math.min(d.orig.y, curY));
      const x2 = Math.min(100, Math.max(d.orig.x, curX));
      const y2 = Math.min(100, Math.max(d.orig.y, curY));
      setBox(clampBox({ x: x1, y: y1, width: x2 - x1, height: y2 - y1 }));
      return;
    }

    if (d.mode === "move") {
      setBox(
        clampBox({
          ...d.orig,
          x: Math.max(0, Math.min(100 - d.orig.width, d.orig.x + dx)),
          y: Math.max(0, Math.min(100 - d.orig.height, d.orig.y + dy)),
        })
      );
      return;
    }

    let { x, y, width, height } = d.orig;
    if (d.mode.includes("e")) width = d.orig.width + dx;
    if (d.mode.includes("s")) height = d.orig.height + dy;
    if (d.mode.includes("w")) {
      const nx = Math.max(0, Math.min(d.orig.x + d.orig.width - 4, d.orig.x + dx));
      width = d.orig.width + (d.orig.x - nx);
      x = nx;
    }
    if (d.mode.includes("n")) {
      const ny = Math.max(0, Math.min(d.orig.y + d.orig.height - 3, d.orig.y + dy));
      height = d.orig.height + (d.orig.y - ny);
      y = ny;
    }
    setBox(clampBox({ x, y, width, height }));
  };

  const onAnyPointerUp = () => {
    const d = dragRef.current;
    dragRef.current = null;
    if (d && d.mode === "draw" && !d.moved) {
      // 用户单击视频画面空白处 -> 切换视频播放/暂停
      togglePlayVideo();
    }
  };

  const handleStartSubtitleRemoval = async () => {
    if (queue.length === 0) {
      toast.warning("请先拖入或选择需要去字幕的视频文件");
      return;
    }

    const targets = queue.filter((q) => q.status !== "done");
    const runList = targets.length > 0 ? targets : activeItem ? [activeItem] : [];
    if (runList.length === 0) return;

    setRunningBatch(true);
    setBatchProgressPct(4);

    let successCount = 0;
    let lastDoneId = "";

    try {
      for (let i = 0; i < runList.length; i++) {
        const cur = runList[i];
        const basePct = Math.round((i / runList.length) * 100);
        const spanPct = Math.round(100 / runList.length);
        setActiveId(cur.id);
        setPreviewMode("source");

        let resolvedInputPath = cur.inputPath;

        if (!resolvedInputPath && cur.rawFile) {
          setBatchStepLabel(`正在载入视频 (${i + 1}/${runList.length})：${cur.name}`);
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "uploading", errorText: undefined } : x))
          );
          const fd = new FormData();
          fd.append("subdir", "media");
          fd.append("file", cur.rawFile, cur.rawFile.name);
          const upRes = await api<{ displayPath?: string }>("/api/v1/editing/sandbox/upload", {
            method: "POST",
            body: fd,
          });
          resolvedInputPath = upRes?.displayPath || "";
          if (!resolvedInputPath) {
            throw new Error(`未能载入视频「${cur.name}」`);
          }
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, inputPath: resolvedInputPath } : x))
          );
        }

        setBatchStepLabel(`正在去字幕 (${i + 1}/${runList.length})：${cur.name}`);
        setQueue((prev) =>
          prev.map((x) => (x.id === cur.id ? { ...x, status: "processing", errorText: undefined } : x))
        );

        let tickPct = basePct + Math.min(12, Math.round(spanPct * 0.15));
        setBatchProgressPct(tickPct);
        const ticker = window.setInterval(() => {
          tickPct = Math.min(basePct + Math.round(spanPct * 0.88), tickPct + 4);
          setBatchProgressPct(tickPct);
        }, 450);

        try {
          const res = await api.post<SubtitleRemovalResult>("/api/v1/creation/subtitle-removal", {
            inputVideoPath: resolvedInputPath,
            outputDir: outputDir.trim() || undefined,
            unit: "percent",
            x: box.x,
            y: box.y,
            width: box.width,
            height: box.height,
            strength,
            method,
          });

          window.clearInterval(ticker);
          const resolvedResultStream =
            res.outputStreamUrl
              ? resolveStreamUrl(res.outputStreamUrl)
              : res.outputDisplayPath && isAbsoluteLocalPath(res.outputDisplayPath)
                ? buildLocalStreamUrl(res.outputDisplayPath)
                : "";
          const enriched: SubtitleRemovalResult = {
            ...res,
            outputStreamUrl: resolvedResultStream,
          };
          successCount += 1;
          lastDoneId = cur.id;
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "done", result: enriched } : x))
          );
          setBatchProgressPct(Math.min(100, Math.round(((i + 1) / runList.length) * 100)));
        } catch (itemErr) {
          window.clearInterval(ticker);
          const msg = errMsg(itemErr);
          setQueue((prev) =>
            prev.map((x) => (x.id === cur.id ? { ...x, status: "error", errorText: msg } : x))
          );
          toast.error(`「${cur.name}」处理失败：${msg}`);
        }
      }

      if (successCount > 0) {
        setBatchProgressPct(100);
        setBatchStepLabel(`已完成 ${successCount} 条视频无痕去字幕`);
        if (lastDoneId) {
          setActiveId(lastDoneId);
          setPreviewMode("result");
        }
        toast.success(`去字幕完成（成功 ${successCount} 条）`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunningBatch(false);
    }
  };

  const handleOpenOutputFolder = async () => {
    const outFile =
      activeItem?.result?.outputDisplayPath ||
      queue.find((q) => q.result?.outputDisplayPath)?.result?.outputDisplayPath ||
      "";
    const target = outputDir.trim() || outFile;
    if (!target) {
      toast.info("请先指定输出目录或完成至少一条去字幕任务");
      return;
    }
    if (inShell) {
      const isFile = Boolean(!outputDir.trim() && outFile);
      const res = await openInExplorer(target, isFile);
      if (!res.ok && res.error) toast.warning(res.error);
    } else {
      toast.info(`输出位置：${target}`);
    }
  };

  const doneCount = queue.filter((q) => q.status === "done").length;
  const pendingCount = queue.filter((q) => q.status !== "done").length;
  const activeStrengthInfo = STRENGTH_ITEMS.find((x) => x.value === strength) || STRENGTH_ITEMS[0];
  const activeResultStream = activeItem?.result?.outputStreamUrl
    ? resolveStreamUrl(activeItem.result.outputStreamUrl)
    : "";

  return (
    <Page width="full" className={s.cq}>
      {uploadInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="框选字幕区域 → 选择去除方式 → 批量导出成片"
      />

      <div className={s.srMethodBar}>
        <div className={s.srMethodCards}>
          {METHOD_CARDS.map((m) => {
            const isAi = m.key === "ai";
            const active = isAi ? effectiveEngineMode === "vsr_native" : effectiveEngineMode === "builtin_fast" && method === m.key;
            const disabled = isAi && !inShell;
            return (
              <button
                key={m.key}
                type="button"
                className={`${s.srMethodCard} ${active ? s.srMethodCardActive : ""}`}
                disabled={disabled || runningBatch}
                title={disabled ? "AI 深度重绘需在花花工具箱桌面端使用" : m.desc}
                onClick={() => {
                  if (isAi) {
                    setEngineMode("vsr_native");
                  } else {
                    setEngineMode("builtin_fast");
                    setMethod(m.key as RemovalMethod);
                  }
                }}
              >
                <span className={s.srMethodHead}>
                  <strong>{m.title}</strong>
                  <em>{m.tag}</em>
                </span>
                <span className={s.srMethodDesc}>{m.desc}</span>
              </button>
            );
          })}
        </div>
        <div className={s.srMethodActions}>
          {effectiveEngineMode === "vsr_native" && inShell ? (
            <>
              <Button size="sm" icon={<FolderOpen size={13} />} onClick={handlePickVsrRuntimeFolder}>
                关联 VSR 目录
              </Button>
              {vsrOverlayState.poppedOut ? (
                <Button size="sm" variant="soft" icon={<Layers size={13} />} onClick={handleRedockVsr}>
                  停靠回内嵌
                </Button>
              ) : (
                <Button size="sm" variant="soft" icon={<Maximize2 size={13} />} onClick={handlePopoutVsrWindow}>
                  独立大窗
                </Button>
              )}
            </>
          ) : (
            <>
              <Button size="sm" variant="primary" icon={<Plus size={13} />} onClick={pickVideos} disabled={runningBatch}>
                添加视频
              </Button>
              {(outputDir.trim() || doneCount > 0) && (
                <Button size="sm" icon={<FolderOpen size={13} />} onClick={() => void handleOpenOutputFolder()}>
                  输出目录
                </Button>
              )}
            </>
          )}
        </div>
      </div>

      {effectiveEngineMode === "vsr_native" && inShell ? (
        <div
          ref={vsrDockRef}
          style={{
            width: "100%",
            minHeight: "calc(100vh - 210px)",
            height: "calc(100vh - 210px)",
            borderRadius: "var(--r-md)",
            border: "1px solid var(--border)",
            background: "var(--surface)",
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            justifyContent: "center",
            gap: 12,
            padding: 24,
            textAlign: "center",
            boxSizing: "border-box",
          }}
        >
          {vsrOverlayState.poppedOut ? (
            <>
              <ExternalLink size={28} style={{ color: "var(--accent-text)" }} />
              <strong>原版花花 VSR 视频去字幕系统正在独立大窗中运行</strong>
              <span className="hh-small hh-muted">
                可在独立大窗中批量框选硬字幕并使用 STTN / LaMa / ProPainter 深度模型无痕重绘。
              </span>
              <div className="hh-row hh-gap-2">
                <Button variant="primary" icon={<Layers size={14} />} onClick={handleRedockVsr}>
                  停靠回当前工作台
                </Button>
                <Button icon={<Maximize2 size={14} />} onClick={handlePopoutVsrWindow}>
                  置顶独立大窗
                </Button>
              </div>
            </>
          ) : (
            <>
              <Sparkles size={26} style={{ color: "var(--accent-text)" }} />
              <strong>正在嵌入原版花花智能视频去字幕系统（VSR）…</strong>
              <span className="hh-small hh-muted" style={{ maxWidth: 560 }}>
                {vsrOverlayState.summary ||
                  "正在启动本机 vsr-embedded（STTN / ProPainter / LaMa）。若未安装或放在其他盘符，点「关联 VSR 目录」挂载；也可直接改用无需模型的无痕擦除。"}
              </span>
              <div className="hh-row hh-gap-2">
                <Button size="sm" variant="primary" icon={<RefreshCw size={13} />} onClick={() => syncVsrDock(true)}>
                  重新加载原版界面
                </Button>
                <Button size="sm" icon={<FolderOpen size={13} />} onClick={handlePickVsrRuntimeFolder}>
                  关联原版 VSR 组件目录
                </Button>
                <Button size="sm" variant="soft" onClick={() => setEngineMode("builtin_fast")}>
                  改用无痕擦除（无需模型）
                </Button>
              </div>
            </>
          )}
        </div>
      ) : (
        <Workbench
          input={
            <Panel
              title="框选字幕区域"
              icon={<Film />}
              subtitle="拖动手柄调整，或在画面上直接拖出新选框"
              actions={
                activeResultStream ? (
                  <Segmented<"source" | "result">
                    value={previewMode}
                    onChange={setPreviewMode}
                    items={[
                      { value: "source", label: "原片框选定位" },
                      { value: "result", label: "去字幕成片预览" },
                    ]}
                  />
                ) : undefined
              }
            >
              <div className="hh-col hh-gap-3">
                {/* 快捷框位预设条 */}
                <div className="hh-row-wrap hh-between hh-gap-2">
                  <div className={s.chips}>
                    <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                      快捷预设：
                    </span>
                    {BOX_PRESETS.map((p) => {
                      const isMatch =
                        box.x === p.box.x &&
                        box.y === p.box.y &&
                        box.width === p.box.width &&
                        box.height === p.box.height;
                      return (
                        <Tag
                          key={p.label}
                          active={isMatch}
                          onClick={() => {
                            setPreviewMode("source");
                            setBox(clampBox(p.box));
                          }}
                        >
                          {p.label}
                        </Tag>
                      );
                    })}
                  </div>
                  {activeItem && (
                    <Badge tone="neutral">
                      <Crosshair size={11} style={{ marginRight: 4 }} />
                      {videoNaturalSize.w}×{videoNaturalSize.h} · {activeItem.name}
                    </Badge>
                  )}
                </div>

                {/* 交互式 1:1 无裁剪视频舞台 */}
                {previewMode === "result" && activeResultStream ? (
                  <div ref={outerStageRef} className={s.cropStage}>
                    <video
                      ref={resultVideoRef}
                      key={activeResultStream}
                      autoPlay
                      playsInline
                      muted={isMuted}
                      src={activeResultStream}
                      onPlay={() => setIsPlaying(true)}
                      onPause={() => setIsPlaying(false)}
                      onTimeUpdate={(e) => setCurTime(e.currentTarget.currentTime)}
                      onLoadedMetadata={(e) => {
                        const v = e.currentTarget;
                        setDuration(v.duration || 0);
                        if (v.videoWidth > 0 && v.videoHeight > 0) {
                          setVideoNaturalSize({ w: v.videoWidth, h: v.videoHeight });
                        }
                      }}
                      onClick={togglePlayVideo}
                      style={{ maxWidth: "100%", maxHeight: "100%", display: "block", cursor: "pointer" }}
                    />
                  </div>
                ) : (
                  <div
                    ref={outerStageRef}
                    className={s.cropStage}
                    style={stageDragOver ? { outline: "2px dashed var(--accent)", outlineOffset: -4 } : undefined}
                    onDragOver={(e) => {
                      e.preventDefault();
                      setStageDragOver(true);
                    }}
                    onDragLeave={() => setStageDragOver(false)}
                    onDrop={handleStageDrop}
                  >
                    {activeItem?.previewUrl ? (
                      <div
                        ref={frameRef}
                        style={{ ...exactFrameStyle, cursor: "crosshair" }}
                        onPointerDown={onFramePointerDown}
                        onPointerMove={onAnyPointerMove}
                        onPointerUp={onAnyPointerUp}
                        onPointerCancel={onAnyPointerUp}
                      >
                        <video
                          ref={previewVideoRef}
                          key={activeItem.previewUrl}
                          src={activeItem.previewUrl}
                          muted={isMuted}
                          loop
                          playsInline
                          preload="auto"
                          className={s.cropVideo}
                          onPlay={() => setIsPlaying(true)}
                          onPause={() => setIsPlaying(false)}
                          onTimeUpdate={(e) => setCurTime(e.currentTarget.currentTime)}
                          onLoadedMetadata={(e) => {
                            const v = e.currentTarget;
                            setVideoLoadError("");
                            setDuration(v.duration || 0);
                            if (v.videoWidth > 0 && v.videoHeight > 0) {
                              setVideoNaturalSize({ w: v.videoWidth, h: v.videoHeight });
                            }
                          }}
                          onError={() => {
                            setVideoLoadError("当前视频编码需要转码流，请通过「浏览本机视频路径」加载以启用自动转码预览");
                          }}
                        />

                        {/* 精准 1:1 八向可拉伸选框（标签置于框上方绝不遮挡字幕） */}
                        <div
                          className={s.cropBox}
                          style={{
                            left: `${box.x}%`,
                            top: `${box.y}%`,
                            width: `${box.width}%`,
                            height: `${box.height}%`,
                          }}
                          onPointerDown={onBoxPointerDown("move")}
                          onPointerMove={onAnyPointerMove}
                          onPointerUp={onAnyPointerUp}
                          onPointerCancel={onAnyPointerUp}
                        >
                          <span
                            className={s.cropLabel}
                            style={box.y < 7 ? { top: 4, left: 4 } : undefined}
                          >
                            擦除区域 {box.width}% × {box.height}% (X:{box.x}% Y:{box.y}%)
                          </span>
                          {RESIZE_HANDLES.map((h) => (
                            <div
                              key={h.dir}
                              className={s.cropHandle}
                              style={h.style}
                              onPointerDown={onBoxPointerDown(h.dir)}
                              onPointerMove={onAnyPointerMove}
                              onPointerUp={onAnyPointerUp}
                              onPointerCancel={onAnyPointerUp}
                            />
                          ))}
                        </div>
                      </div>
                    ) : (
                      <div
                        className={s.cropEmpty}
                        style={{ cursor: "pointer", padding: "36px 20px" }}
                        onClick={pickVideos}
                      >
                        <Upload size={30} style={{ color: "var(--accent-text)" }} />
                        <strong>拖入单个或多个视频文件，或点击此处选择本地视频</strong>
                        <span className="hh-xs hh-subtle">
                          支持 MP4 / MOV / MKV / AVI / WEBM，1:1 真实画幅比例播放与八向精准框选
                        </span>
                      </div>
                    )}
                  </div>
                )}

                {/* 独立视频播放控制条（彻底解决原本 video controls 被选框层拦截无法点击播放/拖进度条的问题） */}
                {activeItem?.previewUrl && (
                  <div
                    style={{
                      display: "flex",
                      alignItems: "center",
                      gap: 10,
                      padding: "7px 12px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--surface-2)",
                      border: "1px solid var(--border)",
                    }}
                  >
                    <Button
                      size="sm"
                      variant="primary"
                      icon={isPlaying ? <Pause size={13} /> : <Play size={13} />}
                      onClick={togglePlayVideo}
                    >
                      {isPlaying ? "暂停" : "播放"}
                    </Button>
                    <input
                      type="range"
                      min={0}
                      max={Math.max(0.1, duration)}
                      step={0.05}
                      value={Math.min(curTime, Math.max(0.1, duration))}
                      onChange={(e) => handleSeekVideo(Number(e.target.value))}
                      style={{ flex: 1, cursor: "pointer", accentColor: "var(--accent)" }}
                      aria-label="视频播放进度条"
                    />
                    <span className="hh-xs hh-mono" style={{ minWidth: 86, textAlign: "right" }}>
                      {fmtSec(curTime)} / {fmtSec(duration)}
                    </span>
                    <IconButton
                      size="sm"
                      label={isMuted ? "取消静音" : "静音"}
                      onClick={toggleMuteVideo}
                    >
                      {isMuted ? <VolumeX size={14} /> : <Volume2 size={14} />}
                    </IconButton>
                  </div>
                )}

                {videoLoadError && (
                  <div className="hh-xs" style={{ color: "var(--warning-text)" }}>
                    提示：{videoLoadError}
                  </div>
                )}

                {/* X / Y / 宽 / 高 精细微调滑块 */}
                <div className={s.formRow}>
                  <div className={s.rangeField}>
                    <div className={s.rangeHead}>
                      <span>X 横向位置</span>
                      <span className="hh-mono">{box.x}%</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={95}
                      value={box.x}
                      className={s.rangeInput}
                      onChange={(e) => updateBoxKey("x", Number(e.target.value))}
                    />
                  </div>
                  <div className={s.rangeField}>
                    <div className={s.rangeHead}>
                      <span>Y 纵向位置</span>
                      <span className="hh-mono">{box.y}%</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={95}
                      value={box.y}
                      className={s.rangeInput}
                      onChange={(e) => updateBoxKey("y", Number(e.target.value))}
                    />
                  </div>
                  <div className={s.rangeField}>
                    <div className={s.rangeHead}>
                      <span>擦除框宽度</span>
                      <span className="hh-mono">{box.width}%</span>
                    </div>
                    <input
                      type="range"
                      min={4}
                      max={100}
                      value={box.width}
                      className={s.rangeInput}
                      onChange={(e) => updateBoxKey("width", Number(e.target.value))}
                    />
                  </div>
                  <div className={s.rangeField}>
                    <div className={s.rangeHead}>
                      <span>擦除框高度</span>
                      <span className="hh-mono">{box.height}%</span>
                    </div>
                    <input
                      type="range"
                      min={3}
                      max={60}
                      value={box.height}
                      className={s.rangeInput}
                      onChange={(e) => updateBoxKey("height", Number(e.target.value))}
                    />
                  </div>
                </div>
              </div>
            </Panel>
          }
          output={
            <div className={s.benchOutput}>
              <Panel
                title="去字幕设置与批量队列"
                icon={<Sparkles />}
                actions={
                  <Button size="sm" variant="soft" icon={<Upload size={13} />} onClick={pickVideos} disabled={runningBatch}>
                    批量添加视频
                  </Button>
                }
              >
                <div className="hh-col hh-gap-4">
                  <Field label="输出画质" hint={activeStrengthInfo.desc}>
                    <Segmented<RepairStrength>
                      value={strength}
                      onChange={setStrength}
                      items={STRENGTH_ITEMS.map((it) => ({ value: it.value, label: it.label }))}
                    />
                  </Field>

                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between">
                      <span className="hh-small hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                        <ListVideo size={15} />
                        批量视频队列（共 {queue.length} 条{doneCount > 0 ? ` · 已完成 ${doneCount} 条` : ""}）
                      </span>
                      {doneCount > 0 && !runningBatch && (
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => setQueue((prev) => prev.filter((q) => q.status !== "done"))}
                        >
                          清理已完成
                        </Button>
                      )}
                    </div>

                    <div className="hh-row hh-gap-2">
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <PathPicker
                          mode="file"
                          size="sm"
                          value={localPathDraft}
                          onChange={(p) => {
                            setLocalPathDraft(p);
                            if (p.trim()) handleAddPathToQueue(p);
                          }}
                          filters={[{ name: "视频文件", extensions: ["mp4", "mov", "mkv", "avi", "webm", "m4v"] }]}
                          title="选择本机需要去字幕的视频文件"
                          placeholder="或点击浏览本机视频路径加入队列…"
                        />
                      </div>
                      {sandboxVideos.length > 0 && (
                        <Select
                          size="sm"
                          style={{ width: 148 }}
                          value=""
                          onChange={(e) => e.target.value && handleAddPathToQueue(e.target.value)}
                          placeholder="选用演示视频"
                          options={sandboxVideos.map((v) => ({ value: v.displayPath, label: v.name }))}
                        />
                      )}
                    </div>

                    {queue.length === 0 ? (
                      <EmptyState
                        compact
                        title="队列中还没有视频"
                        description="点击「批量添加视频」或直接把视频拖入左侧画面即可"
                      />
                    ) : (
                      <div
                        style={{
                          display: "flex",
                          flexDirection: "column",
                          gap: 6,
                          maxHeight: 220,
                          overflow: "auto",
                          padding: 6,
                          borderRadius: "var(--r-sm)",
                          background: "var(--surface-2)",
                          border: "1px solid var(--border)",
                        }}
                      >
                        {queue.map((item, idx) => {
                          const isSelected = activeItem?.id === item.id;
                          return (
                            <div
                              key={item.id}
                              onClick={() => {
                                setActiveId(item.id);
                                setPreviewMode(item.status === "done" ? "result" : "source");
                              }}
                              style={{
                                padding: "8px 10px",
                                borderRadius: "var(--r-sm)",
                                background: isSelected ? "var(--accent-soft)" : "var(--surface)",
                                border: isSelected ? "1px solid var(--accent)" : "1px solid var(--border)",
                                cursor: "pointer",
                                display: "flex",
                                alignItems: "center",
                                justifyContent: "space-between",
                                gap: 8,
                              }}
                            >
                              <div className="hh-row hh-gap-2" style={{ minWidth: 0, flex: 1 }}>
                                <span className="hh-xs hh-mono hh-subtle">#{idx + 1}</span>
                                <span className="hh-small hh-ellipsis" title={item.name}>
                                  {item.name}
                                </span>
                              </div>

                              <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                                {item.status === "done" ? (
                                  <Badge tone="success" icon={<CheckCircle2 size={10} />}>
                                    已完成
                                  </Badge>
                                ) : item.status === "processing" || item.status === "uploading" ? (
                                  <Badge tone="info">处理中…</Badge>
                                ) : item.status === "error" ? (
                                  <Badge tone="danger" title={item.errorText}>
                                    失败
                                  </Badge>
                                ) : (
                                  <Badge tone="neutral">待处理</Badge>
                                )}

                                {item.result?.outputStreamUrl && (
                                  <a
                                    href={resolveStreamUrl(item.result.outputStreamUrl)}
                                    download={baseFileName(item.result.outputDisplayPath || "无痕成片.mp4")}
                                    className="hh-icon-btn hh-icon-btn--sm"
                                    title="下载无痕去字幕成片"
                                  >
                                    <Download size={13} />
                                  </a>
                                )}

                                {!runningBatch && (
                                  <IconButton
                                    size="sm"
                                    label="移出队列"
                                    onClick={() => handleRemoveQueueItem(item.id)}
                                  >
                                    <Trash2 size={13} />
                                  </IconButton>
                                )}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>

                  <Field label="输出保存目录（保存一次永久记忆）" hint="留空自动保存至原视频同级无痕成片文件夹">
                    <PathPicker
                      mode="folder"
                      value={outputDir}
                      onChange={setOutputDir}
                      title="选择无痕去字幕成片输出目录"
                      placeholder="留空自动输出到原视频旁无痕成片目录"
                    />
                  </Field>

                  {(runningBatch || batchProgressPct > 0) && (
                    <div
                      style={{
                        padding: "10px 12px",
                        borderRadius: "var(--r-sm)",
                        background: "var(--surface-2)",
                        border: "1px solid var(--border)",
                        display: "flex",
                        flexDirection: "column",
                        gap: 6,
                      }}
                    >
                      <div className="hh-row hh-between hh-xs">
                        <span className="hh-strong">{batchStepLabel || "准备就绪"}</span>
                        <span className="hh-mono">{batchProgressPct}%</span>
                      </div>
                      <Progress
                        value={batchProgressPct}
                        tone={batchProgressPct >= 100 && !runningBatch ? "success" : undefined}
                      />
                    </div>
                  )}

                  <div className="hh-col hh-gap-2">
                    <Button
                      variant="primary"
                      size="lg"
                      block
                      icon={<Eraser size={16} />}
                      loading={runningBatch}
                      disabled={queue.length === 0}
                      onClick={() => void handleStartSubtitleRemoval()}
                    >
                      {runningBatch
                        ? "正在执行无痕去字幕…"
                        : pendingCount > 1
                          ? `开始去字幕（批量 ${pendingCount} 条视频）`
                          : "开始去字幕"}
                    </Button>

                    {doneCount > 0 && (
                      <div className="hh-row hh-gap-2">
                        <Button
                          size="sm"
                          variant="soft"
                          block
                          icon={<FolderOpen size={14} />}
                          onClick={() => void handleOpenOutputFolder()}
                        >
                          打开输出目录
                        </Button>
                        {activeResultStream && (
                          <Button
                            size="sm"
                            variant="secondary"
                            block
                            icon={<Play size={14} />}
                            onClick={() => setPreviewMode("result")}
                          >
                            预览无痕成片
                          </Button>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              </Panel>
            </div>
          }
        />
      )}
    </Page>
  );
}
