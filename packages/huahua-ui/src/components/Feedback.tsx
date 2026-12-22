import type { ButtonHTMLAttributes, ReactNode } from "react";
import { Check, Loader2, RotateCcw, ShieldCheck, X } from "lucide-react";
import { cx } from "../lib";
import type { Tone } from "./Chip";
import { Button } from "./Button";

/* ------------------------------------------------------------------ EmptyState */

export interface EmptyStateProps {
  icon: ReactNode;
  /** 发生了什么，如「当前账号没有智能粗剪权限」 */
  title: ReactNode;
  /** 为什么、怎么办，必填：不允许只写「暂无」 */
  reason: ReactNode;
  /** 下一步操作（按钮）：开通、联系站长、去后台发布… */
  actions: ReactNode;
  tone?: Tone;
  size?: "sm" | "md";
  className?: string;
}

export function EmptyState({ icon, title, reason, actions, tone = "neutral", size = "md", className }: EmptyStateProps) {
  return (
    <div className={cx("hh-empty", `hh-empty--${size}`, className)} role="status">
      <span className={cx("hh-empty__icon", `hh-tone--${tone}`)}>{icon}</span>
      <div className="hh-empty__title">{title}</div>
      <div className="hh-empty__reason">{reason}</div>
      <div className="hh-empty__actions">{actions}</div>
    </div>
  );
}

/* ------------------------------------------------------------------ PriceTag / CostBar */

export interface PriceTagProps {
  /** 积分数 */
  amount: number;
  /** 计价单位，如「10 秒 / 类」「次」 */
  unit?: string;
  /** 免费（本机执行） */
  free?: boolean;
  size?: "sm" | "md";
  className?: string;
}

/** 单价标签：「4 积分 / 10 秒」；免费时显示「本机 · 免费」 */
export function PriceTag({ amount, unit, free, size = "md", className }: PriceTagProps) {
  return (
    <span className={cx("hh-price", `hh-price--${size}`, free && "is-free", className)}>
      {free ? (
        "本机 · 免费"
      ) : (
        <>
          <b className="hh-mono-num">{amount}</b> 积分{unit && <span className="hh-price__unit"> / {unit}</span>}
        </>
      )}
    </span>
  );
}

export interface CostLine {
  label: ReactNode;
  amount: number;
}

export interface CostBarProps {
  /** 明细，如 [{label:"拟音",amount:4},{label:"环境声",amount:4}] */
  lines?: CostLine[];
  /** 预计消耗；不传则为 lines 之和 */
  estimate?: number;
  /** 预计消耗暂时算不出时的说明（如「选好范围后计算」），代替数字显示 */
  estimateLabel?: ReactNode;
  /** 当前余额；undefined 表示正在读取（显示 balanceLabel，不判断余额不足） */
  balance: number | undefined;
  /** 余额未知时的说明，默认「读取中」 */
  balanceLabel?: ReactNode;
  /** 失败自动退回（默认显示） */
  refundOnFail?: boolean;
  /** 主按钮文字，如「生成声音」；按钮上会附「· N 积分」 */
  actionLabel: string;
  actionIcon?: ReactNode;
  onAction?: () => void;
  loading?: boolean;
  /** 透传给主按钮的属性（className、data-*、title 等） */
  actionProps?: Omit<ButtonHTMLAttributes<HTMLButtonElement>, "onClick" | "children"> & Record<`data-${string}`, string | undefined>;
  /** 不可用原因：写明原因，并通过 onResolve 给出下一步 */
  blockedReason?: ReactNode;
  /** 余额不足或功能未开放时的下一步按钮文字，如「充值」「联系站长」 */
  resolveLabel?: string;
  onResolve?: () => void;
  /** true：下一步按钮放在原因行里，主按钮保留并禁用（适合原因随输入变化的场景） */
  resolveInline?: boolean;
  /** 费用条顶部（如标题、刷新按钮） */
  head?: ReactNode;
  /** 原因行与主按钮之间（如价格变动提示、进度） */
  children?: ReactNode;
  /** 按钮是否用金色主按钮（默认是）。同屏已有其他主按钮时设为 false，改用中性按钮 */
  primary?: boolean;
  className?: string;
}

/** 费用条：明细、预计消耗、余额、「失败自动退回」以及唯一的主按钮。余额不足时主按钮换成「充值」。 */
export function CostBar({
  lines,
  estimate,
  estimateLabel,
  balance,
  balanceLabel = "读取中",
  refundOnFail = true,
  actionLabel,
  actionIcon,
  onAction,
  loading,
  actionProps,
  blockedReason,
  resolveLabel,
  onResolve,
  resolveInline,
  head,
  children,
  primary = true,
  className,
}: CostBarProps) {
  const variant = primary ? "primary" : "secondary";
  const est = estimate ?? (lines ?? []).reduce((a, l) => a + l.amount, 0);
  const known = balance != null && estimateLabel == null;
  const short = known && est > balance;
  const reason = blockedReason ?? (short ? `余额 ${balance} 积分，还差 ${fmt(est - balance)} 积分` : null);
  const resolve = reason && onResolve ? (
    <Button variant={resolveInline ? "secondary" : variant} size={resolveInline ? "sm" : "lg"} block={!resolveInline} onClick={onResolve}>
      {resolveLabel ?? "充值"}
    </Button>
  ) : null;
  return (
    <div className={cx("hh-costbar", reason ? "is-blocked" : undefined, className)}>
      {head}
      <div className="hh-costbar__row">
        <span className="hh-costbar__lines">
          {lines?.map((l, i) => (
            <span key={i}>
              {i > 0 && " · "}
              {l.label} <span className="hh-mono-num">{l.amount}</span> 积分
            </span>
          ))}
        </span>
        <span className={cx("hh-costbar__bal", short && "is-short")}>
          余额 {balance == null ? <span className="hh-costbar__unknown">{balanceLabel}</span> : <b className="hh-mono-num">{balance}</b>}
        </span>
      </div>
      <div className="hh-costbar__row">
        <span className="hh-costbar__est">
          预计消耗 {estimateLabel == null ? <><b className="hh-mono-num">{est}</b> 积分</> : <span className="hh-costbar__unknown">{estimateLabel}</span>}
        </span>
        {refundOnFail && (
          <span className="hh-costbar__refund">
            <ShieldCheck aria-hidden />
            失败自动退回
          </span>
        )}
      </div>
      {reason && (
        <div className={cx("hh-costbar__reason", resolveInline && resolve && "has-action")} role="status">
          <span>{reason}</span>
          {resolveInline && resolve}
        </div>
      )}
      {children}
      {resolve && !resolveInline ? (
        resolve
      ) : (
        <Button {...actionProps} variant={variant} size="lg" block icon={actionIcon} loading={loading} disabled={!!reason || actionProps?.disabled} onClick={onAction}>
          {actionLabel}{estimateLabel == null && <> · {est} 积分</>}
        </Button>
      )}
    </div>
  );
}

const fmt = (n: number) => String(Number(n.toFixed(6)));

/* ------------------------------------------------------------------ Timeline */

export interface TimelineEvent {
  key: string;
  /** success 已完成；accent 扣费 / 进行中；danger 失败 / 退回；neutral 未到 */
  tone?: "success" | "accent" | "danger" | "warning" | "info" | "neutral";
  icon?: ReactNode;
  title: ReactNode;
  /** 标题后的编号引用，如订单号、流水号、任务号 */
  refs?: ReactNode[];
  meta?: ReactNode;
}

/** 事件时间线：订单抽屉「全链路」 */
export function Timeline({ events, className }: { events: TimelineEvent[]; className?: string }) {
  return (
    <ol className={cx("hh-timeline", className)}>
      {events.map((e) => (
        <li key={e.key} className={cx("hh-timeline__ev", `hh-timeline--${e.tone ?? "neutral"}`)}>
          <span className="hh-timeline__pin" aria-hidden>
            {e.icon ?? (e.tone === "danger" ? <RotateCcw /> : <Check />)}
          </span>
          <div className="hh-timeline__title">
            <b>{e.title}</b>
            {e.refs?.map((r, i) => (
              <span key={i} className="hh-ref">
                {r}
              </span>
            ))}
          </div>
          {e.meta && <div className="hh-timeline__meta">{e.meta}</div>}
        </li>
      ))}
    </ol>
  );
}

/* ------------------------------------------------------------------ Steps */

export interface StepItem {
  key: string;
  title: ReactNode;
  description?: ReactNode;
  /** 失败的步骤 */
  error?: boolean;
}

export interface StepsProps {
  items: StepItem[];
  /** 当前步骤下标；之前的为已完成 */
  current: number;
  direction?: "horizontal" | "vertical";
  /** 点击已完成步骤返回 */
  onStepClick?: (i: number) => void;
  className?: string;
}

/** 步骤条：智能粗剪向导、声音设计三步 */
export function Steps({ items, current, direction = "horizontal", onStepClick, className }: StepsProps) {
  return (
    <ol className={cx("hh-steps", `hh-steps--${direction}`, className)}>
      {items.map((s, i) => {
        const state = s.error ? "error" : i < current ? "done" : i === current ? "current" : "todo";
        const clickable = onStepClick && i < current;
        const Inner = (
          <>
            <span className="hh-steps__num" aria-hidden>
              {state === "done" ? <Check /> : state === "error" ? <X /> : i + 1}
            </span>
            <span className="hh-steps__text">
              <b>{s.title}</b>
              {s.description && <small>{s.description}</small>}
            </span>
          </>
        );
        return (
          <li key={s.key} className={cx("hh-steps__item", `is-${state}`)} aria-current={i === current ? "step" : undefined}>
            {clickable ? (
              <button type="button" className="hh-steps__btn" onClick={() => onStepClick(i)}>
                {Inner}
              </button>
            ) : (
              <div className="hh-steps__btn">{Inner}</div>
            )}
          </li>
        );
      })}
    </ol>
  );
}

/* ------------------------------------------------------------------ Progress */

export interface ProgressProps {
  /** 0–100；不传为不确定进度 */
  value?: number;
  tone?: "accent" | "success" | "warning" | "danger" | "info";
  size?: "sm" | "md";
  label?: ReactNode;
  /** 显示百分比 */
  showValue?: boolean;
  className?: string;
}

export function Progress({ value, tone = "accent", size = "md", label, showValue, className }: ProgressProps) {
  const v = value == null ? undefined : Math.max(0, Math.min(100, value));
  return (
    <div className={cx("hh-progress", `hh-progress--${size}`, className)}>
      {(label || showValue) && (
        <div className="hh-progress__top">
          {label && <span>{label}</span>}
          {showValue && v != null && <span className="hh-mono-num">{Math.round(v)}%</span>}
          {v == null && <Loader2 className="hh-spin" aria-hidden />}
        </div>
      )}
      <div
        className={cx("hh-progress__track", v == null && "is-indeterminate")}
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={v}
        aria-label={typeof label === "string" ? label : undefined}
      >
        <span className={cx("hh-progress__bar", `hh-progress--${tone}`)} style={v != null ? { width: `${v}%` } : undefined} />
      </div>
    </div>
  );
}
