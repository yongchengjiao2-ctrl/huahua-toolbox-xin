import { useSpeech } from "@/lib/speech";
import { useState, useRef } from "react";
import { FileText, ChevronLeft, ChevronRight, Clapperboard, Lock, RefreshCw, WifiOff } from "lucide-react";
import { Button, EmptyState, Steps } from "@hh/ui";
import { NextSteps } from "./nextSteps";
import { planPrice,testPlan } from "./releasePrice";
import type { AgentTurn } from "@/lib/api";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { ClientPlan, AICatalog, Project } from "@/lib/types";
import { Generate, ConfirmedTasks } from "./PublishedPlans";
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
  const [busy,setBusy]=useState(false);
  const release=catalog.release!;
  const test=testPlan(catalog,owner);
  const plans=(release.plans as Plan[]).filter(x=>x.featureId==="cut.copywrite" && x.hash && x.planId && x.selected!==false)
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
  const hearing=useSpeech(s=>s.status?.state==="ready");
  const sources=["剪辑要求","素材与片段信息"];
  if(shown.includes("script")?values.script.trim():p.script)sources.push("剧本");
  if(plan?.rates.some(x=>x.featureId==="cut.vision"))sources.push("画面抽帧");
  if(plan?.rates.some(x=>x.featureId==="cut.asr"))sources.push("素材音频（云端识别）");
  else if(hearing)sources.push("本机听到的台词文字");
  if(tts)sources.push("剧本文本（配音服务）");
  if(sfx)sources.push("镜头描述（音效服务）");
  const active=plan?step:1;
  const supplementPlan=plans.find(x=>x.hash===supplement?.turn.hash);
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
    say("");
    const incomplete=missing.filter(k=>!(k==="voice"&&ttsPrice>0));
    if(incomplete.length)return say("请填写"+incomplete.map(k=>fields[k]).join("、"));

    if(!ttsPrice&&shown.includes("voice")&&values.voice==="不配音"&&tts)return say("此方案固定包含配音，请返回选择不含配音的方案。");
    if(!ttsPrice&&shown.includes("voice")&&values.voice==="需要配音"&&!tts)return say("此方案没有配音步骤，请返回选择含配音的方案。");
    if(tts&&!(shown.includes("script")?values.script.trim():p.script?.trim()))return say("此方案需要剧本，请先保存剧本");
    if(!p.media.some(m=>m.kind!=="audio"))return say("请先导入视频或图片");
    if(instruction.length>4000)return say("本轮要求请控制在 4000 字以内");
    if(!plan?.rates.some(x=>x.featureId==="cut.asr")&&useSpeech.getState().status?.state==="ready"){
      say("正在本机听素材里的台词，免费");
      try{await api.hearAll(p.id);say("")}catch(e){say("");useCut.getState().toast((e instanceof Error?e.message:"台词没有识别成功")+"。会按画面和剧本粗剪","info")}
    }
    if(scriptChanged){
      const current=useCut.getState().project;
      if(current?.id!==p.id||current.rev!==p.rev)return say("工程版本已变化，请重新核对");
      if((current.script||"")!==prior.current&&!confirm("项目剧本已变化，仍用当前填写内容覆盖吗？"))return;
      if(!await useCut.getState().apply([{type:"set_project",args:{script:values.script.trim()}}],"保存粗剪剧本"))return say("剧本未保存，请重试");
      prior.current=values.script.trim();
      const saved=useCut.getState().project;
      if(saved?.id!==p.id||saved.rev!==p.rev+1||saved.script!==values.script.trim())return say("剧本已变化，请重新核对");
      return saved.rev;
    }
    return p.rev;
  }
  return <section className="r17-wizard" data-cut-entry="right.script" aria-label="智能粗剪">
    <Steps className="r17-steps" current={active-1} onStepClick={i=>{if(i===0&&!pending&&!busy){go(1);say("")}}} items={[
      {key:"plan",title:"选择方案",description:plan?plan.planName+" · "+planPrice(plan,test):"挑一个站长发布的粗剪方案，单价写在卡片上"},
      {key:"brief",title:"剪辑要求",description:"填剧本和要求，核对费用后开始；结果先预览，确认后才改时间线"},
    ]}/>
    {supplement&&supplementPlan&&supplement.turn.revision===p.rev?null:active===1 ? <>
      {!plans.length&&(release.restricted?<EmptyState size="sm" icon={<Lock/>} title="当前账号没有智能粗剪权限"
          reason="智能粗剪需要会员权限，或由站长给这个账号开通。开通后这里会列出可用方案和单价。" actions={<NextSteps what="智能粗剪" membership/>}/>:
        catalog.configOffline?<EmptyState size="sm" icon={<WifiOff/>} title="连不上花花工具箱，方案暂时无法同步"
          reason="网络恢复后会自动同步；也可以先用 对话里的本机指令（免费）。" actions={<Button size="sm" icon={<RefreshCw/>} onClick={()=>void useCut.getState().refreshCatalog(true)}>重新同步</Button>}/>:
        <EmptyState size="sm" icon={<Clapperboard/>} title="站长尚未开放智能粗剪"
          reason="后台还没有发布粗剪方案和价格。开放前可以在「对话」里用本机指令（免费）分割镜头、配乐。" actions={<NextSteps what="智能粗剪"/>}/>)}
      {groups.length>1&&<nav>{["",...groups].map(g=><button key={g} className={group===g?"btn is-picked":"btn"} aria-pressed={group===g} onClick={()=>filter(g)}>{g||"全部"}</button>)}</nav>}
      {plans.filter(x=>!group||!groups.includes(group)||category(x)===group).map(x=>
        <button className="r17-choice" key={x.hash} data-plan-id={x.planId} onClick={()=>{choose(x.hash);go(2);say("")}}>
          <b>{x.planName}<ChevronRight size={15}/></b>
          <small><em className="r17-price">{planPrice(x,test)}</em> · {category(x)}{x.pricing?.ttsExtraPoints?" · 可选配音 +"+(test?0:x.pricing.ttsExtraPoints):x.rates.some(r=>r.featureId==="cut.tts")?" · 含配音":""}
            {x.pricing?.sfxExtraPoints?" · 可选音效 +"+(test?0:x.pricing.sfxExtraPoints):""}</small>
          <span>{x.description||x.summary}</span>
        </button>)}
    </>:plan&&<>
      <div className="r17-current"><button className="btn ghost" disabled={pending||busy} onClick={()=>{go(1);say("")}}><ChevronLeft size={14}/>换方案</button>
      <strong data-current-plan={plan.planId}>{plan.planName} · {planPrice(plan,test)}</strong></div>
      <small>{plan.description||plan.summary}</small>
      <fieldset disabled={pending||busy}>
        {shown.filter(k=>!(k==="voice"&&ttsPrice>0)).map(k=><div key={k}>
          <label>{fields[k]}{rule(k)==="required"?" *":"（可选）"}
            {k==="script"||k==="suggestion"?<textarea className="input" rows={k==="script"?4:2} required={rule(k)==="required"}
              maxLength={k==="script"?100000:3900} value={values[k]} onChange={e=>update(k,e.target.value)}/>:
              <select className="input" required={rule(k)==="required"} value={values[k]} onChange={e=>update(k,e.target.value)}>
                <option value="">请选择</option>{choices[k].map(s=><option key={s} value={s}>{s}</option>)}
              </select>}
          </label>
          {k==="script"&&<label className="btn"><FileText size={14}/>导入 TXT / DOCX / SRT
            <input type="file" hidden accept=".txt,.docx,.srt" onChange={e=>{const f=e.target.files?.[0];e.target.value="";if(f)void read(f)}}/></label>}
        </div>)}
        {ttsPrice>0&&<label><input type="checkbox" checked={extras.includes("cut.tts")} onChange={e=>setExtra("cut.tts",e.target.checked)}/> 可选配音 +{test?0:ttsPrice} 积分</label>}
        {sfxPrice>0&&<label><input type="checkbox" checked={extras.includes("cut.sfx.text")} onChange={e=>setExtra("cut.sfx.text",e.target.checked)}/> 可选音效 +{test?0:sfxPrice} 积分</label>}
      </fieldset>

      <Generate turn={turn} plan={plan} disabled={locked||pending} extras={extras} prepare={review} defer={scriptChanged||!!missing.length}
        label="开始粗剪" scope={(notice?notice+" · ":"")+(scriptChanged?"先保存剧本到项目，":"")+"发送"+sources.join("、")+"。预览后手动应用。"}
        onBusy={setBusy} onDone={()=>{go(1);say("")}}/>
    </>}
    {supplement&&supplement.turn.revision===p.rev&&supplementPlan&&<div>
      <Generate turn={supplement.turn} plan={supplementPlan} disabled={locked} extras={supplement.extras}
        label="开始补帧" scope="发送新增抽帧、原剪辑要求及原方案所用素材，单独计费。"
        onBusy={setBusy} onDone={()=>setSupplement(undefined)}/>
      <button className="btn" disabled={busy} onClick={()=>setSupplement(undefined)}>取消复核</button>
    </div>}
    {owner&&<ConfirmedTasks onSupplement={(turn,extras)=>{if(!busy){go(1);setSupplement({turn,extras})}}} api={api} owner={owner} project={p} projectId={p.id} catalog={catalog}/>}
  </section>;
}

