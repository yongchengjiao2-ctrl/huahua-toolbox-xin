// 蒙版走查：真实鼠标键盘。用法 node walk.cjs <cut-engine> <界面 dist> <素材目录> <截图目录>；窗口用 VW、VH（默认 1600×1000）
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn } = require('child_process');
(async () => {
  const [, , BIN, UI, MEDIA, OUT] = process.argv, VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), US = 1e6;
  fs.mkdirSync(OUT, { recursive: true }); const data = fs.mkdtempSync(os.tmpdir() + '/ae16-'); const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']); const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin;
  const token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
  const made = await api('/projects', { name: '蒙版走查', ratio: '16:9' }), id = (made.project || made).id;
  await api(`/projects/${id}/media`, { paths: ['实拍0', '实拍1'].map((n) => `${MEDIA}/${n}.mp4`) });
  const P = async () => (await api('/projects/' + id)).project, mid = async (n) => (await P()).media.find((m) => m.name.startsWith(n)).id;
  const ops = (l) => api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) });
  await ops([['add_clip', { mediaId: await mid('实拍0'), durationUs: 8 * US }]]); await ops([['add_track', { kind: 'video', name: '画中画' }]]);
  const pip = (await P()).tracks.find((t) => t.name === '画中画').id; await ops([['add_clip', { mediaId: await mid('实拍1'), trackId: pip, startUs: 0, durationUs: 8 * US }]]);
  const b = await chromium.launch(), c = await (await b.newContext({ viewport: { width: VW, height: VH } })).newPage(); c.setDefaultTimeout(5000); const errs = [], res = [];
  c.on('pageerror', (e) => errs.push(e.message)); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(1200);
  const step = async (name, f) => { let why; try { const r = await f(); why = r === true ? '' : JSON.stringify(r); } catch (e) { why = e.message.slice(0, 300); } res.push(!why); console.log(why ? '✗' : '✓', name, why); if (why) await c.screenshot({ path: `${OUT}/fail-${res.length}-${VW}.png` }); };
  const shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.jpg`, type: 'jpeg', quality: 82 });
  const clips = async () => (await P()).tracks.find((t) => t.id === pip).clips, clip = async () => (await clips())[0], mask = async () => (await clip()).mask;
  const grp = c.locator('[data-group="蒙版"]'), H = (n) => c.locator(`[data-mask-handle="${n}"]`), num = (l) => grp.locator('.prow', { has: c.locator(`input[type=range][aria-label="${l}"]`) }).locator('.numbox input');
  const val = async (l) => parseFloat(await num(l).inputValue());
  const mid2 = async (n) => { const x = await H(n).locator('.hit').first().boundingBox(); return [x.x + x.width / 2, x.y + x.height / 2]; };
  const drag = async (from, dx, dy, during) => { const [x, y] = typeof from === 'string' ? await mid2(from) : from; await c.mouse.move(x, y); await c.mouse.down(); await c.mouse.move(x + dx / 2, y + dy / 2, { steps: 4 }); await c.mouse.move(x + dx, y + dy, { steps: 4 }); await sleep(80); const r = during && (await during()); await c.mouse.up(); await sleep(250); return r; };
  const undo = async () => { await c.getByRole('button', { name: '撤销', exact: true }).click(); await sleep(250); };
  const canvas = async () => c.locator('.stagebox canvas').boundingBox(), centre = async () => { const x = await c.locator('.mask-dot .hit').boundingBox(); return [x.x + x.width / 2, x.y + x.height / 2]; };
  // 画布上某处（0..1）的颜色；底片是只留主轨时同一处的颜色
  const pix = (u, v) => c.evaluate(([u, v]) => { const k = document.querySelector('.stagebox canvas'); return [...k.getContext('2d').getImageData(Math.round(k.width * u), Math.round(k.height * v), 1, 1).data].slice(0, 3); }, [u, v]);
  const near = (a, b2, tol = 6) => a.every((x, i) => Math.abs(x - b2[i]) <= tol);
  const spots = [[0.1, 0.15], [0.5, 0.45], [0.88, 0.85]], over = [];
  const wait = async (what, f) => { for (let i = 0; i < 100; i++) { if (await f()) return; await sleep(100); } console.log('等了 10 秒还没等到：' + what); };
  // 播放器要等画面都解出来才画到画布上，在那之前画布是全透明的：等到不透明，就是第一帧到了
  await wait('第一帧', () => c.evaluate(() => { const k = document.querySelector('.stagebox canvas'), d = k.getContext('2d').getImageData(0, 0, k.width, k.height).data; for (let i = 3; i < d.length; i += 4) if (d[i] !== 255) return false; return true; }));
  for (const s of spots) over.push(await pix(...s));
  const shown = async () => Promise.all(spots.map((s) => pix(...s)));
  await api(`/projects/${id}/ops`, { label: '隐藏', ops: [{ type: 'set_track', args: { trackId: pip, hidden: true } }] }); await wait('隐藏画中画', async () => (await shown()).some((q, i) => !near(q, over[i], 12))); await sleep(500); const under = []; for (const s of spots) under.push(await pix(...s));
  await api(`/projects/${id}/ops`, { label: '显示', ops: [{ type: 'set_track', args: { trackId: pip, hidden: false } }] }); await wait('重新显示画中画', async () => (await shown()).every((q, i) => near(q, over[i]))); await sleep(500);
  const head = async () => { const i = (await P()).tracks.findIndex((t) => t.id === pip); return c.locator('.tl-head:not(.lane)').nth(i).boundingBox(); };
  const geo = async () => { const z = Math.exp(+(await c.locator('.tl-zoom input').inputValue())), g = await c.locator('.tl-scroll canvas').boundingBox(), sl = await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft); return { X: (s) => g.x + 8 + s * z - sl, g }; };
  const seek = async (s) => { const { X, g } = await geo(); await c.mouse.click(X(s), g.y + 12); await sleep(300); };
  const pick = async (s = 0.4) => { const h = await head(), { X } = await geo(); await c.mouse.click(X(s), h.y + h.height / 2); await sleep(150); };
  const shape = async (n) => { await grp.locator('.mask-shapes button', { hasText: n }).click(); await sleep(300); };

  await pick();
  await step('选中视频后属性栏有「蒙版」分组', async () => { await grp.locator('.grp__h').scrollIntoViewIfNeeded(); await grp.locator('.grp__h').click(); await sleep(150); return (await grp.locator('.mask-shapes button').allInnerTexts()).join() === '无,线性,镜面,圆形,矩形,爱心,星形' || (await grp.innerText()); });
  await step('选圆形：中间是这一段，外面露出下层画面', async () => { await shape('圆形'); const p = []; for (const s of spots) p.push(await pix(...s)); return (await mask()).shape === 'circle' && near(p[1], over[1]) && near(p[0], under[0]) && near(p[2], under[2]) && !near(over[0], under[0], 12) || { p, over, under }; });
  await step('拖动位置：画面和数字跟着走，松手才写入，一步撤销', async () => {
    const cv = await canvas(), before = await mask(); const live = await drag(await centre(), cv.width * 0.2, -cv.height * 0.1, async () => [await val('位置 X'), await val('位置 Y'), (await mask()).x]);
    const m = await mask(); await undo(); const back = await mask(); await c.getByRole('button', { name: '重做', exact: true }).click(); await sleep(250);
    return Math.abs(m.x - 0.4) < 0.02 && Math.abs(m.y - 0.2) < 0.03 && Math.abs(live[0] - 40) <= 2 && live[2] === before.x && back.x === before.x || { m, live, back }; });
  await step('靠近正中时吸住', async () => { const cv = await canvas(), m = await mask(); await drag(await centre(), (-m.x * cv.width) / 2 + 3, (m.y * cv.height) / 2 - 3); const n = await mask(); return n.x === 0 && n.y === 0 || n; });
  await step('拖角改大小', async () => { const a = (await mask()).h, [x, y] = await mid2('corner2'), [cx, cy] = await centre(); await drag('corner2', (x - cx) * 0.4, (y - cy) * 0.4); const h = (await mask()).h; return Math.abs(h / a - 1.4) < 0.03 && Math.abs((await val('大小')) - h * 100) <= 1 || [a, h]; });
  await step('拖羽化', async () => { const cv = await canvas(); await drag('feather', 0, -cv.height * 0.05); const f = (await mask()).feather; return Math.abs(f - 0.1) < 0.015 && Math.abs((await val('羽化')) - f * 100) <= 1 || f; });
  await shot('圆形羽化');
  await step('输入数字，画面上的手柄跟着动', async () => { const [x0] = await centre(), cv = await canvas(); await num('位置 X').click(); await sleep(60); await c.keyboard.type('-30'); await c.keyboard.press('Enter'); await sleep(300); const [x1] = await centre(); return Math.abs(x1 - x0 + 0.15 * cv.width) < 2 && (await mask()).x === -0.3 || [x0, x1, await mask()]; });
  // AE-15 起，单击画面不再播放；播放用播放键和空格
  await step('点一下形状里面不播放、不丢选中；空格播放时手柄收起', async () => { const [x, y] = await centre(); await c.mouse.click(x + 12, y + 12); await sleep(400); const a = await c.locator('.playbtn').getAttribute('aria-label'), keep = await c.locator('.mask-overlay').count(); await c.keyboard.press('Space'); await sleep(400); const on = await c.locator('.playbtn').getAttribute('aria-label'), gone = await c.locator('.mask-overlay').count(); await c.locator('.playbtn').click(); await sleep(200); await seek(1); return a === '播放' && keep === 1 && on === '暂停' && gone === 0 && (await c.locator('.mask-overlay').count()) === 1 || [a, keep, on, gone]; });
  await step('Esc 放弃这次拖动', async () => { const m = JSON.stringify(await mask()), [x, y] = await centre(); await c.mouse.move(x, y); await c.mouse.down(); await c.mouse.move(x + 60, y + 30, { steps: 5 }); await c.keyboard.press('Escape'); await c.mouse.up(); await sleep(250); const [x1] = await centre(); return JSON.stringify(await mask()) === m && Math.abs(x1 - x) < 1.5 && (await c.locator('.mask-overlay').count()) === 1 || [x, x1]; });
  await step('矩形：拖右边改宽、下边改高，角上等比', async () => { await shape('矩形'); await grp.getByRole('button', { name: '重置' }).click(); await sleep(250); const cv = await canvas(); await drag('right', cv.width * 0.1, 0); const a = await mask(); await drag('bottom', 0, cv.height * 0.1); const d = await mask(); const [x, y] = await mid2('corner1'), [cx, cy] = await centre(); await drag('corner1', (cx - x) / 2, (cy - y) / 2); const e = await mask(); return Math.abs(a.w - 0.7) < 0.02 && a.h === 0.5 && Math.abs(d.h - 0.7) < 0.02 && Math.abs(e.w / d.w - 0.5) < 0.02 && Math.abs(e.h / d.h - 0.5) < 0.02 || [a, d, e]; });
  await step('旋转手柄转 45 度，吸到整角', async () => { const [cx, cy] = await centre(), [x, y] = await mid2('rotate'), r = Math.hypot(x - cx, y - cy), a = Math.atan2(y - cy, x - cx) + Math.PI / 4 + 0.02; await drag('rotate', cx + r * Math.cos(a) - x, cy + r * Math.sin(a) - y); return (await mask()).rotation === 45 && (await val('旋转')) === 45 || await mask(); });
  await step('圆角、反转', async () => { await num('圆角').click(); await sleep(60); await c.keyboard.type('50'); await c.keyboard.press('Enter'); await sleep(200); await grp.getByRole('button', { name: '反转', exact: true }).click(); await sleep(300); const m = await mask(), p = await pix(...spots[0]); return m.round === 0.5 && m.invert && near(p, over[0]) || [m, p, over[0]]; });
  await shot('矩形反转');
  await step('镜面：默认两端不限，可以改成有宽度', async () => { await shape('镜面'); const a = await mask(), n = await H('right').count(); await grp.getByRole('switch').first().click(); await sleep(250); const d = await mask(); return !a.w && n === 0 && d.w === 0.5 && (await H('right').count()) === 1 || [a, n, d]; });
  await step('线性、爱心、星形都能切换', async () => { for (const [n, k] of [['线性', 'linear'], ['爱心', 'heart'], ['星形', 'star']]) { await shape(n); if ((await mask()).shape !== k) return n; if (n === '线性') await shot('线性'); } await grp.getByRole('button', { name: '重置' }).click(); await sleep(200); await shot('星形'); return true; });
  await step('关键帧：打一个点，换时间拖动自动记第二个，中间在走，一步撤销', async () => {
    await seek(0.5); await grp.getByRole('button', { name: '位置 X：添加关键帧' }).click(); await sleep(250); await seek(2.5); const cv = await canvas(); await drag(await centre(), cv.width * 0.2, 0); const ks = ((await clip()).keyframes || []).filter((k) => k.property === 'maskX'); const [x2] = await centre(); await seek(1.5); const [x1] = await centre();
    await undo(); const n = ((await clip()).keyframes || []).filter((k) => k.property === 'maskX').length; await c.getByRole('button', { name: '重做', exact: true }).click(); await sleep(250);
    return ks.length === 2 && Math.abs(ks[1].value - 0.4) < 0.02 && Math.abs(x2 - x1 - cv.width * 0.1) < 3 && n === 1 || [ks, x1, x2, n]; });
  await shot('关键帧');
  await step('复制、分割后蒙版都在', async () => { await seek(4); await pick(1); await c.keyboard.press('Control+b'); await sleep(300); const cut = (await clips()).length; await pick(1); await c.keyboard.press('Control+d'); await sleep(300); const l = (await P()).tracks.filter((t) => t.kind === 'video' && !t.main).flatMap((t) => t.clips), n = l.length, all = l.every((x) => x.mask?.shape === 'star'); await undo(); await undo(); return cut === 2 && n === 3 && all || [cut, n, l.map((x) => [x.startUs, x.durationUs, x.mask])]; });
  await step('片段旋转缩放后，手柄仍贴着蒙版', async () => { await ops([['set_clip', { clipId: (await clip()).id, patch: { transform: { x: 0.2, y: 0.1, scale: 0.7, rotation: 30, opacity: 1 }, keyframes: [], mask: { shape: 'rect', w: 0.6, h: 0.5, x: 0.2, y: 0, rotation: 0, feather: 0 } } }]]); await sleep(400); await pick(1); await seek(1); await sleep(200); const cv = await canvas(), [x, y] = await centre(), u = (x - cv.x) / cv.width, v = (y - cv.y) / cv.height; const ex = 0.6 + 0.2 * 0.35 * Math.cos(Math.PI / 6), ey = 0.45 + (0.2 * 0.35 * Math.sin(Math.PI / 6) * 16) / 9; const a = await mask(); await drag(await centre(), 40, 0); const m = await mask(); return Math.abs(u - ex) < 0.004 && Math.abs(v - ey) < 0.006 && Math.abs(m.x - a.x - (40 * Math.cos(Math.PI / 6)) / (cv.width * 0.35)) < 0.01 && Math.abs(m.y - a.y - (40 * Math.sin(Math.PI / 6)) / (cv.height * 0.35)) < 0.02 || { u, v, ex, ey, m }; });
  await shot('跟着片段旋转');
  await step('关掉「在画面上拖动」、收起分组，手柄都消失', async () => { const n = () => c.locator('.mask-overlay').count(); await grp.getByRole('switch').last().click(); const a = await n(); await grp.getByRole('switch').last().click(); const d = await n(); await grp.locator('.grp__h').click(); const e = await n(); await grp.locator('.grp__h').click(); return a === 0 && d === 1 && e === 0 || [a, d, e]; });
  await step('清除蒙版，画面恢复，一步撤销', async () => { await grp.getByRole('button', { name: '清除', exact: true }).click(); await sleep(300); const a = await mask(); await undo(); return !a && (await mask()).shape === 'rect' || a; });
  await step('锁定的轨道不出现手柄', async () => { await ops([['set_track', { trackId: pip, locked: true }]]); await sleep(300); const n = await c.locator('.mask-overlay').count(); await ops([['set_track', { trackId: pip, locked: false }]]); return n === 0 || n; });
  await step('页面没有横向溢出，没有报错', async () => (await c.evaluate(() => document.documentElement.scrollWidth <= innerWidth)) && !errs.length || errs);
  console.log(`${VW}×${VH}：${res.filter(Boolean).length}/${res.length} 通过`); await b.close(); eng.kill(); process.exit(res.every(Boolean) ? 0 : 1);
})().catch((e) => { console.error(e); process.exit(2); });
