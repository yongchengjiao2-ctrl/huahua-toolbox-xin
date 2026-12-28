// TL-01 走查：多选片段拖到别的轨道，全部用真实鼠标键盘。
// 用法 node walk.cjs <cut-engine> <界面 dist> <素材目录> <截图目录>；VW、VH 换窗口，ONLY=基本,放不下 只跑几组
const path = require('path'), fs = require('fs'), { execFileSync } = require('child_process');
require('../../../agent-edit/reports/ae19-scripts/lib.cjs')(...process.argv.slice(2)).then(async (w) => {
  const { US, c, step, part, ops, P, wait, shot } = w, near = (a, b, t = 0.03) => Math.abs(a - b) <= t;
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  const mainOf = (p) => p.tracks.find((t) => t.main), of = (p, id) => p.tracks.find((t) => t.clips.some((x) => x.id === id)), clip = (p, id) => of(p, id)?.clips.find((x) => x.id === id);
  const st = (p, ids) => ids.map((id) => clip(p, id).startUs / US);
  /** 片段内容（不含起点）：换轨前后要一样 */
  const inner = (p, ids) => ids.map((id) => ({ ...clip(p, id), startUs: 0 }));
  // 轨道头里有转场行，按 data 序号对不上，用 aria-label 找；同名轨道按先后
  const rowY = async (i) => { const p = await P(), name = p.tracks[i].name, nth = p.tracks.slice(0, i).filter((t) => t.name === name).length; const el = c.locator(`.tl-head[aria-label="轨道头 ${name}"]`).nth(nth); const r = await el.boundingBox(); return { y: r.y + r.height / 2, top: r.y, end: r.y + r.height, h: r.height }; };
  /** 把这条轨道滚到看得见的地方 */
  const see = async (id) => { const p = await P(), i = p.tracks.findIndex((t) => t.id === id), name = p.tracks[i].name, nth = p.tracks.slice(0, i).filter((t) => t.name === name).length;
    await c.locator(`.tl-head[aria-label="轨道头 ${name}"]`).nth(nth).evaluate((el) => { const s = document.querySelector('.tl-scroll'), y = el.offsetTop; if (y < 27) s.scrollTop += y - 27; else if (y + el.offsetHeight > s.clientHeight) s.scrollTop += y + el.offsetHeight - s.clientHeight + 4; }); await wait(150); };
  const idx = async (id) => (await P()).tracks.findIndex((t) => t.id === id);
  /** n 段画面在主轨上，另加 pip 条画中画（空轨）；every 是每段几秒 */
  const build = async (name, n, pip = 1, every = 1) => {
    const m = await w.make(name, ['甲.mp4', '乙.mp4', '丙.mp4', '配乐.wav']), ids = [];
    const r = n && await ops([...Array(n)].map((_, i) => ['add_clip', { mediaId: m('甲乙丙'[i % 3]), durationUs: every * US }])); ids.push(...(r?.results || []).map((x) => x.clipIds[0]));
    const pips = pip ? (await ops([...Array(pip)].map(() => ['add_track', { kind: 'video' }]))).results.map((x) => x.trackId) : []; // 后建的紧贴主轨
    return { m, ids, pips: pips.reverse(), main: mainOf(await P()).id };
  };
  const mid = async (id) => { const p = await P(), x = clip(p, id); return { x: await w.X((x.startUs + x.durationUs / 2) / US), y: (await rowY(p.tracks.findIndex((t) => t.clips.includes(x)))).y }; };
  /** 选中：一段就单击；连着的几段在这条轨道右边空处起框，往左拉 */
  const pick = async (ids, ctrl) => {
    if (ids.length === 1) { const a = await mid(ids[0]); if (ctrl) await c.keyboard.down('Control'); await c.mouse.click(a.x, a.y + 4); if (ctrl) await c.keyboard.up('Control'); return wait(120); }
    const p = await P(), t = of(p, ids[0]), y = (await rowY(p.tracks.indexOf(t))).y, l = ids.map((id) => clip(p, id)), end = Math.max(...t.clips.map((x) => x.startUs + x.durationUs)) / US, from = Math.min(...l.map((x) => x.startUs + x.durationUs / 2)) / US;
    if (ctrl) await c.keyboard.down('Control');
    await c.mouse.move(await w.X(end) + 30, y - 8); await c.mouse.down(); await c.mouse.move(await w.X(from), y + 8, { steps: 6 }); await c.mouse.up(); if (ctrl) await c.keyboard.up('Control'); await wait(120);
  };
  const picked = async () => +(/(\d+)/.exec(await w.selText())?.[1] || 0);
  /** 按住 id 拖到 (dx 秒, 页面 y)，松手前执行 during */
  // 声音片段正中间是音量线，按在线上是调音量，所以按靠下的地方
  const drag = async (id, dx, y, during, keep) => { const a = await mid(id), px = await w.px(); await c.mouse.move(a.x, a.y + (clip(await P(), id).kind === 'audio' ? 13 : 4)); await c.mouse.down(); await c.mouse.move(a.x + (dx * px) / 2, (a.y + y) / 2, { steps: 5 }); await c.mouse.move(a.x + dx * px, y, { steps: 5 }); await wait(80); const r = during && (await during()); if (!keep) { await c.mouse.up(); await wait(320); } return r; };
  const undoes = async (before) => { await w.key('Control+z', 350); const a = await P(); await w.key('Control+Shift+z', 350); return same(a.tracks, before.tracks) || '撤销没有一步还原'; };

  await part('基本', async () => {
    for (const n of [1, 4, 50]) {
      const { ids, pips, main } = await build(`到 V2 ${n}`, n + 2), g = ids.slice(-n); await w.open();
      await step(`${n} 段：主轨 → V2，间隔不变，主轨补位，一步撤销、重做`, async () => {
        const p0 = await P(), s0 = st(p0, g); await pick(g); if (n > 1 && (await picked()) !== n) return '没框中：' + (await w.selText());
        await drag(g[n >> 1], 0, (await rowY(await idx(pips[0]))).y, () => n === 4 && shot('主轨到V2-拖动中')); const p = await P(), t = p.tracks.find((x) => x.id === pips[0]);
        if (!t || t.clips.length !== n) return `V2 上有 ${t?.clips.length} 段`; if (!same(st(p, g), s0)) return st(p, g); if (!same(inner(p, g), inner(p0, g))) return '内容变了';
        if (!same(st(p, ids.slice(0, 2)), [0, 1]) || mainOf(p).clips.length !== 2) return '主轨不对'; if (n > 1 && (await picked()) !== n) return '选中没了：' + (await w.selText());
        if (n === 4) await shot('主轨到V2-松手后'); const u = await undoes(p0); return u !== true ? u : same((await P()).tracks.map((t) => [t.id, t.clips.map((x) => [x.id, x.startUs])]), p.tracks.map((t) => [t.id, t.clips.map((x) => [x.id, x.startUs])])) || '重做后不一样'; });
      await step(`${n} 段：V2 → 主轨中间，依次插入`, async () => {
        const p0 = await P(); await pick(g); await drag(g[0], -1.2 - st(p0, g)[0] + 1.4 + 0.5, (await rowY(await idx(main))).y, () => n === 4 && shot('V2到主轨-拖动中')); const p = await P(), l = mainOf(p).clips.map((x) => x.id);
        return same(l, [ids[0], ...g, ids[1]]) && same(mainOf(p).clips.map((x) => x.startUs / US), l.map((_, i) => i)) || l.map((x) => ids.indexOf(x)); });
    }
    for (const n of [1, 4, 50]) {
      const { ids, pips, m } = await build(`到新轨 ${n}`, n + 1), g = ids.slice(-n); await ops([['add_clip', { mediaId: m('丙'), trackId: pips[0], startUs: 0, durationUs: US }]]); await w.open();
      await step(`${n} 段：主轨 → 最上面，整组进一条新轨`, async () => { const p0 = await P(), s0 = st(p0, g), top = (await rowY(0)).top; await pick(g); await drag(g[0], 0, top - 12, () => n === 4 && shot('新建画中画轨-拖动中')); const p = await P(), t = of(p, g[0]);
        if (p.tracks.length !== p0.tracks.length + 1 || t.main || t.clips.length !== n || !same(st(p, g), s0)) return [p.tracks.length, t.name, t.clips.length, st(p, g)]; if (n > 1 && p.tracks.find((x) => x.kind === 'video') !== t) return '不在最上面'; return undoes(p0); });
    }
    const { ids, pips, m } = await build('夹在中间', 5), g = ids.slice(1, 5); await ops([['add_clip', { mediaId: m('丙'), trackId: pips[0], startUs: 0, durationUs: US }]]); await w.open();
    await step('拖到 V2 和 V1 之间，新轨夹在中间', async () => { await pick(g); await drag(g[1], 0, (await rowY(await idx(pips[0]))).end - 7, () => shot('夹在中间-拖动中')); const p = await P(), t = of(p, g[0]); return t.clips.length === 4 && p.tracks.indexOf(t) === (await idx(pips[0])) + 1 && p.tracks[p.tracks.indexOf(t) + 1].main || p.tracks.map((x) => [x.name, x.clips.length]); });
    await step('同时左右移动：整组一起，间隔不变', async () => { const s0 = st(await P(), g); await drag(g[1], 1.7, (await rowY(0)).top - 12); const p = await P(), s = st(p, g), d = s[0] - s0[0]; return d > 1.4 && d < 2.1 && s.every((x, i) => near(x - s0[i], d, 1e-5)) && of(p, g[0]).clips.length === 4 && p.tracks.find((x) => x.kind === 'video') === of(p, g[0]) || [s0, s]; });
    await step('只左右拖：不换轨，照旧', async () => { const n = (await P()).tracks.length, s0 = st(await P(), g); await drag(g[0], 1.3, (await mid(g[0])).y + 6); const p = await P(); return p.tracks.length === n && of(p, g[0]).clips.length === 4 && st(p, g)[0] - s0[0] > 1 || [s0, st(p, g)]; });
  });

  await part('多轨', async () => {
    const { ids, pips, m, main } = await build('两条轨道', 4); const up = (await ops([1, 2].map((i) => ['add_clip', { mediaId: m('丙'), trackId: pips[0], startUs: i * US, durationUs: US }]))).results.map((x) => x.clipIds[0]);
    const snd = (await ops([['add_clip', { mediaId: m('配乐'), startUs: US, durationUs: 2 * US }]])).results[0].clipIds[0], cap = (await ops([['add_text', { text: '字幕', startUs: US, durationUs: US }]])).results[0].clipIds[0]; await w.open();
    const low = ids.slice(1, 3), all = [...low, ...up];
    const choose = async (l) => { await w.key('Escape', 100); await pick([l[0]]); for (const id of l.slice(1)) await pick([id], true); };
    await step('V1、V2 一起往上：V1 进 V2，V2 进新的 V3，上下顺序不变', async () => { const p0 = await P(), s0 = st(p0, all); await choose(all); if ((await picked()) !== 4) return await w.selText(); await drag(low[0], 0, (await rowY(await idx(pips[0]))).y, () => shot('两条轨道-拖动中')); const p = await P(), a = p.tracks.indexOf(of(p, up[0])), b = p.tracks.indexOf(of(p, low[0]));
      if (!(a < b && !of(p, low[1]).main && of(p, low[1]) === of(p, low[0]) && of(p, up[1]) === of(p, up[0]) && same(st(p, all), s0))) return [a, b, st(p, all)]; const u = await undoes(p0); await w.key('Control+z', 300); return u; });
    await step('V1、V2 一起往下：主轨下面没有画面轨，说明原因，不动', async () => { const p0 = await P(); await choose(all); await drag(up[0], 0, (await rowY(await idx(main))).y, () => shot('主轨下面-拖动中')); return same((await P()).tracks, p0.tracks) && /主轨/.test(await w.toast()) || await w.toast(); });
    await step('画面、声音、字幕一起往上拖：声音和字幕留在原轨，只跟着左右走', async () => { const p0 = await P(), g = [...low, snd, cap], s0 = st(p0, g), ta = of(p0, snd).id, tc = of(p0, cap).id; await choose(g); await drag(low[0], 3.6, (await rowY(0)).top - 12, () => shot('画面加声音-拖动中')); const p = await P(), s = st(p, g), d = s[0] - s0[0];
      if (of(p, snd).id !== ta || of(p, cap).id !== tc) return '声音或字幕换了轨道'; if (of(p, low[0]).main || of(p, low[0]).clips.length !== 2) return '画面没换轨'; if (!(d > 3 && s.every((x, i) => near(x - s0[i], d, 1e-5)))) return [s0, s]; const u = await undoes(p0); await w.key('Control+z', 300); return u; });
    await step('整条声音拖到最下面：还在一起，画面不动', async () => { const s2 = (await ops([['add_clip', { mediaId: m('配乐'), startUs: 4 * US, durationUs: US }]])).results[0].clipIds[0]; await wait(300); const p0 = await P(); await choose([snd, s2]); const l = await rowY(p0.tracks.length - 1); await drag(snd, 0, l.end + 14, () => shot('新音频轨-拖动中')); const p = await P(), t = of(p, snd); return t === of(p, s2) && t.kind === 'audio' && st(p, [snd, s2]).join() === '1,4' || p.tracks.map((x) => [x.name, x.clips.length]); });
    for (const [n, op] of [['字幕', (i) => ['add_text', { text: '字' + i, startUs: (6 + 2 * i) * US, durationUs: US }]], ['贴纸', (i) => ['add_text', { text: '🎉', sticker: true, startUs: (6 + 2 * i) * US, durationUs: US }]], ['特效', (i) => ['add_effect', { effect: 'blur', startUs: (6 + 2 * i) * US, durationUs: US }]]])
      await step(`${n}：几段一起拖到最上面，进一条同类新轨`, async () => { const g = (await ops([op(0), op(1), op(2)])).results.map((x) => x.clipIds[0]); await wait(400); const p0 = await P(), s0 = st(p0, g); await see(of(p0, g[0]).id); const k = of(p0, g[0]).kind; await choose(g); await drag(g[0], 0, (await w.box()).y + 8, () => wait(500)); const p = await P(), t = of(p, g[0]); return t.kind === k && (t.id !== of(p0, g[0]).id || of(p0, g[0]).clips.length === 3) && g.every((id) => of(p, id) === t) && same(st(p, g), s0) || p.tracks.map((x) => [x.name, x.clips.length]); });
  });

  await part('放不下', async () => {
    const { ids, pips, m, main } = await build('放不下', 5, 2), g = ids.slice(1); const block = (await ops([['add_clip', { mediaId: m('丙'), trackId: pips[0], startUs: 2.5 * US, durationUs: US }]])).results[0].clipIds[0]; await w.open();
    const v2 = pips[0], v3 = pips[1];
    await step('V2 被占：影子画在 V3，松手也落在 V3，原有片段不动', async () => { const p0 = await P(); await pick(g); const y3 = (await rowY(await idx(v3))).y, x = (await mid(g[0])).x; const seen = await drag(g[0], 0, (await rowY(await idx(v2))).y, async () => { await shot('放不下-拖动中'); return w.color(x, y3 + 12); }); const p = await P(), after = await w.color(x, y3 + 12); return of(p, g[0]).id === v3 && of(p, g[0]).clips.length === 4 && same(clip(p, block), clip(p0, block)) && seen.slice(0, 3).some((v) => v > 40) && after.slice(0, 3).some((v) => v > 40) || [p.tracks.map((x) => [x.id === v2, x.clips.length]), seen, after]; });
    await step('都被占：新建一条，谁也不覆盖', async () => { await w.key('Control+z', 300); await ops([['add_clip', { mediaId: m('丙'), trackId: v3, startUs: 2 * US, durationUs: US }]]); await wait(300); const p0 = await P(); await pick(g); await drag(g[0], 0, (await rowY(await idx(v2))).y, () => shot('都放不下-拖动中')); const p = await P(), t = of(p, g[0]); return p.tracks.length === p0.tracks.length + 1 && t.clips.length === 4 && p.tracks.find((x) => x.id === v2).clips.length === 1 && p.tracks.find((x) => x.id === v3).clips.length === 1 && (await undoes(p0)) || p.tracks.map((x) => x.clips.length); });
    await w.key('Control+z', 300);
    await step('锁定的轨道放不进去：说明原因，什么都不变', async () => { await ops([['set_track', { trackId: v2, locked: true }]]); await wait(300); const p0 = await P(); await pick(g); await drag(g[0], 0, (await rowY(await idx(v2))).y, () => shot('锁定-拖动中')); return same((await P()).tracks, p0.tracks) && /锁定/.test(await w.toast()) || [await w.toast(), (await P()).tracks.map((x) => x.clips.length)]; });
    await step('锁定的主轨拖不出来', async () => { await ops([['set_track', { trackId: main, locked: true }]]); await wait(300); const p0 = await P(); await drag(g[0], 0, (await rowY(0)).top - 12); const ok = same((await P()).tracks, p0.tracks); await ops([['set_track', { trackId: main, locked: false }], ['set_track', { trackId: v2, locked: false }]]); await wait(300); return ok; });
    await step('联动关掉：主轨留空，不补位；拖回来放在看到的位置', async () => { await ops([['set_track', { trackId: main, free: true }]]); await wait(300); const mid2 = ids.slice(1, 3); await pick([mid2[0]]); await pick([mid2[1]], true); const s0 = st(await P(), ids); await drag(mid2[0], 0, (await rowY(0)).top - 12); let p = await P(); if (!same(st(p, ids), s0) || of(p, mid2[0]).main) return st(p, ids); await drag(mid2[0], 0, (await rowY(await idx(main))).y); p = await P(); return same(st(p, ids), s0) && mainOf(p).clips.length === 5 || [st(p, ids), mainOf(p).clips.length]; });
  });

  await part('手感', async () => {
    const { ids, pips, m } = await build('手感', 6), g = ids.slice(2); await w.open();
    await step('Esc 取消：什么都不变，不多一步撤销', async () => { const p0 = await P(), h0 = await w.hist(); await pick(g); await drag(g[0], 0.6, (await rowY(await idx(pips[0]))).y, () => w.key('Escape', 100)); return same((await P()).tracks, p0.tracks) && same(await w.hist(), h0) && (await picked()) === 4 || await w.selText(); });
    await step('框选后按一下选中的片段，不变成单选；Ctrl、Shift 单击照旧加减', async () => { await pick(g); await pick([g[1]]); if ((await picked()) !== 4) return '变成单选'; await pick([g[1]], true); if ((await picked()) !== 3) return 'Ctrl 减'; const a = await mid(g[1]); await c.keyboard.down('Shift'); await c.mouse.click(a.x, a.y + 4); await c.keyboard.up('Shift'); await wait(100); return (await picked()) === 4 || 'Shift 加 ' + (await w.selText()); });
    await step('右键「移到新画中画轨」照常', async () => { const n = (await P()).tracks.length, a = await mid(g[1]); await c.mouse.click(a.x, a.y + 4, { button: 'right' }); await c.getByRole('menuitem', { name: '移到新画中画轨' }).click(); await wait(300); const p = await P(), ok = p.tracks.length === n + 1 && of(p, g[0]).clips.length === 4; await w.key('Control+z', 300); return ok; });
    await step('拖到右边缘自动滚动，松手落在鼠标处', async () => { for (let i = 0; i < 14; i++) await c.locator('.tl-zoom button').last().click(); await wait(300); await c.locator('.tl-scroll').evaluate((e) => (e.scrollLeft = 0)); await wait(200);
      const f = ids.slice(0, 2); await pick([f[0]]); const a = await mid(f[0]), r = await w.box(); await c.keyboard.down('Control'); await c.mouse.click(await w.X(1.3), a.y + 4); await c.keyboard.up('Control'); const y = (await rowY(await idx(pips[0]))).y, X0 = await w.X(0.3);
      await c.mouse.move(X0, a.y + 4); await c.mouse.down(); await c.mouse.move(r.x + r.width / 2, y, { steps: 5 }); await c.mouse.move(r.x + r.width - 6, y, { steps: 5 }); await wait(900); const sl = await w.sl(); await c.mouse.move(r.x + r.width / 2, y, { steps: 3 }); await wait(120); const at = (r.width / 2 - 8 + (await w.sl())) / (await w.px()) - 0.3; await c.mouse.up(); await wait(350); const s = st(await P(), f); return sl > 100 && near(s[0], at, 12 / (await w.px())) && near(s[1] - s[0], 1, 1e-5) || [sl, s, at]; });
    await step('几百段一起拖：每帧都跟得上', async () => { const { ids: big, pips: v } = await build('几百段', 0, 1); await ops([...Array(400)].map((_, i) => ['add_solid', { color: '#' + (0x303030 + (i % 9) * 0x111100).toString(16), durationUs: US }])); const all = mainOf(await P()).clips.map((x) => x.id); await w.open(); const a = await mid(all[200]), y = (await rowY(await idx(v[0]))).y; await c.mouse.click(a.x, a.y); await w.key('Control+a', 300); if ((await picked()) !== 400) return await w.selText();
      await c.mouse.move(a.x, a.y); await c.mouse.down(); await c.mouse.move(a.x, y, { steps: 4 });
      await c.evaluate(() => { const f = (window.__f = []); let t = performance.now(); const go = (n) => { f.push(n - t); t = n; if (window.__f === f) requestAnimationFrame(go); }; requestAnimationFrame(go); });
      for (let i = 0; i < 90; i++) await c.mouse.move(a.x + 150 * Math.sin(i / 9), y + (i % 20 < 10 ? 0 : -30)); const f = (await c.evaluate(() => { const f = window.__f; window.__f = null; return f; })).slice(2).sort((x, y) => x - y); await c.mouse.move(a.x + 60, y); await c.mouse.up(); await wait(900); const p = await P(); console.log(`    400 段：每帧中位 ${f[f.length >> 1].toFixed(1)} 毫秒，95% 在 ${f[Math.floor(f.length * 0.95)].toFixed(1)} 毫秒内`); return of(p, all[0]).id === v[0] && of(p, all[0]).clips.length === 400 && f[Math.floor(f.length * 0.95)] < 50 || [of(p, all[0]).clips.length, f.at(-1)]; });
  });

  // 字幕、音频各走一遍；row 是这一类的第几条轨道
  for (const [kind, name] of [['text', '字幕'], ['audio', '音频']]) await part(name, async () => {
    const audio = kind === 'audio', rowsOf = (p) => p.tracks.filter((t) => t.kind === kind), shape = (p) => p.tracks.map((t) => [t.id, t.clips.map((x) => [x.id, x.startUs])]);
    const put = (m, t, i, d = 1) => (audio ? ['add_clip', { mediaId: m('配乐'), trackId: t, startUs: i * US, inUs: (i % 10) * US, durationUs: d * US }] : ['add_text', { text: '字幕' + i, trackId: t, startUs: i * US, durationUs: d * US, style: { size: 0.06, color: '#ffe08a', bold: true, stroke: '#000000', strokeWidth: 0.1, animation: 'karaoke', highlight: '#ff4a1c' }, y: -0.3 }]);
    const dress = (id) => ['set_clip', { clipId: id, patch: audio ? { volume: 0.6, fadeInUs: 200000, fadeOutUs: 150000, keyframes: [{ atUs: 0, property: 'volume', value: 0.2 }, { atUs: 500000, property: 'volume', value: 0.8 }] } : { anim: { in: 'fade', inUs: 200000 }, transform: { x: 0.1, y: -0.3, scale: 1.1, rotation: 3, opacity: 0.9 } } }];
    /** 一条画面垫底，两条这一类的轨道，n 段放在第一条 */
    const make = async (title, n, role) => { const m = await w.make(title, ['甲.mp4', '配乐.wav']); await ops([['add_clip', { mediaId: m('甲') }]]); const t2 = (await ops([['add_track', { kind, ...(role && { audioRole: role }) }]])).results[0].trackId, t1 = rowsOf(await P()).find((t) => t.id !== t2).id; const ids = (await ops([...Array(n)].map((_, i) => put(m, t1, i)))).results.map((x) => x.clipIds[0]); await ops(ids.map(dress)); return { m, ids, t1, t2 }; };
    const y = async (id) => { await see(id); return (await rowY(await idx(id))).y; };
    /** 这一类最外侧的空处：字幕往上，声音往下。声音先滚到底，好让下面露出来 */
    const outer = async () => { if (audio) { await c.locator('.tl-scroll').evaluate((e) => (e.scrollTop = 9999)); await wait(150); const p = await P(); return (await rowY(p.tracks.length - 1)).end + 12; } await c.locator('.tl-scroll').evaluate((e) => (e.scrollTop = 0)); await wait(150); return (await rowY(0)).top - 12; };
    for (const n of [1, 4, 50]) {
      const { ids, t1, t2 } = await make(`${name} ${n}`, n + 1), g = ids.slice(1); await w.open();
      await step(`${n} 段：换到另一条${name}轨，内容和时间不变，一步撤销、重做`, async () => { const p0 = await P(), s0 = st(p0, g); const to = await y(t2); await pick(g); if (n > 1 && (await picked()) !== n) return '没框中 ' + (await w.selText()); await drag(g[n >> 1], 0, to, () => n === 4 && shot(`${name}换轨-拖动中`)); const p = await P(); if (!(g.every((id) => of(p, id).id === t2) && same(st(p, g), s0) && same(inner(p, g), inner(p0, g)) && of(p, ids[0]).id === t1)) return shape(p); if (n > 1 && (await picked()) !== n) return '选中没了'; const u = await undoes(p0); return u !== true ? u : same(shape(await P()), shape(p)) || '重做不对'; });
      await step(`${n} 段：同时左右移动再换回来，间隔不变`, async () => { const p0 = await P(), s0 = st(p0, g); const to = await y(t1); await drag(g[0], 1.5, to); const p = await P(), s = st(p, g), d = s[0] - s0[0]; return d > 1 && d < 2 && s.every((x, i) => near(x - s0[i], d, 1e-5)) && g.every((id) => of(p, id).id === t1) && same(inner(p, g), inner(p0, g)) || [s0, s, shape(p).map((x) => x[1].length)]; });
      await step(`${n} 段：拖到最外侧，进一条新${name}轨`, async () => { const p0 = await P(), s0 = st(p0, g); await drag(g[0], 0, await outer(), () => n === 4 && shot(`新${name}轨-拖动中`)); const p = await P(), t = of(p, g[0]), l = rowsOf(p); return l.length === rowsOf(p0).length + 1 && t.clips.length === n && l[audio ? l.length - 1 : 0] === t && same(st(p, g), s0) && same(inner(p, g), inner(p0, g)) && (await undoes(p0)) || shape(p); });
    }
    const { m, ids, t1, t2 } = await make(`${name}两条轨`, 4), low = (await ops([0, 1].map((i) => put(m, t2, i)))).results.map((x) => x.clipIds[0]), top2 = ids.slice(0, 2); await ops(low.map(dress)); await w.open();
    const all = [...top2, ...low], choose = async (l) => { await w.key('Escape', 100); await pick([l[0]]); for (const id of l.slice(1)) await pick([id], true); };
    await step(`两条${name}轨的都选中，整体移动：上下关系和对应时间不乱`, async () => { const p0 = await P(), s0 = st(p0, all), to = await y(audio ? t2 : t1); await y(t2); await choose(all); if ((await picked()) !== 4) return await w.selText(); const a = audio ? top2[0] : low[0]; await drag(a, 4.2, to, () => shot(`两条${name}轨-拖动中`)); const p = await P(), s = st(p, all), d = s[0] - s0[0], i = (id) => p.tracks.indexOf(of(p, id)); return d > 3.5 && s.every((x, k) => near(x - s0[k], d, 1e-5)) && i(top2[0]) < i(low[0]) && of(p, top2[1]) === of(p, top2[0]) && of(p, low[1]) === of(p, low[0]) && same(inner(p, all), inner(p0, all)) && (await undoes(p0)) || [s0, s, shape(p)]; });
    await w.key('Control+z', 300);
    await step('放不下：不覆盖，进一条新轨', async () => { const p0 = await P(), g = ids.slice(0, 3), to = await y(t2); await choose(g); await drag(g[0], 0, to, () => shot(`${name}放不下-拖动中`)); const p = await P(), t = of(p, g[0]); return t.clips.length === 3 && t.id !== t1 && t.id !== t2 && same(clip(p, low[0]), clip(p0, low[0])) && of(p, low[0]).clips.length === 2 && (await undoes(p0)) || shape(p); });
    await w.key('Control+z', 300);
    await step('锁定：放不进去，说明原因', async () => { await ops([['set_track', { trackId: t2, locked: true }]]); await wait(300); const p0 = await P(), to = await y(t2); await choose(ids.slice(2)); await drag(ids[2], 0, to); const ok = same((await P()).tracks, p0.tracks), t = await w.toast(); await choose([ids[2]]); await drag(ids[2], 0, to); const one = same((await P()).tracks, p0.tracks); await ops([['set_track', { trackId: t2, locked: false }]]); return ok && one && /锁定/.test(t) || [ok, one, t]; });
    const dir = path.resolve(w.OUT, `export-${kind}-${w.VW}`); fs.rmSync(dir, { recursive: true, force: true }); fs.mkdirSync(dir, { recursive: true });
    const out = async (o) => { let j = await w.api('POST', '/api/cut/exports', { projectId: w.id, options: { dir, resolution: '720', fps: 25, quality: 'standard', codec: 'h264', ...o } }); for (let i = 0; !['done', 'failed'].includes(j.status) && i < 400; i++) { await wait(150); j = (await w.api('GET', '/api/cut/exports')).jobs.find((x) => x.id === j.id); } if (j.status !== 'done') throw Error(j.error || j.status); return j; };
    const sum = (f) => execFileSync('ffmpeg', ['-v', 'error', '-i', f, '-map', audio ? '0:a' : '0:v', '-f', 'md5', '-']).toString();
    await step('导出：换轨前后的成片一模一样，剪映草稿的轨道位置对', async () => { const a = await out({ name: '前', format: 'mp4' }), g = ids.slice(2); await wait(300); const to = await y(t2); await choose(g); await drag(g[0], 0, to); if (!g.every((id) => 1) || of(await P(), g[0]).id !== t2) return '没换过去'; const b = await out({ name: '后', format: 'mp4' }), j = await out({ name: '草稿', format: 'jianying' }), f = JSON.parse(fs.readFileSync(path.join(j.output, 'draft_content.json'))), l = f.tracks.filter((t) => t.type === kind).map((t) => t.segments.map((x) => x.target_timerange.start / US).join()).sort(); return sum(a.output) === sum(b.output) && l.includes('0,1') && l.includes('0,1,2,3') || [sum(a.output), sum(b.output), l]; });
    if (audio) {
      const q = await make('音频用途', 4, 'music'), g = q.ids.slice(1); await w.open();
      for (const k of [1, 3]) await step(`${k} 段拖到用途不同的配乐轨：不混进去，也不失败，进一条同用途的新轨`, async () => { const p0 = await P(), to = await y(q.t2); await choose(g.slice(0, k)); await drag(g[0], 0, to, () => shot(`用途不同-${k}段-拖动中`)); const p = await P(), t = of(p, g[0]); const ok = !(t.audioRole) && t.id !== q.t1 && t.clips.length === k && p.tracks.find((x) => x.id === q.t2).clips.length === 0 && same(inner(p, g), inner(p0, g)); const u = await undoes(p0); await w.key('Control+z', 300); return ok && u || shape(p); });
      await step('下面还有同用途的轨道：改放那里', async () => { const t3 = (await ops([['add_track', { kind: 'audio' }]])).results[0].trackId; await wait(300); const to = await y(q.t2); await choose(g); await drag(g[0], 0, to, () => shot('用途不同-有同类-拖动中')); const p = await P(); return g.every((id) => of(p, id).id === t3) || shape(p); });
      await step('整条静音、调过音量的声音轨拖走，设置还在', async () => { await w.key('Control+z', 300); await ops([['set_track', { trackId: q.t1, muted: true, volumeDb: -6 }]]); await wait(300); await y(q.t1); await choose(q.ids); await drag(q.ids[0], 0, await outer()); const p = await P(), t = of(p, q.ids[0]); return t.clips.length === 4 && t.muted && t.volumeDb === -6 && p.tracks.at(-1) === t || [t, shape(p)]; });
    }
  });

  await part('三类混选', async () => {
    const { ids, m } = await build('三类混选', 4, 0); const snd = (await ops([1, 2].map((i) => ['add_clip', { mediaId: m('配乐'), startUs: i * US, durationUs: US }]))).results.map((x) => x.clipIds[0]), cap = (await ops([1, 2].map((i) => ['add_text', { text: '字' + i, startUs: i * US, durationUs: US }]))).results.map((x) => x.clipIds[0]);
    // 各留一段不选，免得整条轨道搬走看不出换轨
    await ops([['add_clip', { mediaId: m('配乐'), startUs: 9 * US, durationUs: US }], ['add_text', { text: '留', startUs: 9 * US, durationUs: US }]]); await w.open(); const pic = ids.slice(1, 3), all = [...pic, ...snd, ...cap];
    const kinds = { 画面: pic, 音频: snd, 字幕: cap };
    for (const [n, g] of Object.entries(kinds)) await step(`三类一起选中，按住${n}换轨：${n}进新轨，另两类只跟着左右走`, async () => { const p0 = await P(), s0 = st(p0, all); await w.key('Escape', 100); for (const [i, id] of all.entries()) { await see(of(p0, id).id); await pick([id], i > 0); } if ((await picked()) !== 6) return await w.selText();
      if (n === '音频') await c.locator('.tl-scroll').evaluate((e) => (e.scrollTop = 9999)); else await c.locator('.tl-scroll').evaluate((e) => (e.scrollTop = 0)); await wait(150);
      const to = n === '音频' ? (await rowY(p0.tracks.length - 1)).end + 12 : (await rowY(0)).top - 12; await drag(g[0], 3.6, to, () => shot(`三类混选-${n}-拖动中`)); const p = await P(), s = st(p, all), d = s[0] - s0[0];
      const ok = d > 3 && s.every((x, i) => near(x - s0[i], d, 1e-5)) && Object.entries(kinds).every(([k, l]) => l.every((id) => of(p, id) === of(p, l[0]) && of(p, id).kind === of(p0, id).kind) && (k === n) === (of(p, l[0]).id !== of(p0, l[0]).id)) && same(inner(p, all), inner(p0, all)); const u = await undoes(p0); await w.key('Control+z', 300); return ok && u || [s0, s, p.tracks.map((x) => [x.name, x.clips.length])]; });
  });

  await part('不丢', async () => {
    const { ids, pips, m } = await build('不丢', 5), g = ids.slice(1, 4); await ops([['create_compound', { clipIds: [ids[4]], name: '合' }]]); const comp = mainOf(await P()).clips.at(-1).id;
    await ops([['set_clip', { clipId: g[0], patch: { transitionIn: { kind: 'dissolve', durationUs: 300000 }, grade: { look: 'film', intensity: 0.5 } } }], ['set_clip', { clipId: g[1], patch: { transitionIn: { kind: 'zoom', durationUs: 300000 } } }], ['add_effect', { effect: 'glow', clipId: g[1] }], ['add_keyframe', { clipId: g[2], property: 'scale', atUs: 0, value: 1 }], ['add_keyframe', { clipId: g[2], property: 'scale', atUs: 500000, value: 1.4 }], ['detach_audio', { clipIds: g }]]); await w.open(); const all = [...g, comp];
    await step('转场、关键帧、特效、滤镜、复合片段、分离的原声都在；分开的转场有提示', async () => { const p0 = await P(), snd = p0.tracks.filter((t) => t.kind === 'audio'); await pick(all); if ((await picked()) !== 4) return await w.selText(); await drag(g[0], 0, (await rowY(await idx(pips[0]))).y); await shot('不丢-松手后'); const p = await P(), t = await w.toast(); return same(inner(p, all), inner(p0, all)) && of(p, g[0]).id === pips[0] && same(p.tracks.filter((t) => t.kind === 'audio'), snd) && /转场/.test(t) && (await undoes(p0)) || [t, p.tracks.map((x) => x.clips.length)]; });
    const dir = path.resolve(w.OUT, 'export-' + w.VW); fs.rmSync(dir, { recursive: true, force: true }); fs.mkdirSync(dir, { recursive: true });
    const out = async (o) => { let j = await w.api('POST', '/api/cut/exports', { projectId: w.id, options: { dir, resolution: '720', fps: 25, quality: 'standard', codec: 'h264', ...o } }); for (let i = 0; !['done', 'failed'].includes(j.status) && i < 400; i++) { await wait(150); j = (await w.api('GET', '/api/cut/exports')).jobs.find((x) => x.id === j.id); } if (j.status !== 'done') throw Error(j.error || j.status); return j; };
    await step('导出成片：换轨后的片段在原来的时刻出现', async () => { const j = await out({ name: '成片', format: 'mp4' }); const px = (t) => [...execFileSync('ffmpeg', ['-v', 'error', '-ss', String(t), '-i', j.output, '-frames:v', '1', '-vf', 'scale=1:1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'])]; const [r, gn, b] = [px(0.5), px(2.5), px(1.6)]; console.log('    颜色', r, b, gn); return r[0] > r[2] && b[2] > b[0] && gn[1] > gn[0] && gn[1] > gn[2] || [r, b, gn]; });
    await step('剪映草稿：上面的轨道有这几段，时间对得上', async () => { const j = await out({ name: '草稿', format: 'jianying' }); const f = JSON.parse(fs.readFileSync(path.join(j.output, 'draft_content.json'))), v = f.tracks.filter((t) => t.type === 'video').map((t) => t.segments.map((s) => s.target_timerange.start / US)); return v.some((l) => l.length === 1 && l[0] === 0) && v.some((l) => same(l.slice(0, 3), [1, 2, 3])) || v; });
  });
  await w.done();
}).catch((e) => { console.error(e); process.exit(2); });
