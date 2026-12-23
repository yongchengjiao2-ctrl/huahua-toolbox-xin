// MCP：照「设置 → MCP 连接 → 手动配置」里显示的原文启动，读草稿、交一份计划、在界面点执行，再撤销。
// 用法 node 4-mcp.cjs <工作目录> <截图目录>；先跑过 1-setup.cjs（要有草稿）
const { spawn } = require('child_process');
(async () => {
  const [, , W, out] = process.argv; const t = await require('./lib.cjs')(W, out); const { C, token, page, shot, assert } = t; let c;
  try {
    const p = await page('cut', `${C}/?token=${token}`); await p.waitForTimeout(1200);
    if (!(await p.locator('.timeline').count())) await p.locator('.draft').first().click(); await p.waitForSelector('.timeline');
    await p.locator('.tb-mcp').click();
    const cfg = JSON.parse(await p.getByLabel('MCP 手动配置').innerText()).mcpServers['huahua-cut'];
    c = spawn(cfg.command, cfg.args, { env: { ...process.env, ...cfg.env } }); let buf = '', id = 0; const wait = {};
    c.stdout.on('data', (d) => { buf += d; for (let i; (i = buf.indexOf('\n')) >= 0;) { const l = buf.slice(0, i); buf = buf.slice(i + 1); if (l.trim()) { const m = JSON.parse(l); wait[m.id]?.(m); } } });
    const rpc = (method, params) => new Promise((r) => { wait[++id] = r; c.stdin.write(JSON.stringify({ jsonrpc: '2.0', id, method, params }) + '\n'); });
    const call = async (name, args = {}) => { const r = (await rpc('tools/call', { name, arguments: args })).result; const s = r.content.map((x) => x.text || `[${x.type}]`).join('\n'); if (r.isError) throw Error(name + '：' + s); return s; };
    await rpc('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'Claude Code', version: '1' } });
    c.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');
    const tools = (await rpc('tools/list', {})).result.tools; console.log('工具', tools.length); if (process.env.LIST) console.log(tools.map((x) => x.name).join(' '), JSON.stringify(tools.find((x) => x.name === 'submit_edit_plan').inputSchema).slice(0, 1500));
    console.log((await call('get_editor_info')).slice(0, 300)); const list = await call('list_projects'); console.log(list.slice(0, 300));
    await p.waitForTimeout(6000); assert.match(await p.locator('.set-body, .settings, body').first().innerText(), /已连接/); await shot(p, '50-MCP-已连接');
    if (!process.env.LIST) {
      const pid = JSON.parse(list).projects[0].id;
      await p.goto(`${C}/?token=${token}`); await p.waitForTimeout(800); if (!(await p.locator('.timeline').count())) await p.locator('.draft').first().click(); await p.waitForSelector('.timeline');
      const texts = async () => JSON.stringify(JSON.parse(await call('get_project', { projectId: pid }))).split('第一集').length - 1; const before = await texts();
      console.log((await call('submit_edit_plan', { projectId: pid, title: '加一个片头标题', summary: '前 2 秒放标题', steps: [{ label: '写标题', group: '包装', op: { type: 'add_text', args: { text: '第一集', startUs: 0, durationUs: 2000000 } } }] })).slice(0, 200));
      const run = p.getByRole('button', { name: /^(执行|开始执行|确认执行)/ }).first(); await run.waitFor(); await shot(p, '51-MCP-等你执行'); await run.click();
      for (let i = 0; i < 40 && (await texts()) === before; i++) await p.waitForTimeout(200); assert.equal(await texts(), before + 1); await p.waitForTimeout(1200); await shot(p, '52-MCP-已执行');
      await p.getByRole('button', { name: /撤销整组/ }).last().click(); for (let i = 0; i < 20 && (await texts()) !== before; i++) await p.waitForTimeout(200); assert.equal(await texts(), before); console.log('计划执行和撤销都对');
    }
    c.kill(); await t.done();
  } catch (e) { c?.kill(); await t.done(e); }
})();
