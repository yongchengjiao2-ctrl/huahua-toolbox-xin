// 让媒体元素跟住时间线时钟。跳转要从关键帧重新解码，动不动就要大半秒，跳完又落后，越追越卡；
// 所以能用播放速度追上的就不跳：听得见的只微调一点点，听不见的（静音的画面）可以调得多，很快就齐。

type El = HTMLMediaElement;
interface State { /** 上次跳转的时刻 */ jumped: number; /** 跳转后要等着量一次误差 */ check: boolean; /** 跳转本身要花的时间，下次提前这么多 */ lead: number; /** 正在微调 */ steer: boolean; /** 从哪一刻开始播的，那时在素材第几秒 */ began: number; from: number }
const states = new WeakMap<El, State>();

/** 差多少秒才跳转：听得见的，和听不见的 */
const JUMP = 0.35, JUMP_QUIET = 0.9;
/** 两次跳转至少隔这么久（毫秒），追不上时先靠微调 */
const REST = 1500;
/** 按下播放到真的走起来要一会儿，这么久（毫秒）以内不算落后 */
const START = 700;
const ON = 0.012, OFF = 0.004;

/** 误差 drift 秒（正数是播快了）该用多大的倍数去追 */
export function steerBy(drift: number, quiet = false): number {
  const d = Math.abs(drift);
  if (quiet) return drift > 0 ? Math.max(0.5, 1 - d * 4) : Math.min(2, 1 + d * 5);
  const k = d > 0.05 ? 0.12 : d > 0.02 ? 0.06 : 0.015;
  return drift > 0 ? 1 - k : 1 + k;
}

/** 每次跳转告诉播放诊断 */
export const jumps: { say?: (row: Record<string, unknown>) => void } = {};

/** 这一帧里正在播的元素各落后时钟多少秒 */
let lags: { late: number; quiet: boolean }[] = [];
/** 大家都落后时（读盘慢），让时钟等一等，不用每一路都加速去追。刚按下播放（first）时等到听得见的都走起来，声音画面从一开始就是齐的。返回要等的秒数 */
export function clockWait(first = false): number {
  const heard = first ? lags.filter((x) => !x.quiet) : [];
  const wait = heard.length ? Math.max(...heard.map((x) => x.late)) : lags.length ? Math.min(...lags.map((x) => x.late)) : 0;
  lags = [];
  return wait > 0.01 ? Math.min(wait, 0.25) : 0;
}

/** 还没轮到的先静音走起来：left 秒以后正好走到 to。按下播放到真的动起来快慢不一，用速度补齐；从素材开头起播、前面没有余量的就慢慢挪 */
export function rollTo(el: El, to: number, left: number, rate: number) {
  if (el.seeking || el.readyState === 0) return;
  const k = (to - el.currentTime) / Math.max(0.03, left), v = Math.min(rate * 3, Math.max(0.0625, k)), near = Math.abs(v - rate) < rate * 0.04 ? rate : v < 0.25 ? 0.0625 : Math.round(v * 20) / 20;
  if (Math.abs(el.playbackRate - near) > 0.001) el.playbackRate = near;
  if (el.paused) el.play().catch(() => undefined);
}

/** 播放中每帧调用：want 是这一刻该播到的素材秒数，rate 是片段速度 */
export function followClock(el: El, want: number, rate: number, now = performance.now()) {
  let s = states.get(el);
  if (!s) states.set(el, (s = { jumped: -Infinity, check: false, lead: 0.05, steer: false, began: now, from: el.currentTime }));
  if (el.paused) { s.began = now; s.from = el.currentTime; }
  const quiet = el.muted || el.volume === 0, starting = now - s.began < START && Math.abs(el.currentTime - s.from) < 0.02;
  const drift = (el.currentTime - want) / rate; // 换成听的人感觉到的时间
  if (!el.paused && !el.seeking) lags.push({ late: -drift, quiet });
  if (s.check && !el.paused && now - s.jumped > 60) {
    s.check = false;
    s.lead = Math.min(0.3, Math.max(0, s.lead - drift * 0.7));
  }
  const far = Math.abs(drift) > (quiet ? JUMP_QUIET : JUMP), away = Math.abs(drift) > 2; // 差得很远是换了位置，不用等
  if ((far && !starting && now - s.jumped > REST) || away) {
    jumps.say?.({ event: "jump", drift: Math.round(drift * 1000), began: Math.round(now - s.began), moved: Math.round((el.currentTime - s.from) * 1000), quiet, video: el.tagName === "VIDEO", ready: el.readyState, rate: el.playbackRate });
    s.jumped = now;
    s.check = true;
    s.steer = false;
    el.currentTime = Math.max(0, want + s.lead * rate);
  }
  s.steer = Math.abs(drift) > (s.steer ? OFF : ON);
  const raw = Math.min(16, Math.max(0.0625, rate * (s.steer && !el.paused && !el.seeking && !starting ? steerBy(drift, quiet) : 1)));
  const to = quiet ? Math.round(raw * 20) / 20 || raw : raw; // 听不见的按 0.05 一档，不用每帧都改
  if (Math.abs(el.playbackRate - to) > 0.001) el.playbackRate = to;
}
