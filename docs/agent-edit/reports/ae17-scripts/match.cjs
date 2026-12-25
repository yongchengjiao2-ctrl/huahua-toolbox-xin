// 同一工程的成片、剪映草稿比对：两份原声会不会叠加。用法 node match.cjs <cut-engine> <界面 dist> <带人声的视频>
const L = require('../ae13-scripts/lib.cjs'), { sleep, US } = L, { execFileSync, spawnSync } = require('child_process'), path = require('path');
const [bin, ui, file] = process.argv.slice(2);
const level = (f, dur) => +/mean_volume: (\S+)/.exec(spawnSync('ffmpeg', ['-hide_banner', '-t', String(dur), '-i', f, '-vn', '-af', 'aresample=48000,volumedetect', '-f', 'null', '-']).stderr)[1];
(async () => {
  const dir = L.tmp('hh-match-'), e = await L.engine(bin, ui, dir + '/data');
  const made = await e.api('POST', '/projects', { name: '比对', ratio: '16:9' }), id = (made.project || made).id;
  const { imported } = await e.api('POST', `/projects/${id}/media`, { paths: [file] }), mediaId = imported[0].id;
  await e.api('POST', `/projects/${id}/ops`, { ops: [{ type: 'add_clip', args: { mediaId, durationUs: 6 * US } }, { type: 'add_clip', args: { mediaId, durationUs: 6 * US, startUs: 0, asAudio: true } }] });
  const out = async (o) => { const j = await e.api('POST', '/exports', { projectId: id, options: { dir, ...o } }), jid = (j.job || j).id; for (;;) { const x = (await e.api('GET', '/exports')).jobs.find((v) => v.id === jid); if (x.status === 'done') return x.output; if (x.status === 'failed') throw Error(x.error); await sleep(200); } };
  const wav = await out({ format: 'wav', name: 'w' }), jy = await out({ format: 'jianying', name: 'j' });
  const draft = JSON.parse(execFileSync('sh', ['-c', `cat "$(find '${jy}' -name draft_content.json | head -1)"`]));
  console.log(JSON.stringify({ 素材响度: level(file, 6), 成片响度: level(wav, 6), 剪映草稿里各轨音量: draft.tracks.filter((t) => t.type !== 'text').map((t) => [t.type, ...t.segments.map((s) => s.volume)]) }));
  await e.stop();
})().catch((x) => { console.error(x); process.exit(1); });
