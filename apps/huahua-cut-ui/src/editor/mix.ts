// 混音增益：压低音乐、整轨音量、独奏。与引擎 internal/cut/mix_audio.go 同一套算法（testdata/mix_vectors.json 逐项对照）。
// 哪里有人声由引擎按波形判断，见 mixSpans.ts。
import type { Clip, Project, Track } from "@/lib/types";

const ATTACK_US = 150_000, RELEASE_US = 500_000, DUCK_MIN = -60;
export type Span = [number, number];

export const dbGain = (db = 0) => Math.pow(10, db / 20);

/** 静音，或者别的轨道在独奏 */
export function trackSilent(p: Project, t: Track): boolean {
  return !!t.muted || (!t.solo && p.tracks.some((x) => x.solo && (x.kind === "audio" || x.kind === "video")));
}

/** 片段在时间线 t 处的混音增益：整轨音量 × 人声处压低；不出声时为 0 */
export function mixGain(p: Project, tr: Track, c: Clip, t: number, spans: readonly Span[]): number {
  if (trackSilent(p, tr)) return 0;
  const gain = dbGain(tr.volumeDb);
  if (!c.duckDb || c.duckDb >= 0) return gain;
  const low = dbGain(Math.max(DUCK_MIN, c.duckDb));
  let g = 1; // 前后两段的渐变重叠时取更低的
  for (const [a, b] of spans) {
    if (t < a - ATTACK_US) break;
    if (t > b + RELEASE_US) continue;
    const f = t < a ? (a - t) / ATTACK_US : t > b ? (t - b) / RELEASE_US : 0;
    g = Math.min(g, low + (1 - low) * f);
  }
  return gain * g;
}
