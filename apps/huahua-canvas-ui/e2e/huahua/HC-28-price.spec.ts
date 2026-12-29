// HC-28 不扣用户没看到的价格：打开收费、涨价、降价时，已经打开的画布页面和各个生成入口的表现。
// 模型走 core-engine 内置演练网关（脚本改成强制计费）。启动时不要设 HUAHUA_ENABLE_POINTS_BILLING，收费由脚本经站长后台接口打开。
// 会改全站价格，不要和别的脚本共用一套服务。云端模式另设 ADMIN_USER / ADMIN_PASS。
import { expect, test, type Page } from "playwright/test";
import { BASE, canvasIdFromUrl, openCanvasContext, serverCanvas, shot, toolboxToken, waitEditor } from "./helpers";

const ADMIN = { username: process.env.ADMIN_USER || "zhanzhang", password: process.env.ADMIN_PASS || "Admin-pass-2026", displayName: "站长" };
const RUN = Date.now().toString(36);
const USER = { username: `hc28p_${RUN}`, password: "E2e-pass-2026", displayName: "小花" };
let admin = "";
let user = "";
let page: Page;
let errors: string[];
const log = (text: string) => console.log("   " + text);

async function call(method: string, url: string, token: string, body?: unknown) {
    const res = await fetch(BASE + url, { method, headers: { "content-type": "application/json", authorization: `Bearer ${token}`, Cookie: `huahua_canvas_token=${token}`, "X-Admin-Reason": "maintenance" }, body: body === undefined ? undefined : JSON.stringify(body) });
    const json = (await res.json().catch(() => ({}))) as Record<string, any>;
    return { status: res.status, json };
}
async function billing(enabled: boolean) {
    const cur = (await call("GET", "/api/v1/webmaster/points-billing", admin)).json;
    expect((await call("PUT", "/api/v1/webmaster/points-billing", admin, { enabled, rev: cur.rev, confirm: true })).status).toBe(200);
}
const imagePrice = async (points: number) => expect((await call("POST", "/api/v1/portal/admin/yingce/canvas-models/price", admin, { modelKey: "gpt-image-1", basePoints: points })).status).toBe(200);
async function wallet() {
    const account = (await call("GET", "/yingce-canvas/api/wallet?pageSize=100", user)).json.data.account;
    return { points: account.availableMicrocredits / 1e6, frozen: account.reservedMicrocredits / 1e6 };
}
async function settled() {
    await expect.poll(async () => (await wallet()).frozen, { timeout: 60_000 }).toBe(0);
    return (await wallet()).points;
}
/** 让页面读不到价格状态，模拟「刚涨价，页面还没刷新」。 */
const staleOn = () => page.route("**/api/huahua/price-state", (route) => (route.request().method() === "GET" ? route.abort() : route.continue()));
const staleOff = () => page.unroute("**/api/huahua/price-state");
const notice = () => page.getByTestId("huahua-price-notice");
const cost = () => page.locator(".canvas-node-generate-cost").last();
const costIs = (points: number, timeout = 40_000) => expect(cost()).toHaveText(new RegExp(`(^|[^\\d.])${points}([^\\d.]|$)`), { timeout });
const generate = () => page.getByRole("button", { name: /生成$/ }).last().evaluate((button) => (button as HTMLButtonElement).click());
/** 单独跑某一条、或前一条失败重开时，保证收费是打开的且用户已经知道。 */
async function billingOnAndKnown() {
    await billing(true);
    await ack();
}
async function ack() {
    const state = (await call("GET", "/yingce-canvas/api/huahua/price-state", user)).json.data;
    return call("POST", "/yingce-canvas/api/huahua/price-ack", user, { epoch: state.epoch });
}
async function confirmNotice() {
    await staleOff();
    await page.getByRole("button", { name: "知道了" }).click();
    await expect(notice()).toBeHidden();
}
/** 画布列表页 → 新建画布 → 编辑器就绪 */
async function freshCanvas() {
    await page.getByRole("button", { name: "新建画布" }).first().click({ timeout: 30_000 });
    await waitEditor(page);
}
async function imageNode(prompt: string) {
    await page.getByRole("button", { name: "打开画布菜单" }).click();
    await page.getByText("新建画布", { exact: true }).click();
    await page.waitForTimeout(2500);
    await page.getByRole("button", { name: "添加节点" }).click();
    await page.waitForTimeout(600);
    await page.getByText("图片", { exact: true }).last().click();
    await page.waitForTimeout(1200);
    await page.getByPlaceholder("描述要生成的图片内容").fill(prompt);
}

test.beforeAll(async ({ browser }) => {
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(ADMIN) }).catch(() => undefined);
    admin = await toolboxToken(ADMIN);
    await call("POST", "/api/v1/portal/admin/yingce/pricing", admin, { billingMode: "enforced" });
    await billing(false);
    await imagePrice(6);
    user = await toolboxToken(USER);
    const id = (await call("GET", "/api/v1/auth/me", user)).json.user?.id;
    await call("POST", "/api/v1/portal/admin/membership/grant", admin, { userId: id, username: USER.username, points: 2000, note: "HC-28" });
    ({ page, errors } = await openCanvasContext(browser, USER));
    await freshCanvas();
});

test("P1 刚打开收费，页面还显示 0：点生成不扣、不生成，确认后再点才扣", async () => {
    await imageNode("HC-28 打开收费");
    await costIs(0);
    await staleOn();
    const before = (await wallet()).points;
    await billing(true);
    await shot(page, "P1-1-stale-zero");
    await generate();
    await expect(notice()).toContainText("这次要用 6 积分");
    await page.waitForTimeout(600);
    await shot(page, "P1-2-notice");
    expect(await wallet()).toEqual({ points: before, frozen: 0 });
    expect((await call("GET", "/yingce-canvas/api/tasks?pageSize=20", user)).json.data.length).toBe(0);
    await confirmNotice();
    await costIs(6);
    expect((await wallet()).points).toBe(before);
    await generate();
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBe(before - 6);
    await settled();
    await shot(page, "P1-3-charged");
});

test("P2 已打开的页面多久看到新价格；涨价弹窗、降价不打扰", async () => {
    await billingOnAndKnown();
    if (await notice().isVisible()) await confirmNotice();
    await imageNode("HC-28 刷新速度");
    await costIs(6);
    log(`改价前显示「${(await cost().innerText()).trim()}」`);
    let start = Date.now();
    await imagePrice(4);
    await costIs(4);
    log(`改价后显示「${(await cost().innerText()).trim()}」`);
    log(`降价后 ${((Date.now() - start) / 1000).toFixed(1)} 秒页面显示新价格，没有弹窗`);
    await expect(notice()).toBeHidden();
    start = Date.now();
    await imagePrice(9);
    await expect(notice()).toBeVisible({ timeout: 40_000 });
    log(`涨价后 ${((Date.now() - start) / 1000).toFixed(1)} 秒弹出提示`);
    await costIs(9);
    await shot(page, "P2-raise-notice");
    await confirmNotice();
    // 回到页面（重新获得焦点）立即刷新
    start = Date.now();
    await imagePrice(7);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await costIs(7);
    log(`切回页面时 ${((Date.now() - start) / 1000).toFixed(1)} 秒显示新价格`);
});

test("P3 没刷新的页面遇到降价：照常生成，按新价扣", async () => {
    await billingOnAndKnown();
    if (await notice().isVisible()) await confirmNotice();
    await imageNode("HC-28 降价");
    await costIs(7);
    await staleOn();
    const before = await settled();
    await imagePrice(5);
    await generate();
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBe(before - 5);
    await expect(notice()).toBeHidden();
    await staleOff();
});

test("P4 一次出 4 张：涨价后全部不扣，只弹一次；确认后再点扣 4 张", async () => {
    await billingOnAndKnown();
    if (await notice().isVisible()) await confirmNotice();
    await page.goto("/yingce-canvas?conversation=new");
    const editor = page.getByRole("textbox", { name: /创作提示词/ });
    await editor.waitFor({ timeout: 60_000 });
    await page.locator(".creation-mode-pill[data-mode=image], .creation-mode-button[data-mode=image]").first().click();
    await editor.click();
    await page.keyboard.type("HC-28 批量小猫");
    const send = page.getByRole("button", { name: /积分，发送$/ });
    await expect(send).toBeVisible({ timeout: 30_000 });
    const shown = Number(/([\d.]+) 积分/.exec((await send.getAttribute("aria-label")) || (await send.innerText()))![1]);
    log(`创作页显示 ${shown} 积分`);
    await staleOn();
    const before = await settled();
    await imagePrice(8);
    await send.click();
    await expect(notice()).toBeVisible();
    await page.waitForTimeout(3000);
    expect(await wallet()).toEqual({ points: before, frozen: 0 });
    await shot(page, "P4-create-notice");
    await confirmNotice();
    expect((await wallet()).points).toBe(before);
    // 同一批任务：直接用接口按旧报价并发提交 4 条
    const channel = (await call("GET", "/yingce-canvas/api/model-catalog", user)).json.data.channels.find((c: any) => c.models?.some((m: any) => m.modelKey === "gpt-image-1")).id;
    const ask = async () => (await call("POST", "/yingce-canvas/api/model-catalog/quote", user, { channelId: channel, modelKey: "gpt-image-1", intent: { capability: "image", inputs: {}, options: { size: "1024x1024", count: 1 } } })).json.data.quote;
    const quote = await ask();
    await imagePrice(10);
    const submit = (seen: string) => fetch(`${BASE}/yingce-canvas/api/tasks`, { method: "POST", headers: { "content-type": "application/json", Cookie: `huahua_canvas_token=${user}`, "X-Huahua-Seen-Quotes": seen }, body: JSON.stringify({ type: "canvas_image", operation: "image", prompt: "猫", model: `${channel}::gpt-image-1`, input: { mode: "image", prompt: "猫", config: { channelId: channel, model: "gpt-image-1", size: "1024x1024", count: "1" } } }) });
    const batch = (amount: number) => Promise.all(Array.from({ length: 4 }, () => submit(`${quote.huahuaQuoteKey}:${amount}`).then((res) => res.status)));
    expect(await batch(quote.amountMicrocredits)).toEqual([422, 422, 422, 422]);
    expect(await settled()).toBe(before);
    expect(await batch((await ask()).amountMicrocredits)).toEqual([200, 200, 200, 200]);
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBe(before - 40);
    await settled();
});

const agentInput = () => page.getByLabel("Agent 输入");
const agentPanel = () => page.getByLabel("Agent 工作台");
async function say(text: string) {
    await agentInput().click();
    await agentInput().fill(text);
    await agentInput().press("Enter");
}

test("P5 画布助手：确认前发消息不扣；等待审批时涨价，批准也不扣", async () => {
    await billingOnAndKnown();
    if (await notice().isVisible()) await confirmNotice();
    await page.goto("/yingce-canvas/canvas");
    await freshCanvas();
    await page.getByRole("button", { name: /^打开花花/ }).last().click();
    await agentInput().waitFor();
    if (await notice().isVisible()) await confirmNotice();
    await staleOn();
    let before = await settled();
    await imagePrice(11);
    await say("你好");
    await expect(notice()).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(600);
    await shot(page, "P5-1-agent-notice");
    expect(await wallet()).toEqual({ points: before, frozen: 0 });
    await confirmNotice();
    await page.waitForTimeout(800);
    await shot(page, "P5-1b-after-confirm");
    expect((await wallet()).points).toBe(before); // 点「知道了」不会自动补发
    await expect(agentInput()).toContainText("你好"); // 原话还在，再发一次才扣
    await agentInput().click();
    await agentInput().press("Enter");
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBeLessThan(before);
    await expect(page.locator(".agent-panel-status")).toHaveText(/已完成/, { timeout: 40_000 });
    await agentInput().fill("");
    await say("生成一张图：「审批测试」");
    await expect(agentPanel()).toContainText(/等待审批/, { timeout: 60_000 });
    before = await settled();
    await staleOn();
    await imagePrice(13);
    await page.getByRole("button", { name: "同意执行" }).last().click();
    await expect(notice()).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(3000);
    expect(await wallet()).toEqual({ points: before, frozen: 0 });
    await shot(page, "P5-2-approval-notice");
    const canvas = await serverCanvas(page, canvasIdFromUrl(page));
    expect(canvas!.nodes.some((node) => node.type === "image" && node.metadata?.storageKey)).toBe(false);
    await confirmNotice();
    await page.getByRole("button", { name: "同意执行" }).last().click();
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBeLessThan(before);
    const after = await settled();
    log(`确认后再批准，扣 ${before - after}`);
});

test("P6 短剧流水线：制作途中涨价，后面的工序不再扣；确认后重试才继续", async () => {
    await billingOnAndKnown();
    if (await notice().isVisible()) await confirmNotice();
    const storyboard = "【镜头1】城门前，演练主角站在晨光里。\n【镜头2】主角转身走进集市。\n【镜头3】集市里人声鼎沸。";
    const drama = (await call("POST", "/yingce-canvas/api/dramas", user, { name: `HC28 ${RUN}`, chapters: Array.from({ length: 3 }, (_, i) => ({ title: `第${i + 1}章`, text: `${storyboard}\n第${i + 1}章` })), budgetMicrocredits: 0, start: false, settings: {} })).json.data;
    const id = drama.project?.id || drama.id;
    expect(id).toBeTruthy();
    // 先涨价、不确认：开始制作直接被拦
    await imagePrice(14);
    const before = await settled();
    const blocked = await call("POST", `/yingce-canvas/api/dramas/${id}/start`, user);
    expect([blocked.status, blocked.json.reason]).toEqual([422, "huahua_price_changed"]);
    await ack();
    // 后台任务可能还在跑，途中再涨价
    expect((await call("POST", `/yingce-canvas/api/dramas/${id}/start`, user)).status).toBe(200);
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000, intervals: [100] }).toBeLessThan(before);
    await imagePrice(15);
    await page.waitForTimeout(1500); // 已经冻结的那一步照常结算
    const paused = await settled();
    await page.waitForTimeout(12_000);
    expect(await wallet()).toEqual({ points: paused, frozen: 0 });
    const failed = (await call("GET", "/yingce-canvas/api/tasks?pageSize=50", user)).json.data.filter((task: any) => String(task.error).includes("价格已更新"));
    log(`涨价前扣了 ${before - paused}；涨价后 12 秒没有再扣，有 ${failed.length} 个工序停在「价格已更新」`);
    expect(failed.length).toBeGreaterThan(0);
    await ack();
    const retry = await call("POST", `/yingce-canvas/api/dramas/${id}/retry-failed`, user);
    log(`确认后重试：HTTP ${retry.status}`);
    expect(retry.status).toBe(200);
    await expect.poll(async () => (await wallet()).points, { timeout: 60_000 }).toBeLessThan(paused);
    await call("POST", `/yingce-canvas/api/dramas/${id}/pause`, user);
});

test("P7 素材解析、站长关掉收费：不需要确认；页面没有脚本错误", async () => {
    await imagePrice(16);
    await billing(false);
    await page.goto("/yingce-canvas/canvas");
    await freshCanvas();
    const before = await settled();
    await imageNode("HC-28 关掉收费");
    await costIs(0);
    await expect(notice()).toBeHidden();
    await generate();
    await page.waitForTimeout(5000);
    expect((await wallet()).points).toBe(before);
    expect(errors).toEqual([]);
});
