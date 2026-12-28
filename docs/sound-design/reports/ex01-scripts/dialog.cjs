// 导出弹窗逐个状态截图。用法 node dialog.cjs <工作目录> <端口> <截图目录> [WxH ...]
const { start, make, US } = require('./lib.cjs'); const [, , W, PORT, OUT, ...sizes] = process.argv; require('fs').mkdirSync(OUT, { recursive: true });
(async () => {
  let id, bad = 0;
  for (const s of sizes.length ? sizes : ['1600x1000', '1280x720']) {
    const [vw, vh] = s.split('x').map(Number), { b, c, api, open, errs } = await start(W, PORT, vw, vh, 2);
    await api('PUT', '/api/cut/settings', { splashOff: true }).catch(() => 0); if (!id) id = (await make(api, W)).id; await open(id);
    for (const theme of ['深', '浅']) {
      const r = await c.locator('.tl-scroll canvas').boundingBox(); await c.mouse.click(r.x + 200, r.y + 9); await c.keyboard.press('Control+e'); const d = c.locator('.export-dialog'); await d.waitFor(); await c.waitForTimeout(theme === '深' ? 4000 : 0); if (theme === '浅') await c.evaluate(() => document.querySelectorAll('.hh-dark').forEach((e) => e.classList.replace('hh-dark', 'hh-light'))); await c.waitForTimeout(900);
      const pick = async (g, v) => { await d.getByRole('radiogroup', { name: g, exact: true }).getByRole('radio', { name: v, exact: true }).click(); await c.waitForTimeout(700); };
      const shot = async (n) => {
        await d.screenshot({ path: `${OUT}/${s}-${theme}-${n}.png` });
        const m = await d.evaluate((e) => { const b = e.querySelector('.hh-dialog__body'), f = e.querySelector('.hh-dialog__foot').getBoundingClientRect(); return { over: b.scrollHeight - b.clientHeight, foot: f.bottom <= innerHeight && f.top > 0, wide: [...e.querySelectorAll('.hh-seg,.ex-row,.ex-dir,.ex-notices li')].filter((x) => x.scrollWidth > x.clientWidth + 1 || x.getBoundingClientRect().right > b.getBoundingClientRect().right).length, h: e.offsetHeight }; });
        if (!m.foot || m.wide) bad++; console.log(s, theme, n, JSON.stringify(m));
      };
      await pick('格式', 'MP4'); await pick('画面比例', /^跟随工程/); await pick('帧率', /^跟随工程/); await shot('1跟随工程');
      await pick('画面比例', '9:16'); await pick('画面处理', '裁切填满'); await shot('2竖屏裁切');
      await pick('画面处理', '完整显示'); await pick('空白处', '模糊背景'); await pick('帧率', '60'); await shot('3竖屏完整模糊60帧');
      await pick('画面比例', '1:1'); await pick('空白处', '黑色'); await shot('4方形完整黑色');
      await pick('格式', '剪映草稿'); await shot('5剪映草稿'); await pick('格式', 'WAV'); await shot('6声音');
      await d.getByRole('button', { name: '取消' }).click(); await d.waitFor({ state: 'detached' });
    }
    if (errs.length) { bad++; console.log('页面报错', errs); } await b.close();
  }
  process.exit(bad ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
