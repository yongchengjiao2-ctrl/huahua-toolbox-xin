import { useRef, useState } from "react";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { Clip, MusicItem } from "@/lib/types";
import { SECOND, SfxPickerWave, clamp, placement, seconds, type RangeUs, type Sound } from "./SfxPickerWave";

export type Entry = MusicItem;
type SfxClip = Clip & { sfxMeta?: { eventId: string; syncUs: number } };
type Props = {
  item: Entry; sound: Sound; playing: boolean;
  play: (range: RangeUs, volume: number, fadeIn: number, fadeOut: number) => void;
  stop: () => void; update: (entry: Entry) => void;
};

export function initialRange(item: Entry, sound: Sound): RangeUs {
  return { inUs: sound.base, outUs: sound.length, syncUs: item.syncUs != null && item.syncUs >= sound.base && item.syncUs < sound.length ? item.syncUs : sound.base };
}

export function SfxPickerEdit({ item, sound, playing, play, stop, update }: Props) {
  const project = useCut(s => s.project);
  const selection = useCut(s => s.selection);
  const target = useCut(s => Math.round(s.playheadUs));
  const [range, setRange] = useState(() => initialRange(item, sound));
  const [volume, setVolume] = useState(100);
  const [fadeIn, setFadeIn] = useState(0);
  const [fadeOut, setFadeOut] = useState(0);
  const [busy, setBusy] = useState(false);
  const [tags, setTags] = useState((item.tags || []).join(" "));
  const [undo, setUndo] = useState<Entry>();
  const [error, setError] = useState("");
  const pending = useRef(false);
  const fps = project?.fps || 30;
  const track = selection.length === 1 ? project?.tracks.find(t => t.clips.some(c => c.id === selection[0])) : undefined;
  const old = track?.clips.find(c => c.id === selection[0]) as SfxClip | undefined;
  const offset = old?.sfxMeta ? old.sfxMeta.syncUs - old.inUs : -1;
  const anchor = old ? old.startUs + offset : 0;
  const canReplace = old?.sfxMeta && track?.audioRole === "sfx" &&
    !track?.locked && !track?.main && old.speed === 1 && !old.ramp && !old.reversed && offset >= 0 && offset < old.durationUs;
  const current = range.inUs >= sound.base && placement(range, target, sound.length);
  const fadeInUs = Math.round(fadeIn * 1000);
  const fadeOutUs = Math.round(fadeOut * 1000);
  const validMix = fadeInUs + fadeOutUs <= range.outUs - range.inUs;
  const toast = useCut.getState().toast;

  function change(next: RangeUs) {
    stop();
    setError("");
    setRange(next);
  }
  function nudge(direction: number) {
    const frame = Math.round(range.syncUs * fps / SECOND) + direction;
    change({ ...range, syncUs: clamp(Math.round(frame * SECOND / fps), range.inUs, range.outUs - 1) });
  }
  function preview() {
    if (playing) stop();
    else if (current && validMix) play(range, volume / 100, fadeInUs, fadeOutUs);
  }
  async function run(action: () => Promise<void>) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    try { await action(); }
    catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setError(msg);
      toast(msg, "err");
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  function place(replace = false) {
    if (!project || (replace && !canReplace)) return;
    const p = project;
    const clip = replace ? old : undefined;
    const targetUs = clip ? anchor : target;
    const mix = {
      volume: clip ? clip.volume : volume / 100,
      fadeInUs: clip ? clip.fadeInUs || 0 : fadeInUs,
      fadeOutUs: clip ? clip.fadeOutUs || 0 : fadeOutUs,
    };
    void run(async () => {
      stop();
      const selected = placement(range, targetUs, sound.length);
      if (range.inUs < sound.base || !selected || mix.fadeInUs + mix.fadeOutUs > selected.durationUs) {
        throw new Error("请检查选区、同步点和淡化时长，片头越界会自动裁短。");
      }
      const timeline = JSON.stringify(p.tracks);
      const media = await api.musicImport(p.id, item.id);
      const fresh = await api.project(p.id);
      const state = useCut.getState();
      if (state.view !== "editor" || state.project?.id !== p.id) return;
      if (state.project.rev > fresh.project.rev || JSON.stringify(state.project.tracks) !== timeline) throw new Error("工程版本已变化，请重新定位。");
      useCut.setState({ project: fresh.project, history: fresh.history });
      if (fresh.project.fps !== p.fps || JSON.stringify(fresh.project.tracks) !== timeline ||
          (clip && (state.selection.length !== 1 || state.selection[0] !== clip.id))) {
        throw new Error("时间线或所选片段已变化，请重新定位后再放入。");
      }
      if (media.durationUs < range.outUs - SECOND / fps) throw new Error("导入素材比试听文件短，请重新读取音效。");
      const bounds = placement({ ...range, outUs: Math.min(range.outUs, media.durationUs) }, targetUs, media.durationUs);
      if (!bounds || bounds.durationUs < mix.fadeInUs + mix.fadeOutUs) throw new Error("导入素材长度不足，请调整选区或淡化。");
      const args = {
        ...bounds, ...mix, mediaId: media.id, source: item.source, libraryId: item.id,
        eventId: clip?.sfxMeta?.eventId || crypto.randomUUID(), replaceClipId: clip?.id,
      };
      const label = clip ? "替换音效" : "对齐播放头放入音效";
      const reply = await api.sfxOps(p.id, [{ type: "place_sfx", args }], label, fresh.project.rev);
      const latest = useCut.getState();
      if (latest.project?.id !== p.id || latest.project.rev > reply.project.rev) return;
      useCut.setState({ project: reply.project, history: reply.history });
      const ids = reply.results?.[0]?.clipIds;
      if (ids?.length && latest.selection === state.selection) latest.select(ids);
      toast(`已${label} · ${seconds(targetUs)} 秒`, "ok");
    });
  }

  function save(previous?: Entry) {
    void run(async () => {
      const next = previous || { ...item, tags: [...new Set(tags.split(/[，,、\s]+/).filter(Boolean))], syncUs: range.syncUs };
      await api.sfxTags(item.id, next.tags || [], next.syncUs ?? 0);
      setUndo(previous ? undefined : item);
      update(next);
      setTags((next.tags || []).join(" "));
      if (previous) change(initialRange(next, sound));
      toast(previous ? "已撤销标签和同步点修改" : "已保存标签和同步点", "ok");
    });
  }

  return <section className="sfx-edit" tabIndex={0} onKeyDown={e => {
    e.stopPropagation();
    if (e.target instanceof HTMLInputElement || e.altKey || e.ctrlKey || e.metaKey || e.nativeEvent.isComposing) return;
    if (e.target instanceof HTMLButtonElement && e.key === "Enter") return;
    if (![" ", "Enter", "ArrowLeft", "ArrowRight"].includes(e.key)) return;
    e.preventDefault();
    if (e.key.startsWith("Arrow")) nudge(e.key === "ArrowLeft" ? -1 : 1);
    else if (!e.repeat && !busy) e.key === " " ? preview() : place();
  }}>
    <div className="sfx-line"><strong>{item.name}</strong><span>{sound.total ? seconds(sound.base) + ' – ' : ''}{seconds(sound.length)} 秒</span></div>
    <SfxPickerWave sound={sound} range={range} change={change} />
    <small>拖动框选 · 单击定同步点 · ← → 移一帧 · 空格试听</small>
    <div className="sfx-line">
      {(["inUs", "syncUs", "outUs"] as const).map((key, i) =>
        <label key={key}>{["入点", "同步", "出点"][i]} (秒)
          <input type="number" min={sound.base / SECOND} max={sound.length / SECOND} step="0.001" value={range[key] / SECOND}
            onChange={e => change({ ...range, [key]: Math.round(Number(e.target.value) * SECOND) })} />
        </label>)}
    </div>
    <div className="sfx-line">
      <button className="btn" onClick={() => change({ ...range, inUs: sound.base, outUs: sound.length })}>全选</button>
      <button className="btn" onClick={() => {
        const at = sound.transient(range.inUs, range.outUs);
        if (at == null) setError("选区内未检测到明显瞬态。");
        else change({ ...range, syncUs: at });
      }}>吸附瞬态</button>
      <button className="btn" onClick={() => nudge(-1)}>−1帧</button>
      <button className="btn" onClick={() => nudge(1)}>+1帧</button>
    </div>
    <details><summary>音量 {volume}% · 淡入 {fadeIn} / 淡出 {fadeOut} ms</summary>
      <div className="sfx-line">
        <label>音量 %<input type="number" value={volume} min={0} max={100} onChange={e => setVolume(clamp(+e.target.value, 0, 100))} /></label>
        <label>淡入 ms<input type="number" value={fadeIn} min={0} onChange={e => setFadeIn(Math.max(0, +e.target.value))} /></label>
        <label>淡出 ms<input type="number" value={fadeOut} min={0} onChange={e => setFadeOut(Math.max(0, +e.target.value))} /></label>
      </div>
    </details>
    <small>{current ? `目标 ${seconds(target)} s · 起播 ${seconds(target - current.syncUs + current.inUs)} s${current.inUs > range.inUs ? "（已裁去片头越界部分）" : ""}` : "请将同步点设在入点与出点之间，不含出点。"}</small>
    {!validMix && <small>淡入、淡出总时长超过选区。</small>}
    <div className="sfx-line">
      <button className="btn" disabled={!current || !validMix} onClick={preview}>{playing ? "停止" : "试听选段"}</button>
      <button className="btn plan-apply" disabled={busy || !project || !current || !validMix} onClick={() => place()}>对齐播放头 ↵</button>
    </div>
    {old?.sfxMeta && <button className="btn" disabled={busy || !canReplace || !current} onClick={() => place(true)}>
      {canReplace ? `替换选中音效 · 保留 ${seconds(anchor)} s 卡点和混音` : "原轨已锁定或同步点失效，无法替换"}
    </button>}
    <details><summary>编辑标签与默认同步点</summary>
      <input aria-label="音效标签" placeholder="标签用空格或逗号分隔" value={tags} onChange={e => setTags(e.target.value)} />
      <div className="sfx-line">
        <button className="btn" disabled={busy || !current} onClick={() => save()}>保存标签与同步点</button>
        {undo && <button className="btn" disabled={busy} onClick={() => save(undo)}>撤销修改</button>}
      </div>
    </details>
    {error && <small role="alert">{error}</small>}
  </section>;
}
