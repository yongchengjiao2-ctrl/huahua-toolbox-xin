// 双击文字后直接在画面上改：输入框和画布用同样的字体、字号、位置、角度，画布这时先不画这条。
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useCut } from "@/lib/store";
import type { Clip } from "@/lib/types";
import { withAnim } from "../clipanim";
import { FALLBACK_FONTS, layoutText } from "../textdraw";
import { valueAt } from "./edit";
import { measurePen } from "./geometry";
import { commitLive, setEditing, setLive, useLive } from "./live";

export function InlineText({ clip, w, h }: { clip: Clip; w: number; h: number }) {
  const [text, setText] = useState(clip.text || "");
  const box = useRef<HTMLTextAreaElement>(null), ended = useRef(false), last = useRef(text);
  last.current = text;
  const t = useCut((s) => s.playheadUs), c = withAnim(clip), kv = (k: string) => valueAt(c, k, t);
  const { st, size, lh, maxW, rows } = layoutText(measurePen(), clip, text || " ", h);
  const pad = st.background ? size * 0.3 : 0, room = size; // 光标和正在组的字要有地方，两边各多留一个字
  const width = Math.max(maxW, size) + room * 2, height = rows.length * lh, spacing = (st.letterSpacing || 0) * size;

  useLayoutEffect(() => { box.current?.focus({ preventScroll: true }); box.current?.select(); }, []);
  useEffect(() => { if (box.current) { box.current.scrollTop = 0; box.current.scrollLeft = 0; } }, [text]);

  const close = () => { ended.current = true; if (useLive.getState().editing === clip.id) setEditing(); };
  const save = async () => {
    if (ended.current) return;
    const next = last.current;
    if (!next.trim() || next === clip.text) return close(); // 全删光了就当没改，要删这条用删除键
    ended.current = true;
    setLive({ [clip.id]: { text: next } });
    const job = commitLive([{ type: "set_clip", args: { clipId: clip.id, patch: { text: next } } }], "改文字");
    // 计划正好开始执行，写不进去：框留着，字不丢
    if (!(await job) && useCut.getState().project?.id && box.current) { ended.current = false; return; }
    close();
  };
  const saveRef = useRef(save);
  saveRef.current = save;
  useEffect(() => () => void saveRef.current(), []);

  const line = st.stroke && st.strokeWidth ? st.strokeWidth * size : 0;
  const stop = (e: React.SyntheticEvent) => e.stopPropagation();
  return (
    <textarea ref={box} className="stage-text" aria-label="在画面上改文字" spellCheck={false} wrap="off" value={text}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => void save()}
      onPointerDown={stop} onDoubleClick={stop} onPointerMove={stop}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.nativeEvent.isComposing || e.keyCode === 229) return; // 输入法选字用的回车、Esc
        if (e.key === "Escape") { e.preventDefault(); close(); }
        else if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); void save(); }
      }}
      style={{
        width, height, padding: `0 ${room}px`, fontFamily: `${st.font ? `"${st.font}",` : ""}${FALLBACK_FONTS}`, fontSize: size, lineHeight: `${lh}px`,
        fontWeight: st.bold ? 800 : 500, fontStyle: st.italic ? "italic" : "normal", letterSpacing: spacing, textAlign: (st.align as "left" | "right") || "center",
        color: st.color, caretColor: st.color, WebkitTextStroke: line ? `${line}px ${st.stroke}` : undefined, paintOrder: "stroke fill",
        textShadow: st.shadow ? `${size * 0.06}px ${size * 0.06}px ${(st.shadowBlur ?? 0.3) * size}px ${st.shadow}` : undefined,
        background: st.background ? `linear-gradient(${st.background}, ${st.background}) center / calc(100% - ${2 * (room - pad)}px) 100% no-repeat` : undefined,
        transform: `translate(${w / 2 + (kv("x") * w) / 2 - width / 2}px, ${h / 2 - (kv("y") * h) / 2 - height / 2}px) rotate(${kv("rotation")}deg) scale(${kv("scale")})`,
      }} />
  );
}
