import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, GripVertical, LayoutDashboard, Replace } from "lucide-react";
import { type PointerEvent as Press, type RefObject, useRef, useState } from "react";
import { type Bar, type Drop, fits, move, type Pane, PANE_NAMES, PANES, resize, same, type Side, solve, unsize } from "@/lib/layout";
import { movedTo, resetLayout, setTree, stage, stepTo, useLayout } from "@/lib/workspace";
import { useCut } from "@/lib/store";
import { ContextMenu } from "./ContextMenu";
import { Key } from "./Shortcuts";
import "./panes.css";

/** 按住就能拖的那一行：播放器是播放控制条，属性是片段名那一行，其余是自己最上面那一行 */
const BAR = ".pbar, .ins-h, .lt, .tl-tools, .ag-tabs .hh-tabs__bar";
const CONTROLS = "button:not(.pane-grip), input, select, textarea, a, [role=tab]";

const barOf = (target: EventTarget | null): Pane | undefined => {
  const el = target as Element | null;
  const pane = el?.closest?.(BAR) || el?.closest?.(".pane-grip") ? el!.closest<HTMLElement>("[data-pane]")?.dataset.pane as Pane | undefined : undefined;
  return pane && !stage.fixed && !(pane === "agent" && stage.view.hidden?.has("agent")) ? pane : undefined;
};

/** 每块左边的把手：按住拖动，点一下打开菜单，选中后按方向键移动 */
export function PaneGrip({ id }: { id: Pane }) {
  return (
    <button type="button" className="pane-grip" aria-label={`移动${PANE_NAMES[id]}版块`} aria-haspopup="menu" title={`${PANE_NAMES[id]}：按住拖到别处可以移动这一块。点一下打开菜单，选中后也可以按方向键`}
      onKeyDown={(e) => {
        const side = ARROWS[e.key];
        if (!side || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
        e.preventDefault();
        e.stopPropagation();
        stage.active = id;
        stepActive(side);
      }}
      onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); useLayout.setState({ menu: { pane: id, x: r.left, y: r.bottom + 4 } }); }}>
      <GripVertical />
    </button>
  );
}

const ARROWS: Record<string, Side | undefined> = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" };

const SIDES: { side: Side; name: string; icon: React.ReactNode }[] = [
  { side: "left", name: "左", icon: <ArrowLeft /> }, { side: "right", name: "右", icon: <ArrowRight /> },
  { side: "up", name: "上", icon: <ArrowUp /> }, { side: "down", name: "下", icon: <ArrowDown /> },
];
export function PaneMenu() {
  const menu = useLayout((s) => s.menu), tree = useLayout((s) => s.tree);
  if (!menu) return null;
  const { pane } = menu, view = stage.view;
  const others = PANES.filter((p) => p !== pane && !view.hidden?.has(p));
  return (
    <ContextMenu key={`${pane},${menu.x},${menu.y}`} x={menu.x} y={menu.y} label={`移动${PANE_NAMES[pane]}版块`} onClose={() => useLayout.setState({ menu: undefined })}>
      {SIDES.map(({ side, name, icon }) => {
        const to = stepTo(pane, side);
        return (
          <button key={side} type="button" role="menuitem" disabled={typeof to === "string"} title={to === "edge" ? `已经在最${name}边` : to === "full" ? FULL : undefined}
            onClick={() => { if (typeof to !== "string") movedTo(to, pane); }}>{icon} 向{name}移<Key id={`pane.${side}`} /></button>
        );
      })}
      <hr />
      {others.map((p) => {
        const next = move(tree, view, pane, { to: p, side: "swap" }), ok = fits(next, view);
        return <button key={p} type="button" role="menuitem" disabled={!ok} title={ok ? undefined : FULL} onClick={() => movedTo(next, pane)}><Replace /> 和{PANE_NAMES[p]}对调</button>;
      })}
      <hr />
      <button type="button" role="menuitem" onClick={resetLayout}><LayoutDashboard /> 恢复默认布局</button>
    </ContextMenu>
  );
}
const FULL = "窗口太小放不下，把窗口拉大些再试";

/** 键盘：移动刚点过的那一块 */
export function stepActive(side: Side) {
  const pane = stage.active, { toast } = useCut.getState();
  if (stage.fixed) return toast("窗口太窄，版块位置固定", "info");
  if (!pane || stage.view.hidden?.has(pane)) return toast("先点一下要移动的版块", "info");
  const to = stepTo(pane, side);
  if (typeof to === "string") toast(to === "edge" ? `${PANE_NAMES[pane]}已经在这一边了` : FULL, "info");
  else movedTo(to, pane);
}

const EDGE = 14;
const WHERE: Record<Side, string> = { left: "左边", right: "右边", up: "上面", down: "下面" };
/** 鼠标指着哪里：靠边 = 放到那一侧，中间 = 对调；贴着窗口边 = 占满那一整边 */
function dropAt(pane: Pane, x: number, y: number): Drop | undefined {
  const { w, h } = stage.view, { panes } = solve(useLayout.getState().tree, stage.view);
  if (x < 0 || y < 0 || x > w || y > h) return;
  const edges: [number, Side][] = [[x, "left"], [w - x, "right"], [y, "up"], [h - y, "down"]];
  const [d, side] = edges.reduce((a, b) => (b[0] < a[0] ? b : a));
  if (d < EDGE) return { to: "edge", side };
  const to = PANES.find((p) => { const r = panes[p]; return r && x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + r.h; });
  if (!to || to === pane) return;
  const r = panes[to]!, fx = (x - r.x) / r.w, fy = (y - r.y) / r.h;
  const near: [number, Side][] = [[fx, "left"], [1 - fx, "right"], [fy, "up"], [1 - fy, "down"]];
  const [k, s] = near.reduce((a, b) => (b[0] < a[0] ? b : a));
  return { to, side: k < 0.28 ? s : "swap" };
}

/** 挂在剪辑台最外层：按住任何一个标题栏都能拖 */
export function usePaneDrag(root: RefObject<HTMLDivElement | null>) {
  return {
    onPointerDownCapture: (e: Press) => {
      const p = (e.target as Element).closest?.<HTMLElement>("[data-pane]")?.dataset.pane as Pane | undefined;
      if (p) stage.active = p;
    },
    onContextMenu: (e: React.MouseEvent) => {
      const pane = barOf(e.target);
      if (!pane || (e.target as Element).closest("input, textarea")) return;
      e.preventDefault();
      stage.active = pane;
      useLayout.setState({ menu: { pane, x: e.clientX, y: e.clientY } });
    },
    onPointerDown: (e: Press) => {
      const pane = barOf(e.target);
      if (e.button !== 0 || !pane || (e.target as Element).closest(CONTROLS)) return;
      const el = root.current!, id = e.pointerId, x0 = e.clientX, y0 = e.clientY;
      let on = false;
      const track = (ev: PointerEvent) => {
        if (ev.pointerId !== id) return;
        if (!on) {
          if (Math.hypot(ev.clientX - x0, ev.clientY - y0) < 5) return;
          on = true;
          el.setPointerCapture(id);
        }
        const r = el.getBoundingClientRect(), { tree } = useLayout.getState();
        const drop = dropAt(pane, ev.clientX - r.left, ev.clientY - r.top);
        const next = drop && move(tree, stage.view, pane, drop), moved = next && !same(next, tree, stage.view);
        useLayout.setState({ drag: { pane, x: ev.clientX, y: ev.clientY, ...(moved ? { drop, next, full: !fits(next, stage.view) } : {}) } });
      };
      const stop = (keep: boolean) => {
        window.removeEventListener("pointermove", track);
        window.removeEventListener("pointerup", up);
        window.removeEventListener("pointercancel", cancel);
        window.removeEventListener("keydown", esc, true);
        const d = useLayout.getState().drag;
        useLayout.setState({ drag: undefined });
        if (!on) return;
        // 拖完松手会在把手上补一次点击，不能当成打开菜单
        const eat = (ev: Event) => { ev.stopPropagation(); ev.preventDefault(); };
        window.addEventListener("click", eat, { capture: true, once: true });
        window.setTimeout(() => window.removeEventListener("click", eat, true));
        if (!keep || !d?.next) return;
        if (d.full) useCut.getState().toast(FULL, "info");
        else movedTo(d.next, pane);
      };
      const up = (ev: PointerEvent) => { if (ev.pointerId === id) stop(true); };
      const cancel = () => stop(false);
      const esc = (ev: KeyboardEvent) => {
        if (ev.key !== "Escape") return;
        ev.preventDefault();
        ev.stopImmediatePropagation();
        stop(false);
      };
      window.addEventListener("pointermove", track);
      window.addEventListener("pointerup", up);
      window.addEventListener("pointercancel", cancel);
      window.addEventListener("keydown", esc, true);
    },
  };
}

/** 拖动时盖在上面的一层：落点和一句说明 */
export function PaneDrop() {
  const d = useLayout((s) => s.drag);
  if (!d) return null;
  const { drop, next, full } = d;
  const at = next && !full ? solve(next, stage.view).panes[d.pane] : drop && drop.to !== "edge" ? solve(useLayout.getState().tree, stage.view).panes[drop.to] : undefined;
  const say = !drop ? "放回原位" : full ? "窗口太小，这里放不下"
    : drop.side === "swap" ? `和${PANE_NAMES[drop.to as Pane]}对调`
      : drop.to === "edge" ? `占满最${WHERE[drop.side][0]}边` : `放到${PANE_NAMES[drop.to]}${WHERE[drop.side]}`;
  return (
    <div className="pane-drag">
      {at && <div className={full ? "pane-spot bad" : "pane-spot"} style={{ left: at.x, top: at.y, width: at.w, height: at.h }} />}
      <div className="pane-tag" style={{ left: Math.min(d.x + 14, innerWidth - 230), top: Math.min(d.y + 16, innerHeight - 44) }} role="status"><b>{PANE_NAMES[d.pane]}</b>{say}</div>
    </div>
  );
}

/** 版块之间的分界线：拖动改大小，双击回到自动，选中后方向键也能调 */
export function PaneSplitter({ bar, names, className }: { bar: Bar; names: string; className?: string }) {
  const [drag, setDrag] = useState(false);
  const cur = useRef(bar);
  cur.current = bar;
  const row = bar.dir === "row";
  const set = (to: number, save = true) => setTree(resize(useLayout.getState().tree, stage.view, cur.current, to), save);
  return (
    <div className={`splitter ${row ? "v" : "h"}${drag ? " drag" : ""} ${className || ""}`} style={{ left: bar.rect.x, top: bar.rect.y, width: bar.rect.w, height: bar.rect.h }}
      role="separator" tabIndex={0} aria-orientation={row ? "vertical" : "horizontal"} aria-label={`调整${names}的大小`}
      aria-valuemin={bar.min} aria-valuemax={bar.max} aria-valuenow={bar.now} title="拖动调整大小，双击恢复默认"
      onDoubleClick={() => setTree(unsize(useLayout.getState().tree, bar))}
      onKeyDown={(e) => {
        const n = e.shiftKey ? 64 : 16;
        const to = e.altKey || e.ctrlKey ? undefined : { [row ? "ArrowLeft" : "ArrowUp"]: bar.now - n, [row ? "ArrowRight" : "ArrowDown"]: bar.now + n, Home: bar.min, End: bar.max }[e.key];
        if (to === undefined) return;
        e.preventDefault();
        e.stopPropagation();
        set(to);
      }}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        setDrag(true);
        const from = row ? e.clientX : e.clientY, size = bar.now;
        let moved = false;
        const go = (ev: PointerEvent) => { moved = true; set(size + (row ? ev.clientX : ev.clientY) - from, false); };
        const up = () => {
          setDrag(false);
          for (const t of ["pointerup", "pointercancel"]) window.removeEventListener(t, up);
          window.removeEventListener("pointermove", go);
          if (moved) setTree(useLayout.getState().tree);
        };
        window.addEventListener("pointermove", go);
        for (const t of ["pointerup", "pointercancel"]) window.addEventListener(t, up);
      }} />
  );
}
