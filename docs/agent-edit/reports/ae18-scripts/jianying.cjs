// 导出剪映草稿：特效轨、滤镜轨、附在片段上的特效。用法 node jianying.cjs <cut-engine> <素材目录> <输出目录>，随后 PYTHONPATH=<pyJianYingDraft> python3 check-jianying.py <输出目录>
const fs = require('fs'), os = require('os'), { spawn } = require('child_process');
(async () => {
  const [, , BIN, MEDIA, OUT] = process.argv, US = 1e6, sleep = (ms) => new Promise((r) => setTimeout(r, ms)); fs.rmSync(OUT, { recursive: true, force: true }); fs.mkdirSync(OUT, { recursive: true }); const data = fs.mkdtempSync(os.tmpdir() + '/ae18j-');
  const eng = spawn(BIN, ['--data', data, '--addr', '127.0.0.1:0']); process.on('exit', () => eng.kill());
  const C = new URL(await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }))).origin, token = JSON.parse(fs.readFileSync(data + '/engine.json')).token;
  const api = async (p, body) => { const r = await fetch(C + '/api/cut' + p, { method: body ? 'POST' : 'GET', headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j)); return j; };
  const made = await api('/projects', { name: '剪映', ratio: '16:9' }), id = (made.project || made).id; await api(`/projects/${id}/media`, { paths: [`${MEDIA}/实拍0.mp4`] });
  const mediaId = (await api('/projects/' + id)).project.media[0].id, ops = async (...l) => (await api(`/projects/${id}/ops`, { label: '准备', ops: l.map(([type, args]) => ({ type, args })) })).results;
  const clip = (await ops(['add_clip', { mediaId, durationUs: 6 * US }]))[0].clipIds[0];
  await ops(['add_effect', { effect: 'mosaic', startUs: 0, durationUs: US, strength: 0.7 }], ['add_effect', { effect: 'filter', look: 'mono', startUs: US, durationUs: US, grade: { intensity: 0.6 } }], ['add_effect', { effect: 'blur', startUs: 2 * US, durationUs: US, mask: { shape: 'rect' } }],
    ['add_effect', { effect: 'adjust', startUs: 3 * US, durationUs: US, grade: { exposure: 0.4 } }], ['add_effect', { effect: 'vignette', clipId: clip }], ['add_effect', { effect: 'filter', look: 'warm', clipId: clip }], ['add_effect', { effect: 'grain', clipId: clip, startUs: 4 * US, durationUs: US }]);
  const j = await api('/exports', { projectId: id, options: { dir: fs.realpathSync(OUT), name: '特效草稿', format: 'jianying', resolution: 'source' } }), jid = (j.job || j).id;
  for (;;) { const l = await api('/exports'), x = (l.jobs || l).find((v) => v.id === jid); if (x.status === 'done') { console.log((x.warnings || []).join('\n')); break; } if (x.status === 'failed') throw Error(x.error); await sleep(200); }
  process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
