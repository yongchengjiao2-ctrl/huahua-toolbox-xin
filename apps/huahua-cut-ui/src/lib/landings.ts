/** 时间线刚画完时置真 */
export const putOn = { drawn: false };
/** 还有几段在排队等上屏幕：这时不要整份重读草稿，不然后面几段会一次全出来 */
export const line = { waiting: 0 };

/** 最多攒几段；再多说明落后太多（或用户点了「立即完成」），不再一段段等 */
const MOST = 8;

/**
 * 引擎一段一段地写，但界面卡一下时几段会一起到。前一段真正上了屏幕，再放下一段，画面上才总是一段一段出现。
 * 所有事件都从这里过，先后次序不变：排队时后面的事件也跟着等。窗口看不见时没有屏幕刷新，直接放行。
 */
export function landings<T extends { type: string }>(give: (ev: T) => void, onScreen: (ev: T) => boolean = () => true) {
  let queue: T[] = [], raf = 0, waited = 0;
  const lands = (ev: T) => (ev.type === "mcp.step" || ev.type === "plan.patch") && onScreen(ev);
  const count = () => { line.waiting = queue.filter(lands).length; };
  const pump = () => {
    raf = 0;
    while (queue.length) {
      const ev = queue.shift()!;
      count();
      const step = lands(ev) && !document.hidden && queue.filter(lands).length < MOST;
      if (step) {
        putOn.drawn = false;
        waited = 0;
        raf = requestAnimationFrame(watch); // 先排好，处理事件出错也不会卡住后面的
      }
      give(ev);
      if (step) return;
    }
  };
  // 时间线画好以后再过一次屏幕刷新才算看得到；时间线收起、没在画时最多等 10 次
  const watch = () => { raf = requestAnimationFrame(putOn.drawn || ++waited >= 10 ? pump : watch); };
  const release = () => { if (document.hidden && raf) { cancelAnimationFrame(raf); pump(); } };
  document.addEventListener("visibilitychange", release);
  return {
    push(ev: T) { queue.push(ev); count(); if (!raf) pump(); },
    stop() { cancelAnimationFrame(raf); raf = 0; queue = []; count(); document.removeEventListener("visibilitychange", release); },
  };
}
