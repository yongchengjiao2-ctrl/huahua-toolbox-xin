import { useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent as RPointerEvent, type WheelEvent } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, ArrowRight, CornerDownLeft, X } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import type { SpaceId } from "@/registry/tools";
import { useVisibleTools } from "../useTools";
import { goSpace, MAC_SPACE_INDEX, MAC_SPACES, useCurrentSpaceId, useMac, useRunningIds } from "./macStore";

const CARD_W = 560;
const CARD_GAP = 36;
const STEP = CARD_W + CARD_GAP;

/**
 * 调度中心（Mission Control）：
 * 所有工作空间排成一条可左右滑动的大卡片带——触控板横扫、滚轮、鼠标拖拽、← → 键均可滑动，
 * 正中间的卡片即「当前选择」，点击或回车直接进入；卡片内的工具标签可一步直达具体工具。
 */
export function MissionControl() {
  const open = useMac((s) => s.missionOpen);
  const current = useCurrentSpaceId();
  const startIdx = current === "settings" ? 0 : MAC_SPACE_INDEX.get(current) ?? 0;
  if (!open) return null;
  return <MissionControlBody startIdx={startIdx} current={current} />;
}

function MissionControlBody({ startIdx, current }: { startIdx: number; current: SpaceId | "settings" | "all" }) {
  const tools = useVisibleTools();
  const running = useRunningIds();
  const closeWin = useWindows((s) => s.close);
  const [active, setActive] = useState(startIdx);
  const activeRef = useRef(startIdx);
  activeRef.current = active;
  const [drag, setDrag] = useState<{ x0: number; dx: number; moved: boolean } | null>(null);
  const wheelAcc = useRef(0);
  const wheelLock = useRef(0);

  const close = () => useMac.getState().openMission(false);
  const enter = (id: SpaceId) => {
    close();
    goSpace(id);
  };
  const clamp = (i: number) => Math.max(0, Math.min(MAC_SPACES.length - 1, i));

  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const toolsBySpace = useMemo(() => {
    const m = new Map<SpaceId, typeof tools>();
    for (const t of tools) {
      if (t.id === "home") continue;
      const arr = m.get(t.space) || [];
      arr.push(t);
      m.set(t.space, arr);
    }
    return m;
  }, [tools]);
  const runningSet = useMemo(() => new Set(running), [running]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        close();
      } else if (e.key === "ArrowRight") {
        e.preventDefault();
        setActive((i) => clamp(i + 1));
      } else if (e.key === "ArrowLeft") {
        e.preventDefault();
        setActive((i) => clamp(i - 1));
      } else if (e.key === "Enter") {
        e.preventDefault();
        enter(MAC_SPACES[activeRef.current].id);
      } else if (/^[1-9]$/.test(e.key) && !e.ctrlKey && !e.metaKey) {
        const i = Number(e.key) - 1;
        if (i < MAC_SPACES.length) enter(MAC_SPACES[i].id);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // 触控板横扫 / 鼠标滚轮：累积到阈值后翻一张，带节流，手感接近苹果
  const onWheel = (e: WheelEvent) => {
    const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
    const now = Date.now();
    if (now < wheelLock.current) return;
    wheelAcc.current += delta;
    if (Math.abs(wheelAcc.current) > 40) {
      setActive((i) => clamp(i + (wheelAcc.current > 0 ? 1 : -1)));
      wheelAcc.current = 0;
      wheelLock.current = now + 320;
    }
  };

  // 鼠标 / 触摸拖拽滑动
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
  const onPointerUp = () => {
    if (!drag) return;
    if (drag.moved) {
      const shift = Math.round(-drag.dx / (STEP * 0.55));
      setActive((i) => clamp(i + Math.max(-3, Math.min(3, shift))));
      // 拖拽结束后吞掉紧随的 click，避免误进入
      const swallow = (ev: Event) => {
        ev.stopPropagation();
        ev.preventDefault();
      };
      window.addEventListener("click", swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener("click", swallow, true), 0);
    }
    setDrag(null);
  };

  const offset = -active * STEP + (drag?.dx || 0);
  const runningTools = running.map((id) => byId.get(id)).filter((t): t is NonNullable<typeof t> => Boolean(t));

  return createPortal(
    <div className="hh-mc" role="dialog" aria-modal="true" aria-label="调度中心" onWheel={onWheel}>
      <div className="hh-mc__backdrop" onClick={close} />

      {/* 顶部空间缩略条（与苹果调度中心顶部 Spaces 栏一致） */}
      <div className="hh-mc__spaces">
        {MAC_SPACES.map((sp, i) => {
          const Icon = sp.icon;
          return (
            <button
              key={sp.id}
              type="button"
              className={clsx("hh-mc__space", i === active && "hh-mc__space--active", current === sp.id && "hh-mc__space--current")}
              style={{ ["--c1" as any]: sp.color, ["--c2" as any]: sp.color2 } as CSSProperties}
              onClick={() => (i === active ? enter(sp.id) : setActive(i))}
              title={`${i + 1}. ${sp.name}`}
            >
              <span className="hh-mc__space-thumb">
                <Icon />
              </span>
              <span className="hh-mc__space-name">{sp.name}</span>
            </button>
          );
        })}
      </div>

      {/* 中部：可滑动大卡片带 */}
      <div
        className={clsx("hh-mc__stage", drag?.moved && "hh-mc__stage--dragging")}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
      >
        <div className="hh-mc__track" style={{ transform: `translate(${offset - CARD_W / 2}px, -50%)` }}>
          {MAC_SPACES.map((sp, i) => {
            const Icon = sp.icon;
            const dist = Math.abs(i - active + (drag ? -drag.dx / STEP : 0));
            const scale = Math.max(0.78, 1 - dist * 0.12);
            const list = toolsBySpace.get(sp.id) || [];
            const live = list.filter((t) => runningSet.has(t.id)).length;
            return (
              <div
                key={sp.id}
                className={clsx("hh-mc__card", i === active && "hh-mc__card--active")}
                style={
                  {
                    width: CARD_W,
                    marginRight: CARD_GAP,
                    transform: `scale(${scale})`,
                    opacity: Math.max(0.35, 1 - dist * 0.28),
                    ["--c1" as any]: sp.color,
                    ["--c2" as any]: sp.color2,
                  } as CSSProperties
                }
                onClick={() => (i === active ? enter(sp.id) : setActive(i))}
              >
                <div className="hh-mc__chrome">
                  <span className="hh-traffic" aria-hidden="true">
                    <i />
                    <i />
                    <i />
                  </span>
                  <span className="hh-mc__chrome-title">{sp.name}</span>
                  {current === sp.id && <span className="hh-mc__tag">当前</span>}
                </div>
                <div className="hh-mc__body">
                  <div className="hh-mc__hero">
                    <span className="hh-mc__hero-icon">
                      <Icon />
                    </span>
                    <div className="hh-mc__hero-text">
                      <span className="hh-mc__eyebrow">{sp.eyebrow}</span>
                      <strong>{sp.name}</strong>
                      <p>{sp.desc}</p>
                    </div>
                  </div>
                  {list.length > 0 ? (
                    <div className="hh-mc__tools">
                      {list.slice(0, 10).map((t) => {
                        const TIcon = t.Icon;
                        return (
                          <button
                            key={t.id}
                            type="button"
                            className={clsx("hh-mc__tool", runningSet.has(t.id) && "hh-mc__tool--live")}
                            onClick={(e) => {
                              e.stopPropagation();
                              close();
                              navigate(t.id);
                            }}
                          >
                            <TIcon />
                            <span>{t.short || t.name}</span>
                          </button>
                        );
                      })}
                      {list.length > 10 && <span className="hh-mc__more">+{list.length - 10}</span>}
                    </div>
                  ) : (
                    <div className="hh-mc__tools hh-mc__tools--empty">今日概览 · 核心创作流水线 · 排期与备忘</div>
                  )}
                </div>
                <div className="hh-mc__foot">
                  <span>
                    {list.length > 0 ? `${list.length} 个工具` : "首页"}
                    {live > 0 && <em> · {live} 个运行中</em>}
                  </span>
                  <span className="hh-mc__enter">
                    进入空间 <CornerDownLeft size={12} />
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* 底部：运行中的窗口 */}
      <div className="hh-mc__bottom">
        <div className="hh-mc__hint">
          <ArrowLeft size={12} />
          <ArrowRight size={12} />
          <span>触控板横扫 / 滚轮 / 拖拽 滑动选择，回车或点击进入，数字键 1-{MAC_SPACES.length} 直达，Esc 返回</span>
        </div>
        {runningTools.length > 0 && (
          <div className="hh-mc__wins">
            <span className="hh-mc__wins-label">运行中的窗口</span>
            {runningTools.map((t) => {
              const sp = MAC_SPACES.find((s) => s.id === t.space);
              const TIcon = t.Icon;
              return (
                <div
                  key={t.id}
                  className="hh-mc__win"
                  style={{ ["--c1" as any]: sp?.color || "#8B8175", ["--c2" as any]: sp?.color2 || "#B3A89A" } as CSSProperties}
                >
                  <button
                    type="button"
                    className="hh-mc__win-main"
                    onClick={() => {
                      close();
                      navigate(t.id);
                    }}
                  >
                    <span className="hh-mc__win-icon">
                      <TIcon />
                    </span>
                    <span className="hh-ellipsis">{t.short || t.name}</span>
                  </button>
                  <button type="button" className="hh-mc__win-close" aria-label={`关闭 ${t.name}`} onClick={() => closeWin(t.id)}>
                    <X size={11} />
                  </button>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>,
    document.body
  );
}
