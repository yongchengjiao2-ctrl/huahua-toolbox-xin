import { useEffect, useId, useRef, useState } from "react";
import { CircleHelp, Play, Square } from "lucide-react";
import { musicUrl } from "@/lib/api";
import type { LocalAudioItem } from "@/lib/localEdit";

const examples = ["为我增加一个背景音乐", "为我增加 5 条音效 从本地音效库中", "为我智能分割镜头", "为我增加一个花花工具箱字幕"];

export function LocalExamples({ fill }: { fill: (text: string) => void }) {
  const id = useId();
  return <>
    <button className="btn ghost icon" type="button" aria-label="本机指令示例" title="本机指令示例" popoverTarget={id}>
      <CircleHelp />
    </button>
    <div id={id} popover="auto" className="local-examples" onKeyDown={e=>e.stopPropagation()} aria-label="本机指令示例">
      <strong>本机免费 · 点击填入</strong>
      <p>指定本地库时只用库中素材，其他请求可用内置声音。一次一项，预览后手动应用。</p>
      {examples.map(text => <button key={text} type="button" onClick={e=>{
        e.currentTarget.parentElement?.hidePopover();
        fill(text);
      }}>{text}</button>)}
    </div>
  </>;
}

const seconds = (us:number) => String(us / 1_000_000);

// A single preview across all rounds. Never fetch audio before a user click.
let stopCurrent: (() => void) | undefined;

export function AudioCandidates({items}:{items:LocalAudioItem[]}) {
  const [playing, setPlaying] = useState<number>();
  const [failed, setFailed] = useState<number>();
  const stop = useRef<(()=>void) | undefined>(undefined);
  useEffect(()=>()=>stop.current?.(),[]);
  function listen(index:number, id:string) {
    stopCurrent?.();
    if (playing===index) return;
    setFailed(undefined);
    const audio = new Audio();
    const clear = () => {
      if (stop.current !== clear) return;
      stop.current = stopCurrent = undefined;
      audio.onended = audio.onerror = null;
      audio.pause();
      audio.removeAttribute("src");
      audio.load();
      setPlaying(undefined);
    };
    const fail = () => {
      if (stop.current !== clear) return;
      clear();
      setFailed(index);
    };
    stop.current = stopCurrent = clear;
    audio.onended = clear;
    audio.onerror = fail;
    audio.src = musicUrl(id);
    setPlaying(index);
    audio.play().catch(fail);
  }
  return <ul className="audio-candidates" aria-label="本机声音预览">
    {items.map(({name, atUs, durationUs, libraryId}, i)=>{
      const active = playing===i;
      const action = active?"停止试听":"试听";
      return <li key={i}>
        <div><b>{i+1}. {name}</b>
          <small>{libraryId?"本地库":"内置"} · {seconds(atUs)} – {seconds(atUs+durationUs)} 秒</small>
          {failed===i&&<small role="alert">试听失败，请检查库中音频是否可用</small>}
        </div>
        {libraryId && <button type="button" className="btn ghost icon" title={action+"库中原音"}
          aria-label={action+" "+name} onClick={()=>listen(i,libraryId)}>
          {active?<Square size={14}/>:<Play size={14}/>}
        </button>}
      </li>;
    })}
  </ul>;
}
