import { Ban, Contrast, RotateCcw, Trash2 } from "lucide-react";
import { useEffect } from "react";
import { useCut } from "@/lib/store";
import type { Clip, Mask } from "@/lib/types";
import { Toggle } from "../Inspector";
import { Slider } from "../props/controls";
import { KeyedSlider } from "../props/Picture";
import { commitLive, setLive } from "../stage/live";
import { useMaskEdit, withDraft } from "./edit";
import { MASK_FIELD, MASK_SHAPES } from "./shape";
import { ShapeIcon } from "./ShapeIcon";
import "./mask.css";

const pct = (v: number) => `${Math.round(v * 100)}%`;
const signed = (v: number) => `${v > 0 ? "+" : ""}${Math.round(v * 100)}`;
const deg = (v: number) => `${Math.round(v)}°`;

const setter = (clip: Clip) => (mask: Partial<Mask> | null, label: string) => commitLive([{ type: "set_clip", args: { clipId: clip.id, patch: { mask } } }], label);

/** 形状的大小、羽化、位置、旋转、反转。蒙版和特效的作用区域共用，noun 是撤销记录里的叫法 */
export function MaskParams({ clip: saved, noun }: { clip: Clip; noun: "蒙版" | "区域" }) {
  const apply = useCut((s) => s.apply);
  const { draft, handles } = useMaskEdit();
  const clip = withDraft(saved, draft), m = clip.mask!, set = setter(clip), area = noun === "区域";
  const row = (prop: string, label: string, o: { min: number; max: number; step?: number; fmt: (v: number) => string; reset?: number; log?: boolean }) => (
    <KeyedSlider clip={clip} prop={prop} label={label} {...o} onStatic={(v) => set({ [MASK_FIELD[prop]]: v }, `${noun}${label}`)} live={(v) => ({ mask: { ...m, [MASK_FIELD[prop]]: v } })} />
  );
  const size = { min: 0.05, max: 4, fmt: pct, reset: 0.5, log: true };
  return (
        <>
          {m.shape === "rect" && row("maskW", "宽", size)}
          {(m.shape === "rect" || m.shape === "mirror") && row("maskH", "高", size)}
          {["circle", "heart", "star"].includes(m.shape) && row("maskH", "大小", size)}
          {m.shape === "mirror" && !!m.w && row("maskW", "宽", size)}
          {m.shape === "mirror" && <Toggle label="两端不限" on={!m.w} onChange={(v) => set({ w: v ? 0 : 0.5 }, v ? "镜面两端不限" : "镜面宽度")} />}
          {row("maskFeather", "羽化", { min: 0, max: 1, fmt: pct })}
          {m.shape === "rect" && <Slider label="圆角" value={m.round || 0} min={0} max={1} fmt={pct} onLive={(v) => setLive({ [clip.id]: { mask: { ...m, round: v } } })} onCommit={(v) => set({ round: v }, `${noun}圆角`)} />}
          {row("maskX", "位置 X", { min: -2, max: 2, fmt: signed })}
          {row("maskY", "位置 Y", { min: -2, max: 2, fmt: signed })}
          {row("maskRotation", "旋转", { min: -180, max: 180, step: 1, fmt: deg })}
          <div className="btn-row mask-acts">
            <button type="button" className={`btn ${m.invert ? "on" : ""}`} aria-pressed={!!m.invert} onClick={() => set({ invert: !m.invert }, m.invert ? `取消反转${noun}` : `反转${noun}`)}><Contrast /> {area ? "反选" : "反转"}</button>
            <button type="button" className="btn" title="形状不变，参数恢复默认，去掉关键帧" onClick={() => void apply([
              { type: "set_clip", args: { clipId: clip.id, patch: { mask: null } } },
              { type: "set_clip", args: { clipId: clip.id, patch: { mask: { shape: m.shape } } } }], `重置${noun}`)}><RotateCcw /> 重置</button>
            <button type="button" className="btn" onClick={() => set(null, area ? "作用于整个画面" : "清除蒙版")}><Trash2 /> 清除</button>
          </div>
          <Toggle label="在画面上拖动" on={handles} onChange={(v) => useMaskEdit.setState({ handles: v })} />
        </>
  );
}

/** 属性栏「蒙版」分组 */
export function MaskFields({ clip: saved }: { clip: Clip }) {
  const draft = useMaskEdit((s) => s.draft);
  const clip = withDraft(saved, draft);
  const m = clip.mask;
  // 分组展开时，画面上出现手柄
  useEffect(() => {
    useMaskEdit.setState({ clipId: clip.id });
    return () => useMaskEdit.setState({ clipId: undefined, draft: undefined });
  }, [clip.id]);
  const set = setter(clip);
  return (
    <div className="mask-fields keyed">
      <div className="mask-shapes" role="group" aria-label="蒙版形状">
        <button type="button" className={m ? "" : "on"} aria-pressed={!m} onClick={() => m && set(null, "清除蒙版")}><Ban /><span>无</span></button>
        {MASK_SHAPES.map((s) => (
          <button type="button" key={s.id} className={m?.shape === s.id ? "on" : ""} aria-pressed={m?.shape === s.id} onClick={() => m?.shape !== s.id && set({ shape: s.id }, `${s.name}蒙版`)}>
            <ShapeIcon shape={s.id} /><span>{s.name}</span>
          </button>
        ))}
      </div>
      {m ? <MaskParams clip={saved} noun="蒙版" /> : <p className="hint">只露出画面的一部分，其余透出下层画面。</p>}
    </div>
  );
}

