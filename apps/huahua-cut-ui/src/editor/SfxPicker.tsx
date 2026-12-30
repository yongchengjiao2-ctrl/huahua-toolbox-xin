import { ArrowLeft, ChevronDown, FolderOpen, FolderX, ListMusic, Pause, Play, RefreshCw, Search, Tags, Wand, X } from "lucide-react";
import { memo, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Popover } from "@hh/ui";
import { api, musicUrl, type SoundFolder } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import { MenuKeys } from "./ContextMenu";
import { KIND_NAMES, kindColor, KINDS, type Kind } from "./design/kinds";
import { forgetLists, kindOf, useListing, useMini } from "./design/library";
import { dragging, SOUND_DRAG } from "./design/place";
import { Bars } from "./design/Wave";
import { SfxPickerEdit, initialRange, type Entry } from "./SfxPickerEdit";
import { analyse, SECOND, type RangeUs, type Sound } from "./SfxPickerWave";
import { readWindow } from "./SfxPickerWindow";
import { SfxStudio } from "./SfxStudio";
import { ToolboxSounds } from "./ToolboxSounds";
import "./SfxPicker.css";

type Loaded = { item: Entry; sound: Sound };
const MAX_BYTES = 32 * 1024 * 1024, ROW = 49;
const mmss = (s: number) => `${Math.floor(Math.round(s) / 60)}:${String(Math.round(s) % 60).padStart(2, "0")}`;

const Row = memo(function Row({ item, on, busy, playing, top, onPick, onDrag }: { item: Entry; on: boolean; busy: boolean; playing: boolean; top: number; onPick: (it: Entry) => void; onDrag: (it: Entry, seconds: number, e: React.DragEvent) => void }) {
  const mini = useMini(item.id), kind = kindOf(item), long = item.durationSec || mini?.seconds || 0, where = item.category && item.category !== KIND_NAMES[kind] && item.category !== item.kind ? item.category : "";
  return (
    <button type="button" role="option" aria-selected={on} className={on ? "sfx-li on" : "sfx-li"} data-sound={item.id} style={{ top, "--c": kindColor(kind) } as React.CSSProperties} draggable
      title={`${item.name}\n${[KIND_NAMES[kind], where, ...(item.tags || [])].filter(Boolean).join(" · ")}\n点一下试听，按住可以拖到轨道`} onClick={() => onPick(item)} onDragStart={(e) => onDrag(item, long, e)} onDragEnd={() => { dragging.now = undefined; }}>
      <span className="p">{busy ? <i className="snd-spin" /> : playing ? <Pause /> : <Play />}</span>
      <span className="nm"><b>{item.name}</b><small>{KIND_NAMES[kind]}{where && ` · ${where}`}</small></span>
      <Bars peaks={mini?.peaks} n={60} className={mini === null ? "none" : ""} />
      <time>{long ? mmss(long) : "–:––"}</time>
    </button>
  );
});

/** 本机音效库：搜索、类别、试听、框选、放到时间线 */
export function SfxPicker({ foot }: { foot: HTMLElement | null }) {
  const [query, setQuery] = useState(""), [chip, setChip] = useState<Kind | "">("");
  const [folder, setFolder] = useState<SoundFolder>(), [scanning, setScanning] = useState(false), [revision, refresh] = useState(0);
  const [page, setPage] = useState<"" | "plan" | "tags" | "woosh" | "collections">("");
  const list = useListing(query, revision);
  const [selected, setSelected] = useState<Loaded>(), [stream, setStream] = useState<Entry>();
  const [reading, setReading] = useState(""), [error, setError] = useState(""), [playing, setPlaying] = useState(false), [windowStart, setWindowStart] = useState(0);
  const cache = useRef(new Map<string, Loaded>()), request = useRef<AbortController | null>(null), audio = useRef<AudioContext | null>(null), active = useRef<AudioBufferSourceNode | null>(null);
  const range = useRef<RangeUs>(undefined), wave = useRef<HTMLElement | null>(null), raf = useRef(0);
  const timelinePlaying = useCut(s => s.playing), inside = useCut(s => s.inside.length > 0);

  useEffect(() => {
    let live = true;
    api.soundFolder().then(f => live && setFolder(f), e => live && setError(e.message));
    const reload = () => { forgetLists(); refresh(n => n + 1); void api.soundFolder().then(f => live && setFolder(f), () => undefined); };
    const home = () => { setPage(""); setChip(""); setQuery(""); reload(); };
    window.addEventListener("cut-library-home", home);
    window.addEventListener("cut-library-changed", reload);
    return () => { live = false; window.removeEventListener("cut-library-home", home); window.removeEventListener("cut-library-changed", reload); };
  }, []);
  async function bind(path?: string, role?: "sfx" | "rescan") {
    setScanning(true);
    setError("");
    try {
      const fx = role === "sfx";
      const next = role === "rescan" ? "" : path ?? await native.pickFolder(
        (fx ? folder?.sfxPath : folder?.path) || "", fx ? "选择专用音效目录（所有音频都按音效识别）" : "选择音乐音效库（支持共享盘）");
      if (role !== "rescan" && path === undefined && !next) return;
      const info = role === "rescan" ? await api.rescanSounds() : await api.soundFolder(next, false, role);
      cancel();
      cache.current.clear();
      setFolder(info);
      setChip("");
      setQuery("");
      forgetLists();
      setSelected(undefined);
      refresh(n => n + 1);
    } catch (e) { setError((e as Error).message); }
    finally { setScanning(false); }
  }

  function stop() {
    cancelAnimationFrame(raf.current);
    const line = wave.current?.querySelector<HTMLElement>(".ph");
    if (line) line.hidden = true;
    if (active.current) { active.current.onended = null; active.current.stop(); active.current.disconnect(); active.current = null; }
    setPlaying(false);
  }
  function cancel() { request.current?.abort(); stop(); setStream(undefined); setReading(""); setError(""); }
  useEffect(() => () => { request.current?.abort(); cancelAnimationFrame(raf.current); active.current?.stop(); active.current = null; void audio.current?.close(); audio.current = null; }, []);
  useEffect(() => { if (timelinePlaying) cancel(); }, [timelinePlaying]);

  function play(sound: Sound, r: RangeUs, volume = 1, fadeIn = 0, fadeOut = 0) {
    stop();
    const ctx = audio.current;
    if (!ctx) return;
    useCut.getState().setPlaying(false);
    const source = ctx.createBufferSource(), gain = ctx.createGain(), start = ctx.currentTime, long = (r.outUs - r.inUs) / SECOND;
    source.buffer = sound.buffer;
    source.connect(gain).connect(ctx.destination);
    gain.gain.setValueAtTime(fadeIn ? 0 : volume, start);
    if (fadeIn) gain.gain.linearRampToValueAtTime(volume, start + fadeIn / SECOND);
    if (fadeOut) { gain.gain.setValueAtTime(volume, start + long - fadeOut / SECOND); gain.gain.linearRampToValueAtTime(0, start + long); }
    active.current = source;
    source.onended = () => { if (active.current === source) stop(); };
    setPlaying(true);
    source.start(start, (r.inUs - sound.base) / SECOND, long);
    const follow = () => { // 波形上跟着走的细线
      const line = wave.current?.querySelector<HTMLElement>(".ph");
      if (line) { line.hidden = false; line.style.left = (100 * (r.inUs + (ctx.currentTime - start) * SECOND - sound.base)) / (sound.length - sound.base) + "%"; }
      raf.current = requestAnimationFrame(follow);
    };
    follow();
    void ctx.resume().catch(() => { if (active.current === source) { stop(); setError("音频设备不可用，请重新试听"); } });
  }

  async function choose(item: Entry, preview: boolean, second?: number) {
    const same = item.id === selected?.item.id, pause = preview && ((same && playing) || reading === item.id);
    cancel();
    if (pause) return;
    if (same && second == null) return play(selected!.sound, range.current || initialRange(item, selected!.sound));
    const controller = new AbortController(), { signal } = controller;
    request.current = controller;
    setReading(item.id);
    try {
      const ctx = audio.current ??= new AudioContext();
      void ctx.resume();
      let sound = second == null ? cache.current.get(item.id)?.sound : undefined;
      if (!sound) {
        const url = musicUrl(item.id);
        if (second == null && item.durationSec <= 180) {
          const res = await fetch(url, { signal });
          if (!res.ok) throw new Error();
          if (Number(res.headers.get("Content-Length")) > MAX_BYTES) await res.body?.cancel();
          else { const data = await res.arrayBuffer(); if (data.byteLength <= MAX_BYTES) sound = analyse(await ctx.decodeAudioData(data)); }
        }
        if (signal.aborted) return;
        if (!sound) {
          const part = await readWindow(url, second ?? (item.syncUs || 0) / SECOND, signal, ctx);
          sound = analyse(part.buffer, part.start, part.total);
        }
        if (signal.aborted) return;
        const bytes = (s: Sound) => s.buffer.length * s.buffer.numberOfChannels * 4;
        let used = bytes(sound);
        for (const v of cache.current.values()) used += bytes(v.sound);
        for (const [id, v] of cache.current) { if (used <= 2 * MAX_BYTES && cache.current.size < 20) break; used -= bytes(v.sound); cache.current.delete(id); }
      }
      setWindowStart(sound.base / SECOND);
      const loaded = { item, sound };
      cache.current.set(item.id, loaded);
      range.current = initialRange(item, sound);
      setSelected(loaded);
      if (preview) play(sound, range.current);
    } catch (e) {
      if (signal.aborted) return;
      setSelected(undefined);
      if (e instanceof RangeError) setStream(item);
      setError(e instanceof RangeError ? "这条太长，只能整条试听；转成 WAV 后可以分段框选" : "这条音频读不出来，请检查共享盘连接和文件格式");
    } finally { if (!signal.aborted) setReading(""); }
  }
  const chooseRef = useRef(choose);
  chooseRef.current = choose;
  const pick = useRef((it: Entry) => void chooseRef.current(it, true)).current;
  const selRef = useRef(selected);
  selRef.current = selected;
  const drag = useRef((item: Entry, long: number, e: React.DragEvent) => {
    const mine = selRef.current?.item.id === item.id ? range.current : undefined;
    dragging.now = { item, range: mine, durationUs: mine ? mine.outUs - mine.inUs : (long || 3) * SECOND };
    e.dataTransfer.setData(SOUND_DRAG, item.id);
    e.dataTransfer.effectAllowed = "copy";
    const tag = document.createElement("div");
    tag.className = "drag-badge";
    tag.textContent = item.name;
    document.body.appendChild(tag);
    e.dataTransfer.setDragImage(tag, -10, -6);
    setTimeout(() => tag.remove());
  }).current;

  function update(item: Entry) {
    const c = cache.current.get(item.id);
    if (c) cache.current.set(item.id, { ...c, item });
    setSelected(o => (o?.item.id === item.id ? { ...o, item } : o));
    list.patch(item);
  }

  // 只画看得见的几行，几千条也不卡
  const shown = chip ? list.items.filter(i => i.kind !== "待识别" && kindOf(i) === chip) : list.items;
  const box = useRef<HTMLDivElement>(null), [view, setView] = useState({ top: 0, h: 300 });
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setView(v => ({ ...v, h: el.clientHeight })));
    ro.observe(el);
    return () => ro.disconnect();
  }, [page, !!folder?.path, !!folder?.sfxPath, !!folder?.collections?.length, !!folder?.kept]);
  useEffect(() => { if (box.current) box.current.scrollTop = 0; }, [query, chip, revision]);
  useEffect(() => { // 选取卡片出来以后列表变矮，选中的那一行还要看得见
    const el = box.current, n = selected ? shown.findIndex(i => i.id === selected.item.id) : -1;
    if (!el || n < 0) return;
    if (n * ROW < el.scrollTop) el.scrollTop = n * ROW;
    else if ((n + 1) * ROW > el.scrollTop + view.h) el.scrollTop = (n + 1) * ROW - view.h;
  }, [selected?.item.id, view.h]); // eslint-disable-line react-hooks/exhaustive-deps
  const from = Math.max(0, Math.floor(view.top / ROW) - 4), to = Math.min(shown.length, Math.ceil((view.top + view.h) / ROW) + 4);
  const keys = (e: React.KeyboardEvent) => {
    const dir = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (e.key === " " || e.key === "Enter") return e.stopPropagation(); // 交给这一行自己，不触发播放时间线
    if (!dir || e.ctrlKey || e.altKey || e.metaKey) return;
    e.preventDefault();
    e.stopPropagation();
    const at = shown.findIndex(i => i.id === (document.activeElement as HTMLElement | null)?.dataset.sound), n = Math.max(0, Math.min(shown.length - 1, at + dir)), el = box.current!;
    if (n * ROW < el.scrollTop) el.scrollTop = n * ROW;
    else if ((n + 1) * ROW > el.scrollTop + el.clientHeight) el.scrollTop = (n + 1) * ROW - el.clientHeight;
    requestAnimationFrame(() => el.querySelector<HTMLElement>(`[data-sound="${CSS.escape(shown[n].id)}"]`)?.focus({ preventScroll: true }));
  };

  const [menu, setMenu] = useState<"" | "folder" | "tools">(""), folderRef = useRef<HTMLButtonElement>(null), toolsRef = useRef<HTMLButtonElement>(null), bound = !!(folder?.path || folder?.sfxPath || folder?.collections?.length);
  const go = (p: typeof page) => { cancel(); setPage(p); };
  if (page === "collections") return <ToolboxSounds folder={folder} back={() => go("")} onChange={info => {
    cache.current.clear();
    setFolder(info); setChip(""); setQuery(""); setSelected(undefined);
    window.dispatchEvent(new Event("cut-library-changed"));
  }} />;
  if (page) return (
    <div className="snd-body sfx-sub">
      <button type="button" className="sfx-back" onClick={() => go("")}><ArrowLeft />本机库</button>
      <div className="music-tab sound-sources">{inside ? <small>处理的是整条时间线，返回主时间线再用。</small> : <SfxStudio local page={page} library={null} />}</div>
    </div>
  );
  return (
    <div className="snd-body sfx-picker">
      <div className="sfx-top">
        <label className="sfx-find"><Search /><input aria-label="搜索音效" placeholder="搜 雨 / 脚步 / 撞击" value={query} onKeyDown={e => { e.stopPropagation(); if (e.key === "Escape") setQuery(""); }} onChange={e => setQuery(e.target.value)} />
          {(list.loading && (bound || !!folder?.kept)) ? <i className="snd-spin" /> : query && <button type="button" aria-label="清空搜索" onClick={() => setQuery("")}><X /></button>}</label>
        <button type="button" ref={folderRef} className="sfx-tool" title="更换文件夹、重新扫描、解绑" aria-haspopup="menu" aria-expanded={menu === "folder"} onClick={() => setMenu(menu === "folder" ? "" : "folder")}>{scanning ? <i className="snd-spin" /> : <FolderOpen />}文件夹<ChevronDown /></button>
        <button type="button" ref={toolsRef} className="sfx-tool" title="分段配乐、听音打标、本机 Woosh" aria-haspopup="menu" aria-expanded={menu === "tools"} onClick={() => setMenu(menu === "tools" ? "" : "tools")}><Wand />工具<ChevronDown /></button>
        <Popover open={menu === "folder"} onClose={() => setMenu("")} anchor={folderRef} placement="bottom-end" className="menu sfx-menu">
          <MenuKeys label="音效库文件夹" onPick={() => setMenu("")}>
          {folder?.path && <div className="where" title={folder.path}><b>音乐与混合素材</b><span>{folder.path}</span></div>}
          <button role="menuitem" disabled={scanning} onClick={() => void bind()}><FolderOpen /> {folder?.path ? "更换主文件夹" : "绑定主文件夹"}</button>
          {folder?.path && <button role="menuitem" disabled={scanning} onClick={() => void bind("")}><FolderX /> 解绑主文件夹</button>}
          {folder?.sfxPath && <div className="where" title={folder.sfxPath}><b>专用音效</b><span>{folder.sfxPath}</span></div>}
          <button role="menuitem" disabled={scanning} onClick={() => void bind(undefined, "sfx")}><FolderOpen /> {folder?.sfxPath ? "更换音效文件夹" : "绑定专用音效目录"}</button>
          {folder?.sfxPath && <button role="menuitem" disabled={scanning} onClick={() => void bind("", "sfx")}><FolderX /> 解绑专用音效目录</button>}
          <button role="menuitem" disabled={scanning} onClick={() => go("collections")}><ListMusic /> 工具箱音乐与音效</button>
          <button role="menuitem" disabled={scanning || !bound} onClick={() => void bind(undefined, "rescan")}><RefreshCw /> 重新扫描</button>
          </MenuKeys>
        </Popover>
        <Popover open={menu === "tools"} onClose={() => setMenu("")} anchor={toolsRef} placement="bottom-end" className="menu sfx-menu">
          <MenuKeys label="本机声音工具" onPick={() => setMenu("")}>
            <button role="menuitem" onClick={() => go("plan")}><ListMusic /> 分段配乐</button>
            <button role="menuitem" onClick={() => go("tags")}><Tags /> 听音打标</button>
            <Woosh onOpen={() => go("woosh")} />
          </MenuKeys>
        </Popover>
      </div>
      {folder && bound && <div className="sfx-inventory" role="status">
        <span>{scanning ? "正在扫描目录…" : `音乐 ${folder.music ?? 0} · 音效 ${folder.sfx ?? 0}${folder.unknown ? " · 待识别 " + folder.unknown : ""}`}</span>
        <button type="button" disabled={scanning} onClick={() => go("collections")}>{folder.collections?.length ? "管理工具箱库" : "接入工具箱库"}</button>
        <button type="button" disabled={scanning} onClick={() => void bind(undefined, "sfx")}>{folder.sfxPath ? "更换音效目录" : "添加音效目录"}</button>
      </div>}
      {folder?.indexWarning && <p className="snd-warn" role="alert">{folder.indexWarning}</p>}
      {folder?.warning && <p className="snd-warn" role="alert">{folder.warning}</p>}
      {folder && !bound && !folder.kept ? (
        <div className="snd-end"><FolderOpen /><b>绑定自己的音效库</b><span>选一个存着音效、音乐的文件夹，含子文件夹，也支持共享盘。只在本机读取，免费。</span>
          <button type="button" className="snd-go" disabled={scanning} onClick={() => void bind()}>{scanning ? "正在扫描…" : "选择文件夹"}</button>
          <button type="button" className="snd-b" disabled={scanning} onClick={() => void bind(undefined, "sfx")}>绑定专用音效目录</button>
          <button type="button" className="snd-b" disabled={scanning} onClick={() => go("collections")}>接入工具箱库</button></div>
      ) : <>
        <div className="sfx-chips" role="group" aria-label="类别">
          {(["", ...KINDS] as const).map(k => (k !== "voice" || list.items.some(i => kindOf(i) === "voice")) && <button key={k} type="button" aria-pressed={chip === k} onClick={() => setChip(k)}>{k ? KIND_NAMES[k] : "全部"}</button>)}
        </div>
        <div className="sfx-list" ref={box} role="listbox" aria-label="音效" onKeyDown={keys} onScroll={e => { const top = e.currentTarget.scrollTop; setView(v => ({ ...v, top })); }}>
          <div style={{ height: shown.length * ROW }}>{shown.slice(from, to).map((it, i) => <Row key={it.id} item={it} top={(from + i) * ROW} on={selected?.item.id === it.id} busy={reading === it.id} playing={playing && selected?.item.id === it.id} onPick={pick} onDrag={drag} />)}</div>
          {!shown.length && <p className="sfx-none">{list.loading ? (list.total ? `正在读取 ${list.items.length} / ${list.total}` : "正在读取音效库") : list.error || (query ? "没有匹配的音效，少写一两个词试试" : chip ? `没有认出${KIND_NAMES[chip]}，看看「全部」` : "这个文件夹里没有音效")}</p>}
        </div>
      </>}
      {error && <p className="snd-warn" role="alert">{error}</p>}
      {stream && <audio controls className="sfx-audio" src={musicUrl(stream.id)} onPlay={() => useCut.getState().setPlaying(false)} onError={() => setError("这条放不出来，请检查文件或共享盘连接")} />}
      {!!selected?.sound.total && <div className="snd-row sfx-long" onKeyDown={e => e.stopPropagation()}>
        <label>长音频，从第 <input type="number" min={0} max={Math.ceil(selected.sound.total) - 1} value={windowStart} onChange={e => setWindowStart(+e.target.value)} /> 秒起</label>
        <button type="button" className="snd-b" onClick={() => void choose(selected.item, false, windowStart)}>读 30 秒</button><span className="snd-note end">共 {mmss(selected.sound.total)}</span>
      </div>}
      {selected && <SfxPickerEdit key={selected.item.id + selected.sound.base} {...selected} playing={playing} stop={stop} update={update} foot={foot}
        bindWave={(el) => { wave.current = el; }} onRange={(r) => { range.current = r; }} play={(...args) => play(selected.sound, ...args)} />}
    </div>
  );
}

function Woosh({ onOpen }: { onOpen: () => void }) {
  const [ok, setOk] = useState(false);
  useEffect(() => { api.sound<{ available: boolean }>("/api/cut/sfx/woosh").then(r => setOk(r.available), () => undefined); }, []);
  return <button role="menuitem" disabled={!ok} title={ok ? undefined : "这台电脑还没有安装 Woosh"} onClick={onOpen}><Wand /> 本机 Woosh{!ok && "（未安装）"}</button>;
}
