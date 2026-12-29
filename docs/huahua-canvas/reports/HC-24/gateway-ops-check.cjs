// 站长运维经网关：BASE、ADMIN_USER、ADMIN_PASS
const { chromium } = require("playwright"); const BASE = process.env.BASE, A = { username: process.env.ADMIN_USER, password: process.env.ADMIN_PASS };
let bad = 0; const ck = (ok, t) => { console.log((ok ? "✅ " : "❌ ") + t); if (!ok) bad++; };
(async () => {
  const b = await chromium.launch({ args: process.env.HOST_RULES ? [`--host-resolver-rules=${process.env.HOST_RULES}`] : [] });
  const c = await b.newContext({ viewport: { width: 1440, height: 900 }, locale: "zh-CN" }); const p = await c.newPage(); const err = [];
  p.on("response", (r) => { if (r.status() >= 400 && r.url().includes("yingce-canvas")) err.push(`${r.status()} ${r.url()}`); });
  await p.goto(BASE + "/api/v1/health");
  const token = await p.evaluate(async (a) => (await (await fetch("/api/v1/auth/login", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(a) })).json()).token, A);
  await p.evaluate((t) => localStorage.setItem("hh-webmaster-admin-token", t), token);
  await p.goto(BASE + "/admin/"); ck(p.url().includes("/admin/next/"), "/admin/ 打开新版站长后台：" + p.url());
  await p.goto(BASE + "/admin/next/#/canvasData/overview"); await p.reload();
  await p.frameLocator(".hc18-frame iframe").locator(".admin-page-title").waitFor({ timeout: 40000 }); ck(true, "画布运维页能打开");
  const call = (m, u, body) => p.evaluate(async ([m, u, body]) => { const r = await fetch(u, { method: m, headers: { "content-type": "application/json" }, body: body && JSON.stringify(body) }); return { s: r.status, j: await r.json().catch(() => null), cc: r.headers.get("cache-control") }; }, [m, u, body]);
  let r = await call("POST", "/yingce-canvas-admin/api/admin/asset-tags", {}); // 仅看是否被当成跨站
  ck(r.s !== 403, `同源写请求没有被当成跨站（HTTP ${r.s}）`);
  r = await call("GET", "/yingce-canvas-admin/api/admin/announcements"); ck(r.s === 200, `读公告 HTTP ${r.s}`);
  const f = (await call("GET", "/yingce-canvas-admin/api/admin/settings/features")).j?.data; const v = f?.features || f; 
  const s = await call("PATCH", "/yingce-canvas-admin/api/admin/settings/features", v); ck(s.s === 200, `原值保存功能开放设置 HTTP ${s.s} ${s.j?.msg}`);
  const ck2 = (await c.cookies(BASE + "/yingce-canvas-admin/")).find((x) => x.name === "huahua_canvas_ops"); 
  const x = await c.request.fetch((process.env.API || BASE) + "/yingce-canvas-admin/api/admin/settings/features", { method: "PATCH", headers: { origin: "https://evil.example", host: new URL(BASE).host, cookie: `huahua_canvas_ops=${ck2.value}` }, data: v }).catch((e) => ({ status: () => e.message }));
  ck(x.status() === 403, `别的网站发来的写请求被拒绝 HTTP ${x.status()}`);
  console.log("Cookie", { secure: ck2.secure, httpOnly: ck2.httpOnly, sameSite: ck2.sameSite }); ck(!err.filter((e) => !/asset-tags/.test(e)).length, "没有其他 4xx/5xx " + err.join(" "));
  if (process.argv[2]) await p.screenshot({ path: process.argv[2] }); await b.close(); console.log(bad ? `失败 ${bad}` : "全部通过"); process.exit(bad ? 1 : 0);
})().catch((e) => { console.error(e.message); process.exit(1); });
