// SD-06 端到端走查公用：正式服务端（serve.py）+ 正式剪辑引擎 + 真界面。引擎和服务端之间隔一层转发，原样记下来往内容，也能断网。
const { chromium } = require('playwright'), { spawn, execFileSync } = require('child_process'), fs = require('fs'), os = require('os'), path = require('path'), net = require('net');
const HERE = __dirname, ROOT = path.resolve(HERE, '../../../..'), UI = ROOT + '/apps/huahua-cut-ui/dist';
const ff = (...a) => execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', ...a]);
/** 名字、目录都带记号，出现在上传内容里就是泄露 */
const SECRET = { dir: '机密目录QX9', files: ['机密素材QX8甲.mp4', '机密素材QX8乙.mp4', '机密素材QX8丙.mp4'], project: '机密剧名QX7' };
exports.SECRET = SECRET;
exports.boot = async (W, port, ctl, OUT, flags = []) => {
  W = path.resolve(W); OUT = path.resolve(OUT); fs.mkdirSync(OUT, { recursive: true });
  const M = `${W}/${SECRET.dir}`; fs.mkdirSync(M, { recursive: true });
  [[8, 'testsrc2', 440], [9.96, 'smptehdbars', 550], [6.04, 'rgbtestsrc', 660]].forEach(([d, v, f], i) => { const p = `${M}/${SECRET.files[i]}`; if (!fs.existsSync(p)) ff('-f', 'lavfi', '-i', `${v}=s=1280x720:r=25:d=${d}`, '-f', 'lavfi', '-i', `sine=f=${f}:r=48000:d=${d}`, '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', p); });
  const py = spawn('python3', ['-B', HERE + '/serve.py', W, port, ctl, ...flags]), S = await new Promise((ok, no) => { let b = ''; py.stdout.on('data', (d) => { b += d; const m = /SERVE (.*)\n/.exec(b); if (m) ok(JSON.parse(m[1])); else if (process.env.V) process.stdout.write(d); }); py.stderr.on('data', (d) => process.stderr.write(d)); py.on('exit', () => no(Error('serve.py 退出了'))); });
  const srv = (op, a = {}) => fetch(`${S.ctl}/${op}`, { method: 'POST', body: JSON.stringify(a) }).then(async (r) => { const v = await r.json(); if (!r.ok) throw Error(op + JSON.stringify(v)); return v; });
  // 转发：up 是发给服务端的，down 是收到的
  const wire = { up: [], down: [], off: false, hold: null, delayUs: 0 }, socks = new Set();
  const relay = net.createServer((a) => { if (wire.off) return a.destroy(); const z = net.connect(port, '127.0.0.1'); for (const x of [a, z]) { socks.add(x); x.on('error', () => 0).on('close', () => { socks.delete(x); a.destroy(); z.destroy(); }); } a.on('data', (d) => { wire.up.push(d); z.write(d); if (wire.cutAfter && wire.cutAfter(d)) { wire.cutAfter = null; setTimeout(() => cut(true), 5); } }); z.on('data', (d) => { wire.down.push(d); a.write(d); }); a.on('end', () => z.end()); z.on('end', () => a.end()); });
  const cut = (v) => { wire.off = v; if (v) for (const x of socks) x.destroy(); };
  await new Promise((ok) => relay.listen(0, '127.0.0.1', ok));
  const data = fs.mkdtempSync(W + '/cut-'), elog = fs.createWriteStream(data + '.log');
  const login = (u) => fs.writeFileSync(data + '/toolbox-session.json', JSON.stringify({ mode: 'remote', url: `http://127.0.0.1:${relay.address().port}`, token: S.users[u].token, user: { id: S.users[u].id, username: u } }), { mode: 0o600 });
  login('alice');
  let E, eng; const startEng = (addr = '127.0.0.1:0') => new Promise((ok, no) => { eng = spawn(W + '/bin/cut-engine', ['--data', data, '--ui', UI, '--addr', addr]); eng.stderr.pipe(elog, { end: false }); eng.stdout.on('data', (d) => { elog.write(d); const m = /READY (\S+)/.exec(d); if (m) { E = m[1]; ok(); } }); eng.once('exit', () => no(Error('引擎退出'))); });
  await startEng(); const token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const killEng = () => new Promise((ok) => { eng.once('exit', ok); eng.kill('SIGKILL'); }), restart = async () => { await killEng(); await startEng(new URL(E).host); };
  const b = await chromium.launch(), VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), ctx = await b.newContext({ viewport: { width: VW, height: VH } });
  await ctx.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); });
  const res = [], errs = [], bodies = [], calls = [];
  const watch = (p) => { p.setDefaultTimeout(6000); p.on('pageerror', (e) => errs.push(e.message)); p.on('response', async (r) => { if (/\/api\//.test(r.url()) && !/\/file|\/events/.test(r.url())) bodies.push(r.url() + '\n' + JSON.stringify(r.headers()) + '\n' + await r.text().catch(() => '')); }); p.on('request', (r) => { const u = new URL(r.url()); if (u.pathname.startsWith('/api/cut/sound/')) calls.push({ m: r.method(), p: u.pathname.slice(14), b: r.postDataJSON?.(), page: p }); }); return p; };
  const api = async (m, p, d, h) => { const r = await fetch(E + p, { method: m, headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json', ...h }, body: d && JSON.stringify(d) }), t = await r.text(); bodies.push(p + '\n' + t); const j = JSON.parse(t); if (!r.ok) throw Object.assign(Error(p + t.slice(0, 300)), { status: r.status, body: j }); return j; };
  const w = { S, srv, wire, cut, login, restart, killEng, startEng, data, token, api, errs, bodies, calls, ctx, OUT, W, M, VW, VH, id: '', U: '', url: () => E };
  /** 一个窗口的操作 */
  w.win = async () => {
    const c = watch(await ctx.newPage()), o = { c }; o.wait = (n = 200) => c.waitForTimeout(n);
    o.open = async () => { await api('POST', w.U + '/open', {}); await c.goto(`${E}/?token=${token}`); await c.locator('.tl-scroll canvas').waitFor(); await o.wait(800); };
    o.box = () => c.locator('.tl-scroll canvas').boundingBox(); o.px = async () => Math.exp(+(await c.locator('.tl-zoom input').inputValue()));
    o.X = async (s) => (await o.box()).x + 8 + s * (await o.px()) - (await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft));
    o.head = async (n) => { const h = c.locator(`.tl-head[aria-label="轨道头 ${n}"]`).first(); await c.locator('.tl-scroll').evaluate((e, y) => { if (y < e.scrollTop + 30 || y > e.scrollTop + e.clientHeight - 60) e.scrollTop = y - 60; }, await h.evaluate((e) => e.offsetTop)); await o.wait(150); const r = await h.boundingBox(); return r.y + r.height / 2; };
    o.clip = async (s, n = '主轨', k) => { await c.mouse.click(await o.X(s), (await o.head(n)) + 8, k); await o.wait(250); };
    o.audio = async (t = '声音设计') => { await c.locator('[data-cut-entry="left.tab.music"]').click(); await c.locator('.snd-tabs').getByText(t, { exact: true }).click(); await o.wait(500); };
    o.go = () => c.locator('.snd-pay .snd-go').first(); o.pay = () => c.locator('.snd-pay').innerText(); o.total = async () => +(await c.locator('[data-total]').innerText());
    o.bal = async () => +/余额 ([\d.]+)/.exec(await o.pay())[1]; o.done = (t = 45000) => c.locator('.snd-res').waitFor({ timeout: t }); o.lines = async () => (await c.locator('.snd-lines').innerText()).replace(/\s+/g, ' ');
    o.priced = async () => { await c.waitForFunction(() => /\d/.test(document.querySelector('[data-total]')?.innerText || ''), null, { timeout: 9000 }); await o.wait(800); };
    o.pick = async (...ks) => { for (const k of ['fx', 'foley', 'music', 'voice', 'ambience']) { const e = c.locator(`[data-kind=${k}]`); if (((await e.getAttribute('aria-pressed')) === 'true') !== ks.includes(k)) await e.click(); } await o.wait(100); };
    o.shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.png` }); o.key = async (k) => { await c.keyboard.press(k); await o.wait(250); };
    return o;
  };
  w.P = async () => (await api('GET', w.U)).project; w.ops = (l) => api('POST', w.U + '/ops', { label: '准备', ops: l.map(([type, args]) => ({ type, args })) });
  w.make = async (name = SECRET.project, ratio = '16:9') => { const p = await api('POST', '/api/cut/projects', { name, ratio }); w.id = (p.project || p).id; w.U = '/api/cut/projects/' + w.id; await api('POST', w.U + '/media', { paths: SECRET.files.map((n) => `${M}/${n}`) }); const q = await w.P(); await w.ops(SECRET.files.map((n) => ['add_clip', { mediaId: q.media.find((m) => m.name.startsWith(n.slice(0, -4))).id }])); };
  w.begin = async (o, name, tab = '声音设计', at = 12) => { await w.make(name); await o.open(); await o.audio(tab); await o.clip(at); await o.priced(); };
  w.kinds = async () => (await w.P()).tracks.filter((t) => t.soundKind && t.clips.length).map((t) => t.soundKind + (t.muted ? '-' : '+')).join();
  w.jobs = async () => (await api('GET', '/api/cut/sound/jobs?projectId=' + w.id)).items;
  w.step = async (name, f, page) => { let r; try { r = await f(); } catch (e) { r = String(e.message).split('\n').slice(0, 3).join(' '); } res.push(r === true); console.log(r === true ? '  ✓' : '  ✗', name, r === true ? '' : String(typeof r === 'string' ? r : JSON.stringify(r)).slice(0, 700)); if (r !== true) for (const [i, p] of ctx.pages().entries()) await p.screenshot({ path: `${OUT}/err-${res.length}-${i}.png` }).catch(() => 0); return r === true; };
  w.done = async () => { await b.close(); eng.removeAllListeners('exit'); eng.kill(); py.stdin.end(); relay.close(); console.log(`${res.filter(Boolean).length}/${res.length} 通过`, errs.length ? '页面报错 ' + errs.join(' | ') : ''); process.exit(res.every(Boolean) && !errs.length ? 0 : 1); };
  w.browser = b; return w;
};
exports.near = (a, b, t = 0.011) => Math.abs(a - b) <= t;
exports.grep = (roots, words) => { const hit = []; const walk = (p) => { const st = fs.lstatSync(p); if (st.isDirectory()) return fs.readdirSync(p).forEach((n) => walk(p + '/' + n)); if (!st.isFile()) return; const b = fs.readFileSync(p); for (const x of words) if (b.includes(Buffer.from(x))) hit.push([p, x]); }; roots.filter(fs.existsSync).forEach(walk); return hit; };
exports.words = (S) => [...Object.values(S.fake), 'sd06-master-key', 'volces.com', 'tos://', 'seed-audio', 'costYuan', 'needsReview', 'accessKey', 'YuanPerMin'];
