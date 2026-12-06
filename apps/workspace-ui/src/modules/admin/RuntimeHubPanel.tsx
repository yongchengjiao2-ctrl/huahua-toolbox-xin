import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  Clapperboard,
  Copy,
  Cpu,
  Download,
  ExternalLink,
  Film,
  FolderOpen,
  HardDrive,
  Link2,
  Mic,
  Music,
  RefreshCw,
  SlidersHorizontal,
  Sparkles,
  Square,
  Unlink,
  XCircle,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  isInDesktopShell,
  onDesktopMessage,
  onNativeCapabilities,
  openHuahuaFilm,
  openLxMusic,
  openLxMusicSources,
  openRealYingce,
  pickRuntimeFolder,
  postDesktopShellMessage,
  type NativeCapabilities,
  type PickRuntimeFolderResult,
  type RuntimeComponentKey,
} from "@/core/desktop";
import { copyText, fmtBytes, fmtDateTime } from "@/core/format";
import { useInterval } from "@/core/hooks";
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Panel,
  Progress,
  StatCard,
  Table,
  confirm,
  toast,
  type Column,
  type Tone,
} from "@/ui";

interface TTSPreflightItem {
  key: string;
  label: string;
  path?: string;
  ok: boolean;
  required: boolean;
  detail?: string;
}

interface TTSPreflightReport {
  component: string;
  rootDir: string;
  layout: string;
  complete: boolean;
  pythonPath?: string;
  entryScript?: string;
  modelDir?: string;
  totalSizeBytes?: number;
  totalSizeGb?: number;
  integrityVerified?: boolean;
  integrityError?: string;
  missingItems?: string[];
  items?: TTSPreflightItem[];
  summary?: string;
}

interface DetectedCandidate {
  path: string;
  source: string;
  version?: string;
  ffprobePath?: string;
  entryScript?: string;
  endpointUrl?: string;
  endpointAlive?: boolean;
  complete?: boolean;
  totalSizeGb?: number;
  missingItems?: string[];
  notes?: string;
}

interface ComponentStatus {
  component: string;
  displayName: string;
  status: "ready" | "linked_existing" | "missing_need_download" | "downloading" | "error" | string;
  source?: string;
  activePath?: string;
  managedDir?: string;
  linkedPath?: string;
  version?: string;
  ffmpegPath?: string;
  ffprobePath?: string;
  pythonPath?: string;
  entryScript?: string;
  endpointUrl?: string;
  endpointAlive?: boolean;
  modelsDir?: string;
  voicesDir?: string;
  totalSizeGb?: number;
  preflight?: TTSPreflightReport;
  message?: string;
  actionHint?: string;
  detectedCandidates?: DetectedCandidate[];
  activeTaskId?: string;
  defaultMirrorUrl?: string;
  updatedAt?: string;
}

interface TTSRuntimeInfo {
  available: boolean;
  status: string;
  unifiedRoot: string;
  modelsDir: string;
  voicesDir: string;
  tts1Path?: string;
  tts1Script?: string;
  tts1Endpoint?: string;
  tts1Alive?: boolean;
  tts1Complete?: boolean;
  tts2Path?: string;
  tts2Script?: string;
  tts2Endpoint?: string;
  tts2Alive?: boolean;
  tts2Complete?: boolean;
  preferredEngine?: string;
  preferredEndpoint?: string;
  message?: string;
}

interface DownloadTask {
  taskId: string;
  component: string;
  mirrorUrl: string;
  expectedSha256?: string;
  actualSha256?: string;
  targetDir: string;
  downloadedBytes: number;
  totalBytes: number;
  percent: number;
  speedBytesPerSec: number;
  stage: "downloading" | "verifying_sha256" | "extracting" | "ready" | "failed" | "cancelled" | string;
  errorMessage?: string;
  startedAt: string;
  updatedAt: string;
  completedAt?: string;
}

interface RuntimeStatusSnapshot {
  runtimeRoot: string;
  ffmpegManagedDir?: string;
  ttsManagedDir?: string;
  ttsModelsDir?: string;
  ttsVoicesDir?: string;
  configFile?: string;
  runtimeLinksFile?: string;
  scannedAt?: string;
  ffmpeg?: ComponentStatus;
  tts?: TTSRuntimeInfo;
  yingce?: ComponentStatus;
  lxMusic?: ComponentStatus;
  libvlc?: ComponentStatus;
  components?: Record<string, ComponentStatus>;
  activeTasks?: DownloadTask[];
}

type HubComponentKey = RuntimeComponentKey | "tts1" | "tts2";

interface ComponentMetaDef {
  key: HubComponentKey;
  title: string;
  subtitle: string;
  icon: React.ReactNode;
  pathPlaceholder: string;
  supportsEndpoint?: boolean;
  endpointPlaceholder?: string;
  supportsDirectDownload?: boolean;
  mirrorPlaceholder: string;
}

const RUNTIME_COMPONENTS: ComponentMetaDef[] = [
  {
    key: "ffmpeg",
    title: "FFmpeg 音视频处理引擎",
    subtitle: "剪映草稿合成、花花剪辑、批量排版、去字幕与 TTS 参考音 24kHz 单声道转码核心",
    icon: <Clapperboard size={16} />,
    pathPlaceholder: "例如：D:\\ffmpeg\\bin\\ffmpeg.exe 或包含 bin\\ffmpeg.exe 的目录",
    supportsDirectDownload: true,
    mirrorPlaceholder: "留空使用官方默认 FFmpeg 镜像，或粘贴自定义 ZIP 下载地址",
  },
  {
    key: "tts1",
    title: "TTS 1 · Index-TTS2 配音引擎（端口 7860）",
    subtitle: "本地零样本音色克隆与情感控制引擎（支持 tts-cache-root.txt 与非系统盘 HuahuaToolboxCache 自动探测）",
    icon: <Mic size={16} />,
    pathPlaceholder: "例如：D:\\HuahuaToolboxCache\\<用户名>\\tts（含 tts-runtime + tts-models + tts-hf-cache）",
    supportsEndpoint: true,
    endpointPlaceholder: "例如：http://127.0.0.1:7860",
    mirrorPlaceholder: "粘贴 Index-TTS2 离线整合包 ZIP 地址（支持最大 32 GiB 安全解压）",
  },
  {
    key: "tts2",
    title: "TTS 2 · VoxCPM2 情感克隆引擎（端口 8808）",
    subtitle: "本地高表现力情感合成与极致克隆引擎（支持便携包与 .venv 布局，目录绑定 distlib SHA-256 校验）",
    icon: <Sparkles size={16} />,
    pathPlaceholder: "例如：D:\\HuahuaToolboxCache\\<用户名>\\tts2-runtime 或 D:\\voxcpm",
    supportsEndpoint: true,
    endpointPlaceholder: "例如：http://127.0.0.1:8808",
    mirrorPlaceholder: "粘贴 VoxCPM2 离线整合包 ZIP 地址（支持最大 32 GiB 安全解压）",
  },
  {
    key: "yingce",
    title: "影策个人版无限画布",
    subtitle: "原版嵌入式无限画布（需包含 runtime\\node\\node.exe 及 canvas-backend.exe / web\\dist）",
    icon: <Sparkles size={16} />,
    pathPlaceholder: "例如：D:\\Apps\\yingce 目录",
    mirrorPlaceholder: "粘贴影策个人版运行包 ZIP 镜像地址",
  },
  {
    key: "lx-music",
    title: "洛雪音乐桌面端",
    subtitle: "原版 lx-music-desktop.exe 独立播放器与 10 路音源智能切换管理",
    icon: <Music size={16} />,
    pathPlaceholder: "例如：D:\\Apps\\lx-music 目录（含 lx-music-desktop.exe）",
    mirrorPlaceholder: "粘贴洛雪音乐便携版 ZIP 镜像地址",
  },
  {
    key: "libvlc",
    title: "LibVLC 播放器运行库",
    subtitle: "独立版花花影视（HuahuaFilm.exe）多格式硬解播放核心（需含 libvlc.dll）",
    icon: <Film size={16} />,
    pathPlaceholder: "例如：C:\\Program Files\\VideoLAN\\VLC 或 libvlc\\win-x64 目录",
    mirrorPlaceholder: "粘贴 LibVLC win-x64 ZIP 镜像地址",
  },
];

function pickHubRuntimeFolder(component: HubComponentKey): Promise<PickRuntimeFolderResult> {
  if (component === "tts1" || component === "tts2") {
    if (!isInDesktopShell()) {
      return Promise.resolve({
        ok: false,
        cancelled: false,
        component,
        error: "当前处于浏览器模式，无法打开系统目录弹窗；请在下方粘贴本地绝对路径后挂载。",
      });
    }
    return new Promise<PickRuntimeFolderResult>((resolve) => {
      const requestId = `pick_${component}_${Date.now()}`;
      let settled = false;
      const finish = (res: PickRuntimeFolderResult) => {
        if (settled) return;
        settled = true;
        window.clearTimeout(timer);
        unsub();
        resolve(res);
      };
      const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
        if (msg?.requestId && msg.requestId !== requestId) return;
        finish({
          ok: Boolean(msg?.ok),
          cancelled: Boolean(msg?.cancelled),
          component: String(msg?.component || component),
          path: String(msg?.path || ""),
          error: String(msg?.error || ""),
        });
      });
      const timer = window.setTimeout(
        () => finish({ ok: false, cancelled: true, component, error: "等待目录选择超时，请重试。" }),
        300_000
      );
      const sent = postDesktopShellMessage({
        type: "pick_runtime_folder",
        action: "pick_runtime_folder",
        component,
        requestId,
      });
      if (!sent) finish({ ok: false, cancelled: false, component, error: "未能与桌面壳通信。" });
    });
  }
  return pickRuntimeFolder(component);
}

const ACTIVE_STAGES = new Set(["downloading", "verifying_sha256", "extracting"]);

function statusBadgeMeta(status: string): { label: string; tone: Tone } {
  switch (status) {
    case "ready":
      return { label: "已就绪", tone: "success" };
    case "linked_existing":
      return { label: "已挂载本地目录", tone: "success" };
    case "downloading":
      return { label: "下载安装中", tone: "info" };
    case "error":
      return { label: "检测异常", tone: "danger" };
    default:
      return { label: "未安装 / 待挂载", tone: "warning" };
  }
}

function stageBadgeMeta(stage: string): { label: string; tone: Tone } {
  switch (stage) {
    case "downloading":
      return { label: "正在下载", tone: "info" };
    case "verifying_sha256":
      return { label: "SHA-256 校验中", tone: "info" };
    case "extracting":
      return { label: "安全解压中", tone: "accent" };
    case "ready":
      return { label: "安装完成", tone: "success" };
    case "cancelled":
      return { label: "已取消", tone: "neutral" };
    case "failed":
      return { label: "失败", tone: "danger" };
    default:
      return { label: stage || "处理中", tone: "neutral" };
  }
}

function sourceLabel(src?: string): string {
  switch (src) {
    case "linked":
      return "手动挂载";
    case "managed_root":
      return "统一托管目录";
    case "system_path":
      return "系统 PATH";
    case "common_dir":
      return "本机自动扫描";
    case "local_service":
      return "本机 HTTP 服务";
    default:
      return src || "自动探测";
  }
}

export function RuntimeHubPanel() {
  const inShell = isInDesktopShell();

  const [snapshot, setSnapshot] = useState<RuntimeStatusSnapshot | null>(null);
  const [tasks, setTasks] = useState<DownloadTask[]>([]);
  const [nativeCaps, setNativeCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [rescanning, setRescanning] = useState(false);

  // 各组件手动挂载/下载输入框草稿
  const [pathDrafts, setPathDrafts] = useState<Record<string, string>>({});
  const [endpointDrafts, setEndpointDrafts] = useState<Record<string, string>>({});
  const [mirrorDrafts, setMirrorDrafts] = useState<Record<string, string>>({});
  const [shaDrafts, setShaDrafts] = useState<Record<string, string>>({});
  const [expandedAdvanced, setExpandedAdvanced] = useState<Record<string, boolean>>({});

  // 操作中状态
  const [busyMap, setBusyMap] = useState<Record<string, string>>({});
  const [cancellingTaskId, setCancellingTaskId] = useState("");
  const prevActiveIdsRef = useRef<Set<string>>(new Set());

  const setCompBusy = (comp: string, action: string) => {
    setBusyMap((prev) => ({ ...prev, [comp]: action }));
  };

  const loadAll = useCallback(
    async (opts: { silent?: boolean } = {}) => {
      if (!opts.silent) setLoading(true);
      setError(null);
      try {
        const [statusRes, tasksRes, capsRes] = await Promise.all([
          api.get<{ status?: RuntimeStatusSnapshot }>("/api/v1/runtimes/status", { skipLicensePrompt: true }),
          api
            .get<{ tasks?: DownloadTask[] }>("/api/v1/runtimes/tasks", { skipLicensePrompt: true })
            .catch(() => ({ tasks: [] as DownloadTask[] })),
          inShell ? getNativeCapabilities() : Promise.resolve(null),
        ]);
        if (statusRes?.status) setSnapshot(statusRes.status);
        const list = tasksRes?.tasks || statusRes?.status?.activeTasks || [];
        setTasks(list);
        if (capsRes) setNativeCaps(capsRes);
      } catch (e) {
        if (!opts.silent) setError(e);
      } finally {
        if (!opts.silent) setLoading(false);
      }
    },
    [inShell]
  );

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (!inShell) return;
    return onNativeCapabilities((next) => setNativeCaps(next));
  }, [inShell]);

  const activeTaskList = useMemo(() => tasks.filter((t) => ACTIVE_STAGES.has(t.stage)), [tasks]);
  const hasActiveTasks = activeTaskList.length > 0;

  // 有下载任务运行中时每 1.2 秒轮询任务进度，任务结束时自动刷新状态快照
  useInterval(
    async () => {
      try {
        const res = await api.get<{ tasks?: DownloadTask[] }>("/api/v1/runtimes/tasks", {
          skipLicensePrompt: true,
          skipAuthPrompt: true,
        });
        const nextTasks = res?.tasks || [];
        setTasks(nextTasks);

        const nextActiveIds = new Set(nextTasks.filter((t) => ACTIVE_STAGES.has(t.stage)).map((t) => t.taskId));
        const finishedNow: DownloadTask[] = [];
        prevActiveIdsRef.current.forEach((id) => {
          if (!nextActiveIds.has(id)) {
            const found = nextTasks.find((t) => t.taskId === id);
            if (found) finishedNow.push(found);
          }
        });
        prevActiveIdsRef.current = nextActiveIds;

        if (finishedNow.length > 0) {
          for (const ft of finishedNow) {
            if (ft.stage === "ready") {
              toast.success(`${ft.component} 运行库已下载校验并安装就绪！`);
            } else if (ft.stage === "failed") {
              toast.error(`${ft.component} 下载安装失败：${ft.errorMessage || "请检查网络或镜像地址"}`);
            }
          }
          await loadAll({ silent: true });
        }
      } catch {
        /* 静默轮询 */
      }
    },
    hasActiveTasks ? 1200 : null
  );

  useEffect(() => {
    prevActiveIdsRef.current = new Set(activeTaskList.map((t) => t.taskId));
  }, [activeTaskList]);

  const handleRescan = async () => {
    setRescanning(true);
    try {
      const [res, caps] = await Promise.all([
        api.post<{ status?: RuntimeStatusSnapshot }>("/api/v1/runtimes/rescan", {}, { skipLicensePrompt: true }),
        inShell ? getNativeCapabilities() : Promise.resolve(null),
      ]);
      if (res?.status) setSnapshot(res.status);
      if (caps) setNativeCaps(caps);
      toast.success("已完成全盘常用路径、环境变量与桌面端运行库重新扫描");
    } catch (e) {
      toast.error(`重新扫描失败：${errMsg(e)}`);
    } finally {
      setRescanning(false);
    }
  };

  const resolveComponentStatus = useCallback(
    (key: HubComponentKey): ComponentStatus | null => {
      if (!snapshot) return null;
      const fromMap = snapshot.components?.[key];
      if (fromMap) return fromMap;
      if (key === "ffmpeg") return snapshot.ffmpeg || null;
      if (key === "yingce") return snapshot.yingce || null;
      if (key === "lx-music") return snapshot.lxMusic || null;
      if (key === "libvlc") return snapshot.libvlc || null;
      return null;
    },
    [snapshot]
  );

  const resolveNativeOverlayPath = useCallback(
    (key: HubComponentKey): { detected: boolean; path: string } => {
      if (!nativeCaps) return { detected: false, path: "" };
      switch (key) {
        case "yingce":
          return { detected: nativeCaps.yingceDetected, path: nativeCaps.yingcePath };
        case "lx-music":
          return { detected: nativeCaps.lxMusicDetected, path: nativeCaps.lxMusicPath };
        case "libvlc":
          return { detected: nativeCaps.libvlcDetected, path: nativeCaps.libvlcPath };
        default:
          return { detected: false, path: "" };
      }
    },
    [nativeCaps]
  );

  const handlePickAndLink = async (key: HubComponentKey) => {
    if (!inShell) {
      toast.info("当前处于浏览器预览模式，无法弹出系统目录选择器；请在下方输入框粘贴本机绝对路径后点击「挂载路径」。");
      setExpandedAdvanced((prev) => ({ ...prev, [key]: true }));
      return;
    }
    setCompBusy(key, "pick");
    try {
      const picked = await pickHubRuntimeFolder(key);
      if (picked.cancelled) return;
      if (!picked.ok || !picked.path) {
        toast.error(picked.error || "所选目录未通过组件完整性校验");
        return;
      }
      setPathDrafts((prev) => ({ ...prev, [key]: picked.path || "" }));
      const linkRes = await api.post<{ status?: RuntimeStatusSnapshot }>(
        "/api/v1/runtimes/link",
        { component: key, path: picked.path },
        { skipLicensePrompt: true }
      );
      if (linkRes?.status) setSnapshot(linkRes.status);
      const freshCaps = await getNativeCapabilities();
      if (freshCaps) setNativeCaps(freshCaps);
      toast.success(`已成功挂载 ${key} 目录：${picked.path}`);
    } catch (e) {
      toast.error(`同步挂载路径失败：${errMsg(e)}`);
    } finally {
      setCompBusy(key, "");
    }
  };

  const handleManualLink = async (key: HubComponentKey, explicitPath?: string) => {
    const targetPath = (explicitPath ?? pathDrafts[key] ?? "").trim();
    const targetEndpoint = (endpointDrafts[key] || "").trim();
    const isTtsKey = key === "tts1" || key === "tts2" || key === "tts";
    if (!targetPath && !targetEndpoint) {
      toast.warning("请先输入本地目录/可执行文件路径" + (isTtsKey ? "或本地 HTTP 服务端点" : ""));
      return;
    }
    setCompBusy(key, "link");
    try {
      const res = await api.post<{ status?: RuntimeStatusSnapshot }>(
        "/api/v1/runtimes/link",
        {
          component: key,
          path: targetPath || undefined,
          endpointUrl: targetEndpoint || undefined,
        },
        { skipLicensePrompt: true }
      );
      if (res?.status) setSnapshot(res.status);
      if (inShell) {
        const freshCaps = await getNativeCapabilities();
        if (freshCaps) setNativeCaps(freshCaps);
      }
      toast.success(`已验证并挂载 ${key}`);
    } catch (e) {
      toast.error(`挂载失败：${errMsg(e)}`);
    } finally {
      setCompBusy(key, "");
    }
  };

  const handleUnlink = async (key: HubComponentKey, title: string) => {
    const ok = await confirm({
      title: `解除「${title}」的本地挂载？`,
      message: "仅移除路径关联记录，不会删除您电脑上的原有文件；解除后系统将恢复自动探测。",
      confirmText: "确认解除",
    });
    if (!ok) return;
    setCompBusy(key, "unlink");
    try {
      const res = await api.post<{ status?: RuntimeStatusSnapshot }>(
        "/api/v1/runtimes/unlink",
        { component: key },
        { skipLicensePrompt: true }
      );
      if (res?.status) setSnapshot(res.status);
      if (inShell) {
        const freshCaps = await getNativeCapabilities();
        if (freshCaps) setNativeCaps(freshCaps);
      }
      toast.success(`已解除 ${title} 的手动挂载`);
    } catch (e) {
      toast.error(`解除挂载失败：${errMsg(e)}`);
    } finally {
      setCompBusy(key, "");
    }
  };

  const handleStartDownload = async (def: ComponentMetaDef, status: ComponentStatus | null) => {
    const mirrorUrl = (mirrorDrafts[def.key] || "").trim() || status?.defaultMirrorUrl || "";
    const expectedSha256 = (shaDrafts[def.key] || "").trim();
    if (!mirrorUrl) {
      setExpandedAdvanced((prev) => ({ ...prev, [def.key]: true }));
      toast.warning(`请先在下方填写「${def.title}」的 ZIP 安装包镜像地址（或点击「选择本地目录挂载」）`);
      return;
    }
    setCompBusy(def.key, "download");
    try {
      const res = await api.post<{ task?: DownloadTask }>(
        "/api/v1/runtimes/download",
        {
          component: def.key,
          mirrorUrl,
          expectedSha256: expectedSha256 || undefined,
        },
        { skipLicensePrompt: true }
      );
      if (res?.task) {
        setTasks((prev) => [res.task!, ...prev.filter((t) => t.taskId !== res.task!.taskId)]);
      }
      toast.success(`已启动 ${def.title} 后台下载与校验安装任务`);
      await loadAll({ silent: true });
    } catch (e) {
      toast.error(`启动下载失败：${errMsg(e)}`);
    } finally {
      setCompBusy(def.key, "");
    }
  };

  const handleCancelTask = async (taskId: string) => {
    setCancellingTaskId(taskId);
    try {
      await api.post("/api/v1/runtimes/tasks/cancel", { taskId }, { skipLicensePrompt: true });
      toast.info("已取消下载任务");
      await loadAll({ silent: true });
    } catch (e) {
      toast.error(`取消任务失败：${errMsg(e)}`);
    } finally {
      setCancellingTaskId("");
    }
  };

  // 统计 6 大核心组件就绪数（FFmpeg + TTS1 + TTS2 + 影策 + 洛雪 + LibVLC）
  const readyCount = useMemo(() => {
    return RUNTIME_COMPONENTS.reduce((acc, def) => {
      const st = resolveComponentStatus(def.key);
      const nat = resolveNativeOverlayPath(def.key);
      const ok =
        def.key === "tts1"
          ? Boolean(st?.preflight?.complete || st?.endpointAlive || snapshot?.tts?.tts1Complete)
          : def.key === "tts2"
          ? Boolean(st?.preflight?.complete || st?.endpointAlive || snapshot?.tts?.tts2Complete)
          : st?.status === "ready" || st?.status === "linked_existing" || nat.detected;
      return acc + (ok ? 1 : 0);
    }, 0);
  }, [resolveComponentStatus, resolveNativeOverlayPath, snapshot]);

  const taskCols: Column<DownloadTask>[] = [
    {
      key: "component",
      title: "组件",
      width: 110,
      render: (t) => <Badge tone="accent">{t.component}</Badge>,
    },
    {
      key: "stage",
      title: "阶段",
      width: 130,
      render: (t) => {
        const m = stageBadgeMeta(t.stage);
        return (
          <Badge tone={m.tone} dot>
            {m.label}
          </Badge>
        );
      },
    },
    {
      key: "progress",
      title: "进度 / 详情",
      render: (t) => (
        <div className="hh-col hh-gap-1" style={{ minWidth: 180 }}>
          <div className="hh-between hh-xs">
            <span>
              {Math.round(t.percent || 0)}% · {fmtBytes(t.downloadedBytes)}
              {t.totalBytes > 0 ? ` / ${fmtBytes(t.totalBytes)}` : ""}
            </span>
            {ACTIVE_STAGES.has(t.stage) && t.speedBytesPerSec > 0 && (
              <span className="hh-subtle">{fmtBytes(t.speedBytesPerSec)}/s</span>
            )}
          </div>
          <Progress
            value={t.percent || 0}
            tone={t.stage === "ready" ? "success" : t.stage === "failed" ? "danger" : undefined}
            indeterminate={t.stage === "verifying_sha256" || t.stage === "extracting"}
          />
          {t.errorMessage && <span className="hh-xs hh-danger">{t.errorMessage}</span>}
        </div>
      ),
    },
    {
      key: "startedAt",
      title: "开始时间",
      width: 145,
      render: (t) => <span className="hh-xs hh-muted">{fmtDateTime(t.startedAt, true)}</span>,
    },
    {
      key: "action",
      title: "操作",
      width: 96,
      render: (t) =>
        ACTIVE_STAGES.has(t.stage) ? (
          <Button
            size="sm"
            variant="danger-ghost"
            icon={<Square size={12} />}
            loading={cancellingTaskId === t.taskId}
            onClick={() => handleCancelTask(t.taskId)}
          >
            取消
          </Button>
        ) : (
          <span className="hh-xs hh-subtle">已结束</span>
        ),
    },
  ];

  if (loading && !snapshot) {
    return (
      <Panel title="运行库与外置软件管理中心" icon={<Cpu size={16} />}>
        <LoadingBlock rows={6} label="正在扫描本机 FFmpeg、TTS、影策、洛雪音乐与 LibVLC 状态…" />
      </Panel>
    );
  }

  if (error && !snapshot) {
    return <ErrorState error={error} onRetry={() => void loadAll()} />;
  }

  return (
    <div className="hh-col hh-gap-4">
      {/* 顶部概览与统一根目录 */}
      <Panel
        title="运行库与外置软件管理中心"
        subtitle="集中管理 FFmpeg、TTS 配音引擎、影策个人版、洛雪音乐与 LibVLC 播放器，支持一键选择本地目录挂载与后台校验下载"
        icon={<Cpu size={16} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone={inShell ? "success" : "info"} dot>
              {inShell ? "桌面原生宿主已连接" : "浏览器模式（支持手动路径）"}
            </Badge>
            <Button size="sm" variant="primary" icon={<RefreshCw size={14} />} loading={rescanning} onClick={handleRescan}>
              全盘重新扫描
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fit, minmax(170px, 1fr))",
              gap: "var(--sp-3)",
            }}
          >
            <StatCard
              label="核心组件就绪"
              value={readyCount}
              unit={`/ ${RUNTIME_COMPONENTS.length}`}
              icon={<CheckCircle2 />}
              hint={readyCount === RUNTIME_COMPONENTS.length ? "全部核心运行库已就绪" : "支持挂载本机目录免重复下载"}
            />
            <StatCard
              label="后台下载任务"
              value={activeTaskList.length}
              unit="进行中"
              icon={<Download />}
              hint={tasks.length ? `累计记录 ${tasks.length} 条任务` : "支持 SHA-256 校验与随时取消"}
            />
            <StatCard
              label="本地 TTS 双引擎"
              value={`${snapshot?.tts?.tts1Complete || snapshot?.tts?.tts1Alive ? "Index-TTS2" : "待装"}/${snapshot?.tts?.tts2Complete || snapshot?.tts?.tts2Alive ? "VoxCPM2" : "待装"}`}
              icon={<Mic />}
              hint={`7860 ${snapshot?.tts?.tts1Alive ? "在线" : "未启"} · 8808 ${snapshot?.tts?.tts2Alive ? "在线" : "未启"}`}
            />
          </div>

          {snapshot?.runtimeRoot && (
            <div
              className="hh-between hh-row-wrap hh-gap-2"
              style={{
                padding: "9px 12px",
                borderRadius: "var(--r-sm)",
                background: "var(--surface-2)",
                border: "1px solid var(--border)",
              }}
            >
              <div className="hh-row hh-gap-2" style={{ minWidth: 0, flex: 1 }}>
                <HardDrive size={14} style={{ color: "var(--accent-text)", flexShrink: 0 }} />
                <span className="hh-xs hh-subtle">统一托管根目录：</span>
                <code className="hh-xs hh-ellipsis" title={snapshot.runtimeRoot}>
                  {snapshot.runtimeRoot}
                </code>
              </div>
              <div className="hh-row hh-gap-2">
                {snapshot.scannedAt && (
                  <span className="hh-xs hh-subtle">最近扫描：{fmtDateTime(snapshot.scannedAt, true)}</span>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Copy size={12} />}
                  onClick={async () => {
                    await copyText(snapshot.runtimeRoot);
                    toast.success("已复制运行库根目录路径");
                  }}
                >
                  复制路径
                </Button>
              </div>
            </div>
          )}
        </div>
      </Panel>

      {/* 5 大核心组件卡片网格 */}
      <div className="hh-col hh-gap-3">
        {RUNTIME_COMPONENTS.map((def) => {
          const st = resolveComponentStatus(def.key);
          const nat = resolveNativeOverlayPath(def.key);
          const compTask = tasks.find(
            (t) =>
              t.component === def.key &&
              (ACTIVE_STAGES.has(t.stage) || t.taskId === st?.activeTaskId)
          );
          const latestTask = compTask || tasks.find((t) => t.component === def.key) || null;
          const isDownloading = Boolean(compTask && ACTIVE_STAGES.has(compTask.stage));

          const effectiveStatus = isDownloading
            ? "downloading"
            : (def.key === "tts1" || def.key === "tts2") && st?.preflight && !st.preflight.integrityVerified
            ? "error"
            : st?.status === "ready" || st?.status === "linked_existing"
            ? st.status
            : nat.detected
            ? "linked_existing"
            : st?.status || "missing_need_download";

          const badge = statusBadgeMeta(effectiveStatus);
          const activePath =
            st?.activePath ||
            st?.ffmpegPath ||
            nat.path ||
            "";
          const hasLinked = Boolean(st?.linkedPath || st?.source === "linked");
          const busyAction = busyMap[def.key] || "";
          const showAdv = Boolean(expandedAdvanced[def.key]);
          const candidates = st?.detectedCandidates || [];

          return (
            <Card key={def.key} padding="default">
              <div className="hh-col hh-gap-3">
                {/* 头部：标题、状态徽标、主操作按钮 */}
                <div className="hh-between hh-row-wrap hh-gap-3" style={{ alignItems: "flex-start" }}>
                  <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 300px" }}>
                    <div className="hh-row-wrap hh-gap-2" style={{ minWidth: 0 }}>
                      <span style={{ color: "var(--accent-text)", display: "inline-flex", flexShrink: 0 }}>{def.icon}</span>
                      <strong style={{ fontSize: "var(--fs-14)" }}>{def.title}</strong>
                      <Badge tone={badge.tone} dot>
                        {badge.label}
                      </Badge>
                      {st?.source && (effectiveStatus === "ready" || effectiveStatus === "linked_existing") && (
                        <Badge tone="neutral">{sourceLabel(st.source)}</Badge>
                      )}
                      {st?.version && (
                        <span
                          className="hh-badge hh-badge--info"
                          title={st.version}
                          style={{
                            height: "auto",
                            minHeight: 20,
                            padding: "2px 8px",
                            whiteSpace: "normal",
                            wordBreak: "break-all",
                            overflowWrap: "anywhere",
                            lineHeight: 1.35,
                            flexShrink: 1,
                            maxWidth: "100%",
                          }}
                        >
                          {st.version}
                        </span>
                      )}
                    </div>
                    <div className="hh-xs hh-muted">{def.subtitle}</div>
                  </div>

                  <div className="hh-row-wrap hh-gap-2" style={{ flexShrink: 0 }}>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<FolderOpen size={14} />}
                      loading={busyAction === "pick"}
                      disabled={isDownloading}
                      onClick={() => void handlePickAndLink(def.key)}
                    >
                      选择本地目录挂载
                    </Button>

                    {(def.supportsDirectDownload || Boolean(st?.defaultMirrorUrl) || Boolean(mirrorDrafts[def.key])) && (
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Download size={14} />}
                        loading={busyAction === "download"}
                        disabled={isDownloading}
                        onClick={() => void handleStartDownload(def, st)}
                      >
                        {def.key === "ffmpeg" ? "一键下载安装" : "从镜像下载安装"}
                      </Button>
                    )}

                    {/* 外置桌面软件快捷启动按钮 */}
                    {inShell && def.key === "yingce" && (effectiveStatus === "ready" || effectiveStatus === "linked_existing") && (
                      <Button size="sm" icon={<ExternalLink size={13} />} onClick={() => openRealYingce("window")}>
                        大窗启动
                      </Button>
                    )}
                    {inShell && def.key === "lx-music" && (
                      <>
                        <Button size="sm" icon={<ExternalLink size={13} />} onClick={() => openLxMusic()}>
                          启动洛雪
                        </Button>
                        <Button size="sm" variant="ghost" icon={<SlidersHorizontal size={13} />} onClick={() => openLxMusicSources()}>
                          10 音源
                        </Button>
                      </>
                    )}
                    {inShell && def.key === "libvlc" && (
                      <Button size="sm" icon={<ExternalLink size={13} />} onClick={() => openHuahuaFilm()}>
                        启动花花影视
                      </Button>
                    )}

                    {hasLinked && (
                      <Button
                        size="sm"
                        variant="danger-ghost"
                        icon={<Unlink size={13} />}
                        loading={busyAction === "unlink"}
                        onClick={() => void handleUnlink(def.key, def.title)}
                      >
                        解除挂载
                      </Button>
                    )}

                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setExpandedAdvanced((prev) => ({ ...prev, [def.key]: !prev[def.key] }))}
                    >
                      {showAdv ? "收起手动配置" : "手动路径 / 镜像"}
                    </Button>
                  </div>
                </div>

                {/* 当前路径与检测详情 */}
                <div
                  className="hh-col hh-gap-1"
                  style={{
                    padding: "9px 12px",
                    borderRadius: "var(--r-sm)",
                    background: "var(--surface-2)",
                    border: "1px solid var(--border)",
                  }}
                >
                  <div className="hh-between hh-row-wrap hh-gap-2">
                    <span className="hh-xs hh-subtle" style={{ minWidth: 0, flex: "1 1 260px", wordBreak: "break-all", overflowWrap: "anywhere" }}>
                      当前生效路径：
                      <code className="hh-xs" style={{ marginLeft: 4, color: activePath ? "var(--text)" : "var(--text-3)", wordBreak: "break-all", overflowWrap: "anywhere" }}>
                        {activePath || "尚未检测到或未挂载"}
                      </code>
                    </span>
                    {activePath && (
                      <div style={{ flexShrink: 0 }}>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Copy size={12} />}
                          onClick={async () => {
                            await copyText(activePath);
                            toast.success("已复制路径");
                          }}
                        >
                          复制
                        </Button>
                      </div>
                    )}
                  </div>

                  {def.key === "ffmpeg" && st?.ffprobePath && (
                    <div className="hh-xs hh-subtle" style={{ wordBreak: "break-all", overflowWrap: "anywhere" }}>
                      FFprobe 路径：<code style={{ wordBreak: "break-all", overflowWrap: "anywhere" }}>{st.ffprobePath}</code>
                    </div>
                  )}

                  {(def.key === "tts1" || def.key === "tts2") && (
                    <div className="hh-col hh-gap-1" style={{ marginTop: 4 }}>
                      <div className="hh-row-wrap hh-gap-2">
                        <Badge tone={st?.endpointAlive ? "success" : "neutral"} dot>
                          {def.key === "tts1" ? "端口 7860" : "端口 8808"} {st?.endpointAlive ? "服务运行中" : "当前未启动"}
                        </Badge>
                        {st?.preflight && (
                          <Badge tone={st.preflight.complete ? "success" : "warning"}>
                            {st.preflight.complete
                              ? `文件级体检通过${st.preflight.totalSizeGb ? ` · ${st.preflight.totalSizeGb.toFixed(2)} GB` : ""}`
                              : `缺少 ${st.preflight.missingItems?.length || 0} 项核心文件`}
                          </Badge>
                        )}
                        {def.key === "tts2" && st?.preflight && (
                          <Badge tone={st.preflight.integrityVerified ? "success" : "danger"}>
                            {st.preflight.integrityVerified ? "distlib SHA-256 校验通过" : "distlib 安全校验失败"}
                          </Badge>
                        )}
                        {st?.endpointUrl && (
                          <span className="hh-xs hh-subtle">
                            WebUI：<code>{st.endpointUrl}</code>
                          </span>
                        )}
                      </div>
                      {st?.preflight && !st.preflight.complete && st.preflight.missingItems && st.preflight.missingItems.length > 0 && (
                        <div className="hh-xs hh-danger">
                          缺失明细：{st.preflight.missingItems.slice(0, 5).join("、")}
                          {st.preflight.missingItems.length > 5 ? ` 等共 ${st.preflight.missingItems.length} 项` : ""}
                        </div>
                      )}
                      {st?.preflight?.integrityError && (
                        <div className="hh-xs hh-danger">安全提示：{st.preflight.integrityError}</div>
                      )}
                    </div>
                  )}

                  {(st?.message || st?.actionHint) && (
                    <div className="hh-xs hh-muted">
                      {st.message}
                      {st.actionHint ? ` · ${st.actionHint}` : ""}
                    </div>
                  )}
                </div>

                {/* 实时下载进度条区域 */}
                {compTask && (
                  <div
                    className="hh-col hh-gap-2"
                    style={{
                      padding: "10px 12px",
                      borderRadius: "var(--r-sm)",
                      background: "var(--info-soft)",
                      border: "1px solid color-mix(in srgb, var(--info) 32%, transparent)",
                    }}
                  >
                    <div className="hh-between hh-row-wrap hh-gap-2">
                      <div className="hh-row-wrap hh-gap-2">
                        <Badge tone={stageBadgeMeta(compTask.stage).tone} dot>
                          {stageBadgeMeta(compTask.stage).label}
                        </Badge>
                        <span className="hh-xs hh-strong">
                          {Math.round(compTask.percent || 0)}%（{fmtBytes(compTask.downloadedBytes)}
                          {compTask.totalBytes > 0 ? ` / ${fmtBytes(compTask.totalBytes)}` : ""}）
                        </span>
                        {compTask.speedBytesPerSec > 0 && (
                          <span className="hh-xs hh-subtle">{fmtBytes(compTask.speedBytesPerSec)}/s</span>
                        )}
                      </div>
                      <Button
                        size="sm"
                        variant="danger"
                        icon={<Square size={12} />}
                        loading={cancellingTaskId === compTask.taskId}
                        onClick={() => void handleCancelTask(compTask.taskId)}
                      >
                        取消下载
                      </Button>
                    </div>
                    <Progress
                      value={compTask.percent || 0}
                      indeterminate={compTask.stage === "verifying_sha256" || compTask.stage === "extracting"}
                    />
                  </div>
                )}

                {!compTask && latestTask && latestTask.stage === "failed" && (
                  <Alert tone="danger" icon={<XCircle size={15} />} title="最近一次下载安装失败">
                    {latestTask.errorMessage || "下载或校验未通过，请重试或改为挂载本地目录。"}
                  </Alert>
                )}

                {/* 自动发现的候选路径（点击一键挂载） */}
                {candidates.length > 0 && (
                  <div className="hh-row-wrap hh-gap-2">
                    <span className="hh-xs hh-subtle">已扫描到本机候选项：</span>
                    {candidates.slice(0, 4).map((cand, idx) => (
                      <Button
                        key={`${cand.path}_${idx}`}
                        size="sm"
                        variant="ghost"
                        icon={<Link2 size={12} />}
                        onClick={() => void handleManualLink(def.key, cand.path)}
                        title={cand.path}
                      >
                        挂载 {sourceLabel(cand.source)}（{cand.path.length > 32 ? `…${cand.path.slice(-28)}` : cand.path}）
                      </Button>
                    ))}
                  </div>
                )}

                {/* 展开区：手动输入路径 / 端点 / 镜像下载地址 */}
                {showAdv && (
                  <div
                    className="hh-col hh-gap-3"
                    style={{
                      paddingTop: "var(--sp-3)",
                      borderTop: "1px dashed var(--border)",
                    }}
                  >
                    <div
                      style={{
                        display: "grid",
                        gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))",
                        gap: "var(--sp-3)",
                      }}
                    >
                      <Field label="手动挂载本地目录 / 可执行文件路径">
                        <div className="hh-row hh-gap-2">
                          <Input
                            mono
                            className="hh-grow"
                            value={pathDrafts[def.key] ?? st?.linkedPath ?? ""}
                            onChange={(e) => setPathDrafts((prev) => ({ ...prev, [def.key]: e.target.value }))}
                            placeholder={def.pathPlaceholder}
                          />
                          <Button
                            size="sm"
                            variant="primary"
                            icon={<Link2 size={13} />}
                            loading={busyAction === "link"}
                            onClick={() => void handleManualLink(def.key)}
                          >
                            挂载路径
                          </Button>
                        </div>
                      </Field>

                      {def.supportsEndpoint && (
                        <Field label="本地 TTS HTTP 服务端点（选填）" hint="如已独立启动本地 TTS WebAPI，填写地址即可免目录直接联动">
                          <div className="hh-row hh-gap-2">
                            <Input
                              mono
                              className="hh-grow"
                              value={endpointDrafts[def.key] ?? st?.endpointUrl ?? ""}
                              onChange={(e) => setEndpointDrafts((prev) => ({ ...prev, [def.key]: e.target.value }))}
                              placeholder={def.endpointPlaceholder || "例如：http://127.0.0.1:7860"}
                            />
                            <Button
                              size="sm"
                              icon={<Link2 size={13} />}
                              loading={busyAction === "link"}
                              onClick={() => void handleManualLink(def.key)}
                            >
                              保存端点
                            </Button>
                          </div>
                        </Field>
                      )}
                    </div>

                    <div
                      style={{
                        display: "grid",
                        gridTemplateColumns: "minmax(0, 1.5fr) minmax(0, 1fr) auto",
                        gap: "var(--sp-2)",
                        alignItems: "end",
                      }}
                    >
                      <Field label="自定义 ZIP 下载镜像 URL" hint={st?.defaultMirrorUrl ? `默认镜像：${st.defaultMirrorUrl}` : "支持 HTTPS/HTTP 直链压缩包（内置 ZipSlip 防护）"}>
                        <Input
                          mono
                          value={mirrorDrafts[def.key] ?? ""}
                          onChange={(e) => setMirrorDrafts((prev) => ({ ...prev, [def.key]: e.target.value }))}
                          placeholder={def.mirrorPlaceholder}
                        />
                      </Field>
                      <Field label="期望 SHA-256 校验值（选填）" hint="64 位十六进制哈希，不匹配自动拦截">
                        <Input
                          mono
                          value={shaDrafts[def.key] ?? ""}
                          onChange={(e) => setShaDrafts((prev) => ({ ...prev, [def.key]: e.target.value }))}
                          placeholder="可选 64 位 SHA-256"
                        />
                      </Field>
                      <Button
                        variant="soft"
                        icon={<Download size={14} />}
                        loading={busyAction === "download"}
                        disabled={isDownloading}
                        onClick={() => void handleStartDownload(def, st)}
                      >
                        开始下载安装
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            </Card>
          );
        })}
      </div>

      {/* 后台下载与安装任务表 */}
      <Panel
        title={`下载与安装任务记录 (${tasks.length})`}
        subtitle={hasActiveTasks ? "检测到进行中任务，每 1.2 秒自动同步下载进度" : "所有通过本中心发起的下载校验任务都会记录在此"}
        icon={<Download size={15} />}
        actions={
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => void loadAll({ silent: true })}>
            刷新任务
          </Button>
        }
        flush
      >
        {tasks.length === 0 ? (
          <div style={{ padding: 18 }}>
            <EmptyState
              compact
              title="暂无下载安装任务"
              description="当需要下载 FFmpeg 或其他组件运行包时，实时进度条与取消操作会展示在此处"
            />
          </div>
        ) : (
          <Table<DownloadTask>
            flush
            compact
            data={tasks}
            rowKey={(t) => t.taskId}
            columns={taskCols}
            maxHeight={260}
          />
        )}
      </Panel>
    </div>
  );
}

export default RuntimeHubPanel;
