import { useState } from "react";
import { AudioLines } from "lucide-react";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";

export function VoiceSplit() {
  const [busy, setBusy] = useState(false);
  async function sync() {
    const { project, selection, toast } = useCut.getState();
    if (!project || busy) return;
    const clipIds = project.tracks.filter(t => t.kind === "audio")
      .flatMap(t => t.clips).filter(c => selection.includes(c.id)).map(c => c.id);
    setBusy(true);
    try {
      const reply = await api.sfxOps(project.id, [{ type: "split_voice", args: { clipIds } }], "原声按画面分割", project.rev);
      const current = useCut.getState().project;
      if (current?.id !== project.id || current.rev > reply.project.rev) return;
      useCut.setState({project:reply.project,history:reply.history});
      toast(reply.results[0]?.info || "已同步原声", "ok");
    } catch (e) {
      toast(e instanceof Error ? e.message : "原声同步失败", "info");
    } finally { setBusy(false); }
  }
  return <button className="btn ghost tl-smart" disabled={busy} onClick={() => void sync()}
    title="按主轨画面切点分割英文原声。选中配音片段可只切选中部分，跳过锁定轨、配乐和音效。">
    <AudioLines />{busy ? "同步中" : "原声分割"}
  </button>;
}
