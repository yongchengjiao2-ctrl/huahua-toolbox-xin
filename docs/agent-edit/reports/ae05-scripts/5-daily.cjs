// 站长日常：填成本价 → 改 Skill 的价格和正文 → 再发布 → 剪辑端看到新价 → 恢复上一版 → 给用户加积分 → 新用户登录。
// 用法 node 5-daily.cjs <工作目录> <截图目录>；先跑过 1-setup.cjs
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { env, token, A, C, page, shot, cut, admin, ctx, assert } = t;
  try {
    const a = await page('admin', A + '/admin/'); await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter');
    const nav = (n) => a.locator('nav').getByText(n, { exact: true }).click(); await a.locator('nav').getByText('Agent Skill').waitFor(); const d = a.getByRole('dialog');
    // 成本价
    await nav('渠道、模型与成本'); const f = a.frameLocator('iframe').first(); const row = f.locator('article .row', { hasText: 'demo-vision' }); await f.locator('article .channelName').first().waitFor(); if (!(await row.isVisible())) await f.locator('article .channelName').first().click();
    await row.getByRole('button', { name: '高级设置' }).click(); await f.locator('#cost').fill('0.02'); await shot(a, '60-渠道-成本价'); await f.locator('#finish').click(); await f.locator('#save').click(); await f.locator('#notice', { hasText: '已保存' }).waitFor(); assert.match(await row.innerText(), /成本 0\.02 元\/次/); await shot(a, '61-渠道-成本价已填');
    // 改 Skill
    await nav('Agent Skill'); await a.getByRole('button', { name: '编辑' }).first().click(); await a.locator('.ag-form').waitFor(); const price = a.getByRole('textbox', { name: /价格/ }).or(a.getByLabel(/^价格/)).first(); await price.fill('3');
    const body = a.locator('.ag-form textarea').last(); await body.scrollIntoViewIfNeeded(); await body.fill((await body.inputValue()) + '\n每次最多改 5 处。'); await shot(a, '62-Skill-改正文'); await a.getByRole('button', { name: '保存草稿' }).click(); await a.waitForTimeout(1500); await a.keyboard.press('Escape'); await shot(a, '63-Skill-改完待发布');
    const c = await page('cut', `${C}/?token=${token}`); await c.waitForTimeout(1000); await a.bringToFront();
    await a.getByRole('button', { name: '发布更新' }).first().click(); const box = a.locator('.ag-now').locator('xpath=..');
    const act = async (name) => { await box.getByRole('button', { name, exact: true }).waitFor({ timeout: 25000 }); await box.getByRole('button', { name, exact: true }).click(); await a.waitForTimeout(400); if (await d.count()) { const k = d.getByRole('checkbox'); if (await k.count()) await k.first().check(); await d.getByRole('button', { name, exact: true }).click(); } await a.waitForTimeout(900); };
    const priceIn = async () => { const x = (await cut('/api/cut/ai/catalog')).release.plans.find((p) => p.planId === 'agent-auto-cut' || /自动切点/.test(p.planName)); return JSON.stringify(x.pricing || x.rates); };
    const waitPrice = async (n) => { for (let i = 0; i < 40; i++) { if ((await priceIn()).includes(n)) return; await a.waitForTimeout(500); } throw Error('剪辑端价格没变成 ' + n + '：' + await priceIn()); };
    await shot(a, '64-再次发布'); for (const n of ['预览', '开始灰度', '验收通过', '发布给所有用户']) await act(n); await a.getByText('已经发布完').waitFor(); await waitPrice('"points":3'); console.log('改价发布后', await priceIn());
    await act('恢复上一版'); await waitPrice('"points":2'); console.log('恢复上一版后', await priceIn()); await shot(a, '65-恢复上一版后');
    // 加积分
    const before = (await cut('/api/cut/cloud/wallet')).balanceMicros; await nav('用户与会员'); await a.locator('tbody').getByText('站长').first().click(); await a.getByRole('button', { name: '调整积分' }).click();
    await d.last().getByRole('textbox').nth(0).fill('50'); await d.last().getByRole('textbox').nth(1).fill('实测补积分'); await shot(a, '66-用户-调整积分'); await d.last().getByRole('button', { name: '下一步' }).click(); await d.last().getByRole('button', { name: /^确认/ }).click(); await d.last().getByRole('button', { name: '完成' }).click(); await a.waitForTimeout(600); await shot(a, '67-用户-积分已到账');
    const after = (await cut('/api/cut/cloud/wallet')).balanceMicros; console.log('加积分', before / 1e6, '→', after / 1e6); assert.equal(after - before, 50e6);
    await t.done();
  } catch (e) { await t.done(e); }
})();
