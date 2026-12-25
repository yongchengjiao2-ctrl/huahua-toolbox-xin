// 在画面上拖蒙版：拖动中的数值先放在这里，播放器和属性栏都按它显示，松手才提交（一次拖动 = 一步撤销）。
import { create } from "zustand";
import { useCut } from "@/lib/store";
import type { Clip, Mask, Op } from "@/lib/types";
import { US } from "@/lib/util";
import { hasKeys, propKeys } from "../anim";
import { MASK_FIELD } from "./shape";

export type MaskVals = Partial<Record<keyof typeof MASK_FIELD, number>>;
interface MaskEdit {
  /** 「蒙版」分组展开着的片段 */ clipId?: string;
  /** 在画面上显示手柄 */ handles: boolean;
  draft?: { clipId: string; local: number; near: number; vals: MaskVals };
}
/** 特效的框叫「区域」，片段的叫「蒙版」 */
export const maskNoun = (c: Clip) => (c.kind === "effect" ? "区域" : "蒙版");
export const useMaskEdit = create<MaskEdit>(() => ({ handles: true }));

/** 播放头在片段里的位置，和「同一个关键帧」的容差 */
export function clipSpot(c: Clip) {
  const { playheadUs, project } = useCut.getState();
  return { local: Math.max(0, Math.min(c.durationUs, Math.round(playheadUs - c.startUs))), near: US / (project?.fps || 30) / 2 };
}

let last: { from: Clip; draft: object; to: Clip } | undefined;
/** 正在拖这个片段的蒙版时，返回套上临时数值的片段 */
export function withDraft(c: Clip, draft = useMaskEdit.getState().draft): Clip {
  if (!draft || draft.clipId !== c.id || !c.mask) return c;
  if (last?.from === c && last.draft === draft) return last.to;
  const mask: Mask = { ...c.mask };
  let keyframes = c.keyframes;
  for (const [prop, value] of Object.entries(draft.vals) as [string, number][]) {
    if (!hasKeys(c, prop)) mask[MASK_FIELD[prop]] = value;
    else {
      const old = propKeys(c, prop).find((k) => Math.abs(k.atUs - draft.local) <= draft.near);
      keyframes = [...(keyframes || []).filter((k) => k !== old), { atUs: old?.atUs ?? draft.local, property: prop, value, ease: old?.ease }];
    }
  }
  const to = { ...c, mask, keyframes };
  last = { from: c, draft, to };
  return to;
}

/** 提交拖动结果：打过关键帧的参数写在播放头处，其余改固定值 */
export async function commitDraft(c: Clip, label: string) {
  const draft = useMaskEdit.getState().draft;
  if (!draft || draft.clipId !== c.id) return;
  const patch: Record<string, number> = {}, ops: Op[] = [];
  for (const [prop, value] of Object.entries(draft.vals) as [string, number][]) {
    const v = +value.toFixed(5);
    if (!hasKeys(c, prop)) { patch[MASK_FIELD[prop]] = v; continue; }
    const old = propKeys(c, prop).find((k) => Math.abs(k.atUs - draft.local) <= draft.near);
    ops.push({ type: "add_keyframe", args: { clipId: c.id, property: prop, atUs: old?.atUs ?? draft.local, value: v, ease: old?.ease ?? "" } });
  }
  if (Object.keys(patch).length) ops.unshift({ type: "set_clip", args: { clipId: c.id, patch: { mask: patch } } });
  await useCut.getState().apply(ops, label);
  if (useMaskEdit.getState().draft === draft) useMaskEdit.setState({ draft: undefined });
}
