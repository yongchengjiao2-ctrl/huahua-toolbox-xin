// 播放时时间线的翻页规则。node apps/huahua-cut-ui/scripts/play-scroll.test.mjs
import assert from "node:assert/strict";
import { PlayScroll, REST_MS } from "../src/editor/playScroll.ts";
/** 按 60 帧播放，返回每帧播放线在屏幕上的位置和翻页次数 */
function run({ px, width, secs = 20, from = 0, scroll = 0, touch }) {
  const s = new PlayScroll(), at = []; let sl = scroll, pages = 0, now = 0;
  s.next(now, false, 8 + from * px, sl, width);
  for (let f = 0; f < secs * 60; f++) {
    now = f * (1000 / 60);
    const x = 8 + (from + f / 60) * px, user = touch?.(now, sl);
    if (user !== undefined) sl = user;
    const to = s.next(now, true, x, sl, width);
    if (to !== undefined) { sl = to; pages++; }
    at.push(x - sl);
  }
  return { at, pages, sl };
}
for (const px of [0.05, 4, 40, 80, 300, 800]) for (const width of [320, 900, 1800]) {
  const { at, pages } = run({ px, width });
  assert(at.every((v) => v >= 0 && v <= width), `缩放 ${px}、宽 ${width}：播放线一直看得见`);
  const forward = at.filter((v, i) => i && v > at[i - 1]).length;
  assert(forward >= at.length - 1 - pages, `缩放 ${px}、宽 ${width}：除了翻页，播放线每帧都在往前走`);
  assert.equal(pages > 0, 20 * px + 8 > width - Math.min(40, width * 0.1), `缩放 ${px}、宽 ${width}：走到右边才翻页`);
  at.forEach((v, i) => { if (i && v < at[i - 1]) assert(v < width * 0.12, "翻页后回到左侧附近"); });
}
assert.equal(run({ px: 80, width: 900, from: 60, secs: 1 }).pages, 1, "开始播放时播放线不在画面里，先翻过去");
{ // 用户在第 1 秒到第 3 秒之间一直往后滚：不抢；停手 2 秒后才回来
  const seen = [];
  const { at } = run({ px: 80, width: 900, secs: 10, touch: (now, sl) => { seen.push(sl); return now > 1000 && now < 3000 ? 5000 + now : undefined; } });
  const idx = (ms) => Math.round(ms / (1000 / 60));
  assert(at.slice(idx(1050), idx(2950 + REST_MS)).every((v) => v < 0), "滚动中和刚停手时不抢");
  assert(at.slice(idx(3100 + REST_MS)).every((v) => v >= 0), "停手 2 秒后回到播放线");
}
{ // 滚动以后播放线还看得见：停手以后也不动，等它走到右边
  const { pages } = run({ px: 40, width: 900, secs: 12, touch: (now) => (now > 1000 && now < 1100 ? 30 : undefined) });
  assert.equal(pages, 0);
}
console.log("播放翻页规则通过");
