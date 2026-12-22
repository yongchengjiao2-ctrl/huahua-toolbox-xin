// UI-03 截图：1600×1000，DPR 1。用法：PHASE=priced|closed node shots.cjs
const { chromium } = require('playwright');
const fs=require('fs');
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
const OUT=process.env.OUT||'docs/ui-refactor/reports/img/';
const PHASE=process.env.PHASE||'priced';
const B='http://127.0.0.1:18688';
(async()=>{
  const H={'X-Cut-Token':tok,'Content-Type':'application/json'};
  const plans=await (await fetch(B+'/api/cut/plans',{headers:H})).json();
  for(const x of (plans.plans||plans||[]))if(x.status==='pending')await fetch(B+'/api/cut/plans/'+x.id+'/discard',{method:'POST',headers:H});
  const b=await chromium.launch();
  const errs=[], gold={};
  const open=async(w=1600,h=1000,init={})=>{
    const p=await b.newPage({viewport:{width:w,height:h},deviceScaleFactor:1});
    p.on('pageerror',e=>errs.push(String(e))); p.on('console',m=>{if(m.type()==='error')errs.push(m.text())});
    await p.addInitScript((init)=>{try{sessionStorage.setItem('cut-splash-played','1');localStorage.setItem('cut-dock-collapsed','');if(!sessionStorage.getItem('ui03-reset')){localStorage.removeItem('cut-tl-h');sessionStorage.setItem('ui03-reset','1')}
      for(const [k,v] of Object.entries(init))localStorage.setItem(k,v)}catch{}},init);
    await p.goto(B+'/?token='+tok); await p.waitForTimeout(2500);
    if(!await p.locator('.editor').count()){await p.locator('.home-body').getByText('霸总归来').first().click();await p.waitForTimeout(3000);}
    return p;
  };
  const shot=async(p,n)=>{
    await p.mouse.move(800,300); await p.evaluate(()=>document.querySelectorAll('.panel-body:not(.chat-body)').forEach(e=>{if(!e.dataset.keep)e.scrollTop=0}));
    const o=await p.evaluate(()=>({sw:document.documentElement.scrollWidth,iw:innerWidth,
      gold:[...document.querySelectorAll('.hh-btn--primary,.btn-glow,.btn.btn-primary')].filter(e=>e.offsetParent&&e.getBoundingClientRect().width>0).map(e=>e.textContent.trim())}));
    gold[n]=o.gold; await p.screenshot({path:OUT+'ui03-'+n+'.png'}); console.log(n,o.sw<=o.iw?'no-overflow':'OVERFLOW '+o.sw,'gold:',o.gold.join(' | '));
  };
  const music=async p=>{await p.getByRole('button',{name:'音乐音效'}).first().click();await p.waitForTimeout(400);await p.getByRole('radio',{name:'AI 设计'}).click();await p.waitForTimeout(900);};
  const tab=async(p,name)=>{await p.getByRole('tab',{name}).click();await p.waitForTimeout(700);};
  let p=await open(1600,1000,{'cut-chat-mode':'local'});
  if(PHASE==='priced'){
    await music(p);
    await p.getByRole('button',{name:'入出点'}).click();
    await p.getByLabel('入点（秒）').fill('6'); await p.getByLabel('出点（秒）').fill('29');
    await p.getByLabel('出点（秒）').fill('28');
    await p.getByLabel('声音要求').fill('雨夜宫墙外，脚步由远及近，情绪越来越紧张');
    await tab(p,/AI 助手/);
    await shot(p,'sound-priced');            // 左：声音设计有价格；右：对话空状态（本机）
    await shot(p,'chat-empty');
    // 报错卡：本机配乐，但选区已有音乐 → 引擎拒绝（真实错误）
    await p.locator('.chat-foot textarea').fill('为我增加一个背景音乐');
    await p.locator('[data-chat-send]').click();
    await p.waitForTimeout(4000);
    await p.locator('.chat-round').last().getByText('查看原因').click().catch(()=>{});
    await p.waitForTimeout(400);
    await shot(p,'chat-error');
    // 方案卡：新开页面，选中 clip2 → 本机智能分割镜头（免费），预览中
    await p.close(); p=await open(1600,1000,{'cut-chat-mode':'local'}); await tab(p,/AI 助手/);
    await p.mouse.click(900,850); await p.waitForTimeout(300);
    await p.locator('.chat-foot textarea').fill('为我增加 3 条音效');
    await p.locator('[data-chat-send]').click();
    await p.locator('.chat-round .plan.pending').first().waitFor({timeout:90000}).catch(async()=>console.log('no pending plan',await p.locator('.chat-round').last().innerText()));
    await p.waitForTimeout(800);
    await p.locator('.chat-round').last().evaluate(e=>e.scrollIntoView({block:'start'}));
    await shot(p,'chat-plan');
    await p.locator('.chat-round').last().getByRole('button',{name:'应用',exact:true}).click();
    await p.locator('.chat-round').last().getByText('已成功应用').waitFor({timeout:20000}).catch(()=>console.log('not applied'));
    await p.waitForTimeout(600);
    await p.locator('.chat-round').last().evaluate(e=>e.scrollIntoView({block:'end'}));
    await shot(p,'chat-applied');
    await p.locator('.chat-round').last().getByRole('button',{name:'撤销整组'}).click().catch(()=>console.log('no undo'));
    await p.waitForTimeout(1500);
    // 粗剪：步骤条
    await tab(p,/剪辑方案/);
    await shot(p,'rough-plans');
    await p.locator('.r17-choice').first().click(); await p.waitForTimeout(1500);
    await shot(p,'rough-steps');
    // AI 工具
    await p.locator('.rail').getByText('AI',{exact:true}).click(); await p.waitForTimeout(900);
    await shot(p,'ai-tools');
    // 充值 Drawer（顶栏「充值」）
    await p.locator('.tb-pill__add').click(); await p.waitForTimeout(800);
    await shot(p,'recharge');
    await p.keyboard.press('Escape'); await p.waitForTimeout(400);
    // 分隔条：拖高时间线，刷新后保持
    const sp=await p.locator('.tl-splitter').boundingBox();
    await p.mouse.move(sp.x+sp.width/2,sp.y+4); await p.mouse.down(); await p.mouse.move(sp.x+sp.width/2,sp.y-160,{steps:8}); await p.mouse.up();
    await p.waitForTimeout(300);
    const saved=await p.evaluate(()=>localStorage.getItem('cut-tl-h'));
    await p.reload(); await p.waitForTimeout(3000);
    const h=await p.evaluate(()=>getComputedStyle(document.querySelector('.editor')).getPropertyValue('--tl-h'));
    console.log('splitter saved',saved,'after reload',h);
    await p.locator('.tl-splitter').hover(); await p.waitForTimeout(300);
    await shot(p,'splitter');
    await p.close();
    // 余额不足：先把余额读成 3，打开声音设计
    p=await open(1600,1000);
    await p.route('**/api/cut/cloud',async r=>{const res=await r.fetch();const j=await res.json();await r.fulfill({json:{...j,balance:3}})});
    await p.evaluate(()=>window.dispatchEvent(new Event('focus')));
    await music(p); await p.getByRole('button',{name:/刷新余额/}).click(); await p.waitForTimeout(1500);
    await shot(p,'sound-short');
    await p.locator('.sd-checkout').getByRole('button',{name:'充值'}).click(); await p.waitForTimeout(800);
    await shot(p,'recharge-short');
    await p.close();
    for(const [w,h] of [[1440,900],[925,1000],[390,844]]){
      const q=await open(w,h); await music(q).catch(()=>{});
      const o=await q.evaluate(()=>({sw:document.documentElement.scrollWidth,iw:innerWidth}));
      console.log('width',w,o.sw<=o.iw?'no-overflow':'OVERFLOW '+o.sw); await q.close();
    }
  } else {
    await music(p); await tab(p,/AI 助手/);
    await shot(p,'sound-closed');
    await p.getByRole('radio',{name:'云端 · 按次'}).click(); await p.waitForTimeout(500);
    await shot(p,'chat-closed');
    await tab(p,/剪辑方案/); await shot(p,'rough-empty');
    await p.locator('.rail').getByText('AI',{exact:true}).click(); await p.waitForTimeout(900);
    await p.locator('.ai-cloud').evaluate(e=>e.scrollIntoView()).catch(()=>{});
    await shot(p,'ai-closed');
    await p.close();
    // 无权限：页面看到 release.restricted（真实情况需要一个未开通的账号；这里拦截目录响应模拟）
    p=await b.newPage({viewport:{width:1600,height:1000},deviceScaleFactor:1});
    await p.route('**/api/cut/ai/catalog**',async r=>{const res=await r.fetch();const j=await res.json();
      j.release={...(j.release||{version:'x',revision:1}),restricted:true,plans:[]};await r.fulfill({json:j})});
    await p.addInitScript(()=>{sessionStorage.setItem('cut-splash-played','1');localStorage.setItem('cut-dock-tab','rough')});
    await p.goto(B+'/?token='+tok); await p.waitForTimeout(2500);
    if(!await p.locator('.editor').count()){await p.locator('.home-body').getByText('霸总归来').first().click();await p.waitForTimeout(3000);}
    await tab(p,/剪辑方案/);
    await shot(p,'rough-noaccess');
  }
  console.log('errors',errs.length,errs.slice(0,5).join(' | '));
  await b.close();
})();
