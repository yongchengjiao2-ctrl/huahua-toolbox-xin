// Keep business actions in their original screens. The drawer only reads projections.
window.mountUserWorkspace = function (root, user, { api, esc, fmtTime, profile, allowed, jump }) {
  const sections = {
    profile: '资料与会员', logins: '设备与登录', wallet: '钱包', orders: '充值订单',
    ledger: '消费与流水', tasks: '任务', contact: '沟通与反馈'
  };
  const trace = allowed.includes('cutBilling');
  if (trace) sections.cutOrders = '剪辑消费订单';
  const status = {
    pending:'待处理', running:'运行中', succeeded:'成功', failed:'失败', cancelled:'已关闭',
    open:'待处理', in_progress:'跟进中', resolved:'已办结', waiting_admin:'待回复',
    replied:'已回复', fixed:'已修复', closed:'已归档'
  };
  const types = {
    reserve:'冻结', settle:'结算', refund:'退款', topup:'充值到账', redeem:'兑换',
    promotion:'活动赠分', membership_gift:'会员赠分', support_compensation:'客服补偿',
    adjustment:'积分调整', points_refund:'消费退分', order_reversal:'充值积分冲正', cash_refund:'人工现金退款登记',
    grant_sub:'会员赠送', admin_grant:'管理员发放', team_reserve:'团队冻结',
    team_settle:'团队结算', team_refund:'团队退款', team_recharge:'团队充值'
  };
  const points = n => Number.isFinite(n) ? (n/1e6).toLocaleString('zh-CN',{maximumFractionDigits:6})+' 积分' : '未记录';
  const money = n => Number.isFinite(n) ? '¥'+(n/100).toFixed(2) : '未记录';
  const text = v => esc(v || '未记录');
  const when = t => t ? esc(fmtTime(t)) : '未记录';
  const note = msg => `<p class="workspace-empty">${esc(msg)}</p>`;
  const detail = (key,value) => `<div class="kv-row"><span>${esc(key)}</span><b>${text(value)}</b></div>`;
  const endpoint = '/api/v1/webmaster/users/workspace?userId='+encodeURIComponent(user.id);
  let revision = 0;
  root.innerHTML = `<div class="workspace-tabs" aria-label="用户工作台">${Object.entries(sections).map(([key,title]) =>
    `<button type="button" data-section="${key}">${title}</button>`).join('')}</div>
    <div id="workspaceRecords" aria-live="polite"></div>`;
  const records = root.querySelector('#workspaceRecords');

  function entry(section, event, data) {
    const ids = event.links;
    let title = status[event.status] || '状态未记录';
    let fields = '';
    if (section === 'orders') {
      if (event.status === 'succeeded') title = '已到账';
      title += ' · ' + money(data.amountFen);
      fields = detail('订单 ID',ids.orderId) + detail('商户单号',data.merchantOrderNo);
    } else if (section === 'ledger') {
      title = data.type === 'grant_sub' && data.orderId ? '会员实收' : types[data.type] || data.type || '类型未记录';
      fields = detail('流水 ID',ids.ledgerId) + detail('个人积分变动',points(data.deltaMicros));
      if (data.receivedFen) fields += detail('实收',money(data.receivedFen));
      if (data.refundFen) fields += detail('已退现金',money(data.refundFen));
      if (data.giftMicros) fields += detail('其中赠送',points(data.giftMicros));
      if (data.reversalRef) fields += detail('冲正来源',data.reversalRef);
      if (data.before && data.after) {
        const balance = b => points(b.subscriptionMicros + b.topupMicros) + ' · 冻结 ' + points(b.reservedMicros) + ' · 赠金 ' + money(b.giftFen);
        fields += detail('变动前',balance(data.before)) + detail('变动后',balance(data.after));
      }
      if (data.teamDeltaMicros) fields += detail('团队积分变动',points(data.teamDeltaMicros));
      if (data.deltaBonusFen) fields += detail('赠金变动',money(data.deltaBonusFen));
      if (['settle','team_settle'].includes(data.type)) fields += detail('实际结算',points(data.settledMicros));
      if (trace && data.cutOrderId) fields += `<button class="link-btn" data-trace="${esc(data.cutOrderId)}">查剪辑订单</button>`;
      if (ids.orderId) fields += detail('关联订单',ids.orderId);
    } else if (section === 'tasks') {
      fields = detail('任务 ID',ids.taskId) + detail('渠道 ID',ids.channelId) +
        detail('模型 ID',ids.modelId) + detail('调用 ID',ids.callId);
    } else {
      fields = detail('登录端',data.surface) + detail('设备 ID',data.machineId) + detail('登录 IP',data.ip);
      if (data.reason) fields += detail('失败原因',data.reason);
    }
    return `<article><header><strong>${esc(title)}</strong><time>${when(event.occurredAt)}</time></header>${fields}</article>`;
  }

  async function conversations() {
    const sources = [
      ['support','客服会话','support/sessions'], ['bugs','Bug 反馈','bugs'], ['contact','联系工单','contact/tickets']
    ];
    const groups = await Promise.all(sources.map(async ([tab,label,path]) => {
      if (!allowed.includes(tab)) return '';
      let content;
      try {
        const { items } = await api('/api/v1/webmaster/'+path+'?summaryUserId='+encodeURIComponent(user.id));
        content = items.length ? items.map(item => `<button class="workspace-link" data-jump="${tab}" data-id="${esc(item.id)}">
          <strong>${text(item.title)}</strong><span>${text(status[item.status])} · ${when(item.updatedAt)} →</span></button>`).join('') :
          note('暂无关联记录');
      } catch { content = note('暂时无法读取，请稍后重试'); }
      return '<h3>'+label+'</h3>'+content;
    }));
    if (!allowed.includes('support')) groups.push(note('当前岗位无权查看客服会话、反馈和工单。'));
    groups.push('<h3>公开公告</h3>');
    try {
      const { announcements } = await api('/api/v1/site/announcements');
      groups.push(announcements?.length ? announcements.map(a =>
        `<details><summary>${text(a.title)}</summary><p>${text(a.content)}</p></details>`).join('') : note('暂无公开公告'));
    } catch { groups.push(note('公告读取失败')); }
    if (allowed.includes('announcements')) groups.push('<button class="btn btn-ghost" data-jump="announcements">管理公告</button>');
    return groups.join('');
  }

  async function load(section, page=1, id='') {
    const current = ++revision;
    for (const button of root.querySelectorAll('[data-section]')) {
      button.setAttribute('aria-pressed',String(button.dataset.section===section));
    }
    root.scrollTop = 0;
    records.innerHTML = note('正在读取…');
    const apply = html => { if (current===revision && records.isConnected) records.innerHTML=html; };
    try {
      if (trace && section === 'cutOrders') {
        apply('<div class="cut-orders"></div>');
        return window.mountCutOrders(records.firstElementChild,{api,esc,userId:user.id,id});
      }
      if (section === 'profile') return apply(profile(user));
      if (section === 'contact') return apply(await conversations());
      const result = await api(endpoint+'&section='+section+'&page='+page+'&pageSize=10');
      if (section === 'wallet') {
        const w = result.wallet;
        return apply(w ? '<h3>个人钱包</h3>' + detail('会员可用',points(w.subscriptionMicros)) +
          detail('充值可用',points(w.topupMicros)) + detail('已冻结',points(w.reservedMicros)) +
          detail('赠金余额',money(w.giftFen)) + detail('累计实收',money(w.reconciliation?.receivedFen)) + detail('已退现金',money(w.reconciliation?.refundedFen)) + detail('净实收',money(w.reconciliation?.netReceivedFen)) : note('钱包尚未建立，余额未记录'));
      }
      const { items, total, pageSize } = result.page;
      const labels = {tasks:'下方显示留存的画布任务。',ledger:'冻结与结算分别列示，余额变动不等于消费金额。',logins:'仅显示带用户 ID 的登录记录。'};
      let html = labels[section] ? note(labels[section]) : '';
      if (trace && ['tasks','ledger'].includes(section)) html += '<button class="link-btn" data-go-orders>查看剪辑消费订单与任务 →</button>';
      html += items.length ? items.map(event => entry(section,event,result.details?.[event.eventId] || {})).join('') :
        note('暂无'+sections[section]+'记录');
      if (total>pageSize || page>1) html += `<div class="list-pages">
        <button class="btn btn-ghost" data-page="${page-1}" ${page===1?'disabled':''}>上一页</button>
        ${page} / ${Math.ceil(total/pageSize)}
        <button class="btn btn-ghost" data-page="${page+1}" ${page*pageSize>=total?'disabled':''}>下一页</button></div>`;
      apply(html);
    } catch (err) { apply(note('读取失败，请重新选择分栏。'+err.message)); }
  }

  root.onclick = e => {
    const b=e.target.closest('button');
    if (!b) return;
    if (b.hasAttribute('data-go-orders')) load('cutOrders');
    if (b.dataset.trace) load('cutOrders',1,b.dataset.trace);
    if (b.dataset.section) load(b.dataset.section);
    if (b.dataset.page) load(root.querySelector('[aria-pressed="true"]').dataset.section,Number(b.dataset.page));
    if (b.dataset.jump) jump(b.dataset.jump,b.dataset.id);
  };
  load('profile');
};
// Both the user drawer and finance list use the same wallet-backed projection.
window.mountCutOrders = function(root, {api, esc, userId = '', id = ''}) {
  const points = n => (n / 1e6).toLocaleString('zh-CN', {maximumFractionDigits:6}) + ' 积分';
  const when = t => t ? esc(new Date(t).toLocaleString('zh-CN', {hour12:false})) : '未记录';
  const states = {confirmed:'等待执行',queued:'排队',running:'执行中',step_started:'开始步骤',step_done:'步骤完成',
    retry:'重试',attempt_failed:'调用失败',ready:'等待应用',applied:'已应用',failed:'失败',cancelled:'取消',
    expired:'过期',timed_out:'超时',interrupted:'中断',released:'已解冻',settled:'已结算'};
  const movement = {reserve:'冻结',settle:'结算',refund:'解冻',points_refund:'结算后退分'};
  const field = (name, value) => `<div class="kv-row"><span>${name}</span><b>${esc(String(value || '未记录'))}</b></div>`;
  const totals = o => `实扣 ${points(o.bill.chargedMicros)} · 解冻 ${points(o.bill.releasedMicros)} · 退分 ${points(o.returned)} · 净消费 ${points(o.bill.chargedMicros-o.returned)}`;
  let page = 1, revision = 0, owner = userId;
  root.innerHTML = `<form class="order-search"><input aria-label="消费编号" placeholder="订单号、任务号或流水号" maxlength="128" required>
    <button class="btn" type="submit">查询</button></form><div aria-live="polite"></div>`;
  const form = root.querySelector('form'), body = form.nextElementSibling;
  function detail({order:o, snapshot:s, events, calls}) {
    owner = o.userId;
    const lines = s ? s.steps.map(v => `<article><strong>${esc(v.step)} · ${esc(v.feature)}</strong>
      ${field('原单价',points(v.rate)+' / '+v.unit)}${field('用量与计价',v.quantity/1e6+' '+v.unit+' · '+points(v.final)+' · 规则版本 '+v.ruleRevision)}
      ${field('原模型与路由',v.model+' · '+v.route)}${field('原渠道',v.channel || '独立路由')}
      ${field('Skill',v.skills.map(k => k.id+' v'+k.version).join('、'))}</article>`).join('') : '';
    return `<button class="link-btn" data-orders>← 该用户消费订单</button>
      <h3>${esc(s?.name || o.featureId)} · 确认价 ${points(o.price)}</h3><strong>${totals(o)}</strong>
      ${field('用户',o.userId)}${field('消费订单号',o.orderId)}${field('任务号',o.taskId)}
      <p>确认于 ${when(o.at)} · ${o.bill.ledgerId ? when(o.bill.at)+' 完成记账' : '待结算'}</p>
      <h3>任务时间线</h3>${events.map(e=>`<article><header><strong>${esc(states[e.phase] || e.phase)} · ${esc(e.step || e.featureId)}</strong><time>${when(e.at)}</time></header>
        累计 ${e.elapsedMs} 毫秒 · 重试 ${e.retries} 次 ${e.total ? ' · '+e.done+'/'+e.total+' 步':''} ${esc(e.error || '')}</article>`).join('') || '暂无事件'}
      <h3>实际调用 · ${calls.length} 次</h3>${calls.map(a=>`<article><header><strong>#${a.number} · ${esc(a.step)} · ${esc(a.model)}</strong><time>${when(a.start)}</time></header>
        ${field('渠道与路由',(a.channel || '独立路由')+' · '+a.route)}${field('供应商',a.supplier)}
        ${field('供应商回执',a.receipt)}${field('回报模型',a.reported)}
        ${field('调用结果',(a.http ? 'HTTP '+a.http+' · ':'')+a.status)}结束于 ${when(a.end)}</article>`).join('') || '尚无调用'}
      <h3>积分流水与退款</h3>${o.movements?.map(m=>`<article><header><strong>${movement[m.type]}</strong><time>${when(m.at)}</time></header>
        ${field('流水号',m.id)}${m.source ? field('冲正来源',m.source):''}可用变动 ${points(m.available)} · 冻结变动 ${points(m.reserved)}</article>`).join('') || '未找到流水'}
      <h3>发布配置快照</h3>${field('配置哈希',o.hash)}
      ${s ? field('发布版本',String(s.revision))+field('报价号',s.quoteId)+field('原方案',(s.plan.name || s.plan.id)+' · '+s.plan.id+' v'+s.plan.version)+lines : '原快照缺失或校验未通过，无法还原原始配置。'}`;
  }
  async function load(key) {
    const version = ++revision;
    form.querySelector('input').value = key;
    body.textContent = '正在读取…';
    try {
      const data = await api('/api/v1/webmaster/cut-orders?'+new URLSearchParams({userId:key?userId:owner,id:key,page}));
      if (version !== revision || !root.isConnected) return;
      if (key) body.innerHTML = detail(data);
      else body.innerHTML = `<h3>剪辑消费订单 · ${data.total} 笔</h3><p class="muted">用户 ${esc(owner)}</p>
        <strong>实扣 ${points(data.charged)} · 退分 ${points(data.returned)} · 净消费 ${points(data.net)}</strong>
        ${data.rows.map(o=>`<button class="workspace-link" data-order="${esc(o.orderId)}"><strong>${esc(data.names[o.hash] || o.featureId)} · 确认价 ${points(o.price)} · ${states[o.bill.outcome] || '待结算'}</strong>
          <time>${when(o.at)}</time><span>${totals(o)}</span><span>订单 ${esc(o.orderId)} · 任务 ${esc(o.taskId)} →</span></button>`).join('')}
        ${page>1?'<button class="btn" data-turn="-1">上一页</button>':''}${page*20<data.total?'<button class="btn" data-turn="1">下一页</button>':''}`;
      root.closest('#cfgModalBody').scrollTop = 0;
    } catch (err) {
      if (version === revision) {
        body.textContent = err.message;
        if (owner) body.insertAdjacentHTML('beforeend','<button class="btn" data-orders>返回订单</button>');
      }
    }
  }
  form.onsubmit = e => { e.preventDefault(); const k = form.querySelector('input').value.trim(); if (k) load(k); };
  body.onclick = e => {
    const b = e.target.closest('button');
    if (!b) return;
    if (b.dataset.turn) page += Number(b.dataset.turn);
    load(b.dataset.order || '');
  };
  load(id);
};
