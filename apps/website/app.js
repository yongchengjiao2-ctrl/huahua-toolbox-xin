/* ═══════════════════════════════════════════════════════════════════
   花花工具箱 · 官网交互引擎
   - 金渐层小猫视觉与星尘爪印氛围画布
   - 白天 / 黑夜一键切换与强调色微调
   - BackendBridge 实时后端融合连接层（离线静态预览自动平滑回退）
   - 统一账号体系（Google 邮箱一键登录 / 微信扫码绑手机 / 账号密码 / 手机验证码）
   - 45 项工具收费等级与独立下载由后端管理后台统一配置并实时同步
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
    portalInfo: null,
    matrixSummary: null,
    antiCrackLevel: 'L2_CLOUD_CORE',
    catalog: null,
    serverRuleKeys: new Set()
  };

  function syncPortalCookie(tok) {
    try {
      if (tok) {
        storeSet('huahua_portal_token', tok);
        document.cookie = 'huahua_portal_token=' + encodeURIComponent(tok) + '; path=/; SameSite=Lax' + (location.protocol === 'https:' ? '; Secure' : '');
      } else {
        storeDel('huahua_portal_token');
        document.cookie = 'huahua_portal_token=; path=/; Max-Age=0';
      }
    } catch (e) { /* ignore */ }
  }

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

  const fmtYuan = fen => {
    const n = Number(fen || 0) / 100;
    return Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/\.?0+$/, '');
  };

  function updateConnectionUI() {
    const syncBadge = $('#storeSyncBadge');
    if (!syncBadge) return;
    if (backend.probing) {
      syncBadge.classList.remove('live');
      syncBadge.textContent = '✦ 正在同步工具目录…';
      return;
    }
    const total = HH.tools.length;
    if (backend.connected) {
      syncBadge.classList.add('live');
      syncBadge.textContent = isAdminUser()
        ? `✦ 全部 ${total} 项工具实时同步 · 管理员可前往后台调整`
        : `✦ 全部 ${total} 项工具实时同步`;
    } else {
      syncBadge.classList.remove('live');
      syncBadge.textContent = `✦ 全部 ${total} 项工具目录`;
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
      syncPortalCookie(auth.token);
      renderAuthButton();
      updateConnectionUI();
      return true;
    }
    if (res.status === 401 || res.status === 403) {
      auth.token = '';
      auth.user = null;
      auth.wallet = null;
      storeDel('hh-auth-token');
      syncPortalCookie('');
      renderAuthButton();
      updateConnectionUI();
    }
    return false;
  }

  function syncCatalogToUI(cat) {
    if (!cat) return;
    const products = Array.isArray(cat.products) ? cat.products : [];
    const plans = Array.isArray(cat.plans) ? cat.plans : [];
    const byProdId = Object.fromEntries(products.map(p => [p.id, p]));
    const byPlanId = Object.fromEntries(plans.map(p => [p.id, p]));

    // Sync membership plan cards (price, points, bonusFen, welcome benefits)
    const welcomePts = typeof cat.welcomePoints === 'number' ? cat.welcomePoints : 100;
    const welcomeBonusFen = typeof cat.welcomeBonusFen === 'number' ? cat.welcomeBonusFen : 0;
    backend.welcomePoints = welcomePts;
    backend.welcomeBonusFen = welcomeBonusFen;

    HH.plans.forEach(pl => {
      if (pl.id === 'free') {
        pl.points = `${welcomePts.toLocaleString('zh-CN')} 注册体验积分`;
        pl.bonusFen = welcomeBonusFen;
        return;
      }
      const sp = pl.productId ? byProdId[pl.productId] : null;
      const tierMeta = pl.planTier ? byPlanId[pl.planTier] : null;
      if (sp) {
        pl.price = Number((Number(sp.amountFen || 0) / 100).toFixed(2));
        pl.bonusFen = Number(sp.bonusFen || 0);
        const totalPts = Number(sp.points || 0) + Number(sp.bonusPoints || 0);
        if (totalPts > 0) {
          pl.points = pl.id === 'pro_m'
            ? `每月 ${totalPts.toLocaleString('zh-CN')} 积分`
            : `${totalPts.toLocaleString('zh-CN')} 积分池`;
        }
        if (sp.name) pl.name = sp.name;
        if (sp.badge) pl.badge = sp.badge;
      }
      if (tierMeta) {
        if (tierMeta.maxCollabEditors) pl.editors = tierMeta.maxCollabEditors;
        if (tierMeta.maxConcurrentTasks) pl.tasks = tierMeta.maxConcurrentTasks;
      }
    });

    // Sync recharge topup packs dynamically from server catalog ("points_pack" | "topup")
    const topups = products.filter(p => (p.kind === 'points_pack' || p.kind === 'topup') && p.enabled !== false);
    if (topups.length) {
      HH.packs = topups.map(p => ({
        id: p.id,
        name: p.name,
        price: Number((Number(p.amountFen || 0) / 100).toFixed(2)),
        points: Number(p.points || 0),
        bonusPoints: Number(p.bonusPoints || 0),
        bonus: Number(p.bonusPoints || 0) > 0 ? `+${Number(p.bonusPoints).toLocaleString('zh-CN')} 积分` : `${Number(p.points || 0).toLocaleString('zh-CN')} 积分`,
        bonusFen: Number(p.bonusFen || 0),
        badge: p.badge || (Number(p.bonusFen || 0) > 0 ? `赠 ¥${fmtYuan(p.bonusFen)}` : '永久有效')
      }));
    }

    renderPlansAndFaq();
    if (checkout.classList.contains('show')) renderCheckout();
    if (authModal.classList.contains('show')) renderAuthModal();
  }

  async function fetchPayCatalog() {
    if (!backend.connected) return null;
    const res = await apiFetch('/api/v1/portal/pay/catalog', { timeoutMs: 4500 });
    if (res.ok && res.data && res.data.ok) {
      backend.catalog = res.data;
      syncCatalogToUI(res.data);
      return res.data;
    }
    return null;
  }

  async function fetchPortalSiteInfo() {
    if (!backend.connected) return null;
    const res = await apiFetch('/api/v1/portal/site-info', { timeoutMs: 4500 });
    if (res.ok && res.data && res.data.ok) {
      backend.portalInfo = res.data;
      if (res.data.googleEnabled && res.data.googleClientId && !auth.user) {
        initGoogleOneTapIfAvailable(res.data.googleClientId);
      }
      if (authModal.classList.contains('show')) renderAuthModal();
      return res.data;
    }
    return null;
  }

  let gisLoadedClientId = '';
  function initGoogleOneTapIfAvailable(clientId) {
    if (!clientId || gisLoadedClientId === clientId) return;
    gisLoadedClientId = clientId;
    const mountGis = () => {
      try {
        if (!window.google || !window.google.accounts || !window.google.accounts.id) return;
        window.google.accounts.id.initialize({
          client_id: clientId,
          callback: handleGoogleOneTapCredential,
          auto_select: false,
          cancel_on_tap_outside: true
        });
      } catch (e) { /* ignore GIS init failures in restricted networks */ }
    };
    if (window.google && window.google.accounts && window.google.accounts.id) {
      mountGis();
      return;
    }
    if (document.getElementById('hh-google-gis-script')) return;
    const sc = document.createElement('script');
    sc.id = 'hh-google-gis-script';
    sc.src = 'https://accounts.google.com/gsi/client';
    sc.async = true;
    sc.defer = true;
    sc.onload = mountGis;
    sc.onerror = () => { /* graceful fallback to OAuth popup/redirect */ };
    document.head.appendChild(sc);
  }

  async function handleGoogleOneTapCredential(response) {
    const credential = response && response.credential;
    if (!credential || !backend.connected) return;
    const res = await apiFetch('/api/v1/portal/auth/google/onetap', { json: { credential } });
    if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
      await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
    } else {
      toast((res && res.error) || 'Google 一键登录校验失败，请重试', '⚠', 3800);
    }
  }

  async function probeAndSync(showToast) {
    backend.probing = true;
    updateConnectionUI();

    // file:// 协议或静态预览路径 (/apps/website/) 下未填写 apiBase 时直接进入离线静态预览，避免产生控制台 404
    const isStaticDevPath = !showToast && !backend.apiBase && (location.protocol === 'file:' || /\/apps\/website(\/|$)/.test(location.pathname));
    if (isStaticDevPath) {
      backend.probing = false;
      backend.connected = false;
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
      await fetchPayCatalog();
      await fetchPortalSiteInfo();
      updateConnectionUI();
      await handleIncomingOAuthCallback();
      if (showToast) toast('已同步最新工具与套餐配置', '✦');
      return true;
    }

    backend.probing = false;
    backend.connected = false;
    // 离线模式下恢复本地演示登录态
    const savedDemo = storeGet('hh-demo-user', '');
    if (savedDemo) {
      try { auth.user = JSON.parse(savedDemo); } catch (e) { auth.user = null; }
    }
    updateConnectionUI();
    renderAuthButton();
    refreshAllViews();
    if (showToast) toast('暂时无法连接服务，请稍后重试', '⚠');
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
  ).join('') + `<div class="sep"><b><img class="brand-logo-img xs" src="assets/brand/huahua-logo-128.png" alt="" />花花工具箱 6.0</b>45 项工业级短剧漫剧工具</div>`;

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
    '第 12 集剪映草稿已就绪，点我看看工作台 🎬',
    `45 项短剧漫剧工业工具，全装在这一个窗口里！`,
    '网页端与 Windows 客户端共用同一份实时账单 💎',
    '点顶栏 ☀️/🌙 一键切换白天暖纸与黑夜深炭护眼模式！',
    '支持账号快速注册、微信扫码与 Google 邮箱一键登录 ✨',
    `桌宠库内置 ${HH.brand.petsCount} 位角色，全部永久免费下载！`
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
      metaDesc.content = `花花工具箱：专为短剧与 AI 漫剧团队打造的一体化工业生产工作台，集结 ${m.total} 项专业工具（${m.free} 款永久免费、${m.trial} 款试后付费、${m.paid} 款付费专享、${m.standalone} 款独立下载），网页与客户端同一账号、同一份实时账单。`;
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
      $('#dlList').innerHTML = `<div class="empty" style="grid-column:1/-1;padding:36px 0"><div class="empty-pet">🐾</div><p>该分类下暂未上架独立下载软件，管理员可在后端管理控制台随时上架。</p></div>`;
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
      const giftTag = p.bonusFen > 0
        ? `<div class="plan-gift-pill">🎁 ${p.price ? '开通立赠' : '注册立赠'} ¥${esc(fmtYuan(p.bonusFen))} 赠金</div>`
        : '';
      const ribbonText = p.badge || (p.hot ? (p.bonusFen > 0 ? `最受欢迎 · 赠 ¥${fmtYuan(p.bonusFen)}` : '最受欢迎 · 省 ¥139') : '');
      return `<div class="plan reveal in${p.hot ? ' hot' : ''}" style="transition-delay:${i * 60}ms">
        ${p.hot && ribbonText ? `<span class="plan-ribbon">${esc(ribbonText)}</span>` : ''}
        <h3>${esc(p.name)}</h3><p class="plan-sub">${esc(p.points)}</p>
        <div class="plan-price"><span class="cur">¥</span><b>${p.price}</b><span>${esc(p.unit)}</span></div>
        ${giftTag}
        <div class="plan-kpis"><div><b>${esc(p.discount)}</b><small>算力</small></div><div><b>${p.editors}人</b><small>协作</small></div><div><b>${p.tasks}</b><small>并发</small></div></div>
        <ul>${feats.map(f => `<li>${esc(f)}</li>`).join('')}</ul>
        ${p.price ? `<button type="button" class="btn ${p.hot ? 'btn-ink' : 'btn-ghost'}" data-buy="${esc(p.id)}">立即开通</button>` : `<button type="button" class="btn btn-ghost" data-open-auth="register">免费注册体验</button>`}
      </div>`;
    }).join('');

    $('#packs').innerHTML = HH.packs.map(p => {
      const giftChip = p.bonusFen > 0 ? `<span class="pack-gift">+赠 ¥${esc(fmtYuan(p.bonusFen))}</span>` : '';
      return `<button type="button" class="pack" data-pack-id="${esc(p.id)}"><b>¥${p.price}</b>${esc(p.name)}<em>${esc(p.bonus)}${giftChip}</em><span class="tag tag-soft">${esc(p.badge)}</span></button>`;
    }).join('');

    const rows = [
      ['永久免费 + 试后付费工具', `${m.free} 永久免费 + ${m.trial} 试用`, `全部 ${m.total} 项`, `全部 ${m.total} 项`, `全部 ${m.total} 项`],
      ['核心付费专享（当前 ' + m.paid + ' 项）', 'n', 'y', 'y', 'y'],
      ['独立软件下载（当前 ' + m.standalone + ' 款）', `${m.freeStandalone} 款免费`, '全部支持', '全部支持', '全部支持'],
      ['Web + 客户端统一账号与同一份账单', 'y', 'y', 'y', 'y'],
      ['AI 算力折扣', '原价', '9.0 折', '8.0 折', '7.5 折'],
      ['赠送金额', HH.plans[0].bonusFen > 0 ? `¥${fmtYuan(HH.plans[0].bonusFen)}` : '—', HH.plans[1].bonusFen > 0 ? `¥${fmtYuan(HH.plans[1].bonusFen)}` : '—', HH.plans[2].bonusFen > 0 ? `¥${fmtYuan(HH.plans[2].bonusFen)}` : '—', HH.plans[3].bonusFen > 0 ? `¥${fmtYuan(HH.plans[3].bonusFen)}` : '—'],
      ['包含积分', HH.plans[0].points, HH.plans[1].points, HH.plans[2].points, HH.plans[3].points],
      ['画布协作人数', String(HH.plans[0].editors), String(HH.plans[1].editors), String(HH.plans[2].editors), String(HH.plans[3].editors)],
      ['离线租约', '7 天', '30 天', '30 天', '30 天'],
      ['团队对账与权限管理', 'n', 'n', 'n', 'y']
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
    toast('卡密服务暂时不可用，请稍后重试', '⚠', 3200);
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
        const totalBytes = Number(res.headers.get('content-length') || 0) || Number(p.sizeBytes || 0);
        let blob;
        if (res.body && typeof res.body.getReader === 'function' && totalBytes > 0) {
          const reader = res.body.getReader();
          const chunks = [];
          let received = 0;
          while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            if (value) {
              chunks.push(value);
              received += value.byteLength;
              k.p = Math.min(99, Math.max(5, Math.round((received / totalBytes) * 100)));
              k.size = `${fmtBytes(received)} / ${fmtBytes(totalBytes)}`;
              renderTasks();
            }
          }
          blob = new Blob(chunks, { type: 'application/octet-stream' });
          k.size = fmtBytes(blob.size);
        } else {
          k.p = 70; renderTasks();
          blob = await res.blob();
          if (blob.size > 0) k.size = fmtBytes(blob.size);
        }
        const blobUrl = URL.createObjectURL(blob);
        triggerBrowserDownload(blobUrl, p.file);
        setTimeout(() => URL.revokeObjectURL(blobUrl), 60000);
        k.p = 100; k.done = true; renderTasks();
        recordDownloadHistory({ toolId: '__main__', name: p.name, icon: '🐱', file: p.file, size: k.size, sha256: p.sha256 || '' });
        toast(`下载完成：${p.file}（${k.size}），请双击运行安装向导`, '✅', 4200);
      } catch (err) {
        tasks.shift(); renderTasks();
        toast('下载请求被中断，请检查网络连接后重试', '⚠');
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
    const oa = e.target.closest('[data-open-auth]');
    if (oa) { e.preventDefault(); openAuthModal(oa.dataset.openAuth || 'login'); }
  });

  $('#copyShaBtn').addEventListener('click', () => {
    const sha = HH.mainPackage.sha256 || '';
    if (!sha) {
      toast('安装包 SHA-256 校验码将在正式下载时自动核验', 'ℹ', 3200);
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
    const anyOpen = drawer.classList.contains('show') || checkout.classList.contains('show') || authModal.classList.contains('show') || antibotModal.classList.contains('show');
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

  /* ───────── 统一账号弹窗（登录 / 免费注册 / 微信扫码 / Web+App 统一账单） ───────── */
  const authModal = $('#authModal'), authCard = $('#authCard');
  const authUI = {
    tab: 'login',       // 'login' | 'register' | 'wechat'
    accountTab: 'overview', // 'overview' | 'orders' | 'lease' | 'downloads'
    billFilter: 'all',  // 'all' | 'web' | 'desktop_app' | 'ledgers'
    orders: null,
    ledgers: [],
    billSummary: null,
    ordersLoading: false,
    leaseData: null,
    leaseLoading: false,
    leaseErr: '',
    loginSub: 'password', // 'password' | 'sms'
    regSub: 'password',   // 'password' (免短信立即可用) | 'sms' (手机号短信验证)
    smsCooldown: 0,
    smsTimer: null,
    wxPollTimer: null,
    wxState: '',
    wxMode: '',
    wxAuthorizeUrl: '',
    wxQrImg: '',
    wxMockAvailable: false,
    wxNeedBind: false,
    wxBindToken: '',
    wxNickname: '',
    err: '',
    okMsg: ''
  };

  const GOOGLE_G_SVG = `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="#4285F4" d="M23.49 12.27c0-.79-.07-1.54-.2-2.27H12v4.3h6.45a5.52 5.52 0 0 1-2.39 3.62v3h3.87c2.26-2.08 3.56-5.15 3.56-8.65z"/><path fill="#34A853" d="M12 24c3.24 0 5.95-1.07 7.93-2.91l-3.87-3c-1.07.72-2.44 1.15-4.06 1.15-3.12 0-5.77-2.11-6.72-4.94H1.28v3.1A12 12 0 0 0 12 24z"/><path fill="#FBBC05" d="M5.28 14.3a7.2 7.2 0 0 1 0-4.6V6.6H1.28a12 12 0 0 0 0 10.8l4-3.1z"/><path fill="#EA4335" d="M12 4.76c1.76 0 3.34.61 4.58 1.8l3.44-3.44C17.95 1.19 15.24 0 12 0A12 12 0 0 0 1.28 6.6l4 3.1c.95-2.83 3.6-4.94 6.72-4.94z"/></svg>`;
  const WECHAT_SVG = `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M8.69 3C4.44 3 1 5.93 1 9.54c0 2.04 1.12 3.86 2.86 5.05l-.72 2.15 2.47-1.24c.96.28 2 .43 3.08.43.29 0 .58-.02.86-.04-.19-.6-.29-1.22-.29-1.88 0-3.36 3.11-6.08 6.95-6.08.28 0 .56.02.83.05C16.29 5.08 12.83 3 8.69 3zm-2.55 4.2a1 1 0 1 1 0 2 1 1 0 0 1 0-2zm5.1 0a1 1 0 1 1 0 2 1 1 0 0 1 0-2zm4.97 2.23c-3.2 0-5.8 2.2-5.8 4.92s2.6 4.92 5.8 4.92c.79 0 1.54-.14 2.23-.39l2.03 1.02-.58-1.74C21.18 17.16 22 15.83 22 14.35c0-2.72-2.6-4.92-5.79-4.92zm-2 3.22a.82.82 0 1 1 0 1.64.82.82 0 0 1 0-1.64zm4 0a.82.82 0 1 1 0 1.64.82.82 0 0 1 0-1.64z"/></svg>`;

  function renderQuickOAuthButtons() {
    const gReady = !!(backend.connected && backend.portalInfo && backend.portalInfo.googleEnabled);
    const wxReady = !!(backend.connected && backend.portalInfo && (backend.portalInfo.wechatEnabled || backend.portalInfo.wechatOfficialMode));
    const wxMock = !!(backend.connected && backend.portalInfo && backend.portalInfo.wechatDevMock);
    const gTag = gReady ? '<span class="oauth-badge on">一键</span>' : (backend.connected ? '<span class="oauth-badge">待配置</span>' : '');
    const wxTag = wxReady ? '<span class="oauth-badge on">扫码</span>' : (wxMock ? '<span class="oauth-badge on">测试</span>' : (backend.connected ? '<span class="oauth-badge">待配置</span>' : ''));
    return `<div class="oauth-quick-grid">
      <button type="button" class="oauth-btn oauth-btn-google" id="quickGoogleLoginBtn">${GOOGLE_G_SVG}<span>Google 邮箱</span>${gTag}</button>
      <button type="button" class="oauth-btn oauth-btn-wechat" data-auth-tab="wechat">${WECHAT_SVG}<span>微信扫码</span>${wxTag}</button>
    </div>
    <div class="oauth-divider"><span>或使用花花统一账号</span></div>`;
  }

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
      const admNav = $('#navAdminLink');
      if (admNav) {
        admNav.hidden = !adm;
        admNav.href = (backend.apiBase || '') + '/admin/';
      }
    } else {
      btn.classList.remove('logged-in', 'is-admin');
      btn.textContent = '登录 / 注册';
      btn.title = '统一账号登录或注册，官网与客户端全通用';
      const admNav = $('#navAdminLink');
      if (admNav) admNav.hidden = true;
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

  async function loadAccountOrders() {
    if (!backend.connected || !auth.token) {
      authUI.orders = [];
      authUI.ledgers = [];
      authUI.billSummary = null;
      renderAuthModal();
      return;
    }
    authUI.ordersLoading = true;
    renderAuthModal();
    let res = await apiFetch('/api/v1/portal/billing/statement', { timeoutMs: 5000 });
    if (!res.ok && res.status === 404) {
      res = await apiFetch('/api/v1/portal/pay/orders?page=1&pageSize=30', { timeoutMs: 5000 });
    }
    authUI.ordersLoading = false;
    authUI.orders = (res.ok && res.data && Array.isArray(res.data.orders)) ? res.data.orders : [];
    authUI.ledgers = (res.ok && res.data && Array.isArray(res.data.ledgers)) ? res.data.ledgers : [];
    authUI.billSummary = (res.ok && res.data && res.data.summary) ? res.data.summary : null;
    if (res.ok && res.data && res.data.wallet) auth.wallet = res.data.wallet;
    renderAuthModal();
  }

  async function loadAccountLease() {
    if (!backend.connected || !auth.token) { authUI.leaseData = null; authUI.leaseErr = '请登录后获取 Ed25519 离线权益租约'; renderAuthModal(); return; }
    authUI.leaseLoading = true;
    authUI.leaseErr = '';
    renderAuthModal();
    const res = await apiFetch('/api/v1/membership/lease', { timeoutMs: 5000 });
    authUI.leaseLoading = false;
    if (res.ok && res.data && res.data.token) {
      authUI.leaseData = res.data;
    } else {
      authUI.leaseData = null;
      authUI.leaseErr = res.error || '当前暂不支持签发离线租约';
    }
    renderAuthModal();
  }

  function renderAuthModal() {
    // 已登录：4 标签个人统一账户中心（账户概览 / 统一账单 / 离线租约 / 下载记录）
    if (auth.user) {
      const u = auth.user;
      const adm = isAdminUser();
      const tierMap = { free: '免费体验版', pro_monthly: '个人专业 · 月卡', pro_yearly: '个人专业 · 年卡', studio_flagship: '团队旗舰工作室', pro: '专业会员', studio: '团队旗舰' };
      const curTier = auth.wallet?.currentTier || auth.demoMember || 'free';
      const subPts = auth.wallet && typeof auth.wallet.subPoints === 'number' ? auth.wallet.subPoints : 100;
      const topPts = auth.wallet && typeof auth.wallet.topupPoints === 'number' ? auth.wallet.topupPoints : 0;
      const giftFen = auth.wallet && typeof auth.wallet.giftBalanceFen === 'number' ? auth.wallet.giftBalanceFen : 0;
      const atab = authUI.accountTab || 'overview';

      let tabBody = '';
      if (atab === 'overview') {
        tabBody = `
          <div class="acc-wallet">
            <div class="acc-wallet-top">
              <small>${esc(tierMap[curTier] || curTier)} · Web + App 同账同步</small>
              <b>${subPts + topPts} 积分</b>
            </div>
            <div class="acc-buckets">
              <div>会员桶积分<b>${subPts}</b></div>
              <div>永久桶积分<b>${topPts}</b></div>
              <div>赠送金额<b>¥${esc((giftFen / 100).toFixed(2))}</b></div>
            </div>
          </div>
          <div class="account-card">
            <div class="account-row"><span>账号 / 昵称</span><b>${esc(u.displayName || u.username)}（@${esc(u.username)}）</b></div>
            <div class="account-row"><span>身份角色</span><b>${adm ? '⚙ 平台管理员' : '创作者成员'}</b></div>
            <div class="account-row"><span>绑定手机</span><b>${esc(u.phoneMasked || (u.phone ? u.phone : '未绑定'))}</b></div>
            <div class="account-row"><span>绑定邮箱</span><b>${u.googleBound ? esc(u.googleEmail || u.email || '已绑定') : (u.email ? esc(u.email) : '未绑定')}</b></div>
            <div class="account-row"><span>微信账号</span><b>${u.wechatBound ? esc(u.wechatNickname || '已绑定') : '未绑定'}</b></div>
          </div>
          <div style="display:grid;gap:8px">
            ${adm ? `<a class="btn btn-accent" style="width:100%" href="${esc((backend.apiBase || '') + '/admin/')}" target="_blank" rel="noopener noreferrer">⚙ 进入站长全能管理后台（实时数据 / 公告 / 客服 / Bug / 定价）</a>` : ''}
            <div style="display:flex;gap:8px">
              <button type="button" class="btn btn-ghost" style="flex:1" id="authGoPay">💎 升级会员 / 充值</button>
              <button type="button" class="btn btn-ghost" style="flex:1;color:var(--danger)" id="authLogoutBtn">退出登录</button>
            </div>
          </div>`;
      } else if (atab === 'orders') {
        const stLabel = s => ({ paid: '✓ 已支付', credited: '✓ 已入账', pending: '⏳ 待支付', expired: '已过期', closed: '已关闭' }[s] || s || '处理中');
        const chTag = ch => ch === 'web'
          ? '<span class="ch-pill web">🌐 网页</span>'
          : (ch === 'desktop_app' ? '<span class="ch-pill app">🖥 App</span>' : '<span class="ch-pill sys">🎁 系统</span>');
        const bf = authUI.billFilter || 'all';
        const sum = authUI.billSummary || {};
        const paidYuan = (Number(sum.totalPaidFen || 0) / 100).toFixed(2);
        const bonusYuan = (Number(sum.totalBonusFen || giftFen || 0) / 100).toFixed(2);
        const webCnt = Number(sum.webOrders || 0);
        const appCnt = Number(sum.appOrders || 0);

        if (authUI.ordersLoading) {
          tabBody = `<div class="acc-empty">正在加载 Web + 桌面端统一账单…</div>`;
        } else {
          const summaryHTML = `<div class="bill-summary">
            <div class="bill-kpi"><small>累计实付</small><b>¥${esc(paidYuan)}</b></div>
            <div class="bill-kpi gift"><small>累计获赠金额</small><b>¥${esc(bonusYuan)}</b></div>
            <div class="bill-kpi"><small>双端订单数</small><b>网页 ${webCnt} · App ${appCnt}</b></div>
          </div>
          <div class="bill-filters">
            <div class="bill-chips">
              <button type="button" class="bill-chip${bf === 'all' ? ' active' : ''}" data-bill-filter="all">全部订单</button>
              <button type="button" class="bill-chip${bf === 'web' ? ' active' : ''}" data-bill-filter="web">🌐 网页端</button>
              <button type="button" class="bill-chip${bf === 'desktop_app' ? ' active' : ''}" data-bill-filter="desktop_app">🖥 桌面 App</button>
              <button type="button" class="bill-chip${bf === 'ledgers' ? ' active' : ''}" data-bill-filter="ledgers">📒 赠金积分流水</button>
            </div>
            <button type="button" class="link" id="accRefreshOrders">↻ 刷新</button>
          </div>`;

          if (bf === 'ledgers') {
            const ledList = Array.isArray(authUI.ledgers) ? authUI.ledgers : [];
            tabBody = summaryHTML + (ledList.length
              ? `<div class="acc-list">${ledList.map(le => {
                  const pts = Math.round(Number(le.deltaMicros || 0) / 1000000);
                  const balPts = Math.round((Number(le.subAfterMicros || 0) + Number(le.topupAfterMicros || 0)) / 1000000);
                  const bFen = Number(le.deltaBonusFen || 0);
                  const bAfter = Number(le.bonusFenAfter || 0);
                  const ptsStr = pts !== 0 ? `${pts > 0 ? '+' : ''}${pts} 积分` : '';
                  const bonusStr = bFen !== 0 ? `${bFen > 0 ? '+' : ''}赠金 ¥${(bFen / 100).toFixed(2)}` : '';
                  const rightTop = [ptsStr, bonusStr].filter(Boolean).join(' · ') || '记录';
                  const rightSub = `余额 ${balPts} 分` + (bAfter > 0 ? ` · 赠金 ¥${(bAfter / 100).toFixed(2)}` : '');
                  const tStr = le.createdAt ? new Date(le.createdAt).toLocaleString('zh-CN', { hour12: false }) : '';
                  return `<div class="acc-item">
                    <div style="min-width:0"><b>${chTag(le.clientChannel)}${esc(le.note || le.type || '账本变动')}</b><small>${esc(tStr)}</small></div>
                    <div class="acc-item-r"><b style="color:${(pts >= 0 && bFen >= 0) ? 'var(--free)' : 'var(--ink)'}">${esc(rightTop)}</b><small>${esc(rightSub)}</small></div>
                  </div>`;
                }).join('')}</div>`
              : `<div class="acc-empty">暂无积分或赠金流水记录</div>`);
          } else {
            const list = (authUI.orders || []).filter(o => bf === 'all' || o.clientChannel === bf);
            tabBody = summaryHTML + (list.length
              ? `<div class="acc-list">${list.map(o => {
                  const bfTag = Number(o.bonusFen || 0) > 0 ? `<span class="pack-gift">+赠 ¥${esc(fmtYuan(o.bonusFen))}</span>` : '';
                  return `<div class="acc-item">
                    <div style="min-width:0"><b>${chTag(o.clientChannel)}${esc(o.productName || o.productId || '充值订单')}${bfTag}</b><small>${esc(o.merchantOrderNo || o.orderNo || '')} · ${esc(o.provider || o.channel || '')}</small></div>
                    <div class="acc-item-r"><b>¥${(Number(o.amountCents || 0) / 100).toFixed(2)}</b><small style="color:${o.status === 'paid' || o.status === 'credited' ? 'var(--free)' : 'var(--muted)'}">${esc(stLabel(o.status))}</small></div>
                  </div>`;
                }).join('')}</div>`
              : `<div class="acc-empty">暂无对应渠道的充值订单<div style="margin-top:10px"><button type="button" class="btn btn-accent btn-xs" id="authGoPay">去查看会员与加油包</button></div></div>`);
          }
        }
      } else if (atab === 'lease') {
        if (authUI.leaseLoading) {
          tabBody = `<div class="acc-empty">正在申请 Ed25519 离线权益租约…</div>`;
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
          : `<div class="acc-empty">本次还没有下载记录，去「独立下载中心」挑选需要的轻量工具吧~</div>`;
      }

      authCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-auth-close aria-label="关闭">✕</button>
        <div class="co-head">
          <h3>🐾 统一账号中心</h3>
          <p>Web 官网与 Windows 客户端共用同一账号、同一套赠金余额与同一份账单。</p>
        </div>
        <div class="auth-tabs" role="tablist" style="grid-template-columns:repeat(4,1fr)">
          <button type="button" class="${atab === 'overview' ? 'active' : ''}" data-acc-tab="overview">账户概览</button>
          <button type="button" class="${atab === 'orders' ? 'active' : ''}" data-acc-tab="orders">统一账单</button>
          <button type="button" class="${atab === 'lease' ? 'active' : ''}" data-acc-tab="lease">离线租约</button>
          <button type="button" class="${atab === 'downloads' ? 'active' : ''}" data-acc-tab="downloads">下载记录</button>
        </div>
        ${tabBody}`;
      return;
    }

    const msgHTML = (authUI.err ? `<div class="auth-err">${esc(authUI.err)}</div>` : '') +
      (authUI.okMsg ? `<div class="auth-ok">${esc(authUI.okMsg)}</div>` : '');
    const welcomePts = typeof backend.welcomePoints === 'number' ? backend.welcomePoints : 100;
    const welcomeBonusFen = typeof backend.welcomeBonusFen === 'number' ? backend.welcomeBonusFen : 0;
    const welcomeGiftStr = welcomeBonusFen > 0
      ? `<b>${welcomePts} 体验积分 + ¥${esc(fmtYuan(welcomeBonusFen))} 赠送金额</b>`
      : `<b>${welcomePts} 体验积分</b>`;
    const smsReady = !!(backend.portalInfo && (backend.portalInfo.smsConfigured || backend.portalInfo.smsDevMode));

    let bodyHTML = '';
    if (authUI.tab === 'login') {
      bodyHTML = `
        <div class="auth-hint">网页与 <b>Windows 花花工具箱客户端</b>同一账号登录，会员权益、赠送金额与消费账单实时同步。</div>
        ${msgHTML}
        ${renderQuickOAuthButtons()}
        <div style="display:flex;gap:10px;margin-bottom:12px;font-size:12.5px">
          <button type="button" class="link" data-login-sub="password" style="${authUI.loginSub === 'password' ? 'text-decoration:underline' : 'opacity:.65'}">账号密码登录</button>
          <span style="opacity:.3">|</span>
          <button type="button" class="link" data-login-sub="sms" style="${authUI.loginSub === 'sms' ? 'text-decoration:underline' : 'opacity:.65'}">手机验证码登录</button>
        </div>
        ${authUI.loginSub === 'password' ? `
          <div class="field"><label>用户名或手机号</label><input id="loginAccount" placeholder="输入用户名或手机号" autocomplete="username" /></div>
          <div class="field"><label>登录密码</label><input id="loginPassword" type="password" placeholder="输入登录密码" autocomplete="current-password" /></div>
        ` : `
          ${!smsReady && backend.connected ? `<div class="auth-hint" style="margin-bottom:10px">短信验证码通道尚未开通，建议切换「账号密码登录」或使用 Google 邮箱一键登录。</div>` : ''}
          <div class="field"><label>手机号</label><input id="loginPhone" placeholder="输入 11 位手机号或 +国际区号" /></div>
          <div class="field"><label>短信验证码</label><div class="field-row"><input id="loginSmsCode" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="login" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
        `}
        <button type="button" class="btn btn-accent" style="width:100%;margin-top:4px" id="doLoginBtn">立即登录</button>
        <button type="button" class="btn btn-ghost" style="width:100%;margin-top:9px" data-auth-tab="register">还没有账号？立即免费注册 →</button>`;
    } else if (authUI.tab === 'register') {
      bodyHTML = `
        <div class="auth-hint">免费注册统一账号，立即同步至 <b>Windows 客户端</b>，注册即享 ${welcomeGiftStr}。</div>
        ${msgHTML}
        ${renderQuickOAuthButtons()}
        <div style="display:flex;gap:10px;margin-bottom:12px;font-size:12.5px">
          <button type="button" class="link" data-reg-sub="password" style="${authUI.regSub === 'password' ? 'text-decoration:underline' : 'opacity:.65'}">账号密码快速注册</button>
          <span style="opacity:.3">|</span>
          <button type="button" class="link" data-reg-sub="sms" style="${authUI.regSub === 'sms' ? 'text-decoration:underline' : 'opacity:.65'}">手机短信注册</button>
        </div>
        ${authUI.regSub === 'password' ? `
          <div class="field"><label>用户名（3~48 位字母、数字或 _ . -）</label><input id="regUser" placeholder="例如 huahua_creator" autocomplete="username" /></div>
          <div class="field"><label>登录密码（不少于 6 位）</label><input id="regPass" type="password" placeholder="请设置 6 位以上登录密码" autocomplete="new-password" /></div>
          <div class="field"><label>确认密码</label><input id="regPass2" type="password" placeholder="再次输入登录密码" autocomplete="new-password" /></div>
          <div class="field"><label>常用邮箱或昵称（选填）</label><div class="field-row"><input id="regNick" placeholder="展示昵称" /><input id="regEmail" type="email" placeholder="邮箱（选填）" /></div></div>
          <button type="button" class="btn btn-accent" style="width:100%" id="doRegisterBtn">立即免费注册并登录</button>
        ` : `
          ${!smsReady && backend.connected ? `<div class="auth-hint" style="margin-bottom:10px">短信通道尚未开通，建议直接切换「账号密码快速注册」，无需验证码即可立即注册。</div>` : ''}
          <div class="field"><label>用户名（3~48 位字母、数字或 _ . -）</label><input id="regUser" placeholder="例如 huahua_creator" autocomplete="username" /></div>
          <div class="field"><label>登录密码（不少于 6 位）</label><input id="regPass" type="password" placeholder="设置登录密码" autocomplete="new-password" /></div>
          <div class="field"><label>手机号</label><input id="regPhone" placeholder="中国大陆 11 位手机号或 +国际区号" /></div>
          <div class="field"><label>短信验证码</label><div class="field-row"><input id="regSms" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="register" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
          <div class="field"><label>昵称（选填）</label><input id="regNick" placeholder="展示在协作画布与聊天室的昵称" /></div>
          <button type="button" class="btn btn-accent" style="width:100%" id="doRegisterBtn">注册并立即登录</button>
        `}
        <button type="button" class="btn btn-ghost" style="width:100%;margin-top:9px" data-auth-tab="login">已有账号？返回登录</button>`;
    } else {
      // 微信扫码 + 强制绑手机
      if (!backend.connected) {
        bodyHTML = `<div class="auth-hint">微信扫码服务暂未就绪，请先使用账号密码或稍后再试。</div>${msgHTML}<button type="button" class="btn btn-ghost" style="width:100%" data-auth-tab="register">使用账号密码免费注册 →</button>`;
      } else if (authUI.wxNeedBind) {
        bodyHTML = `
          <div class="auth-hint">✓ 微信授权成功（<b>${esc(authUI.wxNickname || '微信用户')}</b>）！请完成手机号绑定以同步桌面客户端与统一账单。</div>
          ${msgHTML}
          <div class="field"><label>手机号</label><input id="wxBindPhone" placeholder="输入 11 位手机号或 +国际区号" /></div>
          <div class="field"><label>短信验证码</label><div class="field-row"><input id="wxBindSms" placeholder="6 位验证码" maxlength="6" /><button type="button" class="btn btn-soft btn-sm" data-send-sms="bind_phone" ${authUI.smsCooldown > 0 ? 'disabled' : ''}>${authUI.smsCooldown > 0 ? authUI.smsCooldown + 's' : '获取验证码'}</button></div></div>
          <div class="field"><label>设置登录密码（选填，便于后续密码登录）</label><input id="wxBindPass" type="password" placeholder="可选，6 位以上" /></div>
          <button type="button" class="btn btn-accent" style="width:100%" id="doWxBindBtn">完成绑定并登录</button>`;
      } else {
        const wxHint = authUI.wxMode === 'official'
          ? '请使用微信「扫一扫」扫描下方二维码，授权后自动同步账号'
          : (authUI.wxMockAvailable
            ? '微信扫码联调演示模式已开启，可点击下方按钮体验扫码流程'
            : '微信扫码登录通道正在配置中，请先使用「账号密码快速注册」或 Google 邮箱一键登录。');
        const safeWxHref = authUI.wxMode === 'official' ? safeHttpUrl(authUI.wxAuthorizeUrl) : '';
        bodyHTML = `
          <div class="auth-hint">使用微信扫描二维码快速登录，官网与 Windows 客户端账号权益实时合一。</div>
          ${msgHTML}
          <div class="wx-box">
            ${authUI.wxMode === 'official' || authUI.wxMockAvailable
              ? `<div class="wx-qr-frame">${authUI.wxQrImg ? `<img src="${authUI.wxQrImg}" alt="微信登录二维码" />` : '<span style="color:#666;font-size:12px">正在生成二维码…</span>'}</div>`
              : `<div style="font-size:34px;margin-bottom:8px">💬</div>`}
            <p style="font-size:12.5px;color:var(--muted);margin-bottom:12px;line-height:1.55">${wxHint}</p>
            <div style="display:flex;justify-content:center;flex-wrap:wrap;gap:8px">
              ${authUI.wxMode === 'official' || authUI.wxMockAvailable ? `<button type="button" class="btn btn-ghost btn-sm" id="refreshWxQrBtn">刷新二维码</button>` : `<button type="button" class="btn btn-accent btn-sm" data-auth-tab="register">账号密码免费注册</button><button type="button" class="btn btn-ghost btn-sm" data-auth-tab="login">返回账号登录</button>`}
              ${safeWxHref ? `<a class="btn btn-accent btn-sm" href="${esc(safeWxHref)}" target="_blank" rel="noopener noreferrer">新窗口微信扫码</a>` : ''}
              ${authUI.wxMockAvailable ? `<button type="button" class="btn btn-accent btn-sm" id="mockWxScanBtn">体验模拟扫码</button>` : ''}
            </div>
          </div>`;
      }
    }

    authCard.innerHTML = `<button type="button" class="icon-btn drawer-close" data-auth-close aria-label="关闭">✕</button>
      <div class="co-head"><h3>🐾 花花统一账号</h3><p>网页与 Windows 客户端同一账号、同一份实时账单。</p></div>
      <div class="auth-tabs" role="tablist">
        <button type="button" class="${authUI.tab === 'login' ? 'active' : ''}" data-auth-tab="login">账号登录</button>
        <button type="button" class="${authUI.tab === 'register' ? 'active' : ''}" data-auth-tab="register">免费注册</button>
        <button type="button" class="${authUI.tab === 'wechat' ? 'active' : ''}" data-auth-tab="wechat">微信扫码</button>
      </div>
      ${bodyHTML}`;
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

  async function pollWeChatStateOnce(st) {
    if (!st) return false;
    const pr = await apiFetch('/api/v1/portal/auth/wechat/poll?state=' + encodeURIComponent(st));
    if (!pr.ok || !pr.data) return true;
    const status = pr.data.status;
    if (status === 'need_bind_phone' && pr.data.bindToken) {
      clearWxPolling();
      authUI.tab = 'wechat';
      authUI.wxNeedBind = true;
      authUI.wxBindToken = pr.data.bindToken;
      authUI.wxNickname = pr.data.wechatProfile?.nickname || '微信创作者';
      renderAuthModal();
      return false;
    } else if (status === 'authenticated' && (pr.data.accessToken || pr.data.token)) {
      clearWxPolling();
      await finishAuthLogin(pr.data.accessToken || pr.data.token, pr.data.user);
      return false;
    } else if (status === 'expired') {
      clearWxPolling();
      authUI.err = '二维码已过期，请点击刷新二维码重试';
      renderAuthModal();
      return false;
    }
    return true;
  }

  async function startWeChatQR() {
    clearWxPolling();
    authUI.wxNeedBind = false;
    authUI.wxQrImg = '';
    authUI.wxAuthorizeUrl = '';
    authUI.err = '';
    renderAuthModal();
    const res = await apiFetch('/api/v1/portal/auth/wechat/qr', {
      json: { clientChannel: 'web', returnTo: '/website/' }
    });
    if (!res.ok || !res.data || !res.data.state) {
      authUI.err = res.error || '生成微信二维码失败';
      renderAuthModal();
      return;
    }
    authUI.wxState = res.data.state;
    authUI.wxMode = res.data.mode || 'dev_mock';
    authUI.wxAuthorizeUrl = res.data.authorizeUrl || '';
    authUI.wxMockAvailable = !!res.data.mockAvailable;
    authUI.wxQrImg = svgToSafeImgSrc(res.data.qrSvg);
    renderAuthModal();

    authUI.wxPollTimer = setInterval(async () => {
      if (!authModal.classList.contains('show') || authUI.tab !== 'wechat' || !authUI.wxState) {
        clearWxPolling();
        return;
      }
      await pollWeChatStateOnce(authUI.wxState);
    }, 2000);
  }

  function expectedBackendOrigin() {
    try {
      return backend.apiBase ? new URL(backend.apiBase, location.href).origin : location.origin;
    } catch (e) {
      return location.origin;
    }
  }

  function startGoogleLogin() {
    if (!backend.connected) {
      authUI.err = 'Google 登录服务暂未就绪，请稍后再试或使用账号密码登录。';
      renderAuthModal();
      return;
    }
    if (!backend.portalInfo || !backend.portalInfo.googleEnabled) {
      authUI.err = 'Google 邮箱一键登录通道正在配置中，建议先使用「账号密码快速注册」或账号密码登录。';
      renderAuthModal();
      return;
    }
    authUI.err = '';
    authUI.okMsg = '正在拉起 Google 邮箱安全授权窗口…';
    renderAuthModal();
    const base = backend.apiBase || '';
    const popupUrl = base + '/api/v1/portal/auth/google/start?returnTo=' + encodeURIComponent('/website/') + '&mode=popup';
    const w = 500, h = 640;
    const left = Math.max(0, Math.round((screen.width - w) / 2));
    const top = Math.max(0, Math.round((screen.height - h) / 2));
    const pop = window.open(popupUrl, 'huahua_google_oauth', `width=${w},height=${h},left=${left},top=${top},noopener=no`);
    if (!pop) {
      location.href = base + '/api/v1/portal/auth/google/start?returnTo=' + encodeURIComponent('/website/') + '&mode=redirect';
    }
  }

  async function exchangeOAuthCode(code) {
    if (!code) return;
    const res = await apiFetch('/api/v1/portal/auth/oauth/exchange', { json: { code } });
    if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
      await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
    } else {
      authUI.err = (res && res.error) || '第三方登录票据已过期，请重新点击登录';
      if (authModal.classList.contains('show')) renderAuthModal();
      else toast(authUI.err, '⚠', 3800);
    }
  }

  let handledIncomingOAuth = false;
  async function handleIncomingOAuthCallback() {
    if (handledIncomingOAuth) return;
    const params = new URLSearchParams(location.search);
    const oauthCode = (params.get('oauth_code') || '').trim();
    const oauthError = (params.get('oauth_error') || '').trim();
    const wechatState = (params.get('wechat_state') || '').trim();
    if (!oauthCode && !oauthError && !wechatState) return;
    handledIncomingOAuth = true;
    try { history.replaceState(null, '', location.pathname + location.hash); } catch (e) { /* ignore */ }
    if (oauthCode) {
      await exchangeOAuthCode(oauthCode);
    } else if (oauthError) {
      toast(oauthError, '⚠', 4200);
      openAuthModal('login');
      authUI.err = oauthError;
      renderAuthModal();
    } else if (wechatState) {
      openAuthModal('wechat');
      authUI.wxState = wechatState;
      authUI.okMsg = '正在确认微信授权状态…';
      renderAuthModal();
      const cont = await pollWeChatStateOnce(wechatState);
      if (cont && authUI.wxState) {
        clearWxPolling();
        authUI.wxPollTimer = setInterval(() => pollWeChatStateOnce(authUI.wxState), 2000);
      }
    }
  }

  window.addEventListener('message', async e => {
    if (e.origin !== expectedBackendOrigin()) return;
    const data = e.data;
    if (!data || typeof data !== 'object') return;
    if (data.type === 'huahua:oauth:code') {
      if (data.code) {
        await exchangeOAuthCode(data.code);
      } else if (data.error) {
        authUI.err = data.error;
        authUI.okMsg = '';
        if (authModal.classList.contains('show')) renderAuthModal();
        else toast(data.error, '⚠', 3800);
      }
    } else if (data.type === 'huahua:wechat:state' && data.state) {
      authUI.wxState = data.state;
      await pollWeChatStateOnce(data.state);
    }
  });

  async function finishAuthLogin(token, user) {
    auth.token = token;
    auth.user = user;
    storeSet('hh-auth-token', token);
    syncPortalCookie(token);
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

    const regSubBtn = e.target.closest('[data-reg-sub]');
    if (regSubBtn) { authUI.regSub = regSubBtn.dataset.regSub; authUI.err = ''; authUI.okMsg = ''; renderAuthModal(); return; }

    const billFilterBtn = e.target.closest('[data-bill-filter]');
    if (billFilterBtn) { authUI.billFilter = billFilterBtn.dataset.billFilter; renderAuthModal(); return; }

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

    if (e.target.closest('#quickGoogleLoginBtn')) { startGoogleLogin(); return; }
    if (e.target.closest('#authGoPay')) { closeAuthModal(); openCheckout('pro_y', null); return; }

    if (e.target.closest('#authLogoutBtn')) {
      auth.token = ''; auth.user = null; auth.wallet = null; auth.demoMember = '';
      authUI.orders = null; authUI.ledgers = []; authUI.billSummary = null;
      storeDel('hh-auth-token'); storeDel('hh-demo-user'); storeDel('hh-member');
      syncPortalCookie('');
      renderAuthButton();
      updateConnectionUI();
      if (backend.connected) await syncMatrixFromServer();
      else refreshAllViews();
      closeAuthModal();
      toast('已退出统一账号', '👋');
      return;
    }

    const smsBtn = e.target.closest('[data-send-sms]');
    if (smsBtn) {
      if (!backend.connected) { authUI.err = '当前无法发送短信验证码，请稍后再试'; renderAuthModal(); return; }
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
      if (!backend.connected) { authUI.err = '登录服务暂时不可用，请稍后刷新页面重试'; renderAuthModal(); return; }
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
      if (!backend.connected) { authUI.err = '注册服务暂时不可用，请稍后刷新页面重试'; renderAuthModal(); return; }
      if (authUI.regSub === 'password') {
        const username = ($('#regUser')?.value || '').trim();
        const password = $('#regPass')?.value || '';
        const password2 = $('#regPass2')?.value || '';
        const displayName = ($('#regNick')?.value || '').trim();
        const email = ($('#regEmail')?.value || '').trim();
        if (!username) { authUI.err = '请输入用户名（3~48 位字母、数字或 _ . -）'; renderAuthModal(); return; }
        if (password.length < 6) { authUI.err = '登录密码长度不能少于 6 位'; renderAuthModal(); return; }
        if (password !== password2) { authUI.err = '两次输入的密码不一致，请重新核对'; renderAuthModal(); return; }
        const res = await apiFetch('/api/v1/portal/auth/quick-register', {
          json: { username, password, displayName, email }
        });
        if (res.ok && res.data && (res.data.accessToken || res.data.token)) {
          await finishAuthLogin(res.data.accessToken || res.data.token, res.data.user);
        } else {
          authUI.err = res.error || '注册失败，请检查填写内容';
          renderAuthModal();
        }
        return;
      }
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
    if (e.target.id === 'loginAccount' || e.target.id === 'loginPassword' || e.target.id === 'loginSmsCode') { e.preventDefault(); $('#doLoginBtn')?.click(); }
    else if (e.target.id === 'regUser' || e.target.id === 'regPass' || e.target.id === 'regPass2' || e.target.id === 'regEmail' || e.target.id === 'regSms' || e.target.id === 'regNick') { e.preventDefault(); $('#doRegisterBtn')?.click(); }
    else if (e.target.id === 'wxBindSms' || e.target.id === 'wxBindPass') { e.preventDefault(); $('#doWxBindBtn')?.click(); }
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
      sub: `${p.points}${p.bonusFen > 0 ? ` · 额外赠金 ¥${fmtYuan(p.bonusFen)}` : ''} · 算力 ${p.discount}`,
      price: p.price,
      bonusFen: Number(p.bonusFen || 0),
      hot: !!p.hot,
      kind: 'membership'
    }));
    const packItems = HH.packs.map(p => ({
      key: p.id,
      productId: p.id,
      name: p.name,
      sub: `永久有效 · ${p.bonus}${p.bonusFen > 0 ? ` · 额外赠金 ¥${fmtYuan(p.bonusFen)}` : ''}`,
      price: p.price,
      bonusFen: Number(p.bonusFen || 0),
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
      const ordBonusTag = Number(ord.bonusFen || 0) > 0 ? `<div class="plan-gift-pill" style="margin-top:6px">🎁 支付成功自动获赠 ¥${esc(fmtYuan(ord.bonusFen))} 赠金</div>` : '';
      qrBlock = `<div class="co-qr">
        <div class="qr real-qr" style="--c:${ch.color}">${qrSrc ? `<img src="${esc(qrSrc)}" alt="实时支付二维码" />` : '<span style="color:#555;font-size:12px">请点击下方跳转支付</span>'}</div>
        <div class="co-qr-info">
          <small>${esc(ch.name)} · 订单号 ${esc(ord.orderNo || '')}</small>
          <b>¥${(Number(ord.amountCents || 0) / 100).toFixed(2)}</b>
          <small>${esc(ord.productName || cur.name)}</small>
          ${ordBonusTag}
          <div class="timer" id="coTimer">等待扫码支付中…</div>
          ${ord.checkoutMode === 'redirect' && payHref ? `<a class="btn btn-accent btn-xs" style="margin-top:8px" href="${esc(payHref)}" target="_blank" rel="noopener noreferrer">前往收银台支付 →</a>` : ''}
        </div>
      </div>`;
    } else if (live) {
      const curBonusLine = cur.bonusFen > 0 ? `<div class="plan-gift-pill" style="margin-top:6px">🎁 本单额外赠送 ¥${esc(fmtYuan(cur.bonusFen))} 赠金</div>` : '';
      qrBlock = `<div class="co-qr">
        <div class="co-qr-info">
          <small>统一收银台 · 网页与桌面端同一份账单</small>
          <b>¥${Number(cur.price).toFixed(2)}</b>
          <small>${esc(cur.name)} · ${esc(ch.name)}${chMeta ? (chReady ? '（可用）' : '（通道暂未启用）') : ''}</small>
          ${curBonusLine}
        </div>
      </div>
      ${co.err ? `<div class="auth-err">${esc(co.err)}</div>` : (!chReady ? `<div class="auth-hint" style="margin-bottom:12px">「${esc(ch.name)}」收款通道尚未启用，可切换其他已启用渠道或使用 <b>卡密兑换</b> 开通会员。</div>` : '')}
      ${auth.token
        ? (chReady
          ? `<button type="button" class="btn btn-accent" style="width:100%" id="createLiveOrderBtn" ${co.creating ? 'disabled' : ''}>${co.creating ? '正在创建订单并生成二维码…' : `生成 ${esc(ch.name)} 实时可扫二维码`}</button>`
          : `<div style="display:flex;gap:8px"><button type="button" class="btn btn-ghost" style="flex:1" id="createLiveOrderBtn" ${co.creating ? 'disabled' : ''}>重新校验渠道</button><button type="button" class="btn btn-accent" style="flex:1" id="coGoRedeemBtn">改用卡密兑换 →</button></div>`)
        : `<button type="button" class="btn btn-accent" style="width:100%" id="coNeedLoginBtn">先登录统一账号，再生成支付二维码</button>`}
      <p class="co-note">支付成功后积分与赠送金额自动入账，网页端与 Windows 客户端同一份账单秒级同步。</p>`;
    } else {
      qrBlock = `<div class="co-qr">
        <div class="qr" style="--c:${ch.color}">${demoQrHTML()}</div>
        <div class="co-qr-info"><small>${esc(ch.name)}预览码</small><b>¥${Number(cur.price).toFixed(2)}</b><small>${esc(cur.name)}</small><div class="timer" id="coTimer">订单有效期 15:00</div></div>
      </div>
      <button type="button" class="btn btn-accent" style="width:100%" data-co-demo-pay>演示开通成功</button>
      <p class="co-note">当前为本地预览演示，不会产生实际扣款。</p>`;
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
          <span class="nm"><b>${esc(x.name)}${x.hot ? ' 🔥' : ''}${x.bonusFen > 0 ? ` <span class="pack-gift">+赠 ¥${esc(fmtYuan(x.bonusFen))}</span>` : ''}</b><small>${esc(x.sub)}</small></span>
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
      const st = String(res.data?.order?.status || res.data?.status || '');
      if (res.ok && (st === 'paid' || st === 'credited')) {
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
        n: [['桌面壳', 'WebView2 · .NET 10'], ['本机数据', '%LOCALAPPDATA%'], ['离线租约', 'Ed25519 验签'], [total + ' 项工具', '后端策略同步']],
        points: ['零配置开箱即用，断网也能工作', '--watch-stdin 守护，主窗口退出后台自动清理', 'SHA-256 增量升级，同哈希文件秒级跳过', '卸载 100% 保留你的个人数据']
      },
      server: {
        desc: '一键部署到云服务器，支撑短剧 / 漫剧团队实时协作与商业化运营，支持微信扫码与 Google 邮箱一键登录，管理员在后端统一配置 45 项付费策略与支付渠道。',
        node: '--mode server',
        n: [['统一账号', '微信 + Google 登录'], ['后端策略', '45 项付费权威管控'], ['支付网关', '五渠道真实验签'], ['防破解保护', 'L1/L2/L3 云端加密']],
        points: ['WebSocket 实时协作画布与即时通讯', '统一账号体系 + 微信扫码 + Google 邮箱一键登录', '五大支付渠道 AES-GCM 加密密钥与后端管理控制台', 'Caddy / Nginx 反向代理 + 自动 HTTPS 生产级部署']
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
  ['store', 'standalone', 'modes', 'pricing', 'changelog', 'faq', 'contact'].forEach(id => {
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

  // 先用内建默认完成首屏极速渲染，再异步探测实时后端无缝同步权威策略与 OAuth 配置
  renderTasks();
  renderAuthButton();
  refreshAllViews();
  probeAndSync(false);

  /* ───────── 一机一码 · 官网获取注册绑定验证码 ───────── */
  (function initMachineVerifyWidget() {
    const form = $('#mvForm');
    const input = $('#mvMachineInput');
    const issueBtn = $('#mvIssueBtn');
    const resultBox = $('#mvResultBox');
    const codeOut = $('#mvCodeOut');
    const copyBtn = $('#mvCopyBtn');
    const msgEl = $('#mvMsg');
    if (!form || !input) return;

    const params = new URLSearchParams(location.search);
    const qMid = (params.get('machineId') || '').trim();
    if (qMid) {
      input.value = qMid.toUpperCase();
    }
    if (location.hash === '#machine-verify' || qMid) {
      const sec = document.getElementById('machine-verify');
      if (sec) {
        $$('.reveal', sec).forEach(el => el.classList.add('in'));
        setTimeout(() => sec.scrollIntoView({ behavior: 'smooth', block: 'center' }), 220);
      }
    }

    const setMsg = (text, isErr) => {
      if (!msgEl) return;
      msgEl.textContent = text || '';
      msgEl.style.color = isErr ? '#dc2626' : '#059669';
    };

    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const mid = (input.value || '').trim().toUpperCase();
      if (!mid) {
        setMsg('请先粘贴客户端显示的本机设备码（如 HHM-...）', true);
        input.focus();
        return;
      }
      input.value = mid;
      if (issueBtn) {
        issueBtn.disabled = true;
        issueBtn.textContent = '正在匹配生成验证码…';
      }
      setMsg('', false);
      try {
        const res = await apiFetch('/api/v1/portal/machine-code/issue', {
          method: 'POST',
          json: { machineId: mid }
        });
        if (!res.ok || !res.data || !res.data.verifyCode) {
          setMsg(res.error || '生成绑定验证码失败，请确认本机码格式或后端服务已连通', true);
          return;
        }
        const code = String(res.data.verifyCode).trim();
        if (codeOut) codeOut.textContent = code;
        if (resultBox) resultBox.hidden = false;
        setMsg(res.data.message || '一机一码绑定验证码已生成，请返回客户端输入完成注册（15 分钟内有效）', false);
        toast('绑定验证码已生成：' + code, '🔐');
      } finally {
        if (issueBtn) {
          issueBtn.disabled = false;
          issueBtn.textContent = '匹配本机码并生成注册验证码';
        }
      }
    });

    if (copyBtn && codeOut) {
      copyBtn.addEventListener('click', async () => {
        const code = (codeOut.textContent || '').trim();
        if (!code) return;
        try {
          if (navigator.clipboard && navigator.clipboard.writeText) {
            await navigator.clipboard.writeText(code);
          }
          setMsg('已复制验证码：' + code + '，请粘贴到客户端注册页', false);
          toast('已复制验证码 ' + code, '📋');
        } catch (err) {
          setMsg('请手动选中复制验证码：' + code, false);
        }
      });
    }
  })();

  const hashMatch = /^#tool\/(.+)$/.exec(location.hash);
  if (hashMatch) setTimeout(() => openTool(hashMatch[1], false), 300);

  window.HHSite = {
    openTool,
    openCheckout,
    openAuthModal,
    startGoogleLogin,
    setColorMode,
    setAccent,
    startDownload,
    probeAndSync,
    toast,
    getAuth: () => ({
      token: auth.token || '',
      user: auth.user || null,
      apiBase: backend.apiBase || '',
      connected: Boolean(backend.connected)
    })
  };
})();
