import { useEffect, useRef, useState, type ReactNode } from "react";
import { create } from "zustand";
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from "lucide-react";
import { clsx, stripLeadingEmoji } from "@/core/format";
import { Dialog } from "./overlay";
import { Button } from "./Button";
import { Input, Textarea } from "./form";

/* ================================================================ Toast */
export type ToastVariant = "default" | "success" | "error" | "warning" | "info";
interface ToastItem {
  id: number;
  message: ReactNode;
  title?: ReactNode;
  variant: ToastVariant;
  duration: number;
  action?: { label: string; onClick: () => void };
}
interface ToastStore {
  items: ToastItem[];
  push: (t: Omit<ToastItem, "id">) => number;
  dismiss: (id: number) => void;
}
let seq = 1;
const useToasts = create<ToastStore>((set) => ({
  items: [],
  push: (t) => {
    const id = seq++;
    set((s) => ({ items: [...s.items.slice(-3), { ...t, id }] }));
    return id;
  },
  dismiss: (id) => set((s) => ({ items: s.items.filter((x) => x.id !== id) })),
}));

export interface ToastOptions {
  title?: ReactNode;
  duration?: number;
  action?: { label: string; onClick: () => void };
}

/** 根据旧版文案的 emoji 前缀推断语义变体 */
function inferVariant(msg: string): ToastVariant {
  if (/^\s*(✅|🎉|✔|👍|📋)/u.test(msg)) return "success";
  if (/^\s*(❌|⛔|🚫)/u.test(msg)) return "error";
  if (/^\s*(⚠|⏳)/u.test(msg)) return "warning";
  if (/失败|错误|异常|无法|拒绝/.test(msg)) return "error";
  return "default";
}

/** 同一条提示 3 秒内只弹一次（多个页面/窗口同时响应同一事件时不再重复） */
const recentToasts = new Map<string, { at: number; id: number }>();

function pushToast(message: ReactNode, variant?: ToastVariant, opts: ToastOptions = {}) {
  let v = variant;
  let m = message;
  if (typeof message === "string") {
    if (!v) v = inferVariant(message);
    m = stripLeadingEmoji(message);
  }
  if (typeof m === "string") {
    const key = `${v || "default"}|${typeof opts.title === "string" ? opts.title : ""}|${m}`;
    const now = Date.now();
    const prev = recentToasts.get(key);
    if (prev && now - prev.at < 3000 && useToasts.getState().items.some((x) => x.id === prev.id)) return prev.id;
    for (const [k, r] of recentToasts) if (now - r.at > 10000) recentToasts.delete(k);
    const id = useToasts.getState().push({
      message: m,
      title: opts.title,
      variant: v || "default",
      duration: opts.duration ?? (v === "error" ? 5200 : 3500),
      action: opts.action,
    });
    recentToasts.set(key, { at: now, id });
    return id;
  }
  return useToasts.getState().push({
    message: m,
    title: opts.title,
    variant: v || "default",
    duration: opts.duration ?? (v === "error" ? 5200 : 3500),
    action: opts.action,
  });
}

/** 全局提示：toast("已保存") / toast.success() / toast.error() / toast.warning() / toast.info() */
export const toast = Object.assign((message: ReactNode, opts?: ToastOptions) => pushToast(message, undefined, opts), {
  success: (m: ReactNode, o?: ToastOptions) => pushToast(m, "success", o),
  error: (m: ReactNode, o?: ToastOptions) => pushToast(m, "error", o),
  warning: (m: ReactNode, o?: ToastOptions) => pushToast(m, "warning", o),
  info: (m: ReactNode, o?: ToastOptions) => pushToast(m, "info", o),
  dismiss: (id: number) => useToasts.getState().dismiss(id),
});

function ToastView({ t }: { t: ToastItem }) {
  const dismiss = useToasts((s) => s.dismiss);
  const [paused, setPaused] = useState(false);
  const remaining = useRef(t.duration);
  const started = useRef(Date.now());
  useEffect(() => {
    if (paused) return;
    started.current = Date.now();
    const id = window.setTimeout(() => dismiss(t.id), remaining.current);
    return () => {
      window.clearTimeout(id);
      remaining.current -= Date.now() - started.current;
    };
  }, [paused, dismiss, t.id]);
  const icon =
    t.variant === "success" ? <CheckCircle2 /> : t.variant === "error" ? <AlertCircle /> : t.variant === "warning" ? <AlertTriangle /> : t.variant === "info" ? <Info /> : null;
  return (
    <div className={clsx("hh-toast", `hh-toast--${t.variant}`)} onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} role="status">
      {icon && <span className="hh-toast__icon">{icon}</span>}
      <div className="hh-toast__msg">
        {t.title && <div className="hh-toast__title">{t.title}</div>}
        {t.message}
      </div>
      {t.action && (
        <Button
          size="sm"
          variant="soft"
          className="hh-toast__action"
          onClick={() => {
            t.action!.onClick();
            dismiss(t.id);
          }}
        >
          {t.action.label}
        </Button>
      )}
      <button className="hh-toast__close" aria-label="关闭" onClick={() => dismiss(t.id)}>
        <X />
      </button>
    </div>
  );
}

export function Toaster() {
  const items = useToasts((s) => s.items);
  return (
    <div className="hh-toaster">
      {items.map((t) => (
        <ToastView key={t.id} t={t} />
      ))}
    </div>
  );
}

/* ================================================================ confirm / prompt */
interface ConfirmReq {
  kind: "confirm" | "prompt";
  title: ReactNode;
  message?: ReactNode;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
  defaultValue?: string;
  placeholder?: string;
  multiline?: boolean;
  resolve: (v: any) => void;
}
const useConfirmStore = create<{ req: ConfirmReq | null; set: (r: ConfirmReq | null) => void }>((set) => ({
  req: null,
  set: (r) => set({ req: r }),
}));

export interface ConfirmOptions {
  title?: ReactNode;
  message?: ReactNode;
  confirmText?: string;
  cancelText?: string;
  /** 危险操作：红色按钮 */
  danger?: boolean;
}

/** 二次确认：if (await confirm({ title: "删除？", danger: true })) {...} */
export function confirm(opts: ConfirmOptions | string): Promise<boolean> {
  const o = typeof opts === "string" ? { title: opts } : opts;
  return new Promise((resolve) => {
    useConfirmStore.getState().set({ kind: "confirm", title: o.title || "确认操作", ...o, resolve });
  });
}

export interface PromptOptions extends ConfirmOptions {
  defaultValue?: string;
  placeholder?: string;
  multiline?: boolean;
}

/** 输入框弹窗：返回字符串，取消时返回 null */
export function prompt(opts: PromptOptions | string): Promise<string | null> {
  const o = typeof opts === "string" ? { title: opts } : opts;
  return new Promise((resolve) => {
    useConfirmStore.getState().set({ kind: "prompt", title: o.title || "请输入", ...o, resolve });
  });
}

export function ConfirmHost() {
  const req = useConfirmStore((s) => s.req);
  const setReq = useConfirmStore((s) => s.set);
  const [val, setVal] = useState("");
  useEffect(() => {
    if (req) setVal(req.defaultValue || "");
  }, [req]);
  if (!req) return null;
  const close = (v: any) => {
    req.resolve(v);
    setReq(null);
  };
  const ok = () => close(req.kind === "prompt" ? val : true);
  return (
    <Dialog
      open
      size="sm"
      onClose={() => close(req.kind === "prompt" ? null : false)}
      title={req.title}
      footer={
        <>
          <Button autoFocus={req.danger} onClick={() => close(req.kind === "prompt" ? null : false)}>
            {req.cancelText || "取消"}
          </Button>
          <Button variant={req.danger ? "danger" : "primary"} autoFocus={!req.danger && req.kind === "confirm"} onClick={ok}>
            {req.confirmText || "确定"}
          </Button>
        </>
      }
    >
      {req.message && <div className="hh-muted" style={{ marginBottom: req.kind === "prompt" ? 12 : 0, whiteSpace: "pre-wrap" }}>{req.message}</div>}
      {req.kind === "prompt" &&
        (req.multiline ? (
          <Textarea autoFocus value={val} placeholder={req.placeholder} rows={4} onChange={(e) => setVal(e.target.value)} />
        ) : (
          <Input
            autoFocus
            value={val}
            placeholder={req.placeholder}
            onChange={(e) => setVal(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") ok();
            }}
          />
        ))}
    </Dialog>
  );
}
