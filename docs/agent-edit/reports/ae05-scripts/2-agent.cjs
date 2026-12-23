// 第二步：真人流程的每一种结局都走一遍，逐步对账。先跑 1-setup.cjs。
// 用法 HH_BIN=<程序目录> node 2-agent.cjs <工作目录> <截图目录> <a|b>；a 是自动切点的各种结局，b 是另外三个 Skill 和余额不足
const { execFileSync } = require('child_process');
(async () => {
  const [, , W, out, part = 'a'] = process.argv; const t = await require('./lib.cjs')(W, out); const { env, token, C, page, shot, books, cut, admin, fs, assert } = t; const table = [];
  try {
    if (fs.existsSync(W + '/heal')) fs.renameSync(W + '/heal', W + '/heal.old');
    let p = await page('cut', `${C}/?token=${token}`); const open = async () => { await p.locator('.topbar__brand, .timeline').first().waitFor(); await p.waitForTimeout(900); if (!await p.locator('.timeline').count()) await p.locator('.draft', { hasText: '霸总归来 第1集' }).click(); await p.locator('.timeline').waitFor(); await p.waitForTimeout(900); }; await open();
    const pid = (await cut('/api/cut/projects')).projects.find((x) => x.name === '霸总归来 第1集').id; const shape = async () => JSON.stringify((await cut('/api/cut/projects/' + pid)).project.tracks.map((x) => [x.kind, (x.clips || []).map((c) => [c.id, c.startUs, c.durationUs, c.inUs, c.text?.text])]));
    const last = () => p.locator('.chat-round').last(); const at = (s, ms = 20000) => last().and(p.locator(`[data-agent-status="${s}"]`)).waitFor({ timeout: ms }); const b = (n) => last().getByRole('button', { name: n, exact: true });
    const send = async (text) => { await p.locator('[data-published-agent] textarea').fill(text); await p.locator('[data-chat-send]:not(:disabled)').waitFor(); await p.waitForTimeout(500); await p.locator('[data-chat-send]').click(); await p.locator('.chat-request', { hasText: text }).last().waitFor(); };
    const skill = async (id) => { await p.locator('.skill-btn').click(); await p.locator(`[data-skill="${id}"]`).click(); };
    let prev = await books(); const book = async (name, want) => { await p.waitForTimeout(1200); const v = await books(); table.push({ 步骤: name, ...v }); assert.equal(v.冻结, want.held || 0, name + ' 冻结不对'); assert.equal(Math.round((prev.可用 - v.可用) * 1e6) / 1e6, (want.cost || 0) + (want.held || 0) - prev.冻结, name + ' 可用不对'); assert.equal(v.近30天 - prev.近30天, want.cost || 0, name + ' 已用不对'); prev = v; };
    const zero = await shape(); if (part === 'a') {
    await skill('agent-auto-cut');
    await send('把开头空白剪掉，节奏收紧一点'); await p.locator('.chat-round .lookat').last().waitFor(); await shot(p, '30-Agent-看画面'); await at('waiting'); await shot(p, '31-Agent-等你确认'); await book('排好计划，等确认', { held: 2 }); assert.equal(await shape(), zero, '确认前时间线变了');
    await b('执行').click(); await p.waitForTimeout(450); await shot(p, '32-Agent-执行中'); await at('done'); await p.waitForTimeout(700); await shot(p, '33-Agent-完成'); await book('执行完成', { cost: 2 }); assert.notEqual(await shape(), zero);
    await b('撤销整组').click(); await p.waitForTimeout(900); await shot(p, '34-Agent-已撤销'); await book('撤销整组（已完成的不退）', {}); assert.equal(await shape(), zero, '撤销后不一致');
    await send('第二段收短一点'); await at('waiting'); await b('取消').click(); await at('cancelled'); await book('等确认时取消', {});
    await send('慢慢来，看看第一段'); await at('planning'); await p.waitForTimeout(2500); await b('停止').click(); await at('cancelled'); await book('规划中停止', {});
    await send('只回答：现在有几段'); await at('answered'); await book('只回答问题', {});
    await send('模拟拒绝'); await at('failed', 30000); await shot(p, '35-Agent-模型接口拒绝'); await book('模型接口拒绝', {});
    await send('模拟断线，收短第一段'); await at('interrupted', 40000); await shot(p, '36-Agent-中断'); await book('规划中断线', { held: 2 });
    execFileSync('bash', [__dirname + '/up.sh', W], { stdio: 'ignore' }); await p.goto(`${C}/?token=${token}`); await open(); await at('interrupted'); await book('两个程序都重启后', { held: 2 });
    fs.writeFileSync(W + '/heal', '1'); await b('继续').click(); await at('waiting', 30000); await b('执行').click(); await b('停止执行').click(); await at('stopped'); await shot(p, '37-Agent-执行中停止'); await book('重启后继续，执行中停止', {}); assert.equal(await shape(), zero, '停止后不一致');
    } else {
    await skill('agent-captions'); await send('按台词铺一版字幕'); await at('waiting'); await b('执行').click(); await at('done'); await p.waitForTimeout(600); await shot(p, '38-字幕制作-完成'); await book('字幕制作完成', { cost: 2 });
    await skill('agent-audio-polish'); await send('第一段声音小一点，加淡入'); await at('waiting'); await b('执行').click(); await at('done'); await book('音频整理完成', { cost: 2 });
    await skill('agent-render-qc'); await send('检查有没有黑帧'); await at('answered', 30000); await shot(p, '39-成片质检-回答'); await book('成片质检只回答', {});
    const me = await cut('/api/cut/cloud'); const left = prev.可用; await admin('/api/v1/webmaster/wallet/changes', { requestId: 'ae05-' + Date.now(), userId: me.user.id, kind: 'adjustment', micros: -(left - 1) * 1e6, note: '走查：余额不足' }); await p.locator('.tb-points').click(); await p.locator('.bal').waitFor(); await p.getByRole('button', { name: '刷新', exact: true }).click(); await p.waitForTimeout(1200); await shot(p, '41-积分明细'); await p.keyboard.press('Escape');
    await p.locator('[data-published-agent] textarea').fill('再检查一遍'); await p.waitForTimeout(900); assert(await p.locator('[data-chat-send]').isDisabled(), '余额不足还能发送'); await shot(p, '40-余额不足'); const v = await books(); assert.equal(v.可用, 1); table.push({ 步骤: '余额只剩 1，发不出去', ...v });
    await admin('/api/v1/webmaster/wallet/changes', { requestId: 'ae05b-' + Date.now(), userId: me.user.id, kind: 'adjustment', micros: 99e6, note: '走查：补回' });
    }
    console.table(table); fs.writeFileSync(out + `/对账-${part}.json`, JSON.stringify(table, null, 1)); await t.done();
  } catch (e) { console.table(table); await t.done(e); }
})();
