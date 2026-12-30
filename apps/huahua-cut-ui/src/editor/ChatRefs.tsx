import { useState } from "react";
import { ChevronDown, ChevronUp, Film, X } from "lucide-react";
import { useCut } from "@/lib/store";

/** 输入框上方的「@ 引用片段」：时间线上选中的片段会随指令一起发送，这里用 Token 显示，可逐个移除 */
export function ChatRefs() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  const clips = project?.tracks.flatMap((t) => t.clips) || [];
  const picked = selection.map((id) => clips.find((c) => c.id === id)).filter(Boolean);
  const [expanded, setExpanded] = useState(false);
  if (!picked.length) return null;
  const many = picked.length > 4;
  const Toggle = expanded ? ChevronUp : ChevronDown;
  return (
    <div className="chat-refs" aria-label="引用的片段">
      {many && <button className="chat-token chat-ref-summary" aria-expanded={expanded} type="button" onClick={() => setExpanded(!expanded)}>
        <Film aria-hidden />已引用 {picked.length} 个片段<Toggle aria-hidden />
      </button>}
      {(!many || expanded) && picked.map((c, i) => (
        <span key={c!.id} className="chat-token">
          <Film aria-hidden />{many ? `${i+1} · ` : ""}{clipLabel(c!.id)}
          <button type="button" aria-label={"取消引用 " + clipLabel(c!.id)} onClick={() => useCut.getState().select(selection.filter((x) => x !== c!.id))}><X /></button>
        </span>
      ))}
    </div>
  );
}

/** 片段在 @ Token 里的名字：素材名（去扩展名），找不到时用片段号 */
export function clipLabel(id: string) {
  const p = useCut.getState().project;
  const c = p?.tracks.flatMap((t) => t.clips).find((x) => x.id === id);
  if (!c) return "片段";
  const name = c.name || p?.media.find((m) => m.id === c.mediaId)?.name || (c as { text?: string }).text || "片段";
  return name.replace(/\.[a-z0-9]{2,4}$/i, "").slice(0, 16);
}
