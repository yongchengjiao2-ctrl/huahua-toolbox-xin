/* ==========================================================================
   花花工具箱 · 官网公告、联系我们、Bug 反馈与实时在线沟通模块 (support-hub.js)
   ========================================================================== */
(() => {
  'use strict';

  const $ = (s, root = document) => root.querySelector(s);
  const $$ = (s, root = document) => Array.from(root.querySelectorAll(s));
  const esc = s => String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

  function getOrCreateVisitorId() {
    const key = 'hh-visitor-session-id';
    try {
      let id = localStorage.getItem(key);
      if (!id || id.length < 6) {
        id = 'vis_' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36).slice(-4);
        localStorage.setItem(key, id);
      }
      return id;
    } catch (_) {
      return 'vis_guest_' + Math.random().toString(36).slice(2, 8);
    }
  }

  const visitorId = getOrCreateVisitorId();
  const hubState = {
    announcements: [],
    webAnn: null,
    contact: null,
    myTickets: [],
    bugTab: 'submit',
    bugShots: [],
    myBugs: [],
    supportOpen: false,
    session: null,
    messages: [],
    unreadCount: 0,
    adminOnline: true,
    ws: null,
    wsTimer: null
  };

  function siteCtx() {
    return (window.HHSite && window.HHSite.getAuth && window.HHSite.getAuth()) || {
      token: localStorage.getItem('hh-auth-token') || '',
      user: null,
      apiBase: '',
      connected: false
    };
  }

  function showToast(msg, icon = '🐾') {
    if (window.HHSite && window.HHSite.toast) window.HHSite.toast(msg, icon);
  }

  function fmtTime(raw) {
    if (!raw) return '';
    const d = new Date(raw);
    return Number.isNaN(d.getTime()) ? String(raw) : d.toLocaleString('zh-CN', { hour12: false });
  }

  function resolveMediaUrl(raw) {
    if (!raw) return '';
    if (/^(data:|blob:|https?:\/\/)/i.test(raw)) return raw;
    const { apiBase, token } = siteCtx();
    const sep = raw.includes('?') ? '&' : '?';
    const q = `visitorId=${encodeURIComponent(visitorId)}${token ? '&token=' + encodeURIComponent(token) : ''}`;
    return `${apiBase || ''}${raw.startsWith('/') ? raw : '/' + raw}${sep}${q}`;
  }

  async function hubApi(path, opts = {}) {
    const { apiBase, token } = siteCtx();
    const headers = Object.assign({ 'X-Huahua-Session-Token': visitorId }, opts.headers || {});
    if (token && !headers.Authorization) headers.Authorization = 'Bearer ' + token;
    let body = opts.body;
    if (opts.json !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.json);
    }
    const res = await fetch((apiBase || '') + path, {
      method: opts.method || (body ? 'POST' : 'GET'),
      headers,
      body
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || data.message || `请求异常 (${res.status})`);
    return data;
  }

  /* ═════════ 1. 官网顶部全端公告与历史弹窗 ═════════ */
  const CAT_LABEL = { version: '版本更新', notice: '官方公告', promo: '限时福利', maintenance: '维护通知' };

  async function loadPublicAnnouncements() {
    try {
      const res = await hubApi('/api/v1/site/announcements');
      hubState.webAnn = res.websiteAnnouncement || null;
      hubState.announcements = res.announcements || [];
      renderAnnBanner();
    } catch (_) {
      /* offline static fallback keeps banner hidden cleanly */
    }
  }

  function renderAnnBanner() {
    const bar = $('#siteAnnBanner');
    const a = hubState.webAnn;
    if (!bar || !a) {
      if (bar) bar.hidden = true;
      return;
    }
    $('#siteAnnTag').textContent = CAT_LABEL[a.category] || '官方公告';
    $('#siteAnnTitle').textContent = a.title || '';
    $('#siteAnnMarquee').textContent = a.marqueeText || '';
    $('#siteAnnMoreBtn').textContent = (a.actionLabel || '查看全文') + ' →';
    bar.hidden = false;
  }

  function openAnnModal() {
    const modal = $('#annModal');
    const card = $('#annModalCard');
    const list = hubState.announcements.length ? hubState.announcements : (hubState.webAnn ? [hubState.webAnn] : []);
    if (!list.length) return;
    const latest = list[0];
    const histHtml = list.slice(1, 8).map(item => `
      <div class="my-rec-card">
        <div style="display:flex;justify-content:space-between;gap:8px">
          <b>v${esc(item.version)} · ${esc(item.title)}</b>
          <small style="color:var(--muted)">${esc(fmtTime(item.updatedAt))}</small>
        </div>
        <div style="white-space:pre-wrap;margin-top:6px;color:var(--muted);font-size:12.5px">${esc(item.content)}</div>
      </div>
    `).join('');

    card.innerHTML = `
      <div class="modal-head">
        <div>
          <span class="eyebrow">官方公告 · v${esc(latest.version || 1)}</span>
          <h3>📢 ${esc(latest.title)}</h3>
        </div>
        <button type="button" class="icon-btn" data-close-ann>✕</button>
      </div>
      <div style="padding:14px 16px;border-radius:14px;background:var(--bg);border:1px solid var(--line);white-space:pre-wrap;line-height:1.7;font-size:14px">${esc(latest.content)}</div>
      <div style="display:flex;justify-content:space-between;align-items:center;margin-top:12px;font-size:12px;color:var(--muted)">
        <span>发布人：${esc(latest.author || '花花站长')} · ${esc(fmtTime(latest.updatedAt))}</span>
        ${latest.actionUrl ? `<a class="btn btn-accent btn-sm" href="${esc(latest.actionUrl)}" data-close-ann>${esc(latest.actionLabel || '立即查看')}</a>` : ''}
      </div>
      ${histHtml ? `<h4 style="margin:18px 0 10px;font-size:13.5px">往期历史公告</h4><div class="my-records-list">${histHtml}</div>` : ''}
    `;
    modal.classList.add('show');
  }

  /* ═════════ 2. 联系我们实时同步与在线留言工单 ═════════ */
  let contactBusy = false;
  async function loadPublicContact() {
    if (contactBusy || document.hidden) return;
    contactBusy = true;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 10000);
    try {
      const response = await fetch((siteCtx().apiBase || '') + '/api/v1/site/contact', {
        credentials:'omit', cache:'no-store', signal:controller.signal
      });
      if (!response.ok) throw new Error('contact unavailable');
      const {contact} = await response.json();
      if (!contact) throw new Error('invalid contact');
      hubState.contact = contact;
      hubState.adminOnline = Boolean(contact.adminOnline);
      renderContactSection();
      renderSupportQuickChips();
    } catch (_) {
      $('#contactAdminOnlineTxt').textContent = '联系方式同步失败，正在重试';
      if (!hubState.contact) $$('[data-copy-target]').forEach(btn => {
        const el = document.getElementById(btn.dataset.copyTarget);
        if (el) el.textContent = '暂时无法加载';
      });
    } finally { clearTimeout(timer); contactBusy = false; }
  }

  function renderContactSection() {
    const c = hubState.contact;
    if (!c) return;
    if (c.brandTitle) $('#contactSectionTitle').textContent = c.brandTitle;
    if (c.welcomeText) $('#contactSectionDesc').textContent = c.welcomeText;
    $('#contactWorkHours').textContent = c.workingHours || '';
    $('#ctValWeChatNote').textContent = c.supportWeChatNote || '';
    $('#ctValHotline').textContent = c.hotline || '';
    for (const [id, value] of Object.entries({
      ctValWeChat:c.supportWeChat, ctValQq:c.officialQqGroup,
      ctValEmail:c.supportEmail, ctValBizEmail:c.businessEmail
    })) {
      const el = document.getElementById(id);
      el.textContent = value || '无';
      const disabled = !value || value === '无';
      el.parentElement.querySelector('button').disabled = disabled;
      const note = el.parentElement.querySelector('.contact-note');
      if (note) note.hidden = disabled;
    }

    $('#contactAdminOnlineTxt').textContent = hubState.adminOnline ? '站长当前实时在线 · 点击下方按钮秒级沟通' : '在线客服全天接收留言 · 站长上线后第一时间回复';
    const qrWrap = $('#contactQrWrap');
    if (c.wechatQrUrl) {
      $('#contactQrImg').src = c.wechatQrUrl;
      qrWrap.hidden = false;
    } else {
      qrWrap.hidden = true;
    }
  }

  async function loadMyTickets() {
    try {
      const res = await hubApi('/api/v1/site/contact/tickets');
      hubState.myTickets = res.tickets || [];
      $('#myTicketsCount').textContent = hubState.myTickets.length ? `(${hubState.myTickets.length})` : '';
      const box = $('#myContactTicketsList');
      if (!hubState.myTickets.length) {
        box.innerHTML = `<div class="acc-empty">您还没有提交过留言记录</div>`;
        return;
      }
      box.innerHTML = hubState.myTickets.map(t => `
        <div class="my-rec-card">
          <div style="display:flex;justify-content:space-between;gap:8px">
            <b>${esc(t.subject)}</b>
            <span class="ch-pill ${t.status === 'resolved' ? 'sys' : 'app'}">${t.status === 'resolved' ? '已回复办结' : '站长跟进中'}</span>
          </div>
          <div style="margin-top:5px;color:var(--muted);font-size:12.5px;white-space:pre-wrap">${esc(t.content)}</div>
          ${t.adminReply ? `<div class="my-rec-reply"><b>🐾 站长回复（${esc(t.repliedBy || '站长')}）：</b><br/>${esc(t.adminReply)}</div>` : ''}
        </div>
      `).join('');
    } catch (_) {}
  }

  async function submitContactForm() {
    const contactWay = $('#ctFormContact').value.trim();
    const content = $('#ctFormContent').value.trim();
    if (!contactWay || !content) {
      showToast('请填写您的联系方式与详细留言内容', '⚠️');
      return;
    }
    const btn = $('#ctFormSubmitBtn');
    btn.disabled = true;
    try {
      await hubApi('/api/v1/site/contact/tickets', {
        json: {
          category: $('#ctFormCategory').value,
          authorName: $('#ctFormName').value.trim(),
          contactWay,
          subject: $('#ctFormSubject').value.trim(),
          content,
          clientSurface: 'website'
        }
      });
      $('#ctFormSubject').value = '';
      $('#ctFormContent').value = '';
      showToast('留言已送达站长后台，我们会尽快联系您！', '✅');
      await loadMyTickets();
      switchContactTab('history');
    } catch (e) {
      showToast(e.message, '⚠️');
    } finally {
      btn.disabled = false;
    }
  }

  function switchContactTab(tab) {
    $$('[data-ct-tab]').forEach(b => b.classList.toggle('active', b.dataset.ctTab === tab));
    $('#ctTabSubmit').hidden = tab !== 'submit';
    $('#ctTabHistory').hidden = tab !== 'history';
    if (tab === 'history') loadMyTickets();
  }

  /* ═════════ 3. Bug 反馈与修复回执弹窗 ═════════ */
  async function openBugModal(tab = 'submit') {
    hubState.bugTab = tab;
    $('#bugModal').classList.add('show');
    if (tab === 'list') await loadMyBugs();
    renderBugModal();
  }

  async function loadMyBugs() {
    try {
      const res = await hubApi('/api/v1/site/bug-reports');
      hubState.myBugs = res.reports || [];
    } catch (_) {}
  }

  function renderBugModal() {
    const card = $('#bugModalCard');
    const isSub = hubState.bugTab === 'submit';
    const { user } = siteCtx();

    let bodyHtml = '';
    if (isSub) {
      const shotsHtml = hubState.bugShots.map((s, idx) => `
        <div class="bug-shot-thumb">
          <img src="${esc(resolveMediaUrl(s.url))}" alt="截图" />
          <button type="button" class="bug-shot-del" data-rm-shot="${idx}">✕</button>
        </div>
      `).join('');

      bodyHtml = `
        <div class="contact-form-row">
          <label class="contact-field">
            <span>问题标题（必填）</span>
            <input id="bugTitleInp" placeholder="简要描述遇到的问题或建议…" maxlength="140" />
          </label>
          <label class="contact-field">
            <span>所属模块</span>
            <select id="bugModuleInp">
              <option value="官网与安装包下载">官网与安装包下载</option>
              <option value="剪辑与分集工作流">剪辑与分集工作流</option>
              <option value="影策协作无限画布">影策协作无限画布</option>
              <option value="831 剧本与资产上传">831 剧本与资产上传</option>
              <option value="TTS 配音与 AI 创作">TTS 配音与 AI 创作</option>
              <option value="账号登录与充值账单">账号登录与充值账单</option>
              <option value="其他模块">其他模块</option>
            </select>
          </label>
        </div>
        <div class="contact-form-row">
          <label class="contact-field">
            <span>严重程度</span>
            <select id="bugSevInp">
              <option value="normal">🐞 一般异常</option>
              <option value="high">🔥 重要问题（影响功能使用）</option>
              <option value="critical">🚨 紧急阻断（崩溃 / 无法启动）</option>
              <option value="low">💡 功能体验优化建议</option>
            </select>
          </label>
          <label class="contact-field">
            <span>称呼 / 联系方式（选填，便于回访）</span>
            <input id="bugContactInp" value="${esc(user ? (user.displayName || user.username) : '')}" placeholder="微信号、手机号或昵称" maxlength="80" />
          </label>
        </div>
        <label class="contact-field">
          <span>复现步骤与现象详情（必填，支持直接 Ctrl + V 粘贴截图）</span>
          <textarea id="bugStepsInp" rows="4" placeholder="请描述操作步骤、报错提示或期望改进效果…"></textarea>
        </label>
        ${shotsHtml ? `<div class="bug-shots-strip">${shotsHtml}</div>` : ''}
        <div style="display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap">
          <div>
            <input type="file" id="bugShotFile" accept="image/png,image/jpeg,image/webp,image/gif" multiple hidden />
            <button type="button" class="btn btn-ghost btn-sm" id="bugPickShotBtn">🖼 上传截图 (${hubState.bugShots.length}/5)</button>
          </div>
          <button type="button" class="btn btn-accent" id="bugSubmitBtn">提交反馈单</button>
        </div>
      `;
    } else {
      bodyHtml = hubState.myBugs.length
        ? `<div class="my-records-list">${hubState.myBugs.map(b => `
            <div class="my-rec-card">
              <div style="display:flex;justify-content:space-between;gap:8px;flex-wrap:wrap">
                <b>${esc(b.title)} <small style="color:var(--muted)">[${esc(b.module)}]</small></b>
                <span class="ch-pill ${b.status === 'fixed' ? 'sys' : 'app'}">${esc(b.statusLabel || b.status)}</span>
              </div>
              <div style="margin-top:5px;font-size:12.5px;color:var(--muted);white-space:pre-wrap">${esc(b.steps)}</div>
              ${b.adminReply ? `<div class="my-rec-reply"><b>🔧 站长修复回执（${esc(b.repliedBy || '站长')}）：</b><br/>${esc(b.adminReply)}</div>` : ''}
            </div>
          `).join('')}</div>`
        : `<div class="acc-empty">暂无提交过的 Bug 反馈记录</div>`;
    }

    card.innerHTML = `
      <div class="modal-head">
        <div>
          <span class="eyebrow">问题追踪 · 站长直通回执</span>
          <h3>🐞 Bug 反馈与功能建议中心</h3>
        </div>
        <button type="button" class="icon-btn" data-close-bug>✕</button>
      </div>
      <div class="contact-form-tabs">
        <button type="button" class="${isSub ? 'active' : ''}" data-bug-tab="submit">提交新反馈</button>
        <button type="button" class="${!isSub ? 'active' : ''}" data-bug-tab="list">我的反馈与修复回执 (${hubState.myBugs.length})</button>
      </div>
      ${bodyHtml}
    `;

    const fileEl = $('#bugShotFile', card);
    if (fileEl) {
      fileEl.addEventListener('change', async e => {
        await uploadBugFiles(Array.from(e.target.files || []));
        e.target.value = '';
      });
    }
  }

  async function uploadBugFiles(files) {
    const remain = 5 - hubState.bugShots.length;
    if (remain <= 0) { showToast('最多附加 5 张截图', '⚠️'); return; }
    const saved = {
      title: $('#bugTitleInp')?.value || '',
      module: $('#bugModuleInp')?.value || '',
      sev: $('#bugSevInp')?.value || 'normal',
      contact: $('#bugContactInp')?.value || '',
      steps: $('#bugStepsInp')?.value || ''
    };
    for (const f of files.slice(0, remain)) {
      const fd = new FormData();
      fd.append('file', f, f.name || 'bug.png');
      try {
        const res = await hubApi('/api/v1/site/bug-reports/upload', { method: 'POST', body: fd });
        if (res.screenshot) hubState.bugShots.push(res.screenshot);
      } catch (e) {
        showToast(e.message, '⚠️');
      }
    }
    renderBugModal();
    if ($('#bugTitleInp')) {
      $('#bugTitleInp').value = saved.title;
      $('#bugModuleInp').value = saved.module;
      $('#bugSevInp').value = saved.sev;
      $('#bugContactInp').value = saved.contact;
      $('#bugStepsInp').value = saved.steps;
    }
  }

  async function submitBugReport() {
    const title = $('#bugTitleInp')?.value.trim() || '';
    const steps = $('#bugStepsInp')?.value.trim() || '';
    if (!title || !steps) {
      showToast('请填写问题标题与详细复现步骤', '⚠️');
      return;
    }
    const btn = $('#bugSubmitBtn');
    if (btn) btn.disabled = true;
    try {
      await hubApi('/api/v1/site/bug-reports', {
        json: {
          visitorId,
          title,
          module: $('#bugModuleInp')?.value || '官网反馈',
          severity: $('#bugSevInp')?.value || 'normal',
          contactWay: $('#bugContactInp')?.value.trim() || '',
          authorName: $('#bugContactInp')?.value.trim() || '',
          clientSurface: 'website',
          steps,
          diagSummary: `Surface=Website | UA=${navigator.platform} | Screen=${innerWidth}x${innerHeight}`,
          screenshotIds: hubState.bugShots.map(x => x.fileId).filter(Boolean)
        }
      });
      hubState.bugShots = [];
      showToast('反馈单已提交！站长处理后您将在此收到修复回执', '🎉');
      await loadMyBugs();
      hubState.bugTab = 'list';
      renderBugModal();
    } catch (e) {
      showToast(e.message, '⚠️');
      if (btn) btn.disabled = false;
    }
  }

  /* ═════════ 4. 实时与站长沟通悬浮客服窗 (WebSocket) ═════════ */
  function renderSupportQuickChips() {
    const strip = $('#supportQuickChips');
    if (!strip) return;
    const qs = (hubState.contact && hubState.contact.quickQuestions) || [
      '网页充值后桌面端同步吗？',
      '如何注册账号？',
      '咨询团队版批量采购'
    ];
    strip.innerHTML = qs.map((q, idx) =>
      `<button type="button" class="support-q-chip" data-sup-q="${idx}">${esc(q)}</button>`
    ).join('');
  }

  async function ensureLiveSupportSession() {
    const { user } = siteCtx();
    const res = await hubApi('/api/v1/site/support/session', {
      json: {
        visitorId,
        displayName: user ? (user.displayName || user.username) : '',
        clientSurface: 'website'
      }
    });
    hubState.session = res.session;
    hubState.messages = res.messages || [];
    if (res.contact && !hubState.contact) {
      hubState.contact = res.contact;
      hubState.adminOnline = Boolean(res.contact.adminOnline);
      renderContactSection();
      renderSupportQuickChips();
    }
    syncUnreadBadge(res.session?.unreadForUser || 0);
    renderSupportMessages();
    connectVisitorWebSocket();
  }

  function syncUnreadBadge(cnt) {
    hubState.unreadCount = hubState.supportOpen ? 0 : Math.max(0, Number(cnt || 0));
    const b = $('#supportUnreadBadge');
    if (!b) return;
    b.textContent = String(hubState.unreadCount);
    b.hidden = hubState.unreadCount <= 0;
  }

  function connectVisitorWebSocket() {
    if (!hubState.session) return;
    if (hubState.ws && (hubState.ws.readyState === WebSocket.OPEN || hubState.ws.readyState === WebSocket.CONNECTING)) {
      return;
    }
    const { apiBase, token } = siteCtx();
    const base = apiBase || location.origin;
    const wsOrigin = base.replace(/^http:/i, 'ws:').replace(/^https:/i, 'wss:');
    const url = `${wsOrigin}/ws/support?role=user&sessionId=${encodeURIComponent(hubState.session.id)}&visitorId=${encodeURIComponent(visitorId)}${token ? '&token=' + encodeURIComponent(token) : ''}`;

    try {
      const sock = new WebSocket(url);
      hubState.ws = sock;
      sock.onmessage = ev => {
        let data = null;
        try { data = JSON.parse(ev.data); } catch (_) { return; }
        if (!data) return;
        if (data.type === 'support.message' && data.message) {
          if (!hubState.messages.some(m => m.id === data.message.id)) {
            hubState.messages.push(data.message);
            renderSupportMessages();
          }
          if (data.message.senderRole === 'admin') {
            if (hubState.supportOpen) {
              hubApi('/api/v1/site/support/read', { json: { sessionId: hubState.session.id, visitorId } }).catch(() => {});
            } else {
              syncUnreadBadge(hubState.unreadCount + 1);
              showToast(`站长回复了您：${data.message.content || '[图片]'}`, '💬');
            }
          }
        } else if (data.type === 'support.presence') {
          hubState.adminOnline = Boolean(data.adminOnline);
          $('#supportStatusSub').textContent = hubState.adminOnline
            ? '🟢 站长当前实时在线 · 秒级双向沟通'
            : '站长忙碌或离线中 · 留言后上线第一时间回复';
          renderContactSection();
        }
      };
      sock.onclose = () => {
        hubState.ws = null;
        if (hubState.supportOpen) {
          clearTimeout(hubState.wsTimer);
          hubState.wsTimer = setTimeout(connectVisitorWebSocket, 3500);
        }
      };
    } catch (_) {}
  }

  function renderSupportMessages() {
    const box = $('#supportMsgList');
    if (!box) return;
    box.innerHTML = hubState.messages.map(m => {
      const cls = m.senderRole === 'admin' ? 'adm' : 'me';
      const img = m.imageUrl ? `<img src="${esc(resolveMediaUrl(m.imageUrl))}" alt="图片" />` : '';
      return `
        <div class="sup-m ${cls}">
          <small>${esc(m.senderName)} · ${esc(fmtTime(m.createdAt))}</small>
          <div class="sup-bub">${m.content ? esc(m.content) : ''}${img}</div>
        </div>
      `;
    }).join('');
    box.scrollTop = box.scrollHeight;
  }

  function setSupportMinimized(minState) {
    const panel = $('#supportChatPanel');
    const minBtn = $('#supportMinBtn');
    const nextMin = Boolean(minState);
    hubState.supportMinimized = nextMin;
    if (panel) panel.classList.toggle('is-minimized', nextMin);
    if (minBtn) {
      minBtn.textContent = nextMin ? '□' : '−';
      minBtn.title = nextMin ? '展开聊天窗口' : '缩小聊天窗口';
    }
    if (!nextMin && hubState.supportOpen) {
      syncUnreadBadge(0);
      if (hubState.session) {
        hubApi('/api/v1/site/support/read', { json: { sessionId: hubState.session.id, visitorId } }).catch(() => {});
      }
    }
  }

  async function toggleSupportChat(forceOpen) {
    const next = typeof forceOpen === 'boolean' ? forceOpen : !hubState.supportOpen;
    hubState.supportOpen = next;
    const panel = $('#supportChatPanel');
    if (panel) panel.hidden = !next;
    if (next) {
      setSupportMinimized(false);
      syncUnreadBadge(0);
      try {
        await ensureLiveSupportSession();
        if (hubState.session) {
          hubApi('/api/v1/site/support/read', { json: { sessionId: hubState.session.id, visitorId } }).catch(() => {});
        }
        $('#supportTextInput')?.focus();
      } catch (e) {
        showToast(e.message, '⚠️');
      }
    }
  }

  async function sendVisitorSupportMessage(contentText, imageUrl = '') {
    const text = (contentText || '').trim();
    if (!text && !imageUrl) return;
    try {
      if (!hubState.session) await ensureLiveSupportSession();
      const res = await hubApi('/api/v1/site/support/messages', {
        json: {
          sessionId: hubState.session.id,
          visitorId,
          content: text,
          imageUrl
        }
      });
      if (res.message && !hubState.messages.some(m => m.id === res.message.id)) {
        hubState.messages.push(res.message);
        renderSupportMessages();
      }
    } catch (e) {
      showToast(e.message, '⚠️');
    }
  }

  async function uploadSupportScreenshot(file) {
    if (!file) return;
    if (!hubState.session) await ensureLiveSupportSession();
    const fd = new FormData();
    fd.append('file', file, file.name || 'chat.png');
    try {
      const res = await hubApi('/api/v1/site/support/upload', { method: 'POST', body: fd });
      if (res.media && res.media.url) {
        await sendVisitorSupportMessage('', res.media.url);
      }
    } catch (e) {
      showToast(e.message, '⚠️');
    }
  }

  /* ═════════ 5. 事件委托绑定 ═════════ */
  document.addEventListener('click', e => {
    if (e.target.closest('#siteAnnMoreBtn')) {
      openAnnModal();
      return;
    }
    if (e.target.closest('[data-close-ann]')) {
      $('#annModal')?.classList.remove('show');
      return;
    }
    if (e.target.closest('[data-open-bug]')) {
      e.preventDefault();
      openBugModal('submit');
      return;
    }
    if (e.target.closest('[data-close-bug]')) {
      $('#bugModal')?.classList.remove('show');
      return;
    }
    const bugTabBtn = e.target.closest('[data-bug-tab]');
    if (bugTabBtn) {
      openBugModal(bugTabBtn.dataset.bugTab);
      return;
    }
    if (e.target.closest('#bugPickShotBtn')) {
      $('#bugShotFile')?.click();
      return;
    }
    const rmShot = e.target.closest('[data-rm-shot]');
    if (rmShot) {
      hubState.bugShots.splice(Number(rmShot.dataset.rmShot), 1);
      renderBugModal();
      return;
    }
    if (e.target.closest('#bugSubmitBtn')) {
      submitBugReport();
      return;
    }

    if (e.target.closest('[data-open-support]')) {
      e.preventDefault();
      toggleSupportChat(true);
      return;
    }

    const copyBtn = e.target.closest('[data-copy-target]');
    if (copyBtn) {
      const target = document.getElementById(copyBtn.dataset.copyTarget);
      const val = target ? target.textContent.trim() : '';
      if (val && navigator.clipboard) {
        navigator.clipboard.writeText(val).then(() => showToast(`已复制：${val}`, '📋'));
      }
      return;
    }

    const ctTabBtn = e.target.closest('[data-ct-tab]');
    if (ctTabBtn) {
      switchContactTab(ctTabBtn.dataset.ctTab);
      return;
    }

    const qChip = e.target.closest('[data-sup-q]');
    if (qChip) {
      const qs = (hubState.contact && hubState.contact.quickQuestions) || [];
      const txt = qs[Number(qChip.dataset.supQ)] || qChip.textContent;
      if (txt) sendVisitorSupportMessage(txt, '');
    }
  });

  $('#ctFormSubmitBtn')?.addEventListener('click', submitContactForm);
  $('#supportFabBtn')?.addEventListener('click', () => {
    if (hubState.supportOpen && hubState.supportMinimized) {
      setSupportMinimized(false);
    } else {
      toggleSupportChat();
    }
  });
  $('#supportMinBtn')?.addEventListener('click', e => {
    e.stopPropagation();
    setSupportMinimized(!hubState.supportMinimized);
  });
  $('#supportChatHeader')?.addEventListener('click', e => {
    if (hubState.supportMinimized && !e.target.closest('.support-chat-ctrl')) {
      setSupportMinimized(false);
    }
  });
  $('#supportCloseBtn')?.addEventListener('click', e => {
    e.stopPropagation();
    toggleSupportChat(false);
  });
  $('#supportSendBtn')?.addEventListener('click', () => {
    const inp = $('#supportTextInput');
    const val = inp.value;
    inp.value = '';
    sendVisitorSupportMessage(val, '');
  });
  $('#supportTextInput')?.addEventListener('keydown', e => {
    if (e.key === 'Enter') {
      e.preventDefault();
      const val = e.target.value;
      e.target.value = '';
      sendVisitorSupportMessage(val, '');
    }
  });
  $('#supportImgTrigger')?.addEventListener('click', () => $('#supportImgFile')?.click());
  $('#supportImgFile')?.addEventListener('change', e => {
    const f = e.target.files && e.target.files[0];
    if (f) uploadSupportScreenshot(f);
    e.target.value = '';
  });
  $('#supportTextInput')?.addEventListener('paste', e => {
    const items = e.clipboardData?.items || [];
    for (const it of items) {
      if (it.kind === 'file' && it.type.startsWith('image/')) {
        const f = it.getAsFile();
        if (f) uploadSupportScreenshot(f);
      }
    }
  });
  document.addEventListener('paste', e => {
    if (!$('#bugModal')?.classList.contains('show') || hubState.bugTab !== 'submit') return;
    const items = e.clipboardData?.items || [];
    const imgs = [];
    for (const it of items) {
      if (it.kind === 'file' && it.type.startsWith('image/')) {
        const f = it.getAsFile();
        if (f) imgs.push(f);
      }
    }
    if (imgs.length) uploadBugFiles(imgs);
  });

  setInterval(loadPublicContact, 15000);
  window.addEventListener('focus', loadPublicContact);
  document.addEventListener('visibilitychange', loadPublicContact);
  // 启动后自动同步官网公告与联系我们名片
  renderSupportQuickChips();
  setTimeout(() => {
    loadPublicAnnouncements();
    loadPublicContact();
    loadMyBugs();
  }, 150);
})();
