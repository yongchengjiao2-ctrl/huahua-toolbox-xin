import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { Check, CircleAlert, CircleCheck, CornerUpLeft, Library as LibraryIcon, LogIn, Pause, Play, Plus, RefreshCw, Sparkles, Split, Undo2, Volume2, VolumeX, Wallet, WifiOff } from "lucide-react";
import { createPortal } from "react-dom";
import { Popover, Seg } from "@hh/ui";
import { mediaUrl } from "@/lib/api";
import { livePlan, useCut } from "@/lib/store";
import type { Clip, Project, SoundDesignInfo, Track } from "@/lib/types";
import { MenuKeys } from "../ContextMenu";
import { clipSilent } from "../sound/clips";
import { type LocalJob, type Original, type QuoteInput, soundApi, SoundError, type Step } from "./api";
import { type AnyKind, isKind, KIND_ICONS, KIND_NAMES, kindColor, KINDS, type Kind, ORDER } from "./kinds";
import { type Action, type Config, estimate, kindOpen, kindRate, pts, rate } from "./price";
import { check, lenOf, type Range, secs, stampOf } from "./range";
import { RangeCard, SplitCard } from "./RangeCard";
import { boundOf, chosenKinds, currentClip, elsewhere, fetchQuote, isLive, keyOf, loadConfig, loadJobs, openSound, pickTab, quoteFresh, rangeOf, runningOn, sameRequest, setRange, submit, useQuote, useSound } from "./state";
import { More } from "./More";
import { PayAgain, Press } from "./Press";
import { Bars, usePeaks } from "./Wave";

const tint = (k: AnyKind) => ({ "--c": kindColor(k) }) as React.CSSProperties;
const toast = (e: unknown) => useCut.getState().toast((e as Error).message, "err");

function KindGrid({ action, config, picked, onPick }: { action: Action; config?: Config; picked: Kind[]; onPick: (k: Kind[]) => void }) {
  const open = KINDS.filter((k) => kindOpen(config, k, action)), all = open.length > 0 && open.every((k) => picked.includes(k));
  return (
    <div className="snd-kinds">
      {KINDS.map((k) => {
        const Icon = KIND_ICONS[k], ok = open.includes(k), on = ok && picked.includes(k), micros = action === "split" ? config?.splitMicros : kindRate(config, k);
        return (
          <button key={k} type="button" className="snd-k" style={tint(k)} aria-pressed={on} disabled={!ok} data-kind={k} title={`${KIND_NAMES[k]} · ${!config ? "读取中" : !ok ? "未开放" : micros === 0 ? "免费" : `${rate(micros!)} 积分/秒`}`} onClick={() => onPick(KINDS.filter((x) => (x === k ? !on : picked.includes(x))))}>
            <span className="t"><Icon /><b>{KIND_NAMES[k]}</b></span>
            <small>{!config ? "读取中" : !ok ? "未开放" : micros === 0 ? "免费" : `${rate(micros!)} 积分/秒`}</small>
            {ok && <span className="d"><Check /></span>}
          </button>
        );
      })}
      <button type="button" className="snd-k all" disabled={!open.length} onClick={() => onPick(all ? KINDS.filter((k) => picked.includes(k) && !open.includes(k)) : KINDS.filter((k) => open.includes(k) || picked.includes(k)))}>{all ? "清空" : "全选"}</button>
    </div>
  );
}

function Notice({ icon, text, children }: { icon: ReactNode; text: ReactNode; children?: ReactNode }) {
  return <div className="snd-tip" role="status">{icon}<span>{text}</span>{children}</div>;
}

/** 选片段、选类别、看价格、下单。声音设计和拆分声音共用 */
export function EditPanel({ p }: { p: Project }) {
  const s = useSound();
  const { config, tab, original, prompt } = s, action: Action = tab === "split" ? "split" : "design";
  useCut((c) => c.regions[p.id]); // 入出点变了要重画
  const locked = useCut((c) => !!livePlan(c));
  const range = rangeOf(p, s), kinds = chosenKinds(s), clip = currentClip(p, s);
  const min = (action === "split" ? config?.minSplitUs : config?.minDesignUs) ?? (action === "split" ? 2e6 : 4e6), max = config?.maxUs ?? 6e7;
  const trouble = check(range, min, max, boundOf(p, s));
  const guess = useMemo(() => (range ? estimate(config, action, kinds, lenOf(range)) : undefined), [config, action, kinds.join(), range?.startUs, range?.endUs]); // eslint-disable-line react-hooks/exhaustive-deps

  const usable = !!config?.loggedIn && config.online && config.open && (action === "design" || config.splitOpen);
  const again = p.soundDesigns?.find((d) => d.id === s.again);
  const input: QuoteInput | undefined = range && kinds.length && !trouble && (action === "design" || clip)
    ? { projectId: p.id, rev: p.rev, action, scope: action === "split" ? "clip" : s.scope, ...(action === "split" || s.scope === "clip" ? { clipId: clip?.id } : {}), startUs: range.startUs, endUs: range.endUs, kinds } : undefined;
  const key = input && config ? keyOf(input, config.version) : "";
  const q = useQuote(), quote = q.key === key ? q.quote : undefined;
  const latest = useRef({ input, key });
  latest.current = { input, key };
  useEffect(() => { // 停手以后核对一次
    if (!key || !usable || s.dragging || useQuote.getState().key === key && (useQuote.getState().quote || useQuote.getState().loading)) return;
    const t = window.setTimeout(() => { const l = latest.current; if (l.input && l.key === key) void fetchQuote(l.input, key); }, 260);
    return () => window.clearTimeout(t);
  }, [key, usable, s.dragging]);

  const shown = quote ? { ...quote } : guess, payable = shown?.payableMicros ?? 0, balance = config?.balanceMicros ?? 0;
  const short = usable && !!shown && payable > balance;
  const [busy, setBusy] = useState(false), [note, setNote] = useState("");
  const live = runningOn(s.jobs, p.id, action, range, again?.id), other = !!live && elsewhere(live), verb = action === "design" ? "生成" : "拆分";
  /** 点过以后价格涨了：停一下再确认新价格 */
  const [raised, setRaised] = useState(0), [asking, setAsking] = useState(0);
  const sending = useRef(false); // 同一帧里的两下点击也只算一次
  const newPrice = (micros: number) => { setRaised(micros); setNote(`价格更新为 ${pts(micros)} 积分，确认后再点一次`); };
  useEffect(() => { setRaised(0); setAsking(0); }, [kinds.join(), range?.startUs, range?.endUs, tab]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => setNote(""), [kinds.join(), range?.startUs, range?.endUs, tab]); // eslint-disable-line react-hooks/exhaustive-deps

  const go = async (twice = false) => {
    if (!input || sending.current) return;
    sending.current = true;
    setBusy(true);
    setNote("");
    const seen = payable; // 用户点的时候看到的价格
    try {
      let now = quote;
      if (!now || !quoteFresh(useQuote.getState(), key)) {
        now = await fetchQuote(input, key);
        if (!now) return; // 原因已经写在下面
        if (now.payableMicros !== seen) return newPrice(now.payableMicros);
      }
      const order = (q: NonNullable<typeof now>) => submit(q, { projectId: p.id, rev: useCut.getState().project?.rev ?? p.rev, prompt: action === "design" ? prompt.trim() : "", original: action === "design" ? original : "keep", ...(again ? { replaceDesignId: again.id } : {}), ...(twice ? { confirmDuplicate: true } : {}) });
      try { await order(now); }
      catch (e) { // 引擎重启过或放久了，旧报价没了：价格没变就悄悄换一份，用同一个请求编号接着下单
        if ((e as SoundError).code !== "quote_expired") throw e;
        const next = await fetchQuote(input, key);
        if (!next) return;
        if (next.payableMicros !== now.payableMicros) return newPrice(next.payableMicros);
        sameRequest(now, next);
        await order(next);
      }
    } catch (e) {
      const code = (e as SoundError).code;
      if (code === "same_running") { // 别的窗口、或刚才那一下已经下过单了：去看进度
        await loadJobs(p.id, true);
        useCut.getState().toast((e as Error).message, "info");
        const id = (e as SoundError).jobId;
        if (useSound.getState().jobs[id]) useSound.setState({ view: "run", viewTab: action, jobId: id });
        return;
      }
      setNote((e as Error).message);
      if (["price_changed", "quote_expired", "selection_changed", "insufficient"].includes(code)) {
        useQuote.setState({ key: "", quote: undefined });
        await loadConfig();
        if (code === "price_changed") { const next = await fetchQuote(input, key); if (next) newPrice(next.payableMicros); } // 当场拿到新价格，按新价格再确认一次
      }
      else if ((e as SoundError).status === 0) await loadJobs(p.id);
    } finally { sending.current = false; setBusy(false); }
  };
  const recharge = () => void soundApi.recharge().then(() => useCut.getState().toast("已在浏览器打开官网，充值后回到这里会自动刷新", "ok"), toast);

  const lineName = (id: string) => (id === "base" ? "基础" : KIND_NAMES[id as Kind] || id);
  return <>
    <div className="snd-body">
      {again && <Notice icon={<RefreshCw />} text={`再生成一版，写好后成为第 ${Math.max(...again.versions.map((v) => v.version)) + 1} 版`}><button type="button" onClick={() => useSound.setState({ view: "done", viewTab: again.action, designId: again.id, again: "" })}>返回</button></Notice>}
      {action === "design" ? <RangeCard p={p} range={range} /> : <SplitCard p={p} range={range} />}
      {trouble && range && <Notice icon={<CircleAlert />} text={trouble.why}>{trouble.fix
        ? <button type="button" onClick={() => setRange(p, trouble.fix!.range)}>{trouble.fix.label}</button>
        : <button type="button" onClick={() => (action === "design" && s.scope !== "all" ? useSound.setState({ scope: "all" }) : pickTab("local"))}>{action === "design" && s.scope !== "all" ? "选全片" : "从本机库找声音"}</button>}</Notice>}
      <section>
        <div className="snd-hd"><b>{action === "design" ? "生成哪些声音" : "拆成哪几条"}</b><span>{action === "design" ? "可多选" : config?.splitMicros ? `每条 ${rate(config.splitMicros)} 积分/秒` : "可多选"}</span></div>
        <KindGrid action={action} config={config} picked={action === "split" ? s.splitKinds : s.kinds} onPick={(v) => useSound.setState(action === "split" ? { splitKinds: v } : { kinds: v })} />
      </section>
      {action === "design" ? <>
        <div className="snd-row"><b>视频原声</b>
          <Seg<Original> block aria-label="视频原声" value={original} onChange={(v) => useSound.setState({ original: v })} options={[{ value: "keep", label: "保留" }, { value: "low", label: "压低" }, { value: "mute", label: "静音" }]} /></div>
        <section className="snd-ask">
          <div className="snd-hd"><b>额外要求</b><span>选填</span></div>
          <textarea className="snd-txt" aria-label="额外要求" maxLength={500} placeholder="如：雨越下越大，脚步由远到近，结尾一声雷" value={prompt} onKeyDown={(e) => e.stopPropagation()} onChange={(e) => useSound.setState({ prompt: e.target.value })} />
        </section>
      </> : <p className="snd-note">拆分只分开已有的声音，不会加新声音。原声保留，拆出的轨道默认静音。</p>}
    </div>
    <More />
    <div className="snd-pay">
      {!usable ? <Closed config={config} error={s.configError} action={action} /> : <>
        {live ? <div className="snd-live"><span title={other ? "换回原账号会自动继续" : undefined}>{other ? "另一个账号的任务没做完" : `这一段还在${verb}，做好会自动写入`}</span><button type="button" disabled={!input || busy || locked || short || !shown} title={short ? "余额不够再做一份" : undefined} onClick={() => setAsking(payable)}>{other ? `用现在的账号${verb}` : `另外再${verb}一份`}</button></div>
          : shown && !!shown.lines.length && <div className="snd-lines">{shown.lines.filter((l) => l.micros > 0 || l.id !== "base").map((l) => <span key={l.id} style={tint(isKind(l.id) ? l.id : "full")}><i />{lineName(l.id)} {pts(l.micros)}</span>)}</div>}
        <div className="snd-sum">
          <b data-total>{shown ? pts(payable) : "—"}</b>{other ? "积分，现在的账号付" : live ? "积分，另做一份的价格" : "积分"}
          {shown && shown.totalMicros > payable && <s title="会员折扣前">{pts(shown.totalMicros)}</s>}
          <span title={shown ? `余额 ${pts(balance)} 积分` : undefined}>余额 {pts(balance)}{shown && !live && ` · ${action === "design" ? "生成 " : ""}${shown.tracks} 条轨道`}</span>
        </div>
        {(note || (q.key === key && q.error)) && <p className="snd-warn" role="alert">{note || q.error}</p>}
        {live ? <Press id="watch" soft onPress={() => useSound.setState({ view: "run", viewTab: action, jobId: live.jobId })}>{other ? "这一段有别的账号在做 · 查看" : <><i className="snd-spin" />这一段正在{verb} · 查看进度</>}</Press>
          : short ? <Press id="recharge" onPress={recharge}><Wallet />去充值 · 还差 {pts(payable - balance)} 积分</Press>
          : <Press id={raised ? "order-new-price" : "order"} data-cut-entry={"left.sound." + action} disabled={!input || busy || locked} onPress={() => { setRaised(0); void go(); }}>
            {busy ? <><i className="snd-spin" />正在提交</> : locked ? "正在执行剪辑计划" : !range ? (action === "design" ? "先选一段画面" : "先选一段声音") : trouble ? trouble.why.split("，")[0] : !kinds.length ? (action === "design" ? "先选要生成的声音" : "先选要拆出的声音") : raised && shown ? <><Sparkles />按 {pts(payable)} 积分{verb}</> : action === "design" ? <><Sparkles />生成声音</> : <><Split />拆分声音</>}
          </Press>}
        {!!asking && createPortal(<PayAgain points={pts(asking)} name={verb} other={other} onNo={() => setAsking(0)} onYes={() => { setAsking(0); if (payable !== asking) return newPrice(payable); void go(true); }} />, document.body)}
      </>}
    </div>
  </>;
}

/** 没登录、没开放、离线：各说清楚原因和下一步 */
function Closed({ config, error, action }: { config?: Config; error: string; action: Action }) {
  const [busy, setBusy] = useState(false);
  const retry = () => { setBusy(true); void loadConfig().finally(() => setBusy(false)); };
  if (!config && !error) return <div className="snd-shut"><b>正在读取价格</b><span>稍等一下</span></div>;
  const [icon, title, text, btn] = !config ? [<CircleAlert />, "声音设计暂时用不了", error, "重试"]
    : !config.online ? [<WifiOff />, "现在离线", "声音设计要联网。连上以后回到这里会自动刷新", "重试"]
      : !config.loggedIn ? [<LogIn />, "还没登录", "请先在花花工具箱登录，再从工具箱打开花花剪辑", "我已登录，刷新"]
        : [<CircleAlert />, action === "split" && config.open ? "拆分声音还没开放" : "声音设计还没开放", (!config.open && config.reason) || "开放以后这里可以直接用", ""];
  return (
    <div className="snd-shut">
      <b>{icon}{title}</b><span>{text}</span>
      <div>
        {btn && <Press id="refresh" disabled={busy} onPress={retry}>{busy ? <i className="snd-spin" /> : <RefreshCw />}{btn}</Press>}
        <button type="button" className={btn ? "snd-go soft" : "snd-go"} onClick={() => pickTab("local")}><LibraryIcon />{btn ? "本机库" : "先用本机音效库 · 免费"}</button>
      </div>
    </div>
  );
}

const STEPS: [Step, string][] = [["read", "读取时间线"], ["generate", "生成同步配声"], ["split", "拆分声音"], ["mix", "智能混音"], ["write", "写入时间线"]];
export function RunPanel({ p, job }: { p: Project; job: LocalJob }) {
  const kinds = KINDS.filter((k) => job.kinds?.includes(k)), split = job.action === "split";
  const steps = STEPS.filter(([id]) => (split ? id !== "generate" && id !== "mix" : id !== "split" || kinds.length > 1));
  const at = steps.findIndex(([id]) => id === job.step), pct = Math.max(0, Math.min(100, Math.round(job.percent || 0)));
  const back = () => useSound.setState({ view: "edit" });
  if (job.step === "needsPlace") return <NeedsPlace p={p} job={job} />;
  if (job.step === "failed") return <>
    <div className="snd-body"><div className="snd-end bad"><CircleAlert /><b>{split ? "这次没拆成" : "这次没生成成功"}</b><span>{job.error?.message || "没有得到可用的声音"}</span></div></div>
    <div className="snd-pay"><div className="snd-rcpt"><span>{job.chargedMicros ? `实际扣费 ${pts(job.chargedMicros)} 积分` : "没有扣费，积分已退回"}</span><span>余额 {pts(useSound.getState().config?.balanceMicros ?? job.balanceMicros)}</span></div><Press id="retry" onPress={back}><RefreshCw />重新选择</Press></div>
  </>;
  return <>
    <div className="snd-body">
      <div className="snd-big">
        <svg className={"snd-ring" + (job.paused ? " off" : "")} viewBox="0 0 76 76" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label={job.estimated ? "预计进度" : "进度"}>
          <circle cx="38" cy="38" r="32" /><circle className="on" cx="38" cy="38" r="32" pathLength="100" strokeDasharray={`${pct} 100`} transform="rotate(-90 38 38)" /><text x="38" y="43" textAnchor="middle">{pct}%</text>
        </svg>
        <div><b>{job.paused ? "先停在这一步" : `正在${split ? "拆分" : "生成"} ${secs(job.durationUs)} 秒的声音`}</b><span>{job.paused ? (job.error?.message || "条件恢复后会自动继续") + (elsewhere(job) ? `。想用现在的账号做：先收起，再点「用现在的账号${split ? "拆分" : "生成"}」` : "") : `${job.estimated ? "预计进度 · " : ""}可以继续剪辑，好了会提醒您`}</span></div>
      </div>
      <ol className="snd-steps">
        {steps.map(([id, name], i) => {
          const ok = i < at, on = i === at;
          return (
            <li key={id} className={ok ? "ok" : on ? "on" : ""} aria-current={on ? "step" : undefined}>
              {ok ? <Check /> : <span className={job.paused ? "snd-dt still" : "snd-dt"} />}<span>{name}</span><small>{ok ? "完成" : on ? (job.paused ? "已暂停" : "进行中") : "等待"}</small>
              {id === "split" && on && <div className="snd-bars" aria-label="正在拆出这几条">{kinds.filter((k) => !job.empty?.includes(k)).map((k) => <div key={k} style={tint(k)}>{KIND_NAMES[k]}<p className={job.paused ? "still" : ""}><i /></p></div>)}</div>}
            </li>
          );
        })}
      </ol>
      {job.note && <p className="snd-note">{job.note}</p>}
    </div>
    <More />
    <div className="snd-pay">
      <div className="snd-sum"><b>{pts(job.payableMicros)}</b>{job.step === "read" ? "积分，提交时冻结" : "积分已冻结"}<span>成功才扣，失败自动退回</span></div>
      <Press id="fold" soft onPress={back}>收起到后台任务</Press>
    </div>
  </>;
}

function NeedsPlace({ p, job }: { p: Project; job: LocalJob }) {
  const at = useCut((s) => Math.round(s.playheadUs)), [busy, setBusy] = useState(false);
  const put = (where: "original" | "playhead") => {
    setBusy(true);
    void soundApi.place(job.jobId, where, where === "original" ? job.startUs : at).then(async () => { await loadJobs(p.id); await useCut.getState().reloadProject(); }, toast).finally(() => setBusy(false));
  };
  return <>
    <div className="snd-body">
      <div className="snd-end"><CircleCheck /><b>声音做好了，选放在哪</b><span>{job.error?.message || "原来的片段已经改动，声音先存进了素材库"}</span></div>
      <div className="snd-where">
        <button type="button" disabled={busy} onClick={() => put("original")}><CornerUpLeft /><b>放回原来的时间</b><code>{stampOf(job.startUs)}</code></button>
        <button type="button" disabled={busy} onClick={() => put("playhead")}><Plus /><b>放到播放头</b><code>{stampOf(at)}</code></button>
      </div>
      <p className="snd-note">拖动播放头可以改位置。不想现在放，可以先收起，声音留在素材库里。</p>
    </div>
    <More />
    <div className="snd-pay"><Receipt job={job} /><Press id="fold-place" soft onPress={() => useSound.setState({ view: "edit" })}>先收起</Press></div>
  </>;
}

function Receipt({ job }: { job?: LocalJob }) {
  const balance = useSound((s) => s.config?.balanceMicros) ?? job?.balanceMicros;
  if (!job) return null;
  return <div className="snd-rcpt"><span>实际扣费 {pts(job.chargedMicros)} 积分</span>{balance != null && <span>余额 {pts(balance)}</span>}</div>;
}

/** 单独试听：直接放这一条，不管静没静音 */
function useSolo() {
  const audio = useRef<HTMLAudioElement | null>(null), [on, setOn] = useState("");
  const playing = useCut((s) => s.playing);
  const stop = () => { audio.current?.pause(); audio.current = null; setOn(""); };
  useEffect(() => { if (playing) stop(); }, [playing]);
  useEffect(() => () => audio.current?.pause(), []);
  const toggle = (id: string, url: string, fromUs: number, longUs: number) => {
    stop();
    if (on === id) return;
    useCut.getState().setPlaying(false);
    const a = new Audio(url), to = (fromUs + longUs) / 1e6;
    audio.current = a;
    a.currentTime = fromUs / 1e6;
    const end = () => { if (audio.current === a) stop(); };
    a.onended = end;
    a.ontimeupdate = () => { if (a.currentTime >= to) end(); };
    a.play().catch(() => { if (audio.current === a) { stop(); useCut.getState().toast("这条声音放不出来，稍后再试", "err"); } });
    setOn(id);
  };
  return { on, toggle };
}

interface Row { kind: AnyKind; track?: Track; clip?: Clip; mediaId: string }
const soundOff = (r: Row) => !r.track || !r.clip || !!r.track.muted || clipSilent(r.clip);
export function rowsOf(p: Project, d: SoundDesignInfo): Row[] {
  const v = d.versions.find((x) => x.version === d.current) || d.versions.at(-1);
  const put = p.tracks.flatMap((track) => track.clips.filter((c) => c.soundDesign?.designId === d.id).map((clip) => ({ track, clip, kind: clip.soundDesign!.kind })));
  const rows: Row[] = put.filter((x) => isKind(x.kind)).map((x) => ({ kind: x.kind as AnyKind, track: x.track, clip: x.clip, mediaId: x.clip.mediaId! }));
  for (const t of v?.tracks || []) if (isKind(t.kind) && !rows.some((r) => r.mediaId === t.mediaId)) rows.push({ kind: t.kind, mediaId: t.mediaId });
  return rows.sort((a, b) => ORDER.indexOf(a.kind) - ORDER.indexOf(b.kind));
}

function TrackRow({ p, r, big, solo }: { p: Project; r: Row; big: boolean; solo: ReturnType<typeof useSolo> }) {
  const Icon = KIND_ICONS[r.kind], name = KIND_NAMES[r.kind], off = soundOff(r), { clip, track } = r;
  const from = clip?.inUs ?? 0, long = (clip?.durationUs ?? 0) * (clip?.speed || 1), peaks = usePeaks(p.id, r.mediaId, from, long, 110);
  const [open, setOpen] = useState(false), nameRef = useRef<HTMLButtonElement>(null), id = r.clip?.id || r.mediaId;
  const mute = () => {
    if (!track || !clip) return;
    const ops = [...(clipSilent(clip) ? [{ type: "set_clip", args: { clipId: clip.id, patch: { volume: 1 } } }] : []), ...(!!track.muted === off ? [{ type: "set_track", args: { trackId: track.id, muted: !off } }] : [])];
    void useCut.getState().apply(ops, off ? `打开${name}` : `静音${name}`);
  };
  const relabel = (kind: Kind) => void soundApi.relabel({ projectId: p.id, rev: useCut.getState().project!.rev, clipId: clip!.id, kind }).then(take, toast);
  return (
    <div className={`snd-tr${big ? " f" : ""}${off ? " mu" : ""}`} style={tint(r.kind)} data-sound-row={r.kind}>
      <Icon />
      {r.kind === "full" || !clip ? <b>{name}</b> : <>
        <button type="button" ref={nameRef} className="nm" title="分错了类？点一下改" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>{name}</button>
        <Popover open={open} onClose={() => setOpen(false)} anchor={nameRef} placement="bottom-start" className="menu snd-relabel">
          <MenuKeys label="改成哪一类" onPick={() => setOpen(false)}>{KINDS.map((k) => { const I = KIND_ICONS[k]; return <button key={k} role="menuitemradio" aria-checked={k === r.kind} disabled={k === r.kind} style={tint(k)} onClick={() => relabel(k)}><I style={{ color: "var(--c)" }} /> {KIND_NAMES[k]}{k === r.kind && <Check className="tl-now" />}</button>; })}</MenuKeys>
        </Popover>
      </>}
      {clip ? <Bars peaks={peaks} n={110} /> : <em>时间线上已删除</em>}
      <button type="button" className="ib" aria-label={`${solo.on === id ? "停止" : "单独试听"}${name}`} title={solo.on === id ? "停止" : "单独试听"} onClick={() => solo.toggle(id, mediaUrl(p.id, r.mediaId), from, long || (p.media.find((m) => m.id === r.mediaId)?.durationUs ?? 6e7))}>{solo.on === id ? <Pause /> : <Play />}</button>
      <button type="button" className={off ? "ib" : "ib on"} disabled={!clip} aria-pressed={!off} aria-label={(off ? "打开" : "静音") + name} title={off ? "打开声音" : "静音"} onClick={mute}>{off ? <VolumeX /> : <Volume2 />}</button>
    </div>
  );
}
/** 切版本、改类别的回应：和 /ops 一样带着整个草稿 */
function take(r: { project?: Project; history?: import("@/lib/types").HistoryInfo }) {
  const now = useCut.getState().project;
  if (!r.project || !r.history) return useCut.getState().reloadProject();
  if (now?.id === r.project.id && now.rev <= r.project.rev) useCut.setState({ project: r.project, history: r.history });
}

export function DonePanel({ p, design }: { p: Project; design: SoundDesignInfo }) {
  const jobs = useSound((s) => s.jobs), history = useCut((s) => s.history), solo = useSolo(), locked = useCut((s) => !!livePlan(s));
  const [busy, setBusy] = useState(false);
  const rows = rowsOf(p, design), gone = !rows.some((r) => r.clip), full = rows.find((r) => r.kind === "full");
  const v = design.versions.find((x) => x.version === design.current), job = Object.values(jobs).find((j) => j.designId === design.id && j.version === design.current && !isLive(j));
  const both = !!full && !soundOff(full) && rows.some((r) => r.kind !== "full" && !soundOff(r)), split = design.action === "split";
  const undoable = history.canUndo && /声音/.test(history.undoLabel || "") && !/静音|打开/.test(history.undoLabel || "");
  const versions = [...design.versions].sort((a, b) => a.version - b.version), many = versions.length > 4;
  const swap = (n: number) => { if (n === design.current || busy) return; setBusy(true); void soundApi.version({ projectId: p.id, rev: useCut.getState().project!.rev, designId: design.id, version: n }).then(take, toast).finally(() => setBusy(false)); };
  const onlyFull = () => void useCut.getState().apply(rows.filter((r) => r.kind !== "full" && !soundOff(r)).map((r) => ({ type: "set_track", args: { trackId: r.track!.id, muted: true } })), "静音分轨");
  const redo = () => {
    if (split) return openSound("split", design.source);
    useSound.setState({ view: "edit", tab: "design", again: design.id, scope: "range", auto: false, kinds: KINDS.filter((k) => v?.kinds.includes(k)) });
    useCut.getState().setRegion(p.id, { inUs: design.startUs, outUs: design.startUs + design.durationUs });
  };
  return <>
    <div className="snd-body">
      <div className="snd-row head">
        <b className="snd-ok"><CircleCheck />{gone ? "声音已从时间线拿掉" : split ? "已拆分到时间线" : "声音已写入时间线"}</b>
        {many ? <select aria-label="版本" value={design.current} disabled={busy} onChange={(e) => swap(+e.target.value)}>{versions.map((x) => <option key={x.version} value={x.version}>第 {x.version} 版</option>)}</select>
          : versions.length > 1 && <Seg block aria-label="版本" value={String(design.current)} onChange={(n) => swap(+n)} options={versions.map((x) => ({ value: String(x.version), label: `第 ${x.version} 版`, disabled: busy || locked }))} />}
      </div>
      {v?.partial && <Notice icon={<CircleAlert />} text="分轨没拆成，只收了基础价。完整音轨可以照常用" />}
      {!!job?.empty?.length && <p className="snd-note" data-empty>没有{job.empty.map((k) => KIND_NAMES[k]).join("、")}，未收费</p>}
      <div className="snd-res">{rows.map((r) => <TrackRow key={r.clip?.id || r.mediaId} p={p} r={r} big={r.kind === "full"} solo={solo} />)}</div>
      {both ? <Notice icon={<CircleAlert />} text="完整音轨和分轨同时开着，声音会叠在一起"><button type="button" onClick={onlyFull}>静音分轨</button></Notice>
        : <p className="snd-note">{job?.note || (split ? "想用拆出的声音：先静音原声，再打开对应的轨道。" : full && rows.length > 1 ? "想单独调某一类：静音完整音轨，再打开对应的分轨。" : "可以在时间线上拖动、调音量。")}</p>}
      <div className="snd-row">
        <button type="button" className="snd-b" disabled={locked} onClick={redo}><RefreshCw />{split ? "再拆一次" : "再生成一版"}</button>
        <button type="button" className="snd-b g" disabled={!undoable} title={undoable ? undefined : "后面又改了别的，先在时间线上一步步撤销"} onClick={() => void useCut.getState().undo().then(() => useSound.setState({ view: "edit", again: "" }))}><Undo2 />撤销写入</button>
        <button type="button" className="snd-b g end" onClick={() => useSound.setState({ view: "edit", again: "", scope: "clip", auto: false })}>选别的片段</button>
      </div>
    </div>
    <More />
    {job && <div className="snd-pay"><Receipt job={job} /></div>}
  </>;
}
export type { Range };
