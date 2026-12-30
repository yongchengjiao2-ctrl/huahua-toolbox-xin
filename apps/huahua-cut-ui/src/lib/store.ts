import { tellKept } from "./keptSound";
import { landings, line } from "./landings";
import { lookAt } from "@/editor/crew/lookAt";
import { locate } from "./fx";
import { onSpeechEvent } from "./speech";
import { create } from "zustand";
import { api, editing, eventsUrl, noteEditions, setLanes } from "./api";
import { descend, isCompound } from "./compound";
import { keyText } from "./keys";
import type { AgentRun, ChatState, AnalysisState, Storyboard, AICatalog, AIInput, AITask, CloudState, EditPlan, EngineEvent, EngineInfo, ExportInfo, ExportJob, ExportOptions, HistoryInfo, Op, OpResult, Project, ProjectOptions, ProjectSummary, Settings, SpriteRequest } from "./types";
import { US } from "./util";
import { askReverse } from "@/editor/sound/reverse";
import { askSources } from "@/editor/play/source";
import { flushLater, hasLater } from "./later";
import { loadWorkspace, saveWorkspace, useLayout } from "./workspace";
import { onImportProgress, queueImport } from "./imports";
import { srcAt } from "@/editor/anim";
import { clearCrew, follow as crewFollow, onDirectEdit, onPlanStep, userScrolled } from "@/editor/crew/state";

/** 没有同步到账号时的统一提示 */
export const accountHint = (cloud: { signIn?: boolean }) => (cloud.signIn ? "在「积分与账号」里登录后可用云端 AI" : ACCOUNT_HINT);
export const ACCOUNT_HINT = "云端 AI 用花花工具箱的账号：在花花工具箱里打开花花剪辑，账号会自动同步过来";

/** Agent 抽屉的三个标签：对话 / 粗剪向导 / 任务。属性栏固定显示，不在这里 */
export type DockTab = "chat" | "mcp" | "rough" | "tasks";
const DOCK_COLLAPSED = "cut-dock-collapsed";
const DOCK_TAB = "cut-dock-tab";
const storedDockTab = (): DockTab => {
  const v = localStorage.getItem(DOCK_TAB);
  return v === "mcp" || v === "rough" || v === "tasks" ? v : "chat"; // 旧值 props（属性）归到对话
};

/** 顶栏的草稿标签 */
export interface OpenTab { id: string; name: string }
/** 这次打开期间的标签：刷新界面后照旧。重新打开软件时按 workspace.json 恢复 */
const OPEN_TABS = "cut-open-tabs";
const sessionTabs = (): string[] | undefined => {
  try {
    const v = JSON.parse(sessionStorage.getItem(OPEN_TABS) || "null");
    return Array.isArray(v) ? v.filter((id) => typeof id === "string") : undefined;
  } catch {
    return undefined;
  }
};
function keepTabs(tabs: OpenTab[], last?: string) {
  const ids = tabs.map((t) => t.id);
  sessionStorage.setItem(OPEN_TABS, JSON.stringify(ids));
  saveWorkspace(last ? { tabs: ids, last } : { tabs: ids });
}
/** 打开软件时自动带上来、用户还没点开过的那一份。外接工具打开别的草稿时把它收走 */
let brought = "";
/** 每个草稿离开时的播放头和缩放，切回来时还原（只在本次打开内有效） */
const places = new Map<string, { playheadUs: number; pxPerSec: number }>();

/** 还没落盘的编辑请求。切换或关闭草稿前要等它们写完 */
const pendingOps = new Set<Promise<unknown>>();
async function settleEdits() {
  // 正在输入的名称、字幕等在失焦时提交
  const el = document.activeElement;
  if (el instanceof HTMLElement && el !== document.body) el.blur();
  void flushLater();
  while (pendingOps.size) await Promise.allSettled([...pendingOps]);
}
let openSeq = 0;
/** 有新的待确认计划 / 本机任务时：抽屉收着就展开到对话；已经展开就不抢用户正在看的标签 */
const reveal = (open: boolean, tab: DockTab): { agentOpen: boolean; agentTab: DockTab } =>
  open ? { agentOpen: true, agentTab: tab } : { agentOpen: true, agentTab: "chat" };

export type LeftTab = "media" | "music" | "text" | "sticker" | "effect" | "transition" | "filter" | "adjust" | "preset" | "ai";

/** 开机动画开关要在引擎连上之前就知道，存一份到本地 */
/** 改了还没写进引擎的快捷键：这期间别处来的旧设置不能盖掉它 */
let keysPending: Record<string, string> | undefined;
let keysSaving: Promise<void> = Promise.resolve();
const keepKeys = (s: Settings): Settings => (keysPending ? { ...s, shortcuts: keysPending } : s);

function applyLocalPrefs(s: Settings) {
  localStorage.setItem("cut-splash-off", s.splashOff ? "1" : "");
}

/** 选择、切割、向左全选、向右全选 */
export type Tool = "select" | "blade" | "left" | "right";

/** 选定区域的入点、出点（时间线微秒）；两个都有才是区域 */
export interface Region { inUs?: number; outUs?: number }

export interface Toast { id: number; text: string; tone?: "ok" | "err" | "info" }

export interface MCPPreview { batch: string; index: number; total: number; project: Project; clipIds: string[] }
/** 画面上该显示的时间线：有批量正在演示、或在素材面板里点着卡片预览时是临时的那份，否则就是工程本身 */
export const shownProject = (s: Pick<State, "project" | "mcpPreview"> & { trial?: State["trial"]; inside?: string[] }): Project | undefined => {
  const v = s.mcpPreview?.project ? (s.inside?.length ? descend(s.mcpPreview.project, s.inside).project : s.mcpPreview.project) : s.trial?.project;
  return v && v.id === s.project?.id && v.rev === s.project.rev ? v : s.project;
};
/** 播放头停在刚落下的片段里多深：避开开头可能的黑场 */
export const landIn = (durationUs: number) => Math.min(100000, Math.floor(durationUs / 2));

/** 刚放上去、看得见的那一段（声音不算），跟随执行时播放头跳过去 */
export function landedAt(before: Project, after: Project, ids: string[] = []): number | undefined {
  const had = new Set(before.tracks.flatMap((t) => t.clips.map((c) => c.id)));
  const seen = after.tracks.filter((t) => t.kind !== "audio").flatMap((t) => t.clips);
  const clip = seen.filter((c) => !had.has(c.id)).at(-1) ?? seen.find((c) => c.id === ids[0]);
  return clip && clip.startUs + landIn(clip.durationUs);
}

interface State {
  info?: EngineInfo;
  view: "home" | "editor";
  projects: ProjectSummary[];
  /** 正在编辑的时间线。在复合片段里面时是里面那几条轨道，其余和草稿一样 */
  project?: Project;
  /** 整个草稿，由 setState 自动维护，不用自己写 */
  whole?: Project;
  /** 从外到里进了哪几个复合片段 */
  inside: string[];
  enter(id: string): Promise<void>;
  /** 回到第几层，0 是主时间线；不给就退一层 */
  leave(depth?: number): void;
  history: HistoryInfo;
  /** 这个草稿的 Agent 任务 */
  agentRuns: AgentRun[];
  selection: string[];
  /** 素材栏里选中的素材。和时间线选中互斥，Del 删哪边不会弄错 */
  mediaSel: string[];
  /** 素材栏里选中的文件夹 */
  folderSel: string[];
  selectMedia(ids: string[], folders?: string[]): void;
  /** 时间线鼠标工具 */
  tool: Tool;
  setTool(t: Tool): void;
  playheadUs: number;
  playing: boolean;
  pxPerSec: number;
  /** 各草稿的选定区域。只在界面里，不写进草稿 */
  regions: Record<string, Region>;
  setRegion(projectId: string, r?: Region): void;
  leftTab: LeftTab;
  /** 最右侧的 Agent 抽屉是否展开 */
  agentOpen: boolean;
  agentTab: DockTab;
  /** 顶栏打开着的草稿，以及各草稿有没有计划在执行 */
  openTabs: OpenTab[];
  running: Record<string, boolean>;
  /** 批量操作还没写入的临时时间线：只给时间线、播放器和信息栏看，不进工程、撤销和导出 */
  mcpPreview?: MCPPreview;
  /** 素材面板里点着的卡片，以及带上它的临时时间线：只给播放器看，见 editor/trial.ts */
  trial?: { key: string; project: Project };
  /** 外接工具正在剪、但界面没有在看的那份草稿 */
  aiElsewhere?: { id: string; name: string; at: number; stream?: string };
  /** 关掉过提示的那次剪辑，不再弹 */
  dismissElsewhere(): void;
  goElsewhere(): Promise<void>;
  closeTab(id: string): Promise<void>;
  /** 一起关几个标签，只关标签不删草稿。stay：正在剪的也关掉时，接着看哪一份 */
  closeTabs(ids: string[], stay?: string): Promise<void>;
  /** 拖动排序：把标签挪到第几个 */
  moveTab(id: string, to: number): void;
  setAgentTab(t: DockTab): void;
  /** 复制的片段（Ctrl+C），粘贴时按播放头位置放一份 */
  clipboard: string[];
  copyClips(ids: string[]): void;
  pasteClips(atUs?: number): Promise<void>;
  plans: EditPlan[];
  tasks: Record<string, AITask>;
  catalog?: AICatalog;
  cloud: CloudState;
  loginOpen: boolean;
  settings: Settings;
  clients: Record<string, number>; // MCP 客户端 → 最近活动时间
  toasts: Toast[];
  busy: boolean;
  exports: ExportJob[];
  exportInfo?: Omit<ExportInfo, "jobs">;
  queueOpen: boolean;

  /** 设置中心：打开时为当前分类 */
  settingsTab: string | null;
  openSettings(tab?: string | null): void;
  /** AI 粗剪（分镜表）面板 */
  storyboardOpen: boolean;
  setStoryboardOpen(v: boolean): void;
  analysis?: AnalysisState;
  storyboard?: Storyboard;
  sbStage: string;
  /** 对话改片 */
  chat?: ChatState;
  sendChat(text: string, translate?: boolean, filmQuote?: import("../../../../packages/dialog-skills").FilmQuote): Promise<boolean>;
  stopChat(): Promise<void>;
  resetChat(): Promise<void>;
  /** 时间线上高亮哪份计划的改动（悬停计划卡时） */
  hoverPlan?: string;
  setHoverPlan(id?: string): void;
  planAction(id: string, action: "pause" | "resume" | "stop" | "undo" | "discard"): Promise<void>;
  /** 新建向导：打开时为初始模式 */
  wizard: null | "create" | "ai";
  setWizard(v: null | "create" | "ai"): void;

  boot(): Promise<void>;
  goHome(): void;
  refreshProjects(): Promise<void>;
  openProject(id: string): Promise<void>;
  createProject(o: ProjectOptions, paths?: string[]): Promise<void>;
  deleteProject(id: string): Promise<void>;
  /** gently：只是来取撤销记录的。拿回来的比画面新时不盖上去，后面几段还在一段一段地来 */
  reloadProject(gently?: boolean): Promise<void>;
  apply(ops: Op[], label?: string, onDone?: (results: OpResult[]) => void): Promise<boolean>;
  undo(): Promise<void>;
  redo(): Promise<void>;
  /** folder：导入到素材面板的哪个文件夹；projectId 不给就是当前草稿 */
  importPaths(paths: string[], folder?: string, projectId?: string): Promise<void>;
  select(ids: string[]): void;
  seek(us: number): void;
  setPlaying(v: boolean): void;
  setZoom(px: number, auto?: boolean): void;
  setLeftTab(t: LeftTab): void;
  setAgentOpen(v: boolean): void;
  saveSettings(s: Partial<Settings>): Promise<void>;
  /** 改快捷键：界面马上生效，再依次写进剪辑引擎；写不进去就退回并提示 */
  saveShortcuts(keys: Record<string, string>): void;
  runAI(capability: string, serviceId: string, input?: unknown): Promise<AITask | undefined>;
  pauseAI(id: string): Promise<void>;
  rerunAI(id: string, input?: AIInput): Promise<void>;
  dismissAI(id: string): Promise<void>;
  loadCloud(): Promise<void>;
  refreshCatalog(force?: boolean): Promise<void>;
  setLoginOpen(v: boolean): void;
  logout(): Promise<void>;
  toast(text: string, tone?: Toast["tone"]): void;
  loadExports(probeHW?: boolean): Promise<void>;
  startExport(options: Partial<ExportOptions>): Promise<boolean>;
  setQueueOpen(v: boolean): void;
  onEvent(ev: EngineEvent): void;
}

let reloadTimer = 0;
let reloadSeq = 0;
let pendingRefresh: { id: string; rev?: number } | undefined;

// Leading-edge throttle: a steady flow of operations must never postpone refresh
// indefinitely. A matching patch normally arrives before this fallback fires.
function scheduleRefresh(get: () => State, id: string, rev?: number) {
  pendingRefresh = { id, rev };
  if (reloadTimer) return;
  reloadTimer = window.setTimeout(() => {
    reloadTimer = 0;
    if (line.waiting && pendingRefresh) return scheduleRefresh(get, pendingRefresh.id, pendingRefresh.rev);
    const wanted = pendingRefresh;
    const state = get();
    if (wanted && state.project?.id === wanted.id &&
        (wanted.rev === undefined || state.project.rev < wanted.rev))
      state.reloadProject().catch(() => undefined);
  }, livePlan(get()) ? 250 : 40); // 执行计划时每一段随后就到（plan.patch），等不到才整份重读
}

/** 时间字段（…Us，微秒）必须是整数；播放头在播放时是小数，发给引擎前统一取整 */
function roundUs(v: any, key = ""): any {
  if (typeof v === "number") return key.endsWith("Us") ? Math.round(v) : v;
  if (Array.isArray(v)) return v.map((x) => roundUs(x, key));
  if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, roundUs(x, k)]));
  return v;
}

/** 合并任务：事件和接口回包可能乱序到达，保留 seq 更大的那份 */
function mergeTask(tasks: Record<string, AITask>, t: AITask): Record<string, AITask> {
  const prev = tasks[t.id];
  if (prev && prev.seq > t.seq) return tasks;
  return { ...tasks, [t.id]: t };
}

/** 积分显示：最多两位小数 */
export const fmtPts = (v: number) => String(Math.round(v * 1e6) / 1e6);
let toastSeq = 0;
/** 用户关掉过「AI 正在剪辑」提示的那次剪辑 */
let dismissed = "";

/** 正在执行的计划（含暂停）；执行期间时间线不能手动修改。单个操作一步就写完，不拦用户 */
export const livePlan = (s: Pick<State, "plans" | "project">) =>
  s.plans.find((p) => p.projectId === s.project?.id && (p.status === "running" || p.status === "paused") && p.kind !== "single");

const working = (s: Pick<State, "plans" | "project">) => s.plans.some((p) => p.projectId === s.project?.id && p.status === "running");

// Catalog and account events can arrive while a previous local HTTP read
// is still pending. Order by request, not revision (rollback is legitimate).
let catalogRead = 0, cloudRead = 0;
let disconnected = false;
function switchingAccount(): AICatalog {
  return { groups: [], capabilities: [], billingLocked: true, source: "builtin", version: "",
    release: { revision: 0, version: "", plans: [] } };
}
function paused(c?: AICatalog): AICatalog | undefined {
  if (!c) return;
  return { ...c, billingLocked: true, configOffline: true, testAccess:false,
    capabilities: c.capabilities.map(cap => ({ ...cap, services: cap.services.filter(s => !s.cloud) }))
      .filter(cap => cap.services.length) };
}

/** 用户最近一次动手的时刻；动鼠标不算 */
let handsAt = -Infinity;
if (typeof window !== "undefined")
  for (const e of ["pointerdown", "keydown", "wheel"]) window.addEventListener(e, () => { handsAt = performance.now(); }, { capture: true, passive: true });
/** 用户正在手动编辑：不能把界面切走 */
function handsBusy(st: State): boolean {
  if (document.querySelector(".modal-mask, .hh-layer")) return true;
  if (st.view === "home") return false;
  const el = document.activeElement;
  const typing = el instanceof HTMLElement && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable);
  return typing || st.playing || performance.now() - handsAt < 8000;
}

/** 以引擎为准刷新计划状态。漏掉一条结束事件时，界面不能一直以为还在执行 */
export async function syncPlans() {
  const id = useCut.getState().project?.id;
  if (!id) return;
  const r = await api.plans(id).catch(() => undefined);
  if (!r || useCut.getState().project?.id !== id) return;
  useCut.setState({ plans: r.plans });
  void syncAgentRuns();
  if (!livePlan(useCut.getState())) clearCrew(undefined, true);
}

/** 以引擎为准刷新 Agent 任务：断线重连、重新打开草稿后接上当前状态 */
export async function syncAgentRuns() {
  const id = useCut.getState().project?.id;
  if (!id) return;
  const r = await api.agentRuns(id).catch(() => undefined);
  if (r && useCut.getState().project?.id === id) useCut.setState({ agentRuns: r.runs });
}

/** 进复合片段之前外面的样子，返回时还原 */
let outside: { playheadUs: number; pxPerSec: number; selection: string[]; region?: Region }[] = [];

/** 引擎给的总是整个草稿。这里存成 whole，再按 inside 换成正在编辑的那一层，别处不用关心 */
const views = new WeakSet<Project>();
function layered(s: State, n: Partial<State>): Partial<State> {
  if (!("project" in n) && !("inside" in n)) return n;
  const given = n.project;
  const whole = "project" in n ? (given && views.has(given) ? s.whole : given) : s.whole;
  const path = n.inside ?? (whole?.id === s.whole?.id ? s.inside : []);
  if (!whole) { editing.compound = ""; return { ...n, whole, project: whole, inside: [] }; }
  const { project, path: inside } = descend(whole, path);
  if (project !== whole) views.add(project);
  editing.project = whole.id;
  editing.compound = inside.at(-1) || "";
  if (inside.length < outside.length) outside.length = inside.length; // 撤销以后那一层没有了
  return { ...n, whole, project, inside };
}

export const useCut = create<State>((put, get) => {
  const set: typeof put = (partial) => put((s) => layered(s, typeof partial === "function" ? partial(s) : partial));
  return {
  view: "home",
  inside: [],
  async enter(id) {
    await flushLater();
    const s = get(), c = findClip(s.project, id)?.clip;
    if (!s.project || !isCompound(c)) return;
    const local = s.playheadUs - c.startUs, on = local >= 0 && local < c.durationUs;
    outside.push({ playheadUs: s.playheadUs, pxPerSec: s.pxPerSec, selection: [id], region: s.regions[s.project.id] });
    set({ inside: [...s.inside, id], selection: [], playing: false, trial: undefined, playheadUs: on ? Math.max(0, srcAt(c, local)) : 0, regions: { ...s.regions, [s.project.id]: {} } });
  },
  leave(depth) {
    const s = get(), to = Math.max(0, depth ?? s.inside.length - 1);
    if (!s.project || to >= s.inside.length) return;
    const back = outside[to];
    set({ inside: s.inside.slice(0, to), selection: back?.selection ?? [], playing: false, trial: undefined, ...(back ? { playheadUs: back.playheadUs, pxPerSec: back.pxPerSec, regions: { ...s.regions, [s.project.id]: back.region || {} } } : { playheadUs: 0 }) });
    window.dispatchEvent(new Event("cut-show-playhead"));
  },
  projects: [],
  history: { canUndo: false, canRedo: false },
  selection: [],
  mediaSel: [],
  folderSel: [],
  tool: "select",
  setTool: (tool) => set({ tool }),
  playheadUs: 0,
  playing: false,
  pxPerSec: 80,
  regions: {},
  leftTab: "media",
  agentOpen: false,
  agentTab: storedDockTab(),
  openTabs: [],
  running: {},
  agentRuns: [],
  dismissElsewhere: () => {
    dismissed = get().aiElsewhere?.stream || "";
    set({ aiElsewhere: undefined });
  },
  async goElsewhere() {
    const to = get().aiElsewhere;
    if (!to) return;
    try {
      await get().openProject(to.id);
    } catch (e: any) {
      set({ aiElsewhere: undefined });
      get().toast(e.message || "草稿打不开", "err");
    }
  },
  setAgentTab: (t) => {
    localStorage.setItem(DOCK_TAB, t);
    localStorage.setItem(DOCK_COLLAPSED, "");
    set({ agentTab: t, agentOpen: true });
  },
  clipboard: [],
  copyClips: (ids) => {
    const real = ids.filter((i) => !i.startsWith("tr:"));
    if (!real.length) return;
    set({ clipboard: real });
    const paste = keyText(get().settings.shortcuts, "paste");
    get().toast(`已复制 ${real.length} 个片段${paste && `，${paste} 粘贴到播放头`}`, "info");
  },
  async pasteClips(atUs) {
    const p = get().project;
    const ids = get().clipboard.filter((id) => findClip(p, id));
    if (!p || !ids.length) {
      if (get().clipboard.length) get().toast("复制的片段已经不在了", "info");
      return;
    }
    await get().apply([{ type: "paste_clips", args: { clipIds: ids, atUs: Math.round(atUs ?? get().playheadUs) } }], "粘贴");
  },
  plans: [],
  tasks: {},
  cloud: { url: "", loggedIn: false },
  loginOpen: false,
  settings: { requirePlanApproval: true, cursors: 6, pace: 2 },
  clients: {},
  toasts: [],
  busy: false,
  exports: [],
  queueOpen: false,
  settingsTab: null,
  openSettings: (tab = "general") => set({ settingsTab: tab === "account" ? "credits" : tab }),
  wizard: null,
  setWizard: (v) => set({ wizard: v }),
  storyboardOpen: false,
  setStoryboardOpen: (v) => set({ storyboardOpen: v }),
  sbStage: "",
  setHoverPlan: (id) => set({ hoverPlan: id }),

  async sendChat(text, translate, filmQuote) {
    get().leave(0); // 对话改的是整条时间线
    const st = get();
    const p = st.project;
    if (!p) return false;
    try {
      const chat = await api.chatSend(p.id, p.rev, text, st.selection, Math.round(st.playheadUs), translate, filmQuote);
      // 模型很快时，这一轮的结果事件可能比这个回包先到：不要用旧状态覆盖
      const cur = get().chat;
      if (get().project?.id === p.id && (!cur || cur.messages.length <= chat.messages.length)) set({ chat });
      return true;
    } catch (e: any) {
      st.toast(e.message, "err");
      return false;
    }
  },

  async stopChat() {
    const p = get().project;
    if (p) await api.chatStop(p.id).catch(e => get().toast(e.message || "停止生成失败，请重试", "err"));
  },

  async resetChat() {
    const p = get().project;
    if (!p) return;
    try {
      const chat = await api.chatReset(p.id);
      if (get().project?.id === p.id) set({ chat });
    } catch (e: any) {
      get().toast(e.message, "err");
    }
  },

  async planAction(id, action) {
    try {
      if (action === "pause") await api.planPause(id);
      else if (action === "resume") await api.planResume(id);
      else if (action === "stop") await api.planStop(id);
      else if (action === "discard") await api.discard(id);
      else {
        await api.planUndo(id);
        await get().reloadProject();
        get().toast("已撤销这一轮", "ok");
      }
    } catch (e: any) {
      get().toast(e.message, "info");
    }
  },

  async boot() {
    const info = await api.info();
    setLanes(info.lanes);
    set({ info, settings: info.settings });
    void get().refreshCatalog(true);
    applyLocalPrefs(info.settings);
    const ws = loadWorkspace(info.workspace, (text) => get().toast(text, "err"));
    localStorage.removeItem(OPEN_TABS); // 旧版存在这里
    const active = info.activeProjectId, last = ws.last && ws.tabs?.includes(ws.last) ? ws.last : "";
    let ids = sessionTabs();
    if (!ids) {
      ids = ws.restoreTabs ? ws.tabs || [] : [active || last].filter(Boolean);
      if (!ws.restoreTabs && !active) brought = last;
    }
    set({ openTabs: ids.map((id) => ({ id, name: "" })) });
    await get().refreshProjects();
    get().loadExports().catch(() => undefined);
    get().loadCloud().catch(() => undefined);
    // 已打开时被花花工具箱再次唤起（可能换了账号）：回到窗口就重新读一次账号
    window.addEventListener("focus", () => {
      void get().loadCloud().catch(() => undefined);
      void get().refreshCatalog(true);
    });
    const es = new EventSource(eventsUrl());
    // 云端目录在引擎后台刷新；连上事件流（含断线重连）后再取一次，避免错过刷新事件
    es.onerror = () => {
      disconnected = true;
      ++cloudRead;
      set({cloud:{...get().cloud,balance:undefined,balanceStatus:"offline"}});
      ++catalogRead;
      const { catalog, chat } = get();
      set({ catalog: paused(catalog), chat: chat && { ...chat, service: undefined } });
    };
    es.onopen = () => {
      const p = get().project;
      // 断线期间引擎可能重启过：草稿以引擎为准（版本号可能更小），执行中的计划也可能已经没了
      if (disconnected && p) {
        set({ project: { ...get().whole!, rev: -1 } });
        void api.chat(p.id).then(chat => {
          if (get().project?.id === p.id) set({ chat });
        }).catch(() => undefined);
      }
      disconnected = false;
      if (p) {
        get().reloadProject().catch(() => undefined);
        void syncPlans();
      }
      void get().loadCloud().catch(() => undefined);
      void get().refreshCatalog(true);
    };
    const flow = landings<EngineEvent>((ev) => {
      try {
        get().onEvent(ev);
      } catch {
        /* 一条处理不了，不连累后面的 */
      }
    }, (ev) => get().view === "editor" && ev.projectId === get().project?.id, lookAt);
    es.onmessage = (m) => {
      try {
        flow.push(JSON.parse(m.data));
      } catch {
        /* 忽略坏消息 */
      }
    };
    if (info.activeProjectId) await get().openProject(info.activeProjectId).catch(() => undefined);
  },

  goHome() {
    get().leave(0);
    const cur = get().project;
    if (cur) places.set(cur.id, { playheadUs: get().playheadUs, pxPerSec: get().pxPerSec });
    set({ storyboardOpen: false, view: "home", playing: false, selection: [], mediaSel: [], folderSel: [] });
    void settleEdits().then(() => get().refreshProjects());
  },

  async refreshProjects() {
    const r = await api.projects();
    // 标签跟着草稿走：改名同步，已删除的关掉
    const names = new Map(r.projects.map((p) => [p.id, p.name]));
    const openTabs = get().openTabs.filter((t) => names.has(t.id)).map((t) => ({ id: t.id, name: names.get(t.id)! }));
    keepTabs(openTabs);
    set({ projects: r.projects, openTabs });
  },

  closeTab: (id) => get().closeTabs([id]),

  async closeTabs(ids, stay) {
    const { project } = get();
    // 草稿本来就随改随存；这里等最后一次修改写完再关
    await settleEdits();
    const tabs = get().openTabs, at = tabs.findIndex((t) => t.id === project?.id);
    const rest = tabs.filter((t) => !ids.includes(t.id));
    if (rest.length === tabs.length) return;
    keepTabs(rest);
    set({ openTabs: rest });
    if (get().view !== "editor" || !project || get().project?.id !== project.id || !ids.includes(project.id)) return;
    const next = rest.find((t) => t.id === stay) ?? rest[Math.min(Math.max(0, at), rest.length - 1)];
    if (next) await get().openProject(next.id);
    else get().goHome();
  },

  moveTab(id, to) {
    const tabs = [...get().openTabs], from = tabs.findIndex((t) => t.id === id);
    if (from < 0 || from === to || to < 0 || to >= tabs.length) return;
    tabs.splice(to, 0, ...tabs.splice(from, 1));
    keepTabs(tabs);
    set({ openTabs: tabs });
  },

  async openProject(id) {
    const seq = ++openSeq;
    get().leave(0); // 换草稿或重新打开，都从主时间线开始
    const from = get().project;
    if (from && from.id !== id) places.set(from.id, { playheadUs: get().playheadUs, pxPerSec: get().pxPerSec });
    set({ playing: false });
    await settleEdits();
    const r = await api.project(id);
    await api.open(id);
    const [plans, tasks] = await Promise.all([
      api.plans(id).catch(() => ({ plans: [] as EditPlan[] })),
      api.aiTasks(id).catch(() => ({ tasks: [] as AITask[] })),
    ]);
    const others = Object.fromEntries(Object.entries(get().tasks).filter(([, t]) => t.projectId !== id));
    for (const t of tasks.tasks) others[t.id] = t;
    if (seq !== openSeq) return; // 连点了别的标签，以最后一次为准
    const known = get().openTabs;
    const openTabs = known.some((t) => t.id === id) ? known.map((t) => (t.id === id ? { id, name: r.project.name } : t)) : [...known, { id, name: r.project.name }];
    keepTabs(openTabs, id);
    if (brought === id) brought = "";
    const at = places.get(id);
    const running = { ...get().running, [id]: plans.plans.some((p) => ["running", "queued", "paused"].includes(p.status)) };
    set({ openTabs, running, ...(at ? { pxPerSec: at.pxPerSec } : timelineEnd(r.project) ? {} : { pxPerSec: 80 }) }); // 空草稿不沿用上一份的缩放
    if (get().aiElsewhere?.id === id) set({ aiElsewhere: undefined });
    crewFollow.to = undefined;
    set({ view: "editor", project: r.project, history: r.history, inside: [], selection: [], mediaSel: [], folderSel: [], playheadUs: at?.playheadUs ?? 0, playing: false, plans: plans.plans, tasks: others, agentOpen: get().agentOpen || (!localStorage.getItem(DOCK_COLLAPSED) && innerWidth >= 1200), analysis: undefined, storyboard: undefined, sbStage: "", chat: undefined, agentRuns: [], hoverPlan: undefined });
    if (r.project.media.length) {
      void api.recoverMedia(id, r.project.rev).then(async ({count,missing})=>{
        if (get().project?.id!==id || seq!==openSeq) return;
        if (count) {
          await get().reloadProject(true);
          if (get().project?.id===id) get().toast(`已重新连接 ${count} 份素材${missing ? `，另有 ${missing} 份仍离线` : ""}`, "info");
        }
      }).catch(()=>undefined);
    }
    void syncAgentRuns();
    Promise.all([api.analysis(id), api.storyboard(id)])
      .then(([analysis, storyboard]) => get().project?.id === id && set({ analysis, storyboard }))
      .catch(() => undefined);
    api.chat(id).then((chat) => get().project?.id === id && set({ chat })).catch(() => undefined);
  },

  async createProject(o, paths) {
    const p = await api.createProject(o);
    await get().openProject(p.id);
    if (paths?.length) void get().importPaths(paths, "", p.id); // 进度和失败原因在素材栏里看
  },

  async deleteProject(id) {
    await api.deleteProject(id);
    await get().refreshProjects();
  },

  async reloadProject(gently) {
    const cur = get().project;
    if (!cur) return;
    const seq = ++reloadSeq;
    const r = await api.project(cur.id);
    const current = get().project;
    if (!current || current.id !== cur.id || current.rev > r.project.rev ||
        (current.rev === r.project.rev && seq !== reloadSeq)) return;
    if (gently && current.rev >= 0 && r.project.rev > current.rev) {
      set({ history: r.history });
      scheduleRefresh(get, cur.id, r.project.rev); // 过一会儿还没跟上，说明断档了，再整份重读
      return;
    }
    const ids = new Set<string>();
    set({ project: r.project, history: r.history });
    get().project!.tracks.forEach((t) => t.clips.forEach((c) => ids.add(c.id))); // 在复合片段里面时，看的是里面
    if (get().selection.some((s) => !ids.has(s))) set({ selection: get().selection.filter((s) => ids.has(s)) });
  },

  async apply(ops, label, onDone) {
    if (hasLater()) await flushLater(); // 刚连点过数值、还没写进去的先写
    const p = get().project;
    if (!p || ops.length === 0) return false;
    if (livePlan(get())) {
      get().toast("正在执行剪辑计划，按 Esc 停止后再修改", "info");
      void syncPlans();
      return false;
    }
    const work = api.ops(p.id, ops.map((o) => ({ ...o, args: roundUs(o.args) })), label);
    pendingOps.add(work);
    try {
      const r = await work;
      // 等待期间可能已经切到别的草稿：修改已经保存，只是不要盖掉当前画面
      if (get().project?.id === p.id) set({ project: r.project, history: r.history });
      if (r.project.name !== p.name) set({ openTabs: get().openTabs.map((t) => (t.id === p.id ? { ...t, name: r.project.name } : t)) });
      onDone?.(r.results || []);
      return true;
    } catch (e: any) {
      get().toast(e.message, "err");
      return false;
    } finally {
      pendingOps.delete(work);
    }
  },

  async undo() {
    await flushLater();
    const p = get().project;
    if (!p) return;
    try {
      const r = await api.undo(p.id);
      if (get().project?.id === p.id) set({ project: r.project, history: r.history });
    } catch (e: any) {
      get().toast(e.message, "info");
    }
  },

  async redo() {
    await flushLater();
    const p = get().project;
    if (!p) return;
    try {
      const r = await api.redo(p.id);
      if (get().project?.id === p.id) set({ project: r.project, history: r.history });
    } catch (e: any) {
      get().toast(e.message, "info");
    }
  },

  async importPaths(paths, folder, projectId) {
    const id = projectId || get().project?.id;
    if (id && paths.length) await queueImport({ projectId: id, paths, folder });
  },

  select: (ids) => set({ selection: ids, mediaSel: [], folderSel: [] }),
  selectMedia: (ids, folders = []) => set({ mediaSel: ids, folderSel: folders, ...(ids.length || folders.length ? { selection: [] } : {}) }),
  // 执行中用户自己拖了播放头或开始播放：不再抢，点「恢复跟随」才继续
  seek: (us) => {
    if (!get().playing && working(get())) userScrolled(true);
    set({ playheadUs: Math.max(0, us) });
  },
  setPlaying: (v) => {
    if (v && working(get())) userScrolled(true);
    set({ playing: v });
  },
  // 选定区域是给导出用的，只在主时间线上有
  setRegion: (id, r) => set((s) => (s.inside.length ? {} : { regions: { ...s.regions, [id]: r || {} } })),
  // 执行中用户自己缩放也算接手，不再自动缩放滚动；auto 是跟随和自动看全用的
  setZoom: (px, auto) => {
    if (!auto && working(get())) userScrolled(true);
    set((s) => ({ pxPerSec: Math.min(MAX_ZOOM, Math.max(minZoom(shownProject(s)), px)) }));
  },
  setLeftTab: (t) => set({ leftTab: t }),
  setAgentOpen: (v) => {
    // 宽屏默认展开；用户收起后记住
    localStorage.setItem(DOCK_COLLAPSED, v ? "" : "1");
    set({ agentOpen: v });
  },

  async saveSettings(s) {
    const wanted = { ...get().settings, ...s };
    const next = await api.saveSettings(wanted);
    set({ settings: keepKeys(next) });
    applyLocalPrefs(next);
  },

  saveShortcuts(keys) {
    keysPending = keys;
    set({ settings: keepKeys(get().settings) });
    keysSaving = keysSaving.then(async () => {
      if (keysPending !== keys) return; // 又改了，只写最后一次
      try {
        await api.saveSettings(get().settings);
        if (keysPending === keys) keysPending = undefined;
      } catch (e: any) {
        const saved = await api.settings().catch(() => null);
        if (keysPending !== keys) return;
        keysPending = undefined;
        if (saved) set({ settings: { ...get().settings, shortcuts: saved.shortcuts } });
        get().toast(`快捷键没有保存：${e.message || "剪辑引擎没有响应"}，请再改一次`, "err");
      }
    });
  },

  async runAI(capability, serviceId, input) {
    const p = get().project;
    if (!p) return;
    if (get().inside.length) return void get().toast("这个功能处理整条时间线，先返回主时间线再用", "info");
    try {
      const t = await api.runAI(p.id, capability, serviceId, input);
      set({ tasks: mergeTask(get().tasks, t), ...(t.cloud ? {} : reveal(get().agentOpen, get().agentTab)) });
      return t;
    } catch (e: any) {
      if (/登录/.test(e.message)) get().setLoginOpen(true);
      get().toast(e.message, "err");
    }
  },

  async pauseAI(id) {
    try {
      const t = await api.aiPause(id);
      set({ tasks: mergeTask(get().tasks, t) });
      get().toast("已暂停 · 这次的积分已退回", "ok");
    } catch (e: any) {
      get().toast(e.message, "err");
    }
  },

  async rerunAI(id, input) {
    try {
      const t = await api.aiRerun(id, input);
      set({ tasks: mergeTask(get().tasks, t) });
    } catch (e: any) {
      if (/登录/.test(e.message)) get().setLoginOpen(true);
      get().toast(e.message, "err");
    }
  },

  async dismissAI(id) {
    await api.aiDismiss(id).catch(() => undefined);
    const next = { ...get().tasks };
    delete next[id];
    set({ tasks: next });
  },

  async refreshCatalog(force = false) {
    const read = ++catalogRead;
    try {
      const catalog = await api.catalog(force);
      if (read !== catalogRead || disconnected) return;
      const { cloud, project, chat } = get();
      if (catalog.configOwner && (!cloud.loggedIn || cloud.user?.id !== catalog.configOwner)) {
        set({ catalog: switchingAccount(), chat: chat && { ...chat, service: undefined } });
        return;
      }
      set({ catalog, chat: chat && { ...chat, service: undefined } });
      if (project && chat && !catalog.billingLocked && !catalog.configOffline) {
        api.chat(project.id).then(next => {
          const now = get();
          if (read === catalogRead && now.project?.id === project.id && now.chat)
            set({ chat: { ...now.chat, service: next.service } });
        }).catch(() => undefined);
      }
    } catch {
      if (read !== catalogRead) return;
      const { catalog, chat } = get();
      set({ catalog: paused(catalog), chat: chat && { ...chat, service: undefined } });
    }
  },

  async loadCloud() {
    const read = ++cloudRead;
    const prior = get().cloud;
    if (prior.balance == null) set({cloud:{...prior,error:undefined,balanceStatus:"loading"}});
    let cloud: CloudState;
    try {
      cloud = await api.cloud();
    } catch {
      if (read===cloudRead) set({cloud:{...get().cloud,balance:undefined,balanceStatus:"offline"}});
      return;
    }
    const valid=cloud.loggedIn && !!cloud.user?.id && typeof cloud.balance==="number" && Number.isFinite(cloud.balance) && cloud.balance>=0 && !cloud.error;
    if(!valid) cloud.balance=undefined;
    cloud.balanceStatus=cloud.error?"offline":!cloud.loggedIn?"signedOut":valid?"ready":"unknown";
    if (read !== cloudRead) return;
    const previous = get().cloud;
    if (cloud.loggedIn !== previous.loggedIn || cloud.user?.id !== previous.user?.id ||
        cloud.url !== previous.url || !get().catalog?.version) {
      ++catalogRead;
      const { chat } = get();
      set({ cloud, catalog: switchingAccount(), chat: chat && { ...chat, service: undefined } });
      await get().refreshCatalog(true);
    } else set({ cloud });
  },

  // 从花花工具箱打开时账号自动同步，这里只提示；连自己的服务器时打开登录表单
  setLoginOpen(v) {
    if (v && get().cloud.signIn) get().openSettings("credits");
    else if (v) get().toast(ACCOUNT_HINT, "info");
  },

  async logout() {
    await api.cloudLogout();
    await get().loadCloud();
    await get().refreshCatalog(true);
  },

  async loadExports(probeHW = false) {
    const r = await api.exports(probeHW);
    const { jobs, ...rest } = r;
    set({ exports: jobs || [], exportInfo: rest });
  },

  async startExport(options) {
    await flushLater();
    const p = get().project;
    if (!p) return false;
    try {
      const j = await api.exportStart(p.id, options);
      set({ exports: [j, ...get().exports.filter((x) => x.id !== j.id)], queueOpen: true });
      return true;
    } catch (e: any) {
      get().toast(e.message, "err");
      return false;
    }
  },

  setQueueOpen(v) {
    set({ queueOpen: v });
  },

  toast(text, tone = "info") {
    const id = ++toastSeq;
    set({ toasts: [...get().toasts, { id, text, tone }] });
    window.setTimeout(() => set({ toasts: get().toasts.filter((t) => t.id !== id) }), 3200);
  },

  onEvent(ev) {
    const st = get();
    const cur = st.project;
    switch (ev.type) {
      case "projects.changed":
        if (st.view === "home") st.refreshProjects();
        return;
      case "open":
        if (!ev.projectId || (ev.projectId === cur?.id && st.view === "editor")) return;
        // 上次那份只是自动带上来的，用户没点开过：不跟工具打开的草稿摆在一起
        if (brought && brought !== ev.projectId && !useLayout.getState().restoreTabs) void st.closeTabs([brought]);
        brought = "";
        // 首页、或者手上没在动：直接切过去。正在改别的草稿时只提示，不抢走
        if (!handsBusy(st)) {
          st.openProject(ev.projectId).catch(() => undefined);
          return;
        }
        set({ aiElsewhere: { id: ev.projectId, name: ev.data?.name || "新草稿", at: Date.now() } });
        if (cur) void api.open(cur.id).catch(() => undefined); // 告诉引擎界面仍在看这一份
        return;
      case "settings":
        set({ settings: keepKeys(ev.data) });
        applyLocalPrefs(ev.data);
        return;
      case "mcp.client": {
        const name = ev.data?.name || "MCP";
        set({ clients: { ...st.clients, [name]: Date.now() } });
        st.toast(`${name} 已连接`, "ok");
        if (ev.data?.prompt)
          window.dispatchEvent(new CustomEvent("cut-method",{detail:name}));
        return;
      }
      case "mcp.call": {
        const name = ev.data?.client || "MCP";
        set({ clients: { ...st.clients, [name]: Date.now() } });
        return;
      }
      case "export": {
        const j = ev.data as ExportJob;
        const prev = st.exports.find((x) => x.id === j.id);
        set({ exports: prev ? st.exports.map((x) => (x.id === j.id ? j : x)) : [j, ...st.exports] });
        if (prev && prev.status !== j.status) {
          if (j.status === "done") {
            st.toast(`导出完成 · ${j.output.split(/[\\/]/).pop()}`, "ok");
            window.dispatchEvent(new CustomEvent("cut-export-done", { detail: j }));
          } else if (j.status === "failed") st.toast(j.error || "导出失败", "err");
        }
        return;
      }
      case "export.removed": {
        const id = ev.data?.id;
        set({ exports: id === "*" ? st.exports.filter((x) => x.status === "queued" || x.status === "running") : st.exports.filter((x) => x.id !== id) });
        return;
      }
      case "export.sprites":
        import("@/editor/sprites")
          .then((m) => m.renderSprites(ev.data as SpriteRequest))
          .catch((e) => st.toast(`文字画面：${e.message}`, "err"));
        return;
      case "ai.task": {
        const t = ev.data as AITask;
        const prev = st.tasks[t.id];
        set({ tasks: mergeTask(st.tasks, t) });
        if (prev?.status !== t.status) {
          if (t.status === "failed") st.toast((t.error || "AI 任务失败") + (t.cloud ? " · 扣费状态请查看设置中的积分明细" : ""), "err");
          if (t.status === "done" && t.serviceId === "asr.local") st.toast(`写入 ${t.result?.count ?? 0} 条字幕，本机识别，没有扣积分${t.result?.script ? "。已按剧本校对文字" : ""}`, "ok");
          if (t.status === "done" && t.cloud) st.toast(`${t.service || "AI"} 已生成${t.cost > 0 ? ` · 累计 ${t.cost} 积分` : " · 请在积分明细核对扣费状态"}`, "ok");
        }
        return;
      }
      case "sound.job": // 声音设计的任务在 editor/design/state.ts 里处理，别的草稿的也要
      case "sound.config":
        window.dispatchEvent(new CustomEvent("cut-" + ev.type, { detail: ev.data }));
        if (ev.type === "sound.job") tellKept(ev.data);
        return;
      case "import.progress":
        onImportProgress(ev.data);
        return;
      case "cloud.balance":
        void st.loadCloud().catch(() => undefined);
        return;
      case "cloud.changed":
        ++catalogRead;
        set({ catalog: switchingAccount(), cloud: { url: "", loggedIn: false, signIn: get().cloud.signIn, balanceStatus:"loading" },
          chat: st.chat && { ...st.chat, service: undefined } });
        st.loadCloud().catch(() => undefined);
        return;
      case "speech":
      case "speech.run":
        onSpeechEvent(ev.type, ev.data, ev.projectId);
        return;
      case "ai.catalog":
        void st.refreshCatalog();
        return;
      case "play":
        if (cur && ev.projectId === cur.id) askSources(cur.id, 120);
        return;
      case "reverse":
        if (cur && ev.projectId === cur.id) void askReverse(cur);
        return;
      case "analysis":
        if (cur && ev.projectId === cur.id) set({ analysis: ev.data as AnalysisState });
        return;
      case "storyboard":
        if (cur && ev.projectId === cur.id) set({ storyboard: ev.data as Storyboard, sbStage: (ev.data as Storyboard).status === "generating" ? st.sbStage : "" });
        return;
      case "chat":
        if (cur && ev.projectId === cur.id) set({ chat: ev.data as ChatState });
        return;
      case "agent": {
        const run = ev.data as AgentRun;
        if (!cur || run.projectId !== cur.id) return;
        const before = st.agentRuns.find((r) => r.id === run.id);
        // 流式推送可能晚到，旧状态不能盖住新状态
        if (before && Date.parse(before.updatedAt) > Date.parse(run.updatedAt)) return;
        set({ agentRuns: [run, ...st.agentRuns.filter((r) => r.id !== run.id)] });
        if (before && before.billing !== run.billing) void st.loadCloud().catch(() => undefined);
        return;
      }
      case "storyboard.progress":
        if (cur && ev.projectId === cur.id) set({ sbStage: ev.data?.stage || "" });
        return;
      case "plan": {
        const plan = ev.data as EditPlan;
        const live = ["running", "queued", "paused"].includes(plan.status);
        if (!!st.running[plan.projectId] !== live) set({ running: { ...st.running, [plan.projectId]: live } });
        if (plan.streamId && live && (st.view === "home" || plan.projectId !== cur?.id)) {
          if (plan.streamId !== dismissed) set({ aiElsewhere: { id: plan.projectId, name: ev.label || "草稿", at: Date.now(), stream: plan.streamId } });
        }
        if (cur && plan.projectId === cur.id && live) {
          crewFollow.begin(plan.streamId || plan.id);
          if (plan.status === "running") crewFollow.leaveHome(plan.id, st.playheadUs);
        }
        if (cur && plan.projectId !== cur.id) return; // 别的草稿在后台继续执行，只更新标签上的状态点
        const rest = st.plans.filter((p) => p.id !== plan.id);
        const before = st.plans.find((p) => p.id === plan.id);
        if (plan.status === "running" && before?.status !== "running" && plan.kind !== "single" && st.inside.length) {
          st.leave(0); // 计划改的是整条时间线，回到外面才看得见
          st.toast("开始执行剪辑计划，已回到主时间线", "info");
        }
        set({ plans: [plan, ...rest], ...(plan.status === "pending" ? reveal(st.agentOpen, st.agentTab) : {}) });
        if (plan.status === "done" && before?.status !== "done" && !plan.streamId) { // 外接工具一批接一批，进度看计划卡，不连着弹提示
          st.toast(`「${plan.title}」完成`, "ok");
        }
        // 计划结束时撤销栈多了一项（或撤销 / 重做改了它的状态）：刷新历史，「撤销这一轮」按钮才对得上
        const ended = ["done", "failed", "stopped"].includes(plan.status);
        if (ended && plan.status !== "done") {
          const home = crewFollow.backHome(plan.id);
          if (home !== undefined && !st.playing) set({ playheadUs: home });
        }
        if (ended) clearCrew(plan.id, plan.status === "done");
        if (plan.status === "stopped" && before && before.status !== "stopped") st.toast(plan.error || "已停止，时间线已恢复", "info");
        if (ended && (before?.status !== plan.status || before?.undone !== plan.undone)) get().reloadProject(true).catch(() => undefined);
        return;
      }
      case "plan.patch": {
        if (!cur || ev.projectId !== cur.id || !ev.rev || ev.rev <= cur.rev) return;
        const base = st.whole!, patch = ev.data as { base: number; order: string[]; tracks: Record<string, Project["tracks"][number]>; updatedAt: string; markers?: Project["markers"]; /** 导入素材 */ bin?: Pick<Project, "media" | "folders" | "width" | "height"> };
        if (cur.rev !== patch.base) {
          scheduleRefresh(get, cur.id, ev.rev);
          return;
        }
        const old = new Map(base.tracks.map(t => [t.id, t]));
        const tracks = patch.order.map(id => patch.tracks[id] || old.get(id)!);
        if (tracks.some(t => !t)) {
          scheduleRefresh(get, cur.id, ev.rev);
          return;
        }
        const project = { ...base, ...patch.bin, tracks, markers: patch.markers ?? base.markers, rev: ev.rev, updatedAt: patch.updatedAt };
        const view = descend(project, st.inside).project;
        const selection = st.selection.filter(id => findClip(view, id));
        if (!st.settings.followOff && !st.inside.length) crewFollow.to = landedAt(base, project, ev.results?.[0]?.clipIds ?? []) ?? crewFollow.to;
        const history = ev.actor?.kind === "mcp" ? { canUndo: true, canRedo: false, undoLabel: ev.label } : st.history;
        set({ project, selection, history });
        return;
      }
      case "plan.step": {
        if (!cur || ev.projectId !== cur.id) return;
        const d = ev.data as { planId: string; index: number; status: string; cursor: number };
        const plan = st.plans.find((p) => p.id === d.planId);
        if (plan) {
          const steps = plan.steps.map((s, i) => (i === d.index ? { ...s, status: d.status as any, cursor: d.cursor } : s));
          set({ plans: st.plans.map((p) => (p.id === plan.id ? { ...p, steps } : p)) });
        }
        onPlanStep(ev.data);
        return;
      }
      case "mcp.step":
        // 对话改片仍随预览带着光标；其余的光标由 plan.step 驱动
        if (cur && ev.projectId === cur.id && ev.data?.crew) onDirectEdit(ev.data.batch, ev.actor?.cursor ?? 0, ev.data.crew);
        return;
      case "project.changed": {
        if (!cur || ev.projectId !== cur.id) return;
        if (ev.actor?.kind === "ui" && ev.rev === cur.rev) return; // 自己刚改的，已经是最新
        scheduleRefresh(get, cur.id, ev.rev);
        return;
      }
    }
  },
  };
});
// 组件里直接用 useCut.setState 写入草稿的，也走同一套
const plainSet = useCut.setState;
useCut.setState = ((partial: Partial<State> | ((s: State) => Partial<State>)) => plainSet((s) => layered(s, typeof partial === "function" ? partial(s) : partial))) as typeof useCut.setState;

// 比界面先知道文件换过，重画时地址已经是新的
useCut.subscribe((s, old) => { if (s.project && s.project.media !== old.project?.media) noteEditions(s.project.media); });

export const MAX_ZOOM = 800;
/** 时间线可见宽度（像素），由时间线组件更新 */
export const timelineView = { room: 900 };
/** 看全整条片子要缩到多小，右侧留一点空 */
export const fitZoom = (p?: Project) => (timelineView.room * 0.86 * 1e6) / Math.max(1, timelineEnd(p));
/** 最小缩放：短片是每秒 4 像素；片子长到这样还看不全时，放宽到正好看全 */
export const minZoom = (p?: Project) => Math.min(4, Math.max(0.001, fitZoom(p)));
export const timelineEnd = (p?: Project) =>
  p ? p.tracks.reduce((m, t) => Math.max(m, ...t.clips.map((c) => c.startUs + c.durationUs), 0), 0) : 0;

export const findClip = (p: Project | undefined, id: string) => {
  if (!p) return undefined;
  return locate(p, id); // 附在片段上的特效、转场也能按编号找到
};

export const secToUs = (s: number) => Math.round(s * US);
