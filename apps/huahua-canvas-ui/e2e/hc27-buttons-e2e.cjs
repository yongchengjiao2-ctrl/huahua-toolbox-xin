#!/usr/bin/env node
// HC-27：工具箱里所有「入画布 / 打开画布」按钮逐个点一遍，核对内容真的进了画布（读服务端保存的画布）。
// 用法：BASE=http://127.0.0.1:18790 node apps/huahua-canvas-ui/e2e/hc27-buttons-e2e.cjs <截图目录> [assets|skills|entries|privacy]
const L = require('./hc27-lib.cjs');
const PART = process.argv[3] || 'all';
const STAMP = Date.now().toString(36);
const SKILL = `HC27 分镜技能 ${STAMP}`;
const errors = [];
const DEAD = /暂不支持|即将开放|敬请期待/;

async function session(browser, account = L.USER) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: 'zh-CN' });
  const p = await ctx.newPage();
  p.on('pageerror', (e) => errors.push(e.message));
  await L.loginUI(p, account);
  return p;
}
async function hub(p, query, view = '卡片视图') {
  await p.mouse.move(700, 5);
  await p.getByText('资产与 Skill', { exact: true }).first().click();
  const search = p.locator('input[placeholder*="搜索"]:visible').first();
  await search.waitFor(); await search.fill(query);
  await p.getByRole('button', { name: '刷新' }).first().click();
  await p.getByRole('button', { name: view }).click();
  await p.getByText(query).first().waitFor({ timeout: 15000 }); await p.waitForTimeout(700);
  return p.locator('article:visible').filter({ hasText: query }).first();
}
async function clickCanvas(button, label) {
  const text = (await button.innerText()).trim();
  L.check(await button.isEnabled() && !DEAD.test(text), `${label}：「${text}」可以点`);
  await button.click();
}
const nodesOf = (canvas, title) => (canvas?.nodes || []).filter((n) => n.title.includes(title));

async function assets(browser, tok) {
  const names = {};
  for (const kind of ['multi', 'video', 'voice', 'image']) { names[kind] = `HC27 ${kind} ${STAMP}`; names[kind + 'Id'] = (await L.upload(tok, kind, names[kind])).id; }
  const count = async (kind) => (await L.get(tok, `/api/v1/assets/${names[kind + 'Id']}`)).body.asset.importsCount;
  const p = await session(browser);
  let first = '';
  const run = async (kind, type, expected, label, open, target) => {
    const before = await count(kind);
    await open();
    const { f, id } = await L.choose(p, target);
    if (!first) first = id;
    const saved = await L.waitServer(f, id, (c) => nodesOf(c, names[kind]).filter((n) => n.metadata?.storageKey).length >= expected);
    const hit = nodesOf(saved, names[kind]);
    const hitIds = new Set(hit.map((n) => n.id));
    const overlap = hit.some((a) => saved.nodes.some((b) => !hitIds.has(b.id) && a.position.x < b.position.x + b.width && b.position.x < a.position.x + a.width && a.position.y < b.position.y + b.height && b.position.y < a.position.y + a.height));
    L.check(!overlap, `${label}：没有盖住画布里原来的内容`);
    L.check(hit.length >= expected && hit.every((n) => n.type === type && /^resource:/.test(n.metadata?.storageKey || '')), `${label}：服务端画布里有 ${hit.length} 个${type}节点，文件已存成画布自己的资源`);
    await p.waitForTimeout(500);
    L.check((await count(kind)) === before + 1, `${label}：放好以后「入画布」次数 ${before} → ${before + 1}`);
    return { f, id, hit };
  };
  await run('multi', 'image', 2, '素材卡片·图片（两张视图）→ 新画布', async () => {
    const card = await hub(p, names.multi); await L.shot(p, 'btn-01-asset-card');
    await clickCanvas(card.getByRole('button', { name: /^入画布/ }), '素材卡片');
    await (await L.waitFrame(p)).getByTestId('huahua-incoming').waitFor({ timeout: 40000 }); await p.waitForTimeout(800); await L.shot(p, 'btn-02-choose-canvas');
  }, 'new');
  await L.shot(p, 'btn-03-image-inserted');
  const v = await run('video', 'video', 1, '素材卡片·视频 → 正在打开的画布', async () => { const card = await hub(p, names.video); await clickCanvas(card.getByRole('button', { name: /^入画布/ }), '视频卡片'); }, '正在打开的画布');
  L.check(v.id === first, '选「正在打开的画布」没有另外新建');
  await L.shot(p, 'btn-04-video-inserted');
  await run('voice', 'audio', 1, '紧凑列表·声音 → 正在打开的画布', async () => { const row = await hub(p, names.voice, '紧凑列表'); await L.shot(p, 'btn-05-asset-list'); await clickCanvas(row.getByRole('button', { name: /^入画布/ }), '列表行'); }, '正在打开的画布');
  await L.shot(p, 'btn-06-voice-inserted');
  await run('image', 'image', 1, '素材详情 → 新画布', async () => {
    const card = await hub(p, names.image); await card.getByText(names.image).first().click();
    const dialog = p.locator('.hh-sheet').filter({ hasText: names.image }); await dialog.waitFor(); await p.waitForTimeout(500); await L.shot(p, 'btn-07-asset-detail');
    await clickCanvas(dialog.getByRole('button', { name: /^入画布/ }), '素材详情');
  }, 'new');
  const back = await run('image', 'image', 1, '大图预览 → 最近的画布', async () => {
    const card = await hub(p, names.image); await card.getByRole('button', { name: '大图' }).click(); await p.getByRole('button', { name: '关闭预览' }).waitFor(); await L.shot(p, 'btn-08-lightbox');
    await clickCanvas(p.getByRole('button', { name: /^入画布/ }).last(), '大图预览');
  }, names.multi);
  L.check(back.id === first, '选「最近的画布」回到第一张画布');
}

async function skills(browser, tok) {
  const res = await fetch(L.BASE + '/api/v1/skills', { method: 'POST', headers: { 'content-type': 'application/json', Authorization: 'Bearer ' + tok }, body: JSON.stringify({ name: SKILL, kind: 'skill', category: '分镜剧本', purpose: '把剧本拆成分镜', usageGuide: '先读完剧本再拆镜头', promptTemplate: `你是分镜师，暗号 ${STAMP}`, visibility: 'local' }) });
  const id = (await res.json()).skill.id;
  const p = await session(browser);
  const run = async (label, open, name) => {
    await open();
    const { f, id: canvas } = await L.choose(p, 'new');
    const saved = await L.waitServer(f, canvas, (c) => nodesOf(c, '技能 · ').length === 1);
    const node = nodesOf(saved, SKILL)[0];
    L.check(node?.type === 'text' && String(node.metadata?.content).includes(`暗号 ${STAMP}`), `${label}：技能全文已放进画布`);
    const composer = f.locator('.canvas-agent-panel, [data-agent-drag-handle]').first();
    await composer.waitFor();
    const input = f.locator('[contenteditable="true"]:visible').filter({ hasText: '步骤来做' });
    await input.waitFor({ timeout: 10000 }).catch(() => {});
    L.check(await input.count() === 1 && (await input.innerText()).split('请按技能').length === 2 && !(await input.innerText()).includes('@[node:'), `${label}：助手已打开，输入框里引用好了技能「${(await input.innerText().catch(() => '')).replace(/\s+/g, ' ').slice(0, 60)}」`);
    if (name) await L.shot(p, name);
    return { f, node, input };
  };
  let last = await run('技能卡片', async () => { const card = await hub(p, SKILL); await L.shot(p, 'btn-10-skill-card'); await clickCanvas(card.getByRole('button', { name: '入花花画布' }), '技能卡片'); }, 'btn-11-skill-in-agent');
  await run('技能列表', async () => { const row = await hub(p, SKILL, '紧凑列表'); await L.shot(p, 'btn-12-skill-list'); await clickCanvas(row.getByRole('button', { name: '入画布' }), '技能列表'); });
  await run('技能详情', async () => { const card = await hub(p, SKILL); await card.getByText(SKILL).first().click(); const d = p.locator('.hh-sheet').filter({ hasText: SKILL }); await d.waitFor(); await p.waitForTimeout(500); await L.shot(p, 'btn-13-skill-detail'); await clickCanvas(d.getByRole('button', { name: '入花花画布' }), '技能详情'); });
  last = await run('一键导入 AI 工具弹窗', async () => { const card = await hub(p, SKILL); await card.getByRole('button', { name: '一键导入 AI 工具' }).click(); const d = p.getByRole('dialog').filter({ hasText: '一键导入 AI 工具' }); await d.waitFor(); await p.waitForTimeout(800); L.check(!(await d.getByText('本地 Skill 扩展目录').count()), '导入弹窗不再列出旧版画布目录'); await L.shot(p, 'btn-14-skill-ai-dialog'); await clickCanvas(d.getByRole('button', { name: '在花花画布里用' }), '导入弹窗'); });
  L.check((await L.get(tok, `/api/v1/skills/${id}`)).body.skill.importsCount === 4, '技能使用次数记了 4 次');
  // 真的发一条：核对请求里带着技能节点。
  const requests = [];
  p.on('request', (r) => { if (r.method() === 'POST' && /\/api\/.*agent/i.test(r.url())) requests.push(r.postData() || ''); });
  const agent = last.f.getByLabel('Agent 工作台');
  await agent.getByRole('button', { name: /^选择文本模型/ }).click(); await p.waitForTimeout(500);
  await last.f.getByText(/DeepSeek V3/).last().click(); await last.f.getByText('deepseek-v3', { exact: true }).or(last.f.getByText('deepseek-chat', { exact: true })).last().click(); await p.waitForTimeout(300);
  // 点文字末尾，不点引用标签本身（标签不可编辑，点在上面不会有光标）
  const box = await last.input.boundingBox(); await last.input.click({ position: { x: box.width - 12, y: box.height - 10 } }); await p.keyboard.press('Control+End'); await p.keyboard.type('给我三个镜头'); await p.keyboard.press('Enter');
  const carried = () => requests.some((body) => body.includes(last.node.id) && body.includes('给我三个镜头'));
  for (let i = 0; i < 60 && !carried(); i++) await p.waitForTimeout(250);
  L.check(carried(), '发送后，助手请求里带着这个技能节点');
  await last.f.getByText(/演练回复/).first().waitFor({ timeout: 25000 }).catch(() => {});
  L.check(await last.f.getByText(/演练回复/).count() > 0, '助手收到并回复了（内置演练网关，不是真实模型）');
  L.check(!/@\[node/.test(await agent.locator('header').innerText()), '对话标题里没有节点编号');
  await L.shot(p, 'btn-15-skill-sent');
}

async function entries(browser) {
  const p = await session(browser);
  const opened = async (label) => { const f = await L.waitFrame(p); await f.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 40000 }); await p.waitForTimeout(300); const visible = await p.locator('iframe[title="花花画布"]').isVisible(); L.check(visible, `${label}：打开了花花画布`); };
  const home = async () => { await p.getByText('工作台', { exact: true }).first().click(); await p.waitForTimeout(900); };
  L.check(!DEAD.test(await p.locator('body').innerText()), '首页没有「敬请期待」「暂不支持」');
  await L.shot(p, 'btn-20-home');
  await p.getByRole('button', { name: /花花画布.*无限节点/s }).click(); await opened('首页功能卡');
  await home(); await p.locator('[data-tour-id="tour-nav-create"]').first().click(); await opened('左侧导航');
  await home(); await p.keyboard.press('Control+k'); await p.waitForTimeout(500); await p.keyboard.type('花花画布'); await p.waitForTimeout(600); await L.shot(p, 'btn-21-ctrl-k'); await p.keyboard.press('Enter'); await opened('Ctrl+K');
  await hub(p, '分镜'); await p.getByRole('button', { name: '打开花花画布' }).click(); await opened('资产与 Skill 库左下角');
  // 团队空间：资源桶、固定的共享资源
  const tok = await L.token(L.USER);
await L.post('/api/v1/team/enable', { name: 'HC27 小队', teamName: 'HC27 小队' }, { Authorization: 'Bearer ' + tok }).then(async (r) => L.log('开启团队模式', r.status));
  await p.reload(); await p.waitForTimeout(3500);
  await p.getByRole('button', { name: '后台设置' }).first().click(); await p.waitForTimeout(800); await p.getByText('团队与费用').first().click(); await p.waitForTimeout(2500);
  const pool = p.getByText('团队共享资源池').first(); await pool.waitFor({ timeout: 15000 }).catch(() => {});
  if (L.check(await pool.count() > 0, '团队空间打开了')) {
    await pool.click(); await p.waitForTimeout(1200); await L.shot(p, 'btn-24-team');
    const bucket = p.locator('[class*="bucketCard"]').filter({ hasText: '共享花花画布房间' });
    await clickCanvas(bucket.getByRole('button', { name: '打开' }), '团队共享资源池'); await opened('团队共享资源池');
  }
  // 打戏提示词的分镜
  await p.goto(L.BASE + '/?tool=combat-prompt'); await p.waitForTimeout(3500);
  const story = p.locator('textarea:visible').first();
  if (await story.count()) {
    await story.fill('雨夜天台，主角横刀格挡重击后借力旋身反击，连续破防将对手逼退至边缘，最后一刀停在对方喉前。');
    await p.getByRole('button', { name: /生成/ }).last().click();
    const button = p.getByRole('button', { name: '入画布', exact: true });
    await button.waitFor({ timeout: 40000 }).catch(() => {});
    if (L.check(await button.count() > 0, '打戏提示词：生成结果上有「入画布」')) {
      await L.shot(p, 'btn-22-combat'); await clickCanvas(button, '打戏提示词');
      const { f, id } = await L.choose(p, 'new');
      const saved = await L.waitServer(f, id, (c) => c.nodes.some((n) => n.type === 'text'));
      const texts = (saved?.nodes || []).filter((n) => n.type === 'text' && n.metadata?.content);
      L.check(texts.length > 0, `打戏提示词：${texts.length} 段分镜各放成一个文本节点`);
      await p.waitForTimeout(500); await L.shot(p, 'btn-23-combat-inserted');
    }
  } else L.check(false, '没找到打戏提示词的输入框');
}

async function privacy(browser, tok) {
  const other = await L.token(L.USER2);
  const mine = `HC27 他人私有 ${STAMP}`;
  const secret = await L.upload(other, 'image', mine);
  const denied = await fetch(`${L.BASE}/yingce-canvas/hh-assets/media/${secret.id}/${secret.files[0].id}`, { headers: { Cookie: `huahua_canvas_token=${tok}` } });
  L.check(denied.status === 403, `别人的私有素材：拿编号直接读文件被拒绝（${denied.status}）`);
  const record = await fetch(L.BASE + '/api/v1/assets/import-canvas', { method: 'POST', headers: { 'content-type': 'application/json', Authorization: 'Bearer ' + tok }, body: JSON.stringify({ assetId: secret.id, recordOnly: true }) });
  L.check(record.status === 403, `别人的私有素材：记次数接口也拒绝（${record.status}）`);
  const sres = await (await fetch(L.BASE + '/api/v1/skills', { method: 'POST', headers: { 'content-type': 'application/json', Authorization: 'Bearer ' + other }, body: JSON.stringify({ name: `HC27 他人技能 ${STAMP}`, purpose: '测试', usageGuide: '测试', promptTemplate: '秘密提示词', visibility: 'local' }) })).json();
  const leak = await fetch(L.BASE + '/api/v1/skills/import-canvas', { method: 'POST', headers: { 'content-type': 'application/json', Authorization: 'Bearer ' + tok }, body: JSON.stringify({ skillId: sres.skill.id }) });
  L.check(leak.status === 403 && !(await leak.text()).includes('秘密提示词'), `别人的私有技能：旧导入接口拒绝（${leak.status}）`);
  const p = await session(browser);
  await p.goto(`${L.BASE}/?tool=yingce-collab-canvas&useAsset=${secret.id}`);
  const toast = p.getByText(/没有放进画布：/).first(); await toast.waitFor({ timeout: 20000 });
  L.check(true, `带着别人的编号打开画布：提示「${(await toast.innerText()).slice(0, 60)}」`);
  await L.shot(p, 'btn-30-denied');
  L.check(!(await (await L.waitFrame(p)).getByTestId('huahua-incoming').count()), '没有出现选择画布，也没有放入任何东西');
  // 绕过宿主，直接把编号塞给画布，画布自己也读不到。
  const f = await L.waitFrame(p); await f.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 40000 });
  await p.evaluate(([id, file]) => document.querySelector('iframe[title="花花画布"]').contentWindow.postMessage({ type: 'huahua:use-in-canvas', request: { id: 'forged', title: '伪造', assets: [{ id, name: '伪造', kind: 'image', files: [{ id: file }] }] } }, location.origin), [secret.id, secret.files[0].id]);
  const box = f.getByTestId('huahua-incoming'); await box.waitFor(); await box.locator('button').first().click();
  await f.locator('.ant-message-notice', { hasText: /403/ }).first().waitFor({ timeout: 25000 });
  L.check(true, '伪造消息：画布读文件被拒绝，提示失败，不说已放入');
  // 独立大窗：地址里带编号；放好后刷新不重复。
  const own = await L.upload(tok, 'image', `HC27 大窗 ${STAMP}`);
  const w = await p.context().newPage(); await w.goto(`${L.BASE}/canvas/?useAsset=${own.id}`);
  const r = await L.choose(w, 'new');
  const saved = await L.waitServer(r.f, r.id, (c) => nodesOf(c, '大窗').length === 1);
  L.check(nodesOf(saved, '大窗').length === 1 && !w.url().includes('useAsset'), '独立大窗：图片放进画布，地址里的编号已去掉');
  await w.waitForTimeout(500); await L.shot(w, 'btn-31-standalone');
  await w.reload(); const f2 = await L.waitFrame(w); await f2.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 40000 }); await w.waitForTimeout(1500);
  L.check(!(await f2.getByTestId('huahua-incoming').count()), '刷新后不会重复放入');
}

(async () => {
  const tok = await L.token(L.USER);
  const browser = await L.chromium.launch();
  const parts = { assets, skills, entries, privacy };
  for (const [name, run] of Object.entries(parts)) if (PART === 'all' || PART === name) await run(browser, tok);
  L.check(!errors.length, `页面报错 ${errors.length} 个 ${errors.slice(0, 2).join(' | ')}`);
  await browser.close();
})().catch((e) => { console.error('❌', e.message || e); process.exit(1); });
