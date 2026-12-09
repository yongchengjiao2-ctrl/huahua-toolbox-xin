import {
  cloneElement,
  isValidElement,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { clsx } from "@/core/format";

/* ============================================================== Layer stack (Esc 关闭最上层) */
const layerStack: Array<() => void> = [];
function useLayer(open: boolean, onClose: (() => void) | undefined) {
  const ref = useRef(onClose);
  ref.current = onClose;
  useEffect(() => {
    if (!open) return;
    const fn = () => ref.current?.();
    layerStack.push(fn);
    return () => {
      const i = layerStack.lastIndexOf(fn);
      if (i >= 0) layerStack.splice(i, 1);
    };
  }, [open]);
}
if (typeof window !== "undefined") {
  window.addEventListener(
    "keydown",
    (e) => {
      if (e.key === "Escape" && layerStack.length) {
        e.preventDefault();
        e.stopPropagation();
        layerStack[layerStack.length - 1]();
      }
    },
    true
  );
}
export function hasOpenLayer() {
  return (
    layerStack.length > 0 ||
    (typeof document !== "undefined" && document.body?.dataset?.tourActive === "1")
  );
}

function Portal({ children }: { children: ReactNode }) {
  return createPortal(children, document.body);
}

/* ============================================================== Positioning */
type Side = "top" | "bottom" | "left" | "right";
type Align = "start" | "center" | "end";

function computePos(anchor: DOMRect, el: DOMRect, side: Side, align: Align, gap = 6) {
  let top = 0;
  let left = 0;
  if (side === "bottom" || side === "top") {
    top = side === "bottom" ? anchor.bottom + gap : anchor.top - el.height - gap;
    if (align === "start") left = anchor.left;
    else if (align === "end") left = anchor.right - el.width;
    else left = anchor.left + anchor.width / 2 - el.width / 2;
    if (side === "bottom" && top + el.height > window.innerHeight - 8) top = anchor.top - el.height - gap;
    if (side === "top" && top < 8) top = anchor.bottom + gap;
  } else {
    left = side === "right" ? anchor.right + gap : anchor.left - el.width - gap;
    if (align === "start") top = anchor.top;
    else if (align === "end") top = anchor.bottom - el.height;
    else top = anchor.top + anchor.height / 2 - el.height / 2;
    if (side === "right" && left + el.width > window.innerWidth - 8) left = anchor.left - el.width - gap;
  }
  left = Math.max(8, Math.min(left, window.innerWidth - el.width - 8));
  top = Math.max(8, Math.min(top, window.innerHeight - el.height - 8));
  return { top, left };
}

/* ============================================================== Tooltip */
export function Tooltip({
  content,
  side = "bottom",
  children,
  delay = 380,
}: {
  content: ReactNode;
  side?: Side;
  children: ReactElement;
  delay?: number;
}) {
  const [anchor, setAnchor] = useState<DOMRect | null>(null);
  const timer = useRef<number | null>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    if (!anchor || !tipRef.current) return;
    setPos(computePos(anchor, tipRef.current.getBoundingClientRect(), side, "center"));
  }, [anchor, side]);

  if (!content || !isValidElement(children)) return children;
  const child = children as ReactElement<any>;
  const show = (e: React.MouseEvent | React.FocusEvent) => {
    const target = e.currentTarget as HTMLElement;
    if (timer.current) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setAnchor(target.getBoundingClientRect()), delay);
  };
  const hide = () => {
    if (timer.current) window.clearTimeout(timer.current);
    setAnchor(null);
    setPos(null);
  };
  return (
    <>
      {cloneElement(child, {
        onMouseEnter: (e: any) => {
          child.props.onMouseEnter?.(e);
          show(e);
        },
        onMouseLeave: (e: any) => {
          child.props.onMouseLeave?.(e);
          hide();
        },
        onMouseDown: (e: any) => {
          child.props.onMouseDown?.(e);
          hide();
        },
        onFocus: (e: any) => {
          child.props.onFocus?.(e);
        },
        onBlur: (e: any) => {
          child.props.onBlur?.(e);
          hide();
        },
      })}
      {anchor && (
        <Portal>
          <div
            ref={tipRef}
            className="hh-tooltip"
            role="tooltip"
            style={pos ? { top: pos.top, left: pos.left } : { top: -9999, left: -9999 }}
          >
            {content}
          </div>
        </Portal>
      )}
    </>
  );
}

/* ============================================================== Popover */
export interface PopoverProps {
  open: boolean;
  onClose: () => void;
  /** 锚点元素（通常为触发按钮） */
  anchorEl: HTMLElement | null;
  side?: Side;
  align?: Align;
  width?: number | string;
  className?: string;
  children: ReactNode;
}

export function Popover({ open, onClose, anchorEl, side = "bottom", align = "end", width, className, children }: PopoverProps) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  useLayer(open, onClose);

  const place = useCallback(() => {
    if (!anchorEl || !ref.current) return;
    setPos(computePos(anchorEl.getBoundingClientRect(), ref.current.getBoundingClientRect(), side, align));
  }, [anchorEl, side, align]);

  useLayoutEffect(() => {
    if (open) place();
    else setPos(null);
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node;
      if (ref.current && ref.current.contains(t)) return;
      if (anchorEl && anchorEl.contains(t)) return;
      onClose();
    };
    const onResize = () => place();
    window.addEventListener("mousedown", onDown, true);
    window.addEventListener("resize", onResize);
    return () => {
      window.removeEventListener("mousedown", onDown, true);
      window.removeEventListener("resize", onResize);
    };
  }, [open, anchorEl, onClose, place]);

  if (!open) return null;
  return (
    <Portal>
      <div
        ref={ref}
        className={clsx("hh-popover", className)}
        style={{ width, ...(pos ? { top: pos.top, left: pos.left } : { top: -9999, left: -9999 }) }}
      >
        {children}
      </div>
    </Portal>
  );
}

/* ============================================================== Menu */
export interface MenuItemDef {
  key?: string;
  label?: ReactNode;
  icon?: ReactNode;
  hint?: ReactNode;
  danger?: boolean;
  active?: boolean;
  disabled?: boolean;
  onSelect?: () => void;
  /** 分组标题 */
  section?: string;
  /** 分割线 */
  separator?: boolean;
}

export function MenuList({ items, onClose }: { items: MenuItemDef[]; onClose?: () => void }) {
  return (
    <div className="hh-menu" role="menu">
      {items.map((it, i) => {
        if (it.separator) return <div key={it.key || `sep${i}`} className="hh-menu__sep" />;
        if (it.section) return <div key={it.key || `sec${i}`} className="hh-menu__label">{it.section}</div>;
        return (
          <button
            key={it.key || i}
            role="menuitem"
            className={clsx("hh-menu__item", it.danger && "hh-menu__item--danger", it.active && "hh-menu__item--active")}
            disabled={it.disabled}
            onClick={() => {
              onClose?.();
              it.onSelect?.();
            }}
          >
            {it.icon}
            <span className="hh-ellipsis" style={{ flex: 1 }}>{it.label}</span>
            {it.hint && <span className="hh-menu__hint">{it.hint}</span>}
          </button>
        );
      })}
    </div>
  );
}

/** 下拉菜单：trigger 为任意可点击元素 */
export function Menu({
  trigger,
  items,
  side = "bottom",
  align = "end",
  width = 220,
  children,
}: {
  trigger: ReactElement;
  items?: MenuItemDef[];
  side?: Side;
  align?: Align;
  width?: number;
  /** 自定义菜单内容（替代 items） */
  children?: ReactNode | ((close: () => void) => ReactNode);
}) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const close = useCallback(() => setAnchor(null), []);
  const t = trigger as ReactElement<any>;
  return (
    <>
      {cloneElement(t, {
        onClick: (e: React.MouseEvent<HTMLElement>) => {
          t.props.onClick?.(e);
          const el = e.currentTarget;
          setAnchor((cur) => (cur ? null : el));
        },
        "aria-expanded": Boolean(anchor),
      })}
      <Popover open={Boolean(anchor)} anchorEl={anchor} onClose={close} side={side} align={align} width={width}>
        {typeof children === "function" ? children(close) : children}
        {items && <MenuList items={items} onClose={close} />}
      </Popover>
    </>
  );
}

/** 右键菜单 hook：返回 onContextMenu 处理器与渲染节点 */
export function useContextMenu() {
  const [state, setState] = useState<{ x: number; y: number; items: MenuItemDef[] } | null>(null);
  const fakeAnchor = useRef<HTMLDivElement | null>(null);
  const open = (e: React.MouseEvent, items: MenuItemDef[]) => {
    e.preventDefault();
    setState({ x: e.clientX, y: e.clientY, items });
  };
  const node = state ? (
    <Portal>
      <div ref={fakeAnchor} style={{ position: "fixed", left: state.x, top: state.y, width: 1, height: 1 }} />
      <Popover open anchorEl={fakeAnchor.current || document.body} onClose={() => setState(null)} side="bottom" align="start">
        <MenuList items={state.items} onClose={() => setState(null)} />
      </Popover>
    </Portal>
  ) : null;
  return { open, node };
}

/* ============================================================== Dialog */
export interface DialogProps {
  open: boolean;
  onClose: () => void;
  title?: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  size?: "sm" | "md" | "lg" | "xl" | "full";
  footer?: ReactNode;
  /** 底栏两端对齐（左侧放次要信息） */
  footerBetween?: boolean;
  /** 点击遮罩关闭（默认 true） */
  dismissible?: boolean;
  hideClose?: boolean;
  className?: string;
  bodyClassName?: string;
  children?: ReactNode;
}

export function Dialog({
  open,
  onClose,
  title,
  description,
  icon,
  size = "md",
  footer,
  footerBetween,
  dismissible = true,
  hideClose,
  className,
  bodyClassName,
  children,
}: DialogProps) {
  useLayer(open, dismissible ? onClose : undefined);
  const downOnOverlay = useRef(false);
  if (!open) return null;
  return (
    <Portal>
      <div
        className="hh-overlay"
        onMouseDown={(e) => (downOnOverlay.current = e.target === e.currentTarget)}
        onMouseUp={(e) => {
          if (dismissible && downOnOverlay.current && e.target === e.currentTarget) onClose();
          downOnOverlay.current = false;
        }}
      >
        <div className={clsx("hh-dialog", size !== "md" && `hh-dialog--${size}`, className)} role="dialog" aria-modal="true">
          {(title || !hideClose) && (
            <div className="hh-dialog__head">
              <div style={{ minWidth: 0 }}>
                {title && (
                  <div className="hh-dialog__title">
                    {icon}
                    {title}
                  </div>
                )}
                {description && <div className="hh-dialog__desc">{description}</div>}
              </div>
              {!hideClose && (
                <button className="hh-icon-btn hh-icon-btn--sm" aria-label="关闭" onClick={onClose}>
                  <X />
                </button>
              )}
            </div>
          )}
          <div className={clsx("hh-dialog__body", bodyClassName)}>{children}</div>
          {footer && <div className={clsx("hh-dialog__foot", footerBetween && "hh-dialog__foot--between")}>{footer}</div>}
        </div>
      </div>
    </Portal>
  );
}

/* ============================================================== Sheet (side panel) */
export interface SheetProps {
  open: boolean;
  onClose: () => void;
  title?: ReactNode;
  actions?: ReactNode;
  width?: number | string;
  side?: "right" | "left";
  /** 不显示遮罩（可与页面并行操作） */
  modeless?: boolean;
  footer?: ReactNode;
  flush?: boolean;
  className?: string;
  children?: ReactNode;
}

export function Sheet({ open, onClose, title, actions, width = 440, side = "right", modeless, footer, flush, className, children }: SheetProps) {
  useLayer(open, onClose);
  if (!open) return null;
  return (
    <Portal>
      {!modeless && <div className="hh-sheet-overlay" onClick={onClose} />}
      <aside className={clsx("hh-sheet", side === "left" && "hh-sheet--left", className)} style={{ width }}>
        {(title || actions) && (
          <div className="hh-sheet__head">
            <div className="hh-sheet__title hh-ellipsis">{title}</div>
            <div className="hh-row hh-gap-1">
              {actions}
              <button className="hh-icon-btn hh-icon-btn--sm" aria-label="关闭" onClick={onClose}>
                <X />
              </button>
            </div>
          </div>
        )}
        <div className={clsx("hh-sheet__body", flush && "hh-sheet__body--flush")}>{children}</div>
        {footer && <div className="hh-sheet__foot">{footer}</div>}
      </aside>
    </Portal>
  );
}
