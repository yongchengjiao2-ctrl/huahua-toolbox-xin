// 六个画面截图：深浅色 × 两种窗口。前五个用剪辑界面 + sound-mock，后台另截。用法 VW= VH= node looks.cjs <cut-engine> <dist> <素材目录> <截图目录> <sound-mock>
const L = require('../../../../apps/huahua-cut-ui/scripts/sound-walk-lib.cjs');
(async () => {
  const w = await L(...process.argv.slice(2, 7)), { c, wait, mock } = w, go = () => c.locator('.snd-pay .snd-go').first();
  const shot = async (n) => { await w.shot(n + '-深'); await c.evaluate(() => document.querySelectorAll('.hh-dark').forEach((e) => e.classList.replace('hh-dark', 'hh-light'))); await wait(500); await w.shot(n + '-浅'); const cut = await c.evaluate(() => { const out = []; for (const e of document.querySelectorAll('.sndp *, .sfx-panel *')) { const s = getComputedStyle(e); if (e.scrollWidth > e.clientWidth + 2 && s.overflowX !== 'visible' && s.overflowX !== 'auto' && s.overflowX !== 'scroll' && s.textOverflow !== 'ellipsis' && e.clientWidth) out.push(e.className + ':' + e.innerText?.slice(0, 20)); } return out; }); if (cut.length) console.log(n, '被截断', cut); await c.evaluate(() => document.querySelectorAll('.hh-light').forEach((e) => e.classList.replace('hh-light', 'hh-dark'))); await wait(300); };
  await mock({ generateMs: 1000, splitMs: 9000 }); await w.api('POST', '/api/cut/music/bind', { path: w.M + '/库' });
  await w.make('雨夜 第 3 集'); await w.open(); await w.audio(); await w.clip(12); await c.waitForFunction(() => /\d/.test(document.querySelector('[data-total]')?.innerText || '')); await wait(900); await shot('1报价');
  await go().click(); await c.locator('.snd-bars').waitFor({ timeout: 40000 }); await shot('2生成中'); await c.locator('.snd-res').waitFor({ timeout: 40000 }); await wait(900); await shot('3完成');
  await w.audio('拆分声音'); await w.clip(20); await wait(1200); await shot('4拆分'); await w.audio('本机库'); await wait(1500); await c.getByText('雨夜 街道 远处车流').first().click().catch((e) => console.log(e.message.split('\n')[0])); await wait(900); await shot('5音效库');
  await w.done();
})().catch((e) => { console.log('✗', e.message); process.exit(1); });
