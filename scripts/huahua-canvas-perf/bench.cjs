// HC-25 单次测量：对一边（huahua|upstream）、一种规模跑一遍全部项目，输出 JSON。
// 用法：node bench.cjs <huahua|upstream> <节点数> [输出文件]；一次约 40 秒。批量对比用 compare.cjs。
const fs = require("node:fs");
const { chromium } = require("playwright");
const { SIDES, BROWSER, prepare, seedCanvas, openContext } = require("./lib.cjs");

/** 页面内埋点：长任务、节点挂载时间、按需采集的逐帧间隔。 */
function probe() {
    const perf = (window.__perf = { first: 0, last: 0, count: 0, long: 0, frames: null });
    new PerformanceObserver((list) => list.getEntries().forEach((e) => (perf.long += Math.max(0, e.duration - 50)))).observe({ type: "longtask", buffered: true });
    const tick = (now) => {
        if (perf.frames) perf.frames.push(now);
        else {
            const count = document.querySelectorAll("[data-node-id]").length;
            if (count !== perf.count) {
                perf.count = count;
                perf.last = now;
                if (!perf.first && count) perf.first = now;
            }
        }
        requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
}

async function bench(side, size, { shot } = {}) {
    const auth = await prepare(side);
    const canvas = await seedCanvas(side, auth.cookie, size, auth.resources);
    const url = `${SIDES[side].canvas}/${canvas.id}`;
    const out = { side, size, nodes: canvas.nodes, connections: canvas.connections, errors: [] };
    const browser = await chromium.launch(BROWSER);
    try {
        const context = await openContext(browser, side, auth);
        await context.addInitScript(probe);
        const page = await context.newPage();
        page.on("pageerror", (e) => out.errors.push(e.message));
        const cdp = await context.newCDPSession(page);
        await cdp.send("Performance.enable");
        const metrics = async () => Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));

        // ---- 打开：冷（全新浏览器数据）与热（刷新，本地已有缓存） ----
        const settled = async () => {
            await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 90_000 });
            await page.waitForFunction(() => window.__perf.first && performance.now() - window.__perf.last > 1200, null, { timeout: 90_000 });
            return page.evaluate(() => ({ first: Math.round(window.__perf.first), last: Math.round(window.__perf.last), blocked: Math.round(window.__perf.long) }));
        };
        const requests = [];
        page.on("requestfinished", (r) => requests.push(r));
        await page.goto(url);
        const cold = await settled();
        const doc = requests.find((r) => r.method() === "GET" && r.url().endsWith(`/canvas-projects/${canvas.id}`));
        out.openCold = cold.first;
        out.openColdSettled = cold.last;
        out.openColdBlocked = cold.blocked;
        out.openRequests = requests.length;
        out.docLoadMs = doc ? Math.round(doc.timing().responseEnd) : null;
        await page.reload();
        const warm = await settled();
        out.openWarm = warm.first;
        out.openWarmSettled = warm.last;

        // ---- 流畅度：每个动作都按固定步数派发真实输入，统计帧间隔与主线程占用 ----
        const measure = async (name, action) => {
            await page.waitForTimeout(400);
            const before = await metrics();
            await page.evaluate(() => {
                window.__perf.long = 0;
                window.__perf.frames = [];
            });
            const started = Date.now();
            await action();
            const elapsed = Date.now() - started;
            const { frames, long } = await page.evaluate(() => {
                const result = { frames: window.__perf.frames, long: window.__perf.long };
                window.__perf.frames = null;
                return result;
            });
            const after = await metrics();
            const gaps = frames.slice(1).map((t, i) => t - frames[i]).sort((a, b) => a - b);
            const total = frames.at(-1) - frames[0];
            out[name] = {
                fps: +((gaps.length / total) * 1000).toFixed(1),
                p95: +gaps[Math.floor(gaps.length * 0.95)].toFixed(1),
                max: +gaps.at(-1).toFixed(1),
                blocked: Math.round(long),
                cpuMs: Math.round((after.TaskDuration - before.TaskDuration) * 1000),
                scriptMs: Math.round((after.ScriptDuration - before.ScriptDuration) * 1000),
                elapsed,
            };
        };
        const mod = process.platform === "darwin" ? "Meta" : "Control";
        const drag = async (from, to, steps = 60) => {
            await page.mouse.move(from.x, from.y);
            await page.mouse.down();
            for (let i = 1; i <= steps; i++) {
                await page.mouse.move(from.x + ((to.x - from.x) * i) / steps, from.y + ((to.y - from.y) * i) / steps);
                await page.waitForTimeout(12);
            }
        };
        const pan = async () => {
            for (let i = 0; i < 60; i++) {
                await page.mouse.wheel(i < 30 ? 60 : -60, i < 30 ? 40 : -40);
                await page.waitForTimeout(12);
            }
        };
        const zoom = async () => {
            await page.keyboard.down(mod);
            for (let i = 0; i < 60; i++) {
                await page.mouse.wheel(0, i < 30 ? -40 : 40);
                await page.waitForTimeout(12);
            }
            await page.keyboard.up(mod);
        };
        const setZoom = async (name) => {
            await page.getByRole("button", { name: "精确缩放" }).click();
            await page.getByRole("button", { name, exact: true }).click();
            await page.keyboard.press("Escape");
            await page.waitForTimeout(600);
            await page.waitForFunction(() => performance.now() - window.__perf.last > 800, null, { timeout: 30_000 });
        };
        const visible = () => page.evaluate(() => document.querySelectorAll("[data-node-id]").length);

        // 全图视角：所有节点都在屏幕内，渲染压力最大
        await setZoom("适应画布");
        out.mountedOverview = await visible();
        if (shot) await page.screenshot({ path: `${shot}-overview.png` });
        await page.mouse.move(760, 420);
        await measure("panOverview", pan);
        await measure("zoomOverview", zoom);

        // 工作视角：25% 缩放。刷新后恢复的视口取决于上次防抖保存的时机，不固定；
        // 先"适应画布"再切 25%，保证两边每次都从同一位置开始（起点记进 workStart，对比时校验）
        await page.reload();
        await settled();
        const workView = async () => {
            await setZoom("适应画布");
            await setZoom("25%");
            return page.evaluate(() => {
                const el = [...document.querySelectorAll("[data-node-id][data-node-kind]")].sort((a, b) => a.dataset.nodeId.localeCompare(b.dataset.nodeId))[0];
                const r = el.getBoundingClientRect();
                return `${el.dataset.nodeId}@${Math.round(r.left)},${Math.round(r.top)}`;
            });
        };
        out.workStart = await workView();
        out.mountedWork = await visible();
        await page.mouse.move(760, 420);
        await measure("panWork", pan);
        await measure("zoomWork", zoom);
        await workView();
        if (shot) await page.screenshot({ path: `${shot}-work.png` });

        // ---- 拖动节点 → 自动保存 → 撤销 ----
        const target = await page.evaluate(() => {
            const boxes = [...document.querySelectorAll('[data-node-id][data-node-kind="image"]')].map((el) => ({ id: el.dataset.nodeId, r: el.getBoundingClientRect() }));
            const hit = boxes
                .filter(({ r }) => r.left > 120 && r.right < 1300 && r.top > 120 && r.bottom < 760)
                .filter(({ id, r }) => document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)?.closest("[data-node-id]")?.dataset.nodeId === id)
                .sort((a, b) => Math.hypot(a.r.left - 600, a.r.top - 400) - Math.hypot(b.r.left - 600, b.r.top - 400))[0];
            return hit && { id: hit.id, x: hit.r.left + hit.r.width / 2, y: hit.r.top + hit.r.height / 2, left: hit.r.left };
        });
        if (!target) throw new Error("工作视角里找不到可拖动的图片节点");
        const leftOf = (id) => page.evaluate((nodeId) => document.querySelector(`[data-node-id="${nodeId}"]`)?.getBoundingClientRect().left, id);
        const isSave = (r) => r.method() === "PATCH" && r.url().includes("/operations");
        const nextSave = () => page.waitForEvent("requestfinished", { predicate: isSave, timeout: 30_000 });
        const saveStats = async (request, since) => {
            const t = request.timing();
            const response = await request.response();
            return { waitMs: Math.round(t.startTime - since), requestMs: Math.round(t.responseEnd), bytes: Buffer.byteLength(request.postData() || ""), replyBytes: (await response.body()).length, status: response.status() };
        };
        await measure("dragNode", () => drag(target, { x: target.x + 150, y: target.y + 60 }));
        let pending = nextSave();
        let since = Date.now();
        await page.mouse.up();
        out.save = await saveStats(await pending, since);
        if (Math.abs((await leftOf(target.id)) - target.left) < 40) throw new Error("节点没有被拖动");
        await page.waitForTimeout(500);
        const beforeUndo = Date.now();
        await page.keyboard.press(`${mod}+z`);
        await page.waitForFunction(({ id, left }) => Math.abs(document.querySelector(`[data-node-id="${id}"]`).getBoundingClientRect().left - left) < 2, { id: target.id, left: target.left }, { polling: "raf", timeout: 15_000 });
        out.undoMs = Date.now() - beforeUndo;
        await nextSave().catch(() => out.errors.push("撤销后没有自动保存"));

        // ---- 框选、全选后整体拖动 ----
        await page.keyboard.press("Escape");
        // 从屏幕左上的空白处（背板之外）开始拉框
        const blank = await page.evaluate(() => {
            for (let y = 90; y < 700; y += 10) for (let x = 90; x < 1300; x += 10) if (!document.elementFromPoint(x, y)?.closest("[data-node-id],button,[data-canvas-no-zoom],header")) return { x, y };
            return { x: 90, y: 90 };
        });
        await measure("boxSelect", async () => {
            await drag(blank, { x: 1330, y: 800 });
            await page.mouse.up();
            await page.waitForTimeout(150);
        });
        await page.keyboard.press("Escape");
        await page.mouse.click(blank.x, blank.y);
        const selectStart = Date.now();
        await page.keyboard.press(`${mod}+a`);
        await page.getByRole("button", { name: /^批量连接 \d+ 个节点/ }).waitFor({ timeout: 20_000 });
        out.selectAllMs = Date.now() - selectStart;
        const now = await page.evaluate((id) => {
            const r = document.querySelector(`[data-node-id="${id}"]`).getBoundingClientRect();
            return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
        }, target.id);
        await measure("dragAll", () => drag(now, { x: now.x + 90, y: now.y + 40 }));
        pending = nextSave();
        since = Date.now();
        await page.mouse.up();
        out.saveAll = await saveStats(await pending, since);
        for (let left = canvas.nodes - 500; left > 0; left -= 500) {
            const more = await saveStats(await nextSave(), since); // 服务端每笔最多 500 个操作，超出的分笔提交
            out.saveAll.requestMs += more.requestMs;
            out.saveAll.bytes += more.bytes;
        }

        // ---- 内存（强制回收后） ----
        await page.waitForTimeout(1500);
        await cdp.send("HeapProfiler.collectGarbage");
        await cdp.send("HeapProfiler.collectGarbage");
        const end = await metrics();
        out.heapMB = +(end.JSHeapUsedSize / 1048576).toFixed(1);
        out.domNodes = end.Nodes;
        out.listeners = end.JSEventListeners;
    } finally {
        await browser.close();
    }
    return out;
}

module.exports = { bench };
if (require.main === module) {
    const [side, size, file] = process.argv.slice(2);
    if (!SIDES[side] || !Number(size)) {
        console.error("用法：node bench.cjs <huahua|upstream> <节点数> [输出文件]");
        process.exit(2);
    }
    bench(side, Number(size), { shot: process.env.SHOT })
        .then((result) => {
            if (file) fs.writeFileSync(file, JSON.stringify(result, null, 2));
            console.log(JSON.stringify(result, null, 1));
        })
        .catch((error) => {
            console.error(error);
            process.exit(1);
        });
}
