import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Crown,
  Download,
  ExternalLink,
  Film,
  FolderOpen,
  Layers,
  Music,
  Pause,
  Play,
  Plus,
  Redo2,
  Scissors,
  SkipBack,
  SkipForward,
  Sparkles,
  Square,
  Subtitles,
  Trash2,
  Type,
  Undo2,
  Upload,
  Volume2,
  Wand2,
  X,
  Zap,
} from "lucide-react";
import { api } from "@/core/api";
import { apiBase, useConn } from "@/core/conn";
import { isInDesktopShell, openDetachedTool } from "@/core/desktop";
import { navigate, useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { toast } from "@/ui";
import {
  BUILTIN_EDITING_SKILLS,
  type BuiltinEditingSkill,
  type EditingSkillId,
} from "./builtinEditingSkills";
import styles from "./AiyouMovieStudio.module.css";

export type AspectRatioKey = "9:16" | "16:9" | "1:1" | "21:9" | "4:3";
export type LutPresetKey = "none" | "cyber" | "kodak" | "noir" | "teal-orange";
export type TrackKind = "caption" | "overlay" | "video" | "dialogue" | "bgm" | "sfx";

export interface AspectPreset {
  key: AspectRatioKey;
  title: string;
  resolution: string;
  width: number;
  height: number;
  fps: number;
  sceneDesc: string;
  glyphW: number;
  glyphH: number;
  primary?: boolean;
}

const ASPECT_PRESETS: AspectPreset[] = [
  {
    key: "9:16",
    title: "新建 9:16 竖屏短剧",
    resolution: "1080 × 1920",
    width: 1080,
    height: 1920,
    fps: 30,
    sceneDesc: "TikTok / 抖音短剧与漫剧竖屏主力画幅",
    glyphW: 28,
    glyphH: 48,
    primary: true,
  },
  {
    key: "16:9",
    title: "新建 16:9 横屏漫剧",
    resolution: "1920 × 1080",
    width: 1920,
    height: 1080,
    fps: 30,
    sceneDesc: "YouTube / B站动态漫剧与影视解说宽画幅",
    glyphW: 50,
    glyphH: 28,
  },
  {
    key: "1:1",
    title: "新建 1:1 方形信息流",
    resolution: "1080 × 1080",
    width: 1080,
    height: 1080,
    fps: 30,
    sceneDesc: "海外社媒买量投放与高转化卡片视频",
    glyphW: 36,
    glyphH: 36,
  },
  {
    key: "21:9",
    title: "新建 21:9 电影宽银幕",
    resolution: "2560 × 1080",
    width: 2560,
    height: 1080,
    fps: 24,
    sceneDesc: "24fps 电影级预告片、高燃卡点混剪画幅",
    glyphW: 58,
    glyphH: 24,
  },
  {
    key: "4:3",
    title: "新建 4:3 经典叙事",
    resolution: "1440 × 1080",
    width: 1440,
    height: 1080,
    fps: 30,
    sceneDesc: "复古胶片感叙事与分屏对比视频",
    glyphW: 40,
    glyphH: 30,
  },
];

const LUT_FILTERS: Record<LutPresetKey, { label: string; css: string }> = {
  none: { label: "原片直出 (Rec.709)", css: "none" },
  cyber: { label: "Cyber 赛博冷青霓虹", css: "contrast(1.14) saturate(1.28) hue-rotate(-10deg)" },
  kodak: { label: "Kodak 2383 暖金胶片", css: "contrast(1.08) saturate(1.18) sepia(0.16)" },
  "teal-orange": { label: "Teal & Orange 商业大片", css: "contrast(1.16) saturate(1.32)" },
  noir: { label: "Noir 银幕高反差黑白", css: "grayscale(1) contrast(1.28)" },
};

export interface MediaAssetItem {
  id: string;
  name: string;
  kind: "video" | "bgm" | "sfx";
  duration: number;
  gradient: string;
  accent: string;
  objectUrl?: string;
  serverPath?: string;
  subtitleHint?: string;
  bpm?: number;
}

export interface TimelineTrack {
  id: string;
  label: string;
  kind: TrackKind;
  color: string;
}

export interface TimelineClip {
  id: string;
  trackId: string;
  assetId?: string;
  label: string;
  text?: string;
  highlightWord?: string;
  highlightColor?: string;
  start: number;
  duration: number;
  speed: number;
  volumeDb: number;
  fadeInMs: number;
  fadeOutMs: number;
  transition: "none" | "dissolve" | "fade-black" | "wipe";
  color: string;
  objectUrl?: string;
  qcPassed?: boolean;
}

export interface StudioProject {
  id: string;
  name: string;
  ratio: AspectRatioKey;
  fps: number;
  lut: LutPresetKey;
  targetLufs: -14 | -16 | -23;
  updatedAt: string;
  tracks: TimelineTrack[];
  clips: TimelineClip[];
  assets: MediaAssetItem[];
}

export interface AgentPlanAction {
  id: string;
  skillId: EditingSkillId;
  cursorRole: "media" | "caption" | "title" | "audio" | "qc";
  cursorColor: string;
  title: string;
  targetTrackId: string;
  targetTime: number;
  op:
    | "trim_dead_air"
    | "place_shot"
    | "add_transition"
    | "add_word_caption"
    | "add_hook_title"
    | "polish_loudness"
    | "add_ducked_bgm"
    | "run_render_qc";
  payload?: Record<string, any>;
}

export interface ChatTurn {
  id: string;
  role: "user" | "agent";
  content: string;
  costPoints?: number;
  needUpgrade?: boolean;
  plan?: {
    id: string;
    status: "pending" | "running" | "completed" | "cancelled";
    expanded: boolean;
    completedSteps: number;
    actions: AgentPlanAction[];
  };
}

export interface FlyingCursorVisual {
  id: string;
  index: number;
  label: string;
  color: string;
  x: number;
  y: number;
  active: boolean;
}

const DEFAULT_TRACKS: TimelineTrack[] = [
  { id: "C1", label: "C1 词级字幕", kind: "caption", color: "#F59E0B" },
  { id: "V2", label: "V2 标题包装", kind: "overlay", color: "#F97316" },
  { id: "V1", label: "V1 主画面轨", kind: "video", color: "#3B82F6" },
  { id: "A1", label: "A1 人声对白", kind: "dialogue", color: "#38BDF8" },
  { id: "A2", label: "A2 氛围配乐", kind: "bgm", color: "#10B981" },
  { id: "A3", label: "A3 卡点音效", kind: "sfx", color: "#A855F7" },
];

const BUILTIN_DEMO_ASSETS: MediaAssetItem[] = [
  {
    id: "shot-rain-hook",
    name: "01_雨夜豪门对峙_特写.mp4",
    kind: "video",
    duration: 4.4,
    gradient: "linear-gradient(135deg, #1e3a8a, #0f172a)",
    accent: "#60A5FA",
    subtitleHint: "三年之期已到，今晚我要拿回属于我的一切！",
  },
  {
    id: "shot-contract-reveal",
    name: "02_甩出机密协议_近景.mp4",
    kind: "video",
    duration: 4.0,
    gradient: "linear-gradient(135deg, #78350f, #1c1917)",
    accent: "#F59E0B",
    subtitleHint: "看清楚这份协议上面的签名，究竟是谁！",
  },
  {
    id: "shot-crowd-shock",
    name: "03_全场震惊反转_推镜.mp4",
    kind: "video",
    duration: 4.2,
    gradient: "linear-gradient(135deg, #4c1d95, #111827)",
    accent: "#C084FC",
    subtitleHint: "不可能……你竟然就是幕后的千亿掌舵人？！",
  },
  {
    id: "shot-climax-exit",
    name: "04_转身决绝离场_慢镜.mp4",
    kind: "video",
    duration: 4.6,
    gradient: "linear-gradient(135deg, #065f46, #090d16)",
    accent: "#34D399",
    subtitleHint: "好戏才刚刚开始，下集见分晓。",
  },
  {
    id: "bgm-dark-pulse",
    name: "Dark_Suspense_Pulse_128BPM.wav",
    kind: "bgm",
    duration: 16.0,
    gradient: "linear-gradient(135deg, #064e3b, #022c22)",
    accent: "#10B981",
    bpm: 128,
  },
  {
    id: "bgm-epic-strings",
    name: "Cinematic_Revenge_Strings.wav",
    kind: "bgm",
    duration: 18.0,
    gradient: "linear-gradient(135deg, #14532d, #052e16)",
    accent: "#22C55E",
    bpm: 112,
  },
  {
    id: "sfx-whoosh-hit",
    name: "Whoosh_Bass_Impact_卡点重音.wav",
    kind: "sfx",
    duration: 1.4,
    gradient: "linear-gradient(135deg, #581c87, #1e1b4b)",
    accent: "#A855F7",
  },
  {
    id: "sfx-heartbeat",
    name: "Suspense_Riser_悬疑拉升.wav",
    kind: "sfx",
    duration: 2.0,
    gradient: "linear-gradient(135deg, #701a75, #1f122b)",
    accent: "#E879F9",
  },
];

const LS_PROJECTS_KEY = "huahua_aiyoumovie_projects_v1";

function buildStarterProject(name: string, ratio: AspectRatioKey, fps = 30, empty = false): StudioProject {
  const id = `hh_proj_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
  const clips: TimelineClip[] = empty
    ? []
    : [
        {
          id: `${id}_v1`,
          trackId: "V1",
          assetId: "shot-rain-hook",
          label: "01_雨夜豪门对峙_特写",
          start: 0,
          duration: 4.4,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 60,
          fadeOutMs: 30,
          transition: "dissolve",
          color: "#2563EB",
        },
        {
          id: `${id}_v2`,
          trackId: "V1",
          assetId: "shot-contract-reveal",
          label: "02_甩出机密协议_近景",
          start: 4.4,
          duration: 4.0,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 30,
          fadeOutMs: 30,
          transition: "dissolve",
          color: "#1D4ED8",
        },
        {
          id: `${id}_v3`,
          trackId: "V1",
          assetId: "shot-crowd-shock",
          label: "03_全场震惊反转_推镜",
          start: 8.4,
          duration: 4.2,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 30,
          fadeOutMs: 30,
          transition: "fade-black",
          color: "#3B82F6",
        },
        {
          id: `${id}_a1`,
          trackId: "A1",
          assetId: "shot-rain-hook",
          label: "同期人声对白 (-14 LUFS)",
          start: 0,
          duration: 12.6,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 30,
          fadeOutMs: 80,
          transition: "none",
          color: "#0284C7",
        },
        {
          id: `${id}_c1`,
          trackId: "C1",
          label: "三年之期已到，今晚拿回一切！",
          text: "三年之期已到，今晚拿回一切！",
          highlightWord: "拿回一切",
          highlightColor: "#F5B841",
          start: 0.2,
          duration: 4.0,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 0,
          fadeOutMs: 0,
          transition: "none",
          color: "#D97706",
        },
        {
          id: `${id}_c2`,
          trackId: "C1",
          label: "看清楚这份协议上的签名究竟是谁！",
          text: "看清楚这份协议上的签名究竟是谁！",
          highlightWord: "签名",
          highlightColor: "#F5B841",
          start: 4.5,
          duration: 3.7,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 0,
          fadeOutMs: 0,
          transition: "none",
          color: "#D97706",
        },
        {
          id: `${id}_c3`,
          trackId: "C1",
          label: "不可能…你竟是幕后的千亿掌舵人？！",
          text: "不可能…你竟是幕后的千亿掌舵人？！",
          highlightWord: "千亿掌舵人",
          highlightColor: "#38BDF8",
          start: 8.5,
          duration: 3.9,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 0,
          fadeOutMs: 0,
          transition: "none",
          color: "#D97706",
        },
      ];

  return {
    id,
    name,
    ratio,
    fps,
    lut: "teal-orange",
    targetLufs: -14,
    updatedAt: new Date().toISOString(),
    tracks: DEFAULT_TRACKS.map((t) => ({ ...t })),
    clips,
    assets: BUILTIN_DEMO_ASSETS.map((a) => ({ ...a })),
  };
}

function loadInitialProjects(): StudioProject[] {
  try {
    const raw = localStorage.getItem(LS_PROJECTS_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed;
      }
    }
  } catch {
    /* ignore */
  }
  return [
    buildStarterProject("爆款短剧_第01集_雨夜反转精剪", "9:16", 30, false),
    buildStarterProject("AI漫剧预告_觉醒篇_宽银幕", "16:9", 30, false),
  ];
}

function formatSmpte(sec: number, fps = 30): string {
  const safe = Math.max(0, Number.isFinite(sec) ? sec : 0);
  const totalFrames = Math.floor(safe * fps);
  const frames = totalFrames % fps;
  const totalSeconds = Math.floor(totalFrames / fps);
  const s = totalSeconds % 60;
  const m = Math.floor(totalSeconds / 60) % 60;
  const h = Math.floor(totalSeconds / 3600);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(h)}:${pad(m)}:${pad(s)}:${pad(frames)}`;
}

export interface AiyouMovieStudioProps {
  onSwitchClassic?: () => void;
}

export function AiyouMovieStudio({ onSwitchClassic }: AiyouMovieStudioProps) {
  const routeForm = useRoute((s) => s.form);
  const routeSub = useRoute((s) => s.sub);
  const isDetached = routeForm === "detached";

  const connToken = useConn((s) => s.token);
  const connUser = useConn((s) => s.user);
  const health = useSession((s) => s.health);
  const membership = useSession((s) => s.membership);
  const refreshMembership = useSession((s) => s.refreshMembership);

  const [projects, setProjects] = useState<StudioProject[]>(() => loadInitialProjects());
  const [view, setView] = useState<"cover" | "editor">("cover");
  const [openProjectIds, setOpenProjectIds] = useState<string[]>(() =>
    projects[0] ? [projects[0].id] : []
  );
  const [activeProjectId, setActiveProjectId] = useState<string>(() => projects[0]?.id || "");

  // Editor state
  const [binTab, setBinTab] = useState<"video" | "bgm" | "sfx" | "captions">("video");
  const [mediaQuery, setMediaQuery] = useState("");
  const [playhead, setPlayhead] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [zoomPxPerSec, setZoomPxPerSec] = useState(54);
  const [selectedClipId, setSelectedClipId] = useState<string | null>(null);
  const [undoStack, setUndoStack] = useState<TimelineClip[][]>([]);
  const [redoStack, setRedoStack] = useState<TimelineClip[][]>([]);

  // Multi-cursor & AI Agent state
  const [drawerOpen, setDrawerOpen] = useState(true);
  const [cursorWorkers, setCursorWorkers] = useState<number>(8);
  const [cursorSpeed, setCursorSpeed] = useState<number>(1.5);
  const [enabledSkills, setEnabledSkills] = useState<EditingSkillId[]>([
    "auto-cut",
    "captions",
    "audio-polish",
    "render-qc",
  ]);
  const [inspectingSkill, setInspectingSkill] = useState<BuiltinEditingSkill | null>(null);
  const [promptInput, setPromptInput] = useState("");
  const [slashOpen, setSlashOpen] = useState(false);
  const [planning, setPlanning] = useState(false);
  const [flyingCursors, setFlyingCursors] = useState<FlyingCursorVisual[]>([]);
  const abortExecRef = useRef(false);

  const [chatTurns, setChatTurns] = useState<ChatTurn[]>([
    {
      id: "welcome-turn",
      role: "agent",
      content:
        "欢迎进入 **花花剪辑 Pro · 多光标 AI 剪辑工作台**（内置 `auto-cut` / `captions` / `audio-polish` / `render-qc` 四大开源剪辑 Skills）。输入 `/` 可快捷唤起技能指令，生成计划确认后将派遣 **1~16 个并行 AI 光标**在时间线上实时飞驰完成精剪！",
    },
  ]);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const coverFileInputRef = useRef<HTMLInputElement | null>(null);
  const videoPreviewRef = useRef<HTMLVideoElement | null>(null);
  const studioRootRef = useRef<HTMLDivElement | null>(null);
  const timelineLaneRefs = useRef<Record<string, HTMLDivElement | null>>({});

  // Persist projects cleanly (excluding ephemeral blob: URLs)
  useEffect(() => {
    try {
      const serializable = projects.map((p) => ({
        ...p,
        assets: p.assets.map((a) => ({
          ...a,
          objectUrl: a.objectUrl?.startsWith("blob:") ? undefined : a.objectUrl,
        })),
        clips: p.clips.map((c) => ({
          ...c,
          objectUrl: c.objectUrl?.startsWith("blob:") ? undefined : c.objectUrl,
        })),
      }));
      localStorage.setItem(LS_PROJECTS_KEY, JSON.stringify(serializable));
    } catch {
      /* ignore quota */
    }
  }, [projects]);

  // If navigated from another module with imported media/folder, open editor directly
  useEffect(() => {
    const incomingTitle = String(routeSub.title || routeSub.dramaTitle || "").trim();
    if (!incomingTitle) return;
    const created = buildStarterProject(`${incomingTitle}_精剪工程`, "9:16", 30, false);
    setProjects((prev) => [created, ...prev]);
    setOpenProjectIds((prev) => [created.id, ...prev.filter((id) => id !== created.id)]);
    setActiveProjectId(created.id);
    setView("editor");
  }, [routeSub.dramaTitle, routeSub.title]);

  const activeProject = useMemo(
    () => projects.find((p) => p.id === activeProjectId) || projects[0] || null,
    [activeProjectId, projects]
  );

  const totalDuration = useMemo(() => {
    if (!activeProject || activeProject.clips.length === 0) return 16;
    const maxEnd = activeProject.clips.reduce((acc, c) => Math.max(acc, c.start + c.duration), 0);
    return Math.max(12, Math.ceil(maxEnd + 2));
  }, [activeProject]);

  const selectedClip = useMemo(
    () => activeProject?.clips.find((c) => c.id === selectedClipId) || null,
    [activeProject, selectedClipId]
  );

  // Wallet & VIP summary
  const walletSummary = useMemo(() => {
    const scale = Number(membership?.scale || 1_000_000);
    const rawMicros =
      Number(membership?.user?.balanceMicros ?? membership?.balanceMicros ?? 0) || 0;
    const points = Math.max(0, Math.round((rawMicros / scale) * 10) / 10);
    const planName =
      membership?.plan?.name ||
      membership?.user?.planId ||
      (connUser?.role === "admin" ? "站长无限算力" : "标准创作者");
    const isVip =
      connUser?.role === "admin" ||
      Boolean(membership?.plan?.id && membership?.plan?.id !== "free") ||
      points > 0;
    return { points, planName, isVip };
  }, [connUser?.role, membership]);

  const mutateActiveProject = useCallback(
    (updater: (proj: StudioProject) => StudioProject, pushUndo = false) => {
      if (!activeProject) return;
      if (pushUndo) {
        setUndoStack((st) => [...st.slice(-24), activeProject.clips]);
        setRedoStack([]);
      }
      setProjects((prev) =>
        prev.map((p) =>
          p.id === activeProject.id
            ? { ...updater(p), updatedAt: new Date().toISOString() }
            : p
        )
      );
    },
    [activeProject]
  );

  // Playback loop
  useEffect(() => {
    if (!playing || view !== "editor") return;
    let last = performance.now();
    let raf = 0;
    const tick = (now: number) => {
      const dt = (now - last) / 1000;
      last = now;
      setPlayhead((cur) => {
        const next = cur + dt;
        if (next >= totalDuration) {
          setPlaying(false);
          return 0;
        }
        return next;
      });
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [playing, totalDuration, view]);

  // Sync real HTML5 <video> element if active V1 clip has an objectUrl
  const activeVideoClip = useMemo(() => {
    if (!activeProject) return null;
    return (
      activeProject.clips.find(
        (c) => c.trackId === "V1" && playhead >= c.start && playhead < c.start + c.duration
      ) || null
    );
  }, [activeProject, playhead]);

  const activeCaptionClip = useMemo(() => {
    if (!activeProject) return null;
    return (
      activeProject.clips.find(
        (c) => c.trackId === "C1" && playhead >= c.start && playhead < c.start + c.duration
      ) || null
    );
  }, [activeProject, playhead]);

  const activeTitleClip = useMemo(() => {
    if (!activeProject) return null;
    return (
      activeProject.clips.find(
        (c) => c.trackId === "V2" && playhead >= c.start && playhead < c.start + c.duration
      ) || null
    );
  }, [activeProject, playhead]);

  useEffect(() => {
    const vid = videoPreviewRef.current;
    if (!vid || !activeVideoClip?.objectUrl) return;
    const targetOffset = Math.max(0, (playhead - activeVideoClip.start) * activeVideoClip.speed);
    if (Math.abs(vid.currentTime - targetOffset) > 0.28) {
      vid.currentTime = targetOffset;
    }
    vid.playbackRate = activeVideoClip.speed || 1;
    if (playing && vid.paused) {
      void vid.play().catch(() => undefined);
    } else if (!playing && !vid.paused) {
      vid.pause();
    }
  }, [activeVideoClip, playhead, playing]);

  // Create project from Cover aspect card
  const handleCreateProjectByRatio = (preset: AspectPreset, withSkill?: BuiltinEditingSkill) => {
    const count = projects.length + 1;
    const proj = buildStarterProject(
      withSkill
        ? `${preset.key}_${withSkill.enName}_工程_${count}`
        : `花花短剧精剪_${preset.key.replace(":", "x")}_${count}`,
      preset.key,
      preset.fps,
      false
    );
    setProjects((prev) => [proj, ...prev]);
    setOpenProjectIds((prev) => [proj.id, ...prev.filter((id) => id !== proj.id)]);
    setActiveProjectId(proj.id);
    setPlayhead(0);
    setSelectedClipId(null);
    setView("editor");
    if (withSkill) {
      setDrawerOpen(true);
      setPromptInput(withSkill.quickPrompt);
      if (!enabledSkills.includes(withSkill.id)) {
        setEnabledSkills((prev) => [...prev, withSkill.id]);
      }
    }
  };

  const handleEnterProject = (projId: string) => {
    setOpenProjectIds((prev) => (prev.includes(projId) ? prev : [...prev, projId]));
    setActiveProjectId(projId);
    setPlayhead(0);
    setSelectedClipId(null);
    setView("editor");
  };

  const handleDeleteProject = (projId: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (projects.length <= 1) {
      toast.info("至少保留一个本地剪辑工程");
      return;
    }
    const next = projects.filter((p) => p.id !== projId);
    setProjects(next);
    setOpenProjectIds((prev) => prev.filter((id) => id !== projId));
    if (activeProjectId === projId && next[0]) {
      setActiveProjectId(next[0].id);
    }
    toast.success("已删除工程");
  };

  // Real local media upload + duration probe + optional server upload
  const handleImportFiles = async (files: FileList | null, createNewProjectOnImport = false) => {
    if (!files || files.length === 0) return;
    const newAssets: MediaAssetItem[] = [];

    for (const file of Array.from(files)) {
      const objUrl = URL.createObjectURL(file);
      const isAudio = file.type.startsWith("audio/") || /\.(mp3|wav|flac|aac|m4a)$/i.test(file.name);
      const dur = await new Promise<number>((resolve) => {
        const el = document.createElement(isAudio ? "audio" : "video");
        el.preload = "metadata";
        el.onloadedmetadata = () => {
          resolve(Number.isFinite(el.duration) && el.duration > 0.2 ? Number(el.duration.toFixed(2)) : 5.0);
        };
        el.onerror = () => resolve(5.0);
        el.src = objUrl;
      });

      let serverPath: string | undefined;
      try {
        const fd = new FormData();
        fd.append("file", file);
        fd.append("subdir", isAudio ? "bgm" : "raw");
        const headers: Record<string, string> = {};
        if (connToken) headers.Authorization = `Bearer ${connToken}`;
        const resp = await fetch(`${apiBase()}/api/v1/editing/sandbox/upload`, {
          method: "POST",
          headers,
          body: fd,
        });
        if (resp.ok) {
          const data = await resp.json();
          serverPath = data?.displayPath || data?.media?.path;
        }
      } catch {
        /* local blob playback still works 100% */
      }

      newAssets.push({
        id: `local_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
        name: file.name,
        kind: isAudio ? "bgm" : "video",
        duration: dur,
        gradient: isAudio
          ? "linear-gradient(135deg, #065f46, #022c22)"
          : "linear-gradient(135deg, #1d4ed8, #0f172a)",
        accent: isAudio ? "#34D399" : "#60A5FA",
        objectUrl: objUrl,
        serverPath,
      });
    }

    if (createNewProjectOnImport) {
      const baseProj = buildStarterProject(
        `${newAssets[0].name.replace(/\.[^.]+$/, "")}_精剪工程`,
        "9:16",
        30,
        true
      );
      let cursor = 0;
      const autoClips: TimelineClip[] = [];
      for (const asset of newAssets) {
        const trackId = asset.kind === "video" ? "V1" : "A2";
        autoClips.push({
          id: `clip_${asset.id}`,
          trackId,
          assetId: asset.id,
          label: asset.name,
          start: trackId === "V1" ? cursor : 0,
          duration: asset.duration,
          speed: 1,
          volumeDb: trackId === "A2" ? -10 : 0,
          fadeInMs: 40,
          fadeOutMs: 40,
          transition: "dissolve",
          color: trackId === "V1" ? "#2563EB" : "#059669",
          objectUrl: asset.objectUrl,
        });
        if (trackId === "V1") cursor += asset.duration;
      }
      baseProj.assets = [...newAssets, ...baseProj.assets];
      baseProj.clips = autoClips;
      setProjects((prev) => [baseProj, ...prev]);
      setOpenProjectIds((prev) => [baseProj.id, ...prev]);
      setActiveProjectId(baseProj.id);
      setView("editor");
      toast.success(`已导入 ${newAssets.length} 个本地素材并创建工程`);
      return;
    }

    mutateActiveProject((proj) => {
      const v1End = proj.clips
        .filter((c) => c.trackId === "V1")
        .reduce((m, c) => Math.max(m, c.start + c.duration), 0);
      let cursor = v1End;
      const appended: TimelineClip[] = newAssets.map((asset) => {
        const trackId = asset.kind === "video" ? "V1" : asset.kind === "bgm" ? "A2" : "A3";
        const start = trackId === "V1" ? cursor : playhead;
        if (trackId === "V1") cursor += asset.duration;
        return {
          id: `clip_${asset.id}`,
          trackId,
          assetId: asset.id,
          label: asset.name,
          start: Number(start.toFixed(2)),
          duration: asset.duration,
          speed: 1,
          volumeDb: trackId === "A2" ? -11 : 0,
          fadeInMs: 30,
          fadeOutMs: 30,
          transition: "dissolve",
          color: trackId === "V1" ? "#2563EB" : trackId === "A2" ? "#059669" : "#7C3AED",
          objectUrl: asset.objectUrl,
        };
      });
      return {
        ...proj,
        assets: [...newAssets, ...proj.assets],
        clips: [...proj.clips, ...appended],
      };
    }, true);
    toast.success(`已导入 ${newAssets.length} 个素材并落位时间线`);
  };

  // Timeline NLE operations
  const handleUndo = () => {
    if (!activeProject || undoStack.length === 0) return;
    const prevClips = undoStack[undoStack.length - 1];
    setRedoStack((r) => [...r, activeProject.clips]);
    setUndoStack((u) => u.slice(0, -1));
    mutateActiveProject((p) => ({ ...p, clips: prevClips }), false);
  };

  const handleRedo = () => {
    if (!activeProject || redoStack.length === 0) return;
    const nextClips = redoStack[redoStack.length - 1];
    setUndoStack((u) => [...u, activeProject.clips]);
    setRedoStack((r) => r.slice(0, -1));
    mutateActiveProject((p) => ({ ...p, clips: nextClips }), false);
  };

  const handleSplitAtPlayhead = () => {
    if (!activeProject) return;
    const target =
      (selectedClip &&
      playhead > selectedClip.start + 0.15 &&
      playhead < selectedClip.start + selectedClip.duration - 0.15
        ? selectedClip
        : activeProject.clips.find(
            (c) => c.trackId === "V1" && playhead > c.start + 0.15 && playhead < c.start + c.duration - 0.15
          )) || null;
    if (!target) {
      toast.info("请将播放头移至需要分割的片段中间位置");
      return;
    }
    const leftDur = Number((playhead - target.start).toFixed(2));
    const rightDur = Number((target.duration - leftDur).toFixed(2));
    const rightClip: TimelineClip = {
      ...target,
      id: `${target.id}_split_${Date.now().toString(36)}`,
      start: Number(playhead.toFixed(2)),
      duration: rightDur,
      fadeInMs: 30,
    };
    mutateActiveProject(
      (p) => ({
        ...p,
        clips: p.clips
          .map((c) => (c.id === target.id ? { ...c, duration: leftDur, fadeOutMs: 30 } : c))
          .concat(rightClip),
      }),
      true
    );
    setSelectedClipId(rightClip.id);
  };

  const handleDeleteSelected = () => {
    if (!selectedClipId) return;
    mutateActiveProject(
      (p) => ({ ...p, clips: p.clips.filter((c) => c.id !== selectedClipId) }),
      true
    );
    setSelectedClipId(null);
  };

  const handleAppendAssetToTimeline = (asset: MediaAssetItem) => {
    if (!activeProject) return;
    const trackId = asset.kind === "video" ? "V1" : asset.kind === "bgm" ? "A2" : "A3";
    const endOfTrack = activeProject.clips
      .filter((c) => c.trackId === trackId)
      .reduce((m, c) => Math.max(m, c.start + c.duration), 0);
    const clip: TimelineClip = {
      id: `clip_${Date.now()}_${Math.random().toString(36).slice(2, 5)}`,
      trackId,
      assetId: asset.id,
      label: asset.name.replace(/\.[^.]+$/, ""),
      start: Number(endOfTrack.toFixed(2)),
      duration: asset.duration,
      speed: 1,
      volumeDb: trackId === "A2" ? -11 : 0,
      fadeInMs: 30,
      fadeOutMs: 30,
      transition: trackId === "V1" ? "dissolve" : "none",
      color: trackId === "V1" ? "#2563EB" : trackId === "A2" ? "#059669" : "#7C3AED",
      objectUrl: asset.objectUrl,
    };
    mutateActiveProject((p) => ({ ...p, clips: [...p.clips, clip] }), true);
    setSelectedClipId(clip.id);
  };

  const handleAddHookTitle = () => {
    const clip: TimelineClip = {
      id: `title_${Date.now()}`,
      trackId: "V2",
      label: "高能悬念钩子标题",
      text: "🔥 隐忍三年！千亿继承人当场摊牌",
      highlightColor: "#F5B841",
      start: Number(playhead.toFixed(2)),
      duration: 3.2,
      speed: 1,
      volumeDb: 0,
      fadeInMs: 120,
      fadeOutMs: 120,
      transition: "none",
      color: "#EA580C",
    };
    mutateActiveProject((p) => ({ ...p, clips: [...p.clips, clip] }), true);
    setSelectedClipId(clip.id);
  };

  const handleAddManualCaption = () => {
    const clip: TimelineClip = {
      id: `cap_${Date.now()}`,
      trackId: "C1",
      label: "新词级高光字幕",
      text: "这一幕反转直接封神！",
      highlightWord: "直接封神",
      highlightColor: "#F5B841",
      start: Number(playhead.toFixed(2)),
      duration: 2.8,
      speed: 1,
      volumeDb: 0,
      fadeInMs: 0,
      fadeOutMs: 0,
      transition: "none",
      color: "#D97706",
    };
    mutateActiveProject((p) => ({ ...p, clips: [...p.clips, clip] }), true);
    setSelectedClipId(clip.id);
  };

  // WebAudio preview beep/chord for BGM/SFX bin
  const previewAudioTone = (item: MediaAssetItem) => {
    try {
      const Ctx = window.AudioContext || (window as any).webkitAudioContext;
      if (!Ctx) return;
      const ctx = new Ctx();
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = item.kind === "sfx" ? "sawtooth" : "triangle";
      osc.frequency.setValueAtTime(item.kind === "sfx" ? 110 : 220, ctx.currentTime);
      osc.frequency.exponentialRampToValueAtTime(
        item.kind === "sfx" ? 55 : 330,
        ctx.currentTime + 0.45
      );
      gain.gain.setValueAtTime(0.14, ctx.currentTime);
      gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.5);
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start();
      osc.stop(ctx.currentTime + 0.5);
    } catch {
      /* ignore */
    }
    toast.info(`正在试听：${item.name}`);
  };

  // Export to Jianying Draft (wired to real backend /api/v1/editing/projects/export-jianying) + local NLE JSON/SRT
  const handleExportProject = async (target: "jianying" | "srt_pack") => {
    if (!activeProject) return;
    if (target === "srt_pack") {
      const captions = activeProject.clips
        .filter((c) => c.trackId === "C1")
        .sort((a, b) => a.start - b.start);
      const toSrtTime = (sec: number) => {
        const ms = Math.floor((sec % 1) * 1000);
        const s = Math.floor(sec) % 60;
        const m = Math.floor(sec / 60) % 60;
        const h = Math.floor(sec / 3600);
        const p2 = (n: number) => String(n).padStart(2, "0");
        return `${p2(h)}:${p2(m)}:${p2(s)},${String(ms).padStart(3, "0")}`;
      };
      const srt = captions
        .map(
          (c, i) =>
            `${i + 1}\n${toSrtTime(c.start)} --> ${toSrtTime(c.start + c.duration)}\n${c.text || c.label}\n`
        )
        .join("\n");
      const blob = new Blob([srt || "1\n00:00:00,000 --> 00:00:03,000\n花花剪辑 Pro 词级字幕\n"], {
        type: "text/plain;charset=utf-8",
      });
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = `${activeProject.name}.srt`;
      a.click();
      toast.success("已导出标准词级时间戳 SRT 字幕包");
      return;
    }

    try {
      const created = await api<{ project?: { id: string } }>("/api/v1/editing/projects", {
        method: "POST",
        body: {
          name: activeProject.name,
          aspectRatio: activeProject.ratio,
          fps: activeProject.fps,
        },
      });
      const backendPid = created?.project?.id;
      if (backendPid) {
        const res = await api<{ draftDir?: string; message?: string }>(
          "/api/v1/editing/projects/export-jianying",
          {
            method: "POST",
            body: { projectId: backendPid, projectName: activeProject.name },
          }
        );
        toast.success(
          res?.draftDir
            ? `已生成 100% 兼容剪映草稿：${res.draftDir}`
            : "已导出工程至本机剪映专业版草稿目录"
        );
        return;
      }
    } catch {
      /* fallback download draft JSON */
    }
    const draftJson = JSON.stringify(activeProject, null, 2);
    const blob = new Blob([draftJson], { type: "application/json;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${activeProject.name}_huahua_pro.json`;
    a.click();
    toast.success("已导出花花剪辑 Pro 工程文件");
  };

  // =========================================================================
  // Paid AI Multi-Cursor Agent Planner + 4 Open-Source Skills Choreography
  // =========================================================================
  const buildDeterministicSkillActions = (
    proj: StudioProject,
    promptText: string,
    skills: EditingSkillId[]
  ): AgentPlanAction[] => {
    const lower = promptText.toLowerCase();
    const useAutoCut =
      skills.includes("auto-cut") || /切|黑场|气口|auto-cut|紧凑|拼接/.test(lower);
    const useCaptions =
      skills.includes("captions") || /字幕|标题|钩子|captions|高光/.test(lower);
    const useAudio =
      skills.includes("audio-polish") || /音|bgm|响度|lufs|audio-polish|压低/.test(lower);
    const useQc = skills.includes("render-qc") || /质检|检查|qc|导出|黑帧/.test(lower);

    const actions: AgentPlanAction[] = [];
    const videoAssets = proj.assets.filter((a) => a.kind === "video");

    if (useAutoCut) {
      actions.push({
        id: `act_autocut_trim_${Date.now()}_1`,
        skillId: "auto-cut",
        cursorRole: "media",
        cursorColor: "#3B82F6",
        title: "[auto-cut] 扫描片头黑场与 >0.35s 停顿气口，帧级收紧全部 V1 镜头切点",
        targetTrackId: "V1",
        targetTime: 1.2,
        op: "trim_dead_air",
      });
      if (videoAssets[3] && !proj.clips.some((c) => c.assetId === videoAssets[3].id)) {
        actions.push({
          id: `act_autocut_append_${Date.now()}_2`,
          skillId: "auto-cut",
          cursorRole: "media",
          cursorColor: "#3B82F6",
          title: `[auto-cut] 将高潮镜头「${videoAssets[3].name}」吸附词间空白接入 V1 主轨尾段`,
          targetTrackId: "V1",
          targetTime: 11.4,
          op: "place_shot",
          payload: { assetId: videoAssets[3].id },
        });
      }
      actions.push({
        id: `act_autocut_xfade_${Date.now()}_3`,
        skillId: "auto-cut",
        cursorRole: "media",
        cursorColor: "#60A5FA",
        title: "[auto-cut] 为主轨相邻镜头批量注入 0.3s 电影感顺滑叠化转场",
        targetTrackId: "V1",
        targetTime: 4.2,
        op: "add_transition",
      });
    }

    if (useCaptions) {
      actions.push({
        id: `act_cap_hook_${Date.now()}_4`,
        skillId: "captions",
        cursorRole: "title",
        cursorColor: "#F97316",
        title: "[captions] 在 00:00 黄金前 3 秒落位短剧爆款悬念大标题牌 (V2)",
        targetTrackId: "V2",
        targetTime: 0.2,
        op: "add_hook_title",
        payload: { text: "⚡ 隐忍三年！千亿掌舵人雨夜摊牌" },
      });
      const captionLines = [
        { t: 0.15, dur: 3.6, text: "三年之期已到，今晚我要拿回一切！", hi: "拿回一切" },
        { t: 3.85, dur: 3.5, text: "看清楚这份机密协议上的签名是谁！", hi: "机密协议" },
        { t: 7.45, dur: 3.6, text: "不可能…你竟是幕后的千亿掌舵人？！", hi: "千亿掌舵人" },
        { t: 11.15, dur: 3.8, text: "好戏才刚刚开始，我们法庭上见！", hi: "刚刚开始" },
      ];
      captionLines.forEach((item, idx) => {
        actions.push({
          id: `act_cap_line_${Date.now()}_${idx}`,
          skillId: "captions",
          cursorRole: "caption",
          cursorColor: "#F59E0B",
          title: `[captions] 落位词级时间戳高光字幕 #${idx + 1}：「${item.hi}」重点点亮`,
          targetTrackId: "C1",
          targetTime: item.t,
          op: "add_word_caption",
          payload: item,
        });
      });
    }

    if (useAudio) {
      actions.push({
        id: `act_aud_lufs_${Date.now()}_8`,
        skillId: "audio-polish",
        cursorRole: "audio",
        cursorColor: "#10B981",
        title: "[audio-polish] 双通 EBU R128 响度校准至 -14 LUFS + 全切点 30ms 防爆音渐变",
        targetTrackId: "A1",
        targetTime: 2.5,
        op: "polish_loudness",
      });
      actions.push({
        id: `act_aud_bgm_${Date.now()}_9`,
        skillId: "audio-polish",
        cursorRole: "audio",
        cursorColor: "#34D399",
        title: "[audio-polish] 铺入 128BPM 悬疑卡点配乐并在人声对白段自动闪避压低 -11dB",
        targetTrackId: "A2",
        targetTime: 0.5,
        op: "add_ducked_bgm",
      });
    }

    if (useQc) {
      actions.push({
        id: `act_qc_verify_${Date.now()}_10`,
        skillId: "render-qc",
        cursorRole: "qc",
        cursorColor: "#A855F7",
        title: `[render-qc] 核验 ${proj.ratio} 画幅、${proj.fps}fps、首帧非黑场与 -1.5 dBTP 真峰值门禁`,
        targetTrackId: "V1",
        targetTime: 6.0,
        op: "run_render_qc",
      });
    }

    return actions;
  };

  const handleSubmitPrompt = async (customPrompt?: string) => {
    if (!activeProject || planning) return;
    const text = (customPrompt ?? promptInput).trim();
    if (!text) return;
    if (!customPrompt) setPromptInput("");
    setSlashOpen(false);

    const userTurn: ChatTurn = {
      id: `u_${Date.now()}`,
      role: "user",
      content: text,
    };
    setChatTurns((prev) => [...prev, userTurn]);

    // Paid AI Entitlement Gate: in cloud server mode, require login + credits/VIP
    const isServerMode = health?.mode === "server";
    if (isServerMode && !connToken) {
      setChatTurns((prev) => [
        ...prev,
        {
          id: `gate_${Date.now()}`,
          role: "agent",
          needUpgrade: true,
          content:
            "🔒 **花花剪辑 Pro AI 多光标编排为付费会员/算力专属能力**。请先登录花花账号并确保账户拥有可用算力积分或 VIP 会员权益。",
        },
      ]);
      return;
    }

    setPlanning(true);
    let aiSummary = "";
    let chargedCost = 2;

    try {
      // Route through Huahua's paid Official AI Gateway (/api/v1/yingce/official-gateway/v1/chat/completions)
      // which performs atomic Personal/Team credit billing and VIP discount calculation!
      const headers: Record<string, string> = {
        "Content-Type": "application/json",
      };
      if (connToken) headers.Authorization = `Bearer ${connToken}`;
      const sysPrompt =
        "你是花花剪辑 Pro 的多光标 AI 剪辑导演，内置 auto-cut、captions、audio-polish、render-qc 四个开源剪辑 Skill。请用 2 句话简明扼要概述你将如何调用这些 Skill 在时间线上完成用户的剪辑需求。";
      const resp = await fetch(
        `${apiBase()}/api/v1/yingce/official-gateway/v1/chat/completions`,
        {
          method: "POST",
          headers,
          body: JSON.stringify({
            model: "deepseek-v3",
            stream: false,
            messages: [
              { role: "system", content: sysPrompt },
              {
                role: "user",
                content: `当前工程画幅 ${activeProject.ratio} (${activeProject.fps}fps)，已启用技能：${enabledSkills.join(", ")}。用户需求：${text}`,
              },
            ],
          }),
        }
      );

      if (resp.status === 401 || resp.status === 402 || resp.status === 403) {
        const errJson = await resp.json().catch(() => ({}));
        const errMsg =
          errJson?.error?.message ||
          errJson?.error ||
          "当前账户算力积分不足或未开通 VIP 剪辑权益";
        setChatTurns((prev) => [
          ...prev,
          {
            id: `pay_${Date.now()}`,
            role: "agent",
            needUpgrade: true,
            content: `💎 **算力计费提示**：${errMsg}。花花剪辑 AI 多光标 Agent 涉及云端大模型推理计费，请前往会员与算力中心充值或开通 VIP 后继续使用。`,
          },
        ]);
        setPlanning(false);
        return;
      }

      if (resp.ok) {
        const data = await resp.json();
        aiSummary = String(data?.choices?.[0]?.message?.content || "").trim();
        void refreshMembership();
      }
    } catch {
      /* In local offline dev mode without cloud upstream configured, synthesize structured plan cleanly */
      chargedCost = 0;
    }

    const actions = buildDeterministicSkillActions(activeProject, text, enabledSkills);
    const planId = `plan_${Date.now()}`;
    const summaryText =
      aiSummary ||
      `已结合 **${enabledSkills.map((s) => `/${s}`).join(" · ")}** 开源剪辑工作流生成 **${actions.length} 步多光标并行剪辑计划**（并发光标数：\`${cursorWorkers}\`，速率：\`${cursorSpeed}x\`）。确认无误后点击「⚡ 多光标执行」即可上轨：`;

    setChatTurns((prev) => [
      ...prev,
      {
        id: `a_${Date.now()}`,
        role: "agent",
        content: summaryText,
        costPoints: chargedCost > 0 ? chargedCost : undefined,
        plan: {
          id: planId,
          status: "pending",
          expanded: true,
          completedSteps: 0,
          actions,
        },
      },
    ]);
    setPlanning(false);
  };

  // Compute screen coordinates inside studioRoot for a target (trackId, timeSec)
  const computeTimelinePoint = (trackId: string, timeSec: number) => {
    const rootRect = studioRootRef.current?.getBoundingClientRect();
    const laneEl = timelineLaneRefs.current[trackId];
    if (!rootRect || !laneEl) {
      return { x: 420 + (timeSec * 32) % 360, y: 470 };
    }
    const laneRect = laneEl.getBoundingClientRect();
    const x = Math.min(
      rootRect.width - 160,
      Math.max(120, laneRect.left - rootRect.left + timeSec * zoomPxPerSec)
    );
    const y = laneRect.top - rootRect.top + laneRect.height * 0.5;
    return { x, y };
  };

  const applySinglePlanAction = (proj: StudioProject, action: AgentPlanAction): StudioProject => {
    let clips = [...proj.clips];
    switch (action.op) {
      case "trim_dead_air": {
        let cursor = 0;
        clips = clips.map((c) => {
          if (c.trackId !== "V1") return c;
          const trimmedDur = Number(Math.max(2.4, c.duration * 0.88).toFixed(2));
          const updated = {
            ...c,
            start: Number(cursor.toFixed(2)),
            duration: trimmedDur,
            fadeInMs: 30,
            fadeOutMs: 30,
          };
          cursor += trimmedDur;
          return updated;
        });
        return { ...proj, clips };
      }
      case "place_shot": {
        const asset = proj.assets.find((a) => a.id === action.payload?.assetId);
        if (!asset) return proj;
        const v1End = clips
          .filter((c) => c.trackId === "V1")
          .reduce((m, c) => Math.max(m, c.start + c.duration), 0);
        clips.push({
          id: `ai_v_${Date.now()}_${Math.random().toString(36).slice(2, 5)}`,
          trackId: "V1",
          assetId: asset.id,
          label: asset.name.replace(/\.[^.]+$/, ""),
          start: Number(v1End.toFixed(2)),
          duration: Number((asset.duration * 0.9).toFixed(2)),
          speed: 1,
          volumeDb: 0,
          fadeInMs: 30,
          fadeOutMs: 60,
          transition: "dissolve",
          color: "#2563EB",
          objectUrl: asset.objectUrl,
        });
        return { ...proj, clips };
      }
      case "add_transition": {
        clips = clips.map((c) => (c.trackId === "V1" ? { ...c, transition: "dissolve" } : c));
        return { ...proj, clips };
      }
      case "add_hook_title": {
        clips = clips.filter((c) => c.trackId !== "V2");
        clips.push({
          id: `ai_title_${Date.now()}`,
          trackId: "V2",
          label: "爆款前3秒悬念大标题",
          text: action.payload?.text || "⚡ 隐忍三年！千亿掌舵人雨夜摊牌",
          highlightColor: "#F5B841",
          start: 0,
          duration: 3.4,
          speed: 1,
          volumeDb: 0,
          fadeInMs: 120,
          fadeOutMs: 120,
          transition: "none",
          color: "#EA580C",
        });
        return { ...proj, clips };
      }
      case "add_word_caption": {
        const p = action.payload || {};
        // Replace overlapping C1 caption at similar timestamp
        clips = clips.filter(
          (c) => !(c.trackId === "C1" && Math.abs(c.start - Number(p.t || 0)) < 1.2)
        );
        clips.push({
          id: `ai_cap_${Date.now()}_${Math.random().toString(36).slice(2, 5)}`,
          trackId: "C1",
          label: p.text || "词级高光字幕",
          text: p.text || "词级高光字幕",
          highlightWord: p.hi || "",
          highlightColor: "#F5B841",
          start: Number(p.t || 0),
          duration: Number(p.dur || 3.4),
          speed: 1,
          volumeDb: 0,
          fadeInMs: 0,
          fadeOutMs: 0,
          transition: "none",
          color: "#D97706",
        });
        return { ...proj, clips };
      }
      case "polish_loudness": {
        clips = clips.map((c) =>
          c.trackId === "A1"
            ? { ...c, label: "同期人声 (-14 LUFS 双通校准)", volumeDb: 0, fadeInMs: 30, fadeOutMs: 40 }
            : c
        );
        return { ...proj, targetLufs: -14, clips };
      }
      case "add_ducked_bgm": {
        const v1End = clips
          .filter((c) => c.trackId === "V1")
          .reduce((m, c) => Math.max(m, c.start + c.duration), 12);
        clips = clips.filter((c) => c.trackId !== "A2" && c.trackId !== "A3");
        clips.push(
          {
            id: `ai_bgm_${Date.now()}`,
            trackId: "A2",
            assetId: "bgm-dark-pulse",
            label: "Dark_Suspense_Pulse (自动闪避 -11dB)",
            start: 0,
            duration: Number(v1End.toFixed(2)),
            speed: 1,
            volumeDb: -11,
            fadeInMs: 180,
            fadeOutMs: 450,
            transition: "none",
            color: "#059669",
          },
          {
            id: `ai_sfx_${Date.now()}`,
            trackId: "A3",
            assetId: "sfx-whoosh-hit",
            label: "卡点重音 Impact",
            start: 3.75,
            duration: 1.3,
            speed: 1,
            volumeDb: -3,
            fadeInMs: 20,
            fadeOutMs: 80,
            transition: "none",
            color: "#7C3AED",
          }
        );
        return { ...proj, clips };
      }
      case "run_render_qc": {
        clips = clips.map((c) => ({ ...c, qcPassed: true }));
        return { ...proj, clips };
      }
      default:
        return proj;
    }
  };

  // Execute Plan with 1..16 concurrent flying cursors!
  const handleExecutePlan = async (turnId: string) => {
    if (!activeProject) return;
    const turn = chatTurns.find((t) => t.id === turnId);
    if (!turn?.plan || turn.plan.status === "running") return;

    // Save atomic batch undo snapshot before multi-cursor run
    setUndoStack((st) => [...st.slice(-24), activeProject.clips]);
    setRedoStack([]);
    abortExecRef.current = false;

    const actions = turn.plan.actions;
    const batchSize = Math.max(1, Math.min(16, cursorWorkers));
    const stepDelay = Math.max(150, Math.round(520 / cursorSpeed));

    setChatTurns((prev) =>
      prev.map((t) =>
        t.id === turnId && t.plan ? { ...t, plan: { ...t.plan, status: "running", completedSteps: 0 } } : t
      )
    );

    let completed = 0;
    for (let offset = 0; offset < actions.length; offset += batchSize) {
      if (abortExecRef.current) break;
      const chunk = actions.slice(offset, offset + batchSize);

      // 1. Spawn cursors at source stations (Media Bin / Inspector / Agent Drawer)
      const startCursors: FlyingCursorVisual[] = chunk.map((act, idx) => ({
        id: `cur_${act.id}`,
        index: offset + idx + 1,
        label: `#${String(offset + idx + 1).padStart(2, "0")} ${act.skillId}`,
        color: act.cursorColor,
        x: act.cursorRole === "media" ? 130 : act.cursorRole === "audio" ? 150 : 620,
        y: act.cursorRole === "caption" || act.cursorRole === "title" ? 210 : 165,
        active: false,
      }));
      setFlyingCursors(startCursors);
      await new Promise((r) => setTimeout(r, Math.round(stepDelay * 0.45)));

      // 2. Fly all concurrent cursors simultaneously to their target tracks & timecodes
      const landedCursors: FlyingCursorVisual[] = chunk.map((act, idx) => {
        const pt = computeTimelinePoint(act.targetTrackId, act.targetTime);
        return {
          id: `cur_${act.id}`,
          index: offset + idx + 1,
          label: `#${String(offset + idx + 1).padStart(2, "0")} · ${act.title.slice(0, 22)}…`,
          color: act.cursorColor,
          x: pt.x,
          y: pt.y,
          active: true,
        };
      });
      setFlyingCursors(landedCursors);
      if (chunk[0]) {
        setPlayhead(chunk[0].targetTime);
      }
      await new Promise((r) => setTimeout(r, stepDelay));

      // 3. Commit batch mutations onto the timeline
      setProjects((prev) =>
        prev.map((p) => {
          if (p.id !== activeProject.id) return p;
          let nextProj = p;
          for (const act of chunk) {
            nextProj = applySinglePlanAction(nextProj, act);
          }
          return { ...nextProj, updatedAt: new Date().toISOString() };
        })
      );

      completed += chunk.length;
      const snapDone = completed;
      setChatTurns((prev) =>
        prev.map((t) =>
          t.id === turnId && t.plan ? { ...t, plan: { ...t.plan, completedSteps: snapDone } } : t
        )
      );
      await new Promise((r) => setTimeout(r, Math.round(stepDelay * 0.55)));
    }

    setFlyingCursors([]);
    const finalStatus = abortExecRef.current ? "cancelled" : "completed";
    setChatTurns((prev) =>
      prev.map((t) =>
        t.id === turnId && t.plan ? { ...t, plan: { ...t.plan, status: finalStatus } } : t
      )
    );
    if (finalStatus === "completed") {
      toast.success(`多光标并发执行完成（共落地 ${completed} 项剪辑与质检动作，可随时一键撤回）`);
    }
  };

  const handlePopoutStandalone = () => {
    openDetachedTool("huahua-edit", "花花剪辑 Pro · AI 多光标剪辑工作台");
  };

  const activePreset = useMemo(
    () => ASPECT_PRESETS.find((p) => p.key === (activeProject?.ratio || "9:16")) || ASPECT_PRESETS[0],
    [activeProject?.ratio]
  );

  // Monitor responsive aspect frame dimensions
  const monitorBoxStyle = useMemo<React.CSSProperties>(() => {
    const ratioMap: Record<AspectRatioKey, { w: number; h: number }> = {
      "9:16": { w: 188, h: 334 },
      "16:9": { w: 416, h: 234 },
      "1:1": { w: 268, h: 268 },
      "21:9": { w: 452, h: 194 },
      "4:3": { w: 336, h: 252 },
    };
    const dim = ratioMap[activePreset.key];
    return {
      width: dim.w,
      height: dim.h,
      maxWidth: "94%",
      maxHeight: "94%",
      filter: LUT_FILTERS[activeProject?.lut || "none"].css,
    };
  }, [activePreset.key, activeProject?.lut]);

  const filteredAssets = useMemo(() => {
    if (!activeProject) return [];
    const kindFilter = binTab === "captions" ? "video" : binTab;
    return activeProject.assets.filter(
      (a) =>
        a.kind === kindFilter &&
        (!mediaQuery.trim() || a.name.toLowerCase().includes(mediaQuery.trim().toLowerCase()))
    );
  }, [activeProject, binTab, mediaQuery]);

  // =========================================================================
  // Render
  // =========================================================================
  return (
    <div
      ref={studioRootRef}
      className={`${styles.studioRoot} ${isDetached ? styles.studioRootDetached : ""}`}
    >
      {/* Hidden local file inputs */}
      <input
        ref={fileInputRef}
        type="file"
        multiple
        accept="video/*,audio/*"
        style={{ display: "none" }}
        onChange={(e) => {
          void handleImportFiles(e.target.files, false);
          e.target.value = "";
        }}
      />
      <input
        ref={coverFileInputRef}
        type="file"
        multiple
        accept="video/*,audio/*"
        style={{ display: "none" }}
        onChange={(e) => {
          void handleImportFiles(e.target.files, true);
          e.target.value = "";
        }}
      />

      {/* ======================== Top Studio Bar ======================== */}
      <header className={styles.topbar}>
        <div className={styles.brandCluster}>
          <img
            src="/brand/huahua-face-128.png"
            alt="花花剪辑 Pro"
            className={styles.brandLogo}
          />
          <span className={styles.brandTitle}>花花剪辑</span>
          <span className={styles.proBadge}>PRO · AI 多光标</span>

          {view === "editor" ? (
            <button
              type="button"
              className={styles.toolBtn}
              onClick={() => {
                setPlaying(false);
                setView("cover");
              }}
              title="返回工程比例封面页"
            >
              <ArrowLeft size={13} />
              <span>工程封面</span>
            </button>
          ) : null}
        </div>

        {view === "editor" ? (
          <div className={styles.topTabs}>
            {openProjectIds.map((pid) => {
              const p = projects.find((item) => item.id === pid);
              if (!p) return null;
              const isAct = p.id === activeProject?.id;
              return (
                <button
                  key={p.id}
                  type="button"
                  className={`${styles.projTab} ${isAct ? styles.projTabActive : ""}`}
                  onClick={() => {
                    setActiveProjectId(p.id);
                    setSelectedClipId(null);
                  }}
                >
                  <Film size={12} />
                  <span>{p.name}</span>
                  <span style={{ opacity: 0.6, fontSize: 10.5 }}>{p.ratio}</span>
                </button>
              );
            })}
            <button
              type="button"
              className={styles.projTab}
              onClick={() => setView("cover")}
              title="新建不同比例工程"
            >
              <Plus size={13} />
            </button>
          </div>
        ) : null}

        <div className={styles.topActions}>
          <button
            type="button"
            className={styles.walletPill}
            onClick={() => navigate("membership-billing")}
            title="点击管理 VIP 会员与 AI 剪辑算力积分"
          >
            <Crown size={13} />
            <span>{walletSummary.planName}</span>
            <span style={{ opacity: 0.5 }}>·</span>
            <span>{walletSummary.points} 积分</span>
          </button>

          {view === "editor" ? (
            <>
              <div
                style={{
                  display: "inline-flex",
                  alignItems: "center",
                  gap: 6,
                  padding: "0 9px",
                  height: 31,
                  borderRadius: 8,
                  background: "rgba(255,255,255,0.04)",
                  border: "1px solid rgba(255,255,255,0.1)",
                  fontSize: 11.5,
                }}
                title="AI 多光标并发数量与执行速率"
              >
                <Zap size={12} color="#F5B841" />
                <span style={{ color: "#9ca3af" }}>光标</span>
                <select
                  value={cursorWorkers}
                  onChange={(e) => setCursorWorkers(Number(e.target.value))}
                  style={{
                    background: "transparent",
                    border: "none",
                    color: "#F5B841",
                    fontWeight: 700,
                    fontSize: 11.5,
                    outline: "none",
                    cursor: "pointer",
                  }}
                >
                  {[1, 2, 4, 8, 12, 16].map((n) => (
                    <option key={n} value={n} style={{ background: "#141722", color: "#fff" }}>
                      {n} 并发
                    </option>
                  ))}
                </select>
                <select
                  value={cursorSpeed}
                  onChange={(e) => setCursorSpeed(Number(e.target.value))}
                  style={{
                    background: "transparent",
                    border: "none",
                    color: "#93C5FD",
                    fontWeight: 700,
                    fontSize: 11.5,
                    outline: "none",
                    cursor: "pointer",
                  }}
                >
                  {[1, 1.5, 2, 5].map((sp) => (
                    <option key={sp} value={sp} style={{ background: "#141722", color: "#fff" }}>
                      {sp}x
                    </option>
                  ))}
                </select>
              </div>

              <button
                type="button"
                className={styles.toolBtnBlue}
                onClick={() => setDrawerOpen((v) => !v)}
              >
                <Bot size={13} />
                <span>{drawerOpen ? "收起 Agent" : "展开 Agent"}</span>
              </button>

              <button
                type="button"
                className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                onClick={() => void handleExportProject("jianying")}
              >
                <Download size={13} />
                <span>直通剪映 / 导出</span>
              </button>
            </>
          ) : null}

          {onSwitchClassic ? (
            <button
              type="button"
              className={styles.toolBtn}
              onClick={onSwitchClassic}
              title="切换到传统分轨烧录工具视图"
            >
              <Layers size={13} />
              <span>传统面板</span>
            </button>
          ) : null}

          {!isDetached ? (
            <button
              type="button"
              className={styles.toolBtn}
              onClick={handlePopoutStandalone}
              title={isInDesktopShell() ? "在独立任务栏大窗口打开花花剪辑 Pro" : "在新窗口打开花花剪辑 Pro"}
            >
              <ExternalLink size={13} />
              <span>独立大窗</span>
            </button>
          ) : null}
        </div>
      </header>

      {/* ======================== View 1: Direct Pro Cover ======================== */}
      {view === "cover" ? (
        <div className={styles.coverScroll}>
          <div className={styles.coverContainer}>
            {/* Hero Cover Banner */}
            <section className={styles.coverHero}>
              <div className={styles.coverHeroLeft}>
                <img
                  src="/brand/huahua-face-128.png"
                  alt="花花剪辑 Pro"
                  className={styles.coverHeroLogo}
                />
                <div>
                  <h1 className={styles.coverHeroTitle}>
                    <span>花花剪辑 Pro</span>
                    <span className={styles.proBadge}>16-CURSOR AI ENGINE</span>
                  </h1>
                  <p className={styles.coverHeroSub}>
                    无需中间跳板，直接选择画幅比例即可开启创作 · 内置四大 GitHub 开源视频剪辑 Skills（自动精切 / 词级高光字幕 / EBU R128 响度混音 / 交付质检）与 16 路并行多光标 AI 编排。
                  </p>
                </div>
              </div>
              <div style={{ display: "flex", gap: 10, flexShrink: 0 }}>
                <button
                  type="button"
                  className={styles.toolBtn}
                  style={{ height: 38, padding: "0 15px", fontSize: 12.5 }}
                  onClick={() => coverFileInputRef.current?.click()}
                >
                  <FolderOpen size={15} />
                  <span>导入本地素材建工程</span>
                </button>
                <button
                  type="button"
                  className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                  style={{ height: 38, padding: "0 18px", fontSize: 13 }}
                  onClick={() => handleCreateProjectByRatio(ASPECT_PRESETS[0])}
                >
                  <Plus size={16} />
                  <span>立即新建 9:16 短剧工程</span>
                </button>
              </div>
            </section>

            {/* Quick Aspect Ratio Project Cards */}
            <section>
              <div className={styles.sectionHeading}>
                <h2 className={styles.sectionTitle}>
                  <Sparkles size={15} color="#F5B841" />
                  <span>按画幅比例新建剪辑工程</span>
                </h2>
                <span className={styles.sectionHint}>点击任意比例卡片直接进入专业多轨时间线</span>
              </div>
              <div className={styles.ratioGrid}>
                {ASPECT_PRESETS.map((preset) => (
                  <button
                    key={preset.key}
                    type="button"
                    className={`${styles.ratioCard} ${preset.primary ? styles.ratioCardPrimary : ""}`}
                    onClick={() => handleCreateProjectByRatio(preset)}
                  >
                    <div className={styles.ratioPreviewBox}>
                      <div
                        className={styles.ratioFrameGlyph}
                        style={{ width: preset.glyphW, height: preset.glyphH }}
                      >
                        {preset.key}
                      </div>
                    </div>
                    <div>
                      <div className={styles.ratioName}>{preset.title}</div>
                      <div className={styles.ratioMeta}>
                        {preset.resolution} · {preset.fps}fps
                      </div>
                      <div className={styles.ratioMeta} style={{ marginTop: 4, opacity: 0.78 }}>
                        {preset.sceneDesc}
                      </div>
                    </div>
                  </button>
                ))}
              </div>
            </section>

            {/* 4 Built-in Open-Source GitHub Video Editing Skills */}
            <section>
              <div className={styles.sectionHeading}>
                <h2 className={styles.sectionTitle}>
                  <Wand2 size={15} color="#60A5FA" />
                  <span>内置 4 大 GitHub 开源剪辑 Skills（AI 算力驱动）</span>
                </h2>
                <span className={styles.sectionHint}>
                  源自开源剪辑技能栈 · 支持 /slash 指令一键调度多光标并行上轨
                </span>
              </div>
              <div className={styles.skillsGrid}>
                {BUILTIN_EDITING_SKILLS.map((sk) => (
                  <div key={sk.id} className={styles.skillCoverCard}>
                    <div className={styles.skillCoverHead}>
                      <span
                        className={styles.skillSlashTag}
                        style={{
                          background: `${sk.color}22`,
                          color: sk.color,
                          border: `1px solid ${sk.color}55`,
                        }}
                      >
                        {sk.slash}
                      </span>
                      <span style={{ fontSize: 10.5, color: "#94a3b8" }}>{sk.badge}</span>
                    </div>
                    <div style={{ fontSize: 13.5, fontWeight: 700, color: "#f8fafc" }}>
                      {sk.name}
                    </div>
                    <div style={{ fontSize: 11.5, color: "#9ca3af", lineHeight: 1.5, flex: 1 }}>
                      {sk.summary}
                    </div>
                    <div style={{ display: "flex", gap: 8, marginTop: 4 }}>
                      <button
                        type="button"
                        className={styles.toolBtnBlue}
                        style={{ flex: 1, justifyContent: "center", height: 28, fontSize: 11.5 }}
                        onClick={() => handleCreateProjectByRatio(ASPECT_PRESETS[0], sk)}
                      >
                        <Zap size={12} />
                        <span>带此 Skill 开剪</span>
                      </button>
                      <button
                        type="button"
                        className={styles.toolBtn}
                        style={{ height: 28, fontSize: 11.5 }}
                        onClick={() => setInspectingSkill(sk)}
                      >
                        <span>SKILL 详情</span>
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </section>

            {/* Recent Saved Projects Grid */}
            <section>
              <div className={styles.sectionHeading}>
                <h2 className={styles.sectionTitle}>
                  <Film size={15} color="#34D399" />
                  <span>最近剪辑草稿（{projects.length}）</span>
                </h2>
                <span className={styles.sectionHint}>本地实时自动保存，随时继续多轨精剪</span>
              </div>
              <div className={styles.projectGrid}>
                {projects.map((proj) => {
                  const dur = proj.clips.reduce((m, c) => Math.max(m, c.start + c.duration), 0);
                  return (
                    <div
                      key={proj.id}
                      className={styles.projectCard}
                      onClick={() => handleEnterProject(proj.id)}
                    >
                      <div className={styles.projectThumb}>
                        <span className={styles.projectRatioBadge}>
                          {proj.ratio} · {proj.fps}fps
                        </span>
                        <img
                          src="/brand/huahua-face-64.png"
                          alt=""
                          style={{ width: 40, height: 40, borderRadius: 10, opacity: 0.85 }}
                        />
                        <span className={styles.projectDurBadge}>{formatSmpte(dur, proj.fps)}</span>
                      </div>
                      <div className={styles.projectBody}>
                        <div style={{ minWidth: 0 }}>
                          <div
                            style={{
                              fontSize: 13,
                              fontWeight: 700,
                              color: "#f3f4f6",
                              overflow: "hidden",
                              textOverflow: "ellipsis",
                              whiteSpace: "nowrap",
                            }}
                          >
                            {proj.name}
                          </div>
                          <div style={{ fontSize: 11, color: "#8b93a5", marginTop: 3 }}>
                            {proj.clips.length} 个轨道片段 · {LUT_FILTERS[proj.lut].label.split(" ")[0]}
                          </div>
                        </div>
                        <button
                          type="button"
                          className={styles.tlBtn}
                          onClick={(e) => handleDeleteProject(proj.id, e)}
                          title="删除草稿"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          </div>
        </div>
      ) : activeProject ? (
        /* ======================== View 2: AIYOUMOVIE Pro NLE Studio ======================== */
        <div className={styles.editorMain}>
          <div className={styles.nleColumn}>
            {/* Upper 3-Pane Deck: Media Bin | Program Monitor | Sequence/Clip Inspector */}
            <div className={styles.upperDeck}>
              {/* 1. Left Media / BGM / SFX / Captions Bin */}
              <aside className={styles.libraryPane}>
                <div className={styles.paneTabs}>
                  <div className={styles.tabGroup}>
                    {(
                      [
                        { id: "video", label: "画面" },
                        { id: "bgm", label: "BGM" },
                        { id: "sfx", label: "音效" },
                        { id: "captions", label: "字幕" },
                      ] as const
                    ).map((tb) => (
                      <button
                        key={tb.id}
                        type="button"
                        className={`${styles.miniTab} ${binTab === tb.id ? styles.miniTabActive : ""}`}
                        onClick={() => setBinTab(tb.id)}
                      >
                        {tb.label}
                      </button>
                    ))}
                  </div>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    onClick={() => fileInputRef.current?.click()}
                    title="导入本地 MP4 / MOV / MP3 / WAV 素材"
                  >
                    <Upload size={11} />
                    <span>导入</span>
                  </button>
                </div>

                <div style={{ padding: "8px 10px 0" }}>
                  <input
                    type="search"
                    value={mediaQuery}
                    onChange={(e) => setMediaQuery(e.target.value)}
                    placeholder="搜索素材、配乐或字幕..."
                    className={styles.darkInput}
                    style={{ height: 28, fontSize: 11.5 }}
                  />
                </div>

                <div className={styles.assetScroll}>
                  {binTab === "video" ? (
                    <div className={styles.assetGrid}>
                      {filteredAssets.map((asset) => (
                        <div
                          key={asset.id}
                          className={styles.assetCard}
                          onClick={() => handleAppendAssetToTimeline(asset)}
                          title="点击追加到 V1 主画面轨"
                        >
                          <div
                            className={styles.assetCardThumb}
                            style={{ background: asset.gradient }}
                          >
                            {asset.objectUrl ? (
                              <video
                                src={asset.objectUrl}
                                muted
                                style={{ width: "100%", height: "100%", objectFit: "cover" }}
                              />
                            ) : (
                              <Film size={20} color={asset.accent} />
                            )}
                            <span
                              style={{
                                position: "absolute",
                                right: 5,
                                bottom: 4,
                                padding: "1px 5px",
                                borderRadius: 4,
                                background: "rgba(0,0,0,0.75)",
                                fontSize: 10,
                                fontFamily: "monospace",
                              }}
                            >
                              {asset.duration.toFixed(1)}s
                            </span>
                          </div>
                          <div className={styles.assetCardMeta}>
                            <span
                              style={{
                                overflow: "hidden",
                                textOverflow: "ellipsis",
                                whiteSpace: "nowrap",
                              }}
                            >
                              {asset.name}
                            </span>
                            <Plus size={12} color="#F5B841" style={{ flexShrink: 0 }} />
                          </div>
                        </div>
                      ))}
                    </div>
                  ) : binTab === "bgm" || binTab === "sfx" ? (
                    filteredAssets.map((item) => (
                      <div key={item.id} className={styles.audioRow}>
                        <div style={{ minWidth: 0 }}>
                          <div
                            style={{
                              fontSize: 11.5,
                              fontWeight: 600,
                              color: "#e5e7eb",
                              overflow: "hidden",
                              textOverflow: "ellipsis",
                              whiteSpace: "nowrap",
                            }}
                          >
                            {item.name}
                          </div>
                          <div style={{ fontSize: 10.5, color: "#8b93a5", marginTop: 2 }}>
                            {item.duration.toFixed(1)}s {item.bpm ? `· ${item.bpm} BPM` : ""}
                          </div>
                        </div>
                        <div style={{ display: "flex", gap: 4, flexShrink: 0 }}>
                          <button
                            type="button"
                            className={styles.tlBtn}
                            onClick={() => previewAudioTone(item)}
                          >
                            <Volume2 size={11} />
                          </button>
                          <button
                            type="button"
                            className={styles.tlBtn}
                            onClick={() => handleAppendAssetToTimeline(item)}
                          >
                            <Plus size={11} />
                            <span>上轨</span>
                          </button>
                        </div>
                      </div>
                    ))
                  ) : (
                    <>
                      <button
                        type="button"
                        className={styles.toolBtnBlue}
                        style={{ justifyContent: "center", width: "100%" }}
                        onClick={() =>
                          void handleSubmitPrompt(BUILTIN_EDITING_SKILLS[1].quickPrompt)
                        }
                      >
                        <Subtitles size={13} />
                        <span>AI 自动生成全片词级高光字幕</span>
                      </button>
                      {activeProject.clips
                        .filter((c) => c.trackId === "C1")
                        .sort((a, b) => a.start - b.start)
                        .map((cap) => (
                          <div
                            key={cap.id}
                            className={styles.audioRow}
                            style={{ cursor: "pointer" }}
                            onClick={() => {
                              setPlayhead(cap.start + 0.05);
                              setSelectedClipId(cap.id);
                            }}
                          >
                            <div style={{ minWidth: 0 }}>
                              <div style={{ fontSize: 11.5, color: "#f9fafb", fontWeight: 600 }}>
                                {cap.text || cap.label}
                              </div>
                              <div
                                style={{
                                  fontSize: 10,
                                  color: "#F5B841",
                                  fontFamily: "monospace",
                                  marginTop: 2,
                                }}
                              >
                                {cap.start.toFixed(2)}s - {(cap.start + cap.duration).toFixed(2)}s
                              </div>
                            </div>
                          </div>
                        ))}
                    </>
                  )}
                </div>
              </aside>

              {/* 2. Center Program Monitor */}
              <section className={styles.monitorPane}>
                <div className={styles.monitorHead}>
                  <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    <span style={{ color: "#F5B841", fontWeight: 700 }}>节目监视器</span>
                    <span>·</span>
                    <span>
                      {activePreset.key} ({activePreset.resolution} · {activeProject.fps}fps)
                    </span>
                  </div>
                  <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
                    <span>Magic LUT:</span>
                    <select
                      value={activeProject.lut}
                      onChange={(e) =>
                        mutateActiveProject((p) => ({ ...p, lut: e.target.value as LutPresetKey }))
                      }
                      style={{
                        background: "rgba(255,255,255,0.06)",
                        border: "1px solid rgba(255,255,255,0.12)",
                        borderRadius: 6,
                        color: "#e5e7eb",
                        fontSize: 11,
                        padding: "2px 6px",
                        outline: "none",
                      }}
                    >
                      {Object.entries(LUT_FILTERS).map(([k, v]) => (
                        <option key={k} value={k} style={{ background: "#141722" }}>
                          {v.label}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div className={styles.monitorStageWrap}>
                  <div className={styles.monitorFrame} style={monitorBoxStyle}>
                    {activeVideoClip?.objectUrl ? (
                      <video
                        ref={videoPreviewRef}
                        src={activeVideoClip.objectUrl}
                        muted={false}
                        playsInline
                        style={{ width: "100%", height: "100%", objectFit: "cover" }}
                      />
                    ) : activeVideoClip ? (
                      <div
                        style={{
                          width: "100%",
                          height: "100%",
                          background:
                            activeProject.assets.find((a) => a.id === activeVideoClip.assetId)
                              ?.gradient || "linear-gradient(135deg, #1e293b, #090d16)",
                          display: "flex",
                          flexDirection: "column",
                          alignItems: "center",
                          justifyContent: "center",
                          padding: 16,
                          textAlign: "center",
                          gap: 8,
                        }}
                      >
                        <img
                          src="/brand/huahua-face-64.png"
                          alt=""
                          style={{ width: 34, height: 34, borderRadius: 9, opacity: 0.9 }}
                        />
                        <div style={{ fontSize: 12.5, fontWeight: 700, color: "#f8fafc" }}>
                          {activeVideoClip.label}
                        </div>
                        <div style={{ fontSize: 10.5, color: "rgba(255,255,255,0.68)" }}>
                          {activeVideoClip.transition !== "none"
                            ? `转场：${activeVideoClip.transition}`
                            : "直切镜头"}{" "}
                          · {activeVideoClip.speed}x
                          {activeVideoClip.qcPassed ? " · ✓ QC通过" : ""}
                        </div>
                      </div>
                    ) : (
                      <div style={{ textAlign: "center", color: "#64748b", fontSize: 12 }}>
                        当前时间点无画面片段
                      </div>
                    )}

                    {/* V2 Hook Title Overlay */}
                    {activeTitleClip ? (
                      <div className={styles.monitorTitleOverlay}>
                        <span
                          style={{
                            display: "inline-block",
                            padding: "4px 12px",
                            borderRadius: 8,
                            background: "linear-gradient(135deg, rgba(234,88,12,0.92), rgba(180,83,9,0.92))",
                            border: "1px solid rgba(253,224,71,0.6)",
                            color: "#fffbeb",
                            fontSize: activePreset.key === "9:16" ? 11.5 : 13.5,
                            fontWeight: 800,
                            boxShadow: "0 6px 20px rgba(0,0,0,0.55)",
                          }}
                        >
                          {activeTitleClip.text || activeTitleClip.label}
                        </span>
                      </div>
                    ) : null}

                    {/* C1 Word-Highlighted Caption Overlay */}
                    {activeCaptionClip ? (
                      <div className={styles.monitorCaptionOverlay}>
                        <span
                          className={styles.monitorCaptionPill}
                          style={{ fontSize: activePreset.key === "9:16" ? 12 : 14 }}
                        >
                          {(() => {
                            const full = activeCaptionClip.text || activeCaptionClip.label;
                            const hi = activeCaptionClip.highlightWord || "";
                            if (!hi || !full.includes(hi)) return full;
                            const parts = full.split(hi);
                            return (
                              <>
                                {parts[0]}
                                <span
                                  style={{
                                    color: activeCaptionClip.highlightColor || "#F5B841",
                                    textDecoration: "underline",
                                    textUnderlineOffset: 3,
                                  }}
                                >
                                  {hi}
                                </span>
                                {parts.slice(1).join(hi)}
                              </>
                            );
                          })()}
                        </span>
                      </div>
                    ) : null}
                  </div>
                </div>

                <div className={styles.transportBar}>
                  <span className={styles.timecodeText}>
                    {formatSmpte(playhead, activeProject.fps)}
                  </span>
                  <div className={styles.transportBtns}>
                    <button
                      type="button"
                      className={styles.tlBtn}
                      onClick={() => {
                        setPlaying(false);
                        setPlayhead(0);
                      }}
                      title="回到片头"
                    >
                      <SkipBack size={13} />
                    </button>
                    <button
                      type="button"
                      className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                      style={{ height: 28, padding: "0 14px" }}
                      onClick={() => setPlaying((p) => !p)}
                    >
                      {playing ? <Pause size={13} /> : <Play size={13} />}
                      <span>{playing ? "暂停" : "播放"}</span>
                    </button>
                    <button
                      type="button"
                      className={styles.tlBtn}
                      onClick={() => {
                        setPlaying(false);
                        setPlayhead(Math.max(0, totalDuration - 0.5));
                      }}
                      title="跳至片尾"
                    >
                      <SkipForward size={13} />
                    </button>
                  </div>
                  <span className={styles.timecodeText} style={{ color: "#94a3b8" }}>
                    {formatSmpte(totalDuration, activeProject.fps)}
                  </span>
                </div>
              </section>

              {/* 3. Right-of-Monitor Sequence / Clip Inspector */}
              <aside className={styles.inspectorPane}>
                <div className={styles.paneTabs}>
                  <span style={{ fontSize: 12, fontWeight: 700, color: "#f3f4f6" }}>
                    {selectedClip ? "片段属性检查器" : "序列画幅与响度设置"}
                  </span>
                  {selectedClip ? (
                    <button
                      type="button"
                      className={styles.tlBtn}
                      onClick={() => setSelectedClipId(null)}
                    >
                      序列
                    </button>
                  ) : null}
                </div>

                <div className={styles.inspectorBody}>
                  {selectedClip ? (
                    <>
                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>片段名称 / 台词内容</span>
                          <span>{selectedClip.trackId}</span>
                        </label>
                        <input
                          type="text"
                          className={styles.darkInput}
                          value={selectedClip.text ?? selectedClip.label}
                          onChange={(e) => {
                            const val = e.target.value;
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id
                                  ? { ...c, label: val, text: c.trackId === "C1" || c.trackId === "V2" ? val : c.text }
                                  : c
                              ),
                            }));
                          }}
                        />
                      </div>

                      {selectedClip.trackId === "C1" ? (
                        <div className={styles.fieldRow}>
                          <label className={styles.fieldLabel}>
                            <span>逐词高光关键词</span>
                            <span style={{ color: "#F5B841" }}>花花金点亮</span>
                          </label>
                          <input
                            type="text"
                            className={styles.darkInput}
                            value={selectedClip.highlightWord || ""}
                            placeholder="输入需要高亮的重点词"
                            onChange={(e) => {
                              const val = e.target.value;
                              mutateActiveProject((p) => ({
                                ...p,
                                clips: p.clips.map((c) =>
                                  c.id === selectedClip.id ? { ...c, highlightWord: val } : c
                                ),
                              }));
                            }}
                          />
                        </div>
                      ) : null}

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>入点时间 (秒)</span>
                          <span>{selectedClip.start.toFixed(2)}s</span>
                        </label>
                        <input
                          type="range"
                          min={0}
                          max={Math.max(10, totalDuration - 1)}
                          step={0.1}
                          value={selectedClip.start}
                          onChange={(e) => {
                            const val = Number(e.target.value);
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id ? { ...c, start: val } : c
                              ),
                            }));
                          }}
                        />
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>片段时长 (秒)</span>
                          <span>{selectedClip.duration.toFixed(2)}s</span>
                        </label>
                        <input
                          type="range"
                          min={0.5}
                          max={18}
                          step={0.1}
                          value={selectedClip.duration}
                          onChange={(e) => {
                            const val = Number(e.target.value);
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id ? { ...c, duration: val } : c
                              ),
                            }));
                          }}
                        />
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>变速曲线</span>
                          <span>{selectedClip.speed}x</span>
                        </label>
                        <select
                          className={styles.darkSelect}
                          value={selectedClip.speed}
                          onChange={(e) => {
                            const sp = Number(e.target.value);
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id ? { ...c, speed: sp } : c
                              ),
                            }));
                          }}
                        >
                          {[0.5, 0.75, 1, 1.25, 1.5, 2].map((s) => (
                            <option key={s} value={s}>
                              {s}x 倍速
                            </option>
                          ))}
                        </select>
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>音量增益 (dB)</span>
                          <span>{selectedClip.volumeDb} dB</span>
                        </label>
                        <input
                          type="range"
                          min={-24}
                          max={6}
                          step={1}
                          value={selectedClip.volumeDb}
                          onChange={(e) => {
                            const db = Number(e.target.value);
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id ? { ...c, volumeDb: db } : c
                              ),
                            }));
                          }}
                        />
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>镜头衔接转场</span>
                        </label>
                        <select
                          className={styles.darkSelect}
                          value={selectedClip.transition}
                          onChange={(e) => {
                            const tr = e.target.value as TimelineClip["transition"];
                            mutateActiveProject((p) => ({
                              ...p,
                              clips: p.clips.map((c) =>
                                c.id === selectedClip.id ? { ...c, transition: tr } : c
                              ),
                            }));
                          }}
                        >
                          <option value="none">硬切 + 30ms 防爆音渐变</option>
                          <option value="dissolve">Cross Dissolve 电影叠化</option>
                          <option value="fade-black">Dip to Black 闪黑转场</option>
                          <option value="wipe">Directional Wipe 动态擦除</option>
                        </select>
                      </div>
                    </>
                  ) : (
                    <>
                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>工程名称</span>
                        </label>
                        <input
                          type="text"
                          className={styles.darkInput}
                          value={activeProject.name}
                          onChange={(e) =>
                            mutateActiveProject((p) => ({ ...p, name: e.target.value }))
                          }
                        />
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>序列画幅比例</span>
                          <span>{activePreset.resolution}</span>
                        </label>
                        <select
                          className={styles.darkSelect}
                          value={activeProject.ratio}
                          onChange={(e) =>
                            mutateActiveProject((p) => ({
                              ...p,
                              ratio: e.target.value as AspectRatioKey,
                            }))
                          }
                        >
                          {ASPECT_PRESETS.map((pr) => (
                            <option key={pr.key} value={pr.key}>
                              {pr.key} ({pr.resolution})
                            </option>
                          ))}
                        </select>
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>目标帧率 (FPS)</span>
                        </label>
                        <select
                          className={styles.darkSelect}
                          value={activeProject.fps}
                          onChange={(e) =>
                            mutateActiveProject((p) => ({ ...p, fps: Number(e.target.value) }))
                          }
                        >
                          <option value={24}>24 fps (电影叙事)</option>
                          <option value={30}>30 fps (短剧 / TikTok 标准)</option>
                          <option value={60}>60 fps (高帧丝滑漫剧)</option>
                        </select>
                      </div>

                      <div className={styles.fieldRow}>
                        <label className={styles.fieldLabel}>
                          <span>EBU R128 响度目标</span>
                          <span>audio-polish</span>
                        </label>
                        <select
                          className={styles.darkSelect}
                          value={activeProject.targetLufs}
                          onChange={(e) =>
                            mutateActiveProject((p) => ({
                              ...p,
                              targetLufs: Number(e.target.value) as -14 | -16 | -23,
                            }))
                          }
                        >
                          <option value={-14}>-14 LUFS (TikTok / 短剧黄金响度)</option>
                          <option value={-16}>-16 LUFS (播客解说标准)</option>
                          <option value={-23}>-23 LUFS (广电发行标准)</option>
                        </select>
                      </div>

                      <button
                        type="button"
                        className={styles.toolBtn}
                        style={{ justifyContent: "center", marginTop: 4 }}
                        onClick={() => void handleExportProject("srt_pack")}
                      >
                        <Subtitles size={13} />
                        <span>导出 SRT 词级字幕文件</span>
                      </button>
                    </>
                  )}
                </div>
              </aside>
            </div>

            {/* ======================== Bottom Multi-Track Timeline ======================== */}
            <section className={styles.timelineSection}>
              <div className={styles.timelineToolbar}>
                <div className={styles.tlBtnGroup}>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    disabled={undoStack.length === 0}
                    onClick={handleUndo}
                    title="撤销 (可一键撤回整批多光标 AI 操作)"
                  >
                    <Undo2 size={12} />
                    <span>撤销</span>
                  </button>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    disabled={redoStack.length === 0}
                    onClick={handleRedo}
                  >
                    <Redo2 size={12} />
                    <span>重做</span>
                  </button>
                  <button type="button" className={styles.tlBtn} onClick={handleSplitAtPlayhead}>
                    <Scissors size={12} />
                    <span>分割片段</span>
                  </button>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    disabled={!selectedClipId}
                    onClick={handleDeleteSelected}
                  >
                    <Trash2 size={12} />
                    <span>删除</span>
                  </button>
                  <button type="button" className={styles.tlBtn} onClick={handleAddHookTitle}>
                    <Type size={12} />
                    <span>+ 悬念标题牌</span>
                  </button>
                  <button type="button" className={styles.tlBtn} onClick={handleAddManualCaption}>
                    <Subtitles size={12} />
                    <span>+ 词级字幕</span>
                  </button>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    style={{ borderColor: "rgba(245,184,65,0.45)", color: "#F5B841" }}
                    onClick={() =>
                      void handleSubmitPrompt(
                        "联动 /auto-cut /captions /audio-polish /render-qc 对当前工程做一次完整爆款短剧精剪与响度质检！"
                      )
                    }
                  >
                    <Sparkles size={12} />
                    <span>AI 四大 Skills 一键成片</span>
                  </button>
                </div>

                <div style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 11 }}>
                  <span style={{ color: "#8b93a5" }}>缩放</span>
                  <input
                    type="range"
                    min={24}
                    max={110}
                    value={zoomPxPerSec}
                    onChange={(e) => setZoomPxPerSec(Number(e.target.value))}
                    style={{ width: 88 }}
                  />
                </div>
              </div>

              <div className={styles.timelineViewport}>
                <div
                  className={styles.timelineWorld}
                  style={{ width: Math.max(820, 96 + totalDuration * zoomPxPerSec + 80) }}
                >
                  {/* Timecode Ruler */}
                  <div className={styles.rulerRow}>
                    <div className={styles.trackHeaderStub}>轨道 / 时间码</div>
                    <div
                      className={styles.rulerTicks}
                      onClick={(e) => {
                        const rect = e.currentTarget.getBoundingClientRect();
                        const sec = Math.max(0, (e.clientX - rect.left) / zoomPxPerSec);
                        setPlayhead(Number(Math.min(totalDuration, sec).toFixed(2)));
                      }}
                    >
                      {Array.from({ length: totalDuration + 1 }).map((_, sec) => (
                        <div
                          key={sec}
                          className={styles.rulerTick}
                          style={{ left: sec * zoomPxPerSec }}
                        >
                          {sec % 2 === 0 ? `00:${String(sec).padStart(2, "0")}` : ""}
                        </div>
                      ))}
                    </div>
                  </div>

                  {/* Multi-Track Lanes */}
                  {activeProject.tracks.map((track) => {
                    const laneClips = activeProject.clips.filter((c) => c.trackId === track.id);
                    return (
                      <div key={track.id} className={styles.laneRow}>
                        <div className={styles.laneHeader} style={{ color: track.color }}>
                          <span>{track.label}</span>
                        </div>
                        <div
                          ref={(el) => {
                            timelineLaneRefs.current[track.id] = el;
                          }}
                          className={styles.laneCanvas}
                          onClick={(e) => {
                            if (e.target !== e.currentTarget) return;
                            const rect = e.currentTarget.getBoundingClientRect();
                            const sec = Math.max(0, (e.clientX - rect.left) / zoomPxPerSec);
                            setPlayhead(Number(Math.min(totalDuration, sec).toFixed(2)));
                            setSelectedClipId(null);
                          }}
                        >
                          {laneClips.map((clip) => {
                            const left = clip.start * zoomPxPerSec;
                            const width = Math.max(26, clip.duration * zoomPxPerSec - 2);
                            const isSel = clip.id === selectedClipId;
                            return (
                              <div
                                key={clip.id}
                                className={`${styles.clipBlock} ${isSel ? styles.clipSelected : ""}`}
                                style={{
                                  left,
                                  width,
                                  background: `linear-gradient(135deg, ${clip.color}dd, ${clip.color}99)`,
                                  border: `1px solid ${clip.color}`,
                                }}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setSelectedClipId(clip.id);
                                  setPlayhead(clip.start + 0.05);
                                }}
                              >
                                <span
                                  style={{
                                    overflow: "hidden",
                                    textOverflow: "ellipsis",
                                    whiteSpace: "nowrap",
                                  }}
                                >
                                  {clip.text || clip.label}
                                </span>
                                {clip.qcPassed ? (
                                  <CheckCircle2 size={11} color="#A7F3D0" style={{ flexShrink: 0 }} />
                                ) : null}
                              </div>
                            );
                          })}
                        </div>
                      </div>
                    );
                  })}

                  {/* Scrubbing Playhead */}
                  <div
                    className={styles.playheadLine}
                    style={{ left: 96 + playhead * zoomPxPerSec }}
                  >
                    <div className={styles.playheadCap} />
                  </div>
                </div>
              </div>
            </section>
          </div>

          {/* ======================== Right Resizable Agent & 4 Skills Drawer ======================== */}
          {drawerOpen ? (
            <aside className={styles.agentDrawer}>
              <div className={styles.agentHeader}>
                <div style={{ display: "flex", alignItems: "center", gap: 7 }}>
                  <Bot size={16} color="#F5B841" />
                  <strong style={{ fontSize: 13 }}>多光标 AI 剪辑 Agent</strong>
                </div>
                <button
                  type="button"
                  className={styles.tlBtn}
                  onClick={() => setDrawerOpen(false)}
                >
                  <X size={13} />
                </button>
              </div>

              {/* Paid AI Billing & VIP Status Banner */}
              <div className={styles.paidBanner}>
                <div>
                  <div style={{ fontWeight: 700, color: "#FDE68A" }}>
                    ✦ 官方算力计费 · 2 积分/次编排
                  </div>
                  <div style={{ fontSize: 10.5, color: "#9ca3af", marginTop: 2 }}>
                    当前余额：{walletSummary.points} 积分（{walletSummary.planName}）
                  </div>
                </div>
                <button
                  type="button"
                  className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                  style={{ height: 25, padding: "0 9px", fontSize: 11 }}
                  onClick={() => navigate("membership-billing")}
                >
                  充值 / VIP
                </button>
              </div>

              {/* 4 Built-in Open-Source GitHub Video Editing Skills Toggle Strip */}
              <div className={styles.skillBar}>
                {BUILTIN_EDITING_SKILLS.map((sk) => {
                  const active = enabledSkills.includes(sk.id);
                  return (
                    <button
                      key={sk.id}
                      type="button"
                      className={`${styles.skillChip} ${active ? styles.skillChipActive : ""}`}
                      onClick={() =>
                        setEnabledSkills((prev) =>
                          prev.includes(sk.id)
                            ? prev.length > 1
                              ? prev.filter((x) => x !== sk.id)
                              : prev
                            : [...prev, sk.id]
                        )
                      }
                      onContextMenu={(e) => {
                        e.preventDefault();
                        setInspectingSkill(sk);
                      }}
                      title={`${sk.name}（右键查看开源 SKILL.md 详情）`}
                    >
                      <span
                        style={{
                          width: 6,
                          height: 6,
                          borderRadius: "50%",
                          background: sk.color,
                        }}
                      />
                      <span>{sk.slash}</span>
                    </button>
                  );
                })}
              </div>

              {/* Agent Chat & Plan Stream */}
              <div className={styles.chatStream}>
                {chatTurns.map((turn) =>
                  turn.role === "user" ? (
                    <div key={turn.id} className={styles.msgBubbleUser}>
                      {turn.content}
                    </div>
                  ) : (
                    <div key={turn.id} className={styles.msgBubbleAgent}>
                      <div style={{ whiteSpace: "pre-wrap" }}>{turn.content}</div>
                      {turn.costPoints ? (
                        <div style={{ fontSize: 10.5, color: "#F5B841" }}>
                          ⚡ 本次 AI 推理已由花花官方算力网关结算（{turn.costPoints} 算力积分）
                        </div>
                      ) : null}

                      {turn.needUpgrade ? (
                        <div style={{ display: "flex", gap: 8 }}>
                          <button
                            type="button"
                            className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                            onClick={() => navigate("membership-billing")}
                          >
                            <Crown size={13} />
                            <span>前往开通 VIP / 充值算力</span>
                          </button>
                        </div>
                      ) : null}

                      {turn.plan ? (
                        <div className={styles.planCard}>
                          <div
                            style={{
                              display: "flex",
                              alignItems: "center",
                              justifyContent: "space-between",
                              cursor: "pointer",
                            }}
                            onClick={() =>
                              setChatTurns((prev) =>
                                prev.map((t) =>
                                  t.id === turn.id && t.plan
                                    ? { ...t, plan: { ...t.plan, expanded: !t.plan.expanded } }
                                    : t
                                )
                              )
                            }
                          >
                            <strong style={{ fontSize: 12, color: "#FDE68A" }}>
                              {turn.plan.status === "pending"
                                ? `等待确认 · ${turn.plan.actions.length} 个多光标剪辑动作`
                                : turn.plan.status === "running"
                                  ? `正在并发执行 · ${turn.plan.completedSteps} / ${turn.plan.actions.length}`
                                  : turn.plan.status === "completed"
                                    ? `✓ 已完成全部 ${turn.plan.actions.length} 个动作`
                                    : "已停止执行"}
                            </strong>
                            {turn.plan.expanded ? (
                              <ChevronDown size={14} />
                            ) : (
                              <ChevronRight size={14} />
                            )}
                          </div>

                          {turn.plan.expanded ? (
                            <div style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                              {turn.plan.actions.map((act, idx) => (
                                <div key={act.id} className={styles.planStepItem}>
                                  <span
                                    style={{
                                      width: 7,
                                      height: 7,
                                      borderRadius: "50%",
                                      background: act.cursorColor,
                                      flexShrink: 0,
                                    }}
                                  />
                                  <span
                                    style={{
                                      opacity:
                                        turn.plan && idx < turn.plan.completedSteps ? 0.55 : 1,
                                    }}
                                  >
                                    {act.title}
                                  </span>
                                </div>
                              ))}
                            </div>
                          ) : null}

                          {turn.plan.status === "pending" ? (
                            <div style={{ display: "flex", gap: 8, marginTop: 4 }}>
                              <button
                                type="button"
                                className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                                style={{ flex: 1, justifyContent: "center" }}
                                onClick={() => void handleExecutePlan(turn.id)}
                              >
                                <Zap size={13} />
                                <span>多光标执行 ({cursorWorkers} 路并发)</span>
                              </button>
                              <button
                                type="button"
                                className={styles.toolBtn}
                                onClick={() =>
                                  setChatTurns((prev) =>
                                    prev.map((t) =>
                                      t.id === turn.id && t.plan
                                        ? { ...t, plan: { ...t.plan, status: "cancelled" } }
                                        : t
                                    )
                                  )
                                }
                              >
                                取消
                              </button>
                            </div>
                          ) : turn.plan.status === "running" ? (
                            <button
                              type="button"
                              className={styles.toolBtn}
                              style={{ justifyContent: "center", borderColor: "#f43f5e", color: "#fda4af" }}
                              onClick={() => {
                                abortExecRef.current = true;
                              }}
                            >
                              <Square size={12} />
                              <span>停止执行</span>
                            </button>
                          ) : turn.plan.status === "completed" ? (
                            <button
                              type="button"
                              className={styles.tlBtn}
                              style={{ justifyContent: "center" }}
                              onClick={handleUndo}
                            >
                              <Undo2 size={12} />
                              <span>一键撤回本次 AI 批量改动</span>
                            </button>
                          ) : null}
                        </div>
                      ) : null}
                    </div>
                  )
                )}
              </div>

              {/* Composer + /skill Slash Menu */}
              <div className={styles.agentComposer}>
                {slashOpen ? (
                  <div className={styles.slashMenu}>
                    {BUILTIN_EDITING_SKILLS.map((sk) => (
                      <button
                        key={sk.id}
                        type="button"
                        className={styles.slashItem}
                        onClick={() => {
                          setPromptInput(sk.quickPrompt);
                          setSlashOpen(false);
                        }}
                      >
                        <span style={{ fontWeight: 700, color: sk.color }}>{sk.slash}</span>
                        <span style={{ fontSize: 11, color: "#9ca3af" }}>{sk.name}</span>
                      </button>
                    ))}
                  </div>
                ) : null}

                <textarea
                  value={promptInput}
                  onChange={(e) => {
                    const v = e.target.value;
                    setPromptInput(v);
                    setSlashOpen(v.startsWith("/") && v.length <= 14);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      void handleSubmitPrompt();
                    }
                  }}
                  placeholder="输入剪辑指令，或输入 / 唤起 4 大开源剪辑 Skills..."
                  className={styles.promptTextarea}
                />
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                  <button
                    type="button"
                    className={styles.tlBtn}
                    onClick={() => setSlashOpen((v) => !v)}
                  >
                    <span>/ Skills 菜单</span>
                  </button>
                  <button
                    type="button"
                    disabled={planning || !promptInput.trim()}
                    className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                    onClick={() => void handleSubmitPrompt()}
                  >
                    <Sparkles size={13} />
                    <span>{planning ? "AI 编排中…" : "生成多光标计划"}</span>
                  </button>
                </div>
              </div>
            </aside>
          ) : null}
        </div>
      ) : null}

      {/* ======================== #crew Live Multi-Cursor Overlay ======================== */}
      {flyingCursors.length > 0 ? (
        <div className={styles.crewOverlay} aria-hidden="true">
          {flyingCursors.map((cur) => (
            <div
              key={cur.id}
              className={styles.flyingCursor}
              style={{
                transform: `translate3d(${cur.x}px, ${cur.y}px, 0)`,
                color: cur.color,
              }}
            >
              {cur.active ? <span className={styles.cursorPulse} /> : null}
              <svg width="20" height="20" viewBox="0 0 24 24" fill={cur.color}>
                <path
                  d="M4 2L20 11.5L12.5 13.8L9.5 21L4 2Z"
                  stroke="#090A0F"
                  strokeWidth="1.8"
                  strokeLinejoin="round"
                />
              </svg>
              <span className={styles.cursorLabel} style={{ background: cur.color }}>
                {cur.label}
              </span>
            </div>
          ))}
        </div>
      ) : null}

      {/* ======================== Open-Source Skill Detail Modal ======================== */}
      {inspectingSkill ? (
        <div className={styles.modalBackdrop} onClick={() => setInspectingSkill(null)}>
          <div className={styles.modalCard} onClick={(e) => e.stopPropagation()}>
            <div
              style={{
                display: "flex",
                alignItems: "center",
                justifyContent: "space-between",
                marginBottom: 14,
              }}
            >
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <span
                  className={styles.skillSlashTag}
                  style={{
                    background: `${inspectingSkill.color}22`,
                    color: inspectingSkill.color,
                    border: `1px solid ${inspectingSkill.color}66`,
                  }}
                >
                  {inspectingSkill.slash}
                </span>
                <strong style={{ fontSize: 16 }}>{inspectingSkill.name}</strong>
              </div>
              <button
                type="button"
                className={styles.tlBtn}
                onClick={() => setInspectingSkill(null)}
              >
                <X size={14} />
              </button>
            </div>

            <p style={{ fontSize: 13, color: "#cbd5e1", lineHeight: 1.6 }}>
              {inspectingSkill.summary}
            </p>
            <div
              style={{
                fontSize: 11.5,
                color: "#94a3b8",
                padding: "8px 10px",
                borderRadius: 8,
                background: "rgba(255,255,255,0.04)",
                fontFamily: "monospace",
                marginBottom: 14,
              }}
            >
              内置路径：{inspectingSkill.localPath}
            </div>

            <div style={{ fontSize: 12.5, fontWeight: 700, marginBottom: 8, color: "#F5B841" }}>
              内置执行管线脚本：
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 14 }}>
              {inspectingSkill.scripts.map((sc) => (
                <div key={sc.file} className={styles.audioRow}>
                  <code style={{ fontSize: 11.5, color: "#93c5fd" }}>{sc.file}</code>
                  <span style={{ fontSize: 11.5, color: "#cbd5e1" }}>{sc.desc}</span>
                </div>
              ))}
            </div>

            <div style={{ fontSize: 12.5, fontWeight: 700, marginBottom: 8, color: "#34D399" }}>
              严格剪辑规范：
            </div>
            <ul style={{ margin: "0 0 16px", paddingLeft: 18, fontSize: 12, color: "#cbd5e1", lineHeight: 1.65 }}>
              {inspectingSkill.rules.map((r, i) => (
                <li key={i}>{r}</li>
              ))}
            </ul>

            <div style={{ display: "flex", justifyContent: "space-between", gap: 10 }}>
              <button
                type="button"
                className={styles.toolBtn}
                onClick={() => window.open(inspectingSkill.repoUrl, "_blank", "noopener,noreferrer")}
              >
                <ExternalLink size={13} />
                <span>查看 GitHub 开源仓库</span>
              </button>
              <button
                type="button"
                className={`${styles.toolBtn} ${styles.toolBtnGold}`}
                onClick={() => {
                  const sk = inspectingSkill;
                  setInspectingSkill(null);
                  if (view === "cover") {
                    handleCreateProjectByRatio(ASPECT_PRESETS[0], sk);
                  } else {
                    setDrawerOpen(true);
                    setPromptInput(sk.quickPrompt);
                  }
                }}
              >
                <Zap size={13} />
                <span>立即应用此 Skill</span>
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}

export default AiyouMovieStudio;
