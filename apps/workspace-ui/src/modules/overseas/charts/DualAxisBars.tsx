import { clsx } from "@/core/format";
import { computeHeatRange, computeNiceMax, fmtNum, truncateLabel } from "../lib";
import type { TipPayload } from "./ChartTooltip";
import s from "../overseas.module.css";

export interface DualBar {
  key: string;
  label: string;
  count: number;
  /** 平均热度；0 表示无 */
  heat: number;
  color: string;
  valueLabel: string;
  selected?: boolean;
  dimmed?: boolean;
  tip: TipPayload;
  onClick?: () => void;
}

interface Props {
  bars: DualBar[];
  bind: (p: TipPayload) => Record<string, (e: React.MouseEvent) => void>;
  height?: number;
  ariaLabel: string;
  /** 柱宽上下限 */
  barMin?: number;
  barMax?: number;
  barRatio?: number;
  /** 标签超过多少个时倾斜 */
  rotateAfter?: number;
}

/** 柱状（左轴：部数）+ 平均热度折线（右轴）双轴图，手写 SVG */
export function DualAxisBars({ bars, bind, height = 280, ariaLabel, barMin = 14, barMax = 38, barRatio = 0.54, rotateAfter = 7 }: Props) {
  const W = 600;
  const H = height;
  const rotate = bars.length > rotateAfter;
  const padL = 42;
  const padR = 44;
  const padT = 30;
  const padB = rotate ? 58 : 44;
  const plotW = W - padL - padR;
  const plotH = H - padT - padB;

  const maxCount = computeNiceMax(Math.max(1, ...bars.map((b) => b.count)));
  const [heatMin, heatMax] = computeHeatRange(
    bars.filter((b) => b.count > 0 && b.heat > 0).map((b) => b.heat),
    60,
    100
  );
  const stepX = plotW / Math.max(1, bars.length);
  const barW = Math.min(barMax, Math.max(barMin, stepX * barRatio));

  const ticks = [0, 1, 2, 3, 4].map((i) => {
    const ratio = i / 4;
    return {
      i,
      y: padT + plotH * (1 - ratio),
      left: Math.round(maxCount * ratio),
      right: Math.round(heatMin + (heatMax - heatMin) * ratio),
    };
  });

  const geo = bars.map((b, idx) => {
    const cx = padL + stepX * idx + stepX / 2;
    const bh = b.count > 0 ? Math.max(3, (b.count / maxCount) * plotH) : 2;
    const by = padT + plotH - bh;
    const hy = b.count > 0 && b.heat > 0 ? padT + plotH * (1 - (b.heat - heatMin) / (heatMax - heatMin)) : null;
    return { b, idx, cx, bh, by, hy };
  });
  const linePts = geo.filter((g) => g.hy !== null) as Array<(typeof geo)[number] & { hy: number }>;
  const path = linePts.map((p, i) => `${i === 0 ? "M" : "L"}${p.cx.toFixed(1)} ${p.hy.toFixed(1)}`).join(" ");

  return (
    <svg className={s.svgChart} viewBox={`0 0 ${W} ${H}`} role="img" aria-label={ariaLabel}>
      {ticks.map((t) => (
        <g key={t.i}>
          <line x1={padL} x2={W - padR} y1={t.y} y2={t.y} className={t.i === 0 ? s.axisLine : s.gridLine} />
          <text x={padL - 7} y={t.y + 4} textAnchor="end" className={s.axisText}>
            {t.left}
          </text>
          <text x={W - padR + 7} y={t.y + 4} textAnchor="start" className={s.axisTextHeat}>
            {t.right}
          </text>
        </g>
      ))}
      <text x={padL} y={15} className={s.axisTitle}>
        剧集数（部）
      </text>
      <text x={W - padR} y={15} textAnchor="end" className={s.axisTitleHeat}>
        平均热度
      </text>

      {geo.map(({ b, idx, cx, bh, by }) => {
        const labelY = H - padB + (rotate ? 16 : 18);
        return (
          <g
            key={b.key}
            className={clsx(s.barGroup, b.onClick && s.clickable, b.selected && s.barSelected, b.dimmed && s.barDimmed)}
            onClick={b.onClick}
            {...bind(b.tip)}
          >
            <rect x={padL + stepX * idx + 2} y={padT} width={Math.max(8, stepX - 4)} height={plotH + padB - 6} className={s.barHit} />
            <rect
              className={s.barRect}
              x={cx - barW / 2}
              y={by}
              width={barW}
              height={bh}
              rx={5}
              style={{ fill: b.count > 0 ? b.color : "var(--border-strong)" }}
            />
            <text x={cx} y={Math.max(padT + 11, by - 6)} textAnchor="middle" className={s.barValue}>
              {b.valueLabel}
            </text>
            {rotate ? (
              <text x={cx} y={labelY} textAnchor="end" transform={`rotate(-24 ${cx} ${labelY})`} className={s.barLabel}>
                {truncateLabel(b.label, 11)}
              </text>
            ) : (
              <text x={cx} y={labelY} textAnchor="middle" className={s.barLabel}>
                {truncateLabel(b.label, 12)}
              </text>
            )}
          </g>
        );
      })}

      {linePts.length >= 2 && <path d={path} className={s.heatLine} />}
      {linePts.map((p) => {
        const ly = Math.abs(p.hy - p.by) < 16 ? p.hy - 14 : p.hy - 9;
        return (
          <g key={p.b.key} className={clsx(p.b.onClick && s.clickable)} onClick={p.b.onClick} {...bind(p.b.tip)}>
            <circle cx={p.cx} cy={p.hy} r={4.5} className={s.heatDot} />
            <text x={p.cx} y={Math.max(12, ly)} textAnchor="middle" className={s.heatValue}>
              {fmtNum(p.b.heat, 1)}
            </text>
          </g>
        );
      })}
    </svg>
  );
}

export function ChartLegend({ items }: { items: Array<{ label: string; color?: string; line?: boolean }> }) {
  return (
    <div className={s.legend}>
      {items.map((it) => (
        <span key={it.label} className={s.legendItem}>
          {it.line ? <i className={s.legendLine} /> : <i className={s.legendSwatch} style={{ background: it.color }} />}
          {it.label}
        </span>
      ))}
    </div>
  );
}
