// 每份素材播放时读哪个文件：原片，还是引擎在后台准备好的预览文件（internal/cut/play_media.go）。
// 导出始终读原片，这里只管预览。
import { create } from "zustand";
import { api, laneUrl, mediaUrl, playUrl } from "@/lib/api";
import { livePlan, useCut } from "@/lib/store";
import type { Clip, Project } from "@/lib/types";
import { US } from "@/lib/util";
import { sourceSpan, srcAt } from "../anim";
import { reversedFile } from "../sound/reverse";

export interface PlayFile { status: "ready" | "working" | "failed"; progress: number; file?: string; fromUs: number; toUs: number }
export interface PlayMedia { why?: string; bad?: "missing" | "offline" | "damaged"; codec?: string; picture?: PlayFile[]; sound?: PlayFile[] }
export const useSources = create<{ id: string; media: Record<string, PlayMedia> }>(() => ({ id: "", media: {} }));

/** 播放器放不了的素材，告诉引擎去做预览文件 */
const broken = new Set<string>(), slow = new Set<string>(), strikes = new Map<string, number>();
/** 文件回来的时刻：在这之前判定放不了的，重新打开 */
const back = new Map<string, number>();
export const backAt = (mid: string) => back.get(mid) || 0;
let asking = false, again: string | undefined, timer = 0, retry = 0;
export function askSources(id: string, wait = 0) {
  window.clearTimeout(timer);
  timer = window.setTimeout(() => void ask(id), wait);
}
async function ask(id: string) {
  if (asking) { again = id; return; }
  asking = true;
  try {
    const old = useSources.getState(), { media } = await api.playMedia(id, useCut.getState().playheadUs, [...broken], [...slow]);
    for (const [mid, m] of Object.entries(media)) {
      if (m.bad) broken.delete(mid); // 是文件读不到，不是格式放不了
      else if (old.id === id && old.media[mid]?.bad) back.set(mid, performance.now());
    }
    useSources.setState({ id, media });
    window.clearTimeout(retry);
    if (Object.values(media).some((m) => m.bad)) retry = window.setTimeout(() => void ask(id), 4000); // 等文件回来、网络盘连上
  } catch { /* 引擎没连上：重连或改动时再问 */ } finally {
    asking = false;
    const next = again;
    again = undefined;
    if (next) void ask(next);
  }
}
export function stopSources() {
  window.clearTimeout(timer);
  window.clearTimeout(retry);
}
export function reportBroken(p: Project, mid: string) {
  if (broken.has(mid)) return;
  broken.add(mid);
  askSources(p.id);
}
/** 原片读不动：停下来等过一次，或两次跳转都很慢，就请引擎做预览文件 */
export function reportSlow(p: Project, mid: string, weight: number) {
  const n = (strikes.get(mid) || 0) + weight;
  strikes.set(mid, n);
  if (weight >= 100) heavy.add(mid);
  if (n < 2 || slow.has(mid)) return;
  slow.add(mid);
  askSources(p.id);
}
/** 直接播要等半秒以上、预览文件又正在做：播放时先垫引擎抽的画面往下走，不每次都停下来等 */
const heavy = new Set<string>();
/** 有做好的预览文件盖住这一段 */
const covered = (list: PlayFile[] | undefined, c: Clip) => {
  const a = c.inUs, b = c.kind === "freeze" ? a : a + sourceSpan(c);
  return list?.find((x) => x.status === "ready" && x.file && x.fromUs <= a + 1000 && x.toUs >= b - 1000);
};
/** 这一段的预览还在做 */
export const cooking = (p: Project, c: Clip) => {
  const list = playInfo(p, c.mediaId)?.picture;
  return !!list?.some((f) => f.status === "working") && !covered(list, c);
};
/** 有一份等过半秒以上，说明这台电脑解不动这类素材：其余要做预览文件的也不再硬解原片，省下来给编码 */
export const waitsPreview = (p: Project, c: Clip) => heavy.size > 0 && cooking(p, c);
export const playInfo = (p: Project, mid?: string): PlayMedia | undefined => {
  const s = useSources.getState();
  return s.id === p.id && mid ? s.media[mid] : undefined;
};

/** 一个片段读的文件。at 不给就是原片：时刻和素材一样 */
export interface Source { src: string; at?: (c: Clip, t: number) => number; covers?: (c: Clip) => boolean; own: boolean }

/** 片段这一刻放到素材的第几微秒 */
const point = (c: Clip, t: number) => (c.kind === "freeze" ? c.inUs : srcAt(c, t - c.startUs));

export function sourceOf(p: Project, c: Clip, kind: "video" | "audio", back: boolean): Source {
  const rev = back ? reversedFile(p, c) : undefined;
  if (rev) return { src: rev.src, at: (x, t) => reversedFile(p, x)?.at(t) ?? rev.at(t), own: false };
  const info = playInfo(p, c.mediaId), list = kind === "audio" ? info?.sound : info?.picture;
  const f = covered(list, c);
  if (!f) return { src: laneUrl(c.mediaId!, mediaUrl(p.id, c.mediaId!)), own: true };
  return {
    src: laneUrl(c.mediaId!, playUrl(p.id, f.file!)), own: false,
    at: (x, t) => (point(x, t) - f.fromUs) / US,
    covers: (x) => f.fromUs <= x.inUs + 1000 && f.toUs >= x.inUs + (x.kind === "freeze" ? 0 : sourceSpan(x)) - 1000,
  };
}

const CODEC: Record<string, string> = { hevc: "H.265", prores: "ProRes", mpeg4: "MPEG-4", mjpeg: "MJPEG", mpeg2video: "MPEG-2", vc1: "VC-1", dnxhd: "DNxHD" };
/** 放不了的素材给用户的一句话：是哪个、为什么、怎么办 */
export function badSay(p: Project, mid: string): string {
  const name = `「${p.media.find((m) => m.id === mid)?.name || "素材"}」`, info = playInfo(p, mid);
  if (info?.bad === "missing") return `找不到${name}，可能被移动、改名或删除了。放回原位置会自动继续`;
  if (info?.bad === "offline") return `${name}所在的网络盘连不上，连上后会自动继续`;
  if (info?.bad === "damaged") return `${name}打不开，文件可能损坏了。请换一份重新导入`;
  if (heavy.has(mid) && info?.why !== "broken" && info?.why !== "codec") { const f = info?.picture?.find((x) => x.status === "working"); if (f) return `${name}直接播太慢，正在准备预览 ${Math.round(f.progress * 100)}%`; }
  const work = info?.picture?.find((f) => f.status === "working"), why = info?.codec && CODEC[info.codec] ? `是 ${CODEC[info.codec]} 格式，这台电脑不能直接播` : "这台电脑不能直接播";
  if (work) return `${name}${why}，正在准备预览 ${Math.round(work.progress * 100)}%`;
  if (info?.picture?.some((f) => f.status === "failed")) return `${name}${why}，预览没有做好。导出不受影响，也可以先转成 H.264 再导入`;
  return `${name}暂时读不出来，正在重试`;
}
/** 后台还在做预览文件：好了几份、一共几份；没有在做的返回 undefined */
export function preparing(s: { media: Record<string, PlayMedia> }): { done: number; total: number } | undefined {
  const all = Object.values(s.media).filter((m) => m.picture?.length), on = all.filter((m) => m.picture!.some((f) => f.status === "working")); // 按素材数，不按做了几小段
  return on.length ? { done: all.length - on.length, total: all.length } : undefined;
}

/** 正在播放、外接工具正在剪、或用户手上正在动：告诉引擎后台编码让出 CPU；都歇下来再全速 */
export function yieldWhileBusy() {
  let told = "", hands = -Infinity;
  const look = () => {
    const s = useCut.getState(), agent = !s.playing && !!livePlan(s), busy = s.playing || agent || performance.now() - hands < 2500, now = `${busy}${agent}`;
    if (now === told) return;
    told = now;
    void api.setPlaying(busy, agent).catch(() => { told = ""; });
  };
  const touch = () => { hands = performance.now(); look(); };
  const kinds = ["pointerdown", "pointermove", "keydown", "wheel"] as const;
  for (const k of kinds) window.addEventListener(k, touch, { capture: true, passive: true });
  const off = useCut.subscribe((s, old) => { if (s.playing !== old.playing || s.plans !== old.plans) look(); if (s.project !== old.project) touch(); }), timer = window.setInterval(look, 1000);
  look();
  return () => { off(); window.clearInterval(timer); for (const k of kinds) window.removeEventListener(k, touch, { capture: true }); };
}
