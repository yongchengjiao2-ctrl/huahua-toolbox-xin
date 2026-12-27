const {chromium}=require('playwright');const fs=require('fs');(async()=>{const {SITES,login,S}=await import('./lib.mjs');const [,,sn,theme]=process.argv;const site=SITES[sn];const a=await login(site);
const out=`${S}/out/${sn}/${theme}/menus`;fs.mkdirSync(out,{recursive:true});const b=await chromium.launch({args:['--no-sandbox']});const c=await b.newContext({viewport:{width:1440,height:900},locale:'zh-CN',reducedMotion:'reduce'});
await c.addCookies(a.cookie.split('; ').map(x=>({name:x.split('=')[0],value:x.slice(x.indexOf('=')+1),domain:'127.0.0.1',path:'/'})));await c.route(u=>u.hostname!=='127.0.0.1',r=>r.abort());await c.addInitScript(t=>localStorage.setItem('yingce:theme_store',JSON.stringify({state:{theme:t},version:0})),theme);
const p=await c.newPage();const res=[];let errs=[];p.on('pageerror',e=>errs.push('JS '+e.message.slice(0,150)));p.on('response',r=>{if(r.status()>=400)errs.push(r.status()+' '+new URL(r.url()).pathname.replace('/yingce-canvas',''))});
const grab=()=>p.evaluate(()=>{const t=new Set();for(const e of document.querySelectorAll('body *')){const r=e.getBoundingClientRect(),s=getComputedStyle(e);if(r.width<2||r.height<2||s.visibility==='hidden'||+s.opacity<.05)continue;for(const n of e.childNodes)if(n.nodeType===3&&n.textContent.trim())t.add(n.textContent.trim().replace(/\s+/g,' '));for(const a of ['aria-label','placeholder'])if(e.getAttribute(a))t.add('['+a+'] '+e.getAttribute(a))}return [...t]});
await p.goto(site.base+site.app+'/canvas/cv-main');await p.getByRole('button',{name:'添加节点'}).waitFor({timeout:40000});await p.waitForTimeout(1500);const nm=p.getByRole('button',{name:/^今日不再提醒/});if(await nm.isVisible().catch(()=>0))await nm.click();
const fit=async()=>{await p.keyboard.press('Escape');await p.mouse.click(1350,130);await p.waitForTimeout(150);await p.getByRole('button',{name:'精确缩放'}).click();await p.getByRole('button',{name:'适应画布'}).click();await p.keyboard.press('Escape');await p.waitForTimeout(500)};
await fit();let base=new Set(await grab());
const rec=async(k,fn)=>{errs=[];try{await p.keyboard.press('Escape');await p.mouse.click(1350,130);await p.waitForTimeout(150);await fn();await p.waitForTimeout(450);const t=await grab();await p.screenshot({path:`${out}/${k}.jpg`,type:'jpeg',quality:60});res.push({k,b:'',add:t.filter(x=>!base.has(x)),errs:[...new Set(errs)]})}catch(e){res.push({k,b:'',add:[],err:e.message.slice(0,140)})}fs.writeFileSync(out+'/_a.json',JSON.stringify(res))};
const node=id=>p.locator(`[data-node-id="${id}"]`).first();
await rec('blank-right',()=>p.mouse.click(1350,160,{button:'right'}));
await rec('blank-dbl-add',()=>p.mouse.dblclick(1350,160));
await rec('blank-right-add',async()=>{await p.mouse.click(1350,160,{button:'right'});await p.locator('[data-canvas-context-menu]').getByText('添加节点').click()});
for(const id of ['n-text','n-img','n-imgempty','n-video','n-audio','n-draw','n-script','n-frame','n-conv','n-batch','n-config']){
 const at=async(button,o={})=>{const bx=await node(id).boundingBox();await p.mouse.click(bx.x+Math.min(12,bx.width/4),bx.y+Math.min(id==='n-frame'?6:bx.height/3,60),{button,...o})};
 await rec('right-'+id,()=>at('right'));await rec('select-'+id,()=>at('left'));}
await rec('right-img-category',async()=>{const bx=await node('n-img').boundingBox();await p.mouse.click(bx.x+20,bx.y+30,{button:'right'});await p.getByText('设置资产分类').click()});
await rec('right-frame-color',async()=>{const bx=await node('n-frame').boundingBox();await p.mouse.click(bx.x+12,bx.y+6,{button:'right'});await p.getByText('设置背板颜色').click()});
await rec('multi-select-toolbar',async()=>{await p.keyboard.press('Control+a')});
await rec('multi-right',async()=>{await p.keyboard.press('Control+a');await p.waitForTimeout(200);const bx=await node('n-img').boundingBox();await p.mouse.click(bx.x+20,bx.y+30,{button:'right'})});
await rec('connection-right',async()=>{const q=await p.evaluate(()=>{const e=document.querySelector('path[data-connection-id]');const m=e.getPointAtLength(e.getTotalLength()/2),r=new DOMPoint(m.x,m.y).matrixTransform(e.getScreenCTM());return[r.x,r.y]});await p.mouse.click(q[0],q[1],{button:'right'})});
await rec('search-ctrlF',()=>p.keyboard.press('Control+f'));await rec('help',()=>p.getByRole('button',{name:/快捷键|帮助/}).first().click());
await rec('text-dblclick',async()=>{const bx=await node('n-text').boundingBox();await p.mouse.dblclick(bx.x+20,bx.y+40)});
await rec('drawing-open',async()=>{await node('n-draw').dblclick();await p.waitForTimeout(2500)});
await b.close()})().catch(e=>{console.error(e.message.slice(0,300));process.exit(1)});
