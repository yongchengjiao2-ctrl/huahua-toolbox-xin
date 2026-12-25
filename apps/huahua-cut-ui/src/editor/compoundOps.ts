// 新建、解除、打开复合片段。菜单、快捷键、属性栏都走这里。
import { isCompound } from "@/lib/compound";
import { findClip, livePlan, useCut } from "@/lib/store";
import { landed, say } from "./land";

const busy = () => {
  if (!livePlan(useCut.getState())) return false;
  say("正在执行剪辑计划，按 Esc 停止后再修改");
  return true;
};

export async function makeCompound(ids = useCut.getState().selection) {
  const s = useCut.getState(), real = ids.filter((id) => findClip(s.project, id));
  if (!real.length) return say("先选中要合成的片段");
  if (busy()) return;
  await s.apply([{ type: "create_compound", args: { clipIds: real } }], "新建复合片段", (r) => {
    landed(r[0]?.clipIds || []);
    say(r[0]?.info || "已合成一段，双击进去改里面的内容");
  });
}

export async function openUp(ids = useCut.getState().selection) {
  const s = useCut.getState(), real = ids.filter((id) => isCompound(findClip(s.project, id)?.clip));
  if (!real.length) return say("选中的不是复合片段");
  if (busy()) return;
  await s.apply(real.map((clipId) => ({ type: "dissolve_compound", args: { clipId } })), "解除复合片段", (r) => {
    landed(r.flatMap((x) => x.clipIds || []));
    const info = r.map((x) => x.info).find(Boolean);
    if (info) say(info);
  });
}

export function enterCompound(id: string) {
  if (busy()) return;
  void useCut.getState().enter(id);
}
