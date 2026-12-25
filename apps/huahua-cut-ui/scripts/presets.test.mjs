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
assert.deepEqual(got.keyframes.map((k) => k.property + k.atUs), ["x0", "x2000000", "volume0"], "老预设没记时长：按最后一个关键帧压进来，不丢");
// 关键帧按片段长短压缩：短的按比例，一样长或更长的保持原时间；音量和画面用同一个比例
const push = { ...plain, durationUs: 6e6, keyframes: [{ atUs: 0, property: "scale", value: 1, ease: "out" }, { atUs: 5e6, property: "scale", value: 2 }, { atUs: 3e6, property: "volume", value: 0.5 }] };
const zoom = { id: "4", name: "推近", durationUs: 6e6, parts: { picture: take("picture", push), sound: take("sound", push) } }, times = (p, d) => patchFor(p, { ...plain, durationUs: d }, V).keyframes.map((k) => k.property + k.atUs);
assert.deepEqual(times(zoom, 2e6), ["scale0", "scale1666667", "volume1000000"]);
for (const d of [6e6, 9e6]) assert.deepEqual(times(zoom, d), ["scale0", "scale5000000", "volume3000000"]);
assert.deepEqual(times({ ...zoom, durationUs: undefined }, 2e6), ["scale0", "scale2000000", "volume1200000"]);
assert.deepEqual(times({ ...zoom, durationUs: undefined }, 5.5e6), ["scale0", "scale5000000", "volume3000000"], "老预设：放得下就不动");
assert.equal(patchFor(zoom, { ...plain, durationUs: 2e6 }, V).keyframes[0].ease, "out");
assert.equal(zoom.parts.picture.keyframes[1].atUs, 5e6, "预设本身不变");
// 只存了调色：别的都不动
const look = { id: "2", name: "只调色", parts: { grade: take("grade", rich) } };
assert.deepEqual(Object.keys(patchFor(look, { ...rich, id: "z" }, V)), ["grade"]);
// 只存了画面：保留目标自己的音量关键帧
const pic = { id: "3", name: "画面", parts: { picture: take("picture", rich) } };
assert.deepEqual(patchFor(pic, { ...plain, keyframes: [{ atUs: 9, property: "volume", value: 1 }, { atUs: 9, property: "y", value: 1 }] }, V).keyframes.map((k) => k.property), ["volume", "x", "x"]);
// 文字、声音各用各的
assert.deepEqual(Object.keys(patchFor(all, { id: "t", kind: "text", durationUs: 1e6, transform: T }, { kind: "text" })).sort(), ["anim", "keyframes", "transform"]);
assert.equal(patchFor(look, { id: "a", kind: "audio", durationUs: 1e6, transform: T }, { kind: "audio" }), undefined);
assert.ok(!fits("grade", { kind: "compound" }, { kind: "audio" }) && fits("sound", { kind: "compound" }, { kind: "audio" }));
const r = applyOps(all, [{ clip: rich, track: V }, { clip: plain, track: { ...V, locked: true } }, { clip: { ...plain, id: "q" }, track: V }]);
assert.deepEqual(r.ids, ["r", "q"]); assert.deepEqual(r.ops.map((o) => o.args.clipId), ["r", "r", "q"], "已有蒙版的先清掉");
// 滤镜强度的标记：新数据带着走；老数据、老预设写明 false，套上去还是全强度
const mixed = (g) => patchFor({ id: "7", name: "滤镜", parts: { grade: take("grade", { ...plain, grade: g }) } }, { ...plain, grade: { look: "cool", intensity: 0.2, lookMix: true } }, V).grade;
assert.equal(mixed({ look: "warm", intensity: 0.5, lookMix: true }).lookMix, true); assert.equal(mixed({ look: "warm", intensity: 0.5 }).lookMix, false); assert.equal(mixed({ look: "warm", intensity: 0.5 }).intensity, 0.5);
// 附在片段上的特效：一起存；每套一次换新编号，套到短的片段上时间同比例压缩
const mosaic = { id: "c_1", kind: "effect", effects: ["mosaic"], strength: 0.7, startUs: 1e6, durationUs: 2e6, mask: { shape: "circle", h: 0.4 }, keyframes: [{ atUs: 1e6, property: "maskX", value: 0.5 }] }, whole = { id: "c_2", kind: "effect", effects: ["blur"], startUs: 0, durationUs: 0 };
const boxed = { ...plain, durationUs: 4e6, fx: [mosaic, whole] }, hide = { id: "5", name: "打码", durationUs: 4e6, parts: { effects: take("effects", boxed) } };
assert.ok(touched("effects", boxed));
const [f1, f2] = patchFor(hide, { ...plain, durationUs: 2e6 }, V).fx, again = patchFor(hide, { ...plain, durationUs: 8e6 }, V).fx;
assert.deepEqual([f1.startUs, f1.durationUs, f1.keyframes[0].atUs, f1.strength, f1.mask.h, f2.durationUs], [5e5, 1e6, 5e5, 0.7, 0.4, 0]);
assert.equal(new Set([f1.id, f2.id, again[0].id, "c_1", "c_2"]).size, 5); assert.equal(again[0].startUs, 1e6); assert.equal(mosaic.keyframes[0].atUs, 1e6);
const both = applyOps(hide, ["m", "n"].map((id) => ({ clip: { ...plain, id }, track: V }))).ops.flatMap((o) => o.args.patch.fx.map((f) => f.id));
assert.equal(both.length, 4); assert.equal(new Set(both).size, 4, "一次用到两段，编号不重复");
assert.deepEqual(patchFor({ id: "6", name: "老预设", parts: { effects: { effects: ["grain"] } } }, boxed, V), { effects: ["grain"], fx: [] }, "老预设照样整套替换");
console.log("预设规则通过");
