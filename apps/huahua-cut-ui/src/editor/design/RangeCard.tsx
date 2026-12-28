import { type KeyboardEvent, type PointerEvent, useMemo, useRef, useState } from "react";
import { Seg } from "@hh/ui";
import { thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { Clip, Project } from "@/lib/types";
import { srcAt } from "../anim";
import { snap, snapPoints } from "../ops";
import { Bars, usePeaks } from "./Wave";
import { boundOf, currentClip, rangeOf, type Scope, setRange, setScope, useSound } from "./state";
import { dragTo, endOf, isPicture, lenOf, type Range, secs, stampOf } from "./range";

const TILES = 10, WINDOW = 180e6;
/** 某一刻看到的画面：先看主轨 */
function shotAt(p: Project, at: number): string | undefined {
  const tracks = [...p.tracks.filter((t) => t.kind === "video" && !t.hidden)].sort((a, b) => Number(!!b.main) - Number(!!a.main));
  const c = tracks.flatMap((t) => t.clips).find((x) => x.mediaId && at >= x.startUs && at < x.startUs + x.durationUs);
  if (!c) return undefined;
  const m = p.media.find((x) => x.id === c.mediaId);
  if (!m || m.kind === "audio") return undefined;
  const t = c.kind === "image" ? 0 : c.kind === "freeze" ? c.inUs : Math.min(srcAt(c, at - c.startUs), Math.max(0, m.durationUs - 1e5));
  return thumbUrl(p.id, m.id, Math.max(0, Math.round(t / 5e5) * 5e5), 120);
}

/** 手柄的键盘微调：左右一帧，按住 Shift 一秒。不往外传，不和播放头的快捷键打架 */
export function nudge(e: KeyboardEvent, p: Project, part: "start" | "end" | "body", range: Range) {
  const dir = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0;
  if (!dir || e.ctrlKey || e.metaKey || e.altKey) return;
  e.preventDefault();
  e.stopPropagation();
  const frame = 1e6 / (p.fps || 30), step = dir * (e.shiftKey ? 1e6 : frame), from = part === "end" ? range.endUs : range.startUs;
  const at = e.shiftKey ? from + step : Math.round(from / frame + dir) * frame;
  setRange(p, dragTo(range, part, at, boundOf(p, useSound.getState()), frame));
}
/** 拖动时吸到片段边缘、播放头和镜头切点，否则对齐到整帧 */
export function snapped(p: Project, at: number, tol: number) {
  const s = useCut.getState(), fps = p.fps || 30, hit = s.settings.snapOff ? undefined : snap(at, snapPoints(p, s.playheadUs, new Set(), s.analysis), tol).hit;
  return { at: hit ?? (Math.round((at * fps) / 1e6) * 1e6) / fps, hit };
}

export function RangeCard({ p, range }: { p: Project; range?: Range }) {
  const scope = useSound((s) => s.scope), config = useSound((s) => s.config);
  const total = endOf(p);
  // 片子很长时只画选区附近的三分钟，选区才看得清、拖得准。拖的过程中窗口不动
  const [held, setHeld] = useState<Range>();
  const auto = useMemo<Range>(() => {
    if (total <= WINDOW || !range || lenOf(range) >= WINDOW) return { startUs: 0, endUs: Math.max(1, total) };
    const a = Math.max(0, Math.min(total - WINDOW, (range.startUs + range.endUs - WINDOW) / 2));
    return { startUs: a, endUs: a + WINDOW };
  }, [total, range?.startUs, range?.endUs]); // eslint-disable-line react-hooks/exhaustive-deps
  const win = held || auto, wide = lenOf(win), strip = useRef<HTMLDivElement>(null);
  const shots = useMemo(() => Array.from({ length: TILES }, (_, i) => shotAt(p, win.startUs + ((i + 0.5) * wide) / TILES)), [p, win.startUs, wide]);
  const pct = (us: number) => Math.max(0, Math.min(100, ((us - win.startUs) / wide) * 100));
  const down = (part: "start" | "end" | "body") => (e: PointerEvent<HTMLElement>) => {
    if (e.button !== 0 || !range) return;
    e.preventDefault();
    e.stopPropagation();
    e.currentTarget.focus({ preventScroll: true });
    const box = strip.current!.getBoundingClientRect(), x0 = e.clientX, from = range, one = wide / box.width, bound = { startUs: 0, endUs: total };
    let on = false;
    const move = (ev: globalThis.PointerEvent) => {
      if (!on && Math.abs(ev.clientX - x0) < 3) return;
      if (!on) { on = true; setHeld(win); useSound.setState({ dragging: true }); }
      const base = part === "end" ? from.endUs : from.startUs;
      setRange(p, dragTo(from, part, snapped(p, base + (ev.clientX - x0) * one, one * 6).at, bound, 1e6 / (p.fps || 30)));
    };
    const up = () => {
      for (const t of ["pointerup", "pointercancel"]) window.removeEventListener(t, up);
      window.removeEventListener("pointermove", move);
      setHeld(undefined);
      useSound.setState({ dragging: false });
    };
    window.addEventListener("pointermove", move);
    for (const t of ["pointerup", "pointercancel"]) window.addEventListener(t, up);
  };
  const handle = (part: "start" | "end") => range && (
    <i role="slider" tabIndex={0} aria-label={part === "start" ? "入点" : "出点"} aria-valuemin={0} aria-valuemax={Math.round(total / 1e4) / 100} aria-valuenow={Math.round(range[part === "start" ? "startUs" : "endUs"] / 1e4) / 100}
      aria-valuetext={stampOf(range[part === "start" ? "startUs" : "endUs"])} title="拖动，或按 ← → 移一帧，按住 Shift 移一秒" className={"snd-h " + part} onPointerDown={down(part)} onKeyDown={(e) => nudge(e, p, part, range)} />
  );
  return (
    <section>
      <div className="snd-hd"><b>选片段</b><span>{Math.round((config?.minDesignUs ?? 4e6) / 1e6)}–{Math.round((config?.maxUs ?? 6e7) / 1e6)} 秒</span></div>
      <div className="snd-rng">
        <div className="snd-n">
          <b>{range ? secs(lenOf(range)) : "—"}</b><em>秒</em>
          <code>{range ? `${stampOf(range.startUs)} – ${stampOf(range.endUs)}` : scope === "clip" ? "点一下时间线上的画面" : "还没有选区"}</code>
        </div>
        <div className="snd-strip" ref={strip}>
          {shots.map((u, i) => <i key={i} className="tile" style={u ? { backgroundImage: `url("${u}")` } : undefined} />)}
          {range && <>
            <u style={{ width: `${pct(range.startUs)}%` }} />
            <u style={{ left: `${pct(range.endUs)}%`, right: 0 }} />
            <div className="snd-sel" style={{ left: `${pct(range.startUs)}%`, width: `${Math.max(0.8, pct(range.endUs) - pct(range.startUs))}%` }} onPointerDown={down("body")} title="拖动整段，或拖两头">
              {handle("start")}{handle("end")}
            </div>
          </>}
        </div>
        <Seg<Scope> block aria-label="选哪一段" value={scope} onChange={(v) => setScope(p, v)} options={[{ value: "clip", label: "选中片段" }, { value: "range", label: "入出点" }, { value: "all", label: "全片" }]} />
      </div>
    </section>
  );
}

const nameOf = (p: Project, c: Clip) => (c.name || p.media.find((m) => m.id === c.mediaId)?.name || "片段").replace(/\.\w{2,4}$/, "");
/** 拆分的来源：时间线上选中的那段声音 */
export function SplitCard({ p, range }: { p: Project; range?: Range }) {
  const c = useSound((s) => currentClip(p, s));
  const speed = c?.speed || 1, peaks = usePeaks(p.id, c?.mediaId, c && range ? c.inUs + (range.startUs - c.startUs) * speed : 0, range ? lenOf(range) * speed : 0, 170);
  return (
    <section>
      <div className="snd-hd"><b>要拆分的声音</b><span>时间线上选中的片段</span></div>
      <div className="snd-rng">
        <div className="snd-n"><b>{range ? secs(lenOf(range)) : "—"}</b><em>秒</em><code title={c && nameOf(p, c)}>{c ? nameOf(p, c) + (isPicture(p, c) ? " · 原声" : "") : "点一下带声音的片段"}</code></div>
        <Bars className="snd-src" peaks={peaks} n={170} />
      </div>
    </section>
  );
}
export { rangeOf };
