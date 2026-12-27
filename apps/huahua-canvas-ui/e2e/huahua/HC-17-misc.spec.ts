// HC-17 走查：团队页、电商模块、设置页各分页、站长可见的「画布运维」。
// 编号与 docs/huahua-canvas/reports/HC-17.md 的功能清单一致。环境见本目录 README.md。
import * as fs from "node:fs";
import * as path from "node:path";
import { deflateSync } from "node:zlib";
import { expect, test, type Browser, type Page } from "playwright/test";
import { BASE, openCanvasContext, shot, toolboxToken, USER, USER2 } from "./helpers";

const ADMIN = { username: process.env.ADMIN_USER || "zhanzhang", password: process.env.ADMIN_PASS || "Zz-pass-2026", displayName: "站长" };
const APP = "/yingce-canvas";
const API = `${APP}/api`;
const JSON_HEADERS = { "content-type": "application/json" };

type Result = { id: string; name: string; note: string };

/** 每组一个记录器：逐项执行、截图，失败的继续往下走，最后统一断言。 */
function recorder(group: string) {
    const ok: Result[] = [];
    const failed: Result[] = [];
    return {
        async item(page: Page, id: string, name: string, run: () => Promise<string | void>) {
            try {
                const note = (await run()) || "";
                ok.push({ id, name, note });
                console.log(`✅ ${id} ${name}${note ? `：${note}` : ""}`);
            } catch (error) {
                const note = String(error instanceof Error ? error.message : error).slice(0, 400);
                failed.push({ id, name, note });
                console.log(`❌ ${id} ${name}：${note}`);
            }
            await shot(page, `${id}`);
        },
        finish() {
            if (process.env.SHOT_DIR) fs.writeFileSync(path.join(process.env.SHOT_DIR, `results-${group}.json`), JSON.stringify({ ok, failed }, null, 2));
            expect(failed, JSON.stringify(failed, null, 2)).toEqual([]);
        },
    };
}

/** 站长账号：没有时用本机的首次站长设置接口建立。 */
async function adminToken() {
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) });
    return toolboxToken(ADMIN);
}

/** 记录页面报错与画布接口的 4xx/5xx。 */
function watch(page: Page) {
    const problems: string[] = [];
    page.on("pageerror", (error) => problems.push(`pageerror ${error.message}`));
    page.on("response", (response) => {
        if (response.status() >= 400 && response.url().includes(`${API}/`)) problems.push(`${response.status()} ${response.request().method()} ${response.url().replace(BASE, "")}`);
    });
    return problems;
}

async function open(page: Page, route: string) {
    await page.goto(`${APP}${route}`);
    await page.waitForLoadState("networkidle").catch(() => undefined);
}

const callApi = (page: Page, method: string, route: string, body?: unknown) =>
    page.evaluate(
        async ([m, r, b]) => {
            const res = await fetch(r as string, { method: m as string, headers: { "content-type": "application/json" }, body: b === null ? undefined : JSON.stringify(b) });
            return { status: res.status, body: (await res.json().catch(() => null)) as { code?: number; msg?: string; data?: any } | null };
        },
        [method, `${API}${route}`, body ?? null] as const,
    );

/** 800×800 的纯色商品图（不依赖外部文件）。 */
function productPng(): Buffer {
    const size = 800;
    const raw = Buffer.alloc((size * 3 + 1) * size);
    for (let y = 0; y < size; y++) {
        for (let x = 0; x < size; x++) {
            const inside = x > 280 && x < 520 && y > 200 && y < 640;
            const at = y * (size * 3 + 1) + 1 + x * 3;
            raw.set(inside ? [192, 88, 47] : [243, 239, 232], at);
        }
    }
    const crcTable = Array.from({ length: 256 }, (_, n) => {
        let c = n;
        for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
        return c >>> 0;
    });
    const chunk = (type: string, data: Buffer) => {
        const body = Buffer.concat([Buffer.from(type), data]);
        let crc = 0xffffffff;
        for (const byte of body) crc = crcTable[(crc ^ byte) & 255] ^ (crc >>> 8);
        const head = Buffer.alloc(4);
        head.writeUInt32BE(data.length);
        const tail = Buffer.alloc(4);
        tail.writeUInt32BE((crc ^ 0xffffffff) >>> 0);
        return Buffer.concat([head, body, tail]);
    };
    const header = Buffer.alloc(13);
    header.writeUInt32BE(size, 0);
    header.writeUInt32BE(size, 4);
    header.set([8, 2, 0, 0, 0], 8);
    return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", header), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

test("HC-17 T 团队页", async ({ browser }) => {
    const token = await toolboxToken(USER);
    const auth = { ...JSON_HEADERS, authorization: `Bearer ${token}` };
    const { context, page } = await openCanvasContext(browser, USER);
    const problems = watch(page);
    const { item, finish } = recorder("team");
    const teams = async () => ((await callApi(page, "GET", "/teams")).body?.data ?? []) as Array<{ id: string; name: string; huahuaRole?: string }>;
    if (!(await teams()).length) await fetch(`${BASE}/api/v1/teams/create`, { method: "POST", headers: auth, body: JSON.stringify({ name: "星河工作室" }) });
    const team = (await teams())[0];

    await item(page, "T01", "团队列表：工具箱团队自动出现，角色为所有者", async () => {
        await open(page, "/teams");
        await expect(page.locator("main").getByText(team.name).first()).toBeVisible();
        await expect(page.locator("main").getByText("所有者").first()).toBeVisible();
        await expect(page.getByRole("button", { name: "在工具箱创建或加入团队" }).first()).toBeVisible();
        return team.name;
    });
    await item(page, "T02", "进入团队空间：团队画布列表，新建团队画布", async () => {
        await open(page, `/teams/${team.id}`);
        await expect(page).toHaveURL(new RegExp(`/teams/${team.id}/canvas`));
        await page.getByRole("button", { name: "新建画布" }).first().click();
        await expect(page).toHaveURL(new RegExp(`/teams/${team.id}/canvas/[^/]+`), { timeout: 30_000 });
        await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 60_000 });
    });
    await item(page, "T03", "团队素材", async () => {
        await open(page, `/teams/${team.id}/assets`);
        await expect(page.getByRole("button", { name: "新增素材" })).toBeVisible();
    });
    await item(page, "T04", "团队创作", async () => {
        await open(page, `/teams/${team.id}/create`);
        await expect(page.getByRole("button", { name: /文本生成/ }).first()).toBeVisible();
    });
    await item(page, "T05", "成员：只读名单与角色，管理跳工具箱", async () => {
        await open(page, `/teams/${team.id}/members`);
        await expect(page.getByText(USER.username).first()).toBeVisible();
        await expect(page.getByRole("button", { name: "在工具箱管理团队" })).toBeVisible();
    });
    await item(page, "T06", "团队钱包：花花团队积分池", async () => {
        await open(page, `/teams/${team.id}/wallet`);
        await expect(page.getByText("团队积分池").first()).toBeVisible();
        await expect(page.getByRole("button", { name: "充值与额度管理" })).toBeVisible();
    });
    await item(page, "T07", "建团队、邀请接口在画布里关闭（403，指向工具箱）", async () => {
        for (const [method, route] of [["POST", "/teams"], ["POST", `/teams/${team.id}/invitations`]] as const) {
            const r = await callApi(page, method, route, { name: "x" });
            expect(r.status, route).toBe(403);
            expect(r.body?.msg).toContain("花花工具箱");
        }
    });
    await item(page, "T08", "团队外账号看不到该团队", async () => {
        const other = await openCanvasContext(browser, USER2);
        const r = await callApi(other.page, "GET", `/teams/${team.id}`);
        await other.context.close();
        expect([403, 404]).toContain(r.status);
        return String(r.status);
    });
    const unexpected = problems.filter((line) => !/ POST .*\/teams(\/[^/]+\/invitations)?$/.test(line));
    console.log("团队页异常", unexpected);
    expect(unexpected).toEqual([]);
    await context.close();
    finish();
});

test("HC-17 E 电商模块", async ({ browser }) => {
    test.setTimeout(240_000);
    const { context, page } = await openCanvasContext(browser, USER);
    const problems = watch(page);
    const { item, finish } = recorder("ecommerce");
    const product = { name: "product.png", mimeType: "image/png", buffer: productPng() };
    const confirm = async () => {
        const button = page.getByRole("button", { name: /^确认并(开始|策划)$/ });
        await button.waitFor({ timeout: 4_000 }).catch(() => undefined);
        if (await button.isVisible()) await button.click();
    };
    const doneText = (count: number) => page.getByText(`本轮 ${count} 张已全部完成`);

    await item(page, "E01", "侧栏入口与默认页", async () => {
        await open(page, "/create");
        await page.getByRole("link", { name: /电商/ }).first().click();
        await expect(page).toHaveURL(/\/ecommerce/);
        await expect(page.getByRole("complementary", { name: "电商创作面板" })).toBeVisible();
        await expect(page.locator("body")).not.toContainText(/影策|小夜/);
        await page.getByRole("button", { name: "新建项目" }).click();
    });
    await item(page, "E02", "六种创作场景切换", async () => {
        const group = page.getByRole("group", { name: "创作场景" });
        for (const name of ["白底图", "主副图", "产品套图", "详情图", "营销物料", "单图"]) {
            await group.getByRole("button", { name: new RegExp(`^${name}`) }).click();
            if (name !== "营销物料") continue;
            const dialog = page.getByRole("dialog", { name: "营销物料配置" });
            await expect(dialog).toBeVisible();
            await dialog.getByText("海报", { exact: true }).click();
            await page.keyboard.press("Escape");
            await expect(dialog).toBeHidden();
        }
    });
    await item(page, "E03", "上传商品图、填写描述、点选短语", async () => {
        await page.locator("main input[type=file]").first().setInputFiles(product);
        await expect(page.getByRole("button", { name: "移除第 1 张参考图" })).toBeVisible({ timeout: 20_000 });
        const text = page.locator("main textarea").first();
        await text.fill("陶瓷保温杯，外形简洁");
        await page.getByRole("button", { name: "原木桌面" }).click();
        await expect(text).toHaveValue(/陶瓷保温杯[\s\S]*原木桌面/);
    });
    await item(page, "E04", "平台与语言、图片模型、比例", async () => {
        await page.getByRole("button", { name: "淘宝 · 简体中文" }).click();
        await page.waitForTimeout(400);
        await page.keyboard.press("Escape");
        await page.getByRole("button", { name: "3:4", exact: true }).click();
        await page.getByRole("button", { name: "1:1", exact: true }).click();
        await expect(page.getByRole("button", { name: "选择图片模型" })).toBeEnabled();
    });
    await item(page, "E05", "开始创作 → 识别商品并推荐 4 套视觉方向", async () => {
        await page.getByRole("button", { name: "开始创作" }).click();
        await confirm();
        await expect(page.locator(".flylep-direction-card")).toHaveCount(4, { timeout: 60_000 });
    });
    await item(page, "E06", "风格库", async () => {
        await page.getByRole("button", { name: "打开风格库" }).click();
        const dialog = page.getByRole("dialog").last();
        await expect(dialog).toBeVisible();
        await expect(dialog).not.toContainText("小夜");
        await page.keyboard.press("Escape");
        await expect(dialog).toBeHidden();
    });
    await item(page, "E07", "选方向 → 自动策划 → 出图", async () => {
        await page.locator(".flylep-direction-card").first().click();
        await page.getByRole("button", { name: "按此风格生成" }).click();
        await expect(doneText(1)).toBeVisible({ timeout: 90_000 });
    });
    await item(page, "E08", "预览与下载单张", async () => {
        await page.getByRole("button", { name: "预览第 1 张图片" }).click();
        await page.waitForTimeout(800);
        await page.keyboard.press("Escape");
        const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "下载第 1 张" }).click()]);
        return download.suggestedFilename();
    });
    await item(page, "E09", "导出交付（压缩包）", async () => {
        const waiting = page.waitForEvent("download", { timeout: 30_000 });
        await page.getByRole("button", { name: /^导出全部/ }).click();
        const save = page.getByRole("dialog").getByRole("button", { name: /导出|下载/ }).last();
        await save.waitFor({ timeout: 3_000 }).catch(() => undefined);
        if (await save.isVisible()) await save.click();
        return (await waiting).suggestedFilename();
    });
    await item(page, "E10", "修改这张：打开单张 AI 编辑", async () => {
        await page.getByRole("button", { name: "修改这张" }).first().click();
        await expect(page.getByRole("region", { name: "单张图片 AI 编辑" })).toBeVisible();
        await page.getByRole("button", { name: "关闭图片编辑" }).click();
    });
    await item(page, "E11", "做成视频：带入商品视频", async () => {
        await page.getByRole("button", { name: "做成视频" }).first().click();
        await page.waitForTimeout(1_500);
        await expect(page.locator("main")).toContainText("视频");
        return page.url().replace(BASE, "");
    });
    await item(page, "E12", "商品视频面板", async () => {
        await open(page, "/ecommerce");
        await page.getByRole("navigation", { name: "创作类型" }).getByText("商品视频").click();
        await page.waitForTimeout(800);
        await expect(page.locator("main")).toContainText("视频");
    });
    console.log("电商异常", problems);
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

test("HC-17 F 电商模块：整套详情图与历史", async ({ browser }) => {
    test.setTimeout(240_000);
    const { context, page } = await openCanvasContext(browser, USER2);
    const problems = watch(page);
    const { item, finish } = recorder("ecommerce-detail");
    await item(page, "E13", "详情图 9 张：跳过选方向 → 直接策划 → 审阅方案", async () => {
        await open(page, "/ecommerce");
        await page.getByRole("button", { name: "新建项目" }).click();
        await page.getByRole("group", { name: "创作场景" }).getByRole("button", { name: /^详情图/ }).click();
        await page.locator("main input[type=file]").first().setInputFiles({ name: "product.png", mimeType: "image/png", buffer: productPng() });
        await expect(page.getByRole("button", { name: "移除第 1 张参考图" })).toBeVisible({ timeout: 20_000 });
        await page.locator("main textarea").first().fill("陶瓷保温杯，外形简洁");
        await page.getByRole("button", { name: "跳过选方向" }).click();
        await page.getByRole("button", { name: "确认并策划" }).click();
        await expect(page.getByText("审阅图片方案").first()).toBeVisible({ timeout: 60_000 });
        await expect(page.getByRole("region", { name: /^第 \d+ 张图片方案$/ })).toHaveCount(9);
    });
    await item(page, "E14", "确认方案 → 9 张全部出图", async () => {
        await page.getByRole("button", { name: /^按方案生成 9 张图片/ }).click();
        const again = page.getByRole("dialog").getByRole("button", { name: /^确认/ });
        await again.waitFor({ timeout: 2_000 }).catch(() => undefined);
        if (await again.isVisible()) await again.click();
        await expect(page.getByText("本轮 9 张已全部完成")).toBeVisible({ timeout: 120_000 });
    });
    await item(page, "E15", "整套导出 ZIP", async () => {
        const [download] = await Promise.all([page.waitForEvent("download", { timeout: 30_000 }), page.getByRole("button", { name: /^导出全部/ }).click()]);
        // 系统没设 UTF-8 区域时 Chromium 不认中文文件名，会退成 download；以 LC_ALL=C.UTF-8 运行时是「电商图片.zip」。这里校验内容。
        const zip = fs.readFileSync(await download.path());
        expect(zip.subarray(0, 2).toString()).toBe("PK");
        const entries = zip.toString("latin1").split("PK\x01\x02").length - 1;
        expect(entries).toBe(9);
        return `${download.suggestedFilename()}，${entries} 张，${zip.length} 字节`;
    });
    await item(page, "E16", "历史项目：列表与打开", async () => {
        await page.getByRole("button", { name: "历史项目" }).click();
        const history = page.getByRole("region", { name: "我的电商项目" });
        await expect(history).toBeVisible();
        await history.getByRole("button", { name: /^打开项目/ }).first().click();
        await expect(page).toHaveURL(/project=/);
    });
    console.log("电商异常", problems);
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

test("HC-17 S 设置页", async ({ browser }) => {
    const { context, page } = await openCanvasContext(browser, USER);
    const problems = watch(page);
    const { item, finish } = recorder("settings");
    const section = (key: string) => open(page, `/settings?section=${key}`);
    const content = page.locator(".settings-content");

    await item(page, "S01", "个人信息：头像可改，账号安全交给工具箱", async () => {
        await section("profile");
        await expect(content.getByText("账号由花花工具箱管理")).toBeVisible();
        await expect(content.getByText(/设置密码|更换邮箱|绑定手机/)).toHaveCount(0);
        await content.getByRole("button", { name: "更换头像" }).click();
        await expect(page.getByRole("dialog")).toBeVisible();
        await page.keyboard.press("Escape");
    });
    await item(page, "S02", "偏好设置：主题、语言切换", async () => {
        await section("preferences");
        await content.getByRole("button", { name: "深色" }).or(content.getByRole("radio", { name: "深色" })).first().click();
        await expect(page.locator("html")).toHaveClass(/dark/);
        await content.getByRole("button", { name: "浅色" }).or(content.getByRole("radio", { name: "浅色" })).first().click();
        await expect(page.locator("html")).not.toHaveClass(/dark/);
        await content.getByText("English").first().click();
        await expect(page.getByText("Preferences").first()).toBeVisible();
        await content.getByText("简体中文").first().click();
        await expect(page.getByText("偏好设置").first()).toBeVisible();
    });
    await item(page, "S03", "模型选择：四种能力的默认模型", async () => {
        await section("models");
        for (const name of ["默认生图模型", "默认视频模型"]) await expect(content.getByText(name)).toBeVisible();
        const second = content.getByRole("radio", { name: /jimeng-image-3\.0/ });
        await second.click();
        await page.reload();
        await expect(second).toBeVisible();
        await expect(second).toHaveAttribute("aria-checked", "true");
    });
    await item(page, "S04", "提示词模板：追加要求并保存", async () => {
        await section("prompts");
        await content.getByRole("button", { name: "追加要求" }).or(content.getByRole("radio", { name: "追加要求" })).or(content.getByText("追加要求", { exact: true })).first().click();
        const editor = content.locator("textarea, [contenteditable=true]").first();
        await editor.fill(`走查追加 ${Date.now()}`);
        await content.getByRole("button", { name: "保存更改" }).click();
        await expect(content.getByRole("button", { name: "保存更改" })).toBeDisabled({ timeout: 10_000 });
    });
    await item(page, "S05", "Agent 记忆：手动添加", async () => {
        await section("agent-memory");
        await content.getByRole("button", { name: /^(添加记忆|编辑)$/ }).first().click();
        const dialog = page.getByRole("dialog");
        await dialog.getByRole("button", { name: "添加一条" }).click();
        const note = `喜欢竖屏 ${Date.now()}`;
        await dialog.locator("textarea").last().fill(note);
        await dialog.getByRole("button", { name: "保存" }).click();
        await expect(content.getByText(note)).toBeVisible({ timeout: 10_000 });
    });
    await item(page, "S06", "反馈与建议：提交一条", async () => {
        await section("feedbacks");
        await content.getByRole("button", { name: "新建反馈" }).click();
        const dialog = page.getByRole("dialog");
        await expect(dialog).toBeVisible();
        const title = `走查反馈 ${Date.now()}`;
        await dialog.locator("input[type=text], input:not([type])").first().fill(title);
        await dialog.locator("textarea").first().fill("HC-17 走查：反馈提交是否正常，请忽略。");
        await dialog.getByRole("button", { name: /^提交/ }).last().click();
        await expect(dialog.getByText(title)).toBeVisible({ timeout: 10_000 });
        await dialog.getByRole("button", { name: /关闭|Close/ }).first().click();
        await content.getByRole("button", { name: "刷新" }).click();
        await expect(content.getByText(title)).toBeVisible({ timeout: 10_000 });
    });
    await item(page, "S07", "问题诊断：导出诊断包", async () => {
        await section("diagnostics");
        const [download] = await Promise.all([page.waitForEvent("download", { timeout: 30_000 }), content.getByRole("button", { name: "导出诊断包" }).click()]);
        return download.suggestedFilename();
    });
    await item(page, "S08", "按设计隐藏：渠道、RunningHub、方舟素材库、对象存储", async () => {
        await section("profile");
        const nav = page.locator(".settings-nav-panel nav");
        const text = await nav.innerText();
        for (const hidden of ["渠道", "RunningHub", "方舟"]) expect(text).not.toContain(hidden);
        await section("channels");
        await expect(content.getByRole("heading", { name: "模型选择" })).toBeVisible();
    });
    console.log("设置异常", problems);
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

const MANAGED = ["payments", "redemption-codes", "credit-operations", "user-groups", "referral", "login-logs", "email-logs", "settings/access", "settings/sms", "settings/email", "settings/system-update", "request-protocols", "models"];
const PAGES: Array<[string, string]> = [
    ["", "运行总览"], ["traffic", "访问统计"], ["logs", "请求明细"], ["settings/system-performance", "系统性能"],
    ["users", "用户管理"], ["announcements", "系统公告"], ["banner-announcements", "常驻通知"], ["feedbacks", "用户反馈"], ["agent-lessons", "Agent 记忆"],
    ["channels", "渠道与模型"],
    ["workbench-tools", "工作台工具"], ["prompt-templates", "提示词模板"], ["pose-library", "姿势库"], ["settings/drawing-engine", "绘图工具"], ["plugins", "插件管理"], ["mcp", "MCP 管理"],
    ["skills", "技能管理"], ["skill-curation", "技能分类"], ["resources", "存储资源"], ["official-assets", "官方素材库"], ["discover-canvases", "发现画布管理"], ["official-asset-recommendations", "素材推荐审核"],
    ["ecommerce/agent", "电商 Agent 配置"], ["ecommerce/library", "知识与技能"], ["ecommerce/library/skills", "知识与技能"], ["ecommerce/library/categories", "知识与技能"],
    ["settings/appearance", "站点及外观"], ["settings/features", "功能开放"], ["settings/storage", "存储服务"], ["settings/database-backup", "数据库备份"], ["settings/runtime-policy", "资源与策略"],
    ["settings/ark-private-assets", "方舟素材库"], ["settings/third-party", "第三方参数配置"], ["settings/response-interception", "模型响应拦截"],
];

/** 伪造者：没有有效的站长令牌，只靠地址栏参数、Cookie 或请求头冒充站长。 */
async function forgedContext(browser: Browser, token: string, adminId: string) {
    const context = await browser.newContext({ baseURL: BASE, viewport: { width: 1440, height: 900 }, locale: "zh-CN", extraHTTPHeaders: { "X-Huahua-Role": "admin", "X-Huahua-User-ID": adminId } });
    await context.addCookies(["huahua_canvas_role=admin", `huahua_canvas_uid=${adminId}`].map((pair) => ({ name: pair.split("=")[0], value: pair.split("=")[1], domain: new URL(BASE).hostname, path: "/yingce-canvas" })));
    const page = await context.newPage();
    await page.goto(`${APP}/admin?hh_role=admin&hh_uid=${adminId}${token ? `&hh_token=${token}` : ""}`);
    return { context, page };
}

test("HC-17 A 画布运维：权限", async ({ browser }) => {
    const { item, finish } = recorder("admin-permission");
    const bossToken = await adminToken();
    const bossId = ((await (await fetch(`${BASE}/api/v1/auth/me`, { headers: { authorization: `Bearer ${bossToken}` } })).json().catch(() => ({}))) as { user?: { id?: string }; id?: string });
    const adminId = bossId.user?.id || bossId.id || "local-admin";
    const memberToken = await toolboxToken(USER);
    const denied = async (page: Page, heading: string | RegExp = "无权限") => {
        await expect(page.getByRole("heading", { name: heading })).toBeVisible({ timeout: 20_000 });
        await expect(page.locator(".admin-sidebar")).toHaveCount(0);
        for (const [method, route] of [
            ["GET", "/admin/users"], ["GET", "/admin/channels"], ["GET", "/admin/huahua-sync"], ["POST", "/admin/huahua-sync"], ["PATCH", "/admin/settings/features"],
            ["GET", "/internal/huahua-status"], ["POST", "/internal/huahua-sync"],
        ] as const) {
            const r = await callApi(page, method, route, method === "GET" ? undefined : {});
            expect(r.status, `${method} ${route}`).toBe(403);
        }
    };

    const member = await openCanvasContext(browser, USER);
    await item(member.page, "A01", "普通用户：没有入口、打不开页面、接口全部 403", async () => {
        await expect(member.page.getByText("画布运维")).toHaveCount(0);
        await open(member.page, "/admin");
        await denied(member.page);
    });
    await member.context.close();
    const withToken = await forgedContext(browser, memberToken, adminId);
    await item(withToken.page, "A02", "普通用户 + 伪造站长参数、Cookie、请求头", () => denied(withToken.page));
    await withToken.context.close();
    const noToken = await forgedContext(browser, "", adminId);
    await item(noToken.page, "A03", "无令牌冒充站长 ID", async () => {
        await denied(noToken.page, /请从.*打开花花画布/);
        const me = await callApi(noToken.page, "GET", "/auth/session");
        expect(me.status).toBe(401);
        expect(me.body?.data?.user).toBeUndefined();
    });
    await noToken.context.close();
    finish();
});

test("HC-17 A 画布运维：各页面", async ({ browser }) => {
    test.setTimeout(300_000);
    await adminToken();
    const { context, page } = await openCanvasContext(browser, ADMIN);
    const { item, finish } = recorder("admin");
    const problems = watch(page);

    await item(page, "A04", "站长从账号菜单进入画布运维；菜单里没有花花统一管理的页面", async () => {
        await open(page, "/admin");
        const nav = page.locator(".admin-sidebar");
        await expect(nav).toBeVisible();
        const folded = nav.locator("nav button[aria-expanded=false]");
        while (await folded.count()) await folded.first().click();
        const text = await nav.innerText();
        for (const hidden of ["支付充值", "兑换码", "积分运营", "推广中心", "用户分组", "登录与注册", "短信与验证码", "邮件服务", "系统更新", "请求协议"]) expect(text).not.toContain(hidden);
        for (const shown of ["运行总览", "渠道与模型", "用户管理"]) expect(text).toContain(shown);
    });
    let index = 0;
    for (const [route, title] of PAGES) {
        index += 1;
        await item(page, `A05-${String(index).padStart(2, "0")}`, `${title}（/admin${route ? `/${route}` : ""}）`, async () => {
            const before = problems.length;
            await open(page, `/admin${route ? `/${route}` : ""}`);
            await expect(page.locator(".admin-page-title")).toContainText(title.replace("前台", ""), { timeout: 20_000 });
            await expect(page.locator(".admin-page-root")).not.toContainText(/影策|读取失败|加载失败/);
            expect(problems.slice(before)).toEqual([]);
        });
    }
    await item(page, "A06", "花花统一管理的 13 个页面：直接打开给出说明", async () => {
        for (const route of MANAGED) {
            await open(page, `/admin/${route}`);
            await expect(page.getByText("这一项由花花工具箱统一管理"), route).toBeVisible({ timeout: 15_000 });
        }
    });
    await item(page, "A07", "统一管理的写接口对站长也锁定", async () => {
        for (const [method, route] of [
            ["POST", "/admin/channels"], ["POST", "/admin/payments/products"], ["PATCH", "/admin/settings/registration"], ["POST", "/admin/system-update/start"], ["POST", "/admin/users"], ["POST", "/internal/huahua-sync"],
        ] as const)
            expect((await callApi(page, method, route, {})).status, route).toBe(403);
        problems.splice(0);
    });
    console.log("画布运维页面异常", problems);
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

test("HC-17 B 画布运维：操作", async ({ browser }) => {
    test.setTimeout(240_000);
    await adminToken();
    const { context, page } = await openCanvasContext(browser, ADMIN);
    const { item, finish } = recorder("admin-ops");
    const problems = watch(page);
    await item(page, "A08", "渠道与模型：同步状态、立即同步、搜索", async () => {
        await open(page, "/admin/channels");
        await expect(page.getByTestId("huahua-ops-sync")).toContainText("没同步成功");
        await page.getByRole("button", { name: "立即同步" }).click();
        await expect(page.getByText(/已同步/).first()).toBeVisible({ timeout: 15_000 });
        await page.getByPlaceholder("搜索模型名称或标识").fill("gpt-image-1");
        await expect(page.locator(".admin-page-root tbody tr.ant-table-row")).toHaveCount(1);
    });
    await item(page, "A09", "系统公告：发布后普通用户能看到，再关闭", async () => {
        const title = `走查公告 ${Date.now()}`;
        const created = await callApi(page, "POST", "/admin/announcements", { title, content: "HC-17 走查", level: "info" });
        expect(created.body?.code, created.body?.msg).toBe(0);
        await open(page, "/admin/announcements");
        await expect(page.getByText(title).first()).toBeVisible();
        const user = await openCanvasContext(browser, USER2);
        const list = JSON.stringify((await callApi(user.page, "GET", "/announcements")).body);
        await user.context.close();
        expect(list).toContain(title);
        const id = JSON.stringify(created.body?.data).match(/"id":"([^"]+)"/)?.[1];
        expect((await callApi(page, "POST", `/admin/announcements/${id}/close`, {})).body?.code).toBe(0);
    });
    await item(page, "A10", "功能开放：关掉图片生成立即生效，再打开；锁定项不可切换", async () => {
        await open(page, "/admin/settings/features");
        const toggle = page.getByRole("switch", { name: /^图片生成/ });
        await toggle.click();
        await expect(page.getByText("图片生成已关闭").first()).toBeVisible();
        expect((await callApi(page, "GET", "/features")).body?.data?.features?.imageWorkbenchEnabled ?? (await callApi(page, "GET", "/features")).body?.data?.imageWorkbenchEnabled).toBe(false);
        await toggle.click();
        await expect(page.getByText("图片生成已开启").first()).toBeVisible();
        await expect(page.getByRole("switch", { name: /^团队空间/ })).toBeDisabled();
        await expect(page.getByRole("switch", { name: /^自定义渠道/ })).toBeDisabled();
    });
    await item(page, "A11", "用户管理：停用后该用户打不开画布，启用后恢复；没有调积分、加用户", async () => {
        const user = await openCanvasContext(browser, USER2);
        await open(page, "/admin/users");
        await expect(page.getByRole("button", { name: "添加用户" })).toHaveCount(0);
        await expect(page.getByText("调积分")).toHaveCount(0);
        const row = page.locator("tr", { hasText: `@${USER2.username}` });
        await row.getByRole("button", { name: "停用" }).click();
        await page.getByRole("button", { name: "确认停用" }).click();
        await expect(row.getByText("已停用")).toBeVisible();
        expect((await callApi(user.page, "GET", "/canvas-projects")).body?.code).not.toBe(0);
        await row.getByRole("button", { name: "启用" }).click();
        await page.getByRole("button", { name: "确认启用" }).click();
        await expect(row.getByText("已启用")).toBeVisible();
        expect((await callApi(user.page, "GET", "/canvas-projects")).body?.code).toBe(0);
        await user.context.close();
    });
    await item(page, "A13", "站长后台「花花画布」：支持图片输入 自动 / 开 / 关，同步到画布", async () => {
        // 用画布这边的令牌：同一账号再次登录会让之前的令牌失效。
        const token = (await context.cookies()).find((cookie) => cookie.name === "huahua_canvas_token")!.value;
        const web = await context.newPage();
        await web.addInitScript((value) => localStorage.setItem("hh-webmaster-admin-token", value), token);
        await web.goto("/admin/next/#/canvas");
        const seg = web.getByLabel("DeepSeek V3 (短剧爽点扩写与提示词) 支持图片输入");
        await expect(seg).toBeVisible({ timeout: 20_000 });
        await expect(seg).toContainText("自动（不支持）");
        const vision = async () => {
            const models = (await callApi(page, "GET", "/admin/channel-models")).body?.data?.models as Array<{ modelKey: string; capabilityConfig?: { text?: { references?: { maxImages?: number } } } }>;
            return models.find((entry) => entry.modelKey === seen)?.capabilityConfig?.text?.references?.maxImages ?? 0;
        };
        const seen = await seg.locator("xpath=ancestor::tr").locator(".hc7-model__key").innerText();
        expect(await vision()).toBe(0);
        await seg.getByText("开", { exact: true }).click();
        await expect.poll(vision, { timeout: 15_000 }).toBeGreaterThan(0);
        await seg.scrollIntoViewIfNeeded();
        if (process.env.SHOT_DIR) await web.screenshot({ path: path.join(process.env.SHOT_DIR, "A13-webmaster.png") });
        await seg.getByText("自动", { exact: true }).click();
        await expect.poll(vision, { timeout: 15_000 }).toBe(0);
        await web.close();
        return seen;
    });
    await item(page, "A12", "电商 Agent 配置：上线检查全部就绪", async () => {
        await open(page, "/admin/ecommerce/agent");
        await expect(page.getByText("可以使用").first()).toBeVisible({ timeout: 15_000 });
    });
    console.log("画布运维异常", problems);
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

// 同步部分失败的显示：需要另起一个「引擎旁边没有插件目录」的实例（把 yingce-engine 复制到仓库外再指给 HUAHUA_YINGCE_ENGINE_BIN），
// 所有模型都会报「请选择有效的模型请求协议」。地址用 BROKEN_BASE 传入，没传就跳过。
test("HC-17 G 同步失败数量与原因", async ({ browser }) => {
    const base = process.env.BROKEN_BASE || "";
    test.skip(!base, "没有 BROKEN_BASE");
    const { item, finish } = recorder("sync-failure");
    await fetch(`${base}/api/v1/auth/admin-setup`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) });
    const login = (await (await fetch(`${base}/api/v1/auth/login`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) })).json()) as { token: string };
    const context = await browser.newContext({ baseURL: base, viewport: { width: 1440, height: 1000 }, locale: "zh-CN", deviceScaleFactor: Number(process.env.SHOT_SCALE || 1) });
    const page = await context.newPage();
    await item(page, "G01", "画布运维 → 渠道与模型：部分失败、数量与原因", async () => {
        await page.goto(`${APP}/admin/channels?hh_token=${login.token}`);
        await expect(page.getByTestId("huahua-ops-sync")).toContainText("部分失败", { timeout: 30_000 });
        await expect(page.getByText(/\d+ 个模型没有同步成功/).first()).toBeVisible();
        await expect(page.locator(".huahua-ops-failures")).toContainText("请选择有效的模型请求协议");
    });
    await item(page, "G02", "站长后台「花花画布 → 同步」：部分失败、数量与原因", async () => {
        await page.addInitScript((token) => localStorage.setItem("hh-webmaster-admin-token", token), login.token);
        await page.goto("/admin/next/#/canvas");
        const sync = page.locator(".hc7-sync");
        await expect(sync).toContainText("部分失败", { timeout: 30_000 });
        await page.getByRole("button", { name: "立即同步" }).click();
        await expect(page.getByText(/有 \d+ 个模型没有同步成功/).first()).toBeVisible();
        await expect(page.locator(".hc7-sync__fails")).toContainText("请选择有效的模型请求协议");
        await page.locator(".hc7-sync__err").scrollIntoViewIfNeeded();
    });
    await context.close();
    finish();
});
