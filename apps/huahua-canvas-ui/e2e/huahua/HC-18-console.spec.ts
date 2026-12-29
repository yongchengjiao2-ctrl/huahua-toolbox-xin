// HC-18 走查：画布运维迁入花花站长后台。编号与 docs/huahua-canvas/reports/HC-18.md 一致，环境见本目录 README.md
// （--admin-dir 指向 apps/webmaster-admin，且先构建过 apps/webmaster-admin-ui）。
import * as fs from "node:fs";
import * as path from "node:path";
import { expect, test, type Browser, type FrameLocator, type Page } from "playwright/test";
import { BASE, openCanvasContext, shot, toolboxToken, USER, USER2 } from "./helpers";
import { OPS_KEYS, OPS_PAGES } from "../../../webmaster-admin-ui/src/pages/canvas/ops-pages";

const ADMIN = { username: process.env.ADMIN_USER || "hc18_boss", password: process.env.ADMIN_PASS || "Hc18-boss-2026", displayName: "花花站长" };
const JSON_HEADERS = { "content-type": "application/json" };
const OPS_API = "/yingce-canvas-admin/api";
const APP_API = "/yingce-canvas/api";
// 512×512 纯色 PNG
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAgAAAAIACAIAAAB7GkOtAAAFn0lEQVR42u3VMQ0AAAgEsXeEHeQiDQ+sNKmCWy7TBcBDkQDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADADAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADADAAFQAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAMAAVAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAwAAkADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADADAAFQAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAMQAUAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADADAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADADAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwAwAAAMAAADAMAAADAAAAwAAAMAwAAAMAAADAAAAwDAAAAwAAAMAAADAMAAADAAAAwAgJsFwGFMpezi6hgAAAAASUVORK5CYII=", "base64");

type Reply = { status: number; body: { code?: number; msg?: string; data?: any } | null };

function recorder(group: string) {
    const ok: string[][] = [];
    const failed: string[][] = [];
    return {
        async item(page: Page, id: string, name: string, run: () => Promise<string | void>) {
            // ONLY=C12,C14 只跑指定几项，便于复查
            if (process.env.ONLY && !process.env.ONLY.split(",").includes(id)) return;
            try {
                const note = (await run()) || "";
                ok.push([id, name, note]);
                console.log(`✅ ${id} ${name}${note ? `：${note}` : ""}`);
            } catch (error) {
                const note = String(error instanceof Error ? error.message : error).slice(0, 500);
                failed.push([id, name, note]);
                console.log(`❌ ${id} ${name}：${note}`);
            }
            await shot(page, id);
        },
        finish() {
            if (process.env.SHOT_DIR) fs.writeFileSync(path.join(process.env.SHOT_DIR, `results-${group}.json`), JSON.stringify({ ok, failed }, null, 2));
            expect(failed, JSON.stringify(failed, null, 2)).toEqual([]);
        },
    };
}

async function openConsole(browser: Browser, hash = "/canvasData/overview") {
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) });
    const token = await toolboxToken(ADMIN);
    const context = await browser.newContext({ baseURL: BASE, viewport: { width: 1440, height: 900 }, locale: "zh-CN", deviceScaleFactor: Number(process.env.SHOT_SCALE || 1) });
    await context.addInitScript((value) => localStorage.setItem("hh-webmaster-admin-token", value), token);
    // 记下内嵌页渲染完成后报告的地址，goTab 用
    await context.addInitScript(() => {
        if (window.parent === window) window.addEventListener("message", (event) => { if (event.data?.type === "huahua-ops:route") (window as any).__opsRoute = event.data.path; });
    });
    const page = await context.newPage();
    const problems: string[] = [];
    page.on("pageerror", (error) => problems.push(`pageerror ${error.message}`));
    page.on("response", (response) => {
        if (response.status() >= 400 && response.url().includes("/yingce-canvas")) problems.push(`${response.status()} ${response.request().method()} ${response.url().replace(BASE, "")}`);
    });
    await page.goto(`/admin/next/#${hash}`);
    const ops = page.frameLocator(".hc18-frame iframe");
    await ops.locator(".admin-page-title").waitFor({ timeout: 40_000 });
    return { context, page, ops, token, problems };
}

/** 在后台里点左侧导航和页内分栏（不改地址栏）。 */
async function goTab(page: Page, ops: FrameLocator, key: keyof typeof OPS_PAGES, value: string) {
    const def = OPS_PAGES[key];
    const tab = def.tabs.find((item) => item.value === value)!;
    await page.locator(".adm-sidebar").getByRole("link", { name: def.label, exact: true }).click();
    await page.getByLabel(`${def.label}分栏`).getByText(tab.label, { exact: true }).click();
    await expect.poll(() => page.frames().find((frame) => frame.url().includes("/yingce-canvas-admin/"))?.url().replace(/.*yingce-canvas-admin/, "").replace(/[?#].*/, ""), { timeout: 15_000 }).toBe(tab.path);
    // 地址先变、内容渲染完才换页（HC-17b）：只等地址会提前返回，马上切回原分栏时原页面没卸载过，列表不会重读
    await expect.poll(() => page.evaluate(() => (window as any).__opsRoute), { timeout: 15_000 }).toBe(tab.path);
    await ops.locator(".admin-page-title").waitFor({ timeout: 15_000 });
    return tab;
}

const call = (page: Page, base: string, method: string, route: string, body?: unknown): Promise<Reply> =>
    page.evaluate(
        async ([m, url, b]) => {
            const res = await fetch(url as string, { method: m as string, headers: b === null ? {} : { "content-type": "application/json" }, body: b === null ? undefined : JSON.stringify(b) });
            return { status: res.status, body: await res.json().catch(() => null) };
        },
        [method, `${base}${route}`, body ?? null] as const,
    );

/** 站长后台通道：写入必须成功。 */
async function admin(page: Page, method: string, route: string, body?: unknown) {
    const r = await call(page, OPS_API, method, `/admin${route}`, body);
    expect(r.body?.code, `${method} ${route} → ${r.status} ${r.body?.msg}`).toBe(0);
    return r.body?.data;
}
/** 画布里的普通用户看到的内容。 */
async function seen(page: Page, route: string) {
    const r = await call(page, APP_API, "GET", route);
    expect(r.body?.code, `GET ${route} → ${r.status} ${r.body?.msg}`).toBe(0);
    return JSON.stringify(r.body?.data);
}

async function uploadImage(page: Page, base: string) {
    const data = await page.evaluate(
        async ([url, b64]) => {
            const form = new FormData();
            form.append("file", new File([Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))], "hc18.png", { type: "image/png" }));
            form.append("kind", "image");
            const res = await fetch(url, { method: "POST", body: form });
            return res.json();
        },
        [`${base}/resources`, PNG.toString("base64")] as const,
    );
    expect(data.code, data.msg).toBe(0);
    return data.data.resource.id as string;
}

test("HC-18 P 权限", async ({ browser }) => {
    const { item, finish } = recorder("permission");
    const boss = await openConsole(browser);
    const me = await (await fetch(`${BASE}/api/v1/auth/me`, { headers: { authorization: `Bearer ${boss.token}` } })).json();
    const adminId = me.user?.id || me.id;
    const denied = async (page: Page) => {
        await page.goto(`/yingce-canvas-admin/admin/announcements?hh_role=admin&hh_uid=${adminId}`);
        await expect(page.getByRole("heading", { name: "无权限" })).toBeVisible();
        for (const [method, route] of [["GET", "/admin/users"], ["POST", "/admin/announcements"], ["PATCH", "/admin/settings/features"], ["POST", "/admin/huahua-sync"], ["POST", "/internal/huahua-sync"], ["GET", "/auth/session"]]) {
            const r = await call(page, OPS_API, method, `${route}?hh_role=admin&hh_uid=${adminId}`, method === "GET" ? undefined : {});
            expect([401, 403], `${method} ${route}`).toContain(r.status);
        }
    };
    const member = await openCanvasContext(browser, USER);
    const memberToken = await toolboxToken(USER);
    await item(member.page, "P01", "普通用户：换不到运维 Cookie，打不开页面，接口全部拒绝", async () => {
        const res = await fetch(`${BASE}/api/v1/portal/admin/yingce/canvas-ops/session?hh_role=admin`, { method: "POST", headers: { authorization: `Bearer ${memberToken}`, "X-Huahua-Role": "admin", "X-Admin-Reason": "maintenance" } });
        expect(res.status).toBe(403);
        expect(res.headers.get("set-cookie")).toBeNull();
        await denied(member.page);
    });
    await item(member.page, "P02", "普通用户把自己的令牌塞进运维 Cookie，再加伪造参数和请求头", async () => {
        await member.context.addCookies([{ name: "huahua_canvas_ops", value: memberToken, domain: new URL(BASE).hostname, path: "/yingce-canvas-admin" }]);
        await member.context.setExtraHTTPHeaders({ "X-Huahua-Role": "admin", "X-Huahua-User-ID": adminId });
        await denied(member.page);
    });
    await item(member.page, "P03", "普通用户登录站长后台：被拒绝，看不到任何运维页", async () => {
        const page = await member.context.newPage();
        await page.addInitScript((value) => localStorage.setItem("hh-webmaster-admin-token", value), memberToken);
        await page.goto("/admin/next/#/canvasPeople/announcements");
        await expect(page.locator(".adm-sidebar")).toHaveCount(0);
        await expect(page.locator("iframe")).toHaveCount(0);
        await page.close();
    });
    await member.context.close();
    await item(boss.page, "P04", "站长：退出登录后运维 Cookie 被清掉", async () => {
        const has = async () => (await boss.context.cookies(`${BASE}/yingce-canvas-admin/`)).some((cookie) => cookie.name === "huahua_canvas_ops");
        expect(await has()).toBe(true);
        await boss.page.locator(".adm-me").click();
        await boss.page.getByText("退出登录").click();
        await expect.poll(has).toBe(false);
    });
    await boss.context.close();
    finish();
});

test("HC-18 N 导航与全部页面", async ({ browser }) => {
    test.setTimeout(240_000);
    const { item, finish } = recorder("pages");
    const { context, page, ops, problems } = await openConsole(browser);
    let index = 0;
    for (const key of OPS_KEYS)
        for (const tab of OPS_PAGES[key].tabs) {
            index += 1;
            await item(page, `N${String(index).padStart(2, "0")}`, `${OPS_PAGES[key].label} → ${tab.label}`, async () => {
                const before = problems.length;
                await goTab(page, ops, key, tab.value);
                await page.waitForLoadState("networkidle").catch(() => undefined);
                await page.waitForTimeout(400);
                await expect(ops.locator(".admin-page-root")).not.toContainText(/影策|读取失败|加载失败|由花花工具箱统一管理/);
                await expect(ops.locator(".admin-sidebar")).toBeHidden();
                expect(new URL(page.url()).hash).toBe(`#/${key}/${tab.value}`);
                expect(problems.slice(before)).toEqual([]);
            });
        }
    await item(page, "N40", "内嵌页里点链接，后台的导航和分栏跟着走；浏览器后退能回来；刷新停在原页", async () => {
        await goTab(page, ops, "canvasCommerce", "library");
        await ops.getByText("行业品类", { exact: true }).first().click();
        await expect.poll(() => new URL(page.url()).hash).toBe("#/canvasCommerce/library/categories");
        await page.reload();
        await ops.locator(".admin-page-title").waitFor();
        expect(page.frames().some((frame) => frame.url().endsWith("/admin/ecommerce/library/categories"))).toBe(true);
        await goTab(page, ops, "canvasSettings", "features");
        await page.goBack();
        await expect.poll(() => new URL(page.url()).hash).toContain("#/canvasSettings");
    });
    await item(page, "N41", "快速连点分栏：最后停在最后点的那个，不来回跳", async () => {
        const bar = page.getByLabel("画布设置分栏");
        await page.locator(".adm-sidebar").getByRole("link", { name: "画布设置", exact: true }).click();
        for (const label of ["站点及外观", "存储服务", "数据库备份", "响应拦截", "功能开放"]) await bar.getByText(label, { exact: true }).click();
        await page.waitForTimeout(3500);
        expect(new URL(page.url()).hash).toBe("#/canvasSettings/features");
        await expect(ops.locator(".admin-page-title")).toContainText("功能开放");
    });
    await item(page, "N42", "切换浅色：内嵌页跟着变，画布用户自己的主题不受影响", async () => {
        await page.locator(".adm-me").click();
        await page.getByText("切换到浅色").click();
        await expect(ops.locator("html")).not.toHaveClass(/dark/);
        expect(await page.evaluate(() => localStorage.getItem("yingce:theme_store"))).toBeNull();
        await page.keyboard.press("Escape");
    });
    await item(page, "N43", "Ctrl K 搜「公告」能直接到公告与用户", async () => {
        await page.keyboard.press("Control+k");
        await page.keyboard.type("横幅");
        await page.getByText("公告与用户", { exact: true }).last().click();
        await expect.poll(() => new URL(page.url()).hash).toContain("#/canvasPeople");
    });
    expect(problems).toEqual([]);
    await context.close();
    finish();
});

test("HC-18 M 画布内的变化", async ({ browser }) => {
    const { item, finish } = recorder("canvas");
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) });
    const boss = await openCanvasContext(browser, ADMIN, "/yingce-canvas/canvas?list=1");
    await item(boss.page, "M01", "站长在画布里也没有「画布运维」入口，旧地址给说明", async () => {
        await boss.page.waitForLoadState("networkidle").catch(() => undefined);
        const account = boss.page.locator(".workspace-topbar-account, .app-workspace-account-button").first();
        if (await account.count()) await account.click();
        await boss.page.waitForTimeout(500);
        await expect(boss.page.getByText("画布运维", { exact: true })).toHaveCount(0);
        await boss.page.goto("/yingce-canvas/admin/announcements");
        await expect(boss.page.getByText("画布运维已移到花花站长后台")).toBeVisible({ timeout: 20_000 });
    });
    await boss.context.close();
    const user = await openCanvasContext(browser, USER, "/yingce-canvas/settings?section=legacy-data");
    await item(user.page, "M02", "设置 → 旧版画布数据：点过「不再提示」后重新检查、一键迁移", async () => {
        const pane = user.page.getByTestId("huahua-legacy-data");
        await expect(pane).toBeVisible({ timeout: 30_000 });
        const before = await call(user.page, APP_API, "POST", "/huahua/legacy-data/dismiss");
        test.skip(!before.body?.data?.sources?.length, "没有准备旧数据样本（HUAHUA_YINGCE_LEGACY_DIRS）");
        await pane.getByRole("button", { name: "重新检查旧版画布数据" }).click();
        await expect(pane).toContainText("之前选过「不再提示」");
        await shot(user.page, "M02-before");
        await pane.getByRole("button", { name: "一键迁移" }).click();
        await expect(pane).toContainText("已迁移", { timeout: 60_000 });
        expect(await seen(user.page, "/canvas-projects")).toContain("旧版画布 破庙夜战");
    });
    expect(user.errors).toEqual([]);
    await user.context.close();
    finish();
});

test("HC-18 C 增删改查并在画布里生效", async ({ browser }) => {
    test.setTimeout(420_000);
    const { item, finish } = recorder("crud");
    const { context, page, ops } = await openConsole(browser);
    const user = await openCanvasContext(browser, USER2);
    const u = user.page;
    const tag = `走查${Date.now() % 1_000_000}`;

    await item(page, "C01", "系统公告：界面发布 → 用户画布里弹出 → 改 → 关闭", async () => {
        await goTab(page, ops, "canvasPeople", "announcements");
        await ops.getByRole("button", { name: "发布公告" }).first().click();
        const dialog = ops.getByRole("dialog");
        await dialog.getByRole("textbox").first().fill(`公告${tag}`);
        await dialog.locator("[contenteditable=true], textarea").last().fill("从站长后台发布");
        await dialog.getByRole("button", { name: "核对并继续" }).click();
        await ops.getByRole("button", { name: "确认发布" }).click();
        await expect(ops.getByText(`公告${tag}`).first()).toBeVisible();
        const row = (await admin(page, "GET", `/announcements?keyword=${encodeURIComponent(tag)}`)).announcements[0];
        await u.goto("/yingce-canvas/canvas?list=1");
        await expect(u.getByText(`公告${tag}`).first()).toBeVisible({ timeout: 30_000 });
        await shot(u, "C01-canvas");
        await admin(page, "PATCH", `/announcements/${row.id}`, { title: `公告改${tag}`, content: row.content, level: row.level });
        expect(await seen(u, "/announcements")).toContain(`公告改${tag}`);
        await admin(page, "POST", `/announcements/${row.id}/close`);
        expect(await seen(u, "/announcements")).not.toContain(`公告改${tag}`);
    });
    await item(page, "C02", "常驻通知：新建 → 画布顶部出现 → 改 → 删除后消失", async () => {
        const { banner } = await admin(page, "POST", "/banner-announcements", { title: `横幅${tag}`, status: "active", noticeType: "notice" });
        await goTab(page, ops, "canvasPeople", "banners");
        await expect(ops.getByText(`横幅${tag}`).first()).toBeVisible();
        await u.goto("/yingce-canvas/create");
        await expect(u.getByText(`横幅${tag}`).first()).toBeVisible({ timeout: 30_000 });
        await shot(u, "C02-canvas");
        await admin(page, "PUT", `/banner-announcements/${banner.id}`, { title: `横幅改${tag}`, status: "active" });
        expect(await seen(u, "/banner-announcements")).toContain(`横幅改${tag}`);
        await admin(page, "DELETE", `/banner-announcements/${banner.id}`);
        expect(await seen(u, "/banner-announcements")).not.toContain(tag);
    });
    await item(page, "C03", "用户反馈：用户提交 → 后台回复 → 用户看到回复 → 归档、删除", async () => {
        const sent = await call(u, APP_API, "POST", "/feedbacks", { type: "suggestion", title: `反馈${tag}`, content: "画布很好用，希望更好" });
        expect(sent.body?.code, sent.body?.msg).toBe(0);
        const id = sent.body!.data.id;
        await goTab(page, ops, "canvasPeople", "feedbacks");
        await expect(ops.getByText(`反馈${tag}`).first()).toBeVisible();
        await admin(page, "PATCH", `/feedbacks/${id}`, { status: "resolved", adminReply: `已处理${tag}` });
        expect(await seen(u, "/feedbacks/my")).toContain(`已处理${tag}`);
        await admin(page, "POST", `/feedbacks/${id}/archive`);
        await admin(page, "DELETE", `/feedbacks/${id}`);
        expect(await seen(u, "/feedbacks/my")).not.toContain(`反馈${tag}`);
    });
    await item(page, "C04", "画布用户：停用后打不开画布，启用后恢复", async () => {
        await goTab(page, ops, "canvasPeople", "users");
        const row = ops.locator("tr", { hasText: `@${USER2.username}` });
        await row.getByRole("button", { name: "停用" }).click();
        await ops.getByRole("button", { name: "确认停用" }).click();
        await expect(row.getByText("已停用")).toBeVisible();
        expect((await call(u, APP_API, "GET", "/canvas-projects")).body?.code).not.toBe(0);
        await row.getByRole("button", { name: "启用" }).click();
        await ops.getByRole("button", { name: "确认启用" }).click();
        await expect(row.getByText("已启用")).toBeVisible();
        expect((await call(u, APP_API, "GET", "/canvas-projects")).body?.code).toBe(0);
    });
    await item(page, "C05", "Agent 记忆：用户在画布里写的记忆，后台能查到", async () => {
        const doc = JSON.parse(await seen(u, "/agent/memory"));
        const put = await call(u, APP_API, "PUT", "/agent/memory", { revision: doc.revision, entries: [{ section: "user", text: `喜欢冷色${tag}` }] });
        expect(put.body?.code, put.body?.msg).toBe(0);
        await goTab(page, ops, "canvasPeople", "lessons");
        expect(JSON.stringify(await admin(page, "GET", "/agent-memory-documents"))).toContain(`喜欢冷色${tag}`);
    });
    let officialId = "";
    await item(page, "C06", "官方素材库：新建、发布 → 用户素材库里能看到 → 改名、下架后消失", async () => {
        const resourceId = await uploadImage(page, OPS_API);
        const created = await admin(page, "POST", "/official-assets", { resourceId, title: `官方素材${tag}`, mediaType: "image", category: "character", tags: ["走查"] });
        officialId = (created.asset ?? created.item ?? created).id;
        await admin(page, "PATCH", `/official-assets/${officialId}/publish`, {});
        await goTab(page, ops, "canvasContent", "official-assets");
        await expect(ops.getByText(`官方素材${tag}`).first()).toBeVisible();
        expect(await seen(u, `/official-assets?q=${encodeURIComponent(tag)}`)).toContain(`官方素材${tag}`);
        await admin(page, "PATCH", `/official-assets/${officialId}`, { title: `官方素材改${tag}` });
        expect(await seen(u, `/official-assets?q=${encodeURIComponent(tag)}`)).toContain(`官方素材改${tag}`);
        await admin(page, "PATCH", `/official-assets/${officialId}/unpublish`, {});
        expect(await seen(u, `/official-assets?q=${encodeURIComponent(tag)}`)).not.toContain(tag);
    });
    await item(page, "C07", "官方素材库：草稿可删除", async () => {
        const created = await admin(page, "POST", "/official-assets", { resourceId: await uploadImage(page, OPS_API), title: `草稿${tag}`, mediaType: "image" });
        const id = (created.asset ?? created.item ?? created).id;
        await admin(page, "DELETE", `/official-assets/${id}`);
        expect(JSON.stringify(await admin(page, "GET", `/official-assets?q=${encodeURIComponent(`草稿${tag}`)}`))).not.toContain(id);
    });
    await item(page, "C08", "提示词模板：新建一版、改名并启用 → 用户的提示词偏好用新版 → 换回原版并删除", async () => {
        const { templates } = await admin(page, "GET", "/prompt-templates");
        const base = templates.find((entry: any) => entry.enabled);
        const { template } = await admin(page, "POST", "/prompt-templates", { operation: base.operation, name: `草稿${tag}`, content: base.content, enabled: false });
        await admin(page, "PATCH", `/prompt-templates/${template.id}`, { operation: base.operation, name: `模板${tag}`, content: base.content, enabled: true });
        await goTab(page, ops, "canvasContent", "prompt-templates");
        expect(await seen(u, "/settings/prompt-templates")).toContain(`模板${tag}`);
        await admin(page, "PATCH", `/prompt-templates/${base.id}`, { operation: base.operation, name: base.name, content: base.content, enabled: true });
        await admin(page, "DELETE", `/prompt-templates/${template.id}`);
        expect(await seen(u, "/settings/prompt-templates")).not.toContain(tag);
    });
    await item(page, "C09", "姿势库：上传 → 用户选用列表出现 → 改名、停用、删除", async () => {
        const id = await page.evaluate(
            async ([url, b64, name]) => {
                const form = new FormData();
                form.append("file", new File([Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))], "pose.png", { type: "image/png" }));
                for (const [k, v] of Object.entries({ name, system: "走查体系", category: "站姿", angle: "front", code: "hc18" })) form.append(k, v);
                const body = await (await fetch(url, { method: "POST", body: form })).json();
                if (body.code !== 0) throw new Error(body.msg);
                return body.data.item.id as string;
            },
            [`${OPS_API}/admin/pose-library/items`, PNG.toString("base64"), `姿势${tag}`] as const,
        );
        await goTab(page, ops, "canvasContent", "pose-library");
        await expect(ops.getByText(`姿势${tag}`).first()).toBeVisible();
        expect(await seen(u, "/pose-library/poses")).toContain(`姿势${tag}`);
        await admin(page, "PATCH", `/pose-library/items/${id}`, { name: `姿势改${tag}` });
        expect(await seen(u, "/pose-library/poses")).toContain(`姿势改${tag}`);
        await admin(page, "PATCH", `/pose-library/items/${id}`, { enabled: false });
        expect(await seen(u, "/pose-library/poses")).not.toContain(tag);
        await admin(page, "DELETE", `/pose-library/items/${id}`);
    });
    await item(page, "C10", "存储资源：查到上传的文件并删除", async () => {
        const id = await uploadImage(page, OPS_API);
        await goTab(page, ops, "canvasContent", "resources");
        expect(JSON.stringify(await admin(page, "GET", "/resources?page=1&pageSize=50"))).toContain(id);
        await admin(page, "POST", "/resources/delete", { resourceIds: [id] });
        expect(JSON.stringify(await admin(page, "GET", "/resources?page=1&pageSize=50"))).not.toContain(id);
    });
    await item(page, "C11", "工作台工具：新建 → 用户工作台出现 → 改名 → 下架后消失", async () => {
        const { tools } = await admin(page, "GET", "/workbench/tools?kind=image");
        const { kind, categoryId, subtitle, description, sortOrder } = tools[0];
        const base = { kind, categoryId, subtitle, description, sortOrder, capability: tools[0].capability ?? {}, guide: tools[0].guide ?? {} };
        const { tool } = await admin(page, "POST", "/workbench/tools", { ...base, name: `工具${tag}`, enabled: true });
        await goTab(page, ops, "canvasSkills", "workbench");
        expect(await seen(u, "/workbench/tools?kind=image")).toContain(`工具${tag}`);
        await admin(page, "PATCH", `/workbench/tools/${tool.id}`, { ...base, name: `工具改${tag}`, enabled: true });
        expect(await seen(u, "/workbench/tools?kind=image")).toContain(`工具改${tag}`);
        await admin(page, "POST", `/workbench/tools/${tool.id}/unpublish`);
        expect(await seen(u, "/workbench/tools?kind=image")).not.toContain(tag);
    });
    await item(page, "C12", "MCP：市场模板新建 → 用户市场里出现 → 改 → 删除", async () => {
        const input = { name: `MCP${tag}`, description: "走查", homepage: "", transport: "streamable_http", serverUrl: "https://1.1.1.1/mcp", headers: {}, parameters: [], published: true };
        const created = await admin(page, "POST", "/mcp/catalog", input);
        await goTab(page, ops, "canvasSkills", "mcp");
        await ops.getByText("市场管理", { exact: true }).click();
        await expect(ops.getByText(`MCP${tag}`).first()).toBeVisible();
        expect(await seen(u, "/agent/mcp/catalog")).toContain(`MCP${tag}`);
        await admin(page, "PUT", `/mcp/catalog/${created.id}`, { ...input, name: `MCP改${tag}` });
        expect(await seen(u, "/agent/mcp/catalog")).toContain(`MCP改${tag}`);
        await admin(page, "DELETE", `/mcp/catalog/${created.id}`);
        expect(await seen(u, "/agent/mcp/catalog")).not.toContain(tag);
    });
    await item(page, "C13", "插件管理：停用一个插件后用户插件中心同步变化，再恢复", async () => {
        const data = await admin(page, "GET", "/plugins");
        const list: any[] = data.plugins ?? data.items ?? data.states ?? data;
        const target = list.find((entry) => entry.available !== false) ?? list[0];
        const id = target.pluginId ?? target.id ?? target.manifest?.id;
        const before = await seen(u, "/plugins/status");
        await admin(page, "PUT", `/plugins/${encodeURIComponent(id)}/availability`, { available: false });
        expect(await seen(u, "/plugins/status")).not.toBe(before);
        await admin(page, "PUT", `/plugins/${encodeURIComponent(id)}/availability`, { available: true });
        await goTab(page, ops, "canvasSkills", "plugins");
    });
    await item(page, "C14", "技能管理：建技能 → 用户技能库出现 → 停用后消失 → 删除", async () => {
        const r = await call(page, OPS_API, "POST", "/skills", { skillName: `技能${tag}`, description: "走查技能", instruction: "按要求写。", tag: "creative", isPrivate: false, markdownUrl: "", showcaseMedia: [], extraInfo: "" });
        expect(r.body?.code, r.body?.msg).toBe(0);
        const id = r.body!.data.skill.skillId ?? r.body!.data.skill.id;
        await goTab(page, ops, "canvasSkills", "skills");
        await expect(ops.getByText(`技能${tag}`).first()).toBeVisible();
        const library = `/skills?page=1&pageSize=50&keyword=${encodeURIComponent(tag)}`;
        expect(await seen(u, library)).toContain(id);
        await admin(page, "PATCH", `/skills/${id}/status`, { enabled: false });
        expect(await seen(u, library)).not.toContain(id);
        await admin(page, "DELETE", `/skills/${id}`);
        expect(JSON.stringify(await admin(page, "GET", `/skills?keyword=${encodeURIComponent(tag)}`))).not.toContain(id);
    });
    await item(page, "C20", "技能分类：新建 → 用户技能库同步 → 改名 → 停用后消失", async () => {
        const save = async (change: object) => {
            const { revision } = await admin(page, "GET", "/skill-curation");
            return admin(page, "PUT", "/skill-curation", { expectedRevision: revision, ...change });
        };
        const wasEnabled = (await admin(page, "GET", "/skill-curation")).enabled;
        if (!wasEnabled) await save({ enabled: true });
        const created = (await save({ category: { id: "", rootTag: "drama", name: `分类${tag}`, sortOrder: 0, enabled: true } })).categories.find((c: any) => c.name === `分类${tag}`);
        await goTab(page, ops, "canvasSkills", "curation");
        expect(await seen(u, "/skills/curation")).toContain(`分类${tag}`);
        await save({ category: { ...created, name: `类改${tag}` } });
        expect(await seen(u, "/skills/curation")).toContain(`类改${tag}`);
        await save({ category: { ...created, name: `类改${tag}`, enabled: false } });
        expect(await seen(u, "/skills/curation")).not.toContain(tag);
        if (!wasEnabled) await save({ enabled: false });
    });
    await item(page, "C21", "发现画布：把用户画布上架 → 发现页出现 → 改标题 → 下架、删除", async () => {
        // 用 M02 迁移来的那张画布做样本
        const canvasId = (await admin(page, "GET", "/discover/source-canvases?limit=30")).items[0].id;
        const { item: entry } = await admin(page, "POST", "/discover/canvases", { sourceCanvasId: canvasId, title: `灵感${tag}`, description: "走查", coverResourceId: await uploadImage(page, OPS_API), publishNow: true });
        await goTab(page, ops, "canvasContent", "discover");
        await expect(ops.getByText(`灵感${tag}`).first()).toBeVisible();
        const list = `/public/discover/canvases?q=${encodeURIComponent(tag)}`;
        expect(await seen(u, list)).toContain(`灵感${tag}`);
        await admin(page, "PATCH", `/discover/canvases/${entry.id}`, { title: `灵感改${tag}` });
        expect(await seen(u, list)).toContain(`灵感改${tag}`);
        await admin(page, "PATCH", `/discover/canvases/${entry.id}/unpublish`);
        expect(await seen(u, list)).not.toContain(tag);
        await admin(page, "DELETE", `/discover/canvases/${entry.id}`);
    });
    await item(page, "C22", "电商技能：停用、启用；数据库备份：下载密钥、手动备份并下载", async () => {
        const { skills } = await admin(page, "GET", "/ecommerce/skills");
        await admin(page, "PATCH", `/ecommerce/skills/${encodeURIComponent(skills[0].id)}`, { enabled: !skills[0].enabled });
        expect((await admin(page, "GET", "/ecommerce/skills")).skills.find((s: any) => s.id === skills[0].id).enabled).toBe(!skills[0].enabled);
        await admin(page, "PATCH", `/ecommerce/skills/${encodeURIComponent(skills[0].id)}`, { enabled: skills[0].enabled });
        const { key } = await admin(page, "GET", "/settings/database-backup");
        if (!key.configured) await admin(page, "POST", "/database-backups/key");
        const downloaded = await page.evaluate(async (url) => (await fetch(url)).status, `${OPS_API}/admin/database-backups/key/download`);
        expect(downloaded).toBe(200);
        const { backup } = await admin(page, "POST", "/database-backups");
        await goTab(page, ops, "canvasSettings", "backup");
        const status = async () => (await admin(page, "GET", "/database-backups?limit=30")).items.find((b: any) => b.id === backup.id)?.status;
        await expect.poll(status, { timeout: 90_000 }).toBe("succeeded");
        expect(await page.evaluate(async (url) => (await fetch(url)).status, `${OPS_API}/admin/database-backups/${backup.id}/download`)).toBe(200);
    });
    await item(page, "C15", "功能开放：界面关掉图片生成，用户入口消失，再打开", async () => {
        await goTab(page, ops, "canvasSettings", "features");
        const toggle = ops.getByRole("switch", { name: /^图片生成/ });
        await toggle.click();
        await expect(ops.getByText("图片生成已关闭").first()).toBeVisible();
        expect(await seen(u, "/features")).toContain('"imageWorkbenchEnabled":false');
        await toggle.click();
        await expect(ops.getByText("图片生成已开启").first()).toBeVisible();
        expect(await seen(u, "/features")).toContain('"imageWorkbenchEnabled":true');
        await expect(ops.getByRole("switch", { name: /^团队空间/ })).toBeDisabled();
    });
    await item(page, "C16", "响应拦截、绘图工具、资源与策略：改了能存、能读回，再还原", async () => {
        for (const [route, change, probe] of [
            ["/settings/response-interception", (s: any) => ({ enabled: true, rules: [{ contains: tag, replace: "已拦截" }] }), tag],
            ["/settings/drawing-engine", (s: any) => ({ defaultEngine: s.defaultEngine === "tldraw" ? "excalidraw" : "tldraw", tldrawLicenseKey: s.tldrawLicenseKey ?? "" }), ""],
        ] as const) {
            const before = (await admin(page, "GET", route)).setting;
            await admin(page, "PATCH", route, change(before));
            const after = (await admin(page, "GET", route)).setting;
            expect(JSON.stringify(after)).not.toBe(JSON.stringify(before));
            if (probe) expect(JSON.stringify(after)).toContain(probe);
            await admin(page, "PATCH", route, before);
        }
        const policy = (await admin(page, "GET", "/settings/runtime-policy")).setting;
        await admin(page, "PUT", "/settings/runtime-policy", policy);
        await admin(page, "DELETE", "/settings/runtime-policy");
        await goTab(page, ops, "canvasSettings", "interception");
    });
    await item(page, "C17", "站点及外观：改品牌名 → 画布公开外观立即变 → 恢复默认", async () => {
        const { setting } = await admin(page, "GET", "/settings/appearance");
        await admin(page, "PATCH", "/settings/appearance", { ...setting, brandName: `画布${tag}`, seoTitle: `画布${tag}` });
        await goTab(page, ops, "canvasSettings", "appearance");
        expect(await seen(u, "/public/appearance")).toContain(`画布${tag}`);
        await admin(page, "DELETE", "/settings/appearance");
        expect(await seen(u, "/public/appearance")).not.toContain(tag);
    });
    await item(page, "C18", "已同步模型：立即同步；请求明细、运行总览读得到", async () => {
        await goTab(page, ops, "canvasData", "models");
        await ops.getByRole("button", { name: "立即同步" }).click();
        await expect(ops.getByText(/已同步/).first()).toBeVisible({ timeout: 15_000 });
        await admin(page, "GET", "/api-logs?page=1&pageSize=20");
    });
    await item(page, "C19", "写操作都进了站长后台审计", async () => {
        await page.goto("/admin/next/#/system/audit");
        await expect(page.getByText(/yingce-canvas-admin\/api\/admin\//).first()).toBeVisible({ timeout: 15_000 });
    });
    await user.context.close();
    await context.close();
    finish();
});
