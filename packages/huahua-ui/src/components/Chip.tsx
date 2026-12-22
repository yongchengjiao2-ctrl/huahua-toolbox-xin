import type { HTMLAttributes, ReactNode } from "react";
import { cx } from "../lib";

/** 状态色：success 绿＝成功 / 已到账；warning 黄＝待处理；danger 红＝失败 / 退款；info 蓝＝信息；accent 花花金；neutral 中性 */
export type Tone = "neutral" | "accent" | "success" | "warning" | "danger" | "info";

export interface ChipProps extends HTMLAttributes<HTMLSpanElement> {
  tone?: Tone;
  icon?: ReactNode;
  /** 前置小圆点 */
  dot?: boolean;
  size?: "sm" | "md";
  /** 等宽数字（编号、金额） */
  mono?: boolean;
}

export function Chip({ tone = "neutral", icon, dot, size = "md", mono, className, children, ...rest }: ChipProps) {
  return (
    <span className={cx("hh-chip", `hh-tone--${tone}`, `hh-chip--${size}`, mono && "hh-mono", className)} {...rest}>
      {dot && <span className="hh-chip__dot" aria-hidden />}
      {icon}
      {children}
    </span>
  );
}

export interface BadgeProps extends HTMLAttributes<HTMLSpanElement> {
  /** 数字角标；字符串用于「测试」这类短标 */
  count?: number | string;
  tone?: Tone;
  /** 超过 max 显示 max+ */
  max?: number;
}

/** 角标：导航、按钮上的数量提示 */
export function Badge({ count, tone = "accent", max = 99, className, ...rest }: BadgeProps) {
  const text = typeof count === "number" && count > max ? `${max}+` : count;
  return (
    <span className={cx("hh-badge", `hh-badge--${tone}`, typeof count === "string" && "hh-badge--text", className)} {...rest}>
      {text}
    </span>
  );
}

/** 状态圆点 */
export function Dot({ tone = "success", className }: { tone?: Tone; className?: string }) {
  return <span className={cx("hh-dot", `hh-dot--${tone}`, className)} aria-hidden />;
}
