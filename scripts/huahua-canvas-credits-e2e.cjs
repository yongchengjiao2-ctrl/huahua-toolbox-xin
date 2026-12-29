#!/usr/bin/env node
// 花花画布 HC-06 端到端（Playwright）：积分统一走花花账本。
//   报价 → 生成图片 → 余额减少（扣费 = 报价，只扣一次）→ 花花积分弹窗看到消耗
//   上游失败 → 冻结退回 → 余额不变
//   视频：报价 → 提交 → 网关轮询 → 出结果（MP4）→ 扣费 = 报价
//   余额不足：节点旁「积分不足 · 去充值」→ 点生成被拦（402）→「花花积分不足」对话框 → 去充值 → 工具箱充值中心
//   兑换码入口不出现
// 用法：
//   1. 按 docs/huahua-canvas/reports/HC-06.md「端到端」起整套环境（HUAHUA_ENABLE_POINTS_BILLING=true，本机模式）；
//   2. 注册普通账号 huahua_e2e / E2e-pass-2026（显示名 花花测试员）和站长 zhanzhang / Admin-pass-2026；
//   3. BASE=http://127.0.0.1:18790 node scripts/huahua-canvas-credits-e2e.cjs <截图目录>
// 输出每一项 ✅/❌，任一 ❌ 时退出码非 0。
const { chromium } = require('playwright');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
const OUT = process.argv[2];
const USER = { u: 'huahua_e2e', p: 'E2e-pass-2026' };
const ADMIN = { u: 'zhanzhang', p: 'Admin-pass-2026' };
const log = (...a) => console.log(...a);
function check(cond, msg) { if (!cond) { log('❌', msg); process.exitCode = 1; } else log('✅', msg); return cond; }
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function api(path, { token, method = 'GET', body } = {}) {
  const res = await fetch(BASE + path, { method, headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) }, body: body ? JSON.stringify(body) : undefined });
  const text = await res.text();
  try { return { status: res.status, json: JSON.parse(text) }; } catch { return { status: res.status, json: null, text }; }
}
async function loginToken(u, p) { return (await api('/api/v1/auth/login', { method: 'POST', body: { username: u, password: p } })).json.token; }
async function ledger(token) {
  const s = (await api('/api/v1/membership/state', { token })).json;
  return { avail: s.user.subAvailableMicros + s.user.topupAvailableMicros, reserved: s.user.reservedMicros, ledgers: s.ledgers };
}
const pts = (m) => m / 1e6;
// HC-28：开始收费或涨价后，画布会弹「价格已更新」，点「知道了」才能继续生成
async function confirmPrice(p, f, wait = 0) {
  const ok = f.getByRole('button', { name: '知道了' });
  if (wait) await ok.waitFor({ timeout: wait }).catch(() => {});
  if (await ok.count()) { await ok.click(); await p.waitForTimeout(600); }
}
async function waitSettled(token, before, count, timeoutMs = 90000) {
  // 等冻结清零、并且出现 count 条新的 settle/refund
  const t0 = Date.now();
  for (;;) {
    const l = await ledger(token);
    const fresh = l.ledgers.filter((x) => (x.type === 'settle' || x.type === 'refund') && !before.ids.has(x.id));
    if (l.reserved === 0 && fresh.length >= count) return { ...l, fresh };
    if (Date.now() - t0 > timeoutMs) return { ...l, fresh, timeout: true };
    await sleep(1000);
  }
}
const snapshot = (l) => ({ ...l, ids: new Set(l.ledgers.map((x) => x.id)) });

async function login(p, user, pass) {
  await p.addInitScript(() => { try { localStorage.setItem('huahua_onboarding_v694_interactive', '1'); } catch {} });
  await p.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await p.waitForTimeout(2500);
  const esc = p.getByText('ESC 直达登录');
  if (await esc.count()) await esc.click();
  await p.getByPlaceholder('请输入邮箱或用户名').fill(user);
  await p.getByPlaceholder('请输入密码').fill(pass);
  await p.getByRole('button', { name: '登录', exact: true }).click();
  await p.waitForTimeout(6000);
}
function canvasFrame(p) { return p.frames().find((f) => f.url().includes('/yingce-canvas/')); }
async function waitCanvas(p) {
  let f; for (let i = 0; i < 120 && !(f = canvasFrame(p)); i++) await p.waitForTimeout(500);
  await f.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 60000 });
  await p.waitForTimeout(800);
  return f;
}

(async () => {
  const token = await loginToken(USER.u, USER.p);
  const atoken = await loginToken(ADMIN.u, ADMIN.p);
  // 演练网关默认「沙盒免扣」，这里由站长切到「强制计费」，演练网关也按正式价扣花花积分
  const pr = await api('/api/v1/portal/admin/yingce/pricing', { token: atoken, method: 'PUT', body: { billingMode: 'enforced' } });
  check(pr.status === 200, `站长把计费模式设为 enforced（HTTP ${pr.status}）`);

  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 1200 }, deviceScaleFactor: 2 });
  const p = await ctx.newPage();
  const pageErrors = []; p.on('pageerror', (e) => pageErrors.push(e.message));
  const shot = async (name, page = p) => { await page.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };

  await login(p, USER.u, USER.p);
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  let f = await waitCanvas(p);
  await confirmPrice(p, f, 5000);

  // 新画布
  await f.getByRole('button', { name: '打开画布菜单' }).click(); await p.waitForTimeout(400);
  await f.getByText('新建画布', { exact: true }).click(); await p.waitForTimeout(2500);
  const fe = await (await f.frameElement()).boundingBox();
  const vp = await (await f.$('[data-canvas-viewport]')).boundingBox();
  const blank = async () => { await p.mouse.click(vp.x + vp.width - 60, vp.y + 160); await p.waitForTimeout(400); };
  const newCanvas = async () => {
    await f.getByRole('button', { name: '打开画布菜单' }).click(); await p.waitForTimeout(400);
    await f.getByText('新建画布', { exact: true }).click(); await p.waitForTimeout(2500);
  };
  const addNode = async (kind, placeholder, prompt) => {
    await newCanvas();
    await blank();
    await f.getByRole('button', { name: '添加节点' }).click(); await p.waitForTimeout(600);
    await f.getByText(kind, { exact: true }).last().click(); await p.waitForTimeout(1500);
    await f.getByPlaceholder(placeholder).fill(prompt); await p.waitForTimeout(500);
  };
  const costText = async () => {
    const loc = f.locator('.canvas-node-generate-cost').last();
    for (let i = 0; i < 40; i++) { if (await loc.count()) { const t = (await loc.innerText()).trim(); if (/\d/.test(t)) return t; } await p.waitForTimeout(500); }
    return '';
  };
  const topBalance = async () => (await f.getByRole('button', { name: '打开积分中心' }).innerText()).trim();

  // 1. 顶栏余额 = 花花账本
  const l0 = snapshot(await ledger(token));
  await p.waitForTimeout(1500);
  const bal0 = await topBalance();
  await shot('01-balance-before');
  check(Number(bal0.replace(/,/g, '')) === pts(l0.avail), `画布顶栏积分 = 花花账本余额（${bal0} / ${pts(l0.avail)}）`);

  // 2. 花花积分弹窗（余额、近期记录、去充值；没有兑换码）
  await f.getByRole('button', { name: '打开积分中心' }).click(); await p.waitForTimeout(1500);
  await f.getByTestId('huahua-wallet').waitFor({ timeout: 15000 });
  const walletAvail = (await f.getByTestId('huahua-wallet-available').innerText()).trim();
  await shot('02-wallet-before');
  check(Number(walletAvail.replace(/,/g, '')) === pts(l0.avail), `花花积分弹窗余额 = 花花账本（${walletAvail}）`);
  check(!(await f.getByText('兑换码', { exact: false }).count()) && !(await f.getByText('签到').count()), '花花积分弹窗里没有上游兑换码、签到');
  const redeem = await f.evaluate(async () => (await fetch('/yingce-canvas/api/wallet/redeem', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"code":"x"}' })).status);
  check(redeem === 403, `上游兑换码接口已关闭（HTTP ${redeem}）`);
  await p.keyboard.press('Escape'); await p.waitForTimeout(500);

  // 3. 图片：报价 → 生成 → 余额减少
  await addNode('图片', '描述要生成的图片内容', 'HC-06 联调：一只橘猫坐在窗台，水彩风格');
  const imgCost = await costText();
  const est = await api('/api/v1/yingce/pricing/estimate', { token, method: 'POST', body: { nodeKind: 'image', selectedModel: 'gpt-image-1', prompt: 'HC-06 联调：一只橘猫坐在窗台，水彩风格', imageCount: 1 } });
  const estPts = est.json.quote.payablePoints;
  await shot('03-image-quote');
  check(imgCost.includes(String(estPts)), `生成前报价显示花花积分：「${imgCost}」，/pricing/estimate = ${estPts}`);
  const before1 = snapshot(await ledger(token));
  await f.getByRole('button', { name: /生成$/ }).last().evaluate((b) => b.click());
  const after1 = await waitSettled(token, before1, 1);
  await p.waitForTimeout(4000);
  await shot('04-image-generated');
  const settle1 = after1.fresh.find((x) => x.type === 'settle');
  check(!after1.timeout && settle1 && before1.avail - after1.avail === est.json.quote.payableMicros, `图片生成完成，余额 ${pts(before1.avail)} → ${pts(after1.avail)}，扣 ${pts(before1.avail - after1.avail)} = 报价 ${estPts}`);
  const reserves1 = after1.ledgers.filter((x) => x.type === 'reserve' && !before1.ids.has(x.id));
  check(reserves1.length === 1 && after1.fresh.length === 1, `一次生成只冻结一次、结算一次（reserve ${reserves1.length}，settle/refund ${after1.fresh.length}）`);
  let imgShown = false;
  for (let i = 0; i < 40 && !imgShown; i++) {
    imgShown = await f.evaluate(() => [...document.querySelectorAll('[data-node-kind="image"] img')].some((i) => i.naturalWidth > 0));
    if (!imgShown) await p.waitForTimeout(1000);
  }
  await shot('04b-image-result');
  check(imgShown, '图片节点显示生成结果');
  // 顶栏余额刷新、积分弹窗出现这次消耗
  await p.waitForTimeout(1500);
  await f.getByRole('button', { name: '打开积分中心' }).click(); await f.getByTestId('huahua-wallet').waitFor();
  await p.waitForTimeout(1500);
  const entries = await f.getByTestId('huahua-wallet-entries').innerText();
  await shot('05-wallet-after-image');
  check(entries.includes('生成消耗') && entries.includes(`-${estPts}`), `花花积分弹窗里有这次「生成消耗 -${estPts}」`);
  await p.keyboard.press('Escape'); await p.waitForTimeout(500);

  // 4. 失败退回：站长临时加一条不可达的图片上游（官方网关优先走真实上游），生成失败 → 冻结退回
  const bad = await api('/api/v1/portal/admin/yingce/channels', { token: atoken, method: 'POST', body: { scope: 'system', name: 'HC-06 失败演练上游', providerId: 'openai-image', baseUrl: 'http://127.0.0.1:9', executionMode: 'upstream', enabled: true, models: ['gpt-image-1'], defaultModel: 'gpt-image-1', credentials: { apiKey: 'sk-hc06-unreachable-key' } } });
  const badId = bad.json && (bad.json.channel?.id || bad.json.id);
  check(bad.status === 200 && badId, `站长添加不可达的演练上游（${badId}）`);
  await addNode('图片', '描述要生成的图片内容', 'HC-06 联调：失败退回');
  await p.waitForTimeout(1500);
  const before2 = snapshot(await ledger(token));
  await f.getByRole('button', { name: /生成$/ }).last().evaluate((b) => b.click());
  const after2 = await waitSettled(token, before2, 1);
  await p.waitForTimeout(3000);
  await shot('06-image-failed-refunded');
  const refund2 = after2.fresh.find((x) => x.type === 'refund');
  const reserve2 = after2.ledgers.find((x) => x.type === 'reserve' && !before2.ids.has(x.id));
  check(refund2 && reserve2 && after2.avail === before2.avail && after2.reserved === 0, `上游失败：冻结 ${reserve2 ? pts(-reserve2.deltaMicros) : '?'} 后全额退回，余额仍为 ${pts(after2.avail)}`);
  await api('/api/v1/portal/admin/yingce/channels/delete', { token: atoken, method: 'POST', body: { channelId: badId } });
  await f.getByRole('button', { name: '打开积分中心' }).click(); await f.getByTestId('huahua-wallet').waitFor(); await p.waitForTimeout(1500);
  await shot('07-wallet-refund');
  check((await f.getByTestId('huahua-wallet-entries').innerText()).includes('失败退回'), '花花积分弹窗里有「失败退回」');
  await p.keyboard.press('Escape'); await p.waitForTimeout(500);

  // 5. 视频：报价 → 提交 → 网关 GET /v1/videos/{id} 轮询 → 出结果 → 扣费 = 报价
  await addNode('视频', '描述要生成的视频内容', 'HC-06 联调：雨夜霓虹街头追车');
  const vidCost = await costText();
  const vest = await api('/api/v1/yingce/pricing/estimate', { token, method: 'POST', body: { nodeKind: 'video', selectedModel: 'doubao-seedance-2.0', durationSec: 6, resolution: '720p', prompt: 'x' } });
  await shot('08-video-quote');
  check(vidCost.includes(String(vest.json.quote.payablePoints)), `视频报价「${vidCost}」= 5 秒基准 × 6/5 = ${vest.json.quote.payablePoints}`);
  const before3 = snapshot(await ledger(token));
  await f.getByRole('button', { name: /生成$/ }).last().evaluate((b) => b.click());
  const after3 = await waitSettled(token, before3, 1, 150000);
  let videoReady = false;
  for (let i = 0; i < 60 && !videoReady; i++) {
    videoReady = await f.evaluate(() => [...document.querySelectorAll('[data-node-kind="video"]')].some((n) => /点击播放视频/.test(n.innerText) || [...n.querySelectorAll('video')].some((v) => v.currentSrc || v.src) || [...n.querySelectorAll('img')].some((i) => i.naturalWidth > 0)));
    if (!videoReady) await p.waitForTimeout(1000);
  }
  await shot('09-video-generated');
  check(after3.fresh.some((x) => x.type === 'settle') && before3.avail - after3.avail === vest.json.quote.payableMicros, `视频生成完成，扣 ${pts(before3.avail - after3.avail)} = 报价 ${vest.json.quote.payablePoints}`);
  check(videoReady, '视频节点显示生成结果');

  // 6. 余额不足：站长把 gpt-image-1 单价调到 500，报价超过余额
  const price = await api('/api/v1/portal/admin/yingce/canvas-models/price', { token: atoken, method: 'POST', body: { modelKey: 'gpt-image-1', basePoints: 500 } });
  check(price.status === 200, '站长把 gpt-image-1 单价改为 500（模拟余额不足）');
  await confirmPrice(p, f, 15000);
  await p.waitForTimeout(1000);
  await addNode('图片', '描述要生成的图片内容', 'HC-06 联调：余额不足');
  let shortfall = false;
  for (let i = 0; i < 30 && !shortfall; i++) { shortfall = (await f.getByTestId('huahua-quote-shortfall').count()) > 0; if (!shortfall) await p.waitForTimeout(500); }
  await shot('10-insufficient-quote');
  check(shortfall, '报价超过余额时生成按钮旁显示「积分不足 · 去充值」');
  const before4 = snapshot(await ledger(token));
  await f.getByRole('button', { name: /生成$/ }).last().evaluate((b) => b.click());
  await f.getByTestId('huahua-insufficient-message').waitFor({ timeout: 15000 }).catch(() => undefined);
  const msg = (await f.getByTestId('huahua-insufficient-message').count()) ? await f.getByTestId('huahua-insufficient-message').innerText() : '';
  await shot('11-insufficient-dialog');
  check(/花花积分不足/.test(msg) && /充值中心/.test(msg), `点生成被拦下，弹出中文提示：「${msg}」`);
  const after4 = await ledger(token);
  check(after4.avail === before4.avail && after4.ledgers.length === before4.ledgers.length, '余额不足时没有冻结、没有扣费');
  await f.locator('.ant-modal-footer').getByRole('button', { name: '去充值' }).click();
  await p.waitForTimeout(2500);
  await shot('12-recharge-center');
  check(/recharge-center/.test(p.url()), `「去充值」打开工具箱充值中心（${p.url()}）`);
  await api('/api/v1/portal/admin/yingce/canvas-models/price', { token: atoken, method: 'POST', body: { modelKey: 'gpt-image-1', basePoints: 6 } });

  // 7. 引擎不重复扣费：引擎内上游积分关闭，引擎库里没有计费单
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  f = await waitCanvas(p);
  const feats = await f.evaluate(async () => (await (await fetch('/yingce-canvas/api/features')).json()).data);
  log('引擎 /api/features creditsEnabled =', feats.creditsEnabled ?? feats.features?.creditsEnabled);

  log('pageErrors', JSON.stringify(pageErrors.slice(0, 5)));
  await browser.close();
})().catch((e) => { console.error('FATAL', e); process.exit(2); });
