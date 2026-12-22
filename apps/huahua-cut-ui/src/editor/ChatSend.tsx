import { Info, Send } from "lucide-react";
import { useId, useLayoutEffect, useState } from "react";

type Tip = "scope" | "reason";

// Native disabled buttons cannot receive focus. Keep a keyboard target for
// the explanation without adding an activation handler to the wrapper.
export function ChatSend({reason,scope,price,onSend}:{
  reason:string;scope:string;price?:string;onSend?:()=>void;
}) {
  const id=useId();
  const [tip,show]=useState<Tip|null>(null);
  useLayoutEffect(()=>{
    if(!tip)return;
    if(tip==="reason"&&!reason){show(null);return}
    // A hover may leave focus in the editor, outside the chat controls.
    const dismiss=(event:KeyboardEvent)=>{
      if(event.key!=="Escape"||event.isComposing)return;
      event.stopPropagation();
      show(null);
    };
    window.addEventListener("keydown",dismiss,true);
    return ()=>window.removeEventListener("keydown",dismiss,true);
  },[tip,reason]);

  function trigger(which:Tip) {
    const open=()=>show(which);
    const close=()=>show(current=>current===which?null:current);
    return {onMouseEnter:open,onMouseLeave:close,onFocus:open,onBlur:close};
  }

  return <div className="chat-actions">
    <button type="button" className="chat-info" aria-label="查看发送内容" aria-expanded={tip==="scope"}
      aria-describedby={id} onClick={()=>show("scope")} {...trigger("scope")}>
      <Info size={16} aria-hidden/>
    </button>
    <span className="chat-tip" id={id} role="tooltip" hidden={tip!=="scope"}>{scope}</span>
    <span className="chat-keys">Enter 发送 · Shift+Enter 换行</span>
    <div className="chat-send-slot" tabIndex={reason?0:undefined} role={reason?"group":undefined}
      aria-label={reason?"发送":undefined} aria-describedby={reason?id+"-reason":undefined}
      {...(reason?trigger("reason"):{})}>
      <button data-chat-send type="button" className="btn chat-send-btn" disabled={!!reason}
        aria-describedby={id} onClick={onSend}>{price?price+" · ":""}发送<Send size={14} aria-hidden/></button>
      {reason&&<span id={id+"-reason"} role="tooltip" className="chat-tip" hidden={tip!=="reason"}>{reason}</span>}
    </div>
  </div>;
}
