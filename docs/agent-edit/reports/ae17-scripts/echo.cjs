// 第 1 条走查：重音和关不掉。用法 node echo.cjs <cut-engine> <界面 dist> <带人声的视频> <截图目录>
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L;
const [bin, ui, file, shots] = process.argv.slice(2);
let n = 0; const ok = (v, s) => { if (!v) throw Error('没过：' + s); console.log(`${++n} ${s}`); };
(async () => {
  const e = await L.engine(bin, ui, L.tmp('hh-echo-')), b = await L.browser(), errs = [];
  for (const vp of [{ width: 1600, height: 1000 }, { width: 1280, height: 720 }]) {
    console.log(`== ${vp.width}×${vp.height}`);
    const made = await e.api('POST', '/projects', { name: '重音' + vp.width, ratio: '16:9' }), id = (made.project || made).id, get = async () => (await e.api('GET', '/projects/' + id)).project;
    const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] }), mediaId = imported[0].id, ops = (list, label) => e.api('POST', `/projects/${id}/ops`, { ops: list, label });
    await e.api('POST', `/projects/${id}/open`);
    const main = (p) => p.tracks.find((t) => t.main), snd = (p) => p.tracks.find((t) => t.kind === 'audio');
    // 外接工具：视频和声音各放一份
    await e.mcp('add_clip', { mediaId, durationUs: 8 * US }); await e.mcp('add_clip', { mediaId, durationUs: 8 * US, asAudio: true, startUs: 0 });
    let p = await get(); ok(main(p).clips[0].volume === 0 && snd(p).clips[0].volume === 1, '外接工具放两份，视频那份自动静音');
    // 造一份旧工程：直接把视频音量打开（和修之前的「666」一样）
    await ops([{ type: 'set_clip', args: { clipId: main(p).clips[0].id, patch: { volume: 1 } } }]);
    const page = await L.page(b, e, vp, errs, () => { window.__els = []; const mk = document.createElement.bind(document); document.createElement = (t, o) => { const el = mk(t, o); if (t === 'video' || t === 'audio') window.__els.push(el); return el; }; });
    if (await page.locator('.tl-heads').count() === 0) await page.getByText('重音' + vp.width, { exact: true }).first().click(); await page.locator('.tl-heads').waitFor(); await sleep(1200);
    const loud = () => page.evaluate(() => window.__els.filter((x) => x.src && !x.paused && !x.muted && x.volume > 0).map((x) => x.tagName));
    const note = page.locator('.tl-echo'); ok((await note.textContent()).includes('1 段原声重复'), '打开旧工程有提示');
    if (shots) await page.screenshot({ path: `${shots}/ae17-1-${vp.width}.jpg`, type: 'jpeg', quality: 80 });
    await page.keyboard.press('Space'); await sleep(900); ok((await loud()).length === 2, '修好之前两路同时响');
    await note.getByRole('button', { name: '一键修好' }).click(); await sleep(500);
    ok(await note.count() === 0 && (await loud()).join() === 'AUDIO', '一键修好后只剩声音轨一路'); ok(await page.locator('.toasts').getByText('已修好').count() === 1, '点一次只弹一条提示');
    await page.keyboard.press('Space');
    await page.keyboard.press('Control+z'); await sleep(500); ok(main(await get()).clips[0].volume === 1 && await note.count() === 1, '一步撤销，提示回来');
    await note.getByRole('button', { name: '一键修好' }).click(); await sleep(400);
    // 播放中点静音
    await page.keyboard.press('Home'); await page.keyboard.press('Space'); await sleep(700);
    const quiet = async (btn, tag) => { await page.evaluate(() => { window.__t0 = 0; addEventListener('pointerup', () => { window.__t0 = performance.now(); }, { once: true, capture: true }); window.__quiet = new Promise((r) => { const f = () => (window.__t0 && !window.__els.some((x) => x.src && !x.paused && !x.muted && x.volume > 0) ? r(performance.now() - window.__t0) : requestAnimationFrame(f)); f(); }); }); await btn.click(); return page.evaluate(() => window.__quiet); };
    const head = (k) => page.locator('.tl-head').filter({ has: page.locator('b', { hasText: new RegExp(`^${k}$`) }) });
    const ms = await quiet(head('A1').getByRole('button', { name: /^静音/ })); ok(ms < 250, `播放中静音 A1，${Math.round(ms)} 毫秒后全部没有声音`);
    await head('A1').getByRole('button', { name: /取消静音/ }).click(); await page.keyboard.press('Space');
    // 视频轨的静音按钮平时就看得见
    const v1 = head('V1').getByRole('button', { name: /^静音/ }); await page.mouse.move(vp.width / 2, 200); await sleep(400);
    ok(+(await v1.evaluate((x) => getComputedStyle(x).opacity)) === 1, '视频带声音时，V1 的静音按钮一直显示');
    await v1.click(); await sleep(400); ok(main(await get()).muted && (await head('V1').getAttribute('class')).includes('muted'), 'V1 静音后轨道头有标记');
    if (shots) await page.screenshot({ path: `${shots}/ae17-2-${vp.width}.jpg`, type: 'jpeg', quality: 80 });
    await head('V1').getByRole('button', { name: /取消静音/ }).click(); await sleep(200);
    // 右键打开视频原声，不会被自动关回去
    const cv = await page.locator('.timeline canvas').boundingBox(), row = await head('V1').boundingBox();
    await page.mouse.click(cv.x + 80, row.y + 25, { button: 'right' }); await page.getByRole('menuitem', { name: '打开声音' }).click(); await sleep(400);
    ok(main(await get()).clips[0].volume === 1 && await note.count() === 1, '右键能把视频原声打开，并提示重复');
    await page.context().close();
  }
  await b.close(); await e.stop(); ok(!errs.length, '没有页面报错 ' + errs.join());
})().catch((x) => { console.error(x); process.exit(1); });
