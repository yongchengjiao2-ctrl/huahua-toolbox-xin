/** 时间线刚画完时置真 */
export const putOn = { drawn: false };
/** 还有几段在排队等上屏幕：这时不要整份重读草稿，不然后面几段会一次全出来 */
export const line = { waiting: 0 };

/** 攒到这么多段就加快：每次屏幕刷新放一段，不再等画完、也不为它停下来滚动 */
const MANY = 8;
/** 再多说明落后太多（或用户点了「立即完成」），一次追到只剩 MANY 段以内 */
const FLOOD = 20;

/**
 * 引擎一段一段地写，但界面卡一下时几段会一起到。前一段真正上了屏幕，再放下一段，画面上才总是一段一段出现。
 * 所有事件都从这里过，先后次序不变：排队时后面的事件也跟着等。窗口看不见时没有屏幕刷新，直接放行。
 * look：这一段落下的地方看不见时滚过去，返回有没有滚动。先滚到、画好，再放下；轨道是新建的就放下以后再滚。
 */
export function landings<T extends { type: string }>(give: (ev: T) => void, onScreen: (ev: T) => boolean = () => true, look: (ev: T) => boolean = () => false) {
  let queue: T[] = [], raf = 0, waited = 0, flood = false;
  /** 已经为它滚过的、刚放下还没看过位置的 */
  let looked: T | undefined, fresh: T | undefined;
  const lands = (ev: T) => (ev.type === "mcp.step" || ev.type === "plan.patch") && onScreen(ev);
  const count = () => { line.waiting = queue.filter(lands).length; };
  const see = (ev: T) => { try { return look(ev); } catch { return false; } };
  const wait = () => {
    putOn.drawn = false;
    waited = 0;
    raf = requestAnimationFrame(watch);
  };
  const pump = () => {
    raf = 0;
    while (queue.length) {
      const ev = queue[0], shown = lands(ev) && !document.hidden, behind = line.waiting - (lands(ev) ? 1 : 0);
      flood = behind >= FLOOD || (flood && behind >= MANY);
      const step = shown && !flood;
      if (step && behind < MANY && looked !== ev && see(ev)) {
        looked = ev;
        return wait();
      }
      queue.shift();
      looked = undefined;
      count();
      if (step) { // 先排好，处理事件出错也不会卡住后面的
        if (behind < MANY) { fresh = ev; wait(); }
        else raf = requestAnimationFrame(pump);
      }
      give(ev);
      if (step) return;
    }
  };
  // 时间线画好以后再过一次屏幕刷新才算看得到；时间线收起、没在画时最多等 10 次
  const watch = () => {
    const ev = fresh;
    fresh = undefined;
    if (ev && see(ev)) return wait();
    raf = requestAnimationFrame(putOn.drawn || ++waited >= 10 ? pump : watch);
  };
  const release = () => { if (document.hidden && raf) { cancelAnimationFrame(raf); pump(); } };
  document.addEventListener("visibilitychange", release);
  return {
    push(ev: T) { queue.push(ev); count(); if (!raf) pump(); },
    stop() { cancelAnimationFrame(raf); raf = 0; queue = []; fresh = looked = undefined; count(); document.removeEventListener("visibilitychange", release); },
  };
}
