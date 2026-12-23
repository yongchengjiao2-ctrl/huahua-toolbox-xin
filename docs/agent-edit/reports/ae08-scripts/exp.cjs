// 从界面导出 mp4/mov/hevc/mp3/wav/剪映（引用、复制），node exp.cjs W OUT MEDIA
(async () => {
  const [, , W, out, media] = process.argv; const t = await require(__dirname + '/../ae05-scripts/lib.cjs')(W, out); const { token, C, page, shot, ctx, fs } = t; const US = 1e6;
  const req = async (m, p, d) => { const r = await ctx.request.fetch(C + p, { method: m, headers: { 'X-Cut-Token': token }, data: d }); const j = await r.json(); if (!r.ok()) throw Error(p + ' ' + JSON.stringify(j).slice(0, 300)); return j; }; const post = (p, d) => req('POST', p, d);
  fs.mkdirSync(W + '/exp', { recursive: true }); fs.mkdirSync(W + '/jy', { recursive: true });
  const set = await t.cut('/api/cut/settings').catch(() => ({})); await req('PUT', '/api/cut/settings', { ...(set.settings || set), exportDir: W + '/exp', jianyingDir: W + '/jy' }).catch((e) => console.log('设置', e.message));
  const made = await post('/api/cut/projects', { name: '导出走查', ratio: '16:9' }); const id = (made.project || made).id; const U = '/api/cut/projects/' + id;
  await post(U + '/media', { paths: ['甲', '乙', '丙', '丁'].map((n) => `${media}/${n}.mp4`).concat(media + '/音乐.wav') }); await post(U + '/open', {});
  const P = async () => (await t.cut(U)).project; const p0 = await P(); const mid = (n) => p0.media.find((m) => m.name.startsWith(n)).id;
  const ops = async (o) => (await post(U + '/ops', { label: '准备', ops: o })).project; const by = (p, n, k) => p.tracks.filter((x) => !k || x.kind === k).flatMap((x) => x.clips).find((c) => c.mediaId === mid(n));
  let p = await ops(['甲', '乙', '丁'].map((n, i) => ({ type: 'add_clip', args: { mediaId: mid(n), startUs: i * 6 * US } })));
  p = await ops([{ type: 'set_clip', args: { clipId: by(p, '乙').id, patch: { speed: 2 } } }]);            // 甲0-6 乙6-9(2×) 丁9-15
  p = await ops([{ type: 'detach_audio', args: { clipId: by(p, '丁').id } }]);
  p = await ops([{ type: 'move_clip', args: { clipId: by(p, '丁', 'audio').id, startUs: 10 * US } }, { type: 'trim_clip', args: { clipId: by(p, '丁', 'audio').id, side: 'right', toUs: 13 * US } }]); // 丁原声 10-13
  { const q = await ops([{ type: 'add_track', args: { kind: 'video' } }]); p = await ops([{ type: 'add_clip', args: { mediaId: mid('丙'), startUs: 2 * US, trackId: q.tracks.find((x) => x.kind === 'video' && !x.main).id } }]); }
  p = await ops([{ type: 'trim_clip', args: { clipId: by(p, '丙').id, side: 'right', toUs: 4 * US } }, { type: 'set_clip', args: { clipId: by(p, '丙').id, patch: { transform: { x: 0.6, y: -0.6, scale: 0.3, rotation: 0, opacity: 1 } } } }]); // 右上角画中画 2-4
  p = await ops([{ type: 'add_clip', args: { mediaId: mid('音乐'), startUs: 1 * US } }]); let mu = p.tracks.find((x) => x.clips.some((c) => c.mediaId === mid('音乐')));
  p = await ops([{ type: 'trim_clip', args: { clipId: mu.clips[0].id, side: 'right', toUs: 15 * US } }, { type: 'set_track', args: { trackId: mu.id, volumeDb: -12 } }, { type: 'add_text', args: { text: '字幕测试 Hello', startUs: 5 * US, durationUs: 2 * US } }]);
  console.log(p.tracks.map((k) => `${k.name}[${k.clips.map((c) => `${(p.media.find((m) => m.id === c.mediaId)?.name || c.text)[0]}${c.startUs / US}+${c.durationUs / US}`).join(' ')}]`).join(' | ')); fs.writeFileSync(out + '/project.json', JSON.stringify(p, null, 1));
  const c = await page('cut', `${C}/?token=${token}`); await c.waitForTimeout(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await c.waitForTimeout(1500); await shot(c, '10-导出前');
  const wait = async (n) => { for (let i = 0; i < 240; i++) { const l = (await t.cut('/api/cut/exports')).jobs; const j = l.find((x) => x.options.name === n); if (j && ['done', 'failed', 'error', 'canceled'].includes(j.status)) return j; await c.waitForTimeout(250); } throw Error(n + ' 导出超时'); };
  const made2 = []; for (const [n, fmt, extra] of [['成片', 'MP4', ''], ['成片mov', 'MOV', ''], ['成片hevc', 'MP4', 'H.265'], ['成片mp3', 'MP3', ''], ['成片wav', 'WAV', ''], ['剪映引用', '剪映草稿', '引用原文件'], ['剪映复制', '剪映草稿', '复制进草稿']]) {
    await c.locator('.topbar').getByRole('button', { name: '导出', exact: true }).or(c.getByRole('button', { name: '导出', exact: true })).first().click(); const d = c.locator('.export-dialog'); await d.waitFor(); await d.locator('input').first().fill(n); const pick = (x) => d.getByRole('radio', { name: x, exact: true }).click(); await pick(fmt); if (extra) await pick(extra); else if (/MP4|MOV/.test(fmt)) await pick('H.264'); await c.waitForTimeout(250); if (['成片', '剪映引用'].includes(n)) await shot(c, '11-导出-' + n);
    await d.getByRole('button', { name: '导出', exact: true }).last().click(); const j = await wait(n); made2.push({ n, status: j.status, out: j.output, err: j.error, warn: j.warnings }); await c.waitForTimeout(500); }
  await shot(c, '12-导出记录'); fs.writeFileSync(out + '/jobs.json', JSON.stringify(made2, null, 1)); for (const x of made2) console.log(JSON.stringify(x)); await t.done();
})().catch((e) => { console.log('ERR', e.stack.slice(0, 900)); process.exit(1); });
