#!/usr/bin/env node
// HC-27：助手形象换成花花小猫。浅色、深色、收起后的最小尺寸、面板、设置各截图，并确认没有请求过蓝发小人的文件。
// 用法：BASE=http://127.0.0.1:18790 node apps/huahua-canvas-ui/e2e/hc27-cat-e2e.cjs <截图目录>
const L = require('./hc27-lib.cjs');
(async () => {
  const tok = await L.token(L.USER);
  const browser = await L.chromium.launch();
  const doll = new Set(); const errors = [];
  const open = async (theme, prefs) => {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: 'zh-CN' });
    await ctx.addInitScript(([t, saved]) => {
      if (sessionStorage.getItem('hc27')) return; sessionStorage.setItem('hc27', '1');
      for (const k of ['yingce:theme_store', 'yingce:canvas-theme']) localStorage.setItem(k, JSON.stringify({ state: { theme: t }, version: 0 }));
      if (saved) localStorage.setItem('canvas:personal-appearance', saved);
    }, [theme, prefs || '']);
    const p = await ctx.newPage();
    p.on('pageerror', (e) => errors.push(e.message));
    p.on('request', (r) => { const m = /\/doll\/(.+)$/.exec(r.url()); if (m) doll.add(m[1]); });
    await p.goto(`${L.BASE}/yingce-canvas/canvas?hh_token=${encodeURIComponent(tok)}`);
    await p.getByRole('button', { name: '新建画布' }).first().click();
    await p.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 40000 });
    const tip = p.getByText('先选择创作模型');
    await tip.waitFor({ timeout: 4000 }).then(async () => { await p.mouse.click(1389, 783); await tip.waitFor({ state: 'detached', timeout: 4000 }); }).catch(() => {});
    return { ctx, p, launcher: p.locator('.canvas-agent-launcher') };
  };
  const clip = async (p, name, w = 340, h = 260) => { await p.screenshot({ path: `${L.OUT}/${name}.png`, clip: { x: 1440 - w, y: 900 - h, width: w, height: h } }); L.log('📸', name); };
  const catShown = (el) => el.evaluate((n) => [...n.querySelectorAll('img')].some((i) => i.src.includes('/yingce-canvas/doll/presets/huahua-cat.webp') && i.naturalWidth === 256));

  for (const theme of ['light', 'dark']) {
    const { ctx, p, launcher } = await open(theme);
    const name = theme === 'light' ? '浅色' : '深色';
    await launcher.locator('img').waitFor(); await p.waitForTimeout(600);
    L.check((await p.evaluate(() => document.documentElement.classList.contains('dark'))) === (theme === 'dark'), `${name}主题已生效`);
    L.check(await catShown(launcher) && !(await launcher.locator('video').count()), `${name}：没改过形象的账号，右下角直接是花花小猫，没有视频`);
    L.check((await launcher.locator('img').evaluate((n) => getComputedStyle(n).animationName)) === 'canvas-agent-image-breathe', `${name}：沿用已有的呼吸动画`);
    await L.shot(p, `cat-01-${theme}-canvas`); await clip(p, `cat-02-${theme}-launcher`);
    await launcher.hover({ force: true });
    await p.getByRole('button', { name: /^收起.*形象$/ }).click(); await p.waitForTimeout(600);
    const box = await launcher.boundingBox();
    L.check(await catShown(launcher) && Math.round(box.width) === 48, `${name}：收起到最小 ${Math.round(box.width)}px 仍是小猫`);
    await p.mouse.move(700, 300); await clip(p, `cat-03-${theme}-min`, 200, 140);
    await launcher.click(); await p.locator('.agent-welcome').waitFor(); await p.waitForTimeout(900);
    L.check(await catShown(p.locator('.agent-welcome')) && await catShown(p.locator('.agent-panel-mark')), `${name}：助手面板标题和欢迎页都是小猫`);
    await L.shot(p, `cat-04-${theme}-panel`);
    if (theme === 'light') {
      await p.getByRole('button', { name: '更多', exact: true }).click(); await p.getByText('Agent 设置', { exact: true }).click(); await p.waitForTimeout(500);
      await p.getByRole('button', { name: /^助手形象/ }).click(); await p.waitForTimeout(700);
      const cards = p.locator('button[aria-pressed]').filter({ has: p.locator('img[src*="/doll/presets/"]') });
      L.check(await cards.count() === 5 && (await cards.first().innerText()).includes('花花小猫') && (await cards.first().getAttribute('aria-pressed')) === 'true', `可选形象 ${await cards.count()} 个，花花小猫排第一并默认选中`);
      await L.shot(p, 'cat-05-settings');
      await cards.filter({ hasText: '小绿机器人' }).click(); await p.waitForTimeout(300);
      L.check((await cards.filter({ hasText: '小绿机器人' }).getAttribute('aria-pressed')) === 'true', '还能换成别的形象');
      await cards.first().click();
    }
    await ctx.close();
  }
  // 以前选过的不动；上游「默认小人」只剩视频，换成同一角色的静态形象。
  const userId = await (async () => { const { ctx, p } = await open('light'); const id = await p.evaluate(async () => { const j = await (await fetch('/yingce-canvas/api/auth/session')).json(); return j?.data?.user?.id || ''; }); await ctx.close(); return id; })();
  for (const [avatar, file, label] of [['preset:whitefox', 'whitefox', '选过白狐的'], ['classic', 'bluefox', '选过上游默认小人的']]) {
    const { ctx, p, launcher } = await open('light', JSON.stringify({ state: { byUser: { [userId]: { skinId: '', avatar } } }, version: 0 }));
    await launcher.locator('img').waitFor(); 
    L.check((await launcher.locator('img').getAttribute('src')).includes(`/presets/${file}.webp`), `${label}升级后显示 ${file}`);
    await ctx.close();
  }
  L.log('请求过的形象文件', [...doll].sort().join(', '));
  L.check(![...doll].some((f) => /mascot-|avatar\.json/.test(f)), '全程没有请求蓝发小人的视频、占位图和清单');
  for (const f of ['mascot-idle.mp4', 'mascot-idle.webp', 'avatar.json']) {
    const r = await fetch(`${L.BASE}/yingce-canvas/doll/${f}`);
    L.check(!/video|webp|json/.test(r.headers.get('content-type') || ''), `产物里没有 ${f}（${r.status} ${r.headers.get('content-type')}）`);
  }
  L.check(!errors.length, `页面报错 ${errors.length} 个 ${errors.slice(0, 2).join(' | ')}`);
  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
