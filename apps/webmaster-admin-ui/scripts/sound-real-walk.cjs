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
  await p.getByLabel("访问密钥 Access Key ID").fill("walk-ak-00000000");
  await p.getByLabel("私有密钥 Secret Access Key").fill("walk-sk-00000000");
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
  // 拆分先乘条数再取整：0.000001 × 5 条 × 2.1 秒 = 10.5，取 11 微积分（逐条取整会是 15）
  await p.locator(".snd-preview .hh-seg").getByText("拆分").click();
  await p.getByLabel("秒数", { exact: true }).fill("2.1");
  ok((await p.locator(".snd-total").innerText()).startsWith("0.000011"), "拆分价取整和服务端一致");
  // 没接入生成服务时不能开放，页面要说明
  if (s.missing.some((m) => m.code === "service")) {
    await p.locator(".snd-mode").getByText("正式运营").click();
    ok((await p.locator(".snd-needs").innerText()).includes("生成服务") && (await p.locator(".snd-save").isDisabled()), "生成服务没接入：说明原因，不能切换");
    await p.screenshot({ path: out + "/真后台-配好.png" });
    await p.locator(".snd-bar").getByText("放弃修改").click();
  }
  // 冲突
  const put = await fetch(SITE + "/api/v1/cut/admin/sound/config", { method: "PUT", headers: { "Content-Type": "application/json", Authorization: "Bearer " + token, "X-Admin-Reason": "maintenance" }, body: JSON.stringify({ version: s.version, baseMicros: 900000 }) });
  ok(put.ok, "别处先保存 " + put.status);
  await p.locator("#snd-rate-base").fill("0.1");
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-alert.is-danger");
  ok((await conf()).baseMicros === 900000, "版本冲突没有覆盖对方");
  await p.locator(".snd-alert.is-danger button").click();
  await p.waitForSelector(".snd-alert.is-danger", { state: "detached" });
  ok((await p.locator("#snd-rate-base").inputValue()) === "0.9", "刷新后显示对方的价格");
  // 选测试账号的搜索
  await p.locator(".snd-mode").getByText("管理员测试").click();
  await p.locator("#snd-testers").click();
  await p.getByLabel("搜索账号").fill(process.env.ADMIN_USER);
  await p.locator(".snd-user", { hasText: "@" + process.env.ADMIN_USER }).waitFor();
  ok(true, "能搜到测试账号");
  await p.keyboard.press("Escape");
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
