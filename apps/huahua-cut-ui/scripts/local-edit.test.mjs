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

// Audio additions must never fall through to paid chat, including invalid requests.
for (const [command, kind, count, query, libraryOnly] of [
  ["为我增加一个背景音乐", "music", 1],
  ["为我增加 5 条音效 从本地音效库中", "sfx", 5, undefined, true],
  ["按画面加5个音效，从本地音效库选", "sfx", 5, undefined, true],
  ["加五条音效，从个人库里找", "sfx", 5, undefined, true],
  ["在片头加一段轻快一些的背景音乐", "music", 1, "轻快"],
  ["从本地选5个音效", "sfx", 5, undefined, true],
  ["从库找配乐", "music", 1, undefined, true],
  ["帮我从个人库中找一首轻快的背景音乐", "music", 1, "轻快", true],
  ["帮我在视频中加一段轻松的 BGM", "music", 1, "轻松"],
  ["从音乐库挑两首钢琴曲", "music", 2, "钢琴", true],
  ["按画面选音效", "sfx", 1],
  ["请根据画面变化自动配五条音效", "sfx", 5],
  ["从我的本地音效库里，帮我找5条脚步音效", "sfx", 5, "脚步", true],
  ["在本机库中挑选２条雨声音效", "sfx", 2, "雨声", true],
  ["从音效库中选二十个转场音效", "sfx", 20, "转场", true],
  ["在前3秒加两条雨声音效", "sfx", 2, "雨声"],
  ["来3条不同的音效", "sfx", 3],
  ["插入十一条掌声", "sfx", 11, "掌声"],
  ["选一条音效，类别是脚步", "sfx", 1, "脚步"],
]) {
  const p = parse(command);
  assert.deepEqual([p?.kind,p?.count,p?.query,p?.libraryOnly,p?.reason], [kind,count,query,libraryOnly,undefined],command);
}
for (const [command, at, span] of [
  ["从第1.5秒到第3秒添加3条音效",1500000,1500000],
  ["从00:02到00:03.5添加音乐",2000000,1500000],
  ["在第二秒插入一条风声音效，持续一秒",2000000,1000000],
  ["在前3秒插入两条掌声",0,3000000],
  ["给我加1-3秒背景音乐",1000000,2000000],
]) {
  const p = parse(command);
  assert.deepEqual([p?.atUs,p?.durationUs,p?.reason],[at,span,undefined],command);
}
assert.equal(parse("从播放头开始加个音效")?.atPlayhead,true);
assert.equal(parse("给选中的视频添加背景音乐")?.scope,"selected");
assert.equal(parse("在最后2秒加一个音效")?.fromEnd,true);
assert.equal(parse("加字幕「不要加音乐和音效」")?.text,"不要加音乐和音效");
for (const input of [
  "请不要增加背景音乐", "不要从库找配乐", "先别加音效", "能加音效吗？", "为我加音乐和字幕",
  "加配乐再加音效", "加音乐，删除原声", "给我加一条音效并把视频剪短", "把音效静音然后加音乐",
  "加两条音效或三条音效", "插入一些音效", "从个人库中添加几首音乐", "请添加0个音效",
  "添加21个音效", "添加负三条音效", "加1.5条音效", "插入五十条音效", "加一个音效和一个音乐",
  "在第3秒到第2秒插入音乐", "从播放头和选中片段添加音效", "从0秒到3秒加音效持续8秒",
  "加音乐，从音效库中", "使用云端生成背景音乐", "下载背景音乐", "从网上加背景音乐",
  "从个人库中添加音效../test.wav", "添加音乐 https://example.invalid/a", "播放文件夹里的音乐",
  String.raw`从\\fixture\share中添加背景音乐`,
]) {
  assert.ok(parse(input)?.reason,input);
}
console.log("Audio intent, library scope and rejection checks passed");
