const { chromium } = require('playwright');
const fs=require('fs');
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
const OUT=process.env.OUT||'/tmp/claude-0/s/936863191317/scratchpad/';
(async()=>{
  const b=await chromium.launch();
  const p=await b.newPage({viewport:{width:1600,height:1000},deviceScaleFactor:1});
  const errs=[];p.on('pageerror',e=>errs.push(String(e)));p.on('console',m=>{if(m.type()==='error')errs.push(m.text())});
  await p.addInitScript(()=>{try{sessionStorage.setItem('cut-splash-played','1');localStorage.setItem('cut-dock-collapsed','')}catch{}});
  await p.goto('http://127.0.0.1:18688/?token='+tok);await p.waitForTimeout(2500);
  if(!await p.locator('.editor').count()){await p.locator('.home-body').getByText('霸总归来').first().click();await p.waitForTimeout(3000);}
  const steps=(process.env.STEPS||'music,chat,rough,ai').split(',');
  for(const s of steps){
    if(s==='music'){await p.getByRole('button',{name:'音乐音效'}).first().click().catch(()=>{});await p.waitForTimeout(500);
      await p.getByRole('button',{name:'AI 声音设计'}).click().catch(()=>{});await p.waitForTimeout(900);}
    if(s==='chat'){await p.getByRole('tab',{name:/AI 助手/}).click();await p.waitForTimeout(800);}
    if(s==='rough'){await p.getByRole('tab',{name:/剪辑方案/}).click();await p.waitForTimeout(800);}
    if(s==='ai'){await p.locator('.rail').getByText('AI',{exact:false}).first().click().catch(()=>{});await p.waitForTimeout(900);}
    await p.screenshot({path:OUT+'base-'+s+'.png'});
  }
  console.log('errors',errs.slice(0,5));
  await b.close();
})();
