import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Activity,
  BookOpenText,
  ChartPie,
  Check,
  CheckCircle2,
  Clock,
  Download,
  ExternalLink,
  FileDown,
  FilePlus2,
  Film,
  FolderDown,
  FolderOpen,
  Globe,
  ImageUp,
  KeyRound,
  Layers,
  LogOut,
  PanelRightClose,
  Play,
  RefreshCw,
  RotateCw,
  Scissors,
  Sparkles,
  Square,
  Wifi,
  Wrench,
  X,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import {
  isInDesktopShell,
  onDesktopMessage,
  open831Browser,
  openInExplorer,
  postDesktopShellMessage,
} from "@/core/desktop";
import { fmtDateTime } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { navigate, useRoute } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Card,
  Checkbox,
  Dialog,
  EmptyState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PathPicker,
  Progress,
  Select,
  Textarea,
  confirm,
  toast,
} from "@/ui";
import {
  Browser831NativePanel,
  DEFAULT_831_HOME_URL,
  FALLBACK_831_HOME_URL,
} from "./Browser831NativePanel";
import {
  DEFAULT_831_BASE_URL,
  FALLBACK_831_BASE_URL,
  batchStateBadge,
  shotStatusBadge,
  useScriptStore,
  type ConnectivityReport,
  type RemoteEpisodeChapterSummary,
  type RemoteEpisodeDownloadJob,
  type RemoteGenerationJob,
  type RemoteGenerationOptions,
} from "./scriptStore";
import s from "./script.module.css";

const BatchAnalysisTool = lazy(() => import("./BatchAnalysis"));
const AddScriptTool = lazy(() => import("./AddScript"));
const AssetUploadTool = lazy(() => import("./AssetUpload"));
const ScriptDownloadTool = lazy(() => import("./ScriptDownload"));
const ScriptViewerTool = lazy(() => import("./ScriptViewer"));

type DrawerToolId =
  | "download-gen"
  | "analysis"
  | "add-script"
  | "asset-upload"
  | "script-download"
  | "script-viewer";

type DownloadGenSub = "download" | "generation";

const ACTIVE_GEN_STATES = new Set(["scheduled", "running", "checking"]);
const RATIOS = ["9:16", "16:9", "1:1", "3:4", "4:3", "21:9"];

const DRAWER_TOOLS: Array<{ id: DrawerToolId; label: string; shortLabel: string; icon: ReactNode }> = [
  { id: "download-gen", label: "选集下载与定时生视频", shortLabel: "选集与生视频", icon: <FolderDown size={13} /> },
  { id: "analysis", label: "批量分析", shortLabel: "批量分析", icon: <ChartPie size={13} /> },
  { id: "add-script", label: "添加剧本", shortLabel: "添加剧本", icon: <FilePlus2 size={13} /> },
  { id: "asset-upload", label: "资产上传", shortLabel: "资产上传", icon: <ImageUp size={13} /> },
  { id: "script-download", label: "剧本下载", shortLabel: "剧本下载", icon: <FileDown size={13} /> },
  { id: "script-viewer", label: "剧本查看", shortLabel: "剧本查看", icon: <BookOpenText size={13} /> },
];

function formatEpisodeLabel(rawName: string, fallbackIndex: number): string {
  const clean = String(rawName || "").trim();
  if (!clean) return `第 ${fallbackIndex} 集`;
  if (/^第.+[集章回场幕]/.test(clean)) return clean;
  if (/^\d+$/.test(clean)) return `第 ${clean} 集`;
  if (/^\d+-\d+$/.test(clean)) return `第 ${clean} 场`;
  return clean;
}

function formatSizeEstimate(bytes: number): string {
  if (!bytes || bytes <= 0) return "";
  const mb = bytes / 1024 / 1024;
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  return `${Math.max(1, Math.round(mb))} MB`;
}

export default function EpisodeDownload({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const routeSubTab = useRoute((st) => st.sub.tab);

  // 831 全屏主视口状态：默认立即展示全尺寸 w2.831xz.com，右侧工具箱默认收起
  const [targetUrl, setTargetUrl] = useState<string>(DEFAULT_831_HOME_URL);
  const [refreshSeq, setRefreshSeq] = useState<number>(0);
  const [poppedOut, setPoppedOut] = useState<boolean>(false);
  const [toolboxOpen, setToolboxOpen] = useState<boolean>(false);
  const [drawerTool, setDrawerTool] = useState<DrawerToolId>("download-gen");
  const [dlGenSub, setDlGenSub] = useState<DownloadGenSub>("download");

  // 仅当路由显式带有抽屉子页签参数时自动展开对应工具，平时默认全屏 831（工具箱关闭）
  useEffect(() => {
    if (!routeSubTab || routeSubTab === "browser") return;
    if (routeSubTab === "download") {
      setDrawerTool("download-gen");
      setDlGenSub("download");
      setToolboxOpen(true);
    } else if (routeSubTab === "generation" || routeSubTab === "batch") {
      setDrawerTool("download-gen");
      setDlGenSub("generation");
      setToolboxOpen(true);
    } else if (
      routeSubTab === "analysis" ||
      routeSubTab === "add-script" ||
      routeSubTab === "asset-upload" ||
      routeSubTab === "script-download" ||
      routeSubTab === "script-viewer"
    ) {
      setDrawerTool(routeSubTab);
      setToolboxOpen(true);
    }
  }, [routeSubTab]);

  // 监听桌面壳可能的工具箱切换同步消息
  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("831_toggle_toolbox", (msg) => {
      if (typeof msg?.open === "boolean") {
        setToolboxOpen(msg.open);
      }
    });
  }, [inShell]);

  const handleToggleToolbox = useCallback(() => {
    setToolboxOpen((prev) => {
      const next = !prev;
      if (inShell) {
        postDesktopShellMessage({
          type: "831_toggle_toolbox",
          action: "831_toggle_toolbox",
          open: next,
        });
      }
      return next;
    });
  }, [inShell]);

  const handleCloseToolbox = useCallback(() => {
    setToolboxOpen(false);
    if (inShell) {
      postDesktopShellMessage({
        type: "831_toggle_toolbox",
        action: "831_toggle_toolbox",
        open: false,
      });
    }
  }, [inShell]);

  const handleSwitchLine = useCallback((url: string, label: string) => {
    setTargetUrl(url);
    toast.success(`已切换至 ${label}`);
  }, []);

  const handleRefreshViewport = useCallback(() => {
    setRefreshSeq((n) => n + 1);
  }, []);

  const handlePopoutOrRedock = useCallback(() => {
    if (!inShell) {
      window.open(targetUrl || DEFAULT_831_HOME_URL, "_blank", "noopener,noreferrer");
      toast.info("已在新标签页打开 831 官网");
      return;
    }
    if (poppedOut) {
      setPoppedOut(false);
      setRefreshSeq((n) => n + 1);
    } else {
      setPoppedOut(true);
      open831Browser("window", targetUrl);
    }
  }, [inShell, poppedOut, targetUrl]);

  // --- 831 远端会话与作品 ---
  const session = useScriptStore((st) => st.remoteSession);
  const works = useScriptStore((st) => st.remoteWorks);
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const remoteLoading = useScriptStore((st) => st.remoteLoading);
  const loadRemoteSession = useScriptStore((st) => st.loadRemoteSession);
  const syncRemoteSession = useScriptStore((st) => st.syncRemoteSession);
  const clearRemoteSession = useScriptStore((st) => st.clearRemoteSession);
  const setSelectedCreationId = useScriptStore((st) => st.setSelectedCreationId);

  const activeWork = useMemo(() => works.find((w) => w.id === creationId) || null, [works, creationId]);
  const isLoggedIn = Boolean(session?.verified || (session?.connected && works.length > 0));

  // --- 手动粘贴 Token 弹窗 ---
  const [tokenOpen, setTokenOpen] = useState(false);
  const [manualBaseUrl, setManualBaseUrl] = useState(DEFAULT_831_BASE_URL);
  const [manualToken, setManualToken] = useState("");
  const [manualCookie, setManualCookie] = useState("");
  const [savingToken, setSavingToken] = useState(false);

  // --- 选集下载状态 ---
  const scanSeqRef = useRef(0);
  const [chapterSummaries, setChapterSummaries] = useState<RemoteEpisodeChapterSummary[]>([]);
  const [scanningChapters, setScanningChapters] = useState(false);
  const [scanError, setScanError] = useState("");
  const [selectedChapterIds, setSelectedChapterIds] = useState<string[]>([]);
  const [rangeFrom, setRangeFrom] = useState("1");
  const [rangeTo, setRangeTo] = useState("10");
  const [dlDestDir, setDlDestDir] = useState("");
  const [dlConc, setDlConc] = useState("3");
  const [dlJobs, setDlJobs] = useState<RemoteEpisodeDownloadJob[]>([]);
  const [activeDlJobId, setActiveDlJobId] = useState("");
  const [startingDl, setStartingDl] = useState(false);

  // --- 定时生视频状态 ---
  const [genOptions, setGenOptions] = useState<RemoteGenerationOptions | null>(null);
  const [loadingOpts, setLoadingOpts] = useState(false);
  const [templateId, setTemplateId] = useState("831-general-7.2");
  const [modelId, setModelId] = useState("");
  const [supplierId, setSupplierId] = useState("");
  const [resolution, setResolution] = useState("");
  const [ratio, setRatio] = useState("9:16");
  const [genStartChap, setGenStartChap] = useState("");
  const [genEndChap, setGenEndChap] = useState("");
  const [genConc, setGenConc] = useState("4");
  const [scheduledAt, setScheduledAt] = useState("");
  const [continuousRetry, setContinuousRetry] = useState(true);
  const [startingGen, setStartingGen] = useState(false);
  const [genJobs, setGenJobs] = useState<RemoteGenerationJob[]>([]);
  const [activeGenJobId, setActiveGenJobId] = useState("");
  const [controllingGen, setControllingGen] = useState("");

  // --- 网络诊断弹窗 ---
  const [probeOpen, setProbeOpen] = useState(false);
  const [probeGateway, setProbeGateway] = useState(DEFAULT_831_BASE_URL);
  const [probeCookie, setProbeCookie] = useState("");
  const [probing, setProbing] = useState(false);
  const [probeReport, setProbeReport] = useState<ConnectivityReport | null>(null);

  // 初始加载会话 + 监听桌面端 831 登录态同步
  useEffect(() => {
    void loadRemoteSession();
  }, [loadRemoteSession]);

  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("831_session_synced", () => {
      void loadRemoteSession({ verify: true });
    });
  }, [inShell, loadRemoteSession]);

  const loadDownloadJobs = useCallback(async () => {
    try {
      const res = await api.get<{ jobs: RemoteEpisodeDownloadJob[] }>("/api/v1/831/remote/episodes/download/status", {
        skipAuthPrompt: true,
      });
      const list = res.jobs || [];
      setDlJobs(list);
      setActiveDlJobId((prev) => (prev && list.some((j) => j.id === prev) ? prev : list[0]?.id || ""));
    } catch {
      /* ignore */
    }
  }, []);

  const loadGenJobs = useCallback(async () => {
    try {
      const res = await api.get<{ jobs: RemoteGenerationJob[] }>("/api/v1/831/remote/generation/jobs", {
        skipAuthPrompt: true,
      });
      const list = res.jobs || [];
      setGenJobs(list);
      setActiveGenJobId((prev) => (prev && list.some((j) => j.id === prev) ? prev : list[0]?.id || ""));
    } catch {
      /* ignore */
    }
  }, []);

  const scanChaptersForWork = useCallback(async (cid: string, silent = true) => {
    if (!cid) {
      setChapterSummaries([]);
      setSelectedChapterIds([]);
      setScanError("");
      return;
    }
    const seq = ++scanSeqRef.current;
    setScanningChapters(true);
    setScanError("");
    try {
      const res = await api.post<{
        chapters: RemoteEpisodeChapterSummary[];
        totalReadyCount?: number;
      }>("/api/v1/831/remote/episodes/chapters", { creationId: cid });
      if (seq !== scanSeqRef.current) return;
      const list = res.chapters || [];
      setChapterSummaries(list);
      const readyIds = list.filter((c) => c.readyCount > 0).map((c) => c.chapterId || c.id);
      setSelectedChapterIds(readyIds);
      if (list.length > 0) {
        setRangeFrom("1");
        setRangeTo(String(Math.min(10, list.length)));
      }
      if (!silent) {
        const totalVids = list.reduce((acc, c) => acc + c.readyCount, 0);
        toast.success(`扫描完成：共 ${readyIds.length} 集可下载（${totalVids} 段视频）`);
      }
    } catch (e) {
      if (seq !== scanSeqRef.current) return;
      const msg = errMsg(e);
      setScanError(msg);
      setChapterSummaries([]);
      setSelectedChapterIds([]);
      if (!silent) toast.error(msg);
    } finally {
      if (seq === scanSeqRef.current) setScanningChapters(false);
    }
  }, []);

  const loadGenOptions = useCallback(async (cid: string) => {
    if (!cid) {
      setGenOptions(null);
      return;
    }
    setLoadingOpts(true);
    try {
      const res = await api.get<{ options: RemoteGenerationOptions }>(
        `/api/v1/831/remote/generation/options${qs({ creationId: cid })}`
      );
      const opts = res.options || null;
      setGenOptions(opts);
      if (opts) {
        if (opts.chapters.length > 0) {
          setGenStartChap(opts.chapters[0].name);
          setGenEndChap(opts.chapters[opts.chapters.length - 1].name);
        }
        const defModel =
          opts.videoModels.find((m) => m.prices.some((p) => p.defaultFlag)) || opts.videoModels[0] || null;
        if (defModel) {
          setModelId(defModel.id);
          const defSup = defModel.prices.find((p) => p.defaultFlag) || defModel.prices[0] || null;
          setSupplierId(defSup?.supplierId || "");
          setResolution(defSup?.resolutions?.[0] || "720p");
        }
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoadingOpts(false);
    }
  }, []);

  // 打开抽屉并位于「选集下载与定时生视频」时拉取最新任务与章节
  useEffect(() => {
    if (!toolboxOpen || drawerTool !== "download-gen") return;
    if (!isLoggedIn) {
      void loadRemoteSession();
    }
    if (dlGenSub === "download") {
      void loadDownloadJobs();
      if (creationId && isLoggedIn) void scanChaptersForWork(creationId, true);
    } else {
      void loadGenJobs();
      if (creationId && isLoggedIn) void loadGenOptions(creationId);
    }
  }, [
    toolboxOpen,
    drawerTool,
    dlGenSub,
    creationId,
    isLoggedIn,
    loadRemoteSession,
    loadDownloadJobs,
    scanChaptersForWork,
    loadGenJobs,
    loadGenOptions,
  ]);

  const activeDlJob = useMemo(
    () => dlJobs.find((j) => j.id === activeDlJobId) || dlJobs[0] || null,
    [dlJobs, activeDlJobId]
  );
  const activeGenJob = useMemo(
    () => genJobs.find((j) => j.id === activeGenJobId) || genJobs[0] || null,
    [genJobs, activeGenJobId]
  );
  const hasRunningTask = Boolean(
    activeDlJob?.state === "running" || (activeGenJob && ACTIVE_GEN_STATES.has(activeGenJob.state))
  );

  useInterval(
    () => {
      void loadDownloadJobs();
    },
    activeDlJob?.state === "running" ? 1800 : null
  );

  useInterval(
    () => {
      void loadGenJobs();
    },
    activeGenJob && ACTIVE_GEN_STATES.has(activeGenJob.state) ? 2600 : null
  );

  const selectedModel = useMemo(
    () => genOptions?.videoModels.find((m) => m.id === modelId) || null,
    [genOptions, modelId]
  );
  const selectedSupplier = useMemo(
    () => selectedModel?.prices.find((p) => p.supplierId === supplierId) || null,
    [selectedModel, supplierId]
  );

  const handleModelSelect = (nextModelId: string) => {
    setModelId(nextModelId);
    const m = genOptions?.videoModels.find((x) => x.id === nextModelId) || null;
    const sup = m?.prices.find((p) => p.defaultFlag) || m?.prices[0] || null;
    setSupplierId(sup?.supplierId || "");
    setResolution(sup?.resolutions?.[0] || "720p");
  };

  const handleSupplierSelect = (nextSupId: string) => {
    setSupplierId(nextSupId);
    const sup = selectedModel?.prices.find((p) => p.supplierId === nextSupId) || null;
    setResolution(sup?.resolutions?.[0] || "720p");
  };

  const selectedIdSet = useMemo(() => new Set(selectedChapterIds), [selectedChapterIds]);
  const selectableChapters = useMemo(
    () => chapterSummaries.filter((c) => c.readyCount > 0),
    [chapterSummaries]
  );
  const selectedSummary = useMemo(() => {
    let epCount = 0;
    let videoCount = 0;
    let bytesEst = 0;
    const names: string[] = [];
    const ids: string[] = [];
    for (const ch of chapterSummaries) {
      const cid = ch.chapterId || ch.id;
      if (ch.readyCount > 0 && selectedIdSet.has(cid)) {
        epCount += 1;
        videoCount += ch.readyCount;
        bytesEst += ch.totalSizeEstimate || 0;
        names.push(ch.name);
        ids.push(cid);
      }
    }
    return { epCount, videoCount, bytesEst, names, ids };
  }, [chapterSummaries, selectedIdSet]);

  const toggleChapter = (cid: string) => {
    setSelectedChapterIds((prev) => (prev.includes(cid) ? prev.filter((x) => x !== cid) : [...prev, cid]));
  };

  const handleSelectRange = () => {
    const a = Number.parseInt(rangeFrom.trim(), 10);
    const b = Number.parseInt(rangeTo.trim(), 10);
    if (!Number.isFinite(a) || !Number.isFinite(b) || a <= 0 || b <= 0) {
      toast.warning("请输入正确的起止集数，如 1 到 10");
      return;
    }
    const lo = Math.min(a, b);
    const hi = Math.max(a, b);
    const matchedIds: string[] = [];
    chapterSummaries.forEach((ch, idx) => {
      if (ch.readyCount <= 0) return;
      const num = ch.episodeNumber && ch.episodeNumber > 0 ? ch.episodeNumber : idx + 1;
      if (num >= lo && num <= hi) matchedIds.push(ch.chapterId || ch.id);
    });
    if (matchedIds.length === 0) {
      toast.info(`第 ${lo} 到 ${hi} 集里暂无已生成视频`);
      return;
    }
    setSelectedChapterIds(matchedIds);
    toast.success(`已勾选第 ${lo}–${hi} 集（${matchedIds.length} 集）`);
  };

  const handleManualSync = async () => {
    if (!manualToken.trim() && !manualCookie.trim()) {
      toast.warning("请至少粘贴 831 的登录 Token 或 Cookie");
      return;
    }
    setSavingToken(true);
    try {
      const sess = await syncRemoteSession({
        baseUrl: manualBaseUrl.trim() || DEFAULT_831_BASE_URL,
        token: manualToken.trim(),
        cookie: manualCookie.trim(),
      });
      if (sess.verified) {
        toast.success(`831 账号已连通：${sess.accountName || sess.accountId || "登录成功"}`);
        setTokenOpen(false);
        setManualToken("");
        setManualCookie("");
      } else {
        toast.warning(sess.lastError || "凭据已保存，但核验未通过，请确认 Token 未过期");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingToken(false);
    }
  };

  const handleStartDownload = async () => {
    if (!creationId) {
      toast.warning("请先选择短剧作品");
      return;
    }
    if (selectedSummary.ids.length === 0 || selectedSummary.videoCount === 0) {
      toast.warning("请先勾选至少 1 个有成片的集数");
      return;
    }
    setStartingDl(true);
    try {
      const res = await api.post<{ job: RemoteEpisodeDownloadJob }>("/api/v1/831/remote/episodes/download", {
        creationId,
        workTitle: activeWork?.name || "",
        chapterIds: selectedSummary.ids,
        selectedChapters: selectedSummary.names,
        destDir: dlDestDir.trim(),
        concurrency: Math.max(1, Math.min(6, Number(dlConc || 3))),
      });
      setActiveDlJobId(res.job.id);
      toast.success(`已开始下载 ${selectedSummary.epCount} 集（共 ${res.job.totalCount} 段视频）`);
      await loadDownloadJobs();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setStartingDl(false);
    }
  };

  const handleCancelDownload = async (jobId: string) => {
    try {
      await api.post("/api/v1/831/remote/episodes/download/cancel", { jobId });
      toast.info("已停止下载，已保存文件均保留");
      await loadDownloadJobs();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleOpenSavedFolder = async (folderPath: string) => {
    const clean = String(folderPath || "").trim();
    if (!clean) return;
    if (!inShell) {
      toast.info(`视频保存在：${clean}`);
      return;
    }
    const res = await openInExplorer(clean, false);
    if (!res.ok && res.error) toast.warning(res.error);
  };

  const handleStartGeneration = async () => {
    if (!creationId) {
      toast.warning("请先登录 831 并选择短剧作品");
      return;
    }
    if (!modelId || !supplierId || !resolution) {
      toast.warning("请先等待或刷新读取 831 视频模型与清晰度");
      return;
    }
    setStartingGen(true);
    try {
      const res = await api.post<{ job: RemoteGenerationJob }>("/api/v1/831/remote/generation/start", {
        creationId,
        workTitle: activeWork?.name || "",
        templateId,
        modelId,
        supplierId,
        resolution,
        ratio,
        startChapter: genStartChap.trim(),
        endChapter: genEndChap.trim(),
        concurrency: Math.max(1, Math.min(16, Number(genConc || 4))),
        scheduledAt: scheduledAt.trim() ? new Date(scheduledAt).toISOString() : "",
        continuousRetry,
      });
      setActiveGenJobId(res.job.id);
      toast.success(res.job.state === "scheduled" ? "定时生视频已设好" : "已开始批量提交生视频任务");
      await loadGenJobs();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setStartingGen(false);
    }
  };

  const handleControlGen = async (jobId: string, action: "stop" | "resume" | "retry_failed") => {
    if (action === "stop") {
      const ok = await confirm({
        title: "停止提交后续镜头？",
        message: "已提交到 831 的镜头会继续生成，停止仅暂停未提交的后续镜头。",
        confirmText: "确认停止",
        danger: true,
      });
      if (!ok) return;
    }
    setControllingGen(action);
    try {
      await api.post("/api/v1/831/remote/generation/control", { jobId, action });
      toast.success(action === "stop" ? "已停止后续提交" : "已继续执行任务");
      await loadGenJobs();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setControllingGen("");
    }
  };

  const handleExportGenReport = async (jobId: string) => {
    try {
      await downloadFile(`/api/v1/831/remote/generation/report.html${qs({ jobId })}`, `831_generation_${jobId}.html`);
      toast.success("已导出生成核验单");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleProbe = async () => {
    setProbing(true);
    try {
      const res = await api.post<{ report: ConnectivityReport }>("/api/v1/831/probe", {
        gatewayUrl: probeGateway.trim() || DEFAULT_831_BASE_URL,
        sessionCookie: probeCookie.trim(),
      });
      setProbeReport(res.report || null);
      if (res.report?.networkReachable) toast.success("831 官网连接正常");
      else toast.warning(res.report?.message || "连接存在异常，请查看排查建议");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbing(false);
    }
  };

  const isW2Active = !targetUrl.toLowerCase().includes("www.831xz.com");
  const dlFinishedCount = activeDlJob
    ? activeDlJob.doneCount + activeDlJob.skippedDupCount + activeDlJob.failedCount
    : 0;

  return (
    <Page width="flush" className={s.cq}>
      <div className={s.workspace831Root}>
        {/* 唯一极简 38px 顶栏：左侧 [主站 w2] [备用 www] [刷新] [独立窗口]，右侧 [831 工具箱] */}
        <header className={s.slimTopBar831}>
          <div className={s.slimTopLeft831}>
            <button
              type="button"
              className={`${s.slimBtn831} ${isW2Active ? s.slimBtn831Active : ""}`}
              onClick={() => handleSwitchLine(DEFAULT_831_HOME_URL, "主站 w2.831xz.com")}
            >
              <Globe size={13} />
              <span>主站 w2</span>
            </button>
            <button
              type="button"
              className={`${s.slimBtn831} ${!isW2Active ? s.slimBtn831Active : ""}`}
              onClick={() => handleSwitchLine(FALLBACK_831_HOME_URL, "备用 www.831xz.com")}
            >
              <Globe size={13} />
              <span>备用 www</span>
            </button>
            <span className={s.slimSep831} aria-hidden="true" />
            <button type="button" className={s.slimBtn831} onClick={handleRefreshViewport} title="刷新当前 831 页面">
              <RefreshCw size={13} />
              <span>刷新</span>
            </button>
            <button
              type="button"
              className={s.slimBtn831}
              onClick={handlePopoutOrRedock}
              title={inShell ? (poppedOut ? "将 831 停靠回工作台" : "独立大窗打开 831") : "在新标签页打开 831"}
            >
              {inShell && poppedOut ? <Layers size={13} /> : <ExternalLink size={13} />}
              <span>{inShell && poppedOut ? "停靠回页面" : "独立窗口"}</span>
            </button>
          </div>

          <div className={s.slimTopRight831}>
            <button
              type="button"
              className={`${s.toolboxToggleBtn} ${toolboxOpen ? s.toolboxToggleBtnOpen : ""}`}
              onClick={handleToggleToolbox}
              aria-expanded={toolboxOpen}
            >
              {toolboxOpen ? <PanelRightClose size={14} /> : <Wrench size={14} />}
              <span>831 工具箱</span>
              {hasRunningTask && <span className={s.toolboxRunDot} title="有后台任务正在运行" />}
            </button>
          </div>
        </header>

        {/* 主工作区：左侧 100% 831 网页舞台 + 右侧可折叠 360px 主题自适应工具箱抽屉 */}
        <div className={s.workspace831Body}>
          <div className={s.workspace831Stage}>
            <Browser831NativePanel
              targetUrl={targetUrl}
              onTargetUrlChange={setTargetUrl}
              refreshSeq={refreshSeq}
              poppedOut={poppedOut}
              onPoppedOutChange={setPoppedOut}
              suppressed={probeOpen || tokenOpen}
              toolboxOpen={toolboxOpen}
              onOpenProbe={() => setProbeOpen(true)}
              onOpenToken={() => setTokenOpen(true)}
              onOpenToolbox={() => {
                if (!toolboxOpen) handleToggleToolbox();
              }}
            />
          </div>

          <aside
            className={`${s.toolboxDrawer} ${toolboxOpen ? s.toolboxDrawerOpen : ""}`}
            aria-hidden={!toolboxOpen}
          >
            <div className={s.toolboxDrawerInner}>
              {/* 抽屉头部：精简账号状态 + 诊断/Token/关闭图标按钮 */}
              <div className={s.toolboxDrawerHead}>
                <div className={s.toolboxAccountPill}>
                  <span className={`${s.toolboxStatusDot} ${isLoggedIn ? s.toolboxStatusDotOn : ""}`} />
                  <span className={s.toolboxAccountText} title={session?.accountName || "尚未登录 831"}>
                    {isLoggedIn ? session?.accountName || session?.accountId || "831 已连通" : "831 待登录"}
                    {isLoggedIn && session?.balance ? ` · ¥${session.balance}` : ""}
                  </span>
                </div>
                <div className={s.toolboxHeadActions}>
                  <button
                    type="button"
                    className={s.miniIconBtn}
                    title="手动粘贴 Token / Cookie"
                    onClick={() => setTokenOpen(true)}
                  >
                    <KeyRound size={13} />
                  </button>
                  <button
                    type="button"
                    className={s.miniIconBtn}
                    title="831 官网网络诊断"
                    onClick={() => setProbeOpen(true)}
                  >
                    <Wifi size={13} />
                  </button>
                  <button
                    type="button"
                    className={s.miniIconBtn}
                    title="收起 831 工具箱"
                    onClick={handleCloseToolbox}
                  >
                    <X size={14} />
                  </button>
                </div>
              </div>

              {/* 6 个真实 831 工具的紧凑图标 + 文字胶囊切换条 */}
              <nav className={s.toolboxPillGrid} aria-label="831 工具箱导航">
                {DRAWER_TOOLS.map((item) => {
                  const active = drawerTool === item.id;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      className={`${s.toolboxPill} ${active ? s.toolboxPillActive : ""}`}
                      onClick={() => setDrawerTool(item.id)}
                      title={item.label}
                    >
                      {item.icon}
                      <span>{item.shortLabel}</span>
                    </button>
                  );
                })}
              </nav>

              {/* 抽屉主体：紧致、零膨胀的真实工具控制区 */}
              <div className={s.toolboxDrawerScroll}>
                {drawerTool === "download-gen" && (
                  <div className={s.drawerStack}>
                    {/* 二级胶囊切换：选集下载 / 定时生视频 */}
                    <div className={s.subModeBar}>
                      <button
                        type="button"
                        className={`${s.subModePill} ${dlGenSub === "download" ? s.subModePillActive : ""}`}
                        onClick={() => setDlGenSub("download")}
                      >
                        <FolderDown size={13} />
                        <span>选集下载</span>
                        {dlJobs.length > 0 && <em className={s.subModeCount}>{dlJobs.length}</em>}
                      </button>
                      <button
                        type="button"
                        className={`${s.subModePill} ${dlGenSub === "generation" ? s.subModePillActive : ""}`}
                        onClick={() => setDlGenSub("generation")}
                      >
                        <Film size={13} />
                        <span>定时生视频</span>
                        {genJobs.length > 0 && <em className={s.subModeCount}>{genJobs.length}</em>}
                      </button>
                    </div>

                    {/* 紧凑账号与短剧作品选择器 */}
                    <div className={s.drawerCard}>
                      {!isLoggedIn ? (
                        <div className={s.drawerStackSm}>
                          <div className={s.drawerCardTitle}>连接 831 账号</div>
                          <p className={s.drawerMutedText}>
                            直接在左侧 831 页面登录后会自动同步账号；浏览器模式也可点下方粘贴 Token 立即拉取作品。
                          </p>
                          <div className={s.drawerBtnRow}>
                            <Button
                              size="sm"
                              variant="primary"
                              icon={<RefreshCw size={12} />}
                              loading={remoteLoading}
                              onClick={() => loadRemoteSession({ verify: true })}
                            >
                              检测登录态
                            </Button>
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<KeyRound size={12} />}
                              onClick={() => setTokenOpen(true)}
                            >
                              粘贴 Token
                            </Button>
                          </div>
                        </div>
                      ) : (
                        <div className={s.drawerStackSm}>
                          <div className={s.drawerRowBetween}>
                            <span className={s.drawerCardTitle}>短剧作品</span>
                            <div className={s.drawerMiniActions}>
                              <button
                                type="button"
                                className={s.miniIconBtn}
                                title="刷新作品列表"
                                onClick={() => loadRemoteSession({ verify: true })}
                              >
                                <RefreshCw size={12} />
                              </button>
                              <button
                                type="button"
                                className={s.miniIconBtn}
                                title="退出/切换 831 账号"
                                onClick={async () => {
                                  await clearRemoteSession();
                                  setChapterSummaries([]);
                                  setSelectedChapterIds([]);
                                  toast.info("已退出 831 账号");
                                }}
                              >
                                <LogOut size={12} />
                              </button>
                            </div>
                          </div>
                          <Select
                            value={creationId}
                            onChange={(e) => setSelectedCreationId(e.target.value)}
                            placeholder="选择短剧作品…"
                            options={works.map((w) => ({
                              value: w.id,
                              label: `${w.name || `作品 ${w.id}`}${w.chapterCount ? `（${w.chapterCount}集）` : ""}`,
                            }))}
                          />
                        </div>
                      )}
                    </div>

                    {/* ===== 子面板 A：选集下载 ===== */}
                    {dlGenSub === "download" && (
                      <>
                        <div className={s.drawerCard}>
                          <div className={s.drawerRowBetween}>
                            <span className={s.drawerCardTitle}>
                              勾选集数 {selectedSummary.epCount > 0 ? `(${selectedSummary.epCount} 集 · ${selectedSummary.videoCount} 段)` : ""}
                            </span>
                            {isLoggedIn && creationId && (
                              <Button
                                size="sm"
                                variant="ghost"
                                icon={<RefreshCw size={12} />}
                                loading={scanningChapters}
                                onClick={() => scanChaptersForWork(creationId, false)}
                              >
                                扫描
                              </Button>
                            )}
                          </div>

                          {!isLoggedIn || !creationId ? (
                            <p className={s.drawerMutedText}>先在上方选定短剧作品，自动列出全部可下载集数。</p>
                          ) : scanningChapters ? (
                            <LoadingBlock rows={3} label="扫描可下载集数…" />
                          ) : scanError ? (
                            <Alert tone="danger" title="扫描失败">
                              <div className={s.drawerStackSm}>
                                <span>{scanError}</span>
                                <Button size="sm" onClick={() => scanChaptersForWork(creationId, false)}>
                                  重试
                                </Button>
                              </div>
                            </Alert>
                          ) : chapterSummaries.length === 0 ? (
                            <p className={s.drawerMutedText}>暂无章节，确认作品已生视频后点右上角「扫描」。</p>
                          ) : (
                            <div className={s.drawerStackSm}>
                              <div className={s.drawerBtnRow}>
                                <Button
                                  size="sm"
                                  variant="secondary"
                                  disabled={selectableChapters.length === 0}
                                  onClick={() =>
                                    setSelectedChapterIds(selectableChapters.map((c) => c.chapterId || c.id))
                                  }
                                >
                                  全选({selectableChapters.length})
                                </Button>
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={selectedChapterIds.length === 0}
                                  onClick={() => setSelectedChapterIds([])}
                                >
                                  清空
                                </Button>
                              </div>
                              <div className={s.drawerRangeRow}>
                                <span>第</span>
                                <Input
                                  size="sm"
                                  type="number"
                                  min={1}
                                  value={rangeFrom}
                                  onChange={(e) => setRangeFrom(e.target.value)}
                                  className={s.drawerRangeInput}
                                />
                                <span>–</span>
                                <Input
                                  size="sm"
                                  type="number"
                                  min={1}
                                  value={rangeTo}
                                  onChange={(e) => setRangeTo(e.target.value)}
                                  className={s.drawerRangeInput}
                                />
                                <span>集</span>
                                <Button size="sm" variant="secondary" onClick={handleSelectRange}>
                                  勾选
                                </Button>
                              </div>

                              <div className={s.drawerEpGrid}>
                                {chapterSummaries.map((ch, idx) => {
                                  const cid = ch.chapterId || ch.id;
                                  const hasVideos = ch.readyCount > 0;
                                  const checked = hasVideos && selectedIdSet.has(cid);
                                  return (
                                    <button
                                      key={cid || `${ch.name}-${idx}`}
                                      type="button"
                                      disabled={!hasVideos}
                                      onClick={() => hasVideos && toggleChapter(cid)}
                                      className={`${s.drawerEpChip} ${checked ? s.drawerEpChipOn : ""} ${!hasVideos ? s.drawerEpChipDisabled : ""}`}
                                    >
                                      <span className={`${s.drawerEpCheck} ${checked ? s.drawerEpCheckOn : ""}`}>
                                        {checked && <Check size={10} strokeWidth={3} />}
                                      </span>
                                      <span className={s.drawerEpText}>
                                        <strong title={ch.name}>{formatEpisodeLabel(ch.name, idx + 1)}</strong>
                                        <small>{hasVideos ? `${ch.readyCount} 段` : "无成片"}</small>
                                      </span>
                                    </button>
                                  );
                                })}
                              </div>
                            </div>
                          )}
                        </div>

                        <div className={s.drawerCard}>
                          <div className={s.drawerStackSm}>
                            <Field label="保存文件夹（留空存默认下载目录）">
                              <PathPicker
                                mode="folder"
                                value={dlDestDir}
                                onChange={setDlDestDir}
                                placeholder="默认：下载/831剧集下载/剧名"
                                title="选择剧集保存目录"
                              />
                            </Field>
                            <Field label="并发下载路数">
                              <Select
                                value={dlConc}
                                onChange={(e) => setDlConc(e.target.value)}
                                options={[
                                  { value: "1", label: "1 路（稳健）" },
                                  { value: "3", label: "3 路（推荐）" },
                                  { value: "4", label: "4 路（较快）" },
                                  { value: "6", label: "6 路（极速）" },
                                ]}
                              />
                            </Field>
                            <Button
                              variant="primary"
                              block
                              icon={<Download size={14} />}
                              loading={startingDl}
                              disabled={
                                !isLoggedIn ||
                                !creationId ||
                                selectedSummary.videoCount === 0 ||
                                activeDlJob?.state === "running"
                              }
                              onClick={handleStartDownload}
                            >
                              {selectedSummary.epCount > 0
                                ? `开始下载 ${selectedSummary.epCount} 集（${selectedSummary.videoCount} 段${formatSizeEstimate(selectedSummary.bytesEst) ? ` · ~${formatSizeEstimate(selectedSummary.bytesEst)}` : ""}）`
                                : "勾选集数后开始下载"}
                            </Button>
                          </div>
                        </div>

                        {activeDlJob && (
                          <div className={s.drawerCard}>
                            <div className={s.drawerStackSm}>
                              <div className={s.drawerRowBetween}>
                                <span className={s.drawerCardTitle}>
                                  {activeDlJob.state === "running"
                                    ? `下载中 ${Math.round(activeDlJob.progressPercent)}%`
                                    : activeDlJob.state === "completed"
                                      ? "下载完成"
                                      : "下载任务"}
                                </span>
                                <Badge tone={batchStateBadge(activeDlJob.state).tone} dot>
                                  {dlFinishedCount}/{activeDlJob.totalCount}
                                </Badge>
                              </div>
                              <Progress
                                value={activeDlJob.progressPercent}
                                tone={activeDlJob.state === "completed" ? "success" : undefined}
                              />
                              <span className={s.drawerMutedText}>{activeDlJob.message || activeDlJob.destDir}</span>
                              {activeDlJob.state === "running" ? (
                                <Button
                                  size="sm"
                                  variant="danger"
                                  icon={<Square size={12} />}
                                  onClick={() => handleCancelDownload(activeDlJob.id)}
                                >
                                  停止下载
                                </Button>
                              ) : (
                                <div className={s.drawerBtnRow}>
                                  <Button
                                    size="sm"
                                    variant="primary"
                                    icon={<FolderOpen size={12} />}
                                    onClick={() => handleOpenSavedFolder(activeDlJob.destDir)}
                                  >
                                    打开目录
                                  </Button>
                                  <Button
                                    size="sm"
                                    variant="secondary"
                                    icon={<Scissors size={12} />}
                                    onClick={() =>
                                      navigate("huahua-edit", {
                                        sub: activeDlJob.destDir ? { dir: activeDlJob.destDir } : undefined,
                                      })
                                    }
                                  >
                                    花花剪辑
                                  </Button>
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    icon={<Sparkles size={12} />}
                                    onClick={() =>
                                      navigate("drama-roughcut", {
                                        sub: activeDlJob.destDir ? { dir: activeDlJob.destDir } : undefined,
                                      })
                                    }
                                  >
                                    粗剪
                                  </Button>
                                </div>
                              )}
                            </div>
                          </div>
                        )}
                      </>
                    )}

                    {/* ===== 子面板 B：定时自动生视频 ===== */}
                    {dlGenSub === "generation" && (
                      <>
                        <div className={s.drawerCard}>
                          <div className={s.drawerRowBetween} style={{ marginBottom: 8 }}>
                            <span className={s.drawerCardTitle}>模型与集数配置</span>
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<RefreshCw size={12} />}
                              loading={loadingOpts}
                              onClick={() => creationId && loadGenOptions(creationId)}
                            >
                              刷新
                            </Button>
                          </div>

                          {loadingOpts && !genOptions ? (
                            <LoadingBlock rows={3} label="读取 831 模型配置…" />
                          ) : (
                            <div className={s.drawerStackSm}>
                              <Field label="分镜模板">
                                <Select
                                  value={templateId}
                                  onChange={(e) => setTemplateId(e.target.value)}
                                  options={(
                                    genOptions?.templates || [
                                      { id: "831-general-7.2", name: "通用831专用分镜7.2版", supported: true },
                                    ]
                                  ).map((t) => ({ value: t.id, label: t.name }))}
                                />
                              </Field>
                              <Field label="视频模型">
                                <Select
                                  value={modelId}
                                  onChange={(e) => handleModelSelect(e.target.value)}
                                  options={(genOptions?.videoModels || []).map((m) => ({
                                    value: m.id,
                                    label: m.name,
                                  }))}
                                  placeholder="先选作品读取模型"
                                />
                              </Field>
                              <div className={s.drawerTwoCol}>
                                <Field label="算力通道">
                                  <Select
                                    value={supplierId}
                                    onChange={(e) => handleSupplierSelect(e.target.value)}
                                    options={(selectedModel?.prices || []).map((p) => ({
                                      value: p.supplierId,
                                      label: p.supplierName || `通道 ${p.supplierId}`,
                                    }))}
                                    placeholder="通道"
                                  />
                                </Field>
                                <Field label="清晰度">
                                  <Select
                                    value={resolution}
                                    onChange={(e) => setResolution(e.target.value)}
                                    options={(selectedSupplier?.resolutions || []).map((r) => ({
                                      value: r,
                                      label: r.toUpperCase(),
                                    }))}
                                    placeholder="清晰度"
                                  />
                                </Field>
                              </div>
                              <div className={s.drawerTwoCol}>
                                <Field label="画面比例">
                                  <Select
                                    value={ratio}
                                    onChange={(e) => setRatio(e.target.value)}
                                    options={RATIOS.map((r) => ({ value: r, label: r }))}
                                  />
                                </Field>
                                <Field label="并发路数">
                                  <Input
                                    type="number"
                                    min={1}
                                    max={16}
                                    value={genConc}
                                    onChange={(e) => setGenConc(e.target.value)}
                                  />
                                </Field>
                              </div>
                              <div className={s.drawerTwoCol}>
                                <Field label="起始集">
                                  {genOptions?.chapters?.length ? (
                                    <Select
                                      value={genStartChap}
                                      onChange={(e) => setGenStartChap(e.target.value)}
                                      options={genOptions.chapters.map((c) => ({ value: c.name, label: c.name }))}
                                    />
                                  ) : (
                                    <Input
                                      value={genStartChap}
                                      onChange={(e) => setGenStartChap(e.target.value)}
                                      placeholder="首集"
                                    />
                                  )}
                                </Field>
                                <Field label="结束集">
                                  {genOptions?.chapters?.length ? (
                                    <Select
                                      value={genEndChap}
                                      onChange={(e) => setGenEndChap(e.target.value)}
                                      options={genOptions.chapters.map((c) => ({ value: c.name, label: c.name }))}
                                    />
                                  ) : (
                                    <Input
                                      value={genEndChap}
                                      onChange={(e) => setGenEndChap(e.target.value)}
                                      placeholder="末集"
                                    />
                                  )}
                                </Field>
                              </div>
                              <Field label="定时启动（留空立即开跑）">
                                <Input
                                  type="datetime-local"
                                  value={scheduledAt}
                                  onChange={(e) => setScheduledAt(e.target.value)}
                                />
                              </Field>
                              <Checkbox
                                label="限流/失败时持续自动续点重试"
                                checked={continuousRetry}
                                onChange={setContinuousRetry}
                              />
                              <Button
                                variant="primary"
                                block
                                icon={<Play size={14} />}
                                loading={startingGen}
                                onClick={handleStartGeneration}
                              >
                                {scheduledAt.trim() ? "设好定时自动生视频" : "立即批量生视频"}
                              </Button>
                            </div>
                          )}
                        </div>

                        {activeGenJob ? (
                          <div className={s.drawerCard}>
                            <div className={s.drawerStackSm}>
                              <div className={s.drawerRowBetween}>
                                <span className={s.drawerCardTitle}>生成进度</span>
                                <Badge tone={batchStateBadge(activeGenJob.state).tone} dot>
                                  {batchStateBadge(activeGenJob.state).label}
                                </Badge>
                              </div>
                              <div className={s.drawerMiniStats}>
                                <div>
                                  <span>完成</span>
                                  <strong>
                                    {activeGenJob.successCount}/{activeGenJob.totalCount}
                                  </strong>
                                </div>
                                <div>
                                  <span>生成中</span>
                                  <strong>{activeGenJob.pendingCount}</strong>
                                </div>
                                <div>
                                  <span>预检</span>
                                  <strong>{activeGenJob.blockedCount}</strong>
                                </div>
                                <div>
                                  <span>待核</span>
                                  <strong>{activeGenJob.uncertainCount}</strong>
                                </div>
                              </div>
                              <Progress
                                value={activeGenJob.progressPercent}
                                tone={activeGenJob.state === "complete" ? "success" : undefined}
                              />
                              <span className={s.drawerMutedText}>
                                {activeGenJob.scheduledAt
                                  ? `定时 ${fmtDateTime(activeGenJob.scheduledAt)} · `
                                  : ""}
                                {activeGenJob.message}
                              </span>
                              <div className={s.drawerBtnRow}>
                                <Button
                                  size="sm"
                                  variant="primary"
                                  icon={<RotateCw size={12} />}
                                  loading={controllingGen === "retry_failed"}
                                  onClick={() => handleControlGen(activeGenJob.id, "retry_failed")}
                                >
                                  重试失败
                                </Button>
                                <Button
                                  size="sm"
                                  icon={<Play size={12} />}
                                  loading={controllingGen === "resume"}
                                  onClick={() => handleControlGen(activeGenJob.id, "resume")}
                                >
                                  继续
                                </Button>
                                <Button
                                  size="sm"
                                  variant="danger"
                                  icon={<Square size={12} />}
                                  loading={controllingGen === "stop"}
                                  onClick={() => handleControlGen(activeGenJob.id, "stop")}
                                >
                                  停止
                                </Button>
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={<FileDown size={12} />}
                                  onClick={() => handleExportGenReport(activeGenJob.id)}
                                >
                                  报告
                                </Button>
                              </div>
                              {(activeGenJob.items || []).length > 0 && (
                                <details className={s.advanced}>
                                  <summary>分镜明细（{activeGenJob.items.length}）</summary>
                                  <div className={s.drawerShotList}>
                                    {activeGenJob.items.slice(0, 60).map((it) => {
                                      const b = shotStatusBadge(it.state);
                                      return (
                                        <div key={it.shotId} className={s.drawerShotRow}>
                                          <span className={s.drawerShotTitle} title={it.title}>
                                            {it.title}
                                          </span>
                                          <Badge tone={b.tone}>{b.label}</Badge>
                                        </div>
                                      );
                                    })}
                                  </div>
                                </details>
                              )}
                            </div>
                          </div>
                        ) : (
                          <div className={s.drawerCard}>
                            <EmptyState
                              compact
                              icon={<Clock size={18} />}
                              title="暂无生视频任务"
                              description="配置模型和起止集数后即可立即或定时批量提交"
                            />
                          </div>
                        )}
                      </>
                    )}
                  </div>
                )}

                {drawerTool === "analysis" && (
                  <div className={s.drawerEmbeddedHost}>
                    <Suspense fallback={<LoadingBlock rows={4} label="加载批量分析…" />}>
                      <BatchAnalysisTool tool={tool} />
                    </Suspense>
                  </div>
                )}

                {drawerTool === "add-script" && (
                  <div className={s.drawerEmbeddedHost}>
                    <Suspense fallback={<LoadingBlock rows={4} label="加载添加剧本…" />}>
                      <AddScriptTool tool={tool} />
                    </Suspense>
                  </div>
                )}

                {drawerTool === "asset-upload" && (
                  <div className={s.drawerEmbeddedHost}>
                    <Suspense fallback={<LoadingBlock rows={4} label="加载资产上传…" />}>
                      <AssetUploadTool tool={tool} />
                    </Suspense>
                  </div>
                )}

                {drawerTool === "script-download" && (
                  <div className={s.drawerEmbeddedHost}>
                    <Suspense fallback={<LoadingBlock rows={4} label="加载剧本下载…" />}>
                      <ScriptDownloadTool tool={tool} />
                    </Suspense>
                  </div>
                )}

                {drawerTool === "script-viewer" && (
                  <div className={s.drawerEmbeddedHost}>
                    <Suspense fallback={<LoadingBlock rows={4} label="加载剧本查看…" />}>
                      <ScriptViewerTool tool={tool} />
                    </Suspense>
                  </div>
                )}
              </div>
            </div>
          </aside>
        </div>
      </div>

      {/* 手动粘贴 Token 弹窗 */}
      <Dialog
        open={tokenOpen}
        onClose={() => setTokenOpen(false)}
        title="手动粘贴 831 登录 Token"
        description="桌面端在左侧 831 页面登录会自动同步；浏览器模式下可在 831 控制台执行 localStorage.getItem('token') 后粘贴到下方"
        icon={<KeyRound />}
        size="md"
        footer={
          <>
            <Button onClick={() => setTokenOpen(false)}>取消</Button>
            <Button variant="primary" loading={savingToken} onClick={handleManualSync}>
              验证并读取作品
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="831 官网线路">
            <div className="hh-col hh-gap-2">
              <div className={s.actionGroup}>
                <Button
                  size="sm"
                  variant={manualBaseUrl.includes("w2.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setManualBaseUrl(DEFAULT_831_BASE_URL)}
                >
                  主站 w2.831xz.com
                </Button>
                <Button
                  size="sm"
                  variant={manualBaseUrl.includes("www.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setManualBaseUrl(FALLBACK_831_BASE_URL)}
                >
                  备用 www.831xz.com
                </Button>
              </div>
              <Input
                value={manualBaseUrl}
                onChange={(e) => setManualBaseUrl(e.target.value)}
                placeholder={DEFAULT_831_BASE_URL}
              />
            </div>
          </Field>
          <Field label="登录 Token（localStorage.token）" required>
            <Textarea
              rows={3}
              value={manualToken}
              onChange={(e) => setManualToken(e.target.value)}
              placeholder="粘贴 Token 字符串"
            />
          </Field>
          <Field label="可选 Cookie（留空也可以）">
            <Input
              value={manualCookie}
              onChange={(e) => setManualCookie(e.target.value)}
              placeholder="可选：document.cookie 字符串"
            />
          </Field>
        </div>
      </Dialog>

      {/* 网络诊断弹窗 */}
      <Dialog
        open={probeOpen}
        onClose={() => setProbeOpen(false)}
        title="831 官网网络诊断"
        description="一键检测主站 w2 与备用 www 线路连通状态"
        icon={<Activity />}
        size="md"
        footer={
          <>
            <Button onClick={() => setProbeOpen(false)}>关闭</Button>
            <Button variant="primary" icon={<Wifi />} loading={probing} onClick={handleProbe}>
              开始检测
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="选择要检测的线路">
            <div className="hh-col hh-gap-2">
              <div className={s.actionGroup}>
                <Button
                  size="sm"
                  variant={probeGateway.includes("w2.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setProbeGateway(DEFAULT_831_BASE_URL)}
                >
                  主站 w2.831xz.com
                </Button>
                <Button
                  size="sm"
                  variant={probeGateway.includes("www.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setProbeGateway(FALLBACK_831_BASE_URL)}
                >
                  备用 www.831xz.com
                </Button>
              </div>
              <Input
                value={probeGateway}
                onChange={(e) => setProbeGateway(e.target.value)}
                placeholder={DEFAULT_831_BASE_URL}
              />
            </div>
          </Field>
          <Field label="可选 Token / Cookie">
            <Input
              value={probeCookie}
              onChange={(e) => setProbeCookie(e.target.value)}
              placeholder="留空仅测网络连通性"
            />
          </Field>
          {probeReport && (
            <Card variant="flat" padding="default">
              <div className="hh-col hh-gap-2">
                <div className="hh-between hh-row-wrap hh-gap-2">
                  <span className="hh-strong">{probeReport.normalizedOrigin}</span>
                  <div className="hh-row-wrap hh-gap-2">
                    {probeReport.viaPhysicalLanDirect && (
                      <Badge tone="success" dot>
                        物理网卡直连
                      </Badge>
                    )}
                    <Badge tone={probeReport.networkReachable ? "success" : "danger"} dot>
                      {probeReport.networkReachable
                        ? `连接正常${probeReport.httpStatus ? ` · HTTP ${probeReport.httpStatus}` : ""} · ${probeReport.latencyMs}ms`
                        : "连接受阻"}
                    </Badge>
                  </div>
                </div>
                {probeReport.connectedIp && (
                  <div className="hh-xs hh-muted">
                    实际连通 IP：{probeReport.connectedIp}
                    {probeReport.physicalLanIp ? `（出口 ${probeReport.physicalLanIp}）` : ""}
                    {probeReport.tlsVersion ? ` · ${probeReport.tlsVersion}` : ""}
                  </div>
                )}
                <div className="hh-small hh-muted">{probeReport.message}</div>
              </div>
            </Card>
          )}
        </div>
      </Dialog>
    </Page>
  );
}
