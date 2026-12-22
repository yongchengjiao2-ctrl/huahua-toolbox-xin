// UI-06：自旧后台 apps/webmaster-admin/ai-preferences.js 原样迁入
(() => {
  'use strict';
  const admin = '/api/v1/cut/admin/';
  const marker = '\n\n【追加要求】\n';
  const sameFeature = (s,id) => (s.featureId || 'cut.copywrite') === id;
  const key = s => s.id || s.skillId;
  const paths = {
    undo:'M9 14 4 9l5-5M4 9h10a6 6 0 1 1 0 12h-3',
    restore:'M3 4v6h6M3 10a9 9 0 1 1 2 8',
    save:'M5 3h11l5 5v13H3V3zM8 3v6h8V3M8 21v-7h8v7',
    back:'M20 12H4m7-7-7 7 7 7',
    users:'M15 21v-2a5 5 0 0 0-5-5H7a5 5 0 0 0-5 5v2M8 10a4 4 0 1 0 0-8 4 4 0 1 0 0 8M17 3a4 4 0 0 1 0 7m1 5q4 1 4 6'
  };
  function icon(id) {
    return `<svg aria-hidden="true" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[id]}"/></svg>`;
  }
  let current;
  function returnToModels(detail) {
    window.dispatchEvent(new CustomEvent('hh:models',{detail}));
  }
  window.addEventListener('beforeunload',e=>{
    if(current?.dirty){ e.preventDefault(); e.returnValue=''; }
  });

  window.addEventListener('hh:preferences',async event=>{
    const root=document.getElementById('aiPreferences');
    const bridge=window.hhAI;
    if(!root || !bridge) return;
    const {api,state}=bridge;
    const detail=event.detail||{};
    const initial={featureId:detail.featureId||'',routeId:detail.routeId||'',skillId:detail.skillId||''};
    if(current && current.owner===state.token && current.root===root && root.contains(current.panel)){
      if(current.saving || (current.dirty && !confirm('放弃当前未保存的提示词修改？')))return;
    }
    current?.dispose();
    const page=current={root,owner:state.token,dirty:false,saving:false,dispose(){}};
    const active=()=>current===page && page.owner===state.token && root.isConnected;
    const panel=page.panel=document.createElement('section');
    panel.className='hpp';
    panel.setAttribute('aria-label','提示词偏好');
    root.replaceChildren(panel);
    panel.innerHTML=`
      <div class="hpp-top">
        <button data-el="back" title="返回模型选择" aria-label="返回模型选择" class="hpp-icon">${icon('back')}</button>
        <label>所属功能<select data-el="feature"></select></label>
        <label>提示词模板<select data-el="skill"></select></label>
        <div class="hpp-buttons">
          <button class="hpp-icon" data-el="undo" title="撤销修改" aria-label="撤销修改" disabled>${icon('undo')}</button>
          <button class="hpp-icon" data-el="restore" title="恢复平台模板" aria-label="恢复平台模板" disabled>${icon('restore')}</button>
          <button class="hpp-save" data-el="save" title="保存草稿" aria-label="保存草稿" disabled>${icon('save')}保存草稿</button>
        </div>
      </div>
      <div data-el="empty" class="hpp-empty" role="status">正在读取功能和 Skill…</div>
      <div data-el="content" hidden>
        <div class="hpp-summary">
          <div><div class="hpp-info"><h3 data-el="name"></h3><span data-el="version"></span>
          <span data-el="usage">${icon('users')}<span></span></span></div>
          <p data-el="description"></p></div>
          <div class="hpp-segment" aria-label="编辑方式" role="group">
            <button data-mode="base">平台模板</button><button data-mode="append">追加要求</button><button data-mode="custom">自定义</button>
          </div>
        </div>
        <div class="hpp-columns">
          <div class="hpp-left">
            <div class="hpp-heading"><h4 data-el="title"></h4><small data-el="count"></small></div>
            <p data-el="hint"></p>
            <div class="hpp-editor">
              <div class="hpp-gutter" aria-hidden="true"><div data-el="lines"></div></div>
              <textarea autocomplete="off" spellcheck="false" data-el="editor" aria-label="提示词正文"></textarea>
            </div>
          </div>
          <aside class="hpp-right">
            <div class="hpp-tabs" role="group" aria-label="提示词预览">
              <button data-tab="platform">平台基线</button><button data-tab="output">输出要求</button><button data-tab="final">最终内容</button>
            </div>
            <p data-el="source"></p>
            <pre data-el="preview" tabindex="0"></pre>
          </aside>
        </div>
      </div>
      <div class="hpp-footer">

        <span data-el="status" role="status" aria-live="polite"></span>
      </div>`;
    const $=id=>panel.querySelector('[data-el="'+id+'"]');
    const modes=[...panel.querySelectorAll('[data-mode]')];
    const tabs=[...panel.querySelectorAll('[data-tab]')];
    panel.querySelectorAll('button').forEach(b=>b.type='button');
    const [feature,skill,editor]=['feature','skill','editor'].map($);
    const status=(text,error=false)=>{
      $('status').textContent=text;
      $('status').classList.toggle('hpp-error',error);
    };
    let plans,usage,selected,baseline,featureId=initial.featureId,routeId=initial.routeId,skillId=initial.skillId;
    let seq=0,mode,tab='platform',base,extra,custom,vars,prefix;
    function locks() {
      feature.disabled=page.saving||!feature.options.length;
      skill.disabled=page.saving||!skill.options.length||!selected;
      $('back').disabled=page.saving;
      $('undo').disabled=page.saving||!page.dirty;
      $('restore').disabled=page.saving||!baseline?.template||body()===baseline.template;
      editor.readOnly=mode==='base'||page.saving;
      for(const b of modes)b.disabled=page.saving;
    }
    function body(){
      if(mode==='custom')return custom;
      if(mode==='append' && extra.trim())return base+marker+extra;
      return base;
    }
    function discard(){
      return !page.saving && (!page.dirty||confirm('放弃当前未保存的提示词修改？'));
    }
    $('back').onclick=()=>{
      if(!discard())return;
      page.dirty=false;
      returnToModels({featureId,routeId,skillId});
    };
    // The hidden text uses the editor's wrapping metrics. Only the line
    // number is visible, including for blank lines and wrapped paragraphs.
    function numberLines(){
      if(!active()||!editor.clientWidth)return;
      const lines=$('lines'),fragment=document.createDocumentFragment();
      lines.style.width=editor.clientWidth+'px';
      for(const [i,text] of editor.value.split('\n').entries()){
        const line=document.createElement('div');
        line.dataset.number=i+1;
        line.textContent=text||'\u200b';
        fragment.append(line);
      }
      lines.replaceChildren(fragment);
      editor.onscroll();
    }
    editor.onscroll=()=>{$('lines').style.transform='translateY('+-editor.scrollTop+'px)'};
    const observer=new ResizeObserver(numberLines);
    observer.observe(editor);
    page.dispose=()=>observer.disconnect();

    function expand(text){
      return text.replace(/\{\{([\p{L}_][\p{L}0-9_]{0,63})\}\}/gu,(token,name)=>vars.get(name)??token);
    }
    function requirements(){
      if(baseline.tools||baseline.format||baseline.suffix){
        return [baseline.suffix?.trim(), baseline.tools&&JSON.stringify(baseline.tools,null,2),
          baseline.format&&JSON.stringify(baseline.format,null,2)].filter(Boolean).join('\n\n');
      }
      return ({
        'cut.tts':'配音接口返回 WAV 音频。提示词作为 instructions，朗读内容由工程提供。',
        'cut.asr':'转写接口返回 verbose_json，申请段落和词级时间戳。提示词作为 prompt。',
        'cut.sfx.text':'输出一条 WAV 音轨。生成时会在提示词后拼接工程脚本。',
        'cut.title':'返回非空标题文本。','cut.translate':'返回非空译文。'
      })[featureId]||'此功能暂未提供可预览的输出要求。';
    }
    function preview(){
      for(const b of tabs)b.setAttribute('aria-pressed',String(b.dataset.tab===tab));
      let source,text;
      if(tab==='platform'){
        source=baseline.template?'内置模板原文':'自建模板 · 无内置平台基线';
        text=baseline.template||'此 Skill 由管理员创建。可在「最终内容」查看引用规则和提示词。';
      }else if(tab==='output'){
        source=baseline.protocol?'接口协议 · '+baseline.protocol:'按功能显示输出要求，具体协议以绑定接口为准。';
        text=requirements();
      }else{
        source=(baseline.bound?'步骤 · '+baseline.stepId:'当前模板未绑定此步骤')+' · 已展开规则和变量';
        text=[...prefix,expand(body()),baseline.stepPrompt].filter(Boolean).join('\n\n')+(baseline.suffix||'');
      }
      $('source').textContent=source;
      $('preview').textContent=text;
    }
    function refresh(){
      const value=body();
      page.dirty=value!==selected.prompt;
      const size=Array.from(value).length;
      const error=!value.trim()?'正文不能为空':size>8000?'合并后正文超过 8000 字':
        /\{\{[\p{L}_][\p{L}0-9_]{0,63}\}\}/u.test(expand(value))?'正文含未绑定变量，发布前请先补齐。':'';
      $('count').textContent=size.toLocaleString('zh-CN')+' / 8,000 字';
      locks();
      $('save').disabled=page.saving||!page.dirty||!value.trim()||size>8000;
      status(error||(page.dirty?'尚未保存 · 保存草稿后需单独发布。':'发布后对新任务生效。'),!!error);
      preview();
      numberLines();
    }
    function show(next){
      if(next==='custom' && mode!=='custom')custom=body();
      mode=next;
      for(const b of modes)b.setAttribute('aria-pressed',String(b.dataset.mode===mode));
      $('title').textContent=mode==='append'?'追加要求':mode==='custom'?'自定义提示词':baseline.template?'当前平台模板':'当前模板';
      $('hint').textContent=mode==='append'?'保存时自动合并原正文。':
        mode==='custom'?'可修改完整正文。引用的内部规则会保留。':
        baseline.template?'选择追加或自定义后可编辑。':'以当前已保存的正文为基础，未提供平台原文。';
      editor.value=mode==='custom'?custom:mode==='append'?extra:base;
      editor.placeholder=mode==='append'?'输入需要补充的要求…':'输入提示词正文…';
      editor.scrollTop=0;
      refresh();
    }
    function reset(){
      const original=selected.prompt;
      const pos=original.indexOf(marker);
      extra=pos>0?original.slice(pos+marker.length):'';
      base=pos>0?original.slice(0,pos):original;
      custom=original;
      mode='custom';
      modes[0].textContent=baseline.template?'平台模板':'已存模板';
      show(extra?'append':baseline.template&&original!==baseline.template?'custom':'base');
    }
    for(const b of modes)b.onclick=()=>{
      const next=b.dataset.mode;
      if(mode===next || page.saving)return;
      if(next==='base'&&page.dirty&&!discard())return;
      if(next==='append'){
        const text=body(),at=text.indexOf(marker);
        base=at>0?text.slice(0,at):text;
        extra=at>0?text.slice(at+marker.length):'';
      }
      if(next==='base'){base=baseline.template||selected.prompt;extra=''}
      if(next!=='base')tab='final';
      show(next);
    };
    editor.oninput=()=>{
      if(mode==='append')extra=editor.value;
      if(mode==='custom')custom=editor.value;
      refresh();
    };
    for(const b of tabs)b.onclick=()=>{tab=b.dataset.tab;preview();$('preview').scrollTop=0};
    $('undo').onclick=reset;
    $('restore').onclick=()=>{
      base=baseline.template;extra='';tab='platform';show('base');
      status('已载入平台原文，保存草稿后才会保留。');
    };

    function empty(message,retry){
      $('content').hidden=true;
      $('empty').hidden=false;
      $('empty').textContent=message;
      if(retry){
        const b=document.createElement('button');
        b.innerHTML=icon('restore');b.title='重新读取';b.setAttribute('aria-label','重新读取');b.type='button';b.onclick=retry;$('empty').append(b);
      }
      status('');
    }
    function stats(id){
      return usage?.items?.find(v=>v.featureId===featureId&&v.skillId===id);
    }
    async function loadSkill(id){
      const ticket=++seq;
      page.dirty=false;
      selected=plans.skills.find(s=>sameFeature(s,featureId)&&key(s)===id);
      skillId=selected?key(selected):'';
      skill.value=skillId;
      baseline=null;
      locks();
      if(!selected){
        empty('此功能还没有可编辑的 Skill。请返回模型选择，创建专属 Skill 后再编辑提示词。');
        return;
      }
      const item=selected;
      empty('正在读取平台模板与输出要求…');
      try{
        const query=new URLSearchParams({baseline:skillId,featureId,routeId});
        const data=await api(admin+'edit-skills?'+query);
        if(!active()||ticket!==seq)return;
        if(data.rev!==plans.rev)throw Error('模板已经更新，请重新读取。');
        if(!data.steps?.length||data.steps.at(-1).id!==skillId||!data.steps.every(v=>sameFeature(v,featureId))){
          throw Error('未能确认模板及引用规则所属功能。');
        }
        baseline=data;
        prefix=data.steps.slice(0,-1).map(v=>v.prompt);
        vars=new Map(data.steps.flatMap(v=>Object.entries(v.variables||{})));
        $('name').textContent=item.name;
        $('version').textContent='草稿 v'+item.version+(item.enabled?'':' · 停用');
        const record=stats(id);
        $('usage').lastChild.textContent=usage?(record?.users||0)+' 人使用 · '+(record?.calls||0)+' 次':'统计不可用';
        $('description').textContent=item.summary||feature.selectedOptions[0].textContent+' · '+item.category;
        $('empty').hidden=true;
        $('content').hidden=false;
        tab=baseline.template?'platform':'final';
        reset();
      }catch(e){
        if(active()&&ticket===seq)empty(e.message,()=>open({featureId,skillId,routeId}));
      }
    }
    function populate(preferred){
      feature.value=featureId;
      const items=plans.skills.filter(s=>sameFeature(s,featureId));
      skill.replaceChildren();
      for(const s of items){
        const count=usage?' · '+(stats(key(s))?.users||0)+' 人':'';
        skill.add(new Option(s.name+count+(s.enabled?'':' · 停用'),key(s)));
      }
      if(!items.length)skill.add(new Option('暂无模板',''));
      const match=items.find(s=>key(s)===preferred)||items.find(s=>s.serviceIds?.includes(routeId))||
        items.find(s=>s.enabled)||items[0];
      return loadSkill(match?key(match):'');
    }
    feature.onchange=()=>{
      if(!discard()){feature.value=featureId;return}
      featureId=feature.value;
      routeId=featureId===initial.featureId?initial.routeId:'';
      populate(featureId===initial.featureId?initial.skillId:'');
    };
    skill.onchange=()=>{
      if(!discard()){skill.value=skillId;return}
      loadSkill(skill.value);
    };
    $('save').onclick=async()=>{
      if(!active()||!selected||page.saving||$('save').disabled)return;
      page.saving=true;refresh();status('正在保存草稿…');
      const next={...selected,featureId,prompt:body()};
      try {
        const updated=await api(admin+'edit-skills?draft=1',{method:'PUT',json:{rev:plans.rev,skill:next}});
        if(!active())return;
        if(!updated.skills?.some(s=>sameFeature(s,featureId)&&key(s)===skillId&&s.prompt===next.prompt)){
          throw Error('未能确认保存结果，请保留正文并重新读取。');
        }
        plans=updated;
        page.dirty=false;
        await loadSkill(skillId);
        if(active()&&baseline)status('草稿已保存，尚未发布。请在配置发布中心审核生效。');
      } catch(e){
        if(active())status(e.status===409?'其他人已经更新目录。请复制当前修改，重新读取后再保存。':e.message,true);
      } finally{
        page.saving=false;
        if(active()){
          locks();
          $('save').disabled=!page.dirty;
        }
      }
    };
    function open(context){
      window.dispatchEvent(new CustomEvent('hh:preferences',{detail:context}));
    }
    locks();
    try{
      const [features,catalog,counts]=await Promise.all([
        api('/api/v1/webmaster/features?appId=cut'),
        api(admin+'edit-skills'),
        api(admin+'skill-usage').catch(()=>null)
      ]);
      if(!active())return;
      plans=catalog;
      usage=counts;
      for(const f of features.items.filter(f=>f.category==='ai')){
        feature.add(new Option(f.name,f.featureId));
      }
      if(!feature.options.length){empty('当前没有可编辑的 AI 功能。');return}
      if(!Array.from(feature.options).some(o=>o.value===featureId)){
        if(featureId){empty('当前功能不支持提示词偏好。请返回模型选择。');return}
        featureId=plans.skills.find(s=>Array.from(feature.options).some(o=>sameFeature(s,o.value)))?.featureId||feature.value;
      }
      await populate(skillId);
    }catch(e){
      if(active())empty(e.status===403?'当前账号无权读取提示词偏好。':e.message,()=>open(initial));
    }
  });
})();

