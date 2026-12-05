(() => {
  'use strict';
  const $ = id => document.getElementById(id), core = globalThis.HuahuaSegments;
  let scan = null, tabId = null, busy = false, stop = false, fieldsReady = false, promptVersion = 0;
  const selectedIds = new Set();
  const inScope = () => (scan?.chapters || []).filter(c=>selectedIds.has(String(c.id)));
  const status = text => $('segmentStatus').textContent = text;
  const selected = () => ({ promptId: $('segmentPrompt').value, modelId: $('segmentModel').value, supplierId: $('segmentSupplier').value });
  function controls() {
    const ready = scan && fieldsReady && Object.values(selected()).every(Boolean);
    for (const id of ['scanSegments','segmentPrompt','segmentModel','segmentSupplier','segmentSelectAll','segmentDeselectAll','segmentRangeStart','segmentRangeEnd','segmentSelectRange']) $(id).disabled = busy;
    for (const input of $('segmentFields').querySelectorAll('textarea')) input.disabled = busy;
    $('startSegments').disabled = busy || !ready || !inScope().some(c => ['waiting','failed','running'].includes(c.state));
    $('restartAllSegments').disabled = busy || !ready || !inScope().some(c => ['waiting','failed','success'].includes(c.state));
    $('segmentSelectionSummary').textContent='已选择 '+inScope().length+' / '+(scan?.chapters.length||0)+' 章；仅处理勾选章节';
    for(const input of $('segmentList').querySelectorAll('input'))input.disabled=busy;
    $('stopSegments').hidden = !busy;
  }
  function render(value) {
    if (scan) scan.chapters = value.chapters;
    const rows = value.chapters;
    $('segmentSummary').textContent = `共 ${rows.length} 章；分镜完成 ${rows.filter(c=>c.state==='success').length}，运行中 ${rows.filter(c=>c.state==='running').length}，待分析 ${rows.filter(c=>c.state==='waiting').length}，失败 ${rows.filter(c=>c.state==='failed').length}，不可分析 ${rows.filter(c=>['blocked','unknown'].includes(c.state)).length}。`;
    $('segmentList').replaceChildren(); $('segmentList').hidden = !rows.length;
    for (const chapter of rows) {
      const row = document.createElement('div'); row.className = 'segment-row ' + chapter.state;
      const checkbox=document.createElement('input');checkbox.type='checkbox';checkbox.checked=selectedIds.has(String(chapter.id));checkbox.style.marginRight='6px';checkbox.setAttribute('aria-label','选择'+chapter.title);checkbox.onchange=()=>{if(checkbox.checked)selectedIds.add(String(chapter.id));else selectedIds.delete(String(chapter.id));controls();};row.append(checkbox,document.createTextNode(chapter.title + ' · ' + chapter.status)); $('segmentList').append(row);
    }
    controls();
  }
  function options(id, rows, label, previous = '') {
    const select = $(id); select.replaceChildren(new Option('请选择', ''));
    for (const row of rows) select.add(new Option(label(row), String(row.id)));
    select.value = previous;
    if (!select.value) select.value = '';
  }
  function suppliers() {
    const previous = $('segmentSupplier').value;
    const rows = (scan?.suppliers || []).filter(s => String(s.modelId) === $('segmentModel').value).flatMap(s => {
      let prices; try { prices = typeof s.priceList === 'string' ? JSON.parse(s.priceList) : s.priceList; } catch (_) { return []; }
      const price = (prices || []).find(p => p.name === '分镜');
      return price ? [{ id:s.supplierId, label:`${s.supplierName} / ${price.name} — ¥ ${price.price}` }] : [];
    });
    options('segmentSupplier', rows, r=>r.label, previous); controls();
  }
  async function call(operation, payload = {}) {
    const tab = await chrome.tabs.get(tabId);
    if (!scan || tab.url?.replace(/\/$/,'') !== scan.url.replace(/\/$/,'')) throw Error('当前页面已切换，请回到原作品片段管理页重新识别。');
    const results = await chrome.scripting.executeScript({ target: { tabId }, world: 'MAIN', func: core.pageAction, args: [{ operation, payload: { ...payload, creationId: scan.creationId } }] });
    if (!results?.[0]?.result) throw Error('无法连接片段管理页。');
    return results[0].result;
  }
  async function prompt() {
    const version = ++promptVersion;
    fieldsReady = false; $('segmentFields').replaceChildren(); controls();
    if (!$('segmentPrompt').value) return;
    try {
      const result = await call('prompt', { promptId:$('segmentPrompt').value });
      if (version !== promptVersion) return;
      for (const field of result.fields) {
        const label = document.createElement('label'); label.className='script-label'; label.textContent=field.name || field.sign || '提示词参数';
        const input = document.createElement('textarea'); input.className='script-input'; input.rows=3;
        input.value=field.content || ''; input.dataset.field=JSON.stringify({ id:field.id,sign:field.sign });
        input.required=Boolean(field.required); input.maxLength=5000;
        label.append(input); $('segmentFields').append(label);
      }
      fieldsReady = true; status('请确认分镜提示词参数、文本模型和供应商，然后开始批量分析。');
    } catch(e) { if (version === promptVersion) status(e.message); }
    finally { if (version === promptVersion) controls(); }
  }
  async function connect() {
    if (busy) return;
    busy=true; controls();
    const previous = selected(), oldProject = scan?.creationId;
    try {
      const source = Number(new URLSearchParams(location.search).get('sourceTab'));
      let tab;
      if (source) tab = await chrome.tabs.get(source);
      else { const tabs = await chrome.tabs.query({url:['https://*.831xz.com/*','https://831xz.com/*']}); tab=tabs.find(t=>t.active) || (tabs.length===1 ? tabs[0] : null); }
      const match = tab?.url?.match(/^https:\/\/(?:[\w-]+\.)?831xz\.com\/video-generation\/(\d+)\/clip-manage\/?(?:[?#].*)?$/);
      if (!match) throw Error('请在左侧打开目标作品的“片段管理”页面，再点击识别全部章节。');
      scan={url:tab.url,creationId:match[1],chapters:[]}; tabId=tab.id;
      scan=await call('scan');
      const keep = String(oldProject) === String(scan.creationId);
      if(!keep){selectedIds.clear();scan.chapters.forEach(c=>selectedIds.add(String(c.id)));}else{const valid=new Set(scan.chapters.map(c=>String(c.id)));for(const id of selectedIds)if(!valid.has(id))selectedIds.delete(id);}
      options('segmentPrompt',scan.prompts,r=>r.title,keep?previous.promptId:'');
      options('segmentModel',scan.models,r=>r.name,keep?previous.modelId:'');
      if (!keep) $('segmentSupplier').value='';
      suppliers(); render(scan); await prompt();
      status('已按接口读取全部 '+scan.chapters.length+' 章。请在本面板选择分镜提示词、文本模型和供应商。');
    } catch(e) { scan=null;fieldsReady=false;status(e.message); }
    finally { busy=false; controls(); }
  }
  $('tabAnalysis').addEventListener('click', () => {
    for (const id of ['sectionEpisode','sectionScript','sectionAssetUpload']) $(id).style.display='none';
    $('sectionAnalysis').style.display='block'; document.querySelector('.path-card').style.display='none';
    if (!busy) connect();
  });
  $('segmentSelectAll').addEventListener('click',()=>{if(busy)return;scan?.chapters.forEach(c=>selectedIds.add(String(c.id)));if(scan)render(scan);});
  $('segmentDeselectAll').addEventListener('click',()=>{if(busy)return;selectedIds.clear();if(scan)render(scan);});
  $('segmentSelectRange').addEventListener('click',()=>{
    if(busy||!scan)return;
    const start=Number($('segmentRangeStart').value)||1,end=Number($('segmentRangeEnd').value)||start;
    if(!Number.isInteger(start)||!Number.isInteger(end)||start<1||end<1){status('章节号必须为正整数');return;}
    if(start>end){status('起始章节号不能大于结束章节号');return;}
    selectedIds.clear();for(const chapter of scan.chapters){const number=extractMainChapterNumber(chapter.title);if(number>=start&&number<=end)selectedIds.add(String(chapter.id));}
    render(scan);status(`已选择 ${selectedIds.size} 个章节（第${start}章 ~ 第${end}章）`);
  });
  $('scanSegments').addEventListener('click',connect);
  $('segmentPrompt').addEventListener('change',prompt);
  $('segmentModel').addEventListener('change',suppliers);
  $('segmentSupplier').addEventListener('change',controls);
  $('stopSegments').addEventListener('click',()=>{stop=true;status('当前章完成后停止，不再提交下一章。');});
  async function run(force) {
    if (busy || !scan || !fieldsReady || !Object.values(selected()).every(Boolean)) return;
    if (document.querySelector('#cancelScriptUpload')?.hidden === false) return;
    if(!inScope().length){status('请先选择需要分析的章节');return;}
    const scopeIds=new Set(inScope().map(c=>String(c.id)));
    busy=true;stop=false;controls();
    try {
      for (const input of $('segmentFields').querySelectorAll('textarea')) {
        if ((input.required && !input.value.trim()) || input.value.length > 5000) throw Error('请填写必填提示词参数，每项最多 5000 字。');
      }
      if (force && !await confirmRestartAll(tabId,scopeIds.size)) {status('已取消重新分析。');return;}
      const latest = await call('status'); render(latest);
      const session = {creationId:scan.creationId,chapters:scan.chapters.filter(c=>scopeIds.has(String(c.id))).map(c=>({...c}))};
      const settings={...selected(),modelFields:[...$('segmentFields').querySelectorAll('textarea')].map(input=>({...JSON.parse(input.dataset.field),content:input.value}))};
      status('正在依次分析已选 '+session.chapters.length+' 章；区间外不提交，已完成跳过，失败保留明细。');
      const scopedCall=async(operation,payload)=>{if(operation==='start'&&!scopeIds.has(String(payload.chapterId)))throw Error('章节不在所选范围内');const value=await call(operation,payload);if(operation==='status'){render(value);return {...value,chapters:value.chapters.filter(c=>scopeIds.has(String(c.id)))};}return value;};
      const result=await core.runAll({scan:session,settings,call:scopedCall,force,cancelled:()=>stop});
      status(`${result.cancelled?'已停止':'本轮结束'}：提交 ${result.submitted} 章，完成 ${result.completed} 章。${result.pending.length ? `尚有 ${result.pending.length} 章未完成：\n${result.pending.join('\n')}` : '所选章节分镜分析完成。'}`);
    } catch(e) {status('已停止：'+e.message+' 未自动重复提交，请重新识别后核对状态。');}
    finally {busy=false;controls();}
  }
  $('startSegments').addEventListener('click',()=>run(false));
  $('restartAllSegments').addEventListener('click',()=>run(true));
  controls();
  async function confirmRestartAll(tabId,count) {
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      args:[count],
      func: (count) => new Promise((resolve) => {
        document.querySelector("#huahua-restart-confirm")?.remove();
        const overlay = document.createElement("div");
        overlay.id = "huahua-restart-confirm";
        Object.assign(overlay.style, {
          position: "fixed", inset: "0", zIndex: "2147483647", display: "flex",
          alignItems: "center", justifyContent: "center", background: "rgba(20, 28, 24, .46)"
        });
        const dialog = document.createElement("div");
        Object.assign(dialog.style, {
          width: "min(440px, calc(100vw - 48px))", padding: "24px", borderRadius: "14px",
          background: "#fff", boxShadow: "0 18px 60px rgba(0,0,0,.28)", color: "#202820",
          fontFamily: "Microsoft YaHei UI, Microsoft YaHei, sans-serif"
        });
        dialog.innerHTML = `<div style="font-size:18px;font-weight:700;margin-bottom:12px">是否重新分析所选 ${count} 章？</div>
          <div style="font-size:14px;line-height:1.75;color:#526057">仅所选章节会重新分析一次，区间外章节不提交，可能重新产生耗时和费用。只有确认后才会继续操作。</div>`;
        const actions = document.createElement("div");
        Object.assign(actions.style, { display: "flex", justifyContent: "flex-end", gap: "12px", marginTop: "22px" });
        const cancel = document.createElement("button");
        cancel.textContent = "取消";
        const confirm = document.createElement("button");
        confirm.textContent = "确认重新分析";
        for (const button of [cancel, confirm]) Object.assign(button.style, {
          minWidth: "108px", height: "38px", padding: "0 18px", borderRadius: "8px",
          border: "1px solid #d8dfda", cursor: "pointer", fontSize: "14px", fontWeight: "600"
        });
        Object.assign(cancel.style, { background: "#fff", color: "#4f5c54" });
        Object.assign(confirm.style, { background: "#12a66a", borderColor: "#12a66a", color: "#fff" });
        actions.append(cancel, confirm);
        dialog.append(actions);
        overlay.append(dialog);
        document.body.append(overlay);
        const finish = (answer) => {
          document.removeEventListener("keydown", onKey);
          overlay.remove();
          resolve(answer);
        };
        const onKey = (event) => { if (event.key === "Escape") finish(false); };
        cancel.addEventListener("click", () => finish(false), { once: true });
        confirm.addEventListener("click", () => finish(true), { once: true });
        overlay.addEventListener("click", (event) => { if (event.target === overlay) finish(false); });
        document.addEventListener("keydown", onKey);
        cancel.focus();
      })
    });
    return results?.[0]?.result === true;
  }

})();
