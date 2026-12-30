import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { AudioLines, Captions, Film, LocateFixed, type LucideIcon, Palette, Scissors, Type } from "lucide-react";
import { ExportIcon } from "@/fx/icons";
import { thumbUrl } from "@/lib/api";
import { findClip, livePlan, useCut } from "@/lib/store";
import { US } from "@/lib/util";
import { arc, BOX_MS, CURSOR_SIZE, ease, fadeIn, LEAVE_MS, placeLabels, RING_MS, roleColor, TRAIL_MS, TRAIL_POINTS, type Box, type CursorStyle } from "./motion";
import { afterZoom, clearCrew, crew, follow, lastTarget, resumeFollow, snapshot, subscribe, timeline, type CrewTarget, type Cursor } from "./state";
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
    afterZoom.scroll = Math.max(0, tl.pad + ((left - tl.pad) * zoom) / st.pxPerSec - el.clientWidth / 8);
    st.setZoom(zoom, true);
    if (useCut.getState().pxPerSec === st.pxPerSec) afterZoom.scroll = undefined; // 没缩成
  } else if (lostX) {
    el.scrollLeft = Math.max(0, (fits ? left : xs[0]) - el.clientWidth / 8);
  }
  const row = rows[0];
  if (row && !rows.some(inY)) el.scrollTop = Math.max(0, row.y - tl.ruler - 8);
}

const ROLE_ICONS: Record<string, LucideIcon> = { media: Film, edit: Scissors, sound: AudioLines, color: Palette, title: Type, caption: Captions, deliver: ExportIcon };

// 圆角箭头：工种色为主体，白色细边在深色、浅色画面上都看得清；左上的高光给一点厚度
const SHAPES: Record<CursorStyle, React.ReactNode> = {
  arrow: <>
    <path d="M2.9 1.5 16.8 11.6c1.2.9.7 2.8-.8 2.9l-5.2.5a2 2 0 0 0-1.4.8l-3.2 4.3c-.9 1.2-2.8.7-3-.8L1 3C.8 1.6 1.9.8 2.9 1.5Z" fill="currentColor" stroke="#fff" strokeWidth="1.5" strokeLinejoin="round" />
    <path d="M3.4 4 11.8 10.2" fill="none" stroke="#fff" strokeOpacity=".45" strokeWidth="1.3" strokeLinecap="round" />
  </>,
  compact: <path d="M2 1.3 10.4 7.4c.8.6.5 1.8-.5 1.9l-3 .3a1.4 1.4 0 0 0-1 .6l-1.7 2.4c-.6.8-1.8.5-2-.5L.9 2.2C.8 1.2 1.4.9 2 1.3Z" fill="currentColor" stroke="#fff" strokeWidth="1.1" strokeLinejoin="round" />,
  crosshair: <>
    <circle cx="9.5" cy="9.5" r="6" fill="none" stroke="#fff" strokeOpacity=".9" strokeWidth="3" />
    <circle cx="9.5" cy="9.5" r="6" fill="none" stroke="currentColor" strokeWidth="1.8" />
    <path d="M9.5.8v3M9.5 15.2v3M.8 9.5h3M15.2 9.5h3" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
    <circle cx="9.5" cy="9.5" r="1.7" fill="currentColor" />
  </>,
};

/**
 * 拖尾：光标刚走过的路，画成头粗尾细、渐渐透明的一缕光。按时间算位置，不靠逐帧累积，掉帧时也是顺的；
 * 光标慢下来尾巴自然收短，停下就没有了。
 */
function drawTrails(canvas: HTMLCanvasElement | null, items: { c: Cursor; at: (t: number) => { x: number; y: number } }[], now: number, style: CursorStyle) {
  const ctx = canvas?.getContext("2d");
  if (!canvas || !ctx) return;
  const [ox, oy] = style === "crosshair" ? [0, 0] : style === "compact" ? [3, 4] : [5, 6];
  const dpr = window.devicePixelRatio || 1, w = Math.round(window.innerWidth * dpr), h = Math.round(window.innerHeight * dpr);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  for (const { c, at } of items) {
    if (c.travelMs <= 0) continue; // 减少动态效果
    const pts = Array.from({ length: TRAIL_POINTS }, (_, i) => at(now - (TRAIL_MS * i) / (TRAIL_POINTS - 1)));
    const head = pts[0], tail = pts[pts.length - 1], reach = Math.hypot(head.x - tail.x, head.y - tail.y);
    if (reach < 3) continue;
    const color = roleColor(c.role), tint = (a: number) => color.replace(")", ` / ${Math.round(a)}%)`);
    const strength = Math.min(1, reach / 90);
    // 两层柔光加一道亮芯；箭尖往里收一点，尾巴从箭身里长出来
    for (const [width, alpha] of [[22, 14], [11, 34], [4.5, 95]] as const) {
      const left: { x: number; y: number }[] = [], right: typeof left = [];
      pts.forEach((p, i) => {
        const a = pts[Math.max(0, i - 1)], b = pts[Math.min(pts.length - 1, i + 1)];
        const dx = b.x - a.x, dy = b.y - a.y, len = Math.hypot(dx, dy);
        if (len < 0.01) return;
        const r = (width / 2) * (1 - i / (pts.length - 1)) ** 1.25 * Math.min(1, 0.2 + i * 0.27) * (0.35 + 0.65 * strength);
        left.push({ x: p.x + ox - (dy / len) * r, y: p.y + oy + (dx / len) * r });
        right.push({ x: p.x + ox + (dy / len) * r, y: p.y + oy - (dx / len) * r });
      });
      if (left.length < 2) continue;
      const g = ctx.createLinearGradient(head.x + ox, head.y + oy, tail.x + ox, tail.y + oy);
      g.addColorStop(0, tint(alpha * strength));
      g.addColorStop(0.5, tint(alpha * strength * 0.55));
      g.addColorStop(1, tint(0));
      ctx.fillStyle = g;
      ctx.beginPath();
      left.forEach((p, i) => (i ? ctx.lineTo(p.x, p.y) : ctx.moveTo(p.x, p.y)));
      ctx.arc(tail.x + ox, tail.y + oy, 0.01, 0, 6.3);
      right.reverse().forEach((p) => ctx.lineTo(p.x, p.y));
      ctx.closePath();
      ctx.fill();
    }
  }
}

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
  const pill = useRef<HTMLButtonElement>(null);
  const shown = held && !off && !!timeline.current;
  // 移动版块、拖分界线时跟着时间线走
  useLayoutEffect(() => {
    if (!shown) return;
    let raf = 0;
    const put = () => {
      raf = requestAnimationFrame(put);
      const view = timeline.current?.canvas.getBoundingClientRect();
      if (view && pill.current) Object.assign(pill.current.style, { left: `${view.left + view.width / 2}px`, top: `${view.bottom - 44}px` });
    };
    put();
    return () => cancelAnimationFrame(raf);
  }, [shown]);
  if (!shown) return null;
  return createPortal(
    <button type="button" ref={pill} className="crew-follow"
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
  const canvas = useRef<HTMLCanvasElement>(null);
  const cursors = [...crew.values()];
  const count: Record<string, number> = {};
  for (const c of cursors) count[c.role] = (count[c.role] || 0) + 1;
  const [w, h] = CURSOR_SIZE[style];
  const cross = style === "crosshair";

  useEffect(() => () => clearCrew(), [project?.id]);

  // 执行中按 Esc 停止。对话框或弹出菜单开着时让 Esc 先关它们；拼音选字时不算
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || document.querySelector(".modal-mask, .hh-layer, .pane-drag, .player.big, .hh-pop, .hh-menu, .menu, .skill-pop, .cadd-pop, .avm-pop")) return;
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
      if (live.some((c) => !c.origin && !c.preview)) reveal(live.flatMap((c) => (!c.preview && c.target && c.landed === undefined ? [c.target] : [])));
      const items = live.map((c) => {
        const to = place(c.target, c.landed !== undefined) ?? { x: window.innerWidth / 2, y: window.innerHeight * 0.7 };
        c.origin ??= originOf(c, to);
        // 已经写入就直接到位，不管动画走到哪
        const k = c.travelMs <= 0 || (c.landed !== undefined && now >= c.landed) ? 1 : Math.min(1, (now - c.born) / c.travelMs);
        const side = c.ordinal % 2 ? 1 : -1, origin = c.origin;
        const at = (t: number) => arc(origin, to, c.landed !== undefined && t >= c.landed ? 1 : ease(Math.min(1, Math.max(0, (t - c.born) / c.travelMs))), side);
        const pos = arc(origin, to, ease(k), side);
        if (c.preview) c.position = pos;
        const node = el.querySelector<HTMLElement>(`[data-crew="${CSS.escape(c.key)}"]`);
        const label = node?.querySelector<HTMLElement>(".crew-label");
        return { c, node, label, k, to, at, x: pos.x, y: pos.y, w: label?.offsetWidth ?? 0, h: label?.offsetHeight ?? 0, dx: w * 0.7, dy: h * 0.9 };
      });
      // 先读完尺寸再统一写入，避免反复触发布局
      const labels = placeLabels(items, window.innerWidth, window.innerHeight);
      drawTrails(canvas.current, items, now, style);
      items.forEach((it, i) => {
        if (!it.node) return;
        it.node.style.transform = `translate(${it.x}px, ${it.y}px)`;
        it.node.style.opacity = String((it.c.travelMs ? fadeIn(it.k) : 1) * (it.c.leaves ? Math.min(1, Math.max(0, (it.c.leaves - now) / LEAVE_MS)) : 1));
        const carry = el.querySelector<HTMLElement>(`[data-crew-carry="${CSS.escape(it.c.key)}"]`);
        if (carry) Object.assign(carry.style, { transform: it.node.style.transform, opacity: it.node.style.opacity });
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
      <canvas ref={canvas} className="crew-trail" />
      {cursors.map((c) => {
        const media = c.from ? project.media.find((m) => m.id === c.from) : undefined;
        const color = { "--c": roleColor(c.role) } as React.CSSProperties;
        const landed = c.landed !== undefined;
        const Icon = ROLE_ICONS[c.role] ?? Scissors;
        return (
          <div key={c.key} style={color}>
            {landed && <i className="crew-box" data-crew-box={c.key} style={{ display: "none" }} />}
            {landed && <i className="crew-ring" data-crew-ring={c.key} style={{ display: "none" }} />}
            {media && !landed && !c.preview && ( // 单独一层，垫在所有光标下面，不挡别人
              <span className="crew-carry" data-crew-carry={c.key} style={{ opacity: 0 }}>
                <span className="crew-thumb">{media.kind === "audio" ? <AudioLines /> : <img src={thumbUrl(project.id, media.id, 0, 160)} alt="" />}</span>
              </span>
            )}
            <div className="crew-cursor" data-crew={c.key} data-role={c.role} data-phase={c.preview ? "preview" : landed ? "land" : "travel"} style={{ opacity: 0 }}>
              <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} style={cross ? { left: -w / 2, top: -h / 2 } : undefined}>{SHAPES[style]}</svg>
              <span className="crew-label"><Icon aria-hidden /><b>{c.roleName}{count[c.role] > 1 ? c.ordinal : ""}</b> {c.verb}</span>
            </div>
          </div>
        );
      })}
    </div>,
    document.body,
  )}</>;
}
