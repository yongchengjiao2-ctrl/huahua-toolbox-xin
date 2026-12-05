/* ============================================================================
   Huahua Studio Toolbox v6.0 — M10 Overseas Drama Ranking BI Dashboard
   Zero external CDN · Pure SVG/HTML/CSS · Full 5-Theme Adaptation · Strict XSS Guard
   Export: window.renderM10OverseasRanking(container)
   ============================================================================ */
(function (global) {
  "use strict";

  const API_PREFIX = "/api/v1/overseas-ranking";

  const CHART_PALETTE = [
    "#2563eb", "#10b981", "#f59e0b", "#ec4899",
    "#8b5cf6", "#06b6d4", "#ef4444", "#84cc16",
    "#f97316", "#6366f1", "#14b8a6", "#d946ef",
  ];

  const PLATFORM_COLOR_MAP = {
    "ReelShort": "#e11d48",
    "DramaBox": "#4f46e5",
    "ShortMax": "#ea580c",
    "FlexTV": "#0d9488",
    "GoodShort": "#d97706",
    "MoboReels": "#2563eb",
    "Kalos TV": "#db2777",
    "KalosTV": "#db2777",
    "Vigloo": "#7c3aed",
    "FlareFlow": "#0284c7",
    "DreameShort": "#9333ea",
    "NetShort": "#16a34a",
    "StardustTV": "#0891b2",
    "My Drama": "#c026d3",
    "Sereal+": "#b45309",
  };

  const DEFAULT_PLATFORM_SUGGESTIONS = [
    "ReelShort", "DramaBox", "ShortMax", "FlexTV", "GoodShort",
    "MoboReels", "Kalos TV", "Vigloo", "FlareFlow", "DreameShort", "NetShort",
  ];

  const DEFAULT_THEME_SUGGESTIONS = [
    "狼人 Werewolf",
    "霸总 Billionaire CEO",
    "闪婚契约 Contract Marriage",
    "复仇逆袭 Revenge",
    "黑帮虐恋 Mafia Romance",
    "校园青春 Campus",
    "吸血鬼奇幻 Vampire",
    "悬疑惊悚 Thriller",
    "穿越重生 Rebirth",
    "家庭伦理 Family Drama",
    "甜宠萌宝 Secret Baby",
    "豪门替身 Hidden Identity",
  ];

  const DEFAULT_REGION_SUGGESTIONS = ["北美", "欧美", "东南亚", "日韩", "拉美", "中东", "全球"];
  const DEFAULT_LANGUAGE_SUGGESTIONS = ["英语", "日语", "韩语", "泰语", "西班牙语", "印尼语", "葡萄牙语"];

  const EPISODE_PRESETS = [
    { key: "all", label: "全部", min: "", max: "" },
    { key: "lt50", label: "<50集", min: "", max: "49" },
    { key: "50_70", label: "50-70集", min: "50", max: "70" },
    { key: "71_90", label: "71-90集", min: "71", max: "90" },
    { key: "91p", label: "91+集", min: "91", max: "" },
  ];

  const DURATION_PRESETS = [
    { key: "all", label: "全部", min: "", max: "" },
    { key: "le60", label: "≤60s", min: "", max: "60" },
    { key: "61_90", label: "61-90s", min: "61", max: "90" },
    { key: "91_120", label: "91-120s", min: "91", max: "120" },
    { key: "gt120", label: ">120s", min: "121", max: "" },
  ];

  const CSV_TEMPLATE_SAMPLE = [
    "title,originalTitle,platform,region,language,rank,heatScore,viewsEst,episodes,paywallEpisode,avgEpisodeSec,theme,subThemes,releaseDate,rankDate,notes",
    "\"月下狼王的契约新娘\",\"The Alpha's Contract Bride\",ReelShort,北美,英语,2,96.4,58.2M,82,11,88,\"狼人 Werewolf\",\"先婚后爱;强强联合\",2026-09-18,2026-12-01,\"开篇30秒高冲突变身钩子，第11集大反转卡点转化极高\"",
    "\"离婚后亿万继承人跪求复合\",\"Divorced Heiress Strikes Back\",DramaBox,欧美,英语,3,94.1,41.6M,75,10,92,\"复仇逆袭 Revenge\",\"马甲打脸;大女主\",2026-10-05,2026-12-01,\"爽点密集，每3集一个小打脸，北美女性向留存稳健\"",
    "\"黑帮教父的秘密甜心\",\"Mafia Boss's Secret Sweetheart\",ShortMax,北美,英语,5,91.8,29.4M,68,9,85,\"黑帮虐恋 Mafia Romance\",\"禁忌拉扯;替身文学\",2026-10-22,2026-12-01,\"节奏偏快单集85s，欧美TikTok投流CTR表现优异\"",
  ].join("\n");

  const JSON_TEMPLATE_SAMPLE = JSON.stringify(
    [
      {
        title: "亿万总裁的闪婚萌妻",
        originalTitle: "Flash Marriage to the Billionaire CEO",
        platform: "ReelShort",
        region: "北美",
        language: "英语",
        rank: 4,
        heatScore: 93.6,
        viewsEst: "36.8M",
        episodes: 78,
        paywallEpisode: 10,
        avgEpisodeSec: 90,
        theme: "霸总 Billionaire CEO",
        subThemes: ["先婚后爱", "身份反差"],
        releaseDate: "2026-10-12",
        rankDate: "2026-12-01",
        notes: "经典北美霸总公式，前10集免费钩子节奏紧凑",
      },
      {
        title: "东京复仇千金的华丽逆袭",
        originalTitle: "Tokyo Heiress Revenge",
        platform: "Vigloo",
        region: "日韩",
        language: "日语",
        rank: 6,
        heatScore: 89.5,
        viewsEst: "14.2M",
        episodes: 60,
        paywallEpisode: 8,
        avgEpisodeSec: 95,
        theme: "复仇逆袭 Revenge",
        subThemes: ["财阀恩怨", "悬疑反转"],
        releaseDate: "2026-11-02",
        rankDate: "2026-12-01",
        notes: "日韩本土化制作精良，60集短平快结构完播率高",
      },
    ],
    null,
    2
  );

  // --------------------------------------------------------------------------
  // State
  // --------------------------------------------------------------------------
  const m10State = {
    container: null,
    rootEl: null,
    modalRootEl: null,
    tooltipEl: null,
    loading: false,
    initialized: false,
    error: "",
    requestSeq: 0,
    searchTimer: null,
    bucketTab: "episodes", // episodes | duration | totalDuration
    sortBy: "rank",        // rank | heatScore | episodes | avgEpisodeSec | totalDurationMin | rankDate
    sortDir: "asc",        // asc | desc
    filters: {
      platform: "",
      theme: "",
      region: "",
      language: "",
      minEpisodes: "",
      maxEpisodes: "",
      minEpSec: "",
      maxEpSec: "",
      search: "",
    },
    analytics: null,
    items: [],
    total: 0,
    tooltipMap: new Map(),
    modal: {
      type: "", // "" | "edit" | "import" | "confirm-delete" | "confirm-reset"
      editingItem: null,
      deleteItem: null,
      submitting: false,
      error: "",
      importFormat: "csv",
      importContent: "",
      importFileName: "",
      importResult: null,
    },
    keydownHandler: null,
  };

  // --------------------------------------------------------------------------
  // Safe Escaping, Formatting & Helper Utilities
  // --------------------------------------------------------------------------
  function escHtml(v) {
    return String(v == null ? "" : v)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function numVal(v, fallback) {
    const n = Number(v);
    return Number.isFinite(n) ? n : (fallback === undefined ? 0 : fallback);
  }

  function fmtNum(v, digits) {
    const n = numVal(v, 0);
    if (digits === 0) return String(Math.round(n));
    return n.toFixed(digits == null ? 1 : digits);
  }

  function fmtSecReadable(sec) {
    const s = Math.max(0, Math.round(numVal(sec, 0)));
    if (s < 60) return s + "秒";
    const m = Math.floor(s / 60);
    const r = s % 60;
    return r > 0 ? (m + "分" + r + "秒") : (m + "分钟");
  }

  function fmtHoursMin(totalMin) {
    const m = Math.max(0, numVal(totalMin, 0));
    const h = Math.floor(m / 60);
    const rem = Math.round(m - h * 60);
    if (h <= 0) return rem + " 分钟";
    return rem > 0 ? (h + " 小时 " + rem + " 分钟") : (h + " 小时");
  }

  function fmtViewsEst(val) {
    if (val == null || val === "" || val === 0 || val === "0") return "";
    if (typeof val === "number" || /^\d+$/.test(String(val).trim())) {
      const n = Number(val);
      if (!Number.isFinite(n) || n <= 0) return "";
      if (n >= 1000000000) return (n / 1000000000).toFixed(2) + "B";
      if (n >= 1000000) return (n / 1000000).toFixed(1) + "M";
      if (n >= 1000) return (n / 1000).toFixed(1) + "K";
      return String(Math.round(n));
    }
    return String(val);
  }

  function todayIso() {
    const d = new Date();
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, "0");
    const day = String(d.getDate()).padStart(2, "0");
    return y + "-" + m + "-" + day;
  }

  function truncateLabel(str, maxLen) {
    const s = String(str || "");
    if (s.length <= maxLen) return s;
    return s.slice(0, Math.max(1, maxLen - 1)) + "…";
  }

  function normalizeSubThemes(val) {
    if (Array.isArray(val)) {
      return val.map((x) => String(x || "").trim()).filter(Boolean);
    }
    if (typeof val === "string") {
      return val
        .split(/[,，;；、|/]/)
        .map((x) => x.trim())
        .filter(Boolean);
    }
    return [];
  }

  function hashColorIndex(name) {
    const s = String(name || "");
    let h = 0;
    for (let i = 0; i < s.length; i++) {
      h = ((h << 5) - h + s.charCodeAt(i)) | 0;
    }
    return Math.abs(h) % CHART_PALETTE.length;
  }

  function getPlatformColor(platform) {
    const key = String(platform || "").trim();
    if (PLATFORM_COLOR_MAP[key]) return PLATFORM_COLOR_MAP[key];
    return CHART_PALETTE[hashColorIndex(key)];
  }

  function hexToRgba(hex, alpha) {
    const clean = String(hex || "").replace("#", "");
    if (clean.length !== 6) return "rgba(37, 99, 235, " + alpha + ")";
    const r = parseInt(clean.slice(0, 2), 16);
    const g = parseInt(clean.slice(2, 4), 16);
    const b = parseInt(clean.slice(4, 6), 16);
    return "rgba(" + r + ", " + g + ", " + b + ", " + alpha + ")";
  }

  function notifyToast(msg) {
    if (typeof global.toast === "function") {
      try {
        global.toast(msg);
        return;
      } catch (_) {}
    }
    const el = document.createElement("div");
    el.className = "m10-fallback-toast";
    el.textContent = String(msg || "");
    document.body.appendChild(el);
    setTimeout(() => {
      if (el.parentNode) el.parentNode.removeChild(el);
    }, 3200);
  }

  // --------------------------------------------------------------------------
  // Unified API Client (window.apiFetch -> window.api -> Bearer fetch fallback)
  // --------------------------------------------------------------------------
  function readConnContext() {
    let base = "";
    let token = "";
    let machineId = "";
    try {
      if (typeof global.apiBase === "function") {
        base = String(global.apiBase() || "").replace(/\/+$/, "");
      }
    } catch (_) {}
    try {
      const raw = localStorage.getItem("huahua_v6_conn_state");
      if (raw) {
        const parsed = JSON.parse(raw);
        if (!base && parsed.mode === "remote" && parsed.remoteUrl) {
          base = String(parsed.remoteUrl).replace(/\/+$/, "");
        }
        if (parsed.token) token = String(parsed.token);
      }
    } catch (_) {}
    try {
      if (global.__HUAHUA_NATIVE_MACHINE_ID__) {
        machineId = String(global.__HUAHUA_NATIVE_MACHINE_ID__).trim().toUpperCase();
      } else {
        const savedMid = localStorage.getItem("huahua_v6_browser_machine_id");
        if (savedMid) machineId = String(savedMid).trim().toUpperCase();
      }
    } catch (_) {}
    return { base, token, machineId };
  }

  async function m10Request(path, opts) {
    const options = opts || {};

    // 1. Primary contract: window.apiFetch
    if (typeof global.apiFetch === "function") {
      const res = await global.apiFetch(path, options);
      if (res && typeof res.json === "function" && typeof res.ok === "boolean") {
        let data = {};
        try {
          data = await res.json();
        } catch (_) {}
        if (!res.ok) {
          throw new Error((data && (data.error || data.message)) || ("请求失败 (" + res.status + ")"));
        }
        return data;
      }
      return res;
    }

    // 2. Host app.js compatibility: window.api
    if (typeof global.api === "function") {
      return await global.api(path, options);
    }

    // 3. Clean fetch fallback with Bearer Authorization
    const ctx = readConnContext();
    const headers = Object.assign({ "Content-Type": "application/json" }, options.headers || {});
    if (ctx.token && !headers["Authorization"]) {
      headers["Authorization"] = "Bearer " + ctx.token;
    }
    if (ctx.machineId && !headers["X-Huahua-Machine-Id"]) {
      headers["X-Huahua-Machine-Id"] = ctx.machineId;
    }
    const resp = await fetch(ctx.base + path, Object.assign({}, options, { headers }));
    let data = {};
    try {
      data = await resp.json();
    } catch (_) {}
    if (!resp.ok) {
      throw new Error((data && (data.error || data.message)) || ("请求失败 (" + resp.status + ")"));
    }
    return data;
  }

  async function m10Download(path, fallbackFilename) {
    const ctx = readConnContext();
    const headers = {};
    if (ctx.token) headers["Authorization"] = "Bearer " + ctx.token;
    if (ctx.machineId) headers["X-Huahua-Machine-Id"] = ctx.machineId;

    const resp = await fetch(ctx.base + path, { method: "GET", headers });
    if (!resp.ok) {
      let errMsg = "导出失败 (" + resp.status + ")";
      try {
        const errJson = await resp.json();
        if (errJson && errJson.error) errMsg = errJson.error;
      } catch (_) {}
      throw new Error(errMsg);
    }

    let filename = fallbackFilename;
    const cd = resp.headers.get("Content-Disposition") || "";
    const utf8Match = cd.match(/filename\*=UTF-8''([^;]+)/i);
    const plainMatch = cd.match(/filename="?([^";]+)"?/i);
    if (utf8Match && utf8Match[1]) {
      try {
        filename = decodeURIComponent(utf8Match[1]);
      } catch (_) {}
    } else if (plainMatch && plainMatch[1]) {
      filename = plainMatch[1];
    }

    const blob = await resp.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1500);
    return filename;
  }

  function buildFilterParams(includeSort) {
    const f = m10State.filters;
    const p = new URLSearchParams();
    if (f.platform) p.set("platform", f.platform);
    if (f.theme) p.set("theme", f.theme);
    if (f.region) p.set("region", f.region);
    if (f.language) p.set("language", f.language);
    if (f.minEpisodes !== "") p.set("minEpisodes", String(f.minEpisodes));
    if (f.maxEpisodes !== "") p.set("maxEpisodes", String(f.maxEpisodes));
    if (f.minEpSec !== "") p.set("minEpSec", String(f.minEpSec));
    if (f.maxEpSec !== "") p.set("maxEpSec", String(f.maxEpSec));
    if (f.search.trim()) p.set("search", f.search.trim());
    if (includeSort) {
      p.set("sortBy", m10State.sortBy);
      p.set("sortDir", m10State.sortDir);
    }
    return p;
  }

  function countActiveFilters() {
    const f = m10State.filters;
    let c = 0;
    if (f.platform) c++;
    if (f.theme) c++;
    if (f.region) c++;
    if (f.language) c++;
    if (f.minEpisodes !== "" || f.maxEpisodes !== "") c++;
    if (f.minEpSec !== "" || f.maxEpSec !== "") c++;
    if (f.search.trim()) c++;
    return c;
  }

  // --------------------------------------------------------------------------
  // Data Fetching (Parallel Analytics + Items with Sequence Guard)
  // --------------------------------------------------------------------------
  async function fetchDashboardData() {
    const seq = ++m10State.requestSeq;
    m10State.loading = true;
    m10State.error = "";
    updateHeroLiveStatus();

    const analyticsQs = buildFilterParams(false).toString();
    const itemsQs = buildFilterParams(true).toString();
    const analyticsUrl = API_PREFIX + "/analytics" + (analyticsQs ? "?" + analyticsQs : "");
    const itemsUrl = API_PREFIX + "/items" + (itemsQs ? "?" + itemsQs : "");

    try {
      const [analyticsRes, itemsRes] = await Promise.all([
        m10Request(analyticsUrl, { method: "GET" }),
        m10Request(itemsUrl, { method: "GET" }),
      ]);
      if (seq !== m10State.requestSeq) return;

      m10State.analytics = analyticsRes || {};
      m10State.items = Array.isArray(itemsRes && itemsRes.items) ? itemsRes.items : [];
      m10State.total = numVal(itemsRes && itemsRes.total, m10State.items.length);
      m10State.initialized = true;
      m10State.loading = false;
      m10State.error = "";
      renderDynamicSections();
    } catch (err) {
      if (seq !== m10State.requestSeq) return;
      m10State.loading = false;
      m10State.error = (err && err.message) ? err.message : "加载海外剧榜单数据失败";
      renderDynamicSections();
    }
  }

  // --------------------------------------------------------------------------
  // Floating Interactive BI Tooltip
  // --------------------------------------------------------------------------
  function ensureTooltipEl() {
    let el = document.getElementById("m10OverseasTooltip");
    if (!el) {
      el = document.createElement("div");
      el.id = "m10OverseasTooltip";
      el.className = "m10-tooltip";
      document.body.appendChild(el);
    }
    m10State.tooltipEl = el;
    return el;
  }

  function showTooltip(ttKey, clientX, clientY) {
    const payload = m10State.tooltipMap.get(ttKey);
    if (!payload) {
      hideTooltip();
      return;
    }
    const el = ensureTooltipEl();
    const rowsHtml = (payload.rows || [])
      .map(
        (row) =>
          '<span class="m10-tt-k">' + escHtml(row[0]) + "</span>" +
          '<span class="m10-tt-v">' + escHtml(row[1]) + "</span>"
      )
      .join("");
    const footHtml = payload.foot ? '<div class="m10-tt-foot">' + escHtml(payload.foot) + "</div>" : "";
    el.innerHTML =
      '<div class="m10-tt-title">' + escHtml(payload.title) + "</div>" +
      '<div class="m10-tt-grid">' + rowsHtml + "</div>" +
      footHtml;
    el.classList.add("visible");
    positionTooltip(el, clientX, clientY);
  }

  function positionTooltip(el, clientX, clientY) {
    const pad = 14;
    const w = el.offsetWidth || 240;
    const h = el.offsetHeight || 120;
    let x = clientX + pad;
    let y = clientY + pad;
    if (x + w > window.innerWidth - 10) {
      x = Math.max(10, clientX - w - pad);
    }
    if (y + h > window.innerHeight - 10) {
      y = Math.max(10, clientY - h - pad);
    }
    el.style.left = x + "px";
    el.style.top = y + "px";
  }

  function hideTooltip() {
    if (m10State.tooltipEl) {
      m10State.tooltipEl.classList.remove("visible");
    }
  }

  // --------------------------------------------------------------------------
  // Main Layout Shell
  // --------------------------------------------------------------------------
  function renderInitialShell(container) {
    const html = `
      <div class="m10-overseas-root" id="m10OverseasRoot">
        <!-- 1. Hero Header & Quick Actions -->
        <section class="m10-hero-bar">
          <div class="m10-hero-left">
            <div class="m10-hero-title-row">
              <h2 class="m10-hero-title">🌍 海外剧榜单分析 · 四维选品雷达</h2>
              <span class="m10-live-pill" data-slot="live-pill">
                <span class="m10-live-dot"></span>
                <span data-slot="live-text">实时同步</span>
              </span>
            </div>
            <div class="m10-hero-sub" data-slot="hero-sub">
              多维洞察海外短剧平台格局、黄金集数结构、单集/整剧时长节奏与爆款题材矩阵
            </div>
          </div>
          <div class="m10-hero-actions">
            <button type="button" class="m10-btn m10-btn-primary" data-action="open-add">＋ 录入上榜剧</button>
            <button type="button" class="m10-btn" data-action="open-import">📥 批量导入 CSV/JSON</button>
            <button type="button" class="m10-btn" data-action="export-csv">📊 导出 CSV</button>
            <button type="button" class="m10-btn" data-action="export-html">📄 导出 HTML 分析报告</button>
            <button type="button" class="m10-btn m10-btn-ghost" data-action="confirm-reset">↺ 重置样本</button>
          </div>
        </section>

        <!-- 2. Multi-Dimensional Filter Panel -->
        <section class="m10-filter-panel">
          <div class="m10-filter-row">
            <div class="m10-filter-select-wrap">
              <span class="m10-filter-label">平台</span>
              <select class="m10-select" data-filter="platform" aria-label="按平台筛选">
                <option value="">全部平台</option>
              </select>
            </div>
            <div class="m10-filter-select-wrap">
              <span class="m10-filter-label">主题</span>
              <select class="m10-select" data-filter="theme" aria-label="按主题筛选">
                <option value="">全部主题</option>
              </select>
            </div>
            <div class="m10-filter-select-wrap">
              <span class="m10-filter-label">地区</span>
              <select class="m10-select" data-filter="region" aria-label="按地区筛选">
                <option value="">全部地区</option>
              </select>
            </div>
            <div class="m10-filter-select-wrap">
              <span class="m10-filter-label">语种</span>
              <select class="m10-select" data-filter="language" aria-label="按语种筛选">
                <option value="">全部语种</option>
              </select>
            </div>
            <div class="m10-search-box">
              <span class="m10-search-icon">🔍</span>
              <input
                type="text"
                class="m10-search-input"
                data-filter="search"
                placeholder="实时搜索剧名 / 英文原名 / 细分标签 / 备注…"
                autocomplete="off"
              />
              <button type="button" class="m10-search-clear" data-action="clear-search" style="display:none;" title="清空搜索">✕</button>
            </div>
            <button type="button" class="m10-btn m10-btn-ghost" data-action="clear-all-filters" data-slot="clear-filters-btn">
              清空筛选
            </button>
          </div>

          <div class="m10-pill-groups-row">
            <div class="m10-pill-group" data-slot="episode-pills"></div>
            <div class="m10-pill-group" data-slot="duration-pills"></div>
          </div>

          <div class="m10-active-chips" data-slot="active-chips" style="display:none;"></div>
        </section>

        <!-- Error Banner Slot -->
        <div data-slot="error-banner"></div>

        <!-- 3. Top 4 KPI Executive Cards -->
        <section class="m10-kpi-grid" data-slot="kpi-grid"></section>

        <!-- 4. 2x2 BI Visualization Matrix -->
        <section class="m10-charts-grid" data-slot="charts-grid"></section>

        <!-- 5. Auto Insights Deck -->
        <section class="m10-insights-section" data-slot="insights-section"></section>

        <!-- 6. Interactive Ranking Detail Table -->
        <section class="m10-table-card" data-slot="table-card"></section>
      </div>
    `;
    container.innerHTML = html;
    m10State.rootEl = container.querySelector("#m10OverseasRoot");
    bindRootEvents(m10State.rootEl);
  }

  // --------------------------------------------------------------------------
  // Dynamic Section Rendering
  // --------------------------------------------------------------------------
  function renderDynamicSections() {
    if (!m10State.rootEl) return;
    hideTooltip();
    m10State.tooltipMap.clear();

    updateHeroLiveStatus();
    renderFilterControls();
    renderErrorBanner();
    renderKpiCards();
    renderChartsGrid();
    renderInsightsDeck();
    renderDetailTable();
  }

  function updateHeroLiveStatus() {
    if (!m10State.rootEl) return;
    const livePill = m10State.rootEl.querySelector('[data-slot="live-pill"]');
    const liveText = m10State.rootEl.querySelector('[data-slot="live-text"]');
    const heroSub = m10State.rootEl.querySelector('[data-slot="hero-sub"]');

    if (livePill && liveText) {
      livePill.classList.toggle("loading", m10State.loading);
      liveText.textContent = m10State.loading
        ? "分析计算中…"
        : (m10State.error ? "同步异常" : "四维数据就绪");
    }

    if (heroSub) {
      const s = (m10State.analytics && m10State.analytics.summary) || null;
      if (s && m10State.initialized) {
        const activeCount = countActiveFilters();
        heroSub.innerHTML =
          '当前命中 <strong class="m10-num">' + escHtml(numVal(s.totalShows, 0)) + "</strong> 部上榜剧" +
          ' · 覆盖 <strong class="m10-num">' + escHtml(numVal(s.platformCount, 0)) + "</strong> 个海外平台" +
          ' · <strong class="m10-num">' + escHtml(numVal(s.themeCount, 0)) + "</strong> 大题材赛道" +
          (activeCount > 0
            ? ' · <span style="color:var(--m10-accent);font-weight:700;">已激活 ' + escHtml(activeCount) + " 项筛选联动</span>"
            : " · 点击任意图表元素可交互下钻筛选");
      } else {
        heroSub.textContent = "多维洞察海外短剧平台格局、黄金集数结构、单集/整剧时长节奏与爆款题材矩阵";
      }
    }
  }

  function renderFilterControls() {
    const root = m10State.rootEl;
    if (!root) return;
    const f = m10State.filters;
    const opts = (m10State.analytics && m10State.analytics.filterOptions) || {};

    fillSelectOptions(root.querySelector('select[data-filter="platform"]'), opts.platforms || [], f.platform, "全部平台");
    fillSelectOptions(root.querySelector('select[data-filter="theme"]'), opts.themes || [], f.theme, "全部主题");
    fillSelectOptions(root.querySelector('select[data-filter="region"]'), opts.regions || [], f.region, "全部地区");
    fillSelectOptions(root.querySelector('select[data-filter="language"]'), opts.languages || [], f.language, "全部语种");

    const searchInput = root.querySelector('input[data-filter="search"]');
    if (searchInput && document.activeElement !== searchInput) {
      searchInput.value = f.search;
    }
    const clearSearchBtn = root.querySelector('[data-action="clear-search"]');
    if (clearSearchBtn) {
      clearSearchBtn.style.display = f.search ? "inline-flex" : "none";
    }

    const activeCount = countActiveFilters();
    const clearBtn = root.querySelector('[data-slot="clear-filters-btn"]');
    if (clearBtn) {
      clearBtn.textContent = activeCount > 0 ? ("清空筛选 (" + activeCount + ")") : "清空筛选";
      clearBtn.disabled = activeCount === 0;
    }

    // Episode range quick pills
    const epHost = root.querySelector('[data-slot="episode-pills"]');
    if (epHost) {
      epHost.innerHTML =
        '<span class="m10-pill-group-title">集数区间：</span>' +
        EPISODE_PRESETS.map((p) => {
          const isActive = String(f.minEpisodes) === p.min && String(f.maxEpisodes) === p.max;
          return (
            '<button type="button" class="m10-pill' + (isActive ? " active" : "") + '" ' +
            'data-action="ep-preset" data-min="' + escHtml(p.min) + '" data-max="' + escHtml(p.max) + '">' +
            escHtml(p.label) +
            "</button>"
          );
        }).join("");
    }

    // Episode duration quick pills
    const durHost = root.querySelector('[data-slot="duration-pills"]');
    if (durHost) {
      durHost.innerHTML =
        '<span class="m10-pill-group-title">单集时长：</span>' +
        DURATION_PRESETS.map((p) => {
          const isActive = String(f.minEpSec) === p.min && String(f.maxEpSec) === p.max;
          return (
            '<button type="button" class="m10-pill' + (isActive ? " active" : "") + '" ' +
            'data-action="dur-preset" data-min="' + escHtml(p.min) + '" data-max="' + escHtml(p.max) + '">' +
            escHtml(p.label) +
            "</button>"
          );
        }).join("");
    }

    // Active filter chips bar
    const chipsHost = root.querySelector('[data-slot="active-chips"]');
    if (chipsHost) {
      const chips = [];
      if (f.platform) chips.push({ key: "platform", label: "平台: " + f.platform });
      if (f.theme) chips.push({ key: "theme", label: "主题: " + f.theme });
      if (f.region) chips.push({ key: "region", label: "地区: " + f.region });
      if (f.language) chips.push({ key: "language", label: "语种: " + f.language });
      if (f.minEpisodes !== "" || f.maxEpisodes !== "") {
        const rangeTxt = formatRangeLabel(f.minEpisodes, f.maxEpisodes, "集");
        chips.push({ key: "episodes", label: "集数: " + rangeTxt });
      }
      if (f.minEpSec !== "" || f.maxEpSec !== "") {
        const rangeTxt = formatRangeLabel(f.minEpSec, f.maxEpSec, "秒");
        chips.push({ key: "duration", label: "单集时长: " + rangeTxt });
      }
      if (f.search.trim()) chips.push({ key: "search", label: "关键词: “" + f.search.trim() + "”" });

      if (chips.length > 0) {
        chipsHost.style.display = "flex";
        chipsHost.innerHTML =
          '<span class="m10-pill-group-title">已选条件：</span>' +
          chips.map((ch) => (
            '<span class="m10-chip">' +
            escHtml(ch.label) +
            '<button type="button" data-action="remove-chip" data-chip="' + escHtml(ch.key) + '" title="移除此筛选">×</button>' +
            "</span>"
          )).join("");
      } else {
        chipsHost.style.display = "none";
        chipsHost.innerHTML = "";
      }
    }
  }

  function formatRangeLabel(minVal, maxVal, unit) {
    if (minVal !== "" && maxVal !== "") return minVal + "-" + maxVal + unit;
    if (minVal !== "") return "≥" + minVal + unit;
    if (maxVal !== "") return "≤" + maxVal + unit;
    return "全部";
  }

  function fillSelectOptions(selectEl, list, currentValue, allLabel) {
    if (!selectEl) return;
    const unique = [];
    const seen = new Set();
    for (const item of list || []) {
      const v = String(item || "").trim();
      if (v && !seen.has(v)) {
        seen.add(v);
        unique.push(v);
      }
    }
    if (currentValue && !seen.has(currentValue)) {
      unique.unshift(currentValue);
    }
    const html =
      '<option value="">' + escHtml(allLabel) + "</option>" +
      unique.map((v) => '<option value="' + escHtml(v) + '">' + escHtml(v) + "</option>").join("");
    selectEl.innerHTML = html;
    selectEl.value = currentValue || "";
  }

  function renderErrorBanner() {
    const slot = m10State.rootEl.querySelector('[data-slot="error-banner"]');
    if (!slot) return;
    if (!m10State.error) {
      slot.innerHTML = "";
      return;
    }
    slot.innerHTML = `
      <div class="m10-error-banner">
        <span>⚠️ ${escHtml(m10State.error)}</span>
        <button type="button" class="m10-btn m10-btn-xs" data-action="retry-load">重新加载</button>
      </div>
    `;
  }

  // --------------------------------------------------------------------------
  // 3. Top 4 KPI Executive Cards
  // --------------------------------------------------------------------------
  function renderKpiCards() {
    const slot = m10State.rootEl.querySelector('[data-slot="kpi-grid"]');
    if (!slot) return;
    const s = (m10State.analytics && m10State.analytics.summary) || {};
    const hasData = m10State.initialized && numVal(s.totalShows, 0) > 0;

    const totalShows = numVal(s.totalShows, 0);
    const platformCount = numVal(s.platformCount, 0);
    const themeCount = numVal(s.themeCount, 0);
    const avgHeat = numVal(s.avgHeatScore, 0);

    const avgEpisodes = numVal(s.avgEpisodes, 0);
    const medianEpisodes = numVal(s.medianEpisodes, 0);
    const avgPaywall = numVal(s.avgPaywallEpisode, 0);

    const avgEpSec = numVal(s.avgEpisodeSec, 0);
    const medianEpSec = numVal(s.medianEpisodeSec, 0);
    const avgTotalMin = numVal(s.avgTotalDurationMin, 0);

    const topPlatform = s.topPlatform || "暂无";
    const topPlatformShare = numVal(s.topPlatformShare, 0);
    const topTheme = s.topTheme || "暂无";
    const topThemeShare = numVal(s.topThemeShare, 0);

    slot.innerHTML = `
      <article class="m10-kpi-card kpi-scale">
        <div class="m10-kpi-head">
          <span class="m10-kpi-label">🎬 在榜剧集规模</span>
          <span class="m10-kpi-badge m10-num">均热 ${hasData ? escHtml(fmtNum(avgHeat, 1)) : "--"}</span>
        </div>
        <div class="m10-kpi-main">
          <span class="m10-kpi-value m10-num">${hasData ? escHtml(totalShows) : (m10State.loading ? "…" : "0")}</span>
          <span class="m10-kpi-unit">部上榜剧</span>
        </div>
        <div class="m10-kpi-foot">
          <span class="m10-kpi-metric-inline">覆盖平台 <strong class="m10-num">${escHtml(platformCount)}</strong> 个</span>
          <span class="m10-kpi-metric-inline">热门赛道 <strong class="m10-num">${escHtml(themeCount)}</strong> 类</span>
        </div>
      </article>

      <article class="m10-kpi-card kpi-episodes">
        <div class="m10-kpi-head">
          <span class="m10-kpi-label">🎞️ 集数结构基准</span>
          <span class="m10-kpi-badge m10-num">中位 ${hasData ? escHtml(fmtNum(medianEpisodes, 0)) : "--"} 集</span>
        </div>
        <div class="m10-kpi-main">
          <span class="m10-kpi-value m10-num">${hasData ? escHtml(fmtNum(avgEpisodes, 1)) : "--"}</span>
          <span class="m10-kpi-unit">集 / 均值</span>
        </div>
        <div class="m10-kpi-foot">
          <span class="m10-kpi-metric-inline">平均付费卡点 <strong class="m10-num">第 ${hasData ? escHtml(fmtNum(avgPaywall, 1)) : "--"} 集</strong></span>
          <span class="m10-kpi-metric-inline">卡点占比 <strong class="m10-num">${hasData && avgEpisodes > 0 ? escHtml(fmtNum((avgPaywall / avgEpisodes) * 100, 1)) + "%" : "--"}</strong></span>
        </div>
      </article>

      <article class="m10-kpi-card kpi-duration">
        <div class="m10-kpi-head">
          <span class="m10-kpi-label">⏱️ 时长结构基准</span>
          <span class="m10-kpi-badge m10-num">中位 ${hasData ? escHtml(fmtNum(medianEpSec, 0)) : "--"}s</span>
        </div>
        <div class="m10-kpi-main">
          <span class="m10-kpi-value m10-num">${hasData ? escHtml(fmtNum(avgEpSec, 1)) : "--"}</span>
          <span class="m10-kpi-unit">秒 / 单集</span>
        </div>
        <div class="m10-kpi-foot">
          <span class="m10-kpi-metric-inline">平均整剧总时长 <strong class="m10-num">${hasData ? escHtml(fmtNum(avgTotalMin, 1)) : "--"} 分钟</strong></span>
          <span class="m10-kpi-metric-inline">${hasData ? escHtml(fmtHoursMin(avgTotalMin)) : ""}</span>
        </div>
      </article>

      <article class="m10-kpi-card kpi-leader">
        <div class="m10-kpi-head">
          <span class="m10-kpi-label">🏆 霸榜核心赛道</span>
          <span class="m10-kpi-badge m10-num">${hasData ? escHtml(fmtNum(topPlatformShare, 1)) + "% 占比" : "--"}</span>
        </div>
        <div class="m10-kpi-main">
          <span class="m10-kpi-value is-text" title="${escHtml(topPlatform)}">${hasData ? escHtml(topPlatform) : "--"}</span>
          <span class="m10-kpi-unit">Top 1 平台</span>
        </div>
        <div class="m10-kpi-foot">
          <span class="m10-kpi-metric-inline" style="min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
            爆款主题：
            ${hasData && s.topTheme
              ? '<button type="button" class="m10-kpi-link-btn" data-action="filter-theme" data-theme="' + escHtml(topTheme) + '" title="点击按该主题筛选">' + escHtml(truncateLabel(topTheme, 16)) + "</button>"
              : "<strong>--</strong>"}
          </span>
          <span class="m10-kpi-metric-inline"><strong class="m10-num">${hasData ? escHtml(fmtNum(topThemeShare, 1)) + "%" : "--"}</strong></span>
        </div>
      </article>
    `;
  }

  // --------------------------------------------------------------------------
  // 4. 2x2 BI Visualization Matrix
  // --------------------------------------------------------------------------
  function renderChartsGrid() {
    const slot = m10State.rootEl.querySelector('[data-slot="charts-grid"]');
    if (!slot) return;
    hideTooltip();
    m10State.tooltipMap.clear();
    const a = m10State.analytics || {};

    slot.innerHTML =
      renderPlatformChartCard(a.byPlatform || []) +
      renderThemeChartCard(a.byTheme || []) +
      renderBucketHistogramCard(a) +
      renderHeatmapCard(a.platformThemeMatrix || {});
  }

  // Chart 1: Overseas Platform Distribution (SVG Combined Bar + Heat Trend Overlay)
  function renderPlatformChartCard(byPlatform) {
    const list = Array.isArray(byPlatform) ? byPlatform.slice(0, 12) : [];
    const activePlatform = m10State.filters.platform;

    let bodyHtml = "";
    if (!list.length) {
      bodyHtml = '<div class="m10-empty-state"><div class="m10-empty-icon">📡</div><div>当前筛选下暂无平台分布数据</div></div>';
    } else {
      const W = 600;
      const H = 280;
      const padL = 42;
      const padR = 44;
      const padT = 30;
      const padB = 56;
      const plotW = W - padL - padR;
      const plotH = H - padT - padB;

      const maxRaw = Math.max(1, ...list.map((d) => numVal(d.count, 0)));
      const maxCount = computeNiceMax(maxRaw);

      const heats = list.map((d) => numVal(d.avgHeat, 0)).filter((v) => v > 0);
      const minHeatRaw = heats.length ? Math.min(...heats) : 60;
      const maxHeatRaw = heats.length ? Math.max(...heats) : 100;
      let heatMin = Math.max(0, Math.floor((minHeatRaw - 8) / 5) * 5);
      let heatMax = Math.min(100, Math.ceil((maxHeatRaw + 4) / 5) * 5);
      if (heatMax - heatMin < 10) {
        heatMin = Math.max(0, heatMax - 15);
        if (heatMax - heatMin < 10) heatMax = Math.min(100, heatMin + 15);
      }

      const stepX = plotW / list.length;
      const barW = Math.min(38, Math.max(14, stepX * 0.54));
      const rotateX = list.length > 7;

      // Horizontal grid lines + Left/Right Y ticks
      let gridSvg = "";
      const ticks = 4;
      for (let i = 0; i <= ticks; i++) {
        const ratio = i / ticks;
        const y = padT + plotH * (1 - ratio);
        const leftVal = Math.round(maxCount * ratio);
        const rightVal = Math.round(heatMin + (heatMax - heatMin) * ratio);
        gridSvg +=
          '<line x1="' + padL + '" y1="' + y.toFixed(1) + '" x2="' + (W - padR) + '" y2="' + y.toFixed(1) + '" stroke="var(--m10-grid-line)" stroke-dasharray="' + (i === 0 ? "none" : "3 4") + '" />' +
          '<text x="' + (padL - 7) + '" y="' + (y + 4).toFixed(1) + '" text-anchor="end" fill="var(--m10-muted)" font-size="10.5" font-family="var(--m10-mono)">' + leftVal + "</text>" +
          '<text x="' + (W - padR + 7) + '" y="' + (y + 4).toFixed(1) + '" text-anchor="start" fill="var(--m10-heat-color)" font-size="10" font-family="var(--m10-mono)">' + rightVal + "</text>";
      }

      let defsSvg = "";
      let barsSvg = "";
      const linePts = [];

      list.forEach((d, idx) => {
        const count = numVal(d.count, 0);
        const heat = numVal(d.avgHeat, 0);
        const cx = padL + stepX * idx + stepX / 2;
        const bx = cx - barW / 2;
        const bh = Math.max(3, (count / maxCount) * plotH);
        const by = padT + plotH - bh;
        const color = getPlatformColor(d.platform);
        const gradId = "m10PlatGrad" + idx;

        defsSvg +=
          '<linearGradient id="' + gradId + '" x1="0" y1="0" x2="0" y2="1">' +
          '<stop offset="0%" stop-color="' + color + '" stop-opacity="0.96" />' +
          '<stop offset="100%" stop-color="' + color + '" stop-opacity="0.58" />' +
          "</linearGradient>";

        const ttKey = "plat_" + idx;
        m10State.tooltipMap.set(ttKey, {
          title: "🛰️ " + String(d.platform || "未知平台"),
          rows: [
            ["上榜剧集", count + " 部 (" + fmtNum(d.sharePct, 1) + "%)"],
            ["平均热度", fmtNum(heat, 1)],
            ["平均排名", "#" + fmtNum(d.avgRank, 1)],
            ["平均集数", fmtNum(d.avgEpisodes, 1) + " 集"],
            ["平均单集时长", fmtNum(d.avgEpisodeSec, 0) + " 秒"],
            ["平均整剧时长", fmtNum(d.avgTotalMin, 1) + " 分钟"],
            ["头牌主题", String(d.topTheme || "-")],
          ],
          foot: activePlatform === d.platform ? "点击取消平台筛选" : "点击筛选该平台上榜剧",
        });

        const isSelected = activePlatform && activePlatform === d.platform;
        const isDimmed = activePlatform && activePlatform !== d.platform;
        const groupCls = "m10-svg-bar-group" + (isSelected ? " selected" : "") + (isDimmed ? " dimmed" : "");

        const labelText = truncateLabel(d.platform, rotateX ? 11 : 10);
        const labelEl = rotateX
          ? '<text x="' + cx.toFixed(1) + '" y="' + (H - padB + 16) + '" text-anchor="end" transform="rotate(-24 ' + cx.toFixed(1) + " " + (H - padB + 16) + ')" fill="var(--m10-text)" font-size="10.5" font-weight="700">' + escHtml(labelText) + "</text>"
          : '<text x="' + cx.toFixed(1) + '" y="' + (H - padB + 18) + '" text-anchor="middle" fill="var(--m10-text)" font-size="10.5" font-weight="700">' + escHtml(labelText) + "</text>";

        barsSvg +=
          '<g class="' + groupCls + '" data-action="filter-platform" data-platform="' + escHtml(d.platform) + '" data-tt="' + ttKey + '">' +
          '<rect x="' + (padL + stepX * idx + 2).toFixed(1) + '" y="' + padT + '" width="' + Math.max(8, stepX - 4).toFixed(1) + '" height="' + (plotH + padB - 6) + '" fill="transparent" />' +
          '<rect class="m10-svg-bar-rect" x="' + bx.toFixed(1) + '" y="' + by.toFixed(1) + '" width="' + barW.toFixed(1) + '" height="' + bh.toFixed(1) + '" rx="5" fill="url(#' + gradId + ')" />' +
          '<text x="' + cx.toFixed(1) + '" y="' + Math.max(padT + 11, by - 6).toFixed(1) + '" text-anchor="middle" fill="var(--m10-text)" font-size="10.5" font-weight="800" font-family="var(--m10-mono)">' + count + "</text>" +
          labelEl +
          "</g>";

        if (heat > 0) {
          const hy = padT + plotH * (1 - (heat - heatMin) / (heatMax - heatMin));
          linePts.push({ x: cx, y: hy, heat: heat, ttKey: ttKey, platform: d.platform, barTop: by });
        }
      });

      let heatOverlaySvg = "";
      if (linePts.length >= 2) {
        const dPath = linePts.map((pt, i) => (i === 0 ? "M" : "L") + pt.x.toFixed(1) + " " + pt.y.toFixed(1)).join(" ");
        heatOverlaySvg += '<path d="' + dPath + '" fill="none" stroke="var(--m10-heat-color)" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" style="pointer-events:none;" />';
      }
      linePts.forEach((pt) => {
        const labelY = Math.abs(pt.y - pt.barTop) < 16 ? (pt.y - 14) : (pt.y - 9);
        heatOverlaySvg +=
          '<g data-action="filter-platform" data-platform="' + escHtml(pt.platform) + '" data-tt="' + pt.ttKey + '" style="cursor:pointer;">' +
          '<circle cx="' + pt.x.toFixed(1) + '" cy="' + pt.y.toFixed(1) + '" r="4.5" fill="var(--m10-card)" stroke="var(--m10-heat-color)" stroke-width="2.4" />' +
          '<text x="' + pt.x.toFixed(1) + '" y="' + Math.max(12, labelY).toFixed(1) + '" text-anchor="middle" fill="var(--m10-heat-color)" font-size="9.5" font-weight="800" font-family="var(--m10-mono)">' + fmtNum(pt.heat, 1) + "</text>" +
          "</g>";
      });

      bodyHtml = `
        <svg class="m10-svg-chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="海外平台分布对比图">
          <defs>${defsSvg}</defs>
          ${gridSvg}
          <text x="${padL}" y="15" fill="var(--m10-muted)" font-size="10" font-weight="700">剧集数 (部)</text>
          <text x="${W - padR}" y="15" text-anchor="end" fill="var(--m10-heat-color)" font-size="10" font-weight="700">平均热度</text>
          ${barsSvg}
          ${heatOverlaySvg}
        </svg>
        <div class="m10-chart-legend">
          <span class="m10-legend-item"><i class="m10-legend-swatch" style="background:var(--m10-accent);"></i>上榜剧数（左轴）</span>
          <span class="m10-legend-item"><i class="m10-legend-dot"></i>平均热度分（右轴）</span>
        </div>
      `;
    }

    return `
      <article class="m10-chart-card">
        <div class="m10-chart-header">
          <div>
            <h3 class="m10-chart-title">📡 海外平台分布对比图</h3>
            <div class="m10-chart-subtitle">上榜规模柱状 + 平台均热趋势双轴对比${byPlatform.length > 12 ? "（展示 Top 12）" : ""}</div>
          </div>
          <div class="m10-chart-tools">
            ${activePlatform
              ? '<button type="button" class="m10-btn m10-btn-xs" data-action="remove-chip" data-chip="platform">已选: ' + escHtml(activePlatform) + " ✕</button>"
              : '<span class="m10-chart-hint">点击柱条按平台筛选</span>'}
          </div>
        </div>
        <div class="m10-chart-body">${bodyHtml}</div>
      </article>
    `;
  }

  // Chart 2: Overseas Top Theme Donut + Horizontal Heat TOP Ranking
  function renderThemeChartCard(byTheme) {
    const list = Array.isArray(byTheme) ? byTheme : [];
    const activeTheme = m10State.filters.theme;
    const totalCount = list.reduce((acc, item) => acc + numVal(item.count, 0), 0);

    let bodyHtml = "";
    if (!list.length || totalCount <= 0) {
      bodyHtml = '<div class="m10-empty-state"><div class="m10-empty-icon">🔥</div><div>当前筛选下暂无主题占比数据</div></div>';
    } else {
      // Prepare donut slices (top 8 + Others if > 9)
      const donutItems = [];
      if (list.length <= 9) {
        list.forEach((item, idx) => {
          donutItems.push({
            theme: item.theme,
            count: numVal(item.count, 0),
            sharePct: numVal(item.sharePct, (numVal(item.count, 0) / totalCount) * 100),
            avgHeat: numVal(item.avgHeat, 0),
            avgEpisodes: numVal(item.avgEpisodes, 0),
            avgEpisodeSec: numVal(item.avgEpisodeSec, 0),
            topPlatform: item.topPlatform || "-",
            color: CHART_PALETTE[idx % CHART_PALETTE.length],
            clickable: true,
          });
        });
      } else {
        for (let i = 0; i < 8; i++) {
          const item = list[i];
          donutItems.push({
            theme: item.theme,
            count: numVal(item.count, 0),
            sharePct: numVal(item.sharePct, (numVal(item.count, 0) / totalCount) * 100),
            avgHeat: numVal(item.avgHeat, 0),
            avgEpisodes: numVal(item.avgEpisodes, 0),
            avgEpisodeSec: numVal(item.avgEpisodeSec, 0),
            topPlatform: item.topPlatform || "-",
            color: CHART_PALETTE[i % CHART_PALETTE.length],
            clickable: true,
          });
        }
        const rest = list.slice(8);
        const restCount = rest.reduce((acc, x) => acc + numVal(x.count, 0), 0);
        const restHeat = restCount > 0
          ? rest.reduce((acc, x) => acc + numVal(x.avgHeat, 0) * numVal(x.count, 0), 0) / restCount
          : 0;
        donutItems.push({
          theme: "其他主题 (" + rest.length + "类)",
          count: restCount,
          sharePct: (restCount / totalCount) * 100,
          avgHeat: restHeat,
          avgEpisodes: 0,
          avgEpisodeSec: 0,
          topPlatform: "-",
          color: "#94a3b8",
          clickable: false,
        });
      }

      const cx = 100;
      const cy = 100;
      const rOuter = 82;
      const rInner = 52;
      let startAngle = -Math.PI / 2;
      let slicesSvg = "";

      donutItems.forEach((sl, idx) => {
        const ttKey = "theme_donut_" + idx;
        m10State.tooltipMap.set(ttKey, {
          title: "🎭 " + sl.theme,
          rows: [
            ["上榜数量", sl.count + " 部 (" + fmtNum(sl.sharePct, 1) + "%)"],
            ["平均热度", fmtNum(sl.avgHeat, 1)],
            ...(sl.clickable ? [
              ["平均集数", fmtNum(sl.avgEpisodes, 1) + " 集"],
              ["单集均长", fmtNum(sl.avgEpisodeSec, 0) + " 秒"],
              ["主力平台", sl.topPlatform],
            ] : []),
          ],
          foot: sl.clickable
            ? (activeTheme === sl.theme ? "点击取消该主题筛选" : "点击筛选该主题剧集")
            : "请在右侧列表选择具体细分主题",
        });

        const isDimmed = activeTheme && sl.clickable && activeTheme !== sl.theme;
        const cls = "m10-donut-slice" + (isDimmed ? " dimmed" : "");
        const actionAttr = sl.clickable
          ? 'data-action="filter-theme" data-theme="' + escHtml(sl.theme) + '"'
          : "";
        const centerAttrs =
          'data-donut-top="' + escHtml(fmtNum(sl.sharePct, 1) + "%") + '" ' +
          'data-donut-sub="' + escHtml(truncateLabel(sl.theme, 10)) + '"';

        const fraction = sl.count / totalCount;
        if (donutItems.length === 1 || fraction >= 0.999) {
          const midR = (rOuter + rInner) / 2;
          slicesSvg +=
            '<circle class="' + cls + '" cx="' + cx + '" cy="' + cy + '" r="' + midR + '" fill="none" stroke="' + sl.color + '" stroke-width="' + (rOuter - rInner) + '" ' + actionAttr + " " + centerAttrs + ' data-tt="' + ttKey + '" />';
        } else {
          const sweep = fraction * Math.PI * 2;
          const endAngle = startAngle + sweep;
          const d = describeDonutArc(cx, cy, rOuter, rInner, startAngle, endAngle);
          slicesSvg +=
            '<path class="' + cls + '" d="' + d + '" fill="' + sl.color + '" stroke="var(--m10-card)" stroke-width="2" ' + actionAttr + " " + centerAttrs + ' data-tt="' + ttKey + '" />';
          startAngle = endAngle;
        }
      });

      const activeObj = activeTheme ? list.find((x) => x.theme === activeTheme) : null;
      const centerTop = activeObj ? (fmtNum(activeObj.sharePct, 1) + "%") : String(totalCount);
      const centerSub = activeObj ? truncateLabel(activeObj.theme, 10) : (list.length + " 类题材");

      // Right side: Horizontal TOP bar list
      const rowsHtml = list.map((item, idx) => {
        const color = CHART_PALETTE[idx % CHART_PALETTE.length];
        const isActive = activeTheme && activeTheme === item.theme;
        const heatPct = Math.max(8, Math.min(100, numVal(item.avgHeat, 0)));
        const ttKey = "theme_row_" + idx;
        m10State.tooltipMap.set(ttKey, {
          title: "🔥 " + String(item.theme || ""),
          rows: [
            ["上榜数量", numVal(item.count, 0) + " 部 (" + fmtNum(item.sharePct, 1) + "%)"],
            ["平均热度", fmtNum(item.avgHeat, 1)],
            ["平均集数", fmtNum(item.avgEpisodes, 1) + " 集"],
            ["平均单集时长", fmtNum(item.avgEpisodeSec, 0) + " 秒"],
            ["整剧均长", fmtNum(item.avgTotalMin, 1) + " 分钟"],
            ["主力平台", String(item.topPlatform || "-")],
          ],
          foot: isActive ? "点击取消该主题筛选" : "点击筛选该主题剧集",
        });

        return `
          <div class="m10-theme-row${isActive ? " active" : ""}" data-action="filter-theme" data-theme="${escHtml(item.theme)}" data-tt="${ttKey}">
            <div class="m10-theme-row-name">
              <span class="m10-theme-dot" style="background:${color};"></span>
              <span class="m10-theme-name-txt" title="${escHtml(item.theme)}">${escHtml(item.theme)}</span>
            </div>
            <div class="m10-theme-bar-track" title="平均热度 ${escHtml(fmtNum(item.avgHeat, 1))}">
              <div class="m10-theme-bar-fill" style="width:${heatPct.toFixed(1)}%;background:${color};"></div>
            </div>
            <div class="m10-theme-stat m10-num">${escHtml(numVal(item.count, 0))}部</div>
          </div>
        `;
      }).join("");

      bodyHtml = `
        <div class="m10-theme-split">
          <div class="m10-donut-wrap">
            <svg width="196" height="196" viewBox="0 0 200 200" role="img" aria-label="海外爆款主题占比环图">
              ${slicesSvg}
              <text data-slot="donut-center-top" data-default="${escHtml(centerTop)}" x="100" y="96" text-anchor="middle" fill="var(--m10-text)" font-size="22" font-weight="800" font-family="var(--m10-mono)">${escHtml(centerTop)}</text>
              <text data-slot="donut-center-sub" data-default="${escHtml(centerSub)}" x="100" y="116" text-anchor="middle" fill="var(--m10-muted)" font-size="11" font-weight="700">${escHtml(centerSub)}</text>
            </svg>
          </div>
          <div class="m10-theme-list">${rowsHtml}</div>
        </div>
      `;
    }

    return `
      <article class="m10-chart-card">
        <div class="m10-chart-header">
          <div>
            <h3 class="m10-chart-title">🔥 海外爆款主题占比 & 热度 TOP 榜</h3>
            <div class="m10-chart-subtitle">环形分布占比 + 赛道热度条形榜</div>
          </div>
          <div class="m10-chart-tools">
            ${activeTheme
              ? '<button type="button" class="m10-btn m10-btn-xs" data-action="remove-chip" data-chip="theme">已选: ' + escHtml(truncateLabel(activeTheme, 12)) + " ✕</button>"
              : '<span class="m10-chart-hint">点击扇区/条目筛选主题</span>'}
          </div>
        </div>
        <div class="m10-chart-body">${bodyHtml}</div>
      </article>
    `;
  }

  // Chart 3: Episode / Single-Ep Duration / Total Duration Histogram + Heat Line
  function renderBucketHistogramCard(analytics) {
    const tab = m10State.bucketTab;
    let buckets = [];
    let unitHint = "";
    let clickableMode = "";

    if (tab === "duration") {
      buckets = Array.isArray(analytics.durationBuckets) ? analytics.durationBuckets : [];
      unitHint = "单集平均时长分段分布（点击柱条可下钻）";
      clickableMode = "duration";
    } else if (tab === "totalDuration") {
      buckets = Array.isArray(analytics.totalDurationBuckets) ? analytics.totalDurationBuckets : [];
      unitHint = "整剧累计总时长分段与热度对比";
      clickableMode = "";
    } else {
      buckets = Array.isArray(analytics.episodeBuckets) ? analytics.episodeBuckets : [];
      unitHint = "总集数区间分布 + 平均热度折线（点击柱条可下钻）";
      clickableMode = "episodes";
    }

    let bodyHtml = "";
    if (!buckets.length) {
      bodyHtml = '<div class="m10-empty-state"><div class="m10-empty-icon">📊</div><div>暂无分段统计数据</div></div>';
    } else {
      const W = 600;
      const H = 266;
      const padL = 42;
      const padR = 44;
      const padT = 30;
      const padB = 44;
      const plotW = W - padL - padR;
      const plotH = H - padT - padB;

      const maxRaw = Math.max(1, ...buckets.map((b) => numVal(b.count, 0)));
      const maxCount = computeNiceMax(maxRaw);

      const validHeats = buckets.filter((b) => numVal(b.count, 0) > 0 && numVal(b.avgHeat, 0) > 0).map((b) => numVal(b.avgHeat, 0));
      const minH = validHeats.length ? Math.min(...validHeats) : 65;
      const maxH = validHeats.length ? Math.max(...validHeats) : 100;
      let heatMin = Math.max(0, Math.floor((minH - 8) / 5) * 5);
      let heatMax = Math.min(100, Math.ceil((maxH + 4) / 5) * 5);
      if (heatMax - heatMin < 10) {
        heatMin = Math.max(0, heatMax - 15);
        if (heatMax - heatMin < 10) heatMax = Math.min(100, heatMin + 15);
      }

      const stepX = plotW / buckets.length;
      const barW = Math.min(54, Math.max(20, stepX * 0.48));

      let gridSvg = "";
      for (let i = 0; i <= 4; i++) {
        const ratio = i / 4;
        const y = padT + plotH * (1 - ratio);
        const leftVal = Math.round(maxCount * ratio);
        const rightVal = Math.round(heatMin + (heatMax - heatMin) * ratio);
        gridSvg +=
          '<line x1="' + padL + '" y1="' + y.toFixed(1) + '" x2="' + (W - padR) + '" y2="' + y.toFixed(1) + '" stroke="var(--m10-grid-line)" stroke-dasharray="' + (i === 0 ? "none" : "3 4") + '" />' +
          '<text x="' + (padL - 7) + '" y="' + (y + 4).toFixed(1) + '" text-anchor="end" fill="var(--m10-muted)" font-size="10.5" font-family="var(--m10-mono)">' + leftVal + "</text>" +
          '<text x="' + (W - padR + 7) + '" y="' + (y + 4).toFixed(1) + '" text-anchor="start" fill="var(--m10-heat-color)" font-size="10" font-family="var(--m10-mono)">' + rightVal + "</text>";
      }

      const gradId = "m10BucketBarGrad";
      const barColorTop = tab === "episodes" ? "#3b82f6" : (tab === "duration" ? "#10b981" : "#8b5cf6");
      const barColorBot = tab === "episodes" ? "#6366f1" : (tab === "duration" ? "#14b8a6" : "#ec4899");

      let barsSvg = "";
      const pts = [];

      buckets.forEach((b, idx) => {
        const count = numVal(b.count, 0);
        const heat = numVal(b.avgHeat, 0);
        const sharePct = numVal(b.sharePct, 0);
        const cx = padL + stepX * idx + stepX / 2;
        const bx = cx - barW / 2;
        const bh = count > 0 ? Math.max(4, (count / maxCount) * plotH) : 2;
        const by = padT + plotH - bh;

        const ttKey = "bucket_" + tab + "_" + idx;
        const ttRows = [
          ["命中剧集", count + " 部 (" + fmtNum(sharePct, 1) + "%)"],
          ["平均热度", count > 0 ? fmtNum(heat, 1) : "暂无"],
        ];
        if (tab === "episodes" && b.avgPaywall !== undefined) {
          ttRows.push(["平均付费卡点", count > 0 ? ("第 " + fmtNum(b.avgPaywall, 1) + " 集") : "暂无"]);
        }

        const bucketMin = numVal(b.min, 0);
        const bucketMax = numVal(b.max, 0);
        const filterMinStr = bucketMin > 0 ? String(bucketMin) : "";
        const filterMaxStr = (bucketMax > 0 && bucketMax < 9999) ? String(bucketMax) : "";

        let isSelected = false;
        if (clickableMode === "episodes") {
          isSelected = (m10State.filters.minEpisodes !== "" || m10State.filters.maxEpisodes !== "") &&
            String(m10State.filters.minEpisodes) === filterMinStr &&
            String(m10State.filters.maxEpisodes) === filterMaxStr;
        } else if (clickableMode === "duration") {
          isSelected = (m10State.filters.minEpSec !== "" || m10State.filters.maxEpSec !== "") &&
            String(m10State.filters.minEpSec) === filterMinStr &&
            String(m10State.filters.maxEpSec) === filterMaxStr;
        }

        m10State.tooltipMap.set(ttKey, {
          title: "📊 区间：" + String(b.label || ""),
          rows: ttRows,
          foot: clickableMode
            ? (isSelected ? "点击取消该区间筛选" : "点击按此区间下钻筛选")
            : "整剧总时长结构参考",
        });

        const actionAttrs = clickableMode
          ? 'data-action="filter-bucket" data-kind="' + clickableMode + '" data-min="' + escHtml(filterMinStr) + '" data-max="' + escHtml(filterMaxStr) + '"'
          : "";

        barsSvg +=
          '<g class="m10-svg-bar-group' + (isSelected ? " selected" : "") + '" ' + actionAttrs + ' data-tt="' + ttKey + '" style="cursor:' + (clickableMode ? "pointer" : "default") + ';">' +
          '<rect x="' + (padL + stepX * idx + 2).toFixed(1) + '" y="' + padT + '" width="' + Math.max(10, stepX - 4).toFixed(1) + '" height="' + (plotH + padB - 6) + '" fill="transparent" />' +
          '<rect class="m10-svg-bar-rect" x="' + bx.toFixed(1) + '" y="' + by.toFixed(1) + '" width="' + barW.toFixed(1) + '" height="' + bh.toFixed(1) + '" rx="6" fill="' + (count > 0 ? "url(#" + gradId + ")" : "var(--m10-border)") + '" opacity="' + (count > 0 ? "0.95" : "0.45") + '" />' +
          '<text x="' + cx.toFixed(1) + '" y="' + Math.max(padT + 11, by - 6).toFixed(1) + '" text-anchor="middle" fill="var(--m10-text)" font-size="10.5" font-weight="800" font-family="var(--m10-mono)">' + count + (count > 0 ? " (" + fmtNum(sharePct, 0) + "%)" : "") + "</text>" +
          '<text x="' + cx.toFixed(1) + '" y="' + (H - padB + 20) + '" text-anchor="middle" fill="var(--m10-text)" font-size="11" font-weight="700">' + escHtml(b.label) + "</text>" +
          "</g>";

        if (count > 0 && heat > 0) {
          const hy = padT + plotH * (1 - (heat - heatMin) / (heatMax - heatMin));
          pts.push({ x: cx, y: hy, heat: heat, ttKey: ttKey, barTop: by });
        }
      });

      let lineSvg = "";
      if (pts.length >= 2) {
        const dLine = pts.map((pt, i) => (i === 0 ? "M" : "L") + pt.x.toFixed(1) + " " + pt.y.toFixed(1)).join(" ");
        lineSvg += '<path d="' + dLine + '" fill="none" stroke="var(--m10-heat-color)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" style="pointer-events:none;" />';
      }
      pts.forEach((pt) => {
        const ly = Math.abs(pt.y - pt.barTop) < 18 ? (pt.y - 16) : (pt.y - 10);
        lineSvg +=
          '<g data-tt="' + pt.ttKey + '" style="pointer-events:none;">' +
          '<circle cx="' + pt.x.toFixed(1) + '" cy="' + pt.y.toFixed(1) + '" r="4.8" fill="var(--m10-card)" stroke="var(--m10-heat-color)" stroke-width="2.6" />' +
          '<text x="' + pt.x.toFixed(1) + '" y="' + Math.max(13, ly).toFixed(1) + '" text-anchor="middle" fill="var(--m10-heat-color)" font-size="10" font-weight="800" font-family="var(--m10-mono)">' + fmtNum(pt.heat, 1) + "</text>" +
          "</g>";
      });

      bodyHtml = `
        <svg class="m10-svg-chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="集数与时长结构直方图">
          <defs>
            <linearGradient id="${gradId}" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="${barColorTop}" stop-opacity="0.95" />
              <stop offset="100%" stop-color="${barColorBot}" stop-opacity="0.62" />
            </linearGradient>
          </defs>
          ${gridSvg}
          <text x="${padL}" y="15" fill="var(--m10-muted)" font-size="10" font-weight="700">剧集数 (部)</text>
          <text x="${W - padR}" y="15" text-anchor="end" fill="var(--m10-heat-color)" font-size="10" font-weight="700">平均热度</text>
          ${barsSvg}
          ${lineSvg}
        </svg>
        <div class="m10-chart-legend">
          <span class="m10-legend-item"><i class="m10-legend-swatch" style="background:${barColorTop};"></i>区间剧集数（左轴）</span>
          <span class="m10-legend-item"><i class="m10-legend-dot"></i>区间平均热度（右轴）</span>
        </div>
      `;
    }

    return `
      <article class="m10-chart-card">
        <div class="m10-chart-header">
          <div>
            <h3 class="m10-chart-title">📏 集数与时长结构直方图</h3>
            <div class="m10-chart-subtitle">${escHtml(unitHint)}</div>
          </div>
          <div class="m10-chart-tools">
            <div class="m10-seg-tabs" role="tablist">
              <button type="button" class="m10-seg-tab${tab === "episodes" ? " active" : ""}" data-action="bucket-tab" data-tab="episodes">集数区间</button>
              <button type="button" class="m10-seg-tab${tab === "duration" ? " active" : ""}" data-action="bucket-tab" data-tab="duration">单集时长</button>
              <button type="button" class="m10-seg-tab${tab === "totalDuration" ? " active" : ""}" data-action="bucket-tab" data-tab="totalDuration">整剧总时长</button>
            </div>
          </div>
        </div>
        <div class="m10-chart-body">${bodyHtml}</div>
      </article>
    `;
  }

  // Chart 4: Platform x Theme Cross Heatmap Matrix
  function renderHeatmapCard(matrix) {
    const platforms = Array.isArray(matrix && matrix.platforms) ? matrix.platforms : [];
    const themes = Array.isArray(matrix && matrix.themes) ? matrix.themes : [];
    const cells = Array.isArray(matrix && matrix.cells) ? matrix.cells : [];

    let bodyHtml = "";
    if (!platforms.length || !themes.length) {
      bodyHtml = '<div class="m10-empty-state"><div class="m10-empty-icon">🧩</div><div>当前筛选下暂无交叉热力数据</div></div>';
    } else {
      const cellMap = new Map();
      let maxCount = 1;
      for (const c of cells) {
        const cnt = numVal(c.count, 0);
        if (cnt > maxCount) maxCount = cnt;
        cellMap.set(String(c.platform) + "\u0001" + String(c.theme), c);
      }

      const activePlatform = m10State.filters.platform;
      const activeTheme = m10State.filters.theme;

      const headCols = platforms
        .map((p) => '<th title="' + escHtml(p) + '">' + escHtml(truncateLabel(p, 10)) + "</th>")
        .join("");

      const bodyRows = themes
        .map((th, rIdx) => {
          const tds = platforms
            .map((pl, cIdx) => {
              const cell = cellMap.get(String(pl) + "\u0001" + String(th));
              const cnt = cell ? numVal(cell.count, 0) : 0;
              if (!cell || cnt <= 0) {
                return '<td class="m10-hm-cell lv-0">·</td>';
              }
              let lv = Math.max(1, Math.min(5, Math.ceil((cnt / maxCount) * 5)));
              if (maxCount === 1) {
                const h = numVal(cell.avgHeat, 0);
                lv = h >= 94 ? 4 : (h >= 88 ? 3 : 2);
              }
              const isSelected = activePlatform === pl && activeTheme === th;
              const ttKey = "hm_" + rIdx + "_" + cIdx;
              m10State.tooltipMap.set(ttKey, {
                title: "🧩 " + String(pl) + " × " + String(th),
                rows: [
                  ["上榜剧集", cnt + " 部"],
                  ["平均热度", fmtNum(cell.avgHeat, 1)],
                  ["平均集数", fmtNum(cell.avgEpisodes, 1) + " 集"],
                  ["平均单集时长", fmtNum(cell.avgEpisodeSec, 1) + " 秒"],
                ],
                foot: isSelected ? "点击解除「平台 + 主题」交叉下钻" : "点击下钻筛选该「平台 + 主题」剧目",
              });

              return (
                '<td class="m10-hm-cell has-data lv-' + lv + (isSelected ? " selected" : "") + '" ' +
                'data-action="filter-matrix" data-platform="' + escHtml(pl) + '" data-theme="' + escHtml(th) + '" data-tt="' + ttKey + '">' +
                '<span class="m10-hm-count m10-num">' + escHtml(cnt) + "</span>" +
                '<span class="m10-hm-heat m10-num">' + escHtml(Math.round(numVal(cell.avgHeat, 0))) + "🔥</span>" +
                "</td>"
              );
            })
            .join("");

          return (
            "<tr>" +
            '<td class="m10-hm-row-label" title="' + escHtml(th) + '">' + escHtml(truncateLabel(th, 14)) + "</td>" +
            tds +
            "</tr>"
          );
        })
        .join("");

      bodyHtml = `
        <div class="m10-heatmap-wrap">
          <table class="m10-heatmap-table">
            <thead>
              <tr>
                <th class="m10-hm-corner">主题 \\ 平台</th>
                ${headCols}
              </tr>
            </thead>
            <tbody>${bodyRows}</tbody>
          </table>
        </div>
      `;
    }

    return `
      <article class="m10-chart-card">
        <div class="m10-chart-header">
          <div>
            <h3 class="m10-chart-title">🧩 平台 × 主题 交叉热力矩阵</h3>
            <div class="m10-chart-subtitle">色块深浅映射上榜部数与热度，点击单元格双向交叉下钻</div>
          </div>
          <div class="m10-chart-tools">
            <span class="m10-hm-scale" title="热力密度图例：低到高">
              <span>低</span>
              <i class="m10-hm-scale-box" style="background:var(--m10-hm-1);"></i>
              <i class="m10-hm-scale-box" style="background:var(--m10-hm-2);"></i>
              <i class="m10-hm-scale-box" style="background:var(--m10-hm-3);"></i>
              <i class="m10-hm-scale-box" style="background:var(--m10-hm-4);"></i>
              <i class="m10-hm-scale-box" style="background:var(--m10-hm-5);"></i>
              <span>高</span>
            </span>
          </div>
        </div>
        <div class="m10-chart-body">${bodyHtml}</div>
      </article>
    `;
  }

  function computeNiceMax(val) {
    if (val <= 4) return 4;
    if (val <= 8) return 8;
    if (val <= 12) return 12;
    const step = Math.pow(10, Math.floor(Math.log10(val)));
    const norm = val / step;
    let nice = 10;
    if (norm <= 1.2) nice = 1.2;
    else if (norm <= 1.6) nice = 1.6;
    else if (norm <= 2) nice = 2;
    else if (norm <= 2.5) nice = 2.5;
    else if (norm <= 3) nice = 3;
    else if (norm <= 4) nice = 4;
    else if (norm <= 5) nice = 5;
    else if (norm <= 6) nice = 6;
    else if (norm <= 8) nice = 8;
    return Math.ceil(nice * step);
  }

  function describeDonutArc(cx, cy, rOuter, rInner, startAngle, endAngle) {
    const largeArc = endAngle - startAngle > Math.PI ? 1 : 0;
    const x1 = cx + rOuter * Math.cos(startAngle);
    const y1 = cy + rOuter * Math.sin(startAngle);
    const x2 = cx + rOuter * Math.cos(endAngle);
    const y2 = cy + rOuter * Math.sin(endAngle);
    const x3 = cx + rInner * Math.cos(endAngle);
    const y3 = cy + rInner * Math.sin(endAngle);
    const x4 = cx + rInner * Math.cos(startAngle);
    const y4 = cy + rInner * Math.sin(startAngle);
    return [
      "M", x1.toFixed(2), y1.toFixed(2),
      "A", rOuter, rOuter, 0, largeArc, 1, x2.toFixed(2), y2.toFixed(2),
      "L", x3.toFixed(2), y3.toFixed(2),
      "A", rInner, rInner, 0, largeArc, 0, x4.toFixed(2), y4.toFixed(2),
      "Z",
    ].join(" ");
  }

  // --------------------------------------------------------------------------
  // 5. Auto Insights Strategy Deck
  // --------------------------------------------------------------------------
  function renderInsightsDeck() {
    const slot = m10State.rootEl.querySelector('[data-slot="insights-section"]');
    if (!slot) return;
    const insights = (m10State.analytics && Array.isArray(m10State.analytics.insights))
      ? m10State.analytics.insights
      : [];

    const catMeta = {
      platform: { icon: "🛰️", label: "平台格局", cls: "cat-platform" },
      episodes: { icon: "🎞️", label: "黄金集数", cls: "cat-episodes" },
      duration: { icon: "⏱️", label: "时长节奏", cls: "cat-duration" },
      theme: { icon: "🔥", label: "题材选品", cls: "cat-theme" },
    };

    const cardsHtml = insights.length
      ? insights.map((ins) => {
          const catKey = String(ins.category || "").toLowerCase();
          const meta = catMeta[catKey] || { icon: "💡", label: "立项策略", cls: "" };
          return `
            <article class="m10-insight-card ${meta.cls}">
              <div class="m10-insight-top">
                <span class="m10-insight-cat">${meta.icon} ${escHtml(meta.label)}</span>
                ${ins.metricBadge ? '<span class="m10-insight-badge m10-num">' + escHtml(ins.metricBadge) + "</span>" : ""}
              </div>
              <div class="m10-insight-title">${escHtml(ins.title || "数据洞察")}</div>
              <div class="m10-insight-detail">${escHtml(ins.detail || "")}</div>
            </article>
          `;
        }).join("")
      : `<div class="m10-chart-card" style="padding:18px;text-align:center;color:var(--m10-muted);font-size:12.5px;">
           💡 当前筛选条件下暂无足够样本生成自动立项洞察，可放宽筛选条件或录入更多上榜剧数据。
         </div>`;

    slot.innerHTML = `
      <div class="m10-section-head">
        <h3 class="m10-section-title">🧭 自动选品与立项策略洞察</h3>
        <span class="m10-chart-hint">基于当前筛选维度实时演算</span>
      </div>
      <div class="m10-insights-grid">${cardsHtml}</div>
    `;
  }

  // --------------------------------------------------------------------------
  // 6. Interactive Ranking Detail Table
  // --------------------------------------------------------------------------
  function renderDetailTable() {
    const slot = m10State.rootEl.querySelector('[data-slot="table-card"]');
    if (!slot) return;
    const items = m10State.items || [];
    const sortBy = m10State.sortBy;
    const sortDir = m10State.sortDir;

    function thSortable(field, label) {
      const isSorted = sortBy === field;
      const arrow = isSorted ? (sortDir === "asc" ? "▲" : "▼") : "⇅";
      return (
        '<th class="sortable' + (isSorted ? " sorted" : "") + '" data-action="sort-col" data-sort="' + escHtml(field) + '" title="点击按' + escHtml(label) + '排序">' +
        escHtml(label) +
        '<span class="m10-sort-indicator">' + arrow + "</span>" +
        "</th>"
      );
    }

    let tableBody = "";
    if (!items.length) {
      const hasFilter = countActiveFilters() > 0;
      tableBody = `
        <div class="m10-empty-state">
          <div class="m10-empty-icon">🎬</div>
          <div class="m10-empty-title">${hasFilter ? "没有匹配当前筛选条件的上榜剧目" : "榜单数据为空"}</div>
          <div>${hasFilter ? "可尝试清空部分筛选条件，或直接录入新的海外上榜剧" : "点击下方按钮录入剧目、批量导入 CSV/JSON 或恢复默认精选样本"}</div>
          <div style="display:flex;gap:8px;margin-top:6px;">
            ${hasFilter
              ? '<button type="button" class="m10-btn m10-btn-primary" data-action="clear-all-filters">清空全部筛选</button>'
              : '<button type="button" class="m10-btn m10-btn-primary" data-action="open-add">＋ 录入首部上榜剧</button>'}
            <button type="button" class="m10-btn" data-action="open-import">📥 批量导入</button>
          </div>
        </div>
      `;
    } else {
      const rowsHtml = items.map((item) => {
        const rank = numVal(item.rank, 0);
        const rankCls = rank === 1 ? " rank-1" : (rank === 2 ? " rank-2" : (rank === 3 ? " rank-3" : ""));
        const rankText = rank === 1 ? "🥇 1" : (rank === 2 ? "🥈 2" : (rank === 3 ? "🥉 3" : ("#" + (rank || "-"))));

        const platColor = getPlatformColor(item.platform);
        const platBg = hexToRgba(platColor, 0.13);
        const platBorder = hexToRgba(platColor, 0.36);

        const heat = numVal(item.heatScore, 0);
        const heatPct = Math.max(4, Math.min(100, heat));
        const eps = numVal(item.episodes, 0);
        const paywall = numVal(item.paywallEpisode, 0);
        const epSec = numVal(item.avgEpisodeSec, 0);
        const totalMin = numVal(item.totalDurationMin, (eps * epSec) / 60);
        const subTags = normalizeSubThemes(item.subThemes).slice(0, 3);

        return `
          <tr>
            <td><span class="m10-rank-badge m10-num${rankCls}">${escHtml(rankText)}</span></td>
            <td class="m10-title-cell">
              <div class="m10-drama-title" title="${escHtml(item.notes || item.title)}">${escHtml(item.title || "未命名剧目")}</div>
              ${item.originalTitle ? '<div class="m10-drama-orig" title="' + escHtml(item.originalTitle) + '">' + escHtml(item.originalTitle) + "</div>" : ""}
              ${subTags.length
                ? '<div class="m10-drama-subtags">' + subTags.map((t) => '<span class="m10-mini-tag">' + escHtml(t) + "</span>").join("") + "</div>"
                : ""}
            </td>
            <td>
              <button type="button" class="m10-platform-badge"
                style="background:${platBg};color:${platColor};border-color:${platBorder};"
                data-action="filter-platform" data-platform="${escHtml(item.platform)}" title="点击按该平台筛选">
                <span class="m10-platform-dot" style="background:${platColor};"></span>
                ${escHtml(item.platform || "-")}
              </button>
            </td>
            <td>
              <button type="button" class="m10-theme-pill"
                data-action="filter-theme" data-theme="${escHtml(item.theme)}" title="点击按该主题筛选">
                ${escHtml(item.theme || "-")}
              </button>
            </td>
            <td>
              <div>${escHtml(item.region || "-")}</div>
              <div class="m10-sub-meta">${escHtml(item.language || "-")}</div>
            </td>
            <td class="m10-heat-cell">
              <div class="m10-heat-val m10-num">🔥 ${escHtml(fmtNum(heat, 1))}</div>
              <div class="m10-heat-bar"><i style="width:${heatPct.toFixed(1)}%;"></i></div>
              ${fmtViewsEst(item.viewsEst) ? '<div class="m10-sub-meta m10-num">播放 ' + escHtml(fmtViewsEst(item.viewsEst)) + "</div>" : ""}
            </td>
            <td>
              <div class="m10-num" style="font-weight:800;">${escHtml(eps)} 集</div>
              ${paywall > 0 ? '<span class="m10-paywall-chip m10-num">第 ' + escHtml(paywall) + " 集付费</span>" : '<div class="m10-sub-meta">未标注卡点</div>'}
            </td>
            <td>
              <div class="m10-num" style="font-weight:700;">${escHtml(Math.round(epSec))}s</div>
              <div class="m10-sub-meta">${escHtml(fmtSecReadable(epSec))}</div>
            </td>
            <td>
              <div class="m10-num" style="font-weight:700;">${escHtml(fmtNum(totalMin, 1))} 分</div>
              <div class="m10-sub-meta">${escHtml(fmtHoursMin(totalMin))}</div>
            </td>
            <td>
              <div class="m10-num">${escHtml(item.rankDate || "-")}</div>
              ${item.releaseDate && item.releaseDate !== item.rankDate
                ? '<div class="m10-sub-meta m10-num">上线 ' + escHtml(item.releaseDate) + "</div>"
                : ""}
            </td>
            <td>
              <div class="m10-row-actions">
                <button type="button" class="m10-btn m10-btn-xs" data-action="open-edit" data-id="${escHtml(item.id)}">编辑</button>
                <button type="button" class="m10-btn m10-btn-xs m10-btn-danger" data-action="confirm-delete" data-id="${escHtml(item.id)}">删除</button>
              </div>
            </td>
          </tr>
        `;
      }).join("");

      tableBody = `
        <div class="m10-table-scroll">
          <table class="m10-table">
            <thead>
              <tr>
                ${thSortable("rank", "排名")}
                <th>剧名 / 英文原名</th>
                <th>海外平台</th>
                <th>爆款主题</th>
                <th>地区 / 语种</th>
                ${thSortable("heatScore", "热度指数")}
                ${thSortable("episodes", "集数 / 卡点")}
                ${thSortable("avgEpisodeSec", "单集时长")}
                ${thSortable("totalDurationMin", "整剧总时长")}
                ${thSortable("rankDate", "榜单日期")}
                <th>操作</th>
              </tr>
            </thead>
            <tbody>${rowsHtml}</tbody>
          </table>
        </div>
      `;
    }

    const sortLabelMap = {
      rank: "排名",
      heatScore: "热度",
      episodes: "集数",
      avgEpisodeSec: "单集时长",
      totalDurationMin: "整剧总时长",
      rankDate: "榜单日期",
    };

    slot.innerHTML = `
      <div class="m10-table-header">
        <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">
          <h3 class="m10-section-title">📋 上榜剧集明细表</h3>
          <span class="m10-live-pill m10-num">共 ${escHtml(m10State.total)} 部</span>
        </div>
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
          <span class="m10-chart-hint">当前排序：${escHtml(sortLabelMap[sortBy] || sortBy)} (${sortDir === "asc" ? "升序 ▲" : "降序 ▼"}) · 点击列头切换</span>
        </div>
      </div>
      ${tableBody}
    `;
  }

  // --------------------------------------------------------------------------
  // Filter & Sort Actions
  // --------------------------------------------------------------------------
  function toggleSingleFilter(key, val) {
    if (!val) return;
    m10State.filters[key] = (m10State.filters[key] === val) ? "" : val;
    fetchDashboardData();
  }

  function clearAllFilters() {
    m10State.filters = {
      platform: "",
      theme: "",
      region: "",
      language: "",
      minEpisodes: "",
      maxEpisodes: "",
      minEpSec: "",
      maxEpSec: "",
      search: "",
    };
    const searchInput = m10State.rootEl && m10State.rootEl.querySelector('input[data-filter="search"]');
    if (searchInput) searchInput.value = "";
    fetchDashboardData();
  }

  function removeFilterChip(chipKey) {
    if (chipKey === "episodes") {
      m10State.filters.minEpisodes = "";
      m10State.filters.maxEpisodes = "";
    } else if (chipKey === "duration") {
      m10State.filters.minEpSec = "";
      m10State.filters.maxEpSec = "";
    } else if (chipKey === "search") {
      m10State.filters.search = "";
      const searchInput = m10State.rootEl && m10State.rootEl.querySelector('input[data-filter="search"]');
      if (searchInput) searchInput.value = "";
    } else if (Object.prototype.hasOwnProperty.call(m10State.filters, chipKey)) {
      m10State.filters[chipKey] = "";
    }
    fetchDashboardData();
  }

  function handleSortColumn(field) {
    if (!field) return;
    if (m10State.sortBy === field) {
      m10State.sortDir = m10State.sortDir === "asc" ? "desc" : "asc";
    } else {
      m10State.sortBy = field;
      m10State.sortDir = field === "rank" ? "asc" : "desc";
    }
    fetchDashboardData();
  }

  // --------------------------------------------------------------------------
  // Modals: Add/Edit Drama · Batch Import CSV/JSON · Confirm Delete/Reset
  // --------------------------------------------------------------------------
  function ensureModalRoot() {
    let root = document.getElementById("m10OverseasModalRoot");
    if (!root) {
      root = document.createElement("div");
      root.id = "m10OverseasModalRoot";
      root.className = "m10-modal-root";
      document.body.appendChild(root);
      bindModalRootEvents(root);
    }
    m10State.modalRootEl = root;
    return root;
  }

  function closeModal() {
    m10State.modal.type = "";
    m10State.modal.error = "";
    m10State.modal.submitting = false;
    if (m10State.modalRootEl) {
      m10State.modalRootEl.innerHTML = "";
    }
  }

  function openAddEditModal(item) {
    m10State.modal.type = "edit";
    m10State.modal.editingItem = item ? Object.assign({}, item) : null;
    m10State.modal.error = "";
    m10State.modal.submitting = false;
    renderModal();
  }

  function openImportModal() {
    m10State.modal.type = "import";
    m10State.modal.error = "";
    m10State.modal.submitting = false;
    m10State.modal.importResult = null;
    renderModal();
  }

  function openConfirmDeleteModal(item) {
    if (!item) return;
    m10State.modal.type = "confirm-delete";
    m10State.modal.deleteItem = item;
    m10State.modal.error = "";
    m10State.modal.submitting = false;
    renderModal();
  }

  function openConfirmResetModal() {
    m10State.modal.type = "confirm-reset";
    m10State.modal.error = "";
    m10State.modal.submitting = false;
    renderModal();
  }

  function mergeSuggestions(dynamicArr, defaultsArr) {
    const out = [];
    const seen = new Set();
    for (const v of [].concat(dynamicArr || [], defaultsArr || [])) {
      const s = String(v || "").trim();
      if (s && !seen.has(s)) {
        seen.add(s);
        out.push(s);
      }
    }
    return out;
  }

  function buildDurationPreviewText(episodes, avgSec, paywall) {
    const ep = Math.max(0, numVal(episodes, 0));
    const sec = Math.max(0, numVal(avgSec, 0));
    const pw = Math.max(0, numVal(paywall, 0));
    const totalMin = (ep * sec) / 60;
    const freeMin = (pw * sec) / 60;
    const freePct = ep > 0 && pw > 0 ? Math.min(100, (pw / ep) * 100) : 0;

    return {
      totalMin: Math.round(totalMin * 10) / 10,
      mainHtml:
        '预计整剧总时长：<strong>' + escHtml(fmtNum(totalMin, 1)) + " 分钟</strong>" +
        ' <span style="font-size:12px;color:var(--m10-muted);">（约 ' + escHtml(fmtHoursMin(totalMin)) + "）</span>",
      subText: pw > 0 && ep > 0
        ? ("免费试看约 " + fmtNum(freePct, 1) + "%（前 " + pw + " 集 · 约 " + fmtNum(freeMin, 1) + " 分钟钩子）" + (pw > ep ? " ⚠️ 卡点大于总集数" : ""))
        : "修改集数或单集秒数时自动实时重算",
    };
  }

  function renderModal() {
    const root = ensureModalRoot();
    const m = m10State.modal;
    if (!m.type) {
      root.innerHTML = "";
      return;
    }

    if (m.type === "edit") {
      const it = m.editingItem || {};
      const isEdit = Boolean(it.id);
      const opts = (m10State.analytics && m10State.analytics.filterOptions) || {};
      const platformList = mergeSuggestions(opts.platforms, DEFAULT_PLATFORM_SUGGESTIONS);
      const themeList = mergeSuggestions(opts.themes, DEFAULT_THEME_SUGGESTIONS);
      const regionList = mergeSuggestions(opts.regions, DEFAULT_REGION_SUGGESTIONS);
      const langList = mergeSuggestions(opts.languages, DEFAULT_LANGUAGE_SUGGESTIONS);

      const defaultEp = it.episodes != null ? it.episodes : 75;
      const defaultSec = it.avgEpisodeSec != null ? it.avgEpisodeSec : 90;
      const defaultPw = it.paywallEpisode != null ? it.paywallEpisode : 10;
      const preview = buildDurationPreviewText(defaultEp, defaultSec, defaultPw);

      root.innerHTML = `
        <div class="m10-modal-backdrop" data-modal-backdrop="1">
          <div class="m10-modal-card" role="dialog" aria-modal="true" aria-label="${isEdit ? "编辑上榜剧目" : "录入海外上榜剧"}">
            <div class="m10-modal-head">
              <h3>${isEdit ? "✏️ 编辑海外上榜剧目" : "＋ 录入海外上榜剧目"}</h3>
              <button type="button" class="m10-btn m10-btn-xs" data-modal-action="close">✕</button>
            </div>
            <form id="m10EditForm" class="m10-modal-body" novalidate>
              ${m.error ? '<div class="m10-form-error">⚠️ ' + escHtml(m.error) + "</div>" : ""}

              <div class="m10-form-grid">
                <div class="m10-field">
                  <label>中文/主剧名 <span class="m10-req">*</span></label>
                  <input class="m10-input" name="title" required placeholder="例如：亿万狼王的秘密新娘" value="${escHtml(it.title || "")}" />
                </div>
                <div class="m10-field">
                  <label>英文/原版剧名</label>
                  <input class="m10-input" name="originalTitle" placeholder="例如：The Alpha's Secret Bride" value="${escHtml(it.originalTitle || "")}" />
                </div>
                <div class="m10-field">
                  <label>海外平台 <span class="m10-req">*</span></label>
                  <input class="m10-input" name="platform" list="m10PlatformDatalist" required placeholder="如 ReelShort / DramaBox" value="${escHtml(it.platform || "")}" />
                  <datalist id="m10PlatformDatalist">
                    ${platformList.map((v) => '<option value="' + escHtml(v) + '"></option>').join("")}
                  </datalist>
                </div>
                <div class="m10-field">
                  <label>核心爆款主题 <span class="m10-req">*</span></label>
                  <input class="m10-input" name="theme" list="m10ThemeDatalist" required placeholder="如 狼人 Werewolf / 霸总 Billionaire CEO" value="${escHtml(it.theme || "")}" />
                  <datalist id="m10ThemeDatalist">
                    ${themeList.map((v) => '<option value="' + escHtml(v) + '"></option>').join("")}
                  </datalist>
                </div>
              </div>

              <div class="m10-form-grid-3">
                <div class="m10-field">
                  <label>榜单排名 <span class="m10-req">*</span></label>
                  <input class="m10-input m10-num" type="number" name="rank" min="1" max="9999" required value="${escHtml(it.rank != null ? it.rank : 1)}" />
                </div>
                <div class="m10-field">
                  <label>热度指数 (0-100)</label>
                  <input class="m10-input m10-num" type="number" name="heatScore" min="0" max="100" step="0.1" value="${escHtml(it.heatScore != null ? it.heatScore : 90)}" />
                </div>
                <div class="m10-field">
                  <label>预估播放量</label>
                  <input class="m10-input m10-num" name="viewsEst" placeholder="如 32.5M / 1800万" value="${escHtml(it.viewsEst || "")}" />
                </div>
                <div class="m10-field">
                  <label>总集数 (集) <span class="m10-req">*</span></label>
                  <input class="m10-input m10-num" type="number" name="episodes" min="1" max="500" required value="${escHtml(defaultEp)}" />
                </div>
                <div class="m10-field">
                  <label>单集平均时长 (秒) <span class="m10-req">*</span></label>
                  <input class="m10-input m10-num" type="number" name="avgEpisodeSec" min="10" max="3600" required value="${escHtml(defaultSec)}" />
                </div>
                <div class="m10-field">
                  <label>付费卡点 (第几集)</label>
                  <input class="m10-input m10-num" type="number" name="paywallEpisode" min="0" max="500" value="${escHtml(defaultPw)}" />
                </div>
              </div>

              <div class="m10-duration-preview" id="m10DurationPreview">
                <div class="m10-duration-preview-main" data-slot="dur-main">${preview.mainHtml}</div>
                <div class="m10-duration-preview-sub" data-slot="dur-sub">${escHtml(preview.subText)}</div>
              </div>

              <div class="m10-form-grid-3">
                <div class="m10-field">
                  <label>发行地区</label>
                  <input class="m10-input" name="region" list="m10RegionDatalist" placeholder="北美 / 欧美 / 东南亚" value="${escHtml(it.region || "北美")}" />
                  <datalist id="m10RegionDatalist">
                    ${regionList.map((v) => '<option value="' + escHtml(v) + '"></option>').join("")}
                  </datalist>
                </div>
                <div class="m10-field">
                  <label>主要语种</label>
                  <input class="m10-input" name="language" list="m10LangDatalist" placeholder="英语 / 日语 / 韩语" value="${escHtml(it.language || "英语")}" />
                  <datalist id="m10LangDatalist">
                    ${langList.map((v) => '<option value="' + escHtml(v) + '"></option>').join("")}
                  </datalist>
                </div>
                <div class="m10-field">
                  <label>细分标签（逗号分隔）</label>
                  <input class="m10-input" name="subThemes" placeholder="先婚后爱, 马甲, 强强" value="${escHtml(normalizeSubThemes(it.subThemes).join(", "))}" />
                </div>
              </div>

              <div class="m10-form-grid">
                <div class="m10-field">
                  <label>上线日期</label>
                  <input class="m10-input m10-num" type="date" name="releaseDate" value="${escHtml(it.releaseDate || todayIso())}" />
                </div>
                <div class="m10-field">
                  <label>榜单统计日期</label>
                  <input class="m10-input m10-num" type="date" name="rankDate" value="${escHtml(it.rankDate || todayIso())}" />
                </div>
                <div class="m10-field span-2">
                  <label>爆款拆解 / 选品备注</label>
                  <textarea class="m10-textarea" name="notes" placeholder="记录开篇钩子、付费转化特征、投流素材卖点或本土化亮点…">${escHtml(it.notes || "")}</textarea>
                </div>
              </div>
            </form>
            <div class="m10-modal-foot">
              <button type="button" class="m10-btn" data-modal-action="close" ${m.submitting ? "disabled" : ""}>取消</button>
              <button type="button" class="m10-btn m10-btn-primary" data-modal-action="submit-edit" ${m.submitting ? "disabled" : ""}>
                ${m.submitting ? "保存中…" : (isEdit ? "保存修改" : "确认录入榜单")}
              </button>
            </div>
          </div>
        </div>
      `;
      return;
    }

    if (m.type === "import") {
      const fmt = m.importFormat === "json" ? "json" : "csv";
      const res = m.importResult;
      const lineCount = m.importContent ? m.importContent.split(/\r?\n/).filter((l) => l.trim()).length : 0;

      let resultHtml = "";
      if (res) {
        const errs = Array.isArray(res.errors) ? res.errors : [];
        resultHtml = `
          <div class="m10-import-result">
            <div style="font-size:12.5px;font-weight:800;">📊 导入执行结果</div>
            <div class="m10-import-stats">
              <span class="m10-import-stat-pill ok m10-num">✓ 新增 ${escHtml(numVal(res.imported, 0))} 条</span>
              <span class="m10-import-stat-pill upd m10-num">↻ 更新 ${escHtml(numVal(res.updated, 0))} 条</span>
              <span class="m10-import-stat-pill skip m10-num">↷ 跳过 ${escHtml(numVal(res.skipped, 0))} 条</span>
              ${errs.length ? '<span class="m10-import-stat-pill err m10-num">✕ 报错 ' + escHtml(errs.length) + " 条</span>" : ""}
            </div>
            ${errs.length
              ? '<ul class="m10-import-errors">' + errs.map((e) => "<li>" + escHtml(e) + "</li>").join("") + "</ul>"
              : '<div style="font-size:12px;color:var(--m10-success);font-weight:600;">全部记录已成功入库并同步刷新分析大屏！</div>'}
          </div>
        `;
      }

      root.innerHTML = `
        <div class="m10-modal-backdrop" data-modal-backdrop="1">
          <div class="m10-modal-card" role="dialog" aria-modal="true" aria-label="批量导入海外剧榜单数据">
            <div class="m10-modal-head">
              <h3>📥 批量导入 CSV / JSON 榜单数据</h3>
              <button type="button" class="m10-btn m10-btn-xs" data-modal-action="close">✕</button>
            </div>
            <div class="m10-modal-body">
              ${m.error ? '<div class="m10-form-error">⚠️ ' + escHtml(m.error) + "</div>" : ""}

              <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
                <div class="m10-seg-tabs">
                  <button type="button" class="m10-seg-tab${fmt === "csv" ? " active" : ""}" data-modal-action="import-format" data-format="csv">CSV 格式</button>
                  <button type="button" class="m10-seg-tab${fmt === "json" ? " active" : ""}" data-modal-action="import-format" data-format="json">JSON 格式</button>
                </div>
                <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
                  <button type="button" class="m10-btn m10-btn-xs" data-modal-action="fill-csv-template">📋 一键填入 CSV 模板示例</button>
                  <button type="button" class="m10-btn m10-btn-xs" data-modal-action="fill-json-template">📋 填入 JSON 模板</button>
                </div>
              </div>

              <div class="m10-dropzone" id="m10ImportDropzone" data-modal-action="pick-import-file">
                <div style="font-size:24px;">📂</div>
                <div class="m10-dropzone-title">
                  ${m.importFileName
                    ? "已读取文件：" + escHtml(m.importFileName) + "（可点击重新选择或继续拖拽替换）"
                    : "点击选择或将 .csv / .json 文件拖拽到此处"}
                </div>
                <div class="m10-dropzone-sub">自动识别 UTF-8 文本与文件格式，导入前可在下方文本框直接预览与微调</div>
                <input type="file" id="m10ImportFileInput" accept=".csv,.json,.txt" style="display:none;" />
              </div>

              <div class="m10-field">
                <div style="display:flex;justify-content:space-between;align-items:center;">
                  <label>导入内容（${fmt.toUpperCase()}）</label>
                  <span style="font-size:11.5px;color:var(--m10-muted);" data-slot="import-line-count">
                    有效行数：${escHtml(lineCount)} 行
                  </span>
                </div>
                <textarea id="m10ImportTextarea" class="m10-textarea code-area"
                  placeholder="${fmt === "csv"
                    ? "请粘贴包含表头的 CSV 数据，或点击上方「一键填入 CSV 模板示例」…"
                    : "请粘贴 DramaRankEntry JSON 数组，或点击上方「填入 JSON 模板」…"}"
                >${escHtml(m.importContent)}</textarea>
              </div>

              ${resultHtml}
            </div>
            <div class="m10-modal-foot">
              <button type="button" class="m10-btn" data-modal-action="close" ${m.submitting ? "disabled" : ""}>关闭</button>
              <button type="button" class="m10-btn m10-btn-primary" data-modal-action="submit-import" ${m.submitting ? "disabled" : ""}>
                ${m.submitting ? "导入解析中…" : "立即执行导入"}
              </button>
            </div>
          </div>
        </div>
      `;
      bindDropzoneDragEvents();
      return;
    }

    if (m.type === "confirm-delete") {
      const it = m.deleteItem || {};
      root.innerHTML = `
        <div class="m10-modal-backdrop" data-modal-backdrop="1">
          <div class="m10-modal-card narrow" role="dialog" aria-modal="true" aria-label="确认删除上榜剧">
            <div class="m10-modal-head">
              <h3>🗑️ 确认删除上榜剧目</h3>
              <button type="button" class="m10-btn m10-btn-xs" data-modal-action="close">✕</button>
            </div>
            <div class="m10-modal-body">
              ${m.error ? '<div class="m10-form-error">⚠️ ' + escHtml(m.error) + "</div>" : ""}
              <div style="font-size:13.5px;line-height:1.6;">
                确定要从海外榜单中删除剧目
                <strong>「${escHtml(it.title || "")}」</strong>
                （${escHtml(it.platform || "-")} · #${escHtml(numVal(it.rank, 0))}）吗？
              </div>
              <div style="font-size:12px;color:var(--m10-muted);">删除后四维图表与统计指标将立即重新计算。</div>
            </div>
            <div class="m10-modal-foot">
              <button type="button" class="m10-btn" data-modal-action="close" ${m.submitting ? "disabled" : ""}>取消</button>
              <button type="button" class="m10-btn m10-btn-danger" data-modal-action="execute-delete" ${m.submitting ? "disabled" : ""}>
                ${m.submitting ? "删除中…" : "确认删除"}
              </button>
            </div>
          </div>
        </div>
      `;
      return;
    }

    if (m.type === "confirm-reset") {
      root.innerHTML = `
        <div class="m10-modal-backdrop" data-modal-backdrop="1">
          <div class="m10-modal-card narrow" role="dialog" aria-modal="true" aria-label="确认重置样本数据集">
            <div class="m10-modal-head">
              <h3>↺ 重置默认精选海外榜单样本</h3>
              <button type="button" class="m10-btn m10-btn-xs" data-modal-action="close">✕</button>
            </div>
            <div class="m10-modal-body">
              ${m.error ? '<div class="m10-form-error">⚠️ ' + escHtml(m.error) + "</div>" : ""}
              <div style="font-size:13.5px;line-height:1.6;">
                此操作将恢复系统内置的精选海外短剧榜单演示数据集，并清空当前的自定义新增/修改记录。是否继续？
              </div>
            </div>
            <div class="m10-modal-foot">
              <button type="button" class="m10-btn" data-modal-action="close" ${m.submitting ? "disabled" : ""}>取消</button>
              <button type="button" class="m10-btn m10-btn-primary" data-modal-action="execute-reset" ${m.submitting ? "disabled" : ""}>
                ${m.submitting ? "重置中…" : "确认重置样本"}
              </button>
            </div>
          </div>
        </div>
      `;
    }
  }

  function bindDropzoneDragEvents() {
    const dz = document.getElementById("m10ImportDropzone");
    if (!dz) return;
    dz.addEventListener("dragover", (e) => {
      e.preventDefault();
      dz.classList.add("dragover");
    });
    dz.addEventListener("dragleave", () => {
      dz.classList.remove("dragover");
    });
    dz.addEventListener("drop", (e) => {
      e.preventDefault();
      dz.classList.remove("dragover");
      const file = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
      if (file) readImportFile(file);
    });
  }

  function readImportFile(file) {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = String(reader.result || "");
      m10State.modal.importContent = text;
      m10State.modal.importFileName = file.name || "已上传文件";
      m10State.modal.importResult = null;
      m10State.modal.error = "";
      const lowerName = (file.name || "").toLowerCase();
      const trimmed = text.trim();
      if (lowerName.endsWith(".json") || trimmed.startsWith("[") || trimmed.startsWith("{")) {
        m10State.modal.importFormat = "json";
      } else {
        m10State.modal.importFormat = "csv";
      }
      renderModal();
    };
    reader.onerror = () => {
      m10State.modal.error = "读取本地文件失败，请确认文件为 UTF-8 编码的 CSV 或 JSON";
      renderModal();
    };
    reader.readAsText(file, "utf-8");
  }

  async function submitEditForm() {
    const form = document.getElementById("m10EditForm");
    if (!form) return;
    const fd = new FormData(form);
    const title = String(fd.get("title") || "").trim();
    const originalTitle = String(fd.get("originalTitle") || "").trim();
    const platform = String(fd.get("platform") || "").trim();
    const theme = String(fd.get("theme") || "").trim();
    const region = String(fd.get("region") || "").trim();
    const language = String(fd.get("language") || "").trim();
    const viewsEst = String(fd.get("viewsEst") || "").trim();
    const releaseDate = String(fd.get("releaseDate") || "").trim();
    const rankDate = String(fd.get("rankDate") || "").trim();
    const notes = String(fd.get("notes") || "").trim();
    const subThemes = normalizeSubThemes(String(fd.get("subThemes") || ""));

    const rank = parseInt(String(fd.get("rank") || "0"), 10);
    const heatScore = parseFloat(String(fd.get("heatScore") || "0"));
    const episodes = parseInt(String(fd.get("episodes") || "0"), 10);
    const avgEpisodeSec = parseInt(String(fd.get("avgEpisodeSec") || "0"), 10);
    const paywallEpisode = parseInt(String(fd.get("paywallEpisode") || "0"), 10);

    const draft = {
      id: (m10State.modal.editingItem && m10State.modal.editingItem.id) ? String(m10State.modal.editingItem.id) : "",
      title,
      originalTitle,
      platform,
      region,
      language,
      rank: Number.isFinite(rank) ? rank : fd.get("rank"),
      heatScore: Number.isFinite(heatScore) ? heatScore : fd.get("heatScore"),
      viewsEst,
      episodes: Number.isFinite(episodes) ? episodes : fd.get("episodes"),
      paywallEpisode: Number.isFinite(paywallEpisode) ? paywallEpisode : fd.get("paywallEpisode"),
      avgEpisodeSec: Number.isFinite(avgEpisodeSec) ? avgEpisodeSec : fd.get("avgEpisodeSec"),
      theme,
      subThemes,
      releaseDate,
      rankDate: rankDate || todayIso(),
      notes,
    };

    function failValidation(msg) {
      m10State.modal.editingItem = Object.assign({}, m10State.modal.editingItem || {}, draft);
      m10State.modal.error = msg;
      renderModal();
    }

    if (!title) return failValidation("请填写剧名");
    if (!platform) return failValidation("请填写或选择海外平台");
    if (!theme) return failValidation("请填写或选择核心爆款主题");
    if (!Number.isFinite(rank) || rank < 1) return failValidation("榜单排名必须为大于等于 1 的整数");
    if (!Number.isFinite(heatScore) || heatScore < 0 || heatScore > 100) return failValidation("热度指数需在 0 至 100 之间");
    if (!Number.isFinite(episodes) || episodes < 1 || episodes > 500) return failValidation("总集数必须为 1 至 500 之间的整数");
    if (!Number.isFinite(avgEpisodeSec) || avgEpisodeSec < 10 || avgEpisodeSec > 3600) return failValidation("单集平均时长必须在 10 至 3600 秒之间");
    if (!Number.isFinite(paywallEpisode) || paywallEpisode < 0 || paywallEpisode > episodes) return failValidation("付费卡点集数必须在 0 至总集数之间");

    const totalDurationMin = Math.round(((episodes * avgEpisodeSec) / 60) * 10) / 10;
    const payload = Object.assign({}, draft, {
      rank,
      heatScore,
      episodes,
      paywallEpisode,
      avgEpisodeSec,
      totalDurationMin,
    });

    m10State.modal.submitting = true;
    m10State.modal.error = "";
    renderModal();

    try {
      await m10Request(API_PREFIX + "/items", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      const isEdit = Boolean(payload.id);
      closeModal();
      notifyToast(isEdit ? ("✅ 已更新上榜剧目「" + title + "」") : ("✅ 已成功录入上榜剧目「" + title + "」"));
      await fetchDashboardData();
    } catch (err) {
      m10State.modal.submitting = false;
      m10State.modal.error = (err && err.message) ? err.message : "保存失败";
      // Preserve entered fields in editingItem so user doesn't lose input on error
      m10State.modal.editingItem = Object.assign({}, m10State.modal.editingItem || {}, payload);
      renderModal();
    }
  }

  async function submitImportPayload() {
    const content = String(m10State.modal.importContent || "").trim();
    const format = m10State.modal.importFormat === "json" ? "json" : "csv";
    if (!content) {
      m10State.modal.error = "请先上传文件、粘贴数据，或点击「一键填入 CSV 模板示例」";
      renderModal();
      return;
    }
    if (format === "json") {
      try {
        JSON.parse(content);
      } catch (e) {
        m10State.modal.error = "JSON 格式语法无效：" + (e && e.message ? e.message : "请检查括号与引号");
        renderModal();
        return;
      }
    }

    m10State.modal.submitting = true;
    m10State.modal.error = "";
    renderModal();

    try {
      const res = await m10Request(API_PREFIX + "/import", {
        method: "POST",
        body: JSON.stringify({ format, content }),
      });
      m10State.modal.submitting = false;
      m10State.modal.importResult = res || { imported: 0, updated: 0, skipped: 0, errors: [] };
      renderModal();
      notifyToast(
        "📥 导入完成：新增 " + numVal(res && res.imported, 0) +
        " 条，更新 " + numVal(res && res.updated, 0) + " 条"
      );
      await fetchDashboardData();
    } catch (err) {
      m10State.modal.submitting = false;
      m10State.modal.error = (err && err.message) ? err.message : "批量导入失败";
      renderModal();
    }
  }

  async function executeDeleteItem() {
    const it = m10State.modal.deleteItem;
    if (!it || !it.id) return;
    m10State.modal.submitting = true;
    m10State.modal.error = "";
    renderModal();

    try {
      await m10Request(API_PREFIX + "/items?id=" + encodeURIComponent(String(it.id)), {
        method: "DELETE",
      });
      closeModal();
      notifyToast("🗑️ 已删除上榜剧目「" + (it.title || "") + "」");
      await fetchDashboardData();
    } catch (err) {
      m10State.modal.submitting = false;
      m10State.modal.error = (err && err.message) ? err.message : "删除失败";
      renderModal();
    }
  }

  async function executeResetDemo() {
    m10State.modal.submitting = true;
    m10State.modal.error = "";
    renderModal();

    try {
      await m10Request(API_PREFIX + "/reset-demo", {
        method: "POST",
        body: JSON.stringify({}),
      });
      closeModal();
      notifyToast("↺ 已重置默认精选海外短剧榜单数据集");
      clearAllFilters();
    } catch (err) {
      m10State.modal.submitting = false;
      m10State.modal.error = (err && err.message) ? err.message : "重置样本失败";
      renderModal();
    }
  }

  async function handleExport(format) {
    const fmt = format === "html" ? "html" : "csv";
    const p = buildFilterParams(false);
    p.set("format", fmt);
    const url = API_PREFIX + "/export?" + p.toString();
    const fallbackName = "overseas-drama-ranking-" + todayIso() + "." + fmt;

    try {
      notifyToast(fmt === "html" ? "📄 正在生成海外剧榜单 HTML 分析报告…" : "📊 正在导出海外剧榜单 CSV…");
      const filename = await m10Download(url, fallbackName);
      notifyToast("✅ 已导出：" + filename);
    } catch (err) {
      notifyToast("⚠️ 导出失败：" + ((err && err.message) || "未知错误"));
    }
  }

  // --------------------------------------------------------------------------
  // Event Delegation (Zero Inline JS, Strict XSS Protection)
  // --------------------------------------------------------------------------
  function bindRootEvents(root) {
    if (!root) return;

    root.addEventListener("click", (e) => {
      const target = e.target.closest("[data-action]");
      if (!target || !root.contains(target)) return;
      const action = target.getAttribute("data-action");

      if (action === "open-add") {
        openAddEditModal(null);
      } else if (action === "open-edit") {
        const id = target.getAttribute("data-id");
        const found = (m10State.items || []).find((x) => String(x.id) === String(id));
        if (found) openAddEditModal(found);
      } else if (action === "confirm-delete") {
        const id = target.getAttribute("data-id");
        const found = (m10State.items || []).find((x) => String(x.id) === String(id));
        if (found) openConfirmDeleteModal(found);
      } else if (action === "open-import") {
        openImportModal();
      } else if (action === "export-csv") {
        handleExport("csv");
      } else if (action === "export-html") {
        handleExport("html");
      } else if (action === "confirm-reset") {
        openConfirmResetModal();
      } else if (action === "clear-all-filters") {
        clearAllFilters();
      } else if (action === "clear-search") {
        removeFilterChip("search");
      } else if (action === "remove-chip") {
        removeFilterChip(target.getAttribute("data-chip"));
      } else if (action === "retry-load") {
        fetchDashboardData();
      } else if (action === "ep-preset") {
        m10State.filters.minEpisodes = target.getAttribute("data-min") || "";
        m10State.filters.maxEpisodes = target.getAttribute("data-max") || "";
        fetchDashboardData();
      } else if (action === "dur-preset") {
        m10State.filters.minEpSec = target.getAttribute("data-min") || "";
        m10State.filters.maxEpSec = target.getAttribute("data-max") || "";
        fetchDashboardData();
      } else if (action === "filter-platform") {
        toggleSingleFilter("platform", target.getAttribute("data-platform") || "");
      } else if (action === "filter-theme") {
        toggleSingleFilter("theme", target.getAttribute("data-theme") || "");
      } else if (action === "filter-matrix") {
        const pl = target.getAttribute("data-platform") || "";
        const th = target.getAttribute("data-theme") || "";
        if (!pl || !th) return;
        if (m10State.filters.platform === pl && m10State.filters.theme === th) {
          m10State.filters.platform = "";
          m10State.filters.theme = "";
        } else {
          m10State.filters.platform = pl;
          m10State.filters.theme = th;
        }
        fetchDashboardData();
      } else if (action === "filter-bucket") {
        const kind = target.getAttribute("data-kind") || "";
        const minV = target.getAttribute("data-min") || "";
        const maxV = target.getAttribute("data-max") || "";
        if (kind === "episodes") {
          const same = String(m10State.filters.minEpisodes) === minV && String(m10State.filters.maxEpisodes) === maxV;
          m10State.filters.minEpisodes = same ? "" : minV;
          m10State.filters.maxEpisodes = same ? "" : maxV;
          fetchDashboardData();
        } else if (kind === "duration") {
          const same = String(m10State.filters.minEpSec) === minV && String(m10State.filters.maxEpSec) === maxV;
          m10State.filters.minEpSec = same ? "" : minV;
          m10State.filters.maxEpSec = same ? "" : maxV;
          fetchDashboardData();
        }
      } else if (action === "bucket-tab") {
        const nextTab = target.getAttribute("data-tab") || "episodes";
        if (nextTab !== m10State.bucketTab) {
          m10State.bucketTab = nextTab;
          renderChartsGrid();
        }
      } else if (action === "sort-col") {
        handleSortColumn(target.getAttribute("data-sort") || "");
      }
    });

    root.addEventListener("change", (e) => {
      const sel = e.target.closest("select[data-filter]");
      if (!sel || !root.contains(sel)) return;
      const key = sel.getAttribute("data-filter");
      if (Object.prototype.hasOwnProperty.call(m10State.filters, key)) {
        m10State.filters[key] = sel.value || "";
        fetchDashboardData();
      }
    });

    root.addEventListener("input", (e) => {
      const inp = e.target.closest('input[data-filter="search"]');
      if (!inp || !root.contains(inp)) return;
      m10State.filters.search = inp.value || "";
      const clearBtn = root.querySelector('[data-action="clear-search"]');
      if (clearBtn) clearBtn.style.display = m10State.filters.search ? "inline-flex" : "none";
      if (m10State.searchTimer) clearTimeout(m10State.searchTimer);
      m10State.searchTimer = setTimeout(() => {
        fetchDashboardData();
      }, 280);
    });

    root.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        const inp = e.target.closest('input[data-filter="search"]');
        if (inp && root.contains(inp)) {
          if (m10State.searchTimer) clearTimeout(m10State.searchTimer);
          m10State.filters.search = inp.value || "";
          fetchDashboardData();
        }
      }
    });

    // Tooltip delegation across all SVG & Heatmap elements + Donut center hover preview
    root.addEventListener("mousemove", (e) => {
      const ttTarget = e.target.closest("[data-tt]");
      if (ttTarget && root.contains(ttTarget)) {
        showTooltip(ttTarget.getAttribute("data-tt"), e.clientX, e.clientY);
      } else {
        hideTooltip();
      }

      const donutTop = root.querySelector('[data-slot="donut-center-top"]');
      const donutSub = root.querySelector('[data-slot="donut-center-sub"]');
      if (donutTop && donutSub) {
        const slice = e.target.closest("[data-donut-top]");
        if (slice && root.contains(slice)) {
          donutTop.textContent = slice.getAttribute("data-donut-top") || "";
          donutSub.textContent = slice.getAttribute("data-donut-sub") || "";
        } else {
          donutTop.textContent = donutTop.getAttribute("data-default") || "";
          donutSub.textContent = donutSub.getAttribute("data-default") || "";
        }
      }
    });

    root.addEventListener("mouseleave", () => {
      hideTooltip();
      const donutTop = root.querySelector('[data-slot="donut-center-top"]');
      const donutSub = root.querySelector('[data-slot="donut-center-sub"]');
      if (donutTop && donutSub) {
        donutTop.textContent = donutTop.getAttribute("data-default") || "";
        donutSub.textContent = donutSub.getAttribute("data-default") || "";
      }
    });
  }

  function bindModalRootEvents(modalRoot) {
    modalRoot.addEventListener("click", (e) => {
      if (e.target.getAttribute("data-modal-backdrop") === "1" && !m10State.modal.submitting) {
        closeModal();
        return;
      }
      const btn = e.target.closest("[data-modal-action]");
      if (!btn || !modalRoot.contains(btn)) return;
      const act = btn.getAttribute("data-modal-action");

      if (act === "close") {
        closeModal();
      } else if (act === "submit-edit") {
        submitEditForm();
      } else if (act === "submit-import") {
        submitImportPayload();
      } else if (act === "execute-delete") {
        executeDeleteItem();
      } else if (act === "execute-reset") {
        executeResetDemo();
      } else if (act === "import-format") {
        const fmt = btn.getAttribute("data-format");
        m10State.modal.importFormat = fmt === "json" ? "json" : "csv";
        m10State.modal.error = "";
        renderModal();
      } else if (act === "fill-csv-template") {
        m10State.modal.importFormat = "csv";
        m10State.modal.importContent = CSV_TEMPLATE_SAMPLE;
        m10State.modal.importFileName = "内置海外短剧示例模板.csv";
        m10State.modal.importResult = null;
        m10State.modal.error = "";
        renderModal();
      } else if (act === "fill-json-template") {
        m10State.modal.importFormat = "json";
        m10State.modal.importContent = JSON_TEMPLATE_SAMPLE;
        m10State.modal.importFileName = "内置海外短剧示例模板.json";
        m10State.modal.importResult = null;
        m10State.modal.error = "";
        renderModal();
      } else if (act === "pick-import-file") {
        const inp = document.getElementById("m10ImportFileInput");
        if (inp) inp.click();
      }
    });

    modalRoot.addEventListener("change", (e) => {
      if (e.target && e.target.id === "m10ImportFileInput") {
        const file = e.target.files && e.target.files[0];
        if (file) readImportFile(file);
      }
    });

    modalRoot.addEventListener("input", (e) => {
      // Live duration preview inside Add/Edit Drama modal
      const form = document.getElementById("m10EditForm");
      if (form && form.contains(e.target)) {
        const name = e.target.getAttribute("name");
        if (name === "episodes" || name === "avgEpisodeSec" || name === "paywallEpisode") {
          const ep = form.querySelector('[name="episodes"]');
          const sec = form.querySelector('[name="avgEpisodeSec"]');
          const pw = form.querySelector('[name="paywallEpisode"]');
          const prev = buildDurationPreviewText(ep && ep.value, sec && sec.value, pw && pw.value);
          const box = document.getElementById("m10DurationPreview");
          if (box) {
            const mainSlot = box.querySelector('[data-slot="dur-main"]');
            const subSlot = box.querySelector('[data-slot="dur-sub"]');
            if (mainSlot) mainSlot.innerHTML = prev.mainHtml;
            if (subSlot) subSlot.textContent = prev.subText;
          }
        }
      }

      // Live line count inside Import modal
      if (e.target && e.target.id === "m10ImportTextarea") {
        m10State.modal.importContent = e.target.value || "";
        const lineSlot = modalRoot.querySelector('[data-slot="import-line-count"]');
        if (lineSlot) {
          const count = m10State.modal.importContent.split(/\r?\n/).filter((l) => l.trim()).length;
          lineSlot.textContent = "有效行数：" + count + " 行";
        }
      }
    });

    modalRoot.addEventListener("submit", (e) => {
      if (e.target && e.target.id === "m10EditForm") {
        e.preventDefault();
        submitEditForm();
      }
    });
  }

  function bindGlobalEscKey() {
    if (m10State.keydownHandler) {
      document.removeEventListener("keydown", m10State.keydownHandler);
    }
    m10State.keydownHandler = (e) => {
      if (e.key === "Escape" && m10State.modal.type && !m10State.modal.submitting) {
        closeModal();
      }
    };
    document.addEventListener("keydown", m10State.keydownHandler);
  }

  // --------------------------------------------------------------------------
  // Public Entrypoint: window.renderM10OverseasRanking(container)
  // --------------------------------------------------------------------------
  function renderM10OverseasRanking(container) {
    let targetEl = null;
    if (typeof container === "string") {
      targetEl = document.querySelector(container);
    } else if (container && container.nodeType === 1) {
      targetEl = container;
    } else {
      targetEl = document.getElementById("workspaceViewport");
    }
    if (!targetEl) return;

    if (m10State.searchTimer) {
      clearTimeout(m10State.searchTimer);
      m10State.searchTimer = null;
    }
    hideTooltip();

    m10State.container = targetEl;
    bindGlobalEscKey();
    renderInitialShell(targetEl);
    renderDynamicSections();
    fetchDashboardData();
  }

  global.renderM10OverseasRanking = renderM10OverseasRanking;
  global.M10OverseasRanking = {
    render: renderM10OverseasRanking,
    refresh: fetchDashboardData,
    openAddModal: function () { openAddEditModal(null); },
    openImportModal: openImportModal,
    exportReport: handleExport,
    resetDemo: openConfirmResetModal,
    clearFilters: clearAllFilters,
  };
})(window);
