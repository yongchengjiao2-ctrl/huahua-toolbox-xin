(()=>{
 'use strict';
 const $=id=>document.getElementById('generation'+id);
 let context=null,models=[],chapters=[],job=null,busy=false,lastSaved='',polling=false;
 const status=t=>$('Status').textContent=t;
 document.querySelector('.tabs').addEventListener('click',event=>{
  const button=event.target.closest('button');if(!button)return;const active=button.id==='tabGeneration';
  $('Section').style.display=active?'block':'none';document.body.classList.toggle('generation-view',active);
  if(active){for(const id of ['sectionDuration','sectionEpisode','sectionScript','sectionAssetUpload','sectionAssetProcess'])document.getElementById(id).style.display='none';document.querySelector('.path-card').style.display='none';}
  if(active&&!busy&&!polling&&!['running','scheduled','checking'].includes(job?.state))$('Read').click();
 });
 async function call(operation,extra={}){
  if(!context)throw Error('请先读取左侧作品');
  const tab=await chrome.tabs.get(context.tabId);if(new URL(tab.url).origin!==context.origin||new URL(tab.url).pathname!==context.path)throw Error('左侧作品已切换，请返回原作品再读取任务');
  const result=await chrome.scripting.executeScript({target:{tabId:context.tabId},world:'MAIN',func:async a=>{try{return {ok:true,value:await globalThis.HuahuaGenerationEngineV3.action(a)};}catch(e){return {ok:false,error:e.message};}},args:[{operation,...extra}]});
  if(!result?.[0]?.result?.ok)throw Error(result?.[0]?.result?.error||'831任务引擎未就绪');return result[0].result.value;
 }
 function render(){
  const active=job&&['scheduled','running','checking'].includes(job.state),recoverable=job?.items?.some(i=>i.state==='uncertain');
  $('Start').disabled=busy||!context||!$('Resolution').value||active;$('Schedule').disabled=busy||!context||!$('Resolution').value||active;$('Resume').disabled=busy||!(job?.state==='paused'||job?.state==='complete'&&recoverable);$('Stop').disabled=!active;
  $('Resume').textContent=recoverable?'核查后继续':'继续任务';
  for(const id of ['From','To','Model','Supplier','Ratio','Resolution','Concurrency','Time','Read'])$(id).disabled=busy||active;
  $('Retry').disabled=busy||!job||active;
  $('Report').disabled=!job;
  if(!job){$('Phase').textContent='';$('Failed').replaceChildren();$('Summary').textContent='已生成 0　生成失败 0　进行中 0';return;}
  const rows=job.items,ok=rows.filter(i=>i.state==='success').length,failed=rows.filter(i=>['blocked','uncertain'].includes(i.state)).length;
  const counts=HuahuaGenerationReport.summary(job);
  $('Summary').textContent='已生成 '+counts.success+'　生成失败 '+counts.failed+'　进行中 '+counts.pending;
  $('Phase').textContent=(active?'正在处理':'已停止提交')+' · '+job.message;
  const select=$('Failed');const previous=select.value;select.replaceChildren(new Option('全部失败分镜','all'));
  for(const i of rows.filter(i=>i.state==='blocked'||i.serverState==='failed'))select.add(new Option(i.title,String(i.id)));
  if([...select.options].some(o=>o.value===previous))select.value=previous;

 }
 function showTemplate(title){
  $('TemplateHint').textContent=(title?'左侧分镜模板 · '+title:'自动适配当前作品')+'。每次提交前重新读取分镜提示词，无法识别秒数的镜头会跳过。';
 }
 function populateChannels(config){
  const channels=new Map();
  let preferred='';
  $('Supplier').replaceChildren();
  for(const model of models)for(const p of model.prices){
    if(!p.resolutions.length)continue;
    const id=String(p.supplierId);
    channels.set(id,p.name||'渠道商 '+id);
    if(p.defaultFlag)preferred=id;
  }
  for(const [id,name] of channels)$('Supplier').add(new Option(name+(id===preferred?'（默认）':''),id));
  if(config)$('Supplier').value=String(config.supplierId);
  else if(preferred)$('Supplier').value=preferred;
  supplierChanged(config?.modelId);
  if(config)$('Resolution').value=config.resolution;
 }
 function selectedPrice(model){
  return model?.prices.find(p=>String(p.supplierId)===$('Supplier').value);
 }
 function supplierChanged(modelId){
  $('Model').replaceChildren();
  for(const m of models){
   const price=selectedPrice(m);
   if(price?.resolutions.length)$('Model').add(new Option(m.name,String(m.id),false,price.defaultFlag));
  }
  if(modelId!=null)$('Model').value=String(modelId);
  modelChanged();
 }
 function modelChanged(){
  const model=models.find(m=>String(m.id)===$('Model').value);
  $('Resolution').replaceChildren();
  for(const n of selectedPrice(model)?.resolutions||[])$('Resolution').add(new Option(n.toUpperCase(),n));
  render();
 }
 $('Model').onchange=modelChanged;$('Supplier').onchange=()=>supplierChanged();
 async function saveRecord(){
  const saved=await call('checkpoint');if(!saved)return;
  await chrome.storage.local.set({['huahuaGenerationRecord:'+context.origin+context.path]:saved});
  if(!window.chrome?.webview)return;
  const data=await new Promise(resolve=>{const r=new FileReader();r.onload=()=>resolve(r.result.split(',')[1]);r.readAsDataURL(new Blob([JSON.stringify(saved,null,2)],{type:'application/json'}));});
  const id='record-'+Date.now();await new Promise((resolve,reject)=>{const receive=e=>{if(e.data?.id!==id)return;clearTimeout(timer);chrome.webview.removeEventListener('message',receive);e.data.error?reject(Error(e.data.error)):resolve();};const timer=setTimeout(()=>{chrome.webview.removeEventListener('message',receive);reject(Error('本机记录保存超时'));},15000);chrome.webview.addEventListener('message',receive);chrome.webview.postMessage({type:'HUHUA_SCRIPT_EXPORT',generationRecord:true,id,name:'831任务_'+saved.config.creationId+'.json',data});});
 }
 async function saveReport(){
  if(!job)return;
  await saveRecord();
  if(!window.chrome?.webview)throw Error('请在花花工具箱内使用桌面报告导出');
  const id='generation-'+Date.now();const data=await new Promise(resolve=>{const r=new FileReader();r.onload=()=>resolve(r.result.split(',')[1]);r.readAsDataURL(new Blob([HuahuaGenerationReport.html(job)],{type:'text/html;charset=utf-8'}));});
  await new Promise((resolve,reject)=>{const timer=setTimeout(()=>{window.chrome.webview.removeEventListener('message',receive);reject(Error('桌面报告保存超时，请重新导出'));},15000);const receive=e=>{if(e.data?.type!=='HUHUA_SCRIPT_EXPORT_RESULT'||e.data.id!==id)return;clearTimeout(timer);window.chrome.webview.removeEventListener('message',receive);e.data.error?reject(Error(e.data.error)):resolve();};window.chrome.webview.addEventListener('message',receive);window.chrome.webview.postMessage({type:'HUHUA_SCRIPT_EXPORT',generationReport:true,id,name:job.reportName,data});});
  status('报告已保存到桌面：'+job.reportName);
 }
 $('Read').onclick=async()=>{
  busy=true;render();status('正在读取左侧作品…');
  try{const tab=await HuahuaDuration.currentWork();const u=new URL(tab.url);context={tabId:tab.id,origin:u.origin,path:u.pathname};
   await chrome.scripting.executeScript({target:{tabId:tab.id},world:'MAIN',files:['duration-core.js','generation-core.js','generation-engine.js']});
   const data=await call('read');showTemplate(data.template);models=data.models;chapters=data.chapters;job=data.job;
   if(!job){const key='huahuaGenerationRecord:'+context.origin+context.path;const cached=(await chrome.storage.local.get(key))[key];if(cached)job=await call('restore',{job:cached});}
   $('Chapters').replaceChildren();const suggestions=new Set();for(const c of chapters){suggestions.add(c.name);if(/^\d+-/.test(c.name))suggestions.add(c.name.split('-')[0]);}for(const name of suggestions){const option=document.createElement('option');option.value=name;$('Chapters').append(option);}
   $('From').value=chapters[0]?.name||'';$('To').value=chapters[chapters.length-1]?.name||'';
   populateChannels(job?.config);
   if(job){
    if(job.chapters?.length){$('From').value=job.chapters[0].name;$('To').value=job.chapters[job.chapters.length-1].name;}
    $('Ratio').value=job.config.ratio;$('Concurrency').value=job.config.concurrency;
   }
   status(!$('Resolution').value?'当前渠道或模型不可用，请重新选择或在 831 配置视频渠道。':'已读取作品 '+u.pathname.split('/')[2]+'，请选择章节区间与启动时间。');
  }catch(e){context=null;models=[];chapters=[];job=null;populateChannels();showTemplate();status(e.message);}finally{busy=false;render();}
 };
 async function start(scheduled){
  busy=true;render();
  try{
   if(!$('Supplier').value||!$('Resolution').value)throw Error('请先选择可用的渠道商和分辨率');
   const current=await HuahuaDuration.currentWork();
   if(current.id!==context.tabId)throw Error('作品已切换，请重新读取');
   const range=HuahuaGeneration.resolveRange(chapters,$('From').value,$('To').value),model=models.find(m=>String(m.id)===$('Model').value);job=await call('start',{from:range.from,to:range.to,startAt:scheduled?new Date(HuahuaGeneration.nextTime($('Time').value)).toISOString():null,config:{modelId:Number($('Model').value),modelName:model?.name,supplierId:Number($('Supplier').value),resolution:$('Resolution').value,ratio:$('Ratio').value,concurrency:Number($('Concurrency').value)}});showTemplate(job.config.templateName);lastSaved='';status((scheduled?'定时已开启':'已开始')+'：'+range.first+' 至 '+range.last+'，共'+range.count+'个片段。请保持花花和此作品页面运行。');await saveReport();}
  catch(e){status(e.message);}finally{busy=false;render();}
 }
 $('Retry').onclick=async()=>{busy=true;render();status('正在核对并续点失败分镜…');try{job=await call('retryFailed',{continuous:$('RetryMode').value==='continuous',shotId:$('Failed').value});await saveReport();}catch(e){status(e.message);}finally{busy=false;render();}};
 $('Start').onclick=()=>start(false);$('Schedule').onclick=()=>start(true);
 for(const [id,operation]of [['Stop','stop'],['Resume','resume']])$(id).onclick=async()=>{busy=true;render();status(operation==='resume'?'正在重新核查831结果，核查完成后继续…':'正在停止…');try{job=await call(operation);await saveReport();}catch(e){status(e.message);}finally{busy=false;render();}};
 $('Report').textContent='刷新831结果并导出报告';
 $('Report').onclick=async()=>{try{status('正在查询831最新结果，不提交生成任务…');job=await call(['running','scheduled','checking'].includes(job?.state)?'status':'refresh');render();await saveReport();}catch(e){status(e.message);}};
 setInterval(async()=>{if(!context||busy||polling)return;polling=true;try{
  const tab=await chrome.tabs.get(context.tabId),url=new URL(tab.url);
  if(url.origin!==context.origin||url.pathname!==context.path){
   context=null;job=null;models=[];chapters=[];populateChannels();showTemplate();render();
   status('作品已切换，请重新读取当前作品。');return;
  }
  job=await call('status');render();if(job){const signature=JSON.stringify(job);if(signature!==lastSaved){await saveReport();lastSaved=signature;}}}catch(e){status(e.message);}finally{polling=false;}},5000);
 const d=new Date(Date.now()+3600000);d.setMinutes(0,0,0);$('Time').value=new Date(+d-d.getTimezoneOffset()*60000).toISOString().slice(0,16);
 render();
})();
