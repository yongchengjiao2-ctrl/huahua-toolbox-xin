// 剪辑端其余画面：截图 + 文字对比度。用法 node looks.cjs [输出目录]；先跑 start.sh
const { chromium } = require('playwright'); const fs = require('fs'); const { audit } = require('./admin.cjs');
const out = process.argv[2] || '/tmp/hh/looks'; fs.mkdirSync(out, { recursive: true }); const D = JSON.parse(fs.readFileSync('/tmp/hh/demo.json')); const U = 'http://127.0.0.1:18688';
(async () => {
  const b = await chromium.launch(); const errs = [];
  const open = async (w, h, empty) => { const c = await b.newContext({ viewport: { width: w, height: h } }); const p = await c.newPage(); p.setDefaultTimeout(7000); p.on('pageerror', (e) => errs.push(e.message)); await p.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
    if (empty) await p.route('**/api/cut/projects', (r) => r.request().method() === 'GET' ? r.fulfill({ json: { projects: [], activeProjectId: '' } }) : r.continue());
    await p.goto(U + '/?token=' + D.token); await p.waitForTimeout(1100); { if (await p.locator('.timeline').count()) await p.locator('.topbar__brand').click(); if (!empty) await p.waitForSelector('.pj'); else await p.waitForTimeout(600); } return p; };
  const snap = async (p, n) => { await p.waitForTimeout(500); await p.screenshot({ path: `${out}/${n}.png` }); const [k, bad] = await p.evaluate(audit); console.log(n, k + ' 处文字', bad.length ? JSON.stringify(bad) : '对比度全过'); };
  const edit = async (p) => { await p.locator('.draft', { hasText: '霸总归来 第1集' }).click(); await p.waitForSelector('.timeline'); await p.waitForTimeout(1000); };
  const run = (n, f) => f().catch((e) => { console.log('FAIL', n, e.message.split('\n')[0]); process.exitCode = 1; });
  await Promise.all([
    run('home', async () => { const e = await open(1600, 1000, true); await snap(e, 'home-empty'); await e.context().close(); const p = await open(1600, 1000); await snap(p, 'home'); await p.getByRole('button', { name: '新建项目' }).first().click(); await snap(p, 'wizard'); }),
    run('tabs', async () => { const p = await open(1600, 1000); await edit(p); for (const t of ['text', 'ai', 'music']) { await p.locator(`[data-cut-entry="left.tab.${t}"]`).click(); await snap(p, 'lib-' + t); } await p.locator('[data-lib-group="fx"]').click(); await snap(p, 'lib-fx'); }),
    run('agent', async () => { const p = await open(1600, 1000); await edit(p); await p.locator('[data-cut-entry="right.rough"]').click(); await snap(p, 'rough'); await p.locator('.ag-tabs [role=tab]').nth(2).click(); await snap(p, 'tasks'); await p.locator('[data-cut-entry="top.export"]').click(); await snap(p, 'export'); }),
    run('set', async () => { const p = await open(1600, 1000); await edit(p); await p.locator('.tb-points').click(); for (let i = 0; i < 8; i++) { await p.locator('.set-nav button').nth(i).click(); await snap(p, 'set-' + i); } await p.locator('.set-nav button').nth(4).click(); await p.getByRole('button', { name: '充值', exact: true }).last().click(); await p.waitForTimeout(600); await snap(p, 'recharge'); }),
    run('narrow', async () => { const p = await open(390, 844); await snap(p, 'n-home'); await edit(p); if (await p.locator('.ag').isVisible()) await p.locator('.tb-agent').click(); await snap(p, 'n-edit'); await p.locator('[data-cut-entry="top.export"]').click(); await snap(p, 'n-export'); await p.keyboard.press('Escape'); await p.locator('.tb-points').click(); await snap(p, 'n-credits'); }),
  ]);
  console.log('errors', errs); await b.close();
})();
