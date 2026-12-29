// 播放测量：真引擎、真界面、真鼠标。逐帧从播放器画布读回画面：是不是黑的、显示的是哪个素材的哪一帧，再和正在播的声音对时间。
// 用法 node measure.cjs <工作目录> <引擎端口> <素材目录> <basic|mixed|long> <local|nas> <full|jump|loop|part|edit> <结果.json>
const { chromium } = require('playwright'); const fs = require('fs'); const build = require('./build.cjs'), net = require('./net.cjs');
const [, , W, PORT, MEDIA, KIND, NET, WHAT, OUT] = process.argv, US = 1e6;
(async () => {
  const token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token, H = { 'X-Cut-Token': token, 'Content-Type': 'application/json' };
  const api = async (m, p, d) => { const r = await fetch(`http://127.0.0.1:${PORT}${p}`, { method: m, headers: H, body: d && JSON.stringify(d) }); const j = await r.json(); if (!r.ok) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; };
  const memo = `${W}/project-${KIND}.json`; let made = fs.existsSync(memo) && JSON.parse(fs.readFileSync(memo));
  if (!made) { made = await build(api, MEDIA, KIND); fs.writeFileSync(memo, JSON.stringify(made)); }
  const project = (await api('GET', '/api/cut/projects/' + made.id)).project; await api('POST', `/api/cut/projects/${made.id}/open`, {});
  if (NEW) { // PREVIEW：预览文件 auto | all | off。WARM：先等后台做完，最多等这么多秒
    await api('PUT', '/api/cut/settings', { ...(await api('GET', '/api/cut/info')).settings, previewFiles: { all: 'all', off: 'off' }[process.env.PREVIEW] || '' });
    for (let t0 = Date.now(), ok = 0; process.env.WARM && Date.now() - t0 < +process.env.WARM * 1000 && ok < 3;) { const { media } = await api('GET', `/api/cut/projects/${made.id}/play`); ok = Object.values(media).some((v) => [...(v.picture || []), ...(v.sound || [])].some((f) => f.status === 'working')) ? 0 : ok + 1; await new Promise((r) => setTimeout(r, 700)); }
  }
  const via = await net(+PORT, NET), b = await chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] }), ctx = await b.newContext({ viewport: { width: 1600, height: 1000 } }), c = await ctx.newPage();
  const errs = []; c.on('pageerror', (e) => errs.push(e.message));
  await c.addInitScript(() => {
    localStorage.setItem('cut-splash-off', '1'); localStorage.setItem('cut-dock-collapsed', '1'); localStorage.setItem('cut-play-log', '1');
    const mk = document.createElement.bind(document), els = new Set(); document.createElement = (k, o) => { const e = mk(k, o); if (k === 'audio' || k === 'video') els.add(e); return e; };
    const S = (window.__m = { rows: [], on: false }), W = 288, Hh = 162, small = mk('canvas'); small.width = W; small.height = Hh; const g = small.getContext('2d', { willReadFrequently: true });
    const read = () => {
      const cv = document.querySelector('.stagebox canvas'); if (!cv) return;
      g.drawImage(cv, 0, 0, W, Hh); const d = g.getImageData(0, 0, W, Hh).data; let sum = 0, h = 0, dark = 0;
      for (let i = 0; i < d.length; i += 28) { const v = d[i] + d[i + 1] + d[i + 2]; sum += v; if (v < 24) dark++; h = (h * 31 + v) | 0; }
      const n = d.length / 28, bits = []; for (let k = 0; k < 24; k++) bits.push(d[(81 * W + 36 + k * 9 + 4) * 4 + 1] > 128 ? 1 : 0);
      let mid = 0, f = 0, x = 0; for (let i = 0; i < 5; i++) mid |= bits[1 + i] << i; for (let i = 0; i < 12; i++) f |= bits[6 + i] << i; for (let i = 0; i < 4; i++) x |= bits[18 + i] << i;
      let v = mid | (f << 5), chk = 0; while (v) { chk ^= v & 15; v >>= 4; } const good = bits[0] && bits[22] && !bits[23] && chk === x && mid;
      return { h, luma: sum / n / 3, dark: dark / n, code: good ? [mid, f] : null };
    };
    const tick = (now) => { requestAnimationFrame(tick); if (!S.on) return; const r = read(); if (!r) return; const live = [...els].filter((e) => e.getAttribute('src'));
      S.rows.push({ now, ...r, v: live.filter((e) => e.tagName === 'VIDEO').length, a: live.filter((e) => e.tagName === 'AUDIO').length, err: live.filter((e) => e.error).length, tc: document.querySelector('.tc')?.firstChild?.data, play: !!document.querySelector('.playbtn[aria-label="暂停"]'), snd: live.filter((e) => !e.paused && !e.muted && e.volume > 0 && !e.seeking).map((e) => [e.src, e.currentTime]) }); };
    requestAnimationFrame(tick); window.__els = els;
  });
  await c.goto(`http://127.0.0.1:${via.port}/?token=${token}`); await c.waitForTimeout(1000); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click();
  await c.locator('.tl-zoom').waitFor();
  await c.waitForTimeout(3000);
  if (process.env.PROFILE) { const cdp = await ctx.newCDPSession(c); await cdp.send('Profiler.enable'); await cdp.send('Performance.enable'); const m = async () => Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((x) => [x.name, x.value])); await c.locator('.playbtn').click(); await c.waitForTimeout(500); const a = await m(); await cdp.send('Profiler.start'); await c.waitForTimeout(12000); const { profile } = await cdp.send('Profiler.stop'), z = await m(); const self = {}, dt = profile.timeDeltas, by = new Map(profile.nodes.map((n) => [n.id, n])); profile.samples.forEach((id, i) => { const f = by.get(id).callFrame, k = f.functionName + ' ' + f.url.split('/').pop() + ':' + f.lineNumber + ':' + f.columnNumber; self[k] = (self[k] || 0) + dt[i] / 1000; }); const up = {}; for (const n of profile.nodes) for (const k of n.children || []) up[k] = n; profile.samples.forEach((id, i) => { const n = by.get(id); if (!/drawImage|getImageData/.test(n.callFrame.functionName)) return; let q = up[id], path = n.callFrame.functionName; for (let k = 0; k < 4 && q; k++, q = up[q.id]) path += ' < ' + q.callFrame.functionName; self[path] = (self[path] || 0) + dt[i] / 1000; }); console.log(Object.entries(self).sort((x, y) => y[1] - x[1]).slice(0, 22).map(([k, v]) => Math.round(v) + ' ' + k).join('\n')); for (const k of ['TaskDuration', 'ScriptDuration', 'LayoutDuration', 'RecalcStyleDuration']) console.log(k, (z[k] - a[k]).toFixed(2)); await b.close(); process.exit(0); }
  if (process.env.DEBUG) { const dump = () => c.evaluate(() => [document.querySelector('.tc').innerText.replace(/\n/g, ''), document.querySelector('.pv-say')?.innerText, ...[...window.__els].filter((e) => e.getAttribute('src')).map((e) => `${e.tagName[0]} ${e.src.replace(/token.*/, '').slice(17, 22)}..${e.src.replace(/\?.*/, '').slice(-24)} r${e.readyState}n${e.networkState}${e.seeking ? 's' : ''}${e.paused ? 'p' : ''} ${e.currentTime.toFixed(2)} x${e.playbackRate.toFixed(2)} ${e.error ? 'E' + e.error.code : ''}`)].join('\n   ')); console.log(await dump()); await c.locator('.playbtn').click(); for (let i = 0; i < +process.env.DEBUG; i++) { await c.waitForTimeout(700); console.log(await dump()); } await b.close(); process.exit(0); }
  const cv = c.locator('.tl-scroll canvas'), px = async () => Math.exp(+(await c.locator('.tl-zoom input').inputValue())); while ((await px()) * 47 > (await cv.boundingBox()).width - 30) await c.locator('.tl-zoom button').first().click();
  const X = async (s) => (await cv.boundingBox()).x + 8 + s * (await px()), Y = async () => (await cv.boundingBox()).y + 8, playing = () => c.locator('.playbtn[aria-label="暂停"]').count();
  const total = Math.max(...project.tracks.flatMap((t) => t.clips.map((x) => x.startUs + x.durationUs))) / US, runs = [], cpu0 = process.cpuUsage();
  // 浏览器全部进程占的内存
  const rss = () => { const ps = require('child_process').execFileSync('ps', ['-eo', 'pid,ppid,rss,args']).toString().split('\n').map((l) => l.trim().split(/\s+/)), kids = new Set([String(process.pid)]); let sum = 0; for (let k = 0; k < 6; k++) for (const [pid, up] of ps) if (kids.has(up)) kids.add(pid); for (const [pid, , kb, ...a] of ps) if (kids.has(pid) && /chrom|headless/.test(a.join(' '))) sum += +kb; return Math.round(sum / 1024); };
  // 一趟：按下播放，到停下（或播够 sec 秒）；拿回逐帧记录
  const go = async (name, from, sec) => {
    await c.evaluate(() => { window.__m.rows = []; window.__m.on = true; }); const t0 = Date.now(); await c.locator('.playbtn').click(); let halt = 0;
    while (Date.now() - t0 < (sec || total * 4) * 1000) { await c.waitForTimeout(100); if (!(await playing())) { if (Date.now() - t0 < 500) continue; const at = await c.locator('.tc').first().innerText(); if (!at.startsWith('00:00:4' + String(Math.floor(total - 0.05) % 10)) && !sec && halt < 6) { halt++; await c.locator('.playbtn').click(); continue; } break; } }
    if (await playing()) await c.locator('.playbtn').click(); const rows = await c.evaluate(() => { window.__m.on = false; return window.__m.rows; }); if (NEW) { const { media } = await api('GET', `/api/cut/projects/${made.id}/play`); for (const [m, v] of Object.entries(media)) for (const f of [...(v.picture || []), ...(v.sound || [])]) if (f.file) fileOf[f.file] = [m, f.fromUs / 1e6]; }
    runs.push({ name, from, halt, rss: rss(), ...study(rows, project, !sec) });
  };
  if (WHAT === 'full') await go('从头播', 0);
  if (WHAT === 'loop') for (let i = 0; i < 3; i++) await go(`第 ${i + 1} 遍`, 0);
  if (WHAT === 'part') await go('从头播 60 秒', 0, 60);
  if (WHAT === 'edit') { // 边播边改：调音量、切开、调色、删掉再撤销，每 1.5 秒一次
    const U = '/api/cut/projects/' + made.id, ops = (ops) => api('POST', U + '/ops', { label: '边播边改', ops }); let n = 0, stop = false;
    const work = (async () => { await c.waitForTimeout(1500); for (let k = 0; !stop; k++) { const p = (await api('GET', U)).project, t = Math.max(0, await c.evaluate(() => { const m = /(\d+):(\d+):(\d+):(\d+)/.exec(document.querySelector('.tc').innerText); return +m[2] * 60 + +m[3]; })) * US, m = p.tracks.find((x) => x.main).clips, i = m.findIndex((x) => x.startUs > t), a = m[i + 1], v = p.tracks.find((x) => x.audioRole === 'dialogue').clips.find((x) => x.startUs + x.durationUs > t); if (!a) break;
      if (k % 4 === 0 && v) await ops([{ type: 'set_clip', args: { clipId: v.id, patch: { volume: 0.6 } } }]); else if (k % 4 === 1) await ops([{ type: 'split_clip', args: { clipId: a.id, atUs: Math.round(a.startUs + a.durationUs / 2) } }]); else if (k % 4 === 2) await ops([{ type: 'set_clip', args: { clipId: m[Math.max(0, i - 1)].id, patch: { grade: { intensity: 1, exposure: 0.1, contrast: 0.1, saturation: 0.1, temperature: 0, tint: 0, highlights: 0, shadows: 0 } } } }]); else { await ops([{ type: 'delete_clips', args: { clipIds: [m.at(-1).id] } }]); n++; await c.waitForTimeout(300); await api('POST', U + '/undo', {}); n--; } if (k % 4 !== 3) n++; await c.waitForTimeout(1500); } })();
    await go('边播边改 25 秒', 0, 25); stop = true; await work; while (n-- > 0) await api('POST', U + '/undo', {});
  }
  if (WHAT === 'jump') { for (const s of [5.3, 17.6, 31.4, 40.2]) { await c.mouse.click(await X(s), await Y()); await c.waitForTimeout(700); await go(`跳到 ${s} 秒播`, s, 4); }
    for (const [a, z] of [[2, 25], [38, 11], [12, 34]]) { await c.mouse.move(await X(a), await Y()); await c.mouse.down(); for (let i = 1; i <= 20; i++) { await c.mouse.move(await X(a + ((z - a) * i) / 20), await Y()); await c.waitForTimeout(25); } await c.mouse.up(); await go(`拖到 ${z} 秒立刻播`, z, 4); } }
  const heap = await c.evaluate(() => performance.memory?.usedJSHeapSize || 0), live = await c.evaluate(() => [...window.__els].filter((e) => e.getAttribute('src')).length);
  const out = { kind: KIND, net: NET, what: WHAT, clips: made.clips, tracks: made.tracks, media: made.media, runs, maxConn: via.st.max, reqs: via.st.reqs, readMB: Math.round(via.st.bytes / 1e6), heapMB: Math.round(heap / 1e6), live, errs };
  if (process.env.LOG) fs.writeFileSync(process.env.LOG, await c.evaluate(() => new Promise((ok) => window.dispatchEvent(new CustomEvent('cut-play-log', { detail: ok })))));
  if (process.env.SHOT) await c.screenshot({ path: process.env.SHOT });
  await b.close(); via.close(); if (OUT) fs.writeFileSync(OUT, JSON.stringify(out)); show(out); process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });

const fileOf = {}, NEW = !process.env.OLD, CODE = { 1: 24, 13: 60 }, fpsOf = (m) => CODE[m] || 24;
function study(rows, p, whole) {
  const play = rows.filter((r) => r.play); if (play.length < 5) return { none: true };
  const no = (m) => { const n = p.media.find((x) => x.id === m)?.name || ''; const k = /(\d\d)\./.exec(n)?.[1]; return n.startsWith('高清265') ? 16 : n.startsWith('超清265') ? 17 : n.startsWith('可变') ? 13 : n.startsWith('超清') ? 13 + +k : n.startsWith('高清') ? +k : 0; };
  const clock = (r) => { const m = /(\d+):(\d+):(\d+):(\d+)/.exec(r.tc || ''); return m ? +m[2] * 60 + +m[3] + +m[4] / p.fps : -1; };
  const main = p.tracks.find((t) => t.main).clips.map((c) => ({ ...c, no: no(c.mediaId) })), voice = p.tracks.filter((t) => t.audioRole === 'dialogue').flatMap((t) => t.clips);
  const near = (list, s, now) => { let best, gap = 1e9; for (const c of list) if (s * 1e6 >= c.inUs - 6e4 && s * 1e6 <= c.inUs + c.durationUs + 6e4) { const d = Math.abs(c.startUs / 1e6 + s - c.inUs / 1e6 - now); if (d < gap) { gap = d; best = c; } } return best; }; // 同一段素材可能用了几次：取离播放头最近的
  const at = (r) => { if (!r.code) return; const s = (r.code[1] + 0.5) / fpsOf(r.code[0]), c = near(main.filter((c) => c.no === r.code[0]), s, clock(r)); return c && (c.startUs / 1e6 + s - c.inUs / 1e6); };
  const t0 = play[0].now; let black = 0, blackMs = 0, lastH, lastAt = t0, first; const dark = []; const fades = p.tracks.find((t) => t.main).clips.filter((c) => c.transitionIn?.kind === 'fade_black').map((c) => c.startUs / 1e6); // 黑场转场本来就黑
  const stalls = [], sync = [], shown = new Set(), gaps = [];
  play.forEach((r, i) => {
    const dt = i ? r.now - play[i - 1].now : 16; if (i) gaps.push(dt);
    const T = at(r);
    if ((r.luma < 8 || r.dark > 0.97) && !fades.some((f) => clock(r) > f - 0.15 && clock(r) < f + 0.5)) { dark.push([Math.round(r.now - t0), r.tc]); black++; blackMs += dt; }
    if (r.h !== lastH) { if (lastH !== undefined) { if (first === undefined || (r.now - lastAt > 60 && lastAt - t0 < 150)) first = r.now - t0; /* 按下播放到真的走起来，算起播，不算停顿 */ else if (r.now - lastAt > 100) stalls.push([Math.round(lastAt - t0), Math.round(r.now - lastAt)]); } lastH = r.h; lastAt = r.now; }
    if (r.code) shown.add(r.code.join()); if (T === undefined) return;
    for (const [src, cur0] of r.snd) { const own = /media\/([^/?]+)/.exec(src)?.[1], [m, off] = own ? [own, 0] : fileOf[/play\/([^/?]+)/.exec(src)?.[1]] || [], c = m && near(voice.filter((x) => x.mediaId === m), cur0 + off, clock(r)), cur = cur0 + (off || 0); if (!c) continue;
      // 一帧要显示 1/帧率 秒，声音落在这段时间里就是对上了，差值从最近的一头算
      const a = c.startUs / 1e6 + cur - c.inUs / 1e6, half = 0.5 / fpsOf(r.code[0]), e = Math.max(0, Math.abs(a - T) - half) * 1000;
      if (process.env.SYNC && e > 40) console.log(Math.round(a > T ? e : -e), 'ms 片段开始后', (T - c.startUs / 1e6).toFixed(2), '在', T.toFixed(2), '钟', clock(r).toFixed(2));
      if (Math.abs(a - T) < 2) sync.push(e);
    }
  });
  // 切点延迟：播放头过了切点，到画面真的换成下一段，差多久
  const cuts = []; for (const c of main) { if (!c.no || c.transitionIn) continue; const from = c.startUs / 1e6, i = play.findIndex((r, k) => k && clock(play[k - 1]) < from && clock(r) >= from && clock(r) < from + 0.3); if (i < 0) continue; for (let k = i; k < play.length && play[k].now - play[i].now < 3000; k++) { const T = at(play[k]); if (T !== undefined && T >= from - 0.01) { cuts.push(play[k].now - play[i].now); break; } } }
  // 声音停：播放头（声音跟着它走）超过 100 毫秒没动
  let hush = 0, hushMs = 0, hushMax = 0, tcAt = t0, tcWas = play[0].tc; for (const r of play) if (r.tc !== tcWas) { const d = r.now - tcAt; if (d > 100 && tcAt - t0 > 300) { hush++; hushMs += d; hushMax = Math.max(hushMax, d); } tcWas = r.tc; tcAt = r.now; }
  // 没声：这一刻该响的原声、音乐，没有一个在真的往前走的播放器放它。片段头尾各让 80 毫秒
  let dumb = 0, dumbMs = 0, dumbMax = 0; const heard = p.tracks.filter((t) => ['dialogue', 'music'].includes(t.audioRole) && !t.muted).flatMap((t) => t.clips.filter((c) => (c.volume ?? 1) > 0)), run = new Map(), was = new Map();
  for (const r of play) { const T = clock(r) * 1e6, on = new Set(), pos = new Map(); for (const [src, cur] of r.snd) { const m = /media\/([^/?]+)/.exec(src)?.[1] || fileOf[/play\/([^/?]+)/.exec(src)?.[1]]?.[0], k = src + '|' + m; if (m && (!was.has(k) || was.get(k) !== cur || r.now - (was.get(k + 't') || 0) < 60)) on.add(m); pos.set(k, cur); if (was.get(k) !== cur) pos.set(k + 't', r.now); else pos.set(k + 't', was.get(k + 't')); } was.clear(); for (const [k, v] of pos) was.set(k, v);
    for (const c of heard) { if (T < c.startUs + 8e4 || T > c.startUs + c.durationUs - 8e4) { if (run.has(c.id)) { const d = r.now - run.get(c.id); run.delete(c.id); if (d > 100) { if (process.env.SYNC) console.log('没声', c.name || p.media.find((m) => m.id === c.mediaId)?.name, '片段', (c.startUs / 1e6).toFixed(2), '钟', clock(r).toFixed(2), Math.round(d)); dumb++; dumbMs += d; dumbMax = Math.max(dumbMax, d); } } continue; }
      if (on.has(c.mediaId)) { if (run.has(c.id)) { const d = r.now - run.get(c.id); run.delete(c.id); if (d > 100) { if (process.env.SYNC) console.log('没声', c.name || p.media.find((m) => m.id === c.mediaId)?.name, '片段', (c.startUs / 1e6).toFixed(2), '钟', clock(r).toFixed(2), Math.round(d)); dumb++; dumbMs += d; dumbMax = Math.max(dumbMax, d); } } } else if (!run.has(c.id)) run.set(c.id, r.now); } }
  const tail = play.at(-1).now - lastAt; if (!whole && tail > 100) stalls.push([Math.round(lastAt - t0), Math.round(tail)]);
  const q = (a, k) => (a.length ? Math.round([...a].sort((x, y) => x - y)[Math.floor((a.length - 1) * k)]) : null), secs = (play.at(-1).now - t0) / 1000, vis = Math.max(...p.tracks.flatMap((t) => t.clips.map((x) => x.startUs + x.durationUs))) / 1e6;
  return { dumb, dumbMs: Math.round(dumbMs), dumbMax: Math.round(dumbMax), hush, hushMs: Math.round(hushMs), hushMax: Math.round(hushMax), cuts: cuts.length, cut50: q(cuts, 0.5), cut95: q(cuts, 0.95), cutMax: q(cuts, 1), reach: +Math.max(...play.map(clock)).toFixed(1), full: +vis.toFixed(1), secs: +secs.toFixed(1), over: whole ? +(secs - vis).toFixed(1) : undefined, first: Math.round(first ?? -1), black, blackMs: Math.round(blackMs), stalls: stalls.length, stallMs: stalls.reduce((n, s) => n + s[1], 0), worst: Math.max(0, ...stalls.map((s) => s[1])), list: stalls, dark: dark.slice(0, 400), frames: shown.size, sync50: q(sync, 0.5), sync95: q(sync, 0.95), sync99: q(sync, 0.99), syncN: sync.length, gap50: q(gaps, 0.5), gap95: q(gaps, 0.95), gapMax: q(gaps, 1), maxV: Math.max(...rows.map((r) => r.v)), maxA: Math.max(...rows.map((r) => r.a)), err: Math.max(...rows.map((r) => r.err)) };
}
function show(o) {
  console.log(`== ${o.kind} ${o.net} ${o.what}：${o.clips} 段 ${o.tracks} 轨 ${o.media} 素材；同时连接最多 ${o.maxConn}，请求 ${o.reqs} 次，读 ${o.readMB} MB，内存 ${o.heapMB} MB，留着的元素 ${o.live} ${o.errs.join(';')}`);
  for (const r of o.runs) console.log(r.none ? `  ${r.name} 没播起来` : `  ${r.name}：用时 ${r.secs}s${r.over !== undefined ? `（多 ${r.over}s）` : ''} 起播 ${r.first}ms 黑 ${r.black} 帧/${r.blackMs}ms 停顿 ${r.stalls} 次共 ${r.stallMs}ms 最长 ${r.worst}ms${r.halt ? ` 自己停下 ${r.halt} 次` : ''}${r.over !== undefined && r.reach < r.full - 0.5 ? `，只播到 ${r.reach} 秒` : ''} 连声音一起停 ${r.hush} 次最长 ${r.hushMax}ms 该响没响 ${r.dumb} 次共 ${r.dumbMs}ms 最长 ${r.dumbMax}ms 声画差 中位 ${r.sync50} 95% ${r.sync95} 99% ${r.sync99} 切点延迟 ${r.cut50}/${r.cut95}/${r.cutMax}ms（${r.cuts} 处）| 显示 ${r.frames} 帧 内存 ${r.rss}MB 刷新间隔 ${r.gap50}/${r.gap95}/${r.gapMax}ms 元素 视频${r.maxV} 音频${r.maxA} 出错${r.err}`);
}
