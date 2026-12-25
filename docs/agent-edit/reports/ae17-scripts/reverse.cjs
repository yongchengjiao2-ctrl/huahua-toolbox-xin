// 第 2 条走查：倒放预览流不流畅。用法 node reverse.cjs <cut-engine> <界面 dist> <带人声的视频> [截图目录]；旧版也能跑，只比数字
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L;
const [bin, ui, file, shots] = process.argv.slice(2);
(async () => {
  const e = await L.engine(bin, ui, L.tmp('hh-rev-')), b = await L.browser(), errs = [];
  for (const vp of [{ width: 1600, height: 1000 }, { width: 1280, height: 720 }]) {
    const made = await e.api('POST', '/projects', { name: '倒放' + vp.width, ratio: '16:9' }), id = (made.project || made).id, get = async () => (await e.api('GET', '/projects/' + id)).project;
    const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] });
    const r = await e.api('POST', `/projects/${id}/ops`, { ops: [{ type: 'add_clip', args: { mediaId: imported[0].id, inUs: 2 * US, durationUs: 12 * US } }] }), { id: clip, durationUs: long } = r.project.tracks.find((t) => t.main).clips[0];
    // 素材不够长时片段会提前播完，播完以后没声音不算断声：只量到片段结尾前 0.4 秒，最多 6 秒
    const span = Math.min(6000, long / 1000 - 1000); if (span < 3000) throw Error('素材太短，至少要 6 秒');
    await e.api('POST', `/projects/${id}/ops`, { ops: [{ type: 'detach_audio', args: { clipId: clip } }] }); await e.api('POST', `/projects/${id}/open`);
    const page = await L.page(b, e, vp, errs, () => { window.__els = []; const mk = document.createElement.bind(document); document.createElement = (t, o) => { const el = mk(t, o); if (t === 'video' || t === 'audio') window.__els.push(el); return el; }; });
    if (await page.locator('.tl-heads').count() === 0) await page.getByText('倒放' + vp.width, { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1000);
    const cv = await page.locator('.timeline canvas').boundingBox(), row = await page.locator('.tl-head').filter({ has: page.locator('b', { hasText: /^V1$/ }) }).boundingBox();
    await page.mouse.click(cv.x + 200, row.y + 25); await page.getByRole('button', { name: '更多时间线操作' }).click(); await page.getByRole('menuitem', { name: '倒放' }).click();
    const say = page.locator('.rev-say'); let shown = false; const t0 = Date.now(); for (let i = 0; i < 20 && !shown; i++) { shown = await say.count() > 0; await sleep(50); }
    if (shown) { if (shots) await page.screenshot({ path: `${shots}/ae17-3-${vp.width}.jpg`, type: 'jpeg', quality: 80 }); await say.waitFor({ state: 'detached', timeout: 60000 }); }
    const took = Date.now() - t0, p = await get(), sounds = p.tracks.filter((t) => t.kind === 'audio').flatMap((t) => t.clips);
    await page.keyboard.press('Home'); await sleep(600); await page.keyboard.press('Space'); await sleep(600);
    const m = await page.evaluate((span) => new Promise((ok) => {
      const cv = document.querySelector('.stagebox canvas'), s = document.createElement('canvas'); s.width = 64; s.height = 36; const g = s.getContext('2d', { willReadFrequently: true });
      let last = '', frames = 0, gap = 0, at = performance.now(); const t0 = at, drift = []; let play = 0, n = 0;
      const tick = () => {
        g.drawImage(cv, 0, 0, 64, 36); const k = g.getImageData(0, 0, 64, 36).data.join(); const now = performance.now();
        if (k !== last) { last = k; frames++; gap = Math.max(gap, now - at); at = now; }
        const a = window.__els.filter((x) => x.src && x.tagName === 'AUDIO' && !x.paused && !x.muted && x.volume > 0), v = window.__els.filter((x) => x.src && x.tagName === 'VIDEO' && !x.paused); n++; if (a.length) play++;
        if (a.length && v.length) drift.push(Math.abs(a[0].currentTime - v[0].currentTime) * 1000);
        now - t0 < span ? requestAnimationFrame(tick) : ok({ 每秒画面: +(frames / span * 1000).toFixed(1), 最长停顿毫秒: Math.round(gap), 有声音的时间: Math.round(play / n * 100) + '%', 音画最大错开毫秒: drift.length ? Math.round(drift.sort((x, y) => x - y)[Math.floor(drift.length * .98)]) : null });
      }; tick();
    }), span);
    await page.keyboard.press('Space');
    console.log(`${vp.width}×${vp.height}`, JSON.stringify({ 量了几秒: +(span / 1000).toFixed(1), 提示: shown, 准备毫秒: shown ? took : 0, 分离的原声也倒放: sounds.every((c) => c.reversed), ...m }));
    if (bin && shown && (m.每秒画面 < 20 || !sounds.every((c) => c.reversed) || parseInt(m.有声音的时间) < 95)) throw Error('没过');
    await page.context().close();
  }
  await b.close(); await e.stop(); if (errs.length) { console.log('页面报错', errs); process.exit(1); }
})().catch((x) => { console.error(x); process.exit(1); });
