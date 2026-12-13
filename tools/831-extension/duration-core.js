(function(root){
  'use strict';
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
    const empty=chapters.filter(c=>!c.shots.length&&!c.error).map(c=>c.title);
    return {chapters,total,known,complete,targets,empty,shotCount:chapters.reduce((n,c)=>n+c.shots.length,0)};
  }
  // Keep consecutive parts (4, 4-1, 4-2) with one operator.
  function allocate(chapters,people,mode){
    if(!Number.isSafeInteger(people)||people<1)throw Error('人数需为正整数');
    const episodes=[];
    for(const c of chapters){
      const key=String(c.title).trim().match(/^(?:第\s*)?(\d+)(?=\s*(?:[章集\-－–]|$))/)?.[1];
      let ep=episodes.at(-1);
      if(!key||!ep||ep.key!==key){
        ep={key,start:c.title,end:c.title,seconds:0,uncertain:false};
        episodes.push(ep);
      }
      ep.end=c.title;ep.seconds+=c.seconds;
      ep.uncertain ||= !!(c.error||c.missing||!c.shots.length);
    }
    const groups=[];
    let left=episodes.reduce((n,e)=>n+e.seconds,0),i=0;
    for(let slots=Math.min(people,episodes.length);slots>0;slots--){
      const first=i,goal=left/slots,count=Math.ceil((episodes.length-i)/slots);
      let seconds=0,uncertain=false;
      while(i<=episodes.length-slots){
        const next=episodes[i];
        if(i>first&&slots>1&&(mode==='episodes'||!left
          ? i-first>=count
          : Math.abs(seconds-goal)<Math.abs(seconds+next.seconds-goal)))break;
        seconds+=next.seconds;uncertain ||= next.uncertain;i++;
      }
      groups.push({start:episodes[first].start,end:episodes[i-1].end,count:i-first,seconds,uncertain});
      left-=seconds;
    }
    return groups;
  }
  function promptOf(d){
      if(typeof d.content==='string'&&d.content.trim())return d.content;
      let a=d.analysisJson;try{if(typeof a==='string')a=JSON.parse(a);}catch{}
      return Array.isArray(a)&&a.length===1?String(a[0].video_prompt||''):'';
  }
  function parseShot(shot){return parsePrompt(promptOf(shot));}
  async function collectRows(chapters,read,concurrency=6){
    const list=v=>{if(Array.isArray(v))return v;if(Array.isArray(v?.list))return v.list;throw Error('831列表格式变化，请重试');};
    const rows=new Array(chapters.length);let next=0;
    await Promise.all(Array.from({length:Math.min(concurrency,chapters.length)},async()=>{
      while(next<chapters.length){
        const i=next++,c=chapters[i],row={title:c.name||String(c.id),shots:[]};rows[i]=row;
        try{
          const shots=list(await read('shots',{chapterId:c.id})),seen=new Set();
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
  async function currentWork(){
    const id=Number(new URLSearchParams(location.search).get('sourceTab'));
    const tabs=(await chrome.tabs.query({})).filter(t=>{
      try{const u=new URL(t.url);return u.protocol==='https:'&&/(^|\.)831xz\.com$/.test(u.hostname);}catch{return false;}
    });
    const active=tabs.filter(t=>t.active);
    const tab=id?tabs.find(t=>t.id===id):active.length===1?active[0]:tabs.length===1?tabs[0]:null;
    if(!tab||!/^\/video-generation\/\d+\/clip-manage\/?$/.test(new URL(tab.url).pathname))
      throw Error('请在左侧打开目标作品的片段管理页，确保只有一个活动的 831 作品。');
    return tab;
  }
  const api={currentWork,allocate,parsePrompt,promptOf,parseShot,summarize,collectRows,pageAction};root.HuahuaDuration=api;if(typeof module!=='undefined')module.exports=api;
})(globalThis);
