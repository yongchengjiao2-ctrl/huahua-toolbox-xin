#!/usr/bin/env node
// 花花画布 HC-09b 端到端（Playwright，Linux 真跑）：HC-08 的两条跟进。
//   1. 工具箱「资产与 Skill 库」认识 video 素材：左栏「视频素材」、卡片显示视频首帧封面（不是坏图）、悬停预览、全屏播放、详情页播放器；
//   2. 画布「存到花花素材库」后，开着的工具箱页面自动刷新（不点「刷新」就出现新素材）。
//      画布开在独立大窗（第二个窗口），工具箱窗口一直停在「视频素材」页，验证跨窗口的 BroadcastChannel 通知。
// 环境与 scripts/huahua-canvas-e2e.cjs 相同（core-engine 本机模式 + yingce-engine + 新画布前端 + 工具箱前端），
// 账号 huahua_e2e / E2e-pass-2026（花花测试员）。需要 ffmpeg（生成一段 VP9 测试视频；Playwright 的 Chromium 不解 H.264）。
// 用法：BASE=http://127.0.0.1:18790 node scripts/huahua-canvas-hc09b-e2e.cjs <截图目录>
const { chromium } = require('playwright');
const { execFileSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
const OUT = process.argv[2] || '.';
const USER = { u: 'huahua_e2e', p: 'E2e-pass-2026' };
const STAMP = Date.now().toString(36);
const SEED_NAME = `HC09b 片头 ${STAMP}`;
const log = (...a) => console.log(...a);
const shot = async (p, name) => { await p.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };
function check(cond, msg) { if (!cond) { log('❌', msg); process.exitCode = 1; } else log('✅', msg); return cond; }

function makeVideo() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'hc09b-'));
  const file = path.join(dir, 'hc09b-seed.webm');
  execFileSync('ffmpeg', ['-v', 'error', '-f', 'lavfi', '-i', 'testsrc2=size=640x360:rate=24:duration=3', '-c:v', 'libvpx-vp9', '-b:v', '400k', '-pix_fmt', 'yuv420p', '-an', '-y', file]);
  return fs.readFileSync(file);
}
async function apiLogin() {
  const res = await fetch(BASE + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ username: USER.u, password: USER.p, account: USER.u }) });
  const j = await res.json();
  const tok = j.accessToken || j.token;
  if (!tok) throw new Error('login failed ' + JSON.stringify(j).slice(0, 200));
  return tok;
}
async function toolboxAssets(tok, q) {
  const res = await fetch(BASE + '/api/v1/assets?q=' + encodeURIComponent(q), { headers: { Authorization: 'Bearer ' + tok } });
  return (await res.json()).items || [];
}
async function login(p) {
  await p.addInitScript(() => { try { localStorage.setItem('huahua_onboarding_v694_interactive', '1'); } catch {} });
  await p.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await p.waitForTimeout(2500);
  const esc = p.getByText('ESC 直达登录');
  if (await esc.count()) await esc.click();
  await p.getByPlaceholder('请输入邮箱或用户名').fill(USER.u);
  await p.getByPlaceholder('请输入密码').fill(USER.p);
  await p.getByRole('button', { name: '登录', exact: true }).click();
  await p.waitForTimeout(6000);
}
function canvasFrame(p) { return p.frames().find(f => f.url().includes('/yingce-canvas/')); }
async function waitCanvas(p) {
  let f; for (let i = 0; i < 120 && !(f = canvasFrame(p)); i++) await p.waitForTimeout(500);
  await f.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 60000 });
  await p.waitForTimeout(800);
  return f;
}
// 卡片里的 <video>：已解出首帧（readyState>=2 且有画面尺寸）才算封面正常
const videoCards = (p, name) => p.evaluate((name) => [...document.querySelectorAll('article')].filter(a => a.innerText.includes(name)).map(a => {
  const v = a.querySelector('video'); const im = a.querySelector('img');
  return { video: !!v, ready: v ? v.readyState : -1, w: v ? v.videoWidth : 0, paused: v ? v.paused : null, brokenImg: !!(im && im.complete && im.naturalWidth === 0) };
}), name);

let lastPage = null;
(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: 'zh-CN' });
  const p = await ctx.newPage(); lastPage = p;
  const pageErrors = []; p.on('pageerror', e => pageErrors.push(e.message));
  const tok = await apiLogin();

  // ── 1. 工具箱素材库放一段视频（工具箱自己的上传接口，仅自己可见）
  const form = new FormData();
  form.append('kind', 'video'); form.append('name', SEED_NAME); form.append('category', '视频片段'); form.append('visibility', 'local');
  form.append('description', 'HC-09b 测试视频（ffmpeg testsrc2，3 秒）'); form.append('tags', 'HC09b');
  form.append('file', new Blob([makeVideo()], { type: 'video/webm' }), 'hc09b-seed.webm');
  const up = await fetch(BASE + '/api/v1/assets/upload', { method: 'POST', headers: { Authorization: 'Bearer ' + tok }, body: form });
  const upJson = await up.json();
  check(up.status === 201 && upJson.asset?.kind === 'video', `工具箱素材库上传视频成功：${upJson.asset?.id} kind=${upJson.asset?.kind} ${upJson.asset?.durationSec || ''}s`);

  await login(p);
  // 登录后直接打开「资产与 Skill 库」（tool=skill-hub），不依赖侧栏是否展开
  await p.goto(BASE + '/?tool=skill-hub', { waitUntil: 'domcontentloaded' });
  await p.getByRole('button', { name: /视频素材/ }).first().waitFor({ timeout: 60000 }); await p.waitForTimeout(1500);
  const rail = p.getByRole('button', { name: /视频素材/ }).first();
  check(await rail.count() > 0, '左栏有「视频素材」');
  await rail.click(); await p.waitForTimeout(2500);
  let cards = await videoCards(p, SEED_NAME);
  log('视频卡片', JSON.stringify(cards));
  check(cards.length === 1 && cards[0].video && cards[0].ready >= 2 && cards[0].w > 0 && !cards[0].brokenImg, '视频卡片用 <video> 显示首帧封面，不是坏图');
  check((await p.locator('article', { hasText: SEED_NAME }).getByText('视频', { exact: true }).count()) > 0, '卡片类型标为「视频」');
  const onlyVideos = await p.evaluate(() => [...document.querySelectorAll('article')].every(a => !!a.querySelector('video')));
  check(onlyVideos, '「视频素材」页只列视频（不混入 Skill、图片、声音）');
  await shot(p, 'hc09b-01-toolbox-video-card');

  const card = p.locator('article', { hasText: SEED_NAME }).first();
  await card.locator('video').hover(); await p.waitForTimeout(1200);
  cards = await videoCards(p, SEED_NAME);
  check(cards[0] && cards[0].paused === false, '鼠标悬停在卡片上静音预览播放');
  await shot(p, 'hc09b-02-video-card-hover-preview');
  await p.mouse.move(5, 400);

  await card.getByRole('button', { name: /播放/ }).click(); await p.waitForTimeout(1500);
  const lb = await p.evaluate(() => { const v = [...document.querySelectorAll('video[controls]')].find(x => x.offsetParent); return v ? { w: v.videoWidth, t: v.currentTime, paused: v.paused } : null; });
  log('全屏播放', JSON.stringify(lb));
  check(lb && lb.w > 0 && lb.t > 0, '全屏播放视频（带控制条，已在播放）');
  await shot(p, 'hc09b-03-video-lightbox');
  await p.locator('[class*="lightboxBackdrop"]').click({ position: { x: 8, y: 8 } }); await p.waitForTimeout(600);

  await card.getByRole('button', { name: SEED_NAME }).click(); await p.waitForTimeout(1500);
  const det = await p.evaluate(() => { const v = [...document.querySelectorAll('video[controls]')].find(x => x.offsetParent); return v ? { w: v.videoWidth, ready: v.readyState } : null; });
  log('详情页播放器', JSON.stringify(det));
  check(det && det.w > 0, '素材详情里是视频播放器');
  check((await p.getByText('视频素材', { exact: true }).count()) > 0, '详情里类型为「视频素材」');
  await shot(p, 'hc09b-04-video-detail');
  await p.keyboard.press('Escape'); await p.waitForTimeout(800);

  // ── 2. 画布开在独立大窗：花花素材库 → 视频 → 插入 → 右键「存到花花素材库」
  let assetListCalls = 0;
  p.on('request', r => { if (/\/api\/v1\/assets(\?|$)/.test(r.url())) assetListCalls++; });
  const s = await ctx.newPage();
  s.on('pageerror', e => pageErrors.push('standalone: ' + e.message));
  await s.goto(BASE + '/canvas/?standaloneCanvas=1&yingceOnly=1', { waitUntil: 'domcontentloaded' });
  const f = await waitCanvas(s); await s.waitForTimeout(1500);
  await f.getByRole('button', { name: '打开画布菜单' }).click(); await s.waitForTimeout(400);
  await f.getByText('新建画布', { exact: true }).click(); await s.waitForTimeout(2500);
  const blankCard = f.getByText('空白画布', { exact: true });
  if (await blankCard.count()) { await blankCard.first().click(); await s.waitForTimeout(1200); }
  const fe = await (await f.frameElement()).boundingBox();
  const vp = await (await f.$('[data-canvas-viewport]')).boundingBox();
  await s.mouse.click(fe.x + vp.x + vp.width / 2, fe.y + vp.y + 220, { button: 'right' }); await s.waitForTimeout(800);
  await f.getByText('从素材库插入', { exact: true }).click(); await s.waitForTimeout(1500);
  await f.locator('[data-huahua-asset-source]').click(); await s.waitForTimeout(1500);
  await f.getByRole('button', { name: /^我的/ }).click(); await s.waitForTimeout(800);
  await f.getByRole('button', { name: /^视频$/ }).first().click(); await s.waitForTimeout(800);
  await f.locator('.asset-picker-search input').fill(SEED_NAME); await s.waitForTimeout(1500);
  const pick = f.locator('.asset-picker-card', { hasText: SEED_NAME });
  check(await pick.count() === 1, `画布素材选择器「我的 + 视频」找到「${SEED_NAME}」`);
  await pick.locator('button').first().click(); await s.waitForTimeout(500);
  await f.getByRole('button', { name: /插入/ }).last().click();
  // 等节点真正插入，并且入场动画、镜头移动都停下来再取位置；固定等几秒在慢机器上会点空
  await f.locator('[data-node-kind="video"]').first().waitFor({ timeout: 60000 }).catch(() => {});
  for (let last = '', same = 0, i = 0; same < 4 && i < 60; i++) { const now = await f.evaluate(() => JSON.stringify(document.querySelector('[data-node-kind="video"]')?.getBoundingClientRect())); same = now === last ? same + 1 : 0; last = now; await s.waitForTimeout(250); }
  const vnode = await f.evaluate(() => { const n = document.querySelector('[data-node-kind="video"]'); return n ? { id: n.getAttribute('data-node-id'), r: n.getBoundingClientRect().toJSON() } : null; });
  check(!!vnode, '画布里插入了视频节点');
  await s.keyboard.press('Escape'); await s.waitForTimeout(400);
  await s.mouse.click(fe.x + vnode.r.x + vnode.r.width / 2, fe.y + vnode.r.y + vnode.r.height / 2, { button: 'right' }); await s.waitForTimeout(800);
  const callsBeforeSave = assetListCalls;
  await f.getByRole('button', { name: /存到花花素材库/ }).click();
  await f.getByText(/已存到花花素材库/).first().waitFor({ timeout: 30000 });
  await shot(s, 'hc09b-05-standalone-canvas-saved-video');
  const saved = (await toolboxAssets(tok, SEED_NAME)).filter(a => a.source?.app === 'huahua-canvas' && a.source?.nodeId === vnode.id);
  check(saved.length === 1 && saved[0].kind === 'video', `素材库接口里有存回的视频（kind=${saved[0]?.kind}，来源节点 ${vnode.id}）`);

  // ── 3. 工具箱窗口没有任何操作（不点刷新、不切页），新素材自动出现
  let n = 0;
  for (let i = 0; i < 20 && n < 2; i++) { await p.waitForTimeout(500); n = (await videoCards(p, SEED_NAME)).length; }
  log('工具箱窗口自动重新读取素材列表次数', assetListCalls - callsBeforeSave, '同名视频卡片', n);
  check(assetListCalls - callsBeforeSave >= 1, '工具箱收到 huahua:assets-changed 后自动重新读取素材列表');
  check(n === 2, '工具箱「视频素材」里不用刷新就多了画布存回的视频（共 2 张卡片）');
  await p.bringToFront(); await p.waitForTimeout(800);
  cards = await videoCards(p, SEED_NAME);
  check(cards.every(c => c.video && c.w > 0 && !c.brokenImg), '两张视频卡片封面都正常');
  await shot(p, 'hc09b-06-toolbox-auto-refreshed');

  log('pageErrors', JSON.stringify(pageErrors.slice(0, 5)));
  await browser.close();
})().catch(async e => {
  console.error('FATAL', String(e).split('\n')[0]);
  if (lastPage) await lastPage.screenshot({ path: `${OUT}/fatal.png` }).catch(() => {});
  process.exit(2);
});
