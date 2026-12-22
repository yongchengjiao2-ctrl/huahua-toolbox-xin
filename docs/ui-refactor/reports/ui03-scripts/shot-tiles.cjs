// 补一张：声音设计第 ② 步（图块与单价）
const { chromium } = require('playwright');
const fs=require('fs');
const tok=JSON.parse(fs.readFileSync('/tmp/hh/cut/engine.json')).token;
(async()=>{
  const b=await chromium.launch(); const p=await b.newPage({viewport:{width:1600,height:1000},deviceScaleFactor:1});
  await p.addInitScript(()=>{sessionStorage.setItem('cut-splash-played','1');localStorage.setItem('cut-dock-tab','props')});
  await p.goto('http://127.0.0.1:18688/?token='+tok+'&r=1'); await p.waitForTimeout(2500);
  await fetch('http://127.0.0.1:18688/api/cut/ai/catalog?refresh=1',{headers:{'X-Cut-Token':tok}});
  if(!await p.locator('.editor').count()){await p.locator('.home-body').getByText('霸总归来').first().click();await p.waitForTimeout(3000);}
  await p.getByRole('button',{name:'音乐音效'}).first().click(); await p.waitForTimeout(400);
  await p.getByRole('radio',{name:'AI 设计'}).click(); await p.waitForTimeout(1200);
  await p.getByRole('button',{name:'选中片段'}).click();
  await p.mouse.click(900,850); await p.waitForTimeout(300);
  await p.getByRole('button',{name:'背景音乐'}).click();
  await p.getByLabel('声音要求').fill('雨夜宫墙外，脚步由远及近');
  await p.locator('.sd-step').nth(1).evaluate(e=>{const b=e.closest('.panel-body');b.scrollTop=e.offsetTop-b.offsetTop-60});
  await p.mouse.move(800,300); await p.waitForTimeout(500);
  await p.screenshot({path:'docs/ui-refactor/reports/img/ui03-sound-tiles.png'});
  console.log(await p.locator('.sd-checkout').innerText());
  await b.close();
})();
