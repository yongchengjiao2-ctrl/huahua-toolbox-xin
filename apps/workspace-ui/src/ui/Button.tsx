import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { clsx } from "@/core/format";
import { Tooltip } from "./overlay";

export type ButtonVariant = "primary" | "secondary" | "ghost" | "soft" | "danger" | "danger-ghost" | "link";
export type ButtonSize = "sm" | "md" | "lg";

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  loading?: boolean;
  block?: boolean;
  /** 左侧图标（lucide 组件实例，如 <Plus />） */
  icon?: ReactNode;
  /** 右侧图标 */
  iconRight?: ReactNode;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = "secondary", size = "md", loading, block, icon, iconRight, className, children, disabled, type = "button", ...rest },
  ref
) {
  return (
    <button
      ref={ref}
      type={type}
      className={clsx(
        "hh-btn",
        variant !== "secondary" && `hh-btn--${variant}`,
        size !== "md" && `hh-btn--${size}`,
        block && "hh-btn--block",
        loading && "hh-btn--loading",
        className
      )}
      disabled={disabled || loading}
      {...rest}
    >
      {icon}
      {children !== undefined && children !== null && children !== false && <span>{children}</span>}
      {iconRight}
      {loading && (
        <span className="hh-btn__spinner">
          <span className="hh-spinner" />
        </span>
      )}
    </button>
  );
});

export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** 必填：用作 tooltip 与 aria-label */
  label: string;
  size?: "sm" | "md" | "lg";
  variant?: "plain" | "outline";
  active?: boolean;
  /** 右上角数字/红点；传 true 显示小红点 */
  badge?: number | string | boolean;
  tooltipSide?: "top" | "bottom" | "left" | "right";
  children: ReactNode;
}

export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { label, size = "md", variant = "plain", active, badge, tooltipSide = "bottom", className, children, type = "button", ...rest },
  ref
) {
  const showBadge = badge !== undefined && badge !== false && badge !== 0 && badge !== "";
  return (
    <Tooltip content={label} side={tooltipSide}>
      <button
        ref={ref}
        type={type}
        aria-label={label}
        className={clsx(
          "hh-icon-btn",
          size !== "md" && `hh-icon-btn--${size}`,
          variant === "outline" && "hh-icon-btn--outline",
          active && "hh-icon-btn--active",
          className
        )}
        {...rest}
      >
        {children}
        {showBadge && (
          <span className="hh-icon-btn__dot" style={badge === true ? { minWidth: 6, height: 6, padding: 0 } : undefined}>
            {badge === true ? "" : typeof badge === "number" && badge > 99 ? "99+" : badge}
          </span>
        )}
      </button>
    </Tooltip>
  );
});

export function ButtonGroup({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={clsx("hh-btn-group", className)}>{children}</div>;
}
