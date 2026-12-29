// 播放头附近要用到哪些视频和声音：正在播的，和接下来几秒要播的，按多久以后用到排好。
import { insideOf, isCompound, tracksEnd } from "@/lib/compound";
import type { Clip, Project, Track } from "@/lib/types";
import { US } from "@/lib/util";
import { speedAt, srcAt } from "../anim";
import { before, visibleAt } from "../joins";

export interface Need { p: Project; clip: Clip; kind: "video" | "audio"; /** 几秒以后用到，0 = 现在 */ lead: number; /** 到时候先放片段里的哪一刻（所在那条时间线的时间） */ from: number; back: boolean; /** 那条时间线现在走到哪、走多快 */ t: number; rate: number; /** 从头再播用的：正好停在开头 */ exact?: boolean }

/** 提前几秒准备 */
const AHEAD = 4;
/** 浏览器只容得下 8 个停着待命的播放器，再多、或停得太久（15 秒）就会收走解码器，轮到时要从关键帧重新解，一卡就是一两秒。所以宁少勿多 */
const IDLE = 7, SPARE = { video: 4, audio: 5 };
const end = (c: Clip) => c.startUs + c.durationUs;

/** 同一份素材切开以后还连着放的：不用换播放器，接着播就是 */
export const carries = (a: Clip | undefined, b: Clip) =>
  !!a && a.mediaId === b.mediaId && a.kind === b.kind && (b.kind === "video" || b.kind === "audio") && !a.reversed && !b.reversed && !b.transitionIn?.durationUs &&
  Math.abs(end(a) - b.startUs) <= 1000 && Math.abs(srcAt(a, a.durationUs) - srcAt(b, 0)) < 45_000;

export function planNeeds(p: Project, t: number, ahead: boolean, playing: boolean): Need[] {
  const now: Need[] = [], soon: Need[] = [];
  walk(p, p.tracks, t, 0, false, 1, ahead, now, soon);
  const total = tracksEnd(p.tracks);
  if (ahead && (total - t) / US < AHEAD) { // 快到头了：从头再播也要马上能播
    const head: Need[] = [];
    walk(p, p.tracks, 0, Math.max(0, total - t) / US + 0.5, false, 1, false, head, head);
    for (const n of head) soon.push({ ...n, exact: true });
  }
  soon.sort((a, b) => a.lead - b.lead);
  const room = { ...SPARE };
  let left = playing ? IDLE : Math.max(2, IDLE - now.length); // 停着的时候，眼前这几个也算待命
  return [...now, ...soon.filter((n) => left > 0 && room[n.kind] > 0 && (left--, room[n.kind]--, true))];
}

function walk(p: Project, tracks: Track[], t: number, lead: number, back: boolean, rate: number, ahead: boolean, now: Need[], soon: Need[]) {
  const put = (c: Clip, at: number, wait: number, more: boolean) => {
    const rev = back !== !!c.reversed, out = wait > 0 ? soon : now;
    if (c.compound && (isCompound(c) || c.kind === "freeze")) {
      const sub = insideOf(p, c as Clip & { compound: NonNullable<Clip["compound"]> }), local = at - c.startUs, last = tracksEnd(sub.tracks) - US / (p.fps || 30) / 2;
      const inner = Math.max(0, Math.min(last, c.kind === "freeze" ? c.inUs : srcAt(c, local)));
      walk(sub, sub.tracks, inner, wait, rev, rate * speedAt(c, local), more && c.kind !== "freeze", now, soon);
    } else if (c.mediaId && (c.kind === "video" || c.kind === "audio" || c.kind === "freeze")) {
      out.push({ p, clip: c, kind: c.kind === "audio" ? "audio" : "video", lead: wait, from: at, back: rev, t: t - lead * rate * US, rate });
    }
  };
  for (const tr of tracks) {
    if ((tr.kind !== "video" && tr.kind !== "audio") || (tr.hidden && tr.kind === "video")) continue;
    const on = visibleAt(tr, t);
    for (const c of on) put(c, t, lead, ahead);
    if (!ahead) continue;
    // 里面的时间可能往回走
    const next = tr.clips.filter((c) => !on.includes(c) && (back ? end(c) <= t : c.startUs > t)).map((c) => ({ c, wait: (back ? t - end(c) : c.startUs - t) / US / rate })).sort((a, b) => a.wait - b.wait);
    next.forEach(({ c, wait }) => {
      if (lead + wait > AHEAD) return;
      if (!back && carries(before(tr, c) || tr.clips.find((x) => Math.abs(end(x) - c.startUs) <= 1000), c)) return;
      put(c, back ? end(c) - 1 : c.startUs, Math.max(0.001, lead + wait), false);
    });
  }
}
