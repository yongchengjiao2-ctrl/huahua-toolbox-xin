import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

// Render the full studio with a synthetic project. No engine, user storage or network.
globalThis.window = { location: { href: "http://127.0.0.1/" } };
globalThis.sessionStorage = globalThis.localStorage = { getItem: () => null };
globalThis.fetch = assert.fail;
const server = await createServer({
  server: { middlewareMode: true, hmr: false }, appType: "custom",
  plugins: [{
    name: "hh55-fixture", enforce: "pre",
    load(id) {
      if (id.endsWith("/src/lib/store.ts")) return `
        export const useCut = selector => selector(globalThis.fixture);
        useCut.getState = () => globalThis.fixture;
      `;
    },
  }],
});
try {
  const { SfxStudio } = await server.ssrLoadModule("/src/editor/SfxStudio.tsx");
  const rate = { featureId: "cut.sfx.text", unit: "分钟", micros: 2000000 };
  const plan = { hash: "a", featureId: rate.featureId, name: "音效", planName: "雷声", planId: "s", rates: [rate] };
  const release = { version: "v1", revision: 1, plans: [
    plan, { ...plan, featureId: "cut.sfx.video", planName: "视频拟音" },
    { ...plan, featureId: "cut.agent", planName: "对话" },
    { ...plan, planName: "混合上传", rates: [rate, { ...rate, featureId: "cut.vision" }] },
  ] };
  const project = { id: "p", rev: 7, media: [{ durationUs: 8000000 }],
    tracks: [{ clips: [{ startUs: 1000000, durationUs: 3000000 }] }] };
  function render(overrides = {}, local = false, p = project) {
    globalThis.fixture = {
      project: p, selection: [], playheadUs: 0, history: {},
      cloud: { loggedIn: true, user: { id: "u" }, url: "http://127.0.0.1/" },
      catalog: { configOwner: "u", capabilities: [], release, ...overrides },
    };
    return renderToStaticMarkup(createElement(SfxStudio, { local, library: "本机素材" }));
  }
  const legacy = /更多工具|视频拟音|音频分轨|云端服务|根据画面一键配音|云端视觉增强|查看报价/;
  const online = render();
  assert.match(online, /音效描述.*整个项目 4 秒.*雷声.*2 积分\/分钟/s);
  assert.doesNotMatch(online, legacy);
  assert.doesNotMatch(online, /混合上传|对话/);
  assert.match(online, /搜索自配本地索引/);
  assert.match(render({}, false, { ...project, tracks: [] }), /整个项目 8 秒/);
  assert.match(render({}, false, { ...project, tracks: [], media: [] }), /0.1 至 60 秒/);
  for (const state of [{ configOwner: "other" }, { release: { ...release, plans: [] } },
    { release: { ...release, restricted: true } }, { release: { ...release, version: "" } }]) {
    assert.doesNotMatch(render(state), legacy);
    assert.doesNotMatch(render(state), /雷声|获取当前项目报价/);
  }
  for (const state of [{ configOffline: true }, { billingLocked: true }]) {
    assert.match(render(state), /暂不能报价/);
    assert.doesNotMatch(render(state), legacy);
  }
  assert.match(render({}, true), /本机素材.*分段配乐.*听音打标/s);
  assert.match(render({ release: undefined }), /根据画面一键配音/);
  console.log("HH55-B SfxStudio passed");
} finally {
  await server.close();
}
