import { AtSign, Check, FileText, Plus } from "lucide-react";
import { ImportIcon } from "@/fx/icons";
import { useEffect, useMemo, useRef, useState } from "react";
import { thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import { shortDur } from "@/lib/util";
import { clipLabel } from "./ChatRefs";
import { SCRIPT_TYPES, openScript, uploadScript } from "./ChatScript";

/**
 * 输入框左下角「＋」和在输入框里打 @：选要引用的内容。
 * 时间线片段随指令一起发送编号；素材库里还没上时间线的，把名字写进指令里。
 */
export function ComposerAdd({ open, setOpen, insert, disabled }: { open: boolean; setOpen: (v: boolean) => void; insert: (text: string) => void; disabled?: boolean }) {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  const box = useRef<HTMLDivElement>(null);
  const [q, setQ] = useState("");
  const file = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!open) return;
    setQ("");
    const close = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false); };
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); setOpen(false); } };
    window.addEventListener("pointerdown", close, true);
    window.addEventListener("keydown", esc, true);
    return () => { window.removeEventListener("pointerdown", close, true); window.removeEventListener("keydown", esc, true); };
  }, [open, setOpen]);
  const { clips, media } = useMemo(() => {
    const has = (n: string) => !q.trim() || n.toLowerCase().includes(q.trim().toLowerCase());
    const all = open && project ? project.tracks.filter((t) => !t.locked).flatMap((t) => t.clips.map((c) => ({ c, name: clipLabel(c.id) }))) : [];
    return {
      clips: all.filter((x) => has(x.name)).slice(0, 60),
      media: open && project ? project.media.filter((m) => has(m.name)).slice(0, 60) : [],
    };
  }, [open, project, q]);
  const thumb = (mediaId?: string, at = 0) => {
    const m = project?.media.find((x) => x.id === mediaId);
    return m && m.kind !== "audio" ? { backgroundImage: `url("${thumbUrl(project!.id, m.id, at, 80)}")` } : undefined;
  };
  return (
    <div className="cadd" ref={box}>
      <button type="button" className="ic" aria-label="添加参考" title="带上剧本，或引用片段和素材（@）" aria-expanded={open} disabled={disabled} onClick={() => setOpen(!open)}><Plus /></button>
      {open && (
        <div className="cadd-pop" role="dialog" aria-label="引用片段或素材" onKeyDown={(e) => e.stopPropagation()}>
          <label className="srch"><AtSign /><input autoFocus placeholder="找片段或素材" value={q} onChange={(e) => setQ(e.target.value)} /></label>
          {!q && project && <div className="cadd-script">
            <button type="button" onClick={() => { setOpen(false); openScript(); }}><FileText />{project.script?.trim() ? "查看和修改剧本" : "粘贴剧本"}</button>
            <button type="button" onClick={() => file.current?.click()}><ImportIcon />上传剧本</button>
            <input ref={file} type="file" hidden accept={SCRIPT_TYPES} aria-label="选择剧本文件" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) { setOpen(false); void uploadScript(f); } }} />
          </div>}
          <div className="cadd-list">
            {clips.length > 0 && <h5>时间线片段</h5>}
            {clips.map(({ c, name }) => {
              const on = selection.includes(c.id);
              return (
                <button type="button" key={c.id} aria-pressed={on} onClick={() => useCut.getState().select(on ? selection.filter((x) => x !== c.id) : [...selection, c.id])}>
                  <i style={thumb(c.mediaId, c.inUs)} /><span>{name}</span><small>{shortDur(c.startUs)} 起</small>{on && <Check />}
                </button>
              );
            })}
            {media.length > 0 && <h5>素材</h5>}
            {media.map((m) => (
              <button type="button" key={m.id} onClick={() => { insert(`「${m.name.replace(/\.[a-z0-9]{2,4}$/i, "")}」`); setOpen(false); }}>
                <i style={thumb(m.id)} /><span>{m.name}</span>{m.kind !== "image" && <small>{shortDur(m.durationUs)}</small>}
              </button>
            ))}
            {!clips.length && !media.length && <p>{q ? "没有找到，换个名字试试" : "还没有片段或素材，先在左侧导入"}</p>}
          </div>
        </div>
      )}
    </div>
  );
}
