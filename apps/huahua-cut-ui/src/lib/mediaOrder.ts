// 素材栏的排序。只改显示，不动草稿。纯计算，scripts/media-order.test.mjs 有用例。
import type { Media } from "./types";

export type SortKey = "added" | "made" | "name" | "type" | "duration";
export interface Sort { key: SortKey; /** 反过来：近-远、Z-A、长-短 */ desc: boolean }
export const SORTS: { id: SortKey; name: string; /** 正序、倒序怎么称呼 */ ways: [string, string] }[] = [
  { id: "added", name: "导入时间", ways: ["远-近", "近-远"] },
  { id: "made", name: "创建时间", ways: ["远-近", "近-远"] },
  { id: "name", name: "名称", ways: ["A-Z", "Z-A"] },
  { id: "type", name: "文件类型", ways: ["视频在前", "音频在前"] },
  { id: "duration", name: "时长", ways: ["短-长", "长-短"] },
];
export const DEFAULT_SORT: Sort = { key: "added", desc: false };
export const readSort = (v: unknown): Sort => {
  const s = v as Partial<Sort> | null;
  return s && SORTS.some((x) => x.id === s.key) ? { key: s.key!, desc: !!s.desc } : DEFAULT_SORT;
};

export interface FileTime { at: number; byMod?: boolean }
export type Times = Record<string, FileTime>;
/** 创建时间：导入时记下的优先，老素材用引擎补读的；都没有时是 undefined */
export const madeOf = (m: Media, times: Times): FileTime | undefined => (m.madeAt ? { at: m.madeAt, byMod: m.madeByMod } : times[m.id]?.at ? times[m.id] : undefined);

// 名字里的数字按大小比（#2 在 #10 前），中文按拼音
const words = new Intl.Collator("zh-Hans-CN-u-co-pinyin", { numeric: true, sensitivity: "base" });
export const byName = (a: string, b: string) => words.compare(a, b);
const KINDS = ["video", "image", "audio"];
const ext = (name: string) => /\.([^.]+)$/.exec(name)?.[1].toLowerCase() || "";

/**
 * media 是草稿里的顺序，也就是导入的先后：老素材没有导入时间，靠它排，不会乱。
 * 其他排法分不出先后的，也照它排；读不到创建时间的放最后。
 */
export function sortMedia(media: Media[], sort: Sort, times: Times = {}): Media[] {
  if (sort.key === "added") return sort.desc ? [...media].reverse() : media;
  const way = sort.desc ? -1 : 1, rows = media.map((m, i) => ({ m, i, t: sort.key === "made" ? madeOf(m, times)?.at : undefined }));
  const by: Record<Exclude<SortKey, "added">, (a: (typeof rows)[0], b: (typeof rows)[0]) => number> = {
    made: (a, b) => (a.t === undefined || b.t === undefined ? (Number(a.t === undefined) - Number(b.t === undefined)) * way : a.t - b.t),
    name: (a, b) => byName(a.m.name, b.m.name),
    type: (a, b) => KINDS.indexOf(a.m.kind) - KINDS.indexOf(b.m.kind) || (byName(ext(a.m.name), ext(b.m.name)) || byName(a.m.name, b.m.name)) * way,
    duration: (a, b) => (a.m.kind === "image" ? 0 : a.m.durationUs) - (b.m.kind === "image" ? 0 : b.m.durationUs),
  };
  return rows.sort((a, b) => by[sort.key as keyof typeof by](a, b) * way || a.i - b.i).map((r) => r.m);
}
/** 文件夹只跟名称排序走，其他时候保持原样 */
export const sortFolders = (folders: string[], sort: Sort) => (sort.key === "name" ? [...folders].sort((a, b) => byName(a.split("/").pop()!, b.split("/").pop()!) * (sort.desc ? -1 : 1)) : folders);
