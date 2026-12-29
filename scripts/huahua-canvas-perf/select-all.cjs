// HC-25 全选响应专项对照：同一个浏览器里两边交替，从按下 Ctrl+A 到出现多选工具栏（在页面内计时，不含测试程序通信时间）。
// 用法：node select-all.cjs [节点数=500] [轮数=10] [左=huahua] [右=upstream]
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext, median } = require("./lib.cjs");
const [size = "500", rounds = "10", left = "huahua", right = "upstream"] = process.argv.slice(2);

(async () => {
    const browser = await chromium.launch(BROWSER);
    try {
        const slots = [];
        for (const side of [left, right]) {
            const auth = await prepare(side);
            const canvas = await seedCanvas(side, auth.cookie, Number(size), auth.resources);
            const page = await (await openContext(browser, side, auth)).newPage();
            await page.goto(`${SIDES[side].canvas}/${canvas.id}`);
            await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
            await page.waitForTimeout(1500);
            for (const name of ["适应画布", "25%"]) {
                await page.getByRole("button", { name: "精确缩放" }).click();
                await page.getByRole("button", { name, exact: true }).click();
                await page.keyboard.press("Escape");
                await page.waitForTimeout(2000);
            }
            slots.push({ page, ms: [] });
        }
        for (let i = -1; i < Number(rounds); i++) {
            for (const { page, ms } of i % 2 ? slots : [...slots].reverse()) {
                await page.bringToFront();
                await page.evaluate(() => {
                    document.activeElement?.blur();
                    const ready = () => [...document.querySelectorAll("button[aria-label]")].some((b) => /^批量连接 \d+ 个节点/.test(b.getAttribute("aria-label")));
                    window.__selected = new Promise((done, fail) => {
                        window.addEventListener("keydown", (e) => {
                            if (e.key !== "a") return;
                            const at = performance.now();
                            const tick = () => (ready() ? done(performance.now() - at) : performance.now() - at > 15_000 ? fail(new Error("15 秒内没有全选")) : requestAnimationFrame(tick));
                            tick();
                        }, { capture: true, once: false });
                    });
                });
                await page.mouse.click(90, 90);
                await page.waitForTimeout(500);
                await page.keyboard.press("Control+a");
                const value = await page.evaluate(() => window.__selected);
                if (i >= 0) ms.push(value);
                await page.waitForTimeout(500);
                await page.keyboard.press("Escape");
                await page.mouse.click(90, 90);
                await page.waitForTimeout(800);
            }
        }
        const [a, b] = slots.map((s) => s.ms);
        const show = (v) => `${median(v).toFixed(0)}（${Math.min(...v).toFixed(0)}～${Math.max(...v).toFixed(0)}）`;
        console.log(`${size} 节点全选响应 ms，${rounds} 轮交替：${left} ${show(a)}  ${right} ${show(b)}  ${(((median(a) - median(b)) / median(b)) * 100).toFixed(1)}%`);
    } finally {
        await browser.close();
    }
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
