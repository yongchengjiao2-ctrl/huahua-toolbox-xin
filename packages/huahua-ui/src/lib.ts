import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";

/** 拼接 className，忽略假值 */
export function cx(...parts: Array<string | false | null | undefined | 0>): string {
  return parts.filter(Boolean).join(" ");
}

/** 受控 / 非受控 两用的状态 */
export function useControllable<T>(value: T | undefined, defaultValue: T, onChange?: (v: T) => void) {
  const [inner, setInner] = useState<T>(defaultValue);
  const controlled = value !== undefined;
  const current = controlled ? (value as T) : inner;
  const set = useCallback(
    (v: T) => {
      if (!controlled) setInner(v);
      onChange?.(v);
    },
    [controlled, onChange],
  );
  return [current, set] as const;
}

/** 点击元素外部时回调 */
export function useOutside(refs: Array<RefObject<HTMLElement | null>>, active: boolean, onOutside: () => void) {
  const cb = useRef(onOutside);
  cb.current = onOutside;
  useEffect(() => {
    if (!active) return;
    const h = (e: PointerEvent) => {
      const t = e.target as Node;
      if (refs.some((r) => r.current?.contains(t))) return;
      cb.current();
    };
    document.addEventListener("pointerdown", h, true);
    return () => document.removeEventListener("pointerdown", h, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active]);
}

/** Esc 关闭 */
export function useEscape(active: boolean, onEscape: () => void) {
  const cb = useRef(onEscape);
  cb.current = onEscape;
  useEffect(() => {
    if (!active) return;
    const h = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        cb.current();
      }
    };
    document.addEventListener("keydown", h);
    return () => document.removeEventListener("keydown", h);
  }, [active]);
}

const FOCUSABLE =
  'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';

/** 打开时把焦点困在容器内，关闭时还给之前的元素 */
export function useFocusTrap(ref: RefObject<HTMLElement | null>, active: boolean) {
  useEffect(() => {
    if (!active) return;
    const prev = document.activeElement as HTMLElement | null;
    const el = ref.current;
    if (!el) return;
    const first = el.querySelector<HTMLElement>("[data-autofocus]") || el.querySelector<HTMLElement>(FOCUSABLE) || el;
    first.focus({ preventScroll: true });
    const h = (e: KeyboardEvent) => {
      if (e.key !== "Tab") return;
      const items = Array.from(el.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((n) => n.offsetParent !== null);
      if (!items.length) {
        e.preventDefault();
        return;
      }
      const a = items[0];
      const b = items[items.length - 1];
      if (e.shiftKey && document.activeElement === a) {
        e.preventDefault();
        b.focus();
      } else if (!e.shiftKey && document.activeElement === b) {
        e.preventDefault();
        a.focus();
      }
    };
    el.addEventListener("keydown", h);
    return () => {
      el.removeEventListener("keydown", h);
      prev?.focus?.({ preventScroll: true });
    };
  }, [active, ref]);
}

export type Placement = "bottom-start" | "bottom-end" | "top" | "bottom";

/** 浮层定位：fixed 定位在锚点下方（放不下时翻到上方），并限制在视口内 */
export function useAnchorPosition(
  anchor: RefObject<HTMLElement | null>,
  floating: RefObject<HTMLElement | null>,
  open: boolean,
  placement: Placement = "bottom-start",
  gap = 6,
) {
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  useLayoutEffect(() => {
    if (!open) {
      setPos(null);
      return;
    }
    const update = () => {
      const a = anchor.current?.getBoundingClientRect();
      const f = floating.current;
      if (!a || !f) return;
      const fw = f.offsetWidth;
      const fh = f.offsetHeight;
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      let top = placement === "top" ? a.top - fh - gap : a.bottom + gap;
      if (placement !== "top" && top + fh > vh - 8 && a.top - fh - gap > 8) top = a.top - fh - gap;
      if (placement === "top" && top < 8) top = a.bottom + gap;
      let left =
        placement === "bottom-end" ? a.right - fw : placement === "top" || placement === "bottom" ? a.left + a.width / 2 - fw / 2 : a.left;
      top = Math.max(8, Math.min(top, vh - fh - 8)); // 上下都放不下时也留在窗口里
      left = Math.max(8, Math.min(left, vw - fw - 8));
      setPos({ top, left });
    };
    update();
    window.addEventListener("resize", update);
    window.addEventListener("scroll", update, true);
    return () => {
      window.removeEventListener("resize", update);
      window.removeEventListener("scroll", update, true);
    };
  }, [open, placement, gap, anchor, floating]);
  return pos;
}
