import { api, editing } from "@/lib/api";
import type { Clip, Project } from "@/lib/types";
import type { Span } from "./mix";

// 预览用的人声区间，与导出同一个结果。工程对象每次修改都会换新，换了就重新取；取回来之前沿用上一次的。
// 键是复合片段的编号，主时间线是空的
type Entry = { project: Project; id: string; spans: Span[]; under: Record<string, Span[]> };
const kept = new Map<string, Entry>();

/** 片段该在哪里压低：指定了人声轨的用那些轨道，其余用自动判断的 */
export type SpansOf = (c: Clip) => readonly Span[];
const of = (v: { spans: Span[]; under: Record<string, Span[]> }): SpansOf => (c) => (c.duckUnder?.length && v.under[c.duckUnder.join(",")]) || v.spans;

export function duckSpans(p: Project, inside = editing.project === p.id ? editing.compound : ""): SpansOf {
  const old = kept.get(inside);
  if (old?.project === p) return of(old);
  const same = old?.id === p.id ? old : undefined;
  const mine: Entry = { project: p, id: p.id, spans: same?.spans || [], under: same?.under || {} };
  if (kept.size > 40) kept.clear();
  kept.set(inside, mine);
  const now = of(mine);
  if (!p.tracks.some((t) => t.clips.some((c) => (c.duckDb ?? 0) < 0))) return now;
  const take = (r: { spans: Span[]; under?: Record<string, Span[]>; pending: boolean }) => {
    if (kept.get(inside) === mine) { mine.spans = r.spans; mine.under = r.under || {}; }
    return r.pending && kept.get(inside) === mine;
  };
  // 先用现成的波形；还没有波形的素材先按整段算，生成好再换上
  void api.voiceSpans(p.id, false, inside).then(take).then((pending) => (pending ? api.voiceSpans(p.id, true, inside).then(take) : false)).catch(() => undefined);
  return now;
}
