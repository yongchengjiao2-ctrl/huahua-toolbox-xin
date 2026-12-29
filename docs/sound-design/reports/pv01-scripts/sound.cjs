// PV-01 第一部分走查：声音总开关、只听。真实鼠标，每步核对草稿数据和正在播的媒体元素。
// 用法：先 bash ../../../agent-edit/reports/ae10-scripts/up.sh <工作目录> <端口> <cut-engine> <dist>，再 node sound.cjs <工作目录> <端口> <截图目录>
const { chromium } = require('playwright'); const fs = require('fs');
const [, , W, PORT, OUT] = process.argv, US = 1e6, C = 'http://127.0.0.1:' + PORT;
(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token, H = { 'X-Cut-Token': token };
  const b = await chromium.launch(); let bad = 0, n = 0;
  const ok = (name, v, note = '') => { n++; if (!v) bad++; console.log(v ? '  ✓' : '  ✗', name, note); };
  for (const [VW, VH, theme] of [[1600, 1000, 'dark'], [1280, 720, 'light']]) {
    console.log(`【${VW}×${VH} ${theme}】`);
    const ctx = await b.newContext({ viewport: { width: VW, height: VH } }), c = await ctx.newPage(); c.setDefaultTimeout(6000);
    const errs = []; c.on('pageerror', (e) => errs.push(e.message));
    const api = async (m, p, d) => { const r = await ctx.request.fetch(C + p, { method: m, headers: H, data: d }); const j = await r.json(); if (!r.ok()) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
    const made = await api('POST', '/api/cut/projects', { name: '声音开关', ratio: '16:9' }), id = (made.project || made).id, U = '/api/cut/projects/' + id;
    await api('POST', U + '/media', { paths: ['有声.mp4', '音乐.wav'].map((x) => fs.realpathSync(`${W}/media/${x}`)) });
    const P = async () => (await api('GET', U)).project, ops = async (l) => (await api('POST', U + '/ops', { label: '准备', ops: l.map(([type, args]) => ({ type, args })) }));
    let p = await P(); const mid = (k) => p.media.find((m) => m.name.startsWith(k)).id;
    await ops([['add_clip', { mediaId: mid('有声'), startUs: 0, durationUs: 10 * US }], ...(p.tracks.filter((t) => t.kind === 'audio').map((t) => ['delete_track', { trackId: t.id }]))]);
    for (let i = 0; i < 5; i++) { const r = await ops([['add_track', { kind: 'audio' }]]); await ops([['add_clip', { mediaId: mid('音乐'), startUs: 0, inUs: i * 2 * US, durationUs: 10 * US, trackId: r.results[0].trackId }]]); }
    p = await P(); const A = () => P().then((q) => q.tracks.filter((t) => t.kind === 'audio')), a = await A();
    await ops([['set_track', { trackId: a[4].id, muted: true }]]);
    await api('POST', U + '/open', {});
    await c.addInitScript((t) => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); const mk = document.createElement.bind(document); window.__els = []; document.createElement = (k, o) => { const e = mk(k, o); if (k === 'audio' || k === 'video') window.__els.push(e); return e; }; }, theme);
    await c.goto(`${C}/?token=${token}`); await c.waitForTimeout(1200);
    if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click();
    await c.locator('.tl-sound').waitFor(); await c.waitForTimeout(600);
    if (theme === 'light') await c.evaluate(() => document.querySelectorAll('.hh-dark').forEach((e) => e.classList.replace('hh-dark', 'hh-light'))); // 软件固定深色，浅色只核对令牌
    const shot = (k) => c.screenshot({ path: `${OUT}/${VW}-${k}.png` }), wait = (ms = 400) => c.waitForTimeout(ms);
    const loud = () => c.evaluate(() => window.__els.filter((e) => !e.paused && !e.muted && e.volume > 0).length);
    const head = (i) => c.locator('.tl-head.snd').nth(i), ear = (i) => head(i).locator('button.solo');
    const solo = async () => (await A()).map((t) => (t.solo ? 1 : 0)).join('');
    const play = async (f) => { await c.locator('.playbtn').click(); await wait(900); const v = await f(); await c.locator('.playbtn').click(); await wait(100); return v; };
    await shot('1-平时');
    ok('平时：视频和 A1–A4 在响，A5 自己静音', (await play(loud)) === 5);
    await c.locator('.tl-master').click(); await wait(100); ok('总开关写明「声音已关」', (await c.locator('.tl-master').innerText()) === '声音已关');
    const rev = (await P()).rev; ok('关掉后没有一条在响', (await play(loud)) === 0); await shot('2-声音已关'); ok('总开关不写进工程', (await P()).rev === rev);
    await c.locator('.tl-master').click(); ok('再打开，每条的静音不变', (await play(loud)) === 5 && (await A())[4].muted);
    await head(0).hover(); ok('耳机提示写「只听这一条」', /^只听这一条/.test(await ear(0).getAttribute('title')));
    await head(4).hover(); await ear(4).click(); await wait(); let q = await A(); ok('只听自己静音着的 A5：顺手打开喇叭，说明一句，听得见', q[4].solo && !q[4].muted && (await c.evaluate(() => document.body.innerText)).includes('已打开这条轨道的声音') && (await play(loud)) === 1);
    await c.locator('.tl-tools [aria-label="撤销"]').click(); await wait(); q = await A(); ok('一步撤销：只听和喇叭一起还原', !q[4].solo && q[4].muted);
    await head(4).hover(); await ear(4).click(); await wait(300); await head(4).hover(); await ear(4).click(); await wait(); q = await A(); ok('取消只听不自动改回静音', !q[4].solo && !q[4].muted); await ops([['set_track', { trackId: a[4].id, muted: true }]]); await wait();
    await c.locator('.tl-scroll').evaluate((e) => { e.scrollTop = 0; }); await wait(200);
    await head(0).hover(); await ear(0).click(); await wait(); ok('普通点：只听 A1', (await solo()) === '10000'); await shot('3-只听一条');
    ok('只有 A1 在响', (await play(loud)) === 1);
    ok('被压住的写明原因', /正在只听 A1，这条没有声音/.test(await head(1).getAttribute('title')) && (await head(1).locator('.hush-why').innerText()).includes('只听 A1'));
    await head(1).hover(); await ear(1).click(); await wait(); ok('再点 A2：换成只听 A2', (await solo()) === '01000');
    for (const i of [0, 2, 3]) { await head(i).hover(); await ear(i).click({ modifiers: ['Control'] }); await wait(250); } ok('按 Ctrl 点：同时听四条', (await solo()) === '11110'); await c.mouse.move(VW / 2, 200); await shot('4-只听四条');
    ok('总开关旁写「只听 A1–A4」', (await c.locator('.tl-solo').innerText()).includes('只听 A1–A4'));
    await c.locator('.tl-master').click(); await wait(100); await shot('5-关声音又只听'); await c.locator('.tl-master').click();
    await ops([['add_track', { kind: 'audio' }]]); await wait(700); ok('新建的声音轨没声时有提示', (await c.locator('.tl-solo-say').innerText()).includes('A6')); await shot('6-新轨道提示');
    await c.keyboard.press('Control+e'); await wait(500); if (!(await c.locator('.ex-solo').count())) { await c.evaluate(() => window.dispatchEvent(new Event('cut:open-export'))); await wait(500); }
    ok('导出弹窗提醒', (await c.locator('.ex-solo').innerText()).includes('现在只听 A1–A4，其他轨道不会导出声音')); await shot('7-导出提醒');
    await c.locator('.ex-solo button').click(); await wait(); ok('导出弹窗里一键全部打开', (await solo()) === '000000' && !(await c.locator('.ex-solo').count()));
    await c.keyboard.press('Escape'); await wait(300); await c.locator('.tl-tools [aria-label="撤销"]').click(); await wait(); ok('一步撤销', (await solo()) === '111100');
    await c.locator('.tl-solo').click(); await wait(); ok('总开关旁一键全部打开', (await solo()) === '000000' && !(await c.locator('.tl-solo').count()) && !(await c.locator('.tl-solo-say').count()));
    await ops([['set_track', { trackId: a[0].id, solo: true }]]); const r0 = (await P()).rev; await c.reload(); await c.locator('.tl-sound').waitFor(); await wait(1200);
    ok('打开带独奏的旧工程：只提示，不改', /正在只听 A1/.test(await c.locator('.tl-solo-say').innerText()) && (await P()).rev === r0); await shot('8-旧工程提示');
    ok('没有报错', !errs.length, errs.join('；')); await ctx.close();
  }
  await b.close(); console.log(`${n - bad}/${n} 通过`); process.exit(bad ? 1 : 0);
})();
