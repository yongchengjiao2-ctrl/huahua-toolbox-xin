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
  await ops(['add_text', { text: '这是一条横屏字幕，看它会不会被裁掉', startUs: 0.2 * US, durationUs: 6.5 * US, y: -0.8, style: { size: 0.055, color: '#ffffff', stroke: '#000000', strokeWidth: 0.12 } }],
    ['add_text', { text: '左上角标题', startUs: 0.2 * US, durationUs: 6.5 * US, y: 0.8, style: { size: 0.07, color: '#FFD27A', background: 'rgba(0,0,0,.6)', bold: true } }]);
  const st = (await ops(['add_track', { kind: 'sticker', name: '贴纸' }])).results[0].trackId;
  await ops(['add_text', { text: '⭐', trackId: st, startUs: 0.2 * US, durationUs: 6.5 * US, y: 0.7, style: { size: 0.14, color: '#ffffff' } }]);
  p = await P(); for (const [t, x, y] of [['左上角标题', -0.75, 0.8], ['⭐', 0.85, 0.7]]) { const k = p.tracks.flatMap((v) => v.clips).find((v) => v.text === t); await ops(['set_clip', { clipId: k.id, patch: { transform: { ...k.transform, x, y } } }]); }
  return { id, U, P, ops, mid };
};
