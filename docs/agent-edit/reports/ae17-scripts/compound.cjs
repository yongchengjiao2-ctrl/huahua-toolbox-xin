// 复合片段里的声音走查：倒放、手柄、重复原声、字幕微调。用法 node compound.cjs <cut-engine> <界面 dist> <带人声的视频> [截图目录]；窗口用 VW、VH
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L, [bin, ui, file, shots] = process.argv.slice(2);
const vp = { width: +(process.env.VW || 1600), height: +(process.env.VH || 1000) }, db = (g) => 20 * Math.log10(g), near = (a, b, e) => Math.abs(a - b) <= e;
let n = 0; const ok = (v, s) => { if (!v) throw Error('没过：' + s); console.log(`${++n} ${s}`); };
(async () => {
  const e = await L.engine(bin, ui, L.tmp('hh-cmp-')), b = await L.browser(), errs = [];
  const made = await e.api('POST', '/projects', { name: '复合', ratio: '16:9' }), id = (made.project || made).id, get = async () => (await e.api('GET', '/projects/' + id)).project;
  const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] }), mediaId = imported[0].id, ops = async (list) => e.api('POST', `/projects/${id}/ops`, { ops: list.map(([type, args]) => ({ type, args })) });
  let r = await ops([['add_clip', { mediaId, inUs: 2 * US, durationUs: 5 * US }], ['add_clip', { mediaId, inUs: 12 * US, durationUs: 5 * US }], ['set_captions', { cues: [{ startUs: US, durationUs: US, text: '里面的字幕' }], exact: true }]]);
  const main = (p) => p.tracks.find((t) => t.main), ids = r.project.tracks.flatMap((t) => t.clips).map((c) => c.id);
  await ops([['detach_audio', { clipId: main(r.project).clips[1].id }]]); const all = (await get()).tracks.flatMap((t) => t.clips).map((c) => c.id);
  r = await ops([['create_compound', { clipIds: all }]]); const box = r.results[0].clipIds[0], outer = async () => main(await get()).clips.find((c) => c.id === box), inside = async () => (await outer()).compound.tracks;
  ok(ids.every((x) => all.includes(x)) && (await inside()).flatMap((t) => t.clips).filter((c) => c.volume === 0).length === 1, '合成复合片段，里面的静音照旧'); await e.api('POST', `/projects/${id}/open`);
  const page = await L.page(b, e, vp, errs, () => { window.__els = []; const mk = document.createElement.bind(document); document.createElement = (t, o) => { const el = mk(t, o); if (t === 'video' || t === 'audio') window.__els.push(el); return el; }; });
  if (await page.locator('.tl-heads').count() === 0) await page.getByText('复合', { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1200);
  const canvas = page.locator('.timeline canvas'), cv = await canvas.boundingBox(), row = async (k) => page.locator('.tl-head').filter({ has: page.locator('b', { hasText: new RegExp(`^${k}$`) }) }).boundingBox();
  const px = async () => Math.exp(+(await page.locator('.tl-zoom input').inputValue())), X = async (s) => cv.x + 8 + s * await px();
  const drag = async (x0, y0, x1, y1) => { await page.mouse.move(x0, y0); await page.mouse.down(); for (let i = 1; i <= 8; i++) await page.mouse.move(x0 + (x1 - x0) * i / 8, y0 + (y1 - y0) * i / 8); await sleep(60); await page.mouse.up(); await sleep(350); };
  const lineY = (b0, g) => b0.y + 3 + (b0.height - 7) - 2 - Math.cbrt(g / 4) * Math.min(23, b0.height - 23);
  // 复合片段本身的手柄
  let v = await row('V1'); await page.mouse.click(await X(3), v.y + v.height / 2); await sleep(200);
  await drag(await X(3), lineY(v, 1), await X(3), lineY(v, 1) + 12); let c = await outer(); ok(near(db(c.volume), -6, 0.3), `复合片段上直接拖音量：${db(c.volume).toFixed(1)} 分贝`);
  await drag(await X(0) + 11, v.y + 9, await X(1), v.y + 9); c = await outer(); ok(c.fadeInUs > 0.7 * US && c.fadeInUs < 1.1 * US, `复合片段拖淡入：${c.fadeInUs / US} 秒`);
  if (shots) await page.screenshot({ path: `${shots}/ae17-7-${vp.width}.jpg`, type: 'jpeg', quality: 82 });
  await page.keyboard.press('Control+z'); await sleep(300); await page.keyboard.press('Control+z'); await sleep(400); c = await outer(); ok(c.volume === 1 && !c.fadeInUs, '各一步撤销');
  await drag(await X(3), v.y + 14, await X(3), v.y - 40); let p = await get(); ok(p.tracks.some((t) => t.kind === 'video' && !t.main && t.clips.some((x) => x.id === box)) || main(p).clips[0].volume === 1, '按在别处往上拖仍是移动'); await page.keyboard.press('Control+z'); await sleep(400);
  // 倒放
  await ops([['set_clip', { clipId: box, patch: { reversed: true } }]]); const say = page.locator('.rev-say'); await say.waitFor({ timeout: 5000 }); await say.waitFor({ state: 'detached', timeout: 60000 });
  await page.keyboard.press('Home'); await sleep(700); await page.keyboard.press('Space'); await sleep(700);
  const m = await page.evaluate(() => new Promise((done) => { const cv = document.querySelector('.stagebox canvas'), s = document.createElement('canvas'); s.width = 64; s.height = 36; const g = s.getContext('2d', { willReadFrequently: true }); let last = '', frames = 0, gap = 0, at = performance.now(), n = 0, loud = 0, most = 0; const t0 = at;
    const tick = () => { g.drawImage(cv, 0, 0, 64, 36); const k = g.getImageData(0, 0, 64, 36).data.join(), now = performance.now(); if (k !== last) { last = k; frames++; gap = Math.max(gap, now - at); at = now; } const on = window.__els.filter((x) => x.src && !x.paused && !x.muted && x.volume > 0); n++; if (on.length) loud++; most = Math.max(most, on.length); now - t0 < 8000 ? requestAnimationFrame(tick) : done({ fps: +(frames / 8).toFixed(1), gap: Math.round(gap), sound: Math.round(loud / n * 100), most }); }; tick(); }));
  await page.keyboard.press('Space'); ok(m.fps >= 20 && m.sound >= 95 && m.most === 1, `倒放的复合片段：每秒 ${m.fps} 帧，最长停 ${m.gap} 毫秒，${m.sound}% 的时间有声音，同时只有 ${m.most} 路`);
  await ops([['set_clip', { clipId: box, patch: { reversed: false } }]]); await sleep(500);
  // 进里面
  v = await row('V1'); await page.mouse.dblclick(await X(3), v.y + v.height / 2); await sleep(900); ok(await page.locator('.crumbs, [aria-label*="复合"]').count() > 0 && (await page.locator('.tl-head').count()) >= 3, '双击进到里面');
  let a = await row('A1').catch(() => null); ok(!!a, '里面看得到分离出来的声音轨');
  await page.mouse.click(await X(7), a.y + a.height - 9); await sleep(200); await drag(await X(7), lineY(a, 1), await X(7), lineY(a, 1) + 12);
  const snd = async () => (await inside()).find((t) => t.kind === 'audio' && t.clips.length).clips[0]; ok(near(db((await snd()).volume), -6, 0.3), `里面的声音片段拖音量：${db((await snd()).volume).toFixed(1)} 分贝`);
  await drag(await X(10) - 11, a.y + 9, await X(9), a.y + 9); ok((await snd()).fadeOutUs > 0.7 * US, `里面拖淡出：${(await snd()).fadeOutUs / US} 秒`);
  const cap = await row('字幕'); await page.mouse.click(await X(1.5), cap.y + cap.height / 2); const shift = page.locator('.cap-shift'); await shift.waitFor(); await shift.scrollIntoViewIfNeeded(); await shift.getByRole('button', { name: '提前' }).click(); await sleep(400);
  ok((await inside()).flatMap((t) => t.clips).find((x) => x.kind === 'caption').startUs === 900000, '里面的字幕提前 100 毫秒');
  // 里面的重复：提示、修好
  const mute = (await inside()).flatMap((t) => t.clips).find((x) => x.kind === 'video' && x.volume === 0); await ops([['set_clip', { compoundId: box, clipId: mute.id, patch: { volume: 1 } }]]); const note = page.locator('.tl-echo'); await note.waitFor(); ok((await note.textContent()).includes('1 段'), '里面有重复原声时有提示');
  if (shots) await page.screenshot({ path: `${shots}/ae17-8-${vp.width}.jpg`, type: 'jpeg', quality: 82 });
  await note.getByRole('button', { name: '一键修好' }).click(); await sleep(500); ok(await note.count() === 0 && (await inside()).flatMap((t) => t.clips).find((x) => x.id === mute.id).volume === 0, '在里面一键修好');
  await b.close(); await e.stop(); ok(!errs.length, '没有页面报错 ' + errs.join());
})().catch((x) => { console.error(x); process.exit(1); });
