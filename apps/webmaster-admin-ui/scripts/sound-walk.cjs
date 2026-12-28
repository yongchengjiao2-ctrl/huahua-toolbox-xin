/* 声音设计后台走查。先跑 sound-dev.mjs（端口 5191 有数据、5192 加 --empty），再：
 *   ADMIN_USER=… ADMIN_PASSWORD=… node scripts/sound-walk.cjs <截图目录> */
const { chromium } = require("playwright");
const out = process.argv[2];
const A = "http://127.0.0.1:5191", E = "http://127.0.0.1:5192";
const API = "/api/v1/cut/admin/sound";
const SECRET = "SECRET-walk-123456";
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
(async () => {
  const b = await chromium.launch();
  const token = (await (await fetch(A + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD }) })).json()).token;
  const errors = [];
  const open = async (site, w, h, theme, hash = "#/sound") => {
    const c = await b.newContext({ viewport: { width: w, height: h }, reducedMotion: "reduce" });
    await c.addInitScript(([t, th]) => (localStorage.setItem("hh-webmaster-admin-token", t), localStorage.setItem("hh-admin-theme", th)), [token, theme]);
    const p = await c.newPage();
    p.on("pageerror", (e) => errors.push(String(e)));
    p.on("console", (m) => m.type() === "error" && !/Failed to load resource/.test(m.text()) && errors.push(m.text()));
    await p.goto(site + "/admin/next/" + hash);
    await p.waitForSelector(".adm-head h1");
    await p.waitForLoadState("networkidle");
    return p;
  };
  const shot = async (p, n) => {
    const over = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth + Math.max(0, (document.querySelector(".adm-main")?.scrollWidth || 0) - (document.querySelector(".adm-main")?.clientWidth || 0)));
    ok(over <= 0, `${n} 没有横向溢出`);
    await p.screenshot({ path: `${out}/${n}.png` });
  };
  // 各尺寸和外观并行截图
  await Promise.all([
    open(A, 1600, 1000, "dark").then((p) => shot(p, "1600-深色")),
    open(A, 1600, 1000, "light").then((p) => shot(p, "1600-浅色")),
    open(A, 1280, 720, "dark").then((p) => shot(p, "1280-深色")),
    open(A, 1280, 720, "light").then((p) => shot(p, "1280-浅色")),
    open(A, 1600, 1000, "dark", "#/sound/orders").then((p) => shot(p, "订单-1600-深色")),
    open(A, 390, 844, "dark", "#/sound/orders").then((p) => shot(p, "订单-390")),
    open(E, 1600, 1000, "dark").then((p) => shot(p, "没配置-1600-深色")),
    ...["dark", "light"].map((t) => open(A, 390, 844, t).then(async (p) => {
      await shot(p, "390-" + t);
      await p.setViewportSize({ width: 390, height: 2700 });
      await shot(p, "390-整页-" + t);
    })),
    ...["launch", "report", "ledger", "runtime"].map((x) => open(A, 1600, 1000, "dark", "#/" + x).then(async (p) => {
      await p.waitForTimeout(1500);
      const el = p.locator(x === "launch" ? ".adm-launch__item:last-child" : x === "runtime" ? ".u6-callout" : ".snd-usage").first();
      await el.scrollIntoViewIfNeeded();
      ok(await el.isVisible(), x + " 页有声音设计");
      await shot(p, "关联-" + x);
    })),
  ]);

  const p = await open(A, 1600, 1000, "dark");
  const total = () => p.locator(".snd-total").innerText();
  ok((await total()).startsWith("20.92"), "9.96 秒全选 = 20.92 积分：" + (await total()));
  ok((await p.locator(".snd-preview").innerText()).includes("1.29 元"), "接口成本 1.29 元");
  await p.locator(".snd-kinds button", { hasText: "音乐" }).click();
  ok((await total()).startsWith("16.93"), "取消音乐后 16.93：" + (await total()));
  await p.getByLabel("秒数", { exact: true }).fill("3");
  ok((await p.locator(".snd-preview").innerText()).includes("4–60"), "3 秒提示范围");
  await p.getByLabel("秒数", { exact: true }).fill("10");
  // 单价：空、0、七位小数
  const rate = (id) => p.locator("#snd-rate-" + id);
  const row = (id) => p.locator("tr", { has: rate(id) });
  await rate("fx").fill("");
  ok((await row("fx").innerText()).includes("没填价格，不开放") && (await p.locator("#snd-open-fx").isDisabled()), "空价格不开放");
  await rate("foley").fill("0");
  ok((await row("foley").innerText()).includes("免费"), "0 提示免费");
  await rate("music").fill("0.1234567");
  ok(await p.locator(".snd-save").isDisabled(), "7 位小数不能保存");
  await rate("music").fill("0.123456");
  ok((await row("music").innerText()).includes("1.23456"), "6 位小数的 10 秒价");
  ok(await p.locator(".snd-bar").isVisible(), "出现未保存提示");
  await shot(p, "未保存");
  // 切页再回来修改还在
  await p.evaluate(() => (location.hash = "#/users"));
  await p.waitForTimeout(400);
  await p.evaluate(() => (location.hash = "#/sound"));
  await p.waitForSelector(".snd-bar");
  ok((await rate("music").inputValue()) === "0.123456", "切页回来修改还在");
  await p.locator(".snd-bar").getByText("放弃修改").click();
  ok((await rate("music").inputValue()) === "0.4" && !(await p.locator(".snd-bar").count()), "放弃后还原");
  // 冲突
  await rate("base").fill("0.6");
  await p.evaluate((u) => fetch(u, { method: "POST" }), API + "/_bump");
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-alert.is-danger");
  ok((await rate("base").inputValue()) === "0.6" && (await p.locator(".snd-save").isDisabled()), "别人改过：不覆盖，要求刷新");
  await shot(p, "别人改过");
  await p.locator(".snd-alert.is-danger button").click();
  await p.waitForSelector(".snd-alert.is-danger", { state: "detached" });
  ok((await rate("base").inputValue()) === "0.5", "刷新后是最新的");
  // 检测
  for (const n of [0, 1]) await p.locator(".snd-top .hh-card").nth(n).getByRole("button", { name: "检测", exact: true }).click();
  await p.waitForFunction(() => document.querySelectorAll(".snd-top [role=status]").length === 2);
  const top = await p.locator(".snd-top").innerText();
  ok(top.includes("没查：是否开通了模型") && !top.includes("检测通过") && top.includes("可用"), "检测写清查了什么、没查什么");
  // 密钥：只写不读，别的修改不丢
  await rate("base").fill("0.7");
  await p.locator("#snd-key").click();
  ok((await p.getByLabel("API 密钥").inputValue()) === "", "密钥框是空的");
  await p.getByLabel("API 密钥").fill(SECRET);
  await shot(p, "密钥");
  const [req, resp] = await Promise.all([p.waitForRequest((r) => r.method() === "PUT"), p.waitForResponse((r) => r.request().method() === "PUT"), p.getByRole("button", { name: "保存", exact: true }).click()]);
  await p.waitForSelector("#snd-form", { state: "detached" });
  const sent = req.postDataJSON();
  ok(sent.apiKey === SECRET && sent.baseMicros === 500000 && !("accessKey" in sent.storage), "只发新密钥，没带上没保存的单价");
  ok((await rate("base").inputValue()) === "0.7", "没保存的单价还在");
  const leak = await p.evaluate(() => document.documentElement.outerHTML + JSON.stringify(localStorage) + JSON.stringify(sessionStorage) + location.href);
  ok(!leak.includes(SECRET) && !(await resp.text()).includes(SECRET), "页面和浏览器存储里没有密钥");
  ok((await p.locator(".snd-top .hh-card").first().innerText()).includes("还没检测"), "换密钥后旧的检测结果作废");
  await p.locator("#snd-storage").click();
  await shot(p, "存储");
  await p.getByRole("button", { name: "取消" }).click();
  await p.locator("#snd-testers").click();
  await p.waitForSelector(".snd-user");
  await shot(p, "测试账号");
  await p.keyboard.press("Escape");
  // 正式运营二次确认
  await p.locator(".snd-mode").getByText("正式运营").click();
  await p.locator(".snd-save").click();
  const yes = p.getByRole("button", { name: "正式开放" });
  ok(await yes.isDisabled(), "没勾选不能正式开放");
  await shot(p, "正式运营确认");
  await p.locator(".u6-confirm__consent .hh-check-row").click();
  const [live] = await Promise.all([p.waitForRequest((r) => r.method() === "PUT"), yes.click()]);
  ok(live.postDataJSON().confirmLive === true && live.postDataJSON().mode === "live" && live.postDataJSON().baseMicros === 700000, "带 confirmLive 保存");
  // 订单
  await p.getByText("全部订单").click();
  await p.waitForSelector(".snd-orders tbody .is-clickable");
  const count = () => p.locator(".snd-orders tbody .is-clickable").count();
  ok((await count()) === 20, "第一页 20 单");
  for (const n of [20, 7]) {
    await p.getByText("下一页").click();
    await p.waitForTimeout(300);
    ok((await count()) === n, `下一页 ${n} 单`);
  }
  ok(await p.getByRole("button", { name: "下一页" }).isDisabled(), "到底不能再翻");
  for (let i = 0; i < 2; i++) await p.getByRole("button", { name: "上一页" }).click();
  await p.locator(".snd-orders tbody .is-clickable").first().click();
  const first = await p.locator(".hh-drawer").innerText();
  ok(/人声\s*没有声音，未收费/.test(first) && first.includes("成功") && !first.includes("失败") && first.includes("16.932"), "全静音的类写「没有声音，未收费」，整单仍算成功");
  await shot(p, "有空类的明细");
  await p.keyboard.press("Escape");
  await p.locator(".snd-orders .hh-seg").getByText("待核对").click();
  await p.waitForTimeout(300);
  ok((await count()) === 3 && p.url().endsWith("/review"), "筛待核对");
  await p.locator(".snd-orders tbody .is-clickable").first().click();
  await p.waitForTimeout(200);
  await shot(p, "订单明细");
  await p.keyboard.press("Escape");
  // 搜索
  await p.keyboard.press("Control+k");
  await p.keyboard.type("sysj");
  await p.waitForTimeout(500);
  ok((await p.locator("[role=dialog]").innerText()).includes("声音设计"), "sysj 能搜到");
  await shot(p, "搜索");
  // 没配置：点缺的条件跳过去
  const q = await open(E, 1280, 720, "dark");
  await q.locator(".snd-needs button", { hasText: "填基础价" }).click();
  ok((await q.evaluate(() => document.activeElement?.id)) === "snd-rate-base", "点「填基础价」跳到输入框");
  await q.locator(".snd-mode").getByText("管理员测试").click();
  ok((await q.locator(".snd-needs").innerText()).includes("选测试账号") && (await q.locator(".snd-save").isDisabled()), "缺条件不能切到测试");
  await shot(q, "没配置-1280");
  // 服务器没开积分扣费
  await q.evaluate((u) => fetch(u, { method: "POST" }), API + "/_billing");
  await q.locator(".snd-bar").getByText("放弃修改").click();
  await q.reload();
  await q.waitForSelector(".snd-alert.is-danger");
  const free = await q.locator(".snd-alert.is-danger").innerText();
  ok(free.includes("用户用了不会扣积分，接口费用由您承担") && free.includes("HUAHUA_ENABLE_POINTS_BILLING=true") && (await q.locator(".snd-alert").count()) === 2, "没开扣费：醒目说明，不重复提醒");
  ok(await q.locator(".snd-mode [role=radio]", { hasText: "正式运营" }).isDisabled(), "没开扣费不能切正式运营");
  await q.locator(".snd-mode").getByText("管理员测试").click();
  ok((await q.locator(".snd-testers").innerText()).includes("现在不会扣积分"), "管理员测试写明不会扣积分");
  await shot(q, "没开扣费-1280");
  await q.setViewportSize({ width: 390, height: 844 });
  await shot(q, "没开扣费-390");
  ok(!errors.length, "没有页面报错 " + errors.slice(0, 3).join(" | "));
  await b.close();
  console.log(bad ? `${bad} 项没过` : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
