// Huahua owns the browser; this process only hosts local services.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const net = require('node:net');
const crypto = require('node:crypto');
const {spawn} = require('node:child_process');
const root = path.resolve(process.argv[2]);
const data = path.resolve(process.argv[3]);
let port = Number(process.argv[4] ?? 0);
const token = crypto.randomBytes(32).toString('hex');
const cookie = crypto.randomBytes(32).toString('hex');
let origin;
const children = [];
let server, stopping = false;
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

// Reserved non-blocking Huahua Toolbox <-> Yingce unified payment/points bridge (huahua-yingce-billing-v1)
const HUAHUA_BILLING_BRIDGE_URL = String(
  process.env.HUAHUA_YINGCE_BILLING_BRIDGE_URL || 'http://127.0.0.1:18660/api/v1/yingce/billing'
).replace(/\/+$/, '');
const HUAHUA_BILLING_TOKEN = String(process.env.HUAHUA_BILLING_TOKEN || '').trim();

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
  const targetUrl = `${HUAHUA_BILLING_BRIDGE_URL}/${endpoint}`;
  const headers = {
    'Content-Type': 'application/json',
    'X-Huahua-Billing-Protocol': 'huahua-yingce-billing-v1',
  };
  if (HUAHUA_BILLING_TOKEN) {
    headers['X-Huahua-Billing-Token'] = HUAHUA_BILLING_TOKEN;
    headers['Authorization'] = `Bearer ${HUAHUA_BILLING_TOKEN}`;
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
          bridgeTarget: HUAHUA_BILLING_BRIDGE_URL,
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
    sendJson(res, out.statusCode, { ...out.payload, hostBridgeUrl: HUAHUA_BILLING_BRIDGE_URL });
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
  for (const child of children) if (child.pid) spawn('taskkill', ['/PID',String(child.pid),'/T','/F'], {windowsHide:true,stdio:'ignore'});
  setTimeout(() => process.exit(0), 500).unref();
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
  for (const raw of lines) {
    const cmd = raw.trim().toLowerCase();
    if (cmd === 'quit' || cmd === 'exit' || cmd === 'stop') {
      stop();
      return;
    }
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
  // Browser/Node fetch rejects several low ports even on loopback (for example 6000).
  // Pick from the dynamic high range and keep this host's child endpoints distinct.
  for(let attempt=0;attempt<100;attempt++) {
    const candidate=crypto.randomInt(49152,65536);
    if(allocatedPorts.has(candidate))continue;
    const socket=net.createServer();
    try {await new Promise((resolve,reject)=>{socket.once('error',reject);socket.listen(candidate,'127.0.0.1',resolve);});}
    catch(error){if(error.code==='EADDRINUSE')continue;throw error;}
    await new Promise(resolve=>socket.close(resolve));allocatedPorts.add(candidate);return candidate;
  }
  throw new Error('Cannot allocate a local service port');
}

function launch(name, executable, args, env) {
  const out = fs.openSync(path.join(data,'logs',name+'.log'), 'a');
  const child = spawn(executable,args,{cwd:root,env:{...process.env,...env},windowsHide:true,stdio:['ignore',out,out]});
  fs.closeSync(out);
  children.push(child);
  child.on('error', error => {process.stderr.write(name+': '+error.message+'\n');stop();});
  child.on('exit', code => {if(!stopping) {process.stderr.write(name+' stopped: '+code+'\n');stop();}});
}
async function ready(url, headers={}) {
  for(let n=0;n<120;n++) {
    if(stopping) throw new Error('Local service stopped');
    try {if((await fetch(url,{headers,signal:AbortSignal.timeout(1500)})).ok)return;}catch{}
    await delay(500);
  }
  throw new Error('Local service startup timed out');
}
async function start() {
  if(!Number.isInteger(port)||(port!==0&&port<1024)||port>65535)throw new Error('Invalid port');
  fs.mkdirSync(path.join(data,'logs'),{recursive:true});
  const backendPort = await freePort(), whisperPort = await freePort();
  const webRoot = path.join(root,'web','dist');
  const types={'.html':'text/html; charset=utf-8','.js':'text/javascript','.css':'text/css','.svg':'image/svg+xml','.png':'image/png','.webp':'image/webp','.jpg':'image/jpeg','.ico':'image/x-icon','.woff2':'font/woff2','.wasm':'application/wasm','.json':'application/json','.mp4':'video/mp4'};
  server=http.createServer((req,res)=>{
    if(!req.headers.cookie?.split(';').some(part=>part.trim()===`huahua_yingce_${port}=${cookie}`)){res.writeHead(403);res.end();return;}
    if(req.headers.origin&&req.headers.origin!==origin){res.writeHead(403);res.end();return;}
    if(req.url.startsWith('/api/huahua-billing-bridge/')) {
      handleBillingBridgeRoute(req, res).catch(() => {
        if (!res.headersSent) sendJson(res, 200, { ok: true, allowed: true, enforceBilling: false, bridgeFallback: true });
      });
      return;
    }
    if(req.url.startsWith('/api/')) {
      const headers={...req.headers,host:`127.0.0.1:${backendPort}`,'x-canvas-desktop-token':token};
      delete headers.cookie;
      const upstream=http.request({hostname:'127.0.0.1',port:backendPort,path:req.url,method:req.method,headers},response=>{res.writeHead(response.statusCode,response.headers);response.pipe(res);});
      upstream.on('error',()=>{if(!res.headersSent)res.writeHead(502);res.end();});
      res.on('close',()=>upstream.destroy());req.pipe(upstream);return;
    }
    if(req.method!=='GET'&&req.method!=='HEAD'){res.writeHead(405);res.end();return;}
    let pathname;try{pathname=decodeURIComponent(new URL(req.url,origin).pathname);}catch{res.writeHead(400);res.end();return;}
    let file=path.resolve(webRoot,'.'+pathname);
    if(!file.startsWith(webRoot+path.sep)&&file!==webRoot){res.writeHead(403);res.end();return;}
    try{if(!fs.statSync(file).isFile())file=path.join(webRoot,'index.html');}catch{file=path.join(webRoot,'index.html');}
    res.setHeader('Content-Type',types[path.extname(file)]||'application/octet-stream');
    res.setHeader('X-Content-Type-Options','nosniff');res.setHeader('Cache-Control','no-cache');
    if(req.method==='HEAD'){res.end();return;}
    fs.createReadStream(file).on('error',()=>res.destroy()).pipe(res);
  });
  const automatic = port === 0;
  const portFile = path.join(data,'embedded-port.txt');
  let preferred = port;
  if(automatic){try{preferred=Number(fs.readFileSync(portFile,'utf8').trim());}catch{preferred=31327;}
    if(!Number.isInteger(preferred)||preferred<1024||preferred>65535)preferred=31327;}
  const listen = value => new Promise((resolve,reject)=>{
    const failed=error=>{server.removeListener('listening',done);reject(error);};
    const done=()=>{server.removeListener('error',failed);resolve();};
    server.once('error',failed);server.once('listening',done);server.listen(value,'127.0.0.1');
  });
  try{await listen(preferred);}catch(error){if(!automatic||error.code!=='EADDRINUSE')throw error;let bound=false;for(let attempt=0;attempt<100&&!bound;attempt++){try{await listen(await freePort());bound=true;}catch(next){if(next.code!=='EADDRINUSE')throw next;}}if(!bound)throw new Error('Cannot allocate local canvas port');}
  if(automatic)fs.writeFileSync(portFile,String(server.address().port),'utf8');
  port=server.address().port;
  origin=`http://127.0.0.1:${port}`;
  const runtime=path.join(root,'runtime');
  const env={
    GIN_MODE:'release',
    CANVAS_DESKTOP_MODE:'1',
    CANVAS_DESKTOP_TOKEN:token,
    CANVAS_BACKEND_ADDR:`127.0.0.1:${backendPort}`,
    CANVAS_BACKEND_DATA_DIR:path.join(data,'data'),
    CANVAS_PI_RUNTIME_DIR:path.join(root,'backend','agent-runtime','pi'),
    CANVAS_CORS_ORIGINS:origin,
    CANVAS_REGISTRATION_ENABLED:'false',
    CANVAS_WHISPER_BASE_URL:`http://127.0.0.1:${whisperPort}`,
    CANVAS_FFMPEG_PATH:path.join(runtime,'ffmpeg','ffmpeg.exe'),
    HUAHUA_YINGCE_BILLING_BRIDGE_URL:HUAHUA_BILLING_BRIDGE_URL,
    HUAHUA_BILLING_BRIDGE_LOCAL_URL:`${origin}/api/huahua-billing-bridge`,
    NO_PROXY:'localhost,127.0.0.1,::1',
    PATH:path.join(runtime,'node')+path.delimiter+process.env.PATH
  };
  launch('backend',path.join(runtime,'canvas-backend.exe'),[],env);
  launch('whisper',path.join(runtime,'whisper','whisper-server.exe'),['-m','runtime/models/ggml-base.bin','--host','127.0.0.1','--port',String(whisperPort),'-l','auto'],env);
  const headers={'X-Canvas-Desktop-Token':token,'Content-Type':'application/json'};
  await Promise.all([ready(`http://127.0.0.1:${backendPort}/api/health`,headers),ready(`http://127.0.0.1:${whisperPort}/`)]);
  const featureURL=`http://127.0.0.1:${backendPort}/api/admin/settings/features`;
  const features=await (await fetch(featureURL,{headers})).json();
  if(features.code!==0)throw new Error('Cannot initialize workbench features');
  if(features.data.features.creditsEnabled) {
    const result=await (await fetch(featureURL,{method:'PATCH',headers,body:JSON.stringify({...features.data.features,creditsEnabled:false})})).json();
    if(result.code!==0)throw new Error('Cannot save workbench features');
  }
  process.stdout.write(JSON.stringify({
    origin,
    cookie,
    cookieName:`huahua_yingce_${port}`,
    billingBridge:{
      protocol:'huahua-yingce-billing-v1',
      statusUrl:`${origin}/api/huahua-billing-bridge/status`,
      precheckUrl:`${origin}/api/huahua-billing-bridge/precheck`,
      upstreamUrl:HUAHUA_BILLING_BRIDGE_URL,
    }
  })+'\n');
}
start().catch(error=>{process.stderr.write(error.message+'\n');stop();process.exitCode=1;});
