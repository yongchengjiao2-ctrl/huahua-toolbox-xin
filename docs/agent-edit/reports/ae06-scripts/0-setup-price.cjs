// 「一次设好」的价格：没定过的填默认价，定过的显示现在的价，保存后原样保留。要用全新的工作目录。
// 用法 node 0-setup-price.cjs <工作目录> <截图目录>
(async () => {
  const [, , W, out] = process.argv; const t = await require('../ae05-scripts/lib.cjs')(W, out); const { env, A, page, shot, admin, assert } = t; const S = '/api/v1/cut/admin/';
  const price = async (id) => (await admin(S + 'edit-skills')).skills.find((s) => s.id === id).pricing;
  try {
    await admin(S + 'channels', { id: 'demo', name: '我的模型', directory: 'manual', baseUrl: 'https://api.demo-model.test/v1', credential: 'sk-demo-1', models: [{ id: 'demo-vision', kind: 'text', protocol: 'chat', capability: 'title', basePrice: 1, multiplier: 1 }, { id: 'demo-asr', kind: 'audio', protocol: 'transcriptions', capability: 'asr', basePrice: 1, multiplier: 1 }] }, 'PUT');
    const old = { 'agent-captions': { unit: 'call', points: 7, basis: 'input', rounding: 'ceil' }, 'agent-audio-polish': { unit: 'minute', points: 3, basis: 'input', rounding: 'exact' } };
    for (const [id, pricing] of Object.entries(old)) { const v = await admin(S + 'edit-skills'); await admin(S + 'edit-skills?draft=1', { rev: v.rev, skill: { ...v.skills.find((s) => s.id === id), pricing } }, 'PUT'); }
    const a = await page('admin', A + '/admin/'); await a.locator('input').first().waitFor(); await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter'); await a.locator('nav').getByText('Agent Skill').click();
    await a.getByRole('button', { name: '一次设好' }).click(); const d = a.getByRole('dialog'); await d.locator('.ag-price').first().waitFor(); const read = async (n) => [await d.getByLabel(n + '的价格').inputValue(), (await d.getByRole('combobox', { name: n + '的收费方式' }).innerText()).trim()];
    const seen = Object.fromEntries(await Promise.all(['自动切点', '字幕制作', '音频整理', '成片质检'].map(async (n) => [n, await read(n)]))); console.log(JSON.stringify(seen));
    assert.deepEqual(seen, { 自动切点: ['2', '按分钟'], 字幕制作: ['7', '按次'], 音频整理: ['3', '按分钟'], 成片质检: ['2', '按分钟'] });
    await d.getByRole('combobox').first().click(); await a.getByRole('option').filter({ hasText: 'demo-vision' }).first().click(); for (const w of [1600, 1440, 925]) { await a.setViewportSize({ width: w, height: 1000 }); await shot(a, `计费-一次设好-${w}`); }
    const over = await d.evaluate((el) => [...el.querySelectorAll('.ag-price > *')].some((x) => x.getBoundingClientRect().right > el.getBoundingClientRect().right - 8)); assert(!over, '价格一栏超出弹窗');
    await d.getByRole('button', { name: '保存' }).click(); await d.waitFor({ state: 'detached', timeout: 20000 });
    for (const [id, p] of Object.entries(old)) assert.deepEqual(await price(id), p); assert.deepEqual(await price('agent-auto-cut'), { unit: 'minute', points: 2, basis: 'output', rounding: 'ceil' });
    await t.done();
  } catch (e) { await t.done(e); }
})();
