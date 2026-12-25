// 快捷键走查：真实鼠标键盘。用法 node walk.cjs <cut-engine> <界面 dist> <素材目录：甲乙丙.mp4> <输出目录>，窗口大小用 VW、VH（默认 1600×1000）
const { chromium } = require('playwright'), { spawn } = require('child_process'), fs = require('fs'), os = require('os'), path = require('path');
const [, , BIN, UI, MEDIA, OUT] = process.argv, VW = +(process.env.VW || 1600), VH = +(process.env.VH || 1000), US = 1e6;
fs.mkdirSync(OUT, { recursive: true });
const DATA = fs.mkdtempSync(path.join(os.tmpdir(), 'ae12-')), FILE = DATA + '/settings.json';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let proc, C, token; const errors = [], res = [];
const start = async (port) => {
  proc = spawn(BIN, ['--data', DATA, '--ui', UI, '--addr', '127.0.0.1:' + port], { stdio: 'ignore' });
  for (let i = 0; i < 100; i++) { await sleep(100); try { const j = JSON.parse(fs.readFileSync(DATA + '/engine.json')); if (JSON.stringify(j).includes(String(port)) && (await fetch(`http://127.0.0.1:${port}/api/cut/settings`, { headers: { 'X-Cut-Token': j.token } })).ok) { token = j.token; C = 'http://127.0.0.1:' + port; return; } } catch {} }
  throw Error('引擎没有启动');
};
const stop = async () => { const done = new Promise((r) => proc.once('exit', r)); proc.kill('SIGTERM'); await done; };
const api = async (p, body, method) => { const r = await fetch(C + p, { method: method || (body ? 'POST' : 'GET'), headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) }); const j = await r.json(); if (!r.ok) throw Error(p + JSON.stringify(j).slice(0, 200)); return j; };
(async () => {
  const port = 21000 + Math.floor(Math.random() * 3000) * 2; await start(port);
  const made = await api('/api/cut/projects', { name: '快捷键走查', ratio: '16:9' }), id = (made.project || made).id;
  await api(`/api/cut/projects/${id}/media`, { paths: ['甲', '乙', '丙'].map((n) => `${MEDIA}/${n}.mp4`) });
  const P = async () => (await api('/api/cut/projects/' + id)).project;
  const media = (await P()).media, mid = (n) => media.find((m) => m.name.startsWith(n)).id;
  const T0 = ['甲', '乙', '丙'].map((n, i) => ({ type: 'add_clip', args: { mediaId: mid(n), startUs: i * 6 * US } }));
  await api(`/api/cut/projects/${id}/ops`, { label: '准备', ops: [...T0, { type: 'add_track', args: { kind: 'video' } }, { type: 'add_track', args: { kind: 'text' } }] });
  const b = await chromium.launch(); let c;
  const open = async () => {
    c = await (await b.newContext({ viewport: { width: VW, height: VH } })).newPage(); c.setDefaultTimeout(5000);
    c.on('pageerror', (e) => errors.push(e.message)); await c.addInitScript(() => localStorage.setItem('cut-splash-off', '1'));
    await c.goto(`${C}/?token=${token}`); await sleep(900); if (!(await c.locator('.timeline').count())) await c.locator('.draft').first().click(); await c.locator('.tl-scroll canvas').waitFor(); await sleep(700);
  };
  const step = async (name, f) => { let why; try { const r = await f(); why = r === true ? '' : String(r); } catch (e) { why = e.message.slice(0, 300); } res.push([why ? '失败' : '通过', name, why]); console.log(...res.at(-1)); if (why) await c.screenshot({ path: `${OUT}/fail-${res.length}-${VW}.png` }); };
  const shot = (n) => c.screenshot({ path: `${OUT}/${n}-${VW}.jpg`, type: 'jpeg', quality: 82 });
  const press = async (k) => { await c.keyboard.press(k); await sleep(170); };
  const settings = async () => { await c.getByRole('button', { name: '设置', exact: true }).click(); await c.locator('.set-nav').getByText('剪辑与素材').click(); await c.locator('.sk').waitFor(); };
  const close = async () => { await c.locator('.set-x').click(); await c.locator('.set').waitFor({ state: 'detached' }); };
  const row = (k) => c.locator(`.sk-row[data-key="${k}"]`), cap = (k) => row(k).locator('.sk-key').innerText();
  const record = async (k, key) => { await row(k).locator('.sk-key').click(); await press(key); };
  const saved = () => (fs.existsSync(FILE) && JSON.parse(fs.readFileSync(FILE)).shortcuts) || {};

  // ---------- 每个操作的效果怎么看 ----------
  const text = async (s) => (await c.locator(s).allInnerTexts())[0] || '';
  const main = async () => (await P()).tracks.find((t) => t.main).clips.map((x) => [x.id, x.startUs, x.durationUs]).join('|');
  const all = async () => JSON.stringify((await P()).tracks);
  const time = () => text('.tc'), zoom = () => c.locator('.tl-zoom input').inputValue(), picked = () => text('.tl-selinfo');
  const count = async () => (await P()).tracks.flatMap((t) => t.clips).length, playing = () => c.locator('.playbtn').getAttribute('aria-label');
  const order = async () => (await P()).tracks.map((t) => t.id).join(), modal = () => c.locator('.hh-layer, .modal-mask').count(), help = () => c.locator('.cut-keys').count();
  const geo = async () => { const z = Math.exp(+(await zoom())), g = await c.locator('.tl-scroll canvas').boundingBox(), sl = await c.locator('.tl-scroll').evaluate((e) => e.scrollLeft); return { X: (s) => g.x + 8 + s * z - sl, g }; };
  const heads = () => c.locator('.tl-head:not(.lane)');
  const seek = async (s) => { const { X, g } = await geo(); await c.mouse.click(X(s), g.y + 12); await sleep(80); };
  const pick = async () => { const p = await P(), i = p.tracks.findIndex((t) => t.main), h = await heads().nth(i).boundingBox(), { X } = await geo(); await c.mouse.click(X(1), h.y + h.height / 2); await sleep(80); };
  /** 1280×720 的时间线放不下全部轨道，先滚到最上面再点轨道头 */
  const top = () => c.locator('.tl-scroll').evaluate((x) => { x.scrollTop = 0; });
  const undo = async () => { await c.getByRole('button', { name: '撤销', exact: true }).click(); await sleep(170); };
  const base = async () => { await seek(3); await pick(); };
  const spots = () => c.locator('.pane').evaluateAll((l) => l.map((x) => x.getAttribute('style')).join());
  const unmove = async () => { await c.locator('.pane[data-pane="tl"] .pane-grip').click(); await c.getByRole('menuitem', { name: '恢复默认布局' }).click(); await sleep(200); };
  const alone = async () => { if (await c.locator('.tb-agent').getAttribute('aria-pressed') === 'true') { await c.locator('.tb-agent').click(); await sleep(200); } await base(); }; // 收起计划面板，左右才放得下
  const edit = { prep: base, see: main, back: undo };
  const tool = () => c.locator('.tl-sel > button').first().getAttribute('data-tool'), useTool = async (n) => { await c.locator('.tl-sel > button').first().click(); await c.locator('.tl-toolmenu').getByRole('menuitemradio', { name: n }).first().click(); await sleep(120); };
  const unzone = () => c.locator('.tl-zone-x').click();
  const comp = async () => { await base(); await c.locator('.tl-more > button').click(); await c.locator('.tl-menu button', { hasText: '新建复合片段' }).click(); await sleep(400); }, outside = async () => { await c.locator('.tl-crumbs button', { hasText: '主时间线' }).click(); await sleep(250); };
  const OPS = {
    play: ['Space', { prep: base, see: playing, back: () => c.locator('.playbtn').click() }],
    'frame.prev': ['ArrowLeft', { prep: base, see: time }], 'frame.next': ['ArrowRight', { prep: base, see: time }],
    'second.prev': ['Shift+ArrowLeft', { prep: base, see: time }], 'second.next': ['Shift+ArrowRight', { prep: base, see: time }],
    'go.start': ['Home', { prep: base, see: time }], 'go.end': ['End', { prep: base, see: time }],
    'preview.big': ['f', { prep: base, see: () => c.locator('.player.big').count(), back: async () => { await c.getByRole('button', { name: '退出放大' }).click(); await sleep(120); } }],
    ...Object.fromEntries([['left', 'ArrowLeft'], ['right', 'ArrowRight'], ['up', 'ArrowUp'], ['down', 'ArrowDown']].flatMap(([d, k]) => [[`stage.${d}`, k], [`stage.${d}.far`, 'Shift+' + k]]).map(([d, k]) => [d, [k, { prep: async () => { await seek(3); const r = await c.locator('.stagebox canvas').first().boundingBox(); await c.mouse.click(r.x + r.width / 2, r.y + r.height / 2); await sleep(80); }, see: async () => { await sleep(700); return JSON.stringify((await P()).tracks.find((t) => t.main).clips.map((x) => x.transform)); }, back: undo }]])),
    split: ['Control+b', edit], 'trim.left': ['q', edit], 'trim.right': ['w', edit],
    delete: ['Delete', edit], 'delete.alt': ['Backspace', edit], ripple: ['Shift+Delete', edit], 'ripple.alt': ['Shift+Backspace', edit], duplicate: ['Control+d', edit],
    copy: ['Control+c', { prep: async () => { await c.locator('.toast').waitFor({ state: 'detached' }).catch(() => {}); await base(); }, see: () => c.getByText(/已复制 \d+ 个片段/).count() }],
    paste: ['Control+v', { prep: base, see: count, back: undo }],
    'select.all': ['Control+a', { prep: base, see: picked }], 'select.none': ['Escape', { prep: base, see: picked }],
    'region.in': ['i', { prep: base, see: () => text('.tl-zone'), back: async () => { await c.locator('.tl-more > button').click(); await c.locator('.tl-menu button', { hasText: '取消选定区域' }).click(); } }], 'region.out': ['o', { prep: base, see: () => text('.tl-zone'), back: async () => { await c.locator('.tl-more > button').click(); await c.locator('.tl-menu button', { hasText: '取消选定区域' }).click(); } }],
    'region.clear': ['Alt+x', { prep: async () => { await base(); if (!(await c.locator('.tl-zone').count())) { await c.locator('.tl-more > button').click(); await c.locator('.tl-menu button', { hasText: '设为入点' }).click(); } await sleep(150); }, see: () => c.locator('.tl-zone').count() }],
    'track.up': ['Alt+ArrowUp', { prep: async () => { await top(); await sleep(60); await heads().nth(1).click({ position: { x: 5, y: 20 } }); }, see: order, back: undo }],
    'track.down': ['Alt+ArrowDown', { prep: async () => { await top(); await sleep(60); await heads().nth(0).click({ position: { x: 5, y: 20 } }); }, see: order, back: undo }],
    undo: ['Control+z', { prep: base, see: all, back: async () => { await c.getByRole('button', { name: '重做', exact: true }).click(); await sleep(170); } }],
    redo: ['Control+Shift+z', { prep: async () => { await base(); await undo(); }, see: all, clean: async () => { await c.getByRole('button', { name: '重做', exact: true }).click().catch(() => {}); } }],
    'redo.alt': ['Control+y', { prep: async () => { await base(); await undo(); }, see: all, clean: async () => { await c.getByRole('button', { name: '重做', exact: true }).click().catch(() => {}); } }],
    'zoom.in': ['Control+=', { prep: base, see: zoom }], 'zoom.out': ['Control+-', { prep: base, see: zoom }],
    export: ['Control+e', { prep: base, see: modal, back: () => press('Escape') }],
    help: ['Shift+?', { prep: base, see: help, back: () => press('Escape') }],
    // AE-13 加的：移动刚点过的版块（这里是时间线），默认不设键，只验证改键后有效
    'pane.left': [null, { prep: alone, see: spots, back: unmove }], 'pane.right': [null, { prep: alone, see: spots, back: unmove }],
    'pane.up': [null, { prep: alone, see: spots, back: unmove }], 'pane.down': [null, { prep: async () => { await alone(); await c.locator('.pane[data-pane="tl"] .pane-grip').click(); await c.getByRole('menuitem', { name: '向上移' }).click(); await base(); }, see: spots, back: unmove, clean: unmove }],
    'tool.select': ['a', { prep: () => useTool('切割'), see: tool }], 'tool.blade': ['b', { prep: () => useTool('选择'), see: tool, back: () => useTool('选择') }],
    'tool.left': ['[', { prep: () => useTool('选择'), see: tool, back: () => useTool('选择') }], 'tool.right': [']', { prep: () => useTool('选择'), see: tool, back: () => useTool('选择') }],
    'select.left': ['Shift+BracketLeft', { prep: async () => { await seek(9); await pick(); }, see: picked }], 'select.right': ['Shift+BracketRight', { prep: async () => { await seek(9); await pick(); }, see: picked }],
    // AE-19 加的复合片段
    'compound.new': ['Alt+g', edit], 'compound.dissolve': ['Alt+Shift+G', { prep: comp, see: main, back: undo, clean: undo }],
    'compound.enter': ['Alt+BracketRight', { prep: comp, see: () => c.locator('.tl-crumbs').count(), back: outside, clean: undo }],
    'compound.leave': ['Alt+BracketLeft', { prep: async () => { await comp(); const p = await P(), i = p.tracks.findIndex((t) => t.main), h = await heads().nth(i).boundingBox(), { X } = await geo(); await c.mouse.dblclick(X(1), h.y + h.height / 2); await sleep(400); }, see: () => c.locator('.tl-crumbs').count(), clean: undo }],
    'region.clip': ['x', { prep: base, see: () => text('.tl-zone'), back: unzone }], 'region.clip.alt': ['Shift+x', { prep: base, see: () => text('.tl-zone'), back: unzone }],
  };
  // 新键：都没有和默认键重复
  const NEW = ['Control+k', '1', '2', '3', '4', '5', '6', 'k', 'n', 'm', 'F6', 'F8', 'Control+Shift+x', 'j', 'l', 'Alt+c', 'Alt+v', 'Alt+a', 'Alt+d', 'Control+ArrowUp', 'Control+ArrowDown', 'u', 'Shift+u', 'Alt+u', '=', '-', 'F2', 'F4', 'h', 'g', 'F9', 'Shift+b', 'Alt+b', 'Alt+n', 'Alt+m', 'Alt+5', 'Alt+h', 'Alt+j', 'Alt+k', 'Alt+l', 'Shift+g', 'Shift+h', 'Shift+n', 'Shift+m', 'Shift+j', 'Shift+k', 'Shift+l', 'Alt+y', 'Alt+r', 'Alt+t', 'Alt+1', 'Alt+2', 'Alt+3', 'Alt+4', 'Alt+6', 'Alt+7', 'Alt+8', 'Alt+9'];
  const works = async (k, key) => { const o = OPS[k][1]; await o.prep(); const a = await o.see(); await press(key); const z = await o.see(); if (a !== z) await o.back?.(); await o.clean?.(); return a !== z; };

  await open();
  if ((await c.locator('.tl-head').count()) < 3) throw Error('轨道没准备好');
  await step('准备：再分割一次，让撤销重做有得做', async () => { await seek(14); await press('Control+b'); return (await count()) === 4 || (await count()); });
  const olds = []; for (const k in OPS) if (OPS[k][0] && !(await works(k, OPS[k][0]))) olds.push(k);
  await step(`${Object.keys(OPS).length} 个操作的默认键都有效`, async () => !olds.length || olds.join());

  await step('按住空格只算一次，按住方向键连续走', async () => {
    await base(); await c.locator('body').evaluate(() => {}); const a = await playing(); for (let i = 0; i < 8; i++) await c.keyboard.down('Space'); await c.keyboard.up('Space'); await sleep(150); const z = await playing(); await c.locator('.playbtn').click();
    await seek(3); const t = await time(); for (let i = 0; i < 10; i++) await c.keyboard.down('ArrowRight'); await c.keyboard.up('ArrowRight'); await sleep(100); const fps = (await P()).fps, f = (s) => { const [, , ss, ff] = s.slice(0, 11).split(':').map(Number); return ss * fps + ff; };
    return a === '播放' && z === '暂停' && f(await time()) - f(t) === 10 || [a, z, t, await time()].join(); });
  await step('大小写锁定、小键盘、输入法组字、焦点在输入框', async () => {
    const fire = (o) => c.evaluate((x) => { document.body.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...x })); }, o);
    await base(); const n = await main(); await fire({ key: 'q', code: 'KeyQ', isComposing: true }); await fire({ key: 'Process', code: 'KeyQ', keyCode: 229 }); await sleep(150); if ((await main()) !== n) return '组字时触发了';
    await fire({ key: 'B', code: 'KeyB', ctrlKey: true }); await sleep(200); if ((await main()) === n) return '大写锁定时 Ctrl+B 没反应'; await undo();
    const z = await zoom(); await c.keyboard.press('Control+NumpadAdd'); await sleep(150); if ((await zoom()) === z) return '小键盘 + 没反应'; await c.keyboard.press('Control+NumpadSubtract'); await sleep(100);
    await base(); await c.locator('.ed').getByRole('textbox').first().click(); const m = await main(), p = await playing(); await c.keyboard.type('q w'); await press('Delete'); const same = (await main()) === m && (await playing()) === p; await c.keyboard.press('Control+z'); await c.keyboard.press('Control+a'); await c.keyboard.press('Delete'); await base(); return same || '在输入框里触发了'; });

  // ---------- 录入 ----------
  await settings(); await c.locator('.sk').evaluate((e) => { e.scrollIntoView({ block: 'start' }); }); await sleep(300); await shot('1-设置');
  await step('录入时显示已按住的键，Esc 取消且设置窗口不关', async () => {
    await row('split').locator('.sk-key').click(); const a = await cap('split'); await c.keyboard.down('Control'); await c.keyboard.down('Shift'); await sleep(80); const h = await cap('split'); await shot('2-录入'); await c.keyboard.up('Shift'); await c.keyboard.up('Control'); const e = await row('split').getByRole('alert').innerText(); await press('Escape');
    return /请按/.test(a) && h === 'Ctrl+Shift+…' && /还要再按/.test(e) && (await cap('split')) === 'Ctrl+B' && (await c.locator('.set').count()) === 1 || [a, h, e, await cap('split')].join('|'); });
  await step('保留键被拒绝并写明原因', async () => {
    const L = []; await row('split').locator('.sk-key').click();
    for (const k of ['Control+w', 'F5', 'Alt+F4', 'Tab', 'Enter', 'Control+Space', 'Meta+d', 'F12']) { await press(k); L.push(await row('split').getByRole('alert').innerText()); if (k === 'F5') await shot('3-保留键'); }
    await press('Escape'); return L.length === 8 && L.every((x) => /换一个试试/.test(x)) && (await cap('split')) === 'Ctrl+B' && !Object.keys(saved()).length || L.join('|'); });
  await step('冲突：取消不改，替换后对方变成未设置', async () => {
    await record('split', 'q'); await shot('4-冲突'); const m = await row('split').getByRole('alertdialog').innerText(); await row('split').getByRole('button', { name: '取消' }).click(); const a = [await cap('split'), await cap('trim.left')].join();
    await record('split', 'q'); await row('split').getByRole('button', { name: '替换', exact: true }).click(); await sleep(200); const z = [await cap('split'), await cap('trim.left')].join();
    return /裁掉播放头左边/.test(m) && a === 'Ctrl+B,Q' && z === 'Q,未设置' && JSON.stringify(saved()) === '{"split":"q","trim.left":""}' || [m, a, z, JSON.stringify(saved())].join('|'); });
  await step('录入空格遇到冲突时，按住不放不会误点「替换」', async () => { await row('go.end').locator('.sk-key').click(); for (let i = 0; i < 6; i++) await c.keyboard.down('Space'); await c.keyboard.up('Space'); await sleep(150); const ok = await row('go.end').getByRole('alertdialog').count(); await press('Escape'); return ok === 1 && (await cap('go.end')) === 'End' && (await cap('play')) === 'Space'; });
  await step('单项恢复默认遇到冲突也先问；清除', async () => {
    await row('trim.left').getByRole('button', { name: /恢复默认/ }).click(); const n = await row('trim.left').getByRole('alertdialog').count(); await row('trim.left').getByRole('button', { name: '替换', exact: true }).click(); await sleep(150);
    await row('split').getByRole('button', { name: /恢复默认/ }).click(); await sleep(150); const a = [n, await cap('split'), await cap('trim.left')].join(); await row('split').getByRole('button', { name: /清除/ }).click(); await sleep(150); const z = await cap('split'); await row('split').getByRole('button', { name: /恢复默认/ }).click(); await sleep(200);
    return a === '1,Ctrl+B,Q' && z === '未设置' && !Object.keys(saved()).length || [a, z, JSON.stringify(saved())].join('|'); });
  await step('搜索', async () => { const f = c.getByRole('searchbox', { name: '搜索快捷键' }), n = async (q) => { await f.fill(q); await sleep(100); return c.locator('.sk-row').count(); }; const L = [await n('重做'), await n('ctrl + b'), await n('滚轮'), await n('没有这个')]; await shot('5-搜索无结果'); await f.fill(''); return L.join() === '2,1,1,0' || L.join(); });

  // ---------- 每个操作改成新键 ----------
  const names = Object.keys(OPS), show = {};
  await step(`${names.length} 个操作逐个录入新键`, async () => { for (let i = 0; i < names.length; i++) { await record(names[i], NEW[i]); if (await row(names[i]).getByRole('alertdialog').count()) return names[i] + ' 冲突'; show[names[i]] = await cap(names[i]); } await c.locator('.sk').evaluate((e) => { e.scrollIntoView({ block: 'start' }); }); await sleep(200); await shot('6-全部改过'); return new Set(Object.values(show)).size === names.length && Object.keys(saved()).length === names.length || JSON.stringify(show); });
  await close();
  const every = async (label) => {
    const dead = [], alive = []; for (let i = 0; i < names.length; i++) { const k = names[i]; if (OPS[k][0] && await works(k, OPS[k][0])) alive.push(k); if (!(await works(k, NEW[i]))) dead.push(k); }
    await step(`${label}：新键全部有效，旧键全部无效`, async () => !dead.length && !alive.length || `新键没反应 ${dead}；旧键还有效 ${alive}`); };
  await every('改键后');
  const hints = async () => {
    await base(); const L = {}; const title = (n) => c.getByRole('button', { name: n, exact: true }).first().getAttribute('title');
    L.undo = await title('撤销'); L.redo = await title('重做'); L.split = await c.locator('[data-cut-entry="timeline.split"]').getAttribute('title'); L.delete = await c.locator('.tl-tools').getByText('删除', { exact: true }).getAttribute('title'); L['zoom.in'] = await title('放大'); L['zoom.out'] = await title('缩小'); L.export = await c.locator('.tb-export').getAttribute('title'); L.play = await c.locator('.playbtn').getAttribute('title'); L['frame.prev'] = await title('上一帧');
    const p = await P(), i = p.tracks.findIndex((t) => t.main), h = await heads().nth(i).boundingBox(), { X } = await geo(); await c.mouse.click(X(1), h.y + h.height / 2, { button: 'right' }); await sleep(150); const m = await c.locator('.menu').innerText(); await press('Escape'); await top(); await sleep(60); await heads().nth(0).click({ button: 'right', position: { x: 5, y: 20 } }); await sleep(150); const t = await c.locator('.menu').innerText(); await press('Escape'); await c.getByRole('button', { name: '更多时间线操作' }).click(); await sleep(250); const o = await c.locator('.tl-menu').innerText(); await press('Escape'); return { L, m, t, o }; };
  await step('按钮提示、三个菜单、「?」列表都跟着变', async () => {
    const { L, m, t, o } = await hints(); const bad = Object.keys(L).filter((k) => !L[k].endsWith('  ' + show[k])); for (const [s, ks] of [[m, ['split', 'copy', 'paste', 'duplicate', 'delete']], [t, ['track.up', 'track.down']], [o, ['trim.left', 'trim.right', 'duplicate', 'copy', 'paste']]]) for (const k of ks) if (!s.split(/\s*\n\s*/).includes(show[k])) bad.push(k + '@' + s.replace(/\n/g, ' '));
    await c.locator('.kbd-q').click(); await sleep(200); const q = await c.locator('.cut-keys').innerText(); await shot('7-问号列表'); for (const k of names) if (!q.includes(show[k])) bad.push('列表 ' + k); await c.locator('.cut-keys').getByRole('button', { name: '修改' }).click(); await sleep(300); const there = await row('play').isVisible(); await close(); return !bad.length && there || bad.join('；') + there; });

  // ---------- 重启：换端口、换浏览器数据 ----------
  const before = JSON.stringify(saved()); await c.context().close(); await stop(); await start(port + 1); await open();
  await step('换端口、清空浏览器数据重启后还在', async () => JSON.stringify(saved()) === before && (await c.locator('.playbtn').getAttribute('title')).endsWith(show.play));
  await step('撤销重做准备', async () => { const n = await count(); await seek(15); await c.locator('[data-cut-entry="timeline.split"]').click(); await sleep(300); return (await count()) === n + 1; });
  await every('重启后');

  // ---------- 预设、滚轮、全部恢复 ----------
  await settings();
  const preset = async (n, ok = true) => { await c.getByRole('combobox', { name: '快捷键预设' }).click(); await c.getByRole('option', { name: n }).click(); await sleep(250); if (n === 'Premiere 习惯' && ok) await shot('8-换预设'); const body = await c.locator('.confirm-box').innerText(); await c.locator('.confirm-ft').getByRole('button', { name: ok ? '换成它' : '取消' }).click(); await sleep(250); return body; };
  await step('预设先确认：取消不动；Premiere、剪映、花花默认', async () => {
    const j = JSON.stringify(saved()); const m = await preset('Premiere 习惯', false); if (JSON.stringify(saved()) !== j) return '取消后也变了'; await preset('Premiere 习惯'); await c.locator('.sk').evaluate((e) => { e.scrollIntoView({ block: 'start' }); }); await shot('9-Premiere'); const p = [await cap('split'), await cap('zoom.in'), await cap('export'), await cap('select.none'), await cap('play')].join(' '); await close();
    const w = []; for (const [k, key, old] of [['split', 'Control+k', 'Control+b'], ['zoom.in', '=', 'Control+='], ['zoom.out', '-', 'Control+-'], ['export', 'Control+m', 'Control+e'], ['select.none', 'Control+Shift+a', 'Escape'], ['duplicate', 'Control+Shift+/', 'Control+d']]) { if (!(await works(k, key))) w.push(k); if (await works(k, old)) w.push('旧 ' + k); }
    await settings(); await preset('剪映习惯'); const d = await cap('delete'); await preset('花花默认'); return /自己改过的键/.test(m) && p === 'Ctrl+K = Ctrl+M Ctrl+Shift+A Space' && !w.length && d === 'Backspace' && !Object.keys(saved()).length || [m, p, w, d].join('|'); });
  await step('滚轮修饰键 Ctrl / Alt / Shift 各自有效，换掉的无效', async () => {
    const L = []; for (const [n, key] of [['Alt', 'Alt'], ['Shift', 'Shift'], ['Ctrl', 'Control']]) { await row('wheel.zoom').getByRole('radio', { name: n }).or(row('wheel.zoom').getByRole('button', { name: n })).or(row('wheel.zoom').getByText(n, { exact: true })).first().click(); await sleep(200); await close(); const { g } = await geo(); await c.mouse.move(g.x + 300, g.y + 80);
      for (const k of ['Control', 'Alt', 'Shift']) { const z = await zoom(); await c.keyboard.down(k); await c.mouse.wheel(0, -120); await sleep(150); await c.keyboard.up(k); if (((await zoom()) !== z) !== (k === key)) L.push(n + '/' + k); } await settings(); }
    return !L.length && !saved()['wheel.zoom'] || L.join(); });
  await step('全部恢复默认', async () => { await record('split', 'k'); await row('play').getByRole('button', { name: /清除/ }).click(); await sleep(150); await c.getByRole('button', { name: '全部恢复默认' }).click(); await sleep(200); await c.locator('.confirm-ft').getByRole('button', { name: '恢复默认' }).click(); await sleep(250); return (await cap('split')) === 'Ctrl+B' && (await cap('play')) === 'Space' && !(await c.locator('.sk-name i').count()) && !Object.keys(saved()).length; });
  await step('连续快改，最后一次为准，写进文件', async () => { for (const k of ['1', '2', '3', '4', '5', '6', '7']) { await row('split').locator('.sk-key').click(); await c.keyboard.press(k); } await sleep(500); return (await cap('split')) === '7' && saved().split === '7' || (await cap('split')) + JSON.stringify(saved()); });
  await step('引擎写不进去时退回原来的键并提示', async () => { await c.route('**/api/cut/settings', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 500, json: { error: '磁盘满' } }) : r.continue())); await record('split', '8'); await sleep(400); const t = await c.getByText(/快捷键没有保存/).count(); await c.unroute('**/api/cut/settings'); return t === 1 && (await cap('split')) === '7' || [t, await cap('split')].join(); });

  // ---------- 坏文件 ----------
  for (const [n, body, want] of [['未知编号和写错的键', '{"shortcuts":{"split":"乱写","不存在":"q","undo":5,"play":"p"},"cursors":3}', 'P'], ['写了一半', '{"cursors":3,"shortcuts":{"pl', 'Space']]) {
    await c.context().close(); await stop(); fs.writeFileSync(FILE, body); await start(port + 2 + (want === 'P' ? 0 : 1)); await open();
    await step(`设置文件${n}：能打开，认不出的用默认键`, async () => { const t = [await c.locator('.playbtn').getAttribute('title'), await c.locator('[data-cut-entry="timeline.split"]').getAttribute('title')]; return t[0].endsWith('  ' + want) && t[1].endsWith('Ctrl+B') && (await works('split', 'Control+b')) || t.join(); });
  }
  await step('页面没有报错', async () => !errors.length || errors.join());
  await b.close(); await stop(); fs.rmSync(DATA, { recursive: true, force: true });
  const bad = res.filter((r) => r[0] !== '通过').length; console.log(`${VW}×${VH}：${res.length} 步，失败 ${bad}`); process.exit(bad ? 1 : 0);
})().catch((e) => { console.error(e); proc?.kill(); process.exit(1); });
