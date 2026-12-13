(()=>{
 'use strict';
 const prior=globalThis.HuahuaGenerationEngineV3;
 if(prior?.creationId===location.pathname.split('/')[2])return;
 if(prior){
  if(!prior.dispose?.())throw Error('请先停止原作品任务或刷新左侧网页再读取');
 }
 const core=globalThis.HuahuaGeneration,creationId=location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/)?.[1];
 if(!creationId)return;
 const legacyKey='huahua-generation-v1:'+creationId,key='huahua-generation-v3:'+creationId;
 let job=null,ticking=false,owns=false,locking=null,lastRefresh=0;
 async function acquire(){if(owns)return true;if(locking)return locking;locking=new Promise(resolve=>{if(!navigator.locks){resolve(false);return;}navigator.locks.request(legacyKey,{ifAvailable:true},async lock=>{if(!lock){resolve(false);return;}owns=true;resolve(true);await new Promise(done=>{globalThis.__huahuaGenerationUnlock=done;});owns=false;});});const result=await locking;locking=null;return result;}
 try{job=JSON.parse(localStorage.getItem(key)||localStorage.getItem(legacyKey)||'null');if(['running','checking'].includes(job?.state)){job.state='paused';job.message='页面重新加载，任务已暂停；可核查后继续。';}}catch{}
 const token=()=>{let t=localStorage.getItem('token')||'';try{if(t.startsWith('"'))t=JSON.parse(t);}catch{}return t;};
 const fingerprint=async()=>Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',new TextEncoder().encode(token())))).map(x=>x.toString(16).padStart(2,'0')).join('');
 const save=()=>localStorage.setItem(key,JSON.stringify(job));
 let identityCache=null;
 async function accountId(){const hash=await fingerprint();if(identityCache?.hash===hash)return identityCache.id;const data=await request('/getLoginUserInfo');const id=data?.id??data?.userId;if(id==null)throw Error('无法确认当前831账号，请重新登录');identityCache={hash,id:String(id)};return identityCache.id;}
 async function sameAccount(){const hash=await fingerprint();if(job?.account===hash)return true;if(job?.accountId&&job.accountId===await accountId()){job.account=hash;return true;}return false;}
 function valid(){if(location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/)?.[1]!==creationId)throw Error('作品页面已切换，任务已暂停');}
 async function request(path,payload){
  valid();if(!token()||payload&&job&&!await sameAccount())throw Error('登录状态已改变，请重新读取并创建任务');
  const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),payload?300000:25000);
  try{const r=await fetch('/api'+path,{credentials:'include',cache:'no-store',signal:controller.signal,method:payload?'POST':'GET',headers:{Authorization:'Bearer '+token(),...(payload?{'Content-Type':'application/json'}:{})},...(payload?{body:JSON.stringify(payload)}:{})});
   const text=await r.text();let v;try{v=JSON.parse(text);}catch{throw Error('HTTP '+r.status+'：831未返回可解析的任务结果');}
   if(!r.ok||Number(v.code)!==0){const e=Error(v.msg||v.message||('HTTP '+r.status));e.explicit=true;e.fatal=r.status===401||r.status===403||[30007,30013].includes(Number(v.code))||/余额不足|积分不足|未登录|权限|请先设置.*密钥/.test(e.message);throw e;}return v.data;
  }finally{clearTimeout(timer);}
 }
 function currentTemplate(){
  const label=Array.from(document.querySelectorAll('span')).find(el=>el.textContent.trim()==='分镜分析提示词');
  const title=label?.parentElement?.nextElementSibling?.querySelector('span')?.textContent.trim();
  return title&&!title.startsWith('请选择')?title:'';
 }
 async function videoModels(){
  const [data,channels]=await Promise.all([request('/model/queryByType'),request('/secret/queryByType?type=3')]);
  // Same video channel selector as the storyboard page. Keep only public option fields.
  const names=new Map(core.array(channels).map(c=>[String(c.id),String(c.name||'')]));
  if(!names.size)throw Error('当前账号没有可用视频渠道，请先在 831 配置渠道商');
  return core.array(data?.[2]).map(m=>({id:m.id,name:m.name,prices:core.array(m.prices)
    .filter(p=>p.supplierId!=null&&names.has(String(p.supplierId)))
    .map(p=>({supplierId:p.supplierId,name:names.get(String(p.supplierId))||p.supplierName||'',defaultFlag:Number(p.defaultFlag)===1,
      resolutions:core.array(p.priceList).map(r=>r.name).filter(Boolean)}))}));
 }
 async function validateModel(config){
  const model=(await videoModels()).find(m=>String(m.id)===String(config.modelId));
  const supplier=model?.prices.find(p=>String(p.supplierId)===String(config.supplierId));
  if(!supplier?.resolutions.includes(config.resolution)||!['16:9','9:16','1:1','4:3','3:4','21:9'].includes(config.ratio))
    throw Error('模型、渠道商或分辨率已变化，请重新读取');
  config.modelName=model.name;config.supplierName=supplier.name;config.templateName=currentTemplate();
 }
 function snapshot(){return job?{state:job.state,message:job.message,startAt:job.startAt,createdAt:job.createdAt,reportName:job.reportName,chapters:job.chapters,items:job.items.map(({id,title,state,reason,seconds,attempts,chapterId,chapterTitle,videoUrl,lastError,failures,submitOutcome,serverState,serverCheckedAt,acceptedCount,refreshError,manualRounds})=>({id,title,state,reason,seconds,attempts,chapterId,chapterTitle,videoUrl,lastError,failures,submitOutcome,serverState,serverCheckedAt,acceptedCount,refreshError,manualRounds})),config:job.config}:null;}
 const clean=v=>String(v||'').replace(/sk-[A-Za-z0-9_-]+/g,'[已隐藏]').replace(/"(?:secret|token|authorization)"\s*:\s*"[^"]*"/gi,'"private":"[已隐藏]"');
 async function refreshResults(){
  if(!job)return;let next=0;
  await Promise.all(Array.from({length:Math.min(6,job.items.length)},async()=>{while(next<job.items.length){
   const item=job.items[next++];try{const shot=await request('/chapterSence/queryById?id='+encodeURIComponent(item.id));
   if(String(shot.id)!==String(item.id)||String(shot.chapterId)!==String(item.chapterId))throw Error('分镜归属异常');
   const videos=core.array(shot.videoUrls),p=core.inspect(shot,{failureIgnoreIds:job.continuousRetry?core.array(shot.videoUrls).map(v=>String(v.id)):item.retryBaseline});item.serverCheckedAt=Date.now();item.refreshError='';item.seconds=globalThis.HuahuaDuration.parseShot(shot).seconds;
   item.serverState=p.state==='success'?'success':p.state==='pending'?'pending':videos.length?'failed':'none';
   if(p.state==='success'){item.state='success';item.reason='831已返回生成成功，无需继续';item.lastError='';item.submitOutcome='accepted';item.videoUrl=/^https:\/\//.test(p.video?.videoUrl||'')?p.video.videoUrl:'';}
   else if(p.state==='pending'){item.state='pending';item.reason='831正在生成，只需等待';item.submitOutcome='accepted';}
   else if(videos.length){item.failures=(item.directFailures||0)+(p.failures||0);item.state=p.state==='unknown'||item.failures>=2&&!job.continuousRetry?'blocked':'ready';item.lastError=clean(p.reason);item.reason=item.state==='blocked'?'生成失败，已停止自动重试':'生成失败，待继续处理';item.submitOutcome='accepted';}
   else if(item.state==='pending'&&item.posted){item.state='uncertain';item.reason='此前提交已返回，但当前未查到任务，请先核查';}
   }catch(e){item.refreshError=clean(e.message);}
  }}));lastRefresh=Date.now();save();
 }
 async function process(item){
  if(job.state!=='running'||item.refreshError||item.nextAt>Date.now())return;
  try{
   const shot=await request('/chapterSence/queryById?id='+encodeURIComponent(item.id));
   if(String(shot.id)!==String(item.id)||String(shot.chapterId)!==String(item.chapterId))throw Error('分镜归属异常');
   item.seconds=globalThis.HuahuaDuration.parseShot(shot).seconds;
   const videos=core.array(shot.videoUrls),p=core.prepare(shot,job.config,globalThis.HuahuaDuration.parseShot,{failureIgnoreIds:job.continuousRetry?core.array(shot.videoUrls).map(v=>String(v.id)):item.retryBaseline});
   item.serverCheckedAt=Date.now();item.refreshError='';item.serverState=p.state==='success'?'success':p.state==='pending'?'pending':videos.length?'failed':'none';
   if(p.reason)item.lastError=clean(p.reason);
   if(p.state==='success'){item.state='success';item.reason='生成成功';item.lastError='';item.submitOutcome='accepted';item.serverState='success';item.videoUrl=/^https:\/\//.test(p.video?.videoUrl||'')?p.video.videoUrl:'';return;}
   if(p.state==='pending'){item.state='pending';item.submitOutcome='accepted';item.serverState='pending';item.reason='正在生成，不重复提交';item.nextAt=Date.now()+3000;return;}
   if(p.state!=='ready'){item.state='blocked';item.reason=p.reason||'其他失败已达2次或状态不明';return;}
   item.failures=(item.directFailures||0)+p.failures;
   if(item.failures>=2&&!job.continuousRetry){item.state='blocked';item.reason='其他失败已达2次';return;}
   // A POST with a lost response is never automatically repeated.
   if(item.state==='uncertain'){item.reason='上次提交结果不明，可点击“核查后继续”重新查询831';return;}
   if(item.posted){
    const newer=videos.filter(v=>!(item.beforeIds||[]).includes(String(v.id)));
    if(!newer.length){item.state=Date.now()-item.submittedAt>300000?'uncertain':'pending';item.reason='等待831任务入库，暂不重复提交';item.nextAt=Date.now()+3000;return;}
    item.posted=false;item.state='ready';item.nextAt=Date.now()+3000;item.reason='返回失败，等待重试';return;
   }
   if(job.state!=='running')return;
   item.seconds=p.payload.duration;item.attempts=(item.attempts||0)+1;item.state='uncertain';item.submitOutcome='sending';item.beforeIds=videos.map(v=>String(v.id));item.submittedAt=Date.now();save();
   try{await request('/ai/video/createVideoTask',p.payload);item.state='pending';item.serverState='pending';item.lastError='';item.submitOutcome='accepted';item.acceptedCount=(item.acceptedCount||0)+1;item.posted=true;item.nextAt=Date.now()+3000;item.reason='已提交 '+item.seconds+' 秒，等待结果';}
   catch(e){item.submitOutcome=e.explicit?'rejected':'unknown';item.lastError=clean(e.name==='AbortError'?'831任务创建响应超过5分钟，已停止等待':e.message);if(e.fatal){item.serverState='none';item.posted=false;item.state='ready';item.reason='831明确拒绝：'+item.lastError;throw e;}if(!e.explicit){item.state='uncertain';item.reason='提交响应未确认：'+item.lastError+'；可核查后继续';return;}item.posted=false;item.serverState='failed';const retry=core.transient(e.message);if(!retry){item.directFailures=(item.directFailures||0)+1;item.failures++;}item.state=item.failures>=2&&!job.continuousRetry?'blocked':'ready';item.reason=retry?'临时失败，稍后继续':('其他失败 '+item.failures+'/2');item.nextAt=Date.now()+Math.min(60000,5000*Math.pow(2,Math.min(item.attempts-1,4)));}
  }catch(e){job.state='paused';job.message=e.message;}
  finally{save();}
 }
 async function tick(){
  if(ticking||!job||job.state==='checking')return;
  if(!['scheduled','running'].includes(job.state)){
   if(Date.now()-lastRefresh<10000)return;ticking=true;try{await refreshResults();}catch(e){job.message=clean(e.message);save();}finally{ticking=false;}return;
  }
  ticking=true;
  try{
   if(!await acquire())throw Error('此作品已有其他窗口在运行任务，请在原窗口操作');
   valid();if(!await sameAccount())throw Error('登录状态已改变，任务已暂停');
   if(job.state==='scheduled'){if(Date.now()<job.startAt)return;await validateModel(job.config);if(job.state!=='scheduled')return;job.state='running';job.message='正在批量生成';save();}
   const eligible=i=>!i.refreshError&&(!job.retrySelection||String(i.id)===job.retrySelection||i.state==='pending');
   const queue=job.items.filter(i=>eligible(i)&&['ready','pending','uncertain'].includes(i.state));let next=0;
   await Promise.all(Array.from({length:Math.min(job.config.concurrency,queue.length)},async()=>{while(next<queue.length&&job.state==='running')await process(queue[next++]);}));
   if(job.state==='running'&&!job.items.some(i=>eligible(i)&&['ready','pending'].includes(i.state))){job.state='complete';job.message=job.items.some(i=>i.state==='uncertain')?'部分提交结果未确认，可核查后继续':'处理结束；请查看失败及待核对镜头';save();}
  }catch(e){job.state='paused';job.message=e.message;save();}finally{ticking=false;}
 }
 async function recover(){
  const uncertain=job.items.filter(i=>i.state==='uncertain');if(!uncertain.length)return;
  const read=async item=>{const s=await request('/chapterSence/queryById?id='+encodeURIComponent(item.id));if(String(s.id)!==String(item.id)||String(s.chapterId)!==String(item.chapterId))throw Error('分镜归属异常');return s;};
  job.state='checking';job.message='正在核查未确认镜头，期间不提交生成任务';save();let next=0;
  try{await Promise.all(Array.from({length:Math.min(6,uncertain.length)},async()=>{while(next<uncertain.length&&job.state==='checking'){
   const item=uncertain[next++];let shot=await read(item),result=core.reconcile(item,shot,Date.now());
   if(result.state==='checking'){await new Promise(r=>setTimeout(r,10000));if(job.state!=='checking')return;shot=await read(item);result=core.reconcile(item,shot,Date.now(),true);}
   item.state=result.state==='unknown'?'blocked':result.state;item.reason=result.reason||({success:'831已返回成功，跳过',pending:'831正在生成，不重复提交',blocked:'其他失败已达2次，停止'})[result.state]||'请人工核对';
   item.failures=(item.directFailures||0)+(result.failures||0);if(item.state==='ready'&&item.failures>=2&&!job.continuousRetry){item.state='blocked';item.reason='其他失败已达2次，停止';}
   if(result.reason&&result.state==='blocked')item.lastError=result.reason;
   if(item.state==='ready'){item.posted=false;item.nextAt=0;}if(item.state==='pending')item.nextAt=Date.now()+3000;if(item.state==='success'&&/^https:\/\//.test(result.video?.videoUrl||''))item.videoUrl=result.video.videoUrl;save();
  }}));}catch(e){job.message='核查失败，任务已暂停：'+e.message;throw e;}finally{if(job.state==='checking')job.state='paused';save();}
 }
 function dispose(){
  if(ticking||locking||['running','scheduled','checking'].includes(job?.state))return false;
  clearInterval(timer);
  if(owns)globalThis.__huahuaGenerationUnlock();
  return true;
 }
 globalThis.HuahuaGenerationEngineV3={version:3,creationId,dispose,async action(a){
  valid();
  if(a.operation==='read'){
   const chapters=await request('/chapter/getAll?creationId='+creationId+'&sortType=asc');
   const models=await videoModels();
   if(job&&!ticking&&!['running','scheduled','checking'].includes(job.state))await refreshResults();
   return {chapters:core.array(chapters).map(c=>({id:c.id,name:c.name})),template:currentTemplate(),models,job:snapshot()};
  }
  if(a.operation==='refresh'){if(ticking||['running','scheduled','checking'].includes(job?.state))throw Error('任务正在处理，请稍后刷新');await refreshResults();return snapshot();}
  if(a.operation==='checkpoint')return job?JSON.parse(JSON.stringify(job)):null;
  if(a.operation==='restore'){
   if(job)throw Error('当前已有任务，未覆盖本机记录');
   const saved=a.job;if(!saved||String(saved.config?.creationId)!==creationId||!Array.isArray(saved.items)||saved.items.length>20000||new Set(saved.items.map(i=>String(i.id))).size!==saved.items.length)throw Error('本机记录格式或作品不匹配');
   job=JSON.parse(JSON.stringify(saved));if(!await sameAccount()){job=null;throw Error('本机记录属于其他账号，未恢复');}job.state='paused';job.message='已恢复本机记录，先刷新结果再继续';save();await refreshResults();return snapshot();
  }
  if(a.operation==='retryFailed'){
   if(!job||!['paused','complete'].includes(job.state)||ticking)throw Error('请先停止当前提交，再续点失败分镜');
   if(!await acquire())throw Error('其他窗口在运行');if(!await sameAccount()){if(job.accountId)throw Error('账号已变化');job.accountId=await accountId();job.account=await fingerprint();}
   await validateModel(job.config);job.continuousRetry=!!a.continuous;job.retrySelection=a.shotId&&a.shotId!=='all'?String(a.shotId):null;job.state='checking';job.message='正在核对失败分镜，成功和生成中不会重复点击';save();
   try{await refreshResults();let next=0;const candidates=job.items.filter(i=>i.state!=='success'&&i.state!=='pending'&&i.state!=='uncertain'&&!i.refreshError&&(a.shotId==='all'||!a.shotId||String(i.id)===String(a.shotId)));
    await Promise.all(Array.from({length:Math.min(6,candidates.length)},async()=>{while(next<candidates.length){const item=candidates[next++],shot=await request('/chapterSence/queryById?id='+encodeURIComponent(item.id));if(String(shot.id)!==String(item.id)||String(shot.chapterId)!==String(item.chapterId))throw Error('分镜归属异常');const videos=core.array(shot.videoUrls),baseline=videos.map(v=>String(v.id)),p=core.prepare(shot,job.config,globalThis.HuahuaDuration.parseShot,{failureIgnoreIds:baseline});
     if(p.state==='success'||p.state==='pending'){item.state=p.state;continue;}
     if(p.state!=='ready'){item.state='blocked';item.reason=p.reason||'状态不明，未提交';continue;}
     item.retryBaseline=baseline;item.directFailures=0;item.failures=0;item.posted=false;item.nextAt=0;item.state='ready';item.reason='手动开启新一轮续点';item.manualRounds=(item.manualRounds||0)+1;
    }}));await recover();job.state=job.items.some(i=>['ready','pending'].includes(i.state)&&!i.refreshError)?'running':'complete';job.message=job.state==='running'?(job.continuousRetry?'正在持续续点失败分镜，可随时停止':'正在续点，本轮普通失败最多2次'):'核对完成，没有可自动提交的镜头';save();setTimeout(tick,0);return snapshot();
   }catch(e){job.state='paused';job.message='续点已暂停：'+clean(e.message);save();throw e;}
  }
  if(a.operation==='status')return snapshot();
  if(a.operation==='stop'){if(job){job.state='paused';job.message='已停止后续提交，已提交的任务继续在831生成';save();}return snapshot();}
  if(a.operation==='resume'){
   if(!await acquire())throw Error('此作品已有其他窗口在运行任务');if(!job||!['paused','complete'].includes(job.state))throw Error('没有可继续的任务');if(ticking)throw Error('上一轮仍在结束，请稍后再继续');if(!await sameAccount())throw Error('登录账号已变化');
   await validateModel(job.config);if(job.startAt>Date.now()){job.state='scheduled';job.message='等待定时启动';save();return snapshot();}await recover();job.state=job.items.some(i=>['ready','pending'].includes(i.state))?'running':'complete';job.message=job.state==='running'?'核查完成，继续处理中':'核查完成；请查看仍需人工核对的镜头';save();return snapshot();
  }
  if(a.operation==='start'){
   if(!await acquire())throw Error('此作品已有其他窗口在运行任务');
   if(ticking)throw Error('上一轮仍在结束，请稍后再开始');
   if(job&&['running','scheduled','checking'].includes(job.state))throw Error('请先停止当前任务');
   const config={...a.config,creationId};if(!Number.isSafeInteger(config.concurrency)||config.concurrency<1)throw Error('并发数需为正整数');
   await validateModel(config);
   const chapters=core.array(await request('/chapter/getAll?creationId='+creationId+'&sortType=asc'));
   const from=chapters.findIndex(c=>String(c.id)===String(a.from)),to=chapters.findIndex(c=>String(c.id)===String(a.to));if(from<0||to<from)throw Error('章节区间无效');
   const items=[],selected=chapters.slice(from,to+1),previous=new Map((job&&await sameAccount()?job.items:[]).map(i=>[String(i.id),i]));let next=0;
   await Promise.all(Array.from({length:Math.min(6,selected.length)},async()=>{while(next<selected.length){const c=selected[next++],shots=core.array(await request('/chapterSence/queryByChapterId?chapterId='+c.id));for(let i=0;i<shots.length;i++){const s=shots[i];if(s.id==null||String(s.chapterId)!==String(c.id))throw Error('分镜归属异常');const old=previous.get(String(s.id));items.push({...(old||{}),id:s.id,chapterId:c.id,chapterTitle:c.name,title:c.name+' / 镜头'+(i+1),state:old?.state==='success'?'success':old?.state==='uncertain'?'uncertain':'ready',attempts:old?.attempts||0,directFailures:old?.directFailures||0,failures:old?.failures||0,nextAt:0});}}}));
   items.sort((a,b)=>selected.findIndex(c=>String(c.id)===String(a.chapterId))-selected.findIndex(c=>String(c.id)===String(b.chapterId))||a.title.localeCompare(b.title,'zh-CN',{numeric:true}));
   if(new Set(items.map(i=>String(i.id))).size!==items.length)throw Error('分镜编号重复');if(!items.length)throw Error('所选区间没有分镜');
   const startAt=a.startAt?core.nextTime(a.startAt):Date.now();job={state:a.startAt?'scheduled':'running',startAt,createdAt:Date.now(),reportName:'831生成核验_'+creationId+'_'+Date.now()+'.html',chapters:selected.map(c=>({id:c.id,name:c.name})),config,account:await fingerprint(),accountId:await accountId(),items,message:a.startAt?'等待定时启动':'正在批量生成'};save();if(!a.startAt)setTimeout(tick,0);return snapshot();
  }
  throw Error('未知任务操作');
 }};
 const timer=setInterval(tick,2000);
})();
