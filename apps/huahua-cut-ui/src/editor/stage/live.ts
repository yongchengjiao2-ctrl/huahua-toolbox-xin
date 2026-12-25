// 拖动过程中的临时改动：只给播放器、选框和属性栏看，不进草稿。松手后提交一次 = 一步撤销，引擎写完再撤掉临时改动，画面不闪。
import { create } from "zustand";
import { clipFx, withFx } from "@/lib/fx";
import { useCut } from "@/lib/store";
import type { Clip, Keyframe, Op, Project, TextStyle, Transform } from "@/lib/types";

export interface ClipPatch { transform?: Partial<Transform>; style?: Partial<TextStyle>; keyframes?: Keyframe[]; [field: string]: unknown }
export type Patches = Record<string, ClipPatch>;

interface Live { sent: { id: number; patches: Patches }[]; cur?: Patches; /** 正在画面上改字的片段，画布先不画它 */ editing?: string }
export const useLive = create<Live>(() => ({ sent: [] }));

const DEFAULT_STYLE: TextStyle = { size: 0.055, color: "#FFFFFF" };
const merge = (c: Clip, p?: ClipPatch): Clip => p
  ? { ...c, ...p, transform: { ...c.transform, ...p.transform }, style: p.style ? { ...(c.style || DEFAULT_STYLE), ...p.style } : c.style } as Clip
  : c;

export const setLive = (cur?: Patches) => useLive.setState({ cur });
export const setEditing = (editing?: string) => useLive.setState({ editing });

let seq = 0;
/** 提交。只撤掉自己这一次的临时改动，等待期间又开始的拖动不受影响 */
export async function commitLive(ops: Op[], label: string): Promise<boolean> {
  const id = ++seq, { cur } = useLive.getState();
  useLive.setState((s) => ({ cur: undefined, sent: cur ? [...s.sent, { id, patches: cur }] : s.sent }));
  const ok = await useCut.getState().apply(ops, label);
  useLive.setState((s) => ({ sent: s.sent.filter((x) => x.id !== id) }));
  return ok;
}

export function liveClip(c: Clip, s: Live = useLive.getState()): Clip {
  for (const patches of [...s.sent.map((x) => x.patches), s.cur || {}]) {
    c = merge(c, patches[c.id]);
    if (c.kind !== "effect") for (const f of clipFx(c)) if (patches[f.id]) c = withFx(c, merge(f, patches[f.id])); // 附在片段上的特效
  }
  return c;
}
export function useLiveClip(c: Clip | undefined): Clip | undefined {
  const s = useLive();
  return c && liveClip(c, s);
}

let last: { p: Project; s: Live; out: Project } | undefined;
/** 草稿叠上临时改动；没有改动时原样返回 */
export function withLive(p: Project): Project {
  const s = useLive.getState();
  if (!s.cur && !s.sent.length) return p;
  if (last?.p === p && last.s === s) return last.out;
  const ids = new Set([...s.sent.map((x) => x.patches), s.cur || {}].flatMap((x) => Object.keys(x)));
  const touched = (c: Clip) => ids.has(c.id) || clipFx(c).some((f) => ids.has(f.id));
  const out = { ...p, tracks: p.tracks.map((t) => (t.clips.some(touched) ? { ...t, clips: t.clips.map((c) => (touched(c) ? liveClip(c, s) : c)) } : t)) };
  last = { p, s, out };
  return out;
}
