// 倒放片段的预览：引擎在后台把这一段素材倒好，播放器直接往前播那个文件，画面和声音都连贯。
// 准备好之前仍逐帧显示画面，没有声音，界面上说明进度。
import { create } from "zustand";
import { api, reverseUrl } from "@/lib/api";
import { everyClip } from "@/lib/compound";
import type { Clip, Project } from "@/lib/types";
import { US } from "@/lib/util";
import { srcAt } from "../anim";

export interface RevProxy { status: "ready" | "working" | "failed"; progress: number; file?: string; fromUs: number; toUs: number; error?: string }
interface State { id: string; clips: Record<string, RevProxy> }
export const useReverse = create<State>(() => ({ id: "", clips: {} }));

const anyReversed = (p: Project) => [...everyClip(p.tracks)].some((x) => x.clip.reversed);

let asking = "", again: Project | undefined;
/** 重新问一次引擎有哪些准备好了；没有的它会马上开始做 */
export async function askReverse(p: Project) {
  if (!anyReversed(p) && !useReverse.getState().id) return;
  if (!anyReversed(p)) {
    useReverse.setState({ id: "", clips: {} });
    return;
  }
  if (asking) { again = p; return; }
  asking = p.id;
  try {
    const { clips } = await api.reversed(p.id);
    useReverse.setState({ id: p.id, clips });
  } catch { /* 引擎没连上：下次改动或重连时再问 */ } finally {
    asking = "";
    const next = again;
    again = undefined;
    if (next) void askReverse(next);
  }
}

/** 往回放的片段（自己倒放，或外面的复合片段倒放）可以直接播的倒放文件：地址，以及时间线 t 对应的文件秒数。盖不住现在用到的范围（刚拖长）时没有 */
export function reversedFile(p: Project, c: Clip): { src: string; at: (t: number) => number } | undefined {
  const s = useReverse.getState(), v = s.id === p.id ? s.clips[c.id] : undefined;
  if (v?.status !== "ready" || !v.file) return undefined;
  const a = srcAt(c, 0), b = srcAt(c, c.durationUs);
  if (Math.max(a, b) > v.toUs + 40_000 || Math.min(a, b) < v.fromUs - 40_000) return undefined;
  return { src: reverseUrl(p.id, v.file), at: (t) => (v.toUs - srcAt(c, t - c.startUs)) / US };
}

/** 播放器上的一句话：正在准备第几、到多少了 */
export function reverseSay(p: Project | undefined, s: State): string {
  if (!p || s.id !== p.id) return "";
  const list = Object.values(s.clips);
  const files = new Map(list.filter((v) => v.status === "working").map((v) => [`${v.fromUs}-${v.toUs}`, v.progress]));
  if (files.size) return `正在准备倒放预览 ${Math.round(([...files.values()].reduce((a, b) => a + b, 0) / files.size) * 100)}%`;
  return list.find((v) => v.status === "failed")?.error || "";
}
