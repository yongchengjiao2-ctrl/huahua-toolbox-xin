// 声音设计真流程走查：真的剪辑引擎 + sound-mock（正式的服务端代码，供应商和登录是模拟的）。
// 用法 VW=1600 VH=1000 ONLY=设计 node sound-real.cjs <cut-engine> <界面 dist> <素材目录> <截图目录> <sound-mock>
const L = require('./sound-walk-lib.cjs'), only = process.env.ONLY?.split(',');
(async () => {
  const w = await L(...process.argv.slice(2, 6), process.argv[6]), { c, step, wait, mock } = w, part = async (k, f) => {
    if (only && !only.includes(k)) return; console.log(`【${k}】`);
    // 每段都从同一个样子开始，不受上一段影响：选择、登录、网络、模拟服务、余额
    w.cut(false); await w.forget(); w.login(); await mock({ generateMs: 1500, splitMs: 1500, generate: 'ok', split: 'ok', silent: [] }); await mock({ user: 'demo', balanceMicros: 1280e6 });
    await f();
  };
  const go = () => c.locator('.snd-pay .snd-go').first(), pay = () => c.locator('.snd-pay').innerText(), res = (t = 40000) => c.locator('.snd-res').waitFor({ timeout: t }), kinds = async () => (await w.P()).tracks.filter((t) => t.soundKind && t.clips.length).map((t) => t.soundKind + (t.muted ? '-' : '+')).join();
  const begin = async (name, tab, at = 12) => { await w.make(name); await w.open(); await w.audio(tab); await w.clip(at); await c.waitForFunction(() => /\d/.test(document.querySelector('[data-total]')?.innerText || ''), null, { timeout: 9000 }); await wait(700); };
  const point = () => c.locator('[data-total]').innerText().then(Number), spent = async () => (await mock()), bal = async () => +(/余额 ([\d.]+)/.exec(await pay())?.[1]);

  await part('设计', async () => {
    await begin('真设计', '声音设计');
    let price, before, rev; const kindsAll = 'full+,fx-,foley-,music-,voice-,ambience-';
    await step('登录和单价来自服务端，报价和本地估价一致', async () => { price = await point(); before = await bal(); const quote = await c.locator('.snd-sum').innerText(); await w.shot('真-报价'); return (price > 0 && before === 1280 && /6 条轨道/.test(quote)) || quote; });
    await step('不带界面口令下单被拒绝，不扣积分', async () => { const r = await w.ctx.request.post(w.C + '/api/cut/sound/jobs', { headers: { 'X-Cut-Token': w.token }, data: { projectId: w.id } }), j = await r.json(); return (r.status() === 403 && j.code === 'ui_only') || [r.status(), j]; });
    await step('口令旧了（引擎重启过）：自动换新的再下单', async () => { rev = (await w.P()).rev; let n = 0; await c.route('**/api/cut/sound/jobs', async (r) => { if (r.request().method() === 'POST' && !n++) return r.fulfill({ status: 403, json: { code: 'ui_only', error: '请在花花剪辑里点生成' } }); return r.continue(); }); await go().click(); await c.locator('.snd-steps').waitFor({ timeout: 9000 }); await c.unroute('**/api/cut/sound/jobs'); return n === 2 || n; });
    await step('生成中：五步、占位六条，工程没动', async () => { await c.locator('.snd-wait').first().waitFor(); const n = await c.locator('.snd-wait').count(), t = await c.locator('.snd-steps').innerText(); await w.shot('真-生成中'); return (n === 6 && /智能混音/.test(t) && (await w.P()).tracks.every((t) => !t.soundKind)) || [n, t]; });
    await step('写入：完整音轨出声，五条分轨静音，扣的就是报的', async () => { await res(); await wait(900); const t = await pay(), k = await kinds(); await w.shot('真-完成'); return (k === kindsAll && t.includes(`实际扣费 ${price.toFixed(2)} 积分`) && Math.abs(before - price - await bal()) < 0.011) || [k, t]; });
    await step('同时打开分轨：时间线和面板都提示', async () => { await c.getByRole('button', { name: '打开拟音' }).click(); await wait(500); const a = await c.locator('.snd-tip').innerText(); await c.locator('[data-cut-entry="left.tab.media"]').click(); await c.locator('.tl-echo').waitFor(); const b = await c.locator('.tl-echo').innerText(); await c.locator('.tl-echo .btn').click(); await wait(600); await c.locator('[data-cut-entry="left.tab.music"]').click(); return (/叠/.test(a) && b.length > 8 && await kinds() === kindsAll) || [a, b, await kinds()]; });
    await step('改类别、改回来', async () => { await c.locator('[data-sound-row=foley] .nm').click(); await c.getByRole('menuitemradio', { name: '环境声' }).click(); await wait(800); const a = await kinds(); await c.locator('[data-sound-row=ambience] .nm').first().click(); const n = await c.locator('[data-sound-row]').count(); await c.keyboard.press('Escape'); await w.key('Control+z'); await wait(800); return (a.split('ambience').length === 3 && n === 6 && await kinds() === kindsAll) || [a, n, await kinds()]; });
    await step('再生成一版，切回第 1 版', async () => { const n = (await w.P()).tracks.length; await c.getByText('再生成一版').click(); await wait(900); await go().click(); await c.locator('.snd-steps').waitFor({ timeout: 9000 }); await c.getByRole('radio', { name: '第 2 版' }).waitFor({ timeout: 40000 }); await wait(600); const two = (await w.P()).soundDesigns; await c.getByRole('radio', { name: '第 1 版' }).click(); await wait(1200); const p = await w.P(); await w.shot('真-第1版'); return (two.length === 1 && two[0].current === 2 && p.soundDesigns[0].current === 1 && p.tracks.length === n) || [two.length, two[0].current, p.soundDesigns[0].current]; });
    await step('撤销写入：一步还原', async () => { await begin('真撤销', '声音设计', 3); await go().click(); await res(); await wait(700); await c.getByText('撤销写入').click(); await wait(900); return ((await kinds()) === '' && (await c.locator('.snd-rng').count()) === 1) || kinds(); });
  });
  await part('一类', async () => {
    await begin('真一类', '声音设计'); await c.locator('.snd-k.all').click(); await c.locator('[data-kind=music]').click(); await wait(1200);
    await step('只选音乐：没有拆分一步，一条轨道，直接出声', async () => { const p = await point(); await go().click(); await c.locator('.snd-steps').waitFor({ timeout: 9000 }); const t = await c.locator('.snd-steps').innerText(); await res(); await wait(700); await c.locator('.snd-k.all').count(); return (!/拆分/.test(t) && await kinds() === 'music+' && (await pay()).includes(p.toFixed(2))) || [t, await kinds(), await pay()]; });
  });
  await part('静音类', async () => {
    await mock({ silent: ['voice'] }); await begin('真静音', '声音设计');
    await step('人声全静音：写「没有人声，未收费」，不建轨道，少收这一类', async () => { const p = await point(), line = +/人声 ([\d.]+)/.exec(await c.locator('.snd-lines').innerText())[1]; await go().click(); await res(); await wait(900); const note = await c.locator('[data-empty]').innerText(), k = await kinds(), got = +/实际扣费 ([\d.]+)/.exec(await pay())[1]; await w.shot('真-没有人声'); return (note === '没有人声，未收费' && !k.includes('voice') && Math.abs(got - (p - line)) < 0.011) || [note, k, got, p, line]; });
    await mock({ silent: [] });
  });
  await part('拆分', async () => {
    await begin('真拆分', '拆分声音');
    await step('原声拆三条：按类列明细，全部默认静音，原声不动', async () => { const l = await c.locator('.snd-lines').innerText(), p = await point(); await go().click(); await res(); await wait(900); const k = await kinds(); await w.shot('真-拆完'); return (/音乐.*人声.*环境声/s.test(l) && k === 'music-,voice-,ambience-' && (await pay()).includes(p.toFixed(2))) || [l, k, await pay()]; });
    await step('分轨没拆成：只收基础价', async () => { await mock({ split: 'reject' }); await begin('真没拆成', '声音设计'); const base = /基础 ([\d.]+)/.exec(await c.locator('.snd-lines').innerText())[1]; await go().click(); await res(60000); await wait(800); await mock({ split: 'ok' }); return ((await pay()).includes(`实际扣费 ${base}`) && /只收了基础价/.test(await c.locator('.snd-body').innerText()) && await kinds() === 'full+') || [await pay(), await kinds()]; });
  });
  await part('异常', async () => {
    await begin('真余额', '声音设计');
    await step('余额不足：去充值；充好回到窗口自动刷新', async () => { await mock({ user: 'demo', balanceMicros: 3e6 }); await w.open(); await w.audio(); await w.clip(12); await wait(1500); const a = await go().innerText(); await mock({ user: 'demo', balanceMicros: 1280e6 }); await c.evaluate(() => window.dispatchEvent(new Event('focus'))); await c.waitForFunction(() => /生成声音/.test(document.querySelector('.snd-pay .snd-go')?.innerText), null, { timeout: 8000 }).catch(() => 0); const b = await go().innerText(); return (/去充值 · 还差/.test(a) && /生成声音/.test(b)) || [a, b]; });
    await step('生成途中断网：写明停在哪、为什么；恢复后自己接着完成，只有一单', async () => {
      await mock({ generateMs: 5000 }); const b0 = await bal(), p = await point(); await go().click(); await c.locator('.snd-steps .on').filter({ hasText: '生成同步配声' }).waitFor({ timeout: 40000 }); await wait(700); w.cut(true); await c.getByText('先停在这一步').waitFor({ timeout: 40000 }); const t = await c.locator('.snd-big').innerText(); await w.shot('真-断网'); w.cut(false); await res(60000); await wait(900); const b1 = await bal(), got = /实际扣费 ([\d.]+)/.exec(await pay())?.[1]; return (t.length > 12 && got && Math.abs(b0 - +got - b1) < 0.011 && +got <= p) || [t, b0, b1, got, await c.locator('.snd').first().innerText()]; });
    await step('失败：全退', async () => { await mock({ generateMs: 500, generate: 'reject' }); await begin('真失败', '声音设计'); const b = await bal(); await go().click(); await c.locator('.snd-end.bad').waitFor({ timeout: 40000 }); await wait(900); await mock({ generate: 'ok' }); return ((await bal()) === b && /没有扣费/.test(await pay())) || [b, await pay()]; });
    await step('没登录：引导去工具箱登录', async () => { await w.api('POST', '/api/cut/sound/logout', {}); await wait(900); await begin('真没登录', '声音设计').catch(() => 0); const t = await pay(); return /请先在花花工具箱登录/.test(t) || t; });
  });
  await part('重启', async () => {
    await begin('真重启', '声音设计');
    await step('引擎真的重启、页面没刷新：旧口令被拒后自动换新，请求号不变，只下一单，用户看不到失败', async () => {
      const seen = []; c.on('response', async (r) => { if (r.request().method() === 'POST' && r.url().endsWith('/api/cut/sound/jobs')) seen.push([r.status(), r.request().postDataJSON().requestId, r.request().headers()['x-cut-ui-key']]); });
      const g0 = (await mock()).calls.generate, b0 = await bal(), p = await point(); await w.engineRestart(); await wait(4000); let warned = ''; const watch = setInterval(() => c.locator('.snd-warn').allInnerTexts().then((t) => { if (t.length) warned = t.join(); }, () => 0), 60);
      await go().click(); await c.locator('.snd-steps').waitFor({ timeout: 15000 }); await res(60000); await wait(900); clearInterval(watch);
      const calls = (await mock()).calls, bad = seen.filter((x) => x[0] === 403), good = seen.filter((x) => x[0] === 200), jobs = (await w.api('GET', '/api/cut/sound/jobs?projectId=' + w.id)).items;
      return (bad.length === 1 && good.length === 1 && seen.every((x) => x[1] === seen[0][1]) && bad[0][2] !== good[0][2] && jobs.length === 1 && calls.generate === g0 + 1 && Math.abs(b0 - p - await bal()) < 0.011 && !warned) || [seen.map((x) => [x[0], x[1]]), jobs.length, calls, warned]; });
  });
  await w.done();
})();
