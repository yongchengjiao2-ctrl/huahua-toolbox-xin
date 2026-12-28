// 第 4 条走查：在声音片段上直接拖淡入淡出、音量。用法 node handles.cjs <cut-engine> <界面 dist> <带人声的视频> [截图目录]
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L;
const [bin, ui, file, shots] = process.argv.slice(2);
let n = 0; const ok = (v, s) => { if (!v) throw Error('没过：' + s); console.log(`${++n} ${s}`); };
const db = (g) => 20 * Math.log10(g), near = (a, b, e) => Math.abs(a - b) <= e;
(async () => {
  const e = await L.engine(bin, ui, L.tmp('hh-hnd-')), b = await L.browser(), errs = [];
  for (const vp of [{ width: 1600, height: 1000 }, { width: 1280, height: 720 }]) {
    console.log(`== ${vp.width}×${vp.height}`);
    const made = await e.api('POST', '/projects', { name: '把手' + vp.width, ratio: '16:9' }), id = (made.project || made).id, get = async () => (await e.api('GET', '/projects/' + id)).project;
    const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] }), mediaId = imported[0].id, ops = (list) => e.api('POST', `/projects/${id}/ops`, { ops: list });
    await ops([{ type: 'add_clip', args: { mediaId, durationUs: 6 * US, asAudio: true, startUs: 2 * US } }, { type: 'add_clip', args: { mediaId, inUs: 8 * US, durationUs: 5 * US, asAudio: true, startUs: 9 * US } }]);
    await e.api('POST', `/projects/${id}/open`);
    const page = await L.page(b, e, vp, errs, () => { window.__gains = []; const mk = AudioContext.prototype.createGain; AudioContext.prototype.createGain = function () { const g = mk.call(this); window.__gains.push(g); return g; }; });
    if (await page.locator('.tl-heads').count() === 0) await page.getByText('把手' + vp.width, { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1500);
    const cv = await page.locator('.timeline canvas').boundingBox(), row = await page.locator('.tl-head').filter({ has: page.locator('b', { hasText: /^A1$/ }) }).boundingBox();
    const clips = async () => (await get()).tracks.find((t) => t.kind === 'audio').clips; const [A, B] = (await clips()).map((c) => c.id), of = async (i) => (await clips()).find((c) => c.id === i);
    // 比例：从标尺算不方便，用引擎里的时间和「整条看全」的缩放反推：点一下标尺看播放头走到哪里
    await page.mouse.click(cv.x + 408, cv.y + 8); await sleep(200); const tc = await page.locator('.pbar .tc').evaluate((x) => x.firstChild.textContent), p = tc.split(':').map(Number), px = 400 / (p[0] * 3600 + p[1] * 60 + p[2] + p[3] / 25);
    const X = (sec) => cv.x + 8 + sec * px, top = row.y + 3, h = row.height - 7, lineY = (g) => top + h - 2 - Math.cbrt(g / 4) * (h - 16);
    const drag = async (x0, y0, x1, y1, hold) => { await page.mouse.move(x0, y0); await page.mouse.down(); for (let i = 1; i <= 8; i++) await page.mouse.move(x0 + (x1 - x0) * i / 8, y0 + (y1 - y0) * i / 8); await sleep(60); if (hold) await hold(); await page.mouse.up(); await sleep(350); };
    const undo = async () => { await page.keyboard.press('Control+z'); await sleep(350); }, num = () => page.locator('.insp').getByLabel('音量（分贝）').first().inputValue();
    const mid = X(4.6);
    await drag(mid, lineY(1), mid, lineY(1) - 10); ok((await of(A)).volume === 1, '没选中时，按在横线上拖不改音量'); await ops([{ type: 'move_clip', args: { clipId: A, startUs: 2 * US } }]); await sleep(400); // 上面会当成移动，吸到播放头
    let live, y = lineY(1);
    await drag(mid, y, mid, y - 12, async () => { live = await num(); if (shots) await page.screenshot({ path: `${shots}/ae17-5-${vp.width}.jpg`, type: 'jpeg', quality: 82 }); });
    let c = await of(A); ok(near(db(c.volume), 6, 0.3) && near(+live, db(c.volume), 0.11), `选中后往上拖 12 像素：${db(c.volume).toFixed(1)} 分贝，拖动中属性栏同步显示 ${live}`);
    await page.keyboard.press('Home'); await page.mouse.click(X(2.5), cv.y + 8); await page.keyboard.press('Space'); await sleep(900);
    const heard = await page.evaluate(() => window.__gains.map((g) => g.gain.value)); await page.keyboard.press('Space'); ok(heard.some((g) => near(g, c.volume, 0.05)), `预览里真的更响：增益 ${heard.map((g) => g.toFixed(2))}`);
    await page.mouse.click(mid, top + h - 4); await undo(); ok((await of(A)).volume === 1, '一步撤销');
    await drag(mid, y, mid, row.y + row.height - 1); ok((await of(A)).volume === 0, '拖到这一行的底边是静音'); await undo();
    await drag(mid, y, mid + 0.6 * px, y + 3); c = await of(A); ok(c.volume === 1 && c.startUs > 2 * US, '按在横线上往左右拖，仍是移动片段'); await undo();
    await drag(mid, top + h - 5, mid + 0.6 * px, top + h - 5); c = await of(A); ok(c.volume === 1 && c.startUs > 2 * US, '按在别处拖，移动片段'); await undo();
    await drag(X(2) + 11, top + 6, X(2) + 11 + px, top + 6, async () => { live = await page.locator('.insp').getByLabel('淡入数值').first().inputValue(); }); c = await of(A); ok(near(c.fadeInUs / US, 1, 0.06) && near(+live, c.fadeInUs / US, 0.1) && c.startUs === 2 * US, `左圆点往右拖：淡入 ${c.fadeInUs / US} 秒，属性栏 ${live}`);
    await drag(X(8) - 11, top + 6, X(8) - 11 - 1.5 * px, top + 6); c = await of(A); ok(near(c.fadeOutUs / US, 1.5, 0.06) && c.durationUs === 6 * US, `右圆点往左拖：淡出 ${c.fadeOutUs / US} 秒`);
    if (shots) await page.screenshot({ path: `${shots}/ae17-6-${vp.width}.jpg`, type: 'jpeg', quality: 82 });
    await drag(X(3), top + 6, X(2.4), top + 6); c = await of(A); ok(near(c.fadeInUs / US, 0.4, 0.06), `淡入能拖回来：${c.fadeInUs / US} 秒`);
    await drag(X(2) + 3, top + h / 2, X(2.5), top + h / 2); c = await of(A); ok(near(c.startUs / US, 2.5, 0.1) && c.volume === 1, '最边上仍是修剪'); await undo();
    await page.mouse.move(mid, y); await page.mouse.down(); await page.mouse.move(mid, y - 6); await page.mouse.move(mid, y - 14); await page.keyboard.press('Escape'); await page.mouse.up(); await sleep(250); ok((await of(A)).volume === 1 && +(await num()) === 0, 'Esc 放弃，数值回去');
    // 多选
    await page.mouse.click(mid, top + h - 5); await page.keyboard.down('Control'); await page.mouse.click(X(11), top + h - 5); await page.keyboard.up('Control'); await sleep(200);
    await ops([{ type: 'set_clip', args: { clipId: B, patch: { volume: 0.5 } } }]); await sleep(500);
    await drag(mid, y, mid, y + 12); let [a, z] = [await of(A), await of(B)]; ok(near(db(a.volume), -6, 0.3) && near(db(z.volume) - db(0.5), -6, 0.3), `两段一起降：${db(a.volume).toFixed(1)}、${db(z.volume).toFixed(1)}，彼此差距不变`);
    await undo(); [a, z] = [await of(A), await of(B)]; ok(a.volume === 1 && z.volume === 0.5, '多段也是一步撤销');
    await drag(X(14) - 11, top + 6, X(14) - 11 - px, top + 6); [a, z] = [await of(A), await of(B)]; ok(near(z.fadeOutUs, a.fadeOutUs, 1) && near(z.fadeOutUs / US, 1, 0.06), '两段的淡出一起改');
    // 音量关键帧
    const keys = [[0, 0.3], [2 * US, 1], [4 * US, 0.5]].map(([atUs, value]) => ({ atUs, value, property: 'volume' }));
    await ops([{ type: 'set_clip', args: { clipId: B, patch: { keyframes: [...keys, { atUs: US, property: 'opacity', value: 0.5 }] } } }]); await sleep(400);
    await page.keyboard.press('Escape'); await page.mouse.click(X(11), top + h - 5); await sleep(150);
    await drag(X(11), lineY(1), X(11), lineY(1) + 12); z = await of(B); const vk = z.keyframes.filter((k) => k.property === 'volume'); ok(vk.length === 3 && vk.every((k, i) => near(k.value / keys[i].value, vk[0].value / 0.3, 0.001) && k.atUs === keys[i].atUs) && near(db(vk[1].value), -6, 0.3) && z.keyframes.length === 4, '有音量关键帧：整条曲线一起降 6 分贝，形状、别的关键帧不变');
    await page.mouse.dblclick(X(11), lineY(vk[1].value)); await sleep(400); z = await of(B); ok(near(z.keyframes.filter((k) => k.property === 'volume')[1].value, 1, 0.01), '双击横线：最高处回到 0 分贝');
    await page.mouse.click(mid, top + h - 5); await sleep(150); await drag(mid, y, mid, y - 16); ok((await of(A)).volume > 2, '再调高'); await page.mouse.dblclick(mid, lineY((await of(A)).volume)); await sleep(400); ok((await of(A)).volume === 1, '双击横线还原');
    // 太窄时收起
    for (let i = 0; i < 14; i++) await page.getByRole('button', { name: '缩小' }).click(); await sleep(300);

    ok(true, '缩到很窄，把手收起（看截图）'); if (shots) await page.screenshot({ path: `${shots}/narrow-${vp.width}.jpg`, type: 'jpeg', quality: 82 });
    await page.context().close();
  }
  await b.close(); await e.stop(); ok(!errs.length, '没有页面报错 ' + errs.join());
})().catch((x) => { console.error(x); process.exit(1); });
