// 预览和成片逐像素比对：白色片段加各种蒙版叠在灰底上，取播放器画布和成片同一帧，交给 compare.py。
// 用法 node compare.cjs <cut-engine> <界面 dist> <素材目录> <输出目录>
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn, execFileSync } = require('child_process');
(async () => {
  const [, , BIN, UI, MEDIA, OUT] = process.argv, US = 1e6; fs.mkdirSync(OUT, { recursive: true }); const O = fs.realpathSync(OUT), data = fs.mkdtempSync(os.tmpdir() + '/ae16c-'), sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']); const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin;
  const token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
  const made = await api('/projects', { name: '比对', ratio: '16:9' }), id = (made.project || made).id; await api(`/projects/${id}/media`, { paths: ['白', '灰'].map((n) => `${MEDIA}/${n}.mp4`) });
  const P = async () => (await api('/projects/' + id)).project, media = (await P()).media, mid = (n) => media.find((m) => m.name.startsWith(n)).id;
  const ops = async (l) => (await api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) })).results;
  const tr = (x, y, scale, rotation, o) => ({ transform: { x, y, scale, rotation, opacity: 1, ...o } });
  const CASES = [
    ['线性 转 20 度', { shape: 'linear', y: 0.2, rotation: 20 }], ['镜面', { shape: 'mirror', h: 0.4, rotation: -30 }], ['圆形', { shape: 'circle', h: 0.7, x: 0.3 }],
    ['矩形圆角 片段旋转缩放', { shape: 'rect', w: 0.5, h: 0.6, round: 0.5, rotation: 15 }, tr(0.2, -0.1, 0.8, 25)], ['爱心 反转', { shape: 'heart', h: 0.8, invert: true }], ['星形 片段镜像', { shape: 'star', h: 0.9, x: 0.2, rotation: 10 }, tr(0, 0, 1, 0, { flipX: true })],
    ['圆形羽化 30%', { shape: 'circle', h: 0.5, feather: 0.3 }], ['矩形羽化 8% 裁剪', { shape: 'rect', w: 0.6, h: 0.5, feather: 0.08 }, { crop: { l: 0.2, t: 0, r: 0.1, b: 0.1 } }],
    ['倒放 变速', { shape: 'star', h: 0.6 }, { reversed: true, speed: 2 }], ['半透明', { shape: 'heart', h: 0.6 }, tr(0, 0, 1, 0, { opacity: 0.5 })], ['混合 变暗', { shape: 'circle', h: 0.6, invert: true }, { blend: 'darken' }],
    ['转场中', { shape: 'circle', h: 0.8 }, { transitionIn: { kind: 'dissolve', durationUs: US } }], ['擦除转场中', { shape: 'rect', w: 0.8, h: 0.8 }, { transitionIn: { kind: 'wipe_right', durationUs: US } }],
    ['关键帧：移动 转动 放大', { shape: 'star', h: 0.4 }, {}, 1], ['蒙版和片段都有关键帧', { shape: 'rect', w: 0.3, h: 0.5 }, {}, 2], ['特效轨 心跳', { shape: 'circle', h: 0.6 }, {}, 0, 'pulse'], ['纯色', { shape: 'heart', h: 0.7 }, null],
  ];
  await ops([['add_clip', { mediaId: mid('灰'), durationUs: CASES.length * US }], ['add_track', { kind: 'video', name: '上' }]]); const top = (await P()).tracks.find((t) => t.name === '上').id;
  for (let i = 0; i < CASES.length; i++) {
    const [, mask, more, keys, fx] = CASES[i], at = { trackId: top, startUs: i * US };
    const [r] = await ops([more === null ? ['add_solid', { ...at, durationUs: US, color: '#ffffff' }] : ['add_clip', { ...at, mediaId: mid('白'), inUs: US, durationUs: (more?.speed || 1) * US }]]), clipId = r.clipIds[0];
    await ops([['set_clip', { clipId, patch: { ...more, mask } }]]); const k = (property, a, b, ease) => ops([['add_keyframe', { clipId, property, atUs: 0, value: a, ease }], ['add_keyframe', { clipId, property, atUs: US, value: b }]]);
    if (keys) { await k('maskX', -0.8, 0.8, 'inout'); await k('maskRotation', 0, 90); await k('maskH', 0.3, 1); } if (keys === 2) { await k('rotation', 0, 60); await k('scale', 0.6, 1.4); }
    if (fx) await ops([['add_effect', { effect: fx, startUs: i * US, durationUs: US }]]);
  }
  const secs = CASES.map((_, i) => i + 0.4), wait = async (o) => { const j = await api('/exports', { projectId: id, options: { dir: O, resolution: 'source', quality: 'max', format: 'mp4', codec: 'h264', ...o } }), jid = (j.job || j).id; for (;;) { const l = await api('/exports'), x = (l.jobs || l).find((v) => v.id === jid); if (x.status === 'done') return x.output; if (x.status === 'failed') throw Error(x.error); await sleep(300); } };
  const b = await chromium.launch(), c = await (await b.newContext({ viewport: { width: 1600, height: 1000 } })).newPage(); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(800);
  const file = await wait({ name: '成片' }); // 导出时界面开着，和真实使用一样
  await c.getByRole('button', { name: '放大预览' }).click(); await sleep(400);
  const fps = (await P()).fps, F = secs.map((s) => Math.round(s * fps));
  await c.keyboard.press('Home'); let now = 0;
  for (let i = 0; i < F.length; i++) {
    for (; now + fps <= F[i]; now += fps) await c.keyboard.press('Shift+ArrowRight'); for (; now < F[i]; now++) await c.keyboard.press('ArrowRight'); await sleep(450);
    fs.writeFileSync(`${O}/p${i}.png`, Buffer.from((await c.evaluate(() => document.querySelector('.stagebox canvas').toDataURL('image/png'))).split(',')[1], 'base64'));
  }
  const cv = await c.evaluate(() => { const k = document.querySelector('.stagebox canvas'); return [k.width, k.height]; }); await b.close(); eng.kill();
  execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', '-i', file, '-vf', `select='${F.map((f) => `eq(n,${f})`).join('+')}',scale=${cv[0]}:${cv[1]}:flags=area:in_color_matrix=bt709,format=gray`, '-fps_mode', 'passthrough', '-start_number', '0', `${O}/e%d.png`]);
  fs.writeFileSync(`${O}/cases.json`, JSON.stringify(CASES.map((x) => x[0])));
  process.exitCode = require('child_process').spawnSync('python3', [__dirname + '/compare.py', O, String(1920 / cv[0])], { stdio: 'inherit' }).status;
})().catch((e) => { console.error(e); process.exit(2); });
