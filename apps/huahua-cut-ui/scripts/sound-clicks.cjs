// 连点走查：真的剪辑引擎 + sound-mock，用真实鼠标和键盘连点，只能下一单、只扣一次。ONLY、TAB 用来拆开并行跑。
// 用法 VW=1600 VH=1000 ONLY=鼠标少 TAB=声音设计 node sound-clicks.cjs <cut-engine> <界面 dist> <素材目录> <截图目录> <sound-mock>
const L = require('./sound-walk-lib.cjs'), only = process.env.ONLY?.split(',');
(async () => {
  const w = await L(...process.argv.slice(2, 6), process.argv[6]), { c, step, wait, mock } = w, part = async (k, f) => { if (!only || only.includes(k)) { console.log(`【${k}】`); await f(); } };
  const btn = (pg = c) => pg.locator('.snd-pay .snd-go').first(), pay = (pg = c) => pg.locator('.snd-pay').innerText();
  const jobs = async () => (await w.api('GET', '/api/cut/sound/jobs?projectId=' + w.id)).items;
  const bal = async () => (await w.api('GET', '/api/cut/sound/config')).balanceMicros / 1e6;
  const ready = (pg = c) => pg.waitForFunction(() => /\d/.test(document.querySelector('[data-total]')?.innerText || ''), null, { timeout: 9000 });
  const settle = async () => { for (let i = 0; i < 160; i++) { const l = await jobs(); if (l.length && l.every((j) => ['done', 'partial', 'failed', 'needsPlace'].includes(j.step))) return l; await wait(250); } throw Error('任务没做完'); };
  let b0 = 0, price = 0, n = 0;
  const begin = async (tab, ms = 6000) => {
    w.cut(false); await w.forget(); w.login(); await mock({ generateMs: ms, splitMs: ms, generate: 'ok', split: 'ok', silent: [] }); await mock({ user: 'demo', balanceMicros: 1280e6 });
    await w.make('连点 ' + ++n); await w.open(); await w.audio(tab); await w.clip(12); await ready(); await wait(1200); b0 = await bal(); price = +(await w.total());
  };
  const at = async (l) => { const r = await l.boundingBox(); return [r.x + r.width / 2, r.y + r.height / 2]; };
  /** 真实鼠标：停在一个位置，隔 gap 毫秒点 k 下，按钮怎么变都不等 */
  const burst = async (l, k, gap, pg = c) => { await l.scrollIntoViewIfNeeded(); const [x, y] = await at(l); await pg.mouse.move(x, y); for (let i = 0; i < k; i++) { await pg.mouse.down(); await pg.mouse.up(); if (i < k - 1) await pg.waitForTimeout(gap); } };
  /** 一共该有几单、扣几次 */
  const count = async (want = 1) => { await wait(1500); const l = await settle(); await wait(500); const b1 = await bal(), paid = b0 - b1; return (l.length === want && Math.abs(paid - l.reduce((a, j) => a + j.chargedMicros, 0) / 1e6) < 0.011 && (want !== 1 || Math.abs(paid - price) < 0.011)) || `${l.length} 单，扣 ${paid.toFixed(2)}，一单 ${price}`; };
  const TABS = process.env.TAB ? [process.env.TAB] : ['声音设计', '拆分声音'];

  const RUNS = { 鼠标少: [[2, 80], [2, 250], [2, 400], [3, 80], [3, 120], [3, 200], [3, 300], [3, 400]], 鼠标多: [[5, 80], [5, 250], [5, 400], [12, 80], [12, 160], [12, 300], [12, 400]] };
  for (const name in RUNS) await part(name, async () => {
    for (const tab of TABS) for (const [k, gap] of RUNS[name])
      await step(`${tab}：连点 ${k} 下，间隔 ${gap} 毫秒，只有一单`, async () => { await begin(tab, 1500); await burst(btn(), k, gap); return count(); });
  });
  await part('键盘', async () => {
    for (const tab of TABS) {
      const mash = async (key) => { for (let i = 0; i < 12; i++) { await c.keyboard.press(key); await wait(150); } for (let i = 0; i < 15; i++) { await c.keyboard.down(key); await wait(35); } await c.keyboard.up(key); };
      await step(`${tab}：空格是播放键，连按、按住都不下单`, async () => { await begin(tab, 1500); await btn().focus(); await mash('Space'); await wait(500); return (await jobs()).length === 0 || (await jobs()).length; });
      await step(`${tab}：回车连按 12 下，再按住不放，再连按空格，只有一单`, async () => { await wait(1200); await btn().focus(); await mash('Enter'); await mash('Space'); return count(); });
    }
  });
  await part('双开', async () => {
    for (const tab of TABS) await step(`${tab}：两个窗口同时连点，只有一单；没下成的那个窗口转去看进度`, async () => {
      await begin(tab); const d = await w.ctx.newPage(); d.setDefaultTimeout(5000); await d.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); });
      try {
        await d.goto(`${w.C}/?token=${w.token}`); await d.locator('.tl-scroll canvas').waitFor(); await d.waitForTimeout(900);
        await d.locator('[data-cut-entry="left.tab.music"]').click(); await d.locator('.snd-tabs').getByText(tab, { exact: true }).click(); await d.waitForTimeout(400);
        const x = await w.X(12), y = (await w.head('主轨')) + 8; await d.mouse.click(x, y); await ready(d); await d.waitForTimeout(1300);
        await Promise.all([burst(btn(c), 3, 200, c), burst(btn(d), 3, 200, d)]); await wait(800);
        const s = [await c.locator('.snd-steps').count(), await d.locator('.snd-steps').count()], r = await count();
        return (r === true && s.join() === '1,1') || [r, s];
      } finally { await d.close(); }
    });
  });
  await part('收起', async () => {
    for (const tab of TABS) { const verb = tab === '声音设计' ? '生成' : '拆分';
      await step(`${tab}：刚提交一秒内「收起」点不动；过后能收起，按钮变成「查看进度」`, async () => {
        await begin(tab, 9000); await btn().click(); await c.locator('.snd-steps').waitFor(); await wait(550); await c.mouse.click(...await at(btn())); await wait(150); const a = await c.locator('.snd-steps').count();
        await wait(1200); await c.mouse.click(...await at(btn())); await wait(300); const t = await btn().innerText(), live = await c.locator('.snd-live').innerText(); await wait(900); await w.shot('连点-查看进度-' + verb);
        return (a === 1 && t === `这一段正在${verb} · 查看进度` && live.includes(`另外再${verb}一份`)) || [a, t, live]; });
      await step(`${tab}：收起后再连点 12 下，只是看进度，还是一单`, async () => { await burst(btn(), 12, 200); return (await jobs()).length === 1 || (await jobs()).length; });
      await step(`${tab}：收起、看进度来回点，隔一秒多一下，也只有一单`, async () => { await wait(600); if (await btn().getAttribute('data-press') === 'watch') { await wait(600); await btn().click(); } await wait(1200); await c.mouse.click(...await at(btn())); await wait(1200); await c.mouse.click(...await at(btn())); return count(); });
    }
  });
  await part('另做一份', async () => {
    for (const tab of TABS) { const verb = tab === '声音设计' ? '生成' : '拆分', link = c.getByRole('button', { name: `另外再${verb}一份` }), box = c.locator('.confirm-box'), yes = box.getByRole('button', { name: /^再扣/ });
      const fold = async () => { await begin(tab, 9000); await btn().click(); await c.locator('.snd-steps').waitFor(); await wait(1200); await btn().click(); await link.waitFor(); await wait(1200); };
      await step(`${tab}：确认里写明再扣多少；连点入口、连按回车都不会下单`, async () => {
        await fold(); const p0 = await at(btn()); await burst(link, 5, 150); await box.waitFor(); const t = await box.innerText(); await wait(1100); await w.shot('连点-另做一份-' + verb);
        const r = await yes.boundingBox(), l = await link.boundingBox(), hit = (x, y) => x >= r.x && x <= r.x + r.width && y >= r.y && y <= r.y + r.height, over = hit(...p0) || hit(l.x + l.width / 2, l.y + l.height / 2);
        for (let i = 0; i < 6; i++) { await c.keyboard.press('Enter'); await wait(120); } const n1 = (await jobs()).length; if (await box.count()) await box.getByText('取消，只做一份').click();
        return (t.includes(`另外再扣 ${price.toFixed(2)} 积分`) && !over && n1 === 1) || [t, over, n1]; });
      await step(`${tab}：确认后多出一单，确认按钮连点也只多一单`, async () => { await wait(1200); if (!await link.count()) await fold(); await link.click(); await box.waitFor(); await wait(1100); await burst(yes, 5, 120); return count(2); });
    }
  });
  await part('涨价', async () => {
    for (const tab of TABS) await step(`${tab}：点的时候涨价了，连点 12 下不会按新价下单；停手以后再点才下`, async () => {
      await begin(tab, 1500); const up = Math.round(price * 1.5 * 100) / 100, orders = []; let raise = true;
      await c.route('**/api/cut/sound/jobs', async (r) => { if (r.request().method() !== 'POST') return r.continue(); orders.push(1); if (raise) { raise = false; return r.fulfill({ status: 409, json: { code: 'price_changed', error: '价格有变化，请确认新价格' } }); } return r.continue(); });
      await c.route('**/api/cut/sound/quote', async (r) => { const x = await r.fetch(), j = await x.json(); if (j.payableMicros) j.payableMicros = Math.round(up * 1e6); return r.fulfill({ response: x, json: j }); });
      try {
        await burst(btn(), 12, 200); await wait(200); const n1 = orders.length, none = (await jobs()).length; await wait(1300); const t = await btn().innerText(); await w.shot('连点-涨价');
        await btn().click(); await c.locator('.snd-steps').waitFor({ timeout: 9000 }); const l = await settle();
        return (n1 === 1 && none === 0 && t.startsWith(`按 ${up.toFixed(2)} 积分`) && l.length === 1) || [n1, none, t, l.length];
      } finally { await c.unroute('**/api/cut/sound/jobs'); await c.unroute('**/api/cut/sound/quote'); }
    });
  });
  await part('结果页', async () => {
    for (const tab of TABS) { const again = tab === '声音设计' ? '再生成一版' : '再拆一次';
      await step(`${tab}：连点「${again}」不会下单，也不会改掉已选的类别`, async () => { await begin(tab, 800); const on = () => c.locator('.snd-k.on, .snd-k[aria-pressed=true], .snd-k[aria-checked=true]').count(), k0 = await on(); await btn().click(); await c.locator('.snd-res').waitFor({ timeout: 40000 }); await wait(900); await burst(c.getByText(again), 12, 200); await wait(300); const k1 = await on(), l = (await jobs()).length; return (l === 1 && k0 > 0 && k1 === k0) || [l, k0, k1]; });
      await step(`${tab}：然后连点主按钮 5 下，只多一单`, async () => { await ready(); await wait(1300); await burst(btn(), 5, 250); return count(2); });
      await step(`${tab}：连点「撤销写入」只撤一步，不会下单`, async () => { await begin(tab, 800); const h = (await w.hist()).undoLabel; await btn().click(); await c.locator('.snd-res').waitFor({ timeout: 40000 }); await wait(900); await burst(c.getByText('撤销写入'), 12, 150); await wait(600); const h1 = (await w.hist()).undoLabel, l = (await jobs()).length; return (h === h1 && l === 1) || [h, h1, l]; });
    }
  });
  await part('挪过', async () => {
    /** 生成一版，把声音整组挪到 0 秒，再点「再生成一版」 */
    const ready2 = async (pg) => { await pg.getByText('再生成一版').scrollIntoViewIfNeeded(); await pg.waitForTimeout(700); await pg.getByText('再生成一版').click(); await ready(pg); await pg.waitForTimeout(1500); };
    const first = async () => { await begin('声音设计', 800); await btn().click(); await c.locator('.snd-res').waitFor({ timeout: 40000 }); await settle(); const p = await w.P(); await w.ops(p.tracks.flatMap((t) => t.clips).filter((x) => x.soundDesign).map((x) => ['move_clip', { clipId: x.id, startUs: 0 }])); await mock({ generateMs: 4000 }); await wait(500); };
    const check = async () => { const r = await count(2), p = await w.P(), v = p.soundDesigns; return (r === true && v.length === 1 && v[0].current === 2 && p.tracks.flatMap((t) => t.clips).filter((x) => x.soundDesign).every((x) => x.startUs === 0)) || [r, v.length, v[0].current]; };
    await step('声音挪走以后「再生成一版」：主按钮连点 12 下只多一单，换在现在的位置', async () => { await first(); await ready2(c); await burst(btn(), 12, 200); return check(); });
    await step('声音挪走以后两个窗口同时「再生成一版」：只多一单', async () => {
      await first(); const d = await w.ctx.newPage(); d.setDefaultTimeout(5000); await d.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); });
      try { await d.goto(`${w.C}/?token=${w.token}`); await d.locator('.tl-scroll canvas').waitFor(); await d.waitForTimeout(900); await d.locator('[data-cut-entry="left.tab.music"]').click(); await d.locator('.snd-tabs').getByText('声音设计', { exact: true }).click(); await d.mouse.click(await w.X(2), (await w.head('完整音轨')) + 8); await d.locator('.snd-res').waitFor(); await ready2(d); await ready2(c); await Promise.all([burst(btn(c), 3, 200, c), burst(btn(d), 3, 200, d)]); return await check(); } finally { await d.close(); }
    });
  });
  await part('换账号', async () => {
    for (const tab of TABS) { const verb = tab === '声音设计' ? '生成' : '拆分';
      await step(`${tab}：旧账号的任务停着时，说清楚是谁的；现在的账号确认后能自己做，不会卡住`, async () => {
        await begin(tab, 9000); await btn().click(); await c.locator('.snd-steps').waitFor(); await wait(2500); w.login('demo2'); const own = await bal(); await c.getByText('先停在这一步').waitFor({ timeout: 40000 }); const why = await c.locator('.sndp').innerText(); await w.shot('换账号-进度-' + verb);
        await w.open(); await w.audio(tab); await w.clip(12); await wait(1200); if (await c.getByText('收起到后台任务').count()) await btn().click(); await ready(); await wait(1500); const t = await pay(); await w.shot('换账号-' + verb); const n = (await jobs()).length; await c.getByRole('button', { name: `用现在的账号${verb}` }).click(); const box = c.locator('.confirm-box'); await box.waitFor(); const q = await box.innerText(); await wait(1100); await w.shot('换账号-确认-' + verb); await box.getByRole('button', { name: /^扣/ }).click(); await c.locator('.snd-res').waitFor({ timeout: 60000 });
        const paid = own - await bal(), l = await jobs(); w.login(); await bal(); await settle(); await wait(500); const old = b0 - await bal();
        return (/另一个账号/.test(why) && why.includes(`用现在的账号${verb}`) && /另一个账号的任务没做完/.test(t) && n === 1 && q.includes('现在的账号扣') && l.length === 2 && Math.abs(paid - price) < 0.011 && Math.abs(old - price) < 0.011) || [why, t, q, n, l.length, paid, old]; });
    }
  });
  await part('充值', async () => {
    await step('连点「去充值」只打开一次；充好后按钮变回「生成声音」，正在连点也不会下单', async () => {
      await begin('声音设计', 800); await mock({ user: 'demo', balanceMicros: 3e6 }); await w.open(); await w.audio(); await w.clip(12); await c.getByText(/去充值 · 还差/).waitFor(); await wait(1200); let opened = 0;
      await c.route('**/api/cut/sound/recharge', (r) => { opened++; return r.fulfill({ json: { ok: true } }); });
      const p = burst(btn(), 12, 300); await wait(900); await mock({ user: 'demo', balanceMicros: 1280e6 }); await c.evaluate(() => window.dispatchEvent(new Event('focus'))); await p; const t = await btn().innerText(), l = (await jobs()).length; await c.unroute('**/api/cut/sound/recharge');
      return (opened === 1 && t === '生成声音' && l === 0) || [opened, t, l]; });
  });
  await w.done();
})();
