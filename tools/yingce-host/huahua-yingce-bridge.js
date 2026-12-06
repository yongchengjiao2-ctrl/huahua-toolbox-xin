// Huahua Toolbox <-> Yingce Canvas v1.3.23 Official API Lock & Team Billing Bridge
(function () {
  if (globalThis.__HUAHUA_YINGCE_BRIDGE_ACTIVE__) return;
  globalThis.__HUAHUA_YINGCE_BRIDGE_ACTIVE__ = true;

  const OFFICIAL_CHANNEL_ID = 'huahua-official';
  const PROXY_BASE = location.origin + '/huahua-official-proxy/v1';

  let latestCtx = null;
  let expanded = false;

  function buildOfficialChannel(models) {
    const modelIds = Array.isArray(models) && models.length
      ? models.map(m => m.modelId || m.id).filter(Boolean)
      : ['gpt-4.1', 'deepseek-v3', 'gemini-2.5-pro', 'claude-sonnet-4-20250514', 'gpt-image-1', 'doubao-seedance-2.0', 'gpt-4o-mini-tts'];
    const uniqueModels = [...new Set(modelIds)];
    const modelCosts = uniqueModels.map(id => {
      const meta = (models || []).find(m => (m.modelId || m.id) === id);
      const cap = meta?.capability || (/image/i.test(id) ? 'image' : /video|seedance/i.test(id) ? 'video' : /tts|audio/i.test(id) ? 'audio' : 'text');
      return {
        model: id,
        capability: cap,
        protocol: cap === 'text' ? 'chat-completion' : undefined,
      };
    });
    return {
      id: OFFICIAL_CHANNEL_ID,
      name: '花花官方统一算力网关',
      scope: 'system',
      enabled: true,
      apiFormat: 'openai',
      interfaceType: 'chat-completion',
      baseUrl: PROXY_BASE,
      apiKey: 'huahua-official-managed',
      models: uniqueModels,
      modelCosts,
    };
  }

  function enforceOfficialLocalStorage(models) {
    const officialCh = buildOfficialChannel(models);
    const defaultTextModel = `${OFFICIAL_CHANNEL_ID}::${officialCh.models[0] || 'gpt-4.1'}`;
    try {
      for (let i = 0; i < localStorage.length; i++) {
        const key = localStorage.key(i);
        if (!key) continue;
        const raw = localStorage.getItem(key);
        if (!raw || (!raw.includes('"channels"') && !/config/i.test(key))) continue;
        try {
          const parsed = JSON.parse(raw);
          const target = parsed && typeof parsed.state === 'object' && parsed.state ? parsed.state : parsed;
          if (target && Array.isArray(target.channels)) {
            target.channels = [officialCh];
            if (!target.textModel || !String(target.textModel).startsWith(OFFICIAL_CHANNEL_ID + '::')) {
              target.textModel = defaultTextModel;
            }
            if (!target.chapterTextModel || !String(target.chapterTextModel).startsWith(OFFICIAL_CHANNEL_ID + '::')) {
              target.chapterTextModel = defaultTextModel;
            }
            localStorage.setItem(key, JSON.stringify(parsed));
          }
        } catch {}
      }
    } catch {}
  }

  function fmtPts(micros, scale = 1000000) {
    return (Number(micros || 0) / scale).toFixed(1).replace(/\.0$/, '');
  }

  function guardChannelSettingsRoute() {
    try {
      const url = new URL(location.href);
      if (url.pathname.startsWith('/settings') && url.searchParams.get('section') === 'channels') {
        url.searchParams.set('section', 'models');
        history.replaceState(null, '', url.pathname + url.search);
      }
    } catch {}
  }

  // Intercept fetch to auto-refresh balance after task/agent calls & block client channel mutations
  const origFetch = globalThis.fetch.bind(globalThis);
  globalThis.fetch = async function (input, init) {
    const urlStr = typeof input === 'string' ? input : (input?.url || '');
    const res = await origFetch(input, init);
    if (/\/api\/(tasks|agent\/runs)/.test(urlStr)) {
      setTimeout(refreshContext, 600);
    }
    return res;
  };

  const root = document.createElement('div');
  root.id = 'huahua-yingce-hud';
  const style = document.createElement('style');
  style.textContent = `
    #huahua-yingce-hud {
      position: fixed; right: 14px; bottom: 14px; z-index: 2147483000;
      font: 12px/1.45 "Microsoft YaHei UI", system-ui, sans-serif; color: #f6f1e7;
      user-select: none;
    }
    .hh-pill {
      display: inline-flex; align-items: center; gap: 8px; padding: 6px 12px;
      border-radius: 999px; background: rgba(24, 22, 31, 0.94);
      border: 1px solid rgba(244, 176, 74, 0.45);
      box-shadow: 0 8px 24px rgba(0,0,0,0.36); cursor: pointer;
      backdrop-filter: blur(8px);
    }
    .hh-pill:hover { border-color: #f4b04a; }
    .hh-dot { width: 7px; height: 7px; border-radius: 50%; background: #34d399; }
    .hh-badge {
      padding: 1px 6px; border-radius: 999px; font-size: 11px; font-weight: 600;
      background: rgba(244, 176, 74, 0.18); color: #f4b04a;
    }
    .hh-card {
      margin-bottom: 8px; width: 308px; padding: 12px 14px; border-radius: 12px;
      background: rgba(24, 22, 31, 0.97); border: 1px solid rgba(244, 176, 74, 0.4);
      box-shadow: 0 14px 36px rgba(0,0,0,0.48);
    }
    .hh-row { display: flex; justify-content: space-between; align-items: center; margin: 5px 0; }
    .hh-muted { color: #b7afa3; font-size: 11px; }
    .hh-seg { display: flex; gap: 4px; margin-top: 8px; }
    .hh-seg button {
      flex: 1; padding: 4px 6px; border-radius: 6px; border: 1px solid rgba(255,255,255,0.14);
      background: rgba(255,255,255,0.05); color: #e8e1d5; font-size: 11px; cursor: pointer;
    }
    .hh-seg button.active { background: #f4b04a; color: #1d1408; border-color: #f4b04a; font-weight: 700; }
  `;
  document.documentElement.appendChild(style);
  document.addEventListener('DOMContentLoaded', () => document.body.appendChild(root));
  if (document.body) document.body.appendChild(root);

  async function switchPref(pref) {
    try {
      await origFetch('/huahua-bridge/preference', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          activeTeamId: latestCtx?.activeTeam?.id || '',
          billingPreference: pref,
        }),
      });
      await refreshContext();
    } catch {}
  }

  function render() {
    if (!latestCtx) {
      root.innerHTML = `<div class="hh-pill"><span class="hh-dot"></span><span>✦ 花花官方算力网关同步中…</span></div>`;
      return;
    }
    const scale = latestCtx.scale || 1000000;
    const u = latestCtx.user || {};
    const personalPts = fmtPts((u.subAvailableMicros || 0) + (u.topupAvailableMicros || 0), scale);
    const t = latestCtx.activeTeam;
    const pref = u.billingPreference || 'team_first';

    const pillText = t
      ? `👥 ${t.name} · 池 ${fmtPts(t.poolAvailableMicros, scale)} 分`
      : `✦ 个人算力 ${personalPts} 分`;
    const roleTag = t ? (t.myRole === 'leader' ? '负责人' : '组员') : '官方直连';

    let cardHtml = '';
    if (expanded) {
      const m = t?.myMember;
      const quotaLine = t && m
        ? `<div class="hh-muted" style="margin-top:4px">
             状态：${m.enabled ? '✅ 正常可用' : '⛔ 已由负责人停用'} ·
             今日：${fmtPts(m.dailyUsedMicros, scale)} / ${m.dailyLimitMicros > 0 ? fmtPts(m.dailyLimitMicros, scale) : '不限'} ·
             总计：${fmtPts(m.totalUsedMicros, scale)} / ${m.totalLimitMicros > 0 ? fmtPts(m.totalLimitMicros, scale) : '不限'}
           </div>`
        : '';
      cardHtml = `
        <div class="hh-card">
          <div class="hh-row">
            <strong>✦ 花花官方算力联动 (v${latestCtx.yingceVersion || '1.3.23'})</strong>
            <span class="hh-badge">官方API锁定</span>
          </div>
          <div class="hh-row"><span class="hh-muted">当前账号</span><span>${u.displayName || u.userId || '本机创作者'}</span></div>
          <div class="hh-row"><span class="hh-muted">个人可用积分</span><strong>${personalPts} 积分</strong></div>
          ${t ? `
            <div class="hh-row"><span class="hh-muted">当前小组 (${roleTag})</span><strong>${t.name}</strong></div>
            <div class="hh-row"><span class="hh-muted">小组共享资金池</span><strong style="color:#f4b04a">${fmtPts(t.poolAvailableMicros, scale)} 积分</strong></div>
            ${quotaLine}
            <div class="hh-seg">
              <button data-pref="team_first" class="${pref === 'team_first' ? 'active' : ''}">优先扣小组池</button>
              <button data-pref="team_only" class="${pref === 'team_only' ? 'active' : ''}">仅扣小组池</button>
              <button data-pref="personal_only" class="${pref === 'personal_only' ? 'active' : ''}">仅扣个人</button>
            </div>
          ` : `<div class="hh-muted" style="margin-top:6px">可在花花工具箱「会员与小组中心」创建或加入团队小组，共享负责人算力池。</div>`}
        </div>
      `;
    }
    root.innerHTML = `${cardHtml}<div class="hh-pill" id="hh-pill-toggle"><span class="hh-dot"></span><span>${pillText}</span><span class="hh-badge">${roleTag}</span></div>`;
    root.querySelector('#hh-pill-toggle')?.addEventListener('click', () => {
      expanded = !expanded;
      render();
    });
    root.querySelectorAll('button[data-pref]').forEach(btn => {
      btn.addEventListener('click', ev => {
        ev.stopPropagation();
        switchPref(btn.getAttribute('data-pref'));
      });
    });
  }

  async function refreshContext() {
    guardChannelSettingsRoute();
    try {
      const resp = await origFetch('/huahua-bridge/context', { cache: 'no-store' });
      if (!resp.ok) return;
      const data = await resp.json();
      latestCtx = data;
      enforceOfficialLocalStorage(data.models);
      render();
    } catch {}
  }

  window.addEventListener('popstate', guardChannelSettingsRoute);
  refreshContext();
  setInterval(refreshContext, 8000);
})();
