// HC-17b 第 3 批复验：
//   A6  短剧剧情段 →「精修镜头 → 3D 导演台」→ 世界引擎打开（HC-16 报告留下的一项），关闭、刷新后可重新打开；
//   S   安全回归：普通用户 / 无令牌 / 伪造 hh_role、hh_uid、X-Huahua-* 请求头访问 /admin/*、/internal/*、站长后台通道 /yingce-canvas-admin/api/* 全部被拒。
// 网址导入访问本机 / 内网见 HC-14 第 33 步；伪造 X-Huahua-Acting-User 的计费见 scripts/huahua-canvas-hc21-billing-e2e.cjs。
import { expect, test, type Page } from "playwright/test";
import { BASE, canvasIdFromUrl, openCanvasContext, serverCanvas, shot, toolboxToken, USER, waitEditor } from "./helpers";

const ADMIN = { username: process.env.ADMIN_USER || "zhanzhang", password: process.env.ADMIN_PASS || "Admin-pass-2026", displayName: "站长" };
const JSON_HEADERS = { "content-type": "application/json" };
const API = `${BASE}/yingce-canvas/api`;

async function api(token: string, method: string, path: string, body?: unknown) {
    const res = await fetch(API + path, { method, headers: { ...JSON_HEADERS, Cookie: `huahua_canvas_token=${token}` }, body: body === undefined ? undefined : JSON.stringify(body) });
    const json = (await res.json()) as any;
    if (!res.ok || json.code) throw new Error(`${method} ${path} 失败：${res.status} ${JSON.stringify(json).slice(0, 300)}`);
    return json.data;
}

const closeButton = (page: Page) => page.getByRole("button", { name: "关闭世界引擎" });

test("A6 短剧剧情段 → 世界引擎打开", async ({ browser }) => {
    test.setTimeout(300_000);
    const token = await toolboxToken();
    const drama = await api(token, "POST", "/dramas", {
        name: `HC17b 剧情段 ${Date.now()}`,
        chapters: [{ title: "第一集", text: "镜号,时长,画面,台词\n1,4,清晨的城门缓缓打开,\n2,4,少女背着行囊走出城门,\n3,4,她回头望向城楼," }],
        settings: { passthrough: true, videoContinuity: "tail_frame" },
        budgetMicrocredits: 0, start: false, sourceFormat: "storyboard", episodeMode: "chapter",
    });
    const dramaId = drama.project.id as string;
    await api(token, "POST", `/dramas/${dramaId}/start`);
    let episode: any;
    await expect.poll(async () => {
        episode = (await api(token, "GET", `/dramas/${dramaId}`)).episodes?.[0];
        return episode?.stage === "review" && episode.stats.segments >= 3;
    }, { timeout: 90_000, intervals: [1000] }).toBe(true);

    const { context, page, errors } = await openCanvasContext(browser, USER, `/yingce-canvas/projects/${dramaId}/e/${episode.id}?segment=1`);
    const popups: Page[] = [];
    context.on("page", (p) => popups.push(p));
    const refine = page.getByRole("button", { name: /精修镜头/ });
    await expect(refine).toBeVisible({ timeout: 60_000 });
    await shot(page, "A6-1-segment");
    await refine.click();
    await page.getByRole("menuitem", { name: "3D 导演台" }).click();
    // 画布可能在本页或新标签打开
    let canvas: Page | undefined;
    await expect.poll(() => (canvas = [page, ...popups].find((p) => /\/canvas\/[^/?#]+/.test(p.url()))) !== undefined, { timeout: 60_000 }).toBe(true);
    await expect(closeButton(canvas!)).toBeVisible({ timeout: 90_000 });
    await expect(canvas!.getByRole("navigation", { name: "世界引擎工具" })).toBeVisible();
    await canvas!.waitForTimeout(2500);
    await shot(canvas!, "A6-2-world-engine");

    const canvasId = canvasIdFromUrl(canvas!);
    await closeButton(canvas!).click();
    await expect(closeButton(canvas!)).toHaveCount(0, { timeout: 15_000 });
    // 服务端画布：镜头节点带着这一段的 3D 场景
    let saved: any;
    await expect.poll(async () => {
        saved = await serverCanvas(canvas!, canvasId);
        const node = saved?.nodes.find((n: any) => n.metadata?.workflowKind === "shot" && n.metadata?.previsSceneId);
        return Boolean(node && saved.previsScenes?.some((scene: any) => scene.id === node.metadata.previsSceneId));
    }, { timeout: 30_000 }).toBe(true);
    await shot(canvas!, "A6-3-canvas");
    const segmentNode = saved.nodes.find((n: any) => n.metadata?.dramaRef?.kind === "segment");
    expect(segmentNode?.metadata.dramaRef.id).toBeTruthy();

    // 刷新后从镜头节点重新打开
    await canvas!.goto(`/yingce-canvas/canvas/${canvasId}`);
    const enter = canvas!.getByRole("button", { name: "进入世界引擎" }).first();
    await enter.waitFor({ state: "attached", timeout: 60_000 });
    await canvas!.waitForTimeout(1500);
    await enter.dispatchEvent("click");
    await expect(closeButton(canvas!)).toBeVisible({ timeout: 60_000 });
    expect(errors).toEqual([]);
    await api(token, "DELETE", `/dramas/${dramaId}`);
    await context.close();
});

test("S 安全回归：/admin、/internal 只认真实站长身份", async () => {
    await fetch(`${BASE}/api/v1/auth/admin-setup`, { method: "POST", headers: JSON_HEADERS, body: JSON.stringify(ADMIN) });
    const adminToken = await toolboxToken(ADMIN);
    const member = await toolboxToken(USER);
    const adminMe = (await (await fetch(`${API}/auth/session`, { headers: { Cookie: `huahua_canvas_token=${adminToken}` } })).json()) as any;
    const adminUid = ((await (await fetch(`${BASE}/api/v1/auth/me`, { headers: { Authorization: `Bearer ${adminToken}` } })).json()) as any).user?.id || adminMe.data?.user?.id;
    expect(adminUid, "拿不到站长 ID").toBeTruthy();

    const forgedHeaders = { "X-Huahua-Role": "admin", "X-Huahua-User-ID": adminUid, "X-Huahua-Username": "zhanzhang", "X-Huahua-SSO-Secret": "guess", "X-Huahua-Acting-User": adminUid };
    const forgedQuery = `hh_role=admin&hh_uid=${encodeURIComponent(adminUid)}&hh_uname=zhanzhang`;
    const forgedCookie = `hh_role=admin; hh_uid=${adminUid}; huahua_canvas_role=admin; huahua_canvas_uid=${adminUid}`;
    const identities: Array<[string, Record<string, string>, string]> = [
        ["普通用户", { Cookie: `huahua_canvas_token=${member}` }, ""],
        ["普通用户+伪造参数", { Cookie: `huahua_canvas_token=${member}` }, forgedQuery],
        ["普通用户+伪造请求头", { Cookie: `huahua_canvas_token=${member}`, ...forgedHeaders }, ""],
        ["普通用户+伪造 Cookie", { Cookie: `huahua_canvas_token=${member}; ${forgedCookie}` }, ""],
        ["普通用户+全部伪造(Bearer)", { Authorization: `Bearer ${member}`, Cookie: forgedCookie, ...forgedHeaders }, forgedQuery],
        ["无令牌", {}, ""],
        ["无令牌+伪造参数", {}, forgedQuery],
        ["无令牌+全部伪造", { Cookie: forgedCookie, ...forgedHeaders }, forgedQuery],
    ];
    const routes: Array<[string, string]> = [
        ["GET", "/admin"], ["GET", "/admin/users"], ["GET", "/admin/channels"], ["GET", "/admin/settings/runtime-policy"], ["PUT", "/admin/settings/appearance"], ["POST", "/admin/huahua-sync"], ["GET", "/admin/huahua-sync"],
        ["GET", "/internal"], ["GET", "/internal/huahua-status"], ["POST", "/internal/huahua-sync"], ["GET", "/%69nternal/huahua-status"], ["GET", "//internal/huahua-status"], ["GET", "/yingce-canvas-admin/api/admin/users"], ["GET", "/yingce-canvas-admin/api/admin/huahua-sync"], ["PUT", "/yingce-canvas-admin/api/admin/settings/appearance"], ["GET", "/yingce-canvas-admin/api/internal/huahua-status"], ["GET", "/public/../internal/huahua-status"], ["GET", "/public/..%2fadmin/users"],
    ];
    // Node 的 fetch 会先把 /../ 规范化，改用原始 HTTP 请求把路径原样发出去
    const http = await import("node:http");
    const raw = (method: string, path: string, headers: Record<string, string>) =>
        new Promise<number>((resolve, reject) => {
            const url = new URL(BASE);
            const req = http.request({ host: url.hostname, port: url.port, method, path: path.startsWith("/yingce-canvas-admin/") ? path : `/yingce-canvas/api${path}`, headers: { ...JSON_HEADERS, ...headers } }, (res) => { res.resume(); res.on("end", () => resolve(res.statusCode || 0)); });
            req.on("error", reject);
            req.end(method === "GET" ? undefined : "{}");
        });
    const leaks: string[] = [];
    const table: string[] = [];
    for (const [who, headers, query] of identities) {
        const codes: number[] = [];
        for (const [method, route] of routes) {
            const status = await raw(method, `${route}${query ? `?${query}` : ""}`, headers);
            codes.push(status);
            // 规范化路径允许 301/307/404，但任何身份都不能拿到 2xx
            if (status < 300 || status >= 500 || (!/%|\.\.|\/\//.test(route) && status !== 401 && status !== 403)) leaks.push(`${who} ${method} ${route} → ${status}`);
        }
        table.push(`${who}：${codes.join(" ")}`);
    }
    console.log(`接口：${routes.map(([m, r]) => `${m} ${r}`).join(" | ")}\n${table.join("\n")}`);
    expect(leaks).toEqual([]);
    // 没有令牌、只靠伪造的站长 ID，读不到站长本人的画布和素材（什么身份都不带时是本机默认的 local-admin 空账号，不在此列）
    for (const [who, headers, query] of identities.filter(([name]) => name.startsWith("无令牌+")))
        for (const route of ["/canvas-projects", "/assets", "/dramas", "/wallet"]) expect(await raw("GET", `${route}${query ? `?${query}` : ""}`, headers), `${who} ${route}`).toBe(401);
    // 对照：真站长能读 /admin，但 /internal 对站长也关闭
    expect(await raw("GET", "/admin/users", { Cookie: `huahua_canvas_token=${adminToken}` })).toBe(200);
    expect(await raw("GET", "/internal/huahua-status", { Cookie: `huahua_canvas_token=${adminToken}` })).toBe(403);
});

test("Agent 输入框：上一句还在提交时打的下一句不能被清掉", async ({ browser }) => {
    const { context, page } = await openCanvasContext(browser, { username: `hh_type${Date.now().toString(36)}`, password: "E2e-pass-2026", displayName: "打字员" });
    await page.getByRole("button", { name: /新建/ }).first().click();
    await waitEditor(page);
    await page.getByRole("button", { name: /^打开花花/ }).last().click();
    const input = page.getByLabel("Agent 输入");
    await input.waitFor();
    await page.waitForTimeout(1500);
    // 提交前要先查能力：故意拖 2.5 秒，在这期间打下一句
    await page.route(/\/agent\/capabilities/, async (route) => { await new Promise((resolve) => setTimeout(resolve, 2500)); await route.continue(); });
    await input.fill("写长一点、很长的故事");
    await input.press("Enter");
    await page.waitForTimeout(500);
    await input.fill("等待时打的下一句");
    await expect(page.getByLabel("Agent 工作台")).toContainText("雨夜，城门缓缓合上", { timeout: 20_000 });
    await expect(input).toHaveValue("等待时打的下一句");
    await input.press("Enter");
    await expect(page.getByLabel("Agent 工作台")).toContainText("排队 1 条");
    await context.close();
});
