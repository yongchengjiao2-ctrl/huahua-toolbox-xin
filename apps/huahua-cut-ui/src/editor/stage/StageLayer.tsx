// 盖在播放器画布上的操作层：点选、拖动、缩放、旋转、双击改字。和画布同一个格子、同样大小，不影响播放器排版。
// 别的画面工具（例如蒙版）作为 children 放进来，会叠在选框上面；坐标换算用 geometry.ts，临时改动和提交用 live.ts。
import { RotateCw } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { flushLater, later } from "@/lib/later";
import { type KeyId, wheelHeld } from "@/lib/keys";
import { findClip, livePlan, shownProject, useCut } from "@/lib/store";
import type { Clip, Project } from "@/lib/types";
import { transitionAt } from "../joins";
import { keyAction } from "../Shortcuts";
import { useMaskEdit } from "../mask/edit";
import { tidyAngle } from "../props/Picture";
import { commitEdit, editPicture, type PicValues, targetsOf, valueAt } from "./edit";
import { bounds, type Box, clipBox, type Hit, hitsAt, inside, isText, onStage, shownAt } from "./geometry";
import { InlineText } from "./InlineText";
import { liveClip, setEditing, setLive, useLive, withLive } from "./live";
import "./stage.css";

export const PREVIEW_BIG = "cut-preview-big";
const SNAP = 6; // 离对齐线多少像素时吸住
const SNAP_TEXT = 10; // 文字对左右中线吸得紧一点：字幕默认就该在中间
const CLICK = 4; // 移动不到这么多像素算点击

/** 正在画面上拖动或改字：Esc 先归它用 */
let dragging = false;
export const stageBusy = () => dragging || !!useLive.getState().editing;

type State = ReturnType<typeof useCut.getState>;
/** 正在执行计划：不选、不拖，也不挡住画面 */
const locked = (s: State) => !!livePlan(s) || shownProject(s) !== s.project;
const now = () => {
  const s = useCut.getState(), p = withLive(s.project!);
  return { s, p, t: shownAt(p, s.playheadUs) };
};
const visible = (c: Clip, t: number) => t >= c.startUs && t < c.startUs + c.durationUs;
const byKey: Partial<Record<KeyId, [number, number]>> = {
  "stage.left": [-1, 0], "stage.right": [1, 0], "stage.up": [0, 1], "stage.down": [0, -1],
  "stage.left.far": [-10, 0], "stage.right.far": [10, 0], "stage.up.far": [0, 10], "stage.down.far": [0, -10],
};
type Point = Pick<PointerEvent, "clientX" | "clientY" | "pointerId">;
const r4 = (v: number) => +v.toFixed(4);

export function StageLayer({ w, h, onBig, children }: { w: number; h: number; onBig: () => void; children?: ReactNode }) {
  const root = useRef<HTMLDivElement>(null), frames = useRef<HTMLDivElement>(null), spills = useRef<HTMLDivElement>(null), tip = useRef<HTMLDivElement>(null);
  const note = useRef<HTMLDivElement>(null);
  const vline = useRef<HTMLDivElement>(null), hline = useRef<HTMLDivElement>(null);
  const size = useRef({ w, h });
  size.current = { w, h };
  const selection = useCut((s) => s.selection), idle = useCut((s) => !locked(s)), editing = useLive((s) => s.editing);
  // 正在画面上调蒙版：选框和手柄都让给蒙版的
  const masked = useCut((s) => selection.length === 1 && !!findClip(s.project, selection[0])?.clip.mask), masking = useMaskEdit((s) => s.handles && s.clipId === selection[0]) && masked;
  const shown = selection.slice(0, 200);
  const cycle = useRef(0), last = useRef({ at: 0, x: 0, y: 0 });

  // 选框直接写样式：播放、拖动时每帧都动，不走 React
  useEffect(() => {
    let raf = 0, seen: { p?: Project; t?: number; sel?: string[]; W?: number } = {};
    const draw = () => {
      raf = requestAnimationFrame(draw);
      const list = frames.current;
      if (!list || !useCut.getState().project) return;
      const { s, p, t } = now(), { w: W, h: H } = size.current;
      if (seen.p !== p || seen.t !== t || seen.sel !== s.selection || seen.W !== W) { // 改了却看不出变化时说明原因
        seen = { p, t, sel: s.selection, W };
        const why = locked(s) || s.playing ? "" : unseen(p, s.selection, t, W, H), el = note.current!;
        el.hidden = !why;
        el.dataset.why = why;
        el.firstChild!.textContent = why === "out" ? "这一段移到画布外面了，看不到" : why === "trans" ? "正在转场，画面大多还是上一段" : "被上面的画面盖住了，看不到变化";
        const act = el.lastChild as HTMLElement;
        act.hidden = why === "under" || (why === "out" && !!findClip(p, s.selection[0])?.track.locked);
        act.textContent = why === "out" ? "移回中间" : "看这一段";
      }
      for (const [i, el] of ([...list.children] as HTMLElement[]).entries()) {
        const spill = spills.current!.children[i] as HTMLElement;
        const hit = findClip(p, el.dataset.clip!), on = hit && onStage(hit.clip) && !hit.track.hidden && visible(hit.clip, t) && !locked(s) && useLive.getState().editing !== hit.clip.id;
        el.hidden = spill.hidden = !on;
        if (!on) continue;
        const b = clipBox(hit.clip, t, W, H, p);
        for (const { style } of [el, spill]) {
          style.width = `${b.w}px`;
          style.height = `${b.h}px`;
          style.transform = `translate(${b.cx - b.w / 2}px, ${b.cy - b.h / 2}px) rotate(${b.rot}deg)`;
        }
        el.classList.toggle("is-still", s.playing || !!hit.track.locked);
        // 手柄：四角各一个，旋转柄放下面，看不到就放上面。框比看得见的地方大时，沿原方向往中间收，总能拖到
        const box = root.current!.parentElement!, a = (b.rot * Math.PI) / 180, L = root.current!.offsetLeft, T = root.current!.offsetTop;
        const fits = (u: number, v: number) => { const x = b.cx + u * Math.cos(a) - v * Math.sin(a) + L, y = b.cy + u * Math.sin(a) + v * Math.cos(a) + T; return x >= 6 && y >= 6 && x <= box.clientWidth - 6 && y <= box.clientHeight - 6; };
        const hw = Math.max(b.w, 22) / 2, hh = Math.max(b.h, 22) / 2; // 框太小时往外挪，不叠在一起
        for (const h of el.children as HTMLCollectionOf<HTMLElement>) {
          const k = h.dataset.handle!, spin = k === "rotate";
          let u = spin ? 0 : k.endsWith("w") ? -hw : hw, v = spin ? hh + 21 : k.startsWith("n") ? -hh : hh;
          if (spin && !fits(u, v + 10)) v = fits(0, -v - 10) ? -v : hh - 24;
          for (let i = 0; i < 200 && !fits(u, spin ? v + 10 : v); i++) { u *= 0.985; v *= 0.985; }
          h.style.left = `${b.w / 2 + u}px`;
          h.style.top = `${b.h / 2 + v}px`;
        }
      }
    };
    raf = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(raf);
  }, []);

  const at = (e: { clientX: number; clientY: number }) => {
    const r = root.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };
  const lines = (x?: number, y?: number) => {
    vline.current!.hidden = x === undefined;
    hline.current!.hidden = y === undefined;
    if (x !== undefined) vline.current!.style.left = `${x}px`;
    if (y !== undefined) hline.current!.style.top = `${y}px`;
  };
  const say = (text = "", x = 0, y = 0) => {
    const el = tip.current!;
    el.hidden = !text;
    el.textContent = text;
    el.style.transform = `translate(${Math.max(30, Math.min(size.current.w - 30, x))}px, ${Math.max(0, y)}px) translate(-50%, 0)`;
  };

  const quiet = useRef(0);
  const hint = (text: string, x: number, y: number) => { say(text, x, y); clearTimeout(quiet.current); quiet.current = window.setTimeout(() => say(), 900); };

  /** 一次拖动。move 返回新的数值；松手提交一次，Esc 或系统打断就还原 */
  const gesture = (e: Point, clip: Clip, label: string, move: (x: number, y: number, ev: PointerEvent, box: Box) => { values: PicValues; text: string }, click?: () => void) => {
    const { p, t } = now(), W = size.current.w, H = size.current.h, fps = p.fps || 30, main = findClip(p, clip.id)!.clip, box = clipBox(main, t, W, H, p);
    const start = { x: e.clientX, y: e.clientY }, onto = targetsOf(p, main), more = onto.length > 1 ? ` · 同轨道 ${onto.length} 条` : "";
    let moved = false, values: PicValues | undefined;
    const go = (ev: PointerEvent) => {
      if (ev.pointerId !== e.pointerId) return;
      if (!moved && Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < CLICK) return;
      moved = dragging = true;
      const r = move(ev.clientX - start.x, ev.clientY - start.y, ev, box);
      values = r.values;
      setLive(editPicture(main, onto, values, t, fps).patches);
      const b = bounds(clipBox(findClip(now().p, clip.id)?.clip || main, t, W, H, p));
      say(r.text + more, (b.l + b.r) / 2, b.t - 30);
    };
    const stop = (keep: boolean) => {
      dragging = false;
      lines();
      say();
      window.removeEventListener("pointermove", go);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("blur", cancel);
      window.removeEventListener("keydown", esc, true);
      if (!moved) return keep && click?.();
      if (keep && values) void commitEdit(editPicture(main, onto, values, t, fps), label);
      else setLive();
    };
    const up = (ev: PointerEvent) => { if (ev.pointerId === e.pointerId) stop(true); };
    const cancel = () => stop(false);
    const esc = (k: KeyboardEvent) => { if (k.key === "Escape" && moved) { k.preventDefault(); k.stopImmediatePropagation(); stop(false); } };
    window.addEventListener("pointermove", go);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("blur", cancel);
    window.addEventListener("keydown", esc, true);
  };

  const drag = (e: Point, clip: Clip, click?: () => void) => {
    const { p, t } = now(), c = findClip(p, clip.id)!.clip, x0 = valueAt(c, "x", t), y0 = valueAt(c, "y", t);
    gesture(e, c, "移动位置", (dx, dy, ev, box) => {
      const { w: W, h: H } = size.current, b = bounds(box);
      if (ev.shiftKey) { if (Math.abs(dx) > Math.abs(dy)) dy = 0; else dx = 0; } // 按住 Shift 只走直线
      // 对齐线：锚点对画面中心，四边对画面边缘；按住 Ctrl 不吸
      const snap = (d: number, mid: number, lo: number, hi: number, len: number, pull = SNAP): [number, number | undefined] => {
        if (ev.ctrlKey || ev.metaKey) return [d, undefined];
        if (Math.abs(len / 2 - (mid + d)) < pull) return [len / 2 - mid, len / 2]; // 先认中线
        let best: [number, number | undefined] = [d, undefined], near = SNAP;
        for (const [now, line] of [[lo, 0], [hi, len]]) {
          const off = line - (now + d);
          if (Math.abs(off) < near) { near = Math.abs(off); best = [d + off, line]; }
        }
        return best;
      };
      const [sx, lx] = snap(dx, box.ax, b.l, b.r, W, isText(c) ? SNAP_TEXT : SNAP), [sy, ly] = snap(dy, box.ay, b.t, b.b, H);
      lines(lx, ly);
      const x = r4(x0 + sx / (W / 2)), y = r4(y0 - sy / (H / 2));
      return { values: { ...(sx && { x }), ...(sy && { y }) }, text: `${lx === W / 2 ? "左右居中" : `X ${Math.round(x * 100)}`}  Y ${Math.round(y * 100)}` };
    }, click);
  };

  const scale = (e: React.PointerEvent, clip: Clip) => {
    e.stopPropagation();
    if (e.button) return;
    void flushLater();
    const { p, t } = now(), c = findClip(p, clip.id)!.clip, s0 = valueAt(c, "scale", t) || 0.05, from = at(e);
    gesture(e, c, "缩放", (dx, dy, _ev, box) => {
      const vx = from.x - box.ax, vy = from.y - box.ay, d = Math.hypot(vx, vy) || 1;
      // 沿着「锚点 → 手柄」方向算倍数，拖过头也不会翻过来
      const k = Math.max(0.02, ((vx + dx) * vx + (vy + dy) * vy) / (d * d)), v = Math.max(0.05, Math.min(4, s0 * k));
      const value = Math.abs(v - 1) * d < 4 ? 1 : +v.toFixed(3);
      return { values: { scale: value }, text: `画面 ${Math.round(value * 100)}%` };
    });
  };

  const rotate = (e: React.PointerEvent, clip: Clip) => {
    e.stopPropagation();
    if (e.button) return;
    void flushLater();
    const { p, t } = now(), c = findClip(p, clip.id)!.clip, r0 = valueAt(c, "rotation", t), from = at(e);
    let last = 0, sum = 0;
    gesture(e, c, "旋转", (dx, dy, ev, box) => {
      const a0 = Math.atan2(from.y - box.ay, from.x - box.ax), a = ((Math.atan2(from.y + dy - box.ay, from.x + dx - box.ax) - a0) * 180) / Math.PI;
      sum += ((((a - last + 180) % 360) + 360) % 360) - 180; // 累计转过的角度，跨过 180° 不跳
      last = a;
      let v = r0 + sum;
      const right = Math.round(v / 90) * 90;
      if (ev.shiftKey) v = Math.round(v / 15) * 15;
      else if (!ev.ctrlKey && !ev.metaKey && Math.abs(v - right) < 3) v = right;
      v = tidyAngle(c, Math.round(v * 10) / 10);
      return { values: { rotation: v }, text: `${Math.round(v * 10) / 10}°` };
    });
  };

  const down = (e: React.PointerEvent) => {
    if (e.button || !idle || !useCut.getState().project) return;
    e.preventDefault();
    clearTimeout(cycle.current);
    const single = e.timeStamp - last.current.at > 400 || Math.hypot(e.clientX - last.current.x, e.clientY - last.current.y) > CLICK;
    last.current = { at: e.timeStamp, x: e.clientX, y: e.clientY };
    void flushLater();
    (document.activeElement as HTMLElement | null)?.blur?.(); // 正在输入的数字、文字先写进去
    root.current!.focus({ preventScroll: true });
    if (useCut.getState().playing) useCut.getState().setPlaying(false);
    const { s, p, t } = now(), { x, y } = at(e), hits = hitsAt(p, t, x, y, size.current.w, size.current.h), sel = s.selection;
    // 锁着的拖不动，说明原因；没锁的下层照常点得到
    const chosen = picked(), shut = chosen?.track.locked ? inside(clipBox(chosen.clip, t, size.current.w, size.current.h, p), x, y) : !hits.length && hitsAt(p, t, x, y, size.current.w, size.current.h, true).length > 0;
    if (shut) { hint("轨道已锁定，解锁后才能改", x, y - 30); if (chosen?.track.locked && !hits.length) return; }
    if (!hits.length) { if (sel.length) s.select([]); return; }
    if (e.shiftKey || e.ctrlKey || e.metaKey) {
      const id = hits[0].clip.id;
      return s.select(sel.includes(id) ? sel.filter((i) => i !== id) : [...sel, id]);
    }
    const cur = sel.length === 1 ? hits.findIndex((q) => q.clip.id === sel[0]) : -1;
    if (cur < 0) { s.select([hits[0].clip.id]); return drag(e, hits[0].clip); }
    // 已经选中：拖的是它，没拖动就换成下面一层。选着整幅画面去拖上面的字，拖的是字
    const text = isText(hits[0].clip) && !isText(hits[cur].clip), target = text ? hits[0] : hits[cur], next = hits[(cur + 1) % hits.length];
    const words = hits.some((q) => isText(q.clip));
    drag(e, target.clip, () => {
      if (!single || next === hits[cur]) return;
      const go = () => useCut.getState().select([next.clip.id]);
      if (words) cycle.current = window.setTimeout(go, 260); else go(); // 可能是双击改字的第一下，等一等
    });
    if (text) dragSelect(e, target);
  };
  /** 真的拖动起来以后，才把选中换成被拖的那个 */
  const dragSelect = (e: React.PointerEvent, hit: Hit) => {
    const go = (ev: PointerEvent) => { if (Math.hypot(ev.clientX - e.clientX, ev.clientY - e.clientY) >= CLICK) { useCut.getState().select([hit.clip.id]); off(); } };
    const off = () => { window.removeEventListener("pointermove", go); window.removeEventListener("pointerup", off); };
    window.addEventListener("pointermove", go);
    window.addEventListener("pointerup", off);
  };

  const twice = (e: React.MouseEvent) => {
    if (!idle) return onBig();
    clearTimeout(cycle.current);
    const { s, p, t } = now(), { x, y } = at(e), hits = hitsAt(p, t, x, y, size.current.w, size.current.h), text = hits.find((q) => isText(q.clip));
    if (!hits.length) return onBig();
    if (!text) return;
    s.setPlaying(false);
    s.select([text.clip.id]);
    setEditing(text.clip.id);
  };

  /** 鼠标样子：文字可点、选中的能拖 */
  const hover = (e: React.PointerEvent) => {
    if (e.buttons || !idle || !useCut.getState().project || (e.target as HTMLElement).closest(".sbox, .mask-overlay")) return;
    const { s, p, t } = now(), { x, y } = at(e), hits = hitsAt(p, t, x, y, size.current.w, size.current.h), top = hits[0];
    root.current!.style.cursor = !top ? "" : s.selection.length === 1 && hits.some((q) => q.clip.id === s.selection[0]) && !(isText(top.clip) && top.clip.id !== s.selection[0]) ? "move" : "pointer";
  };

  const nudge = (e: React.KeyboardEvent) => {
    if (e.target !== root.current) return;
    const by = byKey[keyAction(e.nativeEvent, "stage")!], { s, p, t } = now(), hit = s.selection.length === 1 ? findClip(p, s.selection[0]) : undefined;
    if (!by || !idle || !hit || !onStage(hit.clip) || !visible(hit.clip, t)) return;
    e.preventDefault();
    e.stopPropagation();
    if (hit.track.locked) return;
    if (s.playing) s.setPlaying(false);
    void flushLater(nudgeKey);
    const c = hit.clip, onto = targetsOf(p, c); // p 已经带着前几下的改动，接着往下加
    const v: PicValues = { ...(by[0] && { x: +(valueAt(c, "x", t) + by[0] / (p.width / 2)).toFixed(6) }), ...(by[1] && { y: +(valueAt(c, "y", t) + by[1] / (p.height / 2)).toFixed(6) }) };
    // 先横后竖连着按时，两个方向都要留住
    pending.current = pending.current?.id === c.id && pending.current.t === t ? { id: c.id, t, v: { ...pending.current.v, ...v } } : { id: c.id, t, v };
    const edit = editPicture(findClip(s.project, c.id)!.clip, onto, pending.current.v, t, p.fps || 30);
    setLive(edit.patches);
    later(nudgeKey, () => { pending.current = undefined; return commitEdit(edit, "微调位置"); });
  };
  const pending = useRef<{ id: string; t: number; v: PicValues }>(undefined);

  /** 选着的那一个，正好露在画面上、没锁，才能拖和缩放 */
  const picked = () => {
    const { s, p, t } = now(), hit = s.selection.length === 1 ? findClip(p, s.selection[0]) : undefined;
    return hit && onStage(hit.clip) && !hit.track.hidden && visible(hit.clip, t) ? hit : undefined;
  };

  // Ctrl+滚轮：放大缩小选着的画面；没选就选中鼠标指着的最上层。停手后提交一次，一步撤销
  const zoom = useRef<{ id: string; t: number; raw: number }>(undefined);
  const wheel = (e: WheelEvent) => {
    const { s, p, t } = now();
    if (!(e.ctrlKey || e.metaKey || wheelHeld(e, s.settings.shortcuts))) return;
    e.preventDefault(); // 不让整个界面跟着缩放
    const by = (e.deltaY || e.deltaX) * (e.deltaMode === 1 ? 33 : e.deltaMode === 2 ? 100 : 1);
    if (!by || dragging || useLive.getState().editing || locked(s)) return;
    const { x, y } = at(e), { w: W, h: H } = size.current, hit = picked() || hitsAt(p, t, x, y, W, H)[0];
    if (!hit) { if (hitsAt(p, t, x, y, W, H, true).length) hint("轨道已锁定，解锁后才能改", x, y - 30); return; }
    if (s.playing) s.setPlaying(false);
    if (s.selection.length !== 1 || s.selection[0] !== hit.clip.id) s.select([hit.clip.id]);
    const c = hit.clip, b = bounds(clipBox(c, t, W, H, p)), tell = (text: string) => hint(text, (b.l + b.r) / 2, b.t - 30);
    if (hit.track.locked) return tell("轨道已锁定，解锁后才能改");
    void flushLater(zoomKey);
    // 记住没取整的数值：触控板一次只滚一点点，经过 100% 时也不会卡住
    const from = zoom.current?.id === c.id && zoom.current.t === t ? zoom.current.raw : valueAt(c, "scale", t) || 0.05;
    const raw = Math.max(0.05, Math.min(4, from * Math.exp(-Math.max(-300, Math.min(300, by)) * 0.0005))), v = Math.abs(raw - 1) < 0.02 ? 1 : +raw.toFixed(3);
    zoom.current = { id: c.id, t, raw };
    const onto = targetsOf(s.project!, c), edit = editPicture(findClip(s.project, c.id)!.clip, onto, { scale: v }, t, p.fps || 30);
    setLive(edit.patches);
    tell(`画面 ${Math.round(v * 100)}%${onto.length > 1 ? ` · 同轨道 ${onto.length} 条` : ""}`);
    later(zoomKey, () => { zoom.current = undefined; return commitEdit(edit, "缩放"); });
  };

  // 画布外面的黑边：选着的画面伸到外面的部分照样能拖；别处点一下取消选中，双击放大
  const outside = useRef({ wheel, drag, picked, at });
  outside.current = { wheel, drag, picked, at };
  useEffect(() => {
    const box = root.current!.parentElement!;
    const grab = (e: MouseEvent) => {
      const { picked, at } = outside.current, hit = !locked(useCut.getState()) && picked(), { x, y } = at(e);
      if (!hit || hit.track.locked) return undefined;
      const { p, t } = now();
      return inside(clipBox(hit.clip, t, size.current.w, size.current.h, p), x, y) ? hit.clip : undefined;
    };
    const out = (e: PointerEvent) => {
      if (e.target !== box || e.button !== 0 || locked(useCut.getState())) return;
      void flushLater();
      (document.activeElement as HTMLElement | null)?.blur?.();
      const clip = grab(e);
      if (!clip) return useCut.getState().select([]);
      e.preventDefault();
      root.current!.focus({ preventScroll: true });
      if (useCut.getState().playing) useCut.getState().setPlaying(false);
      outside.current.drag(e, clip);
    };
    const over = (e: PointerEvent) => { if (!e.buttons) box.style.cursor = e.target === box && grab(e) ? "move" : ""; };
    const big = (e: MouseEvent) => { if (e.target === box && !grab(e)) onBig(); };
    const turn = (e: WheelEvent) => outside.current.wheel(e);
    box.addEventListener("pointerdown", out);
    box.addEventListener("pointermove", over);
    box.addEventListener("dblclick", big);
    box.addEventListener("wheel", turn, { passive: false });
    // 播放控制条上也不让 Ctrl+滚轮、触控板捏合缩放整个界面
    const panel = box.parentElement!, still = (e: WheelEvent) => { if (e.ctrlKey || e.metaKey) e.preventDefault(); };
    panel.addEventListener("wheel", still, { passive: false });
    return () => {
      box.removeEventListener("pointerdown", out);
      box.removeEventListener("pointermove", over);
      box.removeEventListener("dblclick", big);
      box.removeEventListener("wheel", turn);
      panel.removeEventListener("wheel", still);
    };
  }, [onBig]);
  useEffect(() => () => { setEditing(); setLive(); }, []);

  const p = useCut.getState().project, edited = editing ? findClip(p, editing)?.clip : undefined;
  return (
    <div ref={root} className={`stage-layer${idle ? "" : " is-off"}`} style={{ width: w, height: h }} tabIndex={-1} role="application" aria-label="画面：点选、拖动、双击文字改字"
      onPointerDown={down} onPointerMove={hover} onDoubleClick={twice} onKeyDown={nudge}>
      <div ref={spills}>{shown.map((id) => <div key={id} className="sbox-spill" hidden />)}</div>
      <div ref={frames}>
        {shown.map((id) => {
          const start = (f: (e: React.PointerEvent, c: Clip) => void) => (e: React.PointerEvent) => { const c = findClip(useCut.getState().project, id)?.clip; if (c) { root.current!.focus({ preventScroll: true }); f(e, liveClip(c)); } };
          return (
            <div key={id} className={`sbox${selection.length > 1 ? " is-many" : masking ? " is-masking" : ""}`} data-clip={id} hidden>
              {selection.length === 1 && !masking && <>
                {(["nw", "ne", "se", "sw"] as const).map((k) => <i key={k} className={`sbox__c ${k}`} data-handle={k} onPointerDown={start(scale)} />)}
                <span className="sbox__r" data-handle="rotate" title="拖动旋转，按住 Shift 每次 15°" onPointerDown={start(rotate)}><RotateCw /></span>
              </>}
            </div>
          );
        })}
      </div>
      <div ref={vline} className="sline v" hidden />
      <div ref={hline} className="sline h" hidden />
      <div ref={tip} className="stip" hidden />
      <div ref={note} className="stage-note" hidden onPointerDown={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}><span> </span><button type="button" onClick={() => {
        const { s, p, t } = now(), c = findClip(p, s.selection[0])?.clip, on = c?.host || c;
        if (on && note.current!.dataset.why === "out") return void commitEdit(editPicture(on, targetsOf(p, on), { x: 0, y: 0 }, t, p.fps || 30), "移回中间");
        if (on?.transitionIn) s.seek(Math.max(t, Math.min(on.startUs + on.durationUs - 1, on.startUs + on.transitionIn.durationUs)));
      }}>看这一段</button></div>
      {edited && <InlineText key={edited.id} clip={edited} w={w} h={h} />}
      {children}
    </div>
  );
}
const nudgeKey = {}, zoomKey = {};

/** 选着的那一段，此刻在画面上看不出来的原因：整个在画布外面，正在转场，或被上面的画面整个盖住 */
function unseen(p: Project, sel: string[], t: number, W: number, H: number): "" | "out" | "trans" | "under" {
  const hit = sel.length === 1 ? findClip(p, sel[0]) : undefined, c = hit && (hit.clip.kind === "transition" ? undefined : hit.clip.host || hit.clip);
  if (!c || !onStage(c) || hit!.track.hidden || !visible(c, t)) return "";
  const b = bounds(clipBox(c, t, W, H, p)), l = Math.max(0, b.l), r = Math.min(W, b.r), top = Math.max(0, b.t), bot = Math.min(H, b.b);
  if (r - l < 2 || bot - top < 2) return "out";
  if (isText(c)) return "";
  const k = transitionAt(c, t);
  if (k !== null && k < 0.6 && c.transitionIn!.kind !== "zoom") return "trans";
  const solid = (q: Clip) => !isText(q) && !q.blend && valueAt(q, "opacity", t) > 0.95 && transitionAt(q, t) === null;
  for (const u of [0.04, 0.35, 0.65, 0.96]) for (const v of [0.04, 0.35, 0.65, 0.96]) {
    const above = hitsAt(p, t, l + (r - l) * u, top + (bot - top) * v, W, H).concat(hitsAt(p, t, l + (r - l) * u, top + (bot - top) * v, W, H, true)).filter((q) => q.clip.id !== c.id && p.tracks.indexOf(q.track) < p.tracks.indexOf(hit!.track));
    if (!above.some((q) => solid(q.clip))) return "";
  }
  return "under";
}
