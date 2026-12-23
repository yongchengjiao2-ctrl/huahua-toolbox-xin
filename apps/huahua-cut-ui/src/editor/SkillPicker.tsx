import { Check, ChevronDown, Laptop, Sparkle } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import type { ClientPlan } from "@/lib/types";
import { skillName } from "@/lib/agentSkill";
import { planPrice } from "./releasePrice";

export const LOCAL_SKILL = "__local";

/** 输入框旁的 Skill 选择：后台发布了几个对话 Skill 就列几个（名称、说明、价格），最后一项是本机免费指令 */
export function SkillPicker({ plans, value, test, disabled, onPick, legacy }: {
  plans: ClientPlan[]; value: string; test: boolean; disabled?: boolean; onPick: (id: string) => void;
  /** 旧版云端对话（没有发布清单）时显示的那一项 */
  legacy?: { name: string; price: string };
}) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  useEffect(() => {
    if (!open) return;
    const close = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false); };
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      setOpen(false);
      box.current?.querySelector<HTMLElement>(".skill-btn")?.focus();
    };
    window.addEventListener("pointerdown", close, true);
    window.addEventListener("keydown", esc, true);
    (list.current?.querySelector<HTMLElement>("[aria-selected=true]") || list.current?.querySelector<HTMLElement>("[role=option]"))?.focus();
    return () => { window.removeEventListener("pointerdown", close, true); window.removeEventListener("keydown", esc, true); };
  }, [open]);
  const rows = [
    ...plans.map((p) => ({ id: p.planId, name: skillName(p), note: p.summary, price: planPrice(p, test) })),
    ...(!plans.length && legacy ? [{ id: "", name: legacy.name, note: "", price: legacy.price }] : []),
    { id: LOCAL_SKILL, name: "本机指令", note: "配乐、音效、分割镜头、加字幕，只在这台电脑上做", price: "免费" },
  ];
  const cur = rows.find((r) => r.id === value) || rows[0];
  const move = (e: React.KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = Array.from(list.current!.querySelectorAll<HTMLElement>("[role=option]"));
    const i = items.indexOf(document.activeElement as HTMLElement);
    items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
  };
  return (
    <div className="skill" ref={box} onKeyDown={(e) => e.stopPropagation()}>
      <button type="button" className="pill skill-btn" disabled={disabled} aria-haspopup="listbox" aria-expanded={open} aria-controls={id} title={`当前 Skill：${cur.name}`} onClick={() => setOpen(!open)}>
        {cur.id === LOCAL_SKILL ? <Laptop /> : <Sparkle />}<span>{cur.name}</span><ChevronDown />
      </button>
      {open && (
        <div className="skill-pop" role="listbox" id={id} aria-label="选择 Skill" ref={list} onKeyDown={move}>
          {rows.map((r) => (
            <button type="button" key={r.id} role="option" aria-selected={r.id === cur.id} data-skill={r.id} className={r.id === cur.id ? "on" : ""}
              onClick={() => { onPick(r.id); setOpen(false); box.current?.querySelector<HTMLElement>(".skill-btn")?.focus(); }}>
              <b>{r.name}</b>
              {r.note && <small>{r.note}</small>}
              <em>{r.price}</em>
              {r.id === cur.id && <Check className="skill-ok" aria-hidden />}
            </button>
          ))}
          {!plans.length && !legacy && <p>站长还没有发布对话 Skill，目前可以用本机指令。</p>}
        </div>
      )}
    </div>
  );
}
