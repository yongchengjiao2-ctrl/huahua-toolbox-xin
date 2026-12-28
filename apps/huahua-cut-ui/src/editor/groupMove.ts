// 几段一起拖动：算出松手后每一段落在哪里，画影子用。规则和引擎 group_move.go、group_lane.go 完全一样，
// services/core-engine/internal/cut/testdata/group_lanes.json 两边都跑。只有算法，不碰界面，脚本可以直接引用。
import type { Clip, Project, Track } from "@/lib/types";

/** 鼠标指着哪里：一条轨道，或者要在某条轨道的上面、下面新建 */
export type LaneTarget = { trackId: string } | { above: string } | { below: string };

export interface GroupPlan {
  deltaUs: number;
  /** 留在原轨道、位置变了的片段：挪了多少 */
  offsets: Map<string, number>;
  /** 换了轨道的片段：trackId 是已有的轨道，fresh 是第几条新轨道 */
  put: Map<string, { trackId?: string; fresh?: number; startUs: number }>;
  /** 新建几条，插在第几条轨道前面 */
  fresh?: { at: number; count: number };
  /** 按住的那一段实际去的轨道；新建时没有 */
  trackId?: string;
  /** 指着的轨道放不下，换了地方 */
  moved?: boolean;
  /** 不能放的原因；有它时松手什么都不变 */
  why?: string;
}

const end = (c: Clip) => c.startUs + c.durationUs;
const magnetic = (t: Track) => !!t.main && !t.free;
const textLike = (k: string) => k === "text" || k === "sticker";
const role = (t: Track) => t.audioRole || "";

/** 这条轨道上选中的最多能一起往左移多少 */
function roomOf(t: Track, ids: Set<string>) {
  let gap = 0, last = 0;
  for (const c of t.clips) {
    gap += Math.max(0, c.startUs - last);
    last = end(c);
    if (ids.has(c.id)) return gap;
  }
  return Infinity;
}

/** 本轨内左右移动：空隙用完才推着旁边的走 */
function slide(t: Track, ids: Set<string>, delta: number, offsets: Map<string, number>) {
  let shift = 0, boundary = 0;
  for (let j = 0; j < t.clips.length; j++) {
    const c = t.clips[delta < 0 ? t.clips.length - 1 - j : j];
    if (ids.has(c.id)) shift = delta;
    else if (delta > 0) shift = Math.max(0, shift - Math.max(0, c.startUs - boundary));
    else shift = Math.min(0, shift + Math.max(0, boundary - end(c)));
    boundary = delta > 0 ? end(c) : c.startUs;
    if (shift) offsets.set(c.id, shift);
  }
}

interface Take { src: Track; lane: number; clips: Clip[] }

function roomFor(t: Track, clips: Clip[], ids: Set<string>, delta: number) {
  let i = 0;
  for (const o of t.clips) {
    if (ids.has(o.id)) continue;
    while (i < clips.length && end(clips[i]) + delta <= o.startUs) i++;
    if (i < clips.length && clips[i].startUs + delta < end(o)) return false;
  }
  return true;
}

function laneShift(lanes: Track[], takes: Take[], ids: Set<string>, want: number, delta: number) {
  const step = want < 0 ? -1 : 1;
  for (let s = want; ; s += step) {
    let used = false, ok = true;
    for (const k of takes) {
      const j = k.lane + s, t = lanes[j];
      if (!t) { if (j >= lanes.length && k.src.kind === "video") ok = false; continue; }
      used = true;
      ok = ok && (s === want || !t.main) && (magnetic(t) || roomFor(t, k.clips, ids, delta));
    }
    if (!used) return 0;
    if (ok) return s;
  }
}

/** 新轨道插在第几条前面：声音在画面下面，画面紧贴某条画面轨，字幕、贴纸在所有画面上面 */
export function slotFor(tracks: Track[], kind: string, at: number) {
  const first = (from: number, is: (t: Track) => boolean) => { const i = tracks.findIndex((t, n) => n >= from && is(t)); return i < 0 ? tracks.length : i; };
  if (kind === "audio") {
    tracks.forEach((t, i) => { if (t.kind !== "audio") at = Math.max(at, i + 1); });
    return at;
  }
  const video = (t: Track) => t.kind === "video";
  at = Math.min(at, first(0, (t) => !!t.main || t.kind === "audio"));
  if (textLike(kind)) return Math.min(at, first(0, video));
  const v = first(at, video);
  return kind === "video" && v < tracks.length ? v : at;
}

/** 拖动开始时调用一次；拖动中每次用 plan 算落点 */
export function groupMove(p: Project, ids: Set<string>, anchorId: string) {
  const home = p.tracks.find((t) => t.clips.some((c) => c.id === anchorId))!;
  const chosen = p.tracks.filter((t) => t.clips.some((c) => ids.has(c.id)));
  const lanes: Track[] = [], takes: Take[] = [], sliding: Track[] = [];
  let homeLane = 0, start = Infinity;
  for (const t of p.tracks) {
    const clips = t.clips.filter((c) => ids.has(c.id));
    if (t.kind !== home.kind || role(t) !== role(home) || t.locked) {
      if (clips.length) sliding.push(t);
      continue;
    }
    if (t === home) homeLane = lanes.length;
    if (clips.length) { takes.push({ src: t, lane: lanes.length, clips }); start = Math.min(start, clips[0].startUs); }
    lanes.push(t);
  }
  /** 只左右移动时、换轨道时，各能往左多少 */
  const minDelta = -Math.min(...chosen.map((t) => roomOf(t, ids)));
  const minAcross = -Math.min(start, ...sliding.map((t) => roomOf(t, ids)));
  const locked = chosen.some((t) => t.locked);

  function plan(delta: number, to?: LaneTarget): GroupPlan {
    const out: GroupPlan = { deltaUs: delta, offsets: new Map(), put: new Map(), trackId: home.id };
    const no = (why: string): GroupPlan => ({ ...out, deltaUs: 0, why });
    if (locked) return no("选中的片段里有锁定轨道上的，先解锁");
    if (!to || ("trackId" in to && to.trackId === home.id)) {
      out.deltaUs = Math.max(delta, minDelta);
      if (out.deltaUs) for (const t of chosen) slide(t, ids, out.deltaUs, out.offsets);
      return out;
    }
    const d = (out.deltaUs = Math.max(delta, minAcross));
    let shift = 0, at = 0, fresh = true;
    if ("trackId" in to) {
      const dst = p.tracks.find((t) => t.id === to.trackId);
      if (!dst || dst.kind !== home.kind) return no("只能放到同类轨道");
      if (role(dst) !== role(home)) return no("这条声音轨的用途不同，不能混放");
      if (dst.locked) return no("轨道已锁定，先解锁再放");
      let want = lanes.indexOf(dst) - homeLane;
      if (home.kind === "video") want = Math.min(want, lanes.length - 1 - takes[takes.length - 1].lane);
      if (!want) return no("主轨已经在最下面，选中的画面不能再往下移");
      shift = laneShift(lanes, takes, ids, want, d);
      fresh = !shift;
      out.moved = shift !== want;
      if (fresh) at = p.tracks.indexOf(lanes[homeLane + want]) + (home.kind === "audio" ? 1 : 0);
    } else at = "above" in to ? p.tracks.findIndex((t) => t.id === to.above) : p.tracks.findIndex((t) => t.id === to.below) + 1;
    if (d) for (const t of sliding) slide(t, ids, d, out.offsets);
    let count = 0;
    out.trackId = undefined;
    for (const k of takes) {
      const t = fresh ? undefined : lanes[k.lane + shift], n = t ? undefined : count++;
      if (t && k.src === home) out.trackId = t.id;
      if (t && magnetic(t)) { // 联动的主轨：整组插到一处，后面的让开
        const i = t.clips.filter((c) => k.clips[0].startUs + d > c.startUs + Math.floor(c.durationUs / 2)).length;
        let x = 0;
        [...t.clips.slice(0, i), ...k.clips, ...t.clips.slice(i)].forEach((c) => {
          if (ids.has(c.id)) out.put.set(c.id, { trackId: t.id, startUs: x });
          else if (x !== c.startUs) out.offsets.set(c.id, x - c.startUs);
          x += c.durationUs;
        });
      } else for (const c of k.clips) out.put.set(c.id, { trackId: t?.id, fresh: n, startUs: c.startUs + d });
    }
    if (count) out.fresh = { count, at: fresh ? slotFor(p.tracks, home.kind, at) : shift < 0 ? p.tracks.indexOf(lanes[0]) : p.tracks.indexOf(lanes[lanes.length - 1]) + 1 };
    return out;
  }
  return { ids, home, plan };
}

export type GroupMove = ReturnType<typeof groupMove>;

/** 自己这一行上下多宽容几像素；别的行边上多少像素算「两条轨道之间」 */
const KEEP = 4, BETWEEN = 10;

/**
 * 鼠标在内容里的 y 指着哪里；返回 undefined 表示这里不能放，沿用上一次的。
 * rows 自上而下，owner 是转场行所属的画面轨。
 */
export function targetAt(rows: { track: Track; y: number; h: number }[], owner: (t: Track) => Track | undefined, home: Track, y: number): LaneTarget | undefined {
  const own = rows.find((r) => r.track.id === home.id);
  if (!own || (y >= own.y - KEEP && y <= own.y + own.h + KEEP)) return { trackId: home.id };
  const audio = home.kind === "audio", real = rows.filter((r) => r.track.kind !== "transition");
  if (y < rows[0].y) return audio ? undefined : { above: real[0].track.id };
  const row = rows.find((r) => y >= r.y && y <= r.y + r.h);
  if (!row) return audio ? { below: real[real.length - 1].track.id } : undefined;
  const t = row.track;
  if (t.kind === "transition") return audio ? undefined : { above: owner(t)!.id };
  if ((t.kind === "audio") !== audio) return undefined;
  const up = y - row.y, down = row.y + row.h - y;
  if (t.kind !== home.kind) return up < down || t.main ? { above: t.id } : { below: t.id };
  if (up < BETWEEN) return { above: t.id };
  if (down < BETWEEN && !t.main) return { below: t.id };
  return { trackId: t.id };
}
