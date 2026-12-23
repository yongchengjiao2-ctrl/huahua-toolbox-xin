// 多光标的纯计算与混音对照：node scripts/crew.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { ease, fadeIn, FollowGate, placeLabels } from "../src/editor/crew/motion.ts";
import { mixGain } from "../src/editor/mix.ts";

assert.equal(ease(0), 0);
assert.equal(ease(1), 1);
for (let i = 0, last = 0; i <= 100; i++) { const v = ease(i / 100); assert.ok(v >= last && v <= 1); last = v; }
assert.ok(ease(0.3) > 0.65, "先快后慢");
assert.ok(Math.abs(fadeIn(0) - 0.35) < 1e-9 && fadeIn(0.12) === 1);

// 16 个光标挤在同一点、角落和随机位置，标签都不重叠、不出界
const overlap = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
for (const at of [() => [700, 500], () => [1595, 995], () => [2, 990], () => [Math.random() * 300 + 1200, Math.random() * 200 + 700]]) {
  const boxes = placeLabels(Array.from({ length: 16 }, () => { const [x, y] = at(); return { x, y, w: 80 + Math.random() * 65, h: 20, dx: 13, dy: 21 }; }), 1600, 1000);
  boxes.forEach((a, i) => {
    assert.ok(a.x >= 0 && a.y >= 0 && a.x + a.w <= 1600 && a.y + a.h <= 1000, "出界");
    boxes.slice(i + 1).forEach((b) => assert.ok(!overlap(a, b), "标签重叠"));
  });
}

const gate = new FollowGate();
assert.ok(gate.allow(0) && !gate.allow(279) && gate.allow(280));
gate.userScrolled(1000);
assert.ok(!gate.allow(2699) && gate.allow(2700));

const vectors = JSON.parse(readFileSync(new URL("../../../services/core-engine/internal/cut/testdata/mix_vectors.json", import.meta.url), "utf8"));
let n = 0;
for (const v of vectors) for (const t of v.project.tracks) for (const c of t.clips) v.points[c.id].forEach((want, i) => {
  const got = mixGain(v.project, t, c, c.startUs + i * 50_000, v.spans);
  assert.ok(Math.abs(got - want) < 1e-5, `${v.name} ${c.id} @${i / 20}s 预览 ${got} 导出 ${want}`);
  n++;
});
console.log(`光标计算通过；混音 ${n} 项与引擎一致`);
