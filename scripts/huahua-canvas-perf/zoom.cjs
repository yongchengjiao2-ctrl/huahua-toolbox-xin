// HC-25 全图缩放专项对照：同一个浏览器里两边逐轮交替，每轮新开页面缩放 2 次，拆出脚本、样式、布局耗时。
// 用法：node zoom.cjs [节点数=1000] [轮数=8] [左=huahua] [右=upstream]；左右相同就是看测量误差。每轮打印累计中位数，中断也有数据
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext, median } = require("./lib.cjs");
const [size = "1000", rounds = "8", left = "huahua", right = "upstream"] = process.argv.slice(2);

(async () => {
    const browser = await chromium.launch(BROWSER);
    try {
        const slots = [];
        for (const side of [left, right]) {
            const auth = await prepare(side);
            const canvas = await seedCanvas(side, auth.cookie, Number(size), auth.resources);
            slots.push({ side, url: `${SIDES[side].canvas}/${canvas.id}`, context: await openContext(browser, side, auth), runs: [] });
        }
        const sample = async ({ url, context, runs }, keep) => {
            const page = await context.newPage();
            const cdp = await context.newCDPSession(page);
            await cdp.send("Performance.enable");
            const metrics = async () => Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
            await page.goto(url);
            await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
            await page.waitForTimeout(2000);
            await page.getByRole("button", { name: "精确缩放" }).click();
            await page.getByRole("button", { name: "适应画布", exact: true }).click();
            await page.keyboard.press("Escape");
            await page.waitForTimeout(2000);
            const mounted = await page.locator("[data-node-id]").count();
            if (mounted !== Number(size)) throw new Error(`全图视角只挂载了 ${mounted} 个节点`);
            await page.mouse.move(760, 420);
            for (let k = 0; k < 2; k++) {
                const before = await metrics();
                await page.evaluate(() => {
                    window.__n = 0;
                    window.__t = performance.now();
                    const f = () => (window.__n++, (window.__raf = requestAnimationFrame(f)));
                    f();
                });
                await page.keyboard.down("Control");
                for (let i = 0; i < 30; i++) {
                    await page.mouse.wheel(0, i < 15 ? -40 : 40);
                    await page.waitForTimeout(12);
                }
                await page.keyboard.up("Control");
                const fps = await page.evaluate(() => (cancelAnimationFrame(window.__raf), (window.__n * 1000) / (performance.now() - window.__t)));
                const after = await metrics();
                const ms = (name) => (after[name] - before[name]) * 1000;
                if (keep) runs.push({ 帧率: fps, 主线程ms: ms("TaskDuration"), 脚本ms: ms("ScriptDuration"), 样式ms: ms("RecalcStyleDuration"), 布局ms: ms("LayoutDuration"), 样式次数: after.RecalcStyleCount - before.RecalcStyleCount });
                await page.waitForTimeout(800);
            }
            await page.close();
        };
        const report = (done) => {
            console.log(`${size} 节点全图缩放，${done} 轮 × 2 次交替，中位数（四分位）`);
            const q = (v, p) => [...v].sort((a, b) => a - b)[Math.floor((v.length - 1) * p)];
            for (const name of Object.keys(slots[0].runs[0])) {
                const [a, b] = slots.map((s) => s.runs.map((r) => r[name]));
                const show = (v) => `${median(v).toFixed(1)}（${q(v, 0.25).toFixed(1)}～${q(v, 0.75).toFixed(1)}）`;
                console.log(`  ${name}  ${left} ${show(a)}  ${right} ${show(b)}  ${(((median(a) - median(b)) / median(b)) * 100).toFixed(1)}%`);
            }
        };
        for (let i = -1; i < Number(rounds); i++) {
            for (const slot of i % 2 ? slots : [...slots].reverse()) await sample(slot, i >= 0);
            if (i >= 0) report(i + 1);
        }
    } finally {
        await browser.close();
    }
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
