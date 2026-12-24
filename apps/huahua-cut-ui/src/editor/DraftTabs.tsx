import { ChevronDown, ChevronLeft, ChevronRight, X } from "lucide-react";
import { Popover } from "@hh/ui";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useCut } from "@/lib/store";
import { ContextMenu, MenuKeys } from "./ContextMenu";

/**
 * 打开着的草稿：点一下切换，双击改名，× 关闭，按住拖动排序，右键批量关闭。切换和关闭前都会等修改写完。
 * 放不下时：滚轮、拖下面的滚动条、点两端箭头都能滚，右边的下拉列表列出全部。
 */
export function DraftTabs() {
  const tabs = useCut((s) => s.openTabs);
  const project = useCut((s) => s.project);
  const view = useCut((s) => s.view);
  const saving = useCut((s) => s.busy);
  const running = useCut((s) => s.running);
  const [edit, setEdit] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const [all, setAll] = useState(false);
  const [lifted, setLifted] = useState("");
  const { openProject, closeTab, closeTabs, moveTab, apply, toast } = useCut.getState();
  const list = useRef<HTMLDivElement>(null);
  const more = useRef<HTMLButtonElement>(null);
  const active = view === "editor" ? project?.id : undefined;
  /** 滚动情况：0 到 1 的起点和可见比例。ratio 为 1 就是全放得下 */
  const [bar, setBar] = useState({ from: 0, ratio: 1 });
  const measure = useCallback(() => {
    const el = list.current;
    if (!el) return;
    const ratio = el.scrollWidth > el.clientWidth + 1 ? el.clientWidth / el.scrollWidth : 1, from = el.scrollLeft / el.scrollWidth;
    setBar((b) => (Math.abs(b.from - from) < 0.0005 && Math.abs(b.ratio - ratio) < 0.0005 ? b : { from, ratio }));
  }, []);
  const reveal = useCallback(() => list.current?.querySelector(".tab.on")?.scrollIntoView({ block: "nearest", inline: "nearest" }), []);
  const many = tabs.length > 0;
  useEffect(() => {
    const el = list.current;
    if (!el) return;
    // 窗口变窄、旁边的按钮变宽时，当前标签仍要看得见
    const ro = new ResizeObserver(() => { reveal(); measure(); });
    ro.observe(el);
    const wheel = (e: WheelEvent) => {
      const d = (Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY) * (e.deltaMode === 1 ? 16 : 1);
      if (!d || el.scrollWidth <= el.clientWidth) return;
      e.preventDefault();
      el.scrollLeft += d;
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => { ro.disconnect(); el.removeEventListener("wheel", wheel); };
  }, [many, measure, reveal]);
  const names = tabs.map((t) => t.id + t.name).join();
  useLayoutEffect(() => { if (!lifted) reveal(); measure(); }, [active, names, bar.ratio < 1]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!many) return null;

  const go = (id: string) => { if (id !== active) openProject(id).catch((e) => toast(e.message || "草稿打不开", "err")); };
  const scroll = (d: number) => list.current!.scrollBy({ left: d * list.current!.clientWidth * 0.7, behavior: "smooth" });
  const over = bar.ratio < 1;

  /** 按住标签左右拖：越过旁边那个的中线就换位，拖到边上自动滚动 */
  const lift = (e: React.PointerEvent, id: string) => {
    if (e.button !== 0 || (e.target as Element).closest(".tab__x, input")) return;
    const el = list.current!, x0 = e.clientX;
    let on = false, x = x0, raf = 0;
    const place = () => {
      const now = useCut.getState().openTabs, from = now.findIndex((t) => t.id === id);
      const els = [...el.querySelectorAll<HTMLElement>("[data-draft-tab]")];
      let to = from;
      while (to > 0 && x < mid(els[to - 1])) to--;
      if (to === from) while (to < els.length - 1 && x > mid(els[to + 1])) to++;
      if (to !== from) moveTab(id, to);
    };
    const roll = () => {
      raf = requestAnimationFrame(roll);
      const r = el.getBoundingClientRect(), d = x < r.left + 24 ? -8 : x > r.right - 24 ? 8 : 0;
      if (d) { el.scrollLeft += d; place(); }
    };
    const track = (ev: PointerEvent) => {
      x = ev.clientX;
      if (!on) {
        if (Math.abs(x - x0) < 6) return;
        on = true;
        setLifted(id);
        el.setPointerCapture(ev.pointerId);
        roll();
      }
      place();
    };
    const up = () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("pointermove", track);
      for (const t of ["pointerup", "pointercancel"]) window.removeEventListener(t, up);
      setLifted("");
    };
    window.addEventListener("pointermove", track);
    for (const t of ["pointerup", "pointercancel"]) window.addEventListener(t, up);
  };

  const dragBar = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const el = list.current!, track = e.currentTarget, r = track.getBoundingClientRect(), k = el.scrollWidth / r.width;
    const at = (e.clientX - r.left) * k;
    if (at < el.scrollLeft || at > el.scrollLeft + el.clientWidth) el.scrollLeft = at - el.clientWidth / 2; // 点空白处直接过去
    const x0 = e.clientX, s0 = el.scrollLeft;
    track.setPointerCapture(e.pointerId);
    track.onpointermove = (ev) => { el.scrollLeft = s0 + (ev.clientX - x0) * k; };
    track.onpointerup = track.onpointercancel = () => { track.onpointermove = null; };
  };

  const at = menu ? tabs.findIndex((t) => t.id === menu.id) : -1;
  const ids = tabs.map((t) => t.id);
  return (
    <div className={over ? "tabs-box is-over" : "tabs-box"}>
      {over && <button type="button" className="tabs-go" aria-label="向前滚动标签" title="前面的草稿" disabled={bar.from < 0.001} onClick={() => scroll(-1)}><ChevronLeft /></button>}
      <div className="tabs-view">
        <div className="tabs" role="tablist" aria-label="打开的草稿" ref={list} onScroll={measure}>
          {tabs.map((t) => {
            const on = t.id === active;
            const name = on ? project!.name : t.name;
            return (
              <div key={t.id} className={`tab${on ? " on" : ""}${lifted === t.id ? " lifted" : ""}`} data-draft-tab={t.id}
                title={on && project ? `${name} · ${project.ratio === "original" ? "原始比例" : project.ratio} · ${project.width}×${project.height} · ${project.fps}fps · ${saving ? "正在保存" : "已自动保存"}（双击改名）` : name}
                onPointerDown={(e) => lift(e, t.id)}
                onContextMenu={(e) => { e.preventDefault(); const r = e.currentTarget.getBoundingClientRect(); setMenu({ id: t.id, x: e.button === 2 ? e.clientX : r.left, y: e.button === 2 ? e.clientY : r.bottom }); }}
                onAuxClick={(e) => { if (e.button === 1) void closeTab(t.id); }}>
                {on && edit !== null ? (
                  <input className="namebox" aria-label="草稿名称" autoFocus value={edit} onFocus={(e) => e.target.select()} onChange={(e) => setEdit(e.target.value)}
                    onBlur={() => { const v = edit.trim(); setEdit(null); if (v && v !== name) void apply([{ type: "set_project", args: { name: v } }], "重命名"); }}
                    onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") setEdit(null); }} />
                ) : (
                  <button type="button" role="tab" aria-selected={on} className="tab__name" onDoubleClick={() => on && setEdit(name)} onClick={() => go(t.id)}>
                    {running[t.id] && <i className="tab__run" title="正在执行" />}
                    <span>{name || "未命名"}</span>
                  </button>
                )}
                <button type="button" className="tab__x" aria-label={`关闭 ${name}`} title="关闭标签，草稿还在" onClick={() => void closeTab(t.id)}><X /></button>
              </div>
            );
          })}
        </div>
        {over && <div className="tabs-bar" aria-hidden onPointerDown={dragBar}><i style={{ left: `${bar.from * 100}%`, width: `${bar.ratio * 100}%` }} /></div>}
      </div>
      {over && <button type="button" className="tabs-go" aria-label="向后滚动标签" title="后面的草稿" disabled={bar.from + bar.ratio > 0.999} onClick={() => scroll(1)}><ChevronRight /></button>}
      {tabs.length > 1 && (
        <button type="button" ref={more} className="tabs-go tabs-all" aria-label="全部打开的草稿" title={`打开着 ${tabs.length} 份草稿，点开看全部`} aria-haspopup="menu" aria-expanded={all} onClick={() => setAll(!all)}><ChevronDown /></button>
      )}
      <Popover open={all} onClose={() => setAll(false)} anchor={more} placement="bottom-end" className="menu tabs-menu">
        <MenuKeys label="全部打开的草稿" onPick={() => setAll(false)}>
          {tabs.map((t) => (
            <button key={t.id} type="button" role="menuitem" className={t.id === active ? "on" : ""} ref={t.id === active ? showOnce : undefined} aria-current={t.id === active || undefined} title={t.name} onClick={() => go(t.id)}>
              {running[t.id] ? <i className="tab__run" title="正在执行" /> : <i className="tabs-dot" />}<span>{t.name || "未命名"}</span>
            </button>
          ))}
        </MenuKeys>
      </Popover>
      {menu && at >= 0 && (
        <ContextMenu key={`${menu.id},${menu.x}`} x={menu.x} y={menu.y} label="草稿标签" onClose={() => setMenu(null)}>
          <button type="button" role="menuitem" onClick={() => void closeTab(menu.id)}>关闭</button>
          <button type="button" role="menuitem" disabled={tabs.length < 2} onClick={() => void closeTabs(ids.filter((id) => id !== menu.id), menu.id)}>关闭其他</button>
          <button type="button" role="menuitem" disabled={at === tabs.length - 1} onClick={() => void closeTabs(ids.slice(at + 1), menu.id)}>关闭右侧</button>
          <button type="button" role="menuitem" onClick={() => void closeTabs(ids)}>全部关闭</button>
        </ContextMenu>
      )}
    </div>
  );
}
/** 列表很长时，打开就能看到当前这一份 */
const showOnce = (el: HTMLElement | null) => el?.scrollIntoView({ block: "nearest" });
const mid = (el: HTMLElement) => { const r = el.getBoundingClientRect(); return r.left + r.width / 2; };
