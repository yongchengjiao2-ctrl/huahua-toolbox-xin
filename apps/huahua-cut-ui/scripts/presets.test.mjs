// 我的预设：取哪些参数、套上去改哪些字段。node apps/huahua-cut-ui/scripts/presets.test.mjs
import assert from "node:assert/strict";
import { applyOps, fits, patchFor, take, touched } from "../src/lib/presets.ts";
const T = { x: 0, y: 0, scale: 1, rotation: 0, opacity: 1 }, V = { kind: "video" };
const plain = { id: "p", kind: "video", durationUs: 2e6, volume: 1, transform: T };
const rich = { ...plain, id: "r", transform: { ...T, scale: 0.5 }, grade: { look: "film", intensity: 1 }, effects: ["grain"], volume: 0.5, fadeInUs: 3e5, mask: { shape: "circle", h: 0.5 },
  keyframes: [{ atUs: 0, property: "x", value: 0 }, { atUs: 5e6, property: "x", value: 1 }, { atUs: 0, property: "volume", value: 0.2 }] };
for (const p of ["picture", "grade", "effects", "anim", "sound", "text"]) assert.equal(touched(p, plain), false, p);
assert.deepEqual(["picture", "grade", "effects", "anim", "sound"].filter((p) => touched(p, rich)), ["picture", "grade", "effects", "sound"]);
assert.equal(touched("grade", { ...plain, grade: { intensity: 1, exposure: 0, look: "" } }), false, "调过又调回去的不算");
const all = { id: "1", name: "全部", parts: Object.fromEntries(["picture", "grade", "effects", "anim", "sound"].map((p) => [p, take(p, rich)])) };
const got = patchFor(all, plain, V);
assert.equal(got.transform.scale, 0.5); assert.equal(got.grade.look, "film"); assert.equal(got.grade.exposure, 0, "没存的项写回默认");
assert.equal(got.volume, 0.5); assert.equal(got.anim, null); assert.deepEqual(got.effects, ["grain"]);
assert.deepEqual(got.keyframes.map((k) => k.property + k.atUs), ["x0", "volume0"], "比片段还晚的关键帧不带");
// 只存了调色：别的都不动
const look = { id: "2", name: "只调色", parts: { grade: take("grade", rich) } };
assert.deepEqual(Object.keys(patchFor(look, { ...rich, id: "z" }, V)), ["grade"]);
// 只存了画面：保留目标自己的音量关键帧
const pic = { id: "3", name: "画面", parts: { picture: take("picture", rich) } };
assert.deepEqual(patchFor(pic, { ...plain, keyframes: [{ atUs: 9, property: "volume", value: 1 }, { atUs: 9, property: "y", value: 1 }] }, V).keyframes.map((k) => k.property), ["volume", "x"]);
// 文字、声音各用各的
assert.deepEqual(Object.keys(patchFor(all, { id: "t", kind: "text", durationUs: 1e6, transform: T }, { kind: "text" })).sort(), ["anim", "keyframes", "transform"]);
assert.equal(patchFor(look, { id: "a", kind: "audio", durationUs: 1e6, transform: T }, { kind: "audio" }), undefined);
assert.ok(!fits("grade", { kind: "compound" }, { kind: "audio" }) && fits("sound", { kind: "compound" }, { kind: "audio" }));
const r = applyOps(all, [{ clip: rich, track: V }, { clip: plain, track: { ...V, locked: true } }, { clip: { ...plain, id: "q" }, track: V }]);
assert.deepEqual(r.ids, ["r", "q"]); assert.deepEqual(r.ops.map((o) => o.args.clipId), ["r", "r", "q"], "已有蒙版的先清掉");
console.log("预设规则通过");
