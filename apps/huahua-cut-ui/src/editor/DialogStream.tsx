import { useEffect, useMemo, useRef } from "react";
import { useCut } from "@/lib/store";
import type { ChatState, Project } from "@/lib/types";
import { clearCrew, previewDialogCrew, reducedMotion, type CrewTarget } from "./crew/state";

const work: Record<string, [string, string]> = {
  tighten: ["edit", "精简镜头"], assemble: ["media", "排片"], scenes: ["edit", "分镜"], speed: ["edit", "变速"],
  transcribe: ["caption", "听写"], translate: ["caption", "翻译"], grade: ["color", "调色"],
  beauty: ["color", "柔肤"], export: ["deliver", "导出"], move: ["edit", "移动"],
  delete: ["edit", "删除"], trim: ["edit", "修剪"], split: ["edit", "分割"],
  caption: ["caption", "字幕"], subtitle: ["caption", "字幕"], transition: ["edit", "转场"],
  volume: ["sound", "音量"], music: ["sound", "音乐"], sfx: ["sound", "音效"],
};
type Span = CrewTarget & { mediaId?: string };
function ranges(project: Project, selection: string[]) {
  const selected = new Set(selection);
  const onTrack = project.tracks.flatMap(track => track.clips
    .filter(c => selected.size ? selected.has(c.id) : track.main)
    .map(c => ({ trackId: track.id, trackKind: track.kind, clipId: c.id, mediaId: c.mediaId,
      startUs: c.startUs, endUs: c.startUs + c.durationUs, atUs: c.startUs })));
  if (onTrack.length) return onTrack;
  const main = project.tracks.find(t => t.main);
  let at = 0;
  return (project.media ?? []).filter(m => m.kind === "video").map(m => {
    const startUs = at;
    at += m.durationUs;
    return { trackId: main?.id, trackKind: "video", mediaId: m.id, startUs, endUs: at, atUs: startUs };
  });
}

function activeKind(stage: string) {
  if (/翻译/.test(stage)) return "translate";
  if (/语音|重复对白|听写/.test(stage)) return "transcribe";
  if (/镜头/.test(stage)) return "scenes";
  if (/色彩|调色/.test(stage)) return "grade";
  return "";
}

/** Keep the 1–16 cursor preference, roles and motion settings from the editor.
 * The sweep is a visual preview of the real scope. Only server events advance
 * the text, action labels or translation count. */
export function DialogStream({ project, chat }: {project: Project; chat: ChatState}) {
  const user = chat.messages[chat.messages.length - 1];
  const owner = `dialog-${project.id}-${user?.id}`;
  const selection = user?.selection?.join(",") ?? "";
  const spans: Span[] = useMemo(() => ranges(project, selection ? selection.split(",") : []), [project, selection]);
  const { cursors, pace } = useCut(s => s.settings);
  const stages = useRef(chat);
  stages.current = chat;
  useEffect(() => {
    if (!spans.length || reducedMotion()) return;
    const count = Math.min(Math.max(1, cursors), Math.max(2, spans.length));
    const ms = Math.max(390, Math.round(1050 / Math.sqrt(Math.max(1, pace))));
    let beat = 0;
    const inspect = () => {
      const st = stages.current;
      const kinds = st.live?.kinds ?? [];
      const stage = st.stage ?? "";
      const current = activeKind(stage);
      const nth = stage.match(/(\d+)\s*\/\s*\d+/);
      const first = nth ? Math.max(0, Number(nth[1]) - 1) : Math.floor(beat / 2);
      previewDialogCrew(owner, Array.from({ length: count }, (_, i) => {
        const span = spans[(first + i) % spans.length];
        const kind = current || (kinds.length ? kinds[(kinds.length - 1 + i) % kinds.length] : "");
        const [role, name] = work[kind] || (span.clipId ? ["edit", "时间线"] : ["media", "素材"]);
        const offset = (beat + i) % 2 === 0 ? .16 : .84;
        const atUs = Math.round(span.startUs + (span.endUs - span.startUs) * offset);
        return { role, roleName: name, verb: "预览", target: { ...span, atUs }, from: span.mediaId };
      }), ms);
      beat++;
    };
    inspect();
    const timer = window.setInterval(inspect, ms + 155);
    return () => { window.clearInterval(timer); clearCrew(owner); };
  }, [owner, spans, cursors, pace]);
  const live = chat.live;
  const kinds = [...new Set(live?.kinds ?? [])];
  return <div className="dialog-stream" role="status" aria-label="实时改片方案">
    {live?.text && <p>{live.text}</p>}
    {kinds.length > 0 && <div className="dialog-stream-steps">
      {kinds.map(k => <span key={k}>{work[k]?.[1] ?? "剪辑"}</span>)}
    </div>}
    <div className="dialog-hint"><i className="dialog-dot" />
      {chat.stage || "正在接收方案"}
      {live?.translated && activeKind(chat.stage || "") === "translate" ? ` · 本批已译 ${live.translated} 条` : ""}
    </div>
  </div>;
}
