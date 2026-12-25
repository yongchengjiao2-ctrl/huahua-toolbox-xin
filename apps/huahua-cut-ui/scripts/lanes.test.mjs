// 时间线分类色：正常和三种色弱视觉下两两分得开，在片段底色上看得清；分类规则。node apps/huahua-cut-ui/scripts/lanes.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { LANES, LANE_PATHS, laneOf, laneOfTrack } from "../src/editor/lanes.ts";
const css = readFileSync(new URL("../../../packages/huahua-ui/src/tokens.css", import.meta.url), "utf8");
const themes = { 深色: css.split("\n.hh-dark {")[1].split("\n.hh-light {")[0], 浅色: css.split("\n.hh-light {")[1] };
const lin = (v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
const rgb = (h) => [1, 3, 5].map((i) => lin(parseInt(h.slice(i, i + 2), 16) / 255));
const oklab = ([r, g, b]) => {
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b), m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b), s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
};
// Machado 2009，程度 1.0
const EYES = {
  正常: [1, 0, 0, 0, 1, 0, 0, 0, 1], 红色弱: [0.152286, 1.052583, -0.204868, 0.114503, 0.786281, 0.099216, -0.003882, -0.048116, 1.051998],
  绿色弱: [0.367322, 0.860646, -0.227968, 0.280085, 0.672501, 0.047413, -0.01182, 0.04294, 0.968881], 蓝色弱: [1.255528, -0.076749, -0.178779, -0.078411, 0.930809, 0.147602, 0.004733, 0.691367, 0.3039],
};
const see = (m, c) => [0, 3, 6].map((i) => Math.min(1, Math.max(0, m[i] * c[0] + m[i + 1] * c[1] + m[i + 2] * c[2])));
const lum = (c) => 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2], contrast = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
for (const [theme, block] of Object.entries(themes)) {
  const v = (n) => { const m = new RegExp(`--${n}: (#[0-9a-f]{6});`).exec(block); assert(m, `${theme} 缺 ${n}`); return rgb(m[1]); };
  const colors = LANES.map((l) => v("hh-lane-" + l)), base = v("hh-clip-audio");
  for (const [eye, m] of Object.entries(EYES)) {
    const seen = colors.map((c) => oklab(see(m, c)));
    let least = 9, pair = "";
    seen.forEach((a, i) => seen.slice(0, i).forEach((b, j) => { const d = Math.hypot(...a.map((x, k) => x - b[k])); if (d < least) { least = d; pair = LANES[i] + "/" + LANES[j]; } }));
    console.log(theme, eye, "最接近的一对", pair, least.toFixed(3));
    assert(least >= 0.075, `${theme} ${eye}：${pair} 太像`);
  }
  LANES.forEach((l, i) => assert(contrast(colors[i], base) >= 3, `${theme} ${l} 在底色上对比度 ${contrast(colors[i], base).toFixed(2)}`));
}
assert.equal(new Set(Object.values(LANE_PATHS)).size, LANES.length, "图标不能重复");

const clip = (o) => ({ kind: "audio", ...o }), track = (o) => ({ kind: "audio", name: "音频", ...o });
assert.equal(laneOf(clip({}), track({ audioRole: "music" })), "music");
assert.equal(laneOf(clip({}), track({ audioRole: "dialogue", name: "视频原声" })), "voice");
assert.equal(laneOf(clip({ sfxMeta: {} }), track({ audioRole: "music" })), "sfx");
assert.equal(laneOf(clip({}), track({}), { kind: "video", name: "片头音乐.mp4" }), "voice", "从视频里来的是原声，不看名字");
assert.equal(laneOf(clip({ name: "背景音乐.mp3" }), track({})), "music");
assert.equal(laneOf(clip({ name: "采访.wav" }), track({})), "voice");
assert.equal(laneOf({ kind: "text" }, { kind: "sticker", name: "贴纸" }), "sticker");
assert.equal(laneOfTrack({ kind: "text", name: "音乐字幕" }), "caption");
assert.equal(laneOfTrack(track({ clips: [clip({ name: "音效 1" }), clip({ name: "音效 2" }), clip({ name: "x" })] })), "sfx");
console.log("分类色与分类规则通过");
