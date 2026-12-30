import { ChevronLeft, ChevronRight, Diamond, FolderOpen, Mic, Pause, RotateCcw, Rewind, Snowflake, Trash2 } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { findClip, useCut, shownProject } from "@/lib/store";
import type { Clip, ClipAnim, Grade, MediaDetail, RampPoint } from "@/lib/types";
import { ago, shortDur, tc, US } from "@/lib/util";
import { ColorDials } from "./ColorDials";
import { useSample } from "./Library";
import { EASES, normEase, normRampPoints, RAMP_NAMES, RAMP_PRESETS } from "./anim";
import { useKeys } from "./Shortcuts";
import { ANIM_COMBO, ANIM_IN, ANIM_OUT } from "./clipanim";
import { MaskFields } from "./mask/MaskFields";
import { AreaFields, AttachedList, EffectFields, TransitionFields } from "./fx/FxFields";
import { clipFx } from "@/lib/fx";
import { DEFAULT_GRADE, lookLevel, LOOKS, TRANSITIONS } from "./looks";
import { enterCompound, openUp } from "./compoundOps";
import { everyClip } from "@/lib/compound";
import { DbSlider, pct, secs, Section, signed, Slider, Swatches } from "./props/controls";
import { KeyButtons, KeyEase, KeyedSlider, OUT_OF_CLIP, PictureRows, PictureTools, VIS_PROPS } from "./props/Picture";
import { CaptionPlace } from "./props/CaptionPlace";
import { ScopeBar, StyleFields } from "./props/TextStyle";
import { keyAt, targetsOf, useTextScope, valueAt } from "./stage/edit";
import { isText, onStage } from "./stage/geometry";
import { liveClip, useLive, useLiveClip } from "./stage/live";
import { CaptionShift } from "./sound/CaptionShift";
import { clipSilent, mutePatch } from "./sound/clips";

/** 蒙版等分组共用的控件 */
export { KeyedSlider, Slider };

function useSetClip(clip: Clip) {
  const apply = useCut((s) => s.apply);
  return (patch: Record<string, unknown>, label: string) => apply([{ type: "set_clip", args: { clipId: clip.id, patch } }], label);
}

export function Toggle({ label, on, onChange, hint }: { label: string; on: boolean; onChange: (v: boolean) => void; hint?: string }) {
  return (
    <div className="field toggle-row">
      <label>{label}{hint && <small>{hint}</small>}</label>
      <button className={`switch ${on ? "on" : ""}`} role="switch" aria-checked={on} onClick={() => onChange(!on)}><i /></button>
    </div>
  );
}

function InspectorTabs({ items, active, mark, change }: {
  items: string[]; active: string; mark: (name: string) => boolean; change: (name: string) => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  const [bounds,setBounds] = useState({ left:false, right:false });
  const key = items.join("|");
  useEffect(() => {
    const node = list.current!;
    const update = () => setBounds({ left:node.scrollLeft > 1, right:node.scrollLeft + node.clientWidth < node.scrollWidth - 1 });
    const observer = new ResizeObserver(update);
    observer.observe(node);
    node.addEventListener("scroll", update);
    const wheel = (ev: WheelEvent) => {
      if (!ev.deltaY || node.scrollWidth <= node.clientWidth || ev.ctrlKey) return;
      ev.preventDefault(); node.scrollLeft += ev.deltaY;
    };
    node.addEventListener("wheel", wheel, { passive:false });
    update();
    return () => { observer.disconnect(); node.removeEventListener("scroll",update); node.removeEventListener("wheel",wheel); };
  }, [key]);
  useEffect(() => {
    list.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView({ inline:"nearest", block:"nearest" });
  }, [key,active]);
  function jump(i:number) {
    change(items[i]);
    list.current?.querySelectorAll("button")[i]?.focus();
  }
  return <div className="ins-categories">
    {bounds.left && <button type="button" aria-label="显示左侧属性" onClick={()=>{list.current!.scrollLeft-=155}}><ChevronLeft /></button>}
    <div ref={list} role="tablist" aria-label="片段属性">
      {items.map((t,i) => <button type="button" key={t} id={`ins-cat-${i}`} role="tab" aria-controls="ins-content"
        tabIndex={t===active ? 0 : -1} aria-selected={active===t} onClick={()=>change(t)}
        onKeyDown={e=>{
          const n = items.length;
          const index = ({ ArrowLeft:(i+n-1)%n, ArrowRight:(i+1)%n, Home:0, End:n-1 } as Record<string,number>)[e.key];
          if (index!==undefined) {e.preventDefault();e.stopPropagation();jump(index);}
        }}>{GROUP_NAMES[t] || t}{mark(t) && <i className="dot" aria-label="改动过"/>}</button>)}
    </div>
    {bounds.right && <button type="button" aria-label="显示右侧属性" onClick={()=>{list.current!.scrollLeft+=155}}><ChevronRight /></button>}
  </div>;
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

/* ───────────── 画面 ───────────── */

const BLENDS: [string, string][] = [["", "正常"], ["multiply", "正片叠底"], ["screen", "滤色"], ["overlay", "叠加"], ["lighten", "变亮"], ["darken", "变暗"], ["add", "线性减淡"]];
const hasPicture = (c: Clip) => c.kind === "video" || c.kind === "image" || c.kind === "freeze" || c.kind === "compound";

function PictureFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const keyed = (clip.keyframes || []).some((k) => (VIS_PROPS as string[]).includes(k.property));
  const all = targetsOf(useCut((s) => s.project), clip).length;
  useTextScope();
  const crop = clip.crop || { l: 0, t: 0, r: 0, b: 0 };
  const putCrop = (k: keyof typeof crop, v: number) => set({ crop: { [k]: v } }, "裁剪"); // 引擎按项合并
  const bg = clip.background;
  return (
    <>
      {all > 1 && <p className="hint scope-note">这里的改动会同时用到同轨道 {all} 条</p>}
      <div className="keyed">
        <PictureRows clips={[clip]} />
        {(clip.kind === "video" || clip.kind === "compound") && !normRampPoints(clip.ramp) && <Slider label="速度" value={clip.speed} min={0.1} max={10} step={0.05} reset={1} log fmt={(v) => `${v.toFixed(2)}×`} onCommit={(v) => set({ speed: v }, "变速")} />}
      </div>
      <PictureTools clips={[clip]}>
        {keyed && <button type="button" className="link" title="清除画面关键帧" onClick={() => set({ keyframes: (clip.keyframes || []).filter((k) => !(VIS_PROPS as string[]).includes(k.property)) }, "清除关键帧")}>清除关键帧</button>}
      </PictureTools>
      <More label={hasPicture(clip) ? "混合、裁剪、背景" : "混合模式"} open={!!(clip.blend || clip.crop || bg)}>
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
  const put = (patch: Partial<Grade>, label: string) => set({ grade: clip.grade ? patch : { ...DEFAULT_GRADE, ...patch } }, label); // 引擎按项合并
  const basic: [keyof Grade, string][] = [["exposure", "曝光"], ["contrast", "对比度"], ["saturation", "饱和度"]];
  const color: [keyof Grade, string][] = [["temperature", "色温"], ["tint", "色调"]];
  const row = ([k, name]: [keyof Grade, string]) => <Slider key={k} label={name} value={(g[k] as number) || 0} min={-1} max={1} fmt={signed} onCommit={(v) => put({ [k]: v }, name)} />;
  return (
    <>
      <ColorDials grade={g} onChange={put} level={(k, name) => row([k, name])} />
      {basic.map(row)}
      {color.map(row)}
      <More label="滤镜、柔肤、锐化、暗角">
        <div className="look-grid">
          <button className={`look ${!g.look ? "on" : ""}`} onClick={() => put({ look: "" }, "取消滤镜")}><i /><span>原图</span></button>
          {LOOKS.map((l) => (
            <button key={l.id} className={`look ${g.look === l.id ? "on" : ""}`} onClick={() => put({ look: l.id, intensity: g.look ? lookLevel(g) : 1, lookMix: true }, `滤镜·${l.name}`)}>
              <i style={{ filter: l.css }} /><span>{l.name}</span>
            </button>
          ))}
        </div>
        {g.look && <Slider label="强度" value={lookLevel(g)} min={0} max={1} fmt={pct} reset={1} onCommit={(v) => put({ intensity: v, lookMix: true }, "滤镜强度")} />}
        <Slider label="柔肤" value={g.beauty || 0} min={0} max={1} fmt={pct} onCommit={(v) => put({ beauty: v }, "柔肤")} />
        <Slider label="锐化" value={g.sharpen || 0} min={0} max={1} fmt={pct} onCommit={(v) => put({ sharpen: v }, "锐化")} />
        <Slider label="暗角" value={g.vignette || 0} min={0} max={1} fmt={pct} onCommit={(v) => put({ vignette: v }, "暗角")} />
        <button className="btn" onClick={() => set({ grade: DEFAULT_GRADE }, "重置调色")}><RotateCcw /> 重置调色</button>
      </More>
    </>
  );
}

/* ───────────── 音频 ───────────── */

const VOICES: [string, string][] = [["", "原声"], ["chipmunk", "花栗鼠"], ["deep", "大叔"], ["robot", "机器人"], ["echo", "回声"]];

/** 音量：打了关键帧就改播放头处的那个，否则改整段 */
function VolumeRow({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const apply = useCut((s) => s.apply), t = useCut((s) => s.playheadUs), fps = useCut((s) => s.project?.fps || 30);
  const { keys, at, local, inRange } = keyAt(clip, "volume", t, fps), value = valueAt(clip, "volume", t);
  const commit = (v: number) => keys.length
    ? apply([{ type: "add_keyframe", args: { clipId: clip.id, property: "volume", atUs: at ? at.atUs : local, value: v, ease: at?.ease ?? "" } }], "音量关键帧")
    : set({ volume: v }, "音量");
  return <DbSlider value={value} onCommit={commit} disabled={keys.length && !inRange ? OUT_OF_CLIP : undefined}
    tail={<KeyButtons clip={clip} prop="volume" label="音量" value={value} />} below={<KeyEase clip={clip} prop="volume" label="音量" />} />;
}

function AudioFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const maxFade = Math.min(10, clip.durationUs / US / 2);
  return (
    <div className="keyed">
      <VolumeRow clip={clip} />
      <Slider label="淡入" value={(clip.fadeInUs || 0) / US} min={0} max={maxFade} step={0.1} fmt={secs} onCommit={(v) => set({ fadeInUs: Math.round(v * US) }, "淡入")} />
      <Slider label="淡出" value={(clip.fadeOutUs || 0) / US} min={0} max={maxFade} step={0.1} fmt={secs} onCommit={(v) => set({ fadeOutUs: Math.round(v * US) }, "淡出")} />
      <Toggle label="静音" on={clipSilent(clip)} onChange={(v) => set(mutePatch(clip, v), v ? "静音" : "取消静音")} />
      <More label="降噪、变声">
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
    </div>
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
  const canFreeze = clip.kind === "video" || clip.kind === "compound";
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
          <button className={`btn ${clip.reversed ? "on" : ""}`} onClick={() => set({ reversed: !clip.reversed }, "倒放")}><Rewind /> 倒放</button>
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
const propName = (c: Clip, p: string) => (c.kind === "effect" ? (PROP_NAMES[p] || p).replace("蒙版", "区域") : PROP_NAMES[p] || p);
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
        <small>在{clip.kind === "effect" ? "「区域」" : "「画面」或「声音」"}里点参数后面的 ◆，就会在播放头位置打一个关键帧。</small>
      </div>
    );
  }
  const local = playhead - clip.startUs;
  return (
    <>
      {props.map((p) => {
        const ks = keys.filter((k) => k.property === p).sort((a, b) => a.atUs - b.atUs);
        return (
          <Section key={p} title={`${propName(clip, p)} · ${ks.length}`}
            right={<button className="link" onClick={() => apply([{ type: "delete_keyframes", args: { clipId: clip.id, property: p } }], `清除${propName(clip, p)}关键帧`)}>全部删除</button>}>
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
const KIND_NAMES: Record<string, string> = { video: "视频", audio: "音频", image: "图片", freeze: "定格", solid: "色块", text: "文字", caption: "字幕", effect: "特效", transition: "转场", compound: "复合片段" };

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

const TTS_VOICES: [string, string][] = [["", "默认"], ["nova", "温柔女声"], ["shimmer", "活力女声"], ["alloy", "中性"], ["onyx", "沉稳男声"], ["echo", "清亮男声"], ["fable", "讲故事"]];

function TextFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const catalog = useCut((s) => s.catalog);
  const runAI = useCut((s) => s.runAI);
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  const [text, setText] = useState(clip.text || "");
  const [voice, setVoice] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => setText(clip.text || ""), [clip.id, clip.text]);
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
  useTextScope();
  const onto = targetsOf(useCut((s) => s.project), clip);
  return (
    <>
      <div className="field">
        <textarea className="txt" value={text} onChange={(e) => setText(e.target.value)} onBlur={() => text !== clip.text && set({ text }, "改文字")} />
      </div>
      <CaptionPlace clip={clip} />
      <ScopeBar clip={clip} />
      <StyleFields show={[clip]} onto={onto} />
      <CaptionShift clips={[clip]} />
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
  compound: ["复合片段", "画面", "蒙版", "调色", "音频", "变速", "动画", "关键帧"],
  audio: ["音频", "变速", "关键帧", "素材"],
  text: ["文字", "画面", "动画", "关键帧"],
  caption: ["文字", "画面", "动画", "关键帧"],
  effect: ["特效", "区域", "关键帧"],
  transition: ["转场"],
};

function ClipHead({ clip }: { clip: Clip }) {
  const fps = useCut((s) => s.project?.fps || 30);
  const media = useCut((s) => (clip.mediaId ? s.project?.media.find((m) => m.id === clip.mediaId) : undefined));
  // 同一个素材切开的几段名字一样，写明是第几段
  const nth = useCut((s) => { const on = findClip(s.project, clip.id), all = on?.track.clips; return all && all.length > 1 && on.clip.kind !== "transition" && !on.clip.host && !["text", "caption", "effect"].includes(clip.kind) ? [...all].sort((a, b) => a.startUs - b.startUs).findIndex((c) => c.id === clip.id) + 1 : 0; });
  const lead = clip.kind === "transition" ? TRANSITIONS.find((x) => x.id === clip.host?.transitionIn?.kind)?.name : undefined;
  const name = lead || clip.name || media?.name || (clip.kind === "text" || clip.kind === "caption" ? (clip.text || "").slice(0, 16) : "") || KIND_NAMES[clip.kind] || clip.kind;
  return (
    <header className="ins-h">
      <h3 title={name}>{name.replace(/\.(mp4|mov|m4v|mkv|webm|avi|ts|jpe?g|png|webp|bmp|gif)$/i, "")}</h3>
      <small title={`从 ${tc(clip.startUs, fps)} 开始，长 ${tc(clip.durationUs, fps)}`}>{KIND_NAMES[clip.kind] || clip.kind}{nth > 0 && ` · 第 ${nth} 段`} · {(clip.durationUs / US).toFixed(1)} 秒</small>
    </header>
  );
}

/** 没选中片段时：草稿信息，名称可以直接改 */
function ProjectInfo() {
  const p = useCut(shownProject)!;
  const apply = useCut((s) => s.apply);
  const [name, setName] = useState(p.name);
  useEffect(() => setName(p.name), [p.name]);
  const inside = useCut((s) => s.inside.length > 0);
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
      {inside ? <header className="ins-h"><h3>复合片段里面</h3></header> : <input className="ins-name" aria-label="草稿名称" value={name} onChange={(e) => setName(e.target.value)}
        onBlur={() => (name.trim() ? name !== p.name && apply([{ type: "set_project", args: { name: name.trim() } }], "重命名") : setName(p.name))}
        onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); }} />}
      <dl className="draft-kv">{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
      <p className="hint">选中时间线上的片段，画面、声音、调色等参数会显示在这里。{helpKey ? <>按 <kbd>{helpKey}</kbd></> : "点时间线右上角的「?」"} 看全部快捷键。</p>
    </div>
  );
}

/** 复合片段：改名、进去、解除 */
function CompoundFields({ clip }: { clip: Clip }) {
  const set = useSetClip(clip);
  const [name, setName] = useState(clip.name || "");
  useEffect(() => setName(clip.name || ""), [clip.name]);
  const n = clip.compound ? [...everyClip(clip.compound.tracks)].filter((x) => x.clip.kind !== "compound").length : 0;
  return (
    <>
      <label className="cmp-name"><span>名字</span>
        <input aria-label="复合片段的名字" value={name} onChange={(e) => setName(e.target.value)} onBlur={() => (name.trim() ? name.trim() !== clip.name && void set({ name: name.trim() }, "重命名") : setName(clip.name || ""))}
          onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") { setName(clip.name || ""); requestAnimationFrame(() => (document.activeElement as HTMLElement | null)?.blur()); } }} />
      </label>
      <p className="hint">里面有 {n} 段、{clip.compound?.tracks.filter((t) => t.clips.length).length || 0} 条轨道。双击时间线上的它也能进去。</p>
      <div className="btn-row">
        <button type="button" className="btn" onClick={() => enterCompound(clip.id)}>进去修改</button>
        <button type="button" className="btn" onClick={() => void openUp([clip.id])}>解除</button>
      </div>
    </>
  );
}

function MultiInspector({clips: saved}:{clips: Clip[]}) {
  const now=useLive(), clips=saved.map(c=>liveClip(c,now)); // 在时间线上一起拖时，数值跟着走
  const apply=useCut(s=>s.apply);
  const text=clips.filter(isText);
  const video=clips.filter(c=>onStage(c) && !isText(c));
  const audio=clips.filter(c=>c.kind==="audio"), sound=clips.filter(c=>c.kind==="video"||c.kind==="compound");
  const change=(group:Clip[],name:string,patch:(c:Clip)=>Record<string,unknown>)=>
    apply(group.map(c=>({type:"set_clip",args:{clipId:c.id,patch:patch(c)}})),"批量"+name);
  const mixed=(group:Clip[],of:(c:Clip)=>unknown)=>group.some(c=>of(c)!==of(group[0]));
  const volume=(group:Clip[])=><DbSlider value={group[0].volume??1} mixed={mixed(group,c=>c.volume??1)} onCommit={v=>change(group,"音量",()=>({volume:v}))}/>;
  return <div className="panel-body multi-inspector">
    <small>按类型统一修改，只改动过的那一项会写进去。锁定轨道已排除。</small>
    {!!text.length && <><h4>文字与字幕 · {text.length}</h4>
      <CaptionPlace clip={text[0]}/>
      <StyleFields show={text} onto={text}/>
      <CaptionShift clips={text}/>
      <Section title="画面"><PictureRows clips={text}/><PictureTools clips={text}/></Section></>}
    {!!video.length && <><h4>画面 · {video.length}</h4>
      <PictureRows clips={video}/><PictureTools clips={video}/>
      {!!sound.length&&volume(sound)}</>}
    {!!audio.length && <><h4>音频 · {audio.length}</h4>{volume(audio)}
      {(["fadeInUs","fadeOutUs"] as const).map(k=><Slider key={k} label={k==="fadeInUs"?"淡入":"淡出"} min={0} max={5} step={.1} fmt={secs} value={(audio[0][k]||0)/US} mixed={mixed(audio,c=>c[k]||0)}
        onCommit={v=>change(audio,"淡变",c=>({[k]:Math.min(Math.round(v*US),Math.floor(c.durationUs/2))}))}/>)}</>}
    {!text.length&&!video.length&&!audio.length&&<p>没有可批量调整的片段</p>}
  </div>;
}

/** 分组在界面上的名字；旧标签名还用来判断「改动过」 */
const GROUP_NAMES: Record<string, string> = { 音频: "声音", 素材: "素材信息" };
const OPEN_BY_DEFAULT = ["复合片段", "文字", "画面", "音频", "调色", "特效", "区域", "转场", "片段特效"];

export function Inspector() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  const sample = useSample();
  const picked = new Set(selection);
  const hit = project && selection.length === 1 ? findClip(project, selection[0]) : undefined;
  const c = useLiveClip(hit?.clip); // 在画面上拖动时，数值跟着走
  const media = c?.mediaId ? project?.media.find((m) => m.id === c.mediaId) : undefined;
  const strip = c?.kind === "effect" ? c.effects?.[0] : undefined, fx = c && c.kind !== "effect" && c.kind !== "transition" ? clipFx(c).length : 0;
  // 纯声音的复合片段放在声音轨，没有画面可调
  const has = !c ? [] : c.kind === "compound" && hit?.track.kind === "audio" ? ["复合片段", "音频", "变速", "关键帧"] : [...(TAB_SETS[c.kind] || ["画面"]), ...(strip === "adjust" ? ["调色"] : []), ...(fx ? ["片段特效"] : [])];
  // 顺序照样板：文字 → 画面 → 声音 → 调色 → 其余。没有声音的视频不显示「声音」
  const groups = ["复合片段", "文字", "转场", "特效", "区域", "画面", "片段特效", "蒙版", "音频", "调色", "变速", "动画", "关键帧", "素材"].filter((t) => has.includes(t) && !(t === "音频" && c?.kind === "video" && media && !media.hasAudio));
  const [category, setCategory] = useState("");
  const current = groups.includes(category) ? category : (groups.find(g => OPEN_BY_DEFAULT.includes(g)) || groups[0]);
  const mark = (t: string) =>
    !!c && ((t === "动画" && !!c.anim) || ((t === "蒙版" || t === "区域") && !!c.mask) || (t === "关键帧" && !!c.keyframes?.length) || (t === "变速" && (c.speed !== 1 || !!c.ramp || !!c.reversed)) ||
      (t === "调色" && !!c.grade && JSON.stringify({ ...DEFAULT_GRADE, ...c.grade }) !== JSON.stringify(DEFAULT_GRADE)) || (t === "音频" && (!!c.denoise || !!c.enhance || !!c.voice)));
  return (
    <section className="ins insp" aria-label="属性" style={sample}>
      {c ? (
        <>
          <InspectorTabs items={groups} active={current} mark={mark} change={setCategory} />
          <ClipHead clip={c} />
          <div className="panel-body" key={c.id + current} role="tabpanel" id="ins-content" aria-labelledby={`ins-cat-${groups.indexOf(current)}`}>
            {[current].map((t) => (
              <section className="grp is-open" data-group={GROUP_NAMES[t] || t} key={t}><div className="grp__b">
                {t === "复合片段" && <CompoundFields clip={c} />}
                {t === "画面" && <PictureFields clip={c} />}
                {t === "蒙版" && <MaskFields clip={c} />}
                {t === "调色" && <AdjustFields clip={c} />}
                {t === "音频" && <AudioFields clip={c} />}
                {t === "变速" && <SpeedFields clip={c} />}
                {t === "动画" && <AnimFields clip={c} />}
                {t === "关键帧" && <KeyframeFields clip={c} />}
                {t === "素材" && <MediaFields clip={c} />}
                {t === "文字" && <TextFields clip={c} />}
                {t === "特效" && <EffectFields clip={c} track={hit!.track} />}
                {t === "区域" && <AreaFields clip={c} />}
                {t === "转场" && <TransitionFields clip={c} />}
                {t === "片段特效" && <AttachedList clip={c} />}
              </div></section>
            ))}
          </div>
        </>
      ) : selection.length > 1 && project ? (
        <>
          <header className="ins-h"><h3>已选 {selection.length} 个片段</h3></header>
          <MultiInspector key={selection.join(",")} clips={project.tracks.filter(t=>!t.locked).flatMap(t=>t.clips||[]).filter(c=>picked.has(c.id))}/>
        </>
      ) : <ProjectInfo />}
    </section>
  );
}
