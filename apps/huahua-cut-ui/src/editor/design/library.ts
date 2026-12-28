// 本机音效库：一次把清单取齐，搜索和类别都在本机筛；小波形只给看得见的那几行算，算过的存起来。
import { useEffect, useSyncExternalStore, useState } from "react";
import { api, musicUrl } from "@/lib/api";
import type { MusicItem } from "@/lib/types";
import type { Kind } from "./kinds";

const HAS: [Kind, RegExp][] = [
  ["ambience", /环境|氛围|底噪|雨|雷|风声|海浪|鸟|虫鸣|街道|街头|车流|人群|夜晚|电流|森林|水声|ambien|room.?tone|rain|wind|thunder|crowd|city|traffic/i],
  ["foley", /拟音|脚步|走路|跑步|开门|关门|推门|木门|敲门|布料|衣|键盘|打字|纸|杯|碗|拿|放下|钥匙|脚|foley|footstep|walk|cloth|door|knock|keyboard|typing/i],
  ["voice", /人声|对白|旁白|呼吸|喘息|低语|笑声|哭|尖叫|叹气|voice|vocal|breath|laugh|scream|whisper/i],
];
const DIRECT: [Kind, RegExp][] = [["fx", /特殊音效|特效|转场|撞击|whoosh|impact|riser/i], ["foley", /拟音|foley/i], ["ambience", /环境|氛围|ambien/i], ["voice", /人声|voice|vocal/i]];
/** 是哪一类：先看文件夹怎么分的，再看名字和标签，都看不出来的算特殊音效 */
export function kindOf(it: Pick<MusicItem, "kind" | "category" | "name" | "tags">): Kind {
  for (const [k, re] of DIRECT) if (re.test(it.category || "")) return k;
  if (it.kind === "音乐") return "music";
  const text = `${it.name} ${(it.tags || []).join(" ")}`;
  return HAS.find(([, re]) => re.test(text))?.[0] ?? "fx";
}

export interface Listing { items: MusicItem[]; total: number; loading: boolean; error: string }
const PAGE = 40, lists = new Map<string, MusicItem[]>();
window.addEventListener("cut-library-changed", () => lists.clear());
export const forgetLists = () => lists.clear();
/** 第一页马上显示，其余在后面接着取。搜索词交给引擎（认同义词、「/」排除），类别在本机分 */
export function useListing(query: string, revision: number): Listing & { patch: (it: MusicItem) => void } {
  const [s, set] = useState<Listing>({ items: [], total: 0, loading: true, error: "" });
  useEffect(() => {
    const q = query.trim(), key = revision + "|" + q, ready = lists.get(key);
    if (ready) return set({ items: ready, total: ready.length, loading: false, error: "" });
    let live = true;
    set((o) => ({ ...o, loading: true, error: "" }));
    const timer = window.setTimeout(async () => {
      try {
        const first = await api.music(q, "local", 1), pages = Math.ceil(first.total / PAGE), all: MusicItem[][] = [first.items || []];
        if (!live) return;
        const problem = String(first.meta?.error || "");
        set({ items: all[0], total: first.total, loading: pages > 1, error: problem });
        let next = 2, shown = performance.now();
        await Promise.all([1, 2, 3].map(async () => {
          while (live && next <= pages) {
            const n = next++, r = await api.music(q, "local", n);
            if (!live) return;
            all[n - 1] = r.items || [];
            if (performance.now() - shown > 200) { shown = performance.now(); set({ items: all.flatMap((x) => x || []), total: first.total, loading: true, error: "" }); }
          }
        }));
        if (!live) return;
        const items = all.flat();
        if (lists.size > 12) lists.clear();
        lists.set(key, items);
        set({ items, total: items.length, loading: false, error: problem });
      } catch (e) {
        if (live) set((o) => ({ ...o, loading: false, error: (e as Error).message || "音效清单没有读出来" }));
      }
    }, q ? 220 : 0);
    return () => { live = false; window.clearTimeout(timer); };
  }, [query, revision]);
  return { ...s, patch: (it) => { lists.clear(); set((o) => ({ ...o, items: o.items.map((x) => (x.id === it.id ? it : x)) })); } };
}

// ---------- 小波形 ----------
export interface Mini { peaks: number[]; seconds: number }
const BARS = 60, MAX = 40 * 1024 * 1024;
const minis = new Map<string, Mini | null>(), waiting: string[] = [], watchers = new Set<() => void>(), wanted = new Map<string, number>();
let busy = 0;
const tell = () => watchers.forEach((f) => f());

let db: Promise<IDBDatabase | null> | undefined;
const open = () => (db ??= new Promise((ok) => {
  try {
    const r = indexedDB.open("cut-sound-minis", 1);
    r.onupgradeneeded = () => r.result.createObjectStore("m");
    r.onsuccess = () => ok(r.result);
    r.onerror = () => ok(null);
  } catch { ok(null); }
}));
async function stored(id: string, put?: Mini): Promise<Mini | undefined> {
  const d = await open();
  if (!d) return undefined;
  return new Promise((ok) => {
    try {
      const t = d.transaction("m", put ? "readwrite" : "readonly").objectStore("m"), r = put ? t.put(put, id) : t.get(id);
      r.onsuccess = () => ok(put || (r.result as Mini | undefined));
      r.onerror = () => ok(undefined);
    } catch { ok(undefined); }
  });
}
async function make(id: string): Promise<Mini | null> {
  const old = await stored(id);
  if (old) return old;
  const r = await fetch(musicUrl(id));
  if (!r.ok || Number(r.headers.get("Content-Length")) > MAX) { await r.body?.cancel(); return null; }
  // 降到 8000 单声道再看，长音乐也不占多少内存
  const buf = await new OfflineAudioContext(1, 1, 8000).decodeAudioData(await r.arrayBuffer()), data = buf.getChannelData(0), step = Math.max(1, data.length / BARS);
  const raw = Array.from({ length: BARS }, (_, i) => { let v = 0; for (let k = Math.floor(i * step); k < (i + 1) * step && k < data.length; k += 2) v = Math.max(v, Math.abs(data[k])); return v; });
  const top = Math.max(0.01, ...raw), mini = { peaks: raw.map((v) => Math.round((v / top) * 100) / 100), seconds: buf.duration };
  void stored(id, mini);
  return mini;
}
function pump() {
  while (busy < 2 && waiting.length) {
    const id = waiting.pop()!; // 后划到的先算
    if (!wanted.get(id) || minis.has(id)) continue;
    busy++;
    make(id).catch(() => null).then((m) => { minis.set(id, m); busy--; tell(); pump(); });
  }
}
export function useMini(id: string): Mini | null | undefined {
  useEffect(() => {
    wanted.set(id, (wanted.get(id) || 0) + 1);
    const t = window.setTimeout(() => { if (!minis.has(id)) { waiting.push(id); pump(); } }, 120); // 快速滚过去的不算
    return () => { window.clearTimeout(t); wanted.set(id, wanted.get(id)! - 1); if (!wanted.get(id)) wanted.delete(id); };
  }, [id]);
  return useSyncExternalStore((f) => { watchers.add(f); return () => void watchers.delete(f); }, () => minis.get(id));
}
