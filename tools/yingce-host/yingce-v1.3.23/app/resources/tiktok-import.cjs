const fs = require('node:fs');
const fsp = fs.promises;
const https = require('node:https');
const tls = require('node:tls');
const path = require('node:path');
const { randomUUID } = require('node:crypto');
const { execFile } = require('node:child_process');
const { promisify } = require('node:util');
const { pipeline } = require('node:stream/promises');
const { Readable, Transform } = require('node:stream');
const { createBrowserBridge } = require('./tiktok-chrome-bridge.cjs');

const exec = promisify(execFile);
const site = 'https://www.tiktok.com';
const maxBytes = 400 * 1024 * 1024;
const episodePath = (id, number) => `/shortdrama/episode/${id}/${number}`;
const episodeFilename = number => '第' + String(number).padStart(3, '0') + '集.mp4';
const browserChoices = new Set(['default', 'chrome', 'edge', 'manual']);

let systemCertificates;
function nativeMediaRequest(url, { headers, signal }) {
  if (tls.getCACertificates && !systemCertificates) {
    systemCertificates = [...new Set([...tls.getCACertificates('default'), ...tls.getCACertificates('system')])];
  }
  return new Promise((resolve, reject) => {
    const request = https.get(url, { headers, signal, ca: systemCertificates }, response => {
      resolve({ status: response.statusCode, headers: new Headers(response.headers), body: Readable.toWeb(response) });
    });
    request.once('error', reject);
  });
}

function chromiumMediaRequest(net, session, url, { headers, signal }) {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const request = net.request({ url, session, redirect: 'manual', useSessionCookies: false });
    const abort = () => { request.abort(); reject(signal.reason); };
    signal.addEventListener('abort', abort, { once: true });
    request.once('close', () => signal.removeEventListener('abort', abort));
    request.once('error', reject);
    request.once('redirect', (status, _method, next) => {
      resolve({ status, headers: new Headers({ Location: next }), body: new ReadableStream({ start: stream => stream.close() }) });
      request.abort();
    });
    request.once('response', response => {
      resolve({ status: response.statusCode, headers: new Headers(response.headers), body: Readable.toWeb(response) });
    });
    for (const [name, value] of Object.entries(headers)) request.setHeader(name, value);
    request.end();
  });
}

function parseLink(value) {
  let url;
  try { url = new URL(String(value).trim()); }
  catch { throw Error('请输入 TikTok 短剧的 HTTPS 分集链接'); }
  const match = /^\/shortdrama\/episode\/(\d{10,24})\/([1-9]\d{0,3})\/?$/.exec(url.pathname);
  if (!match || !['www.tiktok.com', 'tiktok.com'].includes(url.hostname) ||
      url.protocol !== 'https:' || url.username || url.password || url.port) {
    throw Error('请输入 TikTok 短剧的 HTTPS 分集链接');
  }
  return { id: match[1], start: Number(match[2]) };
}

function mediaUrl(value) {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' && !url.username && !url.password && !url.port &&
      /(?:^|\.)(?:tiktok(?:cdn(?:-[a-z0-9]+)?|v)?\.com|byteoversea\.com|ibytedtos\.com|bytefcdn-oversea\.com|muscdn\.com)$/i.test(url.hostname);
  } catch { return false; }
}

async function readCatalog(link, request) {
  const { id, start } = parseLink(link);
  let title = '', total = 0, cursor = 0;
  const episodes = new Map();
  for (let page = 0; page < 50; page++) {
    const endpoint = new URL('/api/drama/episode/item_list/', site);
    endpoint.search = new URLSearchParams({ dramaID: id, cursor, count: 20, aid: 1988, language: 'en', region: '', storeRegion: '' });
    const response = await request(endpoint.href, {
      redirect: 'error', signal: AbortSignal.timeout(20000),
      headers: { Referer: site + episodePath(id, start), Accept: 'application/json' },
    });
    if (!response.ok) throw Error(`TikTok 分集目录返回 HTTP ${response.status}`);
    const data = await response.json().catch(() => null);
    if (!data || (data.statusCode || data.status_code) || !Array.isArray(data.itemList)) {
      throw Error('TikTok 暂未返回分集目录，请确认网络和该剧可访问');
    }
    total = Math.max(total, Number(data.totalEpisodeCount) || 0);
    for (const item of data.itemList) {
      const drama = item.dramaInfo;
      const number = Number(drama?.DramaVideoData?.EpisodeNumber);
      const duration = Number(item.video?.duration);
      if (String(drama?.dramaID) !== id || !Number.isInteger(number) || number < 1 || number > 9999 ||
          !/^\d{10,24}$/.test(String(item.id)) || !Number.isFinite(duration) || duration <= 0 || duration > 7200) continue;
      if (episodes.has(number) && episodes.get(number).itemId !== String(item.id)) {
        throw Error(`TikTok 返回了互相冲突的第 ${number} 集信息`);
      }
      title ||= String(drama.dramaName || '').slice(0, 160);
      total = Math.max(total, Number(drama.numVideos) || 0, number);
      const author = String(item.author?.uniqueId || '');
      episodes.set(number, { number, itemId: String(item.id), duration, author: /^[\w.]{1,40}$/.test(author) ? author : '' });
    }
    if (!data.hasMore) {
      if (!episodes.has(start)) throw Error(`目录中找不到第 ${start} 集`);
      return { id, start, title: title || `TikTok 短剧 ${id}`, total, episodes };
    }
    if (!(Number(data.cursor) > cursor)) break;
    cursor = Number(data.cursor);
  }
  throw Error('TikTok 分集目录未完整返回，请重试');
}

async function downloadTrack(request, address, target, referer, jobSignal, agent, onBytes) {
  let bytes = 0, total = null;
  const timeout = AbortSignal.timeout(140000);
  const signal = jobSignal ? AbortSignal.any([timeout, jobSignal]) : timeout;
  do {
      let url = address, response;
      for (let redirect = 0; redirect < 5; redirect++) {
        if (!mediaUrl(url)) throw Error('播放器返回了不受支持的媒体域名');
        response = await request(url, {
          signal, redirect: 'manual', credentials: 'omit',
          headers: { Referer: referer, 'Accept-Encoding': 'identity', Range: `bytes=${bytes}-`, ...(agent ? { 'User-Agent': agent } : {}) },
        });
        if (![301, 302, 303, 307, 308].includes(response.status)) break;
        const next = response.headers.get('location');
        await response.body?.cancel();
        if (!next) throw Error('媒体重定向缺少目标');
        url = new URL(next, url).href;
        response = null;
      }
      if (!response?.body) throw Error('播放器未返回媒体内容');
      let end;
      if (response.status === 206) {
        const span = /^bytes (\d+)-(\d+)\/(\d+)$/.exec(response.headers.get('content-range') || '');
        if (!span || Number(span[1]) !== bytes || (total !== null && Number(span[3]) !== total)) {
          await response.body.cancel();
          throw Error('媒体分段不完整');
        }
        total = Number(span[3]);
        end = Number(span[2]) + 1;
      } else if (response.status === 200 && bytes === 0) {
        total = Number(response.headers.get('content-length')) || null;
        end = total;
      } else {
        await response.body.cancel();
        throw Error(`媒体下载返回 HTTP ${response.status}`);
      }
      if (total !== null && (total > maxBytes || total <= bytes || end <= bytes || end > total)) {
        await response.body.cancel();
        throw Error('媒体大小或分段无效');
      }
      const start = bytes;
      onBytes?.(bytes, total);
      let lastReport = Date.now();
      const meter = new Transform({ transform(chunk, encoding, callback) {
        bytes += chunk.length;
        if (bytes > maxBytes || (end !== null && bytes > end)) return callback(Error('媒体大小超出限制'));
        if (Date.now() - lastReport >= 250) {
          lastReport = Date.now();
          onBytes?.(bytes, total);
        }
        callback(null, chunk);
      } });
      await pipeline(Readable.fromWeb(response.body), meter, fs.createWriteStream(target, { flags: start ? 'r+' : 'wx', start }), { signal });
      if (bytes === start || (end !== null && bytes !== end)) throw Error('媒体下载不完整');
      onBytes?.(bytes, total);
  } while (total !== null && bytes < total);
}

async function verifyVideo(runtime, file, expected, allowLonger = false) {
  const { stdout } = await exec(path.join(runtime, 'ffmpeg', 'ffprobe.exe'), [
    '-v', 'error', '-protocol_whitelist', 'file', '-f', 'mov', '-show_entries', 'stream=codec_type:format=duration,format_name', '-of', 'json', file,
  ], { timeout: 20000, windowsHide: true });
  const info = JSON.parse(stdout);
  const duration = Number(info.format?.duration);
  const difference = allowLonger ? expected - duration : Math.abs(expected - duration);
  if (!info.format?.format_name?.split(',').includes('mp4') ||
      !info.streams?.some(stream => stream.codec_type === 'audio') ||
      !info.streams.some(stream => stream.codec_type === 'video') ||
      !Number.isFinite(duration) || duration <= 0 || duration > 7200 ||
      (expected > 0 && difference > Math.max(3, expected * 0.12))) {
    throw Error('媒体缺少音轨、画面，或时长与所选分集不符');
  }
  await exec(path.join(runtime, 'ffmpeg', 'ffmpeg.exe'), [
    '-nostdin', '-v', 'error', '-xerror', '-protocol_whitelist', 'file', '-f', 'mov', '-i', file, '-map', '0:v:0', '-map', '0:a:0', '-f', 'null', '-',
  ], { timeout: 180000, windowsHide: true });
}

function createTikTokHandler({ runtime }, { dialog, session, net, shell } = require('electron')) {
  const folders = new Map(), catalogs = new Map();
  const respond = (res, value, status = 200) => {
    res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' });
    res.end(JSON.stringify(value));
  };
  let downloading = false, choosing = false;
  const browserSession = () => session.fromPartition('persist:yingce-tiktok');

  async function readEpisodeFile(directory, number) {
    const target = path.join(directory, episodeFilename(number));
    const stat = await fsp.lstat(target).catch(error => {
      if (error.code !== 'ENOENT') throw error;
    });
    if (stat && (!stat.isFile() || stat.isSymbolicLink())) throw Error('下载目录中的同名项目无法使用');
    return { target, stat };
  }

  async function getVideo(catalog, episode, directory, signal, getSource, onUpdate) {
    const { target, stat } = await readEpisodeFile(directory, episode.number);
    if (stat) {
      onUpdate({ stage: '检查已下载视频' });
      try { await verifyVideo(runtime, target, episode.duration, true); }
      catch { throw Error('已有同名视频未通过校验，请移开该文件后重试'); }
      return target;
    }

    const partition = browserSession();
    const referer = site + episodePath(catalog.id, episode.number);
    const minimum = Math.max(1, episode.duration - Math.max(3, episode.duration * 0.12));
    const source = await getSource({ id: catalog.id, number: episode.number, itemId: episode.itemId, author: episode.author, minimum }, onUpdate);
    const agent = typeof source.agent === 'string' && /^[ -~]{1,512}$/.test(source.agent) ? source.agent : undefined;
    let useNativeRequest = false;
    const request = async (url, options) => {
      if (!useNativeRequest) {
        try { return await partition.fetch(url, options); }
        catch (error) {
          if (!/ERR_BLOCKED_BY_CLIENT/.test(error.message)) throw error;
          useNativeRequest = true;
        }
      }
      const response = await nativeMediaRequest(url, options);
      if (!net || ![403, 404].includes(response.status)) return response;
      const status = response.status;
      await response.body.cancel();
      try { return await chromiumMediaRequest(net, partition, url, options); }
      catch { throw Error(`媒体下载返回 HTTP ${status}`); }
    };
    const failures = new Set();
    for (const pair of source.candidates.filter(pair => pair && typeof pair.video === 'string' &&
      pair.video.length <= 8192 && (!pair.audio || (typeof pair.audio === 'string' && pair.audio.length <= 8192))).slice(0, 6)) {
      signal.throwIfAborted();
      const scratch = await fsp.mkdtemp(path.join(directory, '.yingce-'));
      let stage = '下载画面';
      try {
        const video = path.join(scratch, 'video.bin');
        const audio = path.join(scratch, 'audio.bin');
        const completed = path.join(scratch, 'episode.mp4');
        const trackProgress = (bytes, total) => onUpdate({ stage, bytes, total });
        await downloadTrack(request, pair.video, video, referer, signal, agent, trackProgress);
        stage = '下载音轨';
        if (pair.audio) await downloadTrack(request, pair.audio, audio, referer, signal, agent, trackProgress);
        stage = '封装 MP4';
        onUpdate({ stage });
        await exec(path.join(runtime, 'ffmpeg', 'ffmpeg.exe'), [
          '-nostdin', '-v', 'error', '-y', '-protocol_whitelist', 'file', '-f', 'mov', '-i', video,
          ...(pair.audio ? ['-protocol_whitelist', 'file', '-f', 'mov', '-i', audio] : []),
          '-map', '0:v:0', '-map', pair.audio ? '1:a:0' : '0:a:0', '-c', 'copy', '-movflags', '+faststart', completed,
        ], { timeout: 60000, windowsHide: true });
        stage = '校验时长与音画';
        onUpdate({ stage });
        await verifyVideo(runtime, completed, source.duration);
        stage = '写入下载目录';
        onUpdate({ stage });
        signal.throwIfAborted();
        try { await fsp.link(completed, target); }
        catch (error) {
          if (!['ENOSYS', 'EPERM', 'ENOTSUP', 'EXDEV'].includes(error.code)) throw error;
          await fsp.copyFile(completed, target, fs.constants.COPYFILE_EXCL);
        }
        return target;
      } catch (error) {
        signal.throwIfAborted();
        if (error.code === 'EEXIST') throw Error('同名文件已存在，请检查后重试');
        const safeReason = error.message.match(/^媒体下载返回 HTTP \d{3}$|^媒体分段不完整$|^播放器返回了不受支持的媒体域名$|\bERR_[A-Z_]+\b/)?.[0]
          || (/^[A-Z][A-Z0-9_]+$/.test(error.code || '') ? error.code : '')
          || (/matches no streams/i.test(error.stderr || '') ? '缺少所需的音轨或画面' : '')
          || (/moov atom not found|Invalid data found/i.test(error.stderr || '') ? '数据无法解码为 MP4' : '失败');
        failures.add(`${stage} · ${safeReason}`);
      } finally {
        for (const file of ['video.bin', 'audio.bin', 'episode.mp4']) await fsp.unlink(path.join(scratch, file)).catch(() => {});
        await fsp.rmdir(scratch).catch(() => {});
      }
    }
    throw Error(`已取得本集播放源，但${[...failures].slice(0, 3).join('、') || '媒体地址不受支持'}`);

  }

  const safeError = error => /https?:|\b(?:fetch failed|net::)/i.test(error.message) ?
    'TikTok 连接失败，请检查网络和页面访问状态' : error.message;

  return async function handle(req, res, url) {
    if (req.method !== 'POST') return respond(res, { error: '仅支持 POST 请求' }, 405);
    try {
      const chunks = [];
      let length = 0;
      for await (const chunk of req) {
        length += chunk.length;
        if (length > 8192) return respond(res, { error: '请求内容过长' }, 413);
        chunks.push(chunk);
      }
      const body = JSON.parse(Buffer.concat(chunks).toString('utf8') || '{}');
      if (url.pathname.endsWith('/folder')) {
        if (choosing) throw Error('请选择或关闭已打开的目录窗口');
        choosing = true;
        try {
          const result = await dialog.showOpenDialog({ title: '选择短剧视频下载目录', properties: ['openDirectory', 'createDirectory'] });
          if (result.canceled) return respond(res, { canceled: true });
          const directory = await fsp.realpath(result.filePaths[0]);
          const token = randomUUID();
          folders.set(token, directory);
          return respond(res, { token, directory });
        } finally { choosing = false; }
      }
      if (url.pathname.endsWith('/catalog')) {
        const partition = browserSession();
        const catalog = await readCatalog(body.link, partition.fetch.bind(partition));
        const token = randomUUID();
        catalogs.set(token, catalog);
        return respond(res, { token, title: catalog.title, total: catalog.total, start: catalog.start, episodes: [...catalog.episodes.keys()] });
      }
      const operation = url.pathname.split('/').at(-1);
      const root = folders.get(body.folder), catalog = catalogs.get(body.catalog);
      const numbers = operation === 'batch' ? body.episodes : [body.episode];
      if (!root || !catalog || !Array.isArray(numbers) || !numbers.length || numbers.length > catalog.episodes.size ||
          new Set(numbers).size !== numbers.length || numbers.some(number => !catalog.episodes.has(number))) {
        throw Error('请重新选择下载目录和有效的剧集');
      }
      const directory = path.join(root, 'TikTok-' + catalog.id);
      if (operation !== 'file') await fsp.mkdir(directory).catch(error => { if (error.code !== 'EEXIST') throw error; });
      const real = await fsp.realpath(directory);
      if (real.toLowerCase() !== directory.toLowerCase() || !(await fsp.stat(real)).isDirectory()) {
        throw Error('视频子目录指向了其他位置，请重新选择下载目录');
      }
      const sendVideo = async filename => {
        const stat = await fsp.stat(filename);
        res.writeHead(200, { 'Content-Type': 'video/mp4', 'Content-Length': stat.size, 'Cache-Control': 'no-store' });
        await pipeline(fs.createReadStream(filename), res);
      };
      if (operation === 'file') {
        const { target, stat } = await readEpisodeFile(directory, numbers[0]);
        if (!stat) throw Error('下载目录里找不到本集视频，请重新下载');
        await sendVideo(target);
        return;
      }
      if (downloading) throw Error('已有 TikTok 下载批次，请等待它结束或停止后重试');
      downloading = true;
      const abort = new AbortController();
      if (res.destroyed) abort.abort();
      res.on('close', () => abort.abort());
      const streaming = operation === 'batch';
      const update = value => { if (!res.destroyed && !res.writableEnded) res.write(JSON.stringify(value) + '\n'); };
      let bridge, browserFailed = false;
      const mode = browserChoices.has(body.browserMode) ? body.browserMode :
        body.browserMode === 'chrome-extension' ? 'chrome' : 'default';
      const getSource = async (job, onUpdate) => {
        try {
          bridge ??= await createBrowserBridge(mode, shell, abort.signal);
          return await bridge.getSource(job, onUpdate);
        } catch (error) { browserFailed = true; throw error; }
      };
      try {
        if (streaming) {
          res.writeHead(200, { 'Content-Type': 'application/x-ndjson; charset=utf-8', 'Cache-Control': 'no-store' });
          res.flushHeaders();
        }
        for (const number of numbers) {
          if (abort.signal.aborted) break;
          try {
            const filename = await getVideo(catalog, catalog.episodes.get(number), directory, abort.signal, getSource,
              value => { if (streaming) update({ kind: 'progress', episode: number, ...value }); });
            if (!streaming) { await sendVideo(filename); return; }
            update({ kind: 'saved', episode: number });
          } catch (error) {
            if (!streaming) throw error;
            if (abort.signal.aborted) break;
            update({ kind: 'error', episode: number, error: safeError(error) });
            if (browserFailed) break;
          }
        }
      } finally {
        try { await bridge?.close(); }
        finally { downloading = false; }
      }
      if (!res.destroyed) {
        update({ kind: 'done' });
        res.end();
      }
    } catch (error) {
      if (!res.headersSent && !res.destroyed) {
        respond(res, { error: safeError(error) }, 422);
      } else if (!res.destroyed) res.destroy();
    }
  };
}

module.exports = { createTikTokHandler, parseLink, readCatalog, verifyVideo, downloadTrack };
