import { useState, useEffect, useRef } from "react";
import { Play, Square, Trash2, RefreshCw, AudioLines, Sparkles, Mic, Wind, Music, Footprints, Undo2, Volume2, VolumeX, Zap, Check, Plus, LogIn } from "lucide-react";
import { Button, CostBar, EmptyState, IconButton } from "@hh/ui";
import { NextSteps } from "./nextSteps";
import { requestRecharge } from "./TopBar";
import { api, mediaUrl, thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AICatalog, Project, Op } from "@/lib/types";
import type { Order } from "./SfxStudio";
import { srcAt } from "./anim";
import { refreshAccountBalance, useAccountBalance } from "@/lib/balance";
import { testPlan } from "./releasePrice";
import { estimateSound, points, seconds, validMicros, type SoundService } from "./soundPrice";
import "./SoundDesign.css";

type Kind="video"|"sound"|"music";
export type DesignMeta={batch:string;slot:string;label:string;kind:Kind};
export type DesignQuote={
  maxMicros:number;estimatedMicros:number;expiry:number;
  lines:{label:string;input:{projectId:string;rev:number;designVersion:string;tracks:number;startUs:number;durationUs:number;mode:"video"|"text";serviceId:string;quoteId:string};
    quote:{teamId?:string;quoteId:string;maxMicros:number;expiresAt:string|number}}[];
};
type Props={
  p:Project;account:string;catalog:AICatalog;orders:Order[];storageError:string;hash:string;
  current:()=>Project; run:(label:string,fn:()=>Promise<void>)=>Promise<void>;recover:(o:Order)=>void;
  busy:string;notice:string;submit:(q:DesignQuote,m:DesignMeta)=>Promise<void>;
};
const kinds=["拟音","环境声","背景音乐","特殊音效","人声"];
const sec=(us:number)=>us/1e6;
const us=(v:string)=>Math.round(Number(v)*1e6);
const emptyMix={volume:.8,mute:false};
const clipEvent=(c:unknown)=>(c as {sfxMeta?:{eventId?:string}}).sfxMeta?.eventId;

export function SoundDesign({p,catalog,account,orders,storageError,hash,current,run,recover,submit,busy,notice}:Props){
  const selection=useCut(s=>s.selection);
  const clips=p.tracks.flatMap(t=>t.clips||[]);
  const videos=p.tracks.filter(t=>!t.hidden&&t.kind==="video").flatMap(t=>t.clips||[]).filter(c=>c.kind==="video");
  const end=clips.reduce((n,c)=>Math.max(n,c.startUs+c.durationUs),0);
  const [kind,setKind]=useState<Kind>("video");
  const video=kind==="video";
  const [scope,setScope]=useState(selection.some(id=>videos.some(c=>c.id===id))?"clip":"all");
  const [id,setID]=useState("");
  const clip=videos.find(c=>c.id===id)||videos.find(c=>selection.includes(c.id))||videos[0];
  const [from,setFrom]=useState("0"),[until,setUntil]=useState(seconds(Math.min(60e6,end)));
  const [length,setLength]=useState("5"),[count,setCount]=useState(1);
  const [target,setTarget]=useState(()=>Math.min(end,Math.round(useCut.getState().playheadUs)));
  const [categories,setCategories]=useState(["拟音","环境声"]);
  const [prompt,setPrompt]=useState("");
  const [choices,setChoices]=useState<Record<string,string>>({});
  const [redo,setRedo]=useState<Order>();
  const wallet=useAccountBalance();
  const owner=useCut(s=>s.cloud.loggedIn?s.cloud.user?.id:undefined);
  const feature=video?"cut.sfx.video":"cut.sfx.text";
  const services:SoundService[]=catalog.release?catalog.release.plans
    .filter(plan=>plan.featureId===feature && plan.rates.length===1 && plan.rates[0].featureId===feature)
    .map(plan=>({id:plan.hash,category:plan.category?.trim(),name:plan.planName||plan.name||plan.planId,pricing:plan.pricing,rate:plan.rates[0]})):
    (catalog.capabilities.find(c=>c.id==="sfx")?.services||[])
      .filter(s=>s.cloud&&s.available&&"mode" in s&&s.mode===(video?"video":"text"))
      .map(s=>({...s,legacyMinute:Math.round(s.price*1e6)}));
  function optionsFor(label:string){
    if(!video)return services;
    return [...services.filter(s=>s.category===label),...services.filter(s=>!s.category)];
  }
  function serviceFor(label:string){
    const available=optionsFor(label);
    if(choices[label])return available.find(s=>s.id===choices[label]);
    return available.find(s=>s.category===label)??available.find(s=>s.default)??available[0];
  }
  const startUs=redo?.targetUs??(!video?target:scope==="all"?0:scope==="range"?us(from):clip?.startUs||0);
  const durationUs=redo?.durationUs??(!video?us(length):scope==="all"?end:scope==="range"?us(until)-startUs:clip?.durationUs||0);
  const frame=videos.find(c=>c.startUs<startUs+durationUs&&c.startUs+c.durationUs>startUs);
  const selected=redo&&video?[redo.design!.label]:categories;
  const copies=redo?1:count;
  const test=testPlan(catalog,owner);
  const items=(video?selected:[kind]).map(label=>{
    const svc=serviceFor(label);
    const price=estimateSound(svc,durationUs);
    return {label,svc,price:test&&price?{...price,cost:0}:price};
  });
  const req={projectId:p.id,rev:p.rev,version:catalog.version,mode:kind,scope:redo?"range":scope,
    clipId:clip?.id||"",startUs,durationUs,categories:selected,count:copies,prompt};
  const key=JSON.stringify([req,items,hash,account,catalog.release?.version,redo?.requestId]);
  const [changed,setChanged]=useState<{key:string;prices:number[]}>();
  const revised=changed?.key===key?changed.prices:undefined;
  const total=items.reduce((sum,item,i)=>sum+(revised?.[i]??(item.price?.cost??NaN)*(video?1:copies)),0);
  const balance=wallet.owner===owner&&wallet.status==="ready"?wallet.balance:undefined;
  const [undoRev,setUndo]=useState<number>();
  const volumeKey="cut.sfx.mix."+JSON.stringify([p.id,account]);
  const [mix,setMix]=useState<Record<string,typeof emptyMix>>(()=>{
    try{
      const parsed=JSON.parse(localStorage.getItem(volumeKey)||"{}");
      if(parsed&&Object.values(parsed).every(v=>v&&typeof v==="object"&&"volume" in v&&typeof v.volume==="number"&&v.volume>=0&&v.volume<=1&&"mute" in v&&typeof v.mute==="boolean"))return parsed;
    }catch{}
    return {};
  });
  useEffect(()=>{try{localStorage.setItem(volumeKey,JSON.stringify(mix))}catch{}},[mix,volumeKey]);
  const [hidden,hide]=useState<string[]>([]);
  const [chosenBatch,choose]=useState("");
  const design=orders.filter(o=>o.design);
  const batches=Array.from(new Set(design.map(o=>o.design!.batch)));
  const batch=batches.includes(chosenBatch)?chosenBatch:batches[0];
  const rows=design.filter(o=>o.design!.batch===batch&&!hidden.includes(o.eventId!));
  const ready=rows.filter((o,i)=>o.outputs?.length&&!rows.slice(0,i).some(prev=>prev.eventId===o.eventId&&prev.outputs?.length));
  const settings=(o:Order)=>mix[o.eventId!]||emptyMix;
  const [playing,setPlaying]=useState("");
  const audio=useRef<AudioContext|undefined>(undefined);
  const previewEnd=useRef<number|undefined>(undefined);
  function stop(){
    if(previewEnd.current!=null){useCut.getState().setPlaying(false);previewEnd.current=undefined}
    void audio.current?.close();audio.current=undefined;setPlaying("");
  }
  useEffect(()=>{const unsubscribe=useCut.subscribe(s=>{
    if(previewEnd.current!=null&&(!s.playing||s.playheadUs>=previewEnd.current)){previewEnd.current=undefined;setPlaying("");if(s.playing)s.setPlaying(false)}
  });return ()=>{unsubscribe();stop()}},[]);
  useEffect(()=>{stop()},[mix,batch,kind]);
  useEffect(()=>{setChanged(undefined)},[key]);
  useEffect(()=>{void refreshAccountBalance().catch(()=>{})},[owner]);
  // Load every selected waveform before scheduling against one clock.
  async function listen(list:Order[],label:string){
    stop();if(playing===label)return;
    const ctx=new AudioContext();audio.current=ctx;
    try{
      await ctx.resume();
      const buffers=await Promise.all(list.map(async o=>{
        const response=await fetch(mediaUrl(p.id,o.outputs![0].mediaId));
        if(!response.ok)throw Error();
        return ctx.decodeAudioData(await response.arrayBuffer());
      }));
      if(audio.current!==ctx)return;
      const at=ctx.currentTime+.04, first=Math.min(...list.map(o=>o.targetUs));
      let left=list.length;
      list.forEach((o,i)=>{
        const src=ctx.createBufferSource(),gain=ctx.createGain();
        gain.gain.value=settings(o).volume;src.buffer=buffers[i];src.connect(gain).connect(ctx.destination);
        src.onended=()=>{if(--left===0&&audio.current===ctx)stop()};
        src.start(at+sec(o.targetUs-first),0,sec(o.durationUs));
      });
      setPlaying(label);
    }catch{if(audio.current===ctx){stop();throw Error("试听失败，请检查工程素材")}}
  }
  const problem=storageError ||
    (!account || !owner?"请先登录":
    catalog.configOffline?"离线，无法核价":
    catalog.release && (catalog.release.restricted || owner!==catalog.configOwner)?"请同步当前账号的方案":
    !services.length?"站长尚未开放此模式":
    items.some(t=>!optionsFor(t.label).length)?"所选类别站长尚未开放，请取消勾选":
    items.some(t=>!t.svc)?"方案已更新，请重新选择":
    catalog.billingLocked?"站长还没有开放收费功能，现在只能看价格":
    orders.some(o=>o.settled==null)?"有任务待结算，请先查看历史":
    !navigator.locks || !hash?"等待安全锁和工程校验":
    video && !selected.length?"请选择声音类别":
    !validMicros(startUs)||!validMicros(durationUs)||startUs>end||durationUs>60e6||durationUs<(video?4e6:1e5)?
      (video?"请选择 4–60 秒画面":"生成时长限 0.1–60 秒"):
    video&&(!frame||startUs+durationUs>end)?"请选择包含视频的范围":
    !video&&(!Number.isInteger(copies)||copies<1||copies>5)?"数量限 1–5 条":
    !video&&!prompt.trim()?"请填写声音描述":
    !validMicros(total)?"未取得有效价格":
    balance==null?"账户余额暂不可用":
    Math.round(balance*1e6)<total?"余额不足，未提交":"");

  // No media preparation or network quote on edits. Only this explicit click
  // creates the server-bound quotes, and every line must match before dispatch.
  async function generate(){
    if(problem)return;
    const fresh=await refreshAccountBalance();
    if(fresh.owner!==owner||fresh.status!=="ready"||fresh.balance==null)throw Error("无法核对账户余额");
    if(Math.round(fresh.balance*1e6)<total)throw Error("余额不足，未提交");
    const lines:DesignQuote["lines"]=[];
    const prices:number[]=[];
    let expiry=Infinity;
    // Preserve the batch size of each published plan; never apply one
    // category's service ID or price to another plan.
    const groups=new Map<string,number[]>();
    items.forEach(({svc},i)=>groups.set(svc!.id,[...(groups.get(svc!.id)??[]),i]));
    for(const [serviceId,indices] of groups){
      if(current().rev!==p.rev||useCut.getState().catalog?.version!==catalog.version)
        throw Error("工程或方案变化，请重新核对");
      const body={...req,serviceId,categories:video?indices.map(i=>items[i].label):[]};
      const q=await api.sound<DesignQuote>("/api/cut/sfx/design/quote",body);
      if(q.lines.length!==(video?indices.length:copies)||!validMicros(q.maxMicros)||
        q.lines.reduce((n,l)=>n+l.quote.maxMicros,0)!==q.maxMicros)throw Error("服务器价格无效，未提交");
      for(const [j,{label:returned,input,quote}] of q.lines.entries()){
        const n=Number(quote.expiresAt);
        const until=Number.isFinite(n)?n*(n<1e12?1000:1):Date.parse(String(quote.expiresAt));
        if(quote.teamId)throw Error("此订单使用团队账户，无法按个人余额生成");
        if(!quote.quoteId||input.quoteId!==quote.quoteId||input.serviceId!==serviceId||
          input.projectId!==p.id||input.rev!==p.rev||input.designVersion!==catalog.version||input.tracks!==1||
          input.startUs!==startUs||input.durationUs!==durationUs||input.mode!==(video?"video":"text")||
          video&&returned!==items[indices[j]].label||!validMicros(quote.maxMicros)||!Number.isFinite(until)||until<=Date.now())
          throw Error("声音方案或价格已失效，请刷新");
        expiry=Math.min(expiry,until);
      }
      lines.push(...q.lines);
      indices.forEach((i,j)=>{prices[i]=video?q.lines[j].quote.maxMicros:q.maxMicros});
    }
    if(new Set(lines.map(l=>l.quote.quoteId)).size!==lines.length)throw Error("重复的价格凭据，未提交");
    if(test&&prices.some(x=>x!==0))throw Error("测试报价异常，请刷新后重试");
    const maxMicros=prices.reduce((sum,v)=>sum+v,0);
    if(!validMicros(maxMicros))throw Error("合计超出范围");
    if(prices.some((price,i)=>price!==(revised?.[i]??items[i].price!.cost*(video?1:copies)))){
      setChanged({key,prices});return;
    }
    const meta=redo?.design||{batch:crypto.randomUUID(),slot:"",label:"",kind};
    choose(meta.batch);setRedo(undefined);setChanged(undefined);
    await submit({lines,expiry,maxMicros,estimatedMicros:maxMicros},meta);
  }
  async function apply(list:Order[],remove=false){
    stop();
    const fresh=await api.project(p.id);
    const timeline=(v:Project)=>JSON.stringify([v.tracks,v.markers,v.width,v.height,v.fps,v.script]);
    if(current().rev!==p.rev||fresh.project.rev<p.rev||timeline(fresh.project)!==timeline(p))throw Error("时间线变化，请刷新后核对");
    const ops:Op[]=[];
    for(const o of list){
      const old=clips.find(c=>clipEvent(c)===o.eventId);
      if(old && !remove && old.startUs!==o.targetUs)throw Error("原音轨已移动，请先核对位置");
      if(remove){if(old)ops.push({type:"delete_clips",args:{clipIds:[old.id]}});continue}
      if(o.anchor!==hash&&!old)throw Error("原时间线已变化，请重新核对选区并生成");
      const {mute,volume}=settings(o),out=o.outputs![0];
      ops.push({type:"place_sfx",args:{mediaId:out.mediaId,targetUs:o.targetUs,durationUs:Math.min(out.durationUs,o.durationUs),
        eventId:o.eventId,jobId:o.jobId,replaceClipId:old?.id,volume:mute?0:volume}});
      if(old)ops.push({type:"set_clip",args:{clipId:old.id,patch:{volume:mute?0:volume}}});
    }
    if(ops.length){
      const result=await api.sfxOps(p.id,ops,remove?"删除设计音轨":"声音设计",fresh.project.rev);
      if(current().rev<=result.project.rev)useCut.setState({project:result.project,history:result.history});
      setUndo(result.project.rev);
    }
    if(remove&&!ops.length)hide(ids=>[...ids,list[0].eventId!]);
  }
  const audible=ready.filter(o=>!settings(o).mute);
  const head=()=>Math.min(end,Math.round(useCut.getState().playheadUs));
  const rateFor=(label:string)=>{
    const svc=serviceFor(label);
    if(!optionsFor(label).length)return undefined;
    return test?"测试 · 0 积分":estimateSound(svc,durationUs)?.rate;
  };
  function planSelect(label:string){
    const available=optionsFor(label);
    // 只有一个方案时直接写在图块上，不再给一个只有一项的下拉框
    if(available.length<2)return null;
    const svc=serviceFor(label);
    const rate=test?"测试 · 0 积分":revised?"以新金额为准":estimateSound(svc,durationUs)?.rate;
    return <label className="sd-plan" key={label}>
      <span>{video?label:"选择方案"}</span>
      <select aria-label={video?label+"方案":"声音服务"} value={svc?.id||""}
        onChange={e=>setChoices({...choices,[label]:e.target.value})}>
        {!svc&&<option value="">请重新选择</option>}
        {available.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <small>{rate||"选好范围后显示"}</small>
    </label>
  }
  const kindNames={video:"视频配声",sound:"独立音效",music:"独立音乐"} as const;
  const closedTitle={video:"站长尚未开放 AI 拟音",sound:"站长尚未开放 AI 音效",music:"站长尚未开放 AI 配乐"}[kind];
  const signedOut=!account||!owner;
  const closed=!storageError&&!signedOut&&!catalog.configOffline&&!(catalog.release&&(catalog.release.restricted||owner!==catalog.configOwner))&&!services.length;
  const priced=items.length>0&&validMicros(total);
  const shortage=problem==="余额不足，未提交";
  // 缩略条：把全片按 8 等分取画面，再框出当前作用范围
  const strip=end>0?Array.from({length:8},(_,i)=>{
    const t=Math.round(end*(i+.5)/8);
    const c=videos.find(v=>v.startUs<=t&&v.startUs+v.durationUs>t);
    return c?.mediaId?thumbUrl(p.id,c.mediaId,srcAt(c,t-c.startUs),72):"";
  }):[];
  const selLeft=end>0?Math.max(0,Math.min(100,startUs/end*100)):0;
  const selWidth=end>0?Math.max(0,Math.min(100-selLeft,durationUs/end*100)):0;
  const mmss=(us:number)=>{const t=Math.max(0,Math.round(us/1e6));return String(Math.floor(t/60)).padStart(2,"0")+":"+String(t%60).padStart(2,"0")};
  return <section className="sfx-studio sound-design" onKeyDown={e=>e.stopPropagation()} aria-label="声音设计">
   <div className="sfx-scroll">
    <fieldset disabled={!!busy}>
    <div className="hh-seg hh-seg--sm hh-seg--block sd-kind" role="group" aria-label="生成方式">{(["video","sound","music"] as const).map(k=><button key={k} type="button" data-cut-entry={"left.sfx."+(k==="sound"?"text":k)} aria-pressed={kind===k}
      className={"hh-seg__item"+(kind===k?" is-on":"")} onClick={()=>{setKind(k);setRedo(undefined);setPrompt("")}}><span>{kindNames[k]}</span></button>)}</div>
    {signedOut&&!storageError?<EmptyState size="sm" icon={<LogIn/>} title="登录后使用 AI 声音设计"
      reason="AI 声音按次扣花花积分，需要先同步花花工具箱账号。本机库和洛雪不用登录，可在上方切换。" actions={<NextSteps what="AI 声音设计"/>}/>:
    closed?<EmptyState size="sm" icon={<AudioLines/>} title={closedTitle}
      reason={"后台还没有发布「"+kindNames[kind]+"」的方案和价格，开放后这里会列出每类声音的单价。也可以先用上方的本机库或洛雪（免费）。"}
      actions={<NextSteps what={"AI 声音设计 · "+kindNames[kind]}/>}/>:<>
    <div className="sd-step">
      <div className="sd-step__head"><b>{video?"① 作用范围":"① 生成参数"}</b>
        <i>{redo?"重新生成 · "+redo.design!.label:video?mmss(startUs)+" – "+mmss(startUs+durationUs)+" · "+seconds(durationUs)+" 秒":seconds(durationUs)+" 秒 × "+copies+" 条"}</i></div>
    {redo?<div className="sd-row sd-redo"><span>按当前要求重新生成「{redo.design!.label}」，成功后替换原候选</span><Button size="sm" variant="ghost" onClick={()=>setRedo(undefined)}>取消重生</Button></div>:video?<>
    <div className="hh-seg hh-seg--sm hh-seg--block" role="group" aria-label="作用范围">{["clip","range","all"].map((x,i)=><button key={x} type="button" aria-pressed={x===scope}
      className={"hh-seg__item"+(x===scope?" is-on":"")} onClick={()=>setScope(x)}><span>{["选中片段","入出点","全片"][i]}</span></button>)}</div>
    {scope==="clip"&&<select className="sd-input" aria-label="视频片段" value={clip?.id||""} onChange={e=>setID(e.target.value)}>
      {videos.map(c=><option key={c.id} value={c.id}>{seconds(c.startUs)}s · {c.name||"视频"}</option>)}</select>}
    {scope==="range"&&<div className="sd-row sd-range">{[from,until].map((v,i)=><label key={i}><span>{i?"出点（秒）":"入点（秒）"}</span>
      <input className="sd-input" type="number" min="0" step=".001" value={v} onChange={e=>(i?setUntil:setFrom)(e.target.value)}/>
      <Button size="sm" variant="ghost" onClick={()=>(i?setUntil:setFrom)(seconds(head()))}>取播放头</Button></label>)}</div>}
    {strip.length>0&&<div className="sd-strip" aria-hidden>
      {strip.map((src,i)=>src?<img key={i} alt="" src={src}/>:<span key={i}/>)}
      <div className="sd-strip__sel" style={{left:selLeft+"%",width:selWidth+"%"}}/>
    </div>}
    <div className="sd-row sd-preview">
      <Button size="sm" variant="ghost" icon={playing==="view"?<Square/>:<Play/>} disabled={!frame||startUs<0||durationUs<=0||startUs+durationUs>end} onClick={()=>{
        stop();if(playing==="view")return;
        useCut.getState().seek(startUs);useCut.getState().setPlaying(true);previewEnd.current=startUs+durationUs;setPlaying("view")
      }}>画面预览</Button>
      <span>{seconds(startUs)}–{seconds(startUs+durationUs)} 秒</span></div>
    </>:
    <div className="sd-row sd-params">
      <label><span>秒数</span><input className="sd-input" type="number" min=".1" max="60" step=".1" value={length} onChange={e=>setLength(e.target.value)}/></label>
      <label><span>数量</span><input className="sd-input" type="number" min="1" max="5" value={count} onChange={e=>setCount(+e.target.value)}/></label>
      <Button size="sm" variant="ghost" onClick={()=>setTarget(head())}>播放头 {seconds(target)}s</Button>
    </div>}
    </div>
    {video&&!redo&&<div className="sd-step">
      <div className="sd-step__head"><b>② 要生成的声音</b><i>可多选 · 每类一条轨道</i></div>
      <div className="sd-grid">{kinds.map(k=>{
        const Icon=KIND_ICONS[k];
        const on=categories.includes(k), open=optionsFor(k).length>0, rate=rateFor(k);
        return <button key={k} type="button" className={"sd-tile"+(on?" is-on":"")+(open?"":" is-closed")} aria-pressed={on} aria-label={k}
          disabled={!open&&!on} title={open?undefined:"站长尚未开放这类声音"}
          onClick={()=>setCategories(old=>old.includes(k)?old.filter(x=>x!==k):[...old,k])}>
          <span className="sd-tile__ic"><Icon/></span>
          <span className="sd-tile__txt"><b>{k}</b><small>{KIND_NOTES[k]}</small>
            <em className={open?"":"is-off"}>{open?rate||"按所选时长计价":"未开放"}</em></span>
          <span className="sd-tile__ck">{on&&<Check/>}</span>
        </button>
      })}</div>
    </div>}
    {items.map(item=>planSelect(item.label))}
    <div className="sd-step">
      <div className="sd-step__head"><b>{video&&!redo?"③ 声音要求":"② 声音要求"}</b><i>{video?"选填":"必填"}</i></div>
      <textarea className="sd-input" aria-label="声音要求" rows={3} placeholder={video?"如：雨夜宫墙外，脚步由远及近，情绪越来越紧张":"描述声音、风格和节奏，如：合成鼓点，120 BPM"} value={prompt} onChange={e=>setPrompt(e.target.value)} maxLength={1000}/>
      <div className="sd-hints">{(video?VIDEO_HINTS:kind==="music"?MUSIC_HINTS:SOUND_HINTS).map(h=><button key={h} type="button" className="sd-hint"
        onClick={()=>setPrompt(v=>v.trim()?(v.includes(h)?v:v.trim()+"，"+h):h)}><Plus/>{h}</button>)}</div>
    </div>
    </>}
    </fieldset>
    {!signedOut&&!closed&&<CostBar className="sd-checkout"
      head={<div className="sd-checkout__head"><span>费用 · {seconds(durationUs)} 秒{!video&&" × "+copies}</span>
        <IconButton size="sm" label="刷新余额与方案" icon={<RefreshCw/>} disabled={!!busy} onClick={()=>run("同步中",async()=>{
          await refreshAccountBalance();await useCut.getState().refreshCatalog(true);
        })}/></div>}
      lines={priced?items.map(({label,price},i)=>({label:video?label:kind==="music"?"独立音乐":"独立音效",
        amount:Number(points(revised?.[i]??price!.cost*(video?1:copies)))})):undefined}
      estimate={priced?Number(points(total)):undefined}
      estimateLabel={priced?undefined:video&&!selected.length?"选好声音后计算":"选好范围后计算"}
      balance={balance} balanceLabel={wallet.status==="offline"?"离线":"读取中"}
      blockedReason={shortage&&balance!=null?"余额 "+balance+" 积分，还差 "+points(total-Math.round(balance*1e6))+" 积分，未提交":problem||undefined}
      onResolve={shortage?()=>requestRecharge("sound",total):undefined} resolveLabel="充值" resolveInline
      actionLabel={redo?"生成替换音轨":"生成声音"} actionIcon={<Sparkles/>}
      actionProps={{className:"sd-generate",disabled:!!busy,title:(video?"发送静音画面和要求":"发送声音描述")+"，成功后导入时间线"}}
      onAction={()=>run("核对价格与余额",generate)}>
      <small className="sd-scope">{video?"发送静音画面和要求":"发送声音描述"} · 成功后导入时间线</small>
      {revised&&<small className="sd-warning" role="alert">价格已变动，请按新金额再次点击生成</small>}
      <div role="status" className="sd-status">{busy||notice}</div>
    </CostBar>}
    {storageError&&<div className="sd-warning" role="alert">{storageError}</div>}
    {!!batches.length&&<fieldset disabled={!!busy} className="sd-history">
    <div className="sd-step__head"><b>生成历史</b>
      <select className="sd-input" aria-label="生成批次" value={batch} onChange={e=>{setRedo(undefined);choose(e.target.value)}}>{batches.map((id,i)=><option key={id} value={id}>第 {batches.length-i} 批 · {design.find(o=>o.design!.batch===id)?.design?.label}</option>)}</select></div>
    {rows.filter(o=>!o.outputs).map(o=><div key={o.requestId} className="sd-track is-pending">{o.design!.label} · {o.error||(o.jobId?"排队或生成中":"待核实")}
      {!o.jobId&&<Button size="sm" variant="ghost" onClick={()=>recover(o)}>查原单</Button>}</div>)}
    {ready.map(o=>{
      const {mute,volume}=settings(o),slot=o.eventId!,placed=clips.some(c=>clipEvent(c)===slot);
      return <div key={slot} className="sd-track"><div className="sd-track__name"><strong>{o.design!.label}</strong> · {seconds(o.targetUs)}s · 已导入{placed?" · 已落轨":""}</div>
        <div className="sd-row">
          <IconButton size="sm" label="试听" title="独立试听" icon={playing===slot?<Square/>:<Play/>} onClick={()=>run("载入试听",()=>listen([o],slot))}/>
          <IconButton size="sm" label="静音" active={mute} icon={mute?<VolumeX/>:<Volume2/>} onClick={()=>setMix({...mix,[slot]:{volume,mute:!mute}})}/>
          <input aria-label="音量" type="range" min="0" max="1" step=".01" value={volume} onChange={e=>setMix({...mix,[slot]:{volume:+e.target.value,mute}})}/>
          <IconButton size="sm" label="重新生成" title="按当前要求重生，成功后替换候选" icon={<RefreshCw/>} disabled={o.design!.kind!==kind||(!video&&!prompt.trim())||rows.some(x=>x.eventId===slot&&x.settled==null)}
            onClick={e=>{setRedo(o);e.currentTarget.closest(".sound-design")?.querySelector(".sd-checkout")?.scrollIntoView({block:"nearest"})}}/>
          <Button size="sm" title="仅替换这条音轨" disabled={!placed} onClick={()=>run("替换",()=>apply([o]))}>替换</Button>
          <IconButton size="sm" label="删除" title={placed?"删除时间线中的音轨":"移除候选，保留素材"} icon={<Trash2/>} onClick={()=>run("移除",()=>apply([o],true))}/>
        </div></div>
    })}
    {ready.length>0&&<div className="sd-row">
      <Button size="sm" disabled={!audible.length} onClick={()=>run("载入混音",()=>listen(audible,"mix"))}>{playing==="mix"?"停止":"混合试听"}</Button>
      <Button size="sm" disabled={rows.some(o=>o.settled==null)} onClick={()=>run("同步落轨",()=>apply(ready))}>落轨或替换</Button>
    </div>}
    {undoRev!=null&&undoRev===p.rev&&<Button size="sm" variant="ghost" icon={<Undo2/>} onClick={()=>run("撤销",async()=>{
      const r=await api.undo(p.id,undoRev);if(current().rev<=r.project.rev)useCut.setState({project:r.project,history:r.history});setUndo(undefined)
    })}>撤销本次操作</Button>}
    </fieldset>}
   </div>
  </section>
}

const KIND_ICONS:Record<string,typeof Zap>={特殊音效:Zap,拟音:Footprints,环境声:Wind,背景音乐:Music,人声:Mic};
const KIND_NOTES:Record<string,string>={特殊音效:"转场、打击、反转",拟音:"脚步、衣料、开门",环境声:"雨夜、街道、宫殿",背景音乐:"按情绪配乐",人声:"呼吸、低语、人群"};
const VIDEO_HINTS=["古风宫廷","都市夜晚","悬疑紧张","甜宠轻快"];
const SOUND_HINTS=["转场呼啸","心跳加速","玻璃碎裂","雷雨"];
const MUSIC_HINTS=["紧张鼓点","温柔钢琴","史诗管弦","轻快电子"];
