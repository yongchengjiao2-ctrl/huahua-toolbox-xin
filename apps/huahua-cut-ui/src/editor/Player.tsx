import { useKeys } from "./Shortcuts";
import { ChevronDown, Maximize2, Minimize2, Pause, Play, StepBack, StepForward } from "lucide-react";
import { RATIOS, ratioLabel } from "@/home/NewWizard";
import { useCallback, useEffect, useRef, useState } from "react";
import { mediaUrl } from "@/lib/api";
import { landIn, shownProject, timelineEnd, useCut } from "@/lib/store";
import { ahead, follow } from "./crew/state";
import { insideOf, isCompound, tracksEnd } from "@/lib/compound";
import type { Clip, Compound, Project, Track } from "@/lib/types";
import { tc, US } from "@/lib/util";
import { Popover } from "@hh/ui";
import { MenuKeys } from "./ContextMenu";
import { PaneGrip } from "./Panes";
import { STAGE_PAD } from "@/lib/layout";
import { animClamped, speedAt, srcAt } from "./anim";
import { withAnim } from "./clipanim";
import { mixGain } from "./mix";
import { clockWait, followClock } from "./sound/follow";
import { askReverse, reversedFile, reverseSay, useReverse } from "./sound/reverse";
import { levelAt, setLoud } from "./sound/level";
import { duckSpans } from "./mixSpans";
import { gradeCss } from "./looks";
import { before, drawTransition, transitionAt, visibleAt } from "./joins";
import { drawText } from "./textdraw";
import { drawnSize, shownAt } from "./stage/geometry";
import { useLive, withLive } from "./stage/live";
import { PREVIEW_BIG, stageBusy, StageLayer } from "./stage/StageLayer";
import { drawMasked } from "./mask/draw";
import { MaskOverlay } from "./mask/MaskOverlay";

type El = HTMLVideoElement | HTMLAudioElement;

const drop = (el: El) => { el.pause(); el.removeAttribute("src"); el.load(); };

/** 每个片段一个媒体元素，按时间线时钟同步 */
class Pool {
  els = new Map<string, El>();
  imgs = new Map<string, HTMLImageElement>();
  /** 复合片段里面画在这上面 */
  sheets = new Map<string, HTMLCanvasElement>();
  sheet(id: string, w: number, h: number) {
    let cv = this.sheets.get(id);
    if (!cv) this.sheets.set(id, (cv = document.createElement("canvas")));
    if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; }
    return cv;
  }
  /** 提前读好、还没有主人的视频。浏览器对引擎最多同时开 6 条连接，留多了正要看的反而读不进来：最多 3 个，3 秒没用上就放掉 */
  spare = new Map<string, { el: El; born: number }>();
  ready(src: string, at: number) {
    if (this.spare.has(src)) return;
    const el = document.createElement("video");
    el.preload = "auto";
    el.muted = true;
    el.playsInline = true;
    el.src = src;
    el.addEventListener("loadedmetadata", () => { if (Math.abs(el.currentTime - at) > 0.02) el.currentTime = at; }, { once: true });
    this.spare.set(src, { el, born: performance.now() });
    this.trim();
  }
  trim(keep = 3) {
    for (const [k, old] of this.spare) if (this.spare.size > keep || performance.now() - old.born > 3000) { this.spare.delete(k); drop(old.el); }
  }
  get(pid: string, clip: Clip, kind: "video" | "audio", file?: string): El {
    let el = this.els.get(clip.id);
    const src = file || mediaUrl(pid, clip.mediaId!);
    if (!el || el.getAttribute("src") !== src) {
      el?.pause();
      const kept = kind === "video" ? this.spare.get(src)?.el : undefined;
      if (kept) this.spare.delete(src);
      el = kept || document.createElement(kind);
      el.preload = "auto";
      if (!kept) el.src = src;
      (el as HTMLVideoElement).playsInline = true;
      this.els.set(clip.id, el);
    }
    return el;
  }
  img(pid: string, mediaId: string) {
    let im = this.imgs.get(mediaId);
    const src = mediaUrl(pid, mediaId);
    if (!im || im.getAttribute("src") !== src) {
      im = new Image();
      im.src = src;
      this.imgs.set(mediaId, im);
    }
    return im;
  }
  sweep(alive: Set<string>) {
    for (const [id, el] of this.els) if (!alive.has(id)) { el.pause(); el.removeAttribute("src"); el.load(); this.els.delete(id); }
    for (const id of this.sheets.keys()) if (!alive.has(id)) this.sheets.delete(id);
  }
  pauseExcept(active: Set<string>) {
    for (const [id, el] of this.els) if (!active.has(id) && !el.paused) el.pause();
  }
}

/** 时间线 t 对应的素材秒数（曲线变速、倒放与导出同一套映射） */
type At = (t: number) => number;
function srcTime(c: Clip, t: number, at?: At): number {
  if (at) return at(t); // 倒放文件里的时刻
  if (c.kind === "freeze") return c.inUs / US;
  return srcAt(c, t - c.startUs) / US;
}

/** 出点之后接着播（转场垫底，不出声）；素材播完就停在最后一帧 */
function syncTail(el: El, c: Clip, t: number, playing: boolean, rate = 1, at?: At) {
  const last = Math.max(0, (Number.isFinite(el.duration) ? el.duration : Infinity) - 0.04);
  if (el.readyState > 0 && (el.ended || srcTime(c, t, at) >= last)) {
    el.muted = true;
    if (!el.paused) el.pause();
    if (!el.seeking && Math.abs(el.currentTime - last) > 0.1) el.currentTime = last;
    return;
  }
  sync(el, c, t, playing, true, 0, rate, at);
}

/** mix：整轨音量、独奏、人声处压低合起来的倍数，与导出同一套算法。k：外面的复合片段又快放了多少倍；at：正在播倒放文件 */
function sync(el: El, c: Clip, t: number, playing: boolean, muted: boolean, mix: number, k = 1, at?: At) {
  const want = srcTime(c, t, at);
  const canPlay = playing && c.kind !== "freeze";
  el.muted = muted;
  setLoud(el, levelAt(c, t - c.startUs) * mix);
  if (el.seeking) { if(!canPlay && !el.paused)el.pause(); return; }
  if (el.readyState===0) return;
  if (canPlay) {
    followClock(el, want, speedAt(c, t - c.startUs) * k); // 曲线变速逐帧调速
    if (el.paused && !(el.ended && want >= el.duration - 0.1)) el.play().catch(() => undefined); // 素材正好播完：不能再点播放，会从头响一下
  } else {
    if (!el.paused) el.pause();
    if (Math.abs(el.currentTime - want) > 0.02) el.currentTime = Math.max(0, want);
  }
}


const BLEND: Record<string, GlobalCompositeOperation> = { multiply: "multiply", screen: "screen", overlay: "overlay", lighten: "lighten", darken: "darken", add: "lighter" };

/** 锐化：canvas 没有原生锐化，用文档里的 SVG 卷积滤镜（强度分 10 档），与导出的 unsharp 接近 */
function sharpenFilter(v: number): string {
  const lvl = Math.max(1, Math.min(10, Math.round(v * 10)));
  const id = `hh-sharpen-${lvl}`;
  if (!document.getElementById(id)) {
    let svg = document.getElementById("hh-fx-svg") as SVGSVGElement | null;
    if (!svg) {
      svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      svg.id = "hh-fx-svg";
      svg.setAttribute("width", "0");
      svg.setAttribute("height", "0");
      svg.style.position = "absolute";
      document.body.appendChild(svg);
    }
    const a = (lvl / 10) * 0.6;
    svg.insertAdjacentHTML("beforeend", `<filter id="${id}"><feConvolveMatrix order="3" preserveAlpha="true" kernelMatrix="0 ${-a} 0 ${-a} ${1 + 4 * a} ${-a} 0 ${-a} 0"/></filter>`);
  }
  return `url(#${id})`;
}

/** 暗角：与 FFmpeg vignette 同一条曲线（角度 = 0.2 + 0.9 × 强度，亮度 × cos⁴），按半对角线归一化 */
function drawVignette(ctx: CanvasRenderingContext2D, w: number, h: number, v: number) {
  const ang = 0.2 + v * 0.9;
  const R = Math.hypot(w, h) / 2;
  const g = ctx.createRadialGradient(0, 0, 0, 0, 0, R);
  for (let i = 0; i <= 8; i++) {
    const d = i / 8;
    const f = Math.pow(Math.cos(Math.min(Math.PI / 2, ang * d)), 4);
    g.addColorStop(d, `rgba(0,0,0,${(1 - f).toFixed(3)})`);
  }
  ctx.fillStyle = g;
  ctx.fillRect(-w / 2, -h / 2, w, h);
}

function drawBackdrop(ctx: CanvasRenderingContext2D, src: CanvasImageSource | null, sw0: number, sh0: number, c: Clip, W: number, H: number) {
  const bg = c.background;
  if (!bg || c.kind === "solid") return;
  const { sx, sy, sw, sh } = cropRect(src, sw0, sh0, c);
  ctx.save();
  if (bg.kind === "color") {
    ctx.fillStyle = bg.color || "#000";
    ctx.fillRect(0, 0, W, H);
  } else if (src && sw && sh) {
    const k = Math.max(W / sw, H / sh);
    ctx.filter = `blur(${((bg.blur ?? 0.5) * H) / 20}px)`;
    ctx.drawImage(src, sx, sy, sw, sh, (W - sw * k) / 2, (H - sh * k) / 2, sw * k, sh * k);
  }
  ctx.restore();
}

/** 裁剪：源矩形 */
function cropRect(src: CanvasImageSource | null, sw0: number, sh0: number, c: Clip) {
  const cr = src && c.crop ? c.crop : null;
  return cr ? { sx: sw0 * cr.l, sy: sh0 * cr.t, sw: sw0 * (1 - cr.l - cr.r), sh: sh0 * (1 - cr.t - cr.b) } : { sx: 0, sy: 0, sw: sw0, sh: sh0 };
}

function drawVisual(ctx: CanvasRenderingContext2D, src: CanvasImageSource | null, sw0: number, sh0: number, c0: Clip, t: number, W: number, H: number, color?: string) {
  if (c0.mask) return drawMasked(ctx, c0, t, W, H, cropRect(src, sw0, sh0, c0), (g, plain) => drawVisual(g, src, sw0, sh0, plain, t, W, H, color));
  const c = withAnim(c0); // 入场 / 出场 / 组合动画按关键帧求值，与导出一致
  const local = t - c.startUs;
  const kv = (p: string) => animClamped(c, p, local); // 关键帧
  const tr = { ...c.transform, x: kv("x"), y: kv("y"), scale: kv("scale"), rotation: kv("rotation"), opacity: kv("opacity") };
  const { sx, sy, sw, sh } = cropRect(src, sw0, sh0, c);
  ctx.save();
  let alpha = tr.opacity;
  let extraScale = 1;
  let jitter = 0;
  const fx = new Set(c.effects || []);
  if (fx.has("pulse")) extraScale *= 1 + 0.04 * Math.abs(Math.sin((t / US) * Math.PI * 2));
  if (fx.has("shake")) jitter = Math.max(jitter, 0.012);
  ctx.globalAlpha = alpha;
  if (c.blend && BLEND[c.blend]) ctx.globalCompositeOperation = BLEND[c.blend];
  const filters = [gradeCss(c.grade)];
  if (c.grade?.sharpen) filters.push(sharpenFilter(c.grade.sharpen));
  if (fx.has("blur")) filters.push("blur(6px)");
  ctx.filter = filters.filter(Boolean).join(" ") || "none";
  const ox = jitter ? (Math.random() - 0.5) * jitter * W : 0;
  const oy = jitter ? (Math.random() - 0.5) * jitter * H : 0;
  ctx.translate(W / 2 + tr.x * W / 2 + ox, H / 2 - tr.y * H / 2 + oy);
  ctx.rotate((tr.rotation * Math.PI) / 180);
  const fit = src && sw && sh ? Math.min(W / sw, H / sh) : 1;
  const s = fit * tr.scale * extraScale;
  ctx.scale(tr.flipX ? -s : s, tr.flipY ? -s : s);
  if (fx.has("glow")) {
    ctx.shadowColor = "rgba(255,95,162,0.9)";
    ctx.shadowBlur = 40;
  }
  if (src && sw) {
    ctx.drawImage(src, sx, sy, sw, sh, -sw / 2, -sh / 2, sw, sh);
    if (fx.has("rgb")) {
      ctx.globalCompositeOperation = "lighter";
      ctx.globalAlpha = alpha * 0.35;
      ctx.drawImage(src, sx, sy, sw, sh, -sw / 2 + 6 / s, -sh / 2, sw, sh);
      ctx.globalCompositeOperation = "source-over";
    }
    if (c.grade?.vignette) {
      ctx.filter = "none";
      ctx.shadowColor = "transparent";
      ctx.globalCompositeOperation = "source-over";
      ctx.globalAlpha = alpha;
      drawVignette(ctx, sw, sh, c.grade.vignette);
    }
  } else if (color) {
    ctx.fillStyle = color;
    ctx.fillRect(-W / 2, -H / 2, W, H);
    if (c.grade?.vignette) {
      ctx.filter = "none";
      drawVignette(ctx, W, H, c.grade.vignette);
    }
  }
  ctx.restore();
  if (fx.has("vignette")) {
    const g = ctx.createRadialGradient(W / 2, H / 2, Math.min(W, H) * 0.3, W / 2, H / 2, Math.max(W, H) * 0.75);
    g.addColorStop(0, "rgba(0,0,0,0)");
    g.addColorStop(1, "rgba(0,0,0,0.7)");
    ctx.fillStyle = g;
    ctx.fillRect(0, 0, W, H);
  }
  if (fx.has("grain")) {
    ctx.fillStyle = "rgba(255,255,255,0.06)";
    for (let i = 0; i < 300; i++) ctx.fillRect(Math.random() * W, Math.random() * H, 1.5, 1.5);
  }
}

function active(track: Track, t: number) {
  return track.clips.filter((c) => t >= c.startUs && t < c.startUs + c.durationUs);
}

// 特效轨：把已经画好的整幅画面加特效（与导出 frameEffectChain 对应）
let fxCanvas: HTMLCanvasElement | null = null;
let chCanvas: HTMLCanvasElement | null = null;
function applyFrameFx(ctx: CanvasRenderingContext2D, effects: string[], sec: number, W: number, H: number, clear = false) {
  const cv = ctx.canvas;
  const soft = ctx.globalCompositeOperation; // 复合片段里面：换掉原来的画面，透明的地方不上色
  if (!fxCanvas) fxCanvas = document.createElement("canvas");
  if (fxCanvas.width !== cv.width || fxCanvas.height !== cv.height) { fxCanvas.width = cv.width; fxCanvas.height = cv.height; }
  for (const f of effects) {
    const snap = fxCanvas.getContext("2d")!;
    snap.setTransform(1, 0, 0, 1, 0, 0);
    snap.clearRect(0, 0, cv.width, cv.height);
    snap.drawImage(cv, 0, 0);
    ctx.save();
    if (clear && f !== "grain" && f !== "vignette") ctx.clearRect(0, 0, W, H);
    const draw = (filter = "none", dx = 0, dy = 0, k = 1) => {
      ctx.filter = filter;
      ctx.drawImage(fxCanvas!, 0, 0, cv.width, cv.height, dx + (W - W * k) / 2, dy + (H - H * k) / 2, W * k, H * k);
      ctx.filter = "none";
    };
    switch (f) {
      case "blur": draw(`blur(${(H / 60).toFixed(1)}px)`); break;
      case "glow": draw("brightness(1.08) contrast(1.05) saturate(1.3)"); break;
      case "shake": draw("none", Math.sin(sec * 37) * W * 0.03, Math.cos(sec * 29) * H * 0.03, 1.06); break;
      case "pulse": draw("none", 0, 0, 1 + 0.05 * Math.abs(Math.sin(Math.PI * sec))); break;
      case "rgb":
      case "glitch": {
        // 三个通道分别左右错开：每个通道先乘上纯色只留该通道，再相加
        const d = Math.max(3, H / 180) * (f === "glitch" ? 2 : 1);
        if (!chCanvas) chCanvas = document.createElement("canvas");
        chCanvas.width = cv.width; chCanvas.height = cv.height;
        const ch = chCanvas.getContext("2d")!;
        ctx.fillStyle = "#000"; ctx.fillRect(0, 0, W, H);
        for (const [col, dx] of [["#f00", -d], ["#0f0", 0], ["#00f", d]] as [string, number][]) {
          ch.globalCompositeOperation = "source-over";
          ch.drawImage(fxCanvas, 0, 0);
          ch.globalCompositeOperation = "multiply";
          ch.fillStyle = col; ch.fillRect(0, 0, cv.width, cv.height);
          ctx.globalCompositeOperation = "lighter";
          ctx.drawImage(chCanvas, 0, 0, cv.width, cv.height, dx, 0, W, H);
        }
        ctx.globalCompositeOperation = clear ? "destination-in" : soft;
        if (clear) ctx.drawImage(fxCanvas, 0, 0, cv.width, cv.height, 0, 0, W, H);
        ctx.globalCompositeOperation = soft;
        break;
      }
      case "grain": break;
      case "vignette": break;
    }
    if (clear) ctx.globalCompositeOperation = "source-atop";
    if (f === "vignette") {
      const g = ctx.createRadialGradient(W / 2, H / 2, Math.min(W, H) * 0.3, W / 2, H / 2, Math.hypot(W, H) / 2);
      g.addColorStop(0, "rgba(0,0,0,0)");
      g.addColorStop(1, "rgba(0,0,0,0.75)");
      ctx.fillStyle = g; ctx.fillRect(0, 0, W, H);
    }
    if (f === "grain" || f === "glitch") {
      ctx.globalAlpha = 0.18;
      for (let i = 0; i < 900; i++) {
        ctx.fillStyle = Math.random() < 0.5 ? "#fff" : "#000";
        ctx.fillRect(Math.random() * W, Math.random() * H, 1.5, 1.5);
      }
    }
    ctx.restore();
  }
}

/** 从外面的复合片段带进来的：声音倍数、快放倍数、能不能边放边走（定格时不走） */
interface Outer { gain: number; rate: number; runs: boolean; muted: boolean; /** 里面的时间正在往回走 */ back: boolean }
const TOP: Outer = { gain: 1, rate: 1, runs: true, muted: false, back: false };
interface Seen { live: Set<string>; alive: Set<string>; pending: boolean }

function render(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, t: number, playing: boolean, W: number, H: number, saved: Project) {
  ctx.fillStyle = "#000";
  ctx.fillRect(0, 0, W, H);
  const seen: Seen = { live: new Set(), alive: new Set(), pending: false };
  paintTracks(ctx, pool, p, t, playing, W, H, duckSpans(saved), seen, TOP); // 人声区间由引擎按工程算，临时时间线沿用
  pool.pauseExcept(seen.live);
  return seen;
}

const keepAlive = (c: Clip, alive: Set<string>) => {
  alive.add(c.id);
  if (c.compound) for (const t of c.compound.tracks) for (const x of t.clips) keepAlive(x, alive);
};

/** 快播到的一段：先把画面跳到它的开头，接上时不停顿 */
function warm(pool: Pool, p: Project, c: Clip, from: number, outerBack = false) {
  const back = outerBack !== !!c.reversed;
  if (isCompound(c)) {
    const at = srcAt(c, from - c.startUs) - (back ? 1 : 0);
    for (const t of c.compound.tracks) if (t.kind === "video" || t.kind === "audio") for (const x of t.clips) if (at >= x.startUs && at < x.startUs + x.durationUs) warm(pool, p, x, at, back);
    return;
  }
  if (!c.mediaId || (c.kind !== "video" && c.kind !== "audio")) return;
  const file = back ? reversedFile(p, c) : undefined, el = pool.get(p.id, c, c.kind, file?.src), first = srcTime(c, from, file?.at);
  if (!el.seeking && el.readyState >= 1 && Math.abs(el.currentTime - first) > 0.02) el.currentTime = Math.max(0, first);
}

/** 画一条时间线在 t 时刻的样子，并对好声音。复合片段里面也走这里，画在一张透明的画布上 */
function paintTracks(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, t: number, playing: boolean, W: number, H: number, spans: ReturnType<typeof duckSpans>, seen: Seen, outer: Outer) {
  const clear = outer !== TOP;
  // 轨道数组从上到下；绘制从下往上（主轨先画，文本最后）
  for (let i = p.tracks.length - 1; i >= 0; i--) {
    const tr = p.tracks[i];
    for (const c of tr.clips) {
      if (c.startUs + c.durationUs >= t - 500000 && c.startUs <= t + 1500000) keepAlive(c, seen.alive);
    }
    if (tr.hidden && tr.kind !== "audio") continue;
    if (playing && (tr.kind === "video" || tr.kind === "audio")) {
      const next = outer.back ? tr.clips.findLast((c) => c.startUs + c.durationUs <= t && c.startUs + c.durationUs >= t - 1200000) : tr.clips.find((c) => c.startUs > t && c.startUs <= t + 1200000);
      if (next) warm(pool, p, next, outer.back ? next.startUs + next.durationUs - 1 : next.startUs, outer.back);
    }
    if (tr.kind === "effect") {
      for (const c of active(tr, t)) if (c.effects?.length) applyFrameFx(ctx, c.effects, t / US, W, H, clear);
      continue;
    }
    // 背景填充 → 片段；有入场转场时合成过渡画面，紧挨着上一段时背景也跟着转场出现
    const paint = (src: CanvasImageSource | null, sw: number, sh: number, c: Clip, color?: string) => {
      if (src) drawnSize.set(c.id, [sw, sh]); // 选框按实际画出来的大小算
      const k = transitionAt(c, t), join = k !== null && !!before(tr, c);
      if (!join) drawBackdrop(ctx, src, sw, sh, c, W, H);
      const draw = () => {
        if (join) drawBackdrop(ctx, src, sw, sh, c, W, H);
        drawVisual(ctx, src, sw, sh, c, t, W, H, color);
      };
      if (k === null) draw();
      else drawTransition(ctx, c.transitionIn!.kind, k, draw, clear);
    };
    for (const c of visibleAt(tr, t)) {
      seen.live.add(c.id);
      const tail = t >= c.startUs + c.durationUs, back = outer.back !== !!c.reversed;
      const file = back ? reversedFile(p, c) : undefined, runs = playing && outer.runs && (!back || !!file);
      if (isCompound(c) || (c.kind === "freeze" && c.compound)) {
        const cv = paintInside(ctx, pool, p, tr, c as Clip & { compound: Compound }, t, playing, tail, spans, seen, outer, W, H);
        if (cv) paint(cv, cv.width, cv.height, c);
      } else if (c.kind === "audio") {
        const el = pool.get(p.id, c, "audio", file?.src);
        sync(el, c, t, runs, !!tr.muted || outer.muted || (back && !file), mixGain(p, tr, c, t, spans(c)) * outer.gain, outer.rate, file?.at);
      } else if (c.kind === "video" || c.kind === "freeze") {
        const el = pool.get(p.id, c, "video", file?.src) as HTMLVideoElement;
        const m = p.media.find((x) => x.id === c.mediaId);
        if (tail) syncTail(el, c, t, runs, outer.rate, file?.at);
        else sync(el, c, t, runs, !!tr.muted || outer.muted || c.kind === "freeze" || !m?.hasAudio, mixGain(p, tr, c, t, spans(c)) * outer.gain, outer.rate, file?.at);
        if (!el.seeking && el.readyState >= 2 && el.videoWidth>0) paint(el, el.videoWidth, el.videoHeight, c);
        else if (!el.error) seen.pending = true; // 这一帧还没解出来（暂停 / 拖动后正在跳转）
      } else if (c.kind === "image") {
        const im = pool.img(p.id, c.mediaId!);
        if (im.complete && im.naturalWidth) paint(im, im.naturalWidth, im.naturalHeight, c);
      } else if (c.kind === "solid") {
        paint(null, 0, 0, c, c.color || "#000");
      } else if (c.kind === "text" || c.kind === "caption") {
        if (useLive.getState().editing !== c.id) drawText(ctx, c, t, W, H);
      }
    }
  }
}

/** 复合片段此刻里面的画面；声音按外面的音量、快慢一起播。纯声音的不返回画面 */
function paintInside(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, tr: Track, c: Clip & { compound: Compound }, t: number, playing: boolean, tail: boolean, spans: ReturnType<typeof duckSpans>, seen: Seen, outer: Outer, W: number, H: number) {
  const sub = insideOf(p, c), local = t - c.startUs, still = c.kind === "freeze", last = tracksEnd(sub.tracks) - US / (p.fps || 30) / 2;
  const at = Math.max(0, Math.min(last, still ? c.inUs : srcAt(c, local)));
  const scale = ctx.getTransform().a || 1, w = W * (sub.width / p.width), h = H * (sub.height / p.height);
  const cv = pool.sheet(c.id, Math.max(2, Math.round(w * scale)), Math.max(2, Math.round(h * scale)));
  const g = cv.getContext("2d")!;
  g.setTransform(1, 0, 0, 1, 0, 0);
  g.clearRect(0, 0, cv.width, cv.height);
  g.setTransform(cv.width / w, 0, 0, cv.height / h, 0, 0);
  paintTracks(g, pool, sub, at, playing, w, h, duckSpans(sub, c.id), seen, {
    gain: still || tail ? 0 : outer.gain * levelAt(c, local) * mixGain(p, tr, c, t, spans(c)),
    rate: outer.rate * speedAt(c, local),
    runs: outer.runs && !still,
    back: outer.back !== !!c.reversed,
    muted: outer.muted || still || tail || !!tr.muted,
  });
  return tr.kind === "audio" ? undefined : cv;
}

export function Player() {
  const project = useCut(shownProject)!; // 批量执行时跟着临时时间线看画面
  const playheadUs = useCut((s) => s.playheadUs);
  const playing = useCut((s) => s.playing);
  const { setPlaying, seek } = useCut.getState();
  const boxRef = useRef<HTMLDivElement>(null);
  const keys = useKeys();
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const poolRef = useRef(new Pool());
  const [size, setSize] = useState({ w: 320, h: 568 });
  // 放大：在窗口内铺满（不用浏览器全屏，WebView2 里全屏后播放会卡住），Esc 退出
  const [big, setBig] = useState(false);
  const [ratioOpen, setRatioOpen] = useState(false);
  const ratioRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!big) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !stageBusy()) { e.stopPropagation(); setBig(false); }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [big]);
  const toggleBig = useCallback(() => setBig((v) => !v), []);
  useEffect(() => {
    window.addEventListener(PREVIEW_BIG, toggleBig);
    return () => window.removeEventListener(PREVIEW_BIG, toggleBig);
  }, [toggleBig]);
  const end = timelineEnd(project);
  useEffect(() => void askReverse(project), [project]);
  const reversing = reverseSay(project, useReverse());

  // 画布按画幅适配容器
  useEffect(() => {
    const box = boxRef.current!;
    const ro = new ResizeObserver(() => {
      const bw = box.clientWidth - STAGE_PAD * 2, bh = box.clientHeight - STAGE_PAD * 2;
      const r = project.width / project.height;
      const w = Math.max(40, Math.min(bw, bh * r));
      setSize({ w: Math.round(w), h: Math.round(w / r) });
    });
    ro.observe(box);
    return () => ro.disconnect();
  }, [project.width, project.height]);

  // 渲染循环：播放时推进时钟
  useEffect(() => {
    let raf = 0;
    let last = performance.now();
    let sweepAt = 0;
    let back: HTMLCanvasElement | null = null;
    let buffering = false;
    let waitingAt = 0;
    let stuckAt = 0;
    const loop = (now: number) => {
      const st = useCut.getState();
      const shown = shownProject(st), p = shown && withLive(shown); // 正在拖的改动先叠上去看
      const cv = canvasRef.current;
      if (p && cv) {
        // 光标在路上：先读好它要放的那段，正好停在播放头会停的那一帧。第一步来得最早，素材可能还没到，到了再读
        if (ahead.want.length) ahead.want = ahead.want.filter((w) => {
          const m = p.media.find((x) => x.id === w.mediaId);
          if (m?.kind === "video" && !st.settings.followOff) poolRef.current.ready(mediaUrl(p.id, m.id), (w.inUs + landIn(w.durationUs || m.durationUs || US)) / US);
          return !m && now - w.at < 2000;
        });
        // 跟随执行：跳到刚放上去的画面。上一帧还没解出来就先等等，最多等 1 秒
        if (follow.held || st.playing) follow.to = undefined;
        else if (follow.to !== undefined && (!stuckAt || now - stuckAt > 1000) && follow.allow(now, "playhead")) {
          useCut.setState({ playheadUs: follow.to });
          follow.to = undefined;
          stuckAt = 0;
          sweepAt = 0; // 刚看过的那段用不着了，马上让出连接
        }
        let t = useCut.getState().playheadUs;
        if (st.playing) {
          const wait = clockWait() * US, step = Math.min(now - last, 100) * 1000;
          if (!buffering) t += Math.max(step * 0.2, step - wait);
          const e = timelineEnd(p);
          if (t >= e) {
            t = e;
            st.setPlaying(false);
          }
          st.seek(t);
        }
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const W = cv.width / dpr, H = cv.height / dpr;
        // 双缓冲：先画到后台画布，视频帧都解好了才换到屏幕上；
        // 等视频解码完成，期间保留最后一帧并暂停同期声。
        if (!back || back.width !== cv.width || back.height !== cv.height) {
          back = document.createElement("canvas");
          back.width = cv.width;
          back.height = cv.height;
        }
        const bctx = back.getContext("2d")!;
        bctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        const at = shownAt(p, t); // 停在结尾时画最后一帧，不是黑屏
        const { alive, pending } = render(bctx, poolRef.current, p, at, st.playing && !buffering, W, H, st.project!);
        stuckAt = pending ? stuckAt || now : 0;
        if (!pending || !st.playing) waitingAt=0;
        else if(!waitingAt) waitingAt=now;
        buffering = pending && st.playing;
        if(buffering && now-waitingAt>8000){
          st.setPlaying(false);
          st.toast("视频读取超时，请检查素材位置或磁盘连接","err");
          waitingAt=0;
        }
        if(buffering) poolRef.current.pauseExcept(new Set());
        if (!pending) {
          const ctx = cv.getContext("2d")!;
          ctx.setTransform(1, 0, 0, 1, 0, 0);
          ctx.drawImage(back, 0, 0);
        }
        if (now - sweepAt > 2000) {
          poolRef.current.sweep(alive);
          poolRef.current.trim();
          sweepAt = now;
        }
      }
      last = now;
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => {
      cancelAnimationFrame(raf);
      poolRef.current.sweep(new Set());
      poolRef.current.trim(0);
    };
  }, []);

  useEffect(() => {
    if (playing && playheadUs >= end && end > 0) seek(0);
  }, [playing]); // eslint-disable-line react-hooks/exhaustive-deps

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const frame = US / (project.fps || 30);
  return (
    <div className={`panel player${big ? " big" : ""}`}>
      <div className="stagebox" ref={boxRef}>
        <canvas ref={canvasRef} width={size.w * dpr} height={size.h * dpr} style={{ width: size.w, height: size.h }} />
        <StageLayer w={size.w} h={size.h} onBig={toggleBig}><MaskOverlay w={size.w} h={size.h} /></StageLayer>
        {reversing && <div className="rev-say" role="status">{reversing}</div>}
      </div>
      <div className="pbar">
        <div className="left"><PaneGrip id="player" /><div className="tc">{tc(playheadUs, project.fps)}<small>/ {tc(end, project.fps)}</small></div></div>
        <div className="mid">
          <button className="ic" title={keys.tip("上一帧", "frame.prev")} aria-label="上一帧" onClick={() => seek(playheadUs - frame)}><StepBack /></button>
          <button className="playbtn" onClick={() => setPlaying(!playing)} title={keys.tip("播放 / 暂停", "play")} aria-label={playing ? "暂停" : "播放"}>{playing ? <Pause /> : <Play />}</button>
          <button className="ic" title={keys.tip("下一帧", "frame.next")} aria-label="下一帧" onClick={() => seek(playheadUs + frame)}><StepForward /></button>
        </div>
        <div className="right">
          <div className="ratio-pop">
            <button ref={ratioRef} className="pill" title="画幅" aria-label={`画幅 ${ratioLabel(project.ratio)}`} aria-expanded={ratioOpen} onClick={() => setRatioOpen(!ratioOpen)}>{ratioLabel(project.ratio)}<ChevronDown /></button>
            <Popover open={ratioOpen} onClose={() => setRatioOpen(false)} anchor={ratioRef} placement="top" className="ratio-menu">
              <MenuKeys label="画幅">
                {RATIOS.map((r) => (
                  <button key={r.r} role="menuitem" className={project.ratio === r.r ? "on" : ""} onClick={() => { setRatioOpen(false); useCut.getState().apply([{ type: "set_project", args: { ratio: r.r } }], "画幅"); }}>
                    <b>{r.r === "original" ? "原始" : r.r}</b><span>{r.r === "original" ? "跟随素材" : r.name}</span>
                  </button>
                ))}
              </MenuKeys>
            </Popover>
          </div>
          <button className="ic" aria-label={big ? "退出放大" : "放大预览"} title={keys.tip(big ? "退出放大（Esc）" : "放大预览", "preview.big")} onClick={toggleBig}>{big ? <Minimize2 /> : <Maximize2 />}</button>
        </div>
      </div>
    </div>
  );
}
