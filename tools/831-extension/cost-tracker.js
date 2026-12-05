(() => {
  "use strict";
  const path=location.pathname, projectId=path.match(/\/(?:video-generation|video-storyboarding)\/(\d+)/)?.[1];
  if(!projectId || !/\/clip-manage\/?$/.test(path))return;
  const previous=document.getElementById('huahua-831-cost-tracker');
  if(previous?.dataset.version==='5.4.5'&&previous.dataset.path===path)return;
  previous?.remove();document.querySelectorAll('.huahua-cost-badge').forEach(n=>n.remove());
  const model=globalThis.HuahuaCostSnapshot;
  if(!model)return;
  const state={snapshot:null,open:false,pinned:'',canScan:false,busy:false,loading:false,status:'正在读取共享账本…',pending:new Map(),lastSignature:''};
  const host=document.createElement('div');host.id='huahua-831-cost-tracker';host.dataset.version='5.4.5';host.dataset.path=path;
  host.style.cssText="position:fixed;right:58px;top:118px;z-index:2147483646;font-family:'Microsoft YaHei UI',sans-serif";
  const shadow=host.attachShadow({mode:'open'});
  shadow.innerHTML=`<style>
  *{box-sizing:border-box}button,input{font:inherit}button{cursor:pointer;border:1px solid #b7d9c7;background:#fff;color:#126143;border-radius:7px;padding:7px 10px}button:disabled{opacity:.5;cursor:wait}
  #chip{border-radius:20px;background:#e9f8ef;font-weight:bold}#panel{display:none;width:380px;max-width:calc(100vw - 80px);max-height:calc(100vh - 190px);overflow:auto;background:white;border:1px solid #b7d9c7;border-radius:12px;box-shadow:0 12px 32px #17382b33;margin-top:8px;color:#17382b;font-size:12px}#panel.open{display:block}
  header{position:sticky;top:0;background:#eff9f4;padding:12px;display:flex;justify-content:space-between;z-index:2}main{padding:12px}.summary{display:grid;grid-template-columns:repeat(3,1fr);gap:6px}.summary div{background:#f4f8f6;padding:8px;border-radius:7px}.summary b{display:block;margin-top:5px;color:#06894f;font-size:15px}#status{line-height:1.6;color:#63776d;margin:10px 0;overflow-wrap:anywhere}.buttons{display:flex;gap:6px;flex-wrap:wrap;margin:12px 0}h3{font-size:13px;margin:16px 0 8px}table{border-collapse:collapse;width:100%;table-layout:fixed}td,th{padding:7px 4px;border-bottom:1px solid #e3eee7;text-align:left;overflow-wrap:anywhere}th{background:#f3f8f5}details{margin:5px 0;color:#53685c}#projectRows button{padding:2px 5px}input{width:100%;padding:7px;border:1px solid #b7d9c7;border-radius:7px}.empty{padding:12px;color:#75857c}
  </style><button id="chip">费用：读取中…</button><section id="panel"><header><div><b id="heading">章节费用明细</b><div id="media"></div></div><button id="close" aria-label="关闭费用明细">×</button></header><main>
  <div class="summary"><div>查看章节<b id="chapterCost">—</b></div><div>本集合计<b id="episodeCost">—</b></div><div>项目合计<b id="projectCost">—</b></div></div>
  <div id="status"></div><div class="buttons"><button id="follow">查看页面选中章节</button><button id="refresh">刷新共享金额</button><button id="scan" hidden>后台重新核算本项目</button><button id="exportChapter">导出本章明细</button><button id="exportProject">导出整剧明细</button></div>
  <h3>本章原视频明细 · 0.28 元/秒</h3><div id="details"></div><h3>按章节查看金额</h3><input id="filter" placeholder="输入章节筛选，例如 3-3"><div id="projectRows"></div></main></section>`;
  document.documentElement.appendChild(host);
  const $=id=>shadow.getElementById(id),esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const money=cents=>'¥'+(cents/100).toFixed(2);
  function request(type,payload={},timeout=15000){
    const requestId=crypto.randomUUID();
    return new Promise((resolve,reject)=>{
      const timer=setTimeout(()=>{state.pending.delete(requestId);reject(new Error('共享账本响应超时，保留上次成功快照'));},timeout);
      state.pending.set(requestId,{resolve,reject,timer});
      const message={type,projectId,requestId,...payload};
      if(globalThis.chrome?.webview?.postMessage)chrome.webview.postMessage(message);
      else window.postMessage({...message,__huahuaCostSharedRequest:true},location.origin);
    });
  }
  function receive(m){if(m?.type!=='HUHUA_COST_SHARED_RESPONSE')return;const pending=state.pending.get(m.requestId);if(!pending)return;clearTimeout(pending.timer);state.pending.delete(m.requestId);m.ok?pending.resolve(m.data):pending.reject(new Error(m.error||'共享读取失败'));}
  globalThis.chrome?.webview?.addEventListener?.('message',e=>receive(e.data));
  window.addEventListener('message',e=>{if(e.source===window&&e.origin===location.origin&&e.data?.__huahuaCostSharedResponse)receive(e.data);});
  const validName=t=>/^(?:第)?\d{1,4}(?:-\d{1,4}){0,2}(?:[章节集])?$/.test(t)&&!/^\d{4}-\d{2}-\d{2}$/.test(t);
  function cardNodes(){
    const result=new Map();
    for(const label of document.querySelectorAll('div,span,h3')){
      if(label.children.length||!validName(label.textContent.trim())||label.closest('#huahua-831-cost-tracker'))continue;
      const rect=label.getBoundingClientRect();if(rect.left<Math.max(360,innerWidth*.27)||rect.top<80)continue;
      let card=label.parentElement;
      for(let i=0;card&&i<5;i++,card=card.parentElement){
        const r=card.getBoundingClientRect();
        if(r.width>=180&&r.width<=560&&r.height>=110&&r.height<=280&&/分镜|分析/.test(card.innerText||'')){
          const name=label.textContent.trim();result.set(card,name);break;
        }
      }
    }
    return result;
  }
  function selected(){
    // Read the explicit left-side chapter heading, not arbitrary active controls.
    for(const node of document.querySelectorAll('div,span,label')){
      if(node.children.length||node.textContent.trim()!=='章节名称')continue;
      for(let parent=node.parentElement,i=0;parent&&i<3;i++,parent=parent.parentElement){
        const texts=[...parent.querySelectorAll('div,span,h3')].filter(n=>!n.children.length).map(n=>n.textContent.trim());
        const name=texts.find(validName);if(name)return name;
      }
    }
    return [...cardNodes().values()][0]||'';
  }
  function current(){return state.pinned||selected();}
  function openChapter(name){state.pinned=name;state.open=true;state.lastSignature='';render();}
  function render(){
    if(!host.isConnected){clearInterval(poll);observer.disconnect();return;}
    if(location.pathname!==path){host.remove();document.querySelectorAll('.huahua-cost-badge').forEach(b=>b.remove());clearInterval(poll);observer.disconnect();return;}
    const name=current(),snapshot=state.snapshot,c=snapshot?model.chapter(snapshot,name):null;
    $('panel').classList.toggle('open',state.open);$('chip').textContent=snapshot?`费用：${name||'请选择章节'} ${money(c.cents)}`:'费用：等待共享账本';
    $('heading').textContent=`项目 ${projectId} · 章节 ${name||'未选择'}`;
    $('media').textContent=c?`${c.rows.length} 个视频 · ${c.seconds} 秒`:'';
    $('chapterCost').textContent=c?money(c.cents):'—';
    const top=name.split('-')[0];
    $('episodeCost').textContent=snapshot?money([...snapshot.chapters.values()].filter(v=>v.name.split('-')[0]===top).reduce((n,v)=>n+v.cents,0)):'—';
    $('projectCost').textContent=snapshot?money(snapshot.cents):'—';
    $('status').textContent=state.status;
    $('scan').hidden=!state.canScan;$('scan').disabled=state.busy;
    const signature=JSON.stringify([name,snapshot?.updatedAt,snapshot?.cents,$('filter').value]);
    if(signature!==state.lastSignature){
      state.lastSignature=signature;
      $('details').innerHTML=c?.rows.length?`<table><thead><tr><th>分镜 / 视频</th><th>秒数 / 金额</th><th>完成时间</th></tr></thead><tbody>${c.rows.map((r,i)=>`<tr><td>#${esc(r.sceneOrder||'?')} / ${esc(r.sceneVideoIndex||i+1)}<details><summary>描述</summary>${esc(r.description||'暂无描述')}</details></td><td>${esc(r.duration)} 秒<br>${money(Math.round(r.amount*100))}${r.durationEstimated?'（时长参考设置）':''}</td><td>${esc(r.generatedAt||'日期未知')}</td></tr>`).join('')}</tbody></table>`:'<div class="empty">本快照暂无该章视频记录</div>';
      const filter=$('filter').value.trim();
      $('projectRows').innerHTML=snapshot?`<table><tr><th>章节</th><th>视频 / 秒数</th><th>费用</th></tr>${[...snapshot.chapters.values()].filter(v=>!filter||v.name.includes(filter)).sort((a,b)=>a.name.localeCompare(b.name,'zh-CN',{numeric:true})).map(v=>`<tr><td>${esc(v.name)}</td><td>${v.rows.length} / ${v.seconds}</td><td><button data-chapter="${esc(v.name)}">${money(v.cents)}</button></td></tr>`).join('')}</table>`:'';
    }
    const cards=cardNodes();
    for(const [card,chapterName] of cards){
      let badge=card.querySelector(':scope > .huahua-cost-badge');
      if(!badge){badge=document.createElement('button');badge.type='button';badge.className='huahua-cost-badge';badge.style.cssText="position:absolute;right:12px;top:58px;z-index:20;pointer-events:auto;padding:3px 8px;border:1px solid #9cdec0;border-radius:999px;background:#e8f8ef;color:#079257;font:700 12px/1.5 'Microsoft YaHei UI',sans-serif;cursor:pointer";if(getComputedStyle(card).position==='static')card.style.position='relative';card.appendChild(badge);}
      badge.dataset.chapter=chapterName;const text=snapshot?`费用 ${money(model.chapter(snapshot,chapterName).cents)}`:'费用 读取中…';if(badge.textContent!==text)badge.textContent=text;
      badge.setAttribute('aria-label',`查看章节 ${chapterName} 费用明细`);
    }
    document.querySelectorAll('.huahua-cost-badge').forEach(b=>{if(!cards.has(b.parentElement))b.remove();});
  }
  // Capture before the site's chapter navigation handler. Resolve name from the
  // clicked badge every time, including cards reused by virtual scrolling.
  document.addEventListener('click',e=>{if(!host.isConnected||location.pathname!==path)return;const badge=e.target.closest?.('.huahua-cost-badge');if(!badge)return;e.preventDefault();e.stopImmediatePropagation();openChapter(badge.dataset.chapter);},true);
  $('projectRows').addEventListener('click',e=>{const button=e.target.closest('button[data-chapter]');if(button)openChapter(button.dataset.chapter);});
  $('chip').onclick=()=>{state.open=!state.open;render();};$('close').onclick=()=>{state.open=false;state.pinned='';render();};$('follow').onclick=()=>{state.pinned='';state.lastSignature='';render();};$('filter').oninput=()=>render();
  async function refresh(){if(!host.isConnected||state.loading||state.busy)return;state.loading=true;try{
    const doc=await request('HUHUA_COST_SHARED_LOAD');const next=model.build(doc,projectId);
    if(state.snapshot?.updatedAt&&next.updatedAt&&next.updatedAt<state.snapshot.updatedAt)return;
    state.snapshot=next;state.status=`共享快照：${next.updatedAt?new Date(next.updatedAt).toLocaleString('zh-CN'):'尚未核算'}。卡片、章节和项目合计使用同一份数据。${next.version==='legacy'?'旧记录，请由组长重新核算。':''}`;
  }catch(e){state.status=e.message;}finally{state.loading=false;render();}}
  $('refresh').onclick=refresh;
  $('scan').onclick=async()=>{if(state.busy)return;state.busy=true;state.status='后台核算中，可继续查看现有快照…';render();try{const doc=await request('HUHUA_COST_SHARED_RESCAN',{},600000);state.snapshot=model.build(doc,projectId);state.status='核算完成，共享账本已更新。';state.lastSignature='';}catch(e){state.status=e.message;}finally{state.busy=false;render();}};
  function exportReport(onlyChapter){if(!state.snapshot){state.status='请先等待读取共享账本';render();return;}const name=current();const chapters=[...state.snapshot.chapters.values()].filter(c=>!onlyChapter||c.name===name);const html=`<!doctype html><meta charset="utf-8"><title>项目${esc(projectId)}费用明细</title><style>body{font:15px sans-serif;margin:32px}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ddd;padding:8px;text-align:left}h2{color:#087a4b}</style><h1>项目 ${esc(projectId)}${onlyChapter?' · '+esc(name):''}</h1><p>单价 0.28 元/秒 · 共享快照 ${esc(state.snapshot.updatedAt)}</p>${chapters.map(c=>`<h2>${esc(c.name)} · ${c.rows.length}个视频 · ${c.seconds}秒 · ${money(c.cents)}</h2><table><tr><th>分镜</th><th>视频ID</th><th>秒数</th><th>金额</th><th>完成时间</th><th>描述</th></tr>${c.rows.map(r=>`<tr><td>${esc(r.sceneOrder)}</td><td>${esc(r.videoId||r.id)}</td><td>${esc(r.duration)}</td><td>${money(Math.round(r.amount*100))}</td><td>${esc(r.generatedAt||'未知')}</td><td>${esc(r.description||'')}</td></tr>`).join('')}</table>`).join('')}`;const url=URL.createObjectURL(new Blob([html],{type:'text/html;charset=utf-8'}));const a=document.createElement('a');a.href=url;a.download=`831项目${projectId}_${onlyChapter?name:'整剧'}_费用明细.html`;a.click();setTimeout(()=>URL.revokeObjectURL(url),1500);}
  $('exportChapter').onclick=()=>exportReport(true);$('exportProject').onclick=()=>exportReport(false);
  let renderTimer;const observer=new MutationObserver(()=>{clearTimeout(renderTimer);renderTimer=setTimeout(render,180);});observer.observe(document.documentElement,{childList:true,subtree:true});
  const poll=setInterval(refresh,10000);
  request('HUHUA_COST_SHARED_TEAM_CONTEXT').then(c=>{state.canScan=c?.canScanCosts===true;render();}).catch(()=>{});
  refresh();window.addEventListener('focus',refresh);
})();
