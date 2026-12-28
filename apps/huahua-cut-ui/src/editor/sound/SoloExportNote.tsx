import "./solo.css";
import { Headphones } from "lucide-react";
import { useCut } from "@/lib/store";
import { openAll, soloTracks, soundNames } from "./solo";

/** 导出弹窗里的提醒：「只听」会影响导出。导出的是整条时间线，所以看最外层 */
export function SoloExportNote() {
  const whole = useCut((s) => s.whole ?? s.project), on = soloTracks(whole);
  if (!whole || !on.length) return null;
  const open = async () => {
    useCut.getState().leave(0); // 在复合片段里面时，改的得是外面的轨道
    await openAll();
  };
  return (
    <div className="ex-solo" role="status">
      <Headphones />
      <span>现在只听 {soundNames(whole, on)}，其他轨道不会导出声音</span>
      <button type="button" className="btn" title="取消所有「只听」，可撤销" onClick={() => void open()}>全部打开</button>
    </div>
  );
}
