// HC-14 技能库（含从 GitHub 安装）/ 插件中心 / 素材库 / 创作历史走查。
// 每一步对应报告 docs/huahua-canvas/reports/HC-14.md 功能清单的一行，截图名与清单编号一致。
// 「从 GitHub 安装 / 同步」用本机假 GitHub（fake-github.cjs，起环境的方法见该文件开头）；没配 HC14_GITHUB_CERTS 时跳过这几步。
import { execFileSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { expect, test, type Page } from "playwright/test";
import { startFakeGitHub } from "./fake-github.cjs";
import { BASE, openCanvasContext, shot as rawShot, toolboxToken, USER } from "./helpers";

test.describe.configure({ mode: "serial" });

/** 等弹窗 / 列表动画结束再截图。 */
const shot = async (page: Page, name: string) => {
    if (process.env.SHOT_DIR) await page.waitForTimeout(600);
    await rawShot(page, name);
};

const RUN = Date.now().toString(36);
const ADMIN = { username: "zhanzhang", password: "Admin-pass-2026", displayName: "站长" };
const CERTS = process.env.HC14_GITHUB_CERTS || "";
let user: Page; // 普通用户
let admin: Page; // 站长
let errors: string[][] = [];
const notFound: string[] = [];
let github: ReturnType<typeof startFakeGitHub> | null = null;

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "hc14-"));
const file = (name: string, data: string | Buffer) => {
    const full = path.join(tmp, name);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, data);
    return full;
};
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==", "base64");

type Json<T> = { code?: number; data?: T; msg?: string };
async function api<T = any>(method: string, url: string, token: string, body?: unknown): Promise<{ status: number; json: Json<T> }> {
    const res = await fetch(`${BASE}/yingce-canvas/api${url}`, { method, headers: { authorization: `Bearer ${token}`, "content-type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    return { status: res.status, json: (await res.json().catch(() => ({}))) as Json<T> };
}
async function adminToken() {
    // 先登录：重复调用 admin-setup 会让已打开页面里的站长令牌失效。
    const login = await fetch(`${BASE}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(ADMIN) });
    if (login.ok) {
        const body = (await login.json()) as { token?: string; accessToken?: string };
        if (body.token || body.accessToken) return (body.token || body.accessToken)!;
    }
    const setup = await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(ADMIN) });
    if (setup.ok) {
        const body = (await setup.json()) as { token?: string };
        if (body.token) return body.token;
    }
    return toolboxToken(ADMIN);
}
const toast = (page: Page, text: string | RegExp) => expect(page.locator(".ant-message-notice, .ant-message").getByText(text).first()).toBeVisible({ timeout: 20_000 });
const modalGone = (page: Page) => expect(page.locator(".ant-modal-wrap:visible")).toHaveCount(0);
const tile = (page: Page, name: string) => page.locator("article.skill-tile").filter({ hasText: name }).first();
/** 下拉筛选：按当前显示的文字找到选择框，再选一项。 */
async function pickOption(page: Page, current: string, label: string) {
    await page.locator(".ant-select:visible").filter({ hasText: current }).first().click();
    await page.locator(".ant-select-dropdown:visible .ant-select-item-option").filter({ hasText: label }).first().click();
}

test.beforeAll(async ({ browser }) => {
    await adminToken();
    // 清掉上次中途失败留下的走查技能，脚本可重复运行
    const at = await adminToken();
    const created = await api<{ skills: Array<{ skillId: string; skillName: string }> }>("GET", "/skills?scope=created&pageSize=100", at);
    for (const skill of created.json.data?.skills || []) if (/^走查|海报排版 e2e/.test(skill.skillName)) await api("DELETE", `/skills/${skill.skillId}`, at);
    if (CERTS) github = startFakeGitHub(CERTS);
    const u = await openCanvasContext(browser, USER, "/yingce-canvas/skills");
    const a = await openCanvasContext(browser, ADMIN, "/yingce-canvas/skills");
    user = u.page;
    admin = a.page;
    errors = [u.errors, a.errors];
    for (const page of [user, admin]) {
        page.on("response", (res) => {
            if (res.status() === 404) notFound.push(`${res.request().method()} ${res.url().replace(BASE, "")}`);
        });
    }
});
// 页面脚本错误记下是哪一步触发的，第 42 步统一检查
const scriptErrors: string[] = [];
test.afterEach(({}, info) => {
    for (const list of errors) for (const message of list.splice(0)) scriptErrors.push(`${info.title.slice(0, 2)}：${message}`);
});
test.afterAll(async () => {
    if (savedPolicy) await setConcurrency(null);
    github?.close();
    await user?.context().close();
    await admin?.context().close();
    fs.rmSync(tmp, { recursive: true, force: true });
});

// ───────────── 技能库 ─────────────
test("01 技能广场：内置技能、封面图正常、没有上游品牌名", async () => {
    await user.goto("/yingce-canvas/skills");
    await expect(user.locator("article.skill-tile").first()).toBeVisible({ timeout: 60_000 });
    const cover = user.locator("article.skill-tile img").first();
    await cover.scrollIntoViewIfNeeded();
    await expect.poll(() => cover.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
    const t = await toolboxToken();
    const all = await api("GET", "/skills?scope=public&pageSize=100", t);
    expect(JSON.stringify(all.json.data).replace(/"markdownUrl":"[^"]*"/g, "")).not.toMatch(/影策|出彩/);
    await user.evaluate(() => window.scrollTo(0, 0));
    await shot(user, "01-skill-market");
});

test("02 技能分类、搜索、排序、清除筛选", async () => {
    const total = Number((await user.locator(".skills-results-title .app-projects-header-meta").innerText()).match(/\d+/)![0]);
    const rail = user.getByRole("complementary", { name: "技能导航" });
    await rail.getByRole("button", { name: "电商营销" }).click();
    await expect(user.locator("#skills-results-title")).toHaveText("电商营销");
    await expect.poll(async () => Number((await user.locator(".skills-results-title .app-projects-header-meta").innerText()).match(/\d+/)?.[0] ?? total)).toBeLessThan(total);
    await rail.getByRole("button", { name: "全部", exact: true }).click();
    await user.getByLabel("搜索技能或作者").first().fill("ZenStory");
    await expect(tile(user, "ZenStory")).toBeVisible();
    await expect.poll(() => user.locator("article.skill-tile").evaluateAll((els) => els.every((el) => /zenstory/i.test(el.textContent || "")))).toBe(true);
    await shot(user, "02-skill-search");
    await user.getByLabel("搜索技能或作者").first().fill("不存在的技能zzz");
    await expect(user.getByText(/没有找到与“不存在的技能zzz”相关的技能/)).toBeVisible();
    await user.locator(".workspace-state, main").getByRole("button", { name: "清除筛选" }).last().click();
    await expect(user.locator("article.skill-tile").first()).toBeVisible();
    await pickOption(user, "最多加入", "最新发布");
    await expect(user.locator("article.skill-tile").first()).toBeVisible();
});

test("03 技能详情：文件树、预览 / 源码、原始文件", async () => {
    await user.goto("/yingce-canvas/skills");
    await user.getByLabel("搜索技能或作者").first().fill("短剧制作工作流"); // 每页 20 个，可能在第 2 页
    await tile(user, "花花画布短剧制作工作流").getByRole("button", { name: /花花画布短剧制作工作流/ }).first().click();
    const dialog = user.getByRole("dialog");
    await expect(dialog.getByRole("complementary", { name: "技能文件" })).toBeVisible();
    await expect(dialog.locator(".skill-package-preview-body")).toContainText("系统执行合同");
    await dialog.getByText("源码").click();
    const raw = await dialog.getByRole("link", { name: "打开原始文件" }).getAttribute("href");
    const res = await user.request.get(new URL(raw!, BASE).toString());
    expect(res.status()).toBe(200);
    expect(await res.text()).toContain("花花画布短剧制作工作流");
    await shot(user, "03-skill-detail");
    await user.keyboard.press("Escape");
    await modalGone(user);
});

test("04 加入 / 移除我的技能，收藏 / 取消收藏", async () => {
    const name = "漫剧老李 · 导演机位与情绪节拍";
    const card = () => tile(user, name);
    await user.goto("/yingce-canvas/skills");
    await user.getByLabel("搜索技能或作者").first().fill("导演机位"); // 每页 20 个，搜索后再操作，避免落在第 2 页
    await expect(card()).toBeVisible();
    if (await card().getByRole("button", { name: `从我的技能移除 ${name}` }).count()) await card().getByRole("button", { name: `从我的技能移除 ${name}` }).click();
    await card().getByRole("button", { name: `加入我的技能 ${name}` }).click();
    await toast(user, "已加入我的技能");
    if (await card().getByRole("button", { name: /^取消收藏/ }).count()) await card().getByRole("button", { name: /^取消收藏/ }).click();
    await card().getByRole("button", { name: /^收藏/ }).click();
    await toast(user, "已收藏");
    await shot(user, "04-skill-added");
    await user.getByLabel("搜索技能或作者").first().fill("");
    const rail = user.getByRole("navigation", { name: "技能范围" });
    await rail.getByRole("button", { name: /我的收藏/ }).click();
    await expect(card()).toBeVisible();
    await rail.getByRole("button", { name: /我的技能/ }).click();
    await expect(card()).toBeVisible();
});

test("05 我的分类：新建、归类、筛选、删除", async () => {
    const category = `走查分类${RUN}`;
    await user.getByRole("button", { name: "新建技能库分类" }).click();
    await user.getByRole("dialog").getByRole("textbox").first().fill(category);
    await user.getByRole("dialog").getByRole("button", { name: "创建分类" }).click();
    await toast(user, "技能库分类已创建");
    await modalGone(user);
    const card = tile(user, "漫剧老李 · 导演机位与情绪节拍");
    await card.getByRole("button", { name: /^设置技能分类/ }).click();
    await user.getByRole("menuitem", { name: category }).click();
    await toast(user, "技能已归类");
    await user.locator(".skills-rail-row").getByRole("button", { name: new RegExp(`^${category}`) }).click();
    await expect(user.locator("#skills-results-title")).toHaveText(category);
    await expect(card).toBeVisible();
    await shot(user, "05-skill-category");
    await user.getByRole("button", { name: `删除分类${category}` }).click();
    await user.getByRole("dialog").getByRole("button", { name: "删除分类" }).click();
    await toast(user, /分类已删除/);
    await modalGone(user);
    await card.getByRole("button", { name: /^从我的技能移除/ }).click();
    await toast(user, "已从我的技能移除");
});

test("06 按行业推荐：切换行业、安装推荐技能", async () => {
    await user.goto("/yingce-canvas/skills");
    await user.getByRole("button", { name: "按行业推荐" }).click();
    const dialog = user.getByRole("dialog");
    const group = dialog.getByRole("group", { name: "选择行业" });
    await expect(group.getByRole("button").first()).toBeVisible();
    await group.getByRole("button").nth(1).click();
    await expect(group.getByRole("button").nth(1)).toHaveAttribute("aria-pressed", "true");
    await expect(dialog.locator("ul li").first()).toBeVisible();
    await expect(dialog).not.toContainText("影策");
    await shot(user, "06-skill-recommend");
    const install = dialog.getByRole("button", { name: /^安装技能 / }).first();
    if (await install.count()) {
        await install.click();
        await toast(user, /已/);
    }
    await user.keyboard.press("Escape");
    await modalGone(user);
});

test("07 普通用户没有安装 / 管理入口，接口同样拒绝", async () => {
    await expect(user.getByRole("button", { name: "安装技能" })).toHaveCount(0);
    const t = await toolboxToken();
    expect((await api("POST", "/skills/install/github", t, { url: "https://github.com/huahua-e2e/skills", tag: "creative" })).status).toBe(403);
    expect((await api("POST", "/skills", t, { skillName: "x" })).status).toBe(403);
});

async function openInstall(mode: "Markdown" | "ZIP 技能包" | "GitHub") {
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("button", { name: "安装技能" }).first().click();
    const dialog = admin.getByRole("dialog");
    await dialog.locator(".skill-install-mode").getByText(mode, { exact: true }).click();
    return dialog;
}

test("08 站长安装 Markdown 技能", async () => {
    const dialog = await openInstall("Markdown");
    await dialog.locator("input[type=file]").setInputFiles(file(`md-${RUN}.md`, `# 走查 MD ${RUN}\n\n一段说明文字。\n`));
    await dialog.getByLabel("覆盖名称").fill(`走查MD${RUN}`);
    await shot(admin, "08-install-markdown");
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, "技能已安装");
});

test("09 站长安装 ZIP 技能包；坏包给出可读原因", async () => {
    fs.mkdirSync(path.join(tmp, "zip/pack/references"), { recursive: true });
    file("zip/pack/SKILL.md", `---\nname: 走查ZIP${RUN}\ndescription: ZIP 包走查\n---\n\n# 走查ZIP\n\n见 [参考](references/a.md)\n`);
    file("zip/pack/references/a.md", "# 参考 A\n");
    execFileSync("zip", ["-qr", "../pack.zip", "pack"], { cwd: path.join(tmp, "zip") });
    execFileSync("zip", ["-qr", "../bad.zip", "pack/references"], { cwd: path.join(tmp, "zip") });
    let dialog = await openInstall("ZIP 技能包");
    await dialog.locator("input[type=file]").setInputFiles(path.join(tmp, "bad.zip"));
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, /SKILL\.md/);
    dialog = await openInstall("ZIP 技能包");
    await dialog.locator("input[type=file]").setInputFiles(path.join(tmp, "pack.zip"));
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, "技能已安装");
    await shot(admin, "09-install-zip");
});

test("10 GitHub 安装：地址校验（非 GitHub、本机地址一律拒绝）", async () => {
    const dialog = await openInstall("GitHub");
    await dialog.getByLabel("GitHub 地址").fill("https://127.0.0.1:18790/a/b");
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, "请输入公开的 https://github.com 仓库地址");
    await shot(admin, "10-github-reject");
    const t = await adminToken();
    for (const url of ["http://github.com/a/b", "https://github.com@169.254.169.254/a/b", "https://github.com/../b", "https://github.com:8443/a/b"]) {
        expect((await api("POST", "/skills/install/github", t, { url, tag: "creative" })).status, url).toBe(400);
    }
});

test("11 GitHub 安装：选子目录安装、多文件、来源与提交版本", async () => {
    test.skip(!github, "未配置 HC14_GITHUB_CERTS");
    const dialog = await openInstall("GitHub");
    await dialog.getByLabel("GitHub 地址").fill("https://github.com/huahua-e2e/skills");
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, "GitHub 仓库包含多个 SKILL.md，请指定技能子目录");
    await dialog.getByLabel("技能子目录").fill("skills/poster");
    await shot(admin, "11-github-form");
    await dialog.getByRole("button", { name: "安装技能" }).click();
    await toast(admin, "技能已安装");
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("navigation", { name: "技能范围" }).getByRole("button", { name: /我创建的/ }).click();
    await tile(admin, "海报排版 e2e").locator(".skill-tile-open").click();
    const detail = admin.getByRole("dialog");
    await expect(detail.locator("a[href*='github.com/huahua-e2e/skills']").first()).toBeVisible();
    await expect(detail).toContainText("2 个文件");
    await expect(detail.locator(".skill-package-preview-body")).toContainText("第 1 版正文");
    await shot(admin, "11-github-installed");
});

test("12 GitHub 同步：仓库有新提交后更新到新版本", async () => {
    test.skip(!github, "未配置 HC14_GITHUB_CERTS");
    github!.state.version = 2;
    const detail = admin.getByRole("dialog");
    await detail.getByRole("button", { name: "同步" }).click();
    await toast(admin, "已同步最新版本");
    await detail.getByRole("button", { name: "同步" }).click();
    await toast(admin, "已是最新版本");
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("navigation", { name: "技能范围" }).getByRole("button", { name: /我创建的/ }).click();
    await expect(tile(admin, "海报排版 e2e")).toContainText("第 2 版");
    await tile(admin, "海报排版 e2e").locator(".skill-tile-open").click();
    await expect(admin.getByRole("dialog").locator(".skill-package-preview-body")).toContainText("第 2 版正文");
    await shot(admin, "12-github-synced");
});

test("13 GitHub 重定向到本机地址时拒绝，本机服务收不到请求", async () => {
    test.skip(!github, "未配置 HC14_GITHUB_CERTS");
    const t = await adminToken();
    const res = await api("POST", "/skills/install/github", t, { url: "https://github.com/huahua-e2e/evil", subdir: "x", tag: "creative" });
    expect(res.status).toBeGreaterThanOrEqual(400);
    expect(github!.state.requests.some((r) => r.includes("/huahua-e2e/evil"))).toBe(true);
    expect(github!.state.evilHits).toBe(0);
});

test("14 从空白创建单文件技能；公开后普通用户能看到", async () => {
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("button", { name: "安装技能" }).first().click();
    await admin.getByRole("dialog").getByRole("button", { name: "从空白创建单文件技能" }).click();
    const drawer = admin.locator(".ant-drawer:visible, [role=dialog]:visible").last();
    await drawer.getByPlaceholder(/^例如：我要一个竖屏短剧分镜技能/).fill("一个写小红书文案的技能");
    const drafted = admin.waitForResponse((res) => res.request().method() === "POST" && /\/api\/tasks$/.test(new URL(res.url()).pathname));
    await drawer.getByRole("button", { name: "生成草稿" }).click();
    expect((await drafted).status()).toBe(200);
    await expect(drawer.getByRole("button", { name: "生成草稿" })).not.toHaveClass(/loading/, { timeout: 60_000 });
    await expect(drawer.getByLabel("技能名称")).toHaveValue("演练技能草稿"); // 演练网关的占位草稿
    await expect(drawer.getByLabel("技能指令")).not.toHaveValue("");
    await drawer.getByLabel("技能名称").fill(`走查手写${RUN}`);
    await drawer.getByLabel("技能简介").fill("手写技能的简介");
    await drawer.getByLabel("技能指令").fill("# 手写技能\n\n按三步给出文案。");
    await drawer.getByRole("switch").first().click();
    await shot(admin, "14-skill-create");
    await drawer.getByRole("button", { name: /创建|保存|发布/ }).last().click();
    await toast(admin, /已/);
    const t = await toolboxToken();
    const found = await api<{ skills: Array<{ skillName: string }> }>("GET", `/skills?scope=public&search=${encodeURIComponent(`走查手写${RUN}`)}`, t);
    expect(found.json.data!.skills.map((s) => s.skillName)).toEqual([`走查手写${RUN}`]);
});

test("15 技能工作台：改文件、保存、预览", async () => {
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("navigation", { name: "技能范围" }).getByRole("button", { name: /我创建的/ }).click();
    const card = tile(admin, `走查ZIP${RUN}`);
    await card.hover();
    await card.getByRole("button", { name: /^在工作台编辑/ }).click();
    await admin.waitForURL(/\/skills\/.+\/edit/);
    const editor = admin.locator(".cm-content").first();
    await expect(editor).toContainText("走查ZIP", { timeout: 30_000 });
    await editor.click();
    await admin.keyboard.press("ControlOrMeta+End");
    await admin.keyboard.type("\n工作台补充一行。");
    await shot(admin, "15-skill-workbench");
    await admin.getByRole("button", { name: /保存/ }).first().click();
    await toast(admin, /保存/);
    await admin.reload();
    await expect(admin.locator(".cm-content").first()).toContainText("工作台补充一行", { timeout: 30_000 });
});

test("16 删除技能", async () => {
    await admin.goto("/yingce-canvas/skills");
    await admin.getByRole("navigation", { name: "技能范围" }).getByRole("button", { name: /我创建的/ }).click();
    const names = [`走查MD${RUN}`, `走查ZIP${RUN}`, `走查手写${RUN}`, ...(github ? ["海报排版 e2e"] : [])];
    for (const name of names) {
        const card = tile(admin, name);
        await card.hover();
        await card.getByRole("button", { name: /更多操作$/ }).click();
        await admin.getByRole("menuitem", { name: "删除技能" }).click();
        if (name === names[0]) await shot(admin, "16-skill-delete");
        await admin.getByRole("dialog").getByRole("button", { name: "删除技能" }).click();
        await expect(card).toHaveCount(0);
        await modalGone(admin);
    }
});

// ───────────── 插件中心 ─────────────
test("17 插件中心：分类、搜索、状态 / 来源 / 上游筛选、刷新", async () => {
    await user.goto("/yingce-canvas/plugins");
    const cards = user.locator(".plugin-card");
    await expect(cards.first()).toBeVisible({ timeout: 60_000 });
    await expect(user.locator(".plugins-page-content")).not.toContainText("影策");
    await shot(user, "17-plugins");
    await expect.poll(() => cards.count()).toBeGreaterThan(100); // 内置应用插件先出现，协议插件随接口返回
    const all = await cards.count();
    await user.getByRole("complementary", { name: "插件分类" }).getByRole("button", { name: /应用插件/ }).click();
    await expect.poll(() => cards.count()).toBeLessThan(all);
    await user.getByRole("complementary", { name: "插件分类" }).getByRole("button", { name: /全部插件/ }).click();
    await user.getByPlaceholder(/搜索名称、Provider ID/).fill("seedance");
    await expect.poll(() => cards.count()).toBeLessThan(all);
    await expect(cards.first()).toBeVisible();
    await pickOption(user, "全部协议上游", "官方");
    await shot(user, "17-plugins-filter");
    await user.getByPlaceholder(/搜索名称、Provider ID/).fill("zzz不存在");
    await expect(user.getByText("没有匹配的插件")).toBeVisible();
    await user.getByRole("button", { name: "清除筛选" }).click();
    await expect.poll(() => cards.count()).toBe(all);
    await pickOption(user, "全部状态", "已停用");
    await expect(cards.filter({ has: user.locator(".settings-channel-status.is-ready") })).toHaveCount(0);
    await user.getByRole("button", { name: "刷新插件" }).click();
    await expect(cards.first()).toBeVisible();
});

test("18 插件文档弹窗", async () => {
    await user.goto("/yingce-canvas/plugins");
    await user.getByRole("complementary", { name: "插件分类" }).getByRole("button", { name: /应用插件/ }).click();
    await user.getByRole("button", { name: "查看Eagle", exact: false }).first().click();
    await expect(user.getByRole("dialog")).toContainText("Eagle");
    await expect(user.getByRole("dialog")).not.toContainText("影策");
    await shot(user, "18-plugin-docs");
    await user.keyboard.press("Escape");
    await modalGone(user);
});

test("19 启用 / 停用插件，刷新后保持；系统插件普通用户不能切换", async () => {
    const card = user.locator(".plugin-card").filter({ hasText: "Eagle" }).first();
    const sw = card.getByRole("switch");
    if ((await sw.getAttribute("aria-checked")) === "true") { await sw.click(); await toast(user, /已停用/); }
    await sw.click();
    await toast(user, /已启用/);
    await user.reload();
    await expect(sw).toHaveAttribute("aria-checked", "true", { timeout: 30_000 });
    await shot(user, "19-plugin-enabled");
    await user.getByRole("complementary", { name: "插件分类" }).getByRole("button", { name: /文本协议/ }).click();
    await expect(user.locator(".plugin-card").first().getByRole("switch")).toBeDisabled();
});

test("20 Eagle 设置：保存配置、打开 Eagle 素材库（本机没装 Eagle 时给出提示）", async () => {
    await user.goto("/yingce-canvas/plugins");
    await user.getByRole("complementary", { name: "插件分类" }).getByRole("button", { name: /应用插件/ }).click();
    await user.locator(".plugin-card").filter({ hasText: "Eagle" }).first().getByRole("button", { name: "设置" }).click();
    const dialog = user.getByRole("dialog");
    await dialog.getByRole("button", { name: "读取文件夹" }).click();
    await expect(dialog).toContainText(/无法连接 Eagle/);
    await dialog.getByRole("button", { name: "保存配置" }).click();
    await toast(user, "Eagle 插件配置已保存");
    await shot(user, "20-eagle-settings");
    await dialog.getByRole("button", { name: "打开 Eagle 素材库" }).click();
    await user.waitForURL(/plugins\/eagle/);
    await expect(user.getByText(/无法连接 Eagle/).first()).toBeVisible({ timeout: 20_000 });
    await shot(user, "20-eagle-library");
    const t = await toolboxToken();
    for (const base of ["http://127.0.0.1:18790", "http://192.168.1.1:41595", "http://169.254.169.254"]) {
        expect((await api("GET", `/plugins/eagle/library?baseUrl=${encodeURIComponent(base)}`, t)).status, base).toBe(400);
    }
});

// ───────────── 素材库 ─────────────
const assetCard = (page: Page, title: string) => page.locator(".assets-library-grid > *").filter({ hasText: title }).first();
async function assetMenu(title: string, item: string) {
    const card = assetCard(user, title);
    await card.hover();
    await card.getByRole("button", { name: "更多素材操作" }).click();
    await user.getByRole("menuitem", { name: item, exact: true }).click();
}
const T1 = `走查文本${RUN}`;
const T2 = `走查文本改名${RUN}`;
const FOLDER = `走查文件夹${RUN}`;

test("21 素材库：新增文本素材", async () => {
    await user.goto("/yingce-canvas/assets");
    await user.getByRole("button", { name: "新增素材" }).click();
    const dialog = user.getByRole("dialog");
    await dialog.getByLabel("标题").fill(T1);
    await dialog.getByLabel("文本内容").fill("雨夜，霓虹灯下的重逢。");
    await shot(user, "21-asset-create");
    await dialog.getByRole("button", { name: /保\s?存/ }).click();
    await toast(user, "素材已保存");
    await expect(assetCard(user, T1)).toBeVisible();
    await expect(user.locator(".assets-storage-usage")).toContainText("账号容量");
});

test("22 上传图片（批量弹窗：多选、分类、标签、完成）", async () => {
    await user.getByRole("button", { name: "上传图片" }).click();
    const dialog = user.getByRole("dialog");
    await expect(dialog.getByRole("button", { name: "开始上传" })).toBeVisible();
    await user.waitForTimeout(400); // 弹窗打开时会重置一次批次
    await dialog.locator("input[type=file]").setInputFiles(["图A", "图B"].map((name) => ({ name: `${name}${RUN}.png`, mimeType: "image/png", buffer: PNG })));
    await expect(dialog).toContainText("已选择 2 张");
    await shot(user, "22-asset-batch-upload");
    await dialog.getByRole("button", { name: "开始上传" }).click();
    await modalGone(user);
    await expect(assetCard(user, `图A${RUN}`)).toBeVisible();
    await expect(assetCard(user, `图B${RUN}`)).toBeVisible();
    const img = assetCard(user, `图A${RUN}`).locator("img").first();
    await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
});

test("23 上传 3D 模型", async () => {
    const json = Buffer.from(JSON.stringify({ asset: { version: "2.0" }, scenes: [{ nodes: [] }], scene: 0 }).padEnd(72, " "));
    const head = Buffer.alloc(20);
    head.write("glTF", 0); head.writeUInt32LE(2, 4); head.writeUInt32LE(20 + json.length, 8); head.writeUInt32LE(json.length, 12); head.write("JSON", 16);
    await user.locator("input[type=file][accept*='.glb']").setInputFiles({ name: `模型${RUN}.glb`, mimeType: "model/gltf-binary", buffer: Buffer.concat([head, json]) });
    await toast(user, "3D 模型已保存");
    await expect(assetCard(user, `模型${RUN}`)).toBeVisible();
    await shot(user, "23-asset-model");
});

test("24 改名、编辑、复制文本、下载图片", async () => {
    await assetMenu(T1, "修改名称");
    await user.getByRole("dialog").getByRole("textbox").first().fill(T2);
    await user.getByRole("dialog").getByRole("button", { name: /保\s?存|确\s?定/ }).click();
    await expect(assetCard(user, T2)).toBeVisible();
    await modalGone(user);
    await assetMenu(T2, "编辑");
    await user.getByRole("dialog").getByLabel("文本内容").fill(`改过的正文${RUN}。`);
    await user.getByRole("dialog").getByRole("button", { name: /保\s?存/ }).click();
    await toast(user, "素材已更新");
    await modalGone(user);
    await assetMenu(T2, "复制文本");
    await toast(user, "文本已复制");
    expect(await user.evaluate(() => navigator.clipboard.readText())).toBe(`改过的正文${RUN}。`);
    const download = user.waitForEvent("download");
    await assetMenu(`图A${RUN}`, "下载");
    expect((await download).suggestedFilename()).toMatch(/\.png$/);
});

test("25 素材档案：预览抽屉、图片缩放", async () => {
    await assetCard(user, `图A${RUN}`).getByRole("button", { name: /^查看素材/ }).click();
    const drawer = user.locator(".library-drawer");
    await expect(drawer).toContainText("素材档案");
    await expect(drawer).toContainText(`图A${RUN}`);
    if (await drawer.getByRole("button", { name: "放大", exact: true }).count()) await drawer.getByRole("button", { name: "放大", exact: true }).click();
    await shot(user, "25-asset-archive");
    await user.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
});

test("26 我的分类：新建、移动、筛选、重命名、删除", async () => {
    await user.getByRole("button", { name: "新建分类" }).click();
    await user.getByRole("dialog").getByRole("textbox").fill(FOLDER);
    await user.getByRole("dialog").getByRole("button", { name: /保\s?存/ }).click();
    await toast(user, "素材分类已创建");
    await modalGone(user);
    const card = assetCard(user, T2);
    await card.hover();
    await card.getByRole("button", { name: "更多素材操作" }).click();
    await user.getByRole("menuitem", { name: "移动到分类" }).hover();
    await user.getByRole("menuitem", { name: FOLDER }).click();
    await toast(user, "已移动 1 个素材");
    const row = user.locator(".assets-folder-row").filter({ hasText: FOLDER });
    await row.locator(".assets-filter-item").click();
    await expect(user.locator(".assets-library-grid > *")).toHaveCount(1);
    await shot(user, "26-asset-folder");
    await row.getByRole("button", { name: `重命名分类 ${FOLDER}` }).click();
    await user.getByRole("dialog").getByRole("textbox").fill(`${FOLDER}改`);
    await user.getByRole("dialog").getByRole("button", { name: /保\s?存/ }).click();
    await toast(user, "素材分类已重命名");
    await modalGone(user);
    await user.locator(".assets-folder-row").getByRole("button", { name: `删除分类 ${FOLDER}改` }).click();
    await user.locator(".ant-popover:visible, .ant-popconfirm:visible, [role=dialog]:visible, [role=alertdialog]:visible").getByRole("button", { name: /删\s?除|确\s?定/ }).last().click();
    await toast(user, /已删除分类/);
    await user.locator(".collection-folder-list").getByRole("button", { name: /^全部/ }).click();
});

test("27 按类型 / 业务分类筛选、搜索、显示密度", async () => {
    const side = user.getByRole("complementary", { name: "素材分类" });
    await side.getByRole("button", { name: /^图片/ }).click();
    await expect(assetCard(user, `图A${RUN}`)).toBeVisible();
    await expect(assetCard(user, T2)).toHaveCount(0);
    await side.getByRole("button", { name: /^全部/ }).first().click();
    await user.getByLabel("搜索标题、内容、标签或来源").first().fill(`改过的正文${RUN}`);
    await expect(assetCard(user, T2)).toBeVisible();
    await expect(user.locator(".assets-library-grid > *")).toHaveCount(1);
    await user.getByLabel("搜索标题、内容、标签或来源").first().fill("zzz不存在");
    await expect(user.locator(".assets-library-grid")).toHaveCount(0);
    await shot(user, "27-asset-noresult");
    await user.getByLabel("搜索标题、内容、标签或来源").first().fill("");
    await expect(assetCard(user, `图A${RUN}`)).toBeVisible();
    await pickOption(user, "标准", "紧凑");
    await shot(user, "27-asset-compact");
    await pickOption(user, "紧凑", "标准");
});

test("28 推荐为官方素材：授权说明用花花画布，站长后台能收到", async () => {
    await assetMenu(`图B${RUN}`, "推荐为官方素材");
    const dialog = user.getByRole("dialog");
    await expect(dialog).toContainText("我确认有权授权花花画布及其用户使用此素材");
    await dialog.getByRole("checkbox").check();
    await dialog.getByRole("textbox").fill("走查推荐");
    await shot(user, "28-asset-recommend");
    await dialog.getByRole("button", { name: "提交审核" }).click();
    await toast(user, /提交|审核/);
    await modalGone(user);
});

test("29 批量选择：全选、导出、移入回收站", async () => {
    await user.getByRole("button", { name: "批量选择" }).click();
    for (const title of [T2, `图A${RUN}`]) await assetCard(user, title).getByRole("checkbox").check({ force: true });
    await shot(user, "29-asset-batch");
    await user.getByRole("toolbar", { name: "批量操作" }).getByRole("button", { name: "共享到团队" }).click();
    await expect(user.getByRole("dialog")).toContainText("已选 2 项素材");
    await shot(user, "29-asset-share-team");
    await user.getByRole("dialog").getByRole("button", { name: /关\s?闭/ }).last().click();
    await modalGone(user);
    const download = user.waitForEvent("download");
    await user.getByRole("button", { name: /导出/ }).first().click();
    await (await download).saveAs(path.join(tmp, "assets.zip"));
    expect(execFileSync("unzip", ["-l", path.join(tmp, "assets.zip")]).toString()).toContain("assets.json");
    await user.getByRole("button", { name: /回收站/ }).filter({ hasNotText: /^回收站\d*$/ }).first().click();
    await user.getByRole("dialog").getByRole("button", { name: "移入回收站" }).click();
    await toast(user, "已移入回收站 2 个素材");
    await modalGone(user);
    await expect(assetCard(user, T2)).toHaveCount(0);
    if (await user.getByRole("button", { name: "退出多选" }).count()) await user.getByRole("button", { name: "退出多选" }).click();
});

test("30 回收站：还原、彻底删除、清空", async () => {
    await user.locator(".collection-trash-entry button").click();
    await expect(assetCard(user, T2)).toBeVisible();
    await shot(user, "30-asset-trash");
    await assetMenu(T2, "还原到素材库");
    await toast(user, "已还原 1 个素材");
    await user.getByRole("button", { name: "清空回收站" }).click();
    await user.locator(".ant-popover:visible").getByRole("button", { name: /清\s?空/ }).click();
    await toast(user, /已彻底清空回收站/);
    await user.getByRole("button", { name: "返回素材库" }).click();
    await expect(assetCard(user, T2)).toBeVisible();
    await assetMenu(T2, "彻底删除");
    await user.getByRole("dialog").getByRole("button", { name: "彻底删除" }).click();
    await toast(user, "素材已彻底删除");
    await modalGone(user);
});

test("31 导入素材包：恢复刚才导出的素材；坏包提示", async () => {
    const input = user.locator("input[type=file][accept*='zip']");
    execFileSync("zip", ["-qj", path.join(tmp, "notassets.zip"), file("x.txt", "x")]);
    await input.setInputFiles(path.join(tmp, "notassets.zip"));
    await toast(user, /素材包缺少|导入失败/);
    await input.setInputFiles(path.join(tmp, "assets.zip"));
    await toast(user, "已导入 2 个素材");
    await expect(assetCard(user, T2)).toBeVisible();
    await expect(assetCard(user, `图A${RUN}`)).toBeVisible();
    await user.reload();
    const img = assetCard(user, `图A${RUN}`).locator("img").first();
    await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth), { timeout: 30_000 }).toBeGreaterThan(0);
    await shot(user, "31-asset-imported");
    const download = user.waitForEvent("download");
    await user.locator(".assets-header-action-buttons").getByRole("button", { name: "更多素材操作" }).click();
    await user.getByRole("menuitem", { name: "导出全部素材" }).click();
    expect((await download).suggestedFilename()).toContain("素材");
});

test("32 账号容量「购买空间」打开花花充值，不出现上游支付", async () => {
    // 独立打开画布时新窗口打开工具箱「充值中心」；在工具箱里由宿主接管（postMessage huahua:open-recharge）
    const popup = user.waitForEvent("popup");
    await shot(user, "32-asset-storage");
    await user.getByRole("button", { name: /购买空间|扩容/ }).first().click();
    const recharge = await popup;
    expect(recharge.url()).toContain("tool=recharge-center");
    await recharge.close();
    await expect(user.getByRole("dialog")).toHaveCount(0);
});

test("33 从网址导入素材不能访问本机 / 内网（SSRF）", async () => {
    const t = await toolboxToken();
    for (const url of [`${BASE}/yingce-canvas/logo.svg`, "http://localhost:18790/", "http://169.254.169.254/latest/meta-data/", "http://10.0.0.1/", "http://192.168.1.1/", "http://[::1]:18790/", "http://100.100.100.200/"]) {
        const res = await api("POST", "/resources/import", t, { url, kind: "image" });
        expect(res.status, url).toBe(400);
        expect(res.json.msg, url).toMatch(/不允许访问/);
    }
});

// ───────────── 创作历史 / 任务 ─────────────
type RuntimePolicy = { setting: { task: { channelConcurrency: number; workerConcurrency: number } } & Record<string, unknown> };
let savedPolicy: RuntimePolicy["setting"] | null = null;
async function setConcurrency(count: number | null) {
    const at = await adminToken();
    if (!savedPolicy) savedPolicy = (await api<RuntimePolicy>("GET", "/admin/settings/runtime-policy", at)).json.data!.setting;
    const setting = count === null ? savedPolicy : { ...savedPolicy, task: { ...savedPolicy.task, channelConcurrency: count, workerConcurrency: count } };
    const res = await api("PUT", "/admin/settings/runtime-policy", at, setting);
    expect(res.status, JSON.stringify(res.json).slice(0, 300)).toBe(200);
}
const taskRow = (text: string) => user.locator("article.task-center-row").filter({ hasText: text }).first();
async function newTask(prompt: string) {
    await user.getByRole("button", { name: "新建任务" }).first().click();
    const dialog = user.getByRole("dialog");
    await dialog.getByLabel("创作指令").fill(prompt);
    await dialog.getByRole("button", { name: "创建任务" }).click();
    await toast(user, "任务已创建");
    await modalGone(user);
}

test("34 新建任务：表单校验、创建视频任务", async () => {
    await setConcurrency(1);
    await user.goto("/yingce-canvas/tasks");
    await user.getByRole("button", { name: "新建任务" }).first().click();
    await user.getByRole("dialog").getByRole("button", { name: "创建任务" }).click();
    await expect(user.getByRole("dialog")).toContainText("请输入创作指令");
    await shot(user, "34-task-create");
    await user.keyboard.press("Escape");
    await modalGone(user);
    await newTask(`甲任务${RUN} 海边日落延时`);
    await newTask(`乙任务${RUN} 城市夜景航拍`);
    await newTask(`丙任务${RUN} 森林晨雾`);
    await expect(taskRow(`丙任务${RUN}`)).toBeVisible();
    await shot(user, "34-task-queue");
});

test("35 取消排队中的任务：继续等待 / 确认取消；详情里也能取消", async () => {
    const row = taskRow(`丙任务${RUN}`);
    await row.getByRole("button", { name: "取消任务" }).click();
    await shot(user, "35-task-cancel-confirm");
    await user.getByRole("dialog").getByRole("button", { name: "继续等待" }).click();
    await modalGone(user);
    await row.getByRole("button", { name: "取消任务" }).click();
    await user.getByRole("dialog").getByRole("button", { name: "取消任务" }).click();
    await toast(user, "任务已取消");
    await modalGone(user);
    await taskRow(`乙任务${RUN}`).getByRole("button", { name: "查看详情" }).click();
    const detail = user.locator(".task-detail");
    await detail.getByRole("button", { name: "取消任务" }).click();
    await user.getByRole("dialog").last().getByRole("button", { name: "取消任务" }).click();
    await toast(user, "任务已取消");
    await expect(detail).toContainText("已取消");
    await shot(user, "35-task-cancelled");
    await detail.getByRole("button", { name: /关\s?闭/ }).last().click();
    await modalGone(user);
    const t = await toolboxToken();
    const list = await api<any>("GET", "/tasks", t);
    const mine = (Array.isArray(list.json.data) ? list.json.data : list.json.data.tasks).filter((x: any) => x.prompt.includes(RUN));
    expect(mine.filter((x: any) => x.status === "cancelled").length).toBe(2);
});

test("36 已提交给模型的任务不显示取消，接口拒绝取消", async () => {
    const t = await toolboxToken();
    const mine = async () => {
        const data = (await api<any>("GET", "/tasks", t)).json.data;
        return (Array.isArray(data) ? data : data.tasks).find((x: any) => x.prompt.includes(`甲任务${RUN}`));
    };
    await expect.poll(async () => { const x = await mine(); return Boolean(x.providerRequestId) || x.status === "succeeded"; }, { timeout: 60_000 }).toBe(true);
    const task = await mine();
    const res = await api("POST", `/tasks/${task.id}/cancel`, t);
    expect(res.status).toBeGreaterThanOrEqual(400);
    await user.reload();
    await user.getByRole("button", { name: /^全部/ }).or(user.locator(".task-center-status-filter").getByText("全部")).first().click();
    await expect(taskRow(`甲任务${RUN}`)).toBeVisible();
    await expect(taskRow(`甲任务${RUN}`).getByRole("button", { name: "取消任务" })).toHaveCount(0);
});

test("37 重试已取消的任务 → 重新排队并完成", async () => {
    await setConcurrency(null);
    await user.locator(".task-center-status-filter").getByText("失败/取消").click();
    await taskRow(`丙任务${RUN}`).getByRole("button", { name: "重试任务" }).click();
    await toast(user, "任务已在队列中");
    const t = await toolboxToken();
    await expect.poll(async () => {
        const data = (await api<any>("GET", "/tasks", t)).json.data;
        return (Array.isArray(data) ? data : data.tasks).filter((x: any) => x.prompt.includes(RUN) && x.status === "succeeded").length;
    }, { timeout: 120_000, intervals: [2000] }).toBe(2);
    await user.reload();
    await user.locator(".task-center-status-filter").getByText("已完成").click();
    await expect(taskRow(`丙任务${RUN}`)).toContainText("已完成");
    await shot(user, "37-task-retried");
});

test("38 筛选：状态、类型、模型、画布、搜索；清除", async () => {
    await user.locator(".task-center-status-filter").getByText("失败/取消").click();
    await expect(taskRow(`乙任务${RUN}`)).toBeVisible();
    await expect(taskRow(`甲任务${RUN}`)).toHaveCount(0);
    await user.locator(".task-center-status-filter").getByText("全部").click();
    await pickOption(user, "全部类型", "图片");
    await expect(taskRow(`甲任务${RUN}`)).toHaveCount(0);
    await pickOption(user, "图片", "视频");
    await expect(taskRow(`甲任务${RUN}`)).toBeVisible();
    await pickOption(user, "全部模型", "Seedance");
    await expect(taskRow(`甲任务${RUN}`)).toBeVisible();
    await user.getByLabel("搜索任务、模型或画布").first().fill(`甲任务${RUN}`);
    await expect(user.locator("article.task-center-row")).toHaveCount(1);
    await shot(user, "38-task-filter");
    await user.getByLabel("搜索任务、模型或画布").first().fill("zzz不存在");
    await expect(user.locator("article.task-center-row")).toHaveCount(0);
    await user.getByRole("button", { name: /清除/ }).last().click();
    await expect(taskRow(`乙任务${RUN}`)).toBeVisible();
});

test("39 视图：列表 / 网格、按画布分组，刷新后保持", async () => {
    await user.getByRole("switch").first().click();
    await expect(user.locator(".task-center-group").first()).toBeVisible();
    await shot(user, "39-task-group");
    await user.locator("[title='网格视图'], [aria-label='网格视图']").first().click();
    await expect(user.locator(".task-center-card").first()).toBeVisible();
    await user.reload();
    await expect(user.locator(".task-center-card").first()).toBeVisible({ timeout: 30_000 });
    await expect(user.locator(".task-center-card .task-center-video-thumb img").first()).toBeVisible({ timeout: 30_000 }); // 视频首帧缩略图
    await shot(user, "39-task-grid");
    await user.locator("[title='列表视图'], [aria-label='列表视图']").first().click();
    if ((await user.getByRole("switch").first().getAttribute("aria-checked")) === "true") await user.getByRole("switch").first().click();
});

test("40 任务详情：结果播放、日志、复制任务 ID；失败任务可导出诊断", async () => {
    await taskRow(`甲任务${RUN}`).getByRole("button", { name: "查看详情" }).click();
    const detail = user.locator(".task-detail");
    const video = detail.locator("video").first();
    await expect.poll(() => video.evaluate((el: HTMLVideoElement) => el.readyState), { timeout: 30_000 }).toBeGreaterThan(0);
    await expect(detail).toContainText("日志");
    await detail.locator(".task-detail-id").click();
    await toast(user, "已复制");
    await shot(user, "40-task-detail");
    await detail.getByRole("button", { name: /关\s?闭/ }).last().click();
    await modalGone(user);
    await taskRow(`乙任务${RUN}`).getByRole("button", { name: "查看详情" }).click();
    await user.locator(".task-detail").getByRole("button", { name: "导出诊断包" }).click();
    await user.waitForURL(/settings\?section=diagnostics/);
    await expect(user.locator("main").first()).toContainText("导出日志协助排查", { timeout: 30_000 });
    await shot(user, "40-task-diagnostics");
});

test("41 生成的视频自动进素材库：封面能显示、档案里能播放", async () => {
    await user.goto("/yingce-canvas/assets");
    await user.getByRole("complementary", { name: "素材分类" }).getByRole("button", { name: /^视频/ }).click();
    const card = assetCard(user, `甲任务${RUN}`);
    const ready = (root: ReturnType<Page["locator"]>) => expect.poll(() => root.locator("video").first().evaluate((el: HTMLVideoElement) => el.readyState), { timeout: 30_000 }).toBeGreaterThan(0);
    await ready(card);
    await card.getByRole("button", { name: /^查看素材/ }).click();
    await ready(user.locator(".library-drawer"));
    await shot(user, "41-asset-video");
    await user.keyboard.press("Escape");
});

test("42 全程没有页面脚本错误，本模块没有 404", async () => {
    expect(scriptErrors).toEqual([]);
    // 新素材首次同步前，前端会先 GET /assets/<id> 探测服务端有没有（404 = 没有，随后创建），属上游设计
    expect([...new Set(notFound)].filter((line) => !/^GET \/yingce-canvas\/api\/assets\/[^/]+$/.test(line))).toEqual([]);
});
