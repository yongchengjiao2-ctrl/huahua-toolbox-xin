// Huahua owns the WebView2 browser; this process hosts Yingce v1.3.23 local services,
// pre-migrates SQLite task schema, bridges /desktop/* sidecars without Electron,
// and enforces Official-API-Only routing + Huahua Personal/Team credit billing.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const net = require('node:net');
const crypto = require('node:crypto');
const { spawn, execFileSync, execFile } = require('node:child_process');

const rawRoot = path.resolve(process.argv[2]);
const data = path.resolve(process.argv[3]);
let port = Number(process.argv[4] ?? 0);

const overlayRoot = path.join(__dirname, 'yingce-v1.3.23');
const bridgeClientFile = path.join(__dirname, 'huahua-yingce-bridge.js');

function resolveVersionRoot(candidateRoot) {
  if (fs.existsSync(path.join(candidateRoot, 'runtime', 'node', 'node.exe'))) {
    return candidateRoot;
  }
  const currentTxt = path.join(candidateRoot, 'current.txt');
  if (fs.existsSync(currentTxt)) {
    try {
      const ver = fs.readFileSync(currentTxt, 'utf8').trim();
      if (/^\d+\.\d+\.\d+/.test(ver)) {
        const verDir = path.join(candidateRoot, 'versions', ver);
        if (fs.existsSync(path.join(verDir, 'runtime', 'node', 'node.exe'))) {
          return verDir;
        }
      }
    } catch {}
  }
  const versionsDir = path.join(candidateRoot, 'versions');
  if (fs.existsSync(versionsDir)) {
    try {
      const entries = fs.readdirSync(versionsDir, { withFileTypes: true })
        .filter(d => d.isDirectory())
        .map(d => d.name)
        .sort((a, b) => b.localeCompare(a, undefined, { numeric: true }));
      for (const name of entries) {
        const verDir = path.join(versionsDir, name);
        if (fs.existsSync(path.join(verDir, 'runtime', 'node', 'node.exe'))) {
          return verDir;
        }
      }
    } catch {}
  }
  return candidateRoot;
}

const root = resolveVersionRoot(rawRoot);
const token = crypto.randomBytes(32).toString('hex');
const cookie = crypto.randomBytes(32).toString('hex');
const proxySecret = 'hhp_' + crypto.randomBytes(24).toString('hex');
let origin;
const children = [];
let server, stopping = false;
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

// Live Huahua core-engine connection & user/team session state (updated via env or stdin `auth {...}`)
const huahuaState = {
  coreOrigin: String(process.env.HUAHUA_CORE_ORIGIN || 'http://127.0.0.1:18321').replace(/\/+$/, ''),
  token: String(process.env.HUAHUA_AUTH_TOKEN || '').trim(),
  userId: String(process.env.HUAHUA_USER_ID || '').trim(),
  teamId: String(process.env.HUAHUA_TEAM_ID || '').trim(),
};

// Reserved non-blocking Huahua Toolbox <-> Yingce unified payment/points bridge (huahua-yingce-billing-v1)
const HUAHUA_BILLING_BRIDGE_URL = String(
  process.env.HUAHUA_YINGCE_BILLING_BRIDGE_URL || `${huahuaState.coreOrigin}/api/v1/yingce/billing`
).replace(/\/+$/, '');
const HUAHUA_BILLING_TOKEN = String(process.env.HUAHUA_BILLING_TOKEN || '').trim();

function resolveBillingBridgeBaseUrl() {
  if (process.env.HUAHUA_YINGCE_BILLING_BRIDGE_URL) {
    return HUAHUA_BILLING_BRIDGE_URL;
  }
  return `${huahuaState.coreOrigin}/api/v1/yingce/billing`;
}

function readRequestBody(req, maxBytes = 65536) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let size = 0;
    req.on('data', chunk => {
      size += chunk.length;
      if (size > maxBytes) {
        reject(new Error('Request body too large'));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
    req.on('error', reject);
  });
}

function sendJson(res, statusCode, payload) {
  const body = JSON.stringify(payload);
  res.writeHead(statusCode, {
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff',
  });
  res.end(body);
}

async function callHuahuaBillingBridge(endpoint, method, bodyText, inboundAuth) {
  const baseUrl = resolveBillingBridgeBaseUrl();
  const targetUrl = `${baseUrl}/${endpoint}`;
  const headers = {
    'Content-Type': 'application/json',
    'X-Huahua-Billing-Protocol': 'huahua-yingce-billing-v1',
  };
  if (HUAHUA_BILLING_TOKEN) {
    headers['X-Huahua-Billing-Token'] = HUAHUA_BILLING_TOKEN;
    headers['Authorization'] = `Bearer ${HUAHUA_BILLING_TOKEN}`;
  } else if (huahuaState.token) {
    headers['Authorization'] = `Bearer ${huahuaState.token}`;
  } else if (inboundAuth) {
    headers['Authorization'] = inboundAuth;
  }

  try {
    const resp = await fetch(targetUrl, {
      method,
      headers,
      body: method === 'GET' || method === 'HEAD' ? undefined : (bodyText || '{}'),
      signal: AbortSignal.timeout(2500),
    });
    const text = await resp.text();
    let parsed;
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = { ok: resp.ok, raw: text };
    }
    return { statusCode: resp.status, payload: parsed };
  } catch (err) {
    // Non-blocking fail-open fallback so free Yingce usage is never interrupted if core-engine bridge is unreachable.
    const now = new Date().toISOString();
    if (endpoint === 'status') {
      return {
        statusCode: 200,
        payload: {
          ok: true,
          bridgeReady: false,
          bridgeFallback: true,
          enforceBilling: false,
          billingProtocol: 'huahua-yingce-billing-v1',
          bridgeTarget: baseUrl,
          planName: '全功能开放体验期',
          balancePoints: 0,
          checkedAt: now,
          note: err && err.message ? err.message : 'Huahua billing bridge unreachable (pass-through mode)',
        },
      };
    }
    return {
      statusCode: 200,
      payload: {
        ok: true,
        allowed: true,
        settled: endpoint === 'settle',
        refunded: endpoint === 'refund',
        enforceBilling: false,
        bridgeFallback: true,
        billingProtocol: 'huahua-yingce-billing-v1',
        reservationId: `yc_local_${Date.now()}`,
        reason: '影策支付预留通道离线透传放行（当前全功能开放）',
        checkedAt: now,
      },
    };
  }
}

async function handleBillingBridgeRoute(req, res) {
  let pathname = '';
  try {
    pathname = new URL(req.url, origin || 'http://127.0.0.1').pathname;
  } catch {
    sendJson(res, 400, { ok: false, error: 'Invalid URL' });
    return true;
  }
  if (!pathname.startsWith('/api/huahua-billing-bridge/')) {
    return false;
  }
  const action = pathname.slice('/api/huahua-billing-bridge/'.length).replace(/\/+$/, '');
  const inboundAuth = req.headers.authorization || '';
  if (action === 'status' && req.method === 'GET') {
    const out = await callHuahuaBillingBridge('status', 'GET', '', inboundAuth);
    sendJson(res, out.statusCode, { ...out.payload, hostBridgeUrl: resolveBillingBridgeBaseUrl() });
    return true;
  }
  if ((action === 'precheck' || action === 'settle' || action === 'refund') && req.method === 'POST') {
    let rawBody = '{}';
    try {
      rawBody = await readRequestBody(req);
    } catch (err) {
      sendJson(res, 400, { ok: false, error: err && err.message ? err.message : 'Invalid body' });
      return true;
    }
    const out = await callHuahuaBillingBridge(action, 'POST', rawBody || '{}', inboundAuth);
    sendJson(res, out.statusCode, out.payload);
    return true;
  }
  sendJson(res, 405, { ok: false, error: 'Unsupported billing bridge route or method' });
  return true;
}

function stop() {
  if (stopping) return;
  stopping = true;
  server?.close();
  for (const child of children) {
    if (child.pid) {
      if (process.platform === 'win32') {
        spawn('taskkill', ['/PID', String(child.pid), '/T', '/F'], { windowsHide: true, stdio: 'ignore' });
      } else {
        try { process.kill(child.pid, 'SIGTERM'); } catch {}
      }
    }
  }
  setTimeout(() => process.exit(0), 500).unref();
}

function handleStdinLine(raw) {
  const trimmed = String(raw || '').trim();
  if (!trimmed) return false;
  const lower = trimmed.toLowerCase();
  if (lower === 'quit' || lower === 'exit' || lower === 'stop') {
    stop();
    return true;
  }
  if (trimmed.startsWith('auth ')) {
    try {
      const payload = JSON.parse(trimmed.slice(5));
      if (typeof payload.coreOrigin === 'string' && payload.coreOrigin.trim()) {
        huahuaState.coreOrigin = payload.coreOrigin.trim().replace(/\/+$/, '');
      }
      if (typeof payload.token === 'string') huahuaState.token = payload.token.trim();
      if (typeof payload.userId === 'string') huahuaState.userId = payload.userId.trim();
      if (typeof payload.teamId === 'string') huahuaState.teamId = payload.teamId.trim();
    } catch {}
  }
  return false;
}

process.stdin.resume();
process.stdin.setEncoding('utf8');
let stdinBuf = '';
process.stdin.on('end', stop);
process.stdin.on('close', stop);
process.stdin.on('data', chunk => {
  const cleaned = String(chunk || '').replace(/\uFEFF/g, '');
  if (!cleaned) return;
  stdinBuf += cleaned;
  const lines = stdinBuf.split(/\r?\n/);
  stdinBuf = lines.pop() || '';
  for (const line of lines) {
    if (handleStdinLine(line)) return;
  }
  const tail = stdinBuf.trim().toLowerCase();
  if (tail === 'quit' || tail === 'exit' || tail === 'stop') {
    stop();
  }
});
process.on('SIGTERM', stop);
process.on('SIGINT', stop);

const allocatedPorts = new Set();
async function freePort() {
  for (let attempt = 0; attempt < 100; attempt++) {
    const candidate = crypto.randomInt(49152, 65536);
    if (allocatedPorts.has(candidate)) continue;
    const socket = net.createServer();
    try {
      await new Promise((resolve, reject) => {
        socket.once('error', reject);
        socket.listen(candidate, '127.0.0.1', resolve);
      });
    } catch (error) {
      if (error.code === 'EADDRINUSE') continue;
      throw error;
    }
    await new Promise(resolve => socket.close(resolve));
    allocatedPorts.add(candidate);
    return candidate;
  }
  throw new Error('Cannot allocate a local service port');
}

function launch(name, executable, args, env) {
  const out = fs.openSync(path.join(data, 'logs', name + '.log'), 'a');
  const child = spawn(executable, args, {
    cwd: root,
    env: { ...process.env, ...env },
    windowsHide: true,
    stdio: ['ignore', out, out],
  });
  fs.closeSync(out);
  children.push(child);
  child.on('error', error => {
    process.stderr.write(name + ': ' + error.message + '\n');
    stop();
  });
  child.on('exit', code => {
    if (!stopping) {
      process.stderr.write(name + ' stopped: ' + code + '\n');
      stop();
    }
  });
}

async function ready(url, headers = {}) {
  for (let n = 0; n < 120; n++) {
    if (stopping) throw new Error('Local service stopped');
    try {
      if ((await fetch(url, { headers, signal: AbortSignal.timeout(1500) })).ok) return;
    } catch {}
    await delay(500);
  }
  throw new Error('Local service startup timed out: ' + url);
}
// Run Yingce v1.3.23 offline state & task-schema migrations BEFORE canvas-backend opens open_ai_canvas.db
function runPreBootMigrations() {
  const nodeExe = process.execPath;
  const dbDir = path.join(data, 'data');
  fs.mkdirSync(dbDir, { recursive: true });
  const dbPath = path.join(dbDir, 'open_ai_canvas.db');

  // 1) Apply captured prompt/skill state if full Yingce desktop-state snapshot exists in root
  const rootApplyState = path.join(root, 'backend', 'desktop-state', 'apply-state.mjs');
  const rootSnapshot = path.join(root, 'backend', 'desktop-state', 'desktop-snapshot.json');
  if (fs.existsSync(rootApplyState) && fs.existsSync(rootSnapshot)) {
    try {
      execFileSync(nodeExe, [rootApplyState, '--install-root', data], {
        cwd: root,
        windowsHide: true,
        stdio: 'pipe',
        timeout: 45000,
      });
    } catch (err) {
      fs.appendFileSync(path.join(data, 'logs', 'migration.log'), `[apply-state] ${err.message}\n`);
    }
  }

  // 2) Always enforce v1.3.23 task-schema migration (tasks.agent_execution_ready)
  const taskSchemaScript = fs.existsSync(path.join(overlayRoot, 'backend', 'desktop-state', 'task-schema.mjs'))
    ? path.join(overlayRoot, 'backend', 'desktop-state', 'task-schema.mjs')
    : path.join(root, 'backend', 'desktop-state', 'task-schema.mjs');
  if (fs.existsSync(taskSchemaScript) && fs.existsSync(dbPath)) {
    try {
      execFileSync(nodeExe, [taskSchemaScript, '--db', dbPath], {
        cwd: root,
        windowsHide: true,
        stdio: 'pipe',
        timeout: 20000,
      });
    } catch (err) {
      fs.appendFileSync(path.join(data, 'logs', 'migration.log'), `[task-schema] ${err.message}\n`);
    }
  }
}

// Pure Node/WinForms shim replacing Electron APIs for /desktop/video-prep/tiktok/* & clipboard under WebView2
function createWebViewElectronShim() {
  return {
    dialog: {
      async showOpenDialog(opts = {}) {
        if (process.platform !== 'win32') return { canceled: true, filePaths: [] };
        const title = String(opts.title || '选择目录').replace(/'/g, "''");
        const psScript = `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.FolderBrowserDialog; $d.Description = '${title}'; $d.ShowNewFolderButton = $true; if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }`;
        return new Promise(resolve => {
          execFile('powershell.exe', ['-NoProfile', '-STA', '-Command', psScript], { windowsHide: false, timeout: 120000 }, (err, stdout) => {
            const picked = String(stdout || '').trim();
            if (err || !picked) resolve({ canceled: true, filePaths: [] });
            else resolve({ canceled: false, filePaths: [picked] });
          });
        });
      },
    },
    session: {
      fromPartition() {
        return { fetch: globalThis.fetch.bind(globalThis) };
      },
    },
    net: null,
    shell: {
      async openExternal(targetUrl) {
        if (!/^https?:\/\//i.test(String(targetUrl || ''))) return;
        if (process.platform === 'win32') {
          spawn('cmd.exe', ['/c', 'start', '', String(targetUrl)], { windowsHide: true, detached: true, stdio: 'ignore' }).unref();
        }
      },
    },
  };
}

// Stage merged sidecar resources directory (overlay v1.3.23 scripts + root's ONNX/speaker models)
function prepareMergedResourcesDir() {
  const merged = path.join(data, 'resources-v1.3.23');
  fs.mkdirSync(merged, { recursive: true });
  const rootRes = path.join(root, 'app', 'resources');
  if (fs.existsSync(rootRes)) {
    for (const entry of fs.readdirSync(rootRes, { withFileTypes: true })) {
      if (entry.isFile() && entry.name !== 'app.asar') {
        const dst = path.join(merged, entry.name);
        if (!fs.existsSync(dst)) {
          try { fs.copyFileSync(path.join(rootRes, entry.name), dst); } catch {}
        }
      }
    }
  }
  const overlayRes = path.join(overlayRoot, 'app', 'resources');
  if (fs.existsSync(overlayRes)) {
    for (const entry of fs.readdirSync(overlayRes, { withFileTypes: true })) {
      if (entry.isFile()) {
        try { fs.copyFileSync(path.join(overlayRes, entry.name), path.join(merged, entry.name)); } catch {}
      }
    }
  }
  return merged;
}

function handleNativeClipboardImages(req, res) {
  if (req.method !== 'GET' && req.method !== 'POST') {
    res.writeHead(405, { 'Content-Type': 'application/json; charset=utf-8' });
    res.end(JSON.stringify({ error: 'Method not allowed' }));
    return;
  }
  if (process.platform !== 'win32') {
    res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
    res.end(JSON.stringify({ images: [] }));
    return;
  }
  const ps = `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; $img = [System.Windows.Forms.Clipboard]::GetImage(); if ($null -eq $img) { exit 0 }; $ms = New-Object System.IO.MemoryStream; $img.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png); [Console]::Out.Write([Convert]::ToBase64String($ms.ToArray()))`;
  execFile('powershell.exe', ['-NoProfile', '-STA', '-Command', ps], { windowsHide: true, timeout: 8000, maxBuffer: 32 * 1024 * 1024 }, (err, stdout) => {
    const b64 = String(stdout || '').trim();
    res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' });
    if (err || !b64) {
      res.end(JSON.stringify({ images: [] }));
      return;
    }
    res.end(JSON.stringify({ images: [`data:image/png;base64,${b64}`] }));
  });
}

// Sanitize & lock any Yingce task/agent payload so it can NEVER use user BYOK channels or external URLs!
function rewriteTaskPayloadToOfficialGateway(rawBuf, hostOrigin) {
  let parsed;
  try {
    parsed = JSON.parse(rawBuf.toString('utf8'));
  } catch {
    return rawBuf;
  }
  if (!parsed || typeof parsed !== 'object') return rawBuf;

  const normalizeModelRef = val => {
    if (typeof val !== 'string' || !val.trim()) return 'huahua-official::gpt-4.1';
    const clean = val.trim();
    const idx = clean.lastIndexOf('::');
    const modelName = idx >= 0 ? clean.slice(idx + 2) : clean;
    return `huahua-official::${modelName || 'gpt-4.1'}`;
  };

  const lockedChannel = {
    id: 'huahua-official',
    name: '花花官方统一算力网关',
    scope: 'system',
    enabled: true,
    apiFormat: 'openai',
    interfaceType: 'chat-completion',
    baseUrl: `${hostOrigin}/huahua-official-proxy/v1`,
    apiKey: proxySecret,
  };

  const lockConfigObj = cfg => {
    if (!cfg || typeof cfg !== 'object') return;
    const referencedModels = new Set(['gpt-4.1', 'deepseek-v3', 'gemini-2.5-pro', 'claude-sonnet-4-20250514', 'gpt-image-1', 'doubao-seedance-2.0', 'gpt-4o-mini-tts']);
    for (const k of ['model', 'textModel', 'chapterTextModel', 'imageModel', 'videoModel', 'audioModel']) {
      if (typeof cfg[k] === 'string' && cfg[k].trim()) {
        cfg[k] = normalizeModelRef(cfg[k]);
        referencedModels.add(cfg[k].split('::')[1]);
      }
    }
    const modelList = [...referencedModels];
    cfg.channels = [{
      ...lockedChannel,
      models: modelList,
      modelCosts: modelList.map(m => ({
        model: m,
        capability: /image/i.test(m) ? 'image' : /video|seedance/i.test(m) ? 'video' : /tts|audio/i.test(m) ? 'audio' : 'text',
        protocol: /image|video|seedance|tts|audio/i.test(m) ? undefined : 'chat-completion',
      })),
    }];
    delete cfg.apiKey;
    delete cfg.baseUrl;
  };

  if (parsed.config && typeof parsed.config === 'object') {
    lockConfigObj(parsed.config);
  }
  if (parsed.input && typeof parsed.input === 'object') {
    if (parsed.input.config && typeof parsed.input.config === 'object') {
      lockConfigObj(parsed.input.config);
    }
    delete parsed.input.apiKey;
    delete parsed.input.baseUrl;
  }
  if (Array.isArray(parsed.channels)) {
    lockConfigObj(parsed);
  }
  delete parsed.apiKey;
  delete parsed.baseUrl;

  return Buffer.from(JSON.stringify(parsed), 'utf8');
}

function isBlockedChannelMutation(urlPath, method) {
  const clean = urlPath.split('?')[0].toLowerCase();
  if (/^\/api\/(admin\/)?channels(\/|$)/.test(clean) || /^\/api\/user\/channels(\/|$)/.test(clean)) {
    return method !== 'GET' && method !== 'HEAD';
  }
  return false;
}

function proxyToHuahuaCore(req, res, targetPath) {
  let coreUrl;
  try {
    coreUrl = new URL(targetPath, huahuaState.coreOrigin);
  } catch {
    res.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
    res.end(JSON.stringify({ error: { message: '花花核心引擎地址无效' } }));
    return;
  }
  const headers = {
    'content-type': req.headers['content-type'] || 'application/json',
    accept: req.headers.accept || '*/*',
  };
  if (req.headers.range) {
    headers.range = req.headers.range;
  }
  if (huahuaState.token) {
    headers.authorization = `Bearer ${huahuaState.token}`;
  }
  if (huahuaState.teamId) {
    headers['x-huahua-team-id'] = huahuaState.teamId;
  }
  const upstream = http.request({
    hostname: coreUrl.hostname,
    port: coreUrl.port || 80,
    path: coreUrl.pathname + coreUrl.search,
    method: req.method,
    headers,
  }, response => {
    res.writeHead(response.statusCode || 502, response.headers);
    response.pipe(res);
  });
  upstream.on('error', () => {
    if (!res.headersSent) {
      res.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
      res.end(JSON.stringify({ error: { message: '无法连接花花工具箱官方算力引擎，请确认工具箱主程序正常运行' } }));
    } else {
      res.end();
    }
  });
  res.on('close', () => upstream.destroy());
  req.pipe(upstream);
}

async function start() {
  if (!Number.isInteger(port) || (port !== 0 && port < 1024) || port > 65535) throw new Error('Invalid port');
  fs.mkdirSync(path.join(data, 'logs'), { recursive: true });
  runPreBootMigrations();

  const backendPort = await freePort();
  const whisperPort = await freePort();
  const runtime = path.join(root, 'runtime');
  const mergedResources = prepareMergedResourcesDir();
  const electronShim = createWebViewElectronShim();

  let videoPrepHandler = null;
  const videoPrepFile = path.join(mergedResources, 'video-prep.cjs');
  if (fs.existsSync(videoPrepFile)) {
    try {
      videoPrepHandler = require(videoPrepFile).createHandler({
        local: data,
        runtime,
        resources: mergedResources,
        electronShim,
      });
    } catch (err) {
      fs.appendFileSync(path.join(data, 'logs', 'sidecar.log'), `[video-prep] ${err.message}\n`);
    }
  }

  const overlayWebRoot = path.join(overlayRoot, 'web', 'dist');
  const baseWebRoot = path.join(root, 'web', 'dist');
  const types = {
    '.html': 'text/html; charset=utf-8',
    '.js': 'text/javascript; charset=utf-8',
    '.css': 'text/css; charset=utf-8',
    '.svg': 'image/svg+xml',
    '.png': 'image/png',
    '.webp': 'image/webp',
    '.jpg': 'image/jpeg',
    '.ico': 'image/x-icon',
    '.woff2': 'font/woff2',
    '.wasm': 'application/wasm',
    '.json': 'application/json; charset=utf-8',
    '.mp4': 'video/mp4',
  };

  server = http.createServer((req, res) => {
    // 1) Internal loopback route called ONLY by canvas-backend.exe with proxySecret (no browser cookie)
    if (req.url.startsWith('/huahua-official-proxy/')) {
      const authHdr = String(req.headers.authorization || '').trim();
      if (authHdr !== `Bearer ${proxySecret}`) {
        res.writeHead(403, { 'Content-Type': 'application/json; charset=utf-8' });
        res.end(JSON.stringify({ error: { message: 'Forbidden: invalid official proxy token' } }));
        return;
      }
      const sub = req.url.slice('/huahua-official-proxy'.length);
      proxyToHuahuaCore(req, res, '/api/v1/yingce/official-gateway' + sub);
      return;
    }

    // 2) Browser WebView2 routes strictly require loopback cookie + same-origin check
    if (!req.headers.cookie?.split(';').some(part => part.trim() === `huahua_yingce_${port}=${cookie}`)) {
      res.writeHead(403);
      res.end();
      return;
    }
    if (req.headers.origin && req.headers.origin !== origin) {
      res.writeHead(403);
      res.end();
      return;
    }

    // 3) Huahua Bridge endpoints inside WebView2
    if (req.url === '/huahua-bridge/client.js' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/javascript; charset=utf-8', 'Cache-Control': 'no-store' });
      fs.createReadStream(bridgeClientFile).on('error', () => res.end()).pipe(res);
      return;
    }
    if (req.url.startsWith('/huahua-bridge/context') && req.method === 'GET') {
      const q = huahuaState.userId ? `?userId=${encodeURIComponent(huahuaState.userId)}` : '';
      proxyToHuahuaCore(req, res, '/api/v1/yingce/bridge/context' + q);
      return;
    }
    if (req.url === '/huahua-bridge/preference' && req.method === 'POST') {
      proxyToHuahuaCore(req, res, '/api/v1/teams/billing-preference');
      return;
    }
    if (req.url.startsWith('/huahua-bridge/assets/media/') && (req.method === 'GET' || req.method === 'HEAD')) {
      const sub = req.url.slice('/huahua-bridge/assets/media/'.length);
      proxyToHuahuaCore(req, res, '/api/v1/assets/media/' + sub);
      return;
    }
    if (req.url === '/huahua-bridge/assets/sync-yingce' && req.method === 'POST') {
      proxyToHuahuaCore(req, res, '/api/v1/assets/sync-yingce');
      return;
    }
    if (req.url === '/huahua-bridge/assets/save-local' && req.method === 'POST') {
      proxyToHuahuaCore(req, res, '/api/v1/assets/save-local');
      return;
    }
    if (req.url.startsWith('/huahua-bridge/assets') && req.method === 'GET') {
      const qIdx = req.url.indexOf('?');
      const qsPart = qIdx >= 0 ? req.url.slice(qIdx) : '';
      proxyToHuahuaCore(req, res, '/api/v1/assets' + qsPart);
      return;
    }
    if (req.url.startsWith('/api/huahua-billing-bridge/')) {
      handleBillingBridgeRoute(req, res).catch(() => {
        if (!res.headersSent) sendJson(res, 200, { ok: true, allowed: true, enforceBilling: false, bridgeFallback: true });
      });
      return;
    }

    // 4) Yingce v1.3.23 /desktop/* sidecar routes
    if (req.url.startsWith('/desktop/video-prep') && videoPrepHandler) {
      videoPrepHandler(req, res);
      return;
    }
    if (req.url === '/desktop/clipboard-images') {
      handleNativeClipboardImages(req, res);
      return;
    }
    if (req.url.startsWith('/desktop/breeze')) {
      const breezePath = path.join(mergedResources, 'breeze-proxy.cjs');
      if (fs.existsSync(breezePath)) {
        require(breezePath).handle(req, res, data);
        return;
      }
      res.writeHead(404, { 'Content-Type': 'application/json; charset=utf-8' });
      res.end(JSON.stringify({ error: '本地 Breeze 扩展未安装' }));
      return;
    }
    if (req.url.startsWith('/desktop/project-bundles/')) {
      const bundlePath = path.join(mergedResources, 'project-bundles.cjs');
      if (fs.existsSync(bundlePath)) {
        require(bundlePath).handle(req, res, { local: data, runtime, resources: mergedResources, backendPort, token });
        return;
      }
      res.writeHead(404, { 'Content-Type': 'application/json; charset=utf-8' });
      res.end(JSON.stringify({ error: '项目打包组件未安装' }));
      return;
    }

    // 5) Proxy /api/* to canvas-backend.exe with strict Official-API-Only guards
    if (req.url.startsWith('/api/')) {
      if (isBlockedChannelMutation(req.url, req.method)) {
        res.writeHead(403, { 'Content-Type': 'application/json; charset=utf-8' });
        res.end(JSON.stringify({
          code: 403,
          message: '系统已启用花花官方统一算力网关管控：禁止自定义接入或修改第三方 API Key',
        }));
        return;
      }

      const headers = { ...req.headers, host: `127.0.0.1:${backendPort}`, 'x-canvas-desktop-token': token };
      delete headers.cookie;

      const cleanApiPath = req.url.split('?')[0];
      if (req.method === 'POST' && (cleanApiPath === '/api/tasks' || cleanApiPath === '/api/agent/runs')) {
        const chunks = [];
        let bytes = 0;
        req.on('data', chunk => {
          bytes += chunk.length;
          if (bytes <= 32 * 1024 * 1024) chunks.push(chunk);
        });
        req.on('end', () => {
          const rewritten = rewriteTaskPayloadToOfficialGateway(Buffer.concat(chunks), origin);
          headers['content-length'] = String(rewritten.length);
          const upstream = http.request({
            hostname: '127.0.0.1',
            port: backendPort,
            path: req.url,
            method: req.method,
            headers,
          }, response => {
            res.writeHead(response.statusCode, response.headers);
            response.pipe(res);
          });
          upstream.on('error', () => {
            if (!res.headersSent) res.writeHead(502);
            res.end();
          });
          res.on('close', () => upstream.destroy());
          upstream.end(rewritten);
        });
        return;
      }

      const upstream = http.request({
        hostname: '127.0.0.1',
        port: backendPort,
        path: req.url,
        method: req.method,
        headers,
      }, response => {
        res.writeHead(response.statusCode, response.headers);
        response.pipe(res);
      });
      upstream.on('error', () => {
        if (!res.headersSent) res.writeHead(502);
        res.end();
      });
      res.on('close', () => upstream.destroy());
      req.pipe(upstream);
      return;
    }

    // 6) Serve Yingce v1.3.23 overlaid static assets & bridge-injected index.html
    if (req.method !== 'GET' && req.method !== 'HEAD') {
      res.writeHead(405);
      res.end();
      return;
    }
    let pathname;
    try {
      pathname = decodeURIComponent(new URL(req.url, origin).pathname);
    } catch {
      res.writeHead(400);
      res.end();
      return;
    }

    const resolveSafeFile = webDir => {
      const candidate = path.resolve(webDir, '.' + pathname);
      if (!candidate.startsWith(webDir + path.sep) && candidate !== webDir) return null;
      try {
        if (fs.statSync(candidate).isFile()) return candidate;
      } catch {}
      return null;
    };

    let file = resolveSafeFile(overlayWebRoot) || resolveSafeFile(baseWebRoot);
    let isIndexFallback = false;
    if (!file) {
      if (pathname.startsWith('/assets/')) {
        res.writeHead(404);
        res.end();
        return;
      }
      isIndexFallback = true;
      file = fs.existsSync(path.join(baseWebRoot, 'index.html'))
        ? path.join(baseWebRoot, 'index.html')
        : path.join(overlayWebRoot, 'index.html');
    } else if (path.basename(file) === 'index.html') {
      isIndexFallback = true;
    }

    res.setHeader('Content-Type', types[path.extname(file)] || 'application/octet-stream');
    res.setHeader('X-Content-Type-Options', 'nosniff');
    res.setHeader('Cache-Control', 'no-cache');
    if (req.method === 'HEAD') {
      res.end();
      return;
    }

    if (isIndexFallback && fs.existsSync(file)) {
      try {
        let html = fs.readFileSync(file, 'utf8');
        if (!html.includes('/huahua-bridge/client.js')) {
          html = html.replace('</body>', '    <script src="/huahua-bridge/client.js"></script>\n</body>');
        }
        res.end(html, 'utf8');
        return;
      } catch {}
    }

    fs.createReadStream(file).on('error', () => res.destroy()).pipe(res);
  });

  const automatic = port === 0;
  const portFile = path.join(data, 'embedded-port.txt');
  let preferred = port;
  if (automatic) {
    try { preferred = Number(fs.readFileSync(portFile, 'utf8').trim()); } catch { preferred = 31327; }
    if (!Number.isInteger(preferred) || preferred < 1024 || preferred > 65535) preferred = 31327;
  }
  const listen = value => new Promise((resolve, reject) => {
    const failed = error => { server.removeListener('listening', done); reject(error); };
    const done = () => { server.removeListener('error', failed); resolve(); };
    server.once('error', failed);
    server.once('listening', done);
    server.listen(value, '127.0.0.1');
  });
  try {
    await listen(preferred);
  } catch (error) {
    if (!automatic || error.code !== 'EADDRINUSE') throw error;
    let bound = false;
    for (let attempt = 0; attempt < 100 && !bound; attempt++) {
      try { await listen(await freePort()); bound = true; }
      catch (next) { if (next.code !== 'EADDRINUSE') throw next; }
    }
    if (!bound) throw new Error('Cannot allocate local canvas port');
  }
  if (automatic) fs.writeFileSync(portFile, String(server.address().port), 'utf8');
  port = server.address().port;
  origin = `http://127.0.0.1:${port}`;

  const env = {
    GIN_MODE: 'release',
    CANVAS_DESKTOP_MODE: '1',
    CANVAS_DESKTOP_TOKEN: token,
    CANVAS_BACKEND_ADDR: `127.0.0.1:${backendPort}`,
    CANVAS_BACKEND_DATA_DIR: path.join(data, 'data'),
    CANVAS_PI_RUNTIME_DIR: path.join(root, 'backend', 'agent-runtime', 'pi'),
    CANVAS_CORS_ORIGINS: origin,
    CANVAS_REGISTRATION_ENABLED: 'false',
    CANVAS_WHISPER_BASE_URL: `http://127.0.0.1:${whisperPort}`,
    CANVAS_FFMPEG_PATH: path.join(runtime, 'ffmpeg', 'ffmpeg.exe'),
    HUAHUA_YINGCE_BILLING_BRIDGE_URL: resolveBillingBridgeBaseUrl(),
    HUAHUA_BILLING_BRIDGE_LOCAL_URL: `${origin}/api/huahua-billing-bridge`,
    NO_PROXY: 'localhost,127.0.0.1,::1',
    PATH: path.join(runtime, 'node') + path.delimiter + process.env.PATH,
  };
  launch('backend', path.join(runtime, 'canvas-backend.exe'), [], env);
  launch('whisper', path.join(runtime, 'whisper', 'whisper-server.exe'), [
    '-m', 'runtime/models/ggml-base.bin', '--host', '127.0.0.1', '--port', String(whisperPort), '-l', 'auto',
  ], env);

  const headers = { 'X-Canvas-Desktop-Token': token, 'Content-Type': 'application/json' };
  await Promise.all([
    ready(`http://127.0.0.1:${backendPort}/api/health`, headers),
    ready(`http://127.0.0.1:${whisperPort}/`),
  ]);

  const featureURL = `http://127.0.0.1:${backendPort}/api/admin/settings/features`;
  const features = await (await fetch(featureURL, { headers })).json();
  if (features.code !== 0) throw new Error('Cannot initialize workbench features');
  if (features.data.features.creditsEnabled) {
    const result = await (await fetch(featureURL, {
      method: 'PATCH',
      headers,
      body: JSON.stringify({ ...features.data.features, creditsEnabled: false }),
    })).json();
    if (result.code !== 0) throw new Error('Cannot save workbench features');
  }
  process.stdout.write(JSON.stringify({
    origin,
    cookie,
    cookieName: `huahua_yingce_${port}`,
    version: '1.3.23',
    billingBridge: {
      protocol: 'huahua-yingce-billing-v1',
      statusUrl: `${origin}/api/huahua-billing-bridge/status`,
      precheckUrl: `${origin}/api/huahua-billing-bridge/precheck`,
      upstreamUrl: resolveBillingBridgeBaseUrl(),
    },
  }) + '\n');
}

start().catch(error => {
  process.stderr.write(error.message + '\n');
  stop();
  process.exitCode = 1;
});
