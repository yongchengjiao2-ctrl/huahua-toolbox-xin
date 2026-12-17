/* The two navigation entries mount this same editor. Presentation and execution drafts have independent revisions. */
window.createFeatureEditor = function ({api, esc, state, saved, jump, switchTab, openModelConnections}) {
  const el = id => document.getElementById('feature' + id);
  const dialog = el('Dialog');
  const name = document.getElementById('draftName');
  const sort = document.getElementById('draftSort');
  const hidden = document.getElementById('draftHidden');
  const path = '/api/v1/webmaster/features';
  const tabs = ['基础信息', '流程', '模型', 'Skill', '计费', '测试', '发布'];
  const flowPath='/api/v1/cut/admin/workflows';
  let record, workflow, sequence = 0, busy = false;
  const message = text => { el('Message').textContent = text; };
  const current = () => dialog.open && record;
  function dirty() {
    return workflow?.changed || name.value !== record.name || sort.value !== String(record.sort) || hidden.checked !== record.hidden;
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
    workflow = null;
    record = item;
    name.value = item.name;
    sort.value = item.sort;
    hidden.checked = item.hidden;
    el('Title').textContent = item.name;
    el('Identity').textContent = item.featureId + ' · ' + (item.revision ? '草稿 v' + item.revision : '初始配置');
    message('');
    show(0);
  }
  function lock(value) {
    busy = value;
    for (const control of [name,sort,hidden,el('Save'),el('Reload'),el('Jump'),el('Close')]) control.disabled = value || (state.role === 'finance' && [name,sort,hidden,el('Save')].includes(control));
  }
  async function sync(save) {
    if (busy) return;
    if (save && workflow?.changed) return saveWorkflow();
    if (!save && dirty() && !confirm('重新读取将舍弃未保存的修改，继续？')) return;
    if (save && (!name.value.trim() || !sort.checkValidity())) {
      show(0);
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
    lock(true);
    message('正在保存步骤…');
    try {
      const saved=await api(flowPath,{method:'PUT',json:editor.draft});
      if (workflow!==editor) return;
      editor.items=editor.items.filter(x=>x.planId!==saved.planId).concat(saved);
      delete editor.issues[saved.planId];
      editor.draft=structuredClone(saved);
      editor.changed=false;
      editor.draw();
      message('步骤已保存 v'+saved.revision+'，未发布。'+(dirty()?'基础信息另有修改待保存。':''));
    } catch(e) { message(e.message); }
    finally {lock(false);}
  }
  async function steps(item,token,host) {
    if(!state.allowed.includes('skills')||item.category!=='ai')return;
    if(!workflow) {
      const [flows,plans,services]=await Promise.all([
        api(flowPath+'?featureId='+encodeURIComponent(item.featureId)),
        api('/api/v1/cut/admin/edit-skills'),api('/api/v1/cut/admin/routes')
      ]);
      if(!current()||token!==sequence)return;
      workflow={...flows,plans,services:services.routes,changed:false};
    }
    host.className='execution-steps';
    const w=workflow;
    const labels={[item.featureId]:item.name};
    if(item.featureId==='cut.copywrite')Object.assign(labels,{'cut.asr':'语音转写','cut.vision':'画面识别'});
    const node=(tag,text,cls)=>{const n=document.createElement(tag);n.textContent=text||'';if(cls)n.className=cls;return n;};
    const button=(text,action)=>{
      const b=node('button',text,'btn btn-ghost btn-sm');
      b.type='button';b.onclick=()=>{if(!busy)action()};return b;
    };
    const change=(fn,draw=true)=>{if(busy)return;fn();w.changed=true;message('步骤有修改待保存');if(draw)w.draw();};
    function select(box,label,options,value,fn) {
      const l=node('label',label,'field'),input=node('select','','input');
      if(!value||!options.some(([id])=>id===value))input.add(new Option(value?'已失效 · '+value:'请选择',''));
      for(const [id,name] of options)input.add(new Option(name,id));
      input.value=options.some(([id])=>id===value)?value:'';
      input.onchange=()=>{if(!busy&&input.value)fn(input.value);else w.draw()};
      l.append(input);box.append(l);
    }
    const fresh=planId=>structuredClone(w.items.find(x=>x.planId===planId)||{featureId:item.featureId,planId,revision:0,steps:[]});
    function target(box,step,key,title) {
      const choices=w.services.filter(r=>r.featureId===step.featureId);
      const pin=r=>({routeId:r.id,accountId:r.accountId,supplierId:r.baseUrl,model:r.model});
      const options=choices.map(r=>[r.id,[r.name,r.id,r.accountId,r.model,r.enabled?'已启用':'停用'].join(' · ')]);
      const selected=step[key];
      const matched=choices.find(r=>r.id===selected?.routeId&&r.accountId===selected.accountId&&r.model===selected.model&&r.baseUrl===selected.supplierId);
      select(box,title,options,matched?.id,id=>change(()=>step[key]=pin(choices.find(r=>r.id===id))));
      if(selected)box.append(node('small',(matched?'':'绑定已变化，请重选 · ')+[selected.routeId,selected.accountId,selected.supplierId,selected.model].join(' · ')));
    }
    function card(step,i,flow) {
      const box=node('fieldset'),list=flow.steps;
      box.append(node('legend','步骤 '+(i+1)+' · '+labels[step.featureId]));
      select(box,'执行能力',Object.entries(labels),step.featureId,id=>change(()=>{
        step.featureId=id;step.parameters={};delete step.primary;delete step.backup;
      }));
      target(box,step,'primary','主服务 · 账户与模型');
      const plan=w.plans.skills.find(s=>s.id===flow.planId);
      select(box,'执行 Skill',[plan,...w.plans.rules].filter(Boolean).map(s=>[s.id,s.name+' · '+s.id+' v'+s.version]),step.skillId,id=>change(()=>step.skillId=id));
      if(['cut.copywrite','cut.vision','cut.agent','cut.title','cut.translate'].includes(step.featureId)){
        step.parameters??={};
        for(const [key,label,max,min] of [['temperature','Temperature',2,0],['max_tokens','最大输出 token',4096,1]]){
          const l=node('label',label,'field'),input=node('input','','input');
          input.type='number';input.min=min;input.max=max;input.step=min?'1':'any';input.placeholder='留空沿用模型参数';
          input.value=step.parameters[key]??'';
          input.oninput=()=>change(()=>{if(input.value==='')delete step.parameters[key];else step.parameters[key]=Number(input.value)},false);
          l.append(input);box.append(l);
        }
      }
      select(box,'失败策略',[['stop','停止执行'],['fallback','仅切换至指定备选一次']],step.onFailure,v=>change(()=>{step.onFailure=v;if(v==='stop')delete step.backup}));
      if(step.onFailure==='fallback')target(box,step,'backup','备选服务 · 账户与模型');
      const move=to=>change(()=>list.splice(to,0,list.splice(i,1)[0]));
      if(i)box.append(button('上移',()=>move(i-1)));
      if(i+1<list.length)box.append(button('下移',()=>move(i+1)));
      box.append(button('移除步骤',()=>change(()=>list.splice(i,1))));
      return box;
    }
    w.draw=()=>{
      host.replaceChildren(node('h3','方案执行步骤'),node('p',(w.locked?'计费锁定，仅可编辑草稿。':'保存不会调用模型。')+'未绑定时停止，不使用全局默认。'));
      const flow=w.draft;
      const options=w.plans.skills.map(s=>[s.id,s.name+' · '+s.id+(s.enabled?'':' · 已停用')+(w.items.some(f=>f.planId===s.id)?' · 已配置':'')]);
      select(host,'用户方案',options,flow?.planId,id=>{
        if(w.changed&&!confirm('切换将放弃未保存的步骤，继续？'))return w.draw();
        w.changed=false;w.draft=fresh(id);message('');w.draw();
      });
      if(!flow)return;
      host.append(node('p','步骤草稿 v'+flow.revision+' · '+flow.steps.length+' 步 '+(w.issues[flow.planId]||'')));
      const version=node('label','最低客户端版本（x.y.z）','field'),input=node('input','','input');
      input.value=flow.minClientVersion||'0.1.0';
      input.oninput=()=>change(()=>flow.minClientVersion=input.value.trim(),false);
      version.append(input);host.append(version);
      flow.steps.forEach((s,i)=>host.append(card(s,i,flow)));
      for(const [id,title] of Object.entries(labels))host.append(button('＋ '+title,()=>change(()=>flow.steps.push({
        id:'step-'+crypto.randomUUID(),featureId:id,skillId:flow.planId,parameters:{},onFailure:'stop'
      }))));
      host.append(button('保存执行步骤',saveWorkflow));
    };
    w.draw();
  }
  // Use only existing administration and read-only catalog APIs. No connection or inference calls.
  async function references(item, index, token) {
    const detail = el('Detail');
    const canConfigure = state.allowed.includes('skills');
    if (!canConfigure) {
      detail.textContent = '当前岗位无权读取渠道或 Skill 配置。';
      return;
    }
    const [routes, live, skills, flows] = await Promise.all([
      api('/api/v1/cut/admin/routes'),
      api('/api/v1/cut/ai/catalog'),
      index === 3 ? api('/api/v1/cut/admin/edit-skills') : null,
      index === 3 ? api(flowPath+'?featureId='+encodeURIComponent(item.featureId)) : null
    ]);
    if (!current() || token !== sequence) return;
    const visible = new Set(live.capabilities.flatMap(c => c.services.filter(s => s.featureId === item.featureId).map(s => s.id)));
    const services = routes.routes.filter(r => r.featureId === item.featureId);
    const locked = routes.locked || live.billingLocked;
    const reason = r => !r.enabled ? '已停用' : locked ? '计费锁定，不可用' :
      !visible.has(r.id) ? '未进入可用目录' : '目录可见，未实测';
    if (index === 3) {
      const refs = skills.skills.filter(s => flows.items.some(f=>f.planId===s.id)||s.serviceIds?.some(id => services.some(r => r.id === id)));
      detail.innerHTML = '<p>列出步骤方案和已关联此功能服务的 Skill。</p>' +
        (refs.length ? refs.map(s => '<p>' + esc(s.name) + ' · ' + esc(s.id) + ' · ' + (s.enabled ? '已启用，未实测' : '已停用') + '</p>').join('') :
        '<p>未绑定专用 Skill，当前不可用。</p>') +
        '<button class="btn btn-ghost" id="toSkillDesk">查看剪辑 Skill 目录</button>';
      document.getElementById('toSkillDesk').onclick = () => { if (leave()) switchTab('skills'); };
      return;
    }
    const rows = services.map(r => {
      const label = (r.model || '模型未配置') + ' · ' + (r.channelId || '独立配置');
      return '<p><b>' + esc(r.name) + '</b> · ' + esc(r.id) + '<br>' + esc(label) + ' · ' + reason(r) + '</p>';
    });
    detail.innerHTML = (rows.join('') || '<p>未接入匹配服务，当前不可用。</p>') +
      '<button class="btn btn-ghost" id="toCutRoutes">查看剪辑 API 配置</button>';
    document.getElementById('toCutRoutes').onclick = () => { if (leave()) openModelConnections(null,true); };
  }
  async function healthTable(item,token,detail) {
    if(item.category!=='ai'||!state.allowed.includes('skills'))return;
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
        const checked=!h.checkedAt.startsWith('0001');
        for(const value of [h.id+' / '+h.model,h.directory,h.auth,h.permission,h.protocol,h.trial+(h.trialAt?' · '+new Date(h.trialAt).toLocaleString():''),checked?h.ms+' ms':'未检测',h.lastError||'无'])
          row.insertCell().textContent=value;
        const controls=row.insertCell(),status=document.createElement('small');
        status.setAttribute('role','status');
        function action(label,level,disabled){
          const b=document.createElement('button');
          b.className='btn btn-ghost btn-sm';b.textContent=label;b.disabled=disabled;
          b.onclick=async()=>{
            const paid=level==='trial';
            if(level!=='directory'&&!confirm(h.id+' / '+h.model+'\n'+(paid?
              '将使用当前登录账户按 '+h.priceMicros/1000000+' 积分/次试运行一次文本生成，可能扣费。确认执行？':
              '将携带已保存的凭据读取供应商账号目录，不发起推理。确认鉴权？')))return;
            controls.querySelectorAll('button').forEach(x=>x.disabled=true);
            status.textContent='检测中…';
            try{
              h=await api(endpoint,{method:'POST',json:{routeId:h.id,level,confirmed:level!=='directory',...(paid?{ticket:h.ticket,priceMicros:h.priceMicros}:{})}});
              draw();
            }catch(e){draw();row.lastChild.querySelector('small').textContent=e.message}
          };
          controls.append(b);
        }
        action('免费探测','directory',!h.supported);
        action('鉴权与权限','permission',!h.canAuth);
        action('计费试运行','trial',!!h.trialBlock);
        status.textContent=[h.trialBlock,checked?new Date(h.checkedAt).toLocaleString():''].filter(Boolean).join(' · ');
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
      form.append(input);return input;
    }
    const form=node('form',''),out=node('div','');
    out.setAttribute('role','status');
    host.append(node('h3','编译与兼容校验'),node('p','只编译已保存的草稿，成功后保留不可变快照。不会发布、调用模型或扣费。'),form,out);
    const plan=field(form,'用户方案','select');
    for(const s of skills.skills)plan.add(new Option(s.name+' · '+s.id+(flows.items.some(f=>f.planId===s.id)?'':' · 未绑定'),s.id));
    plan.value=workflow?.draft?.planId||flows.items[0]?.planId||plan.value;
    const version=field(form,'目标客户端版本','input','0.1.0');
    const schema=field(form,'目标配置协议版本','input','1');
    schema.type='number';schema.min=0;schema.required=true;
    const features=field(form,'客户端支持的功能 ID（逗号分隔）','input');
    const base=field(form,'对比快照哈希（留空对比上次成功编译）','input');
    const prepare=()=>{
      const flow=flows.items.find(v=>v.planId===plan.value);
      features.value=[...new Set(flow?.steps.map(s=>s.featureId)||[item.featureId])].join(',');
      out.textContent=flow?'最低客户端版本 '+(flow.minClientVersion||'0.1.0')+' · '+(flows.issues[plan.value]||'待校验'):'请先在流程页绑定执行步骤。';
    };
    plan.onchange=prepare;prepare();
    const compile=submit(form,'编译并查看差异');
    form.onsubmit=async e=>{
      e.preventDefault();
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
    host.append(node('h3','跨功能反向引用'),trace,matches);
    const kind=field(trace,'引用类型','select'),key=field(trace,'查找对象','select');
    for(const [v,t] of [['channel','渠道'],['model','模型'],['skill','Skill（含间接引用）']])kind.add(new Option(t,v));
    kind.onchange=()=>{
      const options=kind.value==='channel'?channels.items:kind.value==='skill'?[...skills.rules,...skills.skills]:
        [...channels.items.flatMap(c=>c.models),...routes.routes.map(r=>({id:r.model}))];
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
  async function show(index) {
    if(busy && index!==0)return;
    const token = ++sequence;
    const item = record;
    const detail = el('Detail');
    const basic = index === 0;
    Array.from(el('Tabs').children).forEach((b,i) => b.setAttribute('aria-pressed', String(i === index)));
    el('Basic').hidden = !basic;
    detail.replaceChildren();
    if (basic) return;
    if (index === 1) {
      const host=document.createElement('div');
      const route = [item.capability,item.mode].filter(Boolean).join(' / ');
      detail.innerHTML = '<p>' + esc(route ? '剪辑网关 · ' + route : '客户端直接处理') + '</p>' +
        item.entries.map(e => '<p><b>' + esc(e.label) + '</b><br><code>' + esc(e.entryId) + '</code><br>' + esc(e.source) + '</p>').join('');
      try {
        detail.prepend(host);
        steps(item,token,host).catch(e=>host.textContent=e.message);
        const q = new URLSearchParams({appId:item.appId,featureId:item.featureId});
        const {items} = await api('/api/v1/webmaster/resources?' + q);
        if (!current() || token !== sequence) return;
        detail.insertAdjacentHTML('beforeend', '<h3>关联资源</h3>' + (items.map(r =>
          '<p><b>' + esc(r.name) + '</b> · <code>' + esc(r.resourceId) + '</code><br>' +
          esc(r.origin) + '<br>' + esc(r.impact) + '</p>').join('') || '暂无关联资源'));
      } catch (e) {
        if (current() && token === sequence) detail.append('资源读取失败，请重试。');
      }
    } else if (index === 4) {
      if (state.role === 'release') {
        detail.textContent = '当前岗位无权读取价格草稿。';
        return;
      }
      const box = document.createElement('div');
      detail.append(box);
      await window.featurePricing(box,item,api,esc);
    } else if (index === 5) {
      detail.innerHTML = '<p>配置校验只检查功能 ID、版本及入口。免费探测不带凭据，目录可达不代表推理成功。鉴权和计费试运行需分别确认。</p><button id="checkFeature" class="btn btn-ghost">校验已保存配置</button><p role="status" id="checkResult"></p>';
      document.getElementById('checkFeature').onclick = async () => {
        const result = document.getElementById('checkResult');
        try {
          const fresh = await read(item.featureId);
          if (fresh.revision !== item.revision) throw Error('版本已变化，请重新读取');
          const ids = fresh.entries.map(e => e.entryId);
          if (!ids.length || ids.some(id => !id) || new Set(ids).size !== ids.length) throw Error('入口缺失或重复');
          result.textContent = '版本与 ' + ids.length + ' 个入口校验通过。未执行推理。';
        } catch (e) { result.textContent = e.message; }
      };
      try{await healthTable(item,token,detail)}
      catch(e){if(token===sequence)detail.append('检测记录读取失败 · '+e.message)}
    } else if (index === 6) {
      detail.innerHTML = '<p>此处仅生成预览快照，客户端保持原版本。</p><button class="btn btn-ghost" disabled>发布不可用</button>';
      if(item.category==='ai'&&state.allowed.includes('skills')){
        const host=document.createElement('div');detail.prepend(host);
        try{await compilePanel(item,token,host)}catch(e){host.textContent='读取草稿失败 · '+e.message}
      }
    } else if (item.category !== 'ai') {
      detail.textContent = '此功能不使用云端模型或剪辑 Skill。';
    } else {
      detail.textContent = '正在读取剪辑网关…';
      try {
        await references(item,index,token);
        if(index===2&&token===sequence){
          const host=document.createElement('div');detail.prepend(host);
          await steps(item,token,host);
        }
      }
      catch (e) { if (token === sequence) detail.textContent = '配置暂不可用 · ' + e.message; }
    }
  }
  tabs.forEach((text,i) => {
    const b = document.createElement('button');
    b.className = 'btn btn-ghost btn-sm';
    b.textContent = text;
    b.onclick = () => show(i);
    el('Tabs').append(b);
  });
  return item => {
    fill(item);
    for (const field of [name,sort,hidden,el('Save')]) field.disabled = state.role === 'finance';
    el('Save').hidden = state.role === 'finance';
    const target = state.tab === 'features' ? 'applications' : 'features';
    el('Jump').hidden = !state.allowed.includes(target);
    el('Jump').textContent = target === 'features' ? '在 AI 中心查看此功能' : '在应用页查看此功能';
    el('Jump').onclick = () => { if (leave()) jump(target,item.featureId); };
    dialog.showModal();
    name.focus();
  };
};
