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
console.log("通过");
