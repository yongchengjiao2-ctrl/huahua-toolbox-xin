// 使用说明里其余的按钮：放弃并退回积分、检查草稿、另存为副本、不再提供、撤回灰度、恢复提供。
// 用法 node 6-more.cjs <工作目录> <截图目录>；先跑过 1-setup.cjs
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { env, token, A, C, page, shot, cut, fs, assert } = t;
  try {
    if (fs.existsSync(W + '/heal')) fs.renameSync(W + '/heal', W + '/heal.old');
    const c = await page('cut', `${C}/?token=${token}`); await c.waitForTimeout(1000); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.timeline').waitFor(); await c.waitForTimeout(900);
    const w0 = await cut('/api/cut/cloud/wallet'); await c.locator('.skill-btn').click(); await c.locator('[data-skill="agent-auto-cut"]').click(); await c.locator('[data-published-agent] textarea').fill('模拟断线，收短第一段'); await c.waitForTimeout(600); await c.locator('[data-chat-send]').click();
    const last = c.locator('.chat-round').last(); await last.getByRole('button', { name: '放弃并退回积分' }).click({ timeout: 40000 }); await c.waitForTimeout(1500); const w1 = await cut('/api/cut/cloud/wallet'); assert.equal(w1.balanceMicros, w0.balanceMicros); assert.equal(w1.reservedMicros, 0); console.log('放弃并退回：余额不变、没有冻结');
    const a = await page('admin', A + '/admin/'); await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter'); await a.locator('nav').getByText('Agent Skill', { exact: true }).click();
    const row = (n) => a.locator('tr', { hasText: n }).first(); const d = a.getByRole('dialog'); const edit = async (n) => { await row(n).getByRole('button', { name: '编辑' }).click(); await a.locator('.ag-form').waitFor(); await a.waitForTimeout(400); };
    await edit('成片质检'); await a.getByRole('button', { name: '检查草稿' }).click(); await a.waitForTimeout(1200); await shot(a, '70-检查草稿');
    await a.locator('.ag-form').getByRole('switch').first().click(); await a.getByRole('button', { name: '保存草稿' }).click(); await a.waitForTimeout(1500); await a.getByRole('button', { name: '另存为副本' }).click(); await a.waitForTimeout(800); await shot(a, '71-另存为副本'); await a.keyboard.press('Escape'); await a.waitForTimeout(500); if (await d.count()) await d.last().getByRole('button').last().click(); await a.waitForTimeout(500); if (await a.locator('.ag-form').count()) await a.keyboard.press('Escape'); await a.waitForTimeout(400);
    await a.getByRole('button', { name: '发布更新' }).first().click(); const box = a.locator('.ag-now').locator('xpath=..');
    const act = async (name) => { const x = box.getByRole('button', { name, exact: true }); await x.waitFor({ timeout: 25000 }); await x.click(); await a.waitForTimeout(400); if (await d.count()) { const k = d.getByRole('checkbox'); if (await k.count()) await k.first().check(); await d.getByRole('button', { name, exact: true }).click(); } await a.waitForTimeout(900); };
    const names = async () => (await cut('/api/cut/ai/catalog')).release.plans.map((p) => p.planName).sort().join('、'); const all = await names(); const until = async (f, m) => { for (let i = 0; i < 50; i++) { if (f(await names())) return; await a.waitForTimeout(500); } throw Error(m + '：' + await names()); };
    await act('预览'); await act('开始灰度'); await until((x) => !x.includes('成片质检'), '灰度后没有下架'); console.log('灰度后剪辑端：', await names()); await shot(a, '72-灰度中');
    await act('撤回灰度'); await until((x) => x === all, '撤回灰度后没有恢复'); console.log('撤回灰度后：', await names()); await shot(a, '73-撤回灰度后');
    await t.done();
  } catch (e) { await t.done(e); }
})();
