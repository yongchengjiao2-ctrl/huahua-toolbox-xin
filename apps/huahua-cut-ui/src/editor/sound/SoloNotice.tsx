import "./solo.css";
import { useEffect, useRef, useState } from "react";
import { Headphones, X } from "lucide-react";
import type { Project, Track } from "@/lib/types";
import { hasSound } from "./clips";
import { openAll, soloTracks, soundNames } from "./solo";

const hushed = (p: Project) => (soloTracks(p).length ? p.tracks.filter((t) => t.kind === "audio" && !t.solo && !t.muted) : []);
/** 这条轨道上有哪些素材 */
const inside = (t?: Track) => new Set(t?.clips.map((c) => c.mediaId || c.id));

/** 有「只听」时，打开旧工程、或新放上去的声音没有响：提示一次，不自动改 */
export function SoloNotice({ project }: { project: Project }) {
  const last = useRef<Project>(undefined);
  const [say, setSay] = useState<{ id: string; text: string }>();
  useEffect(() => {
    const was = last.current;
    last.current = project;
    const quiet = hushed(project);
    if (!soloTracks(project).length) return setSay(undefined);
    if (was?.id !== project.id) {
      const on = soloTracks(project);
      if (on.every((t) => t.muted)) return setSay({ id: project.id, text: `正在只听 ${soundNames(project, on)}，但它自己静音着，所以全都没有声音` });
      const full = project.tracks.filter((t) => !t.solo && !t.muted && t.clips.some((c) => hasSound(project, c)));
      return setSay(full.length ? { id: project.id, text: `正在只听 ${soundNames(project, soloTracks(project))}，${soundNames(project, full)} 没有声音` } : undefined);
    }
    const fresh = quiet.filter((t) => {
      const old = was.tracks.find((x) => x.id === t.id), had = inside(old);
      return !old || [...inside(t)].some((k) => !had.has(k));
    });
    if (fresh.length) setSay({ id: project.id, text: `新加的 ${soundNames(project, fresh)} 没有声音，因为正在只听 ${soundNames(project, soloTracks(project))}` });
  }, [project]);
  if (!say || say.id !== project.id || !soloTracks(project).length) return null;
  return (
    <div className="tl-echo tl-solo-say" role="status">
      <Headphones /><span>{say.text}</span>
      <button type="button" className="btn" title="取消所有「只听」，可撤销" onClick={() => void openAll()}>全部打开</button>
      <button type="button" className="tl-echo-x" aria-label="关闭提示" title="就这样听" onClick={() => setSay(undefined)}><X /></button>
    </div>
  );
}
