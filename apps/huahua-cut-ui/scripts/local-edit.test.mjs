// Run with Node 24: node scripts/local-edit.test.mjs
import assert from "node:assert/strict";
import { parseLocalEdit as parse } from "../src/lib/localIntent.ts";

for (const input of [
  "帮我把这段视频按镜头切开", "把不同镜头分开", "为我智能分割镜头", "为我智能分割镜头 按照切镜头", "请帮我按照镜头变化切分视频",
  "麻烦你把选中的片段按场景变化切开", "对当前视频进行智能分割", "根据画面变化拆分一下",
  "帮忙切分镜头！", "请将视频按镜头切换分割", "智能镜头分割", "智能分割，按切镜头",
]) assert.equal(parse(input)?.kind, "scenes", input);
for (const [input, expected, at, span] of [
  ["给我加个花花工具箱的字幕", "花花工具箱"],
  ["加一行字幕：花花工具箱", "花花工具箱"],
  ["为我增加一个花花工具箱字幕", "花花工具箱"],
  ["给我加一条夏日的风的字幕", "夏日的风"],
  ["请插入字幕：“不要切开镜头！”", "不要切开镜头！"],
  ["在第2.25秒添加字幕「晴天」，持续1.5秒", "晴天", 2250000, 1500000],
  ["帮我从第十秒开始加字幕：第二章，显示两秒", "第二章", 10000000, 2000000],
  ["在00:02.5加上一个“Hello, World!”字幕", "Hello, World!", 2500000],
  ["从第一秒到第3秒添加字幕：初夏", "初夏", 1000000, 2000000],
  ["在片头加一句字幕：春暖花开", "春暖花开", 0],
  ["在播放头位置插入字幕：出发", "出发"],
]) {
  const parsed = parse(input);
  assert.deepEqual([parsed?.kind,parsed?.text,parsed?.atUs,parsed?.durationUs],["caption",expected,at,span],input);
}
for (const input of [
  "不要分割镜头", "先别智能分割", "请勿加字幕：你好", "不用帮我切镜头", "为我智能分割镜头吗？",
  "智能分割镜头然后加字幕", "添加字幕你好并切开镜头", "增加字幕并删除原声", "增加字幕你好，再添加配音",
  "加字幕你好并静音", "给我添加字幕你好并导出视频", "在第3秒到第2秒加字幕你好",
  "将字幕改成花开", "把第四段删掉", "如何切镜头", "将视频等分成三段", "把视频在第3秒切开",
  "智能分割镜头，按每两秒切", "插入英文字幕", "添加字幕在右上角", "加字幕：你好，持续三分钟",
  "请插入字幕并自动识别语音", "加字幕「一」再加字幕「二」", "添加字幕你好，再把声音调低",
]) {
  const parsed=parse(input);
  assert.ok(!parsed || parsed.reason,input);
}
assert.ok(parse("增加一个字幕")?.reason);
assert.ok(parse("增加字幕：天气，持续0秒")?.reason);
console.log("Local intent and time checks passed");
