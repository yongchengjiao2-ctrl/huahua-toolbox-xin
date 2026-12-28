// 时间线上属于声音设计的部分：标尺手柄、秒数、选区底纹、生成中的占位条。占位条只画出来，不进工程。
import { useCut } from "@/lib/store";
import type { Project } from "@/lib/types";
import { nudge, snapped } from "./RangeCard";
import { type AnyKind, inOrder, KIND_NAMES, kindColor, KINDS } from "./kinds";
import { type LocalJob } from "./api";
import { dragTo, endOf, lenOf, type Range, secs, stampOf } from "./range";
import { boundOf, isLive, panelOpen, rangeOf, setRange, useSound, viewOf } from "./state";

/** 现在要在时间线上标出来的一段。free：能拖 */
export function soundZone(p: Project): (Range & { free: boolean }) | undefined {
  const s = useSound.getState();
  if (!panelOpen(s.tab) || viewOf(s) === "done") return undefined;
  const j = viewOf(s) === "run" ? s.jobs[s.jobId] : undefined;
  if (j && j.projectId === p.id && j.action === s.tab && j.step !== "done" && j.step !== "partial") return { startUs: j.startUs, endUs: j.startUs + j.durationUs, free: false };
  const r = rangeOf(p, s);
  return r && { ...r, free: true };
}
export interface Wait { job: LocalJob; kind: AnyKind; /** 换掉的那条轨道；没有就排在最下面 */ trackId?: string }
/** 正在生成的每一条占一行 */
export function waits(p: Project, jobs: Record<string, LocalJob>): Wait[] {
  return Object.values(jobs).filter((j) => j.projectId === p.id && isLive(j)).flatMap((job) => {
    const kinds = inOrder([...(job.action === "design" && job.kinds.length > 1 ? (["full"] as AnyKind[]) : []), ...KINDS.filter((k) => job.kinds.includes(k) && !job.empty?.includes(k))]);
    return kinds.map((kind) => ({ job, kind, trackId: p.tracks.find((t) => t.clips.some((c) => c.soundDesign?.designId === job.designId && c.soundDesign.kind === kind))?.id }));
  });
}
export const waitName = (w: Wait) => `${KIND_NAMES[w.kind]} · ${w.job.action === "split" ? "拆分中" : "生成中"}`;

/** 标尺上的白色手柄和秒数 */
export function RulerHandles({ p, left, xOf, ppx }: { p: Project; left: number; xOf: (us: number) => number; ppx: number }) {
  useSound();
  useCut((s) => s.regions[p.id]);
  useCut((s) => s.leftTab);
  const z = soundZone(p);
  if (!z) return null;
  const x0 = xOf(z.startUs), x1 = xOf(z.endUs), total = endOf(p);
  const down = (part: "start" | "end") => (e: React.PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    e.currentTarget.focus({ preventScroll: true });
    const from = z, at = part === "start" ? from.startUs : from.endUs, start = e.clientX, bound = boundOf(p, useSound.getState());
    let on = false;
    const move = (ev: PointerEvent) => {
      if (!on && Math.abs(ev.clientX - start) < 3) return;
      if (!on) { on = true; useSound.setState({ dragging: true }); }
      setRange(p, dragTo(from, part, snapped(p, at + (ev.clientX - start) / ppx, 8 / ppx).at, bound, 1e6 / (p.fps || 30)));
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      for (const t of ["pointerup", "pointercancel"]) window.removeEventListener(t, up);
      useSound.setState({ dragging: false });
    };
    window.addEventListener("pointermove", move);
    for (const t of ["pointerup", "pointercancel"]) window.addEventListener(t, up);
  };
  const handle = (part: "start" | "end", us: number, x: number) => (
    <i role="slider" tabIndex={0} aria-label={part === "start" ? "声音选区入点" : "声音选区出点"} aria-valuemin={0} aria-valuemax={total / 1e6} aria-valuenow={us / 1e6} aria-valuetext={stampOf(us)} title="拖动，或按 ← → 移一帧，按住 Shift 移一秒"
      style={{ left: x }} onPointerDown={down(part)} onKeyDown={(e) => nudge(e, p, part, z)} />
  );
  const wide = x1 - x0;
  return (
    <div className="snd-io" style={{ left }}>
      {z.free && <>{handle("start", z.startUs, x0)}{handle("end", z.endUs, x1)}</>}
      {wide > 24 && <b style={{ left: Math.max(x0 + 40, Math.min(x1 - 40, (Math.max(0, x0) + Math.min(x1, x0 + 99999)) / 2)) }}>{secs(lenOf(z))} 秒</b>}
    </div>
  );
}
export { kindColor };
