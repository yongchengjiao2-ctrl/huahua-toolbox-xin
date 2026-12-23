import { type ReactNode, useRef, useState } from "react";
import { AutoText } from "@/ui/AutoText";
import { ChatRefs } from "./ChatRefs";
import { ComposerAdd } from "./ComposerAdd";
import { SCRIPT_PASTE, ScriptDialog, ScriptToken, saveScript } from "./ChatScript";

/** 对话输入框：引用的片段 → 文字 → ＋ / Skill / 价格 / 发送。Enter 发送，Shift+Enter 换行 */
export function Composer({ text, setText, busy, placeholder, planId, skill, send, stop, foot, above }: {
  text: string; setText: (v: string) => void; busy?: boolean; placeholder: string; planId?: string;
  skill: ReactNode; send: ReactNode; stop?: ReactNode; foot?: ReactNode; above?: ReactNode;
}) {
  const root = useRef<HTMLDivElement>(null);
  const [adding, setAdding] = useState(false);
  const field = () => root.current?.querySelector<HTMLTextAreaElement>("textarea");
  return (
    <div className="chat-foot r17-chat" aria-busy={busy} data-published-agent={planId} ref={root}>
      {above}
      <div className="cp">
        <ScriptToken />
        <ChatRefs />
        <AutoText
          disabled={busy} aria-label="本轮改片指令" value={text} minRows={2} maxRows={6} maxLength={4000} placeholder={placeholder}
          onChange={(e) => {
            const v = e.target.value, at = e.target.selectionStart;
            // 新打出一个 @：打开引用列表，@ 本身不进指令
            if (v.length === text.length + 1 && v[at - 1] === "@") {
              setText(v.slice(0, at - 1) + v.slice(at));
              setAdding(true);
            } else setText(v);
          }}
          onPaste={(e) => {
            // 整段剧本放不进一条要求里：存成草稿剧本，随要求一起带上
            const pasted = e.clipboardData.getData("text/plain");
            if ([...pasted.trim()].length < SCRIPT_PASTE) return;
            e.preventDefault();
            void saveScript(pasted);
          }}
          onKeyDown={(e) => {
            e.stopPropagation(); // 不触发剪辑快捷键
            if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
            e.preventDefault();
            root.current?.querySelector<HTMLButtonElement>("[data-chat-send]:not(:disabled)")?.click();
          }}
        />
        <div className="cp-row">
          <ComposerAdd open={adding} setOpen={setAdding} disabled={busy} insert={(t) => { setText(text + t); requestAnimationFrame(() => field()?.focus()); }} />
          {skill}
          <span className="cp-gap" />
          {stop}
          <div className="cp-send">{send}</div>
        </div>
      </div>
      {foot && <div className="cp-foot">{foot}</div>}
      <ScriptDialog />
    </div>
  );
}
