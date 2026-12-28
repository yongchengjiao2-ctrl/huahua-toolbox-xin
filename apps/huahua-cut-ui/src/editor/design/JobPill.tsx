import { Check, CircleAlert } from "lucide-react";
import { useCut } from "@/lib/store";
import { isLive, panelOpen, showJob, useSound, useSoundSync, viewOf } from "./state";

/** 顶栏的小进度：收起后、切到别的草稿时都看得见；点一下回到那个任务 */
export function SoundPill() {
  useSoundSync();
  const jobs = useSound((s) => s.jobs), unseen = useSound((s) => s.unseen), watched = useSound((s) => (viewOf(s) === "run" ? s.jobId : ""));
  const open = useCut((s) => { void s.leftTab; void s.inside; void s.view; return panelOpen(useSound.getState().tab); }), pid = useCut((s) => s.project?.id);
  const list = Object.values(jobs), live = list.filter(isLive), mine = unseen.map((id) => jobs[id]).filter((j) => j && !isLive(j));
  const j = mine.at(-1) || live.find((x) => !(open && x.jobId === watched && x.projectId === pid)) || undefined;
  if (!j) return null;
  const run = isLive(j), pct = Math.round(j.percent || 0), bad = j.step === "failed" || j.step === "needsPlace";
  const text = run ? (j.paused ? "声音已暂停" : `声音 ${pct}%`) : j.step === "failed" ? "声音没做成" : j.step === "needsPlace" ? "声音待放置" : "声音已完成";
  return (
    <button type="button" className={`pill snd-pill${run ? "" : bad ? " bad" : " ok"}`} title={run ? "预计进度，点开看详情" : "点开查看"} onClick={() => void showJob(j)}>
      {run ? <span className="snd-dot" style={{ "--p": pct } as React.CSSProperties} aria-hidden /> : bad ? <CircleAlert /> : <Check />}
      <span role="status">{text}</span>{live.length + mine.length > 1 && <em>{live.length + mine.length}</em>}
    </button>
  );
}
