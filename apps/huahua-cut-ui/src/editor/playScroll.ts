// 播放时时间线怎么滚：播放线自己往前走，走到右边缘附近翻一页，回到左侧附近接着走。
// 用户滚动过（滚轮、触摸板、拖滚动条）就不抢；停手 REST_MS 以后，播放线不在画面里才翻回去，在画面里就等它走到右边。

export const REST_MS = 2000;
/** 离右边缘多近就翻页；翻过去以后播放线离左边多远 */
const EDGE = 40, LEAD = 0.06;

/** 翻页后的滚动位置。x 是播放线在时间线内容里的位置 */
export const pageTurn = (x: number, width: number) => Math.max(0, Math.round(x - Math.max(16, width * LEAD)));

export class PlayScroll {
  private seen = NaN;
  private touched = -Infinity;
  private on = false;
  /** 正按着滚动条 */
  held = false;

  /** 每帧调用一次；需要滚动时返回新的位置 */
  next(now: number, playing: boolean, x: number, scroll: number, width: number): number | undefined {
    const start = playing && !this.on;
    this.on = playing;
    if (!Number.isNaN(this.seen) && Math.abs(scroll - this.seen) > 1) this.touched = now; // 不是这里滚的
    this.seen = scroll;
    if (!playing || width <= 0) return undefined;
    const edge = Math.min(EDGE, width * 0.1), at = x - scroll;
    if (at >= -0.5 && at <= width - edge) return undefined;
    if (!start && (this.held || now - this.touched < REST_MS)) return undefined;
    const to = pageTurn(x, width);
    if (Math.abs(to - scroll) < 1) return undefined;
    this.seen = to;
    return to;
  }
}

let line = NaN, at = 0;
/** 时间线要不要重画：只是播放线在走时，挪不到一个像素就不画，挪了也每秒最多画 30 遍，把时间让给播放器 */
export function needsDraw<T extends { playheadUs: number; pxPerSec: number; playing: boolean }>(s: T, old: T, now = performance.now()): boolean {
  for (const k in s) if (k !== "playheadUs" && s[k] !== old[k]) return true;
  const x = Math.round((s.playheadUs * s.pxPerSec * (globalThis.devicePixelRatio || 1)) / 1e6);
  if (x === line || (s.playing && now - at < 30)) return false;
  line = x;
  at = now;
  return true;
}
