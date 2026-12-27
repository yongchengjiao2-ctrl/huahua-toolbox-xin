// HC-10 无限画布走查：节点、连线、框选、对齐、背板/分组、小地图、缩放、撤销重做、复制粘贴、
// 导入第三方画布、只读分享链接、协作层、画布列表/文件夹。
// 每一步对应报告 docs/huahua-canvas/reports/HC-10.md 功能清单的一行，截图名与清单编号一致。
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { expect, test, type Locator, type Page } from "playwright/test";
import { BASE, USER, USER2, canvasIdFromUrl, openCanvasContext, serverCanvas, shot, waitEditor, waitServer, type ServerCanvas } from "./helpers";

test.describe.configure({ mode: "serial" });

let page: Page;
let errors: string[];
let canvasId = "";
const TITLE = `HC-10 走查 ${Date.now().toString(36)}`;

// 背板（frame）节点没有 data-node-kind，这里只数普通节点
const nodes = () => page.locator("[data-node-id][data-node-kind]");
const nodesOfKind = (kind: string) => page.locator(`[data-node-id][data-node-kind="${kind}"]`);
const box = async (locator: Locator) => {
    const b = await locator.boundingBox();
    if (!b) throw new Error("元素不可见");
    return b;
};

/** 在空白处双击，从「添加节点」菜单里选一种节点。 */
async function addNodeAt(x: number, y: number, label: string) {
    const before = await nodes().count();
    await page.mouse.dblclick(x, y);
    await page.getByRole("button", { name: new RegExp(`^${label}`) }).last().click();
    await expect(nodes()).toHaveCount(before + 1);
    await page.keyboard.press("Escape");
    await page.waitForTimeout(300);
}

async function clickBlank() {
    await page.mouse.click(1300, 120);
    await page.waitForTimeout(200);
}

async function setZoom(label: "25%" | "50%" | "100%" | "200%") {
    await page.getByRole("button", { name: "精确缩放" }).click();
    await page.getByRole("button", { name: label, exact: true }).click();
    await page.keyboard.press("Escape");
    await page.waitForTimeout(400);
}

/** 当前缩放百分比：读节点所在世界层的 transform 缩放（缩放读数是滚动数字动画，不便直接读）。 */
async function zoomPercent() {
    return page.locator("[data-node-id][data-node-kind]").first().evaluate((el) => {
        for (let cur: HTMLElement | null = el.parentElement; cur; cur = cur.parentElement) {
            const t = getComputedStyle(cur).transform;
            if (t && t !== "none") return Math.round(new DOMMatrix(t).a * 100);
        }
        return 100;
    });
}

/** 从 from 节点的输出连接点拖到 to 节点身上，建立一条连线。 */
async function connect(from: Locator, to: Locator) {
    await from.hover();
    const out = from.getByRole("button", { name: /^输出连接点/ });
    const o = await box(out);
    const t = await box(to);
    await page.mouse.move(o.x + o.width / 2, o.y + o.height / 2);
    await page.mouse.down();
    await page.mouse.move(t.x + t.width / 2, t.y + t.height / 2, { steps: 12 });
    await page.mouse.move(t.x + t.width / 2 + 2, t.y + t.height / 2 + 2, { steps: 2 });
    await page.mouse.up();
    await page.waitForTimeout(400);
}

test.beforeAll(async ({ browser }) => {
    ({ page, errors } = await openCanvasContext(browser));
});

test.afterAll(async () => {
    await page?.context().close();
});

test("01 画布列表 → 新建画布", async () => {
    await expect(page.getByRole("button", { name: "新建画布" }).first()).toBeVisible({ timeout: 60_000 });
    await shot(page, "01-canvas-list");
    await page.getByRole("button", { name: "新建画布" }).first().click();
    await waitEditor(page);
    canvasId = canvasIdFromUrl(page);
    // 空画布先只在本地，第一次编辑后才落库（上游行为）；名字按「自由画布 N」。
    await expect(page.getByRole("button", { name: /^自由画布 \d+$/ }).first()).toBeVisible();
    await shot(page, "02-canvas-new");
});

test("02 重命名画布", async () => {
    await page.getByRole("button", { name: "重命名画布" }).click();
    const input = page.locator("input:focus");
    await input.fill(TITLE);
    await input.press("Enter");
    await expect(page.getByRole("button", { name: TITLE }).first()).toBeVisible();
});

test("03 节点：文本（标题、编辑内容、落库）", async () => {
    await setZoom("50%");
    await addNodeAt(300, 220, "文本");
    const text = nodesOfKind("text").first();
    await expect(text.getByRole("button", { name: /^编辑节点名称：文本$/ })).toBeVisible();
    await text.dblclick();
    await page.keyboard.type("雨夜古宅，第三声钟响。");
    await clickBlank();
    // 第一次编辑后整张画布落库，前面改的画布名也一起保存
    await waitServer(page, canvasId, (c) => c.title === TITLE && c.nodes.some((n) => n.type === "text" && n.title === "文本" && String(n.metadata?.content ?? "").includes("第三声钟响")));
    await shot(page, "03-node-text");
});

// 画布 A 的布局（50% 缩放，屏幕坐标）：文本 1 已在 (300,220)。
let t1: Locator, t2: Locator, t3: Locator, img: Locator;
const lefts = async (...items: Locator[]) => Promise.all(items.map(async (item) => Math.round((await box(item)).x)));

test("04 节点：再加两个文本和一个图片", async () => {
    await addNodeAt(560, 470, "文本");
    await addNodeAt(380, 700, "文本");
    await addNodeAt(1000, 300, "图片");
    const texts = nodesOfKind("text");
    await expect(texts).toHaveCount(3);
    t1 = page.locator(`[data-node-id="${await texts.nth(0).getAttribute("data-node-id")}"]`);
    t2 = page.locator(`[data-node-id="${await texts.nth(1).getAttribute("data-node-id")}"]`);
    t3 = page.locator(`[data-node-id="${await texts.nth(2).getAttribute("data-node-id")}"]`);
    img = page.locator(`[data-node-id="${await nodesOfKind("image").first().getAttribute("data-node-id")}"]`);
    await waitServer(page, canvasId, (c) => c.nodes.length === 4);
    await shot(page, "04-nodes-text-image");
});

test("05 连线：从文本输出点拖到图片", async () => {
    await connect(t1, img);
    await expect(page.locator("[data-connection-id]")).toHaveCount(1);
    await waitServer(page, canvasId, (c) => c.connections.length === 1);
    await shot(page, "05-connection");
});

/** 连线中点的屏幕坐标（连线是 SVG 曲线，取路径长度一半处）。 */
async function connectionMidpoint() {
    return page.locator("path[data-connection-id]").first().evaluate((el) => {
        const path = el as SVGPathElement;
        const point = path.getPointAtLength(path.getTotalLength() / 2);
        const m = path.getScreenCTM()!;
        return { x: point.x * m.a + point.y * m.c + m.e, y: point.x * m.b + point.y * m.d + m.f };
    });
}

test("06 断开连线：点选连线后用剪刀断开，撤销后恢复", async () => {
    const mid = await connectionMidpoint();
    await page.mouse.click(mid.x, mid.y);
    const scissors = page.getByRole("button", { name: "断开连线" });
    await expect(scissors).toBeVisible();
    await shot(page, "06-connection-selected");
    await scissors.click();
    await expect(page.locator("path[data-connection-id]")).toHaveCount(0);
    await waitServer(page, canvasId, (c) => c.connections.length === 0);
    await page.keyboard.press("Control+z");
    await expect(page.locator("path[data-connection-id]")).toHaveCount(1);
    await waitServer(page, canvasId, (c) => c.connections.length === 1);
});

test("07 框选：空白处拖出选框选中三个文本", async () => {
    await clickBlank();
    await page.mouse.move(150, 110);
    await page.mouse.down();
    await page.mouse.move(700, 790, { steps: 15 });
    await shot(page, "07-box-select-dragging");
    await page.mouse.up();
    await expect(page.getByRole("button", { name: "批量连接 3 个节点" })).toBeVisible();
    await shot(page, "07-box-select");
});

let beforeAlign: number[] = [];
test("08 对齐：左对齐", async () => {
    beforeAlign = await lefts(t1, t2, t3);
    expect(new Set(beforeAlign).size).toBeGreaterThan(1);
    await page.getByRole("button", { name: "左对齐" }).click();
    await expect.poll(async () => new Set(await lefts(t1, t2, t3)).size).toBe(1);
    await shot(page, "08-align-left");
});

test("09 撤销 / 重做（Ctrl+Z / Ctrl+Shift+Z、底栏按钮）", async () => {
    await page.waitForTimeout(800); // 撤销历史有 180ms 防抖，模拟正常操作节奏
    await page.keyboard.press("Control+z");
    await expect.poll(async () => (await lefts(t1, t2, t3)).join(",")).toBe(beforeAlign.join(","));
    await page.waitForTimeout(800); // 撤销历史有 180ms 防抖，模拟正常操作节奏
    await page.keyboard.press("Control+Shift+z");
    await expect.poll(async () => new Set(await lefts(t1, t2, t3)).size).toBe(1);
    await page.getByRole("button", { name: "撤销" }).click();
    await expect.poll(async () => (await lefts(t1, t2, t3)).join(",")).toBe(beforeAlign.join(","));
    await page.getByRole("button", { name: "重做" }).click();
    await expect.poll(async () => new Set(await lefts(t1, t2, t3)).size).toBe(1);
    await shot(page, "09-undo-redo");
});

test("10 对齐：垂直等距", async () => {
    // 撤销后选区可能变化，重新框选三个文本
    await clickBlank();
    await page.mouse.move(150, 110);
    await page.mouse.down();
    await page.mouse.move(700, 790, { steps: 15 });
    await page.mouse.up();
    await page.getByRole("button", { name: "垂直等距" }).click();
    await expect
        .poll(async () => {
            const bs = await Promise.all([t1, t2, t3].map(box));
            bs.sort((a, b) => a.y - b.y);
            return Math.abs(bs[1].y - (bs[0].y + bs[0].height) - (bs[2].y - (bs[1].y + bs[1].height)));
        })
        .toBeLessThan(3);
    await shot(page, "10-distribute-vertical");
});

test("11 背板：选中三个文本创建背板", async () => {
    await page.getByRole("button", { name: "创建背板" }).click();
    await expect(page.getByRole("button", { name: "未命名背板" })).toHaveCount(1);
    // 背板包住三个文本：服务端里文本节点都在背板范围内
    const canvas = await waitServer(page, canvasId, (c) => c.nodes.some((n) => n.type === "frame"));
    const frame = canvas.nodes.find((n) => n.type === "frame")!;
    for (const text of canvas.nodes.filter((n) => n.type === "text")) {
        expect(text.position.x).toBeGreaterThanOrEqual(frame.position.x);
        expect(text.position.y).toBeGreaterThanOrEqual(frame.position.y);
        expect(text.position.x + text.width).toBeLessThanOrEqual(frame.position.x + frame.width);
        expect(text.position.y + text.height).toBeLessThanOrEqual(frame.position.y + frame.height);
    }
    await clickBlank();
    await shot(page, "11-frame");
});

test("12 Shift 加选 / Ctrl+A 全选", async () => {
    await clickBlank();
    await t1.click({ position: { x: 20, y: 40 } });
    await img.click({ position: { x: 20, y: 40 }, modifiers: ["Shift"] });
    await expect(page.getByRole("button", { name: "批量连接 2 个节点" })).toBeVisible();
    await clickBlank();
    await page.keyboard.press("Control+a");
    const total = await nodes().count();
    await expect(page.getByRole("button", { name: `批量连接 ${total} 个节点` })).toBeVisible();
    await shot(page, "12-select-all");
    await clickBlank();
});

test("13 复制 / 粘贴 / 删除节点", async () => {
    const before = await nodes().count();
    // 复制带内容的那个文本节点
    const source = page.locator("[data-node-id][data-node-kind=text]").filter({ hasText: "第三声钟响" }).first();
    await source.click({ position: { x: 20, y: 40 } });
    await page.keyboard.press("Control+c");
    await page.mouse.move(900, 650);
    await page.keyboard.press("Control+v");
    await expect(nodes()).toHaveCount(before + 1);
    // 粘贴出的副本带着原文本内容一起落库
    await waitServer(page, canvasId, (c) => c.nodes.filter((n) => n.type === "text").length === 4 && c.nodes.filter((n) => String(n.metadata?.content ?? "").includes("第三声钟响")).length === 2);
    await shot(page, "13-paste");
    await page.keyboard.press("Delete");
    await expect(nodes()).toHaveCount(before);
    await waitServer(page, canvasId, (c) => c.nodes.filter((n) => n.type === "text").length === 3);
});

test("14 小地图：打开、点击跳转", async () => {
    await page.getByRole("button", { name: "打开小地图" }).click();
    const map = page.locator('canvas[aria-label="画布小地图"]');
    await expect(map).toBeVisible();
    await shot(page, "14-minimap");
    const anchor = async () => Math.round((await box(img)).x);
    const before = await anchor();
    const b = await box(map);
    await page.mouse.click(b.x + 4, b.y + b.height - 4);
    await expect.poll(anchor).not.toBe(before);
    await shot(page, "14-minimap-jump");
    await page.getByRole("button", { name: /小地图/ }).first().click();
    await expect(map).toHaveCount(0);
});

test("15 缩放：放大 / 缩小 / 百分比 / 适应画布 / Ctrl+滚轮", async () => {
    await setZoom("100%");
    await expect.poll(zoomPercent).toBe(100);
    await page.getByRole("button", { name: "精确缩放" }).click();
    await page.getByRole("button", { name: "放大画布" }).click();
    await page.keyboard.press("Escape");
    await expect.poll(zoomPercent).toBeGreaterThan(100);
    await page.getByRole("button", { name: "精确缩放" }).click();
    await page.getByRole("button", { name: "缩小画布" }).click();
    await page.getByRole("button", { name: "缩小画布" }).click();
    await page.keyboard.press("Escape");
    await expect.poll(zoomPercent).toBeLessThan(100);
    const beforeWheel = await zoomPercent();
    await page.mouse.move(700, 450);
    await page.keyboard.down("Control");
    await page.mouse.wheel(0, -400);
    await page.keyboard.up("Control");
    await expect.poll(zoomPercent).toBeGreaterThan(beforeWheel);
    await page.getByRole("button", { name: "精确缩放" }).click();
    await shot(page, "15-zoom-panel");
    await page.getByRole("button", { name: "适应画布" }).click();
    await page.keyboard.press("Escape");
    await page.waitForTimeout(600);
    // 适应画布后所有节点都在可视区域内
    for (const node of await nodes().all()) {
        const b = await box(node);
        expect(b.x).toBeGreaterThanOrEqual(0);
        expect(b.x + b.width).toBeLessThanOrEqual(1440);
    }
    await shot(page, "15-zoom-fit");
});

test("16 隐藏 / 显示连线", async () => {
    await expect(page.locator("path[data-connection-id]")).toHaveCount(1);
    await page.getByRole("button", { name: "设置隐藏节点连线" }).click();
    await expect(page.locator("path[data-connection-id]")).toHaveCount(0);
    await shot(page, "16-connections-hidden");
    await page.getByRole("button", { name: "显示全部连线" }).click();
    await expect(page.locator("path[data-connection-id]")).toHaveCount(1);
});

test("17 自动整理节点（选区）", async () => {
    // 背板里的子节点不参与整理整张画布（上游设计）；全选后整理选中节点
    await clickBlank();
    await page.keyboard.press("Control+a");
    const before = await Promise.all((await nodes().all()).map(async (n) => JSON.stringify(await box(n))));
    await page.getByRole("button", { name: "自动整理节点" }).click();
    await expect(page.getByText("已整理选中节点")).toBeVisible();
    await expect.poll(async () => (await Promise.all((await nodes().all()).map(async (n) => JSON.stringify(await box(n))))).join("|")).not.toBe(before.join("|"));
    await page.waitForTimeout(800);
    await shot(page, "17-auto-arrange");
    await page.waitForTimeout(800); // 撤销历史有 180ms 防抖
    await page.keyboard.press("Control+z");
    await clickBlank();
});

test("18 搜索节点（Ctrl+F）并定位", async () => {
    await page.keyboard.press("Control+f");
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await page.keyboard.type("第三声");
    const hit = dialog.getByRole("option", { name: /雨夜古宅/ }).first();
    await expect(hit).toBeVisible();
    await shot(page, "18-node-search");
    await hit.click();
    await expect(dialog).toBeHidden();
    // 定位后命中的节点在视口里并被选中（选区工具栏只对多选出现，这里看节点在可视范围内）
    const target = page.locator("[data-node-id][data-node-kind=text]").filter({ hasText: "第三声钟响" }).first();
    const b = await box(target);
    expect(b.x).toBeGreaterThan(0);
    expect(b.x + b.width).toBeLessThan(1440);
});

test("19 快捷键面板（?）", async () => {
    await clickBlank();
    await page.getByRole("button", { name: "画布快捷键" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByText("撤销").first()).toBeVisible();
    await shot(page, "19-shortcuts");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
});

test("20 专注模式", async () => {
    await page.getByRole("button", { name: "进入专注模式" }).click();
    await expect(page.getByRole("button", { name: "退出专注模式" })).toBeVisible();
    await expect(page.getByRole("button", { name: "分享画布" })).toBeHidden();
    await shot(page, "20-focus-mode");
    await page.getByRole("button", { name: "退出专注模式" }).click();
    await expect(page.getByRole("button", { name: "分享画布" })).toBeVisible();
    // 回归：之前开过快捷键面板时，退出专注模式会把它再弹出来
    await page.waitForTimeout(600);
    await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("21 节点列表面板", async () => {
    await page.getByRole("button", { name: "节点", exact: true }).click();
    const panel = page.getByRole("complementary", { name: "画布工作区" });
    const list = panel.getByRole("listbox", { name: "画布节点列表" });
    await expect(list.getByRole("option")).toHaveCount(5); // 3 文本 + 图片 + 背板
    await panel.getByRole("textbox", { name: "搜索画布节点" }).fill("第三声");
    await expect(list.getByRole("option")).toHaveCount(1);
    await shot(page, "21-node-list-panel");
    await list.getByRole("option").first().click();
    await page.getByRole("button", { name: "关闭工作区" }).click();
});

test("22 刷新后画布原样恢复（节点、连线、背板、标题）", async () => {
    const saved = await waitServer(page, canvasId, (c) => c.connections.length === 1);
    await page.reload();
    await waitEditor(page);
    expect(canvasIdFromUrl(page)).toBe(canvasId);
    await expect(nodes()).toHaveCount(saved.nodes.filter((n) => n.type !== "frame").length);
    await expect(page.locator("path[data-connection-id]")).toHaveCount(1);
    await expect(page.getByRole("button", { name: "未命名背板" })).toHaveCount(1);
    await expect(page.getByRole("button", { name: TITLE }).first()).toBeVisible();
    await shot(page, "22-after-reload");
});

let shareUrl = "";
test("23 只读分享链接：创建 → 访客打开只读 → 停止分享后失效", async ({ browser }) => {
    await page.getByRole("button", { name: "分享画布" }).click();
    const dialog = page.getByRole("dialog", { name: /分享画布/ });
    await dialog.getByRole("button", { name: "创建并复制链接" }).click();
    const input = dialog.locator("input[readonly]");
    await expect(input).toHaveValue(/\/share\/canvas\//);
    shareUrl = await input.inputValue();
    // 链接必须带部署前缀，否则打开的是工具箱首页
    expect(shareUrl.startsWith(`${BASE}/yingce-canvas/share/canvas/`)).toBe(true);
    await shot(page, "23-share-modal");

    // 访客：全新浏览器上下文，没有任何工具箱令牌
    const guest = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: "zh-CN" });
    const g = await guest.newPage();
    await g.goto(shareUrl);
    await expect(g.getByText("只读分享")).toBeVisible({ timeout: 60_000 });
    await expect(g.getByText(TITLE)).toBeVisible();
    await expect(g.locator("[data-node-id]").first()).toBeVisible();
    expect(await g.getByRole("button", { name: "添加节点" }).count()).toBe(0);
    // 打开时自动适配内容：每个节点都在可视区域里（原来停在原点，访客看到一片空白）
    await g.waitForTimeout(800);
    for (const node of await g.locator("[data-node-id][data-node-kind]").all()) {
        const b = await box(node);
        expect(b.x).toBeGreaterThanOrEqual(0);
        expect(b.y).toBeGreaterThanOrEqual(0);
        expect(b.x + b.width).toBeLessThanOrEqual(1440);
        expect(b.y + b.height).toBeLessThanOrEqual(900);
    }
    // 花花画布只用工具箱账号，访客页没有「登录」
    expect(await g.getByRole("button", { name: "登录" }).count()).toBe(0);
    await shot(g, "23-share-guest-readonly");

    // 停止分享
    await dialog.getByRole("button", { name: "停止分享" }).click();
    await page.getByRole("dialog", { name: "停止公开分享？" }).getByRole("button", { name: "停止分享" }).click();
    await expect(page.getByText("已停止分享")).toBeVisible();
    await dialog.getByRole("button", { name: /close|关闭/i }).first().click();
    await expect(dialog).toBeHidden();
    await g.reload();
    await expect(g.getByText("分享链接不可用")).toBeVisible({ timeout: 30_000 });
    await shot(g, "23-share-revoked");
    await guest.close();
});

test("24 协作层：同一账号两台设备打开同一画布，显示在线设备并同步改动", async ({ browser }) => {
    const second = await openCanvasContext(browser, USER, `/yingce-canvas/canvas/${encodeURIComponent(canvasId)}`);
    const p2 = second.page;
    await waitEditor(p2);
    expect(canvasIdFromUrl(p2)).toBe(canvasId);
    // 在线设备条：两边都显示 2 台设备
    await expect(page.locator(".canvas-collaboration-members summary")).toBeVisible({ timeout: 30_000 });
    await expect(p2.locator(".canvas-collaboration-members summary")).toBeVisible({ timeout: 30_000 });
    await expect(page.locator(".canvas-collaboration-members summary")).toContainText("2");
    // 设备 2 移动鼠标，设备 1 上能看到对方光标（协作图层有绘制内容）
    await p2.mouse.move(700, 400);
    await p2.mouse.move(760, 430, { steps: 5 });
    await page.waitForTimeout(800);
    await shot(page, "24-collab-presence");
    // 设备 2 加一个文本节点，设备 1 自动出现
    const before = await nodes().count();
    await p2.mouse.dblclick(1100, 650);
    await p2.getByRole("button", { name: /^文本/ }).last().click();
    await expect(p2.locator("[data-node-id][data-node-kind]")).toHaveCount(before + 1);
    await expect(nodes()).toHaveCount(before + 1, { timeout: 30_000 });
    await shot(page, "24-collab-synced");
    await second.context.close();
    await expect(page.locator(".canvas-collaboration-members summary")).toHaveCount(0, { timeout: 30_000 });
});

const zipDir = path.join(os.tmpdir(), `hc10-${process.pid}`);
async function exportFromList(p: Page, mode: "站内轻量导出" | "完整导出") {
    const card = p.getByRole("button", { name: `${TITLE} 画布操作` }).first();
    await card.click();
    await p.getByText("导出画布", { exact: true }).click();
    const dialog = p.getByRole("dialog", { name: "导出画布" });
    await dialog.getByText(mode).click();
    const download = p.waitForEvent("download");
    await dialog.getByRole("button", { name: "开始导出" }).click();
    // 本地文件名用英文：Playwright 的 setInputFiles 对中文路径的文件不触发选择（产品本身接受中文文件名，已在页面内验证）
    const file = path.join(zipDir, mode === "完整导出" ? "portable.zip" : "internal.zip");
    await (await download).saveAs(file);
    await expect(dialog).toBeHidden();
    return file;
}
async function importZip(p: Page, file: string, opener: () => Promise<void>, target?: "加入" | "新建画布") {
    await opener();
    const dialog = p.getByRole("dialog", { name: "导入画布" });
    await dialog.locator('input[type="file"]').setInputFiles(file);
    if (target) await dialog.getByText(target === "加入" ? /^加入「/ : "新建画布").click();
    await dialog.getByRole("button", { name: "一键导入" }).click();
    return dialog;
}

let portableZip = "";
let internalZip = "";
test("25 画布列表：导出画布（完整包 / 站内轻量包）", async () => {
    fs.mkdirSync(zipDir, { recursive: true });
    await page.goto("/yingce-canvas/canvas");
    await expect(page.getByRole("button", { name: `打开画布 ${TITLE}` })).toBeVisible({ timeout: 60_000 });
    await shot(page, "25-canvas-list");
    portableZip = await exportFromList(page, "完整导出");
    internalZip = await exportFromList(page, "站内轻量导出");
    expect(fs.statSync(portableZip).size).toBeGreaterThan(200);
    expect(fs.statSync(internalZip).size).toBeGreaterThan(100);
});

test("26 画布列表：导入画布 ZIP（完整包 → 新画布）", async () => {
    const before = await page.getByRole("button", { name: new RegExp(`^打开画布 ${TITLE}`) }).count();
    const dialog = await importZip(page, portableZip, () => page.getByRole("button", { name: "导入", exact: true }).first().click());
    await expect(page.getByText(/已导入 1 张画布|导入已完成/).first()).toBeVisible({ timeout: 60_000 });
    await shot(page, "26-import-zip");
    if (await dialog.isVisible()) await dialog.getByRole("button", { name: "关闭" }).click();
    await expect(page.getByRole("button", { name: new RegExp(`^打开画布 ${TITLE}`) })).toHaveCount(before + 1, { timeout: 30_000 });
});

test("27 站内轻量包转交给另一个花花账号", async ({ browser }) => {
    const other = await openCanvasContext(browser, USER2);
    const p2 = other.page;
    await expect(p2.getByRole("button", { name: "新建画布" }).first()).toBeVisible({ timeout: 60_000 });
    const dialog = await importZip(p2, internalZip, () => p2.getByRole("button", { name: "导入", exact: true }).first().click());
    await expect(p2.getByText(/已导入 1 张画布|导入已完成/).first()).toBeVisible({ timeout: 60_000 });
    if (await dialog.isVisible()) await dialog.getByRole("button", { name: "关闭" }).click();
    await expect(p2.getByRole("button", { name: new RegExp(`^打开画布 ${TITLE}`) }).first()).toBeVisible({ timeout: 30_000 });
    await shot(p2, "27-import-other-account");
    // 打开导入的副本：节点和连线都在
    await p2.getByRole("button", { name: new RegExp(`^打开画布 ${TITLE}`) }).first().click();
    await waitEditor(p2);
    // 远景时文本节点只画占位（LOD），内容以服务端数据为准
    const copy = await waitServer(p2, canvasIdFromUrl(p2), (c) => c.nodes.length > 0);
    expect(copy.id).not.toBe(canvasId);
    expect(copy.nodes.some((n) => n.type === "text" && String(n.metadata?.content ?? "").includes("第三声钟响"))).toBe(true);
    expect(copy.connections.length).toBe(1);
    await expect(p2.locator("path[data-connection-id]")).toHaveCount(1);
    await shot(p2, "27-import-other-account-opened");
    await other.context.close();
});

test("28 画布内「导入画布 ZIP」：加入当前画布", async () => {
    await page.getByRole("button", { name: `打开画布 ${TITLE}` }).first().click();
    await waitEditor(page);
    const before = await nodes().count();
    const dialog = await importZip(
        page,
        portableZip,
        async () => {
            await page.getByRole("button", { name: "导入第三方画布" }).click();
            await page.getByRole("menuitem", { name: "导入画布 ZIP" }).click();
        },
        "加入",
    );
    await expect(page.getByText("已加入当前画布，可整组撤销")).toBeVisible({ timeout: 60_000 });
    if (await dialog.isVisible()) await dialog.getByRole("button", { name: "关闭" }).click();
    await expect.poll(async () => nodes().count(), { timeout: 30_000 }).toBeGreaterThan(before);
    await shot(page, "28-import-zip-merge");
});

test("29 导入第三方画布（LibTV / TapNow / 即梦）：本机无外网时给出可读的失败原因", async () => {
    const cases: Array<[string, string, RegExp]> = [
        // LibTV 需要站长先在「画布运维 → LibTV」连接账号，否则提示未配置
        ["导入 LibTV 画布", "https://www.liblib.tv/canvas?projectId=0123456789abcdef0123456789abcdef", /LibTV/],
        ["导入 TapNow 画布", "https://app.tapnow.media/tapflow/view/hc10demo", /TapNow/],
        ["导入即梦画布", "https://jimeng.jianying.com/ai-tool/ai-canvas/01234567-89ab-cdef-0123-456789abcdef", /即梦/],
    ];
    for (const [item, url, reason] of cases) {
        await page.getByRole("button", { name: "导入第三方画布" }).click();
        await page.getByRole("menuitem", { name: item }).click();
        const dialog = page.getByRole("dialog", { name: item.replace("导入", "导入") });
        await dialog.locator("input").first().fill(url);
        const response = page.waitForResponse((r) => r.url().includes("/import/") && r.request().method() === "POST", { timeout: 60_000 });
        await dialog.getByRole("button", { name: "读取画布" }).click();
        const r = await response;
        const body = (await r.json()) as { msg?: string };
        // 容器里不能访问这些外部服务：必须是可读原因，不能是笼统的「系统处理失败」
        expect(body.msg, `${item}：HTTP ${r.status()} ${body.msg}`).toMatch(reason);
        await expect(page.locator(".ant-message").getByText(reason).first()).toBeVisible();
        await shot(page, `29-import-${item.replace(/^导入\s*/, "").replace(/\s*画布$/, "")}`);
        await dialog.getByRole("button", { name: /close|关闭/i }).first().click();
        await expect(dialog).toBeHidden();
    }
});

test("30 节点：各类型（图片上传、视频、音频、绘图、分镜脚本、背板、文件夹、转换、批量创作表、世界引擎、角色卡）", async () => {
    await page.goto("/yingce-canvas/canvas");
    await page.getByRole("button", { name: "新建画布" }).first().click();
    await waitEditor(page);
    const id = canvasIdFromUrl(page);
    await setZoom("25%");
    // 上传文件 → 图片节点（带真实图片）
    const png = path.join(zipDir, "hc10.png");
    fs.writeFileSync(png, Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAEAAAAAkCAIAAAC2bqvFAAAAU0lEQVR4nO3PUQkAIBTAwBfbYIYwliH8OITBAtzmrP11wwUNaEEDWtCAFjSgBQ1oQQNa0IAWNKAFDWhBA1rQgBY0oAUNaEEDWtCAFjSgBQ1owWMXMhuVAM6tdT0AAAAASUVORK5CYII=", "base64")); // 64×36 纯色 PNG
    await page.mouse.dblclick(250, 200);
    await page.getByRole("button", { name: "上传文件" }).click();
    const upload = page.getByRole("dialog").filter({ hasText: "批量导入图片、视频、音频和文本到当前画布" });
    const chooser = page.waitForEvent("filechooser");
    await upload.getByText("拖动文件到这里，或点击选择").click();
    await (await chooser).setFiles(png);
    await expect(upload.getByText("已选 1 项")).toBeVisible();
    await shot(page, "30-upload-dialog");
    await upload.getByRole("button", { name: "添加到画布" }).click();
    await expect(nodesOfKind("image")).toHaveCount(1, { timeout: 30_000 });
    await page.keyboard.press("Escape");
    // 上传弹窗关闭有动画，动画期间透明的 .ant-modal-wrap 仍盖在画布上，双击会落在它上面（HC-11 复跑时间歇失败的原因）
    await expect(page.locator(".ant-modal-wrap:visible")).toHaveCount(0, { timeout: 10_000 });
    const layout: Array<[number, number, string]> = [
        [550, 200, "视频"],
        [850, 200, "音频"],
        [1150, 200, "绘图"],
        [300, 420, "分镜脚本"],
        [700, 420, "转换"],
        [1100, 420, "背板"],
        [250, 650, "批量创作表"],
        [700, 650, "世界引擎"],
        [1050, 650, "文件夹"],
    ];
    await shot(page, "30-node-image-uploaded");
    for (const [x, y, label] of layout) {
        await clickBlank();
        await page.mouse.dblclick(x, y);
        await page.getByRole("button", { name: new RegExp(`^${label}`) }).last().click();
        await page.waitForTimeout(600);
        await page.keyboard.press("Escape");
        await page.waitForTimeout(300);
    }
    // 角色卡：弹窗里新建一张角色卡，画布上出现角色节点
    await clickBlank();
    await page.getByRole("button", { name: "添加节点" }).click();
    await page.getByRole("button", { name: /^角色卡/ }).last().click();
    const roleDialog = page.getByRole("dialog", { name: "角色卡" });
    await roleDialog.getByPlaceholder("角色名称", { exact: true }).fill("小花");
    await roleDialog.getByRole("button", { name: "创建" }).click();
    // 创建后弹窗关闭，画布上出现角色卡节点
    await expect(roleDialog).toBeHidden();
    await expect(nodesOfKind("character").filter({ hasText: "小花" })).toHaveCount(1);
    await shot(page, "30-node-character-card");

    await page.getByRole("button", { name: "精确缩放" }).click();
    await page.getByRole("button", { name: "适应画布" }).click();
    await page.keyboard.press("Escape");
    await page.waitForTimeout(800);
    await shot(page, "30-node-types");
    const saved = await waitServer(page, id, (c) => c.nodes.length >= 10, 30_000);
    const types = new Set(saved.nodes.map((n) => n.type));
    for (const type of ["image", "video", "audio", "drawing", "script", "media-conversion", "frame", "batch-table"]) expect(types, `缺少节点类型 ${type}：${[...types].join(",")}`).toContain(type);
    const image = saved.nodes.find((n) => n.type === "image")!;
    expect(String(image.metadata?.content ?? "")).not.toBe("");
});

test("31 文件夹节点：展开、切换样式", async () => {
    const folder = page.getByRole("button", { name: "展开文件夹并添加内容" }).first();
    await expect(folder).toBeVisible();
    // 用节点搜索定位到文件夹（会放大并居中），样式按钮悬停后才出现
    await clickBlank();
    await page.keyboard.press("Control+f");
    await page.keyboard.type("我的文件");
    await page.keyboard.press("Enter");
    await page.waitForTimeout(800);
    await folder.hover();
    const styleButton = page.getByRole("button", { name: "切换文件夹样式与主题" }).first();
    await styleButton.focus();
    await page.keyboard.press("Enter");
    await page.waitForTimeout(500);
    await shot(page, "31-folder-style");
    await page.keyboard.press("Escape");
    await folder.click();
    await page.waitForTimeout(800);
    await shot(page, "31-folder-expanded");
});

test("32 画布列表：搜索、排序、重命名、删除", async () => {
    await page.goto("/yingce-canvas/canvas");
    const search = page.getByPlaceholder("搜索画布");
    await search.fill(TITLE);
    await expect(page.getByRole("button", { name: new RegExp(`^打开画布 ${TITLE}`) }).first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByRole("button", { name: /^打开画布 自由画布/ })).toHaveCount(0);
    await shot(page, "32-list-search");
    await page.getByRole("button", { name: "画布排序" }).click();
    await page.getByText("按名称", { exact: true }).click();
    // 保持搜索条件（测试数据目录里画布很多，清空后可能不在第一页）
    // 重命名导入的副本（第二张同名卡片）
    const copies = page.getByRole("button", { name: `重命名 ${TITLE}`, exact: true });
    await expect(copies).toHaveCount(2);
    await copies.nth(1).click();
    const input = page.locator("input:focus");
    await input.fill(`${TITLE} 副本`);
    await input.press("Enter");
    await expect(page.getByRole("button", { name: `打开画布 ${TITLE} 副本` })).toBeVisible();
    await shot(page, "32-list-renamed");
    // 删除副本
    await page.getByRole("button", { name: `${TITLE} 副本 画布操作` }).click();
    await page.getByText("删除", { exact: true }).click();
    const confirm = page.getByRole("dialog");
    await shot(page, "32-list-delete-confirm");
    await confirm.getByRole("button", { name: /删除/ }).last().click();
    await expect(page.getByRole("button", { name: `打开画布 ${TITLE} 副本` })).toHaveCount(0, { timeout: 30_000 });
    await shot(page, "32-list-after-delete");
});

test("33 整个走查过程没有页面脚本错误", async () => {
    expect(errors).toEqual([]);
});
