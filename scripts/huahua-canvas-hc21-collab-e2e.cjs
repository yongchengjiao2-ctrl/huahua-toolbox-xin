#!/usr/bin/env node
// HC-21 云端模式端到端（Playwright）：两个账号经同一台服务器（域名 + 端口，经 nginx）协作同一张团队画布；未登录打不开；Agent 可用且按本人扣费。
// 用法：BASE=http://172.17.0.1:8088 ADMIN_USER=admin ADMIN_PASS=… node scripts/huahua-canvas-hc21-collab-e2e.cjs <截图目录>
// BASE 请用非 127.0.0.1 的地址，才能验证「访问地址 ≠ 引擎本机地址」时的跨域与 WebSocket；域名没有解析时可用 HOST_RULES="MAP 域名 IP"（环境里有 HTTPS_PROXY 时域名的 WebSocket 会走代理）。
// 需要服务以 HUAHUA_ENABLE_POINTS_BILLING=true 启动。
const { chromium } = require("playwright");
const BASE = process.env.BASE || "http://127.0.0.1:8080";
const API = process.env.API || BASE; // 脚本自己发请求用的地址
const OUT = process.argv[2] || ".";
const PASS = "Hc21-pass-2026";
let failed = 0;
const check = (ok, text) => { console.log(`${ok ? "✅" : "❌"} ${text}`); if (!ok) failed++; return ok; };
const points = (m) => m / 1e6;
const shot = async (page, name) => { await page.screenshot({ path: `${OUT}/${name}.png` }); console.log("📸", name); };

async function http(method, path, token, body) {
    const res = await fetch(API + path, { method, headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) }, body: body ? JSON.stringify(body) : undefined });
    return { status: res.status, json: await res.json().catch(() => ({})) };
}
const inPage = (page, method, path, body) => page.evaluate(async ({ method, path, body }) => {
    const res = await fetch("/yingce-canvas/api" + path, { method, headers: body ? { "Content-Type": "application/json" } : {}, body: body ? JSON.stringify(body) : undefined });
    return { status: res.status, json: await res.json().catch(() => null) };
}, { method, path, body });

(async () => {
    const health = await http("GET", "/api/v1/yingce/canvas-health");
    check(health.status === 200 && health.json.ok, `画布健康检查：${JSON.stringify(health.json)}`);
    const admin = (await http("POST", "/api/v1/auth/login", "", { username: process.env.ADMIN_USER || "admin", password: process.env.ADMIN_PASS })).json.token;
    if (!admin) throw new Error("站长登录失败");
    const run = Date.now().toString(36);
    const make = async (username, displayName) => {
        await http("POST", "/api/v1/admin/users/create", admin, { username, password: PASS, displayName, role: "member" });
        const { json } = await http("POST", "/api/v1/auth/login", "", { username, password: PASS });
        return { username, displayName, id: json.user.id, token: json.token };
    };
    const alice = await make(`hc21_alice_${run}`, "爱丽丝");
    const bob = await make(`hc21_bob_${run}`, "鲍勃");
    const team = (await http("POST", "/api/v1/teams/create", alice.token, { name: "云端协作组" })).json.team.id;
    await http("POST", "/api/v1/teams/members/add", alice.token, { teamId: team, memberUsername: bob.username });
    await http("PUT", "/api/v1/portal/admin/yingce/pricing", admin, { billingMode: "enforced" });

    const browser = await chromium.launch({ args: process.env.HOST_RULES ? [`--host-resolver-rules=${process.env.HOST_RULES}`] : [] });
    const errors = [], bad = [], sockets = [];
    const open = async (who, path) => {
        const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: "zh-CN" });
        const page = await context.newPage();
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("response", (r) => { if (who && r.url().includes("/yingce-canvas/api/") && r.status() >= 400) bad.push(`${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}`); });
        page.on("websocket", (ws) => { sockets.push(ws.url()); if (process.env.DEBUG_WS) { ws.on("framereceived", (f) => console.log("  ←", who?.displayName, String(f.payload).slice(0, 160))); ws.on("close", () => console.log("  × 关闭", who?.displayName)); ws.on("socketerror", (e) => console.log("  !", e)); } });
        await page.goto(`${BASE}${path}${who ? `${path.includes("?") ? "&" : "?"}hh_token=${encodeURIComponent(who.token)}` : ""}`);
        await page.waitForTimeout(2500);
        return page;
    };

    const guest = await open(null, "/yingce-canvas/canvas");
    const session = await inPage(guest, "GET", "/canvas-projects");
    check(session.status === 401, `未登录：HTTP ${session.status}「${session.json?.msg}」`);
    check(await guest.getByText("请从花花工具箱打开花花画布").first().isVisible().catch(() => false), "未登录页面提示从花花工具箱打开");
    await shot(guest, "01-guest");

    const pa = await open(alice, "/yingce-canvas/teams");
    const pb = await open(bob, "/yingce-canvas/teams");
    const id = `hc21-${run}`;
    const created = await inPage(pa, "PATCH", `/teams/${team}/workspace/canvas-projects/${id}/operations`, { mutationId: `create-${id}`, operations: [{ type: "create_canvas", id, patch: { title: "云端协作画布" } }] });
    check(created.status === 200, `爱丽丝新建团队画布：HTTP ${created.status} ${created.json?.msg}`);
    const editor = async (page) => {
        await page.goto(`${BASE}/yingce-canvas/teams/${team}/canvas/${id}`);
        await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 60000 });
        await page.waitForTimeout(2500);
    };
    await editor(pa);
    await editor(pb);
    check(sockets.some((u) => u.startsWith(BASE.replace("http", "ws")) && u.endsWith("/realtime")), `协作 WebSocket 走访问域名：${sockets.find((u) => u.endsWith("/realtime"))}`);
    const wiggle = async (page, x, y, dx) => {
        const box = await (await page.$("[data-canvas-viewport]")).boundingBox();
        for (let i = 0; i < 12; i++) { await page.mouse.move(box.x + x + i * dx, box.y + y + i * 8); await page.waitForTimeout(100); }
        return box;
    };
    const peers = (page) => page.evaluate(() => ({ members: document.querySelectorAll(".canvas-collaboration-members [data-device-number]").length, graphics: document.querySelector(".canvas-collaboration-graphics")?.innerHTML.length || 0 }));
    const box = await wiggle(pa, 300, 250, 25);
    await pb.waitForTimeout(1200);
    const seen = await peers(pb);
    check(seen.members >= 2 && seen.graphics > 0, `鲍勃看到爱丽丝在线和她的光标（在线 ${seen.members}）`);
    await shot(pb, "02-bob-sees-alice-cursor");

    const blank = async () => { await pa.mouse.click(box.x + box.width - 60, box.y + 160); await pa.waitForTimeout(400); };
    await blank();
    await pa.getByRole("button", { name: "添加节点" }).click();
    await pa.waitForTimeout(600);
    await pa.getByText("文本", { exact: true }).last().click();
    await pa.waitForTimeout(1500);
    await pa.keyboard.press("Escape");
    await blank();
    const texts = (page) => page.evaluate(() => document.querySelectorAll('[data-node-kind="text"]').length);
    let nb = 0;
    for (let i = 0; i < 25 && nb < 1; i++) { await pb.waitForTimeout(800); nb = await texts(pb); }
    check(nb >= 1 && nb === (await texts(pa)), `爱丽丝加的文本节点出现在鲍勃的画布上（${nb}）`);
    await wiggle(pb, 800, 420, -20);
    await pa.waitForTimeout(1200);
    check((await peers(pa)).graphics > 0, "爱丽丝看到鲍勃的光标");
    await shot(pa, "03-alice-canvas");
    await shot(pb, "04-bob-canvas");

    // Agent：爱丽丝在个人画布里对话，只扣爱丽丝
    const wallet = async (page) => (await inPage(page, "GET", "/wallet")).json.data.account.availableMicrocredits;
    const [a0, b0] = [await wallet(pa), await wallet(pb)];
    await pa.goto(`${BASE}/yingce-canvas/canvas`);
    await pa.getByRole("button", { name: "新建画布" }).first().click();
    await pa.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 60000 });
    await pa.waitForTimeout(800);
    await pa.getByRole("button", { name: /^打开花花/ }).last().click();
    const box2 = pa.getByLabel("Agent 输入");
    await box2.fill("看看画布上有什么");
    await box2.press("Enter");
    const state = pa.locator(".agent-panel-status");
    let last = "";
    for (let i = 0; i < 60 && !/已完成|失败/.test(last); i++) { await pa.waitForTimeout(700); last = (await state.innerText().catch(() => "")).trim(); }
    const [a1, b1] = [await wallet(pa), await wallet(pb)];
    check(/已完成/.test(last), `Agent 对话：${last}`);
    check(a1 < a0 && b1 === b0, `Agent 各步只扣爱丽丝：爱丽丝 ${points(a0)} → ${points(a1)}，鲍勃 ${points(b0)} → ${points(b1)}`);
    await shot(pa, "05-agent");

    console.log("pageErrors", errors, "badResponses", bad);
    check(!errors.length && !bad.length, "没有页面错误，登录后没有 4xx/5xx");
    await browser.close();
    console.log(failed ? `失败 ${failed} 项` : "全部通过");
    process.exit(failed ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
