import { useState } from "react";
import { planPrice,testPlan } from "./releasePrice";
import { ChatSend } from "./ChatSend";
import { useCut } from "@/lib/store";
import type { AICatalog } from "@/lib/types";
import { AutoText } from "@/ui/AutoText";
import { Generate } from "./PublishedPlans";

export function PublishedAgent({catalog}: {catalog: AICatalog}) {
  const [busy,setBusy]=useState(false);
  const selection=useCut(s=>s.selection);
  const project = useCut(s => s.project);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const [text, setText] = useState("");
  const plan = catalog.release?.plans.find(p => p.featureId === "cut.agent" && p.hash && p.planId && !("selected" in p && p.selected === false));
  const reason=!owner?"请先登录花花工具箱":
    catalog.configOffline?"当前离线，请重新连接后发送":
    catalog.configOwner!==owner?"正在同步当前账号，请稍后再试":
    catalog.release?.restricted?"当前账号没有对话权限":
    catalog.runtimeMode==="off"?"管理员已关闭 AI 调用":
    catalog.runtimeMode==="test"&&!testPlan(catalog,owner)?"测试期间仅指定账号可发送":
    catalog.billingLocked?"后台计费已锁定，暂不能发送":
    !project?"请先打开草稿":!plan?"当前没有已发布的对话方案":"";
  const rates = plan?.rates || [];
  const instruction = text.trim();
  const selected=selection.filter(id=>project?.tracks.some(track=>track.clips.some(c=>c.id===id)));
  const turn = {selected,owner:owner || "", projectId:project?.id||"", revision:project?.rev||0, hash:plan?.hash||"", instruction};
  const scope = ["指令", "片段与素材信息"];
  if (project?.script) scope.push("剧本");
  if (rates.some(r => r.featureId === "cut.vision")) scope.push("画面抽帧");
  if (rates.some(r => r.featureId === "cut.asr")) scope.push("音频");
  return <div className="chat-foot r17-chat" aria-busy={busy} data-published-agent={plan?.planId||""}>
    <div className="chat-ctx"><b>{plan?.planName||"对话改片"}</b><span>{plan&&planPrice(plan,testPlan(catalog,owner))}</span></div>
    <small>已选 {selected.length} 个片段 · 预览后手动应用</small>
      <div className="chat-in">
        <AutoText disabled={busy||!!reason} aria-label="本轮改片指令" value={text} minRows={2} maxRows={5} maxLength={4000}
          placeholder="例如，将第一段的结束时间提前 1 秒"
          onKeyDown={e => e.stopPropagation()} onChange={e => setText(e.target.value)} />
      </div>
    {plan&&project?<Generate turn={turn} plan={plan} disabled={!!reason} reason={reason} agent ready={!!instruction}
      scope={"发送"+scope.join("、")} label="发送" onBusy={setBusy} onDone={()=>setText("")}/>:
      <ChatSend reason={reason} scope={"发送"+scope.join("、")}/>}
  </div>;
}
