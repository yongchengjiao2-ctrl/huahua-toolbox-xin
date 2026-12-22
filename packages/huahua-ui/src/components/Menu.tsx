import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { Check } from "lucide-react";
import { cx, useAnchorPosition, useEscape, useOutside, type Placement } from "../lib";
import { Portal } from "./Theme";

export interface PopoverProps {
  open: boolean;
  onClose: () => void;
  anchor: RefObject<HTMLElement | null>;
  placement?: Placement;
  /** 就地绝对定位（父元素 position:relative），不走 portal */
  inline?: boolean;
  /** 宽度与锚点一致 */
  matchWidth?: boolean;
  className?: string;
  children: ReactNode;
  role?: string;
  id?: string;
}

/** 浮层基础：定位、点外部关闭、Esc 关闭 */
export function Popover({ open, onClose, anchor, placement = "bottom-start", inline, matchWidth, className, children, role, id }: PopoverProps) {
  const ref = useRef<HTMLDivElement>(null);
  const pos = useAnchorPosition(anchor, ref, open && !inline, placement);
  useOutside([ref, anchor as RefObject<HTMLElement | null>], open, onClose);
  useEscape(open, () => {
    onClose();
    anchor.current?.focus();
  });
  if (!open) return null;
  const w = matchWidth ? anchor.current?.offsetWidth : undefined;
  if (inline) {
    return (
      <div ref={ref} id={id} role={role} className={cx("hh-pop", "is-inline", `is-${placement}`, className)} style={{ minWidth: w }}>
        {children}
      </div>
    );
  }
  const style: CSSProperties = pos ? { top: pos.top, left: pos.left, minWidth: w } : { top: 0, left: 0, visibility: "hidden", minWidth: w };
  return (
    <Portal>
      <div ref={ref} id={id} role={role} className={cx("hh-pop", className)} style={style}>
        {children}
      </div>
    </Portal>
  );
}

export type MenuEntry =
  | {
      key: string;
      label: ReactNode;
      icon?: ReactNode;
      /** 快捷键提示，如 "Ctrl D" */
      shortcut?: string;
      /** 退款、删除这类操作用红色 */
      danger?: boolean;
      disabled?: boolean;
      checked?: boolean;
      description?: ReactNode;
      onSelect?: () => void;
    }
  | { key: string; separator: true }
  | { key: string; heading: ReactNode };

export interface MenuProps {
  /** 触发元素：接收 ref 和按钮属性的渲染函数 */
  trigger: (p: {
    ref: RefObject<HTMLButtonElement | null>;
    onClick: () => void;
    onKeyDown: (e: KeyboardEvent) => void;
    "aria-haspopup": "menu";
    "aria-expanded": boolean;
  }) => ReactNode;
  items: MenuEntry[];
  placement?: Placement;
  open?: boolean;
  onOpenChange?: (o: boolean) => void;
  inline?: boolean;
  className?: string;
}

/** 下拉菜单（Menu / Dropdown）：方向键移动，回车选择，Esc 关闭 */
export function Menu({ trigger, items, placement = "bottom-start", open: openProp, onOpenChange, inline, className }: MenuProps) {
  const [inner, setInner] = useState(false);
  const open = openProp ?? inner;
  const setOpen = (o: boolean) => {
    setInner(o);
    onOpenChange?.(o);
  };
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [focusFirst, setFocusFirst] = useState<"first" | "last" | null>(null);

  const actionable = () => Array.from(list.current?.querySelectorAll<HTMLButtonElement>("[role=menuitem]:not([disabled]),[role=menuitemcheckbox]:not([disabled])") || []);
  useEffect(() => {
    if (!open || !focusFirst) return;
    const id = requestAnimationFrame(() => {
      const a = actionable();
      (focusFirst === "first" ? a[0] : a[a.length - 1])?.focus();
      setFocusFirst(null);
    });
    return () => cancelAnimationFrame(id);
  }, [open, focusFirst]);

  const onTriggerKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      setOpen(true);
      setFocusFirst("first");
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setOpen(true);
      setFocusFirst("last");
    }
  };
  const onListKey = (e: KeyboardEvent) => {
    const a = actionable();
    const i = a.indexOf(document.activeElement as HTMLButtonElement);
    let j = -1;
    if (e.key === "ArrowDown") j = (i + 1) % a.length;
    else if (e.key === "ArrowUp") j = (i - 1 + a.length) % a.length;
    else if (e.key === "Home") j = 0;
    else if (e.key === "End") j = a.length - 1;
    else if (e.key === "Tab") setOpen(false);
    if (j >= 0) {
      e.preventDefault();
      a[j]?.focus();
    }
  };
  return (
    <span className={cx("hh-menu-anchor", className)}>
      {trigger({
        ref: btn,
        onClick: () => setOpen(!open),
        onKeyDown: onTriggerKey,
        "aria-haspopup": "menu",
        "aria-expanded": open,
      })}
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} placement={placement} inline={inline}>
        <div ref={list} role="menu" className="hh-menu" onKeyDown={onListKey}>
          {items.map((it) => {
            if ("separator" in it) return <div key={it.key} role="separator" className="hh-menu__sep" />;
            if ("heading" in it) return <div key={it.key} className="hh-menu__heading">{it.heading}</div>;
            const role = it.checked === undefined ? "menuitem" : "menuitemcheckbox";
            return (
              <button
                key={it.key}
                type="button"
                role={role}
                aria-checked={it.checked}
                disabled={it.disabled}
                tabIndex={-1}
                className={cx("hh-menu__item", it.danger && "is-danger")}
                onClick={() => {
                  it.onSelect?.();
                  setOpen(false);
                  btn.current?.focus();
                }}
              >
                <span className="hh-menu__icon">{it.checked ? <Check /> : it.icon}</span>
                <span className="hh-menu__label">
                  {it.label}
                  {it.description && <small>{it.description}</small>}
                </span>
                {it.shortcut && <kbd className="hh-kbd">{it.shortcut}</kbd>}
              </button>
            );
          })}
        </div>
      </Popover>
    </span>
  );
}
