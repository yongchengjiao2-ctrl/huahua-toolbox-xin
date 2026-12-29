// HC-21 端到端：两个账号同时出视频（另加图片、文本），都成功且各扣各的；伪造操作者头无效；团队任务扣团队积分池。
// 只走 HTTP（等同画布前端的请求）。用法：BASE=http://127.0.0.1:18790 node scripts/huahua-canvas-hc21-billing-e2e.cjs
// 需要：core-engine 以 HUAHUA_ENABLE_POINTS_BILLING=true 启动。站长账号默认 zhanzhang / Admin-pass-2026（没有就创建）。
const BASE = process.env.BASE || "http://127.0.0.1:18790";
// 模拟「本机工具箱登录云端账号」：BASE 是本机进程（HUAHUA_OFFICIAL_API_SERVER 指向 CLOUD），账号、积分都在 CLOUD。
const CLOUD = process.env.CLOUD || "";
const ADMIN = { username: process.env.ADMIN_USER || "zhanzhang", password: process.env.ADMIN_PASS || "Admin-pass-2026", displayName: "站长" };
const ROUNDS = Number(process.env.ROUNDS || 3);
let failed = 0;
const check = (ok, text) => { console.log(`${ok ? "✅" : "❌"} ${text}`); if (!ok) failed++; };
const points = (micros) => micros / 1e6;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function call(method, path, { token, canvasToken, body, headers } = {}) {
    const host = CLOUD && !path.startsWith("/yingce-canvas/") ? CLOUD : BASE;
    const res = await fetch(host + path, {
        method,
        headers: {
            ...(body ? { "Content-Type": "application/json" } : {}),
            ...(token ? { Authorization: `Bearer ${token}` } : {}),
            ...(canvasToken ? { Cookie: `huahua_canvas_token=${canvasToken}` } : {}),
            ...headers,
        },
        body: body ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    let json = {};
    try { json = JSON.parse(text); } catch { json = { raw: text }; }
    return { status: res.status, json };
}
const canvas = async (user, method, path, body, headers) => call(method, "/yingce-canvas/api" + path, { canvasToken: user.token, body, headers });

async function register(username, displayName, adminToken) {
    let { json, status } = await call("POST", "/api/v1/auth/register", { body: { username, password: "Hc21-pass-2026", displayName } });
    if (status === 410) {
        // server 模式的自助注册要邮箱验证，改由站长建号再登录
        await call("POST", "/api/v1/admin/users/create", { token: adminToken, body: { username, password: "Hc21-pass-2026", displayName, role: "member" } });
        ({ json, status } = await call("POST", "/api/v1/auth/login", { body: { username, password: "Hc21-pass-2026" } }));
    }
    if (!json.token) throw new Error(`注册失败 ${status} ${JSON.stringify(json)}`);
    return { name: displayName, username, id: json.user.id, token: json.token };
}
async function wallet(user) {
    const { json } = await canvas(user, "GET", "/wallet?pageSize=100");
    return { available: json.data.account.availableMicrocredits, reserved: json.data.account.reservedMicrocredits, entries: json.data.entries };
}
function taskBody(channelId, kind, model, prompt, extra) {
    const config = { channelId, model, count: "1", ...extra };
    return { type: `canvas_${kind}`, operation: kind === "video" ? "text_to_video" : kind, prompt, model: `${channelId}::${model}`, input: { mode: kind, prompt, config } };
}
async function quote(user, channelId, kind, model, options) {
    const { json } = await canvas(user, "POST", "/model-catalog/quote", { channelId, modelKey: model, intent: { capability: kind, operation: kind, inputs: {}, options } });
    return json.data.quote.amountMicrocredits;
}
async function run(user, body, path = "/tasks", headers) {
    const created = await canvas(user, "POST", path, body, headers);
    if (created.status !== 200) return { status: "rejected", error: `${created.status} ${JSON.stringify(created.json)}` };
    const id = created.json.data.id;
    for (let i = 0; i < 180; i++) {
        const { json } = await canvas(user, "GET", `${path}/${id}`);
        if (["succeeded", "failed", "cancelled"].includes(json.data?.status)) return json.data;
        await sleep(500);
    }
    return { status: "timeout" };
}

(async () => {
    let admin = await call("POST", "/api/v1/auth/login", { body: ADMIN });
    if (!admin.json.token) admin = await call("POST", "/api/v1/auth/admin-setup", { body: ADMIN });
    const adminToken = admin.json.token;
    const mode = await call("POST", "/api/v1/portal/admin/yingce/pricing", { token: adminToken, body: { billingMode: "enforced" } });
    check(mode.status === 200, `站长把计费模式设为强制计费（HTTP ${mode.status}）`);

    const suffix = Date.now().toString(36);
    const a = await register(`hc21a_${suffix}`, "甲", adminToken);
    const b = await register(`hc21b_${suffix}`, "乙", adminToken);
    for (const u of [a, b]) {
        const { status } = await call("POST", "/api/v1/portal/admin/membership/grant", { token: adminToken, body: { userId: u.id, username: u.username, points: 1000, note: "HC-21 联调" } });
        if (status !== 200) console.log(`   （站长发放积分 HTTP ${status}，用注册赠送的余额）`);
    }
    await Promise.all([canvas(a, "GET", "/auth/session"), canvas(b, "GET", "/auth/session")]);
    let channelId = "";
    for (let i = 0; i < 40 && !channelId; i++) {
        const { json } = await canvas(a, "GET", "/model-catalog");
        channelId = json.data?.channels?.find((c) => c.models?.some((m) => m.modelKey === "gpt-image-1"))?.id || "";
        if (!channelId) await sleep(500);
    }
    check(!!channelId, `画布拿到官方渠道 ${channelId}`);

    const short = { size: "16:9", vquality: "720p", videoSeconds: "6" };
    const long = { size: "16:9", vquality: "720p", videoSeconds: "10" };
    const priceA = await quote(a, channelId, "video", "doubao-seedance-2.0", short);
    const priceB = await quote(b, channelId, "video", "doubao-seedance-2.0", long);
    const beforeA = await wallet(a), beforeB = await wallet(b);
    const n = Math.max(1, Math.min(ROUNDS, Math.floor(beforeA.available / priceA), Math.floor(beforeB.available / priceB)));
    console.log(`   甲 6 秒 ${points(priceA)} 积分/条，乙 10 秒 ${points(priceB)} 积分/条，各同时出 ${n} 条；余额 甲 ${points(beforeA.available)}、乙 ${points(beforeB.available)}`);
    const jobs = [];
    for (let i = 0; i < n; i++) {
        // 甲的请求里伪造操作者为乙：必须无效
        jobs.push(run(a, taskBody(channelId, "video", "doubao-seedance-2.0", `甲的海边 ${i}`, short), "/tasks", { "X-Huahua-Acting-User": b.id }).then((r) => ["甲", r]));
        jobs.push(run(b, taskBody(channelId, "video", "doubao-seedance-2.0", `乙的雪山 ${i}`, long)).then((r) => ["乙", r]));
    }
    const results = await Promise.all(jobs);
    for (const who of ["甲", "乙"]) {
        const mine = results.filter(([w]) => w === who).map(([, r]) => r);
        check(mine.every((r) => r.status === "succeeded"), `${who} ${mine.length} 条视频全部成功：${mine.map((r) => r.status + (r.error ? `(${r.error})` : "")).join("、")}`);
    }
    const afterA = await wallet(a), afterB = await wallet(b);
    check(beforeA.available - afterA.available === n * priceA && afterA.reserved === 0, `甲 ${points(beforeA.available)} → ${points(afterA.available)}，扣 ${points(beforeA.available - afterA.available)} = ${n} × ${points(priceA)}`);
    check(beforeB.available - afterB.available === n * priceB && afterB.reserved === 0, `乙 ${points(beforeB.available)} → ${points(afterB.available)}，扣 ${points(beforeB.available - afterB.available)} = ${n} × ${points(priceB)}`);

    const img = { user: a, price: await quote(a, channelId, "image", "gpt-image-1", { size: "1024x1024", count: 1 }) };
    const [ri, rt] = await Promise.all([
        run(a, taskBody(channelId, "image", "gpt-image-1", "甲的小猫", { size: "1024x1024" })),
        run(b, taskBody(channelId, "text", "gpt-4.1", "乙写一句旁白", {})),
    ]);
    const lastA = await wallet(a), lastB = await wallet(b);
    check(ri.status === "succeeded" && afterA.available - lastA.available === img.price, `甲同时出图：${ri.status}，扣 ${points(afterA.available - lastA.available)}（报价 ${points(img.price)}）`);
    check(rt.status === "succeeded" && lastB.available < afterB.available, `乙同时写文本：${rt.status}，扣 ${points(afterB.available - lastB.available)}`);

    // 直接打官方网关：带自己的令牌伪造他人、不带令牌伪造他人
    const gw = "/api/v1/yingce/official-gateway/v1";
    const forged = await call("GET", `${gw}/huahua/wallet`, { token: a.token, headers: { "X-Huahua-Acting-User": b.id } });
    check(forged.json.userId === a.id, `外部请求伪造操作者头：读到的仍是自己的钱包（${forged.status}）`);
    const guess = await call("POST", `${gw}/images/generations`, { token: "hhgw_guess", headers: { "X-Huahua-Acting-User": b.id }, body: { model: "gpt-image-1", prompt: "x" } });
    const untouched = (await wallet(b)).available === lastB.available;
    check(untouched && (process.env.MODE !== "server" || guess.status === 401), `猜网关 Key 并伪造操作者：乙的余额不变（HTTP ${guess.status}）`);

    if (CLOUD) {
        // 冒充：本机只写 hh_uid，不带令牌
        const fake = await fetch(`${BASE}/yingce-canvas/api/wallet?hh_uid=${b.id}`);
        check(fake.status === 401, `只写别人的 hh_uid、不带令牌：HTTP ${fake.status}`);
        // 乙的令牌配甲的 hh_uid：扣乙，不扣甲
        const [a2, b2] = [await wallet(a), await wallet(b)];
        const mix = await fetch(`${BASE}/yingce-canvas/api/tasks?hh_uid=${a.id}`, { method: "POST", headers: { "Content-Type": "application/json", Cookie: `huahua_canvas_token=${b.token}; huahua_canvas_uid=${a.id}` }, body: JSON.stringify(taskBody(channelId, "image", "gpt-image-1", "混用身份", { size: "1024x1024" })) });
        await sleep(6000);
        const [a3, b3] = [await wallet(a), await wallet(b)];
        check(mix.status === 200 && a3.available === a2.available && b3.available < b2.available, `乙的令牌配甲的 hh_uid：甲不变（${points(a3.available)}），扣乙 ${points(b2.available - b3.available)}`);
        console.log(failed ? `失败 ${failed} 项` : "全部通过");
        process.exit(failed ? 1 : 0);
    }

    // 团队任务
    const team = await call("POST", "/api/v1/teams/create", { token: a.token, body: { name: "HC21 小组" } });
    const teamId = team.json.team?.id;
    await call("POST", "/api/v1/teams/members/add", { token: a.token, body: { teamId, memberUsername: b.username } });
    await call("POST", "/api/v1/admin/teams/grant", { token: adminToken, body: { teamId, points: 100, note: "HC-21 联调" } });
    const pool = async () => (await canvas(b, "GET", `/teams/${teamId}/wallet`)).json.data.poolAvailableMicrocredits;
    const base = `/teams/${teamId}/workspace/tasks`;
    const poolBefore = await pool();
    const personalBefore = await wallet(b);
    const body = taskBody(channelId, "text", "gpt-4.1", "给小组写一句口号", {});
    const q = await canvas(b, "POST", `${base}/quote`, body);
    const max = q.json.data?.maxChargeMicrocredits;
    check(q.status === 200 && max > 0, `团队文本报价 ${points(max)} 积分（HTTP ${q.status} ${q.json.msg}）`);
    const rTeam = await run(b, { ...body, maxChargeMicrocredits: max, idempotencyKey: `hc21-${suffix}` }, base);
    const poolAfter = await pool();
    const personalAfter = await wallet(b);
    check(rTeam.status === "succeeded" && poolBefore - poolAfter === max, `乙在团队空间写文本：${rTeam.status} ${rTeam.error || ""}，团队积分池 ${points(poolBefore)} → ${points(poolAfter)}`);
    check(personalAfter.available === personalBefore.available, `乙的个人余额不变（${points(personalAfter.available)}）`);

    console.log(failed ? `失败 ${failed} 项` : "全部通过");
    process.exit(failed ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
