// 普通浏览器（没有桌面宿主）里拖文件和选文件：先读入再导入。用法 node browser.cjs <cut-engine> <dist> <素材目录>
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), { spawn } = require('child_process');
(async () => {
  const [, , bin, ui, M] = process.argv, data = fs.mkdtempSync(os.tmpdir() + '/ae09b-');
  const eng = spawn(bin, ['--data', data, '--ui', ui, '--addr', '127.0.0.1:0']);
  const url = await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }));
  const token = fs.readFileSync(data + '/mcp-token', 'utf8').trim(), H = { 'X-Cut-Token': token };
  const b = await chromium.launch(), c = await b.newPage({ viewport: { width: 1280, height: 720 } }); c.setDefaultTimeout(5000); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
  const req = async (m, p, d) => (await c.request.fetch(url + p, { method: m, headers: H, data: d })).json();
  const made = await req('POST', '/api/cut/projects', { name: '浏览器', ratio: '16:9' }), id = made.id || made.project.id; await req('POST', `/api/cut/projects/${id}/open`); await c.goto(`${url}/?token=${token}`); await c.locator('.lib').waitFor(); await c.waitForTimeout(400);
  const media = async () => (await req('GET', '/api/cut/projects/' + id)).project.media;
  const bytes = fs.readFileSync(M + '/散/甲.mp4').toString('base64');
  await c.locator('[data-lib-group="text"]').click();
  await c.evaluate((s) => { const u = Uint8Array.from(atob(s), (x) => x.charCodeAt(0)), dt = new DataTransfer(); dt.items.add(new File([u], '拖入.mp4')); dt.items.add(new File(['坏'], '坏的.mp4')); const el = document.querySelector('.lib-body'); for (const t of ['dragover', 'drop']) el.dispatchEvent(new DragEvent(t, { bubbles: true, cancelable: true, dataTransfer: dt })); }, bytes);
  await c.waitForTimeout(1500); const a = (await media()).map((m) => m.name).join(), bad = await c.locator('[data-import-failed]').innerText();
  await c.getByRole('button', { name: '导入', exact: true }).click(); const fc = c.waitForEvent('filechooser'); await c.getByRole('menuitem', { name: '导入文件', exact: true }).click(); fs.copyFileSync(M + '/散/乙.mp4', data + '/yi.mp4'); await (await fc).setFiles([data + '/yi.mp4']); // 无头浏览器在英文系统里选不了中文路径，和页面无关
  for (let i = 0; i < 40 && (await media()).length < 2; i++) await c.waitForTimeout(150);
  // 再选同一个文件、取消后再选：每次都要有反应（浏览器版每次读入一份新的副本，所以会多一份）
  const again = async (files) => { await c.getByRole('button', { name: '导入', exact: true }).click(); const w = c.waitForEvent('filechooser'); await c.getByRole('menuitem', { name: '导入文件', exact: true }).click(); const f = await w; if (files) await f.setFiles(files); else await f.element().evaluate((el) => el.dispatchEvent(new Event('cancel'))); };
  const count = async (n) => { for (let i = 0; i < 40 && (await media()).length < n; i++) await c.waitForTimeout(150); return (await media()).length === n; };
  await again([data + '/yi.mp4']); const r1 = await count(3); await again(null); await c.waitForTimeout(1200); await again([data + '/yi.mp4']); const r2 = await count(4); console.log(r1 && r2 ? '通过 重复选择、取消后再选' : '失败 重复选择', r1, r2);
  const z = (await media()).map((m) => m.name).join(); await b.close(); eng.kill(); fs.rmSync(data, { recursive: true, force: true });
  const ok = a === '拖入.mp4' && /坏的/.test(bad) && /损坏/.test(bad) && /重新选择/.test(bad) && z === '拖入.mp4,yi.mp4,yi.mp4,yi.mp4' && r1 && r2; console.log(ok ? '通过' : '失败', a, '|', z, '|', bad.replace(/\n/g, ' ')); process.exit(ok ? 0 : 1);
})().catch((e) => { console.log(e.message); process.exit(1); });
