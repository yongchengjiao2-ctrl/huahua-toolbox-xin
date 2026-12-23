// 七种转场：预览画面和导出文件逐帧比较；再连续播放一遍，看转场时有没有黑场和卡顿。
// 用法 node 12-transitions.cjs <工作目录> <截图目录>；先跑过 1-setup.cjs，要有 ffmpeg
const { execFileSync } = require('child_process');
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { token, C, ctx, page, shot, cut, assert } = t;
  const post = async (path, data) => { const r = await ctx.request.post(C + path, { headers: { 'X-Cut-Token': token }, data, timeout: 120000 }); const v = await r.json(); assert(r.ok(), path + JSON.stringify(v)); return v; };
  const ff = (...a) => execFileSync('ffmpeg', ['-v', 'error', '-y', ...a], { maxBuffer: 1 << 28 }); const BW = 32, BH = 18, raw = ['-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'];
  try {
    const media = W + '/转场素材'; require('fs').mkdirSync(media, { recursive: true }); const enc = ['-vf', 'scale=out_color_matrix=bt709,format=yuv420p', '-colorspace', 'bt709', '-color_primaries', 'bt709', '-color_trc', 'bt709', '-g', '5', '-c:v', 'libx264', ]; const A = 'gradients=size=640x360:rate=25:c0=lime:c1=white:n=2:seed=5:speed=0.02:duration=';
    ff('-f', 'lavfi', '-i', A + 3, ...enc, media + '/前一段.mp4'); ff('-f', 'lavfi', '-i', A + 1, ...enc, media + '/前一段短.mp4'); ff('-f', 'lavfi', '-i', 'gradients=size=640x360:rate=25:duration=3:c0=orange:c1=purple:n=2:seed=3', ...enc, media + '/后一段.mp4');
    const p = await page('t', `${C}/?token=${token}`); const mean = (a, b) => a.reduce((n, v, i) => n + Math.abs(v - b[i]), 0) / a.length; const rows = [];
    for (const [kind, name] of [['dissolve', '叠化'], ['fade_black', '闪黑'], ['flash', '闪白'], ['wipe_left', '向左擦除'], ['wipe_right', '向右擦除'], ['zoom', '缩放'], ['glitch', '故障'], ['dissolve', '素材不够']]) {
      const title = `转场 ${name} ${Date.now() % 1e5}`; const v = await post('/api/cut/projects', { name: title, ratio: 'original' }); const id = (v.project || v).id;
      const added = (await post(`/api/cut/projects/${id}/media`, { paths: [media + (name === '素材不够' ? '/前一段短.mp4' : '/前一段.mp4'), media + '/后一段.mp4'] })).imported; const ops = (list) => post(`/api/cut/projects/${id}/ops`, { ops: list, label: '走查' });
      await ops([{ type: 'add_clip', args: { mediaId: added[0].id, inUs: 0, durationUs: 1e6 } }, { type: 'add_clip', args: { mediaId: added[1].id, inUs: 0, durationUs: 2e6 } }]);
      const main = (await cut('/api/cut/projects/' + id)).project.tracks.find((x) => x.main); await ops([{ type: 'set_clip', args: { clipId: main.clips[1].id, patch: { transitionIn: { kind, durationUs: 800000 } } } }]);
      const x = await post('/api/cut/exports', { projectId: id, options: { fps: 25, resolution: '720', quality: 'high', dir: W + '/转场成片' } }); const jid = (x.job || x).id; let job; for (let i = 0; i < 100; i++) { job = (await cut('/api/cut/exports')).jobs.find((j) => j.id === jid); if (['done', 'failed', 'error'].includes(job.status)) break; await p.waitForTimeout(300); } assert.equal(job.status, 'done', JSON.stringify(job));
      const film = ff('-i', job.output, '-vf', `format=gbrp,scale=${BW}:${BH}:flags=area`, ...raw);
      await p.goto(`${C}/?token=${token}`); await p.waitForTimeout(700); if (await p.locator('.timeline').count()) { await p.locator('.topbar__brand').first().click(); await p.waitForTimeout(400); } await p.locator('.draft', { hasText: title }).first().click(); await p.locator('.timeline').waitFor(); await p.waitForTimeout(700);
      const view = () => p.evaluate(([w, h]) => { const cv = window.__cv, W = cv.width, H = cv.height, d = cv.getContext('2d').getImageData(0, 0, W, H).data, v = new Float64Array(w * h * 3), c = new Float64Array(w * h); for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) { const n = Math.floor(y * h / H) * w + Math.floor(x * w / W); c[n]++; for (let k = 0; k < 3; k++) v[n * 3 + k] += d[(y * W + x) * 4 + k]; } return [...v].map((s, n) => s / c[Math.floor(n / 3)]); }, [BW, BH]);
      await p.evaluate(() => { document.querySelectorAll('canvas').forEach((c) => { if (Math.abs(c.width / c.height - 16 / 9) < 0.03 && c.width > 300) window.__cv = c; }); }); await p.keyboard.press('Home'); let at = 0; const diffs = [];
      for (const n of [24, 27, 31, 35, 39, 44, 47]) { for (; at < n; at++) await p.keyboard.press('ArrowRight'); await p.waitForTimeout(450); diffs.push(+mean(await view(), [...film.subarray(n * BW * BH * 3, (n + 1) * BW * BH * 3)]).toFixed(1)); if (n === 35 || (n === 31 && kind === 'zoom')) await shot(p, `t-${name}`); }
      // 连续播放：每 40 毫秒看一眼，转场里不能出现全黑，也不能停住
      await p.keyboard.press('Home'); await p.waitForTimeout(400); const lit = await p.evaluate(async () => { const s = document.createElement('canvas'); s.width = 8; s.height = 8; const g = s.getContext('2d', { willReadFrequently: true }); const v = []; document.querySelector('.playbtn').click(); const from = performance.now(); while (performance.now() - from < 3600) { await new Promise((r) => setTimeout(r, 40)); g.drawImage(window.__cv, 0, 0, 8, 8); const d = g.getImageData(0, 0, 8, 8).data; v.push(Math.max(...d.filter((_, i) => i % 4 < 3))); } return v; });
      const end = await p.locator('.tc').first().innerText(); rows.push({ 转场: name, 每帧平均差: diffs.join(' '), 播放最暗: Math.min(...lit), 播到: end.split('/')[0].trim() });
    }
    console.table(rows); for (const r of rows) { assert(Math.max(...r.每帧平均差.split(' ').map(Number)) < 6, r.转场 + ' 预览和导出不一致'); if (r.转场 !== '闪黑') assert(r.播放最暗 > 40, r.转场 + ' 播放时出现黑场'); assert(r.播到.startsWith('00:00:03') || r.播到.startsWith('00:00:00:00'), r.转场 + ' 没有播完 ' + r.播到); }
    await t.done();
  } catch (e) { await t.done(e); }
})();
