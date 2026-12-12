import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  Clapperboard,
  Clock,
  Copy,
  Download,
  Film,
  FolderOpen,
  Hash,
  ImagePlus,
  Layers,
  Lock,
  Play,
  RefreshCw,
  Rocket,
  Scissors,
  Sliders,
  Sparkles,
  Split,
  Square,
  Subtitles,
  TrendingUp,
} from "lucide-react";
import { useSessionState } from "@/modules/create/shared";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { clsx, copyText } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Progress,
  Select,
  Switch,
  Tag,
  toast,
} from "@/ui";
import { useEditStore, type CoverStrategy } from "./editStore";
import { FlexibleSplitStudio } from "./FlexibleSplitStudio";
import JianyingDraftSplit from "./JianyingDraftSplit";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import {
  EXE_FILE_FILTERS,
  VIDEO_FILE_FILTERS,
  PSD_FILE_FILTERS,
  SandboxPathInput,
} from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

type HubMode = "wizard" | "flexible" | "draft_split";
type WizardStep = 1 | 2 | 3 | 4 | 5 | 6;
type WizardSplitStrategy = "by_duration" | "by_count" | "by_scene" | "firstTen";
type AspectChoice = "9:16" | "16:9" | "original" | "4:5" | "1:1" | "3:4";
type BitratePreset = "2k_ultra" | "1080p_std" | "compact_fast";
type NamingPattern = "cn_ep" | "en_ep";

interface SandboxMediaFile {
  name: string;
  displayPath: string;
  kind: string;
  sizeBytes?: number;
  streamUrl?: string;
}

interface WizardOutputEpisode {
  key: string;
  lane: string;
  label: string;
  ratio?: string;
  resolution?: string;
  mp4Path?: string;
  outputPath?: string;
  durationSec?: number;
  verifyMethod?: string;
  completed: boolean;
}

const HUB_MODES: Array<{ value: HubMode; title: string; desc: string; Icon: typeof Clock }> = [
  { value: "wizard", title: "全套成片", desc: "6 步引导：分集 → 画幅字幕 → 封面 → 预告 → 一键输出", Icon: Sparkles },
  { value: "flexible", title: "自由分集", desc: "多种切法，切前可预览切点", Icon: Split },
  { value: "draft_split", title: "草稿分集", desc: "把剪映长草稿拆成每集草稿", Icon: Scissors },
];

const WIZARD_STEPS: Array<{ step: WizardStep; title: string; short: string }> = [
  { step: 1, title: "导入素材与剧集信息", short: "导入素材" },
  { step: 2, title: "分集策略自由选择", short: "分集策略" },
  { step: 3, title: "画幅比例与字幕样式", short: "画幅字幕" },
  { step: 4, title: "封面与首帧策略", short: "封面首帧" },
  { step: 5, title: "预告片与交付通道", short: "预告交付" },
  { step: 6, title: "核对清单与一键输出成片", short: "核对输出" },
];

const STRATEGY_CARDS: Array<{
  value: WizardSplitStrategy;
  title: string;
  badge: string;
  desc: string;
  Icon: typeof Clock;
}> = [
  {
    value: "by_duration",
    title: "按目标时长自动分集",
    badge: "智能气口",
    desc: "每集多长就按多长切，不会切在说话中间。",
    Icon: Clock,
  },
  {
    value: "by_count",
    title: "按固定总集数分集",
    badge: "精准均分",
    desc: "填总集数，平均切开。",
    Icon: Hash,
  },
  {
    value: "by_scene",
    title: "场景智能切分",
    badge: "转场感知",
    desc: "在换场景的地方切。",
    Icon: Clapperboard,
  },
  {
    value: "firstTen",
    title: "前10集加长留存策略",
    badge: "爆款推荐",
    desc: "前 10 集每集更长，后面正常节奏。",
    Icon: TrendingUp,
  },
];

const ASPECT_CARDS: Array<{
  value: AspectChoice;
  title: string;
  sub: string;
  desc: string;
}> = [
  { value: "9:16", title: "9:16 竖屏", sub: "1080×1920", desc: "抖音 / 红果 / TikTok 竖屏短剧标准画幅" },
  { value: "16:9", title: "16:9 横屏", sub: "1920×1080", desc: "横屏漫剧 / YouTube / 影院横版投放" },
  { value: "original", title: "保持原比例", sub: "自适应源画幅", desc: "保持原始素材分辨率与画幅，不做二次裁切" },
  { value: "4:5", title: "4:5 信息流", sub: "1080×1350", desc: "海外信息流与社媒原生投放比例" },
  { value: "1:1", title: "1:1 方形", sub: "1080×1080", desc: "方形信息流与封面展示比例" },
  { value: "3:4", title: "3:4 竖版", sub: "1080×1440", desc: "图文短剧 / 小红书竖版画幅" },
];

const TRAILER_RATIO_OPTIONS = [
  { value: "9:16", label: "9:16 竖屏 (1080×1920)" },
  { value: "16:9", label: "16:9 横屏 (1920×1080)" },
  { value: "4:5", label: "4:5 信息流 (1080×1350)" },
  { value: "1:1", label: "1:1 方形 (1080×1080)" },
  { value: "3:4", label: "3:4 竖版 (1080×1440)" },
];

const QUICK_TARGET_SECONDS = [45, 60, 90, 120, 150, 180];

function basenameOf(p: string): string {
  const clean = String(p || "").trim();
  if (!clean) return "";
  return clean.split(/[\\/]/).pop() || clean;
}

function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/**
 * 智能分集统一全屏中心（#15, #17）：
 * 3 大顶栏模式（严格顺序）：
 *   1. 全套成片（6 步可视化向导）
 *   2. 自由分集（FlexibleSplitStudio）
 *   3. 草稿分集（剪映草稿直接分集）
 */
export default function SeriesWorkflow({ tool }: ToolPageProps) {
  useEditingRuntime();

  const inShell = isInDesktopShell();
  const wfFields = useEditStore((st) => st.workflowFields);
  const cp = useEditStore((st) => st.workflowCheckpoint);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);
  const task = useEditTask();

  // Top-level 3 mode pills in exact requested order
  const [hubMode, setHubMode] = useState<HubMode>("wizard");

  // 6-step wizard current step + strict sequential completion gating (Item 24)
  const [step, setStep] = useState<WizardStep>(1);
  const [completedSteps, setCompletedSteps] = useState<WizardStep[]>([]);

  // Step 1: Source media & drama metadata
  const [dramaTitle, setDramaTitle] = useState(wfFields.title || "风雪长歌");
  const [season, setSeason] = useState("第1季");
  const [inputDir, setInputDir] = useSessionState("serieswf:inputDir", wfFields.inputDir || "media");
  const [selectedVideos, setSelectedVideos] = useState<string[]>([]);
  const [outputBaseDir, setOutputBaseDir] = useSessionState("serieswf:outputBaseDir", "workflow_out");
  const [sandboxVideos, setSandboxVideos] = useState<SandboxMediaFile[]>([]);
  const [sandboxCovers, setSandboxCovers] = useState<SandboxMediaFile[]>([]);
  const [loadingSandbox, setLoadingSandbox] = useState(false);

  // Step 2: Split strategy
  const [splitStrategy, setSplitStrategy] = useState<WizardSplitStrategy>("firstTen");
  const [targetSecPerEp, setTargetSecPerEp] = useState("90");
  const [minTailSec, setMinTailSec] = useState("15");
  // 集数留空 = 自动探测（多个源视频一集一个，单个长视频约 90 秒一集）
  const [episodeCount, setEpisodeCount] = useState("");
  const [firstTenMinSec, setFirstTenMinSec] = useState(String(wfFields.firstTenMin || 150));
  const [sceneThreshold, setSceneThreshold] = useState("0.32");
  const [enableVad, setEnableVad] = useState(true);
  // 第 1 集已手动剪好：第 1 集直接用这个文件，不再重复切
  const [firstEpManual, setFirstEpManual] = useSessionState<boolean>("serieswf:firstEpManual", false);
  const [firstEpPath, setFirstEpPath] = useSessionState<string>("serieswf:firstEpPath", "");
  const [planPreview, setPlanPreview] = useState<any | null>(null);

  // Step 3: Aspect ratio, black-border crop, subtitle & bitrate/watermark
  const [aspectChoice, setAspectChoice] = useState<AspectChoice>("9:16");
  const [cropBlackBorders, setCropBlackBorders] = useState(false);
  const [subtitleMode, setSubtitleMode] = useState<"burn" | "clean">("burn");
  const [bitratePreset, setBitratePreset] = useState<BitratePreset>(wfFields.quality2k ? "2k_ultra" : "1080p_std");
  const [watermarkText, setWatermarkText] = useState("");

  // Step 4: Cover & first-frame strategy
  const [coverStrategy, setCoverStrategy] = useState<CoverStrategy>(wfFields.coverStrategy || "generate");
  const [existingCoversDir, setExistingCoversDir] = useSessionState("serieswf:existingCoversDir", wfFields.existingCoversDir || "covers");
  const [customCoverFile, setCustomCoverFile] = useState("");
  const [psdTemplatePath, setPsdTemplatePath] = useSessionState("serieswf:psdTemplatePath", "");
  const [psdLayerName, setPsdLayerName] = useState("集数");
  const [photoshopPath, setPhotoshopPath] = useSessionState("serieswf:photoshopPath", "");
  const [toolsEnv, setToolsEnv] = useState<any>(null);

  // Step 5: Trailer, promo & delivery channels
  const [enableTrailer, setEnableTrailer] = useState(Boolean(wfFields.trailer));
  const [trailerCount, setTrailerCount] = useState(String(wfFields.trailerCount || 1));
  const [trailerMinSec, setTrailerMinSec] = useState(String(wfFields.trailerMinSec || 15));
  const [trailerRatio, setTrailerRatio] = useState(wfFields.trailerRatio || "9:16");
  const [enablePromote, setEnablePromote] = useState(Boolean(wfFields.promote));
  const [promoteCount, setPromoteCount] = useState(String(wfFields.promoteCount || 1));
  const [promoteMinSec, setPromoteMinSec] = useState(String(wfFields.promoteMinSec || 20));
  const [promoteRatio, setPromoteRatio] = useState(wfFields.promoteRatio || "4:5");
  const [exportJianyingDraft, setExportJianyingDraft] = useState(false);
  const [exportMp4, setExportMp4] = useState(true);
  const [namingPattern, setNamingPattern] = useState<NamingPattern>("cn_ep");

  // Step 6: Checklist, checkpoint resume, live job & outputs
  const [resumeCheckpoint, setResumeCheckpoint] = useState(false);
  const [activeJob, setActiveJob] = useState<any | null>(null);
  const [liveLogs, setLiveLogs] = useState<string[]>([]);
  const [extraSplitOutputs, setExtraSplitOutputs] = useState<string[]>([]);
  const [previewVideoPath, setPreviewVideoPath] = useState<string>("");
  const pollTimerRef = useRef<number | null>(null);

  const normalizedBaseOut = (outputBaseDir.trim() || "workflow_out").replace(/[\\/]+$/, "");
  const splitOutDir = `${normalizedBaseOut}/split`;
  const coversOutDir = `${normalizedBaseOut}/covers`;
  const trailerOutDir = `${normalizedBaseOut}/trailer`;
  const promoteOutDir = `${normalizedBaseOut}/promote`;

  const resolvedTitle = useMemo(() => {
    const base = dramaTitle.trim() || "未命名剧集";
    const sLabel = season.trim();
    const joined = sLabel && !base.includes(sLabel) ? `${base}_${sLabel}` : base;
    return namingPattern === "en_ep" ? `${joined}_EP` : joined;
  }, [dramaTitle, season, namingPattern]);

  const completedSet = useMemo(() => new Set<WizardStep>(completedSteps), [completedSteps]);

  const maxUnlockedStep = useMemo<WizardStep>(() => {
    const ordered: WizardStep[] = [1, 2, 3, 4, 5];
    for (const sIdx of ordered) {
      if (!completedSet.has(sIdx)) return sIdx;
    }
    return 6;
  }, [completedSet]);

  const markStepCompleted = useCallback((target: WizardStep) => {
    setCompletedSteps((prev) => (prev.includes(target) ? prev : [...prev, target]));
  }, []);

  const validateWizardStep = (target: WizardStep): boolean => {
    if (target === 1) {
      if (!dramaTitle.trim()) {
        toast.warning("请先填写剧集名称后再进入下一步");
        return false;
      }
      if (!inputDir.trim() && selectedVideos.length === 0) {
        toast.warning("请先选择源视频素材文件夹或勾选至少 1 个已上传视频");
        return false;
      }
      if (!outputBaseDir.trim()) {
        toast.warning("请填写总输出根目录");
        return false;
      }
      return true;
    }
    if (target === 2) {
      const epNum = Number(episodeCount || 0);
      if (episodeCount.trim() && (!Number.isFinite(epNum) || epNum < 1)) {
        toast.warning("集数请填写 1~200，或留空自动探测");
        return false;
      }
      if (firstEpManual && !firstEpPath.trim()) {
        toast.warning("请选择手动剪好的第 1 集视频");
        return false;
      }
      if (splitStrategy === "by_duration" && Number(targetSecPerEp || 0) < 5) {
        toast.warning("每集目标时长至少为 5 秒");
        return false;
      }
      return true;
    }
    if (target === 4) {
      if (coverStrategy === "existing" && !existingCoversDir.trim() && !customCoverFile.trim()) {
        toast.warning("请选择自定义首帧封面文件夹或上传首帧封面图");
        return false;
      }
      return true;
    }
    if (target === 5) {
      if (!exportMp4 && !exportJianyingDraft && !enableTrailer && !enablePromote) {
        toast.warning("请至少开启一种成片或剪映草稿交付通道");
        return false;
      }
      return true;
    }
    return true;
  };

  const completeAndAdvance = (fromStep: WizardStep, nextStep: WizardStep) => {
    if (!validateWizardStep(fromStep)) return;
    markStepCompleted(fromStep);
    setStep(nextStep);
  };

  const handleWizardStepClick = (targetStep: WizardStep) => {
    if (targetStep <= maxUnlockedStep) {
      setStep(targetStep);
      return;
    }
    const blockerStep = WIZARD_STEPS.find((x) => x.step === maxUnlockedStep) || WIZARD_STEPS[0];
    toast.warning(`请先完成上一步「${blockerStep.title}」后再进行下一步操作`);
  };

  const stopPolling = useCallback(() => {
    if (pollTimerRef.current) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
  }, []);

  useEffect(() => {
    return () => stopPolling();
  }, [stopPolling]);

  const appendLog = useCallback((line: string) => {
    const ts = new Date().toLocaleTimeString("zh-CN", { hour12: false });
    setLiveLogs((prev) => [...prev.slice(-120), `[${ts}] ${line}`]);
  }, []);

  const loadSandboxFiles = useCallback(async () => {
    setLoadingSandbox(true);
    try {
      const res = await api.get<{ files?: SandboxMediaFile[] }>("/api/v1/sandbox/files", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      const files = res?.files || [];
      setSandboxVideos(files.filter((f) => f.kind === "video"));
      setSandboxCovers(files.filter((f) => f.kind === "image"));
    } catch {
      /* 静默降级 */
    } finally {
      setLoadingSandbox(false);
    }
  }, []);

  const inspectCheckpoint = useCallback(async () => {
    try {
      const res = await api<{ checkpoint?: any }>(
        `/api/v1/editing/workflow/checkpoint?outputDir=${encodeURIComponent(splitOutDir)}`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      patchStore({ workflowCheckpoint: res?.checkpoint || null });
      if (res?.checkpoint?.canResume) {
        setResumeCheckpoint(true);
      }
    } catch {
      /* 首次未生成断点时静默忽略 */
    }
  }, [splitOutDir, patchStore]);

  useEffect(() => {
    void loadSandboxFiles();
    void inspectCheckpoint();
    api<{ env?: any }>("/api/v1/editing/tools/env", { skipAuthPrompt: true, skipLicensePrompt: true })
      .then((res) => {
        if (res?.env) {
          setToolsEnv(res.env);
          if (res.env.photoshop?.available && res.env.photoshop?.exePath) {
            setPhotoshopPath((prev) => prev || res.env.photoshop.exePath);
          }
        }
      })
      .catch(() => undefined);
  }, [loadSandboxFiles, inspectCheckpoint]);

  const toggleSelectedVideo = (displayPath: string) => {
    setSelectedVideos((prev) =>
      prev.includes(displayPath) ? prev.filter((x) => x !== displayPath) : [...prev, displayPath]
    );
  };

  // Optional step 2 pre-calculation using real flexible-split/plan when a single source video is picked
  const previewSplitPlan = async () => {
    const firstVideo = selectedVideos[0] || sandboxVideos[0]?.displayPath || "";
    if (!firstVideo) {
      toast.info("请先在第 1 步选择或上传至少 1 个源视频，即可实时预演分集切点。");
      return;
    }
    const modeMap: Record<WizardSplitStrategy, string> = {
      by_duration: "by_duration",
      by_count: "by_count",
      by_scene: "by_scene",
      firstTen: "by_company_preset",
    };
    const body: Record<string, any> = {
      videoPath: firstVideo,
      mode: modeMap[splitStrategy],
      dramaTitle: dramaTitle.trim() || "未命名剧集",
      startEpisodeNumber: 1,
      enableVad,
      snapToSilenceMs: 3000,
      protectDialogueMs: 60,
    };
    if (splitStrategy === "by_duration") {
      body.targetDurationSec = Math.max(5, Number(targetSecPerEp || 90));
      body.minTailSec = Math.max(0, Number(minTailSec || 15));
    } else if (splitStrategy === "by_count" && !episodeCount.trim()) {
      // 集数留空：按约 90 秒一集自动探测
      body.mode = "by_duration";
      body.targetDurationSec = 90;
      body.minTailSec = 15;
    } else if (splitStrategy === "by_count") {
      body.targetCount = Math.max(1, Math.min(200, Number(episodeCount)));
    } else if (splitStrategy === "by_scene") {
      body.sceneThreshold = Math.max(0.08, Math.min(0.9, Number(sceneThreshold || 0.32)));
      body.targetDurationSec = Math.max(10, Number(targetSecPerEp || 60));
    } else {
      body.firstTenMinSec = Number(firstTenMinSec || 150);
      body.mergeFirstContinuation = true;
    }

    const res = await task.run(
      "wizard-plan",
      "预演智能分集切点",
      () => api<{ ok?: boolean; plan?: any }>("/api/v1/editing/flexible-split/plan", { method: "POST", body }),
      {
        success: (r) => {
          const epCnt = r.plan?.episodeCount ?? 0;
          if (epCnt > 0) setEpisodeCount(String(epCnt));
          return `预演完成：规划 ${epCnt} 集（总时长 ${Number(r.plan?.totalDurationSec || 0).toFixed(1)}s）`;
        },
      }
    );
    if (res?.plan) {
      setPlanPreview(res.plan);
    }
  };

  const cancelRunningJob = async () => {
    if (!activeJob?.id) return;
    try {
      await api("/api/v1/editing/jobs/cancel", {
        method: "POST",
        body: { jobId: activeJob.id },
      });
      appendLog("已发送取消指令，正在安全终止后台渲染任务…");
      toast.warning("正在安全终止成片输出任务…");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  // Step 6: Execute real end-to-end production workflow (async job with live progress + sync fallback)
  const executeWizardProduction = async () => {
    stopPolling();
    setLiveLogs([]);
    setExtraSplitOutputs([]);

    // 保持原比例：交给后端按源视频真实宽高输出（之前误传 9:16 导致横版变竖版）
    const resolvedRatio = aspectChoice;
    const is2k = bitratePreset === "2k_ultra";
    const epCountNum = episodeCount.trim() ? Math.max(1, Math.min(200, Number(episodeCount))) : 0;
    const effectiveInputDir = inputDir.trim() || "media";

    const wfPayload = {
      title: resolvedTitle,
      inputDir: effectiveInputDir,
      manualFirstEp: firstEpManual && firstEpPath.trim() ? firstEpPath.trim() : undefined,
      episodeCount: epCountNum,
      splitRatio: resolvedRatio,
      aspectRatio: resolvedRatio,
      canvasWidth: styleConfig.canvasWidth,
      canvasHeight: styleConfig.canvasHeight,
      styleConfig: subtitleMode === "burn" ? styleConfig : undefined,
      quality2k: is2k,
      exportMp4,
      exportDraft: exportJianyingDraft,
      psdTemplatePath: psdTemplatePath.trim() || undefined,
      psdLayerName: psdLayerName.trim() || undefined,
      photoshopPath: photoshopPath.trim() || undefined,
      makeSplit: true,
      splitMode: splitStrategy === "firstTen" ? "firstTen" : "legacy",
      firstTenMin: Math.max(60, Number(firstTenMinSec || 150)),
      splitOutputDir: splitOutDir,
      coverStrategy,
      makeCovers: coverStrategy === "generate",
      useExistingCovers: coverStrategy === "existing",
      skipEpisodeCover: coverStrategy === "skip",
      existingCoversDir: existingCoversDir.trim() || "covers",
      coversOutputDir: coversOutDir,
      trailer: enableTrailer,
      trailerRatio,
      trailerCount: Math.max(1, Number(trailerCount || 1)),
      trailerMinSec: Math.max(5, Number(trailerMinSec || 15)),
      trailerMaxSec: Math.max(5, Number(trailerMinSec || 15)) + 15,
      trailerMode: "fixed",
      trailerOutputDir: trailerOutDir,
      promote: enablePromote,
      promoteRatio,
      promoteCount: Math.max(1, Number(promoteCount || 1)),
      promoteMinSec: Math.max(5, Number(promoteMinSec || 20)),
      promoteMaxSec: Math.max(5, Number(promoteMinSec || 20)) + 20,
      promoteMode: "range",
      promoteOutputDir: promoteOutDir,
      resume: resumeCheckpoint,
      interruptAfterSteps: 0,
    };

    // Sync wizard choices back into shared editStore workflowFields
    patchStore({
      workflowFields: {
        ...wfFields,
        title: dramaTitle.trim() || wfFields.title,
        inputDir: effectiveInputDir,
        makeSplit: true,
        splitMode: splitStrategy === "firstTen" ? "firstTen" : "legacy",
        firstTenMin: Math.max(60, Number(firstTenMinSec || 150)),
        episodeCount: epCountNum,
        coverStrategy,
        existingCoversDir: existingCoversDir.trim() || "covers",
        coversOutputDir: coversOutDir,
        splitOutputDir: splitOutDir,
        splitRatio: resolvedRatio,
        trailer: enableTrailer,
        trailerCount: Math.max(1, Number(trailerCount || 1)),
        trailerMinSec: Math.max(5, Number(trailerMinSec || 15)),
        trailerRatio,
        trailerOutputDir: trailerOutDir,
        promote: enablePromote,
        promoteCount: Math.max(1, Number(promoteCount || 1)),
        promoteMinSec: Math.max(5, Number(promoteMinSec || 20)),
        promoteRatio,
        promoteOutputDir: promoteOutDir,
        quality2k: is2k,
      },
    });

    appendLog(`准备启动全套成片输出：剧名「${resolvedTitle}」，策略 ${splitStrategy}，目标 ${epCountNum || "自动探测"} 集，画幅 ${aspectChoice}`);
    if (cropBlackBorders) appendLog("已启用黑边自动裁切核验标记");
    if (watermarkText.trim()) appendLog(`已记录水印标识：「${watermarkText.trim()}」`);
    if (customCoverFile) appendLog(`已指定自定义首帧图：${customCoverFile}`);

    // If user selected a single specific video with duration/scene/count strategy and wants exact VAD cuts, run flexible-split alongside
    const primarySingleVideo = selectedVideos.length === 1 ? selectedVideos[0] : "";
    const runExtraFlexibleSplitIfNeeded = async () => {
      // 主通道已导出成片时不再额外生成 vad_split 文件夹，避免重复文件
      if (!primarySingleVideo || splitStrategy === "firstTen" || exportMp4 || firstEpManual) return;
      try {
        appendLog(`同步调用自由分集 VAD 引擎对单视频 ${basenameOf(primarySingleVideo)} 执行精确分集切出…`);
        const splitRes = await api<{ ok?: boolean; result?: any }>("/api/v1/editing/flexible-split/execute", {
          method: "POST",
          body: {
            videoPath: primarySingleVideo,
            mode: splitStrategy,
            dramaTitle: resolvedTitle,
            startEpisodeNumber: 1,
            enableVad,
            targetDurationSec: Math.max(5, Number(targetSecPerEp || 90)),
            minTailSec: Math.max(0, Number(minTailSec || 15)),
            targetCount: epCountNum,
            sceneThreshold: Math.max(0.08, Math.min(0.9, Number(sceneThreshold || 0.32))),
            outputDir: `${normalizedBaseOut}/vad_split`,
            exportVideos: exportMp4,
            allowOverwrite: true,
          },
        });
        const vids: string[] = splitRes?.result?.videoOutputs || [];
        if (vids.length > 0) {
          setExtraSplitOutputs(vids);
          appendLog(`VAD 精确分集完成：额外输出 ${vids.length} 个独立 MP4 分集成片`);
        }
      } catch {
        /* 生产工作流主通道已保证输出，不阻断 */
      }
    };

    // Prefer real async job engine (/api/v1/editing/jobs/start kind="workflow") for live progress & logs
    try {
      const started = await api<{ ok?: boolean; job?: any }>("/api/v1/editing/jobs/start", {
        method: "POST",
        body: { kind: "workflow", payload: wfPayload },
      });
      if (started?.job?.id) {
        setActiveJob(started.job);
        appendLog(`已创建异步成片任务 #${started.job.id}，正在处理…`);
        const jobId = started.job.id;
        let lastLogCount = 0;

        pollTimerRef.current = window.setInterval(async () => {
          try {
            const detail = await api<{ ok?: boolean; job?: any }>(
              `/api/v1/editing/jobs/detail?jobId=${encodeURIComponent(jobId)}`,
              { skipAuthPrompt: true, skipLicensePrompt: true }
            );
            const job = detail?.job;
            if (!job) return;
            setActiveJob(job);
            const jobLogs: string[] = Array.isArray(job.logs) ? job.logs : [];
            if (jobLogs.length > lastLogCount) {
              const added = jobLogs.slice(lastLogCount);
              lastLogCount = jobLogs.length;
              added.forEach((l) => appendLog(l));
            }
            if (job.status === "completed") {
              stopPolling();
              const nextCp = job.result?.checkpoint;
              if (nextCp) {
                patchStore({ workflowCheckpoint: nextCp });
                addRecentPath(splitOutDir);
              }
              await runExtraFlexibleSplitIfNeeded();
              await loadSandboxFiles();
              markStepCompleted(6);
              appendLog(`全套成片全部输出完成（${nextCp?.completedCount ?? 0}/${nextCp?.totalCount ?? 0} 项已核验）`);
              toast.success(`全套成片输出完成！共核验 ${nextCp?.completedCount ?? 0} 项交付产物`);
            } else if (job.status === "failed" || job.status === "cancelled") {
              stopPolling();
              appendLog(job.status === "cancelled" ? "任务已取消" : `任务失败：${job.error || "未知错误"}`);
              if (job.status === "cancelled") toast.warning("成片输出任务已取消");
              else toast.error(job.error || "成片输出失败");
            }
          } catch {
            stopPolling();
          }
        }, 450);
        return;
      }
    } catch {
      /* 异步路由不可用时自动平滑回退同步 /api/v1/editing/workflow/run */
    }

    const res = await task.run(
      "wizard-run",
      "一键输出全套成片",
      () => api<{ checkpoint?: any }>("/api/v1/editing/workflow/run", { method: "POST", body: wfPayload }),
      {
        success: (r) =>
          `全套成片输出完成：已核验 ${r.checkpoint?.completedCount ?? 0}/${r.checkpoint?.totalCount ?? 0} 项交付产物`,
      }
    );
    if (res?.checkpoint) {
      patchStore({ workflowCheckpoint: res.checkpoint });
      addRecentPath(splitOutDir);
      await runExtraFlexibleSplitIfNeeded();
      await loadSandboxFiles();
      markStepCompleted(6);
      appendLog(`同步输出完成：已核验 ${res.checkpoint.completedCount}/${res.checkpoint.totalCount} 项`);
    }
  };

  // Combine checkpoint outputs & extra VAD split outputs into a clean clickable episode output list
  const outputEpisodes = useMemo<WizardOutputEpisode[]>(() => {
    const rows: WizardOutputEpisode[] = [];
    const seenMp4 = new Set<string>();
    const stepsList: any[] = cp?.steps || [];
    stepsList.forEach((st, idx) => {
      if (st.mp4Path) seenMp4.add(st.mp4Path);
      rows.push({
        key: `${st.lane}-${st.outputPath || idx}-${idx}`,
        lane: st.lane || "split",
        label: st.label || `产物 #${idx + 1}`,
        ratio: st.ratio,
        resolution: st.width && st.height ? `${st.width}×${st.height}` : undefined,
        mp4Path: st.mp4Path || undefined,
        outputPath: st.outputPath || undefined,
        durationSec: st.verifiedDurationSec ? Number(st.verifiedDurationSec) : undefined,
        verifyMethod: st.verifyMethod,
        completed: Boolean(st.completed),
      });
    });
    extraSplitOutputs.forEach((vp, idx) => {
      if (seenMp4.has(vp)) return;
      rows.push({
        key: `vad-${vp}-${idx}`,
        lane: "vad_split",
        label: basenameOf(vp),
        ratio: aspectChoice,
        mp4Path: vp,
        outputPath: vp,
        verifyMethod: "ffmpeg_vad",
        completed: true,
      });
    });
    return rows;
  }, [cp, extraSplitOutputs, aspectChoice]);

  const isJobRunning = Boolean(activeJob && (activeJob.status === "queued" || activeJob.status === "running"));
  const cpTotal = Number(cp?.totalCount || 0);
  const cpDone = Number(cp?.completedCount || 0);
  const liveProgressPct = isJobRunning
    ? Number(activeJob?.progress || 10)
    : cpTotal > 0
      ? Math.round((cpDone / cpTotal) * 100)
      : 0;

  const strategyTitle = STRATEGY_CARDS.find((c) => c.value === splitStrategy)?.title || splitStrategy;
  const aspectTitle = ASPECT_CARDS.find((c) => c.value === aspectChoice)?.title || aspectChoice;
  const coverTitle =
    coverStrategy === "generate"
      ? "自动抽帧生成封面"
      : coverStrategy === "existing"
        ? "使用自定义首帧图"
        : "跳过封面生成";

  const laneBadgeText = (lane: string) => {
    if (lane === "split" || lane === "vad_split") return "分集成片";
    if (lane === "covers") return "剧集封面";
    if (lane === "trailer") return "预告片";
    if (lane === "promote") return "推剧高光";
    return lane;
  };

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="智能分集"
        description="全屏一站式短剧分集与成片工作台：6 步引导式全套成片向导、全模式自由分集与剪映母草稿直接分集"
        badge={
          <Badge tone="accent">
            {hubMode === "wizard"
              ? `全套成片 · 第 ${step}/6 步`
              : hubMode === "flexible"
                ? "自由分集"
                : "草稿分集"}
          </Badge>
        }
      />

      <div className={s.modeBar} role="tablist" aria-label="智能分集模式切换">
        {HUB_MODES.map((m) => {
          const Icon = m.Icon;
          const active = hubMode === m.value;
          return (
            <button
              key={m.value}
              type="button"
              role="tab"
              aria-selected={active}
              className={clsx(s.modeCard, active && s.modeCardActive)}
              onClick={() => setHubMode(m.value)}
            >
              <span className={s.modeCardIcon}>
                <Icon size={18} />
              </span>
              <span className={s.modeCardText}>
                <span className={s.modeCardTitle}>{m.title}</span>
                <span className={s.modeCardDesc}>{m.desc}</span>
              </span>
            </button>
          );
        })}
      </div>

      {/* ====================================================================
          MODE 1: 全套成片 (6 步可视化向导)
         ==================================================================== */}
      {hubMode === "wizard" && (
        <div className="hh-col hh-gap-4">
          <TaskStatusPanel task={task} />

          {/* 6-Step Strictly Gated Stepper (Item 24: must complete current step before advancing) */}
          <div className={s.wizardStepper} role="tablist" aria-label="全套成片六步向导（按步骤顺序解锁）">
            {WIZARD_STEPS.map((st) => {
              const isActive = step === st.step;
              const isDone = completedSet.has(st.step);
              const isLocked = st.step > maxUnlockedStep;
              return (
                <button
                  key={st.step}
                  type="button"
                  role="tab"
                  aria-selected={isActive}
                  aria-disabled={isLocked}
                  title={
                    isLocked
                      ? `请先完成第 ${maxUnlockedStep} 步「${WIZARD_STEPS[maxUnlockedStep - 1]?.title || ""}」`
                      : st.title
                  }
                  className={clsx(
                    s.wizardStepPill,
                    isActive && s.wizardStepActive,
                    isDone && !isActive && s.wizardStepDone,
                    isLocked && s.wizardStepLocked
                  )}
                  onClick={() => handleWizardStepClick(st.step)}
                >
                  <span className={s.wizardStepBadge}>
                    {isLocked ? <Lock size={12} /> : isDone ? <Check size={13} /> : st.step}
                  </span>
                  <span className={s.wizardStepText}>
                    <span className={s.wizardStepLabel}>{st.short}</span>
                    <span className={s.wizardStepIdx}>
                      {isActive ? "进行中" : isDone ? "已完成" : isLocked ? "待解锁" : `第 ${st.step} 步`}
                    </span>
                  </span>
                </button>
              );
            })}
          </div>

          {/* ------------------------------------------------ Step 1: Import media & drama metadata */}
          {step === 1 && (
            <Panel
              title="第 1 步 · 导入素材与剧集信息"
              icon={<FolderOpen />}
              subtitle="支持选择本机/服务器视频目录、点选已有沙箱视频或直接上传视频素材"
              actions={
                <div className="hh-row hh-gap-2">
                  <InlineMediaUploadButton
                    label="上传视频素材"
                    subdir="media"
                    accept=".mp4,.mov,.m4v,.mkv,.webm"
                    onUploaded={(first, all) => {
                      setSelectedVideos((prev) => Array.from(new Set([...prev, ...all])));
                      if (first.includes("/")) {
                        setInputDir(first.split("/").slice(0, -1).join("/") || "media");
                      }
                      void loadSandboxFiles();
                    }}
                  />
                  <Button size="sm" icon={<RefreshCw />} loading={loadingSandbox} onClick={() => void loadSandboxFiles()}>
                    刷新素材列表
                  </Button>
                </div>
              }
            >
              <div className={s.formStack}>
                <FormGrid cols={3}>
                  <Field label="剧集名称" required hint="用于成片及草稿命名">
                    <Input
                      value={dramaTitle}
                      onChange={(e) => setDramaTitle(e.target.value)}
                      placeholder="例如：风雪长歌"
                    />
                  </Field>
                  <Field label="季数 / 批次标记" hint="如 第1季、S01、海外版（可留空）">
                    <Input
                      value={season}
                      onChange={(e) => setSeason(e.target.value)}
                      placeholder="第1季"
                    />
                  </Field>
                  <Field label="总输出根目录" hint="自动在下方生成 split / covers / trailer / promote">
                    <SandboxPathInput
                      mode="folder"
                      value={outputBaseDir}
                      onChange={setOutputBaseDir}
                      title="选择全套成片输出根目录"
                    />
                  </Field>
                </FormGrid>

                <Field
                  label="源视频素材文件夹"
                  hint="批量扫描该目录下的全部视频文件（按自然章节顺序排序）"
                >
                  <SandboxPathInput
                    mode="folder"
                    value={inputDir}
                    onChange={setInputDir}
                    title="选择源视频素材文件夹"
                  />
                </Field>

                <Field
                  label={`或从工作区已上传视频中勾选指定视频（已选 ${selectedVideos.length} 个，共 ${sandboxVideos.length} 个可用）`}
                  hint="未勾选时默认自动处理上方目录中的全部视频文件"
                >
                  {sandboxVideos.length === 0 ? (
                    <Alert tone="info" title="当前工作区暂无已上传视频">
                      可直接点击上方「上传视频素材」上传 MP4/MOV/MKV，或在上方「源视频素材文件夹」选择本机视频目录。
                    </Alert>
                  ) : (
                    <div className={s.chips}>
                      {sandboxVideos.map((v) => {
                        const checked = selectedVideos.includes(v.displayPath);
                        return (
                          <Tag
                            key={v.displayPath}
                            active={checked}
                            onClick={() => toggleSelectedVideo(v.displayPath)}
                          >
                            {v.name}
                            {v.sizeBytes ? ` (${formatSize(v.sizeBytes)})` : ""}
                          </Tag>
                        );
                      })}
                    </div>
                  )}
                </Field>

                <div className={s.wizardFooter}>
                  <span className="hh-xs hh-muted">
                    输出目录预览：<code className="hh-mono">{splitOutDir}</code>
                  </span>
                  <Button variant="primary" iconRight={<ArrowRight />} onClick={() => completeAndAdvance(1, 2)}>
                    完成本步并继续 · 选择分集策略
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {/* ------------------------------------------------ Step 2: Split strategy */}
          {step === 2 && (
            <Panel
              title="第 2 步 · 分集策略自由选择"
              icon={<Split />}

              actions={
                <Button size="sm" variant="soft" icon={<Play />} loading={task.isBusy("wizard-plan")} onClick={() => void previewSplitPlan()}>
                  预演分集切点
                </Button>
              }
            >
              <div className={s.formStack}>
                <div className={s.choiceGrid}>
                  {STRATEGY_CARDS.map((card) => {
                    const Icon = card.Icon;
                    const active = splitStrategy === card.value;
                    return (
                      <button
                        key={card.value}
                        type="button"
                        className={clsx(s.choiceCard, active && s.choiceCardActive)}
                        onClick={() => setSplitStrategy(card.value)}
                      >
                        <div className={s.choiceHead}>
                          <span className="hh-row hh-gap-2" style={{ alignItems: "center" }}>
                            <Icon size={16} />
                            <span>{card.title}</span>
                          </span>
                          <Badge tone={active ? "accent" : "neutral"}>{card.badge}</Badge>
                        </div>
                        <div className={s.choiceDesc}>{card.desc}</div>
                      </button>
                    );
                  })}
                </div>

                {splitStrategy === "by_duration" && (
                  <FormGrid cols={3}>
                    <Field label="每集目标时长 (秒)">
                      <div className="hh-col hh-gap-2">
                        <Input
                          type="number"
                          min={10}
                          max={3600}
                          mono
                          value={targetSecPerEp}
                          onChange={(e) => setTargetSecPerEp(e.target.value)}
                        />
                        <div className={s.chips}>
                          {QUICK_TARGET_SECONDS.map((sec) => (
                            <Tag
                              key={sec}
                              active={Number(targetSecPerEp) === sec}
                              onClick={() => setTargetSecPerEp(String(sec))}
                            >
                              {sec}s
                            </Tag>
                          ))}
                        </div>
                      </div>
                    </Field>
                    <Field label="尾集最短保护 (秒)" hint="片尾不足此时长自动并入上一集">
                      <Input
                        type="number"
                        min={0}
                        max={300}
                        mono
                        value={minTailSec}
                        onChange={(e) => setMinTailSec(e.target.value)}
                      />
                    </Field>
                    <Field label="集数（可留空）" hint="留空自动探测">
                      <Input
                        type="number"
                        min={1}
                        max={200}
                        mono
                        value={episodeCount}
                        placeholder="留空自动探测"
                        onChange={(e) => setEpisodeCount(e.target.value)}
                      />
                    </Field>
                  </FormGrid>
                )}

                {splitStrategy === "by_count" && (
                  <FormGrid cols={2}>
                    <Field label="总集数（可留空）" hint="留空自动探测；填写则按全片时长均衡切分">
                      <Input
                        type="number"
                        min={1}
                        max={200}
                        mono
                        value={episodeCount}
                        placeholder="留空自动探测"
                        onChange={(e) => setEpisodeCount(e.target.value)}
                      />
                    </Field>
                    <Field label="参考单集时长提示">
                      <div className="hh-xs hh-muted" style={{ paddingTop: 8 }}>
                        {episodeCount.trim() ? (
                          <>将根据源视频实际时长均分为 <strong>{Math.max(1, Number(episodeCount))}</strong> 集，并避开人声说话中间点。</>
                        ) : (
                          <>未填写集数：将按源视频自动探测（多个视频一集一个，单个长视频约 90 秒一集）。</>
                        )}
                      </div>
                    </Field>
                  </FormGrid>
                )}

                {splitStrategy === "by_scene" && (
                  <FormGrid cols={3}>
                    <Field label="镜头转场灵敏度 (0.1~0.8)" hint="值越小对镜头切换越敏感，默认 0.32">
                      <Input
                        type="number"
                        step="0.02"
                        min={0.08}
                        max={0.9}
                        mono
                        value={sceneThreshold}
                        onChange={(e) => setSceneThreshold(e.target.value)}
                      />
                    </Field>
                    <Field label="单集参考最短时长 (秒)">
                      <Input
                        type="number"
                        min={10}
                        max={1800}
                        mono
                        value={targetSecPerEp}
                        onChange={(e) => setTargetSecPerEp(e.target.value)}
                      />
                    </Field>
                    <Field label="集数（可留空）" hint="留空自动探测">
                      <Input
                        type="number"
                        min={1}
                        max={200}
                        mono
                        value={episodeCount}
                        placeholder="留空自动探测"
                        onChange={(e) => setEpisodeCount(e.target.value)}
                      />
                    </Field>
                  </FormGrid>
                )}

                {splitStrategy === "firstTen" && (
                  <FormGrid cols={2}>
                    <Field label="前 10 集加长目标时长 (秒)" hint="前 10 集自动加长留存，第 11 集起回归标准节奏">
                      <div className="hh-col hh-gap-2">
                        <Input
                          type="number"
                          min={90}
                          max={600}
                          mono
                          value={firstTenMinSec}
                          onChange={(e) => setFirstTenMinSec(e.target.value)}
                        />
                        <div className={s.chips}>
                          {[120, 150, 180].map((sec) => (
                            <Tag
                              key={sec}
                              active={Number(firstTenMinSec) === sec}
                              onClick={() => setFirstTenMinSec(String(sec))}
                            >
                              {sec}s ({Math.round((sec / 60) * 10) / 10} 分钟)
                            </Tag>
                          ))}
                        </div>
                      </div>
                    </Field>
                    <Field label="总集数（可留空）" hint="留空自动探测">
                      <Input
                        type="number"
                        min={1}
                        max={200}
                        mono
                        value={episodeCount}
                        placeholder="留空自动探测"
                        onChange={(e) => setEpisodeCount(e.target.value)}
                      />
                    </Field>
                  </FormGrid>
                )}

                <Switch label="切点避开说话中间" checked={enableVad} onChange={setEnableVad} />

                <Switch
                  label="第 1 集已经手动剪好（不再切第 1 集）"
                  checked={firstEpManual}
                  onChange={setFirstEpManual}
                />
                {firstEpManual && (
                  <Field label="手动剪好的第 1 集" hint="第 1 集直接用这个文件，其余集从原片第 1 集之后接着分">
                    <SandboxPathInput
                      mode="file"
                      filters={VIDEO_FILE_FILTERS}
                      value={firstEpPath}
                      onChange={setFirstEpPath}
                      title="选择第 1 集视频"
                      placeholder="选择第 1 集视频文件"
                    />
                  </Field>
                )}

                {planPreview && (
                  <Alert
                    tone="success"
                    icon={<CheckCircle2 />}
                    title={`切点预演结果：共 ${planPreview.episodeCount} 集 · 总时长 ${Number(planPreview.totalDurationSec || 0).toFixed(1)}s · 对白保护 ${planPreview.dialogueProtectedCount ?? 0} 处`}
                  >
                    <div className={s.chips} style={{ marginTop: 4 }}>
                      {(planPreview.episodes || []).slice(0, 12).map((ep: any) => (
                        <Badge key={ep.episodeNumber} tone="info">
                          第{ep.episodeNumber}集 {ep.startTimecode}~{ep.endTimecode} ({Number(ep.durationSec || 0).toFixed(1)}s)
                        </Badge>
                      ))}
                      {(planPreview.episodes || []).length > 12 && (
                        <Badge>… 共 {planPreview.episodes.length} 集</Badge>
                      )}
                    </div>
                  </Alert>
                )}

                <div className={s.wizardFooter}>
                  <Button icon={<ArrowLeft />} onClick={() => setStep(1)}>
                    上一步
                  </Button>
                  <Button variant="primary" iconRight={<ArrowRight />} onClick={() => completeAndAdvance(2, 3)}>
                    完成本步并继续 · 画幅比例与字幕样式
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {/* ------------------------------------------------ Step 3: Aspect ratio, borders & subtitle */}
          {step === 3 && (
            <Panel
              title="第 3 步 · 画幅比例与字幕样式"
              icon={<Subtitles />}
              subtitle={`当前 M27 字幕样式预设：${styleConfig.line1.fontFamily} ${styleConfig.line1.fontSize}pt / ${styleConfig.line2.fontFamily} ${styleConfig.line2.fontSize}pt`}
            >
              <div className={s.formStack}>
                <div className={s.choiceGrid}>
                  {ASPECT_CARDS.map((card) => {
                    const active = aspectChoice === card.value;
                    return (
                      <button
                        key={card.value}
                        type="button"
                        className={clsx(s.choiceCard, active && s.choiceCardActive)}
                        onClick={() => setAspectChoice(card.value)}
                      >
                        <div className={s.choiceHead}>
                          <span>{card.title}</span>
                          <Badge tone={active ? "accent" : "neutral"}>{card.sub}</Badge>
                        </div>
                        <div className={s.choiceDesc}>{card.desc}</div>
                      </button>
                    );
                  })}
                </div>

                <FormGrid cols={2}>
                  <Field label="字幕烧录策略">
                    <div className={s.choiceGrid} style={{ gridTemplateColumns: "1fr 1fr" }}>
                      <button
                        type="button"
                        className={clsx(s.choiceCard, subtitleMode === "burn" && s.choiceCardActive)}
                        onClick={() => setSubtitleMode("burn")}
                      >
                        <div className={s.choiceHead}>
                          <span>烧录 M27 样式字幕</span>
                        </div>
                        <div className={s.choiceDesc}>自动套用当前双行独立高度字幕样式</div>
                      </button>
                      <button
                        type="button"
                        className={clsx(s.choiceCard, subtitleMode === "clean" && s.choiceCardActive)}
                        onClick={() => setSubtitleMode("clean")}
                      >
                        <div className={s.choiceHead}>
                          <span>保持纯净无字幕</span>
                        </div>
                        <div className={s.choiceDesc}>仅导出干净画面，适合后续统一压制</div>
                      </button>
                    </div>
                  </Field>

                  <Field label="画质码率预设">
                    <Select
                      value={bitratePreset}
                      onChange={(e) => setBitratePreset(e.target.value as BitratePreset)}
                      options={[
                        { value: "2k_ultra", label: "2K 超清画布（高码率推荐 · 投流成片）" },
                        { value: "1080p_std", label: "1080P 高清标准（平衡画质与体积）" },
                        { value: "compact_fast", label: "轻量极速压缩（适合快速审片预览）" },
                      ]}
                    />
                  </Field>
                </FormGrid>

                <FormGrid cols={2}>
                  <Field label="可选角标水印文案" hint="留空则不叠加水印">
                    <Input
                      value={watermarkText}
                      onChange={(e) => setWatermarkText(e.target.value)}
                      placeholder="例如：花花短剧出品（可选）"
                    />
                  </Field>
                  <Field label="黑边智能裁切" hint="成片自动检测并切除上下/左右多余纯黑边">
                    <div style={{ paddingTop: 6 }}>
                      <Switch
                        label="开启黑边自动裁切（全画幅铺满输出）"
                        checked={cropBlackBorders}
                        onChange={setCropBlackBorders}
                      />
                    </div>
                  </Field>
                </FormGrid>

                <div className={s.wizardFooter}>
                  <Button icon={<ArrowLeft />} onClick={() => setStep(2)}>
                    上一步
                  </Button>
                  <Button variant="primary" iconRight={<ArrowRight />} onClick={() => completeAndAdvance(3, 4)}>
                    完成本步并继续 · 封面与首帧策略
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {/* ------------------------------------------------ Step 4: Cover & first frame */}
          {step === 4 && (
            <Panel
              title="第 4 步 · 封面与首帧策略"
              icon={<ImagePlus />}
              subtitle="自动抽帧生成编号封面、复用自定义首帧图或跳过封面直出成片"
              actions={
                <InlineMediaUploadButton
                  label="上传封面/首帧图"
                  subdir="covers"
                  accept=".png,.jpg,.jpeg,.webp,.bmp"
                  onUploaded={(first) => {
                    setCustomCoverFile(first);
                    setCoverStrategy("existing");
                    if (first.includes("/")) {
                      setExistingCoversDir(first.split("/").slice(0, -1).join("/") || "covers");
                    }
                    void loadSandboxFiles();
                  }}
                />
              }
            >
              <div className={s.formStack}>
                <div className={s.choiceGrid}>
                  <button
                    type="button"
                    className={clsx(s.choiceCard, coverStrategy === "generate" && s.choiceCardActive)}
                    onClick={() => setCoverStrategy("generate")}
                  >
                    <div className={s.choiceHead}>
                      <span>自动抽帧生成封面</span>
                      <Badge tone={coverStrategy === "generate" ? "accent" : "neutral"}>推荐</Badge>
                    </div>
                    <div className={s.choiceDesc}>
                      从视频里截一帧做每集封面，也可以用 PSD 模板。
                    </div>
                  </button>

                  <button
                    type="button"
                    className={clsx(s.choiceCard, coverStrategy === "existing" && s.choiceCardActive)}
                    onClick={() => setCoverStrategy("existing")}
                  >
                    <div className={s.choiceHead}>
                      <span>使用自定义首帧图</span>
                      <Badge tone={coverStrategy === "existing" ? "accent" : "neutral"}>精准替换</Badge>
                    </div>
                    <div className={s.choiceDesc}>
                      按集数自动配对已有封面文件夹或直接指定上传的首帧图，无残影注入每集第 1 帧。
                    </div>
                  </button>

                  <button
                    type="button"
                    className={clsx(s.choiceCard, coverStrategy === "skip" && s.choiceCardActive)}
                    onClick={() => setCoverStrategy("skip")}
                  >
                    <div className={s.choiceHead}>
                      <span>跳过封面生成</span>
                      <Badge tone="neutral">极速</Badge>
                    </div>
                    <div className={s.choiceDesc}>
                      不添加剧集封面与首帧贴片，直接以最快速度完成分集成片裁剪。
                    </div>
                  </button>
                </div>

                {coverStrategy === "generate" && (
                  <>
                    {toolsEnv && (
                      <Alert
                        tone={toolsEnv.photoshop?.available ? "success" : "info"}
                        title={
                          toolsEnv.photoshop?.available
                            ? "已找到 Photoshop，可以用 PSD 模板出封面"
                            : "没有 Photoshop 时会自动从视频截图做封面"
                        }
                      />
                    )}
                    <FormGrid cols={3}>
                      <Field label="PSD 模板文件（可选）">
                        <SandboxPathInput
                          mode="file"
                          filters={PSD_FILE_FILTERS}
                          value={psdTemplatePath}
                          onChange={setPsdTemplatePath}
                          title="选择 Photoshop 封面模板 (*.psd)"
                          placeholder="可选：留空则自动截图"
                        />
                      </Field>
                      <Field label="PSD 集数文字图层名">
                        <Input value={psdLayerName} onChange={(e) => setPsdLayerName(e.target.value)} placeholder="集数" />
                      </Field>
                      <Field label="Photoshop.exe 路径（可选）">
                        <SandboxPathInput
                          mode="file"
                          filters={EXE_FILE_FILTERS}
                          value={photoshopPath}
                          onChange={setPhotoshopPath}
                          title="选择 Photoshop.exe"
                          placeholder="自动探测"
                        />
                      </Field>
                    </FormGrid>
                  </>
                )}

                {coverStrategy === "existing" && (
                  <div className={s.formStack}>
                    <Field label="自定义首帧封面文件夹" hint="按文件名前导集数自动与每集匹配">
                      <SandboxPathInput
                        mode="folder"
                        value={existingCoversDir}
                        onChange={setExistingCoversDir}
                        title="选择自定义首帧封面文件夹"
                      />
                    </Field>
                    {sandboxCovers.length > 0 && (
                      <Field label="或快速选用工作区封面图">
                        <div className={s.chips}>
                          {sandboxCovers.map((img) => (
                            <Tag
                              key={img.displayPath}
                              active={customCoverFile === img.displayPath}
                              onClick={() => setCustomCoverFile(img.displayPath)}
                            >
                              {img.name}
                            </Tag>
                          ))}
                        </div>
                      </Field>
                    )}
                  </div>
                )}

                <div className={s.wizardFooter}>
                  <Button icon={<ArrowLeft />} onClick={() => setStep(3)}>
                    上一步
                  </Button>
                  <Button variant="primary" iconRight={<ArrowRight />} onClick={() => completeAndAdvance(4, 5)}>
                    完成本步并继续 · 预告片与交付通道
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {/* ------------------------------------------------ Step 5: Trailer & delivery channels */}
          {step === 5 && (
            <Panel
              title="第 5 步 · 预告片与交付通道（可选开关）"
              icon={<Sliders />}
              subtitle="按需开启预告片、推剧高光、剪映草稿自动导出及统一文件命名规范"
            >
              <div className={s.formStack}>
                <div className={s.splitHost}>
                  <div className={s.splitHalf}>
                    <div className={clsx(s.lane, enableTrailer ? s.laneOn : s.laneOff)}>
                      <div className={s.laneHead}>
                        <div className={s.laneTitle}>
                          <span className={s.laneIdx}>预</span>
                          <span>预告片 / 先导片剪辑</span>
                        </div>
                        <Switch checked={enableTrailer} onChange={setEnableTrailer} />
                      </div>
                      <FormGrid cols={2}>
                        <Field label="预告画幅">
                          <Select
                            size="sm"
                            disabled={!enableTrailer}
                            value={trailerRatio}
                            options={TRAILER_RATIO_OPTIONS}
                            onChange={(e) => setTrailerRatio(e.target.value)}
                          />
                        </Field>
                        <Field label="生成条数">
                          <Input
                            size="sm"
                            type="number"
                            min={1}
                            max={20}
                            disabled={!enableTrailer}
                            value={trailerCount}
                            onChange={(e) => setTrailerCount(e.target.value)}
                          />
                        </Field>
                      </FormGrid>
                      <Field label="预告片最短时长 (秒)">
                        <Input
                          size="sm"
                          type="number"
                          min={5}
                          max={300}
                          disabled={!enableTrailer}
                          value={trailerMinSec}
                          onChange={(e) => setTrailerMinSec(e.target.value)}
                        />
                      </Field>
                    </div>

                    <div className={clsx(s.lane, enablePromote ? s.laneOn : s.laneOff)}>
                      <div className={s.laneHead}>
                        <div className={s.laneTitle}>
                          <span className={s.laneIdx}>推</span>
                          <span>推剧高光素材剪辑</span>
                        </div>
                        <Switch checked={enablePromote} onChange={setEnablePromote} />
                      </div>
                      <FormGrid cols={2}>
                        <Field label="推剧画幅">
                          <Select
                            size="sm"
                            disabled={!enablePromote}
                            value={promoteRatio}
                            options={TRAILER_RATIO_OPTIONS}
                            onChange={(e) => setPromoteRatio(e.target.value)}
                          />
                        </Field>
                        <Field label="生成条数">
                          <Input
                            size="sm"
                            type="number"
                            min={1}
                            max={20}
                            disabled={!enablePromote}
                            value={promoteCount}
                            onChange={(e) => setPromoteCount(e.target.value)}
                          />
                        </Field>
                      </FormGrid>
                      <Field label="高光片最短时长 (秒)">
                        <Input
                          size="sm"
                          type="number"
                          min={5}
                          max={300}
                          disabled={!enablePromote}
                          value={promoteMinSec}
                          onChange={(e) => setPromoteMinSec(e.target.value)}
                        />
                      </Field>
                    </div>
                  </div>
                </div>

                <FormGrid cols={2}>
                  <Field label="成片集数命名模板">
                    <div className={s.choiceGrid} style={{ gridTemplateColumns: "1fr 1fr" }}>
                      <button
                        type="button"
                        className={clsx(s.choiceCard, namingPattern === "cn_ep" && s.choiceCardActive)}
                        onClick={() => setNamingPattern("cn_ep")}
                      >
                        <div className={s.choiceHead}>
                          <span>中文集号（第01集）</span>
                        </div>
                        <div className={s.choiceDesc}>
                          示例：{dramaTitle || "风雪长歌"}-第01集.mp4
                        </div>
                      </button>
                      <button
                        type="button"
                        className={clsx(s.choiceCard, namingPattern === "en_ep" && s.choiceCardActive)}
                        onClick={() => setNamingPattern("en_ep")}
                      >
                        <div className={s.choiceHead}>
                          <span>国际编号（EP01）</span>
                        </div>
                        <div className={s.choiceDesc}>
                          示例：{dramaTitle || "风雪长歌"}_EP-第01集.mp4
                        </div>
                      </button>
                    </div>
                  </Field>

                  <Field label="交付通道开关">
                    <div className="hh-col hh-gap-3" style={{ paddingTop: 4 }}>
                      <Switch
                        label="额外导出每集剪映草稿文件夹（默认关闭，只要成片可不开）"
                        checked={exportJianyingDraft}
                        onChange={setExportJianyingDraft}
                      />
                      <Switch
                        label="导出 MP4 成片"
                        checked={exportMp4}
                        onChange={setExportMp4}
                      />
                    </div>
                  </Field>
                </FormGrid>

                <div className={s.wizardFooter}>
                  <Button icon={<ArrowLeft />} onClick={() => setStep(4)}>
                    上一步
                  </Button>
                  <Button variant="primary" iconRight={<ArrowRight />} onClick={() => completeAndAdvance(5, 6)}>
                    完成本步并继续 · 核对清单与一键输出
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {/* ------------------------------------------------ Step 6: Checklist & Execute & Live Output */}
          {step === 6 && (
            <div className="hh-col hh-gap-4">
              <Panel
                title="第 6 步 · 核对清单与一键输出成片"
                icon={<Rocket />}
                subtitle="确认以下 5 步配置无误后即可一键全自动输出，也可随时点击任意步骤卡片返回微调"
                actions={
                  <Button size="sm" icon={<RefreshCw />} onClick={() => void inspectCheckpoint()}>
                    检查断点存档
                  </Button>
                }
              >
                <div className={s.formStack}>
                  <div className={s.summaryGrid}>
                    <div className={s.summaryItem}>
                      <div className={s.summaryItemHead}>
                        <span>1. 素材与剧集信息</span>
                        <Button size="sm" variant="ghost" onClick={() => setStep(1)}>
                          修改
                        </Button>
                      </div>
                      <div className={s.summaryItemVal}>
                        <strong>{dramaTitle || "未命名剧集"}</strong> {season ? `· ${season}` : ""}
                        <div className="hh-xs hh-muted hh-mono" style={{ marginTop: 4 }}>
                          源目录：{inputDir || "media"}
                          {selectedVideos.length > 0 ? `（已指定 ${selectedVideos.length} 个视频）` : ""}
                        </div>
                        <div className="hh-xs hh-muted hh-mono">输出根目录：{normalizedBaseOut}</div>
                      </div>
                    </div>

                    <div className={s.summaryItem}>
                      <div className={s.summaryItemHead}>
                        <span>2. 分集策略</span>
                        <Button size="sm" variant="ghost" onClick={() => setStep(2)}>
                          修改
                        </Button>
                      </div>
                      <div className={s.summaryItemVal}>
                        <strong>{strategyTitle}</strong>
                        <div className="hh-xs hh-muted" style={{ marginTop: 4 }}>
                          {splitStrategy === "by_duration" && `每集 ${targetSecPerEp}s · 尾集保护 ${minTailSec}s`}
                          {splitStrategy === "by_count" && `固定切分为 ${episodeCount || "自动探测"} 集`}
                          {splitStrategy === "by_scene" && `转场阈值 ${sceneThreshold} · 最短 ${targetSecPerEp}s`}
                          {splitStrategy === "firstTen" && `前10集 ≥ ${firstTenMinSec}s · 共 ${episodeCount || "自动探测"} 集`}
                          {enableVad ? " · VAD 防切嘴开启" : ""}
                        </div>
                      </div>
                    </div>

                    <div className={s.summaryItem}>
                      <div className={s.summaryItemHead}>
                        <span>3. 画幅比例与字幕</span>
                        <Button size="sm" variant="ghost" onClick={() => setStep(3)}>
                          修改
                        </Button>
                      </div>
                      <div className={s.summaryItemVal}>
                        <strong>{aspectTitle}</strong> · {bitratePreset === "2k_ultra" ? "2K 超清" : bitratePreset === "1080p_std" ? "1080P 高清" : "轻量压缩"}
                        <div className="hh-xs hh-muted" style={{ marginTop: 4 }}>
                          {subtitleMode === "burn" ? "烧录 M27 双行字幕" : "保持纯净无字幕"}
                          {cropBlackBorders ? " · 黑边自动裁切" : ""}
                          {watermarkText.trim() ? ` · 水印「${watermarkText.trim()}」` : ""}
                        </div>
                      </div>
                    </div>

                    <div className={s.summaryItem}>
                      <div className={s.summaryItemHead}>
                        <span>4. 封面与首帧</span>
                        <Button size="sm" variant="ghost" onClick={() => setStep(4)}>
                          修改
                        </Button>
                      </div>
                      <div className={s.summaryItemVal}>
                        <strong>{coverTitle}</strong>
                        <div className="hh-xs hh-muted hh-mono" style={{ marginTop: 4 }}>
                          {coverStrategy === "existing"
                            ? customCoverFile || existingCoversDir
                            : coverStrategy === "generate"
                              ? psdTemplatePath || "自动截图"
                              : "不生成封面"}
                        </div>
                      </div>
                    </div>

                    <div className={s.summaryItem}>
                      <div className={s.summaryItemHead}>
                        <span>5. 预告片与交付通道</span>
                        <Button size="sm" variant="ghost" onClick={() => setStep(5)}>
                          修改
                        </Button>
                      </div>
                      <div className={s.summaryItemVal}>
                        <div className={s.chips}>
                          <Badge tone="accent">{namingPattern === "cn_ep" ? "第01集命名" : "EP01命名"}</Badge>
                          {exportMp4 && <Badge tone="success">MP4 成片</Badge>}
                          {exportJianyingDraft && <Badge tone="info">剪映草稿</Badge>}
                          {enableTrailer && <Badge>预告 {trailerCount} 条 ({trailerRatio})</Badge>}
                          {enablePromote && <Badge>推剧 {promoteCount} 条 ({promoteRatio})</Badge>}
                        </div>
                      </div>
                    </div>
                  </div>

                  {/* Checkpoint resume toggle + Big Primary Execute CTA */}
                  <div
                    className="hh-row hh-row-wrap hh-between hh-gap-3"
                    style={{
                      padding: "14px 16px",
                      borderRadius: "var(--r-md)",
                      border: "1px solid color-mix(in srgb, var(--accent) 32%, var(--border))",
                      background: "color-mix(in srgb, var(--accent) 7%, var(--surface))",
                    }}
                  >
                    <div className="hh-col hh-gap-1">
                      <Switch
                        label={
                          cp?.canResume
                            ? `断点续作（检测到未完成存档 ${cpDone}/${cpTotal}，自动跳过已核验剧集）`
                            : "继续上次（已做好的集会跳过）"
                        }
                        checked={resumeCheckpoint}
                        onChange={setResumeCheckpoint}
                      />
                      {cp?.checkpointPath && (
                        <span className="hh-xs hh-muted hh-mono">断点存档：{cp.checkpointPath}</span>
                      )}
                    </div>

                    <div className="hh-row hh-gap-2">
                      <Button icon={<ArrowLeft />} disabled={isJobRunning} onClick={() => setStep(5)}>
                        返回调整
                      </Button>
                      {isJobRunning ? (
                        <Button variant="danger" size="lg" icon={<Square />} onClick={() => void cancelRunningJob()}>
                          取消输出 ({liveProgressPct}%)
                        </Button>
                      ) : (
                        <Button
                          variant="primary"
                          size="lg"
                          icon={<Rocket />}
                          loading={task.isBusy("wizard-run")}
                          onClick={() => void executeWizardProduction()}
                        >
                          开始一键输出成片
                        </Button>
                      )}
                    </div>
                  </div>

                  {/* Live progress bar & logs */}
                  {(isJobRunning || liveLogs.length > 0 || cpTotal > 0) && (
                    <div className="hh-col hh-gap-2">
                      <div className="hh-row hh-between hh-xs">
                        <span className="hh-strong">
                          {isJobRunning
                            ? activeJob?.stage || "正在输出成片…"
                            : cpTotal > 0
                              ? `最近一次产出进度：${cpDone} / ${cpTotal} 项已完成核验`
                              : "执行日志"}
                        </span>
                        <span className="hh-mono">{liveProgressPct}%</span>
                      </div>
                      <Progress
                        value={liveProgressPct}
                        tone={
                          activeJob?.status === "failed"
                            ? "danger"
                            : !isJobRunning && cpTotal > 0 && !cp?.canResume
                              ? "success"
                              : undefined
                        }
                      />
                      {liveLogs.length > 0 && (
                        <div className={s.liveLogBox}>
                          {liveLogs.map((line, i) => (
                            <div key={`${i}-${line.slice(0, 16)}`}>{line}</div>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </Panel>

              {/* Finished episode output list with clickable video preview & download */}
              <Panel
                title="成片交付清单（点击试看与下载）"
                icon={<Film />}
                subtitle={
                  outputEpisodes.length > 0
                    ? `共 ${outputEpisodes.length} 项输出产物 · 支持在线预览 MP4 与一键下载`
                    : "点击上方「开始一键输出成片」后，所有成片、封面、预告片与草稿将汇总展示在此"
                }
              >
                {outputEpisodes.length === 0 ? (
                  <EmptyState
                    compact
                    title="暂未生成成片产物"
                    description="确认配置后点击「开始一键输出成片」，生成的分集 MP4 视频与剪映草稿将立即呈现在这里供试看与下载。"
                  />
                ) : (
                  <div className="hh-col hh-gap-4">
                    {previewVideoPath && (
                      <div
                        className="hh-col hh-gap-2"
                        style={{
                          padding: 12,
                          borderRadius: "var(--r-md)",
                          border: "1px solid var(--accent)",
                          background: "var(--surface-2)",
                        }}
                      >
                        <div className="hh-row hh-between hh-gap-2">
                          <span className="hh-strong hh-small">
                            正在试看：<code className="hh-mono">{basenameOf(previewVideoPath)}</code>
                          </span>
                          <div className="hh-row hh-gap-2">
                            <a
                              href={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(previewVideoPath)}`)}
                              download={basenameOf(previewVideoPath) || "episode.mp4"}
                              className="hh-btn hh-btn--primary hh-btn--sm"
                            >
                              <Download size={13} />
                              <span>下载此成片</span>
                            </a>
                            <Button size="sm" variant="ghost" onClick={() => setPreviewVideoPath("")}>
                              收起预览
                            </Button>
                          </div>
                        </div>
                        <video
                          key={previewVideoPath}
                          controls
                          autoPlay
                          src={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(previewVideoPath)}`)}
                          style={{
                            width: "100%",
                            maxHeight: 420,
                            borderRadius: "var(--r-sm)",
                            background: "#000",
                          }}
                        />
                      </div>
                    )}

                    <div className={s.outputGrid}>
                      {outputEpisodes.map((ep) => {
                        const isPreviewing = Boolean(ep.mp4Path && previewVideoPath === ep.mp4Path);
                        const mp4Url = ep.mp4Path
                          ? authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(ep.mp4Path)}`)
                          : "";
                        const displayOut = ep.mp4Path || ep.outputPath || "";
                        return (
                          <div
                            key={ep.key}
                            className={clsx(s.outputCard, isPreviewing && s.outputCardActive)}
                          >
                            <div className="hh-row hh-between hh-gap-2">
                              <Badge tone={ep.lane === "split" || ep.lane === "vad_split" ? "accent" : "info"}>
                                {laneBadgeText(ep.lane)}
                              </Badge>
                              <Badge tone={ep.completed ? "success" : "warning"}>
                                {ep.completed ? "已核验" : "待续作"}
                              </Badge>
                            </div>
                            <div className="hh-strong hh-small">{ep.label}</div>
                            <div className="hh-xs hh-muted">
                              {[
                                ep.ratio,
                                ep.resolution,
                                ep.durationSec ? `${ep.durationSec.toFixed(1)}s` : "",
                                ep.verifyMethod ? `校验:${ep.verifyMethod}` : "",
                              ]
                                .filter(Boolean)
                                .join(" · ")}
                            </div>
                            {displayOut && (
                              <div className={s.pathSub} title={displayOut}>
                                {displayOut}
                              </div>
                            )}
                            <div className="hh-row hh-gap-1" style={{ marginTop: "auto", paddingTop: 4, flexWrap: "wrap" }}>
                              {ep.mp4Path && (
                                <>
                                  <Button
                                    size="sm"
                                    variant={isPreviewing ? "primary" : "soft"}
                                    icon={<Play size={12} />}
                                    onClick={() => setPreviewVideoPath(isPreviewing ? "" : ep.mp4Path!)}
                                  >
                                    {isPreviewing ? "收起试看" : "在线试看"}
                                  </Button>
                                  <a
                                    href={mp4Url}
                                    download={basenameOf(ep.mp4Path) || "episode.mp4"}
                                    className="hh-btn hh-btn--sm"
                                  >
                                    <Download size={12} />
                                    <span>下载</span>
                                  </a>
                                </>
                              )}
                              {displayOut && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={<Copy size={12} />}
                                  onClick={async () => {
                                    if (await copyText(displayOut)) toast.success("已复制输出路径");
                                  }}
                                >
                                  复制路径
                                </Button>
                              )}
                              {inShell && displayOut && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  icon={<FolderOpen size={12} />}
                                  onClick={() => void openInExplorer(displayOut, Boolean(ep.mp4Path))}
                                >
                                  定位
                                </Button>
                              )}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
              </Panel>
            </div>
          )}
        </div>
      )}

      {/* ====================================================================
          MODE 2: 自由分集
         ==================================================================== */}
      {hubMode === "flexible" && (
        <FlexibleSplitStudio defaultMode="by_duration" defaultSourceType="video" />
      )}

      {/* ====================================================================
          MODE 3: 草稿分集 (剪映草稿直接分集)
         ==================================================================== */}
      {hubMode === "draft_split" && (
        <div className="hh-col hh-gap-3">
          <JianyingDraftSplit tool={tool} embedded />
        </div>
      )}
    </Page>
  );
}
