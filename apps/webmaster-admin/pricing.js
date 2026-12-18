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

// Finance-only ledger. Reuse the report dates, app, account ID and model.
document.addEventListener('DOMContentLoaded', () => {
  const filters = document.querySelector('#businessFilters');
  const report = document.querySelector('#businessResults');
  if (!filters || !report) return;
  const panel = document.createElement('details');
  panel.className = 'report-guide';
  panel.innerHTML = `<summary>积分流水与账单导出</summary>
    <p class="muted">沿用上方日期、用户 ID、应用和模型。余额为当前值，按功能、应用或模型筛选时不显示。成本与利润仅列已核账金额。</p>
    <form style="display:flex;flex-wrap:wrap;gap:8px;align-items:end">
      <label>用户名、昵称或账号<input class="input" name="search"></label>
      <label>功能 ID<input class="input" name="featureId" placeholder="cut.copywrite"></label>
      <label>Skill ID<input class="input" name="skillId"></label>
      <button class="btn btn-primary">查询流水</button>
      <button class="btn" type="button" data-export>导出全部匹配 CSV</button>
    </form>
    <p aria-live="polite"></p><div class="table-wrap"></div>
    <button type="button" class="btn" data-prev disabled>上一页</button>
    <button type="button" class="btn" data-next disabled>下一页</button>`;
  filters.after(panel);
  const find = s => panel.querySelector(s), form = find('form'), box = find('div');
  const info = find('[aria-live]'), prev = find('[data-prev]'), next = find('[data-next]');
  const pts = n => (n / 1e6).toLocaleString('zh-CN',{maximumFractionDigits:6});
  const money = n => n == null ? '待核账' : '¥' + (n / 100).toFixed(2);
  const date = v => v ? new Date(v).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai'}) : '—';
  const kinds = {reserve:'冻结',settle:'结算',refund:'解冻返还',credited:'到账',points_refund:'退分',cash_refund:'现金退款',admin_grant:'赠送',promotion:'活动赠分',membership_gift:'会员赠分',support_compensation:'客服补偿'};
  let version = 0, page = 1;
  function clear() {
    version++;
    box.replaceChildren();
    info.textContent = '';
    next.disabled = prev.disabled = true;
  }
  new MutationObserver(clear).observe(report,{childList:true});
  filters.addEventListener('input',clear);
  form.addEventListener('input',clear);
  async function read(number, download = false) {
    if (!filters.reportValidity()) return;
    const {api,esc,state} = window.hhAI;
    const q = new URLSearchParams(new FormData(filters));
    for (const [k,v] of new FormData(form)) q.set(k,v.trim());
    q.set('view','ledger');
    q.set('page',number);
    const url = '/api/v1/webmaster/business-report?' + q;
    const ticket = ++version, token = state.token;
    const valid = () => ticket === version && token === state.token && state.tab === 'businessReport';
    info.textContent = '正在读取账单…';
    try {
      if (download) {
        const res = await fetch((state.apiBase || '') + url + '&format=csv', {
          headers:{Authorization:'Bearer ' + token}, redirect:'error', cache:'no-store'
        });
        if (!res.ok || !res.headers.get('Content-Type')?.startsWith('text/csv')) throw Error('导出失败，请核对权限和日期');
        const blob = await res.blob();
        if (!valid()) return;
        const a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = 'ledger-' + q.get('from') + '-' + q.get('to') + '.csv';
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href),30000);
        info.textContent = '已生成全部匹配流水';
        return;
      }
      const data = await api(url);
      if (!valid()) return;
      page = number;
      prev.disabled = page <= 1;
      next.disabled = page * 50 >= data.Total;
      const wallet = ['appId','model','featureId','skillId'].some(k => q.get(k)) ? '' :
        ` · 可用 ${pts(data.Available)} · 冻结 ${pts(data.Frozen)}`;
      info.textContent = `第 ${page} 页，共 ${data.Total} 条 · 实收 ${money(data.ReceivedFen)} · 退款 ${money(data.RefundFen)} · 付费积分 ${pts(data.PaidMicros)} · 赠送 ${pts(data.GiftMicros)} · 消费 ${pts(data.Charged)} · 退分 ${pts(data.Returned)}${wallet} · 历史实收 ${money(data.LifetimeReceivedFen)} · 历史退款 ${money(data.LifetimeRefundFen)} · 历史净消费 ${pts(data.LifetimeNetMicros)}`;
      box.innerHTML = `<table><thead><tr><th>时间与账号</th><th>应用、功能与 Skill</th><th>任务与模型</th><th>进度与结果</th><th>开始与结束</th><th>积分变动</th><th>可用与冻结</th><th>实收与退款</th><th>成本与利润</th><th>经办与备注</th><th>流水与原单</th></tr></thead><tbody>` +
        data.Rows.map(x => '<tr>' + [
          [date(x.At),x.Name,x.Account,x.User],[x.App,x.Feature,x.Skill],[x.Task,...(x.Models||[])],
          [x.Result,x.Task && `${x.Done}/${x.Total} · ${x.ElapsedMs} ms`],[date(x.StartMs),date(x.EndMs)],
          [kinds[x.Kind]||x.Kind,pts(x.AfterMicros-x.BeforeMicros),x.Charged && '消费 ' + pts(x.Charged)],
          [pts(x.BeforeMicros)+' → '+pts(x.AfterMicros),pts(x.FrozenBefore)+' → '+pts(x.FrozenAfter)],
          [money(x.ReceivedFen),money(x.RefundFen)],[money(x.CostFen),money(x.ProfitFen)],
          [x.Operator,x.Remark,x.Issue],[x.Ledger,x.Source,x.Order,x.Reservation]
        ].map(parts => '<td>'+parts.filter(Boolean).map(s=>esc(String(s))).join('<br>')+'</td>').join('')+'</tr>').join('')+'</tbody></table>';
    } catch (err) {
      if (valid()) { clear(); info.textContent = err.message; }
    }
  }
  form.onsubmit = e => { e.preventDefault(); read(1); };
  prev.onclick = () => read(page-1);
  next.onclick = () => read(page+1);
  find('[data-export]').onclick = () => read(1,true);
});
