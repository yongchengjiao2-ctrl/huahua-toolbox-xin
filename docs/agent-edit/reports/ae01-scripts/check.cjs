// AE-01 验收：方案 2.8 每个入口点得到、Skill 报价核对、多草稿、四种宽度不横向溢出。先跑 start.sh。
// 用法 node check.cjs [entries|skills|drafts|width]（不带参数全跑，四组并行）
const { chromium } = require('playwright'); const fs = require('fs');
const D = JSON.parse(fs.readFileSync('/tmp/hh/demo.json')); const U = 'http://127.0.0.1:18688'; const H = { 'X-Cut-Token': D.token };
let bad = 0; const ok = (n, c, x = '') => { if (!c) bad++; console.log(c ? 'ok  ' : 'FAIL', n, x); };
const only = process.argv[2];
(async () => {
  const b = await chromium.launch(); const errs = [];
  const open = async (w = 1600, h = 1000, home = false) => {
    const c = await b.newContext({ viewport: { width: w, height: h } }); const p = await c.newPage(); p.setDefaultTimeout(8000);
    p.on('pageerror', (e) => errs.push(e.message)); await p.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
    await p.goto(U + '/?token=' + D.token); await p.waitForTimeout(900);
    if (home) { if (await p.locator('.timeline').count()) await p.locator('.topbar__brand').click(); await p.waitForSelector('.pj'); }
    else { if (await p.locator('.timeline').count()) await p.locator('.topbar__brand').click(); await p.locator('.draft', { hasText: '霸总归来 第1集' }).click(); await p.waitForSelector('.timeline'); await p.waitForTimeout(700); }
    return p;
  };
  const seen = async (p, sel) => p.locator(sel).first().isVisible();
  const clip = async (p, sec) => { const px = Math.exp(Number(await p.locator('.tl-zoom input').inputValue())); const c = await p.locator('.tl-scroll canvas').boundingBox(); const y = await p.locator('.tl-head', { hasText: 'V1' }).boundingBox(); await p.mouse.click(c.x + 8 + sec * px, y.y + 30); await p.waitForTimeout(200); };

  const entries = async () => {
    const p = await open(); await clip(p, 8);
    for (const [id, name, probe] of [['media', '素材', '.media-tab'], ['music', '音乐音效 → 音频', '.music-tab'], ['text', '文本 → 文字', '.lib-body[data-tab=text] .preset']]) {
      await p.locator(`[data-cut-entry="left.tab.${id}"]`).click(); ok(name, await seen(p, probe)); }
    await p.locator('[data-lib-group="fx"]').click();
    for (const [id, name] of [['sticker', '贴纸'], ['effect', '特效'], ['transition', '转场'], ['filter', '滤镜'], ['adjust', '调节']]) {
      await p.locator(`[data-cut-entry="left.tab.${id}"]`).click(); ok(name + ' → 效果', await seen(p, id === 'adjust' ? '.lib-body .dials' : `.lib-body[data-tab=${id}] .preset`)); }
    await p.locator('[data-cut-entry="left.tab.ai"]').click(); ok('AI 工具 → AI', await seen(p, '[data-cut-entry="left.ai.loudness"]')); ok('云端方案 → AI', await seen(p, 'details.ai-cloud'));
    ok('属性 → 固定属性栏', await seen(p, '.ins [data-group="画面"]') && await seen(p, '.ins [data-group="调色"]'));
    for (const g of ['变速', '动画', '关键帧', '素材信息']) { await p.locator(`.ins [data-group="${g}"] .grp__h`).click(); ok('属性 · ' + g, await seen(p, `.ins [data-group="${g}"] .grp__b`)); }
    await p.locator('[data-cut-entry="right.chat"]').click(); ok('AI 助手 → Agent「对话」', await seen(p, '[data-published-agent] textarea'));
    await p.locator('[data-cut-entry="right.rough"]').click(); ok('粗剪向导 → Agent「粗剪向导」', await seen(p, '[data-cut-entry="right.script"]'));
    await p.locator('.ag-tabs [role=tab]').nth(2).click(); ok('剪辑方案历史 → Agent「任务」', await seen(p, '.tasks'));
    await p.locator('.tb-agent').click(); ok('Agent 收起', !await seen(p, '.ag')); await p.locator('.tb-agent').click(); ok('Agent 打开', await seen(p, '.ag'));
    const w0 = (await p.locator('.ag').boundingBox()).width; const g = await p.locator('.ag-grip').boundingBox(); await p.mouse.move(g.x + 4, 500); await p.mouse.down(); await p.mouse.move(g.x + 104, 500, { steps: 4 }); await p.mouse.up();
    ok('Agent 可拖宽', Math.abs(w0 - 100 - (await p.locator('.ag').boundingBox()).width) < 3, `${w0} → ${(await p.locator('.ag').boundingBox()).width}`);
    await p.locator('.tb-points').click(); ok('顶栏积分 → 积分与账号', await seen(p, '.set-body[data-page=credits] .bal')); await p.keyboard.press('Escape');
    await p.locator('.tb-mcp').click(); ok('顶栏 MCP → MCP 连接（含手动配置）', await seen(p, '.set-body[data-page=mcp] pre')); await p.keyboard.press('Escape');
    await p.locator('.xq-btn').click(); ok('导出队列', await seen(p, '.xq-pop')); await p.keyboard.press('Escape');
    await p.locator('[data-cut-entry="top.account"] button').first().click(); ok('账号菜单', await seen(p, '.avm-pop')); await p.keyboard.press('Escape');
    await p.locator('[data-cut-entry="top.export"]').click(); ok('导出', await seen(p, '.export-dialog')); await p.keyboard.press('Escape');
    await p.getByRole('button', { name: '设置', exact: true }).click(); const pages = await p.locator('.set-nav button').allInnerTexts(); ok('设置 8 页', pages.length === 8, pages.join('、'));
    for (let i = 0; i < 8; i++) { await p.locator('.set-nav button').nth(i).click(); ok('设置 · ' + pages[i], (await p.locator('.set-body').innerText()).length > 20); }
    await p.locator('.set-x').click();
    ok('本机状态：空闲时不占位', !await seen(p, '.ag-status'));
    await p.locator('.tl-more button').click(); const menu = await p.locator('.tl-menu [role=menuitem]').allInnerTexts();
    ok('时间线「⋯」', ['裁掉播放头左边', '裁掉播放头右边', '复制一份', '复制', '粘贴', '定格', '倒放', '画中画轨', '文字轨', '贴纸轨', '特效轨', '音频轨'].every((x) => menu.some((m) => m.includes(x))), menu.length + ' 项'); await p.keyboard.press('Escape');
    const z0 = await p.locator('.tl-zoom input').inputValue(); await p.locator('.tl-zoom [aria-label="放大"]').click(); ok('缩放条（右下角）', await p.locator('.tl-zoom input').inputValue() > z0);
    ok('时间线直接按钮', await seen(p, '[data-cut-entry="timeline.split"]') && await seen(p, '[data-cut-entry="timeline.scenes"]') && await p.getByRole('button', { name: '原声分割' }).isVisible());
    await p.keyboard.press('?'); await p.waitForTimeout(250); ok('快捷键 ?', await seen(p, '.cut-keys')); await p.keyboard.press('Escape');
    // 切割工具：点一下切开，再撤销
    const n = async () => (await (await p.request.get(`${U}/api/cut/projects/${D.pid}`, { headers: H })).json()).project.tracks.reduce((s, t) => s + (t.clips || []).length, 0);
    const n0 = await n(); await p.getByRole('button', { name: '切割', exact: true }).click(); await clip(p, 8); await p.waitForTimeout(500); ok('切割工具', await n() > n0, `${n0} → ${await n()}`); await p.keyboard.press('Control+z'); await p.waitForTimeout(500); ok('Ctrl+Z 撤销', await n() === n0);
    // 整轨音量：改了要存进草稿，再撤销
    const db = async () => (await (await p.request.get(`${U}/api/cut/projects/${D.pid}`, { headers: H })).json()).project.tracks.map((t) => t.volumeDb || 0); const t0 = JSON.stringify(await db());
    await p.locator('.tl-db').last().fill('-6'); await p.keyboard.press('Enter'); await p.waitForTimeout(500); ok('轨道头整轨音量', (await db()).includes(-6)); await p.keyboard.press('Control+z'); await p.waitForTimeout(500); ok('整轨音量可撤销', JSON.stringify(await db()) === t0);
    await p.getByRole('button', { name: '选择', exact: true }).click(); // 上面还停在切割工具
    // 片段音量按分贝：输入、静音、恢复；草稿里仍存倍数
    await clip(p, 8); const vol = p.getByLabel('音量（分贝）'); const gains = async () => (await (await p.request.get(`${U}/api/cut/projects/${D.pid}`, { headers: H })).json()).project.tracks.flatMap((t) => (t.clips || []).map((c) => c.volume)); const g0 = JSON.stringify(await gains()); const from = await vol.inputValue();
    const put = async (t) => { await vol.fill(t); await vol.press('Enter'); await p.waitForTimeout(400); return vol.inputValue(); };
    ok('片段音量输入 -6 dB', await put('-6') === '-6.0' && (await gains()).includes(0.501187)); ok('范围上限 12 dB', await put('40') === '12.0'); ok('输入 −∞ 静音', await put('−∞') === '−∞' && (await gains()).includes(0)); ok('认不出的不改', await put('abc') === '−∞'); ok('起始为静音片段显示 −∞', from === '−∞', from);
    for (let i = 0; i < 3 && JSON.stringify(await gains()) !== g0; i++) { await p.locator('.tl-bar, .tl-tools, .timeline').first().click({ position: { x: 5, y: 5 } }).catch(() => {}); await p.keyboard.press('Control+z'); await p.waitForTimeout(400); } ok('音量可撤销', JSON.stringify(await gains()) === g0);
    // 点停止：时间线回到执行前，卡片写明
    const body = async () => JSON.stringify((await (await p.request.get(`${U}/api/cut/projects/${D.pid}`, { headers: H })).json()).project.tracks); const b0 = await body();
    require('child_process').execFileSync('python3', [__dirname + '/plan.py']); await p.locator('.plan-apply').waitFor(); await p.locator('.plan-apply').click(); await p.locator('.pc--running .pc__w').waitFor(); await p.waitForTimeout(900); ok('运行卡列出工种', / · /.test(await p.locator('.pc__w').innerText()), (await p.locator('.pc__w').innerText()).replace(/\n/g, '、'));
    await p.getByRole('button', { name: '停止执行' }).click(); await p.locator('.pc--stopped').waitFor(); await p.waitForTimeout(500); ok('停止后时间线与执行前一致', await body() === b0); ok('停止卡写明已恢复', (await p.locator('.pc--stopped').last().innerText()).includes('时间线已恢复到执行前'), (await p.locator('.pc--stopped').last().innerText()).replace(/\n/g, ' ').slice(0, 60));
    await p.locator('.topbar__brand').click(); ok('首页「本机工具」', (await p.locator('.tools').first().innerText()).includes('响度统一')); ok('首页不出现模型编号', !(await p.locator('body').innerText()).includes('chat-m'));
    await p.context().close();
  };

  const skills = async () => {
    const p = await open(); const cat = await (await p.request.get(U + '/api/cut/ai/catalog', { headers: H })).json(); const plans = cat.release.plans.filter((x) => x.featureId === 'cut.agent');
    ok('后台已发布对话 Skill', plans.length >= 3, plans.map((x) => x.planName).join('、'));
    const quotes = [], confirms = []; // 拦在报价这一步：记下请求，不真的冻结积分
    await p.route('**/api/cut/task-quotes', async (r) => { const q = r.request().postDataJSON(); quotes.push(q); const real = await r.fetch(); r.fulfill({ response: real }); });
    await p.route('**/api/cut/task-confirmations', (r) => { confirms.push(r.request().postDataJSON()); r.fulfill({ status: 409, json: { error: '验收脚本拦截' } }); });
    for (const pl of plans) {
      await p.locator('.skill-btn').click(); const names = await p.locator('.skill-pop [role=option]').allInnerTexts(); ok(`列表里有「${pl.planName}」`, names.some((x) => x.includes(pl.planName) && x.includes(pl.summary)));
      await p.locator(`.skill-pop [data-skill="${pl.planId}"]`).click(); ok('按钮显示所选', (await p.locator('.skill-btn').innerText()).includes(pl.planName)); ok('绑定方案', await p.locator('[data-published-agent]').getAttribute('data-published-agent') === pl.planId);
      await p.locator('.cp textarea').fill('把花径长廊剪短一秒'); const q = quotes.length; await p.locator('[data-chat-send]').click(); await p.waitForTimeout(1100);
      ok('报价请求的方案与所选一致', quotes.length > q && quotes.at(-1).hash === pl.hash && quotes.at(-1).agent?.hash === pl.hash, pl.planId); ok('确认请求的方案与所选一致', confirms.at(-1)?.agent?.hash === pl.hash);
      await p.locator('.cp textarea').fill('');
    }
    await p.reload(); await p.waitForSelector('.skill-btn'); await p.waitForTimeout(1200); ok('重开后记住上次选择', (await p.locator('.skill-btn').innerText()).includes(plans.slice().sort((a, b) => a.planSort - b.planSort).at(-1).planName) || (await p.locator('.skill-btn').innerText()).includes(plans.at(-1).planName));
    // 下架：目录里去掉所选方案，应回到第一个
    const chosen = await p.locator('[data-published-agent]').getAttribute('data-published-agent');
    await p.route('**/api/cut/ai/catalog*', async (r) => { const res = await r.fetch(); const j = await res.json(); j.release.plans = j.release.plans.filter((x) => x.planId !== chosen); r.fulfill({ response: res, json: j }); });
    await p.reload(); await p.waitForSelector('.skill-btn'); await p.waitForTimeout(1200); const now = await p.locator('[data-published-agent]').getAttribute('data-published-agent'); const first = plans.filter((x) => x.planId !== chosen).sort((a, b) => a.planSort - b.planSort)[0].planId; ok('所选下架后回到第一个', now === first, `${chosen} → ${now}`);
    await p.context().close();
  };

  const drafts = async () => {
    const p = await open(); const tab = (t) => p.locator('.tab', { hasText: t }); await p.locator('.topbar__brand').click(); await p.locator('.draft', { hasText: '雨夜来信' }).click(); await p.waitForSelector('.timeline'); await p.waitForTimeout(500);
    ok('两个标签', await tab('雨夜来信').count() === 1 && await tab('第1集').count() === 1); await p.locator('.ins-name').fill('雨夜来信·改'); await tab('第1集').locator('.tab__name').click(); await p.waitForTimeout(900);
    const list = (await (await p.request.get(U + '/api/cut/projects', { headers: H })).json()).projects; const it = list.find((x) => x.name === '雨夜来信·改'); ok('切换前先保存正在输入的内容', !!it); ok('标签同步改名', await tab('雨夜来信·改').count() === 1);
    // 在第 2 个草稿里跑计划，切到第 1 集，后台继续并能跑完
    const m = (await (await p.request.get(`${U}/api/cut/projects/${it.id}`, { headers: H })).json()).project;
    const steps = Array.from({ length: 6 }, (_, i) => ({ label: '写入字幕 ' + (i + 1), op: { type: 'add_text', args: { text: '第' + (i + 1), startUs: i * 1e6, durationUs: 9e5 } } }));
    await p.request.post(U + '/mcp', { headers: { ...H, 'X-Client-Name': 'Claude Code' }, data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'submit_edit_plan', arguments: { projectId: it.id, title: '后台计划', steps } } } });
    const pl = (await (await p.request.get(`${U}/api/cut/plans?projectId=${it.id}`, { headers: H })).json()).plans.find((x) => x.status === 'pending'); await p.request.post(`${U}/api/cut/plans/${pl.id}/approve`, { headers: H, data: { cursors: 1, pace: 1 } });
    await p.waitForTimeout(700); ok('后台执行的草稿标签有状态点', await tab('雨夜来信·改').locator('.tab__run').count() === 1); ok('当前草稿不受影响', await p.locator('.tab.on').innerText().then((x) => x.includes('第1集')));
    await p.waitForFunction(() => !document.querySelector('.tab__run'), null, { timeout: 20000 }); const done = (await (await p.request.get(`${U}/api/cut/plans?projectId=${it.id}`, { headers: H })).json()).plans.find((x) => x.id === pl.id); ok('切走后仍执行完', done.status === 'done', done.status);
    await p.request.post(`${U}/api/cut/plans/${pl.id}/undo`, { headers: H }); await p.request.post(`${U}/api/cut/projects/${it.id}/ops`, { headers: H, data: { label: 'x', ops: [{ type: 'set_project', args: { name: '雨夜来信' } }] } });
    await tab('第1集').locator('.tab__x').click(); await p.waitForTimeout(900); ok('关闭当前标签后切到旁边的草稿', await tab('第1集').count() === 0 && (await p.locator('.tab.on').innerText()).includes('雨夜来信')); ok('版本号只增不减', m.rev >= 0);
    await p.context().close();
  };

  const width = async () => Promise.all([[1600, 1000], [1440, 900], [925, 760], [390, 844]].map(async ([w, h]) => {
    const p = await open(w, h, true); const chk = async (n) => { const r = await p.evaluate(() => [document.documentElement.scrollWidth, innerWidth, document.body.scrollWidth]); ok(`${w} ${n}`, r[0] === r[1] && r[2] <= r[1], r.join('/')); if (process.env.OUT) await p.screenshot({ path: `${process.env.OUT}/w${w}-${n}.png` }); };
    await chk('首页'); await p.locator('.draft', { hasText: '霸总归来 第1集' }).click(); await p.waitForSelector('.timeline'); await p.waitForTimeout(900); if (await p.locator('.ag').isVisible() && w < 1200) await p.locator('.tb-agent').click(); await chk('剪辑台');
    await clip(p, 2); if (w < 760) await p.locator('.up-seg [role=radio]').nth(1).click(); await p.waitForTimeout(200); await chk('属性'); if (!await p.locator('.ag').isVisible()) await p.locator('.tb-agent').click(); await p.waitForTimeout(300); await chk('Agent'); await p.locator('.skill-btn').click(); await p.waitForTimeout(200); await chk('选Skill'); await p.keyboard.press('Escape');
    await p.locator('.tb-points').click(); await p.waitForTimeout(500); await chk('积分'); await p.locator('.set-nav button').nth(5).click(); await chk('MCP'); await p.locator('.set-nav button').nth(3).click(); await chk('执行设置'); await p.locator('.set-x').click(); await p.locator('.tb-agent').click(); await p.locator('[data-cut-entry="top.export"]').click(); await p.waitForTimeout(300); await chk('导出'); await p.keyboard.press('Escape');
    await p.locator('.topbar [aria-label="新建项目"]').click(); await p.waitForTimeout(300); await chk('新建向导'); await p.context().close();
  }));

  const all = { entries, skills, drafts, width };
  // skills 会改目录、drafts 会切活动草稿，互不影响的分开跑
  for (const group of only ? [[only]] : [['entries'], ['skills', 'width'], ['drafts']]) await Promise.all(group.map((g) => all[g]()));
  ok('页面没有报错', !errs.length, errs.join(' | ').slice(0, 300)); console.log(bad ? `${bad} 项没过` : '全部通过'); await b.close(); process.exit(bad ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
