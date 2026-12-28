// 「只听」提醒和其他提醒放在一起的样子，点「全部打开」后消失。用法 node solo.cjs <工作目录> <端口> <截图目录>
const { start, make } = require('./lib.cjs'), [, , W, PORT, OUT] = process.argv; require('fs').mkdirSync(OUT, { recursive: true });
(async () => {
  const { b, c, api, open, errs } = await start(W, PORT, 1280, 720, 2), { id, ops, P } = await make(api, W, '16:9', '只听走查'); const main = (await P()).tracks.find((t) => t.main); await ops(['set_track', { trackId: main.id, solo: true, patch: { solo: true } }]); console.log('独奏', (await P()).tracks.find((t) => t.main).solo);
  await open(id); await c.keyboard.press('Control+e'); const d = c.locator('.export-dialog'); await d.waitFor(); await c.waitForTimeout(2500); await d.getByRole('radio', { name: '9:16', exact: true }).click(); await c.waitForTimeout(900); await d.screenshot({ path: OUT + '/只听.png' });
  const f = await d.evaluate((e) => { const b = e.querySelector('.hh-dialog__body'), r = e.querySelector('.hh-dialog__foot').getBoundingClientRect(); return { 滚动: b.scrollHeight - b.clientHeight, 按钮在屏内: r.bottom <= innerHeight }; }); console.log(JSON.stringify(f));
  for (const k of ['MP3', 'WAV', '剪映草稿', 'MP4']) { const r = d.getByRole('radio', { name: k, exact: true }); await r.click(); await c.waitForTimeout(500); const on = await d.locator('.ex-solo').count(); console.log(k, '有「只听」提醒', on === 1); if (on !== 1) process.exitCode = 1; if (k === 'WAV') await d.screenshot({ path: OUT + '/只听-WAV.png' }); }
  await d.getByRole('button', { name: '全部打开' }).click(); await c.waitForTimeout(700); const gone = !(await d.locator('.ex-solo').count()); console.log('全部打开后提醒消失', gone, '页面报错', errs.length); await b.close(); process.exit(!process.exitCode && gone && f.按钮在屏内 && !errs.length ? 0 : 1);
})().catch((e) => { console.error(e); process.exit(1); });
