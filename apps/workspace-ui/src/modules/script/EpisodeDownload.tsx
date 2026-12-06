import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  Check,
  CheckCircle2,
  Clock,
  Download,
  FileDown,
  Film,
  FolderDown,
  FolderOpen,
  Globe,
  KeyRound,
  LogOut,
  Play,
  Puzzle,
  RefreshCw,
  RotateCw,
  Scissors,
  ShieldAlert,
  Sparkles,
  Square,
  Wifi,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import {
  isInDesktopShell,
  onDesktopMessage,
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
  Panel,
  PathPicker,
  Progress,
  Segmented,
  Select,
  StatCard,
  Table,
  Textarea,
  confirm,
  toast,
  type TabItem,
} from "@/ui";
import { Browser831NativePanel } from "./Browser831NativePanel";
import { Remote831Bar } from "./Remote831Bar";
import { Assistant831Nav } from "./Assistant831Nav";
import { Cost831Studio } from "./Cost831Studio";
import {
  DEFAULT_831_BASE_URL,
  DEFAULT_831_HOME_URL,
  FALLBACK_831_BASE_URL,
  batchStateBadge,
  shotStatusBadge,
  useScriptStore,
  type ConnectivityReport,
  type RemoteEpisodeChapterSummary,
  type RemoteEpisodeDownloadJob,
  type RemoteEpisodeVideoItem,
  type RemoteGenShotState,
  type RemoteGenerationJob,
  type RemoteGenerationOptions,
} from "./scriptStore";
import s from "./script.module.css";

type Mode831 = "download" | "browser" | "generation" | "cost";

const ACTIVE_GEN_STATES = new Set(["scheduled", "running", "checking"]);
const RATIOS = ["9:16", "16:9", "1:1", "3:4", "4:3", "21:9"];

function parseMode831(raw: string | undefined): Mode831 | null {
  if (raw === "download" || raw === "browser" || raw === "generation" || raw === "cost") return raw;
  if (raw === "batch") return "generation";
  return null;
}

function hideBrowser831Native() {
  postDesktopShellMessage({
    type: "hide_embedded_overlays",
    action: "hide_embedded_overlays",
    target: "browser831",
  });
}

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

  // 默认进入最直观的「一键选集下载」3 步向导
  const [viewMode, setViewMode] = useState<Mode831>(
    () => parseMode831(routeSubTab) || "download"
  );

  useEffect(() => {
    const parsed = parseMode831(routeSubTab);
    if (parsed) {
      if (parsed !== "browser") hideBrowser831Native();
      setViewMode(parsed);
    }
  }, [routeSubTab]);

  const handleModeChange = useCallback(
    (next: Mode831) => {
      if (next !== "browser") hideBrowser831Native();
      setViewMode(next);
      if (useRoute.getState().toolId === tool.id) {
        useRoute.getState().setSub({ tab: next });
      }
    },
    [tool.id]
  );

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

  // --- 手动粘贴 Token 弹窗（进阶备用） ---
  const [tokenOpen, setTokenOpen] = useState(false);
  const [manualBaseUrl, setManualBaseUrl] = useState(DEFAULT_831_BASE_URL);
  const [manualToken, setManualToken] = useState("");
  const [manualCookie, setManualCookie] = useState("");
  const [savingToken, setSavingToken] = useState(false);

  // --- 第 2 步：可视化按集复选状态 ---
  const scanSeqRef = useRef(0);
  const [chapterSummaries, setChapterSummaries] = useState<RemoteEpisodeChapterSummary[]>([]);
  const [scanningChapters, setScanningChapters] = useState(false);
  const [scanError, setScanError] = useState("");
  const [selectedChapterIds, setSelectedChapterIds] = useState<string[]>([]);
  const [rangeFrom, setRangeFrom] = useState("1");
  const [rangeTo, setRangeTo] = useState("10");

  // --- 第 3 步：保存目录与下载任务状态 ---
  const [dlDestDir, setDlDestDir] = useState("");
  const [dlConc, setDlConc] = useState("3");
  const [dlJobs, setDlJobs] = useState<RemoteEpisodeDownloadJob[]>([]);
  const [activeDlJobId, setActiveDlJobId] = useState("");
  const [startingDl, setStartingDl] = useState(false);

  // --- 标签 3：定时自动生视频状态 ---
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

  // 初始加载会话 + 监听桌面端内置 831 浏览器自动同步登录态
  useEffect(() => {
    void loadRemoteSession();
  }, [loadRemoteSession]);

  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("831_session_synced", () => {
      void loadRemoteSession({ verify: true });
    });
  }, [inShell, loadRemoteSession]);

  // 切回「一键选集下载」时，若尚未登录则静默刷新一次会话（捕捉刚在内置浏览器登录完成的账号）
  useEffect(() => {
    if (viewMode === "download" && !isLoggedIn) {
      void loadRemoteSession();
    }
  }, [viewMode, isLoggedIn, loadRemoteSession]);

  const loadDownloadJobs = useCallback(async () => {
    try {
      const res = await api.get<{ jobs: RemoteEpisodeDownloadJob[] }>("/api/v1/831/remote/episodes/download/status", {
        skipAuthPrompt: true,
      });
      const list = res.jobs || [];
      setDlJobs(list);
      setActiveDlJobId((prev) => (prev && list.some((j) => j.id === prev) ? prev : list[0]?.id || ""));
    } catch {
      // ignore if route not mounted yet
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
      // ignore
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
        toast.success(`扫描完成：共 ${readyIds.length} 集可下载（${totalVids} 段成品视频）`);
      }
    } catch (e) {
      if (seq !== scanSeqRef.current) return;
      const msg = errMsg(e);
      setScanError(msg);
      setChapterSummaries([]);
      setSelectedChapterIds([]);
      if (!silent) toast.error(msg);
    } finally {
      if (seq === scanSeqRef.current) {
        setScanningChapters(false);
      }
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

  // 选定作品后自动扫描该作品全部可下载集数
  useEffect(() => {
    if (viewMode === "download") {
      void loadDownloadJobs();
      if (creationId && isLoggedIn) {
        void scanChaptersForWork(creationId, true);
      } else {
        setChapterSummaries([]);
        setSelectedChapterIds([]);
      }
    } else if (viewMode === "generation") {
      void loadGenJobs();
      if (creationId && isLoggedIn) {
        void loadGenOptions(creationId);
      }
    }
  }, [viewMode, creationId, isLoggedIn, loadDownloadJobs, scanChaptersForWork, loadGenJobs, loadGenOptions]);

  const activeDlJob = useMemo(
    () => dlJobs.find((j) => j.id === activeDlJobId) || dlJobs[0] || null,
    [dlJobs, activeDlJobId]
  );
  const activeGenJob = useMemo(
    () => genJobs.find((j) => j.id === activeGenJobId) || genJobs[0] || null,
    [genJobs, activeGenJobId]
  );

  useInterval(
    () => {
      void loadDownloadJobs();
    },
    viewMode === "download" && activeDlJob?.state === "running" ? 1500 : null
  );

  useInterval(
    () => {
      void loadGenJobs();
    },
    viewMode === "generation" && activeGenJob && ACTIVE_GEN_STATES.has(activeGenJob.state) ? 2500 : null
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

  // --- 计算第 2 步已选汇总 ---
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

  const handleSelectAllChapters = () => {
    setSelectedChapterIds(selectableChapters.map((c) => c.chapterId || c.id));
  };

  const handleClearChapters = () => {
    setSelectedChapterIds([]);
  };

  const handleSelectRange = () => {
    const a = Number.parseInt(rangeFrom.trim(), 10);
    const b = Number.parseInt(rangeTo.trim(), 10);
    if (!Number.isFinite(a) || !Number.isFinite(b) || a <= 0 || b <= 0) {
      toast.warning("请输入正确的起止集数，例如第 1 到 10 集");
      return;
    }
    const lo = Math.min(a, b);
    const hi = Math.max(a, b);
    const matchedIds: string[] = [];
    chapterSummaries.forEach((ch, idx) => {
      if (ch.readyCount <= 0) return;
      const num = ch.episodeNumber && ch.episodeNumber > 0 ? ch.episodeNumber : idx + 1;
      if (num >= lo && num <= hi) {
        matchedIds.push(ch.chapterId || ch.id);
      }
    });
    if (matchedIds.length === 0) {
      toast.info(`第 ${lo} 到 ${hi} 集里暂时没有已生成的成品视频`);
      return;
    }
    setSelectedChapterIds(matchedIds);
    toast.success(`已勾选第 ${lo} 到 ${hi} 集（共 ${matchedIds.length} 集可下载）`);
  };

  // --- 第 1 步操作：打开内置网页登录 / 手贴 Token ---
  const handleOpenWebLogin = () => {
    if (inShell) {
      handleModeChange("browser");
      toast.info("请在 831 网页完成登录，登录好后点回「一键选集下载」即可自动选集！");
    } else {
      window.open(DEFAULT_831_HOME_URL, "_blank", "noopener,noreferrer");
      toast.info("已在新标签页打开 831 官网；登录完成后可点旁边「或手动粘贴 Token」同步账号");
    }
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
        toast.warning(sess.lastError || "凭据已保存，但核验未通过，请确认 Token 未过期或换备用线路重试");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingToken(false);
    }
  };

  // --- 第 3 步操作：一键开始下载 / 停止 / 打开文件夹 / 跳转剪辑 ---
  const handleStartDownload = async () => {
    if (!creationId) {
      toast.warning("请先在第 1 步选择短剧作品");
      return;
    }
    if (selectedSummary.ids.length === 0 || selectedSummary.videoCount === 0) {
      toast.warning("请先在第 2 步勾选至少 1 个有成片的集数");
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
      toast.info("已停止下载，已经下好的视频会保留在文件夹里");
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
    if (!res.ok && res.error) {
      toast.warning(res.error);
    }
  };

  const handleGoHuahuaEdit = (folderPath: string) => {
    navigate("huahua-edit", { sub: folderPath ? { dir: folderPath } : undefined });
  };

  const handleGoRoughCut = (folderPath: string) => {
    navigate("drama-roughcut", { sub: folderPath ? { dir: folderPath } : undefined });
  };

  // --- 标签 3 操作：定时自动生视频 ---
  const handleStartGeneration = async () => {
    if (!creationId) {
      toast.warning("请先在第 1 步登录 831 并选择短剧作品");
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
      toast.success(res.job.state === "scheduled" ? "定时生视频已设好，到点会自动开跑" : "已开始批量向 831 提交生视频任务");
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
        message: "已经提交到 831 官网的镜头会继续生成，停止只会暂停后面还没提交的镜头。",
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
      else toast.warning(res.report?.message || "连接存在异常，请查看下方排查建议");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setProbing(false);
    }
  };

  const modeTabs = useMemo<TabItem<Mode831>[]>(
    () => [
      { value: "download", label: "选集下载", icon: <FolderDown size={14} />, count: dlJobs.length || undefined },
      { value: "browser", label: "831 网页与插件", icon: <Puzzle size={14} /> },
      { value: "generation", label: "定时生视频", icon: <Film size={14} />, count: genJobs.length || undefined },
      { value: "cost", label: "费用统计", icon: <Activity size={14} /> },
    ],
    [dlJobs.length, genJobs.length]
  );

  const step1Done = isLoggedIn && Boolean(creationId);
  const step2Done = step1Done && selectedSummary.epCount > 0 && selectedSummary.videoCount > 0;
  const activeDownloadingItem = useMemo(
    () => (activeDlJob?.items || []).find((it) => it.status === "downloading") || null,
    [activeDlJob]
  );
  const defaultFolderPreview = `系统下载文件夹 / 831剧集下载 / ${activeWork?.name || "当前短剧"}`;
  const dlFinishedCount = activeDlJob
    ? activeDlJob.doneCount + activeDlJob.skippedDupCount + activeDlJob.failedCount
    : 0;

  return (
    <Page width="flush" className={s.cq}>
      <div className={s.episodeShell}>
        <Assistant831Nav
          active={viewMode === "generation" ? "generation" : viewMode === "cost" ? "cost" : "download"}
          onSelectEpisodeSubTab={handleModeChange}
        />
        <div className={s.episodeTabBar}>
          <Segmented items={modeTabs} value={viewMode} onChange={handleModeChange} />
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone="success" dot>
              直连 831 · 零扣分
            </Badge>
            <Button size="sm" icon={<Wifi size={14} />} onClick={() => setProbeOpen(true)}>
              网络诊断
            </Button>
          </div>
        </div>

        {/* ============================================================ 标签 4：费用统计 */}
        {viewMode === "cost" && <Cost831Studio />}

        {/* ============================================================ 标签 1：一键选集下载 */}
        {viewMode === "download" && (
          <div className={s.episodeScroll}>
            <div className={s.episodeScrollInner}>
              {/* 顶部极简 3 步指引条 */}
              <div className={s.wizardHero}>
                <div>
                  <h2 className={s.wizardHeroTitle}>
                    <FolderDown size={20} />
                    831 剧集选集下载
                  </h2>
                </div>
                <div className={s.wizardFlowPills}>
                  <span className={`${s.wizardFlowPill} ${step1Done ? s.wizardFlowPillDone : s.wizardFlowPillActive}`}>
                    {step1Done ? <Check size={13} /> : "①"} 登录选短剧
                  </span>
                  <span className={`${s.wizardFlowPill} ${step2Done ? s.wizardFlowPillDone : step1Done ? s.wizardFlowPillActive : ""}`}>
                    {step2Done ? <Check size={13} /> : "②"} 勾选集数
                  </span>
                  <span className={`${s.wizardFlowPill} ${activeDlJob?.state === "completed" ? s.wizardFlowPillDone : step2Done ? s.wizardFlowPillActive : ""}`}>
                    {activeDlJob?.state === "completed" ? <Check size={13} /> : "③"} 选目录下载
                  </span>
                </div>
              </div>

              {/* ==================== 第 1 步 · 登录 831 并选短剧作品 ==================== */}
              <section className={`${s.stepCard} ${!step1Done ? s.stepCardActive : ""}`}>
                <div className={s.stepCardHead}>
                  <div className={s.stepCardHeadLeft}>
                    <span className={`${s.stepBadgeNum} ${step1Done ? s.stepBadgeNumDone : ""}`}>
                      {step1Done ? <Check size={16} /> : "1"}
                    </span>
                    <div>
                      <h3 className={s.stepTitleText}>第 1 步 · 登录 831 并选短剧作品</h3>
                      <p className={s.stepSubtitleText}>
                        {step1Done
                          ? "已连接账号并选中作品，下面会自动列出全部可下载的集数"
                          : "先登录你的 831 账号，再从下拉框里挑一部短剧"}
                      </p>
                    </div>
                  </div>
                  {isLoggedIn && (
                    <Badge tone="success" dot icon={<CheckCircle2 size={12} />}>
                      {session?.accountName || session?.accountId || "831 已登录"}
                      {session?.balance ? ` · 余额 ¥${session.balance}` : ""}
                    </Badge>
                  )}
                </div>

                <div className={s.stepCardBody}>
                  {!isLoggedIn ? (
                    <>
                      <div className={s.loginGuideBox}>
                        <div className={s.loginGuideText}>
                          <span className={s.loginGuideTitle}>先登录 831 官网，马上看到你的全部短剧</span>
                          <span className={s.loginGuideSub}>
                            {inShell
                              ? "点右边按钮会直接切入软件内置的 831 网页；登录成功后，账号和短剧作品会自动同步回来。"
                              : "点右边按钮打开 831 官网登录，如果是在网页预览模式下，也可以点旁边按钮粘贴 Token 同步。"}
                          </span>
                        </div>
                        <div className={s.actionGroup}>
                          <Button variant="primary" size="lg" icon={<Globe size={16} />} onClick={handleOpenWebLogin}>
                            点此打开 831 网页登录
                          </Button>
                          <Button variant="ghost" size="sm" icon={<KeyRound size={14} />} onClick={() => setTokenOpen(true)}>
                            或手动粘贴 Token
                          </Button>
                        </div>
                      </div>

                      {session?.connected && !session?.verified && session?.lastError && (
                        <Alert tone="warning" title="检测到登录状态尚未核验通过">
                          <div className="hh-col hh-gap-2">
                            <span>{session.lastError}</span>
                            <div className={s.actionGroup}>
                              <Button
                                size="sm"
                                icon={<RefreshCw size={13} />}
                                loading={remoteLoading}
                                onClick={() => loadRemoteSession({ verify: true })}
                              >
                                重新检查登录
                              </Button>
                              <Button size="sm" variant="secondary" icon={<Puzzle size={13} />} onClick={() => handleModeChange("browser")}>
                                去 831 网页切线路 / 绕过代理直连
                              </Button>
                            </div>
                          </div>
                        </Alert>
                      )}
                    </>
                  ) : (
                    <div className={s.workPickerRow}>
                      <div className={s.workPickerSelect}>
                        <Field label="选择短剧作品">
                          <Select
                            value={creationId}
                            onChange={(e) => setSelectedCreationId(e.target.value)}
                            placeholder="请选择要下载的短剧作品…"
                            options={works.map((w) => ({
                              value: w.id,
                              label: `${w.name || `作品 ${w.id}`}${w.chapterCount ? `（共 ${w.chapterCount} 集）` : ""}`,
                            }))}
                          />
                        </Field>
                      </div>
                      <div className={s.actionGroup} style={{ paddingTop: 22 }}>
                        <Button
                          icon={<RefreshCw size={14} />}
                          loading={remoteLoading}
                          onClick={() => loadRemoteSession({ verify: true })}
                        >
                          刷新作品
                        </Button>
                        <Button variant="ghost" size="sm" icon={<Puzzle size={14} />} onClick={() => handleModeChange("browser")}>
                          打开 831 网页
                        </Button>
                        <Button variant="ghost" size="sm" icon={<KeyRound size={14} />} onClick={() => setTokenOpen(true)}>
                          手贴 Token
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          icon={<LogOut size={14} />}
                          onClick={async () => {
                            await clearRemoteSession();
                            setChapterSummaries([]);
                            setSelectedChapterIds([]);
                            toast.info("已退出 831 账号");
                          }}
                        >
                          切换账号
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              </section>

              {/* ==================== 第 2 步 · 勾选要下载的集数 ==================== */}
              <section className={`${s.stepCard} ${step1Done && !step2Done ? s.stepCardActive : ""} ${!step1Done ? s.stepCardDimmed : ""}`}>
                <div className={s.stepCardHead}>
                  <div className={s.stepCardHeadLeft}>
                    <span className={`${s.stepBadgeNum} ${step2Done ? s.stepBadgeNumDone : !step1Done ? s.stepBadgeNumMuted : ""}`}>
                      {step2Done ? <Check size={16} /> : "2"}
                    </span>
                    <div>
                      <h3 className={s.stepTitleText}>第 2 步 · 勾选要下载的集数</h3>
                      <p className={s.stepSubtitleText}>
                        {step2Done
                          ? `已勾选 ${selectedSummary.epCount} 集，共 ${selectedSummary.videoCount} 段成品视频${formatSizeEstimate(selectedSummary.bytesEst) ? `（约 ${formatSizeEstimate(selectedSummary.bytesEst)}）` : ""}`
                          : "点选卡片即可勾选或取消；灰色卡片代表这一集还没生成好视频"}
                      </p>
                    </div>
                  </div>
                  {step1Done && (
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<RefreshCw size={13} />}
                      loading={scanningChapters}
                      onClick={() => creationId && scanChaptersForWork(creationId, false)}
                    >
                      重新扫描集数
                    </Button>
                  )}
                </div>

                <div className={s.stepCardBody}>
                  {!step1Done ? (
                    <div className="hh-small hh-muted" style={{ padding: "8px 2px" }}>
                      完成第 1 步选定短剧作品后，这里会自动展示每一集有多少段成品视频供你勾选。
                    </div>
                  ) : scanningChapters ? (
                    <LoadingBlock rows={3} label="正在自动扫描这部短剧全部可下载集数，请稍候…" />
                  ) : scanError ? (
                    <Alert tone="danger" title="扫描集数失败">
                      <div className="hh-col hh-gap-2">
                        <span>{scanError}</span>
                        <div className={s.actionGroup}>
                          <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => creationId && scanChaptersForWork(creationId, false)}>
                            重试扫描
                          </Button>
                          <Button size="sm" variant="secondary" icon={<Puzzle size={13} />} onClick={() => handleModeChange("browser")}>
                            打开 831 网页切线路 / 绕过代理直连
                          </Button>
                        </div>
                      </div>
                    </Alert>
                  ) : chapterSummaries.length === 0 ? (
                    <EmptyState
                      title="这部作品里还没有找到章节"
                      description="请确认 831 官网里这部短剧已经添加了剧本并生成视频，然后点右上角「重新扫描集数」。"
                    />
                  ) : (
                    <>
                      {/* 极简快捷勾选条 */}
                      <div className={s.episodeQuickBar}>
                        <div className={s.actionGroup}>
                          <Button size="sm" variant="secondary" onClick={handleSelectAllChapters} disabled={selectableChapters.length === 0}>
                            全选（{selectableChapters.length} 集）
                          </Button>
                          <Button size="sm" variant="ghost" onClick={handleClearChapters} disabled={selectedChapterIds.length === 0}>
                            清空
                          </Button>
                        </div>

                        <div className={s.episodeRangeGroup}>
                          <span>按集数范围勾选：第</span>
                          <Input
                            size="sm"
                            type="number"
                            min={1}
                            value={rangeFrom}
                            onChange={(e) => setRangeFrom(e.target.value)}
                            className={s.episodeRangeInput}
                          />
                          <span>到</span>
                          <Input
                            size="sm"
                            type="number"
                            min={1}
                            value={rangeTo}
                            onChange={(e) => setRangeTo(e.target.value)}
                            className={s.episodeRangeInput}
                          />
                          <span>集</span>
                          <Button size="sm" variant="secondary" onClick={handleSelectRange}>
                            勾选
                          </Button>
                        </div>
                      </div>

                      {selectableChapters.length === 0 && (
                        <Alert tone="warning" title="这部短剧暂时还没有已生成的成品视频">
                          你可以先点顶部「定时自动生视频」或「831 网页与原版插件」把视频生成出来，再回来一键下载。
                        </Alert>
                      )}

                      {/* 可视化集数复选卡片网格 */}
                      <div className={s.episodeCardGrid}>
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
                              className={`${s.episodeCheckCard} ${checked ? s.episodeCheckCardSelected : ""} ${!hasVideos ? s.episodeCheckCardEmpty : ""}`}
                            >
                              <span className={`${s.episodeCheckBox} ${checked ? s.episodeCheckBoxOn : ""}`}>
                                {checked && <Check size={12} strokeWidth={3} />}
                              </span>
                              <span className={s.episodeCheckInfo}>
                                <span className={s.episodeCheckName} title={ch.name}>
                                  {formatEpisodeLabel(ch.name, idx + 1)}
                                </span>
                                <span className={s.episodeCheckMeta}>
                                  {hasVideos
                                    ? `${ch.readyCount} 段成片${ch.totalCount > ch.readyCount ? ` / 共 ${ch.totalCount} 镜` : ""}`
                                    : "暂无成品视频"}
                                </span>
                              </span>
                            </button>
                          );
                        })}
                      </div>
                    </>
                  )}
                </div>
              </section>

              {/* ==================== 第 3 步 · 选保存文件夹并开始下载 ==================== */}
              <section className={`${s.stepCard} ${step2Done ? s.stepCardActive : ""} ${!step2Done ? s.stepCardDimmed : ""}`}>
                <div className={s.stepCardHead}>
                  <div className={s.stepCardHeadLeft}>
                    <span className={`${s.stepBadgeNum} ${activeDlJob?.state === "completed" ? s.stepBadgeNumDone : !step2Done ? s.stepBadgeNumMuted : ""}`}>
                      {activeDlJob?.state === "completed" ? <Check size={16} /> : "3"}
                    </span>
                    <div>
                      <h3 className={s.stepTitleText}>第 3 步 · 选保存文件夹并开始下载</h3>
                      <p className={s.stepSubtitleText}>
                        挑一个电脑文件夹用来放视频；不选也没关系，会自动整理到默认下载目录里
                      </p>
                    </div>
                  </div>
                </div>

                <div className={s.stepCardBody}>
                  <div className={s.downloadFolderRow}>
                    <Field
                      label="视频保存到哪个文件夹"
                      hint={`不选时默认保存到：${defaultFolderPreview}`}
                    >
                      <PathPicker
                        mode="folder"
                        value={dlDestDir}
                        onChange={setDlDestDir}
                        placeholder="点击右侧「浏览目录」选文件夹（不选则自动存到下载目录）"
                        title="选择剧集视频保存文件夹"
                      />
                    </Field>
                    <Field label="同时下载路数" hint="默认 3 路最快最稳">
                      <Select
                        value={dlConc}
                        onChange={(e) => setDlConc(e.target.value)}
                        options={[
                          { value: "1", label: "1 路（最稳）" },
                          { value: "2", label: "2 路" },
                          { value: "3", label: "3 路（推荐）" },
                          { value: "4", label: "4 路（较快）" },
                          { value: "6", label: "6 路（极速）" },
                        ]}
                      />
                    </Field>
                  </div>

                  <div className={s.downloadCtaBar}>
                    <span className="hh-small hh-muted">
                      自动按章节和镜号整齐命名，重复视频会自动去重，网络中断也能自动接着下。
                    </span>
                    <Button
                      variant="primary"
                      size="lg"
                      icon={<Download size={17} />}
                      loading={startingDl}
                      disabled={!step2Done || activeDlJob?.state === "running"}
                      onClick={handleStartDownload}
                    >
                      {selectedSummary.epCount > 0
                        ? `一键下载已选 ${selectedSummary.epCount} 集（共 ${selectedSummary.videoCount} 段视频）`
                        : "请先在上方勾选要下载的集数"}
                    </Button>
                  </div>

                  {/* 下载进行中大进度面板 */}
                  {activeDlJob && activeDlJob.state === "running" && (
                    <div className={s.downloadLiveBox}>
                      <div className={s.downloadLiveTop}>
                        <div className="hh-col hh-gap-1">
                          <span className="hh-strong">
                            正在下载中 · {Math.round(activeDlJob.progressPercent)}%（已完成 {dlFinishedCount} / {activeDlJob.totalCount} 段）
                          </span>
                          <span className="hh-small hh-muted">
                            {activeDownloadingItem
                              ? `当前文件：${activeDownloadingItem.fileName}`
                              : activeDlJob.message}
                          </span>
                        </div>
                        <Button
                          size="sm"
                          variant="danger"
                          icon={<Square size={13} />}
                          onClick={() => handleCancelDownload(activeDlJob.id)}
                        >
                          停止下载
                        </Button>
                      </div>
                      <Progress value={activeDlJob.progressPercent} />
                      <span className="hh-xs hh-muted">保存位置：{activeDlJob.destDir}</span>
                    </div>
                  )}

                  {/* 下载完成后直接衔接下一步工作流 */}
                  {activeDlJob && activeDlJob.state !== "running" && (
                    <div className={s.downloadDoneBox}>
                      <div className="hh-between hh-row-wrap hh-gap-2">
                        <div className="hh-col hh-gap-1">
                          <span className="hh-strong" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                            <CheckCircle2 size={17} />
                            {activeDlJob.state === "completed"
                              ? `全部下载完成！已保存 ${activeDlJob.doneCount} 段视频`
                              : `下载已停止（已保存 ${activeDlJob.doneCount} 段视频）`}
                          </span>
                          <span className="hh-small hh-muted">
                            保存位置：{activeDlJob.destDir}
                            {activeDlJob.skippedDupCount > 0 ? ` · 自动跳过重复 ${activeDlJob.skippedDupCount} 段` : ""}
                            {activeDlJob.failedCount > 0 ? ` · 失败 ${activeDlJob.failedCount} 段` : ""}
                          </span>
                        </div>
                        <Badge tone={batchStateBadge(activeDlJob.state).tone} dot>
                          {batchStateBadge(activeDlJob.state).label}
                        </Badge>
                      </div>

                      <div className={s.nextWorkflowGrid}>
                        <Button
                          variant="primary"
                          size="lg"
                          icon={<FolderOpen size={16} />}
                          onClick={() => handleOpenSavedFolder(activeDlJob.destDir)}
                        >
                          打开保存文件夹
                        </Button>
                        <Button
                          variant="secondary"
                          size="lg"
                          icon={<Scissors size={16} />}
                          onClick={() => handleGoHuahuaEdit(activeDlJob.destDir)}
                        >
                          直接去花花剪辑
                        </Button>
                        <Button
                          variant="secondary"
                          size="lg"
                          icon={<Sparkles size={16} />}
                          onClick={() => handleGoRoughCut(activeDlJob.destDir)}
                        >
                          直接去短剧粗剪
                        </Button>
                      </div>
                    </div>
                  )}

                  {/* 可折叠文件明细（不干扰新手视野，进阶用户随时点开核对） */}
                  {activeDlJob && (activeDlJob.items || []).length > 0 && (
                    <details className={s.advanced}>
                      <summary>查看每段视频下载明细（共 {activeDlJob.items.length} 段）</summary>
                      <div className={s.advancedBody}>
                        <Table<RemoteEpisodeVideoItem>
                          flush
                          compact
                          data={activeDlJob.items}
                          rowKey={(it, idx) => `${it.shotId}-${it.videoSeq}-${idx}`}
                          empty="暂无明细"
                          columns={[
                            { key: "chapterName", title: "集数", width: 100 },
                            { key: "fileName", title: "保存文件名", render: (it) => <span className={s.code}>{it.fileName}</span> },
                            {
                              key: "status",
                              title: "状态",
                              width: 115,
                              render: (it) => {
                                const b = shotStatusBadge(it.status);
                                return <Badge tone={b.tone} dot>{b.label}</Badge>;
                              },
                            },
                            {
                              key: "bytesWritten",
                              title: "大小",
                              width: 90,
                              numeric: true,
                              render: (it) => (it.bytesWritten ? `${(it.bytesWritten / 1024 / 1024).toFixed(1)} MB` : "—"),
                            },
                            {
                              key: "error",
                              title: "说明",
                              render: (it) => <span className="hh-muted">{it.error || "已完成"}</span>,
                            },
                          ]}
                        />
                      </div>
                    </details>
                  )}
                </div>
              </section>
            </div>
          </div>
        )}

        {/* ============================================================ 标签 2：831 网页与原版插件 */}
        {viewMode === "browser" && (
          <Browser831NativePanel
            suppressed={probeOpen || tokenOpen}
            onSwitchToBatch={() => handleModeChange("download")}
          />
        )}

        {/* ============================================================ 标签 3：定时自动生视频（同样精简成 3 步） */}
        {viewMode === "generation" && (
          <div className={s.episodeScroll}>
            <div className={s.episodeScrollInner}>
              <div className={s.wizardHero}>
                <div>
                  <h2 className={s.wizardHeroTitle}>
                    <Film size={20} />
                    831 定时自动生视频
                  </h2>
                  <p className={s.wizardHeroDesc}>
                    选好短剧、画质和开跑时间，到点自动帮你批量提交生成，费用直接走你自己的 831 官网余额，花花不额外扣分。
                  </p>
                </div>
                <div className={s.actionGroup}>
                  <Button
                    size="sm"
                    icon={<RefreshCw size={14} />}
                    loading={loadingOpts}
                    onClick={() => creationId && loadGenOptions(creationId)}
                  >
                    刷新模型与集数
                  </Button>
                  <Button size="sm" variant="secondary" icon={<Puzzle size={14} />} onClick={() => handleModeChange("browser")}>
                    打开 831 网页
                  </Button>
                </div>
              </div>

              {/* 生视频 第 1 步 */}
              <section className={s.stepCard}>
                <div className={s.stepCardHead}>
                  <div className={s.stepCardHeadLeft}>
                    <span className={`${s.stepBadgeNum} ${step1Done ? s.stepBadgeNumDone : ""}`}>
                      {step1Done ? <Check size={16} /> : "1"}
                    </span>
                    <div>
                      <h3 className={s.stepTitleText}>第 1 步 · 登录 831 并选择短剧作品</h3>
                      <p className={s.stepSubtitleText}>选定作品后会自动读取该作品可用的视频模型和全部集数</p>
                    </div>
                  </div>
                </div>
                <div className={s.stepCardBody}>
                  <Remote831Bar
                    onWorkChange={(cid) => void loadGenOptions(cid)}
                    onOpenEmbeddedLogin={() => handleModeChange("browser")}
                  />
                </div>
              </section>

              {/* 生视频 第 2 步 & 第 3 步 */}
              {loadingOpts && !genOptions ? (
                <Panel>
                  <LoadingBlock rows={4} label="正在从 831 官网读取视频模型与集数列表…" />
                </Panel>
              ) : (
                <>
                  <section className={s.stepCard}>
                    <div className={s.stepCardHead}>
                      <div className={s.stepCardHeadLeft}>
                        <span className={s.stepBadgeNum}>2</span>
                        <div>
                          <h3 className={s.stepTitleText}>第 2 步 · 选好要生成的集数与画质模型</h3>
                          <p className={s.stepSubtitleText}>选择官网模型、清晰度、画面比例以及起止集数</p>
                        </div>
                      </div>
                    </div>
                    <div className={s.stepCardBody}>
                      <div className={s.formGrid}>
                        <Field label="分镜模板" required>
                          <Select
                            value={templateId}
                            onChange={(e) => setTemplateId(e.target.value)}
                            options={(genOptions?.templates || [{ id: "831-general-7.2", name: "通用831专用分镜7.2版", supported: true }]).map((t) => ({
                              value: t.id,
                              label: `${t.name}${t.supported ? "（已适配）" : "（暂不支持）"}`,
                            }))}
                          />
                        </Field>
                        <Field label="视频模型" required>
                          <Select
                            value={modelId}
                            onChange={(e) => handleModelSelect(e.target.value)}
                            options={(genOptions?.videoModels || []).map((m) => ({ value: m.id, label: m.name }))}
                            placeholder="请先登录并选择作品"
                          />
                        </Field>
                        <Field label="算力通道" required>
                          <Select
                            value={supplierId}
                            onChange={(e) => handleSupplierSelect(e.target.value)}
                            options={(selectedModel?.prices || []).map((p) => ({
                              value: p.supplierId,
                              label: `${p.supplierName || `通道 ${p.supplierId}`}${p.defaultFlag ? "（推荐）" : ""}`,
                            }))}
                            placeholder="选择通道"
                          />
                        </Field>
                        <Field label="清晰度" required>
                          <Select
                            value={resolution}
                            onChange={(e) => setResolution(e.target.value)}
                            options={(selectedSupplier?.resolutions || []).map((r) => ({ value: r, label: r.toUpperCase() }))}
                            placeholder="选择清晰度"
                          />
                        </Field>
                        <Field label="画面比例">
                          <Select value={ratio} onChange={(e) => setRatio(e.target.value)} options={RATIOS.map((r) => ({ value: r, label: r }))} />
                        </Field>
                        <Field label="从哪一集开始">
                          {genOptions?.chapters && genOptions.chapters.length > 0 ? (
                            <Select
                              value={genStartChap}
                              onChange={(e) => setGenStartChap(e.target.value)}
                              options={genOptions.chapters.map((c) => ({ value: c.name, label: c.name }))}
                            />
                          ) : (
                            <Input value={genStartChap} onChange={(e) => setGenStartChap(e.target.value)} placeholder="留空表示从第一集开始" />
                          )}
                        </Field>
                        <Field label="到哪一集结束">
                          {genOptions?.chapters && genOptions.chapters.length > 0 ? (
                            <Select
                              value={genEndChap}
                              onChange={(e) => setGenEndChap(e.target.value)}
                              options={genOptions.chapters.map((c) => ({ value: c.name, label: c.name }))}
                            />
                          ) : (
                            <Input value={genEndChap} onChange={(e) => setGenEndChap(e.target.value)} placeholder="留空表示到最后一集" />
                          )}
                        </Field>
                      </div>
                    </div>
                  </section>

                  <section className={s.stepCard}>
                    <div className={s.stepCardHead}>
                      <div className={s.stepCardHeadLeft}>
                        <span className={s.stepBadgeNum}>3</span>
                        <div>
                          <h3 className={s.stepTitleText}>第 3 步 · 设置定时开跑（可选）并启动</h3>
                          <p className={s.stepSubtitleText}>留空时间立刻开跑；选一个未来时间，到点会自动帮你批量生成</p>
                        </div>
                      </div>
                    </div>
                    <div className={s.stepCardBody}>
                      <div className={s.formGrid}>
                        <Field label="定时启动时间（可选）" hint="不填表示马上开始">
                          <Input type="datetime-local" value={scheduledAt} onChange={(e) => setScheduledAt(e.target.value)} />
                        </Field>
                        <Field label="同时提交数量（1~16）" hint="建议 4 路兼顾速度与稳定">
                          <Input type="number" min={1} max={16} value={genConc} onChange={(e) => setGenConc(e.target.value)} />
                        </Field>
                      </div>
                      <div className={s.downloadCtaBar}>
                        <Checkbox
                          label="遇到网站繁忙或限流时，自动排队持续重试"
                          checked={continuousRetry}
                          onChange={setContinuousRetry}
                        />
                        <Button variant="primary" size="lg" icon={<Play size={16} />} loading={startingGen} onClick={handleStartGeneration}>
                          {scheduledAt.trim() ? "设好定时自动生视频" : "立即开始批量生视频"}
                        </Button>
                      </div>
                    </div>
                  </section>
                </>
              )}

              {activeGenJob ? (
                <>
                  <div className={s.statGrid}>
                    <StatCard label="已完成镜头" value={activeGenJob.successCount} unit={`/ ${activeGenJob.totalCount}`} icon={<CheckCircle2 />} />
                    <StatCard label="官网生成中" value={activeGenJob.pendingCount} unit="镜" icon={<Clock />} />
                    <StatCard label="暂未通过预检" value={activeGenJob.blockedCount} unit="镜" icon={<ShieldAlert />} hint="超 9 张参考图或缺时长已自动保护" />
                    <StatCard label="待核对镜头" value={activeGenJob.uncertainCount} unit="镜" icon={<RotateCw />} />
                  </div>

                  <Panel
                    title={
                      <span className="hh-row">
                        <span>生视频进度</span>
                        <Badge tone={batchStateBadge(activeGenJob.state).tone} dot>
                          {batchStateBadge(activeGenJob.state).label}
                        </Badge>
                      </span>
                    }
                    subtitle={`模型 ${activeGenJob.modelName} · ${activeGenJob.resolution} · ${activeGenJob.ratio}${activeGenJob.scheduledAt ? ` · 定时 ${fmtDateTime(activeGenJob.scheduledAt)}` : ""}`}
                    actions={
                      <div className={s.actionGroup}>
                        <Button size="sm" variant="primary" icon={<RotateCw size={13} />} loading={controllingGen === "retry_failed"} onClick={() => handleControlGen(activeGenJob.id, "retry_failed")}>
                          重试失败镜头
                        </Button>
                        <Button size="sm" icon={<Play size={13} />} loading={controllingGen === "resume"} onClick={() => handleControlGen(activeGenJob.id, "resume")}>
                          继续检查
                        </Button>
                        <Button size="sm" variant="danger" icon={<Square size={13} />} loading={controllingGen === "stop"} onClick={() => handleControlGen(activeGenJob.id, "stop")}>
                          停止提交
                        </Button>
                        <Button size="sm" icon={<FileDown size={13} />} onClick={() => handleExportGenReport(activeGenJob.id)}>
                          导出核验单
                        </Button>
                      </div>
                    }
                    flush
                  >
                    <div style={{ padding: "12px 16px" }}>
                      <Progress value={activeGenJob.progressPercent} tone={activeGenJob.state === "complete" ? "success" : undefined} />
                      <div className="hh-small hh-muted" style={{ marginTop: 8 }}>{activeGenJob.message}</div>
                    </div>
                    <Table<RemoteGenShotState>
                      flush
                      compact
                      data={activeGenJob.items || []}
                      rowKey={(it) => it.shotId}
                      columns={[
                        { key: "title", title: "集数 / 镜头", width: 170, render: (it) => <span className="hh-strong">{it.title}</span> },
                        { key: "duration", title: "时长", width: 80, numeric: true, render: (it) => (it.duration ? `${it.duration}s` : it.seconds ? `${it.seconds}s` : "—") },
                        { key: "refImageCount", title: "参考图", width: 80, numeric: true, render: (it) => <span className={it.refImageCount > 9 ? "hh-danger hh-strong" : undefined}>{it.refImageCount} 张</span> },
                        {
                          key: "state",
                          title: "状态",
                          width: 120,
                          render: (it) => {
                            const b = shotStatusBadge(it.state);
                            return <Badge tone={b.tone} dot>{b.label}</Badge>;
                          },
                        },
                        {
                          key: "reason",
                          title: "说明 / 成片",
                          render: (it) => (
                            <span className="hh-muted">
                              {it.reason || it.lastError || "—"}
                              {it.videoUrl ? (
                                <>
                                  {" "}
                                  <a href={it.videoUrl} target="_blank" rel="noreferrer">查看视频</a>
                                </>
                              ) : null}
                            </span>
                          ),
                        },
                      ]}
                    />
                  </Panel>
                </>
              ) : (
                <Panel>
                  <EmptyState
                    cat
                    title="还没有正在运行的生视频任务"
                    description="完成上方 1 → 2 → 3 步骤，即可立即或定时自动生成整部短剧的视频"
                  />
                </Panel>
              )}
            </div>
          </div>
        )}
      </div>

      {/* 手动粘贴 Token 弹窗（进阶用户备用） */}
      <Dialog
        open={tokenOpen}
        onClose={() => setTokenOpen(false)}
        title="手动粘贴 831 登录 Token（进阶备用）"
        description="推荐直接点「点此打开 831 网页登录」自动同步；如已在外部浏览器登录，可在 831 控制台执行 localStorage.getItem('token') 复制粘贴到下方"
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
        description="如果遇到 831 网站打不开，可在这里一键检测主站与备用线路连通状态"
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
              placeholder="留空只测网络能不能连上 831 官网"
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
                        物理网卡直连绕过 TUN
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
                    {probeReport.physicalLanIp ? `（出口物理网卡 ${probeReport.physicalLanIp}）` : ""}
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
