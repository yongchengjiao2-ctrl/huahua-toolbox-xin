// 花花画布走查脚本的公共工具：账号、进入画布、截图、读服务端画布数据。
// 账号不存在时用 core-engine 本机模式的注册接口自动注册（只在本机测试数据目录里）。
import * as fs from "node:fs";
import * as path from "node:path";
import type { Browser, BrowserContext, Page } from "playwright/test";

export const BASE = process.env.BASE || "http://127.0.0.1:18790";
export const USER = { username: "huahua_e2e", password: "E2e-pass-2026", displayName: "花花测试员" };
export const USER2 = { username: "huahua_e2e2", password: "E2e-pass-2026", displayName: "花花测试员二" };

/** 云端模式：由站长（ADMIN_USER / ADMIN_PASS）建账号。 */
async function createByAdmin(account: typeof USER) {
    const headers = { "content-type": "application/json" };
    const res = await fetch(`${BASE}/api/v1/auth/login`, { method: "POST", headers, body: JSON.stringify({ username: process.env.ADMIN_USER, password: process.env.ADMIN_PASS }) });
    const { token } = (await res.json()) as { token?: string };
    await fetch(`${BASE}/api/v1/admin/users/create`, { method: "POST", headers: { ...headers, Authorization: `Bearer ${token}` }, body: JSON.stringify({ ...account, role: "member" }) });
}

/** 工具箱账号登录，拿到交给画布的 hh_token；账号不存在就先注册。 */
export async function toolboxToken(account = USER): Promise<string> {
    const login = async () => {
        const res = await fetch(`${BASE}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username: account.username, password: account.password }) });
        if (!res.ok) return "";
        const body = (await res.json()) as { token?: string; accessToken?: string };
        return body.token || body.accessToken || "";
    };
    let token = await login();
    if (!token) {
        const created = await fetch(`${BASE}/api/v1/auth/register`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(account) });
        if (created.status === 410) await createByAdmin(account); // --mode server 的自助注册要邮箱验证
        token = await login();
    }
    if (!token) throw new Error(`无法登录工具箱账号 ${account.username}`);
    return token;
}

/** 新开一个浏览器上下文，带着工具箱令牌进入画布（与 EmbeddedYingceCanvasHost 给 iframe 的地址相同）。 */
export async function openCanvasContext(browser: Browser, account = USER, entry = "/yingce-canvas/canvas"): Promise<{ context: BrowserContext; page: Page; errors: string[] }> {
    const token = await toolboxToken(account);
    const context = await browser.newContext({ baseURL: BASE, viewport: { width: 1440, height: 900 }, locale: "zh-CN", deviceScaleFactor: Number(process.env.SHOT_SCALE || 1) });
    await context.grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE });
    const page = await context.newPage();
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    const sep = entry.includes("?") ? "&" : "?";
    await page.goto(`${entry}${sep}hh_token=${encodeURIComponent(token)}`);
    return { context, page, errors };
}

const SHOT_DIR = process.env.SHOT_DIR || "";
/** 截图（设置了 SHOT_DIR 才落盘）。 */
export async function shot(page: Page, name: string) {
    if (!SHOT_DIR) return;
    fs.mkdirSync(SHOT_DIR, { recursive: true });
    await page.screenshot({ path: path.join(SHOT_DIR, `${name}.png`) });
}

export type ServerCanvas = {
    id: string;
    title: string;
    nodes: Array<{ id: string; type: string; title: string; position: { x: number; y: number }; width: number; height: number; metadata?: Record<string, unknown> }>;
    connections: Array<{ id: string; fromNodeId?: string; toNodeId?: string; from?: string; to?: string; [key: string]: unknown }>;
};

/** 读服务端保存的画布（判断是否真的落库，而不只是界面状态）。 */
export async function serverCanvas(page: Page, id: string): Promise<ServerCanvas | null> {
    return page.evaluate(async (canvasId) => {
        const res = await fetch(`/yingce-canvas/api/canvas-projects/${encodeURIComponent(canvasId)}`, { cache: "no-store" });
        return ((await res.json().catch(() => null)) as { data?: { project?: unknown } } | null)?.data?.project ?? null;
    }, id) as Promise<ServerCanvas | null>;
}

/** 当前地址里的画布 id。 */
export function canvasIdFromUrl(page: Page): string {
    const match = new URL(page.url()).pathname.match(/\/canvas\/([^/?#]+)/);
    if (!match) throw new Error(`当前不在画布页：${page.url()}`);
    return decodeURIComponent(match[1]);
}

/** 等画布编辑器就绪（底部工具栏「添加节点」出现）。 */
export async function waitEditor(page: Page) {
    await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
    await page.waitForTimeout(600);
}

/** 等服务端画布满足条件（自动保存有防抖）。 */
export async function waitServer(page: Page, id: string, predicate: (canvas: ServerCanvas) => boolean, timeout = 20_000): Promise<ServerCanvas> {
    const deadline = Date.now() + timeout;
    let last = await serverCanvas(page, id);
    while (!last || !predicate(last)) {
        if (Date.now() > deadline) throw new Error(`等待服务端画布超时：${last ? `nodes=${last.nodes.length} conns=${last.connections.length} title=${last.title}` : "画布还没保存"}`);
        await page.waitForTimeout(500);
        last = await serverCanvas(page, id);
    }
    return last;
}
