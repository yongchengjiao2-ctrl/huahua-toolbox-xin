// 生成途中在首页删掉草稿：确认框说明还会扣多少 → 做完提示 → 本机库（没绑定文件夹）里找到、试听、放到别的草稿。
// 用法同 sd06-scripts/combo.cjs：bash ../sd06-scripts/rig.sh run <工作目录> node kept.cjs <工作目录> <端口> <控制端口> <截图目录>
const L = require('../sd06-scripts/lib.cjs');
(async () => {
  const w = await L.boot(...process.argv.slice(2, 6)), { srv, step, api } = w, o = await w.win(), { c, wait } = o;
  await srv('base', { d: 5000 });
  const pay = async () => (await api('GET', '/api/cut/sound/config')).balanceMicros;
  const busy = async () => { for (let i = 0; i < 200 && !(await srv('jobs')).some((j) => j.Phase === 'generating'); i++) await wait(100); };
  const remove = async (name) => { if (c.url() === 'about:blank') await c.goto(`${w.url()}/?token=${w.token}`); await c.getByRole('button', { name: '花花剪辑，回到项目列表' }).click(); await c.getByRole('button', { name: `${name} 的更多操作` }).click({ force: true }); await c.getByRole('menuitem', { name: '删除' }).click(); await wait(500); const d = c.locator('.confirm-box'), t = await d.innerText(); return [d, t]; };
  const b0 = await pay();
  await step('没有声音在做：确认框和以前一样', async () => { await w.make('空草稿'); const [d, t] = await remove('空草稿'); await d.getByRole('button', { name: '取消' }).click(); return !/积分/.test(t) || t; });
  let job, cost;
  await step('生成途中删除：确认框写明仍会扣多少、存到哪', async () => { await w.begin(o, '要删的草稿'); cost = await o.total(); await o.go().click(); await c.locator('.snd-steps').waitFor(); await busy(); job = (await w.jobs())[0]; const [d, t] = await remove('要删的草稿'); await o.shot('删除确认'); await d.getByRole('button', { name: '删除', exact: true }).click(); return (t.includes(`仍会扣 ${cost.toFixed(2).replace(/\.?0+$/, '')} 积分`) && t.includes('本机库的「生成的声音」')) || [t, cost]; });
  await step('在首页等到完成提示；实扣和服务端、余额一致', async () => { await c.getByText(/声音做好了，在「音频 → 本机库」/).waitFor({ timeout: 40000 }); await o.shot('完成提示'); await wait(500); const j = (await w.jobs())[0], s = (await srv('jobs')).at(-1); return (j.step === 'done' && j.savedTo === '生成的声音' && j.chargedMicros === s.chargedMicros && j.chargedMicros > 0 && b0 - (await pay()) === s.chargedMicros) || [j, s.chargedMicros, b0 - (await pay())]; });
  await step('再回首页不重复提示', async () => { await c.reload(); await wait(1500); return !(await c.getByText(/声音做好了/).count()) || '又提示了'; });
  await step('没绑定文件夹时本机库也列出六条，能点开看波形、放到另一个草稿', async () => { await w.make('另一个草稿'); await o.open(); await o.audio('本机库'); const rows = c.locator('.sfx-li'); await rows.first().waitFor(); await wait(400); const n = await rows.count(); await o.shot('本机库'); await rows.filter({ hasText: '拟音' }).first().click(); await wait(1500); await c.getByRole('button', { name: /放到播放头/ }).click(); await wait(1200); const clips = (await w.P()).tracks.filter((t) => t.kind === 'audio').flatMap((t) => t.clips).filter((x) => x.name.includes('要删的草稿')); await o.shot('放到别的草稿'); return (n === 6 && clips.length === 1) || [n, clips.length, (await w.P()).tracks.map((t) => [t.name, t.clips.map((x) => x.name)])]; });
  await step('外接工具直接删：返回同样的说明；强杀引擎再打开也接着存好', async () => { await w.begin(o, '工具删的'); await o.go().click(); await c.locator('.snd-steps').waitFor(); await busy(); const id = w.id, r = await api('DELETE', '/api/cut/projects/' + id); await w.restart(); let j; for (let i = 0; i < 150; i++) { j = (await api('GET', '/api/cut/sound/jobs?projectId=' + id)).items[0]; if (['done', 'failed', 'partial'].includes(j.step)) break; await wait(200); } const m = await api('GET', '/api/cut/music?kind=local&q='); return (/仍会扣 [\d.]+ 积分/.test(r.note) && j.step === 'done' && j.chargedMicros > 0 && m.total === 12) || [r, j, m.total]; });
  await step('对账', async () => { const r = await srv('settle'); return !r.bad.length || r.bad.slice(0, 5); });
  await w.done();
})().catch((e) => { console.log('✗ 中断', e); process.exit(1); });
