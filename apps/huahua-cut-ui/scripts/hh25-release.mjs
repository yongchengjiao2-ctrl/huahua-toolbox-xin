import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

// PublishedPlans imports the desktop client. Keep its module initialization offline.
globalThis.window = { location: {href:"http://127.0.0.1/"} };
for (const name of ["localStorage","sessionStorage"]) {
  Object.defineProperty(globalThis,name,{configurable:true,value:{getItem:()=>null}});
}
globalThis.fetch = assert.fail;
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
  assert.match(render({ release: { version: "v3", restricted: true, plans: [] } }), /当前账号没有云端 AI 权限/);
  const voice = (name,secondMicros) => ({ ...title, hash:name, featureId:"cut.tts", name:"配音", planId:name, planName:name,
    pricing:{ unit:"second", points:0, secondMicros, basis:"output", rounding:"exact" } });
  const voices=render({release:{revision:4,plans:[voice("音色甲",125000),voice("音色乙",375000),voice("缺价",undefined)]}});
  assert.match(voices,/音色甲.*0\.125 积分\/秒.*音色乙.*0\.375 积分\/秒.*缺价.*秒价暂不可用/);
  assert.doesNotMatch(voices,/积分\/分钟/);
  const initial = (catalog) => renderToStaticMarkup(createElement(PublishedPlans, {
    owner:"mock", project: { id: "mock", rev: 1, script:"合成剧本" }, catalog: { configOwner:"mock", release: { revision: 1, plans: [title] }, ...catalog },
    api: { taskQuote: assert.fail, taskConfirm: assert.fail },
  }));
  const detail=initial({release:{revision:5,plans:[voice("音色甲",125000)]}});
  assert.match(detail,/发送已保存剧本、素材与片段信息.*费用上限.*生成 · 0\.125 积分\/秒/);
  assert.match(initial({}), /生成 · 1\.5 积分\/次/);
  assert.doesNotMatch(detail+initial({}), /获取.*报价|确认冻结|确认报价/);
  for (const flags of [{ billingLocked: true }, { configOffline: true },{configOwner:"other"}]) {
    assert.doesNotMatch(initial(flags), /生成 ·|获取当前项目报价|确认冻结/);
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
