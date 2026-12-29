// 把本机库里的声音放到时间线：放到播放头、拖到轨道、替换选中的音效，都走这里。
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { Clip, MusicItem, Track } from "@/lib/types";
import { landed } from "../land";
import { placement, type RangeUs } from "../SfxPickerWave";
import { kindOf } from "./library";

export const SOUND_DRAG = "application/x-cut-sound";
export interface Placing { item: MusicItem; /** 不写就是整条，对齐点用存过的 */ range?: RangeUs; volume?: number; fadeInUs?: number; fadeOutUs?: number }
/** 正在拖的那一条。拖动过程中浏览器不让读内容，放在这里 */
export const dragging: { now?: Placing & { durationUs: number } } = {};
export type SfxClip = Clip & { sfxMeta?: { eventId: string; syncUs: number } };

/** 选中的音效能不能换：时间线上的对齐点不动，音量和淡入淡出保留 */
export function replaceable(track: Track | undefined, c: SfxClip | undefined) {
  if (!c?.sfxMeta) return undefined;
  const offset = c.sfxMeta.syncUs - c.inUs;
  return { ok: track?.audioRole === "sfx" && !track.locked && !track.main && c.speed === 1 && !c.ramp && !c.reversed && offset >= 0 && offset < c.durationUs, atUs: c.startUs + offset };
}

export async function putSound(a: Placing, targetUs: number, o: { trackId?: string; replace?: SfxClip } = {}): Promise<void> {
  const p = useCut.getState().project;
  if (!p) return;
  if (useCut.getState().inside.length) throw new Error("先返回主时间线，再放音效");
  const before = JSON.stringify(p.tracks), clip = o.replace;
  const media = await api.musicImport(p.id, a.item.id), fresh = await api.project(p.id), now = useCut.getState();
  if (now.view !== "editor" || now.project?.id !== p.id) return;
  if (JSON.stringify(fresh.project.tracks) !== before && JSON.stringify(now.project.tracks) !== before) throw new Error("时间线刚刚变了，请再放一次");
  if (now.project.rev <= fresh.project.rev) useCut.setState({ project: fresh.project, history: fresh.history });
  const want = a.range || { inUs: 0, outUs: media.durationUs, syncUs: Math.min(a.item.syncUs || 0, media.durationUs - 1) };
  const at = placement({ ...want, outUs: Math.min(want.outUs, media.durationUs) }, Math.round(targetUs), media.durationUs);
  if (!at) throw new Error("这一段超出了音频长度，请重新框选");
  const done = (ids?: string[]) => { if (ids?.length) landed(ids); };
  if (!clip && kindOf(a.item) === "music") { // 音乐放音乐轨
    const free = (t: Track | undefined) => t && t.kind === "audio" && !t.locked;
    let track = fresh.project.tracks.find((t) => t.id === o.trackId && free(t)) || fresh.project.tracks.find((t) => t.name === "音乐" && free(t));
    if (!track) {
      await now.apply([{ type: "add_track", args: { kind: "audio", name: "音乐", audioRole: "music" } }], "新建音乐轨");
      track = useCut.getState().project?.tracks.filter((t) => t.name === "音乐" && free(t)).at(-1);
    }
    if (!track) throw new Error("音乐轨没有建好，请再试一次");
    const startUs = at.targetUs - at.syncUs + at.inUs, mix = { ...(a.volume != null && a.volume !== 1 ? { volume: a.volume } : {}), ...(a.fadeInUs ? { fadeInUs: a.fadeInUs } : {}), ...(a.fadeOutUs ? { fadeOutUs: a.fadeOutUs } : {}) };
    let ids: string[] | undefined;
    if (!(await now.apply([{ type: "add_clip", args: { mediaId: media.id, trackId: track.id, startUs, inUs: at.inUs, durationUs: at.durationUs } }], "添加音乐", (r) => { ids = r[0]?.clipIds; }))) return;
    if (ids?.length && Object.keys(mix).length) await now.apply([{ type: "set_clip", args: { clipId: ids[0], patch: mix } }], "音乐音量");
    return done(ids);
  }
  const args = {
    ...at, volume: clip ? clip.volume : a.volume ?? 1, fadeInUs: clip ? clip.fadeInUs || 0 : a.fadeInUs || 0, fadeOutUs: clip ? clip.fadeOutUs || 0 : a.fadeOutUs || 0,
    mediaId: media.id, source: a.item.source, libraryId: a.item.id, eventId: clip?.sfxMeta?.eventId || crypto.randomUUID(), replaceClipId: clip?.id, trackId: clip ? undefined : o.trackId,
  };
  if (args.fadeInUs + args.fadeOutUs > at.durationUs) throw new Error("淡入淡出比这一段还长，请调短");
  const r = await api.sfxOps(p.id, [{ type: "place_sfx", args }], clip ? "替换音效" : "放入音效", useCut.getState().project!.rev);
  const last = useCut.getState();
  if (last.project?.id !== p.id || last.project.rev > r.project.rev) return;
  useCut.setState({ project: r.project, history: r.history });
  done(r.results?.[0]?.clipIds);
}
