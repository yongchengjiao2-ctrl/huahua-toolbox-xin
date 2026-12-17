/* The two navigation entries mount this same editor. Only presentation drafts are writable. */
window.createFeatureEditor = function ({api, esc, state, saved, jump, switchTab, openModelConnections}) {
  const el = id => document.getElementById('feature' + id);
  const dialog = el('Dialog');
  const name = document.getElementById('draftName');
  const sort = document.getElementById('draftSort');
  const hidden = document.getElementById('draftHidden');
  const path = '/api/v1/webmaster/features';
  const tabs = ['基础信息', '流程', '模型', 'Skill', '计费', '测试', '发布'];
  let record, sequence = 0, busy = false;
  const message = text => { el('Message').textContent = text; };
  const current = () => dialog.open && record;
  function dirty() {
    return name.value !== record.name || sort.value !== String(record.sort) || hidden.checked !== record.hidden;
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

  // Use only existing administration and read-only catalog APIs. No connection or inference calls.
  async function references(item, index, token) {
    const detail = el('Detail');
    const canConfigure = state.allowed.includes('skills');
    if (!canConfigure) {
      detail.textContent = '当前岗位无权读取渠道或 Skill 配置。';
      return;
    }
    const [routes, live, skills] = await Promise.all([
      api('/api/v1/cut/admin/routes'),
      api('/api/v1/cut/ai/catalog'),
      index === 3 ? api('/api/v1/cut/admin/edit-skills') : null
    ]);
    if (!current() || token !== sequence) return;
    const visible = new Set(live.capabilities.flatMap(c => c.services.filter(s => s.featureId === item.featureId).map(s => s.id)));
    const services = routes.routes.filter(r => r.featureId === item.featureId);
    const locked = routes.locked || live.billingLocked;
    const reason = r => !r.enabled ? '已停用' : locked ? '计费锁定，不可用' :
      !visible.has(r.id) ? '未进入可用目录' : '目录可见，未实测';
    if (index === 3) {
      const refs = skills.skills.filter(s => s.serviceIds?.some(id => services.some(r => r.id === id)));
      detail.innerHTML = '<p>按服务 ID 查找显式引用，通用 Skill 不自动绑定。</p>' +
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
  async function show(index) {
    const token = ++sequence;
    const item = record;
    const detail = el('Detail');
    const basic = index === 0;
    Array.from(el('Tabs').children).forEach((b,i) => b.setAttribute('aria-pressed', String(i === index)));
    el('Basic').hidden = !basic;
    detail.replaceChildren();
    if (basic) return;
    if (index === 1) {
      const route = [item.capability,item.mode].filter(Boolean).join(' / ');
      detail.innerHTML = '<p>' + esc(route ? '剪辑网关 · ' + route : '客户端直接处理') + ' · 自定义流程尚未接入</p>' +
        item.entries.map(e => '<p><b>' + esc(e.label) + '</b><br><code>' + esc(e.entryId) + '</code><br>' + esc(e.source) + '</p>').join('');
      try {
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
      detail.innerHTML = '<p>仅检查已保存的功能 ID、版本及入口，不调用模型，不扣费。</p><button id="checkFeature" class="btn btn-ghost">校验已保存配置</button><p role="status" id="checkResult"></p>';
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
    } else if (index === 6) {
      detail.innerHTML = '<p>当前只有草稿编辑权限。发布链路尚未接入，修改不会下发客户端。</p><button class="btn btn-ghost" disabled>发布不可用</button>';
    } else if (item.category !== 'ai') {
      detail.textContent = '此功能不使用云端模型或剪辑 Skill。';
    } else {
      detail.textContent = '正在读取剪辑网关…';
      try { await references(item,index,token); }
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
