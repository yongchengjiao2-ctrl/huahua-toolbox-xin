// 用法：node drive.cjs <up|hh> <light|dark> <routes|crawl> [过滤正则] [分片i/n]
const {chromium}=require('playwright');const fs=require('fs');
(async()=>{
const {SITES,login,S}=await import('./lib.mjs');
const [,,sn,theme,mode,filt='.',shard='0/1']=process.argv;const site=SITES[sn];const seed=JSON.parse(fs.readFileSync(`${S}/par/seed-${sn}.json`));
const [si,sc]=shard.split('/').map(Number);
const auth=await login(site);
const {api}=await import('./lib.mjs');
const team=(await api(site,auth,'GET','/teams'));const tid=(team.teams||team)[0]?.id||'none';
const P=`/projects/${seed.drama}`,E=`${P}/e/${seed.ep}`;
const R=[['home','/'],['create-image','/?mode=image'],['assets','/assets'],['canvas-list','/canvas'],['canvas-editor','/canvas/cv-main'],['projects','/projects'],['project-new','/projects/new'],['project-detail',P],['episode',E],['episode-seg',E+'?segment=0'],['episode-final',E+'?tab=final'],['ecommerce','/ecommerce'],['wb-image','/toolbox/image'],['wb-video','/toolbox/video'],['media-parse','/toolbox/media-parse'],['teams','/teams'],['team-canvas',`/teams/${tid}/canvas`],['team-assets',`/teams/${tid}/assets`],['team-create',`/teams/${tid}/create`],['team-members',`/teams/${tid}/members`],['team-wallet',`/teams/${tid}/wallet`],['skills','/skills'],['plugins','/plugins'],['eagle','/plugins/eagle'],['bridge','/bridge'],['bridge-pair','/bridge/pair'],['tasks','/tasks'],...['profile','preferences','models','prompts','agent-memory','channels','runninghub','storage','ark-assets','feedbacks','diagnostics','legacy-data'].map(s=>['set-'+s,'/settings?section='+s]),['referral','/referral'],['wallet','/wallet'],['welcome','/welcome'],['login','/login'],['share-bad','/share/canvas/none'],['ark-result','/ark-portrait/result'],['notfound','/no-such-page'],['about','/about']];
const out=`${S}/out/${sn}/${theme}/${mode}`;fs.mkdirSync(out,{recursive:true});
if(mode==='crawl'){const f=`${out}/_${si}-${sc}-${filt.replace(/\W/g,'')}.lock`;if(fs.existsSync(f))return;fs.writeFileSync(f,'')}
const b=await chromium.launch({args:['--no-sandbox'],env:{...process.env,LC_ALL:'C.UTF-8'}});
const mk=async(who=auth)=>{const c=await b.newContext({viewport:{width:1440,height:900},locale:'zh-CN',reducedMotion:'reduce'});
 const h=new URL(site.base).hostname;await c.addCookies(who.cookie.split('; ').map(x=>({name:x.split('=')[0],value:x.slice(x.indexOf('=')+1),domain:h,path:'/'})));
 await c.route(u=>!['127.0.0.1','localhost'].includes(u.hostname),r=>r.abort());if(mode==='crawl')await c.route(/live2d|moc3|\/doll\//i,r=>r.abort());await c.addInitScript(t=>{localStorage.setItem('yingce:theme_store',JSON.stringify({state:{theme:t},version:0}));const s=document.createElement('style');s.textContent='*{animation-duration:.01s!important;transition-duration:.01s!important}';document.addEventListener('DOMContentLoaded',()=>document.head.append(s))},theme);return c};
const grab=pg=>pg.evaluate(()=>{const vis=e=>{const r=e.getBoundingClientRect(),c=getComputedStyle(e);return r.width>1&&r.height>1&&c.visibility!=='hidden'&&c.display!=='none'&&+c.opacity>0.05};const t=new Set();
 for(const e of document.querySelectorAll('body *')){if(['SCRIPT','STYLE'].includes(e.tagName)||!vis(e))continue;for(const n of e.childNodes)if(n.nodeType===3&&n.textContent.trim())t.add(n.textContent.trim().replace(/\s+/g,' '));for(const a of ['aria-label','placeholder','title'])if(e.getAttribute(a))t.add('['+a+'] '+e.getAttribute(a).trim())}return [...t]});
const settle=async(pg,ms=300)=>{let last=-1,same=0,idle=0;for(let i=0;i<45;i++){const [n,busy]=await pg.evaluate(()=>{const t=document.body?document.body.innerText:'';return [t.length,/正在打开|正在恢复|正在加载|正在读取|加载中|准备当前页面/.test(t)||t.trim().length<5||!!document.querySelector('.ant-skeleton-active,.ant-spin-spinning')]}).catch(()=>[0,true]);if(!busy&&n===last){if(++same>=2)break}else same=0;if(!busy&&++idle>=6)break;last=n;await pg.waitForTimeout(250)}await pg.waitForTimeout(ms)};
const res=[];const flush=()=>fs.writeFileSync(`${out}/_${si}-${sc}-${filt.replace(/\W/g,'')}.json`,JSON.stringify(res,null,1));
const todo=R.filter(([k])=>new RegExp(filt).test(k)).filter((_,i)=>i%sc===si);
const c=await mk();
const newPage=async()=>{const pg=await c.newPage();pg.errs=[];pg.on('pageerror',e=>pg.errs.push('JS '+e.message.slice(0,200)));pg.on('request',r=>{const p=new URL(r.url());if(sn==='hh'&&p.port==='18790'&&!p.pathname.startsWith('/yingce-canvas')&&!p.pathname.startsWith('/api/public/resources/')&&r.url().startsWith('http'))pg.errs.push('根路径请求 '+p.pathname)});pg.on('response',r=>{if(r.status()>=400)pg.errs.push(r.status()+' '+r.request().method()+' '+r.url().replace(site.api,'/api').replace(site.base+site.app,'').slice(0,160))});return pg};
for(const [k,u] of todo){
 let pg=await newPage();const go=async()=>{await pg.goto(site.base+site.app+u,{waitUntil:'domcontentloaded'});await settle(pg,/canvas-ed|episode/.test(k)?1200:300);for(let i=0;i<3;i++){const d=pg.getByRole('button',{name:/^(今日不再提醒|我知道了|关闭公告|知道了|稍后再说|跳过引导)/}).first();if(await d.isVisible().catch(()=>0))await d.click().catch(()=>{});else break}await pg.waitForTimeout(250)};
 try{await go();}catch(e){res.push({k,u,err:String(e).slice(0,200)});await pg.close();continue}
 const base=await grab(pg);const shot=n=>pg.screenshot({path:`${out}/${n}.jpg`,type:'jpeg',quality:60}).catch(()=>{});
 if(mode==='routes'){await shot(k);const pos=await pg.evaluate(()=>{const o={};for(const e of document.querySelectorAll('body *')){if(['SCRIPT','STYLE'].includes(e.tagName))continue;for(const n of e.childNodes)if(n.nodeType===3&&n.textContent.trim()){const r=e.getBoundingClientRect();if(r.width<2||r.height<2)continue;const c=getComputedStyle(e),t=n.textContent.trim().replace(/\s+/g,' ');(o[t]??=[]).push([Math.round(r.x),Math.round(r.y),Math.round(r.width),Math.round(r.height),c.fontSize,c.fontWeight])}}return o});res.push({k,u,pos,url:pg.url().replace(site.base+site.app,''),text:base,errs:[...new Set(pg.errs)]});flush();await pg.close();continue}
 // crawl
 const names=()=>pg.evaluate(shell=>{const o=[];for(const e of document.querySelectorAll('button,[role=button],[role=tab],[role=combobox],[role=menuitem],.ant-select')){const r=e.getBoundingClientRect();if(r.width<4||r.height<4||r.top>5000||e.disabled||(!shell&&e.closest('[class*=app-workspace-sidebar],.app-workspace-topbar,.space-switcher,[class*=canvas-agent-launcher]')))continue;const cs=getComputedStyle(e);if(cs.visibility==='hidden')continue;const n=(e.getAttribute('aria-label')||e.innerText||e.getAttribute('title')||'').trim().replace(/\s+/g,' ').slice(0,40);if(n&&!o.includes(n))o.push(n)}return o},k==='home');
 const list=(await names()).slice(0,60);const bset=new Set(base);res.push({k,u,buttons:list});
 const click=n=>pg.evaluate(n=>{for(const e of document.querySelectorAll('button,[role=button],[role=tab],[role=combobox],[role=menuitem],.ant-select')){const r=e.getBoundingClientRect();if(r.width<4||r.height<4||e.disabled)continue;const m=(e.getAttribute('aria-label')||e.innerText||e.getAttribute('title')||'').trim().replace(/\s+/g,' ').slice(0,40);if(m===n){e.setAttribute('data-crawl','1');return true}}return false},n);
 let i=0;for(const n of list){i++;if(/^(退出登录|暂停|播放)$/.test(n))continue;try{
  await pg.evaluate(()=>document.querySelectorAll('[data-crawl]').forEach(e=>e.removeAttribute('data-crawl')));
  if(!await click(n)){await go();if(!await click(n)){res.push({k,b:n,miss:1});continue}}
  const u0=pg.url();pg.errs.length=0;const pop=c.waitForEvent('page',{timeout:450}).catch(()=>null);
  await pg.locator('[data-crawl]').first().click({timeout:2500,force:false}).catch(async()=>{await pg.locator('[data-crawl]').first().dispatchEvent('click',{},{timeout:1000}).catch(()=>{})});
  const p2=await pop;await pg.waitForTimeout(350);const now=await grab(pg);const add=now.filter(x=>!bset.has(x)),del=base.filter(x=>!now.includes(x)).length;
  const moved=pg.url()!==u0;const id=`${k}~${String(i).padStart(2,'0')}`;const rec={k,b:n,add:add.slice(0,400),del,url:moved?pg.url().replace(site.base+site.app,''):undefined,popup:p2?p2.url().replace(site.base+site.app,''):undefined,errs:[...new Set(pg.errs)]};
  if(add.length>1){rec.shot=id;await shot(id)}res.push(rec);if(p2)await p2.close();
  if(moved||del>3||add.length>0){await pg.keyboard.press('Escape');await pg.waitForTimeout(200);const back=await grab(pg);const gone=base.filter(x=>!back.includes(x)).length,extra=back.filter(x=>!bset.has(x)).length;if(moved||gone+extra>6)await go()}
 }catch(e){res.push({k,b:n,err:String(e).slice(0,150)});await pg.close().catch(()=>{});pg=await newPage();await go().catch(()=>{})}flush()}
 await pg.close();flush();
}
await b.close();
})().catch(e=>{console.error(e);process.exit(1)});
