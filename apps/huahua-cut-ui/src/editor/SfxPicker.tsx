import { Loader2, Pause, Play, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, musicUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import { SfxPickerEdit, initialRange, type Entry } from "./SfxPickerEdit";
import { analyse, SECOND, type Sound, type RangeUs } from "./SfxPickerWave";
import { readWindow } from "./SfxPickerWindow";
import "./SfxPicker.css";

type Loaded = { item: Entry; sound: Sound };
const MAX_BYTES = 32 * 1024 * 1024;

export function SfxPicker() {
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<Entry[]>([]);
  const [total, setTotal] = useState(0);
  const [cachedOnly, setCachedOnly] = useState(false);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [offline, setOffline] = useState("");
  const [selected, setSelected] = useState<Loaded>();
  const [stream, setStream] = useState<Entry>();
  const player = useRef<HTMLAudioElement>(null);
  const [windowStart, setWindowStart] = useState(0);
  const [reading, setReading] = useState("");
  const [error, setError] = useState("");
  const [playing, setPlaying] = useState(false);
  const cache = useRef(new Map<string, Loaded>());
  const sequence = useRef(0);
  const request = useRef<AbortController | null>(null);
  const audio = useRef<AudioContext | null>(null);
  const active = useRef<AudioBufferSourceNode | null>(null);
  const panel = useRef<HTMLDivElement>(null);
  const timelinePlaying = useCut(s => s.playing);

  function stop() {
    player.current?.pause();
    if (active.current) {
      active.current.onended = null;
      active.current.stop();
      active.current.disconnect();
      active.current = null;
    }
    setPlaying(false);
  }
  function cancel() {
    request.current?.abort();
    stop();
    setStream(undefined);
    setReading("");
    setError("");
  }
  useEffect(() => () => {
    request.current?.abort();
    active.current?.stop();
    void audio.current?.close();
    audio.current = null;
  }, []);
  useEffect(() => { if (timelinePlaying) cancel(); }, [timelinePlaying]);

  async function search(text: string, pg = 1) {
    const seq = ++sequence.current;
    setLoading(true);
    try {
      const result = await api.music(text.trim(), "音效", pg);
      if (seq !== sequence.current) return;
      if (result.meta?.error || result.meta?.loadedFrom === "" && !result.total) throw new Error("索引未就绪");
      setItems(old => pg === 1 ? result.items || [] : old.concat(result.items || []));
      setOffline("");
      setCachedOnly(false);
      setTotal(result.total);
      setPage(pg);
    } catch {
      if (seq !== sequence.current) return;
      setOffline("音效索引不可用，请检查工具箱连接。");
      if (pg === 1) {
        const local = [...cache.current.values()].map(v => v.item);
        setCachedOnly(true);
        setItems(local);
        setTotal(local.length);
      }
    } finally {
      if (seq === sequence.current) setLoading(false);
    }
  }
  useEffect(() => {
    const timer = window.setTimeout(() => search(query), query ? 250 : 0);
    return () => { ++sequence.current; window.clearTimeout(timer); };
  }, [query]);

  function play(sound: Sound, range: RangeUs, volume = 1, fadeIn = 0, fadeOut = 0) {
    stop();
    const ctx = audio.current;
    if (!ctx) return;
    useCut.getState().setPlaying(false);
    const source = ctx.createBufferSource();
    source.buffer = sound.buffer;
    const gain = ctx.createGain();
    source.connect(gain).connect(ctx.destination);
    const start = ctx.currentTime;
    const duration = (range.outUs - range.inUs) / SECOND;
    gain.gain.setValueAtTime(fadeIn ? 0 : volume, start);
    if (fadeIn) gain.gain.linearRampToValueAtTime(volume, start + fadeIn / SECOND);
    if (fadeOut) {
      gain.gain.setValueAtTime(volume, start + duration - fadeOut / SECOND);
      gain.gain.linearRampToValueAtTime(0, start + duration);
    }
    active.current = source;
    source.onended = () => {
      if (active.current === source) {
        active.current = null;
        setPlaying(false);
      }
    };
    setPlaying(true);
    source.start(start, (range.inUs - sound.base) / SECOND, duration);
    void ctx.resume().catch(() => {
      if (active.current === source) { stop(); setError("音频设备不可用，请重新试听。"); }
    });
  }

  async function choose(item: Entry, preview: boolean, second?: number) {
    const same = item.id === selected?.item.id;
    const pause = preview && ((same && playing) || reading === item.id);
    cancel();
    if (pause) return;
    if (!same || second != null) setSelected(undefined);
    const controller = new AbortController();
    request.current = controller;
    const { signal } = controller;
    setReading(item.id);
    try {
      const ctx = audio.current ??= new AudioContext();
      await ctx.resume();
      if (signal.aborted) return;
      let sound = second == null ? cache.current.get(item.id)?.sound : undefined;
      if (!sound) {
        const url = musicUrl(item.id);
        if (second == null && item.durationSec <= 180) {
          const res = await fetch(url, { signal });
          if (!res.ok) throw new Error();
          if (Number(res.headers.get("Content-Length")) > MAX_BYTES) await res.body?.cancel();
          else {
            const data = await res.arrayBuffer();
            if (signal.aborted) return;
            if (data.byteLength <= MAX_BYTES) {
              const buffer = await ctx.decodeAudioData(data);
              if (signal.aborted) return;
              sound = analyse(buffer);
            }
          }
        }
        if (!sound) {
          const part = await readWindow(url, second ?? (item.syncUs || 0) / SECOND, signal, ctx);
          if (signal.aborted) return;
          sound = analyse(part.buffer, part.start, part.total);
        }
        const bytes = (s: Sound) => s.buffer.length * s.buffer.numberOfChannels * 4;
        let used = bytes(sound);
        for (const value of cache.current.values()) used += bytes(value.sound);
        for (const [id, value] of cache.current) {
          if (used <= 2 * MAX_BYTES && cache.current.size < 20) break;
          used -= bytes(value.sound);
          cache.current.delete(id);
        }
      }
      setWindowStart(sound.base / SECOND);
      const loaded = { item, sound };
      cache.current.set(item.id, loaded);
      setSelected(loaded);
      if (preview) play(sound, initialRange(item, sound));
      if (!preview) requestAnimationFrame(() => {
        if (!signal.aborted) panel.current?.querySelector<HTMLElement>(".sfx-edit")?.focus();
      });
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof RangeError) setStream(item);
      setError(e instanceof RangeError ? "长音频仅支持可分段读取的 PCM WAV 精剪，可使用下方播放器试听。" : "音频无法读取或解码，请检查共享盘连接和文件格式。");
    } finally {
      if (!signal.aborted) setReading("");
    }
  }

  function update(item: Entry) {
    const cached = cache.current.get(item.id);
    if (cached) cache.current.set(item.id, { ...cached, item });
    setSelected(old => old?.item.id === item.id ? { ...old, item } : old);
    setItems(old => old.map(v => v.id === item.id ? item : v));
  }

  return <div ref={panel} className="sfx-picker">
    <div className="srch music-search">
      <Search size={13} />
      <input placeholder="搜音效，如 木门 重关 /金属" aria-label="搜索音效" value={query}
        onKeyDown={e => e.stopPropagation()} onChange={e => {
          ++sequence.current;
          cancel();
          setSelected(undefined);
          setItems([]);
          setTotal(0);
          setOffline("");
          setLoading(true);
          setQuery(e.target.value);
        }} />
      {loading && <Loader2 size={13} className="spin" />}
    </div>
    {offline && <div role="status">{offline}{items.length > 0 && (cachedOnly ? "显示本次缓存。" : "保留已加载结果。")}
      <button className="btn" onClick={() => search(query)}>重试</button></div>}
    {!offline && !loading && !items.length && <p>{query ? "没有匹配的音效，试试减少关键词。" : "音效库为空，请在工具箱同步音效。"}</p>}
    <div className="music-list" onKeyDown={e => e.stopPropagation()}>
      {items.map(item => {
        const on = selected?.item.id === item.id;
        const pending = reading === item.id;
        return <div className={`music-row ${on ? "on" : ""}`} key={item.id}>
          <button className="btn ghost icon" title={(on && playing) || pending ? "停止" : "试听音效"} onClick={() => choose(item, true)}>
            {pending ? <Loader2 className="spin" /> : on && playing ? <Pause /> : <Play />}
          </button>
          <button className="nm" title={item.name} onClick={() => choose(item, false)}>
            <b>{item.name}</b>
            <span>{["工具箱", item.category, item.durationSec > 0 ? item.durationSec.toFixed(2) + " 秒" : "时长未知", ...(item.tags || [])].filter(Boolean).join(" · ")}</span>
          </button>
          <button className="btn" onClick={() => choose(item, false)}>选段</button>
        </div>;
      })}
      {items.length < total && <button className="btn" disabled={loading} onClick={() => search(query, page + 1)}>加载更多（{total - items.length}）</button>}
    </div>
    {error && <small role="alert">{error}</small>}
    {stream && <audio ref={player} controls style={{ width: "100%" }} src={musicUrl(stream.id)}
      onPlay={() => useCut.getState().setPlaying(false)}
      onError={() => setError("无法试听，请检查文件或共享盘连接。")} />}
    {!!selected?.sound.total && <div className="sfx-line" onKeyDown={e => e.stopPropagation()}>
      <label>从第几秒开始（共 {selected.sound.total.toFixed(1)} 秒）
        <input type="number" min={0} max={Math.ceil(selected.sound.total) - 1} value={windowStart}
          onChange={e => setWindowStart(+e.target.value)} />
      </label>
      <button className="btn" onClick={() => choose(selected.item, false, windowStart)}>读取 30 秒</button>
    </div>}
    {selected && <SfxPickerEdit key={selected.item.id} {...selected} playing={playing} stop={stop} update={update}
      play={(...args) => play(selected.sound, ...args)} />}
  </div>;
}
