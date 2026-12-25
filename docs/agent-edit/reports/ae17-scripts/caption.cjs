// 第 3 条走查：字幕出现的时刻对开口时刻，预览和成片分别量；再走一遍整体提前 / 延后。
// 用法 node caption.cjs <cut-engine> <界面 dist> <onset-media.py 的输出目录> <识别给的时间晚多少毫秒> [截图目录]
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L, { execFileSync } = require('child_process');
const [bin, ui, dir, late = 0, shots] = process.argv.slice(2), truth = JSON.parse(L.fs.readFileSync(dir + '/truth.json')).slice(0, 6), END = truth[5] + 1.2;
const say = (name, d) => console.log(`${name}：平均 ${(d.reduce((a, b) => a + b) / d.length).toFixed(0)}，最晚 ${Math.max(...d).toFixed(0)} 毫秒，晚于开口的 ${d.filter((x) => x > 1).length}/${d.length} 句  [${d.map((x) => x.toFixed(0)).join(' ')}]`);
(async () => {
  const out = L.tmp('hh-cap-'), e = await L.engine(bin, ui, out + '/data'), b = await L.browser(), errs = [];
  const made = await e.api('POST', '/projects', { name: '字幕', ratio: '16:9' }), id = (made.project || made).id, get = async () => (await e.api('GET', '/projects/' + id)).project;
  const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [dir + '/onset.mp4'] });
  await e.api('POST', `/projects/${id}/open`);
  await e.mcp('add_clip', { mediaId: imported[0].id, durationUs: Math.round(END * US) });
  const r = await e.mcp('set_captions', { cues: truth.map((t, i) => ({ startUs: Math.round(t * US) + late * 1000, durationUs: 900000, text: '第' + '一二三四五六'[i] + '句 口口口口' })), replace: true });
  const track = (p) => p.tracks.find((t) => t.name === '字幕');
  say('写进时间线', track(await get()).clips.map((c, i) => (c.startUs / US - truth[i]) * 1000));
  const page = await L.page(b, e, { width: 1280, height: 720 }, errs, () => { window.__els = []; const mk = document.createElement.bind(document); document.createElement = (t, o) => { const el = mk(t, o); if (t === 'video' || t === 'audio') window.__els.push(el); return el; }; });
  if (await page.locator('.tl-heads').count() === 0) await page.getByText('字幕', { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1200);
  await page.keyboard.press('Home'); await page.keyboard.press('Space');
  const seen = await page.evaluate((ms) => new Promise((ok) => { // 画布下方出现白字的那一帧，声音正播到哪里
    const cv = document.querySelector('.stagebox canvas'), s = document.createElement('canvas'); s.width = 160; s.height = 90; const g = s.getContext('2d', { willReadFrequently: true }), out = []; let on = false; const t0 = performance.now();
    const tick = () => { g.drawImage(cv, 0, 0, 160, 90); const d = g.getImageData(0, 45, 160, 45).data; let n = 0; for (let i = 0; i < d.length; i += 4) if (d[i] > 170 && d[i + 1] > 170) n++; const now = n > 6; if (now && !on) { const v = window.__els.find((x) => x.src && !x.paused); if (v) out.push(v.currentTime); } on = now; performance.now() - t0 < ms ? requestAnimationFrame(tick) : ok(out); }; tick();
  }), END * 1000 + 300);
  say('预览里看到', seen.slice(0, 6).map((t, i) => (t - truth[i]) * 1000));
  const j = await e.api('POST', '/exports', { projectId: id, options: { dir: out, format: 'mp4', resolution: '480', name: 'a' } }), jid = (j.job || j).id; let file;
  for (; !file;) { const x = (await e.api('GET', '/exports')).jobs.find((v) => v.id === jid); if (x.status === 'done') file = x.output; if (x.status === 'failed') throw Error(x.error); await sleep(300); }
  const raw = execFileSync('ffmpeg', ['-v', 'error', '-i', file, '-vf', 'crop=iw:ih/2:0:ih/2,scale=160:45,format=gray', '-f', 'rawvideo', '-'], { maxBuffer: 1e9 }), F = 160 * 45, first = []; let on = false;
  for (let f = 0; f * F < raw.length; f++) { let n = 0; for (let k = 0; k < F; k++) if (raw[f * F + k] > 170) n++; const now = n > 6; if (now && !on) first.push(f / 25); on = now; }
  say('成片里看到', first.slice(0, 6).map((t, i) => (t - truth[i]) * 1000));
  // 整体提前 / 延后
  const box = page.locator('.cap-shift');
  if (shots !== undefined) {
    const at = async () => track(await get()).clips.map((c) => c.startUs), a0 = await at();
    await page.keyboard.press('Space'); const cv = await page.locator('.timeline canvas').boundingBox(), row = await page.locator('.tl-head').filter({ has: page.locator('b', { hasText: /^字幕$/ }) }).boundingBox(), px = Number(await page.evaluate(() => 0)) || 0;
    // 找到第二条的位置：从左往右点，直到右侧出现「时间微调」
    for (let x = 4; x < cv.width && !(await box.count()); x += 14) { await page.mouse.click(cv.x + x, row.y + 22); await sleep(40); }
    await box.scrollIntoViewIfNeeded(); await box.getByRole('radio', { name: /整条轨/ }).or(box.getByText(/整条轨/)).first().click(); await box.getByRole('button', { name: '提前' }).click(); await sleep(400);
    const a1 = await at(); if (!a1.every((v, i) => a0[i] - v === 100000)) throw Error('整条提前不对 ' + a0 + ' → ' + a1);
    await box.getByText('帧', { exact: true }).click(); await box.getByLabel('移动多少').fill('5'); await box.getByRole('button', { name: '延后' }).click(); await sleep(400);
    const a2 = await at(); if (!a2.every((v, i) => v - a1[i] === 200000)) throw Error('按帧延后不对 ' + a1 + ' → ' + a2);
    await page.screenshot({ path: `${shots}/ae17-4-1280.jpg`, type: 'jpeg', quality: 80 });
    await page.keyboard.press('Control+z'); await sleep(300); await page.keyboard.press('Control+z'); await sleep(400); if ((await at()).join() !== a0.join()) throw Error('撤销不对');
    console.log('整体提前 100 毫秒、延后 5 帧、各一步撤销：通过');
  }
  await b.close(); await e.stop(); if (errs.length) { console.log('页面报错', errs); process.exit(1); }
})().catch((x) => { console.error(x); process.exit(1); });
