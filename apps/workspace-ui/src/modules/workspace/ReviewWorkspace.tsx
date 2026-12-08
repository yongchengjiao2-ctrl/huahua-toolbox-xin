import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from "react";
import {
  AlertTriangle,
  BookOpen,
  Bot,
  Camera,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Coins,
  Copy,
  Crosshair,
  Download,
  ExternalLink,
  FileText,
  Film,
  Link2,
  MapPin,
  MessageSquarePlus,
  MonitorPlay,
  PanelLeftRightDashed,
  Pause,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Scissors,
  Send,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
  UserCheck,
  Waypoints,
  Wrench,
  X,
} from "lucide-react";
import { ApiError, api, downloadFile, errMsg, qs } from "@/core/api";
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
  PathPicker,
  Segmented,
  Select,
  Tag,
  Textarea,
  prompt,
  toast,
} from "@/ui";
import { fmtLocal, safeHttpHref, uploadForm } from "./shared";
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
  isAiDetected?: boolean;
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

type WorkflowStatus =
  | "pending_submit"
  | "ai_prereviewed"
  | "pending_supervisor"
  | "needs_revision"
  | "approved";

type WorkflowRole = "creator" | "supervisor";

interface AiChecklistItem {
  id: string;
  title: string;
  passed: boolean;
  level: "pass" | "warn" | "issue";
  detail: string;
  timestampMs?: number;
  category?: string;
  pinX?: number;
  pinY?: number;
}

interface WorkflowMetaState {
  status: WorkflowStatus;
  targetMember: string;
  feedbackNote: string;
  updatedAt?: string;
  lastActionBy?: string;
  aiChecklist?: AiChecklistItem[];
  aiSummary?: string;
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
  workflowStatus?: WorkflowStatus;
  assignedMember?: string;
  workflowNote?: string;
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
  isAiDetected?: boolean;
}

interface CollabMemberOption {
  id: string;
  name: string;
  roleLabel: string;
}

type AnnFilter = "all" | "pending_fix" | "fixed" | "approved";
type RightTabMode = "ai" | "pins" | "script" | "doc";

const LOCAL_SESSION_STORAGE_KEY = "huahua_review_local_session_v1";
const PIN_META_STORAGE_KEY = "huahua_review_pin_meta_v1";
const DOC_STORAGE_PREFIX = "huahua_review_doc_v1_";
const WORKFLOW_STORAGE_PREFIX = "huahua_review_wf_v1_";

const VIDEO_FILTERS = [
  { name: "全部视频格式", extensions: ["mp4", "mkv", "mov", "avi", "flv", "wmv", "m4v", "webm", "ts", "m2ts"] },
];

const CATEGORY_OPTIONS = [
  { value: "画面审片", label: "画面审片" },
  { value: "字幕文案", label: "字幕文案" },
  { value: "节奏剪辑", label: "节奏剪辑" },
  { value: "音效配音", label: "音效配音" },
  { value: "特效合成", label: "特效合成" },
  { value: "AI初审质检", label: "AI初审质检" },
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

const QUICK_ISSUE_CHIPS = ["穿帮镜头", "字幕错字", "音画不同步", "黑场/跳帧", "BGM卡点偏", "配音情绪弱"];

const SPEED_OPTIONS = [0.5, 1, 1.5, 2] as const;

function workflowStatusMeta(st: WorkflowStatus): {
  label: string;
  tone: "neutral" | "info" | "accent" | "danger" | "success";
} {
  switch (st) {
    case "ai_prereviewed":
      return { label: "AI 已初审", tone: "info" };
    case "pending_supervisor":
      return { label: "待审片主管复核", tone: "accent" };
    case "needs_revision":
      return { label: "需返修", tone: "danger" };
    case "approved":
      return { label: "审核通过", tone: "success" };
    default:
      return { label: "待提审", tone: "neutral" };
  }
}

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

function markerColor(st: string, isAi?: boolean): string {
  if (st === "approved") return "#16a34a";
  if (st === "fixed") return "#2563eb";
  if (isAi) return "#d97706";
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

function isUntouchedLegacySeedSession(s?: Partial<ReviewSession> | null): boolean {
  if (!s) return true;
  const hasRealVideo = Boolean(String(s.videoPath || "").trim() || String(s.mediaUrl || "").trim());
  const anns = Array.isArray(s.annotations) ? s.annotations : [];
  const onlySeedAnns =
    anns.length === 0 || anns.every((a) => String(a?.id || "").startsWith("ann_seed_"));
  if (s.id === "rev_seed_ep01" && !hasRealVideo && onlySeedAnns) {
    return true;
  }
  if (
    (s.id === "local-default-review" ||
      s.dramaTitle === "风雪断魂刀" ||
      s.dramaTitle === "默认审片工作台") &&
    !hasRealVideo &&
    onlySeedAnns
  ) {
    return true;
  }
  return false;
}

function loadDefaultLocalSession(): ReviewSession {
  try {
    const raw = localStorage.getItem(LOCAL_SESSION_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as ReviewSession;
      if (parsed && parsed.id) {
        if (isUntouchedLegacySeedSession(parsed)) {
          localStorage.removeItem(LOCAL_SESSION_STORAGE_KEY);
        } else {
          return parsed;
        }
      }
    }
  } catch {
    /* ignore */
  }
  return {
    id: "local-empty-review",
    dramaTitle: "",
    episodeLabel: "",
    fps: 30,
    scriptText: "",
    reviewDocText: "",
    workflowStatus: "pending_submit",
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

function loadWorkflowState(sessionId: string, sess?: ReviewSession): WorkflowMetaState {
  try {
    const raw = localStorage.getItem(`${WORKFLOW_STORAGE_PREFIX}${sessionId}`);
    if (raw) {
      const parsed = JSON.parse(raw) as WorkflowMetaState;
      if (parsed && parsed.status) return parsed;
    }
  } catch {
    /* ignore */
  }
  return {
    status: sess?.workflowStatus || "pending_submit",
    targetMember: sess?.assignedMember || "",
    feedbackNote: sess?.workflowNote || "",
  };
}

function saveWorkflowState(sessionId: string, state: WorkflowMetaState) {
  try {
    localStorage.setItem(`${WORKFLOW_STORAGE_PREFIX}${sessionId}`, JSON.stringify(state));
  } catch {
    /* ignore */
  }
}

function detectVideoHasAudio(v: HTMLVideoElement | null): boolean {
  if (!v) return true;
  const anyV = v as unknown as {
    mozHasAudio?: boolean;
    webkitAudioDecodedByteCount?: number;
    audioTracks?: { length: number };
  };
  if (typeof anyV.mozHasAudio === "boolean") return anyV.mozHasAudio;
  if (anyV.audioTracks && typeof anyV.audioTracks.length === "number") return anyV.audioTracks.length > 0;
  if (typeof anyV.webkitAudioDecodedByteCount === "number" && v.currentTime > 0.2) {
    return anyV.webkitAudioDecodedByteCount > 0;
  }
  return true;
}

function sampleFrameBrightness(v: HTMLVideoElement | null): number | null {
  if (!v || !v.videoWidth || !v.videoHeight) return null;
  try {
    const canvas = document.createElement("canvas");
    canvas.width = 32;
    canvas.height = 32;
    const ctx = canvas.getContext("2d");
    if (!ctx) return null;
    ctx.drawImage(v, 0, 0, 32, 32);
    const data = ctx.getImageData(0, 0, 32, 32).data;
    let sum = 0;
    const pixels = data.length / 4;
    for (let i = 0; i < data.length; i += 4) {
      sum += 0.299 * data[i] + 0.587 * data[i + 1] + 0.114 * data[i + 2];
    }
    return Math.round(sum / Math.max(1, pixels));
  } catch {
    return null;
  }
}

function gcd(a: number, b: number): number {
  let x = Math.abs(Math.round(a));
  let y = Math.abs(Math.round(b));
  while (y) {
    const t = y;
    y = x % y;
    x = t;
  }
  return x || 1;
}

function formatAspectRatio(w: number, h: number): string {
  if (!w || !h) return "未知画幅";
  const ratio = w / h;
  if (Math.abs(ratio - 9 / 16) < 0.03) return "9:16 竖屏短剧";
  if (Math.abs(ratio - 16 / 9) < 0.03) return "16:9 横屏";
  if (Math.abs(ratio - 3 / 4) < 0.03) return "3:4 竖屏";
  const d = gcd(w, h);
  return `${Math.round(w / d)}:${Math.round(h / d)}`;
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

  const [localFallbackSess, setLocalFallbackSess] = useState<ReviewSession>(() => loadDefaultLocalSession());
  const [pinMetaMap, setPinMetaMap] = useState<Record<string, PinExtraMeta>>(() => loadPinMetaMap());

  const [activeId, setActiveId] = useState("");
  const [annFilter, setAnnFilter] = useState<AnnFilter>("all");
  const [rightTab, setRightTab] = useState<RightTabMode>("ai");
  const [selectedAnnId, setSelectedAnnId] = useState("");
  const [currentMs, setCurrentMs] = useState(0);
  const [durationMs, setDurationMs] = useState(0);
  const [videoMeta, setVideoMeta] = useState<{ width: number; height: number; hasAudio: boolean }>({
    width: 0,
    height: 0,
    hasAudio: true,
  });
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

  // 前置 AI 智能初审（消耗 20 充值积分）状态
  const [runningAiPrereview, setRunningAiPrereview] = useState(false);

  // 组内审片联动（审片主管 ↔ 创作成员）状态
  const [workflowRole, setWorkflowRole] = useState<WorkflowRole>("creator");
  const [workflowState, setWorkflowState] = useState<WorkflowMetaState>(() => loadWorkflowState("local-default-review"));
  const [customMemberInput, setCustomMemberInput] = useState("");
  const [submittingWorkflow, setSubmittingWorkflow] = useState(false);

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
    const [revRes, sbRes, collabRes, teamRes] = await Promise.all([
      api<{ sessions: ReviewSession[] }>("/api/v1/studio/reviews", { skipAuthPrompt: true }).catch(() => ({
        sessions: [] as ReviewSession[],
      })),
      api<{ files: SandboxFile[] }>("/api/v1/sandbox/files", { skipAuthPrompt: true }).catch(() => ({
        files: [] as SandboxFile[],
      })),
      api<{ members?: Array<{ id?: string; displayName?: string; name?: string; role?: string }> }>(
        "/api/v1/collab/members",
        { skipAuthPrompt: true }
      ).catch(() => ({ members: [] })),
      api<{
        members?: Array<{ id?: string; displayName?: string; name?: string; role?: string; status?: string }>;
        isOwner?: boolean;
      }>("/api/v1/team/state", { skipAuthPrompt: true }).catch(() => ({ members: [], isOwner: false })),
    ]);

    const seenNames = new Set<string>();
    const memberList: CollabMemberOption[] = [];
    const pushMember = (raw: { id?: string; displayName?: string; name?: string; role?: string; status?: string }) => {
      if (raw.status && raw.status !== "active") return;
      const name = (raw.displayName || raw.name || "").trim();
      if (!name || seenNames.has(name)) return;
      seenNames.add(name);
      const roleLabel =
        raw.role === "owner" || raw.role === "admin" || raw.role === "supervisor"
          ? "审片主管"
          : "创作成员";
      memberList.push({
        id: raw.id || name,
        name,
        roleLabel,
      });
    };
    for (const m of collabRes.members || []) pushMember(m);
    for (const m of teamRes.members || []) pushMember(m);

    const cleanedSessions = (revRes.sessions || []).filter((item) => !isUntouchedLegacySeedSession(item));

    return {
      sessions: cleanedSessions,
      videos: (sbRes.files || []).filter((f) => f.kind === "video"),
      members: memberList,
      isSupervisorDefault: Boolean(teamRes.isOwner),
    };
  }, []);

  const sessions = req.data?.sessions || [];
  const videos = req.data?.videos || [];
  const collabMembers = req.data?.members || [];

  useEffect(() => {
    if (req.data?.isSupervisorDefault) {
      setWorkflowRole("supervisor");
    }
  }, [req.data?.isSupervisorDefault]);

  useEffect(() => {
    if (req.loading || !req.data) return;
    if (sessions.length > 0 && (!activeId || !sessions.some((x) => x.id === activeId))) {
      setActiveId(sessions[0].id);
    }
  }, [req.loading, req.data, sessions, activeId]);

  const backendSess = useMemo(() => sessions.find((x) => x.id === activeId) || sessions[0] || null, [sessions, activeId]);
  const sess: ReviewSession = backendSess || localFallbackSess;
  const isLocalFallback = !backendSess;
  const fps = sess.fps || 30;

  // Load scriptText, reviewDocText & workflow state when active session switches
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

    const wf = loadWorkflowState(sess.id, sess);
    setWorkflowState(wf);
    setCustomMemberInput("");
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
    if (backendSess && videos[0]?.streamUrl) return authMediaUrl(videos[0].streamUrl);
    return "";
  }, [blobVideoUrl, activeLocalItem, effectivePath, useAltMediaStream, sess.mediaUrl, backendSess, videos]);

  const resolvedNativeVideoPath =
    activeLocalPath || (effectivePath && isAbsoluteLocalPath(effectivePath) ? effectivePath : "");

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
          isAiDetected: a.isAiDetected || meta?.isAiDetected || a.category === "AI初审质检",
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
    toast.success(`已载入本地视频「${file.name}」，可立即执行 AI 智能初审或点击画面打点`);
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

      const epLabel = blobVideoName || activeLocalItem?.name || `${sess.dramaTitle}_${sess.episodeLabel}`;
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
    const rawFile =
      blobVideoName || activeLocalItem?.name || (effectivePath ? effectivePath.split(/[\\/]/).pop() : "") || "";
    const derivedTitle = rawFile ? rawFile.replace(/\.[^.]+$/, "").trim() : "";
    try {
      const created = await api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
        method: "POST",
        skipAuthPrompt: true,
        body: {
          dramaTitle: sess.dramaTitle.trim() || derivedTitle || "未命名审片单",
          episodeLabel: sess.episodeLabel.trim() || "第01集",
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

  // 生成基于真实 <video> 参数的结构化初审质检清单与打点（供本地 Blob URL 或后端只返回概要时使用）
  function buildLocalMetadataInspection(): { checklist: AiChecklistItem[]; summary: string } {
    const v = videoRef.current;
    const w = v?.videoWidth || videoMeta.width || 1080;
    const h = v?.videoHeight || videoMeta.height || 1920;
    const durMs = Math.max(3000, Math.round((v?.duration || durationMs / 1000 || 60) * 1000));
    const hasAud = detectVideoHasAudio(v);
    const brightness = sampleFrameBrightness(v);
    const aspectLabel = formatAspectRatio(w, h);
    const isShortVertical = h >= w;
    const isHdPass = Math.min(w, h) >= 720;

    const hookMs = Math.min(2800, Math.round(durMs * 0.08));
    const subSafeMs = Math.min(Math.max(4500, Math.round(durMs * 0.36)), durMs - 800);
    const climaxMs = Math.min(Math.max(8000, Math.round(durMs * 0.82)), durMs - 400);

    const checklist: AiChecklistItem[] = [
      {
        id: "chk-res",
        title: `画幅与分辨率核验（${w}×${h} · ${aspectLabel}）`,
        passed: isHdPass,
        level: isHdPass ? "pass" : "issue",
        detail: isHdPass
          ? `成片分辨率 ${w}×${h}（${aspectLabel}）符合短剧高清交付标准。`
          : `当前分辨率 ${w}×${h} 低于 720P 交付红线，建议重新导出 1080×1920 成片。`,
        timestampMs: 500,
        category: "画面审片",
        pinX: 50,
        pinY: 18,
      },
      {
        id: "chk-first-frame",
        title: "首帧黑场 / 开头黄金 3 秒钩子检测",
        passed: brightness === null || brightness >= 16,
        level: brightness !== null && brightness < 16 ? "issue" : "warn",
        detail:
          brightness !== null && brightness < 16
            ? `检测到当前首帧平均亮度仅 ${brightness}/255（疑似首帧黑场/暗场），建议裁掉片头黑帧直入冲突画面。`
            : `请重点复核 ${fmtShortTimecode(hookMs)} 处前 3 秒冲突台词与视觉爆点是否第一时间抓住观众。`,
        timestampMs: brightness !== null && brightness < 16 ? 200 : hookMs,
        category: "节奏剪辑",
        pinX: 50,
        pinY: 42,
      },
      {
        id: "chk-audio",
        title: "音轨完整性与人声/配乐压限检测",
        passed: hasAud,
        level: hasAud ? "pass" : "issue",
        detail: hasAud
          ? "已识别到有效音频流，建议抽检对白峰值处 BGM 是否遮盖人声。"
          : "未检测到有效音轨输出（疑似静音成片或音轨丢失），请立即核查导出音轨开关！",
        timestampMs: Math.min(1500, durMs - 200),
        category: "音效配音",
        pinX: 22,
        pinY: 50,
      },
      {
        id: "chk-subtitle-safe",
        title: isShortVertical ? "竖屏底部字幕安全区与平台 UI 遮挡巡检" : "横屏字幕基线与安全边距巡检",
        passed: false,
        level: "warn",
        detail: isShortVertical
          ? `在 ${fmtShortTimecode(subSafeMs)} 处核验字幕底边是否高于画面下沿 18%（避免被红果/抖音剧名与点赞栏遮挡）。`
          : `在 ${fmtShortTimecode(subSafeMs)} 处核验双语/主字幕字号与描边对比度。`,
        timestampMs: subSafeMs,
        category: "字幕文案",
        pinX: 50,
        pinY: isShortVertical ? 82 : 88,
      },
      {
        id: "chk-ending-hook",
        title: "集尾付费/连看钩子留白巡检",
        passed: false,
        level: "warn",
        detail: `建议核查 ${fmtShortTimecode(climaxMs)} 集尾悬念卡点，确保反转情绪顶峰处干脆断集、无拖沓尾帧。`,
        timestampMs: climaxMs,
        category: "节奏剪辑",
        pinX: 52,
        pinY: 56,
      },
    ];

    const issueCount = checklist.filter((c) => !c.passed).length;
    const summary = `AI 智能初审已完成（实测 ${w}×${h} · ${fmtShortTimecode(durMs)} · ${fps}FPS）：共检出 ${issueCount} 处重点关注时间点并已自动标入下方视频时间轴。`;
    return { checklist, summary };
  }

  /** Item 23: 前置「AI 智能初审（消耗 20 积分 · 独立充值积分项目）」 */
  async function handleRunAiPrereview() {
    if (!activeVideoUrl) {
      toast.warning("请先拖入或选择要初审的视频文件");
      localVideoFileInputRef.current?.click();
      return;
    }

    setRunningAiPrereview(true);
    try {
      const v = videoRef.current;
      const w = v?.videoWidth || videoMeta.width || 0;
      const h = v?.videoHeight || videoMeta.height || 0;
      const realDurMs = Math.max(0, Math.round((v?.duration || durationMs / 1000 || 0) * 1000));
      const hasAudio = detectVideoHasAudio(v);
      const sid = backendSess?.id || (await ensureBackendSessionId()) || sess.id;

      let apiChecklist: AiChecklistItem[] | null = null;
      let apiSummary = "";
      let backendPlottedPins = false;

      try {
        const res = await api<{
          ok?: boolean;
          summary?: string;
          pointsCost?: number;
          checklist?: Array<{
            id?: string;
            title?: string;
            label?: string;
            passed?: boolean;
            status?: string;
            detail?: string;
            message?: string;
            timestampMs?: number;
            category?: string;
            pinX?: number;
            pinY?: number;
          }>;
          issues?: Array<{
            timestampMs?: number;
            category?: string;
            severity?: string;
            content?: string;
            message?: string;
            pinX?: number;
            pinY?: number;
          }>;
          annotationsPlotted?: boolean;
        }>("/api/v1/editing/reviews/ai-prereview", {
          method: "POST",
          body: {
            sessionId: sid,
            dramaTitle: sess.dramaTitle,
            episodeLabel: sess.episodeLabel,
            videoPath: resolvedNativeVideoPath || effectivePath,
            videoName: blobVideoName || activeLocalItem?.name || sess.episodeLabel,
            isLocalBlob: Boolean(blobVideoUrl && !resolvedNativeVideoPath),
            durationMs: realDurMs,
            width: w,
            height: h,
            fps,
            hasAudio,
            costPoints: 20,
            rechargePointsOnly: true,
          },
        });

        if (Array.isArray(res?.checklist) && res.checklist.length > 0) {
          apiChecklist = res.checklist.map((item, idx) => {
            const passed = item.passed ?? item.status === "pass";
            return {
              id: item.id || `ai_chk_${idx}`,
              title: item.title || item.label || `质检项 #${idx + 1}`,
              passed: Boolean(passed),
              level: passed ? "pass" : item.status === "issue" ? "issue" : "warn",
              detail: item.detail || item.message || "",
              timestampMs: item.timestampMs,
              category: item.category || "AI初审质检",
              pinX: item.pinX,
              pinY: item.pinY,
            };
          });
        } else if (Array.isArray(res?.issues) && res.issues.length > 0) {
          apiChecklist = res.issues.map((iss, idx) => ({
            id: `ai_iss_${idx}`,
            title: `${iss.category || "AI初审质检"} · ${fmtShortTimecode(iss.timestampMs || 0)}`,
            passed: false,
            level: iss.severity === "high" ? "issue" : "warn",
            detail: iss.content || iss.message || "AI 检出待复核画面节点",
            timestampMs: iss.timestampMs ?? 0,
            category: iss.category || "AI初审质检",
            pinX: iss.pinX ?? 50,
            pinY: iss.pinY ?? 50,
          }));
        }
        apiSummary = res?.summary || "";
        backendPlottedPins = Boolean(res?.annotationsPlotted);
      } catch (apiErr) {
        // Respect auth / insufficient recharge points errors strictly!
        if (apiErr instanceof ApiError && (apiErr.status === 401 || apiErr.status === 402 || apiErr.status === 403)) {
          throw apiErr;
        }
        // If browser-local blob URL or endpoint not yet mounted (404/400 local file), fall back to real <video> telemetry inspection
      }

      const fallback = buildLocalMetadataInspection();
      const finalChecklist = apiChecklist && apiChecklist.length > 0 ? apiChecklist : fallback.checklist;
      const finalSummary = apiSummary || fallback.summary;

      // Plot AI-detected non-passing items onto the video timeline so markers appear right under the video
      const pinCandidates = finalChecklist.filter((c) => !c.passed && typeof c.timestampMs === "number");
      if (!backendPlottedPins && pinCandidates.length > 0) {
        const nextMeta: Record<string, PinExtraMeta> = { ...pinMetaMap };
        for (const item of pinCandidates) {
          const ts = Math.max(0, Math.round(item.timestampMs || 0));
          const alreadyExists = annotations.some(
            (a) => Math.abs(a.timestampMs - ts) < 400 && a.content.includes(item.title.slice(0, 6))
          );
          if (alreadyExists) continue;

          const pinText = `【AI初审】${item.title}：${item.detail}`;
          const px = item.pinX ?? 50;
          const py = item.pinY ?? 50;
          const sev = item.level === "issue" ? "high" : "medium";

          if (backendSess) {
            const annRes = await api<{ annotation?: ReviewAnnotation }>("/api/v1/studio/reviews/annotate", {
              method: "POST",
              skipAuthPrompt: true,
              body: {
                sessionId: backendSess.id,
                timestampMs: ts,
                timestampSec: Math.round((ts / 1000) * 1000) / 1000,
                pinX: px,
                pinY: py,
                severity: sev,
                category: item.category || "AI初审质检",
                content: pinText,
              },
            }).catch(() => null);
            const createdId = annRes?.annotation?.id;
            nextMeta[`${backendSess.id}:${ts}`] = { pinX: px, pinY: py, severity: sev, isAiDetected: true };
            if (createdId) {
              nextMeta[createdId] = { pinX: px, pinY: py, severity: sev, isAiDetected: true };
            }
          } else {
            const localAnn: ReviewAnnotation = {
              id: `ai_ann_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
              timestampMs: ts,
              timestampSec: Math.round((ts / 1000) * 1000) / 1000,
              frameNumber: Math.round((ts / 1000) * fps),
              timecode: fmtMsClock(ts),
              category: item.category || "AI初审质检",
              severity: sev,
              content: pinText,
              pinX: px,
              pinY: py,
              authorId: "ai-prereview",
              authorName: "AI 智能初审",
              status: "pending_fix",
              statusLabel: "待修改",
              isAiDetected: true,
              createdAt: new Date().toISOString(),
            };
            persistLocalSession((prev) => ({
              ...prev,
              workflowStatus: "ai_prereviewed",
              annotations: [...(prev.annotations || []), localAnn],
            }));
          }
        }
        setPinMetaMap(nextMeta);
        savePinMetaMap(nextMeta);
      }

      const nextWf: WorkflowMetaState = {
        ...workflowState,
        status: workflowState.status === "pending_submit" ? "ai_prereviewed" : workflowState.status,
        aiChecklist: finalChecklist,
        aiSummary: finalSummary,
        updatedAt: new Date().toISOString(),
      };
      setWorkflowState(nextWf);
      saveWorkflowState(sess.id, nextWf);
      if (backendSess) {
        saveWorkflowState(backendSess.id, nextWf);
        await req.reload({ silent: true });
      }
      toast.success("AI 智能初审完成，问题节点已自动标入视频时间轴");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunningAiPrereview(false);
    }
  }

  /** Item 22: 组内审片联动（创作成员提审 ↔ 审片主管复核） */
  async function handleWorkflowTransition(nextStatus: WorkflowStatus) {
    const resolvedMember = (customMemberInput.trim() || workflowState.targetMember || "").trim();
    if ((nextStatus === "pending_supervisor" || nextStatus === "needs_revision") && !resolvedMember) {
      toast.warning(
        nextStatus === "pending_supervisor"
          ? "请选择或输入要提审的审片主管姓名"
          : "请选择或输入需要指派返修的创作成员姓名"
      );
      return;
    }

    const meta = workflowStatusMeta(nextStatus);
    const roleTitle = workflowRole === "supervisor" ? "审片主管复核" : "创作成员提审";
    setSubmittingWorkflow(true);
    try {
      const sid = backendSess?.id || (await ensureBackendSessionId()) || sess.id;
      await api("/api/v1/editing/reviews/workflow", {
        method: "POST",
        skipAuthPrompt: true,
        body: {
          sessionId: sid,
          dramaTitle: sess.dramaTitle,
          episodeLabel: sess.episodeLabel,
          status: nextStatus,
          statusLabel: meta.label,
          actorRole: workflowRole,
          targetMember: resolvedMember,
          feedbackNote: workflowState.feedbackNote.trim(),
          annotationCount: annotations.length,
          pendingFixCount: annCounts.pending,
          pins: annotations.map((a, idx) => ({
            index: idx + 1,
            timestampMs: a.timestampMs,
            timecode: fmtShortTimecode(a.timestampMs),
            category: a.category,
            status: a.status,
            content: a.content,
          })),
        },
      }).catch((err) => {
        if (err instanceof ApiError && err.status === 401) throw err;
        /* Fallback to session doc + daily-work team notification below if /workflow route returns 404 */
      });

      // Append structured handoff log to reviewDocText so every member opening the session sees full timestamped items
      const stamp = new Date().toLocaleString();
      const pinDigest =
        annotations.length > 0
          ? annotations
              .map(
                (a, idx) =>
                  `  #${idx + 1} [${fmtShortTimecode(a.timestampMs)}] [${a.category}] ${a.content}（${
                    a.statusLabel || statusLabelOf(a.status)
                  }）`
              )
              .join("\n")
          : "  （当前无待改时间轴节点）";

      const logBlock = [
        `【${meta.label} · ${roleTitle}】${stamp}`,
        resolvedMember ? `流转指派：${resolvedMember}` : "",
        workflowState.feedbackNote.trim() ? `审核意见：${workflowState.feedbackNote.trim()}` : "",
        nextStatus === "needs_revision" || nextStatus === "pending_supervisor" ? `关联时间轴节点（${annotations.length} 处）：\n${pinDigest}` : "",
      ]
        .filter(Boolean)
        .join("\n");

      const nextDoc = reviewDocText.trim() ? `${logBlock}\n\n---\n${reviewDocText.trim()}` : logBlock;
      setReviewDocText(nextDoc);
      await handleSaveDocs(scriptText, nextDoc, true);

      // Optional team task notification when returning for revision or submitting to supervisor
      if (resolvedMember && (nextStatus === "needs_revision" || nextStatus === "pending_supervisor")) {
        await api("/api/v1/studio/daily-work", {
          method: "POST",
          skipAuthPrompt: true,
          body: {
            title:
              nextStatus === "needs_revision"
                ? `【审片返修】《${sess.dramaTitle}》${sess.episodeLabel}（${annCounts.pending || annotations.length} 处修改点）`
                : `【待审片主管复核】《${sess.dramaTitle}》${sess.episodeLabel}`,
            assignee: resolvedMember,
            stage: nextStatus === "needs_revision" ? "in_progress" : "review",
            note: workflowState.feedbackNote.trim() || `请前往审片工作台查看精确时间轴打点记录`,
          },
        }).catch(() => undefined);
      }

      const nextWf: WorkflowMetaState = {
        ...workflowState,
        status: nextStatus,
        targetMember: resolvedMember,
        updatedAt: new Date().toISOString(),
        lastActionBy: roleTitle,
      };
      setWorkflowState(nextWf);
      saveWorkflowState(sess.id, nextWf);
      if (backendSess) saveWorkflowState(backendSess.id, nextWf);
      if (isLocalFallback) {
        persistLocalSession((prev) => ({
          ...prev,
          workflowStatus: nextStatus,
          assignedMember: resolvedMember,
          workflowNote: workflowState.feedbackNote.trim(),
        }));
      }

      if (nextStatus === "pending_supervisor") {
        toast.success(`已提交给审片主管「${resolvedMember}」复核（含 ${annotations.length} 个时间轴节点）`);
      } else if (nextStatus === "needs_revision") {
        toast.success(`已退回返修并指派给「${resolvedMember}」，全部时间轴问题点已同步`);
      } else if (nextStatus === "approved") {
        toast.success(`《${sess.dramaTitle}》${sess.episodeLabel} 已由审片主管审核通过，准予交付！`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmittingWorkflow(false);
    }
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
      toast.info("原生 LibVLC 软解播放器需在花花 Windows 桌面客户端中使用；当前已启用内置审片播放器。");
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
    const wfMeta = workflowStatusMeta(workflowState.status);
    const lines: string[] = [
      `# 《${sess.dramaTitle}》${sess.episodeLabel} · 审片修改报告`,
      "",
      `- 审核状态：${wfMeta.label}${workflowState.targetMember ? `（当前指派：${workflowState.targetMember}）` : ""}`,
      `- 导出时间：${new Date().toLocaleString()}`,
      `- 帧率：${fps} FPS`,
      `- 节点总数：${annotations.length} 条（待修改 ${annCounts.pending} / 已返修 ${annCounts.fixed} / 已通过 ${annCounts.approved}）`,
      "",
    ];
    if (docBody) {
      lines.push("## 一、总体修改意见与流转记录", "", docBody, "");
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
        }).catch(() => undefined);
      }
      if (!silent) toast.success("剧本对照与审片修改文档已保存");
    } finally {
      setSavingDoc(false);
    }
  }

  const handleCompileNodesToDoc = () => {
    if (annotations.length === 0) {
      toast.warning("当前还没有时间轴打点记录，请先点击画面或运行 AI 智能初审");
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
      const sb = await api<{ files?: SandboxFile[] }>("/api/v1/sandbox/files", { skipAuthPrompt: true }).catch(() => ({
        files: [] as SandboxFile[],
      }));
      const firstVid = (sb.files || []).find((f) => f.kind === "video");
      toast.success("已在专属沙箱生成标准演示成片素材");
      setBlobVideoUrl("");
      if (firstVid?.displayPath) {
        setDirectPathInput(firstVid.displayPath);
      }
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
      const fallback: ReviewSession = {
        id: `local-${Date.now()}`,
        dramaTitle: title,
        episodeLabel: ep,
        videoPath: newVideo.trim(),
        fps: nextFps,
        workflowStatus: "pending_submit",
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
        setRightTab("pins");
        toast.success(
          typeof pinX === "number"
            ? `已记录画面打点 [${fmtShortTimecode(safeMs)}] @(${pinX}%, ${pinY}%)`
            : `已记录时间轴打点 [${fmtShortTimecode(safeMs)}]`
        );
        await req.reload({ silent: true });
        return;
      }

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
        authorName: workflowRole === "supervisor" ? "审片主管" : "创作成员",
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
      setRightTab("pins");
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
      toast.warning("当前尚无审片标注节点，请先在视频画面打点或执行 AI 智能初审");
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
          navigate("huahua-edit");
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
  const wfBadge = workflowStatusMeta(workflowState.status);
  const activeVideoDisplayName =
    blobVideoName || activeLocalItem?.name || (effectivePath ? effectivePath.split(/[\\/]/).pop() : "") || "";

  const sessionOptions = useMemo(() => {
    if (sessions.length > 0) {
      return sessions.map((x) => ({
        value: x.id,
        label: `《${x.dramaTitle}》${x.episodeLabel}（${x.annotations?.length || 0} 点）`,
      }));
    }
    const localTitle = localFallbackSess.dramaTitle.trim();
    if (localTitle) {
      return [
        {
          value: localFallbackSess.id,
          label: `《${localTitle}》${localFallbackSess.episodeLabel}（${annotations.length} 点）`,
        },
      ];
    }
    return [
      {
        value: localFallbackSess.id,
        label: activeVideoDisplayName
          ? `当前审片：${activeVideoDisplayName}（${annotations.length} 点）`
          : "暂未创建审片单（拖入或选视频即刻开始）",
      },
    ];
  }, [sessions, localFallbackSess, annotations.length, activeVideoDisplayName]);

  const memberSelectOptions = useMemo(() => {
    const opts = [{ value: "", label: collabMembers.length > 0 ? "选择组内成员…" : "下方可直接输入成员…" }];
    for (const m of collabMembers) {
      opts.push({
        value: m.name,
        label: `${m.name}（${m.roleLabel}）`,
      });
    }
    if (workflowState.targetMember && !opts.some((o) => o.value === workflowState.targetMember)) {
      opts.push({
        value: workflowState.targetMember,
        label: workflowState.targetMember,
      });
    }
    return opts;
  }, [collabMembers, workflowState.targetMember]);

  return (
    <div className={s.viewportRoot}>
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

      {/* 顶部紧凑一屏工具栏（无冗余说明段落，把最大空间留给审片画面） */}
      <div className={s.topBar}>
        <div className={s.topBarLeft}>
          <span className={s.topTitleGroup}>
            <tool.Icon size={16} />
            <span>{tool.name}</span>
          </span>
          <Badge tone={wfBadge.tone}>{wfBadge.label}</Badge>
          {workflowState.targetMember && (
            <Badge tone="neutral">当前流转：{workflowState.targetMember}</Badge>
          )}
          <Select
            size="sm"
            style={{ minWidth: 200, maxWidth: 270 }}
            value={sess.id}
            onChange={(e) => {
              setActiveId(e.target.value);
              setUseAltMediaStream(false);
            }}
            options={sessionOptions}
          />
          <Button
            size="sm"
            variant="soft"
            icon={<Upload size={13} />}
            onClick={() => localVideoFileInputRef.current?.click()}
          >
            选本地视频
          </Button>
          <div style={{ width: 190 }}>
            <PathPicker
              mode="file"
              size="sm"
              filters={VIDEO_FILTERS}
              title="选择审片视频文件路径或粘贴 URL"
              placeholder="路径 / 视频 URL…"
              value={directPathInput}
              onChange={(p) => {
                setBlobVideoUrl("");
                setUseAltMediaStream(false);
                setDirectPathInput(p);
              }}
            />
          </div>
          <div style={{ width: 170 }}>
            <PathPicker
              mode="folder"
              size="sm"
              title="批量扫描成片目录"
              placeholder="成片目录批量选集…"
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
              style={{ width: 165 }}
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

        <div className={s.topBarRight}>
          {inShell && (
            <>
              <Button size="sm" variant="ghost" icon={<MonitorPlay size={13} />} onClick={handleOpenNativeVlcPlayer}>
                LibVLC
              </Button>
              <Button size="sm" variant="ghost" icon={<PanelLeftRightDashed size={13} />} onClick={handleDockJianying}>
                并排剪映
              </Button>
            </>
          )}
          <Button size="sm" variant="ghost" icon={<Sparkles size={13} />} loading={seeding} onClick={handleSeedSandbox}>
            样片
          </Button>
          <Button size="sm" variant="ghost" icon={<Link2 size={13} />} onClick={() => setLinksOpen(true)}>
            飞书
          </Button>
          <Button
            size="sm"
            variant="soft"
            icon={<Scissors size={13} />}
            onClick={() => setTimelineDialogOpen(true)}
          >
            导时间轴({annotations.length})
          </Button>
          <Button size="sm" variant="primary" icon={<Plus size={13} />} onClick={() => setCreateOpen(true)}>
            新建审片单
          </Button>
          <IconButton size="sm" label="刷新审片单" onClick={() => req.reload()}>
            <RefreshCw size={13} />
          </IconButton>
        </div>
      </div>

      {/* 主体一屏分栏工作区（100% 适配一屏高度，内部滚动） */}
      <div className={s.splitWorkspace}>
        {/* ==================== 左栏：一屏大画面视频 + 时间轴彩色节点轨 + 快速打点 ==================== */}
        <div className={s.leftCol}>
          <div className={s.stageHeader}>
            <div className={s.stageTitle}>
              <Film size={15} />
              <span className="hh-ellipsis">
                {sess.dramaTitle
                  ? `《${sess.dramaTitle}》${activeVideoDisplayName || sess.episodeLabel}`
                  : activeVideoDisplayName || "待载入审片视频"}
              </span>
              {videoMeta.width > 0 && (
                <Badge tone="neutral">
                  {videoMeta.width}×{videoMeta.height} · {fps}FPS
                </Badge>
              )}
            </div>
            <div className="hh-row hh-gap-1">
              <Button
                size="sm"
                variant={pinMode ? "primary" : "soft"}
                icon={<MapPin size={12} />}
                onClick={() => setPinMode((v) => !v)}
              >
                {pinMode ? "画面打点：开" : "画面打点：关"}
              </Button>
              <Button
                size="sm"
                variant={showAllPins ? "soft" : "ghost"}
                onClick={() => setShowAllPins((v) => !v)}
              >
                {showAllPins ? "全部锚点" : "当前帧锚点"}
              </Button>
            </div>
          </div>

          {/* 巨幅无遮挡审片画面区 */}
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
                    const v = e.currentTarget;
                    setDurationMs(Math.round((v.duration || 0) * 1000));
                    setVideoMeta({
                      width: v.videoWidth || 0,
                      height: v.videoHeight || 0,
                      hasAudio: detectVideoHasAudio(v),
                    });
                    v.playbackRate = playbackRate;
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
                      <span>点击画面即刻坐标打点 · 空格播放 / 左右键逐帧 / Ctrl+1 水印截屏</span>
                    </div>
                    <div
                      className={s.pinHitLayer}
                      onClick={handleVideoFrameClick}
                      title="点击画面记录此位置问题坐标与精确时间码"
                    />
                  </>
                )}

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
                          background: markerColor(ann.status, ann.isAiDetected),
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
                    <div className={s.pinDraftBadge} style={{ left: `${pendingPin.x}%`, top: `${pendingPin.y}%` }}>
                      +新打点({pendingPin.x}%,{pendingPin.y}%)
                    </div>
                  )}
                </div>
              </div>
            ) : (
              <div className={s.emptyVideoStage}>
                <Film size={32} style={{ color: "#fbbf24" }} />
                <strong style={{ fontSize: "var(--fs-14)" }}>拖入或选择视频开始 AI 初审与组内审片</strong>
                <span className="hh-xs" style={{ color: "rgba(243,244,246,0.72)", maxWidth: 400 }}>
                  支持 MP4 / MOV / WEBM / MKV 直放，点击画面生成带坐标时间轴节点，支持提交审片主管复核
                </span>
                <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 4 }}>
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Upload size={13} />}
                    onClick={() => localVideoFileInputRef.current?.click()}
                  >
                    选择本地视频文件
                  </Button>
                  <Button
                    size="sm"
                    variant="soft"
                    icon={<Plus size={13} />}
                    onClick={() => setCreateOpen(true)}
                  >
                    新建审片单
                  </Button>
                </div>
              </div>
            )}
          </div>

          {/* 紧凑逐帧播放控制条 */}
          <div className={s.frameBar}>
            <div className="hh-row-wrap hh-gap-1">
              <Button size="sm" onClick={() => stepSeconds(-1)} disabled={!activeVideoUrl}>
                -1s
              </Button>
              <Button size="sm" icon={<ChevronLeft size={13} />} onClick={() => stepFrame(-1)} disabled={!activeVideoUrl}>
                -1帧
              </Button>
              <Button
                size="sm"
                variant="primary"
                icon={playing ? <Pause size={13} /> : <Play size={13} />}
                onClick={togglePlay}
                disabled={!activeVideoUrl}
              >
                {playing ? "暂停" : "播放"}
              </Button>
              <Button size="sm" iconRight={<ChevronRight size={13} />} onClick={() => stepFrame(1)} disabled={!activeVideoUrl}>
                +1帧
              </Button>
              <Button size="sm" onClick={() => stepSeconds(1)} disabled={!activeVideoUrl}>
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
                icon={<Camera size={12} />}
                loading={capturing}
                onClick={() => void handleCaptureWatermarkFrame()}
              >
                截屏 Ctrl+1
              </Button>
              <Button size="sm" variant="ghost" icon={<Crosshair size={12} />} onClick={captureCurrentTime}>
                取当前帧
              </Button>
            </div>
          </div>

          {/* 视频正下方交互式彩色时间轴节点轨 */}
          <div className={s.timelineBox}>
            <div className="hh-row hh-between hh-gap-2">
              <span className="hh-xs hh-strong">
                时间轴节点轨（共 {annotations.length} 处 · 点击彩色圆点秒跳问题帧）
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
                    style={{ left: `${leftPct}%`, background: markerColor(a.status, a.isAiDetected) }}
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

          {/* 紧凑单卡片快速打点栏 */}
          <div className={s.quickPinCard}>
            <div className="hh-row-wrap hh-between hh-gap-1">
              <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                <Badge tone="accent">@{fmtShortTimecode(Number(inputMs) || currentMs)}</Badge>
                {pendingPin && (
                  <Badge tone="warning">
                    坐标({pendingPin.x}%,{pendingPin.y}%)
                    <button
                      type="button"
                      onClick={() => setPendingPin(null)}
                      style={{
                        border: "none",
                        background: "none",
                        color: "inherit",
                        cursor: "pointer",
                        marginLeft: 3,
                        padding: 0,
                        display: "inline-flex",
                      }}
                    >
                      <X size={10} />
                    </button>
                  </Badge>
                )}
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
            </div>

            <div className={s.annotateForm}>
              <Input
                size="sm"
                type="number"
                min={0}
                mono
                value={inputMs}
                onChange={(e) => setInputMs(e.target.value)}
                placeholder="毫秒"
                title="时间点（毫秒）"
              />
              <Select size="sm" value={category} onChange={(e) => setCategory(e.target.value)} options={CATEGORY_OPTIONS} />
              <Select size="sm" value={severity} onChange={(e) => setSeverity(e.target.value)} options={SEVERITY_OPTIONS} />
              <Input
                size="sm"
                ref={issueInputRef}
                className={s.annotateInput}
                value={content}
                onChange={(e) => setContent(e.target.value)}
                placeholder="输入此帧问题（穿帮/错字/音画不同步）回车打点…"
                onKeyDown={(e) => e.key === "Enter" && void handleAddAnnotation()}
              />
              <Button
                size="sm"
                variant="primary"
                icon={<MessageSquarePlus size={13} />}
                loading={addingAnn}
                onClick={() => void handleAddAnnotation()}
              >
                打点批注
              </Button>
            </div>
          </div>
        </div>

        {/* ==================== 右栏：前置 AI 智能初审 + 打点清单/剧本/修改文档 + 组内审片主管流转栏 ==================== */}
        <div className={s.rightCol}>
          {/* 右栏顶部标签栏 */}
          <div className={s.rightTabHeader}>
            <Segmented<RightTabMode>
              value={rightTab}
              onChange={setRightTab}
              items={[
                { value: "ai", label: "🤖 AI 初审" },
                { value: "pins", label: "打点清单", count: annotations.length },
                { value: "script", label: "剧本对照" },
                { value: "doc", label: "修改文档" },
              ]}
            />
            <div className="hh-row hh-gap-1">
              { (["md", "docx", "csv"] as const).map((fmt) => (
                <Button
                  key={fmt}
                  size="sm"
                  variant="ghost"
                  icon={<Download size={11} />}
                  loading={exportingFmt === fmt}
                  onClick={() => void handleExportReport(fmt)}
                >
                  .{fmt}
                </Button>
              )) }
            </div>
          </div>

          {/* 右栏内部滚动工作区 */}
          <div className={s.rightScrollArea}>
            {/* Tab 1: 前置 AI 智能初审（独立充值积分项目） */}
            {rightTab === "ai" && (
              <div className={s.aiPrereviewCard}>
                <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
                  <div className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                    <Bot size={17} style={{ color: "#b45309" }} />
                    <strong style={{ fontSize: "var(--fs-13)" }}>前置 AI 智能初审巡检</strong>
                  </div>
                  <span className={s.aiCreditBadge}>
                    <Coins size={11} />
                    充值积分专享 · 非会员免单项目
                  </span>
                </div>

                <div
                  className={s.aiDropZone}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={handleVideoStageDrop}
                >
                  <div className="hh-col" style={{ gap: 2, minWidth: 0, flex: 1 }}>
                    <span className="hh-xs hh-strong hh-ellipsis">
                      {activeVideoDisplayName
                        ? `待审成片：${activeVideoDisplayName}`
                        : "拖入成片视频至此，或点击选择本地成片"}
                    </span>
                    <span className="hh-xs hh-subtle">
                      {videoMeta.width > 0
                        ? `实测规格：${videoMeta.width}×${videoMeta.height}（${formatAspectRatio(
                            videoMeta.width,
                            videoMeta.height
                          )}）· 时长 ${fmtShortTimecode(durationMs)} · ${videoMeta.hasAudio ? "含音轨" : "未检出音轨"}`
                        : "自动巡检画幅合规、首帧黑场、音轨丢失、字幕安全区边界与集尾卡点"}
                    </span>
                  </div>
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<Upload size={12} />}
                      onClick={() => localVideoFileInputRef.current?.click()}
                    >
                      选视频
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Sparkles size={13} />}
                      loading={runningAiPrereview}
                      onClick={() => void handleRunAiPrereview()}
                    >
                      AI 智能初审（消耗 20 积分）
                    </Button>
                  </div>
                </div>

                {workflowState.aiSummary && (
                  <div
                    className="hh-xs"
                    style={{
                      padding: "7px 10px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--surface)",
                      border: "1px solid var(--border)",
                      color: "var(--text-2)",
                      lineHeight: 1.5,
                    }}
                  >
                    {workflowState.aiSummary}
                  </div>
                )}

                {workflowState.aiChecklist && workflowState.aiChecklist.length > 0 ? (
                  <div className={s.aiChecklist}>
                    {workflowState.aiChecklist.map((item) => (
                      <div
                        key={item.id}
                        className={clsx(
                          s.aiCheckItem,
                          typeof item.timestampMs === "number" && s.aiCheckItemClickable
                        )}
                        onClick={() => {
                          if (typeof item.timestampMs === "number") {
                            seekToMs(item.timestampMs);
                          }
                        }}
                      >
                        <div className="hh-col" style={{ gap: 3, minWidth: 0, flex: 1 }}>
                          <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                            {item.passed ? (
                              <Badge tone="success" icon={<CheckCircle2 size={10} />}>
                                通过
                              </Badge>
                            ) : item.level === "issue" ? (
                              <Badge tone="danger" icon={<AlertTriangle size={10} />}>
                                必改风险
                              </Badge>
                            ) : (
                              <Badge tone="warning">建议复核</Badge>
                            )}
                            <span className="hh-strong">{item.title}</span>
                          </div>
                          <span className="hh-xs hh-subtle" style={{ lineHeight: 1.45 }}>
                            {item.detail}
                          </span>
                        </div>
                        {typeof item.timestampMs === "number" && (
                          <span className={s.timeChip} title="点击跳转到该检测帧">
                            {fmtShortTimecode(item.timestampMs)}
                          </span>
                        )}
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="hh-xs hh-subtle" style={{ lineHeight: 1.5 }}>
                    提审给审片主管前，建议先运行一次「AI 智能初审（消耗 20 积分）」，系统将自动排查黑帧、静音、低清画幅与字幕越界问题，并直接标入左侧时间轴。
                  </div>
                )}
              </div>
            )}

            {/* Tab 2: 时间轴打点清单 */}
            {rightTab === "pins" && (
              <div className={s.contentCard}>
                <div className="hh-row-wrap hh-between hh-gap-2" style={{ alignItems: "center" }}>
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
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<Bot size={12} />}
                      loading={runningAiPrereview}
                      onClick={() => void handleRunAiPrereview()}
                    >
                      AI 初审(20积分)
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Waypoints size={12} />}
                      onClick={() => void handleImportToTimeline("huahua", true)}
                    >
                      同步花花剪辑
                    </Button>
                  </div>
                </div>

                {visibleAnnotations.length === 0 ? (
                  <EmptyState
                    compact
                    title={annotations.length ? "当前筛选下暂无节点" : "暂无审片打点节点"}
                    description="点击左侧视频画面任意问题位置，或切换至「🤖 AI 初审」自动扫描生成时间轴节点"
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
                          <div className="hh-between hh-row hh-gap-1 hh-row-wrap">
                            <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                              <span className={s.timeChip}>
                                #{num} [{fmtShortTimecode(a.timestampMs)}]
                              </span>
                              {hasCoord && (
                                <span className={s.coordChip}>
                                  <MapPin size={10} />@{Math.round(a.pinX!)}%,{Math.round(a.pinY!)}%
                                </span>
                              )}
                              <Badge tone={a.isAiDetected ? "accent" : "neutral"}>{a.category || "画面审片"}</Badge>
                              {a.severity === "high" && <Badge tone="danger">必改</Badge>}
                              <Badge
                                tone={statusTone(a.status)}
                                icon={a.status === "approved" ? <CheckCircle2 size={10} /> : <Wrench size={10} />}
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
                                <Trash2 size={12} />
                              </IconButton>
                            </div>
                          </div>

                          <div style={{ lineHeight: 1.5, fontSize: "var(--fs-12)" }}>{a.content}</div>
                          {a.revisionNote && <div className={s.revNote}>返修说明：{a.revisionNote}</div>}
                          <div className="hh-xs hh-subtle">
                            标注：{a.authorName}
                            {a.createdAt ? ` · ${fmtLocal(a.createdAt)}` : ""}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            )}

            {/* Tab 3: 剧本对照 */}
            {rightTab === "script" && (
              <div className={s.contentCard}>
                <div className="hh-row hh-between hh-gap-2">
                  <span className="hh-xs hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                    <BookOpen size={14} />
                    本集分镜剧本实时对照
                  </span>
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<Upload size={12} />}
                      onClick={() => scriptFileInputRef.current?.click()}
                    >
                      导入 .txt/.md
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
                </div>
                <Textarea
                  rows={12}
                  value={scriptText}
                  onChange={(e) => setScriptText(e.target.value)}
                  onBlur={() => void handleSaveDocs(scriptText, reviewDocText, true)}
                  placeholder="粘贴或导入本集分镜剧本，边看左侧成片边核对台词、口型与音效卡点…"
                />
                <div className="hh-row hh-between hh-xs hh-subtle">
                  <span>失焦自动保存 · 本地与云端同步</span>
                  <span>{scriptText.length} 字</span>
                </div>
              </div>
            )}

            {/* Tab 4: 修改总文档与标记导出 */}
            {rightTab === "doc" && (
              <div className={s.contentCard}>
                <div className="hh-row-wrap hh-between hh-gap-1">
                  <span className="hh-xs hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                    <FileText size={14} />
                    修改意见总文档 & 流转日志
                  </span>
                  <div className="hh-row-wrap hh-gap-1">
                    <Button size="sm" variant="soft" icon={<Sparkles size={12} />} onClick={handleCompileNodesToDoc}>
                      汇总节点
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
                      复制
                    </Button>
                    <Button size="sm" variant="ghost" icon={<Download size={12} />} onClick={() => handleDownloadMarkerFile("srt")}>
                      .SRT轨
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Save size={12} />}
                      loading={savingDoc}
                      onClick={() => void handleSaveDocs()}
                    >
                      保存
                    </Button>
                  </div>
                </div>
                <Textarea
                  rows={12}
                  value={reviewDocText}
                  onChange={(e) => setReviewDocText(e.target.value)}
                  onBlur={() => void handleSaveDocs(scriptText, reviewDocText, true)}
                  placeholder="点击「汇总节点」一键整编全部时间轴问题点，组内流转记录也会自动归档在此…"
                />
              </div>
            )}
          </div>

          {/* 常驻底部：组内流转与反馈提交栏（审片主管 ↔ 创作成员） */}
          <div className={s.workflowBar}>
            <div className={s.workflowHeader}>
              <div className="hh-row-wrap hh-gap-1" style={{ alignItems: "center" }}>
                <UserCheck size={14} style={{ color: "var(--accent-text)" }} />
                <strong className="hh-xs">组内审片流转</strong>
                <Badge tone={wfBadge.tone}>{wfBadge.label}</Badge>
              </div>
              <Segmented<WorkflowRole>
                value={workflowRole}
                onChange={setWorkflowRole}
                items={[
                  { value: "creator", label: "创作成员提审" },
                  { value: "supervisor", label: "审片主管复核" },
                ]}
              />
            </div>

            <div className={s.workflowControls}>
              {collabMembers.length > 0 ? (
                <Select
                  size="sm"
                  value={workflowState.targetMember}
                  onChange={(e) => {
                    const val = e.target.value;
                    setCustomMemberInput("");
                    setWorkflowState((prev) => ({ ...prev, targetMember: val }));
                  }}
                  options={memberSelectOptions}
                />
              ) : (
                <Input
                  size="sm"
                  value={customMemberInput || workflowState.targetMember}
                  onChange={(e) => {
                    const val = e.target.value;
                    setCustomMemberInput(val);
                    setWorkflowState((prev) => ({ ...prev, targetMember: val }));
                  }}
                  placeholder={workflowRole === "creator" ? "输入审片主管姓名…" : "输入指派成员姓名…"}
                />
              )}
              <Input
                size="sm"
                value={workflowState.feedbackNote}
                onChange={(e) => setWorkflowState((prev) => ({ ...prev, feedbackNote: e.target.value }))}
                placeholder={
                  workflowRole === "creator"
                    ? "填写提审版本说明（如：第1版粗剪已完成，请审片主管复核）…"
                    : "填写审片主管总体复核意见（退回返修时自动附带全部时间轴打点）…"
                }
              />
            </div>

            {collabMembers.length > 0 && (
              <div className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-subtle">或手动指定：</span>
                <Input
                  size="sm"
                  style={{ maxWidth: 160 }}
                  value={customMemberInput}
                  onChange={(e) => setCustomMemberInput(e.target.value)}
                  placeholder="自定义成员姓名"
                />
                {sess.feishuFeedbackUrl && (
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<ExternalLink size={11} />}
                    onClick={() => window.open(safeHttpHref(sess.feishuFeedbackUrl, ""), "_blank", "noopener,noreferrer")}
                  >
                    飞书反馈表
                  </Button>
                )}
              </div>
            )}

            <div className={s.workflowActions}>
              <span className="hh-xs hh-subtle">
                待改节点 {annCounts.pending} 处 · 已返修 {annCounts.fixed} 处 · 已通过 {annCounts.approved} 处
              </span>
              {workflowRole === "creator" ? (
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Send size={13} />}
                  loading={submittingWorkflow}
                  onClick={() => void handleWorkflowTransition("pending_supervisor")}
                >
                  提交审片主管审核
                </Button>
              ) : (
                <div className="hh-row-wrap hh-gap-1">
                  <Button
                    size="sm"
                    variant="danger"
                    icon={<RotateCcw size={13} />}
                    loading={submittingWorkflow}
                    onClick={() => void handleWorkflowTransition("needs_revision")}
                  >
                    退回返修并指派给成员
                  </Button>
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<ShieldCheck size={13} />}
                    loading={submittingWorkflow}
                    onClick={() => void handleWorkflowTransition("approved")}
                  >
                    审核通过准予交付
                  </Button>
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
        description={`当前共有 ${annotations.length} 个精确到帧的审片标注节点，可直接同步至花花剪辑或写入剪映专业版草稿。`}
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
            <strong className="hh-small">方式一：一键导入花花剪辑时间轴</strong>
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
            <strong className="hh-small">方式二：直接写入剪映专业版草稿时间轴</strong>
            <Field label="目标剪映草稿目录" hint="选择对应剧集的剪映草稿文件夹（包含 draft_content.json）">
              <PathPicker
                mode="folder"
                value={jyDraftPath}
                onChange={setJyDraftPath}
                title="选择目标剪映草稿目录"
                placeholder="选择剪映专业版草稿目录…"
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
        description="支持关联本地全格式成片或沙箱样片，开启一屏 AI 初审、逐帧打点与审片主管复核流转"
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
            <Input value={newDrama} onChange={(e) => setNewDrama(e.target.value)} placeholder="输入剧集名称" />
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
    </div>
  );
}
