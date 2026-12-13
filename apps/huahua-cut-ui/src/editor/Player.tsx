import { Maximize2, Pause, Play, SkipBack, SkipForward } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { mediaUrl } from "@/lib/api";
import { timelineEnd, useCut } from "@/lib/store";
import type { Clip, Project, Track } from "@/lib/types";
import { tc, US } from "@/lib/util";
import { gradeCss } from "./looks";

type El = HTMLVideoElement | HTMLAudioElement;

/** 每个片段一个媒体元素，按时间线时钟同步 */
class Pool {
  els = new Map<string, El>();
  imgs = new Map<string, HTMLImageElement>();
  get(pid: string, clip: Clip, kind: "video" | "audio"): El {
    let el = this.els.get(clip.id);
    const src = mediaUrl(pid, clip.mediaId!);
    if (!el || !el.src.endsWith(src)) {
      el?.pause();
      el = document.createElement(kind);
      el.preload = "auto";
      el.src = src;
      (el as HTMLVideoElement).playsInline = true;
      this.els.set(clip.id, el);
    }
    return el;
  }
  img(pid: string, mediaId: string) {
    let im = this.imgs.get(mediaId);
    if (!im) {
      im = new Image();
      im.src = mediaUrl(pid, mediaId);
      this.imgs.set(mediaId, im);
    }
    return im;
  }
  sweep(alive: Set<string>) {
    for (const [id, el] of this.els) if (!alive.has(id)) { el.pause(); el.removeAttribute("src"); el.load(); this.els.delete(id); }
  }
  pauseExcept(active: Set<string>) {
    for (const [id, el] of this.els) if (!active.has(id) && !el.paused) el.pause();
  }
}

function srcTime(c: Clip, t: number): number {
  const local = (t - c.startUs) * (c.speed || 1);
  if (c.kind === "freeze") return c.inUs / US;
  if (c.reversed) return (c.inUs + c.durationUs * (c.speed || 1) - local) / US;
  return (c.inUs + local) / US;
}

function envelope(c: Clip, t: number): number {
  let v = c.volume;
  const local = t - c.startUs;
  if (c.fadeInUs && local < c.fadeInUs) v *= local / c.fadeInUs;
  const left = c.startUs + c.durationUs - t;
  if (c.fadeOutUs && left < c.fadeOutUs) v *= left / c.fadeOutUs;
  return Math.max(0, Math.min(1, v));
}

function sync(el: El, c: Clip, t: number, playing: boolean, muted: boolean) {
  const want = srcTime(c, t);
  const canPlay = playing && c.kind !== "freeze" && !c.reversed;
  el.muted = muted;
  el.volume = envelope(c, t);
  if (canPlay) {
    if (Math.abs(el.playbackRate - (c.speed || 1)) > 0.001) el.playbackRate = Math.min(16, Math.max(0.0625, c.speed || 1));
    if (Math.abs(el.currentTime - want) > 0.25) el.currentTime = want;
    if (el.paused) el.play().catch(() => undefined);
  } else {
    if (!el.paused) el.pause();
    if (Math.abs(el.currentTime - want) > 0.02) el.currentTime = Math.max(0, want);
  }
}

function easeOutBack(x: number) {
  const c1 = 1.70158, c3 = c1 + 1;
  return 1 + c3 * Math.pow(x - 1, 3) + c1 * Math.pow(x - 1, 2);
}

function drawText(ctx: CanvasRenderingContext2D, c: Clip, t: number, W: number, H: number) {
  const st = c.style || { size: 0.055, color: "#fff" };
  const local = (t - c.startUs) / US;
  const total = c.durationUs / US;
  const prog = Math.min(1, local / Math.max(0.01, total));
  let text = c.text || "";
  let scale = 1, alpha = 1, dy = 0;
  switch (st.animation) {
    case "pop": scale = local < 0.35 ? Math.max(0.01, easeOutBack(local / 0.35)) : 1; break;
    case "bounce": dy = local < 0.6 ? -Math.abs(Math.sin(local * 10)) * (0.6 - local) * 0.12 * H : 0; break;
    case "fade": alpha = Math.min(1, local / 0.4, (total - local) / 0.4); break;
    case "typewriter": text = text.slice(0, Math.ceil(text.length * Math.min(1, local / Math.max(0.3, total * 0.6)))); break;
  }
  const size = Math.max(8, st.size * H);
  ctx.save();
  ctx.globalAlpha *= Math.max(0, alpha) * (c.transform?.opacity ?? 1);
  const x = W / 2 + (c.transform?.x || 0) * W / 2;
  const y = H / 2 - (c.transform?.y || 0) * H / 2 + dy;
  ctx.translate(x, y);
  ctx.rotate(((c.transform?.rotation || 0) * Math.PI) / 180);
  ctx.scale(scale * (c.transform?.scale || 1), scale * (c.transform?.scale || 1));
  ctx.font = `${st.bold ? 800 : 500} ${size}px "HarmonyOS Sans SC","Microsoft YaHei UI",sans-serif`;
  ctx.textAlign = (st.align as CanvasTextAlign) || "center";
  ctx.textBaseline = "middle";
  const lines = text.split("\n");
  const lh = size * 1.25;
  lines.forEach((ln, i) => {
    const ly = (i - (lines.length - 1) / 2) * lh;
    const w = ctx.measureText(ln).width;
    if (st.background) {
      ctx.fillStyle = st.background;
      const pad = size * 0.3;
      ctx.fillRect(-w / 2 - pad, ly - lh / 2, w + pad * 2, lh);
    }
    if (st.stroke && st.strokeWidth) {
      ctx.lineJoin = "round";
      ctx.lineWidth = st.strokeWidth * size;
      ctx.strokeStyle = st.stroke;
      ctx.strokeText(ln, 0, ly);
    }
    ctx.fillStyle = st.color;
    ctx.fillText(ln, 0, ly);
    if (st.animation === "karaoke" && st.highlight) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(-w / 2, ly - lh / 2, w * prog, lh);
      ctx.clip();
      ctx.fillStyle = st.highlight;
      ctx.fillText(ln, 0, ly);
      ctx.restore();
    }
  });
  ctx.restore();
}

function drawVisual(ctx: CanvasRenderingContext2D, src: CanvasImageSource | null, sw: number, sh: number, c: Clip, t: number, W: number, H: number, color?: string) {
  const tr = c.transform;
  const local = t - c.startUs;
  ctx.save();
  let alpha = tr.opacity ?? 1;
  let extraScale = 1;
  const tin = c.transitionIn;
  let wipe: number | null = null;
  let flash = 0, black = 0, jitter = 0;
  if (tin && local < tin.durationUs) {
    const k = local / tin.durationUs;
    if (tin.kind === "dissolve") alpha *= k;
    else if (tin.kind === "fade_black") black = 1 - k;
    else if (tin.kind === "flash") flash = 1 - k;
    else if (tin.kind === "zoom") extraScale = 1.35 - 0.35 * k;
    else if (tin.kind === "wipe_left" || tin.kind === "wipe_right") wipe = tin.kind === "wipe_left" ? k : -k;
    else if (tin.kind === "glitch") jitter = (1 - k) * 0.06;
  }
  const fx = new Set(c.effects || []);
  if (fx.has("pulse")) extraScale *= 1 + 0.04 * Math.abs(Math.sin((t / US) * Math.PI * 2));
  if (fx.has("shake")) jitter = Math.max(jitter, 0.012);
  ctx.globalAlpha = alpha;
  const filters = [gradeCss(c.grade)];
  if (fx.has("blur")) filters.push("blur(6px)");
  ctx.filter = filters.filter(Boolean).join(" ") || "none";
  if (wipe !== null) {
    ctx.beginPath();
    if (wipe >= 0) ctx.rect(0, 0, W * wipe, H);
    else ctx.rect(W * (1 + wipe), 0, -W * wipe, H);
    ctx.clip();
  }
  const ox = jitter ? (Math.random() - 0.5) * jitter * W : 0;
  const oy = jitter ? (Math.random() - 0.5) * jitter * H : 0;
  ctx.translate(W / 2 + tr.x * W / 2 + ox, H / 2 - tr.y * H / 2 + oy);
  ctx.rotate((tr.rotation * Math.PI) / 180);
  const fit = src && sw && sh ? Math.min(W / sw, H / sh) : 1;
  const s = fit * tr.scale * extraScale;
  ctx.scale(tr.flipX ? -s : s, s);
  if (fx.has("glow")) {
    ctx.shadowColor = "rgba(255,95,162,0.9)";
    ctx.shadowBlur = 40;
  }
  if (src && sw) {
    ctx.drawImage(src, -sw / 2, -sh / 2, sw, sh);
    if (fx.has("rgb")) {
      ctx.globalCompositeOperation = "lighter";
      ctx.globalAlpha = alpha * 0.35;
      ctx.drawImage(src, -sw / 2 + 6 / s, -sh / 2, sw, sh);
      ctx.globalCompositeOperation = "source-over";
    }
  } else if (color) {
    ctx.fillStyle = color;
    ctx.fillRect(-W / 2 / s, -H / 2 / s, W / s, H / s);
  }
  ctx.restore();
  if (black) {
    ctx.fillStyle = `rgba(0,0,0,${black})`;
    ctx.fillRect(0, 0, W, H);
  }
  if (flash) {
    ctx.fillStyle = `rgba(255,255,255,${flash})`;
    ctx.fillRect(0, 0, W, H);
  }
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

function render(ctx: CanvasRenderingContext2D, pool: Pool, p: Project, t: number, playing: boolean, W: number, H: number) {
  ctx.fillStyle = "#000";
  ctx.fillRect(0, 0, W, H);
  const live = new Set<string>();
  const alive = new Set<string>();
  // 轨道数组从上到下；绘制从下往上（主轨先画，文本最后）
  for (let i = p.tracks.length - 1; i >= 0; i--) {
    const tr = p.tracks[i];
    tr.clips.forEach((c) => alive.add(c.id));
    if (tr.hidden && tr.kind !== "audio") continue;
    for (const c of active(tr, t)) {
      live.add(c.id);
      if (c.kind === "audio") {
        const el = pool.get(p.id, c, "audio");
        sync(el, c, t, playing, !!tr.muted);
      } else if (c.kind === "video" || c.kind === "freeze") {
        const el = pool.get(p.id, c, "video") as HTMLVideoElement;
        const m = p.media.find((x) => x.id === c.mediaId);
        sync(el, c, t, playing, !!tr.muted || c.kind === "freeze" || !m?.hasAudio);
        if (el.readyState >= 2) drawVisual(ctx, el, el.videoWidth, el.videoHeight, c, t, W, H);
      } else if (c.kind === "image") {
        const im = pool.img(p.id, c.mediaId!);
        if (im.complete && im.naturalWidth) drawVisual(ctx, im, im.naturalWidth, im.naturalHeight, c, t, W, H);
      } else if (c.kind === "solid") {
        drawVisual(ctx, null, 0, 0, c, t, W, H, c.color || "#000");
      } else if (c.kind === "text" || c.kind === "caption") {
        drawText(ctx, c, t, W, H);
      }
    }
  }
  pool.pauseExcept(live);
  return alive;
}

export function Player() {
  const project = useCut((s) => s.project)!;
  const playheadUs = useCut((s) => s.playheadUs);
  const playing = useCut((s) => s.playing);
  const { setPlaying, seek } = useCut.getState();
  const boxRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const poolRef = useRef(new Pool());
  const [size, setSize] = useState({ w: 320, h: 568 });
  const end = timelineEnd(project);

  // 画布按画幅适配容器
  useEffect(() => {
    const box = boxRef.current!;
    const ro = new ResizeObserver(() => {
      const bw = box.clientWidth - 24, bh = box.clientHeight - 24;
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
    const loop = (now: number) => {
      const st = useCut.getState();
      const p = st.project;
      const cv = canvasRef.current;
      if (p && cv) {
        let t = st.playheadUs;
        if (st.playing) {
          t += (now - last) * 1000;
          const e = timelineEnd(p);
          if (t >= e) {
            t = e;
            st.setPlaying(false);
          }
          st.seek(t);
        }
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const W = cv.width / dpr, H = cv.height / dpr;
        const ctx = cv.getContext("2d")!;
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        const alive = render(ctx, poolRef.current, p, t, st.playing, W, H);
        if (now - sweepAt > 2000) {
          poolRef.current.sweep(alive);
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
    };
  }, []);

  useEffect(() => {
    if (playing && playheadUs >= end && end > 0) seek(0);
  }, [playing]); // eslint-disable-line react-hooks/exhaustive-deps

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const frame = US / (project.fps || 30);
  return (
    <div className="panel player">
      <div className="stagebox" ref={boxRef}>
        <canvas ref={canvasRef} width={size.w * dpr} height={size.h * dpr} style={{ width: size.w, height: size.h }} onClick={() => setPlaying(!playing)} />
      </div>
      <div className="pbar">
        <div className="tc"><b>{tc(playheadUs, project.fps)}</b> / {tc(end, project.fps)}</div>
        <div className="mid">
          <button className="btn ghost icon" title="上一帧" onClick={() => seek(playheadUs - frame)}><SkipBack /></button>
          <button className="playbtn" onClick={() => setPlaying(!playing)} title="播放 Space">{playing ? <Pause /> : <Play style={{ marginLeft: 2 }} />}</button>
          <button className="btn ghost icon" title="下一帧" onClick={() => seek(playheadUs + frame)}><SkipForward /></button>
        </div>
        <div className="right">
          <span className="chip">{project.ratio}</span>
          <button className="btn ghost icon" title="全屏" onClick={() => canvasRef.current?.requestFullscreen?.()}><Maximize2 /></button>
        </div>
      </div>
    </div>
  );
}
