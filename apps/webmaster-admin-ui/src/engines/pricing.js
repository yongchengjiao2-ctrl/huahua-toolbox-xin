// UI-06：自旧后台 apps/webmaster-admin/pricing.js 迁入，只保留 featurePricing；文件尾的经营报表流水面板已改写为 React（pages/report）
window.featurePricing = async function (box, item, api, esc) {
  const path = '/api/v1/webmaster/feature-prices';
  box.textContent = '正在读取计价规则…';
  let config;
  try {
    config = await api(path + '?appId=' + encodeURIComponent(item.appId) + '&featureId=' + encodeURIComponent(item.featureId));
  } catch (e) {
    box.textContent = '价格不可用 · ' + e.message;
    return;
  }
  const {rule, scale, free, plans} = config;
  const models = config.models || [], schemes = config.schemes || [];
  if (item.appId === 'canvas' && !models.length) {
    box.textContent = '暂未登记兼容的模型服务，画布试算不可用。';
    return;
  }
  const get = id => box.querySelector('#' + id);
  const points = v => v == null ? '' : (v / scale).toFixed(6).replace(/\.?0+$/, '');
  function micros(value) {
    const text = value.trim();
    if (text === '') return null;
    if (!/^\d{1,7}(\.\d{1,6})?$/.test(text)) throw Error('请输入非负积分或用量，最多六位小数');
    const [whole, part = ''] = text.split('.');
    return Number(whole) * scale + Number(part.padEnd(6,'0'));
  }
  function date(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0,19);
  }
  const field = (id,label,value,placeholder) =>
    '<label>' + esc(label) + '<input class="input" inputmode="decimal" id="' + id +
    '" placeholder="' + esc(placeholder) + '" value="' + points(value) + '"></label>';
  const list = (items,group,title) => items.length ? '<h4>' + title + '</h4>' +
    items.map((v,i) => field(group+i,v.name + ' · ' + v.id,rule[group]?.[v.id],v.hint || '沿用上级价格')).join('') : '';
  const paid = plans.filter(p => p.id !== 'free').map(p => ({...p,hint:'套餐比例 ' + p.discountBps / 100 + '%'}));
  const units = models.length ? [...new Set([rule.unit, ...models.map(m => m.unit)])] : ['次','分钟','千字','张'];
  const options = (items, selected) => items.map(v => '<option value="' + esc(v) + '"' + (v === selected ? ' selected' : '') + '>' + esc(v) + '</option>').join('');
  const names = items => items.map(v => '<option value="' + esc(v.id) + '">' + esc(v.name) + (v.enabled ? '' : '（停用，仅试算）') + '</option>').join('');
  const tier = {development:'开发中，仅试算',free_forever:'永久免费',trial_then_paid:'试用后付费',paid_only:'付费解锁'};
  box.className = 'price-editor';
  box.innerHTML = '<p>工具权限 · ' + esc(config.toolId) + ' · ' + esc(tier[config.toolTier] || config.toolTier) +
    '<br>价格草稿 v<span id="priceRevision">' + rule.revision + '</span> · 不影响正式扣费</p>' +
    (free ? '<p>免费项目 · 固定 0 积分，不进行冻结或扣费。</p>' :
    '<form id="priceForm"><fieldset><legend>单价（积分）</legend><label>计价单位<select class="input" id="priceUnit">' +
    options(units,rule.unit) + '</select></label>' + field('priceBase','功能基础价',rule.baseMicros,'未填沿用网关单价') +
    '<small>留空沿用上级价格，基础价为 0 时整项免费。切换单位并保存将移除不匹配的覆盖价。优先采用方案价，其次为模型价、基础价。单位须与所选服务一致。</small>' +
    list(models.map(m => ({...m,name:m.name + ' · ' + points(m.micros) + ' 积分 / ' + m.unit})), 'serviceMicros','模型服务覆盖价') +
    list(schemes,'schemeMicros','关联 Skill 方案覆盖价') +
    list(paid,'memberMicros','会员固定价（替代套餐折扣）') +
    '<h4>活动价（与会员价取低，不叠加）</h4>' + field('promoPrice','活动单价',rule.promotion?.micros,'留空关闭活动') +
    '<label>开始（本地时间）<input class="input" type="datetime-local" step="1" id="promoStart" value="' + date(rule.promotion?.start) + '"></label>' +
    '<label>结束（不含）<input class="input" type="datetime-local" step="1" id="promoEnd" value="' + date(rule.promotion?.end) + '"></label>' +
    '<button class="btn btn-primary" type="submit">保存价格草稿</button></fieldset></form>') +
    '<div id="priceStatus" role="status"></div><form id="quoteForm"><fieldset><legend>按账号试算</legend>' +
    '<label>用户 ID<input class="input" id="quoteUser" required autocomplete="off"></label>' +
    (models.length ? '<label>模型服务<select class="input" id="quoteService">' + names(models) + '</select></label>' : '') +
    (schemes.length ? '<label>Skill 方案<select class="input" id="quoteScheme"></select></label>' : '') +
    (free ? '' : field('quoteUnits','预览用量（最多 1000 单位）',scale,'输入用量')) +
    '<small>使用已保存规则及个人套餐。仅预览账号权限，不激活试用，不验证设备或发起任务。</small>' +
    '<button class="btn btn-ghost" type="submit">预览最终报价</button></fieldset></form><div id="quoteResult" role="status"></div>';
  function filterServices() {
    if (!models.length) return;
    const matching = models.filter(m => m.unit === get('priceUnit').value);
    get('quoteService').innerHTML = names(matching);
    models.forEach((m,i) => { get('serviceMicros'+i).disabled = !matching.includes(m); });
    schemes.forEach((s,i) => { get('schemeMicros'+i).disabled = !matching.some(m => s.serviceIds.includes(m.id)); });
    updateSchemes();
  }
  if (!free) {
    get('priceUnit').onchange = filterServices;
    filterServices();
  }
  function updateSchemes() {
    if (get('quoteScheme')) get('quoteScheme').innerHTML = '<option value="">不选方案</option>' +
      names(schemes.filter(s => s.serviceIds.includes(get('quoteService')?.value)));
  }
  updateSchemes();
  if (get('quoteService')) get('quoteService').onchange = updateSchemes;
  const result = get('quoteResult'), status = get('priceStatus');
  let dirty = false;
  function overrides(items,group) {
    const map = Object.create(null);
    items.forEach((v,i) => {
      if (get(group+i).disabled) return;
      const price = micros(get(group+i).value);
      if (price !== null) map[v.id] = price;
    });
    return map;
  }
  if (!free) {
    const form = get('priceForm');
    form.oninput = () => { dirty = true; result.textContent = ''; status.textContent = '价格尚未保存'; };
    form.onsubmit = async event => {
      event.preventDefault();
      const fieldset = form.querySelector('fieldset');
      fieldset.disabled = true;
      try {
        const promo = micros(get('promoPrice').value);
        if (promo !== null && (!get('promoStart').value || !get('promoEnd').value)) throw Error('请填写活动开始和结束时间');
        const json = { appId:item.appId,featureId:item.featureId,revision:rule.revision,
          unit:get('priceUnit').value,baseMicros:micros(get('priceBase').value),
          serviceMicros:overrides(models,'serviceMicros'),schemeMicros:overrides(schemes,'schemeMicros'),
          memberMicros:overrides(paid,'memberMicros'),promotion:promo === null ? null : {
            micros:promo,start:new Date(get('promoStart').value).toISOString(),end:new Date(get('promoEnd').value).toISOString()
          } };
        const saved = await api(path,{method:'PUT',json});
        rule.revision = saved.revision;
        get('priceRevision').textContent = saved.revision;
        dirty = false;
        status.textContent = '价格草稿已保存，未发布';
      } catch (e) { status.textContent = e.message; }
      finally { fieldset.disabled = false; }
    };
  }
  get('quoteForm').oninput = () => { result.textContent = ''; };
  get('quoteForm').onsubmit = async event => {
    event.preventDefault();
    if (dirty) { result.textContent = '请先保存价格草稿'; return; }
    const fieldset = event.target.querySelector('fieldset');
    fieldset.disabled = true;
    try {
      const json = {appId:item.appId,featureId:item.featureId,userId:get('quoteUser').value.trim(),
        serviceId:get('quoteService')?.value || '',schemeId:get('quoteScheme')?.value || '',
        quantityMicros:free ? scale : micros(get('quoteUnits').value)};
      const {quote:q} = await api(path + '/preview',{method:'POST',json});
      if (dirty || q.revision !== rule.revision) throw Error('价格已变化，请重新读取');
      result.innerHTML = '<h4>' + esc(q.planName) + ' · ' + (q.access.allowed ? '工具已解锁' : '未获工具权限，仅试算') + '</h4>' +
        q.steps.map((s,i) => '<div><b>' + esc(s.label) + '</b> · ' + esc(s.detail) +
          (i ? ' · ' + points(s.micros) + ' 积分' : '') + '</div>').join('') +
        '<p><b>预览合计 ' + points(q.finalMicros) + ' 积分</b> · 未扣费</p>';
    } catch (e) { result.textContent = e.message; }
    finally { fieldset.disabled = false; }
  };
};
