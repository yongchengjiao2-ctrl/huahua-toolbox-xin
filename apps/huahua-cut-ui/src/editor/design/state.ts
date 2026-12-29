// 声音设计的界面状态：选哪一段、选哪几类、报价、任务。工程里的内容不在这里，随工程读。
import { useEffect } from "react";
import { create } from "zustand";
import { findClip, useCut } from "@/lib/store";
import type { Clip, Project } from "@/lib/types";
import { hasSound } from "../sound/clips";
import { regionOf } from "../region";
import { type LocalJob, type Original, type Quote, type QuoteInput, soundApi, SoundError } from "./api";
import { inOrder, isKind, KINDS, type Kind } from "./kinds";
import { type Action, type Config, kindOpen } from "./price";
import { endOf, isPicture, nearClip, type Range } from "./range";

export type Tab = "design" | "split" | "local" | "lx";
export type Scope = "clip" | "range" | "all";
interface State {
  tab: Tab;
  /** 用户自己点过分页；没点过时，声音设计没开放就先停在本机库 */
  tabPicked: boolean;
  config?: Config;
  configError: string;
  /** edit 选片段和报价，run 生成中，done 结果 */
  view: "edit" | "run" | "done";
  /** 生成中、结果属于哪个分页；去别的分页转一圈回来还在 */
  viewTab: Tab;
  /** run 看哪个任务，done 看哪个设计 */
  jobId: string;
  designId: string;
  scope: Scope;
  /** 是拖手柄拖成「入出点」的：再点片段就跟过去。自己点「入出点」的不跟 */
  auto: boolean;
  clipId: string;
  splitClip: string;
  /** 只拆这一段里的一截 */
  splitCut?: Range & { clipId: string };
  kinds: Kind[];
  splitKinds: Kind[];
  original: Original;
  prompt: string;
  /** 再生成一版：接在哪个设计后面 */
  again: string;
  /** 正在拖选区：先不去报价 */
  dragging: boolean;
  jobs: Record<string, LocalJob>;
  /** 完成了但用户还没看过的 */
  unseen: string[];
}
const PICKS = "cut-sound-picks";
function picks(): Partial<State> {
  try {
    const v = JSON.parse(localStorage.getItem(PICKS) || "{}"), list = (x: unknown, d: Kind[]) => (Array.isArray(x) ? inOrder(x.filter((k): k is Kind => isKind(k) && k !== "full")) : d);
    return {
      kinds: list(v.kinds, KINDS), splitKinds: list(v.splitKinds, ["music", "voice", "ambience"]), original: ["keep", "low", "mute"].includes(v.original) ? v.original : "low",
      ...(["design", "split", "local", "lx"].includes(v.tab) ? { tab: v.tab, tabPicked: true } : {}),
    };
  } catch { return {}; }
}
export const useSound = create<State>(() => ({
  tab: "design", tabPicked: false, configError: "", view: "edit", viewTab: "design", jobId: "", designId: "", scope: "clip", auto: false, clipId: "", splitClip: "",
  kinds: KINDS, splitKinds: ["music", "voice", "ambience"], original: "low", prompt: "", again: "", dragging: false, jobs: {}, unseen: [], ...picks(),
}));
const set = useSound.setState, get = useSound.getState;
useSound.subscribe((s, o) => {
  if (s.kinds === o.kinds && s.splitKinds === o.splitKinds && s.original === o.original && s.tab === o.tab) return;
  localStorage.setItem(PICKS, JSON.stringify({ kinds: s.kinds, splitKinds: s.splitKinds, original: s.original, ...(s.tabPicked ? { tab: s.tab } : {}) }));
});

/** 当前分页实际显示的是哪种画面 */
export const viewOf = (s: Pick<State, "tab" | "view" | "viewTab">) => (s.viewTab === s.tab ? s.view : "edit");
export const isLive = (j: LocalJob) => !["done", "partial", "failed", "needsPlace"].includes(j.step);
export const actionOf = (s: Pick<State, "tab">): Action => (s.tab === "split" ? "split" : "design");

// ---------- 登录、开放、单价 ----------
let configSeq = 0;
export async function loadConfig() {
  const n = ++configSeq;
  try {
    const config = await soundApi.config();
    if (n !== configSeq) return;
    set((s) => ({ config, configError: "", ...(!s.tabPicked && s.tab === "design" && config.mode === "off" ? { tab: "local" as Tab } : {}) }));
  } catch (e) {
    if (n === configSeq) set({ configError: (e as Error).message });
  }
}

// ---------- 选区 ----------
export const canSplit = (p: Project, c: Clip) => (c.kind === "audio" || isPicture(p, c)) && hasSound(p, c) && !c.compound;
/** 现在选的是哪个片段 */
export function currentClip(p: Project, s: Pick<State, "tab" | "clipId" | "splitClip">): Clip | undefined {
  const c = findClip(p, s.tab === "split" ? s.splitClip : s.clipId)?.clip;
  return c && (s.tab === "split" ? canSplit(p, c) : isPicture(p, c)) ? c : undefined;
}
const span = (c: Clip): Range => ({ startUs: c.startUs, endUs: c.startUs + c.durationUs });
/** 手柄最多能拖到哪 */
export function boundOf(p: Project, s: State): Range {
  const c = s.tab === "split" ? currentClip(p, s) : undefined;
  return c ? span(c) : { startUs: 0, endUs: endOf(p) };
}
export function rangeOf(p: Project | undefined, s: State): Range | undefined {
  if (!p) return undefined;
  if (s.tab === "design" && s.scope === "all") return endOf(p) ? { startUs: 0, endUs: endOf(p) } : undefined;
  if (s.tab === "design" && s.scope === "range") return regionOf(p, useCut.getState().regions[p.id]);
  const c = currentClip(p, s);
  if (!c) return undefined;
  if (s.tab === "split" && s.splitCut?.clipId === c.id) {
    const startUs = Math.max(c.startUs, s.splitCut.startUs), endUs = Math.min(c.startUs + c.durationUs, s.splitCut.endUs);
    if (endUs > startUs) return { startUs, endUs };
  }
  return span(c);
}
/** 拖手柄、点「缩到 60 秒」之后 */
export function setRange(p: Project, r: Range, auto = true) {
  const s = get();
  if (s.tab === "split") {
    const c = currentClip(p, s);
    if (c) set({ splitCut: { clipId: c.id, ...r } });
    return;
  }
  useCut.getState().setRegion(p.id, { inUs: r.startUs, outUs: r.endUs });
  if (s.scope !== "range") set({ scope: "range", auto });
}
export function setScope(p: Project, scope: Scope) {
  const was = rangeOf(p, get());
  if (scope === "range" && !regionOf(p, useCut.getState().regions[p.id]) && was) useCut.getState().setRegion(p.id, { inUs: was.startUs, outUs: was.endUs });
  set({ scope, auto: false });
}
/** 声音设计或拆分声音的页面正开着（时间线据此画选区、标尺手柄） */
export const panelOpen = (tab: Tab) => { const c = useCut.getState(); return c.leftTab === "music" && (tab === "design" || tab === "split") && !c.inside.length && c.view === "editor"; };

/** 选中的片段变了：选区跟过去；点到声音设计写进来的声音，就看那个设计 */
function follow(p: Project, selection: string[], fresh: boolean) {
  const s = get(), clip = selection.length ? findClip(p, selection.at(-1)!)?.clip : undefined, made = clip?.soundDesign?.designId;
  if (fresh && made && panelOpen(s.tab) && viewOf(s) !== "run") {
    const d = p.soundDesigns?.find((x) => x.id === made);
    if (d) set({ view: "done", designId: made, tab: d.action, viewTab: d.action, again: "" });
    return;
  }
  const next: Partial<State> = {};
  const pic = clip && isPicture(p, clip) ? clip : undefined, snd = clip && canSplit(p, clip) && !made ? clip : undefined;
  if (pic && (fresh || !s.clipId)) {
    next.clipId = pic.id;
    if (fresh && s.scope === "range" && s.auto) Object.assign(next, { scope: "clip", auto: false });
    const d = s.view === "done" ? p.soundDesigns?.find((x) => x.id === s.designId) : undefined;
    if (fresh && d && (pic.startUs >= d.startUs + d.durationUs || pic.startUs + pic.durationUs <= d.startUs)) Object.assign(next, { view: "edit", again: "" }); // 点到别处的画面：去给它配声音
  }
  if (snd && (fresh || !s.splitClip)) next.splitClip = snd.id;
  const at = useCut.getState().playheadUs;
  if (!pic && !currentClip(p, { ...s, tab: "design" })) next.clipId = nearClip(p, at, (c) => isPicture(p, c))?.id || "";
  if (!snd && !currentClip(p, { ...s, tab: "split" })) next.splitClip = nearClip(p, at, (c) => canSplit(p, c) && !c.soundDesign)?.id || "";
  if (Object.keys(next).length) set(next);
}
useCut.subscribe((c, o) => {
  if (!c.project || (c.project === o.project && c.selection === o.selection)) return;
  if (c.project.id !== o.project?.id) set((s) => ({ view: "edit", designId: "", again: "", clipId: "", splitClip: "", splitCut: undefined, scope: "clip", auto: false, prompt: "", jobId: "", jobs: s.jobs }));
  follow(c.project, c.selection, c.selection !== o.selection && c.selection.length > 0);
});

/** 打开页面，直接带着这个片段 */
export function openSound(tab: "design" | "split", clipId?: string) {
  set({ tab, tabPicked: true, view: "edit", again: "", ...(clipId ? (tab === "split" ? { splitClip: clipId, splitCut: undefined } : { clipId, scope: "clip" as Scope, auto: false }) : {}) });
  useCut.getState().setLeftTab("music");
}
export const pickTab = (tab: Tab) => set((s) => (tab === s.tab ? { tabPicked: true } : { tab, tabPicked: true, again: "" }));

// ---------- 任务 ----------
let heard = 0;
function receive(j: LocalJob, quiet = false) {
  const s = get(), old = s.jobs[j.jobId], cut = useCut.getState(), here = cut.project?.id === j.projectId;
  if (old && !isLive(old) && isLive(j) && old.step !== "needsPlace") return; // 晚到的旧状态
  if (j.savedTo) { // 草稿已经删了，声音在本机库里；提示由 lib/keptSound 说，这里不再挂着这个任务
    const { [j.jobId]: _, ...jobs } = s.jobs;
    return void (old && set({ jobs, unseen: s.unseen.filter((x) => x !== j.jobId) }));
  }
  const ended = !isLive(j) && !quiet && (!old || isLive(old) || (old.step === "needsPlace" && j.step !== "needsPlace"));
  const watching = here && viewOf(s) === "run" && s.jobId === j.jobId;
  const wrote = j.step === "done" || j.step === "partial";
  set({
    jobs: { ...s.jobs, [j.jobId]: j },
    ...(ended && !(watching && panelOpen(s.tab)) ? { unseen: [...s.unseen.filter((x) => x !== j.jobId), j.jobId] } : {}),
    ...(j.step === "needsPlace" && !s.unseen.includes(j.jobId) && !watching ? { unseen: [...s.unseen, j.jobId] } : {}),
  });
  if (!ended) return;
  void loadConfig();
  if (!wrote) return j.step === "failed" ? cut.toast(j.error?.message || "这次没有生成成功，积分已退回", "err") : undefined;
  const done = () => { if (watching && get().jobId === j.jobId) set({ view: "done", designId: j.designId, tab: j.action, viewTab: j.action, again: "" }); };
  if (here) void cut.reloadProject().then(done, done);
  cut.toast(j.step === "partial" ? "完整音轨已写入，分轨没拆成" : "声音已写入时间线", "ok");
}
export async function loadJobs(projectId: string, quiet = false) {
  const r = await soundApi.jobs(projectId).catch(() => undefined);
  for (const j of r?.items || []) receive(j, quiet);
  return r?.items;
}
/** 看这个任务。别的草稿的，先切过去 */
export async function showJob(j: LocalJob) {
  const cut = useCut.getState();
  if (cut.view !== "editor" || cut.project?.id !== j.projectId) await cut.openProject(j.projectId).catch((e) => cut.toast(e.message, "err"));
  if (useCut.getState().project?.id !== j.projectId) return;
  const wrote = j.step === "done" || j.step === "partial";
  set((s) => ({ unseen: s.unseen.filter((x) => x !== j.jobId), tab: j.action, viewTab: j.action, tabPicked: true, again: "", ...(wrote ? { view: "done" as const, designId: j.designId } : { view: "run" as const, jobId: j.jobId }) }));
  useCut.getState().setLeftTab("music");
}

/** 剪辑台打开时挂一次：读配置、接上没做完的任务、听引擎的消息 */
export function useSoundSync() {
  const pid = useCut((s) => s.project?.id), tabs = useCut((s) => s.openTabs.map((t) => t.id).join());
  useEffect(() => {
    void loadConfig();
    const job = (e: Event) => { heard = Date.now(); receive((e as CustomEvent<LocalJob>).detail); };
    const cfg = () => void loadConfig();
    window.addEventListener("cut-sound.job", job);
    window.addEventListener("cut-sound.config", cfg);
    window.addEventListener("focus", cfg); // 充值、登录都在别的窗口做，回来就刷新
    // 事件断了也不会停在原地
    const poll = window.setInterval(() => {
      if (Date.now() - heard < 3000) return;
      for (const id of new Set(Object.values(get().jobs).filter(isLive).map((j) => j.projectId))) void loadJobs(id);
    }, 1000);
    return () => { window.clearInterval(poll); window.removeEventListener("cut-sound.job", job); window.removeEventListener("cut-sound.config", cfg); window.removeEventListener("focus", cfg); };
  }, []);
  useEffect(() => {
    let live = true;
    for (const id of new Set([pid, ...tabs.split(",")])) if (id) void loadJobs(id, true).then((list) => {
      const j = id === pid && live ? list?.filter((x) => isLive(x) || x.step === "needsPlace").at(-1) : undefined;
      if (j && get().view === "edit" && !get().jobId) set({ view: "run", jobId: j.jobId, tab: j.action, viewTab: j.action }); // 重开软件接着显示
    });
    return () => { live = false; };
  }, [pid, tabs]);
}

// ---------- 报价和提交 ----------
interface QuoteState { key: string; quote?: Quote; at: number; error?: string; code?: string; loading: boolean }
export const useQuote = create<QuoteState>(() => ({ key: "", at: 0, loading: false }));
export const keyOf = (q: QuoteInput, version: string) => JSON.stringify([q.projectId, q.action, q.scope, q.clipId, Math.round(q.startUs), Math.round(q.endUs), q.kinds, version]);
export async function fetchQuote(q: QuoteInput, key: string): Promise<Quote | undefined> {
  useQuote.setState((s) => ({ key, loading: true, error: undefined, code: undefined, quote: s.key === key ? s.quote : undefined }));
  try {
    const quote = await soundApi.quote({ ...q, startUs: Math.round(q.startUs), endUs: Math.round(q.endUs) });
    if (useQuote.getState().key !== key) return undefined;
    useQuote.setState({ quote, at: Date.now(), loading: false });
    set((s) => (s.config ? { config: { ...s.config, balanceMicros: quote.balanceMicros } } : {}));
    // 报价按的是新单价：配置也跟着换，明细才对得上
    if (quote.configVersion !== get().config?.version) void loadConfig();
    return quote;
  } catch (e) {
    if (useQuote.getState().key === key) useQuote.setState({ loading: false, quote: undefined, error: (e as Error).message, code: (e as SoundError).code });
    return undefined;
  }
}
/** 报价 5 分钟有效，留出提交的时间 */
export const quoteFresh = (s: QuoteState, key: string) => !!s.quote && s.key === key && Date.now() - s.at < 270_000;

/** 同一份报价只用一个请求编号：点几次、断线重发都不会重复下单 */
const requests = new Map<string, string>();
/** 换了报价还是同一次点击：请求编号跟着走 */
export function sameRequest(from: Quote, to: Quote) {
  const id = requests.get(from.quoteId);
  if (id) { requests.set(to.quoteId, id); requests.delete(from.quoteId); }
}
export async function submit(q: Quote, b: { projectId: string; rev: number; prompt: string; original: Original; replaceDesignId?: string; confirmDuplicate?: boolean }): Promise<LocalJob> {
  const requestId = requests.get(q.quoteId) || crypto.randomUUID();
  requests.set(q.quoteId, requestId);
  for (let n = 0; ; n++) {
    try {
      const j = await soundApi.start({ ...b, quoteId: q.quoteId, requestId });
      receive(j, true);
      requests.delete(q.quoteId);
      useQuote.setState({ key: "", quote: undefined, at: 0, loading: false, error: undefined }); // 报价只能用一次
      set({ view: "run", viewTab: j.action, jobId: j.jobId, again: "" });
      void loadConfig();
      return j;
    } catch (e) {
      if ((e as SoundError).status !== 0 || n >= 2) throw e;
      await new Promise((ok) => setTimeout(ok, 800 * (n + 1))); // 没收到回应：用同一个编号再问，引擎会返回原来那个任务
    }
  }
}
/** 这一段正在做的任务：时间有重叠、动作一样、还没做完。引擎下单时还会再查一遍 */
export const runningOn = (jobs: Record<string, LocalJob>, projectId: string, action: Action, r: Range | undefined, /** 再生成一版：同一个设计也算 */ designId = "") => {
  const on = r ? Object.values(jobs).filter((j) => j.projectId === projectId && j.action === action && isLive(j) && (j.startUs < r.endUs && r.startUs < j.startUs + j.durationUs || !!designId && j.designId === designId)) : [];
  return on.findLast((j) => !elsewhere(j)) || on.at(-1);
};
/** 另一个账号的任务，要换回原账号才会继续 */
export const elsewhere = (j: LocalJob) => !!j.paused && j.error?.code === "other_account";
/** 能选的里面选了哪几类 */
export const chosenKinds = (s: State): Kind[] => (s.tab === "split" ? s.splitKinds : s.kinds).filter((k) => kindOpen(s.config, k, actionOf(s)));
