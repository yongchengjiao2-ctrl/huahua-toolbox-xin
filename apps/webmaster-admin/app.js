/* ==========================================================================
   花花工具箱 · 站长全能总控后台前端逻辑 (apps/webmaster-admin/app.js)
   - 双模同源自适应（支持网页端 /admin/ 与桌面客户端内嵌或独立窗口）
   - 统一登录态桥接（hh-auth-token / huahua_portal_token / huahua_v6_conn_state）
   - 原生 WebSocket (/ws/support?role=admin) 实时推送：用户在线消息、新Bug、新工单
   ========================================================================== */
(() => {
  'use strict';

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  const scrollTimers = new WeakMap();
  function revealSupportScroll(event) {
    const el = event.target === document ? document.documentElement : event.target;
    if (!(el instanceof HTMLElement) || !el.matches('html, body, .main-scroll, .nav-group, [data-pane="support"] *')) return;
    el.classList.add('support-scrolling');
    clearTimeout(scrollTimers.get(el));
    scrollTimers.set(el, setTimeout(() => el.classList.remove('support-scrolling'), 1100));
  }
  document.addEventListener('scroll', revealSupportScroll, true);
  document.addEventListener('pointermove', event => {
    const el = event.target;
    if (!(el instanceof HTMLElement) || !el.matches('#mainNav, #mainScroll, .support-session-list, .support-messages, .support-profile-col, .canned-strip, #supInput')) return;
    const rect = el.getBoundingClientRect();
    if (rect.right - event.clientX < 14 || rect.bottom - event.clientY < 14) revealSupportScroll(event);
  }, { passive: true });

  function esc(val) {
    return String(val == null ? '' : val)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function safeUrl(raw) {
    if (!raw || typeof raw !== 'string') return '';
    const t = raw.trim();
    if (/^(https?:\/\/|\/|#)/i.test(t)) return t;
    return '';
  }

  function fmtTime(raw) {
    if (!raw) return '-';
    const d = new Date(raw);
    if (Number.isNaN(d.getTime())) return String(raw);
    return d.toLocaleString('zh-CN', { hour12: false });
  }

  function fmtUptime(sec) {
    const s = Math.max(0, Number(sec || 0));
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    const m = Math.floor((s % 3600) / 60);
    if (d > 0) return `${d}天 ${h}小时 ${m}分`;
    if (h > 0) return `${h}小时 ${m}分`;
    return `${m}分 ${Math.floor(s % 60)}秒`;
  }

  function fmtBytes(bytes) {
    const b = Number(bytes || 0);
    if (b <= 0) return '0 B';
    if (b >= 1024 * 1024) return (b / (1024 * 1024)).toFixed(2) + ' MB';
    return Math.max(1, Math.round(b / 1024)) + ' KB';
  }

  function surfaceLabel(sf) {
    const k = String(sf || '').toLowerCase();
    if (k === 'desktop_app' || k === 'desktop' || k === 'app') return '桌面客户端';
    if (k === 'workspace_web' || k === 'workspace') return '云端工作台';
    if (k === 'download_center') return '⬇ 下载中心';
    return '官网网页端';
  }

  function toast(msg, ms = 3200) {
    const stack = $('#toastStack');
    if (!stack) return;
    const item = document.createElement('div');
    item.className = 'toast-item';
    item.textContent = msg;
    stack.appendChild(item);
    setTimeout(() => item.remove(), ms);
  }

  /* ═════════ 1. 认证与服务端基址状态 ═════════ */
  const params = new URLSearchParams(location.search);

  function resolveInitialState() {
    let token = (params.get('token') || '').trim();
    let apiBase = (params.get('apiBase') || '').trim().replace(/\/+$/, '');
    try {
      if (!token) token = localStorage.getItem('hh-webmaster-admin-token') || '';
      if (!apiBase) apiBase = (localStorage.getItem('hh-admin-api-base') || '').replace(/\/+$/, '');
    } catch (_) {}
    if (params.get('token')) {
      try {
        const cleanUrl = new URL(location.href);
        cleanUrl.searchParams.delete('token');
        history.replaceState({}, document.title, cleanUrl.pathname + cleanUrl.search + cleanUrl.hash);
      } catch (_) {}
    }
    return { token, apiBase };
  }

  const init = resolveInitialState();
  const state = {
    apiBase: init.apiBase,
    token: init.token,

    tab: (params.get('tab') || location.hash.replace(/^#/, '') || 'overview').trim() || 'overview',
    adminUser: null,
    dashboard: null,
    userBoard: null,
    userBoardAt: 0,
    userFilter: 'all',
    userPage: 1,
    tierSel: 'trial',
    catalogPlans: [],
    oauth: {},
    cfgKey: '',

    // Announcements
    announcements: [],

    // Support
    sessions: [],
    supportFilter: 'all',
    activeSessionId: '',
    activeSession: null,
    activeMessages: [],
    cannedReplies: [],
    ws: null,
    wsReconnectTimer: null,

    // Bugs
    bugs: [],
    bugCounts: { total: 0, open: 0, inProgress: 0, fixed: 0 },
    bugStatusFilter: '',

    // Contact & Tickets
    contactProfile: null,
    tickets: [],
    ticketFilter: 'all',

    // Entitlements & Billing
    entRules: [],
    entDraft: {},
    billingProducts: [],

    // Payments & OAuth
    payProviders: [],
    paySandbox: false,
    payNotifyBase: '',

    // Users & Licenses
    users: [],
    machines: [],
    loginLogs: []
  };

  function persistAuth(token, apiBase) {
    state.token = token || '';
    if(!state.token) {
      resetAI();
      clearChannels();
      resourceRows = [];
      $('#resourceRows').replaceChildren();
      $('#resourceSearch').value = $('#resourceKind').value = '';
    }
    if (typeof apiBase === 'string') {
      state.apiBase = apiBase.trim().replace(/\/+$/, '');
    }
    try {
      localStorage.setItem('hh-admin-api-base', state.apiBase);
      if (state.token) {
        localStorage.setItem('hh-webmaster-admin-token', state.token);
      } else {
        localStorage.removeItem('hh-webmaster-admin-token');
      }
    } catch (_) {}
  }

  function mediaUrl(rawPath) {
    if (!rawPath) return '';
    if (/^(data:|blob:|https?:\/\/)/i.test(rawPath)) return rawPath;
    const base = state.apiBase || '';
    const sep = rawPath.includes('?') ? '&' : '?';
    const tok = state.token ? `${sep}token=${encodeURIComponent(state.token)}` : '';
    return `${base}${rawPath.startsWith('/') ? rawPath : '/' + rawPath}${tok}`;
  }

  async function api(path, opts = {}) {
    const url = (state.apiBase || '') + path;
    const headers = Object.assign({}, opts.headers || {});
    if (state.token && !headers.Authorization) {
      headers.Authorization = 'Bearer ' + state.token;
    }
    let body = opts.body;
    if (opts.json !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.json);
    }
    if (state.role && (body || opts.method === 'DELETE')) {
      headers['X-Admin-Reason'] = duties[state.role]?.[1] || 'maintenance';
    }
    const res = await fetch(url, {
      method: opts.method || (body ? 'POST' : 'GET'),
      headers,
      body
    });
    let data = {};
    try {
      data = await res.json();
    } catch (_) {}
    if (!res.ok) {
      const err = new Error(data.error?.message || data.error || data.message || `请求失败 (${res.status})`);
      err.status = res.status;
      if (res.status === 409 && Array.isArray(data.impact) && data.impactRevision) {
        err.impact = data.impact;
        err.impactRevision = data.impactRevision;
      }
      throw err;
    }
    return data;
  }

  /* ═════════ 2. 主题切换与页面路由 ═════════ */
  const TAB_META = {
    overview: { title: '总览' },
    users: { title: '用户' },
    plans: { title: '会员与充值' },
    entitlements:{title:'工具收费设置'},
    support: { title: '用户沟通' },
    bugs: { title: 'Bug 反馈' },
    contact: { title: '联系我们' },
    announcements: { title: '公告' },
    features: { title: 'AI 设置' },
    businessReport: { title: '经营与财务报表' },
    cutBilling: { title: '剪辑结算与对账' },
    cutProgress: { title: '任务进度' },
    applications: { title: '应用与前端位置' },
    configRelease: { title: '配置发布中心' },
    website: { title: '网站与版本' },
    media: { title: '音乐与影视' },
    payments: { title: '收款渠道' },
    login: { title: '登录与注册' }
  };
  const TAB_ALIAS = { members:'plans', ledger:'plans', calls:'features', cutProgress:'features', skills:'features', apiLibrary:'features', models:'features', prompts:'features', cutServices:'features', modelConnections:'features', channels:'features', bills:'cutBilling', oauth: 'login', payment: 'payments', membership: 'plans', dashboard: 'overview' };
  const duties = {
    support: ['客服', 'support', ['support', 'users', 'bugs', 'contact']],
    finance: ['财务', 'billing', ['plans', 'users', 'features', 'cutBilling', 'businessReport']],
    content: ['内容', 'publishing', ['announcements', 'media', 'contact']],
    release: ['发布', 'publishing', ['website', 'applications', 'configRelease']],
    ai: ['AI', 'configuration', ['features', 'cutProgress']]
  };

  function applyAccess(role) {
    state.role = role;
    const scoped = role !== 'super';
    state.allowed = scoped ? [...duties[role][2], 'overview'] : Object.keys(TAB_META);
    $('#providerBills').hidden = scoped;
    $('#superOverview').classList.toggle('hidden', scoped);
    $('#opsBoard').replaceChildren();
    $$('#mainNav .nav-item').forEach(b => {
      const tab = b.dataset.tab;
      const allowed = ['channels','cutProgress'].includes(tab) ? canManageAI() : state.allowed.includes(TAB_ALIAS[tab] || tab);
      b.classList.toggle('hidden', !allowed);
    });
    $$('.nav-section').forEach(section =>
      section.classList.toggle('hidden', !section.querySelector('.nav-item:not(.hidden)')));
    for (const id of ['saveSiteCfgBtn', 'saveAntiBotBtn']) {
      $('#' + id).closest('.panel').classList.toggle('hidden', scoped);
    }
    $('#saveContactCfgBtn').closest('.panel').classList.toggle('hidden', role === 'support');
    $('#ticketFilterSeg').closest('.panel').classList.toggle('hidden', role === 'content');
    if (scoped) {
      $('#runtimeBadgeText').textContent = duties[role][0] + '岗位';
      $('#wsStatusLabel').textContent = '手动刷新';
    }
  }

  $('#openChannels').onclick=()=>document.querySelector('[data-tab="media"]').click();
  const channelIds = 'flower lx changqing grass huanyin huibq ikun juhe qdy sixyin'.split(' ');
  const form = $('#channelsForm'), summary = $('#channelSummary');
  let generation=0, loaded=false, dirty=false;
  function clearChannels(){
    generation++; loaded=dirty=false;
    $('#musicRows').replaceChildren(); $('#filmRows').replaceChildren();
    $('#saveChannels').disabled=true;
  }
  function updateRows(changed=true){
    dirty=changed;
    for(const type of ['music','film']){
      const rows=[...$('#'+type+'Rows').children];
      $('#'+type+'Count').textContent=rows.length+' 条';
      rows.forEach((row,i)=>{
        row.querySelector('b').textContent=String(i+1).padStart(2,'0');
        row.querySelector('[data-op=up]').disabled=i===0;
        row.querySelector('[data-op=down]').disabled=i===rows.length-1;
        row.querySelector('[data-op=remove]').disabled=rows.length===1;
      });
      $('#add'+(type==='music'?'Music':'Film')).disabled=!loaded||rows.length>=(type==='music'?channelIds.length:100);
    }
    $('#saveChannels').disabled=!loaded||!dirty;
    $('#resetChannels').disabled=!dirty;
    summary.textContent=dirty?'有未保存的修改':'';
  }
  function addRow(type,item){
    const row=document.createElement('div');
    row.className='channel-row';
    row.innerHTML='<b></b>'+(type==='music'
      ? '<select class="input" aria-label="音源">'+channelIds.map(id=>'<option>'+id+'</option>').join('')+'</select>'
      : '<input class="input" required maxlength="160" placeholder="片源名称" aria-label="片源名称"><input class="input" required type="url" placeholder="https://…" aria-label="接口地址"><select class="input" aria-label="接口格式"><option value="cms">JSON</option><option value="cms-xml">XML</option></select>')+
      '<div class="channel-tools"><button type="button" data-op="up" aria-label="上移">↑</button><button type="button" data-op="down" aria-label="下移">↓</button><button type="button" data-op="remove">删除</button></div>';
    if(type==='music') row.querySelector('select').value=item;
    else {
      const [name,url,kind]=row.querySelectorAll('input,select');
      name.value=item.Name||'';url.value=item.Url||'';kind.value=item.Kind||'cms';
    }
    $('#'+type+'Rows').append(row);
    return row;
  }
  const ids=()=>[...form.querySelectorAll('#musicRows select')].map(s=>s.value);
  $('#addMusic').onclick=()=>{
    const id=channelIds.find(i=>!ids().includes(i));
    if(id){addRow('music',id).querySelector('select').focus();updateRows();}
  };
  $('#addFilm').onclick=()=>{addRow('film',{}).querySelector('input').focus();updateRows();};
  form.oninput=()=>updateRows();
  form.onclick=e=>{
    const op=e.target.dataset.op,row=e.target.closest('.channel-row');
    if(!row||!op)return;
    if(op==='remove')row.remove();
    if(op==='up')row.previousElementSibling.before(row);
    if(op==='down')row.nextElementSibling.after(row);
    updateRows();
  };
  function renderChannels(cfg){
    const music=cfg.musicSources.split(',').filter(Boolean), films=JSON.parse(cfg.filmSources);
    $('#musicRows').replaceChildren();$('#filmRows').replaceChildren();
    music.forEach(id=>addRow('music',id));films.forEach(item=>addRow('film',item));
    loaded=true;updateRows(false);
  }
  let resourceRows = [], resourceRequest = 0;
  function renderResources() {
    const filter = $('#resourceSearch').value.trim().toLowerCase();
    const kind = $('#resourceKind').value;
    const matches = resourceRows.filter(r => (!kind || r.kind === kind) &&
      JSON.stringify([r.resourceId,r.name,r.origin,r.references,r.skills]).toLowerCase().includes(filter));
    $('#resourceCount').textContent = matches.length + ' / ' + resourceRows.length;
    const billing = {free:'免费',tool:'工具权限',gateway:'云端报价'};
    $('#resourceRows').innerHTML = matches.map(r => {
      const refs = r.references.map(f => '<button type="button" class="link-btn" data-resource-ref="' +
        esc(f.featureId) + '">' + esc(f.name) + '</button><br><code>' + esc(f.featureId) + '</code>').join('<br>');
      const entries = [...new Set(r.references.flatMap(f => f.entryIds))];
      const skills = (r.skills || []).map(s => esc(s.name + ' · ' + s.id + (s.enabled ? '' : '（已停用）')));
      return '<tr><td><b>' + esc(r.name) + '</b><br><code>' + esc(r.resourceId) + '</code><br>' +
        esc(r.origin) + '</td><td>' + billing[r.billing] + '</td><td>' + refs +
        '</td><td><details><summary>查看影响 · ' + r.references.length + ' 项功能</summary><p>' +
        esc(r.impact) + '</p>入口<br>' + esc(entries.join('、')) +
        (skills.length ? '<p>关联 Skill<br>' + skills.join('<br>') + '</p>' : '') + '</details></td></tr>';
    }).join('');
  }
  async function loadResources() {
    const ticket = ++resourceRequest, token = state.token;
    resourceRows = [];
    $('#resourceRows').replaceChildren();
    $('#resourceCount').textContent = '读取中…';
    try {
      const data = await api('/api/v1/webmaster/resources');
      if (ticket !== resourceRequest || token !== state.token) return;
      resourceRows = data.items;
      renderResources();
    } catch (e) {
      if (ticket === resourceRequest) $('#resourceCount').textContent = e.message;
    }
  }
  $('#resourceKind').onchange = $('#resourceSearch').oninput = renderResources;
  $('#refreshResources').onclick = loadResources;
  $('#resourceRows').onclick = e => {
    if (!e.target.dataset.resourceRef) return;
    $('#resourceKind').value = '';
    $('#resourceSearch').value = e.target.dataset.resourceRef;
    renderResources();
  };
  async function loadMedia(force=false){
    form.classList.toggle('hidden',state.role!=='super');
    const session = state.token;
    await loadResources();
    if(!session || session !== state.token || state.role!=='super'||(dirty&&!force))return;
    clearChannels();updateRows(false);summary.textContent='加载中…';
    const ticket=generation;
    try{
      const data=await api('/api/v1/portal/admin/overview');
      if(ticket===generation){renderChannels(data.siteConfig);summary.textContent='已加载云端配置';}
    }catch(e){if(ticket===generation){summary.textContent='加载失败，请刷新重试';toast(e.message);}}
  }
  $('#resetChannels').onclick=()=>loadMedia(true);
  form.onsubmit=async e=>{
    e.preventDefault();
    if(!loaded||!dirty)return;
    const music=ids();
    const films=[...$('#filmRows').children].map(row=>{
      const [name,url,kind]=row.querySelectorAll('input,select');
      return {Name:name.value.trim(),Url:url.value.trim(),Kind:kind.value};
    });
    if(new Set(music).size!==music.length)return toast('音源重复，请重新选择');
    if(new Set(films.map(f=>f.Url)).size!==films.length)return toast('片源接口重复');
    const ticket=generation;
    form.inert=true;summary.textContent='正在保存…';
    try{
      const save = headers => api('/api/v1/portal/admin/site-config',{
        headers, method:'PUT', json:{musicSources:music.join(','),filmSources:JSON.stringify(films)}
      });
      let data;
      try {
        data = await save();
      } catch (err) {
        if (!err.impactRevision || generation !== ticket) throw err;
        const impact = err.impact.map(r => r.name + ' → ' +
          r.references.map(f => f.name + ' (' + f.featureId + ')').join('、') + '\n' + r.impact);
        if (!confirm(impact.join('\n\n') + '\n\n确认移除以上资源并保存？')) {
          summary.textContent = '已取消，原资源未变';
          return;
        }
        data = await save({'X-Media-Impact':err.impactRevision});
      }
      if (ticket === generation) loadResources();
      if(ticket===generation){renderChannels(data.siteConfig);summary.textContent='已保存到云端';toast('渠道已保存');}
    }catch(e){summary.textContent='保存失败，请检查后重试';toast(e.message);}
    finally{form.inert=false;}
  };

  let cutGeneration = 0;
  function openCutOrders(userId, id='') {
    if (!state.allowed.includes('cutBilling') || $('#cfgModal').open) return;
    const root = document.createElement('div');
    root.id = 'workspaceRecords';
    root.className = 'cut-orders';
    $('#cfgModalBody').replaceChildren(root);
    showDrawer('剪辑消费订单', '按确认时的方案和价格查询');
    window.mountCutOrders(root,{api,esc,userId,id});
  }
  let businessRequest = 0;
  function loadBusinessReport() {
    const form = $('#businessFilters'), box = $('#businessResults');
    const today = new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 10);
    form.elements.from.value ||= today.slice(0, 8) + '01';
    form.elements.to.value ||= today;
    const money = fen => fen == null ? '未知' : '¥' + (fen / 100).toFixed(2);
    const points = n => (n / 1e6).toLocaleString('zh-CN', {maximumFractionDigits:6});
    const types = {balance:'当前余额',call:'调用',settle:'个人结算',team_settle:'小组结算',points_refund:'退分',cash_refund:'现金退款',credited:'到账',promotion:'活动赠送',admin_grant:'后台赠送',grant_sub:'订阅赠送',membership_gift:'会员赠送',support_compensation:'客服补偿'};
    const read = async (params, page) => {
      const ticket = ++businessRequest;
      params.set('page', page);
      box.textContent = '正在核对收款、积分和调用回执…';
      try {
        const s = await api('/api/v1/webmaster/business-report?' + params);
        if (ticket !== businessRequest || state.tab !== 'businessReport') return;
        const pages = Math.max(1,Math.ceil(s.Total / 50));
        const metrics = entries => '<dl class="report-metrics">' + entries.map(([label,value]) =>
          `<div><dt>${esc(label)}</dt><dd>${esc(value)}</dd></div>`).join('') + '</dl>';
        const financial = metrics([
          ['消费收入',money(s.IncomeFen)], ['实际成本',money(s.CostFen)],
          ['估算毛利',money(s.GrossFen)], ['调用',s.Calls+' 次']
        ]);
        const wallet = s.WalletIncluded ? metrics([
          ['实收',money(s.ReceivedFen)], ['现金退款',money(s.RefundFen)], ['赠金',money(s.GiftFen)], ['赠送积分',points(s.GiftMicros)],
          ['未消耗积分',points(s.Available+s.Frozen)], ['可用积分',points(s.Available)], ['冻结积分',points(s.Frozen)]
        ]) : '<p class="muted">应用或模型筛选下不分摊账户级收款、现金退款、赠送及余额。</p>';
        const reconciliation = metrics([
          ['实扣积分',points(s.Charged)], ['退分',points(s.Returned)], ['净消耗积分',points(s.NetMicros)], ['异常',s.Issues+' 笔'],
          ['已核收入',money(s.KnownIncomeFen)], ['未核收入',s.MissingIncome+' 笔'],
          ['已核成本',money(s.KnownCostFen)], ['未核成本',s.MissingCost+' 笔']
        ]);
        const rows = s.Rows.map(r => {
          const at = new Date(r.At).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai',hour12:false});
          const refs = [r.Order,r.Ledger,r.Source,r.Receipt,r.Reservation,r.ExtraReservation].filter(Boolean).map(esc).join('<br>');
          const order = r.Task ? `<br><button class="link-btn" data-task="${esc(r.Task)}">${esc(r.Task)} →</button>` : '';
          const amounts = [
            r.ReceivedFen && '收款 ' + money(r.ReceivedFen), r.RefundFen && '退款 ' + money(r.RefundFen),
            r.GiftFen && '赠金 ' + money(r.GiftFen), r.GiftMicros && '赠分 ' + points(r.GiftMicros),
            r.Charged && '消耗 ' + points(r.Charged), r.Returned && '退分 ' + points(r.Returned),
            r.Kind === 'balance' && '可用 ' + points(r.Available) + ' · 冻结 ' + points(r.Frozen)
          ].filter(Boolean).join('<br>');
          return `<tr><td>${esc(types[r.Kind] || r.Kind)}<br>${esc(at)}</td>
            <td>${esc(r.User)}<br>${esc(r.Team)}</td><td>${[r.App,r.Model,r.Channel].filter(Boolean).map(esc).join('<br>') || '—'}</td>
            <td>${amounts || '—'}</td><td>${r.Kind === 'call' ? money(r.IncomeFen) + ' / ' + money(r.CostFen) : '—'}<br>${esc(r.Issue || r.Status)}</td>
            <td>${refs}${order}</td></tr>`;
        }).join('');
        box.innerHTML = `${financial}${wallet}${reconciliation}
          <div class="table-wrap" tabindex="0" role="region" aria-label="收支明细，可横向滚动"><table><thead><tr><th>类型 / 时间</th><th>用户 / 小组</th><th>应用 / 模型 / 渠道</th><th>资金与积分</th><th>收入 / 成本</th><th>订单、流水、回执与任务</th></tr></thead>
          <tbody>${rows || '<tr><td colspan="6">没有匹配记录</td></tr>'}</tbody></table></div>
          <button class="btn" id="businessPrev" ${page === 1 ? 'disabled' : ''}>上一页</button>
          ${page} / ${pages} · 共 ${s.Total} 条
          <button class="btn" id="businessNext" ${page >= pages ? 'disabled' : ''}>下一页</button>`;
        $('#businessPrev').onclick = () => read(params,page-1);
        $('#businessNext').onclick = () => read(params,page+1);
        $$('[data-task]',box).forEach(b => b.onclick = () => openCutOrders('',b.dataset.task));
      } catch (err) { if (ticket === businessRequest) box.textContent = err.message; }
    };
    const query = () => read(new URLSearchParams(new FormData(form)),1);
    form.onsubmit = e => { e.preventDefault(); query(); };
    return query();
  }

  async function loadCutBills() {
    $('#cutOrderFind').onsubmit = e => {
      e.preventDefault();
      const key = e.target.querySelector('input').value.trim();
      if (key) openCutOrders('',key);
    };
    try {
      const fromBills = sessionStorage.getItem('cut.orders.owner');
      sessionStorage.removeItem('cut.orders.owner');
      if (fromBills) openCutOrders(fromBills);
    } catch (_) { /* Manual search remains available without session storage. */ }
    const path = '/api/v1/webmaster/cut-billing';
    const body = $('#cutBillRows');
    const generation = cutGeneration;
    $('#refreshCutBills').onclick = loadCutBills;
    body.replaceChildren();
    try {
      const {rows} = await api(path);
      if (generation !== cutGeneration || state.tab !== 'cutBilling') return;
      const labels = {applied:'已应用',failed:'失败',cancelled:'已取消',interrupted:'中断',expired:'过期',timed_out:'超时'};
      const date = t => esc(new Date(t).toLocaleString());
      body.innerHTML = rows.map((r,i) => {
        const b = r.bill;
        const reviews = (r.reviews || []).map((v,j) =>
          `<div>${esc(v.reason)} · ${date(v.opened)}<br>${v.handled
            ? esc(v.actor) + ' · ' + date(v.handled) + ' · ' + esc(v.note)
            : `<button class="btn" data-row="${i}" data-review="${j}" data-action="retry">重试</button>
              <button class="btn" data-row="${i}" data-review="${j}" data-action="resolve" ${b.ledgerId?'':'disabled'}>核销</button>`}</div>`).join('');
        return `<tr><td>${esc(r.userId)} · ${esc(r.featureId)}<br>${esc(r.taskId)}</td>
          <td>${r.held/1e6} 积分 · ${date(r.confirmedAt)}<br><button class="link-btn" data-cut-order="${esc(r.reservationId)}">订单 ${esc(r.reservationId)} →</button></td>
          <td>${b.ledgerId ? `${esc(labels[b.outcome])} · 实扣 ${b.chargedMicros/1e6} · 解冻 ${b.releasedMicros/1e6}<br>${esc(b.ledgerId)} · ${date(b.at)}` : '待结算'}</td>
          <td>${reviews || '—'}</td></tr>`;
      }).join('') || '<tr><td colspan="4">暂无剪辑任务</td></tr>';
      body.onclick = async event => {
        const link = event.target.closest('[data-cut-order]');
        if (link) return openCutOrders('',link.dataset.cutOrder);
        const button = event.target.closest('button[data-review]');
        if (!button) return;
        const {row,review,action} = button.dataset;
        const {userId,taskId,reviews} = rows[row];
        const note = action === 'resolve' ? prompt('填写核对说明（最多 200 字，不含用户素材或密钥）')?.trim() : '';
        if (action === 'resolve' && !note) return;
        button.disabled = true;
        try {
          await api(path,{json:{userId,taskId,action,note,reason:reviews[review].reason}});
          if (generation === cutGeneration) await loadCutBills();
        } catch (err) { toast(err.message); button.disabled = false; }
      };
    } catch (err) { toast(err.message); }
  }
  let syncGeneration = 0;
  function showDevices(host) {
    host.append($('#devicePanel'));
    const generation = ++syncGeneration;
    const reasons = {network:'连接中断',server:'配置服务不可用',auth:'登录失效',cache:'缓存写入失败',invalid:'配置校验失败'};
    async function refresh() {
      const summary = $('#syncSummary');
      if (generation !== syncGeneration || !$('#devicePanel').open) return;
      summary.textContent = '读取回执…';
      try {
        const {items} = await api('/api/v1/webmaster/sync-devices');
        if (generation !== syncGeneration) return;
        summary.textContent = items.length ? items.filter(d=>d.online).length+' 台在线 · 最近 24 小时 '+items.length+' 台' : '暂无设备回执';
        $('#syncRows').innerHTML = items.map(d=>`<tr><td>${esc(d.device.slice(0,10))}</td>
          <td>${esc(d.client)}</td><td>${d.version ? 'v'+d.revision+' · '+esc(d.version.slice(0,10)) : '未记录'}</td>
          <td>${d.online?'在线':'离线'} · ${reasons[d.failure] || (!d.version?'待同步':d.target!==d.revision?'版本落后 · 目标 v'+d.target:'已同步')}</td>
          <td>${esc(fmtTime(d.seen))}</td><td>${reasons[d.lastFailure]||'—'}</td></tr>`).join('');
      } catch(err) {
        if (generation === syncGeneration) { summary.textContent = err.message; $('#syncRows').replaceChildren(); }
      }
    }
    $('#devicePanel').ontoggle = refresh;
    $('#syncRefresh').onclick = refresh;
    refresh();
    const tick = () => {
      if (generation !== syncGeneration) return;
      if (!document.hidden) refresh();
      setTimeout(tick,15000);
    };
    setTimeout(tick,15000);
  }

  function stopCutProgress() {
    syncGeneration++;
    $('#syncRows').replaceChildren();
    $('#syncSummary').textContent = '';
    $('#cutBillRows').replaceChildren();
    $('#cutBillRows').onclick = null;
    cutGeneration++;
    $('#cutProgressRows').replaceChildren();
  }
  function watchCutProgress() {
    const generation = cutGeneration;
    showDevices($('#aiCalls'));
    const current = () => generation === cutGeneration && state.tab === 'features' && aiPage === 'calls';
    const status = $('#cutProgressStatus');
    const tasks = new Map();
    const phases = {confirmed:'等待执行',queued:'排队中',running:'执行中',step_started:'步骤执行中',
      step_done:'步骤完成',attempt_failed:'调用失败',retry:'正在重试',failed:'执行失败',
      cancelled:'已取消',ready:'等待应用',applied:'已应用',expired:'结果已过期',interrupted:'中断',timed_out:'超时',released:'已解冻',settled:'已结算'};
    let cursor = 0;
    status.textContent = '正在读取…';
    async function poll() {
      if (!current()) return;
      let delay = 1000;
      try {
        const page = await api('/api/v1/webmaster/cut-progress?after=' + cursor);
        if (!current()) return;
        for (const e of page.events) {
          if ((tasks.get(e.taskId)?.seq || 0) < e.seq) tasks.set(e.taskId, e);
        }
        cursor = page.cursor;
        if (page.more) delay = 0;
        status.textContent = page.more ? '同步中…' : tasks.size ? '自动更新 · ' + tasks.size + ' 个任务' : '暂无任务';
        if (page.events.length) {
          const priority = e => ['queued','running'].includes(e.state) ? 1 : 0;
          $('#cutProgressRows').innerHTML = [...tasks.values()].sort((a,b) => priority(b)-priority(a) || b.seq-a.seq)
            .map(e => `<tr><td>${esc(e.taskId)}<br>${esc(e.featureId || '未记录')}</td>
              <td>${esc(phases[e.state] && ['released','settled'].includes(e.phase) ? phases[e.state] + ' · ' + phases[e.phase] : phases[e.phase] || e.phase || phases[e.state] || '未记录')}<br>${esc(e.step || '')}</td>
              <td>${e.total ? e.done + ' / ' + e.total : '—'}</td>
              <td>${e.elapsedMs == null ? '未记录' : (e.elapsedMs / 1000).toFixed(1)+' 秒'}${e.stepMs ? '<br>本步 ' + e.stepMs + ' 毫秒' : ''}</td>
              <td>${e.retries}</td><td>${esc(e.error || '—')}</td><td>${esc(new Date(e.at).toLocaleString())}</td></tr>`).join('');
        }
      } catch (err) {
        if (!current()) return;
        if ([401,403].includes(err.status)) { stopCutProgress(); status.textContent = '请重新登录或核对权限'; return; }
        delay = 2500;
        status.textContent = '进度连接中断，正在重连…';
      }
      if (current()) setTimeout(poll, delay);
    }
    return poll();
  }

  const positions = new Map();
  async function loadConfigRelease() {
    showDevices($('[data-pane=configRelease]'));
    const path = '/api/v1/webmaster/config-release';
    const box = $('#configRelease');
    box.textContent = '正在读取剪辑配置…';
    const data = await api(path);
    const { Live: live, History: history, Preview: preview } = data;
    const last = history[0];
    const labels = {preview:'兼容检查与预览', pilot:'发布到测试账号', pass:'确认测试通过', full:'全量发布', rollback:'撤回灰度或恢复上一版'};
    const pilot = ['pilot','pass'].includes(live.Action);
    const next = preview && {preview:'pilot', pilot:'pass', pass:'full'}[last.Action];
    const button = key => `<button type="button" class="btn btn-primary" data-release="${key}">${labels[key]}</button>`;
    const keyOf = p => p.FeatureID + ' ' + p.PlanID;
    const current = data.Current.map(keyOf).join('\n');
    const draft = preview ? data.Impact.filter(p => p.Status !== '下线').map(keyOf).join('\n') : current;
    box.innerHTML = `
      <div class="panel-head"><h2>剪辑配置 · 修订 ${live.Revision}</h2><button class="btn btn-ghost" id="releaseRefresh">刷新</button></div>
      <p>正式范围 · ${live.Legacy ? '沿用旧目录' : esc(current || '全部下线')} ｜ 客户端 ${esc(data.Client.version)} · 协议 ${data.Client.schema}</p>
      <p class="muted">仅影响有权限的剪辑用户。已确认任务保留原快照，发布后未确认报价需要重新获取。</p>
      ${pilot ? '' : `<p><label>测试账号用户 ID <input id="releaseTester" value="${esc(last?.Tester)}"></label></p>
      <label>发布范围<select class="input" id="releaseScope">
        <option value="">完整清单</option>
        ${data.Client.features.map(id=>'<option value="'+esc(id)+'">'+esc(id)+'</option>').join('')}
      </select></label>
      <p class="muted" id="scopeHelp">每行填写功能 ID 和方案 ID，空格分隔。省略的线上方案将下线。</p>
      <label>方案清单
      <textarea id="releasePlans" rows="5" style="width:100%" placeholder="cut.title talk-clear">${esc(draft)}</textarea></label>
      ${button('preview')}`}
      ${preview ? `<h3>兼容检查通过 · 测试账号 ${esc(last.Tester)}</h3>
      <p>${preview.restricted ? '账号无权限' : '可见方案 ' + preview.plans.length} · 灰度仅对该账号生效，请在剪辑端同步并核对后验收。</p>
      ${preview.plans.map(p => `<p>${esc(p.name)} / ${esc(p.planName)} · ${esc(p.rates.map(r => r.micros / 1e6 + ' 积分/' + r.unit).join('、'))}</p>`).join('')}
      <h3>相对正式版的影响与差异</h3>
      ${data.Impact.map(p => `<details><summary>${esc(p.Status + ' · ' + keyOf(p))}（${p.Changes?.length || 0}）</summary>
      ${(p.Changes || []).map(c => `<p style="overflow-wrap:anywhere">${esc(c.field)}　${esc(c.before || '无')} → ${esc(c.after || '无')}</p>`).join('')}</details>`).join('')}
      ${button(next)}` : ''}
      ${pilot || live.CanRestore ? button('rollback') : ''}
      <h3>最近 50 次发布操作</h3>
      ${history.map(e => `<details><summary>#${e.Seq} · ${labels[e.Action]} · ${esc(new Date(e.At).toLocaleString())} · 操作人 ${esc(e.Actor)}</summary>
      <pre style="white-space:pre-wrap;overflow-wrap:anywhere">${esc(JSON.stringify(e, null, 2))}</pre></details>`).join('') || '暂无记录'}`;
    const scope = $('#releaseScope');
    if (scope) {
      const field = $('#releasePlans');
      const drafts = new Map();
      let active = preview ? last?.FeatureID || '' : '';
      const list = id => draft.split('\n').filter(line=>!id || line.startsWith(id+' ')).join('\n');
      const sync = () => {
        scope.value = active;
        field.value = drafts.get(active) ?? list(active);
        $('#scopeHelp').textContent = active
          ? '仅更新 '+active+'，其他功能保持正式快照。清空将下线该功能。'
          : '每行填写功能 ID 和方案 ID，空格分隔。省略的线上方案将下线。';
      };
      sync();
      scope.onchange = () => { drafts.set(active,field.value); active = scope.value; sync(); };
    }
    $('#releaseRefresh').onclick = () => loadConfigRelease().catch(err => toast(err.message));
    box.oninput = () => {
      const pilotButton = $('[data-release="pilot"]', box);
      if (pilotButton) pilotButton.disabled = true;
    };
    $$('[data-release]', box).forEach(btn => btn.onclick = async () => {
      const Action = btn.dataset.release;
      const json = {Action, Revision:live.Revision, Seq:data.Seq};
      if (Action === 'preview') {
        json.Tester = $('#releaseTester').value.trim();
        json.FeatureID = $('#releaseScope').value;
        json.Plans = !$('#releasePlans').value.trim() ? [] : $('#releasePlans').value.trim().split(/\n+/).map(line => {
          const [FeatureID, PlanID, extra] = line.trim().split(/\s+/);
          return {FeatureID, PlanID: extra ? '' : PlanID};
        });
      } else if (!confirm('确认' + labels[Action] + '？当前修订 ' + live.Revision)) return;
      btn.disabled = true;
      try {
        await api(path, {json});
        await loadConfigRelease();
        toast(labels[Action] + '成功');
      } catch (err) { toast(err.message); btn.disabled = false; }
    });
  }

  async function switchTab(tabKey, restore = false, request = {}) {
    const requested = tabKey;
    if (tabKey === 'modelConnections' && state.role === 'finance') tabKey = 'cutBilling';
    tabKey = Object.hasOwn(TAB_ALIAS, tabKey) ? TAB_ALIAS[tabKey] : tabKey;
    const key = state.allowed.includes(tabKey) ? tabKey : state.allowed[0];
    runtimeControls.reset();
    if ($('#canvasPriceDialog').open) $('#canvasPriceDialog').close();
    if ($('#featureDialog').open) $('#featureDialog').close();
    if (state.tab !== key && $('#cfgModal').open) closeCfgModal(false);
    const scroll = $('#mainScroll');
    const changed = state.tab !== key;
    if (changed) positions.set(state.tab, scroll.scrollTop);
    const top = changed ? positions.get(key) || 0 : scroll.scrollTop;
    const url = new URL(location.href);
    // Consume this navigation request before async loading. Refresh and Back
    // should restore the list without opening the same editor again.
    const featureId = tabKey === 'features' && key === 'features' ? url.searchParams.get('featureId') : null;
    const routeId = url.searchParams.get('routeId');
    url.searchParams.delete('routeId');
    url.searchParams.delete('featureId');
    url.searchParams.delete('tab');
    url.searchParams.delete('skillChannel');
    const page = !canManageAI() ? 'models'
      : ['calls','cutProgress'].includes(requested) ? 'calls'
      : ['skills','prompts'].includes(requested) ? 'prompts'
      : featureId !== null || requested === 'models' ? 'models' : 'channels';
    const detail = {...request};
    if (featureId !== null) Object.assign(detail,{featureId,routeId});
    if (requested === 'skills') {
      detail.featureId ||= 'cut.copywrite';
      detail.legacyChannel = params.get('skillChannel');
    }
    const aiChanged = key === 'features' && page !== aiPage;
    const navKey = key === 'features' ? ({channels:'channels',calls:'cutProgress'}[page] || 'features') :
      key === 'plans' && ['members','ledger'].includes(requested) ? requested : key;
    const sectionChanged = key === 'plans' && location.hash.slice(1) !== navKey;
    url.hash = key === 'features' ? (page === 'channels' ? 'features' : page) : navKey;
    history[(changed || aiChanged || sectionChanged) && !restore ? 'pushState' : 'replaceState']({tab:key}, '', url);
    stopCutProgress();
    state.tab = key;
    $$('.nav-item').forEach(b => b.classList.toggle('active', b.dataset.tab === navKey));
    $$('.tab-pane').forEach(p => p.classList.toggle('active', p.dataset.pane === key));
    const activeNav = $('#mainNav .nav-item.active .nav-lbl');
    $('#pageTitle').textContent = page==='prompts' && key==='features' ? '提示词偏好' : activeNav?.textContent || TAB_META[key].title;
    if (key === 'plans') {
      const panel = $('[data-pane=plans]');
      const members = $('#tierGrid'), ledger = $('#financeForm').closest('section');
      for (const child of panel.children) {
        const membership = child === members || child.contains($('#tierMembersBody'));
        child.classList.toggle('hidden',navKey === 'members' ? !membership : navKey === 'ledger' ? child!==ledger : false);
      }
    }
    adminShellUI.selectTab();
    $$('#mainNav [data-tab]').forEach(button => {
      if (button.dataset.tab === navKey) button.setAttribute('aria-current', 'page');
      else button.removeAttribute('aria-current');
    });
    const loaders = {
      businessReport: loadBusinessReport,
      cutBilling: loadCutBills,
      configRelease: loadConfigRelease,
      cutProgress: watchCutProgress,
      overview: loadOpsOverview,
      users: () => loadUserBoard().then(renderUsersTable),
      plans: loadPlans, entitlements: loadTools, announcements: loadAnnouncements,
      features: () => showAI(page, detail, request.refresh), applications: loadApplications, website: loadWebsiteAndSecurity, support: loadSupportSessions, bugs: loadAdminBugs,
      contact: loadContactAndTickets, payments: loadPaymentsAndOAuth, login: loadPaymentsAndOAuth,
      media: loadMedia
    };
    try { await loaders[key](); } catch (err) { toast(err.message); }
    if (state.tab === key) scroll.scrollTop = sectionChanged ? 0 : top;
  }

  /* ═════════ 3. 登录门控与全量实时大盘 (overview) ═════════ */
  function showAuthGate(msg = '') {
    stopCutProgress();
    const shell = $('#adminShell');
    if (shell) shell.classList.add('hidden');
    $('#authGate').classList.remove('hidden');
    $('#gateApiBase').value = state.apiBase || '';
    const box = $('#gateMsg');
    if (msg) {
      box.textContent = msg;
      box.classList.remove('hidden');
    } else {
      box.classList.add('hidden');
    }
  }

  function hideAuthGate() {
    $('#authGate').classList.add('hidden');
    const shell = $('#adminShell');
    if (shell) shell.classList.remove('hidden');
  }

  async function doGateLogin() {
    const base = $('#gateApiBase').value.trim().replace(/\/+$/, '');
    const username = $('#gateUsername').value.trim();
    const password = $('#gatePassword').value;
    if (!username || !password) {
      showAuthGate('请输入管理员账号与密码');
      return;
    }
    const btn = $('#gateLoginBtn');
    btn.disabled = true;
    state.apiBase = base;
    try {
      let loginRes = null;
      try {
        loginRes = await api('/api/v1/auth/login', { json: { username, password } });
      } catch (_) {
        loginRes = await api('/api/v1/portal/auth/login', { json: { account: username, password } });
      }
      const tok = loginRes.token || loginRes.accessToken || '';
      if (!tok) throw new Error('未获取到有效登录凭证');
      persistAuth(tok, base);
      await bootstrapAdmin();
      if (!state.adminUser) return;
      toast('已登录');
    } catch (e) {
      showAuthGate(e.message || '登录失败，请确认管理员账号与密码');
    } finally {
      btn.disabled = false;
    }
  }

  function setBadge(id, count) {
    const el = $('#' + id);
    if (!el) return;
    const n = Number(count || 0);
    el.textContent = n > 99 ? '99+' : String(n);
    el.classList.toggle('hidden', n <= 0);
  }

  async function loadDashboard() {
    if (state.role !== 'super') return;
    const [res, count] = await Promise.all([api('/api/v1/webmaster/dashboard'), api(reviewPath + '?count=1').catch(() => null)]);
    if (count) setBadge('badge-reviews', count.pending);
    const d = res.dashboard;
    state.dashboard = d;
    if (res.contactProfile) {
      state.contactProfile = res.contactProfile;
      state.cannedReplies = res.contactProfile.cannedReplies || [];
    }

    const modeTxt = d.runtime.mode === 'server' ? '云端生产服务模式' : '本机离线微内核';
    $('#runtimeBadgeText').textContent = `${modeTxt} · v${d.runtime.version}`;

    const k = d.kpis;
    setBadge('badge-maint', (k.urgentMaintenanceCount || 0) + (k.warningMaintenanceCount || 0));
    setBadge('badge-support', k.waitingSupportSessions || 0);
    setBadge('badge-bugs', (k.openBugs || 0) + (k.inProgressBugs || 0));
    setBadge('badge-contact', k.openContactTickets || 0);

    renderMaintenanceList();
    renderWebsiteSummary(d);
    renderActivityFeed(d.recentActivities || []);
  }

  /* ─── 通用小工具 ─── */
  function fmtDate(raw) {
    if (!raw) return '-';
    const d = new Date(raw);
    if (Number.isNaN(d.getTime())) return '-';
    const p = n => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
  }

  function fmtShort(raw) {
    if (!raw) return '-';
    const d = new Date(raw);
    if (Number.isNaN(d.getTime())) return '-';
    const p = n => String(n).padStart(2, '0');
    return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
  }

  function relTime(raw) {
    if (!raw) return '从未';
    const t = new Date(raw).getTime();
    if (Number.isNaN(t)) return '-';
    const diff = (Date.now() - t) / 1000;
    if (diff < 60) return '刚刚';
    if (diff < 3600) return Math.floor(diff / 60) + ' 分钟前';
    if (diff < 86400) return Math.floor(diff / 3600) + ' 小时前';
    if (diff < 86400 * 30) return Math.floor(diff / 86400) + ' 天前';
    return fmtDate(raw);
  }

  function surfaceShort(sf) {
    const k = String(sf || '').toLowerCase();
    if (k === 'desktop_app' || k === 'desktop' || k === 'app') return '桌面端';
    if (k === 'download_center') return '下载页';
    if (k === 'website' || k === 'web' || k === 'workspace_web') return '网页端';
    return '';
  }

  function isPaidTier(t) {
    return t === 'pro_monthly' || t === 'pro_yearly' || t === 'studio_flagship';
  }

  function renewCell(u) {
    if (u.tier === 'admin') return '<span class="muted">—</span>';
    if (!u.renewAt) return '<span class="muted">-</span>';
    const d = Number(u.daysLeft || 0);
    let cls = 'ok';
    let txt = `剩 ${d} 天`;
    if (d < 0) { cls = 'err'; txt = `已过期 ${-d} 天`; }
    else if (d <= 7) { cls = 'warn'; }
    return `<span class="pill ${cls}">${esc(txt)}</span> <span class="muted" title="${esc(new Date(u.renewAt).toLocaleString())}">${esc(fmtDate(u.renewAt))}</span>`;
  }

  function tierPill(u) {
    const cls = u.tier === 'admin' ? 'info' : isPaidTier(u.tier) ? 'ok' : u.tier === 'trial' ? '' : 'err';
    return `<span class="pill ${cls}">${esc(u.tierName || '-')}</span>`;
  }

  function versionCell(u, latest) {
    if (!u.clientVersion) return '<span class="muted">未上报</span>';
    const old = latest && u.clientVersion !== latest;
    return `<span class="pill ${old ? 'warn' : ''}" title="${old ? '不是最新版' : ''}">v${esc(u.clientVersion)}</span>`;
  }

  /* ─── 用户数据（用户页 / 总览 / 会员档位共用） ─── */
  async function loadUserBoard(force) {
    if (!force && state.userBoard && Date.now() - (state.userBoardAt || 0) < 5000) return state.userBoard;
    const res = await api('/api/v1/webmaster/users/board');
    state.userBoard = res.users || [];
    state.billSummary = null;
    if (state.adminUser?.role === 'admin') {
      try {
        const data = await api('/api/v1/cut/admin/operations');
        const summary = new Map();
        for(const row of data.items || []) {
          if(!row.inDay || !row.userId) continue;
          const item=summary.get(row.userId)||{fen:0, pending:0, points:0,team:0};
          if(row.money) item.fen+=row.money.netFen; else item.pending++;
          if(row.payer==='personal')item.points+=row.points||0;
          if(row.payer==='team')item.team+=row.points||0;
          summary.set(row.userId,item);
        }
        state.billSummary=summary;
      } catch (_) { /* Standalone admin can run against older servers. */ }
    }
    state.userBoardAt = Date.now();
    refreshVersionOptions();
    return state.userBoard;
  }

  function latestVersion() {
    const d = state.dashboard;
    return d && d.kpis ? String(d.kpis.latestReleaseVersion || '').replace(/^v/, '') : '';
  }

  /* ─── 总览 ─── */
  let opsGeneration = 0;
  async function loadOpsOverview() {
    const generation = ++opsGeneration;
    const current = () => generation === opsGeneration && state.tab === 'overview';
    const box = $('#opsBoard');
    box.textContent = '正在读取运营数据…';
    if (state.role === 'super') loadUserBoard(true).then(() => {
      if (current()) renderOverviewUsers();
    }).catch(err => toast(err.message));
    let board;
    try { board = await api('/api/v1/webmaster/ops-board'); }
    catch (err) { if (current()) box.textContent = '看板读取失败 · ' + err.message; return; }
    if (!current()) return;
    const date = d => new Date(d).toLocaleString('zh-CN', {timeZone:'Asia/Shanghai',hour12:false});
    const stamp = date(board.at);
    const yuan = n => '¥' + (n/100).toFixed(2);
    const cards = board.cards;
    const pending = cards.find(c => c.Key === 'pending');
    if (pending) setBadge('badge-reviews',pending.Total);
    const rowLabels = {user:'查看用户',review:'核实订单',cash:'核对流水',support:'进入会话',announcements:'查看公告',cutProgress:'查看进度',cutBilling:'进入对账',businessReport:'财务报表',configRelease:'配置发布',website:'版本管理'};
    const terms = {failed:'失败',timed_out:'超时',interrupted:'中断',expired:'过期',confirmed:'待执行',running:'执行中',queued:'排队中',ready:'待应用',applied:'已应用',settled:'已结算',released:'已解冻',cancelled:'已取消',preview:'兼容预览',pilot:'灰度',pass:'验收',rollback:'撤回',full:'全量',stable:'正式版',beta:'测试版'};
    const text = s => s.split(' · ').map(x => Object.hasOwn(terms, x) ? terms[x] : x).join(' · ');
    const summary = () => {
      $('#superOverview').classList.toggle('hidden', state.role !== 'super');
      box.innerHTML = adminShellUI.overview(cards, stamp, esc, yuan);
      if (pending?.Total) {
        $('#opsFirst').onclick = () => act(pending.Rows.at(-1));
      }
      if ($('#opsPriorityAction')) $('#opsPriorityAction').onclick = () => details(cards.find(c => c.Todo && c.Total));
      $$('[data-ops]',box).forEach(b => b.onclick = () => details(cards.find(c => c.Key === b.dataset.ops)));
    };
    const act = async row => {
      if (!current()) return;
      try {
        if (row.Action === 'user') return showUser(row.ID);
        if (row.Action === 'support') return jumpToConversation('support',row.ID);
        if (row.Action === 'review') {
          const [fresh] = await Promise.all([api(reviewPath),loadUserBoard(true)]);
          if (!current() || $('#cfgModal').open) return;
          const item = fresh.items.find(x => !x.review && x.order.id === row.ID && x.order.status === 'pending_review');
          if (!item) { toast('订单状态已变化，正在刷新待办'); return loadOpsOverview(); }
          reviewData = fresh;
          return openReview(item.order);
        }
        if (row.Action === 'cash') {
          $('#financeForm').reset();
          $('#financeNumber').value = row.ID;
          await switchTab('plans');
          $('#financeForm').scrollIntoView({block:'center'});
          return;
        }
        if (row.Action === 'businessReport') {
          const f = $('#businessFilters').elements;
          f.from.value = f.to.value = new Date(Date.parse(row.At)+28800000).toISOString().slice(0,10);
          f.userId.value = row.Title;
          f.model.value = f.appId.value = '';
        }
        await switchTab(row.Action);
        if (row.Action === 'announcements') loadAnnIntoEditor(state.announcements.find(a => a.id === row.ID));
        if (row.Action === 'cutProgress' || row.Action === 'cutBilling') {
          const tr = $$(row.Action === 'cutProgress' ? '#cutProgressRows tr' : '#cutBillRows tr').find(el => el.textContent.includes(row.ID));
          if (tr) { tr.scrollIntoView({block:'center'}); tr.classList.add('ops-highlight'); }
        }
      } catch (err) { toast(err.message); }
    };
    const details = c => {
      $('#superOverview').classList.add('hidden');
      box.innerHTML = `<div class="panel"><button class="btn btn-ghost" id="opsBack">← 返回总览</button>
        <div class="ops-heading"><h2 id="opsDetailTitle">${esc(c.Title)} · ${c.Total} 条${c.Fen ? ' · '+yuan(c.Fen) : ''}</h2>
        <span>${esc(c.Period)} · ${esc(stamp)}</span></div>
        <input class="input" id="opsSearch" type="search" aria-label="筛选明细" placeholder="在当前明细中查找名称、编号或状态">
        <div id="opsRows"></div><div id="opsPages" class="ops-heading"></div></div>`;
      const render = (page=0) => {
        const key = $('#opsSearch').value.trim().toLowerCase();
        const rows = c.Rows.filter(r => [r.Title,r.ID,r.Detail,text(r.Detail)].join(' ').toLowerCase().includes(key));
        const part = rows.slice(page*20,page*20+20);
        $('#opsRows').innerHTML = part.map((r,i) => `<div class="ops-row"><div><b>${esc(r.Title)} ${r.Fen ? yuan(r.Fen) : ''}</b>
          <div>${esc(text(r.Detail))}</div><small>${esc(date(r.At))} · ${esc(r.ID)}</small></div>
          <button class="btn" data-ops-row="${i}">${rowLabels[r.Action]}</button></div>`).join('') || '<p class="muted">没有匹配记录</p>';
        $$('[data-ops-row]',box).forEach(b => b.onclick = () => act(part[b.dataset.opsRow]));
        $('#opsPages').innerHTML = `<button class="btn" id="opsPrev" ${page?'':'disabled'}>上一页</button>
          匹配 ${rows.length} 条 · 第 ${page+1} 页<button class="btn" id="opsNext" ${(page+1)*20>=rows.length?'disabled':''}>下一页</button>`;
        $('#opsPrev').onclick = () => render(page-1);
        $('#opsNext').onclick = () => render(page+1);
      };
      $('#opsBack').focus();
      $('#opsBack').onclick = () => { summary(); $('[data-ops="'+c.Key+'"]').focus(); };
      $('#opsSearch').oninput = () => render();
      render();
      $('#mainScroll').scrollTop = 0;
    };
    summary();
  }

  function renderMaintenanceList() {
    const d = state.dashboard;
    if (!d) return;
    const items = d.maintenanceItems || [];
    const todo = items.filter(m => m.severity === 'urgent' || m.severity === 'warning');
    const ok = items.filter(m => m.severity !== 'urgent' && m.severity !== 'warning');
    const box = $('#maintList');
    $('#maintenanceCount').textContent = todo.length ? String(todo.length) : '';
    box.innerHTML = todo.length
      ? todo.map(m => `
        <div class="maint-item ${esc(m.severity)}">
          <div class="maint-main">
            <div class="maint-title-row">
              <span class="pill ${m.severity === 'urgent' ? 'err' : 'warn'}">${m.severity === 'urgent' ? '紧急' : '建议'}</span>
              <span class="maint-title">${esc(m.title)}</span>
            </div>
            ${m.detail ? `<div class="maint-desc">${esc(m.detail)}</div>` : ''}
          </div>
          <button type="button" class="btn ${m.severity === 'urgent' ? 'btn-primary' : 'btn-ghost'} btn-sm" data-goto="${esc(m.targetTab)}">${esc(m.actionLabel || '处理')} →</button>
        </div>`).join('')
      : `<div class="empty-box">没有需要处理的事</div>`;
    $('#healthySummary').textContent = `运行正常（${ok.length}）`;
    $('#healthyList').innerHTML = ok.map(m => `
      <div class="healthy-row" data-goto="${esc(m.targetTab)}"><span class="ok-dot"></span>${esc(m.title)}</div>
    `).join('');
  }

  function renderWebsiteSummary(d) {
    const w = d.website || {};
    const r = d.runtime || {};
    const pays = (w.configuredPayProviders && w.configuredPayProviders.length) ? w.configuredPayProviders.join('、') : '未配置';
    const rows = [
      ['服务端版本', `v${r.version || '-'}`],
      ['已运行', fmtUptime(r.uptimeSeconds)],
      ['数据存储', w.dbFallbackActive || !w.dbDriver || w.dbDriver === 'local_store' ? '本地存储 · 正常' : w.dbDriver],
      ['开放注册', w.allowFreeRegister ? '开' : '关'],
      ['收款', pays],
      ['快捷登录', `Google ${w.googleOAuthReady ? '已配置' : '未配置'}`],
      ['客服微信', w.supportWeChat || '-']
    ];
    $('#websiteSummaryKv').innerHTML = rows.map(([k, v]) =>
      `<div class="kv-row"><span>${esc(k)}</span><b>${esc(v)}</b></div>`
    ).join('');
  }

  function renderActivityFeed(items) {
    const box = $('#activityFeedList');
    const list = (items || []).slice(0, 12);
    if (!list.length) {
      box.innerHTML = `<div class="empty-box">暂无动态</div>`;
      return;
    }
    box.innerHTML = list.map(it => `
      <div class="feed-item">
        <div class="feed-top"><span>${esc(it.title)}</span><span class="muted">${esc(relTime(it.createdAt))}</span></div>
        ${it.subtitle ? `<div class="feed-sub">${esc(it.subtitle)}</div>` : ''}
      </div>
    `).join('');
  }

  function renderOverviewUsers() {
    const board = state.userBoard || [];
    const latest = latestVersion();
    const rows = board.filter(u => u.tier !== 'admin').slice(0, 6);
    $('#recentUsersBody').innerHTML = rows.length
      ? rows.map(u => `
        <tr class="clickable" data-open-user="${esc(u.id)}">
          <td><b>${esc(u.displayName || u.username)}</b> <span class="muted">@${esc(u.username)}</span></td>
          <td>${esc(fmtShort(u.createdAt))}</td>
          <td>${versionCell(u, latest)}</td>
          <td>${tierPill(u)}</td>
          <td>${renewCell(u)}</td>
        </tr>`).join('')
      : `<tr><td colspan="5" class="muted">暂无用户</td></tr>`;
  }

  /* ═════════ 4. 公告撰写与全端发布中心 (announcements) ═════════ */
  const ANN_TEMPLATES = {
    version: {
      title: '花花工具箱新版发布 · 剪辑与协同体验全面升级',
      category: 'version',
      level: 'important',
      marquee: '新版现已上线！支持软件内 SHA-256 校验一键升级，网页与桌面端权益实时同步。',
      content: '亲爱的创作者们：\n花花工具箱迎来了新一轮功能升级：\n1. 新增站长在线实时客服沟通与快捷工单回执；\n2. 优化 831 批量剧本下载与剪映草稿分集稳定性；\n3. 桌面端点击右上角菜单「检查更新」即可无损升级（保留全部本地作品与草稿）。',
      actionLabel: '查看更新日志',
      actionUrl: '#changelog',
      showWeb: true,
      popup: true
    },
    maintenance: {
      title: '云端节点例行升级维护预告',
      category: 'maintenance',
      level: 'urgent',
      marquee: '今晚 02:00 - 02:30 进行云端服务平滑升级，桌面本机微内核离线创作不受影响。',
      content: '各位团队伙伴请注意：\n我们将于今日凌晨 02:00 - 02:30 进行云服务器性能优化与安全加固。\n• 维护期间云端充值与多人画布可能出现短暂闪断；\n• Windows 客户端「本机离线微内核」及已缓存的离线会员租约 100% 正常可用，请放心剪辑出片！',
      actionLabel: '了解双模架构',
      actionUrl: '#modes',
      showWeb: true,
      popup: true
    },
    promo: {
      title: '限时充值加赠福利 · 充积分立享额外赠金',
      category: 'promo',
      level: 'important',
      marquee: '限时福利开启：开通专业会员或购买积分加油包，自动加赠额外积分与账户赠金！',
      content: '花花创作季福利开启：\n1. 活动期间在官网或客户端充值指定档位，立享额外赠送积分与赠金余额；\n2. 网页端与 Windows 桌面客户端共享同一份实时账单，一次充值全端通用；\n3. 团队批量采购欢迎点击「联系我们」直连站长获取专属折扣。',
      actionLabel: '前往会员与加赠',
      actionUrl: '#pricing',
      showWeb: true,
      popup: false
    },
    notice: {
      title: '花花工具箱日常运营服务提示',
      category: 'notice',
      level: 'info',
      marquee: '遇到任何软件问题可随时点击右下角「在线客服」或提交「Bug 反馈」，站长实时跟进处理。',
      content: '感谢大家使用花花工具箱！\n如果您在日常短剧剪辑、配音或团队协作中有任何功能建议或遇到异常，欢迎通过「实时沟通」或「Bug 反馈中心」告诉我们，每一条反馈都会收到站长的跟进回执。',
      actionLabel: '',
      actionUrl: '',
      showWeb: true,
      popup: false
    }
  };

  function updateAnnLivePreview() {
    const title = $('#annTitle').value.trim() || '公告标题预览';
    const cat = $('#annCategory').value;
    const marquee = $('#annMarquee').value.trim();
    const content = $('#annContent').value.trim() || '在这里输入公告正文，右侧将实时展示官网横幅与客户端弹窗效果…';
    const actLbl = $('#annActionLabel').value.trim();
    const showWeb = $('#annShowWebsite').checked;
    const popup = $('#annPopupBoot').checked;

    const catMap = { version: '版本更新', notice: '官方公告', promo: '限时活动', maintenance: '维护预告' };
    const summary = marquee || content.replace(/\s+/g, ' ').slice(0, 72);

    $('#previewWebBanner').innerHTML = showWeb
      ? `<div><span class="pill ok">${esc(catMap[cat] || '公告')}</span> <strong style="margin-left:6px">${esc(title)}</strong> <span class="muted">· ${esc(summary)}</span></div>
         <span class="pill info">${esc(actLbl || '查看全文 →')}</span>`
      : `<span class="muted">（当前未勾选「同步展示到官网顶部横幅」，仅在客户端通知中心生效）</span>`;

    $('#previewClientModal').innerHTML = `
      <div class="row-inline" style="justify-content:space-between;margin-bottom:8px">
        <span class="pill ${popup ? 'ok' : ''}">${popup ? '下次启动主动弹窗' : '仅静默收入通知中心'}</span>
        <span class="muted">发布人：站长</span>
      </div>
      <h4>${esc(title)}</h4>
      <div class="ann-pre-body">${esc(content)}</div>
    `;
  }

  function resetAnnForm() {
    $('#annEditId').value = '';
    $('#annTitle').value = '';
    $('#annCategory').value = 'version';
    $('#annLevel').value = 'important';
    $('#annMarquee').value = '';
    $('#annContent').value = '';
    $('#annActionLabel').value = '';
    $('#annActionUrl').value = '';
    $('#annShowWebsite').checked = true;
    $('#annPopupBoot').checked = true;
    $('#annPinned').checked = false;
    $('#annSaveHint').textContent = '新建模式';
    updateAnnLivePreview();
  }

  async function loadAnnouncements() {
    try {
      const res = await api('/api/v1/webmaster/announcements');
      state.announcements = res.announcements || [];
      renderAnnHistory();
      if (!$('#annTitle').value && state.announcements.length > 0) {
        loadAnnIntoEditor(state.announcements[0]);
      } else {
        updateAnnLivePreview();
      }
    } catch (e) {
      toast(e.message);
    }
  }

  function loadAnnIntoEditor(a) {
    if (!a) return;
    $('#annEditId').value = a.id || '';
    $('#annTitle').value = a.title || '';
    $('#annCategory').value = a.category || 'notice';
    $('#annLevel').value = a.level || 'important';
    $('#annMarquee').value = a.marqueeText || '';
    $('#annContent').value = a.content || '';
    $('#annActionLabel').value = a.actionLabel || '';
    $('#annActionUrl').value = a.actionUrl || '';
    $('#annShowWebsite').checked = a.showOnWebsite !== false;
    $('#annPopupBoot').checked = Boolean(a.popupOnBoot);
    $('#annPinned').checked = Boolean(a.pinned);
    $('#annSaveHint').textContent = `正在编辑 v${a.version || 1}（发布后自动递增版本号推动未读提醒）`;
    updateAnnLivePreview();
  }

  function renderAnnHistory() {
    const box = $('#annHistoryList');
    if (!state.announcements.length) {
      box.innerHTML = `<div class="empty-box">暂无历史公告</div>`;
      return;
    }
    box.innerHTML = state.announcements.map(a => `
      <div class="ann-hist-card">
        <div style="min-width:0;flex:1">
          <div class="row-inline">
            <span class="pill info">v${esc(a.version)}</span>
            ${a.pinned ? '<span class="pill warn">置顶</span>' : ''}
            ${a.showOnWebsite ? '<span class="pill ok">官网</span>' : ''}
            ${a.popupOnBoot ? '<span class="pill">客户端弹窗</span>' : ''}
            <strong>${esc(a.title)}</strong>
          </div>
          <div class="muted" style="margin-top:3px">${esc(fmtTime(a.updatedAt))} · 发布人：${esc(a.author || '站长')}</div>
        </div>
        <div class="row-inline">
          <button type="button" class="btn btn-ghost btn-xs" data-ann-edit="${esc(a.id)}">载入编辑</button>
          <button type="button" class="btn btn-danger btn-xs" data-ann-del="${esc(a.id)}">删除</button>
        </div>
      </div>
    `).join('');
  }

  async function publishAnnouncement() {
    const title = $('#annTitle').value.trim();
    const content = $('#annContent').value.trim();
    if (!title || !content) {
      toast('请填写标题和正文');
      return;
    }
    updateAnnLivePreview();
    const preview = ['previewWebBanner','previewClientModal'].map(id => {
      const block = $('#' + id).cloneNode(true);
      block.removeAttribute('id');
      return block;
    });
    $('#cfgModalBody').replaceChildren(...preview);
    showDrawer('公告发布预览', '确认后将按所选渠道发布公告。', '确认发布', () => submitAnnouncement(title, content));
  }

  async function submitAnnouncement(title, content) {
    const btn = $('#cfgModalSave');
    btn.disabled = true;
    try {
      const res = await api('/api/v1/webmaster/announcements', {
        json: {
          id: $('#annEditId').value.trim(),
          title,
          marqueeText: $('#annMarquee').value.trim(),
          content,
          category: $('#annCategory').value,
          level: $('#annLevel').value,
          showOnWebsite: $('#annShowWebsite').checked,
          popupOnBoot: $('#annPopupBoot').checked,
          pinned: $('#annPinned').checked,
          published: true,
          actionLabel: $('#annActionLabel').value.trim(),
          actionUrl: $('#annActionUrl').value.trim()
        }
      });
      state.announcements = res.announcements || [];
      if (res.announcement) loadAnnIntoEditor(res.announcement);
      renderAnnHistory();
      btn.disabled = false;
      closeCfgModal();
      toast('公告已发布');
      loadDashboard().catch(() => {});
    } catch (e) {
      $('#cfgModalHint').textContent = e.message;
    } finally {
      btn.disabled = false;
    }
  }

  /* ═════════ 5. 网站信息、安装包分发与安全门控 (website) ═════════ */
  const registryPath = '/api/v1/webmaster/applications';
  let registryGeneration = 0;
  let aiPage = 'channels';
  const canManageAI = () => !!state.token && ['ai','super'].includes(state.role);
  const runtimeControls=window.createRuntimeControls({
    api,state,openFeature:editFeature,refresh:()=>loadFeatures(++registryGeneration)
  });
  function resetAI() {
    runtimeControls.reset();
    ++registryGeneration;
    $('#aiChannels').replaceChildren();
    $('#aiPreferences').replaceChildren();
    clearCutAdminToken();
    try {
      sessionStorage.removeItem('cut.bill.user');
      sessionStorage.removeItem('cut.orders.owner');
    } catch (_) {}
  }
  // 接口管理页被拒绝或出错时返回的是 JSON，先探测，别让浏览器原样显示。
  async function consoleReady() {
    try {
      const res = await fetch('/api/v1/cut/admin-ui/?embed=1', { cache: 'no-store' });
      return res.ok && (res.headers.get('Content-Type') || '').startsWith('text/html');
    } catch (_) {
      return false;
    }
  }
  async function mountChannels(refresh) {
    const host = $('#aiChannels');
    if (!canManageAI()) return;
    if (!/^https?:$/.test(location.protocol) || (state.apiBase && state.apiBase !== location.origin)) {
      host.textContent = '请在目标服务器的 /admin/ 页面登录后管理渠道。';
      return;
    }
    if (host.querySelector('iframe') && !refresh) return;
    host.textContent = '正在打开渠道管理…';
    const generation = registryGeneration;
    if (!await consoleReady()) {
      if (generation === registryGeneration) host.textContent = '渠道管理暂时打不开，可能是服务器还没更新到相同版本。请稍后点「刷新」重试。';
      return;
    }
    if (generation !== registryGeneration) return;
    try {
      sessionStorage.setItem('cut.admin.token', state.token);
      const frame = document.createElement('iframe');
      frame.title = '渠道管理';
      frame.src = '/api/v1/cut/admin-ui/?embed=1';
      frame.onload = () => {
        if (host.contains(frame)) clearCutAdminToken();
      };
      host.replaceChildren(frame);
    } catch (_) {
      clearCutAdminToken();
      host.textContent = '请允许同源会话存储后刷新。';
    }
  }
  async function showAI(page, detail, refresh) {
    aiPage = page;
    const generation = ++registryGeneration;
    for (const pane of $$('[data-ai-page]')) pane.hidden = pane.dataset.aiPage !== page;
    if (page === 'models') return loadFeatures(generation, detail);
    if (!canManageAI()) return;
    if (page === 'calls') return watchCutProgress();
    if (page === 'channels') return mountChannels(refresh);
    if (detail.legacyChannel) {
      const plans = await api('/api/v1/cut/admin/edit-skills');
      if (generation !== registryGeneration || state.tab !== 'features') return;
      const plan = plans.skills?.find(s => s.channelId === detail.legacyChannel);
      if (plan) detail = {featureId:plan.featureId || 'cut.copywrite',skillId:plan.id};
    }
    if (refresh || detail.featureId || !$('#aiPreferences').childElementCount)
      window.dispatchEvent(new CustomEvent('hh:preferences',{detail}));
  }
  function navigateAI(page, data) {
    if (!canManageAI() || !['features','applications'].includes(state.tab)) return;
    const detail = {};
    for (const key of ['featureId','routeId','skillId','modelId','channelId']) {
      const value = data?.[key] ?? '';
      if (typeof value !== 'string' || value.length > 256) return;
      detail[key] = value;
    }
    switchTab(page,false,detail);
  }
  window.addEventListener('message', e => {
    const frame = $('#aiChannels iframe');
    if (e.origin !== location.origin || !frame || e.source !== frame.contentWindow ||
        state.tab !== 'features' || aiPage !== 'channels' || e.data?.type !== 'hh:configure') return;
    navigateAI('models',e.data);
  });
  window.addEventListener('hh:prompts', e => navigateAI('prompts',e.detail));
  window.addEventListener('hh:models', e => navigateAI('models',e.detail));
  $('#providerBills').onclick = () => openModelConnections(null,false,true);
  $('#featureLibrary').onclick = () => switchTab('channels');

  let cutFeatures = [];
  // 声音设计、拆分声音：开关、单价、模型都在新版后台自己的页面，这里只列出来
  const isSound = f => f.billing === 'sound';
  const soundNote = '在新版后台的声音设计页管理';
  let featureUsage = new Map(), skillTerms = new Map(), usageMessage = '';
  let modelOptions = new Map(), modelStatus = '';
  const unavailableModels = new Map(), routeProblems = new Map(), savedRoutes = new Map();
  const modelFeatures = new Set(['cut.copywrite','cut.agent','cut.title','cut.translate','cut.vision','cut.tts','cut.asr','cut.sfx.text','cut.sfx.video']);
  // Match the channel picker's saved-route checks. These are candidates only.
  function listCandidates(routes, health, channels) {
    const result = new Map();
    for(const id of modelFeatures) {
      const choices=[], seen=new Set();
      for(const r of window.hhModelChoices(id,channels,routes)){
        if(!r.catalog || !r.channelId)continue;
        const key=JSON.stringify([r.channelId,r.model]);
        if(seen.has(key))continue;
        seen.add(key);
        if(r.reason){
          routeProblems.set(r.id,r.reason);
          if(!unavailableModels.has(id))unavailableModels.set(id,new Set());
          unavailableModels.get(id).add(r.reason);
          continue;
        }
        const h=health?.find(x=>x.id===r.id&&x.model===r.model);
        const warning=r.binding?.routeId?'已停用，可重选后启用':
          ['拒绝','缺少可用凭据'].includes(h?.auth)?'最近鉴权失败':
          h?.permission==='模型不匹配'||['配置不匹配','模型不匹配','响应不匹配'].includes(h?.protocol)?'请核对模型权限与协议':'';
        if(warning)routeProblems.set(r.id,warning);
        choices.push({id:r.id,model:r.model,disabled:!!warning,label:r.source+' · '+r.model+(r.voice?' · '+r.voice:'')+(warning?' · '+warning:'')});
      }
      if(choices.length)result.set(id,choices);
    }
    return result;
  }
  const quickFeatures = [
    ['cut.agent','对话改片'], ['cut.copywrite','剧本粗剪'], ['cut.vision','视频分析'],
    ['cut.sfx.text','文字音效'], ['cut.music.plan','音乐生成']
  ];
  function selectFeatureApp(canvas) {
    $('#cutFeatureList').hidden = canvas;
    $('#canvasReserve').hidden = !canvas;
    $('#localSkillPreview').hidden = canvas || !canManageAI();
    for (const [id,active] of [['featureCanvas',canvas],['featureCut',!canvas]]) {
      $('#'+id).setAttribute('aria-pressed',String(active));
      $('#'+id).classList.toggle('active',active);
    }
  }
  $('#featureCanvas').onclick = () => selectFeatureApp(true);
  $('#featureCut').onclick = () => selectFeatureApp(false);
  $('#canvasRegistry').onclick = async () => {
    await switchTab('applications');
    if (state.tab==='applications' && !$('#canvasPlan').hidden) $('#canvasPlan').scrollIntoView({block:'start'});
  };
  const rankUsage = (a,b) => b.users-a.users || b.calls-a.calls || a.featureId.localeCompare(b.featureId) || a.skillId.localeCompare(b.skillId);
  const usageLabel = s => esc(s.name || s.skillId)+' · '+esc(s.users)+' 人 / '+esc(s.calls)+' 次';
  const readiness = new Map();
  let skillRecords = [], checking = false, plansLoaded = false, releaseView;
  const selectedPlans = id => skillRecords.filter(s => (s.featureId || 'cut.copywrite') === id && s.enabled !== false && s.selected !== false);
  function draftPrice(f) {
    if (f.billing === 'free') return '免费';
    if (f.billing === 'account') return '查询不扣费';
    if (!plansLoaded || f.category !== 'ai') return '待核验';
    const ids=readiness.get(f.featureId)?.planIds;
    const labels = selectedPlans(f.featureId).filter(s=>!ids||ids.includes(s.id)).map(({pricing:p,name}) => {
      if (!p) return '原价待核验';
      const unit = {call:'次', minute:'分钟'}[p.unit];
      const base = p.unit==='second' && p.secondMicros>0 ? p.secondMicros/1e6+' 积分/秒' : p.unit==='free' ? '免费' : unit && Number.isInteger(p.points) && p.points>0 ? p.points+' 积分/'+unit : '待核验';
      return [p.unit==='second'?name:'',base,p.ttsExtraPoints?'配音 +'+p.ttsExtraPoints:'',p.sfxExtraPoints?'音效 +'+p.sfxExtraPoints:''].filter(Boolean).join(' · ');
    });
    return [...new Set(labels)].join('、') || '未设置';
  }
  function publication(f) {
    if (f.category !== 'ai' || !modelFeatures.has(f.featureId)) return '不适用';
    if (!releaseView?.Live || !Array.isArray(releaseView.Current)) return '待核验';
    const live = releaseView.Current.some(p => p.FeatureID === f.featureId);
    const stable = releaseView.Live.Legacy ? '旧版待核验' : live ? '已发布' : '未发布';
    const last = releaseView.History?.[0];
    const testing = ['pilot','pass'].includes(releaseView.Live.Action) && last?.FeatureID === f.featureId;
    return stable + (testing ? ' · 灰度中' : '');
  }
  const canCheck = () => state.tab === 'features' && aiPage === 'models' && canManageAI();
  function checkedTargets() {
    return cutFeatures.filter(f => f.hidden && readiness.get(f.featureId)?.compiled &&
      $('#featureRows').querySelector('[data-feature-id="'+CSS.escape(f.featureId)+'"]'));
  }
  function updateBatch() {
    const count = checkedTargets().length;
    $('#checkReady').disabled = checking;
    $('#enableReady').disabled = checking || !count;
    $('#enableReady').textContent = count ? '启用已就绪项（'+count+'）' : '启用已就绪项';
  }
  // Workflow checks resolve saved pins, not just a matching model name.
  async function inspectFeature(f, client) {
    if (!modelFeatures.has(f.featureId)) return {reason:'当前客户端不支持云端执行'};
    if (!plansLoaded) return {reason:'配置待核验'};
    const rough = f.featureId === 'cut.copywrite';
    let selected = selectedPlans(f.featureId);
    if (!selected.length) return {reason:rough ? '尚未选用 Skill' :
      skillRecords.some(s=>s.featureId===f.featureId) ? '模型配置未启用' : '模型未设置'};
    const flows = await api('/api/v1/cut/admin/workflows?featureId='+encodeURIComponent(f.featureId));
    // Older templates with no saved steps are not included by the publisher.
    selected = selected.filter(s=>s.selected===true || flows.items.some(x=>x.planId===s.id));
    if(!selected.length)return {reason:rough?'尚未配置粗剪方案':'模型未设置',planIds:[]};
    const issues = [], bindings = [], internals = new Set();
    for (const skill of selected) {
      const flow = flows.items.find(x=>x.planId === skill.id);
      const prefix = rough ? skill.name+' · ' : '';
      if (!flow?.steps?.length) { issues.push(rough ? prefix+'未配置步骤' : '模型未配置'); continue; }
      const steps = flow.steps.filter(s=>s.enabled!==false);
      for (const step of steps) {
        if (step.featureId!==f.featureId) internals.add(step.featureId);
        for (const pin of [step.primary,step.backup].filter(Boolean)) {
          const r=savedRoutes.get(pin.routeId);
          if (!r || r.featureId!==step.featureId || r.model!==pin.model || routeProblems.has(pin.routeId)) {
            issues.push(prefix+step.id+' · '+(routeProblems.get(pin.routeId)||'模型已变更或不可用'));
          }
        }
      }
      if (flows.issues?.[skill.id]) { issues.push(prefix+flows.issues[skill.id]); continue; }
      const pin = steps.find(s=>s.featureId === f.featureId)?.primary;
      if (pin) {
        const r=savedRoutes.get(pin.routeId);
        bindings.push(r&&!r.useChannelKey ? (r.name||r.model)+'（旧配置）' : pin.model);
      }
      else issues.push(prefix+'未选择主模型');
      if (client) {
        try {
          await api('/api/v1/webmaster/config-drafts/compile',{json:{appId:f.appId,featureId:f.featureId,planId:skill.id,client}});
        } catch(err) { issues.push(prefix+err.message); }
      }
    }
    return {planIds:selected.map(s=>s.id),reason:issues.join('；'),compiled:!!client && !issues.length, bindings:[...new Set(bindings)],internals:[...internals]};
  }
  async function inspectList(generation, items, client) {
    for (const f of items) {
      if (generation !== registryGeneration || !canCheck()) return;
      let result;
      try {result = await inspectFeature(f,client);}
      catch(err) {result = {reason:'检查失败 · '+err.message};}
      if (generation !== registryGeneration || !canCheck()) return;
      readiness.set(f.featureId,result);
    }
    renderFeatures();
  }
  async function checkFeatures(enable) {
    if (checking || !canCheck()) return;
    const targets = enable ? checkedTargets() : cutFeatures.filter(f=>f.category==='ai' &&
      $('#featureRows').querySelector('[data-feature-id="'+CSS.escape(f.featureId)+'"]'));
    if (!targets.length) return toast('当前筛选没有可检查的 AI 功能');
    if (enable && !confirm('仅启用以下功能草稿，正式配置不变。\n'+targets.map(f=>f.name).join('、'))) return;
    const generation = ++registryGeneration;
    const current = () => generation === registryGeneration && canCheck();
    const status = $('#readyState');
    checking = true;
    updateBatch();
    $('#cutFeatureList').classList.add('checking');
    status.textContent = '正在核对已保存方案…';
    let saved = 0;
    try {
      const {client} = await api('/api/v1/webmaster/sync-devices?profile=1');
      if (!client?.features?.length) throw Error('未读取到客户端能力');
      if (!current()) return;
      readiness.clear();
      await loadUsage(generation);
      if (!current()) return;
      await inspectList(generation, targets, client);
      if (!current()) return;
      const ready = targets.filter(f=>readiness.get(f.featureId)?.compiled);
      if (enable) {
        for (const f of ready) {
          if (!current()) return;
          const {appId,featureId,name,sort,revision} = f;
          try {
            const updated = await api('/api/v1/webmaster/features',{method:'PUT',json:{appId,featureId,name,sort,revision,hidden:false}});
            f.hidden = false;
            f.revision = updated.revision;
            saved++;
          } catch(err) { readiness.set(featureId,{reason:err.message}); }
        }
      }
      if (!current()) return;
      status.textContent = enable ? '已启用草稿 '+saved+' / '+targets.length : '配置就绪 '+ready.length+' / '+targets.length;
      renderFeatures();
    } catch(err) { if (current()) status.textContent = err.message; }
    finally {
      if (current()) { checking=false; $('#cutFeatureList').classList.remove('checking'); updateBatch(); }
    }
  }
  $('#checkReady').onclick = ()=>checkFeatures(false);
  $('#enableReady').onclick = ()=>checkFeatures(true);
  async function loadUsage(generation) {
    const [skills, usage, routes, health, channels, release] = await Promise.allSettled([
      ...['edit-skills','skill-usage','routes','route-health','channels'].map(k=>api('/api/v1/cut/admin/'+k)),
      state.allowed.includes('configRelease') ? api('/api/v1/webmaster/config-release') : null
    ]);
    if (generation !== registryGeneration || !canManageAI()) return;
    modelOptions = new Map();
    unavailableModels.clear();
    routeProblems.clear();
    savedRoutes.clear();
    modelStatus = '模型信息暂不可用';
    runtimeControls.showLegacy(routes.value?.routes,cutFeatures);
    if (routes.value?.routes && channels.value?.items) {
      for(const r of routes.value.routes){
        savedRoutes.set(r.id,r);
        if(!r.enabled)routeProblems.set(r.id,'已停用，需重新选择模型');
        else if(r.credentialBlocked||!r.hasKey)routeProblems.set(r.id,'缺少可用凭据');
      }
      modelOptions = listCandidates(routes.value.routes,health.value?.items,channels.value.items);
      modelStatus = '暂无可选模型';
    }
    const plans = skills.value?.skills || [];
    skillRecords = plans;
    plansLoaded = Array.isArray(skills.value?.skills);
    releaseView = release.value;
    skillTerms = new Map();
    for (const s of plans) {
      const id = s.featureId || 'cut.copywrite';
      if (!skillTerms.has(id)) skillTerms.set(id,[]);
      skillTerms.get(id).push(s.name,s.id,s.channelId);
    }
    const names = new Map(plans.map(s=>[(s.featureId||'cut.copywrite')+'\n'+s.id,s.name]));
    const records = (usage.value?.items || []).map(s=>({...s,featureId:s.featureId||'cut.copywrite',
      name:names.get((s.featureId||'cut.copywrite')+'\n'+s.skillId)})).sort(rankUsage);
    featureUsage = new Map();
    for (const r of records) {
      if (!featureUsage.has(r.featureId)) featureUsage.set(r.featureId,[]);
      featureUsage.get(r.featureId).push(r);
    }
    usageMessage = usage.status==='rejected'?'统计暂不可用':'暂无成功调用';
    $('#usageList').innerHTML = records.length ? '<p class="muted">按各功能内 Skill 的累计去重用户数排列，仅统计成功调用，排除模拟数据。</p>'+
      records.map(r=>{
        const f = cutFeatures.find(f=>f.featureId===r.featureId);
        const title = esc(f?.name||r.featureId)+' · '+usageLabel(r);
        return f?'<button class="link-btn" data-skill-id="'+esc(r.skillId)+'" data-skill-feature="'+esc(f.featureId)+'">'+title+'</button>':'<span>'+title+'</span>';
      }).join('') : usageMessage;
    renderFeatures();
  }
  $('#usageList').onclick = e => {
    const b=e.target.closest('[data-skill-feature]');
    if (b) navigateAI('prompts',{featureId:b.dataset.skillFeature,skillId:b.dataset.skillId});
  };
  function renderFeatures() {
    const areas = { left: '左栏', right: '右栏', timeline: '时间线', top: '顶部工具栏' };
    const kinds = { local: '本地', resource: '在线资源', member: '会员', ai: 'AI' };

    const query = $('#featureSearch').value.trim().toLowerCase();
    const area = $('#featureArea').value;
    const kind = $('#featureKind').value;
    const rows = [];
    const priority = new Map(quickFeatures.map(([id],index) => [id,index]));
    const ordered = kind === 'models' ? cutFeatures.slice().sort((a,b) =>
      (priority.get(a.featureId) ?? 99) - (priority.get(b.featureId) ?? 99)) : cutFeatures;
    for (const f of ordered) {
      if (kind === 'models' ? f.category !== 'ai' && f.featureId !== 'cut.music.plan' : kind && f.category !== kind) continue;
      const entries = f.entries.filter(e => !area || area === e.area);
      if (!entries.length) continue;
      const route = [f.capability, f.mode].filter(Boolean).join(' / ');
      const stats = featureUsage.get(f.featureId)||[];
      const alias = quickFeatures.find(([id])=>id===f.featureId)?.[1];
      const choices = [...(modelOptions.get(f.featureId) || [])];
      const terms = [f.name, f.featureId, alias, route, ...choices.map(r=>r.label), ...(skillTerms.get(f.featureId)||[]), ...stats.flatMap(s=>[s.name,s.skillId]), ...entries.flatMap(e => [e.entryId, e.label, e.source])];
      if (!terms.join(' ').toLowerCase().includes(query)) continue;
      const links = entries.map(e => `<div title="${esc(e.source)}">${esc(areas[e.area])} · ${esc(e.label)}
        <br><code>${esc(e.entryId)}</code> · ${esc(e.source.split('/').pop())}</div>`);
      const title = alias && !f.name.includes(alias) && ['cut.vision','cut.music.plan','cut.sfx.text'].includes(f.featureId)
        ? alias+' · '+f.name : f.name;
      const models = !canManageAI() ? '' : f.featureId === 'cut.music.plan' ? '本机作曲' :
        f.category !== 'ai' ? '—' : !modelFeatures.has(f.featureId) ? '暂未适配' :
        !choices.length ? esc([...unavailableModels.get(f.featureId)||[]].join('、') || modelStatus) :
        `<select class="input route-picker" title="${esc(choices.map(r=>r.label).join('、'))}" data-pick="${esc(f.featureId)}" aria-label="选择模型 · ${esc(f.name)}">
          <option value="">选择渠道模型（${choices.length}）</option>
          ${choices.map(r=>'<option value="'+esc(r.id)+'">'+esc(r.label)+'</option>').join('')}</select>`;
      const usage = stats.length && canManageAI() ? (f.featureId==='cut.copywrite' ? usageLabel(stats[0]) : esc(stats.reduce((sum,r)=>sum+r.calls,0))+' 次调用') : '';
      const action = state.role === 'finance' ? '定价' : '编辑';
      const check = readiness.get(f.featureId);
      const readinessText = check?.reason || (check?.compiled ? '配置就绪' : check?.bindings?.length ? '已选模型' :
        f.category==='ai' ? '待核验' : f.featureId==='cut.music.plan' ? '仅本机' : '—');
      if (isSound(f)) {
        rows.push(`<tr data-feature-id="${esc(f.featureId)}">
        <td>${esc(title)}<details><summary>位置 · ${links.length}</summary>${esc(kinds[f.category])} · <code>${esc(f.featureId)}</code>${links.join('')}</details></td>
        <td>${canManageAI() ? soundNote : ''}</td><td>${soundNote}</td>
        <td data-label="收费（草稿）">${soundNote}</td><td data-label="发布状态">${soundNote}</td><td></td></tr>`);
        continue;
      }
      rows.push(`<tr data-feature-id="${esc(f.featureId)}">
        <td><button type="button" class="feature-name" data-open-feature="${esc(f.featureId)}" title="${action} · ${esc(title)}">${esc(title)}</button>${f.hidden ? '<small>草稿已停用</small>' : ''}
          <details><summary>位置 · ${links.length}</summary>${esc(kinds[f.category])} ·
          <code>${esc(f.featureId)}</code><small>排序 ${f.sort} · ${f.revision ? '草稿 v'+f.revision : '初始配置'} · ${esc(route)}</small>
          ${links.join('')}${check?.internals?.length ? '<small>内部处理 · '+esc(check.internals.join('、'))+'</small>' : ''}</details></td>
        <td>${models}${check?.bindings?.length ? '<small>草稿主模型 · '+esc(check.bindings.join('、'))+'</small>' : ''}</td>
        <td>${readinessText.length>60?'<details><summary>查看配置问题</summary>'+esc(readinessText)+'</details>':'<span class="'+(check?.reason?'check-issue':'')+'">'+esc(readinessText)+'</span>'}${usage ? '<small>'+usage+'</small>' : ''}</td>
        <td data-label="收费（草稿）">${esc(draftPrice(f))}</td>
        <td data-label="发布状态">${esc(publication(f))}</td>
        <td><button class="btn btn-soft btn-sm" aria-label="${action} · ${esc(title)}" data-edit-feature="${esc(f.featureId)}">${action}</button></td></tr>`);
    }
    $('#featureCount').textContent = rows.length + ' / ' + cutFeatures.length + ' 项';
    $('#featureRows').innerHTML = rows.join('') || '<tr><td colspan="6">没有匹配的功能</td></tr>';
    updateBatch();
  }
  $('#featureSearch').oninput = renderFeatures;
  $('#featureArea').onchange = $('#featureKind').onchange = renderFeatures;

  const featureEditor = window.createFeatureEditor({
    api, esc, state, switchTab, openModelConnections,
    saved(items) {
      cutFeatures = items;
      readiness.clear();
      $('#readyState').textContent = '';
      renderFeatures();
    },
    jump: async (tab, id) => {
      await switchTab(tab === 'features' ? 'models' : tab);
      if (state.tab === tab) editFeature(id);
    }
  });
  function editFeature(id, detail = {}) {
    const item = cutFeatures.find(f => f.featureId === id);
    if (item && isSound(item)) toast('「'+item.name+'」'+soundNote);
    else if (item) {
      const dialog = $('#featureDialog');
      dialog.dataset.routeId = detail.routeId || '';
      dialog.dataset.channelId = detail.channelId || '';
      dialog.dataset.modelId = detail.modelId || '';
      dialog.dataset.skillId = detail.skillId || '';
      featureEditor(item);

    }
    else toast('未找到功能，请刷新草稿');
  }
  $('#featureRows').onchange = e => {
    const select = e.target.closest('[data-pick]');
    if (!select || !canManageAI()) return;
    const routeId = select.value, id = select.dataset.pick;
    select.value = '';
    if (modelOptions.get(id)?.some(r=>r.id===routeId)) editFeature(id,{routeId});
  };
  $('#featureRows').onclick = e => {
    const button = e.target.closest('[data-edit-feature],[data-open-feature]');
    if (button) editFeature(button.dataset.editFeature || button.dataset.openFeature);
  };
  $('#featureDialog').addEventListener('close', () => {
    if (!checking && (canCheck()||state.tab==='applications'&&canManageAI())) loadFeatures(++registryGeneration);
  });
  $('#reloadFeatures').onclick = () => loadFeatures(++registryGeneration);

  async function loadFeatures(generation, detail = {}) {
    const target = state.tab;
    const canConfigure = canManageAI();
    runtimeControls.start();
    (target === 'features' ? $('#aiModels') : $('[data-pane=applications]')).prepend($('#featurePanel'));
    const modelView = target === 'features' && canConfigure;
    const kind = $('#featureKind');
    if (kind.dataset.view !== target) {
      kind.dataset.view = target;
      kind.value = modelView ? 'models' : '';
    }
    $('#featurePanel').classList.toggle('hide-models', !canConfigure);
    $('#featureBatch').hidden = !modelView;
    checking = false;
    $('#cutFeatureList').classList.remove('checking');
    $('#readyState').textContent = '';
    readiness.clear();
    skillRecords = [];
    plansLoaded = false;
    releaseView = null;
    $('#featureLibrary').hidden = !canConfigure || target === 'features';
    $('#featurePopularity').hidden = !canConfigure;
    $('#featureApps').hidden = target !== 'features';
    $('#canvasRegistry').hidden = !state.allowed.includes('applications');
    $('#featureGuide').textContent = state.role === 'finance' ? '按功能设置价格。' :
      state.allowed.includes('configRelease') ? '点击功能名称 → 保存配置 → 发布更新 → 仅发布本功能。' : '保存后由发布岗审核发布。';
    selectFeatureApp(false);

    modelOptions = new Map();
    modelStatus = '读取中…';
    unavailableModels.clear();
    routeProblems.clear();
    savedRoutes.clear();
    $('#usageList').textContent = usageMessage = '读取中…';
    featureUsage = new Map();
    skillTerms = new Map();
    cutFeatures = [];
    $('#featureCount').textContent = '读取中…';
    $('#featureRows').replaceChildren();
    try {
      const data = await api('/api/v1/webmaster/features?appId=cut');
      if (generation !== registryGeneration) return;
      cutFeatures = data.items;
      renderFeatures();
      if (canConfigure && state.tab === target) {
        if (detail.featureId && !$('#featureDialog').open) {
          editFeature(detail.featureId,detail);
        }
        await loadUsage(generation);
        if (generation === registryGeneration && canCheck()) {
          await inspectList(generation,cutFeatures.filter(f=>f.category==='ai'),null);
        }
      }
    } catch (err) {
      if (generation !== registryGeneration) return;
      $('#featureCount').textContent = '读取失败，请刷新功能';
      toast(err.message);
    }
  }

  const canvasDialog = $('#canvasPriceDialog');
  $('#closeCanvasPrice').onclick = () => canvasDialog.close();
  canvasDialog.onclose = () => $('#canvasPricing').replaceChildren();
  function renderCanvasPlan(items) {
    const contracts = items.find(a => a.appId === 'canvas')?.canvasContracts || [];
    $('#canvasPlan').hidden = !contracts.length;
    const rows = $('#canvasRows');
    rows.replaceChildren();
    for (const c of contracts) {
      const row = rows.insertRow();
      row.innerHTML = '<td>' + esc(c.name) + '<br><code>' + esc(c.featureId) + '</code></td>';
      for (const group of [c.inputs,c.outputs,c.requiredClientFlags]) {
        row.insertCell().textContent = group.join('、');
      }
      const cell = row.insertCell();
      cell.textContent = c.priceSource || '未接入';
      if (!c.priceSource || state.role !== 'super') continue;
      const button = document.createElement('button');
      button.className = 'btn btn-ghost btn-sm';
      button.textContent = '画布价格草稿';
      button.onclick = () => {
        $('#canvasPriceTitle').textContent = c.name + ' · 画布开发中，仅试算';
        const box = document.createElement('div');
        $('#canvasPricing').replaceChildren(box);
        canvasDialog.showModal();
        window.featurePricing(box, {appId:'canvas',featureId:c.featureId}, api, esc);
      };
      cell.append(document.createElement('br'),button);
    }
  }

  async function loadApplications() {
    renderCanvasPlan([]);
    const generation = ++registryGeneration;
    const featureLoad = loadFeatures(generation);
    const rows = $('#applicationRows');
    rows.textContent = '正在读取应用…';
    try {
      const { items, pointScale } = await api(registryPath);
      if (generation !== registryGeneration) return;
      rows.replaceChildren();
      renderCanvasPlan(items);
      for (const a of items) {
        const row = rows.insertRow();
        row.dataset.search = [a.name, a.appId, a.entry, a.frontend, a.owner].join(' ').toLowerCase();
        const locked = a.status === 'development';
        row.innerHTML = `<td>${esc(a.name)}<br><code>${esc(a.appId)}</code></td>
          <td>${esc(a.frontend)}<br><code>${esc(a.entry)}</code></td>
          <td><input class="input" aria-label="支持版本" maxlength="80" value="${esc(a.versions)}" ${locked ? 'disabled' : ''}></td>
          <td><input class="input" aria-label="负责人" maxlength="80" value="${esc(a.owner)}"></td>
          <td><select class="input" aria-label="目录状态" ${locked ? 'disabled' : ''}>
            ${locked ? '<option value="development">开发中</option>' : '<option value="published">已发布</option><option value="inactive">未发布</option>'}
          </select></td>
          <td>${a.usage.settlements} 次<br>${a.usage.micros / pointScale} 积分</td>
          <td><button class="btn btn-ghost btn-sm">保存</button></td>`;
        const [versions, owner] = row.querySelectorAll('input');
        const status = row.querySelector('select');
        status.value = a.status;
        const button = row.querySelector('button');
        button.onclick = async () => {
          button.disabled = true;
          try {
            const json = { appId: a.appId, revision: a.revision, versions: versions.value.trim(), owner: owner.value.trim(), status: status.value };
            const saved = await api(registryPath, { method: 'PUT', json });
            a.revision = saved.revision;
            row.dataset.search = [a.name, a.appId, a.entry, a.frontend, json.owner].join(' ').toLowerCase();
            toast('已保存 ' + a.name);
          } catch (err) { toast(err.message); }
          finally { button.disabled = false; }
        };
      }
      filterApplications();
    } catch (err) {
      if (generation === registryGeneration) rows.textContent = '读取失败，请刷新重试';
      toast(err.message);
    }
    await featureLoad;
  }
  function filterApplications() {
    const q = $('#findApp').value.trim().toLowerCase();
    $$('#applicationRows tr').forEach(row => { row.hidden = !row.dataset.search.includes(q); });
  }
  $('#findApp').oninput = filterApplications;
  $('#reloadApps').onclick = loadApplications;

  async function checkVersions() {
    const box = $('#versionStatus');
    box.textContent = '正在核对正式安装包和配置快照…';
    try {
      const v = await api('/api/v1/webmaster/version-status');
      const issues = v.Issues.map(i => `<p role="alert">${esc(i)}</p>`).join('');
      box.innerHTML = `<p>服务端构建 ${esc(v.Server)}　客户端正式版 ${esc(v.Client || '未发布')}　剪辑配置 #${v.Config} · ${v.Legacy ? '旧目录' : v.Plans + ' 个方案'}${v.Pilot ? ' · 灰度中' : ''}</p>
        <p>官网 ${esc(v.Website || '不可用')}　更新检查 ${esc(v.Update || '不可用')}　${esc(v.File)} · ${v.Bytes} 字节</p>
        <code>SHA-256　${esc(v.SHA256 || '未知')}</code>
        <p>变更记录　${esc(v.Notes || '未填写')}</p>
        ${issues || '<span class="pill ok">清单一致</span>'}
        <p class="muted">${v.Mode === 'cdn_redirect' ? 'CDN 仅核对清单，下载端校验文件。' : '本地托管文件按实际字节核对。'}服务端、安装包和配置独立编号。</p>`;
    } catch (err) { box.textContent = '无法核对版本 · ' + err.message; }
  }

  async function loadWebsiteAndSecurity() {
    $('#checkVersions').onclick = checkVersions;
    void checkVersions();
    try {
      const [ov, relRes, abRes] = await Promise.all([
        state.role === 'release' ? null : api('/api/v1/portal/admin/overview').catch(() => null),
        api('/api/v1/site-admin/releases').catch(() => ({ items: [] })),
        state.role === 'release' ? null : api('/api/v1/site-admin/antibot/config').catch(() => ({ config: null }))
      ]);
      if (ov && ov.siteConfig) {
        const sc = ov.siteConfig;
        $('#siteCfgName').value = sc.siteName || '';
        $('#siteCfgRegion').value = sc.regionTag || '';
        $('#siteCfgSubtitle').value = sc.subtitle || '';
        $('#siteCfgWinUrl').value = sc.downloadWinUrl || '';
        $('#siteCfgMacUrl').value = sc.downloadMacUrl || '';
        $('#siteCfgAllowReg').checked = Boolean(sc.allowFreeRegister);
      }
      const releases = relRes.items || relRes.releases || [];
      state.releases = releases;
      $('#releaseTableBody').innerHTML = releases.length
        ? releases.map(r => `
            <tr>
              <td><b>v${esc(r.version)}</b> <span class="pill">${esc(r.channel)}</span></td>
              <td>${esc(r.fileName)} <span class="muted">(${esc(fmtBytes(r.sizeBytes))})</span></td>
              <td>${r.sha256 ? `<code style="font-size:11px" title="${esc(r.sha256)}">${esc(r.sha256.slice(0, 16))}…</code>` : '<span class="muted">-</span>'}</td>
              <td>${esc(r.downloadCount || 0)}</td>
              <td>${r.isActive ? '<span class="pill ok">线上生效</span>' : '<span class="pill">历史归档</span>'}</td>
            </tr>
          `).join('')
        : `<tr><td colspan="5" class="muted">还没有上传安装包</td></tr>`;

      const ab = abRes.config;
      if (ab) {
        $('#abProvider').value = ab.provider || 'builtin_challenge';
        $('#abThreshold').value = ab.autoFlagBotThreshold || 5;
        $('#abSiteKey').value = ab.siteKey || '';
        $('#abEnabled').checked = Boolean(ab.enabled);
        $('#abReg').checked = Boolean(ab.requireOnRegister);
        $('#abLogin').checked = Boolean(ab.requireOnLogin);
        $('#abDownload').checked = Boolean(ab.requireOnDownload);
        $('#abBlockBots').checked = Boolean(ab.blockFlaggedBots);
        $('#abWhitelist').value = (ab.ipWhitelist || []).join('\n');
        $('#abBlacklist').value = (ab.ipBlacklist || []).join('\n');
      }
    } catch (e) {
      toast(e.message);
    }
  }

  async function saveSiteConfig() {
    try {
      await api('/api/v1/portal/admin/site-config', {
        method: 'PUT',
        json: {
          siteName: $('#siteCfgName').value.trim(),
          regionTag: $('#siteCfgRegion').value.trim(),
          subtitle: $('#siteCfgSubtitle').value.trim(),
          downloadWinUrl: $('#siteCfgWinUrl').value.trim(),
          downloadMacUrl: $('#siteCfgMacUrl').value.trim(),
          allowFreeRegister: $('#siteCfgAllowReg').checked,
        }
      });
      toast('已保存');
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    }
  }

  async function uploadReleasePackage() {
    const fileInput = $('#relFile');
    const f = fileInput.files && fileInput.files[0];
    if (!f) {
      toast('请选择安装包');
      return;
    }
    if (!$('#relVersion').value.trim()) {
      toast('请填写版本号');
      return;
    }
    const fd = new FormData();
    fd.append('file', f, f.name);
    fd.append('version', $('#relVersion').value.trim());
    fd.append('channel', $('#relChannel').value);
    fd.append('releaseNotes', $('#relNotes').value.trim());
    fd.append('mandatory', String($('#relMandatory').checked));
    fd.append('requireLoginToDownload', String($('#relRequireLogin').checked));

    const current = state.releases?.find(v => v.isActive && v.channel === fd.get('channel'));
    const version = fd.get('version');
    const valid = !/[\\/:*?"<>|\x00-\x1f]/.test(version) && !version.includes('..') &&
      version !== '.' && new TextEncoder().encode(version).length <= 64 &&
      f.size > 0 && /[.](exe|zip|msi|dmg)$/i.test(f.name);
    const preview = [
      ['发布通道', $('#relChannel').selectedOptions[0].text],
      ['当前版本', current?.version || '未记录'], ['新版本', version],
      ['安装包', f.name + ' · ' + fmtBytes(f.size)],
      ['强制更新', $('#relMandatory').checked ? '是' : '否'],
      ['登录后下载', $('#relRequireLogin').checked ? '是' : '否'],
      ['更新说明', fd.get('releaseNotes') || '未填写']
    ];
    $('#cfgModalBody').innerHTML = '<dl class="release-review">' +
      preview.map(([k,v]) => `<dt>${k}</dt><dd>${esc(v)}</dd>`).join('') + '</dl>';
    showDrawer('发布预览', valid ? '确认后上传并立即生效，服务端将校验安装包。' :
      '请检查版本号及文件格式，安装包不能为空。', '确认发布', valid ? () => publishPackage(fd) : null);
  }

  async function publishPackage(fd) {
    const fileInput = $('#relFile');
    const btn = $('#cfgModalSave');
    btn.disabled = true;
    try {
      await api('/api/v1/site-admin/releases/upload', { method: 'POST', body: fd });
      fileInput.value = '';
      btn.disabled = false;
      closeCfgModal();
      toast('上传成功，新版本已生效');
      await Promise.all([loadWebsiteAndSecurity(), loadDashboard()]);
    } catch (e) {
      $('#cfgModalHint').textContent = e.message;
    } finally {
      btn.disabled = false;
    }
  }

  async function saveAntiBotConfig() {
    const splitIps = raw => raw.split(/[\n,]+/).map(s => s.trim()).filter(Boolean);
    try {
      await api('/api/v1/site-admin/antibot/config', {
        method: 'PUT',
        json: {
          enabled: $('#abEnabled').checked,
          provider: $('#abProvider').value,
          siteKey: $('#abSiteKey').value.trim(),
          autoFlagBotThreshold: Math.max(2, Number($('#abThreshold').value || 5)),
          requireOnRegister: $('#abReg').checked,
          requireOnLogin: $('#abLogin').checked,
          requireOnDownload: $('#abDownload').checked,
          blockFlaggedBots: $('#abBlockBots').checked,
          ipWhitelist: splitIps($('#abWhitelist').value),
          ipBlacklist: splitIps($('#abBlacklist').value)
        }
      });
      toast('已保存');
    } catch (e) {
      toast(e.message);
    }
  }

  /* ═════════ 6. 实时与用户沟通台 (support + WebSocket) ═════════ */
  function connectSupportWebSocket() {
    if (state.ws) {
      try { state.ws.close(); } catch (_) {}
      state.ws = null;
    }
    if (state.wsReconnectTimer) {
      clearTimeout(state.wsReconnectTimer);
      state.wsReconnectTimer = null;
    }
    const base = state.apiBase || location.origin;
    const wsOrigin = base.replace(/^http:/i, 'ws:').replace(/^https:/i, 'wss:');
    const tokParam = state.token ? `&token=${encodeURIComponent(state.token)}` : '';
    const wsUrl = `${wsOrigin}/ws/support?role=admin${tokParam}`;

    try {
      const sock = new WebSocket(wsUrl);
      state.ws = sock;

      sock.onopen = () => {
        $('#wsDot').classList.add('online');
        $('#wsStatusLabel').textContent = '实时通道在线';
      };

      sock.onmessage = ev => {
        let data = null;
        try { data = JSON.parse(ev.data); } catch (_) { return; }
        if (!data || !data.type) return;

        if (data.type === 'support.message') {
          if (data.session) upsertSessionInList(data.session);
          if (data.session && data.session.id === state.activeSessionId && data.message) {
            const exists = state.activeMessages.some(m => m.id === data.message.id);
            if (!exists) {
              state.activeMessages.push(data.message);
              renderSupportMessages();
            }
            if (data.message.senderRole === 'user') {
              api('/api/v1/webmaster/support/messages?sessionId=' + encodeURIComponent(state.activeSessionId)).catch(() => {});
            }
          } else if (data.message && data.message.senderRole === 'user') {
            toast(`新消息 · ${data.message.senderName}：${data.message.content || '[图片]'}`);
          }
          loadDashboard().catch(() => {});
        } else if (data.type === 'support.session_updated' && data.session) {
          upsertSessionInList(data.session);
        } else if (data.type === 'support.presence' && data.sessionId) {
          const found = state.sessions.find(s => s.id === data.sessionId);
          if (found) {
            found.userOnline = Boolean(data.userOnline);
            renderSupportSessions();
            if (state.activeSession && state.activeSession.id === data.sessionId) {
              state.activeSession.userOnline = Boolean(data.userOnline);
              renderSupportProfile();
            }
          }
        } else if (data.type === 'bug.created') {
          toast(`新 Bug 反馈：${data.report?.title || ''}`);
          loadDashboard().catch(() => {});
          if (state.tab === 'bugs') loadAdminBugs();
        } else if (data.type === 'contact.ticket_created') {
          toast(`新留言：${data.ticket?.subject || ''}`);
          loadDashboard().catch(() => {});
          if (state.tab === 'contact') loadContactAndTickets();
        }
      };

      sock.onclose = () => {
        $('#wsDot').classList.remove('online');
        $('#wsStatusLabel').textContent = '重连中…';
        state.wsReconnectTimer = setTimeout(connectSupportWebSocket, 3500);
      };
    } catch (_) {}
  }

  function upsertSessionInList(sess) {
    const idx = state.sessions.findIndex(x => x.id === sess.id);
    if (idx >= 0) state.sessions[idx] = sess;
    else state.sessions.unshift(sess);
    state.sessions.sort((a, b) => {
      if ((a.unreadForAdmin > 0) !== (b.unreadForAdmin > 0)) return a.unreadForAdmin > 0 ? -1 : 1;
      return new Date(b.lastMessageAt) - new Date(a.lastMessageAt);
    });
    renderSupportSessions();
    if (state.activeSessionId === sess.id) {
      state.activeSession = sess;
      renderSupportProfile();
    }
  }

  async function loadSupportSessions() {
    try {
      const q = $('#supSearchInput').value.trim();
      const res = await api(`/api/v1/webmaster/support/sessions?status=${encodeURIComponent(state.supportFilter)}&q=${encodeURIComponent(q)}`);
      state.sessions = res.sessions || [];
      if (res.cannedReplies) state.cannedReplies = res.cannedReplies;
      renderSupportSessions();
      renderCannedReplies();
      if (!state.activeSessionId && state.sessions.length > 0) {
        await selectSupportSession(state.sessions[0].id);
      }
    } catch (e) {
      toast(e.message);
    }
  }

  function renderSupportSessions() {
    const box = $('#supSessionList');
    if (!state.sessions.length) {
      box.innerHTML = `<div class="empty-box">暂无会话</div>`;
      return;
    }
    box.innerHTML = state.sessions.map(s => `
      <button type="button" class="sup-sess-item ${s.id === state.activeSessionId ? 'active' : ''}" data-sess-id="${esc(s.id)}">
        <div class="sup-sess-top">
          <span class="sup-sess-name">
            <span class="status-dot ${s.userOnline ? 'online' : ''}" title="${s.userOnline ? '用户当前在线' : '离线'}"></span>
            ${esc(s.displayName)}
          </span>
          ${s.unreadForAdmin > 0 ? `<span class="nav-pill urgent">${esc(s.unreadForAdmin)}</span>` : `<span class="pill">${s.status === 'resolved' ? '已结' : '沟通'}</span>`}
        </div>
        <div class="sup-sess-preview">${esc(s.lastMessagePreview || '')}</div>
        <div class="muted" style="font-size:11px;margin-top:4px">${esc(surfaceLabel(s.clientSurface))} · ${esc(fmtTime(s.lastMessageAt))}</div>
      </button>
    `).join('');
  }

  function renderCannedReplies() {
    const strip = $('#supCannedStrip');
    if (!state.cannedReplies || !state.cannedReplies.length) {
      strip.innerHTML = '';
      return;
    }
    strip.innerHTML = state.cannedReplies.map((txt, idx) =>
      `<button type="button" class="chip-btn" data-canned-idx="${idx}" title="${esc(txt)}">⚡ ${esc(txt.length > 20 ? txt.slice(0, 20) + '…' : txt)}</button>`
    ).join('');
  }

  async function selectSupportSession(sessionId) {
    state.activeSessionId = sessionId;
    renderSupportSessions();
    try {
      const res = await api(`/api/v1/webmaster/support/messages?sessionId=${encodeURIComponent(sessionId)}`);
      state.activeSession = res.session;
      state.activeMessages = res.messages || [];
      upsertSessionInList(res.session);
      renderSupportMessages();
      renderSupportProfile();
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    }
  }

  function renderSupportMessages() {
    const sess = state.activeSession;
    const stream = $('#supMessageStream');
    if (!sess) {
      $('#supChatActions').classList.add('hidden');
      return;
    }
    $('#supActiveTitle').textContent = `${sess.displayName} ${sess.userOnline ? '在线' : ''}`;
    $('#supActiveSub').textContent = `${surfaceLabel(sess.clientSurface)} · 会员：${sess.membershipTier || '免费版'} · 会话ID：${sess.id}`;
    $('#supChatActions').classList.remove('hidden');
    $('#supResolveBtn').textContent = sess.status === 'resolved' ? '重新开启会话' : '标记已完结';

    if (!state.activeMessages.length) {
      stream.innerHTML = `<div class="empty-box">暂无消息</div>`;
      return;
    }
    stream.innerHTML = state.activeMessages.map(m => {
      const role = m.senderRole === 'admin' ? 'admin' : 'user';
      const imgHtml = m.imageUrl
        ? `<img src="${esc(mediaUrl(m.imageUrl))}" alt="聊天图片" data-lightbox="${esc(mediaUrl(m.imageUrl))}" />`
        : '';
      return `
        <div class="chat-msg ${role}">
          <div class="chat-meta">${esc(m.senderName)} · ${esc(fmtTime(m.createdAt))}</div>
          <div class="chat-bubble">${m.content ? esc(m.content) : ''}${imgHtml}</div>
        </div>
      `;
    }).join('');
    stream.scrollTop = stream.scrollHeight;
  }

  function renderSupportProfile() {
    const s = state.activeSession;
    const box = $('#supProfileBody');
    if (!s) {
      box.innerHTML = '—';
      return;
    }
    box.innerHTML = `
      <div class="kv-list">
        <div class="kv-row"><span>昵称</span><b>${esc(s.displayName)}</b></div>
        <div class="kv-row"><span>状态</span><b>${s.userOnline ? '在线' : '离线'}</b></div>
        <div class="kv-row"><span>账号</span><b>${esc(s.username || s.userId || '访客')}</b></div>
        <div class="kv-row"><span>档位</span><b>${esc(s.membershipTier || '-')}</b></div>
        <div class="kv-row"><span>来源</span><b>${esc(surfaceLabel(s.clientSurface))}</b></div>
        <div class="kv-row"><span>联系方式</span><b>${esc(s.contactHint || '-')}</b></div>
        <div class="kv-row"><span>IP</span><b>${esc(s.lastIp || '-')}</b></div>
        <div class="kv-row"><span>开始于</span><b>${esc(fmtTime(s.createdAt))}</b></div>
      </div>
      ${s.userId && state.role === 'super' ? `<button type="button" class="btn btn-soft btn-sm btn-block" style="margin-top:14px" data-quick-grant="${esc(s.username || s.userId)}">手动发放</button>` : ''}
    `;
  }

  async function sendAdminSupportReply(imageUrl = '') {
    if (!state.activeSessionId) {
      toast('请先选择会话');
      return;
    }
    const input = $('#supInput');
    const content = input.value.trim();
    if (!content && !imageUrl) return;

    const btn = $('#supSendBtn');
    btn.disabled = true;
    try {
      const res = await api('/api/v1/webmaster/support/reply', {
        json: {
          sessionId: state.activeSessionId,
          content,
          imageUrl
        }
      });
      input.value = '';
      if (res.message && !state.activeMessages.some(m => m.id === res.message.id)) {
        state.activeMessages.push(res.message);
      }
      if (res.session) upsertSessionInList(res.session);
      renderSupportMessages();
    } catch (e) {
      toast(e.message);
    } finally {
      btn.disabled = false;
    }
  }

  async function uploadAndSendSupportImage(file) {
    if (!file || !state.activeSessionId) return;
    const fd = new FormData();
    fd.append('file', file, file.name || 'reply.png');
    try {
      const up = await api('/api/v1/webmaster/support/upload', { method: 'POST', body: fd });
      if (up.media && up.media.url) {
        await sendAdminSupportReply(up.media.url);
      }
    } catch (e) {
      toast(e.message);
    }
  }

  /* ═════════ 7. Bug 反馈与修复回执管理 (bugs) ═════════ */
  async function loadAdminBugs() {
    try {
      const res = await api('/api/v1/webmaster/bugs');
      state.bugs = res.reports || [];
      state.bugCounts = res.counts || { total: 0, open: 0, inProgress: 0, fixed: 0 };
      renderAdminBugs();
    } catch (e) {
      toast(e.message);
    }
  }

  function renderAdminBugs() {
    const c = state.bugCounts;
    $('#bugKpiRow').innerHTML = [
      { l: '待处理 Bug', v: c.open, cls: c.open > 0 ? 'accent' : '' },
      { l: '处理跟进中', v: c.inProgress, cls: '' },
      { l: '已修复归档', v: c.fixed, cls: '' },
      { l: '累计反馈总数', v: c.total, cls: '' }
    ].map(x => `<div class="kpi-card"><div class="kpi-head"><span>${esc(x.l)}</span></div><div class="kpi-val ${x.cls}">${esc(x.v)}</div></div>`).join('');

    const kw = $('#bugSearchInput').value.trim().toLowerCase();
    const list = state.bugs.filter(b => {
      if (state.bugStatusFilter && b.status !== state.bugStatusFilter) return false;
      if (!kw) return true;
      return `${b.title} ${b.module} ${b.steps} ${b.authorName} ${b.diagSummary || ''}`.toLowerCase().includes(kw);
    });

    const box = $('#adminBugList');
    if (!list.length) {
      box.innerHTML = `<div class="empty-box">没有反馈</div>`;
      return;
    }

    const sevLabel = s => ({ critical: '严重', high: '重要', low: '建议', normal: '一般' }[s] || '一般');
    box.innerHTML = list.map(b => {
      const stPill = b.status === 'fixed' ? 'ok' : b.status === 'in_progress' ? 'warn' : 'err';
      const shots = (b.screenshots || []).map(sh => {
        const u = mediaUrl(typeof sh === 'string' ? sh : sh.url);
        return `<img src="${esc(u)}" alt="Bug截图" data-lightbox="${esc(u)}" />`;
      }).join('');
      return `
        <div class="item-card">
          <div class="item-head">
            <div class="row-inline">
              <span class="pill ${stPill}">${esc(b.statusLabel || b.status)}</span>
              <span class="pill">${esc(sevLabel(b.severity))}</span>
              <span class="pill info">${esc(b.module || '综合')}</span>
              <strong>${esc(b.title)}</strong>
            </div>
            <span class="muted">${esc(b.authorName || b.authorUsername || '用户')} ${b.contactWay ? `(${esc(b.contactWay)})` : ''} · ${esc(surfaceLabel(b.clientSurface))} · ${esc(fmtTime(b.createdAt))}</span>
          </div>
          <div class="item-body">${esc(b.steps || '')}</div>
          ${b.diagSummary ? `<div class="diag-bar">${esc(b.diagSummary)}</div>` : ''}
          ${shots ? `<div class="shot-row">${shots}</div>` : ''}
          <div class="reply-bar">
            <select class="input input-sm" id="bugSt_${esc(b.id)}">
              <option value="in_progress" ${b.status === 'in_progress' ? 'selected' : ''}>处理中</option>
              <option value="fixed" ${b.status !== 'in_progress' ? 'selected' : ''}>已修复</option>
              <option value="closed" ${b.status === 'closed' ? 'selected' : ''}>已归档</option>
            </select>
            <input class="input input-sm" id="bugRp_${esc(b.id)}" value="${esc(b.adminReply || '')}" placeholder="回复用户（会通知到用户）" />
            <button type="button" class="btn btn-primary btn-sm" data-bug-reply="${esc(b.id)}">回复</button>
          </div>
        </div>
      `;
    }).join('');
  }

  /* ═════════ 8. 联系我们配置与留言工单 (contact) ═════════ */
  async function loadContactAndTickets() {
    try {
      const [cfgRes, tktRes] = await Promise.all([
        state.role === 'support' ? {} : api('/api/v1/webmaster/contact/config'),
        state.role === 'content' ? {} : api(`/api/v1/webmaster/contact/tickets?status=${encodeURIComponent(state.ticketFilter)}`)
      ]);
      const c = cfgRes.config || {};
      state.contactProfile = c;
      $('#ctBrandTitle').value = c.brandTitle || '';
      $('#ctWorkingHours').value = c.workingHours || '';
      $('#ctWelcomeText').value = c.welcomeText || '';
      $('#ctWeChat').value = c.supportWeChat || '';
      $('#ctWeChatNote').value = c.supportWeChatNote || '';
      $('#ctQrUrl').value = c.wechatQrUrl || '';
      $('#ctQqGroup').value = c.officialQqGroup || '';
      $('#ctSupportEmail').value = c.supportEmail || '';
      $('#ctBizEmail').value = c.businessEmail || '';
      $('#ctHotline').value = c.hotline || '';
      $('#ctCompany').value = c.companyName || '';
      $('#ctAutoWelcome').value = c.autoWelcomeMessage || '';
      $('#ctQuickQuestions').value = (c.quickQuestions || []).join('\n');
      $('#ctCannedReplies').value = (c.cannedReplies || []).join('\n');

      state.tickets = tktRes.tickets || [];
      renderContactTickets();
    } catch (e) {
      toast(e.message);
    }
  }

  async function saveContactConfig() {
    const lines = id => $('#' + id).value.split('\n').map(s => s.trim()).filter(Boolean);
    try {
      const res = await api('/api/v1/webmaster/contact/config', {
        method: 'PUT',
        json: {
          brandTitle: $('#ctBrandTitle').value.trim(),
          workingHours: $('#ctWorkingHours').value.trim(),
          welcomeText: $('#ctWelcomeText').value.trim(),
          supportWeChat: $('#ctWeChat').value.trim(),
          supportWeChatNote: $('#ctWeChatNote').value.trim(),
          wechatQrUrl: $('#ctQrUrl').value.trim(),
          officialQqGroup: $('#ctQqGroup').value.trim(),
          supportEmail: $('#ctSupportEmail').value.trim(),
          businessEmail: $('#ctBizEmail').value.trim(),
          hotline: $('#ctHotline').value.trim(),
          companyName: $('#ctCompany').value.trim(),
          autoWelcomeMessage: $('#ctAutoWelcome').value.trim(),
          quickQuestions: lines('ctQuickQuestions'),
          cannedReplies: lines('ctCannedReplies')
        }
      });
      state.contactProfile = res.config;
      state.cannedReplies = res.config?.cannedReplies || [];
      toast('已保存');
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    }
  }

  function renderContactTickets() {
    const box = $('#contactTicketList');
    if (!state.tickets.length) {
      box.innerHTML = `<div class="empty-box">暂无留言</div>`;
      return;
    }
    const catMap = { support: '产品咨询', business: '商务合作', billing: '充值账单', custom: '定制开发', other: '其他留言' };
    box.innerHTML = state.tickets.map(t => `
      <div class="item-card">
        <div class="item-head">
          <div class="row-inline">
            <span class="pill ${t.status === 'resolved' ? 'ok' : 'warn'}">${t.status === 'resolved' ? '已办结' : '待跟进'}</span>
            <span class="pill info">${esc(catMap[t.category] || t.category)}</span>
            <strong>${esc(t.subject)}</strong>
          </div>
          <span class="muted">${esc(t.authorName)} · 联系方式：<b>${esc(t.contactWay)}</b> · ${esc(fmtTime(t.createdAt))}</span>
        </div>
        <div class="item-body">${esc(t.content)}</div>
        <div class="reply-bar">
          <select class="input input-sm" id="tktSt_${esc(t.id)}">
            <option value="in_progress" ${t.status === 'in_progress' ? 'selected' : ''}>跟进中</option>
            <option value="resolved" ${t.status !== 'in_progress' ? 'selected' : ''}>已办结</option>
          </select>
          <input class="input input-sm" id="tktRp_${esc(t.id)}" value="${esc(t.adminReply || '')}" placeholder="回复" />
          <button type="button" class="btn btn-primary btn-sm" data-tkt-reply="${esc(t.id)}">保存</button>
        </div>
      </div>
    `).join('');
  }

  /* ═════════ 9. 会员档位 (plans) ═════════ */
  const TIERS = [
    { id: 'trial', name: '首月免费' },
    { id: 'pro_monthly', name: '月度会员' },
    { id: 'pro_yearly', name: '年度会员' },
    { id: 'studio_flagship', name: '团队旗舰' },
    { id: 'expired', name: '已到期' }
  ];

  // Short labels from workspace-ui/src/registry/tools.ts. Keep the full server catalog name searchable.
  const toolLabels = {
  "home": "工作台",
  "tiktok-drama-downloader": "TikTok 视频下载",
  "overseas-drama-ranking": "剧查查热榜",
  "drama-metrics": "剧集数据日报",
  "drama-registry": "剧集台账",
  "daily-work": "今日任务",
  "personal-memo": "个人备忘录",
  "nas-files": "共享网盘",
  "cost-ledger": "费用核算",
  "yingce-collab-canvas": "花花画布",
  "ai-manga-assistant": "AI 漫剧助手",
  "combat-prompt": "打戏提示词",
  "huahua-edit": "花花剪辑",
  "cover-generator": "封面生成",
  "copywriting": "文案处理",
  "drama-roughcut": "剧集粗剪",
  "tts-studio": "TTS 配音 1/2",
  "audio-library": "音乐音效库",
  "subtitle-removal": "去字幕",
  "video-border-detector": "黑边检测",
  "codex-edit": "花花剪辑",
  "production-workflow": "制作工作流",
  "series-workflow": "智能分集",
  "smart-mix": "智能混剪",
  "review-workspace": "审片交付",
  "first-frame": "首帧替换",
  "video-sequence-rename": "视频重命名",
  "jianying-version-tool": "版本修改",
  "jianying-batch": "剪映批处理",
  "jianying-draft-library": "剪映草稿库",
  "jianying-draft-split": "剪映草稿分集",
  "skill-hub": "资产与 Skill 库",
  "bgm-recommender": "BGM 推荐",
  "entertainment-suite": "影音与单机游戏",
  "desktop-pet": "花花桌宠",
  "831-episode-download": "831 工具箱",
  "831-batch-analysis": "批量分析",
  "script-viewer": "章节查看",
  "831-add-script": "分场上传",
  "831-asset-upload": "批量上传资产图",
  "831-script-download": "章节归档导出",
  "team-chat": "好友聊天",
  "membership-center": "首月免费权益",
  "recharge-center": "授权与激活",
  "bug-feedback": "Bug 反馈",
  "usage-guide": "使用教程",
  "admin-settings": "管理后台"
};
  const toolPane = $('[data-pane="entitlements"]');
  function expandTools(expanded) {
    toolPane.classList.toggle('expanded',expanded);
    $('#toolExpand').textContent=expanded?'退出全屏':'全屏显示';
    $('#toolExpand').setAttribute('aria-pressed',String(expanded));
  }
  $('#toolExpand').onclick=()=>expandTools(!toolPane.classList.contains('expanded'));
  document.addEventListener('keydown',e=>{if(e.key==='Escape')expandTools(false);});
  window.addEventListener('hashchange',()=>expandTools(false));

  async function loadTools(){
    try{
      const entRes=await api('/api/v1/admin/entitlement/rules');
      state.entRules=entRes.rules||[];
      state.entDraft={};
      renderEntitlementRules();
    }catch(e){toast(e.message);}
  }
  const reviewPath = '/api/v1/webmaster/recharge/reviews';
  const receiptNames = { wechat_native: '微信支付', alipay: '支付宝', bank_transfer: '银行转账' };
  let reviewData;
  const reviewUser = id => {
    const u = (state.userBoard || []).find(x => x.id === id);
    return u ? (u.displayName || u.username) + ' · ' + u.username + ' · ' + id : id;
  };

  let financePage = 1, financeVersion = 0;
  const financeKinds = { credited:'已到账', pending_review:'待核实', pending:'待付款', rejected:'已驳回', cancelled:'已取消',
    promotion:'活动赠分', membership_gift:'会员赠分', support_compensation:'客服补偿', cash_refund:'现金退款',
    order_reversal:'订单冲正', admin_grant:'管理员赠分', reserve:'冻结', settle:'结算', refund:'退分', grant_sub:'会员积分' };
  async function loadFinance(page = 1) {
    const version = ++financeVersion;
    const q = new URLSearchParams(new FormData($('#financeForm')));
    q.set('page', page);
    const yuan = n => '¥' + (n / 100).toFixed(2);
    try {
      const data = await api('/api/v1/webmaster/recharge/finance?' + q);
      if (version !== financeVersion) return;
      financePage = page;
      $('#financeSummary').textContent = `实收 ${yuan(data.ReceivedFen)} · 退款 ${yuan(data.RefundedFen)} · 净实收 ${yuan(data.NetReceivedFen)} · 待核实 ${data.Pending} 笔 ${yuan(data.PendingFen)} · 赠分 ${data.GiftMicros/1e6} · 异常 ${data.Issues} 笔`;
      $('#financeRows').innerHTML = !data.Total ? '<p>暂无匹配记录</p>' :
        `<table class="tbl-compact"><thead><tr><th>时间 / 账户</th><th>记录 / 渠道</th><th>订单号 / 外部流水 / 账本编号</th><th>订单额 / 实收 / 退款</th><th>积分变动 / 其中赠分 / 变动后可用</th></tr></thead><tbody>` +
        data.Rows.map(x => {
          const l = x.Ledger;
          const when = new Date(x.At).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai',hour12:false});
          return `<tr><td>${esc(when)}<br>${esc(reviewUser(x.UserID))}</td>
            <td>${esc(x.Issue || financeKinds[x.Status] || x.Status)} · ${esc(x.Product)}<br>${esc(receiptNames[x.Channel] || x.Channel)}</td>
            <td>${esc(x.Merchant || x.OrderID)}<br>${esc(x.Trade)}<br>${esc(l?.id || '')}</td>
            <td>${yuan(x.AmountFen)} / ${yuan(l?.receivedFen || 0)} / ${yuan(l?.refundFen || 0)}</td>
            <td>${l ? [(l.teamDeltaMicros ?? l.deltaMicros)/1e6,(l.giftMicros || 0)/1e6,l.teamId ? '团队' : (l.subAfterMicros+l.topupAfterMicros)/1e6].join(' / ') : '—'}</td></tr>`;
        }).join('') + '</tbody></table>';
      $('#financePage').textContent = `第 ${page} 页 · 共 ${data.Total} 条`;
      $('#financePrev').disabled = page <= 1;
      $('#financeNext').disabled = page * data.PageSize >= data.Total;
    } catch (e) {
      if (version === financeVersion) {
        $('#financeSummary').textContent = '对账读取失败，请重新查询';
        $('#financeRows').textContent = '';
        toast(e.message);
      }
    }
  }
  $('#financeForm').onsubmit = e => { e.preventDefault(); loadFinance(); };
  $('#financeReset').onclick = () => { $('#financeForm').reset(); loadFinance(); };
  $('#financePrev').onclick = () => loadFinance(Math.max(1, financePage - 1));
  $('#financeNext').onclick = () => loadFinance(financePage + 1);
  window.addEventListener('online', () => {
    if (state.tab === 'plans' && state.allowed.includes('plans')) loadReviews().catch(e => toast(e.message));
  });

  async function loadReviews() {
    const [data] = await Promise.all([api(reviewPath), loadFinance()]);
    reviewData = data;
    setBadge('badge-reviews', data.pending);
    $('#reviewTitle').textContent = '待核实充值 · ' + data.pending;
    const table = (items, done) => !items.length ? '<p class="muted">暂无记录</p>' :
      `<div class="table-wrap"><table class="tbl-compact"><thead><tr><th>账户及订单号</th><th>套餐</th><th>应收</th><th>申报时间</th><th>${done ? '处理结果' : '操作'}</th></tr></thead>
      <tbody>${items.map(({order:o, review:r}) => `<tr>
        <td>${esc(reviewUser(o.userId))}<br><small>${esc(o.merchantOrderNo)}</small></td>
        <td>${esc(o.productName)} · ${o.grantMicros / 1000000} 积分</td><td>¥${(o.amountFen/100).toFixed(2)}</td>
        <td>${o.reportedAt ? esc(fmtShort(o.reportedAt)) : '主动代充'}</td>
        <td>${r ? `${r.action === 'reject' ? '驳回 · ' + esc(r.reason) :
          esc(receiptNames[r.channel]) + ' 实收 ¥' + (r.receivedFen/100).toFixed(2) + ' · ' + esc(r.tradeNo) + ' · ' + esc(fmtShort(r.receivedAt))}
          <br>经办人 ${esc(reviewUser(r.actorId))}${r.action !== 'reject' && r.reason ? ' · 备注 ' + esc(r.reason) : ''} · ${esc(fmtShort(r.reviewedAt))}` :
          `<button type="button" class="btn btn-primary btn-sm" data-review="${esc(o.id)}">核实订单</button>`}</td></tr>`).join('')}</tbody></table></div>`;
    $('#reviewQueue').innerHTML = table(data.items.filter(x => !x.review), false);
    $('#recentReviews').innerHTML = table(data.items.filter(x => x.review).slice(0, 20), true);
  }

  function openReview(o) {
    if (!reviewData) return;
    const products = (state.billingProducts || []).filter(p => p.enabled);
    const body = $('#cfgModalBody');
    const option = (value, label) => `<option value="${esc(value)}">${esc(label)}</option>`;
    body.innerHTML = (o ? `<p>${esc(reviewUser(o.userId))}</p><p>${esc(o.merchantOrderNo)} · ${esc(o.productName)}</p>
      <p>应收 <b>¥${(o.amountFen / 100).toFixed(2)}</b> · 基础 ${(o.grantMicros - (o.giftMicros || 0))/1000000} 积分 · 赠送 ${(o.giftMicros || 0)/1000000} 积分</p>
      <label class="field">处理方式<select id="reviewAction" class="input"><option value="confirm">确认收款</option><option value="reject">驳回申报</option></select></label>
      <label class="field hidden" id="rejectField" hidden>驳回原因（用户可见）<input class="input" id="rejectReason" maxlength="200"></label>` :
      `<label class="field">代充账户<select class="input" id="directAccount"><option value="">请选择账户</option>
        ${state.userBoard.map(u => option(u.id, reviewUser(u.id))).join('')}</select></label>
       <label class="field">充值套餐<select class="input" id="directProduct"><option value="">请选择套餐</option>
        ${products.map(p => option(p.id, p.name + ' · ¥' + (p.amountFen / 100).toFixed(2) + ' · ' + p.points + ' + ' + p.bonusPoints + ' 积分')).join('')}</select></label>`) +
      `<div id="receiptFields">
        <label class="field">实际收款方式<select class="input" id="receiptChannel"><option value="">请选择</option>${Object.entries(receiptNames).map(([k,v]) => option(k,v)).join('')}</select></label>
        <label class="field">内部备注（选填，仅财务可见）<input id="receiptNote" class="input" maxlength="200" autocomplete="off"></label>
        <label class="field">外部流水号<input id="receiptTrade" class="input" maxlength="128" autocomplete="off"></label>
        <label class="field">实收金额（元）<input id="receiptAmount" class="input" inputmode="decimal" placeholder="按收款记录填写"></label>
        <label class="field">实际到账时间（本地时间）<input class="input" type="datetime-local" id="receiptTime" step="1"></label>
        <label class="check-pill"><input type="checkbox" id="receiptChecked">已核对收款账户明细，确认到账</label>
      </div>`;
    if (o) {
      const toggle = () => {
        const reject = $('#reviewAction').value === 'reject';
        $('#rejectField').classList.toggle('hidden', !reject);
        $('#rejectField').hidden = !reject;
        $('#receiptFields').hidden = reject;
        $('#cfgModalSave').textContent = reject ? '确认驳回' : '确认入账';
      };
      $('#reviewAction').onchange = toggle;
    }
    showDrawer(o ? '核实充值订单' : '主动代充', '经办人 ' + reviewData.actorName + ' · 请以实际收款记录为准，截图不能作为到账依据。', '确认入账', async () => {
      const save = $('#cfgModalSave');
      const action = o ? $('#reviewAction').value : 'direct';
      const json = o ? { action, orderId:o.id } : { action, userId:$('#directAccount').value, productId:$('#directProduct').value };
      if (action === 'reject') {
        json.reason = $('#rejectReason').value.trim();
        if (!json.reason) return toast('请填写驳回原因');
      } else {
        const amount = $('#receiptAmount').value.trim();
        const date = new Date($('#receiptTime').value);
        const expected = o ? o.amountFen : products.find(p => p.id === json.productId)?.amountFen;
        if (!o && (!json.userId || !expected)) return toast('请选择账户和套餐');
        if (!/^\d{1,8}(?:\.\d{1,2})?$/.test(amount)) return toast('请填写实收金额，最多两位小数');
        const [yuan, fen = ''] = amount.split('.');
        json.receivedFen = Number(yuan)*100 + Number(fen.padEnd(2,'0'));
        if (json.receivedFen !== expected) return toast('实收与订单金额不一致');
        json.channel = $('#receiptChannel').value;
        json.tradeNo = $('#receiptTrade').value.trim();
        json.reason = $('#receiptNote').value.trim();
        if (!json.channel || !json.tradeNo || !Number.isFinite(date.getTime()) || !$('#receiptChecked').checked) return toast('请核对收款方式、流水号、时间并确认到账');
        json.receivedAt = date.toISOString();
      }
      save.disabled = true;
      try {
        const result = await api(reviewPath, {json});
        save.disabled = false;
        closeCfgModal();
        toast(result.replay ? '此前已处理，未重复入账' : action === 'reject' ? '已驳回' : '已入账 · ' + result.order.merchantOrderNo);
        if (state.tab === 'overview') await Promise.all([loadOpsOverview(), loadDashboard()]);
        else await Promise.all([loadReviews(), loadUserBoard(true).then(renderTierBoard), loadDashboard()]);
      } catch (e) { toast(e.message); }
      finally { save.disabled = false; }
    });
  }
  $('#reviewQueue').onclick = e => {
    const id = e.target.closest('[data-review]')?.dataset.review;
    const item = reviewData?.items.find(x => x.order.id === id);
    if (item) openReview(item.order);
  };
  $('#directRecharge').onclick = () => openReview(null);
  $('#refreshReviews').onclick = () => loadReviews().catch(e => toast(e.message));

  async function loadPlans() {
    try {
      const [, catRes] = await Promise.all([
        loadUserBoard(true),
        api('/api/v1/portal/admin/membership/catalog'),

      ]);
      const settings = catRes.settings || {};
      state.catalogPlans = catRes.plans || [];
      $('#adminContact').value = settings.adminContact || '';
      $('#manualEnabled').checked = settings.manualEnabled === true;
      $('#welcomePoints').value = settings.welcomePoints ?? catRes.welcomePoints ?? 0;
      $('#welcomeBonusYuan').value = ((settings.welcomeBonusFen ?? catRes.welcomeBonusFen ?? 0) / 100);
      state.billingProducts = catRes.products || [];
      renderBillingCatalog();
      renderTierBoard();
      $('#directRecharge').disabled = !settings.manualEnabled;
      await loadReviews();


    } catch (e) {
      toast(e.message);
    }
  }

  function renderTierBoard() {
    const board = (state.userBoard || []).filter(u => u.tier !== 'admin');
    if (!state.tierSel) state.tierSel = 'trial';
    const planOf = id => (state.catalogPlans || []).find(p => p.id === id);
    $('#tierGrid').innerHTML = TIERS.map(t => {
      const members = board.filter(u => u.tier === t.id);
      const soon = members.filter(u => u.daysLeft >= 0 && u.daysLeft <= 7).length;
      const plan = planOf(t.id);
      let sub = '';
      if (plan && plan.priceFen) sub = `¥${(plan.priceFen / 100).toFixed(0)} / ${plan.durationDays >= 365 ? '年' : plan.durationDays + ' 天'}`;
      else if (t.id === 'trial') sub = '注册后 30 天';
      else if (t.id === 'expired') sub = '需续费';
      return `
        <button type="button" class="tier-card ${state.tierSel === t.id ? 'active' : ''} tier-${esc(t.id)}" data-tier-sel="${esc(t.id)}">
          <div class="tier-name">${esc(t.name)}</div>
          <div class="tier-count">${members.length}<small> 人</small></div>
          <div class="tier-sub">${esc(sub)}${t.id !== 'expired' && soon ? ` · <b>${soon} 人 7 天内到期</b>` : ''}</div>
        </button>`;
    }).join('');
    renderTierMembers();
  }

  $('#memberSearch').onsubmit=e=>{e.preventDefault();renderTierMembers();};
  $('#memberRange').onchange=renderTierMembers;
  $('#memberQuery').oninput=renderTierMembers;
  $('#memberReset').onclick=()=>{$('#memberSearch').reset();renderTierMembers();};
  function renderTierMembers() {
    const t = TIERS.find(x => x.id === state.tierSel) || TIERS[0];
    const range=$('#memberRange').value, query=$('#memberQuery').value.trim().toLowerCase();
    const users=(state.userBoard||[]).filter(u=>u.tier!=='admin');
    $('#grantUsers').innerHTML=users.map(u=>`<option value="${esc(u.username)}">${esc(u.displayName)}</option>`).join('');
    const list = users.filter(u=>{
      if(query&&![u.username,u.email,u.displayName,u.id].some(v=>String(v||'').toLowerCase().includes(query)))return false;
      if(range==='soon')return u.renewAt&&u.daysLeft>=0&&u.daysLeft<=7;
      if(range==='paid')return isPaidTier(u.tier);
      return range==='all'||u.tier===(range==='tier'?t.id:range);
    })
      .sort((a, b) => (a.daysLeft || 0) - (b.daysLeft || 0));
    $('#tierMembersTitle').textContent = `${range==='tier'?t.name:$('#memberRange').selectedOptions[0].textContent} · ${list.length} 人`;
    $('#tierMembersHint').textContent = state.userBoardAt ? `更新于 ${fmtShort(new Date(state.userBoardAt))}` : '';
    $('#tierMembersBody').innerHTML = list.length
      ? list.map(u => `
        <tr class="clickable" data-open-user="${esc(u.id)}">
          <td><b>${esc(u.displayName || u.username)}</b> <span class="muted">@${esc(u.username)}</span></td>
          <td>${esc(fmtDate(u.createdAt))}</td>
          <td>${esc(relTime(u.lastLoginAt))}</td>
          <td>${renewCell(u)}</td>
          <td>¥${Number(u.paidTotalYuan || 0).toFixed(2)}</td>
        </tr>`).join('')
      : `<tr><td colspan="5" class="muted">该档位暂无用户</td></tr>`;
  }

  function getFilteredEntRules() {
    const kw = $('#entSearchInput').value.trim().toLowerCase();
    const tf = $('#entTierSelect').value;
    return state.entRules.filter(r => {
      const cur = Object.assign({}, r, state.entDraft[r.featureId] || {});
      if (tf === 'standalone' && !cur.standaloneDownloadable) return false;
      if (tf !== 'all' && tf !== 'standalone' && cur.unlockTier !== tf) return false;
      if (!kw) return true;
      return `${toolLabels[cur.featureId] || ''} ${cur.name || ''} ${cur.featureId} ${cur.group || ''} ${cur.description || ''}`.toLowerCase().includes(kw);
    });
  }

  function renderEntitlementRules() {
    const rows = getFilteredEntRules();
    const dirtyCount = Object.keys(state.entDraft).length;
    $('#entDirtySummary').textContent = dirtyCount > 0 ? `已改 ${dirtyCount} 项，记得保存` : `${rows.length} 项`;
    $('#entRulesBody').innerHTML = rows.map(r => {
      const cur = Object.assign({}, r, state.entDraft[r.featureId] || {});
      return `
        <tr>
          <td><b>${esc(toolLabels[cur.featureId] || cur.name || cur.featureId)}</b>
            ${toolLabels[cur.featureId] && cur.name && cur.name!==toolLabels[cur.featureId]?'<span class="muted"> · '+esc(cur.name)+'</span>':''}<div class="tool-desc muted">${esc(cur.description || '')}</div></td>
          <td class="muted">${esc(cur.group || '其他')}</td>
          <td>
            <select class="input input-sm" data-ent-tier="${esc(r.featureId)}">
              <option value="free_forever" ${cur.unlockTier === 'free_forever' ? 'selected' : ''}>免费</option>
              <option value="trial_then_paid" ${cur.unlockTier === 'trial_then_paid' ? 'selected' : ''}>试用后付费</option>
              <option value="paid_only" ${cur.unlockTier === 'paid_only' ? 'selected' : ''}>仅会员</option>
            </select>
          </td>
          <td><input type="checkbox" data-ent-dl="${esc(r.featureId)}" ${cur.standaloneDownloadable ? 'checked' : ''} /></td>
        </tr>
      `;
    }).join('');
  }

  async function saveEntitlementRules() {
    const updates = Object.entries(state.entDraft).map(([featureId, patch]) => {
      const orig = state.entRules.find(x => x.featureId === featureId) || {};
      return {
        featureId,
        unlockTier: patch.unlockTier || orig.unlockTier,
        standaloneDownloadable: patch.standaloneDownloadable !== undefined ? patch.standaloneDownloadable : Boolean(orig.standaloneDownloadable),
        cloudCoreProtected: patch.cloudCoreProtected !== undefined ? patch.cloudCoreProtected : Boolean(orig.cloudCoreProtected)
      };
    });
    if (!updates.length) {
      toast('没有改动');
      return;
    }
    try {
      await api('/api/v1/admin/entitlement/rules/batch', { method: 'PUT', json: { rules: updates } });
      toast(`已保存 ${updates.length} 项`);
      await loadTools();
    } catch (e) {
      toast(e.message);
    }
  }

  function renderBillingCatalog() {
    $('#billingCatalogBody').innerHTML = state.billingProducts.map((p, idx) => `
      <tr>
        <td><input class="input input-sm" data-bp-idx="${idx}" data-bp-f="name" value="${esc(p.name)}" required style="min-width:150px" /></td>
        <td><input class="input input-sm" type="number" min="0.01" step="0.01" data-bp-idx="${idx}" data-bp-f="price" value="${esc(((p.amountFen || 0) / 100).toFixed(2))}" style="width:84px" /></td>
        <td><input class="input input-sm" type="number" min="0" data-bp-idx="${idx}" data-bp-f="pts" value="${esc(p.points || 0)}" style="width:84px" /></td>
        <td><input class="input input-sm" type="number" min="0" data-bp-idx="${idx}" data-bp-f="bpts" value="${esc(p.bonusPoints || 0)}" style="width:76px" /></td>
        <td><input class="input input-sm" type="number" min="0" step="1" max="36500" data-bp-idx="${idx}" data-bp-f="days" value="${esc(p.durationDays || 0)}" style="width:80px" /></td>
        <td><input class="input input-sm" type="number" min="0" step="0.01" data-bp-idx="${idx}" data-bp-f="byuan" value="${esc(((p.bonusFen || 0) / 100))}" style="width:70px" /></td>
        <td><input class="input input-sm" data-bp-idx="${idx}" data-bp-f="badge" value="${esc(p.badge || '')}" style="width:96px" /></td>
        <td><input type="checkbox" data-bp-idx="${idx}" data-bp-f="enabled" ${p.enabled !== false ? 'checked' : ''} /></td>
      </tr>
    `).join('');
  }

  async function saveBillingCatalog() {
    for (const input of $$('#billingCatalogBody input, #welcomePoints, #welcomeBonusYuan')) {
      if (input.type === 'number') input.required = true;
      if (!input.reportValidity()) return;
    }
    const products = state.billingProducts.map((orig, idx) => {
      const getVal = f => $(`[data-bp-idx="${idx}"][data-bp-f="${f}"]`);
      return Object.assign({}, orig, {
        name: getVal('name').value.trim(),
        durationDays: Number(getVal('days').value),
        amountFen: Math.round(Number(getVal('price')?.value || 0) * 100),
        points: Math.round(Number(getVal('pts')?.value || 0)),
        bonusPoints: Math.round(Number(getVal('bpts')?.value || 0)),
        bonusFen: Math.round(Number(getVal('byuan')?.value || 0) * 100),
        badge: (getVal('badge')?.value || '').trim(),
        enabled: Boolean(getVal('enabled')?.checked)
      });
    });
    try {
      await api('/api/v1/portal/admin/membership/catalog', {
        method: 'PUT',
        json: {
          adminContact: $('#adminContact').value.trim(),
          manualEnabled: $('#manualEnabled').checked,
          welcomePoints: Math.round(Number($('#welcomePoints').value || 0)),
          welcomeBonusFen: Math.round(Number($('#welcomeBonusYuan').value || 0) * 100),
          products
        }
      });
      toast('套餐与人工收款设置已保存');
      await loadPlans();
    } catch (e) {
      toast(e.message);
    }
  }

  /* ═════════ 10. 支付与登录 (payments) ═════════ */

  const PAY_NAMES = { wechat_native: '微信支付', wechat: '微信支付', alipay: '支付宝' };

  async function loadPaymentsAndOAuth() {
    try {
      const [payRes, oauthRes, mail] = await Promise.all([
        api('/api/v1/admin/payment/providers'),
        api('/api/v1/portal/admin/oauth-config').catch(() => ({})),
        api('/api/v1/portal/admin/email-config')
      ]);
      state.payProviders = (payRes.providers || []).filter(p=>['wechat_native','alipay'].includes(p.id));
      state.payNotifyBase = payRes.notifyBaseUrl || (location.origin + '/api/v1/payment/notify/');
      state.mail = mail;
      state.oauth = oauthRes || {};
      $('#sandboxSwitch').checked = Boolean(payRes.sandboxEnabled);
      renderPaymentProviders();
      renderOauthCards();
    } catch (e) {
      toast(e.message);
    }
  }

  function cfgCard(key, icon, name, status) {
    const map = {
      on: ['ok', '已启用'],
      off: ['warn', '已配置 · 未启用'],
      none: ['', '未配置'],
      mock: ['err', '测试模拟中']
    };
    const [cls, txt] = map[status] || map.none;
    return `
      <div class="cfg-card ${status === 'on' ? 'is-on' : ''}">
        <div class="cfg-ico">${icon}</div>
        <div class="cfg-name">${esc(name)}</div>
        <span class="pill ${cls}">${txt}</span>
        <button type="button" class="btn ${status === 'none' ? 'btn-primary' : 'btn-ghost'} btn-xs" data-cfg-open="${esc(key)}">${status === 'none' ? '去配置' : '修改'}</button>
      </div>`;
  }

  function renderPaymentProviders() {
    $('#paymentProvidersCards').innerHTML = state.payProviders.map(p => {
      const st = p.configured ? (p.enabled ? 'on' : 'off') : 'none';
      return cfgCard('pay:' + p.id, adminShellUI.icon('payments'), PAY_NAMES[p.id] || p.name, st);
    }).join('') || '<div class="empty-box">没有可用的收款渠道</div>';
  }

  function renderOauthCards() {
    const g=state.oauth.google||{};
    $('#oauthCards').innerHTML=cfgCard('mail',adminShellUI.icon('contact'),'邮箱验证码',state.mail.configured?'on':'none')+cfgCard('oauth:google',adminShellUI.icon('login'),'Google 登录',g.configured?(g.enabled?'on':'off'):'none');
  }

  function modalField(id, label, value, opts = {}) {
    return `
      <div class="field">
        <label for="${esc(id)}">${esc(label)}</label>
        <input id="${esc(id)}" class="input" type="${opts.secret ? 'password' : 'text'}" value="${esc(value || '')}"
          placeholder="${esc(opts.placeholder || '')}" autocomplete="new-password" ${opts.key ? `data-cfg-key="${esc(opts.key)}"` : ''} />
      </div>`;
  }

  function openCfgModal(key) {
    state.cfgKey = key;
    const body = $('#cfgModalBody');
    let title = '配置';
    let hint = '';
    if (key === 'mail') {
      const mail=state.mail;
      title='邮箱验证码';
      hint='请先在发件邮箱开通 SMTP。连接使用 SSL 465 端口。';
      body.innerHTML='<div class="field"><label for="smtpHost">发件服务</label><select id="smtpHost" class="input"><option value="smtp.qq.com">QQ 邮箱</option><option value="smtp.exmail.qq.com">腾讯企业邮箱</option></select></div>'+
        modalField('smtpSender','发件邮箱',mail.sender,{placeholder:'name@qq.com'})+
        modalField('smtpPassword','SMTP 授权码','',{secret:true,placeholder:mail.configured?'同一邮箱留空保留原授权码':'请勿填写邮箱登录密码'});
      $('#smtpHost').value=mail.host||'smtp.qq.com';
    } else if (key.startsWith('pay:')) {
      const p = state.payProviders.find(x => 'pay:' + x.id === key);
      if (!p) return;
      title = PAY_NAMES[p.id] || p.name;
      hint = '回调地址：' + state.payNotifyBase + p.id;
      body.innerHTML = `
        <label class="check-pill" style="margin-bottom:12px"><input type="checkbox" id="cfgEnabled" ${p.enabled && p.configured ? 'checked' : ''} /> 启用</label>
        ${(p.fields || []).map(f => {
          const has = p.hasSecrets && p.hasSecrets[f.key];
          const masked = (p.maskedValues && p.maskedValues[f.key]) || '';
          return modalField('cfgF_' + f.key, f.label, f.secret ? '' : masked, {
            secret: f.secret, key: f.key,
            placeholder: f.secret && has ? '已保存，留空不修改' : (f.placeholder || '')
          });
        }).join('')}`;
    } else if (key === 'oauth:google') {
      const gg = state.oauth.google || {};
      title = 'Google 登录';
      body.innerHTML = `
        <label class="check-pill" style="margin-bottom:12px"><input type="checkbox" id="cfgEnabled" ${gg.enabled || !gg.configured ? 'checked' : ''} /> 启用</label>
        ${modalField('cfgGgClientId', 'Client ID', gg.clientId, { placeholder: 'xxx.apps.googleusercontent.com' })}
        ${modalField('cfgGgSecret', 'Client Secret', '', { secret: true, placeholder: gg.hasSecret ? '已保存，留空不修改' : '' })}
        ${modalField('cfgGgRedirect', '回调地址（可空）', gg.redirectUri, { placeholder: gg.effectiveRedirectUri || '' })}`;
    } else {
      return;
    }
    showDrawer(title, hint, '保存', saveCfgModal);
  }

  function showDrawer(title, hint, label, commit) {
    const drawer = $('#cfgModal');
    if (drawer.open) return;
    $('#cfgModalTitle').textContent = title;
    $('#cfgModalHint').textContent = hint;
    const save = $('#cfgModalSave');
    save.disabled = false;
    save.textContent = label || '';
    save.classList.toggle('hidden', !commit);
    save.onclick = commit ? async () => {
      $('#cfgModalCancel').disabled = $('#cfgModalClose').disabled = true;
      try { await commit(); }
      finally { $('#cfgModalCancel').disabled = $('#cfgModalClose').disabled = false; }
    } : null;
    $('#cfgModalCancel').textContent = commit ? '取消' : label || '返回列表';
    $('#cfgModalBody').scrollTop = 0;
    history.pushState({tab: state.tab, drawer: true}, '', location.href);
    drawer.showModal();
  }

  function closeCfgModal(back = true) {
    const drawer = $('#cfgModal');
    if (!drawer.open || (back && $('#cfgModalSave').disabled)) return;
    drawer.close();
    $('#cfgModalBody').onclick = null;
    $('#cfgModalBody').replaceChildren();
    $('#cfgModalSave').onclick = null;
    state.cfgKey = '';
    if (back && history.state?.drawer) history.back();
  }

  async function showUser(id) {
    try {
      const user = (await loadUserBoard()).find(u => u.id === id);
      if (!user) return toast('用户已不存在，请刷新列表');
      if ($('#cfgModal').open) return;
      window.mountUserWorkspace($('#cfgModalBody'),user,{
        api, esc, fmtTime, profile: userDetailHtml, allowed: state.allowed, jump: jumpToConversation
      });
      showDrawer(user.displayName || user.username, '@' + user.username);
    } catch (err) { toast(err.message); }
  }

  async function jumpToConversation(tab, id) {
    if (!state.allowed.includes(tab)) return;
    closeCfgModal(false);
    const reset = (selector, key, value) => $$(selector).forEach(b => b.classList.toggle('active', b.dataset[key] === value));
    if (tab === 'support') {
      state.supportFilter = 'all';
      $('#supSearchInput').value = '';
      reset('[data-sf]', 'sf', 'all');
      state.activeSessionId = id;
    } else if (tab === 'bugs') {
      state.bugStatusFilter = '';
      $('#bugSearchInput').value = '';
      reset('[data-bs]', 'bs', '');
    } else if (tab === 'contact') {
      state.ticketFilter = 'all';
      reset('[data-tf]', 'tf', 'all');
    }
    await switchTab(tab, true);
    if (state.tab !== tab || !id) return;
    if (tab === 'support') {
      if (!state.sessions.some(s => s.id === id)) return toast('会话已不可用，请刷新');
      await selectSupportSession(id);
      $('#supInput').focus();
      return;
    }
    const input = document.getElementById((tab === 'bugs' ? 'bugRp_' : 'tktRp_') + id);
    if (!input) return toast('未找到对应记录，请刷新');
    input.scrollIntoView({block:'center'});
    input.focus({preventScroll:true});
  }

  async function saveCfgModal() {
    const key = state.cfgKey || '';
    const btn = $('#cfgModalSave');
    btn.disabled = true;
    try {
      const enabled = Boolean($('#cfgEnabled')?.checked);
      if (key === 'mail') {
        await api('/api/v1/portal/admin/email-config',{method:'PUT',json:{host:$('#smtpHost').value,sender:$('#smtpSender').value.trim(),password:$('#smtpPassword').value}});
      } else if (key.startsWith('pay:')) {
        const config = {};
        $$('[data-cfg-key]', $('#cfgModalBody')).forEach(inp => {
          const val = inp.value.trim();
          if (val !== '') config[inp.dataset.cfgKey] = val;
        });
        await api('/api/v1/admin/payment/providers/save', { json: { providerId: key.slice(4), enabled, config } });
      } else if (key === 'oauth:google') {
        const google = {
          enabled,
          clientId: $('#cfgGgClientId').value.trim(),
          redirectUri: $('#cfgGgRedirect').value.trim()
        };
        const sec = $('#cfgGgSecret').value.trim();
        if (sec) google.clientSecret = sec;
        await api('/api/v1/portal/admin/oauth-config', { method: 'PUT', json: { google } });
      }
      toast('已保存');
      btn.disabled = false;
      closeCfgModal();
      loadPaymentsAndOAuth();
      loadDashboard().catch(() => {});
    } catch (e) {
      $('#cfgModalHint').textContent = e.message;
    } finally {
      btn.disabled = false;
    }
  }

  /* ═════════ 11. 用户 (users) ═════════ */
  function refreshVersionOptions() {
    const sel = $('#userVersionSelect');
    if (!sel) return;
    const cur = sel.value;
    const vers = Array.from(new Set((state.userBoard || []).map(u => u.clientVersion).filter(Boolean)))
      .sort((a, b) => b.localeCompare(a, undefined, { numeric: true }));
    sel.innerHTML = '<option value="">全部版本</option>' +
      vers.map(v => `<option value="${esc(v)}">v${esc(v)}</option>`).join('') +
      '<option value="__none">未上报</option>';
    sel.value = Array.from(sel.options).some(o => o.value === cur) ? cur : '';
  }

  let lookupTimer;
  let lookupSequence = 0;
  let matchedOwners = {};
  async function lookupNumber() {
    const sequence = ++lookupSequence;
    clearTimeout(lookupTimer);
    const number = $('#userSearchInput').value.trim();
    const label = $('#lookupState');
    label.textContent = '';
    matchedOwners = {};
    if (!number) return;
    label.textContent = '正在匹配编号…';
    try {
      const result = await api('/api/v1/webmaster/users/workspace?lookup=' + encodeURIComponent(number));
      if (sequence !== lookupSequence) return;
      matchedOwners = result.owners;
      const count = Object.keys(matchedOwners).length;
      label.textContent = count ? '关联编号匹配 ' + count + ' 人' : result.unlinked ? '该记录未关联有效用户' : '';
      if (count) renderUsersTable();
    } catch {
      if (sequence === lookupSequence) label.textContent = '编号查询失败，当前仅匹配用户资料';
    }
  }

  function filteredUsers() {
    const kw = $('#userSearchInput').value.trim().toLowerCase();
    const f = state.userFilter || 'all';
    const sf = $('#userSurfaceSelect').value;
    const vf = $('#userVersionSelect').value;
    const sort = $('#userSortSelect').value;
    const list = (state.userBoard || []).filter(u => {
      if (kw && !Object.hasOwn(matchedOwners, u.id) && !`${u.username} ${u.displayName || ''} ${u.id} ${u.email || ''} ${u.lastIp || ''}`.toLowerCase().includes(kw)) return false;
      if (f === 'trial' && u.tier !== 'trial') return false;
      if (f === 'paid' && !isPaidTier(u.tier)) return false;
      if (f === 'soon' && !(u.tier !== 'admin' && u.daysLeft >= 0 && u.daysLeft <= 7)) return false;
      if (f === 'expired' && u.tier !== 'expired') return false;
      if (f === 'failed' && !(u.failCount > 0)) return false;
      if (f === 'disabled' && u.status === 'active') return false;
      if (sf === 'none' && u.lastLoginAt) return false;
      if (sf && sf !== 'none' && u.lastSurface !== sf) return false;
      if (vf === '__none' && u.clientVersion) return false;
      if (vf && vf !== '__none' && u.clientVersion !== vf) return false;
      return true;
    });
    const ts = v => (v ? new Date(v).getTime() : 0);
    if (sort === 'login') list.sort((a, b) => ts(b.lastLoginAt) - ts(a.lastLoginAt));
    else if (sort === 'renew') list.sort((a, b) => ts(a.renewAt) - ts(b.renewAt));
    else list.sort((a, b) => ts(b.createdAt) - ts(a.createdAt));
    return list;
  }

  function userDetailHtml(u) {
    const kv = (k, v) => `<div class="kv-row"><span>${esc(k)}</span><b>${v}</b></div>`;
    const fails = (u.failures || []).map(f => `
      <tr>
        <td>${esc(fmtShort(f.at))}</td>
        <td><b>${esc(f.reason)}</b></td>
        <td>${esc(surfaceShort(f.surface) || '-')}</td>
        <td class="muted">${esc(f.ip || '-')}</td>
      </tr>`).join('');
    return `
      <div class="user-detail">
        <div class="user-detail-grid">
          <div class="kv-list">
            ${kv('用户 ID', `<code>${esc(u.id)}</code>`)}
            ${kv('邮箱', esc(u.email || '待绑定'))}
            ${kv('注册时间', esc(fmtTime(u.createdAt)))}
            ${kv('档位', tierPill(u))}
            ${kv(u.renewEstimated ? '到期预估（按注册时间）' : '到期 / 续费', renewCell(u))}
            ${kv('累计付费', '¥' + Number(u.paidTotalYuan || 0).toFixed(2))}
          </div>
          <div class="kv-list">
            ${kv('客户端版本', u.clientVersion ? `v${esc(u.clientVersion)} <span class="muted">${esc(relTime(u.clientVersionAt))}</span>` : '<span class="muted">未上报（客户端检查更新时自动记录）</span>')}
            ${kv('最近登录', esc(u.lastLoginAt ? fmtTime(u.lastLoginAt) : '未记录'))}
            ${kv('登录端', esc(surfaceShort(u.lastSurface) || '-'))}
            ${kv('登录 IP', esc(u.lastIp || '-'))}
            ${kv('机器', u.lastMachineId ? `<code>${esc(u.lastMachineId)}</code>` : '未记录')}
            ${kv('登录次数', `成功 ${u.loginCount || 0} · 失败 ${u.failCount || 0}${u.machines > 1 ? ` · ${u.machines} 台电脑` : ''}`)}
          </div>
        </div>
        ${u.failures && u.failures.length ? `
          <div class="sub-title">登录失败记录</div>
          <div class="table-wrap"><table class="tbl-compact">
            <thead><tr><th>时间</th><th>原因</th><th>端</th><th>IP</th></tr></thead>
            <tbody>${fails}</tbody>
          </table></div>` : ''}
        ${u.tier === 'admin' || state.role !== 'super' ? '' : `
        <div class="row-inline" style="margin-top:12px">
          <button type="button" class="btn btn-soft btn-xs" data-u-act="revoke" data-uid="${esc(u.id)}">强制下线</button>
          <button type="button" class="btn btn-soft btn-xs" data-reset-password="${esc(u.id)}">重置密码</button>
          ${u.status === 'active'
            ? `<button type="button" class="btn btn-danger btn-xs" data-u-act="disable" data-uid="${esc(u.id)}">禁用账号</button>`
            : `<button type="button" class="btn btn-primary btn-xs" data-u-act="restore" data-uid="${esc(u.id)}">恢复账号</button>`}
          <button type="button" class="btn btn-ghost btn-xs" data-quick-grant="${esc(u.username)}">手动发放</button>
        </div>`}
      </div>`;
  }

  // 站长重置用户密码。临时密码只写进弹窗的文字节点，关闭弹窗时清掉，不进地址栏、存储和日志。
  function openPasswordReset(uid) {
    const user = (state.userBoard || []).find(u => u.id === uid);
    const dialog = $('#passwordReset');
    if (!user || state.role !== 'super' || dialog.open) return;
    const own = $('#resetOwn'), input = $('#resetInput'), status = $('#resetStatus');
    const submit = $('#resetSubmit'), cancel = $('#resetCancel'), result = $('#resetResult'), form = $('#resetForm');
    let busy = false;
    const pick = () => { input.parentElement.hidden = !own.checked; status.textContent = ''; };
    $('#resetTitle').textContent = '重置密码 · ' + (user.displayName || user.username);
    $('#resetAuto').checked = true;
    input.value = '';
    form.hidden = submit.hidden = false;
    result.hidden = true;
    cancel.textContent = '取消';
    pick();
    own.onchange = $('#resetAuto').onchange = pick;
    submit.onclick = async () => {
      if (busy) return;
      const size = [...input.value].length;
      if (own.checked && (size < 6 || size > 128)) { status.textContent = '密码长度需为 6–128 位'; return; }
      busy = submit.disabled = cancel.disabled = true;
      status.textContent = '正在重置…';
      try {
        const r = await api('/api/v1/admin/users/reset-password', { json: own.checked ? { userId: uid, password: input.value } : { userId: uid } });
        input.value = '';
        form.hidden = submit.hidden = true;
        result.hidden = false;
        $('#resetTemp').textContent = r.password || '';
        $('#resetTemp').parentElement.hidden = !r.password;
        $('#resetTip').textContent = r.password
          ? '请把这个临时密码转告用户，提醒对方登录后马上改成自己的密码。关闭后不再显示。'
          : '新密码已经生效，请转告用户。';
        status.textContent = '旧密码已失效，该用户的登录已全部下线。';
        cancel.textContent = r.password ? '我已记下，关闭' : '关闭';
        state.userBoardAt = 0;
        loadUserBoard().then(renderUsersTable).catch(() => {});
      } catch (err) {
        status.textContent = err.message;
      } finally {
        busy = submit.disabled = cancel.disabled = false;
      }
    };
    $('#resetCopy').onclick = async () => {
      try {
        await navigator.clipboard.writeText($('#resetTemp').textContent);
        status.textContent = '已复制';
      } catch (_) {
        status.textContent = '浏览器不让自动复制，请选中密码手动复制';
      }
    };
    const clear = () => { $('#resetTemp').textContent = ''; input.value = ''; };
    cancel.onclick = () => { clear(); dialog.close(); };
    // Esc 不关：请求进行中或临时密码还没记下时，误按会丢掉结果
    dialog.oncancel = e => { if (busy || !result.hidden) e.preventDefault(); };
    dialog.onclose = clear;
    dialog.showModal();
  }

  function renderUsersTable() {
    $('#adminUsersBody').onclick=e=>{const b=e.target.closest('[data-bill-user]');if(b){e.stopPropagation();openModelConnections(b.dataset.billUser)}};
    const list = filteredUsers();
    const size = 10;
    const pages = Math.max(1, Math.ceil(list.length / size));
    state.userPage = Math.min(pages, Math.max(1, state.userPage));
    const start = (state.userPage - 1) * size;
    $('#userPage').textContent = state.userPage + ' / ' + pages;
    $('#prevUsers').disabled = state.userPage === 1;
    $('#nextUsers').disabled = state.userPage === pages;
    const latest = latestVersion();
    $('#userCountTxt').textContent = `${list.length} / ${(state.userBoard || []).length} 人`;
    $('#adminUsersBody').innerHTML = list.length
      ? list.slice(start, start + size).map(u => {
        const bill=state.billSummary?.get(u.id);
        const amount=bill?(bill.pending?'已核 ¥'+(bill.fen/100).toFixed(2)+' · '+bill.pending+' 笔待核':'实收 ¥'+(bill.fen/100).toFixed(2)):(state.billSummary?'暂无记录':'未同步');
        const dev = [surfaceShort(u.lastSurface), u.lastMachineId ? u.lastMachineId.slice(0, 10) : ''].filter(Boolean).join(' · ');
        return `
          <tr class="clickable" data-user-row="${esc(u.id)}">
            <td><button type="button" class="user-name" data-view-user="${esc(u.id)}">${esc(u.displayName || u.username)}</button>
              <div class="muted">@${esc(u.username)}</div>
              ${state.role === 'super' ? `<button class="link-btn" data-bill-user="${esc(u.id)}">消费明细 · ${esc(amount)}</button>` : ''}
            </td>
            <td>${esc(fmtShort(u.createdAt))}</td>
            <td>${versionCell(u, latest)}</td>
            <td title="${esc(fmtTime(u.lastLoginAt))}">${esc(relTime(u.lastLoginAt))}</td>
            <td class="muted">${esc(dev || '-')}</td>
            <td>${tierPill(u)} ${u.tier === 'admin' ? '' : renewCell(u)}</td>
            <td>
              <span class="pill ${u.status === 'active' ? 'ok' : 'err'}">${u.status === 'active' ? '正常' : '已禁用'}</span>
              ${u.failCount > 0 ? `<span class="pill warn" title="${esc(u.lastFailure || '')}">失败 ${u.failCount}</span>` : ''}
            </td>
          </tr>`;
      }).join('')
      : `<tr><td colspan="7" class="muted">没有符合条件的用户</td></tr>`;
  }

  /* ═════════ 12. 全局事件绑定与初始化 ═════════ */
  function clearCutAdminToken() {
    try { sessionStorage.removeItem('cut.admin.token'); } catch (_) {}
  }

  function openModelConnections(user,cutOnly=false,bills=false) {
    if (!state.token || state.role !== 'super' && !(state.role === 'ai' && cutOnly)) {
      toast('请先使用站长管理员账号登录');
      return;
    }
    const origin = location.origin;
    if (!/^https?:$/.test(location.protocol) || (state.apiBase && state.apiBase !== origin)) {
      toast('请在目标服务器的 /admin/ 页面使用同源登录打开接口管理');
      return;
    }
    try {
      // 同一标签页交接，返回后台时清理，包括浏览器从缓存恢复的情况。
      // Keep list state on this history entry only, never in the URL or another account.
      if (state.tab === 'users') {
        history.replaceState({tab: state.tab, list: {
          owner: state.adminUser.id, filter: state.userFilter, page: state.userPage,
          top: $('#mainScroll').scrollTop, left: $('#adminUsersBody').closest('.table-wrap').scrollLeft,
          search: $('#userSearchInput').value, surface: $('#userSurfaceSelect').value,
          version: $('#userVersionSelect').value, sort: $('#userSortSelect').value
        }}, '', location.href);
      }
      sessionStorage.setItem('cut.admin.token', state.token);
      if(typeof user==='string')sessionStorage.setItem('cut.bill.user',user);else sessionStorage.removeItem('cut.bill.user');
      consoleReady().then(ok => {
        if (ok) return location.assign('/api/v1/cut/admin-ui/'+(bills?'?view=bills#bills':''));
        clearCutAdminToken();
        toast('接口管理暂时打不开，请确认服务器已更新后重试');
      });
    } catch (_) {
      clearCutAdminToken();
      toast('无法打开接口管理，请检查浏览器的会话存储权限');
    }
  }

  function bindEvents() {
    clearCutAdminToken();
    function checkSession() {
      if (!state.token) return;
      try {
        if (localStorage.getItem('hh-webmaster-admin-token') === state.token) return;
      } catch (_) { return; }
      state.token = '';
      resetAI();
      if (state.ws) state.ws.close();
      location.replace(location.pathname);
    }
    window.addEventListener('storage', e => {
      if (e.key === 'hh-webmaster-admin-token' || e.key === null) checkSession();
    });
    window.addEventListener('pageshow', e => {
      if (e.persisted) { clearCutAdminToken(); checkSession(); }
    });
    $('#gateLoginBtn').addEventListener('click', doGateLogin);
    $('#gatePassword').addEventListener('keydown', e => { if (e.key === 'Enter') doGateLogin(); });

    $('#mainNav').addEventListener('click', e => {
      const btn = e.target.closest('.nav-item');
      if (btn && btn.dataset.tab) switchTab(btn.dataset.ai || btn.dataset.tab);
    });

    window.addEventListener('popstate', () => {
      if (!state.adminUser) return;
      if ($('#cfgModal').open) { closeCfgModal(false); return; }
      if (!['features','plans'].includes(state.tab) && location.hash.slice(1) === state.tab) return;
      switchTab(location.hash.slice(1), true);
    });

    $('#refreshAllBtn').addEventListener('click', () => {
      if (state.tab === 'features') return switchTab(aiPage,true,{refresh:true});
      if (state.tab === 'plans') return switchTab(location.hash.slice(1),true);
      if (state.tab === 'applications') return switchTab(state.tab, true);
      loadDashboard().then(() => toast('实时数据已刷新')).catch(e => toast(e.message));
      switchTab(state.tab);
    });
    $('#switchServerBtn').addEventListener('click', () => {
      persistAuth('', state.apiBase);
      if (state.ws) { try { state.ws.close(); } catch (_) {} }
      clearCutAdminToken();
      location.replace(location.pathname);
    });

    document.addEventListener('click', async e => {
      const gotoEl = e.target.closest('[data-goto]');
      if (gotoEl) {
        switchTab(gotoEl.dataset.goto);
        return;
      }

      const lbEl = e.target.closest('[data-lightbox]');
      if (lbEl) {
        const src = safeUrl(lbEl.dataset.lightbox) || lbEl.getAttribute('src');
        if (src) {
          $('#lightboxImg').src = src;
          $('#lightboxModal').classList.remove('hidden');
        }
        return;
      }

      // Announcement templates & history
      const tplBtn = e.target.closest('[data-ann-tpl]');
      if (tplBtn) {
        const t = ANN_TEMPLATES[tplBtn.dataset.annTpl];
        if (t) {
          $('#annEditId').value = '';
          $('#annTitle').value = t.title;
          $('#annCategory').value = t.category;
          $('#annLevel').value = t.level;
          $('#annMarquee').value = t.marquee;
          $('#annContent').value = t.content;
          $('#annActionLabel').value = t.actionLabel;
          $('#annActionUrl').value = t.actionUrl;
          $('#annShowWebsite').checked = t.showWeb;
          $('#annPopupBoot').checked = t.popup;
          updateAnnLivePreview();
        }
        return;
      }

      const editAnnBtn = e.target.closest('[data-ann-edit]');
      if (editAnnBtn) {
        const found = state.announcements.find(x => x.id === editAnnBtn.dataset.annEdit);
        if (found) loadAnnIntoEditor(found);
        return;
      }

      const delAnnBtn = e.target.closest('[data-ann-del]');
      if (delAnnBtn) {
        if (!confirm('确定删除该条历史公告吗？')) return;
        try {
          const res = await api('/api/v1/webmaster/announcements?id=' + encodeURIComponent(delAnnBtn.dataset.annDel), { method: 'DELETE' });
          state.announcements = res.announcements || [];
          renderAnnHistory();
          toast('公告已删除');
        } catch (err) { toast(err.message); }
        return;
      }

      // Support session select & canned reply & quick grant
      const sessBtn = e.target.closest('[data-sess-id]');
      if (sessBtn) {
        selectSupportSession(sessBtn.dataset.sessId);
        return;
      }

      const cannedBtn = e.target.closest('[data-canned-idx]');
      if (cannedBtn) {
        const txt = state.cannedReplies[Number(cannedBtn.dataset.cannedIdx)];
        if (txt) {
          $('#supInput').value = txt;
          $('#supInput').focus();
        }
        return;
      }

      const grantJump = e.target.closest('[data-quick-grant]');
      if (grantJump) {
        const u = grantJump.dataset.quickGrant;
        if (!state.allowed.includes('plans')) return;
        const fromDrawer = $('#cfgModal').open;
        if (fromDrawer) {
          closeCfgModal(false);
          history.replaceState({tab:'plans'}, '', '#plans');
        }
        switchTab('plans', fromDrawer).then(() => {
          $('#grantTargetUser').value = u;
          $('#grantTargetUser').dispatchEvent(new Event('change'));
          $('#grantTargetUser').focus();
        });
        return;
      }

      // Bug reply
      const bugReplyBtn = e.target.closest('[data-bug-reply]');
      if (bugReplyBtn) {
        const id = bugReplyBtn.dataset.bugReply;
        const st = $(`#bugSt_${CSS.escape(id)}`)?.value || 'fixed';
        const reply = $(`#bugRp_${CSS.escape(id)}`)?.value.trim() || '';
        if (!reply) { toast('请写一句回复'); return; }
        try {
          await api('/api/v1/webmaster/bugs', { json: { reportId: id, status: st, reply } });
          toast('已回复，用户会收到通知');
          await Promise.all([loadAdminBugs(), loadDashboard()]);
        } catch (err) { toast(err.message); }
        return;
      }

      // Ticket reply
      const tktReplyBtn = e.target.closest('[data-tkt-reply]');
      if (tktReplyBtn) {
        const id = tktReplyBtn.dataset.tktReply;
        const st = $(`#tktSt_${CSS.escape(id)}`)?.value || 'resolved';
        const reply = $(`#tktRp_${CSS.escape(id)}`)?.value.trim() || '';
        if (!reply) { toast('请写一句回复'); return; }
        try {
          await api('/api/v1/webmaster/contact/tickets', { json: { ticketId: id, status: st, reply } });
          toast('已保存');
          await Promise.all([loadContactAndTickets(), loadDashboard()]);
        } catch (err) { toast(err.message); }
        return;
      }

      // Batch entitlement tier
      const batchBtn = e.target.closest('[data-batch-tier]');
      if (batchBtn) {
        const targetTier = batchBtn.dataset.batchTier;
        getFilteredEntRules().forEach(r => {
          state.entDraft[r.featureId] = Object.assign({}, state.entDraft[r.featureId] || {}, { unlockTier: targetTier });
        });
        renderEntitlementRules();
        return;
      }

      const resetBtn = e.target.closest('[data-reset-password]');
      if (resetBtn) {
        openPasswordReset(resetBtn.dataset.resetPassword);
        return;
      }

      // User revoke/ban
      const uActBtn = e.target.closest('[data-u-act]');
      if (uActBtn) {
        const uid = uActBtn.dataset.uid;
        const action = uActBtn.dataset.uAct;
        try {
          await api('/api/v1/admin/users/revoke', { json: { userId: uid, action, reason: '站长后台管控操作' } });
          closeCfgModal();
          toast('已生效');
          state.userBoardAt = 0;
          loadUserBoard().then(renderUsersTable).catch(() => {});
        } catch (err) { toast(err.message); }
        return;
      }

    });

    // Announcement live preview inputs
    ['annTitle', 'annCategory', 'annLevel', 'annMarquee', 'annContent', 'annActionLabel', 'annActionUrl', 'annShowWebsite', 'annPopupBoot']
      .forEach(id => $('#' + id)?.addEventListener('input', updateAnnLivePreview));
    ['annShowWebsite', 'annPopupBoot'].forEach(id => $('#' + id)?.addEventListener('change', updateAnnLivePreview));
    $('#annResetNewBtn').addEventListener('click', resetAnnForm);
    $('#annPublishBtn').addEventListener('click', publishAnnouncement);

    // Website & Security
    $('#saveSiteCfgBtn').addEventListener('click', saveSiteConfig);
    $('#uploadReleaseBtn').addEventListener('click', uploadReleasePackage);
    $('#saveAntiBotBtn').addEventListener('click', saveAntiBotConfig);

    // Live Support
    $('#supFilterSeg').addEventListener('click', e => {
      const b = e.target.closest('[data-sf]');
      if (!b) return;
      state.supportFilter = b.dataset.sf;
      $$('#supFilterSeg button').forEach(x => x.classList.toggle('active', x === b));
      loadSupportSessions();
    });
    $('#supSearchInput').addEventListener('input', () => loadSupportSessions());
    $('#supSendBtn').addEventListener('click', () => sendAdminSupportReply(''));
    $('#supInput').addEventListener('keydown', e => {
      if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        sendAdminSupportReply('');
      }
    });
    $('#supImgBtn').addEventListener('click', () => $('#supImgInput').click());
    $('#supImgInput').addEventListener('change', e => {
      const f = e.target.files && e.target.files[0];
      if (f) uploadAndSendSupportImage(f);
      e.target.value = '';
    });
    $('#supInput').addEventListener('paste', e => {
      const items = e.clipboardData?.items || [];
      for (const it of items) {
        if (it.kind === 'file' && it.type.startsWith('image/')) {
          const f = it.getAsFile();
          if (f) uploadAndSendSupportImage(f);
        }
      }
    });
    $('#supResolveBtn').addEventListener('click', async () => {
      if (!state.activeSession) return;
      const next = state.activeSession.status === 'resolved' ? 'open' : 'resolved';
      try {
        const res = await api('/api/v1/webmaster/support/status', { json: { sessionId: state.activeSession.id, status: next } });
        if (res.session) {
          upsertSessionInList(res.session);
          renderSupportMessages();
        }
        loadDashboard().catch(() => {});
      } catch (err) { toast(err.message); }
    });

    // Bugs
    $('#bugStatusSeg').addEventListener('click', e => {
      const b = e.target.closest('[data-bs]');
      if (!b) return;
      state.bugStatusFilter = b.dataset.bs;
      $$('#bugStatusSeg button').forEach(x => x.classList.toggle('active', x === b));
      renderAdminBugs();
    });
    $('#bugSearchInput').addEventListener('input', renderAdminBugs);
    $('#reloadBugsBtn').addEventListener('click', loadAdminBugs);

    // Contact & Tickets
    $('#saveContactCfgBtn').addEventListener('click', saveContactConfig);
    $('#ticketFilterSeg').addEventListener('click', e => {
      const b = e.target.closest('[data-tf]');
      if (!b) return;
      state.ticketFilter = b.dataset.tf;
      $$('#ticketFilterSeg button').forEach(x => x.classList.toggle('active', x === b));
      loadContactAndTickets();
    });

    // Entitlements & Billing
    $('#entSearchInput').addEventListener('input', renderEntitlementRules);
    $('#entTierSelect').addEventListener('change', renderEntitlementRules);
    $('#entRulesBody').addEventListener('change', e => {
      const tierSel = e.target.closest('[data-ent-tier]');
      if (tierSel) {
        const fid = tierSel.dataset.entTier;
        state.entDraft[fid] = Object.assign({}, state.entDraft[fid] || {}, { unlockTier: tierSel.value });
        renderEntitlementRules();
      }
      const dlChk = e.target.closest('[data-ent-dl]');
      if (dlChk) {
        const fid = dlChk.dataset.entDl;
        state.entDraft[fid] = Object.assign({}, state.entDraft[fid] || {}, { standaloneDownloadable: dlChk.checked });
        renderEntitlementRules();
      }
      const clChk = e.target.closest('[data-ent-cloud]');
      if (clChk) {
        const fid = clChk.dataset.entCloud;
        state.entDraft[fid] = Object.assign({}, state.entDraft[fid] || {}, { cloudCoreProtected: clChk.checked });
        renderEntitlementRules();
      }
    });
    $('#saveEntBtn').addEventListener('click', saveEntitlementRules);
    $('#resetEntBtn').addEventListener('click', async () => {
      if (!confirm('恢复全部工具的默认收费设置？')) return;
      try {
        await api('/api/v1/admin/entitlement/rules', { method: 'POST', json: {resetDefaults:true} });
        toast('已恢复默认策略');
        loadTools();
      } catch (err) { toast(err.message); }
    });
    $('#saveBillingBtn').addEventListener('click', saveBillingCatalog);
    const changePath = '/api/v1/webmaster/wallet/changes';
    const sourceKeys = {points_refund:'returnMicros', order_reversal:'reclaimMicros', cash_refund:'cashFen'};
    const targetUser = () => {
      const target = $('#grantTargetUser').value.trim().toLowerCase();
      return (state.userBoard || []).find(u => u.id.toLowerCase() === target || u.username.toLowerCase() === target);
    };
    let sourceRevision = 0, retryChange;
    async function updateChangeFields() {
      const revision = ++sourceRevision;
      const kind = $('#grantKind').value;
      const key = sourceKeys[kind];
      const cash = kind === 'cash_refund';
      $('#changeSourceField').classList.toggle('hidden', !key);
      $('#cashFields').classList.toggle('hidden', !cash);
      $('#pointsField').classList.toggle('hidden', cash || kind === 'month');
      $('#monthHint').hidden = kind !== 'month';
      $('#submitGrantBtn').textContent = cash ? '登记已退款' : '确认变动';
      const select = $('#changeSource');
      select.innerHTML = '<option value="">请先选择账户</option>';
      const user = targetUser();
      if (!user || !key) return;
      select.innerHTML = '<option value="">正在读取…</option>';
      try {
        const data = await api(changePath + '?userId=' + encodeURIComponent(user.id));
        if (revision !== sourceRevision) return;
        const sources = data.sources.filter(x => x[key] > 0);
        select.innerHTML = sources.length ? '<option value="">请选择原流水</option>' + sources.map(x =>
          `<option value="${esc(x.ledgerId)}">${esc(x.label)} · 剩余 ${cash ? '¥'+(x[key]/100).toFixed(2) : x[key]/1e6+' 积分'}</option>`).join('') : '<option value="">没有可操作的原流水</option>';
      } catch (e) {
        if (revision === sourceRevision) select.innerHTML = '<option value="">读取失败，请重新选择</option>';
        toast(e.message);
      }
    }
    $('#grantTargetUser').onchange = updateChangeFields;
    $('#grantKind').onchange = () => {
      $('#grantPoints').value = $('#cashReceipt').value = $('#cashAmount').value = '';
      updateChangeFields();
    };
    $('#submitGrantBtn').onclick = async () => {
      const user = targetUser();
      if (!user || user.tier === 'admin') return toast('请填写有效的会员用户名或 ID');
      const kind = $('#grantKind').value;
      const label = $('#grantKind').selectedOptions[0].textContent;
      const note = $('#grantNote').value.trim();
      const cash = kind === 'cash_refund', month = kind === 'month';
      const payload = {userId:user.id, kind, note};
      let amount = '30 天';
      if (!month) {
        if (!note) return toast('请填写变动原因');
        if (sourceKeys[kind]) {
          payload.sourceLedgerId = $('#changeSource').value;
          if (!payload.sourceLedgerId) return toast('请选择对应的原流水');
        }
        const raw = $(cash ? '#cashAmount' : '#grantPoints').value.trim();
        const digits = cash ? 2 : 6;
        if (!(cash ? /^\d+(?:\.\d{1,2})?$/ : /^-?\d+(?:\.\d{1,6})?$/).test(raw)) return toast('金额最多两位小数，积分最多六位小数');
        const [whole, part = ''] = raw.replace(/^-/, '').split('.');
        const units = (Number(whole)*10**digits + Number(part.padEnd(digits, '0'))) * (raw.startsWith('-') ? -1 : 1);
        if (!Number.isSafeInteger(units) || !units || (kind !== 'adjustment' && units < 0)) return toast('仅积分调整允许负数，请核对数值');
        if (cash) {
          payload.refundFen = units;
          payload.refundNo = $('#cashReceipt').value.trim();
          if (!payload.refundNo) return toast('请填写人工退款凭证号');
          amount = '¥' + (units / 100).toFixed(2);
        } else {
          payload.micros = units;
          amount = units / 1e6 + ' 积分';
        }
        const signature = JSON.stringify(payload);
        if (retryChange?.signature !== signature) retryChange = {signature, id:crypto.getRandomValues(new Uint32Array(4)).join('-')};
        payload.requestId = retryChange.id;
      }
      if (!confirm(`确认对 @${user.username} 执行「${label}」${amount}？`)) return;
      const btn = $('#submitGrantBtn');
      btn.disabled = true;
      try {
        const data = await api(month ? '/api/v1/portal/admin/membership/grant' : changePath, {json:payload});
        retryChange = null;
        const row = data.record;
        const available = b => (b.subscriptionMicros + b.topupMicros) / 1e6;
        $('#changeResult').textContent = row ? `${data.replay ? '此前已处理' : '已登记'} · ${row.ledgerId} · 可用积分 ${available(row.before)} → ${available(row.after)}` : '已赠送 30 天会员';
        toast($('#changeResult').textContent);
        for (const id of ['grantNote','grantPoints','cashAmount','cashReceipt']) $('#'+id).value = '';
        await updateChangeFields();
        await Promise.all([loadUserBoard(true), loadFinance()]);
        renderTierBoard();
      } catch (e) { toast(e.message); } finally { btn.disabled = false; }
    };

    // Payments & OAuth
    $('#sandboxSwitch').addEventListener('change', async e => {
      try {
        const res = await api('/api/v1/admin/payment/sandbox', { json: { enabled: e.target.checked } });
        e.target.checked = Boolean(res.sandboxEnabled);
        toast(res.sandboxEnabled ? '测试支付已开启' : '测试支付已关闭');
        loadDashboard().catch(() => {});
      } catch (err) {
        e.target.checked = !e.target.checked;
        toast(err.message);
      }
    });
    $('#cfgModalClose').addEventListener('click', closeCfgModal);
    $('#cfgModalCancel').addEventListener('click', closeCfgModal);
    $('#cfgModal').addEventListener('cancel', e => { e.preventDefault(); closeCfgModal(); });
    $('#cfgModal').addEventListener('click', e => { if (e.target === $('#cfgModal')) closeCfgModal(); });
    $('#skillRun').addEventListener('click', () => {
      const result = $('#skillPreview').cloneNode(true);
      result.removeAttribute('id');
      result.className = 'drawer-samples';
      $('#cfgModalBody').replaceChildren(result);
      showDrawer('字幕测试结果', $('#skillSummary').textContent, '返回测试');
    });

    // Users
    function resetUsers() { state.userPage = 1; renderUsersTable(); }
    $('#prevUsers').onclick = () => { state.userPage--; renderUsersTable(); };
    $('#nextUsers').onclick = () => { state.userPage++; renderUsersTable(); };
    $('#userSearchInput').addEventListener('input', () => {
      ++lookupSequence;
      clearTimeout(lookupTimer);
      matchedOwners = {};
      $('#lookupState').textContent = '';
      resetUsers();
      lookupTimer = setTimeout(lookupNumber, 220);
    });
    $('#userSearchInput').addEventListener('keydown', e => {
      if (e.key === 'Enter' && !e.isComposing) lookupNumber();
    });
    ['userSurfaceSelect', 'userVersionSelect', 'userSortSelect'].forEach(id => $('#' + id).addEventListener('change', resetUsers));
    $('#userFilterSeg').addEventListener('click', e => {
      const b = e.target.closest('[data-uf]');
      if (!b) return;
      state.userFilter = b.dataset.uf;
      $$('#userFilterSeg button').forEach(x => x.classList.toggle('active', x === b));
      resetUsers();
    });
    $('#adminUsersBody').addEventListener('click', e => {
      if (e.target.closest('[data-bill-user]')) return;
      const row = e.target.closest('[data-user-row]');
      if (row) showUser(row.dataset.userRow);
    });
    document.addEventListener('click', e => {
      const cfgBtn = e.target.closest('[data-cfg-open]');
      if (cfgBtn) { openCfgModal(cfgBtn.dataset.cfgOpen); return; }
      const tierBtn = e.target.closest('[data-tier-sel]');
      if (tierBtn) {
        state.tierSel = tierBtn.dataset.tierSel;
        $('#memberRange').value='tier';
        $$('.tier-card').forEach(c => c.classList.toggle('active', c === tierBtn));
        renderTierMembers();
        return;
      }
      const openUser = e.target.closest('[data-open-user]');
      if (openUser) showUser(openUser.dataset.openUser);
    });

    // Lightbox close
    $('#lightboxClose').addEventListener('click', () => $('#lightboxModal').classList.add('hidden'));
    $('#lightboxModal').addEventListener('click', e => {
      if (e.target === $('#lightboxModal')) $('#lightboxModal').classList.add('hidden');
    });
  }

  async function bootstrapAdmin() {
    if (!state.token) {
      showAuthGate('');
      return;
    }
    try {
      const me = await api('/api/v1/auth/me');
      const role = me.user?.role === 'admin' ? 'super' : (await api('/api/v1/webmaster/access')).role;
      if (!me.user || (role !== 'super' && !Object.hasOwn(duties, role))) {
        persistAuth('', state.apiBase);
        showAuthGate('此账号未分配后台岗位');
        return;
      }
      state.adminUser = me.user;
      applyAccess(role);
      const name = me.user.displayName || me.user.username || '站长';
      $('#adminNameTxt').textContent = name;
      $('#adminAvatarTxt').textContent = name.slice(0, 1);
      await loadDashboard();
      hideAuthGate();
      if (role === 'super') connectSupportWebSocket();
      state.tab = params.get('tab') || location.hash.slice(1) || state.tab;
      const list = history.state?.list;
      if (list && list.owner === me.user.id && state.tab === 'users' && state.allowed.includes('users')) {
        await loadUserBoard();
        state.userFilter = list.filter;
        $('#userSearchInput').value = list.search;
        await lookupNumber();
        $('#userSurfaceSelect').value = list.surface;
        $('#userVersionSelect').value = list.version;
        $('#userSortSelect').value = list.sort;
        $$('#userFilterSeg button').forEach(b => b.classList.toggle('active', b.dataset.uf === list.filter));
        state.userPage = list.page;
        await switchTab('users', true);
        $('#mainScroll').scrollTop = list.top;
        $('#adminUsersBody').closest('.table-wrap').scrollLeft = list.left;
      } else {
        await switchTab(state.tab, true);
      }
    } catch (e) {
      state.adminUser = null;
      if (e.status === 401 || e.status === 403) {
        persistAuth('', state.apiBase);
        showAuthGate('请使用站长管理员账号与密码登录');
      } else {
        showAuthGate('连接服务端失败：' + (e.message || '请稍后重试'));
      }
    }
  }

  window.hhAI = {api,esc,state};
  bindEvents();
  bootstrapAdmin();
})();
