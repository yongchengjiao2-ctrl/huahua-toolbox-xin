(() => {
  "use strict";
  const path=location.pathname, projectId=path.match(/\/(?:video-generation|video-storyboarding)\/(\d+)/)?.[1];
  if(!projectId || !/\/clip-manage\/?$/.test(path))return;
  const previous=document.getElementById('huahua-831-cost-tracker');
  if(previous?.dataset.version==='6.1.0'&&previous.dataset.path===path)return;
  previous?.remove();document.querySelectorAll('.huahua-cost-badge').forEach(n=>n.remove());
  const model=globalThis.HuahuaCostSnapshot;
  if(!model)return;
  const state={snapshot:null,open:false,pinned:'',canScan:false,busy:false,loading:false,status:'正在读取共享账本…',pending:new Map(),lastSignature:''};
  const host=document.createElement('div');host.id='huahua-831-cost-tracker';host.dataset.version='6.1.0';host.dataset.path=path;
  host.setAttribute('data-appearance','dark');host.setAttribute('data-accent','warm');
  host.style.cssText="position:fixed;right:58px;top:118px;z-index:2147483646;font-family:'MiSans','Microsoft YaHei UI',sans-serif";
  const shadow=host.attachShadow({mode:'open'});
  shadow.innerHTML=`<style>
  :host,:host([data-appearance="dark"]){--hh-bg:#100f14;--hh-surface:#1c1a23;--hh-card:#23202c;--hh-border:rgba(255,232,194,.13);--hh-text:#f6f1e7;--hh-muted:#b0a89e;--hh-accent:#f4b04a;--hh-accent-soft:rgba(244,176,74,.16);--hh-on-accent:#1d1408;--hh-shadow:0 14px 34px rgba(0,0,0,.55)}
  :host([data-appearance="light"]){--hh-bg:#fcf8f1;--hh-surface:#ffffff;--hh-card:#faf4e8;--hh-border:rgba(45,32,16,.14);--hh-text:#221b13;--hh-muted:#6c6053;--hh-accent:#d9822b;--hh-accent-soft:#fdebd2;--hh-on-accent:#ffffff;--hh-shadow:0 12px 30px rgba(42,26,8,.16)}
  :host([data-accent="green"]){--hh-accent:#2ad092;--hh-accent-soft:rgba(42,208,146,.16);--hh-on-accent:#06180f}
  :host([data-accent="slate"]){--hh-accent:#8fb0e0;--hh-accent-soft:rgba(143,176,224,.16);--hh-on-accent:#0c1522}
  :host([data-accent="purple"]){--hh-accent:#a48bff;--hh-accent-soft:rgba(164,139,255,.16);--hh-on-accent:#140e26}
  :host([data-appearance="light"][data-accent="green"]){--hh-accent:#119d6a;--hh-accent-soft:#d6f3e5;--hh-on-accent:#ffffff}
  :host([data-appearance="light"][data-accent="slate"]){--hh-accent:#4e6a96;--hh-accent-soft:#e2e9f3;--hh-on-accent:#ffffff}
  :host([data-appearance="light"][data-accent="purple"]){--hh-accent:#7c5cff;--hh-accent-soft:#e9e2ff;--hh-on-accent:#ffffff}
  *{box-sizing:border-box}button,input{font:inherit}
  button{cursor:pointer;border:1px solid var(--hh-border);background:var(--hh-card);color:var(--hh-text);border-radius:8px;padding:6px 10px;transition:background .12s,border-color .12s}
  button:hover:not(:disabled){border-color:var(--hh-accent);background:var(--hh-accent-soft);color:var(--hh-accent)}
  button:disabled{opacity:.5;cursor:wait}
  #chip{border-radius:999px;background:var(--hh-surface);border:1px solid var(--hh-accent);color:var(--hh-accent);font-weight:700;box-shadow:var(--hh-shadow)}
  #panel{display:none;width:380px;max-width:calc(100vw - 80px);max-height:calc(100vh - 190px);overflow:auto;background:var(--hh-surface);border:1px solid var(--hh-border);border-radius:14px;box-shadow:var(--hh-shadow);margin-top:8px;color:var(--hh-text);font-size:12px}
  #panel.open{display:block}
  header{position:sticky;top:0;background:var(--hh-card);border-bottom:1px solid var(--hh-border);padding:11px 12px;display:flex;justify-content:space-between;align-items:center;z-index:2}
  main{padding:12px}
  .summary{display:grid;grid-template-columns:repeat(3,1fr);gap:6px}
  .summary div{background:var(--hh-card);border:1px solid var(--hh-border);padding:8px;border-radius:8px;color:var(--hh-muted)}
  .summary b{display:block;margin-top:4px;color:var(--hh-accent);font-size:15px}
  #status{line-height:1.55;color:var(--hh-muted);margin:10px 0;overflow-wrap:anywhere}
  .buttons{display:flex;gap:6px;flex-wrap:wrap;margin:10px 0}
  h3{font-size:12px;margin:14px 0 7px;color:var(--hh-text)}
  table{border-collapse:collapse;width:100%;table-layout:fixed}
  td,th{padding:7px 4px;border-bottom:1px solid var(--hh-border);text-align:left;overflow-wrap:anywhere;color:var(--hh-text)}
  th{background:var(--hh-card);color:var(--hh-muted)}
  details{margin:4px 0;color:var(--hh-muted)}
  #projectRows button{padding:2px 6px}
  input{width:100%;padding:7px 9px;border:1px solid var(--hh-border);border-radius:8px;background:var(--hh-card);color:var(--hh-text)}
  input:focus{outline:none;border-color:var(--hh-accent)}
  .empty{padding:12px;color:var(--hh-muted)}
  </style><button id="chip">费用：读取中…</button><section id="panel"><header><div><b id="heading">章节费用明细</b><div id="media"></div></div><button id="close" aria-label="关闭费用明细">×</button></header><main>
  <div class="summary"><div>查看章节<b id="chapterCost">—</b></div><div>本集合计<b id="episodeCost">—</b></div><div>项目合计<b id="projectCost">—</b></div></div>
  <div id="status"></div><div class="buttons"><button id="follow">查看页面选中章节</button><button id="refresh">刷新共享金额</button><button id="scan" hidden>后台重新核算本项目</button><button id="exportChapter">导出本章明细</button><button id="exportProject">导出整剧明细</button></div>
  <h3>本章原视频明细 · 0.28 元/秒</h3><div id="details"></div><h3>按章节查看金额</h3><input id="filter" placeholder="输入章节筛选，例如 3-3"><div id="projectRows"></div></main></section>`;
  document.documentElement.appendChild(host);

  const badgePalette={bg:'#1c1a23',border:'#f4b04a',text:'#f4b04a'};
  function applyCostTheme(input){
    if(!input||typeof input!=='object')return;
    const app=input.appearance||input['data-appearance'];
    const acc=input.accent||input['data-accent'];
    if(app==='light'||app==='dark')host.setAttribute('data-appearance',app);
    if(acc==='warm'||acc==='green'||acc==='slate'||acc==='purple')host.setAttribute('data-accent',acc);
    const vars=input.vars&&typeof input.vars==='object'?input.vars:input;
    const map={'--bg':'--hh-bg','--surface':'--hh-surface','--bg-elevated':'--hh-surface','--surface-1':'--hh-card','--surface-2':'--hh-card','--border':'--hh-border','--text':'--hh-text','--text-2':'--hh-muted','--accent':'--hh-accent','--accent-soft':'--hh-accent-soft','--on-accent':'--hh-on-accent'};
    for(const [k,v] of Object.entries(vars)){
      if(typeof v!=='string'||!v.trim())continue;
      if(k.startsWith('--hh-'))host.style.setProperty(k,v.trim());
      else if(map[k])host.style.setProperty(map[k],v.trim());
    }
    const cs=getComputedStyle(host);
    badgePalette.bg=cs.getPropertyValue('--hh-surface').trim()||badgePalette.bg;
    badgePalette.border=cs.getPropertyValue('--hh-accent').trim()||badgePalette.border;
    badgePalette.text=cs.getPropertyValue('--hh-accent').trim()||badgePalette.text;
    document.querySelectorAll('.huahua-cost-badge').forEach(b=>{
      b.style.background=badgePalette.bg;
      b.style.borderColor=badgePalette.border;
      b.style.color=badgePalette.text;
    });
  }
  const prevApply=window.__huahuaApplyTheme;
  window.__huahuaApplyTheme=(t)=>{try{prevApply?.(t);}catch(_){}applyCostTheme(t);};
  window.addEventListener('message',e=>{const d=e?.data;if(d&&(d.type==='huahua:theme'||d.type==='831_theme_sync'||d.action==='831_theme_sync'))applyCostTheme(d.theme||d);});
  globalThis.chrome?.webview?.addEventListener?.('message',e=>{let d=e?.data;if(typeof d==='string'){try{d=JSON.parse(d);}catch(_){return;}}if(d&&(d.type==='huahua:theme'||d.type==='831_theme_sync'||d.action==='831_theme_sync'))applyCostTheme(d.theme||d);});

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
      if(!badge){badge=document.createElement('button');badge.type='button';badge.className='huahua-cost-badge';badge.style.cssText=`position:absolute;right:12px;top:58px;z-index:20;pointer-events:auto;padding:3px 9px;border:1px solid ${badgePalette.border};border-radius:999px;background:${badgePalette.bg};color:${badgePalette.text};font:700 12px/1.5 'MiSans','Microsoft YaHei UI',sans-serif;cursor:pointer`;if(getComputedStyle(card).position==='static')card.style.position='relative';card.appendChild(badge);}
      badge.dataset.chapter=chapterName;const text=snapshot?`费用 ${money(model.chapter(snapshot,chapterName).cents)}`:'费用 读取中…';if(badge.textContent!==text)badge.textContent=text;
      badge.setAttribute('aria-label',`查看章节 ${chapterName} 费用明细`);
    }
    document.querySelectorAll('.huahua-cost-badge').forEach(b=>{if(!cards.has(b.parentElement))b.remove();});
  }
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
  function exportReport(onlyChapter){if(!state.snapshot){state.status='请先等待读取共享账本';render();return;}const name=current();const chapters=[...state.snapshot.chapters.values()].filter(c=>!onlyChapter||c.name===name);const html=`<!doctype html><meta charset="utf-8"><title>项目${esc(projectId)}费用明细</title><style>body{font:15px sans-serif;margin:32px;background:#100f14;color:#f6f1e7}table{border-collapse:collapse;width:100%}td,th{border:1px solid rgba(255,232,194,.16);padding:8px;text-align:left}h2{color:#f4b04a}</style><h1>项目 ${esc(projectId)}${onlyChapter?' · '+esc(name):''}</h1><p>单价 0.28 元/秒 · 共享快照 ${esc(state.snapshot.updatedAt)}</p>${chapters.map(c=>`<h2>${esc(c.name)} · ${c.rows.length}个视频 · ${c.seconds}秒 · ${money(c.cents)}</h2><table><tr><th>分镜</th><th>视频ID</th><th>秒数</th><th>金额</th><th>完成时间</th><th>描述</th></tr>${c.rows.map(r=>`<tr><td>${esc(r.sceneOrder)}</td><td>${esc(r.videoId||r.id)}</td><td>${esc(r.duration)}</td><td>${money(Math.round(r.amount*100))}</td><td>${esc(r.generatedAt||'未知')}</td><td>${esc(r.description||'')}</td></tr>`).join('')}</table>`).join('')}`;const url=URL.createObjectURL(new Blob([html],{type:'text/html;charset=utf-8'}));const a=document.createElement('a');a.href=url;a.download=`831项目${projectId}_${onlyChapter?name:'整剧'}_费用明细.html`;a.click();setTimeout(()=>URL.revokeObjectURL(url),1500);}
  $('exportChapter').onclick=()=>exportReport(true);$('exportProject').onclick=()=>exportReport(false);
  let renderTimer;const observer=new MutationObserver(()=>{clearTimeout(renderTimer);renderTimer=setTimeout(render,180);});observer.observe(document.documentElement,{childList:true,subtree:true});
  const poll=setInterval(refresh,10000);
  request('HUHUA_COST_SHARED_TEAM_CONTEXT').then(c=>{state.canScan=c?.canScanCosts===true;render();}).catch(()=>{});
  refresh();window.addEventListener('focus',refresh);
})();
