import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  Film,
  FolderPlus,
  Link2,
  List,
  Maximize2,
  Mic,
  Music,
  Palette,
  PanelRightClose,
  PanelRightOpen,
  Pause,
  Play,
  Plus,
  Redo2,
  Save,
  Scissors,
  SkipBack,
  SkipForward,
  SlidersHorizontal,
  Sparkles,
  SplitSquareHorizontal,
  Subtitles,
  Trash2,
  Undo2,
  Unlink,
  Volume2,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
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
  Segmented,
  Select,
  Switch,
  Table,
  Tabs,
  Tooltip,
  confirm,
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
  type CanonicalTimeline,
  type EditProject,
  type SubtitleStyleConfig,
  type TimelineClip,
  type TrackKind,
} from "./editTypes";
import { SandboxBar } from "./SandboxBar";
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

export default function HuahuaEdit({ tool: _tool }: ToolPageProps) {
  const active = useIsActiveWindow();
  const projects = useEditStore((st) => st.projects);
  const activeProject = useEditStore((st) => st.activeProject);
  const selectedClipId = useEditStore((st) => st.selectedClipId);
  const lastExportDraft = useEditStore((st) => st.lastExportDraft);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const setStyleConfig = useEditStore((st) => st.setSubtitleStyleConfig);
  const loadProjects = useEditStore((st) => st.loadProjects);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const patchStore = useEditStore((st) => st.patch);

  const task = useEditTask();

  const [bootLoading, setBootLoading] = useState(!activeProject);
  const [bootError, setBootError] = useState<unknown>(null);

  // NLE view state（窄窗默认收起属性检查器，宽窗自动展开）
  const rootRef = useRef<HTMLDivElement>(null);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  useEffect(() => {
    const el = rootRef.current;
    if (el && el.clientWidth > 0 && el.clientWidth < 920) setInspectorOpen(false);
  }, []);
  const [inspectorTab, setInspectorTab] = useState<"clip" | "caption" | "project">("clip");
  const [tlView, setTlView] = useState<"tracks" | "table">("tracks");
  const [pxPerSec, setPxPerSec] = useState(64);
  const [playheadUs, setPlayheadUs] = useState(0);
  const [playing, setPlaying] = useState(false);

  // Inspector form state (synced to selected clip)
  const [trimFrames, setTrimFrames] = useState("30");
  const [splitOffset, setSplitOffset] = useState("15");
  const [capZh, setCapZh] = useState("战力飙升3.14倍！");
  const [capEn, setCapEn] = useState("Power surged 3.14 times, don't blink!");
  const [capStart, setCapStart] = useState("0");
  const [capDur, setCapDur] = useState("60");
  const [importPath, setImportPath] = useState("media/第4章.mp4");

  // New project dialog
  const [newDlgOpen, setNewDlgOpen] = useState(false);
  const [newName, setNewName] = useState("第02集·23.976电影帧率精剪");
  const [newRatio, setNewRatio] = useState("9:16");
  const [newCustomW, setNewCustomW] = useState("1080");
  const [newCustomH, setNewCustomH] = useState("1920");
  const [newFps, setNewFps] = useState("30");
  const [newLang, setNewLang] = useState("both");
  const [new2k, setNew2k] = useState(false);
  const [newSeed, setNewSeed] = useState(true);

  // Free aspect ratio & dual-line subtitle studio dialog + monitor measurement
  const [styleStudioOpen, setStyleStudioOpen] = useState(false);
  const [customWField, setCustomWField] = useState(String(styleConfig.canvasWidth));
  const [customHField, setCustomHField] = useState(String(styleConfig.canvasHeight));
  const monitorFrameRef = useRef<HTMLDivElement>(null);
  const [monitorBox, setMonitorBox] = useState<{ w: number; h: number }>({ w: 220, h: 390 });

  useEffect(() => {
    setCustomWField(String(styleConfig.canvasWidth));
    setCustomHField(String(styleConfig.canvasHeight));
  }, [styleConfig.canvasWidth, styleConfig.canvasHeight]);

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
  }, [activeProject?.id, styleConfig.canvasWidth, styleConfig.canvasHeight]);

  const scrollerRef = useRef<HTMLDivElement>(null);
  const scrubbingRef = useRef(false);

  const reloadAll = useCallback(async () => {
    setBootError(null);
    setBootLoading(true);
    try {
      await loadProjects();
    } catch (e) {
      setBootError(e);
    } finally {
      setBootLoading(false);
    }
  }, [loadProjects]);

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

  const videoClips = useMemo(() => clips.filter((c) => c.track === "video"), [clips]);
  const selectedVidIdx = selected && selected.track === "video" ? videoClips.findIndex((v) => v.id === selected.id) : -1;

  // Sync inspector fields when selected clip or timeline revision changes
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

  // Clamp playhead if timeline shrank
  useEffect(() => {
    setPlayheadUs((prev) => Math.min(prev, totalUs));
  }, [totalUs]);

  // Pause playback when window loses focus
  useEffect(() => {
    if (!active && playing) setPlaying(false);
  }, [active, playing]);

  // Playback animation loop
  useEffect(() => {
    if (!playing) return;
    let raf = 0;
    let last = performance.now();
    const tick = (now: number) => {
      const dtUs = (now - last) * 1000;
      last = now;
      setPlayheadUs((prev) => {
        const next = prev + dtUs;
        if (next >= totalUs) {
          setPlaying(false);
          return totalUs;
        }
        return next;
      });
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [playing, totalUs]);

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

  // Active-window keyboard shortcuts (Ctrl+Z undo, Ctrl+Y / Ctrl+Shift+Z redo, Space play/pause, Left/Right frame step)
  useEffect(() => {
    if (!active) return;
    const onKeyDown = (e: KeyboardEvent) => {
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
  }, [active, tl?.canUndo, tl?.canRedo, fps, totalUs, playheadUs, runHuahuaOp]);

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
    const onMove = (ev: MouseEvent) => {
      const dy = ev.clientY - startY;
      const nextPosY = Math.round(Math.max(-1, Math.min(1, startPosY - (dy / Math.max(1, rect.height)) * 2)) * 100) / 100;
      setStyleConfig({
        ...baseCfg,
        [which]: {
          ...baseCfg[which],
          posY: nextPosY,
        },
      });
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  const exportJianyingDraft = async () => {
    if (!activeProject || !tl) return;
    const res = await task.run(
      "export",
      "导出剪映草稿",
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
          `剪映专业版草稿原子写入成功（${styleConfig.aspectRatio} · ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}）：${r.export?.draftDir || ""}`,
      }
    );
    if (res?.export) {
      patchStore({ lastExportDraft: res.export });
      useEditStore.getState().addRecentPath(res.export.draftDir);
    }
  };

  const handleImportMedia = async () => {
    const p = importPath.trim();
    if (!p || !activeProject) return toast.warning("请填写素材路径");
    const res = await task.run(
      "import",
      "导入素材",
      () =>
        api<{ project: EditProject; imported: any[] }>("/api/v1/editing/projects/import-media", {
          method: "POST",
          body: { projectId: activeProject.id, paths: [p], appendToTimeline: true },
        }),
      { success: (r) => `已探测并导入 ${(r.imported || []).length} 个素材` }
    );
    if (res?.project) setActiveProject(res.project);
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

  const appendQuickShot = () => {
    runHuahuaOp(
      {
        op: "append_shot",
        name: "新增特写镜头",
        durationFrames: 75,
        textZh: "剑锋所指，寸步不让！",
        textEn: "Where my blade points, I never yield!",
      },
      "追加分镜",
      "已追加新分镜到时间线末尾"
    );
  };

  const appendQuickAudio = (track: "bgm" | "sfx") => {
    runHuahuaOp(
      {
        op: "upsert_audio",
        track,
        assetId: track === "sfx" ? "sfx_sword" : "bgm_epic",
        name: track === "sfx" ? "刀剑破空音效" : "古风燃向配乐",
        startFrames: track === "sfx" ? 30 : 0,
        durationFrames: track === "sfx" ? 24 : 180,
        gainDb: track === "sfx" ? -6 : -14,
      },
      track === "sfx" ? "插入音效" : "铺设 BGM",
      track === "sfx" ? "已插入动作音效" : "已铺设背景音乐"
    );
  };

  // Active video & caption at playhead for monitor preview
  const activeVideoAtPlayhead = useMemo(() => {
    return clips.find((c) => {
      if (c.track !== "video") return false;
      const st = rationalToUs(c.timelineIn);
      const ed = st + rationalToUs(c.duration);
      return playheadUs >= st && playheadUs < ed;
    });
  }, [clips, playheadUs]);

  const activeCaptionAtPlayhead = useMemo(() => {
    return clips.find((c) => {
      if (c.track !== "caption" && c.track !== "caption_en") return false;
      const st = rationalToUs(c.timelineIn);
      const ed = st + rationalToUs(c.duration);
      return playheadUs >= st && playheadUs < ed;
    });
  }, [clips, playheadUs]);

  // Timeline ruler & width calculation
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
        <Checkbox label="启用 2K 分辨率画布（标准比例自动按 2K 超清分辨率导出）" checked={new2k} onChange={setNew2k} />
        <Checkbox label="预置演示分镜与相邻候选镜头" checked={newSeed} onChange={setNewSeed} />
      </div>
    </Dialog>
  );

  if (!activeProject || !tl) {
    return (
      <Page width="flush">
        <div className={s.root} style={{ gridTemplateRows: "minmax(0, 1fr) auto" }}>
          <div className={s.empty}>
            <EmptyState
              cat
              title="还没有剪辑工程"
              description="新建一个帧精确多画幅工程，或点击下方「初始化测试样片」快速体验。"
              action={
                <Button variant="primary" icon={<FolderPlus />} onClick={() => setNewDlgOpen(true)}>
                  新建多画幅工程
                </Button>
              }
            />
          </div>
          <SandboxBar variant="strip" onChanged={reloadAll} />
        </div>
        {newProjectDialog}
      </Page>
    );
  }

  const showZh = tl.language === "zh" || tl.language === "both";
  const showEn = tl.language === "en" || tl.language === "both";

  return (
    <Page width="flush">
      <div className={s.root} ref={rootRef}>
        {/* -------------------------------------------------------- Top Toolbar */}
        <div className={s.toolbar}>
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
            <span className={s.btnText}>新建工程</span>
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
          <Button size="sm" variant="soft" icon={<Sparkles />} onClick={() => navigate("codex-edit")}>
            <span className={s.btnText}>Codex 协同</span>
          </Button>
          <Button size="sm" variant="primary" icon={<Download />} loading={task.isBusy("export")} onClick={exportJianyingDraft}>
            <span className={s.btnText}>导出剪映草稿</span>
          </Button>
          <IconButton
            size="sm"
            label={inspectorOpen ? "收起属性检查器" : "展开属性检查器"}
            active={inspectorOpen}
            onClick={() => setInspectorOpen((v) => !v)}
          >
            {inspectorOpen ? <PanelRightClose /> : <PanelRightOpen />}
          </IconButton>
        </div>

        {/* -------------------------------------------------------- Middle: Monitor + Inspector */}
        <div className={clsx(s.main, !inspectorOpen && s.mainNoInspector)}>
          <div className={s.monitor}>
            <div className={s.stage}>
              <div
                ref={monitorFrameRef}
                className={s.frame}
                style={{ ["--ar" as any]: ratioToAspect(styleConfig.aspectRatio, styleConfig.canvasWidth, styleConfig.canvasHeight) } as CSSProperties}
              >
                {activeVideoAtPlayhead ? (
                  <div className={s.frameShot}>
                    <div>
                      <div className={s.frameShotName}>{clipDisplayLabel(activeVideoAtPlayhead)}</div>
                      <div className={s.frameShotMeta}>
                        {rationalToFrames(activeVideoAtPlayhead.duration, tl)} 帧 · {fmtUsToSec(rationalToUs(activeVideoAtPlayhead.duration))}
                      </div>
                    </div>
                  </div>
                ) : (
                  <div className={s.frameBlack}>黑场 / 无画面片段</div>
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
                {activeCaptionAtPlayhead && showZh && activeCaptionAtPlayhead.text && (
                  <div
                    className={s.captionLine}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line1,
                      monitorBox.w,
                      monitorBox.h,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title={`第一行字幕 (Y: ${styleConfig.line1.posY.toFixed(2)}) · 可直接上下拖动独立调整高度`}
                    onMouseDown={(e) => startMonitorCaptionDrag("line1", e)}
                  >
                    {activeCaptionAtPlayhead.text}
                  </div>
                )}
                {activeCaptionAtPlayhead && showEn && activeCaptionAtPlayhead.textEn && (
                  <div
                    className={s.captionLine}
                    style={buildSubtitlePreviewCss(
                      styleConfig.line2,
                      monitorBox.w,
                      monitorBox.h,
                      styleConfig.canvasWidth,
                      styleConfig.canvasHeight
                    )}
                    title={`第二行字幕 (Y: ${styleConfig.line2.posY.toFixed(2)}) · 可直接上下拖动独立调整高度`}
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
                  label={playing ? "暂停 (Space)" : "播放预览 (Space)"}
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
                  { value: "clip", label: "片段", icon: <Scissors size={13} /> },
                  { value: "caption", label: "字幕", icon: <Subtitles size={13} /> },
                  { value: "project", label: "工程", icon: <SlidersHorizontal size={13} /> },
                ]}
              />

              <div className={s.inspectorBody}>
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
                        <Field label="目标新帧长" hint="开启对白保护时，若切掉已对齐台词超过 60ms 将自动拦截">
                          <div className={s.inlineField}>
                            <Input
                              size="sm"
                              type="number"
                              min={1}
                              value={trimFrames}
                              onChange={(e) => setTrimFrames(e.target.value)}
                            />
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
                            <Tooltip content="忽略 60ms 气口拦截强制裁切">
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
                            </Tooltip>
                          </div>
                        </Field>

                        <Divider label="帧精确拆分" />
                        <Field label="片内帧偏移" hint="同组音画与字幕将同步分割">
                          <div className={s.inlineField}>
                            <Input
                              size="sm"
                              type="number"
                              min={1}
                              value={splitOffset}
                              onChange={(e) => setSplitOffset(e.target.value)}
                            />
                            <Tooltip content="使用当前播放头在片内的偏移帧">
                              <Button size="sm" variant="ghost" onClick={setSplitAtPlayhead}>
                                取播放头
                              </Button>
                            </Tooltip>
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
                      <EmptyState compact title="未选中片段" description="在下方时间线或列表点击任意片段查看详情" />
                    )}

                    {lastExportDraft && (
                      <Alert tone="success" title="剪映专业版草稿导出就绪">
                        <div className="hh-xs hh-mono" style={{ wordBreak: "break-all" }}>
                          {lastExportDraft.draftDir}
                        </div>
                        <div className="hh-xs hh-muted" style={{ marginTop: 4 }}>
                          {fmtUsToSec(lastExportDraft.durationUs)} · 视频 {lastExportDraft.videoSegments} / 音频 {lastExportDraft.audioSegments} / 字幕{" "}
                          {lastExportDraft.textSegments}
                        </div>
                      </Alert>
                    )}
                  </>
                )}

                {inspectorTab === "caption" && (
                  <>
                    <Field label="中文字幕" hint="开启去标点规范后，如 3.14 将自动转写为「3点14」">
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

                    <Divider label="双行独立高度快调" />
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
                            完整画幅与双行样式工作室
                          </Button>
                          <Button size="sm" variant="soft" icon={<Save />} onClick={() => saveStyleToProject(styleConfig)}>
                            保存
                          </Button>
                        </div>
                      </div>
                    </Card>
                  </>
                )}

                {inspectorTab === "project" && (
                  <>
                    <FormGrid cols={2}>
                      <Field label="自由画幅比例">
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
                            const nextCfg: SubtitleStyleConfig = {
                              ...styleConfig,
                              aspectRatio: dims.ratio,
                              canvasWidth: dims.width,
                              canvasHeight: dims.height,
                            };
                            saveStyleToProject(nextCfg);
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
                    <Button size="sm" variant="soft" block icon={<Palette />} onClick={() => setStyleStudioOpen(true)}>
                      打开自由画幅与双行字幕样式工作室
                    </Button>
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

                    <Divider label="素材库导入 (FFprobe)" />
                    <div className={s.inlineField}>
                      <SandboxPathInput
                        size="sm"
                        value={importPath}
                        onChange={setImportPath}
                        placeholder="沙箱相对路径如 media/第4章.mp4"
                        suggestions={["media/第4章.mp4"]}
                      />
                      <Button size="sm" loading={task.isBusy("import")} onClick={handleImportMedia}>
                        导入入轨
                      </Button>
                    </div>
                    <div>
                      {assetsArr.length > 0 ? (
                        assetsArr.map((a) => (
                          <div key={a.id} className={s.assetItem}>
                            <Film />
                            <span className="hh-ellipsis hh-strong">{a.name}</span>
                            <span className="hh-xs hh-subtle hh-mono" style={{ marginLeft: "auto", flexShrink: 0 }}>
                              {a.width || "-"}×{a.height || "-"} · {Number(a.durationSec || 0).toFixed(2)}s
                            </span>
                          </div>
                        ))
                      ) : (
                        <div className="hh-xs hh-subtle">点击底部「初始化测试样片」后可直接导入探测</div>
                      )}
                    </div>

                    {lastExportDraft && (
                      <Card variant="inset">
                        <div className="hh-small hh-strong">最近导出草稿</div>
                        <div className="hh-xs hh-mono hh-muted" style={{ marginTop: 4, wordBreak: "break-all" }}>
                          {lastExportDraft.draftDir}
                        </div>
                        <div className="hh-xs hh-subtle" style={{ marginTop: 4 }}>
                          总长 {lastExportDraft.durationUs} μs · 视 {lastExportDraft.videoSegments} / 音 {lastExportDraft.audioSegments} / 字{" "}
                          {lastExportDraft.textSegments}
                        </div>
                      </Card>
                    )}
                  </>
                )}
              </div>
            </aside>
          )}
        </div>

        {/* -------------------------------------------------------- Bottom: Multi-track Timeline */}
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
            <Button size="sm" variant="ghost" icon={<Plus />} onClick={appendQuickShot}>
              <span className={s.btnText}>追加分镜</span>
            </Button>
            <Button size="sm" variant="ghost" icon={<Music />} onClick={() => appendQuickAudio("bgm")}>
              <span className={s.btnText}>铺设 BGM</span>
            </Button>
            <Button size="sm" variant="ghost" icon={<Volume2 />} onClick={() => appendQuickAudio("sfx")}>
              <span className={s.btnText}>插入音效</span>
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
                {/* Ruler Row */}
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

                {/* 5 Track Lanes */}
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
                          return (
                            <div
                              key={c.id}
                              className={clsx(s.clip, isSel && s.clipSel)}
                              style={{ left, width }}
                              title={`${label} (${fmtUsToSec(stUs)} ~ ${fmtUsToSec(stUs + durUs)})`}
                              onMouseDown={(e) => e.stopPropagation()}
                              onClick={() => selectClip(c, true)}
                            >
                              <span className={s.clipLabel}>{label}</span>
                              {c.linkGroupId ? <Link2 /> : <Unlink />}
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  );
                })}

                {/* Playhead line */}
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
                empty="时间线为空，请导入素材或点击「追加分镜」"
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
                    title: "快捷操作",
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

        {/* -------------------------------------------------------- Sandbox Footer Strip */}
        <SandboxBar variant="strip" onChanged={reloadAll} />
      </div>

      {newProjectDialog}

      <Dialog
        open={styleStudioOpen}
        onClose={() => setStyleStudioOpen(false)}
        title="自由画幅比例 & 双行独立字幕样式工作室"
        description="自由调整画幅比例与自定义分辨率，独立定制第一行/第二行字体、字号与垂直高度，导出剪映草稿时自动透传落盘"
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
          defaultMode={tl.language === "zh" ? "zh_only" : tl.language === "en" ? "en_only" : "bilingual"}
        />
      </Dialog>
    </Page>
  );
}
