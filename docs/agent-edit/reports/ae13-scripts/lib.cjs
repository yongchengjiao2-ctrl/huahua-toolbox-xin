// 起引擎、开浏览器、准备草稿。素材用 ae09-scripts/media.sh 生成（散/甲乙丙.mp4、音乐.wav）
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), path = require('path'), { spawn } = require('child_process');
const US = 1e6, sleep = (ms) => new Promise((r) => setTimeout(r, ms));
exports.sleep = sleep; exports.US = US;
exports.engine = async (bin, ui, data) => {
  fs.rmSync(data + '/engine.json', { force: true });
  const p = spawn(bin, ['--data', data, '--ui', ui, '--addr', '127.0.0.1:0']);
  const url = await new Promise((ok, no) => { p.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }); p.on('exit', no); });
  const token = fs.readFileSync(data + '/mcp-token', 'utf8').trim(), H = { 'X-Cut-Token': token, 'Content-Type': 'application/json' };
  const api = async (m, u, body) => { const r = await fetch(url + '/api/cut' + u, { method: m, headers: H, body: body && JSON.stringify(body) }), j = await r.json(); if (!r.ok) throw Error(u + ' ' + JSON.stringify(j).slice(0, 200)); return j; };
  let n = 0; const mcp = async (name, args) => { const r = await fetch(url + '/mcp', { method: 'POST', headers: { ...H, 'X-Client-Name': 'Codex' }, body: JSON.stringify({ jsonrpc: '2.0', id: ++n, method: 'tools/call', params: { name, arguments: args } }) }), j = await r.json(); if (j.error || j.result?.isError) throw Error(name + JSON.stringify(j).slice(0, 300)); return JSON.parse(j.result.content.at(-1).text); };
  return { url, token, api, mcp, stop: () => new Promise((ok) => { p.once('exit', ok); p.kill('SIGTERM'); }) };
};
/** 一份草稿：甲乙丙各 4 秒接在主轨上，一条音乐，一条字幕 */
exports.draft = async (e, name, media, ratio = '16:9', custom) => {
  const made = await e.api('POST', '/projects', { name, ratio, ...custom }), id = (made.project || made).id;
  if (!media) return id;
  await e.api('POST', `/projects/${id}/media`, { paths: ['甲.mp4', '乙.mp4', '丙.mp4', '音乐.wav'].map((n) => path.join(media, '散', n)) });
  const { project } = await e.api('GET', '/projects/' + id), mid = (n) => project.media.find((m) => m.name.startsWith(n)).id;
  await e.api('POST', `/projects/${id}/ops`, { label: '准备', ops: [...['甲', '乙', '丙'].map((n, i) => ({ type: 'add_clip', args: { mediaId: mid(n), startUs: i * 4 * US } })), { type: 'add_clip', args: { mediaId: mid('音乐'), startUs: 0 } }, { type: 'add_text', args: { text: '走查字幕', startUs: US, durationUs: 2 * US } }] });
  return id;
};
exports.browser = () => chromium.launch();
exports.page = async (b, e, vp, errs, init) => {
  const ctx = await b.newContext({ viewport: vp }), c = await ctx.newPage(); c.setDefaultTimeout(5000); c.on('pageerror', (x) => errs.push(x.message));
  await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1')); if (init) await c.addInitScript(init);
  await c.goto(`${e.url}/?token=${e.token}`); await c.locator('.topbar').waitFor(); await sleep(500); return c;
};
exports.tmp = (n) => fs.mkdtempSync(path.join(os.tmpdir(), n));
exports.fs = fs;
