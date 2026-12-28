// 声音设计的本机接口。界面只拿到积分，没有密钥、供应商、模型名和成本。
import { token } from "@/lib/api";
import type { HistoryInfo, Project } from "@/lib/types";
import type { AnyKind, Kind } from "./kinds";
import type { Action, Config, Line } from "./price";

export type Step = "read" | "generate" | "split" | "mix" | "write" | "done" | "partial" | "failed" | "needsPlace";
export type Original = "keep" | "low" | "mute";
export interface Quote { quoteId: string; lines: Line[]; totalMicros: number; payableMicros: number; balanceMicros: number; tracks: number; expiresAt: string | number; configVersion: string; startUs: number; durationUs: number }
export interface LocalJob {
  jobId: string; requestId: string; projectId: string; designId: string; version: number; action: Action; kinds: Kind[];
  startUs: number; durationUs: number; step: Step; percent: number; estimated: boolean; paused?: boolean;
  tracks?: { kind: AnyKind; percent?: number; clipId?: string; mediaId?: string }[] | null;
  /** 拆出来全静音的类：没写进时间线，也没收费 */ empty?: Kind[] | null;
  payableMicros: number; chargedMicros: number; balanceMicros: number; note?: string; /** 草稿被删，声音存进了本机库的这个文件夹 */ savedTo?: string; error?: { code: string; message: string } | null; createdAt?: string;
}
export interface QuoteInput { projectId: string; rev: number; action: Action; scope: "clip" | "range" | "all"; clipId?: string; startUs: number; endUs: number; kinds: Kind[] }

export class SoundError extends Error {
  constructor(message: string, readonly code: string, /** 0：没连上引擎，不知道收没收到 */ readonly status: number, /** same_running：正在做的那个任务 */ readonly jobId = "") { super(message); }
}
/** 只给界面的下单口令，写在引擎给的页面里，每次启动都换。只放内存，外接工具拿不到 */
let uiKey = document.querySelector<HTMLMetaElement>('meta[name="cut-ui-key"]')?.content || "";
async function freshKey() {
  const html = await fetch("/cut-ui", { cache: "no-store" }).then((r) => (r.ok ? r.text() : ""), () => "");
  uiKey = new DOMParser().parseFromString(html, "text/html").querySelector<HTMLMetaElement>('meta[name="cut-ui-key"]')?.content || "";
  return uiKey;
}
async function req<T>(method: string, path: string, body?: unknown, headers?: Record<string, string>): Promise<T> {
  const r = await fetch("/api/cut/sound" + path, { method, headers: { "Content-Type": "application/json", "X-Cut-Token": token, ...headers }, body: body === undefined ? undefined : JSON.stringify(body) })
    .catch(() => { throw new SoundError("剪辑引擎没有回应，稍后再试", "network", 0); });
  const data = await r.json().catch(() => ({}));
  if (r.ok) return data as T;
  const e = data?.error, message = typeof e === "string" ? e : e?.message;
  throw new SoundError(message || (r.status === 404 ? "这个版本的剪辑引擎还没有声音设计" : "声音设计暂时用不了，稍后再试"), data?.code || e?.code || "", r.status, data?.jobId || "");
}
type Reply = { project?: Project; history?: HistoryInfo };
export const soundApi = {
  config: () => req<Config>("GET", "/config"),
  quote: (q: QuoteInput) => req<Quote>("POST", "/quote", q),
  start: async (b: { projectId: string; rev: number; quoteId: string; requestId: string; prompt: string; original: Original; replaceDesignId?: string; confirmDuplicate?: boolean }) => {
    const send = () => req<LocalJob>("POST", "/jobs", b, { "X-Cut-UI-Key": uiKey });
    if (!uiKey) await freshKey();
    try { return await send(); }
    catch (e) { // 引擎重启过，口令换了：取一次新的，用同一个请求编号再发
      if ((e as SoundError).code !== "ui_only") throw e;
      if (await freshKey()) try { return await send(); } catch (again) { if ((again as SoundError).code !== "ui_only") throw again; }
      throw new SoundError("请刷新页面后再试", "ui_only", 403);
    }
  },
  jobs: (projectId: string) => req<{ items: LocalJob[] }>("GET", "/jobs?projectId=" + encodeURIComponent(projectId)),
  place: (id: string, where: "original" | "playhead", startUs: number) => req<LocalJob>("POST", `/jobs/${encodeURIComponent(id)}/place`, { where, startUs }),
  version: (b: { projectId: string; rev: number; designId: string; version: number }) => req<Reply>("POST", "/versions", b),
  relabel: (b: { projectId: string; rev: number; clipId: string; kind: Kind }) => req<Reply>("POST", "/relabel", b),
  recharge: () => req<{ ok: boolean }>("POST", "/recharge", {}),
};
