import { useEffect, useRef, useState } from "react";

const clamp = (v: number) => Math.max(-1, Math.min(1, v));

/**
 * 一个调色圆盘。拖动圆点改值，松手提交（一次拖动 = 一步撤销），双击归零。
 * mode "y"：只上下拖（阴影、高光是单一明暗值，灰环）；mode "xy"：左右是色温、上下是色调（彩环）。
 */
function Dial({ label, x = 0, y, mode, onCommit }: { label: string; x?: number; y: number; mode: "y" | "xy"; onCommit: (x: number, y: number) => void }) {
  const [v, setV] = useState({ x, y });
  const box = useRef<HTMLDivElement>(null);
  const cur = useRef(v);
  cur.current = v;
  useEffect(() => setV({ x, y }), [x, y]);
  const at = (e: PointerEvent | React.PointerEvent) => {
    const r = box.current!.getBoundingClientRect(), R = r.width / 2 - 6;
    let nx = mode === "xy" ? (e.clientX - r.left - r.width / 2) / R : 0, ny = -(e.clientY - r.top - r.height / 2) / R;
    const d = Math.hypot(nx, ny);
    if (d > 1) { nx /= d; ny /= d; }
    return { x: clamp(Math.round(nx * 100) / 100), y: clamp(Math.round(ny * 100) / 100) };
  };
  const nudge = (dx: number, dy: number) => onCommit(mode === "xy" ? clamp(x + dx) : 0, clamp(y + dy));
  return (
    <div className="dial">
      <div
        ref={box} className={`dial__ring dial__ring--${mode}`} role="slider" tabIndex={0} aria-label={label} aria-valuemin={-100} aria-valuemax={100} aria-valuenow={Math.round(v.y * 100)}
        aria-valuetext={mode === "xy" ? `色温 ${Math.round(v.x * 100)}，色调 ${Math.round(v.y * 100)}` : String(Math.round(v.y * 100))}
        title={mode === "xy" ? "左右调色温，上下调色调，双击归零" : "上下拖动，双击归零"}
        onDoubleClick={() => onCommit(0, 0)}
        onKeyDown={(e) => {
          const s = e.shiftKey ? 0.1 : 0.01;
          const d = { ArrowUp: [0, s], ArrowDown: [0, -s], ArrowLeft: [-s, 0], ArrowRight: [s, 0] }[e.key];
          if (!d) return;
          e.preventDefault();
          e.stopPropagation();
          nudge(+d[0].toFixed(2), +d[1].toFixed(2));
        }}
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          const x0 = e.clientX, y0 = e.clientY;
          let moved = false;
          const move = (ev: PointerEvent) => {
            if (!moved && Math.hypot(ev.clientX - x0, ev.clientY - y0) < 3) return;
            moved = true;
            setV(at(ev));
          };
          const up = () => {
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", up);
            if (moved) onCommit(cur.current.x, cur.current.y);
          };
          window.addEventListener("pointermove", move);
          window.addEventListener("pointerup", up);
        }}
      >
        <i style={{ left: `${50 + v.x * 42}%`, top: `${50 - v.y * 42}%` }} />
      </div>
      <span>{label}</span>
    </div>
  );
}

/** 阴影 / 色彩 / 高光。引擎的阴影和高光只有明暗、没有偏色，所以这两个是灰环 */
export function ColorDials({ shadows, highlights, temperature, tint, onChange }: {
  shadows: number; highlights: number; temperature: number; tint: number;
  onChange: (patch: { shadows?: number; highlights?: number; temperature?: number; tint?: number }, label: string) => void;
}) {
  return (
    <div className="dials">
      <Dial label="阴影" mode="y" y={shadows} onCommit={(_, y) => onChange({ shadows: y }, "阴影")} />
      <Dial label="色彩" mode="xy" x={temperature} y={tint} onCommit={(x, y) => onChange({ temperature: x, tint: y }, "色彩")} />
      <Dial label="高光" mode="y" y={highlights} onCommit={(_, y) => onChange({ highlights: y }, "高光")} />
    </div>
  );
}
