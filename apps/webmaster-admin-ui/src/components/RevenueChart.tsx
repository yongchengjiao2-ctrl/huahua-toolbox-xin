import { useLayoutEffect, useRef, useState } from "react";
import type { DayPoint } from "@/lib/overview";
import { weekday, yuan } from "@/lib/format";

/** 收入构成：会员 + 积分充值堆叠柱（按入账日），AI 毛利折线。颜色全部取令牌 */
export function RevenueChart({ days, height = 260 }: { days: DayPoint[]; height?: number }) {
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(800);
  const [hover, setHover] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.max(280, Math.floor(e.contentRect.width))));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const padL = 52,
    padR = 12,
    padT = 14,
    padB = 30;
  const H = height - padT - padB;
  const stack = days.map((d) => d.memberFen + d.pointsFen + d.otherFen);
  const maxV = Math.max(1, ...stack, ...days.map((d) => d.grossFen));
  const minV = Math.min(0, ...days.map((d) => d.grossFen));
  const nice = niceMax(maxV);
  const span = nice - minV || 1;
  const y = (v: number) => padT + H - ((v - minV) / span) * H;
  const slot = (w - padL - padR) / Math.max(1, days.length);
  const bw = Math.min(56, Math.max(6, slot * 0.6));
  const cx = (i: number) => padL + slot * i + slot / 2;
  const every = Math.ceil(days.length / Math.max(1, Math.floor((w - padL) / 56)));
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((t) => minV + span * t);
  const line = days.map((d, i) => `${i ? "L" : "M"}${cx(i).toFixed(1)} ${y(d.grossFen).toFixed(1)}`).join(" ");
  const h = hover != null ? days[hover] : null;

  return (
    <div ref={box} className="adm-chart" onMouseLeave={() => setHover(null)}>
      <svg width={w} height={height} role="img" aria-label="收入构成：按天的会员收入、积分充值和 AI 毛利">
        {ticks.map((t) => (
          <g key={t}>
            <line x1={padL} x2={w - padR} y1={y(t)} y2={y(t)} className="adm-chart__grid" />
            <text x={padL - 8} y={y(t) + 4} textAnchor="end" className="adm-chart__axis">
              {t === 0 ? "0" : short(t)}
            </text>
          </g>
        ))}
        {days.map((d, i) => {
          const x = cx(i) - bw / 2;
          const m = y(0) - y(d.memberFen);
          const p = y(0) - y(d.pointsFen + d.otherFen);
          return (
            <g key={d.day} onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} tabIndex={0} aria-label={`${d.day} 会员 ${yuan(d.memberFen)} 积分充值 ${yuan(d.pointsFen + d.otherFen)} 毛利 ${yuan(d.grossFen)}`}>
              <rect x={cx(i) - slot / 2} y={padT} width={slot} height={H} className="adm-chart__hit" />
              {m > 0 && <rect x={x} y={y(d.memberFen)} width={bw} height={m} rx={Math.min(6, bw / 4)} className="adm-chart__member" />}
              {p > 0 && <rect x={x} y={y(d.memberFen) - p - (m > 0 ? 3 : 0)} width={bw} height={p} rx={Math.min(6, bw / 4)} className="adm-chart__points" />}
              {i % every === 0 && (
                <text x={cx(i)} y={height - 10} textAnchor="middle" className="adm-chart__axis">
                  {d.day.slice(5).replace("-", "/")}
                </text>
              )}
            </g>
          );
        })}
        <path d={line} className="adm-chart__line" />
        {days.map((d, i) => (
          <circle key={d.day} cx={cx(i)} cy={y(d.grossFen)} r={hover === i ? 5 : 3.5} className="adm-chart__dot" />
        ))}
      </svg>
      {h && hover != null && (
        <div className="adm-chart__tip" style={{ left: Math.min(Math.max(cx(hover), 90), w - 90), top: Math.max(4, y(stack[hover]) - 70) }}>
          <small>
            {h.day.slice(5).replace("-", "/")} · {weekday(h.day)}
          </small>
          <b>
            {yuan(stack[hover])} · 毛利 {yuan(h.grossFen)}
          </b>
          <small>
            会员 {yuan(h.memberFen)} · 积分充值 {yuan(h.pointsFen)}
            {h.otherFen ? ` · 其他 ${yuan(h.otherFen)}` : ""}
          </small>
        </div>
      )}
    </div>
  );
}

function niceMax(v: number) {
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 4 ? 4 : n <= 5 ? 5 : 10) * p;
}
function short(fen: number) {
  const y = fen / 100;
  return Math.abs(y) >= 1000 ? "¥" + (y / 1000).toFixed(1) + "k" : "¥" + Math.round(y);
}
