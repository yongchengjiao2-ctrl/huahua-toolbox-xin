import "./MusicLibrary.css";
import { native } from "@/lib/native";
import { FolderOpen, ScanLine, Radio } from "lucide-react";

import { SfxStudio } from "./SfxStudio";
import { ExternalLink, Loader2, Music, Pause, Play, Plus, RefreshCw, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api, musicUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { MusicItem } from "@/lib/types";


const mmss = (s: number) => (s > 0 ? `${Math.floor(s / 60)}:${String(Math.round(s % 60)).padStart(2, "0")}` : "");

export function MusicTab() {
  const mode = useCut(s=>s.settings.soundMode) || "local";
  const catalog = useCut(s => s.catalog);
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const release = catalog?.release;
  const cloudLabel = "AI 声音设计";
  const [legacy,setLegacy]=useState(false);
  const cloudHint = !catalog ? "同步中" : !release ? "收费" :
    !owner || catalog.configOwner !== owner || release.restricted ? "待授权" :
    catalog.configOffline ? "离线" : !release.version ? "同步中" :
    !release.revision ? "未发布" :
    !release.plans.some(plan => ["cut.sfx.text","cut.sfx.video"].includes(plan.featureId) && plan.rates.length > 0 &&
      plan.rates.every(step => step.featureId === plan.featureId)) ? "无方案" :
    catalog.billingLocked ? "已锁定" : "收费";
  const [folder,setFolder] = useState({path:"",count:0});
  const [scanning,setScanning]=useState(false);
  const [revision,refresh]=useState(0);
  const [error,setError]=useState("");
  useEffect(()=>{
    if(mode!=="local")return;
    let live=true;
    api.soundFolder().then(f=>{if(live)setFolder(f)},e=>{if(live)setError(e.message)});
    const reload=()=>refresh(n=>n+1);
    window.addEventListener("cut-library-changed",reload);
    return ()=>{live=false;window.removeEventListener("cut-library-changed",reload)};
  },[mode,revision]);
  async function bind(path?:string){
    setScanning(true);setError("");
    try {
      const next=path ?? await native.pickFolder(folder.path,"选择音乐音效库（支持共享盘）");
      if(path===undefined && !next)return;
      setFolder(await api.soundFolder(next));refresh(n=>n+1);
    }catch(e){setError((e as Error).message)}
    finally{setScanning(false)}
  }
  return <div className="music-tab">
    <div className="sound-nav" aria-label="声音来源">
      {([["cloud",cloudLabel,ScanLine],["local","本机库",FolderOpen],["lx","洛雪音乐",Radio]] as const).map(([id,label,Icon])=>
        <button data-cut-entry={"left.music." + id} key={id} disabled={scanning} aria-pressed={mode===id} onClick={()=>{setError("");useCut.getState().saveSettings({soundMode:id}).catch(()=>setError("保存失败"))}}>
          <Icon size={16}/>{label}<small>{id==="cloud"?cloudHint:"免费"}</small>
        </button>)}
    </div>
    {error && <div className="picture-reason">{error}</div>}
    {mode==="local" && <div className="sound-folder">
      <button className="btn" disabled={scanning} onClick={()=>bind()}><FolderOpen size={15}/>{scanning?"正在扫描…":folder.path?"更换目录":"绑定音乐音效库"}</button>
      {folder.path && <><button disabled={scanning} title="重新扫描" className="btn" onClick={()=>bind(folder.path)}><RefreshCw size={13}/></button>
      <button disabled={scanning} className="btn" onClick={()=>bind("")}>解绑</button>
      <small title={folder.path}>{folder.count} 个文件 · {folder.path}</small></>}
    </div>}
    {mode==="cloud" && <div className="seg">
      <button aria-pressed={!legacy} onClick={()=>setLegacy(false)}>声音设计与独立生成</button>
      <button aria-pressed={legacy} onClick={()=>setLegacy(true)}>{release?"已发布文字音效":"旧版工具"}与订单</button>
    </div>}
    {mode==="lx" ? <MusicLibrary kind="lx"/> : <SfxStudio design={mode==="cloud"&&!legacy} key={mode} local={mode==="local"} library={folder.path?<MusicLibrary key={revision} kind="local"/>:null}/>}
  </div>;
}

function MusicLibrary({kind}:{kind:"local"|"lx"}) {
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

  async function changeFolder(reset=false) {
    try {
      const path=reset?"":await native.pickFolder(meta.lxFolder||"","选择洛雪音乐下载位置");
      if (!reset && !path) return;
      await api.setLXFolder(path);
      if(q)setQ("");else await load(1);
      useCut.getState().toast(reset?"已恢复默认位置":"下载位置已更新","ok");
    } catch(e){useCut.getState().toast((e as Error).message,"err")}
  }
  // 从洛雪音乐切回来时刷新下载列表
  useEffect(() => {
    if (kind !== "lx") return;
    const f = () => { if(q)setQ("");else void load(1); };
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
    a.onerror = () => { setPlaying(""); useCut.getState().toast("请检查本机音频是否可读", "err"); };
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
      if(useCut.getState().project?.id!==p.id) return;
      const tname = it.kind==="音效"?"音效":"音乐";
      let track = p.tracks.find((t) => t.kind === "audio" && t.name === tname && !t.locked);
      if (!track) {
        await st.apply([{ type: "add_track", args: { kind: "audio", name: tname } }], `新建${tname}轨`);
        track = useCut.getState().project?.tracks.find((t) => t.kind === "audio" && t.name === tname && !t.locked);
      }
      if (!track || useCut.getState().project?.id!==p.id) throw Error("请重新选择项目");
      const scope=p.tracks.filter(t=>t.kind==="video"&&!t.hidden).flatMap(t=>t.clips||[]).filter(c=>st.selection.includes(c.id));
      const startUs=scope.length?Math.min(...scope.map(c=>c.startUs)):Math.round(st.playheadUs);
      const durationUs=scope.length?Math.min(m.durationUs,Math.max(...scope.map(c=>c.startUs+c.durationUs))-startUs):Math.min(m.durationUs,it.kind==="音效"?3000000:12000000);
      await st.apply([{ type:"add_clip",args:{ mediaId:m.id,trackId:track.id,startUs,durationUs } }],"添加"+tname);
    } catch (err: any) {
      st.toast(err.message || String(err), "err");
    } finally {
      setAdding("");
    }
  };

  return (
    <div>
      {kind==="lx" && <div className="lx-destination">
        <div><strong>下载位置</strong>
          <button onClick={()=>changeFolder()}>{meta.lxFolder?"更换":"选择文件夹"}</button>
          {meta.lxFolder && <button onClick={()=>changeFolder(true)}>恢复默认</button>}</div>
        <small>{meta.lxFolder || "由洛雪保存时选择"}</small>
      </div>}
      <div className="num music-search">
        <Search size={13} />
        <input placeholder={kind === "lx" ? "输入曲名、情绪或音效关键词" : `搜索名称、风格或情绪`} value={q} onChange={(e) => setQ(e.target.value)} />
        {loading && <Loader2 size={13} className="spin" />}
      </div>
      {kind === "lx" && (
        <div className="lx-bar">
          <button className="btn btn-glow" disabled={!meta.lxDetected} title={meta.lxDetected ? "" : "没找到洛雪音乐（需要花花工具箱的 tools\\lx-music）"}
            onClick={() => api.openLX(q.trim()).then(() => useCut.getState().toast("已打开洛雪，下载后可选择文件导入", "ok"), (e) => useCut.getState().toast(e.message, "err"))}>
            <ExternalLink size={13} /> {q.trim() ? `在洛雪音乐里搜「${q.trim()}」` : "打开洛雪音乐"}
          </button>
          <button className="btn ghost icon" title="刷新" onClick={() => load(1)}><RefreshCw size={13} /></button>
        </div>
      )}
      {kind==="lx" && <button className="btn" onClick={async()=>{
        const paths=await native.pickFiles("audio");
        if(paths.length)await useCut.getState().importPaths(paths);
      }}><FolderOpen size={14}/>导入其他音频</button>}
      {meta.error && <small>{meta.error}</small>}
      {kind==="lx" && !loading && !meta.lxDetected && <small>未找到洛雪客户端，可使用已有下载。</small>}
      {!!items.length && <small>选中画面按选区添加，未选时音乐最多 12 秒，音效最多 3 秒。</small>}
      {kind === "lx" && !loading && items.length === 0 ? (
        <div className="media-empty"><Music /><b>{q ? "没有匹配的歌" : "还没有下载的歌"}</b><span><em>下载后返回这里试听，点「＋」添加</em></span></div>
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
