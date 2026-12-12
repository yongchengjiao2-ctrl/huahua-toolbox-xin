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
    if (k === 'desktop_app' || k === 'desktop' || k === 'app') return '🖥 桌面客户端';
    if (k === 'workspace_web' || k === 'workspace') return '☁ 云端工作台';
    if (k === 'download_center') return '⬇ 下载中心';
    return '🌐 官网网页端';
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
    theme: localStorage.getItem('hh-admin-theme') || 'day',
    tab: (params.get('tab') || location.hash.replace(/^#/, '') || 'overview').trim() || 'overview',
    adminUser: null,
    dashboard: null,
    maintFilter: 'all',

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
    loginLogs: [],

    // Huahua Canvas API Nodes & Multi-Rule Credit Pricing
    canvasBoot: null,
    canvasRulesDraft: [],
    canvasEnabledKindsDraft: {}
  };

  function persistAuth(token, apiBase) {
    state.token = token || '';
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
      const err = new Error(data.error || data.message || `请求失败 (${res.status})`);
      err.status = res.status;
      throw err;
    }
    return data;
  }

  /* ═════════ 2. 主题切换与页面路由 ═════════ */
  const TAB_META = {
    overview: { title: '实时数据大盘与待维护巡检', sub: '网页端与桌面客户端同源实时数据，自动巡检全站需要维护的配置与用户待办' },
    announcements: { title: '全端公告撰写与发布中心', sub: '书写版本更新、维护通知与福利活动，一键同步官网顶部横幅与客户端启动弹窗' },
    website: { title: '网站信息、安装包分发与安全门控', sub: '维护站点名称、注册策略、上传新版 Setup.exe 自动生成 SHA-256 及反机器人保护' },
    support: { title: '实时与用户沟通工作台', sub: '基于 WebSocket 的零延迟双向在线客服，实时响应官网访客与桌面端用户咨询' },
    bugs: { title: 'Bug 反馈与修复回执管理', sub: '统一处理网页官网与桌面客户端提交的问题单、现场截图与修复回执通知' },
    contact: { title: '联系我们名片配置与留言工单', sub: '配置官方微信、QQ群、支持邮箱、在线时间及跟进商务合作与客服留言' },
    aigateway: { title: '影策接口 · 花花 AI 桌宠 API · 语音服务后台挂载', sub: '与影策接口统一配置大模型 API 链接、ASR/TTS 语音服务挂载及各操作积分消耗额度' },
    canvas: { title: '花花画布 API 节点矩阵与多维积分计费', sub: '管理后台 API 连接前后的画布节点展示、上游密钥渠道、4种计费模式与多模型多参数积分规则' },
    entitlements: { title: '45 项工具收费策略与套餐赠金', sub: '权威管控每项工具收费档位、独立下载开关、会员定价、充值赠金与补贴发放' },
    payments: { title: '五大支付渠道与第三方快捷登录', sub: 'AES-256-GCM 加密配置微信/支付宝/易支付/虎皮椒/支付FM，热更新微信与 Google 登录' },
    users: { title: '用户账号、登录设备与风控审计', sub: '管理全站用户权限、秒级吊销令牌、签发激活码、冻结设备与排查登录轨迹' }
  };

  function applyTheme(theme) {
    state.theme = theme === 'day' ? 'day' : 'night';
    document.documentElement.setAttribute('data-theme', state.theme);
    localStorage.setItem('hh-admin-theme', state.theme);
    const btn = $('#themeToggleBtn');
    if (btn) btn.textContent = state.theme === 'night' ? '☀️ 浅色' : '🌙 深色';
  }

  function switchTab(tabKey) {
    const key = TAB_META[tabKey] ? tabKey : 'overview';
    state.tab = key;
    $$('.nav-item').forEach(b => b.classList.toggle('active', b.dataset.tab === key));
    $$('.tab-pane').forEach(p => p.classList.toggle('active', p.dataset.pane === key));
    $('#pageTitle').textContent = TAB_META[key].title;
    $('#pageSub').textContent = TAB_META[key].sub;
    $('#sidebar').classList.remove('open');
    try { history.replaceState({}, document.title, '#' + key); } catch (_) {}

    if (key === 'announcements') loadAnnouncements();
    else if (key === 'website') loadWebsiteAndSecurity();
    else if (key === 'support') loadSupportSessions();
    else if (key === 'bugs') loadAdminBugs();
    else if (key === 'contact') loadContactAndTickets();
    else if (key === 'aigateway') loadAiGatewayAdmin();
    else if (key === 'canvas') loadCanvasAdmin();
    else if (key === 'entitlements') loadEntitlementsAndBilling();
    else if (key === 'payments') loadPaymentsAndOAuth();
    else if (key === 'users') loadUsersLicensesAudit();
  }

  /* ═════════ 3. 登录门控与全量实时大盘 (overview) ═════════ */
  function showAuthGate(msg = '') {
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
      if (loginRes.user && String(loginRes.user.role || '').toLowerCase() !== 'admin') {
        persistAuth('', base);
        throw new Error('该账号不是站长管理员，无权查看后台');
      }
      persistAuth(tok, base);
      await bootstrapAdmin();
      if (!state.adminUser || String(state.adminUser.role || '').toLowerCase() !== 'admin') {
        persistAuth('', base);
        showAuthGate('该账号不是站长管理员，无权查看后台');
        return;
      }
      toast('欢迎进入花花站长独立后台');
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
    const res = await api('/api/v1/webmaster/dashboard');
    const d = res.dashboard;
    state.dashboard = d;
    if (res.contactProfile) {
      state.contactProfile = res.contactProfile;
      state.cannedReplies = res.contactProfile.cannedReplies || [];
    }

    const modeTxt = d.runtime.mode === 'server' ? '☁ 云端生产服务模式' : '🖥 本机';
    $('#runtimeBadgeText').textContent = `${modeTxt} · v${d.runtime.version}`;

    const k = d.kpis;
    setBadge('badge-maint', (k.urgentMaintenanceCount || 0) + (k.warningMaintenanceCount || 0));
    setBadge('badge-support', k.waitingSupportSessions || 0);
    setBadge('badge-bugs', (k.openBugs || 0) + (k.inProgressBugs || 0));
    setBadge('badge-contact', k.openContactTickets || 0);

    renderOverviewKpis(d);
    renderMaintenanceList();
    renderWebsiteSummary(d);
    renderActivityFeed(d.recentActivities || []);
  }

  function renderOverviewKpis(d) {
    const k = d.kpis;
    const r = d.runtime;
    const cards = [
      {
        label: '注册与活跃用户',
        val: `${k.activeUsers} / ${k.totalUsers}`,
        accent: false,
        foot: `今日登录 ${k.todayLogins} 次 · 微信绑 ${k.wechatBoundUsers} · Google绑 ${k.googleBoundUsers}`,
        goto: 'users'
      },
      {
        label: '累计实付营收',
        val: `¥${Number(k.totalRevenueYuan || 0).toFixed(2)}`,
        accent: true,
        foot: `今日 ¥${Number(k.todayRevenueYuan || 0).toFixed(2)} · 已付 ${k.paidOrders}/${k.totalOrders} 单 · 赠金余额 ¥${Number(k.totalGrantedBonusYuan || 0).toFixed(0)}`,
        goto: 'entitlements'
      },
      {
        label: '用户互动待办队列',
        val: `${(k.waitingSupportSessions || 0) + (k.openBugs || 0) + (k.openContactTickets || 0)} 项`,
        accent: (k.waitingSupportSessions + k.openBugs) > 0,
        foot: `实时待回 ${k.waitingSupportSessions} · 待修Bug ${k.openBugs} · 留言工单 ${k.openContactTickets}`,
        goto: k.waitingSupportSessions > 0 ? 'support' : 'bugs'
      },
      {
        label: '登录设备',
        val: `${k.totalMachines} 台`,
        accent: false,
        foot: `已激活卡密 ${k.activatedLicenses}/${k.totalLicenses} · 冻结设备 ${k.frozenMachines} 台`,
        goto: 'users'
      },
      {
        label: '安装包分发与工具策略',
        val: `${k.totalDownloads} 次下载`,
        accent: false,
        foot: `当前 v${esc(k.latestReleaseVersion)} · 免费${k.freeForeverTools}/试用${k.trialTools}/专享${k.paidOnlyTools}`,
        goto: 'website'
      },
      {
        label: '引擎运行健康与生态',
        val: `${r.memoryAllocMb} MB`,
        accent: false,
        foot: `协程 ${r.goroutines} · 运行 ${fmtUptime(r.uptimeSeconds)} · 模型插件 ${k.yingceTotalPlugins}`,
        goto: 'overview'
      }
    ];

    $('#overviewKpiGrid').innerHTML = cards.map(c => `
      <div class="kpi-card" data-clickable="1" data-goto="${esc(c.goto)}">
        <div class="kpi-head"><span>${esc(c.label)}</span><span>→</span></div>
        <div class="kpi-val ${c.accent ? 'accent' : ''}">${esc(c.val)}</div>
        <div class="kpi-foot">${esc(c.foot)}</div>
      </div>
    `).join('');
  }

  function renderMaintenanceList() {
    const d = state.dashboard;
    if (!d) return;
    const list = (d.maintenanceItems || []).filter(item =>
      state.maintFilter === 'all' ? true : item.severity === state.maintFilter
    );
    const box = $('#maintList');
    if (!list.length) {
      box.innerHTML = `<div class="empty-box">🎉 当前筛选条件下没有待维护项，系统运行状态良好！</div>`;
      return;
    }
    const sevBadge = sev => {
      if (sev === 'urgent') return '<span class="pill err">🚨 紧急待处理</span>';
      if (sev === 'warning') return '<span class="pill warn">⚠ 建议维护</span>';
      return '<span class="pill ok">✓ 运行健康</span>';
    };
    box.innerHTML = list.map(m => `
      <div class="maint-item ${esc(m.severity)}">
        <div class="maint-main">
          <div class="maint-title-row">
            ${sevBadge(m.severity)}
            <span class="maint-title">${esc(m.title)}</span>
            ${m.metricBadge ? `<span class="pill info">${esc(m.metricBadge)}</span>` : ''}
          </div>
          <div class="maint-desc">${esc(m.detail)}</div>
        </div>
        <button type="button" class="btn ${m.severity === 'urgent' ? 'btn-primary' : 'btn-ghost'} btn-sm" data-goto="${esc(m.targetTab)}">
          ${esc(m.actionLabel || '前往处理')} →
        </button>
      </div>
    `).join('');
  }

  function renderWebsiteSummary(d) {
    const w = d.website || {};
    const rows = [
      ['站点名称', w.siteName || '-'],
      ['节点区域标签', w.regionTag || '-'],
      ['对外访问地址', w.publicUrl || location.origin],
      ['当前生效公告', w.announcement || '暂无'],
      ['开放自由注册', w.allowFreeRegister ? '已开启' : '已关闭'],
      ['下载登录门控', w.requireLoginToDownload ? '需登录下载' : '免登录开放下载'],
      ['已启用收款渠道', (w.configuredPayProviders && w.configuredPayProviders.length) ? w.configuredPayProviders.join('、') : `未启用 (共 ${w.totalPayProviders || 5} 渠道)`],
      ['第三方快捷登录', `微信:${w.wechatOAuthReady ? '就绪' : '未配'} / Google:${w.googleOAuthReady ? '就绪' : '未配'}`],
      ['对外客服微信 / QQ群', `${w.supportWeChat || '-'} / ${w.officialQqGroup || '-'}`],
      ['数据存储引擎', `${w.dbDriver || 'local_store'}${w.dbFallbackActive ? ' (降级保护中)' : ''}`]
    ];
    $('#websiteSummaryKv').innerHTML = rows.map(([k, v]) =>
      `<div class="kv-row"><span>${esc(k)}</span><b>${esc(v)}</b></div>`
    ).join('');
  }

  function renderActivityFeed(items) {
    const box = $('#activityFeedList');
    if (!items.length) {
      box.innerHTML = `<div class="empty-box">暂无近期全站动态</div>`;
      return;
    }
    box.innerHTML = items.map(it => `
      <div class="feed-item">
        <div class="feed-top">
          <span>${esc(it.title)}</span>
          <span class="pill">${esc(surfaceLabel(it.surface))}</span>
        </div>
        <div class="feed-sub">${esc(it.subtitle || '')} · ${esc(fmtTime(it.createdAt))}</div>
      </div>
    `).join('');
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
      marquee: '今晚 02:00 - 02:30 进行云端服务平滑升级，期间桌面端创作不受影响。',
      content: '各位团队伙伴请注意：\n我们将于今日凌晨 02:00 - 02:30 进行云服务器性能优化与安全加固。\n• 维护期间云端充值与多人画布可能出现短暂闪断；\n• 期间客户端创作不受影响。',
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
        <span class="pill ${popup ? 'ok' : ''}">${popup ? '🖥 下次启动主动弹窗' : '🔔 仅静默收入通知中心'}</span>
        <span class="muted">发布人：站长</span>
      </div>
      <h4>📢 ${esc(title)}</h4>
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
      toast('请填写公告标题与正文详情');
      return;
    }
    const btn = $('#annPublishBtn');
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
      toast(`🎉 公告 v${res.announcement?.version || ''} 已全端发布生效！`);
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    } finally {
      btn.disabled = false;
    }
  }

  /* ═════════ 5. 网站信息、安装包分发与安全门控 (website) ═════════ */
  async function loadWebsiteAndSecurity() {
    try {
      const [ov, relRes, abRes] = await Promise.all([
        api('/api/v1/portal/admin/overview').catch(() => null),
        api('/api/v1/site-admin/releases').catch(() => ({ items: [] })),
        api('/api/v1/site-admin/antibot/config').catch(() => ({ config: null }))
      ]);
      if (ov && ov.siteConfig) {
        const sc = ov.siteConfig;
        $('#siteCfgName').value = sc.siteName || '';
        $('#siteCfgRegion').value = sc.regionTag || '';
        $('#siteCfgSubtitle').value = sc.subtitle || '';
        $('#siteCfgWinUrl').value = sc.downloadWinUrl || '';
        $('#siteCfgMacUrl').value = sc.downloadMacUrl || '';
        $('#siteFilmSources').value = sc.filmSources || '';
        $('#siteMusicSources').value = sc.musicSources || '';
        $('#siteCfgAllowReg').checked = Boolean(sc.allowFreeRegister);
        $('#siteCfgWxBind').checked = Boolean(sc.requireWeChatPhoneBind);
      }
      const releases = relRes.items || relRes.releases || [];
      $('#releaseTableBody').innerHTML = releases.length
        ? releases.map(r => `
            <tr>
              <td><b>v${esc(r.version)}</b> <span class="pill">${esc(r.channel)}</span></td>
              <td>${esc(r.fileName)} <span class="muted">(${esc(fmtBytes(r.sizeBytes))})</span></td>
              <td><code style="font-size:11px">${esc((r.sha256 || '').slice(0, 18))}…</code></td>
              <td>${esc(r.downloadCount || 0)}</td>
              <td>${r.isActive ? '<span class="pill ok">线上生效</span>' : '<span class="pill">历史归档</span>'}</td>
            </tr>
          `).join('')
        : `<tr><td colspan="5" class="muted">暂未上传托管安装包（当前自动探测本机 build/dist 安装包）</td></tr>`;

      const ab = abRes.config;
      if (ab) {
        $('#abProvider').value = ab.provider || 'builtin_challenge';
        $('#abThreshold').value = ab.autoFlagBotThreshold || 5;
        $('#abSiteKey').value = ab.siteKey || '';
        $('#abEnabled').checked = Boolean(ab.enabled);
        $('#abReg').checked = Boolean(ab.requireOnRegister);
        $('#abLogin').checked = Boolean(ab.requireOnLogin);
        $('#abSms').checked = Boolean(ab.requireOnSms);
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
          filmSources: $('#siteFilmSources').value.trim(),
          musicSources: $('#siteMusicSources').value.trim(),
          allowFreeRegister: $('#siteCfgAllowReg').checked,
          requireWeChatPhoneBind: $('#siteCfgWxBind').checked
        }
      });
      toast('网站基础配置已保存生效');
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    }
  }

  async function uploadReleasePackage() {
    const fileInput = $('#relFile');
    const f = fileInput.files && fileInput.files[0];
    if (!f) {
      toast('请先选择要上传的安装包文件');
      return;
    }
    if (!$('#relVersion').value.trim()) {
      toast('请填写发布版本号');
      return;
    }
    const fd = new FormData();
    fd.append('file', f, f.name);
    fd.append('version', $('#relVersion').value.trim());
    fd.append('channel', $('#relChannel').value);
    fd.append('releaseNotes', $('#relNotes').value.trim());
    fd.append('mandatory', String($('#relMandatory').checked));
    fd.append('requireLoginToDownload', String($('#relRequireLogin').checked));

    const btn = $('#uploadReleaseBtn');
    btn.disabled = true;
    try {
      await api('/api/v1/site-admin/releases/upload', { method: 'POST', body: fd });
      fileInput.value = '';
      toast('✅ 新版本安装包上传成功，SHA-256 指纹已生成并对外生效！');
      await Promise.all([loadWebsiteAndSecurity(), loadDashboard()]);
    } catch (e) {
      toast(e.message);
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
          requireOnSms: $('#abSms').checked,
          requireOnDownload: $('#abDownload').checked,
          blockFlaggedBots: $('#abBlockBots').checked,
          ipWhitelist: splitIps($('#abWhitelist').value),
          ipBlacklist: splitIps($('#abBlacklist').value)
        }
      });
      toast('反机器人安全策略已保存');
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
        $('#wsStatusLabel').textContent = '实时沟通通道在线';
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
            toast(`💬 新用户消息（${data.message.senderName}）：${data.message.content || '[图片]'}`);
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
          toast(`🐞 收到新 Bug 反馈：${data.report?.title || ''}`);
          loadDashboard().catch(() => {});
          if (state.tab === 'bugs') loadAdminBugs();
        } else if (data.type === 'contact.ticket_created') {
          toast(`📮 收到新「联系我们」留言：${data.ticket?.subject || ''}`);
          loadDashboard().catch(() => {});
          if (state.tab === 'contact') loadContactAndTickets();
        }
      };

      sock.onclose = () => {
        $('#wsDot').classList.remove('online');
        $('#wsStatusLabel').textContent = '实时通道重连中…';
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
      box.innerHTML = `<div class="empty-box">当前暂无用户沟通会话</div>`;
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
    $('#supActiveTitle').textContent = `${sess.displayName} ${sess.userOnline ? '🟢 在线' : ''}`;
    $('#supActiveSub').textContent = `${surfaceLabel(sess.clientSurface)} · 会员：${sess.membershipTier || '免费版'} · 会话ID：${sess.id}`;
    $('#supChatActions').classList.remove('hidden');
    $('#supResolveBtn').textContent = sess.status === 'resolved' ? '↺ 重新开启会话' : '✓ 标记已完结';

    if (!state.activeMessages.length) {
      stream.innerHTML = `<div class="empty-box">暂无消息记录，可以直接向用户发送问候</div>`;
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
      box.innerHTML = '选中会话后查看用户详情';
      return;
    }
    box.innerHTML = `
      <div class="kv-list">
        <div class="kv-row"><span>用户昵称</span><b>${esc(s.displayName)}</b></div>
        <div class="kv-row"><span>在线状态</span><b>${s.userOnline ? '🟢 实时在线' : '⚪ 离线（回复后上线可见）'}</b></div>
        <div class="kv-row"><span>账号 ID</span><b>${esc(s.userId || '未登录访客')}</b></div>
        <div class="kv-row"><span>用户名</span><b>${esc(s.username || '-')}</b></div>
        <div class="kv-row"><span>会员等级</span><b>${esc(s.membershipTier || '免费体验版')}</b></div>
        <div class="kv-row"><span>访问终端</span><b>${esc(surfaceLabel(s.clientSurface))}</b></div>
        <div class="kv-row"><span>预留联系</span><b>${esc(s.contactHint || '-')}</b></div>
        <div class="kv-row"><span>设备机器码</span><b><code>${esc(s.machineId || '-')}</code></b></div>
        <div class="kv-row"><span>来源 IP</span><b>${esc(s.lastIp || '-')}</b></div>
        <div class="kv-row"><span>发起时间</span><b>${esc(fmtTime(s.createdAt))}</b></div>
      </div>
      ${s.userId ? `<button type="button" class="btn btn-soft btn-sm btn-block" style="margin-top:14px" data-quick-grant="${esc(s.username || s.userId)}">🎁 为该用户发放积分补贴</button>` : ''}
    `;
  }

  async function sendAdminSupportReply(imageUrl = '') {
    if (!state.activeSessionId) {
      toast('请先在左侧选择一个用户会话');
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
      box.innerHTML = `<div class="empty-box">当前筛选条件下没有 Bug 反馈记录</div>`;
      return;
    }

    const sevLabel = s => ({ critical: '🚨 紧急阻断', high: '🔥 重要异常', low: '💡 功能建议', normal: '🐞 一般问题' }[s] || '🐞 一般问题');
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
            <span class="muted">提交人：${esc(b.authorName || b.authorUsername || '用户')} ${b.contactWay ? `(${esc(b.contactWay)})` : ''} · ${esc(surfaceLabel(b.clientSurface))} · ${esc(fmtTime(b.createdAt))}</span>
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
            <input class="input input-sm" id="bugRp_${esc(b.id)}" value="${esc(b.adminReply || '')}" placeholder="填写修复说明或处理进度，发送后用户客户端与网页将收到回执提醒…" />
            <button type="button" class="btn btn-primary btn-sm" data-bug-reply="${esc(b.id)}">发送修复回执</button>
          </div>
        </div>
      `;
    }).join('');
  }

  /* ═════════ 8. 联系我们配置与留言工单 (contact) ═════════ */
  async function loadContactAndTickets() {
    try {
      const [cfgRes, tktRes] = await Promise.all([
        api('/api/v1/webmaster/contact/config'),
        api(`/api/v1/webmaster/contact/tickets?status=${encodeURIComponent(state.ticketFilter)}`)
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
      toast('✅ 「联系我们」对外名片与在线客服话术已全端同步！');
      loadDashboard().catch(() => {});
    } catch (e) {
      toast(e.message);
    }
  }

  function renderContactTickets() {
    const box = $('#contactTicketList');
    if (!state.tickets.length) {
      box.innerHTML = `<div class="empty-box">暂无「联系我们」留言工单</div>`;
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
          <input class="input input-sm" id="tktRp_${esc(t.id)}" value="${esc(t.adminReply || '')}" placeholder="填写跟进结果或回复，用户可在联系我们页面查看…" />
          <button type="button" class="btn btn-primary btn-sm" data-tkt-reply="${esc(t.id)}">保存回复</button>
        </div>
      </div>
    `).join('');
  }

  /* ═════════ 9. 工具策略与套餐赠金 (entitlements) ═════════ */
  async function loadEntitlementsAndBilling() {
    try {
      const [entRes, catRes] = await Promise.all([
        api('/api/v1/admin/entitlement/rules'),
        api('/api/v1/portal/admin/membership/catalog')
      ]);
      state.entRules = entRes.rules || [];
      state.entDraft = {};
      renderEntitlementRules();

      const cat = catRes.catalog || catRes;
      $('#welcomePoints').value = cat.welcomePoints ?? 100;
      $('#welcomeBonusYuan').value = ((cat.welcomeBonusFen || 0) / 100);
      state.billingProducts = cat.products || [];
      renderBillingCatalog();
    } catch (e) {
      toast(e.message);
    }
  }

  function getFilteredEntRules() {
    const kw = $('#entSearchInput').value.trim().toLowerCase();
    const tf = $('#entTierSelect').value;
    return state.entRules.filter(r => {
      const cur = Object.assign({}, r, state.entDraft[r.featureId] || {});
      if (tf === 'standalone' && !cur.standaloneDownloadEnabled) return false;
      if (tf !== 'all' && tf !== 'standalone' && cur.unlockTier !== tf) return false;
      if (!kw) return true;
      return `${cur.featureName || ''} ${cur.featureId} ${cur.groupName || ''}`.toLowerCase().includes(kw);
    });
  }

  function renderEntitlementRules() {
    const rows = getFilteredEntRules();
    const dirtyCount = Object.keys(state.entDraft).length;
    $('#entDirtySummary').textContent = dirtyCount > 0 ? `已修改 ${dirtyCount} 项（请点击保存）` : `共 ${rows.length} 项`;
    $('#entRulesBody').innerHTML = rows.map(r => {
      const cur = Object.assign({}, r, state.entDraft[r.featureId] || {});
      return `
        <tr>
          <td><b>${esc(cur.featureName || cur.featureId)}</b><div class="muted"><code>${esc(cur.featureId)}</code></div></td>
          <td>${esc(cur.groupName || '-')}</td>
          <td>
            <select class="input input-sm" data-ent-tier="${esc(r.featureId)}">
              <option value="free_forever" ${cur.unlockTier === 'free_forever' ? 'selected' : ''}>🟢 永久免费</option>
              <option value="trial_then_paid" ${cur.unlockTier === 'trial_then_paid' ? 'selected' : ''}>🟡 试后付费</option>
              <option value="paid_only" ${cur.unlockTier === 'paid_only' ? 'selected' : ''}>🔴 付费专享</option>
            </select>
          </td>
          <td><input type="checkbox" data-ent-dl="${esc(r.featureId)}" ${cur.standaloneDownloadEnabled ? 'checked' : ''} /> 允许单品下载</td>
          <td><input type="checkbox" data-ent-cloud="${esc(r.featureId)}" ${cur.cloudCoreProtected ? 'checked' : ''} /> 核心云验签</td>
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
        standaloneDownloadEnabled: patch.standaloneDownloadEnabled !== undefined ? patch.standaloneDownloadEnabled : Boolean(orig.standaloneDownloadEnabled),
        cloudCoreProtected: patch.cloudCoreProtected !== undefined ? patch.cloudCoreProtected : Boolean(orig.cloudCoreProtected)
      };
    });
    if (!updates.length) {
      toast('当前没有未保存的工具策略变更');
      return;
    }
    try {
      await api('/api/v1/admin/entitlement/rules/batch', { method: 'PUT', json: { rules: updates } });
      toast(`✅ 已同步更新 ${updates.length} 项工具收费策略！`);
      await loadEntitlementsAndBilling();
    } catch (e) {
      toast(e.message);
    }
  }

  function renderBillingCatalog() {
    $('#billingCatalogBody').innerHTML = state.billingProducts.map((p, idx) => `
      <tr>
        <td><b>${esc(p.name)}</b><div class="muted"><code>${esc(p.id)}</code></div></td>
        <td><input class="input input-sm" type="number" min="0.01" step="0.01" data-bp-idx="${idx}" data-bp-f="price" value="${esc(((p.amountFen || 0) / 100).toFixed(2))}" style="width:92px" /></td>
        <td><input class="input input-sm" type="number" min="0" data-bp-idx="${idx}" data-bp-f="pts" value="${esc(p.basePoints ?? p.points ?? 0)}" style="width:88px" /></td>
        <td><input class="input input-sm" type="number" min="0" data-bp-idx="${idx}" data-bp-f="bpts" value="${esc(p.bonusPoints || 0)}" style="width:88px" /></td>
        <td><input class="input input-sm" type="number" min="0" step="1" data-bp-idx="${idx}" data-bp-f="byuan" value="${esc(((p.bonusFen || 0) / 100))}" style="width:88px" /></td>
        <td><input class="input input-sm" data-bp-idx="${idx}" data-bp-f="badge" value="${esc(p.badge || '')}" style="width:105px" /></td>
        <td><input type="checkbox" data-bp-idx="${idx}" data-bp-f="enabled" ${p.enabled !== false ? 'checked' : ''} /></td>
      </tr>
    `).join('');
  }

  async function saveBillingCatalog() {
    const products = state.billingProducts.map((orig, idx) => {
      const getVal = f => $(`[data-bp-idx="${idx}"][data-bp-f="${f}"]`);
      const priceYuan = Number(getVal('price')?.value || 0);
      const byuan = Number(getVal('byuan')?.value || 0);
      return Object.assign({}, orig, {
        amountFen: Math.round(priceYuan * 100),
        basePoints: Math.round(Number(getVal('pts')?.value || 0)),
        bonusPoints: Math.round(Number(getVal('bpts')?.value || 0)),
        bonusFen: Math.round(byuan * 100),
        badge: (getVal('badge')?.value || '').trim(),
        enabled: Boolean(getVal('enabled')?.checked)
      });
    });
    try {
      await api('/api/v1/portal/admin/membership/catalog', {
        method: 'PUT',
        json: {
          welcomePoints: Math.round(Number($('#welcomePoints').value || 0)),
          welcomeBonusFen: Math.round(Number($('#welcomeBonusYuan').value || 0) * 100),
          products
        }
      });
      toast('✅ 会员套餐定价与充值赠金已全端同步生效！');
      await loadEntitlementsAndBilling();
    } catch (e) {
      toast(e.message);
    }
  }

  /* ═════════ 10. 支付渠道与第三方快捷登录 (payments) ═════════ */
  async function loadPaymentsAndOAuth() {
    try {
      const [payRes, oauthRes] = await Promise.all([
        api('/api/v1/admin/payment/providers'),
        api('/api/v1/portal/admin/oauth-config')
      ]);
      state.payProviders = payRes.providers || [];
      $('#sandboxSwitch').checked = Boolean(payRes.sandboxEnabled);
      $('#payNotifyPrefix').textContent = (payRes.notifyBaseUrl || (location.origin + '/api/v1/payment/notify')) + '/{provider}';
      renderPaymentProviders();

      const wx = oauthRes.wechat || {};
      $('#wxEnableChk').checked = Boolean(wx.enabled);
      $('#wxAppIdInput').value = wx.appId || '';
      $('#wxSecretInput').value = '';
      $('#wxRedirectInput').value = wx.redirectUri || '';
      $('#wxEffRedirect').textContent = wx.effectiveRedirectUri || '-';
      $('#wxMockChk').checked = Boolean(wx.devMock);
      $('#wxReadyBadge').textContent = wx.ready ? '已就绪' : '待配置';
      $('#wxReadyBadge').className = 'pill ' + (wx.ready ? 'ok' : 'warn');

      const gg = oauthRes.google || {};
      $('#ggEnableChk').checked = Boolean(gg.enabled);
      $('#ggClientIdInput').value = gg.clientId || '';
      $('#ggSecretInput').value = '';
      $('#ggRedirectInput').value = gg.redirectUri || '';
      $('#ggEffRedirect').textContent = gg.effectiveRedirectUri || '-';
      $('#ggReadyBadge').textContent = gg.ready ? '已就绪' : '待配置';
      $('#ggReadyBadge').className = 'pill ' + (gg.ready ? 'ok' : 'warn');
    } catch (e) {
      toast(e.message);
    }
  }

  function renderPaymentProviders() {
    $('#paymentProvidersCards').innerHTML = state.payProviders.map(p => {
      const fieldsHtml = (p.fields || []).map(f => {
        const masked = (p.maskedValues && p.maskedValues[f.key]) || '';
        const hasSec = p.hasSecrets && p.hasSecrets[f.key];
        return `
          <div class="field">
            <label>${esc(f.label)} ${hasSec ? '<span class="pill ok">已加密保存</span>' : ''}</label>
            <input class="input input-sm" type="${f.secret ? 'password' : 'text'}"
              data-prov="${esc(p.id)}" data-pkey="${esc(f.key)}"
              value="${f.secret ? '' : esc(masked)}"
              placeholder="${esc(f.secret && hasSec ? '留空保留已加密密钥，输入新值则覆盖' : (f.placeholder || ''))}" />
          </div>
        `;
      }).join('');
      return `
        <div class="item-card">
          <div class="item-head">
            <strong>${esc(p.name)}</strong>
            <span class="pill ${p.configured && p.enabled ? 'ok' : ''}">${p.configured && p.enabled ? '已启用收款' : '未启用'}</span>
          </div>
          <label class="check-pill" style="margin-bottom:10px">
            <input type="checkbox" id="provEn_${esc(p.id)}" ${p.enabled ? 'checked' : ''} /> 在收银台启用该支付渠道
          </label>
          ${fieldsHtml}
          <button type="button" class="btn btn-primary btn-sm" data-save-prov="${esc(p.id)}">AES-256 加密保存 ${esc(p.name)}</button>
        </div>
      `;
    }).join('');
  }

  /* ═════════ 11. 用户、登录设备与风控审计 (users) ═════════ */
  async function loadUsersLicensesAudit() {
    try {
      const [uRes, licRes, lgRes] = await Promise.all([
        api('/api/v1/admin/users'),
        api('/api/v1/admin/licenses/list'),
        api('/api/v1/site-admin/login-logs?page=1&pageSize=25')
      ]);
      state.users = uRes.users || [];
      state.machines = licRes.machines || [];
      state.loginLogs = lgRes.items || [];
      renderUsersTable();
      renderMachinesTable();
      renderLoginLogsTable();
    } catch (e) {
      toast(e.message);
    }
  }

  function renderUsersTable() {
    const kw = $('#userSearchInput').value.trim().toLowerCase();
    const list = state.users.filter(u => !kw || `${u.username} ${u.displayName || ''} ${u.id}`.toLowerCase().includes(kw));
    $('#adminUsersBody').innerHTML = list.map(u => `
      <tr>
        <td><b>${esc(u.displayName || u.username)}</b><div class="muted">@${esc(u.username)} · <code>${esc(u.id)}</code></div></td>
        <td><span class="pill ${u.role === 'admin' ? 'info' : ''}">${esc(u.role)}</span></td>
        <td><span class="pill ${u.status === 'active' ? 'ok' : 'err'}">${esc(u.status)}</span></td>
        <td>
          <div class="row-inline">
            <button type="button" class="btn btn-ghost btn-xs" data-u-role="${esc(u.id)}" data-cur-role="${esc(u.role)}">${u.role === 'admin' ? '设为成员' : '设为站长'}</button>
            <button type="button" class="btn btn-soft btn-xs" data-u-act="revoke" data-uid="${esc(u.id)}">踢下线</button>
            ${u.status === 'active'
              ? `<button type="button" class="btn btn-danger btn-xs" data-u-act="disable" data-uid="${esc(u.id)}">封禁</button>`
              : `<button type="button" class="btn btn-primary btn-xs" data-u-act="restore" data-uid="${esc(u.id)}">解封</button>`}
          </div>
        </td>
      </tr>
    `).join('');
  }

  function renderMachinesTable() {
    $('#machinesBody').innerHTML = state.machines.length
      ? state.machines.map(m => `
          <tr>
            <td><code>${esc(m.machineId)}</code><div class="muted">${esc(m.osInfo || '')}</div></td>
            <td><span class="pill ${m.status === 'frozen' ? 'err' : 'ok'}">${esc(m.status)}</span> · 剩余试用 ${esc(m.freeRemaining)}/${esc(m.freeTotal)}</td>
            <td>${esc(m.boundLicenseCode || '未绑卡密')}<div class="muted">IP: ${esc(m.lastIp || '-')}</div></td>
            <td>
              <div class="row-inline">
                ${m.status === 'frozen'
                  ? `<button type="button" class="btn btn-primary btn-xs" data-m-act="unfreeze" data-mid="${esc(m.machineId)}">解冻</button>`
                  : `<button type="button" class="btn btn-danger btn-xs" data-m-act="freeze" data-mid="${esc(m.machineId)}">冻结</button>`}
                ${m.boundLicenseCode ? `<button type="button" class="btn btn-ghost btn-xs" data-m-act="unbind" data-mid="${esc(m.machineId)}">解绑换机</button>` : ''}
              </div>
            </td>
          </tr>
        `).join('')
      : `<tr><td colspan="4" class="muted">暂无已上报的硬件设备</td></tr>`;
  }

  function renderLoginLogsTable() {
    $('#loginLogsBody').innerHTML = state.loginLogs.length
      ? state.loginLogs.map(l => `
          <tr>
            <td class="muted">${esc(fmtTime(l.createdAt))}</td>
            <td><b>${esc(l.username || l.userId || '-')}</b></td>
            <td>${esc(surfaceLabel(l.clientSurface))} · ${esc(l.method)}</td>
            <td>${esc(l.ip)}<div class="muted"><code>${esc(l.machineId || '')}</code></div></td>
            <td>${l.success ? '<span class="pill ok">成功</span>' : `<span class="pill err" title="${esc(l.failureReason || '')}">失败</span>`}</td>
          </tr>
        `).join('')
      : `<tr><td colspan="5" class="muted">暂无登录审计记录</td></tr>`;
  }

  /* ═════════ 12. 全局事件绑定与初始化 ═════════ */
  function bindEvents() {
    $('#gateLoginBtn').addEventListener('click', doGateLogin);
    $('#gatePassword').addEventListener('keydown', e => { if (e.key === 'Enter') doGateLogin(); });

    $('#mainNav').addEventListener('click', e => {
      const btn = e.target.closest('.nav-item');
      if (btn && btn.dataset.tab) switchTab(btn.dataset.tab);
    });

    $('#mobileMenuBtn').addEventListener('click', () => $('#sidebar').classList.toggle('open'));
    $('#quickWriteAnnBtn').addEventListener('click', () => switchTab('announcements'));
    $('#themeToggleBtn').addEventListener('click', () => applyTheme(state.theme === 'night' ? 'day' : 'night'));
    $('#refreshAllBtn').addEventListener('click', () => {
      loadDashboard().then(() => toast('实时数据已刷新')).catch(e => toast(e.message));
      switchTab(state.tab);
    });
    $('#switchServerBtn').addEventListener('click', () => showAuthGate('可切换远程云服务器地址或切换管理员账号'));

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
        switchTab('entitlements');
        setTimeout(() => {
          $('#grantTargetUser').value = u;
          $('#grantTargetUser').focus();
        }, 120);
        return;
      }

      // Bug reply
      const bugReplyBtn = e.target.closest('[data-bug-reply]');
      if (bugReplyBtn) {
        const id = bugReplyBtn.dataset.bugReply;
        const st = $(`#bugSt_${CSS.escape(id)}`)?.value || 'fixed';
        const reply = $(`#bugRp_${CSS.escape(id)}`)?.value.trim() || '';
        if (!reply) { toast('请填写修复回执说明'); return; }
        try {
          await api('/api/v1/webmaster/bugs', { json: { reportId: id, status: st, reply } });
          toast('✅ 已发送管理员修复回执，提交人将自动收到提醒！');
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
        if (!reply) { toast('请填写跟进回复内容'); return; }
        try {
          await api('/api/v1/webmaster/contact/tickets', { json: { ticketId: id, status: st, reply } });
          toast('✅ 留言工单回复已保存');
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

      // Save payment provider
      const saveProvBtn = e.target.closest('[data-save-prov]');
      if (saveProvBtn) {
        const pid = saveProvBtn.dataset.saveProv;
        const enabled = Boolean($(`#provEn_${CSS.escape(pid)}`)?.checked);
        const config = {};
        $$(`[data-prov="${CSS.escape(pid)}"]`).forEach(inp => {
          const val = inp.value.trim();
          if (val !== '') config[inp.dataset.pkey] = val;
        });
        try {
          await api('/api/v1/admin/payment/providers/save', { json: { providerId: pid, enabled, config } });
          toast(`✅ 支付渠道 ${pid} 配置已加密保存`);
          loadPaymentsAndOAuth();
          loadDashboard().catch(() => {});
        } catch (err) { toast(err.message); }
        return;
      }

      // User role & revoke/ban
      const uRoleBtn = e.target.closest('[data-u-role]');
      if (uRoleBtn) {
        const uid = uRoleBtn.dataset.uRole;
        const nextRole = uRoleBtn.dataset.curRole === 'admin' ? 'member' : 'admin';
        try {
          await api('/api/v1/admin/users/role', { json: { userId: uid, role: nextRole } });
          toast('角色权限已更新');
          loadUsersLicensesAudit();
        } catch (err) { toast(err.message); }
        return;
      }

      const uActBtn = e.target.closest('[data-u-act]');
      if (uActBtn) {
        const uid = uActBtn.dataset.uid;
        const action = uActBtn.dataset.uAct;
        try {
          await api('/api/v1/admin/users/revoke', { json: { userId: uid, action, reason: '站长后台管控操作' } });
          toast('账号管控操作已生效');
          loadUsersLicensesAudit();
        } catch (err) { toast(err.message); }
        return;
      }

      // Machine freeze/unbind
      const mActBtn = e.target.closest('[data-m-act]');
      if (mActBtn) {
        const mid = mActBtn.dataset.mid;
        const act = mActBtn.dataset.mAct;
        try {
          if (act === 'unbind') {
            await api('/api/v1/admin/licenses/unbind', { json: { machineId: mid } });
          } else {
            await api('/api/v1/admin/machines/quota', { json: { machineId: mid, action: act } });
          }
          toast('设备操作已生效');
          loadUsersLicensesAudit();
        } catch (err) { toast(err.message); }
      }
    });

    // Maintenance filter seg
    $('#maintFilterSeg').addEventListener('click', e => {
      const b = e.target.closest('[data-mf]');
      if (!b) return;
      state.maintFilter = b.dataset.mf;
      $$('#maintFilterSeg button').forEach(x => x.classList.toggle('active', x === b));
      renderMaintenanceList();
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
        state.entDraft[fid] = Object.assign({}, state.entDraft[fid] || {}, { standaloneDownloadEnabled: dlChk.checked });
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
      if (!confirm('确认将全部 45 项工具收费策略恢复为官方默认配置吗？')) return;
      try {
        await api('/api/v1/admin/entitlement/rules/reset', { method: 'POST', json: {} });
        toast('已恢复默认策略');
        loadEntitlementsAndBilling();
      } catch (err) { toast(err.message); }
    });
    $('#saveBillingBtn').addEventListener('click', saveBillingCatalog);
    $('#submitGrantBtn').addEventListener('click', async () => {
      const target = $('#grantTargetUser').value.trim();
      if (!target) { toast('请填写目标用户 ID 或用户名'); return; }
      try {
        await api('/api/v1/portal/admin/membership/grant', {
          json: {
            targetUser: target,
            points: Math.round(Number($('#grantPoints').value || 0)),
            bonusFen: Math.round(Number($('#grantBonus').value || 0) * 100),
            note: $('#grantNote').value.trim() || '站长后台发放补贴'
          }
        });
        toast('✅ 积分与赠金已实时充入用户统一账单！');
      } catch (err) { toast(err.message); }
    });

    // Payments & OAuth
    $('#sandboxSwitch').addEventListener('change', async e => {
      try {
        await api('/api/v1/admin/payment/sandbox', { json: { sandboxEnabled: e.target.checked } });
        toast('沙盒支付开关已更新');
        loadDashboard().catch(() => {});
      } catch (err) { toast(err.message); }
    });
    $('#saveWxOAuthBtn').addEventListener('click', async () => {
      const payload = {
        wechatEnabled: $('#wxEnableChk').checked,
        wechatAppId: $('#wxAppIdInput').value.trim(),
        wechatRedirectUri: $('#wxRedirectInput').value.trim(),
        wechatDevMock: $('#wxMockChk').checked
      };
      const sec = $('#wxSecretInput').value.trim();
      if (sec) payload.wechatAppSecret = sec;
      try {
        await api('/api/v1/portal/admin/oauth-config', { method: 'PUT', json: payload });
        toast('✅ 微信扫码登录配置已加密保存');
        loadPaymentsAndOAuth();
      } catch (err) { toast(err.message); }
    });
    $('#saveGgOAuthBtn').addEventListener('click', async () => {
      const payload = {
        googleEnabled: $('#ggEnableChk').checked,
        googleClientId: $('#ggClientIdInput').value.trim(),
        googleRedirectUri: $('#ggRedirectInput').value.trim()
      };
      const sec = $('#ggSecretInput').value.trim();
      if (sec) payload.googleClientSecret = sec;
      try {
        await api('/api/v1/portal/admin/oauth-config', { method: 'PUT', json: payload });
        toast('✅ Google 邮箱一键登录配置已加密保存');
        loadPaymentsAndOAuth();
      } catch (err) { toast(err.message); }
    });

    // Users & Licenses
    $('#userSearchInput').addEventListener('input', renderUsersTable);
    $('#genLicensesBtn').addEventListener('click', async () => {
      try {
        const res = await api('/api/v1/admin/licenses/generate', {
          json: {
            planType: $('#licPlanSelect').value,
            count: Math.max(1, Number($('#licCountInput').value || 5)),
            grantPoints: Math.max(0, Number($('#licPointsInput').value || 0)),
            note: $('#licNoteInput').value.trim()
          }
        });
        const codes = (res.licenses || []).map(x => x.code || x).join('\n');
        const out = $('#genLicensesOutput');
        out.textContent = codes || '生成成功';
        out.classList.remove('hidden');
        toast('已生成新激活码');
        loadUsersLicensesAudit();
      } catch (err) { toast(err.message); }
    });

    // AI Gateway & Yingce & Voice Service & Scene Pricing
    const probeYcBtn = $('#probeYcChannelBtn');
    if (probeYcBtn) {
      probeYcBtn.addEventListener('click', async () => {
        try {
          const providerId = $('#ycProviderSelect').value;
          const baseUrl = $('#ycBaseUrl').value.trim();
          const apiKey = $('#ycApiKey').value.trim();
          const secretKey = $('#ycSecretKey').value.trim();
          const model = $('#ycDefaultModel').value.trim();
          const res = await api('/api/v1/yingce/channels/probe', {
            json: { providerId, baseUrl, apiKey, secretKey, credentials: { apiKey, secretKey }, model }
          });
          const p = (res && (res.result || res.probe)) || res || {};
          toast(p.connected ? '✅ 影策算力渠道连通验证通过' : '⚠️ 测连未通过：' + ((p.diagnostic && p.diagnostic.actionableHint) || '请检查地址与密钥'));
        } catch (err) { toast('测连失败：' + err.message); }
      });
    }
    const saveYcBtn = $('#saveYcChannelBtn');
    if (saveYcBtn) {
      saveYcBtn.addEventListener('click', async () => {
        try {
          const providerId = $('#ycProviderSelect').value;
          if (!providerId) { toast('请选择协议插件 Provider'); return; }
          const apiKey = $('#ycApiKey').value.trim();
          const secretKey = $('#ycSecretKey').value.trim();
          await api('/api/v1/yingce/channels', {
            json: {
              scope: 'system',
              providerId,
              name: $('#ycChannelName').value.trim() || providerId,
              baseUrl: $('#ycBaseUrl').value.trim(),
              defaultModel: $('#ycDefaultModel').value.trim(),
              executionMode: 'upstream',
              enabled: true,
              credentials: secretKey ? { apiKey, secretKey } : { apiKey }
            }
          });
          $('#ycChannelName').value = '';
          $('#ycApiKey').value = '';
          $('#ycSecretKey').value = '';
          toast('✅ 影策官方算力渠道已加密保存');
          loadAiGatewayAdmin();
        } catch (err) { toast(err.message); }
      });
    }
    const ycBody = $('#ycChannelsBody');
    if (ycBody) {
      ycBody.addEventListener('click', async e => {
        const delBtn = e.target.closest('[data-yc-del]');
        if (delBtn) {
          const cid = delBtn.dataset.ycDel;
          if (!confirm('确认删除该影策算力渠道吗？')) return;
          try {
            await api('/api/v1/yingce/channels/delete', { json: { channelId: cid } });
            toast('已删除算力渠道');
            loadAiGatewayAdmin();
          } catch (err) { toast(err.message); }
        }
        const prbBtn = e.target.closest('[data-yc-probe]');
        if (prbBtn) {
          try {
            const res = await api('/api/v1/yingce/channels/probe', { json: { channelId: prbBtn.dataset.ycProbe } });
            const p = (res && (res.result || res.probe)) || res || {};
            toast(p.connected ? '✅ 渠道连通正常' : '⚠️ 渠道探测未通过');
          } catch (err) { toast(err.message); }
        }
      });
    }
    const probeAiBtn = $('#probeAiGwBtn');
    if (probeAiBtn) {
      probeAiBtn.addEventListener('click', async () => {
        const box = $('#gwProbeNotice');
        try {
          const payload = {
            brainMode: $('#gwBrainMode').value,
            provider: $('#gwLlmProvider').value,
            baseUrl: $('#gwLlmBaseUrl').value.trim(),
            model: $('#gwLlmModel').value.trim(),
            apiKey: $('#gwLlmApiKey').value.trim() || undefined
          };
          let res;
          try {
            res = await api('/api/v1/admin/ai-gateway/probe', { json: payload });
          } catch (_) {
            res = await api('/api/v1/pet-agent/config/test-llm', { json: payload });
          }
          const ok = Boolean(res && (res.ok || res.connected));
          if (box) {
            box.textContent = ok
              ? `✅ 连通成功：${res.provider || payload.provider} · ${res.model || payload.model} (${res.latencyMs || 0}ms)`
              : `⚠️ 测连未通过：${res.error || res.replyPreview || '请检查链接与密钥'}`;
            box.classList.remove('hidden');
          }
          toast(ok ? '✅ AI 接口测连通过' : '⚠️ AI 接口测连未通过');
        } catch (err) {
          if (box) { box.textContent = '❌ ' + err.message; box.classList.remove('hidden'); }
          toast(err.message);
        }
      });
    }
    const saveAiBtn = $('#saveAiGwBtn');
    if (saveAiBtn) {
      saveAiBtn.addEventListener('click', async () => {
        const payload = {
          brainMode: $('#gwBrainMode').value,
          llmProvider: $('#gwLlmProvider').value,
          llmBaseUrl: $('#gwLlmBaseUrl').value.trim(),
          llmModel: $('#gwLlmModel').value.trim(),
          asrEngine: $('#gwAsrEngine').value,
          asrBaseUrl: $('#gwAsrBaseUrl').value.trim(),
          asrModel: $('#gwAsrModel').value.trim(),
          ttsEngine: $('#gwTtsEngine').value,
          ttsBaseUrl: $('#gwTtsBaseUrl').value.trim(),
          ttsModel: $('#gwTtsModel').value.trim(),
          ttsVoice: $('#gwTtsVoice').value.trim()
        };
        if ($('#gwLlmApiKey').value.trim()) payload.llmApiKey = $('#gwLlmApiKey').value.trim();
        if ($('#gwAsrApiKey').value.trim()) payload.asrApiKey = $('#gwAsrApiKey').value.trim();
        if ($('#gwTtsApiKey').value.trim()) payload.ttsApiKey = $('#gwTtsApiKey').value.trim();
        try {
          try {
            await api('/api/v1/admin/ai-gateway/config', { method: 'PUT', json: payload });
          } catch (_) {
            await api('/api/v1/pet-agent/config', { method: 'POST', json: payload });
          }
          $('#gwLlmApiKey').value = '';
          $('#gwAsrApiKey').value = '';
          $('#gwTtsApiKey').value = '';
          toast('✅ 花花 AI 桌宠接口与语音服务挂载配置已加密保存');
          loadAiGatewayAdmin();
        } catch (err) { toast(err.message); }
      });
    }
    const saveSpBtn = $('#saveScenePricingBtn');
    if (saveSpBtn) {
      saveSpBtn.addEventListener('click', async () => {
        const rows = $$('#scenePricingBody tr[data-scene]');
        const pricing = {};
        const items = rows.map(tr => {
          const enabled = Boolean($('[data-sp-en]', tr).checked);
          const rawPts = Math.max(0, Math.round(Number($('[data-sp-pts]', tr).value || 0)));
          const points = enabled ? rawPts : 0;
          pricing[tr.dataset.scene] = points;
          return {
            scene: tr.dataset.scene,
            label: tr.dataset.label,
            unit: tr.dataset.unit || '每次操作',
            points,
            enabled
          };
        });
        try {
          await api('/api/v1/admin/membership/scene-pricing', { method: 'PUT', json: { items, pricing } });
          toast('✅ 各操作消耗积分额度已保存并全站实时生效');
          loadAiGatewayAdmin();
        } catch (err) { toast(err.message); }
      });
    }

    // Lightbox close
    // Huahua Canvas API Nodes & Multi-Rule Pricing
    $('#cvBillingMode')?.addEventListener('change', e => {
      $('#cvFlatRatesBox')?.classList.toggle('hidden', e.target.value !== 'flat_per_node');
    });
    $('#canvasNodesMatrixBody')?.addEventListener('change', e => {
      const chk = e.target.closest('[data-cv-kind]');
      if (!chk) return;
      state.canvasEnabledKindsDraft[chk.dataset.cvKind] = chk.checked;
    });
    $('#canvasPricingRulesBody')?.addEventListener('input', e => {
      const baseIn = e.target.closest('[data-cv-base]');
      if (baseIn) {
        const mid = baseIn.dataset.cvBase;
        const hit = state.canvasRulesDraft.find(r => r.modelId === mid);
        if (hit) hit.basePoints = Math.max(0, Number(baseIn.value || 0));
      }
      const resIn = e.target.closest('[data-cv-res]');
      if (resIn) {
        const mid = resIn.dataset.cvRes;
        const rk = resIn.dataset.cvResKey || '1080p';
        const hit = state.canvasRulesDraft.find(r => r.modelId === mid);
        if (hit) {
          hit.resMultipliers = Object.assign({}, hit.resMultipliers || {}, { [rk]: Math.max(0.5, Number(resIn.value || 1)) });
        }
      }
      const modeIn = e.target.closest('[data-cv-mode]');
      if (modeIn) {
        const mid = modeIn.dataset.cvMode;
        const mk = modeIn.dataset.cvModeKey || 'flf_control';
        const hit = state.canvasRulesDraft.find(r => r.modelId === mid);
        if (hit) {
          hit.modeSurcharges = Object.assign({}, hit.modeSurcharges || {}, { [mk]: Math.max(0, Number(modeIn.value || 0)) });
        }
      }
      const audIn = e.target.closest('[data-cv-audio]');
      if (audIn) {
        const mid = audIn.dataset.cvAudio;
        const hit = state.canvasRulesDraft.find(r => r.modelId === mid);
        if (hit) hit.audioSyncPoints = Math.max(0, Number(audIn.value || 0));
      }
    });
    $('#cvAddModelRuleBtn')?.addEventListener('click', () => {
      const mid = ($('#cvNewModelId')?.value || '').trim();
      const lbl = ($('#cvNewModelLabel')?.value || '').trim() || mid;
      const cap = $('#cvNewModelCap')?.value || 'video';
      const pts = Math.max(0, Number($('#cvNewModelPts')?.value || 10));
      if (!mid) { toast('请填写模型 ID'); return; }
      if (state.canvasRulesDraft.some(r => String(r.modelId).toLowerCase() === mid.toLowerCase())) {
        toast('该模型已在规则表中，请直接修改对应行');
        return;
      }
      state.canvasRulesDraft.unshift({
        modelId: mid,
        label: lbl,
        capability: cap,
        enabled: true,
        basePoints: pts,
        baseDurationSec: cap === 'video' ? 5 : 0,
        unitLabel: cap === 'video' ? '5秒 / 720P' : cap === 'image' ? '张 / 1K' : cap === 'audio' ? '120字' : '次',
        resMultipliers: cap === 'video' ? { '720p': 1, '1080p': 1.6, '2k': 2.2 } : cap === 'image' ? { '1k': 1, '2k': 1.5, '4k': 2.5 } : {},
        modeSurcharges: cap === 'video' ? { t2v: 0, i2v_first: 2, flf_control: 4 } : cap === 'image' ? { txt2img: 0, character_sheet: 2 } : { standard: 0, storyboard_split: 2 },
        audioSyncPoints: cap === 'video' ? 5 : 0
      });
      $('#cvNewModelId').value = '';
      $('#cvNewModelLabel').value = '';
      renderCanvasPricingTable();
      toast('已添加模型规则，点击右上角「保存计费模式与全部积分规则」生效');
    });
    $('#cvSavePricingBtn')?.addEventListener('click', () => saveCanvasPricingAdmin(false));
    $('#cvResetPricingBtn')?.addEventListener('click', () => {
      if (!confirm('确认将画布计费模式与全部模型积分规则恢复为预设值吗？')) return;
      saveCanvasPricingAdmin(true);
    });
    $('#cvAddChannelBtn')?.addEventListener('click', async () => {
      const providerId = $('#cvChProvider')?.value || '';
      const name = ($('#cvChName')?.value || '').trim();
      const baseUrl = ($('#cvChBaseUrl')?.value || '').trim();
      const apiKey = ($('#cvChApiKey')?.value || '').trim();
      const modelsRaw = ($('#cvChModels')?.value || '').trim();
      const rateMultiplier = Math.max(0.1, Number($('#cvChRate')?.value || 1));
      if (!providerId || !baseUrl || !apiKey) {
        toast('请选择协议插件并填写上游 BaseURL 与 API Key');
        return;
      }
      const models = modelsRaw.split(/[,;\n，]+/).map(s => s.trim()).filter(Boolean);
      try {
        await api('/api/v1/portal/admin/yingce/channels', {
          json: {
            scope: 'system',
            providerId,
            name,
            baseUrl,
            defaultModel: models[0] || '',
            models,
            rateMultiplier,
            executionMode: 'upstream',
            enabled: true,
            credentials: { apiKey }
          }
        });
        $('#cvChName').value = '';
        $('#cvChApiKey').value = '';
        $('#cvChModels').value = '';
        toast('✅ API 渠道已加密接入，对应画布节点已实时点亮！');
        loadCanvasAdmin();
      } catch (err) { toast(err.message); }
    });
    $('#canvasChannelsBody')?.addEventListener('click', async e => {
      const probeBtn = e.target.closest('[data-cv-probe]');
      if (probeBtn) {
        try {
          const res = await api('/api/v1/portal/admin/yingce/channels/probe', { json: { channelId: probeBtn.dataset.cvProbe } });
          toast(res.connected ? `✅ API 连通正常 (${res.latencyMs || 0}ms)` : '⚠ 探测未通过，请检查 BaseURL 或密钥');
          loadCanvasAdmin();
        } catch (err) { toast(err.message); }
        return;
      }
      const toggleBtn = e.target.closest('[data-cv-toggle]');
      if (toggleBtn) {
        const next = toggleBtn.dataset.cvNext === '1';
        try {
          await api('/api/v1/portal/admin/yingce/channels/toggle', { json: { channelId: toggleBtn.dataset.cvToggle, enabled: next } });
          toast(next ? '已启用该 API 渠道' : '已停用该 API 渠道，对应节点已回退连接前状态');
          loadCanvasAdmin();
        } catch (err) { toast(err.message); }
        return;
      }
      const delBtn = e.target.closest('[data-cv-del]');
      if (delBtn) {
        if (!confirm('确认删除该 API 渠道配置吗？')) return;
        try {
          await api('/api/v1/portal/admin/yingce/channels/delete', { json: { channelId: delBtn.dataset.cvDel } });
          toast('已删除 API 渠道');
          loadCanvasAdmin();
        } catch (err) { toast(err.message); }
      }
    });

    // Lightbox close
    $('#lightboxClose').addEventListener('click', () => $('#lightboxModal').classList.add('hidden'));
    $('#lightboxModal').addEventListener('click', e => {
      if (e.target === $('#lightboxModal')) $('#lightboxModal').classList.add('hidden');
    });
  }

  const DEFAULT_SCENE_RULES = [
    { scene: 'pet_llm_chat', label: '花花桌宠 AI 大模型对话与派活', unit: '每次对话', points: 0, enabled: true },
    { scene: 'pet_voice_asr', label: '花花语音识别转写 (ASR)', unit: '每次识别', points: 0, enabled: true },
    { scene: 'pet_voice_tts', label: '花花语音合成播报 (TTS)', unit: '每次播报', points: 0, enabled: true },
    { scene: 'canvas_ai_gen', label: '影策协同画布 AI 多模态生成', unit: '每次生成', points: 10, enabled: true },
    { scene: '831_video_gen', label: '831 批量剧本 AI 视频生成', unit: '每条视频', points: 25, enabled: true },
    { scene: 'ai_roughcut', label: '短剧自动对齐粗剪导草稿', unit: '每次粗剪', points: 15, enabled: true },
    { scene: 'codex_mcp_edit', label: '智能剪辑指令调度', unit: '每次指令', points: 8, enabled: true },
    { scene: 'tts_synth', label: '云端 AI 情感配音合成', unit: '每次合成', points: 5, enabled: true },
    { scene: 'video_inpaint', label: '视频无痕去字幕画面重绘', unit: '每次处理', points: 20, enabled: true },
    { scene: 'llm_prompt', label: '剧本拆解 / 打戏分镜提示词生成', unit: '每次调用', points: 2, enabled: true },
    { scene: 'image_gen', label: '剧集竖屏海报封面生成', unit: '每张图片', points: 6, enabled: true },
    { scene: 'manga_gen', label: 'AI 漫剧锁脸分镜生成', unit: '每次生成', points: 12, enabled: true }
  ];

  async function loadAiGatewayAdmin() {
    try {
      const [plugRes, chRes] = await Promise.all([
        api('/api/v1/yingce/plugins').catch(() => ({ providers: [] })),
        api('/api/v1/yingce/channels').catch(() => ({ channels: [] }))
      ]);
      const provSel = $('#ycProviderSelect');
      if (provSel) {
        const cur = provSel.value;
        const providers = (plugRes && plugRes.providers) || [];
        provSel.innerHTML = providers.map(d => {
          const p = d.provider || {};
          return `<option value="${esc(p.id)}">${esc(p.label || p.id)} (${esc(d.pluginId)})</option>`;
        }).join('');
        if (cur) provSel.value = cur;
      }
      const chBody = $('#ycChannelsBody');
      if (chBody) {
        const channels = (chRes && chRes.channels) || [];
        chBody.innerHTML = channels.length
          ? channels.map(c => `<tr>
              <td><strong>${esc(c.name)}</strong>${c.defaultModel ? `<br><small class="muted">${esc(c.defaultModel)}</small>` : ''}</td>
              <td><code>${esc(c.providerId)}</code></td>
              <td><small class="muted">${esc(c.baseUrl || '默认')}</small></td>
              <td><code>${esc((c.maskedSecrets && c.maskedSecrets.apiKey) || '已加密')}</code></td>
              <td>
                <button type="button" class="btn btn-ghost btn-xs" data-yc-probe="${esc(c.id)}">测连</button>
                ${c.id === 'sys-yingce-studio' ? '' : `<button type="button" class="btn btn-ghost btn-xs" data-yc-del="${esc(c.id)}">删除</button>`}
              </td>
            </tr>`).join('')
          : '<tr><td colspan="5" class="muted">暂无已配置影策算力渠道</td></tr>';
      }
    } catch (_) {}

    try {
      let gwRes;
      try {
        gwRes = await api('/api/v1/admin/ai-gateway/config');
      } catch (_) {
        gwRes = await api('/api/v1/pet-agent/config');
      }
      const cfg = (gwRes && gwRes.config) || gwRes || {};
      if (cfg.brainMode) $('#gwBrainMode').value = cfg.brainMode;
      if (cfg.llmProvider) $('#gwLlmProvider').value = cfg.llmProvider;
      if (cfg.llmBaseUrl) $('#gwLlmBaseUrl').value = cfg.llmBaseUrl;
      if (cfg.llmModel) $('#gwLlmModel').value = cfg.llmModel;
      $('#gwMaskedLlmHint').textContent = cfg.maskedLlmKey ? `（已加密保存 ${cfg.maskedLlmKey}）` : '';
      const v = cfg.voice || cfg;
      if (v.asrEngine) $('#gwAsrEngine').value = v.asrEngine;
      if (v.asrBaseUrl) $('#gwAsrBaseUrl').value = v.asrBaseUrl;
      if (v.asrModel) $('#gwAsrModel').value = v.asrModel;
      if (v.ttsEngine) $('#gwTtsEngine').value = v.ttsEngine;
      if (v.ttsBaseUrl) $('#gwTtsBaseUrl').value = v.ttsBaseUrl;
      if (v.ttsModel) $('#gwTtsModel').value = v.ttsModel;
      if (v.ttsVoice) $('#gwTtsVoice').value = v.ttsVoice;
    } catch (_) {}

    let rules = DEFAULT_SCENE_RULES;
    try {
      const spRes = await api('/api/v1/admin/membership/scene-pricing');
      const raw = (spRes && (spRes.rules || spRes.items || spRes.scenes)) || [];
      if (Array.isArray(raw) && raw.length > 0) rules = raw;
    } catch (_) {}
    const spBody = $('#scenePricingBody');
    if (spBody) {
      spBody.innerHTML = rules.map(r => `<tr data-scene="${esc(r.scene || r.id)}" data-label="${esc(r.label || r.name)}" data-unit="${esc(r.unit || '每次操作')}">
        <td><strong>${esc(r.label || r.name)}</strong></td>
        <td><code>${esc(r.scene || r.id)}</code></td>
        <td class="muted">${esc(r.unit || '每次操作')}</td>
        <td><input type="number" min="0" class="input input-sm" style="width:110px" data-sp-pts value="${Number(r.points != null ? r.points : (r.costPoints || 0))}" /></td>
        <td><input type="checkbox" data-sp-en ${r.enabled !== false ? 'checked' : ''} /></td>
      </tr>`).join('');
    }
  }

  /* ═════════ 10. 花花画布 API 节点矩阵与多维积分规则 (canvas) ═════════ */
  async function loadCanvasAdmin() {
    try {
      const res = await api('/api/v1/yingce/canvas-bootstrap');
      state.canvasBoot = res;
      const pricing = res.pricing || {};
      state.canvasRulesDraft = JSON.parse(JSON.stringify(pricing.modelRules || []));
      state.canvasEnabledKindsDraft = Object.assign({}, pricing.enabledNodeKinds || {});
      renderCanvasAdmin();
    } catch (err) {
      toast('加载花花画布计费与节点状态失败：' + err.message);
    }
  }

  function renderCanvasPricingTable() {
    const tbody = $('#canvasPricingRulesBody');
    if (!tbody) return;
    tbody.innerHTML = (state.canvasRulesDraft || []).map(r => {
      const cap = r.capability || 'video';
      const rk = cap === 'video' ? '1080p' : '2k';
      const rv = (r.resMultipliers && r.resMultipliers[rk]) != null ? r.resMultipliers[rk] : (cap === 'video' ? 1.6 : 1.5);
      const mk = cap === 'video' ? 'flf_control' : cap === 'image' ? 'character_sheet' : cap === 'audio' ? 'voice_clone' : 'storyboard_split';
      const ml = cap === 'video' ? '首尾帧+' : cap === 'image' ? '三视图+' : cap === 'audio' ? '克隆+' : '拆场+';
      const mv = (r.modeSurcharges && r.modeSurcharges[mk]) != null ? r.modeSurcharges[mk] : 0;
      return `<tr>
        <td><strong>${esc(r.label)}</strong><div class="muted" style="font-size:11px"><code>${esc(r.modelId)}</code></div></td>
        <td><span class="tag">${esc(cap)}</span></td>
        <td>
          <div style="display:flex;align-items:center;gap:6px">
            <input type="number" min="0" step="0.5" class="input" style="max-width:86px" data-cv-base="${esc(r.modelId)}" value="${esc(r.basePoints)}" />
            <span class="muted" style="font-size:11px">/ ${esc(r.unitLabel || '次')}</span>
          </div>
        </td>
        <td>
          ${cap === 'video' || cap === 'image'
            ? `<div style="display:flex;align-items:center;gap:6px"><span class="muted" style="font-size:11px">${esc(rk.toUpperCase())} ×</span><input type="number" min="0.5" step="0.1" class="input" style="max-width:78px" data-cv-res="${esc(r.modelId)}" data-cv-res-key="${esc(rk)}" value="${esc(rv)}" /></div>`
            : '<span class="muted" style="font-size:11px">按字数阶梯</span>'}
        </td>
        <td>
          <div style="display:flex;align-items:center;gap:6px">
            <span class="muted" style="font-size:11px">${esc(ml)}</span>
            <input type="number" min="0" step="0.5" class="input" style="max-width:74px" data-cv-mode="${esc(r.modelId)}" data-cv-mode-key="${esc(mk)}" value="${esc(mv)}" />
          </div>
        </td>
        <td>
          ${cap === 'video'
            ? `<input type="number" min="0" step="0.5" class="input" style="max-width:76px" data-cv-audio="${esc(r.modelId)}" value="${esc(r.audioSyncPoints || 0)}" />`
            : '<span class="muted">-</span>'}
        </td>
      </tr>`;
    }).join('');
  }

  function renderCanvasAdmin() {
    const boot = state.canvasBoot || {};
    const matrix = boot.matrix || {};
    const pricing = boot.pricing || {};
    const nodes = matrix.nodes || [];
    const connectedNodes = nodes.filter(n => n.apiConnected).length;

    const kpiGrid = $('#canvasKpiGrid');
    if (kpiGrid) {
      const stageLabel = matrix.connectionStage === 'full_api'
        ? '🟢 全模态 API 在线'
        : matrix.connectionStage === 'partial_api'
          ? '🟡 部分 API 在线'
          : '⚪ 连接 API 前 · 沙盒态';
      kpiGrid.innerHTML = [
        { k: 'API 网关阶段', v: stageLabel, s: `在线上游渠道 ${matrix.upstreamChannelCount || 0} 个` },
        { k: '已点亮画布节点', v: `${connectedNodes} / ${nodes.length || 7}`, s: `展示策略：${pricing.nodeDisplayPolicy === 'connected_only' ? '仅显示已接API节点' : '全部显示并区分状态'}` },
        { k: '当前计费运营模式', v: pricing.billingMode || 'sandbox_free_prod_paid', s: '与工具箱个人/团队钱包一体结算' },
        { k: '已配置计费模型数', v: `${(state.canvasRulesDraft || []).length} 款`, s: '支持时长/清晰度/首尾帧/音画阶梯' }
      ].map(c => `<div class="kpi-card"><div class="kpi-lbl">${esc(c.k)}</div><div class="kpi-val" style="font-size:18px">${esc(c.v)}</div><div class="kpi-sub">${esc(c.s)}</div></div>`).join('');
    }

    if ($('#canvasStageSummary')) {
      $('#canvasStageSummary').textContent = matrix.stageSummary || '';
    }

    const nodesBody = $('#canvasNodesMatrixBody');
    if (nodesBody) {
      nodesBody.innerHTML = nodes.map(n => `<tr>
        <td><strong>${esc(n.label)}</strong> <code class="muted">${esc(n.kind)}</code></td>
        <td><span class="tag">${esc(n.capability)}</span></td>
        <td>${n.apiConnected ? `<span class="tag ok">🟢 API在线 (${esc((n.channelNames || []).join('、'))})</span>` : '<span class="tag">⚪ 待接入API · 沙盒预演</span>'}</td>
        <td><code>${esc(n.recommendedModel)}</code> <span class="muted">(${esc(n.availableModelCount)} 款)</span></td>
        <td><input type="checkbox" data-cv-kind="${esc(n.kind)}" ${state.canvasEnabledKindsDraft[n.kind] !== false ? 'checked' : ''} /></td>
      </tr>`).join('');
    }

    const provSel = $('#cvChProvider');
    if (provSel && Array.isArray(boot.providers)) {
      const prev = provSel.value;
      provSel.innerHTML = boot.providers.map(d => {
        const p = d.provider || d;
        return `<option value="${esc(p.id)}">${esc(p.label || p.id)} (${esc((p.capabilities || []).join('/'))})</option>`;
      }).join('');
      if (prev) provSel.value = prev;
    }

    const chBody = $('#canvasChannelsBody');
    if (chBody) {
      const chans = boot.channels || [];
      chBody.innerHTML = chans.map(ch => {
        const builtin = ch.id === 'sys-yingce-studio';
        return `<tr>
          <td><strong>${esc(ch.name)}</strong><div class="muted" style="font-size:11px"><code>${esc(ch.providerId)}</code> · ${esc(ch.baseUrl)}</div></td>
          <td>${ch.executionMode === 'local_synth' ? '<span class="tag">沙盒兜底</span>' : (ch.enabled ? '<span class="tag ok">🟢 在线接管</span>' : '<span class="tag warn">已停用</span>')} ${ch.rateMultiplier && ch.rateMultiplier !== 1 ? `<span class="tag">×${esc(ch.rateMultiplier)}</span>` : ''}</td>
          <td style="font-size:11.5px">${esc((ch.models && ch.models.length ? ch.models.join(', ') : ch.defaultModel) || '全量放行')}</td>
          <td>${builtin ? '<span class="muted">系统内置</span>' : `
            <button type="button" class="btn btn-ghost btn-sm" data-cv-probe="${esc(ch.id)}">测活</button>
            <button type="button" class="btn btn-soft btn-sm" data-cv-toggle="${esc(ch.id)}" data-cv-next="${ch.enabled ? '0' : '1'}">${ch.enabled ? '停用' : '启用'}</button>
            <button type="button" class="btn btn-ghost btn-sm" data-cv-del="${esc(ch.id)}">删除</button>
          `}</td>
        </tr>`;
      }).join('');
    }

    if ($('#cvBillingMode')) {
      $('#cvBillingMode').value = pricing.billingMode || 'sandbox_free_prod_paid';
      $('#cvFlatRatesBox')?.classList.toggle('hidden', $('#cvBillingMode').value !== 'flat_per_node');
    }
    if ($('#cvDisplayPolicy')) {
      $('#cvDisplayPolicy').value = pricing.nodeDisplayPolicy || 'show_all_with_badge';
    }
    const fr = pricing.flatRates || {};
    if ($('#cvFlatText')) $('#cvFlatText').value = fr.textPoints != null ? fr.textPoints : 2;
    if ($('#cvFlatImage')) $('#cvFlatImage').value = fr.imagePoints != null ? fr.imagePoints : 6;
    if ($('#cvFlatVideo')) $('#cvFlatVideo').value = fr.videoPoints != null ? fr.videoPoints : 15;
    if ($('#cvFlatAudio')) $('#cvFlatAudio').value = fr.audioPoints != null ? fr.audioPoints : 5;

    renderCanvasPricingTable();
  }

  async function saveCanvasPricingAdmin(resetDefaults) {
    try {
      const payload = resetDefaults
        ? { resetDefaults: true }
        : {
            billingMode: $('#cvBillingMode').value,
            nodeDisplayPolicy: $('#cvDisplayPolicy').value,
            enabledNodeKinds: state.canvasEnabledKindsDraft,
            flatRates: {
              textPoints: Math.max(0, Number($('#cvFlatText').value || 0)),
              imagePoints: Math.max(0, Number($('#cvFlatImage').value || 0)),
              videoPoints: Math.max(0, Number($('#cvFlatVideo').value || 0)),
              audioPoints: Math.max(0, Number($('#cvFlatAudio').value || 0))
            },
            modelRules: state.canvasRulesDraft
          };
      await api('/api/v1/portal/admin/yingce/pricing', { method: 'PUT', json: payload });
      toast(resetDefaults ? '已恢复默认画布积分规则' : '✅ 画布计费模式、节点显示策略与积分价格表已保存生效！');
      loadCanvasAdmin();
    } catch (err) {
      toast('保存失败：' + err.message);
    }
  }

  async function bootstrapAdmin() {
    if (!state.token) {
      showAuthGate('');
      return;
    }
    try {
      const me = await api('/api/v1/auth/me');
      if (!me || !me.user || String(me.user.role || '').toLowerCase() !== 'admin') {
        persistAuth('', state.apiBase);
        state.adminUser = null;
        showAuthGate('仅限站长管理员本人访问，请使用管理员账号登录');
        return;
      }
      state.adminUser = me.user;
      const name = me.user.displayName || me.user.username || '站长';
      $('#adminNameTxt').textContent = name;
      $('#adminAvatarTxt').textContent = name.slice(0, 1);
      await loadDashboard();
      hideAuthGate();
      connectSupportWebSocket();
      switchTab(state.tab);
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

  applyTheme(state.theme);
  bindEvents();
  bootstrapAdmin();
})();
