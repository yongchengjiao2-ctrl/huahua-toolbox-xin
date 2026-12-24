// 蒙版与引擎逐项对照：node scripts/mask.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { maskAlpha, maskDist, maskGeo, maskRaster } from "../src/editor/mask/shape.ts";

const list = JSON.parse(readFileSync(new URL("../../../services/core-engine/internal/cut/testdata/mask_vectors.json", import.meta.url), "utf8"));
let n = 0;
for (const { mask, w, h, alpha } of list) {
  const g = maskGeo(mask, w, h), buf = maskRaster(g, w, h);
  let i = 0;
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
    const v = buf[y * w + x] >>> 24;
    assert.equal(v, maskAlpha(g, maskDist(g, x + 0.5, y + 0.5)), `按块跳过算错了 ${JSON.stringify(mask)} ${x},${y}`);
    if (x % 7 === 0 && y % 7 === 0) { assert.ok(Math.abs(v - alpha[i++]) <= 1, `${JSON.stringify(mask)} ${x},${y}: ${v} ≠ ${alpha[i - 1]}`); n++; }
  }
  assert.equal(i, alpha.length);
}
console.log(`蒙版 ${list.length} 组 ${n} 个点与引擎一致`);
