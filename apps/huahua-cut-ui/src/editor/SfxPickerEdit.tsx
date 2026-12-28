import { ChevronDown, Pause, Play, Plus, Replace } from "lucide-react";
import { useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { MusicItem } from "@/lib/types";
import { KIND_NAMES, kindColor } from "./design/kinds";
import { kindOf } from "./design/library";
import { putSound, replaceable, type SfxClip } from "./design/place";
import { stampOf } from "./design/range";
import { SECOND, SfxPickerWave, clamp, loudest, placement, seconds, type RangeUs, type Sound } from "./SfxPickerWave";

export type Entry = MusicItem;
type Props = {
  item: Entry; sound: Sound; playing: boolean; bindWave: (el: HTMLElement | null) => void; /** 底部按钮放在哪 */ foot: HTMLElement | null;
  play: (range: RangeUs, volume: number, fadeIn: number, fadeOut: number) => void;
  stop: () => void; update: (entry: Entry) => void; onRange: (r: RangeUs) => void;
};

/** 存过对齐点的用存过的；音乐从头对齐；其余落在最响的起音处 */
export function initialRange(item: Entry, sound: Sound): RangeUs {
  const saved = item.syncUs && item.syncUs > sound.base && item.syncUs < sound.length ? item.syncUs : undefined;
  return { inUs: sound.base, outUs: sound.length, syncUs: saved ?? (kindOf(item) === "music" ? sound.base : loudest(sound, sound.base, sound.length)) };
}

export function SfxPickerEdit({ item, sound, playing, play, stop, update, bindWave, foot, onRange }: Props) {
  const project = useCut(s => s.project), selection = useCut(s => s.selection), target = useCut(s => Math.round(s.playheadUs));
  const [range, setRange] = useState(() => initialRange(item, sound)), pinned = useRef(!!item.syncUs);
  const [volume, setVolume] = useState(100), [fadeIn, setFadeIn] = useState(0), [fadeOut, setFadeOut] = useState(0);
  const [busy, setBusy] = useState(false), [tags, setTags] = useState((item.tags || []).join(" ")), [undo, setUndo] = useState<Entry>(), [error, setError] = useState("");
  const pending = useRef(false), kind = kindOf(item), frameUs = SECOND / (project?.fps || 30);
  const track = selection.length === 1 ? project?.tracks.find(t => t.clips.some(c => c.id === selection[0])) : undefined;
  const old = track?.clips.find(c => c.id === selection[0]) as SfxClip | undefined, swap = kind === "music" ? undefined : replaceable(track, old);
  const at = placement(range, target, sound.length), fadeInUs = Math.round(fadeIn * 1000), fadeOutUs = Math.round(fadeOut * 1000);
  const tooFaded = fadeInUs + fadeOutUs > range.outUs - range.inUs, toast = useCut.getState().toast;

  function change(next: RangeUs, pin: boolean) {
    stop();
    setError("");
    if (pin) pinned.current = true;
    // 换了选区：对齐点还在里面、又是自己定的就不动，否则重新找最响的起音
    const inside = next.syncUs >= next.inUs && next.syncUs < next.outUs;
    const r = pin || (pinned.current && inside) ? next : { ...next, syncUs: kind === "music" ? next.inUs : loudest(sound, next.inUs, next.outUs) };
    if (!inside) pinned.current = false;
    setRange(r);
    onRange(r);
  }
  function preview() { if (playing) stop(); else if (!tooFaded) play(range, volume / 100, fadeInUs, fadeOutUs); }
  async function run(action: () => Promise<void>) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    try { await action(); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { pending.current = false; setBusy(false); }
  }
  const place = (replace = false) => void run(async () => {
    stop();
    await putSound({ item, range, volume: volume / 100, fadeInUs, fadeOutUs }, replace ? swap!.atUs : target, replace ? { replace: old } : {});
    toast(replace ? "已替换音效，对齐点没动" : `已放到 ${stampOf(target)}`, "ok");
  });
  const save = (previous?: Entry) => void run(async () => {
    const next = previous || { ...item, tags: [...new Set(tags.split(/[，,、\s]+/).filter(Boolean))], syncUs: range.syncUs };
    await api.sfxTags(item.id, next.tags || [], next.syncUs ?? 0);
    setUndo(previous ? undefined : item);
    update(next);
    setTags((next.tags || []).join(" "));
    if (previous) { setRange(initialRange(next, sound)); onRange(initialRange(next, sound)); }
    toast(previous ? "已撤销标签和对齐点修改" : "已保存标签和对齐点", "ok");
  });
  const num = (name: string, value: number, set: (v: number) => void, max?: number) =>
    <label>{name}<input type="number" min={0} max={max} value={value} onChange={e => set(clamp(+e.target.value, 0, max ?? 60_000))} /></label>;

  return <section className="sfx-edit" style={{ "--c": kindColor(kind) } as React.CSSProperties} aria-label={`选取 ${item.name}`} onKeyDown={e => {
    e.stopPropagation();
    if (e.target instanceof HTMLInputElement || (e.target as HTMLElement).closest("button, summary") || e.altKey || e.ctrlKey || e.metaKey || e.nativeEvent.isComposing || e.repeat) return;
    if (e.key === " ") { e.preventDefault(); preview(); }
    if (e.key === "Enter" && !busy) { e.preventDefault(); place(); }
  }}>
    <div className="snd-hd"><b title={item.name}>{item.name}</b><span className="num">已选 {((range.outUs - range.inUs) / SECOND).toFixed(2)} 秒</span></div>
    <SfxPickerWave sound={sound} range={range} change={change} frameUs={frameUs} bind={bindWave} />
    <div className="snd-row">
      <button type="button" className="snd-b" disabled={tooFaded} onClick={preview}>{playing ? <Pause /> : <Play />}{playing ? "停止" : "试听选中"}</button>
      {swap && <button type="button" className="snd-b" aria-label="替换选中音效" disabled={busy || !swap.ok} title={swap.ok ? `对齐点留在 ${stampOf(swap.atUs)}，音量和淡入淡出不变` : "这段音效已锁定、变速或裁掉了对齐点，不能替换"} onClick={() => place(true)}><Replace /><span>替换<span className="long">选中音效</span></span></button>}
      {!swap && <span className="snd-note end">也可以直接拖到轨道</span>}
    </div>
    <details className="sfx-more"><summary><span className="long">音量、淡入淡出、标签</span><span className="brief">更多</span><ChevronDown /></summary>
      <div className="sfx-line">{num("音量 %", volume, setVolume, 100)}{num("淡入 毫秒", fadeIn, setFadeIn)}{num("淡出 毫秒", fadeOut, setFadeOut)}</div>
      <div className="sfx-line">{([["inUs", "开头 秒"], ["syncUs", "对齐点 秒"], ["outUs", "结尾 秒"]] as const).map(([k, name]) =>
        <label key={k}>{name}<input type="number" step="0.001" min={sound.base / SECOND} max={sound.length / SECOND} value={+seconds(range[k])} onChange={e => {
          const v = clamp(Math.round(+e.target.value * SECOND), sound.base, sound.length), r = { ...range, [k]: v };
          if (r.outUs - r.inUs >= 1000 && (k !== "syncUs" || (v >= r.inUs && v < r.outUs))) change(r, k === "syncUs");
        }} /></label>)}</div>
      <div className="snd-row wrap">
        <button type="button" className="snd-b" onClick={() => change({ ...range, inUs: sound.base, outUs: sound.length }, false)}>选整条</button>
        <button type="button" className="snd-b" onClick={() => { const t = sound.transient(range.inUs, range.outUs); if (t == null) setError("这一段里听不出明显的起音"); else change({ ...range, syncUs: t }, true); }}>对齐到最响处</button>
      </div>
      <label className="wide">标签<input aria-label="音效标签" placeholder="用空格或逗号分隔，搜索时能找到" value={tags} onChange={e => setTags(e.target.value)} /></label>
      <div className="snd-row wrap"><button type="button" className="snd-b" disabled={busy} onClick={() => save()}>保存标签和对齐点</button>{undo && <button type="button" className="snd-b g" disabled={busy} onClick={() => save(undo)}>撤销保存</button>}</div>
    </details>
    {(error || tooFaded) && <p className="snd-warn" role="alert">{error || `${KIND_NAMES[kind]}的淡入淡出比选区还长，请调短`}</p>}
    {foot && createPortal(<button type="button" className="snd-go" disabled={busy || !project || !at || tooFaded} onClick={() => place()}>{busy ? <i className="snd-spin" /> : <Plus />}放到播放头 <span className="num">{stampOf(target)}</span></button>, foot)}
  </section>;
}
