// HC-26：实测网关转发规则。两种用法：
//   node gateway-check.cjs stub <端口>                     起回显服务，扮演 huahua-server
//   node gateway-check.cjs test <名字> <http(s)://域名:端口> <连接地址:端口> [slow]   经网关逐项检查（HTTPS 用 CA=<根证书>）
const http = require("node:http"), https = require("node:https"), fs = require("node:fs"), crypto = require("node:crypto");
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (process.argv[2] === "stub") {
  const s = http.createServer(async (q, r) => {
    const u = new URL(q.url, "http://x");
    if (u.pathname.endsWith("/slow")) { await sleep(130000); r.end("慢接口完成"); return; }
    if (u.pathname.endsWith("/stream")) { r.writeHead(200, { "content-type": "text/event-stream" }); for (let i = 0; i < 4; i++) { r.write(`data: ${i}\n\n`); await sleep(500); } r.end(); return; }
    let n = 0; for await (const c of q) n += c.length;
    r.writeHead(q.headers.range ? 206 : 200, { "content-type": "application/json" });
    r.end(JSON.stringify({ method: q.method, url: q.url, headers: q.headers, bytes: n }));
  });
  s.on("upgrade", (q, sock) => { // 握手后原样回显
    const a = crypto.createHash("sha1").update(q.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
    sock.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${a}\r\nX-Seen-Host: ${q.headers.host}\r\n\r\n`);
    sock.on("data", (d) => sock.write(d)); sock.on("error", () => {});
  });
  s.listen(Number(process.argv[3]), "0.0.0.0");
} else {
  const [, , , name, base, addr, slow] = process.argv; const U = new URL(base), [ip, port] = addr.split(":"), tls = U.protocol === "https:";
  const hostport = U.host, proto = tls ? "https" : "http", mod = tls ? https : http; let bad = 0;
  const ck = (ok, t) => { console.log(`${ok ? "✅" : "❌"} [${name}] ${t}`); if (!ok) bad++; };
  const opt = (method, path, headers) => ({ host: ip, port, method, path, servername: U.hostname, ca: process.env.CA && fs.readFileSync(process.env.CA), headers: { host: hostport, ...headers } });
  const call = (method, path, { headers, body } = {}) => new Promise((ok, no) => {
    const t0 = Date.now(), at = []; const q = mod.request(opt(method, path, headers), (r) => { const b = []; r.on("data", (d) => { b.push(d); at.push(Date.now() - t0); }); r.on("end", () => { const t = Buffer.concat(b).toString(); let j; try { j = JSON.parse(t); } catch {} ok({ s: r.statusCode, h: r.headers, t, j, at }); }); });
    q.on("error", no); if (body) q.write(body); q.end();
  });
  const ws = (path) => new Promise((ok) => {
    const q = mod.request(opt("GET", path, { connection: "Upgrade", upgrade: "websocket", "sec-websocket-version": "13", "sec-websocket-key": crypto.randomBytes(16).toString("base64"), origin: base }));
    q.on("upgrade", (r, sock) => { const m = Buffer.from([0x81, 0x85, 1, 2, 3, 4, 0x69, 0x67, 0x6f, 0x68, 0x6e]); sock.on("data", (d) => { ok({ s: 101, echo: d.equals(m), host: r.headers["x-seen-host"] }); sock.destroy(); }); sock.write(m); });
    q.on("response", (r) => ok({ s: r.statusCode })); q.on("error", (e) => ok({ s: e.message })); q.end();
  });
  (async () => {
    for (const p of ["/yingce-canvas/api/collab/ws", "/api/bridge/v1/connect", "/ws/collab"]) { const r = await ws(p); ck(r.s === 101 && r.echo && (p.startsWith("/ws/") || r.host === hostport), `WebSocket ${p} 握手并双向收发：${JSON.stringify(r)}`); }
    for (const p of ["/yingce-canvas/api/agent/stream", "/api/v1/yingce/official-gateway/v1/stream"]) { const r = await call("GET", p, { headers: { "accept-encoding": "gzip" } }); ck(r.s === 200 && r.at.length >= 3 && r.at[0] < 400 && r.at.at(-1) - r.at[0] > 900, `流式输出 ${p} 逐段到达：${r.at.join("/")} ms`); }
    for (const [m, p] of [["GET", "/yingce-canvas/api/resources/r1/file/a.png"], ["PATCH", "/yingce-canvas-admin/api/admin/settings/features"], ["GET", "/api/public/resources/r1/file/a.png?expires=1&signature=a%2Bb%3D"], ["POST", "/api/bridge/device-authorizations"], ["GET", "/api/v1/yingce/official-gateway/v1/models"]]) {
      const r = await call(m, p, { headers: { authorization: "Bearer t", range: "bytes=0-9", cookie: "huahua_canvas_token=t" } }), h = r.j?.headers || {};
      ck(r.s === 206 && r.j.url === p && r.j.method === m && h.host === hostport && h["x-forwarded-proto"] === proto && h.authorization === "Bearer t" && h.range === "bytes=0-9" && /token=t/.test(h.cookie) && !/public/.test(r.h["cache-control"] || ""),
        `${m} ${p}：地址和签名原样，Host=${h.host}，协议=${h["x-forwarded-proto"]}，断点续传头在，没有公开缓存头（${r.h["cache-control"] || "无"}）`);
    }
    const cb = await call("GET", "/api/ark-portraits/callback/s1?resultCode=10000"); ck(cb.s === 200 && cb.j.url.endsWith("resultCode=10000"), "方舟回跳转发到后端");
    const page = await call("GET", "/yingce-canvas/canvas"); ck(page.s === 200, "画布页面转发到后端");
    const up = await call("POST", "/yingce-canvas/api/resources", { body: Buffer.alloc(120 << 20) }); ck(up.s === 200 && up.j.bytes === 120 << 20, `上传 120 MB：HTTP ${up.s}，后端收到 ${up.j?.bytes >> 20} MB`);
    if (slow) { const rs = await Promise.all(["/yingce-canvas/api/generate/slow", "/api/v1/yingce/official-gateway/v1/slow"].map(async (p) => [p, await call("GET", p)])); for (const [p, r] of rs) ck(r.s === 200, `130 秒的慢接口 ${p}：HTTP ${r.s}`); }
    console.log(`[${name}] ${bad ? "失败 " + bad : "全部通过"}`); process.exit(bad ? 1 : 0);
  })().catch((e) => { console.log(`❌ [${name}]`, e.message); process.exit(1); });
}
