import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const server = await createServer({ server: { middlewareMode: true, hmr: false }, appType: "custom" });
try {
  const { PublishedPlans } = await server.ssrLoadModule("/src/editor/PublishedPlans.tsx");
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
  console.log("HH-25 display checks passed");
} finally {
  await server.close();
}
