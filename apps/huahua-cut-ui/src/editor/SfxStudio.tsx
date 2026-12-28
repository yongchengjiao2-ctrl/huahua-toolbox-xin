import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, mediaUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import { refreshAccountBalance } from "@/lib/balance";
import { ConfirmedTasks } from "./PublishedPlans";
import type { CloudState, Project, HistoryInfo } from "@/lib/types";
import "./SfxStudio.css";
import { SoundDesign, type DesignMeta, type DesignQuote } from "./SoundDesign";
import { SoundAutomation } from "./SoundAutomation";

const labels = { text: "文字生成", video: "视频拟音", separate: "音频分轨" };
type Mode = keyof typeof labels;
type Output = { name: string; mediaId: string; durationUs: number };
export type Order = {
  design?: DesignMeta;
  requestId: string; jobId?: string; max: number; settled?: number; error?: string;
  outputs?: Output[]; targetUs: number; durationUs: number; tracks: number; mode: Mode;
  anchor: string; eventId?: string;
};
const valid = (n: number) => Number.isSafeInteger(n) && n >= 0;
function owner(c: CloudState) {
  if (!c.loggedIn || !c.user?.id) return "";
  try { return JSON.stringify([new URL(c.url).origin, c.user.id]); }
  catch { return ""; }
}
const anchorOf = (p: Project) => JSON.stringify([p.tracks, p.markers, p.fps, p.width, p.height, p.script]);
const changed = "工程或账号已变化，请重新核对";
function readOrders(key: string): Order[] {
  const list: Order[] = JSON.parse(localStorage.getItem(key) || "[]");
  if (!Array.isArray(list) || list.some(o => !o?.requestId || !valid(o.max) ||
      (o.settled != null && !valid(o.settled)))) throw Error("订单记录异常，请核对历史记录");
  return list;
}
type Workspace = {design?:boolean;local:boolean; library:React.ReactNode;/** 本机库里点进来的那一页，页内不再显示分页 */page?:"plan"|"tags"|"woosh"};
export function SfxStudio(props:Workspace) {
  const p = useCut(s => s.project);
  const cloud = useCut(s => s.cloud);
  const account = owner(cloud);
  const catalog = useCut(s => s.catalog);
  if (!props.local && !catalog) return <small>正在同步音效服务…</small>;
  return p ? <Studio {...props} key={JSON.stringify([p.id, account, !!catalog?.release])} p={p} account={account} /> : null;
}

function Studio({ p, account, local, library, design, page }: Workspace & { p: Project; account: string }) {
  const pid = p.id;
  const ledger = "cut.sfx." + JSON.stringify([pid, account]);
  const cloud = useCut(s => s.cloud);
  const catalog = useCut(s => s.catalog);
  const [orders, setOrders] = useState<Order[]>([]);
  const [storageError, setStorageError] = useState("");
  const [showArchive,setShowArchive]=useState(false);
  const [workspace, setWorkspace] = useState("");
  const [busy, setBusy] = useState("");
  const [notice, setNotice] = useState("");
  const audio = useRef<HTMLAudioElement | null>(null);
  const [playing, setPlaying] = useState("");
  const mounted = useRef(false);
  const lock = useRef(false);
  const anchor = anchorOf(p);
  // 不把剧本、字幕和时间线内容复制到本地订单中。
  const [signature, setSignature] = useState({ anchor: "", hash: "" });
  const hash = signature.anchor === anchor ? signature.hash : "";
  useEffect(() => {
    let live = true;
    crypto.subtle.digest("SHA-256", new TextEncoder().encode(anchor)).then(bytes => {
      if (live) setSignature({ anchor, hash: Array.from(new Uint8Array(bytes)).join(".") });
    }).catch(() => setNotice("无法核验工程内容"));
    return () => { live = false; };
  }, [anchor]);
  useEffect(() => {
    const refresh = () => {
      try {
        setOrders(readOrders(ledger));
        setStorageError("");
      } catch { setStorageError("无法读取本地订单，请核对历史记录"); }
    };
    const onStorage = (e: StorageEvent) => {
      if (!e.key || e.key === ledger) refresh();
    };
    refresh();
    window.addEventListener("storage", onStorage);
    window.addEventListener("cut-sfx-orders", refresh);
    return () => {
      window.removeEventListener("storage", onStorage);
      window.removeEventListener("cut-sfx-orders", refresh);
    };
  }, [ledger]);
  useLayoutEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; audio.current?.pause(); };
  }, []);
  function current() {
    const s = useCut.getState();
    if (!mounted.current || s.project?.id !== pid || owner(s.cloud) !== account || s.view !== "editor") throw Error(changed);
    return s.project;
  }
  async function run(action: string, fn: () => Promise<void>) {
    if (lock.current) return;
    lock.current = true;
    setBusy(action);
    setNotice("");
    try { current(); await fn(); }
    catch (e) { if (mounted.current) setNotice(e instanceof Error ? e.message : String(e)); }
    finally { lock.current = false; setBusy(""); }
  }
  function preview(url: string) {
    audio.current?.pause();
    setPlaying("");
    if (playing === url) return;
    const a = new Audio(url);
    audio.current = a;
    setPlaying(url);
    a.onended = () => { if (audio.current === a) setPlaying(""); };
    a.play().catch(() => {
      if (audio.current === a) { setNotice("无法试听该音频"); setPlaying(""); }
    });
  }
  function save(order: Order) {
    const existing = readOrders(ledger);
    if (existing.some(o => o.requestId === order.requestId && o.settled != null)) return;
    const list = [order, ...existing.filter(o => o.requestId !== order.requestId)];
    localStorage.setItem(ledger, JSON.stringify(list));
    window.dispatchEvent(new CustomEvent("cut-sfx-orders", { detail: ledger }));
  }
  function receive(order: Order, result: any) {
    return navigator.locks.request(ledger, () => updateOrder(order, result)).then(async()=>{
      if(!order.design||result.status!=="ready")return;
      const r=await api.project(pid);
      if(current().rev<r.project.rev)useCut.setState({project:r.project,history:r.history});
    });
  }
  function updateOrder(order: Order, result: any) {
    // 提交回包与其他窗口的查单可能乱序。只合并同一请求的同一任务。
    const stored = readOrders(ledger).find(o => o.requestId === order.requestId);
    if (!stored || stored.settled != null) return;
    if (typeof result?.jobId !== "string" || !result.jobId.trim() ||
        (stored.jobId && stored.jobId !== result.jobId) ||
        (result.requestId != null && result.requestId !== order.requestId))
      throw Error("任务标识异常，请核对订单");
    const next = { ...stored, jobId: result.jobId };
    if (result.status === "pending") {
      if (!stored.jobId) save(next);
      return;
    }
    if (!["failed", "ready"].includes(result.status) || !valid(result.settledMicros)) throw Error("结算状态未知，保留预占");
    next.settled = result.settledMicros;
    if (result.status === "failed") next.error = result.settledMicros === 0 ? "任务未完成，实扣 0 积分" : "任务失败，请核对订单";
    else if (!Array.isArray(result.outputs) || result.outputs.length !== order.tracks ||
      result.outputs.some((o: Output) => !o?.mediaId || !valid(o.durationUs) || !o.durationUs)) next.error = "返回音轨异常，请核对订单";
    else next.outputs = result.outputs.map(({ mediaId, name, durationUs }: Output) => ({ mediaId, name, durationUs }));
    save(next);
    void refreshAccountBalance().catch(()=>{});
  }
  // 响应丢失时只按原请求号查询。每次挂载自动查一次，仍未确认时允许手动复查。
  const attempted = useRef(new Set<string>());
  const missing = orders.find(o => !o.jobId && o.settled == null && !attempted.current.has(o.requestId));
  function recover(order: Order) {
    return run("正在查原单", async () => {
      if (!account || !navigator.locks || storageError) throw Error("请先核对账号和本地订单");
      attempted.current.add(order.requestId);
      const stored = readOrders(ledger).find(o => o.requestId === order.requestId);
      if (!stored || stored.settled != null || stored.jobId) return;
      let result;
      try {
        result = await api.sfxRecover(stored.requestId, pid);
      } catch {
        throw Error("暂未查到原单，已保留记录。请稍后查原单，勿重复生成");
      }
      current();
      await receive(stored, result);
    });
  }
  useEffect(() => {
    if (!missing || busy || !account || !navigator.locks || storageError) return;
    const timer = setTimeout(() => recover(missing), 1000);
    return () => clearTimeout(timer);
  }, [missing, busy, account, storageError]);

  const waiting = orders.filter(o => o.jobId && o.settled == null);
  const poll = useRef(0);
  const pending = waiting.length ? waiting[poll.current % waiting.length] : undefined;
  useEffect(() => {
    if (!pending || busy || !account) return;
    const timer = setTimeout(() => run("查询任务", async () => {
      poll.current++;
      const result = await api.sfxStatus(pending.jobId!, pid);
      current();
      await receive(pending, result);
    }), pending.design ? 1200 : 5000);
    return () => clearTimeout(timer);
  }, [pending, busy, account]);
  const [progress,setProgress]=useState("");
  async function dispatchBatch(group:DesignQuote,meta:DesignMeta) {
    const check=()=>{
      const c=useCut.getState().catalog;
      if (!hash || !account || !navigator.locks || storageError ||
          current().rev!==p.rev || anchorOf(current())!==anchor || !c || c.billingLocked || c.configOffline ||
          c.version!==catalog?.version || c.release?.version!==catalog?.release?.version ||
          group.lines.some(({input})=>c.release ? c.release.restricted || c.configOwner!==useCut.getState().cloud.user?.id ||
            !c.release.plans.some(plan=>plan.hash===input.serviceId && plan.featureId==="cut.sfx."+input.mode)
          : !c.capabilities.find(x=>x.id==="sfx")?.services.some(s=>s.id===input.serviceId && s.available && s.cloud)))
        throw Error("账号、工程或配置变化，请重新核对");
    };
    check();
    if(owner(await api.cloud())!==account)throw Error(changed);
    const submitted = new Set<string>();
    try {
      await navigator.locks.request("cut.sound.submit."+account,async()=>{
        for(const [i,line] of group.lines.entries()){
          setProgress("提交 "+(i+1)+"/"+group.lines.length+" · "+line.label);
          const balance=await refreshAccountBalance();
          const due=group.lines.slice(i).reduce((sum,l)=>sum+l.quote.maxMicros,0);
          const {order,response}=await navigator.locks.request(ledger,()=>{
            check();
            if(balance.status!=="ready" || balance.owner!==cloud.user?.id || balance.balance==null)
              throw Error("无法核对账户余额，剩余任务未提交");
            if(Math.round(balance.balance*1e6)<due) throw Error("余额不足，剩余任务未提交");
            if(readOrders(ledger).some(o=>o.settled==null && !submitted.has(o.requestId)))
              throw Error("上次任务尚未结算，请先查原单");
            if(Date.now()>=group.expiry)throw Error("报价到期，剩余任务未提交");
            const eventId=meta.slot || "design-"+crypto.randomUUID();
            const order:Order={requestId:crypto.randomUUID(),max:line.quote.maxMicros,targetUs:line.input.startUs,
              durationUs:line.input.durationUs,tracks:1,mode:line.input.mode,anchor:hash,eventId,
              design:{...meta,label:line.label,slot:eventId}};
            save(order);
            return {order,response:api.sfxJob({...line.input,requestId:order.requestId})};
          });
          submitted.add(order.requestId);
          await receive(order,await response);
        }
      });
    } finally {
      setProgress("");
      void refreshAccountBalance().catch(()=>{});
    }
  }

  const [woosh,setWoosh]=useState(false);
  const [direction,setDirection]=useState("");
  const [duration,setDuration]=useState("2");
  const [localMedia,setLocalMedia]=useState("");
  useEffect(()=>{
    if(!local)return;
    api.sound<{available:boolean}>("/api/cut/sfx/woosh").then(r=>setWoosh(r.available)).catch(()=>setWoosh(false));
  },[local]);
  const durationUs=Math.round(Number(duration)*1e6);
  async function makeLocal(){
    const result=await api.sound<{project:Project;history:HistoryInfo;outputs:Output[]}>("/api/cut/sfx/woosh",
      {projectId:pid,prompt:direction.trim(),durationUs});
    if(current().rev<=result.project.rev)useCut.setState({project:result.project,history:result.history});
    setLocalMedia(result.outputs[0].mediaId);
    setNotice("已导入工程素材");
  }
  if(local) return <>
    {!workspace && woosh && (!page||page==="woosh") && <details open={page==="woosh"} className="sound-archive sfx-studio" onKeyDown={e=>e.stopPropagation()}>
      <summary>本机 Woosh · 免费</summary>
      <fieldset disabled={!!busy}>
        <textarea value={direction} aria-label="本机音效描述" placeholder="英文音效描述" onChange={e=>setDirection(e.target.value)}/>
        <label>时长（秒）<input type="number" min=".1" max="5" step=".1" value={duration} onChange={e=>setDuration(e.target.value)}/></label>
        <small>离线 · 0.1–5 秒 · 开放权重限非商业用途</small>
        <button data-cut-entry="left.woosh" disabled={!direction.trim()||!valid(durationUs)||durationUs<1e5||durationUs>5e6}
          onClick={()=>run("本机生成中",makeLocal)}>生成并导入</button>
        {localMedia&&<button onClick={()=>preview(mediaUrl(pid,localMedia))}>{playing?"停止":"试听"}</button>}
        <div role="status">{busy||notice}</div>
      </fieldset>
    </details>}
    {!workspace && !page && (library || <small>支持本地或共享文件夹，含子文件夹。</small>)}
    {page!=="woosh" && <SoundAutomation local page={page} onTab={setWorkspace} p={p} current={current} blocked={!!busy} generate={()=>{}}/>}
  </>;
  const history = orders.filter(o=>!o.design);
  const separate=history.filter(o=>o.mode==="separate");
  return catalog && <>
    <SoundDesign {...{p,account,catalog,orders,hash,current,run,recover,storageError}}
      busy={progress||busy} notice={notice} submit={dispatchBatch}/>
    {history.length>0 && <details className="sound-archive">
      <summary>历史订单（{history.length}）</summary>
      {separate.length>0 && <details><summary data-cut-entry="left.sfx.separate">历史分轨（{separate.length}）</summary>
        {separate.map(o=><div key={o.requestId}>
          {o.settled==null?"处理中":"实扣 "+o.settled/1e6+" 积分"}
          {!o.jobId && o.settled==null && <button onClick={()=>recover(o)}>查原单</button>}
          {o.error && <small>{o.error}</small>}
          {o.outputs?.map(out=><button key={out.mediaId} onClick={()=>preview(mediaUrl(pid,out.mediaId))}>
            {playing===mediaUrl(pid,out.mediaId)?"停止":"试听"} · {out.name}
          </button>)}
        </div>)}
      </details>}
      {history.filter(o=>o.mode!=="separate").map(o=><div key={o.requestId}>
        {labels[o.mode]} · {o.settled==null ? "处理中" : "实扣 "+o.settled/1e6+" 积分"}
        {o.error && <small>{o.error}</small>}
        {!o.jobId && o.settled==null && <button onClick={()=>recover(o)}>查原单</button>}
        {o.outputs?.map(out=><button key={out.mediaId} onClick={()=>preview(mediaUrl(pid,out.mediaId))}>
          {playing===mediaUrl(pid,out.mediaId)?"停止":"试听"} · {out.name}
        </button>)}
      </div>)}
    </details>}
    {catalog.release && cloud.loggedIn && cloud.user?.id &&
      <details className="sound-archive" onToggle={e=>setShowArchive(e.currentTarget.open)}>
        <summary>已确认任务</summary>
        {showArchive && <ConfirmedTasks api={api} owner={cloud.user.id} projectId={pid} project={p} catalog={catalog}/>}
      </details>}
  </>;
}
