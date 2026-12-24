// 素材库与导入走查：真鼠标键盘，桌面版宿主用桩代替（只负责把拖进来的东西换成本机路径，和 MainForm.cs 一样）
// 用法 node walk.cjs <cut-engine> <界面 dist> <素材目录> <截图目录>；窗口大小用 VW、VH 指定
const { chromium } = require('playwright'), fs = require('fs'), os = require('os'), path = require('path'), { spawn } = require('child_process');
(async () => {
  const [, , bin, ui, M, out] = process.argv; const vp = { width: +(process.env.VW || 1600), height: +(process.env.VH || 1000) };
  fs.mkdirSync(out, { recursive: true }); const data = fs.mkdtempSync(os.tmpdir() + '/ae09-'); const res = [], errs = [];
  const eng = spawn(bin, ['--data', data, '--ui', ui, '--addr', '127.0.0.1:0']);
  const url = await new Promise((ok) => eng.stdout.on('data', (d) => { const m = /READY (\S+)/.exec(d); if (m) ok(m[1]); }));
  const token = fs.readFileSync(data + '/mcp-token', 'utf8').trim();
  const b = await chromium.launch(); const ctx = await b.newContext({ viewport: vp }); const c = await ctx.newPage(); c.setDefaultTimeout(4000);
  c.on('pageerror', (e) => errs.push(e.message));
  await c.addInitScript(() => {
    localStorage.setItem('cut-splash-off', '1');
    const on = []; const send = (data) => on.forEach((f) => f({ data })); window.__paths = [];
    window.chrome = Object.assign(window.chrome || {}, { webview: {
      addEventListener: (_, f) => on.push(f), postMessage: () => {},
      postMessageWithAdditionalObjects: (meta) => { const p = window.__paths; if (meta[0] === '{') send({ ...JSON.parse(meta), paths: p }); else send({ type: 'files-dropped', payload: p }); },
    } });
    window.__send = send;
  });
  const api = async (m, p, body) => { const r = await ctx.request.fetch(url + p, { method: m, headers: { 'X-Cut-Token': token }, data: body }); const j = await r.json(); if (!r.ok()) throw Error(p + ' ' + JSON.stringify(j).slice(0, 200)); return j; };
  let pid; const P = async () => (await api('GET', '/api/cut/projects/' + pid)).project;
  // 系统拖放：落在页面上的真实元素，冒泡过程和真的一样
  const drop = (sel, paths) => c.evaluate(([sel, paths]) => {
    window.__paths = paths; const el = document.querySelector(sel), r = el.getBoundingClientRect(), dt = new DataTransfer(); dt.items.add(new File(['x'], 'x.mp4'));
    for (const t of ['dragenter', 'dragover', 'drop']) el.dispatchEvent(new DragEvent(t, { bubbles: true, cancelable: true, dataTransfer: dt, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2 }));
  }, [sel, paths.map((p) => path.join(M, p))]);
  const idle = async () => { await c.waitForTimeout(150); await c.waitForFunction(() => !document.querySelector('[data-import-progress]'), null, { timeout: 20000 }); await c.waitForTimeout(250); };
  const step = async (name, f) => { let r; try { r = await f(); } catch (e) { r = e.message.split('\n')[0].slice(0, 200); } const ok = r === true; res.push(ok); console.log(ok ? '通过' : '失败', name, ok ? '' : String(r)); if (!ok) { await c.screenshot({ path: `${out}/fail-${res.length}.png` }); await c.keyboard.press('Escape'); await c.keyboard.press('Escape'); } };
  const shot = async (n) => { await c.waitForTimeout(300); const o = await c.evaluate(() => document.documentElement.scrollWidth > innerWidth); if (o) errs.push(n + ' 横向溢出'); await c.screenshot({ path: `${out}/${n}.jpg`, type: 'jpeg', quality: 84 }); };
  const fresh = async (name) => { const p = await api('POST', '/api/cut/projects', { name, ratio: '16:9' }); pid = (p.project || p).id; await api('POST', `/api/cut/projects/${pid}/open`); await c.goto(`${url}/?token=${token}`); await c.locator('.lib').waitFor(); await c.waitForTimeout(400); };
  const card = (n) => c.locator(`.as[title^="${n}"]`); const names = async () => (await P()).media.map((m) => m.name.split('.')[0]).join('');
  const clips = async () => (await P()).tracks.flatMap((t) => t.clips); const toast = () => c.locator('.toasts').innerText();

  // ---- 导入 ----
  await c.goto(`${url}/?token=${token}`); await c.locator('.hm').waitFor(); await c.waitForTimeout(400);
  await step('首页拖文件夹：进新建向导，创建后素材都在', async () => {
    await drop('.hm', ['剧组']); await c.locator('.wz-file').waitFor(); await shot('1-首页拖入');
    for (let i = 0; i < 4 && await c.locator('.wz-file, .wz-page').count(); i++) await c.getByRole('button', { name: /下一步|创建|开始/ }).last().click().catch(() => 0);
    await c.locator('.lib').waitFor(); await idle(); pid = (await api('GET', '/api/cut/projects')).activeProjectId; const p = await P(); return p.media.length === 3 || JSON.stringify(p.media.length); });
  await step('文件夹计数含子文件夹', async () => { const t = await c.locator('.mfolder .fcount').first().innerText(); return /^3 /.test(t) || t; });
  await step('刚启动时拖入：引擎还在读草稿也不丢', async () => {
    await fresh('启动'); await ctx.route('**/api/cut/info', async (r) => { await new Promise((k) => setTimeout(k, 1500)); await r.continue(); });
    await c.goto(`${url}/?token=${token}`, { waitUntil: 'commit' }); await c.waitForFunction(() => !!window.__send && !!document.querySelector('.app')); await c.evaluate((p) => window.__send({ type: 'files-dropped', payload: p }), [path.join(M, '散/甲.mp4')]);
    await c.locator('.lib').waitFor(); await ctx.unroute('**/api/cut/info'); await c.waitForTimeout(600); await idle(); return (await names()) === '甲' || await names(); });
  for (const [g, w] of [['music', '音频'], ['text', '文字'], ['fx', '效果'], ['ai', '工具']])
    await step(`停在「${w}」分页时拖到素材栏`, async () => { await fresh('分页' + w); await c.locator(`[data-lib-group="${g}"]`).click(); await drop('.lib-body', ['散/甲.mp4']); await c.waitForTimeout(500); await idle(); return (await names()) === '甲' && await card('甲').isVisible() || await names(); });
  await step('拖到预览和属性栏', async () => { await fresh('别处'); await drop('.stage, .player, .pv, .up > :nth-child(3)', ['散/甲.mp4']); await c.waitForTimeout(500); await idle(); await drop('.insp, .up > :last-child', ['散/乙.mp4']); await c.waitForTimeout(500); await idle(); return (await names()) === '甲乙' || await names(); });
  await step('连着拖三次：排队，一个不少，有进度', async () => {
    await fresh('连拖'); await c.evaluate(() => { window.__seen = []; new MutationObserver(() => { const e = document.querySelector('[data-import-progress] span'); if (e) window.__seen.push(e.textContent); }).observe(document.body, { subtree: true, childList: true, characterData: true }); });
    await drop('.media-tab', ['散/甲.mp4']); await drop('.media-tab', ['剧组']); await drop('.media-tab', ['散/丙.mp4']); await idle(); const seen = await c.evaluate(() => [...new Set(window.__seen)]);
    return [...await names()].sort().join('') === [...'甲海边街口相机丙'].sort().join('') && seen.some((s) => /批/.test(s)) && seen.some((s) => /\d \/ \d/.test(s)) || JSON.stringify([await names(), seen]); });
  await step('拖到一半切到别的草稿，素材仍进原来的草稿', async () => { await fresh('原来'); const old = pid; await drop('.media-tab', ['剧组']); await c.locator('.topbar__brand').click(); await c.waitForTimeout(1800); pid = old; return (await P()).media.length === 3 || String((await P()).media.length); });
  await step('没拿到路径也有提示', async () => { await fresh('空路径'); await drop('.media-tab', []); await c.waitForTimeout(200); return /没有读到文件位置/.test(await toast()) || await toast(); });
  await step('全部失败：不留空文件夹，逐个写明原因', async () => { await drop('.media-tab', ['坏的', '文档']); await c.waitForTimeout(300); await idle(); const t = await c.locator('[data-import-failed]').innerText(); await shot('2-导入失败'); return !(await P()).folders?.length && /坏片/.test(t) && /损坏/.test(t) && /空的/.test(t) && /文档/.test(t) || t; });
  await step('文件修好后点重试，放回原来的文件夹', async () => { const bad = ['坏片', '没拷完'].map((n) => `${M}/坏的/${n}.mp4`), keep = bad.map((f) => fs.readFileSync(f)); bad.forEach((f, i) => fs.copyFileSync(`${M}/散/${'甲乙'[i]}.mp4`, f)); await c.getByRole('button', { name: '重试' }).click(); await c.waitForTimeout(300); await idle(); const p = await P(), t = await c.locator('[data-import-failed]').innerText(); bad.forEach((f, i) => fs.writeFileSync(f, keep[i])); fs.utimesSync(bad[0], 1e9, 1e9); return p.media.length === 2 && p.media.every((m) => m.folder === '坏的') && /1 个没有导入/.test(t) || JSON.stringify([p.media.map((m) => m.folder), t]); });
  await step('拖到时间线：进素材栏也进主轨', async () => { await fresh('时间线'); await drop('.tl-scroll', ['剧组']); await c.waitForTimeout(400); await idle(); await c.waitForTimeout(400); const n = (await clips()).length; return n === 3 && (await P()).media.length === 3 || `${n}`; });

  // ---- 删除 ----
  const setup = async (name) => { await fresh(name); await drop('.media-tab', ['散/甲.mp4', '散/乙.mp4', '散/丙.mp4', '散/音乐.wav', '剧组']); await c.waitForTimeout(300); await idle(); };
  await setup('删除');
  await step('悬停出现删除，没用到的直接删，Ctrl+Z 恢复', async () => { await card('丙').hover(); await c.waitForTimeout(150); if (await card('丙').locator('.as__del').evaluate((e) => getComputedStyle(e).opacity) !== '1') return '没有出现'; await shot('3-悬停'); await card('丙').locator('.as__del').click(); await c.waitForTimeout(400); const a = await names(); await c.keyboard.press('Control+z'); await c.waitForTimeout(500); const ok = !a.includes('丙') && (await names()).includes('丙') && await card('丙').locator('img').evaluate((i) => i.decode().then(() => i.naturalWidth > 0)); return ok || a + '/' + await names(); });
  await step('Ctrl 多选、Shift 连选', async () => { const on = () => c.locator('.as.on').count(); await card('甲').click(); await card('丙').click({ modifiers: ['Control'] }); const x = await on(); await card('甲').click(); await card('丙').click({ modifiers: ['Shift'] }); const y = await on(); return x === 2 && y === 3 || `${x} ${y}`; });
  await step('右键菜单三项；选中三个一起放进时间线', async () => { await card('乙').click({ button: 'right' }); const t = await c.locator('.menu').innerText(); await shot('4-右键菜单'); if (!/放进时间线 3 个[\s\S]*移到文件夹[\s\S]*删除 3 个/.test(t)) return t; await c.locator('.menu').getByRole('menuitem', { name: /放进/ }).click(); await c.waitForTimeout(500); return (await clips()).length === 3; });
  await step('在用的素材：弹窗写明几处，取消不删，确认后一步删掉、一步撤销', async () => {
    await card('甲').dblclick(); await c.waitForTimeout(400); await card('甲').click(); await c.keyboard.press('Delete'); const box = c.locator('.confirm-box'); const t = await box.innerText(); await shot('5-删除确认'); if (!/用了 2 处/.test(t)) return t;
    await box.getByRole('button', { name: '取消' }).click(); if ((await clips()).length !== 4) return '取消却删了'; await c.keyboard.press('Delete'); await box.getByRole('button', { name: /删除素材/ }).click(); await c.waitForTimeout(500);
    const n = (await clips()).length, a = await names(); await c.keyboard.press('Control+z'); await c.waitForTimeout(500); return n === 2 && !a.includes('甲') && (await clips()).length === 4 && (await names()).includes('甲') && fs.existsSync(M + '/散/甲.mp4') || `${n} ${a}`; });
  const canvas = async () => c.locator('.tl-scroll canvas').boundingBox();
  await step('Del 不串：选了素材再点时间线片段，只删片段', async () => { const n = (await P()).media.length; await card('丙').click(); const b = await canvas(); const h = await c.locator('.tl-head[aria-label="轨道头 主轨"]').boundingBox(), y = h.y + h.height / 2; await c.mouse.click(b.x + 60, y); await c.waitForTimeout(200); const on = await c.locator('.as.on').count(); await c.keyboard.press('Delete'); await c.waitForTimeout(500); const ok = on === 0 && (await clips()).length === 3 && (await P()).media.length === n; const m = `${on} ${(await clips()).length} ${(await P()).media.length}/${n}`; await c.keyboard.press('Control+z'); await c.waitForTimeout(400); return ok || m; });
  await step('Del 不串：点时间线空白或刻度以后按 Del，什么都不删', async () => { const n = (await P()).media.length; await card('丙').click(); const b = await canvas(); await c.mouse.click(b.x + b.width - 40, b.y + 12); await c.keyboard.press('Delete'); await c.waitForTimeout(400); return (await P()).media.length === n && (await clips()).length === 4; });
  await step('选了片段再点素材按 Del，只问素材', async () => { const b = await canvas(); await card('音乐').click(); await c.keyboard.press('Delete'); await c.waitForTimeout(400); const ok = !(await names()).includes('音乐') && (await clips()).length === 4; await c.keyboard.press('Control+z'); await c.waitForTimeout(400); return ok; });
  await step('在搜索框里按 Del 不删素材', async () => { const n = (await P()).media.length; await card('丙').click(); await c.locator('.lib .srch input').click(); await c.keyboard.press('Delete'); await c.waitForTimeout(300); return (await P()).media.length === n; });
  await step('切走分页后按 Del 不删看不见的素材', async () => { const n = (await P()).media.length; await card('丙').click(); await c.locator('[data-lib-group="text"]').click(); await c.keyboard.press('Delete'); await c.waitForTimeout(300); await c.locator('[data-lib-group="media"]').click(); return (await P()).media.length === n; });
  await step('右键移到文件夹', async () => { await card('丙').click({ button: 'right' }); await c.locator('.menu').getByRole('menuitem', { name: /移到文件夹/ }).click(); await c.waitForTimeout(200); await c.locator('.menu').getByRole('menuitem', { name: '剧组 / 第二天' }).click(); await c.waitForTimeout(400); return (await P()).media.find((m) => m.name === '丙.mp4').folder === '剧组/第二天' && /^4 /.test(await c.locator('.mfolder .fcount').first().innerText()); });
  await step('锁定的轨道上在用：拒绝并说明', async () => { const t = (await P()).tracks.find((x) => x.main); await api('POST', `/api/cut/projects/${pid}/ops`, { ops: [{ type: 'set_track', args: { trackId: t.id, locked: true } }] }); await c.waitForTimeout(500); await card('甲').click(); await c.keyboard.press('Delete'); await c.waitForTimeout(300); const s = await toast(); await api('POST', `/api/cut/projects/${pid}/ops`, { ops: [{ type: 'set_track', args: { trackId: t.id, locked: false } }] }); await c.waitForTimeout(500); return /锁定的轨道/.test(s) && (await names()).includes('甲') || s; });
  await step('删除文件夹：只删分组', async () => { const f = c.locator('.mfolder').first(); await f.hover(); await f.locator('[title="删除文件夹"]').click(); await shot('6-删除文件夹'); await c.getByRole('button', { name: '只删分组' }).click(); await c.waitForTimeout(400); const p = await P(); const ok = !p.folders?.length && p.media.length === 7; await c.keyboard.press('Control+z'); await c.waitForTimeout(400); return ok || JSON.stringify([p.folders, p.media.length]); });
  await step('删除文件夹：连同素材和片段', async () => { const f = c.locator('.mfolder').first(); await f.hover(); await f.locator('[title="删除文件夹"]').click(); await c.getByRole('button', { name: '连同素材移除' }).click(); await c.waitForTimeout(400); const p = await P(), n = (await clips()).length; await c.keyboard.press('Control+z'); await c.waitForTimeout(400); const q = await P(); return p.media.length === 3 && n === 3 && !p.folders?.length && q.media.length === 7 && (await clips()).length === 4 || JSON.stringify([p.media.length, n, q.media.length]); });
  await step('删掉封面素材后封面换成别的', async () => { const p = await P(); const cv = p.media.find((m) => m.id === p.cover); await card(cv.name.split('.')[0]).click(); await c.keyboard.press('Delete'); await c.getByRole('button', { name: /删除素材和/ }).click(); await c.waitForTimeout(500); const q = await P(); return q.cover !== p.cover && q.media.some((m) => m.id === q.cover) || JSON.stringify([p.cover, q.cover]); });
  await step('快捷键列表写了', async () => { await c.keyboard.press('Escape'); await c.keyboard.press('Shift+Slash'); await c.waitForTimeout(300); const t = await c.locator('.cut-keys').innerText(); await c.keyboard.press('Escape'); return /移除选中的素材/.test(t); });
  await step('素材的删除键可以单独改：新键有效、旧键无效，片段的 Delete 不变', async () => {
    const s = await api('GET', '/api/cut/settings'); await api('PUT', '/api/cut/settings', { ...s, shortcuts: { 'media.delete': 'x', 'media.delete.alt': '' } }); await c.waitForTimeout(300); const n = (await P()).media.length;
    await card('乙').click({ button: 'right' }); const k = await c.locator('.menu .danger kbd').innerText(); await c.keyboard.press('Escape'); await card('音乐').click(); await c.keyboard.press('Delete'); await c.waitForTimeout(300); const old = (await P()).media.length; await c.keyboard.press('x'); await c.waitForTimeout(400); const now = (await P()).media.length;
    await c.keyboard.press('Control+z'); await c.waitForTimeout(300); const m = (await clips()).length, b = await canvas(), h = await c.locator('.tl-head[aria-label="轨道头 主轨"]').boundingBox(); await c.mouse.click(b.x + 60, h.y + h.height / 2); await c.keyboard.press('x'); await c.waitForTimeout(200); const kept = (await clips()).length === m; await c.keyboard.press('Delete'); await c.waitForTimeout(400); const cut = (await clips()).length === m - 1;
    await api('PUT', '/api/cut/settings', s); return k === 'X' && old === n && now === n - 1 && kept && cut || JSON.stringify([k, n, old, now, kept, cut]); });
  await shot('7-结束');
  await b.close(); eng.kill(); fs.rmSync(data, { recursive: true, force: true });
  const bad = res.filter((x) => !x).length; console.log(`${vp.width}×${vp.height}：${res.length - bad}/${res.length} 通过；${errs.length ? '页面报错 ' + [...new Set(errs)].join(' | ') : '没有页面报错和横向溢出'}`); process.exit(bad || errs.length ? 1 : 0);
})().catch((e) => { console.log(e); process.exit(1); });
