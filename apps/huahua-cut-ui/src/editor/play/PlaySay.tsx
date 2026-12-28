import { create } from "zustand";
import type { Project } from "@/lib/types";
import { badSay, preparing, useSources } from "./source";
import "./play.css";

const useSay = create<{ wait: boolean; bad: string }>(() => ({ wait: false, bad: "" }));
/** 播放循环每帧调用，变了才更新界面 */
export function sayPlaying(wait: boolean, bad: string) {
  const s = useSay.getState();
  if (s.wait !== wait || s.bad !== bad) useSay.setState({ wait, bad });
}

/** 画面上方的一句话：在等什么，或哪个素材放不了、怎么办 */
export function PlaySay({ project, also }: { project: Project; also: string }) {
  const { wait, bad } = useSay();
  useSources();
  const text = bad ? badSay(project, bad) : wait ? "正在准备画面…" : also;
  return text ? <div className={`rev-say pv-say${bad ? " bad" : ""}`} role="status">{text}</div> : null;
}

/** 播放条上的小字：后台在做预览文件 */
export function Preparing() {
  const v = preparing(useSources());
  if (v === undefined) return null;
  return <span className="pv-work" role="status" title="有的素材太大、格式特殊或在网络盘上，直接播会卡。正在后台做一份预览用的小文件，先做播放头附近的，做好一份换上一份，导出仍用原片。播放时会让出电脑性能，停下来做得更快">正在准备流畅预览 {v.done}/{v.total}</span>;
}
