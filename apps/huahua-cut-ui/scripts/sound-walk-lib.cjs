// 声音设计走查公用：起引擎和假服务、造素材、打开草稿。VW、VH 换窗口，DPR 换清晰度
const { chromium } = require('playwright'), { spawn, execFileSync } = require('child_process'), fs = require('fs'), os = require('os'), path = require('path');
const VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000);
const ff = (...a) => execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', ...a]);
/** 三张画面取自效果图，各配一段底噪；音效库六条，声音各不相同 */
function media(M) {
  if (fs.existsSync(M + '/好.txt')) return;
  fs.mkdirSync(M + '/库', { recursive: true });
  const html = fs.readFileSync(path.join(__dirname, '../../../docs/sound-design/mockup/index.html'), 'utf8'), pics = [...html.matchAll(/data:image\/jpeg;base64,([A-Za-z0-9+/=]+)/g)].map((m) => Buffer.from(m[1], 'base64'));
  [['街口 夜景', 8], ['雨夜 霓虹街', 9.96], ['天亮 大街', 6.04]].forEach(([n, d], i) => {
    fs.writeFileSync(`${M}/${i}.jpg`, pics[i]);
    ff('-loop', '1', '-framerate', '25', '-t', d, '-i', `${M}/${i}.jpg`, '-f', 'lavfi', '-t', d, '-i', `anoisesrc=c=pink:a=0.35:seed=${i + 11},tremolo=f=0.7:d=0.6`, '-vf', 'scale=1280:720', '-shortest', '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', `${M}/${n}.mp4`);
  });
  const g = (n, e, d) => { fs.mkdirSync(path.dirname(`${M}/库/${n}`), { recursive: true }); ff('-f', 'lavfi', '-i', `aevalsrc='${e.replaceAll(',', '\\,')}':d=${d}:s=22050`, `${M}/库/${n}.wav`); }, r = '(random(0)*2-1)';
  g('环境声/雨夜 街道 远处车流', `0.3*${r}*(0.7+0.3*sin(2*t))`, 42); g('特殊音效/重物撞击 低频', `(0.01+0.9*exp(-6*mod(t+0.9,1.15)))*${r}`, 3.2); g('拟音/皮鞋 湿地面 慢走', `0.8*exp(-14*mod(t+0.4,1))*${r}`, 12);
  g('环境声/霓虹灯 电流滋滋', `0.3*${r}*(0.8+0.2*sin(9*t))`, 18); g('音乐/悬疑 弦乐渐强', '(0.15+0.5*t/66)*(sin(691*t)+0.4*sin(1037*t))*(0.7+0.3*sin(3*t))', 66); g('人声/低语 喘息', `0.5*max(0,sin(3.6*t))*${r}`, 6);
  fs.writeFileSync(M + '/好.txt', '');
}
module.exports = async (BIN, UI, M, OUT, MOCK) => {
  fs.mkdirSync(OUT, { recursive: true }); fs.mkdirSync(M, { recursive: true }); media(M = path.resolve(M));
  const data = fs.mkdtempSync(os.tmpdir() + '/snd-'), start = (cmd, args) => { const p = spawn(cmd, args); return new Promise((ok, no) => { p.stderr.on('data', (d) => process.env.V && process.stderr.write(d)); p.on('exit', () => no(Error(cmd + ' 退出了'))); p.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok([m[1], p]); }); }); };
  // 给了 MOCK 就走真接口：起 sound-mock，把登录按工具箱的交接方式放进数据目录
  let mockP, port; const w0 = {}, md = data + '-mock';
  w0.mockStart = async () => { port ||= 20000 + (process.pid % 30000); const p = (mockP = spawn(MOCK, ['-port', port, '-data', md])); for (let i = 0; i < 60; i++) { if (await fetch(`http://127.0.0.1:${port}/mock`).then((r) => r.ok, () => false)) return; await new Promise((ok) => setTimeout(ok, 100)); } throw Error('sound-mock 没起来'); };
  // 引擎和服务端之间隔一层转发：cut(true) 只断网，服务端照常跑
  let off = false; const socks = new Set(), net = require('net'), wire = net.createServer((a) => { if (off) return a.destroy(); const z = net.connect(port, '127.0.0.1'); for (const x of [a, z]) { socks.add(x); x.on('error', () => 0).on('close', () => { socks.delete(x); a.destroy(); z.destroy(); }); } a.pipe(z).pipe(a); });
  w0.cut = (v) => { off = v; if (v) for (const x of socks) x.destroy(); };
  w0.mock = (v) => fetch(`http://127.0.0.1:${port}/mock`, v && { method: 'POST', body: JSON.stringify(v) }).then((r) => r.json());
  w0.login = () => fs.writeFileSync(data + '/toolbox-session.json', JSON.stringify({ mode: 'remote', url: `http://127.0.0.1:${wire.address().port}`, token: 'demo', user: { id: 'demo', username: 'demo' } }), { mode: 0o600 });
  if (MOCK) { await w0.mockStart(); await new Promise((ok) => wire.listen(0, '127.0.0.1', ok)); w0.login(); }
  let [E, eng] = await start(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']), token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  /** 强杀引擎，在同一个端口用同一份数据再开；页面不刷新 */
  w0.engineRestart = async () => { await new Promise((ok) => { eng.once('exit', ok); eng.kill('SIGKILL'); }); [, eng] = await start(BIN, ['--data', data, '--ui', UI, '--addr', new URL(E).host]); };
  const [C, fake] = MOCK ? [E, { kill() { mockP.kill(); } }] : await start(process.execPath, [path.join(__dirname, 'sound-fake.mjs'), E, token]);
  const b = await chromium.launch(), ctx = await b.newContext({ viewport: { width: VW, height: VH }, deviceScaleFactor: +(process.env.DPR || 1) }), c = await ctx.newPage(); c.setDefaultTimeout(5000);
  const errs = [], res = [], calls = []; c.on('pageerror', (e) => errs.push(e.message)); c.on('request', (r) => { const u = new URL(r.url()); if (u.pathname.startsWith('/api/cut/sound/')) calls.push({ m: r.method(), p: u.pathname.slice(14), b: r.postDataJSON?.() }); });
  await c.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(C + p, { method: m, headers: { 'X-Cut-Token': token }, data: d }), j = await r.json(); if (!r.ok()) throw Error(p + JSON.stringify(j).slice(0, 300)); return j; };
  const w = { ...w0, VW, VH, C, M, OUT, data, token, c, ctx, api, errs, calls, id: '', U: '' };
  /** 忘掉上一段的选择；下次打开草稿生效 */ w.forget = () => c.evaluate(() => localStorage.removeItem('cut-sound-picks')).catch(() => 0);
  w.fake = (v = {}) => api('POST', '/__fake', v); w.wait = (n = 200) => c.waitForTimeout(n); w.shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.png` });
  w.step = async (name, f) => { let r; try { r = await f(); } catch (e) { r = e.message.split('\n').slice(0, 3).join(' '); } res.push(r === true); console.log(r === true ? '  ✓' : '  ✗', name, r === true ? '' : String(typeof r === 'string' ? r : JSON.stringify(r)).slice(0, 400)); if (r !== true) await c.screenshot({ path: `${OUT}/err-${res.length}-${VW}.png` }); await c.mouse.up().catch(() => 0); };
  w.P = async () => (await api('GET', w.U)).project; w.hist = async () => (await api('GET', w.U)).history;
  w.ops = (l) => api('POST', w.U + '/ops', { label: '准备', ops: l.map(([type, args]) => ({ type, args })) });
  w.make = async (name = '雨夜 第 3 集', files = ['街口 夜景.mp4', '雨夜 霓虹街.mp4', '天亮 大街.mp4']) => { const p = await api('POST', '/api/cut/projects', { name, ratio: '16:9' }); w.id = (p.project || p).id; w.U = '/api/cut/projects/' + w.id; await api('POST', w.U + '/media', { paths: files.map((n) => `${M}/${n}`) }); const q = await w.P(); await w.ops(files.map((n) => ['add_clip', { mediaId: q.media.find((m) => n.startsWith(m.name.replace(/\.\w+$/, ''))).id }])); };
  w.open = async () => { await api('POST', w.U + '/open', {}); await c.goto(`${C}/?token=${token}`); await c.locator('.tl-scroll canvas').waitFor(); await w.wait(900); };
  w.box = () => c.locator('.tl-scroll canvas').boundingBox(); w.px = async () => Math.exp(+(await c.locator('.tl-zoom input').inputValue()));
  w.X = async (s) => (await w.box()).x + 8 + s * (await w.px()) - (await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft));
  w.head = async (n) => { await c.locator('.tl-scroll').evaluate((e, y) => { if (y < 30 || y > e.clientHeight - 40) e.scrollTop += y - 60; }, await c.locator(`.tl-head[aria-label="轨道头 ${n}"]`).evaluate((e) => e.offsetTop)); await w.wait(120); const r = await c.locator(`.tl-head[aria-label="轨道头 ${n}"]`).boundingBox(); return r.y + r.height / 2; };
  w.clip = async (s, n = '主轨', o) => { await c.mouse.click(await w.X(s), (await w.head(n)) + 8, o); await w.wait(250); };
  w.seek = async (s) => { await c.mouse.click(await w.X(s), (await w.box()).y + 6); await w.wait(150); };
  w.audio = async (t = '声音设计') => { await c.locator('[data-cut-entry="left.tab.music"]').click(); await c.locator('.snd-tabs').getByText(t, { exact: true }).click(); await w.wait(500); };
  w.key = async (k) => { await c.keyboard.press(k); await w.wait(150); }; w.go = () => c.locator('.snd-go').first(); w.total = () => c.locator('[data-total]').innerText(); w.toast = async () => (await c.locator('.toasts').allInnerTexts()).join('｜');
  w.drag = async (x0, y0, x1, y1 = y0, up = true) => { await c.mouse.move(x0, y0); await c.mouse.down(); for (let i = 1; i <= 8; i++) await c.mouse.move(x0 + ((x1 - x0) * i) / 8, y0 + ((y1 - y0) * i) / 8); if (up) await c.mouse.up(); await w.wait(120); };
  w.done = async () => { await b.close(); fake.kill(); eng.kill(); for (const d of [data, md]) fs.rmSync(d, { recursive: true, force: true }); console.log(`${res.filter(Boolean).length}/${res.length} 通过`, errs.length ? '页面报错 ' + errs.join(' | ') : ''); process.exit(res.every(Boolean) && !errs.length ? 0 : 1); };
  return w;
};
