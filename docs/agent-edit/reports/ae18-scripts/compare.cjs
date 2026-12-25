// 预览和成片逐帧比对：同一帧取播放器画布和成片，交给 compare.py 按颜色差比较。
// 用法 node compare.cjs <cut-engine> <界面 dist> <素材目录（ae16-scripts/media.sh 生成）> <输出目录> <fx|pic|nest>（nest：每一项连同底片合成复合片段再比）
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn, execFileSync, spawnSync } = require('child_process');
(async () => {
  const [, , BIN, UI, MEDIA, OUT, SET = 'fx'] = process.argv, US = 1e6, sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  fs.rmSync(OUT, { recursive: true, force: true }); fs.mkdirSync(OUT, { recursive: true }); const O = fs.realpathSync(OUT), data = fs.mkdtempSync(os.tmpdir() + '/ae18c-');
  const eng = spawn(BIN, ['--data', data, '--ui', UI, '--addr', '127.0.0.1:0']); process.on('exit', () => eng.kill());
  const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin, token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
  // 竖拍、方形、带透明度的素材
  const ff = (...a) => execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', ...a]);
  ff('-i', `${MEDIA}/实拍1.mp4`, '-t', '3', '-vf', 'crop=404:720', '-c:v', 'libx264', '-crf', '12', '-pix_fmt', 'yuv420p', '-colorspace', 'bt709', '-color_primaries', 'bt709', '-color_trc', 'bt709', `${data}/竖.mp4`);
  ff('-f', 'lavfi', '-i', 'testsrc2=s=700x700', '-frames:v', '1', `${data}/方.png`);
  ff('-f', 'lavfi', '-i', 'color=red@0:s=600x600,format=rgba,drawbox=x=100:y=100:w=400:h=400:color=orange@1:t=fill:replace=1,drawbox=x=250:y=0:w=100:h=600:color=white@1:t=fill:replace=1', '-frames:v', '1', `${data}/透.png`);
  // 标明颜色标准：没标的高清素材，浏览器和 FFmpeg 各猜各的
  for (const n of ['实拍0', '实拍1']) ff('-i', `${MEDIA}/${n}.mp4`, '-t', '4', '-c', 'copy', '-bsf:v', 'h264_metadata=colour_primaries=1:transfer_characteristics=1:matrix_coefficients=1', `${data}/${n}.mp4`);
  const made = await api('/projects', { name: '比对', ratio: '16:9', shortSide: 720 }), id = (made.project || made).id;
  await api(`/projects/${id}/media`, { paths: [`${data}/实拍0.mp4`, `${data}/实拍1.mp4`, `${data}/竖.mp4`, `${data}/方.png`, `${data}/透.png`] });
  const P = async () => (await api('/projects/' + id)).project, media = (await P()).media, mid = (n) => media.find((m) => m.name.startsWith(n)).id;
  const ops = async (l) => (await api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) })).results;
  const tr = (x, y, scale, rotation, o) => ({ transform: { x, y, scale, rotation, opacity: 1, ...o } });
  const box = { shape: 'rect', w: 0.4, h: 0.5, x: -0.2, y: 0.1, rotation: 12 }, ring = { shape: 'circle', h: 0.5, x: 0.2 };
  // 名称、底片、片段属性、特效（on = 附在片段上）、选项：keys 片段关键帧，area 区域关键帧，noise 有随机颗粒，tol 放宽的平均差，tint 放宽的大块偏色（缩放、模糊的算法两边不完全相同）
  const FX = [
    ['模糊 矩形', '实拍0', {}, [{ effect: 'blur', strength: 0.7, mask: box }]], ['模糊 圆形羽化 反选', '实拍1', {}, [{ effect: 'blur', mask: { ...ring, feather: 0.2, invert: true } }]],
    ['模糊 整个画面', '实拍0', {}, [{ effect: 'blur' }]], ['马赛克 矩形', '实拍1', {}, [{ effect: 'mosaic', mask: box }]], ['马赛克 最强 整个画面', '实拍0', {}, [{ effect: 'mosaic', strength: 1 }], { tol: 2.4 }],
    ['光晕', '实拍1', {}, [{ effect: 'glow', strength: 0.8, mask: ring }]], ['RGB 分离', '实拍0', {}, [{ effect: 'rgb', strength: 1 }]], ['暗角', '实拍1', {}, [{ effect: 'vignette' }]],
    ['抖动', '实拍0', {}, [{ effect: 'shake' }]], ['心跳', '实拍1', {}, [{ effect: 'pulse', strength: 1 }]], ['颗粒', '实拍0', {}, [{ effect: 'grain' }], { noise: 1 }], ['故障', '实拍1', {}, [{ effect: 'glitch' }], { noise: 1 }],
    ['滤镜条 60%', '实拍0', {}, [{ effect: 'filter', look: 'cyber', grade: { intensity: 0.6 } }]], ['调节条 指定区域', '实拍1', {}, [{ effect: 'adjust', grade: { intensity: 1, exposure: 0.3, saturation: -0.6, vignette: 0.4 }, mask: box }]],
    ['区域打了关键帧', '实拍0', {}, [{ effect: 'mosaic', strength: 0.4, mask: { shape: 'circle', h: 0.4 } }], { area: 1 }],
    ['附着 模糊 片段缩放旋转', '实拍1', tr(0.2, -0.1, 0.7, 20), [{ on: 1, effect: 'blur', strength: 0.8, mask: box }]], ['附着 马赛克 竖拍', '竖', {}, [{ on: 1, effect: 'mosaic', strength: 0.4 }]],
    ['附着 马赛克 片段在动', '实拍0', {}, [{ on: 1, effect: 'mosaic', strength: 0.4, mask: ring }], { keys: 1 }], ['附着 两个叠加 裁剪 镜像', '实拍1', { crop: { l: 0.2, t: 0.1, r: 0, b: 0.1 }, ...tr(0, 0, 1, 0, { flipX: true }) }, [{ on: 1, effect: 'blur', mask: box }, { on: 1, effect: 'filter', look: 'warm' }]],
    ['附着 黑白 透明图片', '透', {}, [{ on: 1, effect: 'filter', look: 'mono' }]], ['附着 带蒙版', '实拍0', { mask: { shape: 'heart', h: 0.9 } }, [{ on: 1, effect: 'mosaic' }]], ['附着 纯色', null, tr(0.1, 0, 0.6, 0), [{ on: 1, effect: 'vignette', strength: 1 }]],
    ['附着 转场中', '实拍1', { transitionIn: { kind: 'dissolve', durationUs: US } }, [{ on: 1, effect: 'blur', mask: ring }]],
    ['片段滤镜 50%', '实拍0', { grade: { look: 'cyber', intensity: 0.5 } }, []], ['片段滤镜 30% 透明图片', '透', { grade: { look: 'mono', intensity: 0.3 } }, []], ['老数据的滤镜 全强度', '实拍1', { grade: { look: 'retro', intensity: 0.4, lookMix: false } }, []],
    ['老写法 模糊 暗角', '实拍0', { effects: ['blur', 'vignette'] }, []], ['老写法 光晕 色差', '实拍1', { effects: ['glow', 'rgb'] }, [], { tol: 2 }], ['老写法 心跳', '实拍0', { effects: ['pulse'] }, [], { tol: 2.6 }],
  ];
  const PIC = [
    ['原片 不加特效 0', '实拍0', {}, []], ['原片 不加特效 1', '实拍1', {}, []],
    ['16:9 缩小', '实拍0', tr(0, 0, 0.66, 0), []], ['16:9 放大', '实拍1', tr(0, 0, 1.5, 0), []], ['放到 6 倍', '实拍0', tr(0.3, 0.2, 6, 0), [], { tol: 2.6, tint: 12 }], ['竖拍 放大 移动', '竖', tr(-0.4, 0.2, 1.8, 0), []], ['竖拍 右转', '竖', tr(0, 0, 1, 90), []], ['方图 左转 缩小', '方', tr(0.5, -0.3, 0.7, -90), []],
    ['画中画 旋转', '实拍1', tr(0.5, 0.5, 0.35, 15), []], ['画中画 对齐左上', '方', tr(-0.6, 0.4, 0.5, 0), []], ['带蒙版 缩放 旋转', '实拍0', { ...tr(0.1, 0, 1.4, 30), mask: { shape: 'rect', w: 0.6, h: 0.6, round: 0.3 } }, []],
    ['关键帧 缩放 移动 转动', '实拍1', {}, [], { keys: 1 }], ['关键帧加蒙版', '实拍0', { mask: { shape: 'star', h: 0.8 } }, [], { keys: 1 }], ['裁剪 缩放', '实拍1', { crop: { l: 0.3, t: 0, r: 0.2, b: 0.2 }, ...tr(0, 0, 1.3, 0) }, []],
    ['纯色 缩小', null, tr(0.3, 0.3, 0.4, 0), []], ['镜像 缩放', '实拍0', tr(0, 0, 1.2, 0, { flipX: true, flipY: true }), []], ['调色 缩放', '实拍1', { ...tr(0, 0, 0.8, 0), grade: { intensity: 0.5, look: 'retro', contrast: 0.3 } }, []],
    ['背景填充 缩小', '竖', { ...tr(0, 0, 0.8, 0), background: { kind: 'blur', blur: 0.5 } }, [], { tol: 2.2, tint: 10 }], ['变速 倒放 放大', '实拍0', { speed: 2, reversed: true, ...tr(0, 0, 1.6, 0) }, []], ['转场中 缩放', '实拍1', { ...tr(0, 0, 0.6, 0), transitionIn: { kind: 'wipe_left', durationUs: US } }, []],
    ['入场动画 缩放', '实拍0', { ...tr(0, 0, 0.7, 0), anim: { combo: 'zoom_slow' } }, []],
  ];
  const small = tr(0.1, -0.1, 0.6, 15), NEST = [
    ['里面 模糊 区域', '实拍1', small, [{ effect: 'blur', strength: 0.8, mask: box }]], ['里面 模糊 整个画面', '实拍0', small, [{ effect: 'blur' }]], ['里面 模糊 羽化反选', '实拍1', small, [{ effect: 'blur', mask: { ...ring, feather: 0.2, invert: true } }]],
    ['里面 马赛克 区域', '实拍0', small, [{ effect: 'mosaic', mask: box }]], ['里面 马赛克 整个画面', '实拍1', small, [{ effect: 'mosaic' }]], ['里面 滤镜条', '实拍0', small, [{ effect: 'filter', look: 'warm' }]], ['里面 调节条 区域', '实拍1', small, [{ effect: 'adjust', grade: { intensity: 1, exposure: 0.4 }, mask: box }]],
    ['里面 心跳', '实拍0', small, [{ effect: 'pulse', strength: 1 }]], ['里面 抖动 区域', '实拍1', small, [{ effect: 'shake', mask: box }]], ['里面 暗角', '实拍1', small, [{ effect: 'vignette' }]], ['里面 RGB 分离', '实拍0', small, [{ effect: 'rgb' }]],
    ['里面 片段滤镜 40%', '实拍1', { ...small, grade: { look: 'mono', intensity: 0.4 } }, []],
    ['里面 透明图片 模糊', '透', {}, [{ effect: 'blur', strength: 0.8 }]], ['里面 附着 马赛克', '实拍0', small, [{ on: 1, effect: 'mosaic', mask: ring }]], ['里面 特效和转场', '实拍1', { ...small, transitionIn: { kind: 'dissolve', durationUs: US } }, [{ effect: 'mosaic', mask: box }]],
  ];
  const only = process.env.ONLY?.split(',').map(Number), CASES = (SET === 'pic' ? PIC : SET === 'nest' ? NEST : FX).filter((_, i) => !only || only.includes(i)); // ONLY=3,7 只跑这几项
  await ops([['add_solid', { durationUs: CASES.length * US, color: '#406080' }], ['add_track', { kind: 'video', name: '上' }]]); const top = (await P()).tracks.find((t) => t.name === '上').id;
  await ops([['add_track', { kind: 'effect', name: '效' }]]); await ops([['move_track', { trackId: (await P()).tracks.find((t) => t.name === '效').id, aboveTrackId: top }]]); // 特效轨放到最上面
  for (let i = 0; i < CASES.length; i++) {
    const [, src, more, fx, o = {}] = CASES[i], at = { trackId: top, startUs: i * US, durationUs: (more.speed || 1) * US };
    const [r] = await ops([src ? ['add_clip', { ...at, mediaId: mid(src) }] : ['add_solid', { ...at, color: '#ddccaa' }]]), clipId = r.clipIds[0];
    if (Object.keys(more).length) await ops([['set_clip', { clipId, patch: more }]]);
    const key = (c, property, a, b, ease) => ops([['add_keyframe', { clipId: c, property, atUs: 0, value: a, ease }], ['add_keyframe', { clipId: c, property, atUs: US, value: b }]]);
    if (o.keys) { await key(clipId, 'scale', 0.5, 1.3, 'inout'); await key(clipId, 'rotation', 0, 40); await key(clipId, 'x', -0.3, 0.3); }
    for (const { on, ...f } of fx) { const [e] = await ops([['add_effect', { ...f, ...(on ? { clipId } : { startUs: i * US, durationUs: US }) }]]); if (o.area) { await key(e.clipIds[0], 'maskX', -0.6, 0.6, 'inout'); await key(e.clipIds[0], 'maskH', 0.3, 0.7); } }
  }
  if (SET === 'nest') { // 特效和画面一起合成复合片段：里面的底是透明的，下面垫着蓝色，透明处要露出来
    const p = await P(), fxOf = (i) => p.tracks.flatMap((t) => (t.main ? [] : t.clips)).filter((c) => c.startUs === i * US).map((c) => c.id);
    for (let i = 0; i < CASES.length; i++) await ops([['create_compound', { clipIds: fxOf(i) }]]);
  }
  const wait = async (o) => { const j = await api('/exports', { projectId: id, options: { dir: O, resolution: 'source', quality: 'max', format: 'mp4', codec: 'h264', ...o } }), jid = (j.job || j).id; for (;;) { const l = await api('/exports'), x = (l.jobs || l).find((v) => v.id === jid); if (x.status === 'done') return x.output; if (x.status === 'failed') throw Error(x.error); await sleep(300); } };
  const b = await chromium.launch(), c = await (await b.newContext({ viewport: { width: 1288, height: 808 } })).newPage(), errs = []; c.on('pageerror', (e) => errs.push(e.message)); await c.addInitScript(() => {
    localStorage.setItem('cut-splash-off', '1');
    const make = document.createElement.bind(document), list = []; document.createElement = (n, ...a) => { const el = make(n, ...a); if (n === 'video') list.push(el); return el; };
    const raf = () => new Promise(requestAnimationFrame), done = () => list.every((v) => !v.getAttribute('src') || (!v.seeking && v.readyState >= 2));
    window.ready = async () => { for (let n = 0, t = performance.now(); n < 4 && performance.now() - t < 20000;) { await raf(); n = done() ? n + 1 : 0; } }; // 连着四帧画面都跳到位了
  });
  await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(800);
  const t0 = Date.now(), file = await wait({ name: '成片' }); console.log(`导出用了 ${((Date.now() - t0) / 1000).toFixed(0)} 秒`);
  await c.getByRole('button', { name: '放大预览' }).click(); await sleep(400);
  const fps = (await P()).fps, F = CASES.map((_, i) => Math.round((i + 0.4) * fps));
  await c.keyboard.press('Home'); let now = 0;
  for (let i = 0; i < F.length; i++) {
    for (; now + fps <= F[i]; now += fps) await c.keyboard.press('Shift+ArrowRight'); for (; now < F[i]; now++) await c.keyboard.press('ArrowRight'); await c.evaluate(() => window.ready());
    fs.writeFileSync(`${O}/p${i}.png`, Buffer.from((await c.evaluate(() => document.querySelector('.stagebox canvas').toDataURL('image/png'))).split(',')[1], 'base64'));
  }
  console.log(`到取完预览 ${((Date.now() - t0) / 1000).toFixed(0)} 秒`);
  const cv = await c.evaluate(() => { const k = document.querySelector('.stagebox canvas'); return [k.width, k.height]; }); await b.close();
  if (errs.length) throw Error('页面报错 ' + errs[0]);
  ff('-i', file, '-vf', `select='${F.map((f) => `eq(n,${f})`).join('+')}',scale=${cv[0]}:${cv[1]}:in_color_matrix=bt709:in_range=tv:flags=area+accurate_rnd+full_chroma_int,format=rgb24`, '-fps_mode', 'passthrough', '-start_number', '0', `${O}/e%d.png`);
  fs.writeFileSync(`${O}/cases.json`, JSON.stringify(CASES.map((x) => [x[0], x[4] || {}])));
  process.exit(spawnSync('python3', [__dirname + '/compare.py', O], { stdio: 'inherit' }).status);
})().catch((e) => { console.error(e); process.exit(2); });
