// 截图：与样板 1–7 同角度。1、2 的对话文字与看过的画面、3 的钱包和明细是按接口约定注入的示例（示例环境没有消费记录；看过的画面要等 AE-04），其余都是真实界面和真实草稿。
// 用法 node shots.cjs <输出目录> [编号…]；先跑 start.sh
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

  const demo = async (p) => {
    const M = Object.fromEntries((await (await p.request.get(`${URL}/api/cut/projects/${D.pid}`, { headers: H })).json()).project.media.map((m) => [m.name.split('.')[0], m.id]));
    const at = new Date(Date.now() - 6e4).toISOString(); const f = (n, s) => ({ mediaId: M[n], atUs: s * 1e6 });
    await p.route(`**/api/cut/projects/${D.pid}/chat`, async (r) => { const res = await r.fetch(); const j = await res.json(); r.fulfill({ response: res, json: { ...j, messages: [
      { id: 'd1', role: 'user', at, text: '按鼓点重剪第 1 集，后面接夜景，对白不能断' },
      { id: 'd2', role: 'assistant', at, frames: [f('夜市相遇', 1.8), f('夜市相遇', 5.5), f('河岸夜景', 2), f('河岸夜景', 6), f('路口俯拍', 3), f('路口俯拍', 9)], text: '音乐每 0.52 秒一拍。茶室对话结尾有 1.1 秒空白，雨窗特写开头有 0.7 秒空白，可以剪掉，台词都能保住。' }] } }); });
    const ago = (h) => new Date(Date.now() - h * 36e5).toISOString(); const R = (skillName, projectName, h, payer, micros, billingStatus = 'charged', capability = 'agent') => ({ payer, receiptId: 'demo-' + h, time: ago(h), capability, product: 'cut', billingStatus, micros: micros * 1e6, reservedMicros: 0, simulated: false, attempted: true, success: billingStatus === 'charged', skillName, projectName });
    await p.route('**/api/cut/cloud/receipts', (r) => r.fulfill({ json: { items: [R('自动切点', '霸总归来 第1集', 0.6, 'personal', 2), R('字幕制作', '霸总归来 第1集', 0.9, 'personal', 2), R('画面识别', '霸总归来 第1集', 1.2, 'personal', 0, 'refunded'), R('短剧粗剪', '霸总归来 第2集', 19, 'team', 20)] } }));
    await p.route('**/api/cut/cloud/wallet', (r) => r.fulfill({ json: { balanceMicros: 100e6, reservedMicros: 2e6, used30dMicros: 138e6, orders: [{ id: 'o1', title: '积分包 500', provider: 'wechat_native', status: 'credited', points: 500, amountFen: 5000, createdAt: ago(72) }] } }));
  };

  if (want(6)) { const p = await page(); await p.waitForTimeout(900); if (await p.locator('.timeline').count()) await p.locator('.topbar__brand').click(); while (await p.locator('.tab').count()) { await p.locator('.tab').first().hover(); await p.locator('.tab__x').first().click(); await p.waitForTimeout(300); } await p.waitForTimeout(900); await p.waitForFunction(() => { const i = [...document.querySelectorAll('.draft .cov img')]; return i.length >= 5 && i.every((x) => x.complete && x.naturalWidth); }, null, { timeout: 20000 }); await save(p, '6-项目首页'); await p.context().close(); }
  if ([1, 2, 3, 4, 5, 7].some(want)) {
    const p = await page(); await demo(p); await p.reload(); await p.waitForTimeout(900); await edit(p); await two(p); await at(p, 8, 'V1'); await at(p, 5.5);
    if (want(7)) { await p.locator('.tb-agent').click(); await p.waitForTimeout(500); await save(p, '7-收起Agent'); await p.locator('.tb-agent').click(); }
    if (want(2) || want(1)) { await pending(p); await p.waitForTimeout(900); }
    if (want(2)) { await p.locator('.skill-btn').click(); await save(p, '2-选择Skill与确认'); await p.keyboard.press('Escape'); }
    for (const [n, tab, name] of [[3, '积分', '3-积分与账号'], [4, 'MCP', '4-MCP连接'], [5, 'Agent 与执行', '5-Agent与执行设置']]) if (want(n)) {
      await p.locator('.tb-mcp').click(); await p.locator('.set-nav button', { hasText: tab }).click(); await p.waitForTimeout(700); await save(p, name); await p.locator('.set-x').click();
    }
    if (want(1)) {
      const pl = (await plan(p)).find((x) => x.status === 'pending');
      await p.request.post(`${URL}/api/cut/plans/${pl.id}/approve`, { headers: H, data: { cursors: 6, pace: 1 } });
      await p.waitForFunction(() => Number((document.querySelector('.pc__n')?.textContent || '').split('/')[0]) >= 3 && document.querySelectorAll('.crew-cursor[data-phase=travel]').length >= 3 && [...document.querySelectorAll('.crew-cursor')].every((c) => +c.style.opacity > 0.9), null, { timeout: 20000, polling: 'raf' }); await p.screenshot({ path: `${out}/1-执行中.jpg`, type: 'jpeg', quality: 88 });
      await p.locator('.pc--done').first().waitFor({ timeout: 30000 }); await p.waitForTimeout(900); await save(p, '1b-已完成'); await p.getByRole('button', { name: '撤销整组' }).first().click(); await p.waitForTimeout(800);
    }
  }
  console.log('errors', errs); await b.close();
})().catch((e) => { console.error(e); process.exit(1); });
