import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import s from "../overseas.module.css";

export interface TipPayload {
  title: ReactNode;
  rows: Array<[ReactNode, ReactNode]>;
  foot?: ReactNode;
  /** 标题前的色点 */
  color?: string;
}

function TooltipLayer({ payload, posRef, elRef }: { payload: TipPayload; posRef: React.RefObject<{ x: number; y: number }>; elRef: React.RefObject<HTMLDivElement | null> }) {
  useLayoutEffect(() => {
    placeTooltip(elRef.current, posRef.current);
  }, [payload, elRef, posRef]);
  return createPortal(
    <div ref={elRef} className={s.tip} role="tooltip">
      <div className={s.tipTitle}>
        {payload.color && <i className={s.tipDot} style={{ background: payload.color }} />}
        <span>{payload.title}</span>
      </div>
      <div className={s.tipGrid}>
        {payload.rows.map(([k, v], i) => (
          <div key={i} style={{ display: "contents" }}>
            <span className={s.tipK}>{k}</span>
            <span className={s.tipV}>{v}</span>
          </div>
        ))}
      </div>
      {payload.foot && <div className={s.tipFoot}>{payload.foot}</div>}
    </div>,
    document.body
  );
}

function placeTooltip(el: HTMLDivElement | null, pos: { x: number; y: number } | null) {
  if (!el || !pos) return;
  const pad = 14;
  const w = el.offsetWidth || 240;
  const h = el.offsetHeight || 120;
  let x = pos.x + pad;
  let y = pos.y + pad;
  // 浮层以 fixed 定位于视口，这里只用视口尺寸防止越界
  if (x + w > window.innerWidth - 10) x = Math.max(10, pos.x - w - pad);
  if (y + h > window.innerHeight - 10) y = Math.max(10, pos.y - h - pad);
  el.style.left = x + "px";
  el.style.top = y + "px";
}

/**
 * 图表悬浮提示：bind(payload) 返回鼠标事件处理器；node 需渲染在组件树中。
 * resetKey 变化时（数据刷新）自动隐藏，避免元素卸载后残留。
 */
export function useChartTooltip(resetKey?: unknown) {
  const [payload, setPayload] = useState<TipPayload | null>(null);
  const posRef = useRef<{ x: number; y: number }>({ x: 0, y: 0 });
  const elRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    setPayload(null);
  }, [resetKey]);

  const hide = useCallback(() => setPayload(null), []);

  const bind = useCallback(
    (p: TipPayload) => ({
      onMouseEnter: (e: React.MouseEvent) => {
        posRef.current = { x: e.clientX, y: e.clientY };
        setPayload(p);
      },
      onMouseMove: (e: React.MouseEvent) => {
        posRef.current = { x: e.clientX, y: e.clientY };
        placeTooltip(elRef.current, posRef.current);
      },
      onMouseLeave: () => setPayload(null),
    }),
    []
  );

  const node = payload ? <TooltipLayer payload={payload} posRef={posRef} elRef={elRef} /> : null;
  return { bind, hide, node };
}
