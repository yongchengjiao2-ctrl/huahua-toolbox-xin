// 连点「生成声音」：点几下、隔多久会多下单。鼠标停在按钮上不动。用法：node clicks.cjs <工作目录> <端口> <控制端口> <截图目录>
const L = require('./lib.cjs');
(async () => {
  const w = await L.boot(...process.argv.slice(2, 6)), { step, api, srv } = w, o = await w.win(), { c, wait } = o;
  await srv('base', { d: 100 });
  const go = async (name, tab, at, clicks, gap, key) => { await w.begin(o, name, tab, at); const e = o.go(), b = await e.boundingBox(), b0 = (await api('GET', '/api/cut/sound/config')).balanceMicros, p = await o.total(), seen = []; if (key) await e.focus(); else await c.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    for (let i = 0; i < clicks; i++) { if (key) await c.keyboard.press(key); else { await c.mouse.down(); await c.mouse.up(); } await wait(gap); seen.push((await o.go().innerText().catch(() => '-')).replace(/\s/g, '').slice(0, 8)); }
    await wait(600); const n = (await w.jobs()).length; for (let i = 0; i < 200 && (await w.jobs()).some((j) => !['done', 'partial', 'failed', 'needsPlace'].includes(j.step)); i++) await wait(150); await wait(400); const paid = (b0 - (await api('GET', '/api/cut/sound/config')).balanceMicros) / 1e6; return (n === 1) || `下了 ${n} 单，单价 ${p}，实际扣了 ${paid.toFixed(2)}；每次点完按钮上写的：${seen.join('→')}`; };
  for (const [n, gap] of [[2, 60], [2, 120], [2, 250], [3, 120], [3, 200], [3, 300], [4, 250], [5, 400]]) await step(`点 ${n} 下，隔 ${gap} 毫秒`, () => go(`点${n}隔${gap}`, '声音设计', 20, n, gap));
  await step('拆分声音：点 3 下，隔 200 毫秒', () => go('拆分连点', '拆分声音', 20, 3, 200));
  await step('键盘：焦点在按钮上按 3 次回车', () => go('回车', '声音设计', 20, 3, 200, 'Enter'));
  await w.done();
})().catch((e) => { console.log('✗ 中断', e); process.exit(1); });
