/* 功能目录里「声音设计」「拆分声音」两行的测试。接真 core-engine（server 模式，先 npm run build）：
 *   SITE=… ADMIN_USER=… ADMIN_PASSWORD=… [OLD_NEXT=改之前的构建目录] node scripts/sound-features.test.cjs <截图目录>
 * 岗位用拦截身份接口模拟；声音设计的开关状态用拦截配置接口模拟。给了 OLD_NEXT 会逐行对比，确认其他功能没变。 */
const { chromium } = require("playwright");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const out = process.argv[2], { SITE, OLD_NEXT } = process.env;
const IDS = ["cut.sound.design", "cut.sound.split"];
const WRONG = /待核验|未发布|未设置|不适用|无需配置|初始配置|暂不支持|草稿/;
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
const kinds = (open) => Object.fromEntries(["fx", "foley", "music", "voice", "ambience"].map((k) => [k, { open, micros: 300000 }]));
const conf = (mode, o = {}) => ({ version: "1", mode, testers: [], model: "m", hasKey: true, storage: { bucket: "b", hasKey: true }, baseMicros: 500000, splitMicros: 200000, splitOpen: true, kinds: kinds(true), cost: { generateYuanPerMin: 6, splitYuanPerMin: 0.35 }, missing: [], warnings: [], ...o });
(async () => {
  const token = (await (await fetch(SITE + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD }) })).json()).token;
  const b = await chromium.launch();
  const errors = [];
  const open = async ({ w = 1600, h = 1000, theme = "dark", role = "super", sub = "models", config, old, hash } = {}) => {
    const c = await b.newContext({ viewport: { width: w, height: h }, reducedMotion: "reduce" });
    await c.addInitScript(([t, th]) => (localStorage.setItem("hh-webmaster-admin-token", t), localStorage.setItem("hh-admin-theme", th)), [token, theme]);
    const p = await c.newPage();
    p.setDefaultTimeout(8000);
    p.asked = 0;
    p.on("pageerror", (e) => errors.push(String(e)));
    p.on("request", (r) => r.url().includes("/cut/admin/sound/") && p.asked++);
    if (role !== "super") {
      await p.route("**/api/v1/auth/me", async (r) => {
        const d = await (await r.fetch()).json();
        d.user.role = "user";
        await r.fulfill({ json: d });
      });
      await p.route("**/api/v1/webmaster/access", (r) => r.fulfill({ json: { role, cutReadOnly: true } }));
    }
    if (config) await p.route("**/cut/admin/sound/config", (r) => (config === "fail" ? r.fulfill({ status: 500, json: {} }) : r.fulfill({ json: config })));
    if (old) await p.route("**/admin/next/**", (r) => {
      const f = new URL(r.request().url()).pathname.slice("/admin/next/".length) || "index.html";
      return r.fulfill({ path: path.join(old, f) });
    });
    await p.goto(SITE + "/admin/next/" + (hash || "#/features/" + sub));
    await p.waitForSelector(".adm-head h1");
    if (hash) return p;
    await p.waitForSelector(".hh-table tbody .u6-feat");
    const all = p.getByRole("radio", { name: "全部", exact: true });
    if (await all.count()) await all.first().click();
    else {
      await p.getByLabel("类别").first().click();
      await p.getByRole("option", { name: "全部类别" }).click();
    }
    await p.waitForLoadState("networkidle");
    await p.waitForTimeout(300);
    return p;
  };
  const row = (p, id) => p.locator(".hh-table tbody tr", { has: p.locator("code", { hasText: new RegExp("^" + id.replace(/\./g, "\\.") + "$") }) });
  const text = async (p, id) => (await row(p, id).evaluate((e) => e.textContent)).replace(/\s+/g, " ");

  // 站长：真实状态、跳转
  const states = [
    [conf("off"), "已关闭", "已关闭"],
    [conf("test"), "管理员测试", "管理员测试"],
    [conf("live"), "正式运营", "正式运营"],
    [conf("live", { splitOpen: false }), "正式运营", "没开放"],
    [conf("live", { kinds: kinds(false) }), "没开放", "正式运营"],
    ["fail", "在声音设计页管理", "在声音设计页管理"],
  ];
  await Promise.all(
    states.map(async ([config, ...want]) => {
      const p = await open({ config });
      for (const [i, id] of IDS.entries()) {
        const status = (await row(p, id).locator("td").nth(2).innerText()).trim();
        const t = await text(p, id);
        ok(status === want[i] && t.includes("在声音设计页定价") && !WRONG.test(t), `站长 ${id} 状态「${status}」，没有误导文字`);
      }
      await p.context().close();
    }),
  );
  const p = await open();
  for (const [what, sel] of [["价格", ["在声音设计页定价"]], ["操作", ["设置 ·"]], ["名称", ["声音设计", "拆分声音"]]])
    for (const [i, id] of IDS.entries()) {
      await row(p, id).getByRole("button", { name: sel[i] || sel[0] }).first().click();
      ok(p.url().endsWith("#/sound") && (await p.locator("#featureDialog[open]").count()) === 0, `点${what}去声音设计页：${id}`);
      await p.goBack();
      await p.waitForSelector(".hh-table tbody .u6-feat");
      await p.getByLabel("类别").first().click().catch(() => undefined);
      await p.getByRole("option", { name: "全部类别" }).click().catch(() => undefined);
      await row(p, id).waitFor();
    }
  const q = await open({ hash: "#/features/models/edit/cut.sound.design" });
  await q.waitForFunction(() => location.hash === "#/sound");
  ok((await q.locator("#featureDialog[open]").count()) === 0, "旧的编辑地址也去声音设计页，不开编辑器");

  // 没有权限的岗位：只有文字，也不请求接口
  for (const [role, sub] of [["ai", "models"], ["finance", "models"], ["release", "models"], ["release", "apps"]]) {
    const r = await open({ role, sub });
    for (const id of IDS) {
      const t = await text(r, id);
      ok(t.includes("在声音设计页定价") && !WRONG.test(t) && (await row(r, id).locator("button").count()) === 0, `${role} / ${sub} ${id} 只有文字，不能点`);
    }
    ok(r.asked === 0, `${role} / ${sub} 没有请求声音设计接口`);
    if (role === "ai") await (await row(r, IDS[0])).scrollIntoViewIfNeeded(), await r.screenshot({ path: out + "/功能目录-AI岗.png" });
    await r.context().close();
  }

  // 其他功能逐行不变
  if (OLD_NEXT)
    for (const [role, sub] of [["super", "models"], ["super", "apps"], ["ai", "models"], ["finance", "models"], ["release", "apps"]]) {
      const read = async (old) => {
        const x = await open({ role, sub, old });
        const r = await x.locator(".hh-table tbody tr:has(.u6-feat)").evaluateAll((els) => els.map((e) => e.innerHTML.replace(/_r_[a-z0-9]+_|«[^»]*»/g, "")));
        await x.context().close();
        return r;
      };
      const [a, z] = await Promise.all([read(OLD_NEXT), read()]);
      const rest = (l) => l.filter((h) => !IDS.some((id) => h.includes(`<code>${id}</code>`)));
      ok(a.length === z.length && rest(a).length === a.length - 2 && JSON.stringify(rest(a)) === JSON.stringify(rest(z)), `${role} / ${sub} 其他 ${rest(z).length} 行和改之前一样`);
    }

  // 截图：两种窗口 × 深浅色
  await Promise.all(
    [[1600, 1000], [1280, 720]].flatMap(([w, h]) => ["dark", "light"].map(async (theme) => {
      const x = await open({ w, h, theme, config: conf("test") });
      await x.getByRole("searchbox").first().fill("声音");
      await x.waitForTimeout(300);
      await row(x, IDS[0]).scrollIntoViewIfNeeded();
      ok(await x.evaluate(() => document.querySelector(".adm-main").scrollWidth <= document.querySelector(".adm-main").clientWidth), `${w} ${theme} 没有横向溢出`);
      await x.screenshot({ path: `${out}/功能目录-${w}-${theme === "dark" ? "深色" : "浅色"}.png` });
    })),
  );
  ok(!errors.length, "没有页面报错 " + errors.join());
  await b.close();
  console.log(bad ? bad + " 项没过" : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
