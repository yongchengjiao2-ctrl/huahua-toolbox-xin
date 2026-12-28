import "./solo.css";
import { Headphones, Volume2, VolumeX, X } from "lucide-react";
import type { Project } from "@/lib/types";
import { openAll, soloTracks, soundNames, useMaster } from "./solo";

/** 轨道头上方的角落：声音总开关，正在「只听」哪几条 */
export function SoundCorner({ project }: { project: Project }) {
  const off = useMaster((s) => s.off), solo = soloTracks(project), names = soundNames(project, solo);
  return (
    <div className={`tl-sound${off ? " off" : ""}`} role="group" aria-label="声音">
      <button type="button" className="tl-master" aria-pressed={off} aria-label={off ? "打开全部声音" : "关闭全部声音"} onClick={() => useMaster.setState({ off: !off })}
        title={off ? "声音已关。点一下打开，每条轨道自己的静音不变" : "关闭全部声音。只影响预览，不影响导出"}>
        {off ? <VolumeX /> : <Volume2 />}{off ? "声音已关" : !solo.length && "声音"}
      </button>
      {solo.length > 0 && (
        <button type="button" className="tl-solo" onClick={() => void openAll()} aria-label={`正在只听 ${names}，全部打开`} title={`正在只听 ${names}，其他轨道没有声音，导出也一样。点一下全部打开`}>
          {off ? <><Headphones /><span>{names}</span><X /></> : <><span>只听 {names}</span><b>全部打开</b></>}
        </button>
      )}
    </div>
  );
}
