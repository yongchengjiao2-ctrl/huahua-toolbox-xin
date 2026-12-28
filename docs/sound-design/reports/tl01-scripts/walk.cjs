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
    await step('声音拖到最下面，整组进新的音频轨；画面不动', async () => { const s2 = (await ops([['add_clip', { mediaId: m('配乐'), startUs: 4 * US, durationUs: US }]])).results[0].clipIds[0]; await wait(300); const p0 = await P(); await choose([snd, s2]); const l = await rowY(p0.tracks.length - 1); await drag(snd, 0, l.end + 14, () => shot('新音频轨-拖动中')); const p = await P(), t = of(p, snd); return t === of(p, s2) && t.kind === 'audio' && t.id !== of(p0, snd).id && st(p, [snd, s2]).join() === '1,4' || p.tracks.map((x) => [x.name, x.clips.length]); });
    for (const [n, op] of [['字幕', (i) => ['add_text', { text: '字' + i, startUs: (6 + 2 * i) * US, durationUs: US }]], ['贴纸', (i) => ['add_text', { text: '🎉', sticker: true, startUs: (6 + 2 * i) * US, durationUs: US }]], ['特效', (i) => ['add_effect', { effect: 'blur', startUs: (6 + 2 * i) * US, durationUs: US }]]])
      await step(`${n}：几段一起拖到最上面，进一条同类新轨`, async () => { const g = (await ops([op(0), op(1), op(2)])).results.map((x) => x.clipIds[0]); await wait(400); const p0 = await P(), s0 = st(p0, g); await w.head(of(p0, g[0]).name); await wait(150); const k = of(p0, g[0]).kind; await choose(g); await drag(g[0], 0, (await w.box()).y + 8, () => wait(500)); const p = await P(), t = of(p, g[0]); return t.kind === k && t.id !== of(p0, g[0]).id && g.every((id) => of(p, id) === t) && same(st(p, g), s0) || p.tracks.map((x) => [x.name, x.clips.length]); });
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
