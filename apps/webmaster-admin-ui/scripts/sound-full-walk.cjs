/* 完整走一遍：存配置 → 管理员测试 → 下单 → 看订单 → 正式运营 → 关闭。
 * 后台、积分、任务库、权限都是真的，只有供应商换成 soundmock（临时改 cmd/core-engine 编译，不进仓库），
 * 用全新数据目录，并设 HUAHUA_ENABLE_POINTS_BILLING=true。FAULTS 是改模拟结果的地址。
 *   SITE=… FAULTS=http://127.0.0.1:18670 VIDEO=10秒无声.mp4 AUDIO=10秒有声.wav（PCM16） ADMIN_USER=… ADMIN_PASSWORD=… node scripts/sound-full-walk.cjs <截图目录> */
const { chromium } = require("playwright");
const { createHash } = require("node:crypto");
const { readFileSync } = require("node:fs");
const out = process.argv[2], { SITE, FAULTS, VIDEO, AUDIO } = process.env;
let bad = 0;
const ok = (c, m) => (c || bad++, console.log((c ? "✓ " : "✗ ") + m));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  const token = (await (await fetch(SITE + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASSWORD }) })).json()).token;
  const auth = { Authorization: "Bearer " + token };
  const json = async (u, o = {}) => {
    const r = await fetch(SITE + u, { ...o, headers: { ...auth, ...(o.headers || {}) } });
    const d = await r.json();
    if (!r.ok) throw new Error(u + " " + r.status + " " + JSON.stringify(d));
    return d;
  };
  const cfg = () => json("/api/v1/cut/sound/config");
  const admin = "/api/v1/cut/admin/sound/";
  const video = readFileSync(VIDEO);
  const fault = async (f) => ok((await fetch(FAULTS, { method: "POST", body: JSON.stringify({ generate: "ok", split: "ok", quiet: false, ...f }) })).ok, "模拟结果 " + JSON.stringify(f));
  let n = 0;
  // action = split 时传 WAV
  const order = async (kinds, action = "design") => {
    const media = action === "split" ? readFileSync(AUDIO) : video;
    const c = await cfg();
    const q = await json("/api/v1/cut/sound/quotes", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, kinds, durationUs: 10_000_000, configVersion: c.version }) });
    const f = new FormData();
    f.append("meta", JSON.stringify({ quoteId: q.quoteId, requestId: "walk-" + ++n, prompt: "雨夜", sha256: createHash("sha256").update(media).digest("hex") }));
    f.append("media", new Blob([media]), action === "split" ? "a.wav" : "a.mp4");
    let j = await json("/api/v1/cut/sound/jobs", { method: "POST", body: f });
    for (let i = 0; i < 60 && !["ready", "partial", "failed"].includes(j.status); i++) (await sleep(200), (j = await json("/api/v1/cut/sound/jobs/" + j.jobId)));
    return { ...j, before: c.balanceMicros, after: (await cfg()).balanceMicros, payable: q.payableMicros };
  };

  const b = await chromium.launch();
  const ctx = await b.newContext({ viewport: { width: 1600, height: 1000 }, reducedMotion: "reduce" });
  await ctx.addInitScript((t) => localStorage.setItem("hh-webmaster-admin-token", t), token);
  const p = await ctx.newPage();
  p.setDefaultTimeout(8000);
  const errors = [];
  p.on("pageerror", (e) => errors.push(String(e)));
  const saved = () => p.waitForSelector(".snd-bar", { state: "detached" });
  const mode = (m) => p.locator(".snd-mode").getByText(m).click();
  await p.goto(SITE + "/admin/next/#/sound");
  await p.waitForSelector(".snd-main");
  await p.locator("#snd-key").click();
  await p.getByLabel("API 密钥").fill("walk-key-000000000000");
  await p.getByLabel("模型编号").fill("walk-model-1");
  await p.getByRole("button", { name: "保存", exact: true }).click();
  await p.waitForSelector("#snd-form", { state: "detached" });
  await p.locator("#snd-storage").click();
  await p.getByLabel("桶名").fill("walk-bucket");
  await p.getByLabel("访问密钥 Access Key ID").fill("walk-ak-000000000000");
  await p.getByLabel("私有密钥 Secret Access Key").fill("walk-sk-000000000000");
  await p.getByRole("button", { name: "保存", exact: true }).click();
  await p.waitForSelector("#snd-form", { state: "detached" });
  const ids = ["fx", "foley", "music", "voice", "ambience"];
  for (const [id, v] of [["base", "0.5"], ["fx", "0.3"], ["foley", "0.3"], ["music", "0.4"], ["voice", "0.4"], ["ambience", "0.2"], ["split", "0.2"]]) await p.locator("#snd-rate-" + id).fill(v);
  for (const id of [...ids, "split"]) await p.locator("#snd-open-" + id).click();
  ok((await cfg()).open === false, "切换前用户侧没开放");
  await mode("管理员测试");
  await p.locator("#snd-testers").click();
  await p.getByLabel("搜索账号").fill(process.env.ADMIN_USER);
  await p.locator(".snd-user", { hasText: "@" + process.env.ADMIN_USER }).locator(".hh-check-row").click();
  await p.getByRole("button", { name: /选好了/ }).click();
  await p.locator(".snd-save").click();
  await p.getByRole("button", { name: "开始测试" }).click();
  await saved();
  ok((await cfg()).open === true && (await json(admin + "config")).mode === "test", "切到管理员测试，测试账号能用");
  await p.getByLabel("秒数", { exact: true }).fill("10");
  const preview = await p.locator(".snd-total").innerText();

  // 下单：预期冻结 21、9、11、11、11、21（会员折扣另算）
  const a = await order(ids);
  ok(a.status === "ready" && preview.startsWith("21.00") && a.lines.reduce((x, l) => x + l.micros, 0) === 21e6, "五类：成功，页面预览和报价都是 21");
  const m = await order(["music"]);
  ok(m.status === "ready" && m.tracks.length === 1, "只选音乐：成功，一条");
  await fault({ split: "reject" });
  const s = await order(["fx", "foley"]);
  ok(s.status === "partial", "拆分失败：没拆开");
  await fault({ generate: "uncertain" });
  const u = await order(["fx", "foley"]);
  ok(u.status === "failed" && u.chargedMicros === 0, "结果不确定：全退");
  await fault({ quiet: true });
  const e = await order(["voice", "music"]);
  ok(e.status === "ready" && (e.empty || []).join() === "voice" && e.reservedMicros === 13e6 && e.chargedMicros === 9e6, "人声全静音：成功，不收人声");
  await fault({});
  const t = await order(["music", "ambience"], "split");
  ok(t.status === "ready" && t.lines.map((l) => l.id).join() === "music,ambience" && t.chargedMicros === 4e6, "拆分声音：按类各一行，扣 4");
  for (const j of [a, m, s, u, e, t]) ok(j.before - j.after === j.chargedMicros, `余额少 ${j.chargedMicros / 1e6}，和实扣一致（冻结 ${j.reservedMicros / 1e6}）`);

  // 页面上的订单和接口一致
  await p.evaluate(() => (location.hash = "#/sound/orders"));
  await p.waitForSelector(".snd-orders tbody .is-clickable");
  const rows = await p.locator(".snd-orders tbody tr").allInnerTexts();
  const f2 = (x) => (x / 1e6).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  [t, e, u, s, m, a].forEach((j, i) => ok(rows[i].includes(f2(j.reservedMicros)) && rows[i].includes(f2(j.chargedMicros)) && rows[i].includes(process.env.ADMIN_USER), `第 ${i + 1} 行：${rows[i].replace(/\s+/g, " ")}`));
  await p.screenshot({ path: out + "/真流程-订单.png" });
  await p.locator(".snd-orders tbody .is-clickable").nth(1).click();
  ok(/人声\s*没有声音，未收费/.test(await p.locator(".hh-drawer").innerText()), "明细写「没有声音，未收费」");
  await p.screenshot({ path: out + "/真流程-明细.png" });
  await p.keyboard.press("Escape");
  for (const [t, c] of [["待核对", 1], ["失败", 1]]) {
    await p.locator(".snd-orders .hh-seg").getByText(t).click();
    await p.waitForFunction((x) => document.querySelectorAll(".snd-orders tbody .is-clickable").length === x, c);
    ok(true, `筛「${t}」${c} 单`);
  }
  const charged = [a, m, s, u, e, t].reduce((x, j) => x + j.chargedMicros, 0);
  ok((await p.locator(".snd-usage").innerText()).includes(f2(charged)), "用量合计 " + f2(charged));
  await p.evaluate(() => (location.hash = "#/ledger"));
  await p.locator("table").first().getByText("结算", { exact: true }).first().waitFor({ timeout: 15000 });
  await p.screenshot({ path: out + "/真流程-账本.png", fullPage: false });
  const led = p.locator("table").first().locator("tbody tr").first();
  ok((await led.innerText()).includes("声音设计"), "账本行写明是声音设计");
  await led.click();
  await p.waitForSelector(".snd-orders");
  ok(p.url().endsWith("#/sound/orders"), "点账本行去声音设计订单");

  // 正式运营、关闭
  await p.evaluate(() => (location.hash = "#/sound"));
  await p.waitForSelector(".snd-main");
  await mode("正式运营");
  await p.locator(".snd-save").click();
  await p.locator(".u6-confirm__consent .hh-check-row").click();
  await p.getByRole("button", { name: "正式开放" }).click();
  await saved();
  ok((await json(admin + "config")).mode === "live", "切到正式运营");
  await mode("关闭");
  await p.locator(".snd-save").click();
  await p.getByRole("button", { name: "关闭", exact: true }).last().click();
  await saved();
  ok((await cfg()).open === false && (await json(admin + "config")).mode === "off", "关闭后用户侧不能用");
  ok(!errors.length, "没有页面报错 " + errors.join());
  await b.close();
  console.log(bad ? bad + " 项没过" : "全部通过");
  process.exit(bad ? 1 : 0);
})().catch((e) => (console.error(e), process.exit(1)));
