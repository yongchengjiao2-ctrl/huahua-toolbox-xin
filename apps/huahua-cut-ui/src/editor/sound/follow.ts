// 让媒体元素跟住时间线时钟。差得多才跳转；差得少就把播放速度微调一点慢慢追上，听不出来，也不会因为反复跳转而卡顿。

type El = HTMLMediaElement;
interface State { /** 上次跳转的时刻 */ jumped: number; /** 跳转后要等着量一次误差 */ check: boolean; /** 跳转本身要花的时间，下次提前这么多 */ lead: number; /** 正在微调 */ steer: boolean }
const states = new WeakMap<El, State>();

/** 差多少秒才跳转 */
const JUMP = 0.25;
/** 两次跳转至少隔这么久（毫秒），追不上时先靠微调 */
const REST = 900;
const ON = 0.012, OFF = 0.004;

/** 误差 drift 秒（正数是播快了）该用多大的倍数去追 */
export function steerBy(drift: number): number {
  const d = Math.abs(drift), k = d > 0.05 ? 0.12 : d > 0.02 ? 0.06 : 0.015;
  return drift > 0 ? 1 - k : 1 + k;
}

/** 这一帧里正在播的元素各落后时钟多少秒 */
let lags: number[] = [];
/** 大家都落后时（刚起播、读盘慢），让时钟等一等，不用每一路都加速去追。返回要等的秒数 */
export function clockWait(): number {
  const wait = lags.length ? Math.min(...lags) : 0;
  lags = [];
  return wait > 0.01 ? Math.min(wait, JUMP) : 0;
}

/** 播放中每帧调用：want 是这一刻该播到的素材秒数，rate 是片段速度 */
export function followClock(el: El, want: number, rate: number, now = performance.now()) {
  let s = states.get(el);
  if (!s) states.set(el, (s = { jumped: -Infinity, check: false, lead: 0.05, steer: false }));
  const drift = (el.currentTime - want) / rate; // 换成听的人感觉到的时间
  if (!el.paused && !el.seeking) lags.push(-drift);
  if (s.check && !el.paused && now - s.jumped > 60) {
    s.check = false;
    s.lead = Math.min(0.3, Math.max(0, s.lead - drift * 0.7));
  }
  const far = Math.abs(drift) > JUMP;
  if (far && (now - s.jumped > REST || Math.abs(drift) > 1)) { // 差一秒以上是换了位置，不用等
    s.jumped = now;
    s.check = true;
    s.steer = false;
    el.currentTime = Math.max(0, want + s.lead * rate);
  }
  s.steer = Math.abs(drift) > (s.steer ? OFF : ON);
  const to = Math.min(16, Math.max(0.0625, rate * (s.steer && !el.paused && !el.seeking ? steerBy(drift) : 1)));
  if (Math.abs(el.playbackRate - to) > 0.001) el.playbackRate = to;
}
