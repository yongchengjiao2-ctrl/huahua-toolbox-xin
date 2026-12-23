const { chromium } = require('playwright');
// 用法：先 npm run dev，再 node scripts/preview-check.cjs [截图输出目录]
// 依赖容器里预装的 Playwright；检查键盘交互、浮层、焦点环和 1440/925/390 三种宽度的横向溢出
const out = process.argv[2] || require('node:os').tmpdir();
const BASE = process.env.HH_PREVIEW_URL || 'http://127.0.0.1:5190/';
const assert = (c, m) => { if (!c) { console.log('FAIL', m); process.exitCode = 1; } else console.log('ok  ', m); };
(async () => {
  const b = await chromium.launch();
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1 });
  const errs = [];
  p.on('pageerror', e => errs.push(e.message));
  p.on('console', m => { if (m.type() === 'error') errs.push(m.text()); });
  await p.goto(BASE + '?theme=dark', { waitUntil: 'networkidle' });
  await p.evaluate(() => document.fonts.ready);
  const D = p.locator('#dark');

  // Seg 方向键
  const seg = D.getByRole('radiogroup', { name: '作用范围' });
  await seg.getByRole('radio', { name: '入出点' }).focus();
  await p.keyboard.press('ArrowRight');
  assert(await seg.getByRole('radio', { name: '全片' }).getAttribute('aria-checked') === 'true', 'Seg ArrowRight 选中下一项');
  assert(await p.evaluate(() => document.activeElement.textContent) === '全片', 'Seg 焦点跟随');
  const seg2 = D.getByRole('radiogroup', { name: '订单状态' });
  await seg2.getByRole('radio', { name: /已退款/ }).click();
  await p.keyboard.press('ArrowRight');
  assert(await seg2.getByRole('radio', { name: '全部' }).getAttribute('aria-checked') === 'true', 'Seg 跳过禁用项并循环');

  // Tabs
  const tab = D.getByRole('tab', { name: /AI 助手/ });
  await tab.focus();
  await p.keyboard.press('ArrowRight');
  assert(await D.getByRole('tab', { name: /剪辑方案/ }).getAttribute('aria-selected') === 'true', 'Tabs ArrowRight');
  await p.keyboard.press('Home');
  assert(await D.getByRole('tab', { name: '属性' }).getAttribute('aria-selected') === 'true', 'Tabs Home');

  // Table 行选中（键盘）
  const row = D.getByRole('row', { name: /HH2612220847/ });
  await row.focus(); await p.keyboard.press('Enter');
  assert(await row.getAttribute('aria-selected') === 'true', 'Table 回车选中行');

  // Select 键盘
  const sel = D.getByRole('combobox', { name: '渠道', exact: true });
  await sel.focus(); await p.keyboard.press('ArrowDown');
  assert(await sel.getAttribute('aria-expanded') === 'true', 'Select ArrowDown 打开');
  await p.keyboard.press('ArrowDown'); await p.keyboard.press('ArrowDown');
  await p.screenshot({ path: out + '/ui01-select-open-dark.png' });
  await p.keyboard.press('Enter');
  assert((await sel.textContent()).includes('支付宝'), 'Select 回车选择「支付宝」');
  assert(await p.evaluate(() => document.activeElement.getAttribute('role')) === 'combobox', 'Select 选择后焦点回到触发器');
  await sel.click(); await p.keyboard.press('Escape');
  assert(await sel.getAttribute('aria-expanded') === 'false', 'Select Esc 关闭');

  // Field 里的 Select 禁用项
  // DateRange 弹出 + 键盘选择
  const dr = D.getByRole('button', { name: '下单日期' });
  await dr.click();
  const cal = p.locator('.hh-pop .hh-cal');
  assert(await cal.isVisible(), 'DateRange 打开日历');
  await p.waitForTimeout(100);
  assert(await p.evaluate(() => document.activeElement.dataset.date) === '2026-12-22', 'DateRange 焦点落在结束日期');
  await p.screenshot({ path: out + '/ui01-daterange-open-dark.png' });
  await p.keyboard.press('ArrowLeft'); await p.keyboard.press('ArrowLeft'); await p.keyboard.press('Enter');
  await p.keyboard.press('ArrowRight'); await p.keyboard.press('ArrowRight'); await p.keyboard.press('Enter');
  assert((await dr.textContent()).includes('2026/12/20 – 12/22'), 'DateRange 键盘选范围 12/20–12/22：' + (await dr.textContent()));
  await dr.click();
  await p.locator('.hh-pop .hh-cal__preset', { hasText: '近 30 天' }).click();
  assert((await dr.textContent()).includes('2026/11/23 – 12/22'), 'DateRange 快捷范围「近 30 天」');

  // Menu 键盘
  const mbtn = D.getByRole('button', { name: '点我打开菜单' });
  await mbtn.focus(); await p.keyboard.press('ArrowDown'); await p.waitForTimeout(60);
  assert(await p.evaluate(() => document.activeElement.getAttribute('role')) === 'menuitemcheckbox', 'Menu ArrowDown 打开并聚焦首项');
  await p.keyboard.press('ArrowDown');
  assert((await p.evaluate(() => document.activeElement.textContent)).includes('按金额排序'), 'Menu 方向键移动');
  await p.keyboard.press('Escape');
  assert(await mbtn.getAttribute('aria-expanded') === 'false', 'Menu Esc 关闭');
  assert(await p.evaluate(() => document.activeElement.textContent) === '点我打开菜单', 'Menu 关闭后焦点回到触发按钮');

  // Switch / Checkbox 键盘
  const sw = D.getByRole('switch').nth(1);
  await sw.focus(); await p.keyboard.press('Space');
  assert(await sw.getAttribute('aria-checked') === 'true', 'Switch 空格切换');

  // Drawer 真实打开：焦点困住 + Esc
  await D.getByRole('button', { name: '打开抽屉' }).click();
  const dlg = p.locator('.hh-portal [role=dialog]');
  assert(await dlg.isVisible(), 'Drawer 打开（portal，带外观类）');
  assert(await p.locator('.hh-portal.hh-dark .hh-drawer').count() === 1, 'Drawer portal 继承深色外观');
  for (let i = 0; i < 6; i++) await p.keyboard.press('Tab');
  assert(await p.evaluate(() => !!document.activeElement.closest('.hh-drawer')), 'Drawer Tab 焦点不跑出抽屉');
  await p.screenshot({ path: out + '/ui01-drawer-open-dark.png' });
  await p.keyboard.press('Escape');
  assert(await dlg.count() === 0, 'Drawer Esc 关闭');

  // CommandPalette Ctrl K
  await p.keyboard.press('Control+k');
  const pal = p.locator('.hh-portal .hh-palette');
  assert(await pal.isVisible(), 'Ctrl K 打开全局搜索');
  await p.keyboard.type('价格');
  assert(await p.locator('.hh-portal .hh-palette__item').count() === 1, '输入过滤结果');
  await p.keyboard.press('Backspace'); await p.keyboard.press('Backspace');
  await p.keyboard.type('hh26');
  await p.screenshot({ path: out + '/ui01-palette-open-dark.png' });
  await p.keyboard.press('Escape');
  assert(await pal.count() === 0, 'Esc 关闭全局搜索');

  // Toast
  await D.getByRole('button', { name: '弹出提示' }).click();
  assert(await p.locator('.hh-toaster .hh-toast').count() === 1, 'Toast 出现');

  // Tooltip 聚焦显示
  await D.getByRole('button', { name: '悬停看提示' }).focus();
  assert(await p.locator('.hh-portal [role=tooltip]').count() === 1, 'Tooltip 聚焦时显示');

  // 焦点环
  await D.getByRole('button', { name: '新建项目' }).focus();
  await p.keyboard.press('Shift+Tab'); await p.keyboard.press('Tab'); await p.waitForTimeout(300);
  const ring = await p.evaluate(() => getComputedStyle(document.activeElement).boxShadow);
  assert(ring.includes('rgb(106, 169, 255) 0px 0px 0px 2px'), '键盘焦点环为蓝色 2px：' + ring.slice(0, 60));

  // 宽度检查
  for (const w of [1440, 925, 390]) {
    await p.setViewportSize({ width: w, height: 1000 });
    await p.goto(BASE, { waitUntil: 'networkidle' });
    const sw2 = await p.evaluate(() => document.documentElement.scrollWidth);
    assert(sw2 <= w, `宽度 ${w}px 无横向溢出（scrollWidth=${sw2}）`);
    if (w === 390) await p.screenshot({ path: out + '/ui01-preview-390.png' });
  }
  assert(errs.length === 0, '控制台无错误 ' + errs.join(' | '));
  await b.close();
})();
