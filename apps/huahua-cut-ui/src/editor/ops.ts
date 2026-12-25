import type { AnalysisState, Clip, Op, Project, Track } from "@/lib/types";
import { findClip } from "@/lib/store";
import { srcAt } from "./anim";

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

/**
 * 这一点左侧（右侧）的全部片段，和这一点相交的也算；锁定的轨道不选。
 * 只要一条轨道时传 trackId。
 */
export function sideClips(p: Project, at: number, side: "left" | "right", trackId?: string): string[] {
  return p.tracks
    .filter((t) => !t.locked && (!trackId || t.id === trackId))
    .flatMap((t) => t.clips.filter((c) => (side === "left" ? c.startUs < at : c.startUs + c.durationUs > at)).map((c) => c.id));
}

/** 选中的片段，附在片段上的特效也算（转场不能切） */
export const pickedClips = (p: Project, sel: string[]): Clip[] => sel.flatMap((id) => { const c = findClip(p, id)?.clip; return c && c.kind !== "transition" ? [c] : []; });

export const keyOps = {
  /** Ctrl+B：有选中就切选中的，否则切播放头下所有片段 */
  split(p: Project, sel: string[], at: number): Op[] {
    const targets = sel.length ? pickedClips(p, sel) : underPlayhead(p, at);
    return targets.filter((c) => at > c.startUs && at < c.startUs + c.durationUs).map((c) => ({ type: "split_clip", args: { clipId: c.id, atUs: at } }));
  },
  /** Q / W：把选中（或主轨播放头下）的片段左/右边裁到播放头 */
  trimTo(p: Project, sel: string[], at: number, side: "left" | "right"): Op[] {
    let targets = pickedClips(p, sel);
    if (!targets.length) {
      const main = p.tracks.find((t) => t.main);
      targets = (main?.clips || []).filter((c) => at > c.startUs && at < c.startUs + c.durationUs);
    }
    return targets
      .filter((c) => at > c.startUs && at < c.startUs + c.durationUs)
      .map((c) => ({ type: "trim_clip", args: { clipId: c.id, side, toUs: at } }));
  },
};

/**
 * 片段里的镜头切点（时间线时间）：来自导入后自动跑的素材分析（景别 / 镜头变化的那一帧）。
 * 变速、曲线变速、倒放都按 srcAt 反解。
 */
export function shotCuts(p: Project, an: AnalysisState | undefined, exclude?: Set<string>): { clipId: string; atUs: number }[] {
  if (!an?.media?.length) return [];
  const byMedia = new Map(an.media.map((m) => [m.mediaId, m.shots || []]));
  const out: { clipId: string; atUs: number }[] = [];
  for (const t of p.tracks) {
    for (const c of t.clips) {
      if (!c.mediaId || c.kind !== "video" || exclude?.has(c.id)) continue;
      const shots = byMedia.get(c.mediaId);
      if (!shots || shots.length < 2) continue;
      const a = srcAt(c, 0), b = srcAt(c, c.durationUs);
      const lo = Math.min(a, b), hi = Math.max(a, b), inc = b >= a;
      for (const s of shots) {
        const cut = s.inUs;
        if (cut <= lo + 1000 || cut >= hi - 1000) continue;
        // 二分：片段内哪个时刻放到这一帧
        let l = 0, r = c.durationUs;
        for (let i = 0; i < 32; i++) {
          const m = (l + r) / 2;
          if ((srcAt(c, m) < cut) === inc) l = m;
          else r = m;
        }
        out.push({ clipId: c.id, atUs: Math.round(c.startUs + (l + r) / 2) });
      }
    }
  }
  return out;
}

/** 吸附点：所有片段边缘、播放头、标记点、镜头切点 */
export function snapPoints(p: Project, playhead: number, exclude: Set<string>, an?: AnalysisState): number[] {
  const pts = [0, playhead];
  for (const t of p.tracks) for (const c of t.clips) if (!exclude.has(c.id)) pts.push(c.startUs, c.startUs + c.durationUs);
  for (const m of p.markers) pts.push(m.atUs);
  for (const s of shotCuts(p, an, exclude)) pts.push(s.atUs);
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
