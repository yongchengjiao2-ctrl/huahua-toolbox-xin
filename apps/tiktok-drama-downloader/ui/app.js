(() => {
  const state = {
    settings: {
      downloadRoot: '',
      browserMode: 'chrome',
      folderNaming: 'title_id',
      fileNaming: 'zh_pad3',
      exportMp3: false,
      proxyUrl: '',
      effectiveProxy: '',
      proxyLabel: '系统网络直连',
      playerMuted: true,
      browserPaneExpanded: false,
      concurrency: 4,
      preferredUsNode: '',
      restoreNodeOnExit: true,
      strictUsOnly: true,
      videoQuality: '1080p',
    },
    activePlatformTab: 'auto', // 'auto' | 'tiktok' | 'youtube' | 'douyin' | 'xiaohongshu' | 'bilibili' | 'hongguo'
    detectedPlatform: 'auto',
    platformDecision: null,
    usRegion: {
      isUs: false,
      countryCode: '',
      exitIp: '',
      colo: '',
      activeUsNode: '',
      availableUsNodes: [],
      summaryLabel: '🇺🇸 正在锁定美国节点…',
      errorMessage: '',
    },
    proxyToolbox: {
      builtInRunning: false,
      builtInSummary: '',
      builtInInput: '',
      clients: [],
      clientBusyMap: new Map(),
      pasteTargetToolbox: false,
    },
    catalog: null,
    selected: new Set(),
    saved: new Set(),
    savedMeta: new Map(), // ep -> { resolution, sizeBytes, codec }
    failed: new Map(),
    activeStages: new Map(), // ep -> { label, pct }
    batchEpisodes: new Set(),
    batchMaxPct: 0,
    filter: 'all',
    downloading: false,
    paused: false,
    batchTotal: 0,
    batchDone: 0,
    globalSpeed: 0,
    bridgeUrl: '',
    logTotal: 0,
    loggedInEmbedded: false,
  };

  const $ = id => document.getElementById(id);

  function post(type, payload = {}) {
    if (window.chrome && window.chrome.webview) {
      window.chrome.webview.postMessage(JSON.stringify({ type, ...payload }));
    }
  }

  function formatDuration(sec) {
    const total = Math.max(0, Math.round(Number(sec) || 0));
    const m = Math.floor(total / 60);
    const s = total % 60;
    return String(m).padStart(2, '0') + ':' + String(s).padStart(2, '0');
  }

  function formatBytes(bytes) {
    const b = Number(bytes) || 0;
    if (b <= 0) return '0 B';
    if (b < 1024) return b + ' B';
    if (b < 1048576) return (b / 1024).toFixed(1) + ' KB';
    return (b / 1048576).toFixed(2) + ' MB';
  }

  function setSpeedDisplay(bytesPerSec) {
    const mbps = Math.max(0, (Number(bytesPerSec) || 0) / 1048576);
    $('speedReadout').innerHTML = `${mbps.toFixed(2)} <small>MB/s</small>`;
  }

  function addLog(text, kind = '') {
    state.logTotal++;
    $('logCount').textContent = String(state.logTotal);
    const now = new Date();
    const ts = [now.getHours(), now.getMinutes(), now.getSeconds()]
      .map(n => String(n).padStart(2, '0'))
      .join(':');
    const full = `[${ts}] ${text}`;
    $('latestLogLine').textContent = full;

    const row = document.createElement('div');
    row.className = 'log-row' + (kind ? ' ' + kind : '');
    row.textContent = full;
    const list = $('logList');
    list.appendChild(row);
    while (list.children.length > 240) list.removeChild(list.firstChild);
    list.scrollTop = list.scrollHeight;
  }

  function showToast(message, kind = 'info') {
    const host = $('toastHost');
    const div = document.createElement('div');
    div.className = 'toast ' + kind;
    div.textContent = message;
    host.appendChild(div);
    setTimeout(() => div.remove(), 4200);
  }

  function currentEffectiveMode() {
    const isEmbedded = $('tabModeEmbedded').classList.contains('is-active');
    return isEmbedded ? 'embedded' : ($('selectExternalBrowser').value || 'chrome');
  }

  function detectPlatformFromText(raw) {
    const s = String(raw || '').trim();
    if (!s) return 'auto';
    if (/(?:youtube\.com|youtu\.be)\//i.test(s)) return 'youtube';
    if (/(?:bilibili\.com|b23\.tv)\//i.test(s) || /(?:^|[^0-9A-Za-z])BV1[0-9A-Za-z]{9}(?:$|[^0-9A-Za-z])/.test(s)) return 'bilibili';
    if (/(?:xiaohongshu\.com|xhslink\.com|xhslink\.cn)\//i.test(s) || /小红书/.test(s)) return 'xiaohongshu';
    if (/(?:douyin\.com|iesdouyin\.com)\//i.test(s) || /复制打开抖音/.test(s)) return 'douyin';
    if (/(?:hongguoduanju\.com|novelquickapp\.com|changdunovel\.com|fanqienovel\.com|fqnovel\.com)\//i.test(s) || /红果/.test(s)) return 'hongguo';
    if (/tiktok\.com\//i.test(s)) return 'tiktok';
    return 'auto';
  }

  const qualityLabelMap = {
    best: '4K/原画最高尺寸',
    '1440p': '2K (2560×1440)',
    '1080p': '1080P (1920×1080)',
    '720p': '720P (1280×720)',
    '480p': '480P (854×480)',
  };

  const platShortNameMap = {
    tiktok: 'TikTok 短剧',
    youtube: 'YouTube',
    douyin: '国内抖音',
    xiaohongshu: '国内小红书',
    bilibili: 'B站',
    hongguo: '红果短剧',
  };

  function effectiveUiPlatform() {
    // If user explicitly chose a specific platform tab, honor that tab directly!
    if (state.activePlatformTab && state.activePlatformTab !== 'auto') {
      return state.activePlatformTab;
    }
    // In 'auto' (智能识别) tab, inspect the current input box text first; only fall back to parsed catalog when input box is empty
    const rawVal = $('inputLink') ? $('inputLink').value.trim() : '';
    const fromInput = detectPlatformFromText(rawVal);
    if (fromInput && fromInput !== 'auto') return fromInput;
    if (!rawVal && state.catalog && state.catalog.platform) return state.catalog.platform;
    return 'auto';
  }

  function syncPlatformExperienceUI() {
    const isAutoTab = !state.activePlatformTab || state.activePlatformTab === 'auto';
    const eff = effectiveUiPlatform();
    const routeBadge = $('routeModeBadge');
    const qualityWrap = $('qualitySelectWrap');
    const cmdIcon = $('cmdPlatformIcon');
    const parseLabel = $('btnReadCatalogLabel');
    const input = $('inputLink');
    const lfBox = $('loginFreeEngineBox');
    const lfBrowserTools = $('lfBrowserToolsRow');
    const ttBox = $('tiktokModeControls');
    const lfTitle = $('loginFreeTitle');
    const lfDesc = $('loginFreeDesc');

    document.querySelectorAll('#platformTabs .plat-pill').forEach(btn => {
      btn.classList.toggle('is-active', btn.dataset.platform === state.activePlatformTab);
    });

    // Universal Resolution & Dimensions selector is ALWAYS available across all platforms!
    qualityWrap.hidden = false;
    const curQ = $('selectVideoQuality').value || '1080p';
    if (!state.downloading && $('paramRes')) {
      $('paramRes').textContent = qualityLabelMap[curQ] || '1080P (1920×1080)';
    }

    const placeholders = {
      auto: '粘贴任意平台链接或 App 分享口令：TikTok / YouTube / 抖音 v.douyin.com / 小红书 xhslink.com / B站 BV号 / 红果短剧…',
      tiktok: '粘贴 TikTok 短剧任意一集链接或分享文案（强制锁定美国 US 节点，如 https://www.tiktok.com/shortdrama/episode/.../1）',
      youtube: '粘贴 YouTube 视频链接 (youtube.com/watch?v=... / youtu.be/...)、Shorts 短视频或 Playlist 播放列表链接…',
      douyin: '粘贴国内抖音 App 分享口令 (含 https://v.douyin.com/...) 或网页视频链接，也可展开右侧国内浏览器边看边提取…',
      xiaohongshu: '粘贴国内小红书 App 分享文案 (含 http://xhslink.com/...) 或带 xsec_token 链接，也可展开右侧国内浏览器边看边提取…',
      bilibili: '粘贴 B站视频链接 (bilibili.com/video/BV...)、手机分享 b23.tv 短链文案，或直接输入 BV 号（支持分P与合集）…',
      hongguo: '粘贴红果短剧 App 分享口令 (https://novelquickapp.com/s/...) 或红果官网链接 (https://hongguoduanju.com/player/...)',
    };
    input.placeholder = placeholders[state.activePlatformTab] || placeholders.auto;

    // Only show US node switcher dropdown when on TikTok
    if (eff !== 'tiktok') {
      $('selectHeaderUsNode').hidden = true;
    } else if (Array.isArray(state.usRegion.availableUsNodes) && state.usRegion.availableUsNodes.length > 0) {
      $('selectHeaderUsNode').hidden = false;
    }

    if (eff === 'douyin') {
      cmdIcon.textContent = isAutoTab ? '✨' : '🎶';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 免登录解析抖音';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配国内抖音' : '🇨🇳 国内抖音 · 国内网直连 (免登录)';
      routeBadge.classList.add('is-cn');
      lfBox.hidden = false;
      lfBrowserTools.hidden = false;
      ttBox.hidden = true;
      $('modeHintBadge').textContent = '国内网直连无水印';
      lfTitle.textContent = '🔓 国内抖音无水印高清直连引擎已激活';
      lfDesc.textContent = '自动绕开海外梯子走国内网络直连；支持右上角选择目标分辨率尺寸，也可打开右侧国内浏览器查看任意视频一键提取！';
    } else if (eff === 'xiaohongshu') {
      cmdIcon.textContent = isAutoTab ? '✨' : '📕';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 免登录解析小红书';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配小红书' : '🇨🇳 国内小红书 · 国内网直连 (免登录)';
      routeBadge.classList.add('is-cn');
      lfBox.hidden = false;
      lfBrowserTools.hidden = false;
      ttBox.hidden = true;
      $('modeHintBadge').textContent = '国内网直连无水印';
      lfTitle.textContent = '🔓 小红书无水印原画母片直连引擎已激活';
      lfDesc.textContent = '粘贴 App 分享口令 (xhslink.com/...) 免登录直取无水印原画；或在右侧国内浏览器打开任意可查看视频笔记一键提取！';
    } else if (eff === 'bilibili') {
      cmdIcon.textContent = isAutoTab ? '✨' : '📺';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 免登录解析 B站';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配 B站' : '🇨🇳 B站 · 国内网直连 (免登录真1080P)';
      routeBadge.classList.add('is-cn');
      lfBox.hidden = false;
      lfBrowserTools.hidden = false;
      ttBox.hidden = true;
      $('modeHintBadge').textContent = '免登录国内直连';
      lfTitle.textContent = '🔓 B站免登录真 1080P 原生直连引擎已激活';
      lfDesc.textContent = '自动绕开海外代理走国内宽带满速拉流，支持单视频、多P分集与 UP 主合集批量无损合成。';
    } else if (eff === 'hongguo') {
      cmdIcon.textContent = isAutoTab ? '✨' : '🍎';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 免登录解析红果';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配红果短剧' : '🇨🇳 红果短剧 · 国内网直连 (免登录)';
      routeBadge.classList.add('is-cn');
      lfBox.hidden = false;
      lfBrowserTools.hidden = false;
      ttBox.hidden = true;
      $('modeHintBadge').textContent = '免登录国内直连';
      lfTitle.textContent = '🔓 红果短剧国内直连解析与在线播放引擎已激活';
      lfDesc.textContent = '自动核对全剧总集数与每集真实时长，并在右侧内置浏览器同步打开红果官方网页播放器。';
    } else if (eff === 'youtube') {
      cmdIcon.textContent = isAutoTab ? '✨' : '▶';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 免登录解析 YouTube';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配 YouTube' : '🌐 YouTube · 海外节点直下 (免登录)';
      routeBadge.classList.remove('is-cn');
      lfBox.hidden = false;
      lfBrowserTools.hidden = false;
      ttBox.hidden = true;
      $('modeHintBadge').textContent = '海外节点免登录';
      lfTitle.textContent = '🔓 YouTube 海外节点免登录 4K/1080P 引擎已激活';
      lfDesc.textContent = '自动采用海外代理节点下载，全程无需登录 Google 账号，支持自由选择 4K/2K/1080P/720P 分辨率尺寸。';
    } else if (eff === 'tiktok') {
      cmdIcon.textContent = isAutoTab ? '✨' : '🎵';
      parseLabel.textContent = isAutoTab ? '⚡ 智能解析' : '⚡ 解析 TikTok 全集';
      routeBadge.textContent = isAutoTab ? '✨ 智能识别 · 已匹配 TikTok' : '🇺🇸 TikTok · 强制美区专线';
      routeBadge.classList.remove('is-cn');
      lfBox.hidden = true;
      lfBrowserTools.hidden = true;
      ttBox.hidden = false;
      syncModeTabsUI(currentEffectiveMode());
    } else {
      cmdIcon.textContent = '✨';
      parseLabel.textContent = '⚡ 智能解析';
      routeBadge.textContent = '✨ 智能识别模式就绪';
      routeBadge.classList.remove('is-cn');
      lfBox.hidden = true;
      lfBrowserTools.hidden = true;
      ttBox.hidden = false;
      syncModeTabsUI(currentEffectiveMode());
    }

    updateBrowserPaneUI(state.settings.browserPaneExpanded);
  }

  function syncModeTabsUI(mode) {
    const isEmbedded = mode === 'embedded';
    $('tabModeExternal').classList.toggle('is-active', !isEmbedded);
    $('tabModeEmbedded').classList.toggle('is-active', isEmbedded);
    $('externalBrowserBox').hidden = isEmbedded;
    $('embeddedBrowserBox').hidden = !isEmbedded;
    const eff = effectiveUiPlatform();
    if (eff === 'tiktok' || eff === 'auto') {
      $('modeHintBadge').textContent = isEmbedded
        ? (state.loggedInEmbedded ? '内置已登录' : '独立内置引擎')
        : '免在软件内登录';
    }
    if (!isEmbedded && ['chrome', 'edge', 'default', 'manual'].includes(mode)) {
      $('selectExternalBrowser').value = mode;
    }
  }

  function updateBrowserPaneUI(expanded) {
    state.settings.browserPaneExpanded = !!expanded;
    const eff = effectiveUiPlatform();
    const isDom = ['douyin', 'xiaohongshu', 'bilibili', 'hongguo'].includes(eff);
    const kind = isDom ? '国内浏览器' : (eff === 'youtube' ? '海外浏览器' : '美区浏览器');
    $('toggleBrowserLabel').textContent = expanded ? `收起${kind}` : `展开${kind}`;
  }

  function applyPlatformDecisionToUI(d) {
    if (!d) return;
    state.platformDecision = d;
    const banner = $('preflightBanner');
    const netBadge = $('pfNetBadge');
    const loginBadge = $('pfLoginBadge');
    const headerPill = $('usRegionPill');
    const headerText = $('usRegionText');

    banner.hidden = false;
    banner.classList.toggle('is-err', !d.networkReady);
    banner.classList.toggle('is-warn', !!d.networkReady && !!d.requiresLogin && !d.loginReady);

    netBadge.textContent = d.networkHeadline || '网络已就绪';
    netBadge.classList.toggle('is-err', !d.networkReady);
    netBadge.classList.toggle('is-overseas', d.networkMode === 'overseas_proxy');

    loginBadge.textContent = d.loginBadge || (d.requiresLogin ? '🔑 需登录账号' : '🔓 无需登录');
    loginBadge.classList.toggle('is-need-login', !!d.requiresLogin && !d.loginReady);

    $('pfNetDetail').textContent = d.networkDetail || '';
    $('pfLoginDetail').textContent = d.loginPrompt || '';

    // Sync top header network pill dynamically to match the chosen platform's network channel!
    headerPill.classList.remove('is-checking');
    headerPill.classList.toggle('is-blocked', !d.networkReady);
    headerText.textContent = d.networkHeadline || '网络已就绪';
    headerPill.title = d.networkDetail || '点击重新校验当前平台网络通道';

    // Action buttons inside Pre-Flight Banner
    const isDomesticViewable = d.platform === 'douyin' || d.platform === 'xiaohongshu';
    $('btnPreflightToolbox').hidden = !!d.networkReady || d.networkMode === 'domestic_direct';
    $('btnPreflightLogin').hidden = !(d.platform === 'tiktok' && !state.loggedInEmbedded);
    $('btnPreflightOpenBrowser').hidden = !isDomesticViewable;
    $('btnPreflightGrab').hidden = !isDomesticViewable;
  }

  function selectPlatformAndDecide(platform) {
    $('homePortalModal').hidden = true;
    state.activePlatformTab = platform || 'auto';
    state.detectedPlatform = state.activePlatformTab !== 'auto'
      ? state.activePlatformTab
      : detectPlatformFromText($('inputLink').value);
    syncPlatformExperienceUI();

    if (state.activePlatformTab !== 'auto') {
      post('select_platform', { platform: state.activePlatformTab });
    } else {
      $('preflightBanner').hidden = true;
    }
    $('inputLink').focus();
  }

  function cleanUsNodeShortName(raw) {
    if (!raw) return '自动优选美区';
    let s = String(raw).replace(/🇺🇲|🇺🇸/g, '').trim();
    const pipe = s.indexOf('|');
    if (pipe > 0) s = s.slice(0, pipe).trim();
    return s.length > 16 ? s.slice(0, 16) : s;
  }

  function applyUsRegionToUI(us) {
    if (!us) return;
    state.usRegion = { ...state.usRegion, ...us };
    const pill = $('usRegionPill');
    const txt = $('usRegionText');
    pill.classList.remove('is-checking');
    pill.classList.toggle('is-blocked', !state.usRegion.isUs);
    txt.textContent = state.usRegion.summaryLabel || (state.usRegion.isUs ? '🇺🇸 美区专线已锁定' : '⛔ 非美国节点');
    pill.title = state.usRegion.isUs
      ? `美国出口 IP: ${state.usRegion.exitIp || '-'} (${state.usRegion.colo || 'US'}) · 点击重新测速校验`
      : (state.usRegion.errorMessage || '点击重新检测并锁定美国节点');

    const nodes = Array.isArray(state.usRegion.availableUsNodes) ? state.usRegion.availableUsNodes : [];
    const headerSel = $('selectHeaderUsNode');
    const modalSel = $('selectPreferredUsNode');
    const pref = us.preferredUsNode !== undefined ? (us.preferredUsNode || '') : (state.settings.preferredUsNode || '');

    if (nodes.length > 0) {
      headerSel.hidden = false;
      headerSel.innerHTML = '<option value="">⚡ 自动最快美区</option>' +
        nodes.map(n => `<option value="${escapeHtml(n)}">🇺🇸 ${escapeHtml(cleanUsNodeShortName(n))}</option>`).join('');
      headerSel.value = nodes.includes(pref) ? pref : '';
    } else {
      headerSel.hidden = true;
    }

    modalSel.innerHTML = '<option value="">自动测速并锁定延迟最低的美国 (US) 节点（推荐）</option>' +
      nodes.map(n => `<option value="${escapeHtml(n)}">${escapeHtml(n)}</option>`).join('');
    modalSel.value = nodes.includes(pref) ? pref : '';
  }

  function renderProxyToolboxUI(tb) {
    if (tb) {
      state.proxyToolbox.builtInRunning = !!tb.builtInRunning;
      state.proxyToolbox.builtInSummary = tb.builtInSummary || '';
      if (typeof tb.builtInInput === 'string' && !$('inputBuiltInNodes').value) {
        $('inputBuiltInNodes').value = tb.builtInInput;
      }
      if (Array.isArray(tb.clients)) {
        state.proxyToolbox.clients = tb.clients;
      }
    }

    const badge = $('builtInStatusBadge');
    const stopBtn = $('btnStopBuiltInNodes');
    if (state.proxyToolbox.builtInRunning) {
      badge.textContent = '🟢 内置直连运行中 · ' + (state.proxyToolbox.builtInSummary || '美区加速已启用');
      badge.classList.add('is-running');
      stopBtn.hidden = false;
    } else {
      badge.textContent = '待导入或使用外部代理';
      badge.classList.remove('is-running');
      stopBtn.hidden = true;
    }

    const grid = $('proxyClientsGrid');
    grid.innerHTML = '';
    for (const c of state.proxyToolbox.clients) {
      const busyMsg = state.proxyToolbox.clientBusyMap.get(c.id);
      const card = document.createElement('div');
      card.className = 'proxy-client-card' + (c.isBundledOffline ? ' is-bundled' : '');

      const badgeText = c.isInstalled ? '✓ 本机已安装' : (c.badge || '');
      const badgeCls = c.isInstalled ? 'is-cyan' : (c.isBundledOffline ? 'is-emerald' : '');
      const installLabel = busyMsg
        ? busyMsg
        : (c.isInstalled ? `▶ 启动 ${c.name}` : (['karing', 'flclash'].includes(c.id) ? '按需下载并校验' : '打开官方发布页'));
      const pushLabel = c.id === 'v2rayn' ? '📋 复制节点导入' : '⚡ 一键导入节点';

      card.innerHTML = `
        <div>
          <div class="pcc-top">
            <div><span class="pcc-name">${escapeHtml(c.name)}</span><span class="pcc-ver">${escapeHtml(c.version)}</span></div>
            <span class="pcc-badge ${badgeCls}">${escapeHtml(badgeText)}</span>
          </div>
          <div class="pcc-proto">${escapeHtml(c.protocols)}</div>
          <p class="pcc-desc">${escapeHtml(c.description)}</p>
        </div>
        <div class="pcc-actions">
          <button type="button" class="pcc-btn is-primary" data-act="install" data-cid="${escapeHtml(c.id)}" ${busyMsg ? 'disabled' : ''}>${escapeHtml(installLabel)}</button>
          <button type="button" class="pcc-btn" data-act="push" data-cid="${escapeHtml(c.id)}">${escapeHtml(pushLabel)}</button>
        </div>
      `;
      grid.appendChild(card);
    }
  }

  function updateMetricsAndCounters() {
    const total = state.catalog ? state.catalog.episodes.length : 0;
    const saved = state.saved.size;
    const sel = state.selected.size;
    const active = state.activeStages.size;
    const failed = state.failed.size;

    $('statTotal').textContent = String(total);
    $('statSaved').textContent = String(saved);
    $('statSelected').textContent = String(sel);

    $('cntAll').textContent = String(total);
    $('cntActive').textContent = String(active);
    $('cntSaved').textContent = String(saved);
    $('cntFailed').textContent = String(failed);

    $('selectedCountLabel').hidden = sel === 0;
    $('selectedCountLabel').textContent = `${sel} 集`;

    $('idleActionRow').hidden = state.downloading;
    $('runningActionRow').hidden = !state.downloading;

    $('btnStartDownload').disabled = state.downloading || !state.catalog || sel === 0;
    $('btnReadCatalog').disabled = state.downloading;
    $('btnPauseResume').textContent = state.paused ? '▶ 继续下载' : '⏸ 暂停下载';

    $('btnRetryFailed').hidden = state.downloading || failed === 0;
    if (failed > 0) {
      $('btnRetryFailed').textContent = `↻ 重试 (${failed})`;
    }
  }

  function shouldShowByFilter(epNum) {
    if (state.filter === 'all') return true;
    if (state.filter === 'active') return state.activeStages.has(epNum);
    if (state.filter === 'saved') return state.saved.has(epNum);
    if (state.filter === 'failed') return state.failed.has(epNum);
    return true;
  }

  function renderEpisodeGrid() {
    const grid = $('episodeGrid');
    const noticeBanner = $('catalogNoticeBanner');
    if (!state.catalog) {
      grid.hidden = true;
      noticeBanner.hidden = true;
      $('emptyCatalogPlaceholder').hidden = false;
      updateMetricsAndCounters();
      return;
    }

    if (state.catalog.noticeMessage) {
      $('catalogNoticeText').textContent = '💡 ' + state.catalog.noticeMessage;
      const hasLockedDrm = state.catalog.platform === 'hongguo' && state.catalog.episodes.some(e => !!e.isLocked);
      $('crossSearchRow').hidden = !hasLockedDrm;
      noticeBanner.hidden = false;
    } else {
      noticeBanner.hidden = true;
      $('crossSearchRow').hidden = true;
    }

    $('emptyCatalogPlaceholder').hidden = true;
    grid.hidden = false;
    grid.innerHTML = '';

    const plat = state.catalog.platform || 'tiktok';
    const isSingle = !!state.catalog.isSingleVideo && state.catalog.episodes.length === 1;
    const anyTitles = state.catalog.episodes.some(e => !!e.title);
    grid.classList.toggle('is-single-item', isSingle);
    grid.classList.toggle('has-titles', !isSingle && anyTitles);

    for (const ep of state.catalog.episodes) {
      const num = ep.number;
      if (!shouldShowByFilter(num)) continue;

      const isSelected = state.selected.has(num);
      const isSaved = state.saved.has(num);
      const isFailed = state.failed.has(num);
      const isLocked = !!ep.isLocked;
      const activeInfo = state.activeStages.get(num);
      const isActive = !!activeInfo;
      const savedInfo = state.savedMeta.get(num);

      const tile = document.createElement('div');
      tile.className = 'ep-tile';
      tile.id = 'ep-tile-' + num;
      if (isSelected) tile.classList.add('is-selected');
      if (isSaved) tile.classList.add('is-saved');
      if (isFailed) tile.classList.add('is-failed');
      if (isActive) tile.classList.add('is-active');
      if (isLocked && !isSaved) tile.classList.add('is-locked');

      let statusText = isSaved
        ? (savedInfo && savedInfo.sizeBytes
          ? `✓ 已完成 · ${formatBytes(savedInfo.sizeBytes)} (双击播放)`
          : '✓ 已完成 (双击播放)')
        : (isLocked ? '🔒 官方DRM加密 (右侧可看)' : (isSelected ? '已选待下载' : '未勾选'));
      let pct = isSaved ? 100 : 0;
      if (isFailed) statusText = '✕ 失败(悬停查看原因)';
      if (isActive) {
        statusText = activeInfo.label;
        pct = activeInfo.pct || 8;
      }

      const singleLabels = {
        youtube: '▶ YouTube 视频',
        bilibili: '📺 B站视频',
        douyin: '🎶 抖音无水印原画',
        xiaohongshu: '📕 小红书无水印原画',
      };
      const numBadge = isSingle
        ? (singleLabels[plat] || `EP ${String(num).padStart(3, '0')}`)
        : ((plat === 'bilibili' || plat === 'youtube') ? `P ${String(num).padStart(3, '0')}` : `EP ${String(num).padStart(3, '0')}`);

      const resChipText = (savedInfo && savedInfo.resolution) || ep.resolutionText || '';
      const resChipHtml = resChipText
        ? `<span class="tile-res-chip">${escapeHtml(resChipText)}</span>`
        : '';

      const epTitleHtml = ep.title
        ? `<div class="tile-title">${escapeHtml(ep.title)}</div>`
        : '';

      tile.title = isFailed
        ? `未完成：${state.failed.get(num)}（可点击重试）`
        : (isLocked
          ? (ep.lockReason || '本集受官方 DRM 加密保护')
          : (isSaved
            ? `${ep.title || ('第 ' + num + ' 集')} 已下载，双击在资源管理器打开`
            : `${ep.title || ('第 ' + num + ' 集')} · 时长 ${formatDuration(ep.duration)}`));

      tile.innerHTML = `
        <div class="tile-head">
          <span class="tile-num">${escapeHtml(numBadge)}</span>
          <span class="tile-meta-right">${resChipHtml}<span class="tile-dur">${formatDuration(ep.duration)}</span></span>
        </div>
        ${epTitleHtml}
        <div class="tile-foot">
          <span class="tile-status" id="tile-st-${num}">${escapeHtml(statusText)}</span>
        </div>
        <div class="tile-bar"><div class="tile-bar-fill" id="tile-bar-${num}" style="width:${pct}%"></div></div>
      `;

      tile.addEventListener('click', () => {
        if (state.downloading) return;
        if (isLocked && !isSaved) {
          showToast(ep.lockReason || '该集由红果官方启用了 DRM 视频帧加密保护，可在右侧内置浏览器在线观看，或点上方按钮在 B站 / YouTube / 抖音一键搜全集下载。', 'warning');
          return;
        }
        if (state.selected.has(num)) state.selected.delete(num);
        else state.selected.add(num);
        renderEpisodeGrid();
      });

      tile.addEventListener('dblclick', (ev) => {
        ev.stopPropagation();
        if (state.saved.has(num)) {
          post('open_episode_file', { episode: num });
        }
      });

      grid.appendChild(tile);
    }

    updateMetricsAndCounters();
  }

  function updateSingleTileLive(num) {
    const stEl = document.getElementById('tile-st-' + num);
    const barEl = document.getElementById('tile-bar-' + num);
    const tileEl = document.getElementById('ep-tile-' + num);
    const info = state.activeStages.get(num);
    if (!tileEl || !stEl || !barEl || !info) return;
    tileEl.classList.add('is-active');
    tileEl.classList.remove('is-failed');
    stEl.textContent = info.label;
    barEl.style.width = Math.max(6, Math.min(100, info.pct || 8)) + '%';
  }

  function escapeHtml(str) {
    return String(str || '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');
  }

  function applySettingsToUI(s) {
    state.settings = { ...state.settings, ...s };
    $('folderDisplay').textContent = state.settings.downloadRoot || '';
    $('folderDisplay').title = state.settings.downloadRoot || '';
    $('chkExportMp3').checked = !!state.settings.exportMp3;
    $('selectConcurrency').value = String(state.settings.concurrency || 4);
    $('selectFolderNaming').value = state.settings.folderNaming || 'title_id';
    $('selectFileNaming').value = state.settings.fileNaming || 'zh_pad3';
    $('inputProxyUrl').value = state.settings.proxyUrl || '';
    $('chkRestoreNodeOnExit').checked = state.settings.restoreNodeOnExit !== false;
    if (state.settings.videoQuality) {
      $('selectVideoQuality').value = state.settings.videoQuality;
    }
    syncModeTabsUI(state.settings.browserMode || 'chrome');
    updateBrowserPaneUI(state.settings.browserPaneExpanded);
    syncPlatformExperienceUI();
  }

  function persistQuickSettings() {
    const mode = currentEffectiveMode();
    state.settings.browserMode = mode;
    state.settings.exportMp3 = $('chkExportMp3').checked;
    state.settings.concurrency = parseInt($('selectConcurrency').value, 10) || 4;
    state.settings.videoQuality = $('selectVideoQuality').value || '1080p';
    post('save_settings', { ...state.settings });
  }

  // ================= UI Event Listeners =================
  $('btnOpenHomePortal').addEventListener('click', () => {
    if (!state.downloading) $('homePortalModal').hidden = false;
  });
  $('btnCloseHomePortal').addEventListener('click', () => { $('homePortalModal').hidden = true; });
  $('btnSkipHomeAuto').addEventListener('click', () => { selectPlatformAndDecide('auto'); });

  $('homePlatformCards').addEventListener('click', (e) => {
    const card = e.target.closest('button[data-pick-platform]');
    if (!card || state.downloading) return;
    selectPlatformAndDecide(card.dataset.pickPlatform);
  });

  $('platformTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-platform]');
    if (!btn || state.downloading) return;
    selectPlatformAndDecide(btn.dataset.platform || 'auto');
  });

  $('inputLink').addEventListener('input', () => {
    const det = detectPlatformFromText($('inputLink').value);
    const prev = state.detectedPlatform;
    state.detectedPlatform = det !== 'auto' ? det : state.activePlatformTab;
    syncPlatformExperienceUI();
    if (det !== 'auto' && det !== prev && !state.downloading) {
      post('select_platform', { platform: det });
    }
  });

  $('selectVideoQuality').addEventListener('change', () => {
    const curQ = $('selectVideoQuality').value || '1080p';
    if ($('paramRes')) $('paramRes').textContent = qualityLabelMap[curQ] || '1080P (1920×1080)';
    persistQuickSettings();
  });

  $('crossSearchRow').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-xsearch]');
    if (!btn || !state.catalog) return;
    post('cross_search_drama', {
      keyword: state.catalog.title || '',
      platform: btn.dataset.xsearch,
    });
  });

  $('btnPaste').addEventListener('click', () => post('paste_clipboard'));

  $('btnReadCatalog').addEventListener('click', () => {
    if (state.downloading || $('btnReadCatalog').disabled) return;
    const link = $('inputLink').value.trim();
    if (!link) {
      showToast('请先粘贴视频或短剧链接（支持 TikTok / YouTube / 抖音 / 小红书 / B站 / 红果）。', 'warning');
      $('inputLink').focus();
      return;
    }
    $('btnReadCatalog').disabled = true;
    const hint = (state.activePlatformTab && state.activePlatformTab !== 'auto')
      ? state.activePlatformTab
      : 'auto';
    post('read_catalog', { link, platform: hint });
  });

  $('inputLink').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      $('btnReadCatalog').click();
    }
  });

  $('tabModeExternal').addEventListener('click', () => {
    if (state.downloading) return;
    syncModeTabsUI($('selectExternalBrowser').value || 'chrome');
    persistQuickSettings();
  });

  $('tabModeEmbedded').addEventListener('click', () => {
    if (state.downloading) return;
    syncModeTabsUI('embedded');
    persistQuickSettings();
  });

  $('selectExternalBrowser').addEventListener('change', () => {
    if (state.downloading) return;
    syncModeTabsUI($('selectExternalBrowser').value);
    persistQuickSettings();
  });

  $('selectConcurrency').addEventListener('change', persistQuickSettings);
  $('chkExportMp3').addEventListener('change', persistQuickSettings);

  $('btnOpenExtGuide').addEventListener('click', () => { $('extGuideModal').hidden = false; });
  $('btnCloseExtGuide').addEventListener('click', () => { $('extGuideModal').hidden = true; });
  $('btnGotItExtGuide').addEventListener('click', () => { $('extGuideModal').hidden = true; });
  $('btnOpenExtDirNow').addEventListener('click', () => {
    post('open_extension_dir');
    showToast('已打开扩展目录，并将 chrome://extensions 复制到了剪贴板！', 'success');
  });

  $('btnOpenEmbeddedLogin').addEventListener('click', () => {
    post('browser_nav', { action: 'login' });
  });

  $('usRegionPill').addEventListener('click', () => {
    if (state.downloading) return;
    const eff = effectiveUiPlatform();
    if (eff && eff !== 'auto' && eff !== 'tiktok') {
      post('select_platform', { platform: eff });
    } else {
      post('verify_us_node');
    }
  });

  $('selectHeaderUsNode').addEventListener('change', () => {
    const nodeName = $('selectHeaderUsNode').value || '';
    state.settings.preferredUsNode = nodeName;
    post('select_us_node', { nodeName });
  });

  $('btnCopyBridgeUrl').addEventListener('click', () => {
    if (state.bridgeUrl) {
      post('copy_text', { text: state.bridgeUrl });
      showToast('已复制浏览器直连地址到剪贴板。', 'success');
    }
  });

  $('btnPickFolder').addEventListener('click', () => { if (!state.downloading) post('pick_folder'); });
  $('btnOpenFolder').addEventListener('click', () => post('open_folder'));

  $('filterTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-filter]');
    if (!btn) return;
    state.filter = btn.dataset.filter;
    document.querySelectorAll('#filterTabs .f-tab').forEach(b => b.classList.toggle('is-active', b === btn));
    renderEpisodeGrid();
  });

  $('quickSelectBar').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-sel]');
    if (!btn || !state.catalog || state.downloading) return;
    const mode = btn.dataset.sel;
    if (mode === 'all') {
      state.catalog.episodes.forEach(ep => { if (!ep.isLocked) state.selected.add(ep.number); });
    } else if (mode === 'undownloaded') {
      state.selected.clear();
      state.catalog.episodes.forEach(ep => {
        if (!ep.isLocked && !state.saved.has(ep.number)) state.selected.add(ep.number);
      });
    } else if (mode === 'invert') {
      state.catalog.episodes.forEach(ep => {
        if (ep.isLocked) return;
        if (state.selected.has(ep.number)) state.selected.delete(ep.number);
        else state.selected.add(ep.number);
      });
    } else if (mode === 'none') {
      state.selected.clear();
    }
    renderEpisodeGrid();
  });

  $('btnApplyRange').addEventListener('click', () => {
    if (!state.catalog || state.downloading) return;
    const s = parseInt($('inputRangeStart').value, 10);
    const e = parseInt($('inputRangeEnd').value, 10);
    if (!Number.isInteger(s) || !Number.isInteger(e) || s < 1 || e < s) {
      showToast('请输入有效的集数范围。', 'warning');
      return;
    }
    state.selected.clear();
    for (const ep of state.catalog.episodes) {
      if (!ep.isLocked && ep.number >= s && ep.number <= e) state.selected.add(ep.number);
    }
    renderEpisodeGrid();
  });

  $('btnStartDownload').addEventListener('click', () => {
    if (!state.catalog || state.downloading || state.selected.size === 0 || $('btnStartDownload').disabled) return;
    const episodes = [...state.selected].sort((a, b) => a - b);
    state.downloading = true;
    $('btnStartDownload').disabled = true;
    post('start_batch', {
      episodes,
      browserMode: currentEffectiveMode(),
      exportMp3: $('chkExportMp3').checked,
      concurrency: parseInt($('selectConcurrency').value, 10) || 4,
      videoQuality: $('selectVideoQuality').value || '1080p',
    });
  });

  $('btnPauseResume').addEventListener('click', () => {
    if (!state.downloading) return;
    post(state.paused ? 'resume_batch' : 'pause_batch');
  });

  $('btnStopDownload').addEventListener('click', () => {
    if (!state.downloading) return;
    post('stop_batch');
  });

  $('btnRetryFailed').addEventListener('click', () => {
    if (!state.catalog || state.downloading || state.failed.size === 0) return;
    state.selected = new Set(state.failed.keys());
    state.filter = 'all';
    document.querySelectorAll('#filterTabs .f-tab').forEach(b => b.classList.toggle('is-active', b.dataset.filter === 'all'));
    renderEpisodeGrid();
    $('btnStartDownload').click();
  });

  $('btnToggleBrowser').addEventListener('click', () => {
    post('toggle_browser_pane', { expanded: !state.settings.browserPaneExpanded });
  });

  $('btnToggleLog').addEventListener('click', () => {
    const body = $('logDrawerBody');
    body.hidden = !body.hidden;
  });

  // Settings Modal
  $('btnOpenSettings').addEventListener('click', () => {
    $('selectFolderNaming').value = state.settings.folderNaming || 'title_id';
    $('selectFileNaming').value = state.settings.fileNaming || 'zh_pad3';
    $('inputProxyUrl').value = state.settings.proxyUrl || '';
    $('chkRestoreNodeOnExit').checked = state.settings.restoreNodeOnExit !== false;
    $('settingsModal').hidden = false;
  });
  const closeSettings = () => { $('settingsModal').hidden = true; };
  $('btnCloseSettings').addEventListener('click', closeSettings);
  $('btnCancelSettings').addEventListener('click', closeSettings);

  $('btnSaveSettings').addEventListener('click', () => {
    state.settings.preferredUsNode = $('selectPreferredUsNode').value || '';
    state.settings.restoreNodeOnExit = $('chkRestoreNodeOnExit').checked;
    post('save_settings', {
      ...state.settings,
      browserMode: currentEffectiveMode(),
      exportMp3: $('chkExportMp3').checked,
      concurrency: parseInt($('selectConcurrency').value, 10) || 4,
      folderNaming: $('selectFolderNaming').value,
      fileNaming: $('selectFileNaming').value,
      proxyUrl: $('inputProxyUrl').value.trim(),
      preferredUsNode: state.settings.preferredUsNode,
      restoreNodeOnExit: state.settings.restoreNodeOnExit,
    });
    closeSettings();
  });

  $('btnGoTikTokLogin').addEventListener('click', () => {
    closeSettings();
    post('browser_nav', { action: 'login' });
  });
  $('btnClearCookies').addEventListener('click', () => {
    post('browser_nav', { action: 'clear_cookies' });
  });

  // Proxy & Node Toolbox Modal Listeners
  const openProxyToolbox = () => {
    closeSettings();
    post('get_proxy_toolbox');
    $('proxyToolboxModal').hidden = false;
  };
  const closeProxyToolbox = () => { $('proxyToolboxModal').hidden = true; };

  $('btnOpenProxyToolbox').addEventListener('click', openProxyToolbox);
  $('btnSettingsOpenToolbox').addEventListener('click', openProxyToolbox);
  $('btnPreflightToolbox').addEventListener('click', openProxyToolbox);
  $('btnCloseToolbox').addEventListener('click', closeProxyToolbox);
  $('btnFinishToolbox').addEventListener('click', closeProxyToolbox);

  $('btnPreflightLogin').addEventListener('click', () => {
    post('browser_nav', { action: 'login', platform: 'tiktok' });
  });
  const openActivePlatformBrowser = () => {
    const eff = effectiveUiPlatform();
    post('browser_nav', { action: 'home', platform: eff !== 'auto' ? eff : 'douyin' });
  };
  $('btnPreflightOpenBrowser').addEventListener('click', openActivePlatformBrowser);
  $('btnOpenDomesticBrowser').addEventListener('click', openActivePlatformBrowser);
  $('btnPreflightGrab').addEventListener('click', () => post('grab_browser_video'));
  $('btnGrabBrowserVideo').addEventListener('click', () => post('grab_browser_video'));

  $('btnPasteNodeInput').addEventListener('click', () => {
    state.proxyToolbox.pasteTargetToolbox = true;
    post('paste_clipboard');
  });

  $('btnPickYamlFile').addEventListener('click', () => {
    post('pick_node_file');
  });

  $('btnStartBuiltInNodes').addEventListener('click', () => {
    const val = $('inputBuiltInNodes').value.trim();
    if (!val) {
      showToast('请先粘贴机场订阅链接、vless/vmess/trojan/ss/hy2 节点链接或选择本地 YAML 文件。', 'warning');
      $('inputBuiltInNodes').focus();
      return;
    }
    post('start_builtin_nodes', { input: val });
  });

  $('btnStopBuiltInNodes').addEventListener('click', () => {
    post('stop_builtin_nodes');
  });

  $('proxyClientsGrid').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-act]');
    if (!btn) return;
    const cid = btn.dataset.cid;
    const act = btn.dataset.act;
    if (act === 'install') {
      post('install_or_launch_client', { clientId: cid });
    } else if (act === 'push') {
      post('push_node_to_client', { clientId: cid, input: $('inputBuiltInNodes').value.trim() });
    }
  });

  $('dramaCoverImg').addEventListener('error', () => {
    $('dramaCoverImg').hidden = true;
    $('posterFallback').hidden = false;
  });

  // ================= Host IPC Receiver =================
  if (window.chrome && window.chrome.webview) {
    window.chrome.webview.addEventListener('message', (event) => {
      const msg = typeof event.data === 'string' ? JSON.parse(event.data) : event.data;
      if (!msg || !msg.type) return;

      switch (msg.type) {
        case 'init_state': {
          if (msg.version) $('verPill').textContent = 'v' + msg.version;
          state.loggedInEmbedded = !!msg.loggedIn;
          if (msg.settings) applySettingsToUI(msg.settings);
          if (msg.proxyToolbox) renderProxyToolboxUI(msg.proxyToolbox);
          if (msg.platformDecision) {
            applyPlatformDecisionToUI(msg.platformDecision);
          } else {
            $('usRegionText').textContent = '🌐 请先选择下载类型';
          }
          $('ffmpegBadge').textContent = msg.ffmpegReady ? '✓ FFmpeg 无损引擎' : '⚠ 缺少 FFmpeg';
          addLog('就绪 · 请在首页选择需要下载的剧集/视频平台，系统将自动匹配国内外网络通道并提示登录状态。');
          break;
        }

        case 'platform_decision_checking': {
          const pill = $('usRegionPill');
          pill.classList.remove('is-blocked');
          pill.classList.add('is-checking');
          $('usRegionText').textContent = '⏳ 正在匹配网络通道…';
          $('preflightBanner').hidden = false;
          $('pfNetBadge').textContent = '⏳ 正在检测网络';
          $('pfNetDetail').textContent = msg.message || '正在为您自动切换并检测网络通道…';
          $('pfLoginDetail').textContent = '正在检查账号登录要求…';
          break;
        }

        case 'platform_decision_state': {
          applyPlatformDecisionToUI(msg);
          addLog(`${msg.networkHeadline || ''} · ${msg.loginBadge || ''}：${msg.networkDetail || ''}`, msg.networkReady ? 'ok' : 'err');
          break;
        }

        case 'sync_link_input': {
          if (typeof msg.link === 'string') {
            $('inputLink').value = msg.link;
          }
          if (msg.platform) {
            state.activePlatformTab = msg.platform;
            state.detectedPlatform = msg.platform;
            syncPlatformExperienceUI();
          }
          $('homePortalModal').hidden = true;
          break;
        }

        case 'proxy_toolbox_state': {
          renderProxyToolboxUI(msg);
          break;
        }

        case 'node_file_picked': {
          if (msg.content) {
            $('inputBuiltInNodes').value = msg.content;
            showToast(`已载入配置文件：${msg.fileName}，点击「一键导入并锁定美区节点」即可生效！`, 'success');
          }
          break;
        }

        case 'builtin_nodes_busy': {
          $('btnStartBuiltInNodes').disabled = !!msg.busy;
          $('btnStartBuiltInNodes').textContent = msg.busy ? '⏳ 正在连通并测速美区…' : '🚀 一键导入并锁定美区节点';
          const fb = $('builtInFeedbackText');
          if (msg.message) fb.textContent = msg.message;
          fb.classList.toggle('is-ok', !msg.busy && msg.ok === true);
          fb.classList.toggle('is-err', !msg.busy && msg.ok === false);
          break;
        }

        case 'proxy_client_progress': {
          if (msg.done) {
            state.proxyToolbox.clientBusyMap.delete(msg.clientId);
          } else if (msg.message) {
            state.proxyToolbox.clientBusyMap.set(msg.clientId, msg.message);
          }
          renderProxyToolboxUI(null);
          break;
        }

        case 'us_region_checking': {
          const pill = $('usRegionPill');
          pill.classList.remove('is-blocked');
          pill.classList.add('is-checking');
          $('usRegionText').textContent = msg.message || '🇺🇸 正在锁定美区节点…';
          break;
        }

        case 'us_region_state': {
          applyUsRegionToUI(msg);
          if (msg.isUs) {
            addLog(`🇺🇸 美区节点已锁定：${msg.summaryLabel} (出口 IP: ${msg.exitIp || '-'})`, 'ok');
          } else if (msg.errorMessage) {
            addLog(`⛔ 非美区拦截：${msg.errorMessage}`, 'err');
          }
          break;
        }

        case 'clipboard_text': {
          if (state.proxyToolbox.pasteTargetToolbox) {
            state.proxyToolbox.pasteTargetToolbox = false;
            if (msg.text) {
              $('inputBuiltInNodes').value = msg.text.trim();
              showToast('已粘贴节点或订阅内容。', 'success');
            } else {
              showToast('剪贴板为空。', 'warning');
            }
            break;
          }
          if (msg.text) {
            $('inputLink').value = msg.text.trim();
            const det = detectPlatformFromText($('inputLink').value);
            state.detectedPlatform = det !== 'auto' ? det : state.activePlatformTab;
            syncPlatformExperienceUI();
            if (det !== 'auto') {
              post('select_platform', { platform: det });
            }
          } else {
            showToast('剪贴板为空。', 'warning');
          }
          break;
        }

        case 'login_state': {
          state.loggedInEmbedded = !!msg.loggedIn;
          syncModeTabsUI(currentEffectiveMode());
          break;
        }

        case 'browser_pane_state': {
          updateBrowserPaneUI(!!msg.expanded);
          break;
        }

        case 'folder_updated': {
          state.settings.downloadRoot = msg.downloadRoot;
          $('folderDisplay').textContent = msg.dramaFolder || msg.downloadRoot;
          $('folderDisplay').title = msg.dramaFolder || msg.downloadRoot;
          if (Array.isArray(msg.downloadedEpisodes)) {
            state.saved = new Set(msg.downloadedEpisodes);
            renderEpisodeGrid();
          }
          break;
        }

        case 'settings_saved': {
          if (msg.settings) applySettingsToUI(msg.settings);
          if (msg.dramaFolder) {
            $('folderDisplay').textContent = msg.dramaFolder;
            $('folderDisplay').title = msg.dramaFolder;
          }
          if (Array.isArray(msg.downloadedEpisodes)) {
            state.saved = new Set(msg.downloadedEpisodes);
            renderEpisodeGrid();
          }
          if (msg.proxyChanged) {
            showToast('代理与偏好设置已保存生效。', 'success');
          }
          break;
        }

        case 'catalog_loading': {
          $('btnReadCatalog').disabled = true;
          if (msg.platform) {
            state.detectedPlatform = msg.platform;
            syncPlatformExperienceUI();
          }
          $('progressSubStage').textContent = msg.message || '正在解析视频目录…';
          addLog(msg.message || '正在读取视频与分集信息（免登录高速接口）…');
          break;
        }

        case 'catalog_error': {
          $('btnReadCatalog').disabled = false;
          $('progressSubStage').textContent = msg.error || '解析失败';
          addLog('解析失败：' + (msg.error || ''), 'err');
          showToast(msg.error || '解析剧集失败', 'error');
          break;
        }

        case 'catalog_loaded': {
          $('btnReadCatalog').disabled = false;
          state.catalog = msg;
          if (msg.platform) {
            state.detectedPlatform = msg.platform;
            syncPlatformExperienceUI();
          }
          state.saved = new Set(msg.downloadedEpisodes || []);
          state.savedMeta.clear();
          state.failed.clear();
          state.activeStages.clear();

          state.selected.clear();
          if (Array.isArray(msg.defaultSelectedEpisodes) && msg.defaultSelectedEpisodes.length > 0) {
            for (const epNum of msg.defaultSelectedEpisodes) {
              const epObj = msg.episodes.find(x => x.number === epNum);
              if (!state.saved.has(epNum) && (!epObj || !epObj.isLocked)) state.selected.add(epNum);
            }
          } else {
            for (const ep of msg.episodes) {
              if (!ep.isLocked && ep.number >= (msg.startEpisode || 1) && !state.saved.has(ep.number)) {
                state.selected.add(ep.number);
              }
            }
          }
          if (state.selected.size === 0) {
            if (Array.isArray(msg.defaultSelectedEpisodes) && msg.defaultSelectedEpisodes.length > 0) {
              for (const epNum of msg.defaultSelectedEpisodes) state.selected.add(epNum);
            } else {
              for (const ep of msg.episodes) {
                if (!ep.isLocked) state.selected.add(ep.number);
              }
            }
          }

          $('dramaTitle').textContent = msg.title;
          $('dramaAuthorText').textContent = msg.platformBadge
            || (msg.author ? (msg.authorNickname ? `${msg.authorNickname} · ${msg.author}` : msg.author) : '多平台视频');
          $('dramaIdChip').textContent = msg.authorNickname
            ? `${msg.authorNickname} · ID: ${msg.dramaId}`
            : `ID: ${msg.dramaId}`;
          $('dramaDesc').textContent = msg.description || `共 ${msg.totalEpisodes} 个视频，支持免登录极速无损合成。`;

          if (msg.coverUrl) {
            $('dramaCoverImg').src = msg.coverUrl;
            $('dramaCoverImg').hidden = false;
            $('posterFallback').hidden = true;
          } else {
            $('dramaCoverImg').hidden = true;
            $('posterFallback').hidden = false;
          }

          $('inputRangeStart').max = String(msg.totalEpisodes);
          $('inputRangeEnd').max = String(msg.totalEpisodes);
          $('inputRangeStart').value = String(msg.startEpisode || 1);
          $('inputRangeEnd').value = String(msg.totalEpisodes);

          if (msg.dramaFolder) {
            $('folderDisplay').textContent = msg.dramaFolder;
            $('folderDisplay').title = msg.dramaFolder;
          }

          $('progressMetrics').textContent = `${state.saved.size} / ${msg.episodes.length}`;
          $('progressSubStage').textContent = `已就绪：共 ${msg.episodes.length} 集（本地已有 ${state.saved.size} 集），点击下方按钮极速下载`;

          renderEpisodeGrid();
          addLog(`✓ 解析成功：《${msg.title}》共 ${msg.episodes.length} 集`, 'ok');
          break;
        }

        case 'bridge_ready': {
          state.bridgeUrl = msg.url || '';
          $('btnCopyBridgeUrl').hidden = !state.bridgeUrl;
          addLog('已唤醒浏览器直下通道：' + state.bridgeUrl);
          break;
        }

        case 'batch_started': {
          state.downloading = true;
          state.paused = false;
          state.batchEpisodes = new Set(Array.isArray(msg.episodes) ? msg.episodes : []);
          state.batchTotal = msg.total || state.batchEpisodes.size || 0;
          state.batchDone = 0;
          state.batchMaxPct = 1.5;
          state.failed.clear();
          state.activeStages.clear();
          setSpeedDisplay(0);
          const curQ = $('selectVideoQuality').value || '1080p';
          $('paramRes').textContent = qualityLabelMap[curQ] || '1080P (1920×1080)';
          $('paramTrack').textContent = '初始化管道…';
          $('paramBytes').textContent = '0 MB / 计算中';
          $('paramEta').textContent = '计算中…';
          const platTagMap = {
            douyin: '🇨🇳 国内抖音无水印直连下载中',
            xiaohongshu: '🇨🇳 国内小红书无水印直连下载中',
            bilibili: '🇨🇳 B站国内直连高清下载中',
            hongguo: '🇨🇳 红果短剧国内直连下载中',
            youtube: '🌐 YouTube 海外节点高清下载中',
            tiktok: '🇺🇸 TikTok 美区专线并发下载中',
          };
          const platTag = platTagMap[msg.platform] || '🇺🇸 美区专线并发下载中';
          $('progressHeadline').textContent = `${platTag} (${msg.concurrency || 1} 通道)`;
          $('progressMetrics').textContent = `0 / ${state.batchTotal}`;
          $('progressFill').style.width = '1.5%';
          $('progressSubStage').textContent = '正在调度高速音画下载与无损合并管道…';
          renderEpisodeGrid();
          addLog(`🚀 启动下载任务：共 ${state.batchTotal} 项 · 目标规格 ${$('paramRes').textContent} (${platTag})`);
          break;
        }

        case 'episode_retrying': {
          const epNum = msg.episode;
          state.failed.delete(epNum);
          state.activeStages.set(epNum, { label: msg.stage || '自愈重取…', pct: 12 });
          updateSingleTileLive(epNum);
          addLog(`↻ EP ${String(epNum).padStart(3, '0')} 启动第 ${msg.pass || 2} 轮自动刷新重取…`);
          break;
        }

        case 'batch_pause_state': {
          state.paused = !!msg.paused;
          $('progressHeadline').textContent = state.paused ? '⏸ 已暂停任务' : '并发极速下载中';
          updateMetricsAndCounters();
          addLog(state.paused ? '已暂停下载队列。' : '已恢复下载队列。');
          break;
        }

        case 'episode_progress': {
          const epNum = msg.episode;
          const prevInfo = state.activeStages.get(epNum);
          let pct = prevInfo ? prevInfo.pct : 4;
          let label = msg.stage || '处理中';

          if (typeof msg.globalSpeed === 'number' && msg.globalSpeed >= 0) {
            setSpeedDisplay(msg.globalSpeed);
          } else if (typeof msg.speed === 'number' && msg.speed > 0) {
            setSpeedDisplay(msg.speed);
          }

          if (typeof msg.pct === 'number' && msg.pct > 0) {
            pct = Math.max(pct, Math.min(99, msg.pct));
          } else if (typeof msg.bytes === 'number' && msg.bytes > 0 && typeof msg.total === 'number' && msg.total > 0) {
            pct = Math.max(pct, Math.min(96, (msg.bytes / msg.total) * 100));
          }

          if (msg.resolutionLabel) {
            $('paramRes').textContent = msg.resolutionLabel;
          }
          if (msg.trackLabel) {
            $('paramTrack').textContent = msg.trackLabel;
          } else if (msg.stage) {
            $('paramTrack').textContent = msg.stage;
          }

          if (typeof msg.bytes === 'number' && msg.bytes > 0) {
            if (typeof msg.total === 'number' && msg.total > 0) {
              const byteStr = `${formatBytes(msg.bytes)} / ${formatBytes(msg.total)}`;
              $('paramBytes').textContent = byteStr;
              label = `${msg.trackLabel || '下载中'} ${Math.round(pct)}%`;
              $('progressSubStage').textContent = `EP ${String(epNum).padStart(3, '0')} · ${byteStr} (${pct.toFixed(1)}%)`;
            } else {
              $('paramBytes').textContent = `${formatBytes(msg.bytes)} / 传输中`;
              label = `${formatBytes(msg.bytes)} (${Math.round(pct)}%)`;
              $('progressSubStage').textContent = `EP ${String(epNum).padStart(3, '0')} · 已接收 ${formatBytes(msg.bytes)}`;
            }
          } else {
            $('progressSubStage').textContent = `EP ${String(epNum).padStart(3, '0')} · ${label}`;
          }

          if (msg.eta) {
            $('paramEta').textContent = msg.eta;
          } else if (typeof msg.bytes === 'number' && typeof msg.total === 'number' && msg.total > msg.bytes && msg.speed > 20480) {
            const remSec = Math.ceil((msg.total - msg.bytes) / msg.speed);
            $('paramEta').textContent = formatDuration(remSec);
          }

          state.activeStages.set(epNum, { label, pct });
          updateSingleTileLive(epNum);

          // Sum active progress across ALL concurrent episodes & clamp monotonically so master bar NEVER jumps backward!
          let activeFractionSum = 0;
          state.activeStages.forEach(v => {
            activeFractionSum += Math.max(0, Math.min(0.98, (v.pct || 0) / 100));
          });
          const computedOverall = state.batchTotal > 0
            ? Math.min(99.4, ((state.batchDone + activeFractionSum) / state.batchTotal) * 100)
            : 0;
          state.batchMaxPct = Math.max(state.batchMaxPct || 0, computedOverall);
          $('progressFill').style.width = state.batchMaxPct.toFixed(1) + '%';
          $('cntActive').textContent = String(state.activeStages.size);
          break;
        }

        case 'episode_saved': {
          state.activeStages.delete(msg.episode);
          state.saved.add(msg.episode);
          state.savedMeta.set(msg.episode, {
            resolution: msg.resolution || '',
            videoCodec: msg.videoCodec || '',
            sizeBytes: msg.sizeBytes || 0,
          });
          state.failed.delete(msg.episode);
          state.selected.delete(msg.episode);
          state.batchDone = state.batchEpisodes.size > 0
            ? [...state.batchEpisodes].filter(ep => state.saved.has(ep) || state.failed.has(ep)).length
            : (state.batchDone + 1);
          if (typeof msg.globalSpeed === 'number') setSpeedDisplay(msg.globalSpeed);

          if (msg.resolution) $('paramRes').textContent = msg.resolution + (msg.videoCodec ? ` (${msg.videoCodec})` : '');
          $('paramTrack').textContent = '✓ 音画校验通过';
          if (msg.sizeBytes) $('paramBytes').textContent = `${formatBytes(msg.sizeBytes)} / 已落盘`;
          if (state.batchDone >= state.batchTotal) $('paramEta').textContent = '00:00';

          $('progressMetrics').textContent = `${state.batchDone} / ${state.batchTotal}`;
          const donePct = state.batchTotal > 0 ? Math.min(100, (state.batchDone / state.batchTotal) * 100) : 100;
          state.batchMaxPct = Math.max(state.batchMaxPct || 0, donePct);
          $('progressFill').style.width = state.batchMaxPct.toFixed(1) + '%';

          renderEpisodeGrid();
          const resInfo = msg.resolution ? ` [${msg.resolution}${msg.videoCodec ? ' ' + msg.videoCodec : ''}]` : '';
          addLog(`✓ EP ${String(msg.episode).padStart(3, '0')} 已完成：${msg.fileName}${resInfo} (${formatBytes(msg.sizeBytes)})`, 'ok');
          break;
        }

        case 'episode_error': {
          state.activeStages.delete(msg.episode);
          state.failed.set(msg.episode, msg.error || '下载失败');
          state.batchDone = state.batchEpisodes.size > 0
            ? [...state.batchEpisodes].filter(ep => state.saved.has(ep) || state.failed.has(ep)).length
            : state.batchDone;
          $('progressMetrics').textContent = `${state.batchDone} / ${state.batchTotal}`;
          renderEpisodeGrid();
          addLog(`✕ EP ${String(msg.episode).padStart(3, '0')} 未完成：${msg.error}`, 'err');
          break;
        }

        case 'batch_finished': {
          state.downloading = false;
          state.paused = false;
          state.activeStages.clear();
          state.bridgeUrl = '';
          $('btnCopyBridgeUrl').hidden = true;
          setSpeedDisplay(0);

          if (Array.isArray(msg.downloadedEpisodes)) {
            state.saved = new Set(msg.downloadedEpisodes);
          }

          if (msg.cancelled) {
            $('progressHeadline').textContent = `任务已停止（已存 ${msg.savedCount} 集）`;
            $('progressSubStage').textContent = '剩余未下载集数仍保持勾选，可随时点击继续下载';
            addLog(`任务已手动停止：成功 ${msg.savedCount} 集。`);
          } else if (msg.failedCount === 0) {
            $('progressHeadline').textContent = `🎉 全部下载完成 (${msg.savedCount} 集)`;
            $('progressFill').style.width = '100%';
            $('progressSubStage').textContent = '全部视频已通过音画无损校验，双击任意集卡片可直接播放';
            showToast(`🎉 全部 ${msg.savedCount} 集极速下载完成！`, 'success');
            addLog(`🎉 批次全部完成：成功保存 ${msg.savedCount} 集！`, 'ok');
          } else {
            $('progressHeadline').textContent = `完成 ${msg.savedCount} 集 · ${msg.failedCount} 集待重试`;
            $('progressSubStage').textContent = '点击下方黄色「↻ 重试」按钮可一键补齐失败集';
            showToast(`已完成 ${msg.savedCount} 集，${msg.failedCount} 集可点击一键重试。`, 'warning');
          }

          renderEpisodeGrid();
          break;
        }

        case 'toast': {
          showToast(msg.message || '', msg.kind || 'info');
          break;
        }
      }
    });
  }

  post('ui_ready');
})();
