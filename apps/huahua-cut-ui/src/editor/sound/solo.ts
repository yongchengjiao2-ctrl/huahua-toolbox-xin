// 独奏（「只听这一条」）和声音总开关。独奏写在工程里，导出也按它来；总开关只管这台机器上的预览，不写进工程。
import { create } from "zustand";
import type { Op, Project, Track } from "@/lib/types";
import { useCut } from "@/lib/store";

/** 声音总开关。不保存：重新打开软件总是有声音的 */
export const useMaster = create<{ off: boolean }>(() => ({ off: false }));

const sounds = (t: Track) => t.kind === "audio" || t.kind === "video";
export const soloTracks = (p?: Project) => p?.tracks.filter((t) => t.solo && sounds(t)) || [];

/** 和轨道头一致的名字：画面从下往上 V1、V2，声音从上往下 A1、A2 */
export function soundName(p: Project, t: Track): string {
  const v = p.tracks.filter((x) => x.kind === t.kind);
  return t.kind === "video" ? `V${v.length - v.indexOf(t)}` : `A${v.indexOf(t) + 1}`;
}

/** 「A1、A2」；三条以上连着的写成「A1–A4」 */
export function soundNames(p: Project, list: Track[]): string {
  const nums = list.map((t) => soundName(p, t)).map((s) => [s[0], Number(s.slice(1))] as const).sort((a, b) => a[0].localeCompare(b[0]) || a[1] - b[1]);
  const out: string[] = [];
  for (let i = 0; i < nums.length;) {
    let j = i;
    while (nums[j + 1]?.[0] === nums[i][0] && nums[j + 1][1] === nums[j][1] + 1) j++;
    if (j - i >= 2) out.push(`${nums[i][0]}${nums[i][1]}–${nums[j][0]}${nums[j][1]}`);
    else for (let k = i; k <= j; k++) out.push(nums[k][0] + nums[k][1]);
    i = j + 1;
  }
  return out.join("、");
}

const setSolo = (t: Track, solo: boolean): Op => ({ type: "set_track", args: { trackId: t.id, solo } });

/** 点耳机：只听这一条，已经只有它就取消；add（按住 Ctrl）时只增减这一条 */
export function soloOps(p: Project, t: Track, add: boolean): Op[] {
  if (add) return [setSolo(t, !t.solo)];
  const others = soloTracks(p).filter((x) => x.id !== t.id);
  if (t.solo) return others.length ? others.map((x) => setSolo(x, false)) : [setSolo(t, false)];
  return [...others.map((x) => setSolo(x, false)), setSolo(t, true)];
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
