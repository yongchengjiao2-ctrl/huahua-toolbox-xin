// 三段调色与引擎、参考源码对照：node scripts/tone.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { toneFilter, toneOf, toneShift } from "../src/editor/tone.ts";

const { cases } = JSON.parse(readFileSync(new URL("../../../services/core-engine/internal/cut/testdata/tone_vectors.json", import.meta.url), "utf8"));
let n = 0;
for (const { grade, samples } of cases) {
  const t = toneOf(grade);
  for (const s of samples) {
    const l = Math.min(1, Math.max(0, 0.2126 * s.in[0] + 0.7152 * s.in[1] + 0.0722 * s.in[2]));
    s.in.forEach((v, ch) => { assert.ok(Math.abs(v + toneShift(t, ch, l) - s.out[ch]) < 1e-9, JSON.stringify({ grade, s })); n++; });
  }
}
for (const g of [undefined, null, {}, { shadows: 0, highlights: 0, midtones: 0, shadowWheel: null }, { exposure: 1, shadowWheel: { x: 0, y: 0 } }]) assert.equal(toneOf(g), undefined);
assert.equal(toneFilter({ shadows: 1 }), "", "没有页面时不生成滤镜");
console.log(`三段调色 ${n} 项与参考源码一致`);
