import test from "node:test";
import assert from "node:assert/strict";
import { parseLinks } from "../src/modules/create/videoLinks.ts";

test("TikTok 分集链接保留完整 ID 并去重", () => {
  const link = "https://www.tiktok.com/shortdrama/episode/7709884180855460871/1";
  assert.deepEqual(parseLinks(`【${link}】\n${link.slice(8)}`), [link]);
});

test("多平台分享文案、短链、分隔符和查询参数", () => {
  assert.deepEqual(parseLinks("复制打开抖音：v.douyin.com/ABC/。\n(b23.tv/BV123)；https://youtu.be/abc,https://xhslink.com/a?xsec_token=a%2B&amp;src=share！ https://novelquickapp.com/s/xyz"), [
    "https://v.douyin.com/ABC/", "https://b23.tv/BV123", "https://youtu.be/abc",
    "https://xhslink.com/a?xsec_token=a%2B&src=share", "https://novelquickapp.com/s/xyz",
  ]);
});

test("无效片段与带用户名的地址不进入下载列表", () => {
  assert.deepEqual(parseLinks("无链接 https:// https://user@example.com/a ftp://example.com/file"), []);
});

test("红果原始分享消息和 Markdown 中的 B 站、抖音链接", () => {
  const hg = "https://novelquickapp.com/s/ebto0hejkWI/";
  const bv = "https://www.bilibili.com/video/BV1v8sm6sEF3/?trackid=web_pegasus_0.router&vd_source=example";
  const dy = "https://www.douyin.com/jingxuan?modal_id=7712689263946501416";
  assert.deepEqual(parseLinks(`漫剧《每天变强亿点，我踏平仙界第一季》 - 免费好剧，尽在红果
点击链接打开👉${hg}
复制本条消息后，打开「红果短剧App」后免费看全集~
[${bv}](${bv})
[${dy}](${dy})`), [hg, bv, dy]);
  assert.deepEqual(parseLinks("BV1v8sm6sEF3"), ["https://www.bilibili.com/video/BV1v8sm6sEF3/"]);
});
