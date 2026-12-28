// 草稿在生成途中被删掉时，声音存进了本机库的「生成的声音」。做完时提示一次；当时界面没开着，下次到首页再提示。
import { api } from "./api";
import { useCut } from "./store";

interface Kept { jobId: string; savedTo?: string; step: string; createdAt?: string }
const KEY = "cut-kept-sounds";
const told = (): string[] => { try { const v = JSON.parse(localStorage.getItem(KEY) || "[]"); return Array.isArray(v) ? v : []; } catch { return []; } };

export function tellKept(j: Kept | undefined) {
  if (!j?.savedTo || !["done", "partial"].includes(j.step) || told().includes(j.jobId)) return;
  localStorage.setItem(KEY, JSON.stringify([...told(), j.jobId].slice(-200)));
  window.dispatchEvent(new Event("cut-library-changed"));
  useCut.getState().toast(`草稿已删除，声音做好了，在「音频 → 本机库」的「${j.savedTo}」里`, "ok");
}
export async function missedKept() {
  const r = await api.soundJobs().catch(() => undefined);
  for (const j of r?.items || []) if (Date.now() - Date.parse(j.createdAt || "") < 7 * 86400_000) tellKept(j);
}
