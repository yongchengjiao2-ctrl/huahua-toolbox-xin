// HC-25 性能对照：两边环境的登录、造数据与浏览器公共部分。
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const HOME = process.env.PERF_HOME || "/tmp/huahua-canvas-perf";
const PASSWORD = "Perf-pass-2026";
const SIDES = {
    huahua: { base: process.env.HUAHUA_BASE || "http://127.0.0.1:18790", api: "/yingce-canvas/api", canvas: "/yingce-canvas/canvas" },
    upstream: { base: process.env.UPSTREAM_BASE || "http://127.0.0.1:18891", api: "/api", canvas: "/canvas" },
};

async function json(url, init) {
    const res = await fetch(url, init);
    const text = await res.text();
    let body;
    try {
        body = JSON.parse(text);
    } catch {
        body = null;
    }
    return { res, body };
}
const post = (body, headers = {}) => ({ method: "POST", headers: { "content-type": "application/json", ...headers }, body: JSON.stringify(body) });

/** 返回 { cookies, query }：接口请求和浏览器都用它们登录。两边都用普通用户。 */
async function login(side) {
    const { base } = SIDES[side];
    if (side === "huahua") {
        const account = { username: "huahua_perf_user", password: PASSWORD, displayName: "性能测试" };
        let { body } = await json(`${base}/api/v1/auth/login`, post(account));
        if (!(body?.token || body?.accessToken)) {
            await json(`${base}/api/v1/auth/register`, post(account));
            ({ body } = await json(`${base}/api/v1/auth/login`, post(account)));
        }
        const token = body?.token || body?.accessToken;
        if (!token) throw new Error("花花测试账号登录失败");
        return { cookies: [{ name: "huahua_canvas_token", value: token }], query: `?hh_token=${encodeURIComponent(token)}` };
    }
    const signIn = async (username) => {
        const { res } = await json(`${base}/api/auth/login`, post({ username, password: PASSWORD }));
        return res.ok ? cookiesOf(res) : null;
    };
    let cookies = await signIn("perf_user");
    if (!cookies) {
        // 上游第一个注册的账号是管理员；测试用它新建的普通账号，和花花这边的身份一致
        await json(`${base}/api/auth/register`, post({ username: "perf_admin", password: PASSWORD, displayName: "perf_admin", acceptedTerms: true }));
        const admin = await signIn("perf_admin");
        if (!admin) throw new Error("上游管理员登录失败");
        const created = await json(`${base}/api/admin/users`, post({ username: "perf_user", password: PASSWORD, displayName: "性能测试", role: "user", status: "active" }, { cookie: admin.map((c) => `${c.name}=${c.value}`).join("; ") }));
        if (!created.res.ok) throw new Error(`上游建号失败：${created.body?.msg}`);
        cookies = await signIn("perf_user");
    }
    if (!cookies) throw new Error("上游测试账号登录失败");
    return { cookies, query: "" };
}
function cookiesOf(res) {
    return res.headers.getSetCookie().map((line) => {
        const pair = line.split(";", 1)[0];
        const at = pair.indexOf("=");
        return { name: pair.slice(0, at), value: pair.slice(at + 1) };
    });
}

/** 固定内容的图片和视频素材（ffmpeg 生成，两边上传同一批文件）。 */
function fixtures() {
    const dir = path.join(HOME, "fixtures");
    fs.mkdirSync(dir, { recursive: true });
    const files = [];
    const ff = (file, args) => {
        const out = path.join(dir, file);
        if (!fs.existsSync(out)) execFileSync("ffmpeg", ["-loglevel", "error", "-y", ...args, out]);
        return out;
    };
    for (let i = 0; i < 20; i++) {
        files.push({ kind: "image", mime: "image/jpeg", width: 1600, height: 900, file: ff(`image-${i}.jpg`, ["-f", "lavfi", "-i", `mandelbrot=s=1600x900:start_scale=${(2 / (1 + i * 0.7)).toFixed(3)}`, "-frames:v", "1", "-q:v", "3"]) });
    }
    for (let i = 0; i < 4; i++) {
        files.push({ kind: "video", mime: "video/webm", width: 640, height: 360, durationMs: 4000, file: ff(`video-${i}.webm`, ["-f", "lavfi", "-i", `testsrc2=s=640x360:r=24:d=4,hue=h=${i * 80}`, "-c:v", "libvpx", "-b:v", "600k"]) });
    }
    return files;
}

async function uploadFixtures(side, cookie) {
    const { base, api } = SIDES[side];
    const out = [];
    for (const item of fixtures()) {
        const form = new FormData();
        form.append("file", new Blob([fs.readFileSync(item.file)], { type: item.mime }), path.basename(item.file));
        form.append("kind", item.kind);
        form.append("width", String(item.width));
        form.append("height", String(item.height));
        if (item.durationMs) form.append("durationMs", String(item.durationMs));
        let { res, body } = await json(`${base}${api}/resources`, { method: "POST", headers: { cookie }, body: form });
        while (res.status === 429) {
            await new Promise((done) => setTimeout(done, 5000)); // 上传每分钟 30 次的频控，等一等再传
            ({ res, body } = await json(`${base}${api}/resources`, { method: "POST", headers: { cookie }, body: form }));
        }
        if (!res.ok) throw new Error(`${side} 上传素材失败：${body?.msg}`);
        const id = body.data.resource.id;
        const bytes = fs.statSync(item.file).size;
        // 画布只接受已进素材库的媒体：每个文件建一条素材，节点引用它
        const assetId = `perf-asset-${id}`;
        const url = `${api}/resources/${id}/file`;
        const at = "2026-01-01T00:00:00.000Z";
        const data = { storageKey: `resource:${id}`, width: item.width, height: item.height, bytes, mimeType: item.mime, ...(item.kind === "image" ? { dataUrl: "" } : { url, durationMs: item.durationMs }) };
        const asset = { id: assetId, kind: item.kind, title: path.basename(item.file), coverUrl: item.kind === "image" ? url : "", tags: [], category: "other", status: "confirmed", source: "Canvas", metadata: { resourceKey: `resource:${id}` }, createdAt: at, updatedAt: at, data };
        const saved = await json(`${base}${api}/assets/${assetId}`, { ...post({ asset }, { cookie }), method: "PUT" });
        if (!saved.res.ok) throw new Error(`${side} 保存素材失败：${saved.body?.msg}`);
        out.push({ ...item, id, assetId, bytes });
    }
    return out;
}

const SENTENCES = ["雨夜古宅，第三声钟响。", "她推开门，风把烛火压成一条线。", "镜头缓慢推近，露出桌上的旧照片。", "远处传来汽笛，码头的灯一盏盏灭掉。", "他没有回头，只把伞递给了身后的人。"];

/** 按固定规则生成画布：每 10 个节点一组（1 背板 + 4 图片 + 3 文本 + 2 视频），组内 7 条连线，组间 1 条。 */
function buildCanvas(count, resources, urlOf) {
    const images = resources.filter((r) => r.kind === "image");
    const videos = resources.filter((r) => r.kind === "video");
    const groups = Math.round(count / 10);
    const cols = Math.ceil(Math.sqrt(groups));
    const at = "2026-01-01T00:00:00.000Z";
    const nodes = [];
    const connections = [];
    const link = (from, to) => connections.push({ id: `c-${from}-${to}`, fromNodeId: from, toNodeId: to });
    for (let g = 0; g < groups; g++) {
        const x = (g % cols) * 2500;
        const y = Math.floor(g / cols) * 1750;
        const frame = `g${g}-frame`;
        const node = (id, type, title, dx, dy, width, height, metadata) => nodes.push({ id, type, title, position: { x: x + dx, y: y + dy }, width, height, ...(type === "frame" ? {} : { parentId: frame }), createdAt: at, updatedAt: at, metadata });
        node(frame, "frame", `场景 ${g + 1}`, 0, 0, 2300, 1550, { frame: { collapsed: false, expandedWidth: 2300, expandedHeight: 1550 } });
        for (let i = 0; i < 3; i++) {
            const content = Array.from({ length: 6 }, (_, k) => SENTENCES[(g + i + k) % SENTENCES.length]).join("");
            node(`g${g}-t${i}`, "text", `文本 ${g + 1}-${i + 1}`, 60, 80 + i * 480, 340, 240, { content, status: "success", fontSize: 14 });
        }
        const media = (r) => ({ content: urlOf(r.id), storageKey: `resource:${r.id}`, assetId: r.assetId, status: "success", mimeType: r.mime, bytes: r.bytes, naturalWidth: r.width, naturalHeight: r.height });
        for (let i = 0; i < 4; i++) {
            const r = images[(g * 4 + i) % images.length];
            node(`g${g}-i${i}`, "image", `图片 ${g + 1}-${i + 1}`, 480 + (i % 2) * 620, 80 + Math.floor(i / 2) * 480, 560, 315, { ...media(r), prompt: SENTENCES[(g + i) % SENTENCES.length], generationMode: "image" });
        }
        for (let i = 0; i < 2; i++) {
            const r = videos[(g + i) % videos.length];
            node(`g${g}-v${i}`, "video", `视频 ${g + 1}-${i + 1}`, 480 + i * 620, 1060, 560, 315, { ...media(r), durationMs: r.durationMs, prompt: SENTENCES[(g + i + 2) % SENTENCES.length], generationMode: "video" });
        }
        link(`g${g}-t0`, `g${g}-i0`);
        link(`g${g}-t0`, `g${g}-i1`);
        link(`g${g}-t1`, `g${g}-i2`);
        link(`g${g}-t1`, `g${g}-i3`);
        link(`g${g}-t2`, `g${g}-v0`);
        link(`g${g}-i2`, `g${g}-v0`);
        link(`g${g}-i3`, `g${g}-v1`);
        if (g) link(`g${g - 1}-i1`, `g${g}-i0`);
    }
    return { nodes, connections };
}

/** 新建一张画布并写入数据（服务端每笔最多 500 个操作）。 */
async function seedCanvas(side, cookie, count, resources) {
    const { base, api } = SIDES[side];
    const id = `perf-${count}-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    const { nodes, connections } = buildCanvas(count, resources, (rid) => `${api}/resources/${rid}/file`);
    const operations = [
        { type: "create_canvas", id, patch: { title: `性能 ${count}` } },
        ...nodes.map((node) => ({ type: "create_node", node })),
        ...connections.map((connection) => ({ type: "create_connection", connection })),
    ];
    let revision;
    for (let at = 0; at < operations.length; at += 500) {
        const { res, body } = await json(`${base}${api}/canvas-projects/${id}/operations`, { ...post({ mutationId: `${id}-${at}`, baseRevision: revision, operations: operations.slice(at, at + 500) }, { cookie }), method: "PATCH" });
        if (!res.ok) throw new Error(`${side} 写入画布失败：${body?.msg}`);
        revision = body.data.project.revision;
    }
    return { id, nodes: nodes.length, connections: connections.length };
}

/** 登录并备好素材（每边只上传一次，记在 PERF_HOME/resources-<side>.json）。 */
async function prepare(side) {
    const auth = await login(side);
    const cookie = auth.cookies.map((c) => `${c.name}=${c.value}`).join("; ");
    const cache = path.join(HOME, `resources-${side}.json`);
    let resources = fs.existsSync(cache) ? JSON.parse(fs.readFileSync(cache, "utf8")) : null;
    if (!resources) {
        resources = await uploadFixtures(side, cookie);
        fs.writeFileSync(cache, JSON.stringify(resources));
    }
    return { ...auth, cookie, resources };
}

const BROWSER = { headless: true, args: ["--js-flags=--expose-gc", "--enable-precise-memory-info", "--disable-background-timer-throttling", "--disable-renderer-backgrounding"] };

/** 新的浏览器上下文（没有任何缓存），两边参数完全一致。 */
async function openContext(browser, side, auth) {
    const { base } = SIDES[side];
    const context = await browser.newContext({ baseURL: base, viewport: { width: 1440, height: 900 }, locale: "zh-CN", deviceScaleFactor: 1 });
    await context.addCookies(auth.cookies.map((c) => ({ ...c, url: base })));
    return context;
}

const median = (values) => {
    const s = values.filter((v) => typeof v === "number" && Number.isFinite(v)).sort((a, b) => a - b);
    if (!s.length) return null;
    return s.length % 2 ? s[(s.length - 1) / 2] : (s[s.length / 2 - 1] + s[s.length / 2]) / 2;
};

module.exports = { HOME, SIDES, BROWSER, prepare, seedCanvas, openContext, median, json };
