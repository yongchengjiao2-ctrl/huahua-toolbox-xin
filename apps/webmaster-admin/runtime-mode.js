// The effective mode always comes from the authenticated administrator endpoint.
(() => {
  const base = '/api/v1/cut/admin/';
  const modePath = base+'runtime-mode';
  const labels = {off:'关闭',test:'管理员测试',live:'正式运营'};
  const warnings = {
    off:'关闭后禁止付费调用。已保存的配置会保留。',
    test:'仅指定且有权限的会员可真实调用。用户不扣积分，供应商可能收费。',
    live:'有权限的用户将真实调用模型，按发布价扣除积分，供应商可能收费。'
  };
  const dialogWarnings = {
    off:'暂停对话改片，保留模型配置。本机 MCP 可继续使用。',
    test:'站长和指定账号可以测试改片。使用 A6 渠道额度，不扣用户积分。',
    live:'对话改片开启后，所有有剪辑权限的登录用户均可调用 A6。调用消耗渠道额度，不扣用户积分。'
  };
  const byId = id => document.getElementById(id);
  const make = (tag,text,cls) => {
    const el=document.createElement(tag);
    el.textContent=text;
    if(cls)el.className=cls;
    return el;
  };
  window.hhRuntimeUsers = async (api,query) => {
    const q=query.trim();
    if(!q)return [];
    const data=await api(base+'runtime-users?q='+encodeURIComponent(q));
    if(!Array.isArray(data.items))throw Error('无法读取会员');
    return data.items.filter(x=>typeof x.id==='string' && x.id);
  };
  window.createRuntimeControls = ({api,state,openFeature,refresh}) => {
    const panel=byId('runtimePanel'),current=byId('runtimeCurrent'),apply=byId('runtimeApply');
    const choices=Array.from(panel.querySelectorAll('[data-mode]'));
    const picker=byId('runtimePicker'),query=byId('runtimeQuery'),results=byId('runtimeResults');
    const legacy=byId('legacyRoutes'),list=byId('legacyList'),feedback=byId('legacyStatus');
    const decision=byId('modeDecision'),consent=byId('runtimeConsent').querySelector('input');
    const confirmMode=byId('runtimeConfirm'),confirmDelete=byId('legacyConfirm');
    const superUser=()=>!!state.token && state.role==='super';
    const canManage=()=>!!state.token && ['super','ai'].includes(state.role);
    let epoch=0, readSeq=0, searchSeq=0, timer, active, draft, member, waiting=false, deleting=false, routes=[];
    function clearSearch(){
      clearTimeout(timer);searchSeq++;
      query.value='';results.replaceChildren();
    }
    function reset(){
      epoch++;readSeq++;list.inert=false;
      if(decision.open)decision.close('cancel');
      active=draft=member=null;routes=[];consent.checked=false;
      panel.hidden=legacy.hidden=true;
      waiting=deleting=false;
      current.textContent=byId('runtimeSelected').textContent=feedback.textContent='';
      clearSearch();list.replaceChildren();
      byId('decisionBody').textContent='';
    }
    function ask(title,body,remove=false,live=false){
      if(decision.open)return Promise.resolve(false);
      byId('decisionTitle').textContent=title;
      byId('decisionBody').textContent=body;
      byId('runtimeConsent').hidden=!live;
      byId('runtimeConsent').lastChild.textContent=active?.dialogOnly?'我确认向有剪辑权限的用户开放真实模型调用':'我确认开启真实调用和积分扣费';
      consent.checked=false;
      confirmMode.hidden=remove;confirmDelete.hidden=!remove;
      confirmMode.disabled=live;
      confirmMode.textContent=live?'确认正式运营':'确认切换';
      consent.onchange=()=>confirmMode.disabled=live&&!consent.checked;
      byId('decisionCancel').onclick=()=>decision.close('cancel');
      confirmMode.onclick=()=>{if(!remove&&(!live||consent.checked))decision.close('confirm')};
      confirmDelete.onclick=()=>{if(remove)decision.close('confirm')};
      return new Promise(resolve=>{
        decision.returnValue='cancel';
        decision.addEventListener('close',()=>{
          byId('decisionBody').textContent='';
          resolve(decision.returnValue==='confirm');
        },{once:true});
        decision.showModal();
      });
    }
    const memberLabel = m => [...new Set([m.displayName,m.username,m.id].filter(Boolean))].join(' · ');
    const editable=()=>superUser() && active?.managed===true && !active.hardLocked && !waiting;
    function render(note=''){
      const locked=active && (!active.managed||active.hardLocked);
      current.textContent=active?'当前 · '+labels[active.mode]+(active.mode==='test'?' · '+active.testerId:'') : waiting?'正在读取…':'状态未知';
      current.dataset.active=active?.mode||'';
      for(const b of choices){
        const small=b.querySelector('small');
        if(small) {
          small.dataset.original??=small.textContent;
          small.textContent=active?.dialogOnly?({off:'暂停对话改片',test:'站长和指定测试账号',live:'所有有剪辑权限的用户'})[b.dataset.mode]:small.dataset.original;
        }
        b.disabled=!editable();
        b.setAttribute('aria-pressed',String(draft===b.dataset.mode));
      }
      picker.hidden=draft!=='test'||!!locked;
      query.disabled=!editable();
      byId('runtimeSelected').textContent=member?'已选 '+([...new Set([member.displayName,member.username].filter(Boolean))].join(' · ')||member.id):'请选择一名会员';
      const changed=active && (active.mode!==draft || draft==='test'&&member?.id!==active.testerId);
      apply.disabled=!editable()||!changed||draft==='test'&&!member;
      byId('runtimeReload').disabled=waiting;
      const fixed=locked?'部署策略固定，后台不可切换。':'';
      byId('runtimeNotice').textContent=[note,fixed,(active?.dialogOnly?dialogWarnings:warnings)[draft]].filter(Boolean).join(' ');
    }
    async function read(note=''){
      if(!superUser())return;
      const ticket=++readSeq;
      const selected=member;
      waiting=true;active=draft=member=null;clearSearch();render();
      try{
        const data=await api(modePath);
        if(ticket!==readSeq||!superUser())return;
        if(!Object.hasOwn(labels,data.mode)||!Number.isSafeInteger(data.rev)||data.rev<0||
           data.mode==='test'&&!data.testerId)throw Error('运行模式数据无效');
        active=data;draft=data.mode;
        if(draft==='test'){
          member=selected?.id===data.testerId?selected:{id:data.testerId};
          // Resolve the stored ID without blocking an administrator from switching off.
          if(!member.username){
            const saved=member;
            window.hhRuntimeUsers(api,data.testerId).then(rows=>{
              if(ticket!==readSeq||member!==saved||!superUser()||waiting)return;
              member=rows.find(u=>u.id===data.testerId)||saved;
              render(note);
            }).catch(()=>{ /* the saved ID remains visible */ });
          }
        }
      }catch(e){
        note='读取失败，请刷新核对。'+e.message;
      }finally{
        if(ticket===readSeq){waiting=false;render(note)}
      }
    }
    function start(){
      reset();
      if(superUser()){panel.hidden=false;read()}
    }
    byId('runtimeReload').onclick=()=>read();
    for(const b of choices)b.onclick=()=>{
      if(!editable()||draft===b.dataset.mode)return;
      clearSearch();draft=b.dataset.mode;
      member=draft!=='test'?null:active.mode==='test'?{id:active.testerId}:active.dialogOnly?state.adminUser:null;
      render();
      if(draft==='test')query.focus();
    };
    query.oninput=()=>{
      clearTimeout(timer);
      const seq=++searchSeq, q=query.value.trim();
      member=null;results.replaceChildren();render();
      if(!q||!editable()||draft!=='test')return;
      const valid=()=>seq===searchSeq&&editable()&&draft==='test';
      results.textContent='正在查找…';
      timer=setTimeout(async()=>{
        try{
          const rows=await window.hhRuntimeUsers(api,q);
          if(!valid())return;
          results.textContent=rows.length?'':'未找到可选会员';
          for(const user of rows){
            const b=make('button','','runtime-member');
            b.type='button';b.dataset.member=user.id;
            b.append(make('span',memberLabel(user)));
            b.onclick=()=>{
              if(!valid())return;
              member=user;clearSearch();render();apply.focus();
            };
            results.append(b);
          }
        }catch(e){if(valid())results.textContent='搜索失败，请重试。'+e.message}
      },250);
    };
    apply.onclick=async()=>{
      if(!editable()||apply.disabled)return;
      const ticket=epoch, mode=draft, testerId=mode==='test'?member.id:'';
      const body=(testerId?'指定会员：'+memberLabel(member)+'。':'')+(active?.dialogOnly?dialogWarnings:warnings)[mode];
      if(!await ask('切换到「'+labels[mode]+'」？',body,false,mode==='live'))return;
      if(ticket!==epoch||!editable()||mode!==draft||testerId!==(member?.id||''))return;
      waiting=true;render('正在保存…');
      try{
        const json={mode,testerId,rev:active.rev};
        if(mode==='live')json.confirmLive=true;
        await api(modePath,{method:'PUT',json});
        if(ticket===epoch)await read();
      }catch(e){
        if(ticket===epoch)await read(e.status===409?'配置已变化，已重新读取，请再次确认。':'切换未确认。'+e.message);
      }
    };
    function showLegacy(items,features){
      legacy.hidden=!canManage();
      if(legacy.hidden)return;
      routes=(items||[]).filter(r=>!r.useChannelKey && !r.managedBinding && r.id);
      byId('legacyCount').textContent=items?'（'+routes.length+'）':'';
      list.textContent=!items?'配置读取失败，请刷新功能':routes.length?'':'暂无旧配置';
      for(const r of routes){
        const f=features.find(f=>f.featureId===r.featureId);
        const row=make('div','','legacy-item');
        const name=make('div','');
        name.append(make('strong',r.name||r.id),make('small',[f?.name||r.featureId,r.model,r.enabled?'已启用':'已停用'].filter(Boolean).join(' · ')));
        row.append(name);
        if(f){
          const jump=make('button','查看与换绑','btn btn-soft btn-sm');
          jump.type='button';jump.onclick=()=>openFeature(f.featureId,{routeId:r.id});
          row.append(jump);
        }
        if(superUser()){
          const remove=make('button','','btn btn-sm legacy-delete');
          remove.append(make('span','删除'));
          remove.type='button';remove.dataset.removeRoute=r.id;
          remove.setAttribute('aria-label','删除旧配置 '+(r.name||r.id));
          remove.onclick=()=>removeLegacy(r);
          row.append(remove);
        }
        list.append(row);
      }
    }
    async function removeLegacy(route){
      const r=routes.find(x=>x.id===route?.id);
      if(!r||!superUser()||deleting)return false;
      const ticket=epoch;
      const ok=await ask('删除旧配置？',[r.name,r.model,r.id].filter(Boolean).join(' · ')+'。仅删除这条旧配置，保留渠道及其他绑定。',true);
      if(!ok||ticket!==epoch||!superUser()||!routes.includes(r)||deleting)return false;
      deleting=true;
      list.inert=true;
      feedback.textContent='正在删除…';
      try{
        const result=await api(base+'legacy-routes/delete',{method:'POST',json:{routeId:r.id}});
        if(ticket!==epoch||!superUser())return false;
        if(!result.ok||result.routeId!==r.id)throw Error('删除结果待核验，请刷新');
        if(!byId('featureDialog').open){
          await refresh();
          if(superUser() && !legacy.hidden)feedback.textContent='已删除旧配置。';
        }
        return true;
      }catch(e){
        if(ticket===epoch)feedback.textContent=e.status===409?
          e.message+' 请在「查看与换绑」中替换模型或解除引用，发布更新后重试。':e.message;
        return false;
      }finally{
        deleting=false;list.inert=false;
      }
    }
    window.hhDeleteLegacy=removeLegacy;
    return {reset,start,showLegacy};
  };
})();
