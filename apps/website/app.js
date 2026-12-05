/* ═══════════════════════════════════════════════════════════════════
   花花工具箱 · 官网交互引擎
   - 金渐层小猫视觉与星尘爪印氛围画布
   - 白天 / 黑夜一键切换与强调色微调
   - BackendBridge 实时后端融合连接层（离线静态预览自动平滑回退）
   - 统一账号体系（密码 / 短信 / 自由注册 / 微信扫码强制绑手机）
   - 45 项工具收费等级与独立下载「前后端双向实时配置」
   - 真实安装包下载（登录门控 + 反机器人校验）与真实网页收银台
   ═══════════════════════════════════════════════════════════════════ */
(() => {
  'use strict';

  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const escHtml = s => String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const esc = escHtml;

  const G = Object.fromEntries(HH.groups.map(g => [g.id, g]));
  const T = Object.fromEntries(HH.tools.map(t => [t.id, t]));

  // 保存初始默认规则快照，支持一键重置
  const DEFAULT_RULES = Object.fromEntries(HH.tools.map(t => [t.id, {
    unlockTier: t.unlockTier || 'free_forever',
    standalone: !!t.standalone,
    cloudCoreProtected: !!t.cloudCoreProtected
  }]));

  // 原始带占位符的模板备份（每次动态重算时重新渲染）
  const RAW_PLAN_FEATS = HH.plans.map(p => [...p.feats]);
  const RAW_FAQ_ANS = HH.faqs.map(f => f.a);

  const UNLOCK_META = {
    free_forever: { label: '永久免费', short: '永久免费', cls: 'tag-free' },
    trial_then_paid: { label: '试后付费', short: '试后付费', cls: 'tag-trial' },
    paid_only: { label: '付费专享', short: '付费专享', cls: 'tag-paid' }
  };

  const sizeMB = s => { const m = /([\d.]+)\s*(GB|MB)/.exec(s || ''); return m ? (m[2] === 'GB' ? +m[1] * 1024 : +m[1]) : 0; };
  const fmtMB = mb => mb >= 1024 ? (mb / 1024).toFixed(2) + ' GB' : mb.toFixed(1) + ' MB';
  const fmtBytes = b => b >= 1024 * 1024 ? (b / (1024 * 1024)).toFixed(2) + ' MB' : Math.max(1, Math.round(b / 1024)) + ' KB';
  const fileName = t => 'Huahua-' + t.id.replace(/(^|-)(\w)/g, (_, a, b) => b.toUpperCase()) + '-' + t.ver + '-x64.exe';

  function safeHttpUrl(u) {
    if (!u || typeof u !== 'string') return '';
    const trimmed = u.trim();
    if (/^(https?:\/\/|\/)/i.test(trimmed)) return trimmed;
    return '';
  }

  // 安全渲染后端 SVG（放入 <img> data URI，浏览器严格禁用 SVG 内脚本执行）
  function svgToSafeImgSrc(rawSvg) {
    if (!rawSvg || typeof rawSvg !== 'string') return '';
    const cleaned = rawSvg
      .replace(/<script[\s\S]*?<\/script>/gi, '')
      .replace(/\son[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/gi, '')
      .replace(/javascript:/gi, '');
    return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(cleaned);
  }

  // 安全存储读取
  const storeGet = (k, d = '') => { try { const v = localStorage.getItem(k); return v === null ? d : v; } catch (e) { return d; } };
  const storeSet = (k, v) => { try { localStorage.setItem(k, v); } catch (e) { /* ignore */ } };
  const storeDel = k => { try { localStorage.removeItem(k); } catch (e) { /* ignore */ } };

  /* ───────── 状态中心 ───────── */
  const backend = {
    apiBase: storeGet('hh-api-base', '').replace(/\/+$/, ''),
    connected: false,
    probing: true,
    siteInfo: null,
    matrixSummary: null,
    antiCrackLevel: 'L2_CLOUD_CORE',
    catalog: null,
    serverRuleKeys: new Set()
  };

  const auth = {
    token: storeGet('hh-auth-token', ''),
    user: null,      // { id, username, displayName, role, phoneMasked, wechatBound, demo? }
    wallet: null,    // { currentTier, subPoints, topupPoints }
    demoMember: storeGet('hh-member', '') // 离线演示模式会员状态 '' | 'pro' | 'studio'
  };

  const downloaded = new Set();
  const pendingDownloads = { afterLogin: false };

  function isAdminUser() {
    return !!(auth.user && String(auth.user.role || '').toLowerCase() === 'admin');
  }

  function hasPaidMembership() {
    if (isAdminUser()) return true;
    const tier = String(auth.wallet?.currentTier || auth.user?.membershipTier || '').toLowerCase();
    if (tier && tier !== 'free') return true;
    if (!backend.connected && auth.demoMember) return true;
    return false;
  }

  function isToolUnlocked(t) {
    if (backend.connected && typeof t._serverAllowed === 'boolean') return t._serverAllowed;
    if (t.unlockTier === 'free_forever') return true;
    if (t.unlockTier === 'trial_then_paid') return true; // 试后付费允许免费试用或下载体验
    return hasPaidMembership();
  }

  function isToolStrictPaid(t) {
    return t.unlockTier === 'paid_only' && !isToolUnlocked(t);
  }

  /* ───────── 动态实时统计计算（零硬编码） ───────── */
  function computeMetrics() {
    const total = HH.tools.length;
    const free = HH.tools.filter(t => t.unlockTier === 'free_forever').length;
    const trial = HH.tools.filter(t => t.unlockTier === 'trial_then_paid').length;
    const paid = HH.tools.filter(t => t.unlockTier === 'paid_only').length;
    const standaloneList = HH.tools.filter(t => t.standalone);
    const freeStandalone = standaloneList.filter(t => t.unlockTier === 'free_forever').length;
    return { total, free, trial, paid, standalone: standaloneList.length, freeStandalone, standaloneList };
  }

  /* ───────── Toast 提示 ───────── */
  function toast(msg, icon = '🐾', ms = 3200) {
    const el = document.createElement('div');
    el.className = 'toast';
    el.innerHTML = `<i>${esc(icon)}</i><span>${esc(msg)}</span>`;
    $('#toasts').appendChild(el);
    setTimeout(() => { el.classList.add('out'); setTimeout(() => el.remove(), 300); }, ms);
  }

  /* ───────── 白天 / 黑夜切换 & 强调色微调 ───────── */
  const dayNightSwitch = $('#dayNightSwitch');
  const accentTrigger = $('#accentTrigger');
  const accentPopover = $('#accentPopover');
  const themeDots = $('#themeDots');

  themeDots.innerHTML = HH.accents.map(a =>
    `<button type="button" class="theme-dot" role="radio" data-accent-pick="${a.id}" style="--c:${a.swatch}" title="${esc(a.name)}" aria-label="${esc(a.name)}"></button>`
  ).join('');

  function setColorMode(mode, announce) {
    const m = mode === 'night' ? 'night' : 'day';
    document.documentElement.dataset.mode = m;
    $$('[data-color-mode]', dayNightSwitch).forEach(b => {
      const on = b.dataset.colorMode === m;
      b.classList.toggle('active', on);
      b.setAttribute('aria-pressed', String(on));
    });
    storeSet('hh-color-mode', m);
    AmbientCanvas.recolor();
    if (announce) toast(m === 'night' ? '已切换为黑夜深炭金猫模式' : '已切换为白天暖纸护眼模式', m === 'night' ? '🌙' : '☀️', 1900);
  }

  function setAccent(id, announce) {
    const item = HH.accents.find(a => a.id === id) || HH.accents[0];
    document.documentElement.dataset.accent = item.id;
    $$('.theme-dot', themeDots).forEach(d => {
      const on = d.dataset.accentPick === item.id;
      d.classList.toggle('active', on);
      d.setAttribute('aria-checked', String(on));
    });
    const sw = $('#accentSwatch');
    if (sw) sw.style.background = item.swatch;
    storeSet('hh-accent', item.id);
    AmbientCanvas.recolor();
    if (announce) toast(`已切换强调色为「${item.name}」`, '🎨', 1800);
  }

  dayNightSwitch.addEventListener('click', e => {
    const b = e.target.closest('[data-color-mode]');
    if (b) setColorMode(b.dataset.colorMode, true);
  });

  accentTrigger.addEventListener('click', e => {
    e.stopPropagation();
    const open = !accentPopover.classList.contains('show');
    accentPopover.classList.toggle('show', open);
    accentTrigger.setAttribute('aria-expanded', String(open));
  });

  themeDots.addEventListener('click', e => {
    const d = e.target.closest('[data-accent-pick]');
    if (d) {
      setAccent(d.dataset.accentPick, true);
      accentPopover.classList.remove('show');
      accentTrigger.setAttribute('aria-expanded', 'false');
    }
  });

  document.addEventListener('click', e => {
    if (!e.target.closest('.accent-menu-wrap')) {
      accentPopover.classList.remove('show');
      accentTrigger.setAttribute('aria-expanded', 'false');
    }
  });

  /* ───────── 全屏氛围画布：暖金星尘与微光猫爪印粒子 ───────── */
  const AmbientCanvas = (() => {
    const cv = $('#petals'), ctx = cv.getContext('2d');
    let W = 0, H = 0, dpr = 1, particles = [], palette = [], isNight = false;
    const mouse = { x: -999, y: -999 };
    const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;

    function resize() {
      dpr = Math.min(devicePixelRatio || 1, 2);
      W = cv.width = innerWidth * dpr;
      H = cv.height = innerHeight * dpr;
    }

    function recolor() {
      isNight = document.documentElement.dataset.mode === 'night';
      const cs = getComputedStyle(document.documentElement);
      const acc = cs.getPropertyValue('--accent').trim() || '#D9822B';
      palette = isNight
        ? ['#F9D581', acc, '#FFE8B6', '#F4B04A']
        : [acc, '#E8A53A', '#D99335', '#F0B85A'];
    }

    function spawn(initial) {
      const isPaw = Math.random() < 0.24;
      return {
        kind: isPaw ? 'paw' : 'star',
        x: Math.random() * W,
        y: initial ? Math.random() * H : H + 24 * dpr,
        s: (isPaw ? (5.5 + Math.random() * 5.5) : (1.6 + Math.random() * 3.0)) * dpr,
        vx: (Math.random() - .5) * .28 * dpr,
        vy: -(0.16 + Math.random() * 0.34) * dpr,
        r: (Math.random() - .5) * 0.7,
        vr: (Math.random() - .5) * 0.008,
        phase: Math.random() * Math.PI * 2,
        c: Math.floor(Math.random() * 4),
        baseA: isPaw ? (0.09 + Math.random() * 0.09) : (0.18 + Math.random() * 0.26)
      };
    }

    function drawPaw(s) {
      // 主肉垫
      ctx.beginPath();
      ctx.ellipse(0, s * .22, s * .48, s * .36, 0, 0, Math.PI * 2);
      ctx.fill();
      // 四个小猫趾
      const toes = [[-.52, -.24], [-.18, -.52], [.18, -.52], [.52, -.24]];
      for (const [tx, ty] of toes) {
        ctx.beginPath();
        ctx.arc(s * tx, s * ty, s * .19, 0, Math.PI * 2);
        ctx.fill();
      }
    }

    function drawStar(s) {
      ctx.beginPath();
      ctx.moveTo(0, -s);
      ctx.quadraticCurveTo(0, 0, s, 0);
      ctx.quadraticCurveTo(0, 0, 0, s);
      ctx.quadraticCurveTo(0, 0, -s, 0);
      ctx.quadraticCurveTo(0, 0, 0, -s);
      ctx.fill();
    }

    function tick() {
      ctx.clearRect(0, 0, W, H);
      for (const p of particles) {
        const dx = p.x - mouse.x * dpr, dy = p.y - mouse.y * dpr;
        const d2 = dx * dx + dy * dy, R = 110 * dpr;
        if (d2 < R * R && d2 > 1) {
          const dist = Math.sqrt(d2);
          const f = (1 - dist / R) * 1.3;
          p.x += (dx / dist) * f * dpr;
          p.y += (dy / dist) * f * dpr;
        }
        p.phase += 0.018;
        p.x += p.vx + Math.sin(p.phase) * 0.16 * dpr;
        p.y += p.vy;
        p.r += p.vr;

        if (p.y < -30 * dpr || p.x < -30 * dpr || p.x > W + 30 * dpr) {
          Object.assign(p, spawn(false));
        }

        const twinkle = 0.65 + 0.35 * Math.sin(p.phase * 1.4);
        ctx.save();
        ctx.translate(p.x, p.y);
        ctx.rotate(p.r);
        ctx.globalAlpha = p.baseA * twinkle * (isNight ? 1.15 : 0.92);
        ctx.fillStyle = palette[p.c % palette.length];
        if (p.kind === 'paw') drawPaw(p.s);
        else drawStar(p.s);
        ctx.restore();
      }
      requestAnimationFrame(tick);
    }

    function init() {
      resize();
      recolor();
      const count = reduce ? 0 : Math.round(Math.min(34, Math.max(16, innerWidth / 44)));
      particles = Array.from({ length: count }, () => spawn(true));
      addEventListener('resize', resize);
      addEventListener('pointermove', e => { mouse.x = e.clientX; mouse.y = e.clientY; }, { passive: true });
      if (count) tick();
    }
    return { init, recolor };
  })();

  /* ───────── 本地策略覆盖持久化（离线演示模式 / 后端未含 standaloneDownloadable 时的辅助存储） ───────── */
  function loadLocalPolicyOverrides() {
    try {
      const raw = storeGet('hh-local-policy-overrides', '');
      if (!raw) return {};
      const parsed = JSON.parse(raw);
      return parsed && typeof parsed === 'object' ? parsed : {};
    } catch (e) {
      return {};
    }
  }

  function saveLocalPolicyOverrides(map) {
    storeSet('hh-local-policy-overrides', JSON.stringify(map || {}));
  }

  function applyLocalPolicyOverrides(applyTier) {
    const ov = loadLocalPolicyOverrides();
    for (const t of HH.tools) {
      const item = ov[t.id];
      if (!item) continue;
      if (applyTier && UNLOCK_META[item.unlockTier]) t.unlockTier = item.unlockTier;
      if (typeof item.standalone === 'boolean') t.standalone = item.standalone;
      if (applyTier && typeof item.cloudCoreProtected === 'boolean') t.cloudCoreProtected = item.cloudCoreProtected;
    }
  }

  /* ───────── BackendBridge：真实前后端融合连接层 ───────── */
  async function apiFetch(path, opts = {}) {
    const url = (backend.apiBase || '') + path;
    const headers = Object.assign({ Accept: 'application/json' }, opts.headers || {});
    if (auth.token && !headers.Authorization) {
      headers.Authorization = 'Bearer ' + auth.token;
    }
    if (opts.json !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), opts.timeoutMs || 8000);
    try {
      const res = await fetch(url, {
        method: opts.method || (opts.json !== undefined ? 'POST' : 'GET'),
        headers,
        body: opts.json !== undefined ? JSON.stringify(opts.json) : opts.body,
        credentials: backend.apiBase ? 'omit' : 'same-origin',
        signal: ctrl.signal
      });
      clearTimeout(timer);
      const ct = res.headers.get('content-type') || '';
      let data = null;
      if (ct.includes('application/json')) {
        try { data = await res.json(); } catch (e) { data = null; }
      } else {
        data = await res.text().catch(() => '');
      }
      if (!res.ok) {
        return {
          ok: false,
          status: res.status,
          data,
          code: (data && (data.code || data.errorCode)) || '',
          error: (data && (data.error || data.message)) || `HTTP ${res.status}`
        };
      }
      return { ok: true, status: res.status, data };
    } catch (err) {
      clearTimeout(timer);
      return { ok: false, status: 0, data: null, code: 'NETWORK_ERROR', error: err.name === 'AbortError' ? '连接超时' : '网络不可达' };
    }
  }

  function updateConnectionUI() {
    const connPill = $('#connPill');
    const connText = $('#connText');
    const syncBadge = $('#storeSyncBadge');
    const footerStatus = $('#footerConnStatus');
    const baseLabel = backend.apiBase ? backend.apiBase : '同源实时后端';

    if (backend.probing) {
      connPill.classList.remove('live');
      connText.textContent = '正在探测后端…';
      if (syncBadge) { syncBadge.classList.remove('live'); syncBadge.textContent = '正在同步策略…'; }
      return;
    }

    if (backend.connected) {
      connPill.classList.add('live');
      connText.textContent = auth.user
        ? `已连接实时后端 (${backend.antiCrackLevel})`
        : '已连接实时后端 · 策略实时同步';
      if (syncBadge) {
        syncBadge.classList.add('live');
        syncBadge.textContent = isAdminUser()
          ? '🟢 实时后端 · 管理员可双向同步'
          : '🟢 已同步服务端权威收费矩阵';
      }
      if (footerStatus) {
        footerStatus.innerHTML = `<span style="color:var(--free);font-weight:700">● 已连接实时后端</span> · ${esc(baseLabel)} · 统一账号与策略实时生效`;
      }
    } else {
      connPill.classList.remove('live');
      connText.textContent = '静态预览模式 · 点击配置后端';
      if (syncBadge) {
        syncBadge.classList.remove('live');
        syncBadge.textContent = '🟡 离线预览模式（支持本地实时勾选）';
      }
      if (footerStatus) {
        footerStatus.innerHTML = `<span style="color:var(--trial);font-weight:700">● 离线静态预览模式</span> · 启动 core-engine 后可一键直连实时数据库`;
      }
    }
  }

  function applyPublicSiteInfo(site) {
    if (!site) return;
    backend.siteInfo = site;
    const rel = site.latestRelease;
    if (rel) {
      if (rel.fileName) HH.mainPackage.file = rel.fileName;
      if (rel.version) HH.mainPackage.ver = rel.version;
      if (rel.sizeBytes > 0) HH.mainPackage.size = fmtBytes(rel.sizeBytes);
      if (rel.sha256) HH.mainPackage.sha256 = rel.sha256;
    }
    updateMainPackageMeta();
  }

  function updateMainPackageMeta() {
    const p = HH.mainPackage;
    const pkgSizeEl = $('#heroPkgSize');
    if (pkgSizeEl) pkgSizeEl.textContent = p.size;
    const finalMeta = $('#finalMeta');
    if (finalMeta) {
      const loginHint = backend.siteInfo && backend.siteInfo.requireLoginToDownload ? ' · 需统一账号登录下载' : '';
      finalMeta.textContent = `${p.file} · ${p.size} · ${p.os}${loginHint}`;
    }
    const shaShort = $('#finalShaShort');
    if (shaShort) {
      if (p.sha256) {
        shaShort.textContent = p.sha256.length > 16 ? `${p.sha256.slice(0, 8)}…${p.sha256.slice(-8)}` : p.sha256;
      } else {
        shaShort.textContent = backend.connected ? '服务端实时校验就绪' : '连接后端动态获取';
      }
    }
  }

  async function syncMatrixFromServer() {
    if (!backend.connected) return false;

    // 未登录游客优先走只读脱敏的 /api/v1/entitlement/public-matrix；已登录用户走 /api/v1/entitlement/matrix
    let isPublicFeed = !auth.token;
    let res = await apiFetch(isPublicFeed ? '/api/v1/entitlement/public-matrix' : '/api/v1/entitlement/matrix', { timeoutMs: 4500 });
    if (!res.ok && !isPublicFeed) {
      isPublicFeed = true;
      res = await apiFetch('/api/v1/entitlement/public-matrix', { timeoutMs: 4500 });
    }
    if (!res.ok || !res.data || !Array.isArray(res.data.items)) return false;

    if (res.data.antiCrackLevel) {
      backend.antiCrackLevel = res.data.antiCrackLevel;
    }
    backend.matrixSummary = res.data.summary || null;
    backend.serverRuleKeys.clear();

    const localOv = loadLocalPolicyOverrides();
    let hasServerStandaloneField = false;

    for (const item of res.data.items) {
      const fid = item.featureId;
      backend.serverRuleKeys.add(fid);
      const t = T[fid];
      if (!t) continue;
      if (UNLOCK_META[item.unlockTier]) {
        t.unlockTier = item.unlockTier;
      }
      if (typeof item.standaloneDownloadable === 'boolean') {
        t.standalone = item.standaloneDownloadable;
        hasServerStandaloneField = true;
      }
      if (typeof item.cloudCoreProtected === 'boolean') {
        t.cloudCoreProtected = item.cloudCoreProtected;
      }
      if (typeof item.allowed === 'boolean') {
        t._serverAllowed = item.allowed;
      } else {
        delete t._serverAllowed;
      }
      t._statusLabel = item.statusLabel || item.tierLabel || '';
      if (typeof item.displayPriceNote === 'string') {
        t._displayPriceNote = item.displayPriceNote;
      }
      t._trialRemaining = typeof item.trialRemaining === 'number' ? item.trialRemaining : 10;
      t._trialTotal = typeof item.trialTotal === 'number' ? item.trialTotal : 10;
      t._upgradeHint = item.upgradeHint || '';
      t._reasonCode = item.reasonCode || '';
      t._enabled = item.enabled !== false;
    }

    // 若服务端暂未返回 standaloneDownloadable 字段，保留本地管理员在前端勾选的独立下载偏好
    if (!hasServerStandaloneField) {
      for (const t of HH.tools) {
        if (localOv[t.id] && typeof localOv[t.id].standalone === 'boolean') {
          t.standalone = localOv[t.id].standalone;
        }
      }
    }

    refreshAllViews();
    return true;
  }

  async function refreshSession() {
    if (!backend.connected || !auth.token) {
      if (backend.connected) { auth.user = null; auth.wallet = null; }
      renderAuthButton();
      return false;
    }
    let res = await apiFetch('/api/v1/portal/auth/me', { timeoutMs: 4000 });
    if (!res.ok && res.status === 404) {
      res = await apiFetch('/api/v1/auth/me', { timeoutMs: 4000 });
    }
    if (res.ok && res.data && res.data.user) {
      auth.user = res.data.user;
      auth.wallet = res.data.wallet || null;
      renderAuthButton();
      updateConnectionUI();
      return true;
    }
    if (res.status === 401 || res.status === 403) {
      auth.token = '';
      auth.user = null;
      auth.wallet = null;
      storeDel('hh-auth-token');
      renderAuthButton();
      updateConnectionUI();
    }
    return false;
  }

  async function fetchPayCatalog() {
    if (!backend.connected) return null;
    const res = await apiFetch('/api/v1/portal/pay/catalog', { timeoutMs: 4500 });
    if (res.ok && res.data && res.data.ok) {
      backend.catalog = res.data;
      return res.data;
    }
    return null;
  }

  async function probeAndSync(showToast) {
    backend.probing = true;
    updateConnectionUI();

    // file:// 协议或静态预览路径 (/apps/website/) 下未填写 apiBase 时直接进入离线静态预览，避免产生控制台 404
    const isStaticDevPath = !showToast && !backend.apiBase && (location.protocol === 'file:' || /\/apps\/website(\/|$)/.test(location.pathname));
    if (isStaticDevPath) {
      backend.probing = false;
      backend.connected = false;
      applyLocalPolicyOverrides(true);
      const savedDemo = storeGet('hh-demo-user', '');
      if (savedDemo) {
        try { auth.user = JSON.parse(savedDemo); } catch (e) { auth.user = null; }
      }
      updateConnectionUI();
      renderAuthButton();
      refreshAllViews();
      return false;
    }

    const res = await apiFetch('/api/v1/site/public-info', { timeoutMs: 2600 });
    if (res.ok && res.data && res.data.ok && res.data.site) {
      backend.probing = false;
      backend.connected = true;
      applyPublicSiteInfo(res.data.site);
      await refreshSession();
      await syncMatrixFromServer();
      fetchPayCatalog();
      updateConnectionUI();
      if (showToast) toast('已成功连接实时后端并同步 45 项策略矩阵', '🟢');
      return true;
    }

    backend.probing = false;
    backend.connected = false;
    applyLocalPolicyOverrides(true);
    // 离线模式下恢复本地演示登录态
    const savedDemo = storeGet('hh-demo-user', '');
    if (savedDemo) {
      try { auth.user = JSON.parse(savedDemo); } catch (e) { auth.user = null; }
    }
    updateConnectionUI();
    renderAuthButton();
    refreshAllViews();
    if (showToast) toast('未检测到运行中的后端服务，已切换为离线静态预览模式', '🟡');
    return false;
  }

  /* ───────── 内置产品 Mock 截图（含精致金渐层小猫桌宠预览） ───────── */
  const rnd = (seed => () => (seed = (seed * 9301 + 49297) % 233280) / 233280)(7);
  function chartSVG(pts, h = 120) {
    const w = 300, step = w / (pts.length - 1);
    const d = pts.map((v, i) => `${i ? 'L' : 'M'}${(i * step).toFixed(1)} ${(h - v * h * .85 - 6).toFixed(1)}`).join(' ');
    return `<svg class="m-chart" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none"><path class="area" d="${d} L${w} ${h} L0 ${h}Z"/><path class="ln2" d="M0 ${h * .55} L${w} ${h * .45}"/><path class="ln" d="${d}"/></svg>`;
  }

  function miniGoldenCatSVG() {
    return `<svg viewBox="0 0 120 112" style="width:100%;height:100%">
      <ellipse cx="58" cy="103" rx="30" ry="5" fill="rgba(60,36,12,0.18)"/>
      <path d="M82 88 C100 86, 108 72, 103 60 C100 54, 93 56, 94 62 C96 70, 90 78, 80 80 Z" fill="#DA8E28" stroke="#76420F" stroke-width="2"/>
      <path d="M32 88 C32 68, 42 60, 58 60 C74 60, 84 68, 84 88 C84 98, 74 101, 58 101 C42 101, 32 98, 32 88 Z" fill="#EBAA42" stroke="#76420F" stroke-width="2"/>
      <ellipse cx="58" cy="84" rx="15" ry="13" fill="#FFF5DF"/>
      <path d="M28 36 L23 13 C22.5 10, 25.5 8.5, 28 10 L45 20 Z" fill="#DA8F28" stroke="#76420F" stroke-width="2"/>
      <path d="M88 36 L93 13 C93.5 10, 90.5 8.5, 88 10 L71 20 Z" fill="#DA8F28" stroke="#76420F" stroke-width="2"/>
      <path d="M30 31 L27 16 L40 23 Z" fill="#F6A6B2"/><path d="M86 31 L89 16 L76 23 Z" fill="#F6A6B2"/>
      <ellipse cx="58" cy="46" rx="32" ry="26" fill="#F4C15D" stroke="#76420F" stroke-width="2"/>
      <ellipse cx="45" cy="56" rx="13" ry="9" fill="#FFF5DE"/><ellipse cx="71" cy="56" rx="13" ry="9" fill="#FFF5DE"/>
      <ellipse cx="58" cy="61" rx="14" ry="8" fill="#FFF8E8"/>
      <path d="M49 24 L52 33 M58 22 L58 33 M67 24 L64 33" stroke="#9B5614" stroke-width="2.2" stroke-linecap="round" opacity="0.72"/>
      <circle cx="45" cy="45" r="7.5" fill="#1FA86B" stroke="#4D2B0D" stroke-width="1.6"/>
      <circle cx="71" cy="45" r="7.5" fill="#1FA86B" stroke="#4D2B0D" stroke-width="1.6"/>
      <circle cx="45" cy="45" r="4.2" fill="#16211B"/><circle cx="71" cy="45" r="4.2" fill="#16211B"/>
      <circle cx="43" cy="43" r="1.9" fill="#FFF"/><circle cx="69" cy="43" r="1.9" fill="#FFF"/>
      <path d="M55 53 L61 53 L58 56.5 Z" fill="#F07B93"/>
      <path d="M58 56.5 C58 60, 53 61, 50.5 58.5 M58 56.5 C58 60, 63 61, 65.5 58.5" fill="none" stroke="#6E3B10" stroke-width="1.8" stroke-linecap="round"/>
    </svg>`;
  }

  function mock(type, small) {
    const cls = `mock${small ? ' sm' : ''}`;
    const L = (w, acc) => `<div class="m-line${acc ? ' m-acc' : ''}" style="width:${w}%"></div>`;
    switch (type) {
      case 'dash': return `<div class="${cls}"><div class="m-row" style="margin-bottom:8px">${['今日工时|7.5h', '待办|6', '已完成|12', '本月收入|¥8.2k'].map(s => { const [a, b] = s.split('|'); return `<div class="m-box m-kpi" style="flex:1">${a}<b>${b}</b></div>`; }).join('')}</div><div class="m-row" style="height:120px"><div class="m-box" style="flex:2">${chartSVG([.3, .5, .4, .7, .55, .8, .65, .9])}</div><div class="m-box m-col" style="flex:1">${L(80, 1)}${L(60)}${L(90)}${L(50)}${L(70)}${L(40)}</div></div></div>`;
      case 'wallet': return `<div class="${cls}"><div class="m-row" style="height:100%"><div class="m-col" style="flex:1"><div class="m-wallet">会员积分<b>12,680</b><small>永久积分 3,200 · 冻结 120</small></div><div class="m-box m-col">${L(90)}${L(70, 1)}${L(80)}</div></div><div class="m-box" style="flex:1;display:flex;flex-direction:column;justify-content:flex-end">近 7 日消耗<div class="m-bars">${[40, 65, 30, 80, 55, 90, 70].map((v, i) => `<i style="height:${v}%;animation-delay:${i * 60}ms"></i>`).join('')}</div></div></div></div>`;
      case 'canvas': return `<div class="${cls}"><div class="m-canvas"></div><svg style="position:absolute;inset:0;width:100%;height:100%"><path d="M90 60 C 150 60, 150 120, 210 120 M90 60 C 140 60, 150 170, 200 175 M260 125 C 300 125, 300 70, 340 70" fill="none" stroke="var(--gc)" stroke-width="1.6" stroke-dasharray="4 4"/></svg><div class="m-node" style="left:14px;top:34px">🧩 Skill 节点<i></i></div><div class="m-node" style="left:190px;top:94px;animation-delay:.1s">🎨 角色生图<i></i></div><div class="m-node" style="left:180px;top:150px;animation-delay:.2s">🎬 生视频<i></i></div><div class="m-node" style="left:330px;top:44px;animation-delay:.3s">🎙 配音<i></i></div><span class="m-cursor" style="--c:#E2952C;left:120px;top:150px">花花</span><span class="m-cursor" style="--c:#7C5CFF;left:300px;top:130px;animation-delay:-3s">影策</span></div>`;
      case 'chat': return `<div class="${cls}"><div class="m-col" style="height:100%;justify-content:flex-end"><div class="m-bubble">第 12 集的 BGM 换成紧张一点的 🎵</div><div class="m-bubble me" style="animation-delay:.15s">收到，已匹配 3 首候选，正在铺到时间线…</div><div class="m-bubble" style="animation-delay:.3s">片尾黑边帮我也检查一下</div><div class="m-bubble me" style="animation-delay:.45s">✓ 已完成：检测到 2 处黑帧，00:41:12 / 01:02:07</div></div></div>`;
      case 'doc': return `<div class="${cls} m-doc"><div class="m-row" style="height:100%"><div class="m-box m-col" style="width:28%">${L(80, 1)}${L(70)}${L(85)}${L(60)}${L(75)}${L(50)}</div><div class="m-box" style="flex:1"><h5>第 3 场 · 夜 · 内 · 总裁办公室</h5><p style="width:92%"></p><p class="h" style="width:60%"></p><p style="width:85%"></p><p style="width:96%"></p><p class="h" style="width:45%"></p><p style="width:78%"></p><p style="width:88%"></p><p class="h" style="width:52%"></p><p style="width:70%"></p></div></div></div>`;
      case 'chart': return `<div class="${cls}"><div class="m-row" style="margin-bottom:8px">${['收藏|+12.4%', '热度|98.2w', '预约|3,208'].map(s => { const [a, b] = s.split('|'); return `<div class="m-box m-kpi" style="flex:1">${a}<b>${b}</b></div>`; }).join('')}</div><div class="m-box" style="height:140px">${chartSVG([.2, .35, .3, .5, .45, .62, .58, .75, .7, .92])}</div></div>`;
      case 'list': return `<div class="${cls}"><div class="m-col">${[['on', 88, '完成'], ['on', 72, '完成'], ['', 64, '进行中'], ['', 80, '排队'], ['', 56, '排队'], ['', 70, '排队']].map((r, i) => `<div class="m-check" style="animation-delay:${i * 60}ms"><span class="c ${r[0]}"></span><div class="m-line" style="max-width:${r[1]}%"></div><span class="st">${r[2]}</span></div>`).join('')}</div></div>`;
      case 'table': return `<div class="${cls}"><div class="m-box m-table" style="padding:0">${[['剧集', '负责人', '进度', '状态'], ['《闪婚总裁》', '花花', 90, '交付'], ['《重生之我是剪辑》', '影策', 64, '剪辑'], ['《龙王归来》', '小鲸', 40, '配音'], ['《逆袭千金》', '阿策', 78, '审片'], ['《星河漫剧》', '花花', 22, '分镜']].map((r, i) => `<div class="tr"><span style="color:var(--ink)">${r[0]}</span><span>${r[1]}</span>${i ? `<div class="pg"><b style="width:${r[2]}%"></b></div>` : `<span>${r[2]}</span>`}<span>${r[3]}</span></div>`).join('')}</div></div>`;
      case 'video': return `<div class="${cls}"><div class="m-video"><div class="box" style="left:22%;right:22%;bottom:8px;height:26px"></div><span class="sub">你以为我真的会离开吗？</span></div><div class="m-scrub"><b></b><i style="left:18%"></i><i style="left:42%"></i><i style="left:67%"></i><i style="left:83%"></i></div><div class="m-ruler" style="margin-top:8px"><span>00:00</span><span>00:30</span><span>01:00</span><span>01:30</span><span>02:00</span></div></div>`;
      case 'heat': { const cells = Array.from({ length: 60 }, (_, i) => `<i style="opacity:${(.12 + rnd() * .88).toFixed(2)};animation-delay:${i * 12}ms"></i>`).join(''); return `<div class="${cls}"><div class="m-row" style="margin-bottom:8px;justify-content:space-between"><span>平台 × 题材 热力矩阵</span><span style="color:var(--gc);font-weight:700">蓝海：复仇 × 60 集</span></div><div class="m-heat">${cells}</div></div>`; }
      case 'timeline': return `<div class="${cls}"><div class="m-video" style="height:74px;margin-bottom:10px"><span class="sub" style="bottom:8px;font-size:10px">EP12 · 00:41:12:08</span></div><div class="m-ruler"><span>00:00</span><span>00:10</span><span>00:20</span><span>00:30</span><span>00:40</span></div><div style="position:relative"><span class="m-playhead"></span><div class="m-track"><span class="m-clip" style="left:1%;width:30%"></span><span class="m-clip" style="left:32%;width:22%;animation-delay:.1s"></span><span class="m-clip" style="left:55%;width:40%;animation-delay:.2s"></span></div><div class="m-track"><span class="m-clip b" style="left:1%;width:54%"></span><span class="m-clip b" style="left:56%;width:39%;animation-delay:.15s"></span></div><div class="m-track"><span class="m-clip t" style="left:4%;width:16%"></span><span class="m-clip t" style="left:24%;width:20%;animation-delay:.1s"></span><span class="m-clip t" style="left:50%;width:14%;animation-delay:.2s"></span><span class="m-clip t" style="left:70%;width:22%;animation-delay:.3s"></span></div></div></div>`;
      case 'flow': return `<div class="${cls}"><div class="m-row" style="justify-content:space-between"><span>SOP 规范 → 影策无限画布节点图</span><span style="color:var(--gc);font-weight:700">一键合成导入</span></div><div class="m-flow">${[['🧩', 'Skill', 'done'], ['🎞', '分集', 'done'], ['✂', '裁剪', 'run'], ['🖼', '封面', ''], ['🚀', '成片', '']].map((s, i) => `${i ? '<span class="m-arrow">→</span>' : ''}<div class="m-step ${s[2]}" style="animation-delay:${i * 80}ms"><span>${s[0]}</span>${s[1]}</div>`).join('')}</div><div class="m-box" style="margin-top:20px">${L(68, 1)}</div></div>`;
      case 'grid': return `<div class="${cls}"><div class="m-thumbs">${Array.from({ length: 10 }, (_, i) => `<i data-n="EP${String(i + 1).padStart(2, '0')}" style="--a:${20 + (i * 17) % 60}%;animation-delay:${i * 40}ms"></i>`).join('')}</div></div>`;
      case 'wave': return `<div class="${cls}"><div class="m-row" style="margin-bottom:8px;justify-content:space-between"><span>🎙 角色：霸总 · 情绪：压迫感</span><span style="color:var(--gc);font-weight:700">▶ 00:07 / 00:12</span></div><div class="m-box" style="height:88px;margin-bottom:8px"><div class="m-wave">${Array.from({ length: 64 }, (_, i) => `<i style="height:${(20 + Math.abs(Math.sin(i * .5) * 60) + rnd() * 20).toFixed(0)}%;animation-delay:${(i % 8) * 90}ms"></i>`).join('')}</div></div><div class="m-row">${['紧张', '温柔', '悬疑', '热血'].map((s, i) => `<div class="m-box" style="flex:1;text-align:center;${i === 0 ? 'box-shadow:0 0 0 1.5px var(--gc);color:var(--gc);font-weight:700' : ''}">${s}</div>`).join('')}</div></div>`;
      case 'pet': return `<div class="${cls}"><div class="m-desk"><div class="win"></div><div class="bar"></div></div><div class="m-pet">${miniGoldenCatSVG()}</div></div>`;
      case 'game': return `<div class="${cls}"><div class="m-row" style="justify-content:space-between"><span>🏆 团队排行榜 · 2048</span><span style="color:var(--gc);font-weight:700">金渐层花花 12,480</span></div><div class="m-game">${[2, 4, 8, 16, '', 32, 64, 2, 128, '', 256, 4, 512, 1024, '', 2048].map((v, i) => `<i style="animation-delay:${i * 30}ms;${v ? `background:color-mix(in srgb,var(--gc) ${Math.min(90, Math.log2(v || 1) * 8)}%,var(--surface));${Math.log2(v || 1) > 6 ? 'color:#fff' : ''}` : ''}">${v}</i>`).join('')}</div></div>`;
      default: return `<div class="${cls}"></div>`;
    }
  }
  const shot = (t, small) => `<div class="aw-bar"><span class="aw-dots"><i></i><i></i><i></i></span><span class="aw-title">${esc(t.name)}</span><span></span></div>${mock(t.mock, small)}`;

  /* ───────── Hero 产品预览窗口 ───────── */
  const awSide = $('#awSide'), awGrid = $('#awGrid');
  let awIdx = 0, awTimer = null, awUser = false;
  awSide.innerHTML = HH.groups.map((g, i) =>
    `<button type="button" data-i="${i}" style="--gc:${g.color}" title="${esc(g.name)}"><span class="ico">${g.icon}</span><span class="lbl">${esc(g.name)}</span><i class="progress"></i></button>`
  ).join('') + `<div class="sep"><b><img class="brand-logo-img xs" src="assets/brand/huahua-logo-128.png" alt="" />金渐层花花</b>45 项工具 · 前后端策略同步</div>`;

  function awShow(i) {
    awIdx = i;
    const g = HH.groups[i];
    $$('button', awSide).forEach((b, j) => {
      b.classList.toggle('active', j === i);
      const p = $('.progress', b);
      p.classList.remove('run');
      void p.offsetWidth;
      if (j === i && !awUser) p.classList.add('run');
    });
    $('#awGroup').textContent = g.name;
    $('#awEn').textContent = g.en;
    awGrid.style.setProperty('--gc', g.color);
    awGrid.innerHTML = HH.tools.filter(t => t.g === g.id).slice(0, 6).map((t, k) =>
      `<div class="aw-card" data-open="${esc(t.id)}" style="animation-delay:${k * 45}ms"><div class="i">${esc(t.icon)}</div><b>${esc(t.name)}</b><small>${esc(t.tagline)}</small></div>`
    ).join('');
  }
  function awAuto() { clearInterval(awTimer); if (!awUser) awTimer = setInterval(() => awShow((awIdx + 1) % HH.groups.length), 4200); }
  awSide.addEventListener('click', e => { const b = e.target.closest('button'); if (!b) return; awUser = true; clearInterval(awTimer); awShow(+b.dataset.i); });
  $('#awSearchBtn').addEventListener('click', () => openPalette());
  $('#awMode').addEventListener('click', e => {
    const el = e.currentTarget;
    const local = el.textContent.includes('本机');
    el.textContent = local ? '☁ 云端服务器' : '🖥 本机微内核';
    toast(local ? '已切换到云端协同预览：多人画布与五渠道支付已就绪' : `已切回本机微内核：${HH.tools.length} 项模块随时待命`, local ? '☁' : '🖥');
  });
  awShow(0); awAuto();

  // 3D 视差
  const hv = $('.hero-visual'), aw = $('#appWindow');
  hv.addEventListener('pointermove', e => {
    const r = hv.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width - .5, y = (e.clientY - r.top) / r.height - .5;
    aw.style.transform = `rotateY(${x * 6}deg) rotateX(${-y * 4.5}deg)`;
  });
  hv.addEventListener('pointerleave', () => { aw.style.transform = ''; });

  /* ───────── 金渐层小猫交互式桌宠 ───────── */
  const pet = $('#heroPet'), bubble = $('#petBubble');
  const petLines = [
    '喵~ 今天剪几集？',
    `我是金渐层花花，${HH.tools.length} 款工具随时待命！`,
    '第 12 集剪映草稿导出好啦，快审片喵~',
    '点顶栏 ☀️/🌙 可以一键切换白天暖纸和黑夜深炭哦！',
    '管理员点「⚙ 付费配置」可以自由勾选免费/付费项目喵~',
    `我有 ${HH.brand.petsCount - 1} 位桌宠小伙伴，免费抱我回家！`
  ];
  let petIdx = 0;
  function pokePet() {
    pet.classList.remove('jump');
    void pet.offsetWidth;
    pet.classList.add('jump', 'talk');
    bubble.textContent = petLines[++petIdx % petLines.length];
    clearTimeout(pet._t);
    pet._t = setTimeout(() => pet.classList.remove('talk'), 2600);
    if (petIdx % petLines.length === petLines.length - 1) {
      setTimeout(() => openTool('desktop-pet'), 850);
    }
  }
  pet.addEventListener('click', pokePet);
  pet.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pokePet(); } });

  addEventListener('pointermove', e => {
    const r = pet.getBoundingClientRect();
    if (!r.width) return;
    const dx = e.clientX - (r.left + r.width * .48);
    const dy = e.clientY - (r.top + r.height * .42);
    const d = Math.hypot(dx, dy) || 1;
    const k = Math.min(2.6, d / 95);
    $$('.cat-pupil', pet).forEach(p => {
      p.style.transform = `translate(${(dx / d * k).toFixed(2)}px, ${(dy / d * k).toFixed(2)}px)`;
    });
  }, { passive: true });

  /* ───────── 模型跑马灯 ───────── */
  const mq = HH.models.map(m => `<span>${esc(m)}</span>`).join('');
  $('#marquee').innerHTML = mq + mq;

  /* ───────── 动态视图同步刷新（核心） ───────── */
  function fillTemplate(str, m) {
    return String(str)
      .replace(/\{total\}/g, m.total)
      .replace(/\{free\}/g, m.free)
      .replace(/\{trial\}/g, m.trial)
      .replace(/\{paid\}/g, m.paid)
      .replace(/\{standalone\}/g, m.standalone)
      .replace(/\{freeSA\}/g, m.freeStandalone);
  }

  function renderMetrics() {
    const m = computeMetrics();
    $$('[data-total]').forEach(el => { el.textContent = m.total; });
    const setNum = (id, v) => { const el = $(id); if (el) { el.dataset.count = v; el.textContent = v; } };
    setNum('#heroFree', m.free);
    setNum('#heroTrial', m.trial);
    setNum('#heroPaid', m.paid);
    setNum('#heroStandalone', m.standalone);
    setNum('#statTotal', m.total);
    setNum('#statFree', m.free);
    setNum('#statStandalone', m.standalone);
    setNum('#statPlugins', HH.brand.pluginsCount);
    setNum('#statPets', HH.brand.petsCount);

    const metaDesc = document.querySelector('meta[name=description]');
    if (metaDesc) {
      metaDesc.content = `花花工具箱：${m.total} 项短剧与漫剧工具（${m.free} 款永久免费、${m.trial} 款试后付费、${m.paid} 款付费专享、${m.standalone} 款独立下载），前后端自由配置，一次注册全端通用。`;
    }
    const palIn = $('#paletteInput');
    if (palIn) palIn.placeholder = `搜索全部 ${m.total} 项工具…`;
  }

  function renderBento() {
    $('#bento').innerHTML = HH.groups.map((g, i) => {
      const list = HH.tools.filter(t => t.g === g.id);
      const freeN = list.filter(t => t.unlockTier === 'free_forever').length;
      const heroMock = i === 0 ? `<div class="bento-hero-mock" style="--gc:${g.color}"><div class="d-shot" style="border-radius:16px">${shot(T['yingce-collab-canvas'], true)}</div></div>` : '';
      return `<button type="button" class="bento-card" data-group="${esc(g.id)}" style="--gc:${g.color}">
        <div class="bento-top"><span class="bento-ico">${esc(g.icon)}</span><span class="bento-count"><b>${list.length}</b>项工具 · ${freeN} 项永久免费</span></div>
        <h3>${esc(g.name)}<small>${esc(g.en)}</small></h3><p>${esc(g.desc)}</p>
        <div class="bento-tags">${list.slice(0, i === 0 ? 6 : 5).map(t => `<span>${esc(t.icon)} ${esc(t.name)}</span>`).join('')}</div>
        <span class="bento-arrow">→</span>${heroMock}</button>`;
    }).join('');
  }
  $('#bento').addEventListener('click', e => {
    const c = e.target.closest('.bento-card');
    if (!c) return;
    storeState.group = c.dataset.group;
    renderStore();
    $('#store').scrollIntoView({ behavior: 'smooth' });
  });

  // 鼠标光晕（通用）
  document.addEventListener('pointermove', e => {
    const c = e.target.closest && e.target.closest('.bento-card, .tool-card');
    if (!c) return;
    const r = c.getBoundingClientRect();
    c.style.setProperty('--mx', `${e.clientX - r.left}px`);
    c.style.setProperty('--my', `${e.clientY - r.top}px`);
  }, { passive: true });

  /* ───────── 软件库 ───────── */
  const storeState = { group: 'all', filter: 'all', q: '' };
  const matchFilter = (t, f) =>
    f === 'all' ||
    (f === 'free_forever' && t.unlockTier === 'free_forever') ||
    (f === 'trial_then_paid' && t.unlockTier === 'trial_then_paid') ||
    (f === 'paid_only' && t.unlockTier === 'paid_only') ||
    (f === 'standalone' && t.standalone);
  const matchQ = (t, q) => !q || [t.id, t.name, t.tagline, t.desc, G[t.g].name, ...(t.feats || [])].join(' ').toLowerCase().includes(q.toLowerCase());
  const hl = (s, q) => {
    const safe = esc(s);
    if (!q) return safe;
    const eq = esc(q);
    const i = safe.toLowerCase().indexOf(eq.toLowerCase());
    return i < 0 ? safe : safe.slice(0, i) + '<mark>' + safe.slice(i, i + eq.length) + '</mark>' + safe.slice(i + eq.length);
  };

  function badges(t, max = 9) {
    const b = [];
    const um = UNLOCK_META[t.unlockTier] || UNLOCK_META.free_forever;
    if (t.badge) b.push(`<span class="tag tag-new">${esc(t.badge)}</span>`);
    b.push(`<span class="tag ${um.cls}">${esc(um.label)}</span>`);
    if (t.standalone) b.push(`<span class="tag tag-dl">⬇ 独立下载</span>`);
    if (t.cloudCoreProtected) b.push(`<span class="tag tag-cloud">☁ 云端保护</span>`);
    if (t.credit) b.push(`<span class="tag tag-soft">AI 积分</span>`);
    return b.slice(0, max).join('');
  }

  function renderStore() {
    const base = HH.tools.filter(t => matchFilter(t, storeState.filter) && matchQ(t, storeState.q));
    const counts = { all: base.length };
    HH.groups.forEach(g => { counts[g.id] = base.filter(t => t.g === g.id).length; });

    $('#groupTabs').innerHTML = [{ id: 'all', name: '全部分组', icon: '✦', color: 'var(--ink)' }, ...HH.groups].map(g =>
      `<button type="button" class="tab${storeState.group === g.id ? ' active' : ''}" data-group="${esc(g.id)}" style="--gc:${g.color}">${esc(g.icon)} ${esc(g.name)}<span class="n">${counts[g.id]}</span></button>`
    ).join('');

    $$('#filterChips .chip').forEach(c => c.classList.toggle('active', c.dataset.filter === storeState.filter));

    const list = base.filter(t => storeState.group === 'all' || t.g === storeState.group);
    $('#toolGrid').innerHTML = list.map((t, i) => {
      const goText = t.standalone && t.unlockTier === 'free_forever'
        ? '免费下载'
        : (t.unlockTier === 'paid_only' && !isToolUnlocked(t) ? '会员解锁' : '查看详情');
      return `<article class="tool-card" tabindex="0" data-open="${esc(t.id)}" style="--gc:${G[t.g].color};animation-delay:${Math.min(i, 12) * 30}ms">
        <div class="tc-head"><span class="tc-ico">${esc(t.icon)}</span><div class="tc-badges">${badges(t, 3)}</div></div>
        <h3>${hl(t.name, storeState.q)}</h3><p>${hl(t.tagline, storeState.q)}</p>
        <div class="tc-foot"><span>${esc(G[t.g].name)} · v${esc(t.ver)}</span><span class="go">${goText} →</span></div></article>`;
    }).join('');

    $('#emptyState').hidden = list.length > 0;
    const scope = storeState.group === 'all' ? '全部分组' : G[storeState.group].name;
    $('#resultCount').innerHTML = `${esc(scope)} · 共 <b>${list.length}</b> 项${storeState.q ? `，关键词「${esc(storeState.q)}」` : ''}`;
  }

  $('#groupTabs').addEventListener('click', e => { const b = e.target.closest('.tab'); if (b) { storeState.group = b.dataset.group; renderStore(); } });
  $('#filterChips').addEventListener('click', e => { const b = e.target.closest('.chip'); if (b) { storeState.filter = b.dataset.filter; renderStore(); } });
  let qT;
  $('#storeSearch').addEventListener('input', e => { clearTimeout(qT); qT = setTimeout(() => { storeState.q = e.target.value.trim(); renderStore(); }, 110); });
  $('#resetFilters').addEventListener('click', () => { Object.assign(storeState, { group: 'all', filter: 'all', q: '' }); $('#storeSearch').value = ''; renderStore(); });

  $('#toolGrid').addEventListener('pointermove', e => {
    const c = e.target.closest('.tool-card'); if (!c) return;
    const r = c.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width - .5, y = (e.clientY - r.top) / r.height - .5;
    c.style.transform = `perspective(800px) rotateX(${-y * 4.5}deg) rotateY(${x * 5.5}deg) translateY(-4px)`;
  });
  $('#toolGrid').addEventListener('pointerout', e => { const c = e.target.closest('.tool-card'); if (c && !c.contains(e.relatedTarget)) c.style.transform = ''; });
  $('#toolGrid').addEventListener('keydown', e => { if (e.key === 'Enter') { const c = e.target.closest('.tool-card'); if (c) openTool(c.dataset.open); } });

  /* ───────── 独立下载中心（实时跟随 standalone 开关刷新） ───────── */
  let dlFilter = 'all';
  const selected = new Set();

  function renderDL() {
    const sw = $('#dlSwitch');
    const saAll = HH.tools.filter(t => t.standalone);
    const counts = {
      all: saAll.length,
      free_forever: saAll.filter(t => t.unlockTier === 'free_forever').length,
      trial_then_paid: saAll.filter(t => t.unlockTier === 'trial_then_paid').length,
      paid_only: saAll.filter(t => t.unlockTier === 'paid_only').length
    };
    // 清理不再属于 standalone 的勾选
    for (const id of [...selected]) {
      if (!T[id] || !T[id].standalone) selected.delete(id);
    }

    $$('button', sw).forEach(b => {
      $('span', b).textContent = counts[b.dataset.dl] ?? 0;
      b.classList.toggle('active', b.dataset.dl === dlFilter);
    });
    const act = $('button.active', sw), ind = $('.dl-switch-ind', sw);
    if (act && ind) { ind.style.left = act.offsetLeft + 'px'; ind.style.width = act.offsetWidth + 'px'; }

    const orderRank = { free_forever: 0, trial_then_paid: 1, paid_only: 2 };
    const list = saAll
      .filter(t => dlFilter === 'all' || t.unlockTier === dlFilter)
      .sort((a, b) => (orderRank[a.unlockTier] ?? 9) - (orderRank[b.unlockTier] ?? 9));

    if (!list.length) {
      $('#dlList').innerHTML = `<div class="empty" style="grid-column:1/-1;padding:36px 0"><div class="empty-pet">🐾</div><p>该分类下暂未上架独立下载软件，点击右上角「⚙ 付费配置」可随时开启任意工具的独立下载。</p></div>`;
      syncBatch();
      return;
    }

    $('#dlList').innerHTML = list.map((t, i) => {
      const um = UNLOCK_META[t.unlockTier] || UNLOCK_META.free_forever;
      const sel = selected.has(t.id);
      const ok = isToolUnlocked(t);
      const free = t.unlockTier === 'free_forever';
      const pkgSize = t.size && t.size !== '内置' ? t.size : '独立轻包 · 12.0 MB';
      return `<div class="dl-item${sel ? ' selected' : ''}" style="--gc:${G[t.g].color};animation-delay:${Math.min(i, 12) * 28}ms">
        <button type="button" class="check${sel ? ' on' : ''}${ok ? '' : ' lock'}" data-check="${esc(t.id)}" aria-label="选择 ${esc(t.name)}" ${ok ? '' : 'title="付费专享软件，开通会员后可批量下载"'}><svg viewBox="0 0 16 16"><path d="M3.5 8.5l3 3 6-6.5"/></svg></button>
        <span class="tc-ico">${esc(t.icon)}</span>
        <div class="dl-info" data-open="${esc(t.id)}"><b>${esc(t.name)} <span class="tag ${um.cls}">${esc(um.label)}</span></b><small>${esc(t.tagline)}</small><div class="meta">v${esc(t.ver)} · ${esc(pkgSize)} · Windows x64</div></div>
        ${ok
          ? `<button type="button" class="btn ${free ? 'btn-free' : 'btn-accent'} btn-sm dl-btn" data-dl-id="${esc(t.id)}"><i class="fillbar"></i>${downloaded.has(t.id) ? '重新下载' : free ? '免费下载' : t.unlockTier === 'trial_then_paid' ? '试用下载' : '会员下载'}</button>`
          : `<button type="button" class="btn btn-ink btn-sm dl-btn" data-buy="${esc(t.tier === 'studio' ? 'studio' : 'pro_y')}" data-tool="${esc(t.id)}">开通解锁</button>`}
      </div>`;
    }).join('');
    tasks.filter(k => !k.done).forEach(k => updateBtns(k.id, k.p, false));
    syncBatch();
  }

  function syncBatch() {
    const mb = [...selected].reduce((s, id) => s + (sizeMB(T[id]?.size) || 12), 0);
    $('#batchCount').textContent = selected.size;
    $('#batchSize').textContent = fmtMB(mb);
    $('#batchBar').classList.toggle('show', selected.size > 0);
  }
  $('#dlSwitch').addEventListener('click', e => { const b = e.target.closest('button'); if (b) { dlFilter = b.dataset.dl; renderDL(); } });
  $('#dlList').addEventListener('click', e => {
    const c = e.target.closest('[data-check]');
    if (c) {
      const t = T[c.dataset.check];
      if (!isToolUnlocked(t)) { toast('付费专享软件需开通会员后才能下载', '🔒'); return; }
      selected.has(t.id) ? selected.delete(t.id) : selected.add(t.id);
      renderDL();
      return;
    }
    const d = e.target.closest('[data-dl-id]');
    if (d) startDownload(T[d.dataset.dlId]);
  });
  $('#batchClear').addEventListener('click', () => { selected.clear(); renderDL(); });
  $('#batchGo').addEventListener('click', () => {
    const ids = [...selected];
    ids.forEach((id, i) => setTimeout(() => startDownload(T[id]), i * 240));
    toast(`已加入 ${ids.length} 个独立软件下载任务`, '⬇');
    selected.clear();
    renderDL();
  });
  addEventListener('resize', () => renderDL());

  /* ───────── 会员方案 & 对比表 & FAQ（动态刷新） ───────── */
  function renderPlansAndFaq() {
    const m = computeMetrics();
    $('#plans').innerHTML = HH.plans.map((p, i) => {
      const feats = RAW_PLAN_FEATS[i].map(f => fillTemplate(f, m));
      return `<div class="plan reveal in${p.hot ? ' hot' : ''}" style="transition-delay:${i * 60}ms">
        ${p.hot ? '<span class="plan-ribbon">最受欢迎 · 省 ¥139</span>' : ''}
        <h3>${esc(p.name)}</h3><p class="plan-sub">${esc(p.points)}</p>
        <div class="plan-price"><span class="cur">¥</span><b>${p.price}</b><span>${esc(p.unit)}</span></div>
        <div class="plan-kpis"><div><b>${esc(p.discount)}</b><small>算力</small></div><div><b>${p.editors}人</b><small>协作</small></div><div><b>${p.tasks}</b><small>并发</small></div></div>
        <ul>${feats.map(f => `<li>${esc(f)}</li>`).join('')}</ul>
        ${p.price ? `<button type="button" class="btn ${p.hot ? 'btn-ink' : 'btn-ghost'}" data-buy="${esc(p.id)}">立即开通</button>` : `<button type="button" class="btn btn-ghost" data-action="download-main">免费下载</button>`}
      </div>`;
    }).join('');

    $('#packs').innerHTML = HH.packs.map(p =>
      `<button type="button" class="pack" data-pack-id="${esc(p.id)}"><b>¥${p.price}</b>${esc(p.name)}<em>${esc(p.bonus)}</em><span class="tag tag-soft">${esc(p.badge)}</span></button>`
    ).join('');

    const rows = [
      ['永久免费 + 试后付费工具', `${m.free} 永久免费 + ${m.trial} 试用`, `全部 ${m.total} 项`, `全部 ${m.total} 项`, `全部 ${m.total} 项`],
      ['核心付费专享（当前 ' + m.paid + ' 项）', 'n', 'y', 'y', 'y'],
      ['独立软件下载（当前 ' + m.standalone + ' 款）', `${m.freeStandalone} 款免费`, '全部支持', '全部支持', '全部支持'],
      ['统一账号官网 + 桌面端互通', 'y', 'y', 'y', 'y'],
      ['AI 算力折扣', '原价', '9.0 折', '8.0 折', '7.5 折'],
      ['赠送积分', '100', '1,000/月', '15,000', '60,000'],
      ['画布协作人数', '2', '8', '16', '50'],
      ['离线租约', '7 天', '30 天', '30 天', '30 天'],
      ['对账后台与付费策略管控', 'n', 'n', 'n', 'y']
    ];
    const cell = v => v === 'y' ? '<span class="y">✓</span>' : v === 'n' ? '<span class="n">—</span>' : esc(v);
    $('#compareBody').innerHTML = `<div><table><thead><tr><th>权益</th>${HH.plans.map(p => `<th>${esc(p.name)}</th>`).join('')}</tr></thead><tbody>${rows.map(r => `<tr><td>${esc(r[0])}</td>${r.slice(1).map(v => `<td>${cell(v)}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;

    // 保留当前展开的 FAQ 索引
    const openIdx = Math.max(0, $$('.faq-item').findIndex(x => x.classList.contains('open')));
    $('#faqList').innerHTML = HH.faqs.map((f, i) =>
      `<div class="faq-item reveal in${i === openIdx ? ' open' : ''}"><button type="button" class="faq-q" aria-expanded="${i === openIdx}">${esc(f.q)}<i></i></button><div class="faq-a"><div><p>${esc(fillTemplate(RAW_FAQ_ANS[i], m))}</p></div></div></div>`
    ).join('');
  }

  $('#packs').addEventListener('click', e => {
    const btn = e.target.closest('[data-pack-id]');
    if (!btn) return;
    openCheckout(btn.dataset.packId, null);
  });

  // 卡密兑换（连接后端走真实 /api/v1/membership/redeem）
  const redeem = $('#redeemInput');
  redeem.addEventListener('input', () => {
    let v = redeem.value.toUpperCase().replace(/[^A-Z0-9-]/g, '');
    redeem.value = v.slice(0, 24);
  });
  $('#redeemBtn').addEventListener('click', async () => {
    const code = redeem.value.trim().toUpperCase();
    if (code.length < 8) {
      const r = redeem.parentElement;
      r.classList.remove('shake'); void r.offsetWidth; r.classList.add('shake');
      toast('请输入有效的卡密编码，例如 HH-XXXX-XXXX-XXXX', '⚠');
      return;
    }
    if (backend.connected) {
      if (!auth.token) {
        toast('请先登录统一账号后再兑换卡密', '🔑');
        openAuthModal('login');
        return;
      }
      const res = await apiFetch('/api/v1/membership/redeem', { json: { code } });
      if (res.ok) {
        redeem.value = '';
        await refreshSession();
        await syncMatrixFromServer();
        toast('卡密兑换成功！权益与积分已实时到账', '🎁', 4200);
      } else {
        toast(res.error || '卡密兑换失败，请核对卡密是否正确', '⚠', 3800);
      }
      return;
    }
    toast('当前为离线静态预览模式：卡密格式已校验通过，连接后端后可真实入账', '🎁', 3600);
    redeem.value = '';
  });
  redeem.addEventListener('keydown', e => { if (e.key === 'Enter') $('#redeemBtn').click(); });

  $('#compareToggle').addEventListener('click', () => {
    const c = $('.compare');
    c.classList.toggle('open');
    $('#compareToggle').firstChild.textContent = c.classList.contains('open') ? '收起权益对比 ' : '展开完整权益对比 ';
  });

  $('#faqList').addEventListener('click', e => {
    const q = e.target.closest('.faq-q');
    if (!q) return;
    const it = q.parentElement, open = !it.classList.contains('open');
    $$('.faq-item').forEach(x => { x.classList.remove('open'); $('.faq-q', x).setAttribute('aria-expanded', 'false'); });
    if (open) { it.classList.add('open'); q.setAttribute('aria-expanded', 'true'); }
  });

  $('#timeline').innerHTML = HH.changelog.map(c =>
    `<li class="tl-item reveal"><div class="tl-date"><b>v${esc(c.ver)}</b><small>${esc(c.date)}</small></div><div class="tl-card"><h4>${esc(c.title)}</h4><ul>${c.items.map(i => `<li>${esc(i)}</li>`).join('')}</ul></div></li>`
  ).join('');

  /* ───────── 统一刷新入口 ───────── */
  let currentDrawerToolId = null;
  let currentDrawerSig = '';
  function toolDrawerSig(t) {
    return t ? [t.id, t.unlockTier, t.standalone, t.cloudCoreProtected, isToolUnlocked(t), t._trialRemaining, auth.user?.role].join('|') : '';
  }
  function refreshAllViews() {
    renderMetrics();
    renderBento();
    renderStore();
    renderDL();
    renderPlansAndFaq();
    updateMainPackageMeta();
    setMode($('.modes').dataset.mode || 'local');
    if (drawer.classList.contains('show') && currentDrawerToolId) {
      const sig = toolDrawerSig(T[currentDrawerToolId]);
      if (sig !== currentDrawerSig) openTool(currentDrawerToolId, false);
    }
  }

  /* ───────── 真实安装包下载 & 反机器人校验 ───────── */
  const tasks = [];
  const dlCenter = $('#dlCenter'), dlPanel = $('#dlPanel');

  function renderTasks() {
    const ul = $('#dlTasks');
    ul.innerHTML = tasks.length ? tasks.map(k =>
      `<li class="dl-task${k.done ? ' done' : ''}"><span class="i">${esc(k.icon)}</span><div><b>${esc(k.name)}<span>${k.done ? '✓ 完成' : Math.floor(k.p) + '%'}</span></b><div class="bar"><i style="width:${k.p}%"></i></div><small>${esc(k.file)} · ${esc(k.size)}${k.demo ? ' · 预览' : ''}</small></div></li>`
    ).join('') : '<li class="dl-empty">还没有下载任务</li>';
    const active = tasks.filter(k => !k.done).length;
    $('#dlBadge').textContent = active || tasks.length;
    dlCenter.classList.toggle('active', tasks.length > 0);
  }

  function pushTask(k) {
    tasks.unshift(k);
    renderTasks();
    const fab = $('#dlFab');
    fab.classList.remove('bump'); void fab.offsetWidth; fab.classList.add('bump');
  }

  function updateBtns(id, p, done) {
    $$(`[data-dl-id="${id}"]`).forEach(b => {
      b.style.setProperty('--p', p / 100);
      const label = done ? '✓ 已下载' : `下载中 ${Math.floor(p)}%`;
      b.lastChild.nodeType === 3 ? (b.lastChild.textContent = label) : b.append(label);
      b.toggleAttribute('disabled', !done);
      if (done) setTimeout(() => { if (b.lastChild) b.lastChild.textContent = '重新下载'; b.style.setProperty('--p', 0); }, 2400);
    });
  }

  function triggerBrowserDownload(url, name) {
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  const dlHistory = (() => {
    try { const arr = JSON.parse(storeGet('hh-dl-history', '[]')); return Array.isArray(arr) ? arr : []; }
    catch (e) { return []; }
  })();
  function recordDownloadHistory(entry) {
    dlHistory.unshift({ ...entry, at: new Date().toLocaleTimeString('zh-CN', { hour12: false }) });
    if (dlHistory.length > 20) dlHistory.length = 20;
    storeSet('hh-dl-history', JSON.stringify(dlHistory));
  }

  async function startDownload(t) {
    if (!t) return;
    if (tasks.some(k => k.id === t.id && !k.done)) { toast('该软件正在下载中…', '⏳'); return; }
    if (isToolStrictPaid(t)) { openCheckout(t.tier === 'studio' ? 'studio' : 'pro_y', t); return; }
    const pkgSize = t.size && t.size !== '内置' ? t.size : '12.0 MB';

    // 1. 显式 CDN 地址直链
    if (t.downloadUrl) {
      const fn = t.downloadUrl.split('/').pop();
      const k = { id: t.id, name: t.name, icon: t.icon, file: fn, size: pkgSize, p: 100, done: true, demo: false };
      pushTask(k);
      triggerBrowserDownload(t.downloadUrl, fn);
      downloaded.add(t.id);
      recordDownloadHistory({ toolId: t.id, name: t.name, icon: t.icon, file: fn, size: pkgSize, sha256: '' });
      toast(`开始下载「${t.name}」(${fn})`, '⬇', 3200);
      return;
    }

    // 2. 实时后端模式：对接真实 GET /api/v1/site/download/tool?id=<id>（动态校验策略并输出真实可解压 ZIP + SHA-256）
    if (backend.connected) {
      const fnFallback = `Huahua-${t.id.replace(/(^|-)(\w)/g, (_, __, b) => b.toUpperCase())}-portable-win64.zip`;
      const k = { id: t.id, name: t.name, icon: t.icon, file: fnFallback, size: '打包中…', p: 24, done: false, demo: false };
      pushTask(k);
      updateBtns(t.id, 28, false);
      try {
        const headers = {};
        if (auth.token) headers.Authorization = 'Bearer ' + auth.token;
        const url = (backend.apiBase || '') + '/api/v1/site/download/tool?id=' + encodeURIComponent(t.id);
        const res = await fetch(url, { method: 'GET', headers, credentials: backend.apiBase ? 'omit' : 'same-origin' });
        if (res.status === 402 || res.status === 401) {
          tasks.shift(); renderTasks();
          updateBtns(t.id, 0, true);
          const errJson = await res.json().catch(() => null);
          toast((errJson && errJson.error) || '该独立软件需开通会员后下载', '🔒', 3800);
          openCheckout(t.tier === 'studio' ? 'studio' : 'pro_y', t);
          return;
        }
        if (!res.ok) {
          tasks.shift(); renderTasks();
          updateBtns(t.id, 0, true);
          const errJson = await res.json().catch(() => null);
          toast((errJson && errJson.error) || `下载失败 (HTTP ${res.status})`, '⚠', 3800);
          return;
        }
        k.p = 74; updateBtns(t.id, 74, false); renderTasks();
        const blob = await res.blob();
        const cd = res.headers.get('content-disposition') || '';
        const fnMatch = /filename="?([^";]+)"?/i.exec(cd);
        const finalName = (fnMatch && fnMatch[1]) || fnFallback;
        const sha = res.headers.get('x-huahua-package-sha256') || '';
        const actualSize = fmtBytes(blob.size);
        k.file = finalName;
        k.size = actualSize;
        const blobUrl = URL.createObjectURL(blob);
        triggerBrowserDownload(blobUrl, finalName);
        setTimeout(() => URL.revokeObjectURL(blobUrl), 60000);
        k.p = 100; k.done = true; downloaded.add(t.id);
        updateBtns(t.id, 100, true); renderTasks();
        recordDownloadHistory({ toolId: t.id, name: t.name, icon: t.icon, file: finalName, size: actualSize, sha256: sha });
        toast(`「${t.name}」便携独立包已下载${sha ? ` · SHA-256 ${sha.slice(0, 8)}…` : ''}`, '✅', 3800);
        return;
      } catch (err) {
        tasks.shift(); renderTasks();
        updateBtns(t.id, 0, true);
        toast('下载请求中断，请检查网络连接', '⚠');
        return;
      }
    }

    // 3. 离线静态预览模式：浏览器端原生生成真实可解压的标准 ZIP 启动包！
    if (window.HHSandbox && typeof window.HHSandbox.buildOfflineToolZip === 'function') {
      const pkg = window.HHSandbox.buildOfflineToolZip(t);
      const actualSize = fmtBytes(pkg.blob.size);
      const k = { id: t.id, name: t.name, icon: t.icon, file: pkg.fileName, size: actualSize, p: 45, done: false, demo: false };
      pushTask(k);
      updateBtns(t.id, 55, false);
      setTimeout(() => {
        const blobUrl = URL.createObjectURL(pkg.blob);
        triggerBrowserDownload(blobUrl, pkg.fileName);
        setTimeout(() => URL.revokeObjectURL(blobUrl), 60000);
        k.p = 100; k.done = true; downloaded.add(t.id);
        updateBtns(t.id, 100, true); renderTasks();
        recordDownloadHistory({ toolId: t.id, name: t.name, icon: t.icon, file: pkg.fileName, size: actualSize, sha256: '' });
        toast(`「${t.name}」便携独立启动包 (${pkg.fileName}) 已下载`, '✅', 3600);
      }, 360);
      return;
    }
  }

  async function downloadMain(humanPassToken = '') {
    const p = HH.mainPackage;

    // 实时后端模式：走真实 /api/v1/site/download/latest（遵守登录门控 & 反机器人保护）
    if (backend.connected) {
      if (backend.siteInfo?.requireLoginToDownload && !auth.token) {
        pendingDownloads.afterLogin = true;
        toast('管理员已开启「登录下载」，请先登录或注册统一账号（一次注册全端通用）', '🔑', 3800);
        openAuthModal('login');
        return;
      }
      if (!humanPassToken && backend.siteInfo?.antiBot?.enabled && backend.siteInfo?.antiBot?.requireOnDownload) {
        openAntiBotModal('download', tok => downloadMain(tok));
        return;
      }

      const k = { id: 'main-' + Date.now(), name: p.name, icon: '🐱', file: p.file, size: p.size, p: 18, done: false, demo: false };
      pushTask(k);
      try {
        const headers = {};
        if (auth.token) headers.Authorization = 'Bearer ' + auth.token;
        if (humanPassToken) headers['X-Human-Pass-Token'] = humanPassToken;
        const url = (backend.apiBase || '') + '/api/v1/site/download/latest?surface=website';
        const res = await fetch(url, { method: 'GET', headers, credentials: backend.apiBase ? 'omit' : 'same-origin' });
        if (res.status === 401) {
          tasks.shift(); renderTasks();
          pendingDownloads.afterLogin = true;
          toast('请先登录统一账号后继续下载安装包', '🔑');
          openAuthModal('login');
          return;
        }
        const ct = res.headers.get('content-type') || '';
        if (!res.ok) {
          tasks.shift(); renderTasks();
          const errJson = ct.includes('application/json') ? await res.json().catch(() => null) : null;
          if (errJson && (errJson.code === 'HUMAN_CHECK_REQUIRED' || errJson.code === 'HUMAN_TOKEN_INVALID')) {
            openAntiBotModal('download', tok => downloadMain(tok));
            return;
          }
          toast((errJson && errJson.error) || `下载失败 (HTTP ${res.status})`, '⚠', 4000);
          return;
        }
        k.p = 70; renderTasks();
        const blob = await res.blob();
        const blobUrl = URL.createObjectURL(blob);
        triggerBrowserDownload(blobUrl, p.file);
        setTimeout(() => URL.revokeObjectURL(blobUrl), 60000);
        k.p = 100; k.done = true; renderTasks();
        recordDownloadHistory({ toolId: '__main__', name: p.name, icon: '🐱', file: p.file, size: p.size, sha256: p.sha256 || '' });
        toast(`正在下载 ${p.file}（${p.size}）`, '⬇', 3600);
      } catch (err) {
        tasks.shift(); renderTasks();
        toast('下载请求被中断，请检查网络或后端连接', '⚠');
      }
      return;
    }

    // 离线静态预览模式：直接下载本地 build/dist 真实安装器
    const k = { id: 'main-' + Date.now(), name: p.name, icon: '🐱', file: p.file, size: p.size, p: 0, done: false, demo: false };
    let ok = false;
    if (location.protocol === 'file:') ok = true;
    else {
      try { const r = await fetch(p.url, { method: 'HEAD' }); ok = r.ok; } catch (e) { ok = false; }
    }
    if (ok) {
      triggerBrowserDownload(p.url, p.file);
      k.p = 100; k.done = true; pushTask(k);
      recordDownloadHistory({ toolId: '__main__', name: p.name, icon: '🐱', file: p.file, size: p.size, sha256: p.sha256 || '' });
      toast(`开始下载 ${p.file}（${p.size}）`, '⬇');
    } else {
      k.demo = true; pushTask(k);
      const t0 = performance.now();
      (function s(n) {
        const x = Math.min(1, (n - t0) / 2400);
        k.p = x * 100; renderTasks();
        if (x < 1) requestAnimationFrame(s);
        else { k.done = true; renderTasks(); toast('未找到本地安装包文件，请先运行 packaging/build-installer.ps1 或连接实时后端', 'ℹ', 4200); }
      })(t0);
    }
  }

  document.addEventListener('click', e => {
    if (e.target.closest('[data-action="download-main"]')) downloadMain();
    if (e.target.closest('[data-open-policy]')) { e.preventDefault(); openPolicyModal(); }
    const oa = e.target.closest('[data-open-auth]');
    if (oa) { e.preventDefault(); openAuthModal(oa.dataset.openAuth || 'login'); }
  });

  $('#copyShaBtn').addEventListener('click', () => {
    const sha = HH.mainPackage.sha256 || '';
    if (!sha) {
      toast('连接运行中的 core-engine 后自动从 /api/v1/site/public-info 实时读取安装包 SHA-256 校验码', 'ℹ', 3800);
      return;
    }
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(sha).then(() => toast('已复制完整 SHA-256 校验码', '✓')).catch(() => toast(sha, '📋', 5000));
    } else {
      toast('SHA-256: ' + sha, '📋', 5000);
    }
  });

  $('#dlFab').addEventListener('click', () => dlPanel.classList.toggle('show'));
  $('#dlClearDone').addEventListener('click', () => { for (let i = tasks.length - 1; i >= 0; i--) if (tasks[i].done) tasks.splice(i, 1); renderTasks(); if (!tasks.length) dlPanel.classList.remove('show'); });
  document.addEventListener('click', e => { if (!e.target.closest('#dlCenter')) dlPanel.classList.remove('show'); });

  /* ───────── 人机验证弹窗（对接 /api/v1/site/antibot/*） ───────── */
  const antibotModal = $('#antibotModal'), antibotCard = $('#antibotCard');
  let abCallback = null, abChallenge = null, abScene = 'download';

  async function openAntiBotModal(scene, onVerified) {
    abScene = scene || 'download';
    abCallback = onVerified;
    abChallenge = null;
    antibotCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-ab-close aria-label="关闭">✕</button><div class="co-head"><h3>安全人机验证</h3><p>正在生成安全校验题…</p></div>`;
    antibotModal.classList.add('show');
    lock(true);

    const res = await apiFetch('/api/v1/site/antibot/challenge', { json: { scene: abScene } });
    if (!res.ok || !res.data || !res.data.challenge) {
      antibotCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-ab-close aria-label="关闭">✕</button><div class="co-head"><h3>安全验证加载失败</h3><p>${esc(res.error || '请稍后重试')}</p></div><button type="button" class="btn btn-ink" style="width:100%;margin-top:14px" data-ab-close>关闭</button>`;
      return;
    }
    abChallenge = res.data.challenge;
    const imgSrc = svgToSafeImgSrc(abChallenge.imageSvg);
    antibotCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-ab-close aria-label="关闭">✕</button>
      <div class="co-head"><h3>安全人机验证</h3><p>${esc(abChallenge.prompt || '请完成校验后继续下载')}</p></div>
      <div style="margin:14px 0;text-align:center;background:#fff;padding:10px;border-radius:12px;border:1px solid var(--line)">${imgSrc ? `<img src="${imgSrc}" alt="验证码" style="max-width:100%;height:auto;margin:0 auto" />` : ''}</div>
      <div id="abErr"></div>
      <div class="field"><label>请输入图中计算答案</label><div class="field-row"><input id="abAnswer" placeholder="输入答案" autocomplete="off" /><button type="button" class="btn btn-soft btn-sm" id="abRefreshBtn">换一张</button></div></div>
      <button type="button" class="btn btn-accent" style="width:100%" id="abSubmitBtn">验证并继续</button>`;
    setTimeout(() => { const inp = $('#abAnswer'); if (inp) inp.focus(); }, 60);
  }

  function closeAntiBotModal() {
    antibotModal.classList.remove('show');
    syncBodyLock();
  }

  antibotModal.addEventListener('click', async e => {
    if (e.target === antibotModal || e.target.closest('[data-ab-close]')) return closeAntiBotModal();
    if (e.target.closest('#abRefreshBtn')) { openAntiBotModal(abScene, abCallback); return; }
    if (e.target.closest('#abSubmitBtn') && abChallenge) {
      const ans = ($('#abAnswer')?.value || '').trim();
      if (!ans) { $('#abErr').innerHTML = `<div class="auth-err">请输入答案</div>`; return; }
      const res = await apiFetch('/api/v1/site/antibot/verify', {
        json: { challengeId: abChallenge.challengeId, scene: abScene, answer: ans }
      });
      if (res.ok && res.data && res.data.humanPassToken) {
        const tok = res.data.humanPassToken;
        closeAntiBotModal();
        if (abCallback) abCallback(tok);
      } else {
        $('#abErr').innerHTML = `<div class="auth-err">${esc(res.error || '校验未通过，请重试')}</div>`;
      }
    }
  });
  antibotModal.addEventListener('keydown', e => {
    if (e.key === 'Enter' && e.target.id === 'abAnswer') { e.preventDefault(); $('#abSubmitBtn')?.click(); }
  });

  /* ───────── 详情抽屉 ───────── */
  const drawer = $('#drawer'), scrim = $('#scrim');
  function lock(on) { document.body.classList.toggle('locked', on); }
  function syncBodyLock() {
    const anyOpen = drawer.classList.contains('show') || checkout.classList.contains('show') || authModal.classList.contains('show') || policyModal.classList.contains('show') || antibotModal.classList.contains('show');
    lock(anyOpen);
  }

  function openTool(id, push = true) {
    const t = T[id];
    if (!t) return;
    currentDrawerToolId = id;
    currentDrawerSig = toolDrawerSig(t);
    const g = G[t.g];
    const um = UNLOCK_META[t.unlockTier] || UNLOCK_META.free_forever;
    drawer.style.setProperty('--gc', g.color);
    const related = HH.tools.filter(x => x.g === t.g && x.id !== t.id).slice(0, 5);
    const free = t.unlockTier === 'free_forever';
    const trial = t.unlockTier === 'trial_then_paid';
    const unlocked = isToolUnlocked(t);
    const pkgSize = t.size && t.size !== '内置' ? t.size : '12.0 MB';

    let price, ctas;
    if (free) {
      price = `<b class="free">永久免费</b>${t.credit ? 'AI 生成按积分计费 · 自备 Key 零扣分' : '不扣试用次数，开箱即用'}`;
      ctas = t.standalone
        ? `<button type="button" class="btn btn-ghost" data-action="download-main">完整套件</button><button type="button" class="btn btn-free dl-btn" data-dl-id="${esc(t.id)}"><i class="fillbar"></i>免费下载 · ${esc(pkgSize)}</button>`
        : `<button type="button" class="btn btn-accent" data-action="download-main">下载套件立即使用</button>`;
    } else if (trial) {
      const rem = typeof t._trialRemaining === 'number' ? `（剩余试用 ${t._trialRemaining}/${t._trialTotal || 10} 次）` : '（每机可免费试用）';
      price = `<b class="trial">试后付费</b>${esc('先试用满意再付费' + rem)}`;
      ctas = t.standalone
        ? `<button type="button" class="btn btn-ghost" data-buy="pro_y" data-tool="${esc(t.id)}">开通会员</button><button type="button" class="btn btn-accent dl-btn" data-dl-id="${esc(t.id)}"><i class="fillbar"></i>试用下载 · ${esc(pkgSize)}</button>`
        : `<button type="button" class="btn btn-ghost" data-action="download-main">下载套件试用</button><button type="button" class="btn btn-ink" data-buy="pro_y" data-tool="${esc(t.id)}">开通会员解锁</button>`;
    } else if (unlocked) {
      price = `<b class="free">✓ 已解锁（付费专享）</b>您的会员或管理员权益已生效`;
      ctas = t.standalone
        ? `<button type="button" class="btn btn-ghost" data-action="download-main">完整套件</button><button type="button" class="btn btn-accent dl-btn" data-dl-id="${esc(t.id)}"><i class="fillbar"></i>会员下载 · ${esc(pkgSize)}</button>`
        : `<button type="button" class="btn btn-accent" data-action="download-main">下载套件立即使用</button>`;
    } else {
      const planLabel = t.tier === 'studio' ? '团队旗舰版 ¥999/年' : '专业会员 ¥39/月起';
      price = `<b>${planLabel}</b>${t.cloudCoreProtected ? '核心商业资产受云端加密保护，开通即解锁' : '开通会员或一机一码后立即解锁'}`;
      ctas = `<button type="button" class="btn btn-ghost" data-action="download-main">下载全功能套件</button><button type="button" class="btn btn-ink" data-buy="${esc(t.tier === 'studio' ? 'studio' : 'pro_y')}" data-tool="${esc(t.id)}">立即开通解锁</button>`;
    }

    const hasSandbox = !!(window.HHSandbox && window.HHSandbox.hasDemo(t));
    if (window.HHSandbox) window.HHSandbox.cleanup();
    const previewHTML = hasSandbox
      ? `<div class="aw-bar"><span class="aw-dots"><i></i><i></i><i></i></span><span class="aw-title">${esc(t.name)}</span><span class="sb-pill">✨ 可交互体验</span></div><div class="sb-host" id="drawerSandboxRoot"></div>`
      : shot(t);

    $('#drawerBody').innerHTML = `
      <div class="d-hero">
        <div class="d-crumb"><i></i>${esc(g.name)} <span>/</span> ${esc(g.en)}</div>
        <div class="d-title"><span class="tc-ico">${esc(t.icon)}</span><h2 id="drawerTitle">${esc(t.name)}</h2></div>
        <p class="d-tagline">${esc(t.tagline)}</p>
        <div class="d-badges">${badges(t)}</div>
        <div class="d-shot">${previewHTML}</div>
      </div>
      <div class="d-body">
        <h4>软件介绍</h4><p class="d-desc">${esc(t.desc)}</p>
        <h4>功能亮点</h4><div class="d-feats">${t.feats.map((f, i) => `<div class="d-feat" style="animation-delay:${i * 55}ms"><span>${String(i + 1).padStart(2, '0')}</span>${esc(f)}</div>`).join('')}</div>
        <h4>版本与商业策略</h4><div class="d-specs">
          <div><small>当前版本</small><b>v${esc(t.ver)}</b></div>
          <div><small>独立下载</small><b>${t.standalone ? esc('已上架 · ' + pkgSize) : '套件内置'}</b></div>
          <div><small>收费策略</small><b>${esc(um.label)}</b></div>
          <div><small>系统要求</small><b>Win10 / 11 x64</b></div>
          <div><small>防破解保护</small><b>${t.cloudCoreProtected ? '☁ 云端加密保护' : '本地可运行'}</b></div>
          <div><small>AI 算力</small><b>${t.credit ? '按积分计费' : '不消耗积分'}</b></div>
        </div>
        <div style="margin-top:16px"><button type="button" class="btn btn-soft btn-xs" data-open-policy>⚙ 在策略面板调整此工具收费/独立下载</button></div>
        ${related.length ? `<h4>同组软件</h4><div class="d-related">${related.map(r => { const rm = UNLOCK_META[r.unlockTier] || UNLOCK_META.free_forever; return `<button type="button" data-open="${esc(r.id)}"><span>${esc(r.icon)}</span>${esc(r.name)}<span class="tag ${rm.cls}">${esc(rm.label)}</span></button>`; }).join('')}</div>` : ''}
      </div>
      <div class="d-cta"><div class="price">${price}</div>${ctas}</div>`;

    $('.drawer-scroll').scrollTop = 0;
    if (hasSandbox) window.HHSandbox.mount($('#drawerSandboxRoot'), t, { toast });
    const k = tasks.find(x => x.id === t.id && !x.done);
    if (k) updateBtns(t.id, k.p, false);
    drawer.classList.add('show');
    scrim.classList.add('show');
    syncBodyLock();
    if (push && location.hash !== '#tool/' + id) history.pushState(null, '', '#tool/' + id);
    setTimeout(() => $('.drawer-close').focus({ preventScroll: true }), 50);
  }

  function closeDrawer(push = true) {
    if (!drawer.classList.contains('show')) return;
    if (window.HHSandbox) window.HHSandbox.cleanup();
    drawer.classList.remove('show');
    scrim.classList.remove('show');
    currentDrawerToolId = null;
    syncBodyLock();
    if (push && location.hash.startsWith('#tool/')) history.pushState(null, '', location.pathname + location.search);
  }

  drawer.addEventListener('click', e => {
    if (e.target.closest('[data-close]')) closeDrawer();
    const d = e.target.closest('[data-dl-id]');
    if (d) startDownload(T[d.dataset.dlId]);
  });
  scrim.addEventListener('click', () => closeDrawer());
  document.addEventListener('click', e => {
    const o = e.target.closest('[data-open]');
    if (o && !e.target.closest('[data-check]')) { e.preventDefault(); openTool(o.dataset.open); }
    const b = e.target.closest('[data-buy]');
    if (b) { e.stopPropagation(); openCheckout(b.dataset.buy, b.dataset.tool ? T[b.dataset.tool] : null); }
  });
  addEventListener('popstate', () => { const m = /^#tool\/(.+)$/.exec(location.hash); m ? openTool(m[1], false) : closeDrawer(false); });

  /* ───────── 统一账号弹窗（登录 / 注册 / 微信扫码绑手机 / 后端设置） ───────── */
  const authModal = $('#authModal'), authCard = $('#authCard');
  const authUI = {
    tab: 'login',       // 'login' | 'register' | 'wechat'
    accountTab: 'overview', // 'overview' | 'orders' | 'lease' | 'downloads'
    orders: null,
    ordersLoading: false,
    leaseData: null,
    leaseLoading: false,
    leaseErr: '',
    loginSub: 'password', // 'password' | 'sms'
    smsCooldown: 0,
    smsTimer: null,
    wxPollTimer: null,
    wxState: '',
    wxMode: '',
    wxQrImg: '',
    wxMockAvailable: false,
    wxNeedBind: false,
    wxBindToken: '',
    wxNickname: '',
    err: '',
    okMsg: ''
  };

  function clearWxPolling() {
    if (authUI.wxPollTimer) { clearInterval(authUI.wxPollTimer); authUI.wxPollTimer = null; }
  }

  function renderAuthButton() {
    const btn = $('#authBtn');
    if (!btn) return;
    if (auth.user) {
      const rawName = String(auth.user.displayName || auth.user.username || '已登录').trim();
      // 去掉如 "系统管理员 (admin)" 括号后缀，避免截断成 "系统管理员 (a"
      const cleanName = rawName.replace(/\s*[（(][^）)]*[）)]\s*$/, '').trim() || auth.user.username || rawName;
      const shortName = cleanName.length > 5 ? cleanName.slice(0, 5) + '…' : cleanName;
      const adm = isAdminUser();
      btn.classList.add('logged-in');
      btn.classList.toggle('is-admin', adm);
      btn.innerHTML = `<i class="role-dot"></i><span>${esc(shortName)}${adm ? '·管' : ''}</span>`;
      btn.title = `${rawName}（${adm ? '管理员' : '统一账号'}），点击查看账号或退出`;
    } else {
      btn.classList.remove('logged-in', 'is-admin');
      btn.textContent = '登录 / 注册';
      btn.title = '统一账号登录或注册，官网与客户端全通用';
    }
  }

  function openAuthModal(tab = 'login') {
    authUI.tab = tab;
    authUI.err = '';
    authUI.okMsg = '';
    clearWxPolling();
    renderAuthModal();
    authModal.classList.add('show');
    syncBodyLock();
    if (!auth.user && tab === 'wechat' && backend.connected) {
      startWeChatQR();
    }
  }

  function closeAuthModal() {
    clearWxPolling();
    authModal.classList.remove('show');
    syncBodyLock();
  }

  function renderBackendSettingHTML() {
    return `<details class="api-box"${!backend.connected ? ' open' : ''}>
      <summary>🔌 后端连接配置（当前：${backend.connected ? '已连接实时后端' : '离线静态预览模式'}）</summary>
      <div class="api-inner">
        <div class="field">
          <label>core-engine 服务地址（同源部署留空即可，本地默认 http://127.0.0.1:18660）</label>
          <div class="field-row">
            <input id="apiBaseInput" value="${esc(backend.apiBase)}" placeholder="留空表示同源，或填 http://127.0.0.1:18660" />
            <button type="button" class="btn btn-ink btn-sm" id="testApiBtn">连接</button>
          </div>
          <div class="api-quick">
            <button type="button" data-api-preset="">同源地址</button>
            <button type="button" data-api-preset="http://127.0.0.1:18660">本机 18660</button>
            <button type="button" data-api-preset="http://127.0.0.1:8080">云端 8080</button>
          </div>
        </div>
      </div>
    </details>`;
  }

  async function loadAccountOrders() {
    if (!backend.connected || !auth.token) { authUI.orders = []; renderAuthModal(); return; }
    authUI.ordersLoading = true;
    renderAuthModal();
    const res = await apiFetch('/api/v1/portal/pay/orders?page=1&pageSize=10', { timeoutMs: 5000 });
    authUI.ordersLoading = false;
    authUI.orders = (res.ok && res.data && Array.isArray(res.data.orders)) ? res.data.orders : [];
    if (res.ok && res.data && res.data.wallet) auth.wallet = res.data.wallet;
    renderAuthModal();
  }

  async function loadAccountLease() {
    if (!backend.connected || !auth.token) { authUI.leaseData = null; authUI.leaseErr = '离线静态预览模式不支持签发真实 Ed25519 离线租约'; renderAuthModal(); return; }
    authUI.leaseLoading = true;
    authUI.leaseErr = '';
    renderAuthModal();
    const res = await apiFetch('/api/v1/membership/lease', { timeoutMs: 5000 });
    authUI.leaseLoading = false;
    if (res.ok && res.data && res.data.token) {
      authUI.leaseData = res.data;
    } else {
      authUI.leaseData = null;
      authUI.leaseErr = res.error || '当前模式暂不支持签发离线租约';
    }
    renderAuthModal();
  }

  function renderAuthModal() {
    // 已登录：4 标签个人统一账户中心（账户概览 / 我的订单 / 离线租约 / 下载记录）
    if (auth.user) {
      const u = auth.user;
      const adm = isAdminUser();
      const tierMap = { free: '免费体验版', pro_monthly: '个人专业 · 月卡', pro_yearly: '个人专业 · 年卡', studio_flagship: '团队旗舰工作室', pro: '专业会员（预览）', studio: '团队旗舰（预览）' };
      const curTier = auth.wallet?.currentTier || auth.demoMember || 'free';
      const subPts = auth.wallet && typeof auth.wallet.subPoints === 'number' ? auth.wallet.subPoints : 100;
      const topPts = auth.wallet && typeof auth.wallet.topupPoints === 'number' ? auth.wallet.topupPoints : 0;
      const atab = authUI.accountTab || 'overview';

      let tabBody = '';
      if (atab === 'overview') {
        tabBody = `
          <div class="acc-wallet">
            <div class="acc-wallet-top">
              <small>${esc(tierMap[curTier] || curTier)}</small>
              <b>${subPts + topPts} 积分</b>
            </div>
            <div class="acc-buckets">
              <div>会员月度/年度桶<b>${subPts}</b></div>
              <div>永久加油包桶<b>${topPts}</b></div>
            </div>
          </div>
          <div class="account-card">
            <div class="account-row"><span>账号 / 昵称</span><b>${esc(u.displayName || u.username)}（@${esc(u.username)}）</b></div>
            <div class="account-row"><span>身份角色</span><b>${adm ? '⚙ 平台管理员（可实时配置付费项目）' : '创作者成员'}</b></div>
            <div class="account-row"><span>绑定手机</span><b>${esc(u.phoneMasked || (u.phone ? u.phone : '未绑定'))}</b></div>
            <div class="account-row"><span>连接模式</span><b>${backend.connected ? '🟢 实时后端' : '🟡 离线预览账号'}</b></div>
          </div>
          <div style="display:grid;gap:8px">
            <button type="button" class="btn btn-accent" style="width:100%" id="authGoPolicy">⚙ 打开 45 项付费与独立下载策略配置</button>
            <div style="display:flex;gap:8px">
              <button type="button" class="btn btn-ghost" style="flex:1" id="authGoPay">💎 升级会员 / 充值</button>
              <button type="button" class="btn btn-ghost" style="flex:1;color:var(--danger)" id="authLogoutBtn">退出登录</button>
            </div>
          </div>`;
      } else if (atab === 'orders') {
        const stLabel = s => ({ paid: '✓ 已支付', pending: '⏳ 待支付', expired: '已过期', closed: '已关闭' }[s] || s || '处理中');
        if (authUI.ordersLoading) {
          tabBody = `<div class="acc-empty">正在加载服务端订单记录…</div>`;
        } else if (!authUI.orders || !authUI.orders.length) {
          tabBody = `<div class="acc-empty">暂无充值或会员订单记录<div style="margin-top:10px"><button type="button" class="btn btn-accent btn-xs" id="authGoPay">去查看会员与加油包</button></div></div>`;
        } else {
          tabBody = `<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px"><span style="font-size:12px;color:var(--muted)">最近 ${authUI.orders.length} 条全端统一订单</span><button type="button" class="link" id="accRefreshOrders">↻ 刷新</button></div>
            <div class="acc-list">${authUI.orders.map(o => `<div class="acc-item">
              <div><b>${esc(o.productName || o.productId || '订单')}</b><small>${esc(o.merchantOrderNo || o.orderNo || '')} · ${esc(o.provider || '')}</small></div>
              <div class="acc-item-r"><b>¥${(Number(o.amountCents || 0) / 100).toFixed(2)}</b><small style="color:${o.status === 'paid' ? 'var(--free)' : 'var(--muted)'}">${esc(stLabel(o.status))}</small></div>
            </div>`).join('')}</div>`;
        }
      } else if (atab === 'lease') {
        if (authUI.leaseLoading) {
          tabBody = `<div class="acc-empty">正在向云端申请 Ed25519 离线权益租约…</div>`;
        } else if (authUI.leaseData && authUI.leaseData.token) {
          const ls = authUI.leaseData.lease || {};
          const expRaw = ls.expiresAtIso || (typeof ls.expiresAt === 'number' && ls.expiresAt < 1e12 ? ls.expiresAt * 1000 : ls.expiresAt);
          const expStr = expRaw ? new Date(expRaw).toLocaleString('zh-CN', { hour12: false }) : '30 天有效';
          tabBody = `<div class="acc-lease-box">
            <div class="account-row" style="padding:4px 0"><span>签名算法</span><b>${esc(ls.algorithm || 'Ed25519')}（防篡改离线验签）</b></div>
            <div class="account-row" style="padding:4px 0"><span>租约到期</span><b>${esc(expStr)}</b></div>
            <div class="account-row" style="padding:4px 0"><span>授权权益</span><b>${esc(ls.planName || tierMap[ls.tier] || tierMap[curTier] || '免费版')}</b></div>
            <div class="acc-lease-tok">${esc(authUI.leaseData.token)}</div>
          </div>
          <div style="display:flex;gap:8px;margin-bottom:10px">
            <button type="button" class="btn btn-accent btn-sm" style="flex:1" id="accCopyLease">📋 复制离线租约凭证</button>
            <button type="button" class="btn btn-ghost btn-sm" id="accRefreshLease">↻ 重新签发</button>
          </div>`;
        } else {
          tabBody = `<div class="acc-empty">${esc(authUI.leaseErr || '出差断网前可在此签发 Ed25519 离线租约，粘贴至本机工具箱离线验签使用。')}<div style="margin-top:10px"><button type="button" class="btn btn-accent btn-xs" id="accRefreshLease">签发离线租约</button></div></div>`;
        }
      } else {
        tabBody = dlHistory.length
          ? `<div class="acc-list">${dlHistory.map((d, idx) => `<div class="acc-item">
              <div style="min-width:0"><b>${esc(d.icon || '📦')} ${esc(d.name)}</b><small>${esc(d.file)} · ${esc(d.size)}${d.sha256 ? ` · SHA ${d.sha256.slice(0, 8)}` : ''}</small></div>
              <div class="acc-item-r"><small>${esc(d.at || '')}</small><button type="button" class="link" data-acc-redl="${idx}">重下</button></div>
            </div>`).join('')}</div>`
          : `<div class="acc-empty">本次还没有下载记录，去「独立下载中心」试试真实打包下载吧~</div>`;
      }

      authCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-auth-close aria-label="关闭">✕</button>
        <div class="co-head">
          <h3>🐾 统一账号中心</h3>
          <p>一次注册登录，官网下载中心、收银台与 Windows 花花工具箱全通用。</p>
        </div>
        <div class="auth-tabs" role="tablist" style="grid-template-columns:repeat(4,1fr)">
          <button type="button" class="${atab === 'overview' ? 'active' : ''}" data-acc-tab="overview">账户概览</button>
          <button type="button" class="${atab === 'orders' ? 'active' : ''}" data-acc-tab="orders">我的订单</button>
          <button type="button" class="${atab === 'lease' ? 'active' : ''}" data-acc-tab="lease">离线租约</button>
          <button type="button" class="${atab === 'downloads' ? 'active' : ''}" data-acc-tab="downloads">下载记录</button>
        </div>
        ${tabBody}
        ${renderBackendSettingHTML()}`;
      return;
    }

    const msgHTML = (authUI.err ? `<div class="auth-err">${esc(authUI.err)}</div>` : '') +
      (authUI.okMsg ? `<div class="auth-ok">${esc(authUI.okMsg)}</div>` : '');

    let bodyHTML = '';
    if (authUI.tab === 'login') {
      bodyHTML = `
        <div class="auth-hint">一次注册，<b>花花工具箱 Windows 客户端</b>与<b>官网下载/充值</b>完全通用。${!backend.connected ? '<br/>当前处于<b>离线静态预览模式</b>，可在下方一键体验演示账号，或填入 core-engine 地址直连真实后端。' : ''}</div>
        ${msgHTML}
        <div style="display:flex;gap:10px;margin-bottom:12px;font-size:12.5px">
          <button type="button" class="link" data-login-sub="password" style="${authUI.loginSub === 'password' ? 'text-decoration:underline' : 'opacity:.65'}">账号密码登录</button>
          <span style="opacity:.3">|</span>
          <button type="button" class="link" data-login-sub="sms" style="${authUI.loginSub === 'sms' ? 'text-decoration:underline' : 'opacity:.65'}">手机验证码登录</button>
        </div>
        ${authUI.loginSub === 'password' ? `
          <div class="field"><label>用户名或手机号</label><input id="loginAccount" placeholder="输入用户名或手机号（管理员如 admin）" autocomplete="username" /></div>
          <div class="field"><label>登录密码</label><input id="loginPassword" type="password" placeholder="输入密码" autocomplete="current-password" /></div>
        ` : `
          <div class="field"><label>手机号</label><input id="loginPhone" placeholder="输入 11 位手机号或 +国际区号" /></div>
          <div class="field"><label>短信验证码</label><div class="field-row"><input id="loginSmsCode" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="login" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
        `}
        <button type="button" class="btn btn-accent" style="width:100%;margin-top:4px" id="doLoginBtn">登录统一账号</button>
        ${!backend.connected ? `
          <div style="display:flex;gap:8px;margin-top:10px">
            <button type="button" class="btn btn-ghost btn-sm" style="flex:1" data-demo-login="admin">体验管理员登录</button>
            <button type="button" class="btn btn-ghost btn-sm" style="flex:1" data-demo-login="member">体验普通用户登录</button>
          </div>` : ''}`;
    } else if (authUI.tab === 'register') {
      bodyHTML = `
        <div class="auth-hint">完成自由注册后，该账号自动同步至 <b>Windows 花花工具箱</b> 与本官网，赠送 100 体验积分。</div>
        ${msgHTML}
        <div class="field"><label>用户名（3~48 位字母、数字或 _ . -）</label><input id="regUser" placeholder="例如 huahua_creator" autocomplete="username" /></div>
        <div class="field"><label>登录密码（不少于 6 位）</label><input id="regPass" type="password" placeholder="设置登录密码" autocomplete="new-password" /></div>
        <div class="field"><label>手机号</label><input id="regPhone" placeholder="中国大陆 11 位手机号或 +国际区号" /></div>
        <div class="field"><label>短信验证码</label><div class="field-row"><input id="regSms" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="register" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
        <div class="field"><label>昵称（选填）</label><input id="regNick" placeholder="展示在协作画布与聊天室的昵称" /></div>
        <button type="button" class="btn btn-accent" style="width:100%" id="doRegisterBtn">注册并立即登录</button>`;
    } else {
      // 微信扫码 + 强制绑手机
      if (!backend.connected) {
        bodyHTML = `<div class="auth-hint">微信扫码登录（含强制绑定手机号）需连接运行中的 <b>core-engine</b> 实时后端。请在下方填入服务地址后点击「连接」。</div>${msgHTML}`;
      } else if (authUI.wxNeedBind) {
        bodyHTML = `
          <div class="auth-hint">✓ 微信授权成功（<b>${esc(authUI.wxNickname || '微信用户')}</b>）！根据统一账号安全要求，请<b>绑定手机号</b>以同步桌面客户端与积分资产。</div>
          ${msgHTML}
          <div class="field"><label>手机号</label><input id="wxBindPhone" placeholder="输入 11 位手机号或 +国际区号" /></div>
          <div class="field"><label>短信验证码</label><div class="field-row"><input id="wxBindSms" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="bind_phone" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
          <div class="field"><label>设置登录密码（选填，便于后续密码登录）</label><input id="wxBindPass" type="password" placeholder="可选，6 位以上" /></div>
          <button type="button" class="btn btn-accent" style="width:100%" id="doWxBindBtn">完成手机号绑定并登录</button>`;
      } else {
        const wxHint = authUI.wxMode === 'official'
          ? '请使用微信扫一扫授权登录'
          : (authUI.wxMockAvailable
            ? '当前为测试扫码模式，可点击下方按钮体验模拟扫码 + 强制绑手机'
            : '微信开放平台 AppID 尚未配置（生产安全默认关闭模拟扫码），请先使用账号密码或手机验证码登录');
        bodyHTML = `
          <div class="auth-hint">使用微信扫描二维码快速登录；首次扫码将自动引导<b>绑定手机号</b>，实现官网与桌面端账号合一。</div>
          ${msgHTML}
          <div class="wx-box">
            ${authUI.wxMode === 'official' || authUI.wxMockAvailable
              ? `<div class="wx-qr-frame">${authUI.wxQrImg ? `<img src="${authUI.wxQrImg}" alt="微信登录二维码" />` : '<span style="color:#666;font-size:12px">正在生成二维码…</span>'}</div>`
              : `<div style="font-size:34px;margin-bottom:8px">🔒</div>`}
            <p style="font-size:12.5px;color:var(--muted);margin-bottom:12px;line-height:1.55">${wxHint}</p>
            <div style="display:flex;justify-content:center;flex-wrap:wrap;gap:8px">
              ${authUI.wxMode === 'official' || authUI.wxMockAvailable ? `<button type="button" class="btn btn-ghost btn-sm" id="refreshWxQrBtn">刷新二维码</button>` : `<button type="button" class="btn btn-accent btn-sm" data-auth-tab="login">切到账号登录</button><button type="button" class="btn btn-ghost btn-sm" data-auth-tab="register">自由注册</button>`}
              ${authUI.wxMockAvailable ? `<button type="button" class="btn btn-accent btn-sm" id="mockWxScanBtn">测试环境模拟扫码</button>` : ''}
            </div>
          </div>`;
      }
    }

    authCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-auth-close aria-label="关闭">✕</button>
      <div class="co-head"><h3>🐾 统一账号登录 / 注册</h3><p>一次注册，官网下载中心与 Windows 花花工具箱全通用。</p></div>
      <div class="auth-tabs" role="tablist">
        <button type="button" class="${authUI.tab === 'login' ? 'active' : ''}" data-auth-tab="login">账号登录</button>
        <button type="button" class="${authUI.tab === 'register' ? 'active' : ''}" data-auth-tab="register">自由注册</button>
        <button type="button" class="${authUI.tab === 'wechat' ? 'active' : ''}" data-auth-tab="wechat">微信扫码</button>
      </div>
      ${bodyHTML}
      ${renderBackendSettingHTML()}`;
  }

  function startSmsCooldown(sec) {
    clearInterval(authUI.smsTimer);
    authUI.smsCooldown = sec || 60;
    authUI.smsTimer = setInterval(() => {
      authUI.smsCooldown--;
      if (authUI.smsCooldown <= 0) {
        clearInterval(authUI.smsTimer);
        authUI.smsCooldown = 0;
      }
      if (authModal.classList.contains('show') && !auth.user) {
        $$('[data-send-sms]', authCard).forEach(b => {
          b.disabled = authUI.smsCooldown > 0;
          b.textContent = authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码';
        });
      }
    }, 1000);
  }

  async function startWeChatQR() {
    clearWxPolling();
    authUI.wxNeedBind = false;
    authUI.wxQrImg = '';
    authUI.err = '';
    renderAuthModal();
    const res = await apiFetch('/api/v1/portal/auth/wechat/qr', { json: { clientChannel: 'web' } });
    if (!res.ok || !res.data || !res.data.state) {
      authUI.err = res.error || '生成微信二维码失败';
      renderAuthModal();
      return;
    }
    authUI.wxState = res.data.state;
    authUI.wxMode = res.data.mode || 'dev_mock';
    authUI.wxMockAvailable = !!res.data.mockAvailable;
    authUI.wxQrImg = svgToSafeImgSrc(res.data.qrSvg);
    renderAuthModal();

    authUI.wxPollTimer = setInterval(async () => {
      if (!authModal.classList.contains('show') || authUI.tab !== 'wechat' || !authUI.wxState) {
        clearWxPolling();
        return;
      }
      const pr = await apiFetch('/api/v1/portal/auth/wechat/poll?state=' + encodeURIComponent(authUI.wxState));
      if (!pr.ok || !pr.data) return;
      const st = pr.data.status;
      if (st === 'need_bind_phone' && pr.data.bindToken) {
        clearWxPolling();
        authUI.wxNeedBind = true;
        authUI.wxBindToken = pr.data.bindToken;
        authUI.wxNickname = pr.data.wechatProfile?.nickname || '微信创作者';
        renderAuthModal();
      } else if (st === 'authenticated' && (pr.data.accessToken || pr.data.token)) {
        clearWxPolling();
        await finishAuthLogin(pr.data.accessToken || pr.data.token, pr.data.user);
      } else if (st === 'expired') {
        clearWxPolling();
        authUI.err = '二维码已过期，请点击刷新二维码重试';
        renderAuthModal();
      }
    }, 2000);
  }

  async function finishAuthLogin(token, user) {
    auth.token = token;
    auth.user = user;
    storeSet('hh-auth-token', token);
    renderAuthButton();
    await refreshSession();
    await syncMatrixFromServer();
    updateConnectionUI();
    closeAuthModal();
    toast(`欢迎回来，${(auth.user && (auth.user.displayName || auth.user.username)) || '创作者'}！统一账号已生效`, '🐾', 3400);
    if (pendingDownloads.afterLogin) {
      pendingDownloads.afterLogin = false;
      downloadMain();
    }
  }

  $('#authBtn').addEventListener('click', () => openAuthModal('login'));
  $('#connPill').addEventListener('click', () => openAuthModal('login'));

  authModal.addEventListener('click', async e => {
    if (e.target === authModal || e.target.closest('[data-auth-close]')) return closeAuthModal();

    const tabBtn = e.target.closest('[data-auth-tab]');
    if (tabBtn) {
      authUI.tab = tabBtn.dataset.authTab;
      authUI.err = ''; authUI.okMsg = '';
      clearWxPolling();
      renderAuthModal();
      if (authUI.tab === 'wechat' && backend.connected) startWeChatQR();
      return;
    }

    const subBtn = e.target.closest('[data-login-sub]');
    if (subBtn) { authUI.loginSub = subBtn.dataset.loginSub; authUI.err = ''; renderAuthModal(); return; }

    const accTabBtn = e.target.closest('[data-acc-tab]');
    if (accTabBtn) {
      authUI.accountTab = accTabBtn.dataset.accTab;
      renderAuthModal();
      if (authUI.accountTab === 'orders' && authUI.orders === null) loadAccountOrders();
      if (authUI.accountTab === 'lease' && !authUI.leaseData && !authUI.leaseErr) loadAccountLease();
      return;
    }
    if (e.target.closest('#accRefreshOrders')) { loadAccountOrders(); return; }
    if (e.target.closest('#accRefreshLease')) { loadAccountLease(); return; }
    if (e.target.closest('#accCopyLease') && authUI.leaseData?.token) {
      navigator.clipboard?.writeText(authUI.leaseData.token).catch(() => {});
      toast('已复制 Ed25519 离线租约凭证 (HHL1...)', '📋', 2400);
      return;
    }
    const redl = e.target.closest('[data-acc-redl]');
    if (redl) {
      const item = dlHistory[+redl.dataset.accRedl];
      if (item) {
        closeAuthModal();
        if (item.toolId === '__main__') downloadMain();
        else if (T[item.toolId]) startDownload(T[item.toolId]);
      }
      return;
    }

    if (e.target.closest('#authGoPolicy')) { closeAuthModal(); openPolicyModal(); return; }
    if (e.target.closest('#authGoPay')) { closeAuthModal(); openCheckout('pro_y', null); return; }

    if (e.target.closest('#authLogoutBtn')) {
      auth.token = ''; auth.user = null; auth.wallet = null; auth.demoMember = '';
      storeDel('hh-auth-token'); storeDel('hh-demo-user'); storeDel('hh-member');
      renderAuthButton();
      updateConnectionUI();
      if (backend.connected) await syncMatrixFromServer();
      else refreshAllViews();
      closeAuthModal();
      toast('已退出统一账号', '👋');
      return;
    }

    const presetBtn = e.target.closest('[data-api-preset]');
    if (presetBtn) {
      const inp = $('#apiBaseInput');
      if (inp) inp.value = presetBtn.dataset.apiPreset;
      return;
    }

    if (e.target.closest('#testApiBtn')) {
      const val = ($('#apiBaseInput')?.value || '').trim().replace(/\/+$/, '');
      backend.apiBase = val;
      if (val) storeSet('hh-api-base', val); else storeDel('hh-api-base');
      const ok = await probeAndSync(true);
      if (ok && authUI.tab === 'wechat' && !auth.user) startWeChatQR();
      else renderAuthModal();
      return;
    }

    const demoBtn = e.target.closest('[data-demo-login]');
    if (demoBtn) {
      const isAdm = demoBtn.dataset.demoLogin === 'admin';
      auth.user = {
        id: isAdm ? 'demo-admin' : 'demo-member',
        username: isAdm ? 'admin' : 'huahua_user',
        displayName: isAdm ? '花花管理员（预览）' : '金渐层创作者（预览）',
        role: isAdm ? 'admin' : 'member',
        phoneMasked: '138****6000',
        demo: true
      };
      storeSet('hh-demo-user', JSON.stringify(auth.user));
      renderAuthButton();
      updateConnectionUI();
      refreshAllViews();
      closeAuthModal();
      toast(isAdm ? '已进入管理员预览身份，可自由配置 45 项收费与独立下载！' : '已进入普通创作者预览身份', '🐾', 3400);
      return;
    }

    const smsBtn = e.target.closest('[data-send-sms]');
    if (smsBtn) {
      if (!backend.connected) { authUI.err = '离线静态预览模式无法发送真实短信，请先连接 core-engine 实时后端'; renderAuthModal(); return; }
      const scene = smsBtn.dataset.sendSms;
      const phoneInput = scene === 'register' ? $('#regPhone') : scene === 'bind_phone' ? $('#wxBindPhone') : $('#loginPhone');
      const phone = (phoneInput?.value || '').trim();
      if (!phone) { authUI.err = '请先输入手机号'; renderAuthModal(); return; }
      const res = await apiFetch('/api/v1/portal/sms/send', { json: { phone, scene } });
      if (res.ok && res.data) {
        authUI.err = '';
        authUI.okMsg = res.data.devHint || `验证码已发送至 ${res.data.phoneMasked || phone}（5 分钟有效）`;
        startSmsCooldown(res.data.cooldownSec || 60);
        renderAuthModal();
      } else {
        authUI.err = res.error || '验证码发送失败';
        renderAuthModal();
      }
      return;
    }

    if (e.target.closest('#doLoginBtn')) {
      if (!backend.connected) { authUI.err = '当前未连接后端，请点击下方体验预览登录，或在底部填写 core-engine 地址连接'; renderAuthModal(); return; }
      const payload = authUI.loginSub === 'sms'
        ? { loginType: 'sms', phone: ($('#loginPhone')?.value || '').trim(), smsCode: ($('#loginSmsCode')?.value || '').trim() }
        : { loginType: 'password', account: ($('#loginAccount')?.value || '').trim(), password: $('#loginPassword')?.value || '' };
      let res = await apiFetch('/api/v1/portal/auth/login', { json: payload });
      if (!res.ok && res.status === 404 && authUI.loginSub === 'password') {
        res = await apiFetch('/api/v1/auth/login', { json: { username: payload.account, password: payload.password } });
      }
      if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
        await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
      } else {
        authUI.err = res.error || '登录失败，请检查账号和密码';
        renderAuthModal();
      }
      return;
    }

    if (e.target.closest('#doRegisterBtn')) {
      if (!backend.connected) { authUI.err = '当前为离线静态预览模式，请先连接 core-engine 后端完成真实注册'; renderAuthModal(); return; }
      const payload = {
        username: ($('#regUser')?.value || '').trim(),
        password: $('#regPass')?.value || '',
        phone: ($('#regPhone')?.value || '').trim(),
        smsCode: ($('#regSms')?.value || '').trim(),
        displayName: ($('#regNick')?.value || '').trim()
      };
      const res = await apiFetch('/api/v1/portal/auth/register', { json: payload });
      if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
        await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
      } else {
        authUI.err = res.error || '注册失败，请检查填写内容';
        renderAuthModal();
      }
      return;
    }

    if (e.target.closest('#refreshWxQrBtn')) { startWeChatQR(); return; }
    if (e.target.closest('#mockWxScanBtn') && authUI.wxState) {
      const res = await apiFetch('/api/v1/portal/auth/wechat/mock-scan', { json: { state: authUI.wxState, action: 'confirm', nickname: '金渐层微信测试号' } });
      if (res.ok && res.data) {
        if (res.data.status === 'need_bind_phone' && res.data.bindToken) {
          clearWxPolling();
          authUI.wxNeedBind = true;
          authUI.wxBindToken = res.data.bindToken;
          authUI.wxNickname = res.data.wechatProfile?.nickname || '金渐层微信测试号';
          renderAuthModal();
        } else if (res.data.status === 'authenticated' && (res.data.accessToken || res.data.token)) {
          clearWxPolling();
          await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
        }
      } else {
        authUI.err = res.error || '模拟扫码未启用';
        renderAuthModal();
      }
      return;
    }

    if (e.target.closest('#doWxBindBtn')) {
      const payload = {
        bindToken: authUI.wxBindToken,
        phone: ($('#wxBindPhone')?.value || '').trim(),
        smsCode: ($('#wxBindSms')?.value || '').trim(),
        password: $('#wxBindPass')?.value || ''
      };
      const res = await apiFetch('/api/v1/portal/auth/wechat/bind-phone', { json: payload });
      if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
        await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
      } else {
        authUI.err = res.error || '绑定手机号失败';
        renderAuthModal();
      }
    }
  });
  authModal.addEventListener('keydown', e => {
    if (e.key !== 'Enter') return;
    if (e.target.id === 'apiBaseInput') { e.preventDefault(); $('#testApiBtn')?.click(); }
    else if (e.target.id === 'loginAccount' || e.target.id === 'loginPassword' || e.target.id === 'loginSmsCode') { e.preventDefault(); $('#doLoginBtn')?.click(); }
    else if (e.target.id === 'regUser' || e.target.id === 'regPass' || e.target.id === 'regSms' || e.target.id === 'regNick') { e.preventDefault(); $('#doRegisterBtn')?.click(); }
    else if (e.target.id === 'wxBindSms' || e.target.id === 'wxBindPass') { e.preventDefault(); $('#doWxBindBtn')?.click(); }
  });

  /* ───────── 核心功能：45 项付费与独立下载策略配置面板（前后端双向自由选择） ───────── */
  const policyModal = $('#policyModal'), policyCard = $('#policyCard');
  const pmState = {
    draft: {},       // id -> { unlockTier, standalone, cloudCoreProtected }
    q: '',
    group: 'all',
    tierFilter: 'all',
    saving: false
  };

  function openPolicyModal() {
    pmState.draft = {};
    for (const t of HH.tools) {
      pmState.draft[t.id] = {
        unlockTier: t.unlockTier,
        standalone: !!t.standalone,
        cloudCoreProtected: !!t.cloudCoreProtected
      };
    }
    pmState.q = '';
    pmState.group = 'all';
    pmState.tierFilter = 'all';
    pmState.saving = false;
    renderPolicyModal();
    policyModal.classList.add('show');
    syncBodyLock();
  }

  function closePolicyModal() {
    policyModal.classList.remove('show');
    syncBodyLock();
  }

  function getPolicyDirtyIds() {
    return HH.tools.filter(t => {
      const d = pmState.draft[t.id];
      return d && (d.unlockTier !== t.unlockTier || d.standalone !== !!t.standalone || d.cloudCoreProtected !== !!t.cloudCoreProtected);
    }).map(t => t.id);
  }

  function computeDraftStats() {
    const vals = Object.values(pmState.draft);
    return {
      total: vals.length,
      free: vals.filter(v => v.unlockTier === 'free_forever').length,
      trial: vals.filter(v => v.unlockTier === 'trial_then_paid').length,
      paid: vals.filter(v => v.unlockTier === 'paid_only').length,
      standalone: vals.filter(v => v.standalone).length
    };
  }

  function getFilteredPolicyTools() {
    const q = pmState.q.trim().toLowerCase();
    return HH.tools.filter(t => {
      const d = pmState.draft[t.id];
      if (pmState.group !== 'all' && t.g !== pmState.group) return false;
      if (pmState.tierFilter === 'standalone' && !d.standalone) return false;
      if (pmState.tierFilter !== 'all' && pmState.tierFilter !== 'standalone' && d.unlockTier !== pmState.tierFilter) return false;
      if (q && ![t.id, t.name, G[t.g].name, t.tagline].join(' ').toLowerCase().includes(q)) return false;
      return true;
    });
  }

  function renderPolicyModal() {
    const st = computeDraftStats();
    const dirty = getPolicyDirtyIds();
    const list = getFilteredPolicyTools();
    const liveAdmin = backend.connected && isAdminUser();

    const modeTip = liveAdmin
      ? `<span style="color:var(--free);font-weight:700">🟢 实时后端管理员模式</span> · 保存后立即调用 <code>POST /api/v1/admin/entitlement/rules/batch</code> 持久化并实时同步官网游客与全端 402 拦截`
      : backend.connected
        ? `<span style="color:var(--trial);font-weight:700">🔒 已连后端（未以管理员登录）</span> · <button type="button" class="link" id="pmGoLogin">点击管理员登录写入服务端</button>，或点击「本地预览生效」测试官网界面`
        : `<span style="color:var(--trial);font-weight:700">🟡 离线本地预览模式</span> · 勾选后保存立即实时刷新官网，或 <button type="button" class="link" id="pmGoConn">连接实时 core-engine 后端</button>`;

    policyCard.innerHTML = `
      <div class="pm-head">
        <button type="button" class="icon-btn drawer-close" data-pm-close aria-label="关闭">✕</button>
        <h3>⚙ 付费项目与独立下载策略配置（前后端自由选择）</h3>
        <p>逐项勾选全部 ${st.total} 项工具的收费档位（永久免费 / 试后付费 / 付费专享）与是否开放独立下载，保存后全站瞬间同步。</p>
        <div class="pm-status-bar">
          <div>${modeTip}</div>
          <div class="pm-kpis">
            <span>全部 ${st.total}</span>
            <span style="color:var(--free)">永久免费 ${st.free}</span>
            <span style="color:var(--trial)">试后付费 ${st.trial}</span>
            <span style="color:var(--paid)">付费专享 ${st.paid}</span>
            <span style="color:var(--accent)">独立下载 ${st.standalone}</span>
          </div>
        </div>
      </div>

      <div class="pm-toolbar">
        <input class="pm-search" id="pmSearch" value="${esc(pmState.q)}" placeholder="筛选工具名称 / ID…" />
        <select class="pm-select" id="pmGroupSel" aria-label="按分组筛选">
          <option value="all"${pmState.group === 'all' ? ' selected' : ''}>全部分组</option>
          ${HH.groups.map(g => `<option value="${esc(g.id)}"${pmState.group === g.id ? ' selected' : ''}>${esc(g.name)}</option>`).join('')}
        </select>
        <select class="pm-select" id="pmTierSel" aria-label="按策略筛选">
          <option value="all"${pmState.tierFilter === 'all' ? ' selected' : ''}>全部档位</option>
          <option value="free_forever"${pmState.tierFilter === 'free_forever' ? ' selected' : ''}>仅永久免费</option>
          <option value="trial_then_paid"${pmState.tierFilter === 'trial_then_paid' ? ' selected' : ''}>仅试后付费</option>
          <option value="paid_only"${pmState.tierFilter === 'paid_only' ? ' selected' : ''}>仅付费专享</option>
          <option value="standalone"${pmState.tierFilter === 'standalone' ? ' selected' : ''}>仅已上架独立下载</option>
        </select>
        <button type="button" class="btn btn-ghost btn-xs" data-pm-batch="free_forever" title="将当前筛选结果全部设为永久免费">批设免费</button>
        <button type="button" class="btn btn-ghost btn-xs" data-pm-batch="trial_then_paid" title="将当前筛选结果全部设为试后付费">批设试用</button>
        <button type="button" class="btn btn-ghost btn-xs" data-pm-batch="paid_only" title="将当前筛选结果全部设为付费专享">批设付费</button>
      </div>

      <div class="pm-list" id="pmList">
        ${list.length ? list.map(t => {
          const d = pmState.draft[t.id];
          const isDirty = dirty.includes(t.id);
          return `<div class="pm-row${isDirty ? ' dirty' : ''}" data-pm-id="${esc(t.id)}">
            <div class="pm-tool">
              <span class="ico">${esc(t.icon)}</span>
              <div class="info">
                <b>${esc(t.name)}${isDirty ? ' <span style="color:var(--accent);font-size:11px">● 已改</span>' : ''}</b>
                <small>${esc(G[t.g].name)} · <code>${esc(t.id)}</code></small>
              </div>
            </div>
            <div class="tier-seg" role="group" aria-label="${esc(t.name)}收费档位">
              <button type="button" class="${d.unlockTier === 'free_forever' ? 'active' : ''}" data-set-tier="free_forever">永久免费</button>
              <button type="button" class="${d.unlockTier === 'trial_then_paid' ? 'active' : ''}" data-set-tier="trial_then_paid">试后付费</button>
              <button type="button" class="${d.unlockTier === 'paid_only' ? 'active' : ''}" data-set-tier="paid_only">付费专享</button>
            </div>
            <div class="pm-toggles">
              <label class="sw-label" title="开启后该工具将出现在独立下载中心">
                <input type="checkbox" data-toggle-sa ${d.standalone ? 'checked' : ''} />
                <span class="sw-track"></span>
                独立下载
              </label>
              <label class="sw-label" title="L2/L3 核心商业资产云端加密保护">
                <input type="checkbox" data-toggle-cloud ${d.cloudCoreProtected ? 'checked' : ''} />
                <span class="sw-track"></span>
                云端保护
              </label>
            </div>
          </div>`;
        }).join('') : `<div class="empty" style="padding:36px 0">没有匹配的工具</div>`}
      </div>

      <div class="pm-foot">
        <span style="font-size:13px;color:var(--muted)">当前展示 <b>${list.length}</b> 项 · 已修改 <b style="color:var(--accent)">${dirty.length}</b> 项</span>
        <div class="pm-foot-actions">
          <button type="button" class="btn btn-ghost btn-sm" id="pmResetBtn" ${pmState.saving ? 'disabled' : ''}>重置官方默认</button>
          <button type="button" class="btn btn-ghost btn-sm" data-pm-close>取消</button>
          <button type="button" class="btn btn-accent btn-sm" id="pmSaveBtn" ${pmState.saving ? 'disabled' : ''}>
            ${pmState.saving ? '正在同步…' : (liveAdmin ? '保存并写入服务端数据库' : '保存并立即刷新官网')}
          </button>
        </div>
      </div>`;
  }

  async function savePolicyChanges() {
    const dirtyIds = getPolicyDirtyIds();
    if (!dirtyIds.length) {
      closePolicyModal();
      toast('当前策略无变更', 'ℹ');
      return;
    }

    const liveAdmin = backend.connected && isAdminUser();
    pmState.saving = true;
    renderPolicyModal();

    if (liveAdmin) {
      const rulesPayload = dirtyIds.map(id => ({
        featureId: id,
        unlockTier: pmState.draft[id].unlockTier,
        standaloneDownloadable: pmState.draft[id].standalone,
        cloudCoreProtected: pmState.draft[id].cloudCoreProtected
      }));
      let res;
      if (rulesPayload.length > 1) {
        res = await apiFetch('/api/v1/admin/entitlement/rules/batch', { json: { rules: rulesPayload } });
        if (!res.ok && (res.status === 404 || res.status === 405)) {
          res = await apiFetch('/api/v1/admin/entitlement/rules', { json: { rules: rulesPayload } });
        }
      } else {
        res = await apiFetch('/api/v1/admin/entitlement/rules', { json: rulesPayload[0] });
      }
      if (!res.ok) {
        pmState.saving = false;
        renderPolicyModal();
        toast('服务端保存失败：' + (res.error || '权限不足或网络错误'), '⚠', 4200);
        return;
      }
      // 同步本地独立下载偏好备份（兼容尚未回传 standaloneDownloadable 的后端版本）
      const localOv = loadLocalPolicyOverrides();
      for (const id of dirtyIds) {
        localOv[id] = { ...pmState.draft[id] };
        T[id].unlockTier = pmState.draft[id].unlockTier;
        T[id].standalone = pmState.draft[id].standalone;
        T[id].cloudCoreProtected = pmState.draft[id].cloudCoreProtected;
      }
      saveLocalPolicyOverrides(localOv);
      await syncMatrixFromServer();
      pmState.saving = false;
      closePolicyModal();
      toast(`已持久化 ${dirtyIds.length} 项付费与独立下载策略至服务端，前后端实时生效！`, '✅', 4000);
      return;
    }

    // 离线预览模式或非管理员前端沙盒：持久化至 localStorage 并瞬间同步刷新官网全视图
    const localOv = loadLocalPolicyOverrides();
    for (const id of dirtyIds) {
      const d = pmState.draft[id];
      T[id].unlockTier = d.unlockTier;
      T[id].standalone = d.standalone;
      T[id].cloudCoreProtected = d.cloudCoreProtected;
      localOv[id] = { ...d };
    }
    saveLocalPolicyOverrides(localOv);
    pmState.saving = false;
    refreshAllViews();
    closePolicyModal();
    toast(`已更新 ${dirtyIds.length} 项策略并实时刷新官网（${backend.connected ? '管理员登录后可写入服务端数据库' : '离线本地预览模式'}）`, '🐾', 3800);
  }

  async function resetPolicyDefaults() {
    const liveAdmin = backend.connected && isAdminUser();
    pmState.saving = true;
    renderPolicyModal();

    if (liveAdmin) {
      const res = await apiFetch('/api/v1/admin/entitlement/rules', { json: { resetDefaults: true } });
      if (!res.ok) {
        pmState.saving = false;
        renderPolicyModal();
        toast('服务端重置失败：' + (res.error || ''), '⚠');
        return;
      }
    }

    storeDel('hh-local-policy-overrides');
    for (const t of HH.tools) {
      const def = DEFAULT_RULES[t.id];
      t.unlockTier = def.unlockTier;
      t.standalone = def.standalone;
      t.cloudCoreProtected = def.cloudCoreProtected;
      pmState.draft[t.id] = { ...def };
    }
    if (liveAdmin) await syncMatrixFromServer();
    else refreshAllViews();
    pmState.saving = false;
    renderPolicyModal();
    toast('已重置全部 45 项工具为官方默认付费与独立下载策略', '↺', 3200);
  }

  $('#openPolicyBtn').addEventListener('click', openPolicyModal);

  policyModal.addEventListener('click', e => {
    if (e.target === policyModal || e.target.closest('[data-pm-close]')) return closePolicyModal();
    if (e.target.closest('#pmGoLogin') || e.target.closest('#pmGoConn')) { closePolicyModal(); openAuthModal('login'); return; }
    if (e.target.closest('#pmSaveBtn')) { savePolicyChanges(); return; }
    if (e.target.closest('#pmResetBtn')) { resetPolicyDefaults(); return; }

    const batchBtn = e.target.closest('[data-pm-batch]');
    if (batchBtn) {
      const tier = batchBtn.dataset.pmBatch;
      const targets = getFilteredPolicyTools();
      for (const t of targets) pmState.draft[t.id].unlockTier = tier;
      renderPolicyModal();
      return;
    }

    const tierBtn = e.target.closest('[data-set-tier]');
    if (tierBtn) {
      const row = tierBtn.closest('[data-pm-id]');
      if (!row) return;
      pmState.draft[row.dataset.pmId].unlockTier = tierBtn.dataset.setTier;
      renderPolicyModal();
    }
  });

  policyModal.addEventListener('change', e => {
    if (e.target.id === 'pmGroupSel') { pmState.group = e.target.value; renderPolicyModal(); return; }
    if (e.target.id === 'pmTierSel') { pmState.tierFilter = e.target.value; renderPolicyModal(); return; }
    const row = e.target.closest('[data-pm-id]');
    if (!row) return;
    const id = row.dataset.pmId;
    if (e.target.matches('[data-toggle-sa]')) { pmState.draft[id].standalone = e.target.checked; renderPolicyModal(); }
    else if (e.target.matches('[data-toggle-cloud]')) { pmState.draft[id].cloudCoreProtected = e.target.checked; renderPolicyModal(); }
  });

  policyModal.addEventListener('input', e => {
    if (e.target.id === 'pmSearch') {
      pmState.q = e.target.value;
      const caret = e.target.selectionStart;
      renderPolicyModal();
      const inp = $('#pmSearch');
      if (inp) { inp.focus(); inp.setSelectionRange(caret, caret); }
    }
  });

  /* ───────── 网页收银台（对接真实 /api/v1/portal/pay/create + /api/v1/payment/qr） ───────── */
  const checkout = $('#checkout'), card = $('#checkoutCard');
  const co = {
    itemKey: 'pro_y',
    pay: 'wechat_native',
    tool: null,
    timer: null,
    pollTimer: null,
    liveOrder: null,
    creating: false,
    err: ''
  };

  function getCheckoutItems() {
    const planItems = HH.plans.filter(p => p.price > 0).map(p => ({
      key: p.id,
      productId: p.productId,
      name: p.name,
      sub: `${p.points} · 算力 ${p.discount} · ${p.editors} 人协作`,
      price: p.price,
      hot: !!p.hot,
      kind: 'membership'
    }));
    const packItems = HH.packs.map(p => ({
      key: p.id,
      productId: p.id,
      name: p.name,
      sub: `永久有效积分 · 赠送 ${p.bonus} · ${p.badge}`,
      price: p.price,
      hot: false,
      kind: 'pack'
    }));
    return [...planItems, ...packItems];
  }

  function clearCheckoutTimers() {
    clearInterval(co.timer);
    clearInterval(co.pollTimer);
    co.timer = null;
    co.pollTimer = null;
  }

  function demoQrHTML() {
    const n = 21, cells = [];
    const s = (co.itemKey + co.pay).split('').reduce((a, c) => a + c.charCodeAt(0), 0);
    let seed = s;
    const r = () => (seed = (seed * 9301 + 49297) % 233280) / 233280;
    const finder = (x, y) => {
      for (const [fx, fy] of [[0, 0], [n - 7, 0], [0, n - 7]]) {
        const dx = x - fx, dy = y - fy;
        if (dx >= 0 && dx < 7 && dy >= 0 && dy < 7) {
          return (dx === 0 || dx === 6 || dy === 0 || dy === 6 || (dx > 1 && dx < 5 && dy > 1 && dy < 5)) ? 1 : 0;
        }
      }
      return -1;
    };
    for (let y = 0; y < n; y++) {
      for (let x = 0; x < n; x++) {
        const f = finder(x, y);
        cells.push(`<i${(f === -1 ? r() > .5 : f) ? '' : ' class="o"'}></i>`);
      }
    }
    return cells.join('');
  }

  function getLiveProviderMeta(channelId) {
    const list = backend.catalog && Array.isArray(backend.catalog.providers) ? backend.catalog.providers : null;
    if (!list) return null;
    return list.find(p => p.id === channelId) || null;
  }

  function renderCheckout() {
    const allItems = getCheckoutItems();
    const isPack = co.itemKey.startsWith('pack_');
    const items = allItems.filter(x => isPack ? x.kind === 'pack' : x.kind === 'membership');
    const cur = allItems.find(x => x.key === co.itemKey) || items[0];
    const ch = HH.payChannels.find(c => c.id === co.pay) || HH.payChannels[0];
    const live = backend.connected;
    const chMeta = live ? getLiveProviderMeta(ch.id) : null;
    const chReady = !chMeta || (chMeta.configured && chMeta.enabled);

    let qrBlock = '';
    if (live && co.liveOrder) {
      const ord = co.liveOrder;
      const qrSrc = ord.qrSvg
        ? svgToSafeImgSrc(ord.qrSvg)
        : (ord.qrCodeUrl ? `${backend.apiBase || ''}/api/v1/payment/qr?text=${encodeURIComponent(ord.qrCodeUrl)}&size=200` : '');
      const payHref = safeHttpUrl(ord.payUrl);
      qrBlock = `<div class="co-qr">
        <div class="qr real-qr" style="--c:${ch.color}">${qrSrc ? `<img src="${esc(qrSrc)}" alt="实时支付二维码" />` : '<span style="color:#555;font-size:12px">请点击下方跳转支付</span>'}</div>
        <div class="co-qr-info">
          <small>${esc(ch.name)} · 订单号 ${esc(ord.orderNo || '')}</small>
          <b>¥${(Number(ord.amountCents || 0) / 100).toFixed(2)}</b>
          <small>${esc(ord.productName || cur.name)}</small>
          <div class="timer" id="coTimer">等待扫码支付中…</div>
          ${ord.checkoutMode === 'redirect' && payHref ? `<a class="btn btn-accent btn-xs" style="margin-top:8px" href="${esc(payHref)}" target="_blank" rel="noopener noreferrer">前往收银台支付 →</a>` : ''}
        </div>
      </div>`;
    } else if (live) {
      qrBlock = `<div class="co-qr">
        <div class="co-qr-info">
          <small>实时后端已连接 · 服务端不可变定价</small>
          <b>¥${cur.price}.00</b>
          <small>${esc(cur.name)} · ${esc(ch.name)}${chMeta ? (chReady ? '（已启用）' : '（后台未配置密钥）') : ''}</small>
        </div>
      </div>
      ${co.err ? `<div class="auth-err">${esc(co.err)}</div>` : (!chReady ? `<div class="auth-hint" style="margin-bottom:12px">当前服务器尚未启用「${esc(ch.name)}」商户密钥，管理员前往后台配置后即可出码；也可先使用 <b>卡密兑换</b> 开通会员。</div>` : '')}
      ${auth.token
        ? (chReady
          ? `<button type="button" class="btn btn-accent" style="width:100%" id="createLiveOrderBtn" ${co.creating ? 'disabled' : ''}>${co.creating ? '正在创建订单并生成二维码…' : `生成 ${esc(ch.name)} 实时可扫二维码`}</button>`
          : `<div style="display:flex;gap:8px"><button type="button" class="btn btn-ghost" style="flex:1" id="createLiveOrderBtn" ${co.creating ? 'disabled' : ''}>尝试下单校验</button><button type="button" class="btn btn-accent" style="flex:1" id="coGoRedeemBtn">改用卡密兑换 →</button></div>`)
        : `<button type="button" class="btn btn-accent" style="width:100%" id="coNeedLoginBtn">先登录统一账号，再生成实时支付二维码</button>`}
      <p class="co-note">🟢 实时收银台：支付后通过服务端真实回调验签入账，官网与 Windows 客户端秒级同步。</p>`;
    } else {
      qrBlock = `<div class="co-qr">
        <div class="qr" style="--c:${ch.color}">${demoQrHTML()}</div>
        <div class="co-qr-info"><small>${esc(ch.name)}预览码（离线模式）</small><b>¥${cur.price}.00</b><small>${esc(cur.name)}</small><div class="timer" id="coTimer">订单有效期 15:00</div></div>
      </div>
      <button type="button" class="btn btn-accent" style="width:100%" data-co-demo-pay>演示开通成功（离线预览）</button>
      <p class="co-note">🟡 当前为离线静态预览模式，不会产生真实扣款。连接 core-engine 后端后自动切换为真实五渠道可扫二维码。</p>`;
    }

    card.innerHTML = `<button type="button" class="icon-btn drawer-close" data-co-close aria-label="关闭">✕</button>
      <div class="co-head">
        <h3>${co.tool ? `解锁「${esc(co.tool.name)}」` : (isPack ? '购买永久积分加油包' : '开通花花工具箱会员')}</h3>
        <p>${co.tool ? '开通会员后立即解锁全部付费专享工具与独立安装包，网页与桌面端同步生效。' : '统一账号支付，官网与 Windows 客户端权益实时互通。'}</p>
      </div>
      <div class="co-plans">${items.map(x => {
        const disabled = co.tool && co.tool.tier === 'studio' && x.key !== 'studio';
        return `<button type="button" class="co-plan${x.key === cur.key ? ' active' : ''}" data-plan="${esc(x.key)}" ${disabled ? 'disabled style="opacity:.4;cursor:not-allowed"' : ''}>
          <span class="radio"></span>
          <span class="nm"><b>${esc(x.name)}${x.hot ? ' 🔥' : ''}</b><small>${esc(x.sub)}</small></span>
          <span class="pr">¥${x.price}</span>
        </button>`;
      }).join('')}</div>
      <div class="co-label">支付渠道</div>
      <div class="co-pay">${HH.payChannels.map(c => {
        const meta = live ? getLiveProviderMeta(c.id) : null;
        const ready = !meta || (meta.configured && meta.enabled);
        const stTag = live && meta ? `<span class="ch-st${ready ? ' on' : ''}">${ready ? '可用' : '未配'}</span>` : '';
        return `<button type="button" class="${c.id === co.pay ? 'active' : ''}${live && meta && !ready ? ' ch-off' : ''}" data-pay="${esc(c.id)}" style="--c:${c.color}"><i></i>${esc(c.name)}${stTag}</button>`;
      }).join('')}</div>
      ${qrBlock}`;

    if (!live) {
      clearCheckoutTimers();
      let left = 900;
      co.timer = setInterval(() => {
        left--;
        const el = $('#coTimer');
        if (!el) return clearCheckoutTimers();
        el.textContent = `订单有效期 ${String(Math.floor(left / 60)).padStart(2, '0')}:${String(left % 60).padStart(2, '0')}`;
      }, 1000);
    }
  }

  async function createLiveOrder() {
    const allItems = getCheckoutItems();
    const cur = allItems.find(x => x.key === co.itemKey) || allItems[0];
    co.creating = true;
    co.err = '';
    co.liveOrder = null;
    renderCheckout();

    const res = await apiFetch('/api/v1/portal/pay/create', {
      json: { productId: cur.productId, channel: co.pay, clientChannel: 'web' }
    });
    co.creating = false;
    if (!res.ok || !res.data || !res.data.orderNo) {
      co.err = res.error || '创建订单失败，请确认管理员已在后台启用该支付渠道';
      renderCheckout();
      return;
    }
    co.liveOrder = res.data;
    renderCheckout();
    startOrderPolling(res.data.orderNo);
  }

  function startOrderPolling(orderNo) {
    clearCheckoutTimers();
    co.pollTimer = setInterval(async () => {
      if (!checkout.classList.contains('show') || !co.liveOrder) { clearCheckoutTimers(); return; }
      const res = await apiFetch('/api/v1/portal/pay/order?orderNo=' + encodeURIComponent(orderNo));
      if (res.ok && res.data && (res.data.status === 'paid' || res.data.order?.status === 'paid')) {
        clearCheckoutTimers();
        await refreshSession();
        await syncMatrixFromServer();
        showCheckoutSuccess(co.liveOrder.productName || '订单', '已通过服务端验签入账，官网与桌面端同步生效');
      }
    }, 3000);
  }

  function showCheckoutSuccess(title, subtitle) {
    card.innerHTML = `<div class="co-success">
      <div class="big"><svg viewBox="0 0 40 40"><path d="M11 21l6 6 13-14"/></svg></div>
      <h3>${esc(title)} 开通成功</h3>
      <p style="color:var(--muted);margin:8px 0 22px">${esc(subtitle)}</p>
      ${co.tool && co.tool.standalone
        ? `<button type="button" class="btn btn-accent" style="width:100%" data-co-dl="${esc(co.tool.id)}">立即下载「${esc(co.tool.name)}」</button>`
        : `<button type="button" class="btn btn-ink" style="width:100%" data-co-close>太棒了，去使用</button>`}
    </div>`;
  }

  function openCheckout(keyOrTier, tool) {
    clearCheckoutTimers();
    const allItems = getCheckoutItems();
    const found = allItems.find(x => x.key === keyOrTier);
    co.itemKey = found ? found.key : (keyOrTier === 'studio' ? 'studio' : 'pro_y');
    co.tool = tool || null;
    co.liveOrder = null;
    co.creating = false;
    co.err = '';
    if (backend.connected && backend.catalog && Array.isArray(backend.catalog.providers)) {
      const enabled = backend.catalog.providers.find(p => p.configured && p.enabled && HH.payChannels.some(c => c.id === p.id));
      if (enabled) co.pay = enabled.id;
    }
    renderCheckout();
    checkout.classList.add('show');
    syncBodyLock();
  }

  function closeCheckout() {
    clearCheckoutTimers();
    checkout.classList.remove('show');
    syncBodyLock();
  }

  checkout.addEventListener('click', e => {
    if (e.target === checkout || e.target.closest('[data-co-close]')) return closeCheckout();
    const pl = e.target.closest('[data-plan]');
    if (pl && !pl.disabled) { co.itemKey = pl.dataset.plan; co.liveOrder = null; co.err = ''; renderCheckout(); return; }
    const py = e.target.closest('[data-pay]');
    if (py) { co.pay = py.dataset.pay; co.liveOrder = null; co.err = ''; renderCheckout(); return; }
    if (e.target.closest('#coNeedLoginBtn')) { closeCheckout(); openAuthModal('login'); return; }
    if (e.target.closest('#coGoRedeemBtn')) {
      closeCheckout();
      const inp = $('#redeemInput');
      if (inp) { inp.scrollIntoView({ behavior: 'smooth', block: 'center' }); setTimeout(() => inp.focus({ preventScroll: true }), 420); }
      return;
    }
    if (e.target.closest('#createLiveOrderBtn')) { createLiveOrder(); return; }
    if (e.target.closest('[data-co-demo-pay]')) {
      clearCheckoutTimers();
      auth.demoMember = co.itemKey === 'studio' ? 'studio' : 'pro';
      storeSet('hh-member', auth.demoMember);
      refreshAllViews();
      const cur = getCheckoutItems().find(x => x.key === co.itemKey);
      showCheckoutSuccess(cur ? cur.name : '会员', '离线预览会员权益已生效，付费专享独立软件已解锁');
      toast('离线预览会员已开通，付费专享软件可直接体验下载', '🔓', 3600);
      return;
    }
    const dl = e.target.closest('[data-co-dl]');
    if (dl) { const t = T[dl.dataset.coDl]; closeCheckout(); startDownload(t); }
  });

  /* ───────── 双模架构 ───────── */
  function getModesData() {
    const total = HH.tools.length;
    return {
      local: {
        desc: `默认自动拉起本机离线微内核：${total} 项本机工具开箱即用，所有画布、聊天、草稿与账本数据保存在你自己的电脑里。`,
        node: '--mode local',
        n: [['桌面壳', 'WebView2 · .NET 10'], ['本机数据', '%LOCALAPPDATA%'], ['离线租约', 'Ed25519 验签'], [total + ' 项工具', '前后端策略同步']],
        points: ['零配置开箱即用，断网也能工作', '--watch-stdin 守护，主窗口退出后台自动清理', 'SHA-256 增量升级，同哈希文件秒级跳过', '卸载 100% 保留你的个人数据']
      },
      server: {
        desc: '一键部署到云服务器，支撑短剧 / 漫剧团队实时协作与商业化运营，官网与桌面端一次注册通用，管理员随时热改 45 项工具收费策略。',
        node: '--mode server',
        n: [['统一账号', '一次注册全端通用'], ['策略矩阵', '前后端自由配收费'], ['支付网关', '五渠道真实验签'], ['防破解保护', 'L1/L2/L3 云端加密']],
        points: ['WebSocket 实时协作画布与即时通讯', '统一账号体系 + 微信扫码强制绑手机', '五大支付渠道 AES-GCM 加密密钥与收款去向路由', 'Nginx 反向代理 + HTTPS 生产级部署']
      }
    };
  }

  function setMode(m) {
    const d = getModesData()[m];
    const box = $('.modes');
    if (!d || !box) return;
    box.dataset.mode = m;
    $$('#modeToggle button').forEach(b => b.classList.toggle('active', b.dataset.mode === m));
    const act = $('#modeToggle button.active'), ind = $('#modeToggle i');
    if (act && ind) { ind.style.left = act.offsetLeft + 'px'; ind.style.width = act.offsetWidth + 'px'; }
    $('#modeDesc').textContent = d.desc;
    $('#nodeMode').textContent = d.node;
    d.n.forEach((v, i) => {
      const node = $(`.n${i + 1}`);
      if (!node) return;
      node.classList.remove('flip'); void node.offsetWidth; node.classList.add('flip');
      setTimeout(() => { $(`#n${i + 1}t`).textContent = v[0]; $(`#n${i + 1}s`).textContent = v[1]; }, 200);
    });
    $('#modePoints').innerHTML = d.points.map((p, i) => `<li style="animation-delay:${i * 65}ms">${esc(p)}</li>`).join('');
  }
  $('#modeToggle').addEventListener('click', e => { const b = e.target.closest('button'); if (b) setMode(b.dataset.mode); });
  addEventListener('resize', () => setMode($('.modes').dataset.mode || 'local'));

  /* ───────── 命令面板 (Ctrl + K) ───────── */
  const palette = $('#palette'), pIn = $('#paletteInput'), pList = $('#paletteList');
  let pIdx = 0, pItems = [];
  function renderPalette() {
    const q = pIn.value.trim();
    pItems = HH.tools.filter(t => matchQ(t, q)).slice(0, 12);
    pIdx = Math.min(pIdx, Math.max(0, pItems.length - 1));
    pList.innerHTML = pItems.length ? pItems.map((t, i) => {
      const um = UNLOCK_META[t.unlockTier] || UNLOCK_META.free_forever;
      return `<li class="${i === pIdx ? 'active' : ''}" data-i="${i}"><span class="i">${esc(t.icon)}</span><span class="t">${hl(t.name, q)}<small>${esc(t.tagline)}</small></span><span class="tag ${um.cls}">${esc(um.label)}</span></li>`;
    }).join('') : '<li style="justify-content:center;color:var(--muted)">没有匹配的工具</li>';
    const a = $('li.active', pList);
    if (a) a.scrollIntoView({ block: 'nearest' });
  }
  function openPalette() { palette.classList.add('show'); pIn.value = ''; pIdx = 0; renderPalette(); setTimeout(() => pIn.focus(), 30); }
  function closePalette() { palette.classList.remove('show'); }
  $('#openPalette').addEventListener('click', openPalette);
  pIn.addEventListener('input', () => { pIdx = 0; renderPalette(); });
  pIn.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); pIdx = (pIdx + 1) % Math.max(1, pItems.length); renderPalette(); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); pIdx = (pIdx - 1 + pItems.length) % Math.max(1, pItems.length); renderPalette(); }
    else if (e.key === 'Enter' && pItems[pIdx]) { closePalette(); openTool(pItems[pIdx].id); }
  });
  pList.addEventListener('click', e => { const li = e.target.closest('li[data-i]'); if (li) { closePalette(); openTool(pItems[+li.dataset.i].id); } });
  pList.addEventListener('pointermove', e => { const li = e.target.closest('li[data-i]'); if (li && +li.dataset.i !== pIdx) { pIdx = +li.dataset.i; $$('li', pList).forEach((x, i) => x.classList.toggle('active', i === pIdx)); } });
  palette.addEventListener('click', e => { if (e.target === palette) closePalette(); });

  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); palette.classList.contains('show') ? closePalette() : openPalette(); }
    else if (e.key === 'Escape') {
      if (palette.classList.contains('show')) closePalette();
      else if (antibotModal.classList.contains('show')) closeAntiBotModal();
      else if (policyModal.classList.contains('show')) closePolicyModal();
      else if (authModal.classList.contains('show')) closeAuthModal();
      else if (checkout.classList.contains('show')) closeCheckout();
      else closeDrawer();
    } else if (e.key === '/' && !/input|textarea|select/i.test(document.activeElement.tagName)) {
      e.preventDefault();
      $('#store').scrollIntoView({ behavior: 'smooth' });
      setTimeout(() => $('#storeSearch').focus({ preventScroll: true }), 380);
    }
  });

  /* ───────── 顶栏滚动隐藏 & 滚动高亮 ───────── */
  const nav = $('#nav');
  let lastY = scrollY;
  let navHoldUntil = 0;
  addEventListener('scroll', () => {
    const y = scrollY;
    if (Date.now() < navHoldUntil) { nav.classList.remove('hide'); lastY = y; return; }
    nav.classList.toggle('hide', y > lastY && y > 400 && !nav.classList.contains('open') && !accentPopover.classList.contains('show'));
    lastY = y;
  }, { passive: true });
  $('#burger').addEventListener('click', () => nav.classList.toggle('open'));
  $$('.nav-links a, .nav-links button').forEach(a => a.addEventListener('click', () => {
    nav.classList.remove('open');
    nav.classList.remove('hide');
    navHoldUntil = Date.now() + 950;
    const href = a.getAttribute('href') || '';
    if (href.startsWith('#') && href.length > 1) {
      const sec = document.getElementById(href.slice(1));
      if (sec) $$('.reveal', sec).forEach(el => el.classList.add('in'));
    }
  }));

  const secObs = new IntersectionObserver(es => es.forEach(en => {
    if (en.isIntersecting) $$('.nav-links a').forEach(a => a.classList.toggle('active', a.getAttribute('href') === '#' + en.target.id));
  }), { rootMargin: '-45% 0px -50% 0px' });
  ['store', 'standalone', 'modes', 'pricing', 'changelog', 'faq'].forEach(id => {
    const el = document.getElementById(id);
    if (el) secObs.observe(el);
  });

  /* ───────── 滚动渐入 & 磁吸按钮 ───────── */
  function revealVisibleNow() {
    const vh = innerHeight || 900;
    $$('.reveal:not(.in)').forEach(el => {
      const r = el.getBoundingClientRect();
      if (r.top < vh + 120 && r.bottom > -120) el.classList.add('in');
    });
  }
  const rObs = new IntersectionObserver(es => es.forEach(en => {
    if (en.isIntersecting) { en.target.classList.add('in'); rObs.unobserve(en.target); }
  }), { threshold: 0.01, rootMargin: '100px 0px 100px 0px' });
  $$('.reveal').forEach(el => rObs.observe(el));
  let revRaf = 0;
  const scheduleReveal = () => { if (!revRaf) revRaf = requestAnimationFrame(() => { revRaf = 0; revealVisibleNow(); }); };
  addEventListener('scroll', scheduleReveal, { passive: true });
  addEventListener('resize', scheduleReveal);
  revealVisibleNow();

  $$('.magnetic').forEach(b => {
    b.addEventListener('pointermove', e => {
      const r = b.getBoundingClientRect();
      b.style.transform = `translate(${(e.clientX - r.left - r.width / 2) * .16}px, ${(e.clientY - r.top - r.height / 2) * .24}px)`;
    });
    b.addEventListener('pointerleave', () => { b.style.transform = ''; });
  });

  /* ───────── 初始化启动 ───────── */
  AmbientCanvas.init();

  // 初始化白天 / 黑夜模式（优先读取记忆，否则跟随系统暗色偏好）
  const savedMode = storeGet('hh-color-mode', '');
  const initialMode = savedMode === 'day' || savedMode === 'night'
    ? savedMode
    : (matchMedia('(prefers-color-scheme: dark)').matches ? 'night' : 'day');
  const savedAccent = storeGet('hh-accent', 'golden');
  setAccent(savedAccent, false);
  setColorMode(initialMode, false);

  // 先用内建默认 + 本地覆盖完成首屏极速渲染，再异步探测实时后端无缝同步
  applyLocalPolicyOverrides(true);
  renderTasks();
  renderAuthButton();
  refreshAllViews();
  probeAndSync(false);

  const hashMatch = /^#tool\/(.+)$/.exec(location.hash);
  if (hashMatch) setTimeout(() => openTool(hashMatch[1], false), 300);

  window.HHSite = {
    openTool,
    openCheckout,
    openAuthModal,
    openPolicyModal,
    setColorMode,
    setAccent,
    startDownload,
    probeAndSync
  };
})();
