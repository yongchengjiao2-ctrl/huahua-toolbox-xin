import { useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent as RPointerEvent, type WheelEvent } from "react";
import { createPortal } from "react-dom";
import { Search } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import type { ResolvedTool } from "@/registry/tools";
import { useVisibleTools } from "../useTools";
import { MAC_SPACE_INDEX, MAC_SPACES, useMac, useRunningIds } from "./macStore";

const PER_PAGE = 28; // 7 列 × 4 行

/** 启动台（Launchpad）：全部工具按空间排序分页平铺，左右滑动翻页，顶部搜索即时过滤 */
export function Launchpad() {
  const open = useMac((s) => s.launchpadOpen);
  if (!open) return null;
  return <LaunchpadBody />;
}

function LaunchpadBody() {
  const tools = useVisibleTools();
  const running = useRunningIds();
  const [q, setQ] = useState("");
  const [page, setPage] = useState(0);
  const [drag, setDrag] = useState<{ x0: number; dx: number; moved: boolean } | null>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const wheelAcc = useRef(0);
  const wheelLock = useRef(0);
  const close = () => useMac.getState().openLaunchpad(false);

  const sorted = useMemo(() => {
    const list = tools.filter((t) => t.id !== "home" && t.space !== "eco");
    return list.sort((a, b) => (MAC_SPACE_INDEX.get(a.space) ?? 99) - (MAC_SPACE_INDEX.get(b.space) ?? 99));
  }, [tools]);

  const filtered = useMemo(() => {
    const k = q.trim().toLowerCase();
    if (!k) return sorted;
    return sorted.filter((t) => `${t.name} ${t.short} ${t.description || ""} ${t.id}`.toLowerCase().includes(k));
  }, [q, sorted]);

  const pages = useMemo(() => {
    const out: ResolvedTool[][] = [];
    for (let i = 0; i < filtered.length; i += PER_PAGE) out.push(filtered.slice(i, i + PER_PAGE));
    return out.length ? out : [[]];
  }, [filtered]);

  useEffect(() => setPage(0), [q]);
  const clamp = (p: number) => Math.max(0, Math.min(pages.length - 1, p));
  const runningSet = useMemo(() => new Set(running), [running]);

  const launch = (t: ResolvedTool) => {
    close();
    navigate(t.id);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        if (q) setQ("");
        else close();
      } else if (e.key === "ArrowRight" && !q) {
        setPage((p) => clamp(p + 1));
      } else if (e.key === "ArrowLeft" && !q) {
        setPage((p) => clamp(p - 1));
      } else if (e.key === "Enter" && q && filtered[0]) {
        e.preventDefault();
        launch(filtered[0]);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q, filtered, pages.length]);

  const onWheel = (e: WheelEvent) => {
    const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
    const now = Date.now();
    if (now < wheelLock.current) return;
    wheelAcc.current += delta;
    if (Math.abs(wheelAcc.current) > 50) {
      setPage((p) => clamp(p + (wheelAcc.current > 0 ? 1 : -1)));
      wheelAcc.current = 0;
      wheelLock.current = now + 480;
    }
  };

  const onPointerDown = (e: RPointerEvent) => {
    if (e.button !== 0) return;
    setDrag({ x0: e.clientX, dx: 0, moved: false });
  };
  const onPointerMove = (e: RPointerEvent) => {
    if (!drag) return;
    const dx = e.clientX - drag.x0;
    if (!drag.moved && Math.abs(dx) > 6) (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    setDrag({ ...drag, dx, moved: drag.moved || Math.abs(dx) > 6 });
  };
  const onPointerUp = (e: RPointerEvent) => {
    if (!drag) return;
    const w = stageRef.current?.clientWidth || 1000;
    if (drag.moved) {
      if (Math.abs(drag.dx) > w * 0.12) setPage((p) => clamp(p + (drag.dx < 0 ? 1 : -1)));
      const swallow = (ev: Event) => {
        ev.stopPropagation();
        ev.preventDefault();
      };
      window.addEventListener("click", swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener("click", swallow, true), 0);
    } else if (e.target === e.currentTarget || (e.target as HTMLElement).classList.contains("hh-lp__page")) {
      close(); // 点击空白处退出，与苹果启动台一致
    }
    setDrag(null);
  };

  const w = stageRef.current?.clientWidth || 0;
  const dragPct = drag && w ? (drag.dx / w) * 100 : 0;

  return createPortal(
    <div className="hh-lp" role="dialog" aria-modal="true" aria-label="启动台" onWheel={onWheel}>
      <div className="hh-lp__search">
        <Search size={14} />
        <input
          autoFocus
          value={q}
          placeholder="搜索全部工具"
          onChange={(e) => setQ(e.target.value)}
          aria-label="搜索全部工具"
        />
      </div>

      <div
        ref={stageRef}
        className="hh-lp__stage"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={() => setDrag(null)}
      >
        <div
          className={clsx("hh-lp__track", drag?.moved && "hh-lp__track--dragging")}
          style={{ transform: `translateX(calc(${-page * 100}% + ${dragPct}%))` }}
        >
          {pages.map((list, pi) => (
            <div className="hh-lp__page" key={pi}>
              {list.length === 0 ? (
                <div className="hh-lp__empty">没有找到「{q}」相关的工具</div>
              ) : (
                list.map((t, i) => {
                  const sp = MAC_SPACES.find((s) => s.id === t.space);
                  const Icon = t.Icon;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-lp__app", q && i === 0 && pi === 0 && "hh-lp__app--first")}
                      style={
                        {
                          ["--c1" as any]: t.comingSoon ? "#94a3b8" : sp?.color || "#8B8175",
                          ["--c2" as any]: t.comingSoon ? "#cbd5e1" : sp?.color2 || "#B3A89A",
                          animationDelay: `${Math.min(i, 20) * 12}ms`,
                          ...(t.comingSoon ? { opacity: 0.56, filter: "grayscale(0.9)" } : {}),
                        } as CSSProperties
                      }
                      title={t.comingSoon ? `${t.name} · 敬请期待` : t.description ? `${t.name} · ${t.description}` : t.name}
                      onClick={() => launch(t)}
                    >
                      <span className="hh-lp__icon">
                        <Icon />
                        {!t.comingSoon && runningSet.has(t.id) && <i className="hh-lp__live" />}
                      </span>
                      <span className="hh-lp__name">
                        {t.comingSoon ? `${t.short || t.name} (敬请期待)` : t.short || t.name}
                      </span>
                    </button>
                  );
                })
              )}
            </div>
          ))}
        </div>
      </div>

      {pages.length > 1 && (
        <div className="hh-lp__dots">
          {pages.map((_, i) => (
            <button
              key={i}
              type="button"
              aria-label={`第 ${i + 1} 页`}
              className={clsx("hh-lp__dot", i === page && "hh-lp__dot--on")}
              onClick={() => setPage(i)}
            />
          ))}
        </div>
      )}
    </div>,
    document.body
  );
}
