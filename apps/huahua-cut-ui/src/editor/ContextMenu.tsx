import { Portal, useEscape } from "@hh/ui";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

const EDGE = 8;

/** 菜单键盘操作：上下键、Home、End 移动，回车执行。焦点还不在某一项上时，下键到第一项、上键到最后一项 */
export function menuKeys(e: KeyboardEvent<HTMLElement>) {
  if (e.key === "Enter" || e.key === " ") return e.stopPropagation(); // 交给按钮自己，不触发播放等快捷键
  const list = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"));
  const at = list.indexOf(document.activeElement as HTMLButtonElement), n = list.length;
  const to = { ArrowDown: (at + 1) % n, ArrowUp: at < 0 ? n - 1 : (at - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
  if (to === undefined || !n) return;
  e.preventDefault();
  e.stopPropagation();
  list[to].focus();
}

/** 打开时把焦点放进来，键盘马上能用；关闭时还给原来的元素 */
export function MenuKeys({ children, label, onPick }: { children: ReactNode; label?: string; onPick?: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const back = document.activeElement as HTMLElement | null;
    const raf = requestAnimationFrame(() => ref.current?.focus({ preventScroll: true })); // 弹层定好位置、显示出来以后才能拿到焦点
    // 用户点了别处、焦点已经走了，就不抢回来
    return () => { cancelAnimationFrame(raf); if (!document.activeElement || document.activeElement === document.body) back?.focus?.({ preventScroll: true }); };
  }, []);
  return (
    <div ref={ref} role="menu" aria-label={label} tabIndex={-1} className="menu-keys" onKeyDown={menuKeys}
      onClick={(e) => { if ((e.target as HTMLElement).closest("button:not(:disabled)")) onPick?.(); }}>
      {children}
    </div>
  );
}

/** 右键菜单：始终完整显示在窗口内。下面放不下往上翻，右边放不下往左，窗口很矮时菜单里面滚动 */
export function ContextMenu({ x, y, label, onClose, children }: { x: number; y: number; label: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: x, top: y });
  const close = useRef(onClose);
  close.current = onClose;
  useEscape(true, onClose);
  useLayoutEffect(() => {
    const place = () => {
      const el = ref.current!;
      const w = el.offsetWidth, h = el.offsetHeight;
      const left = x + w > innerWidth - EDGE ? x - w : x;
      const top = y + h > innerHeight - EDGE ? y - h : y;
      setPos({ left: Math.max(EDGE, Math.min(left, innerWidth - w - EDGE)), top: Math.max(EDGE, Math.min(top, innerHeight - h - EDGE)) });
    };
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [x, y]);
  useEffect(() => {
    const out = (e: Event) => { if (!ref.current?.contains(e.target as Node)) close.current(); };
    document.addEventListener("pointerdown", out, true);
    document.addEventListener("wheel", out, true);
    return () => { document.removeEventListener("pointerdown", out, true); document.removeEventListener("wheel", out, true); };
  }, []);
  return (
    <Portal>
      <div ref={ref} className="menu" style={pos} onContextMenu={(e) => e.preventDefault()}>
        <MenuKeys label={label} onPick={onClose}>{children}</MenuKeys>
      </div>
    </Portal>
  );
}
