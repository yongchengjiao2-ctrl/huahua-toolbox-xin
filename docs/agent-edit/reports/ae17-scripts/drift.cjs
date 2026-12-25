// 预览里两路声音错开多少。用法 node drift.cjs <cut-engine> <界面 dist> <带人声的视频>
// 第 4 个参数 slow 毫秒：视频起播额外慢这么多（模拟读盘、硬解慢的电脑）；第 5 个参数是片段速度。
// 同一素材在画面轨和声音轨各放一份（故意都打开声音），播放中逐帧比较两个媒体元素播到哪里。
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L;
const [bin, ui, file, slow = 0, rate = 1] = process.argv.slice(2);
const pct = (a, q) => a.length ? a.slice().sort((x, y) => x - y)[Math.min(a.length - 1, Math.floor(a.length * q))] : NaN;
(async () => {
  const e = await L.engine(bin, ui, L.tmp('hh-drift-')), b = await L.browser(), errs = [];
  for (const speed of [+rate]) {
    const made = await e.api('POST', '/projects', { name: '错开' + speed, ratio: '16:9' }), id = (made.project || made).id;
    const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] }), mediaId = imported[0].id;
    // 切成 5 段，每段入点跳开，模拟剪过的口播
    const seg = 5 * US, ops = []; for (let i = 0; i < 5; i++) ops.push({ type: 'add_clip', args: { mediaId, inUs: i * 5.4 * US, durationUs: seg } });
    for (let i = 0; i < 5; i++) ops.push({ type: 'add_clip', args: { mediaId, inUs: i * 5.4 * US, durationUs: seg, startUs: i * seg, asAudio: true } });
    let p = (await e.api('POST', `/projects/${id}/ops`, { ops })).project;
    const clips = p.tracks.flatMap((t) => t.clips);
    if (speed !== 1) p = (await e.api('POST', `/projects/${id}/ops`, { ops: clips.map((c) => ({ type: 'set_clip', args: { clipId: c.id, patch: { speed } } })) })).project;
    p = (await e.api('GET', '/projects/' + id)).project;
    if (speed !== 1) await e.api('POST', `/projects/${id}/ops`, { ops: p.tracks.find((t) => t.kind === 'audio').clips.map((c, i) => ({ type: 'move_clip', args: { clipId: c.id, startUs: Math.round(i * seg / speed) } })) });
    await e.api('POST', `/projects/${id}/ops`, { ops: p.tracks.find((t) => t.main).clips.map((c) => ({ type: 'set_clip', args: { clipId: c.id, patch: { volume: 1 } } })) });
    const page = await L.page(b, e, { width: 1280, height: 720 }, errs, `(${(slow) => {
      const play = HTMLMediaElement.prototype.play;
      if (slow) HTMLMediaElement.prototype.play = function () { if (this.tagName !== 'VIDEO') return play.call(this); if (!this.__wait) this.__wait = setTimeout(() => { this.__wait = 0; play.call(this)?.catch(() => 0); }, slow); return Promise.resolve(); };
      const pause = HTMLMediaElement.prototype.pause; HTMLMediaElement.prototype.pause = function () { clearTimeout(this.__wait); this.__wait = 0; return pause.call(this); };
      window.__els = []; window.__jumps = 0; const mk = document.createElement.bind(document);
      document.createElement = (n, o) => { const el = mk(n, o); if (n === 'video' || n === 'audio') { window.__els.push(el); el.addEventListener('seeking', () => { if (!el.paused) window.__jumps++; }); } return el; };
    }})(${+slow})`);
    await page.getByText('错开' + speed, { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1500);
    const jumpTo = async (f) => { const r = await page.locator('.timeline canvas').boundingBox(); await page.mouse.click(r.x + r.width * f, r.y + 10); };
    const run = (ms) => page.evaluate((ms) => new Promise((ok) => {
      const out = [], t0 = performance.now(); window.__jumps = 0;
      const tick = () => {
        const on = window.__els.filter((x) => x.src && !x.paused && !x.seeking && x.readyState > 2 && !x.muted), v = on.filter((x) => x.tagName === 'VIDEO'), a = on.filter((x) => x.tagName === 'AUDIO');
        if (v.length === 1 && a.length === 1) out.push([performance.now() - t0, Math.abs(v[0].currentTime - a[0].currentTime) / v[0].playbackRate * 1000]);
        performance.now() - t0 < ms ? requestAnimationFrame(tick) : ok({ out, jumps: window.__jumps });
      }; tick();
    }), ms);
    const all = []; let jumps = 0;
    await jumpTo(0.02); await page.keyboard.press('Space');
    let r = await run(9000); all.push(...r.out); jumps += r.jumps;
    for (const f of [0.1, 0.25, 0.05]) { await jumpTo(f); await sleep(150); await page.keyboard.press('Space'); r = await run(4000); all.push(...r.out); jumps += r.jumps; await page.keyboard.press('Space'); await sleep(150); }
    const d = all.map((x) => x[1]);
    console.log(JSON.stringify({ 视频起播慢: +slow, 速度: speed, 帧数: d.length, 错开毫秒: { 中位: +pct(d, .5).toFixed(1), '95%': +pct(d, .95).toFixed(1), 最大: +Math.max(...d).toFixed(1) }, 超过30毫秒的帧占比: +(d.filter((x) => x > 30).length / d.length * 100).toFixed(1) + '%', 播放中跳转次数: jumps }));
    await page.context().close();
  }
  await b.close(); await e.stop(); if (errs.length) { console.log('页面报错', errs); process.exit(1); }
})().catch((x) => { console.error(x); process.exit(1); });
