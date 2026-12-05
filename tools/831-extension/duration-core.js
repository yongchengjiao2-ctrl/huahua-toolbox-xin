(function(root){
  'use strict';
  const templateId='831-general-7.2';
  const templates=[{id:templateId,name:'通用831专用分镜7.2版',supported:true},
    {id:'sep-19.937',name:'9月2号最新分镜19.937版'},
    {id:'3d-ss7.9',name:'10月31号3D古代SS7.9版'},
    {id:'3d-fantasy-ss7.9',name:'10月31号3D玄幻分镜SS7.9版'},
    {id:'3d-city-ss8.0',name:'10月31号3D都市分镜SS8.0版'},
    {id:'831-no-music-7.2',name:'通用831没有音乐7.2版'},
    {id:'other',name:'其他 / 新分镜模板'}];
  function templateMessage(id){return id===templateId?'仅适用于通用831专用分镜7.2版，按提示词最终末秒识别时长；缺少明确秒数仍需人工核对。其他模板暂不支持，新增模板后由管理员增加对应时长规则。':id?'该分镜模板暂不支持时长识别，不能统计或定时批量生成。请联系管理员增加对应的时长规则。':'请先选择实际使用的分镜模板。仅通用831专用分镜7.2版已适配；其他模板请联系管理员。';}
  function requireTemplate(id){if(id!==templateId)throw Error(templateMessage(id));return id;}
  function mountTemplate(select,hint,onchange){
    select.add(new Option('请选择分镜模板',''));
    for(const t of templates)select.add(new Option(t.name+(t.supported?'（已适配）':'（暂不支持）'),t.id));
    const update=()=>{hint.textContent=templateMessage(select.value);if(onchange)onchange();};select.onchange=update;update();
  }
  // Each prompt describes one generated clip; timeline subshots are not added twice.
  function parsePrompt(value){
    const text=String(value||'').normalize('NFKC').replace(/[‐‑‒―﹘﹣−]/g,'-').replace(/<[^>]*>/g,' ').replace(/[０-９．]/g,c=>c==='．'?'.':String(c.charCodeAt(0)-65296));
    const number='(\\d+(?:\\.\\d+)?)', unit='(?:秒|s(?:ec(?:ond)?s?)?)';
    const range=new RegExp(number+'\\s*(?:'+unit+')?\\s*[-–—~～至到]\\s*'+number+'\\s*'+unit,'gi');
    const headings=new RegExp('^\\s*(?:[-*]\\s*)?[【\\[（(]?\\s*'+number+'\\s*(?:'+unit+')?\\s*[-–—~～至到]\\s*'+number+'\\s*'+unit,'gim');
    const timeline=[...text.matchAll(headings)];
    const matches=timeline.length?timeline:[...text.matchAll(range)];
    if(matches.length){
      const spans=matches.map(m=>[Number(m[1]),Number(m[2])]);
      // The requested metric is the prompt's final timestamp. An earlier typo
      // (for example 19–11.5 followed by 11.5–13) must not discard the final 13s.
      const end=spans[spans.length-1][1];
      if(end>0)return {seconds:end,reason:'提示词时间轴最终值'};
    }
    const total=new RegExp('(?:总时长|总长|时长|duration)\\s*[:：=]?\\s*'+number+'\\s*'+unit,'gi');
    const totals=[...text.matchAll(total)].map(m=>Number(m[1]));
    if(totals.length&&new Set(totals).size===1&&totals[0]>0)return {seconds:totals[0],reason:'提示词标注时长'};
    if(new RegExp('^\\s*'+number+'\\s*'+unit+'\\s*$','i').test(text))return {seconds:Number(text.match(/\d+(?:\.\d+)?/)[0]),reason:'提示词标注时长'};
    return {seconds:null,reason:text.trim()?'未识别到明确的最终秒数':'缺少视频提示词'};
  }
  function summarize(rows){
    let total=0,known=0,complete=true;
    const chapters=rows.map(row=>{
      const missing=row.shots.filter(s=>s.seconds==null).length;
      const seconds=row.shots.reduce((n,s)=>n+(s.seconds||0),0);total+=seconds;known+=row.shots.length-missing;
      if(missing||row.error||!row.shots.length)complete=false;
      return {...row,seconds,missing,cumulative:total,prefixComplete:complete};
    });
    const targets=[120,150,180].map(minutes=>{
      const limit=minutes*60;let sum=0,last=null;
      for(const chapter of chapters){
        if(sum+chapter.seconds>limit)return {minutes,status:'reached',reliable:chapter.prefixComplete,last,chapter:chapter.title,offset:limit-sum,seconds:sum};
        sum+=chapter.seconds;if(chapter.seconds>0)last=chapter.title;
        if(Math.abs(sum-limit)<1e-7)return {minutes,status:'exact',reliable:chapter.prefixComplete,last,seconds:sum};
      }
      return {minutes,status:'short',reliable:complete,last,seconds:sum,shortfall:limit-sum};
    });
    const groups=[];let group=null;
    for(const chapter of chapters){
      // Choose the closer full-chapter boundary. Each chapter belongs to one group.
      if(!chapter.shots.length)continue;
      if(chapter.seconds>0&&group&&group.seconds>0&&Math.abs(group.seconds-1800)<=Math.abs(group.seconds+chapter.seconds-1800)){
        groups.push(group);group=null;
      }
      if(!group)group={start:chapter.title,end:chapter.title,seconds:0,count:0,uncertain:false};
      group.end=chapter.title;group.seconds+=chapter.seconds;group.count++;group.uncertain=group.uncertain||!!chapter.missing||!!chapter.error;
    }
    if(group&&group.seconds>0)groups.push(group);
    const empty=chapters.filter(c=>!c.shots.length&&!c.error).map(c=>c.title);
    return {chapters,total,known,complete,targets,groups,empty,shotCount:chapters.reduce((n,c)=>n+c.shots.length,0)};
  }
  function promptOf(d){
      if(typeof d.content==='string'&&d.content.trim())return d.content;
      let a=d.analysisJson;try{if(typeof a==='string')a=JSON.parse(a);}catch{}
      return Array.isArray(a)&&a.length===1?String(a[0].video_prompt||''):'';
  }
  function parseShot(shot){return parsePrompt(promptOf(shot));}
  function recoverRecordDuration(shot,records,chapterId){
    let a=shot.analysisJson;try{if(typeof a==='string')a=JSON.parse(a);}catch{return null;}
    if(!Array.isArray(a)||a.length!==1)return null;
    const seq=String(a[0]._seqId||'');if(!/^\d+$/.test(seq))return null;
    const normalize=s=>String(s||'').replace(/[^\p{L}\p{N}]/gu,'');
    const fingerprint=normalize(promptOf(shot)).slice(-600);if(fingerprint.length<120)return null;
    const candidates=[];
    for(const record of records){
      if(record.acceptedFlag!==true||String(record.chapterId)!==String(chapterId))continue;
      const text=String(record.content||''),headers=[...text.matchAll(/【seq_(\d+)】[^\r\n]*/gi)];
      const matching=headers.filter(h=>Number(h[1])===Number(seq));if(matching.length!==1)continue;
      const h=matching[0],index=headers.indexOf(h),block=text.slice(h.index,index+1<headers.length?headers[index+1].index:text.length);
      if(!normalize(block).includes(fingerprint))continue;
      const time=h[0].match(/独立时间轴\s*[:：]\s*0(?:\.0+)?\s*[-—–~～至到]\s*(\d+(?:\.\d+)?)\s*秒/);
      if(time&&Number(time[1])>0)candidates.push(Number(time[1]));
      else{const declared=parsePrompt(h[0]);if(declared.seconds>0)candidates.push(declared.seconds);}
    }
    return candidates.length&&new Set(candidates).size===1?{seconds:candidates[0],reason:'已采纳原始分镜独立时间轴（章节、序号与正文核对一致）'}:null;
  }
  async function collectRows(chapters,read,concurrency=6,selectedTemplate){
    requireTemplate(selectedTemplate);
    const list=v=>{if(Array.isArray(v))return v;if(Array.isArray(v?.list))return v.list;throw Error('831列表格式变化，请重试');};
    const rows=new Array(chapters.length);let next=0;
    await Promise.all(Array.from({length:Math.min(concurrency,chapters.length)},async()=>{
      while(next<chapters.length){
        const i=next++,c=chapters[i],row={title:c.name||String(c.id),shots:[]};rows[i]=row;
        try{
          const shots=list(await read('shots',{chapterId:c.id})),seen=new Set();let history;
          for(let j=0;j<shots.length;j++){
            let d=shots[j];
            if(d.id==null||seen.has(String(d.id))||(d.chapterId!=null&&String(d.chapterId)!==String(c.id)))throw Error('分镜编号或归属异常');
            seen.add(String(d.id));
            // queryByChapterId returns the editor's current content; no per-shot round trip is needed.
            try{
              if(typeof d.content!=='string')d=await read('detail',{shotId:d.id});
              if(String(d.id)!==String(shots[j].id)||(d.chapterId!=null&&String(d.chapterId)!==String(c.id)))throw Error('分镜归属异常');
              let parsed=parseShot(d);
              if(parsed.seconds==null){
                try{
                  d=await read('detail',{shotId:d.id});
                  if(String(d.id)!==String(shots[j].id)||String(d.chapterId)!==String(c.id))throw Error('分镜归属异常');
                  parsed=parseShot(d);
                  if(parsed.seconds==null){
                    if(!history)history=list(await read('history',{chapterId:c.id}));
                    parsed=recoverRecordDuration(d,history,c.id)||parsed;
                  }
                }catch(e){/* Unresolved source data remains visible; never invent seconds. */}
              }
              row.shots.push({title:'镜头'+(j+1),...parsed});
            }catch(e){row.shots.push({title:'镜头'+(j+1),seconds:null,reason:e.message});}
          }
        }catch(e){row.error=e.message;}
      }
    }));return rows;
  }
  async function pageAction({operation,creationId,chapterId,shotId}){
    const match=location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/);
    if(location.protocol!=='https:'||!/(^|\.)831xz\.com$/.test(location.hostname)||match?.[1]!==String(creationId))throw Error('请在同一作品的831片段管理页面读取。');
    let token=localStorage.getItem('token')||'';try{if(token.startsWith('"'))token=JSON.parse(token);}catch{}
    if(!token)throw Error('请先在左侧登录831，再分析时长。');
    const paths={chapters:'/chapter/getAll?creationId='+creationId+'&sortType=asc',shots:'/chapterSence/queryByChapterId?chapterId='+encodeURIComponent(chapterId),detail:'/chapterSence/queryById?id='+encodeURIComponent(shotId),history:'/ai/chapter/shotRecordList?chapterId='+encodeURIComponent(chapterId)};
    if(!paths[operation])throw Error('未知读取操作');
    for(let attempt=0;attempt<3;attempt++){
      const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),20000);
      try{
      const r=await fetch('/api'+paths[operation],{credentials:'include',cache:'no-store',signal:controller.signal,headers:{Authorization:'Bearer '+token}});
      const v=await r.json();if(!r.ok||Number(v.code)!==0){const e=Error(v.msg||'读取失败，请检查登录状态');e.noRetry=r.status===401||r.status===403||Number(v.code)===30007;throw e;}
      if(location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/)?.[1]!==String(creationId))throw Error('作品已切换，请重新分析。');
      if(operation==='history'){
        const rows=Array.isArray(v.data)?v.data:v.data?.list;if(!Array.isArray(rows))throw Error('原始分镜记录格式变化');
        return rows.map(r=>({chapterId:r.chapterId,acceptedFlag:r.acceptedFlag,content:r.content}));
      }
      return v.data;
      }catch(e){if(e.noRetry||attempt===2)throw e;await new Promise(resolve=>setTimeout(resolve,300*(attempt+1)));}
      finally{clearTimeout(timer);}
    }
  }
  const api={templateId,templates,templateMessage,requireTemplate,mountTemplate,parsePrompt,promptOf,parseShot,summarize,recoverRecordDuration,collectRows,pageAction};root.HuahuaDuration=api;if(typeof module!=='undefined')module.exports=api;
})(globalThis);
