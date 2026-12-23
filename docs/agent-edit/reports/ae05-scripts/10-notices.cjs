// 空项目、只有素材、两个窗口同时发送时，对话里写的是不是实际情况。先跑过 1-setup.cjs。
// 用法 node 10-notices.cjs <工作目录> <截图目录> [look]；look 只看不判断，用来对照改之前的样子
(async () => {
  const [, , W, out, look] = process.argv; const t = await require('./lib.cjs')(W, out); const { token, C, ctx, page, shot, cut, books, assert } = t; const ok = (v, m) => look ? console.log(v ? '对 ' : '不对', m) : assert(v, m);
  const post = async (path, data) => { const r = await ctx.request.post(C + path, { headers: { 'X-Cut-Token': token }, data }); const v = await r.json(); assert(r.ok(), path + JSON.stringify(v)); return v; };
  const SKILLS = ['agent-auto-cut', 'agent-captions', 'agent-audio-polish', 'agent-render-qc'];
  try {
    const list = (await cut('/api/cut/projects')).projects; const full = list.find((x) => x.name === '霸总归来 第1集'); const src = (await cut('/api/cut/projects/' + full.id)).project;
    const make = async (name) => { const v = await post('/api/cut/projects', { name, ratio: '9:16' }); return (v.project || v).id; };
    const open = async (p, name) => { await p.goto(`${C}/?token=${token}`); await p.waitForTimeout(900); if (await p.locator('.timeline').count()) { await p.locator('.topbar__brand, [aria-label="返回首页"]').first().click(); await p.waitForTimeout(500); } await p.locator('.draft', { hasText: name }).first().click(); await p.locator('.timeline').waitFor(); await p.waitForTimeout(900); };
    const skill = async (p, id) => { await p.locator('.skill-btn').click(); await p.locator(`[data-skill="${id}"]`).click(); };
    const fill = async (p, text) => { await p.locator('[data-published-agent] textarea').fill(text); await p.locator('[data-chat-send]:not(:disabled)').waitFor(); await p.waitForTimeout(500); };
    const held = async () => (await cut('/api/cut/cloud/wallet')).reservedMicros;
    const p = await page('one', C); const stamp = Date.now() % 1e5;
    const empty = '空项目' + stamp; await make(empty); await open(p, empty);
    for (const id of SKILLS) {
      await skill(p, id); await fill(p, '收紧节奏'); await p.locator('[data-chat-send]').click(); await p.waitForTimeout(1500);
      const say = (await p.locator('[data-published-agent] [role=alert]').allInnerTexts()).join(' '); console.log(id, '空项目：', say); ok(/还没有素材/.test(say) && /导入/.test(say), id + ' 没说清原因'); ok(!await held(), id + ' 冻结了积分'); ok(await p.locator('[data-published-agent] textarea').inputValue() === '收紧节奏', id + ' 要求丢了');
      if (id === SKILLS[0]) await shot(p, 'n1-空项目');
    }
    const lib = '只有素材' + stamp; const lid = await make(lib); await post(`/api/cut/projects/${lid}/media`, { paths: [src.media.find((m) => m.kind === 'video').path] }); await open(p, lib);
    for (const id of SKILLS) {
      const n = await p.locator('.chat-round').count(); await skill(p, id); await fill(p, '收紧节奏'); await p.locator('[data-chat-send]').click(); await p.locator('.chat-round').nth(n).waitFor(); await p.waitForTimeout(3500);
      const r = p.locator('.chat-round').last(); console.log(id, '只有素材：', await r.getAttribute('data-agent-status'), (await r.innerText()).replace(/\s+/g, ' ').slice(0, 160)); if (id === SKILLS[0]) await shot(p, 'n2-只有素材');
      const b = r.getByRole('button', { name: '取消', exact: true }); if (await b.count()) { await b.click(); await p.waitForTimeout(900); }
    }
    // 两个窗口：同时按发送
    const q = await page('two', C); await open(p, full.name); await open(q, full.name); const w0 = await cut('/api/cut/cloud/wallet'); const say = ['慢慢来，看看第一段', '慢慢来，看看第二段']; const before = [await p.locator('.chat-round').count(), await q.locator('.chat-round').count()];
    for (const [i, x] of [p, q].entries()) { await skill(x, SKILLS[0]); await fill(x, say[i]); }
    await Promise.all([p, q].map((x) => x.locator('[data-chat-send]').click())); await p.waitForTimeout(2600); const rows = async (x, n) => (await x.locator('.chat-round').allInnerTexts()).slice(n).map((s) => s.replace(/\s+/g, ' ').slice(0, 200));
    const seen = [await rows(p, before[0]), await rows(q, before[1])]; console.log('窗口一', seen[0]); console.log('窗口二', seen[1]); const runs = (await cut(`/api/cut/agent/runs?projectId=${full.id}`).catch(() => ({}))).runs; console.log('正在规划', runs && runs.filter((r) => r.status === 'planning').length);
    const lost = seen.findIndex((v) => v.some((s) => /这次没有开始/.test(s))); ok(lost >= 0, '输的窗口没有说明'); const L = [p, q][Math.max(0, lost)], O = [p, q][lost === 0 ? 1 : 0]; await shot(L, 'n3-两个窗口-没开始的'); await shot(O, 'n4-两个窗口-另一个');
    if (lost >= 0) { const s = seen[lost].find((v) => /这次没有开始/.test(v)); ok(s.includes('已有任务在进行') && /退回/.test(s) && s.includes(say[lost]), '说明不完整：' + s); }
    ok(!seen.flat().some((s) => s.includes('历史对话')), '出现了没有内容的历史对话');
    const w1 = await cut('/api/cut/cloud/wallet'); ok(w1.reservedMicros - w0.reservedMicros <= 2e6, '两边都冻结着'); await O.locator('.chat-round').getByRole('button', { name: '停止', exact: true }).last().click(); await p.waitForTimeout(2000);
    const w2 = await cut('/api/cut/cloud/wallet'); ok(w2.balanceMicros === w0.balanceMicros && !w2.reservedMicros, '停止后积分对不上'); console.log(w0.balanceMicros, w1.balanceMicros, w2.balanceMicros);
    // 重新打开后，以前的对话都还在
    const kept = await O.locator('.chat-round').count(); await open(O, full.name); await O.waitForTimeout(1500); const after = await rows(O, 0); console.log('重开前后', kept, after.length); ok(after.length >= kept - 1, '历史少了'); ok(!after.some((s) => s.includes('历史对话')), '重开后出现空的历史对话'); await shot(O, 'n5-重新打开'); console.log(JSON.stringify(await books()));
    await t.done();
  } catch (e) { await t.done(e); }
})();
