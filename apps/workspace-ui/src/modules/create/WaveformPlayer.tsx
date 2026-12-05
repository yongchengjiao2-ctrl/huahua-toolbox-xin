import { useCallback, useEffect, useRef, useState, type MouseEvent } from "react";
import { Download, Pause, Play, Volume2 } from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import { fmtDuration } from "@/core/format";
import { IconButton } from "@/ui";
import s from "./create.module.css";

/**
 * 纯 Canvas 静态/进度波形绘制（与旧版 drawStaticWaveformPeaks 行为对齐，使用主题 CSS 变量配色）
 */
export function drawStaticWaveformPeaks(
  canvas: HTMLCanvasElement | null,
  peaks: number[],
  progressRatio = 0
) {
  if (!canvas) return;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const cssW = Math.max(160, canvas.clientWidth || canvas.width || 640);
  const cssH = Math.max(40, canvas.clientHeight || canvas.height || 68);
  const targetW = Math.round(cssW * dpr);
  const targetH = Math.round(cssH * dpr);
  if (canvas.width !== targetW || canvas.height !== targetH) {
    canvas.width = targetW;
    canvas.height = targetH;
  }

  ctx.save();
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, cssW, cssH);

  const cs = getComputedStyle(canvas);
  const activeColor = cs.getPropertyValue("--accent").trim() || "#f4b04a";
  const idleColor = cs.getPropertyValue("--text-3").trim() || "rgba(148, 163, 184, 0.45)";

  const arr =
    peaks && peaks.length > 0
      ? peaks
      : Array.from({ length: 68 }, (_, i) => 0.22 + 0.56 * Math.abs(Math.sin(i * 0.35)));

  const barW = cssW / arr.length;
  const clampedProg = Math.max(0, Math.min(1, Number.isFinite(progressRatio) ? progressRatio : 0));

  for (let i = 0; i < arr.length; i++) {
    const ratio = i / arr.length;
    const amp = Math.max(0.06, Math.min(1, Number(arr[i] || 0)));
    const h = Math.max(4, amp * (cssH - 14));
    const x = i * barW + 1;
    const w = Math.max(2, barW - 2.5);
    const y = (cssH - h) / 2;

    if (ratio <= clampedProg && clampedProg > 0) {
      ctx.globalAlpha = 0.95;
      ctx.fillStyle = activeColor;
    } else {
      ctx.globalAlpha = 0.38;
      ctx.fillStyle = idleColor;
    }
    ctx.beginPath();
    if (typeof ctx.roundRect === "function") {
      ctx.roundRect(x, y, w, h, 2);
    } else {
      ctx.rect(x, y, w, h);
    }
    ctx.fill();
  }
  ctx.restore();
}

/** 根据音频名称生成稳定波形包络（用于音效库实时试听，与旧版 auditionLibraryTrack 一致） */
export function deterministicPeaks(name: string, length = 68): number[] {
  let seed = 0;
  for (let i = 0; i < name.length; i++) {
    seed = (seed * 31 + name.charCodeAt(i)) & 0xffff;
  }
  return Array.from({ length }, (_, i) => 0.18 + 0.72 * Math.abs(Math.sin((i + seed) * 0.43)));
}

export interface WaveformTrack {
  id: string;
  title: string;
  subtitle?: string;
  streamUrl: string;
  peaks?: number[];
  durationSec?: number;
  downloadName?: string;
}

export interface WaveformPlayerProps {
  track: WaveformTrack | null;
  /** 每次递增时自动开始播放（如点击列表中的「试听」按钮） */
  playToken?: number;
  height?: number;
  emptyLabel?: string;
  onPlayingChange?: (playing: boolean) => void;
}

export function WaveformPlayer({
  track,
  playToken = 0,
  height = 68,
  emptyLabel = "选择下方任意音频条目开始波形试听",
  onPlayingChange,
}: WaveformPlayerProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const rafRef = useRef<number>(0);

  const [playing, setPlaying] = useState(false);
  const [currentSec, setCurrentSec] = useState(0);
  const [durationSec, setDurationSec] = useState(0);

  const peaksRef = useRef<number[]>([]);
  peaksRef.current = track?.peaks?.length ? track.peaks : track ? deterministicPeaks(track.title) : [];

  const redraw = useCallback((ratio: number) => {
    drawStaticWaveformPeaks(canvasRef.current, peaksRef.current, ratio);
  }, []);

  const stopRaf = useCallback(() => {
    if (rafRef.current) {
      cancelAnimationFrame(rafRef.current);
      rafRef.current = 0;
    }
  }, []);

  const startRaf = useCallback(() => {
    stopRaf();
    const tick = () => {
      const el = audioRef.current;
      if (!el) return;
      const dur = Number.isFinite(el.duration) && el.duration > 0 ? el.duration : track?.durationSec || 0;
      const cur = el.currentTime || 0;
      const prog = dur > 0 ? cur / dur : 0;
      redraw(prog);
      setCurrentSec(cur);
      if (dur > 0) setDurationSec(dur);
      if (!el.paused && !el.ended) {
        rafRef.current = requestAnimationFrame(tick);
      }
    };
    rafRef.current = requestAnimationFrame(tick);
  }, [redraw, stopRaf, track?.durationSec]);

  // 初始与 ResizeObserver 重绘
  useEffect(() => {
    redraw(0);
    const cv = canvasRef.current;
    if (!cv || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      const el = audioRef.current;
      const prog = el && el.duration > 0 ? el.currentTime / el.duration : 0;
      redraw(prog);
    });
    ro.observe(cv);
    return () => ro.disconnect();
  }, [redraw, track?.id]);

  // 切换曲目或触发 playToken 时加载并播放
  useEffect(() => {
    const el = audioRef.current;
    stopRaf();
    setCurrentSec(0);
    setDurationSec(track?.durationSec || 0);
    redraw(0);

    if (!el) return;
    if (!track?.streamUrl) {
      el.pause();
      el.removeAttribute("src");
      el.load();
      setPlaying(false);
      onPlayingChange?.(false);
      return;
    }

    const nextSrc = authMediaUrl(track.streamUrl);
    if (el.src !== nextSrc) {
      el.src = nextSrc;
    }
    if (playToken > 0) {
      el.currentTime = 0;
      el.play()
        .then(() => {
          setPlaying(true);
          onPlayingChange?.(true);
          startRaf();
        })
        .catch(() => {
          setPlaying(false);
          onPlayingChange?.(false);
        });
    }
  }, [track?.id, track?.streamUrl, track?.durationSec, playToken, redraw, startRaf, stopRaf, onPlayingChange]);

  // 卸载时彻底停止音频与动画帧
  useEffect(() => {
    return () => {
      stopRaf();
      const el = audioRef.current;
      if (el) {
        el.pause();
        el.removeAttribute("src");
        el.load();
      }
    };
  }, [stopRaf]);

  const togglePlay = () => {
    const el = audioRef.current;
    if (!el || !track?.streamUrl) return;
    if (!el.paused && !el.ended) {
      el.pause();
    } else {
      if (!el.src) el.src = authMediaUrl(track.streamUrl);
      el.play().catch(() => null);
    }
  };

  const handleSeek = (e: MouseEvent<HTMLCanvasElement>) => {
    const el = audioRef.current;
    const cv = canvasRef.current;
    if (!el || !cv || !track?.streamUrl) return;
    const rect = cv.getBoundingClientRect();
    if (rect.width <= 0) return;
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const dur = Number.isFinite(el.duration) && el.duration > 0 ? el.duration : track.durationSec || 0;
    if (dur > 0) {
      el.currentTime = ratio * dur;
      setCurrentSec(el.currentTime);
      redraw(ratio);
    }
  };

  const resolvedDur = durationSec || track?.durationSec || 0;

  return (
    <div className={s.player}>
      <div className={s.playerHead}>
        <button
          type="button"
          className={s.playBtn}
          disabled={!track?.streamUrl}
          onClick={togglePlay}
          aria-label={playing ? "暂停" : "播放"}
        >
          {playing ? <Pause /> : <Play />}
        </button>

        <div className={s.playerInfo}>
          <div className={s.playerTitle}>
            {track ? track.title : <span className="hh-muted">{emptyLabel}</span>}
          </div>
          <div className={s.playerSub}>
            {track?.subtitle || (track ? "点击波形任意位置可拖动进度" : "Canvas 实时包络可视化试听")}
          </div>
        </div>

        <span className={s.playerTime}>
          {fmtDuration(currentSec)} / {fmtDuration(resolvedDur)}
        </span>

        {track?.streamUrl && (
          <a
            href={authMediaUrl(track.streamUrl)}
            download={track.downloadName || `${track.title}.wav`}
            style={{ display: "inline-flex" }}
          >
            <IconButton label="下载音频" size="sm">
              <Download />
            </IconButton>
          </a>
        )}
      </div>

      <div className={s.wave}>
        <canvas
          ref={canvasRef}
          height={height}
          style={{ height }}
          className={track?.streamUrl ? s.waveSeek : undefined}
          onClick={handleSeek}
        />
      </div>

      <audio
        ref={audioRef}
        preload="none"
        onPlay={() => {
          setPlaying(true);
          onPlayingChange?.(true);
          startRaf();
        }}
        onPause={() => {
          setPlaying(false);
          onPlayingChange?.(false);
          stopRaf();
        }}
        onEnded={() => {
          setPlaying(false);
          onPlayingChange?.(false);
          stopRaf();
          redraw(1);
        }}
        onLoadedMetadata={(e) => {
          const d = e.currentTarget.duration;
          if (Number.isFinite(d) && d > 0) setDurationSec(d);
        }}
        style={{ display: "none" }}
      />

      {!track && (
        <div className="hh-row hh-xs hh-subtle" style={{ justifyContent: "flex-end" }}>
          <Volume2 size={12} /> 离开窗口自动停止播放
        </div>
      )}
    </div>
  );
}
