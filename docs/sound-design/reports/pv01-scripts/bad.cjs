// 素材读不了、读不动、改窗口大小、切工程：画面不能黑，要说清楚是哪个素材、为什么、怎么办；后台任务和文件句柄要放掉。
// 用法 node bad.cjs <工作目录> <引擎端口> <素材目录> <截图目录>
const { chromium } = require('playwright'); const fs = require('fs'); const { execFileSync } = require('child_process');
const [, , W, PORT, MEDIA, OUT] = process.argv, US = 1e6;
(async () => {
  fs.mkdirSync(OUT, { recursive: true }); fs.mkdirSync(W + '/bad', { recursive: true });
  const token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token, pid = +fs.readFileSync(W + '/pid', 'utf8'), H = { 'X-Cut-Token': token, 'Content-Type': 'application/json' };
  const api = async (m, p, d) => { const r = await fetch(`http://127.0.0.1:${PORT}${p}`, { method: m, headers: H, body: d && JSON.stringify(d) }); const j = await r.json(); if (!r.ok) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; };
  let n = 0, bad = 0; const ok = (name, v, note = '') => { n++; if (!v) bad++; console.log(v ? '  ✓' : '  ✗', name, note); };
  await api('PUT', '/api/cut/settings', { ...(await api('GET', '/api/cut/info')).settings, previewFiles: '', splashOff: true }); await api('POST', '/api/cut/storage/clear-cache', {});
  const make = async (name, files) => {
    const paths = files.map(([f, as]) => { const to = `${W}/bad/${as}`; fs.copyFileSync(`${MEDIA}/${f}`, to); return fs.realpathSync(to); }), made = await api('POST', '/api/cut/projects', { name, ratio: '16:9' }), id = (made.project || made).id, U = '/api/cut/projects/' + id;
    await api('POST', U + '/media', { paths }); let p = (await api('GET', U)).project; const main = p.tracks.find((t) => t.main).id;
    await api('POST', U + '/ops', { label: '准备', ops: files.map(([, as], i) => ({ type: 'add_clip', args: { mediaId: p.media.find((m) => m.path.endsWith(as)).id, trackId: main, startUs: i * 3 * US, inUs: 2 * US, durationUs: 3 * US } })) }); return { id, U };
  };
  const one = await make('读不了', [['高清01.mp4', '开头.mp4'], ['超清265.mp4', '手机拍的.mp4'], ['高清02.mp4', '会消失的.mp4']]), two = await make('另一个', [['高清03.mp4', '别的.mp4']]);
  await api('POST', one.U + '/open', {}); const b = await chromium.launch(), ctx = await b.newContext({ viewport: { width: 1600, height: 1000 } }), c = await ctx.newPage(); const errs = []; c.on('pageerror', (e) => errs.push(e.message));
  await c.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); const mk = document.createElement.bind(document); window.__els = []; document.createElement = (k, o) => { const e = mk(k, o); if (k === 'video' || k === 'audio') window.__els.push(e); return e; };
    const k = mk('canvas'); k.width = 32; k.height = 18; const g = k.getContext('2d', { willReadFrequently: true }); window.__dark = 0; window.__seen = false; const tick = () => { requestAnimationFrame(tick); const cv = document.querySelector('.stagebox canvas'); if (!cv) return; g.drawImage(cv, 0, 0, 32, 18); const d = g.getImageData(0, 0, 32, 18).data; let s = 0; for (let i = 0; i < d.length; i += 4) s += d[i] + d[i + 1] + d[i + 2]; if (s / 576 / 3 > 20) window.__seen = true; else if (window.__seen) window.__dark++; }; requestAnimationFrame(tick); });
  await c.goto(`http://127.0.0.1:${PORT}/?token=${token}`); await c.locator('.tl-zoom').waitFor(); await c.waitForTimeout(1500);
  const say = () => c.locator('.pv-say').innerText({ timeout: 300 }).catch(() => ''), dark = () => c.evaluate(() => { const v = window.__dark; window.__dark = 0; return v; }), cv = c.locator('.tl-scroll canvas');
  const go = async (s) => { const r = await cv.boundingBox(), px = Math.exp(+(await c.locator('.tl-zoom input').inputValue())); await c.mouse.click(r.x + 8 + s * px, r.y + 8); }, until = async (f, sec) => { for (let i = 0; i < sec * 5; i++) { const v = await f(); if (v) return v; await c.waitForTimeout(200); } };
  await go(4); const said = await until(async () => { const t = await say(); return /H\.265/.test(t) && t; }, 12); ok('放不了的写明是哪个素材、什么格式、在做什么', /「手机拍的(\.mp4)?」是 H\.265 格式，这台电脑不能直接播，正在准备预览/.test(said || ''), said); await c.waitForTimeout(1500); await c.screenshot({ path: OUT + '/1600-H265.png' }); ok('这时画面不黑', !(await dark()));
  ok('播放条上有准备进度', /正在准备预览 \d+%/.test(await c.locator('.pv-work').innerText().catch(() => '')));
  if (await say()) { await go(3.3); await c.locator('.playbtn').click(); await c.waitForTimeout(1500); ok('画面还在垫着时，自带的声音照常放', await c.evaluate(() => window.__els.some((e) => e.tagName === 'AUDIO' && !e.paused && !e.muted && e.currentTime > 2.5))); await c.locator('.playbtn').click(); }
  await until(async () => !(await say()), 150); ok('预览做好后自动接上，提示消失', !(await say())); await c.screenshot({ path: OUT + '/1600-H265-好了.png' });
  fs.renameSync(W + '/bad/会消失的.mp4', W + '/bad/挪走.mp4'); await c.reload(); await c.locator('.tl-zoom').waitFor(); await c.waitForTimeout(2500); await dark(); await go(1); await c.waitForTimeout(800); await go(7);
  const lost = await until(async () => { const t = await say(); return /找不到/.test(t) && t; }, 12); ok('文件不见了写明', /找不到「会消失的(\.mp4)?」/.test(lost || ''), lost || (await say())); await c.waitForTimeout(500); await c.screenshot({ path: OUT + '/1600-找不到.png' }); ok('留着上一帧，不黑', !(await dark()));
  await go(5); await c.waitForTimeout(500); await c.locator('.playbtn').click(); await c.waitForTimeout(2500); ok('播到坏素材也不停、不黑', (await c.locator('.playbtn[aria-label="暂停"]').count()) === 1 && !(await dark())); await c.locator('.playbtn').click();
  fs.renameSync(W + '/bad/挪走.mp4', W + '/bad/会消失的.mp4'); await go(7); const back = await until(async () => !(await say()), 20); ok('文件放回来自动继续', back);
  await go(1); await c.waitForTimeout(800); await c.locator('.playbtn').click(); await dark(); for (const [w, h] of [[1280, 720], [1500, 900], [1100, 700], [1600, 1000]]) { await c.setViewportSize({ width: w, height: h }); await c.waitForTimeout(350); } ok('边播边改窗口大小，没有黑一下', !(await dark())); await c.locator('.playbtn').click();
  // 切工程、关窗口：后台任务、文件句柄
  const fds = () => fs.readdirSync(`/proc/${pid}/fd`).map((f) => { try { return fs.readlinkSync(`/proc/${pid}/fd/${f}`); } catch { return ''; } }).filter((x) => x.includes('/bad/')), ff = () => execFileSync('ps', ['-eo', 'args']).toString().split('\n').filter((l) => /ffmpeg/.test(l) && l.includes(one.id + '/cache/play/')).length; // 只数预览文件的，引擎自己的镜头分析不算
  await api('POST', '/api/cut/storage/clear-cache', {}); await c.reload(); await c.locator('.tl-zoom').waitFor(); const busy = await until(() => ff() > 0, 8); await api('POST', two.U + '/open', {}); await c.reload(); await c.locator('.tl-zoom').waitFor(); await c.waitForTimeout(2500);
  ok('切走后不再做上一份的预览文件', busy && ff() === 0, `在做 ${ff()} 个`); ok('切走后不再占着上一份的素材', !fds().some((x) => !x.includes('别的')), fds().join('，'));
  ok('页面里只留着这一份要用的播放器', (await c.evaluate(() => window.__els.filter((e) => e.getAttribute('src')).length)) <= 2); await c.close(); await new Promise((r) => setTimeout(r, 1500)); ok('关掉窗口后不占任何素材', fds().length === 0, fds().join('，'));
  ok('没有报错', !errs.length, errs.join('；')); console.log(`${n - bad}/${n} 通过`); process.exit(bad ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
