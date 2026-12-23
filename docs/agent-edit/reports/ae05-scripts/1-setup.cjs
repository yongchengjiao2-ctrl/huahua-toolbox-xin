// 第一步：空数据 → 后台加渠道 → 一次设好 4 个 Skill → 发布 → 剪辑端登录、建项目、导入素材。
// 用法 node 1-setup.cjs <工作目录> <截图目录> <素材目录>
(async () => {
  const [, , W, out, media] = process.argv; const t = await require('./lib.cjs')(W, out); const { env, token, A, C, page, shot, fs, assert } = t;
  try {
    const a = await page('admin', A + '/admin/'); await a.locator('input').first().waitFor(); await shot(a, '01-后台登录');
    await a.locator('input').nth(0).fill(env.HUAHUA_ADMIN_USER); await a.locator('input').nth(1).fill(env.HUAHUA_ADMIN_PASSWORD); await a.keyboard.press('Enter'); await a.locator('nav').getByText('Agent Skill').waitFor(); await a.waitForTimeout(1200); await shot(a, '02-后台总览');
    await a.locator('nav').getByText('渠道、模型与成本').click(); const f = a.frameLocator('iframe').first(); await f.locator('#new').waitFor(); await a.waitForTimeout(800); await shot(a, '03-渠道-还没有');
    await f.locator('#new').click(); await f.getByRole('button', { name: '其他网站' }).click(); await f.locator('#name').fill('我的模型'); await f.locator('#customURL').fill('https://api.demo-model.test/v1'); await f.locator('#channelKey').fill('sk-demo-123456'); await shot(a, '04-渠道-填地址和密钥');
    await f.locator('#pick').click(); for (const m of ['demo-vision', 'demo-asr']) { await f.locator('#search').fill(m); await f.locator('#manual').click(); } await shot(a, '05-渠道-加模型');
    await f.locator('#choose').click(); await f.locator('#models .row').nth(1).scrollIntoViewIfNeeded(); await shot(a, '06-渠道-选好的模型'); await f.locator('#save').click(); await f.locator('article').waitFor(); await a.getByText('1 / 1').waitFor(); await shot(a, '07-渠道-已保存');
    await a.locator('nav').getByText('Agent Skill').click(); await a.getByRole('button', { name: '一次设好' }).waitFor(); await shot(a, '08-Skill-列表');
    await a.getByRole('button', { name: '一次设好' }).click(); const d = a.getByRole('dialog'); const pick = async (n, name) => { await d.getByRole('combobox').nth(n).click(); await a.getByRole('option').filter({ hasText: name }).first().click(); };
    await a.waitForTimeout(500); await pick(0, 'demo-vision'); await pick(1, 'demo-asr'); await shot(a, '09-Skill-一次设好'); await d.getByRole('button', { name: '保存' }).click(); await d.waitFor({ state: 'detached', timeout: 20000 }); await a.waitForTimeout(700); await shot(a, '10-Skill-待发布');
    await a.getByRole('button', { name: '编辑' }).first().click(); await a.locator('.ag-form').waitFor(); await a.waitForTimeout(500); await shot(a, '11-Skill-编辑'); await a.keyboard.press('Escape'); await a.waitForTimeout(400);
    await a.getByRole('button', { name: '发布更新' }).first().click(); const box = a.locator('.ag-now').locator('xpath=..'); const say = async () => (await a.locator('.ag-now').innerText()).replace(/\n+/g, ' ');
    const act = async (name, n) => {
      await box.getByRole('button', { name, exact: true }).click(); await a.waitForTimeout(400);
      if (await d.count()) { const c = d.getByRole('checkbox'); if (await c.count()) await c.first().check(); await shot(a, n); await d.getByRole('button', { name, exact: true }).click(); } await a.waitForTimeout(900);
    };
    await box.getByRole('button', { name: '预览', exact: true }).waitFor(); await shot(a, '12-发布-1预览'); await act('预览'); await shot(a, '13-发布-2灰度'); await act('开始灰度', '13b-发布-确认灰度'); await shot(a, '14-发布-3等同步');
    const c = await page('cut', `${C}/?token=${token}`); await c.locator('.tb-points').waitFor(); await c.waitForTimeout(700); await shot(c, '15-剪辑端-首页');
    await c.locator('.tb-points').click(); await c.getByLabel('账号', { exact: true }).last().fill(env.HUAHUA_ADMIN_USER); await c.getByLabel('密码').fill(env.HUAHUA_ADMIN_PASSWORD); await shot(c, '16-剪辑端-登录');
    await c.keyboard.press('Enter'); await c.locator('.bal').waitFor(); await c.waitForTimeout(1200); await shot(c, '17-剪辑端-积分'); await c.keyboard.press('Escape');
    await a.bringToFront(); await box.getByRole('button', { name: '验收通过' }).waitFor({ timeout: 25000 }); await shot(a, '18-发布-4验收'); await act('验收通过', '18b-发布-确认验收'); await shot(a, '19-发布-5全量'); await act('发布给所有用户', '19b-发布-确认全量'); await a.waitForTimeout(3500); await shot(a, '20-发布-完成'); assert((await say()).includes('已经发布完'));
    await c.bringToFront(); await c.getByRole('button', { name: '新建项目' }).first().click(); const w = c.getByRole('dialog').last(); await w.getByLabel('名称').fill('霸总归来 第1集'); await c.getByRole('button', { name: '下一步' }).click();
    const [fc] = await Promise.all([c.waitForEvent('filechooser'), c.getByRole('button', { name: '选择文件', exact: true }).click()]); const files = fs.readdirSync(media).filter((x) => /\.(mp4|mp3|wav)$/.test(x)); await fc.setFiles(files.map((x) => ({ name: x, mimeType: 'application/octet-stream', buffer: fs.readFileSync(media + '/' + x) }))); // 浏览器在隔离环境里读不到路径，直接给内容
    await c.locator('.wz-file').nth(files.length - 1).waitFor({ timeout: 30000 }); await shot(c, '21-剪辑端-选素材'); await c.getByRole('button', { name: '创建项目' }).click(); await c.locator('[data-media-id]').nth(files.length - 1).waitFor({ timeout: 30000 }); await c.waitForTimeout(1500); await shot(c, '22-剪辑端-新草稿');
    for (const n of ['归来·庭院回身', '花径长廊', '茶室对话']) { const m = c.locator('[data-media-id]', { hasText: n }).first(); await m.hover(); await m.getByRole('button', { name: '放进时间线' }).click(); await c.waitForTimeout(700); }
    await c.mouse.move(700, 700); await c.waitForTimeout(800); await shot(c, '23-剪辑端-放进时间线');
    await c.locator('.skill-btn').click(); await c.waitForTimeout(300); await shot(c, '24-剪辑端-选Skill'); assert.equal(await c.locator('[data-skill^="agent-"]').count(), 4); await c.keyboard.press('Escape');
    console.log(JSON.stringify(await t.books())); await t.done();
  } catch (e) { await t.done(e); }
})();
