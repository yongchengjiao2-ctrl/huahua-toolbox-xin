// HC-19 走查：精简安装包里的大资源首次使用时下载；下载不了时有中文提示。
// 环境：web 目录里的画布用 packaging/canvas-resources.mjs slim 处理过，数据目录是空的。
//   能下载：先起好下载地址，直接运行。
//   不能下载：core-engine 带 HUAHUA_CANVAS_RESOURCE_URL=http://127.0.0.1:1/ 启动，运行时加 HC19_OFFLINE=1。
// 完整安装包（没做精简）也应该全部通过。
import * as path from "node:path";
import { expect, test, type Page } from "playwright/test";
import { openCanvasContext, shot, waitEditor } from "./helpers";

const OFFLINE = process.env.HC19_OFFLINE === "1";
const PHOTO = path.resolve(__dirname, "../../public/ecommerce-models/cn-woman.png");

test.describe.configure({ mode: "serial" });

let page: Page;
let errors: string[];

test.beforeAll(async ({ browser }) => {
    ({ page, errors } = await openCanvasContext(browser));
    await page.getByRole("button", { name: "新建画布" }).first().waitFor({ timeout: 90_000 }); // 引擎首次启动较慢
});

/** 选择器命中的 CSS 背景图都能取到真实图片。 */
async function backgroundsReady(selector: string, count: number) {
    const load = () =>
        page.locator(selector).evaluateAll(async (list) => {
            const urls = list.map((el) => /url\("([^"]+)"\)/.exec(getComputedStyle(el).backgroundImage)?.[1] || "").filter(Boolean);
            const sizes = await Promise.all(urls.map((url) => new Promise<number>((done) => Object.assign(new Image(), { onload: (event: Event) => done((event.target as HTMLImageElement).naturalWidth), onerror: () => done(0), src: url }))));
            return sizes.filter((width) => width > 0).length;
        });
    await expect.poll(load, { timeout: 30_000 }).toBeGreaterThanOrEqual(count);
}

async function openImageTool(name: string) {
    await page.locator('[data-node-id][data-node-kind="image"]').click();
    const bar = page.getByRole("toolbar", { name: "节点快捷工具" });
    await bar.getByRole("button", { name: "画面调整" }).click();
    await page.getByRole("menuitem", { name }).click();
}

test("01 图片节点：打光预设", async () => {
    await page.goto("/yingce-canvas/canvas");
    await page.getByRole("button", { name: "新建画布" }).first().click();
    await waitEditor(page);
    await page.mouse.dblclick(250, 200);
    await page.getByRole("button", { name: "上传文件" }).click();
    const upload = page.getByRole("dialog").filter({ hasText: "批量导入图片、视频、音频和文本到当前画布" });
    const chooser = page.waitForEvent("filechooser");
    await upload.getByText("拖动文件到这里，或点击选择").click();
    await (await chooser).setFiles(PHOTO);
    await upload.getByRole("button", { name: "添加到画布" }).click();
    const node = page.locator('[data-node-id][data-node-kind="image"]');
    await expect(node).toHaveCount(1, { timeout: 30_000 });
    await expect(page.locator(".ant-modal-wrap:visible")).toHaveCount(0, { timeout: 10_000 });
    await page.mouse.move(1000, 400);
    await page.mouse.wheel(-250, -300); // 把节点往下移，上方的工具条才不会跑出屏幕
    await openImageTool("打光");
    const images = '[style*="/lighting-presets/"]';
    await expect(page.locator(images).first()).toBeAttached();
    if (OFFLINE) await expect(page.getByText(/打光预设图下载失败，请检查网络后重试/)).toBeVisible({ timeout: 30_000 });
    else await backgroundsReady(images, 8);
    await shot(page, OFFLINE ? "01-lighting-offline" : "01-lighting");
    await page.keyboard.press("Escape");
});

test("02 图片节点：情绪编辑的人脸识别", async () => {
    await expect(page.locator(".ant-modal-wrap:visible")).toHaveCount(0, { timeout: 10_000 });
    await openImageTool("表情调整");
    if (OFFLINE) await expect(page.getByText(/人脸识别组件下载失败，请检查网络后重试/).first()).toBeVisible({ timeout: 30_000 });
    else await expect(page.getByText(/识别到 \d+ 张人脸/).first()).toBeVisible({ timeout: 60_000 });
    await shot(page, OFFLINE ? "02-face-offline" : "02-face");
});

test("03 没有页面脚本错误", async () => {
    expect(errors).toEqual([]);
});
