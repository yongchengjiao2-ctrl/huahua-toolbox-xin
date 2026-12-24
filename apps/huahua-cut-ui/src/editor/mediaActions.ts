import { ask, choose } from "@/fx/confirm";
import { livePlan, syncPlans, useCut } from "@/lib/store";
import type { Project } from "@/lib/types";

/** 这些素材在时间线上用了几处，其中哪些轨道锁着 */
function usesOf(p: Project, ids: Set<string>) {
  let count = 0;
  const locked: string[] = [];
  for (const t of p.tracks) {
    const n = t.clips.filter((c) => c.mediaId && ids.has(c.mediaId)).length;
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

async function remove(ops: { type: string; args: Record<string, unknown> }[], label: string, ids: Set<string>) {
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
