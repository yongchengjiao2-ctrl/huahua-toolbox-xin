import { useState } from "react";
import { testPlan } from "./releasePrice";
import { ChatSend } from "./ChatSend";
import { useCut } from "@/lib/store";
import type { AICatalog } from "@/lib/types";
import { AutoText } from "@/ui/AutoText";
import { LocalSend } from "./LocalChat";
import { parseLocalEdit } from "@/lib/localEdit";
import { Generate } from "./PublishedPlans";
import { ChatRefs } from "./ChatRefs";

export function PublishedAgent({catalog,text,setText,session,localOnly=""}: {catalog:AICatalog;text:string;setText:(s:string)=>void;session:string;localOnly?:string}) {
  const [busy,setBusy]=useState(false);
  const selection=useCut(s=>s.selection);
  const project = useCut(s => s.project);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const local=parseLocalEdit(text);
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
      <ChatRefs/>
      <div className="chat-in">
        <AutoText disabled={busy} aria-label="本轮改片指令" value={text} minRows={2} maxRows={5} maxLength={4000}
          placeholder={localOnly?"比如：为我增加一个背景音乐":"继续说你想怎么改…"}
          onKeyDown={e => e.stopPropagation()} onChange={e => setText(e.target.value)} />
      </div>
    {local?<LocalSend text={text} scope={session} onDone={()=>setText("")}/>:localOnly?
      <ChatSend price="本机免费" reason={text.trim()?localOnly:"请输入本机指令，或点上方示例"} scope="本机指令只在这台电脑上分析和预览，不上传、不扣积分。"/>:plan&&project?<Generate turn={turn} plan={plan} disabled={!!reason} reason={reason} agent ready={!!instruction}
      scope={"发送"+scope.join("、")} label="发送" onBusy={setBusy} onDone={()=>setText("")}/>:
      <ChatSend reason={reason} scope={"发送"+scope.join("、")}/>}
  </div>;
}
