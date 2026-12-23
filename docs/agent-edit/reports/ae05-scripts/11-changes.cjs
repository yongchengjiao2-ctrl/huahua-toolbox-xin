// 站长加减积分后，剪辑端「积分与账号」里看得到这两笔，合计等于余额。先跑过 1-setup.cjs。用法 node 11-changes.cjs <工作目录> <截图目录>
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { token, C, page, shot, cut, admin, assert } = t; const N = (s) => Number(s.replace('−', '-').replace(/[+,]/g, ''));
  try {
    const me = (await cut('/api/cut/cloud')).user.id; const change = async (micros) => { const r = await admin('/api/v1/webmaster/wallet/changes', { requestId: `ae05-${Date.now()}`, userId: me, kind: 'adjustment', micros, note: '内部备注：走查' }); assert(!r.error, JSON.stringify(r)); };
    const p = await page('credits', `${C}/?token=${token}`); await p.locator('.tb-points').waitFor(); await change(-93e6); await change(99e6);
    await p.locator('.tb-points').click(); await p.locator('.cr-t tbody tr').first().waitFor(); const go = p.getByRole('button', { name: '刷新', exact: true }); await go.click(); await p.waitForTimeout(1500);
    const tab = async (n) => { await p.locator('.cr-bar').getByText(n, { exact: true }).click(); await p.waitForTimeout(300); return p.locator('.cr-t tbody tr').evaluateAll((v) => v.map((r) => [r.querySelector('button')?.innerText.trim(), r.querySelector('td b')?.innerText.trim()])); };
    const topup = await tab('充值'); const back = await tab('退回'); const all = await tab('全部'); console.log('充值', JSON.stringify(topup)); console.log('退回', back.length); console.log('全部', JSON.stringify(all));
    const adj = all.filter((r) => r[0] === '站长调整').map((r) => r[1]); assert(adj.includes('−93') && adj.includes('+99'), '两笔没有显示'); assert(all.some((r) => r[0] === '注册赠送'), '没有注册赠送');
    const sum = all.reduce((n, r) => n + N(r[1] || '0'), 0); const w = await cut('/api/cut/cloud/wallet'); assert.equal(sum, w.balanceMicros / 1e6 + w.reservedMicros / 1e6, '合计对不上余额'); console.log('合计', sum, '余额', w.balanceMicros / 1e6);
    await p.getByText('站长调整').first().click(); assert(!(await p.locator('body').innerText()).includes('内部备注'), '露出了后台备注'); await shot(p, '90-积分明细-站长调整');
    await t.done();
  } catch (e) { await t.done(e); }
})();
