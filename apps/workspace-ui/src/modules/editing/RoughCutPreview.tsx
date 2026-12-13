import { useEffect, useMemo, useRef, useState } from "react";
import { Pause, Play, SkipBack } from "lucide-react";
import { authMediaUrl } from "@/core/conn";
import s from "./editing.module.css";

interface PreviewCue {
  startMs: number;
  endMs: number;
  textZh?: string;
  textEn?: string;
}

function streamUrl(path: string): string {
  return authMediaUrl(
    `/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(path)}&transcode=auto`,
  );
}

function fmt(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) sec = 0;
  const m = Math.floor(sec / 60);
  const ss = Math.floor(sec % 60);
  return `${m}:${String(ss).padStart(2, "0")}`;
}

/** 粗剪成片预览：按章节顺序连续播放，字幕按粗剪时间轴叠加，进度条可拖动到全片任意位置。 */
export function RoughCutPreview({
  chapters,
  cues,
}: {
  chapters: string[];
  cues: PreviewCue[];
}) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [durations, setDurations] = useState<number[]>(() =>
    chapters.map(() => 0),
  );
  const [idx, setIdx] = useState(0);
  const [local, setLocal] = useState(0);
  const [ratio,setRatio] = useState(9/16);
  const [playing, setPlaying] = useState(false);
  const [failed, setFailed] = useState(false);
  const pendingSeek = useRef<number | null>(null);
  const autoPlayNext = useRef(false);

  // 预读每个章节的时长，用于全片时间轴与字幕定位
  useEffect(() => {
    setDurations(chapters.map(() => 0));
    setIdx(0);
    setLocal(0);
    setFailed(false);
    const probes: HTMLVideoElement[] = [];
    chapters.forEach((path, i) => {
      const v = document.createElement("video");
      v.preload = "metadata";
      v.muted = true;
      v.onloadedmetadata = () => {
        const d = Number.isFinite(v.duration) ? v.duration : 0;
        setDurations((prev) => {
          const next = prev.slice();
          next[i] = d;
          return next;
        });
        v.removeAttribute("src");
        v.load();
      };
      v.src = streamUrl(path);
      probes.push(v);
    });
    return () => {
      probes.forEach((v) => {
        v.onloadedmetadata = null;
        v.removeAttribute("src");
        v.load();
      });
    };
  }, [chapters]);

  const offsets = useMemo(() => {
    const out: number[] = [];
    let acc = 0;
    for (const d of durations) {
      out.push(acc);
      acc += d || 0;
    }
    return out;
  }, [durations]);
  const total = durations.reduce((a, b) => a + (b || 0), 0);
  const globalSec = (offsets[idx] || 0) + local;
  const globalMs = globalSec * 1000;
  const cue = cues.find((c) => globalMs >= c.startMs && globalMs < c.endMs);

  const seekGlobal = (sec: number) => {
    let target = 0;
    for (let i = 0; i < durations.length; i++) {
      if (
        sec < (offsets[i] || 0) + (durations[i] || 0) ||
        i === durations.length - 1
      ) {
        target = i;
        break;
      }
    }
    const within = Math.max(0, sec - (offsets[target] || 0));
    if (target === idx && videoRef.current) {
      videoRef.current.currentTime = within;
      setLocal(within);
    } else {
      pendingSeek.current = within;
      autoPlayNext.current = playing;
      setIdx(target);
      setLocal(within);
    }
  };

  const toggle = () => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) void v.play().catch(() => setFailed(true));
    else v.pause();
  };

  if (chapters.length === 0) return null;

  return (
    <div className={s.rcPreview}>
      <div className={s.rcStage}>
        <video
          ref={videoRef}
          key={chapters[idx]}
          src={streamUrl(chapters[idx])}
          className={s.rcVideo}
          playsInline
          onClick={toggle}
          onLoadedMetadata={(e) => {
            const v = e.currentTarget;
            if (v.videoHeight) setRatio(v.videoWidth/v.videoHeight);
            if (pendingSeek.current != null) {
              e.currentTarget.currentTime = pendingSeek.current;
              pendingSeek.current = null;
            }
            if (autoPlayNext.current) {
              autoPlayNext.current = false;
              void e.currentTarget.play().catch(() => undefined);
            }
          }}
          onTimeUpdate={(e) => setLocal(e.currentTarget.currentTime)}
          onPlay={() => setPlaying(true)}
          onPause={() => setPlaying(false)}
          onError={() => setFailed(true)}
          onEnded={() => {
            if (idx < chapters.length - 1) {
              autoPlayNext.current = true;
              setIdx(idx + 1);
              setLocal(0);
            } else {
              setPlaying(false);
            }
          }}
        />
        {cue && (
          <div className={s.rcCaption} style={{width: `min(92%, ${92*ratio}cqh)`,fontSize:`min(22px, 7cqw, ${6.6*ratio}cqh)`}}>
            {cue.textZh && <div>{cue.textZh}</div>}
            {cue.textEn && <div className={s.rcCaptionEn}>{cue.textEn}</div>}
          </div>
        )}
        {failed && (
          <div className={s.rcFailed}>
            这段素材无法预览，请确认原片还在原位置
          </div>
        )}
      </div>
      <div className={s.rcBar}>
        <button
          type="button"
          className={s.rcBtn}
          onClick={() => seekGlobal(0)}
          title="回到开头"
          aria-label="回到开头"
        >
          <SkipBack />
        </button>
        <button
          type="button"
          className={s.rcBtn}
          onClick={toggle}
          title={playing ? "暂停" : "播放"}
          aria-label={playing ? "暂停" : "播放"}
        >
          {playing ? <Pause /> : <Play />}
        </button>
        <input
          type="range"
          className={s.rcRange}
          min={0}
          max={Math.max(total, 0.1)}
          step={0.05}
          value={Math.min(globalSec, total || 0)}
          onChange={(e) => seekGlobal(Number(e.target.value))}
          aria-label="成片进度"
        />
        <span className="hh-xs hh-mono hh-subtle">
          {fmt(globalSec)} / {fmt(total)}
        </span>
        <span className="hh-xs hh-subtle">
          第 {idx + 1}/{chapters.length} 段
        </span>
      </div>
    </div>
  );
}
