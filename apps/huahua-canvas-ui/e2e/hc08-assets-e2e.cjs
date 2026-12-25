#!/usr/bin/env node
// 花花画布 HC-08 素材互通端到端（Playwright，Linux 真跑）：
//   1. 工具箱素材库放一张图（工具箱自己的上传接口），在「资产与 Skill 库」里看到它；
//   2. 画布素材选择器 →「花花素材库」→ 我的 / 图片 / 搜索 → 选中插入画布；
//   3. 画布里用图片模型生成一张图；
//   4. 生成结果右键「存到花花素材库」→ 工具箱「资产与 Skill 库」里看到它（带来源画布与模型）。
// 环境与 scripts/huahua-canvas-e2e.cjs 相同（core-engine 本机模式 + yingce-engine + 新画布前端），
// 账号 huahua_e2e / E2e-pass-2026（花花测试员）。
// 用法：BASE=http://127.0.0.1:18790 node apps/huahua-canvas-ui/e2e/hc08-assets-e2e.cjs <截图目录>
const { chromium } = require('playwright');
const zlib = require('zlib');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
const OUT = process.argv[2] || '.';
const USER = { u: 'huahua_e2e', p: 'E2e-pass-2026', disp: '花花测试员' };
const STAMP = Date.now().toString(36);
const SEED_NAME = `HC08 女主定妆 ${STAMP}`;
const log = (...a) => console.log(...a);
const shot = async (p, name) => { await p.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };
function check(cond, msg) { if (!cond) { log('❌', msg); process.exitCode = 1; } else log('✅', msg); return cond; }

// 一张 384x512 的渐变 PNG（不依赖外部文件）
function makePNG(w, h) {
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) {
    raw[y * (w * 3 + 1)] = 0;
    for (let x = 0; x < w; x++) {
      const o = y * (w * 3 + 1) + 1 + x * 3;
      const inCircle = (x - w / 2) ** 2 + (y - h / 2.4) ** 2 < (w / 4) ** 2;
      raw[o] = inCircle ? 250 : 40 + (x * 160) / w; raw[o + 1] = inCircle ? 200 : 80 + (y * 120) / h; raw[o + 2] = inCircle ? 90 : 200;
    }
  }
  const crcTable = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
  const crc = (buf) => { let c = 0xffffffff; for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };
  const chunk = (type, data) => { const len = Buffer.alloc(4); len.writeUInt32BE(data.length); const td = Buffer.concat([Buffer.from(type), data]); const c = Buffer.alloc(4); c.writeUInt32BE(crc(td)); return Buffer.concat([len, td, c]); };
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 2;
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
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
async function openSkillHub(p, query) {
  await p.mouse.click(5, 5);
  await p.getByText('资产与 Skill', { exact: true }).first().click(); await p.waitForTimeout(3000);
  // 工具箱的「资产与 Skill 库」切走再回来时保留旧列表，点「刷新」重新读取
  const refresh = p.getByRole('button', { name: /刷新/ }).first();
  if (await refresh.count()) { await refresh.click(); await p.waitForTimeout(1500); }
  const search = p.locator('input[placeholder*="搜索"]:visible').first();
  if (query && await search.count()) { await search.fill(query); await p.waitForTimeout(1500); }
}

module.exports = { makePNG };
if (require.main !== module) return;

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: 'zh-CN' });
  const p = await ctx.newPage();
  const pageErrors = []; p.on('pageerror', e => pageErrors.push(e.message));
  const tok = await apiLogin();

  // ── 1. 工具箱素材库放一张图（工具箱自己的上传接口：/api/v1/assets/upload，仅自己可见）
  const form = new FormData();
  form.append('kind', 'image'); form.append('name', SEED_NAME); form.append('category', '角色设定'); form.append('visibility', 'local');
  form.append('prompt', '古风少女，三视图，暖色调'); form.append('tags', 'HC08');
  form.append('file', new Blob([makePNG(384, 512)], { type: 'image/png' }), 'hc08-seed.png');
  const up = await fetch(BASE + '/api/v1/assets/upload', { method: 'POST', headers: { Authorization: 'Bearer ' + tok }, body: form });
  const upJson = await up.json();
  check(up.status === 201 && upJson.asset?.id, `工具箱素材库上传成功：${upJson.asset?.id} ${upJson.asset?.name}`);

  await login(p);
  await openSkillHub(p, SEED_NAME);
  await shot(p, 'hc08-01-toolbox-library-seed');
  check((await p.getByText(SEED_NAME).count()) > 0, '工具箱「资产与 Skill 库」里能看到这张图');

  // ── 2. 打开画布 → 新建画布 → 素材选择器 → 花花素材库
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  let f = await waitCanvas(p);
  await f.getByRole('button', { name: '打开画布菜单' }).click(); await p.waitForTimeout(400);
  await f.getByText('新建画布', { exact: true }).click(); await p.waitForTimeout(2500);
  const fe = await (await f.frameElement()).boundingBox();
  const vp = await (await f.$('[data-canvas-viewport]')).boundingBox();
  const blankCard = f.getByText('空白画布', { exact: true });
  if (await blankCard.count()) { await blankCard.first().click(); await p.waitForTimeout(1200); }
  await p.mouse.click(vp.x + vp.width - 160, vp.y + 220, { button: 'right' }); await p.waitForTimeout(800);
  await f.getByText('从素材库插入', { exact: true }).click(); await p.waitForTimeout(1500);
  const tab = f.locator('[data-huahua-asset-source]');
  check(await tab.count() > 0, '素材选择器里有「花花素材库」来源');
  await tab.click(); await p.waitForTimeout(1500);
  await shot(p, 'hc08-02a-picker-huahua-all');
  await f.getByRole('button', { name: /^我的/ }).click(); await p.waitForTimeout(800);
  await f.getByRole('button', { name: /^图片$/ }).first().click(); await p.waitForTimeout(800);
  await f.locator('.asset-picker-search input').fill(SEED_NAME); await p.waitForTimeout(1500);
  const card = f.locator('.asset-picker-card', { hasText: SEED_NAME });
  check(await card.count() === 1, `我的 + 图片 + 搜索「${SEED_NAME}」找到工具箱里放的图`);
  await card.locator('button').first().click(); await p.waitForTimeout(500);
  await shot(p, 'hc08-02b-picker-huahua-selected');
  await f.getByRole('button', { name: /插入/ }).last().click();
  await p.waitForTimeout(4000);
  await shot(p, 'hc08-02c-inserted-into-canvas');
  const canvasId = f.url().split('/canvas/')[1].split('?')[0];
  const nodes1 = await f.evaluate(() => [...document.querySelectorAll('[data-node-id]')].map(n => ({ id: n.getAttribute('data-node-id'), kind: n.getAttribute('data-node-kind'), text: n.innerText.slice(0, 60) })));
  log('画布', canvasId, JSON.stringify(nodes1));
  check(nodes1.some(n => n.kind === 'image'), '画布里多了一个图片节点');
  const imgOk = await f.evaluate(() => { const im = document.querySelector('[data-node-kind="image"] img'); return im ? { src: im.getAttribute('src'), w: im.naturalWidth } : null; });
  log('插入节点图片', JSON.stringify(imgOk));
  check(imgOk && imgOk.w > 0 && !/hh-assets/.test(imgOk.src || ''), '插入的图片已复制成画布自己的资源并正常显示');

  // ── 3. 画布里生成一张图：新建图片节点 → 写提示词 → 生成
  await p.keyboard.press('Escape');
  const blank = async () => { await p.mouse.click(vp.x + 260, vp.y + vp.height - 260); await p.waitForTimeout(400); };
  const idsBefore = await f.evaluate(() => [...document.querySelectorAll('[data-node-id]')].map(n => n.getAttribute('data-node-id')));
  await blank();
  await f.getByRole('button', { name: '添加节点' }).click(); await p.waitForTimeout(600);
  await f.getByText('图片', { exact: true }).last().click(); await p.waitForTimeout(1500);
  const promptBox = f.getByPlaceholder('描述要生成的图片内容');
  await promptBox.click(); await promptBox.fill('一只橘色花花小猫坐在月亮上，绘本风'); await p.waitForTimeout(600);
  const nodesNow = await f.evaluate(() => [...document.querySelectorAll('[data-node-id]')].map(n => ({ id: n.getAttribute('data-node-id'), kind: n.getAttribute('data-node-kind') })));
  const genNodeId = (nodesNow.find(n => n.kind === 'image' && !idsBefore.includes(n.id)) || {}).id;
  const modelLabel = (await f.getByRole('button', { name: '选择模型' }).innerText()).trim();
  log('生成节点', genNodeId, '模型', modelLabel);
  await f.getByRole('button', { name: /^图像设置/ }).evaluate(b => b.click()); await p.waitForTimeout(800);
  // 「自动尺寸」时网关模型没有像素尺寸映射会直接失败（见报告），这里选明确的 1024×1024。
  const picked = await f.evaluate(() => { const b = [...document.querySelectorAll('button')].find(x => x.offsetParent && x.textContent.replace(/\s/g, '') === '1024x1024'); if (b) b.click(); return Boolean(b); });
  log('选择 1024×1024：', picked);
  const settingsLabel = await f.getByRole('button', { name: /^图像设置/ }).getAttribute('aria-label');
  log('图像设置', settingsLabel);
  if (process.env.STOP) { await shot(p, 'debug-settings'); process.exit(0); }
  await f.locator('button.canvas-node-generate-button').first().evaluate(b => b.click());
  let gen = null;
  for (let i = 0; i < 90 && !(gen && gen.w > 0); i++) {
    await p.waitForTimeout(1000);
    gen = await f.evaluate((id) => { const im = document.querySelector(`[data-node-id="${id}"] img`); return im ? { src: im.getAttribute('src'), w: im.naturalWidth, h: im.naturalHeight } : null; }, genNodeId);
  }
  await p.keyboard.press('Escape'); await p.waitForTimeout(500);
  await shot(p, 'hc08-03-canvas-generated');
  log('生成结果', JSON.stringify(gen));
  check(gen && gen.w > 0, `画布用「${modelLabel}」生成了一张图（${gen && gen.w}×${gen && gen.h}）`);
  const genMeta = await f.evaluate(async ({ id, cid }) => { const j = await (await fetch(`/yingce-canvas/api/canvas-projects/${cid}`)).json(); const n = (j.data?.project?.nodes || []).find(x => x.id === id); return n ? { title: n.title, model: n.metadata?.model, produced: n.metadata?.producedModel, prompt: n.metadata?.prompt, storageKey: n.metadata?.storageKey } : null; }, { id: genNodeId, cid: canvasId });
  log('生成节点元数据', JSON.stringify(genMeta));

  // ── 4. 生成结果右键「存到花花素材库」→ 工具箱里看到
  const gb = await f.$eval(`[data-node-id="${genNodeId}"]`, n => n.getBoundingClientRect().toJSON());
  await p.mouse.click(fe.x + gb.x + gb.width / 2, fe.y + gb.y + gb.height / 2, { button: 'right' }); await p.waitForTimeout(800);
  await shot(p, 'hc08-04a-context-menu-save');
  await f.getByRole('button', { name: /存到花花素材库/ }).click();
  await f.getByText(/已存到花花素材库/).first().waitFor({ timeout: 30000 });
  await shot(p, 'hc08-04b-saved-toast');
  const saved = (await toolboxAssets(tok, '')).filter(a => a.source?.app === 'huahua-canvas' && a.source?.nodeId === genNodeId);
  log('工具箱素材库里的存回结果', JSON.stringify(saved.map(a => ({ id: a.id, name: a.name, kind: a.kind, visibility: a.visibility, source: a.source, recommendedModel: a.recommendedModel, prompt: a.prompt, w: a.width, h: a.height }))));
  check(saved.length === 1 && saved[0].source.canvasId === canvasId && saved[0].source.model === 'gpt-image-1' && saved[0].kind === 'image', '工具箱素材库接口里有这张生成图，带来源画布、节点与模型');
  const savedName = saved[0]?.name || '';

  // 刷新画布：插入的素材图和生成图都还能显示（都已是画布自己的资源）
  await f.evaluate(() => location.reload()); await p.waitForTimeout(1000);
  f = await waitCanvas(p); await p.waitForTimeout(4000);
  const afterReload = await f.evaluate(() => [...document.querySelectorAll('[data-node-id][data-node-kind="image"]')].map(n => { const im = n.querySelector('img'); return { id: n.getAttribute('data-node-id'), w: im ? im.naturalWidth : 0 }; }));
  await shot(p, 'hc08-05-after-reload');
  log('刷新后图片节点', JSON.stringify(afterReload));
  check(afterReload.length >= 2 && afterReload.every(n => n.w > 0), '刷新后插入的素材图和生成图都正常显示');
  await openSkillHub(p, savedName);
  await p.waitForTimeout(1500);
  await shot(p, 'hc08-04c-toolbox-library-saved');
  check((await p.getByText(savedName).count()) > 0, `工具箱「资产与 Skill 库」里看到「${savedName}」`);

  log('pageErrors', JSON.stringify(pageErrors.slice(0, 5)));
  await browser.close();
})().catch(e => { console.error('FATAL', e); process.exit(2); });
