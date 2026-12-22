const { chromium } = require('playwright');
const fs=require('fs');
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
const B='http://127.0.0.1:18688', pid=(process.env.PID||fs.readFileSync('pid','utf8')).trim();
const res=[]; const ok=(n,c,d='')=>{res.push([c?'PASS':'FAIL',n,d]);};
const proj=async()=> (await (await fetch(`${B}/api/cut/projects/${pid}?token=${tok}`)).json()).project;
const clipCount=async()=> (await proj()).tracks.reduce((n,t)=>n+t.clips.length,0);
(async()=>{
  const b=await chromium.launch();
  const p=await b.newPage({viewport:{width:1600,height:1000},deviceScaleFactor:1});
  const errs=[]; p.on('pageerror',e=>errs.push(String(e))); p.on('console',m=>{if(m.type()==='error')errs.push(m.text())});
  await p.addInitScript(()=>{try{sessionStorage.setItem('cut-splash-played','1')}catch{}});
  await p.goto(`${B}/?token=${tok}`); await p.waitForTimeout(2500);
  if(!await p.locator('.editor').count()){ await p.locator('.home-body').getByText('霸总归来').first().click(); await p.waitForTimeout(2500); }
  ok('进入编辑器', await p.locator('.editor').count()===1);
  // 顶栏
  ok('顶栏：花字标', await p.locator('.titlebar .hh-logo__mark').count()===1);
  ok('顶栏：自动保存行', /已自动保存 · 9:16 · 1080×1920 · 25fps/.test(await p.locator('.tb-save').innerText()));
  ok('顶栏：模式 Seg 三项', (await p.locator('.tb-modes [role=radio]').allInnerTexts()).join('|').replace(/\s/g,'')==='剪辑|AI助手|粗剪向导');
  ok('顶栏：本机状态', /本机空闲/.test(await p.locator('.tb-status').innerText()));
  ok('顶栏：积分胶囊', (await p.locator('.cut-points-num').innerText())==='100');
  const prim=await p.locator('.hh-btn--primary:visible, .btn-glow:visible').count();
  ok('一屏金色主按钮 ≤2（编辑器默认）', prim<=2, 'count='+prim);
  ok('旧「积分/Codex/本机空闲」小字已删除', await p.locator('.r17-meter').count()===0);
  // 预览高度
  const ch=await p.locator('.stagebox canvas').boundingBox();
  ok('竖屏预览高度 ≥520', ch.height>=520, 'h='+Math.round(ch.height));
  const dock=await p.locator('.dock').boundingBox(); const lib=await p.locator('.upper > .panel').first().boundingBox();
  ok('停靠面板约 384', Math.abs(dock.width-384)<=2, 'w='+dock.width);
  ok('素材面板约 330', Math.abs(lib.width-330)<=2, 'w='+lib.width);
  const head=await p.locator('.tl-heads').boundingBox(); ok('轨道头 140', Math.abs(head.width-140)<=1,'w='+head.width);
  // 充值事件
  const ev=await p.evaluate(()=>new Promise(r=>{addEventListener('cut:recharge',e=>{e.preventDefault();r(e.detail.source)},{once:true}); document.querySelector('.tb-pill__add').click();}));
  ok('充值按钮发出 cut:recharge 事件', ev==='topbar');
  // 模式切换 → 停靠标签
  await p.getByRole('radio',{name:/AI 助手/}).click(); await p.waitForTimeout(300);
  ok('模式「AI 助手」→ 停靠面板 AI 助手标签', await p.getByRole('tab',{name:/AI 助手/}).getAttribute('aria-selected')==='true');
  await p.getByRole('radio',{name:/粗剪向导/}).click(); await p.waitForTimeout(300);
  ok('模式「粗剪向导」→ 剪辑方案标签', await p.getByRole('tab',{name:/剪辑方案/}).getAttribute('aria-selected')==='true');
  ok('剪辑方案标签含 right.rough 入口', await p.locator('[data-cut-entry="right.rough"]').count()===1);
  ok('AI 助手标签含 right.chat 入口', await p.locator('[data-cut-entry="right.chat"]').count()===1);
  ok('顶栏含 top.agent / top.export / top.account', (await p.locator('[data-cut-entry="top.agent"],[data-cut-entry="top.export"],[data-cut-entry="top.account"]').count())===3);
  await p.getByRole('radio',{name:/剪辑/}).first().click(); await p.waitForTimeout(300);
  ok('属性标签：草稿信息卡', await p.locator('.draft-info .hh-card').count()===1);
  ok('属性标签：不再显示整列快捷键表', await p.locator('.dock .kbd').count()===0);
  // ? 弹层
  await p.mouse.click(800,400); await p.keyboard.press('Shift+Slash'); await p.waitForTimeout(300);
  ok('按 ? 打开快捷键弹层', await p.locator('.cut-keys').count()===1);
  await p.keyboard.press('Escape'); await p.waitForTimeout(200);
  ok('Esc 关闭快捷键弹层', await p.locator('.cut-keys').count()===0);
  // 收起停靠面板 + 持久化
  await p.getByRole('button',{name:'收起面板'}).click(); await p.waitForTimeout(300);
  ok('停靠面板可收起', await p.locator('.dock--collapsed').count()===1);
  ok('收起状态写入 localStorage', await p.evaluate(()=>localStorage.getItem('cut-dock-collapsed'))==='1');
  await p.reload(); await p.waitForTimeout(3000);
  ok('刷新后保持收起', await p.locator('.dock--collapsed').count()===1);
  await p.getByRole('button',{name:'展开面板'}).click(); await p.waitForTimeout(300);
  ok('再次展开', await p.locator('.dock:not(.dock--collapsed)').count()===1 && await p.evaluate(()=>localStorage.getItem('cut-dock-collapsed'))==='');
  // 上轨：双击素材
  const n0=await clipCount();
  await p.locator('.mcard').first().dblclick(); await p.waitForTimeout(1200);
  const n1=await clipCount(); ok('双击素材上轨（add_clip）', n1===n0+1, `${n0}→${n1}`);
  // 撤销
  await p.mouse.click(800,400); await p.keyboard.press('Control+z'); await p.waitForTimeout(1200);
  ok('Ctrl+Z 撤销', await clipCount()===n0);
  await p.keyboard.press('Control+Shift+z'); await p.waitForTimeout(1200);
  ok('Ctrl+Shift+Z 重做', await clipCount()===n1);
  await p.keyboard.press('Control+z'); await p.waitForTimeout(1000);
  // 分割：选中主轨第一个片段，播放头 2 秒，Ctrl+B
  await p.mouse.click(400,850); await p.waitForTimeout(300);
  ok('点选片段 → 金色描边 + 属性面板', /clip1/.test(await p.locator('.insp-head b').innerText().catch(()=>'')));
  ok('选中信息', /选中 1 个片段/.test(await p.locator('.tl-selinfo').innerText()));
  for(let i=0;i<50;i++) await p.keyboard.press('ArrowRight');
  await p.keyboard.press('Control+b'); await p.waitForTimeout(1200);
  ok('Ctrl+B 分割', await clipCount()===n0+1);
  await p.locator('.tl-tools button[title^="撤销"]').click(); await p.waitForTimeout(1200);
  ok('工具栏撤销按钮', await clipCount()===n0);
  // 播放
  await p.mouse.click(800,400); await p.keyboard.press('Home'); await p.keyboard.press(' '); await p.waitForTimeout(1500);
  const t1=await p.locator('.pbar .tc b').innerText(); await p.keyboard.press(' ');
  ok('Space 播放', t1!=='00:00:00:00', t1);
  // 工具栏分组
  ok('时间线工具栏 5 组', await p.locator('.tl-tools .tl-group').count()===5);
  // MCP 提示
  await p.locator('.tb-mcp').click(); await p.waitForTimeout(600);
  ok('MCP 按钮打开设置 → MCP 连接', /MCP 连接/.test(await p.locator('.setc-dialog .hh-layer__title').innerText()) && await p.locator('.mcp-box').count()===1);
  await p.keyboard.press('Escape'); await p.waitForTimeout(300);
  ok('Esc 关闭设置中心', await p.locator('.setc-dialog').count()===0);
  // 导出
  await p.mouse.click(800,400); await p.keyboard.press('Control+e'); await p.waitForTimeout(800);
  ok('Ctrl+E 打开导出窗口（共享 Dialog）', await p.locator('.export-dialog').count()===1);
  await p.keyboard.press('Control+b'); await p.waitForTimeout(500);
  ok('导出窗口打开时剪辑快捷键不生效', await clipCount()===n0);
  await p.getByRole('radio',{name:'720P'}).click();
  await p.locator('.export-dialog .hh-btn--primary').click(); await p.waitForTimeout(1500);
  ok('导出开始，窗口关闭', await p.locator('.export-dialog').count()===0);
  let job; for(let i=0;i<60;i++){ const j=await (await fetch(`${B}/api/cut/exports?token=${tok}`)).json(); job=(j.jobs||[])[0]; if(job&&['done','failed'].includes(job.status))break; await new Promise(r=>setTimeout(r,1000)); }
  ok('导出完成', job&&job.status==='done', job&&(job.status+' '+(job.output||'')+' '+(job.error||'')));
  ok('无页面报错', errs.length===0, errs.slice(0,3).join(' | '));
  for(const r of res) console.log(r.join('  '));
  console.log(res.filter(r=>r[0]==='FAIL').length+' failed / '+res.length);
  await b.close();
})();
