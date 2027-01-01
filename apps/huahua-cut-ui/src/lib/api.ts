import { reducedMotion } from "@/editor/crew/state";
import type { ImportDone } from "./imports";
import type { AgentRun, ChatState, AnalysisEstimate, AnalysisState, Storyboard, AICatalog, AIInput, AITask, CloudState, EditPlan, EngineInfo, ExportInfo, ProjectOptions, StorageInfo, ExportJob, ExportFrame, ExportOptions, HistoryInfo, Media, MediaDetail, MusicPage, Op, OpResult, Project, ProjectSummary, Settings, SkillInfo } from "./types";
import type { SpeechStatus } from "./speech";

// 宿主用 http://127.0.0.1:端口/?token=xxx 打开界面；token 存进 sessionStorage，地址栏里抹掉
const url = new URL(window.location.href);
const fromUrl = url.searchParams.get("token");
if (fromUrl) {
  sessionStorage.setItem("cut-token", fromUrl);
  url.searchParams.delete("token");
  window.history.replaceState(null, "", url.toString());
}
export const token = sessionStorage.getItem("cut-token") || localStorage.getItem("cut-token") || "";

const localService=(cap:string,id:string)=>cap==="scenes"&&id==="scenes.local";
const disabled="该云端功能未开放，请使用对话改片或本机 MCP";

async function req<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  if(/^\/api\/cut\/(?:agent\/|task-|ai\/write|cloud\/(orders|login|logout))|\/ai\/tasks\/[^/]+\/rerun/.test(path))throw Error(disabled);
  if(method==="POST"&&path==="/api/cut/ai/tasks"){
    const input=body as {capability:string;serviceId:string};
    if(!localService(input.capability,input.serviceId))throw Error(disabled);
    const clipIds=(body as {input?:{clipIds?:string[]}}).input?.clipIds;
    if(!Array.isArray(clipIds)||clipIds.some(id=>typeof id!=="string"))throw Error("请先选择本机视频片段");
    body={...input,input:{clipIds}};
  }
  if(path==="/api/cut/settings"&&(body as Settings|undefined)?.soundMode==="cloud")body={...body as Settings,soundMode:"local"};
  const flags=body as {useAI?:boolean;cloud?:boolean;mode?:string;soundMode?:string}|undefined;
  if(flags?.useAI||flags?.cloud||flags?.mode==="vision"||flags?.soundMode==="cloud"||
    /\/sfx\/(quote|jobs|requests)|\/analysis\/(estimate|resume)|\/vision\//.test(path))throw Error(disabled);
  const r = await fetch(path, {
    method,
    signal,
    headers: { "Content-Type": "application/json", "X-Cut-Token": token },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error((data as any).error || `请求失败 ${r.status}`), { status: r.status, failed: (data as any).failed, busy: !!(data as any).busy });
  if(path==="/api/cut/settings"&&data?.soundMode==="cloud")data.soundMode="local";
  if(path.startsWith("/api/cut/ai/catalog")){
    const catalog=data as AICatalog;
    catalog.billingLocked=true;
    delete catalog.release;
    catalog.capabilities=(catalog.capabilities||[]).map(c=>({...c,services:c.services.filter(a=>a.local&&!a.cloud&&!a.price&&localService(c.id,a.id))})).filter(c=>c.services.length);
  }
  return data as T;
}

export type CloudProduct = { id: string; name: string; kind: "membership" | "points_pack" | string; amountFen: number; points: number; bonusPoints?: number; badge?: string; durationDays?: number; enabled?: boolean };
export type CloudProvider = { id: string; name?: string; badge?: string; checkoutMode?: string; configured?: boolean; enabled?: boolean; version?: number };
export type CloudMembership = { products?: CloudProduct[]; providers?: CloudProvider[]; rechargeSettings?: { manualEnabled?: boolean; adminContact?: string }; sandboxEnabled?: boolean; scale?: number };
export type CloudOrder = {
  id: string; merchantOrderNo: string; productId?: string; productName: string; provider: string; amountFen: number; grantMicros?: number;
  status: string; payCodeUrl?: string; checkoutMode?: string; expiresAt?: string; creditedAt?: string; createdAt?: string;
  adminContact?: string; reportedAt?: string; rejectionReason?: string; lastError?: string;
};
export type CloudOrderReply = { order: CloudOrder; qrSvg?: string; scanShortUrl?: string; syncError?: string; scanTask?: { status?: string; lastError?: string; qrSvg?: string; scanShortUrl?: string } };

type ProjectReply = { project: Project; history: HistoryInfo };

export type Receipt = {
  payer: "team" | "personal" | "none" | "unknown"; receiptId: string; time: string; capability: string; product: string;
  billingStatus: "charged" | "uncharged" | "refunded" | "pending";
  micros: number; reservedMicros: number; simulated: boolean; attempted: boolean; success: boolean;
  /** 云端拿不到时省略（AE-02） */
  skillName?: string; projectName?: string;
};
/** 本人钱包：可用、冻结、近 30 天已用和充值订单。字段缺失时界面显示「—」，不推算 */
export type Wallet = {
  balanceMicros?: number; reservedMicros?: number; used30dMicros?: number;
  orders?: { id: string; title: string; provider: string; status: string; points: number; amountFen: number; createdAt: string }[];
  /** 任务和订单之外的变动：站长加减、赠送、兑换、到期 */
  changes?: { id: string; kind: string; micros: number; createdAt: string }[];
};

export type CutProgress = {
  bill?: { ledgerId: string; chargedMicros: number; releasedMicros: number; at: number };
  seq: number; taskId: string; projectId: string; featureId: string; micros: number;
  state: string; phase: string; step?: string; done: number; total?: number;
  retries: number; elapsedMs: number; stepMs?: number; error?: string;
  at: number; digest?: string; appliedRevision?: number;
};
export type FrameRange={mediaId:string;startUs:number;endUs:number;count:number};
export type EditAction={
  kind:"trim"|"split"|"delete"|"move"|"subtitle"|"caption"|"volume"|"music"|"sfx"|"transition";
  clipId?:string;atUs?:number;durationUs?:number;text?:string;volume?:number;mediaId?:string;transition?:string;
};
export type ExecutionPreview = {
  digest: string; text: string; audioUs: number;
  audioTracks?:{featureId:string;startUs:number;durationUs:number;audio:string}[];
  edit?: { actions?: EditAction[]; frameRanges?: FrameRange[]; cuts?: { mediaId: string; inUs: number; durationUs: number }[]; clipId?: string; toUs?: number };
};
export type AgentTurn = { multi?:boolean; selected?:string[];frameRanges?:FrameRange[]; instruction: string; hash: string; projectId: string; revision: number; owner: string };
export type PlanQuote = {
  runtimeRev?:number;testAccess?:boolean;
  quoteId: string; requestDigest: string; expiresAt: string; finalMicros: number;
  lines: { category?:string;voiceId?:string;pricing?:import("./types").ClientPlan["pricing"];skillId?:string;kind?:"plan"|"included"|"extra";durationUs?:number; featureId: string; unit: string; units: number; finalMicros: number }[];
};
async function runPublished(projectId:string,taskId:string,agent?:AgentTurn,onAction?:(steps:EditAction[])=>void):Promise<ExecutionPreview>{
  throw Error(disabled);
}

/** 正在哪个复合片段里面编辑。发给引擎的操作自动带上它，引擎就改里面的内容 */
export const editing: { project: string; compound: string } = { project: "", compound: "" };
const scoped = (id: string, ops: Op[]): Op[] =>
  editing.compound && editing.project === id ? ops.map((o) => ({ ...o, args: { compoundId: editing.compound, ...o.args } })) : ops;

export type SoundCollection = { source: string; path?: string; suggested?: string; indexed: number; count: number; missing?: number };
export type SoundFolder = { path: string; collections?: SoundCollection[]; unknown?: number; indexWarning?: string; sfxPath?: string; count: number; music: number; sfx: number; kept?: number; warning?: string };

export const api = {
  taskProgress: (projectId: string, after: number) =>
    req<{ events: CutProgress[]; cursor: number; more: boolean }>("GET", "/api/cut/task-progress?" + new URLSearchParams({projectId, after: String(after)})),
  cancelPublished: (taskId: string) => req<{cancelled: boolean}>("POST", "/api/cut/task-cancel", {taskId}),
  previewPublished: (projectId: string, taskId: string, digest: string, agent?: AgentTurn) =>
    req<ExecutionPreview>("POST", "/api/cut/task-preview", {projectId, taskId, digest, agent}),
  runPublished,
  applyPublished: (projectId: string, taskId: string, digest: string, agent?: AgentTurn) =>
    req<{revision: number}>("POST", "/api/cut/task-apply", { projectId, taskId, digest, agent }),
  taskQuote: (projectId: string, hash: string, agent?: AgentTurn,selectedExtras?:string[]) => req<PlanQuote>("POST", "/api/cut/task-quotes", { projectId, hash, agent, selectedExtras }),
  taskConfirm: (q: PlanQuote, requestId: string, agent?: AgentTurn) =>
    req<{taskId: string; reservationId: string; confirmedMicros: number}>("POST", "/api/cut/task-confirmations", {
      agent, quoteId: q.quoteId, requestId, requestDigest: q.requestDigest, acceptedMicros: q.finalMicros,
    }),
  agentRuns: (projectId: string) => req<{ runs: AgentRun[] }>("GET", `/api/cut/agent/runs?projectId=${encodeURIComponent(projectId)}`),
  agentStart: (taskId: string, agent: AgentTurn) => req<AgentRun>("POST", "/api/cut/agent/runs", { taskId, agent }),
  agentStop: (id: string) => req("POST", `/api/cut/agent/runs/${id}/stop`),
  agentContinue: (id: string) => req("POST", `/api/cut/agent/runs/${id}/continue`),
  receipts: () => req<{ items: Receipt[] }>("GET", "/api/cut/cloud/receipts"),
  wallet: () => req<Wallet>("GET", "/api/cut/cloud/wallet"),
  info: () => req<EngineInfo>("GET", "/api/cut/info"),
  skillText: (name: string) => req<{content:string}>("GET", `/api/cut/skills/${encodeURIComponent(name)}`),
  skills: () => req<{ skills: SkillInfo[] }>("GET", "/api/cut/skills"),
  skillUpdate: (name:string,content:string) => req<SkillInfo>("PUT", `/api/cut/skills/${encodeURIComponent(name)}`,{content}),
  skillAdd: (body: { path?: string; content?: string }) => req<SkillInfo>("POST", "/api/cut/skills", body),
  skillRemove: (name: string) => req<{ ok: boolean }>("DELETE", `/api/cut/skills/${encodeURIComponent(name)}`),
  copyDraft: (id: string) => req<Project>("POST", `/api/cut/projects/${encodeURIComponent(id)}/copy`, {}),
  projects: () => req<{ projects: ProjectSummary[]; activeProjectId: string }>("GET", "/api/cut/projects"),
  presets: () => req<{ presets: import("./presets").Preset[] }>("GET", "/api/cut/presets"),
  savePresets: (presets: import("./presets").Preset[]) => req<{ presets: import("./presets").Preset[] }>("PUT", "/api/cut/presets", { presets }),
  createProject: (o: ProjectOptions) => req<Project>("POST", "/api/cut/projects", o),
  /** 剧本文件（txt / md / srt / vtt / docx）→ 纯文本 */
  scriptExtract: (name: string, data: string) => req<{ text: string }>("POST", "/api/cut/script/extract", { name, data }),
  /** AI 帮写剧本（云端，按次扣积分） */
  aiWrite: (prompt: string, template: string) => req<{ text: string; cost: number }>("POST", "/api/cut/ai/write", { prompt, template }),
  storage: () => req<StorageInfo>("GET", "/api/cut/storage"),
  cleanUploads: () => req<{ freed: number }>("POST", "/api/cut/storage/clean-uploads"),
  speech: () => req<SpeechStatus>("GET", "/api/cut/speech"),
  speechDo: (action: "install" | "cancel" | "use" | "remove" | "move", body: Record<string, unknown>) => req<SpeechStatus>("POST", `/api/cut/speech/${action}`, body),
  speechLicenses: () => req<{ name: string; text: string }[]>("GET", "/api/cut/speech/licenses"),
  /** 识别草稿里还没听过的视频，全部听完才返回 */
  hearAll: (pid: string, mediaId?: string) => req<{ count: number }>("POST", `/api/cut/projects/${pid}/speech`, { mediaId }),
  /** 告诉引擎正在播放：后台编码让出 CPU */
  setPlaying: (on: boolean, agent: boolean) => req("POST", "/api/cut/playing", { on, agent }),
  clearPreviews: () => req<{ freed: number }>("POST", "/api/cut/storage/clear-previews"),
  clearCache: () => req<{ freed: number }>("POST", "/api/cut/storage/clear-cache"),
  /** 素材详细信息（ffprobe：编码、帧率、码率、大小、被引用次数） */
  /** 老素材的创建时间由引擎在后台补读；pending 是还没读完的个数 */
  mediaTimes: (pid: string) => req<{ times: Record<string, { at: number; byMod?: boolean }>; pending: number }>("GET", `/api/cut/projects/${pid}/media-times`),
  mediaInfo: (pid: string, mid: string) => req<MediaDetail>("GET", `/api/cut/projects/${pid}/media/${mid}/info`),
  analysis: (pid: string) => req<AnalysisState>("GET", `/api/cut/projects/${pid}/analysis`),
  analysisEstimate: (pid: string, mediaIds?: string[]) => req<AnalysisEstimate>("POST", `/api/cut/projects/${pid}/analysis/estimate`, { mediaIds }),
  analyze: (pid: string, cloud: boolean, mediaIds?: string[]) => req<AnalysisState>("POST", `/api/cut/projects/${pid}/analysis`, { cloud, mediaIds }),
  analysisPause: (pid: string) => req<AnalysisState>("POST", `/api/cut/projects/${pid}/analysis/pause`),
  analysisResume: (pid: string) => req<AnalysisState>("POST", `/api/cut/projects/${pid}/analysis/resume`),
  storyboard: (pid: string) => req<Storyboard>("GET", `/api/cut/projects/${pid}/storyboard`),
  saveStoryboard: (pid: string, sb: Storyboard) => req<Storyboard>("PUT", `/api/cut/projects/${pid}/storyboard`, sb),
  buildStoryboard: (pid: string, o: { script?: string; template?: string; editSkillId?: string; editPrompt?: string; soundMode?: string; useAI: boolean }) => req<Storyboard>("POST", `/api/cut/projects/${pid}/storyboard/build`, o),
  rematch: (pid: string, rowIds: string[] | undefined, useAI: boolean) => req<Storyboard>("POST", `/api/cut/projects/${pid}/storyboard/match`, { rowIds, useAI }),
  generateRoughCut: (pid: string, cursors?: number) => req<{ plan: EditPlan; storyboard: Storyboard }>("POST", `/api/cut/projects/${pid}/storyboard/generate`, { cursors }),
  recoverMedia: (id: string, rev: number) => req<{count:number;missing:number}>("POST", `/api/cut/projects/${id}/recover-media`, {rev}),
  project: (id: string) => req<ProjectReply>("GET", `/api/cut/projects/${id}`),
  /** 人声区间（微秒），压低音乐的预览用 */
  /** 播放器该读原片还是预览文件，见 editor/play/source.ts */
  playMedia: (id: string, atUs: number, broken: string[], slow: string[]) => req<{ media: Record<string, import("@/editor/play/source").PlayMedia> }>("GET", `/api/cut/projects/${id}/play?at=${Math.round(atUs)}&broken=${broken.map(encodeURIComponent).join(",")}&slow=${slow.map(encodeURIComponent).join(",")}`),
  reversed: (id: string) => req<{ clips: Record<string, { status: "ready" | "working" | "failed"; progress: number; file?: string; fromUs: number; toUs: number; error?: string }> }>("GET", `/api/cut/projects/${id}/reversed`),
  /** 视频自带的声音和声音轨上的同一段原声同时响 */
  echoes: (id: string) => req<{ rev: number; clipIds: string[]; locked: number; /** 完整音轨（或拆分的原声）和分轨同时开着 */ soundOverlaps?: { designId: string; clipIds: string[]; trackIds: string[]; text: string }[] }>("GET", `/api/cut/projects/${id}/echoes`),
  voiceSpans: (id: string, wait: boolean, inside = "") => req<{ rev: number; spans: [number, number][]; under?: Record<string, [number, number][]>; pending: boolean }>("GET", `/api/cut/projects/${id}/voice-spans?wait=${wait ? 1 : 0}${inside && `&inside=${encodeURIComponent(inside)}`}`),
  soundLeft: (id: string) => req<{ text: string; micros: number }>("GET", `/api/cut/projects/${id}/sound-left`),
  soundJobs: () => req<{ items: { jobId: string; savedTo?: string; step: string; createdAt?: string }[] }>("GET", "/api/cut/sound/jobs"),
  deleteProject: (id: string) => req("DELETE", `/api/cut/projects/${id}`),
  open: (id: string) => req("POST", `/api/cut/projects/${id}/open`),
  ops: (id: string, ops: Op[], label?: string) => req<ProjectReply & { results: OpResult[] }>("POST", `/api/cut/projects/${id}/ops`, { ops: scoped(id, ops), label }),
  undo: (id: string, rev?:number) => req<ProjectReply>("POST", `/api/cut/projects/${id}/undo` + (rev == null ? "" : "?rev="+rev)),
  redo: (id: string) => req<ProjectReply>("POST", `/api/cut/projects/${id}/redo`),
  importMedia: (id: string, body: { paths?: string[]; folder?: string; items?: { path: string; folder: string }[]; batch?: string }, signal?: AbortSignal) => req<ImportDone>("POST", `/api/cut/projects/${id}/media`, body, signal).then((r) => ({ ...r, updated: r.updated || [], imported: r.imported || [], failed: r.failed || [], existing: r.existing || 0 })),
  plans: (projectId: string) => req<{ plans: EditPlan[] }>("GET", `/api/cut/plans?projectId=${encodeURIComponent(projectId)}`),
  approve: (id: string, cursors?: number, pace?: number, withExport = false) => req("POST", `/api/cut/plans/${id}/approve`, { cursors, pace, still: reducedMotion(), withExport }),
  dialogExport: (id: string) => req("POST", `/api/cut/plans/${id}/dialog-export`, {}),
  discard: (id: string) => req("POST", `/api/cut/plans/${id}/discard`),
  planPause: (id: string) => req("POST", `/api/cut/plans/${id}/pause`),
  planResume: (id: string) => req("POST", `/api/cut/plans/${id}/resume`),
  planStop: (id: string) => req("POST", `/api/cut/plans/${id}/stop`),
  planFinish: (id: string) => req("POST", `/api/cut/plans/${id}/finish`),
  planPace: (id: string, pace: number) => req("POST", `/api/cut/plans/${id}/pace`, { pace }),
  /** 一次连续剪辑里的全部批次一起 */
  stream: (id: string, action: "pause" | "resume" | "stop" | "finish" | "pace" | "approve" | "undo", body?: { cursors?: number; pace?: number }) => req("POST", `/api/cut/streams/${id}/${action}`, { ...body, still: action === "approve" && reducedMotion() }),
  planUndo: (id: string) => req("POST", `/api/cut/plans/${id}/undo`),
  chat: (pid: string) => req<ChatState>("GET", `/api/cut/projects/${pid}/chat`),
  dialogStatus: (signal?: AbortSignal) => req<{ready:boolean;model?:string;message?:string;fees?:import("../../../../packages/dialog-skills").DialogFees;film?:import("../../../../packages/dialog-skills").FilmSettings}>("GET","/api/cut/dialog",undefined,signal),
  chatSend: (pid: string, rev: number, text: string, selection: string[], playheadUs: number, translate = false, filmQuote?: import("../../../../packages/dialog-skills").FilmQuote) => req<ChatState>("POST", `/api/cut/projects/${pid}/dialog`, { rev, text, selection, playheadUs, translate, filmQuote }),
  chatStop: (pid: string) => req("POST", `/api/cut/projects/${pid}/chat/stop`),
  chatReset: (pid: string) => req<ChatState>("POST", `/api/cut/projects/${pid}/chat/reset`),
  settings: () => req<Settings>("GET", "/api/cut/settings"),
  saveWorkspace: (w: unknown) => req<{ ok: boolean }>("PUT", "/api/cut/workspace", w),
  saveSettings: (s: Settings) => req<Settings>("PUT", "/api/cut/settings", s),
  catalog: (refresh = false) => req<AICatalog>("GET", `/api/cut/ai/catalog${refresh ? "?refresh=1" : ""}`),
  runAI: (projectId: string, capability: string, serviceId: string, input?: unknown) => req<AITask>("POST", "/api/cut/ai/tasks", { projectId, capability, serviceId, input }),
  aiTasks: (projectId: string) => req<{ tasks: AITask[] }>("GET", `/api/cut/ai/tasks?projectId=${encodeURIComponent(projectId)}`),
  aiPause: (id: string) => req<AITask>("POST", `/api/cut/ai/tasks/${id}/pause`),
  aiRerun: (id: string, input?: AIInput) => req<AITask>("POST", `/api/cut/ai/tasks/${id}/rerun`, { input }),
  aiDismiss: (id: string) => req("DELETE", `/api/cut/ai/tasks/${id}`),
  cloud: () => req<CloudState>("GET", "/api/cut/cloud"),
  editSkills: <T>() => req<T>("GET","/api/cut/edit-skills"),
  sound: <T>(path:string, body?:unknown) => {
    if (!path.startsWith("/api/cut/sfx/")) throw Error("无效音效接口");
    return req<T>(body === undefined ? "GET" : "POST",path,body);
  },
  sfxOps: (id: string, ops: Op[], label: string, expectedRev: number) => req<ProjectReply & {results: OpResult[]}>("POST", `/api/cut/projects/${encodeURIComponent(id)}/ops`, { ops: scoped(id, ops), label, expectedRev }),
  sfxTags: (id: string, tags: string[], syncUs: number) => req("POST", "/api/cut/sfx/tags", { id, tags, syncUs }),
  sfxQuote: (body: unknown) => req<any>("POST", "/api/cut/sfx/quote", body),
  sfxJob: (body: unknown) => req<any>("POST", "/api/cut/sfx/jobs", body),
  sfxRecover: (requestId: string, projectId: string) => req<any>("GET", `/api/cut/sfx/requests/${encodeURIComponent(requestId)}?projectId=${encodeURIComponent(projectId)}`),
  sfxStatus: (jobId: string, projectId: string) => req<any>("GET", `/api/cut/sfx/jobs/${encodeURIComponent(jobId)}?projectId=${encodeURIComponent(projectId)}`),
  sfxPlan: (projectId: string) => req<{events:{eventId:string,targetUs:number,query:string,reason:string}[]}>("GET", `/api/cut/sfx/plan?projectId=${encodeURIComponent(projectId)}`),
  music: (q: string, kind: string, page = 1) => req<MusicPage>("GET", `/api/cut/music?q=${encodeURIComponent(q)}&kind=${encodeURIComponent(kind)}&page=${page}`),
  musicImport: (projectId: string, id: string) => req<Media>("POST", "/api/cut/music/import", { projectId, id }),
  soundFolder: (path?: string, preview = false, role?: "sfx") =>
    req<SoundFolder>(path === undefined ? "GET" : "POST", "/api/cut/music/bind", path === undefined ? undefined : { path, preview, role }),
  soundCollections: () => req<{ collections: SoundCollection[] }>("GET", "/api/cut/music/collections"),
  setSoundCollection: (source: string, path: string) => req<SoundFolder>("POST", "/api/cut/music/collections", { source, path }),
  localSounds: (q: string, page = 1) => req<MusicPage>("GET", `/api/cut/music/local-list?q=${encodeURIComponent(q)}&page=${page}`),
  rescanSounds: () => req<SoundFolder>("POST", "/api/cut/music/rescan", {}),
  setLXFolder: (path:string) => req<{ok:boolean}>("POST","/api/cut/music/lx-folder",{path}),
  openLX: (query: string) => req<{ ok: boolean }>("POST", "/api/cut/music/lx", { query }),
  cloudLogin: (body: { url?: string; username?: string; password?: string; token?: string }) => req<CloudState>("POST", "/api/cut/cloud/login", body),
  cloudLogout: () => req("POST", "/api/cut/cloud/logout"),
  // 就地充值：剪辑引擎只转发到云端，价格、渠道、订单状态都以云端为准
  cloudMembership: () => req<CloudMembership>("GET", "/api/cut/cloud/membership"),
  cloudOrder: (body: { productId: string; provider: string; requestId: string; subPayType?: string }) => req<CloudOrderReply>("POST", "/api/cut/cloud/orders", body),
  cloudOrderStatus: (id: string, sync = false) => req<CloudOrderReply>("GET", `/api/cut/cloud/orders/${encodeURIComponent(id)}${sync ? "?sync=1" : ""}`),
  cloudOrderAction: (id: string, action: "report" | "cancel" | "confirm") => req<CloudOrderReply>("POST", `/api/cut/cloud/orders/${encodeURIComponent(id)}/${action}`),
  exports: (probeHW = false) => req<ExportInfo>("GET", `/api/cut/exports${probeHW ? "?hw=1" : ""}`),
  exportStart: (projectId: string, options: Partial<ExportOptions>) => req<ExportJob>("POST", "/api/cut/exports", { projectId, options }),
  exportFrame: (projectId: string, options: Partial<ExportOptions>) => req<ExportFrame>("POST", "/api/cut/exports/frame", { projectId, options }),
  sourceFps: (projectId: string) => req<{ fps: number }>("GET", `/api/cut/projects/${projectId}/source-fps`),
  exportCancel: (id: string) => req("POST", `/api/cut/exports/${id}/cancel`),
  exportRetry: (id: string) => req<ExportJob>("POST", `/api/cut/exports/${id}/retry`),
  exportRemove: (id: string) => req("DELETE", `/api/cut/exports/${id}`),
  exportClear: () => req("POST", "/api/cut/exports/clear"),
  launchJianying: () => req("POST", "/api/cut/jianying/launch"),
};

/** 素材内容的版本：文件换过以后地址跟着变，浏览器不会再用旧画面 */
const editions = new Map<string, number>();
export const noteEditions = (media: { id: string; edition?: number }[]) => media.forEach((m) => { if (m.edition) editions.set(m.id, m.edition); });
/** 界面缓存用的名字 */
export const mediaKey = (mid: string) => { const n = editions.get(mid); return n ? `${mid}@${n}` : mid; };
const ver = (mid: string) => { const n = editions.get(mid); return n ? `&v=${n}` : ""; };
const q = (extra = "") => `token=${encodeURIComponent(token)}${extra}`;
export const mediaUrl = (pid: string, mid: string) => `/api/cut/projects/${pid}/media/${mid}/file?${q(ver(mid))}`;
/** 预览文件 */
export const playUrl = (pid: string, file: string) => `/api/cut/projects/${pid}/play/${encodeURIComponent(file)}?${q("")}`;
/** 只读素材的另外几个端口：同一个地址浏览器最多开 6 条连接，不够播放器用 */
let lanes: string[] = [];
/** 最后一个端口专门给首页封面：要现抽帧，慢，不能挡住视频 */
let coverLane = "";
const laneOf = new Map<string, number>();
export const setLanes = (list?: string[]) => { lanes = (list || []).slice(0, -1); coverLane = list?.at(-1) || ""; laneOf.clear(); };
/** 同一份素材固定走一个端口，读过的能接着用 */
export function laneUrl(mid: string, path: string) {
  if (!lanes.length) return path;
  if (!laneOf.has(mid)) laneOf.set(mid, laneOf.size % lanes.length);
  return lanes[laneOf.get(mid)!] + path;
}
export const laneless = (src: string) => { const l = lanes.find((x) => src.startsWith(x)); return l ? src.slice(l.length) : src; };
/** 端口连不上、主端口却可以：以后都走主端口 */
export const laneFailed = () => { lanes = []; };
/** 倒放片段的预览文件 */
export const reverseUrl = (pid: string, file: string) => `/api/cut/projects/${pid}/reversed/${encodeURIComponent(file)}?${q("")}`;
/** 首页一次要十几张，占住主端口的话点开草稿要排队，所以单独走一个端口 */
export const coverUrl = (id:string,stamp:string) => coverLane + "/api/cut/projects/"+id+"/cover?"+q("&v="+encodeURIComponent(stamp));
/** Agent 看过的那张图 */
export const agentLookUrl = (run: string, n: number) => `/api/cut/agent/runs/${run}/looks/${n}?${q("")}`;
export const planSoundUrl = (plan: string, step: number) => `/api/cut/plans/${plan}/sounds/${step}?${q("")}`;
export const thumbUrl = (pid: string, mid: string, tUs = 0, h = 120) => `/api/cut/projects/${pid}/media/${mid}/thumb?${q(`&t=${Math.round(tUs)}&h=${h}${ver(mid)}`)}`;
export const waveUrl = (pid: string, mid: string) => `/api/cut/projects/${pid}/media/${mid}/waveform?${q("&pps=50" + ver(mid))}`;
export const eventsUrl = () => `/api/cut/events?${q()}`;
export const exportFileUrl = (id: string) => `/api/cut/exports/${id}/file?${q()}`;
export const musicUrl = (id: string) => `/api/cut/music/${encodeURIComponent(id)}/stream?${q()}`;
