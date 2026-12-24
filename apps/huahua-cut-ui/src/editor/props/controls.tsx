// 属性栏的通用控件：滑条、数值框、色块、分节。
import { ChevronDown, ChevronUp } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { dropLater, flushLater, later } from "@/lib/later";
import { DB_MAX, DB_MIN, fmtDb, parseDb, toDb, toGain } from "../db";
import { setLive } from "../stage/live";
import "./props.css";

export const MIXED = "多个值";

/**
 * 一个可以连续调的值。拖动、连点、滚轮期间只更新显示和画面（onLive），停手才提交一次（onCommit）= 一步撤销。
 * mixed：选中的几条数值不同，这时改成和第一条一样也要提交。
 */
export function useAdjust<T>({ value, mixed, onLive, onCommit }: { value: T; mixed?: boolean; onLive?: (v: T) => void; onCommit: (v: T) => unknown }) {
  const [v, setV] = useState(value);
  const key = useRef({}).current;
  const props = useRef({ value, mixed, onLive, onCommit });
  props.current = { value, mixed, onLive, onCommit };
  const going = useRef<{ from: T; v: T; commit: (v: T) => unknown } | null>(null);
  useEffect(() => { if (!going.current) setV(value); }, [value]);
  const change = (x: T) => {
    if (!going.current) {
      flushLater(key);
      going.current = { from: props.current.value, v: x, commit: onCommit };
    }
    // 提交用改的那一刻的参数：之后播放头走开了，关键帧也落在原来的地方
    going.current.v = x;
    going.current.commit = props.current.onCommit;
    setV(x);
    props.current.onLive?.(x);
  };
  const end = () => {
    const g = going.current;
    if (!g) return;
    dropLater(key);
    going.current = null;
    if (g.v === g.from && !props.current.mixed) { if (props.current.onLive) setLive(); return; }
    return Promise.resolve(g.commit(g.v)).then((ok) => { if (ok === false && !going.current) setV(props.current.value); return ok; });
  };
  const endRef = useRef(end);
  endRef.current = end;
  useEffect(() => () => void endRef.current(), []);
  return {
    v, change, end,
    /** 马上提交 */
    set: (x: T) => { change(x); void end(); },
    /** 停手后提交 */
    nudge: (x: T) => { change(x); later(key, () => endRef.current()); },
    busy: () => !!going.current,
    now: () => (going.current ? going.current.v : props.current.value),
  };
}

/** 数值框：直接输入，右边上下小箭头（长按连续），方向键、滚轮（聚焦时），Shift 大步，双击复位 */
export function NumBox({ text, unit, label, title, mixed, disabled, parse, onSet, onStep, onReset, onEnd, mode = "decimal" }: {
  text: string; unit?: string; label: string; title?: string; mixed?: boolean; disabled?: boolean; mode?: "decimal" | "text";
  /** 认不出时返回 undefined，不改 */ parse: (s: string) => number | undefined;
  onSet: (v: number) => void; onStep: (dir: 1 | -1, big: boolean) => void; onReset: () => void; onEnd: () => void;
}) {
  const [edit, setEdit] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const shown = mixed ? "" : text;
  const done = () => {
    setEdit(null);
    const x = edit === null || edit === shown ? undefined : parse(edit); // 没改过的数字不写回，免得四舍五入改动原值
    if (x === undefined) onEnd(); else onSet(x);
  };
  const act = useRef(onStep);
  act.current = onStep;
  const step = (dir: 1 | -1, big: boolean) => { setEdit(null); act.current(dir, big); };
  useEffect(() => { // React 的滚轮事件拦不住页面滚动，要自己挂
    const el = input.current!;
    const wheel = (e: WheelEvent) => {
      if (document.activeElement !== el || !(e.deltaY || e.deltaX)) return;
      e.preventDefault();
      e.stopPropagation();
      setEdit(null);
      act.current((e.deltaY || e.deltaX) < 0 ? 1 : -1, e.shiftKey);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, []);
  const hold = useRef<() => void>(undefined);
  useEffect(() => () => hold.current?.(), []);
  const press = (dir: 1 | -1) => (e: React.PointerEvent) => {
    if (e.button || disabled) return;
    e.preventDefault(); // 不抢输入框的焦点
    hold.current?.();
    let big = e.shiftKey, timer = 0;
    const keys = (k: KeyboardEvent) => { big = k.shiftKey; };
    step(dir, big);
    const again = () => { step(dir, big); timer = window.setTimeout(again, 55); };
    timer = window.setTimeout(again, 380);
    const stop = () => {
      clearTimeout(timer);
      hold.current = undefined;
      for (const n of ["pointerup", "pointercancel", "blur"]) window.removeEventListener(n, stop);
      window.removeEventListener("keydown", keys, true);
      window.removeEventListener("keyup", keys, true);
    };
    hold.current = stop;
    for (const n of ["pointerup", "pointercancel", "blur"]) window.addEventListener(n, stop);
    window.addEventListener("keydown", keys, true);
    window.addEventListener("keyup", keys, true);
  };
  return (
    <span className={`numbox${mixed ? " is-mixed" : ""}`} title={title || "直接输入，或用上下键、滚轮调；按住 Shift 走大步，双击复位"}>
      <input ref={input} aria-label={label} disabled={disabled} inputMode={mode} value={edit ?? shown} placeholder={mixed ? MIXED : undefined}
        onFocus={(e) => { setEdit(shown); const el = e.target; requestAnimationFrame(() => document.activeElement === el && el.select()); /* 已经离开的不能再选，否则焦点会被抢回来 */ }}
        onChange={(e) => setEdit(e.target.value)}
        onBlur={done}
        onDoubleClick={() => { setEdit(null); onReset(); }}
        onKeyDown={(e) => {
          e.stopPropagation();
          const el = e.currentTarget;
          if (e.nativeEvent.isComposing) return;
          if (e.key === "Enter") el.blur();
          if (e.key === "Escape") { setEdit(null); requestAnimationFrame(() => el.blur()); }
          if (e.key === "ArrowUp" || e.key === "ArrowDown") { e.preventDefault(); step(e.key === "ArrowUp" ? 1 : -1, e.shiftKey); }
        }}
      />
      {unit && !mixed && <i>{unit}</i>}
      <span className="numbox__s" aria-hidden>
        <button type="button" tabIndex={-1} disabled={disabled} title="增加（长按连续）" onPointerDown={press(1)}><ChevronUp /></button>
        <button type="button" tabIndex={-1} disabled={disabled} title="减少（长按连续）" onPointerDown={press(-1)}><ChevronDown /></button>
      </span>
    </span>
  );
}

const numOf = (t: string) => parseFloat(t.replace(/[^\d.+-]/g, "")) || 0;

/** 滑条一行。拖动时 onLive 让画面跟着变，松手才提交（一次拖动 = 一步撤销）；双击数值复位 */
export function Slider({ label, value, min, max, step = 0.01, fmt, onCommit, onLive, extra, tail, below, reset, log, mixed, disabled }: {
  label: string; value: number; min: number; max: number; step?: number; fmt?: (v: number) => string; onCommit: (v: number) => unknown; onLive?: (v: number) => void;
  extra?: ReactNode; /** 数值框后面，放关键帧按钮 */ tail?: ReactNode; /** 滑条下面另起一行的内容 */ below?: ReactNode; reset?: number;
  /** 倍数类参数（缩放、速度）：滑条按对数走，1 倍附近好调 */ log?: boolean; mixed?: boolean; /** 不能改的原因 */ disabled?: string;
}) {
  const a = useAdjust({ value, mixed, onLive, onCommit }), v = a.v;
  const def = reset ?? (min < 0 ? 0 : min);
  const clamp = (x: number) => Math.min(max, Math.max(min, x));
  const at = (x: number) => (log ? Math.log(clamp(x) / min) / Math.log(max / min) : (clamp(x) - min) / (max - min)) * 100;
  // 有正有负的从 0 往两边填，倍数从复位值往两边填，其余从左边填
  const from = min < 0 ? at(0) : log ? at(def) : 0;
  const move = (pos: number) => {
    if (!log) return a.change(pos);
    const x = min * Math.pow(max / min, pos / 100);
    a.change(Math.abs(at(def) - pos) < 1.2 ? def : +(Math.round(x / step) * step).toFixed(6)); // 靠近复位值时吸住
  };
  const show = (x: number) => (fmt ? fmt(x) : x.toFixed(2));
  // 显示值和真实值是线性关系（百分比 ×100、秒 ×1、字号 ×1000…），用两端推出换算
  const k = (numOf(show(max)) - numOf(show(min))) / (max - min) || 1, off = numOf(show(min)) - k * min;
  const parse = (s: string) => {
    const n = parseFloat(s);
    return Number.isFinite(n) ? clamp(+(Math.round((n - off) / k / step) * step).toFixed(6)) : undefined;
  };
  return (
    <div className={`prow${tail ? " has-tail" : ""}${disabled ? " is-off" : ""}`} title={disabled}>
      <span className="prow__k" title={disabled || label}>{extra}{label}</span>
      <input type="range" aria-label={label} aria-valuetext={mixed ? MIXED : fmt ? fmt(v) : undefined} disabled={!!disabled} min={log ? 0 : min} max={log ? 100 : max} step={log ? 0.5 : step} value={log ? at(v) : v}
        className={mixed ? "is-mixed" : undefined}
        style={{ "--a": `${Math.min(from, at(v))}%`, "--v": `${mixed ? Math.min(from, at(v)) : Math.max(from, at(v))}%` } as React.CSSProperties}
        onChange={(e) => move(Number(e.target.value))} onPointerUp={() => void a.end()} onPointerCancel={() => void a.end()} onKeyUp={() => a.busy() && a.nudge(a.now())} onBlur={() => void a.end()} />
      <NumBox label={`${label}数值`} text={String(numOf(show(v)))} unit={show(v).replace(/^[\s+-]*[\d.]+/, "")} mixed={mixed} disabled={!!disabled} parse={parse}
        onSet={a.set} onStep={(d, big) => a.nudge(clamp(+(a.now() + d * step * (big ? 10 : 1)).toFixed(6)))} onReset={() => a.set(def)} onEnd={() => void a.end()} />
      {tail}
      {below}
    </div>
  );
}

/** 音量：按分贝显示和输入，写回草稿的仍是倍数。拖到最左边或输入 −∞ 是静音，双击数字回到原声 */
export function DbSlider({ value, onCommit, extra, tail, below, mixed, disabled }: { value: number; onCommit: (gain: number) => unknown; extra?: ReactNode; tail?: ReactNode; below?: ReactNode; mixed?: boolean; disabled?: string }) {
  const a = useAdjust({ value, mixed, onCommit }), g = a.v;
  const mute = DB_MIN - 1; // 滑条最左边多留一格给静音
  const pos = g > 0 ? Math.min(DB_MAX, Math.max(DB_MIN, toDb(g))) : mute;
  return (
    <div className={`prow${tail ? " has-tail" : ""}${disabled ? " is-off" : ""}`} title={disabled}>
      <span className="prow__k" title={disabled || "音量"}>{extra}音量</span>
      <input type="range" aria-label="音量" aria-valuetext={mixed ? MIXED : g > 0 ? `${fmtDb(g)} 分贝` : "静音"} disabled={!!disabled} min={mute} max={DB_MAX} step={0.5} value={pos}
        className={mixed ? "is-mixed" : undefined}
        style={{ "--a": "0%", "--v": `${mixed ? 0 : ((pos - mute) / (DB_MAX - mute)) * 100}%` } as React.CSSProperties}
        onChange={(e) => { const p = Number(e.target.value); a.change(p < DB_MIN ? 0 : toGain(p)); }} onPointerUp={() => void a.end()} onPointerCancel={() => void a.end()} onKeyUp={() => a.busy() && a.nudge(a.now())} onBlur={() => void a.end()} />
      <NumBox label="音量（分贝）" text={fmtDb(g)} unit="dB" mode="text" title="分贝，−60 到 12；输入 −∞ 静音，双击回到 0" mixed={mixed} disabled={!!disabled} parse={parseDb}
        onSet={a.set} onReset={() => a.set(1)} onEnd={() => void a.end()}
        onStep={(d, big) => { const n = a.now(), by = d * (big ? 10 : 1); if (n > 0 || by > 0) a.nudge(toGain(n > 0 ? toDb(n) + by : DB_MIN)); }} />
      {tail}
      {below}
    </div>
  );
}

export function Section({ title, children, right }: { title: string; children: ReactNode; right?: ReactNode }) {
  return (
    <section className="insp-sec">
      <div className="insp-sec-h"><span>{title}</span>{right}</div>
      {children}
    </section>
  );
}

export const pct = (v: number) => `${Math.round(v * 100)}%`;
export const signed = (v: number) => `${v > 0 ? "+" : ""}${Math.round(v * 100)}`;
export const secs = (v: number) => `${v.toFixed(1)}s`;
export const deg = (v: number) => `${Math.round(v)}°`;

const COLORS = ["#FFFFFF", "#000000", "#FF5FA2", "#A35BFF", "#22D3EE", "#FFB020", "#FFF04D", "#34D399", "#FB7185", "#60A5FA"];

/** 色块 + 自定义取色；allowNone 时第一个是「无」。在取色器里拖动时只更新画面，停下来才提交 */
export function Swatches({ value, onPick, onLive, allowNone, mixed }: { value: string; onPick: (c: string) => unknown; onLive?: (c: string) => void; allowNone?: boolean; mixed?: boolean }) {
  const a = useAdjust({ value, mixed, onLive, onCommit: onPick });
  const v = mixed && a.v === value ? "" : (a.v || "").toUpperCase();
  const hex = /^#[0-9A-F]{6}$/.test(v) ? v : "#FFFFFF";
  return (
    <div className="swatches">
      {allowNone && <i className={`none ${!v && !mixed ? "on" : ""}`} title="无" onClick={() => a.set("")} />}
      {COLORS.map((c) => <i key={c} className={v === c ? "on" : ""} style={{ background: c }} onClick={() => a.set(c)} />)}
      <label className={`pick ${v && !COLORS.includes(v) ? "on" : ""}`} title="自定义颜色" style={{ background: v && !COLORS.includes(v) ? v : undefined }}>
        <input type="color" value={hex.toLowerCase()} onChange={(e) => a.nudge(e.target.value.toUpperCase())} onBlur={() => void a.end()} />
      </label>
    </div>
  );
}

/** 分节标题右边：几条的数值不一样 */
export const MixedNote = ({ on }: { on?: boolean }) => (on ? <em className="mixed-note">{MIXED}</em> : null);
