// 预览算法与引擎对照：node --experimental-strip-types scripts/check-anim.ts
import { readFileSync } from "node:fs";
import { animValue, speedAt, srcAt } from "../src/editor/anim.ts";
import { withAnim } from "../src/editor/clipanim.ts";

const path = new URL("../../../services/core-engine/internal/cut/testdata/anim_vectors.json", import.meta.url);
const v = JSON.parse(readFileSync(path, "utf8"));
let bad = 0;
for (const s of v.samples) {
  const c = v.clips[s.clip];
  const got = s.prop === "src" ? srcAt(c, s.local) : s.prop === "speed" ? speedAt(c, s.local) : animValue(withAnim(c), s.prop, s.local);
  if (Math.abs(got - s.value) > 1e-6 * Math.max(1, Math.abs(s.value))) {
    if (bad++ < 10) console.error(`不一致 clip=${s.clip} ${s.prop} @${s.local}: ${got} vs ${s.value}`);
  }
}
console.log(`${v.samples.length} 项，${bad} 项不一致`);
process.exit(bad ? 1 : 0);
