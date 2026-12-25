// 复合片段：内容（几条轨道）直接放在片段里。这里只有纯计算，界面和预览共用；数据结构见 docs/agent-edit/reports/AE-19.md。
import type { Clip, Compound, Project, Track } from "./types";

export const isCompound = (c?: Clip): c is Clip & { compound: Compound } => c?.kind === "compound" && !!c.compound;
export const tracksEnd = (tracks: Track[]) => tracks.reduce((m, t) => t.clips.reduce((n, c) => Math.max(n, c.startUs + c.durationUs), m), 0);

const subs = new WeakMap<Compound, { base: Project; out: Project }>();
/** 把里面当成一个草稿：同一份素材，轨道是里面的。同一份内容返回同一个对象 */
export function insideOf(p: Project, c: Clip & { compound: Compound }): Project {
  const old = subs.get(c.compound);
  if (old && old.base.media === p.media && old.base.rev === p.rev) return old.out;
  const out: Project = { ...p, width: c.compound.width, height: c.compound.height, tracks: c.compound.tracks, markers: [] };
  subs.set(c.compound, { base: p, out });
  return out;
}

/** 沿着 path 一层层进去；中间哪一层没了就停在上一层 */
export function descend(whole: Project, path: string[]): { project: Project; path: string[]; names: string[] } {
  let project = whole;
  const done: string[] = [], names: string[] = [];
  for (const id of path) {
    const c = project.tracks.flatMap((t) => t.clips).find((x) => x.id === id);
    if (!isCompound(c)) break;
    project = insideOf(project, c);
    done.push(id);
    names.push(c.name || "复合片段");
  }
  return { project, path: done.length === path.length ? path : done, names };
}

/** 走遍全部片段，包括复合片段里面的 */
export function* everyClip(tracks: Track[]): Generator<{ track: Track; clip: Clip }> {
  for (const track of tracks) for (const clip of track.clips) {
    yield { track, clip };
    if (clip.compound) yield* everyClip(clip.compound.tracks);
  }
}
