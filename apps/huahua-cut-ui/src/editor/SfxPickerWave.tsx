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

/** 对齐点默认落在这一段里最响的起音处；听不出起音的落在开头 */
export const loudest = (sound: Sound, inUs: number, outUs: number) => clamp(sound.transient(inUs, outUs) ?? inUs, inUs, outUs - 1);

type Grab = "left" | "right" | "sync" | "range";
/** 大波形：拖动框选，两端和对齐点都能拖，也能用方向键微调 */
export function SfxPickerWave({ sound, range, change, frameUs, bind }: {
  sound: Sound; range: RangeUs; /** pinned：对齐点是用户自己定的 */ change: (r: RangeUs, pinned: boolean) => void; frameUs: number; bind?: (el: HTMLElement | null) => void;
}) {
  const drag = useRef<{ x: number; at: number; mode: Grab; from: RangeUs; on: boolean } | null>(null);
  const { length, base } = sound, { inUs, outUs, syncUs } = range;
  const pct = (t: number) => (100 * (t - base)) / (length - base);
  const MIN = Math.min(20_000, length - base);
  function time(e: React.PointerEvent<HTMLDivElement>) {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(base + Math.round(((e.clientX - r.left) / r.width) * (length - base)), base, length);
  }
  const put = (mode: Grab, t: number, from: RangeUs) => {
    if (mode === "sync") return change({ ...from, syncUs: clamp(t, from.inUs, from.outUs - 1) }, true);
    const a = mode === "left" ? clamp(t, base, from.outUs - MIN) : from.inUs, b = mode === "right" ? clamp(t, from.inUs + MIN, length) : from.outUs;
    change({ inUs: a, outUs: b, syncUs: from.syncUs }, false);
  };
  function move(e: React.PointerEvent<HTMLDivElement>, end = false) {
    const d = drag.current;
    if (!d || !e.currentTarget.hasPointerCapture(e.pointerId)) return;
    const t = time(e);
    if (Math.abs(e.clientX - d.x) >= 3) d.on = true;
    if (d.mode !== "range") { if (d.on) put(d.mode, d.mode === "sync" ? t : t, d.from); return; }
    if (!d.on) { if (end) put("sync", t, d.from); return; } // 单击：对齐点放到这里
    const a = Math.min(t, d.at), b = Math.max(t, d.at);
    if (b - a >= MIN) change({ inUs: a, outUs: b, syncUs: d.from.syncUs }, false);
  }
  const key = (mode: Grab, at: number) => (e: React.KeyboardEvent) => {
    const dir = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0;
    if (!dir || e.ctrlKey || e.metaKey || e.altKey) return;
    e.preventDefault();
    e.stopPropagation();
    put(mode, Math.round(at + dir * (e.shiftKey ? 1000 : frameUs)), range);
  };
  const handle = (mode: Grab, at: number, name: string) => (
    <i data-mode={mode} role="slider" tabIndex={0} aria-label={name} aria-valuemin={base / SECOND} aria-valuemax={length / SECOND} aria-valuenow={at / SECOND} aria-valuetext={seconds(at) + " 秒"}
      title={`${name}：拖动，或按 ← → 移一帧，按住 Shift 移 1 毫秒`} style={{ left: pct(at) + "%" }} onKeyDown={key(mode, at)}>{mode === "sync" && <b className={pct(at) > 82 ? "flip" : ""}>对齐点</b>}</i>
  );
  const path = <svg viewBox="0 0 600 80" preserveAspectRatio="none" aria-hidden="true"><path d={sound.path} stroke="currentColor" strokeWidth="1.1" /></svg>;
  return <div className="sfx-wave" ref={bind} aria-label="拖动框选，单击放对齐点"
    onPointerDown={e => {
      if (!e.isPrimary || e.button !== 0) return;
      const el = e.target as HTMLElement, mode = (el.closest<HTMLElement>("[data-mode]")?.dataset.mode || "range") as Grab;
      e.preventDefault();
      if (mode !== "range") el.closest<HTMLElement>("[data-mode]")!.focus({ preventScroll: true });
      e.currentTarget.setPointerCapture(e.pointerId);
      drag.current = { x: e.clientX, at: time(e), mode, from: range, on: false };
    }}
    onPointerMove={e => move(e)} onPointerUp={e => { move(e, true); drag.current = null; }}
    onPointerCancel={() => { drag.current = null; }}>
    {path}
    <div className="cut" style={{ clipPath: `inset(0 ${100 - pct(outUs)}% 0 ${pct(inUs)}%)` }}>{path}</div>
    <div className="sfx-region" style={{ left: pct(inUs) + "%", width: pct(outUs) - pct(inUs) + "%" }} />
    <span className="ph" hidden />
    {handle("left", inUs, "选区开头")}{handle("right", outUs, "选区结尾")}{handle("sync", syncUs, "对齐点")}
  </div>;
}
