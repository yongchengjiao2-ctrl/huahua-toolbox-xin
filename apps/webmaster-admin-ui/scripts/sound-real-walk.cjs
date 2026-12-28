/* 接真后台（SD-02 的 core-engine）的页面走查，要用全新的数据目录：
 *   SITE=http://127.0.0.1:18662 ADMIN_USER=… ADMIN_PASSWORD=… node scripts/sound-real-walk.cjs <截图目录>
 * 密钥是走查用的假值，不会连供应商。 */
const { chromium } = require("playwright");
const out = process.argv[2], SITE = process.env.SITE;
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
(async () => {
  const post = (u, b, t) => fetch(SITE + u, { method: "POST", headers: { "Content-Type": "application/json", ...(t ? { Authorization: "Bearer " + t } : {}) }, body: JSON.stringify(b) });
  const token = (await (await post("/api/v1/auth/login", { username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD })).json()).token;
  const get = (u) => fetch(SITE + u, { headers: { Authorization: "Bearer " + token } });
  const conf = async () => (await get("/api/v1/cut/admin/sound/config")).json();
  const b = await chromium.launch();
  const c = await b.newContext({ viewport: { width: 1600, height: 1000 }, reducedMotion: "reduce" });
  await c.addInitScript((t) => localStorage.setItem("hh-webmaster-admin-token", t), token);
  const p = await c.newPage();
  p.setDefaultTimeout(8000);
  const errors = [];
  p.on("pageerror", (e) => errors.push(String(e)));
  await p.goto(SITE + "/admin/next/#/sound");
  await p.waitForSelector(".snd-main");
  const first = await conf();
  ok(first.mode === "off" && (await p.locator(".snd-mode [aria-checked=true]").innerText()) === "关闭", "默认关闭");
  await p.screenshot({ path: out + "/真后台-初始.png" });
  await p.locator("#snd-key").click();
  await p.getByLabel("API 密钥").fill("walk-key-0000000000");
  await p.getByLabel("模型编号").fill("walk-model-1");
  await p.getByRole("button", { name: "保存", exact: true }).click();
  await p.waitForSelector("#snd-form", { state: "detached" });
  await p.locator("#snd-storage").click();
  await p.getByLabel("桶名").fill("walk-bucket");
  await p.getByLabel("访问密钥 Access Key ID").fill("walk-ak-000000000000");
  await p.getByLabel("私有密钥 Secret Access Key").fill("walk-sk-000000000000");
  await p.getByRole("button", { name: "保存", exact: true }).click();
  await p.waitForSelector("#snd-form", { state: "detached" });
  const text = await (await get("/api/v1/cut/admin/sound/config")).text();
  ok(!/walk-(key|ak|sk)/.test(text) && JSON.parse(text).hasKey && JSON.parse(text).storage.hasKey, "密钥已保存，接口不返回原文");
  await p.locator(".snd-top .hh-card").first().getByRole("button", { name: "检测", exact: true }).click();
  await p.waitForSelector(".snd-top [role=status]");
  ok((await p.locator(".snd-top .hh-card").first().innerText()).includes("没查：密钥是否有效"), "检测写清没查什么");
  for (const [id, v] of [["base", "0.5"], ["fx", "0.3"], ["music", "0"], ["split", "0.000001"]]) await p.locator("#snd-rate-" + id).fill(v);
  for (const id of ["fx", "music", "split"]) await p.locator("#snd-open-" + id).click();
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-bar", { state: "detached" });
  const s = await conf();
  ok(s.baseMicros === 500000 && s.kinds.fx.open && s.kinds.music.micros === 0 && s.kinds.voice.micros === null && !s.kinds.voice.open && s.splitMicros === 1 && s.splitOpen, "单价和开关保存正确");
  // 拆分每类各自取整：0.000001 × 2.1 秒取 3 微积分，5 类 15（先乘条数会是 11）
  await p.locator(".snd-preview .hh-seg").getByText("拆分").click();
  await p.getByLabel("秒数", { exact: true }).fill("2.1");
  ok((await p.locator(".snd-total").innerText()).startsWith("0.000015"), "拆分价取整和服务端一致");
  // 没开积分扣费：说明清楚，不能选正式运营，管理员测试可以用
  ok(s.missing.some((m) => m.code === "billing"), "服务端返回 billing（要不设 HUAHUA_ENABLE_POINTS_BILLING 启动）");
  const tip = await p.locator(".snd-alert.is-danger").innerText();
  ok(tip.includes("接口费用由您承担") && tip.includes("HUAHUA_ENABLE_POINTS_BILLING=true") && (await p.locator(".snd-alert.is-danger").count()) === 1 && !(await p.locator(".snd-alert.is-warning").count()), "没开扣费：说明一次，不重复");
  ok(await p.locator(".snd-mode [role=radio]", { hasText: "正式运营" }).isDisabled(), "不能选正式运营");
  await p.screenshot({ path: out + "/真后台-没开扣费.png" });
  // 冲突
  const put = await fetch(SITE + "/api/v1/cut/admin/sound/config", { method: "PUT", headers: { "Content-Type": "application/json", Authorization: "Bearer " + token, "X-Admin-Reason": "maintenance" }, body: JSON.stringify({ version: s.version, baseMicros: 900000 }) });
  ok(put.ok, "别处先保存 " + put.status);
  await p.locator("#snd-rate-base").fill("0.1");
  await p.locator(".snd-save").click();
  const clash = p.locator(".snd-alert.is-danger", { hasText: "别人刚改过" });
  await clash.waitFor();
  ok((await conf()).baseMicros === 900000, "版本冲突没有覆盖对方");
  await clash.locator("button").click();
  await clash.waitFor({ state: "detached" });
  ok((await p.locator("#snd-rate-base").inputValue()) === "0.9", "刷新后显示对方的价格");
  // 选测试账号的搜索
  await p.locator(".snd-mode").getByText("管理员测试").click();
  await p.locator("#snd-testers").click();
  await p.getByLabel("搜索账号").fill(process.env.ADMIN_USER);
  await p.locator(".snd-user", { hasText: "@" + process.env.ADMIN_USER }).waitFor();
  ok((await p.locator(".snd-testers").innerText()).includes("现在不会扣积分"), "测试账号旁写明现在不会扣积分");
  await p.locator(".snd-user").first().locator(".hh-check-row").click();
  await p.getByRole("button", { name: /选好了/ }).click();
  await p.locator(".snd-save").click();
  await p.getByText("现在不会扣积分，费用由您承担").waitFor();
  await p.getByRole("button", { name: "开始测试" }).click();
  await p.waitForSelector(".snd-bar", { state: "detached" });
  ok((await conf()).mode === "test", "没开扣费也能切到管理员测试");
  await p.evaluate(() => (location.hash = "#/sound/orders"));
  await p.getByText("还没有订单").waitFor();
  ok((await p.locator(".snd-usage dd").first().innerText()) === "0", "订单和用量为空时正常");
  for (const [h, sel] of [["launch", ".adm-launch__item:last-child"], ["report", ".snd-usage dd"], ["ledger", ".snd-usage dd"]]) {
    await p.evaluate((x) => (location.hash = "#/" + x), h);
    await p.locator(sel).first().waitFor({ timeout: 15000 });
  }
  ok(true, "上线检查、经营报表、积分账本都读得到");
  ok((await fetch(SITE + "/api/v1/cut/admin/sound/config")).status === 401, "没登录 401");
  ok(!errors.length, "没有页面报错 " + errors.join());
  await b.close();
  console.log(bad ? bad + " 项没过" : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
