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
  tracks?: { kind: AnyKind; mediaId: string; durationUs: number }[] | null;
  payableMicros: number; chargedMicros: number; balanceMicros: number; note?: string; error?: { code: string; message: string } | null; createdAt?: string;
}
export interface QuoteInput { projectId: string; rev: number; action: Action; scope: "clip" | "range" | "all"; clipId?: string; startUs: number; endUs: number; kinds: Kind[] }

export class SoundError extends Error {
  constructor(message: string, readonly code: string, /** 0：没连上引擎，不知道收没收到 */ readonly status: number) { super(message); }
}
async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch("/api/cut/sound" + path, { method, headers: { "Content-Type": "application/json", "X-Cut-Token": token }, body: body === undefined ? undefined : JSON.stringify(body) })
    .catch(() => { throw new SoundError("剪辑引擎没有回应，稍后再试", "network", 0); });
  const data = await r.json().catch(() => ({}));
  if (r.ok) return data as T;
  const e = data?.error, message = typeof e === "string" ? e : e?.message;
  throw new SoundError(message || (r.status === 404 ? "这个版本的剪辑引擎还没有声音设计" : "声音设计暂时用不了，稍后再试"), data?.code || e?.code || "", r.status);
}
type Reply = { project?: Project; history?: HistoryInfo };
export const soundApi = {
  config: () => req<Config>("GET", "/config"),
  quote: (q: QuoteInput) => req<Quote>("POST", "/quote", q),
  start: (b: { projectId: string; rev: number; quoteId: string; requestId: string; prompt: string; original: Original; replaceDesignId?: string }) => req<LocalJob>("POST", "/jobs", b),
  jobs: (projectId: string) => req<{ items: LocalJob[] }>("GET", "/jobs?projectId=" + encodeURIComponent(projectId)),
  place: (id: string, where: "original" | "playhead", startUs: number) => req<LocalJob>("POST", `/jobs/${encodeURIComponent(id)}/place`, { where, startUs }),
  version: (b: { projectId: string; rev: number; designId: string; version: number }) => req<Reply>("POST", "/versions", b),
  relabel: (b: { projectId: string; rev: number; clipId: string; kind: Kind }) => req<Reply>("POST", "/relabel", b),
  recharge: () => req<{ ok: boolean }>("POST", "/recharge", {}),
};
