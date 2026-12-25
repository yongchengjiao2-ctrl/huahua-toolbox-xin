import { useState } from "react";
import { Seg } from "@hh/ui";
import { useCut } from "@/lib/store";
import type { Clip } from "@/lib/types";
import { US } from "@/lib/util";
import { Section } from "../props/controls";

type Unit = "ms" | "frame";
/** 字幕整体提前 / 延后：选中的几条，或它所在的整条字幕轨 */
export function CaptionShift({ clips }: { clips: Clip[] }) {
  const fps = useCut((s) => s.project?.fps || 30);
  const track = useCut((s) => s.project?.tracks.find((t) => t.kind === "text" && t.clips.some((c) => c.id === clips[0]?.id)));
  const [unit, setUnit] = useState<Unit>("ms"), [text, setText] = useState("100"), [whole, setWhole] = useState<"some" | "all">("some");
  const n = Math.min(unit === "ms" ? 10_000 : 300, Math.max(0, Math.round(Number(text)) || 0)), us = unit === "ms" ? n * 1000 : Math.round((n * US) / fps);
  if (!track) return null;
  const all = track.clips.length;
  const go = (to: -1 | 1) => {
    if (!us) return;
    const args = whole === "all" ? { trackId: track.id, deltaUs: to * us } : { clipIds: clips.map((c) => c.id), deltaUs: to * us };
    void useCut.getState().apply([{ type: "shift_captions", args }], `字幕${to < 0 ? "提前" : "延后"} ${n} ${unit === "ms" ? "毫秒" : "帧"}`);
  };
  const flip = (u: Unit) => { setUnit(u); setText(String(u === unit ? n : u === "frame" ? Math.max(1, Math.round((n * fps) / 1000)) : Math.round((n * 1000) / fps))); };
  return (
    <Section title="时间微调">
      <div className="cap-shift">
        <Seg<"some" | "all"> size="sm" aria-label="移动哪些字幕" value={whole} onChange={setWhole} options={[{ value: "some", label: clips.length > 1 ? `选中的 ${clips.length} 条` : "这一条" }, { value: "all", label: `整条轨 ${all} 条` }]} />
        <div className="cap-shift-row">
          <button type="button" className="btn" disabled={!us} onClick={() => go(-1)}>提前</button>
          <input className="num" inputMode="numeric" aria-label="移动多少" value={text} onChange={(e) => setText(e.target.value)} onBlur={() => setText(String(n))}
            onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); }} />
          <Seg<Unit> size="sm" aria-label="单位" value={unit} onChange={flip} options={[{ value: "ms", label: "毫秒" }, { value: "frame", label: "帧" }]} />
          <button type="button" className="btn" disabled={!us} onClick={() => go(1)}>延后</button>
        </div>
      </div>
    </Section>
  );
}
