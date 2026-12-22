import {
  cloneElement,
  createContext,
  isValidElement,
  useCallback,
  useContext,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
  type Ref,
} from "react";
import { AlertTriangle, CheckCircle2, Info, X, XCircle } from "lucide-react";
import { cx, useEscape, useFocusTrap } from "../lib";
import { Portal } from "./Theme";
import { IconButton } from "./Button";

interface LayerProps {
  open: boolean;
  onClose: () => void;
  /** 标题栏上方的小字，如订单号 */
  eyebrow?: ReactNode;
  title?: ReactNode;
  /** 标题旁，如状态 Chip */
  titleExtra?: ReactNode;
  /** 标题下方一行，如用户信息 */
  description?: ReactNode;
  /** 底部操作栏 */
  footer?: ReactNode;
  children?: ReactNode;
  /** false：就地渲染（position:absolute，父元素需 position:relative），用于停靠面板和预览页 */
  portal?: boolean;
  /** 点遮罩是否关闭，默认是 */
  closeOnMask?: boolean;
  className?: string;
}

function Layer({ kind, open, onClose, eyebrow, title, titleExtra, description, footer, children, portal = true, closeOnMask = true, className, width }: LayerProps & { kind: "drawer" | "dialog"; width?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const tid = useId();
  useEscape(open, onClose);
  useFocusTrap(ref, open && portal);
  if (!open) return null;
  const node = (
    <div className={cx("hh-layer", `hh-layer--${kind}`, !portal && "is-inline")}>
      <div className="hh-layer__mask" onClick={closeOnMask ? onClose : undefined} aria-hidden />
      <div
        ref={ref}
        role="dialog"
        aria-modal={portal || undefined}
        aria-labelledby={title ? tid : undefined}
        tabIndex={-1}
        className={cx(`hh-${kind}`, className)}
        style={width ? { width } : undefined}
      >
        <div className={`hh-${kind}__head`}>
          <div className={`hh-${kind}__titles`}>
            {eyebrow && <div className="hh-layer__eyebrow">{eyebrow}</div>}
            {title && (
              <h2 id={tid} className="hh-layer__title">
                {title}
                {titleExtra}
              </h2>
            )}
            {description && <div className="hh-layer__desc">{description}</div>}
          </div>
          <IconButton className="hh-layer__close" label="关闭" icon={<X />} size="sm" onClick={onClose} />
        </div>
        <div className={`hh-${kind}__body`}>{children}</div>
        {footer && <div className={`hh-${kind}__foot`}>{footer}</div>}
      </div>
    </div>
  );
  return portal ? <Portal>{node}</Portal> : node;
}

export interface DrawerProps extends LayerProps {
  /** 宽度，默认 560（订单抽屉） */
  width?: number;
}

/** 右侧抽屉：订单详情、用户详情 */
export function Drawer({ width = 560, ...p }: DrawerProps) {
  return <Layer kind="drawer" width={width} {...p} />;
}

export interface DialogProps extends LayerProps {
  width?: number;
}

/** 居中弹窗：确认、表单、就地充值 */
export function Dialog({ width = 440, ...p }: DialogProps) {
  return <Layer kind="dialog" width={width} {...p} />;
}

/* ------------------------------------------------------------------ Toast */

export type ToastTone = "success" | "warning" | "danger" | "info";

export interface ToastOptions {
  tone?: ToastTone;
  title: ReactNode;
  description?: ReactNode;
  /** 操作按钮，如「重试」「去充值」 */
  action?: { label: string; onClick: () => void };
  /** 毫秒，0 表示不自动消失；默认 4000（danger 默认 0） */
  duration?: number;
}

interface ToastEntry extends ToastOptions {
  id: number;
}

const ToastCtx = createContext<{ show: (t: ToastOptions) => number; dismiss: (id: number) => void } | null>(null);

const toastIcon: Record<ToastTone, ReactNode> = {
  success: <CheckCircle2 />,
  warning: <AlertTriangle />,
  danger: <XCircle />,
  info: <Info />,
};

/** 单条提示的外观（也可单独用来做静态展示） */
export function ToastView({ tone = "info", title, description, action, onClose }: ToastOptions & { onClose?: () => void }) {
  return (
    <div className={cx("hh-toast", `hh-toast--${tone}`)} role={tone === "danger" ? "alert" : "status"}>
      <span className="hh-toast__icon">{toastIcon[tone]}</span>
      <div className="hh-toast__text">
        <b>{title}</b>
        {description && <span>{description}</span>}
      </div>
      {action && (
        <button type="button" className="hh-toast__action" onClick={action.onClick}>
          {action.label}
        </button>
      )}
      {onClose && <IconButton label="关闭提示" icon={<X />} size="sm" onClick={onClose} />}
    </div>
  );
}

/** 放在应用根部：提供 useToast() */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [list, setList] = useState<ToastEntry[]>([]);
  const seq = useRef(0);
  const dismiss = useCallback((id: number) => setList((l) => l.filter((t) => t.id !== id)), []);
  const show = useCallback(
    (t: ToastOptions) => {
      const id = ++seq.current;
      setList((l) => [...l.slice(-3), { ...t, id }]);
      const d = t.duration ?? (t.tone === "danger" ? 0 : 4000);
      if (d > 0) window.setTimeout(() => dismiss(id), d);
      return id;
    },
    [dismiss],
  );
  const api = useMemo(() => ({ show, dismiss }), [show, dismiss]);
  return (
    <ToastCtx.Provider value={api}>
      {children}
      <Portal>
        <div className="hh-toaster" aria-live="polite">
          {list.map((t) => (
            <ToastView key={t.id} {...t} onClose={() => dismiss(t.id)} />
          ))}
        </div>
      </Portal>
    </ToastCtx.Provider>
  );
}

export function useToast() {
  const ctx = useContext(ToastCtx);
  if (!ctx) throw new Error("useToast 需要放在 <ToastProvider> 内");
  return ctx;
}

/* ------------------------------------------------------------------ Tooltip */

export interface TooltipProps {
  content: ReactNode;
  /** 单个可聚焦子元素 */
  children: ReactElement<{ ref?: Ref<HTMLElement>; "aria-describedby"?: string }>;
  placement?: "top" | "bottom";
  /** 受控显示（预览用） */
  open?: boolean;
  delay?: number;
  /** 就地渲染（绝对定位，不走 portal），用于滚动容器内或静态展示 */
  inline?: boolean;
}

/** 悬停或聚焦时显示的说明 */
export function Tooltip({ content, children, placement = "top", open, delay = 300, inline }: TooltipProps) {
  const [show, setShow] = useState(false);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const wrap = useRef<HTMLSpanElement>(null);
  const tip = useRef<HTMLDivElement>(null);
  const timer = useRef<number | undefined>(undefined);
  const id = useId();
  const visible = open ?? show;
  useEscape(visible && open === undefined, () => setShow(false));
  useEffect(() => {
    if (!visible || inline) return;
    const a = (wrap.current?.firstElementChild as HTMLElement | null)?.getBoundingClientRect();
    const t = tip.current;
    if (!a || !t) return;
    const top = placement === "top" ? a.top - t.offsetHeight - 8 : a.bottom + 8;
    const left = Math.max(8, Math.min(a.left + a.width / 2 - t.offsetWidth / 2, window.innerWidth - t.offsetWidth - 8));
    setPos({ top, left });
  }, [visible, placement, content, inline]);
  const enter = () => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setShow(true), delay);
  };
  const leave = () => {
    window.clearTimeout(timer.current);
    setShow(false);
  };
  const child = isValidElement(children) ? cloneElement(children, { "aria-describedby": visible ? id : undefined }) : children;
  return (
    <span ref={wrap} className="hh-tooltip-anchor" onPointerEnter={enter} onPointerLeave={leave} onFocus={() => setShow(true)} onBlur={leave}>
      {child}
      {visible && inline && (
        <div id={id} role="tooltip" className={cx("hh-tooltip", `hh-tooltip--${placement}`, "is-inline")}>
          {content}
        </div>
      )}
      {visible && !inline && (
        <Portal>
          <div
            ref={tip}
            id={id}
            role="tooltip"
            className={cx("hh-tooltip", `hh-tooltip--${placement}`)}
            style={pos ? { top: pos.top, left: pos.left } : { visibility: "hidden", top: 0, left: 0 }}
          >
            {content}
          </div>
        </Portal>
      )}
    </span>
  );
}
