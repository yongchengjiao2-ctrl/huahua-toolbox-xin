(()=>{
  'use strict';
  const $=id=>document.getElementById(id),core=globalThis.HuahuaDuration;
  let busy=false,rows=[],context=null;
  const fmt=n=>Number(n.toFixed(3)).toLocaleString('zh-CN',{maximumFractionDigits:3});
  const status=t=>$('durationStatus').textContent=t;
  async function call(operation,extra={}){
    const tab=await chrome.tabs.get(context.tabId);
    if(new URL(tab.url).origin!==context.origin||new URL(tab.url).pathname.replace(/\/$/,'')!==context.path)throw Error('左侧作品页面已切换，请重新分析。');
    const r=await chrome.scripting.executeScript({target:{tabId:context.tabId},world:'MAIN',func:core.pageAction,args:[{operation,creationId:context.id,...extra}]});
    if(!r?.[0]||r[0].result==null)throw Error('831没有返回数据，请重试');return r[0].result;
  }
  function list(v){if(Array.isArray(v))return v;if(Array.isArray(v?.list))return v.list;throw Error('831列表格式变化，请核对页面');}
  function render(){
    const s=core.summarize(rows);$('durationResults').hidden=false;
    $('durationTotal').textContent=(s.complete?'总时长':'已识别时长')+'：'+fmt(s.total)+' 秒（'+fmt(s.total/60)+' 分钟）\n'+rows.length+' 个片段 · '+s.shotCount+' 个分镜'+(s.known!==s.shotCount?' · '+s.known+' 个已识别时长':'');
    const notes=[];
    if(s.empty.length)notes.push(s.empty.join('、')+'：无分镜，后续章节已继续统计。');
    const failed=s.chapters.filter(c=>c.error||c.missing);if(failed.length)notes.push('待核对：'+failed.map(c=>c.title+'（'+(c.error||c.missing+'条时长未识别')+'）').join('、')+'。以下结果按已识别时长计算。');
    $('durationWarnings').hidden=!notes.length;$('durationWarnings').textContent=notes.join('\n');
    const out=$('durationTargets');out.replaceChildren();
    for(const t of s.targets){const p=document.createElement('p');
      const start=rows[0]?.title||'首章';
      p.textContent=t.minutes+'分钟：'+(t.reliable===false?'前序章节时长待核对，暂无法确定准确节点':t.status==='short'?'从 '+start+' 到 '+t.last+'，仍差 '+fmt(t.shortfall)+' 秒':t.status==='exact'?'从 '+start+' 到 '+t.last+'，恰好达到':(t.last?'完整片段从 '+start+' 到 '+t.last:'首个片段尚未完整结束')+'；在 '+t.chapter+' 内第 '+fmt(t.offset)+' 秒达到');out.append(p);
    }
    const groups=$('durationGroups');groups.replaceChildren();
    try{
      const people=Number($('durationPeople').value);
      const plan=core.allocate(s.chapters,people,$('durationMode').value);
      $('durationAverage').textContent=people+' 人 · 人均约 '+fmt(s.total/60/people)+' 分钟 · 同集不拆分'+(people>plan.length?' · '+(people-plan.length)+' 人未分配':'');
      plan.forEach((g,i)=>{
        const p=document.createElement('p');
        p.textContent='第 '+(i+1)+' 人 · '+g.start+(g.end===g.start?'':' 至 '+g.end)+' · '+g.count+' 集 · '+fmt(g.seconds/60)+' 分钟'+(g.uncertain?'（待核对）':'');
        groups.append(p);
      });
    }catch(e){$('durationAverage').textContent=e.message;}
  }
  $('durationDivide').onclick=render;
  $('durationMode').onchange=render;
  $('durationPeople').oninput=render;
  function resetResults(){
    $('durationResults').hidden=true;rows=[];
  }
  document.querySelector('.tabs').addEventListener('click',event=>{
    const button=event.target.closest('button');if(!button)return;
    const active=button.id==='tabDuration';$('sectionDuration').style.display=active?'block':'none';document.body.classList.toggle('duration-view',active);
    if(active){
      for(const id of ['sectionEpisode','sectionScript','sectionAssetUpload','sectionAssetProcess'])$(id).style.display='none';
      document.querySelector('.path-card').style.display='none';
    }
    for(const tab of document.querySelectorAll('.tabs>button'))tab.classList.toggle('duration-active',active&&tab===button);
  });
  $('durationStart').onclick=async()=>{
    if(busy)return;
    busy=true;resetResults();$('durationStart').disabled=true;status('正在读取当前作品…');
    try{
      const tab=await core.currentWork(),actual=new URL(tab.url);
      context={tabId:tab.id,id:actual.pathname.split('/')[2],origin:actual.origin,path:actual.pathname.replace(/\/$/,'')};
      const chapters=list(await call('chapters'));
      if(!chapters.length)throw Error('该作品没有章节');
      const seen=new Set();for(const c of chapters){if(c.id==null||seen.has(String(c.id))||(c.creationId!=null&&String(c.creationId)!==context.id))throw Error('章节编号或作品归属异常');seen.add(String(c.id));}
      rows=await core.collectRows(chapters,call,6);
      const current=await core.currentWork();
      if(current.id!==tab.id||new URL(current.url).pathname!==actual.pathname)throw Error('作品已切换，请重新分析。');
      render();status('作品 '+context.id+' 分析完成。');
    }catch(e){status(e.message);}finally{busy=false;$('durationStart').disabled=false;$('durationStart').textContent='重新分析';}
  };
})();
