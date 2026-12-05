(() => {
  const core=globalThis.AssetUploadCore, $=id=>document.getElementById(id);
  if (!core || !$('tabAssetUpload')) return;
  const ui={url:$('assetUploadUrl'),folder:$('assetUploadFolder'),choose:$('assetUploadChoose'),open:$('assetUploadOpen'),scan:$('assetUploadScan'),start:$('assetUploadStart'),stop:$('assetUploadStop'),skip:$('assetUploadSkip'),list:$('assetUploadList'),summary:$('assetUploadSummary'),status:$('assetUploadStatus')};
  const checkpointKey='huahuaAssetUploadPendingV1';
  let allFiles=[], files=[], rows=[], activeTarget=null, tabId=null, busy=false, stopped=false;
  const status=text=>ui.status.textContent=text;
  function busyState(value) {
    busy=value;
    [ui.url,ui.folder,ui.choose,ui.open,ui.scan,ui.skip].forEach(el=>el.disabled=value);
    ui.list.querySelectorAll('select').forEach(el=>el.disabled=value);
    ui.start.disabled=value || !rows.some(r=>r.fileIndex>=0 && !['success','already','skipped'].includes(r.state));
    ui.stop.hidden=!value; ui.stop.disabled=false;
  }
  function invalidate() {rows=[];activeTarget=null;tabId=null;render();}
  function render() {
    ui.list.replaceChildren();
    const used=new Set(rows.filter(r=>r.fileIndex>=0).map(r=>r.fileIndex));
    ui.summary.textContent=`本地 ${files.length} 张 · 网站 ${rows.length} 项 · 已选择 ${rows.filter(r=>r.fileIndex>=0).length} 项 · 未使用图片 ${files.length-used.size} 张`;
    rows.forEach((row,index)=>{
      const box=document.createElement('div');box.className='asset-upload-row';
      const title=document.createElement('strong');title.textContent=`${index+1}. ${row.card.name}`;box.append(title);
      const note=document.createElement('div');note.className='asset-upload-note';
      note.textContent=[row.card.groupName!==row.card.name?row.card.groupName:'',row.card.busy?'生成中':row.card.hasImage?'已有图片':'无图片',row.message||row.reason].filter(Boolean).join(' · ');box.append(note);
      const select=document.createElement('select');select.setAttribute('aria-label',`为 ${row.card.name} 选择图片`);
      select.add(new Option('跳过 / 请选择对应图片','-1'));
      const preferred=new Map(row.candidates.map(c=>[c.index,c.score]));
      const order=[...preferred.keys(),...files.map((_,i)=>i).filter(i=>!preferred.has(i))];
      order.forEach(i=>select.add(new Option(`${files[i].webkitRelativePath||files[i].name}${preferred.has(i)?`（相似度 ${Math.round(preferred.get(i)*100)}%）`:''}`,String(i))));
      select.value=String(row.fileIndex);select.disabled=busy;
      select.addEventListener('change',()=>{row.fileIndex=Number(select.value);row.state='';row.message='手动选择';render();});box.append(select);ui.list.append(box);
    });
    busyState(busy);
  }
  async function tabs() {return chrome.tabs.query({url:['https://*.831xz.com/*','https://831xz.com/*']});}
  async function source() {
    const id=Number(new URLSearchParams(location.search).get('sourceTab'));
    if(id) {try{return await chrome.tabs.get(id);}catch{}}
    const all=await tabs();return all.find(t=>t.active)||all[0];
  }
  async function syncUrl() {
    if(busy) return;
    const tab=await source();
    if(busy) return;
    const url=core.target(tab?.url)?.url || '';
    if(ui.url.value!==url) {
      ui.url.value=url; invalidate();
      status(url?'已同步当前资产页面，请扫描匹配图片。':'当前不是资产管理页，请在左侧打开角色、道具、生物或场景管理。');
    }
  }
  document.querySelector('.tabs').addEventListener('click',event=>{
    const button=event.target.closest('button');if(!button)return;
    const upload=button.id==='tabAssetUpload';
    $('sectionAssetUpload').style.display=upload?'block':'none';
    if(upload){
      ['sectionEpisode','sectionScript','sectionAnalysis'].forEach(id=>$(id).style.display='none');
      document.querySelector('.path-card').style.display='none';
      syncUrl().catch(e=>status(e.message));
    }
    document.querySelectorAll('.tabs button').forEach(b=>{
      b.style.background=b===button?'#fff':'transparent';b.style.color=b===button?'#00b96b':'#666';
      b.style.fontWeight=b===button?'bold':'normal';b.style.boxShadow=b===button?'0 1px 3px rgba(0,0,0,.1)':'none';
    });
  }, true);
  ui.choose.addEventListener('click',()=>ui.folder.click());
  ui.folder.addEventListener('change',async()=>{
    allFiles=Array.from(ui.folder.files||[]).filter(f=>/\.(png|jpe?g|webp|gif|bmp|avif)$/i.test(f.name));
    files=core.selectFiles(allFiles,core.target(ui.url.value)?.type);
    $('assetUploadFolderName').textContent=files.length?`${files[0].webkitRelativePath.split('/')[0]} · ${files.length} 张图片`:'所选目录没有支持的图片';
    invalidate();status('文件夹已读取，正在自动扫描并匹配图片…');
    await scanAssets();
  });
  ui.url.addEventListener('input',invalidate);
  ui.skip.addEventListener('change',()=>{rows.forEach(r=>{if(r.state==='skipped'){r.state='';r.message='';}});render();});
  ui.open.addEventListener('click',()=>syncUrl().catch(e=>status(e.message)));
  async function action(operation,payload={}) {
    const result=await chrome.scripting.executeScript({target:{tabId},world:'MAIN',func:core.pageAction,args:[{operation,target:activeTarget,payload}]});
    const value=result?.[0]?.result;if(!value?.ok)throw new Error(value?.error||'网页连接中断，请返回目标网页重试');return value;
  }
  async function scanAssets(){
    if(busy)return;
    try{
      await syncUrl();
      if(!allFiles.length)throw new Error('请先选择本地图片文件夹。');
      const target=core.target(ui.url.value.trim());if(!target)throw new Error('请输入有效的 831 资产管理网址。');
      invalidate();busyState(true);status('正在读取完整资产列表和资产卡，请稍候…');
      const all=await tabs(), preferred=await source();
      const tab=core.target(preferred?.url)?.url===target.url?preferred:all.find(t=>core.target(t.url)?.url===target.url);
      if(!tab)throw new Error('请先点击“打开目标网页”，登录并等待网页加载完成。');
      tabId=tab.id;activeTarget=target;
      const result=await action('scan');files=core.selectFiles(allFiles,target.type);rows=core.plan(result.cards,files);
      status(`扫描完成：精确匹配 ${rows.filter(r=>r.fileIndex>=0&&r.candidates[0]?.score===1).length} 项；其余请核对下拉框中的图片名称。`);
    }catch(e){status(e.message);}finally{busyState(false);render();}
  }
  ui.scan.addEventListener('click',scanAssets);
  ui.stop.addEventListener('click',()=>{stopped=true;ui.stop.disabled=true;status('将在当前图片保存核验后停止。');});
  async function prepare(file) {
    if(!file.size || file.size>10*1024*1024)throw new Error('图片为空或超过网站 10MB 限制');
    const bitmap=await createImageBitmap(file).catch(()=>{throw new Error('文件不是可解码的图片');});bitmap.close();
    const bytes=new Uint8Array(await file.arrayBuffer());
    const hash=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes)),b=>b.toString(16).padStart(2,'0')).join('');
    const dataUrl=await new Promise((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(reader.result);reader.onerror=()=>reject(new Error('本地图片读取失败'));reader.readAsDataURL(file);});
    const ext=file.name.split('.').pop().toLowerCase();
    return {hash,base64:dataUrl.split(',')[1],filename:file.name,mime:file.type||({jpg:'image/jpeg',jpeg:'image/jpeg'}[ext]||'image/'+ext)};
  }
  ui.start.addEventListener('click',async()=>{
    if(busy || !activeTarget)return;
    await syncUrl();
    if(busy || !activeTarget)return;
    stopped=false;busyState(true);
    let completed=0,failed=0,skipped=0;
    const queue=rows.filter(r=>r.fileIndex>=0&&!['success','already','skipped'].includes(r.state));
    try{
      for(const [index,row] of queue.entries()){
        if(stopped)break;
        status(`正在上传 ${index+1}/${queue.length}：${row.card.name}`);
        try{
          const prepared=await prepare(files[row.fileIndex]);
          const payload={...prepared,id:row.card.id,groupId:row.card.groupId,name:row.card.name,skipExisting:ui.skip.checked};
          const key=`${activeTarget.url}|${row.card.id}|${prepared.hash}`;
          let pending=(await chrome.storage.local.get(checkpointKey))[checkpointKey]||{};
          let uploaded=pending[key]?{state:'uploaded',url:pending[key]}:await action('upload',payload);
          if(uploaded.state==='uploaded'){
            // Save the remote URL before binding, so a failed save does not upload the binary twice.
            pending[key]=uploaded.url;await chrome.storage.local.set({[checkpointKey]:pending});
            const {base64,...small}=payload;
            uploaded=await action('commit',{...small,url:uploaded.url});
          }
          row.state=uploaded.state;row.message=uploaded.state==='skipped'?'已跳过已有图片':uploaded.state==='already'?'已上传，跳过重复':'上传成功，已回读确认';
          uploaded.state==='skipped'?skipped++:completed++;
          pending=(await chrome.storage.local.get(checkpointKey))[checkpointKey]||{};delete pending[key];await chrome.storage.local.set({[checkpointKey]:pending});
        }catch(e){row.state='failed';row.message='失败：'+e.message;failed++;}
        render();
      }
      status(`${stopped?'已停止':'队列完成'}：成功 ${completed}，跳过 ${skipped}，失败 ${failed}。${failed?'点击上传可重试失败项。':''}请刷新网站查看最新图片。`);
    }finally{busyState(false);render();}
  });
  setInterval(()=>syncUrl().catch(()=>{}),1000);
  syncUrl().catch(()=>{});
})();
