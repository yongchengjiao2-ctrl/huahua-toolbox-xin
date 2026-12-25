import { Check, Plus } from "lucide-react";
import { type HTMLAttributes, type ReactNode, useEffect, useRef, useState } from "react";
import { useCut } from "@/lib/store";

/** 卡片右下角的圆形「+」：悬停或键盘聚焦时出现；加上以后变成对勾停一下 */
export function AddButton({ label, title = "加到播放头处", onAdd, className = "" }: { label: string; title?: string; onAdd: () => unknown; className?: string }) {
  const [state, setState] = useState<"" | "busy" | "done">("");
  const timer = useRef(0);
  useEffect(() => () => clearTimeout(timer.current), []);
  const add = async () => {
    if (state === "busy") return;
    setState("busy");
    const ok = await Promise.resolve(onAdd()).catch(() => false);
    setState(ok ? "done" : "");
    clearTimeout(timer.current);
    if (ok) timer.current = window.setTimeout(() => setState(""), 900);
  };
  return (
    <button type="button" className={`card-add${state === "done" ? " done" : ""} ${className}`} aria-label={label} title={title}
      onClick={(e) => { e.stopPropagation(); void add(); }} onDoubleClick={(e) => e.stopPropagation()} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") e.stopPropagation(); }}>
      {state === "done" ? <Check /> : <Plus />}
    </button>
  );
}

/**
 * 素材面板的卡片：点一下是选中并在播放器里预览，点「+」才加上。
 * id 用来记住选中的是哪张；applied 表示已经用在当前片段上，显示对勾；drag 留给「拖到时间线」用。
 */
export function LibCard({ id, name, applied, onPreview, onAdd, addTitle, children, extra, showName = true, drag }: {
  id: string; name: string; applied?: boolean; onPreview: () => void; onAdd: () => unknown; addTitle?: string; children: ReactNode; extra?: ReactNode; showName?: boolean; drag?: HTMLAttributes<HTMLDivElement>;
}) {
  const on = useCut((s) => s.trial?.key === id);
  return (
    <div className={`preset lib-card${on ? " on" : ""}${applied ? " applied" : ""}`} role="option" aria-selected={on} aria-label={applied ? `${name}，已用在当前片段` : name} tabIndex={0} data-card={id}
      title={`${name}：点一下预览，点「＋」加上`} {...drag}
      onClick={onPreview} onKeyDown={(e) => { if (e.target !== e.currentTarget || e.key !== "Enter") return; e.preventDefault(); e.stopPropagation(); onPreview(); }}>
      <div className="lib-card__pic">
        {children}
        {applied && <span className="card-on" title="已用在当前片段"><Check /></span>}
        <AddButton label={`加上 ${name}`} title={addTitle} onAdd={onAdd} />
      </div>
      {showName && <span className="lib-card__nm">{name}</span>}
      {extra}
    </div>
  );
}
