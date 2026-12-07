// Huahua Toolbox <-> Yingce Canvas v1.3.23 Official API Lock, Team Billing & Live Asset/Voice Hub Bridge
(function () {
  if (globalThis.__HUAHUA_YINGCE_BRIDGE_ACTIVE__) return;
  globalThis.__HUAHUA_YINGCE_BRIDGE_ACTIVE__ = true;

  const OFFICIAL_CHANNEL_ID = 'huahua-official';
  const PROXY_BASE = location.origin + '/huahua-official-proxy/v1';

  let latestCtx = null;
  let expanded = false;
  let assetDrawerOpen = false;
  let assetKind = 'image'; // 'image' | 'voice'
  let assetScope = 'all';  // 'all' | 'shared' | 'local'
  let assetQuery = '';
  let assetItems = [];
  let assetLoading = false;
  let toastText = '';
  let toastTimer = null;

  function showToast(msg) {
    toastText = String(msg || '');
    if (toastTimer) clearTimeout(toastTimer);
    render();
    toastTimer = setTimeout(() => {
      toastText = '';
      render();
    }, 3200);
  }

  function escHtml(s) {
    return String(s || '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function toBridgeMediaUrl(raw) {
    const s = String(raw || '');
    if (s.startsWith('/api/v1/assets/media/')) {
      return '/huahua-bridge/assets/media/' + s.slice('/api/v1/assets/media/'.length);
    }
    return s;
  }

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
      user-select: none; display: flex; flex-direction: column; align-items: flex-end; gap: 8px;
    }
    .hh-pills { display: flex; align-items: center; gap: 8px; }
    .hh-pill {
      display: inline-flex; align-items: center; gap: 7px; padding: 6px 12px;
      border-radius: 999px; background: rgba(24, 22, 31, 0.94);
      border: 1px solid rgba(244, 176, 74, 0.45);
      box-shadow: 0 8px 24px rgba(0,0,0,0.36); cursor: pointer;
      backdrop-filter: blur(8px); color: #f6f1e7;
    }
    .hh-pill:hover { border-color: #f4b04a; }
    .hh-pill-asset { border-color: rgba(96, 165, 250, 0.55); }
    .hh-pill-asset:hover { border-color: #60a5fa; }
    .hh-dot { width: 7px; height: 7px; border-radius: 50%; background: #34d399; }
    .hh-badge {
      padding: 1px 6px; border-radius: 999px; font-size: 11px; font-weight: 600;
      background: rgba(244, 176, 74, 0.18); color: #f4b04a;
    }
    .hh-badge-blue { background: rgba(96, 165, 250, 0.2); color: #93c5fd; }
    .hh-badge-green { background: rgba(52, 211, 153, 0.18); color: #6ee7b7; }
    .hh-card {
      width: 312px; padding: 12px 14px; border-radius: 12px;
      background: rgba(24, 22, 31, 0.97); border: 1px solid rgba(244, 176, 74, 0.4);
      box-shadow: 0 14px 36px rgba(0,0,0,0.48);
    }
    .hh-drawer {
      width: 380px; max-height: 70vh; display: flex; flex-direction: column;
      border-radius: 14px; background: rgba(20, 19, 27, 0.98);
      border: 1px solid rgba(96, 165, 250, 0.42);
      box-shadow: 0 18px 46px rgba(0,0,0,0.58); overflow: hidden;
    }
    .hh-drawer-head {
      padding: 10px 12px; border-bottom: 1px solid rgba(255,255,255,0.09);
      display: flex; flex-direction: column; gap: 8px;
    }
    .hh-drawer-list {
      padding: 10px; overflow-y: auto; display: flex; flex-direction: column; gap: 8px;
      max-height: 46vh;
    }
    .hh-row { display: flex; justify-content: space-between; align-items: center; gap: 6px; margin: 4px 0; }
    .hh-muted { color: #b7afa3; font-size: 11px; }
    .hh-seg { display: flex; gap: 4px; }
    .hh-seg button, .hh-act-btn {
      padding: 4px 8px; border-radius: 6px; border: 1px solid rgba(255,255,255,0.14);
      background: rgba(255,255,255,0.06); color: #e8e1d5; font-size: 11px; cursor: pointer;
    }
    .hh-seg button { flex: 1; }
    .hh-seg button.active { background: #f4b04a; color: #1d1408; border-color: #f4b04a; font-weight: 700; }
    .hh-act-btn:hover { background: rgba(255,255,255,0.14); }
    .hh-act-primary { background: rgba(96,165,250,0.22); border-color: rgba(96,165,250,0.55); color: #bfdbfe; font-weight: 600; }
    .hh-input {
      width: 100%; box-sizing: border-box; padding: 6px 9px; border-radius: 7px;
      border: 1px solid rgba(255,255,255,0.14); background: rgba(255,255,255,0.06);
      color: #f6f1e7; font-size: 12px; outline: none;
    }
    .hh-asset-card {
      padding: 9px; border-radius: 10px; background: rgba(255,255,255,0.04);
      border: 1px solid rgba(255,255,255,0.09); display: flex; flex-direction: column; gap: 6px;
    }
    .hh-thumb {
      width: 100%; height: 112px; object-fit: cover; border-radius: 7px;
      background: rgba(0,0,0,0.35); cursor: grab;
    }
    .hh-toast {
      padding: 6px 12px; border-radius: 8px; background: rgba(16, 185, 129, 0.92);
      color: #06281e; font-weight: 700; font-size: 12px; box-shadow: 0 8px 20px rgba(0,0,0,0.35);
    }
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

  async function loadAssets() {
    assetLoading = true;
    render();
    try {
      const params = new URLSearchParams();
      params.set('kind', assetKind);
      if (assetScope !== 'all') params.set('scope', assetScope);
      if (assetQuery.trim()) params.set('q', assetQuery.trim());
      const resp = await origFetch('/huahua-bridge/assets?' + params.toString(), { cache: 'no-store' });
      if (resp.ok) {
        const data = await resp.json();
        assetItems = Array.isArray(data.items) ? data.items : [];
      }
    } catch {
      assetItems = [];
    } finally {
      assetLoading = false;
      render();
    }
  }

  async function copyImageToClipboard(item) {
    try {
      const url = toBridgeMediaUrl(item.mediaUrl);
      const resp = await origFetch(url);
      if (!resp.ok) throw new Error('拉取原图失败');
      const blob = await resp.blob();
      if (navigator.clipboard && typeof ClipboardItem !== 'undefined') {
        const pngBlob = blob.type === 'image/png' ? blob : await convertBlobToPng(blob);
        await navigator.clipboard.write([new ClipboardItem({ 'image/png': pngBlob })]);
        showToast(`已复制「${item.name}」原图，在画布按 Ctrl+V 即可直接粘贴！`);
        return;
      }
      await navigator.clipboard.writeText(location.origin + url);
      showToast('已复制资产直链到剪贴板');
    } catch (e) {
      await syncAssetToYingce(item);
    }
  }

  function convertBlobToPng(blob) {
    return new Promise((resolve, reject) => {
      const img = new Image();
      const objUrl = URL.createObjectURL(blob);
      img.onload = () => {
        try {
          const c = document.createElement('canvas');
          c.width = img.naturalWidth || 512;
          c.height = img.naturalHeight || 512;
          c.getContext('2d').drawImage(img, 0, 0);
          c.toBlob(b => {
            URL.revokeObjectURL(objUrl);
            if (b) resolve(b);
            else reject(new Error('toBlob failed'));
          }, 'image/png');
        } catch (err) {
          URL.revokeObjectURL(objUrl);
          reject(err);
        }
      };
      img.onerror = err => {
        URL.revokeObjectURL(objUrl);
        reject(err);
      };
      img.src = objUrl;
    });
  }

  async function syncAssetToYingce(item) {
    try {
      const resp = await origFetch('/huahua-bridge/assets/sync-yingce', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ assetId: item.id }),
      });
      const data = await resp.json().catch(() => ({}));
      if (resp.ok && data?.sync?.primaryPath) {
        try { await navigator.clipboard.writeText(data.sync.primaryPath); } catch {}
        showToast(`已同步到影策资产目录并复制路径：${data.sync.primaryPath}`);
      } else {
        showToast(data?.error || '同步影策目录失败');
      }
    } catch {
      showToast('同步影策目录失败');
    }
  }

  async function saveAssetLocal(item) {
    try {
      const resp = await origFetch('/huahua-bridge/assets/save-local', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ assetId: item.id }),
      });
      const data = await resp.json().catch(() => ({}));
      if (resp.ok && data?.saved?.folderPath) {
        showToast(`已留存本地：${data.saved.folderPath}`);
        void loadAssets();
      } else {
        showToast(data?.error || '保存本地失败');
      }
    } catch {
      showToast('保存本地失败');
    }
  }

  function renderAssetDrawer() {
    const listHtml = assetLoading
      ? `<div class="hh-muted" style="padding:18px;text-align:center">正在加载花花资产库…</div>`
      : assetItems.length === 0
        ? `<div class="hh-muted" style="padding:18px;text-align:center">当前筛选下暂无${assetKind === 'image' ? '资产图' : '声音'}，可在花花工具箱「资产与 Skill 库」上传或分享</div>`
        : assetItems.map(item => {
            const mediaSrc = toBridgeMediaUrl(item.mediaUrl);
            const visLabel = item.visibility === 'local' ? '本地私存' : item.visibility === 'team' ? '团队共享' : '公开共享';
            const visCls = item.visibility === 'local' ? 'hh-badge-green' : 'hh-badge-blue';
            const previewHtml = item.kind === 'image'
              ? `<img class="hh-thumb" src="${escHtml(mediaSrc)}" alt="${escHtml(item.name)}" />`
              : `<audio controls preload="metadata" style="width:100%;height:32px" src="${escHtml(mediaSrc)}"></audio>`;
            const metaLine = item.kind === 'image'
              ? `${item.category || '资产图'}${item.width ? ` · ${item.width}×${item.height}` : ''}`
              : `${item.category || '声音'}${item.voiceMeta?.gender ? ` · ${item.voiceMeta.gender}` : ''}${item.durationSec ? ` · ${Number(item.durationSec).toFixed(1)}s` : ''}`;
            return `
              <div class="hh-asset-card" data-aid="${escHtml(item.id)}">
                ${previewHtml}
                <div class="hh-row" style="margin:0">
                  <strong style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1" title="${escHtml(item.name)}">${escHtml(item.name)}</strong>
                  <span class="hh-badge ${visCls}">${visLabel}</span>
                </div>
                <div class="hh-muted">${escHtml(metaLine)}${item.localSaved ? ' · ✅ 已存本地' : ''}</div>
                <div style="display:flex;gap:5px;flex-wrap:wrap">
                  ${item.kind === 'image'
                    ? `<button class="hh-act-btn hh-act-primary" data-act="copy-img" data-id="${escHtml(item.id)}">复制原图 (Ctrl+V入画布)</button>`
                    : `<button class="hh-act-btn hh-act-primary" data-act="sync" data-id="${escHtml(item.id)}">同步入影策目录</button>`}
                  <button class="hh-act-btn" data-act="sync" data-id="${escHtml(item.id)}">同步本地路径</button>
                  <button class="hh-act-btn" data-act="copy-text" data-id="${escHtml(item.id)}">${item.kind === 'image' ? '复制提示词' : '复制参考台词'}</button>
                  <button class="hh-act-btn" data-act="save-local" data-id="${escHtml(item.id)}">${item.localSaved ? '已存本地' : '留存本地'}</button>
                </div>
              </div>
            `;
          }).join('');

    return `
      <div class="hh-drawer">
        <div class="hh-drawer-head">
          <div class="hh-row" style="margin:0">
            <strong>🎨 花花资产图 & 声音库直连</strong>
            <button class="hh-act-btn" id="hh-asset-close">收起</button>
          </div>
          <div class="hh-seg">
            <button data-akind="image" class="${assetKind === 'image' ? 'active' : ''}">🖼 资产图库</button>
            <button data-akind="voice" class="${assetKind === 'voice' ? 'active' : ''}">🎙 声音库</button>
          </div>
          <div class="hh-seg">
            <button data-ascope="all" class="${assetScope === 'all' ? 'active' : ''}">全部</button>
            <button data-ascope="shared" class="${assetScope === 'shared' ? 'active' : ''}">共享库</button>
            <button data-ascope="local" class="${assetScope === 'local' ? 'active' : ''}">本地私存</button>
          </div>
          <input class="hh-input" id="hh-asset-search" placeholder="搜索角色图 / 场景 / 音色 / 标签…" value="${escHtml(assetQuery)}" />
        </div>
        <div class="hh-drawer-list">${listHtml}</div>
      </div>
    `;
  }

  function render() {
    const toastHtml = toastText ? `<div class="hh-toast">${escHtml(toastText)}</div>` : '';
    const drawerHtml = assetDrawerOpen ? renderAssetDrawer() : '';

    if (!latestCtx) {
      root.innerHTML = `
        ${toastHtml}
        ${drawerHtml}
        <div class="hh-pills">
          <div class="hh-pill hh-pill-asset" id="hh-asset-toggle"><span>🎨 资产图 / 声音库</span></div>
          <div class="hh-pill"><span class="hh-dot"></span><span>✦ 花花官方算力网关同步中…</span></div>
        </div>
      `;
      bindEvents();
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
          <div class="hh-row"><span class="hh-muted">当前账号</span><span>${escHtml(u.displayName || u.userId || '本机创作者')}</span></div>
          <div class="hh-row"><span class="hh-muted">个人可用积分</span><strong>${personalPts} 积分</strong></div>
          ${t ? `
            <div class="hh-row"><span class="hh-muted">当前小组 (${roleTag})</span><strong>${escHtml(t.name)}</strong></div>
            <div class="hh-row"><span class="hh-muted">小组共享资金池</span><strong style="color:#f4b04a">${fmtPts(t.poolAvailableMicros, scale)} 积分</strong></div>
            ${quotaLine}
            <div class="hh-seg" style="margin-top:8px">
              <button data-pref="team_first" class="${pref === 'team_first' ? 'active' : ''}">优先扣小组池</button>
              <button data-pref="team_only" class="${pref === 'team_only' ? 'active' : ''}">仅扣小组池</button>
              <button data-pref="personal_only" class="${pref === 'personal_only' ? 'active' : ''}">仅扣个人</button>
            </div>
          ` : `<div class="hh-muted" style="margin-top:6px">可在花花工具箱「会员与小组中心」创建或加入团队小组，共享负责人算力池。</div>`}
        </div>
      `;
    }
    root.innerHTML = `
      ${toastHtml}
      ${drawerHtml}
      ${cardHtml}
      <div class="hh-pills">
        <div class="hh-pill hh-pill-asset" id="hh-asset-toggle">
          <span>🎨 资产图 / 声音库</span>
          <span class="hh-badge hh-badge-blue">${assetDrawerOpen ? '已展开' : '直连'}</span>
        </div>
        <div class="hh-pill" id="hh-pill-toggle">
          <span class="hh-dot"></span><span>${pillText}</span><span class="hh-badge">${roleTag}</span>
        </div>
      </div>
    `;
    bindEvents();
  }

  function bindEvents() {
    root.querySelector('#hh-pill-toggle')?.addEventListener('click', () => {
      expanded = !expanded;
      if (expanded) assetDrawerOpen = false;
      render();
    });
    root.querySelector('#hh-asset-toggle')?.addEventListener('click', () => {
      assetDrawerOpen = !assetDrawerOpen;
      if (assetDrawerOpen) {
        expanded = false;
        void loadAssets();
      } else {
        render();
      }
    });
    root.querySelector('#hh-asset-close')?.addEventListener('click', () => {
      assetDrawerOpen = false;
      render();
    });
    root.querySelectorAll('button[data-pref]').forEach(btn => {
      btn.addEventListener('click', ev => {
        ev.stopPropagation();
        switchPref(btn.getAttribute('data-pref'));
      });
    });
    root.querySelectorAll('button[data-akind]').forEach(btn => {
      btn.addEventListener('click', () => {
        assetKind = btn.getAttribute('data-akind') || 'image';
        void loadAssets();
      });
    });
    root.querySelectorAll('button[data-ascope]').forEach(btn => {
      btn.addEventListener('click', () => {
        assetScope = btn.getAttribute('data-ascope') || 'all';
        void loadAssets();
      });
    });
    const searchEl = root.querySelector('#hh-asset-search');
    if (searchEl) {
      searchEl.addEventListener('keydown', ev => {
        if (ev.key === 'Enter') {
          assetQuery = searchEl.value || '';
          void loadAssets();
        }
      });
      searchEl.addEventListener('change', () => {
        assetQuery = searchEl.value || '';
        void loadAssets();
      });
    }
    root.querySelectorAll('button[data-act]').forEach(btn => {
      btn.addEventListener('click', async ev => {
        ev.stopPropagation();
        const act = btn.getAttribute('data-act');
        const id = btn.getAttribute('data-id');
        const item = assetItems.find(x => x.id === id);
        if (!item) return;
        if (act === 'copy-img') {
          await copyImageToClipboard(item);
        } else if (act === 'sync') {
          await syncAssetToYingce(item);
        } else if (act === 'save-local') {
          await saveAssetLocal(item);
        } else if (act === 'copy-text') {
          const txt = item.kind === 'voice'
            ? (item.voiceMeta?.sampleText || item.prompt || item.description || item.name)
            : (item.prompt || item.description || item.name);
          try {
            await navigator.clipboard.writeText(txt);
            showToast(item.kind === 'voice' ? '已复制参考台词' : '已复制提示词');
          } catch {
            showToast('复制失败');
          }
        }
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
