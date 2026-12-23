import { Fragment, type ReactNode } from "react";
import { clipLabel } from "./ChatRefs";
import { CloudOff } from "lucide-react";
import { EmptyState } from "@hh/ui";
import { NextSteps } from "./nextSteps";
import { ChatRound,chatReason,type FeedItem } from "./ChatRound";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import { useAccountBalance, refreshAccountBalance } from "@/lib/balance";
import type { ClientPlan } from "@/lib/types";
import { useState, useEffect, useRef, useLayoutEffect } from "react";
import { ChatSend } from "./ChatSend";
import { requestRecharge } from "./TopBar";
import { ask } from "@/fx/confirm";
import { agentPlans, skillName } from "@/lib/agentSkill";
import { measureText,minuteEstimate,planPrice,testPlan,type Measure } from "./releasePrice";
import { create } from "zustand";
import { AgentRound } from "./AgentRound";
import type { EditAction, AgentTurn, PlanQuote, ExecutionPreview, CutProgress } from "@/lib/api";
import type { AICatalog, Project } from "@/lib/types";

type QuoteAPI = Pick<typeof import("@/lib/api").api, "taskQuote" | "taskConfirm" | "runPublished" | "applyPublished" | "taskProgress" | "cancelPublished" | "previewPublished" | "agentStart">;

export function PublishedPlans({ catalog, project, api, owner, refresh }: { refresh?: () => Promise<void>; owner?: string; catalog: AICatalog; project?: Project; api: QuoteAPI }) {
  const { release } = catalog;
  const [expanded,setExpanded]=useState<Record<string,boolean>>({});
  if (!release) return project && owner ? <ConfirmedTasks api={api} projectId={project.id} owner={owner} /> : null;
  return (
    <section aria-label="已发布方案">
      {project && <ConfirmedTasks owner={owner} api={api} projectId={project.id} catalog={catalog} project={project} />}
      <div className="subhead" aria-live="polite">
        剪辑方案 · {catalog.configOffline ? "离线缓存" : release.revision ? "当前版本" : "发布清单"} {release.revision || ""}
        {refresh && <button type="button" className="btn ghost" onClick={refresh}>刷新方案</button>}
      </div>
      {!release.plans.length && (catalog.configOffline||!release.version ? <div className="cap-note">{catalog.configOffline ? "暂时无法同步，重连后自动更新" : "正在同步发布清单…"}</div> :
        <EmptyState size="sm" icon={<CloudOff/>} title={release.restricted ? "当前账号没有云端 AI 权限" : "站长尚未发布云端 AI 方案"}
          reason={release.restricted ? "开通会员或请站长给这个账号开权限后，这里会列出可用方案和单价。下方本机功能免费可用。" : "后台还没有发布配音、字幕等云端方案和价格。下方本机功能免费可用。"}
          actions={<NextSteps what="云端 AI 工具" membership={!!release.restricted}/>}/>)}
      {release.plans.filter(p=>!("selected" in p&&p.selected===false)).map(plan => (
        <details className="cap" key={[owner, project?.id, plan.hash].join(":")}
          onToggle={e=>{const open=e.currentTarget.open;setExpanded(prev=>({...prev,[plan.hash]:open}))}} data-feature-id={plan.featureId} data-plan-id={plan.planId}>
          <summary style={{cursor: "pointer"}}>{plan.name} · {plan.planName}
            <small> · {planPrice(plan,testPlan(catalog,owner))}</small>
          </summary>
          <div className="cap-note">{plan.summary}</div>
          {!testPlan(catalog,owner)&&!("pricing" in plan && plan.pricing) && plan.rates.map((rate, i) => <div key={i} className="cap-note">步骤 {i+1} · {rate.micros / 1e6} 积分/{rate.unit}</div>)}
          {project && plan.featureId === "cut.agent" && <p className="cap-note">请在右侧对话中输入本轮改片指令。</p>}
          {project && ["cut.sfx.video","cut.sfx.text"].includes(plan.featureId) && <p className="cap-note">请在左侧「音频」里选择片段和声音要求。</p>}
          {project && plan.featureId === "cut.copywrite" && <p className="cap-note">请在右侧「粗剪向导」里填写要求。</p>}
          {project && !["cut.agent","cut.copywrite","cut.sfx.video","cut.sfx.text"].includes(plan.featureId) && <ProjectGenerate owner={owner} api={api} project={project} plan={plan} expanded={!!expanded[plan.hash]}
            disabled={!!catalog.billingLocked || !!catalog.configOffline || !!release.restricted || catalog.configOwner !== owner} />}
        </details>
      ))}
    </section>
  );
}

type PricedPlan=ClientPlan & {pricing?:{unit:string;points:number;basis:string;rounding:string;secondMicros?:number;ttsExtraPoints?:number;sfxExtraPoints?:number}};
type ProjectInput=Pick<AgentTurn,"owner"|"projectId"|"revision"|"hash">;
type GenerationInput=AgentTurn|ProjectInput;
function agentTurn(input:GenerationInput):AgentTurn|undefined{
  return "instruction" in input?input:undefined;
}

// Ordinary plans use the saved project directly. Never send an empty chat turn.
export function ProjectGenerate({owner,api,project,plan,disabled,expanded=true}:{
  owner?:string;api:QuoteAPI;project:Project;plan:PricedPlan;disabled:boolean;expanded?:boolean;
}){
  const features=[plan.featureId,...plan.rates.map(r=>r.featureId)];
  const data=["素材与片段信息"];
  if(project.script)data.unshift("已保存剧本");
  if(features.includes("cut.vision"))data.push("画面抽帧");
  if(features.includes("cut.asr"))data.push("素材音频（云端识别，按价收费；上面的「识别字幕」在本机识别，免费）");
  const second=plan.pricing?.unit==="second";
  const needsScript=plan.featureId==="cut.tts"&&!project.script?.trim();
  const micros=plan.pricing?.secondMicros;
  const invalidRate=second&&(micros==null||!Number.isSafeInteger(micros)||micros<=0);
  const turn={owner:owner||"",projectId:project.id,revision:project.rev,hash:plan.hash};
  return <div className="cap-note r17-project">
    {needsScript&&<p>请先在项目中保存配音剧本。</p>}
    <Generate turn={turn} plan={plan} client={api} disabled={disabled||!owner||!plan.hash}
      ready={!needsScript&&!invalidRate} defer={!expanded}
      label="生成" scope={"发送"+data.join("、")+"。"+(second?"按生成时长计费，显示费用上限。":"")+"预览后手动应用。"}/>
  </div>;
}

const measured=(q:PlanQuote):Measure|undefined=>{
  const line=q.lines.find(l=>l.kind==="plan"&&l.unit==="minute"&&l.durationUs);
  return line&&{us:line.durationUs!,minutes:line.pricing?.rounding==="exact"?undefined:line.units,micros:q.finalMicros};
};

// A quote only measures inputs. Only an explicit click may reserve funds and execute.
export function Generate({turn,plan,disabled,reason,extras,prepare,defer,agent,scope,ready=true,onDone,onBusy,label,client=api}:{
  turn:GenerationInput; plan:PricedPlan; client?:QuoteAPI;
  disabled:boolean; reason?:string; extras?:string[]; defer?:boolean; prepare?:()=>Promise<number|void>; agent?:boolean;
  scope:string; ready?:boolean; onDone?:()=>void; onBusy?:(busy:boolean)=>void; label:string;
}) {
  const account=useAccountBalance();
  const catalog=useCut(s=>s.catalog);
  const test=testPlan(catalog,turn.owner);
  const runtime=catalog?.runtimeRev;
  const version=JSON.stringify([catalog?.release?.version,catalog?.runtimeMode,runtime,test]);
  const {owner,projectId,hash}=turn;
  const binding=JSON.stringify([version,turn,extras,disabled]);
  const [offer,setOffer]=useState<{binding:string;micros:number;measure?:Measure}>();
  const [error,warn]=useState("");
  const [busy,setBusy]=useState(false);
  const active=useRef(false);
  const submitting=useRef(false);
  // Keep the same reservation key if the confirmation response was lost.
  const retry=useRef<{binding:string;q:PlanQuote;key:string}|undefined>(undefined);
  const price=plan.pricing;
  const base=price?.unit==="free"?0:price?.unit==="call"?price.points:undefined;
  const estimate=test?0:base==null?undefined:Math.round((base+(extras?.includes("cut.tts")?price?.ttsExtraPoints||0:0)+(extras?.includes("cut.sfx.text")?price?.sfxExtraPoints||0:0))*1e6);
  const project=useCut(s=>s.project);
  // 按分钟的先在本机算出这次大约多少，时间线一变就跟着变；服务器的报价回来后以它为准
  const minute=!test&&agent?minuteEstimate(plan,project):undefined;
  const quoted=offer?.binding===binding?offer:undefined;
  const raw=quoted?.measure??minute;
  const measure=raw&&{...raw,media:minute?.media};
  const amount=quoted?.micros??estimate??minute?.micros;
  const low=account.status==="ready"&&account.owner===owner&&account.balance!=null&&amount!=null&&amount>0&&Math.round(account.balance*1e6)<amount;
  function check(t:GenerationInput){
    const s=useCut.getState(), c=s.catalog;
    if(!active.current||!s.cloud.loggedIn||s.cloud.user?.id!==owner||c?.configOwner!==owner||c.billingLocked||
      c.configOffline||!c.release||c.release.restricted||JSON.stringify([c.release.version,c.runtimeMode,c.runtimeRev,testPlan(c,owner)])!==version||!c.release.plans.some(p=>p.hash===hash&&!("selected" in p&&p.selected===false))||
      s.project?.id!==projectId||s.project.rev!==t.revision||
      (agent&&JSON.stringify(s.selection.filter(id=>s.project?.tracks.some(x=>x.clips.some(y=>y.id===id))))!==JSON.stringify(agentTurn(t)?.selected)))
      throw Error("账号、选区或项目已变化，请重新核对");
  }
  async function quote(t:GenerationInput){
    check(t);
    const q=await client.taskQuote(projectId,hash,agentTurn(t),extras);
    check(t);
    if(!!q.testAccess!==test || (runtime??0)!==(q.runtimeRev??0) ||
      test&&(q.finalMicros!==0||q.lines.some(l=>l.finalMicros!==0)))throw Error("运行模式已变化，请刷新后核对价格");
    if(!q.quoteId||!q.requestDigest||!(Date.parse(q.expiresAt)>Date.now())||!Number.isSafeInteger(q.finalMicros)||q.finalMicros<0||
       q.lines.reduce((n,l)=>n+l.finalMicros,0)!==q.finalMicros||
       extras?.some(id=>!q.lines.some(l=>l.kind==="extra"&&l.featureId===id)))throw Error("价格已失效，请重试");
    return q;
  }
  useLayoutEffect(()=>{active.current=true;return ()=>{active.current=false}},[]);
  useEffect(()=>{
    if(busy)return;
    warn("");
    if(disabled||!ready||estimate!=null||defer)return;
    let stale=false;
    const timer=setTimeout(()=>quote(turn).then(q=>{
      if(!stale&&!submitting.current)setOffer({binding,micros:q.finalMicros,measure:measured(q)});
    }).catch(e=>{if(!stale&&!submitting.current)warn(e.message)}),500);
    return ()=>{stale=true;clearTimeout(timer)};
  },[binding,ready,defer]);
  async function start(){
    if(submitting.current||disabled||!ready||low)return;
    // 设置 → 积分与账号 →「生成前确认」：超过设定积分先问一声，不确认就什么都不发
    const limit=useCut.getState().settings.confirmCost||0;
    if(limit>0&&amount!=null&&amount>limit*1e6){
      submitting.current=true;
      const go=await ask({title:"这次预计 "+amount/1e6+" 积分，继续吗？",body:(measure?measureText(measure)+"。":"")+"超过了你设置的 "+limit+" 积分提醒线。成功才扣，失败自动退回。",ok:"继续"});
      submitting.current=false;
      if(!go||!active.current)return;
    }
    const sentAt=Date.now();
    const draftId=agent?crypto.randomUUID():"";
    if(agent)useConfirmed.setState({[draftId]:{owner,projectId,sentAt,taskId:draftId,micros:0,skill:skillName(plan),
      fromAgent:true,turn:agentTurn(turn),checking:true,pending:true}});
    const clearDraft=()=>{
      if(!draftId||!useConfirmed.getState()[draftId])return;
      const copy={...useConfirmed.getState()};
      delete copy[draftId];
      useConfirmed.setState(copy,true);
    };
    submitting.current=true;
    setBusy(true);onBusy?.(true);warn("");
    try{
      check(turn);
      const revision=prepare?await prepare():turn.revision;
      if(typeof revision!=="number")return;
      const input={...turn,revision};
      const currentBinding=JSON.stringify([version,input,extras,disabled]);
      const previous=retry.current?.binding===currentBinding?retry.current:undefined;
      if(previous&&Date.parse(previous.q.expiresAt)<=Date.now()){
        retry.current=undefined;
        throw Error("上次确认结果未知，请先核对钱包流水及任务记录");
      }
      const q=previous?.q??await quote(input);
      if(q.finalMicros!==amount){
        setOffer({binding:currentBinding,micros:q.finalMicros,measure:measured(q)});
        warn(amount==null?"已算出本次费用，请核对后再点击":"价格已变化，请核对后再点击");
        return;
      }
      const wallet=await refreshAccountBalance();
      check(input);
      if(wallet.owner!==owner||amount>0&&(wallet.status!=="ready"||wallet.balance==null||!Number.isFinite(wallet.balance)))
        throw Error("暂时无法核实余额，请重试");
      if(amount>0&&Math.round(wallet.balance!*1e6)<amount)throw Error("余额不足");
      if(!(Date.parse(q.expiresAt)>Date.now()))throw Error("价格已失效，请重试");
      const request=previous??{binding:currentBinding,q,key:crypto.randomUUID()};
      retry.current=request;
      const result=await client.taskConfirm(q,request.key,agentTurn(input));
      retry.current=undefined;
      const id=result.taskId;
      const task:Confirmed={sentAt,skill:agent?skillName(plan):undefined,owner,projectId,taskId:id,runtime,micros:result.confirmedMicros,turn:agentTurn(input),source:input,fromAgent:agent,selectedExtras:extras,pending:true};
      const known=useConfirmed.getState()[id];
      if(known&&(known.projectId!==projectId||known.owner!==owner))throw Error("任务归属已变化");
      if(agent&&(known?.turn||known?.applied||["cancelled","expired","failed","interrupted","timed_out"].includes(known?.event?.state||""))){
        if(agent&&active.current)onDone?.();
        return;
      }
      useConfirmed.setState({[id]:{...task,event:known?.event,applied:known?.applied}});
      clearDraft();
      if(agent&&active.current)onDone?.();
      const patch=(changes:Partial<Confirmed>)=>{
        const current=useConfirmed.getState()[id];
        if(current?.pending&&!current.applied&&!["cancelled","expired","failed","interrupted","timed_out"].includes(current.event?.state||""))
          useConfirmed.setState({[id]:{...current,...changes}});
      };
      try{
        if(task.micros!==amount){
          patch({cancelOnly:true});
          throw Error("冻结金额有变，请取消任务");
        }
        check(input);
        void refreshAccountBalance();
        const goal=agentTurn(input);
        if(agent&&goal?.multi){
          // 从这里起过程由引擎推送；这一条交给 AgentRound 显示
          let run;
          try{run=await client.agentStart(id,goal)}
          catch(e){
            // 本机明确拒绝了：没有开始，积分由引擎退回。没收到回复的按原来的方式处理，可以取消
            const current=useConfirmed.getState()[id];
            if(!(e as {status?:number}).status||!current)throw e;
            useConfirmed.setState({[id]:{...current,pending:false,unstarted:chatReason((e as Error).message)}});
            return;
          }
          useCut.setState(s=>s.project?.id===projectId&&!s.agentRuns.some(r=>r.id===run.id)?{agentRuns:[run,...s.agentRuns]}:{});
          patch({pending:false});
          return;
        }
        const preview=await client.runPublished(projectId,id,agentTurn(input),agent?partial=>patch({partial}):undefined);
        patch({preview,pending:false,partial:undefined});
        if(!agent)onDone?.();
      }catch(e){
        patch({pending:false,error:e instanceof Error?e.message:"执行失败"});
      }finally{void refreshAccountBalance()}
    }catch(e){warn(e instanceof Error?e.message:"请求失败，请重试")}
    finally{clearDraft();submitting.current=false;setBusy(false);onBusy?.(false)}
  }
  const display=test?"测试 · 0 积分":(amount!=null&&price?.unit==="second"?"最多 ":"")+
    (amount==null?planPrice(plan):amount===0?"免费":amount/1e6+" 积分");
  if(agent)return <div className="r17-generate" data-quote-ready={amount!=null}>
    {error&&<small role="alert">{["已算出本次费用，请核对后再点击","价格已变化，请核对后再点击","运行模式已变化，请刷新后核对价格","上次确认结果未知，请先核对钱包流水及任务记录"].includes(error)?error:chatReason(error)}</small>}
    {measure&&!test&&<small className="cp-measure" data-measure>{measureText(measure)}</small>}
    {low&&!disabled&&<small role="alert" className="r17-low">余额不足 · <button type="button" className="link-btn" onClick={()=>requestRecharge(agent?"chat":"generate",amount)}>去充值</button></small>}
    <ChatSend scope={scope+(test?"。测试不扣积分，供应商可能计费。":"")} price={test?"测试0积分":measure?undefined:display.replace(" 积分","积分")} onSend={start}
      reason={reason||(disabled?"当前账号暂不可用":busy?"正在处理上一条指令":!ready?"请输入改片指令":low?"积分不足，请先充值":"")}/>
  </div>;
  return <div className="r17-generate">
    <small>{scope}{test&&" 测试不扣积分，供应商可能计费。"}</small>
    {disabled?<small role="status">登录、网络或计费受限，暂不可用。请登录花花工具箱并确认站长已开放此方案</small>:<>
      {error&&<small role="alert">{error}</small>}
      {low&&<small role="alert" className="r17-low">余额不足 · <button type="button" className="link-btn" onClick={()=>requestRecharge("generate",amount)}>去充值</button></small>}
      <button type="button" className="btn plan-apply r17-go" disabled={!ready||busy||low} onClick={start}>
        {busy?"处理中…":label} · {display}
      </button>
    </>}
  </div>;
}

type Confirmed = {
  /** 没有开始的原因 */ unstarted?:string;
  sentAt?:number; checking?:boolean; undone?:boolean; skill?:string;
  runtime?:number;
  source?:ProjectInput; cancelOnly?:boolean; partial?:EditAction[];
  turn?: AgentTurn; fromAgent?: boolean; selectedExtras?:string[];
  owner?: string;
  projectId: string; taskId: string; micros: number; pending?: boolean;
  event?: CutProgress; preview?: ExecutionPreview; applied?: number; error?: string;
};
const useConfirmed = create<Record<string, Confirmed>>(() => ({}));

const TERMINAL = ["cancelled","failed","expired","timed_out","interrupted"];
/** 本次打开后这个草稿的云端对话：已扣多少、还冻结多少积分。取消、失败会退回，不计 */
export function useAgentSpend(owner?: string, projectId?: string) {
  const tasks = useConfirmed();
  const runs = useCut(s => s.agentRuns);
  let charged = 0, held = 0;
  for (const t of Object.values(tasks)) {
    if (!t.fromAgent || t.owner !== owner || t.projectId !== projectId || t.checking) continue;
    const e = t.event, points = t.micros / 1e6;
    if (e?.bill) { charged += e.bill.chargedMicros / 1e6; continue; }
    // 引擎比进度轮询更早知道多轮任务扣了还是退了
    const billing = runs.find(r => r.id === t.taskId)?.billing;
    if (billing === "charged") charged += points;
    else if (billing !== "returned" && !(e && TERMINAL.includes(e.state))) held += points;
  }
  return { charged, held };
}

export function ConfirmedTasks({ api, projectId, owner, agentView, catalog, project, undo, onSupplement,feed=[],onEdit,empty }: {
  feed?:FeedItem[]; onEdit?:(text:string)=>void; empty?:ReactNode;
  onSupplement?:(turn:AgentTurn,extras?:string[])=>void;
  agentView?: boolean; catalog?: AICatalog; project?: Project; undo?: (rev: number) => Promise<void>; owner?: string; api: QuoteAPI; projectId: string }) {
  const tasks = useConfirmed();
  // 撤销栈顶若是一张计划卡（对话应用也会生成计划），撤销入口只放在计划卡上，对话轮卡片不再重复显示。
  // 条件与 AgentPanel 的 PlanCard 显示「撤销整组」一致；没有这样的计划卡时，才由对话轮卡片提供撤销。
  const planUndo = useCut(s => {
    const id = s.history.undoPlanId;
    return !!id && s.plans.some(p => p.id === id && p.projectId === projectId && !p.undone &&
      (p.status === "done" || p.status === "failed" || p.status === "stopped"));
  });
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    if (!owner) return;
    let cursor = 0, stopped = false, timer: ReturnType<typeof setTimeout>;
    async function sync() {
      let delay = 1000;
      try {
        const page = await api.taskProgress(projectId, cursor);
        if (stopped) return;
        const next: Record<string, Confirmed> = {};
        for (const e of page.events) {
          const prev = next[e.taskId] || useConfirmed.getState()[e.taskId];
          if (prev && (prev.owner !== owner||prev.projectId!==projectId)) continue;
          if (e.projectId !== projectId || (prev?.event?.seq || 0) >= e.seq) continue;
          const finished = ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state);
          next[e.taskId] = { ...prev, owner, taskId: e.taskId, projectId, micros: e.micros, event: e,
            applied: e.appliedRevision || prev?.applied, pending: finished ? false : prev?.pending,
            preview: finished ? undefined : prev?.preview,
            sentAt:prev?.sentAt||e.at, fromAgent:prev?.fromAgent??(e.featureId==="cut.agent"),
            error:prev?.fromAgent ? (finished?e.error||prev.error:e.state==="ready"&&!prev.preview?undefined:prev.error) : undefined };
        }
        if (Object.keys(next).length) useConfirmed.setState(next);
        cursor = page.cursor;
        if (page.more) delay = 0;
        setOffline(false);
      } catch {
        if (!stopped) setOffline(true);
        delay = 2500;
      }
      if (!stopped) timer = setTimeout(sync, delay);
    }
    sync();
    return () => { stopped = true; clearTimeout(timer); };
  }, [api, projectId, owner]);

  async function act(task: Confirmed, cancel = false) {
    const { taskId, preview, event } = task;
    const currentTask=useConfirmed.getState()[taskId];
    if(!currentTask||currentTask.applied||currentTask.owner!==owner||currentTask.projectId!==projectId||
       (!cancel&&currentTask.pending)||["cancelled","failed","expired","timed_out","interrupted"].includes(currentTask.event?.state||""))return;
    const update = (patch: Partial<Confirmed>) => {
      const latest = useConfirmed.getState()[taskId];
      if (latest?.applied || ["cancelled", "failed", "expired","timed_out","interrupted"].includes(latest?.event?.state || "")) return;
      useConfirmed.setState({ [taskId]: { ...latest, pending: false, partial:undefined, error: "", ...patch } });
    };
    update({ pending: true });
    try {
      if (cancel) {
        await api.cancelPublished(taskId);
        void refreshAccountBalance();
        update({});
      } else if (preview) {
        const ack = await api.applyPublished(projectId, taskId, preview.digest, task.turn);
        update({ applied: ack.revision, preview: undefined });
      } else if (event?.state === "ready" && event.digest) {
        update({ preview: await api.previewPublished(projectId, taskId, event.digest, task.turn) });
      } else {
        const onAction = task.fromAgent ? (partial:EditAction[]) => {
          const current=useConfirmed.getState()[taskId];
          if(current?.owner===owner&&current.pending&&!current.preview)update({pending:true,partial});
        } : undefined;
        update({ preview: await api.runPublished(projectId, taskId, task.turn,onAction) });
      }
    } catch (e) {
      update({ error: e instanceof Error ? e.message : "任务请求异常" });
    }
  }
  const latest=useRef<HTMLElement>(null);
  const runs=useCut(s=>s.agentRuns);
  const plans=useCut(s=>s.plans);
  // 别的窗口发的任务拿不到要求：没开始就退回的不显示；刚确认的等一会儿，多半马上变成正在规划或退回
  const [,look]=useState(0);
  const FRESH=15_000;
  const nameless=(t:Confirmed)=>agentView&&!t.turn?.instruction&&!t.applied&&!t.event?.bill?.chargedMicros;
  const fresh=(t:Confirmed)=>nameless(t)&&t.event?.state==="confirmed"&&Date.now()-(t.sentAt||0)<FRESH;
  const waiting=Object.values(tasks).some(t=>t.projectId===projectId&&fresh(t));
  useEffect(()=>{
    if(!waiting)return;
    const timer=setInterval(()=>look(n=>n+1),2000);
    return ()=>clearInterval(timer);
  },[waiting]);
  const visible=Object.values(tasks).filter(t => !(nameless(t)&&t.event?.state==="cancelled") && !fresh(t) && !runs.some(r=>r.id===t.taskId) && t.owner === owner && t.projectId === projectId && (agentView ? t.fromAgent : !t.checking&&(!onSupplement || !t.fromAgent)));
  // Chat ordering is fixed at send time. Later progress and settlement events must not move a row.
  if(!agentView)visible.reverse().sort((a,b)=>(b.event?.seq??Infinity)-(a.event?.seq??Infinity));
  const newest=visible[0];
  useLayoutEffect(()=>{
    if(!agentView&&(onSupplement&&newest?.turn||newest?.source&&!newest.turn)&&(newest.pending||newest.preview))
      latest.current?.scrollIntoView({block:"start"});
  },[newest?.taskId,newest?.preview,newest?.pending]);
  if(agentView){
    const merged=feed.slice();
    for(const run of runs){
      if(run.projectId!==projectId)continue;
      const task=tasks[run.id];
      const plan=run.planId?plans.find(p=>p.id===run.planId):undefined;
      merged.push({at:task?.sentAt||Date.parse(run.createdAt),key:"task:"+run.id,node:<AgentRound run={run} plan={plan} micros={task?.micros}
        test={task?.runtime!=null&&catalog?.runtimeMode==="test"} onEdit={onEdit?()=>onEdit(run.instruction):undefined}/>});
    }
    for(const task of visible){
      const at=task.sentAt||task.event?.at||0;
      const state=task.event?.state;
      const terminal=state&&["cancelled","failed","expired","timed_out","interrupted"].includes(state);
      const failed=!task.applied&&state!=="cancelled"&&(terminal||task.error);
      const value=task.turn?.instruction;
      const preview=task.preview;
      const editing=!!task.turn && task.turn.revision!==project?.rev;
      const stale=editing||task.runtime!=null&&task.runtime!==catalog?.runtimeRev;
      const executing=state==="queued"||state==="running";
      const status=task.checking?"正在核对价格…":task.undone?"已撤销":task.applied?"已成功应用":
        state==="cancelled"?"已取消":failed?(terminal&&state?phases[state]:"修改失败"):
        preview?task.pending?"正在应用…":stale?"草稿或模式已变化，请重新生成":"请确认预览":
        state==="applied"?"等待应用确认":state==="ready"?"等待预览":state==="queued"?"排队中":task.partial?.length?"正在生成 · 已收到 "+task.partial.length+" 个动作":
        task.pending||executing?"正在生成…":"等待执行";
      const edit=value&&onEdit?()=>onEdit(value):undefined;
      const testRun=task.runtime!=null&&catalog?.runtimeMode==="test"&&task.micros===0;
      const refunded=!!terminal&&!task.event?.bill?.chargedMicros;
      const cost=task.checking?undefined:{label:testRun?"测试 · 0 积分":refunded?(task.micros?"未扣费 · 已退回":"未扣费"):task.unstarted?"正在退回积分":task.event?.bill?"实扣 "+task.event.bill.chargedMicros/1e6+" 积分":
        "云端 · "+task.micros/1e6+" 积分",tone:(refunded||task.unstarted?"neutral":"accent") as "accent"|"neutral"};
      if(task.unstarted){
        merged.push({at,key:"task:"+task.taskId,node:<ChatRound at={at} text={value||""} title="这次没有开始" skill={task.skill} refs={task.turn?.selected?.map(clipLabel)} cost={cost}
          status={task.unstarted+"，这次没有开始"+(!task.micros?"":terminal?"，积分已退回":"，积分正在退回")}>
          {edit&&<button type="button" className="btn" title="把这条要求放回输入框，核对价格后再发送" onClick={edit}>重试</button>}
        </ChatRound>});
        continue;
      }
      merged.push({at,key:"task:"+task.taskId,node:<ChatRound at={at} text={value||"历史对话"} status={status}
        skill={task.skill||skillName(agentPlans(catalog).find(p=>p.hash===task.turn?.hash))||undefined}
        refs={task.turn?.selected?.map(clipLabel)} cost={cost} previewing={!!preview&&!task.pending&&!stale&&!failed}
        success={!!task.applied&&!task.undone} error={failed?task.event?.error||task.error||status:undefined} onEdit={edit}>
        {task.applied&&!task.undone&&task.applied===project?.rev&&undo&&!planUndo&&
          <button type="button" className="btn" onClick={async()=>{
            try{await undo(task.applied!)}catch{return}
            const last=useConfirmed.getState()[task.taskId];
            if(last)useConfirmed.setState({[task.taskId]:{...last,undone:true}});
          }}>撤销整组</button>}
        {!task.checking&&!task.applied&&!terminal&&<>
          {preview?.edit&&<ActionPreview edit={preview.edit} project={project}/>}
          {preview?.edit?.clipId&&!preview.edit.actions?.length&&<span>右边界裁至 {(preview.edit.toUs||0)/1e6} 秒</span>}
          {!preview&&!failed&&task.pending&&!!task.partial?.length&&<div data-streamed-actions={task.partial.length}>
            <ActionPreview edit={{actions:task.partial}} project={project}/>
          </div>}
          {!task.pending&&!stale&&preview&&!task.cancelOnly&&<div className="chat-card__actions"><button type="button" className="btn go plan-apply" title="确认应用到时间线" onClick={()=>act(task)}>应用</button></div>}
          {!task.pending&&!stale&&!preview&&state==="ready"&&task.event?.digest&&task.turn&&
            <button type="button" className="btn" onClick={()=>act(task)}>查看已完成结果</button>}
          {!preview&&(executing||!state||state==="confirmed")&&(!failed||executing||task.cancelOnly||state==="confirmed")&&<button type="button" className="btn" onClick={()=>act(task,true)}>取消任务</button>}
          {!failed&&stale&&edit&&<button type="button" className="btn" onClick={edit}>返回编辑</button>}
        </>}
      </ChatRound>});
    }
    merged.sort((a,b)=>a.at-b.at);
    if(!merged.length&&!offline)return <>{empty}</>;
    return <>{offline&&<p role="status">进度连接中断，正在重连…</p>}
      {merged.map(item=><Fragment key={item.key}>{item.node}</Fragment>)}</>;
  }
  return <>{offline && <p role="status">进度连接中断，正在重连…</p>}
  {visible.map((task,index) => {
    const v = task.preview, e = task.event;
    const state = e?.state || "confirmed";
    const source=task.source||task.turn;
    const blocked = task.cancelOnly || (task.runtime!=null && task.runtime!==catalog?.runtimeRev) || !v && state === "confirmed" && (
      !source ||
      catalog?.configOwner!==owner || catalog?.billingLocked || catalog?.configOffline || catalog?.release?.restricted ||
      !catalog?.release?.plans.some(p => p.hash === source.hash) || source.revision !== project?.rev
    );
    const executing = ["queued","running"].includes(state);
    const terminal = ["cancelled","failed","expired","timed_out","interrupted"].includes(state);
    return <section className="cap" ref={index===0?latest:undefined} key={task.taskId}>
      <b>已确认任务 · {task.micros / 1e6} 积分</b>
      <div className="cap-note" hidden={agentView||!!onSupplement}>{task.taskId}</div>
      {task.turn && <p style={{overflowWrap:"anywhere",maxHeight:"5em",overflow:"auto"}}>本轮指令 · {task.turn.instruction}</p>}
      {e && <ProgressLine event={e} />}
      {!terminal&&!v&&task.pending&&task.partial?.length ? <div role="status" data-streamed-actions={task.partial.length}>
        正在生成 · 已收到 {task.partial.length} 步，尚未应用
        <ActionPreview edit={{actions:task.partial}} />
      </div> : null}
      {task.applied && task.applied === project?.rev && undo &&
        <button type="button" className="btn" onClick={() => undo(task.applied!)}>撤销本次改片</button>}
      {task.applied ? <p role="status">已应用到工程版本 {task.applied}，回执已确认</p> : !terminal && <>
        {!v && !task.pending && !executing && state !== "ready" && <p>执行会向方案供应商发送{task.turn && "本轮指令、"}
          {catalog?.release?.plans.find(p => p.hash === source?.hash)?.featureId !== "cut.sfx.text" && "已保存剧本、"}
          素材与片段信息及方案所需的抽帧或音频。应用前不会修改工程。</p>}
        {v?.edit && <ActionPreview edit={v.edit}/>}
        {v?.edit?.frameRanges?.length && task.turn && project && onSupplement ?
          <FrameReview turn={task.turn} ranges={v.edit.frameRanges} project={project} request={turn=>onSupplement(turn,task.selectedExtras)}/>:null}
        {v?.text && !v.edit?.clipId && !("actions" in (v.edit||{})) && <p>将添加文字片段 · {v.text}</p>}
        {v?.edit?.cuts?.map((cut, i) => <div key={i}>追加 {cut.mediaId} · 从 {cut.inUs / 1e6} 秒起，时长 {cut.durationUs / 1e6} 秒</div>)}
        {v?.edit?.clipId && <p>将 {v.edit.clipId} 右边界裁至 {(v.edit.toUs || 0) / 1e6} 秒</p>}
        {v?.audioTracks?.map((track,i)=><div key={i}>
          <p>{track.featureId==="cut.tts"?"配音":"音效"} · 粗剪起点后 {track.startUs/1e6} 秒 · 时长 {track.durationUs/1e6} 秒</p>
          <audio controls preload="none" style={{width:"100%"}} aria-label={"试听轨道 "+(i+1)} src={"data:audio/wav;base64,"+track.audio}/>
        </div>)}
        {!!v?.audioUs && <p>将在时间线起点添加 {(v.audioUs / 1e6).toFixed(2)} 秒音频</p>}
        {blocked && <p>收费功能没开放、断网，或内容改过了。可取消任务后重新生成。</p>}
        {!executing && !blocked && !task.pending && <button type="button" className="btn primary" disabled={task.pending} onClick={() => act(task)}>
          {task.pending ? "处理中…" : v ? "确认应用到时间线" : state === "ready" ? "查看已完成结果" : "继续生成 · "+task.micros/1e6+" 积分"}
        </button>}
        {!v && (executing || state === "confirmed") && <button type="button" className="btn" onClick={() => act(task,true)}>取消任务</button>}
        {task.error && <p role="alert">{task.error}</p>}
      </>}
    </section>;
  })}</>;
}

function FrameReview({turn,ranges,project,request}:{turn:AgentTurn;ranges:NonNullable<AgentTurn["frameRanges"]>;project:Project;request:(turn:AgentTurn)=>void}){
  const count=ranges.reduce((n,x)=>n+x.count,project.media.filter(m=>m.kind!=="audio").length);
  const valid=project.rev===turn.revision&&count<=32&&ranges.every(x=>
    [x.startUs,x.endUs,x.count].every(Number.isSafeInteger)&&x.count>=1&&x.count<=8&&x.startUs>=0&&x.endUs>x.startUs&&
    project.media.some(m=>m.id===x.mediaId&&m.kind==="video"&&m.durationUs>=x.endUs));
  return <div>
    <b>建议补帧复核</b>
    {ranges.map((r,i)=><p key={i}>{project.media.find(m=>m.id===r.mediaId)?.name} · {r.startUs/1e6}–{r.endUs/1e6} 秒 · {r.count} 帧</p>)}
    {valid?<button className="btn" onClick={()=>request({...turn,frameRanges:ranges})}>补帧复核</button>:<p>素材已变或超出单段 8 帧、合计 32 帧上限</p>}
  </div>;
}

function ActionPreview({edit,project}:{project?:Project;edit:NonNullable<ExecutionPreview["edit"]>}) {
  const names={trim:"裁剪",split:"分割",delete:"删除",move:"移动",subtitle:"字幕",caption:"文字",volume:"音量",music:"音乐",sfx:"音效",transition:"转场"};
  if(!edit.actions?.length)return null;
  const clips=project?.tracks.flatMap(t=>t.clips);
  const clipName=(id?:string)=>{
    const c=clips?.find(x=>x.id===id);
    return !id||!project?id:c?(project.media.find(x=>x.id===c.mediaId)?.name||"片段")+"（"+c.startUs/1e6+" 秒起）":"目标片段";
  };
  return <ol aria-label="改片动作预览">{edit.actions.map((a,i)=><li key={i}>
    <b>{names[a.kind]||a.kind}</b> {[clipName(a.clipId),project?project.media.find(m=>m.id===a.mediaId)?.name:a.mediaId,a.text,a.transition,
      a.atUs!=null?"位置 "+a.atUs/1e6+" 秒":"",a.durationUs!=null?"时长 "+a.durationUs/1e6+" 秒":"",
      a.volume!=null?(project?Math.round(a.volume*100)+"%":"音量 "+a.volume):""].filter(Boolean).join(" · ")}
  </li>)}</ol>;
}

const phases: Record<string,string> = {confirmed:"等待执行", queued:"排队中", running:"执行中", step_started:"步骤执行中",
  step_done:"步骤完成", attempt_failed:"调用失败", retry:"正在重试", failed:"执行失败", cancelled:"已取消",
  ready:"等待应用", applied:"已应用", expired:"结果已过期", timed_out:"任务超时", interrupted:"服务中断", released:"已解冻", settled:"已结算"};
export function ProgressLine({ event: e }: { event: CutProgress }) {
  return <div className="cap-note" role="status">
    <b>{phases[e.phase] || e.phase}</b> · {e.step || e.featureId}
    {e.total ? <> · 已完成 {e.done}/{e.total} 步</> : null}
    <div>累计 {(e.elapsedMs / 1000).toFixed(1)} 秒 · 重试 {e.retries} 次{e.stepMs ? ` · 本步 ${e.stepMs} 毫秒` : ""}</div>
    {!e.bill && ["applied","cancelled","failed","expired","timed_out","interrupted"].includes(e.state) && <div>等待钱包结算</div>}
    {e.bill && <div>{phases[e.state]} · 实扣 {e.bill.chargedMicros / 1e6} 积分 · 解冻 {e.bill.releasedMicros / 1e6} 积分
      <br />{new Date(e.bill.at).toLocaleString()} · 流水 {e.bill.ledgerId}</div>}
    {e.error && <div>{e.error}</div>}
  </div>;
}
