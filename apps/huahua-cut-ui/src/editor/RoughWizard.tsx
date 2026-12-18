import { useState, useRef } from "react";
import { FileText, ChevronLeft, ChevronRight } from "lucide-react";
import { planPrice } from "./releasePrice";
import type { AgentTurn } from "@/lib/api";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { ClientPlan, AICatalog, Project } from "@/lib/types";
import { PlanConfirmation, ConfirmedTasks } from "./PublishedPlans";
import "./RoughWizard.css";

const fields = {script:"剧本",suggestion:"剪辑建议",duration:"目标时长",voice:"配音",sound:"声音处理",subtitle:"字幕方式"};
type Key = keyof typeof fields;
type InputRules = Record<Key, "optional" | "required" | "hidden">;
type Plan = ClientPlan & {
  description?: string; selected?: boolean; category?: string; inputs?: Partial<InputRules>;
  pricing?: {ttsExtraPoints?:number;sfxExtraPoints?:number;unit:string; points:number; basis:string; rounding:string};
};
const choices = {
  duration:["按内容决定","15 秒","30 秒","60 秒","90 秒","3 分钟","5 分钟"],
  voice:["不配音","需要配音"], sound:["保留原声","弱化环境声","静音","按内容设计声音"],
  subtitle:["不加字幕","按剧本分句","按对白识别"]
};
const keys = Object.keys(fields) as Key[];
export function RoughWizard({catalog,p,owner}:{catalog:AICatalog;p:Project;owner?:string}) {
  const balance=useCut(s=>s.cloud.balance);
  const release=catalog.release!;
  const plans=(release.plans as Plan[]).filter(x=>x.featureId==="cut.copywrite" && x.selected!==false)
    .sort((a,b)=>a.planSort-b.planSort);
  const [step,go]=useState(1);
  const [hash,choose]=useState("");
  const [group,filter]=useState("");
  const [values,setValues]=useState({script:p.script||"",suggestion:"",duration:"",voice:"",sound:"",subtitle:""});
  const [notice,say]=useState("");
  const [pending,wait]=useState(false);
  const prior=useRef(p.script||"");
  const plan=plans.find(x=>x.hash===hash);
  const rule=(k:Key)=>plan?.inputs?.[k] || (k==="script"?"required":"optional");
  const shown=keys.filter(k=>rule(k)!=="hidden");
  const missing=shown.filter(k=>rule(k)==="required"&&!values[k].trim());
  const scriptChanged=shown.includes("script")&&values.script.trim()!==(p.script||"");
  const category=(x:Plan)=>x.category||"自由";
  const groups=[...new Set(plans.map(category))];

  const [supplement,setSupplement]=useState<{turn:AgentTurn;extras?:string[]}>();
  const ttsPrice=plan?.pricing?.ttsExtraPoints||0;
  const sfxPrice=plan?.pricing?.sfxExtraPoints||0;
  const [extraChoice,setExtraChoice]=useState<Record<string,string[]>>({});
  const extras=["cut.tts","cut.sfx.text"].filter(id=>extraChoice[hash]?.includes(id));
  function setExtra(id:string,checked:boolean){
    setExtraChoice(prev=>({...prev,[hash]:checked?[...extras,id]:extras.filter(v=>v!==id)}));
    say("");
  }

  const tts=plan?.rates.some(x=>x.featureId==="cut.tts")&&(!ttsPrice||extras.includes("cut.tts"));
  const sfx=plan?.rates.some(x=>x.featureId==="cut.sfx.text")&&(!sfxPrice||extras.includes("cut.sfx.text"));
  const requirements=shown.filter(k=>k!=="script"&&!(k==="voice"&&ttsPrice)&&values[k].trim()).map(k=>fields[k]+"："+values[k].trim());
  if(ttsPrice)requirements.push(tts?"按剧本配音":"不配音");
  if(sfxPrice)requirements.push(sfx?"为镜头生成音效":"不额外生成音效");
  const instruction=requirements.join("\n")||"按所选方案和已有素材进行粗剪";
  const turn={owner:owner||"",projectId:p.id,revision:p.rev,hash,instruction};
  const locked=!owner||catalog.configOwner!==owner||!!catalog.configOffline||!!release.restricted||!!catalog.billingLocked;
  const sources=["本轮剪辑要求","素材与片段的编号、类型和时间信息"];
  if(p.script)sources.push("已保存剧本");
  if(plan?.rates.some(x=>x.featureId==="cut.vision"))sources.push("画面抽帧");
  if(plan?.rates.some(x=>x.featureId==="cut.asr"))sources.push("素材音频");
  if(tts)sources.push("剧本文本（配音服务）");
  if(sfx)sources.push("镜头描述（音效服务）");
  const active=plan?step:1;
  function valid(){
    const current=useCut.getState();
    return current.cloud.loggedIn&&current.cloud.user?.id===owner&&current.project?.id===p.id&&current.project.rev===p.rev&&
      !current.catalog?.billingLocked&&!current.catalog?.configOffline&&current.catalog?.configOwner===owner&&
      !current.catalog?.release?.restricted&&current.catalog?.release?.version===release.version;
  }
  const update=(k:Key,text:string)=>{setValues(v=>({...v,[k]:text}));say("")};
  async function read(file:File){
    wait(true);
    try {
      if(file.size>10*1024*1024)throw Error("文档请控制在 10 MB 内");
      const bytes=new Uint8Array(await file.arrayBuffer());
      let data="";
      for(let i=0;i<bytes.length;i+=8192)data+=String.fromCharCode(...bytes.subarray(i,i+8192));
      const r=await api.scriptExtract(file.name,btoa(data));
      if(!r.text.trim())throw Error("文档中未找到可用剧本");
      update("script",r.text);
    }catch(e){say(e instanceof Error?e.message:"导入失败")}finally{wait(false)}
  }
  async function review(){
    const incomplete=missing.filter(k=>!(k==="voice"&&ttsPrice>0));
    if(incomplete.length)return say("请填写"+incomplete.map(k=>fields[k]).join("、"));

    if(!ttsPrice&&shown.includes("voice")&&values.voice==="不配音"&&tts)return say("此方案固定包含配音，请返回选择不含配音的方案。");
    if(!ttsPrice&&shown.includes("voice")&&values.voice==="需要配音"&&!tts)return say("此方案没有配音步骤，请返回选择含配音的方案。");
    if(tts&&!(shown.includes("script")?values.script.trim():p.script?.trim()))return say("此方案需要剧本，请先保存剧本");
    if(!p.media.some(m=>m.kind!=="audio"))return say("请先导入视频或图片");
    if(instruction.length>4000)return say("本轮要求请控制在 4000 字以内");
    if(scriptChanged){
      const current=useCut.getState().project;
      if(current?.id!==p.id||current.rev!==p.rev)return say("工程版本已变化，请重新核对");
      if((current.script||"")!==prior.current&&!confirm("项目剧本已变化，仍用当前填写内容覆盖吗？"))return;
      wait(true);
      try{
        if(!await useCut.getState().apply([{type:"set_project",args:{script:values.script.trim()}}],"保存粗剪剧本"))return say("剧本未保存，请重试");
        prior.current=values.script.trim();
      }finally{wait(false)}
    }
    say("");go(3);
  }
  return <section className="r17-wizard" data-cut-entry="right.script" aria-label="智能粗剪">
    <ol>{["选择方案","剪辑要求","确认报价"].map((x,i)=><li key={x} aria-current={active===i+1?"step":undefined}>{i+1} {x}</li>)}</ol>
    {active===1 ? <>
      {!plans.length&&<p>{release.restricted?"当前账号无使用权限":catalog.configOffline?"暂时离线，等待配置同步":"当前版本暂无已发布的粗剪方案"}</p>}
      {!!plans.length&&<nav>{["",...groups].map(g=><button key={g} className="btn" aria-pressed={group===g} onClick={()=>filter(g)}>{g||"全部"}</button>)}</nav>}
      {plans.filter(x=>!group||!groups.includes(group)||category(x)===group).map(x=>
        <button className="r17-choice" key={x.hash} data-plan-id={x.planId} onClick={()=>{choose(x.hash);go(2);say("")}}>
          <b>{x.planName}<ChevronRight size={15}/></b>
          <small>{category(x)} · {planPrice(x)}{x.pricing?.ttsExtraPoints?" · 可选配音 +"+x.pricing.ttsExtraPoints:x.rates.some(r=>r.featureId==="cut.tts")?" · 含配音":""}
            {x.pricing?.sfxExtraPoints?" · 可选音效 +"+x.pricing.sfxExtraPoints:""}</small>
          <span>{x.description||x.summary}</span>
        </button>)}
    </>:plan&&<>
      <button className="btn ghost" disabled={pending} onClick={()=>{go(active-1);say("")}}><ChevronLeft size={14}/>返回</button>
      <strong data-current-plan={plan.planId}>{plan.planName} · {planPrice(plan)}</strong>
      <small>{plan.description||plan.summary}</small>
      {active===2?<fieldset disabled={pending}>
        {shown.filter(k=>!(k==="voice"&&ttsPrice>0)).map(k=><div key={k}>
          <label>{fields[k]}{rule(k)==="required"?" *":"（可选）"}
            {k==="script"||k==="suggestion"?<textarea className="input" rows={k==="script"?6:3} required={rule(k)==="required"}
              maxLength={k==="script"?100000:3900} value={values[k]} onChange={e=>update(k,e.target.value)}/>:
              <select className="input" required={rule(k)==="required"} value={values[k]} onChange={e=>update(k,e.target.value)}>
                <option value="">请选择</option>{choices[k].map(s=><option key={s} value={s}>{s}</option>)}
              </select>}
          </label>
          {k==="script"&&<label className="btn"><FileText size={14}/>导入 TXT / DOCX / SRT
            <input type="file" hidden accept=".txt,.docx,.srt" onChange={e=>{const f=e.target.files?.[0];e.target.value="";if(f)void read(f)}}/></label>}
        </div>)}
        {ttsPrice>0&&<label><input type="checkbox" checked={extras.includes("cut.tts")} onChange={e=>setExtra("cut.tts",e.target.checked)}/> 可选配音 +{ttsPrice} 积分</label>}
        {sfxPrice>0&&<label><input type="checkbox" checked={extras.includes("cut.sfx.text")} onChange={e=>setExtra("cut.sfx.text",e.target.checked)}/> 可选音效 +{sfxPrice} 积分</label>}
        <small>选项作为剪辑要求提交，实际执行步骤及费用以发布方案和确认报价为准。</small>
        <button className="btn primary" onClick={review}>{scriptChanged?"保存剧本到项目并继续":"核对方案"}</button>
      </fieldset>:<>
        <p>{p.media.length} 项素材 · 合计 {(p.media.reduce((sum,m)=>sum+m.durationUs,0)/1e6).toFixed(1)} 秒</p>
        <p>{instruction}</p>
        <small>报价只发送摘要和用量。确认执行时向方案供应商发送{sources.join("、")}。不会自动应用到时间线。</small>
        {scriptChanged?<p role="alert">剧本已变更，请返回核对。</p>:
          <PlanConfirmation api={api} owner={owner} key={JSON.stringify([release.version,turn,locked])}
            hash={hash} projectId={p.id} disabled={locked} turn={turn} rough
            selectedExtras={extras} canRun={valid} balance={balance} onConfirmed={()=>{go(1);say("任务已确认，可在下方查看进度")}}/>}
      </>}
    </>}
    {notice&&<p role="status">{notice}</p>}
    {supplement&&supplement.turn.revision===p.rev&&plans.some(x=>x.hash===supplement.turn.hash)&&<div>
      <strong>补帧复核 · 另行报价</strong>
      <p>沿用之前的要求和项目，发送新增抽帧及原方案所需素材。不会自动执行。</p>
      <PlanConfirmation api={api} key={JSON.stringify([supplement,locked])} projectId={p.id} hash={supplement.turn.hash}
        turn={supplement.turn} selectedExtras={supplement.extras} owner={owner} rough canRun={valid} balance={balance} disabled={locked} onConfirmed={()=>setSupplement(undefined)}/>
      <button className="btn" onClick={()=>setSupplement(undefined)}>取消复核</button>
    </div>}
    {owner&&<ConfirmedTasks onSupplement={(turn,extras)=>setSupplement({turn,extras})} api={api} owner={owner} project={p} projectId={p.id} catalog={catalog}/>}
  </section>;
}

