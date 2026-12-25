import { everyClip } from "@/lib/compound";
import type { Clip, Op, Project } from "@/lib/types";

const volumeKeys = (c: Clip) => (c.keyframes || []).filter((k) => k.property === "volume");

/** 片段本身没有声音出来：音量是 0，或音量关键帧全是 0 */
export function clipSilent(c: Clip): boolean {
  const keys = volumeKeys(c);
  return keys.length ? keys.every((k) => k.value <= 0) : (c.volume ?? 1) <= 0;
}

/** 片段带着声音（不管现在静没静音） */
export const hasSound = (p: Project, c: Clip): boolean =>
  c.compound && c.kind === "compound" ? [...everyClip(c.compound.tracks)].some((x) => x.clip.kind !== "compound" && hasSound(p, x.clip)) :
  c.kind === "audio" || (c.kind === "video" && !!p.media.find((m) => m.id === c.mediaId)?.hasAudio);

/** 静音 / 打开：有音量关键帧时连同关键帧一起去掉，否则关不掉 */
export function mutePatch(c: Clip, mute: boolean): Record<string, unknown> {
  const patch: Record<string, unknown> = { volume: mute ? 0 : 1 };
  if (volumeKeys(c).length) patch.keyframes = c.keyframes!.filter((k) => k.property !== "volume");
  return patch;
}

/** 右键菜单：选中的有一段在响就全部静音，都静音了就全部打开 */
export function muteOps(p: Project, ids: string[]): Op[] {
  const list = p.tracks.filter((t) => !t.locked).flatMap((t) => t.clips).filter((c) => ids.includes(c.id) && hasSound(p, c));
  const mute = list.some((c) => !clipSilent(c));
  return list.filter((c) => clipSilent(c) !== mute).map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: mutePatch(c, mute) } }));
}

/** 这组操作是静音（不是打开） */
export const mutesAny = (ops: Op[]) => ops.some((o) => (o.args as { patch: { volume: number } }).patch.volume === 0);
