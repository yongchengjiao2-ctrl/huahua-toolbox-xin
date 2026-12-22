
import { useMCPPreview } from "./useMCPPreview";
import { ask } from "@/fx/confirm";
import { VoiceSplit } from "./VoiceSplit";
import {
  ArrowLeftRight, ClipboardPaste, Copy, CopyPlus, Eye, EyeOff, Layers, Link2, Lock, Magnet, Plus, ScanLine, Scissors, Snowflake, Trash2, Unlink2, Unlock, Volume2, VolumeX, ZoomIn, ZoomOut, Undo2, Redo2,
} from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api, thumbUrl, waveUrl } from "@/lib/api";
import { timelineEnd, useCut, type LiveCursor } from "@/lib/store";
import type { Clip, Project, Track, Media } from "@/lib/types";
import { US } from "@/lib/util";
import { TRANSITIONS } from "./looks";
import { srcAt } from "./anim";
import { keyOps, shotCuts, snap, snapPoints } from "./ops";

const RULER = 26;
const PAD = 14;
const HEAD_W = 140;
const rowH = (t: Track) => (t.kind === "transition" ? 24 : t.kind === "text" || t.kind === "sticker" || t.kind === "effect" ? 32 : t.kind === "audio" ? 46 : t.main ? 66 : 52);

/** 转场行：主轨每个入场转场画成一段（界面专用，点一下选中对应片段） */
export const TRANS_ROW = "__transitions";
const transRow = (p: Project): Track | undefined => {
  const main = p.tracks.find((t) => t.main);
  if (!main) return undefined;
  const clips = main.clips
    .filter((c) => c.transitionIn && c.transitionIn.durationUs > 0)
    .map((c) => ({ ...c, id: `tr:${c.id}`, kind: "transition", name: TRANSITIONS.find((x) => x.id === c.transitionIn!.kind)?.name || "转场", durationUs: c.transitionIn!.durationUs, mediaId: undefined } as Clip));
  if (!clips.length) return undefined;
  return { id: TRANS_ROW, kind: "transition", name: "转场", locked: true, clips };
};

interface Row { track: Track; y: number; h: number }

// ---------- 轨道分类与配色（取自 @hh/ui 令牌：字幕紫、主轨白、配音绿、音乐蓝、音效金） ----------
export type TrackCat = "subtitle" | "main" | "voice" | "music" | "sfx" | "other";
export function trackCat(t: Track): TrackCat {
  if (t.main) return "main";
  if (t.kind === "text" || t.kind === "sticker") return "subtitle";
  if (t.kind === "audio") {
    const n = (t.name || "").toLowerCase();
    if (t.audioRole === "music" || /音乐|配乐|bgm|music|伴奏/.test(n)) return "music";
    if (t.audioRole === "sfx" || t.audioRole === "ambience" || /音效|环境|拟音|sfx/.test(n)) return "sfx";
    return "voice";
  }
  return "other";
}

type Palette = Record<"accent" | "onAccent" | "info" | "text" | "text3" | "surface" | "surface2" | "subtitle" | "main" | "voice" | "music" | "sfx", string>;
let PAL: Palette | undefined;
/** 画布不能用 var()，第一次绘制时从文档读取令牌的实际色值 */
function pal(): Palette {
  if (PAL) return PAL;
  const cs = getComputedStyle(document.documentElement);
  const v = (n: string, d: string) => cs.getPropertyValue(n).trim() || d;
  PAL = {
    accent: v("--hh-accent", "#fa9a1f"), onAccent: v("--hh-on-accent", "#241405"), info: v("--hh-info", "#3b82f6"),
    text: v("--hh-text", "#f5f2eb"), text3: v("--hh-text-3", "#6f7588"), surface: v("--hh-surface", "#15181f"), surface2: v("--hh-surface-2", "#1b1f28"),
    subtitle: v("--hh-track-subtitle", "#8b6cf6"), main: v("--hh-track-main", "#f5f2eb"), voice: v("--hh-track-voice", "#2aa876"),
    music: v("--hh-track-music", "#3b82f6"), sfx: v("--hh-track-sfx", "#fa9a1f"),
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
const catColor = (c: TrackCat, P: Palette) => (c === "other" ? P.text3 : P[c]);

function layout(p: Project): Row[] {
  let y = RULER + 8;
  const tracks: Track[] = [];
  for (const t of p.tracks) {
    if (t.main) {
      const tr = transRow(p);
      if (tr) tracks.push(tr);
    }
    tracks.push(t);
  }
  return tracks.map((track) => {
    const h = rowH(track);
    const r = { track, y, h };
    y += h + 5;
    return r;
  });
}

// ---------- 缩略图与波形缓存 ----------
const thumbs = new Map<string, HTMLImageElement>();
const waves = new Map<string, Float32Array | "loading">();
let onAsset: () => void = () => undefined;

function thumb(pid: string, mid: string, tUs: number): HTMLImageElement | null {
  const q = Math.max(0, Math.round(tUs / (US / 2)) * (US / 2));
  const k = `${mid}:${q}`;
  let im = thumbs.get(k);
  if (!im) {
    im = new Image();
    im.onload = () => onAsset();
    im.src = thumbUrl(pid, mid, q, 96);
    thumbs.set(k, im);
  }
  return im.complete && im.naturalWidth ? im : null;
}

function wave(pid: string, mid: string): Float32Array | null {
  const w = waves.get(mid);
  if (w === "loading") return null;
  if (w) return w;
  waves.set(mid, "loading");
  fetch(waveUrl(pid, mid))
    .then((r) => r.json())
    .then((d) => {
      waves.set(mid, Float32Array.from(d.peaks || []));
      onAsset();
    })
    .catch(() => waves.delete(mid));
  return null;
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

// Mirror move_clips. Travel is shared, including the left limit of every
// selected track. A neighbouring clip only moves after its gap is exhausted.
function groupDrag(p: Project, ids: Set<string>) {
  let minDelta = -Infinity;
  const tracks = p.tracks.filter(t => t.clips.some(c => ids.has(c.id)));
  for (const t of tracks) {
    let end = 0, gap = 0;
    for (const c of t.clips) {
      gap += Math.max(0, c.startUs - end);
      end = c.startUs + c.durationUs;
      if (ids.has(c.id)) minDelta = Math.max(minDelta, -gap);
    }
  }
  const offsets = new Map<string, number>();
  function preview(delta: number) {
    offsets.clear();
    for (const {clips} of tracks) {
      let shift = 0, boundary = 0;
      for (let j = 0; j < clips.length; j++) {
        const c = clips[delta < 0 ? clips.length - 1 - j : j];
        const end = c.startUs + c.durationUs;
        if (ids.has(c.id)) shift = delta;
        else if (delta > 0) shift = Math.max(0, shift - Math.max(0, c.startUs - boundary));
        else shift = Math.min(0, shift + Math.max(0, boundary - end));
        boundary = delta > 0 ? end : c.startUs;
        if (shift) offsets.set(c.id, shift);
      }
    }
  }
  return { ids, offsets, minDelta, preview };
}

type Drag =
  | { kind: "scrub"; x:number; snapAt?: number }
  /** 框选：在空白处拖出一个框，框到的片段都选中（按住 Ctrl/Shift 追加） */
  | { kind: "box"; x0: number; y0: number; x1: number; y1: number; base: string[]; moved: boolean }
  /** newTrack：拖到主轨上方、没有合适轨道的位置时，放开后新建一条画中画（同类）轨 */
  | { kind: "move"; group?: ReturnType<typeof groupDrag>; clip: Clip; track: Track; grabUs: number; startX: number; startY: number; moved: boolean; ghostUs: number; ghostTrack: Track; snapAt?: number; newTrack?: { y: number } }
  | { kind: "trim"; clip: Clip; track: Track; side: "left" | "right"; toUs: number; snapAt?: number };

function niceStep(pxPerSec: number): [number, number] {
  const steps = [0.1, 0.2, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600];
  const major = steps.find((s) => s * pxPerSec >= 90) || 600;
  const minor = major / (major >= 1 ? 5 : 2);
  return [major, minor];
}

function fmtRuler(sec: number) {
  const m = Math.floor(sec / 60), s = Math.floor(sec % 60);
  const f = Math.round((sec % 1) * 30);
  return f ? `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}:${String(f).padStart(2, "0")}f` : `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function Timeline() {
  const project = useCut((s) => s.project)!;
  const selection = useCut((s) => s.selection);
  const pxPerSec = useCut((s) => s.pxPerSec);

  const cursors = useCut((s) => s.cursors);
  const plans = useCut((s) => s.plans);
  const hoverPlan = useCut((s) => s.hoverPlan);
  // 悬停的计划，否则最新一份待应用的计划：在时间线上标出会改动的地方
  const preview = plans.find((p) => p.id === hoverPlan && p.status === "pending") || plans.find((p) => p.status === "pending" && p.marks?.length);
  const st = useCut.getState;
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [view, setView] = useState({ w: 800, h: 240, sl: 0, st: 0 });
  const [magnet, setMagnet] = useState(true);
  const [menu, setMenu] = useState<{ x: number; y: number; clip: Clip } | null>(null);
  const dragRef = useRef<Drag | null>(null);
  const dropRef = useRef<{ us: number; row?: Row } | null>(null);
  const dirty = useRef(true);
  const batch = useMCPPreview(project);
  const paused = !!batch && plans.some(p => p.id === batch.batch && p.status === "paused");
  const displayed = batch?.project ?? project;
  const rows = useMemo(() => layout(displayed), [displayed]);
  const end = timelineEnd(displayed);
  const ppx = pxPerSec / US;
  const contentW = Math.max(view.w, (end / US + 30) * pxPerSec + PAD * 2);
  const contentH = Math.max(view.h, (rows.at(-1)?.y || 0) + (rows.at(-1)?.h || 0) + 40);

  const xOf = (us: number) => PAD + us * ppx - view.sl;
  const usOf = (x: number) => Math.max(0, (x + view.sl - PAD) / ppx);

  useEffect(() => {
    onAsset = () => (dirty.current = true);
    return useCut.subscribe(() => (dirty.current = true));
  }, []);

  useLayoutEffect(() => {
    const el = scrollRef.current!;
    const ro = new ResizeObserver(() => setView((v) => ({ ...v, w: el.clientWidth, h: el.clientHeight })));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // 播放到可视区中央后平滑跟随。按住边缘继续向两端定位。
  useEffect(() => {
    const el=scrollRef.current!;
    const wheel=(e:WheelEvent)=>{
      if(e.ctrlKey || e.metaKey || dragRef.current) return;
      const dx=e.deltaX || (e.shiftKey || el.scrollHeight<=el.clientHeight ? e.deltaY : 0);
      if(!dx)return;
      e.preventDefault();
      const state=st();
      const delta=dx*(e.deltaMode===1?16:e.deltaMode===2?el.clientWidth:1);
      if(!state.project)return;
      const at=Math.max(0,Math.min(timelineEnd(state.project),state.playheadUs+delta*US/state.pxPerSec));
      state.setPlaying(false);
      state.seek(Math.round(at));
      const px=PAD+at*state.pxPerSec/US;
      el.scrollLeft=Math.max(0,px-Math.max(30,Math.min(el.clientWidth-30,PAD+state.playheadUs*state.pxPerSec/US-el.scrollLeft)));
    };
    el.addEventListener("wheel",wheel,{passive:false});
    return ()=>el.removeEventListener("wheel",wheel);
  },[]);

  // Reveal edits outside the viewport without seeking or touching selection.
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!el || dragRef.current || st().playing) return;
    const latest = Object.values(cursors).filter(c => c.state === "moving" || c.state === "acting")
      .sort((a, b) => b.ts - a.ts)[0];
    if (!latest) return;
    const x = PAD + latest.atUs * ppx;
    if (x < el.scrollLeft || x > el.scrollLeft + el.clientWidth - 48)
      el.scrollLeft = Math.max(0, x - el.clientWidth / 3);
    const row = rows.find(r => r.track.id === latest.trackId);
    if (row && (row.y < el.scrollTop + RULER || row.y + row.h > el.scrollTop + el.clientHeight))
      el.scrollTop = Math.max(0, row.y - RULER - 8);
  }, [cursors, rows, ppx, st]);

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
            const maxScroll=Math.max(0,PAD+timelineEnd(state.project)*state.pxPerSec/US-width+36);
            const step=Math.sign(speed)*Math.ceil(Math.abs(speed)*.55);
            el.scrollLeft=step<0?old+step:Math.max(old,Math.min(maxScroll,old+step));
            if(old!==el.scrollLeft){
              dragNow.snapAt=undefined;
              state.seek(Math.min(timelineEnd(state.project),Math.round(Math.max(0,x+el.scrollLeft-PAD)*US/state.pxPerSec)));
            }
          }
        }else if(!dragNow && state.playing){
          el.scrollLeft=Math.max(0,PAD+state.playheadUs*state.pxPerSec/US-width*.5);
        }
      }
      if (!dirty.current) return;
      dirty.current = false;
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
      const latest = Object.values(s.cursors).filter(c => c.state === "moving" || c.state === "acting").sort((a,b) => b.ts-a.ts)[0];
      const active = latest && p.tracks.find(t=>t.id===latest.trackId)?.clips.find(c=>c.startUs<=latest.atUs && latest.atUs<c.startUs+c.durationUs);
      if (active) sel.add(active.id);
      const drag = dragRef.current;
      const P = pal();
      const beatsOf = new Map((s.analysis?.media || []).filter((m) => m.beats?.length).map((m) => [m.mediaId, m.beats!]));

      // 轨道底
      ctx.save();
      ctx.translate(0, -view.st);
      for (const r of rowsNow) {
        ctx.fillStyle = alpha(P.text, r.track.main ? 0.03 : 0.015);
        ctx.fillRect(0, r.y, W, r.h);
      }
      const offsets = drag?.kind === "move" ? drag.group?.offsets : undefined;
      // 片段
      for (const r of rowsNow) {
        for (const c of r.track.clips) {
          if (drag && drag.kind === "move" && drag.moved && !drag.group && drag.clip.id === c.id) continue;
          let start = c.startUs + (offsets?.get(c.id) || 0), dur = c.durationUs;
          if (drag && drag.kind === "trim" && drag.clip.id === c.id) {
            if (drag.side === "left") {
              dur = c.startUs + c.durationUs - drag.toUs;
              start = drag.toUs;
            } else dur = drag.toUs - c.startUs;
          }
          drawClip(ctx, p, c, r, X(start), Math.max(2, dur * ppx2), sel.has(c.id), !!r.track.hidden || !!r.track.muted, c.mediaId ? beatsOf.get(c.mediaId) : undefined);
        }
      }
      // 镜头切点：片段上方一个小三角 + 细虚线（拖动播放头 / 片段时会吸到这里）
      const cuts = shotCuts(p, s.analysis);
      if (cuts.length) {
        const rowOf = new Map<string, Row>();
        for (const r of rowsNow) for (const c of r.track.clips) rowOf.set(c.id, r);
        ctx.strokeStyle = alpha(P.info, 0.6);
        ctx.fillStyle = P.info;
        ctx.setLineDash([2, 3]);
        ctx.lineWidth = 1;
        for (const ct of cuts) {
          const r = rowOf.get(ct.clipId);
          if (!r || (drag && drag.kind === "move" && drag.moved && !drag.group && drag.clip.id === ct.clipId)) continue;
          const x = Math.round(X(ct.atUs + (offsets?.get(ct.clipId) || 0))) + 0.5;
          if (x < -5 || x > W + 5) continue;
          ctx.beginPath();
          ctx.moveTo(x, r.y + 3);
          ctx.lineTo(x, r.y + r.h - 3);
          ctx.stroke();
          ctx.beginPath();
          ctx.moveTo(x - 4, r.y + 2);
          ctx.lineTo(x + 4, r.y + 2);
          ctx.lineTo(x, r.y + 7);
          ctx.fill();
        }
        ctx.setLineDash([]);
      }
      // 移动中的幽灵片段
      if (drag && drag.kind === "move" && drag.moved && drag.newTrack) {
        const gy = drag.newTrack.y, gh = 44, gx = X(drag.ghostUs), gw = Math.max(40, drag.clip.durationUs * ppx2);
        ctx.fillStyle = alpha(P.accent, 0.06);
        ctx.fillRect(0, gy, W, gh);
        ctx.fillStyle = alpha(P.accent, 0.2);
        ctx.strokeStyle = P.accent;
        ctx.setLineDash([5, 4]);
        rr(ctx, gx, gy + 2, gw, gh - 4, 7);
        ctx.fill();
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.fillStyle = P.text;
        ctx.font = "600 11px system-ui, sans-serif";
        ctx.textBaseline = "middle";
        ctx.fillText(drag.track.kind === "video" ? "＋ 新建画中画轨" : "＋ 新建轨道", gx + 8, gy + gh / 2);
      } else if (drag && drag.kind === "move" && drag.moved && !drag.group) {
        const gr = rowsNow.find((r) => r.track.id === drag.ghostTrack.id);
        if (gr) {
          ctx.globalAlpha = 0.85;
          drawClip(ctx, p, drag.clip, gr, X(drag.ghostUs), drag.clip.durationUs * ppx2, true, false);
          ctx.globalAlpha = 1;
        }
      }
      // 素材拖入预览
      const drop = dropRef.current;
      if (drop && drop.row) {
        const x = X(drop.us);
        ctx.fillStyle = alpha(P.accent, 0.18);
        ctx.strokeStyle = P.accent;
        ctx.setLineDash([5, 4]);
        rr(ctx, x, drop.row.y + 2, 120, drop.row.h - 4, 7);
        ctx.fill();
        ctx.stroke();
        ctx.setLineDash([]);
      }
      ctx.restore();

      // 框选框
      if (drag && drag.kind === "box" && drag.moved) {
        const bx = Math.min(drag.x0, drag.x1), by = Math.min(drag.y0, drag.y1);
        ctx.fillStyle = alpha(P.accent, 0.08);
        ctx.strokeStyle = alpha(P.accent, 0.85);
        ctx.lineWidth = 1;
        ctx.fillRect(bx, by, Math.abs(drag.x1 - drag.x0), Math.abs(drag.y1 - drag.y0));
        ctx.strokeRect(bx + 0.5, by + 0.5, Math.abs(drag.x1 - drag.x0), Math.abs(drag.y1 - drag.y0));
      }

      // 吸附线
      const snapAt = drag && (drag.kind === "move" || drag.kind === "trim" || drag.kind === "scrub") ? drag.snapAt : undefined;
      if (snapAt !== undefined) {
        const x = X(snapAt);
        ctx.strokeStyle = P.info;
        ctx.shadowColor = P.info;
        ctx.shadowBlur = 10;
        ctx.lineWidth = 1.5;
        ctx.beginPath();
        ctx.moveTo(x, RULER);
        ctx.lineTo(x, H);
        ctx.stroke();
        ctx.shadowBlur = 0;
      }

      // 标尺
      ctx.fillStyle = P.surface;
      ctx.fillRect(0, 0, W, RULER);
      ctx.strokeStyle = alpha(P.text, 0.08);
      ctx.beginPath();
      ctx.moveTo(0, RULER - 0.5);
      ctx.lineTo(W, RULER - 0.5);
      ctx.stroke();
      const [major, minor] = niceStep(s.pxPerSec);
      const t0 = Math.max(0, (view.sl - PAD) / s.pxPerSec);
      const t1 = (view.sl + W) / s.pxPerSec;
      ctx.font = '10px "JetBrains Mono",Consolas,monospace';
      ctx.textBaseline = "top";
      for (let tt = Math.floor(t0 / minor) * minor; tt <= t1; tt += minor) {
        const x = Math.round(X(tt * US)) + 0.5;
        const isMajor = Math.abs(tt / major - Math.round(tt / major)) < 1e-6;
        ctx.strokeStyle = alpha(P.text, isMajor ? 0.3 : 0.1);
        ctx.beginPath();
        ctx.moveTo(x, isMajor ? 12 : 18);
        ctx.lineTo(x, RULER - 1);
        ctx.stroke();
        if (isMajor) {
          ctx.fillStyle = P.text3;
          ctx.fillText(fmtRuler(tt), x + 4, 4);
        }
      }
      for (const m of p.markers) {
        const x = X(m.atUs);
        ctx.fillStyle = m.color || P.accent;
        ctx.beginPath();
        ctx.moveTo(x - 5, 2);
        ctx.lineTo(x + 5, 2);
        ctx.lineTo(x + 5, 9);
        ctx.lineTo(x, 14);
        ctx.lineTo(x - 5, 9);
        ctx.fill();
      }

      // 播放头：花花金细线 + 顶部倒三角，播放时带一段拖尾
      const px = X(s.playheadUs);
      if (s.playing) {
        const g = ctx.createLinearGradient(px - 60, 0, px, 0);
        g.addColorStop(0, alpha(P.accent, 0));
        g.addColorStop(1, alpha(P.accent, 0.16));
        ctx.fillStyle = g;
        ctx.fillRect(px - 60, RULER, 60, H - RULER);
      }
      ctx.strokeStyle = P.accent;
      ctx.lineWidth = 2;
      ctx.shadowColor = P.accent;
      ctx.shadowBlur = 10;
      ctx.beginPath();
      ctx.moveTo(px, 6);
      ctx.lineTo(px, H);
      ctx.stroke();
      ctx.shadowBlur = 0;
      ctx.fillStyle = P.accent;
      ctx.beginPath();
      ctx.moveTo(px - 7, 2);
      ctx.lineTo(px + 7, 2);
      ctx.lineTo(px + 7, 10);
      ctx.lineTo(px, 17);
      ctx.lineTo(px - 7, 10);
      ctx.fill();
    };
    dirty.current = true;
    // Render temporary tracks in the same frame as their preview badge.
    if (batch) draw();
    else raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
  }, [view, batch]); // eslint-disable-line react-hooks/exhaustive-deps

  // ---------- 命中测试 ----------
  const hit = (cx: number, cy: number) => {
    const y = cy + view.st;
    const row = rows.find((r) => y >= r.y && y <= r.y + r.h);
    if (!row) return { row: undefined as Row | undefined };
    for (const c of row.track.clips) {
      const x0 = xOf(c.startUs), x1 = xOf(c.startUs + c.durationUs);
      if (cx >= x0 - 1 && cx <= x1 + 1) {
        const edge = x1 - x0 > 16 ? (cx - x0 < 7 ? "left" : x1 - cx < 7 ? "right" : undefined) : undefined;
        return { row, clip: c, edge: edge as "left" | "right" | undefined };
      }
    }
    return { row };
  };

  const local = (e: { clientX: number; clientY: number }) => {
    const r = canvasRef.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };

  // 全高播放线可直接抓取。Alt 或中键从任意轨道开始定位。
  const scrubHit = (x:number, e:React.PointerEvent) => e.altKey || e.button===1 ||
    (!e.shiftKey && !e.ctrlKey && !e.metaKey && Math.abs(xOf(st().playheadUs)-x)<=4);
  const onDown = (e: React.PointerEvent) => {
    if (e.button !== 0 && e.button !== 1) return;
    if (e.button===1) e.preventDefault();
    setMenu(null);
    const { x, y } = local(e);
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
    if (y < RULER || scrubHit(x,e)) {
      dragRef.current = { kind: "scrub", x };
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
    if (h.row?.track.id === TRANS_ROW) {
      // 转场行：选中对应主轨片段，左侧切到转场
      if (h.clip) {
        const id = h.clip.id.slice(3);
        st().select([id]);
        st().seek(h.clip.startUs);
        st().setLeftTab("transition");
      }
      return;
    }
    if (h.clip && h.row) {
      if (h.row.track.locked) return;
      const s = st();
      if (e.ctrlKey || e.shiftKey || e.metaKey) {
        s.select(s.selection.includes(h.clip.id) ? s.selection.filter((i) => i !== h.clip!.id) : [...s.selection, h.clip.id]);
      } else if (!s.selection.includes(h.clip.id)) s.select([h.clip.id]);
      const ids = new Set(st().selection);
      if (!ids.has(h.clip.id)) return;
      const group = ids.size > 1 ? groupDrag(s.project!, ids) : undefined;
      if (!group && h.edge) dragRef.current = { kind: "trim", clip: h.clip, track: h.row.track, side: h.edge, toUs: h.edge === "left" ? h.clip.startUs : h.clip.startUs + h.clip.durationUs };
      else dragRef.current = { kind: "move", group, clip: h.clip, track: h.row.track, grabUs: usOf(x) - h.clip.startUs, startX: x, startY: y, moved: false, ghostUs: h.clip.startUs, ghostTrack: h.row.track };
    } else {
      // 空白处：拖动 = 框选；不拖直接松开 = 取消选择并移动播放头
      const add = e.ctrlKey || e.shiftKey || e.metaKey;
      dragRef.current = { kind: "box", x0: x, y0: y, x1: x, y1: y, base: add ? st().selection : [], moved: false };
    }
  };

  /** 框里碰到的片段（不含锁定轨和转场行） */
  const inBox = (d: { x0: number; y0: number; x1: number; y1: number }) => {
    const xa = Math.min(d.x0, d.x1), xb = Math.max(d.x0, d.x1);
    const ya = Math.min(d.y0, d.y1) + view.st, yb = Math.max(d.y0, d.y1) + view.st;
    const ids: string[] = [];
    for (const r of rows) {
      if (r.track.locked || r.track.id === TRANS_ROW || r.y > yb || r.y + r.h < ya) continue;
      for (const c of r.track.clips) {
        if (xOf(c.startUs + c.durationUs) >= xa && xOf(c.startUs) <= xb) ids.push(c.id);
      }
    }
    return ids;
  };

  const onMove = (e: React.PointerEvent) => {
    const { x, y } = local(e);
    const d = dragRef.current;
    const cv = canvasRef.current!;
    if (!d) {
      const h = y >= RULER ? hit(x, y) : { row: undefined };
      cv.style.cursor = scrubHit(x,e) ? "col-resize" : "clip" in h && h.clip ? (h.edge ? "ew-resize" : "grab") : y < RULER ? "col-resize" : "default";
      return;
    }
    const p = st().project!;
    const tol = useCut.getState().settings.snapOff ? 0 : 8 / ppx;
    if (d.kind === "scrub") {
      d.x=x;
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
      cv.style.cursor = "grabbing";
      let start = Math.max(0, usOf(x) - d.grabUs);
      d.snapAt = undefined;
      if (magnet) {
        const pts = snapPoints(p, st().playheadUs, d.group?.ids ?? new Set([d.clip.id]), st().analysis);
        const a = snap(start, pts, tol), b = snap(start + d.clip.durationUs, pts, tol);
        if (a.hit !== undefined && (b.hit === undefined || Math.abs(a.v - start) <= Math.abs(b.v - start - d.clip.durationUs))) {
          start = a.v;
          d.snapAt = a.hit;
        } else if (b.hit !== undefined) {
          start = b.v - d.clip.durationUs;
          d.snapAt = b.hit;
        }
      }
      d.ghostUs = Math.max(0, start);
      if (d.group) {
        const delta = Math.max(d.group.minDelta, Math.round(d.ghostUs - d.clip.startUs));
        if (delta === d.group.minDelta) d.snapAt = undefined;
        d.ghostUs = d.clip.startUs + delta;
        d.group.preview(delta);
        dirty.current = true;
        return;
      }
      const yy = y + view.st;
      const row = rows.find((r) => yy >= r.y && yy <= r.y + r.h);
      const ok = (t: Track) => !t.locked && t.id !== TRANS_ROW && t.kind === d.track.kind;
      const mainRow = rows.find((r) => r.track.main);
      d.newTrack = undefined;
      if (row && ok(row.track)) d.ghostTrack = row.track;
      else if (d.track.kind !== "audio" && mainRow && yy < mainRow.y) {
        // 主轨上方没有同类轨：在指针处预览一条新轨，放开就新建（视频 = 画中画）
        d.newTrack = { y: Math.max(RULER + 2, y - 22) };
      } else if (d.track.kind === "audio" && !row) {
        const last = rows.at(-1);
        if (last && yy > last.y + last.h) d.newTrack = { y: Math.min(view.h - 46, y - 22) };
      }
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
    }
    dirty.current = true;
  };

  const onUp = (e: React.PointerEvent) => {
    const d = dragRef.current;
    dragRef.current = null;
    dirty.current = true;
    if (!d) return;
    if (d.kind === "box") {
      if (!d.moved) {
        if (!d.base.length) st().select([]);
        st().seek(usOf(d.x0));
      }
      return;
    }
    if (d.kind === "move" && d.moved) {
      if (d.group) {
        const deltaUs = d.ghostUs - d.clip.startUs;
        const clipIds = [...d.group.ids];
        if (deltaUs) {
          st().apply([{type:"move_clips", args:{clipIds, deltaUs}}], "整体移动 " + clipIds.length + " 个片段");
        } else if (xOf(d.clip.startUs) > xOf(usOf(local(e).x) - d.grabUs) && d.group.minDelta === 0) {
          st().toast("已到时间线起点，无法继续向前移动", "info");
        }
        return;
      }
      const args: Record<string, unknown> = { clipId: d.clip.id, startUs: Math.round(d.ghostUs) };
      if (d.newTrack) args.newTrack = true;
      else if (d.ghostTrack.id !== d.track.id) args.trackId = d.ghostTrack.id;
      st().apply([{ type: "move_clip", args }], d.newTrack ? (d.track.kind === "video" ? "移到画中画轨" : "移到新轨道") : "移动");
      burst(e.clientX, e.clientY, 8);
    } else if (d.kind === "trim") {
      const orig = d.side === "left" ? d.clip.startUs : d.clip.startUs + d.clip.durationUs;
      if (Math.abs(d.toUs - orig) > 1000) st().apply([{ type: "trim_clip", args: { clipId: d.clip.id, side: d.side, toUs: Math.round(d.toUs) } }], "修剪");
    }
  };

  const onWheel = (e: React.WheelEvent) => {
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      const { x } = local(e);
      const at = usOf(x);
      const next = Math.min(800, Math.max(4, pxPerSec * (e.deltaY < 0 ? 1.15 : 1 / 1.15)));
      st().setZoom(next);
      requestAnimationFrame(() => {
        const el = scrollRef.current!;
        el.scrollLeft = PAD + at * (next / US) - x;
      });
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
      try {
        const r=await api.importMedia(projectId, paths);
        if(st().project?.id!==projectId)return;
        useCut.setState({project:r.project});
        const track=r.project.tracks.find(t=>t.id===trackId);
        if(trackId && !track)return;
        addVideos(r.imported as Media[],at,track);
        if(r.failed?.length)st().toast("部分素材导入失败："+r.failed.length,"err");
      } catch(err){st().toast((err as Error).message,"err")}
    };
    window.addEventListener("cut-timeline-files",receive);
    return ()=>window.removeEventListener("cut-timeline-files",receive);
  },[project]);
  // 素材拖入
  const onDragOver = (e: React.DragEvent) => {
    if (!["application/x-cut-media","application/x-cut-folder","Files"].some(k=>e.dataTransfer.types.includes(k))) return;
    e.preventDefault();
    const { x, y } = local(e);
    const yy = y + view.st;
    let us = usOf(x);
    const r = snap(us, snapPoints(project, st().playheadUs, new Set()), useCut.getState().settings.snapOff ? 0 : 8 / ppx);
    us = r.v;
    dropRef.current = { us, row: rows.find((rw) => yy >= rw.y && yy <= rw.y + rw.h) };
    dirty.current = true;
  };
  const onDrop = (e: React.DragEvent) => {
    const mid = e.dataTransfer.getData("application/x-cut-media");
    const drop = dropRef.current;
    dropRef.current = null;
    dirty.current = true;
    if(!drop)return;
    const folder=e.dataTransfer.getData("application/x-cut-folder");
    if(folder){
      e.preventDefault();
      addVideos(project.media.filter(m=>m.folder===folder || m.folder?.startsWith(folder+"/")),drop.us,drop.row?.track);
      return;
    }
    if(e.dataTransfer.files.length){
      e.preventDefault();
      const wv=(window as any).chrome?.webview;
      if(!wv?.postMessageWithAdditionalObjects)return st().toast("请从素材库拖入文件夹","info");
      wv.postMessageWithAdditionalObjects(JSON.stringify({type:"timeline-files",projectId:project.id,trackId:drop.row?.track.id,at:drop.us}),e.dataTransfer.files);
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
  const clipboard = useCut((x) => x.clipboard);
  const tasks = useCut((x) => x.tasks);
  const [addOpen, setAddOpen] = useState(false);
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
  const tool = (ops: ReturnType<typeof keyOps.split>, label: string) => ops.length && st().apply(ops, label);

  const selClips = sel.length ? displayed.tracks.flatMap((t) => t.clips).filter((c) => sel.includes(c.id)) : [];
  const selInfo = selClips.length ? `选中 ${selClips.length} 个片段 · ${(selClips.reduce((n, c) => n + c.durationUs, 0) / US).toFixed(1)} 秒` : "";

  return (
    <div className="timeline">
      <div className="tl-tools">
        {/* 撤销重做 */}
        <div className="tl-group" role="group" aria-label="撤销重做">
          <button className="btn ghost icon" disabled={!history.canUndo} title={`撤销 ${history.undoLabel || ""}  Ctrl+Z`} onClick={() => st().undo()}><Undo2 /></button>
          <button className="btn ghost icon" disabled={!history.canRedo} title={`重做 ${history.redoLabel || ""}  Ctrl+Shift+Z`} onClick={() => st().redo()}><Redo2 /></button>
        </div>
        <div className="sep" />
        {/* 剪切 / 复制 / 删除 */}
        <div className="tl-group" role="group" aria-label="剪切复制删除">
          <button className="btn ghost icon" data-cut-entry="timeline.split" title="分割 Ctrl+B" onClick={() => tool(keyOps.split(project, sel, st().playheadUs), "分割")}><Scissors /></button>
          <button className="btn ghost icon" title="向左裁剪 Q" onClick={() => tool(keyOps.trimTo(project, sel, st().playheadUs, "left"), "向左裁剪")}>
            <span style={{ fontWeight: 800, fontSize: 12 }}>[</span>
          </button>
          <button className="btn ghost icon" title="向右裁剪 W" onClick={() => tool(keyOps.trimTo(project, sel, st().playheadUs, "right"), "向右裁剪")}>
            <span style={{ fontWeight: 800, fontSize: 12 }}>]</span>
          </button>
          <button className="btn ghost icon" title="复制一份放在后面 Ctrl+D" disabled={sel.length !== 1} onClick={() => st().apply([{ type: "duplicate_clip", args: { clipId: sel[0] } }], "复制")}><CopyPlus /></button>
          <button className="btn ghost icon" title="复制 Ctrl+C" disabled={!sel.length} onClick={() => st().copyClips(sel)}><Copy /></button>
          <button className="btn ghost icon" title="粘贴到播放头 Ctrl+V" disabled={!clipboard.length} onClick={() => st().pasteClips()}><ClipboardPaste /></button>
          <button className="btn ghost icon" title="定格" disabled={sel.length !== 1} onClick={() => st().apply([{ type: "freeze_frame", args: { clipId: sel[0], atUs: st().playheadUs } }], "定格")}><Snowflake /></button>
          <button className="btn ghost icon" title="倒放" disabled={sel.length !== 1} onClick={() => { const c = project.tracks.flatMap((t) => t.clips).find((x) => x.id === sel[0]); c && st().apply([{ type: "set_clip", args: { clipId: c.id, patch: { reversed: !c.reversed } } }], "倒放"); }}><ArrowLeftRight /></button>
          <button className="btn ghost icon" title="删除 Delete" disabled={!sel.length} onClick={() => { st().apply([{ type: "delete_clips", args: { clipIds: sel } }], "删除"); st().select([]); }}><Trash2 /></button>
        </div>
        <div className="sep" />
        {/* 智能分割 */}
        <div className="tl-group" role="group" aria-label="智能分割">
          <button className="btn ghost tl-smart" data-cut-entry="timeline.scenes" title="智能镜头分割：在景别 / 镜头变化的那一帧切开（选中视频或主轨全部，同步切开未锁定的对白和原声）" disabled={!!shotBusy} onClick={() => void smartSplit()}><ScanLine /> {shotBusy ? `分析中 ${Math.round((shotBusy.progress || 0) * 100)}%` : "智能分割"}</button>
          <VoiceSplit />
        </div>
        <div className="sep" />
        {/* 吸附 / 联动 / 轨道 */}
        <div className="tl-group" role="group" aria-label="吸附与联动">
          <button className={`btn ghost icon ${magnet ? "on" : ""}`} aria-pressed={magnet} title={`吸附对齐：${magnet ? "开" : "关"}（拖动时对齐片段边缘和播放头）`} onClick={() => setMagnet(!magnet)}><Magnet /></button>
          {mainTrack && (
            <button className={`btn ghost icon ${mainTrack.free ? "" : "on"}`} aria-pressed={!mainTrack.free} title={mainTrack.free ? "主轨磁吸：关（片段之间可以留空）— 点一下打开" : "主轨磁吸：开（片段首尾自动相接）— 点一下关闭"}
              onClick={() => st().apply([{ type: "set_track", args: { trackId: mainTrack.id, free: !mainTrack.free } }], mainTrack.free ? "打开主轨磁吸" : "关闭主轨磁吸")}>
              {mainTrack.free ? <Unlink2 /> : <Link2 />}
            </button>
          )}
          <div className="tl-addtrack">
            <button className={`btn ghost icon ${addOpen ? "on" : ""}`} title="新建轨道" onClick={() => setAddOpen(!addOpen)}><Plus /></button>
            {addOpen && (
              <div className="menu" onMouseLeave={() => setAddOpen(false)}>
                {([["video", "画中画轨"], ["text", "文本轨"], ["sticker", "贴纸轨"], ["effect", "特效轨"], ["audio", "音频轨"]] as const).map(([k, n]) => (
                  <button key={k} onClick={() => { st().apply([{ type: "add_track", args: { kind: k } }], `新建${n}`); setAddOpen(false); }}><Layers /> {n}</button>
                ))}
              </div>
            )}
          </div>
        </div>
        <div style={{flex:1}} />
        {selInfo && <span className="tl-selinfo" role="status">{selInfo}</span>}
        {/* 缩放 */}
        <div className="tl-group" role="group" aria-label="缩放">
          <button className="btn ghost icon" title="缩小 Ctrl+−" onClick={() => st().setZoom(pxPerSec / 1.25)}><ZoomOut /></button>
          <input type="range" aria-label="时间线缩放" min={Math.log(4)} max={Math.log(800)} step={0.01} value={Math.log(pxPerSec)} onChange={(e) => st().setZoom(Math.exp(Number(e.target.value)))} />
          <button className="btn ghost icon" title="放大 Ctrl+=" onClick={() => st().setZoom(pxPerSec * 1.25)}><ZoomIn /></button>
        </div>
      </div>
      <div className="tl-main">
        <div className="tl-heads">
          {rows.map((r) => (
            <TrackHead key={r.track.id} row={r} top={r.y - view.st} />
          ))}
        </div>
        <div
          className="tl-scroll"
          ref={scrollRef}
          onScroll={(e) => {
            const el = e.currentTarget;
            setView((v) => ({ ...v, sl: el.scrollLeft, st: el.scrollTop }));
          }}
          onWheel={onWheel}
          onDragOver={onDragOver}
          onDragLeave={() => { dropRef.current = null; dirty.current = true; }}
          onDrop={onDrop}
        >
          <div style={{ width: contentW, height: contentH, position: "absolute", left: 0, top: 0, pointerEvents: "none" }} />
          <canvas
            ref={canvasRef}
            title="拖动播放线或中键定位，靠边自动滚动。横滑或 Shift＋滚轮跟随，空白处拖动框选。"
            style={{ width: view.w, height: view.h }}
            onPointerDown={onDown}
            onPointerMove={onMove}
            onPointerCancel={() => { dragRef.current = null; dirty.current = true; }}
            onPointerUp={onUp}
            onContextMenu={(e) => {
              e.preventDefault();
              const { x, y } = local(e);
              const h = hit(x, y);
              if ("clip" in h && h.clip) {
                if (!st().selection.includes(h.clip.id)) st().select([h.clip.id]);
                setMenu({ x: e.clientX, y: e.clientY, clip: h.clip });
              }
            }}
          />
        </div>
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
          <div data-mcp-preview={batch.index} style={{position:"absolute", inset:0, zIndex:4, cursor:"progress", border:"1px dashed var(--hh-info)", pointerEvents:"auto"}}
            onContextMenu={e => e.preventDefault()}>
            <span role="status" style={{position:"absolute",right:8,top:4,padding:"3px 9px",borderRadius:6,background:"var(--hh-info-soft)",color:"var(--hh-info-text)"}}>
              临时预览 · {batch.index}/{batch.total}
              <button className="btn" onClick={() => st().planAction(batch.batch, paused ? "resume" : "pause")}>{paused ? "继续" : "暂停"}</button>
              <button className="btn" title="撤回整组临时预览" onClick={() => st().planAction(batch.batch, "stop")}>停止</button>
            </span>
          </div>
        )}
        <div className="tl-cursors" style={{ left: HEAD_W }}>
          {Object.values(cursors).map((c, i, all) => (
            <CursorSprite key={c.key} c={c} stack={all.slice(0,i).filter(other => other.trackId === c.trackId && Math.abs(xOf(other.atUs)-xOf(c.atUs)) < 100).length} rows={rows} x={xOf(c.atUs)} scrollTop={view.st} />
          ))}
        </div>
      </div>
      {menu && (
        <div className="menu" style={{ left: menu.x, top: menu.y }} onMouseLeave={() => setMenu(null)}>
          <button data-cut-entry="timeline.menu.split" onClick={() => { tool(keyOps.split(project, [menu.clip.id], st().playheadUs), "分割"); setMenu(null); }}><Scissors /> 分割<kbd>Ctrl+B</kbd></button>
          <button onClick={() => { st().copyClips(st().selection); setMenu(null); }}><Copy /> 复制<kbd>Ctrl+C</kbd></button>
          <button disabled={!clipboard.length} onClick={() => { st().pasteClips(); setMenu(null); }}><ClipboardPaste /> 粘贴到播放头<kbd>Ctrl+V</kbd></button>
          <button onClick={() => { st().apply([{ type: "duplicate_clip", args: { clipId: menu.clip.id } }], "复制"); setMenu(null); }}><CopyPlus /> 复制一份<kbd>Ctrl+D</kbd></button>
          {menu.clip.kind !== "audio" && (
            <button onClick={() => { st().apply([{ type: "move_clip", args: { clipId: menu.clip.id, startUs: menu.clip.startUs, newTrack: true } }], "移到画中画轨"); setMenu(null); }}><Layers /> {menu.clip.kind === "video" || menu.clip.kind === "image" || menu.clip.kind === "solid" ? "移到新画中画轨" : "移到新轨道"}</button>
          )}
          {menu.clip.kind==="video" && project.media.some(m=>m.id===menu.clip.mediaId&&m.hasAudio) && <button onClick={()=>{void st().apply([{type:"detach_audio",args:{clipId:menu.clip.id}}],"分离原声");setMenu(null)}}><VolumeX/> 分离原声</button>}
          {menu.clip.kind === "video" && <button disabled={!!shotBusy} data-cut-entry="timeline.menu.scenes" onClick={() => { void smartSplit(sel.includes(menu.clip.id) ? sel : [menu.clip.id]); setMenu(null); }}><ScanLine /> 智能镜头分割</button>}
          {menu.clip.mediaId && <button onClick={() => { st().apply([{ type: "freeze_frame", args: { clipId: menu.clip.id, atUs: st().playheadUs } }], "定格"); setMenu(null); }}><Snowflake /> 定格</button>}
          <button className="danger" onClick={() => { st().apply([{ type: "delete_clips", args: { clipIds: st().selection } }], "删除"); st().select([]); setMenu(null); }}><Trash2 /> 删除<kbd>Del</kbd></button>
        </div>
      )}
    </div>
  );
}

function TrackHead({ row, top }: { row: Row; top: number }) {
  const apply = useCut((s) => s.apply);
  const t = row.track;
  const set = (k: string, v: boolean, label: string) => apply([{ type: "set_track", args: { trackId: t.id, [k]: v } }], label);
  if (t.id === TRANS_ROW) {
    return <div className="tl-head lane trk-other" style={{ top, height: row.h }}><span className="bar" /><span className="nm">转场</span></div>;
  }
  return (
    <div className={`tl-head trk-${trackCat(t)} ${t.main ? "main" : ""}`} style={{ top, height: row.h }}>
      <span className="bar" />
      <span className="nm" title={t.name}>{t.name}</span>
      {!t.main && <button title={t.locked?"解锁后删除轨道":"删除轨道"} disabled={t.locked} onClick={async()=>{
        const before=useCut.getState().project;
        if (!before || !(await ask({title:"删除轨道「"+t.name+"」？",body:"将移除轨道及其中 "+t.clips.length+" 个片段，保留源文件。可撤销。",ok:"删除轨道",danger:true}))) return;
        const state=useCut.getState();
        if (before.id!==state.project?.id || before.rev!==state.project.rev) return state.toast("工程已变化，请重新确认","info");
        if(await apply([{type:"delete_track",args:{trackId:t.id}}],"删除轨道")) {
          const removed=new Set(t.clips.map(c=>c.id));
          state.select(useCut.getState().selection.filter(id=>!removed.has(id)));
        }
      }}><Trash2 /></button>}
      <button className={t.locked ? "on" : ""} title="锁定" onClick={() => set("locked", !t.locked, "锁定轨道")}>{t.locked ? <Lock /> : <Unlock />}</button>
      {t.kind !== "audio" && <button className={t.hidden ? "on" : ""} title="隐藏" onClick={() => set("hidden", !t.hidden, "隐藏轨道")}>{t.hidden ? <EyeOff /> : <Eye />}</button>}
      {t.kind !== "text" && t.kind !== "sticker" && t.kind !== "effect" && <button className={t.muted ? "on" : ""} title="静音" onClick={() => set("muted", !t.muted, "静音轨道")}>{t.muted ? <VolumeX /> : <Volume2 />}</button>}
    </div>
  );
}

function CursorSprite({ c, rows, x, scrollTop, stack }: { stack: number; c: LiveCursor; rows: Row[]; x: number; scrollTop: number }) {
  const row = rows.find((r) => r.track.id === c.trackId) || rows.find((r) => r.track.main) || rows[0];
  const y = (row ? row.y + row.h / 2 : 60) - scrollTop;
  return (
    <div className={`lc ${c.state}`} style={{ transitionDuration:"110ms", transform: `translate(${Math.round(x)}px, ${Math.round(y)}px)`, ["--c" as any]: c.color }}>
      <div className="ring" key={c.ts} />
      <svg viewBox="0 0 24 24">
        <path d="M3 2 L20 11 L12.5 13 L9.5 21 Z" fill={c.color} stroke="#fff" strokeWidth="1.4" strokeLinejoin="round" />
        <circle cx="16" cy="18" r="3" fill="#fff" opacity="0.9" />
      </svg>
      <span className="tag" style={{ top: 16 + stack*23, maxWidth: 205, overflow:"hidden", textOverflow:"ellipsis" }}>{c.who}<small>{c.label}</small></span>
    </div>
  );
}

// ---------- 片段绘制 ----------
function drawClip(ctx: CanvasRenderingContext2D, p: Project, c: Clip, r: Row, x: number, w: number, selected: boolean, dim: boolean, beats?: number[]) {
  const y = r.y + 2, h = r.h - 4;
  if (x > ctx.canvas.width || x + w < -10) return;
  const P = pal();
  const cat = r.track.id === TRANS_ROW ? "sfx" : trackCat(r.track);
  const tint = catColor(cat, P);
  const pictured = c.kind === "video" || c.kind === "image" || c.kind === "freeze";
  ctx.save();
  if (dim) ctx.globalAlpha *= 0.45;
  rr(ctx, x, y, w, h, 7);
  ctx.fillStyle = c.kind === "solid" ? c.color || P.surface2 : pictured && cat !== "voice" ? P.surface2 : alpha(tint, cat === "subtitle" ? 0.22 : cat === "other" ? 0.16 : 0.14);
  ctx.fill();
  ctx.save();
  ctx.clip();
  const m = c.mediaId ? p.media.find((mm) => mm.id === c.mediaId) : undefined;
  const ppx = w / Math.max(1, c.durationUs);
  if (m && (c.kind === "video" || c.kind === "freeze" || c.kind === "image")) {
    const ar = m.width && m.height ? m.width / m.height : 16 / 9;
    const tw = Math.max(20, h * ar);
    const startTile = Math.max(0, Math.floor(-x / tw));
    for (let i = startTile; x + i * tw < x + w && x + i * tw < ctx.canvas.width; i++) {
      const tx = x + i * tw;
      const t = c.kind === "image" ? 0 : c.kind === "freeze" ? c.inUs : srcAt(c, (tx - x + tw / 2) / ppx);
      const im = thumb(p.id, m.id, Math.min(t, Math.max(0, m.durationUs - US / 10)));
      if (im) ctx.drawImage(im, tx, y, tw, h);
    }
    ctx.fillStyle = "rgba(0,0,0,0.18)";
    ctx.fillRect(x, y, w, h);
  }
  if (m && (c.kind === "audio" || (c.kind === "video" && m.hasAudio && r.track.kind === "audio"))) {
    const peaks = wave(p.id, m.id);
    if (peaks && peaks.length) {
      ctx.fillStyle = alpha(cat === "main" || cat === "other" || cat === "subtitle" ? P.voice : tint, 0.85);
      const mid = y + h / 2 + 4;
      const amp = (h - 14) / 2;
      for (let px = Math.max(0, Math.floor(-x)); px < w && x + px < ctx.canvas.width; px += 2) {
        const srcUs = srcAt(c, px / ppx);
        const v = peaks[Math.floor((srcUs / US) * 50)] || 0;
        const hh = Math.max(1, v * amp * Math.min(2, c.volume));
        ctx.fillRect(x + px, mid - hh, 1.4, hh * 2);
      }
    }
  }
  // 音乐轨：素材分析出的节拍点（片段顶部的小刻度）
  if (beats && cat === "music" && !c.ramp && !c.reversed && w > 20) {
    const sp = c.speed || 1;
    ctx.fillStyle = alpha(P.text, 0.8);
    for (const b of beats) {
      const off = (b - c.inUs) / sp;
      if (off < 0 || off > c.durationUs) continue;
      const bx = x + off * ppx;
      if (bx < 0 || bx > ctx.canvas.width) continue;
      ctx.fillRect(Math.round(bx), y + 1, 2, 6);
    }
  }
  // 文字
  ctx.font = '600 11px "Inter Variable","Noto Sans SC Variable","Microsoft YaHei UI",sans-serif';
  ctx.textBaseline = "top";
  const label = c.kind === "text" || c.kind === "caption" ? c.text || "" : c.kind === "solid" ? "色块" : c.kind === "freeze" ? "定格" : c.kind === "effect" || c.kind === "transition" ? `✦ ${c.name || ""}` : m?.name || c.name || "";
  ctx.fillStyle = "rgba(0,0,0,0.35)";
  const lw = Math.min(w - 8, ctx.measureText(label).width + 10);
  if (lw > 12 && h > 26) {
    rr(ctx, x + 4, y + 3, lw, 16, 4);
    ctx.fill();
  }
  ctx.fillStyle = P.text;
  if (h >= 20) ctx.fillText(label, x + 9, y + (h > 26 ? 5 : (h - 11) / 2), Math.max(0, w - 16));
  // 角标：变速 / 倒放 / 特效
  const badges: string[] = [];
  if (c.ramp) badges.push("曲线");
  else if (c.speed && Math.abs(c.speed - 1) > 0.001) badges.push(`${c.speed.toFixed(1)}x`);
  if (c.reversed) badges.push("倒放");
  if (c.grade?.look) badges.push("滤镜");
  if (c.effects?.length) badges.push("特效");
  if (badges.length && h > 40 && w > 60) {
    ctx.font = '600 10px "Inter Variable","Noto Sans SC Variable",sans-serif';
    let bx = x + w - 6;
    for (const b of badges.reverse()) {
      const bw = ctx.measureText(b).width + 8;
      bx -= bw;
      ctx.fillStyle = alpha(P.accent, 0.9);
      rr(ctx, bx, y + h - 17, bw, 14, 4);
      ctx.fill();
      ctx.fillStyle = P.onAccent;
      ctx.fillText(b, bx + 4, y + h - 15);
      bx -= 3;
    }
  }
  // 淡入淡出
  if (c.fadeInUs) {
    ctx.fillStyle = "rgba(0,0,0,0.35)";
    ctx.beginPath();
    ctx.moveTo(x, y);
    ctx.lineTo(x + c.fadeInUs * ppx, y);
    ctx.lineTo(x, y + h);
    ctx.fill();
  }
  if (c.fadeOutUs) {
    ctx.fillStyle = "rgba(0,0,0,0.35)";
    ctx.beginPath();
    ctx.moveTo(x + w, y);
    ctx.lineTo(x + w - c.fadeOutUs * ppx, y);
    ctx.lineTo(x + w, y + h);
    ctx.fill();
  }
  // 关键帧：片段底部的小菱形（同一时刻多个属性只画一个）
  if (c.keyframes?.length && h > 24) {
    const ky = y + h - 6;
    ctx.fillStyle = selected ? P.text : alpha(P.text, 0.75);
    ctx.strokeStyle = P.accent;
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
  // 边框
  rr(ctx, x + 0.5, y + 0.5, w - 1, h - 1, 7);
  if (selected) {
    // 选中：花花金描边
    ctx.strokeStyle = P.accent;
    ctx.lineWidth = 2;
    ctx.stroke();
    // 修剪把手
    ctx.fillStyle = P.accent;
    rr(ctx, x + 1, y + h / 2 - 9, 4, 18, 2);
    ctx.fill();
    rr(ctx, x + w - 5, y + h / 2 - 9, 4, 18, 2);
    ctx.fill();
  } else {
    ctx.strokeStyle = pictured && cat !== "voice" ? alpha(P.text, 0.12) : alpha(tint, 0.45);
    ctx.lineWidth = 1;
    ctx.stroke();
  }
  // 转场标记
  if (c.transitionIn && c.kind !== "transition") {
    ctx.fillStyle = P.accent;
    ctx.shadowColor = P.accent;
    ctx.shadowBlur = 8;
    ctx.beginPath();
    const cy = y + h / 2;
    ctx.moveTo(x - 6, cy - 6);
    ctx.lineTo(x + 6, cy + 6);
    ctx.lineTo(x + 6, cy - 6);
    ctx.lineTo(x - 6, cy + 6);
    ctx.closePath();
    ctx.fill();
    ctx.shadowBlur = 0;
  }
  ctx.restore();
}
