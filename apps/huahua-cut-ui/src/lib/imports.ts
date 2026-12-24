import { create } from "zustand";
import { api } from "./api";
import { useCut } from "./store";
import type { Media, Project } from "./types";

/** 导入素材：全软件排一条队，连着拖几次也不会互相覆盖；草稿在加入时就定好，中途切走也导到原来那个 */

export interface ImportFail { path: string; error: string; /** 原来要放进的文件夹，重试时放回去 */ folder?: string }
export interface ImportWork { projectId: string; paths?: string[]; folder?: string; items?: { path: string; folder: string }[] }
export interface ImportDone { project: Project; imported: Media[]; failed: ImportFail[]; existing: number }
export interface ImportJob { batch: string; projectId: string; started: boolean; done: number; total: number; name: string }

export const useImports = create<{ jobs: ImportJob[]; failed: Record<string, ImportFail[]> }>(() => ({ jobs: [], failed: {} }));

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
let line: Promise<unknown> = Promise.resolve();

export function queueImport(work: ImportWork): Promise<ImportDone | undefined> {
  const batch = `i${Date.now().toString(36)}${++seq}`;
  useImports.setState((s) => ({ jobs: [...s.jobs, { batch, projectId: work.projectId, started: false, done: 0, total: 0, name: "" }] }));
  useCut.setState({ busy: true });
  const run = line.then(() => runImport(work, batch));
  line = run;
  return run;
}

async function runImport(work: ImportWork, batch: string): Promise<ImportDone | undefined> {
  const pid = work.projectId;
  const toast = useCut.getState().toast;
  setJob(batch, { started: true });
  try {
    const r = await api.importMedia(pid, { paths: work.paths, folder: work.folder, items: work.items, batch });
    const cur = useCut.getState().project;
    if (cur?.id === pid && r.project.rev >= cur.rev) useCut.setState({ project: r.project });
    keepFailed(pid, r.failed);
    const fresh = r.imported.length - r.existing;
    const said = [fresh > 0 && `导入 ${fresh} 个素材`, r.existing > 0 && `${r.existing} 个已经在草稿里`, r.failed.length > 0 && `${r.failed.length} 个没有导入`];
    toast(said.filter(Boolean).join("，"), r.failed.length ? "err" : "ok");
    return r;
  } catch (e: any) {
    // 引擎逐个说明了原因就用它的；整个请求没成（比如正在执行计划）就按拖进来的东西记
    const failed: ImportFail[] = e.failed?.length ? e.failed
      : [...(work.paths || []).map((path) => ({ path, folder: work.folder })), ...(work.items || [])].map((f) => ({ ...f, error: e instanceof TypeError ? "和剪辑引擎的连接断了" : e.message }));
    keepFailed(pid, failed);
    toast(failed.length > 1 ? `${failed.length} 个素材没有导入` : failed[0]?.error || e.message, "err");
    return undefined;
  } finally {
    useImports.setState((s) => ({ jobs: s.jobs.filter((j) => j.batch !== batch) }));
    if (!useImports.getState().jobs.length) useCut.setState({ busy: false });
  }
}

const keepFailed = (pid: string, more: ImportFail[]) => {
  if (more.length) setFailed(pid, (old) => [...old.filter((o) => !more.some((m) => m.path === o.path)), ...more]);
};
