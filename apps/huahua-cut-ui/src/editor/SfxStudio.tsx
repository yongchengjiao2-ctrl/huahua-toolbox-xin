import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, mediaUrl, musicUrl, thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import { ConfirmedTasks, PlanConfirmation } from "./PublishedPlans";
import type { AICatalog, CloudState, MusicItem, Project, Op, HistoryInfo } from "@/lib/types";
import { srcAt } from "./anim";
import "./SfxStudio.css";
import {SoundDesign, type DesignMeta, type DesignQuote} from "./SoundDesign";
import { SoundAutomation } from "./SoundAutomation";

import { Mic, Wind, Music, Footprints, Sparkles } from "lucide-react";

const layers = [
  {name:"人声", icon:Mic, hint:"呼吸、惊叹等非语言反应"},
  {name:"环境声", icon:Wind, hint:"风雨、街道与空间底噪"},
  {name:"音乐", icon:Music, hint:"随剧情情绪变化的背景配乐"},
  {name:"拟音", icon:Footprints, hint:"动作同步的脚步、衣料和物体接触声"},
  {name:"特殊音效", icon:Sparkles, hint:"转场、冲击和超自然效果"},
];
const labels = { text: "文字生成", video: "视频拟音", separate: "音频分轨" };
type Mode = keyof typeof labels;
type Output = { name: string; mediaId: string; durationUs: number };
type Quote = { teamId?: string; quoteId: string; maxMicros: number; estimatedMicros: number; expires: number; key: string };
export type Order = {
  design?: DesignMeta;
  requestId: string; jobId?: string; max: number; settled?: number; error?: string;
  outputs?: Output[]; targetUs: number; durationUs: number; tracks: number; mode: Mode;
  anchor: string; eventId?: string;
};
type Row = {
  eventId: string; targetUs: number; query: string; reason: string;
  items: MusicItem[]; choice: string; checked: boolean;
};
const unit = 1_000_000;
const seconds = (us: number) => us / unit;
const micros = (v: string) => Math.round(Number(v) * unit);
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
      (o.settled != null && !valid(o.settled)))) throw Error("订单记录异常，请核对预算");
  return list;
}
function totals(list: Order[]) {
  return list.reduce((s, o) => {
    if (o.settled == null) s.held += o.max;
    else s.spent += o.settled;
    return s;
  }, { held: 0, spent: 0 });
}

function PublishedSound({ catalog, project, owner }: { catalog: AICatalog; project: Project; owner?: string }) {
  const [text, setText] = useState("");
  const release = catalog.release;
  if (!release) return null;
  const authorized = owner && catalog.configOwner === owner && !release.restricted;
  const plans = authorized && release.version ? release.plans.filter(plan =>
    plan.featureId === "cut.sfx.text" && plan.rates.length > 0 &&
    plan.rates.every(step => step.featureId === "cut.sfx.text")) : [];
  // Match cutjob.Input.Duration, including the source-only project fallback.
  let duration = 0;
  for (const track of project.tracks) {
    for (const c of track.clips || []) duration = Math.max(duration, c.startUs + c.durationUs);
  }
  if (!duration) duration = project.media.reduce((sum, m) => sum + (m.durationUs || 0), 0);
  const instruction = text.trim();
  const blocked = !authorized ? "请登录并同步当前账号的方案" :
    catalog.configOffline || catalog.billingLocked ? "离线或计费锁定，暂不能报价" :
    !release.version ? "正在同步发布清单…" : !plans.length ? "当前版本暂无兼容的文字音效方案" :
    !(duration >= unit / 10 && duration <= 60 * unit) ? "文字音效需要 0.1 至 60 秒的项目" : "";
  return <section className="sfx-studio" aria-label="已发布文字音效" onKeyDown={e => e.stopPropagation()}>
    <div className="sfx-scroll picture-studio">
      <div className="picture-head"><strong>文字音效 · 版本 {release.revision || "—"}</strong>
        <button onClick={() => useCut.getState().refreshCatalog(true)}>刷新方案</button></div>
      {owner && <ConfirmedTasks api={api} owner={owner} projectId={project.id} project={project} catalog={catalog} />}
      {!!plans.length && <>
        <small>执行时发送本次描述和素材、片段的编号、类型与时间，不发送剧本或音视频。确认应用后从时间线起点落轨。</small>
        <div className="sound-brief">
          <label htmlFor="published-sfx">音效描述</label>
          <textarea id="published-sfx" rows={3} maxLength={4000} placeholder="雨声渐弱，脚步由远及近…"
            value={text} onChange={e => setText(e.target.value)} />
        </div>
        <small>按整个项目 {seconds(duration)} 秒报价，空时间线按素材总时长。按方案全部步骤从个人钱包计费，不沿用旧版预算。</small>
      </>}
      {blocked && <p role="status">{blocked}</p>}
      {plans.map(plan => {
        const turn = { instruction, owner: owner || "", projectId: project.id, revision: project.rev, hash: plan.hash };
        return <details key={plan.hash} data-feature-id={plan.featureId} data-plan-id={plan.planId}>
          <summary style={{ cursor: "pointer" }}>{plan.name} · {plan.planName}</summary>
          <small>{plan.summary}</small>
          <div>参考价 · {plan.rates.map(r => r.micros / unit + " 积分/" + r.unit).join(" + ")}</div>
          {!blocked && (instruction ?
            <PlanConfirmation key={JSON.stringify([release.version, turn])} api={api} projectId={project.id}
              owner={owner} hash={plan.hash} turn={turn} disabled={!!blocked}
              onConfirmed={() => setText(current => current.trim() === instruction ? "" : current)} />
            : <small>请输入音效描述后报价</small>)}
        </details>;
      })}
    </div>
  </section>;
}

type Workspace = {design?:boolean;local:boolean; library:React.ReactNode};
export function SfxStudio(props:Workspace) {
  const p = useCut(s => s.project);
  const cloud = useCut(s => s.cloud);
  const account = owner(cloud);
  const catalog = useCut(s => s.catalog);
  if (!props.local && !catalog) return <small>正在同步音效服务…</small>;
  return p ? <Studio {...props} key={JSON.stringify([p.id, account, !!catalog?.release])} p={p} account={account} /> : null;
}

function Studio({ p, account, local, library, design }: Workspace & { p: Project; account: string }) {
  const pid = p.id;
  const ledger = "cut.sfx." + JSON.stringify([pid, account]);
  const cloud = useCut(s => s.cloud);
  const catalog = useCut(s => s.catalog);
  const selection = useCut(s => s.selection);
  const managed = !!catalog?.release;
  const available = managed ? [] : catalog?.capabilities?.find(c => c.id === "sfx")?.services || [];
  const [orders, setOrders] = useState<Order[]>([]);
  const [budget, setBudget] = useState("");
  const [storageError, setStorageError] = useState("");
  const [workspace, setWorkspace] = useState("");
  const [quick, setQuick] = useState(!managed);
  const [sounds, setSounds] = useState(["环境声","拟音"]);
  const [notes, setNotes] = useState("");
  const [mode, setMode] = useState<Mode>(managed ? "text" : "video");
  const services = available.filter(s => s.available && "mode" in s && s.mode === mode);
  const [serviceId, setService] = useState("");
  const [prompt, setPrompt] = useState("");
  const [manualLength, setLength] = useState("4");
  const [offset, setOffset] = useState("0");
  const [tracks, setTracks] = useState(2);
  const [audioId, setAudio] = useState("");
  const [target, setTarget] = useState(() => Math.round(useCut.getState().playheadUs));
  const [eventId, setEvent] = useState("");
  const [quote, setQuote] = useState<Quote>();
  const [consent, setConsent] = useState(false);
  const [busy, setBusy] = useState("");
  const [notice, setNotice] = useState("");
  const [rows, setRows] = useState<Row[]>([]);
  const [planAnchor, setPlanAnchor] = useState("");
  const [relocated, setRelocated] = useState<Record<string, number>>({});
  const [picked, setPicked] = useState<string[]>([]);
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
    setPicked([]);
    setRelocated({});
    setEvent("");
  }, [anchor]);
  useEffect(() => {
    const refresh = () => {
      try {
        setOrders(readOrders(ledger));
        setBudget(localStorage.getItem(ledger + ".budget") || "");
        setStorageError("");
      } catch { setStorageError("无法读取本地订单，请核对预算"); }
    };
    const onStorage = (e: StorageEvent) => {
      if (!e.key || e.key === ledger || e.key === ledger + ".budget") refresh();
    };
    refresh();
    window.addEventListener("storage", onStorage);
    window.addEventListener("cut-sfx-orders", refresh);
    return () => {
      window.removeEventListener("storage", onStorage);
      window.removeEventListener("cut-sfx-orders", refresh);
    };
  }, [ledger]);
  const clip = selection.length === 1 ? p.tracks.filter(t => t.kind === "video" && !t.hidden || t.kind === "audio").flatMap(t => t.clips || []).find(c => c.id === selection[0]) : undefined;
  const video = clip?.kind === "video" ? p.media.find(m => m.id === clip?.mediaId && m.kind === "video") : undefined;
  const source = mode === "video" ? video : mode === "separate" ? p.media.find(m => m.id === audioId && m.kind === "audio") : undefined;
  const videos = p.tracks.filter(t => t.kind === "video" && !t.hidden)
    .flatMap(t => t.clips || []).filter(c => c.kind === "video" && c.durationUs > 0);
  const selectedVideos = videos.filter(c => selection.includes(c.id));
  const scope = selectedVideos.length ? selectedVideos : videos;
  const first = scope.reduce((n,c) => Math.min(n,c.startUs), scope[0]?.startUs || 0);
  const last = scope.reduce((n,c) => Math.max(n,c.startUs+c.durationUs), 0);
  const cursor = useCut(s => Math.round(s.playheadUs));
  const startUs = quick ? last-first > 60*unit ? Math.max(first,Math.min(cursor,last-60*unit)) : first
    : mode === "video" ? micros(offset) : target;
  const durationUs = quick ? Math.min(60*unit,last-startUs) : micros(manualLength);
  const length = quick ? String(seconds(durationUs)) : manualLength;
  const chosenLayers = layers.filter(l => sounds.includes(l.name));
  const excluded = layers.filter(l => !sounds.includes(l.name)).map(l => l.name);
  const direction = "按无声视频的镜头、情绪和动作时点设计声音，随画面变化，不重复循环。仅生成：" +
    chosenLayers.map(l => l.name+"（"+l.hint+"）").join("、") + "。不生成对白或旁白。" +
    (excluded.length ? "排除："+excluded.join("、")+"。" : "") + notes.trim();
  const endUs = startUs + durationUs;
  const destination = startUs;
  const service = quick ? (services.find(s => s.default) || services[0]) : services.find(s => s.id === serviceId);
  const body = { projectId: pid, rev: p.rev, serviceId: service?.id || "", mode, prompt: quick ? direction : prompt.trim(), durationUs,
    tracks: mode === "separate" ? tracks : 1, startUs, mediaId: mode === "separate" ? audioId : undefined };
  const key = JSON.stringify([body, service, catalog?.version, destination, eventId, selection, anchor]);
  const latest = useRef(key);
  const cap = micros(budget);
  const { spent, held } = totals(orders);
  const remaining = cap - spent - held;
  const problem = (quick && !sounds.length ? "请至少选一类声音" :
    quick && !scope.some(c => c.startUs < endUs && c.startUs+c.durationUs > startUs) ? "请先在时间线添加可见视频" :
    quick && durationUs < 4*unit ? "选区至少 4 秒，取消片段选择可使用整段画面" :
    catalog?.billingLocked ? "后台计费已锁定，未上传、未扣费" : "") || storageError || (!navigator.locks ? "当前环境不支持安全预算锁" : "") || (!account ? "请先同步花花工具箱账号" : !services.length ? "未配置可用音效服务" :
    !service ? "请选择对应模式的服务" : !valid(durationUs) || durationUs < 100000 || durationUs > 60 * unit ? "时长须在 0.1 至 60 秒之间" :
    !body.prompt ? "请输入音效描述或分轨要求" :
    mode === "video" && durationUs < 4 * unit ? "视频拟音至少需要 4 秒选区" :
    mode === "separate" && durationUs < 2 * unit ? "音频分轨至少需要 2 秒素材" :
    mode === "separate" && (!source || durationUs > source.durationUs) ? "请选择音频并检查时长" :
    !quick && mode === "video" && (!video || !clip || !offset || !valid(startUs) ||
      startUs < clip.startUs || endUs > clip.startUs + clip.durationUs) ? "请将选区限制在所选可见视频片段内" : "");
  useEffect(() => setConsent(false), [budget]);
  const canPay = !!hash && quote && !problem && key === quote.key && valid(cap) && !!budget && remaining >= quote.maxMicros;

  useLayoutEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; audio.current?.pause(); };
  }, []);
  useLayoutEffect(() => {
    latest.current = key;
    setQuote(undefined);
    setConsent(false);
  }, [key]);
  useEffect(() => {
    if (!quote) return;
    const timer = window.setTimeout(() => {
      setQuote(undefined);
      setNotice("报价已过期，请重新询价");
    }, Math.max(0, quote.expires - Date.now()));
    return () => clearTimeout(timer);
  }, [quote]);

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
        throw Error("暂未查到原单，已保留预算预占。请稍后查原单，勿重复生成");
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

  function checkInput() {
    if (managed || useCut.getState().catalog?.release) throw Error(changed);
    if (problem || current().rev !== p.rev || anchorOf(current()) !== anchor || latest.current !== key ||
      useCut.getState().catalog !== catalog || useCut.getState().selection !== selection) throw Error(problem || changed);
  }
  async function ask() {
    checkInput();
    setConsent(false);
    setQuote(undefined);
    const q = await api.sfxQuote(body);
    checkInput();
    const time = Number(q.expiresAt);
    const expires = Number.isFinite(time) ? time * (time < 1e12 ? 1000 : 1) : Date.parse(q.expiresAt);
    if (!q.quoteId || !valid(q.maxMicros) || !valid(q.estimatedMicros) || q.estimatedMicros > q.maxMicros ||
        !Number.isFinite(expires) || expires <= Date.now()) throw Error("报价无效或已过期");
    setQuote({ ...q, expires, key });
  }
  async function submit() {
    if (!quote || !consent || !canPay) return;
    checkInput();
    const fresh = await api.cloud();
    checkInput();
    if (owner(fresh) !== account || Date.now() >= quote.expires) throw Error("账号变化或报价过期，请重新询价");
    // 同源窗口共用一把锁。先写预占再发请求，网络等待期间释放锁。
    const { order, response } = await navigator.locks.request(ledger, () => {
      checkInput();
      const sums = totals(readOrders(ledger));
      if (localStorage.getItem(ledger + ".budget") !== budget ||
          sums.spent + sums.held + quote.maxMicros > cap) throw Error("预算变化或剩余不足");
      if (Date.now() >= quote.expires) throw Error("报价已过期");
      const order: Order = { requestId: crypto.randomUUID(), max: quote.maxMicros, targetUs: destination,
        durationUs, tracks: body.tracks, mode, anchor: hash, eventId };
      save(order);
      setQuote(undefined);
      setConsent(false);
      const response = api.sfxJob({ ...body, quoteId: quote.quoteId, requestId: order.requestId });
      return { order, response };
    });
    await receive(order, await response);
  }

  function edit(row: Row, patch: Partial<Row>) {
    setRows(list => list.map(r => r.eventId === row.eventId ? { ...r, ...patch } : r));
  }
  async function search(row: Row) {
    if (!row.query.trim()) return;
    const result = await api.music(row.query.trim(), "音效", 1);
    current();
    const items = (result.items || []).filter(m => m.kind === "音效").slice(0, 3);
    edit(row, { items, choice: items[0]?.id || "", checked: false });
  }
  async function plan() {
    const { events } = await api.sfxPlan(pid);
    if (anchorOf(current()) !== anchor) throw Error(changed);
    const list = [...new Map((events || []).map(e => [e.eventId, e])).values()]
      .filter(e => e.eventId && valid(e.targetUs))
      .map(e => ({ ...e, items: [], choice: "", checked: false }));
    setRows(list);
    setPlanAnchor(anchor);
    if (!list.length) setNotice("没有待配音效的事件");
    for (const row of list) {
      if (anchorOf(current()) !== anchor) throw Error(changed);
      await search(row);
    }
  }
  const selected = rows.filter(r => r.checked && r.choice);
  const [woosh, setWoosh] = useState(false);
  const [localAudio, setLocalAudio] = useState<Order[]>([]);
  useEffect(() => {
    setLocalAudio([]);
    if(design)return;
    api.sound<{available: boolean}>("/api/cut/sfx/woosh").then(v => setWoosh(v.available)).catch(() => setWoosh(false));
  }, [pid,design]);
  async function makeLocal() {
    const r = await api.sound<{project: Project; history: HistoryInfo; outputs: Output[]}>("/api/cut/sfx/woosh",
      {projectId: pid, prompt: prompt.trim(), durationUs});
    if (current().rev <= r.project.rev) useCut.setState({project:r.project, history:r.history});
    const id = r.outputs[0].mediaId;
    setLocalAudio(prev => [{requestId:id, max:0, outputs:r.outputs, targetUs:destination, durationUs,
      tracks:1, mode:"text" as const, anchor:hash, eventId}, ...prev]);
    setNotice("已导入工程。下方可试听、勾选并放入时间线。");
  }
  const candidates = [...localAudio, ...orders].flatMap(o => (o.outputs || []).map((out, i) => ({
    out, order: relocated[o.requestId] == null ? o : { ...o, anchor: hash, targetUs: relocated[o.requestId], eventId: "" }, id: o.requestId + "-" + i, event: o.eventId || "gen-" + o.requestId + "-" + i
  })));
  const chosen = candidates.filter(c => picked.includes(c.id));
  async function place(library: boolean) {
    const batch = library ? selected.map(r => ({ eventId: r.eventId, targetUs: r.targetUs, libraryId: r.choice,
      mediaId: "", durationUs: 0, jobId: "" })) : chosen.map(({ out, order, event }) => ({
        mediaId: out.mediaId, targetUs: order.targetUs, durationUs: Math.min(out.durationUs, order.durationUs),
        eventId: event, jobId: order.jobId, libraryId: ""
      }));
    if (!batch.length || new Set(batch.map(b => b.eventId)).size !== batch.length) throw Error("每个事件只能选一个候选");
    if (library ? planAnchor !== anchor : chosen.some(c => !hash || c.order.anchor !== hash)) throw Error(changed);
    const check = () => { if (anchorOf(current()) !== anchor) throw Error(changed); };
    check();
    for (const item of batch) {
      if (item.libraryId) {
        const media = await api.musicImport(pid, item.libraryId);
        check();
        item.mediaId = media.id;
        item.durationUs = media.durationUs;
      }
    }
    const { project } = await api.project(pid);
    check();
    if (project.id !== pid || anchorOf(project) !== anchor || project.rev < current().rev) throw Error(changed);
    const ops: Op[] = batch.map(item => {
      const m = project.media.find(m => m.id === item.mediaId);
      if (!m || m.kind !== "audio" || !(item.durationUs > 0 && item.durationUs <= m.durationUs)) throw Error("素材缺失或时长异常");
      return { type: "place_sfx", args: { ...item, inUs: 0, syncUs: 0, volume: 1 } };
    });
    const reply = await api.sfxOps(pid, ops, "应用音效 × " + ops.length, project.rev);
    if (reply.project.id === pid && current().rev <= reply.project.rev)
      useCut.setState({ project: reply.project, history: reply.history });
    setPicked([]);
    setRows([]);
    setRelocated({});
    setEvent("");
    setNotice("已落轨，可整组撤销");
  }
  function switchMode(next: Mode) {
    setQuick(false);
    setMode(next);
    setEvent("");
    setService("");
    setOffset(next === "video" && clip ? String(seconds(clip.startUs)) : "0");
    if (next === "video" && clip) setLength(String(seconds(clip.durationUs)));
    if (next === "separate" && clip && p.media.some(m => m.id === clip.mediaId && m.kind === "audio")) {
      setAudio(clip.mediaId!);
      setOffset("0");
      setLength(String(seconds(clip.durationUs)));
      setTarget(clip.startUs);
    }
  }
  function listen(url: string) {
    return <button type="button" onClick={() => preview(url)}>{playing === url ? "停止" : "试听"}</button>;
  }
  const frame = scope.find(c => c.startUs <= startUs && c.startUs+c.durationUs>startUs);
  const studio = useRef<HTMLDivElement>(null);
  const [progress,setProgress]=useState("");
  async function dispatchBatch(group:DesignQuote,meta:DesignMeta) {
    const check=()=>{
      const c=useCut.getState().catalog;
      if (!hash || !account || !navigator.locks || storageError || !budget || !valid(cap) ||
          current().rev!==p.rev || anchorOf(current())!==anchor || !c || c.billingLocked || c.configOffline ||
          c.version!==catalog?.version || (c.release ? c.release.restricted || c.configOwner!==useCut.getState().cloud.user?.id ||
          !c.release.plans.some(plan=>plan.hash===group.lines[0].input.serviceId && plan.featureId==="cut.sfx."+group.lines[0].input.mode)
          : !c.capabilities.find(x=>x.id==="sfx")?.services.some(s=>s.id===group.lines[0].input.serviceId && s.available && s.cloud)))
        throw Error("账号、工程或配置变化，请重新核对");
    };
    check();
    if(owner(await api.cloud())!==account)throw Error(changed);
    try {
      for(const [i,line] of group.lines.entries()){
        setProgress("提交 "+(i+1)+"/"+group.lines.length+" · "+line.label);
        const {order,response}=await navigator.locks.request(ledger,()=>{
          check();
          const sums=totals(readOrders(ledger));
          if(localStorage.getItem(ledger+".budget")!==budget || sums.spent+sums.held+group.lines.slice(i).reduce((v,l)=>v+l.quote.maxMicros,0)>cap)
            throw Error("预算变化或余额不足，剩余任务未提交");
          if(Date.now()>=group.expiry)throw Error("报价到期，剩余任务未提交");
          const eventId=meta.slot || "design-"+crypto.randomUUID();
          const order:Order={requestId:crypto.randomUUID(),max:line.quote.maxMicros,targetUs:line.input.startUs,
            durationUs:line.input.durationUs,tracks:1,mode:line.input.mode,anchor:hash,eventId,
            design:{...meta,label:line.label,slot:eventId}};
          save(order);
          return {order,response:api.sfxJob({...line.input,requestId:order.requestId})};
        });
        await receive(order,await response);
      }
    } finally { setProgress(""); }
  }
  if(design && !local && catalog)return <SoundDesign {...{p,account,catalog,orders,budget,remaining,hash,current,run,recover}}
    busy={progress||busy} notice={notice||storageError} submit={dispatchBatch}
    setBudget={v=>{try{localStorage.setItem(ledger+".budget",v);setBudget(v)}catch{setStorageError("预算无法保存")}}}
    />;

  return <>
    {!local && managed && <PublishedSound catalog={catalog} project={p} owner={cloud.loggedIn ? cloud.user?.id : undefined} />}
    <div hidden={!!workspace || local} ref={studio} className="sfx-studio" onKeyDown={e => e.stopPropagation()}>
    <div className="sfx-scroll picture-studio">
      {managed ? <strong>本机音效与历史订单</strong> : <div className="picture-head">
        {quick ? <div className="picture-source">
          {frame?.mediaId && <img alt="" src={thumbUrl(pid,frame.mediaId,srcAt(frame,startUs-frame.startUs))}/>}
          <div><strong>{scope.length ? selectedVideos.length ? "已选画面" : "时间线画面" : "等待画面"}</strong>
          <small>{scope.length ? seconds(startUs).toFixed(1)+" – "+seconds(endUs).toFixed(1)+" 秒"+(last-first>60*unit?" · 随播放头":"") : "将视频放入主轨"}</small></div>
        </div> : <strong>音效工作室</strong>}
        <button disabled={!!busy} onClick={() => {switchMode(quick ? "text" : "video"); setQuick(!quick);setNotice("");}}>
          {quick ? "更多工具" : "返回"}</button></div>}
      <div role="status">{busy || notice}</div>
      <fieldset disabled={!!busy}>
        {quick ? <>
          <small>按所选画面生成一条混音，保留原声。先选声音，再写要求。</small>
          <div className="layer-label">声音类型 <span>可多选</span>
            <button onClick={()=>setSounds(sounds.length===layers.length?[]:layers.map(l=>l.name))}>{sounds.length===layers.length?"清空":"全选"}</button></div>
          <div className="picture-grid">
            {layers.map(({name,icon:Icon,hint}) => <button key={name} title={hint} aria-pressed={sounds.includes(name)}
              onClick={() => setSounds(prev => prev.includes(name) ? prev.filter(x => x !== name) : [...prev,name])}>
              <Icon size={14}/>{name}
            </button>)}
          </div>
          <div className="sound-brief">
            <label htmlFor="sound-notes">描述声音 <span>{notes.length}/320</span></label>
            <textarea id="sound-notes" rows={2} maxLength={320} placeholder="雨声渐弱，脚步由远及近…" value={notes} onChange={e => setNotes(e.target.value)} />
            <div>{["紧张追逐","温柔克制","悬疑留白"].map(style=><button key={style} aria-pressed={notes.includes(style)}
              onClick={()=>setNotes(n=>n.includes(style)?n.replace(style,"").trim():[n,style].filter(Boolean).join(" ").slice(0,320))}>{style}</button>)}</div>
          </div>
          <button className="picture-go" disabled={!!problem} onClick={() => run("正在向后台询价", ask)}><Sparkles size={15}/>根据画面一键配音</button>
          {problem && <div className="picture-reason">{problem}</div>}
          <small>{service?.name || "后台 API"} · 确认报价后上传无声画面。{sounds.includes("人声") && "人声仅含呼吸、惊叹等反应。"}{sounds.includes("音乐") && "独立音乐片段请用「本机库 → 分段配乐」。"}</small>
        </> : <>
        {!managed && <>
        <div className="sfx-studio-line">{(Object.keys(labels) as Mode[]).map(m =>
          <button data-cut-entry={"left.sfx." + m} key={m} aria-pressed={mode === m} onClick={() => switchMode(m)}>{labels[m]}</button>)}</div>
        <small>{mode==="text" ? "填写音效描述和时长，取播放头为落点。可选本机 Woosh 或云端服务。" : mode==="video" ? "选中一个视频片段，设置起点和时长，按指定范围生成拟音。" : "选择工程音频和输出轨数，描述需提取的人声、伴奏等声部。"}</small>
        <select aria-label="云端服务" value={serviceId} onChange={e => setService(e.target.value)}>
          <option value="">选择{labels[mode]}服务</option>
          {services.map(s => <option key={s.id} value={s.id}>{s.name} · {s.id}</option>)}
        </select>
        </>}
        {(!managed || woosh) && <>
        <textarea placeholder={mode === "text" ? "描述声音，例如厚木门关上，无音乐" : "补充描述（可选）"}
          value={prompt} onChange={e => setPrompt(e.target.value)} />
        {mode === "video" && <div>{video && clip ? video.name + " · 时间线 " + seconds(clip.startUs) + " 至 " +
          seconds(clip.startUs + clip.durationUs) + " 秒" : "请在时间线单选一个视频片段"}</div>}
        {mode === "separate" && <>
          <select aria-label="分轨源音频" value={audioId} onChange={e => { setAudio(e.target.value); setOffset("0"); }}>
            <option value="">选择工程音频（从文件开头读取）</option>
            {p.media.filter(m => m.kind === "audio").map(m => <option key={m.id} value={m.id}>{m.name} · {seconds(m.durationUs)} 秒</option>)}
          </select>
          <label>输出轨数 <select value={tracks} onChange={e => setTracks(Number(e.target.value))}>
            {[1,2,3,4,5,6].map(n => <option key={n}>{n}</option>)}</select> · {seconds(durationUs * tracks)} 轨秒</label>
        </>}
        <div className="sfx-studio-line">
          {mode === "video" && <label>时间线起点（秒）<input type="number" min="0" step=".01" value={offset} onChange={e => setOffset(e.target.value)} /></label>}
          <label>时长（秒）<input type="number" min="0" step=".1" value={length} onChange={e => setLength(e.target.value)} /></label>
        </div>
        {mode === "text" && woosh && <>
          <button disabled={!hash || !prompt.trim() || !valid(durationUs) || durationUs < 100000 || durationUs > 5 * unit}
            data-cut-entry="left.woosh" onClick={() => run("本机 Woosh 正在生成，请稍候…", makeLocal)}>本机 Woosh 生成并导入</button>
          <small>离线 · 不扣积分 · 0.1–5 秒 · 推荐英文描述 · 开放权重限非商业用途</small>
        </>}
        <div className="sfx-studio-line">{eventId ? "事件" : "落点"} {seconds(destination)} 秒
          {mode !== "video" && <button onClick={() => { setTarget(Math.round(useCut.getState().playheadUs)); setEvent(""); }}>取播放头</button>}
        </div>
        {mode === "video" && video && clip && !problem && <><small>源片首尾参考 · 将上传选区内所有可见视频轨的无声合成画面</small><div className="sfx-frames">
          <img alt="源片选区首帧" src={thumbUrl(pid, video.id, srcAt(clip, startUs - clip.startUs))} />
          <img alt="源片选区尾帧" src={thumbUrl(pid, video.id, srcAt(clip, Math.max(startUs, endUs - Math.ceil(unit / p.fps)) - clip.startUs))} />
        </div></>}
        </>}
        </>}
        {!managed && <>
        {(!quick || !!quote && !problem) && <>
        <label>本机当前账号工程预算（积分）<input type="number" min="0" step="0.01" placeholder="未设限额，暂不可生成" value={budget}
          onChange={e => { try { localStorage.setItem(ledger + ".budget", e.target.value); setBudget(e.target.value); } catch { setStorageError("预算无法保存"); } }} /></label>
        <div>已结 {seconds(spent)} · 预占 {seconds(held)}{budget && valid(cap) ? " · 可用 " + seconds(remaining) : ""}</div>
        </>}
        {!quick && (problem ? <small>{problem}</small> : <button onClick={() => run("询价中", ask)}>查看报价</button>)}
        {quote && quote.key === key && <section>
          <strong>{labels[mode]} · {service?.name} · {cloud.user?.username} · {quote.teamId ? "团队账户 " + quote.teamId : "个人账户"}</strong>
          <div>{mode === "text" ? "仅发送文字" : "上传" + (mode === "video" ? "所有可见视频轨的无声合成画面 " + seconds(startUs) + "–" + seconds(endUs) : source?.name + " 音频 0–" + length) + " 秒及描述"} · {length} 秒 × {body.tracks} 轨</div>
          <div>预计 {seconds(quote.estimatedMicros)} · 最高 {seconds(quote.maxMicros)} 积分</div>
          <small>有效至 {new Date(quote.expires).toLocaleTimeString()} · 云端保留期限请向服务方确认</small>
          {canPay ? <label><input type="checkbox" checked={consent} onChange={e => setConsent(e.target.checked)} />授权本次发送并按报价扣费</label> : <small>预算不足或未设置</small>}
          <div className="sfx-studio-line">
            <button disabled={!canPay || !consent} onClick={() => run("正在提交", submit)}>确认生成</button>
            <button onClick={() => setQuote(undefined)}>取消</button>
          </div>
        </section>}

        </>}
        {orders.map(o => <small key={o.requestId} title={o.jobId || o.requestId}>
          {labels[o.mode]} · {o.settled == null ? (o.jobId ? "处理中" : "提交待核对，请勿重复生成 " + o.requestId) : "实扣 " + seconds(o.settled)}
          {o.settled == null && !o.jobId && <button type="button" onClick={() => recover(o)}>查原单</button>}
          {o.error && " · " + o.error}</small>)}
        {candidates.map(({ id, out, order }) => <div className="sfx-studio-line" key={id}>
          <label><input type="checkbox" checked={picked.includes(id)} disabled={order.anchor !== hash}
            onChange={e => setPicked(e.target.checked ? [...picked, id] : picked.filter(v => v !== id))} />
            {out.name} · {seconds(out.durationUs)} 秒 → {seconds(order.targetUs)} 秒
            {out.durationUs > order.durationUs && "（落轨裁尾）"}
            {out.durationUs < order.durationUs && "（短于选区）"}
            {order.anchor !== hash && "（时间线已变化）"}</label>
          {listen(mediaUrl(pid, out.mediaId))}
          {hash && order.anchor !== hash && <button onClick={() => {
            setRelocated({ ...relocated, [order.requestId]: Math.round(useCut.getState().playheadUs) });
            setPicked([]);
          }}>整单重新定位到播放头</button>}
          {!managed && <button onClick={() => {
            switchMode("separate"); setAudio(out.mediaId); setOffset("0");
            setLength(String(seconds(out.durationUs))); setTarget(order.targetUs);
          }}>分轨</button>}
        </div>)}
        {candidates.length > 0 && <button disabled={!chosen.length || chosen.some(c => c.order.anchor !== hash)}
          onClick={() => run("落轨中", () => place(false))}>确认候选落轨（{chosen.length}）</button>}
        {!quick && <button onClick={() => run("正在匹配音效库", plan)}>搜索自配本地索引</button>}
        {rows.length > 0 && planAnchor !== anchor && <small>时间线已变化，请重新搜索</small>}
        {rows.map(r => <section key={r.eventId}>
          <small>{seconds(r.targetUs)} 秒 · {r.reason}</small>
          <div className="sfx-studio-line">
            <input aria-label="事件关键词" value={r.query} onChange={e => edit(r, { query: e.target.value, items: [], choice: "", checked: false })} />
            <button disabled={!r.query.trim()} onClick={() => run("搜索中", () => search(r))}>搜索</button>
            {(!managed || woosh) && <button disabled={!r.query.trim() || planAnchor !== anchor} onClick={() => {
              switchMode("text"); setPrompt(r.query); setTarget(r.targetUs); setEvent(r.eventId);
            }}>填入生成区</button>}
          </div>
          {r.items.length ? <div className="sfx-studio-line">
            <label><input type="checkbox" checked={r.checked} onChange={e => edit(r, { checked: e.target.checked })} />采用</label>
            <select aria-label="音效库候选" value={r.choice} onChange={e => edit(r, { choice: e.target.value, checked: false })}>
              {r.items.map(m => <option key={m.id} value={m.id}>{m.name}</option>)}</select>
            {listen(musicUrl(r.choice))}
          </div> : <small>暂无匹配，可修改关键词</small>}
        </section>)}
        {!!rows.length && <button disabled={!selected.length || planAnchor !== anchor}
          onClick={() => run("正在导入并落轨", () => place(true))}>确认批量落轨（{selected.length}）</button>}
      </fieldset>
    </div>
  </div>
    {local && !workspace && (library || <small>支持本地或共享文件夹，含子文件夹。</small>)}
    {(!managed || local) && <SoundAutomation local={local} onTab={name=>{
      setWorkspace(name);
      audio.current?.pause();
      setPlaying("");
      setConsent(false);
      setQuote(undefined);
      if (!managed && !name && !quick) {switchMode("video");setQuick(true);}
    }} p={p} current={current} blocked={!!busy} generate={event => {
      switchMode("text");
      setPrompt(event.query);
      setTarget(event.targetUs);
      setEvent(event.eventId);
      setLength(String(Math.max(.1, Math.min(60, seconds(event.durationUs || 4 * unit)))));
      if (studio.current) {
        studio.current.querySelector(".sfx-scroll")?.scrollTo(0, 0);
        studio.current.scrollIntoView({ block: "nearest" });
        studio.current.querySelector("textarea")?.focus();
      }
    }} />}
  </>;
}
