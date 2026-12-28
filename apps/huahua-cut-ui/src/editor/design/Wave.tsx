import { useEffect, useMemo, useState } from "react";
import { mediaKey, waveUrl } from "@/lib/api";

const cache = new Map<string, Promise<number[]>>();
/** 引擎算好的峰值，每秒 50 个点；没读到过一会儿再试 */
function peaksOf(pid: string, mid: string) {
  const key = pid + mediaKey(mid);
  let p = cache.get(key);
  if (!p) {
    p = fetch(waveUrl(pid, mid)).then((r) => r.json()).then((d) => { if (!Array.isArray(d.peaks)) throw 0; return d.peaks as number[]; });
    cache.set(key, p);
    p.catch(() => cache.delete(key));
  }
  return p;
}
export function usePeaks(pid: string, mid: string | undefined, fromUs = 0, durationUs = 0, n = 150): number[] | undefined {
  const [all, setAll] = useState<number[]>();
  useEffect(() => {
    let live = true, timer = 0;
    setAll(undefined);
    const load = (wait: number) => { if (mid) peaksOf(pid, mid).then((v) => live && setAll(v), () => { if (live) timer = window.setTimeout(() => load(wait * 2), wait); }); };
    load(1500);
    return () => { live = false; window.clearTimeout(timer); };
  }, [pid, mid]);
  return useMemo(() => {
    if (!all) return undefined;
    const a = (fromUs / 1e6) * 50, w = durationUs ? (durationUs / 1e6) * 50 : all.length;
    const out = Array.from({ length: n }, (_, i) => { let v = 0; for (let k = Math.floor(a + (i * w) / n), z = Math.max(k + 1, a + ((i + 1) * w) / n); k < z; k++) v = Math.max(v, all[k] || 0); return v; });
    const top = Math.max(0.02, ...out);
    return out.map((v) => v / top);
  }, [all, fromUs, durationUs, n]);
}
/** 竖条波形，颜色跟着文字颜色 */
export function Bars({ peaks, n = 150, className = "" }: { peaks?: number[]; n?: number; className?: string }) {
  const d = useMemo(() => Array.from({ length: peaks?.length || n }, (_, i) => { const h = Math.max(0.8, 47 * (peaks?.[i] || 0)); return `M${i * 2 + 1} ${(50 - h).toFixed(1)}V${(50 + h).toFixed(1)}`; }).join(""), [peaks, n]);
  return <svg className={"snd-w " + className} viewBox={`0 0 ${(peaks?.length || n) * 2} 100`} preserveAspectRatio="none" aria-hidden="true"><path d={d} stroke="currentColor" strokeWidth="1.25" fill="none" /></svg>;
}
