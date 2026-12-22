import { useId, useRef, type KeyboardEvent, type ReactNode } from "react";
import { cx, useControllable } from "../lib";

export interface SegOption<V extends string = string> {
  value: V;
  label: ReactNode;
  icon?: ReactNode;
  disabled?: boolean;
  /** 选项后的小计数，如「待核实 2」 */
  count?: number;
}

/** 方向键在选项间移动，跳过禁用项 */
function moveIndex<V extends string>(opts: SegOption<V>[], from: number, dir: number): number {
  const n = opts.length;
  for (let i = 1; i <= n; i++) {
    const j = (from + dir * i + n) % n;
    if (!opts[j].disabled) return j;
  }
  return from;
}

export interface SegProps<V extends string = string> {
  options: SegOption<V>[];
  value?: V;
  defaultValue?: V;
  onChange?: (v: V) => void;
  size?: "sm" | "md";
  /** 铺满父容器宽度，选项等分 */
  block?: boolean;
  "aria-label"?: string;
  className?: string;
}

/** 分段控件：同一组互斥选项（radiogroup） */
export function Seg<V extends string = string>({ options, value, defaultValue, onChange, size = "md", block, className, ...aria }: SegProps<V>) {
  const [cur, set] = useControllable<V>(value, defaultValue ?? options[0]?.value, onChange);
  const refs = useRef<Array<HTMLButtonElement | null>>([]);
  const onKey = (e: KeyboardEvent, i: number) => {
    const dir = e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 0;
    if (!dir) return;
    e.preventDefault();
    const j = moveIndex(options, i, dir);
    set(options[j].value);
    refs.current[j]?.focus();
  };
  return (
    <div role="radiogroup" aria-label={aria["aria-label"]} className={cx("hh-seg", `hh-seg--${size}`, block && "hh-seg--block", className)}>
      {options.map((o, i) => {
        const on = o.value === cur;
        return (
          <button
            key={o.value}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={on ? 0 : -1}
            disabled={o.disabled}
            className={cx("hh-seg__item", on && "is-on")}
            onClick={() => set(o.value)}
            onKeyDown={(e) => onKey(e, i)}
          >
            {o.icon}
            <span>{o.label}</span>
            {o.count != null && <span className="hh-seg__count">{o.count}</span>}
          </button>
        );
      })}
    </div>
  );
}

export interface TabItem<V extends string = string> extends SegOption<V> {
  content?: ReactNode;
}

export interface TabsProps<V extends string = string> {
  items: TabItem<V>[];
  value?: V;
  defaultValue?: V;
  onChange?: (v: V) => void;
  /** 右侧附加内容，如历史按钮 */
  extra?: ReactNode;
  className?: string;
  "aria-label"?: string;
}

/** 标签页：底部金色指示条（对应剪辑右侧「属性 / AI 助手 / 剪辑方案」） */
export function Tabs<V extends string = string>({ items, value, defaultValue, onChange, extra, className, ...aria }: TabsProps<V>) {
  const [cur, set] = useControllable<V>(value, defaultValue ?? items[0]?.value, onChange);
  const id = useId();
  const refs = useRef<Array<HTMLButtonElement | null>>([]);
  const active = items.find((t) => t.value === cur);
  const onKey = (e: KeyboardEvent, i: number) => {
    let j = -1;
    if (e.key === "ArrowRight") j = moveIndex(items, i, 1);
    else if (e.key === "ArrowLeft") j = moveIndex(items, i, -1);
    else if (e.key === "Home") j = moveIndex(items, -1 + items.length, 1);
    else if (e.key === "End") j = moveIndex(items, 0, -1);
    if (j < 0) return;
    e.preventDefault();
    set(items[j].value);
    refs.current[j]?.focus();
  };
  return (
    <div className={cx("hh-tabs", className)}>
      <div className="hh-tabs__bar">
        <div role="tablist" aria-label={aria["aria-label"]} className="hh-tabs__list">
          {items.map((t, i) => {
            const on = t.value === cur;
            return (
              <button
                key={t.value}
                ref={(el) => {
                  refs.current[i] = el;
                }}
                type="button"
                role="tab"
                id={`${id}-t-${t.value}`}
                aria-selected={on}
                aria-controls={`${id}-p-${t.value}`}
                tabIndex={on ? 0 : -1}
                disabled={t.disabled}
                className={cx("hh-tabs__tab", on && "is-on")}
                onClick={() => set(t.value)}
                onKeyDown={(e) => onKey(e, i)}
              >
                {t.icon}
                <span>{t.label}</span>
                {t.count != null && <span className="hh-tabs__count">{t.count}</span>}
              </button>
            );
          })}
        </div>
        {extra && <div className="hh-tabs__extra">{extra}</div>}
      </div>
      {active?.content !== undefined && (
        <div role="tabpanel" id={`${id}-p-${active.value}`} aria-labelledby={`${id}-t-${active.value}`} className="hh-tabs__panel" tabIndex={0}>
          {active.content}
        </div>
      )}
    </div>
  );
}
