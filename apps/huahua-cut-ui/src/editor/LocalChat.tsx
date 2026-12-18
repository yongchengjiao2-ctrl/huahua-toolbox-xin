import { useRef } from "react";
import { create } from "zustand";
import { type LocalAudioItem, parseLocalEdit, previewLocalEdit, localEditError } from "@/lib/localEdit";
import { useCut } from "@/lib/store";
import { ChatSend } from "./ChatSend";

type LocalRound = {
  scope:string; at:number; instruction:string; pending:boolean;
  revision:number; items?:LocalAudioItem[]; audio?:boolean;
  planId?:string; message?:string; error?:string;
};

// In-memory only, never save instructions to shared storage.
export const useLocalRounds=create<Record<string,LocalRound>>(()=>({}));
export function LocalSend({scope,text,onDone}:{scope:string;text:string;onDone:()=>void}) {
  const intent=parseLocalEdit(text);
  const project=useCut(s=>s.project);
  const busy=useLocalRounds(rows=>Object.values(rows).some(r=>r.scope===scope&&r.pending));
  const submitting=useRef(false);
  if(!intent)return null;
  const reason=!project?"请先打开草稿":busy?"本机正在生成预览":intent.reason||"";
  const audio=intent.kind==="music"||intent.kind==="sfx";
  const libraryOnly=audio&&intent.libraryOnly;
  async function start(){
    if(!project||reason||submitting.current||project!==useCut.getState().project)return;
    submitting.current=true;
    const key=crypto.randomUUID();
    const row={scope,audio,revision:project.rev,at:Date.now(),instruction:text.trim(),pending:true};
    useLocalRounds.setState({[key]:row});
    onDone();
    try{
      const result=await previewLocalEdit(text);
      useLocalRounds.setState({[key]:{...row,pending:false,...result}});
    }catch(error){
      useLocalRounds.setState({[key]:{...row,pending:false,error:localEditError(error)}});
    }finally{submitting.current=false}
  }
  return <>
    {intent.reason&&<small role="alert">{intent.reason}</small>}
    {audio&&!intent.reason&&<small>{libraryOnly?"仅用已绑定的本地库":"本机选配 · 可用内置声音"}</small>}
    <ChatSend reason={reason} price="本机免费" scope={intent.label+"，仅在本机预览，手动应用后才会修改时间线。"} onSend={start}/>
  </>;
}
