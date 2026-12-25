import { ChevronLeft, ChevronRight } from "lucide-react";
import { useShallow } from "zustand/react/shallow";
import { descend } from "@/lib/compound";
import { useCut } from "@/lib/store";

/** 在复合片段里面时，时间线顶上的返回和层级 */
export function Crumbs() {
  const names = useCut(useShallow((s) => (s.whole && s.inside.length ? descend(s.whole, s.inside).names : [])));
  const leave = useCut((s) => s.leave);
  if (!names.length) return null;
  return (
    <nav className="tl-crumbs" aria-label="复合片段的位置">
      <button type="button" className="tl-back" onClick={() => leave()}><ChevronLeft /> 返回</button>
      <button type="button" onClick={() => leave(0)}>主时间线</button>
      {names.map((n, i) => (
        <span key={i}><ChevronRight /><button type="button" className={i === names.length - 1 ? "on" : ""} aria-current={i === names.length - 1 || undefined} title={n} onClick={() => leave(i + 1)}>{n}</button></span>
      ))}
      <small>改的是里面的内容，外面跟着变</small>
    </nav>
  );
}
