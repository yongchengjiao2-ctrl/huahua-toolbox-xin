// 混音：压低音乐、整轨音量、独奏。与引擎 internal/cut/mix_audio.go 同一套算法（testdata/mix_vectors.json 逐项对照）。
import type { Clip, Project, Track } from "@/lib/types";

const ATTACK_US = 150_000, RELEASE_US = 350_000, DUCK_MIN = -60;
const MUSIC_NAME = /音乐|配乐|音效|环境音|背景音|伴奏|拟音|bgm|music|sfx|ambience|ambient|foley|soundtrack/i;

export const dbGain = (db = 0) => Math.pow(10, db / 20);

/** 静音，或者别的轨道在独奏 */
export function trackSilent(p: Project, t: Track): boolean {
  return !!t.muted || (!t.solo && p.tracks.some((x) => x.solo && (x.kind === "audio" || x.kind === "video")));
}

interface Span { a: number; b: number }

function hasVoice(p: Project, t: Track, c: Clip): boolean {
  const m = p.media.find((x) => x.id === c.mediaId);
  if (!m || (!m.hasAudio && m.kind !== "audio")) return false;
  if (!((c.volume ?? 0) > 0) && !(c.keyframes || []).some((k) => k.property === "volume")) return false;
  if (c.duckDb || c.sfxMeta) return false;
  if (t.kind === "video") return !t.hidden && c.kind === "video";
  if (t.kind !== "audio" || c.kind !== "audio") return false;
  if (t.audioRole) return t.audioRole === "dialogue";
  return !MUSIC_NAME.test(`${t.name} ${c.name || ""} ${m.name}`);
}

function voiceSpans(p: Project): Span[] {
  const all: Span[] = [];
  for (const t of p.tracks) {
    if (trackSilent(p, t)) continue;
    for (const c of t.clips) if (hasVoice(p, t, c)) all.push({ a: c.startUs, b: c.startUs + c.durationUs });
  }
  all.sort((x, y) => x.a - y.a || x.b - y.b);
  const out: Span[] = [];
  for (const s of all) {
    const last = out[out.length - 1];
    if (last && s.a - last.b <= ATTACK_US + RELEASE_US) last.b = Math.max(last.b, s.b);
    else out.push({ ...s });
  }
  return out;
}

// 工程对象每次修改都会换新，按对象缓存就不会过期
const cache = new WeakMap<Project, Span[]>();
function spansOf(p: Project): Span[] {
  let s = cache.get(p);
  if (!s) cache.set(p, (s = voiceSpans(p)));
  return s;
}

/** 片段在时间线 t 处的混音增益：整轨音量 × 人声处压低；不出声时为 0 */
export function mixGain(p: Project, tr: Track, c: Clip, t: number): number {
  if (trackSilent(p, tr)) return 0;
  const gain = dbGain(tr.volumeDb);
  if (!c.duckDb || c.duckDb >= 0) return gain;
  const low = dbGain(Math.max(DUCK_MIN, c.duckDb));
  let k = 0; // 0 不压低，1 压到底
  for (const s of spansOf(p)) {
    if (t < s.a - ATTACK_US) break;
    if (t > s.b + RELEASE_US) continue;
    k = t < s.a ? (t - s.a + ATTACK_US) / ATTACK_US : t > s.b ? 1 - (t - s.b) / RELEASE_US : 1;
  }
  return gain * (1 + (low - 1) * k);
}
