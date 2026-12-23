import { api } from "@/lib/api";
import type { Project } from "@/lib/types";
import type { Span } from "./mix";

// 预览用的人声区间，与导出同一个结果。工程对象每次修改都会换新，换了就重新取；取回来之前沿用上一次的。
let current: { project: Project; id: string; spans: Span[] } | undefined;

export function duckSpans(p: Project): readonly Span[] {
  if (current?.project === p) return current.spans;
  const kept = current?.id === p.id ? current.spans : [];
  const mine = (current = { project: p, id: p.id, spans: kept });
  if (!p.tracks.some((t) => t.clips.some((c) => (c.duckDb ?? 0) < 0))) return kept;
  const take = (r: { spans: Span[]; pending: boolean }) => {
    if (current === mine) mine.spans = r.spans;
    return r.pending && current === mine;
  };
  // 先用现成的波形；还没有波形的素材先按整段算，生成好再换上
  void api.voiceSpans(p.id, false).then(take).then((pending) => (pending ? api.voiceSpans(p.id, true).then(take) : false)).catch(() => undefined);
  return kept;
}
