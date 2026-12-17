// Keep business actions in their original screens. The drawer only reads projections.
window.mountUserWorkspace = function (root, user, { api, esc, fmtTime, profile, allowed, jump }) {
  const sections = {
    profile: '资料与会员', logins: '设备与登录', wallet: '钱包', orders: '充值订单',
    ledger: '消费与流水', tasks: '任务', contact: '沟通与反馈'
  };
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

  async function load(section, page=1) {
    const current = ++revision;
    for (const button of root.querySelectorAll('[data-section]')) {
      button.setAttribute('aria-pressed',String(button.dataset.section===section));
    }
    root.scrollTop = 0;
    records.innerHTML = note('正在读取…');
    const apply = html => { if (current===revision && records.isConnected) records.innerHTML=html; };
    try {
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
      const labels = {tasks:'仅显示留存的画布任务，其他任务来源尚未接入。',ledger:'冻结与结算分别列示，余额变动不等于消费金额。',logins:'仅显示带用户 ID 的登录记录。'};
      let html = labels[section] ? note(labels[section]) : '';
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
    if (b.dataset.section) load(b.dataset.section);
    if (b.dataset.page) load(root.querySelector('[aria-pressed="true"]').dataset.section,Number(b.dataset.page));
    if (b.dataset.jump) jump(b.dataset.jump,b.dataset.id);
  };
  load('profile');
};