// 造和用户同规模的工程：1920×1080、24 帧、47 秒、106 个片段、19 条轨道、25 个素材。
// long = 用户另一条片子的规模：350 段、9 条轨道，约 3 分钟，画面全是 1080P H.264。
// kind: basic = 画面全是 1080P H.264；mixed = 再混进 4K、H.265、可变帧率。
const fs = require('fs'); const US = 1e6, F = 1e6 / 24;
module.exports = async function build(api, media, kind) {
  const made = await api('POST', '/api/cut/projects', { name: `测量-${kind}`, ratio: '16:9' }), id = (made.project || made).id, U = '/api/cut/projects/' + id;
  await api('POST', U + '/media', { paths: fs.readdirSync(media).filter((n) => !n.includes('.tmp')).sort().map((n) => fs.realpathSync(`${media}/${n}`)) });
  let p = (await api('GET', U)).project; const mid = (n) => p.media.find((m) => m.name.startsWith(n)).id;
  const run = async (list) => { const r = await api('POST', U + '/ops', { label: '造工程', ops: list.map(([type, args]) => ({ type, args })) }); p = r.project; return r.results; };
  await run([['set_project', { fps: 24 }], ...p.tracks.filter((t) => t.kind === 'audio' || t.kind === 'text').map((t) => ['delete_track', { trackId: t.id }])]);
  if (kind === 'long') return long(api, U, id, p, run, () => p, mid);
  // 主轨 38 段：长短来回，最短 14 帧，对齐到帧
  const lens = [40, 24, 18, 52, 30, 14, 22, 36, 28, 16, 44, 26, 20, 33, 48, 15, 24, 38, 21, 30, 27, 45, 19, 32, 24, 14, 50, 29, 23, 35, 40, 17, 26, 31, 42, 25, 20]; lens.push(47 * 24 - lens.reduce((a, b) => a + b, 0));
  const hd = [...Array(12)].map((_, i) => `高清${String(i + 1).padStart(2, '0')}`), pool = kind === 'basic' ? hd : ['高清01', '超清01', '高清02', '可变帧率', '高清265', '高清03', '超清02', '高清04', '高清05', '超清265', '高清06', '可变帧率', '高清07', '超清01', '高清08'];
  const used = {}; let at = 0; const main = p.tracks.find((t) => t.main).id, V = [];
  for (const n of lens) { const name = pool[V.length % pool.length], i = (used[name] = (used[name] ?? 0.5) + 2.6) - 2.6; V.push(['add_clip', { mediaId: mid(name), trackId: main, startUs: Math.round(at * F), inUs: Math.round(i * US), durationUs: Math.round(n * F) }]); at += n; }
  await run(V);
  const mc = () => p.tracks.find((t) => t.main).clips;
  await run([['detach_audio', { trackId: main }]]);
  // 原声分到四条轨道
  const voice = p.tracks.find((t) => t.kind === 'audio'), A = [voice.id];
  for (let i = 0; i < 3; i++) A.push((await run([['add_track', { kind: 'audio' }]]))[0].trackId);
  await run(A.slice(1).map((t) => ['set_track', { trackId: t, audioRole: 'dialogue', name: '视频原声' }]));
  await run(p.tracks.find((t) => t.id === voice.id).clips.map((c, i) => [i, c]).filter(([i]) => i % 4).map(([i, c]) => ['move_clip', { clipId: c.id, trackId: A[i % 4], startUs: c.startUs }]));
  // 音乐 2 条，音效 5 条 10 段
  const add = async (role, list) => { const t = (await run([['add_track', { kind: 'audio' }]]))[0].trackId; await run([['set_track', { trackId: t, audioRole: role }], ...list.map(([n, s, d, i = 0]) => ['add_clip', { mediaId: mid(n), trackId: t, startUs: s * US, inUs: i * US, durationUs: d * US }])]); };
  await add('music', [['音乐01', 0, 46.9]]); await add('music', [['音乐02', 5, 30]]);
  for (let k = 0; k < 5; k++) await add('sfx', [...Array(2)].map((_, i) => [`音效0${(k + i) % 4 + 1}`, 1.3 + k * 2.1 + i * 11, 0.8 + (i % 3) * 0.4]));
  // 画中画 2 条 5 段（关键帧）、图片、字幕 2 条 10 条、特效
  for (let k = 0; k < 2; k++) { const t = (await run([['add_track', { kind: 'video' }]]))[0].trackId;
    const r = await run([...Array(k ? 2 : 3)].map((_, i) => ['add_clip', { mediaId: k && i ? mid('图片01') : mid(hd[(k * 3 + i) % 12]), trackId: t, startUs: Math.round((60 + k * 130 + i * 340) * F), inUs: k && i ? 0 : 17 * US + i * US, durationUs: Math.round(40 * F) }]));
    for (const x of r) await run([['set_clip', { clipId: x.clipIds[0], patch: { transform: { x: 0.62, y: k ? -0.6 : 0.62, scale: 0.28, rotation: 0, opacity: 1 }, volume: 0 } }], ['add_keyframe', { clipId: x.clipIds[0], property: 'scale', atUs: 0, value: 0.2 }], ['add_keyframe', { clipId: x.clipIds[0], property: 'scale', atUs: 1500000, value: 0.3 }]]); }
  for (let k = 0; k < 2; k++) { const t = (await run([['add_track', { kind: 'text' }]]))[0].trackId; await run([...Array(5)].map((_, i) => ['add_text', { text: k ? 'I was right here all along' : '我一直都在这里', trackId: t, startUs: (0.5 + i * 9) * US, durationUs: 3 * US, y: k ? -0.8 : -0.66, style: { size: 0.035, color: '#ffffff', stroke: '#000000', strokeWidth: 0.1 } }])); }
  const m = mc(), tr = [['dissolve', 4], ['wipe_left', 9], ['fade_black', 14], ['zoom', 21], ['dissolve', 28], ['flash', 33]];
  await run([...tr.map(([kind, i]) => ['set_clip', { clipId: m[i].id, patch: { transitionIn: { kind, durationUs: 400000 } } }]),
    ...[[2, 'film'], [11, 'warm'], [17, 'cool']].map(([i]) => ['set_clip', { clipId: m[i].id, patch: { grade: { intensity: 1, exposure: 0.05, contrast: 0.1, saturation: 0.15, temperature: 0.1, tint: 0, highlights: 0, shadows: 0 } } }]),
    ['set_clip', { clipId: m[7].id, patch: { fadeInUs: 0 } }], ['add_keyframe', { clipId: m[10].id, property: 'scale', atUs: 0, value: 1 }], ['add_keyframe', { clipId: m[10].id, property: 'scale', atUs: 1500000, value: 1.2 }]]);
  const count = () => p.tracks.reduce((n, t) => n + t.clips.length, 0);
  await run([['add_effect', { effect: 'filter', look: 'warm', startUs: 20 * US, durationUs: 2 * US }]]).catch(() => run([['add_effect', { effect: 'vignette', startUs: 20 * US, durationUs: 2 * US }]]));
  const t = (await run([['add_track', { kind: 'audio' }]]))[0].trackId; while (count() < 106) { const k = count(); await run([['add_clip', { mediaId: mid('音效0' + (k % 4 + 1)), trackId: t, startUs: (2 + (k % 20) * 2) * US, durationUs: 0.6 * US }]]); }
  while (p.tracks.length < 19) await run([['add_track', { kind: 'effect' }]]);
  return { id, project: p, clips: count(), tracks: p.tracks.length, media: p.media.length };
};

async function long(api, U, id, p0, run, P, mid) {
  const main = P().tracks.find((t) => t.main).id, V = []; let at = 0;
  for (let i = 0; i < 125; i++) { const n = [36, 22, 48, 28, 18, 40, 30, 55, 24, 33][i % 10] + (i % 3); V.push(['add_clip', { mediaId: mid(`高清${String((i * 5) % 12 + 1).padStart(2, '0')}`), trackId: main, startUs: Math.round(at * F), inUs: Math.round((0.5 + ((i * 2.7) % 20)) * US), durationUs: Math.round(n * F) }]); at += n; }
  await run(V); await run([['detach_audio', { trackId: main }]]); const m = P().tracks.find((t) => t.main).clips, voice = P().tracks.find((t) => t.kind === 'audio').id;
  const B = (await run([['add_track', { kind: 'audio' }]]))[0].trackId; await run([['set_track', { trackId: B, audioRole: 'dialogue', name: '视频原声' }]]);
  await run(P().tracks.find((t) => t.id === voice).clips.filter((_, i) => i % 2).map((c) => ['move_clip', { clipId: c.id, trackId: B, startUs: c.startUs }]));
  const T = async (kind, role) => { const t = (await run([['add_track', { kind }]]))[0].trackId; if (role) await run([['set_track', { trackId: t, audioRole: role }]]); return t; }, sec = (at * F) / US;
  const music = await T('audio', 'music'); await run([0, 1, 2].map((i) => ['add_clip', { mediaId: mid('音乐01'), trackId: music, startUs: i * 58 * US, durationUs: 57 * US }]));
  for (let k = 0; k < 2; k++) { const t = await T('audio', 'sfx'); await run([...Array(12)].map((_, i) => ['add_clip', { mediaId: mid('音效0' + ((i + k) % 4 + 1)), trackId: t, startUs: (2 + k * 5 + i * 13) * US, durationUs: 1.2 * US }])); }
  const pip = await T('video'); await run([...Array(5)].map((_, i) => ['add_clip', { mediaId: mid('高清0' + (i + 1)), trackId: pip, startUs: (12 + i * 30) * US, inUs: 18 * US, durationUs: 2 * US }])); await run(P().tracks.find((t) => t.id === pip).clips.map((c) => ['set_clip', { clipId: c.id, patch: { transform: { x: 0.62, y: 0.62, scale: 0.28, rotation: 0, opacity: 1 }, volume: 0 } }]));
  const count = () => P().tracks.reduce((n, t) => n + t.clips.length, 0), rest = 350 - count(), per = Math.ceil(rest / 2);
  for (let k = 0; k < 2; k++) { const t = await T('text'), n = k ? rest - per : per; await run([...Array(n)].map((_, i) => ['add_text', { text: k ? 'I was right here' : '我一直都在这里', trackId: t, startUs: Math.round((0.2 + (i * (sec - 2)) / n) * US), durationUs: 1.5 * US, y: k ? -0.8 : -0.66, style: { size: 0.035, color: '#ffffff', stroke: '#000000', strokeWidth: 0.1 } }])); }
  await run(m.filter((_, i) => i % 15 === 7).map((c) => ['set_clip', { clipId: c.id, patch: { transitionIn: { kind: 'dissolve', durationUs: 400000 } } }]));
  return { id, project: P(), clips: count(), tracks: P().tracks.length, media: P().media.length };
}
