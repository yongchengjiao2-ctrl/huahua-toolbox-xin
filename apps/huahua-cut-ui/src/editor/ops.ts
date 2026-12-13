import type { Clip, Op, Project, Track } from "@/lib/types";

export const clipsAt = (p: Project) => p.tracks.flatMap((t) => t.clips);

export function trackOf(p: Project, clipId: string): Track | undefined {
  return p.tracks.find((t) => t.clips.some((c) => c.id === clipId));
}

/** 播放头下的片段（未锁定轨道），优先主轨 */
function underPlayhead(p: Project, at: number): Clip[] {
  const out: Clip[] = [];
  for (const t of p.tracks) {
    if (t.locked) continue;
    for (const c of t.clips) if (at > c.startUs && at < c.startUs + c.durationUs) out.push(c);
  }
  return out;
}

export const keyOps = {
  /** Ctrl+B：有选中就切选中的，否则切播放头下所有片段 */
  split(p: Project, sel: string[], at: number): Op[] {
    const targets = sel.length ? clipsAt(p).filter((c) => sel.includes(c.id)) : underPlayhead(p, at);
    return targets.filter((c) => at > c.startUs && at < c.startUs + c.durationUs).map((c) => ({ type: "split_clip", args: { clipId: c.id, atUs: at } }));
  },
  /** Q / W：把选中（或主轨播放头下）的片段左/右边裁到播放头 */
  trimTo(p: Project, sel: string[], at: number, side: "left" | "right"): Op[] {
    let targets = sel.length ? clipsAt(p).filter((c) => sel.includes(c.id)) : [];
    if (!targets.length) {
      const main = p.tracks.find((t) => t.main);
      targets = (main?.clips || []).filter((c) => at > c.startUs && at < c.startUs + c.durationUs);
    }
    return targets
      .filter((c) => at > c.startUs && at < c.startUs + c.durationUs)
      .map((c) => ({ type: "trim_clip", args: { clipId: c.id, side, toUs: at } }));
  },
};

/** 吸附点：所有片段边缘、播放头、标记点 */
export function snapPoints(p: Project, playhead: number, exclude: Set<string>): number[] {
  const pts = [0, playhead];
  for (const t of p.tracks) for (const c of t.clips) if (!exclude.has(c.id)) pts.push(c.startUs, c.startUs + c.durationUs);
  for (const m of p.markers) pts.push(m.atUs);
  return pts;
}

export function snap(v: number, pts: number[], tolUs: number): { v: number; hit?: number } {
  let best = v, dist = tolUs, hit: number | undefined;
  for (const s of pts) {
    const d = Math.abs(s - v);
    if (d < dist) {
      dist = d;
      best = s;
      hit = s;
    }
  }
  return { v: best, hit };
}
