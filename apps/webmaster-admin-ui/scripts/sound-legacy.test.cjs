/* 旧版后台（/admin/?legacy=1）功能列表里「声音设计」「拆分声音」两行，和服务端写接口的测试。接真 core-engine（server 模式，全新数据目录）：
 *   SITE=… ADMIN_USER=… ADMIN_PASSWORD=… [OLD_APP=改之前的 app.js] node scripts/sound-legacy.test.cjs <截图目录>
 * 岗位用拦截身份接口模拟。 */
const { chromium } = require("playwright");
const { readFileSync } = require("node:fs");
const out = process.argv[2], { SITE, OLD_APP } = process.env;
const IDS = ["cut.sound.design", "cut.sound.split"];
const NOTE = "在新版后台的声音设计页管理";
const WRONG = /待核验|未发布|未设置|不适用|草稿 v|初始配置|编辑|定价/;
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
(async () => {
  const token = (await (await fetch(SITE + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD }) })).json()).token;
  const b = await chromium.launch();
  const errors = [];
  const open = async ({ role = "super", hash = "models", w = 1600, h = 1000, old, query = "" } = {}) => {
    const c = await b.newContext({ viewport: { width: w, height: h } });
    await c.addInitScript((t) => localStorage.setItem("hh-webmaster-admin-token", t), token);
    const p = await c.newPage();
    p.setDefaultTimeout(8000);
    p.on("pageerror", (e) => errors.push(String(e)));
    if (role !== "super") {
      await p.route("**/api/v1/auth/me", async (r) => {
        const d = await (await r.fetch()).json();
        d.user.role = "user";
        await r.fulfill({ json: d });
      });
      await p.route("**/api/v1/webmaster/access", (r) => r.fulfill({ json: { role, cutReadOnly: true } }));
    }
    if (old) await p.route("**/admin/app.js*", (r) => r.fulfill({ contentType: "text/javascript", body: readFileSync(old, "utf8") }));
    await p.goto(SITE + "/admin/?legacy=1" + query + (query ? "" : "#" + hash));
    await p.locator("#featureRows tr[data-feature-id]").first().waitFor();
    await p.locator("#featureKind").selectOption("");
    await p.waitForLoadState("networkidle");
    await p.waitForTimeout(400);
    return p;
  };
  const views = [["super", "models"], ["super", "applications"], ["ai", "models"], ["finance", "features"], ["release", "applications"]];
  await Promise.all(
    views.map(async ([role, hash]) => {
      const p = await open({ role, hash });
      for (const id of IDS) {
        const tr = p.locator(`#featureRows tr[data-feature-id="${id}"]`);
        const t = await tr.evaluate((e) => e.textContent);
        ok(t.includes(NOTE) && !WRONG.test(t) && (await tr.locator("button,select").count()) === 0, `${role} / ${hash} ${id}：写明在哪管理，没有误导文字和入口`);
        await tr.locator("td").last().click();
      }
      ok(!(await p.locator("#featureDialog").evaluate((d) => d.open)), `${role} / ${hash} 点了不会打开编辑器`);
      if (OLD_APP) {
        const read = (x) => x.locator("#featureRows tr").evaluateAll((els) => els.map((e) => [e.dataset.featureId, e.outerHTML]));
        const q = await open({ role, hash, old: OLD_APP });
        const rest = (l) => l.filter(([id]) => !IDS.includes(id));
        const [a, z] = [await read(q), await read(p)];
        ok(a.length === z.length && rest(z).length === z.length - 2 && JSON.stringify(rest(a)) === JSON.stringify(rest(z)), `${role} / ${hash} 其他 ${rest(z).length} 行和改之前一样`);
        await q.context().close();
      }
      await p.context().close();
    }),
  );
  // 带功能编号的旧地址
  const d = await open({ query: "&tab=features&featureId=cut.sound.design&routeId=" });
  ok(!(await d.locator("#featureDialog").evaluate((x) => x.open)), "旧的编辑地址不会打开编辑器");
  await d.locator("#featureRows [data-edit-feature]").first().click();
  ok(await d.locator("#featureDialog").evaluate((x) => x.open), "其他功能照常打开编辑器");
  // 两种窗口截图（旧版只有一种外观）
  for (const [w, h] of [[1600, 1000], [1280, 720]]) {
    const p = await open({ w, h });
    await p.locator("#featureSearch").fill("声音");
    await p.locator(`#featureRows tr[data-feature-id="${IDS[1]}"]`).scrollIntoViewIfNeeded();
    await p.screenshot({ path: `${out}/旧版-${w}.png` });
  }
  await b.close();

  // 服务端：不能通过功能编辑接口写价格、换模型或发布
  const call = async (method, u, body) => {
    const r = await fetch(SITE + u, { method, headers: { Authorization: "Bearer " + token, "Content-Type": "application/json", "X-Admin-Reason": "maintenance" }, body: body && JSON.stringify(body) });
    return { s: r.status, t: (await r.text()).trim().slice(0, 160) };
  };
  const conf = async () => JSON.stringify(await (await fetch(SITE + "/api/v1/cut/admin/sound/config", { headers: { Authorization: "Bearer " + token } })).json());
  const before = await conf();
  // 对照：同样的请求写给普通 AI 功能能成功，说明下面被拒不是因为请求写错
  const base = { appId: "cut", revision: 0, unit: "次", baseMicros: 1000000, serviceMicros: {}, schemeMicros: {}, memberMicros: {} };
  const same = await call("PUT", "/api/v1/webmaster/feature-prices", { ...base, featureId: "cut.title" });
  ok(same.s === 200, `对照：cut.title 写价格成功 ${same.s} ${same.t}`);
  for (const featureId of IDS) {
    const id = { appId: "cut", featureId };
    const price = { ...base, featureId };
    for (const [what, m, u, body] of [
      ["写价格", "PUT", "/api/v1/webmaster/feature-prices", price],
      ["写零价", "PUT", "/api/v1/webmaster/feature-prices", { ...price, baseMicros: 0 }],
      ["功能草稿里夹带价格", "PUT", "/api/v1/webmaster/features", { ...id, name: "x", sort: 1, revision: 0, hidden: false, baseMicros: 1 }],
      ["发布预览", "POST", "/api/v1/webmaster/config-release", { action: "preview", featureId, revision: 0, seq: 0, plans: [], tester: "x" }],
      ["编译草稿", "POST", "/api/v1/webmaster/config-drafts/compile", { ...id, planId: "x", client: { schema: 1, version: "1", features: [featureId] } }],
      ["保存步骤和模型", "PUT", "/api/v1/cut/admin/workflows", { featureId, planId: "x", revision: 0, steps: [] }],
      ["保存方案", "PUT", "/api/v1/cut/admin/edit-skills", { skill: { id: "x", name: "x", featureId } }],
    ]) {
      const r = await call(m, u, body);
      ok(r.s >= 400 && r.s < 500, `${featureId} ${what}：${r.s} ${r.t}`);
    }
    const g = await call("GET", `/api/v1/webmaster/feature-prices?appId=cut&featureId=${featureId}`);
    ok(/"revision":0/.test(g.t) || g.s >= 400, `${featureId} 价格草稿没有产生：${g.s} ${g.t}`);
    const e = await call("PUT", "/api/v1/webmaster/features", { ...id, name: "改名试验", sort: 5, revision: 0, hidden: true });
    console.log(`  （记录）${featureId} 改名、停用草稿：${e.s} ${e.t}`);
  }
  ok((await conf()) === before, "声音设计自己的配置没有变");
  ok(!errors.length, "没有页面报错 " + errors.join());
  console.log(bad ? bad + " 项没过" : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
