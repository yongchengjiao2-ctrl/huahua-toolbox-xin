// 连着点上下箭头、滚轮、方向键：停手后才提交一次，合成一步撤销。同一时间只有一个在等，换了别的参数就先把上一个写掉。
type Job = { key: unknown; run: () => unknown; timer: number };
let waiting: Job | undefined;

export const LATER_MS = 450;

export function later(key: unknown, run: () => unknown) {
  void flushLater(key);
  dropLater(key);
  waiting = { key, run, timer: window.setTimeout(() => void flushLater(), LATER_MS) };
}

/** 现在就提交。撤销、别的修改、切换草稿、导出之前都要先调。except：是它自己在等就不动 */
export function flushLater(except?: unknown): unknown {
  const w: Job | undefined = waiting;
  if (!w || (except !== undefined && w.key === except)) return;
  waiting = undefined;
  clearTimeout(w.timer);
  return w.run();
}
export function dropLater(key: unknown) {
  if (!waiting || waiting.key !== key) return;
  clearTimeout(waiting.timer);
  waiting = undefined;
}
export const hasLater = () => !!waiting;

if (typeof window !== "undefined") window.addEventListener("pagehide", () => void flushLater());
