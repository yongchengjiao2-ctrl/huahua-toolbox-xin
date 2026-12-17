import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: "custom" });
try {
  const { PublishedPlans, ProgressLine } = await server.ssrLoadModule("/src/editor/PublishedPlans.tsx");
  const render = (catalog) => renderToStaticMarkup(createElement(PublishedPlans, { catalog }));
  const title = { hash: "a", featureId: "cut.title", name: "标题", planId: "talk", planName: "口播", rates: [{ micros: 1500000, unit: "次" }] };
  const vision = { ...title, hash: "b", featureId: "cut.vision", name: "画面" };
  assert.equal(render({}), "");
  const before = render({ release: { revision: 1, plans: [vision, title] } });
  assert.match(before, /画面.*标题.*1\.5 积分/);
  const next = { ...title, name: "新标题", planName: "快剪", rates: [{ micros: 1200000, unit: "次" }] };
  const after = render({ configOffline: true, release: { revision: 2, plans: [next, vision] } });
  assert.match(after, /离线缓存.*新标题.*快剪.*1\.2 积分.*画面/);
  assert.doesNotMatch(render({ release: { revision: 3, plans: [vision] } }), /标题/);
  assert.match(render({ release: { restricted: true, plans: [] } }), /暂不可用/);
  const initial = (catalog) => renderToStaticMarkup(createElement(PublishedPlans, {
    project: { id: "mock", rev: 1 }, catalog: { release: { revision: 1, plans: [title] }, ...catalog },
    api: { taskQuote: assert.fail, taskConfirm: assert.fail },
  }));
  assert.match(initial({}), /获取当前项目报价/);
  assert.doesNotMatch(initial({}), /确认冻结/);
  for (const flags of [{ billingLocked: true }, { configOffline: true }]) {
    assert.doesNotMatch(initial(flags), /获取当前项目报价|确认冻结/);
  }
  const line = (event) => renderToStaticMarkup(createElement(ProgressLine, { event: { elapsedMs: 1100, retries: 0, ...event } }));
  assert.doesNotMatch(line({phase: "queued"}), /%|已完成|NaN/);
  assert.match(line({phase: "step_started", step: "cut.asr", done: 1, total: 3}), /步骤执行中.*cut.asr.*1.*3/);
  assert.match(line({phase: "retry", retries: 1, error: "上游拒绝"}), /正在重试.*1 次.*上游拒绝/);
  assert.match(line({phase:"released",state:"interrupted",bill:{at:1,chargedMicros:0,releasedMicros:1500000,ledgerId:"trace-1"}}), /已解冻.*服务中断.*实扣 0.*解冻 1.5.*trace-1/);
  console.log("HH-25/26/28/29 display checks passed");
} finally {
  await server.close();
}
