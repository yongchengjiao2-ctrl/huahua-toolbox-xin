// 由 TestAgentAdminBrowser 启动：后台「识别台词」不选 → 检查提醒 → 选上 → 按次收费的提醒。用法 node agent-admin.cjs <地址> [截图目录]
const { chromium } = require('playwright'); const assert = require('assert'); const fs = require('fs');
const [, , url, out] = process.argv; if (out) fs.mkdirSync(out, { recursive: true });
(async () => {
  const b = await chromium.launch(); const errors = [], flows = [];
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1 }); p.setDefaultTimeout(10000);
  p.on('pageerror', (e) => errors.push(e.message)); p.on('request', (r) => /admin\/workflows/.test(r.url()) && r.method() === 'PUT' && flows.push(JSON.parse(r.postData()).steps.map((s) => s.featureId)));
  const shot = async (n) => { if (!out) return; await p.mouse.move(5, 5); await p.waitForTimeout(400); await p.screenshot({ path: `${out}/AE-04-${n}.jpg`, type: 'jpeg', quality: 86 }); };
  await p.goto(url + '/admin/next/'); await p.locator('input').nth(0).fill('agent_admin'); await p.locator('input[type=password]').fill('Test#2026!'); await p.locator('button[type=submit]').click(); await p.waitForSelector('.adm-shell');
  const row = p.getByRole('row', { name: /字幕制作/ });
  const choose = async (name) => {
    await p.goto(url + '/admin/next/#/agents'); await row.getByRole('button', { name: '编辑' }).click();
    const field = p.getByText('识别台词（可选）').locator('xpath=ancestor::*[.//button][1]'); await field.getByRole('button').first().click().catch(() => field.getByRole('combobox').click());
    if (/listen/.test(String(name))) await shot('9-后台识别台词');
    const n = flows.length; await p.getByRole('option', { name }).click(); await p.getByRole('button', { name: '保存草稿' }).click(); await p.getByText('已保存草稿').first().waitFor(); assert.equal(flows.length, n + 1);
    await p.keyboard.press('Escape'); await p.reload(); await row.getByRole('button', { name: '检查' }).click(); await p.locator('.ag-checks li', { hasText: '识别台词' }).waitFor();
    return p.locator('.ag-checks li', { hasText: '识别台词' }).innerText();
  };
  assert.match(await choose(/不识别/), /请留意[\s\S]*没配识别台词/); await shot('10-后台检查提醒'); await p.getByRole('button', { name: '关闭' }).last().click();
  assert.match(await choose(/listen/), /请留意[\s\S]*建议改用按分钟收费/); await shot('12-后台按次收费提醒');
  assert.deepEqual(flows, [['cut.agent'], ['cut.asr', 'cut.agent']]); assert.deepEqual(errors, []); console.log('PASS'); await b.close();
})().catch((e) => { console.error(e); process.exit(1); });
