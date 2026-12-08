import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { AlertCircle, AlertTriangle, CheckCircle2, Info, Sparkles } from "lucide-react";
import { clsx } from "@/core/format";
import { HuahuaCat } from "./brand";
import { useWindowCtx } from "@/core/window";

/* ================================================================ Page */
export interface PageProps {
  /** narrow 880 / medium 1120 / default 1360 / full 无限宽 / flush 无内边距且不滚动（画布、编辑器、聊天） */
  width?: "narrow" | "medium" | "default" | "full" | "flush";
  className?: string;
  children: ReactNode;
}
export function Page({ width = "default", className, children }: PageProps) {
  return (
    <div className={clsx("hh-page", width !== "default" && `hh-page--${width}`, className)}>
      <div className="hh-page__inner">{children}</div>
    </div>
  );
}

export interface PageHeaderProps {
  title: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  /** 标题右侧徽标 */
  badge?: ReactNode;
  actions?: ReactNode;
  className?: string;
}
/** Mac 风格外壳下页面头部收拢为「一行」：标题已在顶栏显示，操作按钮挂到顶栏右侧 */
function isCompactShell() {
  return typeof document !== "undefined" && document.documentElement.dataset.shell === "mac";
}

export function PageHeader({ title, description, icon, badge, actions, className }: PageHeaderProps) {
  const win = useWindowCtx();
  const compact = isCompactShell();
  if (compact && win) {
    // 聚焦窗口：整行头部隐藏，操作按钮进入顶栏；非聚焦（分屏）窗口：只保留一行标题 + 操作
    if (win.actionsHost) return actions ? createPortal(<>{actions}</>, win.actionsHost) : null;
    return (
      <div className={clsx("hh-page-header hh-page-header--compact hh-page-header--oneline", className)}>
        <div className="hh-page-header__main">
          <h1 className="hh-page-header__title">{title}</h1>
        </div>
        {actions && <div className="hh-page-header__actions">{actions}</div>}
      </div>
    );
  }
  if (compact) description = undefined;
  const descTitle = typeof description === "string" ? description : undefined;
  return (
    <div className={clsx("hh-page-header hh-page-header--compact", className)}>
      <div className="hh-page-header__main">
        {icon && <div className="hh-page-header__icon">{icon}</div>}
        <div className="hh-page-header__headline">
          <h1 className="hh-page-header__title">
            {title}
            {badge}
          </h1>
          {description && (
            <div className="hh-page-header__desc" title={descTitle}>
              {description}
            </div>
          )}
        </div>
      </div>
      {actions && <div className="hh-page-header__actions">{actions}</div>}
    </div>
  );
}

/** 把页面主操作挂到所在窗口的标题栏右侧（适合 flush 布局的页面）；独立窗口模式下挂到顶部标题条 */
export function PageActions({ children }: { children: ReactNode }) {
  const win = useWindowCtx();
  const [fallback, setFallback] = useState<HTMLElement | null>(null);
  useEffect(() => {
    if (!win) setFallback(document.getElementById("hh-page-actions"));
  }, [win]);
  const host = win ? win.actionsHost : fallback;
  if (!host) return null;
  return createPortal(children, host);
}

/* ================================================================ Card / Panel */
export interface CardProps extends React.HTMLAttributes<HTMLDivElement> {
  variant?: "default" | "flat" | "inset" | "accent";
  padding?: "none" | "default" | "lg";
  interactive?: boolean;
}
export function Card({ variant = "default", padding = "default", interactive, className, children, ...rest }: CardProps) {
  return (
    <div
      className={clsx(
        "hh-card",
        variant !== "default" && `hh-card--${variant}`,
        padding === "none" && "hh-card--pad-0",
        padding === "lg" && "hh-card--pad-lg",
        interactive && "hh-card--interactive",
        className
      )}
      {...rest}
    >
      {children}
    </div>
  );
}

export interface PanelProps {
  title?: ReactNode;
  subtitle?: ReactNode;
  icon?: ReactNode;
  actions?: ReactNode;
  footer?: ReactNode;
  /** 内容区无内边距（表格、列表） */
  flush?: boolean;
  className?: string;
  bodyClassName?: string;
  style?: React.CSSProperties;
  bodyStyle?: React.CSSProperties;
  children?: ReactNode;
}
export function Panel({ title, subtitle, icon, actions, footer, flush, className, bodyClassName, style, bodyStyle, children }: PanelProps) {
  return (
    <section className={clsx("hh-panel", className)} style={style}>
      {(title || actions) && (
        <header className="hh-panel__head">
          <div className="hh-panel__title">
            {icon}
            <span className="hh-ellipsis">{title}</span>
            {subtitle && <span className="hh-panel__sub hh-ellipsis">{subtitle}</span>}
          </div>
          {actions && <div className="hh-panel__actions">{actions}</div>}
        </header>
      )}
      <div className={clsx("hh-panel__body", flush && "hh-panel__body--flush", bodyClassName)} style={bodyStyle}>
        {children}
      </div>
      {footer && <footer className="hh-panel__foot">{footer}</footer>}
    </section>
  );
}

export function Toolbar({ children, plain, className, style }: { children: ReactNode; plain?: boolean; className?: string; style?: React.CSSProperties }) {
  return (
    <div className={clsx("hh-toolbar", plain && "hh-toolbar--plain", className)} style={style}>
      {children}
    </div>
  );
}
Toolbar.Sep = function ToolbarSep() {
  return <span className="hh-toolbar__sep" />;
};
Toolbar.Spacer = function ToolbarSpacer() {
  return <span className="hh-toolbar__spacer" />;
};

export function Divider({ label, vertical }: { label?: ReactNode; vertical?: boolean }) {
  if (label) return <div className="hh-divider-label">{label}</div>;
  return <hr className={clsx("hh-divider", vertical && "hh-divider--v")} />;
}

export function KeyValue({ items, className }: { items: Array<[ReactNode, ReactNode]>; className?: string }) {
  return (
    <dl className={clsx("hh-kv", className)}>
      {items.map(([k, v], i) => (
        <div key={i} style={{ display: "contents" }}>
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

export function SectionTitle({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="hh-section-title">
      <span>{children}</span>
      {actions}
    </div>
  );
}

/* ================================================================ Badge / Tag */
export type Tone = "neutral" | "accent" | "success" | "warning" | "danger" | "info";
export function Badge({
  tone = "neutral",
  dot,
  solid,
  outline,
  size,
  icon,
  className,
  title,
  children,
}: {
  tone?: Tone;
  dot?: boolean;
  solid?: boolean;
  outline?: boolean;
  size?: "md" | "lg";
  icon?: ReactNode;
  className?: string;
  title?: string;
  children?: ReactNode;
}) {
  return (
    <span
      title={title}
      className={clsx(
        "hh-badge",
        tone !== "neutral" && `hh-badge--${tone}`,
        dot && "hh-badge--dot",
        solid && "hh-badge--solid",
        outline && "hh-badge--outline",
        size === "lg" && "hh-badge--lg",
        className
      )}
    >
      {icon}
      {children}
    </span>
  );
}

export function Tag({
  active,
  onClick,
  onRemove,
  children,
  className,
}: {
  active?: boolean;
  onClick?: () => void;
  onRemove?: () => void;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span className={clsx("hh-tag", active && "hh-tag--active", onClick && "hh-tag--clickable", className)} onClick={onClick}>
      {children}
      {onRemove && (
        <button
          className="hh-tag__x"
          aria-label="移除"
          onClick={(e) => {
            e.stopPropagation();
            onRemove();
          }}
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round">
            <path d="M18 6 6 18M6 6l12 12" />
          </svg>
        </button>
      )}
    </span>
  );
}

/* ================================================================ Stat */
export function Stat({
  label,
  value,
  unit,
  hint,
  icon,
  trend,
  className,
}: {
  label: ReactNode;
  value: ReactNode;
  unit?: ReactNode;
  hint?: ReactNode;
  icon?: ReactNode;
  /** 正数上涨（绿），负数下跌（红） */
  trend?: { value: ReactNode; direction: "up" | "down" };
  className?: string;
}) {
  return (
    <div className={clsx("hh-stat", className)}>
      <div className="hh-stat__label">
        {icon}
        {label}
      </div>
      <div className="hh-stat__value">
        {value}
        {unit && <span className="hh-stat__unit">{unit}</span>}
      </div>
      {(hint || trend) && (
        <div className="hh-stat__hint">
          {trend && <span className={`hh-stat__trend--${trend.direction}`}>{trend.direction === "up" ? "▲" : "▼"} {trend.value} </span>}
          {hint}
        </div>
      )}
    </div>
  );
}

/** 指标卡：Card + Stat */
export function StatCard(props: React.ComponentProps<typeof Stat> & { onClick?: () => void }) {
  const { onClick, ...rest } = props;
  return (
    <Card className="hh-stat-card" interactive={Boolean(onClick)} onClick={onClick}>
      <Stat {...rest} />
    </Card>
  );
}

/* ================================================================ Avatar / Kbd */
const AVATAR_COLORS = ["#d9661f", "#2f855a", "#3e6fa8", "#7655c9", "#c2410c", "#0f766e", "#b45309", "#be123c"];
export function Avatar({ name, src, size = 28, square, className }: { name?: string; src?: string; size?: number; square?: boolean; className?: string }) {
  const n = (name || "?").trim();
  let h = 0;
  for (let i = 0; i < n.length; i++) h = (h * 31 + n.charCodeAt(i)) >>> 0;
  const bg = AVATAR_COLORS[h % AVATAR_COLORS.length];
  return (
    <span
      className={clsx("hh-avatar", square && "hh-avatar--sq", className)}
      style={{ ["--av" as any]: `${size}px`, background: src ? "var(--surface-3)" : bg }}
      title={name}
    >
      {src ? <img src={src} alt={name || ""} /> : n.slice(0, 1).toUpperCase()}
    </span>
  );
}

export function Kbd({ children }: { children: ReactNode }) {
  return <kbd className="hh-kbd">{children}</kbd>;
}

/* ================================================================ Feedback */
export function Spinner({ size = "md", className }: { size?: "md" | "lg"; className?: string }) {
  return <span className={clsx("hh-spinner", size === "lg" && "hh-spinner--lg", className)} />;
}

export function Skeleton({ width = "100%", height = 14, radius, className, style }: { width?: number | string; height?: number | string; radius?: number; className?: string; style?: React.CSSProperties }) {
  return <div className={clsx("hh-skeleton", className)} style={{ width, height, borderRadius: radius, ...style }} />;
}

/** 常用：区块加载骨架 */
export function LoadingBlock({ rows = 4, label }: { rows?: number; label?: string }) {
  return (
    <div className="hh-col hh-gap-3" style={{ padding: "8px 0" }} aria-busy="true" aria-label={label || "加载中"}>
      {Array.from({ length: rows }).map((_, i) => (
        <Skeleton key={i} height={i === 0 ? 18 : 14} width={i === 0 ? "38%" : `${92 - i * 9}%`} />
      ))}
    </div>
  );
}

export function Progress({ value, tone, indeterminate, className, style }: { value?: number; tone?: "success" | "warning" | "danger"; indeterminate?: boolean; className?: string; style?: React.CSSProperties }) {
  const v = Math.max(0, Math.min(100, Number(value || 0)));
  return (
    <div className={clsx("hh-progress", tone && `hh-progress--${tone}`, indeterminate && "hh-progress--indeterminate", className)} style={style}>
      <div className="hh-progress__bar" style={{ width: `${v}%` }} />
    </div>
  );
}

export function EmptyState({
  title = "这里还空空的",
  description,
  icon,
  cat = false,
  action,
  compact,
  className,
}: {
  title?: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  /** 显示花花猫插画（情绪化空状态） */
  cat?: boolean;
  action?: ReactNode;
  compact?: boolean;
  className?: string;
}) {
  return (
    <div className={clsx("hh-empty", compact && "hh-empty--compact", className)}>
      {cat ? <HuahuaCat className="hh-empty__art" mood="sleepy" /> : <div className="hh-empty__icon">{icon || <Sparkles />}</div>}
      <div className="hh-empty__title">{title}</div>
      {description && <div className="hh-empty__desc">{description}</div>}
      {action && <div style={{ marginTop: 6 }}>{action}</div>}
    </div>
  );
}

export function Alert({
  tone = "info",
  title,
  icon,
  actions,
  className,
  style,
  children,
}: {
  tone?: "info" | "success" | "warning" | "danger" | "accent" | "neutral";
  title?: ReactNode;
  icon?: ReactNode;
  actions?: ReactNode;
  className?: string;
  style?: React.CSSProperties;
  children?: ReactNode;
}) {
  const defIcon =
    tone === "success" ? <CheckCircle2 /> : tone === "warning" ? <AlertTriangle /> : tone === "danger" ? <AlertCircle /> : tone === "accent" ? <Sparkles /> : <Info />;
  return (
    <div className={clsx("hh-alert", tone !== "neutral" && `hh-alert--${tone}`, className)} style={style} role={tone === "danger" ? "alert" : undefined}>
      <span className="hh-alert__icon">{icon || defIcon}</span>
      <div className="hh-alert__body">
        {title && <div className="hh-alert__title">{title}</div>}
        {children}
      </div>
      {actions && <div className="hh-alert__actions">{actions}</div>}
    </div>
  );
}

/** 错误条：带重试按钮 */
export function ErrorState({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const msg = error instanceof Error ? error.message : String(error || "加载失败");
  return (
    <Alert
      tone="danger"
      title="加载失败"
      actions={
        onRetry ? (
          <button className="hh-btn hh-btn--sm" onClick={onRetry}>
            重试
          </button>
        ) : undefined
      }
    >
      {msg}
    </Alert>
  );
}

/* ================================================================ List */
export function ListItem({
  title,
  subtitle,
  leading,
  trailing,
  active,
  onClick,
  className,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  leading?: ReactNode;
  trailing?: ReactNode;
  active?: boolean;
  onClick?: () => void;
  className?: string;
}) {
  return (
    <div
      className={clsx("hh-list-item", onClick && "hh-list-item--clickable", active && "hh-list-item--active", className)}
      onClick={onClick}
    >
      {leading}
      <div className="hh-list-item__main">
        <div className="hh-list-item__title">{title}</div>
        {subtitle && <div className="hh-list-item__sub">{subtitle}</div>}
      </div>
      {trailing}
    </div>
  );
}
