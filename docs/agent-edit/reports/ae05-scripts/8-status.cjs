// 正常取消、停止、只回答问题不算异常；调用记录只有失败标红；页面上没有内部地址和英文编号。
// 用法 node 8-status.cjs <工作目录> <截图目录>；先跑过 2-agent.cjs a
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { env, A, page, shot, admin, assert } = t;
  try {
    const rows = (await admin('/api/v1/webmaster/cut-billing')).rows; const n = (k) => rows.filter((r) => (r.issue || '') === k).length; console.log(`任务 ${rows.length}，异常 ${n('anomaly')}，只花了模型费用 ${n('cost')}`); assert.equal(n('anomaly'), 0); assert(n('cost') > 0);
    const a = await page('admin', A + '/admin/'); await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter'); const nav = async (x) => { await a.locator('nav').getByText(x, { exact: true }).click(); await a.waitForTimeout(1300); };
    await a.getByText('剪辑结算异常').waitFor(); await a.waitForTimeout(1200); assert((await a.locator('body').innerText()).includes('冻结、结算与失败退回都对得上')); await shot(a, '95-总览-没有误报');
    await nav('收费上线检查'); const l = await a.locator('main').innerText(); assert(!/数据来源|providers|webmaster\//.test(l)); assert(!l.includes('要核对模型费用')); assert(l.includes('都已退回')); await shot(a, '96-收费上线检查');
    await nav('渠道、模型与成本'); await a.getByText('调用记录', { exact: true }).first().click(); await a.getByRole('columnheader', { name: '结果说明' }).waitFor(); await a.waitForTimeout(1500);
    const cells = await a.locator('tbody tr').evaluateAll((r) => r.map((x) => ({ state: x.cells[1].innerText.trim(), text: x.cells[5].innerText.trim(), red: !!x.cells[5].querySelector('.adm-error') }))); console.table(cells);
    for (const c of cells) { if (/已取消/.test(c.state)) assert(!c.red); if (/已应用/.test(c.state)) assert.equal(c.text, ''); if (/失败/.test(c.state)) assert(c.red && c.text); assert.notEqual(c.text, '无'); } assert(cells.some((c) => /失败/.test(c.state))); await shot(a, '97-调用记录');
    await nav('价格中心'); assert(!/pro_monthly|pro_yearly|\bfree\b/.test(await a.locator('main').innerText())); await shot(a, '98-价格中心');
    await nav('积分账本'); await a.getByText('只花了模型费用', { exact: true }).click(); await a.waitForTimeout(500); await a.getByLabel('剪辑结算').scrollIntoViewIfNeeded(); await shot(a, '99-积分账本-模型费用');
    await t.done();
  } catch (e) { await t.done(e); }
})();
