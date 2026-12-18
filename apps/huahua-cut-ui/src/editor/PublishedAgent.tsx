import { useState } from "react";
import { planPrice } from "./releasePrice";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AICatalog } from "@/lib/types";
import { AutoText } from "@/ui/AutoText";
import { ConfirmedTasks, PlanConfirmation } from "./PublishedPlans";

export function PublishedAgent({catalog}: {catalog: AICatalog}) {
  const selection=useCut(s=>s.selection);
  const project = useCut(s => s.project);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const [text, setText] = useState("");
  const [notice, setNotice] = useState("");
  const plan = catalog.release?.plans.find(p => p.featureId === "cut.agent" && p.hash && p.planId);
  if (!project || !plan) return null;
  const locked = !owner || catalog.configOwner !== owner || !!catalog.billingLocked ||
    !!catalog.configOffline || !!catalog.release?.restricted;
  const rates = plan.rates || [];
  const instruction = text.trim();
  const selected=selection.filter(id=>project.tracks.some(track=>track.clips.some(c=>c.id===id)));
  const turn = {selected,owner:owner || "", projectId:project.id, revision:project.rev, hash:plan.hash, instruction};
  const scope = ["选中片段编号","已保存剧本", "本轮指令", "素材和片段的编号、类型与时间信息"];
  if (rates.some(r => r.featureId === "cut.vision")) scope.push("画面抽帧");
  if (rates.some(r => r.featureId === "cut.asr")) scope.push("音频");
  async function undo(revision: number) {
    try {
      await api.undo(turn.projectId, revision);
      if (useCut.getState().project?.id === turn.projectId) await useCut.getState().reloadProject();
      setNotice("已撤销本次时间线修改。任务费用请查看钱包流水。");
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "撤销失败，请核对草稿版本");
    }
  }
  return <div className="chat-foot" data-published-agent={plan.planId} style={{maxHeight:"58%",overflowY:"auto"}}>
    {owner && <ConfirmedTasks api={api} projectId={project.id} project={project} catalog={catalog}
      owner={owner} agentView undo={undo} />}
    {notice && <small role="status">{notice}</small>}
    <b>{plan.planName}</b>
    <small>已选 {selected.length} 个片段 · 先预览改片动作，确认后才改动草稿。</small>
    <small>参考价 · {planPrice(plan)}，以实际报价为准。</small>
    {locked ? <div className="chat-off">请核对登录、网络和计费锁定状态，当前无法发送。</div> : <>
      <div className="chat-in">
        <AutoText aria-label="本轮改片指令" value={text} minRows={2} maxRows={5} maxLength={4000}
          placeholder="例如，将第一段的结束时间提前 1 秒"
          onKeyDown={e => e.stopPropagation()} onChange={e => setText(e.target.value)} />
      </div>
      <small>报价只提交摘要和用量。点击上传并执行后发送{scope.join("、")}，不发送对话历史。</small>
      {instruction && <PlanConfirmation api={api} key={JSON.stringify([catalog.release?.version,turn])}
        projectId={project.id} owner={owner} hash={plan.hash} disabled={locked} turn={turn} fromAgent
        onConfirmed={() => {setText("");setNotice("已冻结，请在已确认任务中执行。");}} />}
    </>}
  </div>;
}
