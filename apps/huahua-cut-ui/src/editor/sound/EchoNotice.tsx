import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { api } from "@/lib/api";
import { livePlan, useCut } from "@/lib/store";
import { panelOpen, useSound, viewOf } from "../design/state";

/** 关掉过提示的：草稿 → 当时是哪几段 */
const closed = new Map<string, string>();

/** 已有工程里，视频自带的声音和声音轨上的同一段原声一起响：只提示，不悄悄改 */
export function EchoNotice() {
  const id = useCut((s) => s.project?.id), rev = useCut((s) => s.project?.rev), busy = useCut((s) => !!livePlan(s) || !!s.mcpPreview);
  const [found, setFound] = useState<{ id: string } & Awaited<ReturnType<typeof api.echoes>>>();
  const [, again] = useState(0);
  useEffect(() => {
    if (!id || busy) return;
    let live = true;
    const timer = window.setTimeout(() => void api.echoes(id).then((r) => live && setFound({ id, ...r })).catch(() => undefined), 200);
    return () => { live = false; window.clearTimeout(timer); };
  }, [id, rev, busy]);
  const over = found?.id === id ? found?.soundOverlaps?.[0] : undefined, told = over && "sound:" + over.designId + over.clipIds.join();
  useCut((s) => s.leftTab); // 离开结果页时要重新判断
  const watching = useSound((s) => viewOf(s) === "done" && s.designId === over?.designId && panelOpen(s.tab));
  if (!busy && over && !found?.clipIds.length && !watching && closed.get(id! + "|s") !== told) return (
    <div className="tl-echo" role="status">
      <span title={over.text}>{over.text}</span>
      <button type="button" className="btn" title="分轨静音，可撤销" onClick={() => void useCut.getState().apply(over.trackIds.map((trackId) => ({ type: "set_track", args: { trackId, muted: true } })), "静音分轨")}>静音分轨</button>
      <button type="button" className="tl-echo-x" aria-label="关闭提示" title="先不处理" onClick={() => { closed.set(id! + "|s", told!); again((v) => v + 1); }}><X /></button>
    </div>
  );
  if (busy || !found || found.id !== id || !found.clipIds.length || closed.get(found.id) === found.clipIds.join()) return null;
  const n = found.clipIds.length, stuck = found.locked === n;
  const fix = () => {
    const s = useCut.getState();
    void s.apply([{ type: "fix_echoes", args: {} }], "去掉重复的原声", (r) => s.toast(r[0]?.info || "已修好", "ok"));
  };
  return (
    <div className="tl-echo" role="status">
      <span title="视频自带的声音，和声音轨上的同一段原声同时在响，听起来每句话说两遍">有 {n} 段原声重复，会听成两遍</span>
      {stuck ? <em>视频轨已锁定，解锁后可修</em> : <button type="button" className="btn" title="视频自带的那份静音，保留声音轨的，可撤销" onClick={fix}>一键修好</button>}
      <button type="button" className="tl-echo-x" aria-label="关闭提示" title="先不处理" onClick={() => { closed.set(found.id, found.clipIds.join()); again((v) => v + 1); }}><X /></button>
    </div>
  );
}
