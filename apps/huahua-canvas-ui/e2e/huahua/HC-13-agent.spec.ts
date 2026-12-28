// HC-13 画布 Agent 走查：对话、@节点、/技能、记忆、附件、审批与权限、额度检查、在画布上动手。
// 模型走 core-engine 内置演练网关（official_gateway_agent.go 按关键词回工具调用），不需要真实上游。
// 5 组互相独立、各用自己的账号，可以用 -g 单独跑，但不要并行：额度组会临时切换全站计费模式，会影响同时在跑的其他组。
// 额度组需要 core-engine 以 HUAHUA_ENABLE_POINTS_BILLING=true 启动（否则首月全开放，什么都不扣，该组自动跳过）。
import * as fs from "node:fs";
import * as path from "node:path";
import { expect, test, type Browser, type Page } from "playwright/test";
import { BASE, canvasIdFromUrl, openCanvasContext, serverCanvas, shot, toolboxToken, waitEditor, waitServer } from "./helpers";

type Result = { id: string; name: string; ok: boolean; note: string };
const RUN = Date.now().toString(36);

function recorder(page: Page, group: string) {
    const results: Result[] = [];
    const bad: string[] = [];
    page.on("response", (res) => {
        if (res.status() >= 400 && res.url().includes("/yingce-canvas/")) bad.push(`${res.status()} ${res.request().method()} ${new URL(res.url()).pathname}`);
    });
    const step = async (id: string, name: string, run: () => Promise<string | void>) => {
        let ok = true;
        let note = "";
        try {
            note = (await run()) || "";
        } catch (error) {
            ok = false;
            note = (error instanceof Error ? error.message : String(error)).split("\n").slice(0, 4).join(" ");
        }
        await shot(page, id).catch(() => undefined);
        results.push({ id, name, ok, note });
        console.log(`${ok ? "✅" : "❌"} ${id} ${name}${note ? `：${note}` : ""}`);
    };
    const finish = (errors: string[], allowed: RegExp[] = []) => {
        if (process.env.SHOT_DIR) fs.writeFileSync(path.join(process.env.SHOT_DIR, `HC-13-results-${group}.json`), JSON.stringify(results, null, 1));
        // 409：Agent 与画布自动保存同时改一张画布时的版本冲突，前端会重放本地改动后重试（上游的乐观并发约定）。
        allowed = [...allowed, /^409 PATCH .*\/operations$/];
        const unexpected = bad.filter((line) => !allowed.some((re) => re.test(line)));
        console.log("pageErrors", errors, "badResponses", unexpected);
        expect(results.filter((item) => !item.ok).map((item) => `${item.id} ${item.note}`)).toEqual([]);
        expect(errors).toEqual([]);
        expect(unexpected).toEqual([]);
    };
    return { step, finish };
}

const input = (page: Page) => page.getByLabel("Agent 输入");
const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name }).last();
const status = (page: Page) => page.locator(".agent-panel-status");
const panel = (page: Page) => page.getByLabel("Agent 工作台");

async function openAgent(page: Page) {
    if (await input(page).isVisible().catch(() => false)) return;
    await button(page, /^打开花花/).click();
    await input(page).waitFor();
}
async function say(page: Page, text: string, expected: RegExp = /已完成/, timeout = 40_000) {
    await input(page).click();
    await input(page).fill(text);
    await input(page).press("Enter");
    await expect(panel(page).getByText(text.slice(0, 24)).first()).toBeVisible();
    await page.waitForTimeout(700);
    await expect(status(page)).toHaveText(expected, { timeout });
}
async function approve(page: Page, timeout = 60_000) {
    await button(page, "同意执行").click();
    await expect(status(page)).toHaveText(/已完成/, { timeout });
}
async function permission(page: Page, label: string) {
    await button(page, /^执行权限/).click();
    await page.getByRole("menuitem", { name: label }).click();
    await expect(button(page, new RegExp(`执行权限：${label}`))).toBeVisible();
}
async function newCanvas(browser: Browser, account: string) {
    const opened = await openCanvasContext(browser, { username: `hc13_${account}_${RUN}`, password: "E2e-pass-2026", displayName: "花花测试员" });
    const rec = recorder(opened.page, account);
    await opened.page.getByRole("button", { name: "新建画布" }).first().click();
    await waitEditor(opened.page);
    return { ...opened, ...rec };
}
async function settings(page: Page, section?: RegExp) {
    await panel(page).getByRole("button", { name: "更多", exact: true }).click();
    await page.getByRole("menuitem", { name: "Agent 设置" }).click();
    if (section) await panel(page).getByRole("button", { name: section }).click();
}
async function leaveSettings(page: Page) {
    for (const name of ["返回设置", "返回对话"]) {
        const back = page.getByRole("button", { name });
        if (await back.isVisible().catch(() => false)) await back.click();
    }
    await input(page).waitFor();
}

test("HC-13 一组：对话与动手（A01–A12）", async ({ browser }) => {
    const { context, page, errors, step, finish } = await newCanvas(browser, "chat");
    const id = canvasIdFromUrl(page);
    const count = async () => (await serverCanvas(page, id))?.nodes.length ?? 0;
    await step("A01", "打开 / 收起 Agent（悬浮形象、Ctrl+J）", async () => {
        await openAgent(page);
        await button(page, "收起 Agent").click();
        await expect(input(page)).toBeHidden();
        await page.keyboard.press("Control+j");
        await expect(input(page)).toBeVisible();
        await expect(panel(page)).toContainText("花花画布");
        await expect(panel(page)).not.toContainText("影策");
    });
    await step("A02", "未保存过的新画布直接对话，流式回复", async () => {
        await say(page, "你好，介绍一下你自己");
        await expect(panel(page)).toContainText("演练回复");
    });
    await step("A03", "读取画布", async () => {
        await say(page, "看看画布上有什么");
        await expect(panel(page)).toContainText("已读取画布清单");
    });
    await step("A04", "请求审批：同意后写入画布", async () => {
        await say(page, "在画布上加一张便签，写「雨夜城门」", /等待审批/);
        expect(await count()).toBe(0);
        await approve(page);
        const canvas = await waitServer(page, id, (c) => c.nodes.length === 1);
        expect(JSON.stringify(canvas.nodes[0])).toContain("雨夜城门");
        return `落库 ${canvas.nodes[0].title}`;
    });
    await step("A05", "请求审批：填写理由后拒绝，不写入", async () => {
        await say(page, "在画布上加一张便签，写「不要这张」", /等待审批/);
        await button(page, "填写拒绝理由（可选）").click();
        await panel(page).getByRole("textbox").first().fill("先不加");
        await button(page, "暂不执行").click();
        await expect(status(page)).not.toHaveText(/等待审批|处理中|运行/, { timeout: 30_000 });
        expect(await count()).toBe(1);
        return (await status(page).innerText()).trim();
    });
    await step("A06", "自动执行：不弹审批直接写入", async () => {
        await permission(page, "自动执行");
        await say(page, "在画布上加一张便签，写「自动写入」");
        await waitServer(page, id, (c) => c.nodes.length === 2);
    });
    await step("A07", "撤销 Agent 的一步写入", async () => {
        await panel(page).getByRole("button", { name: /画布内容已保存/ }).last().click();
        await button(page, "撤销本次画布写入").click();
        await waitServer(page, id, (c) => c.nodes.length === 1);
    });
    await step("A08", "只读：不能写画布", async () => {
        await permission(page, "只读");
        await say(page, "在画布上加一张便签，写「只读不该写」");
        expect(await count()).toBe(1);
    });
    await step("A09", "创建分镜脚本", async () => {
        await permission(page, "请求审批");
        await say(page, "做一个分镜表「城门」", /等待审批/);
        await approve(page);
        const canvas = await waitServer(page, id, (c) => c.nodes.some((node) => node.type === "script"));
        return `${canvas.nodes.length} 个节点`;
    });
    await step("A10", "整理节点位置", async () => {
        await say(page, "把节点整理一下", /等待审批|已完成/);
        if (/等待审批/.test(await status(page).innerText())) await approve(page);
        await expect(panel(page)).toContainText(/整理/);
    });
    await step("A11", "Agent 提问：选项卡回答后续轮", async () => {
        await say(page, "先问我想要哪种风格", /等待回答/);
        await panel(page).getByRole("button", { name: /国风水墨/ }).click();
        const next = button(page, "继续");
        if (await next.isVisible().catch(() => false)) await next.click();
        await expect(status(page)).toHaveText(/已完成/, { timeout: 30_000 });
        await expect(panel(page)).not.toContainText("ask_user");
    });
    await step("A12", "任务清单：确认计划后显示清单", async () => {
        await say(page, "列个计划", /等待审批|已完成/);
        if (/等待审批/.test(await status(page).innerText())) await approve(page);
        await expect(panel(page)).toContainText("整理故事梗概");
    });
    finish(errors);
    await context.close();
});

test("HC-13 二组：媒体生成、附件、引用（B01–B08）", async ({ browser }) => {
    const { context, page, errors, step, finish } = await newCanvas(browser, "media");
    const id = canvasIdFromUrl(page);
    await openAgent(page);
    await step("B01", "生成图片：审批卡 → 同意 → 回写图片节点", async () => {
        await say(page, "生成一张图：「雨夜城门，灯笼」", /等待审批/);
        await approve(page);
        const canvas = await waitServer(page, id, (c) => c.nodes.some((n) => n.type === "image" && n.metadata?.storageKey));
        return `${canvas.nodes.length} 个节点`;
    });
    await step("B08", "图片节点「镜头 → 生成预演台」：Agent 看图后建世界引擎场景（HC-16 A5 复测）", async () => {
        await page.locator('[data-node-kind="image"]').first().click();
        await page.waitForTimeout(600);
        await page.getByRole("toolbar", { name: "节点快捷工具" }).getByRole("button", { name: "镜头" }).click();
        await page.getByRole("menuitem", { name: /预演台/ }).dispatchEvent("click");
        await expect(panel(page).getByText("根据此图生成世界引擎场景").first()).toBeVisible();
        await expect(status(page)).toHaveText(/等待审批/, { timeout: 40_000 });
        await expect(panel(page)).not.toContainText("没有配置支持图片输入");
        await approve(page);
        await expect(panel(page)).toContainText("世界引擎场景已创建");
    });
    await step("B02", "审批卡里改规格（16:9）再同意", async () => {
        await say(page, "再生成一张图：「清晨官道」", /等待审批/);
        await panel(page).getByRole("button", { name: "16:9" }).click();
        await approve(page);
        const canvas = await waitServer(page, id, (c) => c.nodes.filter((n) => n.type === "image" && n.metadata?.storageKey).length === 2);
        const wide = canvas.nodes.filter((n) => n.type === "image").some((n) => /16:9|1824x1024|1536x/.test(JSON.stringify(n.metadata)));
        expect(wide).toBe(true);
    });
    await step("B03", "生成视频：审批 → 回写视频节点", async () => {
        await say(page, "生成一段视频：「雨夜城门，推镜」", /等待审批/);
        await approve(page);
        await waitServer(page, id, (c) => c.nodes.some((n) => n.type === "video" && n.metadata?.storageKey));
    });
    await step("B04", "附件：上传图片随消息发给看图模型", async () => {
        await button(page, /^添加图片、素材或引用/).click();
        const chooser = page.waitForEvent("filechooser");
        await page.getByText("上传图片", { exact: true }).last().click();
        const png = Buffer.from(await page.evaluate(() => {
            const c = document.createElement("canvas");
            c.width = c.height = 64;
            const g = c.getContext("2d")!;
            g.fillStyle = "#1f56b8";
            g.fillRect(0, 0, 64, 64);
            return c.toDataURL("image/png").split(",")[1];
        }), "base64");
        await (await chooser).setFiles({ name: "参考图.png", mimeType: "image/png", buffer: png });
        await expect(page.getByLabel(/^附件 1 个/)).toBeVisible();
        await page.waitForTimeout(1500);
        await say(page, "看图，说说图里有什么");
        await expect(panel(page)).toContainText(/已查看|查看|图片/);
    });
    await step("B05", "@ 引用画布节点", async () => {
        await input(page).click();
        await page.keyboard.type("@");
        await expect(page.getByText(/Agent 生成/).last()).toBeVisible();
        await shot(page, "B05-menu");
        await page.keyboard.press("Enter");
        await page.keyboard.type(" 讲讲这个节点");
        await page.keyboard.press("Enter");
        await page.waitForTimeout(700);
        await expect(status(page)).toHaveText(/已完成/, { timeout: 30_000 });
    });
    // 要求带 data-node-id：节点标题栏也有 data-node-kind，世界引擎节点的标题栏不会被 :not 排除
    await step("B06", "选中节点随消息带上，可去掉", async () => {
        await page.locator('[data-node-id][data-node-kind="video"]:not([data-node-id^="previs-"])').first().click({ position: { x: 40, y: 200 } });
        await expect(panel(page).getByText(/已选 1 个节点/)).toBeVisible();
        await button(page, "这条消息不带选中的节点").click();
    });
    await step("B07", "从素材库选择附件（打开选择器）", async () => {
        await button(page, /^添加图片、素材或引用/).click();
        await page.getByText("从素材库选择", { exact: true }).last().click();
        await expect(page.getByRole("dialog").last()).toBeVisible();
        await page.waitForTimeout(800);
        await shot(page, "B07-picker");
        await page.keyboard.press("Escape");
    });
    finish(errors);
    await context.close();
});

test("HC-13 三组：技能、记忆、偏好、设置（C01–C10）", async ({ browser }) => {
    const { context, page, errors, step, finish } = await newCanvas(browser, "settings");
    await openAgent(page);
    await step("C01", "长期偏好：没保存过的画布也能存画布级偏好", async () => {
        await settings(page, /长期偏好/);
        await button(page, "画布").click();
        await panel(page).getByRole("textbox").first().fill("每次先给结论");
        await button(page, "保存").click();
        await expect(panel(page).getByText("修订 1")).toBeVisible();
        await leaveSettings(page);
    });
    await step("C02", "技能商店：加入并固定到本对话", async () => {
        await button(page, /^打开 Skills 技能库/).click();
        const dialog = page.getByRole("dialog").last();
        await expect(dialog).toContainText("花花短剧制作工作流");
        await expect(dialog).not.toContainText("影策");
        await dialog.getByRole("button", { name: "加入" }).first().click();
        await expect(dialog.getByRole("button", { name: /固定/ }).first()).toBeVisible();
        const pin = dialog.getByRole("button", { name: "固定", exact: true }).first();
        if (await pin.isVisible().catch(() => false)) await pin.click();
        await shot(page, "C02-store");
        await page.keyboard.press("Escape");
    });
    await step("C03", "/ 引用技能并发送", async () => {
        await input(page).click();
        await page.keyboard.type("/");
        await expect(page.getByText(/花花短剧制作工作流/).last()).toBeVisible();
        await shot(page, "C03-menu");
        await page.keyboard.press("Enter");
        await page.keyboard.type(" 帮我想个开场");
        await page.keyboard.press("Enter");
        await page.waitForTimeout(700);
        await expect(status(page)).toHaveText(/已完成/, { timeout: 30_000 });
    });
    await step("C04", "记忆：让 Agent 记住 → 设置里可见 → 撤销", async () => {
        await say(page, "记住「我喜欢写实电影感」");
        await expect(panel(page)).toContainText("长期记忆已更新");
        await settings(page, /个人记忆/);
        await expect(panel(page)).toContainText("我喜欢写实电影感");
        await shot(page, "C04-memory");
        await leaveSettings(page);
        await button(page, "撤销这次记忆修改").click();
        await expect(panel(page)).toContainText(/已撤销/);
    });
    await step("C05", "记忆：手动添加", async () => {
        await settings(page, /个人记忆/);
        await button(page, "添加记忆").click();
        const dialog = page.getByRole("dialog").last();
        await dialog.getByRole("button", { name: /添加/ }).last().click();
        await dialog.getByRole("textbox").last().fill("竖屏优先");
        await dialog.getByRole("button", { name: "保存" }).click();
        await expect(panel(page)).toContainText("竖屏优先");
        await leaveSettings(page);
    });
    await step("C06", "推理强度、对话模型切换", async () => {
        await button(page, /^选择文本模型/).click();
        await page.waitForTimeout(500);
        await shot(page, "C06-models");
        await page.getByText(/DeepSeek V3/).last().click();
        await page.getByText("deepseek-v3", { exact: true }).or(page.getByText("deepseek-chat", { exact: true })).last().click();
        await button(page, /^选择推理强度/).click();
        await page.waitForTimeout(300);
        await page.keyboard.press("Escape");
        await say(page, "换个模型回答我");
        await expect(panel(page)).toContainText(/演练回复 · deepseek/);
    });
    await step("C07", "上下文用量明细", async () => {
        await page.getByRole("button", { name: /^上下文已用/ }).click();
        await page.waitForTimeout(400);
        await shot(page, "C07-usage");
        await page.keyboard.press("Escape");
    });
    await step("C08", "设置：上下文范围、助手形象", async () => {
        await settings(page, /^上下文/);
        await expect(panel(page)).toContainText("画布节点目录");
        await button(page, "返回设置").click();
        await panel(page).getByRole("button", { name: /Agent 小人/ }).click();
        await panel(page).getByRole("button", { name: /动态球/ }).click();
        await page.waitForTimeout(500);
        await shot(page, "C08-avatar");
        await panel(page).getByRole("button", { name: /跟随站点/ }).click();
        await leaveSettings(page);
    });
    await step("C09", "工具与连接：MCP 连接列表与市场", async () => {
        await settings(page, /工具与连接/);
        await button(page, "浏览 MCP 市场").click();
        await page.waitForTimeout(800);
        await leaveSettings(page);
    });
    await step("C10", "画布外（画布列表页）的页面助手", async () => {
        await page.goto("/yingce-canvas/canvas");
        await page.getByRole("button", { name: "新建画布" }).first().waitFor();
        await openAgent(page);
        await say(page, "你好，这页能做什么");
    });
    finish(errors);
    await context.close();
});

test("HC-13 四组：停止、排队、插话、历史、恢复（D01–D08）", async ({ browser }) => {
    const { context, page, errors, step, finish } = await newCanvas(browser, "flow");
    await openAgent(page);
    const long = "写长一点的故事";
    await step("D01", "停止本轮", async () => {
        await input(page).fill(long);
        await input(page).press("Enter");
        await expect(panel(page)).toContainText("雨夜，城门缓缓合上", { timeout: 20_000 });
        await button(page, "停止本轮").click();
        await expect(status(page)).toHaveText(/停止|取消/, { timeout: 20_000 });
        return (await status(page).innerText()).trim();
    });
    await step("D02", "运行中排队，本轮结束后自动发送", async () => {
        await input(page).fill(long);
        await input(page).press("Enter");
        await button(page, "停止本轮").waitFor();
        await input(page).fill("排队的第二句");
        await input(page).press("Enter");
        await expect(panel(page)).toContainText("排队 1 条");
        await shot(page, "D02-queued");
        await expect(panel(page)).toContainText("收到：排队的第二句", { timeout: 60_000 });
        await expect(status(page)).toHaveText(/已完成/, { timeout: 30_000 });
    });
    await step("D03", "排队消息移出", async () => {
        await input(page).fill("写长一点、很长的故事"); // 这一轮要撑到 D04 插话
        await input(page).press("Enter");
        await button(page, "停止本轮").waitFor();
        await input(page).fill("这句要移出");
        await input(page).press("Enter");
        await button(page, "移出队列").click();
        await expect(panel(page)).not.toContainText("这句要移出");
    });
    await step("D04", "运行中插话（Ctrl+Enter）", async () => {
        await input(page).fill("插一句：主角改名阿福");
        await input(page).press("Control+Enter");
        await expect(panel(page).getByText("插一句：主角改名阿福").first()).toBeVisible();
        await expect(status(page)).toHaveText(/已完成/, { timeout: 60_000 });
        await expect(panel(page)).toContainText("收到：【用户插话】插一句：主角改名阿福");
    });
    await step("D05", "刷新页面后对话恢复", async () => {
        await page.reload();
        await waitEditor(page);
        await openAgent(page);
        await expect(panel(page)).toContainText("插一句：主角改名阿福", { timeout: 20_000 });
    });
    await step("D06", "审批等待中刷新，仍可同意", async () => {
        await say(page, "在画布上加一张便签，写「刷新后批准」", /等待审批/);
        await page.reload();
        await waitEditor(page);
        await openAgent(page);
        await expect(status(page)).toHaveText(/等待审批/, { timeout: 20_000 });
        await approve(page);
        await waitServer(page, canvasIdFromUrl(page), (c) => c.nodes.length === 1);
    });
    await step("D07", "新建对话、历史搜索、切换、删除", async () => {
        await button(page, "新建对话").click();
        await say(page, "第二个对话");
        await button(page, /^历史对话/).click();
        await expect(page.getByLabel(/^2 个对话/)).toBeVisible();
        await shot(page, "D07-history");
        await page.getByLabel("搜索标题或摘要").fill("第二个");
        await expect(page.getByLabel(/^1 个对话/)).toBeVisible();
        await page.getByLabel("搜索标题或摘要").fill("");
        await page.getByRole("button", { name: "删除对话 第二个对话" }).click();
        await page.getByRole("button", { name: /^删\s?除$/ }).last().click();
        // 删掉的是当前对话：回到空白新对话，历史里只剩另一段。
        await button(page, /^历史对话/).click();
        await expect(page.getByLabel(/^1 个对话/)).toBeVisible();
        await button(page, "返回对话").click();
    });
    await step("D08", "浮动 / 停靠、导出调试记录", async () => {
        await panel(page).getByRole("button", { name: "更多", exact: true }).click();
        const dock = page.getByRole("menuitem", { name: /改为浮动窗口|停靠到画布右侧/ });
        await dock.click();
        await page.waitForTimeout(500);
        await shot(page, "D08-float");
        await button(page, /^历史对话/).click();
        await page.locator(".canvas-agent-history-open").first().click();
        await expect(panel(page)).toContainText("雨夜", { timeout: 20_000 });
        await panel(page).getByRole("button", { name: "更多", exact: true }).click();
        const download = page.waitForEvent("download", { timeout: 20_000 });
        await page.getByRole("menuitem", { name: /导出调试记录/ }).click();
        return (await download).suggestedFilename();
    });
    finish(errors);
    await context.close();
});

test("HC-13 五组：额度检查（E01–E03）", async ({ browser }) => {
    const admin = { username: "zhanzhang", password: "Admin-pass-2026", displayName: "站长" };
    const post = (url: string, body: unknown, token = "", method = "POST") => fetch(BASE + url, { method, headers: { "content-type": "application/json", ...(token ? { authorization: `Bearer ${token}` } : {}) }, body: JSON.stringify(body) });
    await post("/api/v1/auth/admin-setup", admin).catch(() => undefined);
    const adminToken = await toolboxToken(admin);
    expect((await post("/api/v1/portal/admin/yingce/pricing", { billingMode: "enforced" }, adminToken, "PUT")).status).toBe(200);
    try {
        const { context, page, errors, step, finish } = await newCanvas(browser, "credits");
        const id = canvasIdFromUrl(page);
        const wallet = () => page.evaluate(async () => (await (await fetch("/yingce-canvas/api/wallet", { cache: "no-store" })).json()).data) as Promise<{ account: { availableMicrocredits: number }; huahua: { billingEnabled: boolean } }>;
        const points = async () => (await wallet()).account.availableMicrocredits / 1_000_000;
        test.skip(!(await wallet()).huahua.billingEnabled, "core-engine 没有打开积分计费（HUAHUA_ENABLE_POINTS_BILLING=true）");
        await openAgent(page);
        const budget = async (value: string) => {
            await settings(page, /预算/);
            await panel(page).getByLabel(/积分上限/).fill(value);
            await shot(page, `E-budget-${value}`);
            await leaveSettings(page);
        };
        await step("E01", "Agent 生图按花花报价扣费", async () => {
            const before = await points();
            await say(page, "生成一张图：「扣费测试」", /等待审批/);
            await approve(page);
            await page.waitForTimeout(1500);
            const after = await points();
            expect(after).toBeLessThan(before);
            await expect(page.getByRole("button", { name: "打开积分中心" })).toContainText(String(Math.floor(after)));
            return `${before} → ${after}`;
        });
        await step("E02", "超过「每轮积分上限」：审批前拦下，不扣图片费用", async () => {
            await budget("7");
            const nodes = (await serverCanvas(page, id))!.nodes.length;
            await say(page, "再生成一张图：「超上限」", /异常|失败/);
            await expect(panel(page)).toContainText(/超过本轮 Agent 积分上限/);
            expect((await serverCanvas(page, id))!.nodes.length).toBe(nodes);
        });
        await step("E03", "余额不足：审批里改高规格后同意，提示去充值，不提交", async () => {
            await budget("5000");
            const before = await points();
            const nodes = (await serverCanvas(page, id))!.nodes.length;
            await say(page, "生成一段视频：「余额不够」", /等待审批/);
            await panel(page).getByRole("button", { name: "2160P" }).click();
            await panel(page).getByRole("spinbutton").fill("15");
            await page.keyboard.press("Tab");
            await button(page, "同意执行").click();
            await expect(page.getByText(/花花积分不足.*充值中心/).first()).toBeVisible();
            const canvas = await serverCanvas(page, id);
            expect(canvas!.nodes.some((node) => node.type === "video" && node.metadata?.storageKey)).toBe(false);
            expect(before - (await points())).toBeLessThan(12);
            return `可用 ${await points()} 积分，视频未提交（画布节点 ${nodes} → ${canvas!.nodes.length}，仅草稿）`;
        });
        finish(errors, [/^402 POST .*\/approvals\/.*\/decision$/]);
        await context.close();
    } finally {
        await post("/api/v1/portal/admin/yingce/pricing", { billingMode: "sandbox_free_prod_paid" }, adminToken, "PUT");
    }
});
