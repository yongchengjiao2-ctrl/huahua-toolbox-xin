// 六种比例 × 三种处理：导出 MP4 和剪映草稿，同时存下导出页的预览，交给 check.py 比对。用法 node matrix.cjs <工作目录> <端口> <输出目录> <工程画幅> [mp4|jy]，两种可以分开跑
const { start, make, run, US } = require('./lib.cjs'), fs = require('fs'); const [, , W, PORT, OUT, RATIO = '16:9', PART] = process.argv; fs.mkdirSync(OUT, { recursive: true });
(async () => {
  const { b, c, api, open, errs } = await start(W, PORT, 1600, 1000, 2); const { id, P } = await make(api, W, RATIO, '矩阵' + RATIO.replace(':', '比')); await open(id); const before = JSON.stringify((await P()).tracks), out = fs.realpathSync(OUT);
  const combos = ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'].flatMap((ratio) => [['crop'], ['contain', 'black'], ['contain', 'blur']].map(([fit, fill]) => ({ ratio, fit, fill }))).filter((o) => o.ratio !== RATIO);
  // 先存预览：播放头停在 4.2 秒
  const r = await c.locator('.tl-scroll canvas').boundingBox(), px = Math.exp(+(await c.locator('.tl-zoom input').inputValue())); await c.mouse.click(r.x + 8 + 4.2 * px, r.y + 9); await c.keyboard.press('Control+e'); const d = c.locator('.export-dialog'); await d.waitFor();
  const pick = (g, v) => d.getByRole('radiogroup', { name: g, exact: true }).getByRole('radio', { name: v, exact: true }).click(); const name = (o) => [o.ratio.replace(':', 'x'), o.fit, o.fill].filter(Boolean).join('-');
  for (const o of combos) { await pick('画面比例', o.ratio); await pick('画面处理', o.fit === 'crop' ? '裁切填满' : '完整显示'); if (o.fill) await pick('空白处', o.fill === 'blur' ? '模糊背景' : '黑色'); await c.waitForTimeout(700); fs.writeFileSync(`${out}/${name(o)}-预览.png`, Buffer.from((await d.locator('canvas').evaluate((e) => e.toDataURL('image/png'))).split(',')[1], 'base64')); }
  const at = await c.locator('.tc').first().innerText(); await d.getByRole('button', { name: '取消' }).click();
  const mp4 = combos.map((o, i) => ({ ...o, name: name(o), dir: out, format: 'mp4', resolution: '720', quality: 'standard', fps: [30, 24, 60][i % 3], startUs: 3 * US, endUs: 5 * US })), jy = combos.map((o, i) => ({ ...o, name: name(o) + '-剪映', dir: out, format: 'jianying', fps: [0, 24, 60][i % 3] }));
  const jobs = []; for (const [k, l] of Object.entries({ mp4, jy })) if (!PART || PART === k) { const r = await run(api, id, l); jobs.push(...r); fs.writeFileSync(`${out}/jobs-${k}.json`, JSON.stringify({ at, jobs: r })); }
  const bad = jobs.filter((j) => j.status !== 'done'); console.log(RATIO, '播放头', at.replace(/\s+/g, ' '), `${jobs.length - bad.length}/${jobs.length} 份导出成功`, bad.map((j) => j.options.name + j.error).join()); console.log('提醒', [...new Set(jobs.flatMap((j) => j.warnings || []))]);
  console.log('工程没有改动', JSON.stringify((await P()).tracks) === before, '页面报错', errs.length); await b.close(); process.exit(bad.length || errs.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
