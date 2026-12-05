/* 831 October 2026 script analysis contract. Inject pageAction in MAIN world. */
(function(root) {
  async function pageAction({operation, payload = {}}) {
    const match = location.pathname.match(/^\/video-generation\/(\d+)\/script-info\/?$/);
    const projectId = match?.[1];
    if (!projectId || (payload.creationId && String(payload.creationId) !== projectId)) throw new Error('页面或项目已切换，请回到原剧本信息页重新扫描。');
    let token = localStorage.getItem('token') || '';
    try { if(token.startsWith('"')) token=JSON.parse(token); if(!token) token=JSON.parse(localStorage.getItem('user')||'{}').token||''; } catch (_) {}
    if (!token) throw new Error('请先登录831。');
    const api = async (path, body) => {
      if (location.pathname.replace(/\/$/, '') !== '/video-generation/'+projectId+'/script-info') throw new Error('页面已切换，已停止分析。');
      const controller = new AbortController(), timer = setTimeout(()=>controller.abort(), 90000);
      try {
        const response=await fetch('/api'+path,{method:body?'POST':'GET',credentials:'include',cache:'no-store',signal:controller.signal,
          headers:{Authorization:'Bearer '+token,...(body?{'Content-Type':'application/json'}:{})},body:body?JSON.stringify(body):undefined});
        const result=await response.json();
        if(!response.ok || Number(result.code)!==0) throw new Error(result.msg||'831接口请求失败');
        return result.data;
      } finally {clearTimeout(timer);}
    };
    const listOf = value => {if(Array.isArray(value)) return value; if(Array.isArray(value?.list))return value.list; throw new Error('章节列表格式已变化，已停止操作。');};
    const chapters = async () => listOf(await api('/chapter/getAll?creationId='+projectId+'&sortType=asc')).map((c,index)=>{
      if(c.creationId!=null && String(c.creationId)!==projectId)throw new Error('章节归属不一致');
      if(c.id==null)throw new Error('章节编号缺失');
      const states={0:['waiting','等待分析'],1:['running','分析中'],2:['success','分析成功'],3:['failed','分析失败'],4:['queued','排队中']};
      const info=states[Number(c.analysisStatus)]||['unknown','状态未知'];
      return {id:c.id,index,title:c.name||'未命名章节',wordCount:Number(c.wordCount)||0,state:info[0],status:info[1]};
    });
    if(operation==='status')return {creationId:projectId,chapters:await chapters()};
    if(operation==='scan') {
      const visible=e=>{const s=getComputedStyle(e);return !e.closest('[hidden]')&&s.display!=='none'&&s.visibility!=='hidden'&&e.getClientRects().length>0;};
      const normalize=s=>String(s||'').replace(/\s+/g,' ').trim();
      const leaves=Array.from(document.querySelectorAll('span,div')).filter(e=>!e.children.length&&visible(e)).map(e=>normalize(e.textContent));
      const selections=Array.from(document.querySelectorAll('.n-base-selection')).filter(visible).map(e=>normalize(e.textContent));
      const [rows,prompts,models,suppliers]=await Promise.all([chapters(),api('/modelDetail/getAll?type=4'),api('/model/queryByType'),api('/supplierModelPrice/queryByType?type=3')]);
      const promptMatches=listOf(prompts).filter(p=>p.id&&leaves.includes(normalize(p.title)));
      const modelMatches=listOf(models?.[3]||[]).filter(m=>selections.includes(normalize(m.name)));
      const model=modelMatches.length===1?modelMatches[0]:null;
      const supplierMatches=listOf(suppliers).filter(s=>String(s.modelId)===String(model?.id)).filter(s=>{
        let prices=[];try{prices=typeof s.priceList==='string'?JSON.parse(s.priceList):s.priceList||[];}catch(_){}
        return prices.some(p=>p.name==='提取人设'&&selections.includes(normalize(s.supplierName+'/'+p.name+' ---- ¥ '+p.price)));
      });
      const prompt=promptMatches.length===1?promptMatches[0]:null;
      const supplier=supplierMatches.length===1?supplierMatches[0]:null;
      return {url:location.href,creationId:projectId,chapters:rows,promptId:prompt?.id,modelId:model?.id,supplierId:supplier?.supplierId,
        promptReady:!!(prompt?.id&&model?.id&&supplier?.supplierId),promptTitle:prompt?.title||'',modelTitle:model?.name||'',supplierTitle:supplier?.supplierName||''};
    }
    if(operation==='startBatch') {
      if(!payload.promptId||!payload.modelId||!payload.supplierId)throw new Error('请先在网页选择提示词、文本模型和供应商，再重新扫描。');
      const ids=Array.from(new Set((payload.chapters||[]).map(c=>String(c.id))));
      if(!ids.length||ids.length>5)throw new Error('每批只能分析1至5章。');
      const latest=await chapters();
      const selected=ids.map(id=>latest.find(c=>String(c.id)===id));
      if(selected.some(c=>!c))throw new Error('章节已删除或不属于当前项目，请重新扫描。');
      const eligible=selected.filter(c=>['waiting','failed'].includes(c.state)&&c.wordCount>0);
      const active=latest.filter(c=>['running','queued'].includes(c.state));
      if(active.length+eligible.length>5)throw new Error('当前仍有章节排队或分析中，请等待这一批完成。');
      if(eligible.length)await api('/ai/chapter/batchExtractMaterial',{chapterIds:eligible.map(c=>c.id),modelDetailId:payload.promptId,modelId:payload.modelId,supplierId:payload.supplierId});
      return {submitted:eligible.map(c=>String(c.id))};
    }
    throw new Error('未知分析操作');
  }
  async function runBatches({scan,call,mode='all',cancelled=()=>false,onUpdate=()=>{},sleep=ms=>new Promise(r=>setTimeout(r,ms)),now=Date.now,timeout=30*60*1000}) {
    const key=c=>String(c.id), active=c=>['running','queued'].includes(c.state);
    let targets=scan.chapters.filter(c=>c.state!=='success'&&c.wordCount>0);
    if(mode==='next-five')targets=targets.slice(0,5);
    const failures=[];let submitted=0;
    for(let offset=0;offset<targets.length&&!cancelled();offset+=5) {
      const batch=targets.slice(offset,offset+5),started=now();
      let status=await call('status',scan);onUpdate(status);
      // Adopt any already-running work; never submit a new batch alongside it.
      while(status.chapters.some(active)) {
        if(cancelled())return {submitted,failures,cancelled:true};
        if(now()-started>timeout)throw new Error('已有章节长时间未完成，已停止新增提交；请检查网站状态。');
        await sleep(1500);status=await call('status',scan);onUpdate(status);
      }
      const fresh=batch.map(c=>status.chapters.find(x=>key(x)===key(c)));
      if(fresh.some(c=>!c))throw new Error('章节列表发生变化，已停止。');
      if(fresh.some(c=>c.state==='unknown'))throw new Error('章节状态未知，已停止。');
      const todo=fresh.filter(c=>c.state!=='success');
      if(!todo.length)continue;
      if(cancelled())break;
      const result=await call('startBatch',{...scan,chapters:todo});submitted+=result.submitted.length;
      const pending=new Set(result.submitted),observedActive=new Set();const submittedAt=now();
      while(pending.size) {
        if(now()-submittedAt>timeout)throw new Error('当前批次超时，已停止新增提交；不会自动重复分析。');
        await sleep(1500);status=await call('status',scan);onUpdate(status);
        for(const id of [...pending]) {
          const item=status.chapters.find(c=>key(c)===id);
          if(!item)throw new Error('章节已移除，已停止。');
          if(active(item))observedActive.add(id);
          if(item.state==='success')pending.delete(id);
          else if(item.state==='failed'&&(observedActive.has(id)||now()-submittedAt>15000)){failures.push(item.title);pending.delete(id);}
          else if(item.state==='waiting'&&now()-submittedAt>60000)throw new Error('提交尚未反映到网页，已停止以避免重复收费。');
        }
      }
    }
    return {submitted,failures,cancelled:cancelled()};
  }
  const api={pageAction,runBatches};if(typeof module!=='undefined')module.exports=api;else root.HuahuaAnalysis=api;
})(globalThis);
