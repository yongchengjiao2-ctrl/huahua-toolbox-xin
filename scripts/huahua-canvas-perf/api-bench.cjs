// HC-25 接口级对照：不经过浏览器，直接量读取画布和自动保存的服务端耗时（花花含 core-engine 转发）。
// 用法：node api-bench.cjs [规模=500,1000] [次数=30]；两边逐次交替，约 30 秒。写入有每分钟 120 次的频控，撞上会自动等待。
const { SIDES, prepare, seedCanvas, median } = require("./lib.cjs");
const [sizes = "500,1000", timesArg = "30"] = process.argv.slice(2);

(async () => {
    const times = Number(timesArg);
    const auths = {};
    for (const side of Object.keys(SIDES)) auths[side] = await prepare(side);
    for (const size of sizes.split(",").map(Number)) {
        const ctx = {};
        for (const side of Object.keys(SIDES)) {
            const { id } = await seedCanvas(side, auths[side].cookie, size, auths[side].resources);
            const url = `${SIDES[side].base}${SIDES[side].api}/canvas-projects/${id}`;
            ctx[side] = { id, url, headers: { cookie: auths[side].cookie, "content-type": "application/json" }, ms: { session: [], read: [], saveOne: [], saveMany: [] } };
        }
        const timed = async (side, name, path, init) => {
            const c = ctx[side];
            let started = performance.now();
            let res = await fetch(path, { ...init, headers: c.headers });
            while (res.status === 429) {
                await new Promise((done) => setTimeout(done, 5000)); // 撞上写入频控就等，等待不计时
                started = performance.now();
                res = await fetch(path, { ...init, headers: c.headers });
            }
            const text = await res.text();
            c.ms[name].push(performance.now() - started);
            if (!res.ok) throw new Error(`${side} ${name}：${res.status} ${text.slice(0, 200)}`);
            return JSON.parse(text);
        };
        for (let i = -3; i < times; i++) {
            for (const side of i % 2 ? ["huahua", "upstream"] : ["upstream", "huahua"]) {
                const c = ctx[side];
                await timed(side, "session", `${SIDES[side].base}${SIDES[side].api}/auth/session`);
                const doc = (await timed(side, "read", c.url)).data.project;
                const patch = (nodes) => JSON.stringify({ mutationId: `m-${Date.now()}-${Math.random()}`, operations: nodes.map((n) => ({ type: "patch_node", id: n.id, patch: { position: { x: n.position.x + 1, y: n.position.y } }, before: { position: n.position } })) });
                await timed(side, "saveOne", `${c.url}/operations`, { method: "PATCH", body: patch(doc.nodes.slice(0, 1)) });
                await timed(side, "saveMany", `${c.url}/operations`, { method: "PATCH", body: patch(doc.nodes.slice(1, 500)) });
                if (i < 0) for (const list of Object.values(c.ms)) list.length = 0; // 前 3 轮预热不计
            }
        }
        for (const name of ["session", "read", "saveOne", "saveMany"]) {
            const [a, b] = ["huahua", "upstream"].map((side) => median(ctx[side].ms[name]));
            console.log(`${size} 节点 ${name.padEnd(9)} 花花 ${a.toFixed(1)} ms  上游 ${b.toFixed(1)} ms  ${(((a - b) / b) * 100).toFixed(1)}%`);
        }
    }
})().catch((error) => {
    console.error(error);
    process.exit(1);
});
