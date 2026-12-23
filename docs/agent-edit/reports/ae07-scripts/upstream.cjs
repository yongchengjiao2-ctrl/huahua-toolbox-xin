// 本机识别走查的假上游：只有一个对话模型，没有语音识别，没有音效。假模型照真实的工具结果干活。
// 一次最多收 2 张图，超过就拒绝，用来看自动拼图。另开一个限速的文件服务当站长的下载地址（环境变量 SPEECH_FILES 是放文件的目录）。
const http = require('http'), https = require('https'), net = require('net'), fs = require('fs'), path = require('path'); const { spawnSync } = require('child_process'); const D = process.argv[2];
const log = (o) => fs.appendFileSync(D + '/calls.jsonl', JSON.stringify(o) + '\n'); let job = {}; const call = (name, args = {}) => ({ name, arguments: JSON.stringify(args) });
const ZH = [[/three years/i, '三年了，我终于又自由了。'], [/one good reason/i, '给我一个留下来的理由。']], EN = "If you leave now, don't ever come back.";
function next(res) {
  const J = job;
  switch (J.step) {
    case 'read': J.step = 'look'; return ['先看草稿、素材和剧本。', [call('get_project'), call('list_media'), call('read_script')]];
    case 'look': J.media = res[1].media.filter((m) => m.kind === 'video'); J.step = 'pick'; return ['看画面，听台词。', J.media.flatMap((m) => [call('look_at_media', { mediaId: m.id, frames: 3 }), call('get_transcript', { mediaId: m.id, words: true })])];
    case 'pick': {
      const said = J.media.map((m, i) => ({ ...m, heard: res[i * 2 + 1] })); J.deaf = said.some((m) => m.heard.ok === false); J.why = J.deaf && said.find((m) => m.heard.ok === false).heard.error; J.notes = []; const use = [];
      for (const s of [1, 2, 3]) {
        const list = said.filter((m) => m.name.includes(`第${s}场`)), bad = list.filter((m) => m.heard.lines?.some((l) => l.issue)), good = list.filter((m) => !bad.includes(m)); const m = good[good.length - 1]; use.push(m);
        J.notes.push({ title: `第 ${s} 场`, text: `用 ${m.id}。${bad.map((b) => `弃掉 ${b.id}：${b.heard.lines.map((l) => l.issue).filter(Boolean).join('；')}`).join('。')}` });
      }
      if (J.deaf) J.notes.push({ title: '请核对', text: '没有听台词：' + J.why }); J.step = 'detach';
      return ['每场挑好了，按剧本搭起来。', use.map((m) => { const l = m.heard.lines?.[0]; return call('add_clip', l ? { mediaId: m.id, sourceStart: Math.max(0, +(l.start - 0.3).toFixed(2)), duration: +(m.heard.lines.at(-1).end - l.start + 0.7).toFixed(2) } : { mediaId: m.id }); })];
    }
    case 'detach': J.clips = res.map((r) => r.clips[0].id); J.step = 'lines'; return ['画面定了，把原声分出来。', [call('detach_audio', { clipIds: J.clips })]];
    case 'lines': J.step = J.deaf ? 'submit' : 'subs'; return J.deaf ? next(res) : ['算剪好以后每句话的时间。', [call('get_transcript', { clipIds: J.clips })]];
    case 'subs': J.step = 'frame'; return ['写中英字幕。', [call('set_bilingual_captions', { cues: res[0].lines.map((l) => (/[\u4e00-\u9fff]/.test(l.text) ? { start: l.start, end: l.end, en: EN, zh: l.text } : { start: l.start, end: l.end, en: l.text, zh: ZH.find(([r]) => r.test(l.text))?.[1] || '（译文待核对）' })) })]];
    case 'frame': J.step = 'submit'; return ['抽看成片画面。', [call('get_frame', { at: 1 })]];
    default: return ['排好了，请你确认。', [call('submit_plan', { title: '第 1 集成片', summary: '3 场，每场留说对的那条。', notes: J.notes })]];
  }
}
const colour = (b64) => { const r = spawnSync('ffmpeg', ['-loglevel', 'error', '-i', 'pipe:0', '-vf', 'scale=1:1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', 'pipe:1'], { input: Buffer.from(b64, 'base64') }).stdout; const [R, G, B] = r; return R > 180 && G > 150 ? '黄' : R > G && R > B ? '红' : G > B ? '绿' : '蓝'; };
const serve = (q, s) => { const bufs = []; q.on('data', (b) => bufs.push(b)); q.on('end', () => {
  const raw = Buffer.concat(bufs).toString(), J = (c, o) => { s.writeHead(c, { 'content-type': 'application/json' }); s.end(JSON.stringify(o)); }; if (!/^Bearer sk-demo/.test(q.headers.authorization || '')) return J(401, { error: { message: 'Invalid API key' } });
  if (!q.url.endsWith('/chat/completions')) { log({ unexpected: q.url }); return J(404, {}); }
  const r = JSON.parse(raw), kinds = new Set(r.messages.flatMap((m) => (Array.isArray(m.content) ? m.content.map((p) => p.type) : ['text']))), pics = raw.match(/data:[a-z]+\/[a-z0-9]+/g) || []; const say = (o) => J(200, { choices: [{ message: o, finish_reason: 'stop' }] });
  if (raw.includes('这张图是什么颜色')) { log({ probe: 'vision', model: r.model }); return say({ content: r.model.includes('blind') ? '看不到' : colour(raw.match(/base64,([^"]+)/)[1]) }); }
  if (raw.includes('report_length')) { log({ probe: 'tools' }); return say({ content: '', tool_calls: [{ id: '1', type: 'function', function: { name: 'report_length', arguments: '{"seconds":7}' } }] }); }
  const sse = (list) => { s.writeHead(200, { 'content-type': 'text/event-stream' }); for (const d of list) s.write('data: ' + JSON.stringify({ choices: [{ index: 0, delta: d[0], finish_reason: d[1] || null }] }) + '\n\n'); s.end('data: [DONE]\n\n'); };
  if (raw.includes('从 1 数到 10')) { log({ probe: 'stream' }); return sse([[{ content: '1 2 3' }], [{}, 'stop']]); }
  const turn = r.messages.filter((m) => m.role === 'assistant').length; log({ turn, step: job.step, images: pics.length, kinds: [...kinds], formats: [...new Set(pics)], bytes: raw.length });
  if (pics.length > 2) return J(400, { error: { message: 'At most 2 image(s) may be provided in one request.' } });
  if (!turn) job = { step: 'read' }; const res = []; for (let i = r.messages.length - 1; i >= 0 && r.messages[i].role !== 'assistant'; i--) if (r.messages[i].role === 'tool') res.unshift(JSON.parse(r.messages[i].content));
  fs.writeFileSync(D + `/turn-${turn}.json`, raw); let out; try { out = next(res); } catch (e) { log({ error: e.stack, res: JSON.stringify(res).slice(0, 2500) }); out = ['假模型出错：' + e.message, []]; }
  sse([[{ content: out[0] }], ...out[1].map((c, index) => [{ tool_calls: [{ index, id: `c${turn}_${index}`, type: 'function', function: c }] }]), [{}, out[1].length ? 'tool_calls' : 'stop']]);
}); };
https.createServer({ key: fs.readFileSync(D + '/srv.key'), cert: fs.readFileSync(D + '/srv.pem') }, serve).listen(19101, '127.0.0.1');
const px = http.createServer((q, s) => { s.writeHead(502); s.end(); }); px.on('connect', (q, c, h) => { if (!/\.test:/.test(q.url)) { log({ blocked: q.url }); return c.end('HTTP/1.1 403 Forbidden\r\n\r\n'); } const u = net.connect(19101, '127.0.0.1', () => { c.write('HTTP/1.1 200 OK\r\n\r\n'); if (h.length) u.write(h); u.pipe(c); c.pipe(u); }); u.on('error', () => c.destroy()); c.on('error', () => u.destroy()); }); px.listen(19100, '127.0.0.1', () => console.log('fake ready'));
// 站长的下载地址：支持断点，每秒约 40 MB
http.createServer((q, s) => { const f = path.join(process.env.SPEECH_FILES || D, path.basename(q.url)); if (!fs.existsSync(f)) { s.writeHead(404); return s.end(); } const size = fs.statSync(f).size, from = +(q.headers.range?.match(/bytes=(\d+)-/)?.[1] || 0); log({ file: path.basename(f), from });
  s.writeHead(from ? 206 : 200, { 'content-length': size - from, ...(from ? { 'content-range': `bytes ${from}-${size - 1}/${size}` } : {}) }); const r = fs.createReadStream(f, { start: from, highWaterMark: 1 << 20 }); r.on('data', (b) => { s.write(b); r.pause(); setTimeout(() => r.resume(), 25); }); r.on('end', () => s.end()); s.on('close', () => r.destroy()); }).listen(19102, '127.0.0.1');
