import { useState, useEffect, useRef } from "react";
import { Play, Square, Trash2, RotateCw, Undo2, Volume2, VolumeX } from "lucide-react";
import { api, mediaUrl, thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AICatalog, Project, Op } from "@/lib/types";
import type { Order } from "./SfxStudio";
import { srcAt } from "./anim";
import "./SoundDesign.css";

type Kind="video"|"sound"|"music";
export type DesignMeta={batch:string;slot:string;label:string;kind:Kind};
export type DesignQuote={
  maxMicros:number;estimatedMicros:number;expiry:number;
  lines:{label:string;input:{startUs:number;durationUs:number;mode:"video"|"text";serviceId:string;quoteId:string};
    quote:{quoteId:string;maxMicros:number;expiresAt:string|number}}[];
};
type Props={
  p:Project;account:string;catalog:AICatalog;orders:Order[];budget:string;remaining:number;hash:string;
  current:()=>Project; run:(label:string,fn:()=>Promise<void>)=>Promise<void>;recover:(o:Order)=>void;
  busy:string;notice:string;submit:(q:DesignQuote,m:DesignMeta)=>Promise<void>;setBudget:(v:string)=>void;
};
const kinds=["特殊音效","拟音","环境声","背景音乐","人声"];
const sec=(us:number)=>us/1e6;
const us=(v:string)=>Math.round(Number(v)*1e6);
const emptyMix={volume:.8,mute:false};
const clipEvent=(c:unknown)=>(c as {sfxMeta?:{eventId?:string}}).sfxMeta?.eventId;

export function SoundDesign({p,catalog,account,orders,budget,remaining,hash,current,run,recover,submit,busy,notice,setBudget}:Props){
  const selection=useCut(s=>s.selection);
  const clips=p.tracks.flatMap(t=>t.clips||[]);
  const videos=p.tracks.filter(t=>!t.hidden&&t.kind==="video").flatMap(t=>t.clips||[]).filter(c=>c.kind==="video");
  const end=clips.reduce((n,c)=>Math.max(n,c.startUs+c.durationUs),0);
  const [kind,setKind]=useState<Kind>("video");
  const video=kind==="video";
  const [scope,setScope]=useState(selection.some(id=>videos.some(c=>c.id===id))?"clip":"all");
  const [id,setID]=useState("");
  const clip=videos.find(c=>c.id===id)||videos.find(c=>selection.includes(c.id))||videos[0];
  const [from,setFrom]=useState("0"),[until,setUntil]=useState(String(Math.min(60,sec(end))));
  const [length,setLength]=useState("5"),[count,setCount]=useState(1);
  const [target,setTarget]=useState(()=>Math.min(end,Math.round(useCut.getState().playheadUs)));
  const [categories,setCategories]=useState(["拟音","环境声"]);
  const [prompt,setPrompt]=useState("");
  const [service,setService]=useState("");
  const owner=useCut(s=>s.cloud.loggedIn?s.cloud.user?.id:undefined);
  const feature=video?"cut.sfx.video":"cut.sfx.text";
  const services=catalog.release?catalog.release.plans.filter(p=>p.featureId===feature&&p.rates.length===1&&p.rates[0].featureId===feature)
    .map(p=>({id:p.hash,name:p.name+" · "+(p.planName||p.planId),default:false})):catalog.capabilities.find(c=>c.id==="sfx")?.services.filter(s=>s.cloud&&s.available&&"mode" in s&&s.mode===(video?"video":"text"))||[];
  const svc=services.find(s=>s.id===service)||services.find(s=>s.default)||services[0];
  const startUs=!video?target:scope==="all"?0:scope==="range"?us(from):clip?.startUs||0;
  const durationUs=!video?us(length):scope==="all"?end:scope==="range"?us(until)-startUs:clip?.durationUs||0;
  const frame=videos.find(c=>c.startUs<startUs+durationUs&&c.startUs+c.durationUs>startUs);
  const req={projectId:p.id,rev:p.rev,serviceId:svc?.id,version:catalog.version,mode:kind,scope,clipId:clip?.id||"",startUs,durationUs,categories,count,prompt};
  const key=JSON.stringify([req,budget,hash,catalog.billingLocked,catalog.configOffline,!!catalog.release]);
  const [offer,setOffer]=useState<{key:string;q:DesignQuote;meta:DesignMeta}>();
  const [accepted,setAccepted]=useState(false);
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
  const batch=chosenBatch||batches[0];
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
  useEffect(()=>{setOffer(undefined);setAccepted(false)},[key]);
  useEffect(()=>{
    if(!offer)return;
    const timer=setTimeout(()=>setOffer(undefined),Math.max(0,offer.q.expiry-Date.now()));
    return ()=>clearTimeout(timer);
  },[offer]);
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
  const problem=design.some(o=>o.settled==null&&o.jobId)?"请等待上一批任务导入或查原单":catalog.release&&(!catalog.release.version||!catalog.release.revision||catalog.release.restricted||!owner||owner!==catalog.configOwner)?"请先同步当前账号的已发布声音方案":catalog.billingLocked?"计费已锁定":
    catalog.configOffline?"离线，暂不能报价":!account?"请先登录":!navigator.locks||!hash?"等待安全预算锁和工程校验":
    !svc?"未配置当前模式的声音方案":"";
  async function quote(o?:Order){
    setOffer(undefined);setAccepted(false);
    const meta=o?.design||{batch:crypto.randomUUID(),slot:"",label:"",kind};
    const body=o?{...req,scope:"range",mode:meta.kind,startUs:o.targetUs,durationUs:o.durationUs,count:1,categories:[meta.label]}:req;
    const q=await api.sound<DesignQuote>("/api/cut/sfx/design/quote",body);
    q.expiry=Math.min(...q.lines.map(({quote})=>{
      const n=Number(quote.expiresAt);return Number.isFinite(n)?n*(n<1e12?1000:1):Date.parse(String(quote.expiresAt))
    }));
    if(!q.lines.length||!Number.isFinite(q.expiry)||q.expiry<=Date.now()||!Number.isSafeInteger(q.maxMicros)||
      q.maxMicros!==q.lines.reduce((sum,l)=>sum+l.quote.maxMicros,0)||
      q.lines.some(l=>!l.quote.quoteId||l.input.quoteId!==l.quote.quoteId||l.input.serviceId!==svc?.id||l.quote.maxMicros<0))
      throw Error("报价无效，请重试");
    setOffer({q,key,meta});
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
  const active=offer?.key===key?offer:undefined;
  const audible=ready.filter(o=>!settings(o).mute);
  const head=()=>Math.min(end,Math.round(useCut.getState().playheadUs));
  return <section className="sfx-studio sound-design" onKeyDown={e=>e.stopPropagation()} aria-label="声音设计">
   <div className="sfx-scroll">
    <fieldset disabled={!!busy}>
    <div className="seg">{(["video","sound","music"] as const).map((k,i)=><button key={k} aria-pressed={kind===k}
      onClick={()=>{setKind(k);setPrompt("")}}>{["视频配声","独立音效","独立音乐"][i]}</button>)}</div>
    {video?<><div className="seg">{["clip","range","all"].map((s,i)=><button key={s} aria-pressed={s===scope} onClick={()=>setScope(s)}>{["片段","选区","全片"][i]}</button>)}</div>
    {scope==="clip"&&<select aria-label="视频片段" value={clip?.id||""} onChange={e=>setID(e.target.value)}>
      {videos.map(c=><option key={c.id} value={c.id}>{sec(c.startUs)}s · {c.name||"视频"}</option>)}</select>}
    {scope==="range"&&<div className="sd-row">{[from,until].map((v,i)=><label key={i}>{i?"结束":"开始"}（秒）
      <input type="number" min="0" step=".001" value={v} onChange={e=>(i?setUntil:setFrom)(e.target.value)}/>
      <button onClick={()=>(i?setUntil:setFrom)(String(sec(head())))}>取播放头</button></label>)}</div>}
    <div className="sd-row">
      {frame?.mediaId&&<img alt="画面" src={thumbUrl(p.id,frame.mediaId,srcAt(frame,Math.max(0,startUs-frame.startUs)))}/>}
      <button disabled={!frame||startUs<0||durationUs<=0||startUs+durationUs>end} onClick={()=>{
        stop();if(playing==="view")return;
        useCut.getState().seek(startUs);useCut.getState().setPlaying(true);previewEnd.current=startUs+durationUs;setPlaying("view")
      }}>{playing==="view"?<Square/>:<Play/>}画面预览</button>
      <span>{sec(startUs)} – {sec(startUs+durationUs)} 秒</span></div>
    <div className="sd-grid">{kinds.map(k=><button key={k} aria-pressed={categories.includes(k)}
      onClick={()=>setCategories(old=>old.includes(k)?old.filter(x=>x!==k):[...old,k])}>{k}</button>)}</div>
    <small>4–60 秒 · 每类单独生成一条候选音轨，可能混入其他声音。</small></>:
    <div className="sd-row">
      <label>秒数<input type="number" min=".1" max="60" step=".1" value={length} onChange={e=>setLength(e.target.value)}/></label>
      <label>数量<input type="number" min="1" max="5" value={count} onChange={e=>setCount(+e.target.value)}/></label>
      <button onClick={()=>setTarget(head())}>取播放头 {sec(target)}s</button>
    </div>}
    <textarea aria-label="声音要求" placeholder={video?"额外要求，例如人声台词和出现时点":"描述声音、风格和节奏"} value={prompt} onChange={e=>setPrompt(e.target.value)} maxLength={1000}/>
    <>
      {catalog.release&&<small>发布版本 {catalog.release.revision} · 按方案从个人钱包计费</small>}
      <select aria-label="声音服务" value={svc?.id||""} onChange={e=>setService(e.target.value)}>{services.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}</select>
      <label>当前工程预算（积分）<input type="number" min="0" step=".01" value={budget} onChange={e=>setBudget(e.target.value)}/></label>
      <small>剩余 {sec(remaining)} 积分 · 每条 {sec(durationUs)} 秒</small>
      <button className="sd-quote" disabled={!!problem||(!video&&!prompt.trim())||(video&&!categories.length)} onClick={()=>run("正在询价",()=>quote())}>获取报价</button>
    </>
    {problem&&<small>{problem}</small>}
    {active&&<div className="sd-offer">
      {active.q.lines.map(l=><div key={l.quote.quoteId}>{l.label} · {sec(l.input.durationUs)} 秒 · 上限 {sec(l.quote.maxMicros)} 积分</div>)}
      <strong>预计 {sec(active.q.estimatedMicros)} · 最多 {sec(active.q.maxMicros)} 积分</strong>
      <label><input type="checkbox" checked={accepted} onChange={e=>setAccepted(e.target.checked)}/>同意{video?"上传选区合成画面（静音）和要求":"发送描述"}，按条计费，成功后导入工程</label>
      <button disabled={!accepted||!budget||remaining<active.q.maxMicros||!!problem} onClick={()=>run("提交生成",async()=>{
        setOffer(undefined);setAccepted(false);choose(active.meta.batch);await submit(active.q,active.meta)
      })}>确认生成</button></div>}
    </fieldset>
    <div role="status">{busy||notice}</div>
    {!!batches.length&&<fieldset disabled={!!busy}>
    <select aria-label="生成批次" value={batch} onChange={e=>choose(e.target.value)}>{batches.map((id,i)=><option key={id} value={id}>第 {batches.length-i} 批 · {design.find(o=>o.design!.batch===id)?.design?.label}</option>)}</select>
    {rows.filter(o=>!o.outputs).map(o=><div key={o.requestId}>{o.design!.label} · {o.error||(o.jobId?"排队或生成中":"待核实")}
      {!o.jobId&&<button onClick={()=>recover(o)}>查原单</button>}</div>)}
    {ready.map(o=>{
      const {mute,volume}=settings(o),slot=o.eventId!,placed=clips.some(c=>clipEvent(c)===slot);
      return <div key={slot} className="sd-track"><strong>{o.design!.label}</strong> · {sec(o.targetUs)}s · 已导入{placed?" · 已落轨":""}
        <div className="sd-row">
          <button aria-label="试听" title="独立试听" onClick={()=>run("载入试听",()=>listen([o],slot))}>{playing===slot?<Square/>:<Play/>}</button>
          <button aria-label="静音" title="静音" aria-pressed={mute} onClick={()=>setMix({...mix,[slot]:{volume,mute:!mute}})}>{mute?<VolumeX/>:<Volume2/>}</button>
          <input aria-label="音量" type="range" min="0" max="1" step=".01" value={volume} onChange={e=>setMix({...mix,[slot]:{volume:+e.target.value,mute}})}/>
          <button aria-label="重新生成" title="按当前要求重生，成功后替换候选" disabled={!!problem||o.design!.kind!==kind||(!video&&!prompt.trim())||rows.some(x=>x.eventId===slot&&x.settled==null)}
            onClick={()=>run("重新询价",()=>quote(o))}><RotateCw/></button>
          <button title="仅替换这条音轨" disabled={!placed} onClick={()=>run("替换",()=>apply([o]))}>替换</button>
          <button aria-label="删除" title={placed?"删除时间线中的音轨":"移除候选，保留素材"} onClick={()=>run("移除",()=>apply([o],true))}><Trash2/></button>
        </div></div>
    })}
    {ready.length>0&&<div className="sd-row">
      <button disabled={!audible.length} onClick={()=>run("载入混音",()=>listen(audible,"mix"))}>{playing==="mix"?"停止":"混合试听"}</button>
      <button onClick={()=>run("同步落轨",()=>apply(ready))}>落轨或替换</button>
    </div>}
    {undoRev!=null&&undoRev===p.rev&&<button onClick={()=>run("撤销",async()=>{
      const r=await api.undo(p.id,undoRev);if(current().rev<=r.project.rev)useCut.setState({project:r.project,history:r.history});setUndo(undefined)
    })}><Undo2/>撤销本次操作</button>}
    </fieldset>}

   </div>
  </section>
}
