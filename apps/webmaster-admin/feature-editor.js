// Catalog entries are temporary UI choices. Only the server can issue a workflow target.
window.hhModelChoices = (feature, channels, services) => {
  const kind = {'cut.asr':'transcription','cut.tts':'speech','cut.sfx.text':'sfx','cut.sfx.video':'sfx'}[feature] || 'chat';
  const accepts = protocol => protocol===kind || kind==='chat' && protocol==='json' ||
    kind==='transcription' && protocol==='transcriptions';
  const rows=[];
  for(const c of channels||[])for(const m of c.models||[]){
    const reason=!m.protocol?'未配置模型协议':!accepts(m.protocol)?'需要 '+kind+' 协议，当前为 '+m.protocol:
      kind==='sfx'&&m.mode==='separate'?'分轨模型不能用于生成':
      kind==='sfx'&&c.baseUrl!=='https://ark.cn-beijing.volces.com/api/v3'?'音效生成需使用已适配的火山方舟地址':
      m.product==='canvas'?'仅适用于画布':c.disabled?'渠道已停用，请先启用渠道':
      m.disabled||['missing','disabled'].includes(m.status)||m.source==='directory'&&m.status!=='listed'?'模型已停用或已移除':
      !c.hasKey?'渠道缺少可用凭据':'';
    const existing=services.find(r=>r.featureId===feature&&r.channelId===c.id&&r.model===m.id&&
      r.useChannelKey&&r.baseUrl===c.baseUrl&&r.kind===kind&&!r.credentialBlocked);
    const r=existing||{id:'@catalog:'+JSON.stringify([feature,c.id,m.id]),name:c.name,featureId:feature,
      model:m.id,unit:m.unit,kind,channelId:c.id,accountId:'channel:'+c.id,baseUrl:c.baseUrl,
      binding:{featureId:feature,channelId:c.id,modelId:m.id,channelRev:c.rev,enabled:true}};
    rows.push({...r,binding:existing&&!existing.enabled?{featureId:feature,routeId:r.id,enabled:true}:r.binding,source:c.name||c.id,protocol:m.protocol,reason,display:m.displayName||m.id,catalog:true});
  }
  for(const r of services.filter(r=>r.featureId===feature)){
    if(rows.some(x=>x.id===r.id))continue;
    const ch=channels?.find(c=>c.id===r.channelId);
    const m=ch?.models?.find(m=>m.id===r.model);
    const protocol=m?.protocol||r.protocol||r.kind;
    const reason=!accepts(protocol)||kind!==r.kind||kind==='sfx'&&r.mode!==feature.split('.')[2]?'需要 '+kind+' 协议':
      r.channelId&&!ch?'渠道不可用':ch?.disabled?'渠道已停用':m&&!m.protocol?'未配置模型协议':
      ch&&(ch.managedModels||ch.models?.length)&&!m?'渠道未登记模型':
      m&&(m.disabled||['missing','disabled'].includes(m.status))?'模型已停用或已移除':
      !r.model||!r.accountId||!r.baseUrl?'模型、账户或地址缺失':
      r.credentialBlocked||!r.hasKey||r.useChannelKey&&!ch?.hasKey?'缺少可用凭据':'';
    rows.push({...r,source:ch?.name||'原有配置',display:r.name||r.model,protocol,reason,
      binding:r.enabled?null:{featureId:feature,routeId:r.id,enabled:true}});
  }
  return rows.sort((a,b)=>Number(!!a.reason)-Number(!!b.reason));
};

/* The two navigation entries mount this same editor. Presentation and execution drafts have independent revisions. */
window.createFeatureEditor = function ({api, esc, state, saved, jump, switchTab, openModelConnections}) {
  const el = id => document.getElementById('feature' + id);
  const dialog = el('Dialog');
  const name = document.getElementById('draftName');
  const sort = document.getElementById('draftSort');
  const hidden = document.getElementById('draftHidden');
  const path = '/api/v1/webmaster/features';
  const sheet = document.createElement('link');
  sheet.rel='stylesheet';
  sheet.href=new URL('feature-editor.css?v=fix17-01',document.baseURI).href;
  document.head.append(sheet);
  let priceDirty=false;
  const flowPath='/api/v1/cut/admin/workflows';
  let record, workflow, sequence = 0, busy = false;
  const message = text => { el('Message').textContent = text; };
  const current = () => dialog.open && record;
  const invalidatePublish = () => {
    const panel=el('Detail').querySelector('[data-publish]');
    if(panel)panel.open=false;
  };
  function dirty() {
    return priceDirty || workflow?.editing || workflow?.changed || name.value !== record.name || sort.value !== String(record.sort) || hidden.checked !== record.hidden;
  }
  function leave(force = false) {
    if (busy || (!force && dirty() && !confirm('放弃尚未保存的修改？'))) return false;
    ++sequence;
    dialog.close();
    return true;
  }
  dialog.oncancel = e => { e.preventDefault(); leave(); };
  el('Close').onclick = () => leave();
  const read = async id => {
    const data = await api(path + '?appId=cut&featureId=' + encodeURIComponent(id));
    const item = data.items?.find(f => f.featureId === id);
    if (!item) throw Error('功能记录不可用');
    return item;
  };
  function fill(item) {
    workflow = null;priceDirty=false;
    record = item;
    name.value = item.name;
    sort.value = item.sort;
    hidden.checked = item.hidden;
    el('Title').textContent = canEdit()&&item.category==='ai' ? '模型选择 · '+item.name : item.name;
    el('Identity').textContent = item.revision ? '草稿 v' + item.revision : '初始配置';
    message('');
    const {routeId,skillId,channelId,modelId}=dialog.dataset;
    delete dialog.dataset.channelId;delete dialog.dataset.modelId;
    delete dialog.dataset.routeId;
    delete dialog.dataset.skillId;
    show({routeId,skillId,channelId,modelId});
  }
  function lock(value) {
    busy = value;
    el("Detail").inert=value;
    for (const control of [name,sort,hidden,el('Save'),el('Reload'),el('Jump'),el('Close')]) control.disabled = value || (state.role === 'finance' && [name,sort,hidden,el('Save')].includes(control));
  }
  async function sync(save) {
    if (busy) return;
    if(save && workflow?.pending)return message('请先确认或取消带入的模型');
    if(save && workflow?.editing){dialog.querySelector('.hh-skill-form')?.requestSubmit();return}
    if(save && priceDirty)return message('请先保存价格草稿');
    if(save && workflow?.changed) {
      if(!await saveWorkflow() || !dirty())return;
    }
    if(save && !dirty())return message('当前草稿没有待保存的修改');
    if (!save && dirty() && !confirm('重新读取将舍弃未保存的修改，继续？')) return;
    if (save && (!name.value.trim() || !sort.checkValidity())) {
      name.focus();
      return message('请填写名称和 0 至 999999 之间的整数顺序');
    }
    const {appId,featureId,revision} = record;
    lock(true);
    message(save ? '正在保存…' : '正在刷新…');
    try {
      if (save) {
        const json = {appId,featureId,revision,name:name.value.trim(),sort:Number(sort.value),hidden:hidden.checked};
        await api(path, {method:'PUT', json});
      }
      // Reread the ordered list so tied positions and concurrent edits match both views.
      const {items} = await api(path + '?appId=cut');
      if (!current() || record.featureId !== featureId) return;
      const fresh = items.find(f => f.featureId === featureId);
      if (!fresh) throw Error('功能记录不可用');
      fill(fresh);
      saved(items);
      message(save ? '已保存草稿，客户端未改变' : '已重新读取');
    } catch (e) {
      message(e.status === 409 ? '草稿已被修改，请重新读取后再编辑' : e.message);
    } finally { lock(false); }
  }
  el('Save').onclick = () => sync(true);
  el('Reload').onclick = () => sync(false);

  async function saveWorkflow() {
    if (busy || !workflow) return;
    const editor=workflow;
    const issue=validate(editor);
    if(issue || editor.editing)return message(issue||'请先保存当前配置');
    lock(true);
    message('正在保存步骤…');
    try {
      await bindTargets(editor);
      const after=validate(editor);
      if(after)throw Error(after);
      const saved=await api(flowPath,{method:'PUT',json:editor.draft});
      if (workflow!==editor) return;
      editor.items=editor.items.filter(x=>x.planId!==saved.planId).concat(saved);
      if(editor.issues)delete editor.issues[saved.planId];
      editor.draft=structuredClone(saved);
      editor.changed=false;invalidatePublish();
      editor.draw();
      message('步骤已保存 v'+saved.revision+'，未发布。'+(dirty()?'基础信息另有修改待保存。':''));
      return true;
    } catch(e) { message(e.message); }
    finally {lock(false);}
  }
  const admin = '/api/v1/cut/admin/';
  const canEdit = () => ['super','ai'].includes(state.role);
  const belongs = (s,id) => (s.featureId || 'cut.copywrite') === id;
  const node = (tag,text,cls) => {
    const n=document.createElement(tag);
    if(text!=null)n.textContent=text;
    if(cls)n.className=cls;
    return n;
  };
  const symbols={
    edit:'M4 16l12-12a2.83 2.83 0 0 1 4 4L8 20l-5 1zM14 6l4 4',
    close:'M6 6l12 12M6 18L18 6', add:'M5 12h14M12 5v14',
    reload:'M20 11a8 8 0 1 0-1 5M20 4v7h-7',
    up:'M5 12l7-7 7 7M12 5v14', down:'M5 12l7 7 7-7M12 19V5',
    remove:'M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7',
    save:'M4 3h12l5 5v13H3V3zM8 3v6h8V3M8 21v-7h8v7',
    check:'M4 12l5 5L20 6', test:'M9 3h6M10 3v7l-6 9q-1 2 2 2h12q3 0 2-2l-6-9V3M8 14h8',
    search:'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0zM15 15l6 6',
    prompt:'M3 4h18v13H9l-5 4v-4H3zM7 9h10M7 13h6',
    publish:'M12 16V3M6 9l6-6 6 6M4 14v7h16v-7',
    key:'M13 11a5 5 0 1 0-1-2L3 18v3h4v-3h3v-3z',
    back:'M20 12H4M11 5l-7 7 7 7'
  };
  function icon(key){
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');
    const line=document.createElementNS(svg.namespaceURI,'path');
    line.setAttribute('d',symbols[key]);svg.append(line);
    return svg;
  }
  function decorate(b,key,only=false){
    const label=b.getAttribute('aria-label')||b.textContent;
    b.title=label;b.setAttribute('aria-label',label);
    if(only){b.replaceChildren();b.classList.add('hh-icon')}
    b.prepend(icon(key));
  }
  decorate(el('Close'),'close',true);
  decorate(el('Reload'),'reload',true);
  decorate(el('Save'),'save');
  const button = (text,action) => {
    const b=node('button',text,'btn btn-ghost btn-sm');
    b.type='button';
    const glyph={'编辑':'edit','上移':'up','下移':'down','移除步骤':'remove','新增 Skill':'add',
      '提示词偏好':'prompt','保存接口绑定':'save','校验已保存配置':'test','前往发布中心':'publish','确认选择':'check'}[text];
    if(glyph)decorate(b,glyph,['编辑','上移','下移','移除步骤'].includes(text));
    b.onclick=()=>{if(!busy)action()};
    return b;
  };
  const protocols = {
    'cut.agent':'chat','cut.copywrite':'chat','cut.vision':'chat','cut.title':'chat',
    'cut.translate':'chat','cut.asr':'transcription','cut.tts':'speech','cut.sfx.text':'sfx','cut.sfx.video':'sfx'
  };
  function routeInfo(w,r,id) {
    const health=w.health.find(h=>h.id===r.id&&h.model===r.model);
    const warning=['拒绝','缺少可用凭据'].includes(health?.auth)?'上次鉴权失败，请核对凭据':
      health?.permission==='模型不匹配'||['配置不匹配','模型不匹配','响应不匹配'].includes(health?.protocol)?'请复核模型权限与协议':'';
    const status=r.reason || warning || (r.binding?.routeId?'已停用 · 保存时启用':r.binding?'保存时自动绑定':'已配置');
    return {source:r.source,protocol:r.protocol,status,blocked:!!r.reason};
  }
  async function bindTargets(w){
    for(const step of w.draft.steps){
      if(step.enabled===false)continue;
      for(const key of ['primary','backup']){
        const value=step[key];
        if(!value)continue;
        const r=w.services.find(x=>matches(x,value));
        if(!r?.binding)continue;
        if(r.binding.routeId&&!w.reactivate.has(r.id))throw Error('请重新选择需要启用的模型');
        const {route,target,featureId}=await api(admin+'model-binding',{method:'PUT',json:r.binding});
        if(!current()||workflow!==w)throw Error('编辑已结束');
        if(!route?.enabled||!matches(route,target)||featureId!==step.featureId||route.model!==r.model)
          throw Error('模型配置已变化，请重新读取');
        const updated={...r,...route,temporary:false,binding:null,reason:''};
        w.services=w.services.filter(x=>x.id!==route.id);
        w.services.unshift(updated);
        step[key]=target;
      }
    }
  }
  function pin(r){
    return {routeId:r.id,accountId:r.accountId,supplierId:r.baseUrl,model:r.model};
  }
  function matches(r,t){
    return r && t && r.id===t.routeId && r.accountId===t.accountId && r.baseUrl===t.supplierId && r.model===t.model;
  }
  function priceText(s){
    const price=s.pricing;
    if(price?.unit==='second')return price.secondMicros/1e6+' 积分/秒';
    if(!price)return s.rates?.map(r=>r.micros/1e6+' 积分/'+r.unit).join(' + ')||'沿用原价';
    return [(price.unit==='free'?'免费':price.points+' 积分/'+(price.unit==='call'?'次':'分钟')),
      price.ttsExtraPoints?'配音 +'+price.ttsExtraPoints:'',
      price.sfxExtraPoints?'音效 +'+price.sfxExtraPoints:''].filter(Boolean).join(' · ');
  }
  function validate(w){
    const flow=w.draft;
    if(!flow?.steps.some(s=>s.enabled!==false&&s.featureId===flow.featureId))return '请选择本功能的主接口';
    for(const [i,s] of flow.steps.entries()){
      const prefix='步骤 '+(i+1)+' · ';
      if(s.enabled===false)continue;
      if(flow.featureId==='cut.copywrite'){
        const order=['cut.vision','cut.asr','cut.copywrite','cut.tts','cut.sfx.text'];
        const before=flow.steps.slice(0,i).filter(x=>x.enabled!==false);
        if(['cut.tts','cut.sfx.text'].includes(s.featureId)&&before.some(x=>x.featureId===s.featureId))return prefix+'配音和音效各限一次';
        if(!order.includes(s.featureId)||before.some(x=>Math.min(3,Math.max(1,order.indexOf(x.featureId)))>Math.min(3,Math.max(1,order.indexOf(s.featureId)))))
          return prefix+'请按分析、粗剪、配音、音效的顺序排列';
      }
      if(s.dependsOn?.some(dep=>!flow.steps.slice(0,i).some(v=>v.id===dep&&v.enabled!==false)))
        return prefix+'所依赖的步骤必须已启用并排在前面';
      if(!stepSkills(w,s.featureId).some(k=>k.id===s.skillId && (k.enabled!==false||k.id===flow.planId)))return prefix+(flow.featureId==='cut.copywrite'?'请选择此功能的 Skill':'功能配置不完整，请重新选择模型');
      const targets=[s.primary];
      if(s.onFailure==='fallback')targets.push(s.backup);
      for(const target of targets){
        const r=w.services.find(r=>matches(r,target));
        if(!r)return prefix+'模型未绑定或已变化，请重选';
        const info=routeInfo(w,r,s.featureId);
        if(info.blocked)return prefix+info.status;
        if(r.binding?.routeId&&!w.reactivate.has(r.id))return prefix+'已停用，请重选模型后保存启用';
      }
      if(s.onFailure==='fallback'){
        const [a,b]=targets.map(t=>w.services.find(r=>r.id===t.routeId));
        if(a.id===b.id||a.unit&&b.unit&&a.unit!==b.unit)
          return prefix+'备选模型需不同且计量单位相同';
      }
    }
    return '';
  }
  function stepSkills(w,id){
    return [...w.plans.skills.filter(s=>id!==w.draft.featureId||s.id===w.draft.planId),...(w.plans.rules||[])]
      .filter(s=>belongs(s,id));
  }
  async function steps(item,token,host,selection) {
    const id=item.featureId;
    if(!canEdit() || item.category!=='ai')return;
    if(!Object.hasOwn(protocols,id)){
      host.textContent='此功能尚未接入云端执行协议，不能绑定或发布云端 API。';
      return;
    }
    const [flows,plans,services,channels,usage,health]=await Promise.all([
      api(flowPath+'?featureId='+encodeURIComponent(id)),api(admin+'edit-skills'),api(admin+'routes'),
      api(admin+'channels').catch(()=>null),api(admin+'skill-usage').catch(()=>null),api(admin+'route-health').catch(()=>null)
    ]);
    if(!current()||token!==sequence)return;
    const w=workflow={...flows,plans,reactivate:new Set(),services:Object.keys(protocols).flatMap(feature=>window.hhModelChoices(feature,channels?.items,services.routes||[])),channels:channels?.items,health:health?.items||[],
      locked:flows.locked||services.locked||plans.billingLocked,changed:false,advanced:false};
    const stats=new Map(usage?.items?.filter(x=>belongs(x,id)).map(x=>[x.skillId,x]));
    const own=()=>w.plans.skills.filter(s=>belongs(s,id));
    const rough=id==='cut.copywrite';
    const simple=!rough;
    const speech=id==='cut.tts', sound=id==='cut.sfx.text'||id==='cut.sfx.video', audio=speech||sound;
    const activeService=flow=>w.services.find(r=>matches(r,flow?.steps.find(s=>s.featureId===id&&s.enabled!==false)?.primary));
    async function unbind(){
      const flow=w.draft;
      if(w.changed||w.editing)return message('请先保存或取消修改');
      if(!flow?.revision||!confirm('解除本方案的全部步骤和模型引用，并取消发布勾选？线上版本保持不变，需另行发布下线。'))return;
      lock(true);
      try{
        await api(flowPath,{method:'PUT',json:{featureId:id,planId:flow.planId,revision:flow.revision,unbind:true,steps:[]}});
        if(workflow!==w)return;
        invalidatePublish();
        await steps(item,token,host,{skillId:flow.planId});
        message('已解除草稿引用，重新发布后线上才会下线。');
      }catch(e){message(e.message)}finally{lock(false)}
    }
    const categories=()=>[...new Set([...(w.plans.categories?.[id]||['自由','口播','带货','Vlog','混剪','短剧']),...own().map(s=>s.category||'自由')])];
    const sorted=()=>own().sort((a,b)=>w.order==='sort'?(a.sort||0)-(b.sort||0):
      w.order==='calls'?(stats.get(b.id)?.calls||0)-(stats.get(a.id)?.calls||0):(stats.get(b.id)?.users||0)-(stats.get(a.id)?.users||0)||
      (stats.get(b.id)?.calls||0)-(stats.get(a.id)?.calls||0)||(a.sort||0)-(b.sort||0));
    const labels={[id]:item.name};
    if(id==='cut.copywrite')Object.assign(labels,{'cut.asr':'语音转写','cut.vision':'画面识别','cut.tts':'剧本配音','cut.sfx.text':'镜头音效'});
    const change=(fn,draw=true)=>{
      if(busy)return;
      fn();w.changed=true;message('接口或步骤有修改，请保存绑定');
      if(draw)w.draw();
      else host.querySelector('[data-save-binding]').disabled=!!validate(w);
    };
    const fresh=planId=>structuredClone(w.items.find(x=>x.planId===planId)||{featureId:id,planId,revision:0,steps:[]});
    const makeStep=featureId=>({id:'step-'+crypto.randomUUID(),featureId,
      skillId:featureId===id?w.draft.planId:'',parameters:{},onFailure:'stop'});
    function select(box,title,options,value,fn){
      const l=node('label',title,'field'),input=node('select','','input');
      input.add(new Option(value && !options.some(o=>o[0]===value)?'原绑定无效，请重选':'请选择',''));
      for(const [key,label,disabled] of options){
        const option=new Option(label,key);
        option.disabled=!!disabled;
        input.add(option);
      }
      input.value=options.some(o=>o[0]===value)?value:'';
      input.onchange=()=>{if(!busy&&input.value)fn(input.value);else w.draw()};
      l.append(input);box.append(l);return input;
    }
    function choose(skillId) {
      if(w.changed&&!confirm('切换配置将舍弃未保存的模型和步骤，继续？'))return;
      invalidatePublish();w.changed=false;w.reactivate.clear();w.draft=fresh(skillId);w.advanced=false;message('');w.draw();
    }
    async function commitCatalog(skills,groups,focus){
      if(w.changed||w.editing||busy)return message('请先保存或取消当前修改');
      lock(true);
      try{
        const json={rev:w.plans.rev,skills,categories:{...w.plans.categories,[id]:groups}};
        const result=await api(admin+'edit-skills?draft=1',{method:'PUT',json});
        if(workflow!==w)return;
        w.plans=result;
        const active=own().find(x=>x.id===(focus||w.draft?.planId))||sorted()[0];
        w.draft=active?fresh(active.id):null;
        invalidatePublish();w.draw();message('已保存草稿，尚未发布');
      }catch(e){message(e.message)}finally{lock(false)}
    }
    function manageGroups(){
      const wrap=node('details'),groups=categories();
      wrap.append(node('summary','管理分类'));
      const changeGroup=(i,action)=>{
        const labels=[...groups],before=groups[i];
        let after;
        if(action==='delete'){
          if(own().some(s=>(s.category||'自由')===before))return message('请先移走此分类下的方案');
          if(!confirm('删除分类“'+before+'”？'))return;
          labels.splice(i,1);
        }else if(typeof action==='number'){
          labels.splice(i+action,0,labels.splice(i,1)[0]);
        }else{
          after=prompt(i<0?'新增分类':'修改分类名称',before||'')?.trim();
          if(!after)return;
          if(groups.includes(after))return message('分类名称重复');
          if(i<0)labels.push(after);else labels[i]=after;
        }
        const skills=w.plans.skills.map(s=>before&&after&&belongs(s,id)&&(s.category||'自由')===before?{...s,category:after}:s);
        return commitCatalog(skills,labels);
      };
      groups.forEach((g,i)=>{
        const row=node('div',null,'hh-heading');
        row.append(node('strong',g),button('编辑',()=>changeGroup(i,'rename')));
        if(i)row.append(button('上移',()=>changeGroup(i,-1)));
        if(i<groups.length-1)row.append(button('下移',()=>changeGroup(i,1)));
        const remove=button('删除分类',()=>changeGroup(i,'delete'));decorate(remove,'remove',true);
        row.append(remove);wrap.append(row);
      });
      wrap.append(button('新增分类',()=>changeGroup(-1,'new')));
      return wrap;
    }
    function editor(box,skill,copy=false){
      const f=node('form',null,'hh-skill-form');
      const field=(label,key,tag='input')=>{
        const l=node('label',label),control=node(tag,null,'input');
        control.name=key;control.value=skill?.[key]??'';
        l.append(control);f.append(l);return control;
      };
      const title=field(rough?'Skill 名称':speech?'音色名称':sound?'声音项目名称':'配置名称','name');
      title.required=true;title.maxLength=60;
      if(w.staged)title.value=Array.from(item.name+' · 默认方案').slice(0,60).join('');
      if(copy)title.value=skill.name.slice(0,54)+' · 副本';
      const description=field('前端详细介绍','summary','textarea');
      description.maxLength=200;description.value=skill?.description||skill?.summary||'';
      const prompt=field('执行要求','prompt','textarea');
      prompt.rows=4;prompt.required=true;prompt.maxLength=8000;
      if(w.staged)prompt.value=({
        'cut.agent':'按本轮指令规划编辑动作，仅使用输入中存在的片段和素材。',
        'cut.copywrite':'依据剧本与已提供素材规划粗剪，按叙事顺序选择镜头，不虚构素材。',
        'cut.vision':'分析画面主体、场景和动作，按素材编号整理结果。',
        'cut.asr':'按语音内容准确转写，保留时间顺序。',
        'cut.sfx.text':'按输入描述生成音效，保持要求的环境和时长。',
        'cut.sfx.video':'根据选定视频的场景和动作生成同步音效，保持要求的时长。',
        'cut.tts':'按原文自然朗读，保留语义和停顿。',
        'cut.title':'根据提供内容生成简洁准确的标题。',
        'cut.translate':'忠实翻译给定内容，保留原文顺序和语气。'
      })[id];
      const savedCategory=skill?.category||'自由';
      if(id==='cut.copywrite'){
        const category=field('粗剪场景','category','select');
        for(const c of categories())category.add(new Option(c,c));
        if(!category.options.length)category.add(new Option('自由','自由'));
        if([...category.options].some(o=>o.value===savedCategory))category.value=savedCategory;
      }else if(sound){
        const category=field('配声类别','category','select');
        const choices=['特殊音效','拟音','环境声','背景音乐','人声'];
        if(skill&&!choices.includes(savedCategory))choices.push(savedCategory);
        for(const c of choices)category.add(new Option(c,c));
        if(skill&&!copy)category.value=savedCategory;
        if(copy)category.value=choices.find(c=>!own().some(s=>s.category===c))||choices[0];
        if(!skill||copy){
          title.value=category.value;
          category.onchange=()=>{title.value=category.value};
        }
      }else{
        f.append(node('span','所属功能 · '+item.name));
      }
      const order=field('显示顺序','sort');
      order.type='number';order.min=0;order.max=1000000;order.value=skill?.sort||0;
      const options=(label,key,values,value)=>{
        const control=field(label,key,'select');
        for(const [v,text] of Object.entries(values))control.add(new Option(text,v));
        control.value=value;return control;
      };
      const units={legacy:'沿用原有计价',free:'免费',call:'按次',minute:'按分钟'};
      if(audio)units.second='按秒';
      const service=w.staged||activeService(w.draft);
      let voice;
      if(speech){
        voice=field('音色 ID','voice');
        voice.value=copy?'':service?.voice||'';
        voice.placeholder='默认 alloy';
        voice.maxLength=160;
        voice.pattern='[A-Za-z0-9_.\\/:+@\\-]+';
        voice.disabled=!service?.channelId;
        if(voice.disabled)voice.title='请选择渠道中的配音模型后再添加音色';
      }
      const unit=options('用户收费','unit',units,skill?.pricing?.unit||(skill?'legacy':audio?'second':id==='cut.agent'?'call':'legacy'));
      const points=field('单价（积分）','points');
      points.type='number';points.min=1;points.step=1;points.max=1000000;points.value=skill?.pricing?.unit==='second'?skill.pricing.secondMicros/1e6:skill?.pricing?.points||'';
      points.placeholder='请输入单价';
      if(!skill&&id==='cut.agent')unit.querySelector('[value="legacy"]').remove();
      if(simple){
        f.prepend(unit.parentElement,points.parentElement,...(voice?[voice.parentElement]:[]));
      }
      const basis=options('计时依据','basis',{input:'输入时长',output:'输出时长'},skill?.pricing?.basis||'input');
      const rounding=options('计时规则','rounding',{ceil:'不足一分钟进一',exact:'精确计时'},skill?.pricing?.rounding||'ceil');
      const extras={};
      if(rough)for(const [k,label] of [['ttsExtraPoints','可选配音加价'],['sfxExtraPoints','可选音效加价']]){
        const input=field(label+'（积分，0 代表包含）',k);
        input.type='number';input.min=0;input.max=1000000;input.step=1;
        input.value=skill?.pricing?.[k]||0;extras[k]=input;
      }
      unit.onchange=()=>{
        for(const input of Object.values(extras))input.parentElement.hidden=unit.value==='legacy';
        points.disabled=points.parentElement.hidden=['legacy','free'].includes(unit.value);
        basis.parentElement.hidden=rounding.parentElement.hidden=unit.value!=='minute';
        points.required=!points.disabled;
        points.step=points.min=unit.value==='second'?'0.000001':'1';
        points.parentElement.firstChild.textContent=unit.value==='second'?'单价（积分/秒）':unit.value==='call'?'单价（积分/次）':'单价（积分/分钟）';
      };
      unit.onchange();
      const rules={};
      if(rough)for(const [key,label] of Object.entries({script:'剧本',suggestion:'剪辑建议',duration:'目标时长',voice:'配音',sound:'声音处理',subtitle:'字幕方式'})){
        rules[key]=options(label,key,{required:'必填',optional:'可选',hidden:'隐藏'},skill?.inputs?.[key]||(key==='script'?'required':'optional'));
      }
      const enabled=node('input');enabled.name='enabled';enabled.type='checkbox';enabled.checked=copy?audio:(skill?.enabled??(simple||!!w.staged));
      const selected=node('input');selected.name='selected';selected.type='checkbox';selected.checked=copy?audio:(skill?.selected??enabled.checked);
      enabled.onchange=()=>{selected.checked=enabled.checked};
      const publish=node('label');publish.append(selected,' 发布至前端');f.append(publish);
      const l=node('label');l.append(enabled,simple?' 启用此功能配置':' 启用此 Skill');f.append(l);
      if(simple&&!audio){title.parentElement.hidden=true;order.parentElement.hidden=true;title.value=skill?.name||item.name.slice(0,60)}
      const submit=node('button',w.staged?'确认保存接口与 Skill 草稿':'保存 Skill 草稿','btn btn-primary btn-sm');submit.type='submit';
      if(simple)submit.textContent=audio?'保存项目与价格':'保存模型配置';
      decorate(submit,'save');
      f.append(submit,button('取消',()=>{w.editing=false;w.staged=null;message('');w.draw()}));
      f.onsubmit=async e=>{
        e.preventDefault();
        if(busy||w!==workflow)return;
        if(!title.value.trim()||!prompt.value.trim())return message('名称和执行要求不能为空');
        const skillId=copy||!skill?'skill-'+crypto.randomUUID():skill.id;
        const rate=unit.value==='second'?{unit:'second',points:0,secondMicros:Math.round(Number(points.value)*1e6),basis:'output',rounding:'exact'}:null;
        if(rate&&(!Number.isSafeInteger(rate.secondMicros)||rate.secondMicros<=0))return message('请输入正单价，最多六位小数');
        const next={...skill,featureId:id,id:skillId,skillId,layer:'plan',selected:enabled.checked&&selected.checked,
          description:description.value.trim(),pricing:unit.value==='legacy'?undefined:rate||{unit:unit.value,
            ...Object.fromEntries(Object.entries(extras).map(([key,el])=>[key,Number(el.value)])),
            points:unit.value==='free'?0:Number(points.value),basis:basis.value,rounding:rounding.value},
          inputs:rough?Object.fromEntries(Object.entries(rules).map(([key,input])=>[key,input.value])):skill?.inputs,
          name:title.value.trim(),category:f.elements.category?.value||savedCategory,summary:f.elements.summary.value.trim(),
          prompt:prompt.value.trim(),sort:Number(order.value),enabled:enabled.checked};
        lock(true);
        try{
          const result=await api(admin+'edit-skills?draft=1',{method:'PUT',json:{rev:w.plans.rev,skill:next}});
          if(!current()||workflow!==w)return;
          if(!result.skills.some(s=>s.id===next.id && belongs(s,id)))throw Error('未读到此功能的配置，请刷新检查');
          w.plans=result;w.editing=false;invalidatePublish();
          const source=copy&&w.items.find(flow=>flow.planId===skill.id);
          let bind=!!w.staged||!!source||w.changed;
          if(!skill||copy){
            w.draft=fresh(next.id);
            if(source){
              w.draft.steps=structuredClone(source.steps);
              w.draft.minClientVersion=source.minClientVersion;
              for(const step of w.draft.steps)if(step.skillId===skill.id)step.skillId=next.id;
              w.changed=true;
            }
            if(w.staged){
              w.draft.steps.push({...makeStep(id),primary:pin(w.staged)});
              w.changed=true;w.staged=null;
            }
          }
          if(voice&&!voice.disabled&&service && ((service.voice||'')!==voice.value.trim()||service.binding)){
            const c=w.channels.find(c=>c.id===service.channelId);
            const value=voice.value.trim();
            const replacement={...service,id:'@voice:'+crypto.randomUUID(),temporary:true,voice:value,
              binding:{featureId:id,channelId:c.id,channelRev:c.rev,modelId:service.model,voice:value,enabled:true}};
            const main=w.draft.steps.find(s=>s.featureId===id&&s.enabled!==false);
            if(main){
              w.services.push(replacement);main.primary=pin(replacement);delete main.inheritFrom;
              bind=w.changed=true;
            }
          }
          w.draw();
          if(bind){
            lock(false);
            const ok=await saveWorkflow();
            if(!ok)message('已保存草稿，模型绑定未完成。'+el('Message').textContent);
            else if(simple)message('已保存模型配置，尚未发布');
            else message(next.enabled?'已保存接口与 Skill 草稿，尚未发布':'已保存接口与 Skill 草稿，未启用、未发布');
          }else message(w.changed?'已保存配置，请保存模型绑定':simple?'已保存模型配置，尚未发布':'已保存 Skill 草稿，尚未发布');
        }catch(e){message(e.status===409?'功能配置已变化，请重新读取':e.message)}
        finally{lock(false)}
      };
      box.append(f);box.scrollIntoView({block:'nearest'});title.focus({preventScroll:true});
    }
    function legacyPanel(box){
      const older=w.services.filter(r=>r.featureId===id&&!r.channelId&&!r.binding?.channelId&&!r.managedBinding);
      if(!older.length)return;
      const details=node('details'),tools=node('div',null,'model-price-bar');
      details.append(node('summary','原有接口 · '+older.length),tools);
      box.append(details);
      for(const r of older){
        const trigger=button((r.name||r.model)+(r.enabled?'':' · 已停用'),()=>{
          if(w.changed||w.editing||w.pending)return message('请先保存或取消修改');
          const form=node('form',null,'hh-skill-form');
          form.dataset.legacy=r.id;
          const field=(key,label,type='text')=>{
            const l=node('label',label),input=node('input',null,'input');
            input.name=key;input.type=type;
            if(type==='checkbox')input.checked=r.enabled;
            else if(type==='password'){input.autocomplete='new-password';input.placeholder=r.hasKey?'留空保留原凭据':'尚未配置'}
            else {input.value=r[key]||'';input.required=true}
            l.append(input);form.append(l);return input;
          };
          const title=field('name','名称');
          const enabled=field('enabled','配置启用','checkbox');
          const dedicated=r.provider==='a6';
          if(!dedicated){
            field('model','模型 ID');field('baseUrl','HTTPS 地址','url');field('apiKey','替换凭据','password');
          }
          const submit=node('button','保存原有接口','btn btn-primary btn-sm');submit.type='submit';
          form.append(submit,button('取消',()=>{w.editing=false;w.draw();message('')}));
          w.editing=true;
          host.replaceChildren(form);
          form.onsubmit=async event=>{
            event.preventDefault();
            if(busy||workflow!==w)return;
            const json={name:title.value.trim(),enabled:enabled.checked};
            if(dedicated)Object.assign(json,{routeId:r.id,featureId:id});
            else{
              for(const field of ['id','capability','kind','mode','voice','provider','basePrice','multiplier','price','unit','tags','default','sort'])
                if(r[field]!==undefined)json[field]=r[field];
              Object.assign(json,{model:form.elements.model.value.trim(),baseUrl:form.elements.baseUrl.value.trim()});
              if(form.elements.apiKey.value)json.apiKey=form.elements.apiKey.value;
            }
            if(!confirm('保存将直接更新原有接口。引用此接口的配置可能需要重新绑定，继续？'))return;
            lock(true);
            try{
              await api(admin+(dedicated?'model-binding':'routes'),{method:'PUT',json});
              if(workflow!==w)return;
              w.editing=false;invalidatePublish();
              await steps(item,token,host,{skillId:w.draft?.planId});
              message('原有接口已保存，请核对模型绑定。');
            }catch(e){message(e.message)}finally{lock(false)}
          };
        });
        decorate(trigger,'edit');trigger.dataset.legacyEdit=r.id;tools.append(trigger);
      }
    }
    function target(box,step,key,title,main=false){
      const feature=step?.featureId||id, selected=step?.[key];
      const choices=w.services.filter(r=>r.featureId===feature && (!r.temporary||matches(r,selected)) && (!r.catalog || !r.binding || !w.services.some(v=>v.featureId===feature&&v.channelId===r.channelId&&v.model===r.model&&v.catalog&&!v.binding)));
      const wrap=node('div',null,'hh-api');
      const search=node('input',null,'input');
      search.type='search';search.placeholder='搜索渠道或模型';
      search.setAttribute('aria-label',title);
      const bound=choices.find(r=>matches(r,selected));
      const pending=main && w.pending;
      const shown=pending||bound;
      const summary=node('aside',null,'hh-selection');
      const list=node('div',null,'hh-routes');
      const split=node('div',null,'hh-split');
      const describe=(r,label)=>{
        summary.replaceChildren(node('small',label),node('b',r?.model||(selected?'原绑定已失效':'尚未选择'),'hh-bound'));
        if(!r){
          summary.append(node('small','选择渠道中的模型，保存后生效。'));
          if(main&&w.draft?.revision){const b=button('解除绑定',unbind);b.dataset.unbind='';summary.append(b)}
          return
        }
        const info=routeInfo(w,r,feature);
        const facts=node('dl');
        for(const [k,v] of [['渠道',info.source],['协议',info.protocol],['状态',info.status]]){
          if(v)facts.append(node('dt',k),node('dd',v));
        }
        summary.append(facts);
        if(r.voice)summary.append(node('small','音色 ID · '+r.voice));
        if(main&&!pending&&w.draft?.revision){
          const detach=button('解除绑定',unbind);
          detach.dataset.unbind='';decorate(detach,'remove');summary.append(detach);
        }
      };
      const pick=r=>{
        if(routeInfo(w,r,feature).blocked)return message('服务状态已变化，请重新选择');
        if(r.binding?.routeId)w.reactivate.add(r.id);
        if(main)w.pending=null;
        if(!w.draft){describe(r,'待确认');w.stage(r);return}
        change(()=>{
          let s=step;
          if(!s){s=makeStep(id);w.draft.steps.push(s)}
          s[key]=pin(r);
          if(key==='primary')delete s.inheritFrom;
        });
      };
      describe(shown,pending?'待确认模型':'当前选择');
      if(pending){
        const confirm=button('确认选择',()=>pick(pending));
        confirm.className='btn btn-primary btn-sm';
        summary.append(confirm,button('取消选择',()=>{w.pending=null;message('');w.draw()}));
      }
      split.append(list,summary);
      const filter=node('div',null,'hh-filter');
      filter.append(icon('search'),search);
      wrap.append(node('strong',title),filter,split);box.append(wrap);
      function render(){
        const q=search.value.toLowerCase().trim();
        list.replaceChildren();
        for(const r of choices){
          const info=routeInfo(w,r,feature);
          if(![r.name,r.model,r.id,r.accountId,r.channelId,info.source,info.protocol].join(' ').toLowerCase().includes(q))continue;
          const b=button('',()=>pick(r));
          b.dataset.route=r.id;b.dataset.channel=r.channelId||'';b.dataset.model=r.model;b.disabled=info.blocked||key==='backup'&&step.primary?.routeId===r.id;
          b.setAttribute('aria-pressed',String(shown===r));
          b.append(node('b',r.display===r.model?r.model:r.display+' · '+r.model),node('span',[info.source,info.protocol,r.voice].filter(Boolean).join(' / ')),
            node('span',info.status));
          list.append(b);
        }
        if(!list.childElementCount)list.textContent=q?'没有匹配结果':'请先在渠道中添加模型。';
      }
      search.oninput=render;render();
    }
    function advancedStep(box,s,i,flow){
      const list=flow.steps,card=node('fieldset');
      card.append(node('legend','步骤 '+(i+1)+' · '+(labels[s.featureId]||'能力失效')));
      select(card,'执行能力',Object.entries(labels),s.featureId,feature=>{
        change(()=>{list[i]={...makeStep(feature),id:s.id}});
      });
      const enabled=node('input');enabled.type='checkbox';enabled.checked=s.enabled!==false;
      enabled.onchange=()=>change(()=>s.enabled=enabled.checked);
      const toggle=node('label');toggle.append(enabled,' 启用步骤');card.append(toggle);
      const promptLabel=node('label','步骤提示词'),prompt=node('textarea',null,'input');
      prompt.value=s.prompt||'';prompt.maxLength=8000;prompt.rows=3;
      prompt.oninput=()=>change(()=>s.prompt=prompt.value,false);
      promptLabel.append(prompt);card.append(promptLabel);
      const deps=node('div',null,'r17-deps');
      for(const [j,other] of list.entries()){
        if(i===j||j>i&&!s.dependsOn?.includes(other.id))continue;
        const required=node('input');required.type='checkbox';required.checked=!!s.dependsOn?.includes(other.id);
        required.disabled=!required.checked&&other.enabled===false;
        required.onchange=()=>change(()=>s.dependsOn=required.checked?[...(s.dependsOn||[]),other.id]:s.dependsOn.filter(v=>v!==other.id));
        const l=node('label');l.append(required,' 依赖 '+(j+1)+' · '+labels[other.featureId]);deps.append(l);
      }
      if(s.dependsOn?.some(dep=>!list.some(v=>v.id===dep)))deps.append(button('清除失效依赖',()=>change(()=>s.dependsOn=s.dependsOn.filter(dep=>list.some(v=>v.id===dep)))));
      card.append(deps);
      const options=stepSkills(w,s.featureId).map(v=>[v.id,v.name+(v.enabled?'':' · 停用'),!v.enabled]);
      if(!simple)select(card,'执行 Skill',options,s.skillId,value=>change(()=>s.skillId=value));
      const inherit=button('复用已配置模型',async()=>{
        inherit.disabled=true;
        try{
          const source=await api(flowPath+'?featureId='+encodeURIComponent(s.featureId));
          if(workflow!==w||!card.isConnected)return;
          const choices=[];
          for(const plan of source.items)for(const step of plan.steps){
            if(step.enabled===false||step.featureId!==s.featureId||plan.planId===flow.planId&&plan.featureId===flow.featureId)continue;
            const service=w.services.find(r=>matches(r,step.primary)&&!routeInfo(w,r,s.featureId).blocked);
            if(service)choices.push({service,step,plan,name:w.plans.skills.find(x=>x.id===plan.planId)?.name||service.name});
          }
          if(!choices.length){message('当前能力暂无可复用的兼容模型');return}
          select(card,'来源方案',choices.map((c,i)=>[String(i),c.name+' · '+c.service.model]),'',index=>change(()=>{
            const model=choices[Number(index)];
            s.inheritFrom={featureId:model.plan.featureId,planId:model.plan.planId,stepId:model.step.id,revision:model.plan.revision};
            s.primary=pin(model.service);s.parameters=structuredClone(model.step.parameters||{});
            if(s.featureId!==id)s.skillId=model.step.skillId;
          }));
          inherit.remove();
        }catch(e){message(e.message)}finally{inherit.disabled=false}
      });
      card.append(inherit);
      if(s.inheritFrom){
        const ref=s.inheritFrom;
        card.append(node('small','复用来源 · '+(w.plans.skills.find(k=>k.id===ref.planId)?.name||ref.planId)+' v'+ref.revision+' · '+s.primary.model));
      }
      if(!options.length&&!simple)card.append(node('p','请先在对应功能中创建 Skill。'));
      target(card,s,'primary','主接口');
      if(protocols[s.featureId]==='chat'){
        for(const [key,label,max,min] of [['temperature','Temperature',2,0],['max_tokens','最大输出 token',4096,1]]){
          const l=node('label',label),input=node('input',null,'input');
          input.type='number';input.min=min;input.max=max;input.step=min?'1':'any';input.placeholder='留空沿用模型参数';
          input.value=s.parameters?.[key]??'';
          input.oninput=()=>change(()=>{s.parameters??={};if(input.value==='')delete s.parameters[key];else s.parameters[key]=Number(input.value)},false);
          l.append(input);card.append(l);
        }
      }
      select(card,'失败策略',[['stop','停止执行'],['fallback','切换至备选一次']],s.onFailure,value=>change(()=>{
        s.onFailure=value;if(value==='stop')delete s.backup;
      }));
      if(s.onFailure==='fallback')target(card,s,'backup','备选接口');
      const move=to=>change(()=>list.splice(to,0,list.splice(i,1)[0]));
      if(i)card.append(button('上移',()=>move(i-1)));
      if(i+1<list.length)card.append(button('下移',()=>move(i+1)));
      card.append(button('移除步骤',()=>change(()=>list.splice(i,1))));
      box.append(card);
    }
    const requested=own().find(s=>s.id===selection.skillId);
    const route=w.services.find(r=>r.featureId===id && (selection.routeId ? r.id===selection.routeId :
      r.catalog && r.model===selection.modelId && r.channelId===selection.channelId));
    const warnings=[];
    if(selection.skillId && !requested)warnings.push(rough?'指定 Skill 不属于当前功能或已删除，请重新选择':'指定配置已失效，请重新选择模型');
    if(selection.routeId||selection.modelId){
      const info=route && routeInfo(w,route,id);
      if(!info)warnings.push('指定模型服务不存在或不属于此功能');
      else if(info.blocked)warnings.push('无法选择该模型 · '+info.status);
      else if(!warnings.length)w.pending=route;
    }
    const referring=route&&w.items.find(f=>f.steps.some(s=>[s.primary,s.backup].some(t=>matches(route,t))));
    if(referring)w.pending=null;
    const initial=requested||own().find(s=>s.id===referring?.planId)||(simple&&own().find(s=>s.enabled&&s.selected!==false&&w.items.some(f=>f.planId===s.id)))||sorted().find(s=>w.items.some(f=>f.planId===s.id))||sorted()[0];
    if(initial)w.draft=fresh(initial.id);
    w.draw=()=>{
      const flow=w.draft;
      if(w.pending && routeInfo(w,w.pending,id).blocked){
        w.pending=null;
        message('该模型已不可用，请重新选择');
      }
      host.replaceChildren();
      requestAnimationFrame(reveal);
      if(w.locked)host.append(node('p','计费锁已开启，可配置、启用和发布，付费执行仍关闭。'));
      const heading=node('div',null,'hh-heading');
      const area=node('div'),rest=node('div'),list=node('div',null,'hh-skills'),primary=node('div');
      host.append(primary);
      const edit=(skill,copy=false)=>{
        if(w.editing)return message('请先保存或取消当前编辑');
        if((!skill||copy)&&w.changed)return message('请先保存当前绑定再新增配置');
        w.editing=true;rest.inert=true;primary.inert=true;heading.inert=true;list.inert=true;editor(area,skill,copy);
      };
      w.stage=r=>{
        w.staged=r;
        message(simple?'确认后保存模型配置。':'确认后保存 Skill 草稿。');
        for(const b of primary.querySelectorAll('[data-route]'))b.setAttribute('aria-pressed',String(b.dataset.route===r.id));
        area.append(node('strong',(simple?'模型配置 · ':'默认 Skill 草稿 · ')+r.name),node('small',simple?'核对执行要求后保存，发布后生效。':'请核对名称和执行要求。取消不会写入，保存后仍需单独发布。'));
        list.hidden=true;heading.hidden=true;
        edit();
      };
      if(rough)heading.append(node('strong','本功能 Skill · '+own().length));
      if(state.allowed.includes('features'))heading.append(button('提示词偏好',()=>{
        const pin=flow?.steps.find(s=>s.featureId===id)?.primary;
        const model=w.pending||w.services.find(r=>r.featureId===id&&matches(r,pin)&&!routeInfo(w,r,id).blocked);
        const detail={featureId:id,routeId:model?.id||'',skillId:flow?.planId||''};
        if(leave())window.dispatchEvent(new CustomEvent('hh:prompts',{detail}));
      }));
      if(rough)heading.append(button('新增 Skill',()=>edit()));
      host.append(area,heading);
      const groups=rough?categories():[];
      if(rough){
        const manage=manageGroups();
        const order=node('select',null,'input');order.setAttribute('aria-label','方案排序');order.classList.add('r17-order');
        for(const [k,v] of [['users','使用人数'],['calls','热度 · 成功调用'],['sort','显示顺序']])order.add(new Option(v,k));
        order.value=w.order||'users';order.onchange=()=>{w.order=order.value;w.draw()};
        heading.append(order);host.append(manage);
      }
      if(!simple)host.append(node('small',usage?'仅统计成功调用':'使用统计暂不可用。'));
      host.append(list,rest);
      if(simple){
        list.remove();
        if(flow){
          const active=own().find(x=>x.id===flow.planId);
          const bar=node('div',null,'model-price-bar');
          if(audio||own().length>1){
            select(bar,speech?'音色':sound?'配声项目':'配置',own().map(s=>{
              const service=activeService(w.items.find(x=>x.planId===s.id));
              return [s.id,[s.name,sound&&s.category!==s.name?s.category:'',service?.voice,priceText(s),s.enabled&&s.selected!==false?'已勾选':'未勾选'].filter(Boolean).join(' · ')];
            }),flow.planId,choose).dataset.planPicker='';
          }else bar.append(node('b','用户收费 · '+priceText(active)));
          const adjust=button(audio?'编辑项目与价格':'编辑模型与价格',()=>edit(active));
          adjust.dataset.editPrice='';decorate(adjust,'edit');bar.append(adjust);
          if(audio&&activeService(flow)){
            const add=button(speech?'新增音色':'新增配声项目',()=>edit(active,true));
            add.dataset.addAudio='';decorate(add,'add');bar.append(add);
          }
          rest.append(bar);
        }
      }
      const buckets=new Map();
      if(rough)for(const group of groups){
        const section=node('section');section.append(node('strong',group));buckets.set(group,section);list.append(section);
      }
      if(rough)for(const s of sorted()){
        const row=node('div'),stat=stats.get(s.id);
        const pick=button('',()=>choose(s.id));
        pick.dataset.skill=s.id;pick.title=s.id;pick.setAttribute('aria-pressed',String(s.id===flow?.planId));
        pick.append(node('b',s.name+(s.enabled?'':' · 停用')),node('span',(usage?
          (stat?.users??0)+' 人 / '+(stat?.calls??0)+' 次':'统计未读取')));
        row.className='r17-row';
        row.append(pick,button('编辑',()=>edit(s)));
        if(rough){
          pick.append(node('span',s.description||s.summary||'暂无介绍'),node('b',priceText(s)));
          const toggle=node('input');toggle.type='checkbox';toggle.checked=s.enabled&&s.selected!==false&&(s.selected===true||w.items.some(x=>x.planId===s.id));toggle.disabled=!s.enabled;
          toggle.setAttribute('aria-label','发布 '+s.name);
          toggle.onchange=()=>{
            const value=toggle.checked;toggle.checked=!value;
            commitCatalog(w.plans.skills.map(v=>v===s?{...v,selected:value}:v),groups);
          };
          const box=node('label');box.append(toggle,' 发布');
          const remove=button('删除方案',()=>{
            if(confirm('从草稿中删除“'+s.name+'”？已发布版本仍保留至下次发布。'))commitCatalog(w.plans.skills.filter(v=>v!==s),groups);
          });
          decorate(remove,'remove',true);
          row.append(button('复制',()=>edit(s,true)),button(s.enabled?'归档':'恢复',()=>commitCatalog(
            w.plans.skills.map(v=>v===s?{...v,enabled:!s.enabled,selected:false}:v),groups)),remove,box);
        }
        (buckets.get(s.category||'自由')||list).append(row);
      }
      if(rough&&!flow)list.textContent='选择模型后可创建第一个 Skill。';
      if(rough)list.after(primary);
      const main=flow?.steps.find(s=>s.featureId===id&&s.enabled!==false);
      target(primary,main,'primary',flow&&!simple?'选用模型 · '+own().find(s=>s.id===flow.planId)?.name:'选用模型',true);
      if(flow && !own().find(s=>s.id===flow.planId)?.enabled)rest.append(node('small','当前配置尚未启用，仅可保存草稿。'));
      legacyPanel(rest);
      if(!flow)return;
      const advanced=node('details');
      advanced.open=w.advanced;
      advanced.ontoggle=()=>{w.advanced=advanced.open};
      advanced.append(node('summary','高级步骤 · '+flow.steps.length+' 步 / 备选与参数'));
      if(id==='cut.copywrite')advanced.append(node('p','先识别画面或语音，再粗剪。配音服务接收剧本文本，音效服务接收镜头描述。'));
      const version=node('label','最低客户端版本'),input=node('input',null,'input');
      input.value=flow.minClientVersion||'0.1.0';
      input.oninput=()=>change(()=>flow.minClientVersion=input.value.trim(),false);
      version.append(input);advanced.append(version);
      flow.steps.forEach((step,i)=>advancedStep(advanced,step,i,flow));
      for(const [feature,title] of Object.entries(labels)){
        const add=button(title,()=>change(()=>{
          const rank=f=>['cut.vision','cut.asr',id,'cut.tts','cut.sfx.text'].indexOf(f);
          const pos=flow.steps.findIndex(s=>rank(s.featureId)>rank(feature));
          flow.steps.splice(pos>=0?pos:flow.steps.length,0,makeStep(feature));
        }));
        decorate(add,'add');advanced.append(add);
      }
      const outline=node('ol',null,'r17-outline');
      for(const [i,s] of flow.steps.entries()){
        const model=w.services.find(r=>matches(r,s.primary));
        const text=[labels[s.featureId],s.enabled===false?'已关闭':model?.model||'待选模型',
          s.dependsOn?.length?'依赖步骤 '+s.dependsOn.map(k=>flow.steps.findIndex(x=>x.id===k)+1).join('、'):'',
          s.prompt].filter(Boolean).join(' · ');
        outline.append(node('li',text));
      }
      rest.append(outline,advanced);
      const issue=validate(w)||(!w.changed && w.issues?.[flow.planId]);
      if(issue)rest.append(node('small',issue));
      const save=button('保存接口绑定',saveWorkflow);
      save.dataset.saveBinding="";save.disabled=!w.changed||!!validate(w);
      rest.append(save,node('small','步骤草稿 v'+flow.revision+(w.changed?' · 未保存':'')+' · 发布后生效'));
    };
    w.draw();

    if(warnings.length)message(warnings.join('。'));
    else if(w.pending)message(rough?'已定位模型，请核对 Skill 并确认选择。尚未保存。':'已定位模型，请确认选择。尚未保存。');
    else if(requested)message(rough?'已定位 Skill · '+requested.name+'，请核对模型后保存。':'已定位当前配置，请核对模型后保存。');
    function reveal(){
      if(token!==sequence||!current())return;
      for(const selector of ['.hh-routes','.hh-skills']){
        const list=host.querySelector(selector);
        const active=list?.querySelector('[aria-pressed=true]');
        if(active)list.scrollTop+=active.getBoundingClientRect().top-list.getBoundingClientRect().top-5;
      }
    }
    w.reveal=reveal;
    if(!sheet.sheet)sheet.addEventListener('load',reveal,{once:true});
    reveal();
  }
  async function healthTable(item,token,detail) {
    if(item.category!=='ai'||!canEdit())return;
    const endpoint='/api/v1/cut/admin/route-health';
    const result=await api(endpoint);
    if(token!==sequence||!current())return;
    const matches=result.items.filter(h=>h.featureId===item.featureId||
      item.featureId==='cut.copywrite'&&['cut.asr','cut.vision'].includes(h.featureId));
    const box=document.createElement('div');
    box.style.overflowX='auto';
    detail.append(box);
    if(!matches.length){box.textContent='尚未配置可检测的服务。';return}
    const table=document.createElement('table');
    table.className='route-health';
    box.append(table);
    const header=table.createTHead().insertRow();
    for(const label of ['服务 / 模型','目录','鉴权','模型权限','协议','试运行','耗时','最近错误','操作']){
      const th=document.createElement('th');th.textContent=label;header.append(th);
    }
    const body=table.createTBody();
    for(let h of matches){
      const row=body.insertRow();
      function draw(){
        row.replaceChildren();
        const checked=!!h.checkedAt&&!h.checkedAt.startsWith('0001');
        for(const value of [h.id+' / '+h.model,h.directory,h.auth,h.permission,h.protocol,h.trial+(h.trialAt?' · '+new Date(h.trialAt).toLocaleString():''),checked?h.ms+' ms':'未检测',h.lastError||'无'])
          row.insertCell().textContent=value;
        const controls=row.insertCell(),status=document.createElement('small');
        status.setAttribute('role','status');
        function action(label,level,disabled){
          const b=document.createElement('button');
          b.className='btn btn-ghost btn-sm';b.textContent=label;b.disabled=disabled;
          decorate(b,{local:'check',directory:'search',permission:'key',trial:'test'}[level],level!=='trial');
          b.onclick=async()=>{
            const paid=level==='trial';
            if(!['local','directory'].includes(level)&&!confirm(h.id+' / '+h.model+'\n'+(paid?
              '将使用当前登录账户按 '+h.priceMicros/1000000+' 积分/次试运行一次文本生成，可能扣费。确认执行？':
              '将携带已保存的凭据读取供应商账号目录，不发起推理。确认鉴权？')))return;
            controls.querySelectorAll('button').forEach(x=>x.disabled=true);
            status.textContent='检测中…';
            try{
              h=await api(endpoint,{method:'POST',json:{routeId:h.id,level,confirmed:!['local','directory'].includes(level),...(paid?{ticket:h.ticket,priceMicros:h.priceMicros}:{})}});
              if(token!==sequence||!current())return;
              if(workflow){
                workflow.health=workflow.health.filter(row=>row.id!==h.id).concat(h);
                if(!workflow.editing)workflow.draw();
              }
              draw();
            }catch(e){draw();row.lastChild.querySelector('small').textContent=e.message}
          };
          controls.append(b);
        }
        action('本地检查','local',false);
        action('免费探测','directory',!h.supported);
        action('鉴权与权限','permission',!h.canAuth);
        action('计费试运行','trial',!!h.trialBlock||!h.ticket||!!workflow?.locked);
        status.textContent=[...(h.issues||[]),h.configuration,h.trialBlock,checked?new Date(h.checkedAt).toLocaleString():''].filter(Boolean).join(' · ');
        controls.append(status);
      }
      draw();
    }
  }
  async function compilePanel(item,token,host){
    const path='/api/v1/webmaster/config-drafts/';
    const [flows,skills,channels,routes]=await Promise.all([
      api(flowPath+'?featureId='+encodeURIComponent(item.featureId)),api('/api/v1/cut/admin/edit-skills'),
      api('/api/v1/cut/admin/channels'),api('/api/v1/cut/admin/routes')
    ]);
    if(!current()||token!==sequence)return;
    host.className='execution-steps';
    const node=(tag,text)=>{const n=document.createElement(tag);n.textContent=text;return n};
    function field(form,title,tag,initial){
      const label=node('label',title),input=document.createElement(tag);
      input.className='input';input.value=initial||'';label.append(input);form.append(label);return input;
    }
    function submit(form,title){
      const input=document.createElement('input');input.type='submit';input.className='btn btn-primary';input.value=title;
      const wrap=node('span','');
      wrap.className='hh-submit';
      input.title=title;input.setAttribute('aria-label',title);
      wrap.append(icon(title.startsWith('查找')?'search':'check'),input);
      form.append(wrap);return input;
    }
    const form=node('form',''),out=node('div','');
    out.setAttribute('role','status');
    host.append(node('h3','编译与兼容校验'),node('p','只编译已保存的草稿，成功后保留不可变快照。不会发布、调用模型或扣费。'),form,out);
    const plan=field(form,'用户方案','select');
    if(item.featureId!=='cut.copywrite')plan.parentElement.hidden=true;
    for(const s of skills.skills.filter(s=>belongs(s,item.featureId)&&s.enabled&&flows.items.some(f=>f.planId===s.id)))plan.add(new Option(s.name,s.id));
    plan.prepend(new Option('请选择已启用且已绑定的方案',''));
    plan.value=workflow?.draft?.planId||'';
    if(!plan.value)plan.value='';
    const version=field(form,'目标客户端版本','input','6.9.18');
    const schema=field(form,'目标配置协议版本','input','1');
    schema.type='number';schema.min=0;schema.required=true;
    const features=field(form,'客户端支持的功能 ID（逗号分隔）','input');
    const base=field(form,'对比快照哈希（留空对比上次成功编译）','input');
    const prepare=()=>{
      const flow=flows.items.find(v=>v.planId===plan.value);
      features.value=[...new Set(flow?.steps.map(s=>s.featureId)||[item.featureId])].join(',');
      out.textContent=flow?'最低客户端版本 '+(flow.minClientVersion||'0.1.0')+' · '+(flows.issues?.[plan.value]||'待校验'):'请先启用本功能配置并保存模型绑定。';
    };
    const compile=submit(form,'编译并查看差异');
    plan.onchange=()=>{prepare();compile.disabled=!plan.value};
    plan.onchange();
    form.onsubmit=async e=>{
      e.preventDefault();
      if(!plan.value)return;
      if(dirty()){out.textContent='存在未保存修改，请先保存或重新读取。';return}
      const json={appId:item.appId,featureId:item.featureId,planId:plan.value,base:base.value.trim(),
        client:{version:version.value.trim(),schema:Number(schema.value),features:features.value.split(/[,，]/).map(v=>v.trim()).filter(Boolean)}};
      compile.disabled=true;out.textContent='正在校验…';
      try{
        const result=await api(path+'compile',{method:'POST',json});
        if(plan.value!==json.planId)return;
        out.replaceChildren(node('p','编译成功 · '+result.client.hash),node('p','对比版本 · '+(result.base||'首次编译')));
        out.append(node('h4','变更差异 · '+result.changes.length));
        for(const c of result.changes)out.append(node('p',c.field+'　'+(c.before||'无')+' → '+(c.after||'移除')));
        for(const [title,value] of [['管理侧配置',result.fields],['客户端安全预览',result.client]]){
          const details=node('details',''),pre=node('pre',JSON.stringify(value,null,2));
          pre.style.cssText='white-space:pre-wrap;overflow-wrap:anywhere';
          details.append(node('summary',title),pre);out.append(details);
        }
      }catch(e){out.textContent='禁止发布 · '+e.message}
      finally{compile.disabled=false}
    };
    const trace=node('form',''),matches=node('div','');
    const references=node('details','');
    references.append(node('summary','查看关联功能'),trace,matches);
    host.append(references);
    const kind=field(trace,'引用类型','select'),key=field(trace,'查找对象','select');
    for(const [v,t] of [['channel','渠道'],['model','模型'],['skill',item.featureId==='cut.copywrite'?'Skill（含间接引用）':'功能配置']])kind.add(new Option(t,v));
    kind.onchange=()=>{
      const options=kind.value==='channel'?channels.items:kind.value==='skill'?[...(skills.rules||[]),...skills.skills].filter(s=>belongs(s,item.featureId)):
        [...channels.items.flatMap(c=>c.models||[]),...routes.routes.map(r=>({id:r.model}))];
      key.replaceChildren();matches.textContent='';
      for(const [id,title] of new Map(options.map(o=>[o.id,o.name||o.displayName||o.id])))key.add(new Option(title===id?id:title+' · '+id,id));
    };
    kind.onchange();
    const lookup=submit(trace,'查找关联应用与功能');
    trace.onsubmit=async e=>{
      e.preventDefault();lookup.disabled=true;
      try{
        const result=await api(path+'references?'+new URLSearchParams({kind:kind.value,id:key.value}));
        matches.replaceChildren(...result.items.map(r=>node('p',[r.appId,r.featureId,r.planId,r.stepId||'方案关联',r.backup?'备选':'主服务',r.routeId,r.channelId||'独立账户',r.model].join(' · '))));
        if(!result.items.length)matches.textContent='未找到引用';
      }catch(e){matches.textContent=e.message}
      finally{lookup.disabled=false}
    };
  }
  async function releasePanel(item,valid,host){
    const path='/api/v1/webmaster/config-release',id=item.featureId;
    const data=await api(path);
    if(!valid()||!host.isConnected)return;
    const live=data.Live,last=data.History?.[0],own=last?.FeatureID===id;
    const pilot=['pilot','pass'].includes(live.Action);
    const report=node('p');report.setAttribute('role','status');
    const sync=node('p');
    const readStatus=async()=>{
      try{
        const {items}=await api('/api/v1/webmaster/sync-devices');
        const online=(items||[]).filter(d=>d.online);
        const ok=online.filter(d=>d.revision===live.Revision&&!d.failure);
        sync.textContent=online.length?'在线 '+online.length+' 台 · 当前修订已同步 '+ok.length+' 台 · 待同步 '+(online.length-ok.length)+' 台':'等待客户端上线并回执';
      }catch{sync.textContent='暂无设备同步权限或回执不可读'}
    };
    const refresh=button('刷新同步状态',readStatus);
    decorate(refresh,'reload',true);
    host.replaceChildren(node('h3',item.name+' · 正式修订 '+live.Revision),sync,refresh,report);
    readStatus();
    const tester=node('input',null,'input');tester.placeholder='测试账号用户 ID';tester.setAttribute('aria-label',tester.placeholder);
    if(own)tester.value=last.Tester||'';
    const command=(label,Action)=>{
      const b=button(label,async()=>{
        if(!valid()||dirty()||workflow?.pending)return message('请先保存修改并确认模型');
        const json={Action,Revision:live.Revision,Seq:data.Seq};
        if(Action==='preview'){
          if(!tester.value.trim())return report.textContent='请填写测试账号';
          if(!workflow)return report.textContent='请先读取当前功能的方案';
          const plans=workflow.plans.skills.filter(s=>belongs(s,id)&&s.enabled&&s.selected!==false&&
            (s.selected===true||workflow.items.some(f=>f.planId===s.id)));
          for(const plan of plans){
            const draft=workflow.items.find(f=>f.planId===plan.id);
            const issue=validate({...workflow,draft})||workflow.issues?.[plan.id];
            if(issue)return report.textContent=plan.name+' · '+issue;
          }
          if(!plans.length&&!confirm('当前功能没有勾选方案，发布后将全部下线，继续预览？'))return;
          Object.assign(json,{Tester:tester.value.trim(),FeatureID:id,Plans:plans.map(s=>({FeatureID:id,PlanID:s.id}))});
        }else if(!confirm(label+'？'+(Action==='rollback'?'恢复整份上一版发布清单。':'仅更新“'+item.name+'”，不影响其他功能。')))return;
        lock(true);
        try{
          await api(path,{method:'POST',json});
          if(valid()){message(label+'成功');await releasePanel(item,valid,host)}
        }catch(e){report.textContent=e.message}
        finally{lock(false)}
      });
      b.className='btn btn-primary';b.dataset.action=Action;
      decorate(b,Action==='rollback'?'back':'publish');host.append(b);
    };
    if(!pilot&&canEdit()){host.append(tester);command('检查并预览本功能','preview')}
    if(data.Preview&&own){
      const plans=(data.Preview.plans||[]).filter(p=>p.featureId===id);
      host.append(node('h3','客户端预览 · '+last.Tester));
      if(data.Preview.restricted)host.append(node('p','测试账号没有使用权限'));
      else if(!plans.length)host.append(node('p','本功能在该账号下不可见'));
      for(const p of plans){
        const card=node('article');
        card.append(node('b',[p.category,p.planName,priceText(p)].filter(Boolean).join(' · ')),node('p',p.description||p.summary));
        for(const [k,title] of Object.entries({script:'剧本',suggestion:'建议',duration:'时长',voice:'配音',sound:'声音',subtitle:'字幕'})){
          if(p.inputs?.[k]&&p.inputs[k]!=='hidden')card.append(node('span',title+(p.inputs[k]==='required'?' *':'')));
        }
        host.append(card);
      }
      host.append(node('h3','相对正式版的变化'));
      for(const row of (data.Impact||[]).filter(r=>r.FeatureID===id&&r.Status!=='保留')){
        const card=node('details'),plan=plans.find(p=>p.planId===row.PlanID);
        const text=(field,value)=>{
          if(!value)return '无';
          if(field==='方案定价'){try{return priceText({pricing:JSON.parse(value)})}catch{}}
          return value;
        };
        card.append(node('summary',row.Status+' · '+(plan?.planName||row.PlanID)));
        for(const c of row.Changes||[]){
          const change=node('p',c.field+' · '+text(c.field,c.before)+' → '+text(c.field,c.after));
          if(id!=='cut.copywrite'&&c.field.includes('Skill'))change.textContent='内部配置有变更';
          if(c.field==='方案定价')host.append(change);else card.append(change);
        }
        host.append(card);
      }
      const next={preview:['发布至测试账号','pilot'],pilot:['确认测试通过','pass'],pass:['仅发布本功能','full']}[last.Action];
      if(next&&!data.Preview.restricted)command(...next);
    }else if(pilot)host.append(node('p','其他功能正在灰度，请先在发布中心完成验收。'));
    if(live.FeatureID===id&&(pilot||live.CanRestore))command(pilot?'撤回灰度':'恢复上一版本','rollback');
    if(!canEdit()&&!own)host.append(button('前往发布中心',()=>{if(leave())switchTab('configRelease')}));
  }
  function show(selection) {
    const token=++sequence,item=record,detail=el('Detail'),nav=el('Tabs');
    const valid=()=>current()&&token===sequence;
    const basic=el('Basic');
    dialog.querySelector('[data-launch]')?.remove();
    detail.replaceChildren(basic);nav.replaceChildren();
    basic.querySelectorAll('.hh-local').forEach(n=>n.remove());
    basic.hidden=false;
    dialog.querySelector('.modal-body').scrollTop=0;
    const basicGroup=node('details');basicGroup.append(node('summary','基本信息'),basic);
    detail.append(basicGroup);basicGroup.open=item.category!=='ai';
    nav.hidden=true;
    el('Title').textContent=item.name+' · 功能配置';
    const section=(title,load)=>{
      const part=node('details'),host=node('div');
      part.append(node('summary',title),host);
      part.ontoggle=async()=>{
        if(!part.open||!valid())return;
        host.textContent='读取中…';
        try{await load(host)}catch(e){host.textContent=e.message}
      };
      return part;
    };
    const entries=section('入口与资源',async host=>{
      host.replaceChildren(...item.entries.map(e=>node('p',[e.label,e.entryId,e.source].filter(Boolean).join(' · '))));
      const q=new URLSearchParams({appId:item.appId,featureId:item.featureId});
      const {items}=await api('/api/v1/webmaster/resources?'+q);
      for(const r of items)host.append(node('p',[r.name,r.resourceId,r.origin,r.impact].join(' · ')));
    });
    if(canEdit()&&item.category==='ai'){
      const host=node('div','读取功能配置…','execution-steps hh-config');
      detail.prepend(host);

      steps(item,token,host,selection).catch(e=>host.textContent='读取配置失败 · '+e.message);
    }else if(item.category!=='ai'){
      basic.append(node('p',item.featureId.startsWith('cut.music.')?
        '使用本地或指定音乐来源，免费，不自动切换云端。云端音乐生成尚未适配。':'此功能不使用云端执行步骤。','hh-local'));
    }

    if(state.role!=='release'){
      const pricing=section(canEdit()&&item.category==='ai'?'旧版计价与用户试算':'定价与用户试算',async host=>{
        host.replaceChildren();
        const priceApi=async(url,options)=>{
          const response=await api(url,options);
          if(valid() && options?.method==='PUT'){priceDirty=false;invalidatePublish()}
          return response;
        };
        await window.featurePricing(host,item,priceApi,esc);
        if(item.featureId!=='cut.copywrite'){
          const selector=host.querySelector('#quoteScheme');
          if(selector&&selector.options.length<=1)selector.parentElement.hidden=true;
          for(const label of host.querySelectorAll('legend,label,h3,h4')){
            for(const text of label.childNodes)if(text.nodeType===Node.TEXT_NODE)
              text.textContent=text.textContent.replace('Skill 方案','功能配置');
          }
        }
        for(const submit of host.querySelectorAll('button[type=submit]')){
          decorate(submit,submit.closest('#priceForm')?'save':'search');
        }
        host.addEventListener('input',e=>{if(e.target.closest('#priceForm'))priceDirty=true});
      });
      const load=pricing.ontoggle;
      pricing.ontoggle=()=>{if(pricing.open){pricing.ontoggle=null;load()}};
      detail.append(pricing);pricing.open=state.role==='finance';
    }
    const checks=section('配置检查与接口检测',async host=>{
      const status=node('p');status.id='checkResult';status.setAttribute('role','status');
      const check=button('校验已保存配置',async()=>{
        if(dirty()){status.textContent='请先保存修改';return}
        try{
          const fresh=await read(item.featureId);
          const ids=fresh.entries.map(e=>e.entryId);
          if(fresh.revision!==item.revision)throw Error('版本已变化，请重新读取');
          if(!ids.length||ids.some(id=>!id)||new Set(ids).size!==ids.length)throw Error('入口缺失或重复');
          if(workflow){
            const issue=validate(workflow);
            if(issue)throw Error(issue);
          }
          status.textContent=ids.length+' 个入口校验通过。发布前仍需编译，未执行推理。';
        }catch(e){status.textContent=e.message}
      });
      check.id='checkFeature';
      host.replaceChildren(check,status,node('small','目录探测不代表调用成功。鉴权和计费试运行分别确认。'));
      await healthTable(item,token,host);
    });
    detail.append(checks);
    detail.append(entries);
    if(item.category==='ai'&&Object.hasOwn(protocols,item.featureId)&&state.role!=='finance'){
      const publish=section('发布更新 · 差异与客户端预览',async host=>{
        host.replaceChildren();
        if(canEdit()){
          const tools=node('details'),compile=node('div');
          tools.append(node('summary','单方案编译与引用检查'),compile);
          tools.ontoggle=()=>{if(tools.open)compilePanel(item,token,compile).catch(e=>compile.textContent=e.message)};
          host.append(tools);
        }
        if(state.allowed.includes('configRelease')){
          const release=node('div',null,'r17-release');host.prepend(release);
          await releasePanel(item,valid,release);
        }else host.prepend(node('p','请由发布岗位核对草稿并发布。'));
      });
      publish.dataset.publish='';detail.append(publish);
      const launch=button('发布更新',()=>{
        if(dirty()||workflow?.pending)return message('请先保存修改并确认模型');
        publish.open=true;publish.scrollIntoView({block:'start'});
      });
      decorate(launch,'publish');launch.className='btn btn-primary';
      el('Save').after(launch);launch.dataset.launch='';
    }
  }
  return item => {
    fill(item);
    for (const field of [name,sort,hidden,el('Save')]) field.disabled = state.role === 'finance';
    el('Save').hidden = state.role === 'finance';
    const target = state.tab === 'features' ? 'applications' : 'features';
    el('Jump').hidden = !state.allowed.includes(target);
    el('Jump').textContent = target === 'features' ? '在 AI 设置中查看' : '在应用页查看此功能';
    decorate(el('Jump'),'back');
    el('Jump').onclick = () => { if (leave()) jump(target,item.featureId); };
    dialog.showModal();
    el('Title').tabIndex=-1;el('Title').focus({preventScroll:true});
  };
};
