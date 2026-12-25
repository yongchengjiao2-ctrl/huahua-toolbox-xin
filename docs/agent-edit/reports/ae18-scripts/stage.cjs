// 画布边界走查：画布内外分得清，画面伸出画布看得到、抓得住，边线不进画面。用法 node stage.cjs <cut-engine> <界面 dist> <素材目录（ae16-scripts/media.sh 生成）> <截图目录>；窗口用 VW、VH
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn, execFileSync } = require('child_process');
(async () => {
  const [, , BIN, UI, MEDIA, OUT] = process.argv, VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), US = 1e6, sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  fs.mkdirSync(OUT, { recursive: true }); const data = fs.mkdtempSync(os.tmpdir() + '/ae18s-');
  const eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']); process.on('exit', () => eng.kill());
  const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin, token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
  const made = await api('/projects', { name: '画布走查', ratio: '16:9' }), id = (made.project || made).id, P = async () => (await api('/projects/' + id)).project;
  await api(`/projects/${id}/media`, { paths: [`${MEDIA}/实拍0.mp4`, `${MEDIA}/实拍1.mp4`] }); const media = (await P()).media;
  const ops = async (...l) => { const r = (await api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) })).results; await sleep(300); return r; };
  for (const i of [0, 1, 0]) await ops(['add_clip', { mediaId: media[i].id, durationUs: 3 * US }]);
  await ops(['add_text', { text: '字幕大小不变', startUs: 0, durationUs: 9 * US }]);
  const main = async () => (await P()).tracks.find((t) => t.main).clips, [A, B] = (await main()).map((c) => c.id), T = async (t) => ops(['set_clip', { clipId: A, patch: { transform: { x: 0, y: 0, scale: 1, rotation: 0, ...t } } }]);
  const b = await chromium.launch(), c = await (await b.newContext({ viewport: { width: VW, height: VH }, permissions: ['clipboard-read'] })).newPage(); c.setDefaultTimeout(5000); const errs = [], res = [];
  c.on('pageerror', (e) => errs.push(e.message)); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(1000);
  const step = async (name, f) => { let why; try { const r = await f(); why = r === true ? '' : JSON.stringify(r); } catch (e) { why = e.message.slice(0, 300); } res.push(!why); console.log(why ? '✗' : '✓', name, why); if (why) await c.screenshot({ path: `${OUT}/fail-${res.length}-${VW}.png` }); };
  const shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.jpg`, type: 'jpeg', quality: 82 });
  const cv = () => c.locator('.stagebox > canvas').boundingBox(), stage = () => c.locator('.stagebox').boundingBox();
  const X = async (s) => { const z = Math.exp(+(await c.locator('.tl-zoom input').inputValue())), g = await c.locator('.tl-scroll canvas').boundingBox(), sl = await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft); return [g.x + 8 + s * z - sl, g.y + 10]; };
  const seek = async (s) => { await c.mouse.click(...(await X(s))); await sleep(500); };
  const row = async (n) => c.locator('.tl-head').evaluateAll((l, n) => l.map((e) => { const r = e.getBoundingClientRect(); return { n: e.querySelector('b').textContent, y: r.top + r.height / 2 - 8 }; }).find((x) => x.n === n).y, n);
  const pick = async (s) => { await c.mouse.click((await X(s + 0.4))[0], await row('V1')); await sleep(350); };
  const drag = async (x, y, dx, dy) => { await c.mouse.move(x, y); await c.mouse.down(); await c.mouse.move(x + dx / 2, y + dy / 2, { steps: 4 }); await c.mouse.move(x + dx, y + dy, { steps: 4 }); await sleep(100); await c.mouse.up(); await sleep(500); };
  const theme = (dark) => c.evaluate((d) => { for (const e of document.querySelectorAll('.hh-dark, .hh-light')) { e.classList.toggle('hh-dark', d); e.classList.toggle('hh-light', !d); } }, dark);
  /** 屏幕上的真实像素：几个点的颜色 */
  const seen = async (...pts) => { const f = `${OUT}/.px${VW}.png`; fs.writeFileSync(f, await c.screenshot()); const raw = execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-i', f, '-vf', 'format=rgb24', '-f', 'rawvideo', '-'], { maxBuffer: 1 << 28 }); fs.rmSync(f); return pts.map(([x, y]) => { const i = (Math.round(y) * VW + Math.round(x)) * 3; return [raw[i], raw[i + 1], raw[i + 2]]; }); };
  const lum = ([r, g, b]) => 0.2126 * r + 0.7152 * g + 0.0722 * b, tf = async () => (await main())[0].transform;
  const grips = async () => { const s = await stage(); return (await Promise.all((await c.locator('.sbox:not([hidden]) [data-handle]').all()).map((h) => h.boundingBox()))).filter((r) => r && r.x + r.width / 2 > s.x && r.y + r.height / 2 > s.y && r.x + r.width / 2 < s.x + s.width && r.y + r.height / 2 < s.y + s.height); };

  // ---------- 画布内外 ----------
  const ratios = [['16:9', '横'], ['9:16', '竖'], ['1:1', '方']], cases = [['66%', { scale: 0.66 }], ['150%', { scale: 1.5 }], ['转15度', { rotation: 15 }], ['左转90度', { rotation: -90 }]];
  for (const [r, rn] of ratios) {
    await ops(['set_project', { ratio: r }]); await sleep(400);
    for (const dark of [true, false]) {
      await theme(dark); await seek(1); await pick(1); const th = dark ? '深' : '浅';
      for (const [n, t] of cases) {
        await T(t); await sleep(250); await shot(`${rn}-${th}-${n}`);
        if (n === '66%') await step(`${r} ${th}色：画布黑底和外面分得开，边线看得见`, async () => {
          const v = await cv(), y = v.y + v.height * 0.06, x0 = Math.round(v.x), [inn, line, out] = await seen([x0 + 3, y], [x0 - 1, y], [x0 - 8, y]);
          console.log(`    画布内 ${inn}，边线 ${line}，画布外 ${out}`); return lum(out) - lum(inn) >= 35 && Math.abs(lum(line) - lum(out)) >= 25 || [inn, line, out]; });
        if (n === '150%') await step(`${r} ${th}色：放大后伸出画布，外面有斜纹、把手抓得到`, async () => {
          const v = await cv(), y = v.y + v.height * 0.4, [a] = [await seen(...Array.from({ length: 10 }, (_, i) => [v.x - 2 - i, y]))], g = (await grips()).length, spread = Math.max(...a.map(lum)) - Math.min(...a.slice(1).map(lum));
          return g === 5 && spread >= 12 || [g, spread]; });
      }
    }
  }
  await theme(true); await ops(['set_project', { ratio: '16:9' }]); await T({}); await seek(1); await pick(1); await shot('铺满');
  await step('画面铺满时四周留白一样自然：12 像素，边线在画布外', async () => { const s = await stage(), v = await cv(); return Math.min(v.x - s.x, v.y - s.y) <= 13 && Math.min(v.x - s.x, v.y - s.y) >= 11 || [s, v]; });

  // ---------- 边线不进画面 ----------
  await step('画布最边上一圈没有边线，成片也没有', async () => {
    await T({ scale: 0.66 }); await sleep(300);
    const edge = await c.evaluate(() => { const k = document.querySelector('.stagebox > canvas'), g = k.getContext('2d'), W = k.width, H = k.height; return Math.max(...[[0, 0, W, 1], [0, H - 1, W, 1], [0, 0, 1, H], [W - 1, 0, 1, H]].flatMap((r) => [...g.getImageData(...r).data].filter((_, i) => i % 4 < 3))); });
    const j = await api('/exports', { projectId: id, options: { dir: fs.realpathSync(OUT), name: '成片' + VW, resolution: '720p', quality: 'high', format: 'mp4', codec: 'h264' } }), jid = (j.job || j).id; let out;
    for (;;) { const l = await api('/exports'), x = (l.jobs || l).find((v) => v.id === jid); if (x.status === 'done') { out = x.output; break; } if (x.status === 'failed') throw Error(x.error); await sleep(300); }
    const raw = execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-ss', '1', '-i', out, '-frames:v', '1', '-vf', 'crop=iw:4:0:0,format=gray', '-f', 'rawvideo', '-']); fs.rmSync(out); const film = Math.max(...raw); return edge <= 2 && film <= 4 || [edge, film]; });

  // ---------- 伸出、移出画布 ----------
  await step('150% 时在画面里按住能拖', async () => { await T({ scale: 1.5 }); const v = await cv(); await drag(v.x + v.width / 2, v.y + v.height * 0.4, 60, 0); const x = (await tf()).x; return Math.abs(x - 120 / v.width) < 0.02 || x; });
  await step('150% 时拖把手能缩回来', async () => { await T({ scale: 1.5 }); const [h] = [await c.locator('.sbox:not([hidden]) [data-handle="se"]').boundingBox()], v = await cv(); await drag(h.x + 5, h.y + 5, -v.width / 8, -v.height / 8); const s = (await tf()).scale; await shot('把手缩回'); return s < 1.45 && s > 0.9 || s; });
  await step('移到右边只剩一条：选框和把手还在，能拖回来', async () => { await T({ x: 1.7 }); const n = (await grips()).length, v = await cv(); await shot('移出大半'); await drag(v.x + v.width - 20, v.y + v.height * 0.5, -v.width / 4, 0); const x = (await tf()).x; return n >= 2 && x < 1.3 || [n, x]; });
  await step('整个移出画布：说明原因，点「移回中间」一步还原，能撤销', async () => { await T({ x: 2.3, scale: 0.8 }); await sleep(300); const note = await c.locator('.stage-note').innerText(); await shot('移出画布'); await c.locator('.stage-note button').click(); await sleep(400); const a = await tf(), hid = await c.locator('.stage-note').isHidden(); await c.getByRole('button', { name: '撤销', exact: true }).click(); await sleep(400); const u = await tf(); return /移到画布外面/.test(note) && !a.x && a.scale === 0.8 && u.x === 2.3 && hid || [note, a, u, hid]; });
  await step('对齐九宫格：66% 时贴住画布的边', async () => { await T({ scale: 0.66 }); const bad = []; for (const [n, x, y] of [['左上', -1, 1], ['正中', 0, 0], ['右下', 1, -1]]) { await c.locator(`.nine [aria-label="对齐到${n}"]`).click(); await sleep(350); const t = await tf(); if (Math.abs(t.x - x * 0.34) > 0.01 || Math.abs(t.y - y * 0.34) > 0.01) bad.push([n, t.x, t.y]); if (n !== '正中') await shot('对齐' + n); } return !bad.length || bad; });

  // ---------- 只改选中的这一段 ----------
  await step('缩放第 1 段，第 2 段没变；属性栏写明第几段', async () => { await T({ scale: 0.66 }); const a = await c.locator('.ins-h small').innerText(); await seek(4); await pick(4); const s2 = await c.locator('.ins-h small').innerText(), clips = await main(); await shot('第二段没变'); return /第 1 段/.test(a) && /第 2 段/.test(s2) && (clips.find((x) => x.id === B).transform.scale ?? 1) === 1 || [a, s2]; });
  await step('Ctrl+滚轮改的是片段的大小，画布不变，提示写「画面 …%」', async () => { await seek(1); await pick(1); const v = await cv(); await c.mouse.move(v.x + v.width / 2, v.y + v.height / 2); await c.keyboard.down('Control'); await c.mouse.wheel(0, -200); await sleep(80); const tip = await c.locator('.stip').innerText(); await c.keyboard.up('Control'); await sleep(900); const w = await cv(), s = (await tf()).scale; return /^画面 \d+%/.test(tip) && s > 0.68 && w.width === v.width && w.x === v.x || [tip, s, v, w]; });
  await step('放大预览：底色、边线一样，把手抓得到', async () => { await T({ scale: 1.5 }); await c.getByRole('button', { name: '放大预览' }).click(); await sleep(500); const g = (await grips()).length; await shot('放大预览-150%'); await T({ scale: 0.66 }); const v = await cv(), y = v.y + 30, [i, l, o] = await seen([v.x + 4, y], [Math.round(v.x) - 1, y], [v.x - 8, y]); await shot('放大预览-66%'); await c.getByRole('button', { name: '退出放大' }).click(); return g === 5 && lum(o) - lum(i) >= 35 && lum(l) - lum(o) >= 25 || [g, i, l, o]; });
  await step('没有页面报错，界面不横向溢出', async () => { const o = await c.evaluate(() => document.documentElement.scrollWidth > innerWidth); return !errs.length && !o || [errs, o]; });
  console.log(`${VW}×${VH}：${res.filter(Boolean).length}/${res.length}`); await b.close(); eng.kill(); process.exit(res.every(Boolean) ? 0 : 1);
})().catch((e) => { console.error(e); process.exit(1); });
