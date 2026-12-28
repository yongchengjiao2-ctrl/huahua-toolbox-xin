import { useEffect, useRef, useState } from "react";
import { token } from "@/lib/api";
import { api, mediaUrl, musicUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { Project } from "@/lib/types";
import { SoundAutomationTags } from "./SoundAutomationTags";
import "./SoundAutomation.css";

type Cue = {
  eventId: string; targetUs: number; query: string; reason: string; confidence: number;
  score?: {mood:string; bpm:number; variation:number}; volume: number; durationUs: number; libraryId?: string; mediaId?: string; name?: string; syncUs?: number;
};
type Plan = { rev: number; events: Cue[]; warnings: string[] };
type Quote = { preview?: boolean; model: string; frames: number; estimatedPoints: number; quoteId: string };
type Props = { local:boolean; page?:"plan"|"tags"; onTab: (name:string) => void; p: Project; current: () => Project; blocked: boolean; generate: (cue: Cue) => void };
export type Controls = Pick<Props, "p" | "current"> & {
  run: (title: string, action: () => Promise<void>) => void;
  status: (message: string) => void;
  listen: (item: Pick<Cue,"libraryId"|"mediaId"|"score"> & {durationUs?:number}) => React.ReactNode;
};
export const percent = (v: number) => Number.isFinite(v) ? Math.round(v * 100) + "%" : "未知";
const seconds = (v: number) => v / 1e6;
const matched = (e: Cue) => !!(e.libraryId || e.mediaId || e.score);
const base = "/api/cut/sfx/";

export function SoundAutomation(props: Props) {
  const [tab, setTab] = useState<string>(props.page||"");
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");
  const [url, setUrl] = useState("");

  const scroll = useRef<HTMLDivElement>(null);
  const lock = useRef(false);
  const playing = useCut(s => s.playing);
  useEffect(() => { if (playing) setUrl(""); }, [playing]);
  async function run(title: string, action: () => Promise<void>) {
    if (lock.current || props.blocked) return;
    lock.current = true;
    setBusy(title);
    setMessage("");
    try { props.current(); await action(); }
    catch (err) { setMessage(err instanceof Error ? err.message : String(err)); }
    finally { lock.current = false; setBusy(""); }
  }
  const controls: Controls = { ...props, run, status: setMessage, listen: item => {
    const src = item.score ? base+"score-preview?"+new URLSearchParams({
      token, mood:item.score.mood, bpm:String(item.score.bpm), variation:String(item.score.variation), durationUs:String(item.durationUs)
    }) : item.libraryId ? musicUrl(item.libraryId) : mediaUrl(props.p.id, item.mediaId!);
    return <button onClick={() => setUrl(url === src ? "" : src)}>{url === src ? "停止" : "试听"}</button>;
  }};
  function switchTo(next: string) {
    setUrl("");
    setMessage("");
    setTab(next);
    props.onTab(next);
    scroll.current?.scrollTo(0, 0);
  }
  const disabled = !!busy || props.blocked;
  return <>
    {!props.page && <div className="sound-subnav" aria-label="声音工作区">
      {(props.local?[["","素材"],["plan","分段配乐"],["tags","听音打标"]]:[["","画面配音"],["plan","视觉分析"]]).map(([id,label])=>
        <button data-cut-entry={props.local && id ? "left.music." + id : undefined} key={id} aria-pressed={tab===id} disabled={disabled} onClick={()=>switchTo(id)}>{label}</button>)}
    </div>}
    <div hidden={!tab} className="sfx-studio sound-auto" onKeyDown={e => e.stopPropagation()}>
    {url && <audio key={url} src={url} autoPlay onEnded={() => setUrl("")}
      onError={() => { setUrl(""); setMessage("试听失败，请检查素材或连接"); }}/>}
    <div hidden={!tab} className="sfx-scroll" ref={scroll}>
      <div role="status">{[busy, message].filter(Boolean).join(" · ")}</div>
      <div hidden={tab !== "plan"}>
        <fieldset disabled={disabled}>
          <Design local={props.local} active={tab === "plan"} {...controls} generate={cue => { switchTo(""); props.generate(cue); }}/>
        </fieldset>
      </div>
      <div hidden={tab !== "tags"}>
        <SoundAutomationTags {...controls} disabled={disabled} active={tab === "tags"}/>
      </div>
    </div>
  </div></>;
}

function Design({ local, p, current, run, status, listen, generate, active }: Controls & Pick<Props, "generate"|"local"> & { active: boolean }) {
  const selection = useCut(s => s.selection);
  const locked = useCut(s => s.catalog?.billingLocked === true);
  const history = useCut(s => s.history);
  const clips = p.tracks.flatMap(t => t.clips || []);
  const selected = clips.filter(c => selection.includes(c.id));
  const [includeMusic,setIncludeMusic] = useState(true);
  const [region, setRegion] = useState(false);
  const [from, setFrom] = useState("0");
  const [to, setTo] = useState("");
  const [plan, setPlan] = useState<Plan>();
  const [picked, setPicked] = useState<string[]>([]);
  const [quote, setQuote] = useState<Quote>();
  const [consent, setConsent] = useState(false);
  const [appliedRev, setAppliedRev] = useState<number>();
  const end = clips.reduce((v, c) => Math.max(v, c.startUs + c.durationUs), 0);
  const startUs = region ? Math.round(Number(from) * 1e6) : 0;
  const endUs = region ? Math.round(Number(to) * 1e6) : end;
  const invalid = !end || (region && (!from || !to)) || !(startUs >= 0 && endUs > startUs && endUs <= end);
  const request = { projectId: p.id, rev: p.rev, startUs, endUs };
  useEffect(() => { setQuote(undefined); setConsent(false); setPlan(undefined); }, [p.rev, region, from, to]);
  useEffect(() => {
    if (!active) { setQuote(undefined); setConsent(false); }
  }, [active]);
  function check() {
    if (current().rev !== p.rev) throw Error("工程已变化，请重新分析");
  }
  async function ask() {
    setQuote(undefined);
    setConsent(false);
    const q = await api.sound<Quote>(base + "vision-quote", request);
    check();
    if (!q.quoteId || !q.model || !Number.isSafeInteger(q.frames) || q.frames < 1 ||
      !Number.isFinite(q.estimatedPoints) || q.estimatedPoints < 0) throw Error("报价不完整，无法提交");
    setQuote(q);
  }
  async function apply(events: Cue[]) {
    check();
    const reply = await api.sound<Awaited<ReturnType<typeof api.project>>>(base + "auto-apply",
      { projectId: p.id, rev: p.rev, events });
    if (reply.project.id !== p.id || current().rev > reply.project.rev) throw Error("请核对最新时间线");
    useCut.setState({ project: reply.project, history: reply.history });
    setAppliedRev(reply.project.rev);
    setPlan(undefined);
    status("已铺轨 " + events.length + " 处，可整组撤销");
  }
  async function analyze(auto: boolean, vision = false) {
    check();
    if (vision && (!quote || !consent)) throw Error("请确认本次视觉报价");
    setQuote(undefined);
    setConsent(false);
    setPlan(undefined);
    const result = await api.sound<Plan>(base + "auto-plan", { ...request,
      includeMusic, mode: vision ? "vision" : "local", quoteId: vision ? quote?.quoteId : undefined });
    check();
    if (result.rev !== p.rev) throw Error("方案版本已过期");
    const events = [...(result.events || [])].sort((a,b)=>Number(!!b.score)-Number(!!a.score)||a.targetUs-b.targetUs);
    const matches = events.filter(matched);
    const warnings = result.warnings || [];
    setPlan({ ...result, events, warnings });
    setPicked(matches.map(e => e.eventId));
    if (auto && matches.length) {
      await apply(matches);
      const missing = events.filter(e => !matched(e));
      if (missing.length || warnings.length) status(["已铺轨 " + matches.length + " 处",
        ...warnings, ...missing.map(e => seconds(e.targetUs) + " 秒缺少 " + e.query), "可重新预览补配"].join(" · "));
    }
  }
  const chosen = plan?.events.filter(e => matched(e) && picked.includes(e.eventId)) || [];
  return <>
    <div className="sfx-studio-line">
      <button aria-pressed={!region} onClick={() => setRegion(false)}>整片 · {seconds(end)} 秒</button>
      <button aria-pressed={region} onClick={() => { setRegion(true); if (!to) setTo(String(seconds(end))); }}>指定选区</button>
    </div>
    {region && <>
      <div className="sfx-studio-line">
        <label>起点（秒）<input type="number" step="any" min="0" value={from} onChange={e => setFrom(e.target.value)}/></label>
        <label>终点（秒）<input type="number" step="any" min="0" value={to} onChange={e => setTo(e.target.value)}/></label>
      </div>
      <button disabled={!selected.length} onClick={() => {
        setFrom(String(seconds(Math.min(...selected.map(c => c.startUs)))));
        setTo(String(seconds(Math.max(...selected.map(c => c.startUs + c.durationUs)))));
      }}>取所选片段首尾（含间隔）</button>
    </>}
    {local && <>
    <label><input type="checkbox" checked={includeMusic} onChange={e=>{setIncludeMusic(e.target.checked);setPlan(undefined)}}/> 按情绪作曲，保留已有配乐</label>
    <small>根据切镜速度、字幕和动作线索安排节奏。对白时降低音量，转折处留白。</small>
    <small>{invalid ? "请检查时间线，起止点须在片内且终点大于起点" : "本机生成 · 不上传 · 可整组撤销"}</small>
    <div className="sfx-studio-line">
      <button className="sound-primary" disabled={!!invalid} onClick={() => run("分析匹配并铺轨中", () => analyze(true))}>直接铺轨</button>
      <button disabled={!!invalid} onClick={() => run("分析匹配中", () => analyze(false))}>分段试听</button>
    </div>
    {appliedRev === p.rev && history.canUndo && <button onClick={() => run("撤销中", async () => {
      check();
      const latest = await api.project(p.id);
      check();
      if (latest.project.rev !== appliedRev || !latest.history.canUndo || latest.history.undoLabel !== history.undoLabel)
        throw Error("历史已变化，请从时间线核对后撤销");
      const reply = await api.undo(p.id, appliedRev);
      if (current().rev <= reply.project.rev && reply.project.id === p.id) useCut.setState({ project: reply.project, history: reply.history });
      setAppliedRev(undefined);
      status("已撤销铺轨");
    })}>撤销本次铺轨</button>}
    </>}
    {!local && <small>识别画面中的动作和时间点，匹配已有音效并预览。确认所选事件后才铺轨。</small>}
    {!local && (locked ? <small role="status">站长后台已锁定计费。云端视觉尚未开放，可使用本机库。</small> :
      <button disabled={!!invalid} data-cut-entry="left.music.vision" onClick={() => run("询价中", ask)}>云端视觉增强 · 查看报价</button>)}
    {!locked && quote && <section>
      <strong>上传 {quote.frames} 帧 · 预计 {quote.estimatedPoints} 积分</strong>
      <small>{quote.preview ? "画面仅在本机模拟网关处理，扣减测试积分，不调用付费模型。" : <>将发送 {seconds(startUs)}–{seconds(endUs)} 秒内的画面。撤销铺轨无法撤回上传或退费。</>}</small>
      <label><input type="checkbox" checked={consent} onChange={e => setConsent(e.target.checked)}/>{quote.preview ? "同意本机模拟计费" : "同意本次上传并扣费"}</label>
      <div className="sfx-studio-line">
        <button disabled={!consent} onClick={() => run("视觉分析中", () => analyze(false, true))}>{quote.preview ? "确认模拟分析并预览" : "确认付费分析并预览"}</button>
        <button onClick={() => setQuote(undefined)}>取消</button>
      </div>
    </section>}
    {plan && <>
      <strong>{plan.events.length ? "已匹配 " + plan.events.filter(matched).length + " / " + plan.events.length + " 处" : "此范围没有可添加的声音"}</strong>
      {plan.warnings.map((w,i) => <small className="sound-risk" key={i}>{w}</small>)}
      {plan.events.map(e => <section key={e.eventId}>
        <strong>{seconds(e.targetUs)} 秒 · {e.query}</strong>
        <small>{e.reason}{!e.score && " · 置信度 "+percent(e.confidence)} · 音量 {percent(e.volume)}</small>
        {matched(e) ? <div className="sfx-studio-line">
          <label><input type="checkbox" checked={picked.includes(e.eventId)} onChange={ev =>
            setPicked(ev.target.checked ? [...picked, e.eventId] : picked.filter(id => id !== e.eventId))}/>
            {e.name || e.mediaId || e.libraryId} · {seconds(e.durationUs)} 秒</label>{listen(e)}
        </div> : local ? <small>本机库暂无匹配，可补充音效后重新扫描。</small> : <button onClick={() => generate(e)}>缺少匹配 · 填入生成区</button>}
      </section>)}
      {!!plan.events.some(matched) && <button className="sound-primary" disabled={!chosen.length || plan.rev !== p.rev}
        onClick={() => run("正在铺轨", () => apply(chosen))}>应用所选（{chosen.length}）</button>}
    </>}
  </>;
}
