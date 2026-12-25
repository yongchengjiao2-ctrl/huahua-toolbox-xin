// 版面计算的单元测试：node scripts/layout.test.mjs
import assert from "node:assert/strict";
import { defaultLayout, fits, GAP, MIN, move, PANES, panesIn, resize, restore, same, solve, STAGE_PAD, step, unsize } from "../src/lib/layout.ts";

const wide = { w: 1920, h: 978, ratio: 848 / 480 }, open = { w: 1600, h: 946, ratio: 16 / 9 }, tall = { ...wide, ratio: 9 / 16 }, small = { w: 1280, h: 666, ratio: 16 / 9 };
const shut = (v) => ({ ...v, hidden: new Set(["agent"]) });
const D = defaultLayout();
/** 铺满、不重叠、分界线两边挨着 */
function whole(t, v) {
  const s = solve(t, v), list = Object.values(s.panes);
  const area = list.reduce((n, r) => n + r.w * r.h, 0) + s.bars.reduce((n, b) => n + b.rect.w * b.rect.h, 0);
  assert.equal(area, v.w * v.h, "铺满窗口");
  for (const a of list) for (const b of list) if (a !== b) assert.ok(a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y, "不重叠");
  for (const [p, r] of Object.entries(s.panes)) { assert.ok(r.w > 0 && r.h > 0, p); if (fits(t, v)) assert.ok(r.w >= MIN[p][0] && r.h >= MIN[p][1], `${p} 小于最小尺寸 ${JSON.stringify(r)}`); }
  return s;
}

// 默认排法，自动分宽度
let s = whole(D, shut(wide)).panes;
const stage = (r, v) => { const bw = r.w - STAGE_PAD * 2, bh = r.h - 36 - STAGE_PAD * 2, w = Math.min(bw, bh * v.ratio); return (r.w - w) / 2; };
assert.ok(stage(s.player, wide) <= STAGE_PAD + 0.5, `横屏左右留白 ${stage(s.player, wide)}`);
assert.ok(s.lib.w > 250 && s.lib.w <= 500 && s.insp.w > 317 && s.insp.w <= 480);
s = whole(D, shut(tall)).panes;
assert.ok(s.lib.w <= 320 && s.insp.w <= 360, "竖屏两边不撑得过宽");
// 计划面板开着时画面多宽（总控定的目标是 940、420；AE-18 四周多留 4 像素放把手，1920 宽时少 14）；开关计划，时间线高度不变
for (const [v, want] of [[wide, 926], [small, 420]]) { const p = whole(D, v).panes; assert.ok(p.player.w - STAGE_PAD * 2 >= want && (p.player.h - 36 - STAGE_PAD * 2) * v.ratio >= want, `${v.w}：${p.player.w}×${p.player.h}`); }
for (const v of [wide, open, small]) assert.equal(solve(D, v).panes.tl.h, solve(D, shut(v)).panes.tl.h);
whole(D, open); whole(D, small); whole(D, shut(small));

// 拖分界线：只动两边；到最小就停；窗口变小再变大，拖出来的尺寸还在
let v = shut(open), bars = solve(D, v).bars, one = bars.find((b) => b.dir === "row" && b.a === 0);
const before = solve(D, v).panes;
let t = resize(D, v, one, before.lib.w + 60), now = whole(t, v).panes;
assert.equal(now.lib.w, before.lib.w + 60); assert.equal(now.insp.w, before.insp.w, "另一边不跟着动");
now = whole(resize(D, v, one, 5), v).panes; assert.equal(now.lib.w, MIN.lib[0]);
now = whole(resize(D, v, one, 5000), v).panes; assert.equal(now.player.w, MIN.player[0]);
whole(t, shut(small)); assert.equal(solve(t, v).panes.lib.w, before.lib.w + 60);
assert.deepEqual(solve(unsize(t, one), v).panes, before, "双击恢复");

// 移动：哪儿都能放，每次都铺满；从任何排法都能对调回来
let seed = 7; const rnd = (n) => (seed = (seed * 16807) % 2147483647) % n;
for (let k = 0; k < 4000; k++) {
  if (k % 25 === 0) t = D;
  const p = PANES[rnd(5)], q = [...PANES, "edge"][rnd(6)], sides = q === "edge" ? ["left", "right", "up", "down"] : ["left", "right", "up", "down", "swap"], side = sides[rnd(sides.length)], view = [open, shut(open), wide, small, tall][rnd(5)];
  if (q === p) continue;
  const next = rnd(4) ? move(t, view, p, { to: q, side }) : step(t, view, p, sides[rnd(4)]) ?? t;
  assert.deepEqual([...panesIn(next)].sort(), [...PANES].sort(), "一块不少");
  assert.ok(restore(JSON.parse(JSON.stringify(next))), "能存能读");
  const r = whole(next, view); whole(next, open); whole(next, shut(small));
  if (r.bars.length) { const b = r.bars[rnd(r.bars.length)]; t = resize(next, view, b, rnd(1200)); whole(t, view); } else t = next;
}
const beside = (a, b, side) => { const r = solve(move(D, open, a, { to: b, side }), open).panes, [x, y] = [r[a], r[b]]; return side === "left" ? x.x + x.w + GAP === y.x : side === "right" ? y.x + y.w + GAP === x.x : side === "up" ? x.y + x.h + GAP === y.y : y.y + y.h + GAP === x.y; };
for (const a of PANES) for (const b of PANES) if (a !== b) {
  for (const side of ["left", "right", "up", "down"]) assert.ok(beside(a, b, side), `${a} 放到 ${b} 的 ${side}`);
  assert.ok(same(move(move(D, open, a, { to: b, side: "swap" }), open, a, { to: b, side: "swap" }), D, open), "对调两次回到原样");
}
// 跨排对调：两块换位置，格子大小不变
{ const a = solve(D, open).panes, z = solve(move(D, open, "player", { to: "tl", side: "swap" }), open).panes; assert.deepEqual([z.player, z.tl], [a.tl, a.player]); }
// 键盘：右移越过播放器，再右移越过属性，再右移出去一层；上移能回来
t = step(D, open, "lib", "right"); assert.equal(JSON.stringify(panesIn(t)), '["player","lib","insp","tl","agent"]');
t = step(step(t, open, "lib", "right"), open, "lib", "right"); assert.equal(JSON.stringify(panesIn(t)), '["player","insp","tl","lib","agent"]');
assert.equal(step(D, open, "agent", "right"), undefined, "已经在最右边");
assert.equal(step(D, shut(open), "tl", "down"), undefined, "计划收起时，时间线已经在最下面"); assert.ok(step(D, open, "tl", "down"));
assert.ok(step(step(D, open, "tl", "down"), open, "tl", "up"));
// 放不下的不让放
assert.ok(!fits(PANES.slice(1).reduce((x, p) => move(x, small, p, { to: "lib", side: "right" }), D), small));
// 坏的存档
for (const bad of [null, 5, "lib", {}, { dir: "row", kids: [] }, { dir: "row", kids: [{ node: "lib" }, { node: "lib" }] }, { dir: "x", kids: D.kids }, { ...D, kids: D.kids.slice(1) }]) assert.equal(restore(bad), undefined);
assert.deepEqual(restore(JSON.parse(JSON.stringify(D))), D);
console.log("版面计算通过");
