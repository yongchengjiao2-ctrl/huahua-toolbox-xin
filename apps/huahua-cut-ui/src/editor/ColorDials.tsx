import { type ReactNode, useEffect, useRef, useState } from "react";
import type { Grade, WheelPoint } from "@/lib/types";

type Patch = Partial<Grade>;
const round = (v: number) => Math.round(v * 100) / 100;
/** 收进圆内 */
function inside(x: number, y: number): WheelPoint {
  const d = Math.max(1, Math.hypot(x, y));
  return { x: round(x / d), y: round(y / d) };
}
const HUES = ["红", "黄", "绿", "青", "蓝", "紫红"];
/** 给读屏和提示用：偏向哪个颜色、多少 */
export function wheelText({ x, y }: WheelPoint): string {
  const r = Math.round(Math.min(1, Math.hypot(x, y)) * 100);
  if (!r) return "未偏色";
  return `偏${HUES[Math.round(((Math.atan2(y, x) * 180) / Math.PI + 360) / 60) % 6]} ${r}%`;
}

/**
 * 一个色轮。拖动圆点选偏色，松手提交（一次拖动 = 一步撤销）；双击或按 Home 复位；方向键微调，按住 Shift 走大步。
 * 位置与引擎一致：x 向右、y 向下，红在右侧，顺时针依次是黄、绿、青、蓝、紫红。
 */
function Wheel({ label, value, onCommit }: { label: string; value?: WheelPoint | null; onCommit: (p: WheelPoint | null) => void }) {
  const x = value?.x || 0, y = value?.y || 0;
  const [v, setV] = useState({ x, y });
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => setV({ x, y }), [x, y]);
  const commit = (p: WheelPoint) => {
    setV(p);
    if (p.x !== x || p.y !== y) onCommit(p.x || p.y ? p : null);
  };
  return (
    <div
      ref={box} className="dial__ring" role="slider" tabIndex={0} aria-label={`${label}偏色`}
      aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(Math.min(1, Math.hypot(v.x, v.y)) * 100)} aria-valuetext={wheelText(v)}
      title={`${label}：${wheelText(v)}。拖动选颜色，双击复位`}
      onDoubleClick={() => commit({ x: 0, y: 0 })}
      onKeyDown={(e) => {
        const s = e.shiftKey ? 0.1 : 0.02;
        const d = { ArrowUp: [0, -s], ArrowDown: [0, s], ArrowLeft: [-s, 0], ArrowRight: [s, 0] }[e.key];
        if (!d && e.key !== "Home") return;
        e.preventDefault();
        e.stopPropagation();
        commit(d ? inside(x + d[0], y + d[1]) : { x: 0, y: 0 });
      }}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        const el = e.currentTarget, x0 = e.clientX, y0 = e.clientY;
        el.setPointerCapture(e.pointerId);
        let last: WheelPoint | undefined;
        const move = (ev: PointerEvent) => {
          if (!last && Math.hypot(ev.clientX - x0, ev.clientY - y0) < 3) return;
          const r = el.getBoundingClientRect(), R = r.width / 2 - 6;
          setV((last = inside((ev.clientX - r.left - r.width / 2) / R, (ev.clientY - r.top - r.height / 2) / R)));
        };
        const done = (keep: boolean) => () => {
          window.removeEventListener("pointermove", move);
          window.removeEventListener("pointerup", up);
          window.removeEventListener("pointercancel", cancel);
          if (keep && last) commit(last);
          else setV({ x, y });
        };
        const up = done(true), cancel = done(false);
        window.addEventListener("pointermove", move);
        window.addEventListener("pointerup", up);
        window.addEventListener("pointercancel", cancel);
      }}
    >
      <i style={{ left: `${50 + v.x * 42}%`, top: `${50 + v.y * 42}%` }} />
    </div>
  );
}

const PARTS = [
  ["阴影", "shadowWheel", "shadows"],
  ["中间调", "midtoneWheel", "midtones"],
  ["高光", "highlightWheel", "highlights"],
] as const;

/** 阴影 / 中间调 / 高光：上面选偏色，下面调明暗。明暗滑条由属性栏提供，样子与其他参数一致 */
export function ColorDials({ grade, onChange, level }: {
  grade: Grade; onChange: (patch: Patch, label: string) => void; level: (key: "shadows" | "midtones" | "highlights", label: string) => ReactNode;
}) {
  return (
    <>
      <div className="dials">
        {PARTS.map(([name, wheel]) => (
          <div className="dial" key={wheel}>
            <Wheel label={name} value={grade[wheel]} onCommit={(p) => onChange({ [wheel]: p }, `${name}偏色`)} />
            <span>{name}</span>
          </div>
        ))}
      </div>
      {PARTS.map(([name, , key]) => level(key, `${name}明暗`))}
    </>
  );
}
