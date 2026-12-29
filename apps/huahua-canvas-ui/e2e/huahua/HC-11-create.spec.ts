// HC-11 创作首页 / 灵感大厅 / 图片工作台 / 视频工作台 / 素材解析走查。
// 每一步对应报告 docs/huahua-canvas/reports/HC-11.md 功能清单的一行，截图名与清单编号一致。
// 模型请求走 core-engine 内置演练网关（图片 = 按提示词生成的 PNG，视频 = 内置 2 秒样片），不需要真实上游 Key。
// 素材解析：脚本在本机起一个假的解析服务（127.0.0.1:18799，接口同上游约定），需要 core-engine 带
//   CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=127.0.0.1 启动（引擎只允许站长白名单里的私网 http 地址）。
import * as fs from "node:fs";
import * as http from "node:http";
import * as os from "node:os";
import * as path from "node:path";
import { expect, test, type Page } from "playwright/test";
import { BASE, openCanvasContext, shot, toolboxToken } from "./helpers";

test.describe.configure({ mode: "serial" });

let page: Page;
let errors: string[];
const RUN = Date.now().toString(36);
const ADMIN = { username: "zhanzhang", password: "Admin-pass-2026", displayName: "站长" };
const PARSE_PORT = 18799;
const MEDIA_HOST = "media.huahua-e2e.test"; // 浏览器里解析到本机假服务（--host-resolver-rules）

// 1×1 红色 PNG，用作上传的参考图 / 商品图
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==", "base64");
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "hc11-"));
const productPng = path.join(tmp, "product-cup.png");
fs.writeFileSync(productPng, PNG);

const editor = () => page.getByRole("textbox", { name: /创作提示词/ });
const sendButton = () => page.getByRole("button", { name: /积分，发送$/ });

async function api<T = unknown>(method: string, url: string, token: string, body?: unknown): Promise<{ status: number; json: { code?: number; data?: T; msg?: string } }> {
    const res = await fetch(`${BASE}${url}`, { method, headers: { authorization: `Bearer ${token}`, "content-type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    return { status: res.status, json: (await res.json().catch(() => ({}))) as { code?: number; data?: T; msg?: string } };
}

async function adminToken() {
    const setup = await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(ADMIN) });
    if (setup.ok) {
        const body = (await setup.json()) as { token?: string };
        if (body.token) return body.token;
    }
    return toolboxToken(ADMIN);
}

/** 回到创作首页并新开一个空对话。 */
async function freshCreate() {
    // 侧栏「新建对话」的地址；有历史对话时直接进「创作」会恢复上次的对话（上游设计）
    await page.goto("/yingce-canvas?conversation=new");
    await expect(editor()).toBeVisible({ timeout: 60_000 });
    await expect(page.locator(".creation-mode-pill").first()).toBeVisible({ timeout: 30_000 });
}

async function pickMode(mode: "video" | "image" | "text" | "agent") {
    const pill = page.locator(`.creation-mode-pill[data-mode=${mode}], .creation-mode-button[data-mode=${mode}]`).first();
    await pill.click();
    await expect(pill).toHaveAttribute("aria-pressed", "true");
}

async function typePrompt(text: string) {
    await editor().click();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.press("Backspace");
    await page.keyboard.type(text);
}

let parseServer: http.Server | null = null;
let parseCalls = 0;

test.beforeAll(async ({ browser }) => {
    // 站长打开工作台（花花版默认已开；这里保证上一轮手动关掉后也能跑）
    const at = await adminToken();
    await api("PATCH", "/yingce-canvas/api/admin/settings/features", at, { imageWorkbenchEnabled: true, videoWorkbenchEnabled: true });
    ({ page, errors } = await openCanvasContext(browser));
    await page.waitForURL(/\/yingce-canvas\//);
});

test.afterAll(async () => {
    await page?.context().close();
    parseServer?.close();
});

test("01 创作首页：标题、四种模式、快捷入口、灵感大厅", async () => {
    await freshCreate();
    await expect(page.getByRole("heading", { name: /和花花画布聊聊创作想法/ })).toBeVisible();
    for (const mode of ["video", "image", "text", "agent"]) await expect(page.locator(`.creation-mode-pill[data-mode=${mode}]`)).toBeVisible();
    // 快捷位最多 4 个工具：HC-17 起电商默认打开，原来排第 4 的「资产库」让位给「电商 Agent」，资产库从侧栏进。
    for (const card of ["新建自由画布", "视频工作台", "图片工作台", "电商 Agent"]) await expect(page.getByText(card, { exact: true }).first()).toBeVisible();
    await expect(page.getByRole("heading", { name: "灵感大厅" })).toBeVisible();
    await expect(page.locator("body")).not.toContainText(/影策|Yingce/);
    await shot(page, "01-create-home");
});

test("02 图片模式：生成一张图（报价、结果、对话入侧栏）", async () => {
    await pickMode("image");
    await expect(page.getByRole("button", { name: /^选择图片模型/ })).toBeVisible();
    await typePrompt(`一只橘猫坐在窗台上看雨 ${RUN}`);
    await expect(sendButton()).toBeEnabled();
    await shot(page, "02-image-prompt");
    await sendButton().click();
    await expect(page.getByText("你的图像已创建").first()).toBeVisible({ timeout: 90_000 });
    await expect(page.getByRole("button", { name: "预览生成图片" }).first()).toBeVisible();
    await expect(page.locator(".workspace-history-title", { hasText: `一只橘猫坐在窗台上看雨 ${RUN}` })).toBeVisible();
    await shot(page, "02-image-result");
});

test("03 图片结果：预览大图、下载、用作参考图", async () => {
    await page.getByRole("button", { name: "预览生成图片" }).first().click();
    const dialog = page.getByRole("dialog").last();
    await expect(dialog).toBeVisible();
    await shot(page, "03-image-preview");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    const [download] = await Promise.all([page.waitForEvent("download", { timeout: 20_000 }), page.getByRole("link", { name: /^下载/ }).first().click()]);
    expect(download.suggestedFilename()).toMatch(/\.(png|jpe?g|webp)$|download/);
    await page.getByRole("button", { name: "用作参考图" }).first().click();
    await expect(page.getByRole("list", { name: "参考内容轨道" }).getByRole("button", { name: new RegExp(`^放大预览 一只橘猫坐在窗台上看雨 ${RUN}`) })).toBeVisible({ timeout: 15_000 });
    await shot(page, "03-use-as-reference");
});

test("04 图片结果：生成同款（把原提示词与设置放回输入框，再发送出一张）", async () => {
    await page.keyboard.press("Escape");
    const before = await page.getByRole("button", { name: "预览生成图片" }).count();
    await page.getByRole("button", { name: /生成同款/ }).first().click();
    await expect(editor()).toContainText(`一只橘猫坐在窗台上看雨 ${RUN}`);
    await sendButton().click();
    await expect(page.getByRole("button", { name: "预览生成图片" })).toHaveCount(before + 1, { timeout: 90_000 });
    await shot(page, "04-generate-same");
});

test("05 图片结果：添加到画布（新建画布并带上结果）", async () => {
    await page.getByRole("button", { name: "添加到画布" }).first().click();
    await page.waitForURL(/\/yingce-canvas\/canvas\/[^/?#]+/, { timeout: 60_000 });
    const node = page.locator('[data-node-id][data-node-kind="image"]').first();
    await expect(node).toBeVisible({ timeout: 60_000 });
    await page.waitForTimeout(3000);
    const b = await node.boundingBox();
    // 回归（HC-11 修复）：转入的图片节点在可视区域内，不再落在左上角外
    expect(b && b.x >= 0 && b.y >= 0 && b.x + b.width <= 1440 && b.y + b.height <= 900).toBeTruthy();
    await shot(page, "05-add-to-canvas");
});

test("06 视频模式：生成一段视频", async () => {
    await freshCreate();
    await pickMode("video");
    await expect(page.getByRole("button", { name: /^选择视频模型/ })).toBeVisible();
    await typePrompt(`海边日落，镜头缓慢推近 ${RUN}`);
    await expect(sendButton()).toBeEnabled();
    await sendButton().click();
    await expect(page.locator(".workspace-history-title", { hasText: `海边日落，镜头缓慢推近 ${RUN}` })).toBeVisible({ timeout: 30_000 });
    await expect(page.locator("main article video").first()).toBeVisible({ timeout: 150_000 });
    await shot(page, "06-video-result");
});

test("07 文本模式：对话回复", async () => {
    await freshCreate();
    await pickMode("text");
    await typePrompt(`给我三个关于猫的短剧标题 ${RUN}`);
    await sendButton().click();
    await expect(page.locator(".workspace-history-title", { hasText: `给我三个关于猫的短剧标题 ${RUN}` })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("button", { name: /积分，发送$/ })).toBeVisible({ timeout: 90_000 });
    await page.waitForTimeout(1500);
    await shot(page, "07-text-reply");
});

test("08 Agent 模式：新建画布，与 Agent 创作", async () => {
    await freshCreate();
    await pickMode("agent");
    await expect(page.getByRole("heading", { name: "不止回答，把想法落到画布上" })).toBeVisible();
    await shot(page, "08-agent-entry");
    await page.getByRole("button", { name: /新建画布，与 Agent 创作/ }).click();
    await page.waitForURL(/\/yingce-canvas\/canvas\/[^/?#]+\?agent=1/, { timeout: 60_000 });
    await expect(page.getByPlaceholder(/说说你的创作想法/)).toBeVisible({ timeout: 60_000 });
    await shot(page, "08-agent-canvas");
});

test("09 Agent 模式：在已有画布中继续（打开画布库）", async () => {
    await freshCreate();
    await pickMode("agent");
    await page.getByRole("button", { name: "在已有画布中继续" }).click();
    await page.waitForURL(/\/yingce-canvas\/canvas\?agent=1/);
    await expect(page.locator('a[href*="/yingce-canvas/canvas/"]').first()).toBeVisible({ timeout: 30_000 });
    await shot(page, "09-agent-existing");
});

test("10 模型选择器：列出可选模型并切换", async () => {
    await freshCreate();
    await pickMode("image");
    const picker = page.getByRole("button", { name: /^选择图片模型/ });
    const before = (await picker.innerText()).trim();
    await picker.click();
    const panel = page.getByRole("listbox", { name: /图片模型/ }).last();
    await expect(panel).toBeVisible();
    await shot(page, "10-model-picker");
    // 左侧是产品模型，右侧是该模型的渠道（花花版只有「花花官方统一算力网关」一个，带花花积分单价）
    await panel.locator(".canvas-model-picker-brands button, .canvas-model-picker-brand").filter({ hasText: "可灵图像" }).first().click();
    await panel.getByRole("option").first().click();
    await expect(picker).not.toHaveText(before);
    console.log(`模型：${before} → ${(await picker.innerText()).trim()}`);
});

test("11 生成设置：比例、画质、张数", async () => {
    const settings = page.getByRole("button", { name: /^生成设置：/ });
    await settings.click();
    await shot(page, "11-generation-settings");
    await page.locator(".ant-popover").getByText("16:9", { exact: true }).first().click(); // 灵感卡片上也有 16:9 标签，只在弹窗里找
    await page.keyboard.press("Escape");
    await expect(settings).toHaveAccessibleName(/16:9/);
});

test("12 参考内容：素材库选图 + 上传新素材", async () => {
    await page.getByRole("button", { name: "添加更多参考内容" }).click();
    const dialog = page.getByRole("dialog").filter({ hasText: "素材库" }).last();
    await expect(dialog).toBeVisible();
    await shot(page, "12-reference-library");
    // 上传新素材（保存到素材库）
    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), dialog.getByRole("button", { name: /^上传新素材/ }).click()]);
    await chooser.setFiles(productPng);
    await expect(dialog.getByRole("button", { name: /product-cup/ }).first()).toBeVisible({ timeout: 30_000 });
    // 素材库里选一张生成结果
    await dialog.getByRole("button", { name: /^一只橘猫坐在窗台上看雨/ }).first().click();
    await dialog.getByRole("button", { name: "使用已选素材" }).click();
    const rail = page.getByRole("list", { name: "参考内容轨道" });
    await expect(rail.getByRole("button", { name: /^放大预览/ }).first()).toBeVisible({ timeout: 20_000 });
    await shot(page, "12-reference-selected");
});

test("13 历史对话：抽屉列表、切换对话、侧栏对话", async () => {
    await page.goto("/yingce-canvas/");
    await page.getByRole("button", { name: /查看历史对话|历史对话/ }).first().click();
    const drawer = page.getByRole("dialog").last();
    await expect(drawer).toBeVisible();
    await expect(drawer.getByText(/一只橘猫坐在窗台上看雨/).first()).toBeVisible();
    await shot(page, "13-history-drawer");
    await drawer.getByText(/给我三个关于猫的短剧标题/).first().click();
    await expect(page.locator("main article").first()).toContainText("给我三个关于猫的短剧标题");
    await page.locator(".workspace-history-title", { hasText: "一只橘猫坐在窗台上看雨" }).first().click();
    await expect(page.locator("main article").first()).toContainText("一只橘猫坐在窗台上看雨");
    await shot(page, "13-history-switched");
});

test("14 画布中继续：整段对话（含生成结果与参考图）转入画布", async () => {
    await freshCreate();
    await pickMode("image");
    await typePrompt(`画布中继续 小狗 ${RUN}`);
    await sendButton().click();
    await expect(page.getByRole("button", { name: "预览生成图片" }).first()).toBeVisible({ timeout: 90_000 });
    await page.waitForTimeout(2000); // 等结果写入素材库（太快离开会让这条结果一直「未保存完成」，见报告 §3）
    await page.getByRole("button", { name: "画布中继续" }).click();
    await page.waitForURL(/\/yingce-canvas\/canvas\/[^/?#]+/, { timeout: 60_000 });
    await expect(page.locator('[data-node-id][data-node-kind="image"]').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByText(`画布中继续 小狗 ${RUN}`).first()).toBeVisible({ timeout: 30_000 });
    await shot(page, "14-continue-on-canvas");
});

test("15 首页快捷入口：新建自由画布 / 图片工作台 / 视频工作台 / 电商 Agent / 短剧制作 / 全部技能 / 技能卡片", async () => {
    const cards: Array<[string, RegExp]> = [
        ["新建自由画布", /\/yingce-canvas\/canvas\/[^/?#]+/],
        ["图片工作台", /\/yingce-canvas\/toolbox\/image/],
        ["视频工作台", /\/yingce-canvas\/toolbox\/video/],
        ["电商 Agent", /\/yingce-canvas\/ecommerce/],
        ["短剧制作", /\/yingce-canvas\/projects/],
        ["全部技能", /\/yingce-canvas\/skills/],
    ];
    for (const [label, url] of cards) {
        await freshCreate();
        await page.getByText(new RegExp(`^${label}`)).first().click();
        await page.waitForURL(url, { timeout: 30_000 });
    }
    await shot(page, "15-shortcut-last");
    // 创作技能卡片：把技能提示词填进输入框（不跳页）
    await freshCreate();
    await page.getByRole("button", { name: "人物三视图" }).click();
    await expect(editor()).not.toBeEmpty();
    await shot(page, "15-skill-prompt");
});

// ───────────── 灵感大厅 ─────────────
const hall = () => page.locator("#creation-inspirations");
const hallCount = async () => Number(((await hall().locator(".inspiration-hall-count").innerText()).match(/共\s*([\d,]+)/)?.[1] || "0").replace(/,/g, ""));
const INSP_TITLE = `HC-11 自建灵感 ${RUN}`;
/** antd 下拉是虚拟列表，读屏树里只有前几项，按可见选项文字点。 */
async function selectOption(text: string | RegExp) {
    await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: text }).first().click();
    await page.waitForTimeout(300);
}

test("16 灵感大厅：按类型筛选（全部 / 图片 / 视频 / 文本）", async () => {
    await freshCreate();
    await hall().scrollIntoViewIfNeeded();
    await expect(hall().locator(".inspiration-card").first()).toBeVisible({ timeout: 60_000 });
    const all = await hallCount();
    expect(all).toBeGreaterThan(100);
    // 内置目录的本地封面（/yingce-canvas/inspiration-thumbs/…）能正常显示
    await expect(hall().locator('img[src*="/yingce-canvas/inspiration-thumbs/"]').first()).toBeVisible({ timeout: 30_000 });
    const modes = hall().getByRole("group", { name: "按创作类型筛选灵感" }).or(hall().locator(".inspiration-hall-modes"));
    const counts: Record<string, number> = {};
    for (const label of ["图片", "视频", "文本"]) {
        await modes.getByText(label, { exact: true }).click();
        await page.waitForTimeout(500);
        counts[label] = await hallCount();
        expect(counts[label]).toBeGreaterThan(0);
        expect(counts[label]).toBeLessThan(all);
    }
    expect(counts["图片"] + counts["视频"] + counts["文本"]).toBe(all);
    await modes.getByText("全部", { exact: true }).click();
    await shot(page, "16-inspiration-filter");
});

test("17 灵感大厅：搜索", async () => {
    const total = await hallCount();
    const search = hall().getByRole("searchbox", { name: "搜索灵感" }).or(hall().getByLabel("搜索灵感"));
    await search.first().fill("人像");
    await page.waitForTimeout(600);
    const n = await hallCount();
    expect(n).toBeGreaterThan(0);
    await expect(hall().locator(".inspiration-card").first()).toContainText(/人像/);
    await shot(page, "17-inspiration-search");
    await search.first().fill("");
    await expect.poll(hallCount).toBe(total);
});

test("18 灵感大厅：更多筛选（来源 / 分类 / 收藏视图 / 排序）与清除", async () => {
    await hall().getByRole("button", { name: /更多筛选/ }).click();
    const filters = page.locator("#inspiration-hall-filters");
    await expect(filters).toBeVisible();
    await shot(page, "18-inspiration-more-filters");
    const all = await hallCount();
    // 来源：选第一个具体来源
    await filters.getByRole("combobox", { name: "按来源筛选灵感" }).click();
    await selectOption(/^原创提示词/);
    await page.waitForTimeout(500);
    const bySource = await hallCount();
    expect(bySource).toBeGreaterThan(0);
    expect(bySource).toBeLessThan(all);
    await expect(hall().getByRole("button", { name: /更多筛选 · 1/ })).toBeVisible();
    // 排序：最新上架
    await filters.getByRole("combobox", { name: "灵感排序" }).click();
    await selectOption("最新上架");
    await page.waitForTimeout(300);
    await expect(hall().getByRole("button", { name: /更多筛选 · 2/ })).toBeVisible();
    await shot(page, "18-inspiration-filtered");
    await filters.getByRole("button", { name: /重置|清除/ }).first().click();
    await expect.poll(hallCount).toBe(all);
});

test("19 灵感详情：复制提示词、收藏、用这个创意创作", async () => {
    await hall().locator(".inspiration-card-open").first().click();
    const dialog = page.getByRole("dialog").last();
    await expect(dialog.getByRole("button", { name: "用这个创意创作" })).toBeVisible();
    await shot(page, "19-inspiration-detail");
    await dialog.getByRole("button", { name: "收藏灵感" }).click();
    await expect(dialog.getByRole("button", { name: "取消收藏灵感" })).toBeVisible();
    await dialog.getByRole("button", { name: /复制/ }).first().click();
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied.length).toBeGreaterThan(10);
    await dialog.getByRole("button", { name: "用这个创意创作" }).click();
    await expect(editor()).toContainText(copied.slice(0, 12), { timeout: 15_000 });
    await shot(page, "19-inspiration-used");
    // 收藏视图里能看到
    await freshCreate();
    await hall().getByRole("button", { name: /更多筛选/ }).click();
    await page.locator("#inspiration-hall-filters").getByRole("combobox", { name: /收藏/ }).click();
    await selectOption(/^收藏$/);
    await expect.poll(hallCount).toBeGreaterThanOrEqual(1);
    await shot(page, "19-inspiration-favorites");
    await page.locator("#inspiration-hall-filters").getByRole("button", { name: /重置|清除/ }).first().click();
});

test("20 新建灵感（本机自建）→ 卡片出现 → 编辑 → 删除", async () => {
    await freshCreate();
    await hall().getByRole("button", { name: "新建灵感" }).click();
    const dialog = page.getByRole("dialog", { name: "新建灵感" });
    // 不等打开动画：提前填的内容不能被冲掉（HC-17b 修）
    await dialog.getByLabel("标题").fill(INSP_TITLE);
    await dialog.getByLabel("封面地址").fill("/yingce-canvas/inspiration-thumbs/seedance/seedance-25-diner-frozen-time-rewind.webp");
    await dialog.getByLabel("提示词正文").fill("一只戴着围巾的柴犬在雪地里奔跑，电影感，慢动作");
    await shot(page, "20-inspiration-new");
    await dialog.getByRole("button", { name: "创建" }).click();
    await expect(dialog).toBeHidden();
    await hall().getByLabel("搜索灵感").first().fill(RUN);
    await expect(hall().locator(".inspiration-card", { hasText: INSP_TITLE })).toBeVisible();
    await shot(page, "20-inspiration-created");
    await hall().getByRole("button", { name: `查看灵感：${INSP_TITLE}` }).click();
    let detail = page.getByRole("dialog").last();
    await detail.getByRole("button", { name: "编辑灵感" }).click();
    const edit = page.getByRole("dialog", { name: "编辑灵感" });
    await edit.getByLabel("标题").fill(`${INSP_TITLE} 改`);
    await edit.getByRole("button", { name: "保存" }).click();
    await expect(hall().locator(".inspiration-card", { hasText: `${INSP_TITLE} 改` })).toBeVisible();
    await hall().getByRole("button", { name: `查看灵感：${INSP_TITLE} 改` }).click();
    detail = page.getByRole("dialog").last();
    await detail.getByRole("button", { name: "删除灵感" }).click();
    await page.getByRole("button", { name: /^(删除|确定|确认)/ }).last().click();
    await expect(hall().locator(".inspiration-card", { hasText: INSP_TITLE })).toHaveCount(0);
    await hall().getByLabel("搜索灵感").first().fill("");
});

test("21 灵感管理：导出本地灵感 / 导入灵感", async () => {
    await hall().getByRole("button", { name: "更多灵感管理操作" }).click();
    const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "导出本地灵感" }).click()]);
    const file = path.join(tmp, "inspirations.json");
    await download.saveAs(file);
    const exported = JSON.parse(fs.readFileSync(file, "utf8"));
    expect(exported).toBeTruthy();
    // 导入一条新的自建灵感
    const importFile = path.join(tmp, "import.json");
    const payload = JSON.parse(JSON.stringify(exported));
    const custom = { id: `custom-hc11-${RUN}`, title: `HC-11 导入灵感 ${RUN}`, description: "", image: "/yingce-canvas/inspiration-thumbs/seedance/seedance-25-diner-frozen-time-rewind.webp", mode: "image", prompt: "导入的测试提示词", sourceId: "original" };
    if (Array.isArray(payload.custom)) payload.custom.push(custom);
    else if (Array.isArray(payload.created)) payload.created.push(custom);
    else payload.custom = [custom];
    fs.writeFileSync(importFile, JSON.stringify(payload));
    await hall().getByRole("button", { name: "更多灵感管理操作" }).click();
    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), page.getByRole("menuitem", { name: "导入灵感" }).click()]);
    await chooser.setFiles(importFile);
    await expect(page.getByText(/导入完成/).first()).toBeVisible();
    await hall().getByLabel("搜索灵感").first().fill(`导入灵感 ${RUN}`);
    await expect(hall().locator(".inspiration-card", { hasText: `HC-11 导入灵感 ${RUN}` })).toBeVisible();
    await shot(page, "21-inspiration-imported");
    await hall().getByLabel("搜索灵感").first().fill("");
});

// ───────────── 图片 / 视频工作台 ─────────────
const promptBox = () => page.getByRole("region", { name: "画面描述" }).locator("textarea, [contenteditable=true]").first();
const gallery = () => page.getByRole("region", { name: "作品" }).or(page.locator("section.wb-gallery"));

test("22 图片工作台：侧栏入口、出品场景列表、切换场景", async () => {
    await freshCreate();
    await page.getByRole("link", { name: "图片生成" }).click();
    await page.waitForURL(/\/toolbox\/image/);
    await expect(page.getByRole("button", { name: /生成图片/ })).toBeVisible({ timeout: 30_000 });
    await shot(page, "22-image-workbench");
    await page.getByRole("group", { name: "常用场景" }).first().getByRole("button", { name: /商品白底主图/ }).first().click();
    await expect(page.locator(".wb-scene-current")).toContainText("商品白底主图");
    // 该场景要求商品原图：没传图时不能提交
    await expect(page.locator(".wb-submit")).toBeDisabled();
    await shot(page, "22-image-scene");
});

test("23 图片工作台：上传商品图 + 灵感词 + 比例/数量 → 生成 → 作品", async () => {
    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), page.locator(".wb-drop, .wb-ref-add").first().click()]);
    await chooser.setFiles(productPng);
    await expect(page.locator(".wb-ref-thumb, [class*=wb-ref]").filter({ has: page.locator("img") }).first()).toBeVisible({ timeout: 30_000 });
    await promptBox().fill(`白色陶瓷杯，木纹背景 ${RUN}`);
    await page.getByRole("group", { name: /灵感词/ }).getByRole("button").first().click().catch(() => undefined);
    const spec = page.getByRole("region", { name: "模型与规格" });
    await spec.getByRole("button", { name: "3:4 服饰主图" }).click();
    await expect(spec.getByRole("status")).toContainText("3:4");
    await spec.getByRole("radiogroup", { name: "画质" }).getByRole("radio", { name: "高" }).click();
    await page.getByRole("group", { name: /^生成数量/ }).getByRole("button", { name: "2", exact: true }).click();
    await expect(page.locator(".wb-submit")).toBeEnabled();
    await expect(page.getByText(/(出|^) ?2 张/).first()).toBeVisible();
    await shot(page, "23-image-ready");
    await page.locator(".wb-submit").click();
    await expect(gallery().locator(".wb-batch").first()).toContainText(`白色陶瓷杯，木纹背景 ${RUN}`, { timeout: 30_000 });
    await expect(gallery().locator(".wb-batch").first().locator("img")).toHaveCount(2, { timeout: 120_000 });
    await shot(page, "23-image-generated");
});

test("24 图片工作台：作品查看、下载原图、复用参数、做成视频", async () => {
    await gallery().locator(".wb-batch").first().locator("img").first().click();
    const viewer = page.getByRole("dialog").last();
    await expect(viewer.getByRole("button", { name: /下载原图/ })).toBeVisible();
    await shot(page, "24-image-viewer");
    const [download] = await Promise.all([page.waitForEvent("download"), viewer.getByRole("button", { name: /下载原图/ }).click()]);
    expect(download.suggestedFilename()).toBeTruthy();
    await viewer.getByRole("button", { name: "复用参数" }).click();
    await expect(promptBox()).toContainText(`白色陶瓷杯，木纹背景 ${RUN}`);
    await gallery().locator(".wb-batch").first().locator("img").first().click();
    await page.getByRole("dialog").last().getByRole("button", { name: "做成视频" }).click();
    await page.waitForURL(/\/toolbox\/video/);
    await expect(page.locator(".wb-ref-thumb, [class*=wb-ref]").filter({ has: page.locator("img") }).first()).toBeVisible({ timeout: 30_000 });
    await shot(page, "24-make-video");
});

test("25 视频工作台：首帧 + 描述 + 时长/画幅 → 生成 → 作品可播放", async () => {
    // 刚从图片页跳过来，视频页挂载完成前填的内容会丢；填完确认留住了再往下走
    await expect(async () => {
        await promptBox().fill(`杯子缓慢旋转展示 ${RUN}`);
        await page.waitForTimeout(400);
        await expect(promptBox()).toContainText(`杯子缓慢旋转展示 ${RUN}`, { timeout: 500 });
    }).toPass({ timeout: 20_000 });
    const spec = page.getByRole("region", { name: "模型与规格" });
    await spec.getByRole("radiogroup", { name: "画幅" }).getByRole("radio", { name: /^9:16/ }).click();
    await spec.getByRole("combobox", { name: "时长" }).click();
    await selectOption(/^5 秒|^4 秒|^8 秒|^10 秒/);
    await spec.getByRole("radiogroup", { name: "清晰度" }).getByRole("radio", { name: /720p/ }).click().catch(() => undefined);
    await expect(page.locator(".wb-submit")).toBeEnabled();
    await shot(page, "25-video-ready");
    await page.locator(".wb-submit").click();
    await expect(gallery().locator(".wb-batch").first()).toContainText(`杯子缓慢旋转展示 ${RUN}`, { timeout: 30_000 });
    await expect(gallery().locator(".wb-batch").first().locator("video, img").first()).toBeVisible({ timeout: 150_000 });
    await expect(gallery().locator(".wb-batch").first()).not.toContainText(/进行中|排队/, { timeout: 150_000 });
    await shot(page, "25-video-generated");
});

test("26 工作台作品列表：筛选（全部/进行中/已完成/失败）、搜索、刷新", async () => {
    if (!/\/toolbox\//.test(page.url())) await page.goto("/yingce-canvas/toolbox/video");
    await expect(gallery().locator(".wb-batch").first()).toBeVisible({ timeout: 30_000 });
    // 右上角「生成完成」通知会盖住筛选条，先关掉
    for (const close of await page.locator(".ant-notification-notice-close").all()) await close.click().catch(() => undefined);
    const tabs = gallery().getByRole("radiogroup", { name: "按状态筛选" });
    for (const tab of ["已完成", "失败", "进行中", "全部"]) {
        await tabs.getByRole("radio", { name: new RegExp(`^${tab}`) }).dispatchEvent("click"); // 新的「生成完成」通知可能还会弹出来盖住
        await expect(tabs.getByRole("radio", { name: new RegExp(`^${tab}`) })).toHaveAttribute("aria-checked", "true");
        await page.waitForTimeout(300);
    }
    await gallery().getByRole("textbox", { name: "搜索作品" }).fill("杯子缓慢旋转展示");
    await expect(gallery().locator(".wb-batch").first()).toContainText("杯子缓慢旋转展示");
    await gallery().getByRole("textbox", { name: "搜索作品" }).fill("不存在的作品关键字zzz");
    await expect(gallery().locator(".wb-batch")).toHaveCount(0);
    await gallery().getByRole("textbox", { name: "搜索作品" }).fill("");
    await gallery().getByRole("button", { name: "刷新作品列表" }).dispatchEvent("click");
    await expect(gallery().locator(".wb-batch").first()).toBeVisible();
    await shot(page, "26-workbench-gallery");
});

test("27 工作台：站长关闭后用户侧隐藏入口并提示「暂未开放」，再打开恢复", async () => {
    const at = await adminToken();
    expect((await api("PATCH", "/yingce-canvas/api/admin/settings/features", at, { imageWorkbenchEnabled: false })).status).toBe(200);
    await page.goto("/yingce-canvas/toolbox/image");
    await expect(page.getByText("生图暂未开放")).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("link", { name: "图片生成" })).toHaveCount(0);
    await shot(page, "27-workbench-closed");
    expect((await api("PATCH", "/yingce-canvas/api/admin/settings/features", at, { imageWorkbenchEnabled: true })).status).toBe(200);
    await page.reload();
    await expect(page.getByRole("complementary", { name: "图片创作面板" })).toBeVisible({ timeout: 30_000 });
    await expect(page.locator(".wb-submit")).toBeVisible();
});

// ───────────── 素材解析 ─────────────
type ParseAdmin = { settings: Record<string, unknown> & { enabled: boolean; endpoint: string; rules: Array<{ id: string; state: string }> } };
async function saveParser(enabled: boolean) {
    const at = await adminToken();
    const cur = await api<ParseAdmin>("GET", "/yingce-canvas/api/admin/workbench/media-parse", at);
    expect(cur.status, JSON.stringify(cur.json)).toBe(200);
    const settings = { ...cur.json.data!.settings, enabled, endpoint: `http://127.0.0.1:${PARSE_PORT}` };
    const res = await api("PUT", "/yingce-canvas/api/admin/workbench/media-parse", at, { settings, apiKey: "hc11-test-key", clearKey: false });
    expect(res.status, JSON.stringify(res.json)).toBe(200);
}

function startFakeParser() {
    if (parseServer) return;
    parseServer = http.createServer((req, res) => {
        res.setHeader("content-type", "application/json");
        if (req.url === "/api/health") return void res.end(JSON.stringify({ status: "ok" }));
        let body = "";
        req.on("data", (chunk) => (body += chunk));
        req.on("end", () => {
            parseCalls += 1;
            const link = (JSON.parse(body || "{}") as { url?: string }).url || "";
            if (req.headers.authorization !== "Bearer hc11-test-key") return void res.end(JSON.stringify({ retcode: 401, succ: false, error_code: "UNAUTHORIZED" }));
            if (link.includes("deleted")) return void res.end(JSON.stringify({ retcode: 404, succ: false, error_code: "MEDIA_DELETED_OR_PRIVATE" }));
            res.end(
                JSON.stringify({
                    retcode: 200,
                    succ: true,
                    data: {
                        platform: "抖音",
                        title: `HC-11 解析样例 ${RUN}`,
                        desc: "海边日落的延时摄影",
                        cover_url: `http://${MEDIA_HOST}/cover.png`,
                        video_url: `http://${MEDIA_HOST}/video.mp4`,
                        image_list: [`http://${MEDIA_HOST}/img-1.png`],
                        author: { nickname: "花花测试作者", author_id: 10086 },
                    },
                }),
            );
        });
    });
    parseServer.listen(PARSE_PORT, "127.0.0.1");
}

test("28 素材解析：站长未开启时侧栏没有入口、页面提示暂未开放", async () => {
    startFakeParser();
    await saveParser(false);
    await page.goto("/yingce-canvas/toolbox/media-parse");
    await expect(page.getByText("素材解析暂未开放")).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("link", { name: "素材解析" })).toHaveCount(0);
    await shot(page, "28-media-parse-closed");
});

test("29 素材解析：站长接入解析服务后，侧栏出现入口、展示支持平台", async () => {
    const at = await adminToken();
    const probe = await api("POST", "/yingce-canvas/api/admin/workbench/media-parse/test", at, { endpoint: `http://127.0.0.1:${PARSE_PORT}` });
    expect(probe.status, JSON.stringify(probe.json)).toBe(200);
    await saveParser(true);
    // 结果里的素材地址在浏览器里由脚本直接给图（容器内没有外网）
    await page.context().route(`http://${MEDIA_HOST}/**`, (route) => route.fulfill({ status: 200, contentType: route.request().url().endsWith(".mp4") ? "video/mp4" : "image/png", body: PNG }));
    await page.goto("/yingce-canvas/?conversation=new");
    // 创作首页也出现「素材解析」快捷入口
    await expect(page.getByRole("link", { name: /^素材解析 粘贴链接/ })).toBeVisible({ timeout: 30_000 });
    await page.getByRole("link", { name: "素材解析", exact: true }).click();
    await page.waitForURL(/\/toolbox\/media-parse/);
    await expect(page.getByRole("heading", { name: "素材解析" })).toBeVisible();
    await expect(page.getByRole("region", { name: "支持平台" })).toContainText("抖音");
    await shot(page, "29-media-parse-open");
});

test("30 素材解析：粘贴抖音分享文案 → 解析结果（标题、作者、素材）→ 花花下免费不扣积分", async () => {
    const before = parseCalls;
    const box = page.getByRole("textbox", { name: "作品分享链接或完整分享文案" });
    await box.fill(`7.43 复制打开抖音，看看【花花测试作者的作品】海边日落 https://v.douyin.com/hc11${RUN}/ 08/12`);
    await expect(page.locator(".mp-primary")).toHaveText(/免费解析|立即解析/);
    await page.locator(".mp-primary").click();
    const result = page.getByRole("region", { name: "解析结果" });
    await expect(result).toBeVisible({ timeout: 60_000 });
    await expect(result).toContainText(`HC-11 解析样例 ${RUN}`);
    await expect(result).toContainText("花花测试作者");
    expect(parseCalls).toBe(before + 1);
    await shot(page, "30-media-parse-result");
});

test("31 素材解析：作品已删除 → 可读失败原因、未扣积分；不支持的平台 → 提示", async () => {
    const box = page.getByRole("textbox", { name: "作品分享链接或完整分享文案" });
    await box.fill(`https://v.douyin.com/deleted${RUN}/`);
    await page.locator(".mp-primary").click();
    await expect(page.getByText(/作品已删除或无法公开访问/).first()).toBeVisible({ timeout: 60_000 });
    await shot(page, "31-media-parse-failed");
    await box.fill("https://unknown-platform.example.org/video/1");
    await page.locator(".mp-primary").click().catch(() => undefined);
    await expect(page.getByText(/暂不支持该平台|不支持/).first()).toBeVisible({ timeout: 30_000 });
    await shot(page, "31-media-parse-unsupported");
});

test("32 素材解析：平台目录（全部平台、搜索）", async () => {
    await page.getByRole("region", { name: "支持平台" }).getByRole("button", { name: /^全部 \d+ 个平台/ }).click();
    const dir = page.getByRole("dialog").last();
    await dir.getByRole("textbox", { name: "搜索平台" }).fill("小红书");
    await expect(dir).toContainText("小红书");
    await shot(page, "32-media-parse-directory");
    await dir.getByRole("button", { name: "关闭平台目录" }).click();
});

test("33 整个走查过程没有页面脚本错误", async () => {
    expect(errors).toEqual([]);
});
