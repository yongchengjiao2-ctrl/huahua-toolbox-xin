import type { ReactNode } from "react";
import { clsx } from "@/core/format";

export interface TabItem<T extends string = string> {
  value: T;
  label: ReactNode;
  icon?: ReactNode;
  count?: number | string;
  disabled?: boolean;
}

/** 下划线页签（页面级导航） */
export function Tabs<T extends string = string>({
  items,
  value,
  onChange,
  className,
  trailing,
}: {
  items: TabItem<T>[];
  value: T;
  onChange: (v: T) => void;
  className?: string;
  trailing?: ReactNode;
}) {
  return (
    <div className={clsx("hh-tabs", className)} role="tablist">
      {items.map((it) => (
        <button
          key={it.value}
          role="tab"
          aria-selected={it.value === value}
          disabled={it.disabled}
          className={clsx("hh-tab", it.value === value && "hh-tab--active")}
          onClick={() => onChange(it.value)}
        >
          {it.icon}
          {it.label}
          {it.count !== undefined && it.count !== "" && <span className="hh-tab__count">{it.count}</span>}
        </button>
      ))}
      {trailing && <div style={{ marginLeft: "auto", display: "flex", alignItems: "center", gap: 6, paddingBottom: 4 }}>{trailing}</div>}
    </div>
  );
}

/** 分段切换（视图 / 过滤） */
export function Segmented<T extends string = string>({
  items,
  value,
  onChange,
  size = "md",
  className,
}: {
  items: TabItem<T>[];
  value: T;
  onChange: (v: T) => void;
  size?: "md" | "lg";
  className?: string;
}) {
  return (
    <div className={clsx("hh-seg", size === "lg" && "hh-seg--lg", className)} role="radiogroup">
      {items.map((it) => (
        <button
          key={it.value}
          role="radio"
          aria-checked={it.value === value}
          disabled={it.disabled}
          className={clsx("hh-seg__item", it.value === value && "hh-seg__item--active")}
          onClick={() => onChange(it.value)}
        >
          {it.icon}
          {it.label}
          {it.count !== undefined && <span className="hh-subtle">{it.count}</span>}
        </button>
      ))}
    </div>
  );
}
