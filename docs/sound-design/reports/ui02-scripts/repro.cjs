// UI-02 第 1、4 条复现 / 复验。同一份脚本先跑旧版再跑新版，只打印看到的事实，不判断对错。
// 用法 node repro.cjs <cut-engine> <界面 dist> <素材目录> <输出目录>
const { execFileSync } = require('child_process'), fs = require('fs');
require('../../../agent-edit/reports/ae19-scripts/lib.cjs')(...process.argv.slice(2)).then(async (w) => {
  const { c, US, P, wait, C, token, OUT } = w;
  // 外接工具：真实 MCP 协议
  let id = 0, sid; const post = async (m) => { const r = await fetch(C + '/mcp', { method: 'POST', headers: { Authorization: 'Bearer ' + fs.readFileSync(w.data + '/mcp-token', 'utf8').trim(), 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', ...(sid ? { 'Mcp-Session-Id': sid } : {}) }, body: JSON.stringify({ jsonrpc: '2.0', ...m }) }); sid ??= r.headers.get('mcp-session-id'); return r.status === 202 ? undefined : r.json(); };
  await post({ id: ++id, method: 'initialize', params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'Codex', version: '1' } } }); await post({ method: 'notifications/initialized' });
  const mcp = async (name, args) => { if (process.env.LOUD) console.log('   mcp', name); const r = await post({ id: ++id, method: 'tools/call', params: { name, arguments: { projectId: w.id, ...args } } }), t = r.result?.content?.[0]?.text; if (r.error || r.result?.isError) throw Error(t || JSON.stringify(r.error)); try { return JSON.parse(t); } catch { return t; } };

  console.log('—— 第 1 条：字幕偏位从哪来');
  await w.make('字幕偏位', []).catch(() => 0);
  await w.ops([['add_solid', { color: '#000000', startUs: 0, durationUs: 60 * US }]]);
  const LINES = Array.from({ length: 9 }, (_, i) => ({ startUs: i * 3 * US, durationUs: 2.5 * US, en: `Line number ${i} is here`, zh: `这是第 ${i} 句字幕` }));
  await mcp('batch_edit', { label: '写字幕', ops: [{ type: 'set_bilingual_captions', args: { cues: LINES, exact: true } }] });
  const caps = async () => { const p = await P(); return ['English', '中文'].map((n) => p.tracks.find((t) => t.name === n).clips); };
  let [en, zh] = await caps(); const tr = (await P()).tracks.find((t) => t.name === '中文').id;
  const reply = {}, say = (k, r) => { reply[k] = JSON.stringify(r); };
  // 每种改法各作用在一句的中英两行上
  say('set_clip 改 transform.x', [await mcp('set_clip', { clipId: en[1].id, patch: { transform: { x: 0.45 } } }), await mcp('set_clip', { clipId: zh[1].id, patch: { transform: { x: 0.45 } } })]);
  say('set_clip 改 style.align=right', [await mcp('set_clip', { clipId: en[2].id, patch: { style: { align: 'right' } } }), await mcp('set_clip', { clipId: zh[2].id, patch: { style: { align: 'right' } } })]);
  say('add_keyframe 改 x', [await mcp('add_keyframe', { clipId: en[3].id, property: 'x', atUs: 0, value: 0.3 }), await mcp('add_keyframe', { clipId: zh[3].id, property: 'x', atUs: 0, value: 0.3 })]);
  say('batch_edit 里 set_clip', await mcp('batch_edit', { label: '挪', ops: [en, zh].map((l) => ({ type: 'set_clip', args: { clipId: l[4].id, patch: { transform: { x: -0.4 } } } })) }));
  const plan = await mcp('submit_edit_plan', { title: '挪字幕', steps: [en, zh].map((l) => ({ label: '挪', op: { type: 'set_clip', args: { clipId: l[5].id, patch: { transform: { x: 0.25 } } } } })) });
  let st; for (let i = 0; i < 20; i++) { st = await mcp('get_edit_plan_status', { planId: plan.planId, waitMs: 3000 }); if (st.status === 'done') break; if (st.status === 'pending') await w.api('POST', `/api/cut/plans/${plan.planId}/approve`, {}).catch(() => 0); await wait(300); }
  say('submit_edit_plan 里 set_clip', st);
  await w.ops([['paste_clips', { clipIds: [en[1].id, zh[1].id], atUs: 30 * US }]]);
  say('duplicate_clip 复制已经偏的一句', '（没有返回要看的）'); 
  await w.open();
  const center = async (src) => c.evaluate(async (src) => { let e; if (src) { const i = new Image(); i.src = src; await i.decode(); e = document.createElement('canvas'); e.width = i.width; e.height = i.height; e.getContext('2d').drawImage(i, 0, 0); } else e = document.querySelector('.stagebox canvas'); const W = e.width, H = e.height, d = e.getContext('2d').getImageData(0, 0, W, H).data; let l = W, r = -1; for (let y = Math.round(H * 0.5); y < H; y++) for (let x = 0; x < W; x++) if (d[(y * W + x) * 4] > 120) { if (x < l) l = x; if (x > r) r = x; } return r < 0 ? null : +(((l + r) / 2 / W) * 100).toFixed(1); }, src);
  const job = await w.api('POST', '/api/cut/exports', { projectId: w.id, options: { format: 'mp4', codec: 'h264', resolution: '720', fps: 25, quality: 'high', dir: fs.realpathSync(OUT), name: '字幕', startUs: 0, endUs: 34 * US } });
  let film; for (let i = 0; i < 300; i++) { film = (await w.api('GET', '/api/cut/exports')).jobs.find((x) => x.id === (job.id || job.job?.id)); if (film.status === 'done') break; if (film.status === 'failed') throw Error(film.error); await wait(200); }
  const names = { 0: '没有动过', 1: 'set_clip 改 transform.x', 2: 'set_clip 改 style.align=right', 3: 'add_keyframe 改 x', 4: 'batch_edit 里 set_clip', 5: 'submit_edit_plan 里 set_clip', 10: '复制粘贴已经偏的一句' };
  for (const [i, n] of Object.entries(names)) { const s = i * 3 + 1; await w.at(s); await wait(350); const see = await center(), png = OUT + '/f.png'; execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', '-ss', String(s), '-i', film.output, '-frames:v', '1', png]); const out = await center('data:image/png;base64,' + fs.readFileSync(png).toString('base64')); console.log(`  ${n}：文字中心在画面宽的 预览 ${see}% / 导出 ${out}%；返回里有没有提醒：${/不在中间/.test(reply[n] || '') ? '有' : '没有'}`); if (i === '0') await w.shot('字幕-居中'); if (i === '1') await w.shot('字幕-偏右'); }

  console.log('—— 第 4 条：预设加不上');
  const m = await w.make('预设加不上', ['甲.mp4', '乙.mp4', '丙.mp4']);
  await w.ops(['甲', '乙', '丙'].map((n) => ['add_clip', { mediaId: m(n) }]));
  await w.api('PUT', '/api/cut/presets', { presets: [{ id: 'ps_a', name: '旧胶片', kind: 'video', parts: { grade: { grade: { look: 'film', intensity: 0.8 } } } }] }).catch((e) => console.log(e.message));
  await w.open();
  // 用户的情形：刚把素材加到片尾（自动选中），再把播放头放到片尾
  const main = async () => (await P()).tracks.find((t) => t.main).clips;
  const tries = [['预设', 'preset', '旧胶片', (x) => x.grade?.look === 'film'], ['滤镜', 'filter', 'filter:noir', (x) => x.grade?.look === 'noir'], ['调节', 'adjust', null, (x) => x.grade && Object.values(x.grade).some((v) => typeof v === 'number' && v && v !== 1)], ['转场', 'transition', 'transition:dissolve', (x) => x.transitionIn?.kind === 'dissolve']];
  for (const [name, tab, card, ok] of tries) {
    await w.c.locator('[data-lib-group="media"]').click(); await wait(200); await c.locator('.as').first().dblclick(); await wait(700);
    await c.keyboard.press('End'); await wait(300);
    if (tab === 'preset') { await c.locator('[data-lib-group="preset"]').click(); await wait(400); } else await w.tab(tab);
    const el = card ? (tab === 'preset' ? c.locator('.lib-card', { hasText: card }) : w.card(card)) : c.locator('.lib-card').first();
    await el.scrollIntoViewIfNeeded(); await el.hover(); await el.locator('.card-add').click(); await wait(500);
    const l = await main(), sel = await w.selText();
    console.log(`  ${name}：片尾，亮着的是「${sel.replace(/\s+/g, ' ')}」，点「＋」${ok(l.at(-1)) ? '加上了' : '没加上'}；提示「${await w.toast()}」`);
    if (name === '预设') await w.shot('预设-片尾');
    await wait(3500);
  }
  await w.done();
}).catch((e) => { console.error(e); process.exit(2); });
