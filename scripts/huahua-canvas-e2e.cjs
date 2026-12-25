#!/usr/bin/env node
// 花花画布 HC-05 端到端联调（Playwright）：入口 → 画布（无登录框、同一账号）→ 文本+图片节点连线并刷新后仍在
// → 站长后台下架模型、画布模型目录随之变化 → 宿主消息 → 独立大窗 → 新手引导。
// 用法：
//   1. 编译引擎与 core-engine，起本机模式（见 docs/huahua-canvas/reports/HC-05.md「端到端」）；
//   2. 注册普通账号 huahua_e2e / E2e-pass-2026（显示名 花花测试员）和站长 zhanzhang / Admin-pass-2026；
//   3. BASE=http://127.0.0.1:18790 node scripts/huahua-canvas-e2e.cjs <截图目录>
// 输出每一项 ✅/❌，任一 ❌ 时退出码非 0。
const { chromium } = require('playwright');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
async function login(p, user, pass, opts = {}) {
  if (!opts.tour) await p.addInitScript(() => { try { localStorage.setItem('huahua_onboarding_v694_interactive', '1'); } catch {} });
  await p.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await p.waitForTimeout(2500);
  const esc = p.getByText('ESC 直达登录');
  if (await esc.count()) await esc.click();
  await p.getByPlaceholder('请输入邮箱或用户名').fill(user);
  await p.getByPlaceholder('请输入密码').fill(pass);
  await p.getByRole('button', { name: '登录', exact: true }).click();
  await p.waitForTimeout(6000);
}
function canvasFrame(p) { return p.frames().find(f => f.url().includes('/yingce-canvas/')); }

const OUT = process.argv[2];
const USER = { u: 'huahua_e2e', p: 'E2e-pass-2026', disp: '花花测试员' };
const ADMIN = { u: 'zhanzhang', p: 'Admin-pass-2026' };
const log = (...a) => console.log(...a);
const shot = async (p, name) => { await p.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };
function check(cond, msg) { if (!cond) { log('❌', msg); process.exitCode = 1; } else log('✅', msg); }

async function waitCanvas(p) {
  let f; for (let i = 0; i < 120 && !(f = canvasFrame(p)); i++) await p.waitForTimeout(500);
  await f.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 60000 });
  await p.waitForTimeout(800);
  return f;
}
async function catalog(f) {
  return f.evaluate(async () => {
    const d = (await (await fetch('/yingce-canvas/api/model-catalog')).json()).data;
    return d.channels.flatMap(c => (c.models || []).map(m => ({ key: m.modelKey, cap: m.capability, name: m.displayName, tags: (m.tags || []).map(t => t.text) })));
  });
}

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
  const p = await ctx.newPage();
  const pageErrors = []; p.on('pageerror', e => pageErrors.push(e.message));

  // 1. 登录工具箱 → 首页
  await login(p, USER.u, USER.p);
  await shot(p, '01-home-entry');
  const navText = await p.locator('[data-tour-id="tour-nav-create"]').first().innerText();
  check(navText.includes('花花画布'), `侧栏有「花花画布」入口：${JSON.stringify(navText)}`);
  check(!(await p.getByText('敬请期待').count()), '首页不再出现「敬请期待」');

  // 2. 命令面板
  await p.keyboard.press('Control+k'); await p.waitForTimeout(600);
  await p.keyboard.type('花花画布'); await p.waitForTimeout(600);
  await shot(p, '02-command-palette');
  await p.keyboard.press('Enter'); await p.waitForTimeout(500);

  // 3. 打开画布（命令面板回车）→ 不出现登录框，用户就是工具箱账号
  let f = await waitCanvas(p);
  await shot(p, '03-canvas-embedded');
  check(!(await f.getByText('请从花花工具箱打开花花画布').count()), '画布内没有登录提示/登录框');
  const sess = await f.evaluate(async () => (await (await fetch('/yingce-canvas/api/auth/session')).json()).data.user);
  check(sess.username === USER.u && sess.displayName === USER.disp, `画布当前用户 = 工具箱账号：${sess.id} ${sess.username} ${sess.displayName} role=${sess.role}`);
  check(!/hh_token|hh_uid/.test(f.url()), `iframe 地址已去掉 hh_*：${f.url()}`);
  const title = await p.$eval('iframe', el => el.title);
  check(title === '花花画布', `iframe title = ${title}`);

  // 4. 画布主页：账号卡片显示工具箱账号名
  await f.getByRole('button', { name: '打开画布菜单' }).click(); await p.waitForTimeout(400);
  await f.getByText('主页', { exact: true }).click(); await p.waitForTimeout(2500);
  await shot(p, '04-canvas-home-user');
  check((await f.getByText(USER.disp).count()) > 0, `画布主页显示账号名「${USER.disp}」`);
  await f.evaluate(() => location.assign('/yingce-canvas/canvas?embedded=1'));
  await p.waitForTimeout(1500);
  f = await waitCanvas(p);

  // 5. 新建画布：文本节点 + 图片节点 + 连线
  await f.getByRole('button', { name: '打开画布菜单' }).click(); await p.waitForTimeout(400);
  await f.getByText('新建画布', { exact: true }).click(); await p.waitForTimeout(2500);
  const fe = await (await f.frameElement()).boundingBox();
  const vp = await (await f.$('[data-canvas-viewport]')).boundingBox();
  const blank = async () => { await p.mouse.click(vp.x + vp.width - 60, vp.y + 160); await p.waitForTimeout(400); };
  const add = async (kind) => { await blank(); await f.getByRole('button', { name: '添加节点' }).click(); await p.waitForTimeout(600); await f.getByText(kind, { exact: true }).last().click(); await p.waitForTimeout(1200); await p.keyboard.press('Escape'); await p.waitForTimeout(300); };
  const box = async (kind) => { const r = await f.$eval(`[data-node-kind="${kind}"]`, n => n.getBoundingClientRect().toJSON()); return { x: r.x + fe.x, y: r.y + fe.y, w: r.width, h: r.height }; };
  await add('文本');
  await blank(); await p.mouse.move(vp.x + vp.width / 2, vp.y + vp.height / 2);
  for (let i = 0; i < 2; i++) { await p.keyboard.down('Control'); await p.mouse.wheel(0, 300); await p.keyboard.up('Control'); await p.waitForTimeout(300); }
  await p.waitForTimeout(500);
  let t = await box('text');
  await p.mouse.move(t.x + t.w / 2, t.y + 8); await p.mouse.down(); await p.mouse.move(t.x + t.w / 2 - 320, t.y + 8, { steps: 12 }); await p.mouse.up(); await p.waitForTimeout(500);
  // 文本内容
  t = await box('text');
  await p.mouse.dblclick(t.x + t.w / 2, t.y + t.h / 2); await p.waitForTimeout(600);
  await p.keyboard.type('花花画布联调：文本节点'); await p.waitForTimeout(400);
  await blank();
  await add('图片');
  t = await box('text'); const im = await box('image');
  await p.mouse.move(t.x + t.w / 2, t.y + t.h / 2); await p.waitForTimeout(500);
  await p.mouse.move(t.x + t.w + 12, t.y + t.h / 2); await p.mouse.down();
  await p.mouse.move(im.x + im.w / 2, im.y + im.h / 2, { steps: 20 }); await p.waitForTimeout(300); await p.mouse.up(); await p.waitForTimeout(800);
  await blank(); await p.waitForTimeout(2500);
  await shot(p, '05-canvas-text-image-connected');
  const canvasId = f.url().split('/canvas/')[1].split('?')[0];
  const before = await f.evaluate(() => ({ nodes: [...document.querySelectorAll('[data-node-id]')].map(n => n.getAttribute('data-node-kind')), conns: document.querySelectorAll('[data-connection-id]').length }));
  log('画布', canvasId, JSON.stringify(before));
  check(before.nodes.includes('text') && before.nodes.includes('image') && before.conns === 1, '画布里有文本、图片两个节点和 1 条连线');

  // 6. 刷新整个工具箱页面 → 再次打开花花画布 → 仍在
  await p.reload({ waitUntil: 'domcontentloaded' }); await p.waitForTimeout(6000);
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  f = await waitCanvas(p); await p.waitForTimeout(2000);
  const after = await f.evaluate(() => ({ url: location.pathname, nodes: [...document.querySelectorAll('[data-node-id]')].map(n => n.getAttribute('data-node-kind')), conns: document.querySelectorAll('[data-connection-id]').length, text: document.body.innerText.includes('花花画布联调：文本节点') }));
  await shot(p, '06-after-reload-persisted');
  log('刷新后', JSON.stringify(after));
  check(after.url.endsWith(canvasId), '刷新后自动回到刚才的画布');
  check(after.nodes.includes('text') && after.nodes.includes('image') && after.conns === 1 && after.text, '刷新后文本（含内容）、图片节点和连线都还在');
  const server = await f.evaluate(async (id) => { const j = await (await fetch(`/yingce-canvas/api/canvas-projects/${id}`)).json(); return JSON.stringify(j).slice(0, 2000); }, canvasId);
  check(server.includes('花花画布联调：文本节点') && server.includes('conn-'), '服务端画布数据里有文本内容和连线');

  // 7. 模型列表（改之前）
  const cat0 = await catalog(f);
  log('改之前模型数', cat0.length, '含 flux-1.1-pro:', cat0.some(m => m.key === 'flux-1.1-pro'));
  await f.getByRole('button', { name: '常用模型' }).click(); await p.waitForTimeout(1500);
  await shot(p, '07-models-before');
  await p.keyboard.press('Escape'); await p.waitForTimeout(400);

  // 8. 站长后台下架 flux-1.1-pro、把 gpt-image-1 售价改为 9
  const actx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
  const a = await actx.newPage();
  await a.goto(BASE + '/admin/next/#/canvas');
  await a.locator('input[type=password]').first().waitFor({ timeout: 30000 });
  await a.locator('input').first().fill(ADMIN.u);
  await a.locator('input[type=password]').first().fill(ADMIN.p);
  await a.getByRole('button', { name: '登录' }).click(); await a.waitForTimeout(3500);
  await a.locator('tr', { hasText: 'flux-1.1-pro' }).first().waitFor({ timeout: 30000 }); await a.waitForTimeout(1000);
  await a.screenshot({ path: `${OUT}/08-admin-canvas-before.png` }); log('📸 08-admin-canvas-before');
  const row = a.locator('tr', { hasText: 'flux-1.1-pro' }).first();
  const sw = row.locator('[role=switch]').first();
  await sw.click(); await a.waitForTimeout(2500);
  await a.screenshot({ path: `${OUT}/09-admin-delisted.png` }); log('📸 09-admin-delisted');
  check((await sw.getAttribute('aria-checked')) === 'false', '站长后台里 flux-1.1-pro 已下架');

  // 9. 画布里模型列表随之变化
  await p.waitForTimeout(2000);
  const cat1 = await catalog(f);
  log('改之后模型数', cat1.length, '含 flux-1.1-pro:', cat1.some(m => m.key === 'flux-1.1-pro'));
  check(cat0.some(m => m.key === 'flux-1.1-pro') && !cat1.some(m => m.key === 'flux-1.1-pro') && cat1.length === cat0.length - 1, '站长下架后，画布模型目录少了 flux-1.1-pro');
  await f.evaluate(() => location.reload()); await p.waitForTimeout(1000);
  f = await waitCanvas(p);
  await f.getByRole('button', { name: '常用模型' }).click(); await p.waitForTimeout(1500);
  await shot(p, '10-models-after');
  await p.keyboard.press('Escape'); await p.waitForTimeout(400);

  // 10. 站长重新上架（恢复）
  await sw.click(); await a.waitForTimeout(3000);
  const cat2 = await catalog(f);
  check(cat2.some(m => m.key === 'flux-1.1-pro') && cat2.length === cat0.length, '重新上架后画布目录恢复');

  // 11. 宿主消息：非 iframe 来源/跨源被忽略；画布发 open-recharge → 充值中心；request-login → 登录框
  await p.evaluate(() => window.dispatchEvent(new MessageEvent('message', { data: { type: 'huahua:open-recharge' }, origin: 'http://evil.example' })));
  await p.evaluate(() => window.postMessage({ type: 'huahua:open-recharge' }, location.origin));
  await p.waitForTimeout(800);
  const route0 = await p.evaluate(() => location.href);
  check(!/recharge-center/.test(route0), `跨源/非画布来源的消息被忽略（${route0}）`);
  await f.evaluate(() => parent.postMessage({ type: 'huahua:open-recharge', category: 'credits' }, location.origin));
  await p.waitForTimeout(2500);
  const route1 = await p.evaluate(() => location.href);
  await shot(p, '11-open-recharge-from-canvas');
  check(/recharge-center/.test(route1), `画布发 huahua:open-recharge → 打开充值中心（${route1}）`);
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  f = await waitCanvas(p);
  await f.evaluate(() => parent.postMessage({ type: 'huahua:request-login', next: '/canvas' }, location.origin));
  await p.waitForTimeout(1500);
  await shot(p, '12-request-login-from-canvas');
  check((await p.getByPlaceholder('请输入密码').count()) > 0, '画布发 huahua:request-login → 弹出工具箱登录框');
  await p.keyboard.press('Escape');

  // 12. 独立大窗（花花画布.exe / HuahuaToolbox.exe --canvas 打开的地址）
  const s = await ctx.newPage();
  await s.goto(BASE + '/canvas/?standaloneCanvas=1&yingceOnly=1', { waitUntil: 'domcontentloaded' });
  const sf = await waitCanvas(s); await s.waitForTimeout(1500);
  await s.screenshot({ path: `${OUT}/13-standalone-canvas.png` }); log('📸 13-standalone-canvas');
  const ss = await sf.evaluate(async () => (await (await fetch('/yingce-canvas/api/auth/session')).json()).data.user);
  check(ss.username === USER.u, `独立大窗同一账号：${ss.username}`);
  check(sf.url().includes('standaloneCanvas=1') && !(await sf.getByRole('button', { name: '独立大窗' }).count()), '独立大窗里不再显示「独立大窗」按钮');
  await s.close();

  // 13. 新手引导第 3 步：花花画布
  const gctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
  const g = await gctx.newPage();
  await login(g, USER.u, USER.p, { tour: true });
  for (let i = 0; i < 2; i++) { await g.getByText(/代我点击/).first().click(); await g.waitForTimeout(1500); }
  await g.screenshot({ path: `${OUT}/14-onboarding-step3-canvas.png` }); log('📸 14-onboarding-step3-canvas');
  check((await g.getByText('第三步：点击打开「花花画布」').count()) > 0, '新手引导第 3 步是「花花画布」');
  await g.getByText(/代我点击/).first().click();
  await waitCanvas(g);
  await g.screenshot({ path: `${OUT}/15-onboarding-opened-canvas.png` }); log('📸 15-onboarding-opened-canvas');

  log('pageErrors', JSON.stringify(pageErrors.slice(0, 5)));
  await browser.close();
})().catch(e => { console.error('FATAL', e); process.exit(2); });
