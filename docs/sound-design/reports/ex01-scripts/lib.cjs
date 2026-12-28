// 起浏览器、建一份横屏走查工程：主轨 + 画中画 + 蒙版 + 特效轨 + 字幕 + 贴纸 + 复合片段。
const { chromium } = require('playwright'); const fs = require('fs'); const US = 1e6;
exports.US = US;
exports.start = async (W, PORT, vw = 1600, vh = 1000, scale = 1) => {
  const C = 'http://127.0.0.1:' + PORT, token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token, H = { 'X-Cut-Token': token };
  const b = await chromium.launch(); const ctx = await b.newContext({ viewport: { width: vw, height: vh }, deviceScaleFactor: scale }); const c = await ctx.newPage(); c.setDefaultTimeout(8000);
  const errs = []; c.on('pageerror', (e) => errs.push(e.message));
  const api = async (m, p, d) => { const r = await ctx.request.fetch(C + p, { method: m, headers: H, data: d }); const j = await r.json(); if (!r.ok()) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; };
  await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  const open = async (id) => { await api('POST', `/api/cut/projects/${id}/open`, {}); await c.goto(`${C}/?token=${token}`); await c.waitForTimeout(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await c.waitForTimeout(800); };
  return { b, c, api, open, errs };
};
/** 排队导出并等全部结束，返回和 list 同序的任务 */
exports.run = async (api, id, list) => {
  const ids = []; for (const o of list) ids.push((await api('POST', '/api/cut/exports', { projectId: id, options: o })).id);
  for (;;) { const l = (await api('GET', '/api/cut/exports')).jobs.filter((j) => ids.includes(j.id)); if (l.length === ids.length && l.every((j) => ['done', 'failed', 'canceled'].includes(j.status))) return ids.map((i) => l.find((j) => j.id === i)); await new Promise((r) => setTimeout(r, 200)); }
};
exports.make = async (api, W, ratio = '16:9', name = '走查横屏') => {
  const made = await api('POST', '/api/cut/projects', { name, ratio, fps: 30 }), id = (made.project || made).id, U = '/api/cut/projects/' + id;
  await api('POST', U + '/media', { paths: ['横屏.mp4', '小窗.mp4'].map((n) => fs.realpathSync(W + '/media/' + n)) });
  const P = async () => (await api('GET', U)).project, ops = async (...l) => api('POST', U + '/ops', { label: '准备', ops: l.map(([type, args]) => ({ type, args })) });
  let p = await P(); const mid = (n) => p.media.find((m) => m.name.startsWith(n)).id, main = p.tracks.find((t) => t.main).id;
  await ops(['set_project', { fps: 30 }]);
  await ops(['add_clip', { mediaId: mid('横屏'), trackId: main, startUs: 0, inUs: 0, durationUs: 4 * US }], ['add_clip', { mediaId: mid('横屏'), trackId: main, startUs: 4 * US, inUs: 4 * US, durationUs: 3 * US }]);
  p = await P(); const m2 = p.tracks.find((t) => t.main).clips[1].id;
  await ops(['set_clip', { clipId: m2, patch: { transitionIn: { kind: 'dissolve', durationUs: 0.5 * US } } }]);
  const tr = (await ops(['add_track', { kind: 'video', name: '画中画' }])).results[0].trackId;
  const pip = (await ops(['add_clip', { mediaId: mid('小窗'), trackId: tr, startUs: 1 * US, durationUs: 5 * US }])).results[0].clipIds[0];
  await ops(['set_clip', { clipId: pip, patch: { transform: { x: 0.35, y: 0.35, scale: 0.35, rotation: 0, opacity: 1 }, mask: { shape: 'circle', x: 0, y: 0, w: 0.8, h: 0.8, feather: 0.05 } } }]);
  await ops(['add_text', { text: '我以为你再也不会回到这里来了，没想到今天又见面了', startUs: 0.2 * US, durationUs: 6.5 * US, y: -0.8, style: { size: 0.055, color: '#ffffff', stroke: '#000000', strokeWidth: 0.12 } }],
    ['add_text', { text: '左上角标题', startUs: 0.2 * US, durationUs: 6.5 * US, y: 0.8, style: { size: 0.07, color: '#FFD27A', background: 'rgba(0,0,0,.6)', bold: true } }]);
  const st = (await ops(['add_track', { kind: 'sticker', name: '贴纸' }])).results[0].trackId;
  await ops(['add_text', { text: '⭐', trackId: st, startUs: 0.2 * US, durationUs: 6.5 * US, y: 0.7, style: { size: 0.14, color: '#ffffff' } }]);
  if (process.env.BI) { // 换成双语：英文、中文各一条轨，两句，一长一短；最后一句长到两行也放不下
    const cap = (await P()).tracks.flatMap((t) => t.clips).find((k) => (k.text || '').startsWith('我以为')); await ops(['delete_clips', { clipIds: [cap.id] }]);
    const one = ratio === '16:9' ? 1 : 1080 / 1920; const cue = (s, d, en, zh) => [[en, -0.62, 46 / 1080], [zh, -0.76, 60 / 1080]].map(([text, y, size]) => ['add_text', { text, startUs: s * US, durationUs: d * US, y, style: { size: size * one, color: '#ffffff', stroke: '#000000', strokeWidth: 0.12, bold: true } }]);
    await ops(...cue(0.2, 2.6, 'I was right here', '我一直都在这里')); await ops(...cue(3, 2, 'I thought you would never come back to this old house', '我以为你再也不会回到这栋老房子里来了，没想到今天又见面')); await ops(['add_text', { text: '这一句特别特别长长到两行也放不下去所以应该在弹窗里提醒用户把它拆短一点才对不然手机上根本看不清楚写了什么', startUs: 5.2 * US, durationUs: 1.5 * US, y: -0.8, style: { size: 0.0555 * one, color: '#ffffff' } }]);
  }
  p = await P(); for (const [t, x, y] of [['左上角标题', -0.75, 0.8], ['⭐', 0.85, 0.7]]) { const k = p.tracks.flatMap((v) => v.clips).find((v) => v.text === t); await ops(['set_clip', { clipId: k.id, patch: { transform: { ...k.transform, x, y } } }]); }
  // 暗角（整幅）、局部马赛克（指定区域）、缩小摆在左下的复合片段（里面有字）
  await ops(['add_effect', { effect: 'vignette', startUs: 3 * US, durationUs: 4 * US, strength: 0.8 }]);
  await ops(['add_effect', { effect: 'mosaic', startUs: 3 * US, durationUs: 4 * US, strength: 0.6, mask: { shape: 'rect', x: -0.45, y: 0.1, w: 0.18, h: 0.3 } }]);
  const v = (await ops(['add_track', { kind: 'video', name: '复合' }])).results[0].trackId;
  const sol = (await ops(['add_solid', { color: '#C0392B', trackId: v, startUs: 2 * US, durationUs: 4 * US }])).results[0].clipIds[0];
  const txt = (await ops(['add_text', { text: '复合片段', startUs: 2 * US, durationUs: 4 * US, y: 0, style: { size: 0.2, color: '#ffffff' } }])).results[0].clipIds[0];
  const cid = (await ops(['create_compound', { clipIds: [sol, txt], name: '复合片段' }])).results[0].clipIds[0];
  await ops(['set_clip', { clipId: cid, patch: { transform: { x: -0.2, y: -0.45, scale: 0.25, rotation: 0, opacity: 1 } } }]);
  return { id, U, P, ops, mid };
};
