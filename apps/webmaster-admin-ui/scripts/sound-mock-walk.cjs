/* 接 cmd/sound-mock 的页面走查：先按报告里的命令下好 4 单，再
 *   ADMIN_USER=… ADMIN_PASSWORD=… node scripts/sound-mock-walk.cjs <截图目录>
 * 站点：sound-dev.mjs 5193 http://127.0.0.1:18661 --sound=http://127.0.0.1:8799 */
const { chromium } = require("playwright");
const out = process.argv[2];
const SITE = "http://127.0.0.1:5193", MOCK = "http://127.0.0.1:8799";
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
const user = () => fetch(MOCK + "/api/v1/cut/sound/config", { headers: { Authorization: "Bearer demo" } }).then((r) => r.json());
(async () => {
  const b = await chromium.launch();
  const token = (await (await fetch(SITE + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD }) })).json()).token;
  const c = await b.newContext({ viewport: { width: 1600, height: 1000 }, reducedMotion: "reduce" });
  await c.addInitScript((t) => localStorage.setItem("hh-webmaster-admin-token", t), token);
  const p = await c.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(String(e)));
  await p.goto(SITE + "/admin/next/#/sound");
  await p.waitForSelector(".snd-recent button");
  const recent = await p.locator(".snd-recent").innerText();
  ok(/退回 11.00\s*待核对/.test(recent) && /已扣 6.00\s*没拆开/.test(recent) && /已扣 10.00\s*成功/.test(recent) && /已扣 21.00\s*成功/.test(recent), "四单的实扣、退回、状态");
  for (const n of [0, 1]) await p.locator(".snd-top .hh-card").nth(n).getByRole("button", { name: "检测", exact: true }).click();
  await p.waitForFunction(() => document.querySelectorAll(".snd-top [role=status]").length === 2);
  const top = await p.locator(".snd-top").innerText();
  ok(top.includes("没查：调用生成接口") && top.includes("部分检查通过") && top.includes("可用"), "检测结果如实显示");
  // 改价后用户侧同步；旧报价失效由服务端负责
  const before = await user();
  await p.locator("#snd-rate-music").fill("0.123456");
  await p.locator("#snd-open-voice").click();
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-bar", { state: "detached" });
  const u = await user();
  const k = Object.fromEntries(u.kinds.map((x) => [x.id, x]));
  ok(k.music.micros === 123456 && k.voice.open === false && u.version !== before.version, "保存后用户侧单价、开关和版本都变了");
  // 清空单价的类对用户关闭
  await p.locator("#snd-rate-fx").fill("");
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-bar", { state: "detached" });
  ok((await user()).kinds.find((x) => x.id === "fx").open === false, "没填价格的类对用户不开放");
  // 密钥和存储
  await p.locator("#snd-key").click();
  await p.getByLabel("API 密钥").fill("walk-key-0000000000");
  await p.getByRole("button", { name: "保存", exact: true }).click();
  await p.waitForSelector("#snd-form", { state: "detached" });
  ok(!(await (await fetch(MOCK + "/api/v1/cut/admin/sound/config")).text()).includes("walk-key"), "接口不返回密钥");
  // 切到管理员测试：没选人存不了，选了之后只有他能用
  await p.locator(".snd-mode").getByText("管理员测试").click();
  ok(await p.locator(".snd-save").isDisabled(), "没选测试账号不能保存");
  await p.locator("#snd-testers").click();
  await p.locator(".snd-user", { hasText: "@tester" }).locator(".hh-check-row").click();
  await p.getByRole("button", { name: /选好了/ }).click();
  await p.locator(".snd-save").click();
  await p.getByRole("button", { name: "开始测试" }).click();
  await p.waitForSelector(".snd-bar", { state: "detached" });
  const t = await (await fetch(MOCK + "/api/v1/cut/sound/config", { headers: { Authorization: "Bearer tester" } })).json();
  ok((await user()).open === false && t.open === true, "测试模式只有选中的账号能用");
  // 别处先保存：页面不覆盖
  const now = await (await fetch(MOCK + "/api/v1/cut/admin/sound/config")).json();
  await fetch(MOCK + "/api/v1/cut/admin/sound/config", { method: "PUT", body: JSON.stringify({ ...now, testerIds: now.testers.map((x) => x.id), baseMicros: 900000 }) });
  await p.locator("#snd-rate-base").fill("0.1");
  await p.locator(".snd-save").click();
  await p.waitForSelector(".snd-alert.is-danger");
  ok((await (await fetch(MOCK + "/api/v1/cut/admin/sound/config")).json()).baseMicros === 900000, "版本冲突没有覆盖对方");
  await p.locator(".snd-alert.is-danger button").click();
  await p.waitForSelector(".snd-alert.is-danger", { state: "detached" });
  ok((await p.locator("#snd-rate-base").inputValue()) === "0.9", "刷新后显示对方的价格");
  await p.goto(SITE + "/admin/next/#/sound/orders/review");
  await p.waitForSelector(".snd-orders tbody .is-clickable");
  ok((await p.locator(".snd-orders tbody .is-clickable").count()) === 1, "待核对 1 单");
  const usage = await p.locator(".snd-usage").innerText();
  ok(usage.includes("37.00") && usage.includes("17.00") && usage.includes("4.29 元"), "用量：实扣 37、退回 17、成本 4.29 元");
  await p.screenshot({ path: out + "/真任务库-订单.png" });
  ok(!errors.length, "没有页面报错 " + errors.join());
  await b.close();
  console.log(bad ? bad + " 项没过" : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
