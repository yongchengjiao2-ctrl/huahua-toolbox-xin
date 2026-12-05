(function(root) {
  async function compare(original, shots, creationId, chapterId) {
    const bridge = root.chrome?.webview;
    if (!bridge) throw Error('字幕提取连接尚未就绪，请刷新页面');
    const requestId = 'dialogue-' + Date.now() + '-' + Math.random().toString(36).slice(2);
    return await new Promise((resolve, reject) => {
      const timer = setTimeout(() => {bridge.removeEventListener('message', receive); reject(Error('字幕提取响应超时，请重新对比'));}, 30000);
      function receive(event) {
        const message = event.data;
        if (message?.type !== 'HUHUA_DIALOGUE_COMPARE_RESULT' || message.requestId !== requestId) return;
        clearTimeout(timer); bridge.removeEventListener('message', receive);
        if (message.error) reject(Error(message.error)); else resolve(message.result);
      }
      bridge.addEventListener('message', receive);
      bridge.postMessage({type:'HUHUA_DIALOGUE_COMPARE', requestId, creationId, chapterId, original, shots});
    });
  }
  if (typeof document === 'undefined' || Number(root.__huahuaDialogueCheck) >= 19) return;
  if (!/(^|\.)831xz\.com$/i.test(location.hostname)) return;
  root.__huahuaDialogueDispose?.();
  root.__huahuaDialogueCheck = 19;
  document.getElementById('huahua-dialogue-toolbar')?.remove();
  const legacyStyle=document.createElement('style');legacyStyle.textContent='[data-huahua-dialogue]{display:none!important}.dr-modal[data-huahua-ai-fit]{width:calc(100vw - 32px)!important;height:calc(100vh - 32px)!important;max-width:1480px!important;max-height:calc(100vh - 32px)!important;transform:none!important;box-sizing:border-box!important;margin:16px auto!important}.dr-modal[data-huahua-ai-fit] .n-card__content{min-height:0!important;overflow:hidden!important;display:flex!important;flex-direction:column!important}.dr-modal[data-huahua-ai-fit] .n-card__content>div.flex-1{min-height:0!important;overflow:auto!important}';
  let project = '', busy = false, generation = 0, lastRead = 0, finished=false, forceRead=false, finishedToken='';
  const results = new Map();
  let status = '正在读取章节…';
  const painted = new WeakMap();
  let selectedChapter='',drawerMode='list',selectedLine='';
  function button(text, action) {
    const node=document.createElement('button');node.type='button';node.textContent=text;
    node.style.cssText='padding:6px 12px;border:1px solid #b4ddc7;border-radius:6px;background:white;cursor:pointer;color:#159859;font:inherit;';
    node.onclick=event=>{event.stopPropagation();action();};return node;
  }
  async function copy(text, control) {
    if (!text) {control.textContent='暂无可复制台词';return;}
    try {
      if(navigator.clipboard?.writeText) await navigator.clipboard.writeText(text);
      else {const input=document.createElement('textarea');input.value=text;input.style.cssText='position:fixed;left:-9999px;';document.body.append(input);input.select();const ok=document.execCommand('copy');input.remove();if(!ok)throw Error('copy');}
      control.textContent='已复制';
    } catch {control.textContent='复制失败，请重试';}
  }
  const cacheDays=7,cacheVersion=8;let cacheDb;
  function authToken(){let token=localStorage.getItem('token')||'';try{if(token.startsWith('"'))token=JSON.parse(token);if(!token){const user=JSON.parse(localStorage.getItem('user')||'{}');token=user.token||user.value?.token||user.state?.token||'';}}catch{}return token;}
  async function database(){if(!root.indexedDB)return null;if(!cacheDb)cacheDb=new Promise((resolve,reject)=>{const request=indexedDB.open('HuahuaDialogueChecks',1);request.onupgradeneeded=()=>{const store=request.result.createObjectStore('projects',{keyPath:'key'});store.createIndex('expiresAt','expiresAt');};request.onsuccess=()=>resolve(request.result);request.onerror=()=>reject(request.error);});return await cacheDb;}
  async function cacheKey(projectId){const token=authToken();if(!token||!root.crypto?.subtle)return null;let account='';try{const user=JSON.parse(localStorage.getItem('user')||'{}');account=user.id||user.userId||user.value?.id||user.state?.id||user.data?.id||'';if(!account&&token.split('.').length===3){const payload=JSON.parse(atob(token.split('.')[1].replace(/-/g,'+').replace(/_/g,'/')));account=payload.sub||payload.userId||payload.id||'';}}catch{}const digest=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(location.origin+':'+(account?'account:'+account:'token:'+token)));return 'v'+cacheVersion+':'+Array.from(new Uint8Array(digest)).map(n=>n.toString(16).padStart(2,'0')).join('')+':'+projectId;}
  async function cacheAction(mode,key,value){const db=await database();if(!db||!key)return null;return await new Promise((resolve,reject)=>{const tx=db.transaction('projects',mode==='get'?'readonly':'readwrite'),store=tx.objectStore('projects');const request=mode==='get'?store.get(key):mode==='put'?store.put(value):store.delete(key);let result;request.onsuccess=()=>{result=request.result;};tx.oncomplete=()=>resolve(result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);});}
  async function cleanCache(){try{const db=await database();if(!db)return;await new Promise((resolve,reject)=>{const tx=db.transaction('projects','readwrite'),store=tx.objectStore('projects'),request=store.index('expiresAt').openKeyCursor(IDBKeyRange.upperBound(Date.now()));request.onsuccess=()=>{const cursor=request.result;if(cursor){store.delete(cursor.primaryKey);cursor.continue();}};tx.oncomplete=resolve;tx.onerror=()=>reject(tx.error);});}catch{}}
  let selectedRange=null;function restart(range=null){if(busy)return;selectedRange=range;forceRead=true;finished=false;lastRead=0;void scan();}
  const textKey=text=>String(text||'').normalize('NFKC').replace(/[\p{P}\p{S}\s]/gu,'');
  function cleanExtracted(lines){return (lines||[]).filter(line=>!/^\s*(?:群众|群杂|群演|群体)\s*[：:]\s*(?:无|暂无|没有|无群众|无群演)\s*[。.]?\s*$/.test(line));}
  function parts(line){const at=String(line).search(/[：:]/);return at<0?{speaker:'',text:String(line)}:{speaker:line.slice(0,at),text:line.slice(at+1)};}
  function speechLabel(node,line){const value=parts(line);if(value.speaker){const name=document.createElement('span');name.textContent=value.speaker+'：';name.style.cssText='color:#78869c;font-size:11px;font-weight:400;';node.append(name);}const speech=document.createElement('span');speech.textContent=value.text;speech.style.color='#203e32';node.append(speech);}
  function allDialogue(withNames=true){return [...results.values()].filter(v=>!v.error&&v.dialogues?.length).map(v=>v.title+'\n'+v.dialogues.map(line=>withNames?line:parts(line).text).join('\n')).join('\n\n');}
  function promptUnits(shots,dialogues=[]){
    const units=[],names=new Set(dialogues.map(line=>parts(line).speaker).filter(Boolean));
    for(const text of shots)for(const match of text.matchAll(/配音指令[：:]\s*([^｜|\n]+)/g))for(const name of match[1].split(/[与和、/+＆]/))if(name.trim())names.add(name.trim());
    const escaped=[...names].sort((a,b)=>b.length-a.length).map(name=>name.replace(/[.*+?^${}()|[\]\\]/g,'\\$&'));
    const turns=escaped.length?new RegExp('(?:^|[。！？!?；;\\s/／])('+escaped.join('|')+')[：:]\\s*','g'):null;
    const nextSpeaker=escaped.length?'|(?:'+escaped.join('|')+')\\s*[｜|]':'';
    const channels='(?:对白|对话|台词|内心独白|独白|心声|OS|O\\.S\\.|旁白|VO|V\\.O\\.|画外音)(?:\\s*(?:带(?:轻微)?(?:混响|回响|回声)|混响|回响|回声|干声|清晰|低声|轻声|低语|耳语|正常|无混响|无回声))*';
    for(const [shot,text] of shots.entries()){
      const pattern=new RegExp('(?:[｜|]\\s*|【\\s*)('+channels+')(?:\\s*[｜|：:]\\s*|\\s*】\\s*[：:]?\\s*)([^\\n]*?)(?=[（(](?:声画同步|口型|画面同步)|配音指令[：:]'+nextSpeaker+'|\\n|$)','gi');let match;
      while((match=pattern.exec(text))){const speech=match[2],prefix=text.slice(Math.max(0,text.lastIndexOf('\n',match.index)),match.index),speaker=[...prefix.matchAll(/配音指令[：:]\s*([^｜|\n]+)/g)].at(-1)?.[1]?.trim()||'旁白',start=match.index+match[0].indexOf(speech);
        function add(from,to,name){let raw=speech.slice(from,to),trimmed=raw.trim().replace(/[\/／]\s*$/,'').trim();if(!trimmed||/^(?:无|无台词|无对白)$|^(?:（|\()?无具体台词/.test(trimmed))return;const offset=from+raw.indexOf(trimmed);units.push({speaker:name,text:trimmed,shot,start:start+offset,end:start+offset+trimmed.length});}
        let cursor=0,current=speaker;if(turns){turns.lastIndex=0;let turn;while((turn=turns.exec(speech))){const labelStart=turn.index+turn[0].indexOf(turn[1]);add(cursor,labelStart,current);cursor=turn.index+turn[0].length;current=turn[1];}}add(cursor,speech.length,current);
      }
    }
    // Modern 831 time-coded action prompts: only explicit spoken cues may
    // introduce a quote. Caption typography, prop text and SFX remain excluded.
    for(const [shot,text] of shots.entries()){
      const cue=/(?:(?:内心独白|画外音|旁白|许愿声|\bOS\b|\bVO\b)[^“”「」"\r\n]{0,240}[：:](?:【[^】]*】|\s)*|(?:开口(?:说|道|喊|问|答)?|说道|说着|问道|答道|喊道|低声说|自言自语|(?:轻声|小声)?(?:回答|嘀咕)|(?:的)?声音(?:继续|再度响起|接完|放低|渐渐清晰|带着[^“”「」"\r\n：:。]{0,12}|从[^“”「」"\r\n：:。]{0,12}传来)|接着说|继续说|继续喊|说完|接续|接完|继续|(?:喊|叫|吼|念|读|答|问|说)(?:出|道|着)|急呼|汇报|承接(?:上一段)?话语|(?:苦笑着|苦笑)?摇头|祈求道|哀求道|哽咽道|呼喊|念叨|默念|嘟囔|嘀咕|嘴唇同步(?:轻动|翕动)|尖叫|喃喃|低语|呢喃|问|答|说|喊)(?:\([^)]*\)|（[^）]*）|【[^】]*】|[\s：:])*[：:]?\s*)([「“"])/gi;
      const marks=[...text.matchAll(cue)];
      // Template 7.2: colon-led quotes inside time-coded blocks are dialogue,
      // independent of the wording of the action before them.
      const timeline=/(?:^|\n)\s*【?\d+(?:\.\d+)?\s*[-—–～~至到]\s*\d+(?:\.\d+)?\s*(?:秒|s)[^\n]*/gi;
      const headings=[...text.matchAll(timeline)];
      for(let i=0;i<headings.length;i++){
        const from=headings[i].index,to=headings[i+1]?.index??text.length,block=text.slice(from,to);
        for(const mark of block.matchAll(/[：:](?:【[^】]*】|\s)*([「“"])/g)){
          if(/(?:字幕|屏幕|画面文字|按钮文字|界面显示|面板显示|显示文字|写着|印着|刻着|敲门声|脚步声|声响|发出一声|字样|标牌|牌匾|招牌|纸条|道具文字|音效|拟声|SFX|BGM)[^。；;，,“”「」]*$/i.test(block.slice(0,mark.index)))continue;
          mark.index+=from;marks.push(mark);
        }
      }
      for(const mark of marks.sort((a,b)=>a.index-b.index)){
        const start=mark.index+mark[0].length,close=mark[1]==='「'?'」':mark[1]==='“'?'”':'"',end=text.indexOf(close,start);if(end<0)continue;
        if(units.some(u=>u.shot===shot&&start<u.end&&end>u.start))continue;
        const speech=text.slice(start,end).trim();if(!speech)continue;
        const header=text.match(/【角色固定音色锁】[：:]\s*([^：:\n]+)[：:]/)?.[1]?.trim()||'';
        const characters=[...text.slice(text.lastIndexOf('\n',mark.index)+1,mark.index).matchAll(/【@图\d+\s+([^（【】\n]+)（/g)].map(m=>m[1].trim()).filter(n=>names.has(n));
        units.push({speaker:characters.at(-1)||header,text:speech,shot,start:start+text.slice(start,end).indexOf(speech),end:start+text.slice(start,end).indexOf(speech)+speech.length});
      }
    }
    return units.sort((a,b)=>a.shot-b.shot||a.start-b.start);
  }
  function similarity(a,b){
    a=textKey(a).slice(0,600);b=textKey(b).slice(0,600);if(a===b)return 1;
    if(!a||!b)return 0;if(Math.min(a.length,b.length)<4)return a.includes(b)||b.includes(a)?Math.min(a.length,b.length)/Math.max(a.length,b.length):0;
    const pairs=t=>new Set(Array.from({length:t.length-1},(_,i)=>t.slice(i,i+2))),x=pairs(a),y=pairs(b);let shared=0;for(const pair of x)if(y.has(pair))shared++;
    const dice=2*shared/(x.size+y.size||1),counts=new Map();for(const ch of a)counts.set(ch,(counts.get(ch)||0)+1);let common=0;for(const ch of b)if(counts.get(ch)>0){common++;counts.set(ch,counts.get(ch)-1);}const coverage=common/Math.min(a.length,b.length);
    return coverage<.45||dice<.15?0:.65*dice+.35*coverage;
  }
  function buildMatches(value){
    const absent=new Set(value.missing||[]),units=value.promptUnits||[],positions=[],used=[];let flat='';
    for(const [unitIndex,unit] of units.entries())for(let i=0;i<unit.text.length;i++)for(const ch of textKey(unit.text[i])){flat+=ch;positions.push({unitIndex,offset:i});used.push(false);}
    function piece(first,last){const start=positions[first],end=positions[last],unit=units[start.unitIndex];return {...unit,text:unit.text.slice(start.offset,end.offset+1),start:unit.start+start.offset,end:unit.start+end.offset+1};}
    function exactMatch(wanted){if(!wanted)return null;let offset=0,at;
      while((at=flat.indexOf(wanted,offset))>=0){const end=at+wanted.length-1,a=positions[at],b=positions[end];let taken=false;for(let i=at;i<=end;i++)if(used[i]){taken=true;break;}
        const before=units[a.unitIndex].text.slice(0,a.offset),after=units[b.unitIndex].text.slice(b.offset+1);
        const leftBoundary=!textKey(before)||/[。！？!?；;\n][”’"」』\s]*$/.test(before),rightBoundary=!textKey(after)||/^[”’"」』\s]*[。！？!?；;\n]/.test(after);
        if(!taken&&leftBoundary&&rightBoundary){const pieces=[];let first=at;for(let i=at;i<=end;i++){used[i]=true;if(i===end||positions[i+1].unitIndex!==positions[i].unitIndex){pieces.push(piece(first,i));first=i+1;}}
          return {...pieces[0],text:pieces.map(p=>p.text).join('\n'),pieces};}
        offset=at+1;
      }
      return null;
    }
    return (value.dialogues||[]).map((line,index)=>{
      const speech=parts(line),wanted=textKey(speech.text),exact=exactMatch(wanted);if(exact)return {line,index,...speech,unit:exact,score:1,kind:'present'};
      let best=null,score=0;
      for(let i=0;i<units.length;i++){
        let combined='',pieces=[];
        for(let j=i;j<Math.min(units.length,i+4);j++){combined+=units[j].text;pieces.push(units[j]);if(textKey(combined).length>wanted.length*1.8+24)break;const candidate=similarity(speech.text,combined);if(candidate>score){score=candidate;best={...units[i],text:pieces.map(p=>p.text).join('\n'),pieces:[...pieces]};}}
      }
      const kind=!units.length&&!absent.has(line)?'present':score>=.45?'modified':'missing';
      return {line,index,...speech,unit:score>=.25?best:null,score,kind};
    });
  }
  async function shotRequest(path,body){
    const token=authToken();if(!token)throw Error('请先登录');const controller=new AbortController(),timeout=setTimeout(()=>controller.abort(),20000);
    try{const response=await fetch('/api'+path,{method:body?'POST':'GET',credentials:'include',cache:'no-store',signal:controller.signal,headers:{Authorization:'Bearer '+token,...(body?{'Content-Type':'application/json'}:{})},...(body?{body:JSON.stringify(body)}:{})});const data=await response.json();if(!response.ok||(data.code!=null&&![0,200].includes(Number(data.code))))throw Error(data.msg||data.message||'保存接口请求失败');return data.data!==undefined?data.data:data;}finally{clearTimeout(timeout);}
  }
  async function saveShot(value,index,content){
    const scope=project,run=generation,token=authToken();let row=value.shotRows?.[index];if(!row?.id){const chapterId=[...results].find(([,entry])=>entry===value)?.[0];if(!chapterId)throw Error('章节已改变，请重新打开');const rows=await shotRequest('/chapterSence/queryByChapterId?chapterId='+encodeURIComponent(chapterId));if(!Array.isArray(rows)||rows.length!==value.shots.length||rows.some((item,i)=>item.content!==value.shots[i]))throw Error('提示词已更新，请重新对比后再编辑');value.shotRows=rows.map(item=>({id:item.id,content:item.content}));row=value.shotRows[index];if(!row?.id)throw Error('未取得当前分镜编号，未执行保存');}
    const latest=await shotRequest('/chapterSence/queryById?id='+encodeURIComponent(row.id));if(typeof latest?.content!=='string')throw Error('无法确认服务器提示词，请稍后重试');
    if(latest.content!==value.shots[index])throw Error('这条提示词已被其他窗口或成员修改，请重新对比后再编辑');
    if(project!==scope||generation!==run||authToken()!==token)throw Error('章节或登录状态已改变，请重新打开对比');
    await shotRequest('/chapterSence/update',{id:row.id,content,shotAnalysisStatus:2});
    if(project!==scope||generation!==run||authToken()!==token)throw Error('提示词已保存；页面已切换，请回到该章节重新对比');
    value.shots[index]=content;value.shotRows[index]={...row,content};value.promptUnits=promptUnits(value.shots,value.dialogues);value.total=value.dialogues.length;value.matches=buildMatches(value);value.missing=value.matches.filter(item=>item.kind!=='present').map(item=>item.line);value.modelVersion=13;
    try{const key=await cacheKey(scope);if(key)await cacheAction('put',key,{key,version:cacheVersion,expiresAt:Date.now()+cacheDays*86400000,checkedAt:Date.now(),entries:[...results]});}catch{}
    painted.delete(document.querySelector('[data-huahua-chapter-compare="'+selectedChapter+'"]'));renderPairs();
  }
  function closeDetail(){document.getElementById('huahua-dialogue-drawer')?.remove();document.getElementById('huahua-dialogue-shade')?.remove();}
  function toolbar() {
    if (!/\/video-generation\/\d+\/clip-manage/.test(location.pathname)) {document.getElementById('huahua-dialogue-toolbar')?.remove();document.getElementById('huahua-dialogue-drawer')?.remove();return;}
    let bar=document.getElementById('huahua-dialogue-toolbar');
    if(!bar){
      bar=document.createElement('div');bar.id='huahua-dialogue-toolbar';bar.style.cssText='position:sticky;top:0;z-index:2;justify-content:flex-end;flex-wrap:wrap;margin:0 0 12px;box-sizing:border-box;display:flex;align-items:center;gap:10px;padding:7px 10px 32px;background:white;color:#5e7168;border:1px solid #e0ebe5;border-radius:8px;box-shadow:0 2px 8px #163c2410;font-size:12px;';
      const legacyLabel=document.createElement('span');legacyLabel.dataset.status='true';legacyLabel.hidden=true;bar.append(legacyLabel);const statusLabel=document.createElement('span');statusLabel.dataset.v2Status='true';statusLabel.style.cssText='position:absolute;bottom:5px;left:8px;white-space:nowrap;background:#f0faf5;border:1px solid #d7eade;border-radius:5px;padding:3px 8px;color:#47745b;';statusLabel.title='核对缓存保留7天；修改原文或提示词后，请点击重新对比更新。';bar.append(statusLabel);
      bar.append(button('对话核对',()=>{document.querySelector('[data-huahua-chapter-compare]')?.scrollIntoView({block:'nearest',behavior:'smooth'});}));
      const copyAll=button('复制全部台词',()=>copy(allDialogue(),copyAll));bar.append(copyAll);
      const mode=document.createElement('select');mode.setAttribute('aria-label','核对章节范围');for(const text of ['全部章节','选择区间']){const option=document.createElement('option');option.textContent=text;mode.append(option);}const from=document.createElement('input'),to=document.createElement('input');for(const [node,label] of [[from,'核对起始章'],[to,'核对结束章']]){node.type='number';node.min='1';node.setAttribute('aria-label',label);node.style.cssText='width:54px;padding:4px;border:1px solid #b4ddc7;border-radius:4px;';node.hidden=true;}from.value='1';to.value='1';mode.onchange=()=>{from.hidden=to.hidden=mode.selectedIndex===0;};bar.append(mode,from,to);const refresh=button('重新对比',()=>{if(mode.selectedIndex===0){restart();return;}const start=Number(from.value),end=Number(to.value);if(!Number.isInteger(start)||!Number.isInteger(end)||start<1||end<start){bar.querySelector('[data-v2-status]').textContent='请输入正确的起止章节';return;}restart({start,end});});refresh.style.background='#16a05d';refresh.style.color='white';bar.append(refresh);
      document.body.append(bar);
    }
    const chapter=document.querySelector('[id^="chapter-"].chapter-card')||document.querySelector('[id^="chapter-"]');
    const grid=chapter?.parentElement,rect=grid?.getBoundingClientRect();
    if(grid&&bar.nextElementSibling!==grid)grid.before(bar);bar.style.display=document.querySelector('[data-huahua-ai-fit]')?'none':'flex';

    const label=bar.querySelector('[data-v2-status]');if(label.textContent!==status)label.textContent=status;
  }
  function openDrawer(id) {if(id)selectedChapter=id;drawerMode='list';selectedLine='';renderDrawer(true);}
  function renderDrawer(force=false) {
    let drawer=document.getElementById('huahua-dialogue-drawer');
    if(!drawer&&!force)return;
    if(!drawer){const shade=document.createElement('div');shade.id='huahua-dialogue-shade';shade.style.cssText='position:fixed;inset:0;background:rgba(20,40,30,.22);z-index:2147483645;';shade.onclick=closeDetail;document.body.append(shade);drawer=document.createElement('aside');drawer.id='huahua-dialogue-drawer';drawer.setAttribute('role','dialog');drawer.setAttribute('aria-label','原文台词与分镜提示词对照');document.body.append(drawer);}
    if(!results.has(selectedChapter))selectedChapter=results.keys().next().value||'';
    const value=results.get(selectedChapter);
    const signature=selectedChapter+'|'+drawerMode+'|'+selectedLine;
    if(!force&&drawer.dataset.signature===signature&&painted.get(drawer)===value)return;
    drawer.dataset.signature=signature;painted.set(drawer,value);drawer.replaceChildren();
    drawer.style.cssText='position:fixed;inset:5%;z-index:2147483646;background:#fff;color:#34483e;border:1px solid #dde8e1;border-radius:12px;box-shadow:0 8px 32px #12341e26;contain:layout paint;isolation:isolate;display:flex;flex-direction:column;font:14px Microsoft YaHei UI, sans-serif;';
    const header=document.createElement('div');header.style.cssText='display:flex;gap:12px;align-items:center;padding:18px;border-bottom:1px solid #e9eeeb;';
    const title=document.createElement('strong');title.textContent='原文台词核对';title.style.cssText='font-size:17px;flex:1;color:#1c3e2c;';header.append(title,button('关闭',closeDetail));drawer.append(header);
    const tools=document.createElement('div');tools.style.cssText='display:flex;align-items:center;gap:8px;padding:14px 18px;flex-wrap:wrap;border-bottom:1px solid #edf1ee;';
    const select=document.createElement('select');select.setAttribute('aria-label','选择核对章节');select.style.cssText='border:1px solid #dce5df;border-radius:6px;padding:6px;max-width:170px;background:white;';
    for(const [id,entry] of results){const option=document.createElement('option');option.value=id;option.textContent=(entry.title||'章节 '+id)+(entry.error?' · 读取中':entry.missing?.length?' · 缺 '+entry.missing.length+'句':' · 完整');select.append(option);}
    select.value=selectedChapter;select.onchange=()=>openDrawer(select.value);tools.append(select);
    const copyChapter=button('复制本章台词',()=>copy((value?.dialogues||[]).join('\n'),copyChapter));const copyAll=button('复制全部原文台词',()=>copy(allDialogue(),copyAll));const copyPlain=button('复制台词（不含人名）',()=>copy((value?.dialogues||[]).map(line=>parts(line).text).join('\n'),copyPlain));const copyPrompts=button('复制分镜提示词台词（不含人名）',()=>copy((value?.promptUnits||promptUnits(value?.shots||[])).map(unit=>unit.text).join('\n'),copyPrompts));tools.append(copyChapter,copyPlain,copyPrompts,copyAll);drawer.append(tools);
    const body=document.createElement('div');body.style.cssText='flex:1;min-height:0;overflow:auto;padding:16px 18px;';drawer.append(body);
    if(!value||value.error){body.textContent=value?.error||'正在读取章节…';return;}
    if(drawerMode==='compare'){renderComparison(body,value,selectedLine);return;}
    const note=document.createElement('div');note.style.cssText='padding:12px;background:#f0faf5;border:1px solid #d7ede1;border-radius:8px;line-height:1.7;';note.textContent='原文识别 '+value.total+' 句，'+(value.missing.length?'有 '+value.missing.length+' 句疑似缺失或改写。点击台词查看原文与提示词。':'均已在分镜中找到。');body.append(note);
    const explain=document.createElement('p');explain.style.cssText='color:#8b9891;font-size:12px;line-height:1.7;';explain.textContent='复用花花现有字幕提取。疑似缺失需核对是否改写；此处只读取，不修改原文或分镜。';body.append(explain);
    for(const line of value.missing){const row=button('疑似缺少：'+line,()=>{selectedLine=line;drawerMode='compare';renderDrawer(true);});row.dataset.missing='true';row.replaceChildren();const kind=value.matches?.find(entry=>entry.line===line)?.kind;const tag=document.createElement('span');tag.textContent=kind==='modified'?'[疑似改写] ':'[疑似缺失] ';tag.style.color=kind==='modified'?'#c46b0a':'#c7334e';row.append(tag);speechLabel(row,line);row.style.cssText+='display:block;width:100%;text-align:left;white-space:pre-wrap;line-height:1.8;margin-bottom:8px;color:#af6b21;border-color:#edd9bc;background:#fffaf2;';body.append(row);}
    const heading=document.createElement('h3');heading.textContent='识别出的原文台词';heading.style.cssText='font-size:14px;margin:22px 0 12px;';body.append(heading);
    for(const [index,line] of (value.dialogues||[]).entries()){const row=document.createElement('div');row.append(document.createTextNode((index+1)+'. '));speechLabel(row,line);row.style.cssText='padding:10px 0;border-bottom:1px solid #edf1ee;white-space:pre-wrap;line-height:1.8;';body.append(row);}
  }
  function renderComparison(body,value,line) {
    body.style.display='flex';body.style.flexDirection='column';body.style.overflow='hidden';
    const back=button('返回本章核对结果',()=>{drawerMode='list';renderDrawer(true);});back.style.alignSelf='start';body.append(back);
    const matches=value.matches||buildMatches(value),selection=document.createElement('select');selection.setAttribute('aria-label','选择当前台词段');selection.style.cssText='margin:10px 0;padding:8px;border:1px solid #b7d4c4;border-radius:6px;background:white;';
    const label={present:'已匹配',modified:'疑似改写或删减',missing:'疑似缺失'};
    for(const entry of matches){const option=document.createElement('option');option.value=entry.index;option.textContent=(entry.index+1)+'. ['+label[entry.kind]+'] '+entry.text;selection.append(option);}body.append(selection);
    const note=document.createElement('div');note.style.cssText='padding:8px 10px;margin-bottom:10px;border-radius:6px;background:#f1f8f4;line-height:1.8;';body.append(note);
    const tools=document.createElement('div');tools.style.cssText='display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-bottom:8px;';const full=document.createElement('input');full.type='checkbox';full.id='huahua-full-context';const fullLabel=document.createElement('label');fullLabel.append(full,document.createTextNode('显示本章全文（默认仅当前段）'));tools.append(fullLabel);body.append(tools);
    const columns=document.createElement('div');columns.dataset.comparisonColumns='true';columns.style.cssText='display:grid;grid-template-columns:1fr 1fr;gap:14px;flex:1;min-height:0;';body.append(columns);
    const makePane=title=>{const section=document.createElement('section');section.style.cssText='display:flex;flex-direction:column;min-height:0;';const heading=document.createElement('strong');heading.textContent=title;const pane=document.createElement('div');pane.style.cssText='white-space:pre-wrap;overflow:auto;overflow-wrap:anywhere;line-height:1.9;flex:1;margin-top:10px;border:1px solid #cbdcd2;border-radius:8px;padding:12px;background:#fff;font-size:14px;';section.append(heading,pane);columns.append(section);return pane;};
    const left=makePane('剧情原文 · 当前台词段'),right=makePane('分镜提示词 · 对应台词段');
    const editShot=document.createElement('select');editShot.setAttribute('aria-label','选择编辑分镜');editShot.style.cssText='padding:6px;border:1px solid #b7d4c4;border-radius:5px;';
    for(const [index] of (value.shots||[]).entries()){const option=document.createElement('option');option.value=index;option.textContent='分镜 '+(index+1);editShot.append(option);}
    const editor=document.createElement('textarea');editor.setAttribute('aria-label','编辑分镜完整提示词');editor.spellcheck=false;editor.style.cssText=right.style.cssText+';resize:none;display:none;';right.parentElement.append(editor);
    const feedback=document.createElement('span');feedback.style.cssText='font-size:12px;color:#46765b;';let editing=false,saving=false;const drafts=new Map();
    const edit=button('编辑提示词',()=>{editing=true;showEditor();}),save=button('保存提示词',async()=>{if(saving||!editing)return;const index=Number(editShot.value),content=editor.value;if(!content.trim()){feedback.textContent='提示词不能为空';return;}saving=true;save.disabled=true;editShot.disabled=true;selection.disabled=true;feedback.textContent='正在保存…';try{await saveShot(value,index,content);drafts.delete(index);editing=false;renderDrawer(true);}catch(error){feedback.textContent=error.message||'保存失败，编辑内容已保留';}finally{saving=false;save.disabled=false;editShot.disabled=false;selection.disabled=false;}}),cancel=button('返回对比',()=>{drafts.set(Number(editShot.value),editor.value);editing=false;showEditor();});
    const replace=button('一键替换疑似改写',()=>{
      const index=Number(editShot.value),draft=editor.value,changes=[];let skipped=0;
      for(const item of matches.filter(item=>item.kind==='modified')){const pieces=item.unit?.pieces||[item.unit];if(!pieces.some(piece=>piece?.shot===index))continue;if(pieces.length!==1){skipped++;continue;}const unit=pieces[0],before=value.shots[index].slice(unit.start,unit.end);if(!before||textKey(before)===textKey(item.text))continue;
        let start=unit.start;if(draft.slice(start,start+before.length)!==before){start=draft.indexOf(before);if(start<0||draft.indexOf(before,start+1)>=0){skipped++;continue;}}
        const end=start+before.length;if(changes.some(change=>start<change.end&&end>change.start)){skipped++;continue;}changes.push({start,end,before,after:item.text});
      }
      if(!changes.length){feedback.textContent='当前分镜没有可安全替换的疑似改写；已编辑或跨分镜的台词请手动核对。';return;}
      const confirm=document.createElement('div');confirm.setAttribute('role','alertdialog');confirm.setAttribute('aria-label','确认替换疑似改写');confirm.style.cssText='position:absolute;inset:8%;z-index:5;display:flex;flex-direction:column;padding:20px;background:white;border:2px solid #28a26a;border-radius:10px;box-shadow:0 6px 24px #173a3244;';
      const heading=document.createElement('strong');heading.textContent='确认替换当前 #'+(index+1)+' 分镜的 '+changes.length+' 句疑似改写？';confirm.append(heading);const list=document.createElement('div');list.style.cssText='overflow:auto;flex:1;white-space:pre-wrap;line-height:1.8;margin:12px 0;';for(const change of changes){const row=document.createElement('div');row.style.cssText='padding:10px;border-bottom:1px solid #dce8e0;';row.textContent='提示词：'+change.before+'\n替换为：'+change.after;list.append(row);}confirm.append(list);
      const hint=document.createElement('p');hint.textContent='确认后只替换编辑框内容，点击“保存提示词”才会写回。'+(skipped?'另有 '+skipped+' 句位置不确定，已跳过。':'');confirm.append(hint);
      confirm.append(button('取消',()=>confirm.remove()),button('确认替换（暂不保存）',()=>{if(editor.value!==draft||Number(editShot.value)!==index){feedback.textContent='编辑内容已改变，请重新预览替换';confirm.remove();return;}let next=draft;for(const change of changes.sort((a,b)=>b.start-a.start))next=next.slice(0,change.start)+change.after+next.slice(change.end);editor.value=next;drafts.set(index,next);feedback.textContent='已替换 '+changes.length+' 句，请检查后点击保存提示词。';confirm.remove();editor.focus();}));body.closest('[role=dialog]').append(confirm);
    });replace.hidden=true;
    tools.append(editShot,edit,replace,save,cancel,feedback);save.hidden=true;cancel.hidden=true;
    function showEditor(){right.style.display=editing?'none':'';editor.style.display=editing?'block':'none';save.hidden=!editing;cancel.hidden=!editing;replace.hidden=!editing;edit.hidden=editing;feedback.textContent=editing?'支持 Ctrl+C / Ctrl+V；保存当前分镜完整提示词':'';if(editing){editor.value=drafts.get(Number(editShot.value))??value.shots[Number(editShot.value)]??'';positionEditor();}}
    function positionEditor(){
      const index=Number(editShot.value),entry=matches[Number(selection.value)];let unit=(entry?.unit?.pieces||[entry?.unit]).filter(piece=>piece?.shot===index).sort((a,b)=>similarity(entry?.text||'',b.text)-similarity(entry?.text||'',a.text))[0];
      if(entry?.kind==='missing'){unit=null;const before=matches.slice(0,entry.index).reverse().find(item=>item.kind!=='missing'&&(item.unit?.pieces||[item.unit]).some(piece=>piece?.shot===index)),after=matches.slice(entry.index+1).find(item=>item.kind!=='missing'&&(item.unit?.pieces||[item.unit]).some(piece=>piece?.shot===index));const prior=(before?.unit?.pieces||[before?.unit]).filter(piece=>piece?.shot===index).at(-1),next=(after?.unit?.pieces||[after?.unit]).find(piece=>piece?.shot===index);if(prior)unit={...prior,start:prior.end,end:prior.end};else if(next)unit={...next,end:next.start};}
      if(!unit)return;let start=unit.start,end=unit.end;const base=value.shots[index]||'',phrase=base.slice(start,end);if(editor.value!==base&&phrase){const at=editor.value.indexOf(phrase);if(at<0||editor.value.indexOf(phrase,at+1)>=0){feedback.textContent='草稿已改变，未找到唯一台词位置，请手动定位';return;}start=at;end=at+phrase.length;}
      const task=()=>{if(!editor.isConnected||!editing)return;editor.focus();editor.setSelectionRange(start,end);const mirror=document.createElement('div'),style=getComputedStyle(editor);mirror.style.cssText='position:fixed;visibility:hidden;pointer-events:none;white-space:pre-wrap;overflow-wrap:anywhere;box-sizing:border-box;';for(const key of ['font','lineHeight','letterSpacing','padding','border','width'])mirror.style[key]=style[key];mirror.style.width=editor.clientWidth+'px';mirror.append(document.createTextNode(editor.value.slice(0,start)));const marker=document.createElement('span');marker.textContent=editor.value.slice(start,end)||'\u200b';mirror.append(marker);document.body.append(mirror);editor.scrollTop=Math.max(0,marker.offsetTop-editor.clientHeight/2+marker.offsetHeight/2);mirror.remove();};if(root.requestAnimationFrame)root.requestAnimationFrame(task);else setTimeout(task,0);
    }
    let previousShot=0;editShot.onchange=()=>{if(editing)drafts.set(previousShot,editor.value);previousShot=Number(editShot.value);showEditor();};editor.oninput=()=>drafts.set(Number(editShot.value),editor.value);
    function location(text,phrase,occurrence=0){const wanted=textKey(phrase);if(!wanted)return null;let normalized='',map=[];for(let i=0;i<text.length;i++)for(const ch of textKey(text[i])){normalized+=ch;map.push(i);}let at=-1;for(let i=0;i<=occurrence;i++){at=normalized.indexOf(wanted,at+1);if(at<0)break;}return at<0?null:[map[at],map[at+wanted.length-1]+1];}
    function paragraph(text,range){if(full.checked)return {text,range};if(!range)return {text,range};const start=text.lastIndexOf('\n',range[0]-1)+1;let end=text.indexOf('\n',range[1]);if(end<0)end=text.length;return {text:text.slice(start,end),range:[range[0]-start,range[1]-start]};}
    function originalRanges(){const seen=new Map(),text=value.original||'',lines=text.split('\n'),starts=[];let offset=0;for(const line of lines){starts.push(offset);offset+=line.length+1;}return matches.map(item=>{const key=textKey(item.text),occurrence=seen.get(key)||0;seen.set(key,occurrence+1);const source=value.speechLocations?.[item.index];if(source?.line===item.line&&source.sourceLine>0){const index=source.sourceLine-1,raw=source.sourceText||lines[index]||'',colon=raw.search(/[：:]/),start=colon>=0?colon+1:0,found=location(raw.slice(start),item.text);return {item,range:found?[starts[index]+start+found[0],starts[index]+start+found[1]]:null};}return {item,range:location(text,item.text,occurrence)};}).filter(row=>row.range);}

    function markDocument(pane,text,ranges,selected,anchor){
      pane.replaceChildren();if(anchor!=null){const containing=ranges.find(row=>row.start<anchor&&row.end>anchor);if(containing)anchor=containing.end;}let offset=0;const sorted=ranges.filter(r=>r.end>r.start).sort((a,b)=>a.start-b.start||(b.current?1:0)-(a.current?1:0));
      function appendText(end){if(anchor!=null&&anchor>=offset&&anchor<=end){pane.append(document.createTextNode(text.slice(offset,anchor)));const pin=document.createElement('div');pin.dataset.current='true';pin.dataset.missingAnchor='true';pin.textContent='▼ 当前原文台词疑似缺失 · 位于上一句与下一句之间';pin.style.cssText='padding:10px;margin:8px 0;background:#ffd0d5;border:2px solid #d72f45;border-radius:6px;color:#9b142c;font-weight:700;';pane.append(pin);offset=anchor;anchor=null;}pane.append(document.createTextNode(text.slice(offset,end)));offset=end;}
      for(const row of sorted){if(row.start<offset)continue;appendText(row.start);const mark=document.createElement('mark');mark.textContent=text.slice(row.start,row.end);mark.dataset.match=row.kind;mark.dataset.dialogue='true';if(row.matchIndex!=null){mark.dataset.matchIndex=String(row.matchIndex);mark.tabIndex=0;mark.title='点击自动匹配另一侧台词';mark.setAttribute('role','button');}if(row.current)mark.dataset.current='true';mark.style.cssText='border-radius:3px;color:#13291f;background:'+(row.kind==='present'?'#86e6ad':row.kind==='unpaired'?'#bee4ff':'#ff8f99')+';'+(row.current?'outline:3px solid #eea400;font-weight:700;':'')+'cursor:pointer;';pane.append(mark);offset=row.end;}appendText(text.length);
    }
    function matchClicked(event){const mark=event.target.closest?.('mark[data-match-index]');if(!mark||String(root.getSelection?.()||'').trim())return;const index=mark.dataset.matchIndex;if(selection.value===index){center(left);center(right);if(editing)positionEditor();return;}selection.value=index;selection.dispatchEvent(new Event('change'));}
    for(const pane of [left,right]){pane.addEventListener('click',matchClicked);pane.addEventListener('keydown',event=>{if(event.key==='Enter'||event.key===' '){event.preventDefault();matchClicked(event);}});}
    function center(pane){const target=pane.querySelector('[data-current]');if(!target)return;const task=()=>{if(!pane.isConnected)return;const pr=pane.getBoundingClientRect(),tr=target.getBoundingClientRect();pane.scrollTop=Math.max(0,pane.scrollTop+tr.top-pr.top-pane.clientHeight/2+tr.height/2);};if(root.requestAnimationFrame)root.requestAnimationFrame(task);else setTimeout(task,0);}
    function show(){const entry=matches[Number(selection.value)];if(!entry){note.textContent='未识别到可选择的台词段';return;}const kind=entry.kind;note.textContent=label[kind]+'：'+entry.text+'　绿色=完全一致，红色=缺失、删减或改写，蓝色=尚未配对的分镜台词；黄色框=当前句。';note.style.borderLeft='4px solid '+(kind==='present'?'#159d59':'#d9364e');
      const sourceRows=originalRanges(),current=sourceRows.find(row=>row.item.index===entry.index),original=paragraph(value.original||entry.text,current?.range);
      const sourceStart=full.checked?0:current?.range?current.range[0]-original.range[0]:0;
      markDocument(left,original.text,sourceRows.filter(row=>row.range[0]>=sourceStart&&row.range[1]<=sourceStart+original.text.length).map(row=>({start:row.range[0]-sourceStart,end:row.range[1]-sourceStart,kind:row.item.kind,matchIndex:row.item.index,current:row.item.index===entry.index})));
      left.parentElement.querySelector('strong').textContent=full.checked?'剧情原文 · 本章全部台词':'剧情原文 · 当前台词段';
      let combined='',starts=[];for(const [index,text] of (value.shots||[]).entries()){if(index)combined+='\n\n';combined+='【#'+(index+1)+' 分镜】\n';starts[index]=combined.length;combined+=text;}
      const unit=entry.kind==='missing'?null:entry.unit;
      let anchor=null,anchorShot=0,anchorDescription='';
      if(!unit){const previous=matches.slice(0,entry.index).reverse().find(item=>item.kind!=='missing'&&item.unit),next=matches.slice(entry.index+1).find(item=>item.kind!=='missing'&&item.unit);const before=previous?.unit?.pieces?.at(-1)||previous?.unit,after=next?.unit?.pieces?.[0]||next?.unit;
        const a=before?starts[before.shot]+before.end:null,b=after?starts[after.shot]+after.start:null;
        if(a!=null&&b!=null&&a<=b){const boundary=combined.indexOf('\n',a);anchor=boundary>=a&&boundary<b?boundary+1:a;anchorShot=before.shot;anchorDescription='按前后台词定位：#'+(before.shot+1)+' → #'+(after.shot+1)+' 分镜之间';}
        else if(a!=null||b!=null){anchor=a??b;anchorShot=(before||after).shot;anchorDescription='仅找到'+(before?'上一句':'下一句')+'台词，定位为参考位置';}
        else{anchor=0;anchorDescription='未找到可靠的前后台词，无法确定缺失位置';}
      }
      if(!editing){const bestPiece=unit?(unit.pieces||[unit]).slice().sort((a,b)=>similarity(entry.text,b.text)-similarity(entry.text,a.text))[0]:null;editShot.value=String(bestPiece?.shot??anchorShot);previousShot=Number(editShot.value);}
      const allPromptRanges=(value.promptUnits||[]).map(spoken=>{const linked=matches.filter(item=>item.kind!=='missing'&&(item.unit?.pieces||[item.unit]).some(piece=>piece&&piece.shot===spoken.shot&&piece.start<spoken.end&&piece.end>spoken.start));return {start:starts[spoken.shot]+spoken.start,end:starts[spoken.shot]+spoken.end,matchIndex:linked.find(item=>item.index===entry.index)?.index??linked[0]?.index,kind:linked.some(item=>item.kind==='modified')?'modified':linked.length?'present':'unpaired',current:!!unit&&(unit.pieces||[unit]).some(piece=>piece.shot===spoken.shot&&piece.start<spoken.end&&piece.end>spoken.start)};});
      if(full.checked||!unit||unit.pieces?.length>1){markDocument(right,combined,allPromptRanges,entry.index,anchor);}
      else{const shot=unit.shot,text=value.shots[shot]||'',content=paragraph(text,[unit.start,unit.end]),start=unit.start-content.range[0],prefix='【#'+(shot+1)+' 分镜】\n';markDocument(right,prefix+content.text,allPromptRanges.filter(row=>row.start>=starts[shot]+start&&row.end<=starts[shot]+start+content.text.length).map(row=>({...row,start:row.start-starts[shot]-start+prefix.length,end:row.end-starts[shot]-start+prefix.length})));}
      right.parentElement.querySelector('strong').textContent=unit?'分镜提示词 · #'+(unit.shot+1)+' 分镜':'分镜提示词 · 缺失台词参考位置';if(anchorDescription)note.textContent+=' '+anchorDescription;
      center(left);center(right);
    }
    selection.value=String(Math.max(0,matches.findIndex(entry=>entry.line===line)));selection.onchange=()=>{const wasEditing=editing;if(editing){drafts.set(Number(editShot.value),editor.value);editing=false;}show();if(wasEditing){editing=true;showEditor();}};full.onchange=()=>{show();if(editing)showEditor();};show();
  }
  const grids=new Map();
  function clearPairs(){
    document.querySelectorAll('[data-huahua-chapter-compare]').forEach(node=>node.remove());
    for(const [grid,before] of grids){grid.style.gridTemplateColumns=before.columns;grid.style.alignItems=before.align;}
    grids.clear();
  }
  function renderPairs(){
    if(!/^\/video-generation\/\d+\/clip-manage\/?$/.test(location.pathname)){clearPairs();return;}
    const active=new Set();
    for(const [id,value] of results){
      const chapter=document.getElementById('chapter-'+id);if(!chapter||!chapter.parentElement)continue;
      const grid=chapter.parentElement;
      if(!grids.has(grid))grids.set(grid,{columns:grid.style.gridTemplateColumns,align:grid.style.alignItems});
      const columns=grid.clientWidth>0&&grid.clientWidth<850?2:4;
      const template='repeat('+columns+', minmax(0, 1fr))';if(grid.style.gridTemplateColumns!==template)grid.style.gridTemplateColumns=template;if(grid.style.alignItems!=='start')grid.style.alignItems='start';
      let card=grid.querySelector('[data-huahua-chapter-compare="'+id+'"]');
      if(!card){card=document.createElement('aside');card.dataset.huahuaChapterCompare=id;card.setAttribute('aria-label',(value.title||'本章')+'台词对比');chapter.after(card);}
      if(chapter.nextElementSibling!==card)chapter.after(card);active.add(card);
      if(painted.get(card)===value)continue;painted.set(card,value);card.replaceChildren();
      card.style.cssText='box-sizing:border-box;min-width:0;height:'+Math.max(210,Math.round(chapter.getBoundingClientRect().height))+'px;padding:12px;border:1px solid #d9e9e0;border-top:3px solid #19a565;border-radius:10px;background:#fff;display:flex;flex-direction:column;gap:8px;color:#496055;font:12px Microsoft YaHei UI,sans-serif;';
      const title=document.createElement('strong');title.textContent=(value.title||'本章')+' · 台词对比';title.style.cssText='font-size:13px;color:#264b36;';card.append(title);
      const statusLabel=document.createElement('div');const changedCount=value.matches?.filter(entry=>entry.kind==='modified').length||0;statusLabel.style.cssText='padding:6px 8px;border-radius:6px;background:#f0faf5;color:#159457;';statusLabel.textContent=value.error||('原文 '+value.total+' 句 · '+(value.missing.length?'待核对 '+value.missing.length+' 句'+(changedCount?' · 疑似改写 '+changedCount+' 句':''):'台词完整'));if(value.missing?.length){statusLabel.style.background='#fff7e9';statusLabel.style.color='#ad762d';}card.append(statusLabel);
      const list=document.createElement('div');list.style.cssText='flex:1;min-height:0;overflow:auto;line-height:1.7;';card.append(list);
      if(!value.error){
        if(!value.missing.length){const complete=document.createElement('div');complete.textContent='原文识别的台词均已找到。';complete.style.color='#8a9c91';list.append(complete);}
        for(const line of value.missing){const row=button(line,()=>{selectedChapter=id;selectedLine=line;drawerMode='compare';renderDrawer(true);});row.dataset.missing='true';row.replaceChildren();const kind=value.matches?.find(entry=>entry.line===line)?.kind;const tag=document.createElement('span');tag.textContent=kind==='modified'?'[疑似改写] ':'[疑似缺失] ';tag.style.color=kind==='modified'?'#c46b0a':'#c7334e';row.append(tag);speechLabel(row,line);row.style.cssText+='display:block;width:100%;text-align:left;white-space:pre-wrap;overflow-wrap:anywhere;margin-bottom:5px;padding:5px 7px;color:#a56a26;border-color:#f0e3cb;';list.append(row);}
        const actions=document.createElement('div');actions.style.cssText='display:flex;gap:5px;padding-top:7px;border-top:1px solid #edf2ee;';
        const copyOne=button('复制原文台词',()=>copy((value.dialogues||[]).join('\n'),copyOne));copyOne.style.padding='4px 7px';const view=button('详细对比',()=>{selectedChapter=id;selectedLine='';drawerMode='compare';renderDrawer(true);});view.style.padding='4px 7px';const plain=button('复制纯台词',()=>copy((value.dialogues||[]).map(line=>parts(line).text).join('\n'),plain));plain.style.padding='4px 7px';actions.style.flexWrap='wrap';actions.append(copyOne,plain,view);card.append(actions);
      }
      card.onclick=event=>event.stopPropagation();
    }
    document.querySelectorAll('[data-huahua-chapter-compare]').forEach(node=>{if(!active.has(node))node.remove();});
  }
  function paint(){
    for(const modal of document.querySelectorAll('.dr-modal.n-card')){const title=modal.querySelector('.dr-modal-title');if(title&&/AI\s*(?:分镜)?\s*追问/.test(title.textContent)&&!modal.hasAttribute('data-huahua-ai-fit'))modal.setAttribute('data-huahua-ai-fit','true');}
    toolbar();
    renderPairs();
    renderDrawer();
  }
  async function scan() {
    const current = location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/)?.[1];
    if (current !== project) { project = current; generation++; results.clear(); lastRead = 0;finished=false; }
    if(finished&&finishedToken!==authToken()){finished=false;results.clear();}
    if (!project || busy || finished || document.getElementById('huahua-dialogue-drawer') || Date.now() - lastRead < 60000) return;
    busy = true; status = '正在读取章节…'; paint(); const run = generation, scope = project, rangeForRun=selectedRange;selectedRange=null;
    async function get(path) {
      const token=authToken();
      if (!token) throw Error('请登录后重新对比');
      const controller = new AbortController(), timeout = setTimeout(() => controller.abort(), 20000);
      try {
        const response = await fetch('/api' + path, {credentials:'include', cache:'no-store', signal:controller.signal, headers:{Authorization:'Bearer ' + token}});
        const data = await response.json();
        if (!response.ok || (data.code != null && ![0,200].includes(Number(data.code)))) throw Error('读取失败（' + (data.code ?? response.status) + '），请重新对比');
        return data.data !== undefined ? data.data : data;
      } finally {clearTimeout(timeout);}
    }
    let storageKey=null;
    try {
      try{storageKey=await cacheKey(scope);const saved=storageKey&&!forceRead?await cacheAction('get',storageKey):null;
        if(saved&&saved.version===cacheVersion&&saved.expiresAt>Date.now()&&Array.isArray(saved.entries)){
          if(generation!==run)return;for(const [id,value] of saved.entries){if(!value.error&&value.extractionVersion!==5){const extracted=await compare(value.original||'',[],scope,id);value.dialogues=cleanExtracted(extracted.missing);value.speechLocations=extracted.speechLocations;value.total=extracted.total;value.extractionVersion=5;value.modelVersion=0;}if(!value.error&&value.modelVersion!==13){value.promptUnits=promptUnits(value.shots||[],value.dialogues);value.total=value.dialogues.length;value.matches=buildMatches(value);value.missing=value.matches.filter(item=>item.kind!=='present').map(item=>item.line);value.modelVersion=13;}if(!value.error){const filtered=cleanExtracted(value.dialogues);if(filtered.length!==value.dialogues?.length){value.dialogues=filtered;value.total=filtered.length;value.total=value.dialogues.length;value.matches=buildMatches(value);value.missing=value.matches.filter(item=>item.kind!=='present').map(item=>item.line);}}results.set(id,value);}try{await cacheAction('put',storageKey,{...saved,entries:[...results]});}catch{}finished=true;finishedToken=authToken();status='已核对 '+results.size+' / '+results.size+' 章 · 本机缓存';lastRead=Date.now();paint();return;
        }
        if(storageKey&&forceRead&&!rangeForRun)await cacheAction('delete',storageKey);
      }catch{}forceRead=false;
      const chapters = await get('/chapter/getAll?creationId=' + scope + '&sortType=asc');
      let rows = Array.isArray(chapters) ? chapters : chapters?.list;
      if (!Array.isArray(rows)) throw Error('章节格式变化');
      const validIds=new Set(rows.map(chapter=>String(chapter.id)));for(const id of results.keys())if(!validIds.has(id))results.delete(id);
      if(rangeForRun){rows=rows.filter(chapter=>{const number=Number(String(chapter.name||'').match(/\d+/)?.[0]);return number>=rangeForRun.start&&number<=rangeForRun.end;});if(!rows.length)throw Error('此区间内没有章节');}
      for (const chapter of rows) if(!results.has(String(chapter.id)))results.set(String(chapter.id), {error:'正在读取原文和分镜…',missing:[]});
      paint();
      let completed=0;
      for (const chapter of rows) {
        if (generation !== run || !location.pathname.startsWith('/video-generation/' + scope + '/clip-manage')) break;
        try {
          const [detail, shots] = await Promise.all([get('/chapter/getDetail?id=' + encodeURIComponent(chapter.id)), get('/chapterSence/queryByChapterId?chapterId=' + encodeURIComponent(chapter.id))]);
          if (typeof detail?.content !== 'string' || !Array.isArray(shots) || shots.some(s=>typeof s.content !== 'string')) throw Error('原文或分镜格式不完整，请人工核对');
          const prompts=shots.map(s=>s.content);
          const [compared,extracted]=await Promise.all([compare(detail.content,prompts,scope,chapter.id),compare(detail.content,[],scope,chapter.id)]);
          if (generation === run) {
            const units=promptUnits(prompts,extracted.missing);
            // Adapt explicit 831 voice fields to the existing native subtitle extractor.
            if(units.length){const recognized=await compare(units.map(u=>'旁白：'+u.text).join('\n'),[],scope,chapter.id);const accepted=new Set(recognized.missing.map(line=>textKey(parts(line).text)));for(let i=units.length-1;i>=0;i--)if(!accepted.has(textKey(units[i].text)))units.splice(i,1);}
            if(generation!==run)break;
            const value={...compared,extractionVersion:5,dialogues:cleanExtracted(extracted.missing),speechLocations:extracted.speechLocations,original:detail.content,shots:prompts,shotRows:shots.map(row=>({id:row.id,content:row.content})),promptUnits:units,title:chapter.name||'章节 '+chapter.id};value.total=value.dialogues.length;value.matches=buildMatches(value);value.missing=value.matches.filter(item=>item.kind!=='present').map(item=>item.line);value.modelVersion=13;results.set(String(chapter.id),value);
          }
        } catch (error) {if (generation === run) results.set(String(chapter.id), {error:error.message, missing:[]});}
        if (generation === run) {completed++;status=`已核对 ${completed} / ${rows.length} 章`;paint();}
      }
      if (generation === run) {
        lastRead=Date.now();finished=true;finishedToken=authToken();status=rangeForRun?'本次已核对 '+rows.length+' 章 · 第'+rangeForRun.start+'～'+rangeForRun.end+'章':'已核对 '+rows.length+' / '+rows.length+' 章';
        try{if(storageKey){await cacheAction('put',storageKey,{key:storageKey,version:cacheVersion,expiresAt:Date.now()+cacheDays*86400000,checkedAt:Date.now(),entries:[...results]});status+=' · 本机缓存';}}catch{status+=' · 缓存保存失败';}paint();
      }
    } catch (error) { finished=true;finishedToken=authToken();status = error.message || '读取失败，请重新对比'; lastRead = Date.now(); paint(); } finally {busy = false;}
  }
  function start() {
    (document.head||document.documentElement).append(legacyStyle);
    let scheduled = false;
    const observer=new MutationObserver(records => {if(records.every(record=>record.target.closest?.('#huahua-dialogue-drawer,#huahua-dialogue-toolbar,[data-huahua-chapter-compare]')))return;if (!scheduled) {scheduled = true; setTimeout(()=>{scheduled = false; paint();}, 250);}});observer.observe(document.body, {childList:true, subtree:true});
    void cleanCache();const cleanupInterval=setInterval(()=>void cleanCache(),86400000);
    const onResize=()=>paint();root.addEventListener('resize',onResize);root.visualViewport?.addEventListener('resize',onResize);
    void scan(); const interval=setInterval(()=>void scan(), 5000);root.__huahuaDialogueDispose=()=>{root.removeEventListener('resize',onResize);root.visualViewport?.removeEventListener('resize',onResize);document.querySelectorAll('[data-huahua-ai-fit]').forEach(node=>node.removeAttribute('data-huahua-ai-fit'));generation++;finished=true;clearInterval(interval);clearInterval(cleanupInterval);observer.disconnect();clearPairs();legacyStyle.remove();closeDetail();};
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, {once:true}); else start();
})(globalThis);
