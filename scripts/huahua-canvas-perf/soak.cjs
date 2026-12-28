// HC-25 连续操作看内存：不停地拖动、缩放、平移、框选、撤销、改文字，每分钟强制回收一次并记录内存。
// 用法：node soak.cjs <huahua|upstream> <节点数=500> <分钟=10> [输出文件]
// 结束后核对服务端保存的节点位置与界面一致（自动保存没有丢改动）。
const { execSync } = require("node:child_process");
const fs = require("node:fs");
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext, json } = require("./lib.cjs");

const [side, sizeArg = "500", minutesArg = "10", file] = process.argv.slice(2);
if (!SIDES[side]) {
    console.error("用法：node soak.cjs <huahua|upstream> <节点数=500> <分钟=10> [输出文件]");
    process.exit(2);
}
/** 引擎进程的常驻内存（MB）：花花是 yingce-engine，上游是 up/bin/server。 */
const engineRss = () => {
    try {
        const line = execSync("ps -eo rss=,args=").toString().split("\n").find((l) => l.includes(side === "huahua" ? "tools/yingce-engine/yingce-engine" : "up/bin/server"));
        return line ? Math.round(Number(line.trim().split(/\s+/)[0]) / 1024) : null;
    } catch {
        return null;
    }
};

(async () => {
    const auth = await prepare(side);
    const canvas = await seedCanvas(side, auth.cookie, Number(sizeArg), auth.resources);
    const browser = await chromium.launch(BROWSER);
    const out = { side, size: Number(sizeArg), minutes: Number(minutesArg), loops: 0, saves: 0, failedSaves: 0, saveBytes: 0, errors: [], samples: [] };
    try {
        const context = await openContext(browser, side, auth);
        const page = await context.newPage();
        page.on("pageerror", (e) => out.errors.push(e.message));
        page.on("response", (r) => {
            if (r.request().method() !== "PATCH" || !r.url().includes("/operations")) return;
            out.saves++;
            out.saveBytes += (r.request().postData() || "").length;
            if (r.status() >= 400) out.failedSaves++;
        });
        const cdp = await context.newCDPSession(page);
        await cdp.send("Performance.enable");
        await page.goto(`${SIDES[side].canvas}/${canvas.id}`);
        await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
        const setZoom = async (name) => {
            await page.getByRole("button", { name: "精确缩放" }).click();
            await page.getByRole("button", { name, exact: true }).click();
            await page.keyboard.press("Escape");
            await page.waitForTimeout(500);
        };
        await setZoom("25%");
        const started = Date.now();
        const sample = async () => {
            await cdp.send("HeapProfiler.collectGarbage");
            await cdp.send("HeapProfiler.collectGarbage");
            const m = Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((x) => [x.name, x.value]));
            out.samples.push({ minute: +((Date.now() - started) / 60_000).toFixed(1), heapMB: +(m.JSHeapUsedSize / 1048576).toFixed(1), domNodes: m.Nodes, listeners: m.JSEventListeners, engineMB: engineRss() });
        };
        const target = () =>
            page.evaluate((n) => {
                const list = [...document.querySelectorAll('[data-node-id][data-node-kind="image"]')]
                    .map((el) => ({ id: el.dataset.nodeId, r: el.getBoundingClientRect() }))
                    .filter(({ id, r }) => r.left > 120 && r.right < 1200 && r.top > 120 && r.bottom < 700 && document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)?.closest("[data-node-id]")?.dataset.nodeId === id);
                const hit = list[n % Math.max(1, list.length)];
                return hit && { x: hit.r.left + hit.r.width / 2, y: hit.r.top + hit.r.height / 2 };
            }, out.loops);
        const drag = async (x, y, dx, dy) => {
            await page.mouse.move(x, y);
            await page.mouse.down();
            await page.mouse.move(x + dx, y + dy, { steps: 20 });
            await page.mouse.up();
        };
        await sample();
        const end = started + out.minutes * 60_000;
        while (Date.now() < end) {
            const n = out.loops;
            const t = await target();
            if (t) await drag(t.x, t.y, n % 2 ? 30 : -30, n % 4 < 2 ? 20 : -20);
            if (n % 3 === 0) {
                await page.waitForTimeout(300);
                await page.keyboard.press("Control+z");
            }
            await page.keyboard.press("Escape");
            await page.mouse.move(760, 420);
            for (let i = 0; i < 20; i++) await page.mouse.wheel(i < 10 ? 80 : -80, i < 10 ? 60 : -60);
            await page.keyboard.down("Control");
            for (let i = 0; i < 20; i++) await page.mouse.wheel(0, i < 10 ? -40 : 40);
            await page.keyboard.up("Control");
            if (n % 5 === 0) {
                await page.keyboard.press("Control+a");
                await page.waitForTimeout(100);
                await page.keyboard.press("Escape");
            }
            if (n % 10 === 9) await setZoom("适应画布").then(() => setZoom("25%"));
            await page.waitForTimeout(400);
            out.loops++;
            if (Date.now() - started > out.samples.length * 60_000) await sample();
        }
        await page.waitForTimeout(6000); // 等最后一次自动保存
        await sample();
        // 核对：重新打开（全新浏览器数据，只能来自服务端）看到的位置 = 当前界面上的位置
        const { base, api, canvas: route } = SIDES[side];
        const positions = (p) =>
            p.evaluate(() => {
                const all = [...document.querySelectorAll("[data-node-id][data-node-kind]")].map((el) => [el.dataset.nodeId, el.getBoundingClientRect()]);
                const o = all.find(([id]) => id === "g0-t0")[1];
                return Object.fromEntries(all.map(([id, r]) => [id, `${Math.round((r.left - o.left) / 2)},${Math.round((r.top - o.top) / 2)}`]));
            });
        await setZoom("适应画布");
        await page.waitForTimeout(1500);
        const local = await positions(page);
        const fresh = await openContext(browser, side, auth);
        const other = await fresh.newPage();
        await other.goto(`${route}/${canvas.id}`);
        await other.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
        await other.getByRole("button", { name: "精确缩放" }).click();
        await other.getByRole("button", { name: "适应画布", exact: true }).click();
        await other.keyboard.press("Escape");
        await other.waitForTimeout(2500);
        const saved = await positions(other);
        const diff = Object.keys(local).filter((id) => saved[id] !== local[id]);
        const { body } = await json(`${base}${api}/canvas-projects/${canvas.id}`, { headers: { cookie: auth.cookie } });
        out.check = { compared: Object.keys(local).length, different: diff.length, serverNodes: body?.data?.project?.nodes?.length, revision: body?.data?.project?.revision };
    } finally {
        await browser.close();
    }
    if (file) fs.writeFileSync(file, JSON.stringify(out, null, 2));
    console.log(JSON.stringify(out));
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
