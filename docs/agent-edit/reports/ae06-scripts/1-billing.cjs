// 按时长计费的界面走查。先用 ae05-scripts 的 up.sh 和 1-setup.cjs。素材不限，期望值按实际时长算；跑完时间线恢复原样。
// 用法 node 1-billing.cjs <工作目录> <截图目录>
(async () => {
  const [, , W, out] = process.argv; const t = await require('../ae05-scripts/lib.cjs')(W, out); const { env, token, A, C, page, shot, books, cut, assert } = t;
  try {
    const p = await page('cut', `${C}/?token=${token}`); await p.locator('.topbar__brand, .timeline').first().waitFor(); await p.waitForTimeout(900);
    if (!await p.locator('.timeline').count()) await p.locator('.draft', { hasText: '霸总归来 第1集' }).click(); await p.locator('.timeline').waitFor(); await p.waitForTimeout(900);
    const box = p.locator('[data-published-agent] textarea'), line = p.locator('[data-measure]'), send = p.locator('[data-chat-send]');
    const say = async (re, name) => { await p.waitForFunction((s) => new RegExp(s).test(document.querySelector('[data-measure]')?.textContent || ''), re); console.log(name, await line.innerText()); };
    await p.locator('.skill-btn').click(); await p.locator('[data-skill="agent-auto-cut"]').click();
    const pid = (await cut('/api/cut/projects')).projects.find((x) => x.name === '霸总归来 第1集').id, project = async () => (await cut('/api/cut/projects/' + pid)).project;
    const shape = async () => JSON.stringify((await project()).tracks.map((x) => [x.kind, (x.clips || []).map((v) => [v.id, v.startUs, v.durationUs])])), zero = await shape();
    // 按时间线现在的长度算出应该显示什么：每分钟 2 积分，不足一分钟按一分钟
    const want = async () => { const us = Math.max(...(await project()).tracks.flatMap((x) => (x.clips || []).map((v) => v.startUs + v.durationUs))), n = Math.ceil(us / 60e6), s = Math.round(us / 1e6); return { cost: n * 2, re: `^约 ${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')} · ${n} 分钟 · ${n * 2} 积分$` }; };
    await say((await want()).re, '原来的时间线');
    // 时间线变长，立刻重新算
    const first = (await project()).media.find((v) => v.kind === 'video'), m = p.locator(`[data-media-id="${first.id}"]`).first(); await m.hover(); await m.getByRole('button', { name: '放进时间线' }).click();
    await p.waitForTimeout(900); const { cost, re } = await want(); assert.notEqual(await shape(), zero); await say(re, '加一段'); await box.fill('把开头空白剪掉，节奏收紧一点'); await p.waitForTimeout(1200); await say(re, '服务器报价');
    for (const w of [1600, 1440, 925]) { await p.setViewportSize({ width: w, height: 1000 }); await p.waitForTimeout(500); await shot(p, `计费-输入框-${w}`); } await p.setViewportSize({ width: 1600, height: 1000 });
    const before = await books(); await send.click(); const last = p.locator('.chat-round').last();
    await last.and(p.locator('[data-agent-status="waiting"]')).waitFor({ timeout: 30000 }); await p.waitForTimeout(1000);
    const held = await books(); assert.equal(held.冻结, cost); assert.equal(before.可用 - held.可用, cost); assert((await last.innerText()).includes(`冻结中 · ${cost} 积分`)); await shot(p, '计费-等确认');
    await last.getByRole('button', { name: '执行', exact: true }).click(); await last.and(p.locator('[data-agent-status="done"]')).waitFor({ timeout: 30000 }); await p.waitForTimeout(1500);
    const done = await books(); assert.equal(done.冻结, 0); assert.equal(before.可用 - done.可用, cost); assert(done.明细.endsWith(' ' + cost) && done.后台.includes(`扣${cost}`), JSON.stringify(done)); assert((await last.innerText()).includes(`已扣 ${cost} 积分`)); console.log(JSON.stringify(done));
    await p.locator('.tb-points').click(); await p.locator('.bal').waitFor(); await p.waitForTimeout(900); await shot(p, '计费-积分明细'); await p.keyboard.press('Escape');
    // 空时间线：说清楚，发不出去
    await last.getByRole('button', { name: '撤销整组', exact: true }).click(); await p.waitForTimeout(900); await box.fill(''); await p.locator('.timeline').click({ position: { x: 700, y: 230 } }); await p.keyboard.press('Control+a'); await p.keyboard.press('Delete'); await p.waitForTimeout(900);
    await box.fill('把开头空白剪掉'); await p.waitForTimeout(900); assert(await send.isDisabled()); await p.locator('.chat-send-slot').hover(); await p.waitForTimeout(300); await shot(p, '计费-空时间线');
    assert((await p.locator('.chat-tip:not([hidden])').innerText()).includes('先把素材放到时间线')); assert.equal((await books()).冻结, 0);
    await box.fill('');
    // 恢复原来的时间线，后面的脚本还要用。光标要离开输入框，否则撤销的是文字
    for (let i = 0; i < 12 && await shape() !== zero; i++) { await p.evaluate(() => document.activeElement?.blur()); await p.keyboard.press('Control+z'); await p.waitForTimeout(500); }
    assert.equal(await shape(), zero, '时间线没有恢复');
    // 后台：按分钟、按素材时长、例子
    const a = await page('admin', A + '/admin/#agents/skills'); await a.locator('input').first().waitFor(); await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter');
    await a.locator('nav').getByText('Agent Skill').click(); await a.getByRole('button', { name: '编辑' }).first().waitFor(); await shot(a, '计费-后台列表');
    await a.getByRole('button', { name: '编辑' }).first().click(); await a.locator('.ag-form').waitFor(); await a.waitForTimeout(500); const pick = async (label, name) => { await a.getByRole('combobox', { name: label }).click(); await a.getByRole('option', { name }).click(); };
    assert((await a.locator('.ag-example').innerText()).includes('3 分 20 秒按 4 分钟，付 8 积分')); await pick('按哪个时长算', '按素材时长'); await a.waitForTimeout(300); await shot(a, '计费-编辑页');
    await t.done();
  } catch (e) { await t.done(e); }
})();
