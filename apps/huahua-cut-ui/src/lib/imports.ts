import { create } from "zustand";
import { api } from "./api";
import { discardStaged } from "./native";
import { useCut } from "./store";
import type { Media, Project } from "./types";

/** 导入素材：全软件排一条队，连着拖几次也不会互相覆盖；草稿在加入时就定好，中途切走也导到原来那个 */

export interface ImportFail { path: string; error: string; /** 原来要放进的文件夹，重试时放回去 */ folder?: string }
export interface ImportWork { projectId: string; paths?: string[]; folder?: string; items?: { path: string; folder: string }[] }
export interface ImportDone { project: Project; imported: Media[]; failed: ImportFail[]; existing: number; updated: string[]; known?: string[] }
export interface ImportJob { batch: string; projectId: string; started: boolean; done: number; total: number; name: string; /** 在等剪辑计划结束 */ held?: boolean }
/** 要在素材栏里指给用户看的素材 */
export interface Reveal { projectId: string; ids: string[]; at: number }

export const useImports = create<{ jobs: ImportJob[]; failed: Record<string, ImportFail[]>; reveal?: Reveal }>(() => ({ jobs: [], failed: {} }));

const setJob = (batch: string, v: Partial<ImportJob>) =>
  useImports.setState((s) => ({ jobs: s.jobs.map((j) => (j.batch === batch ? { ...j, ...v } : j)) }));

export function onImportProgress(d: { batch: string; done: number; total: number; name?: string }) {
  setJob(d.batch, { done: d.done, total: d.total, name: d.name || "" });
}

const setFailed = (pid: string, fn: (old: ImportFail[]) => ImportFail[]) =>
  useImports.setState((s) => ({ failed: { ...s.failed, [pid]: fn(s.failed[pid] || []) } }));

export const clearFailed = (pid: string) => setFailed(pid, () => []);

/** 浏览器里读入的临时文件，没导进去的已经清掉，只能重新选 */
export const isStaged = (path: string) => /[\\/]uploads[\\/][0-9a-f]{16}[\\/]/.test(path);

export function retryFailed(pid: string) {
  const items = (useImports.getState().failed[pid] || []).filter((f) => !isStaged(f.path)).map((f) => ({ path: f.path, folder: f.folder || "" }));
  if (!items.length) return;
  setFailed(pid, (old) => old.filter((f) => isStaged(f.path)));
  void queueImport({ projectId: pid, items });
}

let seq = 0;
// 每个草稿一条队：一个草稿在等计划结束，不耽误别的草稿
const lines = new Map<string, Promise<unknown>>();
const stops = new Map<string, AbortController>();

export function queueImport(work: ImportWork): Promise<ImportDone | undefined> {
  const batch = `i${Date.now().toString(36)}${++seq}`;
  stops.set(batch, new AbortController());
  useImports.setState((s) => ({ jobs: [...s.jobs, { batch, projectId: work.projectId, started: false, done: 0, total: 0, name: "" }] }));
  useCut.setState({ busy: true });
  const run = (lines.get(work.projectId) || Promise.resolve()).then(() => runImport(work, batch));
  lines.set(work.projectId, run);
  return run;
}

export const cancelImport = (batch: string) => stops.get(batch)?.abort();

const pause = (ms: number, signal: AbortSignal) => new Promise<void>((ok) => {
  const t = window.setTimeout(ok, ms);
  signal.addEventListener("abort", () => { clearTimeout(t); ok(); }, { once: true });
});

/** 执行计划时不能改草稿：先等着，计划结束自动接着导 */
async function send(work: ImportWork, batch: string, signal: AbortSignal): Promise<ImportDone> {
  for (;;) {
    signal.throwIfAborted();
    try {
      return await api.importMedia(work.projectId, { paths: work.paths, folder: work.folder, items: work.items, batch }, signal);
    } catch (e: any) {
      if (!e.busy) throw e;
      setJob(batch, { held: true, done: 0, total: 0, name: "" });
      await pause(1500, signal);
    }
  }
}

async function runImport(work: ImportWork, batch: string): Promise<ImportDone | undefined> {
  const pid = work.projectId;
  const toast = useCut.getState().toast;
  const signal = stops.get(batch)!.signal;
  setJob(batch, { started: true });
  try {
    const r = await send(work, batch, signal);
    const cur = useCut.getState().project;
    if (cur?.id === pid && r.project.rev >= cur.rev) useCut.setState({ project: r.project });
    keepFailed(pid, r.failed);
    toast(summary(r), r.failed.length ? "err" : "ok");
    if (r.existing) useImports.setState({ reveal: { projectId: pid, ids: known(r).map((m) => m.id), at: Date.now() } });
    return r;
  } catch (e: any) {
    if (signal.aborted) {
      discardStaged(work.paths || []);
      toast("已取消导入", "info");
      return undefined;
    }
    // 引擎逐个说明了原因就用它的；整个请求没成就按拖进来的东西记
    const failed: ImportFail[] = e.failed?.length ? e.failed
      : [...(work.paths || []).map((path) => ({ path, folder: work.folder })), ...(work.items || [])].map((f) => ({ ...f, error: e instanceof TypeError ? "和剪辑引擎的连接断了" : e.message }));
    keepFailed(pid, failed);
    toast(failed.length > 1 ? `${failed.length} 个素材没有导入` : failed[0]?.error || e.message, "err");
    return undefined;
  } finally {
    stops.delete(batch);
    useImports.setState((s) => ({ jobs: s.jobs.filter((j) => j.batch !== batch) }));
    if (!useImports.getState().jobs.length) useCut.setState({ busy: false });
  }
}

/** 本来就在素材库里的那些（引擎把它们排在返回结果里，编号是原来的） */
const known = (r: ImportDone) => r.imported.filter((m) => r.known?.includes(m.id));

function summary(r: ImportDone) {
  const fresh = r.imported.length - r.existing, same = r.existing - r.updated.length;
  const old = known(r);
  const where = old[0]?.folder ? `「${old[0].folder.split("/").pop()}」里` : "";
  const said: string[] = [];
  if (fresh) said.push(`导入 ${fresh} 个素材`);
  if (same) said.push(old.length === 1 && !fresh ? `「${old[0].name}」已在素材库${where}，没有重复导入` : `${same} 个已在素材库里`);
  if (r.updated.length) {
    // 新文件变短时，时间线上可能用到了已经没有的部分
    const now = new Map(r.project.media.map((m) => [m.id, m]));
    const over = r.project.tracks.flatMap((t) => t.clips).filter((c) => c.mediaId && r.updated.includes(c.mediaId) && now.get(c.mediaId)?.kind !== "image" && c.inUs + c.durationUs * (c.speed || 1) > now.get(c.mediaId)!.durationUs + 50_000).length;
    said.push(`${r.updated.length} 个文件内容换过，已更新${over ? `；时间线上有 ${over} 个片段超出新文件的长度，请检查` : ""}`);
  }
  if (r.failed.length) said.push(`${r.failed.length} 个没有导入`);
  return said.join("，");
}

const keepFailed = (pid: string, more: ImportFail[]) => {
  if (more.length) setFailed(pid, (old) => [...old.filter((o) => !more.some((m) => m.path === o.path)), ...more]);
};
