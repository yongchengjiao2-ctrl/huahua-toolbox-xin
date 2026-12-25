// 「画面」里直接看得到的一组：缩放、位置、旋转、不透明度，转 90°、翻转、倒放、九宫格对齐。单选和多选共用。
import { ChevronLeft, ChevronRight, Diamond, FlipHorizontal, FlipVertical, RefreshCcw, Rewind, RotateCcw, RotateCw } from "lucide-react";
import type { ReactNode } from "react";
import { useCut } from "@/lib/store";
import type { Clip } from "@/lib/types";
import { US } from "@/lib/util";
import { EASES, normEase, propKeys } from "../anim";
import { commitEdit, editPicture, keyAt, type PicProp, targetsOf, useTextScope, valueAt } from "../stage/edit";
import { alignTo } from "../stage/geometry";
import { type ClipPatch, commitLive, setLive } from "../stage/live";
import { deg, pct, signed, Slider } from "./controls";

export const VIS_PROPS: PicProp[] = ["x", "y", "scale", "rotation", "opacity"];
export const OUT_OF_CLIP = "播放头不在片段内，移进来才能改关键帧";
const ROWS: { prop: PicProp; label: string; min: number; max: number; step?: number; reset?: number; log?: boolean; fmt: (v: number) => string }[] = [
  { prop: "scale", label: "缩放", min: 0.05, max: 4, reset: 1, log: true, fmt: pct },
  { prop: "x", label: "位置 X", min: -2, max: 2, fmt: signed },
  { prop: "y", label: "位置 Y", min: -2, max: 2, fmt: signed },
  { prop: "rotation", label: "旋转", min: -180, max: 180, step: 1, fmt: deg },
  { prop: "opacity", label: "不透明度", min: 0, max: 1, reset: 1, fmt: pct },
];

/** 参数后面的关键帧按钮：◆ 在播放头处添加或删除，‹ › 跳到上一个、下一个 */
export function KeyButtons({ clip, prop, label, value }: { clip: Clip; prop: string; label: string; value: number }) {
  const t = useCut((s) => s.playheadUs), fps = useCut((s) => s.project?.fps || 30);
  const { apply, seek } = useCut.getState();
  const { keys, at, local, inRange } = keyAt(clip, prop, t, fps), here = t - clip.startUs, near = US / fps / 2;
  const prev = keys.filter((k) => k.atUs < here - near).at(-1), next = keys.find((k) => k.atUs > here + near);
  const go = (k?: { atUs: number }) => { if (!k) return; seek(clip.startUs + k.atUs); window.dispatchEvent(new Event("cut-show-playhead")); };
  const toggle = () => apply([at
    ? { type: "delete_keyframes", args: { clipId: clip.id, property: prop, atUs: at.atUs } }
    : { type: "add_keyframe", args: { clipId: clip.id, property: prop, atUs: local, value, ease: "" } }], `${at ? "删除" : ""}${label}关键帧`);
  return (
    <span className={`kfs${keys.length ? " has" : ""}`}>
      <button type="button" className="kfs__go" disabled={!prev} title="上一个关键帧" aria-label={`${label}：上一个关键帧`} onClick={() => go(prev)}><ChevronLeft /></button>
      <button type="button" className={`kf-btn ${at ? "on" : keys.length ? "has" : ""}`} disabled={!inRange} aria-pressed={!!at} aria-label={`${label}${at ? "：删除关键帧" : "：添加关键帧"}`} title={at ? "删除这一帧的关键帧" : inRange ? "在播放头处添加关键帧" : "播放头不在片段内"} onClick={toggle}><Diamond /></button>
      <button type="button" className="kfs__go" disabled={!next} title="下一个关键帧" aria-label={`${label}：下一个关键帧`} onClick={() => go(next)}><ChevronRight /></button>
    </span>
  );
}
/** 播放头正好在关键帧上时，下面多一行缓动 */
export function KeyEase({ clip, prop, label }: { clip: Clip; prop: string; label: string }) {
  const t = useCut((s) => s.playheadUs), fps = useCut((s) => s.project?.fps || 30), { at } = keyAt(clip, prop, t, fps);
  return at ? (
    <select className="sel kf-ease" aria-label={`${label}到下一关键帧的缓动`} value={normEase(at.ease)} title="到下一关键帧的缓动"
      onChange={(e) => useCut.getState().apply([{ type: "add_keyframe", args: { clipId: clip.id, property: prop, atUs: at.atUs, value: at.value, ease: e.target.value } }], `${label}缓动`)}>
      {EASES.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
    </select>
  ) : null;
}

/**
 * 一条片段上可以打关键帧的参数（蒙版等）：已有关键帧时改播放头处的那个，否则交给 onStatic 改固定值（用 commitLive 提交）。
 * live 给出拖动时临时显示的改动；有关键帧时不用管，这里自己算。
 */
export function KeyedSlider({ clip, prop, label, min = 0, max = 1, step, fmt, reset, log, onStatic, live }: {
  clip: Clip; prop: string; label: string; min?: number; max?: number; step?: number; fmt?: (v: number) => string; reset?: number; log?: boolean; onStatic: (v: number) => unknown; live?: (v: number) => ClipPatch;
}) {
  const t = useCut((s) => s.playheadUs), fps = useCut((s) => s.project?.fps || 30), { keys, at, local, inRange } = keyAt(clip, prop, t, fps), value = valueAt(clip, prop, t);
  const key = (v: number) => ({ atUs: at?.atUs ?? local, property: prop, value: v, ease: at?.ease ?? "" });
  return (
    <Slider label={label} value={value} min={min} max={max} step={step} fmt={fmt} reset={reset} log={log} disabled={keys.length && !inRange ? OUT_OF_CLIP : undefined}
      onLive={(v) => { const k = key(v); setLive({ [clip.id]: keys.length ? { keyframes: [...(clip.keyframes || []).filter((x) => x.property !== prop || x.atUs !== k.atUs), k] } : live?.(v) || {} }); }}
      onCommit={(v) => (keys.length ? commitLive([{ type: "add_keyframe", args: { clipId: clip.id, ...key(v) } }], `${label}关键帧`) : onStatic(v))}
      tail={<KeyButtons clip={clip} prop={prop} label={label} value={value} />} below={<KeyEase clip={clip} prop={prop} label={label} />} />
  );
}

/** clips 多于一条时是批量：数值不同显示「多个值」 */
export function PictureRows({ clips, only }: { clips: Clip[]; only?: PicProp[] }) {
  const t = useCut((s) => s.playheadUs), p = useCut((s) => s.project), fps = p?.fps || 30;
  useTextScope();
  const main = clips[0], many = clips.length > 1, onto = many ? clips : targetsOf(p, main);
  return (
    <>
      {ROWS.filter((r) => !only || only.includes(r.prop)).map(({ prop, label, ...r }) => {
        const value = valueAt(main, prop, t);
        const make = (v: number) => editPicture(main, onto, { [prop]: v }, t, fps);
        const k = keyAt(main, prop, t, fps);
        // 旋转可以转过一整圈，位置可以拖得更远：滑条范围跟着放宽，按箭头不会跳回来
        const wide = r.min < 0 ? Math.max(r.max, ...k.keys.map((x) => Math.abs(x.value)), Math.abs(value)) : 0;
        return (
          <Slider key={prop} label={label} {...r} {...(wide > r.max && { min: -wide, max: wide })} value={value} mixed={many && clips.some((c) => valueAt(c, prop, t) !== valueAt(main, prop, t))}
            disabled={k.keys.length && !k.inRange ? OUT_OF_CLIP : undefined}
            onLive={(v) => setLive(make(v).patches)} onCommit={(v) => commitEdit(make(v), label)}
            tail={many ? undefined : <KeyButtons clip={main} prop={prop} label={label} value={value} />} below={many ? undefined : <KeyEase clip={main} prop={prop} label={label} />} />
        );
      })}
    </>
  );
}

const turn = (v: number) => { const x = ((((v + 180) % 360) + 360) % 360) - 180; return x === -180 ? 180 : x; };
/** 静态的角度收进 −180..180；打了关键帧的不收，不然会倒着转一圈 */
export const tidyAngle = (c: Clip, v: number) => (propKeys(c, "rotation").length ? v : turn(v));

const SPOTS = [["左上", -1, -1], ["靠上", 0, -1], ["右上", 1, -1], ["靠左", -1, 0], ["正中", 0, 0], ["靠右", 1, 0], ["左下", -1, 1], ["靠下", 0, 1], ["右下", 1, 1]] as const;

export function PictureTools({ clips, children }: { clips: Clip[]; children?: ReactNode }) {
  const t = useCut((s) => s.playheadUs), p = useCut((s) => s.project)!, fps = p.fps || 30;
  useTextScope();
  const main = clips[0], onto = clips.length > 1 ? clips : targetsOf(p, main), videos = onto.filter((c) => c.kind === "video" || c.kind === "compound");
  const spin = (by: number) => commitEdit(editPicture(main, onto, (c) => ({ rotation: tidyAngle(c, valueAt(c, "rotation", t) + by) }), t, fps), by > 0 ? "右转 90°" : "左转 90°");
  const flip = (k: "flipX" | "flipY", label: string) => commitLive(onto.map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: { transform: { [k]: !main.transform[k] } } } })), label);
  const align = (col: -1 | 0 | 1, row: -1 | 0 | 1, name: string) => commitEdit(editPicture(main, onto, (c) => {
    const at = Math.max(c.startUs, Math.min(c.startUs + c.durationUs - 1, t)), d = alignTo(c, at, p, col, row);
    return { x: +(valueAt(c, "x", at) + d.dx).toFixed(4), y: +(valueAt(c, "y", at) + d.dy).toFixed(4) };
  }, t, fps), `对齐·${name}`);
  const reset = () => commitLive(onto.map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: { transform: { x: 0, y: 0, scale: 1, rotation: 0, flipX: false, flipY: false }, keyframes: (c.keyframes || []).filter((k) => !["x", "y", "scale", "rotation"].includes(k.property)) } } })), "重置位置");
  const backwards = videos.length > 0 && videos.every((c) => c.reversed);
  return (
    <div className="pic-tools">
      <div className="pic-acts">
        <button type="button" title="向左转 90°" onClick={() => spin(-90)}><RotateCcw /><span>左转 90°</span></button>
        <button type="button" title="向右转 90°" onClick={() => spin(90)}><RotateCw /><span>右转 90°</span></button>
        <button type="button" className={main.transform.flipX ? "on" : ""} aria-pressed={!!main.transform.flipX} title="左右翻转" onClick={() => flip("flipX", "水平翻转")}><FlipHorizontal /><span>水平翻转</span></button>
        <button type="button" className={main.transform.flipY ? "on" : ""} aria-pressed={!!main.transform.flipY} title="上下翻转" onClick={() => flip("flipY", "垂直翻转")}><FlipVertical /><span>垂直翻转</span></button>
        {videos.length > 0 && <button type="button" className={backwards ? "on" : ""} aria-pressed={backwards} title="从后往前放"
          onClick={() => commitLive(videos.map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: { reversed: !backwards } } })), "倒放")}><Rewind /><span>倒放</span></button>}
      </div>
      <div className="pic-align">
        <span className="pic-align__k">对齐画面</span>
        <div className="nine" role="group" aria-label="对齐画面">
          {SPOTS.map(([n, col, row]) => <button type="button" key={n} title={`对齐到${n}`} aria-label={`对齐到${n}`} onClick={() => align(col, row, n)}><i /></button>)}
        </div>
        <div className="pic-align__r">
          <button type="button" className="btn" title="位置、缩放、旋转、翻转都还原，并清掉它们的关键帧" onClick={reset}><RefreshCcw /> 重置</button>
          {children}
        </div>
      </div>
    </div>
  );
}
