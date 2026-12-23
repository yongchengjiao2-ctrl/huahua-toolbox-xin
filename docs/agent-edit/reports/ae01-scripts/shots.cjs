// 截图：与样板 1–7 同角度。用法 node shots.cjs <输出目录> [编号…]；先跑 start.sh
const { chromium } = require('playwright'); const fs = require('fs'); const { execFileSync } = require('child_process');
const [, , out = '/tmp/hh/shots', ...only] = process.argv; fs.mkdirSync(out, { recursive: true });
const D = JSON.parse(fs.readFileSync('/tmp/hh/demo.json')); const URL = 'http://127.0.0.1:18688';
const H = { 'X-Cut-Token': D.token };
(async () => {
  const b = await chromium.launch(); const errs = [];
  const want = (n) => !only.length || only.includes(String(n));
  const page = async (w = 1600, h = 1000) => {
    const c = await b.newContext({ viewport: { width: w, height: h } }); const p = await c.newPage();
    p.on('pageerror', (e) => errs.push(e.message)); await p.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
    await p.goto(URL + '/?token=' + D.token); return p;
  };
  const save = async (p, n) => { await p.mouse.move(5, 5); await p.waitForTimeout(350); await p.screenshot({ path: `${out}/${n}.jpg`, type: 'jpeg', quality: 88 }); console.log(n, await p.evaluate(() => [document.documentElement.scrollWidth, innerWidth])); };
  const edit = async (p) => {
    if (!await p.locator('.timeline').count()) await p.getByText('霸总归来 第1集').first().click();
    await p.waitForSelector('.timeline'); await p.waitForTimeout(1500);
  };
  const at = async (p, sec, track) => { // 点时间线：秒 + 轨道头文字
    const px = Math.exp(Number(await p.locator('.tl-zoom input').inputValue())); const c = await p.locator('.tl-scroll canvas').boundingBox();
    const y = track ? (await p.locator('.tl-head', { hasText: track }).first().boundingBox()) : null;
    await p.mouse.click(c.x + 8 + sec * px, y ? y.y + 30 : c.y + 14); await p.waitForTimeout(250);
  };
  const plan = async (p) => { const r = await p.request.get(URL + '/api/cut/plans?projectId=' + D.pid, { headers: H }); return (await r.json()).plans; };
  const pending = async (p) => { if (!(await plan(p)).some((x) => x.status === 'pending')) execFileSync('python3', [__dirname + '/plan.py']); };
  // 第二个标签：先打开第 2 集，再回第 1 集
  const two = async (p) => { await p.getByRole('button', { name: '项目列表', exact: true }).click(); await p.getByText('霸总归来 第2集').first().click(); await p.waitForSelector('.timeline'); await p.waitForTimeout(500); await p.locator('.tab', { hasText: '第1集' }).locator('.tab__name').click(); await p.waitForTimeout(1300); };

  if (want(6)) { const p = await page(); await p.waitForTimeout(900); if (await p.locator('.timeline').count()) await p.locator('.topbar__brand').click(); while (await p.locator('.tab').count()) { await p.locator('.tab').first().hover(); await p.locator('.tab__x').first().click(); await p.waitForTimeout(300); } await p.waitForTimeout(900); await save(p, '6-项目首页'); await p.context().close(); }
  if ([1, 2, 3, 4, 5, 7].some(want)) {
    const p = await page(); await edit(p); await two(p); await at(p, 8, 'V1'); await at(p, 5.5);
    if (want(7)) { await p.locator('.tb-agent').click(); await p.waitForTimeout(500); await save(p, '7-收起Agent'); await p.locator('.tb-agent').click(); }
    if (want(2) || want(1)) { await pending(p); await p.waitForTimeout(900); }
    if (want(2)) { await p.locator('.skill-btn').click(); await save(p, '2-选择Skill与确认'); await p.keyboard.press('Escape'); }
    for (const [n, tab, name] of [[3, '积分', '3-积分与账号'], [4, 'MCP', '4-MCP连接'], [5, 'Agent 与执行', '5-Agent与执行设置']]) if (want(n)) {
      await p.locator('.tb-mcp').click(); await p.locator('.set-nav button', { hasText: tab }).click(); await p.waitForTimeout(700); await save(p, name); await p.keyboard.press('Escape');
    }
    if (want(1)) {
      const pl = (await plan(p)).find((x) => x.status === 'pending');
      await p.request.post(`${URL}/api/cut/plans/${pl.id}/approve`, { headers: H, data: { cursors: 6, pace: 1 } });
      await p.waitForFunction(() => /^[34] \/ /.test(document.querySelector('.pc__n')?.textContent || ''), null, { timeout: 20000 }); await p.screenshot({ path: `${out}/1-执行中.jpg`, type: 'jpeg', quality: 88 });
      await p.locator('.pc--done').first().waitFor({ timeout: 30000 }); await p.waitForTimeout(900); await save(p, '1b-已完成'); await p.getByRole('button', { name: '撤销整组' }).first().click(); await p.waitForTimeout(800);
    }
  }
  console.log('errors', errs); await b.close();
})().catch((e) => { console.error(e); process.exit(1); });
