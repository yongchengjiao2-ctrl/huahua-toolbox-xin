// HC-25 瓶颈分析：录一段"全选后拖动"和"25% 缩放"，按浏览器阶段（脚本、样式、布局、绘制、栅格化）汇总耗时。
// 用法：node profile.cjs <huahua|upstream> <节点数>；约 20 秒
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext } = require("./lib.cjs");
const [side, size = "500"] = process.argv.slice(2);
if (!SIDES[side]) {
    console.error("用法：node profile.cjs <huahua|upstream> <节点数>");
    process.exit(2);
}
const MAIN = ["FunctionCall", "FireAnimationFrame", "EventDispatch", "TimerFire", "RunMicrotasks", "UpdateLayoutTree", "Layout", "PrePaint", "Paint", "Layerize", "Commit", "HitTest", "MajorGC", "MinorGC"];
const OTHER = ["RasterTask", "ImageDecodeTask", "Decode Image", "GPUTask"];

(async () => {
    const auth = await prepare(side);
    const canvas = await seedCanvas(side, auth.cookie, Number(size), auth.resources);
    const browser = await chromium.launch(BROWSER);
    try {
        const context = await openContext(browser, side, auth);
        const page = await context.newPage();
        await page.goto(`${SIDES[side].canvas}/${canvas.id}`);
        await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
        const setZoom = async (name) => {
            await page.getByRole("button", { name: "精确缩放" }).click();
            await page.getByRole("button", { name, exact: true }).click();
            await page.keyboard.press("Escape");
            await page.waitForTimeout(2000);
        };
        const trace = async (label, action) => {
            await browser.startTracing(page, { categories: ["devtools.timeline", "disabled-by-default-devtools.timeline", "v8.execute", "cc"] });
            await action();
            const { traceEvents } = JSON.parse((await browser.stopTracing()).toString());
            const sum = {};
            const count = {};
            for (const e of traceEvents) {
                if (e.ph !== "X" || !(MAIN.includes(e.name) || OTHER.includes(e.name))) continue;
                sum[e.name] = (sum[e.name] || 0) + e.dur / 1000;
                count[e.name] = (count[e.name] || 0) + 1;
            }
            console.log(`\n${side} ${size} 节点 ${label}`);
            for (const [name, ms] of Object.entries(sum).sort((a, b) => b[1] - a[1])) console.log(`  ${name.padEnd(20)} ${ms.toFixed(0).padStart(7)} ms  ${count[name]} 次`);
        };
        await setZoom("适应画布");
        await setZoom("25%");
        await page.mouse.move(760, 420);
        await trace("25% 缩放", async () => {
            await page.keyboard.down("Control");
            for (let i = 0; i < 60; i++) {
                await page.mouse.wheel(0, i < 30 ? -40 : 40);
                await page.waitForTimeout(12);
            }
            await page.keyboard.up("Control");
        });
        await setZoom("适应画布");
        await setZoom("25%");
        // 先点空白处让画布拿回焦点，再确认真的全选了，否则录到的只是拖动单个节点
        const blank = await page.evaluate(() => {
            for (let y = 90; y < 700; y += 10) for (let x = 90; x < 1300; x += 10) if (!document.elementFromPoint(x, y)?.closest("[data-node-id],button,[data-canvas-no-zoom],header")) return { x, y };
            return { x: 90, y: 90 };
        });
        // 缩放菜单关闭后焦点留在"精确缩放"按钮上，此时 Ctrl+A 选中的是页面文字（两边相同），先取消焦点
        await page.evaluate(() => document.activeElement?.blur());
        await page.mouse.click(blank.x, blank.y);
        await page.waitForTimeout(300);
        await page.keyboard.press("Control+a");
        await page.getByRole("button", { name: /^批量连接 \d+ 个节点/ }).waitFor({ timeout: 20_000 });
        await page.waitForTimeout(1500);
        const at = await page.evaluate(() => {
            for (const el of document.querySelectorAll('[data-node-id][data-node-kind="image"]')) {
                const r = el.getBoundingClientRect();
                const x = r.left + r.width / 2;
                const y = r.top + r.height / 2;
                if (x > 200 && x < 1200 && y > 150 && y < 700 && document.elementFromPoint(x, y)?.closest("[data-node-id]") === el) return { x, y };
            }
        });
        await page.mouse.move(at.x, at.y);
        await page.mouse.down();
        await trace("全选后拖动", async () => {
            for (let i = 1; i <= 40; i++) {
                await page.mouse.move(at.x + i * 2, at.y + i);
                await page.waitForTimeout(12);
            }
        });
        await page.mouse.up();
    } finally {
        await browser.close();
    }
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
