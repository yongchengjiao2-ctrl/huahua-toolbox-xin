const { chromium } = require('playwright');
const fs=require('fs');
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
const OUT=process.env.OUT||'docs/ui-refactor/reports/img/';
const B='http://127.0.0.1:18688';
(async()=>{
  const b=await chromium.launch();
  const errs=[];
  const page=async(w,h)=>{const p=await b.newPage({viewport:{width:w,height:h},deviceScaleFactor:1});
    p.on('pageerror',e=>errs.push(String(e))); p.on('console',m=>{if(m.type()==='error')errs.push(m.text())});
    await p.addInitScript(()=>{try{sessionStorage.setItem('cut-splash-played','1');localStorage.setItem('cut-dock-collapsed','');localStorage.setItem('cut-dock-tab','props')}catch{}});
    await p.goto(`${B}/?token=${tok}`); await p.waitForTimeout(2500); return p;};
  const toEditor=async(p)=>{ if(!await p.locator('.editor').count()){ await p.locator('.home-body').getByText('霸总归来').first().click(); } await p.waitForTimeout(3000); };
  const toHome=async(p)=>{ if(await p.locator('.editor').count()){ await p.getByRole('button',{name:'返回首页'}).click(); await p.waitForTimeout(1800);} };
  const shot=async(p,n)=>{ const o=await p.evaluate(()=>({sw:document.documentElement.scrollWidth,iw:innerWidth})); await p.screenshot({path:OUT+'ui02-'+n+'.png'}); console.log(n,JSON.stringify(o)); };
  // 点标尺定位播放头（标尺在时间线画布顶部 26px 内）；tl 为时间线往下滚的像素，让最后一条音效轨也露出来
  const seekTo=async(p,sec,tl=0)=>{ const box=await p.locator('.tl-scroll').boundingBox(); const pps=await p.evaluate(()=>{const r=document.querySelector('.tl-tools input[type=range]');return Math.exp(Number(r.value))});
    await p.mouse.click(box.x+14+sec*pps, box.y+12); if(tl) await p.evaluate((v)=>{document.querySelector('.tl-scroll').scrollTop=v},tl); await p.mouse.move(5,500); await p.waitForTimeout(900); };

  let p=await page(1600,1000);
  await toHome(p); await shot(p,'home');
  await p.getByRole('button',{name:'AI 一键成片'}).click(); await p.waitForTimeout(700); await shot(p,'wizard');
  await p.keyboard.press('Escape'); await p.waitForTimeout(400);
  await toEditor(p);
  await seekTo(p,8.4,26);
  await shot(p,'editor');
  // 属性：选中主轨第二段
  await p.mouse.click(760,850); await p.waitForTimeout(700); await shot(p,'dock-props');
  await p.keyboard.press('Escape'); await p.waitForTimeout(300);
  await p.getByRole('tab',{name:/AI 助手/}).click(); await p.waitForTimeout(800); await shot(p,'dock-ai');
  await p.getByRole('tab',{name:/剪辑方案/}).click(); await p.waitForTimeout(800); await shot(p,'dock-plan');
  await p.getByRole('tab',{name:/属性/}).click(); await p.waitForTimeout(300);
  await p.keyboard.press('Shift+Slash'); await p.waitForTimeout(500); await shot(p,'shortcuts');
  await p.keyboard.press('Escape'); await p.waitForTimeout(300);
  await p.getByRole('button',{name:'收起面板'}).click(); await p.waitForTimeout(600); await shot(p,'dock-collapsed');
  await p.getByRole('button',{name:'展开面板'}).click(); await p.waitForTimeout(400);
  await p.keyboard.press('Control+e'); await p.waitForTimeout(900); await shot(p,'export');
  await p.keyboard.press('Escape'); await p.waitForTimeout(300);
  await p.locator('.tb-mcp').click(); await p.waitForTimeout(800); await shot(p,'settings-mcp');
  await p.keyboard.press('Escape');
  await p.close();
  for (const [w,h,n] of [[1440,900,'1440'],[925,1000,'925'],[390,844,'390']]) {
    p=await page(w,h); await toEditor(p); await seekTo(p,8.4); await shot(p,n);
    if(n==='925'){ await toHome(p); await shot(p,'home-925'); }
    await p.close();
  }
  console.log('errors:',errs.length, errs.slice(0,4).join(' | '));
  await b.close();
})();
