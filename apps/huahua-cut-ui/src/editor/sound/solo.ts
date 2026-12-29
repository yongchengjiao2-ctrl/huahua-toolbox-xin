// 独奏（「只听这一条」）和声音总开关。独奏写在工程里，导出也按它来；总开关只管这台机器上的预览，不写进工程。
import { create } from "zustand";
import type { Op, Project, Track } from "@/lib/types";
import { useCut } from "@/lib/store";
import { clipSilent, hasSound } from "./clips";
import { isKind, KIND_NAMES } from "../design/kinds";

/** 声音总开关。不保存：重新打开软件总是有声音的 */
export const useMaster = create<{ off: boolean }>(() => ({ off: false }));

const sounds = (t: Track) => t.kind === "audio" || t.kind === "video";
export const soloTracks = (p?: Project) => p?.tracks.filter((t) => t.solo && sounds(t)) || [];

/** 和轨道头一致的名字：声音设计的轨道写类别，其余画面从下往上 V1、V2，声音从上往下 A1、A2 */
export function soundName(p: Project, t: Track): string {
  if (isKind(t.soundKind)) return KIND_NAMES[t.soundKind];
  const v = p.tracks.filter((x) => x.kind === t.kind);
  return t.kind === "video" ? `V${v.length - v.indexOf(t)}` : `A${v.indexOf(t) + 1}`;
}

/** 「A1、A2、拟音」；三条以上连着的写成「A1–A4」 */
export function soundNames(p: Project, list: Track[]): string {
  const all = list.map((t) => soundName(p, t)), named = all.filter((s) => !/^[AV]\d+$/.test(s));
  const nums = all.filter((s) => /^[AV]\d+$/.test(s)).map((s) => [s[0], Number(s.slice(1))] as const).sort((a, b) => a[0].localeCompare(b[0]) || a[1] - b[1]);
  const out: string[] = [];
  for (let i = 0; i < nums.length;) {
    let j = i;
    while (nums[j + 1]?.[0] === nums[i][0] && nums[j + 1][1] === nums[j][1] + 1) j++;
    if (j - i >= 2) out.push(`${nums[i][0]}${nums[i][1]}–${nums[j][0]}${nums[j][1]}`);
    else for (let k = i; k <= j; k++) out.push(nums[k][0] + nums[k][1]);
    i = j + 1;
  }
  return [...out, ...named].join("、");
}

/** 只听一条自己静音着的轨道会全都没声：打开只听时把它的喇叭也打开，算同一步 */
const setSolo = (t: Track, solo: boolean): Op => ({ type: "set_track", args: { trackId: t.id, solo, ...(solo && t.muted ? { muted: false } : {}) } });

/** 点耳机：只听这一条，已经只有它就取消；add（按住 Ctrl）时只增减这一条 */
export function soloOps(p: Project, t: Track, add: boolean): Op[] {
  if (add) return [setSolo(t, !t.solo)];
  const others = soloTracks(p).filter((x) => x.id !== t.id);
  if (t.solo) return others.length ? [...others.map((x) => setSolo(x, false)), ...(t.muted ? [setSolo(t, true)] : [])] : [setSolo(t, false)];
  return [...others.map((x) => setSolo(x, false)), setSolo(t, true)];
}

/** 点耳机，并说明顺手做了什么、为什么还是没声 */
export async function hearOnly(t: Track, add: boolean): Promise<void> {
  const s = useCut.getState(), p = s.project, ops = p ? soloOps(p, t, add) : [];
  if (!p || !ops.length || !(await s.apply(ops, "只听轨道"))) return;
  const on = ops.some((o) => o.args?.trackId === t.id && o.args?.solo) || (t.solo && ops.every((o) => o.args?.trackId !== t.id));
  if (!on) return;
  const loud = t.clips.filter((c) => hasSound(p, c)), name = soundName(p, t);
  if (!loud.length) s.toast(`「${name}」上没有声音片段，只听它不会有声音`, "info");
  else if (loud.every(clipSilent)) s.toast(`「${name}」上的片段自己静音了，要在片段上打开声音`, "info");
  else if (t.muted) s.toast("已打开这条轨道的声音", "ok");
}

/** 取消所有「只听」，一步可撤销 */
export async function openAll(): Promise<void> {
  const s = useCut.getState(), on = soloTracks(s.project);
  if (on.length) await s.apply(on.map((t) => setSolo(t, false)), "全部打开声音");
}

/** 被别的轨道的「只听」压住、没有声音的原因；不是这种情况返回空 */
export function hushedBy(p: Project, t: Track): string {
  if (t.solo || !sounds(t)) return "";
  const on = soloTracks(p);
  return on.length ? soundNames(p, on) : "";
}
