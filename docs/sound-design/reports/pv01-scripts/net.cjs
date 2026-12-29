// 夹在浏览器和引擎之间：数同时有几条素材连接；nas 模式把读原始素材的地址变慢（引擎生成在本机的预览文件不变慢）。
// drop = 平时不慢，第一次读素材后第 18–26 秒断开：正在读的断掉，新的连不上，之后恢复
// 网络盘：全部连接共用每秒 rate 字节，每次打开等 lat 毫秒，平均每 every 毫秒整体卡住 hang 毫秒
const http = require('http');
const NAS = { rate: 10e6, lat: 40, every: 3000, hang: 500 };
module.exports = (engine, mode) => new Promise((done) => {
  const st = { open: 0, openRaw: 0, max: 0, reqs: 0, bytes: 0, log: [] }; let stuck = 0, budget = 0, last = Date.now(), seed = 7;
  const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647, agent = new http.Agent({ keepAlive: true, maxSockets: 64 });
  const nas = mode === 'nas' && NAS; const waiters = [];
  const timer = nas && setInterval(() => { const n = Date.now(); if (n < stuck) { last = n; return; } if (rnd() < 10 / nas.every) stuck = n + nas.hang * (0.4 + rnd() * 1.2); budget = Math.min(nas.rate / 20, budget + ((n - last) / 1000) * nas.rate); last = n; while (budget > 0 && waiters.length) { const w = waiters.shift(); budget -= w.n; w.go(); } }, 10);
  const srvs = [], lanes = {}; const serve = (engine) => http.createServer((q, s) => {
    const raw = /\/media\/[^/]+\/file/.test(q.url), clip = raw || /\/(reversed|play)\/[^?]/.test(q.url);
    if (raw && mode === 'drop') { st.t0 ??= Date.now(); const t = Date.now() - st.t0, live = (st.live ??= new Set()); if (t > 18000 && t < 26000) return void q.socket.destroy(); live.add(q.socket); s.on('close', () => live.delete(q.socket)); st.cut ??= setTimeout(() => { for (const x of live) x.destroy(); }, 18000 - t); }
    const go = () => {
      const u = http.request({ host: '127.0.0.1', port: engine, path: q.url, method: q.method, headers: { ...q.headers, host: '127.0.0.1:' + engine, ...(q.headers.origin && { origin: 'http://127.0.0.1:' + engine }) }, agent }, (r) => {
        if (/\/api\/cut\/info/.test(q.url)) { const b = []; r.on('data', (x) => b.push(x)); return void r.on('end', async () => { let j = JSON.parse(Buffer.concat(b)); if (j.lanes) j.lanes = await Promise.all(j.lanes.map(lane)); s.writeHead(r.statusCode, { 'content-type': 'application/json' }); s.end(JSON.stringify(j)); }); }
        if (q.headers.origin && r.headers['access-control-allow-origin']) r.headers['access-control-allow-origin'] = q.headers.origin; // 引擎只认自己的页面地址；不改回来，素材端口全被浏览器拒掉，退回去和别的请求挤一个端口
        s.writeHead(r.statusCode, r.headers);
        if (!(raw && nas)) { r.on('data', (b) => { if (clip) st.bytes += b.length; }); return void r.pipe(s); }
        r.on('data', (b) => { r.pause(); st.bytes += b.length; waiters.push({ n: b.length, go: () => { if (s.destroyed) return; if (s.write(b)) r.resume(); else s.once('drain', () => r.resume()); } }); }); r.on('end', () => waiters.push({ n: 0, go: () => s.end() }));
      });
      u.on('error', () => s.destroy()); s.on('close', () => u.destroy()); q.pipe(u);
    };
    if (clip) { st.reqs++; st.open++; if (raw) st.openRaw++; st.max = Math.max(st.max, st.open); s.on('close', () => { st.open--; if (raw) st.openRaw--; }); }
    raw && nas ? setTimeout(go, nas.lat * (0.5 + rnd())) : go();
  });
  const listen = (port) => new Promise((ok) => { const x = serve(port); srvs.push(x); x.listen(0, '127.0.0.1', () => ok(x.address().port)); });
  const lane = async (url) => { const n = +new URL(url).port; return 'http://127.0.0.1:' + (lanes[n] ??= await listen(n)); };
  listen(engine).then((port) => done({ port, st, close: () => { clearInterval(timer); for (const x of srvs) { x.closeAllConnections(); x.close(); } } }));
});
