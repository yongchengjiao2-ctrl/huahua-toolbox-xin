#!/usr/bin/env node
// HC-28 端到端：在真实的站长后台页面上开关「积分收费」，走真实画布引擎核对报价、余额提示、扣费、进行中的任务、素材解析和重启。
// 脚本自己起停 core-engine（为了测重启），不设 HUAHUA_ENABLE_POINTS_BILLING，验证默认不扣积分。
// 用法：CORE=<core-engine> ENGINE=<yingce-engine> MODE=local|server PORT=18828 DATA=<空目录> node scripts/huahua-canvas-hc28-switch-e2e.cjs <截图目录>
// 需要先构建后台：apps/webmaster-admin-ui 执行 npm run build。
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { chromium } = require('playwright');
const REPO = path.resolve(__dirname, '..');
const { CORE, ENGINE, DATA } = process.env;
const MODE = process.env.MODE || 'local';
const PORT = Number(process.env.PORT || 18828);
const BASE = `http://127.0.0.1:${PORT}`;
const OUT = process.argv[2];
const ADMIN = { username: 'zhanzhang', password: 'Admin-pass-2026', displayName: '站长' };
const PASS = 'Hc28-pass-2026';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const pts = (m) => m / 1e6;
let failed = 0;
const check = (ok, text) => { console.log(`${ok ? '✅' : '❌'} ${text}`); if (!ok) failed++; return ok; };

let core;
async function start() {
  const env = { ...process.env, HUAHUA_YINGCE_ENGINE_BIN: ENGINE, CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS: '127.0.0.1' };
  delete env.HUAHUA_ENABLE_POINTS_BILLING;
  if (MODE === 'server') Object.assign(env, { HUAHUA_ADMIN_USER: ADMIN.username, HUAHUA_ADMIN_PASSWORD: ADMIN.password });
  const log = fs.openSync(path.join(DATA, '..', `core-${MODE}.log`), 'a');
  core = spawn(CORE, ['--mode', MODE, '--addr', `127.0.0.1:${PORT}`, '--data-dir', DATA, '--web-dir', path.join(REPO, 'apps/workspace-web'), '--admin-dir', path.join(REPO, 'apps/webmaster-admin'), '--public-url', BASE], { cwd: REPO, env, stdio: ['ignore', log, log] });
  for (let i = 0; i < 120; i++) {
    if (await fetch(BASE + '/api/v1/health').then((r) => r.ok, () => false)) return;
    await sleep(250);
  }
  throw new Error('core-engine 没有启动');
}
async function stop(signal = 'SIGTERM') {
  const done = new Promise((r) => core.once('exit', r));
  core.kill(signal);
  await done;
}
async function call(method, p, { token, canvasToken, body } = {}) {
  const res = await fetch(BASE + p, { method, headers: { 'X-Admin-Reason': 'maintenance', ...(body ? { 'Content-Type': 'application/json' } : {}), ...(token ? { Authorization: 'Bearer ' + token } : {}), ...(canvasToken ? { Cookie: `huahua_canvas_token=${canvasToken}` } : {}) }, body: body && JSON.stringify(body) });
  return { status: res.status, json: await res.json().catch(() => ({})) };
}
const canvas = (u, method, p, body) => call(method, '/yingce-canvas/api' + p, { canvasToken: u.token, body });
async function login(username, password) { return (await call('POST', '/api/v1/auth/login', { body: { username, password } })).json; }

// 慢的图片上游：等放行再返回，用来在「生成中」切换开关
let release = null, upstreamFails = false, parseCalls = 0;
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==';
const fake = http.createServer(async (req, res) => {
  let raw = '';
  for await (const c of req) raw += c;
  res.setHeader('content-type', 'application/json');
  if (req.url === '/api/health') return res.end('{"status":"ok"}');
  if (req.url.startsWith('/v1/images')) {
    await new Promise((r) => { release = r; });
    release = null;
    if (upstreamFails) { res.statusCode = 400; return res.end('{"error":{"message":"演练失败"}}'); }
    return res.end(JSON.stringify({ data: [{ b64_json: PNG }] }));
  }
  parseCalls++;
  res.end(JSON.stringify({ retcode: 200, succ: true, data: { platform: '抖音', title: 'HC-28 解析样例', desc: '', cover_url: 'https://example.com/c.png', video_url: 'https://example.com/v.mp4', image_list: [], author: { nickname: '测试', author_id: 1 } } }));
});

(async () => {
  fs.mkdirSync(DATA, { recursive: true });
  fs.mkdirSync(OUT, { recursive: true });
  await new Promise((r) => fake.listen(0, '127.0.0.1', r));
  const fakeURL = `http://127.0.0.1:${fake.address().port}`;
  await start();
  let admin = await login(ADMIN.username, ADMIN.password);
  if (!admin.token) admin = (await call('POST', '/api/v1/auth/admin-setup', { body: ADMIN })).json;
  const mk = async (name, display) => {
    await call('POST', '/api/v1/admin/users/create', { token: admin.token, body: { username: name, password: PASS, displayName: display, role: 'member' } });
    const j = await login(name, PASS);
    return { id: j.user.id, token: j.token };
  };
  const user = await mk('hc28_user', '小花');
  const finance = await mk('hc28_finance', '财务小李');
  await call('PUT', '/api/v1/webmaster/roles', { token: admin.token, body: { userId: finance.id, role: 'finance', reason: 'onboarding' } });
  await call('POST', '/api/v1/portal/admin/membership/grant', { token: admin.token, body: { userId: user.id, username: 'hc28_user', points: 200, note: 'HC-28' } });
  await call('POST', '/api/v1/portal/admin/yingce/pricing', { token: admin.token, body: { billingMode: 'enforced' } });

  const wallet = async () => { const { json } = await canvas(user, 'GET', '/wallet?pageSize=100'); return { on: json.data.huahua.billingEnabled, avail: json.data.account.availableMicrocredits, frozen: json.data.account.reservedMicrocredits, rows: json.data.entries.length }; };
  let channel = '';
  const ready = async () => {
    await canvas(user, 'GET', '/auth/session');
    for (let i = 0; i < 60; i++) {
      const { json } = await canvas(user, 'GET', '/model-catalog');
      channel = json.data?.channels?.find((c) => c.models?.some((m) => m.modelKey === 'gpt-image-1'))?.id || '';
      if (channel) return;
      await sleep(500);
    }
    throw new Error('画布没有拿到官方渠道');
  };
  await ready();
  const quote = async () => (await canvas(user, 'POST', '/model-catalog/quote', { channelId: channel, modelKey: 'gpt-image-1', intent: { capability: 'image', operation: 'image', inputs: {}, options: { size: '1024x1024', count: 1 } } })).json.data.quote.amountMicrocredits;
  const trySubmit = () => canvas(user, 'POST', '/tasks', { type: 'canvas_image', operation: 'image', prompt: '小猫', model: `${channel}::gpt-image-1`, input: { mode: 'image', prompt: '小猫', config: { channelId: channel, model: 'gpt-image-1', count: '1', size: '1024x1024' } } });
  const submit = async () => (await trySubmit()).json.data.id;
  const finish = async (id) => {
    for (let i = 0; i < 120; i++) {
      const { json } = await canvas(user, 'GET', '/tasks/' + id);
      if (['succeeded', 'failed', 'cancelled'].includes(json.data?.status)) return json.data.status;
      await sleep(250);
    }
    return 'timeout';
  };

  const browser = await chromium.launch();
  const openAdmin = async (token) => {
    const ctx = await browser.newContext({ viewport: { width: 1360, height: 860 }, deviceScaleFactor: 2, locale: 'zh-CN' });
    await ctx.addInitScript((t) => localStorage.setItem('hh-webmaster-admin-token', t), token);
    const page = await ctx.newPage();
    page.on('pageerror', (e) => check(false, '后台页面脚本错误：' + e.message));
    await page.goto(BASE + '/admin/next/#/pricing');
    await page.locator('#price-billing').getByText('当前由谁决定').waitFor();
    return page;
  };
  const page = await openAdmin(admin.token);
  const card = page.locator('#price-billing');
  const dialog = page.getByRole('dialog');
  const shot = async (p, name) => { await p.waitForTimeout(400); await p.screenshot({ path: path.join(OUT, name + '.png') }); };
  const toggle = async (on, name) => {
    await card.getByRole('button', { name: on ? '打开积分收费' : '关闭积分收费' }).click();
    await dialog.waitFor();
    const ok = dialog.getByRole('button', { name: on ? '确认开始收费' : '确认停止收费' });
    if (name) {
      check(await ok.isDisabled(), '没勾选确认前，确认按钮不可点');
      check(/不只是花花画布/.test(await dialog.innerText()), '确认框写明影响整个工具箱');
    }
    await dialog.getByText(on ? '我确认整个工具箱开始扣用户积分' : '我确认整个工具箱停止扣积分').click();
    if (name) await shot(page, name);
    await ok.click();
    await dialog.waitFor({ state: 'hidden' });
    await card.getByText(on ? '收费中' : '不扣积分', { exact: true }).waitFor();
    if (!on) return;
    // 刚打开收费：用户在画布里点「知道了」之前，生成会被拒绝，不扣积分
    if (name) {
      const before = await wallet();
      const refused = await trySubmit();
      const after = await wallet();
      check(refused.status === 422 && refused.json.reason === 'huahua_price_changed' && after.avail === before.avail && after.frozen === 0, `刚打开收费、用户没确认前：生成被拒绝，不扣积分（HTTP ${refused.status}：${refused.json.msg}）`);
    }
    await canvas(user, 'POST', '/huahua/price-ack', { epoch: (await canvas(user, 'GET', '/huahua/price-state')).json.data.epoch });
  };

  // 1. 默认不扣
  let text = await card.innerText();
  check(text.includes('不扣积分') && text.includes('HUAHUA_ENABLE_POINTS_BILLING'), '默认不扣积分，页面写明由环境变量决定');
  check(text.includes('这是本机版') === (MODE === 'local'), MODE === 'local' ? '本机版页面说明只管本机账本' : '云端页面没有本机版提示');
  await shot(page, '01-default-off');
  let w = await wallet();
  check((await quote()) === 0 && !w.on, '画布报价 0，余额提示首月全开放');
  let s = await finish(await submit());
  let w2 = await wallet();
  check(s === 'succeeded' && w2.avail === w.avail, `关：出图 ${s}，余额 ${pts(w.avail)} → ${pts(w2.avail)}`);

  // 2. 点取消不变；确认后立即生效
  await card.getByRole('button', { name: '打开积分收费' }).click();
  await dialog.getByRole('button', { name: '取消' }).click();
  check((await wallet()).on === false, '确认框点取消，状态不变');
  await toggle(true, '02-confirm-on');
  await shot(page, '03-on');
  text = await card.innerText();
  check(text.includes('站长后台') && /上次切换\s+.*zhanzhang.* · \d{4}\//.test(text), '打开后写明由站长后台决定、谁在何时切换');
  const price = await quote();
  w = await wallet();
  check(price > 0 && w.on, `打开后画布立即报价 ${pts(price)} 积分，余额提示同步（没有重启、没有重新同步）`);
  s = await finish(await submit());
  w2 = await wallet();
  check(s === 'succeeded' && w.avail - w2.avail === price && w2.frozen === 0, `开：出图 ${s}，扣 ${pts(w.avail - w2.avail)} = 报价 ${pts(price)}`);

  // 3. 素材解析免费
  const cur = (await canvas(admin, 'GET', '/admin/workbench/media-parse')).json.data;
  const saved = await canvas(admin, 'PUT', '/admin/workbench/media-parse', { settings: { ...cur.settings, enabled: true, endpoint: fakeURL }, apiKey: 'k', clearKey: false });
  if (!check(saved.status === 200, `接入演练解析服务（HTTP ${saved.status}）`)) console.log(JSON.stringify(saved.json));
  w = await wallet();
  const parsed = await canvas(user, 'POST', '/workbench/media-parse', { text: 'https://v.douyin.com/hc28/', submission: 'hc28-parse-submission-1', priceMicrocredits: 0 });
  w2 = await wallet();
  check(parsed.status === 200 && parseCalls === 1 && w2.avail === w.avail && w2.rows === w.rows, `收费开着，画布素材解析成功且不扣积分、没有流水（HTTP ${parsed.status}）`);
  if (parsed.status !== 200) console.log(JSON.stringify(parsed.json));

  // 4. 生成途中切换
  const ch = await call('POST', '/api/v1/portal/admin/yingce/channels', { token: admin.token, body: { scope: 'system', name: 'HC-28 慢上游', providerId: 'openai-image', baseUrl: fakeURL, executionMode: 'upstream', enabled: true, models: ['gpt-image-1'], defaultModel: 'gpt-image-1', credentials: { apiKey: 'sk-hc28-slow' } } });
  check(ch.status === 200, `接入慢的演练上游（HTTP ${ch.status}）`);
  await sleep(1500);
  await ready();
  const inFlight = async (from, fails, label) => {
    if ((await wallet()).on !== from) await toggle(from);
    const cost = await quote();
    const before = await wallet();
    upstreamFails = fails;
    const id = await submit();
    for (let i = 0; i < 80 && !release; i++) await sleep(100);
    const mid = await wallet();
    check(mid.frozen === (from ? cost : 0), `${label}：生成中冻结 ${pts(mid.frozen)}`);
    await toggle(!from);
    release?.();
    // 引擎对失败的上游可能重试，持续放行直到结束
    const pump = setInterval(() => release?.(), 100);
    const st = await finish(id);
    clearInterval(pump);
    const after = await wallet();
    const want = from && !fails ? cost : 0;
    check(before.avail - after.avail === want && after.frozen === 0 && st === (fails ? 'failed' : 'succeeded'), `${label}：途中切换后 ${st}，实扣 ${pts(before.avail - after.avail)}（应扣 ${pts(want)}），冻结 ${pts(after.frozen)}`);
  };
  await inFlight(true, false, '开→关');
  await inFlight(false, false, '关→开');
  await inFlight(true, true, '开→关且失败');

  // 5. 重启：开关保持；强杀时还在生成的任务退回冻结
  if (!(await wallet()).on) await toggle(true);
  const beforeKill = await wallet();
  upstreamFails = false;
  await submit();
  for (let i = 0; i < 80 && !release; i++) await sleep(100);
  const held = await wallet();
  await stop('SIGKILL');
  release?.();
  await sleep(1500);
  await start();
  await ready();
  const st = (await call('GET', '/api/v1/webmaster/points-billing', { token: admin.token })).json;
  check(st.enabled === true && st.source === 'admin' && st.envEnabled === false, '重启后仍是收费，以后台设置为准');
  await sleep(1000);
  const back = await wallet();
  const mem = JSON.parse(fs.readFileSync(path.join(DATA, 'membership_ledger_v6.json'), 'utf8'));
  const mine = Object.values(mem.reservations).filter((r) => r.userId === user.id);
  const old = mine.filter((r) => r.status === 'refunded').at(-1);
  check(held.frozen > 0 && !!old && back.avail + back.frozen <= beforeKill.avail && mine.every((r) => r.status !== 'active' || new Date(r.createdAt) > new Date(Date.now() - 20000)), `强杀前冻结 ${pts(held.frozen)}，重启后已退回，余额 ${pts(beforeKill.avail)} → ${pts(back.avail)}，冻结 ${pts(back.frozen)}`);
  await page.reload();
  await card.getByText('收费中', { exact: true }).waitFor();
  await shot(page, '04-after-restart');

  // 6. 权限与审计
  const fp = await openAdmin(finance.token);
  const fcard = fp.locator('#price-billing');
  check((await fcard.getByRole('button', { name: /积分收费$/ }).count()) === 0 && (await fcard.innerText()).includes('只有站长能切换'), '财务岗位只能看，没有切换按钮');
  await shot(fp, '05-finance-readonly');
  const body = { enabled: false, rev: st.rev, confirm: true };
  const codes = [];
  for (const token of ['', user.token, finance.token]) codes.push((await call('PUT', '/api/v1/webmaster/points-billing', { token, body })).status);
  check(codes.every((c) => c === 401 || c === 403) && (await wallet()).on, `未登录、普通账号、财务直接调接口都被拒（${codes.join('、')}）`);
  // 页面过期：别人先改了
  await call('PUT', '/api/v1/webmaster/points-billing', { token: admin.token, body });
  await card.getByRole('button', { name: '关闭积分收费' }).click();
  await dialog.getByText('我确认整个工具箱停止扣积分').click();
  await dialog.getByRole('button', { name: '确认停止收费' }).click();
  await page.getByText('状态已被别人修改').waitFor();
  check((await card.innerText()).includes('不扣积分'), '页面过期时不会误切换，提示并重新读取');
  await page.goto(BASE + '/admin/next/#/system/audit');
  await page.getByText('积分收费：开').first().waitFor();
  await shot(page, '06-audit');
  check(true, '审计日志里有切换记录');
  await browser.close();
  await stop();
  await start();
  check((await call('GET', '/api/v1/webmaster/points-billing', { token: admin.token })).json.enabled === false, '再次重启仍是关闭');
})().catch((e) => { console.log('❌ 脚本中断：', e); failed++; }).finally(async () => {
  if (core && core.exitCode === null && core.signalCode === null) await stop();
  console.log(failed ? `${failed} 项失败` : '全部通过');
  process.exit(failed ? 1 : 0);
});
