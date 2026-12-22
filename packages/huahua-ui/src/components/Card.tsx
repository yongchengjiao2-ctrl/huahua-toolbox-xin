import { useId, type HTMLAttributes, type ReactNode } from "react";
import { ArrowDownRight, ArrowUpRight } from "lucide-react";
import { cx } from "../lib";
import type { Tone } from "./Chip";

export interface CardProps extends Omit<HTMLAttributes<HTMLDivElement>, "title"> {
  title?: ReactNode;
  /** 标题旁的说明，如「近 7 天 · 按入账日」 */
  subtitle?: ReactNode;
  icon?: ReactNode;
  /** 标题栏右侧操作 */
  actions?: ReactNode;
  padding?: "none" | "sm" | "md";
  /** 选中 / 高亮（金色描边） */
  selected?: boolean;
  /** 次级卡片（嵌套用，surface-2 背景） */
  inset?: boolean;
}

export function Card({ title, subtitle, icon, actions, padding = "md", selected, inset, className, children, ...rest }: CardProps) {
  return (
    <div className={cx("hh-card", `hh-card--pad-${padding}`, selected && "is-selected", inset && "hh-card--inset", className)} {...rest}>
      {(title || actions) && (
        <div className="hh-card__head">
          {icon && <span className="hh-card__icon">{icon}</span>}
          {title && <h3 className="hh-card__title">{title}</h3>}
          {subtitle && <span className="hh-card__sub">{subtitle}</span>}
          {actions && <div className="hh-card__actions">{actions}</div>}
        </div>
      )}
      {children}
    </div>
  );
}

export interface SparklineProps {
  data: number[];
  width?: number;
  height?: number;
  /** 线条颜色，默认花花金；可传 CSS 变量，如 var(--hh-info) */
  color?: string;
  /** 线下渐隐填充 */
  fill?: boolean;
  strokeWidth?: number;
  className?: string;
  "aria-label"?: string;
}

/** 迷你趋势线：纯 SVG，无依赖 */
export function Sparkline({ data, width = 110, height = 36, color = "var(--hh-accent)", fill = true, strokeWidth = 1.8, className, ...aria }: SparklineProps) {
  const gid = useId().replace(/:/g, "");
  if (data.length < 2) return null;
  const min = Math.min(...data);
  const max = Math.max(...data);
  const span = max - min || 1;
  const pad = strokeWidth;
  const pts = data.map((v, i) => [
    (i / (data.length - 1)) * width,
    pad + (1 - (v - min) / span) * (height - pad * 2),
  ]);
  const line = pts.map((p, i) => `${i ? "L" : "M"}${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(" ");
  const area = `${line} L${width},${height} L0,${height} Z`;
  return (
    <svg
      className={cx("hh-sparkline", className)}
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role={aria["aria-label"] ? "img" : undefined}
      aria-label={aria["aria-label"]}
      aria-hidden={aria["aria-label"] ? undefined : true}
    >
      {fill && (
        <defs>
          <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity="0.28" />
            <stop offset="100%" stopColor={color} stopOpacity="0" />
          </linearGradient>
        </defs>
      )}
      {fill && <path d={area} fill={`url(#${gid})`} />}
      <path d={line} fill="none" stroke={color} strokeWidth={strokeWidth} strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

export interface StatProps {
  label: ReactNode;
  value: ReactNode;
  icon?: ReactNode;
  /** 图标底色 */
  tone?: Tone;
  /** 变化量，如 "18.2%"；配合 trend 显示升降色 */
  delta?: ReactNode;
  trend?: "up" | "down";
  /** 补充说明，如「较上周 · 退款 ¥120」 */
  hint?: ReactNode;
  spark?: number[];
  sparkColor?: string;
  /** 数值颜色（如待核实用 warning） */
  valueTone?: Tone;
  size?: "sm" | "md";
  className?: string;
}

/** 数字卡：总览 KPI、订单页汇总 */
export function Stat({ label, value, icon, tone = "accent", delta, trend, hint, spark, sparkColor, valueTone, size = "md", className }: StatProps) {
  return (
    <div className={cx("hh-card", "hh-stat", `hh-stat--${size}`, className)}>
      <div className="hh-stat__label">
        {icon && <span className={cx("hh-stat__icon", `hh-tone--${tone}`)}>{icon}</span>}
        <span>{label}</span>
      </div>
      <div className={cx("hh-stat__value", valueTone && `hh-text--${valueTone}`)}>{value}</div>
      {(delta || hint) && (
        <div className="hh-stat__hint">
          {delta && (
            <span className={cx("hh-stat__delta", trend === "down" ? "is-down" : "is-up")}>
              {trend === "down" ? <ArrowDownRight aria-hidden /> : <ArrowUpRight aria-hidden />}
              {delta}
            </span>
          )}
          {hint}
        </div>
      )}
      {spark && <Sparkline className="hh-stat__spark" data={spark} color={sparkColor} />}
    </div>
  );
}
