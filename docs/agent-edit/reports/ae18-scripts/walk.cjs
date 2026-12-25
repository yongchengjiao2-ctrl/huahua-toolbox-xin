// AE-18 走查：真实鼠标键盘。用法 node walk.cjs <cut-engine> <界面 dist> <素材目录（ae16-scripts/media.sh 生成）> <截图目录>；窗口用 VW、VH（默认 1600×1000）
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn } = require('child_process');
(async () => {
  const [, , BIN, UI, MEDIA, OUT] = process.argv, VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), US = 1e6, sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  fs.mkdirSync(OUT, { recursive: true }); const data = fs.mkdtempSync(os.tmpdir() + '/ae18-');
  const eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']); process.on('exit', () => eng.kill());
  const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin, token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
  const made = await api('/projects', { name: '特效走查', ratio: '16:9' }), id = (made.project || made).id;
  await api(`/projects/${id}/media`, { paths: ['实拍0', '实拍1'].map((n) => `${MEDIA}/${n}.mp4`) });
  const P = async () => (await api('/projects/' + id)).project, mid = async (n) => (await P()).media.find((m) => m.name.startsWith(n)).id;
  const ops = async (...l) => { const r = (await api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) })).results; await sleep(200); return r; };
  await ops(['add_clip', { mediaId: await mid('实拍0'), durationUs: 4 * US }], ['add_clip', { mediaId: await mid('实拍1'), durationUs: 3 * US }], ['add_clip', { mediaId: await mid('实拍0'), inUs: 4 * US, durationUs: 3 * US }]);
  const main = async () => (await P()).tracks.find((t) => t.main).clips, fxt = async () => (await P()).tracks.filter((t) => t.kind === 'effect').flatMap((t) => t.clips);
  await ops(['set_clip', { clipId: (await main())[1].id, patch: { transitionIn: { kind: 'flash', durationUs: US / 2 } } }]);

  const b = await chromium.launch(), c = await (await b.newContext({ viewport: { width: VW, height: VH } })).newPage(); c.setDefaultTimeout(5000); const errs = [], res = [];
  c.on('pageerror', (e) => errs.push(e.message)); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(1000);
  const step = async (name, f) => { let why; try { const r = await f(); why = r === true ? '' : JSON.stringify(r); } catch (e) { why = e.message.slice(0, 300); } res.push(!why); console.log(why ? '✗' : '✓', name, why); if (why) await c.screenshot({ path: `${OUT}/fail-${res.length}-${VW}.png` }); };
  const shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.jpg`, type: 'jpeg', quality: 82 });
  const grp = (n) => c.locator(`[data-group="${n}"]`), num = (g, l) => grp(g).locator('.prow', { has: c.locator(`input[type=range][aria-label="${l}"]`) }).locator('.numbox input');
  const type = async (g, l, v) => { await num(g, l).click(); await sleep(60); await c.keyboard.type(String(v)); await c.keyboard.press('Enter'); await sleep(300); };
  const undo = async () => { await c.getByRole('button', { name: '撤销', exact: true }).click(); await sleep(300); };
  const heads = () => c.locator('.tl-head').evaluateAll((l) => l.map((e) => { const r = e.getBoundingClientRect(); return { name: e.querySelector('b').textContent, y: r.top, h: r.height }; }));
  const row = async (n, i = 0) => { const h = (await heads()).filter((x) => x.name === n)[i]; if (!h) throw Error('没有这一行 ' + n + JSON.stringify(await heads())); return h; };
  const X = async (s) => { const z = Math.exp(+(await c.locator('.tl-zoom input').inputValue())), g = await c.locator('.tl-scroll canvas').boundingBox(), sl = await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft); return g.x + 8 + s * z - sl; };
  /** 某一行某一秒的位置；bar 为真指片段底部的特效条 */
  const at = async (n, s, bar) => { const h = await row(n); return [await X(s), bar ? h.y + h.h - 14 : h.y + h.h / 2 - (n === 'V1' ? 12 : 0)]; };
  const click = async (n, s, bar) => { await c.mouse.click(...(await at(n, s, bar))); await sleep(350); };
  const seek = async (s) => { const g = await c.locator('.tl-scroll canvas').boundingBox(); await c.mouse.click(await X(s), g.y + 10); await sleep(350); };
  const drag = async ([x, y], [x1, y1], during) => { await c.mouse.move(x, y); await c.mouse.down(); await c.mouse.move((x + x1) / 2, (y + y1) / 2, { steps: 5 }); await c.mouse.move(x1, y1, { steps: 5 }); await sleep(120); const r = during && (await during()); await c.mouse.up(); await sleep(400); return r; };
  const title = () => c.locator('.ins-h h3').innerText(), sub = () => c.locator('.ins-h small').innerText();
  const toast = () => c.locator('.toast, [role=alert], .toasts').allInnerTexts().then((l) => l.join('|'));
  const pix = (u, v) => c.evaluate(([u, v]) => { const k = document.querySelector('.stagebox canvas'), d = k.getContext('2d').getImageData(Math.round(k.width * u) - 12, Math.round(k.height * v) - 12, 24, 24).data; let rough = 0; for (let y = 0; y < 24; y++) for (let x = 1; x < 24; x++) rough += Math.abs(d[(y * 24 + x) * 4] - d[(y * 24 + x - 1) * 4]); return rough / 552; }, [u, v]); // 一小块的细节多少
  const card = (n) => c.locator('.lib .preset', { hasText: n }).first(), tab = async (n) => { await c.locator('[data-lib-group="fx"]').click(); await c.locator(`[data-cut-entry="left.tab.${n}"]`).click(); await sleep(200); };
  const add = async (n) => { await card(n).hover(); await card(n).locator('.card-add').click(); };

  // ---------- 转场 ----------
  await step('点「闪白」：选中的是转场，右侧是转场的属性', async () => { await click('转场', 4.2); const t = await title(), s = await sub(), g = await c.locator('.grp__h').allInnerTexts(); return t === '闪白' && s.startsWith('转场') && g.join() === '转场' || [t, s, g]; });
  await shot('转场选中');
  await step('时长输入 1.2 秒，一步撤销', async () => { await type('转场', '时长', 1.2); const d = (await main())[1].transitionIn.durationUs; await undo(); const u = (await main())[1].transitionIn.durationUs; return d === 1.2 * US && u === US / 2 || [d, u]; });
  await step('拖右端拉长；拉过头停在 3 秒并说明原因', async () => { await click('转场', 4.2); const [, y] = await at('转场', 4.2); await drag([await X(4.5) - 3, y], [await X(5.5) - 3, y]); const a = (await main())[1].transitionIn.durationUs; await drag([await X(4 + a / US) - 3, y], [await X(9.5), y], () => shot('转场拉过头')); const d = (await main())[1].transitionIn.durationUs, say = await toast(); return Math.abs(a - 1.5 * US) < 60000 && d === 3 * US && /最长 3.0 秒/.test(say) || [a, d, say]; });
  await step('拖左端往里收短', async () => { const [, y] = await at('转场', 4.2); await drag([await X(4) + 3, y], [await X(6) + 3, y]); const d = (await main())[1].transitionIn.durationUs; return Math.abs(d - US) < 60000 || d; });
  await step('换种类', async () => { await grp('转场').locator('.preset', { hasText: '叠化' }).click(); await sleep(300); return (await main())[1].transitionIn.kind === 'dissolve' && (await title()) === '叠化' || (await main())[1].transitionIn; });
  await step('按 Delete 只删转场，片段还在', async () => { await click('转场', 4.2); await c.keyboard.press('Delete'); await sleep(350); const m = await main(); return m.length === 3 && !m[1].transitionIn && !(await heads()).some((h) => h.name === '转场') || m; });
  await undo();

  // ---------- 局部模糊 ----------
  await seek(1);
  const before = [await pix(0.35, 0.35), await pix(0.5, 0.45)]; void before;
  await step('点一下「马赛克」：特效轨上多一条并选中，整个画面都打上', async () => { await tab('effect'); await add('马赛克'); await sleep(400); const f = await fxt(); return f.length === 1 && f[0].effects[0] === 'mosaic' && (await title()) === '马赛克' || [f, await title()]; });
  await step('换成模糊，选「矩形」：只有框里变模糊，框外不变', async () => { await grp('特效').locator('.preset', { hasText: '模糊' }).click(); await sleep(300); const out = [0.1, 0.8]; const all = await pix(...out); await grp('区域').getByRole('button', { name: '矩形' }).click(); await sleep(500); const f = (await fxt())[0]; const edge = await pix(...out); return f.mask.shape === 'rect' && edge > all * 1.5 || [f, all, edge]; });
  const box = async () => (await c.locator('.mask-dot .hit').boundingBox()), mid2 = (r) => [r.x + r.width / 2, r.y + r.height / 2], H = (n) => c.locator(`[data-mask-handle="${n}"] .hit`).first();
  await step('画面上拖框：移动、改大小、转角度；一步撤销', async () => {
    const cv = await c.locator('.stagebox canvas').boundingBox(), [x, y] = mid2(await box()); await drag([x, y], [x + cv.width * 0.15, y - cv.height * 0.1]); const a = (await fxt())[0].mask;
    const [rx, ry] = mid2(await H('right').boundingBox()); await drag([rx, ry], [rx + cv.width * 0.05, ry]); const w = (await fxt())[0].mask;
    const [cx, cy] = mid2(await box()), [ox, oy] = mid2(await H('rotate').boundingBox()), r = Math.hypot(ox - cx, oy - cy); await drag([ox, oy], [cx - r * Math.sin(Math.PI / 6), cy + r * Math.cos(Math.PI / 6)]); const t = (await fxt())[0].mask;
    await undo(); const u = (await fxt())[0].mask; await c.getByRole('button', { name: '重做', exact: true }).click(); await sleep(250);
    return Math.abs(a.x - 0.3) < 0.03 && Math.abs(a.y - 0.2) < 0.03 && Math.abs(w.w - 0.5) < 0.02 && Math.abs(t.rotation - 30) <= 2 && !u.rotation || [a, w, t, u]; });
  await step('强弱、羽化、反选', async () => { await type('特效', '强弱', 80); await type('区域', '羽化', 10); await grp('区域').getByRole('button', { name: '反选', exact: true }).click(); await sleep(300); const f = (await fxt())[0]; await grp('区域').getByRole('button', { name: '反选', exact: true }).click(); await sleep(250); return f.strength === 0.8 && f.mask.feather === 0.1 && f.mask.invert === true || f; });
  await step('框旁边写着「区域·矩形」', async () => (await c.locator('.mask-tag').innerText()) === '区域·矩形' || (await c.locator('.mask-tag').innerText()));
  await shot('局部模糊');
  await step('关键帧跟着走：两个时刻各记一次，中间自动过去', async () => { await seek(1.2); await grp('区域').getByRole('button', { name: '位置 X：添加关键帧' }).click(); await sleep(250); await seek(2.6); const [x, y] = mid2(await box()), cv = await c.locator('.stagebox canvas').boundingBox(); await drag([x, y], [x - cv.width * 0.3, y]); await seek(1.9); const [x2] = mid2(await box()); const k = (await fxt())[0].keyframes.filter((q) => q.property === 'maskX'); return k.length === 2 && Math.abs(x2 - (x - cv.width * 0.15)) < 12 || [k, x, x2]; });

  // ---------- 特效条时长 ----------
  await step('时长输入 3.4 秒', async () => { await type('特效', '时长', 3.4); const d = (await fxt())[0].durationUs; return d === 3.4 * US || d; });
  await step('拖特效条右端', async () => { const f = (await fxt())[0], e = (f.startUs + f.durationUs) / US, [, y] = await at('特效', 2); await drag([await X(e) - 3, y], [await X(e - 0.7) - 3, y]); const d = (await fxt())[0].durationUs; return Math.abs(d - 2.7 * US) < 70000 || d; });

  // ---------- 拖到片段上 ----------
  await step('特效条拖到片段上：高亮写着「加到这一段」，松手后成为这一段的特效', async () => {
    await c.keyboard.press('Escape'); const f = (await fxt())[0], s = f.startUs / US, a = await at('特效', s + 0.6), to = await at('V1', s + 0.6);
    await drag(a, [a[0] + 2, to[1]], () => shot('拖到片段上')); const m = await main(), g = m[0].fx?.[0];
    return (await fxt()).length === 0 && g?.id === f.id && g.strength === 0.8 && g.mask.shape === 'rect' && Math.abs(g.startUs - f.startUs) < 50000 && Math.abs(g.durationUs - f.durationUs) < 2000 && g.keyframes.length === 2 || [m[0].fx, await fxt()]; });
  await step('片段上有特效条，能单独点中、改强弱', async () => { await click('V1', 3.9); await click('V1', 2, true); const t = await title(); await type('特效', '强弱', 60); const g = (await main())[0].fx[0]; return t === '模糊' && g.strength === 0.6 || [t, g]; });
  await shot('附在片段上');
  await step('附着的特效拖右端改时长', async () => { const f = (await main())[0].fx[0], e = (f.startUs + f.durationUs) / US, [, y] = await at('V1', 2, true); await drag([await X(e) - 3, y], [await X(e - 0.5) - 3, y]); const d = (await main())[0].fx[0].durationUs; return Math.abs(d - f.durationUs + US / 2) < 70000 || [f.durationUs, d]; });
  await step('分割片段：两半各带一份', async () => { await click('V1', 3.9); await seek(2); await click('V1', 3.9); await c.keyboard.press('Control+b'); await sleep(400); const m = await main(); await undo(); return m.length === 4 && m[0].fx.length === 1 && m[1].fx.length === 1 || m.map((x) => x.fx); });
  await step('点片段：属性栏列出「片段特效」，能拆回特效轨', async () => { await click('V1', 3.9); const t = await grp('片段特效').innerText(); await grp('片段特效').getByRole('button', { name: '把模糊拆回特效轨' }).click(); await sleep(400); const f = await fxt(); return /模糊/.test(t) && /指定区域/.test(t) && f.length === 1 && !(await main())[0].fx || [t, f]; });
  await undo();
  await step('拖回空白处：又是独立特效', async () => { const a = await at('V1', 2.4, true), g = await c.locator('.tl-scroll canvas').boundingBox(), last = (await heads()).at(-1); await drag(a, [a[0], Math.min(last.y + last.h + 20, g.y + g.height - 6)]); const f = await fxt(); return f.length === 1 && !(await main())[0].fx && f[0].strength === 0.6 || [f, (await main())[0].fx]; });
  await undo();
  await step('点中特效条按 Delete：只删特效', async () => { await click('V1', 2.4, true); await c.keyboard.press('Delete'); await sleep(350); const m = await main(); return m.length === 3 && !m[0].fx || m; });
  await undo();
  await step('从素材面板把「暗角」拖到第二段', async () => { await tab('effect'); const to = await at('V1', 6); await card('暗角').dragTo(c.locator('.tl-scroll canvas'), { targetPosition: await c.locator('.tl-scroll canvas').boundingBox().then((g) => ({ x: to[0] - g.x, y: to[1] - g.y })) }); await sleep(400); const m = await main(); return m[1].fx?.[0].effects[0] === 'vignette' && !m[1].fx[0].durationUs && (await title()) === '暗角' || m[1].fx; });
  await step('从素材面板把「颗粒」拖到空白处：独立一条', async () => { const g = await c.locator('.tl-scroll canvas').boundingBox(), last = (await heads()).at(-1); await card('颗粒').dragTo(c.locator('.tl-scroll canvas'), { targetPosition: { x: (await X(8)) - g.x, y: Math.min(last.y + last.h + 16 - g.y, g.height - 4) } }); await sleep(400); const f = await fxt(); return f.length === 1 && f[0].effects[0] === 'grain' && Math.abs(f[0].startUs - 8 * US) < 200000 || f; });
  await step('Delete 删掉独立特效', async () => { await c.keyboard.press('Delete'); await sleep(300); return (await fxt()).length === 0; });

  // ---------- 滤镜条、调节条 ----------
  await step('没选片段时点滤镜：放一条独立滤镜，能设时长和强度', async () => { await tab('filter'); await seek(4.6); await c.keyboard.press('Escape'); await click('V1', 6); await card('黑白').hover(); await card('黑白').locator('.mini').click(); await sleep(400); const f = (await fxt())[0], t = await title(); await type('特效', '时长', 1.5); await type('特效', '强度', 50); const g = (await fxt())[0]; return f.effects[0] === 'filter' && t === '黑白' && g.durationUs === 1.5 * US && g.grade.intensity === 0.5 && !(await main())[1].grade || [f, t, g]; });
  await shot('滤镜条');
  await step('滤镜照旧能直接加在片段上', async () => { await click('V1', 9); await add('胶片'); await sleep(400); return (await main())[2].grade?.look === 'film' || (await main())[2].grade; });
  await step('新建调节条，调曝光', async () => { await tab('adjust'); await seek(8); await c.getByRole('button', { name: '新建调节条' }).click(); await sleep(400); const n = num('调色', '曝光'); await n.scrollIntoViewIfNeeded(); await type('调色', '曝光', 30); const f = (await fxt()).find((x) => x.effects[0] === 'adjust'); return f?.grade.exposure === 0.3 || await fxt(); });
  await step('滤镜条能切开', async () => { await click('特效', 5.3); await seek(5.3); await click('特效', 5.6); await c.keyboard.press('Control+b'); await sleep(350); const f = (await fxt()).filter((x) => x.effects[0] === 'filter'); return f.length === 2 || f; });

  // ---------- 蒙版和转场叠在一起时说清楚 ----------
  await step('转场刚开始时选中带蒙版的片段：只有一套手柄，写明是蒙版、画面还是上一段', async () => { const [, m1] = await main(); await ops(['set_clip', { clipId: m1.id, patch: { mask: { shape: 'rect' }, transitionIn: { kind: 'flash', durationUs: US } } }]); await click('V1', 6.6); await seek(4.1); await click('V1', 6.6); const g = grp('蒙版'); if (!(await g.locator('.mask-shapes').count())) await g.locator('.grp__h').click(); await sleep(400); const t = await c.locator('.mask-tag').innerText(), n = await c.locator('.stage-note').innerText(), spin = await c.locator('.sbox__r:visible').count(); return t === '蒙版·矩形' && /正在转场/.test(n) && spin === 0 || [t, n, spin]; });
  await shot('转场开头的蒙版');
  await step('点「看这一段」：跳到转场后，提示消失', async () => { await c.locator('.stage-note button').click(); await sleep(400); const n = await c.locator('.stage-note:visible').count(), g = await grp('画面').locator('input[aria-label="缩放"]').count(); return n === 0 && g === 1 || [n, g]; });
  await step('被上面的画面整个盖住时说明看不到变化', async () => { const [m0] = await main(); await ops(['add_track', { kind: 'video', name: '盖' }]); const t = (await P()).tracks.find((x) => x.name === '盖').id; const [r] = await ops(['add_solid', { trackId: t, startUs: 0, durationUs: 3 * US, color: '#335577' }]); void m0; await seek(1); await click('V1', 0.5); const a = await c.locator('.stage-note').innerText(), on = await c.locator('.stage-note:visible').count(); await ops(['delete_clips', { clipIds: r.clipIds }], ['delete_track', { trackId: t }]); return on === 1 && /盖住/.test(a) || [on, a]; });
  await step('右键转场、特效条有自己的菜单', async () => { const [x, y] = await at('转场', 4.3); await c.mouse.click(x, y, { button: 'right' }); await sleep(250); const a = await c.locator('[role=menu]').last().innerText(); await c.keyboard.press('Escape'); await sleep(150); const [x2, y2] = await at('V1', 5.5, true); await c.mouse.click(x2, y2, { button: 'right' }); await sleep(250); const d = await c.locator('[role=menu]').last().innerText(); await c.keyboard.press('Escape'); return /删除/.test(a) && !/分割/.test(a) && /拆回特效轨/.test(d) || [a, d]; });
  await step('「存为预设」带上附着的特效，用到另一段上，区域和强弱一样，编号是新的', async () => {
    const [a, , z] = await main(); await ops(['add_effect', { effect: 'mosaic', clipId: a.id, strength: 0.8, mask: { shape: 'circle', h: 0.3 } }]); const [x, y] = await at('V1', 0.4); await c.mouse.click(x, y, { button: 'right' }); await sleep(250);
    await c.locator('[data-cut-entry="timeline.menu.preset"]').click(); await c.locator('.ps-box').getByLabel('预设名字').fill('打码'); await c.keyboard.press('Enter'); await sleep(600);
    await c.locator('[data-lib-group="preset"]').click(); await click('V1', 8.3); await card('打码').hover(); await card('打码').locator('.card-add').click(); await sleep(600);
    const now = await main(), f = now.find((q) => q.id === a.id).fx.find((q) => q.effects[0] === 'mosaic'), g = (now.find((q) => q.id === z.id).fx || []).find((q) => q.effects[0] === 'mosaic'); await undo(); await undo();
    return !!g && g.id !== f.id && g.strength === 0.8 && g.mask.shape === 'circle' && g.mask.h === 0.3 || [f, g]; });
  await step('片段滤镜的强度：老数据显示 100%、调曝光画面不变淡；拖到 50% 才真的变淡', async () => {
    const [, , z] = await main(), one = async () => (await main()).find((q) => q.id === z.id).grade, rgb = () => c.evaluate(() => { const k = document.querySelector('.stagebox canvas'), d = k.getContext('2d').getImageData(0, 0, k.width, k.height).data; let a = 0; for (let i = 0; i < d.length; i += 4) a += Math.abs(d[i] - d[i + 2]); return a / (d.length / 4); });
    await seek(9.4); await ops(['set_clip', { clipId: z.id, patch: { grade: { look: '', exposure: 0 } } }]); const none = await rgb(); await ops(['set_clip', { clipId: z.id, patch: { grade: { look: 'mono', intensity: 0.5, lookMix: false } } }]); const full = await rgb(); await click('V1', 8.3);
    if (!(await grp('调色').locator('.look-grid').isVisible().catch(() => false))) await grp('调色').getByText('滤镜、锐化、暗角').click(); const shown = await num('调色', '强度').inputValue(); await type('调色', '曝光', 1); const kept = await one(); await type('调色', '强度', 50); await seek(9.4); const half = await rgb(), now = await one(); await shot('片段滤镜强度');
    return /100/.test(shown) && !kept.lookMix && now.lookMix && now.intensity === 0.5 && full < none * 0.1 && half > none * 0.35 && half < none * 0.65 || [shown, kept, now, none, full, half]; });
  await step('真的拖「强度」滑条：80%、20%，画面颜色跟着变', async () => {
    const rgb = () => c.evaluate(() => { const k = document.querySelector('.stagebox canvas'), d = k.getContext('2d').getImageData(0, 0, k.width, k.height).data; let a = 0; for (let i = 0; i < d.length; i += 4) a += Math.abs(d[i] - d[i + 2]); return a / (d.length / 4); }), z = (await main())[2].id, got = [];
    const r = grp('调色').locator('input[type=range][aria-label="强度"]'); await r.scrollIntoViewIfNeeded();
    for (const to of [0.8, 0.2]) { const b = await r.boundingBox(), v = +(await r.inputValue()), y = b.y + b.height / 2, X0 = (q) => b.x + 7 + q * (b.width - 14); await drag([X0(v), y], [X0(to), y]); await sleep(300); got.push([(await main()).find((q) => q.id === z).grade.intensity, await rgb()]); }
    const [[a, ca], [d, cd]] = got; return Math.abs(a - 0.8) < 0.08 && Math.abs(d - 0.2) < 0.08 && cd > ca * 2 || got; });
  // ---------- 声音把手和特效条、转场条不抢鼠标（合并 AE-17 后加） ----------
  await step('带声音的复合片段上有特效条：点条选中特效，条上方的横线调音量，转场条照样能拉', async () => {
    const f = `${data}/带声.mp4`; require('child_process').execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', '-i', `${MEDIA}/实拍1.mp4`, '-f', 'lavfi', '-i', 'sine=300:d=8', '-t', '6', '-c:v', 'copy', '-c:a', 'aac', f]);
    await api(`/projects/${id}/media`, { paths: [f] }); const s0 = Math.max(...(await P()).tracks.flatMap((t) => t.clips.map((x) => x.startUs + x.durationUs))), mt = (await P()).tracks.find((t) => t.main).id;
    const [v] = await ops(['add_clip', { mediaId: await mid('带声'), trackId: mt, durationUs: 3 * US }]); const [k] = await ops(['create_compound', { clipIds: v.clipIds }]); const cid = k.clipIds[0];
    const get = async () => (await P()).tracks.flatMap((t) => t.clips).find((x) => x.id === cid); const st = (await get()).startUs / US;
    const [fx] = await ops(['add_effect', { effect: 'blur', clipId: cid }], ['set_clip', { clipId: cid, patch: { transitionIn: { kind: 'dissolve', durationUs: US } } }]); void s0; await sleep(300);
    await click('V1', st + 2, false); const sel = await sub(); await shot('声音线和特效条');
    const [bx, by] = await at('V1', st + 2, true); await drag([bx, by], [bx, by - 12]); const v1 = (await get()).volume, t1 = await title(); // 按着特效条上下拖：不能改到音量
    await click('V1', st + 1.4, false); await click('V1', st + 1.4, false); const h = await row('V1'), up = 17; let hitY = 0;
    for (let d = up; d < 45 && !hitY; d++) { await c.mouse.move(bx, h.y + h.h - d); await sleep(20); if (/ns-resize|row-resize/.test(await c.locator('.tl-scroll canvas').evaluate((e) => e.style.cursor))) hitY = d; }
    await drag([bx, h.y + h.h - hitY - 3], [bx, h.y + h.h - hitY + 9]); const v2 = (await get()).volume ?? 1, still = (await get()).fx[0].id === fx.clipIds[0];
    const ty = (await at('转场', st + 0.3))[1]; await click('转场', st + 0.3); await drag([await X(st + 1) - 3, ty], [await X(st + 0.6) - 3, ty]); const e = await get();
    return /复合片段/.test(sel) && (v1 ?? 1) === 1 && t1 === '模糊' && hitY > up && v2 < 1 && still && e.transitionIn.durationUs > 0.4 * US && e.transitionIn.durationUs < 0.7 * US && !e.fadeInUs || [sel, v1, t1, hitY, v2, still, e.transitionIn, e.fadeInUs]; });
  await step('没有页面报错，界面不横向溢出', async () => { const w = await c.evaluate(() => document.documentElement.scrollWidth - innerWidth); return !errs.length && w <= 0 || [errs, w]; });
  console.log(`${VW}×${VH}：${res.filter(Boolean).length}/${res.length}`); await b.close(); process.exit(res.every(Boolean) ? 0 : 1);
})().catch((e) => { console.error(e); process.exit(2); });
