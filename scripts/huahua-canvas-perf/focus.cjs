// HC-25 定点复测：同一个浏览器里两边逐次交替、多次重复，只量波动大的几项（刷新打开、25% 缩放、拖动、撤销）。
// 用法：node focus.cjs [节点数=500] [轮数=10] [左=huahua] [右=upstream]；左右写成同一边就是"自己比自己"，用来看测量本身的误差。
// 撤销从页面收到按键算到节点回到原位，不含测试程序的通信时间。
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext, median } = require("./lib.cjs");
const [size = "500", rounds = "10", left = "huahua", right = "upstream"] = process.argv.slice(2);

(async () => {
    const browser = await chromium.launch(BROWSER);
    const slots = [];
    for (const side of [left, right]) {
        const auth = await prepare(side);
        const canvas = await seedCanvas(side, auth.cookie, Number(size), auth.resources);
        const context = await openContext(browser, side, auth);
        await context.addInitScript(() => {
            const tick = () => {
                const now = performance.now();
                const count = document.querySelectorAll("[data-node-id]").length;
                if (count && !window.__first) window.__first = now;
                const u = window.__undo;
                const el = u?.at && document.querySelector(`[data-node-id="${u.id}"]`);
                if (el && Math.abs(el.getBoundingClientRect().left - u.left) < 2) {
                    u.done(now - u.at);
                    window.__undo = null;
                }
                requestAnimationFrame(tick);
            };
            requestAnimationFrame(tick);
            window.addEventListener("keydown", (e) => {
                if (e.key === "z" && window.__undo) window.__undo.at = performance.now();
            }, true);
        });
        slots.push({ side, url: `${SIDES[side].canvas}/${canvas.id}`, context, ms: { 刷新打开ms: [], 缩放帧率: [], 缩放主线程ms: [], 拖动主线程ms: [], 撤销ms: [] } });
    }
    const sample = async ({ url, context, ms }, keep) => {
        const page = await context.newPage();
        const cdp = await context.newCDPSession(page);
        await cdp.send("Performance.enable");
        const cpu = async () => (await cdp.send("Performance.getMetrics")).metrics.find((m) => m.name === "TaskDuration").value * 1000;
        const add = (name, value) => keep && ms[name].push(value);
        await page.goto(url);
        await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
        await page.waitForFunction(() => window.__first);
        add("刷新打开ms", await page.evaluate(() => window.__first));
        await page.waitForTimeout(800);
        for (const name of ["适应画布", "25%"]) {
            await page.getByRole("button", { name: "精确缩放" }).click();
            await page.getByRole("button", { name, exact: true }).click();
            await page.keyboard.press("Escape");
            await page.waitForTimeout(1000);
        }
        await page.mouse.move(760, 420);
        let before = await cpu();
        await page.evaluate(() => {
            window.__frames = 0;
            window.__since = performance.now();
            const f = () => (window.__frames++, (window.__raf = requestAnimationFrame(f)));
            f();
        });
        await page.keyboard.down("Control");
        for (let i = 0; i < 40; i++) {
            await page.mouse.wheel(0, i < 20 ? -40 : 40);
            await page.waitForTimeout(12);
        }
        await page.keyboard.up("Control");
        add("缩放帧率", await page.evaluate(() => (cancelAnimationFrame(window.__raf), (window.__frames * 1000) / (performance.now() - window.__since))));
        add("缩放主线程ms", (await cpu()) - before);
        await page.waitForTimeout(1000);
        for (let k = 0; k < 2; k++) {
            const t = await page.evaluate(() => {
                for (const el of document.querySelectorAll('[data-node-id][data-node-kind="image"]')) {
                    const r = el.getBoundingClientRect();
                    const [x, y] = [r.left + r.width / 2, r.top + r.height / 2];
                    if (x > 200 && x < 1100 && y > 150 && y < 700 && document.elementFromPoint(x, y)?.closest("[data-node-id]") === el) return { id: el.dataset.nodeId, x, y, left: r.left };
                }
            });
            before = await cpu();
            await page.mouse.move(t.x, t.y);
            await page.mouse.down();
            for (let i = 1; i <= 30; i++) {
                await page.mouse.move(t.x + i * 4, t.y + i);
                await page.waitForTimeout(12);
            }
            add("拖动主线程ms", (await cpu()) - before);
            const saved = page.waitForEvent("requestfinished", { predicate: (r) => r.method() === "PATCH" && r.url().includes("/operations"), timeout: 30_000 });
            await page.mouse.up();
            await saved;
            await page.waitForTimeout(600);
            // 钩子必须先装好再按键；两者同时发出时按键可能先到，就永远等不到计时
            await page.evaluate((target) => {
                window.__undone = new Promise((done) => {
                    window.__undo = { ...target, done };
                    setTimeout(() => done(`撤销 10 秒未回到原位：按键${window.__undo?.at ? "已" : "未"}收到，原 left=${target.left}，现 left=${document.querySelector(`[data-node-id="${target.id}"]`)?.getBoundingClientRect().left}`), 10_000);
                });
            }, { id: t.id, left: t.left });
            await page.keyboard.press("Control+z");
            const undoMs = await page.evaluate(() => window.__undone);
            if (typeof undoMs !== "number") throw new Error(undoMs);
            add("撤销ms", undoMs);
            await page.waitForTimeout(1800);
        }
        await page.close();
    };
    for (let i = -1; i < Number(rounds); i++) for (const slot of i % 2 ? slots : [...slots].reverse()) await sample(slot, i >= 0);
    await browser.close();
    console.log(`${size} 节点，${rounds} 轮交替，中位数（四分位）`);
    const q = (v, p) => [...v].sort((a, b) => a - b)[Math.floor((v.length - 1) * p)];
    for (const name of Object.keys(slots[0].ms)) {
        const [a, b] = slots.map((s) => s.ms[name]);
        const show = (v) => `${median(v).toFixed(1)}（${q(v, 0.25).toFixed(1)}～${q(v, 0.75).toFixed(1)}）`;
        console.log(`  ${name.padEnd(8, "　")} ${left} ${show(a)}  ${right} ${show(b)}  ${(((median(a) - median(b)) / median(b)) * 100).toFixed(1)}%`);
    }
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
