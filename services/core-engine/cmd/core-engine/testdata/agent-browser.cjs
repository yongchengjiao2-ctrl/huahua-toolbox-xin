// 由 TestAgentBrowser 启动：真实界面走一遍 Agent 剪辑。用法 node agent-browser.cjs <地址> <草稿> [截图目录]
const { chromium } = require('playwright'); const assert = require('assert'); const fs = require('fs');
const [, , url, pid, out] = process.argv; if (out) fs.mkdirSync(out, { recursive: true });
let page;
(async () => {
  const b = await chromium.launch(); const errors = [], posts = [];
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1 }); page = p; p.setDefaultTimeout(15000);
  await p.route('**/*', (r) => (r.request().url().startsWith(url) || /^(data|blob):/.test(r.request().url()) ? r.continue() : r.abort()));
  p.on('pageerror', (e) => errors.push(e.message)); p.on('request', (r) => r.method() === 'POST' && posts.push(new URL(r.url()).pathname));
  await p.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  const fix = async (what) => (await p.request.get(`${url}/fixture/${what}`)).text();
  const state = async () => JSON.parse(await fix('state'));
  const shot = async (name) => {
    const [w, i] = await p.evaluate(() => [document.documentElement.scrollWidth, innerWidth]); assert(w <= i, name + ' 页面溢出');
    const over = await p.evaluate(() => [...document.querySelectorAll('.chat-round, .chat-round .pc, .chat-round .lookat, .r17-chat')].filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.className)); assert.deepEqual(over, [], name + ' 对话栏溢出');
    if (!out) return; await p.mouse.move(5, 5); await p.waitForTimeout(400); await p.screenshot({ path: `${out}/AE-04-${name}.jpg`, type: 'jpeg', quality: 86 });
  };
  const run = (s) => p.locator('.chat-round[data-agent-run]').last().and(p.locator(s ? `[data-agent-status="${s}"]` : '*'));
  const button = (name) => p.locator('.chat-round').last().getByRole('button', { name, exact: true });
  const bill = (text) => p.waitForFunction((t) => [...document.querySelectorAll('.chat-round[data-agent-run] > .chat-cost')].at(-1)?.textContent.includes(t), text);
  const foot = (t) => p.waitForFunction((v) => document.querySelector('.agent-spend')?.textContent === v, t);
  const send = async (script, text) => {
    await fix('script?name=' + script); await p.locator('[data-published-agent] textarea').fill(text);
    const go = p.locator('[data-chat-send]:not(:disabled)'); await go.waitFor(); await p.waitForFunction(() => /^3积分 · 发送/.test(document.querySelector('[data-chat-send]').textContent)); await go.click();
    await p.locator('.chat-request', { hasText: text }).last().waitFor();
  };
  const step = async (n, f) => { console.log('·', n); await f(); };

  await p.goto(url + '/'); if (!await p.locator('.timeline').count()) { await p.waitForTimeout(800); if (!await p.locator('.timeline').count()) await p.getByText('海边一天').first().click(); }
  await p.waitForSelector('.timeline'); await p.locator('[data-cut-entry="right.chat"]').click().catch(() => {});
  await p.locator('.skill-btn').click(); await p.locator('[data-skill="agent-auto-cut"]').click();
  const zero = await state();

  await step('看素材', async () => {
    await send('edit', '第一段剪掉开头，接上山路那段，开头加标题'); await run('planning').waitFor(); assert.equal((await state()).spent, 3e6);
    await fix('next'); await p.locator('.chat-round .lookat').waitFor(); await p.waitForTimeout(700); await shot('1-看素材');
    assert(await p.locator('[data-chat-send]').isDisabled(), '规划中还能再发');
  });
  await step('排计划，中途刷新', async () => {
    await fix('next'); await p.getByText('排到第 2 步').waitFor(); const before = posts.length;
    await p.reload(); await p.getByText('排到第 2 步').waitFor(); await p.locator('.chat-round .lookat').waitFor(); await fix('next'); await p.getByText('排到第 5 步').waitFor(); await shot('2-排计划');
    assert(!posts.slice(before).some((x) => /task-|agent\/runs/.test(x)), '刷新后重复发起'); assert.equal((await state()).spent, 3e6); assert.equal((await state()).shape, zero.shape, '确认前时间线变了');
  });
  await step('待确认', async () => { await fix('next'); await run('waiting').waitFor(); await button('执行').waitFor(); assert.equal((await state()).calls, 4); await foot('本次对话已扣 0 · 冻结 3 积分'); await shot('3-待确认');
    const { runs } = await (await p.request.get(`${url}/api/cut/agent/runs?projectId=${pid}`)).json(); const seen = runs[0].activity.filter((a) => a.look && !a.mediaId && a.atUs != null); assert.equal(seen.length, 1);
    const frame = await (await p.request.get(`${url}/api/cut/agent/runs/${runs[0].id}/looks/${seen[0].look}`)).body(); if (out) fs.writeFileSync(out + '/look.bin', frame); });
  await step('执行', async () => {
    await button('执行').click(); await run('running').waitFor(); await p.waitForFunction(() => Number((document.querySelector('.pc__n')?.textContent || '').split('/')[0]) >= 1, null, { polling: 'raf' }); await shot('4-执行中');
    await run('done').waitFor({ timeout: 40000 }); await bill('已扣 3 积分'); await foot('本次对话已扣 3 积分'); assert.equal((await state()).spent, 3e6); await p.waitForTimeout(800); await shot('5-完成');
    await button('撤销整组').click(); await p.waitForFunction(async ([u, s]) => (await (await fetch(u + '/fixture/state')).json()).shape === s, [url, zero.shape]);
  });
  await step('规划中停止', async () => {
    await send('wait', '再看看第一段'); await p.locator('.chat-round').last().locator('.lookat').waitFor(); await button('停止').click(); await run("cancelled").waitFor(); await bill('已退回'); assert.equal((await state()).spent, 3e6); await shot('6-停止');
  });
  await step('重开程序后继续', async () => {
    await send('cut', '把第一段切开'); await run('interrupted').waitFor(); await button('放弃并退回积分').waitFor(); await fix('script?name=submit'); await fix('restart'); await p.reload();
    await p.locator('.draft', { hasText: '海边一天' }).first().click(); await p.waitForSelector('.timeline');
    await run('interrupted').waitFor(); await p.locator('[data-plan-state=undone]').waitFor({ state: 'attached' }); await p.waitForTimeout(600);
    await button('继续').waitFor(); assert(await button('继续').evaluate((e) => { const r = e.getBoundingClientRect(); return r.bottom < document.querySelector('.r17-chat').getBoundingClientRect().top + 2 && r.top > 0; }), '没有滚到最后一轮'); await p.getByText('模型回答到一半断了，草稿没有改动。').waitFor(); await foot('本次对话已扣 3 · 冻结 3 积分'); await shot('7-规划中断'); assert.equal((await state()).spent, 6e6);
    await button('继续').click(); await run('waiting').waitFor(); await button('取消').click(); await bill('已退回'); assert.equal((await state()).spent, 3e6);
  });
  await step('同一步反复失败', async () => {
    await send('stuck', '把第一段切成两半'); await p.getByText('同一步已重试 2 次').waitFor(); await shot('11-同一步重试'); await button('停止').click(); await run('cancelled').waitFor(); await bill('已退回');
  });
  await step('只回答', async () => { await send('answer', '现在有几段'); await run('answered').waitFor(); await p.getByText('时间线上有两段画面').waitFor(); await bill('已退回'); assert.equal((await state()).spent, 3e6); });
  await step('失败', async () => {
    await send('fail', '把节奏调快一点'); await run('failed').waitFor({ timeout: 40000 }); await bill('已退回'); await foot('本次对话已扣 3 积分'); await shot('8-没有完成'); await button('重试').click();
    assert.equal(await p.locator('[data-published-agent] textarea').inputValue(), '把节奏调快一点'); assert.equal((await state()).spent, 3e6);
  });
  assert.deepEqual(errors, []); console.log('PASS', posts.filter((x) => /agent\/runs$/.test(x)).length, '次任务'); await b.close();
})().catch(async (e) => { console.error(e); if (out && page) { await page.screenshot({ path: out + '/fail.png' }).catch(() => {}); console.error(await page.locator('.chat-round').last().innerText().catch(() => '没有对话'), await page.locator('.r17-chat').textContent().catch(() => '')); } process.exit(1); });
