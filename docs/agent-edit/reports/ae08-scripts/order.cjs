// 轨道换位前后各导出一次成片和剪映草稿：成片取画面颜色，预览取同一点颜色，证明谁盖住谁变了。用法 node order.cjs W OUT MEDIA
// 蓝（丙）、黄（丁）两条画中画都铺满，中间有一条文字轨；主轨是红（甲）。跑完再用 check-jianying.py W/jy 换位前 换位中 换位后 核对草稿
(async () => {
  const [, , W, out, media] = process.argv; const t = await require(__dirname + '/../ae05-scripts/lib.cjs')(W, out); const { token, C, page, shot, ctx, fs, assert } = t; const US = 1e6; const { execFileSync } = require('child_process');
  try {
    const post = async (p, d) => { const r = await ctx.request.post(C + p, { headers: { 'X-Cut-Token': token }, data: d }); const j = await r.json(); if (!r.ok()) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; };
    fs.mkdirSync(W + '/exp', { recursive: true }); fs.mkdirSync(W + '/jy', { recursive: true });
    const made = await post('/api/cut/projects', { name: '遮挡顺序', ratio: '16:9' }); const id = (made.project || made).id, U = '/api/cut/projects/' + id; await post(U + '/media', { paths: ['甲', '丙', '丁'].map((n) => `${media}/${n}.mp4`) }); await post(U + '/open', {});
    const P = async () => (await t.cut(U)).project; const op = async (type, args) => (await post(U + '/ops', { label: type, ops: [{ type, args }] })).project; const mid = (p, n) => p.media.find((m) => m.name.startsWith(n)).id;
    let p = await P(); await op('add_clip', { mediaId: mid(p, '甲'), startUs: 0 });
    for (const [n, name] of [['丙', '蓝'], ['丁', '黄']]) { const before = new Set((await P()).tracks.map((k) => k.id)); p = await op('add_track', { kind: 'video', name }); const id = p.tracks.find((k) => !before.has(k.id)).id; await op('add_clip', { mediaId: mid(p, n), startUs: 0, trackId: id }); }
    p = await op('add_text', { text: '████████', startUs: 0, durationUs: 6 * US, y: 0, style: { size: 0.3, color: '#ffffff' } });
    const c = await page('cut', `${C}/?token=${token}`); await c.waitForTimeout(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await c.waitForTimeout(1500);
    const name = (r, g, b) => (r > 190 && g > 190 && b > 190 ? '白字' : r > 150 && g > 120 && b < 110 ? '黄' : b > 140 && r < 110 ? '蓝' : r > 150 && g < 100 ? '红' : `(${r},${g},${b})`);
    const film = (f, x, y) => name(...execFileSync('ffmpeg', ['-v', 'error', '-ss', '2', '-i', f, '-frames:v', '1', '-vf', `crop=16:16:iw*${x}-8:ih*${y}-8,scale=1:1:flags=area`, '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-']));
    const run = async (label) => {
      const b = await c.locator('.tl-scroll canvas').boundingBox(); const z = Math.exp(Number(await c.locator('.tl-zoom input').inputValue())); await c.mouse.click(b.x + 8 + 2 * z, b.y + 12); await c.waitForTimeout(900);
      const view = await c.locator('.stagebox canvas').evaluate((e) => { const g = e.getContext('2d'); return [[0.5, 0.5], [0.5, 0.1]].map(([x, y]) => [...g.getImageData(Math.round(e.width * x), Math.round(e.height * y), 1, 1).data].slice(0, 3)); }); await shot(c, '20-' + label);
      const q = await P(); fs.writeFileSync(`${W}/jy/${label}.order.json`, JSON.stringify([...q.tracks.filter((k) => k.kind !== 'audio').reverse(), ...q.tracks.filter((k) => k.kind === 'audio').reverse()].filter((k) => k.clips.length).map((k) => k.name)));
      for (const o of [{ format: 'mp4', dir: W + '/exp', resolution: '720', fps: 30, quality: 'high', codec: 'h264' }, { format: 'jianying', dir: W + '/jy', copyMedia: true, resolution: 'source', fps: 0, quality: 'standard', codec: 'h264' }]) await post('/api/cut/exports', { projectId: id, options: { name: label, ...o } });
      let l; for (let i = 0; i < 240; i++) { l = (await t.cut('/api/cut/exports')).jobs.filter((x) => x.projectId === id && x.options.name === label); if (l.length === 2 && l.every((x) => ['done', 'failed', 'canceled'].includes(x.status))) break; await c.waitForTimeout(250); }
      assert(l.every((x) => x.status === 'done'), JSON.stringify(l.map((x) => [x.status, x.error]))); const f = l.find((x) => x.options.format === 'mp4').output;
      const r = { 轨道自上而下: q.tracks.filter((k) => k.kind !== 'audio').map((k) => k.name), 预览: view.map((v) => name(...v)), 成片: [film(f, 0.5, 0.5), film(f, 0.5, 0.1)] }; console.log(label, JSON.stringify(r)); assert.deepEqual(r.预览, r.成片); return r.成片.join();
    };
    // 拖轨道头：把 a 拖到 b 的上沿
    const lift = async (a, b) => { const q = await P(); const h = await c.locator('.tl-head:not(.lane)').evaluateAll((l) => l.map((e) => { const r = e.getBoundingClientRect(); return [r.x + 6, r.y, r.height]; })); const at = (n) => h[q.tracks.findIndex((k) => k.name === n)]; const s = at(a), d = at(b); await c.mouse.move(s[0], s[1] + s[2] / 2); await c.mouse.down(); await c.mouse.move(d[0], d[1] + 3, { steps: 10 }); await c.waitForTimeout(100); await c.mouse.up(); await c.waitForTimeout(600); };
    const first = (await P()).tracks.filter((k) => k.kind !== 'audio' && !k.main).map((k) => k.name); const text = first[0], up = first[1], low = first[2]; const col = { 蓝: '蓝', 黄: '黄' };
    assert.equal(await run('换位前'), `白字,${col[up]}`); await lift(low, up); assert.equal(await run('换位中'), `白字,${col[low]}`); await lift(up, text); assert.equal(await run('换位后'), `${col[up]},${col[up]}`);
    console.log('预览、成片一致：下面的画中画拖上来就盖住另一条，拖到文字上面就盖住文字'); await t.done();
  } catch (e) { await t.done(e); }
})();
