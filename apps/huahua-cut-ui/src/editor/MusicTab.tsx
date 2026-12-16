import "./MusicLibrary.css";
import { SfxPicker } from "./SfxPicker";
import { SfxStudio } from "./SfxStudio";
import { ExternalLink, Loader2, Music, Pause, Play, Plus, RefreshCw, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api, musicUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { MusicItem } from "@/lib/types";


type Kind = "音乐" | "音效" | "lx";
const KINDS: { id: Kind; name: string }[] = [
  { id: "音乐", name: "音乐" },
  { id: "音效", name: "音效" },
  { id: "lx", name: "洛雪音乐" },
];

const mmss = (s: number) => (s > 0 ? `${Math.floor(s / 60)}:${String(Math.round(s % 60)).padStart(2, "0")}` : "");

/** 音乐音效：花花工具箱的音乐音效库 + 洛雪音乐下载的歌。试听、加到播放头位置 */
export function MusicTab() {
  const [kind, setKind] = useState<Kind>("音乐");
  const [count,setCount] = useState("");
  useEffect(()=>{
    let alive=true;
    Promise.all([api.music("", "音乐"),api.music("", "音效")]).then(([m,s])=>{
      if(alive)setCount(`音乐 ${m.total.toLocaleString()} · 音效 ${s.total.toLocaleString()}`);
    },()=>{if(alive)setCount("请检查工具箱索引")});
    return ()=>{alive=false};
  },[]);
  return (
    <div className="music-tab">
      <div className="score-library-title"><strong>音乐音效库</strong><span>{count || "读取索引…"}</span></div>
      <SfxStudio />
      <div className="seg" style={{ marginBottom: 8 }}>
        {KINDS.map((k) => <button key={k.id} className={kind === k.id ? "on" : ""} onClick={() => setKind(k.id)}>{k.name}</button>)}
      </div>
      {kind === "音效" ? <SfxPicker /> : <MusicLibrary key={kind} kind={kind} />}
    </div>
  );
}

function MusicLibrary({ kind }: { kind: Exclude<Kind, "音效"> }) {
  const [q, setQ] = useState("");
  const [items, setItems] = useState<MusicItem[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [meta, setMeta] = useState<Record<string, any>>({});
  const [loading, setLoading] = useState(false);
  const [playing, setPlaying] = useState("");
  const [adding, setAdding] = useState("");
  const audio = useRef<HTMLAudioElement | null>(null);
  const seq = useRef(0);

  const load = async (pg = 1) => {
    const n = ++seq.current;
    setLoading(true);
    try {
      const r = await api.music(q.trim(), kind, pg);
      if (n !== seq.current) return;
      setItems((old) => (pg === 1 ? r.items || [] : [...old, ...(r.items || [])]));
      setTotal(r.total);
      setPage(pg);
      setMeta(r.meta || {});
    } catch (e: any) {
      if (n === seq.current) setMeta({ error: e.message });
    } finally {
      if (n === seq.current) setLoading(false);
    }
  };

  useEffect(() => {
    const id = window.setTimeout(() => load(1), q ? 250 : 0);
    return () => { ++seq.current; window.clearTimeout(id); };
  }, [q, kind]); // eslint-disable-line react-hooks/exhaustive-deps

  // 从洛雪音乐切回来时刷新下载列表
  useEffect(() => {
    if (kind !== "lx") return;
    const f = () => load(1);
    window.addEventListener("focus", f);
    return () => window.removeEventListener("focus", f);
  }, [kind, q]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => () => audio.current?.pause(), []);

  const toggle = (it: MusicItem) => {
    if (playing === it.id) {
      audio.current?.pause();
      setPlaying("");
      return;
    }
    audio.current?.pause();
    const a = new Audio(musicUrl(it.id));
    a.onended = () => setPlaying("");
    a.onerror = () => { setPlaying(""); useCut.getState().toast("这个音频试听不了（文件可能在离线的 NAS 上）", "err"); };
    a.play().catch(() => undefined);
    audio.current = a;
    setPlaying(it.id);
  };

  const add = async (it: MusicItem, e: React.MouseEvent) => {
    const st = useCut.getState();
    const p = st.project;
    if (!p) return;
    burst(e.clientX, e.clientY, 10);
    setAdding(it.id);
    try {
      const m = await api.musicImport(p.id, it.id);
      const tname = "音乐";
      let track = p.tracks.find((t) => t.kind === "audio" && t.name === tname && !t.locked);
      if (!track) {
        await st.apply([{ type: "add_track", args: { kind: "audio", name: tname } }], `新建${tname}轨`);
        track = useCut.getState().project?.tracks.find((t) => t.kind === "audio" && t.name === tname);
      }
      await st.apply([{ type: "add_clip", args: { mediaId: m.id, trackId: track?.id, startUs: Math.round(st.playheadUs) } }], "加音乐");
    } catch (err: any) {
      st.toast(err.message || String(err), "err");
    } finally {
      setAdding("");
    }
  };

  const libMissing = kind !== "lx" && !loading && total === 0 && !q && (meta.error || meta.total === 0 || meta.count === 0 || meta.loadedFrom === "");
  return (
    <div>
      <div className="num music-search">
        <Search size={13} />
        <input placeholder={kind === "lx" ? "搜洛雪里下载的歌" : `搜${kind}：名字、风格、情绪`} value={q} onChange={(e) => setQ(e.target.value)} />
        {loading && <Loader2 size={13} className="spin" />}
      </div>
      {kind === "lx" && (
        <div className="lx-bar">
          <button className="btn btn-glow" disabled={!meta.lxDetected} title={meta.lxDetected ? "" : "没找到洛雪音乐（需要花花工具箱的 tools\\lx-music）"}
            onClick={() => api.openLX(q.trim()).then(() => useCut.getState().toast("已打开洛雪音乐，下载的歌会出现在这里", "ok"), (e) => useCut.getState().toast(e.message, "err"))}>
            <ExternalLink size={13} /> {q.trim() ? `在洛雪音乐里搜「${q.trim()}」` : "打开洛雪音乐"}
          </button>
          <button className="btn ghost icon" title="刷新" onClick={() => load(1)}><RefreshCw size={13} /></button>
        </div>
      )}
      {libMissing ? (
        <div className="media-empty"><Music /><b>没读到花花工具箱的音乐音效库</b><span><em>需要和花花工具箱装在同一台电脑，并在工具箱里同步过音乐音效库</em></span></div>
      ) : kind === "lx" && !loading && items.length === 0 ? (
        <div className="media-empty"><Music /><b>{q ? "没有匹配的歌" : "还没有下载的歌"}</b><span><em>在洛雪音乐里下载后回到这里就能用</em>{(meta.lxDirs || []).slice(0, 2).map((d: string) => <em key={d} title={d}>下载目录：{d}</em>)}</span></div>
      ) : (
        <div className="music-list">
          {items.map((it) => (
            <div key={it.id} className={`music-row ${playing === it.id ? "on" : ""}`} draggable={false}>
              <button className="btn ghost icon" title="试听" onClick={() => toggle(it)}>{playing === it.id ? <Pause size={14} /> : <Play size={14} />}</button>
              <div className="nm">
                <b title={it.name}>{it.name}</b>
                <span>{[it.category, mmss(it.durationSec), it.bpm ? `${it.bpm} BPM` : ""].filter(Boolean).join(" · ")}</span>
              </div>
              <button className="btn icon" title="加到播放头位置" disabled={adding === it.id} onClick={(e) => add(it, e)}>
                {adding === it.id ? <Loader2 size={14} className="spin" /> : <Plus size={14} />}
              </button>
            </div>
          ))}
          {items.length < total && (
            <button className="btn" style={{ width: "100%", justifyContent: "center" }} disabled={loading} onClick={() => load(page + 1)}>
              更多（{total - items.length}）
            </button>
          )}
        </div>
      )}
    </div>
  );
}
