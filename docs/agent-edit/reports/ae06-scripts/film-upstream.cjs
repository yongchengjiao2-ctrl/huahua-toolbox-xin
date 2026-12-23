// 成片走查的假上游：对话、语音识别、火山方舟音效三个接口都在本机，不联网。
// 假模型按固定流程用真实的工具结果干活，只能证明流程走得通，不能证明选镜眼光。虚焦和过曝是照素材清单“看出来”的。
// 用法 node film-upstream.cjs <工作目录>（由 ae05-scripts/up.sh 启动，证书由 film-up.sh 生成）
const http = require('http'), https = require('https'), net = require('net'), fs = require('fs'); const D = process.argv[2]; const { lines, names, takes, covers } = require('./film-data.cjs');
const log = (o) => fs.appendFileSync(D + '/calls.jsonl', JSON.stringify(o) + '\n'); const byName = Object.fromEntries(takes.map((t) => [t.name, t])); const plain = (s) => s.replace(/\.[a-z0-9]+$/i, '');
const parts = { 'I never left.': '我从没离开过，', 'You just stopped looking for me.': '是你不再找我了。' }; const zhOf = (en) => parts[en] || Object.values(lines).find((l) => l[0] === en)?.[1]; const norm = (s) => s.toLowerCase().replace(/[^a-z]/g, '');
let job = {}; const call = (name, args = {}) => ({ name, arguments: JSON.stringify(args) });
// 每一轮：读上一轮的结果 → 决定下一步。has 看这个 Skill 开放了什么
function next(turn, res, has, body) {
  const J = job, main = () => J.clips.map((c) => c.id);
  switch (J.step) {
    case 'read': J.step = 'takes'; return ['先看草稿、素材和剧本。', [call('get_project'), call('list_media'), call('read_script')]];
    case 'takes': {
      J.media = res[1].media.filter((m) => m.kind === 'video').map((m) => ({ ...m, take: byName[plain(m.name)] })); J.script = res[2].text || ''; J.step = 'look'; J.queue = J.media.filter((m) => m.take);
      return [J.script ? '剧本一共 6 场，先查每条重拍有没有黑场和静帧。' : '没有剧本，按台词和画面来剪。先查每条重拍。', [call('review_takes')]];
    }
    case 'look': {
      if (res[0]?.takes) J.review = Object.fromEntries(res[0].takes.map((t) => [t.mediaId, t]));
      const batch = J.queue.splice(0, 5); if (!J.queue.length) J.step = 'hear';
      return ['分批看画面，边看边记。', batch.flatMap((m) => [call('look_at_media', { mediaId: m.id, frames: 3 }), call('note_media', { mediaId: m.id, text: `第 ${m.take.scene} 场，${{ blur: '虚焦', bright: '过曝', still: '画面不动', black: '黑场' }[m.take.flaw] || '画面清楚，表演完整'}` })])];
    }
    case 'hear': J.step = 'cut'; return ['画面看完了，再对台词。', J.media.filter((m) => m.take).map((m) => call('get_transcript', { mediaId: m.id }))];
    case 'cut': {
      const heard = J.media.filter((m) => m.take); J.asr = res[0]?.ok !== false; J.pick = []; J.notes = [];
      heard.forEach((m, i) => { m.said = J.asr ? (res[i].lines || []).map((l) => l.text).join(' ') : ''; });
      for (const s of Object.keys(lines)) {
        const why = [], good = [];
        for (const m of heard.filter((x) => x.take.scene === +s)) {
          const r = J.review[m.id] || {}, bad = r.problem ? r.problem.replace('几乎', '') : { blur: '虚焦', bright: '过曝' }[m.take.flaw];
          const slip = J.asr && J.script && !norm(J.script).includes(norm(m.said)) ? `念错，说成了“${m.said}”` : '';
          (bad || slip) ? why.push(`弃掉第 ${m.take.take} 条：${bad || slip}`) : good.push(m);
        }
        const use = good[good.length - 1]; J.pick.push(use); if (good.length > 1) why.push(...good.slice(0, -1).map((m) => `第 ${m.take.take} 条画面能用，但没法核对台词，用了更靠后的一条`));
        J.notes.push({ title: `第 ${s} 场 · ${names[s]}`, text: `用 ${use.id}。${why.join('；')}` });
      }
      J.step = 'cover'; return ['每场挑好了，按剧本顺序搭起来。', J.pick.map((m) => call('add_clip', { mediaId: m.id, sourceStart: 0.3, duration: 3.4 }))];
    }
    case 'cover': {
      J.clips = res.map((r) => r.clips[0]); const c = J.media.filter((m) => !m.take); J.step = 'detach';
      const at = (i, d) => J.clips[i].start + d;
      return ['接着放空镜、推近和转场。', [call('add_clip', { mediaId: c.find((m) => m.name.includes('林间')).id, overlay: true, start: at(2, 1.2), sourceStart: 1, duration: 1.4 }), call('add_clip', { mediaId: c.find((m) => m.name.includes('雨夜')).id, overlay: true, start: at(4, 1), sourceStart: 1, duration: 1.2 }), call('set_transform', { clipId: J.clips[3].id, motion: 'push_in' }), call('set_transition', { clipId: J.clips[5].id, kind: 'dissolve', duration: 0.4 })]];
    }
    case 'detach': J.step = 'lines'; return ['画面定了，把原声分出来。', [call('detach_audio', { clipIds: main() }), call('get_project')]];
    case 'lines': J.project = res[1]; J.step = 'subs'; return ['算一下剪好以后每句话的时间。', [call('get_transcript', { clipIds: main() })]];
    case 'subs': {
      const guess = () => J.clips.map((c, i) => ({ start: +(c.start + 0.4).toFixed(2), end: +(c.start + 3).toFixed(2), en: lines[i + 1][0], zh: lines[i + 1][1] }));
      const cues = res[0]?.ok === false ? guess() : res[0].lines.map((l) => ({ start: l.start, end: l.end, en: l.text, zh: zhOf(l.text) || '（请核对译文）' }));
      J.step = 'find'; return ['写中英字幕，英文在上。', [call('set_bilingual_captions', { cues })]];
    }
    case 'find': J.step = 'sound'; return ['找找曲库里有没有合适的音乐和音效。', [call('search_audio', { query: '悬疑', kind: 'music' }), call('search_audio', { query: '推门', kind: 'sound_effect' })]];
    case 'sound': {
      const end = J.clips[5].end, cut = J.clips[3].start; J.step = 'place'; const it = res[0].items?.[0];
      if (it) { J.music = it.id; }
      return ['按情绪分段配乐，再补一个推门声。', [call('compose_score', { sections: [{ start: 0, end: cut, mood: '悬疑' }, { start: cut, end, mood: '紧张' }] }), call('make_sound', { text: '木门被用力推开，吱呀一声', duration: 1.5 })]];
    }
    case 'place': {
      J.step = 'check'; const s = res[1]; if (s.ok === false) { J.missing = true; return next(turn, res, has, body); }
      return ['推门声放到最后一场开头。', [call('place_sound', { mediaId: s.mediaId, at: J.clips[5].start + 0.05 })]];
    }
    case 'check': J.step = 'submit'; return ['抽看几处成片画面。', [call('get_frame', { at: 1.5 }), call('get_frame', { at: J.clips[2].start + 1.8 }), call('get_project')]];
    default: {
      const n = [...J.notes]; if (J.missing) n.push({ title: '缺的音效', text: '第 6 场的推门声、第 5 场的远处雷声' }); else n.push({ title: '缺的音效', text: '第 5 场的远处雷声' });
      if (!J.asr) n.push({ title: '请核对', text: '这次读不到台词：没法检查有没有念错，字幕时间是按剧本估的' }); if (!J.script) n.push({ title: '没有剧本', text: '按台词和画面剪的，场次顺序请核对' });
      return ['排好了，请你确认。', [call('submit_plan', { title: '第 1 集成片', summary: `6 场，每场留一条最好的，共 ${res[2].duration} 秒。英文在上、中文在下，配乐分两段。`, notes: n })]];
    }
  }
}
// 音高：数 WAV 里过零的次数
function pitch(raw) { const i = raw.indexOf('data') + 8, rate = raw.readUInt32LE(24), b = raw.subarray(0, i + raw.readUInt32LE(i - 4)); let n = 0, on = 0, prev = 0, peak = 0; for (let k = i; k + 1 < b.length; k += 2) peak = Math.max(peak, Math.abs(b.readInt16LE(k))); let first = -1, last = 0; for (let k = i, t = 0; k + 1 < b.length; k += 2, t++) { const v = b.readInt16LE(k); if (Math.abs(v) > peak / 3) { if (first < 0) first = t; last = t; } if (Math.abs(v) > peak / 5) { if (prev < 0 && v > 0) n++; prev = v; } } on = (last - first) / rate; return { hz: n / Math.max(on, .1), from: first / rate, to: last / rate, peak }; }
function tone(sec) { const rate = 44100, n = Math.round(sec * rate), b = Buffer.alloc(44 + n * 2); b.write('RIFF', 0); b.writeUInt32LE(36 + n * 2, 4); b.write('WAVEfmt ', 8); b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22); b.writeUInt32LE(rate, 24); b.writeUInt32LE(rate * 2, 28); b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34); b.write('data', 36); b.writeUInt32LE(n * 2, 40); for (let i = 0; i < n; i++) b.writeInt16LE(Math.round(9000 * Math.exp(-3 * i / rate) * Math.sin(2 * Math.PI * 2600 * i / rate)), 44 + i * 2); return b; }
const serve = (q, s) => { const bufs = []; q.on('data', (b) => bufs.push(b)); q.on('end', async () => {
  const body = Buffer.concat(bufs), J = (c, o) => { s.writeHead(c, { 'content-type': 'application/json' }); s.end(JSON.stringify(o)); }; const host = q.headers.host || '';
  if (host.includes('volces.com')) {
    if (q.method === 'GET') { const b = tone(1.5); s.writeHead(200, { 'content-type': 'audio/wav', 'content-length': b.length }); return s.end(b); }
    log({ sound: JSON.parse(body).content?.[0]?.text }); if (fs.existsSync(D + '/no-sound')) return J(400, { error: { code: 'bad' } });
    return J(200, { id: 'sound_' + Date.now(), status: 'succeeded', output_format: 'wav', usage: { duration_ms: 1500 }, content: { audios: [{ url: 'https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/out/a.wav' }] } });
  }
  if (!/^Bearer sk-demo/.test(q.headers.authorization || '')) return J(401, { error: { message: 'Invalid API key' } });
  if (q.url.endsWith('/models')) return J(200, { object: 'list', data: [{ id: 'demo-vision' }, { id: 'demo-asr' }] });
  if (q.url.endsWith('/audio/transcriptions')) {
    const at = body.indexOf('RIFF'); const p = pitch(body.subarray(at)); const t = takes.reduce((a, b) => Math.abs(b.freq - p.hz) < Math.abs(a.freq - p.hz) ? b : a); log({ heard: t.name, hz: Math.round(p.hz) });
    return J(200, p.peak < 300 ? { text: '', segments: [] } : { text: t.text, duration: 4, segments: [{ start: +p.from.toFixed(2), end: +p.to.toFixed(2), text: t.text }] });
  }
  const r = JSON.parse(body), msgs = r.messages || [], turn = msgs.filter((m) => m.role === 'assistant').length; if (!turn) job = { step: 'read' };
  const res = []; for (let i = msgs.length - 1; i >= 0 && msgs[i].role !== 'assistant'; i--) if (msgs[i].role === 'tool') res.unshift(JSON.parse(msgs[i].content));
  fs.writeFileSync(D + `/turn-${turn}.json`, body); let out; try { out = next(turn, res, (n) => r.tools.some((t) => t.function.name === n), body.toString()); } catch (e) { log({ turn, step: job.step, error: e.message, res: JSON.stringify(res).slice(0, 1500) }); out = ['假模型出错：' + e.message, []]; }
  log({ turn, step: job.step, bytes: body.length, images: (body.toString().match(/data:image/g) || []).length, failed: res.filter((x) => x.ok === false).map((x) => x.error) });
  s.writeHead(200, { 'content-type': 'text/event-stream' }); const w = (d, f = null) => s.write('data: ' + JSON.stringify({ id: 'x', model: r.model, choices: [{ index: 0, delta: d, finish_reason: f }] }) + '\n\n'); w({ content: out[0] }); await new Promise((k) => setTimeout(k, 300));
  out[1].forEach((c, index) => w({ tool_calls: [{ index, id: `c_${turn}_${index}`, type: 'function', function: c }] })); w({}, out[1].length ? 'tool_calls' : 'stop'); s.end('data: [DONE]\n\n');
}); };
const tls = { key: fs.readFileSync(D + '/srv.key'), cert: fs.readFileSync(D + '/srv.pem') }; https.createServer(tls, serve).listen(19101, '127.0.0.1'); https.createServer(tls, serve).listen(443, '127.0.0.1');
const px = http.createServer((q, s) => { s.writeHead(502); s.end(); }); px.on('connect', (q, c, h) => { if (!/\.test:/.test(q.url)) return c.end('HTTP/1.1 403 Forbidden\r\n\r\n'); const u = net.connect(19101, '127.0.0.1', () => { c.write('HTTP/1.1 200 OK\r\n\r\n'); if (h.length) u.write(h); u.pipe(c); c.pipe(u); }); u.on('error', () => c.destroy()); c.on('error', () => u.destroy()); }); px.listen(19100, '127.0.0.1', () => console.log('fake ready'));
