import { previewSkin } from "./skin";
import { useKeys } from "./Shortcuts";
import { Check, ChevronDown, Maximize2, Minimize2, Pause, Play, StepBack, StepForward } from "lucide-react";
import { RATIOS, ratioLabel } from "@/home/NewWizard";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { landIn, shownProject, timelineEnd, useCut } from "@/lib/store";
import { ahead, follow } from "./crew/state";
import { insideOf, isCompound, tracksEnd } from "@/lib/compound";
import type { Clip, Compound, Project, Track } from "@/lib/types";
import { tc, US } from "@/lib/util";
import { Popover } from "@hh/ui";
import { ContextMenu, MenuKeys } from "./ContextMenu";
import { PaneGrip } from "./Panes";
import { STAGE_PAD } from "@/lib/layout";
import { animClamped, hasKeys, speedAt, srcAt } from "./anim";
import { withAnim } from "./clipanim";
import { mixGain } from "./mix";
import { clockWait, followClock, rollTo } from "./sound/follow";
import { askReverse, reversedFile, reverseSay, useReverse } from "./sound/reverse";
import { levelAt, setLoud } from "./sound/level";
import { useMaster } from "./sound/solo";
import { duckSpans } from "./mixSpans";
import { gradeCss } from "./looks";
import { before, drawTransition, transitionAt, visibleAt } from "./joins";
import { drawText } from "./textdraw";
import { drawnSize, shownAt } from "./stage/geometry";
import { useLive, withLive } from "./stage/live";
import { PREVIEW_BIG, stageBusy, StageLayer } from "./stage/StageLayer";
import { drawMasked } from "./mask/draw";
import { planNeeds } from "./play/plan";
import { Pool, ROLL, seconds, shown as drew, type Slot } from "./play/pool";
import { recorder } from "./play/record";
import { PlaySay, Preparing, sayPlaying } from "./play/PlaySay";
import { askSources, cooking, playInfo, stopSources, useSources, waitsPreview, yieldWhileBusy } from "./play/source";
import { applyFx, blurred, clipFxNow, fxOn, gradeAngle, pictureWithFx, shadeCorners, sharpenFilter } from "./fx/draw";
import { MaskOverlay } from "./mask/MaskOverlay";

/** 出点之后接着播（转场垫底，不出声）；素材播完就停在最后一帧 */
function syncTail(s: Slot, c: Clip, t: number, playing: boolean, rate = 1) {
  const el = s.el;
  const last = Math.max(0, (Number.isFinite(el.duration) ? el.duration : Infinity) - 0.04);
  if (el.readyState > 0 && (el.ended || seconds(s, c, t) >= last)) {
    el.muted = true;
    if (!el.paused) el.pause();
    if (!el.seeking && Math.abs(el.currentTime - last) > 0.1) el.currentTime = last;
    return;
  }
  sync(s, c, t, playing, true, 0, rate);
}

/** mix：整轨音量、独奏、人声处压低合起来的倍数，与导出同一套算法。k：外面的复合片段又快放了多少倍；slack：停着时差多少秒才跳过去 */
function sync(s: Slot, c: Clip, t: number, playing: boolean, muted: boolean, mix: number, k = 1, slack = 0.02) {
  const el = s.el, want = Math.max(0, seconds(s, c, t)); // 垫在转场底下时会算到素材开头之前，停在第一帧
  const canPlay = playing && c.kind !== "freeze";
  el.muted = muted || useMaster.getState().off;
  setLoud(el, levelAt(c, t - c.startUs) * mix);
  if (el.seeking) { if(!canPlay && !el.paused)el.pause(); return; }
  if (el.readyState===0) return;
  if (canPlay) {
    followClock(el, want, speedAt(c, t - c.startUs) * k); // 曲线变速逐帧调速
    if (el.paused && !(el.ended && want >= el.duration - 0.1)) el.play().catch(() => undefined); // 素材正好播完：不能再点播放，会从头响一下
  } else {
    if (!el.paused) el.pause();
    if (Math.abs(el.currentTime - want) > slack) { s.sought = performance.now(); el.currentTime = want; }
  }
}


const BLEND: Record<string, GlobalCompositeOperation> = { multiply: "multiply", screen: "screen", overlay: "overlay", lighten: "lighten", darken: "darken", add: "lighter" };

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
    const cv = ctx.canvas, dpr = cv.width / W;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    blurred(ctx, cv.width, cv.height, ((bg.blur ?? 0.5) * cv.height) / 20, (g) => g.drawImage(src, sx, sy, sw, sh, ((W - sw * k) / 2) * dpr, ((H - sh * k) / 2) * dpr, sw * k * dpr, sh * k * dpr));
  }
  ctx.restore();
}

/** 裁剪：源矩形 */
function cropRect(src: CanvasImageSource | null, sw0: number, sh0: number, c: Clip) {
  const cr = src && c.crop ? c.crop : null;
  return cr ? { sx: sw0 * cr.l, sy: sh0 * cr.t, sw: sw0 * (1 - cr.l - cr.r), sh: sh0 * (1 - cr.t - cr.b) } : { sx: 0, sy: 0, sw: sw0, sh: sh0 };
}

/** 特效的大小按成片画布算，取整的量才和导出一致 */
interface Stage { fps: number; full: number }
function drawVisual(ctx: CanvasRenderingContext2D, src: CanvasImageSource | null, sw0: number, sh0: number, c0: Clip, t: number, W: number, H: number, st: Stage, color?: string) {
  if (c0.mask) return drawMasked(ctx, c0, t, W, H, cropRect(src, sw0, sh0, c0), (g, plain) => drawVisual(g, src, sw0, sh0, plain, t, W, H, st, color));
  const c = withAnim(c0); // 入场 / 出场 / 组合动画按关键帧求值，与导出一致
  const local = t - c.startUs;
  const kv = (p: string) => animClamped(c, p, local); // 关键帧
  const tr = { ...c.transform, x: kv("x"), y: kv("y"), scale: kv("scale"), rotation: kv("rotation"), opacity: kv("opacity") };
  const { sx, sy, sw, sh } = cropRect(src, sw0, sh0, c);
  if (!(src && sw) && !color) return;
  const shake = c.effects?.includes("shake") ? 0.012 : 0;
  const fit = src && sw && sh ? Math.min(W / sw, H / sh) : 1, pw = src ? sw * fit : W, ph = src ? sh * fit : H; // 适配画布后的大小
  const filter = [gradeCss(c.grade), c.grade?.sharpen ? sharpenFilter(c.grade.sharpen) : ""].filter(Boolean).join(" ") || "none";
  ctx.save();
  ctx.globalAlpha = tr.opacity;
  if (c.blend && BLEND[c.blend]) ctx.globalCompositeOperation = BLEND[c.blend];
  ctx.translate(W / 2 + tr.x * W / 2 + (Math.random() - 0.5) * shake * W, H / 2 - tr.y * H / 2 + (Math.random() - 0.5) * shake * H);
  ctx.rotate((tr.rotation * Math.PI) / 180);
  const fx = clipFxNow(c0, t, st.fps);
  if (fx.length || (c.grade?.beauty ?? 0) > 0) {
    // 有特效：画面先单独画好、做完特效，再摆到位。大小同导出：没有缩放关键帧时按缩放后的画
    const dpr = ctx.getTransform().a ? Math.hypot(ctx.getTransform().a, ctx.getTransform().b) : 1;
    const k0 = hasKeys(c, "x", "y", "scale", "rotation") || tr.scale > 4 ? 1 : tr.scale, k = Math.min(k0 * dpr, 4096 / Math.max(pw, ph));
    const w = pw * k, h = ph * k;
    if (w >= 1 && h >= 1) {
      const pic = pictureWithFx(fx, t, w, h, (H * k) / k0, st.full, (g) => {
        g.filter = filter;
        g.translate(g.canvas.width / 2, g.canvas.height / 2);
        g.scale(tr.flipX ? -1 : 1, tr.flipY ? -1 : 1);
        const [cw, ch] = [g.canvas.width, g.canvas.height];
        if (src) g.drawImage(src, sx, sy, sw, sh, -cw / 2, -ch / 2, cw, ch);
        else { g.fillStyle = color!; g.fillRect(-cw / 2, -ch / 2, cw, ch); }
        g.filter = "none";
        if (c.grade?.beauty) previewSkin(g, c.grade.beauty);
        if (c.grade?.vignette) shadeCorners(g, cw, ch, gradeAngle(c.grade.vignette));
      });
      ctx.drawImage(pic, (-pw * tr.scale) / 2, (-ph * tr.scale) / 2, pw * tr.scale, ph * tr.scale);
    }
  } else {
    const s = fit * tr.scale;
    ctx.filter = filter;
    ctx.scale(tr.flipX ? -s : s, tr.flipY ? -s : s);
    const w = pw / fit, h = ph / fit;
    if (src) ctx.drawImage(src, sx, sy, sw, sh, -w / 2, -h / 2, w, h);
    else { ctx.fillStyle = color!; ctx.fillRect(-w / 2, -h / 2, w, h); }
    if (c.grade?.vignette) {
      ctx.filter = "none";
      ctx.globalCompositeOperation = "source-over";
      shadeCorners(ctx, w, h, gradeAngle(c.grade.vignette));
    }
  }
  ctx.restore();
}

/** 从外面的复合片段带进来的：声音倍数、快放倍数、能不能边放边走（定格时不走） */
interface Outer { gain: number; rate: number; runs: boolean; muted: boolean; /** 里面的时间正在往回走 */ back: boolean }
const TOP: Outer = { gain: 1, rate: 1, runs: true, muted: false, back: false };
interface Seen { /** 这一次要不要真的画；不画时只对时钟 */ paint: boolean; live: Set<string>; /** 有画面还没解出来，等一等 */ pending: string; /** 这一刻没有东西可画，屏幕上留着上一帧 */ hold: boolean; /** 放不了的素材 */ bad: string; /** 视频没解出来先垫引擎抽的画面 */ patch: boolean; /** 垫过了 */ patched: boolean; /** 播放中主画面来晚了、正垫着的素材 */ late: string; /** 播着播着在等，马上接着播 */ resting: boolean; /** 刚按下播放：等画面声音一起开始 */ starting: boolean }

function render(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, t: number, playing: boolean, ahead: boolean, draw: boolean, patch: boolean, resting: boolean, starting: boolean, W: number, H: number, saved: Project) {
  if (draw) {
    ctx.fillStyle = "#000";
    ctx.fillRect(0, 0, W, H);
  }
  const seen: Seen = { paint: draw, live: new Set(), pending: "", hold: false, bad: "", patch, patched: false, late: "", resting, starting };
  const needs = planNeeds(p, t, ahead, useCut.getState().playing);
  paintTracks(ctx, pool, p, t, playing, W, H, duckSpans(saved), seen, TOP); // 人声区间由引擎按工程算，临时时间线沿用
  for (const n of needs) if (!seen.live.has(n.clip.id)) {
    if (playing && n.lead > 0 && !(n.kind === "video" && waitsPreview(n.p, n.clip)) && n.lead <= ROLL && !n.back) { // 马上轮到：先悄悄播起来
      const s = pool.get(n.p, n.clip, n.kind, n.back, false);
      if (!s.bad) {
        s.el.muted = true;
        rollTo(s.el, Math.max(0, seconds(s, n.clip, n.from)), n.lead, speedAt(n.clip, 0) * n.rate);
        continue;
      }
    }
    if (playing && n.kind === "video" && !n.back && waitsPreview(n.p, n.clip)) { if (n.lead <= 0.6) pool.still(n.p, n.clip, n.from); continue; } // 抽一张和做一小段差不多费力：预览没赶上才抽
    pool.prime(n);
  }
  pool.sweep(new Set(needs.map((n) => n.clip.id)), playing, p);
  return seen;
}

/** 画一条时间线在 t 时刻的样子，并对好声音。复合片段里面也走这里，画在一张透明的画布上 */
function paintTracks(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, t: number, playing: boolean, W: number, H: number, spans: ReturnType<typeof duckSpans>, seen: Seen, outer: Outer) {
  const clear = outer !== TOP;
  const stage: Stage = { fps: p.fps || 30, full: p.height };
  // 轨道数组从上到下；绘制从下往上（主轨先画，文本最后）
  for (let i = p.tracks.length - 1; i >= 0; i--) {
    const tr = p.tracks[i];
    if (tr.hidden && tr.kind !== "audio") continue;
    if (tr.kind === "effect") {
      if (seen.paint) for (const c of tr.clips) if (c.effects?.length && fxOn(c, t, stage.fps)) applyFx(ctx.canvas, c, t, ctx.canvas.height, stage.full, clear);
      continue;
    }
    // 背景填充 → 片段；有入场转场时合成过渡画面，紧挨着上一段时背景也跟着转场出现
    const paint = (src: CanvasImageSource | null, sw: number, sh: number, c: Clip, color?: string) => {
      if (!seen.paint) return;
      if (src) drawnSize.set(c.id, [sw, sh]); // 选框按实际画出来的大小算
      const k = transitionAt(c, t), join = k !== null && !!before(tr, c);
      if (!join) drawBackdrop(ctx, src, sw, sh, c, W, H);
      const draw = () => {
        if (join) drawBackdrop(ctx, src, sw, sh, c, W, H);
        drawVisual(ctx, src, sw, sh, c, t, W, H, stage, color);
      };
      if (k === null) draw();
      else drawTransition(ctx, c.transitionIn!.kind, k, draw, clear);
    };
    // 画面放不了、或原片太慢：垫引擎抽的画面，抽不出来就留着上一帧；自带的声音照常放
    const standIn = (c: Clip) => {
      const once = playing && outer.runs && cooking(p, c); // 预览还在做：一段只垫一张。每抽一张都要从关键帧解起，多抽了预览反而更晚
      const im = pool.still(p, c, once ? Math.max(c.startUs, t - ((t - c.startUs) % 4e6)) : t), tail = t >= c.startUs + c.durationUs, runs = playing && outer.runs, info = p.media.find((x) => x.id === c.mediaId);
      if (!seen.late) seen.bad ||= c.mediaId!;
      if (im) paint(im, im.naturalWidth, im.naturalHeight, c);
      else if (tr.main) seen.hold = true;
      const gain = tail || tr.muted || outer.muted || c.kind === "freeze" || !info?.hasAudio || outer.back !== !!c.reversed ? 0 : mixGain(p, tr, c, t, spans(c)) * outer.gain * levelAt(c, t - c.startUs);
      if (!runs || !gain) return;
      const s = pool.sound(p, c);
      if (!s.bad) sync(s, c, t, true, false, mixGain(p, tr, c, t, spans(c)) * outer.gain, outer.rate);
    };
    for (const c of visibleAt(tr, t)) {
      seen.live.add(c.id);
      const tail = t >= c.startUs + c.durationUs, back = outer.back !== !!c.reversed;
      const runs = playing && outer.runs && (!back || !!reversedFile(p, c));
      if (isCompound(c) || (c.kind === "freeze" && c.compound)) {
        const cv = paintInside(ctx, pool, p, tr, c as Clip & { compound: Compound }, t, playing, tail, spans, seen, outer, W, H);
        if (cv) paint(cv, cv.width, cv.height, c);
      } else if (c.kind === "audio") {
        const s = pool.get(p, c, "audio", back, true);
        if (!s.bad) sync(s, c, t, runs, !!tr.muted || outer.muted || (back && !runs), mixGain(p, tr, c, t, spans(c)) * outer.gain, outer.rate, seen.resting ? 0.3 : 0.02);
        else if (t - c.startUs < c.durationUs) seen.bad ||= c.mediaId!;
      } else if (c.kind === "video" || c.kind === "freeze") {
        if ((runs || seen.resting) && !back && waitsPreview(p, c)) { // 原片太慢、预览还没做好
          standIn(c);
          continue;
        }
        const s = pool.get(p, c, "video", back, true), el = s.el as HTMLVideoElement;
        const m = p.media.find((x) => x.id === c.mediaId);
        if (s.bad) { // 放不了：垫一张引擎抽的画面；连画面也抽不出来就留着上一帧
          standIn(c);
          continue;
        }
        if (tail) syncTail(s, c, t, runs, outer.rate);
        else sync(s, c, t, runs, !!tr.muted || outer.muted || c.kind === "freeze" || !m?.hasAudio, mixGain(p, tr, c, t, spans(c)) * outer.gain, outer.rate, seen.resting && s.drawn > s.born ? 0.3 : 0.02); // 只是歇一下，差一点不跳，接上以后用速度追
        if (!el.seeking && el.readyState >= 2 && el.videoWidth > 0) {
          paint(el, el.videoWidth, el.videoHeight, c);
          if (seen.paint) drew(s);
          if (playInfo(p, c.mediaId)?.bad) seen.bad ||= c.mediaId!; // 放的是预览文件，原片却读不到了：照常放，但要说，不然到导出才发现
        }
        else if (runs && performance.now() - s.drawn < 500) seen.hold = true; // 播着播着差一口气：画面停一下就接上，声音不停
        else {
          const on = outer === TOP && (runs || seen.resting) && !seen.starting, wait = performance.now() - Math.max(s.asked, s.drawn);
          const voice = tr.main && !tail && !tr.muted && !!m?.hasAudio && levelAt(c, t - c.startUs) > 0; // 声音就在这个视频里
          if (on && !tr.main) { // 画中画来晚了：垫一张，没有可垫的先不画
            const im = wait > 250 ? pool.still(p, c, t) : undefined;
            if (im) paint(im, im.naturalWidth, im.naturalHeight, c);
            else if (wait <= 250) seen.hold = true;
          } else if (on && (!voice || wait > 250)) { // 主画面来晚了：只停画面，时钟和声音照走。先留着上一帧，再晚就垫这一段的画面
            if (wait > 250) { seen.late = c.mediaId!; standIn(c); }
            else seen.hold = true;
          } else {
            const im = seen.patch && !runs ? pool.still(p, c, t, 250_000) : undefined;
            if (im) { paint(im, im.naturalWidth, im.naturalHeight, c); seen.patched = true; }
            else seen.pending ||= c.mediaId!;
          }
        } // 这一帧还没解出来（暂停 / 拖动后正在跳转）
      } else if (c.kind === "image") {
        const im = pool.img(p.id, c.mediaId!);
        if (im.complete && im.naturalWidth) paint(im, im.naturalWidth, im.naturalHeight, c);
      } else if (c.kind === "solid") {
        paint(null, 0, 0, c, c.color || "#000");
      } else if (c.kind === "text" || c.kind === "caption") {
        if (seen.paint && useLive.getState().editing !== c.id) drawText(ctx, c, t, W, H);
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
  if (seen.paint) g.clearRect(0, 0, cv.width, cv.height);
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

/** 画静止的一帧，给导出页的预览用。自己一套媒体元素，不碰播放器正在放的。paint 返回假表示视频还没解出来，等会儿再画 */
export function stillPainter() {
  const pool = new Pool();
  const blank = (): Seen => ({ paint: true, live: new Set(), pending: "", hold: false, bad: "", patch: false, patched: false, late: "", resting: false, starting: false });
  let seen = blank();
  return {
    begin() { seen = blank(); },
    tracks(ctx: CanvasRenderingContext2D, p: Project, t: number, W: number, H: number) { paintTracks(ctx, pool, p, t, false, W, H, () => [], seen, TOP); },
    end() { pool.sweep(seen.live, false); return !seen.pending && !seen.hold; },
    drop() { pool.close(); },
  };
}

const surrounds = [
  ["night", "深灰", "#141414"], ["black", "纯黑", "#000000"], ["slate", "深蓝灰", "#151b26"],
  ["pine", "墨绿", "#121f1b"], ["plum", "暗紫", "#211927"], ["gray", "经典灰", "#292929"],
] as const;

export function Player() {
  const surroundId = useCut(s => s.settings.previewSurround);
  const surround = surrounds.find(([key]) => key === surroundId) ?? surrounds[0];
  const [colorsAt, setColorsAt] = useState<{ x: number; y: number }>();
  const setSurround = (id: string) => {
    if (id === surround[0]) return;
    void useCut.getState().saveSettings({ previewSurround: id }).catch(() => useCut.getState().toast("预览底色保存失败，请重试", "err"));
  };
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
  useEffect(() => askSources(project.id, useSources.getState().id === project.id ? 300 : 0), [project]);
  useEffect(() => useCut.subscribe((s, old) => { // 跳到别处、开始播：让引擎先准备这里
    if (s.project && s.project === old.project && ((s.playing && !old.playing) || (Math.abs(s.playheadUs - old.playheadUs) > 1.5e6))) askSources(s.project.id, 60);
  }), []);
  useEffect(() => stopSources, []);
  useEffect(yieldWhileBusy, []);
  /** 屏幕上现在这一帧：改大小时画布会被清空，马上用它补上 */
  const frontRef = useRef<HTMLCanvasElement | null>(null);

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

  useLayoutEffect(() => {
    const cv = canvasRef.current, front = frontRef.current;
    if (cv && front) cv.getContext("2d")!.drawImage(front, 0, 0, cv.width, cv.height);
  }, [size]);

  // 渲染循环：播放时推进时钟
  useEffect(() => {
    let raf = 0;
    let last = performance.now();
    let sweepAt = 0;
    let back: HTMLCanvasElement | null = null;
    let buffering = false;
    let waitingAt = 0;
    let stuckAt = 0, reopenAt = 0, lastMoved = -1, lateAt = 0;
    let was = false, playedAt = 0;
    let calmAt = 0, seenT = -1;
    let patchedNow = false; // 屏幕上是先垫的画面
    let blankFor = ""; // 哪个草稿已经画出过完整的一帧
    let drawnAt = -Infinity, drawnT = -1, drawnP: Project | undefined, owed = true;
    const loop = (now: number) => {
      const st = useCut.getState();
      const shown = shownProject(st), p = shown && withLive(shown); // 正在拖的改动先叠上去看
      const cv = canvasRef.current;
      if (p && cv) {
        // 光标在路上：先读好它要放的那段，正好停在播放头会停的那一帧。第一步来得最早，素材可能还没到，到了再读
        if (ahead.want.length) ahead.want = ahead.want.filter((w) => {
          const m = p.media.find((x) => x.id === w.mediaId);
          if (m?.kind === "video" && !st.settings.followOff) poolRef.current.ready(p, m.id, (w.inUs + landIn(w.durationUs || m.durationUs || US)) / US);
          return !m && now - w.at < 2000;
        });
        // 跟随执行：跳到刚放上去的画面。上一帧还没解出来就先等等，最多等 1 秒
        if (follow.held || st.playing) follow.to = undefined;
        else if (follow.to !== undefined && (!stuckAt || patchedNow || now - stuckAt > 1000) && follow.allow(now, "playhead")) {
          useCut.setState({ playheadUs: follow.to });
          follow.to = undefined;
          stuckAt = 0;
          sweepAt = 0; // 刚看过的那段用不着了，马上让出连接
        }
        let t = useCut.getState().playheadUs;
        if (st.playing) {
          if (!was) playedAt = now;
          const first = now - playedAt < 600, wait = clockWait(first) * US, step = Math.min(now - last, 100) * 1000;
          if (!buffering) t += Math.max(first ? 0 : step * 0.2, step - wait);
          const e = timelineEnd(p);
          if (!was && useCut.getState().playheadUs >= e) t = 0; // 停在结尾时再按播放，从头来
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
        if (t !== seenT) { seenT = t; calmAt = now; }
        was = st.playing;
        const pool = poolRef.current, early = st.playing || now - calmAt > 180; // 来回拖的时候只读眼前这一帧
        // 有新画面才画：24 帧的片子没必要每秒画 60 遍。播放时跟着视频出帧走，没有视频在动就按工程帧率；停着时每秒看几次就够
        const gone = now - drawnAt, step = 1000 / (p.fps || 30);
        const draw = owed || p !== drawnP || (st.playing ? (gone > step * 0.3 && pool.fresh()) || gone > step * 1.25 : t !== drawnT || gone > 120);
        const { pending, hold, bad, patched, late } = render(bctx, pool, p, at, st.playing && !(buffering && now - waitingAt > 80), early, draw, blankFor !== p.id || (!st.playing && stuckAt > 0 && now - calmAt > 150), buffering, now - playedAt < 600, W, H, st.project!);
        patchedNow = patched && !pending;
        if (pending) stuckAt ||= now;
        else if (!patched) stuckAt = 0;
        if (!pending || !st.playing) waitingAt = 0;
        else if (!waitingAt) waitingAt = now;
        buffering = !!pending && st.playing;
        if (buffering && now - waitingAt > 15000) {
          st.setPlaying(false);
          st.toast("这一段一直读不出来，请检查素材位置或磁盘连接", "err");
          waitingAt = 0;
        }
        if (buffering && now - waitingAt > 250) pool.slow(p, pending, now - waitingAt); // 真的读不动：改用预览文件
        if (buffering && now - waitingAt > 80) pool.pauseAll(); // 等得很短就不停声音，停了再起反而更卡
        const moved = pending ? pool.progress(pending) : -1;
        if (moved !== lastMoved) { lastMoved = moved; reopenAt = now; }
        else if (now - reopenAt > 5000) { pool.reopen(pending); reopenAt = now; } // 断过网、端口卡住：浏览器不报错也不再读，关了重开
        if (late) { lateAt ||= now; pool.slow(p, late, now - lateAt); } else lateAt = 0; // 垫着的也算读不动，请引擎做预览文件
        sayPlaying(!!late || ((!!pending || patched) && now - stuckAt > 300), bad);
        owed = !!pending || hold || patched || (!draw && owed);
        if (draw && !pending && !hold && !patched) blankFor = p.id;
        if (draw && !pending && !hold) {
          [drawnAt, drawnT, drawnP] = [now, t, p];
          const ctx = cv.getContext("2d")!;
          ctx.setTransform(1, 0, 0, 1, 0, 0);
          ctx.drawImage(back, 0, 0);
          [frontRef.current, back] = [back, frontRef.current];
        }
        if (recorder.on) recorder.frame(now, p, at, st.playing, pool, pending, bad);
        if (now - sweepAt > 2000) {
          pool.trim();
          sweepAt = now;
        }
      }
      last = now;
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => {
      cancelAnimationFrame(raf);
      poolRef.current.close();
    };
  }, []);

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const frame = US / (project.fps || 30);
  return (
    <div className={`panel player${big ? " big" : ""}`}>
      <div className="stagebox" ref={boxRef} style={{ backgroundColor: surround[2] }}
        onContextMenu={e => {
          const bounds = canvasRef.current?.getBoundingClientRect();
          if (e.defaultPrevented || !bounds || (e.clientX >= bounds.left && e.clientX < bounds.right && e.clientY >= bounds.top && e.clientY < bounds.bottom)) return;
          e.preventDefault();
          e.stopPropagation();
          setColorsAt({x: e.clientX, y: e.clientY});
        }}>
        {colorsAt && <ContextMenu {...colorsAt} label="预览区底色" onClose={() => setColorsAt(undefined)}>
          <div className="surround-palette">
            <div>预览区底色</div>
            {surrounds.map(([id, label, color]) => <button type="button" key={id} role="menuitemradio" aria-checked={surround[0] === id}
              onClick={() => setSurround(id)}>
              <span aria-hidden="true" style={{backgroundColor: color}} />{label}{id === "night" ? "（默认）" : ""}
              {id === surround[0] && <Check size={14} aria-hidden="true" />}
            </button>)}
            <small>不影响导出画面</small>
          </div>
        </ContextMenu>}
        <canvas ref={canvasRef} width={size.w * dpr} height={size.h * dpr} style={{ width: size.w, height: size.h }} />
        <StageLayer w={size.w} h={size.h} onBig={toggleBig}><MaskOverlay w={size.w} h={size.h} /></StageLayer>
        <PlaySay project={project} also={reversing} />
      </div>
      <div className="pbar">
        <div className="left"><PaneGrip id="player" /><div className="tc">{tc(playheadUs, project.fps)}<small>/ {tc(end, project.fps)}</small></div><Preparing /></div>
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
