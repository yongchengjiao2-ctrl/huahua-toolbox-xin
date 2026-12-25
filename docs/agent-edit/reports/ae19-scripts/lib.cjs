// AE-19 走查公用：起引擎、造素材、打开草稿、真实鼠标键盘。VW、VH 换窗口，ONLY 只跑几组
const { chromium } = require('playwright'), { spawn, execFileSync } = require('child_process'), fs = require('fs'), os = require('os'), path = require('path');
const US = 1e6, VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), only = process.env.ONLY?.split(',');
const ff = (...a) => execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', ...a]);
function media(M) {
  fs.mkdirSync(M, { recursive: true }); if (fs.existsSync(M + '/好.txt')) return;
  const v = (n, c, f, d) => ff('-f', 'lavfi', '-i', `testsrc2=s=640x360:r=25:d=${d}`, '-f', 'lavfi', '-i', `sine=${f}:d=${d}`, '-vf', `drawbox=c=${c}@0.55:t=fill`, '-shortest', '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', `${M}/${n}.mp4`);
  v('甲', '0x7a3b2e', 300, 6); v('乙', '0x2e5a7a', 400, 6); v('丙', '0x3f7a2e', 500, 6);
  ff('-f', 'lavfi', '-i', 'color=0xd0b040:s=640x360', '-frames:v', '1', M + '/图.png');
  ff('-f', 'lavfi', '-i', "aevalsrc='0.5*sin(2*PI*220*t)*(0.3+0.7*abs(sin(3*t)))':d=12", M + '/配乐.wav'); ff('-f', 'lavfi', '-i', 'sine=900:d=2', M + '/音效 叮.wav'); fs.writeFileSync(M + '/好.txt', '');
}
module.exports = async (BIN, UI, M, OUT) => {
  fs.mkdirSync(OUT, { recursive: true }); media(M = path.resolve(M));
  const data = fs.mkdtempSync(os.tmpdir() + '/ae19-'), eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']);
  const C = await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }));
  const token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const b = await chromium.launch(), ctx = await b.newContext({ viewport: { width: VW, height: VH }, deviceScaleFactor: +(process.env.DPR || 1) }), c = await ctx.newPage(); c.setDefaultTimeout(4000);
  const errs = [], res = []; c.on('pageerror', (e) => errs.push(e.message));
  await c.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); if (!localStorage.getItem('cut-dock-tab')) localStorage.setItem('cut-dock-collapsed', '1'); });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(C + p, { method: m, headers: { 'X-Cut-Token': token }, data: d }), j = await r.json(); if (!r.ok()) throw Error(p + JSON.stringify(j).slice(0, 300)); return j; };
  const w = { US, VW, VH, C, M, OUT, data, token, c, ctx, api, errs, res, id: '', U: '' };
  w.wait = (n = 180) => c.waitForTimeout(n); w.shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.jpg`, type: 'jpeg', quality: 84 });
  w.step = async (name, f) => { let r; try { r = await f(); } catch (e) { r = e.message.split('\n').slice(0, 2).join(' '); } res.push(r === true); console.log(r === true ? '  ✓' : '  ✗', name, r === true ? '' : String(typeof r === 'string' ? r : JSON.stringify(r)).slice(0, 300)); if (r !== true) await c.screenshot({ path: `${OUT}/err-${res.length}-${VW}.png` }); await c.mouse.up().catch(() => 0); };
  w.part = async (k, f) => { if (only && !only.includes(k)) return; console.log(`【${k}】`); await f(); };
  w.P = async () => (await api('GET', w.U)).project; w.hist = async () => (await api('GET', w.U)).history;
  w.ops = async (l) => (await api('POST', w.U + '/ops', { label: '准备', ops: l.map(([type, args]) => ({ type, args })) }));
  w.make = async (name, files) => { const p = await api('POST', '/api/cut/projects', { name, ratio: '16:9' }); w.id = (p.project || p).id; w.U = '/api/cut/projects/' + w.id; await api('POST', w.U + '/media', { paths: files.map((n) => `${M}/${n}`) }); const q = await w.P(); return (n) => q.media.find((m) => m.name.startsWith(n)).id; };
  w.open = async () => { await api('POST', w.U + '/open', {}); await c.goto(`${C}/?token=${token}`); await w.wait(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await w.wait(900); };
  w.key = async (k, n) => { await c.keyboard.press(k); await w.wait(n); };
  w.cv = c.locator('.tl-scroll canvas'); w.box = () => w.cv.boundingBox();
  w.px = async () => Math.exp(+(await c.locator('.tl-zoom input').inputValue())); w.sl = () => c.locator('.tl-scroll').evaluate((e) => e.scrollLeft);
  w.X = async (s) => (await w.box()).x + 8 + s * (await w.px()) - (await w.sl());
  w.head = async (n) => { await c.locator('.tl-scroll').evaluate((e, y) => { if (y === undefined) return; const top = y + e.scrollTop; if (y < 27 || y > e.clientHeight - 30) e.scrollTop = Math.max(0, top - 60); }, await c.locator(`.tl-head[aria-label="轨道头 ${n}"]`).evaluate((e) => e.offsetTop)); await w.wait(120); const r = await c.locator(`.tl-head[aria-label="轨道头 ${n}"]`).boundingBox(); return r.y + r.height / 2; };
  w.at = async (s) => { const r = await w.box(); await c.mouse.click(await w.X(s), r.y + 6); await w.wait(150); };
  w.time = async () => { const n = (await c.locator('.pbar .tc').innerText()).split('/')[0].match(/\d+/g).map(Number), f = n.pop(); return n.reduce((a, b) => a * 60 + b, 0) + f / 25; };
  w.tab = async (n) => { await c.locator(`[data-cut-entry="left.tab.${n}"]`).count() || await c.locator('[data-lib-group="fx"]').click(); await c.locator(`[data-cut-entry="left.tab.${n}"]`).click(); await w.wait(250); };
  w.card = (n) => c.locator(`[data-card="${n}"]`); w.toast = () => c.locator('.toasts').allInnerTexts().then((t) => t.join('｜')); w.selText = async () => ((await c.locator('.tl-selinfo').allInnerTexts())[0] || '');
  /** 画布上一点的颜色，x、y 是页面坐标 */
  w.color = async (x, y) => { const r = await w.box(); return w.cv.evaluate((e, [x, y]) => { const k = e.width / e.clientWidth; return [...e.getContext('2d').getImageData(Math.round(x * k), Math.round(y * k), 1, 1).data]; }, [x - r.x, y - r.y]); };
  w.done = async () => { await b.close(); eng.kill(); console.log(`${res.filter(Boolean).length}/${res.length} 通过`, errs.length ? '页面报错 ' + errs.join(' | ') : ''); process.exit(res.every(Boolean) && !errs.length ? 0 : 1); };
  return w;
};
