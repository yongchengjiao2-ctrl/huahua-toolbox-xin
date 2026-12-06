import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Camera,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Crosshair,
  Download,
  ExternalLink,
  Film,
  FolderOpen,
  Link2,
  MessageSquarePlus,
  MonitorPlay,
  PanelLeftRightDashed,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
  Wrench,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage, postDesktopShellMessage } from "@/core/desktop";
import { clsx, fmtBytes } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { useIsActiveWindow } from "@/core/window";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  PathPicker,
  Segmented,
  Select,
  Toolbar,
  prompt,
  toast,
} from "@/ui";
import { fmtLocal, safeHttpHref, uploadForm } from "./shared";
import ws from "./ws.module.css";
import s from "./ReviewWorkspace.module.css";

interface ReviewAnnotation {
  id: string;
  timestampMs: number;
  frameNumber: number;
  timecode: string;
  category: string;
  content: string;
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

type AnnFilter = "all" | "pending_fix" | "fixed" | "approved";

const VIDEO_FILTERS = [
  { name: "全部视频格式", extensions: ["mp4", "mkv", "mov", "avi", "flv", "wmv", "m4v", "webm", "ts", "m2ts"] },
];

const CATEGORY_OPTIONS = [
  { value: "画面审片", label: "画面审片" },
  { value: "节奏剪辑", label: "节奏剪辑" },
  { value: "字幕文案", label: "字幕文案" },
  { value: "音效配音", label: "音效配音" },
  { value: "特效合成", label: "特效合成" },
];

const STATUS_OPTIONS = [
  { value: "pending_fix", label: "待修改" },
  { value: "fixed", label: "已返修" },
  { value: "approved", label: "核验通过" },
];

function fmtMsClock(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const h = Math.floor(safe / 3600000);
  const m = Math.floor((safe % 3600000) / 60000);
  const sec = Math.floor((safe % 60000) / 1000);
  const rem = safe % 1000;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}.${String(rem).padStart(3, "0")}`;
}

function statusTone(st: string): "warning" | "info" | "success" {
  if (st === "approved") return "success";
  if (st === "fixed") return "info";
  return "warning";
}

function markerColor(st: string): string {
  if (st === "approved") return "var(--success)";
  if (st === "fixed") return "var(--info)";
  return "var(--warning)";
}

function isAbsoluteLocalPath(p?: string): boolean {
  if (!p) return false;
  return /^[a-zA-Z]:[\\/]/.test(p) || p.startsWith("\\\\") || p.startsWith("/");
}

function needsAutoTranscode(p?: string): boolean {
  if (!p) return false;
  return /\.(mkv|avi|flv|wmv|ts|m2ts)$/i.test(p.trim());
}

export default function ReviewWorkspace({ tool }: ToolPageProps) {
  const activeWin = useIsActiveWindow();
  const inShell = isInDesktopShell();
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const [activeId, setActiveId] = useState("");
  const [annFilter, setAnnFilter] = useState<AnnFilter>("all");
  const [selectedAnnId, setSelectedAnnId] = useState("");
  const [currentMs, setCurrentMs] = useState(0);
  const [durationMs, setDurationMs] = useState(0);
  const [playing, setPlaying] = useState(false);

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
  const [inputMs, setInputMs] = useState("1500");
  const [category, setCategory] = useState("画面审片");
  const [content, setContent] = useState("");
  const [addingAnn, setAddingAnn] = useState(false);
  const [seeding, setSeeding] = useState(false);

  // 新建审片单弹窗
  const [createOpen, setCreateOpen] = useState(false);
  const [newDrama, setNewDrama] = useState("");
  const [newEp, setNewEp] = useState("第02集");
  const [newVideo, setNewVideo] = useState("");
  const [newFps, setNewFps] = useState("30");
  const [creating, setCreating] = useState(false);

  const req = useAsync(async () => {
    const [revRes, sbRes] = await Promise.all([
      api<{ sessions: ReviewSession[] }>("/api/v1/studio/reviews"),
      api<{ files: SandboxFile[] }>("/api/v1/sandbox/files", { skipAuthPrompt: true }).catch(() => ({ files: [] })),
    ]);
    return {
      sessions: revRes.sessions || [],
      videos: (sbRes.files || []).filter((f) => f.kind === "video"),
    };
  }, []);

  const sessions = req.data?.sessions || [];
  const videos = req.data?.videos || [];

  useEffect(() => {
    if (!sessions.length) {
      setActiveId("");
      return;
    }
    if (!activeId || !sessions.some((x) => x.id === activeId)) {
      setActiveId(sessions[0].id);
    }
  }, [sessions, activeId]);

  const sess = useMemo(() => sessions.find((x) => x.id === activeId) || null, [sessions, activeId]);
  const fps = sess?.fps || 30;

  // 同步当前审片单绑定的目录与飞书链接
  useEffect(() => {
    if (!sess) return;
    if (sess.localFolderPath && !localFolder) {
      setLocalFolder(sess.localFolderPath);
    }
    setFeishuScript(sess.feishuScriptUrl || "");
    setFeishuFeedback(sess.feishuFeedbackUrl || "");
  }, [sess?.id]); // eslint-disable-line react-hooks/exhaustive-deps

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

  const activeVideoUrl = useMemo(() => {
    if (activeLocalItem) {
      return authMediaUrl(activeLocalItem.streamUrl);
    }
    if (sess?.videoPath && isAbsoluteLocalPath(sess.videoPath)) {
      const trans = needsAutoTranscode(sess.videoPath) ? "&transcode=auto" : "";
      return authMediaUrl(`/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(sess.videoPath)}${trans}`);
    }
    if (sess?.mediaUrl) return authMediaUrl(sess.mediaUrl);
    if (sess?.videoPath) return authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(sess.videoPath)}`);
    if (videos[0]?.streamUrl) return authMediaUrl(videos[0].streamUrl);
    return "";
  }, [activeLocalItem, sess, videos]);

  const resolvedNativeVideoPath = activeLocalPath || (sess?.videoPath && isAbsoluteLocalPath(sess.videoPath) ? sess.videoPath : "");

  const annotations = sess?.annotations || [];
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

  const seekToMs = useCallback(
    (ms: number) => {
      const clamped = Math.max(0, ms);
      const v = videoRef.current;
      if (v) {
        v.currentTime = clamped / 1000;
        v.pause();
      }
      if (inShell) {
        postDesktopShellMessage({ type: "review_player_seek", action: "review_player_seek", timestampMs: Math.round(clamped) });
      }
      setCurrentMs(clamped);
      setInputMs(String(Math.round(clamped)));
    },
    [inShell]
  );

  const stepFrame = useCallback(
    (deltaFrames: number) => {
      const v = videoRef.current;
      if (!v) return;
      v.pause();
      const stepSec = deltaFrames / Math.max(1, fps);
      const next = Math.max(0, Math.min(v.duration || 999999, (v.currentTime || 0) + stepSec));
      v.currentTime = next;
      const ms = Math.round(next * 1000);
      setCurrentMs(ms);
      setInputMs(String(ms));
    },
    [fps]
  );

  const togglePlay = useCallback(() => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) void v.play();
    else v.pause();
  }, []);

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

      const epLabel = activeLocalItem?.name || (sess ? `${sess.dramaTitle}_${sess.episodeLabel}` : "审片截帧");
      const fontSize = Math.max(18, Math.round(canvas.width * 0.022));
      ctx.font = `600 ${fontSize}px "Microsoft YaHei UI", sans-serif`;
      ctx.fillStyle = "#ffffff";
      ctx.textBaseline = "middle";
      ctx.fillText(`${epLabel}    ${tc}  (F${frameNum})`, Math.max(16, Math.round(canvas.width * 0.018)), canvas.height - barH / 2);

      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
      if (!blob) throw new Error("生成 PNG 截帧失败");

      let copied = false;
      try {
        const ClipItem = (window as any).ClipboardItem;
        if (navigator.clipboard && typeof navigator.clipboard.write === "function" && ClipItem) {
          await navigator.clipboard.write([new ClipItem({ "image/png": blob })]);
          copied = true;
        }
      } catch {
        /* fallback when clipboard permission restricted */
      }

      if (sess) {
        const fileName = `capture_${ms}ms_F${frameNum}.png`;
        await uploadForm(
          "/api/v1/studio/reviews/snapshot",
          { sessionId: sess.id, timestampMs: String(ms), note: `Ctrl+1 水印截帧 ${tc}` },
          blob,
          fileName
        );
        await req.reload({ silent: true });
      }

      toast.success(copied ? `已截帧加水印并复制剪贴板（${tc} · F${frameNum}）` : `已保存带时间码水印截帧（${tc} · F${frameNum}）`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCapturing(false);
    }
  }, [capturing, inShell, resolvedNativeVideoPath, fps, activeLocalItem, sess, req]);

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
        setActiveLocalPath(res.videos[0].fullPath);
        toast.success(`已扫描载入 ${res.videos.length} 个全格式成片（支持 MKV / MOV / AVI / FLV / MP4）`);
      } else {
        setActiveLocalPath("");
        toast.info("该文件夹下未找到常见视频文件");
      }
      if (sess && res.folder) {
        await api("/api/v1/studio/reviews/links", {
          method: "POST",
          body: {
            sessionId: sess.id,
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
      toast.info("原生 LibVLC 软解播放器需在花花 Windows 桌面客户端中使用；浏览器模式已自动启用 FFmpeg 兼容流。");
      return;
    }
    postDesktopShellMessage({
      type: "open_review_player",
      action: "open_review_player",
      mode: "window",
      videoPath: resolvedNativeVideoPath,
      folderPath: localFolder,
      dramaTitle: sess?.dramaTitle || "花花审片",
    });
    toast.success("已启动原生 LibVLC 软解审片播放器（防绿屏 · 4MB 非 C 盘预缓存）");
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

  async function handleExportReport(format: "md" | "html" | "csv" | "docx") {
    if (!sess) return;
    setExportingFmt(format);
    try {
      await downloadFile(
        `/api/v1/studio/reviews/export${qs({ sessionId: sess.id, format })}`,
        `${sess.dramaTitle}_${sess.episodeLabel}_审片批注.${format}`
      );
      toast.success(`审片批注报告 (.${format.toUpperCase()}) 已导出`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingFmt("");
    }
  }

  async function handleSaveFeishuLinks() {
    if (!sess) return;
    setSavingLinks(true);
    try {
      await api("/api/v1/studio/reviews/links", {
        method: "POST",
        body: {
          sessionId: sess.id,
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
  }

  async function handleSeedSandbox() {
    setSeeding(true);
    try {
      await api("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
      toast.success("已在专属沙箱生成标准演示成片素材");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSeeding(false);
    }
  }

  async function handleCreateSession() {
    setCreating(true);
    try {
      const res = await api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
        method: "POST",
        body: {
          dramaTitle: newDrama.trim() || "风雪断魂刀",
          episodeLabel: newEp.trim() || "第01集",
          videoPath: newVideo.trim(),
          fps: Math.max(1, Number(newFps || 30)),
        },
      });
      setCreateOpen(false);
      setNewDrama("");
      setActiveLocalPath("");
      await req.reload({ silent: true });
      if (res.session?.id) setActiveId(res.session.id);
      toast.success("审片单已创建");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  }

  async function handleAddAnnotation() {
    if (!sess) return;
    if (!content.trim()) {
      toast.warning("请填写逐帧修改意见");
      return;
    }
    const v = videoRef.current;
    const timestampMs = inputMs.trim() !== "" ? Number(inputMs) : Math.round(((v && v.currentTime) || 0) * 1000);
    setAddingAnn(true);
    try {
      const res = await api<{ session?: ReviewSession; annotation?: ReviewAnnotation }>("/api/v1/studio/reviews/annotate", {
        method: "POST",
        body: {
          sessionId: sess.id,
          timestampMs: Math.max(0, Number.isFinite(timestampMs) ? Math.round(timestampMs) : 0),
          category,
          content: content.trim(),
        },
      });
      setContent("");
      if (res.annotation?.id) setSelectedAnnId(res.annotation.id);
      toast.success("帧精确批注已记录");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAddingAnn(false);
    }
  }

  async function handleUpdateStatus(ann: ReviewAnnotation, nextStatus: string, revisionNote?: string) {
    if (!sess) return;
    try {
      await api("/api/v1/studio/reviews/status", {
        method: "POST",
        body: {
          sessionId: sess.id,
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
      title: `返修说明 · ${ann.timecode}`,
      message: ann.content,
      defaultValue: ann.revisionNote || "",
      placeholder: "记录修改方案或已返修版本号…",
      multiline: true,
    });
    if (val === null) return;
    await handleUpdateStatus(ann, ann.status, val.trim());
  }

  const currentFrame = Math.round((currentMs / 1000) * fps);

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="全格式本地/目录成片直放（MKV/MOV/AVI/FLV 自动 FFmpeg 兼容流 + LibVLC 软解）、Ctrl+1 水印截屏与多格式批注报告导出"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<MonitorPlay />} onClick={handleOpenNativeVlcPlayer}>
              原生 LibVLC 播放
            </Button>
            {inShell && (
              <Button icon={<PanelLeftRightDashed />} onClick={handleDockJianying}>
                剪映联动停靠
              </Button>
            )}
            <Button icon={<Sparkles />} loading={seeding} onClick={handleSeedSandbox}>
              沙箱样片
            </Button>
            <Button variant="primary" icon={<Plus />} onClick={() => setCreateOpen(true)}>
              新建审片单
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 本机成片文件夹批量选片 + 飞书文档快捷入口 */}
        <Panel title="本地成片目录批量选片 & 飞书文档联动" icon={<FolderOpen />}>
          <div className="hh-col hh-gap-3">
            <div className="hh-row hh-gap-2 hh-row-wrap" style={{ alignItems: "center" }}>
              <div style={{ flex: 1, minWidth: 280 }}>
                <PathPicker
                  mode="folder"
                  size="sm"
                  title="选择待审片的本机或局域网成片文件夹"
                  placeholder="选择成片文件夹（自动识别 .mp4 / .mkv / .mov / .avi / .flv 等全格式）"
                  value={localFolder}
                  onChange={(p) => {
                    setLocalFolder(p);
                    if (p.trim()) void handleScanLocalFolder(p);
                  }}
                />
              </div>
              <Button size="sm" variant="soft" loading={scanningFolder} onClick={() => void handleScanLocalFolder()}>
                扫描目录 ({localVideos.length})
              </Button>
              {sess && (
                <Button size="sm" icon={<Link2 />} onClick={() => setLinksOpen(true)}>
                  飞书文档配置
                </Button>
              )}
              {sess?.feishuScriptUrl && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<ExternalLink />}
                  onClick={() => window.open(safeHttpHref(sess.feishuScriptUrl, ""), "_blank", "noopener,noreferrer")}
                >
                  剧本文档
                </Button>
              )}
              {sess?.feishuFeedbackUrl && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<ExternalLink />}
                  onClick={() => window.open(safeHttpHref(sess.feishuFeedbackUrl, ""), "_blank", "noopener,noreferrer")}
                >
                  飞书反馈表
                </Button>
              )}
            </div>

            {localVideos.length > 0 && (
              <div className="hh-row hh-gap-2 hh-row-wrap" style={{ alignItems: "center" }}>
                <span className="hh-xs hh-subtle">当前剧集（{localVideos.length} 集）：</span>
                <Select
                  size="sm"
                  style={{ minWidth: 300, maxWidth: 480 }}
                  value={activeLocalPath}
                  onChange={(e) => setActiveLocalPath(e.target.value)}
                  options={localVideos.map((v) => ({
                    value: v.fullPath,
                    label: `${v.relPath} (${fmtBytes(v.sizeBytes)}${v.needsTranscode ? " · 自动兼容转流" : ""})`,
                  }))}
                />
                {activeLocalItem?.needsTranscode && (
                  <Badge tone="info">FFmpeg 实时兼容流 · 桌面端可切换 LibVLC 硬/软解</Badge>
                )}
              </div>
            )}
          </div>
        </Panel>

        <Toolbar>
          <Select
            size="sm"
            style={{ minWidth: 240, maxWidth: 360 }}
            value={activeId}
            onChange={(e) => setActiveId(e.target.value)}
            placeholder={sessions.length ? undefined : "暂无审片单"}
            options={sessions.map((x) => ({
              value: x.id,
              label: `《${x.dramaTitle}》${x.episodeLabel}（${x.annotations?.length || 0} 条批注）`,
            }))}
          />
          {sess && (
            <div className="hh-row hh-gap-1">
              {(["md", "html", "csv", "docx"] as const).map((fmt) => (
                <Button
                  key={fmt}
                  size="sm"
                  variant="ghost"
                  icon={<Download size={13} />}
                  loading={exportingFmt === fmt}
                  onClick={() => void handleExportReport(fmt)}
                >
                  {fmt.toUpperCase()}
                </Button>
              ))}
            </div>
          )}
          <Toolbar.Spacer />
          <Segmented<AnnFilter>
            value={annFilter}
            onChange={setAnnFilter}
            items={[
              { value: "all", label: "全部", count: annCounts.all },
              { value: "pending_fix", label: "待修改", count: annCounts.pending },
              { value: "fixed", label: "已返修", count: annCounts.fixed },
              { value: "approved", label: "已通过", count: annCounts.approved },
            ]}
          />
        </Toolbar>

        {req.loading && !req.data ? (
          <Panel>
            <LoadingBlock rows={5} />
          </Panel>
        ) : req.error ? (
          <ErrorState error={req.error} onRetry={() => req.reload()} />
        ) : !sess ? (
          <Panel>
            <EmptyState
              cat
              title="还没有审片会话"
              description="点击右上角「新建审片单」关联本地或沙箱成片，开始逐帧审片与返修打点"
              action={
                <Button variant="primary" icon={<Plus />} onClick={() => setCreateOpen(true)}>
                  新建审片单
                </Button>
              }
            />
          </Panel>
        ) : (
          <div className={ws.splitWide}>
            {/* 左侧播放器与打点台 */}
            <Panel
              title={`《${sess.dramaTitle}》${activeLocalItem ? activeLocalItem.name : sess.episodeLabel}`}
              icon={<Film />}
              subtitle={`${fps} FPS · 空格播放 / 左右键逐帧 / Ctrl+1 带水印截屏`}
            >
              <div className={ws.sectionGap}>
                <div className={s.playerShell}>
                  {activeVideoUrl ? (
                    <video
                      ref={videoRef}
                      key={activeVideoUrl}
                      src={activeVideoUrl}
                      controls
                      crossOrigin="anonymous"
                      className={s.video}
                      onTimeUpdate={(e) => setCurrentMs(Math.round(e.currentTarget.currentTime * 1000))}
                      onLoadedMetadata={(e) => setDurationMs(Math.round((e.currentTarget.duration || 0) * 1000))}
                      onPlay={() => setPlaying(true)}
                      onPause={() => setPlaying(false)}
                    />
                  ) : (
                    <EmptyState
                      cat
                      compact
                      title="尚未关联可播放的成片视频"
                      description="在上方选择本地成片目录批量载入，或点击生成沙箱演示 MP4"
                      action={
                        <Button size="sm" variant="soft" icon={<Sparkles />} loading={seeding} onClick={handleSeedSandbox}>
                          生成沙箱演示样片
                        </Button>
                      }
                    />
                  )}
                </div>

                {/* 逐帧控制条 + Ctrl+1 水印截屏 */}
                <div className={s.frameBar}>
                  <div className="hh-row hh-gap-1">
                    <Button size="sm" icon={<ChevronLeft />} onClick={() => stepFrame(-1)} disabled={!activeVideoUrl}>
                      -1 帧
                    </Button>
                    <Button
                      size="sm"
                      variant="soft"
                      icon={playing ? <Pause /> : <Play />}
                      onClick={togglePlay}
                      disabled={!activeVideoUrl}
                    >
                      {playing ? "暂停" : "播放"}
                    </Button>
                    <Button size="sm" iconRight={<ChevronRight />} onClick={() => stepFrame(1)} disabled={!activeVideoUrl}>
                      +1 帧
                    </Button>
                  </div>
                  <div className={s.timeReadout}>
                    {fmtMsClock(currentMs)} · F{currentFrame}
                  </div>
                  <div className="hh-row hh-gap-1">
                    <Button size="sm" icon={<Camera />} loading={capturing} onClick={() => void handleCaptureWatermarkFrame()}>
                      水印截屏 Ctrl+1
                    </Button>
                    <Button size="sm" icon={<Crosshair />} onClick={captureCurrentTime}>
                      取当前帧
                    </Button>
                  </div>
                </div>

                {/* 问题打点时间轴轨道 */}
                {durationMs > 0 && (
                  <div
                    className={s.markerTrack}
                    title="点击时间轨或标记点跳转画面"
                    onClick={(e) => {
                      const rect = e.currentTarget.getBoundingClientRect();
                      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                      seekToMs(ratio * durationMs);
                    }}
                  >
                    <div className={s.markerFill} style={{ width: `${Math.min(100, (currentMs / durationMs) * 100)}%` }} />
                    {annotations.map((a) => {
                      const leftPct = Math.max(1, Math.min(99, (a.timestampMs / durationMs) * 100));
                      return (
                        <button
                          key={a.id}
                          type="button"
                          className={s.markerDot}
                          style={{ left: `${leftPct}%`, background: markerColor(a.status) }}
                          title={`${a.timecode} [${a.statusLabel}] ${a.content}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            setSelectedAnnId(a.id);
                            seekToMs(a.timestampMs);
                          }}
                        />
                      );
                    })}
                  </div>
                )}

                {/* 新增帧批注表单 */}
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
                    className={s.annotateInput}
                    value={content}
                    onChange={(e) => setContent(e.target.value)}
                    placeholder="输入精确到毫秒/帧的修改意见…"
                    onKeyDown={(e) => e.key === "Enter" && handleAddAnnotation()}
                  />
                  <Button variant="primary" icon={<MessageSquarePlus />} loading={addingAnn} onClick={handleAddAnnotation}>
                    打点批注
                  </Button>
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

            {/* 右侧批注闭环清单 */}
            <Panel
              title="逐帧批注与返修清单"
              icon={<Clock />}
              subtitle="点击任意条目直接跳至对应帧"
              flush
            >
              {visibleAnnotations.length === 0 ? (
                <EmptyState
                  cat
                  compact
                  title={annotations.length ? "当前状态下没有批注" : "还没有打点批注"}
                  description={
                    annotations.length
                      ? "切换上方状态筛选查看其他批注"
                      : "播放视频并按 Ctrl+1 截屏或点击「取当前帧 → 打点批注」记录问题画面"
                  }
                />
              ) : (
                <div className={s.annList}>
                  {visibleAnnotations.map((a) => (
                    <div
                      key={a.id}
                      className={clsx(s.annItem, selectedAnnId === a.id && s.annActive)}
                      onClick={() => {
                        setSelectedAnnId(a.id);
                        seekToMs(a.timestampMs);
                      }}
                    >
                      <div className="hh-between hh-row hh-gap-2 hh-row-wrap">
                        <div className="hh-row hh-gap-2">
                          <span className={s.timeChip}>
                            <Play size={11} />
                            {a.timecode}
                            {a.frameNumber ? ` · F${a.frameNumber}` : ""}
                          </span>
                          <Badge tone="neutral">{a.category || "画面审片"}</Badge>
                          <Badge
                            tone={statusTone(a.status)}
                            icon={a.status === "approved" ? <CheckCircle2 size={11} /> : <Wrench size={11} />}
                          >
                            {a.statusLabel}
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
                        </div>
                      </div>

                      <div style={{ lineHeight: 1.55 }}>{a.content}</div>
                      {a.revisionNote && <div className={s.revNote}>返修说明：{a.revisionNote}</div>}

                      <div className="hh-xs hh-subtle">
                        批注人：{a.authorName}
                        {a.createdAt ? ` · ${fmtLocal(a.createdAt)}` : ""}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </Panel>
          </div>
        )}
      </div>

      {/* 新建审片单弹窗（使用全局 PathPicker 选全格式本地成片） */}
      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新建审片单"
        description="支持关联本地全格式成片（.mp4/.mkv/.mov/.avi/.flv）或沙箱样片，开启逐帧审片与批注导出"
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
            <Input value={newEp} onChange={(e) => setNewEp(e.target.value)} placeholder="如：第02集" />
          </Field>
          <Field label="本机成片路径（全格式）" className="hh-span-all" hint="可选：直接选择磁盘上的 MP4/MKV/MOV/AVI/FLV 文件">
            <PathPicker
              mode="file"
              filters={VIDEO_FILTERS}
              title="选择审片视频文件"
              value={newVideo}
              onChange={setNewVideo}
              placeholder="点击选择本机视频，或留空后在下方选用沙箱样片"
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
        description="保存后可一键直达飞书剧本文档与自查反馈表，并与审片导出报告联动"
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
