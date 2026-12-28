// 预览和导出是不是同一个画面：同一条时间线导出成片，再在播放器里停到同一刻，逐帧比「第几个素材、第几帧」和整张画面。
// 原片直播（off）和预览文件（all）各比一遍。用法 node same.cjs <工作目录> <引擎端口> <素材目录>
const { chromium } = require('playwright'); const fs = require('fs'); const { execFileSync } = require('child_process');
const [, , W, PORT, MEDIA] = process.argv, US = 1e6, FPS = 24, F = US / FPS, wait = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  const token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token, H = { 'X-Cut-Token': token, 'Content-Type': 'application/json' };
  const api = async (m, p, d) => { const r = await fetch(`http://127.0.0.1:${PORT}${p}`, { method: m, headers: H, body: d && JSON.stringify(d) }); const j = await r.json(); if (!r.ok) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; };
  const made = await api('POST', '/api/cut/projects', { name: '对比', ratio: '16:9' }), id = (made.project || made).id, U = '/api/cut/projects/' + id;
  await api('POST', U + '/media', { paths: ['高清01', '高清02', '高清03', '高清04', '可变帧率', '超清01', '高清265'].map((n) => fs.realpathSync(`${MEDIA}/${n}.mp4`)) });
  let p = (await api('GET', U)).project; const mid = (n) => p.media.find((m) => m.name.startsWith(n)).id;
  const run = async (list) => { const r = await api('POST', U + '/ops', { label: '对比', ops: list.map(([type, args]) => ({ type, args })) }); p = r.project; return r.results; }, main = () => p.tracks.find((t) => t.main);
  const seg = [['普通', '高清01', {}], ['两倍速', '高清02', { speed: 2 }], ['曲线变速', '高清03', { ramp: { preset: 'hero' } }], ['倒放', '高清04', { reversed: true }], ['可变帧率', '可变帧率', {}], ['4K', '超清01', {}], ['H.265', '高清265', {}], ['溶解转场', '高清01', { transitionIn: { kind: 'dissolve', durationUs: 500000 } }], ['划像转场', '高清02', { transitionIn: { kind: 'wipe_left', durationUs: 500000 } }],
    ['调色', '高清03', { grade: { intensity: 1, exposure: 0.1, contrast: 0.15, saturation: 0.2, temperature: 0.2, tint: 0, highlights: 0, shadows: 0 } }], ['缩放关键帧', '高清01', {}], ['裁剪加模糊背景', '高清02', { crop: { l: 0.2, r: 0.2, t: 0, b: 0 }, background: { kind: 'blur', blur: 0.5 } }], ['复合片段两倍速', '高清03', {}], ['定格', '高清04', {}]];
  await run([['set_project', { fps: FPS }], ...seg.map(([, n], i) => ['add_clip', { mediaId: mid(n), trackId: main().id, startUs: i * 2 * US, inUs: Math.round((2.5 + i * 0.9) * US), durationUs: 2 * US }])]);
  const list = main().clips; await run(seg.map(([, , patch], i) => (Object.keys(patch).length ? ['set_clip', { clipId: list[i].id, patch }] : null)).filter(Boolean));
  await run([['add_keyframe', { clipId: list[10].id, property: 'scale', atUs: 0, value: 1 }], ['add_keyframe', { clipId: list[10].id, property: 'scale', atUs: 1000000, value: 1.15 }]]);
  await run([['create_compound', { clipIds: [list[12].id], name: '里面' }]]); const inner = main().clips.find((c) => c.compound); await run([['set_clip', { clipId: inner.id, patch: { speed: 2 } }]]);
  await run([['freeze_frame', { clipId: list[13].id, atUs: Math.round(main().clips.find((c) => c.id === list[13].id).startUs + 0.5 * US), durationUs: US }]]);
  const clips = main().clips, name = (c) => seg[list.findIndex((x) => x.id === c.id)]?.[0] || (c.compound ? '复合片段两倍速' : c.kind === 'freeze' ? '定格' : '定格后半段');
  fs.mkdirSync(W + '/exp', { recursive: true }); let job = await api('POST', '/api/cut/exports', { projectId: id, options: { resolution: '1080', fps: FPS, quality: 'high', format: 'mp4', codec: 'h264', hw: false, name: '对比', dir: fs.realpathSync(W) + '/exp' } });
  for (; !['done', 'failed'].includes(job.status); await wait(500)) job = (await api('GET', '/api/cut/exports')).jobs.find((j) => j.id === job.id); if (job.status !== 'done') throw Error(job.error);
  const w = 480, h = 270, film = execFileSync('ffmpeg', ['-v', 'error', '-i', job.output, '-vf', `scale=${w}:${h}`, '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'], { maxBuffer: 2 ** 31 - 1 }), frames = film.length / (w * h * 3);
  const code = (d, n) => { const b = []; for (let k = 0; k < 24; k++) b.push(d[(135 * w + 60 + k * 15 + 7) * n + 1] > 128 ? 1 : 0); let m = 0, f = 0, x = 0; for (let i = 0; i < 5; i++) m |= b[1 + i] << i; for (let i = 0; i < 12; i++) f |= b[6 + i] << i; for (let i = 0; i < 4; i++) x |= b[18 + i] << i; let v = m | (f << 5), c = 0; while (v) { c ^= v & 15; v >>= 4; } return b[0] && b[22] && !b[23] && c === x && m ? [m, f] : null; };
  const b = await chromium.launch(); let bad = 0; const table = {};
  for (const mode of ['off', 'all']) {
    await api('PUT', '/api/cut/settings', { ...(await api('GET', '/api/cut/info')).settings, previewFiles: mode, splashOff: true }); await api('POST', U + '/open', {});
    const c = await b.newPage({ viewport: { width: 1600, height: 1000 } }); await c.addInitScript(() => { localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); });
    await c.goto(`http://127.0.0.1:${PORT}/?token=${token}`); await c.waitForTimeout(1500); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-zoom').waitFor();
    const quiet = async () => { const { media } = await api('GET', U + '/play'), { clips } = await api('GET', U + '/reversed'); return ![...Object.values(media).flatMap((v) => [...(v.picture || []), ...(v.sound || [])]), ...Object.values(clips)].some((f) => f.status === 'working'); };
    for (let i = 0; i < 150 && !((await quiet()) && (await wait(1200), await quiet())); i++) await wait(500);
    await c.waitForTimeout(800); let at = 0; const next = c.locator('[aria-label="下一帧"]');
    const read = () => c.evaluate(([w, h]) => { const k = (window.__k ||= Object.assign(document.createElement('canvas'), { width: w, height: h })), g = k.getContext('2d', { willReadFrequently: true }); g.drawImage(document.querySelector('.stagebox canvas'), 0, 0, w, h); const d = g.getImageData(0, 0, w, h).data; let s = ''; for (let i = 0; i < d.length; i += 8190) s += String.fromCharCode(...d.subarray(i, i + 8190)); return btoa(s); }, [w, h]);
    for (const k of clips) for (const off of [3, 17, 33]) {
      const n = Math.round(k.startUs / F) + off; if (n >= frames || off * F >= k.durationUs) continue;
      while (at < n) { await next.click({ delay: 0 }); at++; }
      let prev, d, same = 0; for (let i = 0; i < 80 && same < 5; i++) { await c.waitForTimeout(180); d = Buffer.from(await read(), 'base64'); same = prev && d.equals(prev) && !(await c.locator('.pv-say').count()) ? same + 1 : 0; prev = d; } // 连着跳好几次，要等到最后一次稳住
      const o = film.subarray(n * w * h * 3, (n + 1) * w * h * 3); let e = 0; for (let i = 0, j = 0; i < d.length; i += 4, j += 3) e += Math.abs(d[i] - o[j]) + Math.abs(d[i + 1] - o[j + 1]) + Math.abs(d[i + 2] - o[j + 2]); e /= w * h * 3;
      const a = code(d, 4), z = code(o, 3), row = (table[name(k)] ||= {}); (row[mode] ||= []).push(a && z ? (a[0] === z[0] ? a[1] - z[1] : '素材不同') : '读不到码'); (row[mode + '差'] ||= []).push(+e.toFixed(1));
    }
    await c.close();
  }
  await b.close(); console.log('每段三个时刻。帧差 = 预览比成片多几帧（可变帧率按 60 帧计），画面差 = 平均每个颜色差多少（0–255）');
  for (const [k, r] of Object.entries(table)) console.log(k.padEnd(10, '　'), '原片 帧差', JSON.stringify(r.off), '画面差', JSON.stringify(r.off差), '| 预览文件 帧差', JSON.stringify(r.all), '画面差', JSON.stringify(r.all差));
  process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
