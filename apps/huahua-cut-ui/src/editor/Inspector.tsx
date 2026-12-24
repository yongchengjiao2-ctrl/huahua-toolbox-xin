import {
  AlignCenter, AlignLeft, AlignRight, Bold, ChevronDown, Diamond, FlipHorizontal, FlipVertical, FolderOpen, Italic, Mic, Pause, RotateCcw, Snowflake, Trash2,
} from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { findClip, useCut, shownProject } from "@/lib/store";
import type { Clip, ClipAnim, Grade, MediaDetail, RampPoint } from "@/lib/types";
import { ago, shortDur, tc, US } from "@/lib/util";
import { ColorDials } from "./ColorDials";
import { DB_MAX, DB_MIN, fmtDb, parseDb, toDb, toGain } from "./db";
import { useSample } from "./Library";
import { animClamped, EASES, normEase, normRampPoints, propKeys, RAMP_NAMES, RAMP_PRESETS } from "./anim";
import { useKeys } from "./Shortcuts";
import { ANIM_COMBO, ANIM_IN, ANIM_OUT } from "./clipanim";
import { MaskFields } from "./mask/MaskFields";
import { DEFAULT_GRADE, EFFECTS, LOOKS, TEXT_PRESETS } from "./looks";

function useSetClip(clip: Clip) {
  const apply = useCut((s) => s.apply);
  return (patch: Record<string, unknown>, label: string) => apply([{ type: "set_clip", args: { clipId: clip.id, patch } }], label);
}

/** 拖动时只改本地显示，松手才提交（一次拖动 = 一步撤销）；双击数值复位 */
export function Slider({ label, value, min, max, step = 0.01, fmt, onCommit, extra, below, reset, log }: {
  label: string; value: number; min: number; max: number; step?: number; fmt?: (v: number) => string; onCommit: (v: number) => void; extra?: ReactNode; /** 滑条下面另起一行的内容 */ below?: ReactNode; reset?: number;
  /** 倍数类参数（缩放、速度）：滑条按对数走，1 倍附近好调 */ log?: boolean;
}) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  const commit = () => v !== value && onCommit(v);
  const def = reset ?? (min < 0 ? 0 : min);
  const at = (x: number) => (log ? Math.log(x / min) / Math.log(max / min) : (x - min) / (max - min)) * 100;
  // 有正有负的从 0 往两边填，倍数从复位值往两边填，其余从左边填
  const from = min < 0 ? at(0) : log ? at(def) : 0;
  const move = (pos: number) => {
    if (!log) return setV(pos);
    const x = min * Math.pow(max / min, pos / 100);
    setV(Math.abs(at(def) - pos) < 1.2 ? def : +(Math.round(x / step) * step).toFixed(6)); // 靠近复位值时吸住
  };
  return (
    <div className="prow">
      <span className="prow__k" title={label}>{extra}{label}</span>
      <input type="range" aria-label={label} aria-valuetext={fmt ? fmt(v) : undefined} min={log ? 0 : min} max={log ? 100 : max} step={log ? 0.5 : step} value={log ? at(v) : v}
        style={{ "--a": `${Math.min(from, at(v))}%`, "--v": `${Math.max(from, at(v))}%` } as React.CSSProperties}
        onChange={(e) => move(Number(e.target.value))} onPointerUp={commit} onKeyUp={commit} />
      <NumBox v={v} min={min} max={max} step={step} fmt={fmt} onReset={() => def !== value && onCommit(def)} onCommit={(n) => { setV(n); n !== value && onCommit(n); }} />
      {below}
    </div>
  );
}

const numOf = (t: string) => parseFloat(t.replace(/[^\d.+-]/g, "")) || 0;

/** 滑块旁的数值：点进去直接输入数字（单位和显示一致：% / 秒 / 度…），回车或离开生效，Esc 取消，双击复位 */
function NumBox({ v, min, max, step, fmt, onCommit, onReset }: {
  v: number; min: number; max: number; step: number; fmt?: (v: number) => string; onCommit: (v: number) => void; onReset: () => void;
}) {
  const show = (x: number) => (fmt ? fmt(x) : x.toFixed(2));
  // 显示值和真实值是线性关系（百分比 ×100、秒 ×1、字号 ×1000…），用两端推出换算
  const k = (numOf(show(max)) - numOf(show(min))) / (max - min) || 1;
  const off = numOf(show(min)) - k * min;
  const unit = show(v).replace(/^[\s+-]*[\d.]+/, "");
  const [edit, setEdit] = useState<string | null>(null);
  const done = () => {
    if (edit === null) return;
    const n = parseFloat(edit);
    setEdit(null);
    if (!Number.isFinite(n)) return;
    let x = (n - off) / k;
    x = Math.round(x / step) * step;
    onCommit(Math.min(max, Math.max(min, +x.toFixed(6))));
  };
  return (
    <span className="numbox" title="直接输入数字，双击复位">
      <input
        value={edit ?? String(numOf(show(v)))}
        inputMode="decimal"
        onFocus={(e) => { setEdit(String(numOf(show(v)))); requestAnimationFrame(() => e.target.select()); }}
        onChange={(e) => setEdit(e.target.value)}
        onBlur={done}
        onDoubleClick={onReset}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter") (e.target as HTMLInputElement).blur();
          if (e.key === "Escape") { setEdit(null); (e.target as HTMLInputElement).blur(); }
          if (e.key === "ArrowUp" || e.key === "ArrowDown") {
            e.preventDefault();
            const d = (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
            onCommit(Math.min(max, Math.max(min, +(v + d * step).toFixed(6))));
            setEdit(null);
          }
        }}
      />
      {unit && <i>{unit}</i>}
    </span>
  );
}

/** 音量：按分贝显示和输入，写回草稿的仍是倍数。拖到最左边或输入 −∞ 是静音，双击数字回到原声 */
function DbSlider({ value, onCommit, extra, below }: { value: number; onCommit: (gain: number) => void; extra?: ReactNode; below?: ReactNode }) {
  const [g, setG] = useState(value);
  const [edit, setEdit] = useState<string | null>(null);
  useEffect(() => setG(value), [value]);
  const mute = DB_MIN - 1; // 滑条最左边多留一格给静音
  const pos = g > 0 ? Math.min(DB_MAX, Math.max(DB_MIN, toDb(g))) : mute;
  const save = (x: number) => { setG(x); if (x !== value) onCommit(x); };
  const done = () => {
    const x = edit === null || edit === fmtDb(g) ? undefined : parseDb(edit); // 没改过的数字不写回，免得四舍五入改动原值
    setEdit(null);
    if (x !== undefined) save(x);
  };
  const text = g > 0 ? `${fmtDb(g)} 分贝` : "静音";
  return (
    <div className="prow">
      <span className="prow__k" title="音量">{extra}音量</span>
      <input type="range" aria-label="音量" aria-valuetext={text} min={mute} max={DB_MAX} step={0.5} value={pos}
        style={{ "--a": "0%", "--v": `${((pos - mute) / (DB_MAX - mute)) * 100}%` } as React.CSSProperties}
        onChange={(e) => { const p = Number(e.target.value); setG(p < DB_MIN ? 0 : toGain(p)); }} onPointerUp={() => save(g)} onKeyUp={() => save(g)} />
      <span className="numbox" title="分贝，−60 到 12；输入 −∞ 静音，双击回到 0">
        <input aria-label="音量（分贝）" value={edit ?? fmtDb(g)} inputMode="text"
          onFocus={(e) => { setEdit(fmtDb(g)); requestAnimationFrame(() => e.target.select()); }}
          onChange={(e) => setEdit(e.target.value)} onBlur={done} onDoubleClick={() => { setEdit(null); save(1); }}
          onKeyDown={(e) => {
            e.stopPropagation();
            const el = e.target as HTMLInputElement;
            if (e.key === "Enter") el.blur();
            if (e.key === "Escape") { setEdit(null); requestAnimationFrame(() => el.blur()); }
            if (e.key === "ArrowUp" || e.key === "ArrowDown") {
              e.preventDefault();
              const d = (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
              if (g > 0 || d > 0) { const x = toGain(g > 0 ? toDb(g) + d : DB_MIN); setEdit(null); save(x); }
            }
          }} />
        <i>dB</i>
      </span>
      {below}
    </div>
  );
}

export function Toggle({ label, on, onChange, hint }: { label: string; on: boolean; onChange: (v: boolean) => void; hint?: string }) {
  return (
    <div className="field toggle-row">
      <label>{label}{hint && <small>{hint}</small>}</label>
      <button className={`switch ${on ? "on" : ""}`} role="switch" aria-checked={on} onClick={() => onChange(!on)}><i /></button>
    </div>
  );
}

/** 属性栏的一级分组：点标题折叠，状态按分组记住 */
function Group({ title, mark, children, open: def = true }: { title: string; mark?: boolean; children: ReactNode; open?: boolean }) {
  const key = "cut-insp-" + title;
  const [open, setOpen] = useState(() => (localStorage.getItem(key) ?? (def ? "1" : "")) === "1");
  return (
    <section className={open ? "grp is-open" : "grp"} data-group={title}>
      <button type="button" className="grp__h" aria-expanded={open} onClick={() => { localStorage.setItem(key, open ? "" : "1"); setOpen(!open); }}>
        <ChevronDown />{title}{mark && <i className="dot" title="改动过" />}
      </button>
      {open && <div className="grp__b">{children}</div>}
    </section>
  );
}

/** 分组里不常用的参数 */
function More({ label, children, open: force }: { label: string; children: ReactNode; /** 里面有正在用的参数时直接展开 */ open?: boolean }) {
  const key = "cut-insp-more-" + label;
  const [open, setOpen] = useState(() => !!force || localStorage.getItem(key) === "1");
  return (
    <details className="more-fields" open={open} onToggle={(e) => {
      const v = e.currentTarget.open;
      if (v === open) return;
      setOpen(v);
      localStorage.setItem(key, v ? "1" : "");
    }}><summary>{label}</summary>{open && children}</details>
  );
}

function Section({ title, children, right }: { title: string; children: ReactNode; right?: ReactNode }) {
  return (
    <section className="insp-sec">
      <div className="insp-sec-h"><span>{title}</span>{right}</div>
      {children}
    </section>
  );
}

const pct = (v: number) => `${Math.round(v * 100)}%`;
const signed = (v: number) => `${v > 0 ? "+" : ""}${Math.round(v * 100)}`;
const secs = (v: number) => `${v.toFixed(1)}s`;

const COLORS = ["#FFFFFF", "#000000", "#FF5FA2", "#A35BFF", "#22D3EE", "#FFB020", "#FFF04D", "#34D399", "#FB7185", "#60A5FA"];

/** 色块 + 自定义取色；allowNone 时第一个是「无」 */
function Swatches({ value, onPick, allowNone }: { value: string; onPick: (c: string) => void; allowNone?: boolean }) {
  const v = (value || "").toUpperCase();
  const hex = /^#[0-9A-F]{6}$/.test(v) ? v : "#FFFFFF";
  return (
    <div className="swatches">
      {allowNone && <i className={`none ${!v ? "on" : ""}`} title="无" onClick={() => onPick("")} />}
      {COLORS.map((c) => <i key={c} className={v === c ? "on" : ""} style={{ background: c }} onClick={() => onPick(c)} />)}
      <label className={`pick ${v && !COLORS.includes(v) ? "on" : ""}`} title="自定义颜色" style={{ background: v && !COLORS.includes(v) ? v : undefined }}>
        <input type="color" value={hex.toLowerCase()} onChange={(e) => onPick(e.target.value.toUpperCase())} />
      </label>
    </div>
  );
}

/* ───────────── 画面 ───────────── */

/**
 * 可打关键帧的属性：显示播放头处的值；◆ 在播放头处添加 / 删除关键帧。
 * 属性已有关键帧时，拖动滑块 = 在播放头处写关键帧（已有则改值），否则改静态值。
 */
export function KeyedSlider({ clip, prop, label, min = 0, max = 1, step, fmt, onStatic, reset, log, db }: { /** 音量按分贝 */ db?: boolean; log?: boolean; clip: Clip; prop: string; label: string; min?: number; max?: number; step?: number; fmt?: (v: number) => string; onStatic: (v: number) => void; reset?: number }) {
  const apply = useCut((s) => s.apply);
  const playhead = useCut((s) => s.playheadUs);
  const fps = useCut((s) => s.project?.fps || 30);
  const keys = propKeys(clip, prop);
  const raw = playhead - clip.startUs;
  const inRange = raw >= 0 && raw <= clip.durationUs;
  const local = Math.max(0, Math.min(clip.durationUs, Math.round(raw)));
  const at = inRange ? keys.find((k) => Math.abs(k.atUs - local) <= US / fps / 2) : undefined;
  const value = animClamped(clip, prop, local);
  const put = (v: number, ease?: string, atUs = at ? at.atUs : local) =>
    apply([{ type: "add_keyframe", args: { clipId: clip.id, property: prop, atUs, value: v, ease: ease ?? at?.ease ?? "" } }], `${label}关键帧`);
  const toggle = () => {
    if (!inRange) return;
    if (at) apply([{ type: "delete_keyframes", args: { clipId: clip.id, property: prop, atUs: at.atUs } }], `删除${label}关键帧`);
    else put(value, "");
  };
  const extra = (
    <button type="button" className={`kf-btn ${at ? "on" : keys.length ? "has" : ""}`} disabled={!inRange} aria-label={`${label}${at ? "：删除关键帧" : "：添加关键帧"}`} title={at ? "删除关键帧" : inRange ? "在播放头处添加关键帧" : "播放头不在片段内"} onClick={toggle}>
      <Diamond />
    </button>
  );
  const below = at && (
    <select className="sel kf-ease" aria-label={`${label}到下一关键帧的缓动`} value={normEase(at.ease)} title="到下一关键帧的缓动" onChange={(e) => put(at.value, e.target.value)}>
      {EASES.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
    </select>
  );
  const commit = (v: number) => { if (keys.length) { if (inRange) put(v); } else onStatic(v); };
  if (db) return <DbSlider value={value} extra={extra} below={below} onCommit={commit} />;
  return (
    <Slider label={label} value={value} min={min} max={max} step={step} fmt={fmt} extra={extra} below={below} reset={reset} log={log}
      onCommit={commit} />
  );
}

const VIS_PROPS = ["x", "y", "scale", "rotation", "opacity"];
const BLENDS: [string, string][] = [["", "正常"], ["multiply", "正片叠底"], ["screen", "滤色"], ["overlay", "叠加"], ["lighten", "变亮"], ["darken", "变暗"], ["add", "线性减淡"]];
const hasPicture = (c: Clip) => c.kind === "video" || c.kind === "image" || c.kind === "freeze";

function PictureFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const t = clip.transform;
  const put = (k: string, v: unknown, label: string) => set({ transform: { ...t, [k]: v } }, label);
  const keyed = (clip.keyframes || []).some((k) => VIS_PROPS.includes(k.property));
  const crop = clip.crop || { l: 0, t: 0, r: 0, b: 0 };
  const putCrop = (k: keyof typeof crop, v: number) => set({ crop: { ...crop, [k]: v } }, "裁剪");
  const bg = clip.background;
  return (
    <>
      <KeyedSlider clip={clip} prop="scale" label="缩放" min={0.1} max={4} fmt={pct} reset={1} log onStatic={(v) => put("scale", v, "缩放")} />
      {clip.kind === "video" && !normRampPoints(clip.ramp) && <Slider label="速度" value={clip.speed} min={0.1} max={10} step={0.05} reset={1} log fmt={(v) => `${v.toFixed(2)}×`} onCommit={(v) => set({ speed: v }, "变速")} />}
      <More label="位置、旋转、不透明、裁剪" open={!hasPicture(clip) || VIS_PROPS.some((k) => k !== "scale" && propKeys(clip, k).length)}>
      <KeyedSlider clip={clip} prop="x" label="左右" min={-1} max={1} fmt={signed} onStatic={(v) => put("x", v, "位置")} />
      <KeyedSlider clip={clip} prop="y" label="上下" min={-1} max={1} fmt={signed} onStatic={(v) => put("y", v, "位置")} />
      <KeyedSlider clip={clip} prop="rotation" label="旋转" min={-180} max={180} step={1} fmt={(v) => `${Math.round(v)}°`} onStatic={(v) => put("rotation", v, "旋转")} />
      <KeyedSlider clip={clip} prop="opacity" label="不透明" min={0} max={1} fmt={pct} reset={1} onStatic={(v) => put("opacity", v, "不透明度")} />
      <Section title="镜像" right={keyed && <button className="link" title="清除画面关键帧" onClick={() => set({ keyframes: (clip.keyframes || []).filter((k) => !VIS_PROPS.includes(k.property)) }, "清除关键帧")}>清除关键帧</button>}>
        <div className="btn-row">
          <button className={`btn ${t.flipX ? "on" : ""}`} onClick={() => put("flipX", !t.flipX, "水平镜像")}><FlipHorizontal /> 水平</button>
          <button className={`btn ${t.flipY ? "on" : ""}`} onClick={() => put("flipY", !t.flipY, "垂直翻转")}><FlipVertical /> 垂直</button>
          <button className="btn" onClick={() => set({ transform: { x: 0, y: 0, scale: 1, rotation: 0, opacity: t.opacity }, keyframes: (clip.keyframes || []).filter((k) => !["x", "y", "scale", "rotation"].includes(k.property)) }, "重置位置")}><RotateCcw /> 重置</button>
        </div>
      </Section>
      <Section title="混合模式">
        <select className="sel" aria-label="混合模式" value={clip.blend || ""} onChange={(e) => set({ blend: e.target.value }, "混合模式")}>
          {BLENDS.map(([id, n]) => <option key={id} value={id}>{n}</option>)}
        </select>
      </Section>
      {hasPicture(clip) && (
        <Section title="裁剪" right={clip.crop && <button className="link" onClick={() => set({ crop: null }, "取消裁剪")}>还原</button>}>
          <div className="row2">
            <Slider label="左" value={crop.l} min={0} max={0.9} fmt={pct} onCommit={(v) => putCrop("l", v)} />
            <Slider label="右" value={crop.r} min={0} max={0.9} fmt={pct} onCommit={(v) => putCrop("r", v)} />
            <Slider label="上" value={crop.t} min={0} max={0.9} fmt={pct} onCommit={(v) => putCrop("t", v)} />
            <Slider label="下" value={crop.b} min={0} max={0.9} fmt={pct} onCommit={(v) => putCrop("b", v)} />
          </div>
        </Section>
      )}
      {hasPicture(clip) && (
        <Section title="背景填充">
          <div className="seg full">
            {[["", "无"], ["blur", "模糊"], ["color", "颜色"]].map(([k, n]) => (
              <button key={k} className={(bg?.kind || "") === k ? "on" : ""} onClick={() => set({ background: k ? { kind: k, ...(k === "blur" ? { blur: bg?.blur || 0.5 } : { color: bg?.color || "#000000" }) } : null }, "背景填充")}>{n}</button>
            ))}
          </div>
          {bg?.kind === "blur" && <Slider label="模糊程度" value={bg.blur || 0.5} min={0.1} max={1} fmt={pct} onCommit={(v) => set({ background: { ...bg, blur: v } }, "背景模糊")} />}
          {bg?.kind === "color" && <div className="field" style={{ marginTop: 10 }}><Swatches value={bg.color || "#000000"} onPick={(c) => set({ background: { ...bg, color: c || "#000000" } }, "背景颜色")} /></div>}
          <p className="hint">画面没有铺满画布时，空出来的地方用模糊画面或纯色填满。</p>
        </Section>
      )}
      </More>
      {clip.kind === "solid" && (
        <Section title="颜色">
          <Swatches value={clip.color || "#000000"} onPick={(c) => set({ color: c || "#000000" }, "颜色")} />
        </Section>
      )}
    </>
  );
}

/* ───────────── 调色 ───────────── */

export function AdjustFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const g: Grade = { ...DEFAULT_GRADE, ...(clip.grade || {}) };
  const put = (patch: Partial<Grade>, label: string) => set({ grade: { ...g, ...patch } }, label);
  const basic: [keyof Grade, string][] = [["exposure", "曝光"], ["contrast", "对比度"], ["saturation", "饱和度"]];
  const color: [keyof Grade, string][] = [["temperature", "色温"], ["tint", "色调"]];
  const row = ([k, name]: [keyof Grade, string]) => <Slider key={k} label={name} value={(g[k] as number) || 0} min={-1} max={1} fmt={signed} onCommit={(v) => put({ [k]: v }, name)} />;
  return (
    <>
      <ColorDials grade={g} onChange={put} level={(k, name) => row([k, name])} />
      {basic.map(row)}
      {color.map(row)}
      <More label="滤镜、锐化、暗角">
        <div className="look-grid">
          <button className={`look ${!g.look ? "on" : ""}`} onClick={() => put({ look: "" }, "取消滤镜")}><i /><span>原图</span></button>
          {LOOKS.map((l) => (
            <button key={l.id} className={`look ${g.look === l.id ? "on" : ""}`} onClick={() => put({ look: l.id, intensity: g.look ? g.intensity : 1 }, `滤镜·${l.name}`)}>
              <i style={{ filter: l.css }} /><span>{l.name}</span>
            </button>
          ))}
        </div>
        {g.look && <Slider label="强度" value={g.intensity} min={0} max={1} fmt={pct} reset={1} onCommit={(v) => put({ intensity: v }, "滤镜强度")} />}
        <Slider label="锐化" value={g.sharpen || 0} min={0} max={1} fmt={pct} onCommit={(v) => put({ sharpen: v }, "锐化")} />
        <Slider label="暗角" value={g.vignette || 0} min={0} max={1} fmt={pct} onCommit={(v) => put({ vignette: v }, "暗角")} />
        <button className="btn" onClick={() => set({ grade: DEFAULT_GRADE }, "重置调色")}><RotateCcw /> 重置调色</button>
      </More>
    </>
  );
}

/* ───────────── 音频 ───────────── */

const VOICES: [string, string][] = [["", "原声"], ["chipmunk", "花栗鼠"], ["deep", "大叔"], ["robot", "机器人"], ["echo", "回声"]];

function AudioFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const maxFade = Math.min(10, clip.durationUs / US / 2);
  return (
    <>
      <KeyedSlider clip={clip} prop="volume" label="音量" db onStatic={(v) => set({ volume: v }, "音量")} />
      <Slider label="淡入" value={(clip.fadeInUs || 0) / US} min={0} max={maxFade} step={0.1} fmt={secs} onCommit={(v) => set({ fadeInUs: Math.round(v * US) }, "淡入")} />
      <Slider label="淡出" value={(clip.fadeOutUs || 0) / US} min={0} max={maxFade} step={0.1} fmt={secs} onCommit={(v) => set({ fadeOutUs: Math.round(v * US) }, "淡出")} />
      <More label="静音、降噪、变声">
        <Toggle label="静音" on={clip.volume === 0} onChange={(v) => set({ volume: v ? 0 : 1 }, v ? "静音" : "取消静音")} />
        <Toggle label="降噪" hint="去掉底噪、电流声" on={!!clip.denoise} onChange={(v) => set({ denoise: v }, "降噪")} />
        <Toggle label="人声增强" hint="人声更清晰、更饱满" on={!!clip.enhance} onChange={(v) => set({ enhance: v }, "人声增强")} />
        <div className="field">
          <label>变声</label>
          <div className="chip-grid">
            {VOICES.map(([id, n]) => <button key={id} className={(clip.voice || "") === id ? "on" : ""} onClick={() => set({ voice: id }, `变声·${n}`)}>{n}</button>)}
          </div>
        </div>
        <p className="hint">降噪、人声增强和变声在导出时处理，预览里听到的还是原声。</p>
      </More>
    </>
  );
}

/* ───────────── 变速 ───────────── */

/** 曲线缩略图：横轴片段进度，纵轴速度（对数刻度，0.1x–10x） */
function RampGlyph({ pts, w = 64, h = 26 }: { pts: RampPoint[]; w?: number; h?: number }) {
  const y = (v: number) => h - 2 - ((Math.log10(v) + 1) / 2) * (h - 4);
  const d = pts.map((p, i) => `${i ? "L" : "M"}${(p.t * (w - 4) + 2).toFixed(1)},${y(p.speed).toFixed(1)}`).join(" ");
  return (
    <svg className="ramp-glyph" width={w} height={h} viewBox={`0 0 ${w} ${h}`}>
      <line x1={2} x2={w - 2} y1={y(1)} y2={y(1)} className="base" />
      <path d={d} />
    </svg>
  );
}
const SPEEDS = [0.5, 1, 1.5, 2, 3, 5];

function SpeedFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const apply = useCut((s) => s.apply);
  const playhead = useCut((s) => s.playheadUs);
  const pts = normRampPoints(clip.ramp);
  const preset = pts ? clip.ramp?.preset || "custom" : "";
  const canFreeze = clip.kind === "video";
  const inside = playhead > clip.startUs && playhead < clip.startUs + clip.durationUs;
  return (
    <>
      <Section title="常规变速">
        <div className="seg full">
          {SPEEDS.map((s) => <button key={s} className={!pts && Math.abs(clip.speed - s) < 0.001 ? "on" : ""} onClick={() => set({ speed: s }, "变速")}>{s}x</button>)}
        </div>
        <Slider label="倍速" value={clip.speed} min={0.1} max={10} step={0.05} reset={1} log fmt={(v) => `${v.toFixed(2)}x`} onCommit={(v) => set({ speed: v }, "变速")} />
        <div className="kv"><span>变速后时长</span><b>{tc(clip.durationUs)}</b></div>
      </Section>
      <Section title="曲线变速" right={pts && <em className="note">平均 {clip.speed.toFixed(2)}x</em>}>
        <div className="ramp-grid">
          <button className={`ramp-card ${!pts ? "on" : ""}`} onClick={() => pts && set({ ramp: null, speed: 1 }, "取消曲线变速")}>
            <RampGlyph pts={[{ t: 0, speed: 1 }, { t: 1, speed: 1 }]} />
            <span>无</span>
          </button>
          {RAMP_NAMES.map((r) => (
            <button key={r.id} className={`ramp-card ${preset === r.id ? "on" : ""}`} onClick={() => set({ ramp: { preset: r.id } }, `曲线变速·${r.name}`)}>
              <RampGlyph pts={RAMP_PRESETS[r.id]} />
              <span>{r.name}</span>
            </button>
          ))}
          {preset === "custom" && pts && <button className="ramp-card on"><RampGlyph pts={pts} /><span>自定义</span></button>}
        </div>
      </Section>
      <Section title="更多">
        <div className="btn-row">
          <button className={`btn ${clip.reversed ? "on" : ""}`} onClick={() => set({ reversed: !clip.reversed }, "倒放")}><RotateCcw /> 倒放</button>
          {canFreeze && (
            <button className="btn" disabled={!inside} title={inside ? "在播放头处插入 3 秒定格画面" : "把播放头移到片段内"}
              onClick={() => apply([{ type: "freeze_frame", args: { clipId: clip.id, atUs: Math.round(playhead), durationUs: 3 * US } }], "定格")}>
              <Snowflake /> 定格
            </button>
          )}
        </div>
      </Section>
    </>
  );
}

/* ───────────── 动画 ───────────── */

function AnimGrid({ items, value, kind, onPick }: { items: { id: string; name: string }[]; value: string; kind: string; onPick: (id: string) => void }) {
  return (
    <div className="anim-grid">
      <button className={`anim-card ${!value ? "on" : ""}`} onClick={() => onPick("")}><i className="demo none" /><span>无</span></button>
      {items.map((a) => (
        <button key={a.id} className={`anim-card ${value === a.id ? "on" : ""}`} onClick={() => onPick(a.id)}>
          <i className={`demo ${kind}-${a.id}`} /><span>{a.name}</span>
        </button>
      ))}
    </div>
  );
}

function AnimFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const a: ClipAnim = clip.anim || {};
  const [tab, setTab] = useState<"in" | "out" | "combo">(a.combo ? "combo" : a.out && !a.in ? "out" : "in");
  const durS = clip.durationUs / US;
  const put = (patch: Partial<ClipAnim>, label: string) => set({ anim: { ...a, ...patch } }, label);
  const pickIn = (id: string) => put({ in: id, combo: "", inUs: id ? a.inUs || Math.min(US / 2, clip.durationUs / 2) : 0 }, id ? "入场动画" : "取消入场动画");
  const pickOut = (id: string) => put({ out: id, combo: "", outUs: id ? a.outUs || Math.min(US / 2, clip.durationUs / 2) : 0 }, id ? "出场动画" : "取消出场动画");
  const pickCombo = (id: string) => put({ combo: id, in: "", out: "" }, id ? "组合动画" : "取消组合动画");
  const maxIn = Math.max(0.1, Math.min(5, durS - (a.outUs || 0) / US));
  const maxOut = Math.max(0.1, Math.min(5, durS - (a.inUs || 0) / US));
  return (
    <>
      <div className="seg full">
        {([["in", "入场", a.in], ["out", "出场", a.out], ["combo", "组合", a.combo]] as const).map(([k, n, v]) => (
          <button key={k} className={tab === k ? "on" : ""} onClick={() => setTab(k)}>{n}{v ? " •" : ""}</button>
        ))}
      </div>
      {tab === "in" && (
        <>
          <AnimGrid items={ANIM_IN} value={a.in || ""} kind="in" onPick={pickIn} />
          {a.in && <Slider label="入场时长" value={(a.inUs || 0) / US} min={0.1} max={maxIn} step={0.1} fmt={secs} reset={0.5} onCommit={(v) => put({ inUs: Math.round(v * US) }, "入场时长")} />}
        </>
      )}
      {tab === "out" && (
        <>
          <AnimGrid items={ANIM_OUT} value={a.out || ""} kind="out" onPick={pickOut} />
          {a.out && <Slider label="出场时长" value={(a.outUs || 0) / US} min={0.1} max={maxOut} step={0.1} fmt={secs} reset={0.5} onCommit={(v) => put({ outUs: Math.round(v * US) }, "出场时长")} />}
        </>
      )}
      {tab === "combo" && <AnimGrid items={ANIM_COMBO} value={a.combo || ""} kind="combo" onPick={pickCombo} />}
      <p className="hint">{tab === "combo" ? "组合动画贯穿整个片段，会替换入场和出场动画。" : "同一属性上打了关键帧时，动画不再改动这个属性。"}</p>
    </>
  );
}

/* ───────────── 关键帧 ───────────── */

const PROP_NAMES: Record<string, string> = { x: "位置 X", y: "位置 Y", scale: "缩放", rotation: "旋转", opacity: "不透明度", volume: "音量",
  maskX: "蒙版 X", maskY: "蒙版 Y", maskW: "蒙版宽", maskH: "蒙版大小", maskRotation: "蒙版旋转", maskFeather: "蒙版羽化" };
const fmtProp = (p: string, v: number) => (p === "rotation" || p === "maskRotation" ? `${Math.round(v)}°` : p === "x" || p === "y" || p === "maskX" || p === "maskY" ? signed(v) : pct(v));

function KeyframeFields({ clip }: { clip: Clip }) {
  const apply = useCut((s) => s.apply);
  const seek = useCut((s) => s.seek);
  const playhead = useCut((s) => s.playheadUs);
  const fps = useCut((s) => s.project?.fps || 30);
  const keys = clip.keyframes || [];
  const props = [...new Set(keys.map((k) => k.property))].sort((a, b) => Object.keys(PROP_NAMES).indexOf(a) - Object.keys(PROP_NAMES).indexOf(b));
  if (!keys.length) {
    return (
      <div className="empty-note">
        <Diamond />
        <p>这个片段还没有关键帧</p>
        <small>在「画面」或「声音」里点参数左边的 ◆，就会在播放头位置打一个关键帧。</small>
      </div>
    );
  }
  const local = playhead - clip.startUs;
  return (
    <>
      {props.map((p) => {
        const ks = keys.filter((k) => k.property === p).sort((a, b) => a.atUs - b.atUs);
        return (
          <Section key={p} title={`${PROP_NAMES[p] || p} · ${ks.length}`}
            right={<button className="link" onClick={() => apply([{ type: "delete_keyframes", args: { clipId: clip.id, property: p } }], `清除${PROP_NAMES[p] || p}关键帧`)}>全部删除</button>}>
            <div className="kf-list">
              {ks.map((k) => (
                <div key={k.atUs} className={`kf-item ${Math.abs(k.atUs - local) <= US / fps / 2 ? "on" : ""}`} onClick={() => seek(clip.startUs + k.atUs)}>
                  <Diamond />
                  <span className="t">{tc(k.atUs, fps)}</span>
                  <b>{fmtProp(p, k.value)}</b>
                  <span className="e">{EASES.find((e) => e.id === normEase(k.ease))?.name}</span>
                  <button className="kf-btn" title="删除" onClick={(e) => { e.stopPropagation(); apply([{ type: "delete_keyframes", args: { clipId: clip.id, property: p, atUs: k.atUs } }], "删除关键帧"); }}><Trash2 /></button>
                </div>
              ))}
            </div>
          </Section>
        );
      })}
      {clip.anim && <p className="hint">入场、出场、组合动画生成的运动不算在这里，在上面「动画」里改。</p>}
    </>
  );
}

/* ───────────── 素材信息 ───────────── */

const fmtBytes = (n: number) => (n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(2)} GB`);
const KIND_NAMES: Record<string, string> = { video: "视频", audio: "音频", image: "图片", freeze: "定格", solid: "色块", text: "文字", caption: "字幕", effect: "特效" };

function MediaFields({ clip }: { clip: Clip }) {
  const pid = useCut((s) => s.project?.id);
  const [d, setD] = useState<MediaDetail | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    if (!pid || !clip.mediaId) return;
    let live = true;
    setD(null); setErr("");
    api.mediaInfo(pid, clip.mediaId).then((x) => live && setD(x)).catch((e) => live && setErr(e.message));
    return () => { live = false; };
  }, [pid, clip.mediaId]);
  if (!clip.mediaId) return <div className="empty-note"><p>这个片段没有引用素材文件</p></div>;
  if (err) return <div className="empty-note"><p>{err}</p></div>;
  if (!d) return <div className="empty-note"><p>读取中…</p></div>;
  const rows: [string, ReactNode][] = [
    ["类型", KIND_NAMES[d.kind] || d.kind],
    ["分辨率", d.width ? `${d.width} × ${d.height}${d.rotate ? "（已按拍摄方向转正）" : ""}` : ""],
    ["帧率", d.fps ? `${+d.fps.toFixed(3)} fps` : ""],
    ["时长", d.durationUs ? tc(d.durationUs) : ""],
    ["视频编码", d.vcodec ? `${d.vcodec}${d.pixFmt ? ` · ${d.pixFmt}` : ""}` : ""],
    ["音频编码", d.acodec ? `${d.acodec}${d.sampleRate ? ` · ${(d.sampleRate / 1000).toFixed(1)} kHz` : ""}${d.channels ? ` · ${d.channels === 1 ? "单声道" : d.channels === 2 ? "立体声" : `${d.channels} 声道`}` : ""}` : ""],
    ["码率", d.bitRate ? `${(d.bitRate / 1e6).toFixed(2)} Mbps` : ""],
    ["容器", d.container || ""],
    ["文件大小", d.exists ? fmtBytes(d.sizeBytes) : <span className="bad">文件丢失</span>],
    ["修改时间", d.modTime ? new Date(d.modTime).toLocaleString() : ""],
    ["使用次数", `时间线上 ${d.uses} 处`],
    ["来源", d.source === "ai" ? "AI 生成" : d.source || ""],
  ];
  return (
    <>
      <div className="media-head">
        <b title={d.name}>{d.name}</b>
        <small title={d.path}>{d.path}</small>
        <div className="btn-row">
          <button className="btn" disabled={!d.exists} onClick={() => native.revealPath(d.path)}><FolderOpen /> 打开所在位置</button>
          <button className="btn" onClick={() => native.copy(d.path)}>复制路径</button>
        </div>
      </div>
      <div className="kv-list">
        {rows.filter(([, v]) => v !== "").map(([k, v]) => <div className="kv" key={k}><span>{k}</span><b>{v}</b></div>)}
      </div>
    </>
  );
}

/* ───────────── 文字 ───────────── */

const FONTS: [string, string][] = [["", "默认"], ["Microsoft YaHei UI", "微软雅黑"], ["SimHei", "黑体"], ["SimSun", "宋体"], ["KaiTi", "楷体"], ["FangSong", "仿宋"], ["STXingkai", "行楷"], ["Arial", "Arial"], ["Georgia", "Georgia"], ["Impact", "Impact"]];
const TTS_VOICES: [string, string][] = [["", "默认"], ["nova", "温柔女声"], ["shimmer", "活力女声"], ["alloy", "中性"], ["onyx", "沉稳男声"], ["echo", "清亮男声"], ["fable", "讲故事"]];

/** 用 8 向阴影模拟描边：小字号下 -webkit-text-stroke 会把字吃掉 */
const ring = (c: string) => [[-1, -1], [1, -1], [-1, 1], [1, 1], [0, -1.4], [0, 1.4], [-1.4, 0], [1.4, 0]].map(([x, y]) => `${x}px ${y}px 0 ${c}`).join(",");

function TextFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const catalog = useCut((s) => s.catalog);
  const runAI = useCut((s) => s.runAI);
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  const [text, setText] = useState(clip.text || "");
  const [voice, setVoice] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => setText(clip.text || ""), [clip.id, clip.text]);
  const st = clip.style || { size: 0.055, color: "#FFFFFF" };
  const put = (k: string, v: unknown, label: string) => set({ style: { ...st, [k]: v } }, label);
  const tts = catalog?.capabilities.find((c) => c.id === "tts");
  const svc = tts?.services.find((s) => s.available && s.default) || tts?.services.find((s) => s.available);
  const speak = async () => {
    const s = useCut.getState();
    if (!svc) { s.toast("配音服务不可用", "err"); return; }
    if (svc.cloud && !loggedIn) { s.setLoginOpen(true); return; }
    setBusy(true);
    await runAI("tts", svc.id, { text: clip.text || text, voice: voice || undefined, atUs: clip.startUs });
    setBusy(false);
  };
  const align = st.align || "center";
  return (
    <>
      <div className="field">
        <textarea className="txt" value={text} onChange={(e) => setText(e.target.value)} onBlur={() => text !== clip.text && set({ text }, "改文字")} />
      </div>
      <Section title="预设样式">
        <div className="tpreset-grid">
          {TEXT_PRESETS.map((p) => (
            <div key={p.name} className="tpreset" onClick={() => set({ style: { ...st, ...p.style } }, "花字")}
              style={{ color: p.style.color, textShadow: p.style.stroke ? ring(p.style.stroke) : undefined, background: (p.style as any).background, fontWeight: p.style.bold ? 800 : 500 }}>
              {p.name}
            </div>
          ))}
        </div>
      </Section>
      <Section title="字体">
        <div className="row2" style={{ gridTemplateColumns: "1fr auto", marginBottom: 12 }}>
          <select className="sel" value={st.font || ""} onChange={(e) => put("font", e.target.value, "字体")}>
            {FONTS.map(([f, n]) => <option key={f} value={f} style={{ fontFamily: f || undefined }}>{n}</option>)}
          </select>
          <div className="btn-row tight">
            <button className={`btn icon ${st.bold ? "on" : ""}`} title="加粗" onClick={() => put("bold", !st.bold, "加粗")}><Bold /></button>
            <button className={`btn icon ${st.italic ? "on" : ""}`} title="斜体" onClick={() => put("italic", !st.italic, "斜体")}><Italic /></button>
            {([["left", AlignLeft], ["center", AlignCenter], ["right", AlignRight]] as const).map(([k, Icon]) => (
              <button key={k} className={`btn icon ${align === k ? "on" : ""}`} title={k === "left" ? "左对齐" : k === "right" ? "右对齐" : "居中"} onClick={() => put("align", k, "对齐")}><Icon /></button>
            ))}
          </div>
        </div>
        <Slider label="字号" value={st.size} min={0.02} max={0.2} step={0.002} reset={0.055} fmt={(v) => `${Math.round(v * 1000)}`} onCommit={(v) => put("size", v, "字号")} />
        <div className="row2">
          <Slider label="字间距" value={st.letterSpacing || 0} min={-0.2} max={1} step={0.01} fmt={signed} onCommit={(v) => put("letterSpacing", v, "字间距")} />
          <Slider label="行间距" value={st.lineHeight || 1.25} min={0.8} max={3} step={0.05} reset={1.25} fmt={(v) => `${v.toFixed(2)}`} onCommit={(v) => put("lineHeight", v, "行间距")} />
        </div>
      </Section>
      <Section title="颜色"><Swatches value={st.color} onPick={(c) => put("color", c || "#FFFFFF", "颜色")} /></Section>
      <Section title="描边">
        <Swatches allowNone value={st.stroke || ""} onPick={(c) => set({ style: { ...st, stroke: c, strokeWidth: c ? st.strokeWidth || 0.12 : st.strokeWidth } }, "描边")} />
        {st.stroke && <Slider label="粗细" value={st.strokeWidth || 0.12} min={0.02} max={0.4} reset={0.12} fmt={pct} onCommit={(v) => put("strokeWidth", v, "描边粗细")} />}
      </Section>
      <Section title="阴影">
        <Swatches allowNone value={st.shadow || ""} onPick={(c) => put("shadow", c, "阴影")} />
        {st.shadow && <Slider label="模糊" value={st.shadowBlur ?? 0.3} min={0} max={1} reset={0.3} fmt={pct} onCommit={(v) => put("shadowBlur", v, "阴影模糊")} />}
      </Section>
      <Section title="背景"><Swatches allowNone value={st.background && st.background.startsWith("#") ? st.background : st.background ? "#000000" : ""} onPick={(c) => put("background", c, "文字背景")} /></Section>
      <Section title="文字动画">
        <div className="chip-grid">
          {[["", "无"], ["pop", "弹出"], ["bounce", "弹跳"], ["fade", "渐显"], ["typewriter", "打字"], ["karaoke", "卡拉OK"]].map(([k, n]) => (
            <button key={k} className={(st.animation || "") === k ? "on" : ""} onClick={() => put("animation", k, "文字动画")}>{n}</button>
          ))}
        </div>
        {st.animation === "karaoke" && <div className="field" style={{ marginTop: 10 }}><label>高亮色</label><Swatches value={st.highlight || "#FF5FA2"} onPick={(c) => put("highlight", c || "#FF5FA2", "高亮色")} /></div>}
      </Section>
      <Section title="朗读" right={svc && <span className="tag">{svc.name}</span>}>
        <div className="row2">
          <select className="sel" value={voice} onChange={(e) => setVoice(e.target.value)}>
            {TTS_VOICES.map(([v, n]) => <option key={v} value={v}>{n}</option>)}
          </select>
          <button className="btn plan-apply" disabled={busy || !(clip.text || text).trim() || !svc} data-cut-entry="right.tts" data-feature-id={svc?.featureId} onClick={speak}>{busy ? <Pause /> : <Mic />} 文本朗读</button>
        </div>
        <p className="hint">生成的配音放在这段文字的起点，在音频轨上。</p>
      </Section>
    </>
  );
}

/* ───────────── 外框 ───────────── */

const TAB_SETS: Record<string, string[]> = {
  video: ["画面", "蒙版", "调色", "音频", "变速", "动画", "关键帧", "素材"],
  image: ["画面", "蒙版", "调色", "动画", "关键帧", "素材"],
  freeze: ["画面", "蒙版", "调色", "动画", "关键帧", "素材"],
  solid: ["画面", "蒙版", "调色", "动画", "关键帧"],
  audio: ["音频", "变速", "关键帧", "素材"],
  text: ["文字", "画面", "动画", "关键帧"],
  caption: ["文字", "画面", "动画", "关键帧"],
  effect: ["特效"],
};

function ClipHead({ clip }: { clip: Clip }) {
  const fps = useCut((s) => s.project?.fps || 30);
  const media = useCut((s) => (clip.mediaId ? s.project?.media.find((m) => m.id === clip.mediaId) : undefined));
  const name = clip.name || media?.name || (clip.kind === "text" || clip.kind === "caption" ? (clip.text || "").slice(0, 16) : "") || KIND_NAMES[clip.kind] || clip.kind;
  return (
    <header className="ins-h">
      <h3 title={name}>{name.replace(/\.(mp4|mov|m4v|mkv|webm|avi|ts|jpe?g|png|webp|bmp|gif)$/i, "")}</h3>
      <small title={`从 ${tc(clip.startUs, fps)} 开始，长 ${tc(clip.durationUs, fps)}`}>{KIND_NAMES[clip.kind] || clip.kind} · {(clip.durationUs / US).toFixed(1)} 秒</small>
    </header>
  );
}

/** 没选中片段时：草稿信息，名称可以直接改 */
function ProjectInfo() {
  const p = useCut(shownProject)!;
  const apply = useCut((s) => s.apply);
  const [name, setName] = useState(p.name);
  useEffect(() => setName(p.name), [p.name]);
  const helpKey = useKeys().of("help");
  const clips = p.tracks.reduce((n, t) => n + t.clips.length, 0);
  const endUs = p.tracks.reduce((m, t) => Math.max(m, ...t.clips.map((c) => c.startUs + c.durationUs)), 0);
  const rows: [string, string][] = [
    ["画幅", `${p.ratio === "original" ? "原始比例" : p.ratio} · ${p.width}×${p.height}`],
    ["帧率", `${p.fps} fps`],
    ["时长", endUs ? shortDur(endUs) : "还没有片段"],
    ["素材", `${p.media.length} 个`],
    ["片段", `${clips} 个，${p.tracks.length} 条轨道`],
    ["已自动保存", p.updatedAt ? ago(p.updatedAt) : "刚刚"],
  ];
  return (
    <div className="panel-body draft-info">
      <input className="ins-name" aria-label="草稿名称" value={name} onChange={(e) => setName(e.target.value)}
        onBlur={() => (name.trim() ? name !== p.name && apply([{ type: "set_project", args: { name: name.trim() } }], "重命名") : setName(p.name))}
        onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); }} />
      <dl className="draft-kv">{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
      <p className="hint">选中时间线上的片段，画面、声音、调色等参数会显示在这里。{helpKey ? <>按 <kbd>{helpKey}</kbd></> : "点时间线右上角的「?」"} 看全部快捷键。</p>
    </div>
  );
}

/** 特效轨上的特效片段：换特效（作用于它下面整个画面，时长在时间线上拖） */
function EffectFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const cur = clip.effects?.[0];
  return (
    <>
      <div className="lib-hint" style={{ marginBottom: 10 }}>作用于时间线上它下面的所有画面；拖两端改时长</div>
      <div className="preset-grid">
        {EFFECTS.map((f) => (
          <div key={f.id} className={`preset ${cur === f.id ? "on" : ""}`} onClick={() => cur !== f.id && set({ effects: [f.id], name: f.name }, "换特效")}>
            <div className={`sw fxsw fx-${f.id}`} />{f.name}
          </div>
        ))}
      </div>
    </>
  );
}

function MultiInspector({clips}:{clips: Clip[]}) {
  const apply=useCut(s=>s.apply);
  const text=clips.filter(c=>c.kind==="text" || c.kind==="caption");
  const video=clips.filter(c=>c.kind==="video" || c.kind==="image" || c.kind==="solid");
  const audio=clips.filter(c=>c.kind==="audio");
  const change=(group:Clip[],name:string,patch:(c:Clip)=>Record<string,unknown>)=>
    apply(group.map(c=>({type:"set_clip",args:{clipId:c.id,patch:patch(c)}})),"批量"+name);
  const updateText=(key:string,value:unknown)=>change(text,"文字样式",c=>({style:{...(c.style||{size:.055,color:"#ffffff"}),[key]:value}}));
  const volume=(group:Clip[])=><DbSlider value={group[0].volume??1} onCommit={v=>change(group,"音量",()=>({volume:v}))}/>;
  const position=(group:Clip[],key:"x"|"y"|"opacity"|"scale"|"rotation",label:string,min:number,max:number)=>
    <Slider label={label} min={min} max={max} step={key==="rotation"?1:.01} value={group[0].transform[key]} onCommit={v=>change(group,label,c=>({transform:{...c.transform,[key]:v}}))}/>;
  return <div className="panel-body multi-inspector">
    <small>按类型统一修改，保留各段内容。锁定轨道已排除。</small>
    {!!text.length && <><h4>文字与字幕 · {text.length}</h4>
      <Slider label="字号" min={.02} max={.2} step={.001} value={text[0].style?.size||.055} fmt={v=>String(Math.round(v*1000))} onCommit={v=>updateText("size",v)}/>
      <label>颜色 <input type="color" defaultValue={text[0].style?.color||"#ffffff"} onChange={e=>updateText("color",e.target.value)}/></label>
      <button className="btn" onClick={()=>updateText("bold",true)}>加粗</button>
      <button className="btn" onClick={()=>updateText("bold",false)}>常规</button>
      <select className="sel" aria-label="批量字体" value={text[0].style?.font||""} onChange={e=>updateText("font",e.target.value)}>{FONTS.map(([f,n])=><option key={f} value={f}>{n}</option>)}</select>
      {position(text,"x","位置 X",-1,1)}{position(text,"y","位置 Y",-1,1)}</>}
    {!!video.length && <><h4>画面 · {video.length}</h4>
      {position(video,"scale","缩放",.05,5)}{position(video,"opacity","不透明度",0,1)}
      {position(video,"rotation","旋转",-180,180)}{position(video,"x","位置 X",-1,1)}{position(video,"y","位置 Y",-1,1)}
      {video.some(c=>c.kind==="video")&&volume(video.filter(c=>c.kind==="video"))}</>}
    {!!audio.length && <><h4>音频 · {audio.length}</h4>{volume(audio)}
      {(["fadeInUs","fadeOutUs"] as const).map(k=><Slider key={k} label={k==="fadeInUs"?"淡入":"淡出"} min={0} max={5} step={.1} value={(audio[0][k]||0)/US}
        onCommit={v=>change(audio,"淡变",c=>({[k]:Math.min(Math.round(v*US),Math.floor(c.durationUs/2))}))}/>)}</>}
    {!text.length&&!video.length&&!audio.length&&<p>没有可批量调整的片段</p>}
  </div>;
}

/** 分组在界面上的名字；旧标签名还用来判断「改动过」 */
const GROUP_NAMES: Record<string, string> = { 音频: "声音", 素材: "素材信息" };
const OPEN_BY_DEFAULT = ["文字", "画面", "音频", "调色", "特效"];

export function Inspector() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  const sample = useSample();
  const hit = project && selection.length === 1 ? findClip(project, selection[0]) : undefined;
  const c = hit?.clip;
  const media = c?.mediaId ? project?.media.find((m) => m.id === c.mediaId) : undefined;
  const has = c ? TAB_SETS[c.kind] || ["画面"] : [];
  // 顺序照样板：文字 → 画面 → 声音 → 调色 → 其余。没有声音的视频不显示「声音」
  const groups = ["文字", "特效", "画面", "蒙版", "音频", "调色", "变速", "动画", "关键帧", "素材"].filter((t) => has.includes(t) && !(t === "音频" && c?.kind === "video" && media && !media.hasAudio));
  const mark = (t: string) =>
    !!c && ((t === "动画" && !!c.anim) || (t === "蒙版" && !!c.mask) || (t === "关键帧" && !!c.keyframes?.length) || (t === "变速" && (c.speed !== 1 || !!c.ramp || !!c.reversed)) ||
      (t === "调色" && !!c.grade && JSON.stringify({ ...DEFAULT_GRADE, ...c.grade }) !== JSON.stringify(DEFAULT_GRADE)) || (t === "音频" && (!!c.denoise || !!c.enhance || !!c.voice)));
  return (
    <section className="ins insp" aria-label="属性" style={sample}>
      {c ? (
        <>
          <ClipHead clip={c} />
          <div className="panel-body" key={c.id}>
            {groups.map((t) => (
              <Group key={t} title={GROUP_NAMES[t] || t} mark={mark(t)} open={OPEN_BY_DEFAULT.includes(t)}>
                {t === "画面" && <PictureFields clip={c} />}
                {t === "蒙版" && <MaskFields clip={c} />}
                {t === "调色" && <AdjustFields clip={c} />}
                {t === "音频" && <AudioFields clip={c} />}
                {t === "变速" && <SpeedFields clip={c} />}
                {t === "动画" && <AnimFields clip={c} />}
                {t === "关键帧" && <KeyframeFields clip={c} />}
                {t === "素材" && <MediaFields clip={c} />}
                {t === "文字" && <TextFields clip={c} />}
                {t === "特效" && <EffectFields clip={c} />}
              </Group>
            ))}
          </div>
        </>
      ) : selection.length > 1 && project ? (
        <>
          <header className="ins-h"><h3>已选 {selection.length} 个片段</h3></header>
          <MultiInspector key={selection.join(",")} clips={project.tracks.filter(t=>!t.locked).flatMap(t=>t.clips||[]).filter(c=>selection.includes(c.id))}/>
        </>
      ) : <ProjectInfo />}
    </section>
  );
}
