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
