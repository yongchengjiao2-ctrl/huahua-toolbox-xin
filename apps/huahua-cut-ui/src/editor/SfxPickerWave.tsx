import { useRef } from "react";

export const SECOND = 1_000_000;
export type RangeUs = { inUs: number; syncUs: number; outUs: number };
export const seconds = (us: number) => (us / SECOND).toFixed(3);
export const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));

export function placement(range: RangeUs, targetUs: number, length: number) {
  const { inUs, syncUs, outUs } = range;
  if (![inUs, syncUs, outUs, targetUs, length].every(Number.isSafeInteger) ||
      targetUs < 0 || inUs < 0 || syncUs < inUs || syncUs >= outUs || outUs > length) return;
  const start = Math.max(inUs, syncUs - targetUs);
  return { targetUs, inUs: start, syncUs, durationUs: outUs - start };
}

// Retain the strongest rising edge in each display column at ~2ms resolution.
export function analyse(buffer: AudioBuffer, start = 0, total = 0) {
  const base = start * SECOND;
  const length = base + Math.round(buffer.duration * SECOND);
  const step = Math.max(1, Math.round(buffer.sampleRate / 500));
  const channels = Array.from({ length: buffer.numberOfChannels }, (_, i) => buffer.getChannelData(i));
  const peaks = new Float32Array(600);
  const edges = new Float32Array(600);
  const times = new Float64Array(600);
  let previous = 0;
  for (let i = 0; i < buffer.length; i += step) {
    const k = Math.floor(i * peaks.length / buffer.length);
    let peak = 0;
    for (const data of channels) {
      for (let j = i; j < Math.min(buffer.length, i + step); j++) peak = Math.max(peak, Math.abs(data[j]));
    }
    peaks[k] = Math.max(peaks[k], peak);
    if (peak - previous > edges[k]) {
      edges[k] = peak - previous;
      times[k] = base + Math.round(i * SECOND / buffer.sampleRate);
    }
    previous = Math.max(peak, previous * 0.88);
  }
  const max = Math.max(0.001, ...peaks);
  const path = Array.from(peaks, (v, i) => {
    const h = Math.round(39 * v / max);
    return `M${i} ${40 - h}v${2 * h}`;
  }).join("");
  function transient(from: number, to: number) {
    let best = max * 0.04;
    let at: number | undefined;
    edges.forEach((v, i) => {
      if (times[i] >= from && times[i] < to && v > best) {
        best = v;
        at = times[i];
      }
    });
    return at;
  }
  return { buffer, base, total, length, path, transient };
}

export type Sound = ReturnType<typeof analyse>;

export function SfxPickerWave({ sound, range, change }: {
  sound: Sound; range: RangeUs; change: (r: RangeUs) => void;
}) {
  const drag = useRef<{ x: number; at: number; mode: string; original: RangeUs } | null>(null);
  const { length, base } = sound;
  const { inUs, outUs, syncUs } = range;
  const pct = (t: number) => 100 * (t - base) / (length - base) + "%";
  function time(e: React.PointerEvent<HTMLDivElement>) {
    const rect = e.currentTarget.getBoundingClientRect();
    return clamp(base + Math.round((e.clientX - rect.left) / rect.width * (length - base)), base, length);
  }
  function move(e: React.PointerEvent<HTMLDivElement>, end = false) {
    const d = drag.current;
    if (!d || !e.currentTarget.hasPointerCapture(e.pointerId)) return;
    const t = time(e);
    const r = d.original;
    if (d.mode === "sync" || (d.mode === "range" && Math.abs(e.clientX - d.x) < 3)) {
      if (end || d.mode === "sync") change({ ...r, syncUs: clamp(t, r.inUs, r.outUs - 1) });
      return;
    }
    const a = d.mode === "left" ? Math.min(t, r.outUs - 1) : d.mode === "right" ? r.inUs : Math.min(t, d.at);
    const b = d.mode === "right" ? Math.max(t, r.inUs + 1) : d.mode === "left" ? r.outUs : Math.max(t, d.at);
    if (b > a) change({ inUs: a, outUs: b, syncUs: clamp(r.syncUs, a, b - 1) });
  }
  return <div className="sfx-wave" tabIndex={0} aria-label="拖动框选，单击设置同步点，左右键微调一帧"
    onPointerDown={e => {
      if (!e.isPrimary || e.button !== 0) return;
      e.currentTarget.focus();
      e.currentTarget.setPointerCapture(e.pointerId);
      drag.current = { x: e.clientX, at: time(e), mode: (e.target as HTMLElement).dataset.mode || "range", original: range };
    }}
    onPointerMove={e => move(e)} onPointerUp={e => { move(e, true); drag.current = null; }}
    onPointerCancel={() => { drag.current = null; }}>
    <svg viewBox="0 0 600 80" preserveAspectRatio="none"><path d={sound.path} stroke="currentColor" /></svg>
    <div className="sfx-region" style={{ left: pct(inUs), width: pct(base + outUs - inUs) }} />
    <i data-mode="left" style={{ left: pct(inUs) }} />
    <i data-mode="right" style={{ left: pct(outUs) }} />
    <i data-mode="sync" style={{ left: pct(syncUs) }} />
  </div>;
}
