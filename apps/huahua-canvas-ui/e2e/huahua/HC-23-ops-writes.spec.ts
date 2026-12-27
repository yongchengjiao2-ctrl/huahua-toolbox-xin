// HC-23：补走 HC-18 没验证写操作的运维页——素材推荐审核（退回补充、重新提交、发布、拒绝）、
// 电商知识库（条目通过 / 拒绝、知识源停用 / 启用）、行业品类（上游只有浏览和搜索，没有编辑）。环境见本目录 README.md。
import { expect, test, type Browser, type FrameLocator, type Page } from "playwright/test";
import { BASE, openCanvasContext, shot, toolboxToken, USER } from "./helpers";

const ADMIN = { username: process.env.ADMIN_USER || "zhanzhang", password: process.env.ADMIN_PASS || "Zz-pass-2026", displayName: "花花站长" };
const RUN = Date.now().toString(36);
// 1×1 PNG
const PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

const call = (page: Page, base: string, method: string, route: string, body?: unknown) =>
    page.evaluate(
        async ([m, url, b]) => {
            const res = await fetch(url as string, { method: m as string, headers: b === null ? {} : { "content-type": "application/json" }, body: b === null ? undefined : JSON.stringify(b) });
            const json = await res.json().catch(() => null);
            if (json?.code !== 0) throw new Error(`${m} ${url} ${res.status} ${json?.msg}`);
            return json.data;
        },
        [method, `${base}${route}`, body ?? null] as const,
    );
const app = (page: Page, method: string, route: string, body?: unknown) => call(page, "/yingce-canvas/api", method, route, body);
const ops = (page: Page, method: string, route: string, body?: unknown) => call(page, "/yingce-canvas-admin/api", method, `/admin${route}`, body);

async function openConsole(browser: Browser, hash: string) {
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(ADMIN) });
    const token = await toolboxToken(ADMIN);
    const context = await browser.newContext({ baseURL: BASE, viewport: { width: 1440, height: 900 }, locale: "zh-CN" });
    await context.addInitScript((value) => localStorage.setItem("hh-webmaster-admin-token", value), token);
    const page = await context.newPage();
    await page.goto(`/admin/next/#${hash}`);
    const frame = page.frameLocator(".hc18-frame iframe");
    await frame.locator(".admin-page-title").waitFor({ timeout: 40_000 });
    return { page, frame };
}

/** 用户上传一张图片存成素材，再推荐为官方素材；返回推荐记录 ID。 */
async function recommend(user: Page, title: string) {
    const resourceId = await user.evaluate(async (b64) => {
        const form = new FormData();
        form.append("file", new File([Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))], "hc23.png", { type: "image/png" }));
        form.append("kind", "image");
        return (await (await fetch("/yingce-canvas/api/resources", { method: "POST", body: form })).json()).data.resource.id as string;
    }, PNG);
    const now = new Date().toISOString();
    const id = `hc23-${RUN}-${title}`;
    await app(user, "PUT", `/assets/${id}`, { asset: { id, kind: "image", title, coverUrl: "", tags: [], category: "scene", createdAt: now, updatedAt: now, data: { dataUrl: `/api/resources/${resourceId}/file`, storageKey: `resource:${resourceId}`, width: 1, height: 1, bytes: 70, mimeType: "image/png" } } });
    await user.goto("/yingce-canvas/assets");
    const card = user.locator("article, [role=listitem], .assets-card").filter({ hasText: title }).first();
    await card.waitFor({ timeout: 40_000 });
    await card.click({ button: "right" }).catch(() => undefined);
    const direct = user.getByRole("menuitem", { name: "推荐为官方素材" });
    if (!(await direct.isVisible().catch(() => false))) {
        await user.keyboard.press("Escape");
        await card.hover();
        await card.getByRole("button", { name: /更多/ }).first().click();
    }
    await direct.click();
    const dialog = user.getByRole("dialog");
    await dialog.getByRole("checkbox").check();
    await dialog.getByRole("button", { name: "提交审核" }).click();
    await expect(dialog).toBeHidden({ timeout: 20_000 });
}

const row = (frame: FrameLocator, text: string) => frame.locator("tbody tr.ant-table-row").filter({ hasText: text }).first();

test("W1 素材推荐审核：退回补充 → 用户重新提交 → 发布；拒绝", async ({ browser }) => {
    const user = (await openCanvasContext(browser, USER, "/yingce-canvas/assets")).page;
    await user.getByRole("button", { name: "新增素材" }).first().waitFor({ timeout: 60_000 });
    await recommend(user, `推荐甲${RUN}`);
    await recommend(user, `推荐乙${RUN}`);

    const { page, frame } = await openConsole(browser, "/canvasContent/recommendations");
    const confirm = async (button: string, title: string, note: string) => {
        await row(frame, title).getByRole("button", { name: button }).click();
        const modal = frame.getByRole("dialog").filter({ has: frame.getByPlaceholder("填写给推荐人的说明（选填）") });
        await modal.getByRole("textbox").fill(note);
        await modal.getByRole("button", { name: /确\s?认/ }).click();
        await expect(modal).toBeHidden({ timeout: 15_000 });
    };
    await confirm("退回补充", `推荐甲${RUN}`, "请补充来源");
    await confirm("拒绝", `推荐乙${RUN}`, "不合适");
    const list = async () => ((await ops(page, "GET", "/official-asset-recommendations?limit=100")) as { recommendations?: any[]; items?: any[] });
    const find = async (title: string) => {
        const data = await list();
        return Object.values(data).flat().find((item: any) => item?.assetTitle === title || item?.title === title) as any;
    };
    await expect.poll(async () => (await find(`推荐甲${RUN}`))?.status).toBe("changes_requested");
    await expect.poll(async () => (await find(`推荐乙${RUN}`))?.status).toBe("rejected");
    expect((await find(`推荐甲${RUN}`)).reviewerNote).toBe("请补充来源");
    await shot(page, "W1-reviewed");

    // 用户按退回意见重新提交，站长发布，用户的官方素材库里能看到
    await app(user, "POST", `/official-asset-recommendations/${(await find(`推荐甲${RUN}`)).id}/resubmit`, { note: "来源：自拍", consentVersion: "commercial-use-v1" });
    await page.reload();
    await row(frame, `推荐甲${RUN}`).getByRole("button", { name: "查看详情" }).click();
    await shot(page, "W1-publish-form");
    await frame.getByRole("button", { name: "确认发布" }).click();
    await expect.poll(async () => (await find(`推荐甲${RUN}`))?.status, { timeout: 20_000 }).toBe("approved");
    expect(JSON.stringify(await app(user, "GET", "/official-assets?limit=100"))).toContain(`推荐甲${RUN}`);
    await expect(frame.locator("body")).not.toContainText(/影策|出彩/);
});

test("W2 电商知识库：条目拒绝 / 通过、知识源停用 / 启用", async ({ browser }) => {
    const { page, frame } = await openConsole(browser, "/canvasCommerce/library");
    await frame.getByRole("tab", { name: /^知识源/ }).waitFor({ timeout: 30_000 });
    const source = frame.locator("tbody tr.ant-table-row").first();
    const name = ((await source.locator("td").nth(1).textContent()) || "").trim();
    await source.getByRole("button", { name: /停\s?用/ }).click();
    await expect(row(frame, name)).toContainText("已停用", { timeout: 15_000 });
    await shot(page, "W2-source-disabled");
    await row(frame, name).getByRole("button", { name: /启\s?用/ }).click();
    await expect(row(frame, name)).not.toContainText("已停用", { timeout: 15_000 });

    await frame.getByRole("tab", { name: /^知识条目/ }).click();
    const panel = frame.getByRole("tabpanel", { name: /^知识条目/ });
    const entry = panel.locator("tbody tr.ant-table-row").first();
    await entry.waitFor({ timeout: 20_000 });
    const stats = () => call(page, "/yingce-canvas-admin/api", "GET", "/ecommerce/knowledge/stats") as Promise<{ approvedCount: number; rejectedCount: number }>;
    const before = await stats();
    const title = ((await entry.locator("td").nth(1).locator("span, div, strong").first().textContent()) || "").trim();
    await entry.getByRole("button", { name: /拒\s?绝/ }).click();
    await expect.poll(async () => (await stats()).rejectedCount).toBe(before.rejectedCount + 1);
    expect((await stats()).approvedCount).toBe(before.approvedCount - 1);
    const rejected = (await call(page, "/yingce-canvas-admin/api", "GET", "/ecommerce/knowledge/entries?page=1&limit=50&status=rejected")) as { entries: Array<{ id: string; title: string }> };
    expect(rejected.entries.some((item) => title.includes(item.title) || item.title.includes(title))).toBe(true);
    // 在「已拒绝」里重新通过
    await panel.locator(".ant-select").first().click();
    await frame.locator(".ant-select-item-option").filter({ hasText: "已拒绝" }).click();
    await panel.locator("tbody tr.ant-table-row").first().getByRole("button", { name: /通\s?过/ }).click();
    await expect.poll(async () => (await stats()).approvedCount).toBe(before.approvedCount);
    await shot(page, "W2-entry-restored");
});

test("W3 行业品类：逐级浏览、搜索（上游没有编辑）", async ({ browser }) => {
    const { page, frame } = await openConsole(browser, "/canvasCommerce/library/categories");
    const search = frame.getByPlaceholder("搜索中文、英文品类或分类 ID");
    await search.waitFor({ timeout: 30_000 });
    const first = frame.locator("tbody tr.ant-table-row").first().getByRole("button").last();
    const name = ((await first.textContent()) || "").trim();
    await first.click();
    await expect(frame.locator(".ant-breadcrumb")).toContainText(name, { timeout: 15_000 });
    await search.fill("耳机");
    await search.press("Enter");
    await expect(frame.locator("tbody tr.ant-table-row").first()).toContainText("耳机", { timeout: 15_000 });
    await expect(frame.locator("body")).not.toContainText(/影策|出彩/);
    await shot(page, "W3-categories");
});
