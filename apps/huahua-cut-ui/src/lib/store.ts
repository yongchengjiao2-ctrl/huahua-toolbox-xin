import { create } from "zustand";
import { api, eventsUrl } from "./api";
import type { ChatState, AnalysisState, Storyboard, AICatalog, AIInput, AITask, CloudState, EditPlan, EngineEvent, EngineInfo, ExportInfo, ExportJob, ExportOptions, HistoryInfo, Op, Project, ProjectOptions, ProjectSummary, Settings, SpriteRequest } from "./types";
import { CURSOR_COLORS, US } from "./util";

/** 没有同步到账号时的统一提示 */
export const ACCOUNT_HINT = "云端 AI 用花花工具箱的账号：在花花工具箱里打开花花剪辑，账号会自动同步过来";

export type DockTab = "props" | "chat" | "rough";
const DOCK_COLLAPSED = "cut-dock-collapsed";
const DOCK_TAB = "cut-dock-tab";
const storedDockTab = (): DockTab => {
  const v = localStorage.getItem(DOCK_TAB);
  return v === "chat" || v === "rough" ? v : "props";
};
/** 有新的待确认计划 / 本机任务时：面板收着就展开到 AI 助手；已经展开就不抢用户正在看的标签 */
const reveal = (open: boolean, tab: DockTab): { agentOpen: boolean; agentTab: DockTab } =>
  open ? { agentOpen: true, agentTab: tab } : { agentOpen: true, agentTab: "chat" };

export type LeftTab = "media" | "music" | "text" | "sticker" | "effect" | "transition" | "filter" | "adjust" | "ai";

/** 时间线上的协作光标：Agent 计划步骤或外部编程工具（MCP）的每次修改都会显示一个 */
export interface LiveCursor {
  key: string;
  color: string;
  label: string;
  who: string;
  trackId?: string;
  atUs: number;
  state: "moving" | "acting" | "done" | "failed";
  ts: number;
}

/** 开机动画开关要在引擎连上之前就知道，存一份到本地 */
function applyLocalPrefs(s: Settings) {
  localStorage.setItem("cut-splash-off", s.splashOff ? "1" : "");
}

export interface Toast { id: number; text: string; tone?: "ok" | "err" | "info" }

interface State {
  info?: EngineInfo;
  view: "home" | "editor";
  projects: ProjectSummary[];
  project?: Project;
  history: HistoryInfo;
  selection: string[];
  playheadUs: number;
  playing: boolean;
  pxPerSec: number;
  leftTab: LeftTab;
  /** 右侧停靠面板是否展开（收起时只留一条图标栏）。名字沿用旧的「AI 面板开关」 */
  agentOpen: boolean;
  /** 停靠面板的标签：属性（检查器）/ AI 助手（对话）/ 剪辑方案（粗剪） */
  agentTab: DockTab;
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
  cursors: Record<string, LiveCursor>;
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
  sendChat(text: string): Promise<boolean>;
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
  reloadProject(): Promise<void>;
  apply(ops: Op[], label?: string): Promise<boolean>;
  undo(): Promise<void>;
  redo(): Promise<void>;
  /** folder：导入到素材面板的哪个文件夹 */
  importPaths(paths: string[], folder?: string): Promise<void>;
  select(ids: string[]): void;
  seek(us: number): void;
  setPlaying(v: boolean): void;
  setZoom(px: number): void;
  setLeftTab(t: LeftTab): void;
  setAgentOpen(v: boolean): void;
  saveSettings(s: Partial<Settings>): Promise<void>;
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
    const wanted = pendingRefresh;
    const state = get();
    if (wanted && state.project?.id === wanted.id &&
        (wanted.rev === undefined || state.project.rev < wanted.rev))
      state.reloadProject().catch(() => undefined);
  }, 40);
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

function clipLocation(p: Project | undefined, clipId?: unknown): { trackId?: string; atUs?: number } {
  if (!p || typeof clipId !== "string") return {};
  for (const t of p.tracks) for (const c of t.clips) if (c.id === clipId) return { trackId: t.id, atUs: c.startUs + c.durationUs / 2 };
  return {};
}

/** 推算某个操作会落在时间线的哪里，用来让光标先「飞过去」 */
function opTarget(p: Project | undefined, op: Op): { trackId?: string; atUs: number } {
  const a = (op.args || {}) as Record<string, any>;
  const byClip = clipLocation(p, a.clipId ?? (Array.isArray(a.clipIds) ? a.clipIds[0] : undefined));
  let atUs = typeof a.atUs === "number" ? a.atUs : typeof a.startUs === "number" ? a.startUs : byClip.atUs;
  let trackId: string | undefined = typeof a.trackId === "string" && !a.trackId.startsWith("$") ? a.trackId : byClip.trackId;
  if (atUs === undefined && p) {
    const main = p.tracks.find((t) => t.main);
    if (op.type === "add_clip" && main) {
      trackId = trackId || main.id;
      atUs = main.clips.reduce((m, c) => Math.max(m, c.startUs + c.durationUs), 0);
    } else if (op.type === "set_captions" && Array.isArray(a.cues) && a.cues[0]) atUs = a.cues[0].startUs;
  }
  if (!trackId && p) {
    const kind = op.type === "add_text" || op.type === "set_captions" ? "text" : "video";
    trackId = (kind === "text" ? p.tracks.find((t) => t.kind === "text") : p.tracks.find((t) => t.main))?.id;
  }
  return { trackId, atUs: atUs ?? 0 };
}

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

export const useCut = create<State>((set, get) => ({
  view: "home",
  projects: [],
  history: { canUndo: false, canRedo: false },
  selection: [],
  playheadUs: 0,
  playing: false,
  pxPerSec: 80,
  leftTab: "media",
  agentOpen: false,
  agentTab: storedDockTab(),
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
    get().toast(`已复制 ${real.length} 个片段，Ctrl+V 粘贴到播放头`, "info");
  },
  async pasteClips(atUs) {
    const p = get().project;
    const ids = get().clipboard.filter((id) => p?.tracks.some((t) => t.clips.some((c) => c.id === id)));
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
  settings: { requirePlanApproval: true, cursors: 4, pace: 1 },
  cursors: {},
  clients: {},
  toasts: [],
  busy: false,
  exports: [],
  queueOpen: false,
  settingsTab: null,
  openSettings: (tab = "general") => set({ settingsTab: tab }),
  wizard: null,
  setWizard: (v) => set({ wizard: v }),
  storyboardOpen: false,
  setStoryboardOpen: (v) => set({ storyboardOpen: v }),
  sbStage: "",
  setHoverPlan: (id) => set({ hoverPlan: id }),

  async sendChat(text) {
    const st = get();
    const p = st.project;
    if (!p) return false;
    if (!st.cloud.loggedIn) {
      st.setLoginOpen(true);
      return false;
    }
    try {
      const chat = await api.chatSend(p.id, text, st.selection, Math.round(st.playheadUs));
      // 模型很快时，这一轮的结果事件可能比这个回包先到：不要用旧状态覆盖
      const cur = get().chat;
      if (get().project?.id === p.id && (!cur || cur.messages.length <= chat.messages.length)) set({ chat });
      return true;
    } catch (e: any) {
      if (/登录/.test(e.message)) get().setLoginOpen(true);
      st.toast(e.message, "err");
      return false;
    }
  },

  async stopChat() {
    const p = get().project;
    if (p) await api.chatStop(p.id).catch(() => undefined);
  },

  async resetChat() {
    const p = get().project;
    if (!p) return;
    try {
      set({ chat: await api.chatReset(p.id) });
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
    set({ info, settings: info.settings });
    void get().refreshCatalog(true);
    applyLocalPrefs(info.settings);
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
      disconnected = false;
      if (get().project) get().reloadProject().catch(() => undefined);
      void get().loadCloud().catch(() => undefined);
      void get().refreshCatalog(true);
    };
    es.onmessage = (m) => {
      try {
        get().onEvent(JSON.parse(m.data));
      } catch {
        /* 忽略坏消息 */
      }
    };
    if (info.activeProjectId) await get().openProject(info.activeProjectId).catch(() => undefined);
  },

  goHome() {
    set({ storyboardOpen: false });
    set({ view: "home", playing: false, selection: [] });
    get().refreshProjects();
  },

  async refreshProjects() {
    const r = await api.projects();
    set({ projects: r.projects });
  },

  async openProject(id) {
    const r = await api.project(id);
    await api.open(id);
    const [plans, tasks] = await Promise.all([
      api.plans(id).catch(() => ({ plans: [] as EditPlan[] })),
      api.aiTasks(id).catch(() => ({ tasks: [] as AITask[] })),
    ]);
    const others = Object.fromEntries(Object.entries(get().tasks).filter(([, t]) => t.projectId !== id));
    for (const t of tasks.tasks) others[t.id] = t;
    set({ view: "editor", project: r.project, history: r.history, selection: [], playheadUs: 0, playing: false, plans: plans.plans, cursors: {}, tasks: others, agentOpen: get().agentOpen || !localStorage.getItem(DOCK_COLLAPSED), analysis: undefined, storyboard: undefined, sbStage: "", chat: undefined, hoverPlan: undefined });
    Promise.all([api.analysis(id), api.storyboard(id)])
      .then(([analysis, storyboard]) => get().project?.id === id && set({ analysis, storyboard }))
      .catch(() => undefined);
    api.chat(id).then((chat) => get().project?.id === id && set({ chat })).catch(() => undefined);
  },

  async createProject(o, paths) {
    const p = await api.createProject(o);
    await get().openProject(p.id);
    if (paths?.length) await get().importPaths(paths);
  },

  async deleteProject(id) {
    await api.deleteProject(id);
    await get().refreshProjects();
  },

  async reloadProject() {
    const cur = get().project;
    if (!cur) return;
    const seq = ++reloadSeq;
    const r = await api.project(cur.id);
    const current = get().project;
    if (!current || current.id !== cur.id || current.rev > r.project.rev ||
        (current.rev === r.project.rev && seq !== reloadSeq)) return;
    const ids = new Set<string>();
    r.project.tracks.forEach((t) => t.clips.forEach((c) => ids.add(c.id)));
    set({ project: r.project, history: r.history, selection: get().selection.filter((s) => ids.has(s)) });
  },

  async apply(ops, label) {
    const p = get().project;
    if (!p || ops.length === 0) return false;
    try {
      const r = await api.ops(p.id, ops.map((o) => ({ ...o, args: roundUs(o.args) })), label);
      set({ project: r.project, history: r.history });
      return true;
    } catch (e: any) {
      get().toast(e.message, "err");
      return false;
    }
  },

  async undo() {
    const p = get().project;
    if (!p) return;
    try {
      const r = await api.undo(p.id);
      set({ project: r.project, history: r.history });
    } catch (e: any) {
      get().toast(e.message, "info");
    }
  },

  async redo() {
    const p = get().project;
    if (!p) return;
    try {
      const r = await api.redo(p.id);
      set({ project: r.project, history: r.history });
    } catch (e: any) {
      get().toast(e.message, "info");
    }
  },

  async importPaths(paths, folder) {
    const p = get().project;
    if (!p || paths.length === 0) return;
    set({ busy: true });
    try {
      const r = await api.importMedia(p.id, paths, folder);
      set({ project: r.project });
      get().toast(`导入 ${r.imported.length} 个素材${r.failed.length ? `，${r.failed.length} 个失败` : ""}`, r.failed.length ? "err" : "ok");
    } catch (e: any) {
      get().toast(e.message, "err");
    } finally {
      set({ busy: false });
    }
  },

  select: (ids) => set({ selection: ids }),
  seek: (us) => set({ playheadUs: Math.max(0, us) }),
  setPlaying: (v) => set({ playing: v }),
  setZoom: (px) => set({ pxPerSec: Math.min(800, Math.max(4, px)) }),
  setLeftTab: (t) => set({ leftTab: t }),
  setAgentOpen: (v) => {
    // 停靠面板默认展开；用户收起后记住
    localStorage.setItem(DOCK_COLLAPSED, v ? "" : "1");
    set({ agentOpen: v });
  },

  async saveSettings(s) {
    const next = await api.saveSettings({ ...get().settings, ...s });
    set({ settings: next });
    applyLocalPrefs(next);
  },

  async runAI(capability, serviceId, input) {
    const p = get().project;
    if (!p) return;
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

  // 花花剪辑没有自己的登录界面：账号由花花工具箱打开时同步，这里只提示
  setLoginOpen(v) {
    if (v) get().toast(ACCOUNT_HINT, "info");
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
        if (ev.projectId && ev.projectId !== cur?.id) st.openProject(ev.projectId);
        return;
      case "settings":
        set({ settings: ev.data });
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
          if (t.status === "done" && t.cloud) st.toast(`${t.service || "AI"} 已生成${t.cost > 0 ? ` · 累计 ${t.cost} 积分` : " · 请在积分明细核对扣费状态"}`, "ok");
        }
        return;
      }
      case "cloud.balance":
        void st.loadCloud().catch(() => undefined);
        return;
      case "cloud.changed":
        ++catalogRead;
        set({ catalog: switchingAccount(), cloud: { url: "", loggedIn: false, balanceStatus:"loading" },
          chat: st.chat && { ...st.chat, service: undefined } });
        st.loadCloud().catch(() => undefined);
        return;
      case "ai.catalog":
        void st.refreshCatalog();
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
      case "storyboard.progress":
        if (cur && ev.projectId === cur.id) set({ sbStage: ev.data?.stage || "" });
        return;
      case "plan": {
        const plan = ev.data as EditPlan;
        if (cur && plan.projectId !== cur.id) return;
        const rest = st.plans.filter((p) => p.id !== plan.id);
        const before = st.plans.find((p) => p.id === plan.id);
        set({ plans: [plan, ...rest], ...(plan.status === "pending" ? reveal(st.agentOpen, st.agentTab) : {}) });
        if (plan.status === "done" && before?.status !== "done") {
          st.toast(`「${plan.title}」完成`, "ok");
        }
        // 计划结束时撤销栈多了一项（或撤销 / 重做改了它的状态）：刷新历史，「撤销这一轮」按钮才对得上
        const ended = ["done", "failed", "stopped"].includes(plan.status);
        if (ended) window.setTimeout(() => {
          set({ cursors: Object.fromEntries(Object.entries(get().cursors).filter(([k]) => !k.startsWith(`agent:${plan.id}:`))) });
        }, 850);
        if (ended && (before?.status !== plan.status || before?.undone !== plan.undone)) get().reloadProject();
        return;
      }
      case "plan.patch": {
        if (!cur || ev.projectId !== cur.id || !ev.rev || ev.rev <= cur.rev) return;
        const patch = ev.data as { base: number; order: string[]; tracks: Record<string, Project["tracks"][number]>; updatedAt: string };
        if (cur.rev !== patch.base) {
          scheduleRefresh(get, cur.id, ev.rev);
          return;
        }
        const old = new Map(cur.tracks.map(t => [t.id, t]));
        const tracks = patch.order.map(id => patch.tracks[id] || old.get(id)!);
        if (tracks.some(t => !t)) {
          scheduleRefresh(get, cur.id, ev.rev);
          return;
        }
        const project = { ...cur, tracks, rev: ev.rev, updatedAt: patch.updatedAt };
        const selection = st.selection.filter(id => findClip(project, id));
        // Follow the actual committed clip, never a speculative cursor position.
        const result = ev.results?.[0];
        const clip = result?.clipIds?.length ? findClip(project, result.clipIds[0])?.clip : undefined;
        const at = clip ? clip.startUs + Math.min(100000, Math.floor(clip.durationUs / 2)) : result?.atUs;
        const follow = !st.playing && at !== undefined && (clip || result?.trackId);
        const history = ev.actor?.kind === "mcp" ? { canUndo: true, canRedo: false, undoLabel: ev.label } : st.history;
        set({ project, selection, history, ...(follow ? { playheadUs: Math.max(0, at) } : {}) });
        return;
      }
      case "plan.step": {
        if (!cur || ev.projectId !== cur.id) return;
        const d = ev.data as { planId: string; index: number; status: string; cursor: number; color: string; op?: Op; label?: string };
        const plan = st.plans.find((p) => p.id === d.planId);
        if (plan) {
          const steps = plan.steps.map((s, i) => (i === d.index ? { ...s, status: d.status as any, cursor: d.cursor } : s));
          set({ plans: st.plans.map((p) => (p.id === plan.id ? { ...p, steps } : p)) });
        }
        const key = `agent:${d.planId}:${d.cursor}`;
        const prev = get().cursors[key];
        if (d.status === "running" && d.op) {
          const tgt = opTarget(get().project, d.op);
          set({ cursors: { ...get().cursors, [key]: { key, color: d.color, label: d.label || "", who: `光标 ${d.cursor + 1}`, trackId: tgt.trackId, atUs: tgt.atUs, state: "moving", ts: Date.now() } } });
        } else if (prev) {
          set({ cursors: { ...get().cursors, [key]: { ...prev, state: d.status === "failed" ? "failed" : "done", ts: Date.now() } } });
        }
        return;
      }
      case "mcp.step":
      case "project.changed": {
        if (!cur || ev.projectId !== cur.id) return;
        const preview = ev.type === "mcp.step";
        if (ev.actor && (ev.actor.kind === "mcp" || preview) && (preview || (ev.ops?.length ?? 0) < 2)) {
          const count = Math.max(1, st.settings.cursors);
          const cursors = { ...st.cursors };
          const name = ev.actor.name || "MCP";
          const prefix = "mcp:" + name + ":";
          const results = ev.results?.length ? ev.results.slice(0, count) : [undefined];
          for (const r of results) {
            const slots = Array.from({ length: count }, (_, i) => i);
            const slot: number = preview ? (ev.actor.cursor ?? 0) : slots.sort((a,b) => (cursors[prefix+a]?.ts ?? 0) - (cursors[prefix+b]?.ts ?? 0))[0];
            const key = prefix + slot;
            const color = CURSOR_COLORS[(slot + 2) % CURSOR_COLORS.length];
            const target = ev.ops?.[0] ? opTarget(cur, ev.ops[0]) : undefined;
            const cursor: LiveCursor = { key, color, label: ev.label || "", who: name, trackId: r?.trackId ?? target?.trackId, atUs: r?.atUs ?? target?.atUs ?? st.playheadUs, state: "acting", ts: Date.now() };
            cursors[key] = cursor;
            window.setTimeout(() => {
              if (get().cursors[key] !== cursor) return;
              const { [key]: _, ...rest } = get().cursors;
              set({ cursors: rest });
            }, 1100);
          }
          set({ cursors });
        }
        if (preview) return;
        if (ev.actor?.kind === "ui" && ev.rev === cur.rev) return; // 自己刚改的，已经是最新
        scheduleRefresh(get, cur.id, ev.rev);
        return;
      }
    }
  },
}));

export const timelineEnd = (p?: Project) =>
  p ? p.tracks.reduce((m, t) => Math.max(m, ...t.clips.map((c) => c.startUs + c.durationUs), 0), 0) : 0;

export const findClip = (p: Project | undefined, id: string) => {
  if (!p) return undefined;
  for (const t of p.tracks) for (const c of t.clips) if (c.id === id) return { track: t, clip: c };
  return undefined;
};

export const secToUs = (s: number) => Math.round(s * US);
