import { ask, choose } from "@/fx/confirm";
import { everyClip } from "@/lib/compound";
import { livePlan, syncPlans, useCut } from "@/lib/store";
import type { Media, Op, Project } from "@/lib/types";
import { shownOrder } from "./media/order";

/** 这些素材在时间线上用了几处，其中哪些轨道锁着 */
function usesOf(p: Project, ids: Set<string>) {
  let count = 0;
  const locked: string[] = [];
  for (const t of (useCut.getState().whole ?? p).tracks) {
    const n = [...everyClip([t])].filter(({ clip }) => clip.mediaId && ids.has(clip.mediaId)).length; // 复合片段里面的也算
    count += n;
    if (n && t.locked) locked.push(`「${t.name}」`);
  }
  return { count, locked };
}

function blocked() {
  const st = useCut.getState();
  if (!livePlan(st)) return false;
  st.toast("正在执行剪辑计划，按 Esc 停止后再删除", "info");
  void syncPlans();
  return true;
}

const refuse = (locked: string[]) => useCut.getState().toast(`锁定的轨道${locked.join("、")}上还在用，先解锁再删除`, "err");

/** 正在分析的有几个，删掉就停 */
function analysing(ids: Set<string>) {
  const a = useCut.getState().analysis;
  return a?.running ? a.media.filter((m) => ids.has(m.mediaId) && (m.status === "running" || m.status === "waiting")).length : 0;
}

/** 从草稿移除素材。时间线上在用的先问，片段和素材同一步删除 */
export async function deleteMedia(list: string[]) {
  const p = useCut.getState().project;
  if (!p || blocked()) return;
  const media = p.media.filter((m) => list.includes(m.id));
  if (!media.length) return;
  const ids = new Set(media.map((m) => m.id));
  const { count, locked } = usesOf(p, ids);
  if (locked.length) return refuse(locked);
  const what = media.length === 1 ? `「${media[0].name}」` : `这 ${media.length} 个素材`;
  if (count && !(await ask({ title: `删除${what}？`, body: `时间线上用了 ${count} 处，这些片段会一起删除。电脑上的原文件不受影响。`, ok: `删除素材和 ${count} 个片段`, danger: true }))) return;
  await remove([{ type: "delete_media", args: { mediaIds: [...ids], removeClips: count > 0 } }], "删除素材", ids);
}

async function remove(ops: Op[], label: string, ids: Set<string>) {
  const st = useCut.getState();
  const stopped = analysing(ids);
  if (!(await st.apply(ops, label))) return;
  st.selectMedia([]);
  st.toast(`已从草稿移除 ${ids.size} 个素材${stopped ? "，分析也停了" : ""}。Ctrl+Z 可以恢复`, "ok");
}

/** 删除文件夹：只删分组，或连同里面（含子文件夹）的素材一起移除 */
export async function deleteFolder(path: string) {
  const p = useCut.getState().project;
  if (!p || blocked()) return;
  const name = path.split("/").pop()!;
  const inside = p.media.filter((m) => m.folder === path || m.folder?.startsWith(path + "/"));
  const group = () => useCut.getState().apply([{ type: "delete_folder", args: { path } }], "删除文件夹");
  if (!inside.length) return void group();
  const ids = new Set(inside.map((m) => m.id));
  const { count, locked } = usesOf(p, ids);
  const pick = await choose({
    title: `删除文件夹「${name}」？`,
    body: `里面有 ${inside.length} 个素材。只删分组，素材会移到上一级；一起移除${count ? `，时间线上用到它们的 ${count} 个片段也会删除` : "，可以撤销"}。电脑上的文件不受影响。`,
    options: [{ id: "group", label: "只删分组" }, { id: "all", label: "连同素材移除", danger: true }],
  });
  if (pick === "group") return void group();
  if (pick !== "all") return;
  if (locked.length) return refuse(locked);
  await remove([{ type: "delete_folder", args: { path, withMedia: true, removeClips: count > 0 } }], "删除文件夹和素材", ids);
}

const within = (folders: string[]) => (m: Media) => folders.some((f) => m.folder === f || m.folder?.startsWith(f + "/"));

/** 选中的素材，加上选中的文件夹里的全部素材，按素材栏里的先后 */
export function pickedMedia(p: Project, ids: string[], folders: string[]): Media[] {
  const inside = within(folders);
  return shownOrder(p.media.filter((m) => ids.includes(m.id) || inside(m)));
}

export function movePicked(ids: string[], folders: string[], to: string) {
  const list = folders.filter((f) => f !== to && f.split("/").slice(0, -1).join("/") !== to);
  if (!ids.length && !list.length) return;
  void useCut.getState().apply([{ type: "move_media", args: { mediaIds: ids, folders: list, folder: to } }], "移到文件夹");
}

/** 删除素材栏里选中的。只有素材、只有一个文件夹时照原来的问法；混着选时一次问清楚，一步撤销 */
export async function deletePicked(ids = useCut.getState().mediaSel, folders = useCut.getState().folderSel) {
  if (!folders.length) return deleteMedia(ids);
  if (folders.length === 1 && !ids.length) return deleteFolder(folders[0]);
  const p = useCut.getState().project;
  if (!p || blocked()) return;
  const inside = p.media.filter(within(folders)), all = new Set([...ids, ...inside.map((m) => m.id)]);
  const every = usesOf(p, all), some = usesOf(p, new Set(ids));
  const what = [`${folders.length} 个文件夹`, ids.length && `${ids.length} 个素材`].filter(Boolean).join("和 ");
  const clips = (n: number) => (n ? `，时间线上用到它们的 ${n} 个片段也会删除` : "");
  const pick = await choose({
    title: `删除 ${what}？`,
    body: inside.length
      ? `文件夹里有 ${inside.length} 个素材。只删分组，它们会移到上一级${ids.length ? `，选中的 ${ids.length} 个素材照样删除${clips(some.count)}` : ""}；全部移除${clips(every.count)}。电脑上的文件不受影响。`
      : `文件夹是空的${clips(some.count)}。电脑上的文件不受影响。`,
    options: inside.length ? [{ id: "group", label: "只删分组" }, { id: "all", label: "全部移除", danger: true }] : [{ id: "all", label: "删除", danger: true }],
  });
  if (!pick) return;
  const whole = pick === "all", use = whole ? every : some;
  if (use.locked.length) return refuse(use.locked);
  const ops: Op[] = ids.length ? [{ type: "delete_media", args: { mediaIds: ids, removeClips: some.count > 0 } }] : [];
  for (const path of folders) ops.push({ type: "delete_folder", args: { path, withMedia: whole, removeClips: whole && every.count > 0 } });
  if (whole ? all.size : ids.length) return remove(ops, "删除素材和文件夹", whole ? all : new Set(ids));
  if (await useCut.getState().apply(ops, "删除文件夹")) useCut.getState().selectMedia([]);
}
