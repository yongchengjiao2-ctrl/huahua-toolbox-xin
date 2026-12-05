import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ExternalLink, Maximize2, Minimize2, Minus, Star, X } from "lucide-react";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { openDetachedTool } from "@/core/desktop";
import { useWindows, WindowContext, WIN_MIN, type WinState } from "@/core/window";
import type { ResolvedTool } from "@/registry/tools";
import { IconButton } from "@/ui";
import { ToolHost } from "./ToolHost";

type Edge = "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw";
const EDGES: Edge[] = ["n", "s", "e", "w", "ne", "nw", "se", "sw"];
type SnapKind = "max" | "left" | "right" | null;

/** 窗口内容：memo 隔离，窗口移动 / 缩放 / 聚焦时工具页不重渲染 */
const WindowBody = memo(function WindowBody({ tool }: { tool: ResolvedTool }) {
  return <ToolHost tool={tool} />;
});

function setDeskDragging(on: boolean, cursor = "") {
  const desk = document.querySelector(".hh-desk");
  desk?.classList.toggle("hh-desk--dragging", on);
  document.body.style.cursor = on ? cursor : "";
}

function updateSnapPreview(snap: SnapKind) {
  const hint = document.querySelector<HTMLElement>(".hh-snap-hint");
  if (!hint) return;
  hint.dataset.snap = snap || "";
}

export const WindowFrame = memo(function WindowFrame({ win, tool }: { win: WinState; tool: ResolvedTool }) {
  const focused = useWindows((s) => s.focusedId === win.id);
  const { focus, close, minimize, toggleMax, setRect } = useWindows.getState();
  const pinned = usePrefs((s) => s.pinned.includes(win.id));
  const togglePinned = usePrefs((s) => s.togglePinned);
  const ref = useRef<HTMLDivElement>(null);
  const [actionsHost, setActionsHost] = useState<HTMLElement | null>(null);
  const ctx = useMemo(() => ({ id: win.id, actionsHost }), [win.id, actionsHost]);
  const Icon = tool.Icon;
  const isMax = win.mode === "max";

  /* ---------------- 拖动标题栏：纯 GPU transform + rAF，零重渲染 ---------------- */
  const onTitlePointerDown = useCallback(
    (e: React.PointerEvent) => {
      if (e.button !== 0) return;
      if ((e.target as HTMLElement).closest("button, input, select, a, [data-no-drag]")) return;
      const el = ref.current;
      const deskEl = el?.parentElement;
      if (!el || !deskEl) return;
      e.preventDefault();
      focus(win.id);

      const handle = e.currentTarget as HTMLElement;
      try {
        handle.setPointerCapture(e.pointerId);
      } catch {
        /* ignore */
      }

      const desk = deskEl.getBoundingClientRect();
      const s0 = useWindows.getState().wins.find((w) => w.id === win.id)!;
      let { x, y, w, h } = s0;
      const startX = e.clientX;
      const startY = e.clientY;
      let restoredFromMax = s0.mode !== "max";
      let moved = false;
      let raf = 0;
      let nx = x;
      let ny = y;
      let snap: SnapKind = null;

      const apply = () => {
        raf = 0;
        el.style.transform = `translate3d(${nx}px, ${ny}px, 0)`;
        updateSnapPreview(snap);
      };

      const onMove = (ev: PointerEvent) => {
        const dx = ev.clientX - startX;
        const dy = ev.clientY - startY;
        if (!moved && Math.abs(dx) + Math.abs(dy) < 3) return;
        if (!moved) {
          moved = true;
          el.classList.add("hh-win--dragging");
          setDeskDragging(true, "grabbing");
        }
        if (!restoredFromMax) {
          restoredFromMax = true;
          const ratio = Math.max(0.15, Math.min(0.85, (startX - desk.left) / desk.width));
          x = Math.round(startX - desk.left - w * ratio);
          y = 0;
          el.classList.remove("hh-win--max");
          el.style.width = `${w}px`;
          el.style.height = `${h}px`;
        }
        nx = Math.min(Math.max(x + dx, -w + 160), desk.width - 160);
        ny = Math.min(Math.max(y + dy, 0), desk.height - 44);

        const rx = ev.clientX - desk.left;
        const ry = ev.clientY - desk.top;
        if (ry <= 6) snap = "max";
        else if (rx <= 10) snap = "left";
        else if (desk.width - rx <= 10) snap = "right";
        else snap = null;

        if (!raf) raf = requestAnimationFrame(apply);
      };

      const finish = () => {
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", finish);
        window.removeEventListener("pointercancel", finish);
        if (raf) cancelAnimationFrame(raf);
        el.classList.remove("hh-win--dragging");
        setDeskDragging(false);
        updateSnapPreview(null);
        try {
          if (handle.hasPointerCapture(e.pointerId)) handle.releasePointerCapture(e.pointerId);
        } catch {
          /* ignore */
        }
        if (!moved) return;

        if (snap === "max") {
          setRect(win.id, { x: Math.max(12, nx), y: 24 });
          if (useWindows.getState().wins.find((ww) => ww.id === win.id)?.mode !== "max") toggleMax(win.id);
          return;
        }
        if (snap === "left" || snap === "right") {
          const gap = 8;
          const halfW = Math.max(WIN_MIN.w, Math.floor((desk.width - gap * 3) / 2));
          const fullH = Math.max(WIN_MIN.h, Math.floor(desk.height - 60 - gap * 2));
          const sx = snap === "left" ? gap : Math.max(gap, desk.width - halfW - gap);
          setRect(win.id, { x: sx, y: gap, w: halfW, h: fullH });
          if (s0.mode === "max") {
            useWindows.setState((st) => ({
              wins: st.wins.map((ww) => (ww.id === win.id ? { ...ww, mode: "normal", prevMode: "normal" } : ww)),
            }));
          }
          return;
        }
        setRect(win.id, { x: nx, y: ny });
        if (s0.mode === "max") {
          useWindows.setState((st) => ({
            wins: st.wins.map((ww) => (ww.id === win.id ? { ...ww, mode: "normal", prevMode: "normal" } : ww)),
          }));
        }
      };

      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", finish);
      window.addEventListener("pointercancel", finish);
    },
    [win.id, focus, setRect, toggleMax]
  );

  /* ---------------- 8 向边缘缩放 ---------------- */
  const onResizeDown = useCallback(
    (edge: Edge) => (e: React.PointerEvent) => {
      if (e.button !== 0) return;
      const el = ref.current;
      const deskEl = el?.parentElement;
      if (!el || !deskEl) return;
      e.preventDefault();
      e.stopPropagation();
      focus(win.id);

      const handle = e.currentTarget as HTMLElement;
      try {
        handle.setPointerCapture(e.pointerId);
      } catch {
        /* ignore */
      }

      const desk = deskEl.getBoundingClientRect();
      const s0 = useWindows.getState().wins.find((w) => w.id === win.id)!;
      const start = { x: s0.x, y: s0.y, w: s0.w, h: s0.h, cx: e.clientX, cy: e.clientY };
      let r = { ...start };
      let raf = 0;
      el.classList.add("hh-win--dragging");
      setDeskDragging(true, getComputedStyle(handle).cursor);

      const apply = () => {
        raf = 0;
        el.style.transform = `translate3d(${r.x}px, ${r.y}px, 0)`;
        el.style.width = `${r.w}px`;
        el.style.height = `${r.h}px`;
      };

      const onMove = (ev: PointerEvent) => {
        const dx = ev.clientX - start.cx;
        const dy = ev.clientY - start.cy;
        let { x, y, w, h } = start;
        if (edge.includes("e")) w = Math.min(Math.max(WIN_MIN.w, start.w + dx), desk.width - x);
        if (edge.includes("s")) h = Math.min(Math.max(WIN_MIN.h, start.h + dy), desk.height - y);
        if (edge.includes("w")) {
          const nw = Math.max(WIN_MIN.w, start.w - dx);
          x = start.x + (start.w - nw);
          w = nw;
        }
        if (edge.includes("n")) {
          const nh = Math.max(WIN_MIN.h, start.h - dy);
          const ny = Math.max(0, start.y + (start.h - nh));
          h = start.h + (start.y - ny);
          y = ny;
        }
        r = { ...r, x, y, w, h };
        if (!raf) raf = requestAnimationFrame(apply);
      };

      const finish = () => {
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", finish);
        window.removeEventListener("pointercancel", finish);
        if (raf) cancelAnimationFrame(raf);
        el.classList.remove("hh-win--dragging");
        setDeskDragging(false);
        try {
          if (handle.hasPointerCapture(e.pointerId)) handle.releasePointerCapture(e.pointerId);
        } catch {
          /* ignore */
        }
        setRect(win.id, { x: r.x, y: r.y, w: r.w, h: r.h });
      };

      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", finish);
      window.addEventListener("pointercancel", finish);
    },
    [win.id, focus, setRect]
  );

  // store 权威矩形写回 DOM
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (isMax) {
      el.style.transform = "";
      el.style.width = "";
      el.style.height = "";
    } else {
      el.style.transform = `translate3d(${win.x}px, ${win.y}px, 0)`;
      el.style.width = `${win.w}px`;
      el.style.height = `${win.h}px`;
    }
  }, [win.x, win.y, win.w, win.h, isMax]);

  return (
    <div
      ref={ref}
      className={clsx("hh-win", focused && "hh-win--focused", isMax && "hh-win--max", win.mode === "min" && "hh-win--min")}
      style={{ zIndex: win.z }}
      onPointerDownCapture={() => {
        if (!focused) focus(win.id);
      }}
      role="dialog"
      aria-label={tool.name}
    >
      <div
        className="hh-win__bar"
        onPointerDown={onTitlePointerDown}
        onDoubleClick={(e) => {
          if ((e.target as HTMLElement).closest("button, input, select, a, [data-no-drag]")) return;
          toggleMax(win.id);
        }}
      >
        <span className="hh-win__icon">
          <Icon />
        </span>
        <span className="hh-win__title">{tool.name}</span>
        <div className="hh-win__actions" ref={setActionsHost} data-no-drag />
        <div className="hh-win__ctrls">
          <IconButton size="sm" label={pinned ? "从我的常用移除" : "添加到我的常用"} active={pinned} onClick={() => togglePinned(win.id)}>
            <Star fill={pinned ? "currentColor" : "none"} />
          </IconButton>
          <IconButton size="sm" label="在独立窗口打开" onClick={() => openDetachedTool(win.id, tool.name)}>
            <ExternalLink />
          </IconButton>
          <span className="hh-win__sep" />
          <IconButton size="sm" label="最小化" onClick={() => minimize(win.id)}>
            <Minus />
          </IconButton>
          <IconButton size="sm" label={isMax ? "还原" : "最大化"} onClick={() => toggleMax(win.id)}>
            {isMax ? <Minimize2 /> : <Maximize2 />}
          </IconButton>
          <IconButton size="sm" label="关闭" className="hh-win__close" onClick={() => close(win.id)}>
            <X />
          </IconButton>
        </div>
      </div>
      <div className="hh-win__body">
        <WindowContext.Provider value={ctx}>
          <WindowBody tool={tool} />
        </WindowContext.Provider>
      </div>
      {!isMax && EDGES.map((ed) => <span key={ed} className={`hh-win__rz hh-win__rz--${ed}`} onPointerDown={onResizeDown(ed)} />)}
    </div>
  );
});
