import { type PointerEvent as RPointerEvent, useEffect, useRef } from "react";
import { findClip, livePlan, useCut } from "@/lib/store";
import type { Clip } from "@/lib/types";
import { maskAt, pictureBox, sourceSize } from "./draw";
import { clipSpot, commitDraft, maskNoun, type MaskVals, useMaskEdit, withDraft } from "./edit";
import { clampMaskProp, MASK_SHAPES, maskGeo, type MaskGeo } from "./shape";

const FAR = 6000; // 不限长度的边画这么长
type Kind = "move" | "rotate" | "feather" | "w" | "h" | "size";
const LABEL: Record<Kind, (n: string) => string> = { move: (n) => `移动${n}`, rotate: (n) => `旋转${n}`, feather: (n) => `${n}羽化`, w: (n) => `${n}宽度`, h: (n) => `${n}大小`, size: (n) => `${n}大小` };

function outline(g: MaskGeo): string {
  const { hw, hh, r } = g;
  switch (g.shape) {
    case "linear": return `M${-FAR} 0H${FAR}`;
    case "circle": return `M${-hh} 0a${hh} ${hh} 0 1 1 ${2 * hh} 0a${hh} ${hh} 0 1 1 ${-2 * hh} 0z`;
    case "star": return `M${g.star.map((p) => p.join(" ")).join("L")}z`;
    case "heart": { const u = r / 2, a = (r * Math.SQRT2) / 4; return `M0 ${hh}L${-u} ${hh - u}A${a} ${a} 0 1 1 0 ${hh - r}A${a} ${a} 0 1 1 ${u} ${hh - u}z`; }
    case "mirror": if (hw < 0) return `M${-FAR} ${-hh}H${FAR}M${-FAR} ${hh}H${FAR}`;
  }
  return `M${-hw + r} ${-hh}H${hw - r}A${r} ${r} 0 0 1 ${hw} ${-hh + r}V${hh - r}A${r} ${r} 0 0 1 ${hw - r} ${hh}H${-hw + r}A${r} ${r} 0 0 1 ${-hw} ${hh - r}V${-hh + r}A${r} ${r} 0 0 1 ${-hw + r} ${-hh}z`;
}

/** 播放器画面上的蒙版手柄：拖里面移动，拖边和角改大小，下面的圆旋转，上面的圆羽化。w、h 是画布在屏幕上的大小 */
export function MaskOverlay({ w, h }: { w: number; h: number }) {
  const project = useCut((s) => s.project);
  const only = useCut((s) => (s.selection.length === 1 ? s.selection[0] : undefined));
  const playhead = useCut((s) => s.playheadUs);
  const playing = useCut((s) => s.playing);
  const busy = useCut((s) => !!livePlan(s));
  const { clipId, handles, draft } = useMaskEdit();
  const hit = project && only && only === clipId ? findClip(project, only) : undefined;
  const c = hit?.clip;
  const end = c ? c.startUs + c.durationUs : 0;
  // 停在片尾时播放器画的是最后一帧，手柄也留着
  const inside = !!c && playhead >= c.startUs && (playhead < end || (playhead === end && project!.tracks.every((t) => t.clips.every((x) => x.startUs + x.durationUs <= end))));
  if (!c?.mask || !handles || playing || busy || hit!.track.locked || hit!.track.hidden || !inside) return null;
  return <Handles key={c.id} saved={c} clip={withDraft(c, draft)} t={Math.min(playhead, end - 1)} w={w} h={h} />;
}

function Handles({ saved, clip, t, w, h }: { saved: Clip; clip: Clip; t: number; w: number; h: number }) {
  const svg = useRef<SVGSVGElement>(null);
  const drag = useRef<{ stop: () => void } | null>(null);
  const on = clip.host || clip; // 附在片段上的特效，框贴着那一段画面
  const media = useCut((s) => s.project?.media.find((m) => m.id === on.mediaId));
  useEffect(() => () => drag.current?.stop(), []);
  const cr = on.crop || { l: 0, t: 0, r: 0, b: 0 };
  const [sw, sh] = sourceSize.get(on.id) || [(media?.width || 0) * (1 - cr.l - cr.r), (media?.height || 0) * (1 - cr.t - cr.b)];
  const box = pictureBox(clip, t, w, h, sw, sh);
  const m = maskAt(clip, t - clip.startUs), g = maskGeo(m, box.w, box.h);
  const turn = (box.rot * Math.PI) / 180, all = turn + ((m.rotation || 0) * Math.PI) / 180;
  const px = g.cx - box.w / 2, py = g.cy - box.h / 2; // 蒙版中心，相对画面中心
  const cx = box.cx + px * Math.cos(turn) - py * Math.sin(turn), cy = box.cy + px * Math.sin(turn) + py * Math.cos(turn);

  // 手柄不能跑到播放器外面：沿着自己的方向往中心收
  const stage = svg.current?.closest<HTMLElement>(".stagebox");
  const gapX = stage ? (stage.clientWidth - w) / 2 : 16, gapY = stage ? (stage.clientHeight - h) / 2 : 16;
  const reach = (x: number, y: number) => {
    const dx = x * Math.cos(all) - y * Math.sin(all), dy = x * Math.sin(all) + y * Math.cos(all);
    const lim = (from: number, d: number, lo: number, hi: number) => (Math.abs(d) < 1e-6 ? Infinity : ((d > 0 ? hi : lo) - from) / d);
    const k = Math.min(1, lim(cx, dx, 12 - gapX, w + gapX - 12), lim(cy, dy, 12 - gapY, h + gapY - 12));
    return Math.max(0, k) * Math.hypot(x, y);
  };
  const band = g.shape === "linear" ? 0 : g.hh, wide = g.shape === "rect" || g.shape === "mirror" ? g.hw : -1;
  const down = reach(0, band + 30), up = reach(0, -(band + 30 + g.feather));
  const bottom = Math.min(band, Math.max(0, down - 26)), top = Math.min(band, Math.max(0, up - 26));
  const side = wide > 0 ? [reach(-wide, 0), reach(wide, 0)] : [];
  const halfW = g.shape === "circle" ? g.hh : g.shape === "heart" ? g.r * (0.25 + Math.SQRT2 / 4) : g.shape === "star" ? g.r * Math.sin((2 * Math.PI) / 5) : g.shape === "rect" ? g.hw : 0;
  const corners = halfW ? ([[-1, -1], [1, -1], [1, 1], [-1, 1]] as const).map(([a, b]) => {
    const x = a * halfW, y = b * g.hh, k = reach(x, y) / Math.hypot(x, y);
    return [x * k, y * k] as const;
  }) : [];

  const start = (kind: Kind, sign = 1) => (e: RPointerEvent<SVGElement>) => {
    if (e.button !== 0 || drag.current) return;
    e.preventDefault();
    e.stopPropagation();
    const el = e.currentTarget, id = e.pointerId, x0 = e.clientX, y0 = e.clientY;
    const r = svg.current!.getBoundingClientRect(), ox = r.left + cx, oy = r.top + cy;
    const dist0 = Math.max(4, Math.hypot(x0 - ox, y0 - oy)), ang0 = Math.atan2(y0 - oy, x0 - ox), spot = clipSpot(saved);
    let moved = false;
    const put = (v: MaskVals) => {
      for (const p in v) v[p] = clampMaskProp(p, v[p]!);
      useMaskEdit.setState({ draft: { clipId: saved.id, ...spot, vals: v } });
    };
    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      const dx = ev.clientX - x0, dy = ev.clientY - y0;
      if (!moved && Math.hypot(dx, dy) < 3) return;
      moved = true;
      const lx = dx * Math.cos(all) + dy * Math.sin(all), ly = dy * Math.cos(all) - dx * Math.sin(all);
      if (kind === "move") {
        let nx = m.x + (dx * Math.cos(turn) + dy * Math.sin(turn)) / (box.w / 2), ny = m.y - (dy * Math.cos(turn) - dx * Math.sin(turn)) / (box.h / 2);
        if (Math.abs(nx) * box.w < 10) nx = 0; // 靠近正中时吸住
        if (Math.abs(ny) * box.h < 10) ny = 0;
        put({ maskX: nx, maskY: ny });
      } else if (kind === "rotate") {
        let a = Math.atan2(ev.clientY - oy, ev.clientX - ox) - ang0;
        a = Math.atan2(Math.sin(a), Math.cos(a));
        let v = (m.rotation || 0) + (a * 180) / Math.PI;
        const near = Math.round(v / 45) * 45;
        v = Math.abs(v - near) < 2.5 ? near : Math.round(v);
        if (v > 180) v -= 360;
        if (v < -180) v += 360;
        put({ maskRotation: v });
      } else if (kind === "feather") put({ maskFeather: (g.feather - ly) / (Math.min(box.w, box.h) / 2) });
      else if (kind === "w") put({ maskW: (g.hw + sign * lx) / (box.w / 2) });
      else if (kind === "h") put({ maskH: (g.hh + sign * ly) / (box.h / 2) });
      else {
        const k = Math.hypot(ev.clientX - ox, ev.clientY - oy) / dist0;
        put(g.shape === "rect" ? { maskW: (m.w || 0) * k, maskH: (m.h || 0) * k } : { maskH: (m.h || 0) * k });
      }
    };
    const stop = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", done);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", key, true);
      if (el.hasPointerCapture(id)) el.releasePointerCapture(id);
      drag.current = null;
    };
    const cancel = () => { stop(); useMaskEdit.setState({ draft: undefined }); };
    const done = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      stop();
      if (moved) void commitDraft(saved, LABEL[kind](maskNoun(saved)));
    };
    const key = (ev: KeyboardEvent) => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); cancel(); } };
    el.setPointerCapture(id);
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", done);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", key, true);
    drag.current = { stop: cancel };
  };

  const deg = (all * 180) / Math.PI;
  const cursor = (a: number) => ["ew-resize", "nwse-resize", "ns-resize", "nesw-resize"][((Math.round((deg + a) / 45) % 4) + 4) % 4];
  const path = outline(g), open = g.shape === "linear" || (g.shape === "mirror" && g.hw < 0);
  const grip = (kind: Kind, x: number, y: number, flat: number, sign: number, name: string) => (
    <g key={name} className="mask-grip" data-mask-handle={name} style={{ cursor: cursor(flat) }} onPointerDown={start(kind, sign)}>
      <circle className="hit" cx={x} cy={y} r={12} />
      <rect className="bar" x={x - (flat ? 11 : 3)} y={y - (flat ? 3 : 11)} width={flat ? 22 : 6} height={flat ? 6 : 22} rx={3} />
    </g>
  );
  const noun = maskNoun(saved), name = MASK_SHAPES.find((s) => s.id === m.shape)?.name; // 标签说明这个框是什么
  return (
    <>
    <div className="mask-tag">{noun}{name && `·${name}`}</div>
    <svg ref={svg} className="mask-overlay" width={w} height={h} style={{ width: w, height: h }} aria-hidden>
      <g transform={`translate(${cx} ${cy}) rotate(${deg})`}>
        <path className="halo" d={path} />
        <path className="edge" d={path} />
        {open
          ? <path className="body" data-mask-handle="move" d={g.shape === "linear" ? path : `M${-FAR} ${-g.hh}H${FAR}V${g.hh}H${-FAR}z`} strokeWidth={g.shape === "linear" ? 18 : 0} onPointerDown={start("move")} />
          : <path className="body" data-mask-handle="move" d={path} onPointerDown={start("move")} />}
        <g className="mask-dot" data-mask-handle="dot" onPointerDown={start("move")}><circle className="hit" r={14} /><circle className="dot" r={4} /></g>
        <path className="stem" d={`M0 ${bottom}V${down - 11}M0 ${-top}V${-up + 11}`} />
        {wide > 0 && grip("w", -side[0], 0, 0, -1, "left")}
        {wide > 0 && grip("w", side[1], 0, 0, 1, "right")}
        {(g.shape === "rect" || g.shape === "mirror") && grip("h", 0, -top, 90, -1, "top")}
        {(g.shape === "rect" || g.shape === "mirror") && grip("h", 0, bottom, 90, 1, "bottom")}
        {corners.map(([x, y], i) => (
          <g key={i} className="mask-grip" data-mask-handle={`corner${i}`} style={{ cursor: cursor(i % 2 ? 135 : 45) }} onPointerDown={start("size")}>
            <circle className="hit" cx={x} cy={y} r={12} /><circle className="knob" cx={x} cy={y} r={5.5} />
          </g>
        ))}
        <g className="mask-round" data-mask-handle="rotate" transform={`translate(0 ${down})`} onPointerDown={start("rotate")}>
          <title>{`旋转${noun}`}</title><circle className="hit" r={13} /><circle className="knob" r={10} /><path className="sign" d="M4.2 -1.6A4.5 4.5 0 1 0 4.2 2M4.6 -4.6V-1.4H1.4" />
        </g>
        <g className="mask-round" data-mask-handle="feather" transform={`translate(0 ${-up})`} style={{ cursor: cursor(90) }} onPointerDown={start("feather")}>
          <title>{`${noun}羽化：往外拖，边缘更柔和`}</title><circle className="hit" r={13} /><circle className="knob" r={10} /><path className="sign" d="M-3.5 -.6 0 -4 3.5 -.6M-3.5 4 0 .6 3.5 4" />
        </g>
      </g>
    </svg>
    </>
  );
}
