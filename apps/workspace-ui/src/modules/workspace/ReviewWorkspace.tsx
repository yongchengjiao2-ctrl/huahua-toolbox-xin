import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from "react";
import {
  BookOpen,
  Camera,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Crosshair,
  Download,
  ExternalLink,
  FileText,
  Film,
  FolderOpen,
  Link2,
  MapPin,
  MessageSquarePlus,
  MonitorPlay,
  PanelLeftRightDashed,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Save,
  Scissors,
  Sparkles,
  Trash2,
  Upload,
  Waypoints,
  Wrench,
  X,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage, postDesktopShellMessage } from "@/core/desktop";
import { clsx, copyText, fmtBytes } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { navigate } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  IconButton,
  Input,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Segmented,
  Select,
  Tag,
  Textarea,
  prompt,
  toast,
} from "@/ui";
import { fmtLocal, safeHttpHref, uploadForm } from "./shared";
import ws from "./ws.module.css";
import s from "./ReviewWorkspace.module.css";

interface ReviewAnnotation {
  id: string;
  timestampMs: number;
  timestampSec?: number;
  frameNumber: number;
  timecode: string;
  category: string;
  severity?: "high" | "medium" | "low" | string;
  content: string;
  pinX?: number;
  pinY?: number;
  authorId: string;
  authorName: string;
  status: "pending_fix" | "fixed" | "approved" | string;
  statusLabel: string;
  revisionNote?: string;
  createdAt?: string;
}

interface ReviewSnapshot {
  id: string;
  timestampMs: number;
  timecode: string;
  url: string;
  localPath?: string;
  note?: string;
  createdAt?: string;
}

interface ReviewSession {
  id: string;
  dramaTitle: string;
  episodeLabel: string;
  videoPath?: string;
  localFolderPath?: string;
  feishuScriptUrl?: string;
  feishuFeedbackUrl?: string;
  mediaUrl?: string;
  fps: number;
  scriptText?: string;
  reviewDocText?: string;
  annotations?: ReviewAnnotation[];
  snapshots?: ReviewSnapshot[];
}

interface SandboxFile {
  name: string;
  displayPath: string;
  streamUrl: string;
  kind: string;
}

interface LocalVideoItem {
  name: string;
  relPath: string;
  fullPath: string;
  ext: string;
  sizeBytes: number;
  needsTranscode: boolean;
  streamUrl: string;
  rawStreamUrl: string;
}

interface PinExtraMeta {
  pinX?: number;
  pinY?: number;
  severity?: string;
}

type AnnFilter = "all" | "pending_fix" | "fixed" | "approved";
type RightViewMode = "dual" | "script" | "doc";

const LOCAL_SESSION_STORAGE_KEY = "huahua_review_local_session_v1";
const PIN_META_STORAGE_KEY = "huahua_review_pin_meta_v1";
const DOC_STORAGE_PREFIX = "huahua_review_doc_v1_";

const VIDEO_FILTERS = [
  { name: "全部视频格式", extensions: ["mp4", "mkv", "mov", "avi", "flv", "wmv", "m4v", "webm", "ts", "m2ts"] },
];

const CATEGORY_OPTIONS = [
  { value: "画面审片", label: "画面审片" },
  { value: "字幕文案", label: "字幕文案" },
  { value: "节奏剪辑", label: "节奏剪辑" },
  { value: "音效配音", label: "音效配音" },
  { value: "特效合成", label: "特效合成" },
];

const SEVERITY_OPTIONS = [
  { value: "high", label: "紧急必改" },
  { value: "medium", label: "常规修改" },
  { value: "low", label: "细节优化" },
];

const STATUS_OPTIONS = [
  { value: "pending_fix", label: "待修改" },
  { value: "fixed", label: "已返修" },
  { value: "approved", label: "核验通过" },
];

const QUICK_ISSUE_CHIPS = ["穿帮镜头", "字幕错字", "音画不同步", "画面卡顿/跳帧", "BGM卡点偏了", "配音情绪不符"];

const SPEED_OPTIONS = [0.5, 1, 1.5, 2] as const;

function fmtShortTimecode(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const totalSec = Math.floor(safe / 1000);
  const m = Math.floor(totalSec / 60);
  const sec = totalSec % 60;
  const tenth = Math.floor((safe % 1000) / 100);
  return `${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}.${tenth}`;
}

function fmtMMSSms(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const totalSec = Math.floor(safe / 1000);
  const m = Math.floor(totalSec / 60);
  const sec = totalSec % 60;
  const centi = Math.floor((safe % 1000) / 10);
  return `${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}.${String(centi).padStart(2, "0")}`;
}

function fmtMsClock(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const h = Math.floor(safe / 3600000);
  const m = Math.floor((safe % 3600000) / 60000);
  const sec = Math.floor((safe % 60000) / 1000);
  const rem = safe % 1000;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}.${String(rem).padStart(3, "0")}`;
}

function fmtSrtClock(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const h = Math.floor(safe / 3600000);
  const m = Math.floor((safe % 3600000) / 60000);
  const sec = Math.floor((safe % 60000) / 1000);
  const rem = safe % 1000;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")},${String(rem).padStart(3, "0")}`;
}

function statusTone(st: string): "warning" | "info" | "success" {
  if (st === "approved") return "success";
  if (st === "fixed") return "info";
  return "warning";
}

function statusLabelOf(st: string): string {
  if (st === "approved") return "核验通过";
  if (st === "fixed") return "已返修";
  return "待修改";
}

function markerColor(st: string): string {
  if (st === "approved") return "#16a34a";
  if (st === "fixed") return "#2563eb";
  return "#f59e0b";
}

function isAbsoluteLocalPath(p?: string): boolean {
  if (!p) return false;
  return /^[a-zA-Z]:[\\/]/.test(p) || p.startsWith("\\\\") || p.startsWith("/");
}

function needsAutoTranscode(p?: string): boolean {
  if (!p) return false;
  return /\.(mkv|avi|flv|wmv|ts|m2ts)$/i.test(p.trim());
}

function loadDefaultLocalSession(): ReviewSession {
  try {
    const raw = localStorage.getItem(LOCAL_SESSION_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as ReviewSession;
      if (parsed && parsed.id) return parsed;
    }
  } catch {
    /* ignore */
  }
  return {
    id: "local-default-review",
    dramaTitle: "默认审片工作台",
    episodeLabel: "第1集",
    fps: 30,
    scriptText: "",
    reviewDocText: "",
    annotations: [],
    snapshots: [],
  };
}

function loadPinMetaMap(): Record<string, PinExtraMeta> {
  try {
    const raw = localStorage.getItem(PIN_META_STORAGE_KEY);
    if (raw) return JSON.parse(raw) as Record<string, PinExtraMeta>;
  } catch {
    /* ignore */
  }
  return {};
}

function savePinMetaMap(next: Record<string, PinExtraMeta>) {
  try {
    localStorage.setItem(PIN_META_STORAGE_KEY, JSON.stringify(next));
  } catch {
    /* ignore */
  }
}

function downloadBlobText(filename: string, content: string, mime = "text/plain;charset=utf-8") {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function ReviewWorkspace({ tool }: ToolPageProps) {
  const activeWin = useIsActiveWindow();
  const inShell = isInDesktopShell();
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const localVideoFileInputRef = useRef<HTMLInputElement | null>(null);
  const scriptFileInputRef = useRef<HTMLInputElement | null>(null);
  const issueInputRef = useRef<HTMLInputElement | null>(null);
  const autoCreateTriedRef = useRef(false);

  const [localFallbackSess, setLocalFallbackSess] = useState<ReviewSession>(() => loadDefaultLocalSession());
  const [pinMetaMap, setPinMetaMap] = useState<Record<string, PinExtraMeta>>(() => loadPinMetaMap());

  const [activeId, setActiveId] = useState("");
  const [annFilter, setAnnFilter] = useState<AnnFilter>("all");
  const [rightView, setRightView] = useState<RightViewMode>("dual");
  const [selectedAnnId, setSelectedAnnId] = useState("");
  const [currentMs, setCurrentMs] = useState(0);
  const [durationMs, setDurationMs] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [playbackRate, setPlaybackRate] = useState<number>(1);

  // 本地浏览器文件直放 Blob URL（0ms 秒开任意本地视频）
  const [blobVideoUrl, setBlobVideoUrl] = useState("");
  const [blobVideoName, setBlobVideoName] = useState("");
  const [directPathInput, setDirectPathInput] = useState("");
  const [useAltMediaStream, setUseAltMediaStream] = useState(false);
  const [stageDragOver, setStageDragOver] = useState(false);

  // 画面点击打点标注模式
  const [pinMode, setPinMode] = useState(true);
  const [showAllPins, setShowAllPins] = useState(false);
  const [pendingPin, setPendingPin] = useState<{ x: number; y: number } | null>(null);

  // 右侧：剧本对照 + 修改意见总文档
  const [scriptText, setScriptText] = useState("");
  const [reviewDocText, setReviewDocText] = useState("");
  const [savingDoc, setSavingDoc] = useState(false);
  const [deletingAnnId, setDeletingAnnId] = useState("");

  // 一键导入时间轴弹窗
  const [timelineDialogOpen, setTimelineDialogOpen] = useState(false);
  const [jyDraftPath, setJyDraftPath] = useState("");
  const [importingTimeline, setImportingTimeline] = useState(false);

  // 本地全格式成片文件夹批量选片
  const [localFolder, setLocalFolder] = useState("");
  const [localVideos, setLocalVideos] = useState<LocalVideoItem[]>([]);
  const [activeLocalPath, setActiveLocalPath] = useState("");
  const [scanningFolder, setScanningFolder] = useState(false);
  const [capturing, setCapturing] = useState(false);
  const [exportingFmt, setExportingFmt] = useState("");

  // 飞书审片文档链接
  const [linksOpen, setLinksOpen] = useState(false);
  const [feishuScript, setFeishuScript] = useState("");
  const [feishuFeedback, setFeishuFeedback] = useState("");
  const [savingLinks, setSavingLinks] = useState(false);

  // 打点表单
  const [inputMs, setInputMs] = useState("0");
  const [category, setCategory] = useState("画面审片");
  const [severity, setSeverity] = useState("medium");
  const [content, setContent] = useState("");
  const [addingAnn, setAddingAnn] = useState(false);
  const [seeding, setSeeding] = useState(false);

  // 新建审片单弹窗
  const [createOpen, setCreateOpen] = useState(false);
  const [newDrama, setNewDrama] = useState("");
  const [newEp, setNewEp] = useState("第01集");
  const [newVideo, setNewVideo] = useState("");
  const [newFps, setNewFps] = useState("30");
  const [creating, setCreating] = useState(false);

  // Clean up blob video URL on replace/unmount
  useEffect(() => {
    return () => {
      if (blobVideoUrl) URL.revokeObjectURL(blobVideoUrl);
    };
  }, [blobVideoUrl]);

  const persistLocalSession = useCallback((updater: (prev: ReviewSession) => ReviewSession) => {
    setLocalFallbackSess((prev) => {
      const next = updater(prev);
      try {
        localStorage.setItem(LOCAL_SESSION_STORAGE_KEY, JSON.stringify(next));
      } catch {
        /* ignore */
      }
      return next;
    });
  }, []);

  const req = useAsync(async () => {
    const [revRes, sbRes] = await Promise.all([
      api<{ sessions: ReviewSession[] }>("/api/v1/studio/reviews", { skipAuthPrompt: true }).catch(() => ({
        sessions: [] as ReviewSession[],
      })),
      api<{ files: SandboxFile[] }>("/api/v1/sandbox/files", { skipAuthPrompt: true }).catch(() => ({
        files: [] as SandboxFile[],
      })),
    ]);
    return {
      sessions: revRes.sessions || [],
      videos: (sbRes.files || []).filter((f) => f.kind === "video"),
    };
  }, []);

  const sessions = req.data?.sessions || [];
  const videos = req.data?.videos || [];

  // Auto-create default backend session once if backend returned empty sessions list (Never blank on open!)
  useEffect(() => {
    if (req.loading || !req.data) return;
    if (sessions.length > 0) {
      if (!activeId || !sessions.some((x) => x.id === activeId)) {
        setActiveId(sessions[0].id);
      }
      return;
    }
    if (autoCreateTriedRef.current) return;
    autoCreateTriedRef.current = true;
    void api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
      method: "POST",
      skipAuthPrompt: true,
      body: {
        dramaTitle: "默认审片工作台",
        episodeLabel: "第1集",
        videoPath: videos[0]?.displayPath || "",
        fps: 30,
      },
    })
      .then((res) => {
        if (res?.session?.id) {
          setActiveId(res.session.id);
          void req.reload({ silent: true });
        }
      })
      .catch(() => {
        /* Fallback local session seamlessly takes over in Personal/Offline mode */
      });
  }, [req.loading, req.data, sessions, activeId, videos, req]);

  const backendSess = useMemo(() => sessions.find((x) => x.id === activeId) || sessions[0] || null, [sessions, activeId]);
  const sess: ReviewSession = backendSess || localFallbackSess;
  const isLocalFallback = !backendSess;
  const fps = sess.fps || 30;

  // Load scriptText & reviewDocText when active session switches
  useEffect(() => {
    if (sess.localFolderPath && !localFolder) {
      setLocalFolder(sess.localFolderPath);
    }
    setFeishuScript(sess.feishuScriptUrl || "");
    setFeishuFeedback(sess.feishuFeedbackUrl || "");

    let cachedScript = sess.scriptText || "";
    let cachedDoc = sess.reviewDocText || "";
    try {
      const localRaw = localStorage.getItem(`${DOC_STORAGE_PREFIX}${sess.id}`);
      if (localRaw) {
        const parsed = JSON.parse(localRaw) as { scriptText?: string; reviewDocText?: string };
        if (!cachedScript && parsed.scriptText) cachedScript = parsed.scriptText;
        if (!cachedDoc && parsed.reviewDocText) cachedDoc = parsed.reviewDocText;
      }
    } catch {
      /* ignore */
    }
    setScriptText(cachedScript);
    setReviewDocText(cachedDoc);
  }, [sess.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // 订阅桌面壳 LibVLC 原生播放器截屏/状态事件
  useEffect(() => {
    if (!inShell) return;
    const unsubCap = onDesktopMessage("review_player_capture", (msg) => {
      if (msg?.ok) {
        const ms = Number(msg.timestampMs || 0);
        setCurrentMs(ms);
        setInputMs(String(Math.round(ms)));
        toast.success(`原生播放器 Ctrl+1 水印截屏已复制剪贴板（${msg.timecode || fmtMsClock(ms)}）`, {
          duration: 5000,
        });
      }
    });
    const unsubState = onDesktopMessage("review_player_state", (msg) => {
      if (typeof msg?.timestampMs === "number" && msg.timestampMs > 0) {
        setCurrentMs(msg.timestampMs);
      }
    });
    return () => {
      unsubCap();
      unsubState();
    };
  }, [inShell]);

  const activeLocalItem = useMemo(
    () => localVideos.find((v) => v.fullPath === activeLocalPath) || null,
    [localVideos, activeLocalPath]
  );

  const effectivePath = directPathInput.trim() || sess.videoPath || "";

  const activeVideoUrl = useMemo(() => {
    if (blobVideoUrl) return blobVideoUrl;
    if (activeLocalItem) {
      return authMediaUrl(activeLocalItem.streamUrl);
    }
    if (effectivePath && /^https?:\/\//i.test(effectivePath)) {
      return effectivePath;
    }
    if (effectivePath && isAbsoluteLocalPath(effectivePath)) {
      if (useAltMediaStream) {
        return authMediaUrl(`/api/v1/media/stream?path=${encodeURIComponent(effectivePath)}`);
      }
      const trans = needsAutoTranscode(effectivePath) ? "&transcode=auto" : "";
      return authMediaUrl(`/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(effectivePath)}${trans}`);
    }
    if (sess.mediaUrl) return authMediaUrl(sess.mediaUrl);
    if (effectivePath) return authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(effectivePath)}`);
    if (videos[0]?.streamUrl) return authMediaUrl(videos[0].streamUrl);
    return "";
  }, [blobVideoUrl, activeLocalItem, effectivePath, useAltMediaStream, sess.mediaUrl, videos]);

  const resolvedNativeVideoPath =
    activeLocalPath || (effectivePath && isAbsoluteLocalPath(effectivePath) ? effectivePath : "");

  // Merge annotations with cached pin coordinates & sort chronologically for consistent #1, #2 numbering
  const annotations = useMemo<ReviewAnnotation[]>(() => {
    const raw = sess.annotations || [];
    return [...raw]
      .map((a) => {
        const meta = pinMetaMap[a.id] || pinMetaMap[`${sess.id}:${a.timestampMs}`];
        return {
          ...a,
          pinX: typeof a.pinX === "number" ? a.pinX : meta?.pinX,
          pinY: typeof a.pinY === "number" ? a.pinY : meta?.pinY,
          severity: a.severity || meta?.severity,
        };
      })
      .sort((a, b) => a.timestampMs - b.timestampMs);
  }, [sess.annotations, sess.id, pinMetaMap]);

  const annIndexMap = useMemo(() => {
    const map = new Map<string, number>();
    annotations.forEach((a, idx) => map.set(a.id, idx + 1));
    return map;
  }, [annotations]);

  const annCounts = useMemo(() => {
    let pending = 0;
    let fixed = 0;
    let approved = 0;
    for (const a of annotations) {
      if (a.status === "approved") approved++;
      else if (a.status === "fixed") fixed++;
      else pending++;
    }
    return { all: annotations.length, pending, fixed, approved };
  }, [annotations]);

  const visibleAnnotations = useMemo(() => {
    if (annFilter === "all") return annotations;
    return annotations.filter((a) => a.status === annFilter);
  }, [annotations, annFilter]);

  // Pins overlaid on the video frame (within ±1.5s of playhead, or selected, or showAllPins)
  const activeFramePins = useMemo(() => {
    return annotations.filter((a) => {
      if (typeof a.pinX !== "number" || typeof a.pinY !== "number") return false;
      if (showAllPins) return true;
      if (selectedAnnId === a.id) return true;
      return Math.abs(currentMs - a.timestampMs) <= 1500;
    });
  }, [annotations, showAllPins, selectedAnnId, currentMs]);

  const timelineSpanMs = useMemo(() => {
    if (durationMs > 0) return durationMs;
    const maxAnn = annotations.reduce((acc, a) => Math.max(acc, a.timestampMs), 0);
    return Math.max(60000, maxAnn + 5000);
  }, [durationMs, annotations]);

  const seekToMs = useCallback(
    (ms: number) => {
      const clamped = Math.max(0, ms);
      const v = videoRef.current;
      if (v && Number.isFinite(v.duration)) {
        v.currentTime = Math.min(v.duration || clamped / 1000, clamped / 1000);
        v.pause();
      }
      if (inShell && resolvedNativeVideoPath) {
        postDesktopShellMessage({
          type: "review_player_seek",
          action: "review_player_seek",
          timestampMs: Math.round(clamped),
        });
      }
      setCurrentMs(clamped);
      setInputMs(String(Math.round(clamped)));
    },
    [inShell, resolvedNativeVideoPath]
  );

  const stepFrame = useCallback(
    (deltaFrames: number) => {
      const v = videoRef.current;
      const stepMs = (deltaFrames / Math.max(1, fps)) * 1000;
      if (!v) {
        const nextMs = Math.max(0, currentMs + Math.round(stepMs));
        setCurrentMs(nextMs);
        setInputMs(String(nextMs));
        return;
      }
      v.pause();
      const nextSec = Math.max(0, Math.min(v.duration || 999999, (v.currentTime || 0) + stepMs / 1000));
      v.currentTime = nextSec;
      const ms = Math.round(nextSec * 1000);
      setCurrentMs(ms);
      setInputMs(String(ms));
    },
    [fps, currentMs]
  );

  const stepSeconds = useCallback(
    (deltaSec: number) => {
      seekToMs(currentMs + deltaSec * 1000);
    },
    [currentMs, seekToMs]
  );

  const handleSetSpeed = (rate: number) => {
    setPlaybackRate(rate);
    if (videoRef.current) {
      videoRef.current.playbackRate = rate;
    }
  };

  const togglePlay = useCallback(() => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) {
      v.playbackRate = playbackRate;
      void v.play();
    } else {
      v.pause();
    }
  }, [playbackRate]);

  const handleLoadLocalVideoFile = (file: File | null) => {
    if (!file) return;
    if (blobVideoUrl) URL.revokeObjectURL(blobVideoUrl);
    const nextBlobUrl = URL.createObjectURL(file);
    setBlobVideoUrl(nextBlobUrl);
    setBlobVideoName(file.name);
    const nativePath = String((file as unknown as { path?: string }).path || "");
    if (nativePath) {
      setDirectPathInput(nativePath);
    }
    setCurrentMs(0);
    setInputMs("0");
    toast.success(`已载入本地视频「${file.name}」，点击画面任意位置即可打点标注`);
  };

  const handleVideoStageDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setStageDragOver(false);
    const file = e.dataTransfer?.files?.[0] || null;
    if (file) {
      handleLoadLocalVideoFile(file);
    }
  };

  // 点击视频画面直接打点：记录精确时间码 + 归一化坐标 (0..100%) 并聚焦问题输入框
  const handleVideoFrameClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!pinMode) return;
    const rect = e.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const x = Math.max(1, Math.min(99, Math.round(((e.clientX - rect.left) / rect.width) * 100)));
    const y = Math.max(1, Math.min(99, Math.round(((e.clientY - rect.top) / rect.height) * 100)));

    const v = videoRef.current;
    if (v && !v.paused) v.pause();
    const ms = v ? Math.round((v.currentTime || 0) * 1000) : currentMs;
    setCurrentMs(ms);
    setInputMs(String(ms));
    setPendingPin({ x, y });

    window.setTimeout(() => {
      issueInputRef.current?.focus();
    }, 20);
  };

  /** Ctrl+1 带时间码水印截屏：复制到剪贴板并上传保存至当前审片单 */
  const handleCaptureWatermarkFrame = useCallback(async () => {
    if (capturing) return;
    const v = videoRef.current;
    if (!v || !v.videoWidth || !v.videoHeight) {
      if (inShell && resolvedNativeVideoPath) {
        postDesktopShellMessage({ type: "review_player_capture", action: "review_player_capture" });
        toast.info("已通知原生 LibVLC 播放器执行 Ctrl+1 带水印截屏");
        return;
      }
      toast.warning("当前播放器尚无有效视频帧可截取");
      return;
    }

    setCapturing(true);
    try {
      v.pause();
      const ms = Math.round((v.currentTime || 0) * 1000);
      const tc = fmtMsClock(ms);
      const frameNum = Math.round((ms / 1000) * fps);
      setCurrentMs(ms);
      setInputMs(String(ms));

      const canvas = document.createElement("canvas");
      canvas.width = v.videoWidth;
      canvas.height = v.videoHeight;
      const ctx = canvas.getContext("2d");
      if (!ctx) throw new Error("Canvas 2D 上下文初始化失败");
      ctx.drawImage(v, 0, 0, canvas.width, canvas.height);

      const barH = Math.max(48, Math.round(canvas.height * 0.085));
      ctx.fillStyle = "rgba(12, 12, 14, 0.78)";
      ctx.fillRect(0, canvas.height - barH, canvas.width, barH);

      const epLabel =
        blobVideoName || activeLocalItem?.name || `${sess.dramaTitle}_${sess.episodeLabel}`;
      const fontSize = Math.max(18, Math.round(canvas.width * 0.022));
      ctx.font = `600 ${fontSize}px "Microsoft YaHei UI", sans-serif`;
      ctx.fillStyle = "#ffffff";
      ctx.textBaseline = "middle";
      ctx.fillText(
        `${epLabel}    ${tc}  (F${frameNum})`,
        Math.max(16, Math.round(canvas.width * 0.018)),
        canvas.height - barH / 2
      );

      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
      if (!blob) throw new Error("生成 PNG 截帧失败");

      let copied = false;
      try {
        const ClipItem = (window as unknown as { ClipboardItem?: typeof ClipboardItem }).ClipboardItem;
        if (navigator.clipboard && typeof navigator.clipboard.write === "function" && ClipItem) {
          await navigator.clipboard.write([new ClipItem({ "image/png": blob })]);
          copied = true;
        }
      } catch {
        /* fallback when clipboard permission restricted */
      }

      if (backendSess) {
        const fileName = `capture_${ms}ms_F${frameNum}.png`;
        await uploadForm(
          "/api/v1/studio/reviews/snapshot",
          { sessionId: backendSess.id, timestampMs: String(ms), note: `Ctrl+1 水印截帧 ${tc}` },
          blob,
          fileName
        ).catch(() => undefined);
        await req.reload({ silent: true });
      }

      toast.success(
        copied
          ? `已截帧加水印并复制剪贴板（${tc} · F${frameNum}）`
          : `已保存带时间码水印截帧（${tc} · F${frameNum}）`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCapturing(false);
    }
  }, [capturing, inShell, resolvedNativeVideoPath, fps, blobVideoName, activeLocalItem, sess, backendSess, req]);

  // 窗口激活时支持 Ctrl+1 水印截屏、空格播放暂停、左右键逐帧
  useEffect(() => {
    if (!activeWin) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && (e.code === "Digit1" || e.code === "Numpad1" || e.key === "1")) {
        e.preventDefault();
        void handleCaptureWatermarkFrame();
        return;
      }
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el?.isContentEditable) return;
      if (!videoRef.current) return;
      if (e.code === "Space") {
        e.preventDefault();
        togglePlay();
      } else if (e.key === "ArrowLeft" || e.key === ",") {
        e.preventDefault();
        stepFrame(-1);
      } else if (e.key === "ArrowRight" || e.key === ".") {
        e.preventDefault();
        stepFrame(1);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [activeWin, stepFrame, togglePlay, handleCaptureWatermarkFrame]);

  async function ensureBackendSessionId(): Promise<string | null> {
    if (backendSess) return backendSess.id;
    try {
      const created = await api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
        method: "POST",
        skipAuthPrompt: true,
        body: {
          dramaTitle: sess.dramaTitle || "默认审片工作台",
          episodeLabel: sess.episodeLabel || "第1集",
          videoPath: effectivePath,
          fps,
        },
      });
      if (created?.session?.id) {
        setActiveId(created.session.id);
        await req.reload({ silent: true });
        return created.session.id;
      }
    } catch {
      /* offline / personal fallback */
    }
    return null;
  }

  async function handleScanLocalFolder(folderOverride?: string) {
    const target = (folderOverride ?? localFolder).trim();
    if (!target) {
      toast.warning("请先选择本机或局域网成片目录");
      return;
    }
    setScanningFolder(true);
    try {
      const res = await api<{ folder: string; videos: LocalVideoItem[]; count: number }>(
        `/api/v1/studio/reviews/local-folder${qs({ folder: target })}`
      );
      setLocalFolder(res.folder || target);
      setLocalVideos(res.videos || []);
      if (res.videos?.length) {
        setBlobVideoUrl("");
        setActiveLocalPath(res.videos[0].fullPath);
        toast.success(`已扫描载入 ${res.videos.length} 个全格式成片`);
      } else {
        setActiveLocalPath("");
        toast.info("该文件夹下未找到常见视频文件");
      }
      if (backendSess && res.folder) {
        await api("/api/v1/studio/reviews/links", {
          method: "POST",
          body: {
            sessionId: backendSess.id,
            feishuScriptUrl: feishuScript,
            feishuFeedbackUrl: feishuFeedback,
            localFolderPath: res.folder,
            videoPath: res.videos?.[0]?.fullPath || "",
          },
        }).catch(() => undefined);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setScanningFolder(false);
    }
  }

  function handleOpenNativeVlcPlayer() {
    if (!inShell) {
      toast.info("原生 LibVLC 软解播放器需在花花 Windows 桌面客户端中使用；当前已启用内置分屏审片播放器。");
      return;
    }
    postDesktopShellMessage({
      type: "open_review_player",
      action: "open_review_player",
      mode: "window",
      videoPath: resolvedNativeVideoPath,
      folderPath: localFolder,
      dramaTitle: sess.dramaTitle || "花花审片",
    });
    toast.success("已启动原生 LibVLC 软解审片播放器");
  }

  function handleDockJianying() {
    if (!inShell) {
      toast.info("剪映并排停靠联动需在花花桌面客户端中使用。");
      return;
    }
    postDesktopShellMessage({
      type: "review_player_dock_jianying",
      action: "review_player_dock_jianying",
    });
    toast.info("正在将审片播放器与剪映专业版左右并排停靠…");
  }

  function buildMarkdownReport(overrideDoc?: string): string {
    const docBody = (overrideDoc ?? reviewDocText).trim();
    const lines: string[] = [
      `# 《${sess.dramaTitle}》${sess.episodeLabel} · 审片修改报告`,
      "",
      `- 导出时间：${new Date().toLocaleString()}`,
      `- 帧率：${fps} FPS`,
      `- 节点总数：${annotations.length} 条（待修改 ${annCounts.pending} / 已返修 ${annCounts.fixed} / 已通过 ${annCounts.approved}）`,
      "",
    ];
    if (docBody) {
      lines.push("## 一、总体修改意见", "", docBody, "");
    }
    lines.push("## 二、时间轴逐帧打点清单", "");
    if (annotations.length === 0) {
      lines.push("（暂无时间轴打点记录）", "");
    } else {
      annotations.forEach((a, idx) => {
        const coord =
          typeof a.pinX === "number" && typeof a.pinY === "number"
            ? ` · @坐标(${Math.round(a.pinX)}%, ${Math.round(a.pinY)}%)`
            : "";
        lines.push(
          `${idx + 1}. **[${fmtShortTimecode(a.timestampMs)} / F${a.frameNumber || Math.round((a.timestampMs / 1000) * fps)}]** [${a.statusLabel || statusLabelOf(a.status)}] [${a.category}]${coord} — ${a.content}${
            a.revisionNote ? `（返修说明：${a.revisionNote}）` : ""
          }`
        );
      });
      lines.push("");
    }
    if (scriptText.trim()) {
      lines.push("## 三、剧本对照摘录", "", scriptText.trim(), "");
    }
    return lines.join("\n");
  }

  async function handleExportReport(format: "md" | "html" | "csv" | "docx") {
    if (format === "md") {
      const md = buildMarkdownReport();
      downloadBlobText(`${sess.dramaTitle}_${sess.episodeLabel}_审片报告.md`, md, "text/markdown;charset=utf-8");
      toast.success("已导出审片报告 (.MD)");
      return;
    }
    if (!backendSess) {
      const md = buildMarkdownReport();
      downloadBlobText(`${sess.dramaTitle}_${sess.episodeLabel}_审片报告.md`, md, "text/markdown;charset=utf-8");
      toast.info("离线/个人模式已为您导出 Markdown 格式审片报告");
      return;
    }
    setExportingFmt(format);
    try {
      await downloadFile(
        `/api/v1/studio/reviews/export${qs({ sessionId: backendSess.id, format })}`,
        `${sess.dramaTitle}_${sess.episodeLabel}_审片批注.${format}`
      );
      toast.success(`审片批注报告 (.${format.toUpperCase()}) 已导出`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingFmt("");
    }
  }

  async function handleSaveDocs(nextScript?: string, nextReviewDoc?: string, silent = false) {
    const sText = nextScript !== undefined ? nextScript : scriptText;
    const rText = nextReviewDoc !== undefined ? nextReviewDoc : reviewDocText;
    setSavingDoc(true);
    try {
      localStorage.setItem(
        `${DOC_STORAGE_PREFIX}${sess.id}`,
        JSON.stringify({ scriptText: sText, reviewDocText: rText })
      );
      if (isLocalFallback) {
        persistLocalSession((prev) => ({ ...prev, scriptText: sText, reviewDocText: rText }));
      }
      const sid = backendSess?.id || (await ensureBackendSessionId());
      if (sid) {
        localStorage.setItem(
          `${DOC_STORAGE_PREFIX}${sid}`,
          JSON.stringify({ scriptText: sText, reviewDocText: rText })
        );
        await api("/api/v1/studio/reviews/doc", {
          method: "POST",
          skipAuthPrompt: true,
          body: {
            sessionId: sid,
            scriptText: sText,
            reviewDocText: rText,
          },
        }).catch(() => {
          /* LocalStorage fallback already saved if backend endpoint returns 404 */
        });
      }
      if (!silent) toast.success("剧本对照与审片修改文档已保存");
    } finally {
      setSavingDoc(false);
    }
  }

  const handleCompileNodesToDoc = () => {
    if (annotations.length === 0) {
      toast.warning("当前还没有时间轴打点记录，请先点击画面或时间轴添加审片问题");
      return;
    }
    const summaryLines = annotations.map((a, idx) => {
      const coord =
        typeof a.pinX === "number" && typeof a.pinY === "number"
          ? ` @坐标(${Math.round(a.pinX)}%, ${Math.round(a.pinY)}%)`
          : "";
      const sev = a.severity === "high" ? "【紧急】" : a.severity === "low" ? "【优化】" : "";
      return `#${idx + 1} [${fmtShortTimecode(a.timestampMs)}] ${sev}[${a.category}]${coord} ${a.content}（状态：${a.statusLabel || statusLabelOf(a.status)}）`;
    });
    const compiled = [
      `《${sess.dramaTitle}》${sess.episodeLabel} 修改意见汇总（共 ${annotations.length} 处）：`,
      ...summaryLines,
    ].join("\n");
    setReviewDocText(compiled);
    void handleSaveDocs(scriptText, compiled, true);
    toast.success(`已将 ${annotations.length} 个时间轴打点汇总生成修改总文档`);
  };

  const handleImportScriptFile = (file: File | null) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const txt = String(reader.result || "");
      setScriptText(txt);
      void handleSaveDocs(txt, reviewDocText, true);
      toast.success(`已导入剧本文档「${file.name}」`);
    };
    reader.onerror = () => toast.error("读取剧本文档失败");
    reader.readAsText(file, "utf-8");
  };

  async function handleSaveFeishuLinks() {
    if (!backendSess) {
      persistLocalSession((prev) => ({
        ...prev,
        feishuScriptUrl: feishuScript.trim(),
        feishuFeedbackUrl: feishuFeedback.trim(),
        localFolderPath: localFolder.trim(),
      }));
      setLinksOpen(false);
      toast.success("审片文档链接已保存在本地");
      return;
    }
    setSavingLinks(true);
    try {
      await api("/api/v1/studio/reviews/links", {
        method: "POST",
        body: {
          sessionId: backendSess.id,
          feishuScriptUrl: feishuScript.trim(),
          feishuFeedbackUrl: feishuFeedback.trim(),
          localFolderPath: localFolder.trim(),
        },
      });
      setLinksOpen(false);
      toast.success("飞书审片文档链接已保存");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingLinks(false);
    }
  }

  function captureCurrentTime() {
    const v = videoRef.current;
    const ms = Math.round(((v && v.currentTime) || 0) * 1000);
    setCurrentMs(ms);
    setInputMs(String(ms));
    issueInputRef.current?.focus();
  }

  async function handleSeedSandbox() {
    setSeeding(true);
    try {
      await api("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
      toast.success("已在专属沙箱生成标准演示成片素材");
      setBlobVideoUrl("");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSeeding(false);
    }
  }

  async function handleCreateSession() {
    const title = newDrama.trim() || "新审片剧目";
    const ep = newEp.trim() || "第01集";
    const nextFps = Math.max(1, Number(newFps || 30));
    setCreating(true);
    try {
      const res = await api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
        method: "POST",
        body: {
          dramaTitle: title,
          episodeLabel: ep,
          videoPath: newVideo.trim(),
          fps: nextFps,
        },
      });
      setCreateOpen(false);
      setNewDrama("");
      setActiveLocalPath("");
      if (newVideo.trim()) setDirectPathInput(newVideo.trim());
      await req.reload({ silent: true });
      if (res.session?.id) setActiveId(res.session.id);
      toast.success("审片单已创建");
    } catch {
      // Seamless local fallback creation in Personal / Offline mode
      const fallback: ReviewSession = {
        id: `local-${Date.now()}`,
        dramaTitle: title,
        episodeLabel: ep,
        videoPath: newVideo.trim(),
        fps: nextFps,
        annotations: [],
        snapshots: [],
      };
      setLocalFallbackSess(fallback);
      try {
        localStorage.setItem(LOCAL_SESSION_STORAGE_KEY, JSON.stringify(fallback));
      } catch {
        /* ignore */
      }
      if (newVideo.trim()) setDirectPathInput(newVideo.trim());
      setCreateOpen(false);
      toast.success("已在本地创建审片工作台");
    } finally {
      setCreating(false);
    }
  }

  async function handleAddAnnotation() {
    if (!content.trim()) {
      toast.warning("请填写在此时间点发现的问题或修改意见");
      issueInputRef.current?.focus();
      return;
    }
    const v = videoRef.current;
    const rawMs = inputMs.trim() !== "" ? Number(inputMs) : Math.round(((v && v.currentTime) || 0) * 1000);
    const safeMs = Math.max(0, Number.isFinite(rawMs) ? Math.round(rawMs) : 0);
    const safeSec = Math.round((safeMs / 1000) * 1000) / 1000;
    const frameNumber = Math.round(safeSec * fps);
    const pinX = pendingPin?.x;
    const pinY = pendingPin?.y;

    setAddingAnn(true);
    try {
      const sid = backendSess?.id || (await ensureBackendSessionId());
      if (sid) {
        const res = await api<{ session?: ReviewSession; annotation?: ReviewAnnotation }>(
          "/api/v1/studio/reviews/annotate",
          {
            method: "POST",
            body: {
              sessionId: sid,
              timestampMs: safeMs,
              timestampSec: safeSec,
              pinX,
              pinY,
              severity,
              category,
              content: content.trim(),
            },
          }
        );
        const createdId = res?.annotation?.id;
        if (typeof pinX === "number" && typeof pinY === "number") {
          const nextMap: Record<string, PinExtraMeta> = {
            ...pinMetaMap,
            [`${sid}:${safeMs}`]: { pinX, pinY, severity },
            ...(createdId ? { [createdId]: { pinX, pinY, severity } } : {}),
          };
          setPinMetaMap(nextMap);
          savePinMetaMap(nextMap);
        }
        setContent("");
        setPendingPin(null);
        if (createdId) setSelectedAnnId(createdId);
        toast.success(
          typeof pinX === "number"
            ? `已记录画面打点 [${fmtShortTimecode(safeMs)}] @(${pinX}%, ${pinY}%)`
            : `已记录时间轴打点 [${fmtShortTimecode(safeMs)}]`
        );
        await req.reload({ silent: true });
        return;
      }

      // Personal / Offline mode local annotation
      const localAnn: ReviewAnnotation = {
        id: `ann_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
        timestampMs: safeMs,
        timestampSec: safeSec,
        frameNumber,
        timecode: fmtMsClock(safeMs),
        category,
        severity,
        content: content.trim(),
        pinX,
        pinY,
        authorId: "local",
        authorName: "本机审片",
        status: "pending_fix",
        statusLabel: "待修改",
        createdAt: new Date().toISOString(),
      };
      persistLocalSession((prev) => ({
        ...prev,
        annotations: [...(prev.annotations || []), localAnn],
      }));
      setSelectedAnnId(localAnn.id);
      setContent("");
      setPendingPin(null);
      toast.success(`已记录打点批注 [${fmtShortTimecode(safeMs)}]`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAddingAnn(false);
    }
  }

  async function handleDeleteAnnotation(ann: ReviewAnnotation) {
    setDeletingAnnId(ann.id);
    try {
      if (backendSess) {
        await api("/api/v1/studio/reviews/annotate/delete", {
          method: "POST",
          body: {
            sessionId: backendSess.id,
            annotationId: ann.id,
          },
        });
        await req.reload({ silent: true });
      } else {
        persistLocalSession((prev) => ({
          ...prev,
          annotations: (prev.annotations || []).filter((x) => x.id !== ann.id),
        }));
      }
      if (selectedAnnId === ann.id) setSelectedAnnId("");
      toast.success("已删除该打点批注");
    } catch (e) {
      toast.error("删除批注失败：" + errMsg(e));
    } finally {
      setDeletingAnnId("");
    }
  }

  async function handleUpdateStatus(ann: ReviewAnnotation, nextStatus: string, revisionNote?: string) {
    if (!backendSess) {
      persistLocalSession((prev) => ({
        ...prev,
        annotations: (prev.annotations || []).map((item) =>
          item.id === ann.id
            ? {
                ...item,
                status: nextStatus,
                statusLabel: statusLabelOf(nextStatus),
                revisionNote: revisionNote ?? item.revisionNote,
              }
            : item
        ),
      }));
      toast.success("状态已更新");
      return;
    }
    try {
      await api("/api/v1/studio/reviews/status", {
        method: "POST",
        body: {
          sessionId: backendSess.id,
          annotationId: ann.id,
          status: nextStatus,
          revisionNote: revisionNote ?? ann.revisionNote ?? "",
        },
      });
      toast.success("返修核验状态已更新");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleEditRevisionNote(ann: ReviewAnnotation) {
    const val = await prompt({
      title: `返修说明 · ${fmtShortTimecode(ann.timestampMs)}`,
      message: ann.content,
      defaultValue: ann.revisionNote || "",
      placeholder: "记录修改方案或已返修版本号…",
      multiline: true,
    });
    if (val === null) return;
    await handleUpdateStatus(ann, ann.status, val.trim());
  }

  // 构建标准化时间轴标记数组并写入 sessionStorage/localStorage 供花花剪辑直接读取
  const buildTimelineMarkersPayload = useCallback(() => {
    return {
      sessionId: sess.id,
      dramaTitle: sess.dramaTitle,
      episodeLabel: sess.episodeLabel,
      videoPath: resolvedNativeVideoPath || effectivePath,
      fps,
      exportedAt: new Date().toISOString(),
      markers: annotations.map((a, idx) => ({
        index: idx + 1,
        id: a.id,
        timestampMs: a.timestampMs,
        timestampSec: Math.round((a.timestampMs / 1000) * 1000) / 1000,
        timecode: a.timecode || fmtMsClock(a.timestampMs),
        category: a.category,
        status: a.status,
        pinX: a.pinX,
        pinY: a.pinY,
        label: `#${idx + 1} [${a.category}] ${a.content}`,
        content: a.content,
      })),
    };
  }, [sess.id, sess.dramaTitle, sess.episodeLabel, resolvedNativeVideoPath, effectivePath, fps, annotations]);

  const handleImportToTimeline = async (target: "huahua" | "jianying", jumpToEditor = false) => {
    if (annotations.length === 0) {
      toast.warning("当前尚无审片标注节点，请先在视频画面或时间轴上打点");
      return;
    }

    const backendTarget = target === "huahua" ? "huahua_edit" : "jianying_draft";
    const payload = buildTimelineMarkersPayload();
    try {
      sessionStorage.setItem("huahua_review_timeline_markers", JSON.stringify(payload));
      localStorage.setItem("huahua_review_timeline_markers", JSON.stringify(payload));
    } catch {
      /* ignore storage quota */
    }

    setImportingTimeline(true);
    try {
      const sid = backendSess?.id || (await ensureBackendSessionId()) || sess.id;
      const expRes = await api<{
        ok?: boolean;
        projectId?: string;
        draftDir?: string;
        draftName?: string;
        markerCount?: number;
        message?: string;
      }>("/api/v1/studio/reviews/export-timeline", {
        method: "POST",
        skipAuthPrompt: true,
        body: {
          sessionId: sid,
          target: backendTarget,
          draftDir: jyDraftPath.trim() || undefined,
          draftPath: jyDraftPath.trim() || undefined,
          markers: payload.markers,
        },
      }).catch((err) => {
        if (target === "jianying") throw err;
        return null;
      });

      if (target === "huahua") {
        toast.success(expRes?.message || `已将 ${annotations.length} 个审片节点导入花花剪辑时间轴`);
        setTimelineDialogOpen(false);
        if (jumpToEditor) {
          navigate("video-editor");
        }
      } else {
        toast.success(
          expRes?.message ||
            `已将 ${annotations.length} 个审片节点写入剪映草稿${expRes?.draftDir ? `：${expRes.draftDir}` : ""}`
        );
        setTimelineDialogOpen(false);
      }
    } catch (e) {
      toast.error("写入时间轴失败：" + errMsg(e));
    } finally {
      setImportingTimeline(false);
    }
  };

  const handleDownloadMarkerFile = (fmt: "srt" | "json" | "edl") => {
    if (annotations.length === 0) {
      toast.warning("当前尚无审片标注节点可导出");
      return;
    }
    const baseName = `${sess.dramaTitle}_${sess.episodeLabel}_审片时间轴节点`;
    if (fmt === "json") {
      const json = JSON.stringify(buildTimelineMarkersPayload(), null, 2);
      downloadBlobText(`${baseName}.json`, json, "application/json;charset=utf-8");
      toast.success("已导出时间轴标记 JSON 文件");
      return;
    }
    if (fmt === "srt") {
      const blocks = annotations.map((a, idx) => {
        const start = fmtSrtClock(a.timestampMs);
        const end = fmtSrtClock(a.timestampMs + 2000);
        const coord =
          typeof a.pinX === "number" && typeof a.pinY === "number"
            ? ` @(${Math.round(a.pinX)}%,${Math.round(a.pinY)}%)`
            : "";
        return `${idx + 1}\n${start} --> ${end}\n[审片#${idx + 1}·${a.category}]${coord} ${a.content}`;
      });
      downloadBlobText(`${baseName}.srt`, blocks.join("\n\n") + "\n", "text/plain;charset=utf-8");
      toast.success("已导出 .SRT 审片标记轨（可直接拖入剪映/PR时间轴对齐问题帧）");
      return;
    }
    // CMX 3600 EDL with markers
    const edlLines = [`TITLE: ${sess.dramaTitle}_${sess.episodeLabel}_REVIEW`, "FCM: NON-DROP FRAME", ""];
    annotations.forEach((a, idx) => {
      const totalFrames = Math.max(0, Math.round((a.timestampMs / 1000) * fps));
      const ff = totalFrames % fps;
      const totalSec = Math.floor(totalFrames / fps);
      const ss = totalSec % 60;
      const mm = Math.floor(totalSec / 60) % 60;
      const hh = Math.floor(totalSec / 3600);
      const tc = [hh, mm, ss, ff].map((n) => String(n).padStart(2, "0")).join(":");
      const tcEnd = [hh, mm, ss, Math.min(fps - 1, ff + 1)].map((n) => String(n).padStart(2, "0")).join(":");
      edlLines.push(
        `${String(idx + 1).padStart(3, "0")}  AX       V     C        ${tc} ${tcEnd} ${tc} ${tcEnd}`,
        `* FROM CLIP NAME: REVIEW_NODE_${idx + 1}`,
        `* COMMENT: [${a.category}] ${a.content}`,
        ""
      );
    });
    downloadBlobText(`${baseName}.edl`, edlLines.join("\n"), "text/plain;charset=utf-8");
    toast.success("已导出 .EDL 审片时间轴标记文件");
  };

  const currentFrame = Math.round((currentMs / 1000) * fps);
  const sessionOptions = useMemo(() => {
    if (sessions.length > 0) {
      return sessions.map((x) => ({
        value: x.id,
        label: `《${x.dramaTitle}》${x.episodeLabel}（${x.annotations?.length || 0} 个打点）`,
      }));
    }
    return [
      {
        value: localFallbackSess.id,
        label: `《${localFallbackSess.dramaTitle}》${localFallbackSess.episodeLabel}（${annotations.length} 个打点）`,
      },
    ];
  }, [sessions, localFallbackSess, annotations.length]);

  return (
    <Page width="full" className={ws.cq}>
      {/* Hidden local video & script file inputs */}
      <input
        ref={localVideoFileInputRef}
        type="file"
        hidden
        accept="video/*,.mp4,.mov,.mkv,.webm,.avi,.m4v"
        onChange={(e) => {
          const f = e.target.files?.[0] || null;
          e.target.value = "";
          handleLoadLocalVideoFile(f);
        }}
      />
      <input
        ref={scriptFileInputRef}
        type="file"
        hidden
        accept=".txt,.md,.markdown,text/plain,text/markdown"
        onChange={(e) => {
          const f = e.target.files?.[0] || null;
          e.target.value = "";
          handleImportScriptFile(f);
        }}
      />

      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="左屏视频逐帧审片与画面坐标打点 + 右屏剧本实时对照 & 修改总文档 + 一键将标注节点导入花花剪辑/剪映时间轴"
        actions={
          <>
            <Button
              variant="soft"
              icon={<Upload size={14} />}
              onClick={() => localVideoFileInputRef.current?.click()}
            >
              选择本地视频直放
            </Button>
            {inShell && (
              <>
                <Button icon={<MonitorPlay size={14} />} onClick={handleOpenNativeVlcPlayer}>
                  LibVLC 软解
                </Button>
                <Button icon={<PanelLeftRightDashed size={14} />} onClick={handleDockJianying}>
                  剪映并排停靠
                </Button>
              </>
            )}
            <Button icon={<Sparkles size={14} />} loading={seeding} onClick={handleSeedSandbox}>
              沙箱样片
            </Button>
            <Button icon={<RefreshCw size={14} />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button variant="primary" icon={<Plus size={14} />} onClick={() => setCreateOpen(true)}>
              新建审片单
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 顶部工作台快速切换条：审片单选择 + 本地文件/文件夹载入 + 飞书文档 + 多格式报告导出 */}
        <div className={s.topSessionStrip}>
          <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center", flex: 1, minWidth: 280 }}>
            <Select
              size="sm"
              style={{ minWidth: 240, maxWidth: 340 }}
              value={sess.id}
              onChange={(e) => {
                setActiveId(e.target.value);
                setUseAltMediaStream(false);
              }}
              options={sessionOptions}
            />
            <div style={{ minWidth: 230, flex: "1 1 230px", maxWidth: 360 }}>
              <PathPicker
                mode="file"
                size="sm"
                filters={VIDEO_FILTERS}
                title="选择审片视频文件路径或粘贴 URL"
                placeholder="选择本地视频路径 / 粘贴视频 URL…"
                value={directPathInput}
                onChange={(p) => {
                  setBlobVideoUrl("");
                  setUseAltMediaStream(false);
                  setDirectPathInput(p);
                }}
              />
            </div>
            <div style={{ minWidth: 210, maxWidth: 290 }}>
              <PathPicker
                mode="folder"
                size="sm"
                title="批量扫描成片目录"
                placeholder="或选成片文件夹批量选集…"
                value={localFolder}
                onChange={(p) => {
                  setLocalFolder(p);
                  if (p.trim()) void handleScanLocalFolder(p);
                }}
              />
            </div>
            {localVideos.length > 0 && (
              <Select
                size="sm"
                style={{ minWidth: 180, maxWidth: 260 }}
                value={activeLocalPath}
                onChange={(e) => {
                  setBlobVideoUrl("");
                  setActiveLocalPath(e.target.value);
                }}
                options={localVideos.map((v) => ({
                  value: v.fullPath,
                  label: `${v.relPath} (${fmtBytes(v.sizeBytes)})`,
                }))}
              />
            )}
          </div>

          <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
            <Button size="sm" variant="ghost" icon={<Link2 size={13} />} onClick={() => setLinksOpen(true)}>
              飞书链接
            </Button>
            {sess.feishuScriptUrl && (
              <Button
                size="sm"
                variant="ghost"
                icon={<ExternalLink size={13} />}
                onClick={() => window.open(safeHttpHref(sess.feishuScriptUrl, ""), "_blank", "noopener,noreferrer")}
              >
                飞书剧本
              </Button>
            )}
            {sess.feishuFeedbackUrl && (
              <Button
                size="sm"
                variant="ghost"
                icon={<ExternalLink size={13} />}
                onClick={() => window.open(safeHttpHref(sess.feishuFeedbackUrl, ""), "_blank", "noopener,noreferrer")}
              >
                飞书反馈表
              </Button>
            )}
            {(["md", "html", "csv", "docx"] as const).map((fmt) => (
              <Button
                key={fmt}
                size="sm"
                variant="ghost"
                icon={<Download size={12} />}
                loading={exportingFmt === fmt}
                onClick={() => void handleExportReport(fmt)}
              >
                .{fmt}
              </Button>
            ))}
          </div>
        </div>

        {/* 核心左右分屏审片工作台（永不空白，个人模式与团队模式均即开即用） */}
        <div className={s.splitWorkspace}>
          {/* ==================== 左栏：视频播放器 + 画面坐标打点叠层 + 时间轴节点轨 ==================== */}
          <div className={s.leftCol}>
            <Panel
              title={`《${sess.dramaTitle}》${blobVideoName || activeLocalItem?.name || sess.episodeLabel}`}
              icon={<Film />}
              subtitle={`${fps} FPS · 点击视频画面直接坐标打点 · 空格播放 / 左右键逐帧 / Ctrl+1 水印截屏`}
              actions={
                <div className="hh-row hh-gap-1">
                  <Button
                    size="sm"
                    variant={pinMode ? "primary" : "soft"}
                    icon={<MapPin size={13} />}
                    onClick={() => setPinMode((v) => !v)}
                    title="开启后直接点击视频画面即可记录精确时间点与画面坐标"
                  >
                    {pinMode ? "画面点击打点：开启" : "画面点击打点：关闭"}
                  </Button>
                  <Button
                    size="sm"
                    variant={showAllPins ? "soft" : "ghost"}
                    onClick={() => setShowAllPins((v) => !v)}
                    title="切换仅显示当前播放时间 ±1.5 秒内的画面锚点，或同时显示全部锚点"
                  >
                    {showAllPins ? "显示全部锚点" : "当前帧±1.5s锚点"}
                  </Button>
                </div>
              }
            >
              <div className="hh-col hh-gap-3">
                {/* 视频画面与可视化打点层 */}
                <div
                  className={clsx(s.playerShell, stageDragOver && s.playerShellDrag)}
                  onDragOver={(e) => {
                    e.preventDefault();
                    setStageDragOver(true);
                  }}
                  onDragLeave={() => setStageDragOver(false)}
                  onDrop={handleVideoStageDrop}
                >
                  {activeVideoUrl ? (
                    <div className={clsx(s.videoStageWrap, pinMode && s.videoStagePinMode)}>
                      <video
                        ref={videoRef}
                        key={activeVideoUrl}
                        src={activeVideoUrl}
                        controls={!pinMode}
                        crossOrigin="anonymous"
                        className={s.video}
                        onTimeUpdate={(e) => setCurrentMs(Math.round(e.currentTarget.currentTime * 1000))}
                        onLoadedMetadata={(e) => {
                          setDurationMs(Math.round((e.currentTarget.duration || 0) * 1000));
                          e.currentTarget.playbackRate = playbackRate;
                        }}
                        onPlay={() => setPlaying(true)}
                        onPause={() => setPlaying(false)}
                        onError={() => {
                          if (!useAltMediaStream && effectivePath && isAbsoluteLocalPath(effectivePath)) {
                            setUseAltMediaStream(true);
                          }
                        }}
                      />

                      {pinMode && (
                        <>
                          <div className={s.pinModeBanner}>
                            <Crosshair size={12} />
                            <span>点击画面任意问题位置即可打点标注</span>
                          </div>
                          <div
                            className={s.pinHitLayer}
                            onClick={handleVideoFrameClick}
                            title="点击画面记录此位置问题坐标与精确时间码"
                          />
                        </>
                      )}

                      {/* 画面上的编号发光锚点 (#1, #2, ...) */}
                      <div className={s.pinOverlay}>
                        {activeFramePins.map((ann) => {
                          const num = annIndexMap.get(ann.id) || 1;
                          const isSel = selectedAnnId === ann.id;
                          return (
                            <button
                              key={ann.id}
                              type="button"
                              className={clsx(s.pinBadge, isSel && s.pinBadgeSelected)}
                              style={{
                                left: `${ann.pinX}%`,
                                top: `${ann.pinY}%`,
                                background: markerColor(ann.status),
                              }}
                              title={`#${num} [${fmtShortTimecode(ann.timestampMs)}] ${ann.content}`}
                              onClick={(e) => {
                                e.stopPropagation();
                                setSelectedAnnId(ann.id);
                                seekToMs(ann.timestampMs);
                              }}
                            >
                              #{num}
                            </button>
                          );
                        })}

                        {pendingPin && (
                          <div
                            className={s.pinDraftBadge}
                            style={{ left: `${pendingPin.x}%`, top: `${pendingPin.y}%` }}
                          >
                            +新打点({pendingPin.x}%,{pendingPin.y}%)
                          </div>
                        )}
                      </div>
                    </div>
                  ) : (
                    <div className={s.emptyVideoStage}>
                      <Film size={34} style={{ color: "var(--accent-text)" }} />
                      <strong style={{ fontSize: "var(--fs-15)" }}>
                        拖入本地成片视频，或点击下方按钮立即开始分屏审片
                      </strong>
                      <span className="hh-xs" style={{ color: "rgba(229,231,235,0.72)", maxWidth: 440 }}>
                        支持 MP4 / MOV / WEBM / MKV 等本地视频直放，点击画面即可生成带坐标的时间轴修改节点，并与右侧剧本对照审看
                      </span>
                      <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 4 }}>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Upload size={14} />}
                          onClick={() => localVideoFileInputRef.current?.click()}
                        >
                          选择本地视频文件
                        </Button>
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Sparkles size={14} />}
                          loading={seeding}
                          onClick={handleSeedSandbox}
                        >
                          加载沙箱演示样片
                        </Button>
                      </div>
                    </div>
                  )}
                </div>

                {/* 播放控制条：播放/暂停、-1s/+1s、逐帧、倍速 (0.5x/1x/1.5x/2x)、MM:SS.ms 时间码、水印截屏 */}
                <div className={s.frameBar}>
                  <div className="hh-row-wrap hh-gap-1">
                    <Button size="sm" onClick={() => stepSeconds(-1)} disabled={!activeVideoUrl} title="后退 1 秒">
                      -1s
                    </Button>
                    <Button size="sm" icon={<ChevronLeft size={14} />} onClick={() => stepFrame(-1)} disabled={!activeVideoUrl}>
                      -1帧
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={playing ? <Pause size={14} /> : <Play size={14} />}
                      onClick={togglePlay}
                      disabled={!activeVideoUrl}
                    >
                      {playing ? "暂停" : "播放"}
                    </Button>
                    <Button size="sm" iconRight={<ChevronRight size={14} />} onClick={() => stepFrame(1)} disabled={!activeVideoUrl}>
                      +1帧
                    </Button>
                    <Button size="sm" onClick={() => stepSeconds(1)} disabled={!activeVideoUrl} title="前进 1 秒">
                      +1s
                    </Button>
                  </div>

                  <div className={s.speedGroup} role="group" aria-label="倍速播放">
                    {SPEED_OPTIONS.map((sp) => (
                      <button
                        key={sp}
                        type="button"
                        className={clsx(s.speedBtn, playbackRate === sp && s.speedBtnActive)}
                        onClick={() => handleSetSpeed(sp)}
                      >
                        {sp}x
                      </button>
                    ))}
                  </div>

                  <div className={s.timeReadout} title={`完整时间码：${fmtMsClock(currentMs)}`}>
                    {fmtMMSSms(currentMs)} / {fmtMMSSms(durationMs)} · F{currentFrame}
                  </div>

                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<Camera size={13} />}
                      loading={capturing}
                      onClick={() => void handleCaptureWatermarkFrame()}
                    >
                      截屏 Ctrl+1
                    </Button>
                    <Button size="sm" variant="ghost" icon={<Crosshair size={13} />} onClick={captureCurrentTime}>
                      取当前帧
                    </Button>
                  </div>
                </div>

                {/* 交互式时间轴节点轨（点击任意位置跳转画面，点击彩色编号节点直达问题帧） */}
                <div className={s.timelineBox}>
                  <div className="hh-row hh-between hh-gap-2">
                    <span className="hh-xs hh-strong">
                      时间轴节点轨（共 {annotations.length} 个标注点 · 点击轨道或节点直接定位画面）
                    </span>
                    <div className="hh-row hh-gap-2 hh-xs hh-subtle">
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                        <i style={{ width: 8, height: 8, borderRadius: "50%", background: "#f59e0b", display: "inline-block" }} />
                        待改({annCounts.pending})
                      </span>
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                        <i style={{ width: 8, height: 8, borderRadius: "50%", background: "#2563eb", display: "inline-block" }} />
                        已返修({annCounts.fixed})
                      </span>
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                        <i style={{ width: 8, height: 8, borderRadius: "50%", background: "#16a34a", display: "inline-block" }} />
                        已通过({annCounts.approved})
                      </span>
                    </div>
                  </div>

                  <div
                    className={s.markerTrack}
                    title="点击时间轴跳转播放进度"
                    onClick={(e) => {
                      const rect = e.currentTarget.getBoundingClientRect();
                      if (rect.width <= 0) return;
                      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                      seekToMs(ratio * timelineSpanMs);
                    }}
                  >
                    <div
                      className={s.markerFill}
                      style={{ width: `${Math.min(100, (currentMs / timelineSpanMs) * 100)}%` }}
                    />
                    <div
                      className={s.playhead}
                      style={{ left: `${Math.min(100, (currentMs / timelineSpanMs) * 100)}%` }}
                    />
                    {annotations.map((a) => {
                      const num = annIndexMap.get(a.id) || 1;
                      const leftPct = Math.max(1.5, Math.min(98.5, (a.timestampMs / timelineSpanMs) * 100));
                      return (
                        <button
                          key={a.id}
                          type="button"
                          className={clsx(s.markerDot, selectedAnnId === a.id && s.markerDotSelected)}
                          style={{ left: `${leftPct}%`, background: markerColor(a.status) }}
                          title={`#${num} [${fmtShortTimecode(a.timestampMs)}] ${a.content}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            setSelectedAnnId(a.id);
                            seekToMs(a.timestampMs);
                          }}
                        >
                          {num}
                        </button>
                      );
                    })}
                  </div>

                  <div className={s.rulerLabels}>
                    <span>00:00.0</span>
                    <span>{fmtShortTimecode(timelineSpanMs * 0.25)}</span>
                    <span>{fmtShortTimecode(timelineSpanMs * 0.5)}</span>
                    <span>{fmtShortTimecode(timelineSpanMs * 0.75)}</span>
                    <span>{fmtShortTimecode(timelineSpanMs)}</span>
                  </div>
                </div>

                {/* 快速问题打点录入卡 */}
                <div className={s.quickPinCard}>
                  <div className="hh-row-wrap hh-between hh-gap-2">
                    <div className="hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                      <Badge tone="accent">打点时间：{fmtShortTimecode(Number(inputMs) || currentMs)}</Badge>
                      {pendingPin ? (
                        <Badge tone="warning">
                          画面坐标 @({pendingPin.x}%, {pendingPin.y}%)
                          <button
                            type="button"
                            onClick={() => setPendingPin(null)}
                            style={{
                              border: "none",
                              background: "none",
                              color: "inherit",
                              cursor: "pointer",
                              marginLeft: 4,
                              padding: 0,
                              display: "inline-flex",
                            }}
                            title="清除坐标"
                          >
                            <X size={11} />
                          </button>
                        </Badge>
                      ) : (
                        <span className="hh-xs hh-subtle">提示：点击上方视频画面可附带具体问题坐标</span>
                      )}
                    </div>
                    <Select
                      size="sm"
                      value={severity}
                      onChange={(e) => setSeverity(e.target.value)}
                      options={SEVERITY_OPTIONS}
                      style={{ width: 112 }}
                    />
                  </div>

                  <div className="hh-row-wrap hh-gap-1">
                    <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                      常见问题速填：
                    </span>
                    {QUICK_ISSUE_CHIPS.map((chip) => (
                      <Tag
                        key={chip}
                        onClick={() => {
                          setContent((prev) => (prev.trim() ? `${prev}；${chip}` : chip));
                          issueInputRef.current?.focus();
                        }}
                      >
                        +{chip}
                      </Tag>
                    ))}
                  </div>

                  <div className={s.annotateForm}>
                    <Input
                      type="number"
                      min={0}
                      mono
                      value={inputMs}
                      onChange={(e) => setInputMs(e.target.value)}
                      placeholder="毫秒 ms"
                      title="时间点（毫秒）"
                    />
                    <Select value={category} onChange={(e) => setCategory(e.target.value)} options={CATEGORY_OPTIONS} />
                    <Input
                      ref={issueInputRef}
                      className={s.annotateInput}
                      value={content}
                      onChange={(e) => setContent(e.target.value)}
                      placeholder="在此时间点发现什么问题？如：穿帮/字幕错字/音画不同步/卡顿"
                      onKeyDown={(e) => e.key === "Enter" && void handleAddAnnotation()}
                    />
                    <Button
                      variant="primary"
                      icon={<MessageSquarePlus size={14} />}
                      loading={addingAnn}
                      onClick={() => void handleAddAnnotation()}
                    >
                      打点批注
                    </Button>
                  </div>
                </div>

                {/* 已保存的水印截帧条 */}
                {Boolean(sess.snapshots?.length) && (
                  <div className="hh-row hh-gap-2 hh-row-wrap">
                    {sess.snapshots!.slice(-6).map((shot) => (
                      <a
                        key={shot.id}
                        href={authMediaUrl(shot.url)}
                        target="_blank"
                        rel="noreferrer"
                        className="hh-row hh-gap-1 hh-xs"
                        style={{
                          padding: "4px 8px",
                          borderRadius: 6,
                          border: "1px solid var(--border)",
                          textDecoration: "none",
                          color: "var(--text-2)",
                        }}
                      >
                        <Camera size={12} />
                        <span>{shot.timecode}</span>
                      </a>
                    ))}
                  </div>
                )}
              </div>
            </Panel>
          </div>

          {/* ==================== 右栏：一键导入时间轴 + 剧本对照 + 修改意见文档与节点清单 ==================== */}
          <div className={s.rightCol}>
            {/* 醒目主行动区：将审片节点直接导入时间轴 */}
            <div className={s.timelineImportCard}>
              <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
                <div className="hh-col" style={{ gap: 2, minWidth: 0 }}>
                  <strong className="hh-small" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                    <Waypoints size={15} style={{ color: "var(--accent-text)" }} />
                    审片时间轴直连（已标 {annotations.length} 个修改节点）
                  </strong>
                  <span className="hh-xs hh-muted">
                    一键把所有审片打点直接同步到花花剪辑时间轴或写入剪映草稿，无需剪辑师手工抄时间码
                  </span>
                </div>
                <Button
                  variant="primary"
                  icon={<Scissors size={14} />}
                  onClick={() => setTimelineDialogOpen(true)}
                >
                  将审片节点导入时间轴（花花剪辑 / 剪映草稿）
                </Button>
              </div>
              <div className="hh-row-wrap hh-between hh-gap-2">
                <div className="hh-row-wrap hh-gap-1">
                  <Button size="sm" variant="soft" onClick={() => void handleImportToTimeline("huahua", true)}>
                    直达花花剪辑时间轴
                  </Button>
                  <Button size="sm" variant="ghost" icon={<Download size={12} />} onClick={() => handleDownloadMarkerFile("srt")}>
                    导出 .SRT 标记轨
                  </Button>
                  <Button size="sm" variant="ghost" icon={<Download size={12} />} onClick={() => handleDownloadMarkerFile("json")}>
                    导出 .JSON
                  </Button>
                  <Button size="sm" variant="ghost" icon={<Download size={12} />} onClick={() => handleDownloadMarkerFile("edl")}>
                    导出 .EDL
                  </Button>
                </div>
                <Segmented<RightViewMode>
                  value={rightView}
                  onChange={setRightView}
                  items={[
                    { value: "dual", label: "剧本+修改双开" },
                    { value: "script", label: "剧本对照" },
                    { value: "doc", label: "修改文档" },
                  ]}
                />
              </div>
            </div>

            <div className={rightView === "dual" ? s.rightSplitDual : "hh-col hh-gap-3"}>
              {/* 右栏面板 1：剧本对照 (Script Reference) */}
              {(rightView === "dual" || rightView === "script") && (
                <Panel
                  title="剧本对照"
                  icon={<BookOpen />}
                  subtitle="对照台词、分镜与画面节奏审看"
                  actions={
                    <div className="hh-row hh-gap-1">
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Upload size={12} />}
                        onClick={() => scriptFileInputRef.current?.click()}
                      >
                        导入剧本文档 (.txt/.md)
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Save size={12} />}
                        loading={savingDoc}
                        onClick={() => void handleSaveDocs()}
                      >
                        保存
                      </Button>
                    </div>
                  }
                >
                  <div className="hh-col hh-gap-2">
                    <Textarea
                      rows={rightView === "script" ? 20 : 16}
                      value={scriptText}
                      onChange={(e) => setScriptText(e.target.value)}
                      onBlur={() => void handleSaveDocs(scriptText, reviewDocText, true)}
                      placeholder={
                        "在此粘贴或点击右上角「导入剧本文档 (.txt/.md)」载入本集分镜剧本…\n\n示例：\n【第1场 室内 夜】\n女主推门而入，目光冷冽（注意此处字幕与口型对齐、开门音效卡点）…"
                      }
                    />
                    <div className="hh-row hh-between hh-xs hh-subtle">
                      <span>失焦自动保存 · 支持本地与团队云端双备份</span>
                      <span>{scriptText.length} 字</span>
                    </div>
                  </div>
                </Panel>
              )}

              {/* 右栏面板 2：修改意见文档 & 时间轴节点清单 */}
              {(rightView === "dual" || rightView === "doc") && (
                <div className="hh-col hh-gap-3">
                  <Panel
                    title="时间轴打点节点清单"
                    icon={<Clock />}
                    subtitle="点击任意节点秒跳对应视频帧"
                    actions={
                      <Segmented<AnnFilter>
                        value={annFilter}
                        onChange={setAnnFilter}
                        items={[
                          { value: "all", label: "全部", count: annCounts.all },
                          { value: "pending_fix", label: "待改", count: annCounts.pending },
                          { value: "fixed", label: "已改", count: annCounts.fixed },
                          { value: "approved", label: "通过", count: annCounts.approved },
                        ]}
                      />
                    }
                    flush
                  >
                    {visibleAnnotations.length === 0 ? (
                      <EmptyState
                        compact
                        title={annotations.length ? "当前筛选下暂无节点" : "暂无审片打点节点"}
                        description="点击左侧视频画面上的问题位置，或在下方输入框回车即可新增时间轴节点"
                      />
                    ) : (
                      <div className={s.annList}>
                        {visibleAnnotations.map((a) => {
                          const num = annIndexMap.get(a.id) || 1;
                          const hasCoord = typeof a.pinX === "number" && typeof a.pinY === "number";
                          return (
                            <div
                              key={a.id}
                              className={clsx(s.annItem, selectedAnnId === a.id && s.annActive)}
                              onClick={() => {
                                setSelectedAnnId(a.id);
                                seekToMs(a.timestampMs);
                              }}
                            >
                              <div className="hh-between hh-row hh-gap-2 hh-row-wrap">
                                <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                                  <span className={s.timeChip}>
                                    #{num} [{fmtShortTimecode(a.timestampMs)}]
                                  </span>
                                  {hasCoord && (
                                    <span className={s.coordChip}>
                                      <MapPin size={10} />@{Math.round(a.pinX!)}%, {Math.round(a.pinY!)}%
                                    </span>
                                  )}
                                  <Badge tone="neutral">{a.category || "画面审片"}</Badge>
                                  {a.severity === "high" && <Badge tone="danger">紧急必改</Badge>}
                                  <Badge
                                    tone={statusTone(a.status)}
                                    icon={a.status === "approved" ? <CheckCircle2 size={11} /> : <Wrench size={11} />}
                                  >
                                    {a.statusLabel || statusLabelOf(a.status)}
                                  </Badge>
                                </div>

                                <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                                  <Select
                                    size="sm"
                                    value={a.status}
                                    options={STATUS_OPTIONS}
                                    onChange={(e) => void handleUpdateStatus(a, e.target.value)}
                                  />
                                  <Button size="sm" variant="ghost" onClick={() => void handleEditRevisionNote(a)}>
                                    备注
                                  </Button>
                                  <IconButton
                                    size="sm"
                                    label="删除此节点"
                                    disabled={deletingAnnId === a.id}
                                    style={{ color: "var(--danger-text)" }}
                                    onClick={() => void handleDeleteAnnotation(a)}
                                  >
                                    <Trash2 size={13} />
                                  </IconButton>
                                </div>
                              </div>

                              <div style={{ lineHeight: 1.55, fontSize: "var(--fs-13)" }}>{a.content}</div>
                              {a.revisionNote && <div className={s.revNote}>返修说明：{a.revisionNote}</div>}

                              <div className="hh-xs hh-subtle">
                                批注人：{a.authorName}
                                {a.createdAt ? ` · ${fmtLocal(a.createdAt)}` : ""}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </Panel>

                  <Panel
                    title="修改总文档"
                    icon={<FileText />}
                    subtitle="可一键汇总上方所有打点并补充整体返修要求"
                    actions={
                      <div className="hh-row-wrap hh-gap-1">
                        <Button size="sm" variant="soft" icon={<Sparkles size={12} />} onClick={handleCompileNodesToDoc}>
                          一键汇总节点生成修改文档
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Copy size={12} />}
                          onClick={async () => {
                            const text = reviewDocText.trim() || buildMarkdownReport();
                            if (await copyText(text)) toast.success("已复制审片修改意见到剪贴板");
                          }}
                        >
                          复制审片意见
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Download size={12} />}
                          onClick={() => void handleExportReport("md")}
                        >
                          导出报告 (.md)
                        </Button>
                      </div>
                    }
                  >
                    <div className="hh-col hh-gap-2">
                      <Textarea
                        rows={7}
                        value={reviewDocText}
                        onChange={(e) => setReviewDocText(e.target.value)}
                        onBlur={() => void handleSaveDocs(scriptText, reviewDocText, true)}
                        placeholder="点击「一键汇总节点生成修改文档」自动整编所有时间轴问题，也可在此手写本集整体节奏、调色、配乐修改意见…"
                      />
                      <div className="hh-row hh-between">
                        <span className="hh-xs hh-subtle">支持一键复制发飞书/微信群，或导出完整 Markdown 审片报告</span>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Save size={12} />}
                          loading={savingDoc}
                          onClick={() => void handleSaveDocs()}
                        >
                          保存修改文档
                        </Button>
                      </div>
                    </div>
                  </Panel>
                </div>
              )}
            </div>
          </div>
        </div>
      </div>

      {/* 一键将审片节点导入时间轴（花花剪辑 / 剪映草稿）弹窗 */}
      <Dialog
        open={timelineDialogOpen}
        onClose={() => !importingTimeline && setTimelineDialogOpen(false)}
        title="将审片标注节点导入时间轴"
        description={`当前共有 ${annotations.length} 个精确到帧的审片标注节点，可直接同步至花花内置剪辑台或写入剪映专业版草稿。`}
        icon={<Waypoints size={18} />}
        size="md"
        footer={
          <Button onClick={() => setTimelineDialogOpen(false)} disabled={importingTimeline}>
            关闭
          </Button>
        }
      >
        <div className="hh-col hh-gap-4">
          <div
            style={{
              padding: 12,
              borderRadius: "var(--r-md)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
              display: "flex",
              flexDirection: "column",
              gap: 8,
            }}
          >
            <strong className="hh-small">方式一：一键导入花花剪辑（huahua-Clip）时间轴</strong>
            <span className="hh-xs hh-muted">
              立即将全部审片打点与问题说明同步到花花剪辑时间轴标记轨，剪辑师打开即可逐点定位修改。
            </span>
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="primary"
                icon={<Film size={13} />}
                loading={importingTimeline}
                onClick={() => void handleImportToTimeline("huahua", true)}
              >
                同步节点并打开花花剪辑
              </Button>
              <Button
                size="sm"
                variant="soft"
                loading={importingTimeline}
                onClick={() => void handleImportToTimeline("huahua", false)}
              >
                仅同步到时间轴缓存
              </Button>
            </div>
          </div>

          <div
            style={{
              padding: 12,
              borderRadius: "var(--r-md)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
              display: "flex",
              flexDirection: "column",
              gap: 8,
            }}
          >
            <strong className="hh-small">方式二：直接写入剪映专业版（Jianying Pro）草稿时间轴</strong>
            <Field label="目标剪映草稿目录" hint="选择对应剧集的剪映草稿文件夹（包含 draft_content.json）">
              <PathPicker
                mode="folder"
                value={jyDraftPath}
                onChange={setJyDraftPath}
                title="选择目标剪映草稿目录"
                placeholder="例如 C:\Users\...\JianyingPro\...\com.lveditor.draft\第01集"
              />
            </Field>
            <div>
              <Button
                size="sm"
                variant="primary"
                icon={<Scissors size={13} />}
                loading={importingTimeline}
                onClick={() => void handleImportToTimeline("jianying", false)}
              >
                写入剪映草稿标记轨
              </Button>
            </div>
          </div>

          <div
            style={{
              padding: 12,
              borderRadius: "var(--r-md)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
              display: "flex",
              flexDirection: "column",
              gap: 8,
            }}
          >
            <strong className="hh-small">方式三：导出通用时间轴标记文件（剪映 / PR / 达芬奇通用）</strong>
            <div className="hh-row-wrap hh-gap-2">
              <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={() => handleDownloadMarkerFile("srt")}>
                下载 .SRT 审片字幕标记轨
              </Button>
              <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={() => handleDownloadMarkerFile("edl")}>
                下载 .EDL 时间轴标记
              </Button>
              <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={() => handleDownloadMarkerFile("json")}>
                下载 .JSON 节点数据
              </Button>
            </div>
          </div>
        </div>
      </Dialog>

      {/* 新建审片单弹窗 */}
      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新建审片单"
        description="支持关联本地全格式成片（.mp4/.mkv/.mov/.avi/.flv）或沙箱样片，开启分屏剧本对照审片与时间轴导出"
        icon={<Film />}
        size="md"
        footer={
          <>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button variant="primary" loading={creating} onClick={handleCreateSession}>
              创建审片单
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="审片剧名" required>
            <Input value={newDrama} onChange={(e) => setNewDrama(e.target.value)} placeholder="如：风雪断魂刀" />
          </Field>
          <Field label="集数标签" required>
            <Input value={newEp} onChange={(e) => setNewEp(e.target.value)} placeholder="如：第01集" />
          </Field>
          <Field label="本机成片路径（全格式，可选）" className="hh-span-all">
            <PathPicker
              mode="file"
              filters={VIDEO_FILTERS}
              title="选择审片视频文件"
              value={newVideo}
              onChange={setNewVideo}
              placeholder="点击选择本机视频，或创建后直接拖入本地视频文件"
            />
          </Field>
          {videos.length > 0 && (
            <Field label="或选用沙箱样片">
              <Select
                value={videos.some((v) => v.displayPath === newVideo) ? newVideo : ""}
                onChange={(e) => setNewVideo(e.target.value)}
                placeholder="从沙箱样片选择…"
                options={videos.map((v) => ({ value: v.displayPath, label: v.name }))}
              />
            </Field>
          )}
          <Field label="视频帧率 (FPS)">
            <Input type="number" min={1} max={120} value={newFps} onChange={(e) => setNewFps(e.target.value)} />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 飞书审片文档配置弹窗 */}
      <Dialog
        open={linksOpen}
        onClose={() => setLinksOpen(false)}
        title="关联飞书审片文档"
        description="保存后可一键直达飞书剧本文档与自查反馈表"
        icon={<Link2 />}
        size="md"
        footer={
          <>
            <Button onClick={() => setLinksOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingLinks} onClick={handleSaveFeishuLinks}>
              保存链接
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="飞书剧本文档链接">
            <Input
              value={feishuScript}
              onChange={(e) => setFeishuScript(e.target.value)}
              placeholder="https://xxx.feishu.cn/docx/..."
            />
          </Field>
          <Field label="飞书自查反馈文档链接">
            <Input
              value={feishuFeedback}
              onChange={(e) => setFeishuFeedback(e.target.value)}
              placeholder="https://xxx.feishu.cn/sheets/..."
            />
          </Field>
        </div>
      </Dialog>
    </Page>
  );
}
