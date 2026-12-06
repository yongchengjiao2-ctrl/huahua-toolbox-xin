const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');
const { randomBytes } = require('node:crypto');
const { spawn } = require('node:child_process');

async function openBrowser(mode, address, shell) {
  if (mode === 'manual') return;
  if (mode === 'default') return shell.openExternal(address);
  const relative = mode === 'edge' ? ['Microsoft', 'Edge', 'Application', 'msedge.exe'] :
    ['Google', 'Chrome', 'Application', 'chrome.exe'];
  const executable = [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA]
    .filter(Boolean).map(root => path.join(root, ...relative)).find(file => fs.existsSync(file));
  if (!executable) throw Error('找不到所选浏览器，请改用系统默认浏览器或手动连接');
  await new Promise((resolve, reject) => {
    const child = spawn(executable, [address], { detached: true, stdio: 'ignore', windowsHide: true });
    child.once('error', reject);
    child.once('spawn', () => { child.unref(); resolve(); });
  });
}

// Runs in a normal tab using the existing AsrTools extension and browser profile.
async function controller() {
  const status = document.getElementById('status');
  const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
  let opened = false, stopped = false, last, keepTab = false;
  const post = (action, data = {}) => window.postMessage({ source: 'shot-review', action, ...data }, location.origin);
  const release = () => { if (opened) post('release', { keepTab }); opened = false; };
  addEventListener('pagehide', () => { stopped = true; release(); });
  function reply(action, data, match) {
    return new Promise(resolve => {
      const timer = setTimeout(() => { removeEventListener('message', receive); resolve(null); }, 2500);
      function receive(event) {
        if (event.source !== window || event.origin !== location.origin ||
            event.data?.source !== 'shot-extension' || !match(event.data)) return;
        clearTimeout(timer);
        removeEventListener('message', receive);
        resolve(event.data);
      }
      addEventListener('message', receive);
      post(action, data);
    });
  }
  async function report(value) {
    const result = await fetch('result', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(value), signal: AbortSignal.timeout(5000) });
    if (!result.ok) throw Error('影策下载批次已结束');
  }
  try {
    let connected = false, openedJob, probeUntil;
    while (!stopped) {
      const state = await fetch('state', { signal: AbortSignal.timeout(5000) });
      if (!state.ok) break;
      const { job, done } = await state.json();
      if (done) break;
      if (!connected) {
        connected = !!await reply('ping', {}, data => data.event === 'extension-ready' && data.download === 2);
        if (!connected) {
          status.textContent = '请在此浏览器配置启用「AsrTools TikTok 本机连接」，然后刷新此页。也可复制连接地址到已启用扩展的浏览器。';
          await wait(900);
          continue;
        }
      }
      if (!job || job.key === last) { await wait(550); continue; }
      if (job.key !== openedJob) {
        await report({ kind: 'connected', key: job.key });
        const result = await reply('open', { mode: 'download', drama: job.id, episode: job.number },
          data => data.event === 'error' || (data.event === 'target-opened' && data.mode === 'download' && data.episode === job.number));
        if (result?.event !== 'target-opened') {
          await report({ kind: 'queue', key: job.key });
          break;
        }
        opened = true;
        openedJob = job.key;
        probeUntil = Date.now() + 115000;
        status.textContent = '正在获取第 ' + job.number + ' 集。若 TikTok 需要登录，请在播放标签页登录并确认能播放本集。';
      }
      const request = crypto.randomUUID();
      const result = await reply('probe', { episode: job.number, item: job.itemId, author: job.author, request },
        data => data.event === 'media-probe' && data.request === request && data.episode === job.number);
      const media = result?.media;
      if (Array.isArray(media?.candidates) && media.candidates.length && Number.isFinite(media.duration) &&
          media.duration >= job.minimum && media.duration <= 7200) {
        await report({ kind: 'media', key: job.key, item: job.itemId, episode: job.number, duration: media.duration,
          candidates: media.candidates.slice(0, 6), agent: media.agent });
        last = job.key;
        status.textContent = '第 ' + job.number + ' 集正在下载或校验。此页会自动接收下一集。';
      } else if (Date.now() >= probeUntil) {
        keepTab = true;
        await report({ kind: 'unavailable', key: job.key });
        break;
      }
      await wait(650);
    }
  } finally {
    release();
    await report({ kind: 'released' }).catch(() => {});
    status.textContent = keepTab ? '请在 TikTok 标签页确认登录和播放，再返回影策重试。' : '连接已结束，可返回影策查看下载结果。';
  }
}

async function createBrowserBridge(mode, shell, signal) {
  const route = '/' + randomBytes(24).toString('base64url') + '/';
  const nonce = randomBytes(18).toString('base64');
  let origin, address, pending, done = false, opened = false, connected = false, acknowledge;
  const released = new Promise(resolve => { acknowledge = resolve; });
  const server = http.createServer(async (req, res) => {
    const headers = { 'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer', 'X-Content-Type-Options': 'nosniff' };
    if (!origin || req.headers.host !== new URL(origin).host) { res.writeHead(403, headers).end(); return; }
    if (req.method === 'GET' && req.url === route) {
      res.writeHead(200, { ...headers, 'Content-Type': 'text/html; charset=utf-8', 'Content-Security-Policy':
        "default-src 'none'; connect-src 'self'; script-src 'nonce-" + nonce + "'; style-src 'nonce-" + nonce + "'; frame-ancestors 'none'; base-uri 'none'" });
      res.end('<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>影策 · 浏览器取片</title>' +
        '<style nonce="' + nonce + '">body{font:16px/1.6 system-ui,sans-serif;max-width:38rem;margin:4rem auto;padding:0 1rem}h1{font-size:1.45rem}</style>' +
        '<main id="shot-review"><h1>影策连接浏览器</h1><p id="status" role="status">正在连接算句扩展…</p></main>' +
        '<script nonce="' + nonce + '">(' + controller.toString() + ')().catch(()=>{});</script>');
      return;
    }
    if (req.method === 'GET' && req.url === route + 'state') {
      res.writeHead(200, { ...headers, 'Content-Type': 'application/json' }).end(JSON.stringify({ job: pending?.job, done }));
      return;
    }
    if (req.method !== 'POST' || req.url !== route + 'result' || req.headers.origin !== origin ||
        !req.headers['content-type']?.startsWith('application/json')) { res.writeHead(403, headers).end(); return; }
    try {
      let size = 0;
      const buffers = [];
      for await (const chunk of req) {
        size += chunk.length;
        if (size > 96 * 1024) throw Error('浏览器响应过大');
        buffers.push(chunk);
      }
      const result = JSON.parse(Buffer.concat(buffers));
      const current = pending;
      if (result.kind === 'released') {
        if (done) acknowledge();
      } else if (!current || current.job.key !== result.key || done) {
        res.writeHead(409, headers).end(); return;
      } else if (result.kind === 'connected') {
        connected = true;
        current.onUpdate({ stage: '已连接浏览器 · 等待本集播放源', connected: true });
      } else if (result.kind === 'media') {
        const job = current.job;
        if (result.item !== job.itemId || result.episode !== job.number || !Array.isArray(result.candidates) ||
            !Number.isFinite(result.duration) || result.duration < job.minimum || result.duration > 7200) throw Error('浏览器返回的媒体不匹配');
        current.resolve(result);
      } else if (result.kind === 'queue') {
        current.reject(Error('浏览器里的算句播放队列未打开，请关闭其它算句下载任务后重试'));
      } else if (result.kind === 'unavailable') {
        current.reject(Error('浏览器未取得本集原片，请在原浏览器确认 TikTok 登录且本集可播放'));
      } else throw Error('浏览器响应状态无效');
      res.writeHead(204, headers).end();
    } catch { if (!res.destroyed) res.writeHead(400, headers).end(); }
  });
  const abort = () => pending?.reject(signal.reason);
  try {
    await new Promise((resolve, reject) => {
      server.once('error', reject);
      server.listen(0, '127.0.0.1', resolve);
    });
    signal.throwIfAborted();
    origin = 'http://127.0.0.1:' + server.address().port;
    address = origin + route;
    signal.addEventListener('abort', abort);
  } catch (error) { server.close(); throw error; }
  return {
    async getSource(job, onUpdate) {
      signal.throwIfAborted();
      const source = new Promise((resolve, reject) => {
        pending = { job: { ...job, key: randomBytes(12).toString('hex') }, resolve, reject, onUpdate };
      });
      source.catch(() => {});
      const timer = setTimeout(() => pending?.reject(Error(connected ?
        '等待本集播放超时，请确认浏览器连接页与 TikTok 标签页保持打开' :
        '等待浏览器连接超时，请在常用浏览器配置启用算句扩展后重试')), connected ? 130000 : 245000);
      try {
        onUpdate({ stage: connected ? '等待浏览器切换到本集' : '等待常用浏览器连接', address });
        if (!opened) {
          opened = true;
          try { await openBrowser(mode, address, shell); }
          catch { onUpdate({ stage: '请复制连接地址到已启用算句扩展的浏览器', address }); }
        }
        return await source;
      } finally { clearTimeout(timer); pending = undefined; }
    },
    async close() {
      done = true;
      signal.removeEventListener('abort', abort);
      let timer;
      try {
        if (connected) await Promise.race([released, new Promise(resolve => { timer = setTimeout(resolve, 2800); })]);
      } finally { clearTimeout(timer); server.close(); }
    },
  };
}

module.exports = { createBrowserBridge };

