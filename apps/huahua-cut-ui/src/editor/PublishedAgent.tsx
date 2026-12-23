import { type ReactNode, useState } from "react";
import { testPlan, timelineUs } from "./releasePrice";
import { ChatSend } from "./ChatSend";
import { useAgentSkill } from "@/lib/agentSkill";
import { useCut } from "@/lib/store";
import type { AICatalog } from "@/lib/types";
import { LocalSend } from "./LocalChat";
import { useSpeech } from "@/lib/speech";
import { parseLocalEdit } from "@/lib/localEdit";
import { Generate } from "./PublishedPlans";
import { Composer } from "./Composer";
import { useAgentBusy } from "./AgentRound";
import { SpeechHint } from "./SpeechSetup";

/** 已发布对话 Skill 的输入框。报价、确认、执行都带所选 Skill 的方案编号 */
export function PublishedAgent({catalog,text,setText,session,localOnly="",skill,foot}: {
  catalog:AICatalog;text:string;setText:(s:string)=>void;session:string;localOnly?:string;skill:ReactNode;foot?:ReactNode;
}) {
  const [busy,setBusy]=useState(false);
  const selection=useCut(s=>s.selection);
  const project = useCut(s => s.project);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const local=parseLocalEdit(text);
  const {plan}=useAgentSkill();
  // 云端支持多轮时，Agent 自己看画面、读台词、排计划；旧云端沿用一次给出动作的方式
  const multi=!!catalog.agentTurns;
  const working=useAgentBusy(project?.id);
  const reason=!owner?"请先登录":
    catalog.configOffline?"当前离线，请重新连接后发送":
    catalog.configOwner!==owner?"正在同步当前账号，请稍后再试":
    catalog.release?.restricted?"当前账号没有对话权限":
    catalog.runtimeMode==="off"?"管理员已关闭 AI 调用":
    catalog.runtimeMode==="test"&&!testPlan(catalog,owner)?"测试期间仅指定账号可发送":
    catalog.billingLocked?"站长还没有开放收费功能，暂不能发送":
    !project?"请先打开草稿":!plan?"站长还没有发布 Skill":multi&&working?"上一个任务还没结束，请等它完成或先停止":
    plan.pricing?.unit==="minute"&&plan.pricing.basis==="output"&&!timelineUs(project)?"先把素材放到时间线，这个 Skill 按时间线的时长收费":"";
  const rates = plan?.rates || [];
  const heard = useSpeech(s => s.status?.state === "ready");
  const instruction = text.trim();
  const selected=selection.filter(id=>project?.tracks.some(track=>track.clips.some(c=>c.id===id)));
  const turn = {selected,owner:owner || "", projectId:project?.id||"", revision:project?.rev||0, hash:plan?.hash||"", instruction, ...(multi?{multi:true}:{})};
  const scope = ["指令", "片段与素材信息"];
  if (project?.script) scope.push("剧本");
  if (multi || rates.some(r => r.featureId === "cut.vision")) scope.push(multi ? "它要看的画面截图（不传原视频）" : "画面抽帧");
  const cloudSpeech = rates.some(r => r.featureId === "cut.asr");
  if (cloudSpeech && !(multi && heard)) scope.push(multi ? "需要识别台词的声音" : "音频");
  return <>{multi&&!local&&!localOnly&&plan&&<SpeechHint cloudSpeech={cloudSpeech}/>}<Composer busy={busy} text={text} setText={setText} planId={plan?.planId||""} placeholder={localOnly?"比如：为我增加一个背景音乐":"说说想怎么剪，@ 引用素材"} skill={skill} foot={foot}
    send={local?<LocalSend text={text} scope={session} onDone={()=>setText("")}/>:localOnly?
      <ChatSend price="本机免费" reason={text.trim()?localOnly:"请输入本机指令，或点上方示例"} scope="本机指令只在这台电脑上分析和预览，不上传、不扣积分。"/>:plan&&project?<Generate turn={turn} plan={plan} disabled={!!reason} reason={reason} agent ready={!!instruction}
      scope={"发送"+scope.join("、")+(plan.pricing?.unit==="minute"?"。"+(plan.pricing.basis==="output"?"按时间线的时长收费":"按导入视频的总时长收费")+(plan.pricing.rounding==="ceil"?"，不足一分钟按一分钟算":""):"")} label="发送" onBusy={setBusy} onDone={()=>setText("")}/>:
      <ChatSend reason={reason} scope={"发送"+scope.join("、")}/>}/></>;
}
