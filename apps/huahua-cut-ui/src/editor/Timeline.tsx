
import { useMCPPreview } from "./useMCPPreview";
import { putOn } from "@/lib/landings";
import { afterZoom } from "./crew/state";
import { useCrewTimeline } from "./crew/useCrewTimeline";
import { ask } from "@/fx/confirm";
import { VoiceSplit } from "./VoiceSplit";
import {
  ArrowDown, ArrowUp, ClipboardPaste, Copy, CopyPlus, Ellipsis, Eye, EyeOff, Layers, Lock, Minus, MousePointer2, Plus, ScanLine, Scissors, Snowflake, Trash2, Unlock, Headphones, Volume2, VolumeX, Undo2, Redo2, Rewind, AudioLines, X, ArrowRightToLine, ArrowLeftToLine, ArrowLeftFromLine, ArrowRightFromLine, Check, ChevronDown, SquareDashed, SquareSplitVertical, Combine, LogIn, Ungroup, BookmarkPlus, Sparkles,
} from "lucide-react";
import { Popover } from "@hh/ui";
import { ContextMenu, MenuKeys } from "./ContextMenu";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { ExportIcon } from "@/fx/icons";
import { api, mediaKey, thumbUrl, waveUrl } from "@/lib/api";
import { findClip, fitZoom, livePlan, MAX_ZOOM, minZoom, shownProject, syncPlans, timelineEnd, timelineView, useCut, type Region, type Tool } from "@/lib/store";
import type { Clip, Op, Project, Track, Media } from "@/lib/types";
import { US } from "@/lib/util";
import { type KeyId, wheelHeld, wheelMod, wheelText } from "@/lib/keys";
import { Key, keyAction, ShortcutsButton, useKeys } from "./Shortcuts";
import { TRANSITIONS } from "./looks";
import { srcAt } from "./anim";
import { transClip } from "@/lib/fx";
import { FX_DRAG, type FxCard, fxBars, fxRoom, fxTarget, PRESET_DRAG, trimLimit } from "./fx/lane";
import { COMPOUND_PATH, drawIcon, KIND_PATHS, LANE_NAMES, LANE_PATHS, laneOf, laneOfKind, laneOfTrack, type LaneColors, type Mark, MARK_PATHS, mix, readLanes } from "./lanes";
import { LaneIcon } from "./LaneIcon";
import { isKind, KIND_NAMES } from "./design/kinds";
import { dragging, putSound, SOUND_DRAG } from "./design/place";
import { openSound, useSound } from "./design/state";
import { RulerHandles, soundZone, type Wait, waitName, waits } from "./design/TimelineSound";
import { Crumbs } from "./Crumbs";
import { leftSource } from "./media/source";
import { CaptionMenu, CaptionNotice, isCaptionClip } from "./props/CaptionPlace";
import { dropPreset, savePresetFrom } from "./presets";
import { enterCompound, makeCompound, openUp } from "./compoundOps";
import { isCompound } from "@/lib/compound";
import { flashing, flashOf, LAND_EVENT, layMedia } from "./land";
import { needsDraw, PlayScroll } from "./playScroll";
import { type GroupMove, groupMove, type GroupPlan, KEEP, type LaneTarget, targetAt } from "./groupMove";
import { keyOps, shotCuts, sideClips, snap, snapPoints } from "./ops";
import { clearRegion, detach, duplicateOps, exportRegionOf, freezeOps, hasMarks, markIn, markOut, regionFrom, regionOf, reverseOps, snapFrame, stamp } from "./region";
import { openExport } from "./ExportModal";
import { PaneGrip } from "./Panes";
import { drawHandles, drawSay, dragLabel, dragOps, dragSound, resetOps, type SoundDrag, soundHit, soundsOf, tunable } from "./sound/handles";
import { levelAt } from "./sound/level";
import { commitLive, liveClip, setLive, useLive } from "./stage/live";
import { EchoNotice } from "./sound/EchoNotice";
import { hearOnly, hushedBy, soloTracks } from "./sound/solo";
import { SoloNotice } from "./sound/SoloNotice";
import { SoundCorner } from "./sound/SoundCorner";
import { clipSilent, hasSound, muteOps, mutesAny } from "./sound/clips";
import { pickedMedia } from "./mediaActions";
import { takeDrop } from "@/lib/native";
import { queueImport } from "@/lib/imports";

const RULER = 27;
const PAD = 8;
/** 占位条一行多高 */
const WAIT_H = 46;
const HEAD_W = 148;
/** 标尺下沿留给选定区域的高度，上面照旧拖播放头 */
const ZONE_H = 9;

const TOOLS: { id: Tool; name: string; hint: string; key: KeyId; icon: React.ReactNode }[] = [
  { id: "select", name: "选择", hint: "拖动、修剪、框选", key: "tool.select", icon: <MousePointer2 /> },
  { id: "blade", name: "切割", hint: "点片段的哪里就在哪里切开", key: "tool.blade", icon: <Scissors /> },
  { id: "left", name: "向左全选", hint: "选中所点位置左侧的全部片段，按住 Shift 只选这条轨道", key: "tool.left", icon: <ArrowLeftFromLine /> },
  { id: "right", name: "向右全选", hint: "选中所点位置右侧的全部片段，按住 Shift 只选这条轨道", key: "tool.right", icon: <ArrowRightFromLine /> },
];
/** 行高照样板：画面轨 56，其余 46；转场行 26 */
const rowH = (t: Track) => (t.kind === "transition" ? 26 : t.kind === "video" ? 56 : 46);

/** 轨道头上的短名：V1 起自下而上，A1 起自上而下，文字类写用途。完整轨道名放在提示里 */
export function trackLabels(p: Project): Map<string, string> {
  const out = new Map<string, string>();
  const number = (list: Track[], prefix: string) => list.forEach((t, i) => out.set(t.id, prefix + (i + 1)));
  number(p.tracks.filter((t) => t.kind === "video").reverse(), "V");
  number(p.tracks.filter((t) => t.kind === "audio"), "A");
  for (const [kind, name] of [["text", "字幕"], ["sticker", "贴纸"], ["effect", "特效"]] as const) {
    const list = p.tracks.filter((t) => t.kind === kind);
    list.forEach((t, i) => out.set(t.id, list.length > 1 ? `${name}${i + 1}` : name));
  }
  for (const t of p.tracks) if (isKind(t.soundKind)) out.set(t.id, KIND_NAMES[t.soundKind]); // 声音设计写进来的轨道写类别
  return out;
}

/** 转场行：画面轨上每个入场转场画成一段，可以单独点中、拉长、删除（界面专用，编号见 lib/fx.ts） */
export const TRANS_ROW = "__transitions";
const isTrans = (t: Track | undefined) => t?.kind === "transition";
const transRow = (t: Track): Track | undefined => {
  if (t.kind !== "video") return undefined;
  const clips = t.clips.flatMap((c) => transClip(c, TRANSITIONS.find((x) => x.id === c.transitionIn?.kind)?.name) || []);
  return clips.length ? { id: t.main ? TRANS_ROW : `${TRANS_ROW}:${t.id}`, kind: "transition", name: "转场", locked: t.locked, hidden: t.hidden, clips } : undefined;
};
/** 转场行所属的画面轨；别的行就是自己 */
const ownerOf = (p: Project, t: Track | undefined) => (isTrans(t) ? p.tracks.find((x) => transRow(x)?.id === t!.id) : t);

interface Row { track: Track; y: number; h: number }

/** 轨道换位的落点，和引擎 move_track 的参数一致 */
type TrackSlot = { aboveTrackId: string } | { belowTrackId: string };

/** 能和它换位的轨道（自上而下，含自己）：画面类和画面类换，声音和声音换，主轨不动 */
const peersOf = (p: Project, t: Track) => (t.main ? [] : p.tracks.filter((x) => !x.main && (x.kind === "audio") === (t.kind === "audio")));
const neighbour = (p: Project, t: Track, dir: "up" | "down"): Track | undefined => {
  const list = peersOf(p, t);
  return list[list.findIndex((x) => x.id === t.id) + (dir === "up" ? -1 : 1)];
};

/** 音乐轨：显示节拍刻度用 */
const isMusic = (t: Track) => t.kind === "audio" && (t.audioRole === "music" || /音乐|配乐|bgm|music|伴奏/.test((t.name || "").toLowerCase()));

type Palette = Record<"text" | "faint" | "bg" | "panel" | "line" | "playhead" | "info" | "video" | "audio" | "label" | "clipLine" | "wave", string> & { lanes: LaneColors };
let PAL: Palette | undefined, palFor = "";
/** 画布不能用 var()，第一次绘制时从文档读取令牌的实际色值 */
function pal(): Palette {
  const theme = document.documentElement.className;
  if (PAL && palFor === theme) return PAL;
  palFor = theme;
  const cs = getComputedStyle(document.documentElement);
  const v = (n: string, d: string) => cs.getPropertyValue(n).trim() || d;
  PAL = {
    text: v("--hh-text", "#f2f2f0"), faint: v("--hh-text-faint", "#6d6d69"), bg: v("--hh-bg-2", "#0d0d0d"), panel: v("--hh-surface", "#111111"), line: v("--hh-border", "rgba(255,255,255,0.085)"),
    playhead: v("--hh-playhead", "#ff4a1c"), info: v("--hh-info", "#6aa9ff"),
    video: v("--hh-clip-video", "#1e1e1e"), audio: v("--hh-clip-audio", "#151515"), label: v("--hh-clip-text", "#1b1b1b"), clipLine: v("--hh-clip-line", "#2c2c2c"), wave: v("--hh-wave", "#8d8d89"),
    lanes: readLanes(v),
  };
  return PAL;
}
/** #rrggbb / rgb(…) 加透明度 */
function alpha(color: string, a: number): string {
  const hex = /^#([0-9a-f]{6})$/i.exec(color);
  if (hex) {
    const n = parseInt(hex[1], 16);
    return `rgba(${n >> 16},${(n >> 8) & 255},${n & 255},${a})`;
  }
  const rgb = /rgba?\(([^)]+)\)/.exec(color);
  if (rgb) {
    const [r, g, b] = rgb[1].split(",").map((x) => x.trim());
    return `rgba(${r},${g},${b},${a})`;
  }
  return color;
}
function layout(p: Project): Row[] {
  let y = RULER;
  const tracks: Track[] = [];
  for (const t of p.tracks) {
    const tr = transRow(t);
    if (tr) tracks.push(tr);
    tracks.push(t);
  }
  return tracks.map((track) => {
    const h = rowH(track);
    const r = { track, y, h };
    y += h;
    return r;
  });
}

// ---------- 缩略图与波形缓存 ----------
const thumbs = new Map<string, HTMLImageElement>();
/** 波形：峰值数组；正在读取；或读取失败（retry 之后再试，n 是连续失败次数） */
const waves = new Map<string, Float32Array | "loading" | { retry: number; n: number }>();
let onAsset: () => void = () => undefined;

// 每次重画都重新列出「现在看得见、还没有的画面」，一次只取几张：快速缩放或滚动时，划过去的不会再去抽
let wanted = new Map<string, string>();
let loading = 0, waving = 0;

function thumb(pid: string, mid: string, tUs: number, stepUs: number, height = 96): HTMLImageElement | null {
  // 缩得很小时一格就是几十秒，取画面的时刻也按格子大小取整，缩放时能接着用已经有的
  const unit = stepUs > 8 * US ? (US / 2) * 2 ** Math.floor(Math.log2(stepUs / US)) : US / 2;
  const q = Math.max(0, Math.round(tUs / unit) * unit);
  const k = `${mediaKey(mid)}:${q}`;
  const im = thumbs.get(k);
  if (!im) wanted.set(k, thumbUrl(pid, mid, q, height));
  return im?.complete && im.naturalWidth ? im : null;
}

/** 浏览器对引擎最多同时开 6 条连接。缩略图和波形最多占 3 条，给预览清单和别的请求留位置 */
const crowded = () => loading + waving >= (useCut.getState().playing ? 0 : 3); // 播放时先不现抽，停下来再补

/** 正在抽的 */
const flying = new Map<string, HTMLImageElement>();
/** 开始播放：没抽完的先放弃，停下来再抽，不和播放抢 */
useCut.subscribe((s, old) => {
  if (!s.playing || old.playing) return;
  for (const [k, im] of flying) { im.onload = im.onerror = null; im.src = ""; thumbs.delete(k); loading--; }
  flying.clear();
});

function loadThumbs() {
  for (const [k, url] of wanted) {
    if (crowded()) return;
    wanted.delete(k);
    loading++;
    const im = new Image();
    flying.set(k, im);
    im.onload = im.onerror = () => {
      flying.delete(k);
      loading--;
      onAsset();
      loadThumbs();
    };
    im.src = url;
    thumbs.set(k, im);
  }
}

function wave(pid: string, mid: string): Float32Array | "loading" | "failed" {
  const key = mediaKey(mid);
  const w = waves.get(key);
  if (w === "loading" || w instanceof Float32Array) return w;
  if (w && Date.now() < w.retry) return "failed";
  if (crowded()) return "loading"; // 等空出来，画下一遍时再读
  waves.set(key, "loading");
  waving++;
  fetch(waveUrl(pid, mid))
    .then(async (r) => {
      const d = await r.json();
      if (!r.ok || !Array.isArray(d.peaks)) throw new Error(d.error);
      waves.set(key, Float32Array.from(d.peaks));
    })
    .catch(() => {
      // 失败了过一会儿自己再试，间隔越来越长，最多 5 分钟
      const n = (w?.n || 0) + 1, wait = Math.min(300_000, 5000 * 2 ** n);
      waves.set(key, { retry: Date.now() + wait, n });
      window.setTimeout(() => onAsset(), wait + 50);
    })
    .finally(() => { waving--; onAsset(); loadThumbs(); });
  return "loading";
}

function rr(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  r = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

type Drag =
  /** drop：不拖直接松开时，顺便取消选定区域 */
  | { kind: "scrub"; x:number; x0: number; pickOnClick?: string; moved?: boolean; drop: boolean; snapAt?: number }
  /** 选定区域：按住 Shift 在标尺上拖出一段，或拖它的两头。fixed 是不动的那一头；只有一个点时没有，side 是它的哪一种 */
  | { kind: "region"; fixed?: number; side?: "inUs" | "outUs"; before: Region; snapAt?: number }
  /** 框选：在空白处拖出一个框，框到的片段都选中（按住 Ctrl/Shift 追加） */
  | { kind: "box"; x0: number; y0: number; x1: number; y1: number; transitions: boolean; base: string[]; before: string[]; moved: boolean }
  /** newTrack：拖到主轨上方、没有合适轨道的位置时，放开后新建一条画中画（同类）轨 */
  | { kind: "move"; group?: GroupMove; /** 单独一段字幕、贴纸、声音换轨道时也用几段一起拖的规则 */ solo?: GroupMove; /** 指着哪里、松手后的落点 */ to?: LaneTarget; plan?: GroupPlan; /** 鼠标现在的位置，自动滚动后按它重算 */ x?: number; y?: number; /** 吸附点，开始拖时算一次 */ pts?: number[]; clip: Clip; track: Track; grabUs: number; /** 全选工具按在已选中的片段上：没拖就松开时，再按这一点重新选 */ repick?: string[]; startX: number; startY: number; moved: boolean; ghostUs: number; ghostTrack: Track; snapAt?: number; newTrack?: { y: number }; /** 特效拖到了这个片段上，松手就加给它 */ onto?: Clip }
  /** 声音片段上的把手。横线上先往左右拖，就改成 move */
  | { kind: "sound"; d: SoundDrag; x: number; y: number; move: Drag }
  | { kind: "trim"; clip: Clip; track: Track; side: "left" | "right"; toUs: number; snapAt?: number; /** 拉不动了，说明原因 */ why?: string };

function niceStep(pxPerSec: number): [number] {
  const steps = [0.1, 0.2, 0.5, 1, 2, 4, 8, 15, 30, 60, 120, 300, 600, 1200, 1800, 3600, 7200, 14400, 28800];
  const major = steps.find((s) => s * pxPerSec >= 90) || 28800;
  return [major];
}

function fmtRuler(sec: number) {
  const m = Math.floor(sec / 60), s = Math.floor(sec % 60);
  const f = Math.round((sec % 1) * 10);
  const tail = `${String(s).padStart(2, "0")}${f ? `.${f}` : ""}`;
  return m >= 60 ? `${Math.floor(m / 60)}:${String(m % 60).padStart(2, "0")}:${tail}` : `${m}:${tail}`;
}

/** 本次打开里已经自动缩放过的草稿 */
const zoomed = new Set<string>();

export function Timeline() {
  const project = useCut((s) => s.project)!;
  const selection = useCut((s) => s.selection);
  const pxPerSec = useCut((s) => s.pxPerSec);

  const plans = useCut((s) => s.plans);
  const hoverPlan = useCut((s) => s.hoverPlan);
  // 悬停的计划，否则最新一份待应用的计划：在时间线上标出会改动的地方
  const preview = plans.find((p) => p.id === hoverPlan && p.status === "pending") || plans.find((p) => p.status === "pending" && p.marks?.length);
  const st = useCut.getState;
  /** 正在看的是哪条时间线：进出复合片段时当成换了一份 */
  const tlKey = useCut((s) => [project.id, ...s.inside].join("/"));
  const insideNow = tlKey !== project.id;
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [view, setView] = useState({ w: 800, h: 240, sl: 0, st: 0 });
  const [magnet, setMagnet] = useState(true);
  const tool = useCut((s) => s.tool);
  const [toolsOpen, setToolsOpen] = useState(false);
  const toolsRef = useRef<HTMLButtonElement>(null);
  /** 全选工具：鼠标指着的位置，画出会选中哪一边 */
  const aim = useRef<{ x: number; track?: string } | null>(null);
  const follow = useCut((s) => !s.settings.followOff);
  const [menu, setMenu] = useState<{ x: number; y: number; clip: Clip } | null>(null);
  const [rulerMenu, setRulerMenu] = useState<{ x: number; y: number; at: number } | null>(null);
  const [headMenu, setHeadMenu] = useState<{ x: number; y: number; id: string } | null>(null);
  /** 正在上下拖动的轨道：y 是插入线的位置（时间线内容坐标），to 为空表示放开后位置不变 */
  const [lift, setLift] = useState<{ id: string; y: number; to?: TrackSlot } | null>(null);
  const dragRef = useRef<Drag | null>(null);
  const dropRef = useRef<{ us: number; row?: Row; fx?: boolean; /** 拖的是预设，只能放在片段上 */ preset?: boolean; onto?: Clip; sound?: typeof dragging.now } | null>(null);
  const dirty = useRef(true);
  const playScroll = useRef(new PlayScroll());
  const batch = useMCPPreview(project);
  const scenesReady = useCut(s=>s.catalog?.capabilities.some(c=>c.services.some(v=>v.id==="scenes.local"&&v.available)));
  const working = plans.find((p) => p.projectId === project.id && (p.status === "running" || p.status === "paused") && p.kind !== "single");
  const cardShown = useCut((s) => s.agentOpen && (working?.source === "对话改片" ? s.agentTab === "chat" : s.agentTab !== "rough"));
  const displayed = batch?.project ?? project;
  const rows = useMemo(() => layout(displayed), [displayed]);
  useCrewTimeline(scrollRef, canvasRef, rows, PAD, RULER);
  const end = timelineEnd(displayed);
  if (view.w > 0) timelineView.room = Math.max(200, view.w - PAD * 2);
  const least = minZoom(displayed);
  const ppx = pxPerSec / US;
  // 片尾后面至少留一屏，播放头在片尾、又靠左边时，缩放也能让它停在原处
  const contentW = (end / US) * pxPerSec + Math.max(view.w, 30 * pxPerSec) + PAD * 2;
  // 正在生成的声音：在最下面占几行，只画出来，不进工程
  const soundJobs = useSound((s) => s.jobs), rowsEnd = (rows.at(-1)?.y || 0) + (rows.at(-1)?.h || 0);
  const waiting = useMemo(() => (insideNow ? [] : waits(displayed, soundJobs)), [displayed, soundJobs, insideNow]);
  const queued = waiting.filter((w) => !w.trackId), waitRef = useRef<Wait[]>([]);
  waitRef.current = waiting;
  const contentH = Math.max(view.h, rowsEnd + queued.length * WAIT_H + 44);

  const xOf = (us: number) => PAD + us * ppx - view.sl;
  const usOf = (x: number) => Math.max(0, (x + view.sl - PAD) / ppx);

  useEffect(() => {
    onAsset = () => (dirty.current = true);
    const offs = [useCut.subscribe((s, old) => { if (needsDraw(s, old)) dirty.current = true; }), useLive.subscribe(() => (dirty.current = true)), useSound.subscribe(() => (dirty.current = true))];
    return () => offs.forEach((f) => f());
  }, []);

  useLayoutEffect(() => {
    const el = scrollRef.current!;
    const ro = new ResizeObserver(() => setView((v) => ({ ...v, w: el.clientWidth, h: el.clientHeight })));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // ---------- 缩放：以播放头为中心 ----------
  // 不管是按钮、滑杆、快捷键还是滚轮，缩放值一变就在同一帧里把滚动位置补上，播放头在屏幕上不动。
  // 滚动位置只能是整数像素，连续缩放时记住播放头原来的小数位置，不会越拖越偏。
  const zoomFrom = useRef({ id: tlKey, px: pxPerSec });
  const anchor = useRef<{ x: number; sl: number; at: number } | undefined>(undefined);
  const pointer = useRef<{ at: number; x: number } | undefined>(undefined);
  const fitting = useRef(false);
  useLayoutEffect(() => {
    const el = scrollRef.current!, from = zoomFrom.current;
    zoomFrom.current = { id: tlKey, px: pxPerSec };
    const whole = fitting.current, mouse = pointer.current;
    fitting.current = false;
    pointer.current = undefined;
    if (from.id !== tlKey || from.px === pxPerSec) return;
    let at = st().playheadUs, x = PAD + (at * from.px) / US - view.sl;
    if (anchor.current?.at === at && Math.abs(anchor.current.sl - view.sl) < 1) x = anchor.current.x;
    if (x < -0.5 || x > view.w + 0.5) {
      if (mouse) ({ at, x } = mouse); // 滚轮：播放头不在画面里时，以鼠标指着的位置为准
      else x = view.w / 2;
    }
    const next = afterZoom.scroll; // 跟随执行自己算好了要看哪一段，不以播放头为准
    afterZoom.scroll = undefined;
    const want = next ?? (whole ? 0 : PAD + (at * pxPerSec) / US - x);
    el.scrollLeft = Math.max(0, want);
    const sl = el.scrollLeft;
    anchor.current = want >= 0 && !whole && next === undefined ? { x, sl, at } : undefined;
    setView((v) => ({ ...v, sl }));
  }, [pxPerSec, tlKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const fitView = (px: number) => {
    const old = st().pxPerSec;
    st().setZoom(px, true);
    fitting.current = st().pxPerSec !== old;
  };

  // 打开草稿时把整条片子缩放到能看全（留出右侧空档）；切回来时用离开时的缩放
  const fitted = useRef("");
  useLayoutEffect(() => {
    const w = scrollRef.current?.clientWidth || 0;
    if (fitted.current === tlKey || !w) return;
    fitted.current = tlKey;
    const total = timelineEnd(project) / US;
    timelineView.room = Math.max(200, w - PAD * 2);
    if (total > 0 && !zoomed.has(tlKey)) fitView(Math.min(80, fitZoom(project)));
    if (tlKey === project.id) zoomed.add(tlKey); // 复合片段每次进去都先看全
  }, [tlKey, view.w]); // eslint-disable-line react-hooks/exhaustive-deps

  // 原来整条都看得见，加了素材变长后放不下了，就再缩放到看得全；用户放大看细节时不动，Agent 执行时也不动
  const shownEnd = useRef({ id: tlKey, end });
  useEffect(() => {
    const prev = shownEnd.current;
    shownEnd.current = { id: tlKey, end };
    const w = scrollRef.current?.clientWidth || 0;
    const room = w - PAD * 2;
    if (prev.id !== tlKey || end <= prev.end || room <= 0 || batch || dragRef.current || plans.some((p) => p.status === "running")) return;
    if (prev.end * ppx > room || end * ppx <= room) return;
    fitView(Math.min(pxPerSec, fitZoom(project)));
  }, [end, tlKey]); // eslint-disable-line react-hooks/exhaustive-deps

  // 长片剪短以后，原来的缩放比最小值还小，整条会缩成一点：回到看全
  useEffect(() => {
    if (pxPerSec < least * 0.999 && end > 0 && !batch && !dragRef.current) fitView(Math.min(80, fitZoom(project)));
  }, [pxPerSec, least]); // eslint-disable-line react-hooks/exhaustive-deps

  // 用键盘把播放头移出可见范围时，让时间线跟过去
  useEffect(() => {
    const show = () => {
      const el = scrollRef.current;
      if (!el) return;
      const x = PAD + (st().playheadUs * st().pxPerSec) / US;
      const gone = x < el.scrollLeft + (el.scrollLeft ? 30 : 0) ? 0.2 : x > el.scrollLeft + el.clientWidth - 30 ? 0.8 : 0;
      if (gone) el.scrollLeft = Math.max(0, x - el.clientWidth * gone);
    };
    window.addEventListener("cut-show-playhead", show);
    return () => window.removeEventListener("cut-show-playhead", show);
  }, []);

  // 刚加上的片段滚到看得见的地方。等时间线按新内容排好、需要时缩放完，再滚
  useEffect(() => {
    const show = (ev: Event) => {
      const ids = new Set((ev as CustomEvent<{ ids: string[] }>).detail.ids);
      dirty.current = true;
      requestAnimationFrame(() => requestAnimationFrame(() => {
        const el = scrollRef.current, s = st();
        if (!el || !s.project) return;
        const hits = layout(s.project).flatMap((r) => r.track.clips.filter((c) => ids.has(c.id)).map((c) => ({ r, c })));
        if (!hits.length) return;
        const k = s.pxPerSec / US, x0 = PAD + Math.min(...hits.map(({ c }) => c.startUs)) * k, x1 = PAD + Math.max(...hits.map(({ c }) => c.startUs + c.durationUs)) * k;
        const w = el.clientWidth, sl = el.scrollLeft, room = 40;
        if (x1 - x0 > w - room * 2) { if (x0 < sl || x0 > sl + w - room * 3) el.scrollLeft = Math.max(0, x0 - room); }
        else if (x0 < sl + 4 || x1 > sl + w - 4) el.scrollLeft = Math.max(0, x0 < sl + 4 ? x0 - room : x1 - w + room);
        const y0 = Math.min(...hits.map(({ r }) => r.y)), y1 = Math.max(...hits.map(({ r }) => r.y + r.h));
        if (y0 < el.scrollTop + RULER) el.scrollTop = y0 - RULER - 4;
        else if (y1 > el.scrollTop + el.clientHeight) el.scrollTop = Math.min(y0 - RULER - 4, y1 - el.clientHeight + 8);
      }));
    };
    window.addEventListener(LAND_EVENT, show);
    return () => window.removeEventListener(LAND_EVENT, show);
  }, []);

  // 按着滚动条的时候不翻页。拖滚动条松手时不一定有 pointerup，所以也看鼠标移动时还按没按着
  useEffect(() => {
    const el = scrollRef.current!, ps = playScroll.current;
    const down = (e: PointerEvent) => { ps.held = e.target === el; };
    const up = (e: PointerEvent) => { if (ps.held && !e.buttons) ps.held = false; };
    el.addEventListener("pointerdown", down);
    window.addEventListener("pointermove", up);
    window.addEventListener("pointerup", up);
    return () => { el.removeEventListener("pointerdown", down); window.removeEventListener("pointermove", up); window.removeEventListener("pointerup", up); };
  }, []);

  // 滚轮缩放、横向滚动。按住边缘继续向两端定位。
  useEffect(() => {
    const el=scrollRef.current!;
    const wheel=(e:WheelEvent)=>{
      const mods=st().settings.shortcuts;
      if(wheelHeld(e,mods)){
        e.preventDefault();
        const s=st(), x=e.clientX-el.getBoundingClientRect().left, dy=e.deltaY || e.deltaX; // 按住 Shift 时浏览器把滚动算成横向
        if(!dy || !s.project)return;
        pointer.current={at:Math.max(0,(x+el.scrollLeft-PAD)*US/s.pxPerSec),x};
        s.setZoom(s.pxPerSec*(dy<0?1.15:1/1.15));
        if(st().pxPerSec===s.pxPerSec)pointer.current=undefined;
        return;
      }
      if(e.ctrlKey || e.metaKey) return e.preventDefault(); // 改用别的键缩放时，也不让整页跟着缩放
      if(dragRef.current) return;
      const dx=e.deltaX || (e.shiftKey || el.scrollHeight<=el.clientHeight ? e.deltaY : 0);
      if(!dx)return;
      e.preventDefault();
      const state=st();
      const delta=dx*(e.deltaMode===1?16:e.deltaMode===2?el.clientWidth:1);
      if(!state.project)return;
      if(state.playing){ el.scrollLeft+=delta; return; } // 播放中只滚动看别处，不停下、不挪播放头
      const at=Math.max(0,Math.min(timelineEnd(shownProject(state)),state.playheadUs+delta*US/state.pxPerSec));
      state.setPlaying(false);
      state.seek(Math.round(at));
      const px=PAD+at*state.pxPerSec/US;
      el.scrollLeft=Math.max(0,px-Math.max(30,Math.min(el.clientWidth-30,PAD+state.playheadUs*state.pxPerSec/US-el.scrollLeft)));
    };
    el.addEventListener("wheel",wheel,{passive:false});
    return ()=>el.removeEventListener("wheel",wheel);
  },[]);

  // ---------- 绘制 ----------
  useLayoutEffect(() => {
    let raf = 0;
    const draw = () => {
      raf = requestAnimationFrame(draw);
      const el=scrollRef.current;
      const dragNow=dragRef.current;
      const state=st();
      if(el && state.project){
        const width=el.clientWidth;
        if(dragNow?.kind==="scrub"){
          const x=Math.min(width,Math.max(0,dragNow.x));
          const speed=x<36?x-36:x>width-36?x-width+36:0;
          if(speed){
            const old=el.scrollLeft;
            const maxScroll=Math.max(0,PAD+timelineEnd(shownProject(state))*state.pxPerSec/US-width+36);
            const step=Math.sign(speed)*Math.ceil(Math.abs(speed)*.55);
            el.scrollLeft=step<0?old+step:Math.max(old,Math.min(maxScroll,old+step));
            if(old!==el.scrollLeft){
              dragNow.snapAt=undefined;
              state.seek(Math.min(timelineEnd(shownProject(state)),Math.round(Math.max(0,x+el.scrollLeft-PAD)*US/state.pxPerSec)));
            }
          }
        }else if(dragNow?.kind==="move" && dragNow.moved){ // 拖到边缘：左右、上下都自己滚，滚完按鼠标位置重算落点
          const { x = 0, y = 0 } = dragNow, h=el.clientHeight, pull=(v:number)=>Math.sign(v)*Math.min(22,Math.ceil(Math.abs(v)*.5));
          el.scrollLeft+=pull(x<32?x-32:x>width-32?x-width+32:0);
          el.scrollTop+=pull(y<RULER+8?y-RULER-8:y>h-16?y-h+16:0);
        }else if(!dragNow){ // 播放线自己往前走，快到右边时翻一页；用户刚滚动过就先不动
          const x=PAD+state.playheadUs*state.pxPerSec/US;
          const to=playScroll.current.next(performance.now(),state.playing,x,el.scrollLeft,width);
          if(to!==undefined)el.scrollLeft=to;
        }
      }
      if (!dirty.current && !flashing()) return;
      dirty.current = false;
      wanted = new Map();
      const cv = canvasRef.current;
      if (!cv) return;
      const s = st();
      const p = batch?.project ?? s.project;
      if (!p) return;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const W = view.w, H = view.h;
      if (cv.width !== W * dpr || cv.height !== H * dpr) {
        cv.width = W * dpr;
        cv.height = H * dpr;
      }
      const ctx = cv.getContext("2d")!;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, W, H);
      const ppx2 = s.pxPerSec / US;
      const X = (us: number) => PAD + us * ppx2 - view.sl;
      const rowsNow = layout(p);
      const sel = new Set(s.selection);
      for (const id of batch?.clipIds ?? []) sel.add(id);
      const drag = dragRef.current;
      const P = pal();
      const beatsOf = new Map((s.analysis?.media || []).filter((m) => m.beats?.length).map((m) => [m.mediaId, m.beats!]));

      // 轨道底
      ctx.save();
      ctx.translate(0, -view.st);
      ctx.fillStyle = alpha(P.text, 0.045);
      for (const r of rowsNow) ctx.fillRect(0, r.y + r.h - 1, W, 1);
      const plan = drag?.kind === "move" && drag.moved ? drag.plan : undefined, offsets = plan?.offsets;
      // 片段
      for (const r of rowsNow) {
        for (const c of r.track.clips) {
          if (drag && drag.kind === "move" && drag.moved && !drag.group && drag.clip.id === c.id) continue;
          if (plan?.put.has(c.id)) continue; // 换了轨道的，后面画在落点上
          let start = c.startUs + (offsets?.get(c.id) || 0), dur = c.durationUs;
          if (drag && drag.kind === "trim" && drag.clip.id === c.id) {
            if (drag.side === "left") {
              dur = c.startUs + c.durationUs - drag.toUs;
              if (c.kind !== "transition") start = drag.toUs; // 转场总是从接缝开始，拖左端往外是加长
            } else dur = drag.toUs - c.startUs;
          }
          drawClip(ctx, p, r.track.kind === "audio" || isCompound(c) ? liveClip(c) : c, r, X(start), Math.max(2, dur * ppx2), sel.has(c.id), c.mediaId ? beatsOf.get(c.mediaId) : undefined, drag?.kind === "sound" && drag.d.on && drag.d.clip.id === c.id ? drag.d.part : undefined);
          if (r.track.kind === "video") drawFxBars(ctx, c, r, X(start), Math.max(2, dur * ppx2), ppx2, sel, drag);
        }
      }
      // 正在生成的声音
      const bottom = (rowsNow.at(-1)?.y || RULER) + (rowsNow.at(-1)?.h || 0);
      let line = 0;
      for (const w of waitRef.current) {
        const row = w.trackId ? rowsNow.find((r) => r.track.id === w.trackId) : undefined, y = row ? row.y : bottom + line++ * WAIT_H;
        if (!row) { ctx.fillStyle = alpha(P.text, 0.045); ctx.fillRect(0, y + WAIT_H - 1, W, 1); }
        drawWait(ctx, w, X(w.job.startUs), y, Math.max(4, w.job.durationUs * ppx2), row ? row.h : WAIT_H, P, W);
      }
      // 特效要加到哪一段上：描一圈，写明会怎样
      const onto = drag?.kind === "move" && drag.moved ? drag.onto : dropRef.current?.onto;
      if (onto) {
        const r = rowsNow.find((x) => x.track.clips.some((c) => c.id === onto.id));
        if (r) {
          const x0 = X(onto.startUs), w = Math.max(24, onto.durationUs * ppx2);
          ctx.fillStyle = alpha(P.info, 0.28);
          ctx.strokeStyle = P.info;
          ctx.lineWidth = 2;
          rr(ctx, x0 + 1, r.y + 3, w - 2, r.h - 7, 5);
          ctx.fill();
          ctx.stroke();
          const seen = Math.max(x0, 0);
          if (drag?.kind === "move") { // 松手后特效占的时间
            const a = Math.max(onto.startUs, drag.ghostUs), z = Math.min(onto.startUs + onto.durationUs, drag.ghostUs + drag.clip.durationUs);
            ctx.fillStyle = P.info;
            rr(ctx, X(a) + 1, r.y + r.h - 21, Math.max(10, (z - a) * ppx2 - 2), 14, 3.5);
            ctx.fill();
          }
          pill(ctx, drag?.kind === "move" && drag.clip.host?.id === onto.id ? "在这一段里移动" : "加到这一段", Math.min(seen + 8, x0 + w + 4), r.y + 8, P);
        }
      }
      // 镜头切点：细虚线（拖动播放头 / 片段时会吸到这里）
      const cuts = shotCuts(p, s.analysis);
      if (cuts.length) {
        const rowOf = new Map<string, Row>();
        for (const r of rowsNow) for (const c of r.track.clips) rowOf.set(c.id, r);
        ctx.strokeStyle = alpha(P.text, 0.55);
        ctx.setLineDash([2, 3]);
        ctx.lineWidth = 1;
        for (const ct of cuts) {
          const r = rowOf.get(ct.clipId);
          if (!r || (drag && drag.kind === "move" && drag.moved && !drag.group && drag.clip.id === ct.clipId)) continue;
          if (plan?.put.has(ct.clipId)) continue;
          const x = Math.round(X(ct.atUs + (offsets?.get(ct.clipId) || 0))) + 0.5;
          if (x < -5 || x > W + 5) continue;
          ctx.beginPath();
          ctx.moveTo(x, r.y + 3);
          ctx.lineTo(x, r.y + r.h - 3);
          ctx.stroke();
        }
        ctx.setLineDash([]);
      }
      // 移动中的幽灵片段
      if (drag && drag.kind === "move" && drag.moved && drag.newTrack) {
        const gy = drag.newTrack.y + view.st, gh = 44, gx = X(drag.ghostUs), gw = Math.max(40, drag.clip.durationUs * ppx2);
        ctx.fillStyle = alpha(P.text, 0.06);
        ctx.fillRect(0, gy, W, gh);
        ctx.fillStyle = alpha(P.text, 0.2);
        ctx.strokeStyle = P.text;
        ctx.setLineDash([5, 4]);
        rr(ctx, gx, gy + 2, gw, gh - 4, 7);
        ctx.fill();
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.fillStyle = P.text;
        ctx.font = "600 11px system-ui, sans-serif";
        ctx.textBaseline = "middle";
        ctx.fillText(drag.track.kind === "video" ? "＋ 新建画中画轨" : "＋ 新建轨道", gx + 8, gy + gh / 2);
      } else if (drag && drag.kind === "move" && drag.moved && !drag.group && !drag.onto && !plan?.put.size) {
        const gr = rowsNow.find((r) => r.track.id === drag.ghostTrack.id);
        if (gr && (drag.clip.kind !== "effect" || gr.track.kind === "effect")) {
          ctx.globalAlpha = 0.85;
          drawClip(ctx, p, drag.clip, gr, X(drag.ghostUs), drag.clip.durationUs * ppx2, true);
          ctx.globalAlpha = 1;
        }
      }
      if (plan) drawGroup(ctx, p, rowsNow, plan, drag as Extract<Drag, { kind: "move" }>, X, ppx2, { W, H, st: view.st });
      // 素材拖入预览
      const drop = dropRef.current;
      if (drop?.sound) { // 从本机库拖过来的声音：红线是对齐点
        const { row, us, sound } = drop, lead = sound.range ? sound.range.syncUs - sound.range.inUs : sound.item.syncUs || 0;
        const ok = row?.track.kind === "audio" && !row.track.locked, y = ok ? row!.y + 3 : bottom + 3, h = ok ? row!.h - 7 : 39, x = X(Math.max(0, us - lead)), w = Math.max(16, (sound.durationUs - Math.max(0, lead - us)) * ppx2);
        ctx.fillStyle = alpha(P.text, 0.16);
        ctx.strokeStyle = P.text;
        ctx.setLineDash([5, 4]);
        rr(ctx, x, y, w, h, 6);
        ctx.fill();
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.fillStyle = P.playhead;
        ctx.fillRect(X(us) - 0.75, y - 2, 1.5, h + 4);
        pill(ctx, ok ? sound.item.name : `${sound.item.name} · 放到音效轨`, Math.max(4, x + 6), y + 10, P);
      } else if (drop && drop.row && !drop.onto && !drop.preset) {
        const x = X(drop.us);
        ctx.fillStyle = alpha(P.text, 0.18);
        ctx.strokeStyle = P.text;
        ctx.setLineDash([5, 4]);
        rr(ctx, x, drop.row.y + 2, 120, drop.row.h - 4, 7);
        ctx.fill();
        ctx.stroke();
        ctx.setLineDash([]);
      }
      ctx.restore();

      // 正在改特效、转场的长短：旁边写出秒数，拉不动时说明原因
      if (drag && drag.kind === "trim" && (drag.clip.kind === "effect" || drag.clip.kind === "transition")) {
        const r = rowsNow.find((x) => x.track.id === drag.track.id), left = drag.side === "left";
        const long = left ? drag.clip.startUs + drag.clip.durationUs - drag.toUs : drag.toUs - drag.clip.startUs;
        if (r) pill(ctx, `${(long / US).toFixed(1)} 秒${drag.why ? ` · ${drag.why}` : ""}`, Math.max(4, X(drag.clip.kind === "transition" ? drag.clip.startUs + long : drag.toUs) + (left && drag.clip.kind !== "transition" ? 6 : 8)), Math.max(RULER + 2, r.y - view.st - 20), P);
      }

      // 几段一起拖：鼠标旁边写明几段、去哪里、挪了多少
      if (plan && drag?.kind === "move") pill(ctx, groupSay(p, plan, drag), drag.x! + 14, Math.max(RULER + 2, Math.min(H - 22, drag.y! + 18)), P);

      // 框选框
      if (drag && drag.kind === "box" && drag.moved) {
        const bx = Math.min(drag.x0, drag.x1), by = Math.min(drag.y0, drag.y1);
        ctx.fillStyle = alpha(P.text, 0.08);
        ctx.strokeStyle = alpha(P.text, 0.85);
        ctx.lineWidth = 1;
        ctx.fillRect(bx, by, Math.abs(drag.x1 - drag.x0), Math.abs(drag.y1 - drag.y0));
        ctx.strokeRect(bx + 0.5, by + 0.5, Math.abs(drag.x1 - drag.x0), Math.abs(drag.y1 - drag.y0));
      }

      // 吸附线
      const snapAt = drag && (drag.kind === "move" || drag.kind === "trim" || drag.kind === "scrub" || drag.kind === "region") ? drag.snapAt : undefined;
      if (snapAt !== undefined) {
        const x = X(snapAt);
        ctx.strokeStyle = P.info;
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.moveTo(x, RULER);
        ctx.lineTo(x, H);
        ctx.stroke();
      }

      // 选定区域：轨道上淡淡铺一层，两头各一条线
      const picking = soundZone(p); // 音频页正在选片段：用白色的选区，蓝色的先不画
      if (picking) {
        const a = X(picking.startUs), b = X(picking.endUs);
        ctx.fillStyle = alpha(P.text, 0.055);
        ctx.fillRect(a, 0, b - a, H);
        ctx.fillStyle = P.text;
        ctx.fillRect(a - 1, 0, 2, H);
        ctx.fillRect(b - 1, 0, 2, H);
      }
      const zone = regionOf(p, s.regions[p.id]);
      const zx = zone && !picking && [X(zone.startUs), X(zone.endUs)];
      if (zx) {
        ctx.fillStyle = alpha(P.info, 0.09);
        ctx.fillRect(zx[0], RULER, zx[1] - zx[0], H);
        ctx.fillStyle = alpha(P.info, 0.75);
        ctx.fillRect(zx[0] - 0.5, RULER, 1, H);
        ctx.fillRect(zx[1] - 0.5, RULER, 1, H);
      }
      // 只有一个点：一条虚线加一面小旗，不铺满
      const marks = zone || picking ? undefined : s.regions[p.id], lone = (["inUs", "outUs"] as const).filter((k) => marks?.[k] !== undefined);
      if (lone.length) {
        ctx.strokeStyle = P.info;
        ctx.lineWidth = 1;
        ctx.setLineDash([4, 3]);
        for (const k of lone) {
          const x = Math.round(X(marks![k]!)) + 0.5;
          ctx.beginPath();
          ctx.moveTo(x, RULER);
          ctx.lineTo(x, H);
          ctx.stroke();
        }
        ctx.setLineDash([]);
      }
      // 全选工具：指着的这一点左边（右边）淡淡铺一层
      const side = s.tool === "left" || s.tool === "right" ? s.tool : undefined;
      if (side && aim.current && !drag && !rowsNow.some((x) => x.track.id === aim.current!.track && x.track.locked)) {
        const r = aim.current.track ? rowsNow.find((x) => x.track.id === aim.current!.track) : undefined;
        const ax = aim.current.x, top = r ? Math.max(RULER, r.y - view.st) : RULER, h = r ? r.y + r.h - view.st - top : H - RULER;
        const from = side === "left" ? Math.max(0, X(0)) : ax;
        ctx.fillStyle = alpha(P.text, 0.05);
        if (h > 0) ctx.fillRect(from, top, (side === "left" ? ax : W) - from, h);
        ctx.fillStyle = alpha(P.text, 0.6);
        if (h > 0) ctx.fillRect(Math.round(ax), top, 1, h);
      }

      // 标尺
      ctx.fillStyle = P.bg;
      ctx.fillRect(0, 0, W, RULER);
      ctx.fillStyle = P.line;
      ctx.fillRect(0, RULER - 1, W, 1);
      const [major] = niceStep(s.pxPerSec);
      const t0 = Math.max(0, (view.sl - PAD) / s.pxPerSec);
      const t1 = (view.sl + W) / s.pxPerSec;
      ctx.font = '11px "JetBrains Mono","Cascadia Code",Consolas,monospace';
      ctx.textBaseline = "top";
      for (let n = Math.floor(t0 / major); n * major <= t1; n++) {
        const x = Math.round(X(n * major * US));
        ctx.fillStyle = alpha(P.text, 0.17);
        ctx.fillRect(x, 5, 1, 15);
        ctx.fillStyle = P.faint;
        ctx.fillText(fmtRuler(n * major), x + 6, 7);
      }
      if (picking) {
        ctx.fillStyle = alpha(P.text, 0.055);
        ctx.fillRect(X(picking.startUs), 0, X(picking.endUs) - X(picking.startUs), RULER);
      }
      if (zx) { // 标尺下沿一条色带，两头是可以拖的把手
        ctx.fillStyle = alpha(P.info, 0.45);
        ctx.fillRect(zx[0], RULER - ZONE_H, zx[1] - zx[0], ZONE_H);
        ctx.fillStyle = P.info;
        ctx.fillRect(zx[0], RULER - ZONE_H, 5, ZONE_H);
        ctx.fillRect(zx[1] - 5, RULER - ZONE_H, 5, ZONE_H);
      }
      for (const k of lone) { // 小旗朝着区域会在的那一边
        const x = X(marks![k]!), to = k === "inUs" ? 1 : -1;
        ctx.fillStyle = P.info;
        ctx.beginPath();
        ctx.moveTo(x, RULER - ZONE_H - 2);
        ctx.lineTo(x + 9 * to, RULER - ZONE_H - 2);
        ctx.lineTo(x + 5 * to, RULER - (ZONE_H + 2) / 2);
        ctx.lineTo(x + 9 * to, RULER);
        ctx.lineTo(x, RULER);
        ctx.fill();
      }
      for (const m of p.markers) {
        const x = X(m.atUs);
        ctx.fillStyle = m.color || P.playhead;
        ctx.beginPath();
        ctx.moveTo(x - 5, 2);
        ctx.lineTo(x + 5, 2);
        ctx.lineTo(x + 5, 9);
        ctx.lineTo(x, 14);
        ctx.lineTo(x - 5, 9);
        ctx.fill();
      }

      // 播放头：红色细线，顶部一个小旗
      const px = Math.round(X(s.playheadUs));
      ctx.fillStyle = P.playhead;
      ctx.fillRect(px - 0.75, 4, 1.5, H);
      ctx.beginPath();
      ctx.moveTo(px - 5.5, 3);
      ctx.lineTo(px + 5.5, 3);
      ctx.lineTo(px + 5.5, 11.5);
      ctx.lineTo(px, 16);
      ctx.lineTo(px - 5.5, 11.5);
      ctx.fill();
      if (drag?.kind === "sound" && drag.d.on) drawSay(ctx, drag.d.say, drag.x, drag.y, W);
      loadThumbs();
      // 刚滚动过、还没按新位置画的不算
      if ((batch === st().mcpPreview || st().inside.length) && el && Math.abs(el.scrollTop - view.st) < 1 && Math.abs(el.scrollLeft - view.sl) < 1) putOn.drawn = true;
    };
    dirty.current = true;
    // Render temporary tracks in the same frame as their preview badge.
    if (batch) draw();
    else raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
  }, [view, batch]); // eslint-disable-line react-hooks/exhaustive-deps

  // ---------- 命中测试 ----------
  /** 转场、特效条的两端。窄的时候右边一半都算右端，总能拉长 */
  const edgeOf = (c: Clip, cx: number): "left" | "right" | undefined => {
    const x0 = xOf(c.startUs), x1 = Math.max(x0 + (c.kind === "transition" ? TRANS_MIN : 12), xOf(c.startUs + c.durationUs)), w = x1 - x0;
    if (w < 28) return cx > x0 + w * 0.55 ? "right" : undefined;
    return cx - x0 < 7 ? "left" : x1 - cx < 8 ? "right" : undefined;
  };
  const hit = (cx: number, cy: number) => {
    const y = cy + view.st;
    const row = rows.find((r) => y >= r.y && y <= r.y + r.h);
    if (!row) return { row: undefined as Row | undefined };
    if (isTrans(row.track)) { // 转场很短，画面缩小时按至少 16 像素宽来点；旁边 5 像素也算抓到了右端
      const near = row.track.clips.map((c) => ({ c, x0: xOf(c.startUs), x1: Math.max(xOf(c.startUs) + TRANS_MIN, xOf(c.startUs + c.durationUs)) })).filter((q) => cx >= q.x0 - 3 && cx <= q.x1 + 5).at(-1);
      return near ? { row, clip: near.c, piece: near.c, edge: edgeOf(near.c, cx) } : { row };
    }
    for (const c of row.track.clips) {
      const x0 = xOf(c.startUs), x1 = xOf(c.startUs + c.durationUs);
      if (cx >= x0 - 1 && cx <= x1 + 1) {
        const edge = x1 - x0 > 16 ? (cx - x0 < 7 ? "left" : x1 - cx < 7 ? "right" : undefined) : undefined;
        // 片段底部的特效条单独点得到
        const bar = row.track.kind === "video" ? fxBars(c, row.h - 7).bars.find((b) => y >= row.y + 3 + b.y - 1 && y <= row.y + 3 + b.y + b.h && cx >= xOf(b.fx.startUs) - 1 && cx <= Math.max(xOf(b.fx.startUs) + 12, xOf(b.fx.startUs + b.fx.durationUs)) + 1)?.fx : undefined;
        if (bar) return { row, clip: c, piece: bar, edge: edgeOf(bar, cx) };
        return { row, clip: c, edge: edge as "left" | "right" | undefined };
      }
    }
    return { row };
  };

  /** 指着选中的声音片段上的哪个把手 */
  const soundPart = (h: ReturnType<typeof hit>, x: number, y: number) =>
    h.clip && !h.piece && h.row && tunable(project, h.row.track, h.clip) && !h.row.track.locked && st().selection.includes(h.clip.id)
      ? soundHit(h.clip, { x: xOf(h.clip.startUs), y: h.row.y + 3 - view.st, w: h.clip.durationUs * ppx, h: h.row.h - 7, up: fxRoom(h.clip, h.row.h - 7) }, x, y) : undefined;

  const local = (e: { clientX: number; clientY: number }) => {
    const r = canvasRef.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };

  // 全高播放线可直接抓取。Alt 或中键从任意轨道开始定位。
  const scrubHit = (x:number, e:React.PointerEvent) => e.altKey || e.button===1 ||
    (tool !== "left" && tool !== "right" && !e.shiftKey && !e.ctrlKey && !e.metaKey && Math.abs(xOf(st().playheadUs)-x)<=4);
  const marks = useCut((s) => s.regions[project.id]);
  const zone = regionOf(project, marks), marked = hasMarks(marks);
  /** 指着区域的哪一头：标尺下沿的把手，或轨道空白处的竖线。播放头压在上面时，标尺下沿归把手，别处归播放头 */
  const zoneEdge = (x: number, y: number): { fixed?: number; side: "inUs" | "outUs" } | undefined => {
    if (!marks || !marked || soundZone(project) || (y < RULER && y < RULER - ZONE_H - 2)) return undefined;
    const band = y < RULER;
    if (!band && (Math.abs(xOf(st().playheadUs) - x) <= 4 || hit(x, y).clip)) return undefined;
    const at = { inUs: zone?.startUs ?? marks.inUs, outUs: zone?.endUs ?? marks.outUs };
    const far = (k: "inUs" | "outUs") => (at[k] === undefined ? Infinity : Math.abs(xOf(at[k]!) + (band ? (k === "inUs" ? 2 : -2) : 0) - x));
    const side = far("inUs") <= far("outUs") ? "inUs" : "outUs";
    if (far(side) > (band ? 7 : 4)) return undefined;
    return { side, fixed: zone && (side === "inUs" ? zone.endUs : zone.startUs) };
  };
  const onDown = (e: React.PointerEvent) => {
    if (e.button !== 0 && e.button !== 1) return;
    if (e.button===1) e.preventDefault();
    setMenu(null);
    const { x, y } = local(e);
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
    const edge = zoneEdge(x, y);
    if (e.button === 0 && ((y < RULER && e.shiftKey) || (edge && (tool === "select" || y < RULER) && !e.shiftKey && !e.ctrlKey && !e.metaKey))) {
      dragRef.current = edge ? { kind: "region", ...edge, before: marks! } : { kind: "region", fixed: snapFrame(usOf(x), project.fps || 30), before: marks || {} };
      return;
    }
    if (y < RULER || scrubHit(x,e)) {
      // The playhead crosses the entire timeline. A drag still scrubs,
      // but a plain click on it should select the underlying clip.
      const under = y >= RULER && e.button === 0 && !e.altKey ? hit(x, y) : undefined;
      const pickOnClick = tool === "select" && under?.row && !under.row.track.locked
        ? (under.piece ?? under.clip)?.id : undefined;
      dragRef.current = { kind: "scrub", x, x0: x, pickOnClick,
        drop: e.button === 0 && !e.altKey && !under?.clip && !under?.piece };
      st().setPlaying(false);
      if (magnet && !st().settings.snapOff) {
        const at = usOf(x);
        const r = snap(at, shotCuts(st().project!, st().analysis).map((s) => s.atUs), 8 / ppx);
        st().seek(r.v);
        return;
      }
      st().seek(usOf(x));
      return;
    }
    const h = hit(x, y);
    if (tool === "left" || tool === "right") return pickSide(e, x, y, h);
    if (h.piece && h.row) { // 转场、附在片段上的特效
      const s = st(), c = h.piece, trans = c.kind === "transition";
      if (trans && h.row.track.locked) return s.toast("转场所在轨道已锁定", "info");
      if (trans && (e.ctrlKey || e.metaKey || e.shiftKey)) {
        // Transition IDs are virtual. Never mix them with source video IDs.
        const keep = s.selection.filter(id => id.startsWith("tr:"));
        const lane = h.row.track.clips.map(item => item.id);
        const a = lane.indexOf(keep[keep.length - 1]), b = lane.indexOf(c.id);
        if (e.shiftKey && a >= 0 && b >= 0) {
          s.select([...new Set([...keep, ...lane.slice(Math.min(a, b), Math.max(a, b) + 1)])]);
        } else s.select(keep.includes(c.id) ? keep.filter(id => id !== c.id) : [...keep, c.id]);
        s.setPlaying(false);
        s.setLeftTab("transition");
        return;
      }
      s.select([c.id]);
      if (trans) {
        s.setPlaying(false);
        s.setLeftTab("transition");
        const at = s.playheadUs;
        if (at < c.startUs || at >= c.startUs + c.durationUs) s.seek(c.startUs + c.durationUs / 2); // 停在转场中间，看得到效果
      }
      if (livePlan(s)) return void syncPlans();
      if (h.row.track.locked) return s.toast("轨道已锁定，解锁后才能改", "info");
      if (tool === "blade" && !trans) {
        const ops = keyOps.split(s.project!, [c.id], usOf(x));
        if (ops.length) void s.apply(ops, "分割特效");
        return;
      }
      if (h.edge) dragRef.current = { kind: "trim", clip: c, track: h.row.track, side: h.edge, toUs: h.edge === "left" ? c.startUs : c.startUs + c.durationUs };
      else if (!trans) dragRef.current = { kind: "move", clip: c, track: h.row.track, grabUs: usOf(x) - c.startUs, startX: x, startY: y, moved: false, ghostUs: c.startUs, ghostTrack: h.row.track };
      return;
    }
    const transBox = isTrans(h.row?.track);
    if (transBox) { h.row = undefined; h.clip = undefined; }
    if (h.clip && h.row) {
      if (h.row.track.locked) return;
      const s = st();
      if (livePlan(s)) { s.select([h.clip.id]); void syncPlans(); return; } // 执行中只能选中查看，不能拖动修剪
      if (tool === "blade") {
        const at = magnet && !s.settings.snapOff ? snap(usOf(x), [s.playheadUs, ...shotCuts(s.project!, s.analysis).map((c) => c.atUs)], 8 / ppx).v : usOf(x);
        const ops = keyOps.split(s.project!, [h.clip.id], at);
        if (ops.length) void s.apply(ops, "分割");
        return;
      }
      const part = tool === "select" && !e.ctrlKey && !e.shiftKey && !e.metaKey ? soundPart(h, x, y) : undefined;
      if (e.ctrlKey || e.shiftKey || e.metaKey) {
        const regular = s.selection.filter(id => !id.startsWith("tr:"));
        s.select(regular.includes(h.clip.id) ? regular.filter((i) => i !== h.clip!.id) : [...regular, h.clip.id]);
      } else s.select(s.selection.includes(h.clip.id) ? [...s.selection] : [h.clip.id]); // 重点一下也算刚选的，Esc 先取消它
      const ids = new Set(st().selection);
      if (!ids.has(h.clip.id)) return;
      const group = ids.size > 1 ? groupMove(s.project!, ids, h.clip.id) : undefined;
      // Keep the group intact while dragging. A plain click on a selected
      // clip narrows the next inspector or dialog edit to that clip.
      const repick = ids.size > 1 && !e.ctrlKey && !e.shiftKey && !e.metaKey ? [h.clip.id] : undefined;
      if (!group && h.edge) dragRef.current = { kind: "trim", clip: h.clip, track: h.row.track, side: h.edge, toUs: h.edge === "left" ? h.clip.startUs : h.clip.startUs + h.clip.durationUs };
      else dragRef.current = { kind: "move", group, repick, clip: h.clip, track: h.row.track, grabUs: usOf(x) - h.clip.startUs, startX: x, startY: y, moved: false, ghostUs: h.clip.startUs, ghostTrack: h.row.track };
      if (part) dragRef.current = { kind: "sound", x, y, move: dragRef.current, d: { part, clip: h.clip, all: soundsOf(s.project!, st().selection), room: { up: y + view.st - h.row.y, down: h.row.y + h.row.h - y - view.st }, x0: x, y0: y, on: false, patches: {}, say: "" } };
    } else {
      // 空白处：拖动 = 框选；不拖直接松开 = 取消选择并移动播放头
      const add = e.ctrlKey || e.shiftKey || e.metaKey;
      dragRef.current = { kind: "box", x0: x, y0: y, x1: x, y1: y, transitions: transBox, base: add ? st().selection.filter(id => id.startsWith("tr:") === transBox) : [], before: st().selection, moved: false };
    }
  };

  /** 向左 / 向右全选：按下就选好，按着的是没锁的片段时可以接着整体拖动 */
  const pickSide = (e: React.PointerEvent, x: number, y: number, h: ReturnType<typeof hit>) => {
    const s = st(), p = s.project!, side = tool as "left" | "right";
    const row = ownerOf(p, h.row?.track);
    if (e.shiftKey && !row) return;
    if (e.shiftKey && row!.locked) return s.toast("这条轨道已锁定，先解锁再选", "info");
    const ids = sideClips(p, usOf(x), side, e.shiftKey ? row!.id : undefined);
    const clip = isTrans(h.row?.track) || h.row?.track.locked ? undefined : h.clip;
    if (clip && !ids.includes(clip.id)) ids.push(clip.id); // 点在片段边缘上，差一个像素也算点中它
    const keep = clip && s.selection.length > 1 && s.selection.includes(clip.id);
    if (!keep) {
      s.select(ids);
      if (!ids.length) return s.toast(`这里${side === "left" ? "左" : "右"}侧没有可以选的片段`, "info");
    }
    if (!clip || !h.row) return;
    if (livePlan(s)) return void syncPlans();
    const all = new Set(keep ? s.selection : ids);
    dragRef.current = { kind: "move", group: all.size > 1 ? groupMove(p, all, clip.id) : undefined, clip, track: h.row.track, grabUs: usOf(x) - clip.startUs, repick: keep ? ids : undefined, startX: x, startY: y, moved: false, ghostUs: clip.startUs, ghostTrack: h.row.track };
  };

  /** 放弃正在拖的：片段回原处，框选、区域恢复成拖之前的样子 */
  const cancelDrag = () => {
    const d = dragRef.current;
    if (!d || d.kind === "scrub") return false;
    if (d.kind === "region") st().setRegion(project.id, d.before);
    if (d.kind === "box" && d.moved) st().select(d.before);
    if (d.kind === "sound") setLive();
    dragRef.current = null;
    dirty.current = true;
    if (canvasRef.current) canvasRef.current.style.cursor = "default";
    return true;
  };
  const cancelRef = useRef(cancelDrag);
  cancelRef.current = cancelDrag;
  useEffect(() => {
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || livePlan(st()) || !cancelRef.current()) return; // 执行中 Esc 先停执行
      e.preventDefault();
      e.stopImmediatePropagation();
    };
    window.addEventListener("keydown", esc, true);
    return () => window.removeEventListener("keydown", esc, true);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  // 换了工具，光标马上跟着变，不等鼠标再动
  useEffect(() => {
    aim.current = null;
    dirty.current = true;
    if (canvasRef.current) canvasRef.current.style.cursor = tool === "left" ? "w-resize" : tool === "right" ? "e-resize" : "default";
  }, [tool]);

  /** 从转场行开始框选时只选转场，避免连同视频一起删除。 */
  const inBox = (d: { x0: number; y0: number; x1: number; y1: number; transitions: boolean }) => {
    const xa = Math.min(d.x0, d.x1), xb = Math.max(d.x0, d.x1);
    const ya = Math.min(d.y0, d.y1) + view.st, yb = Math.max(d.y0, d.y1) + view.st;
    const ids: string[] = [];
    for (const r of rows) {
      if (r.track.locked || isTrans(r.track) !== d.transitions || r.y > yb || r.y + r.h < ya) continue;
      for (const c of r.track.clips) {
        const left = xOf(c.startUs);
        const right = Math.max(left + (d.transitions ? TRANS_MIN : 0), xOf(c.startUs + c.durationUs));
        if (right >= xa && left <= xb) ids.push(c.id);
      }
    }
    return ids;
  };

  /** 正在移动片段：鼠标在 (x, y) 时的落点 */
  const moveDrag = (d: Extract<Drag, { kind: "move" }>, x: number, y: number) => {
    const p = st().project!, tol = st().settings.snapOff ? 0 : 8 / ppx, yy = y + view.st;
    d.x = x;
    d.y = y;
    dirty.current = true;
    // 画面和特效单独拖一段时照旧；字幕、贴纸、声音单独一段换轨道，和几段一起拖用同一套规则
    if (!d.group && !d.clip.host) d.solo ??= groupMove(p, new Set([d.clip.id]), d.clip.id);
    const same = !!d.solo && ["text", "sticker", "audio"].includes(d.track.kind), lanes = d.group ?? (same ? d.solo : undefined);
    if (lanes) d.to = targetAt(rows, (t) => ownerOf(p, t), d.track, yy) ?? d.to;
    const across = !!lanes && !!d.to && !("trackId" in d.to && d.to.trackId === d.track.id);
    let start = Math.max(0, usOf(x) - d.grabUs);
    d.snapAt = undefined;
    if (magnet) {
      const pts = (d.pts ??= snapPoints(p, st().playheadUs, d.group?.ids ?? new Set([d.clip.id]), st().analysis));
      const all = across ? [...pts, d.clip.startUs] : pts; // 换轨道时原来的时刻也能吸住，方便只上下移
      const a = snap(start, all, tol), b = snap(start + d.clip.durationUs, all, tol);
      if (a.hit !== undefined && (b.hit === undefined || Math.abs(a.v - start) <= Math.abs(b.v - start - d.clip.durationUs))) {
        start = a.v;
        d.snapAt = a.hit;
      } else if (b.hit !== undefined) {
        start = b.v - d.clip.durationUs;
        d.snapAt = b.hit;
      }
    }
    d.ghostUs = Math.max(0, start);
    d.plan = undefined;
    d.newTrack = undefined;
    if (same && !across) d.ghostTrack = d.track;
    else if (lanes) {
      const want = Math.round(d.ghostUs - d.clip.startUs);
      d.plan = lanes.plan(want, d.to);
      if (d.plan.deltaUs !== want || d.plan.why) d.snapAt = undefined;
      d.ghostUs = d.clip.startUs + d.plan.deltaUs;
      canvasRef.current!.style.cursor = d.plan.why ? "not-allowed" : "grabbing";
      return;
    }
    canvasRef.current!.style.cursor = "grabbing";
    if (same) return;
    const row = rows.find((r) => yy >= r.y && yy <= r.y + r.h);
    const fx = d.clip.kind === "effect", kind = fx ? "effect" : d.track.kind;
    const ok = (t: Track) => !t.locked && !isTrans(t) && t.kind === kind;
    if (d.solo && row?.track.locked && row.track.kind === kind && row.track.id !== d.track.id) { // 指着锁定的轨道：不动，说明原因
      d.plan = d.solo.plan(0, { trackId: row.track.id });
      d.ghostUs = d.clip.startUs;
      d.ghostTrack = d.track;
      d.snapAt = d.onto = undefined;
      canvasRef.current!.style.cursor = "not-allowed";
      return;
    }
    if (fx) d.onto = fxTarget(ownerOf(p, row?.track), usOf(x)); // 特效拖到画面片段上：松手加给那一段
    const mainRow = rows.find((r) => r.track.main);
    d.newTrack = undefined;
    if (d.onto) d.ghostTrack = d.track;
    else if (row && ok(row.track)) d.ghostTrack = row.track;
    else if (kind !== "audio" && mainRow && yy < mainRow.y) {
      // 主轨上方没有同类轨：在指针处预览一条新轨，放开就新建（视频 = 画中画）
      d.newTrack = { y: Math.max(RULER + 2, y - 22) };
    } else if (kind === "audio" && !row) {
      const last = rows.at(-1);
      if (last && yy > last.y + last.h) d.newTrack = { y: Math.min(view.h - 46, y - 22) };
    }
  };
  // 拖动中时间线滚动了：鼠标没动，落点也要跟着变
  useLayoutEffect(() => {
    const d = dragRef.current;
    if (d?.kind === "move" && d.moved) moveDrag(d, d.x!, d.y!);
  }, [view.sl, view.st]); // eslint-disable-line react-hooks/exhaustive-deps

  const onMove = (e: React.PointerEvent) => {
    const { x, y } = local(e);
    const held = dragRef.current;
    const cv = canvasRef.current!;
    if (held?.kind === "sound") {
      const { d } = held, dx = x - d.x0, dy = y - d.y0;
      held.x = x;
      held.y = y;
      if (!d.on) {
        if (d.part === "vol" ? Math.abs(dx) + Math.abs(dy) < 4 : Math.abs(dx) < 2) return;
        if (d.part === "vol" && Math.abs(dx) > Math.abs(dy)) dragRef.current = held.move; // 往左右拖：移动片段
        else d.on = true;
      }
      const away = d.part === "vol" && d.on && (y < d.y0 - d.room!.up - KEEP || y > d.y0 + d.room!.down + KEEP);
      if (away) { // 拖出了这一行：是想换轨道，音量恢复原样，后面都按移动算
        setLive();
        dragRef.current = held.move;
      } else if (d.on) {
        dragSound(d, x, y, ppx, e.shiftKey);
        setLive(d.patches);
        dirty.current = true;
        return;
      }
    }
    const d = dragRef.current as Exclude<Drag, { kind: "sound" }> | null;
    if (!d) {
      if ((tool === "left" || tool === "right") && y >= RULER) {
        const r = hit(x, y).row?.track;
        aim.current = { x, track: e.shiftKey ? ownerOf(project, r)?.id : undefined };
        dirty.current = true;
        cv.style.cursor = tool === "left" ? "w-resize" : "e-resize";
        return;
      }
      if (aim.current) { aim.current = null; dirty.current = true; }
      const h = y >= RULER ? hit(x, y) : { row: undefined };
      cv.style.cursor = zoneEdge(x, y) && (tool === "select" || y < RULER) ? "ew-resize" : y < RULER && e.shiftKey ? "crosshair" : scrubHit(x,e) ? "col-resize" : tool === "blade" && "clip" in h && h.clip ? "crosshair" : "clip" in h && h.clip ? (h.edge ? "ew-resize" : { in: "ew-resize", out: "ew-resize", vol: "ns-resize", no: "grab" }[(tool === "select" && soundPart(h, x, y)) || "no"]) : y < RULER ? "col-resize" : "default";
      return;
    }
    const p = st().project!;
    const tol = useCut.getState().settings.snapOff ? 0 : 8 / ppx;
    if (d.kind === "scrub") {
      d.x=x;
      if (!d.moved && Math.abs(x - d.x0) < 3) return; // 手抖一两个像素仍算单击
      d.moved = true;
      // 拖播放头：靠近镜头切点 / 片段边缘时吸过去，方便在景别变化那一帧切开
      let at = usOf(x);
      if (magnet && tol > 0) {
        const pts: number[] = shotCuts(p, st().analysis).map((s) => s.atUs);
        for (const t of p.tracks) for (const c of t.clips) pts.push(c.startUs, c.startUs + c.durationUs);
        const r = snap(at, pts, tol);
        at = r.v;
        d.snapAt = r.hit;
      }
      st().seek(at);
    } else if (d.kind === "region") {
      const r = snap(usOf(x), snapPoints(p, st().playheadUs, new Set(), st().analysis), magnet ? tol : 0);
      const at = Math.min(timelineEnd(p), snapFrame(r.v, p.fps || 30));
      d.snapAt = r.hit;
      if (d.fixed === undefined) {
        const only = d.side!;
        if (only === "inUs" ? at < timelineEnd(p) : at > 0) st().setRegion(p.id, { [only]: at });
      } else if (at !== d.fixed) st().setRegion(p.id, { inUs: Math.min(at, d.fixed), outUs: Math.max(at, d.fixed) });
    } else if (d.kind === "box") {
      d.x1 = x;
      d.y1 = y;
      if (!d.moved && Math.abs(x - d.x0) + Math.abs(y - d.y0) < 4) return;
      d.moved = true;
      const ids = inBox(d);
      st().select([...new Set([...d.base, ...ids])]);
    } else if (d.kind === "move") {
      if (!d.moved && Math.abs(x - d.startX) + Math.abs(y - d.startY) < 4) return;
      d.moved = true;
      moveDrag(d, x, y);
    } else if (d.kind === "trim") {
      let to = usOf(x);
      d.snapAt = undefined;
      if (magnet) {
        // 修剪：也能吸到本片段里的镜头切点（剪掉一整个镜头）
        const own = shotCuts(p, st().analysis).filter((x) => x.clipId === d.clip.id).map((x) => x.atUs);
        const r = snap(to, [...snapPoints(p, st().playheadUs, new Set([d.clip.id]), st().analysis), ...own], tol);
        to = r.v;
        d.snapAt = r.hit;
      }
      const minDur = US / 30;
      if (d.side === "left") to = Math.min(to, d.clip.startUs + d.clip.durationUs - minDur);
      else to = Math.max(to, d.clip.startUs + minDur);
      d.toUs = Math.max(0, to);
      if (d.clip.kind === "effect" || d.clip.kind === "transition") {
        const lim = trimLimit(p, d.track, d.clip, d.side, usOf(x) === to ? to : d.toUs);
        if (lim.to !== d.toUs) d.snapAt = undefined;
        d.toUs = lim.to;
        d.why = lim.why;
      }
    }
    dirty.current = true;
  };

  const onUp = (e: React.PointerEvent) => {
    const d = dragRef.current;
    dragRef.current = null;
    dirty.current = true;
    if (!d) return;
    if (d.kind === "sound") {
      const ops = d.d.on ? dragOps(d.d) : [];
      if (ops.length) void commitLive(ops, dragLabel(d.d));
      else {
        setLive();
        if (!d.d.on && d.move.kind === "move" && d.move.repick) st().select(d.move.repick);
      }
      return;
    }
    if (d.kind === "scrub") {
      if (!d.moved && d.pickOnClick) st().select([d.pickOnClick]);
      if (d.drop && !d.moved && zone && !soundZone(project)) clearRegion(); // 单击标尺：播放头照常过去，成形的区域取消；只有一个点时留着，好去设另一个点
      return;
    }
    if (d.kind === "move" && !d.moved && d.repick) return st().select(d.repick);
    if (d.kind === "box") {
      if (!d.moved) {
        if (!d.base.length) st().select([]);
        if (zone && !soundZone(project) && !e.ctrlKey && !e.shiftKey && !e.metaKey) clearRegion(); // 正在选要配声音的一段时，点空白不清掉
        if (!leftSource()) st().seek(usOf(d.x0));
      }
      return;
    }
    if (d.kind === "move" && d.moved) {
      const lanes = d.group ?? (d.plan && d.solo);
      if (lanes) {
        const plan = d.plan!, clipIds = [...lanes.ids], deltaUs = plan.deltaUs;
        if (canvasRef.current) canvasRef.current.style.cursor = "default";
        if (plan.why) st().toast(plan.why, "info");
        else if (plan.put.size) {
          const to = d.to!, where = "trackId" in to ? { trackId: to.trackId } : { newTrack: true, ...("above" in to ? { aboveTrackId: to.above } : { belowTrackId: to.below }) };
          void st().apply([{ type: "move_clips", args: { clipIds, deltaUs, anchorClipId: d.clip.id, ...where, removeEmptyTrack: true } }], `${plan.put.size} 个片段换轨道`, (r) => { if (r[0]?.info) st().toast(r[0].info, "info"); });
          burst(e.clientX, e.clientY, 8);
        } else if (deltaUs) {
          void st().apply([{ type: "move_clips", args: { clipIds, deltaUs } }], "整体移动 " + clipIds.length + " 个片段");
        } else if (usOf(local(e).x) - d.grabUs < d.clip.startUs - 1 && lanes.plan(-1).deltaUs === 0) {
          st().toast("已到时间线起点，无法继续向前移动", "info");
        }
        return;
      }
      if (d.onto || d.clip.host) { // 特效：加到片段上，或从片段上拆下来
        const startUs = Math.round(d.ghostUs), pick = (r: { clipIds?: string[] }[]) => { if (r[0]?.clipIds) st().select(r[0].clipIds); };
        if (d.onto) void st().apply([{ type: "attach_effect", args: { clipId: d.clip.id, toClipId: d.onto.id, startUs, removeEmptyTrack: true } }], d.onto.id === d.clip.host?.id ? "移动特效" : "特效加到片段上", pick);
        else void st().apply([{ type: "detach_effect", args: { clipId: d.clip.id, startUs, ...(d.ghostTrack.kind === "effect" && !d.newTrack ? { trackId: d.ghostTrack.id } : {}) } }], "拆回特效轨", pick);
        burst(e.clientX, e.clientY, 8);
        return;
      }
      const args: Record<string, unknown> = { clipId: d.clip.id, startUs: Math.round(d.ghostUs) };
      if (d.newTrack) args.newTrack = true;
      else if (d.ghostTrack.id !== d.track.id) args.trackId = d.ghostTrack.id;
      if (args.newTrack || args.trackId) args.removeEmptyTrack = true; // 拖走最后一个片段，空轨跟着删，和移动是同一步
      st().apply([{ type: "move_clip", args }], d.newTrack ? (d.track.kind === "video" ? "移到画中画轨" : "移到新轨道") : "移动");
      burst(e.clientX, e.clientY, 8);
    } else if (d.kind === "trim") {
      const orig = d.side === "left" ? d.clip.startUs : d.clip.startUs + d.clip.durationUs;
      if (Math.abs(d.toUs - orig) > 1000) st().apply([{ type: "trim_clip", args: { clipId: d.clip.id, side: d.side, toUs: Math.round(d.toUs) } }], d.clip.kind === "transition" ? "转场时长" : d.clip.kind === "effect" ? "特效时长" : "修剪");
      if (d.why) st().toast(d.why, "info");
    }
  };

  // Snap the entire batch once. Snapping each item separately can interleave existing clips.
  const addVideos = (items: Media[], at: number, target?: Track) => {
    const track = target?.kind === "video" ? target : st().project?.tracks.find(t => t.main);
    if (!track || track.locked) return st().toast("请先解锁视频轨道", "err");
    const order = new Intl.Collator("zh-CN", { numeric:true, sensitivity:"base" });
    const videos = items.filter(m=>m.kind==="video" && m.durationUs>0)
      .sort((a,b)=>order.compare(a.folder||"", b.folder||"") || order.compare(a.name,b.name));
    if (!videos.length) return st().toast("文件夹内没有可用视频", "info");
    let start = Math.max(0, Math.round(at));
    if (track.main && !track.free) start = track.clips.reduce((sum,c)=>sum+(at>c.startUs+c.durationUs/2?c.durationUs:0),0);
    const ops = videos.map(m=>{
      const args={mediaId:m.id,trackId:track.id,startUs:start};
      start+=m.durationUs;
      return {type:"add_clip",args};
    });
    void st().apply(ops, "批量添加视频 · "+videos.length);
  };
  useEffect(()=>{
    const receive = async (ev: Event) => {
      const {paths,projectId,trackId,at}= (ev as CustomEvent).detail;
      if(projectId!==project.id || !paths.length)return;
      ev.preventDefault();
      try {
        const r=await queueImport({projectId, paths});
        if(!r || st().project?.id!==projectId)return;
        const track=r.project.tracks.find(t=>t.id===trackId);
        if(trackId && !track)return;
        addVideos(r.imported,at,track);
      } catch(err){st().toast((err as Error).message,"err")}
    };
    window.addEventListener("cut-timeline-files",receive);
    return ()=>window.removeEventListener("cut-timeline-files",receive);
  },[project]);
  // 素材拖入
  const onDragOver = (e: React.DragEvent) => {
    if (![FX_DRAG,SOUND_DRAG,"application/x-cut-media","application/x-cut-folder","Files"].some(k=>e.dataTransfer.types.includes(k))) return;
    e.preventDefault();
    const { x, y } = local(e);
    const yy = y + view.st;
    let us = usOf(x);
    const r = snap(us, snapPoints(project, st().playheadUs, new Set()), useCut.getState().settings.snapOff ? 0 : 8 / ppx);
    us = r.v;
    const row = rows.find((rw) => yy >= rw.y && yy <= rw.y + rw.h), fx = e.dataTransfer.types.includes(FX_DRAG);
    const preset = e.dataTransfer.types.includes(PRESET_DRAG);
    dropRef.current = { us, row, fx, preset, onto: preset ? ownerOf(project, row?.track)?.clips.find((c) => usOf(x) >= c.startUs && usOf(x) < c.startUs + c.durationUs) : fx ? fxTarget(ownerOf(project, row?.track), usOf(x)) : undefined, sound: e.dataTransfer.types.includes(SOUND_DRAG) ? dragging.now : undefined };
    dirty.current = true;
  };
  /** 一次放进多个素材：画面依次排在一条画面轨上，声音依次排在一条声音轨上，一步撤销 */
  const addMany = (items: Media[], at: number, target?: Track) => {
    const { ops, problem } = layMedia(st().project!, items, at, target);
    if (problem) st().toast(problem, problem.includes("锁定") ? "err" : "info");
    if (ops.length) void st().apply(ops, `添加 ${ops.length} 个素材`);
  };
  /** 素材面板里的特效、滤镜、转场放到时间线上 */
  const dropCard = (c: FxCard, at: { us: number; row?: Row; onto?: Clip }) => {
    const pick = (r: { clipIds?: string[] }[]) => { if (r[0]?.clipIds) st().select(r[0].clipIds); };
    if (c.preset) return void dropPreset(c.preset, at.onto?.id);
    if (c.transition) {
      if (!at.onto) return st().toast("把转场拖到画面片段上", "info");
      // 放在片段后半截，加到它和后一段之间
      const list = project.tracks.find((t) => t.clips.includes(at.onto!))?.clips || [], next = list.find((x) => Math.abs(x.startUs - at.onto!.startUs - at.onto!.durationUs) <= 1000);
      const to = next && at.us > at.onto.startUs + at.onto.durationUs / 2 ? next : at.onto;
      return void st().apply([{ type: "set_clip", args: { clipId: to.id, patch: { transitionIn: { kind: c.transition, durationUs: st().settings.transitionDurUs || US / 2 } } } }], "转场", () => st().select([`tr:${to.id}`]));
    }
    const what = { effect: c.effect, ...(c.look && { look: c.look }) };
    if (at.onto) return void st().apply([{ type: "add_effect", args: { ...what, clipId: at.onto.id } }], `${c.name}加到片段上`, pick);
    void st().apply([{ type: "add_effect", args: { ...what, startUs: Math.round(at.us), durationUs: 2 * US, ...(at.row?.track.kind === "effect" && !at.row.track.locked ? { trackId: at.row.track.id } : {}) } }], c.name, pick);
  };
  const onDrop = (e: React.DragEvent) => {
    const mid = e.dataTransfer.getData("application/x-cut-media");
    const drop = dropRef.current;
    dropRef.current = null;
    dirty.current = true;
    if(!drop)return;
    if (drop.sound) {
      e.preventDefault();
      const t = drop.row?.track, mine = t?.kind === "audio" && !t.locked && (t.audioRole === "sfx" || t.audioRole === "music" || t.name === "音乐");
      void putSound(drop.sound, drop.us, mine && !t.soundKind ? { trackId: t.id } : {}).catch((err: Error) => st().toast(err.message, "err"));
      burst(e.clientX, e.clientY, 10);
      return;
    }
    const card = e.dataTransfer.getData(FX_DRAG);
    if (card) {
      e.preventDefault();
      dropCard(JSON.parse(card) as FxCard, drop);
      burst(e.clientX, e.clientY, 10);
      return;
    }
    const folder=e.dataTransfer.getData("application/x-cut-folder");
    const { mediaSel, folderSel } = st();
    if (mediaSel.length + folderSel.length > 1 && (mediaSel.includes(mid) || folderSel.includes(folder))) { // 拖的是选中的一批
      e.preventDefault();
      addMany(pickedMedia(project, mediaSel, folderSel), drop.us, drop.row?.track);
      burst(e.clientX, e.clientY, 12);
      return;
    }
    if(folder){
      e.preventDefault();
      addVideos(project.media.filter(m=>m.folder===folder || m.folder?.startsWith(folder+"/")),drop.us,drop.row?.track);
      return;
    }
    if(e.dataTransfer.files.length){
      e.preventDefault();
      takeDrop(e.dataTransfer,{projectId:project.id,trackId:drop.row?.track.id,at:drop.us});
      return;
    }
    if (!mid) return;
    e.preventDefault();
    const m = project.media.find((x) => x.id === mid);
    const args: Record<string, unknown> = { mediaId: mid, startUs: Math.round(drop.us) };
    const want = m?.kind === "audio" ? "audio" : "video";
    if (drop.row && drop.row.track.kind === want) args.trackId = drop.row.track.id;
    st().apply([{ type: "add_clip", args }], "添加素材");
    burst(e.clientX, e.clientY, 12);
  };

  const sel = selection.length ? selection : [];
  const history = useCut((x) => x.history);
  const keys = useKeys();
  const shortcuts = useCut((x) => x.settings.shortcuts);
  const clipboard = useCut((x) => x.clipboard);
  const tasks = useCut((x) => x.tasks);
  const [moreOpen, setMoreOpen] = useState(false);
  const moreRef = useRef<HTMLButtonElement>(null);
  const mainTrack = project.tracks.find((t) => t.main);
  const shotBusy = Object.values(tasks).find((t) => t.projectId === project.id && t.capability === "scenes" && (t.status === "running" || t.status === "queued"));
  const [sceneId, setSceneId] = useState("");
  const sceneTask = tasks[sceneId];
  useEffect(() => {
    if (sceneTask?.status === "done") {
      if (sceneTask.result?.message) useCut.getState().toast(sceneTask.result.message, "info");
      setSceneId("");
    }
  }, [sceneTask]);
  const smartSplit = async (targets = sel) => {
    const all = new Set(project.tracks.flatMap((t) => t.clips.filter((c) => c.kind === "video" && c.mediaId).map((c) => c.id)));
    const picked = targets.filter((id) => all.has(id));
    const ids = picked.length ? picked : (mainTrack?.clips.filter((c) => c.kind === "video" && c.mediaId).map((c) => c.id) || []);
    if (!ids.length) {
      st().toast("先在时间线上放入视频，或选中要分割的片段", "info");
      return;
    }
    const task = await st().runAI("scenes", "scenes.local", { clipIds: ids });
    if (!task) return;
    setSceneId(task.id);
    st().toast(`正在分析 ${ids.length} 个片段的镜头变化…`, "info");
  };
  const run = (ops: ReturnType<typeof keyOps.split>, label: string) => ops.length && st().apply(ops, label);

  /** 右键点在选区里，菜单作用于选中的全部；点在选区外只作用于那一段 */
  const picked = menu ? (sel.includes(menu.clip.id) ? sel : [menu.clip.id]) : [];
  const freeze = (ids: string[], clicked?: string) => {
    const ops = freezeOps(project, ids, st().playheadUs, clicked);
    if (ops.length) void st().apply(ops, "定格");
    else st().toast("把播放头放到选中的视频或图片上，再定格", "info");
  };

  // ---------- 轨道换位 ----------
  const headTrack = headMenu ? project.tracks.find((t) => t.id === headMenu.id) : undefined;
  const mayMove = (t: Track | undefined): t is Track => {
    const s = st();
    if (!t || isTrans(t)) return false;
    const why = livePlan(s) ? "正在执行剪辑计划，按 Esc 停止后再换位" : t.main ? "主轨固定在画面轨道的最下面" : t.locked ? "轨道已锁定，先解锁再换位" : "";
    if (why) s.toast(why, "info");
    return !why;
  };
  const stepTrack = (id: string, dir: "up" | "down") => {
    const p = st().project!, t = p.tracks.find((x) => x.id === id);
    if (!mayMove(t)) return;
    if (!neighbour(p, t, dir)) return st().toast(dir === "up" ? "已经在最上面" : "已经在最下面", "info");
    void st().apply([{ type: "move_track", args: { trackId: id, direction: dir } }], dir === "up" ? "轨道上移" : "轨道下移");
  };
  /** 按住轨道头上下拖：靠近上下边缘时自动滚动，按 Esc 放弃 */
  const liftTrack = (e: React.PointerEvent, t: Track) => {
    if (e.button !== 0 || (e.target as HTMLElement).closest("button, input")) return;
    const el = scrollRef.current!, y0 = e.clientY;
    let y = y0, raf = 0, moving = false, to: TrackSlot | undefined;
    const locate = () => {
      const p = st().project!, list = peersOf(p, t), rowOf = new Map(layout(p).map((r) => [r.track.id, r]));
      const at = y - el.getBoundingClientRect().top + el.scrollTop;
      const edges = [...list.map((x) => rowOf.get(x.id)!.y), rowOf.get(list[list.length - 1].id)!.y + rowOf.get(list[list.length - 1].id)!.h];
      const slot = edges.reduce((best, v, i) => (Math.abs(v - at) < Math.abs(edges[best] - at) ? i : best), 0);
      const own = list.findIndex((x) => x.id === t.id);
      to = slot === own || slot === own + 1 ? undefined : slot < list.length ? { aboveTrackId: list[slot].id } : { belowTrackId: list[slot - 1].id };
      setLift({ id: t.id, y: edges[slot], to });
    };
    const tick = () => {
      raf = requestAnimationFrame(tick);
      const b = el.getBoundingClientRect(), over = y < b.top + RULER + 14 ? y - (b.top + RULER + 14) : y > b.bottom - 14 ? y - (b.bottom - 14) : 0;
      const old = el.scrollTop;
      if (over) el.scrollTop += Math.sign(over) * Math.min(10, Math.ceil(Math.abs(over) / 4));
      if (el.scrollTop !== old) locate();
    };
    const move = (ev: PointerEvent) => {
      y = ev.clientY;
      if (!moving) {
        if (Math.abs(y - y0) < 4) return;
        if (!mayMove(t)) return end();
        moving = true;
        tick();
      }
      locate();
    };
    const end = () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", end);
      window.removeEventListener("blur", end);
      window.removeEventListener("keydown", esc, true);
      setLift(null);
    };
    const up = () => {
      const slot = moving ? to : undefined;
      end();
      if (slot && mayMove(st().project?.tracks.find((x) => x.id === t.id))) void st().apply([{ type: "move_track", args: { trackId: t.id, ...slot } }], "轨道换位");
    };
    const esc = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape") return;
      ev.preventDefault();
      ev.stopPropagation();
      end();
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", end);
    window.addEventListener("blur", end);
    window.addEventListener("keydown", esc, true);
  };
  const labels = useMemo(() => trackLabels(displayed), [displayed]);

  const selClips = sel.length ? displayed.tracks.flatMap((t) => t.clips).filter((c) => sel.includes(c.id)) : [];
  const lonePiece = !selClips.length && sel.length === 1 ? findClip(displayed, sel[0])?.clip : undefined;
  const transBatch = sel.length > 1 && sel.every(id => id.startsWith("tr:"));
  const selInfo = transBatch ? `已选 ${sel.length} 个转场` : lonePiece ? `选中${lonePiece.kind === "transition" ? "转场" : "特效"} · ${(lonePiece.durationUs / US).toFixed(1)} 秒` : selClips.length ? `选中 ${selClips.length} 个片段 · ${(selClips.reduce((n, c) => n + c.durationUs, 0) / US).toFixed(1)} 秒` : "";

  const now = TOOLS.find((t) => t.id === tool)!;
  const lone = marks?.inUs !== undefined && marks.outUs !== undefined ? "区域已落空" : marks?.inUs !== undefined ? `入点 ${stamp(marks.inUs)}` : `出点 ${stamp(marks?.outUs ?? 0)}`;

  return (
    <div className={insideNow ? "timeline is-inside" : "timeline"}>
      <Crumbs />
      <div className="tl-tools" role="toolbar" aria-label="时间线工具">
        <PaneGrip id="tl" />
        <div className="tl-sel">
          <button type="button" ref={toolsRef} className="on" data-tool={tool} title={keys.tip(`${now.name}：${now.hint}`, now.key)} aria-label={`鼠标工具：${now.name}`} aria-haspopup="menu" aria-expanded={toolsOpen} onClick={() => setToolsOpen(!toolsOpen)}>{now.icon}<ChevronDown className="tl-caret" /></button>
          <Popover open={toolsOpen} onClose={() => setToolsOpen(false)} anchor={toolsRef} placement="bottom-start" className="menu tl-toolmenu">
            <MenuKeys label="鼠标工具" onPick={() => setToolsOpen(false)}>
              {TOOLS.map((t) => (
                <button role="menuitemradio" key={t.id} aria-checked={t.id === tool} title={t.hint} onClick={() => st().setTool(t.id)}>{t.icon} {t.name}{t.id === tool && <Check className="tl-now" />}<Key id={t.key} /></button>
              ))}
            </MenuKeys>
          </Popover>
        </div>
        <button type="button" className="tl-i" disabled={!history.canUndo} title={keys.tip(`撤销 ${history.undoLabel || ""}`, "undo")} aria-label="撤销" onClick={() => st().undo()}><Undo2 /></button>
        <button type="button" className="tl-i" disabled={!history.canRedo} title={keys.tip(`重做 ${history.redoLabel || ""}`, "redo")} aria-label="重做" onClick={() => st().redo()}><Redo2 /></button>
        <button type="button" data-cut-entry="timeline.split" title={keys.tip("在播放头处切开", "split")} onClick={() => run(keyOps.split(project, sel, st().playheadUs), "分割")}>分割</button>
        <button type="button" disabled={!sel.length} title={keys.tip("删除选中片段", "delete")} onClick={() => { st().apply([{ type: "delete_clips", args: { clipIds: sel } }], "删除"); st().select([]); }}>删除</button>
        <button type="button" data-cut-entry="timeline.scenes" title={scenesReady?"在镜头变化的那一帧切开（选中的视频，没选就是主轨全部），未锁定的对白和原声一起切":"本机镜头分割暂不可用"} disabled={!scenesReady||!!shotBusy} onClick={() => void smartSplit()}>{shotBusy ? `分析中 ${Math.round((shotBusy.progress || 0) * 100)}%` : "智能分割"}</button>
        <VoiceSplit />
        <div className="tl-more">
          <button type="button" ref={moreRef} className="tl-i" title="更多" aria-label="更多时间线操作" aria-expanded={moreOpen} onClick={() => setMoreOpen(!moreOpen)}><Ellipsis /></button>
          <Popover open={moreOpen} onClose={() => setMoreOpen(false)} anchor={moreRef} placement="top" className="menu tl-menu">
            <MenuKeys label="更多时间线操作" onPick={() => setMoreOpen(false)}>
              <button role="menuitem" onClick={() => run(keyOps.trimTo(project, sel, st().playheadUs, "left"), "向左裁剪")}><i className="tl-br">[</i> 裁掉播放头左边<Key id="trim.left" /></button>
              <button role="menuitem" onClick={() => run(keyOps.trimTo(project, sel, st().playheadUs, "right"), "向右裁剪")}><i className="tl-br">]</i> 裁掉播放头右边<Key id="trim.right" /></button>
              <hr />
              <button role="menuitem" disabled={!sel.length} onClick={() => st().apply(duplicateOps(project, sel), "复制")}><CopyPlus /> 复制一份放在后面<Key id="duplicate" /></button>
              <button role="menuitem" disabled={!sel.length} onClick={() => st().copyClips(sel)}><Copy /> 复制<Key id="copy" /></button>
              <button role="menuitem" disabled={!clipboard.length} onClick={() => st().pasteClips()}><ClipboardPaste /> 粘贴到播放头<Key id="paste" /></button>
              <button role="menuitem" disabled={!sel.length} onClick={() => freeze(sel)}><Snowflake /> 定格</button>
              <button role="menuitem" disabled={!sel.length} onClick={() => run(reverseOps(project, sel), "倒放")}><Rewind /> 倒放</button>
              <button role="menuitem" disabled={!sel.length} onClick={() => void makeCompound(sel)}><Combine /> 新建复合片段<Key id="compound.new" /></button>
              <hr />
              <button role="menuitem" data-cut-entry="timeline.detach" disabled={!sel.length} onClick={() => detach({ clipIds: sel })}><AudioLines /> 分离选中片段的原声</button>
              <button role="menuitem" data-cut-entry="timeline.detach-all" disabled={!mainTrack?.clips.length} onClick={() => mainTrack && detach({ trackId: mainTrack.id })}><AudioLines /> 分离全部原声（主轨）</button>
              <hr />
              <button role="menuitem" onClick={() => markIn()}><ArrowRightToLine /> 播放头处设为入点<Key id="region.in" /></button>
              <button role="menuitem" onClick={() => markOut()}><ArrowLeftToLine /> 播放头处设为出点<Key id="region.out" /></button>
              <button role="menuitem" disabled={!sel.length} onClick={() => regionFrom(sel)}><SquareDashed /> 选中的片段设为区域<Key id="region.clip" /></button>
              <button role="menuitem" disabled={!zone} onClick={openExport}><ExportIcon /> 导出选定区域</button>
              <button role="menuitem" disabled={!marked} onClick={clearRegion}><X /> 取消选定区域<Key id="region.clear" /></button>
              <hr />
              {([["video", "画中画轨"], ["text", "文字轨"], ["sticker", "贴纸轨"], ["effect", "特效轨"], ["audio", "音频轨"]] as const).map(([k, n]) => (
                <button role="menuitem" key={k} onClick={() => st().apply([{ type: "add_track", args: { kind: k } }], `新建${n}`)}><Layers /> 新建{n}</button>
              ))}
            </MenuKeys>
          </Popover>
        </div>
        <span className="tl-gap" />
        {working && !cardShown && ( // 计划面板开着时那边有进度和按钮，这里不重复
          <span className="tl-run" role="status">
            <span className="num">{working.status === "paused" ? "已暂停" : "正在执行"} · 第 {Math.min(working.steps.length, working.steps.filter((s) => s.status === "done").length + 1)} 步，共 {working.steps.length} 步</span>
            <button type="button" className="btn" onClick={() => st().planAction(working.id, working.status === "paused" ? "resume" : "pause")}>{working.status === "paused" ? "继续" : "暂停"}</button>
            <button type="button" className="btn" title="没做完的全部撤回" onClick={() => st().planAction(working.id, "stop")}>停止</button>
          </span>
        )}
        {marked && (
          <span className={zone ? "tl-zone" : "tl-zone lone"} role="group" aria-label="选定区域">
            <span title={zone ? `选定区域 ${stamp(zone.startUs)}–${stamp(zone.endUs)}` : marks?.inUs !== undefined ? "再设一个出点，才成为一段区域" : "再设一个入点，才成为一段区域"}>{zone ? `区域 ${stamp(zone.endUs - zone.startUs)}` : lone}</span>
            {zone && <button type="button" data-cut-entry="timeline.region" title="只导出这一段" onClick={openExport}>导出</button>}
            <button type="button" className="tl-zone-x" title={keys.tip("取消选定区域", "region.clear")} aria-label="取消选定区域" onClick={clearRegion}><X /></button>
          </span>
        )}
        {selInfo && <span className="tl-selinfo" role="status">{selInfo}</span>}
        <button type="button" className={magnet ? "tl-t on" : "tl-t"} aria-pressed={magnet} title={`吸附：${magnet ? "开" : "关"}。拖动时对齐片段边缘、镜头切点和播放头`} onClick={() => setMagnet(!magnet)}>吸附</button>
        {mainTrack && (
          <button type="button" className={mainTrack.free ? "tl-t" : "tl-t on"} aria-pressed={!mainTrack.free}
            disabled={mainTrack.locked || !!working}
            title={mainTrack.locked ? "请先解锁主轨" : mainTrack.free ? "打开主轨联动，自动合拢片段间隙" : "关闭联动，保留当前位置"}
            onClick={async () => {
              const on = !!mainTrack.free, clips = mainTrack.clips;
              const gaps = clips.filter((c, i) => c.startUs > (i ? clips[i-1].startUs + clips[i-1].durationUs : 0)).length;
              if (on && gaps && !(await ask({ title: "打开主轨联动？", body: `将合拢 ${gaps} 处空隙，对应的原声和字幕会跟随画面。独立配乐保持原位。可以整步撤销。`, ok: "打开并合拢" }))) return;
              if (st().project?.id !== project.id || st().project?.rev !== project.rev || livePlan(st())) return;
              await st().apply([{ type: "set_track", args: { trackId: mainTrack.id, linkage: on } }], on ? "打开主轨联动" : "关闭主轨联动");
            }}>{mainTrack.free ? "联动已关" : "联动已开"}</button>
        )}
        <button type="button" className={follow ? "tl-t on" : "tl-t"} aria-pressed={follow} title={`跟随执行：${follow ? "开" : "关"}。执行计划时时间线跟着正在改的位置滚动`} onClick={() => void st().saveSettings({ followOff: follow })}>跟随执行</button>
        <ShortcutsButton />
      </div>
      <div className="tl-main">
        {/* 用 Tab 移到看不见的轨道头时，浏览器会单独滚这一栏：把滚动量转给时间线，两边不错开 */}
        <div className="tl-heads" onScroll={(e) => { const d = e.currentTarget.scrollTop; if (!d) return; e.currentTarget.scrollTop = 0; scrollRef.current!.scrollTop += d; }}>
          {rows.map((r) => (
            <TrackHead key={r.track.id} row={r} hush={hushedBy(displayed, r.track)} media={displayed.media} sounding={r.track.kind === "video" && r.track.clips.some((c) => hasSound(displayed, c))} label={labels.get(r.track.id)} top={r.y - view.st} lifted={lift?.id === r.track.id}
              onLift={(e) => liftTrack(e, r.track)} onStep={(dir) => stepTrack(r.track.id, dir)} onMenu={(x, y) => { setMenu(null); setHeadMenu({ x, y, id: r.track.id }); }} />
          ))}
          {queued.map((w, i) => {
            const lane = laneOfKind(w.kind)!;
            return <div key={w.job.jobId + w.kind} className="tl-head lane snd-wait" data-lane={lane} style={{ top: rowsEnd + i * WAIT_H - view.st, height: WAIT_H, "--lane": `var(--hh-lane-${lane})` } as React.CSSProperties}><b><LaneIcon lane={lane} kind={w.kind} />{KIND_NAMES[w.kind]}</b></div>;
          })}
        </div>
        <SoundCorner project={displayed} />
        {lift && <div className={`tl-insert${lift.to ? "" : " same"}`} style={{ top: Math.max(RULER, lift.y - view.st) - 1 }} />}
        <div
          className="tl-scroll"
          ref={scrollRef}
          onScroll={(e) => {
            const el = e.currentTarget;
            setView((v) => ({ ...v, sl: el.scrollLeft, st: el.scrollTop }));
          }}
          onDragOver={onDragOver}
          onDragLeave={() => { dropRef.current = null; dirty.current = true; }}
          onDrop={onDrop}
        >
          <div style={{ width: contentW, height: contentH, position: "absolute", left: 0, top: 0, pointerEvents: "none" }} />
          <canvas
            ref={canvasRef}
            title={`拖动播放线或中键定位，靠边自动滚动。${wheelText(shortcuts)}缩放，横滑${wheelMod(shortcuts) === "Shift" ? "" : "或 Shift+滚轮"}跟随，空白处拖动框选。按住 Shift 在标尺上拖，选出一段区域。`}
            style={{ width: view.w, height: view.h }}
            onPointerDown={onDown}
            onPointerMove={onMove}
            onPointerCancel={() => { if (!cancelDrag()) dragRef.current = null; dirty.current = true; }}
            onPointerLeave={() => { if (aim.current) { aim.current = null; dirty.current = true; } }}
            onPointerUp={onUp}
            onDoubleClick={(e) => { // 复合片段：进到里面；双击横线回到 0 分贝，双击圆点取消淡入、淡出
              const { x, y } = local(e), h = y >= RULER && tool === "select" ? hit(x, y) : undefined, part = h && soundPart(h, x, y);
              if (h?.clip && isCompound(h.clip) && (!part || part === "vol")) return enterCompound(h.clip.id);
              if (!part || livePlan(st())) return;
              const ops = resetOps(soundsOf(st().project!, st().selection), part);
              if (ops.length) void st().apply(ops, part === "vol" ? "音量还原" : part === "in" ? "取消淡入" : "取消淡出");
            }}
            onContextMenu={(e) => {
              e.preventDefault();
              const { x, y } = local(e);
              if (y < RULER) {
                setMenu(null);
                setHeadMenu(null);
                return setRulerMenu({ x: e.clientX, y: e.clientY, at: usOf(x) });
              }
              const h = hit(x, y);
              if ("piece" in h && h.piece) {
                if (h.piece.kind !== "transition" || !st().selection.includes(h.piece.id)) st().select([h.piece.id]);
                setHeadMenu(null);
                setMenu({ x: e.clientX, y: e.clientY, clip: h.piece });
              } else if ("clip" in h && h.clip) {
                if (!st().selection.includes(h.clip.id)) st().select([h.clip.id]);
                setHeadMenu(null);
                setMenu({ x: e.clientX, y: e.clientY, clip: h.clip });
              } else { // 轨道空白处：和标尺一样，管选定区域
                setMenu(null);
                setHeadMenu(null);
                setRulerMenu({ x: e.clientX, y: e.clientY, at: usOf(x) });
              }
            }}
          />
        </div>
        {!insideNow && <RulerHandles p={project} left={HEAD_W} xOf={xOf} ppx={ppx} />}
        {preview?.marks?.length ? (
          <div className="tl-marks" style={{ left: HEAD_W }}>
            {preview.marks.map((m, i) => {
              const r = rows.find((x) => x.track.id === m.trackId);
              const last = rows.at(-1);
              const top = r ? r.y : (last ? last.y + last.h : 0) + 4;
              const h = r ? r.h : 26;
              const x = xOf(m.startUs);
              const w = Math.max(6, xOf(m.endUs) - x);
              return (
                <div key={i} className={`pm ${m.kind}${r ? "" : " ghost"}`} style={{ left: x, top: top - view.st + 1, width: w, height: h - 2 }}>
                  {m.kind !== "shift" && <span>{{ change: "改", add: "新增", delete: "删除", shift: "" }[m.kind]}{m.label ? ` · ${m.label}` : ""}</span>}
                </div>
              );
            })}
          </div>
        ) : null}
        {batch && (
          <div data-mcp-preview={batch.index} style={{position:"absolute", inset:0, zIndex:4, border:"1px dashed var(--hh-info)", pointerEvents:"none"}}>
          </div>
        )}
        <EchoNotice />
        <CaptionNotice />
        <SoloNotice project={project} />
        <div className="tl-zoom" role="group" aria-label="缩放">
          <button type="button" title={keys.tip("缩小", "zoom.out")} aria-label="缩小" onClick={() => st().setZoom(pxPerSec / 1.25)}><Minus /></button>
          <input type="range" aria-label="时间线缩放" min={Math.log(least)} max={Math.log(MAX_ZOOM)} step="any" value={Math.log(pxPerSec)}
            style={{ "--v": `${((Math.log(Math.max(least, pxPerSec)) - Math.log(least)) / (Math.log(MAX_ZOOM) - Math.log(least))) * 100}%` } as React.CSSProperties} onChange={(e) => st().setZoom(Math.exp(Number(e.target.value)))} />
          <button type="button" title={keys.tip("放大", "zoom.in")} aria-label="放大" onClick={() => st().setZoom(pxPerSec * 1.25)}><Plus /></button>
        </div>
      </div>
      {menu?.clip.host && (
        <ContextMenu key={`${menu.x},${menu.y},${menu.clip.id}`} x={menu.x} y={menu.y} label={menu.clip.kind === "transition" ? "转场操作" : "特效操作"} onClose={() => setMenu(null)}>
          {menu.clip.kind === "effect" && <>
            <button role="menuitem" onClick={() => void st().apply([{ type: "detach_effect", args: { clipId: menu.clip.id } }], "拆回特效轨", (r) => r[0]?.clipIds && st().select(r[0].clipIds))}><SquareSplitVertical /> 拆回特效轨</button>
            <button role="menuitem" onClick={() => st().copyClips([menu.clip.id])}><Copy /> 复制<Key id="copy" /></button>
          </>}
          <button role="menuitem" className="danger" onClick={() => { void st().apply([{ type: "delete_clips", args: { clipIds: transBatch && menu.clip.kind === "transition" ? sel : [menu.clip.id] } }], menu.clip.kind === "transition" ? "删除转场" : "删除特效"); st().select([]); }}><Trash2 /> {transBatch && menu.clip.kind === "transition" ? `删除 ${sel.length} 个转场` : "删除"}<Key id="delete" /></button>
        </ContextMenu>
      )}
      {menu && !menu.clip.host && (
        <ContextMenu key={`${menu.x},${menu.y},${menu.clip.id}`} x={menu.x} y={menu.y} label="片段操作" onClose={() => setMenu(null)}>
          <button role="menuitem" data-cut-entry="timeline.menu.split" onClick={() => { run(keyOps.split(project, picked, st().playheadUs), "分割"); }}><Scissors /> 分割<Key id="split" /></button>
          <button role="menuitem" onClick={() => { st().copyClips(st().selection); }}><Copy /> 复制<Key id="copy" /></button>
          <button role="menuitem" disabled={!clipboard.length} onClick={() => { st().pasteClips(); }}><ClipboardPaste /> 粘贴到播放头<Key id="paste" /></button>
          <button role="menuitem" onClick={() => { st().apply(duplicateOps(project, picked), "复制"); }}><CopyPlus /> 复制一份<Key id="duplicate" /></button>
          {menu.clip.kind !== "audio" && (
            <button role="menuitem" onClick={() => { st().apply([{ type: "move_clip", args: { clipIds: picked.filter((id) => project.tracks.some((t) => t.kind !== "audio" && t.clips.some((c) => c.id === id))), newTrack: true, removeEmptyTrack: true } }], "移到画中画轨"); }}><Layers /> {menu.clip.kind === "video" || menu.clip.kind === "image" || menu.clip.kind === "solid" ? "移到新画中画轨" : "移到新轨道"}</button>
          )}
          {muteOps(project, picked).length > 0 && <button role="menuitem" data-cut-entry="timeline.menu.mute" onClick={() => { const m = muteOps(project, picked); void st().apply(m, mutesAny(m) ? "静音" : "打开声音"); }}>{mutesAny(muteOps(project, picked)) ? <><VolumeX /> 静音</> : <><Volume2 /> 打开声音</>}</button>}
          {menu.clip.kind === "video" && (picked.length > 1 || project.media.some((m) => m.id === menu.clip.mediaId && m.hasAudio)) && <button role="menuitem" data-cut-entry="timeline.menu.detach" onClick={() => detach({ clipIds: picked })}><AudioLines /> 分离原声{picked.length > 1 ? `（选中的 ${picked.length} 段）` : ""}</button>}
          {menu.clip.kind === "video" && <button role="menuitem" data-cut-entry="timeline.menu.detach-all" onClick={() => { const t = project.tracks.find((t) => t.clips.some((c) => c.id === menu.clip.id)); if (t) detach({ trackId: t.id }); }}><AudioLines /> 分离全部原声（整条轨道）</button>}
          {!insideNow && ["video", "image", "compound", "freeze"].includes(menu.clip.kind) && project.tracks.some((t) => t.kind === "video" && t.clips.some((c) => c.id === menu.clip.id)) && <button role="menuitem" data-cut-entry="timeline.menu.sound" title="看着这一段画面生成音效、拟音、音乐、人声、环境声" onClick={() => openSound("design", menu.clip.id)}><Sparkles /> 生成声音</button>}
          {menu.clip.kind === "video" && <button role="menuitem" disabled={!scenesReady||!!shotBusy} data-cut-entry="timeline.menu.scenes" onClick={() => { void smartSplit(picked); }}><ScanLine /> 智能镜头分割</button>}
          <button role="menuitem" data-cut-entry="timeline.menu.compound" onClick={() => void makeCompound(picked)}><Combine /> 新建复合片段<Key id="compound.new" /></button>
          {isCompound(menu.clip) && <button role="menuitem" onClick={() => enterCompound(menu.clip.id)}><LogIn /> 打开复合片段<Key id="compound.enter" /></button>}
          {isCompound(menu.clip) && <button role="menuitem" onClick={() => void openUp(picked)}><Ungroup /> 解除复合片段<Key id="compound.dissolve" /></button>}
          {(menu.clip.mediaId || isCompound(menu.clip)) && <button role="menuitem" onClick={() => freeze(picked, menu.clip.id)}><Snowflake /> 定格</button>}
          {menu.clip.kind !== "effect" && <button role="menuitem" data-cut-entry="timeline.menu.preset" onClick={() => savePresetFrom(menu.clip.id)}><BookmarkPlus /> 存为预设</button>}
          {isCaptionClip(project, menu.clip.id) && <CaptionMenu id={menu.clip.id} />}
          <button role="menuitem" onClick={() => regionFrom(picked)}><SquareDashed /> 设为选定区域<Key id="region.clip" /></button>
          <button role="menuitem" data-cut-entry="timeline.menu.region" onClick={() => exportRegionOf(picked)}><ExportIcon /> 导出所选片段的范围</button>
          <button role="menuitem" className="danger" onClick={() => { st().apply([{ type: "delete_clips", args: { clipIds: st().selection } }], "删除"); st().select([]); }}><Trash2 /> 删除<Key id="delete" /></button>
        </ContextMenu>
      )}
      {rulerMenu && (
        <ContextMenu key={`${rulerMenu.x},${rulerMenu.y}`} x={rulerMenu.x} y={rulerMenu.y} label="选定区域" onClose={() => setRulerMenu(null)}>
          <button role="menuitem" onClick={() => markIn(rulerMenu.at)}><ArrowRightToLine /> 入点设在这里</button>
          <button role="menuitem" onClick={() => markOut(rulerMenu.at)}><ArrowLeftToLine /> 出点设在这里</button>
          <hr />
          <button role="menuitem" disabled={!zone} onClick={openExport}><ExportIcon /> 导出选定区域</button>
          <button role="menuitem" disabled={!marked} onClick={clearRegion}><X /> 取消选定区域<Key id="region.clear" /></button>
        </ContextMenu>
      )}
      {headMenu && headTrack && (
        <ContextMenu key={`${headMenu.x},${headMenu.y},${headMenu.id}`} x={headMenu.x} y={headMenu.y} label={`轨道操作 ${headTrack.name}`} onClose={() => setHeadMenu(null)}>
          {(["up", "down"] as const).map((dir) => (
            <button role="menuitem" key={dir} disabled={headTrack.locked || !neighbour(project, headTrack, dir)}
              title={headTrack.main ? "主轨固定在画面轨道的最下面" : headTrack.locked ? "解锁后才能换位" : undefined} onClick={() => stepTrack(headTrack.id, dir)}>
              {dir === "up" ? <ArrowUp /> : <ArrowDown />} {dir === "up" ? "上移" : "下移"}<Key id={dir === "up" ? "track.up" : "track.down"} />
            </button>
          ))}
          <hr />
          <button role="menuitem" onClick={() => void st().apply([{ type: "set_track", args: { trackId: headTrack.id, locked: !headTrack.locked } }], headTrack.locked ? "解锁轨道" : "锁定轨道")}>{headTrack.locked ? <Unlock /> : <Lock />} {headTrack.locked ? "解锁" : "锁定"}</button>
          {!headTrack.main && <button role="menuitem" className="danger" disabled={headTrack.locked} onClick={() => void removeTrack(headTrack)}><Trash2 /> 删除轨道</button>}
        </ContextMenu>
      )}
    </div>
  );
}

/** 整轨音量（分贝）：点数字直接改，回车或移开保存，Esc 放弃 */
function TrackVolume({ db, name, locked, save }: { db: number; name: string; locked: boolean; save: (v: number) => void }) {
  const [text, setText] = useState<string>();
  const done = () => {
    const v = Math.round(Math.min(12, Math.max(-60, Number(text))) * 10) / 10;
    if (text?.trim() && Number.isFinite(v) && v !== db) save(v);
    setText(undefined);
  };
  return <input className={`tl-db num${db ? " on" : ""}`} inputMode="decimal" aria-label={`整轨音量 ${name}，分贝`} title="整轨音量（分贝），-60 到 12" disabled={locked}
    value={text ?? db.toFixed(1)} onFocus={(e) => { setText(db.toFixed(1)); e.currentTarget.select(); }} onChange={(e) => setText(e.target.value)} onBlur={done}
    onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { setText(db.toFixed(1)); requestAnimationFrame(() => (document.activeElement as HTMLElement | null)?.blur()); } }} />;
}

async function removeTrack(t: Track) {
  const before = useCut.getState().project;
  if (!before || !(await ask({ title: "删除轨道「" + t.name + "」？", body: "将移除轨道及其中 " + t.clips.length + " 个片段，保留源文件。可撤销。", ok: "删除轨道", danger: true }))) return;
  const state = useCut.getState();
  if (before.id !== state.project?.id || before.rev !== state.project.rev) return state.toast("工程已变化，请重新确认", "info");
  if (await state.apply([{ type: "delete_track", args: { trackId: t.id } }], "删除轨道")) {
    const removed = new Set(t.clips.map((c) => c.id));
    state.select(useCut.getState().selection.filter((id) => !removed.has(id)));
  }
}

interface HeadProps { row: Row; /** 正在只听哪几条，把这条压住了 */ hush: string; media: Media[]; /** 画面轨上有带声音的视频 */ sounding: boolean; top: number; label?: string; lifted: boolean; onLift: (e: React.PointerEvent) => void; onStep: (dir: "up" | "down") => void; onMenu: (x: number, y: number) => void }
function TrackHead({ row, hush: by, media, sounding, top, label, lifted, onLift, onStep, onMenu }: HeadProps) {
  const apply = useCut((s) => s.apply);
  const t = row.track;
  const set = (k: string, v: boolean | number, label: string) => apply([{ type: "set_track", args: { trackId: t.id, [k]: v } }], label);
  if (isTrans(t)) {
    return <div className="tl-head lane" data-lane="transition" style={{ top, height: row.h, "--lane": "var(--hh-lane-transition)" } as React.CSSProperties}><b><LaneIcon lane="transition" />转场</b>
      <button type="button" className="tl-all-transitions" title="全选这一行的转场。也可以框选、Ctrl 多选或 Shift 连选" disabled={t.locked}
        aria-label={`全选本行 ${t.clips.length} 个转场`} onClick={() => {
          const s = useCut.getState();
          s.setPlaying(false); s.select(t.clips.map(c => c.id)); s.setLeftTab("transition");
        }}>全选 {t.clips.length}</button></div>;
  }
  const lane = laneOfTrack(t, media);
  const audio = t.kind === "audio", hush = (audio || sounding) && !t.muted ? by : ""; // 没有声音的画面轨、自己静音的不用说
  const Btn = ({ on, label, act, children, rare, mute, solo }: { on: boolean; label: string; act: (e: React.MouseEvent) => void; children: React.ReactNode; rare?: boolean; mute?: boolean; solo?: boolean }) =>
    <button type="button" className={`${on ? "on" : ""}${rare ? " rare" : ""}${mute ? " mute" : ""}${solo ? " solo" : ""}`} aria-pressed={on} title={label} aria-label={`${label} ${t.name}`} onClick={act}>{children}</button>;
  return (
    <div className={`tl-head${audio ? " snd" : ""}${isKind(t.soundKind) ? " named" : ""}${t.main || t.locked ? " fixed" : ""}${lifted ? " lifted" : ""}${t.hidden || (t.muted && t.kind === "audio") ? " dim" : ""}${t.muted ? " muted" : ""}${hush ? " hush" : ""}${audio && t.solo ? " soloed" : ""}`} title={hush ? `正在只听 ${hush}，这条没有声音` : undefined} data-lane={lane} style={{ top, height: row.h, "--lane": `var(--hh-lane-${lane})` } as React.CSSProperties} tabIndex={0} role="group" aria-label={`轨道头 ${t.name}`}
      onPointerDown={onLift}
      onContextMenu={(e) => {
        e.preventDefault();
        const b = e.currentTarget.getBoundingClientRect(), key = e.button !== 2; // 菜单键、Shift+F10 打开时没有鼠标位置
        onMenu(key ? b.left + 20 : e.clientX, key ? b.top + b.height / 2 : e.clientY);
      }}
      onKeyDown={(e) => {
        const act = keyAction(e.nativeEvent);
        if (act !== "track.up" && act !== "track.down") return;
        e.preventDefault();
        e.stopPropagation();
        onStep(act === "track.up" ? "up" : "down");
      }}>
      <b title={hush ? `正在只听 ${hush}，这条没有声音` : LANE_NAMES[lane] + " · " + (t.main ? `${t.name}（固定在画面轨道的最下面）` : t.locked ? `${t.name}（已锁定）` : `${t.name}：按住上下拖动换位，右键有更多操作`)}><LaneIcon lane={lane} kind={t.soundKind} />{label || t.name}</b>
      {audio
        ? <Btn mute on={!!t.muted} label={t.muted ? "取消静音" : "静音"} act={() => set("muted", !t.muted, "静音轨道")}>{t.muted ? <VolumeX /> : <Volume2 />}</Btn>
        : <Btn on={!!t.hidden} label={t.hidden ? "显示" : "隐藏"} act={() => set("hidden", !t.hidden, "隐藏轨道")}>{t.hidden ? <EyeOff /> : <Eye />}</Btn>}
      <Btn on={!!t.locked} label={t.locked ? "解锁" : "锁定"} act={() => set("locked", !t.locked, "锁定轨道")}>{t.locked ? <Lock /> : <Unlock />}</Btn>
      {t.kind === "video" && <Btn mute rare={!sounding} on={!!t.muted} label={t.muted ? "取消静音" : "静音（视频自带的声音）"} act={() => set("muted", !t.muted, "静音轨道")}>{t.muted ? <VolumeX /> : <Volume2 />}</Btn>}
      {audio && <TrackVolume db={t.volumeDb || 0} name={t.name} locked={!!t.locked} save={(v) => set("volumeDb", v, "整轨音量")} />}
      {audio && <Btn rare on={!!t.solo} solo label={t.solo ? (soloTracks(useCut.getState().project).length > 1 ? "正在一起听的一条。再点：改成只听这一条（按住 Ctrl 点：只去掉这一条）" : "正在只听这一条，再点取消") : "只听这一条（按住 Ctrl 点可以同时听几条）"} act={(e) => void hearOnly(t, e.ctrlKey || e.metaKey)}><Headphones /></Btn>}
      {hush && <span className="hush-why">没声，只听 {hush}</span>}
      {!t.main && <button type="button" className="rare" aria-label={`删除轨道 ${t.name}`} title={t.locked?"解锁后删除轨道":"删除轨道"} disabled={t.locked} onClick={() => void removeTrack(t)}><Trash2 /></button>}
    </div>
  );
}

// ---------- 片段绘制 ----------
/** 转场再短也画这么宽，看得见、点得到 */
const TRANS_MIN = 16;

/** 小标签：深底白字，不超出画布右边 */
/** 几段一起拖的影子：目标轨道提亮，每一段画在真正会落下的地方；要新建轨道时在插入处画出来 */
function drawGroup(ctx: CanvasRenderingContext2D, p: Project, rows: Row[], plan: GroupPlan, drag: Extract<Drag, { kind: "move" }>, X: (us: number) => number, ppx: number, v: { W: number; H: number; st: number }) {
  if (!plan.put.size) return;
  const P = pal(), at = new Map(rows.map((r) => [r.track.id, r])), fresh: Row[] = [], home = drag.track;
  for (let from = 0; from < plan.fresh.length; from += plan.fresh.filter((f) => f.at === plan.fresh[from].at).length) {
    const slot = plan.fresh[from].at, count = plan.fresh.filter((f) => f.at === slot).length, next = p.tracks[slot], last = rows[rows.length - 1];
    // 画面轨上面可能还有一行转场，新轨道在它上面
    const i = next ? rows.findIndex((r) => r.track.id === next.id) : -1, line = i < 0 ? last.y + last.h : i > 0 && isTrans(rows[i - 1].track) ? rows[i - 1].y : rows[i].y;
    // 全是新轨道就骑在插入线上；还有几段要落在旁边的已有轨道上时，画在线的外侧，不压住它们
    const mixed = [...plan.put.values()].some((x) => x.trackId), down = mixed && home.kind === "audio", room = line - v.st - RULER - 2;
    const gh = mixed && !down ? Math.max(20, Math.min(44, room / count)) : 44;
    const top = Math.max(v.st + RULER + 2, fresh.length ? fresh[fresh.length - 1].y + fresh[fresh.length - 1].h : 0, Math.min(v.st + v.H - count * gh - 2, down ? line : line - (count * gh) / (mixed ? 1 : 2)));
    for (let n = 0; n < count; n++) fresh.push({ track: { ...home, id: "", main: false, hidden: false, muted: false, clips: [] }, y: top + n * gh, h: gh });
    ctx.fillStyle = P.bg;
    ctx.fillRect(0, top, v.W, count * gh);
    // 顶上没有地方画新轨道：下面那条目标轨让出一截，两层分开看得清
    const low = top + count * gh;
    if (mixed && !down && low > line) for (const [id, r] of at) if (r.y < low && r.y >= line) {
      at.set(id, { ...r, y: low, h: Math.max(18, r.y + r.h - low) });
      ctx.fillRect(0, low, v.W, Math.max(18, r.y + r.h - low));
    }
  }
  for (const r of new Set([...plan.put.values()].map((x) => (x.trackId ? at.get(x.trackId)! : fresh[x.fresh!])))) {
    ctx.fillStyle = alpha(P.info, 0.14);
    ctx.fillRect(0, r.y, v.W, r.h);
    ctx.fillStyle = P.info;
    ctx.fillRect(0, r.y, v.W, 1);
    ctx.fillRect(0, r.y + r.h - 1, v.W, 1);
  }
  ctx.save();
  ctx.globalAlpha = 0.85;
  for (const t of p.tracks) for (const c of t.clips) {
    const to = plan.put.get(c.id);
    if (to) drawClip(ctx, p, c, to.trackId ? at.get(to.trackId)! : fresh[to.fresh!], X(to.startUs), Math.max(2, c.durationUs * ppx), true);
  }
  ctx.restore();
  if (fresh.length) pill(ctx, `＋ 新建${{ video: "画中画", audio: "音频", text: "文本", sticker: "贴纸", effect: "特效" }[home.kind as string] || ""}轨${fresh.length > 1 ? ` ${fresh.length} 条` : ""}`, 6, fresh[0].y + 3, P);
}

/** 几段一起拖时鼠标旁边的一句话 */
function groupSay(p: Project, plan: GroupPlan, d: Extract<Drag, { kind: "move" }>) {
  if (plan.why) return plan.why;
  const names = trackLabels(p), n = d.group?.ids.size ?? 1, s = Math.abs(plan.deltaUs / US);
  const time = s < 0.005 ? "时间不变" : `${plan.deltaUs > 0 ? "右移" : "左移"} ${s.toFixed(2)} 秒`;
  if (!plan.put.size) return `${n} 段 · ${time}`;
  const stay = n - plan.put.size, full = plan.moved && d.to && "trackId" in d.to ? `${names.get(d.to.trackId)} ${plan.moved === "role" ? "用途不同" : "放不下"}，` : "";
  const many = plan.trackId && new Set([...plan.put.values()].map((x) => x.trackId ?? x.fresh)).size > 1;
  const up = p.tracks.findIndex((t) => t.id === plan.trackId) < p.tracks.findIndex((t) => t.id === d.track.id);
  const to = many ? `整体${up ? "上" : "下"}移` : plan.trackId ? `${full ? "改放" : "移到"} ${names.get(plan.trackId)}` : full ? "放进新轨道" : "移到新轨道";
  return `${plan.put.size} 段${full || many ? " · " : ""}${full}${to}${stay ? `，${stay} 段留在原轨` : ""} · ${time}`;
}

function pill(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, P: Palette) {
  ctx.save();
  ctx.font = '600 11px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  const w = ctx.measureText(text).width + 14, room = ctx.canvas.width / (ctx.getTransform().a || 1);
  x = Math.max(4, Math.min(x, room - w - 4));
  ctx.fillStyle = P.info;
  rr(ctx, x, y, w, 18, 5);
  ctx.fill();
  ctx.fillStyle = "#0d0d0d";
  ctx.textBaseline = "middle";
  ctx.fillText(text, x + 7, y + 9.5);
  ctx.restore();
}

/** 画面片段底部的特效条。x、w 是片段画在哪里 */
function drawFxBars(ctx: CanvasRenderingContext2D, c: Clip, r: Row, x: number, w: number, ppx: number, sel: Set<string>, drag: Drag | null) {
  if (w < 16) return;
  const P = pal(), top = r.y + 3, { bars, more } = fxBars(c, r.h - 7);
  if (!bars.length) return;
  ctx.save();
  if (r.track.hidden) ctx.globalAlpha *= 0.42;
  ctx.beginPath();
  ctx.rect(x, top, w, r.h - 7);
  ctx.clip();
  ctx.font = '600 10px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  ctx.textBaseline = "middle";
  for (const { fx, y, h } of bars) {
    const on = sel.has(fx.id), pull = drag?.kind === "trim" && drag.clip.id === fx.id ? drag : undefined;
    if (drag?.kind === "move" && drag.moved && drag.clip.id === fx.id && drag.onto?.id !== c.id) ctx.globalAlpha *= 0.35;
    const mv = drag?.kind === "move" && drag.moved && drag.clip.id === fx.id && drag.onto?.id === c.id ? drag.ghostUs - fx.startUs : 0;
    const a = (pull?.side === "left" ? pull.toUs : fx.startUs) + mv, b = (pull?.side === "right" ? pull.toUs : fx.startUs + fx.durationUs) + mv;
    const bx = x + (a - c.startUs) * ppx + 1, bw = Math.max(10, (b - a) * ppx - 2), by = top + y;
    const color = P.lanes[laneOf(fx, r.track)];
    ctx.fillStyle = on ? "#fff" : mix(P.label, color, 0.45);
    rr(ctx, bx, by, bw, h, 3.5);
    ctx.fill();
    ctx.strokeStyle = on ? "#fff" : color;
    ctx.lineWidth = 1;
    rr(ctx, bx + 0.5, by + 0.5, bw - 1, h - 1, 3.5);
    ctx.stroke();
    ctx.fillStyle = on ? "#111" : "#fff";
    const from = Math.max(bx, 0), room = bx + bw - from - 8;
    let text = (fx.mask ? "▣ " : "") + (fx.name || "特效");
    while (text && ctx.measureText(text).width > room) text = text.slice(0, -1);
    if (text) ctx.fillText(text, from + 5, by + h / 2 + 0.5);
    if (on && bw >= 28) { // 两端可以拉
      ctx.fillStyle = "rgba(0,0,0,0.55)";
      ctx.fillRect(bx + 2, by + 3.5, 1.5, h - 7);
      ctx.fillRect(bx + bw - 3.5, by + 3.5, 1.5, h - 7);
    }
  }
  if (more) pill(ctx, `＋${more}`, x + w - 34, top + 2, P);
  ctx.restore();
}

const TILE = 1.36; // 竖版画面按这个宽高比裁成一格，和样板一致

/** 把画面裁切铺进一格（竖版取偏上的位置，人脸不会被裁掉） */
/** 生成中的占位条：这一类的颜色，斜条纹 */
function drawWait(ctx: CanvasRenderingContext2D, w: Wait, x: number, y0: number, wide: number, rowH: number, P: Palette, W: number) {
  const y = y0 + 3, h = rowH - 7, color = P.lanes[laneOfKind(w.kind)!];
  if (x > W || x + wide < 0) return;
  ctx.save();
  rr(ctx, x, y, wide, h, 5);
  ctx.clip();
  ctx.fillStyle = mix(P.audio, color, 0.11);
  ctx.fillRect(x, y, wide, h);
  ctx.strokeStyle = mix(P.audio, color, 0.26);
  ctx.lineWidth = 9;
  ctx.beginPath();
  for (let q = x + Math.max(0, Math.floor(-x / 22) - 3) * 22 - h; q < Math.min(x + wide, W) + h; q += 22) { ctx.moveTo(q, y + h + 4); ctx.lineTo(q + (h + 8) * 0.7, y - 4); }
  ctx.stroke();
  ctx.fillStyle = color;
  ctx.fillRect(x, y, 2, h);
  ctx.font = '600 11px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  ctx.textBaseline = "top";
  ctx.fillStyle = P.text;
  if (wide > 40) ctx.fillText(waitName(w), Math.max(x, 0) + 9, y + 5);
  ctx.restore();
}
function cover(ctx: CanvasRenderingContext2D, im: HTMLImageElement, x: number, y: number, w: number, h: number) {
  const k = Math.max(w / im.naturalWidth, h / im.naturalHeight);
  const sw = w / k, sh = h / k;
  ctx.drawImage(im, (im.naturalWidth - sw) / 2, (im.naturalHeight - sh) * 0.28, sw, sh, x, y, w, h);
}

/** 复合片段里 at 这一刻，最下面那条有画面的轨道上是哪个素材的哪一帧 */
function insideFrame(p: Project, c: Clip, at: number): { id: string; at: number } | undefined {
  const tracks = c.compound?.tracks || [];
  for (let i = tracks.length - 1; i >= 0; i--) {
    if (tracks[i].kind !== "video" || tracks[i].hidden) continue;
    const k = tracks[i].clips.find((x) => at >= x.startUs && at < x.startUs + x.durationUs);
    if (!k) continue;
    const src = k.kind === "image" ? 0 : k.kind === "freeze" ? k.inUs : srcAt(k, at - k.startUs);
    if (k.compound) { const f = insideFrame(p, k, src); if (f) return f; continue; }
    const m = p.media.find((x) => x.id === k.mediaId);
    if (m) return { id: m.id, at: Math.max(0, Math.min(src, m.durationUs - US / 10)) };
  }
  return undefined;
}

/** 片段现在是不是静音、隐藏、锁定（跟着轨道） */
function marksOf(p: Project, c: Clip, t: Track): Mark[] {
  if (isTrans(t)) return [];
  const out: Mark[] = [];
  if (t.locked) out.push("locked");
  if (t.hidden) out.push("hidden");
  if ((t.kind === "audio" || t.kind === "video") && (t.muted || (clipSilent(c) && hasSound(p, c)))) out.push("muted");
  return out;
}

function drawClip(ctx: CanvasRenderingContext2D, p: Project, c: Clip, r: Row, x: number, w: number, selected: boolean, beats?: number[], active?: SoundDrag["part"]) {
  if (c.kind === "transition") w = Math.max(TRANS_MIN, w);
  const y = r.y + 3, h = r.h - 7;
  if (x > ctx.canvas.width || x + w < -10) return;
  const P = pal();
  const m = c.mediaId ? p.media.find((mm) => mm.id === c.mediaId) : undefined;
  const lane = laneOf(c, r.track, m), color = P.lanes[lane], marks = marksOf(p, c, r.track);
  // 隐藏、静音的声音整段变淡；画面轨静音只是没有声音，画面还在，只打一个标记
  const dim = marks.includes("hidden") || (marks.includes("muted") && r.track.kind === "audio");
  const stack = isCompound(c) || (c.kind === "freeze" && !!c.compound);
  const pictured = stack && r.track.kind === "video" || !!m && (c.kind === "video" || c.kind === "image" || c.kind === "freeze");
  const sound = !!m && (c.kind === "audio" || (c.kind === "video" && m.hasAudio && r.track.kind === "audio"));
  const ppx = w / Math.max(1, c.durationUs);
  ctx.save();
  if (dim) ctx.globalAlpha *= 0.42;
  rr(ctx, x, y, w, h, 5);
  ctx.fillStyle = c.kind === "solid" ? c.color || P.video : mix(pictured ? P.video : sound ? P.audio : P.label, dim ? P.wave : color, P.lanes.tint * (selected ? 1.6 : 1));
  ctx.fill();
  ctx.save();
  ctx.clip();
  if (stack && r.track.kind === "video") {
    // 复合片段：每格取里面主轨那一刻的画面
    const tw = Math.max(20, h * TILE);
    for (let i = Math.max(0, Math.floor(-x / tw)); x + i * tw < x + w && x + i * tw < ctx.canvas.width; i++) {
      const tx = x + i * tw, f = insideFrame(p, c, c.kind === "freeze" ? c.inUs : srcAt(c, Math.min(c.durationUs, (tx - x + tw / 2) / ppx)));
      const im = f && thumb(p.id, f.id, f.at, tw / ppx, 120);
      if (im) cover(ctx, im, tx, y, tw + 0.5, h);
    }
  }
  if (pictured && m) {
    const ar = m.width && m.height ? m.width / m.height : 16 / 9;
    const tw = Math.max(20, h * Math.max(ar, TILE));
    const startTile = Math.max(0, Math.floor(-x / tw));
    for (let i = startTile; x + i * tw < x + w && x + i * tw < ctx.canvas.width; i++) {
      const tx = x + i * tw;
      const t = c.kind === "image" ? 0 : c.kind === "freeze" ? c.inUs : srcAt(c, Math.min(c.durationUs, (tx - x + tw / 2) / ppx));
      const im = thumb(p.id, m.id, Math.min(t, Math.max(0, m.durationUs - US / 10)), tw / ppx, ar < TILE ? 240 : 120);
      if (im) cover(ctx, im, tx, y, tw + 0.5, h);
    }
  }
  if (sound && m) {
    const peaks = wave(p.id, m.id);
    if (typeof peaks === "string") {
      // 波形还没好：一条细线加一句小字，不挡操作
      ctx.fillStyle = alpha(P.text, 0.16);
      ctx.fillRect(x + 6, y + h - 5, Math.max(0, w - 12), 1);
      const say = peaks === "loading" ? "正在读取波形" : "波形没有读出来，稍后自动再试";
      ctx.font = '10px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
      if (h >= 30 && ctx.measureText(say).width < Math.min(w, ctx.canvas.width) - 20) {
        ctx.fillStyle = P.faint;
        ctx.textBaseline = "bottom";
        ctx.fillText(say, Math.max(x, 0) + 8, y + h - 8);
      }
    } else if (peaks.length) {
      // 波形贴着片段底边，灰里带一点这一类的颜色；静音时是纯灰
      ctx.fillStyle = dim ? P.wave : mix(P.wave, color, 0.5);
      const amp = Math.min(26, h - 15), base = y + h;
      ctx.beginPath();
      const from = Math.max(0, Math.floor(-x)), to = Math.min(w, ctx.canvas.width - x);
      ctx.moveTo(x + from, base);
      const flat = c.fadeInUs || c.fadeOutUs || c.keyframes?.length ? undefined : c.volume; // 波形跟着音量和淡入淡出变
      for (let q = from; q <= to; q += 1.5) {
        const a = Math.floor((srcAt(c, q / ppx) / US) * 50), b = Math.max(a + 1, Math.floor((srcAt(c, (q + 1.5) / ppx) / US) * 50));
        let v = 0;
        for (let n = Math.min(a, b); n < Math.max(a, b) && n < peaks.length; n++) v = Math.max(v, peaks[n] || 0);
        ctx.lineTo(x + q, base - Math.max(1, Math.min(1, v * (flat ?? levelAt(c, q / ppx))) * amp));
      }
      ctx.lineTo(x + to, base);
      ctx.fill();
    }
  }
  // 音乐轨：素材分析出的节拍点（片段底部的小刻度）
  if (beats && isMusic(r.track) && !c.ramp && !c.reversed && w > 20) {
    const sp = c.speed || 1;
    ctx.fillStyle = P.text;
    for (const b of beats) {
      const off = (b - c.inUs) / sp;
      if (off < 0 || off > c.durationUs) continue;
      const bx = x + off * ppx;
      if (bx < 0 || bx > ctx.canvas.width) continue;
      ctx.fillRect(Math.round(bx), y + h - 5, 1, 5);
    }
  }
  // 淡入淡出：压暗的三角
  ctx.fillStyle = "rgba(0,0,0,0.45)";
  for (const [us, side] of [[c.fadeInUs, 0], [c.fadeOutUs, 1]] as const) {
    if (!us) continue;
    const e = side ? x + w : x, d = us * ppx * (side ? -1 : 1);
    ctx.beginPath();
    ctx.moveTo(e, y);
    ctx.lineTo(e + d, y);
    ctx.lineTo(e, y + h);
    ctx.fill();
  }
  // 锁定：铺一层斜纹
  if (marks.includes("locked")) {
    ctx.strokeStyle = pictured ? "rgba(255,255,255,0.22)" : alpha(P.text, 0.13);
    ctx.lineWidth = 1;
    ctx.beginPath();
    for (let q = x - h + 9 * Math.max(0, Math.floor(-x / 9)); q < Math.min(x + w, ctx.canvas.width); q += 9) { ctx.moveTo(q, y + h); ctx.lineTo(q + h, y); }
    ctx.stroke();
  }
  // 分类：左侧色条，宽一点的再加小图标；只差图标这点地方名字就写得全时，让给名字
  const label = c.kind === "text" || c.kind === "caption" ? c.text || "" : c.kind === "solid" ? "色块" : c.kind === "freeze" ? "定格" : c.kind === "effect" || c.kind === "transition" ? (c.effects?.[0] === "filter" ? `滤镜 · ${c.name}` : c.name || "") : (isKind(c.soundDesign?.kind) ? KIND_NAMES[c.soundDesign.kind] : c.name || m?.name || "").replace(/\.(mp4|mov|m4v|mkv|webm|avi|ts|jpe?g|png|webp|bmp|gif)$/i, "");
  ctx.font = '600 11px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  ctx.fillStyle = dim ? P.wave : color;
  ctx.fillRect(x, y, Math.min(3, w * 0.35), h);
  const tune = tunable(p, r.track, c), nudge = selected && tune && w >= 52 ? 12 : 0; // 给左上角的淡入圆点让位
  const nameW = ctx.measureText(label).width, free = w - 14 - nudge * 2 - (h > 30 ? marks.length * 17 : 0);
  const icon = h >= 16 && w > 40 && (nameW <= free - 15 || nameW > free), tx0 = icon ? 24 : 9;
  if (icon) {
    const ic = h > 30 ? y + 5 : y + (h - 11) / 2;
    if (pictured) { ctx.fillStyle = "rgba(0,0,0,0.6)"; rr(ctx, x + 6.5 + nudge, ic - 2, 15, 15, 3.5); ctx.fill(); }
    drawIcon(ctx, stack ? COMPOUND_PATH : KIND_PATHS[c.soundDesign?.kind || ""] || LANE_PATHS[lane], x + 8.5 + nudge, ic, 11, dim ? P.wave : color);
  }
  // 复合片段：顶上多一条细边，像叠着几层
  if (stack) {
    ctx.fillStyle = dim ? P.wave : color;
    ctx.fillRect(x + 3, y, w - 3, 2);
    ctx.fillStyle = "rgba(0,0,0,0.55)";
    ctx.fillRect(x + 3, y + 2, w - 3, 1);
  }
  // 名称
  ctx.textBaseline = "top";
  if (h >= 16 && w > 20 + nudge && label) {
    let t = label;
    const room = icon ? free - 15 : free;
    if (nameW > room) {
      while (t && ctx.measureText(t + "…").width > room) t = t.slice(0, -1);
      t = t ? t + "…" : "";
    }
    if (pictured) {
      ctx.shadowColor = "rgba(0,0,0,0.9)";
      ctx.shadowBlur = 3;
    }
    ctx.fillStyle = pictured ? "#fff" : P.text;
    const ty = h > 30 ? y + 5 : y + (h - 11) / 2;
    ctx.fillText(t, x + tx0 + nudge, ty);
    if (pictured) ctx.fillText(t, x + tx0 + nudge, ty);
    ctx.shadowBlur = 0;
  }
  if (tune && (selected || r.track.kind === "audio")) drawHandles(ctx, c, { x, y, w, h, up: r.track.kind === "video" ? fxRoom(c, h) : 0 }, selected && !r.track.locked, active);
  // 静音、隐藏、锁定：右上角各一个小图标（矮的行放不下，看轨道头）
  if (h > 30 && w > 30) marks.forEach((k, i) => {
    const mx = x + w - 19 - i * 17;
    if (mx < x + 4) return;
    ctx.fillStyle = "rgba(0,0,0,0.66)";
    rr(ctx, mx, y + 3, 15, 15, 4);
    ctx.fill();
    drawIcon(ctx, MARK_PATHS[k], mx + 2, y + 5, 11, k === "muted" ? "#ffb347" : "#fff");
  });
  // 角标：变速 / 倒放 / 滤镜 / 特效
  const badges: string[] = [], badgeY = c.host || !fxBars(c, h).bars.length ? h - 16 : 6; // 底部有特效条时放到右上角
  if (c.ramp) badges.push("曲线");
  else if (c.speed && Math.abs(c.speed - 1) > 0.001) badges.push(`${+c.speed.toFixed(2)}×`);
  if (c.reversed) badges.push("倒放");
  const size = r.track.kind === "video" && !c.keyframes?.some((k) => k.property === "scale") ? Math.round((c.transform?.scale ?? 1) * 100) : 100;
  if (size !== 100) badges.push(`画面 ${size}%`); // 看得出改的是哪一段
  if (c.grade?.look && c.kind !== "effect") badges.push("滤镜");
  if (badges.length && w > 60) {
    ctx.font = '600 10px "Inter Variable","Noto Sans SC Variable",sans-serif';
    let bx = x + w - 5 - (badgeY < h - 16 ? marks.length * 17 : 0);
    for (const b of badges.reverse()) {
      const bw = ctx.measureText(b).width + 8;
      bx -= bw;
      if (bx < x + 4) break;
      ctx.fillStyle = "rgba(0,0,0,0.66)";
      rr(ctx, bx, y + badgeY - 2, bw, 14, 4);
      ctx.fill();
      const kind = b === "滤镜" ? "filter" : b === "特效" ? "effect" : undefined; // 和轨道同色的一条小边
      if (kind) { ctx.fillStyle = P.lanes[kind]; ctx.fillRect(bx, y + badgeY - 2, 2, 14); }
      ctx.fillStyle = "#fff";
      ctx.fillText(b, bx + 4, y + badgeY);
      bx -= 3;
    }
  }
  // 关键帧：片段底部的小菱形（同一时刻多个属性只画一个）
  if (c.keyframes?.length) {
    const ky = y + h - 7;
    ctx.fillStyle = P.text;
    ctx.strokeStyle = "rgba(0,0,0,0.7)";
    ctx.lineWidth = 1;
    for (const at of new Set(c.keyframes.map((k) => k.atUs))) {
      const kx = x + at * ppx;
      if (kx < x - 4 || kx > x + w + 4) continue;
      ctx.beginPath();
      ctx.moveTo(kx, ky - 4);
      ctx.lineTo(kx + 4, ky);
      ctx.lineTo(kx, ky + 4);
      ctx.lineTo(kx - 4, ky);
      ctx.closePath();
      ctx.fill();
      ctx.stroke();
    }
  }
  ctx.restore();
  // 边框：平时极淡，选中白边
  if (selected) {
    ctx.strokeStyle = P.text;
    ctx.lineWidth = 1.5;
    rr(ctx, x + 0.75, y + 0.75, w - 1.5, h - 1.5, 5);
    ctx.stroke();
    if (w > 28) {
      ctx.fillStyle = P.text;
      rr(ctx, x + 4.5, y + h / 2 - 7, 2.5, 14, 1.2);
      ctx.fill();
      rr(ctx, x + w - 5.5, y + h / 2 - 7, 2.5, 14, 1.2);
      ctx.fill();
    }
  } else {
    ctx.strokeStyle = marks.includes("hidden") ? P.wave : P.clipLine;
    ctx.lineWidth = 1;
    if (marks.includes("hidden")) ctx.setLineDash([4, 3]); // 隐藏：虚线框
    rr(ctx, x + 0.5, y + 0.5, w - 1, h - 1, 5);
    ctx.stroke();
    ctx.setLineDash([]);
  }
  // 刚加上的闪一下
  const flash = flashOf(c.id, performance.now());
  if (flash) {
    ctx.fillStyle = alpha(P.text, 0.34 * flash);
    ctx.strokeStyle = alpha(P.text, flash);
    ctx.lineWidth = 3;
    rr(ctx, x - 0.5, y - 0.5, w + 1, h + 1, 6);
    ctx.fill();
    ctx.stroke();
  }
  // 转场标记
  if (c.transitionIn && c.kind !== "transition") {
    const cy = y + h / 2;
    ctx.fillStyle = "#fff";
    ctx.strokeStyle = "rgba(0,0,0,0.7)";
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(x - 6, cy - 6);
    ctx.lineTo(x + 6, cy + 6);
    ctx.lineTo(x + 6, cy - 6);
    ctx.lineTo(x - 6, cy + 6);
    ctx.closePath();
    ctx.fill();
    ctx.stroke();
  }
  ctx.restore();
}
