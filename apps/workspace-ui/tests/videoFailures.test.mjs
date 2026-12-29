import test from "node:test";
import assert from "node:assert/strict";
import { failActions, isLoginFail, stopsQueue } from "../src/modules/create/videoFailures.ts";

test("每种失败都给出能照做的按钮", () => {
  assert.deepEqual(failActions("login_expired"), ["login", "retry"]);
  assert.deepEqual(failActions("region"), ["proxy", "retry"]);
  assert.deepEqual(failActions("timeout"), ["retry", "proxy"]);
  assert.deepEqual(failActions("unavailable"), []);
  assert.deepEqual(failActions(""), ["retry"]);
});

test("只有登录问题会在登录后自动重试", () => {
  assert.equal(["login_required", "login_expired", "login_apply"].every(isLoginFail), true);
  assert.equal(["region", "locked", "unavailable", "timeout", "", undefined].some(isLoginFail), false);
});

test("解锁和超时不影响后面的分集", () => {
  assert.equal(["login_required", "login_expired", "region"].every(stopsQueue), true);
  assert.equal(["locked", "unavailable", "timeout", "login_apply", ""].some(stopsQueue), false);
});

test("TikTok 目录无地址时可重登，视频服务器错误可单独重试", () => {
  assert.deepEqual(failActions("drama_access"), ["login", "proxy", "retry"]);
  assert.deepEqual(failActions("drama_media"), ["retry", "proxy", "login"]);
  assert.ok(isLoginFail("drama_access") && isLoginFail("drama_media"));
  assert.equal(stopsQueue("drama_media"), false);
});
