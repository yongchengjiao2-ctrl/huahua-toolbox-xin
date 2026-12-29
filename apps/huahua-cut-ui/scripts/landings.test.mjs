// 边剪边看：几段一起到，也要一段画完再放下一段：node scripts/landings.test.mjs
import assert from "node:assert/strict";
import { landings, line, putOn } from "../src/lib/landings.ts";

let jobs = [], id = 0, onHide;
globalThis.document = { hidden: false, addEventListener: (_, f) => (onHide = f), removeEventListener() {} };
globalThis.requestAnimationFrame = (f) => (jobs.push([++id, f]), id);
globalThis.cancelAnimationFrame = (n) => (jobs = jobs.filter(([k]) => k !== n));
const frame = () => { const now = jobs; jobs = []; now.forEach(([, f]) => f()); };
const step = (n, type = "plan.patch") => ({ type, n });

for (const type of ["mcp.step", "plan.patch"]) {
  let got = [], shown = [];
  const flow = landings((ev) => got.push(ev.n));
  [1, 2, 3].forEach((n) => flow.push(step(n, type)));
  assert.equal(line.waiting, 2, "还有两段在等，这时不能整份重读");
  flow.push({ type: "plan", n: 4 });
  for (let i = 0; i < 20; i++) { const had = got.length; frame(); assert.ok(got.slice(had).filter((n) => n < 4).length <= 1, "一次刷新最多放一段"); shown.push(got.length); putOn.drawn = true; }
  assert.equal(line.waiting, 0);
  assert.deepEqual(got, [1, 2, 3, 4], "次序不变，完成的消息排在最后一段后面");
}
{ // 还没画出来就不放下一段；一直不画也不会卡死
  const got = [], flow = landings((ev) => got.push(ev.n));
  flow.push(step(1)); flow.push(step(2));
  for (let i = 0; i < 8; i++) frame();
  assert.deepEqual(got, [1]);
  for (let i = 0; i < 8; i++) frame();
  assert.deepEqual(got, [1, 2]);
  for (let i = 0; i < 20; i++) frame();
}
{ // 窗口看不见：没有屏幕刷新，全部放行
  const got = [], flow = landings((ev) => got.push(ev.n));
  [1, 2, 3].forEach((n) => flow.push(step(n)));
  document.hidden = true; onHide();
  assert.deepEqual(got, [1, 2, 3]);
  flow.push(step(4)); assert.equal(got.length, 4);
  document.hidden = false;
}
{ // 落后太多就追上；别的草稿不用等
  const got = [], flow = landings((ev) => got.push(ev.n));
  for (let n = 1; n <= 30; n++) flow.push(step(n));
  frame(); putOn.drawn = true; frame(); frame(); assert.ok(got.length > 20, "落后太多要追上");
  const other = [], away = landings((ev) => other.push(ev.n), () => false);
  [1, 2].forEach((n) => away.push(step(n))); assert.deepEqual(other, [1, 2]);
}
{ // 目标轨道看不见：先滚、画好再放下；放下后还看不见（新建的轨道）再滚，画好才轮到下一段
  const log = [], hidden = { 1: 1, 2: 0, 3: 2 }; // 每段还要滚几次
  const flow = landings((ev) => log.push("放" + ev.n), () => true, (ev) => (hidden[ev.n] ? (hidden[ev.n]--, log.push("滚" + ev.n), true) : false));
  [1, 2, 3, 4].forEach((n) => flow.push(step(n)));
  assert.deepEqual(log, ["滚1"], "没画好之前不放");
  for (let i = 0; i < 40; i++) { const had = log.length; frame(); assert.ok(log.length - had <= 1); putOn.drawn = true; }
  assert.deepEqual(log, ["滚1", "放1", "放2", "滚3", "放3", "滚3", "放4"]);
}
{ // 积压 8 段以上：不等画完、不停下来滚，但仍是一次刷新只放一段
  const got = [], rolls = [], flow = landings((ev) => got.push(ev.n), () => true, (ev) => (rolls.push(ev.n), false));
  for (let n = 1; n <= 16; n++) flow.push(step(n));
  let ticks = 0;
  while (got.length < 9 && ticks < 60) { const had = got.length; frame(); ticks++; assert.ok(got.length - had <= 1, "加快时也不能两段一起出"); }
  assert.ok(ticks <= 22, `要比平时快：用了 ${ticks} 次刷新`);
  for (let i = 0; i < 60; i++) { const had = got.length; frame(); putOn.drawn = true; assert.ok(got.length - had <= 1); }
  assert.equal(got.length, 16);
}
{ // 看位置时出错，不影响放行
  const got = [], flow = landings((ev) => got.push(ev.n), () => true, () => { throw Error("x"); });
  [1, 2].forEach((n) => flow.push(step(n)));
  for (let i = 0; i < 20; i++) { frame(); putOn.drawn = true; }
  assert.deepEqual(got, [1, 2]);
}
console.log("通过");
