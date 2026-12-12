import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import {
  BookmarkPlus,
  ChevronDown,
  ChevronUp,
  Download,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Square,
  Volume2,
  VolumeX,
} from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import { fmtDuration } from "@/core/format";
import { Badge, Button, IconButton } from "@/ui";
import s from "./create.module.css";
import al from "./AudioLibrary.module.css";

const MAX_FULL_DECODE_BYTES = 15 * 1024 * 1024; // 15 MB ceiling for background WebAudio full PCM decode
const MAX_FULL_DECODE_SEC = 240; // 4 min ceiling (e.g. 8-min MP3 skips heavy full-PCM decode to stay silky smooth!)
const STORAGE_VOL_KEY = "huahua_v6_audio_volume";

export interface WaveformTrack {
  id: string;
  title: string;
  subtitle?: string;
  sourceLabel?: string;
  streamUrl: string;
  /** Optional real pre-cached 480-byte uint8 base64 waveform from 音乐音效索引只读缓存.json */
  waveformData?: string;
  /** Optional real decoded peaks (0..1) */
  peaks?: number[];
  durationSec?: number;
  fileSizeBytes?: number;
  preview?: boolean;
  downloadName?: string;
  downloadUrl?: string;
}

export interface WaveformPlayerProps {
  track: WaveformTrack | null;
  playToken?: number;
  height?: number;
  emptyLabel?: string;
  cuePoints?: number[];
  onAddCue?: (seconds: number) => void;
  onRemoveCue?: (index: number) => void;
  onPlayingChange?: (playing: boolean) => void;
  /** Modern Dock enhancements */
  dockMode?: boolean;
  defaultExpanded?: boolean;
  hasPrev?: boolean;
  hasNext?: boolean;
  onPrev?: () => void;
  onNext?: () => void;
  onDownload?: () => void;
  extraActions?: ReactNode;
}

function decodeCachedBase64Peaks(b64?: string): Float32Array | null {
  if (!b64) return null;
  try {
    const bin = atob(b64);
    if (!bin.length) return null;
    const arr = new Float32Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
      arr[i] = bin.charCodeAt(i) / 255;
    }
    return arr;
  } catch {
    return null;
  }
}

function loadSavedVolume(): number {
  try {
    const raw = localStorage.getItem(STORAGE_VOL_KEY);
    if (raw !== null) {
      const v = Number(raw);
      if (Number.isFinite(v) && v >= 0 && v <= 1) return v;
    }
  } catch {
    /* ignore */
  }
  return 0.85;
}

interface DecodedChannels {
  left: Float32Array;
  right: Float32Array | null;
  sampleRate: number;
  duration: number;
}

function drawDualChannelWave(
  canvas: HTMLCanvasElement | null,
  decoded: DecodedChannels | null,
  cachedPeaks: Float32Array | null,
  startSec: number,
  endSec: number,
  playedSec: number,
  totalDur: number,
  cuePoints: number[],
  statusText: string
) {
  if (!canvas) return;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const parentW = canvas.parentElement?.clientWidth || 0;
  const cssW = Math.max(120, Math.floor(parentW || canvas.clientWidth || 320));
  const cssH = Math.max(48, Math.floor(canvas.clientHeight || 74));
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
  const rightActiveColor = cs.getPropertyValue("--info").trim() || "#6ea8e6";
  const idleColor = cs.getPropertyValue("--text-3").trim() || "rgba(148, 163, 184, 0.55)";
  const borderColor = cs.getPropertyValue("--border").trim() || "rgba(148, 163, 184, 0.25)";

  const dur = Math.max(0.05, decoded?.duration || totalDur || 1);
  const sTime = Math.max(0, startSec);
  const eTime = Math.min(dur, Math.max(sTime + 0.05, endSec));
  const span = Math.max(0.05, eTime - sTime);
  const stereo = Boolean(decoded && decoded.right);

  ctx.strokeStyle = borderColor;
  ctx.lineWidth = 1;
  if (stereo) {
    ctx.beginPath();
    ctx.moveTo(0, cssH * 0.27);
    ctx.lineTo(cssW, cssH * 0.27);
    ctx.moveTo(0, cssH * 0.73);
    ctx.lineTo(cssW, cssH * 0.73);
    ctx.stroke();
  } else {
    ctx.beginPath();
    ctx.moveTo(0, cssH / 2);
    ctx.lineTo(cssW, cssH / 2);
    ctx.stroke();
  }

  if (!decoded && !cachedPeaks) {
    // Draw clean played-progress indicator even before WebAudio detail decode finishes
    const ratio = Math.max(0, Math.min(1, (playedSec - sTime) / span));
    if (ratio > 0) {
      ctx.fillStyle = activeColor;
      ctx.globalAlpha = 0.16;
      ctx.fillRect(0, 0, cssW * ratio, cssH);
      ctx.globalAlpha = 1;
    }
    ctx.fillStyle = idleColor;
    ctx.font = "12px 'Microsoft YaHei UI', sans-serif";
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillText(statusText || "HTTP 206 边下边播中…", cssW / 2, cssH / 2);
    ctx.restore();
    return;
  }

  const bars = Math.max(24, Math.floor(cssW / 2.5));
  const barStep = cssW / bars;
  const barW = Math.max(1.2, barStep - 0.8);

  const samplePeak = (ch: Float32Array, sr: number, t0: number, t1: number): number => {
    const lo = Math.max(0, Math.floor(t0 * sr));
    const hi = Math.min(ch.length, Math.ceil(t1 * sr));
    if (hi <= lo) return 0;
    const stride = Math.max(1, Math.floor((hi - lo) / 32));
    let peak = 0;
    for (let j = lo; j < hi; j += stride) {
      const a = Math.abs(ch[j] || 0);
      if (a > peak) peak = a;
    }
    return Math.min(1, peak);
  };

  for (let i = 0; i < bars; i++) {
    const t0 = sTime + (span * i) / bars;
    const t1 = sTime + (span * (i + 1)) / bars;
    const px = i * barStep;
    const isPlayed = t1 <= playedSec;

    if (decoded && stereo && decoded.right) {
      const pL = samplePeak(decoded.left, decoded.sampleRate, t0, t1);
      const pR = samplePeak(decoded.right, decoded.sampleRate, t0, t1);
      const hL = Math.max(1.5, pL * (cssH * 0.22));
      const hR = Math.max(1.5, pR * (cssH * 0.22));

      ctx.globalAlpha = isPlayed ? 0.95 : 0.42;
      ctx.fillStyle = isPlayed ? activeColor : idleColor;
      ctx.fillRect(px, cssH * 0.27 - hL, barW, hL * 2);

      ctx.fillStyle = isPlayed ? rightActiveColor : idleColor;
      ctx.fillRect(px, cssH * 0.73 - hR, barW, hR * 2);
    } else {
      let peak = 0;
      if (decoded) {
        peak = samplePeak(decoded.left, decoded.sampleRate, t0, t1);
      } else if (cachedPeaks && cachedPeaks.length > 0) {
        const pi = Math.max(0, Math.min(cachedPeaks.length - 1, Math.floor((t0 / dur) * cachedPeaks.length)));
        peak = cachedPeaks[pi] || 0;
      }
      const ph = Math.max(1.5, peak * (cssH * 0.43));
      ctx.globalAlpha = isPlayed ? 0.95 : 0.42;
      ctx.fillStyle = isPlayed ? activeColor : idleColor;
      ctx.fillRect(px, cssH / 2 - ph, barW, ph * 2);
    }
  }

  // Cue Point markers
  ctx.globalAlpha = 1;
  for (let i = 0; i < cuePoints.length; i++) {
    const cSec = cuePoints[i];
    if (cSec < sTime || cSec > eTime) continue;
    const cx = ((cSec - sTime) / span) * cssW;
    ctx.strokeStyle = "#f59e0b";
    ctx.lineWidth = 1.5;
    ctx.beginPath();
    ctx.moveTo(cx, 0);
    ctx.lineTo(cx, cssH);
    ctx.stroke();

    ctx.fillStyle = "#f59e0b";
    ctx.beginPath();
    ctx.moveTo(cx - 4, 0);
    ctx.lineTo(cx + 4, 0);
    ctx.lineTo(cx, 6);
    ctx.closePath();
    ctx.fill();
  }

  // Playhead
  if (playedSec >= sTime && playedSec <= eTime) {
    const px = ((playedSec - sTime) / span) * cssW;
    ctx.strokeStyle = "#ef4444";
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(px, 0);
    ctx.lineTo(px, cssH);
    ctx.stroke();
  }

  ctx.restore();
}

/**
 * 兼容导出：供外部轻量静态条形渲染使用（仅渲染真实 peaks，绝不伪造正弦波数组）
 */
export function drawStaticWaveformPeaks(
  canvas: HTMLCanvasElement | null,
  peaks: number[],
  progressRatio = 0
) {
  const arr = peaks && peaks.length > 0 ? Float32Array.from(peaks) : null;
  drawDualChannelWave(canvas, null, arr, 0, 1, progressRatio, 1, [], "暂无波形数据");
}

/**
 * 专业丝滑波形试听引擎：
 * - 点击播放立即通过 <audio> HTTP 206 Range 边下边播（100ms 内出声），绝不阻塞等待完整解码！
 * - 对已有 cached waveformData 或 >20MB 大音频优先轻量渲染，后台异步解锁双声道细节且解码失败绝不中断播放！
 * - 内置平滑音量滑块、静音、进度拖拽、上一首/下一首、可折叠双声道波形与 Cue 标记点。
 */
export function WaveformPlayer({
  track,
  playToken = 0,
  height = 80,
  emptyLabel = "点击任意热门配乐、云端曲库或音效立即试听",
  cuePoints = [],
  onAddCue,
  onRemoveCue,
  onPlayingChange,
  dockMode = false,
  defaultExpanded = !dockMode,
  hasPrev = false,
  hasNext = false,
  onPrev,
  onNext,
  onDownload,
  extraActions,
}: WaveformPlayerProps) {
  const overallRef = useRef<HTMLCanvasElement | null>(null);
  const detailRef = useRef<HTMLCanvasElement | null>(null);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const rafRef = useRef<number>(0);
  const seekingRef = useRef<boolean>(false);

  const decodedRef = useRef<DecodedChannels | null>(null);
  const cachedPeaksRef = useRef<Float32Array | null>(null);
  const redrawRef = useRef<(cur: number, dur?: number) => void>(() => {});

  const [expanded, setExpanded] = useState<boolean>(defaultExpanded);
  const [playing, setPlaying] = useState(false);
  const [currentSec, setCurrentSec] = useState(0);
  const [durationSec, setDurationSec] = useState(0);
  const [decodeState, setDecodeState] = useState<string>("");
  const [channelCount, setChannelCount] = useState<number>(0);
  const [playbackError, setPlaybackError] = useState<string>("");
  const [volume, setVolume] = useState<number>(() => loadSavedVolume());
  const [muted, setMuted] = useState<boolean>(false);

  const cuesRef = useRef<number[]>(cuePoints);
  cuesRef.current = cuePoints;
  const showWaveforms = !dockMode || expanded;

  const redraw = useCallback(
    (curSec: number, durOverride?: number) => {
      if (!showWaveforms) return;
      const dec = decodedRef.current;
      const dur = dec?.duration || durOverride || durationSec || track?.durationSec || 0;
      const safeDur = dur > 0 ? dur : 15;
      drawDualChannelWave(
        overallRef.current,
        dec,
        cachedPeaksRef.current,
        0,
        safeDur,
        curSec,
        safeDur,
        cuesRef.current,
        track ? decodeState || "HTTP 206 流式播放中…" : emptyLabel
      );
      const winStart = Math.max(0, Math.min(Math.max(0, safeDur - 15), curSec - 7.5));
      const winEnd = Math.min(safeDur, winStart + 15);
      drawDualChannelWave(
        detailRef.current,
        dec,
        cachedPeaksRef.current,
        winStart,
        winEnd,
        curSec,
        safeDur,
        cuesRef.current,
        track ? decodeState || "15 秒细节波形" : "播放时自动跟随 15 秒窗口"
      );
    },
    [decodeState, durationSec, emptyLabel, showWaveforms, track]
  );

  redrawRef.current = redraw;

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
      const cur = el.currentTime || 0;
      const dur =
        Number.isFinite(el.duration) && el.duration > 0
          ? el.duration
          : decodedRef.current?.duration || track?.durationSec || 0;
      if (!seekingRef.current) {
        setCurrentSec(cur);
      }
      if (dur > 0) setDurationSec(dur);
      redrawRef.current(cur, dur);
      if (!el.paused && !el.ended) {
        rafRef.current = requestAnimationFrame(tick);
      }
    };
    rafRef.current = requestAnimationFrame(tick);
  }, [stopRaf, track?.durationSec]);

  // Sync volume & mute to <audio>
  useEffect(() => {
    const el = audioRef.current;
    if (el) {
      el.volume = muted ? 0 : volume;
      el.muted = muted;
    }
    try {
      localStorage.setItem(STORAGE_VOL_KEY, String(volume));
    } catch {
      /* ignore */
    }
  }, [volume, muted]);

  // Redraw when cues, expansion, or container resize changes (use rAF for jitter-free first paint)
  useEffect(() => {
    if (!showWaveforms) return;
    const frame = requestAnimationFrame(() => {
      redraw(audioRef.current?.currentTime || 0);
    });
    const cv1 = overallRef.current?.parentElement || overallRef.current;
    const cv2 = detailRef.current?.parentElement || detailRef.current;
    if (typeof ResizeObserver === "undefined") {
      return () => cancelAnimationFrame(frame);
    }
    const ro = new ResizeObserver(() => {
      redraw(audioRef.current?.currentTime || 0);
    });
    if (cv1) ro.observe(cv1);
    if (cv2) ro.observe(cv2);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, [cuePoints, showWaveforms, redraw]);

  useEffect(() => {
    const el = audioRef.current;
    stopRaf();
    seekingRef.current = false;
    setCurrentSec(0);
    setDurationSec(track?.durationSec || 0);
    setPlaying(false);
    onPlayingChange?.(false);
    setPlaybackError("");
    setDecodeState("");
    if (!el || !track?.streamUrl) return;
    let disposed = false;
    let timeout = 0;
    const clearWait = () => window.clearTimeout(timeout);
    const wait = () => {
      clearWait();
      timeout = window.setTimeout(() => {
        if (disposed || el.paused || el.ended) return;
        el.pause();
        el.removeAttribute("src");
        el.load();
        setPlaybackError("加载超时，请重新播放或切换曲目");
      }, 12000);
    };
    el.addEventListener("waiting", wait);
    el.addEventListener("play", wait);
    el.addEventListener("playing", clearWait);
    el.addEventListener("pause", clearWait);
    el.volume = muted ? 0 : volume;
    el.muted = muted;
    el.src = authMediaUrl(track.streamUrl);
    if (playToken > 0) {
      el.play().catch(err => {
        if (disposed || err.name === "AbortError" || el.error) return;
        setPlaybackError("无法开始播放，请点击播放重试");
      });
    }
    return () => {
      disposed = true;
      clearWait();
      stopRaf();
      el.removeEventListener("waiting", wait);
      el.removeEventListener("play", wait);
      el.removeEventListener("playing", clearWait);
      el.removeEventListener("pause", clearWait);
      el.pause();
      el.removeAttribute("src");
      el.load();
    };
  }, [track?.id, track?.streamUrl, playToken, stopRaf]);

  // 2) NON-BLOCKING Background Waveform Decode Effect (only runs when waveforms visible & <=20MB!)
  useEffect(() => {
    const redraw = (cur: number, dur?: number) => redrawRef.current(cur, dur);
    decodedRef.current = null;
    cachedPeaksRef.current = track?.peaks?.length
      ? Float32Array.from(track.peaks)
      : decodeCachedBase64Peaks(track?.waveformData);
    setChannelCount(0);

    if (!track?.streamUrl) {
      setDecodeState("");
      redraw(0, 0);
      return;
    }

    const hasCached = Boolean(cachedPeaksRef.current && cachedPeaksRef.current.length > 0);
    if (hasCached) {
      setDecodeState("已秒载索引缓存波形 · 点击波形或进度条精准跳转");
      redraw(audioRef.current?.currentTime || 0, track.durationSec || 0);
    }

    // Skip full-buffer PCM decode when Dock is collapsed, file > 15MB, or long audio > 4min (e.g. 8min MP3)!
    if (!showWaveforms || track.preview) {
      return;
    }
    const knownDur = track.durationSec || durationSec || 0;
    const isTooLarge = Boolean(track.fileSizeBytes && track.fileSizeBytes > MAX_FULL_DECODE_BYTES);
    const isTooLong = knownDur > MAX_FULL_DECODE_SEC;
    if (isTooLarge || isTooLong) {
      const reason = isTooLong ? `长音频 ${fmtDuration(knownDur)}` : ">15MB 大音频";
      setDecodeState(
        hasCached
          ? `索引缓存波形（${reason}极速流播 · 点击精准跳转）`
          : `${reason}极速流播模式（HTTP 206 即时拖动 · 已跳过全量解码）`
      );
      redraw(audioRef.current?.currentTime || 0, knownDur);
      return;
    }

    const srcUrl = authMediaUrl(track.streamUrl);
    if (!hasCached) {
      setDecodeState("边下边播中 · 后台加载双声道波形…");
      redraw(audioRef.current?.currentTime || 0, track.durationSec || 0);
    }

    const abort = new AbortController();
    let audioCtx: AudioContext | null = null;

    // Delay background fetch 260ms so <audio> HTTP 206 playback starts within <100ms uncontended!
    const timer = window.setTimeout(() => {
      fetch(srcUrl, { signal: abort.signal })
        .then(async (resp) => {
          if (!resp.ok) {
            throw new Error(`HTTP ${resp.status}`);
          }
          const cl = Number(resp.headers.get("content-length") || 0);
          if (cl > MAX_FULL_DECODE_BYTES) {
            abort.abort();
            setDecodeState(
              hasCached
                ? "索引缓存波形（>15MB 大音频极速流播 · 点击精准跳转）"
                : "大文件极速流播模式（>15MB · HTTP 206 即时拖动）"
            );
            return null;
          }
          return resp.arrayBuffer();
        })
        .then((buf) => {
          if (!buf || abort.signal.aborted) return null;
          const AudioCtxCtor =
            window.AudioContext ||
            (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
          if (!AudioCtxCtor) return null;
          audioCtx = new AudioCtxCtor();
          return audioCtx.decodeAudioData(buf);
        })
        .then((audioBuf) => {
          if (!audioBuf || abort.signal.aborted) return;
          const left = audioBuf.getChannelData(0).slice();
          const right = audioBuf.numberOfChannels > 1 ? audioBuf.getChannelData(1).slice() : null;
          decodedRef.current = {
            left,
            right,
            sampleRate: audioBuf.sampleRate,
            duration: audioBuf.duration,
          };
          setChannelCount(audioBuf.numberOfChannels);
          if (!Number.isFinite(audioRef.current?.duration)) setDurationSec(audioBuf.duration);
          setDecodeState(
            audioBuf.numberOfChannels > 1
              ? `真实双声道波形 (${audioBuf.sampleRate} Hz) · 点击任意位置跳转`
              : `真实单声道波形 (${audioBuf.sampleRate} Hz) · 点击任意位置跳转`
          );
          redraw(audioRef.current?.currentTime || 0, audioBuf.duration);
        })
        .catch(() => {
          // Decode failure NEVER interrupts live <audio> playback!
          if (abort.signal.aborted) return;
          setDecodeState(
            hasCached
              ? "使用索引缓存波形 · 点击任意位置跳转"
              : "HTTP 206 流式播放中 · 支持进度条拖拽"
          );
          redraw(audioRef.current?.currentTime || 0, track.durationSec || 0);
        })
        .finally(() => {
          if (audioCtx) {
            audioCtx.close().catch(() => null);
          }
        });
    }, 260);

    return () => {
      window.clearTimeout(timer);
      abort.abort();
      if (audioCtx) {
        audioCtx.close().catch(() => null);
      }
    };
  }, [track?.id, track?.streamUrl, track?.waveformData, track?.fileSizeBytes, track?.durationSec, showWaveforms]);

  const togglePlay = () => {
    const el = audioRef.current;
    if (!el || !track?.streamUrl) return;
    if (!el.paused && !el.ended) {
      el.pause();
    } else {
      if (!el.src || el.error) {
        const u = authMediaUrl(track.streamUrl);
        el.src = u;
      }
      setPlaybackError("");
      el.play().catch((err) => {
        if (el === audioRef.current && err.name !== "AbortError" && !el.error) setPlaybackError("无法播放该音频");
      });
    }
  };

  const handleStop = () => {
    const el = audioRef.current;
    if (!el) return;
    el.pause();
    el.currentTime = 0;
    setPlaying(false);
    setCurrentSec(0);
    onPlayingChange?.(false);
    stopRaf();
    redraw(0);
  };

  const seekToTime = (targetSec: number) => {
    const el = audioRef.current;
    if (!el || !track?.streamUrl) return;
    const dur =
      Number.isFinite(el.duration) && el.duration > 0
        ? el.duration
        : decodedRef.current?.duration || track.durationSec || 0;
    if (dur <= 0) return;
    const clamped = Math.max(0, Math.min(dur, targetSec));
    try {
      el.currentTime = clamped;
    } catch {
      /* ignore */
    }
    setCurrentSec(clamped);
    redraw(clamped, dur);
  };

  const handleCanvasSeek = (detailMode: boolean) => (e: MouseEvent<HTMLCanvasElement>) => {
    const cv = detailMode ? detailRef.current : overallRef.current;
    if (!cv || !track?.streamUrl) return;
    const rect = cv.getBoundingClientRect();
    if (rect.width <= 0) return;
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const dur = decodedRef.current?.duration || durationSec || track.durationSec || 0;
    if (dur <= 0) return;
    let start = 0;
    let end = dur;
    if (detailMode) {
      start = Math.max(0, Math.min(Math.max(0, dur - 15), currentSec - 7.5));
      end = Math.min(dur, start + 15);
    }
    seekToTime(start + (end - start) * ratio);
  };

  const resolvedDur = durationSec || track?.durationSec || 0;
  const detailStart = Math.max(0, Math.min(Math.max(0, resolvedDur - 15), currentSec - 7.5));
  const detailEnd = Math.min(resolvedDur || 15, detailStart + 15);

  return (
    <div className={al.wfDock}>
      {/* Main Transport + Progress + Volume + Primary Actions Row */}
      <div className={al.wfTopRow}>
        <div className={al.wfTransport}>
          {onPrev && (
            <IconButton label="上一首" size="sm" disabled={!hasPrev} onClick={onPrev}>
              <SkipBack size={14} />
            </IconButton>
          )}
          <button
            type="button"
            className={al.wfMainPlay}
            disabled={!track?.streamUrl}
            onClick={togglePlay}
            aria-label={playing ? "暂停" : "播放"}
          >
            {playing ? <Pause size={17} /> : <Play size={17} />}
          </button>
          {onNext && (
            <IconButton label="下一首" size="sm" disabled={!hasNext} onClick={onNext}>
              <SkipForward size={14} />
            </IconButton>
          )}
          <IconButton label="停止" size="sm" disabled={!track?.streamUrl} onClick={handleStop}>
            <Square size={13} />
          </IconButton>
        </div>

        <div className={al.wfInfo}>
          <div className={al.wfTitleRow}>
            <span className={al.wfTitle} title={track?.title || ""}>
              {track ? track.title : <span className="hh-muted">{emptyLabel}</span>}
            </span>
            {track?.sourceLabel && <Badge tone="accent">{track.sourceLabel}</Badge>}
            {channelCount > 1 && <Badge tone="info">L/R</Badge>}
          </div>
          <div className={playbackError ? al.wfSubErr : al.wfSub}>
            {playbackError
              ? `⚠ ${playbackError}`
              : track?.subtitle || decodeState || "请选择音轨"}
          </div>
        </div>

        {/* Smooth Seek Slider */}
        <div className={al.wfSeekRow}>
          <span className={al.wfTime}>{fmtDuration(currentSec)}</span>
          <input
            type="range"
            className={al.wfRange}
            min={0}
            max={resolvedDur > 0 ? resolvedDur : 1}
            step={0.05}
            disabled={!track?.streamUrl || resolvedDur <= 0}
            value={Math.min(currentSec, resolvedDur || 1)}
            onPointerDown={(e) => {
              e.currentTarget.setPointerCapture(e.pointerId);
              seekingRef.current = true;
            }}
            onLostPointerCapture={() => { seekingRef.current = false; }}
            onBlur={() => { seekingRef.current = false; }}
            onChange={(e) => {
              const v = Number(e.target.value);
              setCurrentSec(v);
              seekToTime(v);
            }}
            aria-label="播放进度"
          />
          <span className={al.wfTime}>{fmtDuration(resolvedDur)}</span>
        </div>

        {/* Smooth Volume + Mute */}
        <div className={al.wfVolBox}>
          <IconButton
            size="sm"
            label={muted || volume === 0 ? "取消静音" : "静音"}
            onClick={() => setMuted((m) => !m)}
          >
            {muted || volume === 0 ? <VolumeX size={14} /> : <Volume2 size={14} />}
          </IconButton>
          <input
            type="range"
            className={al.wfVolRange}
            min={0}
            max={1}
            step={0.02}
            value={muted ? 0 : volume}
            onChange={(e) => {
              const v = Number(e.target.value);
              setVolume(v);
              if (v > 0 && muted) setMuted(false);
            }}
            aria-label="音量"
          />
        </div>

        {/* Actions */}
        <div className={al.wfActions}>
          {dockMode && (
            <Button
              size="sm"
              variant="ghost"
              icon={expanded ? <ChevronDown size={14} /> : <ChevronUp size={14} />}
              onClick={() => setExpanded((e) => !e)}
            >
              {expanded ? "收起波形" : "波形"}
            </Button>
          )}
          {extraActions}
          {track?.streamUrl && !track.preview &&
            (onDownload ? (
              <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={onDownload}>
                下载
              </Button>
            ) : (
              <a
                href={authMediaUrl(track.downloadUrl || track.streamUrl)}
                download={track.downloadName || `${track.title}.mp3`}
                className="hh-btn hh-btn--sm hh-btn--soft"
                title="下载真实音频"
              >
                <Download size={13} />
                下载
              </a>
            ))}
        </div>
      </div>

      {/* Expandable Dual-Channel Waveform + Cue Point Strip */}
      {showWaveforms && (
        <div className={al.wfWavePanel}>
          <div className={al.wfWaveGrid}>
            <div className={al.wfWaveBox}>
              <div className={al.wfWaveBoxHead}>
                <strong>整体音频波形{channelCount > 1 ? "（左 / 右声道）" : ""}</strong>
                <span className="hh-mono">
                  {fmtDuration(currentSec)} / {fmtDuration(resolvedDur)}
                </span>
              </div>
              <div className={al.wfCanvasWrap}>
                <canvas
                  ref={overallRef}
                  style={{ height }}
                  className={`${al.wfCanvas} ${track?.streamUrl ? al.wfCanvasSeek : ""}`}
                  onClick={handleCanvasSeek(false)}
                />
              </div>
            </div>

            <div className={al.wfWaveBox}>
              <div className={al.wfWaveBoxHead}>
                <strong>当前 15 秒细节波形（点击精确跳转）</strong>
                <span className="hh-mono">
                  {fmtDuration(detailStart)} - {fmtDuration(detailEnd)}
                </span>
              </div>
              <div className={al.wfCanvasWrap}>
                <canvas
                  ref={detailRef}
                  style={{ height }}
                  className={`${al.wfCanvas} ${track?.streamUrl ? al.wfCanvasSeek : ""}`}
                  onClick={handleCanvasSeek(true)}
                />
              </div>
            </div>
          </div>

          {track && (
            <div className={s.cueBar}>
              {onAddCue && (
                <Button
                  size="sm"
                  variant="soft"
                  icon={<BookmarkPlus size={13} />}
                  onClick={() => onAddCue(Number(currentSec.toFixed(2)))}
                >
                  标记 Cue 点
                </Button>
              )}
              <span className="hh-xs hh-muted">Cue 卡点：</span>
              {cuePoints.length === 0 ? (
                <span className="hh-xs hh-subtle">播放或拖动波形到高潮卡点后点击「标记 Cue 点」即可持久保存</span>
              ) : (
                cuePoints.map((sec, idx) => (
                  <span
                    key={`${sec}_${idx}`}
                    className={s.cueChip}
                    title="点击立即跳转到该 Cue 点"
                    onClick={() => seekToTime(sec)}
                  >
                    <span>
                      #{idx + 1} {fmtDuration(sec)}
                    </span>
                    {onRemoveCue && (
                      <button
                        type="button"
                        className={s.cueChipDel}
                        title="移除此 Cue 点"
                        onClick={(e) => {
                          e.stopPropagation();
                          onRemoveCue(idx);
                        }}
                      >
                        ×
                      </button>
                    )}
                  </span>
                ))
              )}
            </div>
          )}
        </div>
      )}

      <audio
        key={JSON.stringify([track?.id, track?.streamUrl, playToken])}
        ref={audioRef}
        preload="auto"
        onPlaying={() => {
          setPlaybackError("");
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
          redraw(resolvedDur, resolvedDur);
        }}
        onLoadedMetadata={(e) => {
          const d = e.currentTarget.duration;
          if (Number.isFinite(d) && d > 0) setDurationSec(d);
        }}
        onError={() => {
          stopRaf();
          setPlaying(false);
          onPlayingChange?.(false);
          setPlaybackError(track?.preview ? "试听源暂不可用，可点击洛雪音乐搜索该曲" : "音频暂不可用，请重试或检查共享目录和网络");
        }}
        style={{ display: "none" }}
      />
    </div>
  );
}
