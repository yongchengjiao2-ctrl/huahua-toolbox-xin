import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { AudioLines, LocateFixed } from "lucide-react";
import { thumbUrl } from "@/lib/api";
import { findClip, livePlan, useCut } from "@/lib/store";
import { US } from "@/lib/util";
import { BOX_MS, CURSOR_SIZE, ease, fadeIn, placeLabels, RING_MS, roleColor, type Box, type CursorStyle } from "./motion";
import { clearCrew, crew, follow, lastTarget, resumeFollow, snapshot, subscribe, timeline, type CrewTarget, type Cursor } from "./state";
import "./crew.css";

/** 目标在时间线里的行；还没建出来的轨道按类型估计：画面、文字在上方，声音在下方 */
function rowOf(t: CrewTarget): { y: number; h: number } | undefined {
  const rows = timeline.current?.rows;
  if (!rows?.length) return;
  const row = rows.find((r) => r.track.id === t.trackId);
  if (row) return row;
  const last = rows[rows.length - 1];
  if (t.trackKind === "audio") return { y: last.y + last.h, h: 40 };
  return { y: rows[0].y, h: rows[0].h };
}

/** 目标在窗口里的位置，超出时间线可见范围时贴边 */
function place(at: CrewTarget | undefined, landed: boolean): { x: number; y: number; box?: Box } | undefined {
  // 写入之后按片段的实时位置画：同轨的其他步骤可能刚好把它挪开
  const now = landed && at?.clipId ? findClip(useCut.getState().project, at.clipId) : undefined;
  const t = at && now ? { ...at, trackId: now.track.id, startUs: now.clip.startUs, endUs: now.clip.startUs + now.clip.durationUs, atUs: at.atUs - at.startUs + now.clip.startUs } : at;
  const tl = timeline.current;
  if (!tl) return;
  const view = tl.canvas.getBoundingClientRect();
  const px = useCut.getState().pxPerSec / US;
  const X = (us: number) => view.left + tl.pad + us * px - tl.scroller.scrollLeft;
  const top = view.top + tl.ruler, clampX = (x: number) => Math.min(view.right - 8, Math.max(view.left, x)), clampY = (y: number) => Math.min(view.bottom - 8, Math.max(top, y));
  const row = t && rowOf(t);
  if (!t || !row) return { x: view.left + view.width / 2, y: top + 24 };
  const y0 = view.top + row.y - tl.scroller.scrollTop;
  const a = clampX(X(t.startUs)), b = clampX(X(t.endUs));
  // 整段操作落在片段靠前处；修剪、切开这类有明确位置的，正好落在那里
  const inside = t.atUs > t.startUs ? X(t.atUs) : X(t.startUs) + Math.min(30, ((t.endUs - t.startUs) * px) / 2);
  const cy0 = clampY(y0), cy1 = clampY(y0 + row.h);
  return { x: clampX(inside), y: clampY(y0 + row.h * 0.6), box: t.endUs > t.startUs && b > a && cy1 > cy0 ? { x: a, y: cy0, w: Math.max(6, b - a), h: cy1 - cy0 } : undefined };
}

/** 跟随时最多缩小到每秒这么多像素，再小就看不清片段了 */
const FOLLOW_MIN_ZOOM = 16;

/** 素材卡片在屏幕上露出来的部分；看不见时返回空 */
function visibleCard(id: string): DOMRect | undefined {
  const el = document.querySelector<HTMLElement>(`[data-media-id="${CSS.escape(id)}"]`);
  if (!el) return;
  const r = el.getBoundingClientRect();
  let { left, top, right, bottom } = r;
  for (let p = el.parentElement; p; p = p.parentElement) {
    if (getComputedStyle(p).overflow === "visible") continue;
    const q = p.getBoundingClientRect();
    left = Math.max(left, q.left); top = Math.max(top, q.top); right = Math.min(right, q.right); bottom = Math.min(bottom, q.bottom);
  }
  const shown = Math.max(0, right - left) * Math.max(0, bottom - top);
  return shown >= r.width * r.height * 0.4 && shown > 0 ? new DOMRect(left, top, right - left, bottom - top) : undefined;
}

function originOf(c: Cursor, to: { x: number; y: number }) {
  if (c.from) {
    const card = visibleCard(c.from);
    if (card) return { x: card.x + card.width / 2, y: card.y + card.height / 2 };
    const lib = document.querySelector("[data-crew-library]")?.getBoundingClientRect();
    if (lib && lib.width > 0) return { x: lib.right - 10, y: lib.top + lib.height * 0.6 };
    return { x: 4, y: window.innerHeight * 0.4 };
  }
  // 从落点附近出发，几个光标错开方向，不叠在一起
  const side = c.ordinal % 2 ? -1 : 1;
  return { x: Math.min(window.innerWidth - 20, Math.max(8, to.x + side * (90 + (c.ordinal % 3) * 30))), y: Math.max(40, to.y - 46 - (c.ordinal % 4) * 14) };
}

/**
 * 跟随：正在做的几处都要露出来。有看不见的就滚过去；隔得太远一屏放不下就先缩小。
 * 缩到底仍放不下（片子很长）时，还有一处看得见就不动，免得来回跳。
 */
function reveal(targets: CrewTarget[]) {
  const tl = timeline.current;
  const st = useCut.getState();
  if (!tl || !targets.length || st.settings.followOff || st.playing) return;
  const el = tl.scroller, now = performance.now();
  const xs = targets.map((t) => tl.pad + (t.atUs * st.pxPerSec) / US);
  const rows = targets.map(rowOf);
  const inX = (x: number) => x >= el.scrollLeft && x <= el.scrollLeft + el.clientWidth - 48;
  const inY = (r?: { y: number; h: number }) => !r || (r.y >= el.scrollTop + tl.ruler - r.h / 2 && r.y + r.h / 2 <= el.scrollTop + el.clientHeight);
  const left = Math.min(...xs), spread = Math.max(...xs) - left, fits = spread <= el.clientWidth * 0.85;
  const lostX = !xs.every(inX), lostY = !rows.some(inY);
  if (!lostX && !lostY) return;
  if (lostX && !fits && st.pxPerSec <= FOLLOW_MIN_ZOOM && xs.some((x, i) => inX(x) && inY(rows[i]))) return;
  if (!follow.allow(now)) return;
  if (lostX && !fits && st.pxPerSec > FOLLOW_MIN_ZOOM) {
    const zoom = Math.max(FOLLOW_MIN_ZOOM, (st.pxPerSec * el.clientWidth * 0.82) / spread);
    st.setZoom(zoom);
    // 新的宽度下一次渲染才生效，等它排好再滚
    requestAnimationFrame(() => { el.scrollLeft = Math.max(0, tl.pad + ((left - tl.pad) * zoom) / st.pxPerSec - el.clientWidth / 8); });
  } else if (lostX) {
    el.scrollLeft = Math.max(0, (fits ? left : xs[0]) - el.clientWidth / 8);
  }
  const row = rows[0];
  if (row && !rows.some(inY)) el.scrollTop = Math.max(0, row.y - tl.ruler - 8);
}

const SHAPES: Record<CursorStyle, React.ReactNode> = {
  arrow: <path d="M1 1l16 14-7 .8 3.8 6.5-3.3 1.5-3.6-6.8L1 22z" fill="currentColor" stroke="#fff" strokeWidth="1" strokeLinejoin="round" />,
  compact: <path d="M1 1l10 9-4.6.5 2.4 4.2-1.8.8-2.3-4.3L1 14z" fill="currentColor" stroke="#fff" strokeWidth=".8" strokeLinejoin="round" />,
  crosshair: <path d="M9.5 1v6M9.5 12v6M1 9.5h6M12 9.5h6" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />,
};

/** 执行中自己滚动了时间线：停止跟随，点一下回到正在剪的位置 */
function FollowPill() {
  useSyncExternalStore(subscribe, snapshot);
  const off = useCut((s) => !!s.settings.followOff);
  const working = useCut((s) => !!livePlan(s) || s.plans.some((p) => p.projectId === s.project?.id && p.status === "running"));
  const held = follow.held;
  const busy = working || crew.size > 0;
  // 做完一会儿还没有下一步，就不再提示
  useEffect(() => {
    if (!held || busy) return;
    const t = setTimeout(resumeFollow, 4000);
    return () => clearTimeout(t);
  }, [held, busy]);
  const view = timeline.current?.canvas.getBoundingClientRect();
  if (!held || off || !view) return null;
  return createPortal(
    <button type="button" className="crew-follow" style={{ left: view.left + view.width / 2, top: view.bottom - 44 }}
      onClick={() => { resumeFollow(); if (lastTarget) reveal([...crew.values()].flatMap((c) => (c.target && c.landed === undefined ? [c.target] : [])).concat(lastTarget).slice(0, 1)); }}>
      <LocateFixed />恢复跟随，回到正在剪的位置
    </button>, document.body);
}

/** 多光标层：盖住整个窗口，不挡操作。时间线滚动、缩放时落点实时重算 */
export function CrewLayer() {
  useSyncExternalStore(subscribe, snapshot);
  const project = useCut((s) => s.project);
  const style = useCut((s) => s.settings.cursorStyle) || "arrow";
  const root = useRef<HTMLDivElement>(null);
  const cursors = [...crew.values()];
  const count: Record<string, number> = {};
  for (const c of cursors) count[c.role] = (count[c.role] || 0) + 1;
  const [w, h] = CURSOR_SIZE[style];
  const cross = style === "crosshair";

  useEffect(() => () => clearCrew(), [project?.id]);

  // 执行中按 Esc 停止。对话框或弹出菜单开着时让 Esc 先关它们；拼音选字时不算
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || document.querySelector(".modal-mask, .hh-layer, .player.big, .hh-pop, .hh-menu, .menu, .skill-pop, .cadd-pop, .avm-pop")) return;
      const st = useCut.getState();
      const plan = livePlan(st);
      if (!plan) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      void st.planAction(plan.id, "stop");
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  useLayoutEffect(() => {
    if (!crew.size) return;
    let raf = 0;
    const frame = () => {
      raf = requestAnimationFrame(frame);
      const el = root.current;
      if (!el) return;
      const now = performance.now();
      const live = [...crew.values()];
      if (live.some((c) => !c.origin)) reveal(live.flatMap((c) => (c.target && c.landed === undefined ? [c.target] : [])));
      const items = live.map((c) => {
        const to = place(c.target, c.landed !== undefined) ?? { x: window.innerWidth / 2, y: window.innerHeight * 0.7 };
        c.origin ??= originOf(c, to);
        // 已经写入就直接到位，不管动画走到哪
        const k = c.travelMs <= 0 || (c.landed !== undefined && now >= c.landed) ? 1 : Math.min(1, (now - c.born) / c.travelMs);
        const e = ease(k);
        const node = el.querySelector<HTMLElement>(`[data-crew="${CSS.escape(c.key)}"]`);
        const label = node?.querySelector<HTMLElement>(".crew-label");
        return { c, node, label, k, to, x: c.origin.x + (to.x - c.origin.x) * e, y: c.origin.y + (to.y - c.origin.y) * e, w: label?.offsetWidth ?? 0, h: label?.offsetHeight ?? 0, dx: w * 0.7, dy: h * 0.9 };
      });
      // 先读完尺寸再统一写入，避免反复触发布局
      const labels = placeLabels(items, window.innerWidth, window.innerHeight);
      items.forEach((it, i) => {
        if (!it.node) return;
        it.node.style.transform = `translate(${it.x}px, ${it.y}px)`;
        it.node.style.opacity = String(it.c.travelMs ? fadeIn(it.k) : 1);
        if (it.label) it.label.style.transform = `translate(${labels[i].x - it.x}px, ${labels[i].y - it.y}px)`;
        const since = it.c.landed === undefined ? -1 : now - it.c.landed;
        const box = el.querySelector<HTMLElement>(`[data-crew-box="${CSS.escape(it.c.key)}"]`);
        const ring = el.querySelector<HTMLElement>(`[data-crew-ring="${CSS.escape(it.c.key)}"]`);
        if (box) {
          const b = it.to.box;
          box.style.display = b && since >= 0 && since < BOX_MS ? "" : "none";
          if (b) Object.assign(box.style, { left: `${b.x}px`, top: `${b.y}px`, width: `${b.w}px`, height: `${b.h}px` });
        }
        if (ring) {
          ring.style.display = since >= 0 && since < RING_MS ? "" : "none";
          Object.assign(ring.style, { left: `${it.to.x}px`, top: `${it.to.y}px` });
        }
      });
    };
    frame();
    return () => cancelAnimationFrame(raf);
  });

  if (!project) return null;
  if (!cursors.length) return <FollowPill />;
  return <><FollowPill />{createPortal(
    <div className="crew" ref={root} aria-hidden data-cursor-style={style}>
      {cursors.map((c) => {
        const media = c.from ? project.media.find((m) => m.id === c.from) : undefined;
        const color = { "--c": roleColor(c.role) } as React.CSSProperties;
        const landed = c.landed !== undefined;
        return (
          <div key={c.key} style={color}>
            {landed && <i className="crew-box" data-crew-box={c.key} style={{ display: "none" }} />}
            {landed && <i className="crew-ring" data-crew-ring={c.key} style={{ display: "none" }} />}
            <div className="crew-cursor" data-crew={c.key} data-role={c.role} data-phase={landed ? "land" : "travel"} style={{ opacity: 0 }}>
              {media && !landed && (
                <span className="crew-thumb">
                  {media.kind === "audio" ? <AudioLines /> : <img src={thumbUrl(project.id, media.id, 0, 160)} alt="" />}
                </span>
              )}
              <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} style={cross ? { left: -w / 2, top: -h / 2 } : undefined}>{SHAPES[style]}</svg>
              <span className="crew-label">{c.roleName}{count[c.role] > 1 ? c.ordinal : ""} · {c.verb}</span>
            </div>
          </div>
        );
      })}
    </div>,
    document.body,
  )}</>;
}
