// 字幕位置：哪些算字幕、哪些不算偏、一次摆正。node apps/huahua-cut-ui/scripts/captions.test.mjs
import assert from "node:assert/strict";
import { captionPlace, captionsOf, centreOps, unifyOps } from "../src/lib/captions.ts";
let n = 0;
const c = (kind, x = 0, more = {}) => ({ id: `c${++n}`, kind, text: "字", transform: { x, y: -0.6, scale: 1, rotation: 0, opacity: 1 }, style: { size: 0.05, color: "#fff" }, ...more });
const t = (name, clips, more = {}) => ({ id: name, kind: "text", name, clips, ...more });
assert.equal(captionsOf(t("文本", [c("text", 0.5)])).length, 0, "花字不算");
assert.equal(captionsOf(t("字幕", [c("caption"), c("text", 0.5)])).length, 1, "字幕轨里的标题不算");
assert.equal(captionsOf(t("英文字幕", [c("text"), c("text", 0.5), c("text", 0.5, { name: "贴纸" })])).length, 2, "用文字写的字幕算，贴纸不算");
assert.equal(captionsOf({ ...t("字幕", [c("text", 0.5)]), kind: "sticker" }).length, 0);
const moved = c("caption", 0.4), moving = c("caption", 0.4, { keyframes: [{ atUs: 0, property: "x", value: 0.4 }] }), left = c("caption", 0, { text: "上\n下", style: { size: 0.05, align: "left" } });
const en = t("English", [c("caption"), moved, moving, left]), zh = t("中文", [c("caption", -0.3), c("caption", 0.001)], { locked: true }), p = { tracks: [en, zh] };
assert.deepEqual(captionPlace(p), { off: 3, locked: 1 });
const { ops, locked } = centreOps(p);
assert.deepEqual(ops.map((o) => [o.args.clipId, o.args.patch]), [[moved.id, { transform: { x: 0 } }], [left.id, { transform: { x: 0 }, style: { align: "center" } }]], "只改左右；关键帧的不动");
assert.deepEqual(locked, [zh]);
const lines = Array.from({ length: 8 }, () => c("text")); assert.equal(captionsOf(t("文本 2", lines)).length, 8, "一句接一句排在下方的，名字看不出也算");
// 统一位置
const read = (x, k) => x.transform[k], at = (kind, i, x, y, more = {}) => { const k = c(kind, x, { startUs: i * 100, durationUs: 80, ...more }); k.transform.y = y; return k; };
const both = (n, locked) => { const E = t("English", Array.from({ length: 4 }, (_, i) => at("caption", i, 0, -0.5))), Z = t("中文", Array.from({ length: n }, (_, i) => at("caption", i, 0, -0.6)), { locked }); return { E, Z, p: { tracks: [E, Z] } }; };
const xy = (u) => Object.fromEntries(u.ops.map((o) => [o.args.clipId, o.args.patch.transform]));
{ // 双语：各跟各的那句，行距不变
  const { E, Z, p } = both(4); E.clips[1].transform.y = -0.7; Z.clips[1].transform.y = -0.8;
  const u = unifyOps(p, Z.clips[1], read), got = xy(u);
  assert.equal(u.ops.length, 6); assert.deepEqual(got[E.clips[0].id], { y: -0.7 }); assert.deepEqual(got[Z.clips[0].id], { y: -0.8 }); assert.deepEqual(u.tracks.map((x) => x.count), [4, 4]);
}
{ // 单语
  const { E } = both(4); E.clips[0].transform.y = -0.9; const u = unifyOps({ tracks: [E, t("标题", [c("text", 0.5, { startUs: 0, durationUs: 80 })])] }, E.clips[0], read); assert.equal(u.ops.length, 3); assert.equal(u.tracks.length, 1);
}
{ // 部分配对：这一句没有配对的，只动本轨；有配对的，两轨都动
  const { E, Z, p } = both(2); E.clips[3].transform.y = -0.9; let u = unifyOps(p, E.clips[3], read); assert.deepEqual(u.tracks.map((x) => x.track.name), ["English"]); assert.equal(u.ops.length, 3);
  E.clips[3].transform.y = -0.5; E.clips[1].transform.y = -0.7; Z.clips[1].transform.y = -0.8; u = unifyOps(p, E.clips[1], read); assert.equal(u.ops.length, 4);
}
{ // 锁定一条：另一条照动，说明哪条没动
  const { E, Z, p } = both(4, true); E.clips[1].transform.y = -0.7; const u = unifyOps(p, E.clips[1], read); assert.equal(u.ops.length, 3); assert.deepEqual(u.locked, [Z]);
}
const main = c("caption", 0.2, { style: { size: 0.07 } }), same = c("caption", 0.2, { style: { size: 0.07 } }), one = c("caption", 0), title = c("text", 0.5);
const u = unifyOps({ tracks: [t("字幕", [main, same, one, moving, title])] }, main, read);
assert.deepEqual(u.ops.map((o) => [o.args.clipId, o.args.patch]), [[one.id, { transform: { x: 0.2 }, style: { size: 0.07 } }], [moving.id, { style: { size: 0.07 } }]]);
assert.equal(u.skipped, 1);
console.log("字幕位置规则通过");
