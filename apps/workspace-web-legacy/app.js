const STORAGE_CONN_KEY = "huahua_v6_conn_state";
const STORAGE_CLOUD_LEASE_KEY = "huahua_v6_cloud_lease_cache";
const STORAGE_BROWSER_MACHINE_KEY = "huahua_v6_browser_machine_id";

function loadSavedConn() {
  try {
    const raw = localStorage.getItem(STORAGE_CONN_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      return {
        mode: parsed.mode === "remote" ? "remote" : "local",
        remoteUrl: String(parsed.remoteUrl || "").replace(/\/+$/, ""),
        token: String(parsed.token || ""),
        user: parsed.user || null,
        authTab: "login",
      };
    }
  } catch (_) {}
  return { mode: "local", remoteUrl: "", token: "", user: null, authTab: "login" };
}

function saveConn() {
  try {
    localStorage.setItem(
      STORAGE_CONN_KEY,
      JSON.stringify({
        mode: state.conn.mode,
        remoteUrl: state.conn.remoteUrl,
        token: state.conn.token,
        user: state.conn.user,
      })
    );
  } catch (_) {}
}

const state = {
  tools: [],
  activeToolId: "home",
  search: "",
  health: null,
  membership: null,
  conn: loadSavedConn(),
  collabWs: null,
  collabWsPingTimer: null,
  collabWsReconnectTimer: null,
  collabWsReconnectAttempt: 0,
  collabWsManualClose: false,
  collabRoom: null,
  collabRoomsList: [],
  activeRoomId: "room-main-studio",
  collabPeers: [],
  collabSelf: null,
  collabQuota: null,
  selectedNodeId: "node_shot_1",
  selectedNodeIds: new Set(["node_shot_1"]),
  canvasView: { x: 24, y: 48, zoom: 0.92 },
  canvasTool: "select", // select | pan | comment
  spacePressed: false,
  linkingFromId: "",
  linkingMouse: null,
  undoStack: [],
  redoStack: [],
  yingceMeta: { plugins: [], providers: [], models: [], stats: null, channels: [], discoveredModels: [] },
  yingceModalTab: "channels",
  yingceCapFilter: "",
  chatWs: null,
  chatWsReconnectTimer: null,
  chatChannels: [],
  chatContacts: [],
  chatSelfProfile: null,
  activeChannelId: "group:all",
  chatMessages: [],
  chatByChannelCache: new Map(),
  chatHasMoreByChannel: new Map(),
  chatFilterQuery: "",
  chatChannelQuery: "",
  chatReplyTo: null,
  chatDrawerOpen: false,
  chatMainViewport: null,
  chatDrawerViewport: null,
  chatExpandedTranscripts: new Set(),
  chatActiveAudio: null,
  chatActiveVoiceMsgId: "",
  chatRecording: { active: false, recorder: null, stream: null, chunks: [], startedAt: 0, timer: null, transcript: "", speechRec: null },
  timeline: null,
  activeAdminProviderId: "wechat_native",
  payPollTimer: null,
  licenseStatus: null,
  lastGeneratedCodes: [],
  accountServerTestResult: "",
};

function resolveClientMachineId() {
  if (typeof window !== "undefined" && window.__HUAHUA_NATIVE_MACHINE_ID__) {
    return String(window.__HUAHUA_NATIVE_MACHINE_ID__).trim().toUpperCase();
  }
  if (state.health && state.health.machineId) {
    return String(state.health.machineId).trim().toUpperCase();
  }
  if (state.licenseStatus && state.licenseStatus.machineId) {
    return String(state.licenseStatus.machineId).trim().toUpperCase();
  }
  try {
    const saved = localStorage.getItem(STORAGE_BROWSER_MACHINE_KEY);
    if (saved && /^HHM-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(saved)) {
      return saved;
    }
    const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";
    const bytes = new Uint8Array(16);
    if (window.crypto && window.crypto.getRandomValues) {
      window.crypto.getRandomValues(bytes);
    } else {
      for (let i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
    }
    let out = "HHM-";
    for (let i = 0; i < 16; i++) {
      if (i > 0 && i % 4 === 0) out += "-";
      out += chars[bytes[i] % chars.length];
    }
    localStorage.setItem(STORAGE_BROWSER_MACHINE_KEY, out);
    return out;
  } catch (_) {
    return "HHM-WEB0-CLNT-0000-0001";
  }
}

function apiBase() {
  if (state.conn.mode === "remote" && state.conn.remoteUrl) {
    return state.conn.remoteUrl.replace(/\/+$/, "");
  }
  return "";
}

function effectiveUserId() {
  if (state.conn.user && state.conn.user.id) {
    return state.conn.user.id;
  }
  return "local-admin";
}

function buildWsUrl(pathWithQuery) {
  const base = apiBase() || location.origin;
  const wsOrigin = base.replace(/^http:/i, "ws:").replace(/^https:/i, "wss:");
  const sep = pathWithQuery.includes("?") ? "&" : "?";
  const tokPart = state.conn.token ? `${sep}token=${encodeURIComponent(state.conn.token)}` : "";
  return `${wsOrigin}${pathWithQuery}${tokPart}`;
}

async function api(path, opts = {}) {
  const headers = { "Content-Type": "application/json", ...(opts.headers || {}) };
  if (state.conn.token) {
    headers["Authorization"] = "Bearer " + state.conn.token;
  }
  const clientMid = resolveClientMachineId();
  if (clientMid && !headers["X-Huahua-Machine-Id"]) {
    headers["X-Huahua-Machine-Id"] = clientMid;
  }
  const res = await fetch(apiBase() + path, {
    ...opts,
    headers,
  });
  let data = {};
  try {
    data = await res.json();
  } catch (_) {}

  if (res.status === 401 && !opts.skipAuthPrompt) {
    state.conn.token = "";
    state.conn.user = null;
    saveConn();
    updateConnBadges();
    openConnModal("当前未登录，或登录令牌已过期 / 已被管理员撤销，请重新登录");
    throw new Error(data.error || "未登录或访问令牌已失效");
  }
  if (!res.ok) {
    const errCode = data.errorCode || data.code || "";
    if (
      !opts.skipLicensePrompt &&
      ((res.status === 402 && errCode === "TRIAL_EXHAUSTED") ||
        (res.status === 403 &&
          (errCode === "MACHINE_MISMATCH" ||
            errCode === "ACCOUNT_MACHINE_BOUND" ||
            errCode === "MACHINE_FROZEN" ||
            errCode === "LICENSE_EXPIRED" ||
            errCode === "LICENSE_REVOKED")))
    ) {
      openLicenseModal({
        alertCode: errCode,
        alertMessage: data.error || "当前设备需要完成一机一码授权核验",
        quotaData: data,
      });
    }
    const err = new Error(data.error || `请求失败 (${res.status})`);
    err.status = res.status;
    err.errorCode = errCode;
    err.payload = data;
    err.diagnostic = data.diagnostic || (data.task && data.task.diagnostic) || null;
    throw err;
  }
  if (
    opts.method === "POST" &&
    !path.startsWith("/api/v1/license/") &&
    !path.startsWith("/api/v1/chat/") &&
    !path.startsWith("/api/v1/auth/")
  ) {
    refreshLicenseStatus({ silent: true });
  }
  return data;
}

function toast(msg) {
  const host = document.getElementById("toastHost");
  const el = document.createElement("div");
  el.className = "toast";
  el.textContent = msg;
  host.appendChild(el);
  setTimeout(() => el.remove(), 3400);
}

function escHtml(v) {
  return String(v ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function jsArg(v) {
  return escHtml(JSON.stringify(String(v ?? "")));
}

function fmtPoints(micros, scale = 1000000) {
  return (Number(micros || 0) / scale).toFixed(2).replace(/\.00$/, "");
}

function bindDebouncedImeSearch(inputEl, onCommit, delayMs = 280) {
  if (!inputEl || typeof onCommit !== "function") return;
  let timer = null;
  let composing = false;
  const schedule = (val) => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      if (!composing) onCommit(val);
    }, delayMs);
  };
  inputEl.addEventListener("compositionstart", () => {
    composing = true;
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
  });
  inputEl.addEventListener("compositionend", (e) => {
    composing = false;
    schedule(e.target.value);
  });
  inputEl.addEventListener("input", (e) => {
    if (composing || e.isComposing) return;
    schedule(e.target.value);
  });
}

function stopCollabWsTimers() {
  if (state.collabWsPingTimer) {
    clearInterval(state.collabWsPingTimer);
    state.collabWsPingTimer = null;
  }
  if (state.collabWsReconnectTimer) {
    clearTimeout(state.collabWsReconnectTimer);
    state.collabWsReconnectTimer = null;
  }
}

function closeCollabWebSocket(manual = true) {
  if (manual) {
    state.collabWsManualClose = true;
    state.collabWsReconnectAttempt = 0;
  }
  stopCollabWsTimers();
  const prev = state.collabWs;
  state.collabWs = null;
  if (prev) {
    try {
      prev.onopen = null;
      prev.onmessage = null;
      prev.onerror = null;
      prev.onclose = null;
      prev.close();
    } catch (_) {}
  }
}

function closeActiveRealtimeSockets() {
  closeCollabWebSocket(true);
  stopPayPolling();
  if (state.chatWsReconnectTimer) {
    clearTimeout(state.chatWsReconnectTimer);
    state.chatWsReconnectTimer = null;
  }
  if (state.chatWs) {
    try { state.chatWs.onclose = null; state.chatWs.close(); } catch (_) {}
    state.chatWs = null;
  }
}

function updateConnBadges() {
  const btn = document.getElementById("connModeBtn");
  const sideText = document.getElementById("sidebarModeText");
  const isServerOrigin = state.health && state.health.mode === "server";
  const isRemote = state.conn.mode === "remote" || isServerOrigin;

  if (isRemote) {
    const uName = state.conn.user
      ? `${state.conn.user.displayName || state.conn.user.username}${state.conn.user.role === "admin" ? " (管理员)" : ""}`
      : "未登录 (点击登录)";
    btn.textContent = `☁ 云端协作 · ${uName}`;
    const hostLabel = state.conn.remoteUrl || location.origin;
    sideText.textContent = `已连云端：${hostLabel.replace(/^https?:\/\//, "")}`;
  } else {
    btn.textContent = `🖥 本机微内核 · ${state.conn.user ? state.conn.user.username : "local-admin"}`;
    sideText.textContent = "本机微内核已就绪 · 离线可用";
  }
}

async function refreshLicenseStatus(opts = {}) {
  try {
    const uid = encodeURIComponent(effectiveUserId());
    const st = await api(`/api/v1/license/status?userId=${uid}`, {
      skipAuthPrompt: Boolean(opts.silent),
      skipLicensePrompt: true,
    });
    state.licenseStatus = st;
    updateTopbarMachinePill();
    return st;
  } catch (e) {
    if (!opts.silent) toast("读取设备授权状态失败：" + e.message);
    updateTopbarMachinePill();
    return state.licenseStatus;
  }
}

function updateTopbarMachinePill() {
  const codeEl = document.getElementById("copyTopMachineIdBtn");
  const badgeEl = document.getElementById("machineQuotaBadge");
  if (!codeEl || !badgeEl) return;

  const st = state.licenseStatus;
  const mid = (st && st.machineId) || resolveClientMachineId();
  codeEl.textContent = `🖥 本机码 ${mid}（点此复制）`;

  if (!st) {
    badgeEl.className = "status-tag warn";
    badgeEl.textContent = "待核验";
    return;
  }
  if (st.machine && st.machine.status === "frozen") {
    badgeEl.className = "status-tag err";
    badgeEl.textContent = "设备已冻结";
    return;
  }
  if (st.activated) {
    badgeEl.className = "status-tag ok";
    badgeEl.textContent = st.accessLabel || "已激活·一机一码";
    return;
  }
  if (st.accessLabel && st.accessLabel.startsWith("会员畅享")) {
    badgeEl.className = "status-tag ok";
    badgeEl.textContent = st.accessLabel;
    return;
  }
  const rem = Number(st.freeRemaining ?? 0);
  const tot = Number(st.freeTotal ?? 10);
  badgeEl.className = "status-tag " + (rem > 3 ? "ok" : rem > 0 ? "warn" : "err");
  badgeEl.textContent = `免费试用剩余 ${rem}/${tot} 次`;
}

window.copyMachineIdToClipboard = async (ev) => {
  if (ev && ev.stopPropagation) ev.stopPropagation();
  const mid = (state.licenseStatus && state.licenseStatus.machineId) || resolveClientMachineId();
  try {
    await navigator.clipboard.writeText(mid);
    toast(`📋 已复制本机硬件机器码：${mid}`);
  } catch (_) {
    toast(`本机硬件机器码：${mid}`);
  }
};

function buildInlineMachineLicenseCardHtml(st, opts = {}) {
  const mid = (st && st.machineId) || resolveClientMachineId();
  const fp = (st && st.fingerprintHash) ? st.fingerprintHash.slice(0, 20) + "…" : "SHA-256 硬件盐值指纹";
  const tot = Number(st ? st.freeTotal : 10);
  const used = Number(st ? st.freeUsed : 0);
  const rem = Number(st ? st.freeRemaining : Math.max(0, tot - used));
  const pct = tot > 0 ? Math.min(100, Math.round((used / tot) * 100)) : 100;
  const lic = st && st.license;
  const srvInfo = st && st.accountServer;
  const prefix = opts.idPrefix || "licModal";

  let alertHtml = "";
  if (opts.alertMessage) {
    const codeTag = opts.alertCode ? `<code>${escHtml(opts.alertCode)}</code> ` : "";
    alertHtml = `<div class="license-alert-banner">
      <strong>⚠️ 设备授权与免费次数拦截 (${codeTag})</strong>
      <div style="margin-top:4px;">${escHtml(opts.alertMessage)}</div>
    </div>`;
  }

  return `
    ${alertHtml}
    <div class="card" style="margin-bottom:16px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
        <div>
          <h3>🔐 一机一码硬件绑定 & 每机免费试用中心</h3>
          <div class="muted" style="font-size:12px;">
            遵循一机一码规则（换号或清空缓存不重置本机免费次数） · 对接模式：<code>${escHtml((srvInfo && srvInfo.mode) || "builtin")}</code>
          </div>
        </div>
        <span class="status-tag ${st && st.activated ? "ok" : rem > 0 ? "warn" : "err"}">
          ${escHtml((st && st.accessLabel) || `免费试用剩余 ${rem}/${tot} 次`)}
        </span>
      </div>

      <div class="machine-id-showcase">
        <div>
          <div class="muted" style="font-size:11.5px;">本机唯一硬件机器码 (绑定注册表 MachineGuid + 磁盘卷 + 主板/CPU 指纹)</div>
          <div class="machine-id-code">${escHtml(mid)}</div>
          <div class="muted" style="font-size:11px;margin-top:2px;">硬件摘要：<code>${escHtml(fp)}</code></div>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;">
          <button class="btn btn-primary btn-sm" onclick="copyMachineIdToClipboard(event)">📋 一键复制机器码</button>
          ${opts.inModal ? `<button class="btn btn-sm" onclick="closeLicenseModal();navigateTo('recharge-center')">💳 前往会员充值</button>` : `<button class="btn btn-sm" onclick="openLicenseModal()">🔍 独立授权窗口</button>`}
        </div>
      </div>

      <div style="margin-top:14px;">
        <div style="display:flex;justify-content:space-between;font-size:12.5px;">
          <span><strong>每机免费使用次数进度</strong>（同机切换账号共享额度）</span>
          <span>已用 <strong>${used}</strong> / 总计 <strong>${tot}</strong> 次 · 剩余 <strong style="color:${rem > 0 ? "var(--accent)" : "#dc2626"}">${rem}</strong> 次</span>
        </div>
        <div class="trial-progress-track">
          <div class="trial-progress-fill ${rem <= 0 && !(st && st.activated) ? "exhausted" : ""}" style="width:${pct}%"></div>
        </div>
      </div>

      ${
        lic
          ? `<div style="margin-top:12px;padding:10px 12px;border-radius:8px;background:var(--accent-soft);border:1px solid var(--accent);font-size:12.5px;">
              <strong>✅ 当前设备已绑定一机一码：<code>${escHtml(lic.code)}</code></strong>
              <div class="muted" style="margin-top:4px;">
                授权类型：<code>${escHtml(lic.planType)}</code> ·
                ${lic.planType === "uses_pack" ? `剩余授权次数：<strong>${lic.remainingUses}/${lic.grantUses}</strong> · ` : ""}
                到期时间：<code>${lic.expiresAt ? escHtml(new Date(lic.expiresAt).toLocaleString()) : "永久有效"}</code> ·
                累计换机解绑：<code>${lic.unbindCount || 0}/${lic.maxUnbinds || 3}</code>
              </div>
            </div>`
          : ""
      }

      <div style="display:grid;grid-template-columns:1fr auto;gap:8px;margin-top:12px;align-items:center;">
        <input id="${prefix}ActivateInput" class="input-field" placeholder="请输入管理员发放的一机一码（如 HHCODE-XXXX-XXXX-XXXX）" />
        <button class="btn btn-primary" onclick="submitLicenseActivation('${prefix}')">🔑 立即绑定验证</button>
      </div>
    </div>
  `;
}

window.openLicenseModal = async (alertOpts = {}) => {
  const backdrop = document.getElementById("licenseModalBackdrop");
  if (!backdrop) return;
  backdrop.classList.remove("hidden");
  await refreshLicenseStatus({ silent: true });
  const body = document.getElementById("licenseModalBody");
  body.innerHTML = buildInlineMachineLicenseCardHtml(state.licenseStatus, {
    ...alertOpts,
    idPrefix: "modalLic",
    inModal: true,
  });
};

window.closeLicenseModal = () => {
  const backdrop = document.getElementById("licenseModalBackdrop");
  if (backdrop) backdrop.classList.add("hidden");
};

window.submitLicenseActivation = async (prefix = "modalLic") => {
  const inputEl = document.getElementById(`${prefix}ActivateInput`);
  const rawCode = inputEl ? inputEl.value.trim() : "";
  if (!rawCode) {
    toast("请输入 HHCODE- 开头的一机一码激活码");
    return;
  }
  try {
    const res = await api("/api/v1/license/activate", {
      method: "POST",
      skipLicensePrompt: true,
      body: JSON.stringify({
        code: rawCode,
        machineId: resolveClientMachineId(),
        userId: effectiveUserId(),
      }),
    });
    toast(res.recovered ? "✅ 同机一机一码授权状态已恢复！" : "🎉 一机一码硬件绑定激活成功！");
    await Promise.all([refreshLicenseStatus({ silent: true }), refreshMembership()]);
    const backdrop = document.getElementById("licenseModalBackdrop");
    if (backdrop && !backdrop.classList.contains("hidden")) {
      document.getElementById("licenseModalBody").innerHTML = buildInlineMachineLicenseCardHtml(state.licenseStatus, {
        idPrefix: "modalLic",
        inModal: true,
      });
    }
    if (state.activeToolId === "membership-center") {
      renderMembershipCenter(document.getElementById("workspaceViewport"));
    } else if (state.activeToolId === "recharge-center") {
      renderRechargeCenter(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast("❌ 激活核验未通过：" + e.message);
  }
};

async function refreshMembership() {
  const uid = encodeURIComponent(effectiveUserId());
  const data = await api(`/api/v1/membership/state?userId=${uid}`);
  state.membership = data;
  const totalMicros = (data.user.subAvailableMicros || 0) + (data.user.topupAvailableMicros || 0);
  document.getElementById("sidebarTierBadge").textContent = data.plan.name;
  document.getElementById("sidebarPointsValue").textContent = fmtPoints(totalMicros, data.scale);
  return data;
}

async function syncEngineAndWorkspace() {
  const health = await api("/api/v1/health", { skipAuthPrompt: true });
  state.health = health;

  // If browser opened directly on a --mode server deployment, ensure remote/server auth awareness
  if (health.mode === "server" && state.conn.mode === "local" && !state.conn.remoteUrl) {
    state.conn.mode = "remote";
    state.conn.remoteUrl = location.origin;
    saveConn();
  }

  updateConnBadges();
  document.getElementById("statusEngineText").textContent =
    health.mode === "server"
      ? `☁ 云端服务器在线 (v${health.version}) · JWT强制鉴权已启用 · 目标：${apiBase() || location.origin}`
      : `🖥 本机微内核在线 (v${health.version}) · 数据目录：${health.dataDir}`;

  if (health.authRequired && !state.conn.token) {
    openConnModal("当前连接的是云端网络服务器，请登录或注册团队账号后进入工作空间");
    return;
  }

  try {
    const me = await api("/api/v1/auth/me");
    if (me && me.user) {
      state.conn.user = me.user;
      saveConn();
      updateConnBadges();
    }
  } catch (_) {
    return;
  }

  const [cat] = await Promise.all([
    api("/api/v1/catalog"),
    refreshMembership(),
    refreshLicenseStatus({ silent: true }),
    bootstrapChatState(),
  ]);
  state.tools = cat.tools || [];
  if (health.mode === "server" && state.conn.token) {
    syncCloudLeaseToLocalKernel({ silent: true });
  }
  ensureChatRealtimeConnected();
  if (typeof window.bootstrapM8Workspace === "function") {
    await window.bootstrapM8Workspace();
  }
  renderSidebar();
  updateGlobalChatIndicators();
  navigateTo(state.activeToolId || "home");
}

async function syncCloudLeaseToLocalKernel(opts = {}) {
  try {
    const leaseData = await api("/api/v1/membership/lease", { skipAuthPrompt: true });
    if (!leaseData || !leaseData.lease) return null;
    try {
      localStorage.setItem(STORAGE_CLOUD_LEASE_KEY, JSON.stringify(leaseData));
    } catch (_) {}

    // If current page is hosted by the local desktop micro-kernel while connected to a remote cloud server,
    // automatically push the signed cloud lease into the local micro-kernel for offline travel entitlement!
    const remoteBase = apiBase();
    if (remoteBase && !remoteBase.startsWith(location.origin)) {
      const localRes = await fetch(location.origin + "/api/v1/membership/lease/import", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          lease: leaseData.lease,
          publicKey: leaseData.publicKey || leaseData.lease.publicKey || "",
        }),
      });
      if (localRes.ok && !opts.silent) {
        toast("✅ 已自动将云端会员离线权益租约同步缓存至本机微内核");
      }
    }
    return leaseData;
  } catch (err) {
    if (!opts.silent) toast("签发离线租约失败：" + err.message);
    return null;
  }
}

const connWechatState = {
  pollTimer: null,
  smsTimer: null,
  smsCooldown: 0,
  wxState: "",
  mode: "",
  qrSvg: "",
  mockAvailable: false,
  status: "",
  bindToken: "",
  nickname: "",
  msgType: "",
  msgText: "",
};

function clearConnWechatTimers() {
  if (connWechatState.pollTimer) {
    clearInterval(connWechatState.pollTimer);
    connWechatState.pollTimer = null;
  }
  if (connWechatState.smsTimer) {
    clearInterval(connWechatState.smsTimer);
    connWechatState.smsTimer = null;
  }
}

function resetConnWechatState() {
  clearConnWechatTimers();
  connWechatState.smsCooldown = 0;
  connWechatState.wxState = "";
  connWechatState.mode = "";
  connWechatState.qrSvg = "";
  connWechatState.mockAvailable = false;
  connWechatState.status = "";
  connWechatState.bindToken = "";
  connWechatState.nickname = "";
  connWechatState.msgType = "";
  connWechatState.msgText = "";
}

function resolvePortalBaseUrl(overrideUrl = "") {
  const raw = String(overrideUrl || "").trim().replace(/\/+$/, "");
  if (raw) return raw;
  const base = apiBase();
  if (base) return base;
  return location.origin.replace(/\/+$/, "");
}

function openWebPortalEntry(pathSuffix = "/portal", overrideBase = "") {
  const target = resolvePortalBaseUrl(overrideBase) + pathSuffix;
  window.open(target, "_blank", "noopener");
  toast("已在浏览器新窗口打开网页门户：" + target);
}
window.openWebPortalEntry = openWebPortalEntry;

function openConnModal(noticeMsg = "") {
  const backdrop = document.getElementById("connModalBackdrop");
  backdrop.classList.remove("hidden");
  renderConnModalBody(noticeMsg);
}

function closeConnModal() {
  clearConnWechatTimers();
  document.getElementById("connModalBackdrop").classList.add("hidden");
}

function renderConnModalBody(noticeMsg = "") {
  const body = document.getElementById("connModalBody");
  const isRemoteTab = state.conn.mode === "remote";
  const authTab = state.conn.authTab || "login";
  const presetUrl = state.conn.remoteUrl || (state.health && state.health.mode === "server" ? location.origin : "http://127.0.0.1:8080");
  if (!isRemoteTab || authTab !== "wechat") {
    clearConnWechatTimers();
  }

  const wechatStatusTone =
    connWechatState.msgType === "err"
      ? "border-color:#ef4444;background:rgba(239,68,68,.10);color:#b91c1c;"
      : connWechatState.msgType === "ok"
        ? "border-color:#10b981;background:rgba(16,185,129,.10);color:#047857;"
        : "border-color:var(--accent);background:var(--accent-soft);";

  const portalQuickBarHtml = `
    <div class="card" style="margin-top:12px;display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;background:var(--surface);">
      <div style="font-size:12px;">
        <strong>🌐 网页门户 & 双端统一收银台 (<code>/portal</code>)</strong>
        <div class="muted" style="margin-top:2px;">支持自由注册、微信扫码绑定手机号、网页与桌面端积分订单实时同步。</div>
      </div>
      <button class="btn btn-sm" id="openWebPortalBtn" type="button">🌐 打开网页门户 / 网页收银台 (/portal)</button>
    </div>
  `;

  body.innerHTML = `
    ${noticeMsg ? `<div class="card" style="margin-bottom:12px;border-color:var(--accent);background:var(--accent-soft);font-size:12.5px;">💡 ${escHtml(noticeMsg)}</div>` : ""}

    <div class="seg-tabs">
      <button id="tabModeLocal" class="${!isRemoteTab ? "active" : ""}">🖥 本机离线微内核 (免登录开箱即用)</button>
      <button id="tabModeRemote" class="${isRemoteTab ? "active" : ""}">☁ 连接远程网络服务器 (Bearer JWT)</button>
    </div>

    ${
      !isRemoteTab
        ? `
      <div class="card">
        <h3>🖥 本机优先离线微内核模式</h3>
        <p class="muted">所有 45 项创作工具、Skill 技能库、海外剧四维BI榜单、帧精确时间线、本机沙盒体验与本地资产库均在您的电脑本地运行，零网络依赖。</p>
        <div style="display:flex;gap:8px;flex-wrap:wrap;">
          <button class="btn btn-primary" id="applyLocalModeBtn">立即使用本机微内核工作空间</button>
          <button class="btn" id="openLocalPortalQuickBtn" type="button">🌐 打开本机网页门户 (/portal)</button>
        </div>
      </div>
    `
        : `
      <div class="form-row">
        <label>远程服务器地址 (支持局域网 IP 或公网 HTTPS 域名)</label>
        <div style="display:flex;gap:8px;">
          <input id="remoteUrlInput" class="input-field" value="${escHtml(presetUrl)}" placeholder="例如 https://studio.example.com 或 http://192.168.1.100:8080" />
          <button class="btn btn-sm" id="probeServerBtn">探测连通性</button>
        </div>
        <div id="probeResultText" class="muted" style="font-size:12px;"></div>
      </div>

      ${
        state.conn.token && state.conn.user
          ? `
        <div class="card" style="margin-bottom:12px;">
          <div style="display:flex;justify-content:space-between;align-items:center;">
            <div>
              <strong>当前已登录：${escHtml(state.conn.user.displayName)} (@${escHtml(state.conn.user.username)})</strong>
              <div class="muted">角色权限：<code>${escHtml(state.conn.user.role)}</code> · 令牌版本：<code>v${state.conn.user.tokenVersion || 1}</code></div>
            </div>
            <button class="btn btn-danger btn-sm" id="logoutRemoteBtn">退出登录</button>
          </div>
        </div>
      `
          : ""
      }

      <div class="seg-tabs">
        <button id="subTabLogin" class="${authTab === "login" ? "active" : ""}">账号密码登录</button>
        <button id="subTabRegister" class="${authTab === "register" ? "active" : ""}">注册新团队账号</button>
        <button id="subTabWechat" class="${authTab === "wechat" ? "active" : ""}">💬 微信扫码登录（需绑定手机号）</button>
      </div>

      ${
        authTab === "wechat"
          ? `
        <div class="card" style="margin-top:8px;">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;">
            <div>
              <strong>💬 微信扫码登录（首次登录须强制绑定手机号）</strong>
              <div class="muted" style="font-size:12px;margin-top:2px;">自动同步云端会员权益、双账本积分与一机一码授权。</div>
            </div>
            <button class="btn btn-primary btn-sm" id="connWxGenQrBtn" type="button">${connWechatState.qrSvg ? "↻ 刷新二维码" : "生成微信登录码"}</button>
          </div>

          ${
            connWechatState.msgText
              ? `<div class="card" style="margin-top:10px;padding:8px 10px;font-size:12px;${wechatStatusTone}">${escHtml(connWechatState.msgText)}</div>`
              : ""
          }

          ${
            connWechatState.status === "need_bind_phone" && connWechatState.bindToken
              ? `
            <div style="margin-top:12px;padding:12px;border:1px solid var(--border);border-radius:10px;background:var(--surface);">
              <div style="font-weight:700;margin-bottom:6px;">📱 微信「${escHtml(connWechatState.nickname || "微信用户")}」已扫码授权，请绑定手机号完成登录</div>
              <div class="form-row">
                <label>手机号</label>
                <input id="connWxBindPhoneInput" class="input-field" placeholder="请输入 11 位中国大陆或 +国家码手机号" />
              </div>
              <div class="form-row">
                <label>短信验证码（绑定专用）</label>
                <div style="display:flex;gap:8px;">
                  <input id="connWxBindSmsInput" class="input-field" placeholder="请输入 6 位短信验证码" />
                  <button class="btn btn-sm" id="connWxSendSmsBtn" type="button" ${connWechatState.smsCooldown > 0 ? "disabled" : ""}>${connWechatState.smsCooldown > 0 ? connWechatState.smsCooldown + "s 后重发" : "获取验证码"}</button>
                </div>
              </div>
              <div class="form-row">
                <label>设置账号密码（可选，方便后续客户端密码登录）</label>
                <input id="connWxBindPassInput" type="password" class="input-field" placeholder="留空则使用微信/短信快捷登录" />
              </div>
              <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:10px;">
                <button class="btn btn-sm" id="connWxResetBtn" type="button">重新扫码</button>
                <button class="btn btn-primary" id="connWxBindSubmitBtn" type="button">✅ 确认绑定手机号并登录</button>
              </div>
            </div>
          `
              : `
            <div style="display:flex;flex-direction:column;align-items:center;margin-top:12px;">
              <div style="width:216px;min-height:216px;padding:10px;border-radius:12px;background:#fff;border:1px solid var(--border);display:grid;place-items:center;color:#475569;font-size:12px;text-align:center;">
                ${
                  connWechatState.qrSvg
                    ? `<img alt="二维码" style="width:196px;height:196px;display:block;" src="data:image/svg+xml;charset=utf-8,${encodeURIComponent(connWechatState.qrSvg)}" />`
                    : "点击右上角「生成微信登录码」获取实时扫码二维码"
                }
              </div>
              ${
                connWechatState.mockAvailable && connWechatState.wxState
                  ? `<div style="margin-top:10px;display:flex;gap:8px;align-items:center;flex-wrap:wrap;justify-content:center;">
                      <input id="connWxMockOpenId" class="input-field" style="width:190px;padding:5px 8px;font-size:12px;" value="wx_desktop_test_001" placeholder="测试 OpenID" />
                      <button class="btn btn-sm" id="connWxMockScanBtn" type="button">🧪 模拟扫码确认（测试）</button>
                    </div>`
                  : ""
              }
            </div>
          `
          }
        </div>
      `
          : `
        <div class="form-row">
          <label>登录用户名</label>
          <input id="authUsernameInput" class="input-field" placeholder="请输入用户名 (至少3个字符)" />
        </div>
        ${
          authTab === "register"
            ? `
          <div class="form-row">
            <label>成员显示昵称</label>
            <input id="authDisplayInput" class="input-field" placeholder="例如：主剪辑师阿泽" />
          </div>`
            : ""
        }
        <div class="form-row">
          <label>安全密码</label>
          <input id="authPasswordInput" type="password" class="input-field" placeholder="请输入密码 (至少6位，PBKDF2加密校验)" />
        </div>
        <div style="display:flex;justify-content:space-between;align-items:center;margin-top:12px;gap:8px;flex-wrap:wrap;">
          <span class="muted" style="font-size:11.5px;">注：服务器首个注册账号自动获得管理员权限；也支持下方微信扫码或网页门户自由注册</span>
          <button class="btn btn-primary" id="submitAuthBtn">${authTab === "login" ? "🔐 登录并连接服务器" : "✨ 注册并立即登录"}</button>
        </div>
      `
      }

      ${portalQuickBarHtml}
    `
    }
  `;

  document.getElementById("tabModeLocal").onclick = () => {
    clearConnWechatTimers();
    state.conn.mode = "local";
    renderConnModalBody();
  };
  document.getElementById("tabModeRemote").onclick = () => {
    state.conn.mode = "remote";
    renderConnModalBody();
  };

  const localPortalBtn = document.getElementById("openLocalPortalQuickBtn");
  if (localPortalBtn) {
    localPortalBtn.onclick = () => openWebPortalEntry("/portal");
  }

  const openPortalBtn = document.getElementById("openWebPortalBtn");
  if (openPortalBtn) {
    openPortalBtn.onclick = () => {
      const urlInput = document.getElementById("remoteUrlInput");
      const targetBase = urlInput ? urlInput.value.trim().replace(/\/+$/, "") : "";
      openWebPortalEntry("/portal", targetBase);
    };
  }

  const localBtn = document.getElementById("applyLocalModeBtn");
  if (localBtn) {
    localBtn.onclick = async () => {
      closeActiveRealtimeSockets();
      clearConnWechatTimers();
      state.conn.mode = "local";
      state.conn.remoteUrl = "";
      state.conn.token = "";
      state.conn.user = null;
      saveConn();
      // Auto-apply any cached cloud lease stored in localStorage when switching back to local offline kernel
      try {
        const cachedRaw = localStorage.getItem(STORAGE_CLOUD_LEASE_KEY);
        if (cachedRaw) {
          const cached = JSON.parse(cachedRaw);
          if (cached && cached.lease) {
            await fetch("/api/v1/membership/lease/import", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ lease: cached.lease, publicKey: cached.publicKey || cached.lease.publicKey || "" }),
            });
          }
        }
      } catch (_) {}
      closeConnModal();
      toast("已切换至本机离线微内核模式");
      await syncEngineAndWorkspace();
    };
  }

  const subLogin = document.getElementById("subTabLogin");
  if (subLogin) {
    subLogin.onclick = () => {
      clearConnWechatTimers();
      state.conn.authTab = "login";
      renderConnModalBody();
    };
    document.getElementById("subTabRegister").onclick = () => {
      clearConnWechatTimers();
      state.conn.authTab = "register";
      renderConnModalBody();
    };
    const subWechat = document.getElementById("subTabWechat");
    if (subWechat) {
      subWechat.onclick = () => {
        state.conn.authTab = "wechat";
        renderConnModalBody();
      };
    }
  }

  const probeBtn = document.getElementById("probeServerBtn");
  if (probeBtn) {
    probeBtn.onclick = async () => {
      const urlVal = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      const out = document.getElementById("probeResultText");
      if (!urlVal) return;
      out.textContent = "正在探测远程服务器…";
      try {
        const r = await fetch(urlVal + "/api/v1/health");
        const h = await r.json();
        out.textContent = `✅ 连通成功：v${h.version} · 模式=${h.mode} · JWT鉴权=${h.authRequired ? "开启" : "本机免登"}`;
      } catch (e) {
        out.textContent = "❌ 无法连接该服务器：" + e.message;
      }
    };
  }

  const logoutBtn = document.getElementById("logoutRemoteBtn");
  if (logoutBtn) {
    logoutBtn.onclick = () => {
      closeActiveRealtimeSockets();
      state.conn.token = "";
      state.conn.user = null;
      saveConn();
      updateConnBadges();
      toast("已退出当前远程账号会话");
      renderConnModalBody();
    };
  }

  const completeRemotePortalLogin = async (remoteUrl, data) => {
    const tok = data.accessToken || data.token || "";
    if (!tok || !data.user) {
      throw new Error("服务端未返回有效登录凭证");
    }
    resetConnWechatState();
    closeActiveRealtimeSockets();
    state.conn.mode = "remote";
    state.conn.remoteUrl = remoteUrl;
    state.conn.token = tok;
    state.conn.user = data.user;
    saveConn();
    closeConnModal();
    toast(`欢迎回来，${data.user.displayName || data.user.username}！已接入云端服务器`);
    await syncEngineAndWorkspace();
  };

  const pollWechatSession = async (remoteUrl) => {
    if (!connWechatState.wxState) return;
    try {
      const res = await fetch(remoteUrl + "/api/v1/portal/auth/wechat/poll?state=" + encodeURIComponent(connWechatState.wxState));
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || "轮询微信扫码状态失败");
      }
      connWechatState.status = data.status || "";
      if (data.status === "authenticated" && (data.accessToken || data.token)) {
        await completeRemotePortalLogin(remoteUrl, data);
        return;
      }
      if (data.status === "need_bind_phone") {
        clearConnWechatTimers();
        connWechatState.bindToken = data.bindToken || "";
        connWechatState.nickname = (data.wechatProfile && data.wechatProfile.nickname) || data.nickname || "微信用户";
        connWechatState.msgType = "info";
        connWechatState.msgText = "微信扫码成功！请输入手机号并验证短信完成账号绑定与登录。";
        renderConnModalBody();
        return;
      }
      if (data.status === "expired") {
        clearConnWechatTimers();
        connWechatState.msgType = "err";
        connWechatState.msgText = "二维码已过期，请点击「刷新二维码」重新生成。";
        renderConnModalBody();
      }
    } catch (e) {
      clearConnWechatTimers();
      connWechatState.msgType = "err";
      connWechatState.msgText = "微信扫码状态查询异常：" + e.message;
      renderConnModalBody();
    }
  };

  const wxGenBtn = document.getElementById("connWxGenQrBtn");
  if (wxGenBtn) {
    wxGenBtn.onclick = async () => {
      const remoteUrl = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      if (!remoteUrl) {
        toast("请先填写远程服务器地址");
        return;
      }
      resetConnWechatState();
      state.conn.remoteUrl = remoteUrl;
      try {
        const clientMid = resolveClientMachineId();
        const res = await fetch(remoteUrl + "/api/v1/portal/auth/wechat/qr", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Huahua-Machine-Id": clientMid,
          },
          body: JSON.stringify({ clientChannel: "desktop_app", machineId: clientMid }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || "生成微信二维码失败");
        connWechatState.wxState = data.state || "";
        connWechatState.mode = data.mode || "";
        connWechatState.qrSvg = data.qrSvg || "";
        connWechatState.mockAvailable = Boolean(data.mockAvailable);
        connWechatState.status = data.status || "pending";
        connWechatState.msgType = "info";
        connWechatState.msgText = `二维码已生成（模式：${data.mode || "standard"}），请使用微信扫一扫确认登录…`;
        renderConnModalBody();
        clearConnWechatTimers();
        connWechatState.pollTimer = setInterval(() => pollWechatSession(remoteUrl), 2000);
      } catch (e) {
        connWechatState.msgType = "err";
        connWechatState.msgText = e.message;
        renderConnModalBody();
      }
    };
  }

  const wxMockBtn = document.getElementById("connWxMockScanBtn");
  if (wxMockBtn) {
    wxMockBtn.onclick = async () => {
      const remoteUrl = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      const oidEl = document.getElementById("connWxMockOpenId");
      const oid = (oidEl && oidEl.value.trim()) || "wx_desktop_test_001";
      try {
        const res = await fetch(remoteUrl + "/api/v1/portal/auth/wechat/mock-scan", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            state: connWechatState.wxState,
            action: "confirm",
            openId: oid,
            unionId: "u_" + oid,
            nickname: "桌面客户端微信测试用户",
          }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || "模拟扫码失败");
        await pollWechatSession(remoteUrl);
      } catch (e) {
        connWechatState.msgType = "err";
        connWechatState.msgText = e.message;
        renderConnModalBody();
      }
    };
  }

  const wxResetBtn = document.getElementById("connWxResetBtn");
  if (wxResetBtn) {
    wxResetBtn.onclick = () => {
      resetConnWechatState();
      renderConnModalBody();
    };
  }

  const wxSendSmsBtn = document.getElementById("connWxSendSmsBtn");
  if (wxSendSmsBtn) {
    wxSendSmsBtn.onclick = async () => {
      const remoteUrl = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      const phone = (document.getElementById("connWxBindPhoneInput")?.value || "").trim();
      if (!phone) {
        toast("请先输入手机号");
        return;
      }
      try {
        wxSendSmsBtn.disabled = true;
        const res = await fetch(remoteUrl + "/api/v1/portal/sms/send", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ phone, scene: "bind_phone" }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || "短信发送失败");
        connWechatState.msgType = "ok";
        connWechatState.msgText = data.devHint || `验证码已发送至 ${data.phoneMasked || phone}，5 分钟内有效`;
        connWechatState.smsCooldown = data.cooldownSec || 60;
        toast(connWechatState.msgText);
        if (connWechatState.smsTimer) clearInterval(connWechatState.smsTimer);
        connWechatState.smsTimer = setInterval(() => {
          connWechatState.smsCooldown = Math.max(0, connWechatState.smsCooldown - 1);
          const btn = document.getElementById("connWxSendSmsBtn");
          if (btn) {
            btn.disabled = connWechatState.smsCooldown > 0;
            btn.textContent = connWechatState.smsCooldown > 0 ? `${connWechatState.smsCooldown}s 后重发` : "获取验证码";
          }
          if (connWechatState.smsCooldown <= 0 && connWechatState.smsTimer) {
            clearInterval(connWechatState.smsTimer);
            connWechatState.smsTimer = null;
          }
        }, 1000);
        const btn = document.getElementById("connWxSendSmsBtn");
        if (btn) btn.textContent = `${connWechatState.smsCooldown}s 后重发`;
      } catch (e) {
        wxSendSmsBtn.disabled = false;
        toast(e.message);
      }
    };
  }

  const wxBindSubmitBtn = document.getElementById("connWxBindSubmitBtn");
  if (wxBindSubmitBtn) {
    wxBindSubmitBtn.onclick = async () => {
      const remoteUrl = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      const phone = (document.getElementById("connWxBindPhoneInput")?.value || "").trim();
      const smsCode = (document.getElementById("connWxBindSmsInput")?.value || "").trim();
      const password = document.getElementById("connWxBindPassInput")?.value || "";
      if (!phone || !smsCode) {
        toast("请填写手机号与短信验证码");
        return;
      }
      try {
        const clientMid = resolveClientMachineId();
        const res = await fetch(remoteUrl + "/api/v1/portal/auth/wechat/bind-phone", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Huahua-Machine-Id": clientMid,
          },
          body: JSON.stringify({
            bindToken: connWechatState.bindToken,
            phone,
            smsCode,
            password,
            machineId: clientMid,
          }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || "手机号绑定失败");
        await completeRemotePortalLogin(remoteUrl, data);
      } catch (e) {
        connWechatState.msgType = "err";
        connWechatState.msgText = e.message;
        renderConnModalBody();
      }
    };
  }

  const submitBtn = document.getElementById("submitAuthBtn");
  if (submitBtn) {
    submitBtn.onclick = async () => {
      const remoteUrl = document.getElementById("remoteUrlInput").value.trim().replace(/\/+$/, "");
      const username = document.getElementById("authUsernameInput").value.trim();
      const password = document.getElementById("authPasswordInput").value;
      const displayNameEl = document.getElementById("authDisplayInput");
      const displayName = displayNameEl ? displayNameEl.value.trim() : "";

      if (!remoteUrl) {
        toast("请填写远程服务器 URL");
        return;
      }
      try {
        const endpoint = authTab === "register" ? "/api/v1/auth/register" : "/api/v1/auth/login";
        const clientMid = resolveClientMachineId();
        const res = await fetch(remoteUrl + endpoint, {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Huahua-Machine-Id": clientMid,
          },
          body: JSON.stringify({ username, password, displayName, machineId: clientMid }),
        });
        const data = await res.json();
        if (!res.ok) {
          if (data.errorCode === "ACCOUNT_MACHINE_BOUND" || data.errorCode === "MACHINE_FROZEN") {
            toast(`⛔ ${data.error} (${data.errorCode})`);
          }
          throw new Error(data.error || "认证失败");
        }

        closeActiveRealtimeSockets();
        state.conn.mode = "remote";
        state.conn.remoteUrl = remoteUrl;
        state.conn.token = data.token;
        state.conn.user = data.user;
        saveConn();
        closeConnModal();
        toast(`欢迎回来，${data.user.displayName}！已通过 JWT 接入远程协作服务器`);
        await syncEngineAndWorkspace();
      } catch (e) {
        toast(e.message);
      }
    };
  }
}

function renderSidebar() {
  const nav = document.getElementById("sidebarNav");
  nav.innerHTML = "";
  const q = state.search.trim().toLowerCase();
  const grouped = new Map();
  for (const t of state.tools) {
    if (q && !t.name.toLowerCase().includes(q) && !t.group.toLowerCase().includes(q)) continue;
    if (!grouped.has(t.group)) grouped.set(t.group, []);
    grouped.get(t.group).push(t);
  }
  for (const [group, items] of grouped.entries()) {
    const g = document.createElement("div");
    g.className = "nav-group-label";
    g.textContent = group;
    nav.appendChild(g);
    for (const item of items) {
      const btn = document.createElement("button");
      btn.className = "nav-item" + (item.id === state.activeToolId ? " active" : "");
      let rightBadgeHtml = item.badge ? `<span class="nav-badge">${escHtml(item.badge)}</span>` : "";
      if (item.id === "team-chat") {
        const totals = computeTotalChatUnreads();
        if (totals.unread > 0) {
          rightBadgeHtml = `<span class="chat-unread-pill">${totals.hasMention ? "@ " : ""}${totals.unread > 99 ? "99+" : totals.unread}</span>`;
        }
      }
      btn.innerHTML = `<span>${item.icon}  ${escHtml(item.name)}</span>${rightBadgeHtml}`;
      btn.onclick = () => {
        if (item.id === state.activeToolId) return;
        navigateTo(item.id);
      };
      nav.appendChild(btn);
    }
  }
}

async function navigateTo(toolId) {
  state.activeToolId = toolId;
  const tool = state.tools.find((t) => t.id === toolId) || { id: "home", name: "工具首页" };
  document.getElementById("currentPageTitle").textContent = tool.name;
  renderSidebar();

  if (toolId !== "yingce-collab-canvas") {
    closeCollabWebSocket(true);
  }
  if (toolId !== "team-chat" && state.chatMainViewport) {
    state.chatMainViewport.destroy();
    state.chatMainViewport = null;
  }
  if (toolId === "team-chat" && state.chatDrawerOpen) {
    toggleGlobalChatDrawer(false);
  }
  cleanupM5ActiveTimers(toolId);
  updateGlobalChatIndicators();

  const vp = document.getElementById("workspaceViewport");
  // 1. 核心与商业及团队日常办公 (13 tools)
  if (toolId === "home") return renderHome(vp);
  if (toolId === "membership-center") return renderMembershipCenter(vp);
  if (toolId === "recharge-center") return renderRechargeCenter(vp);
  if (toolId === "yingce-collab-canvas") return renderCollabCanvas(vp);
  if (toolId === "team-chat") {
    return typeof window.renderM8TeamChat === "function" ? window.renderM8TeamChat(vp) : renderZeroLagChat(vp);
  }
  if (toolId === "personal-memo") return renderPersonalMemo(vp);
  if (toolId === "drama-metrics") return renderDramaMetrics(vp);
  if (toolId === "daily-work") return renderDailyWork(vp);
  if (toolId === "drama-registry") return renderDramaRegistry(vp);
  if (toolId === "review-workspace") return renderReviewWorkspace(vp);
  if (toolId === "cost-ledger" && typeof window.renderCostLedgerPage === "function") return window.renderCostLedgerPage(vp);
  if (toolId === "bug-feedback" && typeof window.renderBugFeedbackPage === "function") return window.renderBugFeedbackPage(vp);
  if (toolId === "nas-files" && typeof window.renderNasFilesPage === "function") return window.renderNasFilesPage(vp);
  if (toolId === "overseas-drama-ranking" && typeof window.renderM10OverseasRanking === "function") return window.renderM10OverseasRanking(vp);
  if (toolId === "skill-hub") return renderSkillHubPage(vp);

  // 2. 统一剪辑与视频成片中心 (12 tools)
  if (toolId === "series-workflow" && typeof window.renderSeriesWorkflowPage === "function") return window.renderSeriesWorkflowPage(vp, tool);
  if (EDITING_SUITE_TOOL_IDS.has(toolId)) return renderEditingSuiteTool(vp, tool);

  // 3. 831 助手与剧本中心 (6 tools)
  if (toolId === "831-episode-download") return render831EpisodeDownload(vp);
  if (toolId === "831-add-script") return render831AddScript(vp);
  if (toolId === "831-batch-analysis") return render831BatchAnalysis(vp);
  if (toolId === "831-script-download") return render831ScriptDownload(vp);
  if (toolId === "831-asset-upload" && typeof window.render831AssetUploadPage === "function") return window.render831AssetUploadPage(vp);
  if (toolId === "script-viewer") return renderScriptViewer(vp);

  // 4. AI 创作与配音音频 (8 tools)
  if (toolId === "combat-prompt") return renderCombatPrompt(vp);
  if (toolId === "bgm-recommender") return renderBgmRecommender(vp);
  if (toolId === "ai-manga-assistant") return renderAiMangaAssistant(vp);
  if (toolId === "cover-generator") return renderCoverGenerator(vp);
  if (toolId === "tts-studio") {
    return typeof window.renderM8TtsStudio === "function" ? window.renderM8TtsStudio(vp) : renderTtsStudio(vp);
  }
  if (toolId === "copywriting") return renderCopywriting(vp);
  if (toolId === "subtitle-removal") return renderSubtitleRemoval(vp);
  if (toolId === "audio-library") return renderAudioLibrary(vp);

  // 5. 桌宠、娱乐共享与系统管理 (4 tools)
  if (toolId === "desktop-pet") return renderDesktopPet(vp);
  if (toolId === "entertainment-suite") {
    return typeof window.renderM8EntertainmentSuite === "function" ? window.renderM8EntertainmentSuite(vp) : renderEntertainmentSuite(vp);
  }
  if (toolId === "usage-guide" && typeof window.renderUsageGuidePage === "function") return window.renderUsageGuidePage(vp);
  if (toolId === "admin-settings") return renderAdminSettings(vp);

  return renderHome(vp);
}

async function renderHome(vp) {
  await loadHomeStudioState();
  paintHomeWorkspace(vp);
}

async function renderMembershipCenter(vp) {
  const [m, licSt] = await Promise.all([refreshMembership(), refreshLicenseStatus({ silent: true })]);
  const isServerMode = Boolean(state.health && state.health.mode === "server");
  const activeLease = m.offlineLease || (m.user && m.user.activeOfflineLease) || null;
  let cachedLeaseJson = "";
  try {
    const rawCache = localStorage.getItem(STORAGE_CLOUD_LEASE_KEY);
    if (rawCache) {
      const parsed = JSON.parse(rawCache);
      if (parsed && parsed.lease) cachedLeaseJson = JSON.stringify(parsed.lease);
    }
  } catch (_) {}

  const rows = (m.ledgers || [])
    .map(
      (l) => `<tr>
      <td>${new Date(l.createdAt).toLocaleTimeString()}</td>
      <td><strong>${escHtml(l.type)}</strong></td>
      <td>${escHtml(l.scene || "-")}</td>
      <td>${l.deltaMicros >= 0 ? "+" : ""}${fmtPoints(l.deltaMicros, m.scale)}</td>
      <td>会员桶:${fmtPoints(l.subAfterMicros, m.scale)} / 永久桶:${fmtPoints(l.topupAfterMicros, m.scale)}</td>
      <td>${escHtml(l.note)}</td>
    </tr>`
    )
    .join("");

  const leaseCardHtml = isServerMode
    ? `
    <div class="card" style="margin-bottom:16px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3>🎫 云端防篡改离线会员权益租约 (Ed25519 签名签发)</h3>
          <p class="muted">为当前登录账号签发离线出差凭证（免费版有效期 7 天，月卡 / 年卡 / 团队旗舰版有效期 30 天），断网时本机微内核仍可验签识别 Pro/Studio 会员折扣与协作席位。</p>
        </div>
        <button class="btn btn-primary btn-sm" id="issueCloudLeaseBtn">🔏 签发离线租约并同步至本机</button>
      </div>
      <div class="muted" style="margin-top:8px;font-size:12px;">服务端验签公钥 (Ed25519)：<code>${escHtml(m.leasePublicKey || "-")}</code></div>
      <textarea id="issuedLeaseOutput" class="input-field hidden" rows="3" readonly style="margin-top:8px;font-family:Consolas,monospace;font-size:11.5px;"></textarea>
    </div>`
    : `
    <div class="card" style="margin-bottom:16px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3>🎫 本机离线会员权益租约 (OfflineLease 验签缓存)</h3>
          <p class="muted">登录过云端服务器后会自动同步会员租约至本机；也可在此手动粘贴云端签发的 <code>HHL1...</code> 凭证或 JSON 租约，出差断网依然保留 Pro/Studio 等级权益。</p>
        </div>
        ${activeLease ? `<button class="btn btn-sm" id="clearLocalLeaseBtn">清除本机缓存租约</button>` : ""}
      </div>
      ${
        activeLease
          ? `<div style="margin-top:10px;padding:10px 12px;border-radius:8px;background:var(--accent-soft);border:1px solid var(--accent);font-size:12.5px;">
              <strong>✅ 已生效云端离线租约：${escHtml(activeLease.planName)} (@${escHtml(activeLease.username)})</strong>
              <div class="muted" style="margin-top:4px;">
                签名算法：<code>${escHtml(activeLease.alg)}</code> · 算力折扣：<strong>${(Number(activeLease.discountBps || 10000) / 1000).toFixed(1)} 折</strong> ·
                并发上限：<strong>${activeLease.maxConcurrentTasks}</strong> · 协作上限：<strong>${activeLease.maxCollabEditors} 人</strong> ·
                到期时间：<code>${escHtml(new Date(activeLease.expiresAt * 1000).toLocaleString())}</code>
              </div>
            </div>`
          : `<div class="muted" style="margin-top:8px;font-size:12.5px;">当前未导入云端离线租约（默认使用本机账本等级）。</div>`
      }
      <div style="display:grid;grid-template-columns:1fr auto;gap:8px;margin-top:10px;align-items:start;">
        <input id="importLeaseInput" class="input-field" value="${escHtml(cachedLeaseJson)}" placeholder="粘贴云端签发的 HHL1... 离线凭证或完整 JSON 租约对象…" />
        <button class="btn btn-primary btn-sm" id="importLocalLeaseBtn">📥 验签导入本机</button>
      </div>
      <div style="display:grid;grid-template-columns:1fr auto;gap:8px;margin-top:8px;align-items:center;">
        <input id="trustedPubKeyInput" class="input-field" value="${escHtml(m.trustedLeasePublicKey || "")}" placeholder="可选：绑定受信任云端 Ed25519 公钥 (64位Hex，留空则首次导入自动锁定签发方公钥)" />
        <button class="btn btn-sm" id="saveTrustedPubKeyBtn">🔒 保存信任公钥</button>
      </div>
    </div>`;

  vp.innerHTML = `
    <div class="stat-row">
      <div class="stat-box">
        <div class="muted">当前订阅等级</div>
        <div class="stat-value">${escHtml(m.plan.name)}</div>
        <div class="muted">并发上限 ${m.plan.maxConcurrentTasks} 任务 · 协作上限 ${m.plan.maxCollabEditors} 人</div>
      </div>
      <div class="stat-box">
        <div class="muted">会员周期积分</div>
        <div class="stat-value">${fmtPoints(m.user.subAvailableMicros, m.scale)}</div>
        <div class="muted">扣费顺位 #1 (优先消耗有期限积分)</div>
      </div>
      <div class="stat-box">
        <div class="muted">充值永久积分</div>
        <div class="stat-value">${fmtPoints(m.user.topupAvailableMicros, m.scale)}</div>
        <div class="muted">扣费顺位 #2 (永不过期)</div>
      </div>
      <div class="stat-box">
        <div class="muted">本机自备 API Key (BYOK)</div>
        <div class="stat-value">${m.user.byokModeEnabled ? "已开启" : "未开启"}</div>
        <button class="btn btn-sm" id="toggleByokBtn">${m.user.byokModeEnabled ? "切换回平台积分算力" : "开启本机零积分模式"}</button>
      </div>
    </div>

    ${buildInlineMachineLicenseCardHtml(licSt, { idPrefix: "memPageLic", inModal: false })}

    ${leaseCardHtml}

    <div class="card" style="margin-bottom:16px;">
      <h3>⚡ 算力预扣冻结 -> 实际结算 / 失败秒退 实机演练</h3>
      <p class="muted">点击下方按钮直接测试底层双账本扣费状态机（自动套用当前会员折扣，优先扣减会员积分桶，不足部分自动跨桶扣减永久积分）：</p>
      <div style="display:flex;gap:10px;flex-wrap:wrap;margin-top:10px;">
        <button class="btn btn-primary" onclick="runConsumeDemo('canvas_ai_gen', false)">模拟【画布AI生成】预扣 10分 -> 实结 80% 退余量</button>
        <button class="btn" onclick="runConsumeDemo('831_video_gen', false)">模拟【831生视频】预扣 25分 -> 实结</button>
        <button class="btn" onclick="runConsumeDemo('video_inpaint', true)">模拟【去字幕任务报错】预扣 20分 -> 100% 原路秒退</button>
        <button class="btn" onclick="navigateTo('recharge-center')">前往五渠道充值 / 卡密兑换 →</button>
      </div>
    </div>

    <div class="card">
      <h3>📜 不可篡改双式积分流水账本（最近 30 条）</h3>
      <table class="table-clean">
        <thead>
          <tr><th>时间</th><th>动作</th><th>业务场景</th><th>变动</th><th>变动后双桶余额</th><th>备注说明</th></tr>
        </thead>
        <tbody>${rows || "<tr><td colspan='6'>暂无流水</td></tr>"}</tbody>
      </table>
    </div>
  `;

  document.getElementById("toggleByokBtn").onclick = async () => {
    await api("/api/v1/membership/byok", {
      method: "POST",
      body: JSON.stringify({ userId: effectiveUserId(), enabled: !m.user.byokModeEnabled }),
    });
    toast("BYOK 算力计费模式已更新");
    renderMembershipCenter(vp);
  };

  const issueBtn = document.getElementById("issueCloudLeaseBtn");
  if (issueBtn) {
    issueBtn.onclick = async () => {
      const leaseResp = await syncCloudLeaseToLocalKernel({ silent: false });
      if (!leaseResp || !leaseResp.lease) return;
      const outEl = document.getElementById("issuedLeaseOutput");
      const exported = JSON.stringify(leaseResp.lease);
      outEl.value = exported;
      outEl.classList.remove("hidden");
      try {
        await navigator.clipboard.writeText(exported);
        toast("🎫 已签发离线权益租约并复制到剪贴板！");
      } catch (_) {
        toast("🎫 已签发离线权益租约！");
      }
    };
  }

  const importBtn = document.getElementById("importLocalLeaseBtn");
  if (importBtn) {
    importBtn.onclick = async () => {
      const raw = document.getElementById("importLeaseInput").value.trim();
      const pubHex = document.getElementById("trustedPubKeyInput").value.trim();
      if (!raw) {
        toast("请先粘贴云端签发的离线租约凭证");
        return;
      }
      try {
        let payloadBody;
        if (raw.startsWith("{")) {
          const parsed = JSON.parse(raw);
          payloadBody = parsed.lease ? parsed : { lease: parsed, publicKey: pubHex || parsed.publicKey || "" };
        } else {
          payloadBody = { token: raw, publicKey: pubHex };
        }
        const res = await api("/api/v1/membership/lease/import", {
          method: "POST",
          body: JSON.stringify(payloadBody),
        });
        toast(`✅ 离线租约验签通过！当前已激活【${res.plan.name}】权益`);
        renderMembershipCenter(vp);
      } catch (e) {
        toast("❌ 租约验签拦截：" + e.message);
      }
    };
  }

  const savePubBtn = document.getElementById("saveTrustedPubKeyBtn");
  if (savePubBtn) {
    savePubBtn.onclick = async () => {
      try {
        const pubHex = document.getElementById("trustedPubKeyInput").value.trim();
        await api("/api/v1/membership/lease/config", {
          method: "POST",
          body: JSON.stringify({ trustedPublicKey: pubHex }),
        });
        toast(pubHex ? "已绑定本机信任的云端验签公钥" : "已清除固定公钥绑定");
        renderMembershipCenter(vp);
      } catch (e) {
        toast(e.message);
      }
    };
  }

  const clearLeaseBtn = document.getElementById("clearLocalLeaseBtn");
  if (clearLeaseBtn) {
    clearLeaseBtn.onclick = async () => {
      try {
        await api("/api/v1/membership/lease/config", {
          method: "POST",
          body: JSON.stringify({ clearLease: true }),
        });
        toast("已清除本机缓存的离线租约");
        renderMembershipCenter(vp);
      } catch (e) {
        toast(e.message);
      }
    };
  }
}

window.runConsumeDemo = async (scene, simulateFail) => {
  try {
    const res = await api("/api/v1/membership/consume-demo", {
      method: "POST",
      body: JSON.stringify({ userId: effectiveUserId(), scene, simulateFail }),
    });
    toast(res.action === "refunded" ? "模拟异常：已 100% 原路解冻退回积分！" : "预授权结算完成，多余预冻积分已自动退回！");
    await refreshMembership();
    if (state.activeToolId === "membership-center") {
      renderMembershipCenter(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast("扣费拦截：" + e.message);
  }
};

// =============================================================================
// Upgraded Recharge Center: All 5 Real Payment Gateways + Order Polling Modal
// =============================================================================
const FIVE_CHANNELS = [
  { id: "wechat_native", label: "微信扫码" },
  { id: "alipay", label: "支付宝" },
  { id: "epay", label: "易支付" },
  { id: "xunhupay", label: "虎皮椒" },
  { id: "zhifufm", label: "ZhiFuFM" },
];

async function renderRechargeCenter(vp) {
  const [m, licSt] = await Promise.all([refreshMembership(), refreshLicenseStatus({ silent: true })]);
  const providers = m.providers || [];
  const provMap = new Map(providers.map((p) => [p.id, p]));
  const sandboxEnabled = Boolean(m.sandboxEnabled);

  const channelBadges = FIVE_CHANNELS.map((ch) => {
    const info = provMap.get(ch.id);
    const ready = info && info.configured && info.enabled;
    return `<span class="status-tag ${ready ? "ok" : "warn"}" title="${ready ? `已加密启用 v${info.version}` : "管理员尚未在后台启用密钥"}">
      ${ch.label}：${ready ? `已启用 (v${info.version})` : "待配置密钥"}
    </span>`;
  }).join(" ");

  const cards = (m.products || [])
    .map(
      (p) => `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;">
          <h3>${escHtml(p.name)}</h3>
          ${p.badge ? `<span class="nav-badge">${escHtml(p.badge)}</span>` : ""}
        </div>
        <div class="stat-value" style="margin:8px 0;">¥ ${(p.amountFen / 100).toFixed(2)}</div>
        <p class="muted">到账 ${p.points}${p.bonusPoints ? ` + 赠 ${p.bonusPoints}` : ""} 积分 · ${p.kind === "membership" ? "立即升级会员折扣权益" : "计入永久积分桶"}</p>
        <div class="channel-btn-grid">
          ${FIVE_CHANNELS.map(
            (ch, idx) =>
              `<button class="btn ${idx === 0 ? "btn-primary" : ""} btn-sm" onclick="createAndPayOrder(${jsArg(p.id)}, ${jsArg(ch.id)})">${escHtml(ch.label)}</button>`
          ).join("")}
          ${
            sandboxEnabled
              ? `<button class="btn btn-sm" title="仅离线模式或管理员测试开关开启时可用" onclick="createAndPayOrder(${jsArg(p.id)}, 'local_sandbox')">🧪 沙盒体验</button>`
              : ""
          }
        </div>
      </div>`
    )
    .join("");

  const orderRows = (m.orders || [])
    .map(
      (o) => `<tr>
        <td><code>${escHtml(o.merchantOrderNo)}</code></td>
        <td>${escHtml(o.productName)}</td>
        <td><code>${escHtml(o.provider)}</code> ${o.providerConfigVersion ? `<span class="muted">v${o.providerConfigVersion}</span>` : ""}</td>
        <td>¥ ${(o.amountFen / 100).toFixed(2)}</td>
        <td><span class="status-tag ${o.status === "credited" ? "ok" : o.status === "pending" ? "warn" : "err"}">${escHtml(o.status)}</span></td>
        <td style="display:flex;gap:6px;flex-wrap:wrap;">
          ${
            o.status === "pending"
              ? `<button class="btn btn-sm" onclick="openOrderPayModalById(${jsArg(o.id)})">查看支付码 / 轮询</button>` +
                (sandboxEnabled && o.provider === "local_sandbox"
                  ? `<button class="btn btn-primary btn-sm" onclick="confirmSandboxOrder(${jsArg(o.id)})">沙盒回调入账</button>`
                  : "")
              : `<span class="muted">流水号 ${escHtml(o.providerTradeNo || "-")}</span>`
          }
        </td>
      </tr>`
    )
    .join("");

  vp.innerHTML = `
    ${buildInlineMachineLicenseCardHtml(licSt, { idPrefix: "rechPageLic", inModal: false })}

    <div class="card" style="margin-bottom:16px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;border-color:var(--accent);background:var(--accent-soft);">
      <div>
        <strong>🌐 双端统一支付已打通：支持 App 内直接支付 & 网页端 (<code>/portal</code>) 统一支付实时同步</strong>
        <div class="muted" style="margin-top:4px;">无论是桌面客户端还是浏览器网页端下单，同一账号充值订单、会员等级与双账本积分均实时同步到账。</div>
      </div>
      <button class="btn btn-primary btn-sm" type="button" onclick="openWebPortalEntry('/portal')">🌐 打开网页门户 / 网页收银台 (/portal)</button>
    </div>

    <div class="card" style="margin-bottom:16px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div>
        <strong>🔐 五大真实支付渠道网关状态：</strong>
        <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:6px;">${channelBadges}</div>
      </div>
      <button class="btn btn-sm" onclick="navigateTo('admin-settings')">⚙ 前往配置支付渠道密钥</button>
    </div>

    <div class="grid-cards" style="margin-bottom:18px;">${cards}</div>

    <div class="card" style="margin-bottom:18px;">
      <h3>🎟 卡密兑换码激活</h3>
      <div style="display:flex;gap:10px;margin-top:10px;flex-wrap:wrap;">
        <input id="redeemCodeInput" class="input-field" value="" placeholder="请输入管理员发放的充值卡密或会员兑换码…" />
        <button class="btn btn-primary" id="redeemSubmitBtn">立即兑换入账</button>
        <button class="btn" id="genAdminCodeBtn">管理员生成新卡密</button>
      </div>
    </div>

    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
        <h3>🧾 充值订单与异步验签回调箱</h3>
        <button class="btn btn-sm" id="manualRefreshOrdersBtn">↻ 刷新订单状态</button>
      </div>
      <table class="table-clean">
        <thead><tr><th>商户订单号</th><th>商品名称</th><th>支付渠道 & 密钥版本</th><th>实付金额</th><th>状态</th><th>收银台 / 回调核销</th></tr></thead>
        <tbody>${orderRows || "<tr><td colspan='6'>暂无充值订单，点击上方任一套餐渠道按钮即可发起下单</td></tr>"}</tbody>
      </table>
    </div>
  `;

  document.getElementById("manualRefreshOrdersBtn").onclick = () => renderRechargeCenter(vp);

  document.getElementById("redeemSubmitBtn").onclick = async () => {
    try {
      const code = document.getElementById("redeemCodeInput").value;
      const res = await api("/api/v1/membership/redeem", {
        method: "POST",
        body: JSON.stringify({ userId: effectiveUserId(), code }),
      });
      toast(`兑换成功！已入账 ${fmtPoints(res.grantedMicros, m.scale)} 永久积分`);
      renderRechargeCenter(vp);
    } catch (e) {
      toast(e.message);
    }
  };

  document.getElementById("genAdminCodeBtn").onclick = async () => {
    try {
      const res = await api("/api/v1/membership/redeem/generate", {
        method: "POST",
        body: JSON.stringify({ points: 888, note: "管理员生成卡密" }),
      });
      document.getElementById("redeemCodeInput").value = res.code;
      toast("已生成 888 积分新卡密并填入输入框：" + res.code);
    } catch (e) {
      toast(e.message);
    }
  };
}

window.createAndPayOrder = async (productId, provider) => {
  try {
    const res = await api("/api/v1/membership/order/create", {
      method: "POST",
      body: JSON.stringify({ userId: effectiveUserId(), productId, provider }),
    });
    await refreshMembership();
    if (state.activeToolId === "recharge-center") {
      renderRechargeCenter(document.getElementById("workspaceViewport"));
    }
    openOrderPayModal(res.order);
  } catch (e) {
    toast(e.message);
  }
};

window.openOrderPayModalById = async (orderId) => {
  try {
    const res = await api(`/api/v1/payment/orders/${encodeURIComponent(orderId)}`);
    openOrderPayModal(res.order);
  } catch (e) {
    toast(e.message);
  }
};

function renderPaymentQrImgHtml(order) {
  const qrContent = String((order && (order.payCodeUrl || order.merchantOrderNo)) || "").trim();
  const qrSvg = order && typeof order.qrSvg === "string" ? order.qrSvg.trim() : "";
  const qrImageDataUrl = order && typeof order.qrImageDataUrl === "string" ? order.qrImageDataUrl.trim() : "";

  let imgSrc = "";
  if (qrImageDataUrl && /^data:image\/(png|jpeg|webp|svg\+xml);/i.test(qrImageDataUrl)) {
    imgSrc = qrImageDataUrl;
  } else if (qrSvg && /<svg[\s>]/i.test(qrSvg)) {
    imgSrc = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(qrSvg)}`;
  } else if (qrContent) {
    imgSrc = buildAuthMediaUrl(`/api/v1/payment/qr?text=${encodeURIComponent(qrContent)}`);
  }

  if (!imgSrc) {
    return `<div class="muted" style="padding:18px 12px;">暂未获取到可扫描的支付二维码内容，请刷新订单或点击下方收银台链接完成支付。</div>`;
  }

  return `<img class="pay-qr-img" src="${escHtml(imgSrc)}" alt="标准收款二维码" width="188" height="188" style="width:188px;height:188px;display:inline-block;background:#fff;border-radius:8px;padding:6px;border:1px solid var(--border);object-fit:contain;" onerror="this.onerror=null;this.style.display='none';if(this.nextElementSibling)this.nextElementSibling.style.display='block';" /><div class="muted" style="display:none;padding:12px;font-size:12px;">⚠️ 二维码图像加载失败，请点击下方「复制支付链接/码串」或「打开收银台页面」完成支付。</div>`;
}

function stopPayPolling() {
  if (state.payPollTimer) {
    clearInterval(state.payPollTimer);
    state.payPollTimer = null;
  }
}

function closePayModal() {
  stopPayPolling();
  document.getElementById("payModalBackdrop").classList.add("hidden");
}

function openOrderPayModal(order) {
  stopPayPolling();
  const backdrop = document.getElementById("payModalBackdrop");
  backdrop.classList.remove("hidden");
  paintOrderPayModal(order);

  if (order.status === "pending") {
    state.payPollTimer = setInterval(async () => {
      try {
        const res = await api(`/api/v1/payment/orders/${encodeURIComponent(order.id)}`, { skipAuthPrompt: true });
        if (res.order) {
          paintOrderPayModal(res.order);
          if (res.order.status === "credited") {
            stopPayPolling();
            toast(`🎉 支付异步回调验签入账成功！订单 ${res.order.merchantOrderNo} 已发放权益`);
            await refreshMembership();
            if (state.activeToolId === "recharge-center") {
              renderRechargeCenter(document.getElementById("workspaceViewport"));
            }
          }
        }
      } catch (_) {}
    }, 3000);
  }
}

function paintOrderPayModal(order) {
  const body = document.getElementById("payModalBody");
  const isHttpLink = /^https?:\/\//i.test(order.payCodeUrl || "");
  const notifyUrl = `${apiBase() || location.origin}/api/v1/payment/notify/${order.provider}`;
  const sandboxAllowed = state.membership && state.membership.sandboxEnabled && order.provider === "local_sandbox";

  body.innerHTML = `
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
      <div>
        <div class="muted">商品套餐：<strong>${escHtml(order.productName)}</strong></div>
        <div class="muted">商户订单号：<code>${escHtml(order.merchantOrderNo)}</code> · 锁定配置版本：<code>v${order.providerConfigVersion || 1}</code></div>
      </div>
      <div class="stat-value">¥ ${(order.amountFen / 100).toFixed(2)}</div>
    </div>

    <div class="qr-box">
      <div style="margin-bottom:8px;font-weight:700;">
        渠道：<code>${escHtml(order.provider)}</code> · 模式：<code>${escHtml(order.checkoutMode || "qr_code")}</code> ·
        状态：<span class="status-tag ${order.status === "credited" ? "ok" : "warn"}">${order.status === "credited" ? "✅ 已验签入账" : "⏳ 等待支付回调轮询中 (每3秒自动刷新)…"}</span>
      </div>
      <div style="margin:8px 0;">${renderPaymentQrImgHtml(order)}</div>
      <div class="muted" style="word-break:break-all;font-size:11.5px;margin-top:6px;">
        支付凭证/地址：<code>${escHtml(order.payCodeUrl)}</code>
      </div>
      <div style="display:flex;justify-content:center;gap:8px;margin-top:10px;flex-wrap:wrap;">
        <button class="btn btn-sm" id="copyPayUrlBtn">📋 复制支付链接/码串</button>
        ${isHttpLink ? `<a class="btn btn-primary btn-sm" href="${escHtml(order.payCodeUrl)}" target="_blank" rel="noopener" style="text-decoration:none;">↗ 打开收银台页面</a>` : ""}
        <button class="btn btn-sm" id="pollOnceBtn">↻ 立即查单刷新</button>
        ${sandboxAllowed && order.status === "pending" ? `<button class="btn btn-primary btn-sm" onclick="confirmSandboxOrder(${jsArg(order.id)})">🧪 触发本机沙盒到账</button>` : ""}
      </div>
    </div>

    <div class="muted" style="font-size:11.5px;">
      异步验签回调地址：<code>${escHtml(notifyUrl)}</code>
    </div>
  `;

  document.getElementById("copyPayUrlBtn").onclick = async () => {
    try {
      await navigator.clipboard.writeText(order.payCodeUrl || "");
      toast("已复制支付链接/二维码内容");
    } catch (_) {
      toast("支付地址：" + (order.payCodeUrl || ""));
    }
  };
  document.getElementById("pollOnceBtn").onclick = async () => {
    const res = await api(`/api/v1/payment/orders/${encodeURIComponent(order.id)}`);
    paintOrderPayModal(res.order);
    toast(`当前订单状态：${res.order.status}`);
  };
}

window.confirmSandboxOrder = async (orderId) => {
  try {
    const res = await api("/api/v1/membership/order/confirm", {
      method: "POST",
      body: JSON.stringify({ orderId }),
    });
    toast("沙盒体验回调完成！会员权益与积分已实时入账！");
    if (res.order) paintOrderPayModal(res.order);
    stopPayPolling();
    await refreshMembership();
    if (state.activeToolId === "recharge-center") {
      renderRechargeCenter(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast(e.message);
  }
};

// =============================================================================
// Admin Console: 5-Channel AES-GCM Configs + User Management & Instant Revoke
// =============================================================================
async function renderAdminSettings(vp) {
  let provRes, usersRes, notifRes, licListRes, accSrvRes;
  try {
    [provRes, usersRes, notifRes, licListRes, accSrvRes] = await Promise.all([
      api("/api/v1/admin/payment/providers"),
      api("/api/v1/admin/users"),
      api("/api/v1/admin/payment/notifications"),
      api("/api/v1/admin/licenses/list"),
      api("/api/v1/admin/account-server/config"),
    ]);
  } catch (e) {
    vp.innerHTML = `
      <div class="card">
        <h3>🔒 需要管理员权限</h3>
        <p class="muted">访问「管理员后台 & 环境设置」需要管理员身份（错误：${escHtml(e.message)}）。</p>
        <button class="btn btn-primary btn-sm" onclick="openConnModal()">切换管理员账号登录</button>
      </div>
    `;
    return;
  }

  const providers = provRes.providers || [];
  const activeProv = providers.find((p) => p.id === state.activeAdminProviderId) || providers[0];
  if (activeProv) state.activeAdminProviderId = activeProv.id;

  const provTabs = providers
    .map(
      (p) => `<button class="${p.id === state.activeAdminProviderId ? "active" : ""}" onclick="switchAdminProvider(${jsArg(p.id)})">
        ${escHtml(p.id)} ${p.configured ? (p.enabled ? `✅v${p.version}` : `⏸v${p.version}`) : ""}
      </button>`
    )
    .join("");

  const fieldsHtml = activeProv
    ? (activeProv.fields || [])
        .map((f) => {
          const maskedVal = (activeProv.maskedValues && activeProv.maskedValues[f.key]) || "";
          const hasSec = Boolean(activeProv.hasSecrets && activeProv.hasSecrets[f.key]);
          const isMultiline = /Key$/i.test(f.key) && (f.key.includes("Private") || f.key.includes("Public") || f.key === "privateKey");
          if (f.secret) {
            const ph = hasSec
              ? `已加密存储 (${maskedVal}) — 留空保持原密钥不变，输入新值则轮换密钥`
              : f.placeholder || "请输入密钥 (将使用服务端主密钥 AES-256-GCM 加密存储)";
            return `<div class="form-row">
              <label>${escHtml(f.label)} ${f.required ? "<span style='color:#dc2626'>*</span>" : ""} ${hasSec ? `<span class="status-tag ok">已加密: ${escHtml(maskedVal)}</span>` : ""}</label>
              ${
                isMultiline
                  ? `<textarea class="input-field admin-cfg-input" data-cfg-key="${escHtml(f.key)}" rows="3" placeholder="${escHtml(ph)}"></textarea>`
                  : `<input type="password" class="input-field admin-cfg-input" data-cfg-key="${escHtml(f.key)}" placeholder="${escHtml(ph)}" />`
              }
            </div>`;
          }
          return `<div class="form-row">
            <label>${escHtml(f.label)} ${f.required ? "<span style='color:#dc2626'>*</span>" : ""}</label>
            ${
              isMultiline
                ? `<textarea class="input-field admin-cfg-input" data-cfg-key="${escHtml(f.key)}" rows="3" placeholder="${escHtml(f.placeholder || "")}">${escHtml(maskedVal)}</textarea>`
                : `<input class="input-field admin-cfg-input" data-cfg-key="${escHtml(f.key)}" value="${escHtml(maskedVal)}" placeholder="${escHtml(f.placeholder || "")}" />`
            }
          </div>`;
        })
        .join("")
    : "";

  const userRows = (usersRes.users || [])
    .map(
      (u) => `<tr>
        <td><strong>${escHtml(u.username)}</strong></td>
        <td>${escHtml(u.displayName)}</td>
        <td><code>${escHtml(u.role)}</code></td>
        <td><span class="status-tag ${u.status === "active" ? "ok" : "err"}">${escHtml(u.status)}</span></td>
        <td><code>v${u.tokenVersion}</code></td>
        <td>${escHtml(u.revokeReason || "-")}</td>
        <td style="display:flex;gap:6px;flex-wrap:wrap;">
          ${
            u.id === "local-admin"
              ? `<span class="muted">本机默认</span>`
              : u.status === "active"
                ? `<button class="btn btn-danger btn-sm" onclick="revokeUserAction(${jsArg(u.id)}, 'revoke')">⚡ 秒级撤销账号</button>
                   <button class="btn btn-sm" onclick="revokeUserAction(${jsArg(u.id)}, 'rotate_token')">轮换令牌</button>`
                : `<button class="btn btn-primary btn-sm" onclick="revokeUserAction(${jsArg(u.id)}, 'restore')">恢复启用</button>`
          }
        </td>
      </tr>`
    )
    .join("");

  const notifRows = (notifRes.notifications || [])
    .slice(0, 15)
    .map(
      (n) => `<tr>
        <td>${new Date(n.createdAt).toLocaleTimeString()}</td>
        <td><code>${escHtml(n.providerId)}</code> ${n.providerConfigVersion ? `v${n.providerConfigVersion}` : ""}</td>
        <td><code>${escHtml(n.merchantOrderNo || "-")}</code></td>
        <td>${n.amountFen ? "¥ " + (n.amountFen / 100).toFixed(2) : "-"}</td>
        <td><span class="status-tag ${n.status === "processed" || n.status === "duplicate" ? "ok" : "err"}">${escHtml(n.status)}</span></td>
        <td class="muted">${escHtml(n.error || n.providerTradeNo || "验签入账成功")}</td>
      </tr>`
    )
    .join("");

  const licPolicy = (licListRes && licListRes.policy) || { defaultMachineFreeUses: 10, enforceSingleMachinePerAccount: false };
  const licItems = (licListRes && licListRes.licenses) || [];
  const machItems = (licListRes && licListRes.machines) || [];
  const accBindings = (licListRes && licListRes.accountBindings) || [];
  const accSrvCfg = (accSrvRes && accSrvRes.config) || { mode: "builtin", serverUrl: "", appId: "", hasAppSecret: false, appSecretMasked: "", acceptIncomingSignedRequests: true, timeoutMs: 5000 };

  const licenseRows = licItems
    .slice(0, 50)
    .map(
      (l) => `<tr>
        <td><code style="user-select:text;">${escHtml(l.code)}</code></td>
        <td><code>${escHtml(l.planType)}</code> ${l.planType === "uses_pack" ? `(${l.remainingUses}/${l.grantUses}次)` : l.durationDays ? `(${l.durationDays}天)` : "(永久)"}</td>
        <td>${l.grantPoints ? `+${l.grantPoints}积分 ` : ""}${l.grantTier ? `<code>${escHtml(l.grantTier)}</code>` : "-"}</td>
        <td>${l.boundMachineId ? `<code style="user-select:text;">${escHtml(l.boundMachineId)}</code>` : `<span class="muted">未绑定</span>`}</td>
        <td>${l.boundUserId ? `<code>${escHtml(l.boundUserId)}</code>` : "-"}</td>
        <td><code>${l.unbindCount || 0}/${l.maxUnbinds || 3}</code></td>
        <td><span class="status-tag ${l.revoked ? "err" : l.boundMachineId ? "ok" : "warn"}">${l.revoked ? "已吊销" : l.boundMachineId ? "已激活绑定" : "待激活"}</span></td>
        <td style="display:flex;gap:6px;flex-wrap:wrap;">
          ${l.boundMachineId && !l.revoked ? `<button class="btn btn-primary btn-sm" onclick="adminUnbindLicenseCode(${jsArg(l.code)}, false)">🔓 一键解绑换机</button>` : ""}
          ${!l.revoked ? `<button class="btn btn-danger btn-sm" onclick="adminUnbindLicenseCode(${jsArg(l.code)}, true)">吊销</button>` : ""}
        </td>
      </tr>`
    )
    .join("");

  const machineRows = machItems
    .slice(0, 50)
    .map(
      (m) => `<tr>
        <td><code style="user-select:text;">${escHtml(m.machineId)}</code></td>
        <td>${escHtml(m.deviceLabel || "-")} <span class="muted">${escHtml(m.lastIp || "")}</span></td>
        <td><strong>${m.freeRemaining}</strong> / ${m.freeTotal} <span class="muted">(已用 ${m.freeUsed})</span></td>
        <td>${m.boundLicenseCode ? `<code>${escHtml(m.boundLicenseCode)}</code>` : `<span class="muted">无</span>`}</td>
        <td><span class="status-tag ${m.status === "frozen" ? "err" : "ok"}">${m.status === "frozen" ? "已冻结" : "正常"}</span></td>
        <td style="display:flex;gap:6px;flex-wrap:wrap;">
          <button class="btn btn-sm" onclick="adminAdjustMachine(${jsArg(m.machineId)}, { addFreeUses: 5 })">+5次免费</button>
          <button class="btn btn-sm" onclick="adminAdjustMachine(${jsArg(m.machineId)}, { resetFreeUsed: true })">重置已用</button>
          <button class="btn btn-sm" onclick="adminPromptSetMachineQuota(${jsArg(m.machineId)}, ${Number(m.freeTotal || 10)})">改配额</button>
          <button class="btn ${m.status === "frozen" ? "btn-primary" : "btn-danger"} btn-sm" onclick="adminAdjustMachine(${jsArg(m.machineId)}, { status: ${jsArg(m.status === "frozen" ? "active" : "frozen")} })">
            ${m.status === "frozen" ? "解冻设备" : "冻结设备"}
          </button>
          ${m.boundLicenseCode ? `<button class="btn btn-sm" onclick="adminUnbindMachineId(${jsArg(m.machineId)})">解绑卡密</button>` : ""}
        </td>
      </tr>`
    )
    .join("");

  const accBindRows = accBindings
    .map(
      (b) => `<tr>
        <td><strong>${escHtml(b.username || b.userId)}</strong> (<code>${escHtml(b.userId)}</code>)</td>
        <td>${b.boundMachineId ? `<code style="user-select:text;">${escHtml(b.boundMachineId)}</code>` : `<span class="muted">已解绑待重绑</span>`}</td>
        <td><code>${b.unbindCount || 0}</code></td>
        <td>${b.boundMachineId ? `<button class="btn btn-sm" onclick="adminUnbindAccountMachine(${jsArg(b.userId)})">🔓 解绑账号单机锁</button>` : "-"}</td>
      </tr>`
    )
    .join("");

  vp.innerHTML = `
    <div class="card" style="margin-bottom:16px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:12px;">
      <div>
        <h3>🛡 内核运行模式与支付安全策略</h3>
        <div class="muted">
          当前引擎模式：<code>${escHtml(provRes.mode)}</code> ·
          异步回调根地址：<code>${escHtml(provRes.notifyBaseUrl)}{provider}</code> ·
          主密钥存储：<code>AES-256-GCM 已激活</code>
        </div>
      </div>
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <button class="btn btn-primary btn-sm" onclick="openYingcePluginsModal()">🔌 影策模型插件与算力渠道密钥</button>
        ${
          provRes.mode === "server"
            ? `<button class="btn btn-sm" id="toggleServerSandboxBtn">
                 ${provRes.sandboxEnabled ? "⚠️ 关闭服务器沙盒测试开关 (推荐生产关闭)" : "开启服务器沙盒测试开关 (仅管理员联调)"}
               </button>`
            : `<span class="status-tag ok">本机离线模式 (默认允许沙盒演练)</span>`
        }
      </div>
    </div>

    <div class="card" style="margin-bottom:18px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-bottom:12px;">
        <div>
          <h3>🔑 一机一码制码与设备解绑管理 (One-Machine-One-Code & 每机免费次数引擎)</h3>
          <div class="muted">支持批量生成卡密、异机拦截核验、一键解绑换机、动态调整全局/单机免费试用次数及账号单机登录强绑定。</div>
        </div>
        <div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;">
          <label style="font-size:12.5px;display:flex;align-items:center;gap:6px;">
            全局默认每机免费次数：
            <input id="adminDefaultFreeUsesInput" type="number" min="0" max="100000" class="input-field" style="width:86px;padding:4px 8px;" value="${Number(licPolicy.defaultMachineFreeUses ?? 10)}" />
          </label>
          <label style="font-size:12.5px;display:flex;align-items:center;gap:6px;font-weight:700;cursor:pointer;">
            <input type="checkbox" id="adminEnforceSingleMachChk" ${licPolicy.enforceSingleMachinePerAccount ? "checked" : ""} />
            开启账号强绑单机登录 (enforceSingleMachinePerAccount)
          </label>
          <button class="btn btn-primary btn-sm" id="saveGlobalLicensePolicyBtn">💾 保存全局策略</button>
        </div>
      </div>

      <div style="padding:12px;background:var(--surface);border:1px solid var(--border);border-radius:10px;margin-bottom:14px;">
        <strong>✨ 一键批量生成一机一码激活卡密</strong>
        <div style="display:grid;grid-template-columns:95px 150px 115px 115px 150px 1fr auto;gap:8px;margin-top:8px;align-items:center;">
          <input id="genLicCount" type="number" min="1" max="500" value="5" class="input-field" title="生成数量" placeholder="数量" />
          <select id="genLicPlanType" class="input-field">
            <option value="perpetual">永久授权 (perpetual)</option>
            <option value="days_30">月卡 30天 (days_30)</option>
            <option value="days_365" selected>年卡 365天 (days_365)</option>
            <option value="uses_pack">按次包 (uses_pack)</option>
          </select>
          <input id="genLicGrantUses" type="number" min="0" value="0" class="input-field" title="按次授权次数 (仅 uses_pack 必填)" placeholder="授权次数" />
          <input id="genLicGrantPoints" type="number" min="0" value="500" class="input-field" title="首次激活附赠积分" placeholder="附赠积分" />
          <select id="genLicGrantTier" class="input-field" title="首次激活自动升级会员等级">
            <option value="">不附赠会员等级</option>
            <option value="pro_monthly">附赠个人月卡</option>
            <option value="pro_yearly" selected>附赠个人年卡</option>
            <option value="studio_flagship">附赠团队旗舰版</option>
          </select>
          <input id="genLicNote" class="input-field" placeholder="批次备注（如：代理商首批年卡）" />
          <button class="btn btn-primary" id="adminGenLicensesBtn">+ 批量制码</button>
        </div>
        ${
          state.lastGeneratedCodes && state.lastGeneratedCodes.length
            ? `<div style="margin-top:10px;">
                <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:4px;">
                  <span class="muted" style="font-size:12px;">刚生成的 ${state.lastGeneratedCodes.length} 张一机一码卡密：</span>
                  <button class="btn btn-sm" id="copyBatchCodesBtn">📋 一键复制全部卡密</button>
                </div>
                <textarea class="input-field" rows="3" readonly style="font-family:Consolas,monospace;font-size:12px;user-select:text;">${escHtml(state.lastGeneratedCodes.join("\n"))}</textarea>
              </div>`
            : ""
        }
      </div>

      <h4 style="margin:10px 0 6px;">🎟 一机一码卡密与绑定台账 (${licItems.length})</h4>
      <table class="table-clean" style="margin-bottom:14px;">
        <thead><tr><th>激活码</th><th>套餐类型</th><th>激活附赠权益</th><th>绑定机器码</th><th>绑定用户</th><th>解绑次数</th><th>状态</th><th>管理操作</th></tr></thead>
        <tbody>${licenseRows || "<tr><td colspan='8'>暂无激活码记录</td></tr>"}</tbody>
      </table>

      <h4 style="margin:12px 0 6px;">🖥 设备机器码与免费试用台账 (${machItems.length})</h4>
      <table class="table-clean">
        <thead><tr><th>设备机器码 (machineId)</th><th>设备标识 / 最近IP</th><th>免费剩余 / 总次数</th><th>已绑激活码</th><th>设备状态</th><th>配额 / 冻结 / 解绑管控</th></tr></thead>
        <tbody>${machineRows || "<tr><td colspan='6'>暂无设备上报记录</td></tr>"}</tbody>
      </table>

      ${
        accBindings.length
          ? `<h4 style="margin:12px 0 6px;">🔒 账号单机登录绑定记录 (${accBindings.length})</h4>
             <table class="table-clean">
               <thead><tr><th>账号</th><th>当前绑定机器码</th><th>累计换机次数</th><th>操作</th></tr></thead>
               <tbody>${accBindRows}</tbody>
             </table>`
          : ""
      }
    </div>

    <div class="card" style="margin-bottom:18px;">
      <h3>🌐 外部账号管理服务器对接设置 (标准双向 HMAC-SHA256 协议)</h3>
      <p class="muted">支持对接您自研的外部账号与一机一码管理服务器（详细协议与建表 SQL 见 <code>docs/ACCOUNT_LICENSE_SERVER_SPEC.md</code>）。App Secret 采用 AES-256-GCM 加密持久化保存，绝不明文回显。</p>
      <div style="display:grid;grid-template-columns:240px 1fr 220px;gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>核验运行模式</label>
          <select id="accSrvModeSelect" class="input-field">
            <option value="builtin" ${accSrvCfg.mode === "builtin" ? "selected" : ""}>内置服务 (builtin · 默认)</option>
            <option value="remote" ${accSrvCfg.mode === "remote" ? "selected" : ""}>远程自研账号服务器 (remote)</option>
            <option value="hybrid_fallback" ${accSrvCfg.mode === "hybrid_fallback" ? "selected" : ""}>混合容灾 (hybrid_fallback · 断网租约)</option>
          </select>
        </div>
        <div class="form-row">
          <label>外部账号服务器地址 (Server URL)</label>
          <input id="accSrvUrlInput" class="input-field" value="${escHtml(accSrvCfg.serverUrl || "")}" placeholder="例如 https://auth.example.com" />
        </div>
        <div class="form-row">
          <label>请求超时 (ms)</label>
          <input id="accSrvTimeoutInput" type="number" min="500" max="30000" class="input-field" value="${Number(accSrvCfg.timeoutMs || 5000)}" />
        </div>
      </div>
      <div style="display:grid;grid-template-columns:1fr 1fr auto;gap:10px;align-items:end;margin-top:4px;">
        <div class="form-row" style="margin-bottom:0;">
          <label>App ID (X-Huahua-App-Id)</label>
          <input id="accSrvAppIdInput" class="input-field" value="${escHtml(accSrvCfg.appId || "")}" placeholder="例如 hh_studio_app_01" />
        </div>
        <div class="form-row" style="margin-bottom:0;">
          <label>App Secret ${accSrvCfg.hasAppSecret ? `<span class="status-tag ok">已加密保存 (${escHtml(accSrvCfg.appSecretMasked)})</span>` : ""}</label>
          <input id="accSrvSecretInput" type="password" class="input-field" placeholder="${accSrvCfg.hasAppSecret ? "已加密存储 (******) — 留空保持原密钥，输入新值则更新" : "输入与外部账号服约定的 HMAC-SHA256 密钥"}" />
        </div>
        <label style="display:flex;align-items:center;gap:6px;padding-bottom:8px;font-size:12.5px;cursor:pointer;">
          <input type="checkbox" id="accSrvAcceptInboundChk" ${accSrvCfg.acceptIncomingSignedRequests !== false ? "checked" : ""} />
          允许本节点接收外部签名请求
        </label>
      </div>
      <div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-top:12px;">
        <button class="btn btn-primary" id="saveAccSrvCfgBtn">🔐 加密保存外部账号服配置</button>
        <button class="btn" id="testAccSrvConnBtn">⚡ 一键握手联调测试 (双向 HMAC 验签)</button>
        <span class="muted" style="font-size:12px;">${escHtml(state.accountServerTestResult || (accSrvCfg.lastSyncAt ? `最近同步：${accSrvCfg.lastSyncAt} (${accSrvCfg.lastSyncOk ? "成功" : accSrvCfg.lastSyncError})` : ""))}</span>
      </div>
    </div>

    <div class="card" style="margin-bottom:18px;">
      <h3>💳 五大支付渠道配置中心 (AES-256-GCM 加密存储 · 不可变版本锁定)</h3>
      <div class="seg-tabs" style="margin-top:10px;">${provTabs}</div>
      ${
        activeProv
          ? `
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;padding:10px 12px;background:var(--surface);border-radius:10px;border:1px solid var(--border);">
          <div>
            <strong>${escHtml(activeProv.name)}</strong> <span class="nav-badge">${escHtml(activeProv.badge)}</span>
            <div class="muted" style="margin-top:3px;">
              当前版本：<code>${activeProv.configured ? "v" + activeProv.version : "未配置"}</code> ·
              配置摘要：<code>${activeProv.configDigest ? activeProv.configDigest.slice(0, 16) + "…" : "-"}</code> ·
              回调地址：<code>${escHtml(provRes.notifyBaseUrl + activeProv.id)}</code>
            </div>
          </div>
          <label style="display:flex;align-items:center;gap:6px;font-weight:700;cursor:pointer;">
            <input type="checkbox" id="adminProvEnabledChk" ${activeProv.enabled || !activeProv.configured ? "checked" : ""} />
            启用该充值渠道
          </label>
        </div>
        ${fieldsHtml}
        <button class="btn btn-primary" id="saveProviderCfgBtn">🔐 AES-256-GCM 加密保存并生成新版本 (v${(activeProv.version || 0) + 1})</button>
      `
          : ""
      }
    </div>

    <div class="card" style="margin-bottom:18px;">
      <h3>👥 团队账号权限管理与一键秒级撤销 (HTTP + WebSocket 即刻失效)</h3>
      <div style="display:grid;grid-template-columns:1fr 1fr 1fr 140px auto;gap:8px;margin:12px 0;align-items:center;">
        <input id="newAccUsername" class="input-field" placeholder="新账号用户名" />
        <input id="newAccDisplay" class="input-field" placeholder="成员昵称 (如: 特效师小王)" />
        <input id="newAccPassword" type="password" class="input-field" placeholder="初始登录密码 (>=6位)" />
        <select id="newAccRole" class="input-field">
          <option value="member">普通成员 (member)</option>
          <option value="admin">管理员 (admin)</option>
        </select>
        <button class="btn btn-primary" id="createAccBtn">+ 创建账号</button>
      </div>
      <table class="table-clean">
        <thead><tr><th>用户名</th><th>昵称</th><th>角色</th><th>状态</th><th>令牌版本</th><th>撤销说明</th><th>秒级权限管控</th></tr></thead>
        <tbody>${userRows || "<tr><td colspan='7'>暂无团队账号</td></tr>"}</tbody>
      </table>
    </div>

    <div class="card">
      <h3>📡 支付异步回调验签收件箱审计 (最近 15 条)</h3>
      <table class="table-clean">
        <thead><tr><th>时间</th><th>渠道 & 版本</th><th>商户订单号</th><th>核验金额</th><th>处理状态</th><th>审计详情 / 流水号</th></tr></thead>
        <tbody>${notifRows || "<tr><td colspan='6'>暂无异步回调记录</td></tr>"}</tbody>
      </table>
    </div>
  `;

  const sbBtn = document.getElementById("toggleServerSandboxBtn");
  if (sbBtn) {
    sbBtn.onclick = async () => {
      await api("/api/v1/admin/payment/sandbox", {
        method: "POST",
        body: JSON.stringify({ enabled: !provRes.sandboxEnabled }),
      });
      toast("服务器沙盒测试开关已更新");
      renderAdminSettings(vp);
    };
  }

  const saveCfgBtn = document.getElementById("saveProviderCfgBtn");
  if (saveCfgBtn && activeProv) {
    saveCfgBtn.onclick = async () => {
      const cfg = {};
      document.querySelectorAll(".admin-cfg-input").forEach((el) => {
        cfg[el.dataset.cfgKey] = el.value;
      });
      const enabled = document.getElementById("adminProvEnabledChk").checked;
      try {
        const res = await api(`/api/v1/admin/payment/providers/${encodeURIComponent(activeProv.id)}`, {
          method: "POST",
          body: JSON.stringify({ enabled, config: cfg }),
        });
        toast(`已加密保存 ${activeProv.name} 配置！当前锁定版本已升至 v${res.provider.version}`);
        renderAdminSettings(vp);
      } catch (e) {
        toast("配置校验未通过：" + e.message);
      }
    };
  }

  document.getElementById("createAccBtn").onclick = async () => {
    try {
      const username = document.getElementById("newAccUsername").value.trim();
      const displayName = document.getElementById("newAccDisplay").value.trim();
      const password = document.getElementById("newAccPassword").value;
      const role = document.getElementById("newAccRole").value;
      await api("/api/v1/admin/users/create", {
        method: "POST",
        body: JSON.stringify({ username, displayName, password, role }),
      });
      toast(`已创建账号 ${username}`);
      renderAdminSettings(vp);
    } catch (e) {
      toast(e.message);
    }
  };

  document.getElementById("saveGlobalLicensePolicyBtn").onclick = async () => {
    try {
      const defaultMachineFreeUses = parseInt(document.getElementById("adminDefaultFreeUsesInput").value, 10);
      const enforceSingleMachinePerAccount = document.getElementById("adminEnforceSingleMachChk").checked;
      await api("/api/v1/admin/licenses/machine-quota", {
        method: "POST",
        body: JSON.stringify({ defaultMachineFreeUses, enforceSingleMachinePerAccount }),
      });
      toast("✅ 全局设备免费次数与账号单机强绑策略已生效");
      await refreshLicenseStatus({ silent: true });
      renderAdminSettings(vp);
    } catch (e) {
      toast(e.message);
    }
  };

  document.getElementById("adminGenLicensesBtn").onclick = async () => {
    try {
      const count = parseInt(document.getElementById("genLicCount").value, 10) || 1;
      const planType = document.getElementById("genLicPlanType").value;
      const grantUses = parseInt(document.getElementById("genLicGrantUses").value, 10) || 0;
      const grantPoints = parseInt(document.getElementById("genLicGrantPoints").value, 10) || 0;
      const grantTier = document.getElementById("genLicGrantTier").value;
      const note = document.getElementById("genLicNote").value.trim();
      const res = await api("/api/v1/admin/licenses/generate", {
        method: "POST",
        body: JSON.stringify({ count, planType, grantUses, grantPoints, grantTier, note }),
      });
      state.lastGeneratedCodes = res.codes || [];
      toast(`🎉 已生成 ${state.lastGeneratedCodes.length} 张一机一码激活卡密`);
      renderAdminSettings(vp);
    } catch (e) {
      toast(e.message);
    }
  };

  const copyBatchBtn = document.getElementById("copyBatchCodesBtn");
  if (copyBatchBtn) {
    copyBatchBtn.onclick = async () => {
      try {
        await navigator.clipboard.writeText((state.lastGeneratedCodes || []).join("\n"));
        toast("📋 已复制全部新生成卡密到剪贴板");
      } catch (_) {
        toast("请手动选中文本框复制");
      }
    };
  }

  document.getElementById("saveAccSrvCfgBtn").onclick = async () => {
    try {
      const mode = document.getElementById("accSrvModeSelect").value;
      const serverUrl = document.getElementById("accSrvUrlInput").value.trim();
      const appId = document.getElementById("accSrvAppIdInput").value.trim();
      const appSecret = document.getElementById("accSrvSecretInput").value.trim();
      const timeoutMs = parseInt(document.getElementById("accSrvTimeoutInput").value, 10) || 5000;
      const acceptIncomingSignedRequests = document.getElementById("accSrvAcceptInboundChk").checked;
      await api("/api/v1/admin/account-server/config", {
        method: "POST",
        body: JSON.stringify({ mode, serverUrl, appId, appSecret, timeoutMs, acceptIncomingSignedRequests }),
      });
      toast("🔐 外部账号管理服务器配置已加密保存");
      await refreshLicenseStatus({ silent: true });
      renderAdminSettings(vp);
    } catch (e) {
      toast("保存失败：" + e.message);
    }
  };

  document.getElementById("testAccSrvConnBtn").onclick = async () => {
    try {
      const serverUrl = document.getElementById("accSrvUrlInput").value.trim();
      const appId = document.getElementById("accSrvAppIdInput").value.trim();
      const appSecret = document.getElementById("accSrvSecretInput").value.trim();
      const timeoutMs = parseInt(document.getElementById("accSrvTimeoutInput").value, 10) || 5000;
      state.accountServerTestResult = "正在执行双向 HMAC-SHA256 握手探测…";
      const res = await api("/api/v1/admin/account-server/test", {
        method: "POST",
        skipLicensePrompt: true,
        body: JSON.stringify({ serverUrl, appId, appSecret, timeoutMs }),
      });
      state.accountServerTestResult = `✅ 双向验签握手成功！往返延迟 ${res.latencyMs} ms · 远端返回免费余量 ${res.handshake ? res.handshake.freeRemaining : "-"}`;
      toast(state.accountServerTestResult);
      renderAdminSettings(vp);
    } catch (e) {
      state.accountServerTestResult = `❌ 联调失败：${e.message}`;
      toast(state.accountServerTestResult);
      renderAdminSettings(vp);
    }
  };
}

window.adminUnbindLicenseCode = async (code, revoke = false) => {
  try {
    await api("/api/v1/admin/licenses/unbind", {
      method: "POST",
      body: JSON.stringify({
        code,
        revoke,
        reason: revoke ? "管理员后台吊销激活码" : "管理员后台一键解绑换机",
      }),
    });
    toast(revoke ? `🚫 已吊销激活码 ${code}` : `🔓 已解绑激活码 ${code}，现可在新设备重新激活`);
    await refreshLicenseStatus({ silent: true });
    renderAdminSettings(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.adminUnbindMachineId = async (machineId) => {
  try {
    await api("/api/v1/admin/licenses/unbind", {
      method: "POST",
      body: JSON.stringify({ machineId, reason: "管理员按机器码解绑" }),
    });
    toast(`🔓 已解绑设备 ${machineId}`);
    await refreshLicenseStatus({ silent: true });
    renderAdminSettings(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.adminUnbindAccountMachine = async (userId) => {
  try {
    await api("/api/v1/admin/licenses/unbind", {
      method: "POST",
      body: JSON.stringify({ userId, reason: "管理员解绑账号单机登录锁" }),
    });
    toast("🔓 已清空该账号绑定的设备机器锁");
    renderAdminSettings(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.adminAdjustMachine = async (machineId, patch) => {
  try {
    await api("/api/v1/admin/licenses/machine-quota", {
      method: "POST",
      body: JSON.stringify({ machineId, ...patch }),
    });
    toast(`✅ 设备 ${machineId} 配额/状态已更新`);
    await refreshLicenseStatus({ silent: true });
    renderAdminSettings(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.adminPromptSetMachineQuota = async (machineId, currentTotal) => {
  const val = window.prompt(`请输入设备 ${machineId} 的总免费使用次数：`, String(currentTotal));
  if (val === null) return;
  const parsed = parseInt(val, 10);
  if (Number.isNaN(parsed) || parsed < 0) {
    toast("请输入大于等于 0 的整数");
    return;
  }
  await window.adminAdjustMachine(machineId, { freeTotal: parsed });
};

window.switchAdminProvider = (providerId) => {
  state.activeAdminProviderId = providerId;
  renderAdminSettings(document.getElementById("workspaceViewport"));
};

window.revokeUserAction = async (userId, action) => {
  try {
    const res = await api("/api/v1/admin/users/revoke", {
      method: "POST",
      body: JSON.stringify({
        userId,
        action,
        reason: action === "revoke" ? "管理员后台一键秒级撤销" : "",
      }),
    });
    toast(
      action === "restore"
        ? `账号 ${res.user.username} 已恢复启用 (令牌版本 v${res.user.tokenVersion})`
        : `⚡ 已秒级撤销/轮换 ${res.user.username}！旧 Token 与活跃 WebSocket 已立即失效 (v${res.user.tokenVersion})`
    );
    renderAdminSettings(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// =============================================================================
// Infinite Collaborative Canvas 2.0 (Yingce Plugins + Roles + Locks + Snapshots)
// =============================================================================

const NODE_KIND_META = {
  script: { icon: "📜", label: "剧本", cap: "text", defaultTitle: "剧本段落", defaultModel: "deepseek-chat", defaultPrompt: "【夜·内景】人物眼神交汇，冲突一触即发，台词短促有力。" },
  character: { icon: "🧑", label: "角色", cap: "image", defaultTitle: "角色资产卡", defaultModel: "jimeng-image-3.0", defaultPrompt: "主角三视图设定，服饰细节清晰，电影级柔和轮廓光，纯色参考底。" },
  scene: { icon: "🏞", label: "场景", cap: "image", defaultTitle: "场景设定图", defaultModel: "flux-1.1-pro", defaultPrompt: "短剧核心场景概念图，16:9宽银幕空间纵深，冷暖光影对比。" },
  storyboard: { icon: "🎬", label: "分镜", cap: "video", defaultTitle: "分镜卡", defaultModel: "doubao-seedance-2.0", defaultPrompt: "0-5秒：中景推近特写，人物转身拔剑，衣袂随风雪翻飞，动作连贯。" },
  image: { icon: "🖼", label: "图片", cap: "image", defaultTitle: "关键帧画面", defaultModel: "gpt-image-1", defaultPrompt: "电影感高精关键帧剧照，戏剧性侧逆光，细节锐利。" },
  video: { icon: "🎞", label: "视频", cap: "video", defaultTitle: "生成视频片段", defaultModel: "kling-v2-master", defaultPrompt: "5秒连续动态镜头，机位平稳跟拍，光影自然流转。" },
  audio: { icon: "🔊", label: "音频", cap: "audio", defaultTitle: "角色配音 / 音效", defaultModel: "gpt-4o-mini-tts", defaultPrompt: "低沉冷冽的旁白配音：风雪已至，这一剑无人能挡。" },
};

const ROLE_BADGE_MAP = {
  owner: { text: "👑 房主 (owner)", cls: "ok" },
  editor: { text: "✏️ 编辑者 (editor)", cls: "ok" },
  commenter: { text: "📌 批注者 (commenter)", cls: "warn" },
  viewer: { text: "👁 只读观察者 (viewer)", cls: "warn" },
};

function fmtByteSize(bytes) {
  const n = Number(bytes || 0);
  if (n <= 0) return "";
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
  return (n / (1024 * 1024)).toFixed(2) + " MB";
}

function canEditCanvas() {
  const r = state.collabSelf && state.collabSelf.role;
  return !r || r === "owner" || r === "editor";
}

function canCommentCanvas() {
  const r = state.collabSelf && state.collabSelf.role;
  return !r || r === "owner" || r === "editor" || r === "commenter";
}

function resolveAssetUrl(rawUrl) {
  if (!rawUrl) return "";
  if (/^(https?:|data:|blob:)/i.test(rawUrl)) return rawUrl;
  return apiBase() + rawUrl;
}

async function loadYingceMetadataAndRooms() {
  try {
    const [plugData, chData, roomsData] = await Promise.all([
      api("/api/v1/yingce/plugins"),
      api("/api/v1/yingce/channels"),
      api("/api/v1/collab/rooms"),
    ]);
    state.yingceMeta.plugins = plugData.plugins || [];
    state.yingceMeta.providers = plugData.providers || [];
    state.yingceMeta.models = plugData.models || [];
    state.yingceMeta.stats = plugData.stats || null;
    state.yingceMeta.channels = chData.channels || [];
    state.collabRoomsList = roomsData.rooms || [];
    if (
      state.collabRoomsList.length > 0 &&
      !state.collabRoomsList.some((r) => r.id === state.activeRoomId)
    ) {
      state.activeRoomId = state.collabRoomsList[0].id;
    }
  } catch (e) {
    toast("加载影策插件或房间列表异常：" + e.message);
  }
}

function pushCanvasUndoSnapshot() {
  if (!state.collabRoom) return;
  const snap = JSON.stringify({
    mediaInfoVisible: Boolean(state.collabRoom.mediaInfoVisible),
    nodes: state.collabRoom.nodes || {},
    edges: state.collabRoom.edges || {},
    comments: state.collabRoom.comments || {},
  });
  if (state.undoStack.length > 0 && state.undoStack[state.undoStack.length - 1] === snap) {
    return;
  }
  state.undoStack.push(snap);
  if (state.undoStack.length > 30) state.undoStack.shift();
  state.redoStack = [];
}

async function applyUndoRedo(isUndo) {
  if (!state.collabRoom || !canEditCanvas()) {
    toast("当前角色无权执行撤销/重做");
    return;
  }
  const fromStack = isUndo ? state.undoStack : state.redoStack;
  const toStack = isUndo ? state.redoStack : state.undoStack;
  if (fromStack.length === 0) {
    toast(isUndo ? "没有可撤销的操作" : "没有可重做的操作");
    return;
  }
  const currentSnap = JSON.stringify({
    mediaInfoVisible: Boolean(state.collabRoom.mediaInfoVisible),
    nodes: state.collabRoom.nodes || {},
    edges: state.collabRoom.edges || {},
    comments: state.collabRoom.comments || {},
  });
  toStack.push(currentSnap);
  const targetRaw = fromStack.pop();
  const parsed = JSON.parse(targetRaw);
  try {
    const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/import`, {
      method: "POST",
      body: JSON.stringify({
        schemaVersion: "huahua.yingce.canvas/v2",
        roomName: state.collabRoom.name,
        mediaInfoVisible: parsed.mediaInfoVisible,
        nodes: parsed.nodes,
        edges: parsed.edges,
        comments: parsed.comments,
      }),
    });
    if (res.room) {
      state.collabRoom = res.room;
      paintCollabAll();
    }
    toast(isUndo ? "↩ 已撤销上一步画布变更并同步全员" : "↪ 已重做画布变更并同步全员");
  } catch (e) {
    toast(e.message);
  }
}

async function renderCollabCanvas(vp) {
  await loadYingceMetadataAndRooms();

  const pluginCount =
    (state.yingceMeta.stats && state.yingceMeta.stats.totalPlugins) ||
    state.yingceMeta.plugins.length ||
    0;

  vp.innerHTML = `
    <div class="canvas-shell-v2">
      <!-- 顶部画布工具栏 -->
      <div class="canvas-toolbar-v2">
        <div class="canvas-toolbar-group">
          <select id="canvasRoomSelect" class="input-field" style="padding:5px 9px;font-size:12.5px;min-width:190px;flex:none;"></select>
          <button class="btn btn-sm" id="canvasNewRoomBtn" title="创建新的多人协作房间">+ 新建房间</button>
          <button class="btn btn-sm" id="canvasJoinInviteBtn" title="输入邀请码加入他人协作画布">🔑 邀请码加入</button>
          <button class="btn btn-primary btn-sm" id="canvasInviteModalBtn">🔗 邀请/权限</button>
          <button class="btn btn-sm" id="canvasSnapshotsBtn">🕒 历史快照</button>
        </div>

        <div class="canvas-toolbar-group">
          <button class="btn btn-sm active" id="toolSelectBtn" title="点选或拖拽框选多个节点">↖ 选择/框选</button>
          <button class="btn btn-sm" id="toolPanBtn" title="按住空格或切换到漫游拖拽平移画布">✋ 漫游</button>
          <button class="btn btn-sm" id="toolCommentBtn" title="在画布任意坐标打批注图钉 (commenter可用)">📌 批注图钉</button>
          <span class="canvas-divider"></span>
          <button class="btn btn-sm" id="canvasUndoBtn" title="撤销 (Ctrl+Z)">↩ 撤销</button>
          <button class="btn btn-sm" id="canvasRedoBtn" title="重做 (Ctrl+Y)">↪ 重做</button>
          <span class="canvas-divider"></span>
          <button class="btn btn-sm" id="canvasExportJsonBtn" title="导出画布工程 JSON 备份">⬇ 导出</button>
          <button class="btn btn-sm" id="canvasImportJsonBtn" title="从 JSON 文件导入恢复画布">⬆ 导入</button>
          <input type="file" id="canvasImportFileInput" accept=".json,application/json" style="display:none;" />
          <span class="canvas-divider"></span>
          <label class="media-info-switch active" id="mediaInfoSwitchLabel" title="打开后，在有内容的图片、视频、音频节点上显示产出模型；图片同时显示尺寸和体积">
            <input type="checkbox" id="mediaInfoToggleChk" checked style="margin:0;" />
            <span>媒体信息</span>
          </label>
          <button class="btn btn-sm" id="yingcePluginsBtn">🔌 模型插件 (${pluginCount}) & 渠道</button>
        </div>
      </div>

      <!-- 主画布舞台 + 右侧属性与协同面板 -->
      <div class="canvas-layout">
        <div class="canvas-stage" id="collabStage">
          <!-- 左上角 7 类影视短剧节点快捷创建栏 -->
          <div class="canvas-node-quickbar" id="canvasQuickAddBar">
            ${Object.entries(NODE_KIND_META)
              .map(
                ([kind, meta]) =>
                  `<button class="btn btn-sm" data-add-kind="${kind}" title="新增${meta.label}节点">${meta.icon} +${meta.label}</button>`
              )
              .join("")}
            <button class="btn btn-sm" id="openSecondPeerBtn" title="新开独立窗口体验实时多光标协同">↗ 双窗协同</button>
          </div>

          <!-- 可无限平移缩放的世界坐标系层 -->
          <div class="canvas-world" id="collabWorld">
            <svg class="canvas-svg" id="collabEdgesSvg"></svg>
            <div id="collabNodesLayer"></div>
            <div id="collabCommentsLayer"></div>
            <div id="collabPeersLayer"></div>
          </div>

          <div id="collabMarquee" class="canvas-marquee hidden"></div>

          <!-- 左下角缩放 HUD -->
          <div class="canvas-hud-bottom">
            <button class="btn btn-sm" id="zoomOutBtn" style="padding:2px 7px;">−</button>
            <span id="zoomPercentLabel" style="min-width:44px;text-align:center;font-weight:700;">92%</span>
            <button class="btn btn-sm" id="zoomInBtn" style="padding:2px 7px;">+</button>
            <button class="btn btn-sm" id="zoomResetBtn" style="padding:2px 7px;">复位</button>
            <span class="muted" id="canvasRoleHint" style="margin-left:4px;"></span>
          </div>

          <!-- 右下角小地图缩略导航 -->
          <canvas id="collabMinimap" class="canvas-minimap" width="172" height="112" title="点击小地图快速跳转视角"></canvas>
        </div>

        <!-- 右侧检查器与协作者面板 -->
        <div class="card" style="display:flex;flex-direction:column;gap:10px;overflow-y:auto;padding:13px;">
          <div style="display:flex;justify-content:space-between;align-items:center;">
            <h3 style="margin:0;">🤝 协同房间与席位</h3>
            <span id="selfRoleBadge" class="status-tag ok">连接中…</span>
          </div>
          <div class="muted" id="yingceBindInfo" style="font-size:11.5px;line-height:1.5;">正在连接实时协作总线…</div>
          <div>
            <div style="display:flex;justify-content:space-between;align-items:center;">
              <strong style="font-size:12.5px;">在线协作者 (<span id="peerCountLabel">1</span>)</strong>
              <span class="muted" style="font-size:11px;">点击成员可跟随视角</span>
            </div>
            <div id="peerListContainer" class="muted" style="margin-top:6px;"></div>
          </div>
          <hr style="border:none;border-top:1px solid var(--border);width:100%;margin:2px 0;" />
          <div id="nodeInspector">
            <strong style="font-size:13px;">🎬 节点属性与模型生成</strong>
            <div id="nodeInspectorFields" style="margin-top:8px;display:flex;flex-direction:column;gap:8px;"></div>
          </div>
        </div>
      </div>
    </div>
  `;

  populateRoomSelectDropdown();
  bindCanvasToolbarAndStageEvents();
  connectCollabWebSocket(state.activeRoomId);
}

function populateRoomSelectDropdown() {
  const sel = document.getElementById("canvasRoomSelect");
  if (!sel) return;
  sel.innerHTML = (state.collabRoomsList || [])
    .map(
      (r) =>
        `<option value="${escHtml(r.id)}" ${r.id === state.activeRoomId ? "selected" : ""}>▧ ${escHtml(r.name)} (${Object.keys(r.nodes || {}).length}节点)</option>`
    )
    .join("");
  sel.onchange = () => {
    state.activeRoomId = sel.value;
    state.undoStack = [];
    state.redoStack = [];
    connectCollabWebSocket(state.activeRoomId);
  };
}

function connectCollabWebSocket(roomId) {
  closeCollabWebSocket(false);
  state.collabWsManualClose = false;
  const defaultName =
    (state.conn.user && state.conn.user.displayName) ||
    "创作者-" + Math.floor(100 + Math.random() * 899);
  const wsUrl = buildWsUrl(`/ws/collab?roomId=${encodeURIComponent(roomId)}&name=${encodeURIComponent(defaultName)}`);
  const sock = new WebSocket(wsUrl);
  state.collabWs = sock;

  sock.onopen = () => {
    if (state.collabWs !== sock) return;
    state.collabWsReconnectAttempt = 0;
    if (state.collabWsPingTimer) clearInterval(state.collabWsPingTimer);
    state.collabWsPingTimer = setInterval(() => {
      if (state.collabWs !== sock || sock.readyState !== 1) return;
      try {
        sock.send(JSON.stringify({ type: "ping" }));
      } catch (_) {}
    }, 25000);
  };

  sock.onmessage = (ev) => {
    let msg = null;
    try {
      msg = JSON.parse(ev.data);
    } catch (_) {
      return;
    }
    if (!msg || msg.type === "pong") return;
    if (msg.type === "auth_revoked") {
      closeCollabWebSocket(true);
      toast("⚡ " + (msg.message || "账号权限已被撤销"));
      state.conn.token = "";
      state.conn.user = null;
      saveConn();
      updateConnBadges();
      openConnModal(msg.message);
      return;
    }
    if (msg.type === "permission_denied") {
      toast("🔒 权限拦截：" + (msg.message || "无权执行该操作"));
      return;
    }
    if (msg.type === "lock_conflict") {
      toast("🔒 节点锁冲突：" + (msg.message || "节点正被他人锁定"));
      return;
    }
    if (msg.type === "version_conflict") {
      if (state.collabRoom && msg.node && msg.node.id) {
        state.collabRoom.nodes[msg.node.id] = msg.node;
        if (msg.lamport) state.collabRoom.lamport = msg.lamport;
        paintCollabNodes();
        paintMinimap();
        if (state.selectedNodeId === msg.node.id) {
          paintNodeInspector(msg.node);
        }
      } else if (state.collabRoom && state.collabRoom.id) {
        api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}`, { skipAuthPrompt: true })
          .then((res) => {
            if (res && res.room) {
              state.collabRoom = res.room;
              paintCollabAll();
              if (state.selectedNodeId && state.collabRoom.nodes && state.collabRoom.nodes[state.selectedNodeId]) {
                paintNodeInspector(state.collabRoom.nodes[state.selectedNodeId]);
              }
            }
          })
          .catch(() => {});
      }
      const skipped =
        Array.isArray(msg.skippedFields) && msg.skippedFields.length
          ? `（冲突字段：${msg.skippedFields.join(", ")}）`
          : "";
      toast(`🔄 ${msg.message || "检测到节点版本冲突，已同步服务端最新权威状态"}${skipped}`);
      return;
    }
    if (msg.type === "room_init") {
      state.collabSelf = msg.self;
      state.collabRoom = msg.state;
      state.collabPeers = msg.peers || [];
      state.collabQuota = msg.quota || null;
      const firstId = Object.keys((msg.state && msg.state.nodes) || {})[0] || "";
      if (!state.selectedNodeId || !(msg.state.nodes && msg.state.nodes[state.selectedNodeId])) {
        state.selectedNodeId = firstId;
        state.selectedNodeIds = firstId ? new Set([firstId]) : new Set();
      }
      paintCollabAll();
    } else if (msg.type === "room_restored" && msg.state) {
      state.collabRoom = msg.state;
      toast(`⏪ 画布已同步回滚/更新：${msg.title || msg.snapshotId || ""} (操作人: ${msg.actor || "-"})`);
      paintCollabAll();
    } else if (msg.type === "presence_sync") {
      state.collabPeers = msg.peers || [];
      paintCollabPeers();
      paintMinimap();
    } else if (msg.type === "node_updated" && state.collabRoom && msg.node) {
      state.collabRoom.nodes[msg.node.id] = msg.node;
      if (msg.lamport) state.collabRoom.lamport = msg.lamport;
      if (msg.subEvent === "generation_completed") {
        toast(`✨ 节点「${msg.node.title}」生成完成！产出模型：${msg.node.producedModel}`);
        refreshMembership().catch(() => {});
      } else if (msg.subEvent === "generation_failed") {
        if (msg.diagnostic && msg.diagnostic.actionableHint) {
          showYingceDiagnosticError({ message: msg.error || "生成失败", diagnostic: msg.diagnostic }, `节点「${msg.node.title}」生成失败`);
        } else {
          toast(`⚠️ 生成未完成（预扣积分已原路退回）：${msg.error || ""}`);
        }
        refreshMembership().catch(() => {});
      }
      paintCollabNodes();
      paintMinimap();
    } else if (msg.type === "node_deleted" && state.collabRoom) {
      delete state.collabRoom.nodes[msg.nodeId];
      for (const [eid, e] of Object.entries(state.collabRoom.edges || {})) {
        if (e.fromId === msg.nodeId || e.toId === msg.nodeId) {
          delete state.collabRoom.edges[eid];
        }
      }
      state.selectedNodeIds.delete(msg.nodeId);
      paintCollabNodes();
      paintMinimap();
    } else if (msg.type === "edge_added" && state.collabRoom && msg.edge) {
      state.collabRoom.edges[msg.edge.id] = msg.edge;
      paintEdgesOnly();
    } else if (msg.type === "edge_deleted" && state.collabRoom) {
      delete state.collabRoom.edges[msg.edgeId];
      paintEdgesOnly();
    } else if (msg.type === "comment_added" && state.collabRoom && msg.comment) {
      if (!state.collabRoom.comments) state.collabRoom.comments = {};
      state.collabRoom.comments[msg.comment.id] = msg.comment;
      paintCollabComments();
      paintMinimap();
    } else if (msg.type === "comment_updated" && state.collabRoom && msg.comment) {
      if (!state.collabRoom.comments) state.collabRoom.comments = {};
      state.collabRoom.comments[msg.comment.id] = msg.comment;
      paintCollabComments();
    } else if (msg.type === "media_info_toggled" && state.collabRoom) {
      state.collabRoom.mediaInfoVisible = Boolean(msg.mediaInfoVisible);
      syncMediaInfoSwitchUI();
      paintCollabNodes();
    }
  };

  sock.onerror = () => {
    if (state.collabWs !== sock) return;
    if ((state.collabWsReconnectAttempt || 0) === 0) {
      toast("连接协作房间失败，正在尝试自动重连…");
    }
  };

  sock.onclose = () => {
    if (state.collabWs !== sock) return;
    if (state.collabWsPingTimer) {
      clearInterval(state.collabWsPingTimer);
      state.collabWsPingTimer = null;
    }
    state.collabWs = null;
    if (state.collabWsManualClose || state.activeToolId !== "yingce-collab-canvas") return;
    const delays = [1000, 2000, 5000];
    const attempt = state.collabWsReconnectAttempt || 0;
    const delayMs = delays[Math.min(attempt, delays.length - 1)];
    state.collabWsReconnectAttempt = attempt + 1;
    const badgeEl = document.getElementById("selfRoleBadge");
    if (badgeEl) {
      badgeEl.className = "status-tag warn";
      badgeEl.textContent = `重连中 (${Math.round(delayMs / 1000)}s)…`;
    }
    if (state.collabWsReconnectTimer) clearTimeout(state.collabWsReconnectTimer);
    state.collabWsReconnectTimer = setTimeout(() => {
      state.collabWsReconnectTimer = null;
      if (!state.collabWsManualClose && state.activeToolId === "yingce-collab-canvas") {
        connectCollabWebSocket(state.activeRoomId || roomId);
      }
    }, delayMs);
  };
}

function screenToWorld(stageEl, clientX, clientY) {
  const rect = stageEl.getBoundingClientRect();
  const sx = clientX - rect.left;
  const sy = clientY - rect.top;
  return {
    x: Math.round((sx - state.canvasView.x) / state.canvasView.zoom),
    y: Math.round((sy - state.canvasView.y) / state.canvasView.zoom),
    sx,
    sy,
  };
}

function applyWorldTransform() {
  const world = document.getElementById("collabWorld");
  const zoomLbl = document.getElementById("zoomPercentLabel");
  const stage = document.getElementById("collabStage");
  if (world) {
    world.style.transform = `translate(${state.canvasView.x}px, ${state.canvasView.y}px) scale(${state.canvasView.zoom})`;
  }
  if (zoomLbl) {
    zoomLbl.textContent = Math.round(state.canvasView.zoom * 100) + "%";
  }
  if (stage) {
    const gridPx = Math.max(12, Math.round(24 * state.canvasView.zoom));
    stage.style.backgroundSize = `${gridPx}px ${gridPx}px`;
    stage.style.backgroundPosition = `${state.canvasView.x}px ${state.canvasView.y}px`;
  }
  paintMinimap();
}

function setCanvasTool(tool) {
  state.canvasTool = tool;
  const stage = document.getElementById("collabStage");
  ["Select", "Pan", "Comment"].forEach((name) => {
    const btn = document.getElementById("tool" + name + "Btn");
    if (btn) btn.classList.toggle("active", tool === name.toLowerCase());
  });
  if (stage) {
    stage.classList.toggle("panning", tool === "pan");
    stage.classList.toggle("commenting", tool === "comment");
  }
}

function syncMediaInfoSwitchUI() {
  const chk = document.getElementById("mediaInfoToggleChk");
  const lbl = document.getElementById("mediaInfoSwitchLabel");
  const vis = state.collabRoom ? Boolean(state.collabRoom.mediaInfoVisible) : true;
  if (chk) chk.checked = vis;
  if (lbl) lbl.classList.toggle("active", vis);
}

function bindCanvasToolbarAndStageEvents() {
  const stage = document.getElementById("collabStage");
  if (!stage) return;

  applyWorldTransform();

  document.getElementById("toolSelectBtn").onclick = () => setCanvasTool("select");
  document.getElementById("toolPanBtn").onclick = () => setCanvasTool("pan");
  document.getElementById("toolCommentBtn").onclick = () => {
    if (!canCommentCanvas()) {
      toast("当前只读观察者 (viewer) 身份不可打批注图钉");
      return;
    }
    setCanvasTool("comment");
  };

  document.getElementById("zoomInBtn").onclick = () => {
    state.canvasView.zoom = Math.min(2.4, +(state.canvasView.zoom + 0.12).toFixed(2));
    applyWorldTransform();
  };
  document.getElementById("zoomOutBtn").onclick = () => {
    state.canvasView.zoom = Math.max(0.28, +(state.canvasView.zoom - 0.12).toFixed(2));
    applyWorldTransform();
  };
  document.getElementById("zoomResetBtn").onclick = () => {
    state.canvasView = { x: 24, y: 48, zoom: 0.92 };
    applyWorldTransform();
  };

  document.getElementById("canvasUndoBtn").onclick = () => applyUndoRedo(true);
  document.getElementById("canvasRedoBtn").onclick = () => applyUndoRedo(false);

  // 媒体信息开关 (Strictly CONTEXT.md: "媒体信息")
  document.getElementById("mediaInfoToggleChk").onchange = (e) => {
    const visible = Boolean(e.target.checked);
    if (state.collabRoom) state.collabRoom.mediaInfoVisible = visible;
    syncMediaInfoSwitchUI();
    paintCollabNodes();
    if (canEditCanvas() && state.collabWs && state.collabWs.readyState === 1) {
      state.collabWs.send(JSON.stringify({ type: "media_info_toggle", visible }));
    }
  };

  // 新建房间
  document.getElementById("canvasNewRoomBtn").onclick = () => openNewOrJoinRoomModal("create");
  document.getElementById("canvasJoinInviteBtn").onclick = () => openNewOrJoinRoomModal("join");
  document.getElementById("canvasInviteModalBtn").onclick = () => openCanvasInviteModal();
  document.getElementById("canvasSnapshotsBtn").onclick = () => openCanvasSnapshotsModal();
  document.getElementById("yingcePluginsBtn").onclick = () => openYingcePluginsModal();

  // JSON 导入 / 导出
  document.getElementById("canvasExportJsonBtn").onclick = async () => {
    if (!state.collabRoom) return;
    try {
      const bundle = await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/export`);
      const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" });
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = `${state.collabRoom.id}-canvas-v2.json`;
      a.click();
      URL.revokeObjectURL(a.href);
      toast("已导出画布工程 JSON 备份文件");
    } catch (e) {
      toast(e.message);
    }
  };

  const fileInput = document.getElementById("canvasImportFileInput");
  document.getElementById("canvasImportJsonBtn").onclick = () => {
    if (!canEditCanvas()) {
      toast("仅房主或编辑者可导入画布工程");
      return;
    }
    fileInput.value = "";
    fileInput.click();
  };
  fileInput.onchange = async () => {
    const f = fileInput.files && fileInput.files[0];
    if (!f || !state.collabRoom) return;
    try {
      const text = await f.text();
      const parsed = JSON.parse(text);
      pushCanvasUndoSnapshot();
      const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/import`, {
        method: "POST",
        body: JSON.stringify(parsed),
      });
      if (res.room) {
        state.collabRoom = res.room;
        paintCollabAll();
      }
      toast("✅ 画布工程 JSON 导入完成，已实时同步全员");
    } catch (e) {
      toast("导入失败：" + e.message);
    }
  };

  // 7 类影视短剧节点快捷创建
  document.querySelectorAll("#canvasQuickAddBar button[data-add-kind]").forEach((btn) => {
    btn.onclick = () => addNewCanvasNodeOfKind(btn.dataset.addKind);
  });

  document.getElementById("openSecondPeerBtn").onclick = () => {
    window.open(location.href, "_blank", "width=1240,height=820");
  };

  // 滚轮围绕光标平滑缩放
  stage.addEventListener(
    "wheel",
    (e) => {
      e.preventDefault();
      const rect = stage.getBoundingClientRect();
      const mx = e.clientX - rect.left;
      const my = e.clientY - rect.top;
      const oldZoom = state.canvasView.zoom;
      const delta = e.deltaY < 0 ? 1.09 : 0.91;
      const newZoom = Math.min(2.4, Math.max(0.28, +(oldZoom * delta).toFixed(3)));
      state.canvasView.x = Math.round(mx - ((mx - state.canvasView.x) / oldZoom) * newZoom);
      state.canvasView.y = Math.round(my - ((my - state.canvasView.y) / oldZoom) * newZoom);
      state.canvasView.zoom = newZoom;
      applyWorldTransform();
    },
    { passive: false }
  );

  // 画布空白处：漫游拖拽 / 框选 / 打批注图钉 + 实时光标广播
  let lastCursorSent = 0;
  stage.addEventListener("mousemove", (e) => {
    const pt = screenToWorld(stage, e.clientX, e.clientY);
    if (state.linkingFromId) {
      state.linkingMouse = { x: pt.x, y: pt.y };
      paintEdgesOnly();
    }
    const now = performance.now();
    if (now - lastCursorSent >= 45 && state.collabWs && state.collabWs.readyState === 1) {
      lastCursorSent = now;
      state.collabWs.send(
        JSON.stringify({
          type: "awareness",
          cursorX: pt.x,
          cursorY: pt.y,
          selectedNode: state.selectedNodeId || "",
        })
      );
    }
  });

  stage.addEventListener("mousedown", (e) => {
    if (e.target.closest(".canvas-node") || e.target.closest(".canvas-node-quickbar") || e.target.closest(".canvas-hud-bottom") || e.target.closest(".canvas-minimap") || e.target.closest(".canvas-comment-pin")) {
      return;
    }

    // 中键、空格按住或漫游工具 -> 平移画布
    if (e.button === 1 || state.spacePressed || state.canvasTool === "pan") {
      e.preventDefault();
      stage.classList.add("panning");
      const startX = e.clientX - state.canvasView.x;
      const startY = e.clientY - state.canvasView.y;
      const onPanMove = (me) => {
        state.canvasView.x = me.clientX - startX;
        state.canvasView.y = me.clientY - startY;
        applyWorldTransform();
      };
      const onPanUp = () => {
        if (state.canvasTool !== "pan") stage.classList.remove("panning");
        window.removeEventListener("mousemove", onPanMove);
        window.removeEventListener("mouseup", onPanUp);
      };
      window.addEventListener("mousemove", onPanMove);
      window.addEventListener("mouseup", onPanUp);
      return;
    }

    // 批注图钉模式 -> 在点击处添加批注
    if (state.canvasTool === "comment" && e.button === 0) {
      const pt = screenToWorld(stage, e.clientX, e.clientY);
      openAddCommentModalAt(pt.x, pt.y);
      return;
    }

    // 默认框选模式 (Marquee Box-Selection)
    if (e.button === 0) {
      const marquee = document.getElementById("collabMarquee");
      const startPt = screenToWorld(stage, e.clientX, e.clientY);
      marquee.classList.remove("hidden");
      marquee.style.left = startPt.sx + "px";
      marquee.style.top = startPt.sy + "px";
      marquee.style.width = "0px";
      marquee.style.height = "0px";

      const onBoxMove = (me) => {
        const cur = screenToWorld(stage, me.clientX, me.clientY);
        const left = Math.min(startPt.sx, cur.sx);
        const top = Math.min(startPt.sy, cur.sy);
        const w = Math.abs(cur.sx - startPt.sx);
        const h = Math.abs(cur.sy - startPt.sy);
        marquee.style.left = left + "px";
        marquee.style.top = top + "px";
        marquee.style.width = w + "px";
        marquee.style.height = h + "px";

        const wx1 = Math.min(startPt.x, cur.x);
        const wy1 = Math.min(startPt.y, cur.y);
        const wx2 = Math.max(startPt.x, cur.x);
        const wy2 = Math.max(startPt.y, cur.y);
        const picked = new Set();
        for (const n of Object.values((state.collabRoom && state.collabRoom.nodes) || {})) {
          if (n.x + 268 >= wx1 && n.x <= wx2 && n.y + 130 >= wy1 && n.y <= wy2) {
            picked.add(n.id);
          }
        }
        state.selectedNodeIds = picked;
        if (picked.size > 0) {
          state.selectedNodeId = Array.from(picked)[0];
        }
        document.querySelectorAll(".canvas-node").forEach((el) => {
          el.classList.toggle("selected", state.selectedNodeIds.has(el.dataset.nodeId));
        });
      };

      const onBoxUp = () => {
        marquee.classList.add("hidden");
        window.removeEventListener("mousemove", onBoxMove);
        window.removeEventListener("mouseup", onBoxUp);
        if (state.collabRoom && state.selectedNodeId && state.collabRoom.nodes[state.selectedNodeId]) {
          paintNodeInspector(state.collabRoom.nodes[state.selectedNodeId]);
        }
      };
      window.addEventListener("mousemove", onBoxMove);
      window.addEventListener("mouseup", onBoxUp);
    }
  });

  // 小地图点击快速跳转视角
  const minimap = document.getElementById("collabMinimap");
  if (minimap) {
    minimap.onclick = (e) => {
      const rect = minimap.getBoundingClientRect();
      const rx = (e.clientX - rect.left) / rect.width;
      const ry = (e.clientY - rect.top) / rect.height;
      const worldW = 2200;
      const worldH = 1500;
      const targetX = rx * worldW;
      const targetY = ry * worldH;
      const stageRect = stage.getBoundingClientRect();
      state.canvasView.x = Math.round(stageRect.width / 2 - targetX * state.canvasView.zoom);
      state.canvasView.y = Math.round(stageRect.height / 2 - targetY * state.canvasView.zoom);
      applyWorldTransform();
    };
  }
}

function addNewCanvasNodeOfKind(kind) {
  if (!state.collabRoom || !state.collabWs || state.collabWs.readyState !== 1) return;
  if (!canEditCanvas()) {
    toast("当前角色权限不可新增画布节点");
    return;
  }
  pushCanvasUndoSnapshot();
  const meta = NODE_KIND_META[kind] || NODE_KIND_META.storyboard;
  const suffix = Math.floor(100 + Math.random() * 899);
  const id = `node_${kind}_${suffix}`;
  const stage = document.getElementById("collabStage");
  const stageRect = stage ? stage.getBoundingClientRect() : { width: 800, height: 560 };
  const centerX = Math.max(40, Math.round((stageRect.width * 0.42 - state.canvasView.x) / state.canvasView.zoom + (Math.random() * 80 - 40)));
  const centerY = Math.max(60, Math.round((stageRect.height * 0.42 - state.canvasView.y) / state.canvasView.zoom + (Math.random() * 80 - 40)));

  const node = {
    id,
    kind,
    title: `${meta.defaultTitle} #${suffix}`,
    prompt: meta.defaultPrompt,
    selectedModel: meta.defaultModel,
    producedModel: "",
    x: centerX,
    y: centerY,
    status: "idle",
  };
  if (kind === "storyboard") {
    node.storyboard = {
      cameraMotion: "推镜头",
      shotSize: "中景",
      durationSec: 5,
      aspectRatio: "16:9",
    };
  }
  state.selectedNodeId = id;
  state.selectedNodeIds = new Set([id]);
  state.collabWs.send(JSON.stringify({ type: "node_upsert", node }));
}

function paintCollabAll() {
  if (!state.collabRoom) return;
  const yb = state.collabRoom.yingceBound || {};
  const infoEl = document.getElementById("yingceBindInfo");
  const roleBadgeEl = document.getElementById("selfRoleBadge");
  const roleHintEl = document.getElementById("canvasRoleHint");
  const curRole = (state.collabSelf && state.collabSelf.role) || "editor";
  const rMeta = ROLE_BADGE_MAP[curRole] || { text: curRole, cls: "ok" };

  if (roleBadgeEl) {
    roleBadgeEl.className = "status-tag " + rMeta.cls;
    roleBadgeEl.textContent = rMeta.text;
  }
  if (roleHintEl) {
    roleHintEl.textContent = canEditCanvas()
      ? "滚轮缩放 · 空格拖拽漫游 · 从右侧圆点拖向左侧圆点连线"
      : curRole === "commenter"
        ? "📌 批注者模式：可浏览与打批注图钉，节点编辑已受服务端保护"
        : "👁 只读观察者模式：支持浏览与视角跟随，写操作由服务端硬性拦截";
  }

  const q = state.collabQuota;
  if (infoEl) {
    infoEl.innerHTML = `
      房间：<strong>${escHtml(state.collabRoom.name)}</strong> · 时钟 <code>#${state.collabRoom.lamport}</code><br/>
      编辑席位配额：<code>${q ? `${q.editorSeatsUsed}/${q.maxCollabEditors} (${escHtml(q.planName)})` : "-"}</code><br/>
      影策协议库：<code>${yb.pluginCount || (state.yingceMeta.stats && state.yingceMeta.stats.totalPlugins) || 0} 个插件已就绪</code>
    `;
  }
  syncMediaInfoSwitchUI();
  paintCollabNodes();
  paintCollabComments();
  paintCollabPeers();
  paintMinimap();
}

function renderNodeMediaPreviewHtml(n) {
  const mediaUrl = resolveAssetUrl(n.mediaUrl);
  let previewHtml = "";
  if (n.status === "generating") {
    const prog = Math.max(12, Number(n.progress || 20));
    previewHtml += `
      <div style="font-size:11px;color:#2563eb;font-weight:700;margin-top:4px;display:flex;justify-content:space-between;align-items:center;">
        <span>⏳ AI 生成中 (${prog}%)…</span>
        ${n.activeTaskId && canEditCanvas() ? `<button class="btn btn-sm" style="padding:1px 6px;font-size:10px;" onclick="event.stopPropagation();cancelCanvasTask(${jsArg(n.activeTaskId)})">取消退分</button>` : ""}
      </div>
      <div class="node-gen-progress"><div style="width:${prog}%"></div></div>
    `;
  } else if (n.status === "failed" && n.lastError) {
    previewHtml += `<div style="font-size:11px;color:#dc2626;margin:4px 0;">⚠️ ${escHtml(n.lastError)}</div>`;
  }

  if (n.kind === "audio" && mediaUrl) {
    previewHtml += `<div style="margin:6px 0;" onmousedown="event.stopPropagation()"><audio controls preload="metadata" src="${escHtml(mediaUrl)}" style="width:100%;height:30px;"></audio></div>`;
  } else if (mediaUrl && /\.(mp4|webm)(\?|$)/i.test(mediaUrl)) {
    previewHtml += `<div class="node-media-box" onmousedown="event.stopPropagation()"><video controls muted loop preload="metadata" src="${escHtml(mediaUrl)}"></video></div>`;
  } else if (mediaUrl && n.kind !== "script") {
    previewHtml += `<div class="node-media-box"><img src="${escHtml(mediaUrl)}" alt="${escHtml(n.title)}" loading="lazy" /></div>`;
  } else if (n.textContent) {
    previewHtml += `<div style="margin:6px 0;padding:6px 8px;border-radius:7px;background:var(--card);border:1px solid var(--border);font-size:11px;max-height:78px;overflow:hidden;line-height:1.4;">${escHtml(n.textContent)}</div>`;
  }

  // Strictly obey CONTEXT.md "媒体信息" switch:
  // 打开后，在有内容的图片、视频、音频节点上显示产出模型；图片同时显示尺寸和体积。
  const showMediaInfo = state.collabRoom && state.collabRoom.mediaInfoVisible;
  const hasProducedContent = Boolean(n.producedModel) && (Boolean(n.mediaUrl) || Boolean(n.mediaMeta) || n.status === "ready");
  if (showMediaInfo && hasProducedContent && n.kind !== "script") {
    const isImageLike = n.kind === "image" || n.kind === "character" || n.kind === "scene";
    let extraDimSize = "";
    if (isImageLike && n.mediaMeta) {
      const dimPart = n.mediaMeta.width && n.mediaMeta.height ? `${n.mediaMeta.width}×${n.mediaMeta.height}` : "";
      const sizePart = n.mediaMeta.sizeBytes ? fmtByteSize(n.mediaMeta.sizeBytes) : "";
      const joined = [dimPart, sizePart].filter(Boolean).join(" · ");
      if (joined) extraDimSize = `<br/>尺寸与体积：<code>${escHtml(joined)}</code>`;
    }
    previewHtml += `
      <div class="node-media-info-bar">
        产出模型：<code>${escHtml(n.producedModel)}</code>${extraDimSize}
      </div>
    `;
  }
  return previewHtml;
}

function paintCollabNodes() {
  const layer = document.getElementById("collabNodesLayer");
  if (!layer || !state.collabRoom) return;
  layer.innerHTML = "";

  const selfPeerId = state.collabSelf && state.collabSelf.peerId;
  const nodes = Object.values(state.collabRoom.nodes || {});

  for (const n of nodes) {
    const kMeta = NODE_KIND_META[n.kind] || NODE_KIND_META.storyboard;
    const lockedByOther = Boolean(n.lockedBy) && (!selfPeerId || (n.lockedByPeerId && n.lockedByPeerId !== selfPeerId));
    const isSelected = state.selectedNodeIds.has(n.id) || n.id === state.selectedNodeId;

    const el = document.createElement("div");
    el.dataset.nodeId = n.id;
    el.className =
      "canvas-node" +
      (isSelected ? " selected" : "") +
      (lockedByOther ? " locked-other" : "") +
      (n.status === "generating" ? " generating" : "");
    el.style.left = n.x + "px";
    el.style.top = n.y + "px";

    const sbTag =
      n.kind === "storyboard" && n.storyboard
        ? `<div style="font-size:10.5px;color:var(--accent);margin-bottom:4px;">🎥 ${escHtml(n.storyboard.cameraMotion || "推镜头")} · ${escHtml(n.storyboard.shotSize || "中景")} · ${n.storyboard.durationSec || 5}s · ${escHtml(n.storyboard.aspectRatio || "16:9")}</div>`
        : "";

    el.innerHTML = `
      <div class="node-port node-port-in" data-port-in="${escHtml(n.id)}" title="拖入此处建立连线"></div>
      <div class="node-port node-port-out" data-port-out="${escHtml(n.id)}" title="从此拖出贝塞尔连线"></div>
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:5px;">
        <span class="node-tag">${kMeta.icon} ${escHtml(kMeta.label)}</span>
        <span class="muted" style="font-size:10.5px;">${n.lockedBy ? "🔒 " + escHtml(n.lockedBy) : "v" + n.lamport}</span>
      </div>
      <div style="font-weight:700;font-size:13px;margin-bottom:3px;">${escHtml(n.title)}</div>
      ${sbTag}
      <div class="muted" style="font-size:11.5px;line-height:1.38;margin-bottom:5px;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;">${escHtml(n.prompt)}</div>
      ${renderNodeMediaPreviewHtml(n)}
      <div style="font-size:10.5px;color:var(--muted);margin-top:5px;">
        选用模型：<code>${escHtml(n.selectedModel || "-")}</code>
      </div>
    `;

    // 右侧输出端口拖拽连线
    const outPort = el.querySelector("[data-port-out]");
    if (outPort) {
      outPort.onmousedown = (pe) => {
        pe.stopPropagation();
        pe.preventDefault();
        if (!canEditCanvas()) {
          toast("当前角色不可新增连线");
          return;
        }
        state.linkingFromId = n.id;
        state.linkingMouse = { x: n.x + 268, y: n.y + 62 };
        const onLinkUp = (ue) => {
          window.removeEventListener("mouseup", onLinkUp);
          const targetIn = ue.target && ue.target.closest && ue.target.closest("[data-port-in]");
          const targetNodeEl = ue.target && ue.target.closest && ue.target.closest(".canvas-node");
          const toId = targetIn
            ? targetIn.dataset.portIn
            : targetNodeEl
              ? targetNodeEl.dataset.nodeId
              : "";
          if (toId && toId !== state.linkingFromId && state.collabWs && state.collabWs.readyState === 1) {
            pushCanvasUndoSnapshot();
            state.collabWs.send(JSON.stringify({ type: "edge_add", fromId: state.linkingFromId, toId }));
          }
          state.linkingFromId = "";
          state.linkingMouse = null;
          paintEdgesOnly();
        };
        window.addEventListener("mouseup", onLinkUp);
      };
    }

    // 右键快捷锁定 / 解锁节点
    el.oncontextmenu = (ce) => {
      ce.preventDefault();
      if (!canEditCanvas()) return;
      toggleNodeLock(n);
    };

    // 拖拽移动（支持多选框选批量平移，发送无冲突字段级 node_move！）
    el.onmousedown = (downEv) => {
      if (downEv.button !== 0 || state.spacePressed || state.canvasTool === "pan" || state.canvasTool === "comment") return;
      downEv.stopPropagation();

      if (downEv.shiftKey) {
        if (state.selectedNodeIds.has(n.id)) state.selectedNodeIds.delete(n.id);
        else state.selectedNodeIds.add(n.id);
      } else if (!state.selectedNodeIds.has(n.id)) {
        state.selectedNodeIds = new Set([n.id]);
      }
      state.selectedNodeId = n.id;
      document.querySelectorAll(".canvas-node").forEach((card) => {
        card.classList.toggle("selected", state.selectedNodeIds.has(card.dataset.nodeId));
      });
      paintNodeInspector(n);

      if (!canEditCanvas()) return;

      const movingIds = Array.from(state.selectedNodeIds);
      const origins = new Map();
      for (const mid of movingIds) {
        const mn = state.collabRoom.nodes[mid];
        if (mn) origins.set(mid, { x: mn.x, y: mn.y });
      }
      const startClientX = downEv.clientX;
      const startClientY = downEv.clientY;
      let movedAny = false;
      let lastMoveSent = 0;

      const onMove = (moveEv) => {
        const dx = (moveEv.clientX - startClientX) / state.canvasView.zoom;
        const dy = (moveEv.clientY - startClientY) / state.canvasView.zoom;
        if (Math.abs(dx) < 2 && Math.abs(dy) < 2 && !movedAny) return;
        if (!movedAny) {
          pushCanvasUndoSnapshot();
          movedAny = true;
        }
        const now = performance.now();
        const shouldSend = now - lastMoveSent >= 45;
        if (shouldSend) lastMoveSent = now;

        for (const [mid, orig] of origins.entries()) {
          const mn = state.collabRoom.nodes[mid];
          if (!mn) continue;
          mn.x = Math.max(10, Math.round(orig.x + dx));
          mn.y = Math.max(10, Math.round(orig.y + dy));
          const domCard = layer.querySelector(`.canvas-node[data-node-id="${CSS.escape(mid)}"]`);
          if (domCard) {
            domCard.style.left = mn.x + "px";
            domCard.style.top = mn.y + "px";
          }
          if (shouldSend && state.collabWs && state.collabWs.readyState === 1) {
            state.collabWs.send(JSON.stringify({ type: "node_move", nodeId: mid, x: mn.x, y: mn.y }));
          }
        }
        paintEdgesOnly();
        paintMinimap();
      };

      const onUp = () => {
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
        if (movedAny && state.collabWs && state.collabWs.readyState === 1) {
          for (const mid of origins.keys()) {
            const mn = state.collabRoom.nodes[mid];
            if (mn) {
              state.collabWs.send(JSON.stringify({ type: "node_move", nodeId: mid, x: mn.x, y: mn.y }));
            }
          }
        }
      };
      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    };

    layer.appendChild(el);
  }

  paintEdgesOnly();
  const active = state.collabRoom.nodes[state.selectedNodeId] || nodes[0];
  if (active) paintNodeInspector(active);
  else {
    const box = document.getElementById("nodeInspectorFields");
    if (box) box.innerHTML = `<div class="muted">画布暂无选中节点，点击左上角快捷栏即可创建节点。</div>`;
  }
}

function paintEdgesOnly() {
  const svg = document.getElementById("collabEdgesSvg");
  if (!svg || !state.collabRoom) return;
  const edges = Object.values(state.collabRoom.edges || {});
  let htmlParts = edges
    .map((e) => {
      const a = state.collabRoom.nodes[e.fromId];
      const b = state.collabRoom.nodes[e.toId];
      if (!a || !b) return "";
      const x1 = a.x + 268;
      const y1 = a.y + 62;
      const x2 = b.x;
      const y2 = b.y + 62;
      const ctrl = Math.max(60, Math.abs(x2 - x1) * 0.45);
      const d = `M ${x1} ${y1} C ${x1 + ctrl} ${y1}, ${x2 - ctrl} ${y2}, ${x2} ${y2}`;
      return `<path class="edge-hit" data-edge-id="${escHtml(e.id)}" d="${d}" stroke="var(--accent)" stroke-width="2.5" fill="none" stroke-dasharray="6,4"><title>点击删除此连线</title></path>`;
    })
    .join("");

  if (state.linkingFromId && state.linkingMouse && state.collabRoom.nodes[state.linkingFromId]) {
    const src = state.collabRoom.nodes[state.linkingFromId];
    const x1 = src.x + 268;
    const y1 = src.y + 62;
    const x2 = state.linkingMouse.x;
    const y2 = state.linkingMouse.y;
    htmlParts += `<path d="M ${x1} ${y1} C ${x1 + 70} ${y1}, ${x2 - 70} ${y2}, ${x2} ${y2}" stroke="#2563eb" stroke-width="2.5" fill="none" stroke-dasharray="4,4"/>`;
  }

  svg.innerHTML = htmlParts;
  svg.querySelectorAll("path.edge-hit").forEach((p) => {
    p.onclick = (ev) => {
      ev.stopPropagation();
      if (!canEditCanvas()) return;
      const eid = p.dataset.edgeId;
      if (eid && state.collabWs && state.collabWs.readyState === 1) {
        pushCanvasUndoSnapshot();
        state.collabWs.send(JSON.stringify({ type: "edge_delete", edgeId: eid }));
        toast("已删除节点连线");
      }
    };
  });
}

function paintCollabComments() {
  const layer = document.getElementById("collabCommentsLayer");
  if (!layer || !state.collabRoom) return;
  const comments = Object.values(state.collabRoom.comments || {});
  layer.innerHTML = comments
    .map(
      (c) => `
      <div class="canvas-comment-pin ${c.resolved ? "resolved" : ""}" style="left:${c.x}px;top:${c.y}px;border-color:${escHtml(c.color || "var(--accent)")};" data-cmt-id="${escHtml(c.id)}" title="点击切换批注已解决状态">
        <div style="font-weight:700;display:flex;justify-content:space-between;gap:6px;">
          <span>📌 ${escHtml(c.authorName)}</span>
          <span>${c.resolved ? "✅已解决" : "待处理"}</span>
        </div>
        <div style="margin-top:3px;line-height:1.35;">${escHtml(c.content)}</div>
      </div>
    `
    )
    .join("");

  layer.querySelectorAll(".canvas-comment-pin").forEach((pin) => {
    pin.onclick = (e) => {
      e.stopPropagation();
      if (!canCommentCanvas()) return;
      const cid = pin.dataset.cmtId;
      const c = state.collabRoom.comments[cid];
      if (c && state.collabWs && state.collabWs.readyState === 1) {
        state.collabWs.send(JSON.stringify({ type: "comment_resolve", commentId: cid, resolved: !c.resolved }));
      }
    };
  });
}

function toggleNodeLock(n) {
  if (!state.collabWs || state.collabWs.readyState !== 1) return;
  const isLocked = Boolean(n.lockedBy);
  const isOwner = state.collabSelf && state.collabSelf.role === "owner";
  if (isLocked) {
    state.collabWs.send(JSON.stringify({ type: "node_unlock", nodeId: n.id, force: Boolean(isOwner) }));
  } else {
    state.collabWs.send(JSON.stringify({ type: "node_lock", nodeId: n.id }));
  }
}

function extractDiagnosticFromError(err) {
  if (!err) return null;
  if (err.diagnostic && typeof err.diagnostic === "object") return err.diagnostic;
  if (err.payload && err.payload.diagnostic && typeof err.payload.diagnostic === "object") return err.payload.diagnostic;
  if (err.payload && err.payload.task && err.payload.task.diagnostic && typeof err.payload.task.diagnostic === "object") {
    return err.payload.task.diagnostic;
  }
  return null;
}

function showYingceDiagnosticError(err, actionTitle = "影策算力接口排障提示") {
  const diag = extractDiagnosticFromError(err);
  const hint = diag && diag.actionableHint ? String(diag.actionableHint).trim() : "";
  const rawMsg = (err && err.message) || "请求失败";
  if (hint) {
    openCanvasModal(
      `⚠️ ${actionTitle}`,
      `
        <div class="card" style="margin-bottom:10px;border-color:#dc2626;background:var(--surface);">
          <div style="font-weight:700;color:#dc2626;margin-bottom:6px;">💡 中文排障建议</div>
          <div style="font-size:13.5px;line-height:1.65;">${escHtml(hint)}</div>
        </div>
        <div class="muted" style="font-size:12px;line-height:1.6;word-break:break-all;">
          <div>错误详情：${escHtml(rawMsg)}</div>
          ${diag.stage ? `<div>诊断阶段：<code>${escHtml(diag.stage)}</code>${diag.httpStatus ? ` · HTTP <code>${escHtml(diag.httpStatus)}</code>` : ""}${diag.latencyMs ? ` · 耗时 <code>${escHtml(diag.latencyMs)} ms</code>` : ""}</div>` : ""}
          ${diag.resolvedUrl ? `<div>请求地址：<code>${escHtml(diag.resolvedUrl)}</code></div>` : ""}
          ${diag.upstreamCode ? `<div>上游错误码：<code>${escHtml(diag.upstreamCode)}</code></div>` : ""}
          ${diag.upstreamMessage && diag.upstreamMessage !== rawMsg ? `<div>上游原文：<code>${escHtml(diag.upstreamMessage)}</code></div>` : ""}
        </div>
        <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px;">
          <button class="btn btn-sm" onclick="openYingcePluginsModal()">🔌 检查模型渠道配置</button>
          <button class="btn btn-primary btn-sm" onclick="closeCanvasModal()">我知道了</button>
        </div>
      `
    );
    toast(`⚠️ ${hint}`);
    return;
  }
  toast(`${actionTitle}：${rawMsg}`);
}

window.cancelCanvasTask = async (taskId) => {
  try {
    await api(`/api/v1/yingce/tasks/${encodeURIComponent(taskId)}/cancel`, { method: "POST" });
    toast("已取消生成任务，预冻结积分已 100% 原路退回");
    await refreshMembership();
  } catch (e) {
    showYingceDiagnosticError(e, "取消生成任务失败");
  }
};

function paintNodeInspector(n) {
  const box = document.getElementById("nodeInspectorFields");
  if (!box || !n) return;
  const editable = canEditCanvas();
  const kMeta = NODE_KIND_META[n.kind] || NODE_KIND_META.storyboard;
  const allNodes = Object.values((state.collabRoom && state.collabRoom.nodes) || {});

  // Build deduplicated model suggestions: capability presets + all presets + channel defaults + probe-discovered models + current value
  const seenModels = new Set();
  const modelSuggestions = [];
  const pushModelSuggestion = (modelId, label) => {
    const id = String(modelId || "").trim();
    if (!id || seenModels.has(id)) return;
    seenModels.add(id);
    modelSuggestions.push({ modelId: id, label: label || id });
  };
  const allPresets = state.yingceMeta.models || [];
  allPresets
    .filter((m) => m.capability === kMeta.cap)
    .forEach((m) => pushModelSuggestion(m.modelId, `${m.label} (${m.basePoints || 6}分)`));
  (state.yingceMeta.discoveredModels || []).forEach((mid) => pushModelSuggestion(mid, `${mid} (探测发现)`));
  (state.yingceMeta.channels || []).forEach((c) => {
    if (c.defaultModel) pushModelSuggestion(c.defaultModel, `${c.defaultModel} (渠道默认: ${c.name})`);
  });
  allPresets.forEach((m) => pushModelSuggestion(m.modelId, `${m.label} (${m.basePoints || 6}分)`));
  if (n.selectedModel) pushModelSuggestion(n.selectedModel, n.selectedModel);

  const chOptions = [
    `<option value="">自动路由 (优先个人BYOK零扣分 -> 系统渠道)</option>`,
    ...(state.yingceMeta.channels || [])
      .filter((c) => c.enabled)
      .map(
        (c) =>
          `<option value="${escHtml(c.id)}" ${n.selectedChannelId === c.id ? "selected" : ""}>${c.scope === "user" ? "🔑 [BYOK零扣分] " : "🏢 [系统] "}${escHtml(c.name)}</option>`
      ),
  ].join("");

  const frameRefOpts = (selectedId) =>
    `<option value="">(不绑定)</option>` +
    allNodes
      .filter((x) => x.id !== n.id)
      .map(
        (x) =>
          `<option value="${escHtml(x.id)}" ${x.id === selectedId ? "selected" : ""}>${escHtml(x.title)}${x.mediaUrl ? " (含图)" : ""}</option>`
      )
      .join("");

  const sb = n.storyboard || {};
  const storyboardFieldsHtml =
    n.kind === "storyboard"
      ? `
      <div style="padding:8px;border-radius:8px;background:var(--surface);border:1px solid var(--border);display:flex;flex-direction:column;gap:6px;">
        <div style="font-size:11.5px;font-weight:700;color:var(--accent);">🎥 分镜卡首尾帧与运镜参数</div>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;">
          <div>
            <label class="muted" style="font-size:11px;">首帧引用</label>
            <select id="inspSbFirstFrame" class="input-field" style="padding:5px;font-size:11.5px;" ${!editable ? "disabled" : ""}>${frameRefOpts(sb.firstFrameNodeId)}</select>
          </div>
          <div>
            <label class="muted" style="font-size:11px;">尾帧引用</label>
            <select id="inspSbLastFrame" class="input-field" style="padding:5px;font-size:11.5px;" ${!editable ? "disabled" : ""}>${frameRefOpts(sb.lastFrameNodeId)}</select>
          </div>
          <div>
            <label class="muted" style="font-size:11px;">运镜调度</label>
            <select id="inspSbMotion" class="input-field" style="padding:5px;font-size:11.5px;" ${!editable ? "disabled" : ""}>
              ${["推镜头", "拉镜头", "环绕", "跟拍", "摇镜", "固定"].map((m) => `<option value="${m}" ${(sb.cameraMotion || "推镜头") === m ? "selected" : ""}>${m}</option>`).join("")}
            </select>
          </div>
          <div>
            <label class="muted" style="font-size:11px;">景别</label>
            <select id="inspSbShotSize" class="input-field" style="padding:5px;font-size:11.5px;" ${!editable ? "disabled" : ""}>
              ${["特写", "近景", "中景", "全景", "远景"].map((s) => `<option value="${s}" ${(sb.shotSize || "中景") === s ? "selected" : ""}>${s}</option>`).join("")}
            </select>
          </div>
          <div>
            <label class="muted" style="font-size:11px;">时长 (秒)</label>
            <input id="inspSbDuration" type="number" min="1" max="30" class="input-field" style="padding:5px;font-size:11.5px;" value="${sb.durationSec || 5}" ${!editable ? "disabled" : ""} />
          </div>
          <div>
            <label class="muted" style="font-size:11px;">画幅比例</label>
            <select id="inspSbAspect" class="input-field" style="padding:5px;font-size:11.5px;" ${!editable ? "disabled" : ""}>
              ${["16:9", "9:16", "1:1", "2.35:1"].map((ar) => `<option value="${ar}" ${(sb.aspectRatio || "16:9") === ar ? "selected" : ""}>${ar}</option>`).join("")}
            </select>
          </div>
        </div>
      </div>
    `
      : "";

  box.innerHTML = `
    <div style="display:grid;grid-template-columns:110px 1fr;gap:6px;">
      <select id="inspKind" class="input-field" style="padding:6px;font-size:12px;" ${!editable ? "disabled" : ""}>
        ${Object.entries(NODE_KIND_META)
          .map(([k, m]) => `<option value="${k}" ${n.kind === k ? "selected" : ""}>${m.icon} ${m.label}</option>`)
          .join("")}
      </select>
      <input id="inspTitle" class="input-field" style="padding:6px 9px;font-size:12.5px;" value="${escHtml(n.title)}" ${!editable ? "disabled" : ""} placeholder="节点标题" />
    </div>

    <div>
      <label class="muted" style="font-size:11.5px;">提示词 / 正文内容</label>
      <textarea id="inspPrompt" class="input-field" rows="3" style="width:100%;margin-top:3px;font-size:12px;" ${!editable ? "disabled" : ""}>${escHtml(n.prompt)}</textarea>
    </div>

    ${storyboardFieldsHtml}

    <div>
      <label class="muted" style="font-size:11.5px;font-weight:700;">选用模型 (支持预设下拉或自由输入任意自定义模型名)</label>
      <input id="inspModel" list="inspModelDatalist" class="input-field" style="width:100%;margin-top:3px;font-size:12px;" value="${escHtml(n.selectedModel || "")}" placeholder="输入或选择模型 ID，如 gpt-4o / deepseek-chat / seedance-2.0" ${!editable ? "disabled" : ""} />
      <datalist id="inspModelDatalist">
        ${modelSuggestions
          .map((m) => `<option value="${escHtml(m.modelId)}">${escHtml(m.label)}</option>`)
          .join("")}
      </datalist>
    </div>

    <div>
      <label class="muted" style="font-size:11.5px;">算力路由渠道</label>
      <select id="inspChannel" class="input-field" style="width:100%;margin-top:3px;font-size:12px;" ${!editable ? "disabled" : ""}>${chOptions}</select>
    </div>

    <div style="padding:7px 9px;border-radius:8px;background:var(--surface);border:1px solid var(--border);font-size:11.5px;">
      <div>产出模型：<strong><code>${escHtml(n.producedModel || "待生成 (生成成功后确定)")}</code></strong></div>
      ${
        n.mediaMeta
          ? `<div class="muted" style="margin-top:2px;">产物规格：${n.mediaMeta.width ? `${n.mediaMeta.width}×${n.mediaMeta.height} · ` : ""}${n.mediaMeta.durationSec ? `${n.mediaMeta.durationSec}s · ` : ""}${fmtByteSize(n.mediaMeta.sizeBytes)}</div>`
          : ""
      }
    </div>

    ${
      editable
        ? `
      <div style="display:flex;gap:6px;flex-wrap:wrap;">
        <button class="btn btn-sm" id="saveNodeBtn">💾 同步属性</button>
        <button class="btn btn-primary btn-sm" id="genNodeCreditBtn" ${n.status === "generating" ? "disabled" : ""}>⚡ ${n.status === "generating" ? "生成中…" : "生成此节点"}</button>
        <button class="btn btn-sm" id="lockNodeBtn">${n.lockedBy ? "🔓 解锁" : "🔒 锁定"}</button>
        <button class="btn btn-danger btn-sm" id="deleteNodeBtn">🗑</button>
      </div>
    `
        : `<div class="muted" style="font-size:11.5px;">🔒 当前角色为只读/批注权限，编辑与生成按钮已锁定。</div>`
    }
  `;

  if (!editable) return;

  const collectPatchedFields = () => {
    const fields = {
      kind: document.getElementById("inspKind").value,
      title: document.getElementById("inspTitle").value,
      prompt: document.getElementById("inspPrompt").value,
      selectedModel: document.getElementById("inspModel").value.trim(),
      selectedChannelId: document.getElementById("inspChannel").value,
    };
    if (n.kind === "storyboard" || fields.kind === "storyboard") {
      const fEl = document.getElementById("inspSbFirstFrame");
      if (fEl) {
        fields.storyboard = {
          firstFrameNodeId: fEl.value,
          lastFrameNodeId: document.getElementById("inspSbLastFrame").value,
          cameraMotion: document.getElementById("inspSbMotion").value,
          shotSize: document.getElementById("inspSbShotSize").value,
          durationSec: Math.max(1, parseInt(document.getElementById("inspSbDuration").value || "5", 10)),
          aspectRatio: document.getElementById("inspSbAspect").value,
        };
      }
    }
    return fields;
  };

  document.getElementById("inspKind").onchange = () => {
    const newKind = document.getElementById("inspKind").value;
    const newMeta = NODE_KIND_META[newKind] || NODE_KIND_META.storyboard;
    n.kind = newKind;
    n.selectedModel = newMeta.defaultModel;
    if (newKind === "storyboard" && !n.storyboard) {
      n.storyboard = { cameraMotion: "推镜头", shotSize: "中景", durationSec: 5, aspectRatio: "16:9" };
    }
    paintNodeInspector(n);
  };

  document.getElementById("saveNodeBtn").onclick = () => {
    pushCanvasUndoSnapshot();
    const fields = collectPatchedFields();
    const baseLamport = Number(n.lamport || (state.collabRoom && state.collabRoom.lamport) || 0);
    Object.assign(n, fields);
    if (state.collabWs && state.collabWs.readyState === 1) {
      state.collabWs.send(JSON.stringify({ type: "node_patch", nodeId: n.id, fields, baseLamport }));
      toast("已按字段级无冲突补丁同步给房间全员");
    }
  };

  document.getElementById("lockNodeBtn").onclick = () => toggleNodeLock(n);

  document.getElementById("deleteNodeBtn").onclick = () => {
    if (state.collabWs && state.collabWs.readyState === 1) {
      pushCanvasUndoSnapshot();
      state.collabWs.send(JSON.stringify({ type: "node_delete", nodeId: n.id }));
    }
  };

  document.getElementById("genNodeCreditBtn").onclick = async () => {
    const fields = collectPatchedFields();
    const baseLamport = Number(n.lamport || (state.collabRoom && state.collabRoom.lamport) || 0);
    Object.assign(n, fields);
    if (state.collabWs && state.collabWs.readyState === 1) {
      state.collabWs.send(JSON.stringify({ type: "node_patch", nodeId: n.id, fields, baseLamport }));
    }
    const sbSpec = fields.storyboard || n.storyboard || {};
    const roomNodes = (state.collabRoom && state.collabRoom.nodes) || {};
    const refMediaUrl = (refNodeId) => {
      if (!refNodeId) return "";
      const refNode = roomNodes[refNodeId];
      return refNode && refNode.mediaUrl ? String(refNode.mediaUrl).trim() : "";
    };
    const firstFrameUrl = refMediaUrl(sbSpec.firstFrameNodeId);
    const lastFrameUrl = refMediaUrl(sbSpec.lastFrameNodeId);
    const payload = {
      roomId: state.collabRoom.id,
      nodeId: n.id,
      kind: fields.kind,
      title: fields.title,
      prompt: fields.prompt,
      selectedModel: fields.selectedModel,
      channelId: fields.selectedChannelId || "",
      aspectRatio: sbSpec.aspectRatio || "16:9",
      duration: sbSpec.durationSec || 5,
      cameraMotion: sbSpec.cameraMotion || "推镜头",
      async: true,
    };
    if (firstFrameUrl) payload.firstFrameUrl = firstFrameUrl;
    if (lastFrameUrl) payload.lastFrameUrl = lastFrameUrl;
    try {
      await api("/api/v1/yingce/tasks/generate", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      toast(`⚡ 已提交【${fields.selectedModel || "默认模型"}】算力生成任务，全员实时同步进度中…`);
      await refreshMembership();
    } catch (e) {
      showYingceDiagnosticError(e, "发起生成失败");
    }
  };
}

function paintCollabPeers() {
  const countEl = document.getElementById("peerCountLabel");
  const listEl = document.getElementById("peerListContainer");
  const cursorLayer = document.getElementById("collabPeersLayer");
  if (!countEl || !listEl || !cursorLayer) return;

  countEl.textContent = String(state.collabPeers.length);
  listEl.innerHTML = state.collabPeers
    .map((p) => {
      const isMe = state.collabSelf && p.peerId === state.collabSelf.peerId;
      return `<div style="display:flex;align-items:center;justify-content:space-between;gap:6px;margin-bottom:4px;cursor:pointer;" onclick="followPeerViewport(${jsArg(p.peerId)})">
        <span style="display:flex;align-items:center;gap:6px;">
          <span style="width:9px;height:9px;border-radius:50%;background:${escHtml(p.color)};display:inline-block;"></span>
          <span>${escHtml(p.displayName)}${isMe ? " (我)" : ""}</span>
        </span>
        <code style="font-size:10.5px;">${escHtml(p.role || "editor")}</code>
      </div>`;
    })
    .join("");

  cursorLayer.innerHTML = state.collabPeers
    .filter((p) => !state.collabSelf || p.peerId !== state.collabSelf.peerId)
    .map(
      (p) => `<div class="peer-cursor" style="transform:translate(${p.cursorX}px, ${p.cursorY}px);">
      <div class="peer-label" style="background:${escHtml(p.color)};">↖ ${escHtml(p.displayName)} (${escHtml(p.role || "")})</div>
    </div>`
    )
    .join("");
}

window.followPeerViewport = (peerId) => {
  const p = (state.collabPeers || []).find((x) => x.peerId === peerId);
  const stage = document.getElementById("collabStage");
  if (!p || !stage) return;
  const rect = stage.getBoundingClientRect();
  state.canvasView.x = Math.round(rect.width / 2 - p.cursorX * state.canvasView.zoom);
  state.canvasView.y = Math.round(rect.height / 2 - p.cursorY * state.canvasView.zoom);
  applyWorldTransform();
  toast(`已跟随 ${p.displayName} 的当前画布视角`);
};

function paintMinimap() {
  const cvs = document.getElementById("collabMinimap");
  const stage = document.getElementById("collabStage");
  if (!cvs || !stage || !state.collabRoom) return;
  const ctx = cvs.getContext("2d");
  const W = cvs.width;
  const H = cvs.height;
  const worldW = 2200;
  const worldH = 1500;
  const sx = W / worldW;
  const sy = H / worldH;

  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = "rgba(128, 140, 132, 0.08)";
  ctx.fillRect(0, 0, W, H);

  for (const n of Object.values(state.collabRoom.nodes || {})) {
    ctx.fillStyle = n.id === state.selectedNodeId ? "#26744e" : "rgba(90, 114, 100, 0.65)";
    ctx.fillRect(n.x * sx, n.y * sy, Math.max(10, 268 * sx), Math.max(6, 110 * sy));
  }
  for (const p of state.collabPeers || []) {
    ctx.fillStyle = p.color || "#dc2626";
    ctx.beginPath();
    ctx.arc(p.cursorX * sx, p.cursorY * sy, 3, 0, Math.PI * 2);
    ctx.fill();
  }

  const stageRect = stage.getBoundingClientRect();
  const vx = (-state.canvasView.x / state.canvasView.zoom) * sx;
  const vy = (-state.canvasView.y / state.canvasView.zoom) * sy;
  const vw = (stageRect.width / state.canvasView.zoom) * sx;
  const vh = (stageRect.height / state.canvasView.zoom) * sy;
  ctx.strokeStyle = "#2563eb";
  ctx.lineWidth = 1.5;
  ctx.strokeRect(vx, vy, vw, vh);
}

// =============================================================================
// Canvas 2.0 Modals: Comments, Rooms/Invites, Snapshots, Yingce Plugins/Channels
// =============================================================================

function openCanvasModal(title, bodyHtml) {
  document.getElementById("canvasModalTitle").textContent = title;
  document.getElementById("canvasModalBody").innerHTML = bodyHtml;
  document.getElementById("canvasModalBackdrop").classList.remove("hidden");
}

function closeCanvasModal() {
  document.getElementById("canvasModalBackdrop").classList.add("hidden");
}

function openAddCommentModalAt(wx, wy) {
  openCanvasModal(
    `📌 添加画布审片批注图钉 (坐标 ${wx}, ${wy})`,
    `
      <div class="form-row">
        <label>批注意见内容</label>
        <textarea id="newCommentInput" class="input-field" rows="3" placeholder="例如：第2秒拔剑火光偏暗，建议切换 Seedance 2.0 补强逆光粒子…"></textarea>
      </div>
      <div style="display:flex;justify-content:flex-end;gap:8px;">
        <button class="btn" onclick="closeCanvasModal()">取消</button>
        <button class="btn btn-primary" id="submitCommentPinBtn">📌 钉在画布上</button>
      </div>
    `
  );
  document.getElementById("submitCommentPinBtn").onclick = () => {
    const content = document.getElementById("newCommentInput").value.trim();
    if (!content) {
      toast("请输入批注内容");
      return;
    }
    if (state.collabWs && state.collabWs.readyState === 1) {
      state.collabWs.send(JSON.stringify({ type: "comment_add", x: wx, y: wy, content }));
    }
    setCanvasTool("select");
    closeCanvasModal();
  };
}

function openNewOrJoinRoomModal(mode) {
  if (mode === "create") {
    openCanvasModal(
      "✨ 新建多人实时协作画布房间",
      `
        <div class="form-row">
          <label>协作画布房间名称</label>
          <input id="newCollabRoomName" class="input-field" value="短剧新分集协同画布" />
        </div>
        <p class="muted">创建后您将成为该房间的 <code>owner (房主)</code>，可生成 <code>editor / commenter / viewer</code> 分角色邀请码。</p>
        <button class="btn btn-primary" id="confirmCreateRoomBtn">立即创建并进入房间</button>
      `
    );
    document.getElementById("confirmCreateRoomBtn").onclick = async () => {
      try {
        const name = document.getElementById("newCollabRoomName").value.trim();
        const res = await api("/api/v1/collab/rooms", { method: "POST", body: JSON.stringify({ name }) });
        state.activeRoomId = res.room.id;
        closeCanvasModal();
        toast("已创建新协作房间：" + res.room.name);
        renderCollabCanvas(document.getElementById("workspaceViewport"));
      } catch (e) {
        toast(e.message);
      }
    };
  } else {
    openCanvasModal(
      "🔑 凭邀请码加入多人协作房间",
      `
        <div class="form-row">
          <label>输入房主分享的邀请码 (例如 HH-ED-XXXXXX / HH-VW-XXXXXX)</label>
          <input id="joinInviteCodeInput" class="input-field" placeholder="粘贴邀请码…" />
        </div>
        <p class="muted">注：<code>editor</code> 邀请码受房主会员等级协同人数上限约束；<code>viewer</code> 只读观察者不占编辑席位。</p>
        <button class="btn btn-primary" id="confirmJoinRoomBtn">验证邀请码并加入画布</button>
      `
    );
    document.getElementById("confirmJoinRoomBtn").onclick = async () => {
      try {
        const inviteCode = document.getElementById("joinInviteCodeInput").value.trim();
        const res = await api("/api/v1/collab/rooms/join", {
          method: "POST",
          body: JSON.stringify({ inviteCode }),
        });
        state.activeRoomId = res.room.id;
        closeCanvasModal();
        toast(`🎉 成功加入【${res.room.name}】！已授予角色：${res.member.role}`);
        renderCollabCanvas(document.getElementById("workspaceViewport"));
      } catch (e) {
        toast(e.message);
      }
    };
  }
}

async function openCanvasInviteModal() {
  if (!state.collabRoom) return;
  let detail;
  try {
    detail = await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}`);
  } catch (e) {
    toast(e.message);
    return;
  }
  const room = detail.room;
  const isOwner = detail.role === "owner";
  const members = Object.values(room.members || {});
  const invites = Object.values(room.invites || {});

  const memberRows = members
    .map(
      (m) => `<tr>
        <td><strong>${escHtml(m.displayName)}</strong> <span class="muted">(${escHtml(m.userId)})</span></td>
        <td><span class="status-tag ${m.role === "owner" || m.role === "editor" ? "ok" : "warn"}">${escHtml(m.role)}</span></td>
        <td class="muted">${new Date(m.joinedAt).toLocaleString("zh-CN", { hour12: false })}</td>
      </tr>`
    )
    .join("");

  const inviteRows = invites
    .map(
      (inv) => `<tr>
        <td><code>${escHtml(inv.code)}</code></td>
        <td><span class="status-tag ${inv.role === "editor" ? "ok" : "warn"}">${escHtml(inv.role)}</span></td>
        <td>${inv.usedCount}${inv.maxUses ? "/" + inv.maxUses : " (不限次)"}</td>
        <td class="muted">${new Date(inv.ExpiresAt || inv.expiresAt).toLocaleString("zh-CN", { hour12: false })}</td>
        <td><button class="btn btn-sm" onclick="navigator.clipboard && navigator.clipboard.writeText(${jsArg(inv.code)});toast('已复制邀请码 ' + ${jsArg(inv.code)})">复制</button></td>
      </tr>`
    )
    .join("");

  openCanvasModal(
    `🔗 房间权限分级与邀请码管理 · ${room.name}`,
    `
      <div class="card" style="margin-bottom:12px;background:var(--surface);">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
          <div>
            <strong>房主会员配额：${escHtml(detail.planName)}</strong>
            <div class="muted">最大协同编辑席位 (MaxCollabEditors)：<strong>${detail.maxCollabEditors} 人</strong> · <code>viewer</code> 只读观察者与 <code>commenter</code> 批注者不占编辑席位！</div>
          </div>
          <button class="btn btn-sm" onclick="closeCanvasModal();navigateTo('recharge-center')">💎 升级会员扩充席位</button>
        </div>
      </div>

      ${
        isOwner
          ? `
        <div class="card" style="margin-bottom:14px;">
          <h3>✨ 生成分角色协作邀请码 (仅房主可用)</h3>
          <div style="display:grid;grid-template-columns:1fr 140px 130px auto;gap:8px;align-items:end;margin-top:8px;">
            <div>
              <label class="muted" style="font-size:11.5px;">授予房间角色</label>
              <select id="invRoleSelect" class="input-field">
                <option value="editor">✏️ editor (可编辑节点/连线/生成)</option>
                <option value="commenter">📌 commenter (仅浏览与打批注图钉)</option>
                <option value="viewer">👁 viewer (只读浏览 · 不占编辑席位)</option>
              </select>
            </div>
            <div>
              <label class="muted" style="font-size:11.5px;">有效期 (小时)</label>
              <input id="invHoursInput" type="number" min="1" max="720" value="72" class="input-field" />
            </div>
            <div>
              <label class="muted" style="font-size:11.5px;">次数上限 (0不限)</label>
              <input id="invMaxUsesInput" type="number" min="0" value="0" class="input-field" />
            </div>
            <button class="btn btn-primary" id="genRoomInviteBtn">+ 生成邀请码</button>
          </div>
          <table class="table-clean" style="margin-top:12px;">
            <thead><tr><th>邀请码</th><th>绑定角色</th><th>已用次数</th><th>过期时间</th><th>操作</th></tr></thead>
            <tbody>${inviteRows || "<tr><td colspan='5'>暂无邀请码</td></tr>"}</tbody>
          </table>
        </div>
      `
          : `<div class="card" style="margin-bottom:14px;"><span class="muted">您当前角色为 <code>${escHtml(detail.role)}</code>，仅房主可签发新邀请码。</span></div>`
      }

      <div class="card">
        <h3>👥 房间持久化成员列表 (${members.length})</h3>
        <table class="table-clean">
          <thead><tr><th>成员昵称</th><th>房间权限角色</th><th>加入时间</th></tr></thead>
          <tbody>${memberRows}</tbody>
        </table>
      </div>
    `
  );

  const genBtn = document.getElementById("genRoomInviteBtn");
  if (genBtn) {
    genBtn.onclick = async () => {
      try {
        const role = document.getElementById("invRoleSelect").value;
        const expiresInHours = parseInt(document.getElementById("invHoursInput").value || "72", 10);
        const maxUses = parseInt(document.getElementById("invMaxUsesInput").value || "0", 10);
        const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(room.id)}/invites`, {
          method: "POST",
          body: JSON.stringify({ role, expiresInHours, maxUses }),
        });
        toast(`已生成 ${role} 邀请码：${res.invite.code}`);
        openCanvasInviteModal();
      } catch (e) {
        toast(e.message);
      }
    };
  }
}

async function openCanvasSnapshotsModal() {
  if (!state.collabRoom) return;
  let data;
  try {
    data = await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/snapshots`);
  } catch (e) {
    toast(e.message);
    return;
  }
  const editable = canEditCanvas();
  const snaps = data.snapshots || [];

  const rows = snaps
    .map(
      (s) => `<tr>
        <td><strong>${escHtml(s.title)}</strong></td>
        <td><code>${escHtml(s.reason)}</code></td>
        <td>${s.nodeCount} 节点 / ${s.edgeCount} 连线</td>
        <td><code>#v${s.lamport}</code></td>
        <td class="muted">${escHtml(s.createdBy)} · ${new Date(s.createdAt).toLocaleTimeString()}</td>
        <td>
          ${
            editable
              ? `<button class="btn btn-primary btn-sm" onclick="restoreCanvasSnapshotById(${jsArg(s.id)})">⏪ 一键无损回滚</button>`
              : `<span class="muted">只读</span>`
          }
        </td>
      </tr>`
    )
    .join("");

  openCanvasModal(
    `🕒 画布历史版本快照与时间轴无损回滚 · 当前时钟 #v${data.currentLamport}`,
    `
      ${
        editable
          ? `
        <div style="display:flex;gap:8px;margin-bottom:14px;">
          <input id="newSnapTitleInput" class="input-field" placeholder="输入里程碑快照名称 (例如：第一集分镜精修定稿)…" value="手动里程碑快照 #v${data.currentLamport}" />
          <button class="btn btn-primary" id="createManualSnapBtn">+ 保存当前版本快照</button>
        </div>
      `
          : ""
      }
      <p class="muted" style="margin-bottom:10px;">回滚前系统会自动生成 <code>before_restore</code> 保护备份，并通过 WebSocket 向房间内全体在线协作者实时广播 <code>room_restored</code> 状态同步。</p>
      <table class="table-clean">
        <thead><tr><th>版本标题</th><th>来源类型</th><th>规模</th><th>Lamport</th><th>创建者 & 时间</th><th>回滚操作</th></tr></thead>
        <tbody>${rows || "<tr><td colspan='6'>暂无历史快照，点击上方按钮即可创建里程碑快照</td></tr>"}</tbody>
      </table>
    `
  );

  const createBtn = document.getElementById("createManualSnapBtn");
  if (createBtn) {
    createBtn.onclick = async () => {
      try {
        const title = document.getElementById("newSnapTitleInput").value.trim();
        await api(`/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/snapshots`, {
          method: "POST",
          body: JSON.stringify({ title, reason: "manual" }),
        });
        toast("✅ 已创建当前画布历史版本快照");
        openCanvasSnapshotsModal();
      } catch (e) {
        toast(e.message);
      }
    };
  }
}

window.restoreCanvasSnapshotById = async (snapId) => {
  if (!state.collabRoom) return;
  try {
    const res = await api(
      `/api/v1/collab/rooms/${encodeURIComponent(state.collabRoom.id)}/snapshots/${encodeURIComponent(snapId)}/restore`,
      { method: "POST", body: JSON.stringify({}) }
    );
    if (res.room) {
      state.collabRoom = res.room;
      paintCollabAll();
    }
    closeCanvasModal();
    toast("⏪ 历史快照无损回滚成功！全体在线成员已实时同步");
  } catch (e) {
    toast(e.message);
  }
};

async function openYingcePluginsModal() {
  await loadYingceMetadataAndRooms();
  const stats = state.yingceMeta.stats || {};
  const tab = state.yingceModalTab || "channels";
  const capFilter = state.yingceCapFilter || "";
  const isAdmin =
    !state.health ||
    state.health.mode !== "server" ||
    (state.conn.user && state.conn.user.role === "admin");

  const filteredPlugins = (state.yingceMeta.plugins || []).filter((p) => {
    if (!capFilter) return true;
    return (p.capabilities || []).includes(capFilter);
  });

  const channelRows = (state.yingceMeta.channels || [])
    .map(
      (c) => `<tr>
        <td>
          <strong>${escHtml(c.name)}</strong>
          ${c.defaultModel ? `<div class="muted" style="font-size:11px;">默认模型：<code>${escHtml(c.defaultModel)}</code></div>` : ""}
        </td>
        <td><span class="status-tag ${c.scope === "user" ? "ok" : "warn"}">${c.scope === "user" ? "🔑 个人BYOK (0积分)" : "🏢 系统共享"}</span></td>
        <td><code>${escHtml(c.providerId)}</code></td>
        <td class="muted" style="max-width:170px;overflow:hidden;text-overflow:ellipsis;"><code>${escHtml(c.baseUrl)}</code></td>
        <td><code>${escHtml((c.maskedSecrets && c.maskedSecrets.apiKey) || "已加密")}</code></td>
        <td style="white-space:nowrap;">
          <button class="btn btn-sm" onclick="probeSavedYingceChannel(${jsArg(c.id)})">🔍 测连</button>
          ${
            c.id === "sys-yingce-studio"
              ? `<span class="muted" style="margin-left:4px;">内置保底</span>`
              : `<button class="btn btn-danger btn-sm" style="margin-left:4px;" onclick="deleteYingceChannel(${jsArg(c.id)})">删除</button>`
          }
        </td>
      </tr>`
    )
    .join("");

  const providerOptions = (state.yingceMeta.providers || [])
    .map(
      (d) =>
        `<option value="${escHtml(d.provider.id)}">${escHtml(d.provider.label)} (${escHtml(d.pluginId)} · ${(d.provider.capabilities || []).join("/")})</option>`
    )
    .join("");

  const pluginRows = filteredPlugins
    .slice(0, 130)
    .map(
      (p) => `<tr>
        <td><code>${escHtml(p.id)}</code></td>
        <td><strong>${escHtml(p.name)}</strong> <span class="muted">v${escHtml(p.version)}</span></td>
        <td>${(p.capabilities || []).map((c) => `<span class="nav-badge">${escHtml(c)}</span>`).join(" ") || `<span class="muted">扩展/支付</span>`}</td>
        <td><code>${escHtml((p.providerIds || []).join(", ") || "-")}</code></td>
        <td><span class="muted">${p.sourceKind === "yingce_repo" ? "影策全量包" : "内置核心包"}</span></td>
      </tr>`
    )
    .join("");

  openCanvasModal(
    `🔌 影策 yingce.plugin/v2 协议插件库 (${stats.totalPlugins || filteredPlugins.length} 个已加载) & 加密渠道网关`,
    `
      <div class="seg-tabs">
        <button class="${tab === "channels" ? "active" : ""}" onclick="switchYingceModalTab('channels')">🔐 系统 / 个人 BYOK 算力渠道配置 (AES-256-GCM)</button>
        <button class="${tab === "plugins" ? "active" : ""}" onclick="switchYingceModalTab('plugins')">📦 已加载 yingce.plugin/v2 协议清单 (${stats.totalPlugins || 0})</button>
      </div>

      ${
        tab === "channels"
          ? `
        <div class="card" style="margin-bottom:14px;background:var(--surface);">
          <h3 style="margin-bottom:8px;">+ 新增加密模型算力渠道</h3>
          <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;">
            <div class="form-row" style="margin:0;">
              <label>渠道归属范围</label>
              <select id="ychScopeInput" class="input-field">
                <option value="user">🔑 个人自备渠道 (BYOK · 平台扣 0 积分)</option>
                ${isAdmin ? `<option value="system">🏢 系统级共享渠道 (按会员折扣扣积分)</option>` : ""}
              </select>
            </div>
            <div class="form-row" style="margin:0;">
              <label>关联影策协议插件 (yingce.plugin/v2)</label>
              <select id="ychProviderInput" class="input-field">${providerOptions}</select>
            </div>
            <div class="form-row" style="margin:0;">
              <label>渠道显示名称</label>
              <input id="ychNameInput" class="input-field" placeholder="例如：我的 Seedance 2.0 专线" />
            </div>
            <div class="form-row" style="margin:0;">
              <label>自定义 Base URL (留空使用插件默认地址)</label>
              <input id="ychBaseUrlInput" class="input-field" placeholder="例如 https://api.openai.com 或 http://127.0.0.1:11434" />
            </div>
            <div class="form-row" style="margin:0;">
              <label>API Key 密钥 (AES-256-GCM 加密落盘，绝不明文回传)</label>
              <input id="ychApiKeyInput" type="password" class="input-field" placeholder="sk-..." />
            </div>
            <div class="form-row" style="margin:0;">
              <label>Secret Key (可选，火山/腾讯/阿里云等双密钥协议填写)</label>
              <input id="ychSecretKeyInput" type="password" class="input-field" placeholder="可选：留空表示单 API Key 鉴权" />
            </div>
            <div class="form-row" style="margin:0;">
              <label>默认模型 ID (可选，可点击下方测连自动发现并一键选用)</label>
              <input id="ychDefaultModelInput" class="input-field" placeholder="例如 gpt-4o / deepseek-chat / qwen2.5:14b" />
            </div>
            <div class="form-row" style="margin:0;display:flex;align-items:flex-end;padding-bottom:6px;">
              <label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer;font-size:12.5px;margin:0;">
                <input id="ychAllowLocalInput" type="checkbox" />
                <span>允许本地端点 (Ollama / LM Studio / ComfyUI)</span>
              </label>
            </div>
          </div>
          <div style="margin-top:10px;display:flex;justify-content:flex-end;gap:8px;flex-wrap:wrap;">
            <button class="btn" type="button" id="probeYingceChannelBtn">🔍 测试连接并拉取模型</button>
            <button class="btn btn-primary" type="button" id="saveYingceChannelBtn">🔐 AES-256-GCM 加密保存渠道</button>
          </div>
          <div id="ychProbeResultBox" style="margin-top:10px;"></div>
        </div>

        <table class="table-clean">
          <thead><tr><th>渠道名称</th><th>计费归属</th><th>协议 Provider</th><th>Base URL</th><th>脱敏密钥</th><th>操作</th></tr></thead>
          <tbody>${channelRows}</tbody>
        </table>
      `
          : `
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;flex-wrap:wrap;gap:8px;">
          <div style="display:flex;gap:6px;">
            ${[
              ["", "全部协议"],
              ["video", "🎞 视频协议"],
              ["image", "🖼 图片协议"],
              ["text", "📜 文本协议"],
              ["audio", "🔊 音频协议"],
            ]
              .map(
                ([val, lbl]) =>
                  `<button class="btn btn-sm ${capFilter === val ? "btn-primary" : ""}" onclick="filterYingcePluginsCap(${jsArg(val)})">${escHtml(lbl)}</button>`
              )
              .join("")}
          </div>
          <span class="muted">扫描源条目：<code>${stats.rawEntriesScanned || 0}</code> · 独立插件：<code>${stats.totalPlugins || 0}</code> · Provider数：<code>${stats.totalProviders || 0}</code></span>
        </div>
        <div style="max-height:420px;overflow-y:auto;">
          <table class="table-clean">
            <thead><tr><th>插件 ID</th><th>名称与版本</th><th>多模态能力</th><th>贡献 Provider ID</th><th>加载源</th></tr></thead>
            <tbody>${pluginRows}</tbody>
          </table>
        </div>
      `
      }
    `
  );

  const renderProbeResultHtml = (rawRes) => {
    const res = (rawRes && (rawRes.result || rawRes.probe)) || rawRes || {};
    const diag = res.diagnostic || {};
    const connected = Boolean(res.connected);
    const latency = res.latencyMs != null ? res.latencyMs : diag.latencyMs;
    const hint = diag.actionableHint || (connected ? "上游连通性验证通过" : diag.upstreamMessage || "连接测试失败");
    const discovered = Array.isArray(res.discoveredModels) ? res.discoveredModels.filter(Boolean) : [];
    if (discovered.length) {
      const merged = new Set([...(state.yingceMeta.discoveredModels || []), ...discovered]);
      state.yingceMeta.discoveredModels = Array.from(merged);
      if (state.collabRoom && state.selectedNodeId && state.collabRoom.nodes[state.selectedNodeId]) {
        paintNodeInspector(state.collabRoom.nodes[state.selectedNodeId]);
      }
    }
    return `
      <div style="padding:10px 12px;border-radius:8px;border:1px solid ${connected ? "var(--accent)" : "#dc2626"};background:var(--card);font-size:12.5px;">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:6px;">
          <div>
            <span class="status-tag ${connected ? "ok" : "err"}">${connected ? "✅ 连接成功" : "❌ 连接失败"}</span>
            ${latency != null ? `<span class="nav-badge" style="margin-left:6px;">延迟 ${escHtml(latency)} ms</span>` : ""}
            ${res.httpStatus ? `<span class="nav-badge" style="margin-left:4px;">HTTP ${escHtml(res.httpStatus)}</span>` : ""}
            ${res.probeMethod ? `<span class="nav-badge" style="margin-left:4px;">${escHtml(res.probeMethod)}</span>` : ""}
          </div>
          ${res.resolvedUrl ? `<code class="muted" style="font-size:11px;max-width:340px;overflow:hidden;text-overflow:ellipsis;">${escHtml(res.resolvedUrl)}</code>` : ""}
        </div>
        <div style="margin-top:6px;line-height:1.55;">
          <strong>💡 诊断提示：</strong>${escHtml(hint)}
        </div>
        ${!connected && diag.upstreamMessage && diag.upstreamMessage !== hint ? `<div class="muted" style="margin-top:4px;font-size:11.5px;word-break:break-all;">上游返回：<code>${escHtml(diag.upstreamMessage)}</code></div>` : ""}
        ${
          discovered.length
            ? `<div style="margin-top:8px;">
                <div class="muted" style="font-size:11.5px;margin-bottom:4px;">已发现可用模型 (${discovered.length} 个，点击即可一键选用为渠道默认模型并同步至节点检查器)：</div>
                <div style="display:flex;gap:6px;flex-wrap:wrap;max-height:130px;overflow-y:auto;">
                  ${discovered
                    .slice(0, 80)
                    .map(
                      (m) =>
                        `<button type="button" class="btn btn-sm" style="padding:2px 8px;font-size:11.5px;" onclick="selectProbedYingceModel(${jsArg(m)})">${escHtml(m)}</button>`
                    )
                    .join("")}
                </div>
              </div>`
            : ""
        }
      </div>
    `;
  };

  window.selectProbedYingceModel = (modelName) => {
    const inp = document.getElementById("ychDefaultModelInput");
    if (inp) inp.value = modelName;
    const inspModelEl = document.getElementById("inspModel");
    if (inspModelEl && !inspModelEl.disabled) {
      inspModelEl.value = modelName;
    }
    toast(`✅ 已一键选用模型：${modelName}`);
  };

  window.probeSavedYingceChannel = async (channelId) => {
    const box = document.getElementById("ychProbeResultBox");
    if (box) box.innerHTML = `<div class="muted" style="padding:8px;">⏳ 正在探测已保存渠道连接并拉取模型列表…</div>`;
    try {
      const res = await api("/api/v1/yingce/channels/probe", {
        method: "POST",
        body: JSON.stringify({ channelId }),
      });
      if (box) box.innerHTML = renderProbeResultHtml(res);
    } catch (e) {
      const diag = extractDiagnosticFromError(e);
      if (box) {
        box.innerHTML = renderProbeResultHtml({
          connected: false,
          latencyMs: (diag && diag.latencyMs) || 0,
          httpStatus: (diag && diag.httpStatus) || e.status || 0,
          diagnostic: diag || { actionableHint: e.message },
        });
      }
      showYingceDiagnosticError(e, "渠道连通性探测失败");
    }
  };

  const provSel = document.getElementById("ychProviderInput");
  const baseUrlInp = document.getElementById("ychBaseUrlInput");
  const allowLocalChk = document.getElementById("ychAllowLocalInput");
  const autoDetectLocalFlag = () => {
    if (!allowLocalChk) return;
    const pv = (provSel ? provSel.value : "").toLowerCase();
    const bu = (baseUrlInp ? baseUrlInp.value : "").toLowerCase();
    if (
      /ollama|lmstudio|comfy|local/.test(pv) ||
      /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(bu)
    ) {
      allowLocalChk.checked = true;
    }
  };
  if (provSel) provSel.addEventListener("change", autoDetectLocalFlag);
  if (baseUrlInp) baseUrlInp.addEventListener("blur", autoDetectLocalFlag);

  const probeBtn = document.getElementById("probeYingceChannelBtn");
  if (probeBtn) {
    probeBtn.onclick = async () => {
      const box = document.getElementById("ychProbeResultBox");
      const providerId = document.getElementById("ychProviderInput").value;
      const baseUrl = document.getElementById("ychBaseUrlInput").value.trim();
      const apiKey = document.getElementById("ychApiKeyInput").value.trim();
      const secretKey = document.getElementById("ychSecretKeyInput").value.trim();
      const model = document.getElementById("ychDefaultModelInput").value.trim();
      const allowLocalEndpoint = Boolean(document.getElementById("ychAllowLocalInput").checked);
      probeBtn.disabled = true;
      probeBtn.textContent = "⏳ 正在测试连接并拉取模型…";
      if (box) box.innerHTML = `<div class="muted" style="padding:8px;">⏳ 正在向目标端点发起连通性探测与模型列表拉取…</div>`;
      try {
        const credentials = {};
        if (apiKey) credentials.apiKey = apiKey;
        if (secretKey) credentials.secretKey = secretKey;
        const res = await api("/api/v1/yingce/channels/probe", {
          method: "POST",
          body: JSON.stringify({
            providerId,
            baseUrl,
            apiKey,
            secretKey,
            credentials,
            model,
            allowLocalEndpoint,
          }),
        });
        if (box) box.innerHTML = renderProbeResultHtml(res);
      } catch (e) {
        const diag = extractDiagnosticFromError(e);
        if (box) {
          box.innerHTML = renderProbeResultHtml({
            connected: false,
            latencyMs: (diag && diag.latencyMs) || 0,
            httpStatus: (diag && diag.httpStatus) || e.status || 0,
            diagnostic: diag || { actionableHint: e.message },
          });
        }
        showYingceDiagnosticError(e, "测试连接失败");
      } finally {
        probeBtn.disabled = false;
        probeBtn.textContent = "🔍 测试连接并拉取模型";
      }
    };
  }

  const saveBtn = document.getElementById("saveYingceChannelBtn");
  if (saveBtn) {
    saveBtn.onclick = async () => {
      try {
        const scope = document.getElementById("ychScopeInput").value;
        const providerId = document.getElementById("ychProviderInput").value;
        const name = document.getElementById("ychNameInput").value.trim();
        const baseUrl = document.getElementById("ychBaseUrlInput").value.trim();
        const apiKey = document.getElementById("ychApiKeyInput").value.trim();
        const secretKey = document.getElementById("ychSecretKeyInput").value.trim();
        const defaultModel = document.getElementById("ychDefaultModelInput").value.trim();
        const allowLocalEndpoint = Boolean(document.getElementById("ychAllowLocalInput").checked);
        const credentials = { apiKey };
        if (secretKey) credentials.secretKey = secretKey;
        await api("/api/v1/yingce/channels", {
          method: "POST",
          body: JSON.stringify({
            scope,
            providerId,
            name,
            baseUrl,
            defaultModel,
            allowLocalEndpoint,
            executionMode: "upstream",
            enabled: true,
            credentials,
          }),
        });
        toast("✅ 已通过 AES-256-GCM 加密保存模型算力渠道！");
        openYingcePluginsModal();
        if (state.collabRoom && state.selectedNodeId && state.collabRoom.nodes[state.selectedNodeId]) {
          paintNodeInspector(state.collabRoom.nodes[state.selectedNodeId]);
        }
      } catch (e) {
        showYingceDiagnosticError(e, "保存模型渠道失败");
      }
    };
  }
}

window.switchYingceModalTab = (tab) => {
  state.yingceModalTab = tab;
  openYingcePluginsModal();
};

window.filterYingcePluginsCap = (cap) => {
  state.yingceCapFilter = cap;
  openYingcePluginsModal();
};

window.deleteYingceChannel = async (channelId) => {
  try {
    await api("/api/v1/yingce/channels/delete", {
      method: "POST",
      body: JSON.stringify({ channelId }),
    });
    toast("已删除模型渠道");
    openYingcePluginsModal();
  } catch (e) {
    showYingceDiagnosticError(e, "删除模型渠道失败");
  }
};

// ============================================================================
// Instant Chat 2.0: Variable-Height Virtual Viewport, Rich Media, Dice & Drawer
// ============================================================================

const HUAHUA_STICKERS = [
  { code: "huahua_like", emoji: "❀", label: "花花点赞" },
  { code: "one_take", emoji: "🎬", label: "一次过稿" },
  { code: "power_max", emoji: "🔥", label: "算力拉满" },
  { code: "frame_exact", emoji: "✂", label: "帧精确对齐" },
  { code: "wrap_party", emoji: "🎉", label: "杀青大吉" },
  { code: "coffee_boost", emoji: "☕", label: "灵感续命" },
  { code: "frame_review", emoji: "👀", label: "盯帧审片" },
  { code: "fast_render", emoji: "🚀", label: "秒级出片" },
  { code: "idea_spark", emoji: "💡", label: "灵感暴击" },
  { code: "roger_that", emoji: "🫡", label: "收到马上改" },
  { code: "hit_drama", emoji: "💎", label: "爆款预定" },
  { code: "cat_chill", emoji: "🐱", label: "喘口气先" },
];

const QUICK_EMOJIS = ["👍", "👏", "❤️", "😂", "🔥", "🎉", "✅", "🙏", "✨", "💪", "🎯", "🥳"];

function isCurrentUserAdmin() {
  if (state.conn.user) return state.conn.user.role === "admin";
  return !state.health || state.health.mode !== "server";
}

function buildAuthMediaUrl(rawUrl) {
  if (!rawUrl) return "";
  const full = rawUrl.startsWith("http://") || rawUrl.startsWith("https://") ? rawUrl : apiBase() + rawUrl;
  if (state.conn.token) {
    const sep = full.includes("?") ? "&" : "?";
    return `${full}${sep}token=${encodeURIComponent(state.conn.token)}`;
  }
  return full;
}

function postDesktopShellMessage(payload) {
  try {
    if (window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function") {
      window.chrome.webview.postMessage(JSON.stringify(payload));
    }
  } catch (_) {}
}

function makeClientMsgId() {
  const rand = Math.random().toString(36).slice(2, 10);
  return `cmsg_${Date.now()}_${rand}`;
}

function computeTotalChatUnreads() {
  let unread = 0;
  let hasMention = false;
  for (const ch of state.chatChannels || []) {
    unread += Number(ch.unreadCount || 0);
    if (ch.hasMentionUnread) hasMention = true;
  }
  return { unread, hasMention };
}

function isActivelyReadingChannel(channelId) {
  if (document.hidden) return false;
  if (state.activeChannelId !== channelId) return false;
  return state.activeToolId === "team-chat" || state.chatDrawerOpen;
}

function updateGlobalChatIndicators() {
  const fab = document.getElementById("globalChatFab");
  const fabBadge = document.getElementById("globalChatFabBadge");
  const fabText = document.getElementById("globalChatFabText");
  const fabIcon = document.getElementById("globalChatFabIcon");
  const totals = computeTotalChatUnreads();

  if (fab) {
    const hideFab = state.activeToolId === "team-chat" || state.chatDrawerOpen || (state.health && state.health.authRequired && !state.conn.token);
    fab.classList.toggle("hidden", Boolean(hideFab));
    fab.classList.toggle("pulse-alert", totals.unread > 0);
    if (fabIcon) fabIcon.textContent = totals.unread > 0 ? "🔔" : "💬";
    if (fabText) fabText.textContent = totals.hasMention ? "有人@你" : totals.unread > 0 ? "新消息" : "聊天";
    if (fabBadge) {
      fabBadge.textContent = totals.unread > 99 ? "99+" : String(totals.unread);
      fabBadge.classList.toggle("hidden", totals.unread <= 0);
    }
  }

  if (totals.unread === 0) {
    postDesktopShellMessage({ type: "chat_clear_attention" });
  }
  syncDrawerChannelSelector();
}

async function bootstrapChatState() {
  try {
    const chData = await api("/api/v1/chat/channels", { skipAuthPrompt: true });
    state.chatChannels = chData.channels || [];
    state.chatContacts = chData.contacts || [];
    state.chatSelfProfile = chData.profile || null;
    if (!state.chatChannels.some((c) => c.id === state.activeChannelId)) {
      state.activeChannelId = (state.chatChannels[0] && state.chatChannels[0].id) || "group:all";
    }
    updateGlobalChatIndicators();
  } catch (_) {}
}

async function loadChannelMessagesInitial(channelId) {
  const qParam = state.chatChannelQuery ? `&q=${encodeURIComponent(state.chatChannelQuery)}` : "";
  const res = await api(`/api/v1/chat/messages?channelId=${encodeURIComponent(channelId)}&limit=80${qParam}`);
  const msgs = res.messages || [];
  state.chatByChannelCache.set(channelId, msgs);
  state.chatHasMoreByChannel.set(channelId, msgs.length >= 80 && !state.chatChannelQuery);
  if (channelId === state.activeChannelId) {
    state.chatMessages = msgs;
  }
  return msgs;
}

async function markChannelReadSilently(channelId, seqId = 0) {
  const ch = state.chatChannels.find((c) => c.id === channelId);
  if (ch) {
    ch.unreadCount = 0;
    ch.hasMentionUnread = false;
    if (seqId > (ch.lastReadSeqId || 0)) ch.lastReadSeqId = seqId;
  }
  renderSidebar();
  updateGlobalChatIndicators();
  if (state.activeToolId === "team-chat") renderChatSidebarTargets();
  try {
    await api("/api/v1/chat/read", {
      method: "POST",
      skipAuthPrompt: true,
      body: JSON.stringify({ channelId, seqId }),
    });
  } catch (_) {}
}

function ensureChatRealtimeConnected() {
  if (state.health && state.health.authRequired && !state.conn.token) return;
  if (state.chatWs && (state.chatWs.readyState === WebSocket.OPEN || state.chatWs.readyState === WebSocket.CONNECTING)) {
    return;
  }
  if (state.chatWsReconnectTimer) {
    clearTimeout(state.chatWsReconnectTimer);
    state.chatWsReconnectTimer = null;
  }

  let ws;
  try {
    ws = new WebSocket(buildWsUrl("/ws/chat"));
  } catch (_) {
    return;
  }
  state.chatWs = ws;

  ws.onmessage = async (ev) => {
    let data;
    try {
      data = JSON.parse(ev.data);
    } catch (_) {
      return;
    }

    if (data.type === "auth_revoked") {
      toast("⚡ " + (data.message || "账号权限已被撤销"));
      state.conn.token = "";
      state.conn.user = null;
      saveConn();
      updateConnBadges();
      openConnModal(data.message);
      return;
    }

    if (data.type === "chat_presence" && data.profile) {
      const p = data.profile;
      const idx = state.chatContacts.findIndex((c) => c.userId === p.userId);
      if (idx >= 0) state.chatContacts[idx] = p;
      else state.chatContacts.push(p);
      if (p.userId === effectiveUserId()) state.chatSelfProfile = p;
      for (const ch of state.chatChannels) {
        if (ch.kind === "direct" && ch.peerUserId === p.userId) {
          ch.peerOnline = p.online;
          if (p.displayName) ch.name = p.displayName;
        }
      }
      if (state.activeToolId === "team-chat") {
        renderChatSidebarTargets();
        updateActiveChatHeader();
      }
      return;
    }

    if (data.type === "chat_group_updated") {
      await bootstrapChatState();
      if (state.activeToolId === "team-chat") {
        renderChatSidebarTargets();
        updateActiveChatHeader();
      }
      return;
    }

    if (data.type === "chat_burst_done" && data.channelId === state.activeChannelId) {
      await loadChannelMessagesInitial(state.activeChannelId);
      if (state.chatMainViewport) state.chatMainViewport.setMessages(state.chatMessages, true);
      if (state.chatDrawerViewport) state.chatDrawerViewport.setMessages(state.chatMessages, true);
      updateActiveChatHeader();
      return;
    }

    if (data.type === "chat_recall" && data.messageId) {
      const chId = data.channelId || state.activeChannelId;
      const list = state.chatByChannelCache.get(chId);
      if (list) {
        const target = list.find((m) => m.id === data.messageId);
        if (target) {
          const recalledTxt =
            data.text ||
            (data.recalledBy
              ? `${data.recalledBy} 撤回了一条消息`
              : `${target.displayName || "成员"} 撤回了一条消息`);
          target.recalled = true;
          target.recalledBy = data.recalledBy || "";
          target.text = recalledTxt;
          target.mediaKind = "";
          target.mediaUrl = "";
          target.transcript = "";
          target.replyPreview = null;
        }
      }
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(data.messageId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(data.messageId);
      return;
    }

    if (data.type === "chat_mention" && data.message) {
      const m = data.message;
      if (m.senderId !== effectiveUserId()) {
        toast(`🔔 ${m.displayName} 在会话中 @了你：${m.text.slice(0, 36)}`);
        postDesktopShellMessage({
          type: "chat_attention",
          reason: "mention",
          badge: `${m.displayName} @了你`,
        });
      }
      return;
    }

    if (data.type === "chat_message" && data.message) {
      const msg = data.message;
      const myId = effectiveUserId();
      const fromMe = msg.senderId === myId;
      const mentionedMe = !fromMe && (msg.mentionAll || (Array.isArray(msg.mentionUserIds) && msg.mentionUserIds.includes(myId)));
      const isDirectToMe = !fromMe && msg.channelId.startsWith("dm:");

      // Ensure channel exists in state.chatChannels (e.g. newly initiated 1v1 DM)
      let ch = state.chatChannels.find((c) => c.id === msg.channelId);
      if (!ch) {
        await bootstrapChatState();
        ch = state.chatChannels.find((c) => c.id === msg.channelId);
      }

      // Append deduplicated to per-channel cache
      let cached = state.chatByChannelCache.get(msg.channelId);
      if (cached) {
        if (!cached.some((x) => x.id === msg.id)) {
          cached.push(msg);
        }
      }

      const activelyReading = isActivelyReadingChannel(msg.channelId);
      if (ch) {
        ch.lastSeqId = msg.seqId;
        ch.lastPreview = msg.text || `[${msg.mediaKind || "消息"}]`;
        ch.lastMessageAt = msg.createdAt;
        if (!fromMe && !activelyReading) {
          ch.unreadCount = Number(ch.unreadCount || 0) + 1;
          if (mentionedMe) ch.hasMentionUnread = true;
        }
      }

      if (msg.channelId === state.activeChannelId) {
        if (!state.chatMessages.some((x) => x.id === msg.id)) {
          state.chatMessages.push(msg);
        }
        const autoReadMain = state.chatMainViewport ? state.chatMainViewport.appendMessage(msg, fromMe) : false;
        const autoReadDrawer = state.chatDrawerViewport ? state.chatDrawerViewport.appendMessage(msg, fromMe) : false;
        if ((autoReadMain || autoReadDrawer) && activelyReading && !fromMe) {
          markChannelReadSilently(msg.channelId, msg.seqId);
        } else if (!fromMe && activelyReading && ch) {
          ch.unreadCount = Number(ch.unreadCount || 0) + 1;
          if (mentionedMe) ch.hasMentionUnread = true;
        }
        updateActiveChatHeader();
      }

      if ((isDirectToMe || mentionedMe) && (!activelyReading || document.hidden || !document.hasFocus())) {
        postDesktopShellMessage({
          type: "chat_attention",
          reason: mentionedMe ? "mention" : "dm",
          badge: mentionedMe ? `${msg.displayName} @了你` : `${msg.displayName} 私聊你`,
        });
        if (!activelyReading && isDirectToMe) {
          toast(`💬 ${msg.displayName} 私聊你：${(msg.text || "[富媒体消息]").slice(0, 32)}`);
        }
      }

      renderSidebar();
      updateGlobalChatIndicators();
      if (state.activeToolId === "team-chat") renderChatSidebarTargets();
    }
  };

  ws.onclose = () => {
    if (state.chatWs === ws) {
      state.chatWs = null;
      if (!(state.health && state.health.authRequired && !state.conn.token)) {
        state.chatWsReconnectTimer = setTimeout(() => ensureChatRealtimeConnected(), 2500);
      }
    }
  };
}

// ============================================================================
// Variable-Height Virtual Viewport (ResizeObserver + Binary Search Offsets)
// ============================================================================
class ChatVirtualViewport {
  constructor(scrollHost, phantom, newMsgPill, onStatsChange) {
    this.scrollHost = scrollHost;
    this.phantom = phantom;
    this.newMsgPill = newMsgPill;
    this.onStatsChange = onStatsChange;

    this.messages = [];
    this.heightMap = new Map();
    this.offsets = new Float64Array(1);
    this.mountedRows = new Map();
    this.stickToBottom = true;
    this.newBelowCount = 0;
    this.hasMentionBelow = false;
    this.loadingOlder = false;
    this.overscan = 5;
    this.lastWidth = scrollHost ? scrollHost.clientWidth : 0;

    this.rowResizeObserver =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver((entries) => this.handleRowResizes(entries))
        : null;

    this.hostResizeObserver =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(() => {
            if (!this.scrollHost) return;
            const w = this.scrollHost.clientWidth;
            if (w > 0 && Math.abs(w - this.lastWidth) > 8) {
              this.lastWidth = w;
              this.heightMap.clear();
              this.rebuildOffsets();
              this.render();
            }
          })
        : null;

    if (this.hostResizeObserver && this.scrollHost) {
      this.hostResizeObserver.observe(this.scrollHost);
    }

    this.boundOnScroll = () => this.onScroll();
    if (this.scrollHost) {
      this.scrollHost.addEventListener("scroll", this.boundOnScroll, { passive: true });
    }
    if (this.newMsgPill) {
      this.newMsgPill.onclick = () => this.scrollToBottom(true);
    }
  }

  destroy() {
    if (this.scrollHost) {
      this.scrollHost.removeEventListener("scroll", this.boundOnScroll);
    }
    if (this.rowResizeObserver) this.rowResizeObserver.disconnect();
    if (this.hostResizeObserver) this.hostResizeObserver.disconnect();
    this.mountedRows.clear();
  }

  estimateHeight(m) {
    if (m.recalled) return 42;
    let h = 58;
    if (m.replyPreview) h += 38;
    if (m.mediaKind === "dice") return h + 68;
    if (m.mediaKind === "sticker") return h + 74;
    if (m.mediaKind === "image") h += 176;
    if (m.mediaKind === "video") h += 156;
    if (m.mediaKind === "voice") {
      h += 44;
      if (state.chatExpandedTranscripts.has(m.id)) h += 52;
    }
    const textLen = (m.text || "").length;
    if (textLen > 0) {
      const extraLines = Math.floor(textLen / 28) + ((m.text || "").match(/\n/g) || []).length;
      h += 22 + extraLines * 20;
    }
    return h;
  }

  getRowHeight(m) {
    const cached = this.heightMap.get(m.id);
    return cached !== undefined ? cached : this.estimateHeight(m);
  }

  rebuildOffsets() {
    const n = this.messages.length;
    if (this.offsets.length !== n + 1) {
      this.offsets = new Float64Array(n + 1);
    }
    let acc = 8;
    this.offsets[0] = acc;
    for (let i = 0; i < n; i++) {
      acc += this.getRowHeight(this.messages[i]);
      this.offsets[i + 1] = acc;
    }
    if (this.phantom) {
      this.phantom.style.height = Math.max(acc + 8, 40) + "px";
    }
  }

  // O(log N) binary search for row index covering vertical coordinate y
  findIndexAtOffset(y) {
    const n = this.messages.length;
    if (n === 0) return 0;
    let lo = 0;
    let hi = n - 1;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (this.offsets[mid + 1] <= y) {
        lo = mid + 1;
      } else {
        hi = mid;
      }
    }
    return lo;
  }

  isNearBottom() {
    if (!this.scrollHost) return true;
    return this.scrollHost.scrollHeight - this.scrollHost.scrollTop - this.scrollHost.clientHeight <= 88;
  }

  setMessages(msgs, scrollToEnd = true) {
    this.clearMounted();
    this.messages = Array.isArray(msgs) ? msgs : [];
    this.newBelowCount = 0;
    this.hasMentionBelow = false;
    this.updateNewPill();
    this.rebuildOffsets();
    this.render();
    if (scrollToEnd) {
      this.scrollToBottom(false);
    }
  }

  appendMessage(msg, forceScrollBottom = false) {
    const shouldFollow = forceScrollBottom || this.stickToBottom || this.isNearBottom();
    this.rebuildOffsets();
    this.render();
    if (shouldFollow) {
      this.scrollToBottom(true);
      return true;
    }
    this.newBelowCount++;
    const myId = effectiveUserId();
    if (msg.mentionAll || (Array.isArray(msg.mentionUserIds) && msg.mentionUserIds.includes(myId))) {
      this.hasMentionBelow = true;
    }
    this.updateNewPill();
    return false;
  }

  invalidateRow(msgId) {
    this.heightMap.delete(msgId);
    const existing = this.mountedRows.get(msgId);
    if (existing) {
      if (this.rowResizeObserver) this.rowResizeObserver.unobserve(existing);
      existing.remove();
      this.mountedRows.delete(msgId);
    }
    this.rebuildOffsets();
    this.render();
  }

  clearMounted() {
    for (const el of this.mountedRows.values()) {
      if (this.rowResizeObserver) this.rowResizeObserver.unobserve(el);
      el.remove();
    }
    this.mountedRows.clear();
  }

  handleRowResizes(entries) {
    if (!this.scrollHost || this.messages.length === 0) return;
    let changed = false;
    let scrollDelta = 0;
    const currentScrollTop = this.scrollHost.scrollTop;

    for (const entry of entries) {
      const el = entry.target;
      const msgId = el.dataset.msgId;
      const rowIdx = Number(el.dataset.idx);
      if (!msgId || Number.isNaN(rowIdx)) continue;
      const measured = Math.round(el.offsetHeight);
      if (measured <= 0) continue;
      const prev = this.heightMap.get(msgId);
      const effectivePrev = prev !== undefined ? prev : (this.messages[rowIdx] ? this.estimateHeight(this.messages[rowIdx]) : measured);
      if (Math.abs(measured - effectivePrev) >= 1) {
        this.heightMap.set(msgId, measured);
        changed = true;
        // Preserve reading anchor if row above viewport changed height!
        if (!this.stickToBottom && rowIdx < this.offsets.length - 1 && this.offsets[rowIdx + 1] <= currentScrollTop + 6) {
          scrollDelta += measured - effectivePrev;
        }
      }
    }

    if (changed) {
      this.rebuildOffsets();
      if (scrollDelta !== 0 && !this.stickToBottom) {
        this.scrollHost.scrollTop += scrollDelta;
      }
      this.repositionMounted();
      if (this.stickToBottom) {
        this.scrollHost.scrollTop = this.scrollHost.scrollHeight;
      }
    }
  }

  repositionMounted() {
    for (let i = 0; i < this.messages.length; i++) {
      const m = this.messages[i];
      const el = this.mountedRows.get(m.id);
      if (el) {
        el.dataset.idx = String(i);
        el.style.transform = `translateY(${this.offsets[i]}px)`;
      }
    }
  }

  async maybeLoadOlderHistory() {
    const chId = state.activeChannelId;
    if (this.loadingOlder || state.chatChannelQuery || !state.chatHasMoreByChannel.get(chId)) return;
    if (this.messages.length === 0) return;
    const oldestSeq = this.messages[0].seqId;
    if (!oldestSeq || oldestSeq <= 1) {
      state.chatHasMoreByChannel.set(chId, false);
      return;
    }

    this.loadingOlder = true;
    const anchorIdx = this.findIndexAtOffset(this.scrollHost.scrollTop);
    const anchorMsg = this.messages[anchorIdx];
    const anchorMsgId = anchorMsg ? anchorMsg.id : "";
    const anchorOffsetDelta = anchorMsg ? this.scrollHost.scrollTop - this.offsets[anchorIdx] : 0;

    try {
      const res = await api(`/api/v1/chat/messages?channelId=${encodeURIComponent(chId)}&beforeSeq=${oldestSeq}&limit=80`);
      const older = res.messages || [];
      if (older.length < 80) {
        state.chatHasMoreByChannel.set(chId, false);
      }
      if (older.length > 0 && chId === state.activeChannelId) {
        const existingIds = new Set(this.messages.map((x) => x.id));
        const freshOlder = older.filter((x) => !existingIds.has(x.id));
        if (freshOlder.length > 0) {
          const merged = [...freshOlder, ...this.messages];
          this.messages = merged;
          state.chatMessages = merged;
          state.chatByChannelCache.set(chId, merged);
          this.rebuildOffsets();
          const newAnchorIdx = anchorMsgId ? merged.findIndex((x) => x.id === anchorMsgId) : freshOlder.length;
          if (newAnchorIdx >= 0) {
            this.scrollHost.scrollTop = this.offsets[newAnchorIdx] + anchorOffsetDelta;
          }
          this.render();
        }
      }
    } catch (_) {
    } finally {
      this.loadingOlder = false;
    }
  }

  onScroll() {
    if (!this.scrollHost) return;
    const nearBottom = this.isNearBottom();
    this.stickToBottom = nearBottom;
    if (nearBottom && this.newBelowCount > 0) {
      this.newBelowCount = 0;
      this.hasMentionBelow = false;
      this.updateNewPill();
      const last = this.messages[this.messages.length - 1];
      if (last) markChannelReadSilently(state.activeChannelId, last.seqId);
    }
    if (this.scrollHost.scrollTop < 72 && this.messages.length > 0) {
      this.maybeLoadOlderHistory();
    }
    this.render();
  }

  scrollToBottom(smooth = false) {
    if (!this.scrollHost) return;
    this.stickToBottom = true;
    this.newBelowCount = 0;
    this.hasMentionBelow = false;
    this.updateNewPill();
    this.scrollHost.scrollTo({
      top: this.scrollHost.scrollHeight + 1000,
      behavior: smooth ? "smooth" : "auto",
    });
    this.render();
    const last = this.messages[this.messages.length - 1];
    if (last && isActivelyReadingChannel(state.activeChannelId)) {
      markChannelReadSilently(state.activeChannelId, last.seqId);
    }
  }

  updateNewPill() {
    if (!this.newMsgPill) return;
    if (this.newBelowCount <= 0) {
      this.newMsgPill.classList.add("hidden");
      return;
    }
    this.newMsgPill.classList.remove("hidden");
    const prefix = this.hasMentionBelow ? "🔔 有人@你 · " : "";
    this.newMsgPill.textContent = `${prefix}↓ 有 ${this.newBelowCount} 条新消息`;
  }

  render() {
    if (!this.scrollHost || !this.phantom) return;
    const total = this.messages.length;
    if (total === 0) {
      this.clearMounted();
      this.phantom.style.height = "120px";
      if (this.onStatsChange) this.onStatsChange(0, 0);
      return;
    }

    const scrollTop = this.scrollHost.scrollTop;
    const viewH = this.scrollHost.clientHeight || 480;
    const startIdx = Math.max(0, this.findIndexAtOffset(scrollTop) - this.overscan);
    const endIdx = Math.min(total, this.findIndexAtOffset(scrollTop + viewH) + this.overscan + 1);

    const visibleIds = new Set();
    for (let i = startIdx; i < endIdx; i++) {
      visibleIds.add(this.messages[i].id);
    }

    // Unmount rows outside visible window
    for (const [msgId, el] of this.mountedRows.entries()) {
      if (!visibleIds.has(msgId)) {
        if (this.rowResizeObserver) this.rowResizeObserver.unobserve(el);
        el.remove();
        this.mountedRows.delete(msgId);
      }
    }

    // Mount or reposition rows inside visible window
    for (let i = startIdx; i < endIdx; i++) {
      const m = this.messages[i];
      let row = this.mountedRows.get(m.id);
      if (!row) {
        row = buildChatMessageRowElement(m, i, this.offsets[i]);
        this.phantom.appendChild(row);
        this.mountedRows.set(m.id, row);
        if (this.rowResizeObserver) this.rowResizeObserver.observe(row);
        // Immediate synchronous measurement pass
        const measured = Math.round(row.offsetHeight);
        if (measured > 0 && this.heightMap.get(m.id) !== measured) {
          this.heightMap.set(m.id, measured);
        }
      } else {
        row.dataset.idx = String(i);
        row.style.transform = `translateY(${this.offsets[i]}px)`;
      }
    }

    if (this.onStatsChange) {
      this.onStatsChange(total, this.mountedRows.size);
    }
  }
}

function renderDiceFaceSvg(val, spinning = false) {
  const pipsByVal = {
    1: [[28, 28, 6.2, "#dc2626"]],
    2: [[17, 17, 4.4, "#1e293b"], [39, 39, 4.4, "#1e293b"]],
    3: [[16, 16, 4.2, "#1e293b"], [28, 28, 4.2, "#1e293b"], [40, 40, 4.2, "#1e293b"]],
    4: [[17, 17, 4.5, "#dc2626"], [39, 17, 4.5, "#dc2626"], [17, 39, 4.5, "#dc2626"], [39, 39, 4.5, "#dc2626"]],
    5: [[16, 16, 4.2, "#1e293b"], [40, 16, 4.2, "#1e293b"], [28, 28, 4.2, "#1e293b"], [16, 40, 4.2, "#1e293b"], [40, 40, 4.2, "#1e293b"]],
    6: [[18, 14, 4.1, "#1e293b"], [38, 14, 4.1, "#1e293b"], [18, 28, 4.1, "#1e293b"], [38, 28, 4.1, "#1e293b"], [18, 42, 4.1, "#1e293b"], [38, 42, 4.1, "#1e293b"]],
  };
  const v = Math.min(6, Math.max(1, Number(val) || 1));
  const circles = (pipsByVal[v] || pipsByVal[1])
    .map(([cx, cy, r, fill]) => `<circle cx="${cx}" cy="${cy}" r="${r}" fill="${fill}" />`)
    .join("");
  return `
    <svg class="${spinning ? "chat-dice-spin" : ""}" width="48" height="48" viewBox="0 0 56 56" aria-label="骰子 ${v} 点">
      <rect x="3" y="3" width="50" height="50" rx="12" fill="#ffffff" stroke="#d97706" stroke-width="2.5" />
      ${circles}
    </svg>
  `;
}

function formatMsgClock(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString("zh-CN", { hour12: false });
}

function buildChatMessageRowElement(m, idx, topPx) {
  const row = document.createElement("div");
  row.className = "chat-vrow";
  row.dataset.msgId = m.id;
  row.dataset.idx = String(idx);
  row.style.transform = `translateY(${topPx}px)`;

  if (m.recalled) {
    row.innerHTML = `<div class="chat-recalled-pill">${escHtml(m.displayName || "成员")} 撤回了一条消息</div>`;
    return row;
  }

  const myId = effectiveUserId();
  const mine = m.senderId === myId;
  const canRecall = mine || isCurrentUserAdmin();
  const initial = (m.displayName || m.senderId || "❀").trim().slice(0, 1);
  const avatarHtml = m.avatarUrl
    ? `<img src="${escHtml(buildAuthMediaUrl(m.avatarUrl))}" alt="" />`
    : escHtml(initial);

  const replyHtml = m.replyPreview
    ? `<div class="chat-reply-quote">↩ <strong>${escHtml(m.replyPreview.displayName)}</strong>：${escHtml(m.replyPreview.text)}</div>`
    : "";

  let bodyHtml = "";
  const mediaUrl = m.mediaUrl ? buildAuthMediaUrl(m.mediaUrl) : "";

  if (m.mediaKind === "dice") {
    bodyHtml = `
      <div class="chat-dice-card">
        ${renderDiceFaceSvg(m.diceValue || 1, false)}
        <div>
          <div style="font-size:11.5px;opacity:0.75;">服务端真随机掷骰</div>
          <div style="font-size:16px;font-weight:800;">${Number(m.diceValue || 1)} 点</div>
        </div>
      </div>
    `;
  } else if (m.mediaKind === "sticker") {
    const st = HUAHUA_STICKERS.find((s) => s.code === m.stickerCode) || { emoji: "❀", label: m.text || "贴纸" };
    bodyHtml = `
      <div class="chat-sticker-card">
        <div style="font-size:34px;line-height:1.1;">${st.emoji}</div>
        <div style="font-size:12px;font-weight:700;color:var(--accent);">${escHtml(st.label)}</div>
      </div>
    `;
  } else if (m.mediaKind === "image") {
    bodyHtml = `
      <div class="chat-bubble">
        ${replyHtml}
        ${m.text && m.text !== "[图片]" ? `<div style="margin-bottom:4px;">${escHtml(m.text)}</div>` : ""}
        <img class="chat-media-img" src="${escHtml(mediaUrl)}" alt="聊天图片" onclick="openChatMediaLightbox('image', ${jsArg(mediaUrl)}, ${jsArg(m.mediaName || "图片预览")})" />
      </div>
    `;
  } else if (m.mediaKind === "video") {
    const durTxt = m.mediaDuration > 0 ? `${Math.floor(m.mediaDuration / 60)}:${String(Math.round(m.mediaDuration % 60)).padStart(2, "0")}` : "视频";
    bodyHtml = `
      <div class="chat-bubble">
        ${replyHtml}
        ${m.text && !m.text.startsWith("[视频]") ? `<div style="margin-bottom:4px;">${escHtml(m.text)}</div>` : ""}
        <div class="chat-video-tile" onclick="openChatMediaLightbox('video', ${jsArg(mediaUrl)}, ${jsArg(m.mediaName || "视频播放")})">
          <div class="chat-video-play">▶</div>
          <div class="chat-video-meta">
            <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:185px;">🎬 ${escHtml(m.mediaName || "视频附件")}</span>
            <span>${escHtml(durTxt)}</span>
          </div>
        </div>
      </div>
    `;
  } else if (m.mediaKind === "voice") {
    const secs = m.mediaDuration > 0 ? Math.max(1, Math.ceil(m.mediaDuration)) : 3;
    const isPlaying = state.chatActiveVoiceMsgId === m.id;
    const showTrans = state.chatExpandedTranscripts.has(m.id);
    const transText = m.transcript || (m.text && !m.text.startsWith("[语音") ? m.text : "语音清晰，点击语音条可直接收听原声。");
    bodyHtml = `
      <div>
        ${replyHtml ? `<div class="chat-bubble" style="margin-bottom:4px;">${replyHtml}</div>` : ""}
        <div class="chat-voice-row" style="${mine ? "flex-direction:row-reverse;" : ""}">
          <button class="chat-voice-bubble ${isPlaying ? "playing" : ""}" style="width:${Math.min(220, 108 + secs * 5)}px;" onclick="toggleChatVoicePlay(${jsArg(m.id)}, ${jsArg(mediaUrl)})">
            <span>${isPlaying ? "🔊" : "🔈"}</span>
            <span>${secs}″ 语音气泡</span>
          </button>
          <button class="btn btn-sm" style="padding:3px 8px;font-size:11px;" onclick="toggleVoiceTranscript(${jsArg(m.id)})">
            ${showTrans ? "收起文字" : "转文字"}
          </button>
        </div>
        ${showTrans ? `<div class="chat-transcript-card">📝 ${escHtml(transText)}</div>` : ""}
      </div>
    `;
  } else {
    bodyHtml = `<div class="chat-bubble">${replyHtml}${escHtml(m.text)}</div>`;
  }

  const mentionTag = m.mentionAll
    ? `<span class="chat-mention-tag">@所有人</span>`
    : Array.isArray(m.mentionUserIds) && m.mentionUserIds.includes(myId)
    ? `<span class="chat-mention-tag">@我</span>`
    : "";

  row.innerHTML = `
    <div class="chat-msg-wrap ${mine ? "mine" : ""}">
      <div class="chat-avatar" style="cursor:pointer;" title="点击查看成员资料卡" onclick="openMemberProfileById(${jsArg(m.senderId)}, ${jsArg(m.displayName)})">
        ${avatarHtml}
      </div>
      <div class="chat-msg-col">
        <div class="chat-msg-meta">
          <strong>${escHtml(m.displayName)}</strong>
          ${m.groupName ? `<span class="nav-badge">${escHtml(m.groupName)}</span>` : ""}
          <span class="nav-badge">${escHtml(m.roleBadge || "成员")}</span>
          ${mentionTag}
          <span>${escHtml(formatMsgClock(m.createdAt))}</span>
        </div>
        ${bodyHtml}
        <div class="chat-msg-actions">
          <a onclick="setChatReplyTarget(${jsArg(m.id)})">↩ 回复</a>
          ${m.mediaKind !== "dice" && m.text ? `<a onclick="copyChatText(${jsArg(m.id)})">复制</a>` : ""}
          ${canRecall ? `<a onclick="recallChatMsg(${jsArg(m.id)})">撤回</a>` : ""}
        </div>
      </div>
    </div>
  `;

  row.oncontextmenu = (ev) => {
    ev.preventDefault();
    setChatReplyTarget(m.id);
  };
  return row;
}

window.openChatMediaLightbox = (kind, url, title) => {
  const backdrop = document.getElementById("chatMediaLightbox");
  const titleEl = document.getElementById("chatLightboxTitle");
  const bodyEl = document.getElementById("chatLightboxBody");
  if (!backdrop || !bodyEl) return;
  titleEl.textContent = title || "多媒体预览";
  if (kind === "video") {
    bodyEl.innerHTML = `<video src="${escHtml(url)}" controls autoplay style="max-width:100%;max-height:68vh;border-radius:10px;background:#000;"></video>`;
  } else {
    bodyEl.innerHTML = `<img src="${escHtml(url)}" alt="" style="max-width:100%;max-height:68vh;border-radius:10px;" />`;
  }
  backdrop.classList.remove("hidden");
};

function closeChatMediaLightbox() {
  const backdrop = document.getElementById("chatMediaLightbox");
  const bodyEl = document.getElementById("chatLightboxBody");
  if (bodyEl) bodyEl.innerHTML = "";
  if (backdrop) backdrop.classList.add("hidden");
}

window.toggleChatVoicePlay = (msgId, url) => {
  if (!url) return;
  if (state.chatActiveAudio) {
    state.chatActiveAudio.pause();
    state.chatActiveAudio = null;
    if (state.chatActiveVoiceMsgId === msgId) {
      state.chatActiveVoiceMsgId = "";
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);
      return;
    }
    const prevId = state.chatActiveVoiceMsgId;
    state.chatActiveVoiceMsgId = "";
    if (prevId) {
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(prevId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(prevId);
    }
  }

  const audio = new Audio(url);
  state.chatActiveAudio = audio;
  state.chatActiveVoiceMsgId = msgId;
  if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
  if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);

  const clearPlaying = () => {
    if (state.chatActiveVoiceMsgId === msgId) {
      state.chatActiveVoiceMsgId = "";
      state.chatActiveAudio = null;
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);
    }
  };
  audio.onended = clearPlaying;
  audio.onerror = () => {
    clearPlaying();
    toast("语音加载或播放失败");
  };
  audio.play().catch(() => clearPlaying());
};

window.toggleVoiceTranscript = (msgId) => {
  if (state.chatExpandedTranscripts.has(msgId)) {
    state.chatExpandedTranscripts.delete(msgId);
  } else {
    state.chatExpandedTranscripts.add(msgId);
  }
  if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
  if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);
};

window.setChatReplyTarget = (msgId) => {
  const m = state.chatMessages.find((x) => x.id === msgId);
  if (!m) return;
  state.chatReplyTo = {
    id: m.id,
    displayName: m.displayName,
    text: (m.text || `[${m.mediaKind || "富媒体"}]`).slice(0, 48),
  };
  renderReplyBars();
  const inp = document.getElementById("chatComposeInput") || document.getElementById("drawerComposeInput");
  if (inp) inp.focus();
};

window.clearChatReplyTarget = () => {
  state.chatReplyTo = null;
  renderReplyBars();
};

function renderReplyBars() {
  for (const id of ["chatReplyBar", "drawerReplyBar"]) {
    const el = document.getElementById(id);
    if (!el) continue;
    if (!state.chatReplyTo) {
      el.classList.add("hidden");
      el.innerHTML = "";
    } else {
      el.classList.remove("hidden");
      el.innerHTML = `
        <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
          ↩ 引用回复 <strong>${escHtml(state.chatReplyTo.displayName)}</strong>：${escHtml(state.chatReplyTo.text)}
        </span>
        <button class="btn btn-sm" style="padding:2px 7px;" onclick="clearChatReplyTarget()">✕</button>
      `;
    }
  }
}

window.copyChatText = async (msgId) => {
  const m = state.chatMessages.find((x) => x.id === msgId);
  if (!m || !m.text) return;
  try {
    await navigator.clipboard.writeText(m.text);
    toast("已复制消息文本");
  } catch (_) {
    toast("复制完成");
  }
};

window.recallChatMsg = async (messageId) => {
  try {
    await api("/api/v1/chat/recall", { method: "POST", body: JSON.stringify({ messageId }) });
    toast("消息已撤回");
  } catch (e) {
    toast(e.message);
  }
};

async function sendChatRichMessage(payload) {
  const clientMsgId = payload.clientMsgId || makeClientMsgId();
  const body = {
    channelId: payload.channelId || state.activeChannelId,
    clientMsgId,
    displayName: (state.chatSelfProfile && state.chatSelfProfile.displayName) || (state.conn.user && state.conn.user.displayName) || "本机创作者",
    roleBadge: state.membership ? state.membership.plan.name : "创作者",
    text: payload.text || "",
    replyToId: state.chatReplyTo ? state.chatReplyTo.id : "",
    mentionUserIds: payload.mentionUserIds || [],
    mentionAll: Boolean(payload.mentionAll),
    mediaKind: payload.mediaKind || "",
    mediaFileId: payload.mediaFileId || "",
    mediaUrl: payload.mediaUrl || "",
    mediaName: payload.mediaName || "",
    mediaDuration: payload.mediaDuration || 0,
    transcript: payload.transcript || "",
    stickerCode: payload.stickerCode || "",
  };

  let res;
  try {
    res = await api("/api/v1/chat/messages", {
      method: "POST",
      body: JSON.stringify(body),
    });
  } catch (firstErr) {
    // Idempotent retry on transient network glitch (clientMsgId guarantees zero duplicates!)
    if (/Failed to fetch|NetworkError/i.test(String(firstErr.message))) {
      res = await api("/api/v1/chat/messages", {
        method: "POST",
        body: JSON.stringify(body),
      });
    } else {
      throw firstErr;
    }
  }

  state.chatReplyTo = null;
  renderReplyBars();

  if (res && res.message && res.message.channelId === state.activeChannelId) {
    if (!state.chatMessages.some((x) => x.id === res.message.id)) {
      state.chatMessages.push(res.message);
      if (state.chatMainViewport) state.chatMainViewport.appendMessage(res.message, true);
      if (state.chatDrawerViewport) state.chatDrawerViewport.appendMessage(res.message, true);
      updateActiveChatHeader();
    }
  }
  return res;
}

function probeMediaDurationSeconds(file) {
  return new Promise((resolve) => {
    const isMedia = /\.(mp4|m4v|mov|webm|wav|mp3|m4a|aac|ogg)$/i.test(file.name || "") || /^(video|audio)\//i.test(file.type || "");
    if (!isMedia) return resolve(0);
    const el = document.createElement((file.type || "").startsWith("video/") || /\.(mp4|m4v|mov)$/i.test(file.name || "") ? "video" : "audio");
    const objUrl = URL.createObjectURL(file);
    let settled = false;
    const finish = (sec) => {
      if (settled) return;
      settled = true;
      URL.revokeObjectURL(objUrl);
      resolve(Number.isFinite(sec) && sec > 0 ? Number(sec.toFixed(1)) : 0);
    };
    const timer = setTimeout(() => finish(0), 1500);
    el.preload = "metadata";
    el.onloadedmetadata = () => {
      clearTimeout(timer);
      finish(el.duration);
    };
    el.onerror = () => {
      clearTimeout(timer);
      finish(0);
    };
    el.src = objUrl;
  });
}

async function uploadAndSendChatFile(file, requestedKind = "", durationOverride = 0, transcript = "") {
  if (!file) return;
  if (file.size > 32 * 1024 * 1024) {
    toast("单文件大小不能超过 32MB");
    return;
  }
  const dur = durationOverride > 0 ? durationOverride : await probeMediaDurationSeconds(file);
  const fd = new FormData();
  fd.append("file", file, file.name || "paste.png");
  fd.append("channelId", state.activeChannelId);
  if (requestedKind) fd.append("mediaKind", requestedKind);
  if (dur > 0) fd.append("duration", String(dur));
  if (transcript) fd.append("transcript", transcript);

  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;

  toast("正在安全上传多媒体附件…");
  const resp = await fetch(apiBase() + "/api/v1/chat/media/upload", {
    method: "POST",
    headers,
    body: fd,
  });
  let data = {};
  try {
    data = await resp.json();
  } catch (_) {}
  if (!resp.ok) {
    throw new Error(data.error || `上传失败 (${resp.status})`);
  }
  const meta = data.media;
  await sendChatRichMessage({
    channelId: state.activeChannelId,
    mediaKind: meta.mediaKind,
    mediaFileId: meta.fileId,
    mediaUrl: meta.url,
    mediaName: meta.originalName,
    mediaDuration: meta.durationSec || dur,
    transcript: meta.transcript || transcript,
    text: meta.mediaKind === "video" ? `[视频] ${meta.originalName}` : meta.mediaKind === "voice" ? "[语音]" : "[图片]",
  });
}

function bindPasteAndDropMedia(el) {
  if (!el) return;
  el.addEventListener("paste", async (ev) => {
    const items = ev.clipboardData && ev.clipboardData.items;
    if (!items) return;
    for (const item of items) {
      if (item.kind === "file") {
        const file = item.getAsFile();
        if (file) {
          ev.preventDefault();
          try {
            await uploadAndSendChatFile(file);
          } catch (err) {
            toast(err.message);
          }
          return;
        }
      }
    }
  });
  el.addEventListener("dragover", (ev) => {
    ev.preventDefault();
  });
  el.addEventListener("drop", async (ev) => {
    ev.preventDefault();
    const files = ev.dataTransfer && ev.dataTransfer.files;
    if (!files || files.length === 0) return;
    for (const f of files) {
      try {
        await uploadAndSendChatFile(f);
      } catch (err) {
        toast(err.message);
      }
    }
  });
}

async function rollServerDiceAnimated(diceBtn) {
  if (diceBtn) diceBtn.disabled = true;
  const spinToast = document.createElement("div");
  spinToast.className = "toast";
  spinToast.style.display = "flex";
  spinToast.style.alignItems = "center";
  spinToast.style.gap = "10px";
  spinToast.innerHTML = `${renderDiceFaceSvg(6, true)} <span>正在向服务端请求防作弊掷骰…</span>`;
  document.getElementById("toastHost").appendChild(spinToast);

  try {
    const [res] = await Promise.all([
      api("/api/v1/chat/dice", {
        method: "POST",
        body: JSON.stringify({
          channelId: state.activeChannelId,
          clientMsgId: makeClientMsgId(),
          roleBadge: state.membership ? state.membership.plan.name : "创作者",
        }),
      }),
      new Promise((r) => setTimeout(r, 420)),
    ]);
    spinToast.remove();
    if (res && res.message && res.message.channelId === state.activeChannelId) {
      if (!state.chatMessages.some((x) => x.id === res.message.id)) {
        state.chatMessages.push(res.message);
        if (state.chatMainViewport) state.chatMainViewport.appendMessage(res.message, true);
        if (state.chatDrawerViewport) state.chatDrawerViewport.appendMessage(res.message, true);
        updateActiveChatHeader();
      }
    }
  } catch (e) {
    spinToast.remove();
    toast(e.message);
  } finally {
    if (diceBtn) diceBtn.disabled = false;
  }
}

async function toggleChatVoiceRecording() {
  const recState = state.chatRecording;
  const recBtn = document.getElementById("chatVoiceRecordBtn");
  const cancelBtn = document.getElementById("chatVoiceCancelBtn");

  if (!recState.active) {
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || typeof MediaRecorder === "undefined") {
      toast("当前环境未连接麦克风，已为您打开本地语音文件选择");
      const audioInp = document.getElementById("chatVoiceFileInput");
      if (audioInp) audioInp.click();
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const mime = MediaRecorder.isTypeSupported("audio/webm;codecs=opus")
        ? "audio/webm;codecs=opus"
        : MediaRecorder.isTypeSupported("audio/webm")
        ? "audio/webm"
        : "";
      const recorder = mime ? new MediaRecorder(stream, { mimeType: mime }) : new MediaRecorder(stream);
      recState.active = true;
      recState.recorder = recorder;
      recState.stream = stream;
      recState.chunks = [];
      recState.transcript = "";
      recState.startedAt = Date.now();

      recorder.ondataavailable = (ev) => {
        if (ev.data && ev.data.size > 0) recState.chunks.push(ev.data);
      };

      // Optional browser speech recognition for live voice-to-text transcript
      const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
      if (SR) {
        try {
          const sr = new SR();
          sr.lang = "zh-CN";
          sr.continuous = true;
          sr.onresult = (ev) => {
            let txt = "";
            for (let i = 0; i < ev.results.length; i++) {
              txt += ev.results[i][0].transcript;
            }
            recState.transcript = txt.trim();
          };
          sr.start();
          recState.speechRec = sr;
        } catch (_) {}
      }

      recorder.start(200);
      if (cancelBtn) cancelBtn.classList.remove("hidden");
      if (recBtn) recBtn.textContent = "■ 发送语音 00:00";
      recState.timer = setInterval(() => {
        const sec = Math.floor((Date.now() - recState.startedAt) / 1000);
        const mm = String(Math.floor(sec / 60)).padStart(2, "0");
        const ss = String(sec % 60).padStart(2, "0");
        if (recBtn) recBtn.textContent = `■ 发送语音 ${mm}:${ss}`;
        if (sec >= 180) toggleChatVoiceRecording();
      }, 250);
    } catch (e) {
      toast("无法访问麦克风，可选择上传本地音频文件：" + e.message);
      const audioInp = document.getElementById("chatVoiceFileInput");
      if (audioInp) audioInp.click();
    }
  } else {
    const elapsedSec = Math.max(1, Number(((Date.now() - recState.startedAt) / 1000).toFixed(1)));
    const capturedTranscript = recState.transcript || "";
    const recorder = recState.recorder;
    const chunks = recState.chunks;
    stopVoiceRecordingCleanup();
    if (!recorder) return;
    await new Promise((resolve) => {
      recorder.onstop = resolve;
      try {
        recorder.stop();
      } catch (_) {
        resolve();
      }
    });
    if (chunks.length === 0) return;
    const blob = new Blob(chunks, { type: "audio/webm" });
    const file = new File([blob], `语音消息_${Date.now()}.webm`, { type: "audio/webm" });
    try {
      await uploadAndSendChatFile(file, "voice", elapsedSec, capturedTranscript);
    } catch (e) {
      toast(e.message);
    }
  }
}

function stopVoiceRecordingCleanup() {
  const recState = state.chatRecording;
  if (recState.timer) clearInterval(recState.timer);
  recState.timer = null;
  if (recState.speechRec) {
    try { recState.speechRec.stop(); } catch (_) {}
    recState.speechRec = null;
  }
  if (recState.stream) {
    recState.stream.getTracks().forEach((t) => t.stop());
    recState.stream = null;
  }
  recState.active = false;
  recState.recorder = null;
  const recBtn = document.getElementById("chatVoiceRecordBtn");
  const cancelBtn = document.getElementById("chatVoiceCancelBtn");
  if (recBtn) recBtn.textContent = "🎙 录音";
  if (cancelBtn) cancelBtn.classList.add("hidden");
}

function toggleStickerPopover(hostId) {
  const host = document.getElementById(hostId);
  if (!host) return;
  if (!host.classList.contains("hidden") && host.dataset.mode === "sticker") {
    host.classList.add("hidden");
    return;
  }
  host.dataset.mode = "sticker";
  host.classList.remove("hidden");
  host.innerHTML = `
    <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px;">
      ${QUICK_EMOJIS.map((em) => `<button class="btn btn-sm" style="padding:4px 8px;font-size:15px;" onclick="insertChatEmoji(${jsArg(em)})">${escHtml(em)}</button>`).join("")}
    </div>
    <div class="sticker-grid">
      ${HUAHUA_STICKERS.map(
        (s) => `
        <button class="sticker-btn" onclick="sendChatSticker(${jsArg(s.code)}, ${jsArg(s.label)}, ${jsArg(hostId)})">
          <span style="font-size:18px;">${escHtml(s.emoji)}</span>
          <span>${escHtml(s.label)}</span>
        </button>`
      ).join("")}
    </div>
  `;
}

window.insertChatEmoji = (em) => {
  const inp = document.getElementById("chatComposeInput") || document.getElementById("drawerComposeInput");
  if (!inp) return;
  inp.value += em;
  inp.focus();
};

window.sendChatSticker = async (code, label, hostId) => {
  const host = document.getElementById(hostId);
  if (host) host.classList.add("hidden");
  try {
    await sendChatRichMessage({
      channelId: state.activeChannelId,
      mediaKind: "sticker",
      stickerCode: code,
      text: `[表情] ${label}`,
    });
  } catch (e) {
    toast(e.message);
  }
};

function toggleMentionPopover(hostId) {
  const host = document.getElementById(hostId);
  if (!host) return;
  if (!host.classList.contains("hidden") && host.dataset.mode === "mention") {
    host.classList.add("hidden");
    return;
  }
  host.dataset.mode = "mention";
  host.classList.remove("hidden");

  const activeCh = state.chatChannels.find((c) => c.id === state.activeChannelId);
  const myId = effectiveUserId();
  let candidates = state.chatContacts.filter((c) => c.userId !== myId);
  if (activeCh && activeCh.kind === "custom" && Array.isArray(activeCh.memberIds)) {
    candidates = candidates.filter((c) => activeCh.memberIds.includes(c.userId));
  }
  const canAll = isCurrentUserAdmin() || (activeCh && activeCh.ownerId === myId);

  host.innerHTML = `
    <div style="display:flex;gap:6px;flex-wrap:wrap;">
      ${canAll ? `<button class="btn btn-primary btn-sm" onclick="insertMentionToken('@所有人 ', ${jsArg(hostId)})">📢 @所有人</button>` : ""}
      ${candidates
        .map(
          (c) =>
            `<button class="btn btn-sm" onclick="insertMentionToken(${jsArg(`@${c.displayName || c.username}(${c.userId}) `)}, ${jsArg(hostId)})">@${escHtml(c.displayName || c.username)} (${escHtml(c.groupName || "1组")})</button>`
        )
        .join("") || `<span class="muted">当前频道暂无其他可 @ 成员</span>`}
    </div>
  `;
}

window.insertMentionToken = (token, hostId) => {
  const host = document.getElementById(hostId);
  if (host) host.classList.add("hidden");
  const inp = document.getElementById("chatComposeInput") || document.getElementById("drawerComposeInput");
  if (!inp) return;
  inp.value += token;
  inp.focus();
};

async function switchActiveChatChannel(channelId) {
  if (!channelId) return;
  state.activeChannelId = channelId;
  state.chatChannelQuery = "";
  state.chatReplyTo = null;
  renderReplyBars();
  await loadChannelMessagesInitial(channelId);
  const last = state.chatMessages[state.chatMessages.length - 1];
  await markChannelReadSilently(channelId, last ? last.seqId : 0);

  if (state.chatMainViewport) {
    state.chatMainViewport.setMessages(state.chatMessages, true);
    renderChatSidebarTargets();
    updateActiveChatHeader();
  }
  if (state.chatDrawerViewport) {
    state.chatDrawerViewport.setMessages(state.chatMessages, true);
    syncDrawerChannelSelector();
  }
}

window.openDirectChatWith = async (targetUserId) => {
  if (!targetUserId || targetUserId === effectiveUserId()) return;
  try {
    const res = await api("/api/v1/chat/dm/open", {
      method: "POST",
      body: JSON.stringify({ targetUserId }),
    });
    await bootstrapChatState();
    await switchActiveChatChannel(res.channelId);
  } catch (e) {
    toast(e.message);
  }
};

function renderChatSidebarTargets() {
  const box = document.getElementById("chatSidebarScroll");
  if (!box) return;
  const q = (state.chatFilterQuery || "").trim().toLowerCase();
  const myId = effectiveUserId();

  const matchChannel = (ch) => !q || (ch.name || "").toLowerCase().includes(q) || (ch.id || "").toLowerCase().includes(q);
  const matchContact = (c) =>
    !q ||
    (c.displayName || "").toLowerCase().includes(q) ||
    (c.username || "").toLowerCase().includes(q) ||
    (c.groupName || "").toLowerCase().includes(q);

  const channels = (state.chatChannels || []).filter(matchChannel);
  const contacts = (state.chatContacts || []).filter((c) => c.userId !== myId && matchContact(c));

  const channelHtml = channels
    .map((ch) => {
      const active = ch.id === state.activeChannelId;
      const icon = ch.kind === "direct" ? (ch.peerOnline ? "🟢" : "⚪") : ch.kind === "custom" ? "👥" : "❀";
      const sub = ch.lastPreview || (ch.kind === "direct" ? (ch.peerOnline ? "当前在线 · 1v1私聊" : "离线 · 1v1私聊") : ch.kind === "custom" ? `${(ch.memberIds || []).length} 人私有群` : "全员实时同步");
      return `
        <button class="chat-target-item ${active ? "active" : ""}" onclick="onSelectChatChannel(${jsArg(ch.id)})">
          <div class="chat-avatar">${icon}</div>
          <div style="flex:1;min-width:0;">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:4px;">
              <strong style="font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escHtml(ch.name)}</strong>
              <div>
                ${ch.hasMentionUnread ? `<span class="chat-mention-tag">@我</span>` : ""}
                ${ch.unreadCount > 0 ? `<span class="chat-unread-pill">${ch.unreadCount > 99 ? "99+" : ch.unreadCount}</span>` : ""}
              </div>
            </div>
            <div class="muted" style="font-size:11.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:2px;">
              ${escHtml(sub)}
            </div>
          </div>
        </button>
      `;
    })
    .join("");

  const contactsHtml = contacts
    .map((c) => {
      const roleLabel = c.teamRole === "Leader" ? "组长" : c.teamRole === "DeputyLeader" ? "副组长" : c.teamRole === "Asset" ? "资产" : "组员";
      return `
        <div class="chat-target-item" onclick="openDirectChatWith(${jsArg(c.userId)})">
          <div class="chat-avatar" onclick="event.stopPropagation();openMemberProfileById(${jsArg(c.userId)}, ${jsArg(c.displayName)})" title="点击查看资料卡">
            ${c.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(c.avatarUrl))}" alt="" />` : escHtml((c.displayName || c.username || "成").slice(0, 1))}
          </div>
          <div style="flex:1;min-width:0;">
            <div style="display:flex;align-items:center;gap:6px;">
              <span class="chat-presence-dot ${c.online ? "online" : "offline"}"></span>
              <strong style="font-size:12.8px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escHtml(c.displayName || c.username)}</strong>
              <span class="nav-badge">${escHtml(c.groupName || "1组")}</span>
            </div>
            <div class="muted" style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:2px;">
              ${escHtml(roleLabel)} · ${escHtml(c.statusText || (c.online ? "在线" : "离线"))}${c.signature ? " · " + escHtml(c.signature) : ""}
            </div>
          </div>
        </div>
      `;
    })
    .join("");

  box.innerHTML = `
    <div class="chat-sec-title">
      <span>会话列表 (${channels.length})</span>
      <a href="javascript:void(0)" style="color:var(--accent);text-decoration:none;" onclick="openCreateGroupModal()">＋新建群</a>
    </div>
    ${channelHtml || `<div class="muted" style="padding:8px;">暂无匹配会话</div>`}

    <div class="chat-sec-title" style="margin-top:6px;">
      <span>团队成员 · 点击一键私聊 (${contacts.length})</span>
    </div>
    ${contactsHtml || `<div class="muted" style="padding:8px;">暂无其他成员（云端注册多账号后实时显示在线列表）</div>`}
  `;
}

window.onSelectChatChannel = (chId) => switchActiveChatChannel(chId);

function updateActiveChatHeader(totalMsgs = null, mountedCount = null) {
  const titleEl = document.getElementById("chatHeaderTitle");
  const subEl = document.getElementById("chatHeaderSub");
  const groupManageBtn = document.getElementById("chatManageGroupBtn");
  const mentionBtn = document.getElementById("chatMentionToolBtn");
  if (!titleEl) return;

  const ch = state.chatChannels.find((c) => c.id === state.activeChannelId) || {
    id: state.activeChannelId,
    name: state.activeChannelId,
    kind: state.activeChannelId.startsWith("dm:") ? "direct" : "group",
  };
  titleEl.textContent = ch.name || ch.id;

  const total = totalMsgs !== null ? totalMsgs : state.chatMessages.length;
  const mounted = mountedCount !== null ? mountedCount : state.chatMainViewport ? state.chatMainViewport.mountedRows.size : 0;
  let kindDesc = "全员群 · WebSocket 实时同步";
  if (ch.kind === "custom") {
    kindDesc = `私有自定义群 (${(ch.memberIds || []).length} 人)`;
  } else if (ch.kind === "direct") {
    kindDesc = ch.peerOnline ? "● 对方在线 · 1v1 端到端隔离私聊" : "○ 对方离线 · 1v1 端到端隔离私聊";
  }
  if (subEl) {
    subEl.textContent = `${kindDesc} · 缓存 ${total} 条 / 视口仅挂载 ${mounted} 个动态高度气泡`;
  }
  if (groupManageBtn) {
    groupManageBtn.classList.toggle("hidden", ch.kind !== "custom");
  }
  if (mentionBtn) {
    mentionBtn.classList.toggle("hidden", ch.kind === "direct");
  }
}

async function renderZeroLagChat(vp) {
  ensureChatRealtimeConnected();
  await bootstrapChatState();
  await loadChannelMessagesInitial(state.activeChannelId);

  const self = state.chatSelfProfile || {
    displayName: (state.conn.user && state.conn.user.displayName) || "本机创作者",
    groupName: "1组",
    statusText: "在线",
  };
  const isAdmin = isCurrentUserAdmin();

  vp.innerHTML = `
    <div class="chat-layout">
      <!-- 左侧：个人状态 + 搜索 + 全员群/自定义群 + 在线成员一键私聊 -->
      <div class="chat-sidebar">
        <div class="chat-self-card">
          <div style="display:flex;align-items:center;gap:9px;min-width:0;">
            <div class="chat-avatar" style="cursor:pointer;" onclick="openEditMyProfileModal()">
              ${self.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(self.avatarUrl))}" alt="" />` : escHtml((self.displayName || "我").slice(0, 1))}
            </div>
            <div style="min-width:0;">
              <div style="font-size:13px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
                ${escHtml(self.displayName)} <span class="nav-badge">${escHtml(self.groupName || "1组")}</span>
              </div>
              <div class="muted" style="font-size:11px;">● ${escHtml(self.statusText || "在线")}</div>
            </div>
          </div>
          <button class="btn btn-sm" style="padding:4px 8px;" onclick="openEditMyProfileModal()" title="设置头像、小组、在线状态与签名">资料</button>
        </div>

        <div class="chat-sidebar-search">
          <input id="chatContactSearchInput" class="input-field" style="padding:6px 9px;font-size:12px;" placeholder="筛选群聊或成员…" value="${escHtml(state.chatFilterQuery)}" />
          <button class="btn btn-sm" id="chatGlobalSearchBtn" title="跨已授权会话全文搜索">🔍 搜记录</button>
        </div>

        <div id="chatSidebarScroll" class="chat-sidebar-scroll"></div>
      </div>

      <!-- 右侧：动态行高虚拟视口 + 富媒体消息流 + 语音/截图/贴纸/防作弊骰子 -->
      <div class="chat-panel" id="chatMainDropZone">
        <div class="chat-panel-header">
          <div style="min-width:0;">
            <div style="display:flex;align-items:center;gap:8px;">
              <strong id="chatHeaderTitle" style="font-size:15px;">加载中…</strong>
            </div>
            <div id="chatHeaderSub" class="muted" style="font-size:11.5px;margin-top:2px;"></div>
          </div>
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
            <input id="chatInChannelSearch" class="input-field" style="width:138px;padding:4px 8px;font-size:12px;" placeholder="频道内筛选词…" value="${escHtml(state.chatChannelQuery)}" />
            <button class="btn btn-sm hidden" id="chatManageGroupBtn">👥 群成员管理</button>
            ${isAdmin ? `<button class="btn btn-sm" id="chatAdminDiceBtn" title="管理员彩蛋：预设指定成员下一次骰子点数 (命中一次后自动清除)">🎯 控骰</button>` : ""}
            ${isAdmin ? `<button class="btn btn-sm" id="stressBurstBtn" title="向当前频道瞬时注入 2,000 条混合高度消息验证 60/120FPS 虚拟滚动">🚀 +2,000条压测</button>` : ""}
          </div>
        </div>

        <div class="chat-vscroll-wrap">
          <div class="virtual-scroll-host" id="chatVirtualViewport">
            <div id="chatVirtualPhantom" class="virtual-phantom"></div>
          </div>
          <button id="chatNewMsgPill" class="chat-new-pill hidden">↓ 有新消息</button>
        </div>

        <div id="chatReplyBar" class="chat-reply-bar hidden"></div>
        <div id="chatPopoverHost" class="chat-popover hidden"></div>

        <div class="chat-toolbar">
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
            <button class="btn btn-sm" id="chatStickerToolBtn">☺ 表情贴纸</button>
            <button class="btn btn-sm" id="chatMentionToolBtn">@ 提醒</button>
            <button class="btn btn-sm" id="chatUploadToolBtn">🖼 图片/视频</button>
            <button class="btn btn-sm" id="chatVoiceRecordBtn">🎙 录音</button>
            <button class="btn btn-danger btn-sm hidden" id="chatVoiceCancelBtn">✕ 取消</button>
            <button class="btn btn-sm" id="chatVoiceUploadBtn" title="上传语音音频文件">📎 语音文件</button>
            <button class="btn btn-sm" id="chatDiceToolBtn" title="服务端 crypto/rand 真随机投掷 (1~6 点)">🎲 掷骰子</button>
            <input type="file" id="chatMediaFileInput" class="hidden" accept=".png,.jpg,.jpeg,.gif,.webp,.bmp,.mp4,.m4v,.mov,.webm,.wav,.mp3,.m4a,.aac,.ogg" />
            <input type="file" id="chatVoiceFileInput" class="hidden" accept=".wav,.mp3,.m4a,.aac,.ogg,.webm" />
          </div>
          <span class="muted" style="font-size:11px;">支持 Ctrl+V 粘贴截图 · 拖拽文件发送 · Shift+Enter 换行</span>
        </div>

        <div class="chat-compose">
          <textarea id="chatComposeInput" rows="2" placeholder="输入消息按 Enter 发送（支持引用回复、@成员、粘贴截图、语音气泡与趣味骰子）…"></textarea>
          <button class="btn btn-primary" id="chatSendBtn" style="height:46px;padding:0 20px;">发送</button>
        </div>
      </div>
    </div>
  `;

  renderChatSidebarTargets();
  renderReplyBars();

  if (state.chatMainViewport) {
    state.chatMainViewport.destroy();
  }
  const scrollHost = document.getElementById("chatVirtualViewport");
  const phantom = document.getElementById("chatVirtualPhantom");
  const newPill = document.getElementById("chatNewMsgPill");
  state.chatMainViewport = new ChatVirtualViewport(scrollHost, phantom, newPill, (total, mounted) => {
    updateActiveChatHeader(total, mounted);
  });
  state.chatMainViewport.setMessages(state.chatMessages, true);

  const last = state.chatMessages[state.chatMessages.length - 1];
  markChannelReadSilently(state.activeChannelId, last ? last.seqId : 0);

  const chatSearchInput = document.getElementById("chatContactSearchInput");
  bindDebouncedImeSearch(
    chatSearchInput,
    (val) => {
      state.chatFilterQuery = val;
      renderChatSidebarTargets();
    },
    150
  );
  document.getElementById("chatGlobalSearchBtn").onclick = () => openGlobalChatSearchModal(state.chatFilterQuery);

  const inChInput = document.getElementById("chatInChannelSearch");
  inChInput.onkeydown = async (e) => {
    if (e.key === "Enter") {
      state.chatChannelQuery = inChInput.value.trim();
      await loadChannelMessagesInitial(state.activeChannelId);
      if (state.chatMainViewport) state.chatMainViewport.setMessages(state.chatMessages, true);
    }
  };

  document.getElementById("chatManageGroupBtn").onclick = () => openManageGroupModal();
  const adminDiceBtn = document.getElementById("chatAdminDiceBtn");
  if (adminDiceBtn) adminDiceBtn.onclick = () => openAdminDiceOverrideModal();

  const burstBtn = document.getElementById("stressBurstBtn");
  if (burstBtn) {
    burstBtn.onclick = async () => {
      try {
        const t0 = performance.now();
        await api("/api/v1/chat/burst", {
          method: "POST",
          body: JSON.stringify({ channelId: state.activeChannelId, count: 2000 }),
        });
        await loadChannelMessagesInitial(state.activeChannelId);
        if (state.chatMainViewport) state.chatMainViewport.setMessages(state.chatMessages, true);
        toast(`🚀 2,000 条混合行高消息瞬时写入完成 (${(performance.now() - t0).toFixed(1)} ms)，向上滚动可无感加载全部历史！`);
      } catch (e) {
        toast(e.message);
      }
    };
  }

  document.getElementById("chatStickerToolBtn").onclick = () => toggleStickerPopover("chatPopoverHost");
  document.getElementById("chatMentionToolBtn").onclick = () => toggleMentionPopover("chatPopoverHost");
  document.getElementById("chatUploadToolBtn").onclick = () => document.getElementById("chatMediaFileInput").click();
  document.getElementById("chatVoiceUploadBtn").onclick = () => document.getElementById("chatVoiceFileInput").click();
  document.getElementById("chatVoiceRecordBtn").onclick = () => toggleChatVoiceRecording();
  document.getElementById("chatVoiceCancelBtn").onclick = () => {
    stopVoiceRecordingCleanup();
    toast("已取消录音");
  };
  document.getElementById("chatDiceToolBtn").onclick = (ev) => rollServerDiceAnimated(ev.currentTarget);

  document.getElementById("chatMediaFileInput").onchange = async (ev) => {
    const f = ev.target.files && ev.target.files[0];
    ev.target.value = "";
    if (!f) return;
    try {
      await uploadAndSendChatFile(f);
    } catch (e) {
      toast(e.message);
    }
  };
  document.getElementById("chatVoiceFileInput").onchange = async (ev) => {
    const f = ev.target.files && ev.target.files[0];
    ev.target.value = "";
    if (!f) return;
    try {
      await uploadAndSendChatFile(f, "voice");
    } catch (e) {
      toast(e.message);
    }
  };

  const composeEl = document.getElementById("chatComposeInput");
  bindPasteAndDropMedia(document.getElementById("chatMainDropZone"));

  const triggerSendText = async () => {
    const txt = composeEl.value.trim();
    if (!txt) return;
    composeEl.value = "";
    try {
      await sendChatRichMessage({
        channelId: state.activeChannelId,
        text: txt,
        mentionAll: txt.includes("@所有人") || txt.includes("@全员"),
      });
    } catch (e) {
      composeEl.value = txt;
      toast(e.message);
    }
  };

  document.getElementById("chatSendBtn").onclick = triggerSendText;
  composeEl.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      triggerSendText();
    }
  };
}

// ============================================================================
// Global Bottom-Right Quick Chat Drawer (Zero Page-Switch Reply!)
// ============================================================================
function syncDrawerChannelSelector() {
  const sel = document.getElementById("drawerChannelSelect");
  if (!sel) return;
  sel.innerHTML = (state.chatChannels || [])
    .map((ch) => {
      const badge = ch.unreadCount > 0 ? ` (${ch.hasMentionUnread ? "@" : ""}${ch.unreadCount}未读)` : "";
      return `<option value="${escHtml(ch.id)}" ${ch.id === state.activeChannelId ? "selected" : ""}>${escHtml(ch.name)}${escHtml(badge)}</option>`;
    })
    .join("");
}

async function toggleGlobalChatDrawer(open) {
  const drawer = document.getElementById("globalChatDrawer");
  if (!drawer) return;
  const next = typeof open === "boolean" ? open : !state.chatDrawerOpen;
  state.chatDrawerOpen = next;
  drawer.classList.toggle("hidden", !next);
  updateGlobalChatIndicators();

  if (!next) {
    if (state.chatDrawerViewport) {
      state.chatDrawerViewport.destroy();
      state.chatDrawerViewport = null;
    }
    return;
  }

  ensureChatRealtimeConnected();
  await bootstrapChatState();
  // Jump automatically to channel with unread @mention or unread messages if any
  const urgentCh =
    state.chatChannels.find((c) => c.hasMentionUnread) ||
    state.chatChannels.find((c) => c.unreadCount > 0);
  if (urgentCh) {
    state.activeChannelId = urgentCh.id;
  }
  syncDrawerChannelSelector();
  await loadChannelMessagesInitial(state.activeChannelId);

  if (state.chatDrawerViewport) state.chatDrawerViewport.destroy();
  state.chatDrawerViewport = new ChatVirtualViewport(
    document.getElementById("drawerVirtualViewport"),
    document.getElementById("drawerVirtualPhantom"),
    document.getElementById("drawerNewMsgPill"),
    null
  );
  state.chatDrawerViewport.setMessages(state.chatMessages, true);
  renderReplyBars();

  const last = state.chatMessages[state.chatMessages.length - 1];
  markChannelReadSilently(state.activeChannelId, last ? last.seqId : 0);
  const inp = document.getElementById("drawerComposeInput");
  if (inp) inp.focus();
}

function initGlobalChatDrawerBindings() {
  const fab = document.getElementById("globalChatFab");
  if (fab) fab.onclick = () => toggleGlobalChatDrawer(true);
  const closeBtn = document.getElementById("drawerCloseBtn");
  if (closeBtn) closeBtn.onclick = () => toggleGlobalChatDrawer(false);
  const expandBtn = document.getElementById("drawerExpandFullBtn");
  if (expandBtn) {
    expandBtn.onclick = () => {
      toggleGlobalChatDrawer(false);
      navigateTo("team-chat");
    };
  }
  const sel = document.getElementById("drawerChannelSelect");
  if (sel) {
    sel.onchange = () => switchActiveChatChannel(sel.value);
  }
  const stickerBtn = document.getElementById("drawerStickerBtn");
  if (stickerBtn) stickerBtn.onclick = () => toggleStickerPopover("drawerPopoverHost");
  const imgBtn = document.getElementById("drawerImageBtn");
  const fileInp = document.getElementById("drawerFileInput");
  if (imgBtn && fileInp) {
    imgBtn.onclick = () => fileInp.click();
    fileInp.onchange = async (ev) => {
      const f = ev.target.files && ev.target.files[0];
      ev.target.value = "";
      if (!f) return;
      try {
        await uploadAndSendChatFile(f);
      } catch (e) {
        toast(e.message);
      }
    };
  }
  const diceBtn = document.getElementById("drawerDiceBtn");
  if (diceBtn) diceBtn.onclick = (ev) => rollServerDiceAnimated(ev.currentTarget);

  const drawerEl = document.getElementById("globalChatDrawer");
  bindPasteAndDropMedia(drawerEl);

  const inp = document.getElementById("drawerComposeInput");
  const sendBtn = document.getElementById("drawerSendBtn");
  const sendDrawerNow = async () => {
    if (!inp) return;
    const txt = inp.value.trim();
    if (!txt) return;
    inp.value = "";
    try {
      await sendChatRichMessage({
        channelId: state.activeChannelId,
        text: txt,
        mentionAll: txt.includes("@所有人") || txt.includes("@全员"),
      });
    } catch (e) {
      inp.value = txt;
      toast(e.message);
    }
  };
  if (sendBtn) sendBtn.onclick = sendDrawerNow;
  if (inp) {
    inp.onkeydown = (e) => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        sendDrawerNow();
      }
    };
  }
}

// ============================================================================
// Chat Modals: Group Create/Manage, Profile Card/Edit, Global Search & Dice Override
// ============================================================================
function openChatModal(title, html, wide = false) {
  const backdrop = document.getElementById("chatModalBackdrop");
  const card = document.getElementById("chatModalCard");
  document.getElementById("chatModalTitle").textContent = title;
  document.getElementById("chatModalBody").innerHTML = html;
  if (card) card.classList.toggle("modal-card-wide", Boolean(wide));
  backdrop.classList.remove("hidden");
}

function closeChatModal() {
  const backdrop = document.getElementById("chatModalBackdrop");
  if (backdrop) backdrop.classList.add("hidden");
}

window.openCreateGroupModal = () => {
  const myId = effectiveUserId();
  const others = state.chatContacts.filter((c) => c.userId !== myId);
  openChatModal(
    "👥 新建私有自定义群聊",
    `
    <div class="form-row">
      <label>群聊名称</label>
      <input id="newChatGroupName" class="input-field" maxlength="32" placeholder="例如：第05集·精修特效攻坚群" />
    </div>
    <div class="form-row">
      <label>勾选初始群成员（非群成员在云端模式下将严格 403 隔离，无法查看或搜出本群消息）</label>
      <div style="max-height:220px;overflow-y:auto;border:1px solid var(--border);border-radius:8px;padding:8px;">
        ${
          others
            .map(
              (c) => `
            <label style="display:flex;align-items:center;gap:8px;padding:5px 4px;font-weight:500;cursor:pointer;">
              <input type="checkbox" class="new-grp-member-cb" value="${escHtml(c.userId)}" checked />
              <span>${escHtml(c.displayName || c.username)} <span class="muted">(${escHtml(c.groupName || "1组")} · @${escHtml(c.username || c.userId)})</span></span>
            </label>`
            )
            .join("") || `<div class="muted">当前仅您在线，创建后可随时拉新成员入群</div>`
        }
      </div>
    </div>
    <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px;">
      <button class="btn" onclick="closeChatModal()">取消</button>
      <button class="btn btn-primary" id="confirmCreateGroupBtn">立即创建群聊</button>
    </div>
  `
  );

  document.getElementById("confirmCreateGroupBtn").onclick = async () => {
    const name = document.getElementById("newChatGroupName").value.trim();
    if (!name) {
      toast("请填写群聊名称");
      return;
    }
    const memberIds = Array.from(document.querySelectorAll(".new-grp-member-cb:checked")).map((cb) => cb.value);
    try {
      const res = await api("/api/v1/chat/groups", {
        method: "POST",
        body: JSON.stringify({ name, memberIds }),
      });
      closeChatModal();
      toast(`✅ 自定义群聊「${res.group.name}」已创建`);
      await bootstrapChatState();
      await switchActiveChatChannel(res.group.channelId);
    } catch (e) {
      toast(e.message);
    }
  };
};

window.openManageGroupModal = () => {
  const ch = state.chatChannels.find((c) => c.id === state.activeChannelId);
  if (!ch || ch.kind !== "custom") return;
  const myId = effectiveUserId();
  const canEdit = isCurrentUserAdmin() || ch.ownerId === myId;
  const memberSet = new Set(ch.memberIds || []);
  const allUsers = state.chatContacts.length > 0 ? state.chatContacts : [{ userId: myId, displayName: "当前账号" }];

  openChatModal(
    `👥 群成员与权限管理 · ${ch.name}`,
    `
    <div class="form-row">
      <label>群聊名称</label>
      <input id="editChatGroupName" class="input-field" value="${escHtml(ch.name)}" ${canEdit ? "" : "disabled"} />
    </div>
    <div class="form-row">
      <label>群成员列表（共 ${memberSet.size} 人 · ${canEdit ? "您是群主/管理员，可增删成员" : "仅群主或管理员可变更成员"}）</label>
      <div style="max-height:240px;overflow-y:auto;border:1px solid var(--border);border-radius:8px;padding:8px;">
        ${allUsers
          .filter((u) => canEdit || memberSet.has(u.userId))
          .map(
            (u) => `
          <label style="display:flex;align-items:center;gap:8px;padding:5px 4px;font-weight:500;">
            <input type="checkbox" class="edit-grp-member-cb" value="${escHtml(u.userId)}"
              ${memberSet.has(u.userId) ? "checked" : ""}
              ${!canEdit || u.userId === ch.ownerId ? "disabled" : ""} />
            <span>
              ${u.online ? "🟢" : "⚪"} ${escHtml(u.displayName || u.username || u.userId)}
              ${u.userId === ch.ownerId ? `<span class="nav-badge">群主</span>` : ""}
            </span>
          </label>`
          )
          .join("")}
      </div>
    </div>
    <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px;">
      <button class="btn" onclick="closeChatModal()">关闭</button>
      ${canEdit ? `<button class="btn btn-primary" id="saveGroupMembersBtn">保存群设置</button>` : ""}
    </div>
  `
  );

  const saveBtn = document.getElementById("saveGroupMembersBtn");
  if (saveBtn) {
    saveBtn.onclick = async () => {
      const name = document.getElementById("editChatGroupName").value.trim();
      const memberIds = Array.from(document.querySelectorAll(".edit-grp-member-cb:checked")).map((cb) => cb.value);
      const grpKey = ch.groupId || ch.id;
      try {
        await api(`/api/v1/chat/groups/${encodeURIComponent(grpKey)}/members`, {
          method: "POST",
          body: JSON.stringify({ name, memberIds }),
        });
        closeChatModal();
        toast("✅ 群聊名称与成员列表已同步更新");
        await bootstrapChatState();
        renderChatSidebarTargets();
        updateActiveChatHeader();
      } catch (e) {
        toast(e.message);
      }
    };
  }
};

window.openEditMyProfileModal = () => {
  const p = state.chatSelfProfile || {};
  const groups = ["1组", "2组", "3组", "4组", "5组", "6组", "7组", "8组"];
  const statuses = ["在线", "专注工作", "忙碌", "审片中", "暂时离开", "休息中"];
  openChatModal(
    "🪪 编辑个人聊天名片与在线状态",
    `
    <div style="display:flex;align-items:center;gap:14px;margin-bottom:14px;">
      <div class="chat-avatar" style="width:58px;height:58px;font-size:22px;" id="profileAvatarPreview">
        ${p.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(p.avatarUrl))}" alt="" />` : escHtml((p.displayName || "我").slice(0, 1))}
      </div>
      <div>
        <button class="btn btn-sm" id="uploadAvatarBtn">📷 上传自定义头像</button>
        <input type="file" id="avatarFileInput" class="hidden" accept=".png,.jpg,.jpeg,.gif,.webp,.bmp" />
        <div class="muted" style="margin-top:4px;font-size:11.5px;">支持 PNG / JPG / WebP（自动同步至全部群聊气泡）</div>
      </div>
    </div>
    <div class="form-row">
      <label>显示昵称</label>
      <input id="profDisplayName" class="input-field" maxlength="24" value="${escHtml(p.displayName || "")}" />
    </div>
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;">
      <div class="form-row">
        <label>所属制作小组</label>
        <select id="profGroupName" class="input-field">
          ${groups.map((g) => `<option value="${g}" ${(p.groupName || "1组") === g ? "selected" : ""}>${g}</option>`).join("")}
        </select>
      </div>
      <div class="form-row">
        <label>组内角色</label>
        <select id="profTeamRole" class="input-field">
          <option value="Member" ${p.teamRole === "Member" ? "selected" : ""}>组员</option>
          <option value="Leader" ${p.teamRole === "Leader" ? "selected" : ""}>组长</option>
          <option value="DeputyLeader" ${p.teamRole === "DeputyLeader" ? "selected" : ""}>副组长</option>
          <option value="Asset" ${p.teamRole === "Asset" ? "selected" : ""}>资产统筹</option>
        </select>
      </div>
    </div>
    <div class="form-row">
      <label>在线状态文本</label>
      <input id="profStatusText" class="input-field" list="profStatusPresets" maxlength="24" value="${escHtml(p.statusText || "在线")}" />
      <datalist id="profStatusPresets">
        ${statuses.map((s) => `<option value="${s}"></option>`).join("")}
      </datalist>
    </div>
    <div class="form-row">
      <label>个性签名（最多 120 字）</label>
      <textarea id="profSignature" class="input-field" rows="2" maxlength="120" placeholder="写一句今日创作状态或负责集数…">${escHtml(p.signature || "")}</textarea>
    </div>
    <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:12px;">
      <button class="btn" onclick="closeChatModal()">取消</button>
      <button class="btn btn-primary" id="saveMyProfileBtn">保存资料</button>
    </div>
  `
  );

  let pendingAvatarUrl = p.avatarUrl || "";
  document.getElementById("uploadAvatarBtn").onclick = () => document.getElementById("avatarFileInput").click();
  document.getElementById("avatarFileInput").onchange = async (ev) => {
    const f = ev.target.files && ev.target.files[0];
    if (!f) return;
    try {
      const fd = new FormData();
      fd.append("file", f, f.name);
      fd.append("channelId", "group:all");
      fd.append("mediaKind", "image");
      const headers = {};
      if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
      const r = await fetch(apiBase() + "/api/v1/chat/media/upload", { method: "POST", headers, body: fd });
      const d = await r.json();
      if (!r.ok) throw new Error(d.error || "头像上传失败");
      pendingAvatarUrl = d.media.url;
      document.getElementById("profileAvatarPreview").innerHTML = `<img src="${escHtml(buildAuthMediaUrl(pendingAvatarUrl))}" alt="" />`;
      toast("头像已上传，点击保存资料生效");
    } catch (e) {
      toast(e.message);
    }
  };

  document.getElementById("saveMyProfileBtn").onclick = async () => {
    try {
      const res = await api("/api/v1/chat/profile", {
        method: "POST",
        body: JSON.stringify({
          displayName: document.getElementById("profDisplayName").value.trim(),
          groupName: document.getElementById("profGroupName").value,
          teamRole: document.getElementById("profTeamRole").value,
          statusText: document.getElementById("profStatusText").value.trim(),
          signature: document.getElementById("profSignature").value.trim(),
          avatarUrl: pendingAvatarUrl,
        }),
      });
      state.chatSelfProfile = res.profile;
      closeChatModal();
      toast("✅ 个人聊天资料已实时广播更新");
      if (state.activeToolId === "team-chat") {
        (window.renderM8TeamChat || renderZeroLagChat)(document.getElementById("workspaceViewport"));
      }
    } catch (e) {
      toast(e.message);
    }
  };
};

window.openMemberProfileById = (userId, fallbackName = "") => {
  if (!userId || userId === effectiveUserId()) {
    return openEditMyProfileModal();
  }
  const c = state.chatContacts.find((x) => x.userId === userId) || {
    userId,
    displayName: fallbackName || userId,
    groupName: "1组",
    teamRole: "Member",
    online: false,
  };
  openChatModal(
    "🪪 团队成员名片",
    `
    <div class="card" style="display:flex;align-items:center;gap:14px;margin-bottom:12px;background:var(--surface);">
      <div class="chat-avatar" style="width:60px;height:60px;font-size:22px;">
        ${c.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(c.avatarUrl))}" alt="" />` : escHtml((c.displayName || "成").slice(0, 1))}
      </div>
      <div>
        <div style="font-size:17px;font-weight:800;">${escHtml(c.displayName || c.username || c.userId)}</div>
        <div class="muted" style="margin-top:4px;">
          ${c.online ? "🟢 当前在线" : "⚪ 当前离线"} · ${escHtml(c.groupName || "1组")} · 账号ID: <code>${escHtml(c.userId)}</code>
        </div>
      </div>
    </div>
    <div class="card" style="margin-bottom:14px;">
      <div class="muted">状态签名</div>
      <div style="margin-top:6px;font-size:13.5px;">${escHtml(c.signature || c.statusText || "这位伙伴正在专注创作中～")}</div>
    </div>
    <div style="display:flex;justify-content:flex-end;gap:8px;">
      <button class="btn" onclick="closeChatModal()">关闭</button>
      <button class="btn btn-primary" onclick="closeChatModal();openDirectChatWith(${jsArg(c.userId)})">💬 发起 1v1 私聊</button>
    </div>
  `
  );
};

window.openGlobalChatSearchModal = (initialQuery = "") => {
  openChatModal(
    "🔍 跨会话聊天记录全文检索（严格遵循权限隔离）",
    `
    <div style="display:flex;gap:8px;margin-bottom:12px;">
      <input id="globalChatSearchInput" class="input-field" value="${escHtml(initialQuery)}" placeholder="输入关键词搜索消息、文件名或语音转写文本…" />
      <button class="btn btn-primary" id="runGlobalChatSearchBtn">搜索</button>
    </div>
    <div id="globalChatSearchResults" style="max-height:360px;overflow-y:auto;">
      <div class="muted">输入关键词后回车即可跨您有权限访问的全员群、自定义群与私聊极速检索。</div>
    </div>
  `,
    true
  );

  const runSearch = async () => {
    const q = document.getElementById("globalChatSearchInput").value.trim();
    const out = document.getElementById("globalChatSearchResults");
    if (!q) return;
    out.innerHTML = `<div class="muted">正在高速检索…</div>`;
    try {
      const res = await api(`/api/v1/chat/search?q=${encodeURIComponent(q)}&limit=60`);
      const list = res.messages || [];
      if (list.length === 0) {
        out.innerHTML = `<div class="muted">未找到包含「${escHtml(q)}」的消息记录</div>`;
        return;
      }
      out.innerHTML = list
        .map((m) => {
          const ch = state.chatChannels.find((c) => c.id === m.channelId);
          const chTitle = ch ? ch.name : m.channelId;
          return `
            <div class="card" style="padding:10px 12px;margin-bottom:8px;cursor:pointer;" onclick="closeChatModal();switchActiveChatChannel(${jsArg(m.channelId)})">
              <div style="display:flex;justify-content:space-between;font-size:12px;">
                <span><strong>${escHtml(m.displayName)}</strong> · <span class="nav-badge">${escHtml(chTitle)}</span></span>
                <span class="muted">${escHtml(formatMsgClock(m.createdAt))}</span>
              </div>
              <div style="margin-top:4px;font-size:13px;">${escHtml(m.text || m.transcript || m.mediaName || "")}</div>
            </div>
          `;
        })
        .join("");
    } catch (e) {
      out.innerHTML = `<div class="muted">检索出错：${escHtml(e.message)}</div>`;
    }
  };

  document.getElementById("runGlobalChatSearchBtn").onclick = runSearch;
  document.getElementById("globalChatSearchInput").onkeydown = (e) => {
    if (e.key === "Enter") runSearch();
  };
  if (initialQuery) runSearch();
};

window.openAdminDiceOverrideModal = async () => {
  let overrides = [];
  try {
    const res = await api("/api/v1/admin/chat/dice-override");
    overrides = res.overrides || [];
  } catch (e) {
    toast(e.message);
    return;
  }
  const users = state.chatContacts.length > 0 ? state.chatContacts : [{ userId: effectiveUserId(), displayName: "本机管理员" }];
  openChatModal(
    "🎯 管理员一次性骰子点数预设 (ChatDiceOverride)",
    `
    <p class="muted" style="margin-top:0;">
      原版花花群聊经典彩蛋：仅管理员可预设指定成员<strong>下一次</strong>掷出的点数（1~6 点），命中一次后服务端立即自动消费清除并恢复 <code>crypto/rand</code> 真随机！
    </p>
    <div class="form-row">
      <label>目标成员</label>
      <select id="diceOverrideUserSelect" class="input-field">
        ${users.map((u) => `<option value="${escHtml(u.userId)}">${escHtml(u.displayName || u.username || u.userId)} (${escHtml(u.userId)})</option>`).join("")}
      </select>
    </div>
    <div class="form-row">
      <label>预设下一次点数 (1~6)</label>
      <select id="diceOverrideValSelect" class="input-field">
        <option value="6">🎲 6 点</option>
        <option value="5">🎲 5 点</option>
        <option value="4">🎲 4 点</option>
        <option value="3">🎲 3 点</option>
        <option value="2">🎲 2 点</option>
        <option value="1">🎲 1 点</option>
        <option value="0">♻ 取消预设（立即恢复真随机）</option>
      </select>
    </div>
    <div class="card" style="background:var(--surface);margin-bottom:12px;font-size:12px;">
      <strong>当前待生效一次性预设：</strong>
      ${
        overrides.length > 0
          ? overrides.map((o) => `<div style="margin-top:4px;">目标 <code>${escHtml(o.targetUserId || o.targetUsername)}</code> → 必定掷出 <strong>${o.value} 点</strong></div>`).join("")
          : `<span class="muted">暂无待生效预设（全员处于 crypto/rand 真随机状态）</span>`
      }
    </div>
    <div style="display:flex;justify-content:flex-end;gap:8px;">
      <button class="btn" onclick="closeChatModal()">关闭</button>
      <button class="btn btn-primary" id="saveDiceOverrideBtn">保存一次性预设</button>
    </div>
  `
  );

  document.getElementById("saveDiceOverrideBtn").onclick = async () => {
    const targetUserId = document.getElementById("diceOverrideUserSelect").value;
    const val = Number(document.getElementById("diceOverrideValSelect").value);
    try {
      await api("/api/v1/admin/chat/dice-override", {
        method: "POST",
        body: JSON.stringify({
          targetUserId,
          value: val,
          clear: val === 0,
        }),
      });
      closeChatModal();
      toast(val === 0 ? "已清除骰子预设，恢复真随机" : `🎯 已预设下一次掷骰必定为 ${val} 点（命中一次后自动清除）`);
    } catch (e) {
      toast(e.message);
    }
  };
};

// =========================================================================
// M4 统一视频剪辑与成片中心 · 全套 11 项专属交互工作台 (零 XSS / 帧精确 / 沙箱感知)
// =========================================================================

const EDITING_SUITE_TOOL_IDS = new Set([
  "huahua-edit",
  "codex-edit",
  "drama-roughcut",
  "production-workflow",
  "smart-mix",
  "jianying-batch",
  "jianying-draft-split",
  "jianying-draft-library",
  "first-frame",
  "video-border-detector",
  "video-sequence-rename",
]);

const editState = {
  runtime: null,
  projects: [],
  activeProject: null,
  selectedClipId: "",
  lastExportDraft: null,
  roughCutMode: "domestic",
  roughCutSession: null,
  roughCutScriptText: "镜号 7.2-01\n【屏幕字：大乾禁地·风雪古庙】\n萧寒：（拔剑音效）是谁在门外装神弄鬼？交出寒冰之冠！\n镜号 7.2-02\n【道具字：玄铁令牌】\n苏晚（内心）：他战力竟然飙升了3.14倍！（倒吸凉气）\n镜号 7.2-03\n夜枭：三息之内不退，休怪剑下无情！",
  workflowFields: {
    title: "风雪长歌",
    inputDir: "media",
    makeSplit: true,
    splitMode: "firstTen",
    firstTenMin: 150,
    episodeCount: 3,
    coverStrategy: "generate", // generate | existing | skip
    existingCoversDir: "covers",
    coversOutputDir: "workflow_out/covers",
    splitOutputDir: "workflow_out/split",
    splitRatio: "9:16",
    trailer: true,
    trailerMode: "fixed",
    trailerMinSec: 15,
    trailerMaxSec: 30,
    trailerCount: 1,
    trailerRatio: "9:16",
    trailerOutputDir: "workflow_out/trailer",
    promote: true,
    promoteMode: "range",
    promoteMinSec: 20,
    promoteMaxSec: 45,
    promoteCount: 1,
    promoteRatio: "4:5",
    promoteOutputDir: "workflow_out/promote",
    quality2k: true,
  },
  workflowCheckpoint: null,
  smartMixResult: null,
  batchDrafts: [],
  batchLastResult: null,
  splitInspect: null,
  splitExecResult: null,
  libraryOverview: null,
  libraryFilter: "ALL",
  firstFramePairs: [],
  firstFrameResult: null,
  borderResults: [],
  renamePlan: null,
  renameTransactions: [],
};

function rationalToUs(rt) {
  if (!rt || !rt.rate || rt.rate <= 0) return 0;
  return Math.round((Number(rt.value || 0) * 1000000) / Number(rt.rate));
}

function rationalToFrames(rt, tl) {
  if (!rt || !tl) return 0;
  const baseRate = Number(tl.baseRate || 30);
  const step = Number(tl.fpsDen || 1);
  const ticks = rt.rate === baseRate ? Number(rt.value || 0) : Math.round((Number(rt.value || 0) * baseRate) / Number(rt.rate || 1));
  return step > 1 ? Math.round(ticks / step) : ticks;
}

function fmtUsToSec(us) {
  return (Number(us || 0) / 1000000).toFixed(2) + "s";
}

function fpsLabelOf(tl) {
  if (!tl) return "30 FPS";
  if (tl.fpsDen && tl.fpsDen !== 1) {
    return `${(tl.fpsNum / tl.fpsDen).toFixed(3)} FPS (${tl.fpsNum}/${tl.fpsDen})`;
  }
  return `${tl.fpsNum || tl.baseRate || 30} FPS`;
}

async function ensureEditingRuntimeLoaded() {
  if (!editState.runtime) {
    editState.runtime = await api("/api/v1/editing/runtime");
  }
  return editState.runtime;
}

async function loadActiveEditingProject() {
  const data = await api("/api/v1/editing/projects");
  editState.projects = data.projects || [];
  editState.activeProject = data.activeProject || null;
  if (editState.activeProject && editState.activeProject.timeline) {
    const clips = editState.activeProject.timeline.clips || [];
    if (!clips.some((c) => c.id === editState.selectedClipId)) {
      const firstVid = clips.find((c) => c.track === "video") || clips[0];
      editState.selectedClipId = firstVid ? firstVid.id : "";
    }
  }
  return editState.activeProject;
}

function renderEditingSandboxBanner() {
  const rt = editState.runtime || {};
  const isSrv = Boolean(rt.sandboxEnforced);
  return `
    <div class="card" style="padding:10px 14px;margin-bottom:12px;display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:10px;background:var(--surface);">
      <div style="font-size:12.5px;">
        <span class="status-tag ${isSrv ? "warn" : "ok"}">${isSrv ? "🔒 云端多租户沙箱隔离已启用" : "🖥 本机直连模式"}</span>
        <span class="muted" style="margin-left:8px;">工作目录：<code>${escHtml(rt.workspaceRoot || "workspaces/local-admin")}</code> · FFmpeg引擎：<strong>${rt.ffmpegAvailable ? "✅ 已就绪" : "内置元数据降级"}</strong></span>
      </div>
      <div style="display:flex;gap:8px;align-items:center;">
        <label class="btn btn-sm" style="cursor:pointer;margin:0;">
          📤 上传素材入沙箱
          <input type="file" class="hidden" onchange="uploadEditingSandboxAsset(event)" accept=".mp4,.mov,.m4v,.mkv,.webm,.wav,.mp3,.m4a,.aac,.png,.jpg,.jpeg,.webp,.txt,.md,.srt" />
        </label>
        <button class="btn btn-sm" onclick="seedEditingDemoSandbox()">🌱 一键初始化测试样片与母稿</button>
      </div>
    </div>
  `;
}

window.seedEditingDemoSandbox = async () => {
  try {
    toast("正在调用 FFmpeg 合成测试样片、封面、双语剧本与剪映 6.0.1 合集母稿…");
    const res = await api("/api/v1/editing/sandbox/seed", { method: "POST", body: "{}" });
    if (res.activeProject) editState.activeProject = res.activeProject;
    toast(`✅ 样片包已就绪（媒体: ${res.mediaPath} · 母稿: ${res.draftsPath}）`);
    navigateTo(state.activeToolId);
  } catch (e) {
    toast(e.message);
  }
};

window.uploadEditingSandboxAsset = async (ev) => {
  const f = ev.target.files && ev.target.files[0];
  if (!f) return;
  try {
    const fd = new FormData();
    const ext = (f.name.split(".").pop() || "").toLowerCase();
    const subdir = ["png", "jpg", "jpeg", "webp", "bmp"].includes(ext)
      ? "covers"
      : ["txt", "md", "srt", "vtt"].includes(ext)
      ? "scripts"
      : "media";
    fd.append("subdir", subdir);
    fd.append("file", f, f.name);
    const headers = {};
    if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
    const r = await fetch(apiBase() + "/api/v1/editing/sandbox/upload", { method: "POST", headers, body: fd });
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || "上传失败");
    toast(`✅ 已上传至沙箱：${d.displayPath}`);
    if (d.media && d.media.kind === "video" && editState.activeProject) {
      await api("/api/v1/editing/projects/import-media", {
        method: "POST",
        body: JSON.stringify({ projectId: editState.activeProject.id, paths: [d.displayPath], appendToTimeline: true }),
      });
    }
    navigateTo(state.activeToolId);
  } catch (e) {
    toast(e.message);
  }
};

async function renderEditingSuiteTool(vp, tool) {
  try {
    await ensureEditingRuntimeLoaded();
    switch (tool.id) {
      case "huahua-edit":
        return await renderHuahuaEdit(vp, tool);
      case "codex-edit":
        return await renderCodexEdit(vp, tool);
      case "drama-roughcut":
        return await renderDramaRoughCut(vp, tool);
      case "production-workflow":
        return await renderProductionWorkflow(vp, tool);
      case "smart-mix":
        return await renderSmartMix(vp, tool);
      case "jianying-batch":
        return await renderJianyingBatch(vp, tool);
      case "jianying-draft-split":
        return await renderJianyingDraftSplit(vp, tool);
      case "jianying-draft-library":
        return await renderJianyingDraftLibrary(vp, tool);
      case "first-frame":
        return await renderFirstFrame(vp, tool);
      case "video-border-detector":
        return await renderVideoBorderDetector(vp, tool);
      case "video-sequence-rename":
        return await renderVideoSequenceRename(vp, tool);
      default:
        return await renderHuahuaEdit(vp, tool);
    }
  } catch (e) {
    vp.innerHTML = `<div class="card"><h3>⚠ 加载工具失败</h3><p class="muted">${escHtml(e.message)}</p></div>`;
  }
}

// =========================================================================
// 1. 花花剪辑 · 分轨时间线 (huahua-edit)
// =========================================================================
async function renderHuahuaEdit(vp, tool) {
  const proj = await loadActiveEditingProject();
  const tl = proj.timeline;
  const clips = tl.clips || [];
  const totalUs = Math.max(
    1000000,
    ...clips.map((c) => rationalToUs(c.timelineIn) + rationalToUs(c.duration))
  );

  const selected = clips.find((c) => c.id === editState.selectedClipId) || clips[0] || null;
  const videoClips = clips.filter((c) => c.track === "video");
  const selectedVidIdx = selected && selected.track === "video" ? videoClips.findIndex((v) => v.id === selected.id) : -1;

  const lanes = [
    { kind: "video", label: "🎬 视频画面轨", cls: "tl-clip-video" },
    { kind: "voice", label: "🎙 原声对白轨", cls: "tl-clip-voice" },
    { kind: "caption", label: "💬 双语字幕轨", cls: "tl-clip-caption" },
    { kind: "bgm", label: "🎵 背景音乐轨", cls: "tl-clip-bgm" },
    { kind: "sfx", label: "🔊 动作音效轨", cls: "tl-clip-sfx" },
  ];

  const lanesHtml = lanes
    .map((lane) => {
      const lClips = clips.filter((c) => c.track === lane.kind);
      const blocks = lClips
        .map((c) => {
          const stUs = rationalToUs(c.timelineIn);
          const durUs = Math.max(10000, rationalToUs(c.duration));
          const leftPct = Math.min(98, (stUs / totalUs) * 100);
          const widthPct = Math.max(2.2, (durUs / totalUs) * 100);
          const isSel = selected && selected.id === c.id;
          const linkIcon = c.linkGroupId ? "🔗" : "⛓";
          const displayLabel =
            lane.kind === "caption"
              ? `${c.text || ""}${c.text && c.textEn ? " / " : ""}${c.textEn || ""}`
              : `${c.shotSize ? "[" + c.shotSize + "] " : ""}${c.name}`;
          return `
            <div class="tl-clip-block ${lane.cls} ${isSel ? "selected" : ""}"
                 style="left:${leftPct.toFixed(2)}%;width:${widthPct.toFixed(2)}%;"
                 title="${escHtml(displayLabel)} (${fmtUsToSec(stUs)} ~ ${fmtUsToSec(stUs + durUs)})"
                 onclick="selectHuahuaClip(${jsArg(c.id)})">
              <span style="overflow:hidden;text-overflow:ellipsis;">${escHtml(displayLabel)}</span>
              <span>${linkIcon}</span>
            </div>
          `;
        })
        .join("");
      return `
        <div class="tl-lane">
          <div class="tl-lane-label">${lane.label} (${lClips.length})</div>
          <div class="tl-lane-track">${blocks}</div>
        </div>
      `;
    })
    .join("");

  const projOptions = editState.projects
    .map((p) => `<option value="${escHtml(p.id)}" ${p.id === proj.id ? "selected" : ""}>${escHtml(p.timeline.name)} (${escHtml(p.timeline.ratio)} · Rev#${p.timeline.revision})</option>`)
    .join("");

  const assetsArr = Object.values(proj.assets || {});

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="edit-header-bar">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
        <strong>✂ 工程切换：</strong>
        <select class="input-field" style="width:240px;" onchange="switchHuahuaProject(this.value)">${projOptions}</select>
        <button class="btn btn-sm" onclick="promptNewHuahuaProject()">➕ 新建多画幅工程</button>
        <span class="nav-badge">${escHtml(tl.ratio)}${tl.quality2k ? " · 2K" : " · 1080P"}</span>
        <span class="nav-badge">${escHtml(fpsLabelOf(tl))}</span>
        <span class="nav-badge">Rev #${tl.revision}</span>
      </div>
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
        <button class="btn btn-sm" onclick="runHuahuaOp({op:'undo'})" ${tl.canUndo ? "" : "disabled"}>↩ 撤销 (${tl.undoDepth || 0})</button>
        <button class="btn btn-sm" onclick="runHuahuaOp({op:'redo'})" ${tl.canRedo ? "" : "disabled"}>↪ 重做 (${tl.redoDepth || 0})</button>
        <button class="btn btn-sm" onclick="navigateTo('codex-edit')">⚡ Codex AI 协同精剪</button>
        <button class="btn btn-primary btn-sm" onclick="exportHuahuaJianyingDraft()">📦 一键导出剪映 6.0.1 草稿</button>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;padding:12px 16px;">
      <div style="display:flex;flex-wrap:wrap;gap:14px;align-items:center;font-size:12.5px;">
        <label>画幅比例：
          <select class="input-field" style="width:92px;display:inline-block;padding:3px 6px;" onchange="updateHuahuaSettings({ratio:this.value,quality2k:${Boolean(tl.quality2k)}})">
            ${["9:16", "16:9", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}" ${tl.ratio === r ? "selected" : ""}>${r}</option>`).join("")}
          </select>
        </label>
        <label style="cursor:pointer;">
          <input type="checkbox" ${tl.quality2k ? "checked" : ""} onchange="updateHuahuaSettings({ratio:${jsArg(tl.ratio)},quality2k:this.checked})" /> 2K 超清画布
        </label>
        <label>字幕模式：
          <select class="input-field" style="width:116px;display:inline-block;padding:3px 6px;" onchange="updateHuahuaSettings({language:this.value})">
            <option value="zh" ${tl.language === "zh" ? "selected" : ""}>仅中文字幕</option>
            <option value="en" ${tl.language === "en" ? "selected" : ""}>仅英文字幕</option>
            <option value="both" ${tl.language === "both" ? "selected" : ""}>中英双语同屏</option>
          </select>
        </label>
        <label style="cursor:pointer;">
          <input type="checkbox" ${tl.stripPunctuation ? "checked" : ""} onchange="updateHuahuaSettings({stripPunctuation:this.checked})" /> 去标点及小数点转“点/point”
        </label>
        <label style="cursor:pointer;" title="开启后自动裁剪若切掉已对齐台词超过 60ms 将自动拦截保护">
          <input type="checkbox" ${tl.protectDialogue ? "checked" : ""} onchange="updateHuahuaSettings({protectDialogue:this.checked})" /> 🛡 对白气口保护 (60ms)
        </label>
      </div>
    </div>

    <div class="edit-split-layout">
      <div>
        <div class="tl-board" style="margin-bottom:14px;">
          <div class="tl-ruler">
            <span>00:00.00 (RationalTime 整数有理数时基 · 零浮点累积漂移)</span>
            <span>总长：${fmtUsToSec(totalUs)} (${totalUs} μs)</span>
          </div>
          ${lanesHtml}
        </div>

        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
            <h3>🎞 5 轨精确分片核验表（点击任意行/块选中编辑）</h3>
            <div style="display:flex;gap:6px;">
              <button class="btn btn-sm" onclick="appendQuickShotHuahua()">➕ 追加新分镜</button>
              <button class="btn btn-sm" onclick="appendQuickBgmSfxHuahua('bgm')">🎵 铺设BGM</button>
              <button class="btn btn-sm" onclick="appendQuickBgmSfxHuahua('sfx')">🔊 插入音效</button>
            </div>
          </div>
          <div style="max-height:250px;overflow-y:auto;">
            <table class="table-clean">
              <thead><tr><th>轨道</th><th>名称 / 双语字幕</th><th>编组状态</th><th>时间线入点 (μs)</th><th>帧长</th><th>快捷操作</th></tr></thead>
              <tbody>
                ${
                  clips
                    .map((c) => {
                      const frames = rationalToFrames(c.duration, tl);
                      const inUs = rationalToUs(c.timelineIn);
                      const isSel = selected && selected.id === c.id;
                      const subPreview = c.track === "caption" ? `${c.text || ""}${c.textEn ? " | " + c.textEn : ""}` : c.name;
                      return `
                        <tr style="${isSel ? "background:var(--accent-soft);" : ""}cursor:pointer;" onclick="selectHuahuaClip(${jsArg(c.id)})">
                          <td><code>${escHtml(c.track)}</code></td>
                          <td><strong>${escHtml(subPreview)}</strong></td>
                          <td>${c.linkGroupId ? `<span class="status-tag ok">🔗 ${escHtml(c.linkGroupId)}</span>` : `<span class="status-tag warn">⛓ 已解绑独立</span>`}</td>
                          <td><code>${inUs} μs</code> (${fmtUsToSec(inUs)})</td>
                          <td><code>${frames} 帧</code></td>
                          <td>
                            <button class="btn btn-sm" onclick="event.stopPropagation();toggleHuahuaLink(${jsArg(c.id)}, ${!Boolean(c.linkGroupId)})">${c.linkGroupId ? "解绑音画" : "重绑同步"}</button>
                          </td>
                        </tr>
                      `;
                    })
                    .join("") || `<tr><td colspan="6" class="muted">时间线为空，请导入素材或点击追加分镜</td></tr>`
                }
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <div style="display:flex;flex-direction:column;gap:14px;">
        <div class="card">
          <h3>🎛 选中片段精确检查器</h3>
          ${
            selected
              ? `
            <div class="muted" style="margin-bottom:8px;">
              ID: <code>${escHtml(selected.id)}</code> · 轨道: <code>${escHtml(selected.track)}</code> · 编组: <code>${escHtml(selected.linkGroupId || "独立未编组")}</code>
            </div>
            <div class="form-row">
              <label>当前帧长：${rationalToFrames(selected.duration, tl)} 帧 · 波纹裁剪新帧长</label>
              <div style="display:flex;gap:6px;">
                <input id="hhTrimFramesInput" type="number" min="1" class="input-field" value="${Math.max(1, rationalToFrames(selected.duration, tl) - 15)}" />
                <button class="btn btn-primary btn-sm" onclick="trimSelectedHuahuaClip(false)">✂ 波纹裁剪</button>
                <button class="btn btn-sm" title="忽略60ms气口拦截强制裁切" onclick="trimSelectedHuahuaClip(true)">强制</button>
              </div>
            </div>
            <div class="form-row">
              <label>在片段内部指定帧偏移处拆分 (音画字同步分割)</label>
              <div style="display:flex;gap:6px;">
                <input id="hhSplitOffsetInput" type="number" min="1" class="input-field" value="${Math.max(1, Math.floor(rationalToFrames(selected.duration, tl) / 2))}" />
                <button class="btn btn-sm" onclick="splitSelectedHuahuaClip()">🔪 帧精确拆分</button>
              </div>
            </div>
            <div style="display:flex;flex-wrap:wrap;gap:6px;margin-top:8px;">
              ${
                selected.track === "video"
                  ? `
                <button class="btn btn-sm" ${selectedVidIdx <= 0 ? "disabled" : ""} onclick="runHuahuaOp({op:'reorder',clipId:${jsArg(selected.id)},targetIndex:${selectedVidIdx - 1}})">⬅ 前移一镜</button>
                <button class="btn btn-sm" ${selectedVidIdx < 0 || selectedVidIdx >= videoClips.length - 1 ? "disabled" : ""} onclick="runHuahuaOp({op:'reorder',clipId:${jsArg(selected.id)},targetIndex:${selectedVidIdx + 1}})">➡ 后移一镜</button>
              `
                  : ""
              }
              <button class="btn btn-sm" onclick="toggleHuahuaLink(${jsArg(selected.id)}, ${!Boolean(selected.linkGroupId)})">
                ${selected.linkGroupId ? "⛓ 显式解绑音画组" : "🔗 重新绑定音画组"}
              </button>
              <button class="btn btn-danger btn-sm" onclick="deleteSelectedHuahuaClip(false)">🗑 波纹删除</button>
            </div>
          `
              : `<div class="muted">请在左侧时间线点击任意片段</div>`
          }
        </div>

        <div class="card">
          <h3>💬 双语字幕编辑 & 规范预览</h3>
          <div class="form-row">
            <label>中文字幕 (如 3.14 自动转“3点14”)</label>
            <input id="hhCapZhInput" class="input-field" value="${escHtml(selected && selected.track === "caption" ? selected.text || "" : "战力飙升3.14倍！")}" />
          </div>
          <div class="form-row">
            <label>英文字幕 (如 3.14 自动转“3 point 14”)</label>
            <input id="hhCapEnInput" class="input-field" value="${escHtml(selected && selected.track === "caption" ? selected.textEn || "" : "Power surged 3.14 times, don't blink!")}" />
          </div>
          <div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;">
            <div class="form-row">
              <label>入点帧</label>
              <input id="hhCapStartInput" type="number" min="0" class="input-field" value="${selected ? rationalToFrames(selected.timelineIn, tl) : 0}" />
            </div>
            <div class="form-row">
              <label>持续帧数</label>
              <input id="hhCapDurInput" type="number" min="1" class="input-field" value="${selected ? rationalToFrames(selected.duration, tl) : 60}" />
            </div>
          </div>
          <button class="btn btn-primary btn-sm" onclick="saveHuahuaCaption(${jsArg(selected && selected.track === "caption" ? selected.id : "")}, ${jsArg(selected ? selected.linkGroupId || "" : "")})">
            💾 ${selected && selected.track === "caption" ? "更新选中字幕" : "新增独立双语字幕"}
          </button>
        </div>

        <div class="card">
          <h3>📥 素材库导入 (FFprobe 实测探测)</h3>
          <div style="display:flex;gap:6px;margin-bottom:8px;">
            <input id="hhImportPathInput" class="input-field" value="media/第4章.mp4" placeholder="沙箱相对路径如 media/第4章.mp4" />
            <button class="btn btn-sm" onclick="importMediaToHuahua()">导入并入轨</button>
          </div>
          <div style="max-height:110px;overflow-y:auto;font-size:12px;">
            ${
              assetsArr.length > 0
                ? assetsArr.map((a) => `<div style="padding:3px 0;border-bottom:1px dashed var(--border);">🎞 <strong>${escHtml(a.name)}</strong> · ${a.width || "-"}x${a.height || "-"} · ${Number(a.durationSec || 0).toFixed(2)}s</div>`).join("")
                : `<div class="muted">可点击顶部「一键初始化测试样片」后直接导入探测</div>`
            }
          </div>
        </div>

        ${
          editState.lastExportDraft
            ? `
          <div class="card" style="border-color:var(--accent);">
            <h3>✅ 剪映 6.0.1 草稿导出就绪</h3>
            <div class="muted" style="font-size:12px;">
              目录：<code>${escHtml(editState.lastExportDraft.draftDir)}</code><br/>
              微秒总长：<code>${editState.lastExportDraft.durationUs} μs</code> · 视频 ${editState.lastExportDraft.videoSegments} 段 / 音频 ${editState.lastExportDraft.audioSegments} 段 / 字幕 ${editState.lastExportDraft.textSegments} 段
            </div>
          </div>
        `
            : ""
        }
      </div>
    </div>
  `;
}

window.selectHuahuaClip = (clipId) => {
  editState.selectedClipId = clipId;
  renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
};

window.switchHuahuaProject = async (projectId) => {
  try {
    const res = await api(`/api/v1/editing/projects/detail?projectId=${encodeURIComponent(projectId)}`);
    editState.activeProject = res.project;
    editState.selectedClipId = "";
    renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
  } catch (e) {
    toast(e.message);
  }
};

window.promptNewHuahuaProject = async () => {
  openCanvasModal(
    "➕ 新建帧精确多画幅剪辑工程",
    `
    <div class="form-row">
      <label>工程名称 (1~64字)</label>
      <input id="newPrjName" class="input-field" value="第02集·23.976电影帧率精剪" />
    </div>
    <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:10px;">
      <div class="form-row">
        <label>画幅比例 (含 4:5 / 1:1 / 4:3)</label>
        <select id="newPrjRatio" class="input-field">
          <option value="9:16">9:16 竖屏短剧</option>
          <option value="16:9">16:9 横屏漫剧</option>
          <option value="4:5">4:5 海外信息流</option>
          <option value="1:1">1:1 方形社媒</option>
          <option value="4:3">4:3 复古画幅</option>
        </select>
      </div>
      <div class="form-row">
        <label>基准帧率 (RationalTime)</label>
        <select id="newPrjFps" class="input-field">
          <option value="30">30 FPS</option>
          <option value="23.976">23.976 FPS (24000/1001)</option>
          <option value="24">24 FPS</option>
          <option value="25">25 FPS</option>
          <option value="29.97">29.97 FPS (30000/1001)</option>
          <option value="60">60 FPS</option>
        </select>
      </div>
      <div class="form-row">
        <label>字幕语言</label>
        <select id="newPrjLang" class="input-field">
          <option value="both">中英双语 (both)</option>
          <option value="zh">中文 (zh)</option>
          <option value="en">英文 (en)</option>
        </select>
      </div>
    </div>
    <label style="display:flex;align-items:center;gap:8px;margin:8px 0;cursor:pointer;">
      <input type="checkbox" id="newPrj2K" /> 启用 2K 分辨率画布 (如 1440x2560 / 2560x1440 / 1440x1800)
    </label>
    <label style="display:flex;align-items:center;gap:8px;margin:8px 0;cursor:pointer;">
      <input type="checkbox" id="newPrjSeed" checked /> 预置演示分镜与相邻候选镜头
    </label>
    <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:12px;">
      <button class="btn" onclick="closeCanvasModal()">取消</button>
      <button class="btn btn-primary" id="confirmNewPrjBtn">立即创建</button>
    </div>
  `
  );
  document.getElementById("confirmNewPrjBtn").onclick = async () => {
    try {
      const res = await api("/api/v1/editing/projects", {
        method: "POST",
        body: JSON.stringify({
          name: document.getElementById("newPrjName").value.trim(),
          ratio: document.getElementById("newPrjRatio").value,
          fps: document.getElementById("newPrjFps").value,
          language: document.getElementById("newPrjLang").value,
          quality2k: document.getElementById("newPrj2K").checked,
          protectDialogue: true,
          seedSampleShots: document.getElementById("newPrjSeed").checked,
        }),
      });
      closeCanvasModal();
      editState.activeProject = res.project;
      editState.selectedClipId = "";
      toast("✅ 新建剪辑工程成功");
      renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
    } catch (e) {
      toast(e.message);
    }
  };
};

window.runHuahuaOp = async (payload) => {
  try {
    const pid = editState.activeProject ? editState.activeProject.id : "";
    const res = await api("/api/v1/editing/projects/op", {
      method: "POST",
      body: JSON.stringify({ projectId: pid, ...payload }),
    });
    editState.activeProject = res.project;
    if (state.activeToolId === "entertainment-suite" && m5State.entTab === "games") {
      const k = e.key.toLowerCase();
      if (m5State.activeGame === "2048") {
        if (k === "arrowup" || k === "w") { e.preventDefault(); move2048("up"); }
        else if (k === "arrowdown" || k === "s") { e.preventDefault(); move2048("down"); }
        else if (k === "arrowleft" || k === "a") { e.preventDefault(); move2048("left"); }
        else if (k === "arrowright" || k === "d") { e.preventDefault(); move2048("right"); }
      } else if (m5State.activeGame === "snake" && m5State.snake.running) {
        if (k === "arrowup" || k === "w") { e.preventDefault(); steerSnake(0, -1); }
        else if (k === "arrowdown" || k === "s") { e.preventDefault(); steerSnake(0, 1); }
        else if (k === "arrowleft" || k === "a") { e.preventDefault(); steerSnake(-1, 0); }
        else if (k === "arrowright" || k === "d") { e.preventDefault(); steerSnake(1, 0); }
      }
      return;
    }
    if (state.activeToolId === "huahua-edit") {
      renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
    }
  } catch (e) {
    toast(e.message);
  }
};

window.updateHuahuaSettings = (patch) => runHuahuaOp({ op: "set_settings", ...patch });

window.toggleHuahuaLink = (clipId, linked) => {
  toast(linked ? "🔗 已重新绑定同组音画与字幕同步" : "⛓ 已显式解绑：该组视频与原声/字幕现可独立编辑");
  runHuahuaOp({ op: "link_toggle", clipId, linked });
};

window.trimSelectedHuahuaClip = (force) => {
  const frames = Number(document.getElementById("hhTrimFramesInput").value || 30);
  runHuahuaOp({ op: "trim", clipId: editState.selectedClipId, durationFrames: frames, force: Boolean(force) });
};

window.splitSelectedHuahuaClip = () => {
  const offset = Number(document.getElementById("hhSplitOffsetInput").value || 15);
  runHuahuaOp({ op: "split", clipId: editState.selectedClipId, splitOffsetFrames: offset });
};

window.deleteSelectedHuahuaClip = (force) => {
  runHuahuaOp({ op: "delete", clipId: editState.selectedClipId, force: Boolean(force) });
};

window.appendQuickShotHuahua = () => {
  runHuahuaOp({
    op: "append_shot",
    name: "新增特写镜头",
    durationFrames: 75,
    textZh: "剑锋所指，寸步不让！",
    textEn: "Where my blade points, I never yield!",
  });
};

window.appendQuickBgmSfxHuahua = (track) => {
  const tl = editState.activeProject.timeline;
  const startFrames = track === "sfx" ? 30 : 0;
  const durFrames = track === "sfx" ? 24 : 180;
  runHuahuaOp({
    op: "upsert_audio",
    track,
    assetId: track === "sfx" ? "sfx_sword" : "bgm_epic",
    name: track === "sfx" ? "刀剑破空音效" : "古风燃向配乐",
    startFrames,
    durationFrames: durFrames,
    gainDb: track === "sfx" ? -6 : -14,
  });
};

window.saveHuahuaCaption = (clipId, linkGroupId) => {
  const textZh = document.getElementById("hhCapZhInput").value;
  const textEn = document.getElementById("hhCapEnInput").value;
  const startFrames = Number(document.getElementById("hhCapStartInput").value || 0);
  const durationFrames = Number(document.getElementById("hhCapDurInput").value || 60);
  runHuahuaOp({
    op: "upsert_caption",
    clipId: clipId || "",
    linkGroupId: clipId ? linkGroupId : "",
    startFrames,
    durationFrames,
    textZh,
    textEn,
  });
};

window.importMediaToHuahua = async () => {
  const p = document.getElementById("hhImportPathInput").value.trim();
  if (!p) return toast("请填写素材路径");
  try {
    const res = await api("/api/v1/editing/projects/import-media", {
      method: "POST",
      body: JSON.stringify({
        projectId: editState.activeProject.id,
        paths: [p],
        appendToTimeline: true,
      }),
    });
    editState.activeProject = res.project;
    toast(`✅ 已探测并导入 ${res.imported.length} 个素材`);
    renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
  } catch (e) {
    toast(e.message);
  }
};

window.exportHuahuaJianyingDraft = async () => {
  try {
    const res = await api("/api/v1/editing/projects/export-jianying", {
      method: "POST",
      body: JSON.stringify({
        projectId: editState.activeProject.id,
        draftName: editState.activeProject.timeline.name,
        outputParentDir: "drafts",
        allowOverwrite: true,
        allowWhileRunning: false,
      }),
    });
    editState.lastExportDraft = res.export;
    toast(`✅ 剪映 6.0.1 草稿原子写入成功：${res.export.draftDir}`);
    renderHuahuaEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "huahua-edit"));
  } catch (e) {
    toast("导出保护拦截：" + e.message);
  }
};

// =========================================================================
// 2. Codex 实时剪辑工作台 (codex-edit) · 自然语言初剪 / 重复镜头优选 / 换段复核 / 积分闭环
// =========================================================================
async function renderCodexEdit(vp, tool) {
  const proj = await loadActiveEditingProject();
  const tl = proj.timeline;
  const videoClips = (tl.clips || []).filter((c) => c.track === "video");
  const byok = state.membership && state.membership.user && state.membership.user.byokModeEnabled;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="edit-header-bar">
      <div>
        <h3 style="margin:0;">⚡ ${escHtml(tool.name)} · 当前绑定工程：${escHtml(tl.name)} (Rev #${tl.revision})</h3>
        <div class="muted" style="margin-top:3px;">
          算力计费场景：<code>codex_mcp_edit</code>（单次基础 8 积分 · 预冻结 → 成功实结 / 失败 100% 原路秒退 · ${byok ? "🟢 当前自备Key零扣分" : "平台积分结算中"}）
        </div>
      </div>
      <div style="display:flex;gap:8px;">
        <button class="btn btn-sm" onclick="navigateTo('huahua-edit')">✂ 打开 5 轨时间线视图</button>
      </div>
    </div>

    <div class="edit-split-layout">
      <div style="display:flex;flex-direction:column;gap:14px;">
        <div class="card">
          <h3>🤖 自然语言剪辑编排 & 一键初剪预设</h3>
          <div class="edit-chip-bar">
            <button class="btn btn-sm" onclick="runCodexPreset('rough_cut_preset', false)">⚡ 一键节奏初剪 (收紧气口+防黑边105%)</button>
            <button class="btn btn-sm" onclick="runCodexPreset('auto_bgm_sfx', false)">🎵 自动铺设全片BGM与重击音效</button>
            <button class="btn btn-sm" onclick="runCodexPreset('auto_shot_size', false)">🏷 智能标注全片景别</button>
            <button class="btn btn-sm" onclick="runCodexPreset('clean_captions', false)">🧹 双语字幕去标点规范清洗</button>
            <button class="btn btn-sm" onclick="runCodexPreset('simulate_fail', false)" title="验证失败时预扣积分100%秒退">🧪 模拟异常验证退款</button>
          </div>
          <div style="display:flex;gap:8px;margin-top:10px;">
            <input id="codexPromptInput" class="input-field" placeholder="输入自然语言指令，例如：收紧全片对白气口并自动铺设古风战斗配乐与刀剑音效…" />
            <label style="display:flex;align-items:center;gap:5px;white-space:nowrap;font-size:12px;">
              <input type="checkbox" id="codexByokCb" ${byok ? "checked" : ""} /> BYOK零积分
            </label>
            <button class="btn btn-primary" onclick="submitCodexInstruction()">执行编排</button>
          </div>
        </div>

        <div class="card">
          <h3>🔍 相邻重复候选镜头比对优选 (resolveDuplicate · 强制留存依据)</h3>
          <p class="muted" style="margin-top:0;">针对同一句台词/动作的多条相邻备选镜头，强制核验 12~350 字取舍依据，自动移除落选镜头并生成可追溯复核标记。</p>
          <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:8px;">
            <div class="form-row">
              <label>候选镜头 A</label>
              <select id="dupFirstSelect" class="input-field">
                ${videoClips.map((c, i) => `<option value="${escHtml(c.id)}" ${i === 1 ? "selected" : ""}>#${i + 1} ${escHtml(c.name)} (${escHtml(c.id)})</option>`).join("")}
              </select>
            </div>
            <div class="form-row">
              <label>相邻候选镜头 B</label>
              <select id="dupAltSelect" class="input-field">
                ${videoClips.map((c, i) => `<option value="${escHtml(c.id)}" ${i === 2 ? "selected" : ""}>#${i + 1} ${escHtml(c.name)} (${escHtml(c.id)})</option>`).join("")}
              </select>
            </div>
            <div class="form-row">
              <label>决定保留版本</label>
              <select id="dupKeepSelect" class="input-field">
                <option value="first">保留候选 A (移除 B)</option>
                <option value="alt">保留候选 B (移除 A)</option>
              </select>
            </div>
          </div>
          <div class="form-row">
            <label>画面与原声比对取舍依据 (必填 12~350 字)</label>
            <input id="dupEvidenceInput" class="input-field" value="候选A人物拔剑眼神更凌厉、口型与原声重音严丝合缝，候选B末尾有轻微机位晃动" />
          </div>
          <button class="btn btn-primary btn-sm" onclick="submitCodexDuplicateResolve()">✅ 执行优选并归档备选记录</button>
        </div>

        <div class="card">
          <h3>🚩 镜头换段复核标记 (shotReview · 共 ${(tl.shotReviews || []).length} 项)</h3>
          <div style="display:flex;gap:6px;margin-bottom:10px;">
            <select id="srKindSelect" class="input-field" style="width:130px;">
              <option value="continuity">连戏复核</option>
              <option value="visual">画面瑕疵</option>
              <option value="cut">待确认切点</option>
            </select>
            <input id="srAtFramesInput" type="number" min="0" class="input-field" style="width:100px;" value="30" placeholder="帧位置" />
            <input id="srTextInput" class="input-field" placeholder="填写换段或轴线复核说明…" />
            <button class="btn btn-sm" onclick="addCodexShotReview()">➕ 打标</button>
          </div>
          <table class="table-clean">
            <thead><tr><th>位置</th><th>类型</th><th>复核说明</th><th>状态</th><th>操作</th></tr></thead>
            <tbody>
              ${
                (tl.shotReviews || [])
                  .map(
                    (r) => `
                  <tr>
                    <td><code>${fmtUsToSec(rationalToUs(r.at))}</code></td>
                    <td><span class="nav-badge">${escHtml(r.kind)}</span></td>
                    <td>${escHtml(r.text)}${r.evidence ? `<div class="muted">依据：${escHtml(r.evidence)}</div>` : ""}</td>
                    <td>${r.decision ? `<span class="status-tag ok">${escHtml(r.decision)}</span>` : `<span class="status-tag warn">待复核</span>`}</td>
                    <td>
                      ${!r.decision ? `<button class="btn btn-sm" onclick="resolveCodexShotReview(${jsArg(r.id)})">确认通过</button>` : ""}
                      <button class="btn btn-sm" onclick="removeCodexShotReview(${jsArg(r.id)})">移除</button>
                    </td>
                  </tr>`
                  )
                  .join("") || `<tr><td colspan="5" class="muted">暂无待复核镜头标记</td></tr>`
              }
            </tbody>
          </table>
        </div>
      </div>

      <div style="display:flex;flex-direction:column;gap:14px;">
        <div class="card">
          <h3>💳 Codex 算力结算回执流水</h3>
          <div style="max-height:420px;overflow-y:auto;">
            ${
              (proj.codexLogs || [])
                .map(
                  (l) => `
                <div style="padding:8px 0;border-bottom:1px dashed var(--border);font-size:12.5px;">
                  <div style="display:flex;justify-content:space-between;">
                    <strong>${escHtml(l.instruction)}</strong>
                    <span class="status-tag ${l.status === "refunded" ? "err" : "ok"}">${escHtml(l.status)}</span>
                  </div>
                  <div class="muted" style="margin-top:4px;">${escHtml(l.summary)}</div>
                  <div class="muted" style="margin-top:2px;">实扣：${fmtPoints(l.chargedMicros)} 积分 · 退回：${fmtPoints(l.refundedMicros)} 积分</div>
                </div>`
                )
                .join("") || `<div class="muted">执行任一 Codex 指令后在此查看预扣与实结回执</div>`
            }
          </div>
        </div>
      </div>
    </div>
  `;
}

window.runCodexPreset = async (preset, useByokOverride) => {
  const useByok = useByokOverride || Boolean(document.getElementById("codexByokCb")?.checked);
  try {
    const res = await api("/api/v1/editing/codex/execute", {
      method: "POST",
      body: JSON.stringify({
        projectId: editState.activeProject.id,
        preset,
        useByok,
      }),
    });
    editState.activeProject = res.project;
    await refreshMembership();
    toast(`✅ ${res.record.summary}`);
  } catch (e) {
    await refreshMembership();
    toast("⚠ " + e.message);
  }
  renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
};

window.submitCodexInstruction = async () => {
  const instruction = document.getElementById("codexPromptInput").value.trim();
  const useByok = Boolean(document.getElementById("codexByokCb")?.checked);
  if (!instruction) return toast("请输入自然语言剪辑指令");
  try {
    const res = await api("/api/v1/editing/codex/execute", {
      method: "POST",
      body: JSON.stringify({
        projectId: editState.activeProject.id,
        instruction,
        useByok,
      }),
    });
    editState.activeProject = res.project;
    await refreshMembership();
    toast(`✅ ${res.record.summary}`);
    renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
  } catch (e) {
    await refreshMembership();
    toast(e.message);
  }
};

window.submitCodexDuplicateResolve = async () => {
  const firstClipId = document.getElementById("dupFirstSelect").value;
  const alternateClipId = document.getElementById("dupAltSelect").value;
  const keepChoice = document.getElementById("dupKeepSelect").value;
  const evidence = document.getElementById("dupEvidenceInput").value.trim();
  const keepClipId = keepChoice === "first" ? firstClipId : alternateClipId;
  try {
    const res = await api("/api/v1/editing/codex/resolve-duplicate", {
      method: "POST",
      body: JSON.stringify({
        projectId: editState.activeProject.id,
        firstClipId,
        alternateClipId,
        keepClipId,
        evidence,
      }),
    });
    editState.activeProject = res.project;
    toast(`✅ 已保留【${res.decision.keptName}】并移除重复候选【${res.decision.discardedName}】`);
    renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
  } catch (e) {
    toast(e.message);
  }
};

window.addCodexShotReview = async () => {
  const kind = document.getElementById("srKindSelect").value;
  const atFrames = Number(document.getElementById("srAtFramesInput").value || 0);
  const description = document.getElementById("srTextInput").value.trim();
  try {
    const res = await api("/api/v1/editing/codex/shot-review", {
      method: "POST",
      body: JSON.stringify({ projectId: editState.activeProject.id, action: "add", kind, atFrames, description }),
    });
    editState.activeProject = res.project;
    renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
  } catch (e) {
    toast(e.message);
  }
};

window.resolveCodexShotReview = async (reviewId) => {
  try {
    const res = await api("/api/v1/editing/codex/shot-review", {
      method: "POST",
      body: JSON.stringify({ projectId: editState.activeProject.id, action: "resolve", reviewId, decision: "resolved", evidence: "人工逐帧复核确认衔接顺畅" }),
    });
    editState.activeProject = res.project;
    renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
  } catch (e) {
    toast(e.message);
  }
};

window.removeCodexShotReview = async (reviewId) => {
  try {
    const res = await api("/api/v1/editing/codex/shot-review", {
      method: "POST",
      body: JSON.stringify({ projectId: editState.activeProject.id, action: "remove", reviewId }),
    });
    editState.activeProject = res.project;
    renderCodexEdit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "codex-edit"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 3. 剧集粗剪 · 含海外漫剧双模 (drama-roughcut)
// =========================================================================
async function renderDramaRoughCut(vp, tool) {
  const mode = editState.roughCutMode || "domestic";
  const sess = editState.roughCutSession;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="seg-tabs">
      <button class="${mode === "domestic" ? "active" : ""}" onclick="switchRoughCutMode('domestic')">🇨🇳 普通短剧粗剪 (章节自然排序 + 7.2分镜台词提取)</button>
      <button class="${mode === "overseas" ? "active" : ""}" onclick="switchRoughCutMode('overseas')">🌍 海外漫剧双模 (英音中字 / 中英双语对照稿对齐)</button>
    </div>

    <div class="edit-split-layout">
      <div class="card">
        <h3>🎞 ${mode === "overseas" ? "海外漫剧双语粗剪配置" : "7.2 分镜剧本智能粗剪配置"}</h3>
        <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:10px;">
          <div class="form-row">
            <label>剧集粗剪名称</label>
            <input id="rcTitleInput" class="input-field" value="${mode === "overseas" ? "FrostCrown_Ep04_双语粗剪" : "风雪破庙_第04集粗剪"}" />
          </div>
          <div class="form-row">
            <label>章节素材目录 (自然章节排序)</label>
            <input id="rcMediaDirInput" class="input-field" value="media" />
          </div>
          <div class="form-row">
            <label>目标画幅 (全比例支持)</label>
            <select id="rcRatioSelect" class="input-field">
              <option value="9:16">9:16 竖屏</option>
              <option value="16:9">16:9 横屏</option>
              <option value="4:5">4:5 海外投流</option>
              <option value="1:1">1:1 方形</option>
            </select>
          </div>
        </div>

        <div class="form-row">
          <label>${mode === "overseas" ? "中英双语对照稿 (自动过滤 [On-screen text] 与动作括号)" : "7.2 分镜剧本原文 (自动排除【屏幕字/道具字】与音效括号)"}</label>
          <textarea id="rcScriptTextarea" class="input-field" rows="7">${escHtml(editState.roughCutScriptText)}</textarea>
        </div>

        <div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;">
          <button class="btn btn-sm" onclick="executeRoughCutJob(true, false)">🔍 免费预检章节排序与台词提取</button>
          <button class="btn btn-primary btn-sm" onclick="executeRoughCutJob(false, false)">✨ 执行 AI 粗剪对齐 (ai_roughcut · 15积分)</button>
          <button class="btn btn-sm" onclick="executeRoughCutJob(false, true)" title="模拟部分ASR缺失/重叠以验证待核对复核队列">⚠ 模拟 ASR 异常核验复核队列</button>
        </div>
      </div>

      <div class="card">
        <h3>📋 扫描章节自然排序结果</h3>
        <p class="muted" style="margin-top:0;">主章（如 <code>第4章</code>）严格排在续章（<code>4-1</code>、<code>4-2</code>、<code>4-10</code>）之前，<code>-2</code> 严格排在 <code>-10</code> 之前：</p>
        ${
          sess && (sess.chapters || []).length > 0
            ? `<ol style="margin:6px 0;padding-left:20px;font-size:13px;">${sess.chapters.map((c) => `<li><code>${escHtml(c)}</code></li>`).join("")}</ol>`
            : `<div class="muted">点击「预检」或「执行 AI 粗剪」查看扫描排序结果</div>`
        }
        ${
          sess
            ? `
          <div style="margin-top:12px;padding-top:10px;border-top:1px solid var(--border);display:flex;flex-wrap:wrap;gap:8px;">
            <button class="btn btn-primary btn-sm" onclick="transferRoughCutToTimeline(${jsArg(sess.id)}, true)">✂ 转入花花剪辑时间线并导出草稿</button>
          </div>
        `
            : ""
        }
      </div>
    </div>

    ${
      sess
        ? `
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;margin-top:14px;">
        <div class="card">
          <h3>✅ 已对齐字幕轴线 (${(sess.alignedItems || []).length} 条)</h3>
          <table class="table-clean">
            <thead><tr><th>行号</th><th>角色</th><th>对白内容</th><th>时间区间 (ms)</th></tr></thead>
            <tbody>
              ${
                (sess.alignedItems || [])
                  .map(
                    (a) => `
                  <tr>
                    <td>#${a.lineIndex}</td>
                    <td>${escHtml(a.speaker || "-")}</td>
                    <td><strong>${escHtml(a.textZh || "")}</strong>${a.textEn ? `<div class="muted">${escHtml(a.textEn)}</div>` : ""}</td>
                    <td><code>${a.startMs} ~ ${a.endMs} ms</code></td>
                  </tr>`
                  )
                  .join("") || `<tr><td colspan="4" class="muted">暂无已对齐项</td></tr>`
              }
            </tbody>
          </table>
        </div>

        <div class="card" style="border-color:#d97706;">
          <h3>⚠ 待核对异常复核列表 (${(sess.reviewItems || []).filter((r) => !r.resolved).length} 条 · 绝不伪造重叠字幕)</h3>
          <table class="table-clean">
            <thead><tr><th>行号</th><th>待核对台词 & 异常原因</th><th>人工指定毫秒并放行</th></tr></thead>
            <tbody>
              ${
                (sess.reviewItems || [])
                  .filter((r) => !r.resolved)
                  .map(
                    (r, idx) => `
                  <tr>
                    <td>#${r.lineIndex}</td>
                    <td>
                      <strong>${escHtml(r.textZh || r.textEn)}</strong>
                      <div class="muted" style="color:#b45309;">[${escHtml(r.reasonCode)}] ${escHtml(r.reasonDetail)}</div>
                    </td>
                    <td>
                      <div style="display:flex;gap:4px;">
                        <input id="rcFixStart_${idx}" type="number" class="input-field" style="width:76px;padding:3px 5px;" value="${Number(r.suggestedMs || 2200) + idx * 1500}" />
                        <input id="rcFixEnd_${idx}" type="number" class="input-field" style="width:76px;padding:3px 5px;" value="${Number(r.suggestedMs || 2200) + idx * 1500 + 1200}" />
                        <button class="btn btn-sm" onclick="confirmRoughCutReview(${jsArg(sess.id)}, ${jsArg(r.id)}, ${idx})">确认</button>
                      </div>
                    </td>
                  </tr>`
                  )
                  .join("") || `<tr><td colspan="3" class="muted">🎉 当前全部对白均已精准对齐，无异常待核对项</td></tr>`
              }
            </tbody>
          </table>
        </div>
      </div>
    `
        : ""
    }
  `;
}

window.switchRoughCutMode = (mode) => {
  editState.roughCutMode = mode;
  if (mode === "overseas") {
    editState.roughCutScriptText =
      "Shot 01\n[On-screen text: Forbidden Temple]\nWho dares hide outside in the snowstorm? Hand over the Frost Crown! | 是谁敢在风雪门外藏头露尾？交出寒冰王冠！\nShot 02\n(gasps) His power surged 3.14 times! Don't blink! | 他的战力暴涨了3.14倍！千万别眨眼！\nShot 03\nStep back in three breaths, or face my blade! | 三息之内退下，否则剑下无情！";
  } else {
    editState.roughCutScriptText =
      "镜号 7.2-01\n【屏幕字：大乾禁地·风雪古庙】\n萧寒：（拔剑音效）是谁在门外装神弄鬼？交出寒冰之冠！\n镜号 7.2-02\n【道具字：玄铁令牌】\n苏晚（内心）：他战力竟然飙升了3.14倍！（倒吸凉气）\n镜号 7.2-03\n夜枭：三息之内不退，休怪剑下无情！";
  }
  renderDramaRoughCut(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "drama-roughcut"));
};

window.executeRoughCutJob = async (inspectOnly, withAnomalyDemo) => {
  editState.roughCutScriptText = document.getElementById("rcScriptTextarea").value;
  const payload = {
    mode: editState.roughCutMode,
    title: document.getElementById("rcTitleInput").value.trim(),
    mediaDir: document.getElementById("rcMediaDirInput").value.trim(),
    ratio: document.getElementById("rcRatioSelect").value,
    scriptText: editState.roughCutScriptText,
    inspectOnly: Boolean(inspectOnly),
  };
  if (withAnomalyDemo) {
    payload.asrCues = [
      { index: 1, startMs: 0, endMs: 2100, confidence: 0.96 },
      { index: 2, startMs: 1600, endMs: 3200, confidence: 0.91 }, // deliberate overlap -> isolated to ReviewItems!
    ];
  }
  try {
    const res = await api("/api/v1/editing/roughcut/run", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    editState.roughCutSession = res.session;
    if (!inspectOnly) await refreshMembership();
    toast(inspectOnly ? "✅ 章节自然排序与 7.2 台词预检完成" : `✅ 粗剪对齐完成 (${res.billingStatus})`);
    renderDramaRoughCut(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "drama-roughcut"));
  } catch (e) {
    toast(e.message);
  }
};

window.confirmRoughCutReview = async (sessionId, reviewId, idx) => {
  const startMs = Number(document.getElementById(`rcFixStart_${idx}`).value || 0);
  const endMs = Number(document.getElementById(`rcFixEnd_${idx}`).value || 1000);
  try {
    const res = await api("/api/v1/editing/roughcut/review-fix", {
      method: "POST",
      body: JSON.stringify({ sessionId, reviewId, startMs, endMs }),
    });
    editState.roughCutSession = res.session;
    toast("✅ 已核对确认并并入正式字幕轨");
    renderDramaRoughCut(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "drama-roughcut"));
  } catch (e) {
    toast(e.message);
  }
};

window.transferRoughCutToTimeline = async (sessionId, alsoExport) => {
  try {
    const res = await api("/api/v1/editing/roughcut/transfer", {
      method: "POST",
      body: JSON.stringify({ sessionId, exportDraftDir: alsoExport ? "drafts" : "" }),
    });
    if (res.project) editState.activeProject = res.project;
    toast("✅ 已生成帧精确时间线工程及剪映 6.0.1 草稿，正在跳转花花剪辑…");
    navigateTo("huahua-edit");
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 4. 剧集制作工作流 (production-workflow) · 四任务自由组合 + 真实比例保留 + 断点续作
// =========================================================================
async function renderProductionWorkflow(vp, tool) {
  const f = editState.workflowFields;
  try {
    const primaryOut = f.makeSplit ? f.splitOutputDir : f.coverStrategy === "generate" ? f.coversOutputDir : f.trailer ? f.trailerOutputDir : f.promoteOutputDir;
    const cpRes = await api(`/api/v1/editing/workflow/checkpoint?outputDir=${encodeURIComponent(primaryOut)}`);
    editState.workflowCheckpoint = cpRes.checkpoint;
  } catch (_) {}
  const cp = editState.workflowCheckpoint;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="edit-header-bar">
      <div>
        <h3 style="margin:0;">🏭 ${escHtml(tool.name)} · 分集 / 封面 / 预告 / 推剧一体化流水线</h3>
        <div class="muted" style="margin-top:3px;">
          已根治历史比例覆盖 Bug：<code>trailerRatio</code> 与 <code>promoteRatio</code> 100% 严格按您所选比例与 2K 画布执行，中断自动持久化 <code>花花制作续作.json</code>！
        </div>
      </div>
      <div style="display:flex;gap:8px;flex-wrap:wrap;">
        <button class="btn btn-sm" onclick="startWorkflowRun(false, 2)" title="执行2步后模拟中断保存 花花制作续作.json">⏸ 模拟中途断点保存</button>
        ${
          cp && cp.canResume
            ? `<button class="btn btn-primary btn-sm" onclick="startWorkflowRun(true, 0)">▶ 断点继续完成 (${cp.completedCount}/${cp.totalCount})</button>`
            : ""
        }
        <button class="btn btn-primary btn-sm" onclick="startWorkflowRun(false, 0)">🚀 开始全套制作</button>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <div style="display:grid;grid-template-columns:repeat(4,1fr);gap:10px;">
        <div class="form-row">
          <label>剧名 (用于 剧名-第X集 命名)</label>
          <input id="wfTitle" class="input-field" value="${escHtml(f.title)}" />
        </div>
        <div class="form-row">
          <label>原视频目录</label>
          <input id="wfInputDir" class="input-field" value="${escHtml(f.inputDir)}" />
        </div>
        <div class="form-row">
          <label>制作集数</label>
          <input id="wfEpCount" type="number" min="1" max="200" class="input-field" value="${Number(f.episodeCount)}" />
        </div>
        <div class="form-row">
          <label>主成片画幅 & 2K 超清</label>
          <div style="display:flex;gap:6px;align-items:center;">
            <select id="wfSplitRatio" class="input-field">
              ${["9:16", "16:9", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}" ${f.splitRatio === r ? "selected" : ""}>${r}</option>`).join("")}
            </select>
            <label style="white-space:nowrap;font-size:12px;"><input type="checkbox" id="wfQuality2k" ${f.quality2k ? "checked" : ""} /> 2K</label>
          </div>
        </div>
      </div>
    </div>

    <div class="wf-lane-grid">
      <div class="wf-lane-card ${f.makeSplit ? "enabled" : ""}">
        <label style="font-weight:800;font-size:14px;cursor:pointer;">
          <input type="checkbox" id="wfMakeSplit" ${f.makeSplit ? "checked" : ""} /> 1. 分集成片裁剪
        </label>
        <div class="form-row" style="margin-top:8px;">
          <label>分集规则模式</label>
          <select id="wfSplitMode" class="input-field">
            <option value="firstTen" ${f.splitMode === "firstTen" ? "selected" : ""}>前 10 集加长模式 (firstTen)</option>
            <option value="legacy" ${f.splitMode === "legacy" ? "selected" : ""}>常规 60~75s 分集 (legacy)</option>
          </select>
        </div>
        <div class="form-row">
          <label>第 2~10 集最短时长档位</label>
          <select id="wfFirstTenMin" class="input-field">
            <option value="120" ${Number(f.firstTenMin) === 120 ? "selected" : ""}>120 秒 (2分钟以上)</option>
            <option value="150" ${Number(f.firstTenMin) === 150 ? "selected" : ""}>150 秒 (2分半以上)</option>
          </select>
        </div>
        <div class="form-row">
          <label>分集输出位置</label>
          <input id="wfSplitOut" class="input-field" value="${escHtml(f.splitOutputDir)}" />
        </div>
      </div>

      <div class="wf-lane-card ${f.coverStrategy !== "skip" ? "enabled" : ""}">
        <div style="font-weight:800;font-size:14px;margin-bottom:8px;">2. 剧集封面方案</div>
        <div class="form-row">
          <label>封面处理方式</label>
          <select id="wfCoverStrategy" class="input-field">
            <option value="generate" ${f.coverStrategy === "generate" ? "selected" : ""}>自动生成编号剧集封面</option>
            <option value="existing" ${f.coverStrategy === "existing" ? "selected" : ""}>使用已有编号封面文件夹</option>
            <option value="skip" ${f.coverStrategy === "skip" ? "selected" : ""}>不加剧集封面（仅裁剪）</option>
          </select>
        </div>
        <div class="form-row">
          <label>已有编号封面目录 (选第二项时生效)</label>
          <input id="wfExistingCoversDir" class="input-field" value="${escHtml(f.existingCoversDir)}" />
        </div>
        <div class="form-row">
          <label>生成封面输出位置</label>
          <input id="wfCoversOut" class="input-field" value="${escHtml(f.coversOutputDir)}" />
        </div>
      </div>

      <div class="wf-lane-card ${f.trailer ? "enabled" : ""}">
        <label style="font-weight:800;font-size:14px;cursor:pointer;">
          <input type="checkbox" id="wfTrailer" ${f.trailer ? "checked" : ""} /> 3. 预告片混剪
        </label>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;margin-top:8px;">
          <div class="form-row">
            <label>预告比例 (真实保留)</label>
            <select id="wfTrailerRatio" class="input-field">
              ${["16:9", "9:16", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}" ${f.trailerRatio === r ? "selected" : ""}>${r}</option>`).join("")}
            </select>
          </div>
          <div class="form-row">
            <label>生成条数</label>
            <input id="wfTrailerCount" type="number" min="1" max="50" class="input-field" value="${Number(f.trailerCount)}" />
          </div>
        </div>
        <div class="form-row">
          <label>最短时长 (秒)</label>
          <input id="wfTrailerMin" type="number" min="5" max="600" class="input-field" value="${Number(f.trailerMinSec)}" />
        </div>
        <div class="form-row">
          <label>预告片输出位置</label>
          <input id="wfTrailerOut" class="input-field" value="${escHtml(f.trailerOutputDir)}" />
        </div>
      </div>

      <div class="wf-lane-card ${f.promote ? "enabled" : ""}">
        <label style="font-weight:800;font-size:14px;cursor:pointer;">
          <input type="checkbox" id="wfPromote" ${f.promote ? "checked" : ""} /> 4. 推剧高光视频
        </label>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;margin-top:8px;">
          <div class="form-row">
            <label>推剧比例 (真实保留)</label>
            <select id="wfPromoteRatio" class="input-field">
              ${["16:9", "9:16", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}" ${f.promoteRatio === r ? "selected" : ""}>${r}</option>`).join("")}
            </select>
          </div>
          <div class="form-row">
            <label>生成条数</label>
            <input id="wfPromoteCount" type="number" min="1" max="50" class="input-field" value="${Number(f.promoteCount)}" />
          </div>
        </div>
        <div class="form-row">
          <label>最短时长 (秒)</label>
          <input id="wfPromoteMin" type="number" min="5" max="600" class="input-field" value="${Number(f.promoteMinSec)}" />
        </div>
        <div class="form-row">
          <label>推剧视频输出位置</label>
          <input id="wfPromoteOut" class="input-field" value="${escHtml(f.promoteOutputDir)}" />
        </div>
      </div>
    </div>

    ${
      cp && cp.status && cp.status !== "none"
        ? `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
          <h3>📍 工作流进度与断点存档 (<code>${escHtml(cp.checkpointPath)}</code>)</h3>
          <span class="status-tag ${cp.canResume ? "warn" : "ok"}">${cp.canResume ? `⏸ 已中断可续作 (${cp.completedCount}/${cp.totalCount})` : `✅ 全部完成 (${cp.completedCount}/${cp.totalCount})`}</span>
        </div>
        <div class="muted" style="margin-bottom:8px;">
          实效预告比例：<code>${escHtml(cp.trailerRatio)}</code> · 实效推剧比例：<code>${escHtml(cp.PromoteRatio || cp.promoteRatio)}</code> · 2K模式：<code>${cp.quality2k ? "开启" : "关闭"}</code>
        </div>
        <table class="table-clean">
          <thead><tr><th>通道</th><th>制作项说明</th><th>实效画幅与分辨率</th><th>输出路径</th><th>状态</th></tr></thead>
          <tbody>
            ${(cp.steps || [])
              .map(
                (st) => `
              <tr>
                <td><code>${escHtml(st.lane)}</code></td>
                <td><strong>${escHtml(st.label)}</strong></td>
                <td><code>${escHtml(st.ratio)} (${st.width}x${st.height})</code></td>
                <td><code>${escHtml(st.outputPath)}</code></td>
                <td>${st.completed ? `<span class="status-tag ok">已完成</span>` : `<span class="status-tag warn">待续作</span>`}</td>
              </tr>`
              )
              .join("")}
          </tbody>
        </table>
      </div>
    `
        : ""
    }
  `;
}

window.startWorkflowRun = async (resume, interruptAfterSteps) => {
  const strategy = document.getElementById("wfCoverStrategy").value;
  const f = {
    title: document.getElementById("wfTitle").value.trim(),
    inputDir: document.getElementById("wfInputDir").value.trim(),
    episodeCount: Number(document.getElementById("wfEpCount").value || 3),
    splitRatio: document.getElementById("wfSplitRatio").value,
    quality2k: document.getElementById("wfQuality2k").checked,
    makeSplit: document.getElementById("wfMakeSplit").checked,
    splitMode: document.getElementById("wfSplitMode").value,
    firstTenMin: Number(document.getElementById("wfFirstTenMin").value || 150),
    splitOutputDir: document.getElementById("wfSplitOut").value.trim(),
    coverStrategy: strategy,
    makeCovers: strategy === "generate",
    useExistingCovers: strategy === "existing",
    skipEpisodeCover: strategy === "skip",
    existingCoversDir: document.getElementById("wfExistingCoversDir").value.trim(),
    coversOutputDir: document.getElementById("wfCoversOut").value.trim(),
    trailer: document.getElementById("wfTrailer").checked,
    trailerRatio: document.getElementById("wfTrailerRatio").value,
    trailerCount: Number(document.getElementById("wfTrailerCount").value || 1),
    trailerMinSec: Number(document.getElementById("wfTrailerMin").value || 15),
    trailerMaxSec: Number(document.getElementById("wfTrailerMin").value || 15) + 15,
    trailerMode: "fixed",
    trailerOutputDir: document.getElementById("wfTrailerOut").value.trim(),
    promote: document.getElementById("wfPromote").checked,
    promoteRatio: document.getElementById("wfPromoteRatio").value,
    promoteCount: Number(document.getElementById("wfPromoteCount").value || 1),
    promoteMinSec: Number(document.getElementById("wfPromoteMin").value || 20),
    promoteMaxSec: Number(document.getElementById("wfPromoteMin").value || 20) + 20,
    promoteMode: "range",
    promoteOutputDir: document.getElementById("wfPromoteOut").value.trim(),
    resume: Boolean(resume),
    interruptAfterSteps: Number(interruptAfterSteps || 0),
  };
  editState.workflowFields = f;
  try {
    const res = await api("/api/v1/editing/workflow/run", {
      method: "POST",
      body: JSON.stringify(f),
    });
    editState.workflowCheckpoint = res.checkpoint;
    toast(
      res.checkpoint.canResume
        ? `⏸ 已保存断点续作文件 花花制作续作.json (${res.checkpoint.completedCount}/${res.checkpoint.totalCount})，点击「断点继续完成」即可接续！`
        : `✅ 剧集制作工作流全部完成 (${res.checkpoint.completedCount}/${res.checkpoint.totalCount})`
    );
    renderProductionWorkflow(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "production-workflow"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 5. 智能混剪 (smart-mix) · SHA-256 指纹去重 + 节奏卡点混剪方案
// =========================================================================
async function renderSmartMix(vp, tool) {
  const res = editState.smartMixResult;
  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>🔀 ${escHtml(tool.name)} · 多素材内容指纹去重与节奏卡点编排</h3>
      <div style="display:grid;grid-template-columns:repeat(5,1fr);gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>素材池目录</label>
          <input id="smMediaDir" class="input-field" value="media" />
        </div>
        <div class="form-row">
          <label>卡点音乐路径 (可选)</label>
          <input id="smMusicPath" class="input-field" value="media/bgm_epic.wav" />
        </div>
        <div class="form-row">
          <label>混剪策略</label>
          <select id="smMixMode" class="input-field">
            <option value="beat_sync">🥁 音乐节奏卡点 (Beat Sync)</option>
            <option value="highlight">🔥 高光优先排序</option>
            <option value="sequential">📑 章节顺序混剪</option>
          </select>
        </div>
        <div class="form-row">
          <label>时长模式与目标秒数</label>
          <div style="display:flex;gap:5px;">
            <select id="smDurMode" class="input-field">
              <option value="fixed">固定时长</option>
              <option value="range">区间时长</option>
              <option value="free">高光占比%</option>
            </select>
            <input id="smTargetSec" type="number" min="2" max="600" class="input-field" style="width:78px;" value="6" />
          </div>
        </div>
        <div class="form-row">
          <label>导出画幅 & 方案套数</label>
          <div style="display:flex;gap:5px;">
            <select id="smRatio" class="input-field">
              ${["9:16", "16:9", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}">${r}</option>`).join("")}
            </select>
            <input id="smVariants" type="number" min="1" max="10" class="input-field" style="width:66px;" value="3" />
          </div>
        </div>
      </div>
      <div style="display:flex;gap:8px;margin-top:6px;">
        <button class="btn btn-primary btn-sm" onclick="runSmartMixPlan(false)">✨ 生成去重混剪方案</button>
        <button class="btn btn-sm" onclick="runSmartMixPlan(true)">✂ 生成并一键转入花花剪辑时间线 + 剪映草稿</button>
      </div>
    </div>

    ${
      res
        ? `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;">
          <h3>📊 混剪编排结果（独立有效素材 ${res.uniqueMediaCount} 个 · 指纹去重剔除 ${res.deduplicatedCount} 个 · 节拍点 ${res.beatsDetectedCount} 处）</h3>
        </div>
        ${
          (res.removedDuplicates || []).length > 0
            ? `<div class="muted" style="margin-bottom:10px;">🧹 已去重剔除：${res.removedDuplicates.map(escHtml).join("；")}</div>`
            : ""
        }
        <div class="grid-cards">
          ${(res.variants || [])
            .map(
              (v) => `
            <div class="card" style="background:var(--surface);">
              <div style="display:flex;justify-content:space-between;align-items:center;">
                <strong>方案 #${v.variantIndex} (${escHtml(v.ratio)})</strong>
                <span class="nav-badge">共 ${v.totalSec}s · ${(v.clips || []).length} 段</span>
              </div>
              <div style="margin-top:8px;font-size:12px;">
                ${(v.clips || [])
                  .map((c, idx) => `<div>${idx + 1}. <code>${escHtml(c.mediaName)}</code> [${c.startSec}s + ${c.durationSec}s] · 评分 ${c.score}</div>`)
                  .join("")}
              </div>
            </div>`
            )
            .join("")}
        </div>
      </div>
    `
        : ""
    }
  `;
}

window.runSmartMixPlan = async (transferAndExport) => {
  const durMode = document.getElementById("smDurMode").value;
  const targetSec = Number(document.getElementById("smTargetSec").value || 6);
  try {
    const res = await api("/api/v1/editing/smart-mix/plan", {
      method: "POST",
      body: JSON.stringify({
        mediaDir: document.getElementById("smMediaDir").value.trim(),
        musicPath: document.getElementById("smMusicPath").value.trim(),
        mixMode: document.getElementById("smMixMode").value,
        durationMode: durMode,
        targetSec,
        minSec: Math.max(2, targetSec - 2),
        maxSec: targetSec + 4,
        highlightPercent: 60,
        ratio: document.getElementById("smRatio").value,
        variantCount: Number(document.getElementById("smVariants").value || 3),
        createEditProject: Boolean(transferAndExport),
        exportDraftDir: transferAndExport ? "drafts" : "",
      }),
    });
    editState.smartMixResult = res;
    if (transferAndExport && res.project) {
      editState.activeProject = res.project;
      toast("✅ 混剪方案已转入花花剪辑并生成剪映草稿！");
      return navigateTo("huahua-edit");
    }
    toast(`✅ 已生成 ${(res.variants || []).length} 套互不重复的混剪方案`);
    renderSmartMix(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "smart-mix"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 6. 剪映一键处理 · 适配 6.0.1 (jianying-batch)
// =========================================================================
async function renderJianyingBatch(vp, tool) {
  if (editState.batchDrafts.length === 0) {
    try {
      const scan = await api("/api/v1/editing/jianying-batch/scan?draftsRoot=drafts");
      editState.batchDrafts = scan.drafts || [];
    } catch (_) {}
  }

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>🎯 ${escHtml(tool.name)} · 适配剪映 6.0.1 草稿体检、素材重定位与字幕统调</h3>
      <div style="display:flex;gap:8px;margin:10px 0;">
        <input id="jbRootInput" class="input-field" value="drafts" placeholder="剪映草稿根目录 (如 drafts)" />
        <button class="btn btn-sm" onclick="scanJianyingBatchDrafts()">🔍 扫描草稿目录体检</button>
      </div>

      <div style="display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>缺失素材旧路径前缀 (可选)</label>
          <input id="jbOldPrefix" class="input-field" placeholder="例如 E:/旧盘素材" />
        </div>
        <div class="form-row">
          <label>批量重定位新素材夹</label>
          <input id="jbNewMediaDir" class="input-field" value="media" />
        </div>
        <div class="form-row">
          <label>统一画面缩放% / 原声增益dB</label>
          <div style="display:flex;gap:6px;">
            <input id="jbScalePct" type="number" class="input-field" value="105" title="画面统一缩放%" />
            <input id="jbGainDb" type="number" class="input-field" value="8" title="原声增益dB" />
          </div>
        </div>
        <div class="form-row">
          <label>统一字幕字号 & 批量画幅</label>
          <div style="display:flex;gap:6px;">
            <input id="jbFontSize" type="number" class="input-field" value="9" />
            <select id="jbRatio" class="input-field">
              <option value="">保持原画幅</option>
              ${["9:16", "16:9", "4:5", "1:1", "4:3"].map((r) => `<option value="${r}">${r}</option>`).join("")}
            </select>
          </div>
        </div>
      </div>

      <div style="display:flex;gap:16px;align-items:center;margin-top:8px;">
        <label style="cursor:pointer;"><input type="checkbox" id="jbBackupCb" checked /> 修改前自动生成安全备份</label>
        <label style="cursor:pointer;"><input type="checkbox" id="jbCleanSubCb" checked /> 批量字幕去标点及小数点转“点/point”</label>
        <button class="btn btn-primary btn-sm" onclick="applyJianyingBatchAction()">⚡ 一键批量执行处理</button>
      </div>
    </div>

    <div class="card">
      <h3>📋 草稿扫描体检列表 (${editState.batchDrafts.length} 份)</h3>
      <table class="table-clean">
        <thead><tr><th>草稿名称</th><th>画幅 / 分辨率</th><th>时长</th><th>轨道片段 (视/音/字)</th><th>缺失在用素材</th><th>锁状态</th></tr></thead>
        <tbody>
          ${
            editState.batchDrafts
              .map(
                (d) => `
              <tr>
                <td><strong>${escHtml(d.draftName)}</strong><div class="muted"><code>${escHtml(d.draftPath)}</code></div></td>
                <td><code>${escHtml(d.ratio)} (${d.width}x${d.height})</code></td>
                <td>${fmtUsToSec(d.durationUs)}</td>
                <td>${d.videoSegments} / ${d.audioSegments} / ${d.subtitleSegments}</td>
                <td>${
                  d.missingInUseCount > 0
                    ? `<span class="status-tag err">缺 ${d.missingInUseCount} 项</span>`
                    : `<span class="status-tag ok">素材完整</span>`
                }</td>
                <td>${d.locked ? `<span class="status-tag err">🔒 已锁定</span>` : `<span class="status-tag ok">可安全读写</span>`}</td>
              </tr>`
              )
              .join("") || `<tr><td colspan="6" class="muted">未扫描到草稿，可先点击顶部「一键初始化测试样片与母稿」</td></tr>`
          }
        </tbody>
      </table>
    </div>
  `;
}

window.scanJianyingBatchDrafts = async () => {
  try {
    const root = document.getElementById("jbRootInput").value.trim();
    const res = await api(`/api/v1/editing/jianying-batch/scan?draftsRoot=${encodeURIComponent(root)}`);
    editState.batchDrafts = res.drafts || [];
    toast(`已扫描到 ${editState.batchDrafts.length} 份剪映草稿`);
    renderJianyingBatch(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "jianying-batch"));
  } catch (e) {
    toast(e.message);
  }
};

window.applyJianyingBatchAction = async () => {
  try {
    const root = document.getElementById("jbRootInput").value.trim();
    const res = await api("/api/v1/editing/jianying-batch/apply", {
      method: "POST",
      body: JSON.stringify({
        draftsRoot: root,
        createBackup: document.getElementById("jbBackupCb").checked,
        cleanSubtitles: document.getElementById("jbCleanSubCb").checked,
        relocateOldPrefix: document.getElementById("jbOldPrefix").value.trim(),
        relocateNewDir: document.getElementById("jbNewMediaDir").value.trim(),
        uniformScalePct: Number(document.getElementById("jbScalePct").value || 105),
        voiceGainDb: Number(document.getElementById("jbGainDb").value || 8),
        unifiedFontSize: Number(document.getElementById("jbFontSize").value || 9),
        targetRatio: document.getElementById("jbRatio").value,
        allowWhileRunning: false,
      }),
    });
    editState.batchLastResult = res.result;
    toast(`✅ 批处理完成：更新 ${res.result.processedCount} 份草稿，重定位素材 ${res.result.relocatedCount} 处，清洗字幕 ${res.result.cleanedSubtitles} 条`);
    await scanJianyingBatchDrafts();
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 7. 剪映草稿分集 (jianying-draft-split) · 接缝扫描 + 1-2续段合并 + 核对表拆分
// =========================================================================
async function renderJianyingDraftSplit(vp, tool) {
  const sp = editState.splitInspect;
  const ex = editState.splitExecResult;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>📂 ${escHtml(tool.name)} · 长母稿接缝扫描、首集续段合并与逐集草稿批量生成</h3>
      <div style="display:grid;grid-template-columns:1.5fr 1fr 1fr 1fr;gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>长合集母草稿路径</label>
          <input id="dsDraftDir" class="input-field" value="drafts/风雪长歌_合集母稿" />
        </div>
        <div class="form-row">
          <label>分集剧名</label>
          <input id="dsDramaTitle" class="input-field" value="风雪长歌" />
        </div>
        <div class="form-row">
          <label>前10集加长档位</label>
          <select id="dsFirstTenMin" class="input-field">
            <option value="0">常规 60~75s 分集</option>
            <option value="120">前10集 ≥120s</option>
            <option value="150">前10集 ≥150s</option>
          </select>
        </div>
        <div class="form-row">
          <label>分集草稿输出根目录</label>
          <input id="dsOutDir" class="input-field" value="drafts_split_out" />
        </div>
      </div>
      <div style="display:flex;gap:16px;align-items:center;margin-top:6px;">
        <label style="cursor:pointer;">
          <input type="checkbox" id="dsMergeEp1Cont" checked /> 自动合并首集与 <code>1-2</code> / <code>下半部分</code> 续段镜头
        </label>
        <button class="btn btn-sm" onclick="inspectDraftSplitPlan()">🔍 扫描镜头接缝并生成核对表</button>
        ${sp ? `<button class="btn btn-primary btn-sm" onclick="executeDraftSplitBatch()">✂ 按核对表批量生成独立剪映草稿</button>` : ""}
      </div>
    </div>

    ${
      sp
        ? `
      <div class="card" style="margin-bottom:14px;">
        <h3>📐 逐集切点可视化核对表（母稿总长 ${fmtUsToSec(sp.totalUs)} · 识别安全接缝 ${sp.seamCount} 处 · 可微调微秒边界）</h3>
        <table class="table-clean">
          <thead><tr><th>集数</th><th>起点 (μs)</th><th>终点 (μs)</th><th>单集时长</th><th>预检状态</th><th>切点判定说明</th></tr></thead>
          <tbody>
            ${(sp.episodes || [])
              .map(
                (ep, i) => `
              <tr>
                <td><strong>第 ${ep.episodeNumber} 集</strong></td>
                <td><input id="dsEpStart_${i}" type="number" class="input-field" style="width:135px;padding:3px 6px;" value="${ep.startUs}" /></td>
                <td><input id="dsEpEnd_${i}" type="number" class="input-field" style="width:135px;padding:3px 6px;" value="${ep.endUs}" /></td>
                <td><code>${Number(ep.durationSec || 0).toFixed(2)}s</code></td>
                <td><span class="status-tag ${ep.state === "预检通过" ? "ok" : "warn"}">${escHtml(ep.state)}</span></td>
                <td class="muted">${escHtml(ep.reason)}</td>
              </tr>`
              )
              .join("")}
          </tbody>
        </table>
      </div>
    `
        : ""
    }

    ${
      ex
        ? `
      <div class="card" style="border-color:var(--accent);">
        <h3>✅ 已批量生成 ${ex.generatedCount} 份独立剧集剪映草稿 (输出目录：<code>${escHtml(ex.outputRoot)}</code>)</h3>
        <div class="edit-chip-bar">${(ex.draftNames || []).map((n) => `<span class="nav-badge">${escHtml(n)}</span>`).join("")}</div>
      </div>
    `
        : ""
    }
  `;
}

window.inspectDraftSplitPlan = async () => {
  try {
    const res = await api("/api/v1/editing/draft-split/inspect", {
      method: "POST",
      body: JSON.stringify({
        draftDir: document.getElementById("dsDraftDir").value.trim(),
        mergeFirstContinuation: document.getElementById("dsMergeEp1Cont").checked,
        firstTenMinSec: Number(document.getElementById("dsFirstTenMin").value || 0),
        startEpisodeNumber: 1,
      }),
    });
    editState.splitInspect = res;
    toast(`✅ 母稿接缝扫描完成，规划为 ${(res.episodes || []).length} 集`);
    renderJianyingDraftSplit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "jianying-draft-split"));
  } catch (e) {
    toast(e.message);
  }
};

window.executeDraftSplitBatch = async () => {
  if (!editState.splitInspect) return;
  const episodes = (editState.splitInspect.episodes || []).map((ep, i) => {
    const startUs = Number(document.getElementById(`dsEpStart_${i}`).value || ep.startUs);
    const endUs = Number(document.getElementById(`dsEpEnd_${i}`).value || ep.endUs);
    return { ...ep, startUs, endUs, durationSec: (endUs - startUs) / 1000000 };
  });
  try {
    const res = await api("/api/v1/editing/draft-split/execute", {
      method: "POST",
      body: JSON.stringify({
        draftDir: document.getElementById("dsDraftDir").value.trim(),
        outputDir: document.getElementById("dsOutDir").value.trim(),
        dramaTitle: document.getElementById("dsDramaTitle").value.trim(),
        episodes,
        allowOverwrite: true,
      }),
    });
    editState.splitExecResult = res.result;
    toast(`✅ 成功拆分生成 ${res.result.generatedCount} 集独立剪映草稿`);
    renderJianyingDraftSplit(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "jianying-draft-split"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 8. 剪映草稿共享库 (jianying-draft-library) · SHA-256 清单 & .huahua-草稿回收
// =========================================================================
async function renderJianyingDraftLibrary(vp, tool) {
  if (!editState.libraryOverview) {
    try {
      editState.libraryOverview = await api("/api/v1/editing/draft-library/overview?draftsRoot=drafts");
    } catch (_) {
      editState.libraryOverview = { localDrafts: [], archivedItems: [], recycledItems: [] };
    }
  }
  const ov = editState.libraryOverview;
  const flt = editState.libraryFilter || "ALL";
  const localRows = (ov.localDrafts || []).filter((d) => flt === "ALL" || d.libraryStatus === flt);

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">🗄 ${escHtml(tool.name)} · 全文件 SHA-256 清单核验与安全草稿回收站</h3>
          <p class="muted" style="margin:4px 0 0;">缺素材草稿一律安全移入 <code>.huahua-草稿回收</code> 隔离目录，支持一键无损原位恢复，绝不误删任何原稿！</p>
        </div>
        <div style="display:flex;gap:8px;">
          <input id="dlRootInput" class="input-field" style="width:180px;" value="drafts" />
          <button class="btn btn-primary btn-sm" onclick="refreshDraftLibraryOverview()">🔄 扫描校验状态</button>
        </div>
      </div>

      <div class="edit-chip-bar" style="margin-top:10px;">
        ${["ALL", "新增", "已有同步", "待补素材", "缺在用素材"]
          .map(
            (st) => `<button class="btn btn-sm ${flt === st ? "btn-primary" : ""}" onclick="setDraftLibraryFilter(${jsArg(st)})">${st === "ALL" ? "全部状态" : escHtml(st)}</button>`
          )
          .join("")}
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>📁 工作区草稿状态清单 (${localRows.length} 份)</h3>
      <table class="table-clean">
        <thead><tr><th>草稿名</th><th>状态分类</th><th>整包 SHA-256 指纹</th><th>时长</th><th>操作</th></tr></thead>
        <tbody>
          ${
            localRows
              .map((d) => {
                const tagCls = d.libraryStatus === "已有同步" ? "ok" : d.libraryStatus === "新增" ? "warn" : "err";
                return `
                  <tr>
                    <td><strong>${escHtml(d.draftName)}</strong></td>
                    <td><span class="status-tag ${tagCls}">${escHtml(d.libraryStatus)}</span></td>
                    <td><code>${escHtml((d.bundleSha256 || "").slice(0, 16))}…</code></td>
                    <td>${fmtUsToSec(d.durationUs)}</td>
                    <td style="display:flex;gap:6px;">
                      <button class="btn btn-primary btn-sm" onclick="archiveDraftToSharedLib(${jsArg(d.draftPath)}, ${jsArg(d.draftName)})">⬆ 归档入库</button>
                      <button class="btn btn-sm" onclick="recycleDraftToSafeBin(${jsArg(d.draftPath)})">♻ 移入 .huahua-草稿回收</button>
                    </td>
                  </tr>`;
              })
              .join("") || `<tr><td colspan="5" class="muted">当前筛选下暂无草稿</td></tr>`
          }
        </tbody>
      </table>
    </div>

    <div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;">
      <div class="card">
        <h3>🏛 共享库已归档版本 (${(ov.archivedItems || []).length} 份 · 支持往返校验还原)</h3>
        <table class="table-clean">
          <thead><tr><th>剧集 / 草稿</th><th>SHA-256</th><th>操作</th></tr></thead>
          <tbody>
            ${
              (ov.archivedItems || [])
                .map(
                  (a) => `
                <tr>
                  <td><strong>${escHtml(a.dramaTitle)}</strong> · ${escHtml(a.episodeLabel)}<div class="muted">${escHtml(a.draftName)}</div></td>
                  <td><code>${escHtml((a.bundleSha256 || "").slice(0, 14))}…</code></td>
                  <td><button class="btn btn-sm" onclick="restoreArchivedDraft(${jsArg(a.id)})">⬇ 校验还原至 drafts</button></td>
                </tr>`
                )
                .join("") || `<tr><td colspan="3" class="muted">共享库暂无归档记录</td></tr>`
            }
          </tbody>
        </table>
      </div>

      <div class="card">
        <h3>♻ <code>.huahua-草稿回收</code> 安全保护区 (${(ov.recycledItems || []).length} 份)</h3>
        <table class="table-clean">
          <thead><tr><th>原草稿名</th><th>移入原因与路径</th><th>无损恢复</th></tr></thead>
          <tbody>
            ${
              (ov.recycledItems || [])
                .map(
                  (r) => `
                <tr>
                  <td><strong>${escHtml(r.draftName)}</strong></td>
                  <td><div class="muted">${escHtml(r.reason)}</div><code>${escHtml(r.recycleDisplay)}</code></td>
                  <td><button class="btn btn-primary btn-sm" onclick="recoverRecycledDraftAction(${jsArg(r.id)})">↩ 一键原位恢复</button></td>
                </tr>`
                )
                .join("") || `<tr><td colspan="3" class="muted">回收保护区为空</td></tr>`
            }
          </tbody>
        </table>
      </div>
    </div>
  `;
}

window.setDraftLibraryFilter = (flt) => {
  editState.libraryFilter = flt;
  renderJianyingDraftLibrary(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "jianying-draft-library"));
};

window.refreshDraftLibraryOverview = async () => {
  try {
    const root = document.getElementById("dlRootInput")?.value.trim() || "drafts";
    editState.libraryOverview = await api(`/api/v1/editing/draft-library/overview?draftsRoot=${encodeURIComponent(root)}`);
    renderJianyingDraftLibrary(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "jianying-draft-library"));
  } catch (e) {
    toast(e.message);
  }
};

window.archiveDraftToSharedLib = async (draftDir, draftName) => {
  try {
    await api("/api/v1/editing/draft-library/archive", {
      method: "POST",
      body: JSON.stringify({ draftDir, dramaTitle: draftName }),
    });
    toast("✅ 已计算全文件 SHA-256 清单并归档入库");
    await refreshDraftLibraryOverview();
  } catch (e) {
    toast(e.message);
  }
};

window.restoreArchivedDraft = async (archiveId) => {
  try {
    const root = document.getElementById("dlRootInput")?.value.trim() || "drafts";
    const res = await api("/api/v1/editing/draft-library/restore", {
      method: "POST",
      body: JSON.stringify({ archiveId, targetDraftsRoot: root }),
    });
    toast(`✅ SHA-256 校验通过，已无损还原至：${res.restoredPath}`);
    await refreshDraftLibraryOverview();
  } catch (e) {
    toast(e.message);
  }
};

window.recycleDraftToSafeBin = async (draftDir) => {
  try {
    await api("/api/v1/editing/draft-library/recycle", {
      method: "POST",
      body: JSON.stringify({ draftDir, reason: "人工安全隔离移入 .huahua-草稿回收" }),
    });
    toast("♻ 已安全移入 .huahua-草稿回收，随时可一键恢复");
    await refreshDraftLibraryOverview();
  } catch (e) {
    toast(e.message);
  }
};

window.recoverRecycledDraftAction = async (recycleId) => {
  try {
    await api("/api/v1/editing/draft-library/recover", {
      method: "POST",
      body: JSON.stringify({ recycleId }),
    });
    toast("✅ 草稿已从 .huahua-草稿回收 原位无损恢复！");
    await refreshDraftLibraryOverview();
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 9. 首帧封面替换 (first-frame) · 自动集数配对 + FFmpeg首帧合成 / 剪映无损贴片
// =========================================================================
async function renderFirstFrame(vp, tool) {
  if (editState.firstFramePairs.length === 0) {
    try {
      const p = await api("/api/v1/editing/first-frame/preview?videoDir=media&coverDir=covers");
      editState.firstFramePairs = p.pairs || [];
    } catch (_) {}
  }

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>🖼 ${escHtml(tool.name)} · 视频序列与编号封面精准配对注入</h3>
      <div style="display:grid;grid-template-columns:1fr 1fr 1fr 1fr;gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>源视频序列目录</label>
          <input id="ffVideoDir" class="input-field" value="media" />
        </div>
        <div class="form-row">
          <label>编号封面图目录 (精准识别前导集数)</label>
          <input id="ffCoverDir" class="input-field" value="covers" />
        </div>
        <div class="form-row">
          <label>输出目录</label>
          <input id="ffOutDir" class="input-field" value="first_frame_out" />
        </div>
        <div class="form-row">
          <label>首帧注入引擎模式</label>
          <select id="ffModeSelect" class="input-field">
            <option value="ffmpeg">🎬 FFmpeg 真实首帧合成成片 (.mp4)</option>
            <option value="jianying_draft">📦 无损剪映 6.0.1 首帧贴片草稿</option>
          </select>
        </div>
      </div>
      <div style="display:flex;gap:8px;">
        <button class="btn btn-sm" onclick="previewFirstFrameMatches()">🔍 重新扫描集数配对</button>
        <button class="btn btn-primary btn-sm" onclick="executeFirstFrameInject()">🚀 批量执行首帧封面注入</button>
      </div>
    </div>

    ${
      editState.firstFrameResult
        ? `
      <div class="card" style="margin-bottom:14px;border-color:var(--accent);">
        <h3>✅ 首帧注入完成（模式：<code>${escHtml(editState.firstFrameResult.mode)}</code> · 成功 ${editState.firstFrameResult.completedCount} 集）</h3>
        <div class="muted">${(editState.firstFrameResult.outputs || []).map((o) => `<code>${escHtml(o)}</code>`).join(" · ")}</div>
      </div>
    `
        : ""
    }

    <div class="card">
      <h3>🔗 视频与封面按集数配对预览 (${editState.firstFramePairs.length} 组)</h3>
      <table class="table-clean">
        <thead><tr><th>识别集数</th><th>视频文件</th><th>配对封面图</th><th>配对状态</th></tr></thead>
        <tbody>
          ${
            editState.firstFramePairs
              .map(
                (p) => `
              <tr>
                <td><strong>第 ${p.episodeNumber} 集</strong></td>
                <td><code>${escHtml(p.videoName || "-")}</code></td>
                <td><code>${escHtml(p.coverName || "-")}</code></td>
                <td><span class="status-tag ${p.status === "已配对" ? "ok" : "warn"}">${escHtml(p.status)}</span></td>
              </tr>`
              )
              .join("") || `<tr><td colspan="4" class="muted">暂无配对项，请先初始化样片或检查目录</td></tr>`
          }
        </tbody>
      </table>
    </div>
  `;
}

window.previewFirstFrameMatches = async () => {
  try {
    const vd = document.getElementById("ffVideoDir").value.trim();
    const cd = document.getElementById("ffCoverDir").value.trim();
    const res = await api(`/api/v1/editing/first-frame/preview?videoDir=${encodeURIComponent(vd)}&coverDir=${encodeURIComponent(cd)}`);
    editState.firstFramePairs = res.pairs || [];
    renderFirstFrame(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "first-frame"));
  } catch (e) {
    toast(e.message);
  }
};

window.executeFirstFrameInject = async () => {
  try {
    toast("正在执行批量首帧封面注入…");
    const res = await api("/api/v1/editing/first-frame/execute", {
      method: "POST",
      body: JSON.stringify({
        videoDir: document.getElementById("ffVideoDir").value.trim(),
        coverDir: document.getElementById("ffCoverDir").value.trim(),
        outputDir: document.getElementById("ffOutDir").value.trim(),
        mode: document.getElementById("ffModeSelect").value,
        ratio: "9:16",
      }),
    });
    editState.firstFrameResult = res.result;
    toast(`✅ 首帧封面替换完成：成功输出 ${res.result.completedCount} 项`);
    renderFirstFrame(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "first-frame"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 10. 视频黑边检测器 (video-border-detector) · FFmpeg cropdetect + blackframe
// =========================================================================
async function renderVideoBorderDetector(vp, tool) {
  const results = editState.borderResults || [];
  const passCount = results.filter((r) => r.status === "通过").length;
  const hitCount = results.filter((r) => r.status === "发现黑边").length;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>⬛ ${escHtml(tool.name)} · FFmpeg <code>cropdetect</code> 四边黑边像素与整屏黑场体检</h3>
      <div style="display:grid;grid-template-columns:2fr 1fr 1fr 1fr;gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>待检测视频文件或成片目录 (样片含 <code>ep02_letterbox_test.mp4</code> 真实上下黑边)</label>
          <input id="bdTargetPath" class="input-field" value="media" />
        </div>
        <div class="form-row">
          <label>采样间隔 (秒)</label>
          <input id="bdInterval" type="number" step="0.1" min="0.1" max="5" class="input-field" value="0.3" />
        </div>
        <div class="form-row">
          <label>黑场亮度阈值 (0~255)</label>
          <input id="bdThreshold" type="number" min="8" max="80" class="input-field" value="24" />
        </div>
        <div class="form-row">
          <label>最小黑边像素 (px)</label>
          <input id="bdMinPx" type="number" min="2" max="200" class="input-field" value="8" />
        </div>
      </div>
      <button class="btn btn-primary btn-sm" onclick="runVideoBorderScan()">🔍 开始扫描黑边与黑场时间码</button>
    </div>

    ${
      results.length > 0
        ? `
      <div class="stat-row">
        <div class="stat-box"><div class="muted">扫描视频总数</div><div class="stat-value">${results.length}</div></div>
        <div class="stat-box"><div class="muted">全画幅通过</div><div class="stat-value">${passCount}</div></div>
        <div class="stat-box"><div class="muted">发现黑边异常</div><div class="stat-value" style="color:${hitCount > 0 ? "#dc2626" : "var(--accent)"};">${hitCount}</div></div>
        <div class="stat-box"><div class="muted">整屏黑场过渡总帧</div><div class="stat-value">${results.reduce((s, r) => s + Number(r.fullBlackSampleCount || 0), 0)}</div></div>
      </div>

      <div class="card">
        <h3>📊 视频四边黑边体检报告</h3>
        <table class="table-clean">
          <thead><tr><th>视频文件</th><th>分辨率 / 时长</th><th>四边可视示意</th><th>状态</th><th>精确异常时间码与像素占比</th></tr></thead>
          <tbody>
            ${results
              .map((r) => {
                const inc = (r.incidents || [])[0];
                const padTop = inc && r.height > 0 ? Math.min(16, Math.round((inc.topPixels / r.height) * 50)) : 0;
                const padBot = inc && r.height > 0 ? Math.min(16, Math.round((inc.bottomPixels / r.height) * 50)) : 0;
                const padLeft = inc && r.width > 0 ? Math.min(20, Math.round((inc.leftPixels / r.width) * 72)) : 0;
                const padRight = inc && r.width > 0 ? Math.min(20, Math.round((inc.rightPixels / r.width) * 72)) : 0;
                const innerW = Math.max(16, 72 - padLeft - padRight);
                const innerH = Math.max(12, 50 - padTop - padBot);
                return `
                  <tr>
                    <td><strong>${escHtml(r.fileName)}</strong><div class="muted"><code>${escHtml(r.displayPath)}</code></div></td>
                    <td><code>${r.width}x${r.height}</code> · ${Number(r.durationSeconds || 0).toFixed(1)}s</td>
                    <td>
                      <div class="border-viz-box">
                        <div class="border-viz-inner" style="width:${innerW}px;height:${innerH}px;">画面</div>
                      </div>
                    </td>
                    <td><span class="status-tag ${r.status === "通过" ? "ok" : "err"}">${escHtml(r.status)}</span></td>
                    <td>${escHtml(r.summary)}</td>
                  </tr>`;
              })
              .join("")}
          </tbody>
        </table>
      </div>
    `
        : ""
    }
  `;
}

window.runVideoBorderScan = async () => {
  try {
    toast("正在调用 FFmpeg cropdetect + blackframe 逐视频采样分析…");
    const res = await api("/api/v1/editing/border-detector/scan", {
      method: "POST",
      body: JSON.stringify({
        targetPath: document.getElementById("bdTargetPath").value.trim(),
        sampleIntervalSeconds: Number(document.getElementById("bdInterval").value || 0.3),
        blackThreshold: Number(document.getElementById("bdThreshold").value || 24),
        minimumBorderPixels: Number(document.getElementById("bdMinPx").value || 8),
        minimumBorderFraction: 0.02,
      }),
    });
    editState.borderResults = res.results || [];
    toast(`✅ 黑边检测完成：共扫描 ${editState.borderResults.length} 个视频`);
    renderVideoBorderDetector(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "video-border-detector"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// 11. 视频顺序重命名 (video-sequence-rename) · 中文章节自然排序 + 事务一键原名回滚
// =========================================================================
async function renderVideoSequenceRename(vp, tool) {
  try {
    const txRes = await api("/api/v1/editing/sequence-rename/transactions");
    editState.renameTransactions = txRes.transactions || [];
  } catch (_) {}
  const plan = editState.renamePlan;

  vp.innerHTML = `
    ${renderEditingSandboxBanner()}

    <div class="card" style="margin-bottom:14px;">
      <h3>🔢 ${escHtml(tool.name)} · 自然章节排序（主章优先于续章）与两阶段原子重命名回滚</h3>
      <div style="display:grid;grid-template-columns:1.4fr 1fr 1fr 0.8fr 0.8fr;gap:10px;margin-top:10px;">
        <div class="form-row">
          <label>视频来源文件夹 (多个用英文逗号分隔)</label>
          <input id="srFoldersInput" class="input-field" value="media" />
        </div>
        <div class="form-row">
          <label>命名模板模式</label>
          <select id="srNamingMode" class="input-field">
            <option value="drama_episode">剧名-第X集.mp4</option>
            <option value="prefix_number">自定义前缀 + 补零序号</option>
          </select>
        </div>
        <div class="form-row">
          <label>剧名 / 前缀</label>
          <input id="srDramaOrPrefix" class="input-field" value="风雪长歌" />
        </div>
        <div class="form-row">
          <label>起始序号</label>
          <input id="srStartNum" type="number" min="0" class="input-field" value="1" />
        </div>
        <div class="form-row">
          <label>补零位数 (0~6)</label>
          <input id="srPadding" type="number" min="0" max="6" class="input-field" value="2" />
        </div>
      </div>

      <div style="display:flex;gap:14px;align-items:center;margin-top:6px;">
        <label style="cursor:pointer;">
          <input type="checkbox" id="srInPlaceCb" /> 原地原子重命名（不勾选则安全复制到 <code>renamed_out</code>）
        </label>
        <input id="srOutFolder" class="input-field" style="width:180px;" value="renamed_out" placeholder="输出目录" />
        <button class="btn btn-sm" onclick="previewSequenceRenameAction()">🔍 生成自然排序改名预览</button>
        <button class="btn btn-primary btn-sm" ${plan && !plan.hasConflict && (plan.items || []).length > 0 ? "" : ""} onclick="executeSequenceRenameAction()">⚡ 一键原子执行重命名</button>
      </div>
    </div>

    <div class="edit-split-layout">
      <div class="card">
        <h3>📑 自然章节排序与命名冲突预览 ${plan ? `(共 ${(plan.items || []).length} 项 · 冲突 ${plan.conflictCount} 项)` : ""}</h3>
        <table class="table-clean">
          <thead><tr><th>排序顺位</th><th>原文件名</th><th>解析章号</th><th>目标新文件名</th><th>预检状态</th></tr></thead>
          <tbody>
            ${
              plan && (plan.items || []).length > 0
                ? plan.items
                    .map(
                      (it) => `
                  <tr>
                    <td>#${it.rowIndex}</td>
                    <td><code>${escHtml(it.sourceName)}</code></td>
                    <td><code>主章:${it.sortKey.mainNumber}${it.sortKey.hasSubChapter ? " 续:" + (it.sortKey.subNumbers || []).join("-") : " (主章优先)"}</code></td>
                    <td><strong>${escHtml(it.targetName)}</strong></td>
                    <td>
                      <span class="status-tag ${it.status === "冲突" ? "err" : "ok"}">${escHtml(it.status)}</span>
                      ${it.error ? `<div class="muted" style="color:#dc2626;">${escHtml(it.error)}</div>` : ""}
                    </td>
                  </tr>`
                    )
                    .join("")
                : `<tr><td colspan="5" class="muted">点击「生成自然排序改名预览」查看映射结果（如 第4章 → 4-1 → 4-2 → 4-10）</td></tr>`
            }
          </tbody>
        </table>
      </div>

      <div class="card">
        <h3>📜 重命名操作事务日志 (支持一键原名回滚)</h3>
        <div style="max-height:360px;overflow-y:auto;">
          ${
            (editState.renameTransactions || [])
              .map(
                (tx) => `
              <div style="padding:10px 0;border-bottom:1px dashed var(--border);font-size:12.5px;">
                <div style="display:flex;justify-content:space-between;align-items:center;">
                  <strong>事务 <code>${escHtml(tx.id)}</code> (${tx.itemCount} 个文件)</strong>
                  <span class="status-tag ${tx.status === "rolled_back" ? "warn" : "ok"}">${tx.status === "rolled_back" ? "已原名回滚" : "已提交生效"}</span>
                </div>
                <div class="muted" style="margin:4px 0;">模式：${tx.renameInPlace ? "原地两阶段原子改名" : "复制到独立目录"}</div>
                ${
                  tx.status === "committed"
                    ? `<button class="btn btn-sm" onclick="rollbackSequenceRenameTx(${jsArg(tx.id)})">↩ 一键原名回滚</button>`
                    : ""
                }
              </div>`
              )
              .join("") || `<div class="muted">暂无历史重命名事务</div>`
          }
        </div>
      </div>
    </div>
  `;
}

function collectSequenceRenameReq() {
  const mode = document.getElementById("srNamingMode").value;
  const val = document.getElementById("srDramaOrPrefix").value.trim();
  const folders = document
    .getElementById("srFoldersInput")
    .value.split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  return {
    sourceFolders: folders,
    outputFolder: document.getElementById("srOutFolder").value.trim() || "renamed_out",
    renameInPlace: document.getElementById("srInPlaceCb").checked,
    namingMode: mode,
    dramaName: mode === "drama_episode" ? val : "",
    prefix: mode === "prefix_number" ? val : "",
    startNumber: Number(document.getElementById("srStartNum").value || 1),
    padding: Number(document.getElementById("srPadding").value || 0),
  };
}

window.previewSequenceRenameAction = async () => {
  try {
    const res = await api("/api/v1/editing/sequence-rename/preview", {
      method: "POST",
      body: JSON.stringify(collectSequenceRenameReq()),
    });
    editState.renamePlan = res.plan;
    toast(res.plan.hasConflict ? `⚠ 检测到 ${res.plan.conflictCount} 处同名冲突，请调整序号` : `✅ 自然排序预览就绪，共 ${res.plan.items.length} 个视频`);
    renderVideoSequenceRename(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "video-sequence-rename"));
  } catch (e) {
    toast(e.message);
  }
};

window.executeSequenceRenameAction = async () => {
  try {
    const res = await api("/api/v1/editing/sequence-rename/execute", {
      method: "POST",
      body: JSON.stringify(collectSequenceRenameReq()),
    });
    editState.renamePlan = res.plan;
    toast(`✅ 原子重命名完成（事务号：${res.transaction.id}），随时可一键回滚恢复原名！`);
    renderVideoSequenceRename(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "video-sequence-rename"));
  } catch (e) {
    toast(e.message);
  }
};

window.rollbackSequenceRenameTx = async (txId) => {
  try {
    await api("/api/v1/editing/sequence-rename/rollback", {
      method: "POST",
      body: JSON.stringify({ transactionId: txId }),
    });
    editState.renamePlan = null;
    toast("✅ 已通过事务日志 100% 原子恢复全部原始文件名！");
    renderVideoSequenceRename(document.getElementById("workspaceViewport"), state.tools.find((t) => t.id === "video-sequence-rename"));
  } catch (e) {
    toast(e.message);
  }
};

// =========================================================================
// M5 Full-Suite Workspaces (20 Tools + Home SalaryTimer & Favorites = 37/37)
// =========================================================================

const m5State = {
  homeSalary: null,
  homeSalaryFetchedAt: 0,
  homeFavorites: [],
  salaryModalOpen: false,
  salaryTickTimer: null,

  memoScope: "all",
  memoTag: "",
  memoQuery: "",
  memos: [],
  activeMemoId: "",
  memoDebounceTimer: null,
  memoSaveStatus: "已同步",

  dramas: [],
  dramaGroup: "all",
  selectedDramaId: "",
  dramaImportOpen: false,

  dailyDate: new Date().toISOString().slice(0, 10),
  dailyAssignee: "",
  dailyTasks: [],
  expandedTaskId: "",

  registryStage: "all",
  registryOverdueOnly: false,
  registryItems: [],

  reviewSessions: [],
  activeReviewId: "",
  sandboxFiles: [],

  a831Meta: null,
  a831SelectedProjectId: "",
  a831SelectedTemplateId: "831-general-7.2",
  a831AnalysisMpp: 35,
  a831AnalysisResult: null,
  a831Batches: [],
  a831FailFilter: "all",
  a831AddPreview: null,
  viewerChapterId: "",
  viewerFontSize: 15,
  viewerSearchQuery: "",
  viewerSearchHits: [],

  combatResult: null,
  bgmResult: null,
  mangaChars: [],
  mangaResult: null,
  coverResult: null,
  ttsVoices: [],
  ttsHistory: [],
  ttsActiveAudio: null,
  ttsWaveAnimId: 0,
  copyResult: null,
  subBox: { x: 10, y: 76, width: 80, height: 14 },
  subSelectedVideo: "",
  subResult: null,
  audioCat: "全部",
  audioQuery: "",
  audioMeta: null,
  audioItems: [],
  audioPlayingUrl: "",

  petCatalog: [],
  petTotalCount: 0,
  petQuery: "",
  petConfig: null,
  browserPetAnimId: 0,

  entTab: "games", // games | film | piik
  activeGame: "2048", // 2048 | snake
  leaderboards: { huahua_2048: [], huahua_snake: [] },
  g2048: { board: [], score: 0, over: false },
  snake: { cells: [], dir: [1, 0], nextDir: [1, 0], food: [10, 10], score: 0, running: false, timer: null },
  filmHistory: [],
  activeFilmUrl: "",
  activeFilmKey: "",
  activeFilmTitle: "",
  piikRooms: [],
  activePiikRoomId: "piik-studio-main",
  piikWs: null,
  piikPeers: [],
  piikSelfPeerId: "",
  piikCaptureStream: null,
  piikBroadcastTimer: null,
  piikSharingMode: "", // "" | "display" | "demo"
};

function authMediaUrl(rawPath) {
  if (!rawPath) return "";
  if (/^https?:\/\//i.test(rawPath) || rawPath.startsWith("data:")) return rawPath;
  const sep = rawPath.includes("?") ? "&" : "?";
  const tok = state.conn.token ? `${sep}token=${encodeURIComponent(state.conn.token)}` : "";
  return `${apiBase()}${rawPath}${tok}`;
}

function cleanupM5ActiveTimers(nextToolId) {
  if (nextToolId !== "home" && m5State.salaryTickTimer) {
    clearInterval(m5State.salaryTickTimer);
    m5State.salaryTickTimer = null;
  }
  if (nextToolId !== "entertainment-suite") {
    if (m5State.snake.timer) {
      clearInterval(m5State.snake.timer);
      m5State.snake.timer = null;
      m5State.snake.running = false;
    }
    stopPiikBroadcastAndSocket();
  }
}

function fmtHMS(totalSec) {
  const s = Math.max(0, Math.floor(Number(totalSec || 0)));
  const hh = String(Math.floor(s / 3600)).padStart(2, "0");
  const mm = String(Math.floor((s % 3600) / 60)).padStart(2, "0");
  const ss = String(s % 60).padStart(2, "0");
  return `${hh}:${mm}:${ss}`;
}

function minToHHMM(mins) {
  const m = ((Number(mins || 0) % 1440) + 1440) % 1440;
  return `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`;
}

function hhmmToMin(hhmm, fallback = 540) {
  const parts = String(hhmm || "").split(":");
  if (parts.length !== 2) return fallback;
  const h = parseInt(parts[0], 10);
  const m = parseInt(parts[1], 10);
  if (Number.isNaN(h) || Number.isNaN(m)) return fallback;
  return h * 60 + m;
}

// -------------------------------------------------------------------------
// A1. Enhanced Home: SalaryTimerCard + Favorite Pinned Tools Bar
// -------------------------------------------------------------------------
async function loadHomeStudioState() {
  try {
    const res = await api("/api/v1/studio/home");
    m5State.homeSalary = res.salary;
    m5State.homeSalaryFetchedAt = Date.now();
    m5State.homeFavorites = res.favorites || [];
  } catch (_) {}
}

function liveSalarySnapshot() {
  const s = m5State.homeSalary;
  if (!s || !s.config) return null;
  const elapsedSec = Math.max(0, (Date.now() - m5State.homeSalaryFetchedAt) / 1000);
  const isWorking = s.statusLabel === "工作中" && !s.config.pausedAt;
  const worked = (s.workedSeconds || 0) + (isWorking ? elapsedSec : 0);
  const earned = (s.earnedToday || 0) + (isWorking ? elapsedSec * (s.perSecond || 0) : 0);
  const rem = Math.max(0, (s.remainingSeconds || 0) - elapsedSec);
  return {
    ...s,
    liveWorked: worked,
    liveEarned: earned,
    liveRemaining: rem,
  };
}

function paintHomeWorkspace(vp) {
  const m = state.membership;
  const subPts = m ? fmtPoints(m.user.subAvailableMicros, m.scale) : "0";
  const topPts = m ? fmtPoints(m.user.topupAvailableMicros, m.scale) : "0";
  const isRemote = state.conn.mode === "remote" || (state.health && state.health.mode === "server");
  const snap = liveSalarySnapshot();
  const cfg = snap ? snap.config : null;

  const favSet = new Set(m5State.homeFavorites || []);
  const favTools = (m5State.homeFavorites || [])
    .map((id) => state.tools.find((t) => t.id === id))
    .filter(Boolean);

  const favPillsHtml = favTools.length
    ? favTools
        .map(
          (t) => `<div class="fav-tool-pill" onclick="navigateTo(${jsArg(t.id)})">
            <span>${t.icon} <strong>${escHtml(t.name)}</strong></span>
            <span title="取消置顶收藏" style="opacity:0.65;padding-left:4px;" onclick="event.stopPropagation();toggleHomeFavorite(${jsArg(t.id)})">★</span>
          </div>`
        )
        .join("")
    : `<span class="muted">暂未收藏常用工具，可在下方下拉框一键添加置顶</span>`;

  const addableOptions = state.tools
    .filter((t) => t.id !== "home" && !favSet.has(t.id))
    .map((t) => `<option value="${escHtml(t.id)}">${escHtml(t.group)} · ${escHtml(t.name)}</option>`)
    .join("");

  vp.innerHTML = `
    <div class="stat-row">
      <div class="stat-box">
        <div class="muted">当前会员等级</div>
        <div class="stat-value">${m ? escHtml(m.plan.name) : "加载中"}</div>
        <div class="muted">算力折扣：${m ? (m.plan.discountBps / 1000).toFixed(1) + " 折" : "--"}</div>
      </div>
      <div class="stat-box">
        <div class="muted">会员周期积分 (优先扣减)</div>
        <div class="stat-value">${subPts}</div>
        <div class="muted">随订阅周期自动发放</div>
      </div>
      <div class="stat-box">
        <div class="muted">充值永久积分 (兜底扣减)</div>
        <div class="stat-value">${topPts}</div>
        <div class="muted">五大真实支付渠道 / 卡密兑换永不过期</div>
      </div>
      <div class="stat-box">
        <div class="muted">当前运行架构模式</div>
        <div class="stat-value">${isRemote ? "☁ 云端协同" : "🖥 本机微内核"}</div>
        <div class="muted">${state.tools.length} / 45 项全量工具零占位就绪</div>
      </div>
    </div>

    <!-- 标志性原版 SalaryTimerCard 秒薪实时计时卡 -->
    <div class="salary-timer-card">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <span class="status-tag ok" id="salaryStatusTag">● ${escHtml(snap ? snap.statusLabel : "秒薪计时器")}</span>
          <span class="muted" style="margin-left:8px;">12:30–14:00 午休自动扣除 · 私有隔离保存</span>
        </div>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-sm" onclick="toggleSalaryPauseAction()">${cfg && cfg.pausedAt ? "▶ 继续工作" : "⏸ 暂停休息"}</button>
          <button class="btn btn-primary btn-sm" onclick="toggleSalaryConfigEditor()">⚙ 设置工资与上下班</button>
        </div>
      </div>

      ${
        m5State.salaryModalOpen && cfg
          ? `<div class="card" style="margin-top:12px;background:var(--surface);">
              <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:10px;">
                <div><label class="muted">月基础工资 (元)</label><input id="salMonthlyInput" type="number" class="input-field" value="${cfg.monthlySalary}" /></div>
                <div><label class="muted">月上班天数</label><input id="salDaysInput" type="number" class="input-field" value="${cfg.workDays}" /></div>
                <div><label class="muted">日计薪小时</label><input id="salHoursInput" type="number" class="input-field" value="${cfg.dailyHours}" /></div>
                <div><label class="muted">上班时间</label><input id="salStartInput" type="time" class="input-field" value="${minToHHMM(cfg.startMinute)}" /></div>
                <div><label class="muted">下班时间</label><input id="salEndInput" type="time" class="input-field" value="${minToHHMM(cfg.endMinute)}" /></div>
              </div>
              <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:10px;">
                <button class="btn btn-sm" onclick="toggleSalaryConfigEditor()">取消</button>
                <button class="btn btn-primary btn-sm" onclick="saveSalaryConfigAction()">保存并重算今日秒薪</button>
              </div>
            </div>`
          : ""
      }

      <div class="salary-main-grid">
        <div class="salary-earned-box">
          <div class="muted">今日已挣 · 实时估算</div>
          <div class="salary-earned-amount" id="salaryEarnedTicker">¥ ${snap ? snap.liveEarned.toFixed(4) : "0.0000"}</div>
          <div class="muted">让每一秒的创作努力都看得见</div>
        </div>
        <div class="salary-countdown-box">
          <div class="muted">距离下班 · ${cfg ? minToHHMM(cfg.endMinute) : "18:30"}</div>
          <div class="salary-countdown-clock" id="salaryCountdownTicker">${snap ? (snap.liveRemaining <= 0 ? "🎉 已下班" : fmtHMS(snap.liveRemaining)) : "--:--:--"}</div>
        </div>
      </div>

      <div class="salary-metrics-bar">
        <div>
          <div class="muted">实时秒薪</div>
          <strong>¥ ${snap ? snap.perSecond.toFixed(6) : "0.000000"} / 秒</strong>
        </div>
        <div>
          <div class="muted">今日计薪时长</div>
          <strong id="salaryWorkedTicker">${snap ? fmtHMS(snap.liveWorked) : "00:00:00"}</strong>
        </div>
        <div>
          <div class="muted">日薪 / 时薪</div>
          <strong>¥ ${snap ? snap.dailySalary.toFixed(2) : "0.00"} / ¥ ${snap ? snap.hourlySalary.toFixed(2) : "0.00"}</strong>
        </div>
      </div>
    </div>

    <!-- 我的常用收藏置顶栏 -->
    <div class="card" style="margin-bottom:16px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <h3>⭐ 我的常用工具置顶栏</h3>
        <div style="display:flex;gap:6px;align-items:center;">
          <select id="addFavToolSelect" class="input-field" style="width:auto;min-width:210px;padding:5px 8px;">
            <option value="">+ 选择工具加入常用置顶…</option>
            ${addableOptions}
          </select>
          <button class="btn btn-sm" onclick="addSelectedFavoriteTool()">添加置顶</button>
        </div>
      </div>
      <div class="fav-pinned-bar">${favPillsHtml}</div>
    </div>

    <div class="grid-cards">
      <div class="card">
        <h3>📊 831 批量分析 & 定时持续续点</h3>
        <p class="muted">严格遵循通用831专用分镜7.2版模板校验、末秒精确累加、120/150/180分钟节点与连续分组。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('831-batch-analysis')">打开批量分析</button>
          <button class="btn btn-sm" onclick="navigateTo('831-episode-download')">定时续点生视频</button>
        </div>
      </div>
      <div class="card">
        <h3>⚔ Seedance 2.0 打戏提示词 & 漫剧助手</h3>
        <p class="muted">剧情节点自动切分 ≤15s 连续动作分镜，首尾状态无缝锚定，一键推送多人协作画布。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('combat-prompt')">生成打戏分镜</button>
          <button class="btn btn-sm" onclick="navigateTo('ai-manga-assistant')">角色一致性锚点</button>
        </div>
      </div>
      <div class="card">
        <h3>🎙 VoxCPM 配音工作台 & 文案处理</h3>
        <p class="muted">支持零样本音色克隆、多角色谐波语音合成与 Canvas 实时波形预览，纯正 Word .docx 导出。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('tts-studio')">打开配音室</button>
          <button class="btn btn-sm" onclick="navigateTo('copywriting')">文案导出 Word</button>
        </div>
      </div>
      <div class="card">
        <h3>📈 剧集数据日报 & 审片工作台</h3>
        <p class="muted">按「完整剧名+季数」去重追踪收藏/热度/预约曲线，逐帧毫秒批注闭环返修。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('drama-metrics')">查看剧集日报</button>
          <button class="btn btn-sm" onclick="navigateTo('review-workspace')">进入审片台</button>
        </div>
      </div>
      <div class="card">
        <h3>▧ 影策无限画布 & 帧精确剪辑</h3>
        <p class="muted">35+ 模型多人实时协同画布，衔接 RationalTime 整数帧时间线与剪映 6.0 草稿直出。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('yingce-collab-canvas')">多人协作画布</button>
          <button class="btn btn-sm" onclick="navigateTo('huahua-edit')">花花分轨剪辑</button>
        </div>
      </div>
      <div class="card">
        <h3>🐾 原生透明桌宠 & 娱乐共享套件</h3>
        <p class="muted">花花小猫与鲸鱼娘桌面置顶伴侣，内置 2048/贪吃蛇排行榜、花花影视与 Piik 屏幕共享。</p>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="navigateTo('desktop-pet')">召唤桌面宠物</button>
          <button class="btn btn-sm" onclick="navigateTo('entertainment-suite')">游戏与Piik共享</button>
        </div>
      </div>
    </div>
  `;

  if (m5State.salaryTickTimer) clearInterval(m5State.salaryTickTimer);
  m5State.salaryTickTimer = setInterval(() => {
    if (state.activeToolId !== "home") return;
    const live = liveSalarySnapshot();
    if (!live) return;
    const eEl = document.getElementById("salaryEarnedTicker");
    const cEl = document.getElementById("salaryCountdownTicker");
    const wEl = document.getElementById("salaryWorkedTicker");
    if (eEl) eEl.textContent = "¥ " + live.liveEarned.toFixed(4);
    if (cEl) cEl.textContent = live.liveRemaining <= 0 ? "🎉 已下班" : fmtHMS(live.liveRemaining);
    if (wEl) wEl.textContent = fmtHMS(live.liveWorked);
  }, 1000);
}

window.toggleSalaryConfigEditor = () => {
  m5State.salaryModalOpen = !m5State.salaryModalOpen;
  paintHomeWorkspace(document.getElementById("workspaceViewport"));
};

window.saveSalaryConfigAction = async () => {
  try {
    const monthlySalary = Number(document.getElementById("salMonthlyInput").value);
    const workDays = Number(document.getElementById("salDaysInput").value);
    const dailyHours = Number(document.getElementById("salHoursInput").value);
    const startMinute = hhmmToMin(document.getElementById("salStartInput").value, 540);
    const endMinute = hhmmToMin(document.getElementById("salEndInput").value, 1110);
    const res = await api("/api/v1/studio/salary", {
      method: "POST",
      body: JSON.stringify({ monthlySalary, workDays, dailyHours, startMinute, endMinute, reminderEnabled: true }),
    });
    m5State.homeSalary = res.salary;
    m5State.homeSalaryFetchedAt = Date.now();
    m5State.salaryModalOpen = false;
    toast("✅ 秒薪与工时参数已加密保存");
    paintHomeWorkspace(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.toggleSalaryPauseAction = async () => {
  try {
    const res = await api("/api/v1/studio/salary/pause", { method: "POST", body: "{}" });
    m5State.homeSalary = res.salary;
    m5State.homeSalaryFetchedAt = Date.now();
    paintHomeWorkspace(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.toggleHomeFavorite = async (toolId) => {
  try {
    const res = await api("/api/v1/studio/favorites", {
      method: "POST",
      body: JSON.stringify({ toolId }),
    });
    m5State.homeFavorites = res.favorites || [];
    if (state.activeToolId === "home") {
      paintHomeWorkspace(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast(e.message);
  }
};

window.addSelectedFavoriteTool = () => {
  const sel = document.getElementById("addFavToolSelect");
  if (sel && sel.value) {
    window.toggleHomeFavorite(sel.value);
  }
};

// -------------------------------------------------------------------------
// A2. Personal & Team Memo (personal-memo · 403 Owner Isolation + Share/Revoke)
// -------------------------------------------------------------------------
function buildPersonalMemoSplitHtml() {
  const active = m5State.memos.find((m) => m.id === m5State.activeMemoId) || null;
  const isOwner = active && (state.health?.mode !== "server" || active.ownerUserId === effectiveUserId());
  return `
      <div class="card" style="overflow-y:auto;max-height:680px;">
        ${
          m5State.memos.length
            ? m5State.memos
                .map(
                  (m) => `<div class="m5-list-item ${m.id === m5State.activeMemoId ? "active" : ""}" onclick="selectMemoItem(${jsArg(m.id)})">
                    <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;">
                      <strong>${m.pinned ? "📌 " : ""}${escHtml(m.title)}</strong>
                      <span class="status-tag ${m.shared ? "ok" : "warn"}">${m.shared ? "团队共享" : "私有"}</span>
                    </div>
                    <div class="muted" style="font-size:12px;margin-top:4px;">作者：${escHtml(m.ownerName)} · ${new Date(m.updatedAt).toLocaleString("zh-CN", { hour12: false })}</div>
                    <div style="display:flex;gap:4px;flex-wrap:wrap;margin-top:4px;">
                      ${(m.tags || []).map((t) => `<span class="nav-badge">#${escHtml(t)}</span>`).join("")}
                    </div>
                  </div>`
                )
                .join("")
            : `<div class="muted">暂无匹配的备忘录，点击右上角新建</div>`
        }
      </div>

      <div class="card">
        ${
          active
            ? `
          <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
            <div style="display:flex;align-items:center;gap:8px;flex:1;">
              <input id="memoTitleInput" class="input-field" style="font-weight:700;font-size:16px;" value="${escHtml(active.title)}" ${isOwner ? "" : "readonly"} oninput="scheduleMemoAutoSave()" />
              <span class="muted" id="memoSaveStatusBadge" style="white-space:nowrap;">${escHtml(m5State.memoSaveStatus)}</span>
            </div>
            <div style="display:flex;gap:6px;flex-wrap:wrap;">
              ${
                isOwner
                  ? `
                <button class="btn btn-sm" onclick="toggleMemoPinAction(${jsArg(active.id)}, ${!active.pinned})">${active.pinned ? "取消置顶" : "📌 置顶"}</button>
                ${
                  active.shared
                    ? `<button class="btn btn-sm" onclick="toggleMemoShareAction(${jsArg(active.id)}, false)">↩ 一键撤回共享</button>`
                    : `<button class="btn btn-primary btn-sm" onclick="toggleMemoShareAction(${jsArg(active.id)}, true)">🌐 共享到团队备忘录</button>`
                }
                <label class="btn btn-sm" style="cursor:pointer;">
                  📎 贴图 / PDF附件
                  <input type="file" class="hidden" accept=".png,.jpg,.jpeg,.gif,.webp,.bmp,.pdf" onchange="uploadMemoAttachmentFile(this)" />
                </label>
                <button class="btn btn-danger btn-sm" onclick="deleteMemoAction(${jsArg(active.id)})">删除</button>
              `
                  : `<span class="status-tag ok">团队只读共享（由 ${escHtml(active.ownerName)} 发布）</span>`
              }
            </div>
          </div>

          <div style="margin-bottom:8px;">
            <input id="memoTagsInput" class="input-field" placeholder="标签（用逗号分隔，如：团队规范, 分镜返修）" value="${escHtml((active.tags || []).join(", "))}" ${isOwner ? "" : "readonly"} oninput="scheduleMemoAutoSave()" />
          </div>

          <textarea id="memoContentInput" class="input-field" rows="13" style="font-family:inherit;line-height:1.65;" placeholder="支持 Markdown 语法与 Ctrl+V 直接粘贴剪贴板截图…" ${isOwner ? "" : "readonly"} oninput="scheduleMemoAutoSave()">${escHtml(active.content)}</textarea>

          ${
            (active.attachments || []).length
              ? `<div style="margin-top:12px;">
                  <strong>📎 已挂载安全核验附件（${active.attachments.length}）：</strong>
                  <div style="display:flex;gap:10px;flex-wrap:wrap;margin-top:8px;">
                    ${active.attachments
                      .map((att) =>
                        att.kind === "image"
                          ? `<a href="${escHtml(authMediaUrl(att.url))}" target="_blank" style="display:block;border:1px solid var(--border);border-radius:8px;padding:4px;">
                              <img src="${escHtml(authMediaUrl(att.url))}" alt="${escHtml(att.originalName)}" style="height:86px;border-radius:6px;display:block;" />
                            </a>`
                          : `<a class="btn btn-sm" href="${escHtml(authMediaUrl(att.url))}" target="_blank">📄 预览 PDF: ${escHtml(att.originalName)}</a>`
                      )
                      .join("")}
                  </div>
                </div>`
              : ""
          }
        `
            : `<div class="muted" style="padding:36px;text-align:center;">请选择左侧备忘录或点击「新建备忘录」</div>`
        }
      </div>
  `;
}

function bindPersonalMemoEditorPaste() {
  const active = m5State.memos.find((m) => m.id === m5State.activeMemoId) || null;
  const isOwner = active && (state.health?.mode !== "server" || active.ownerUserId === effectiveUserId());
  const editorEl = document.getElementById("memoContentInput");
  if (editorEl && isOwner) {
    editorEl.onpaste = async (ev) => {
      const items = ev.clipboardData && ev.clipboardData.items;
      if (!items) return;
      for (const it of items) {
        if (it.type && it.type.startsWith("image/")) {
          const blob = it.getAsFile();
          if (blob) {
            ev.preventDefault();
            await doUploadMemoFile(blob, `paste_${Date.now()}.png`);
            return;
          }
        }
      }
    };
  }
}

async function refreshPersonalMemoBody() {
  const bodyEl = document.getElementById("memoSplitBody");
  if (!bodyEl) {
    return renderPersonalMemo(document.getElementById("workspaceViewport"));
  }
  const params = new URLSearchParams({
    scope: m5State.memoScope,
    tag: m5State.memoTag,
    q: m5State.memoQuery,
  });
  const res = await api(`/api/v1/studio/memos?${params.toString()}`);
  m5State.memos = res.memos || [];
  if (!m5State.activeMemoId || !m5State.memos.some((m) => m.id === m5State.activeMemoId)) {
    m5State.activeMemoId = m5State.memos[0] ? m5State.memos[0].id : "";
  }
  bodyEl.innerHTML = buildPersonalMemoSplitHtml();
  bindPersonalMemoEditorPaste();
}

async function renderPersonalMemo(vp) {
  const params = new URLSearchParams({
    scope: m5State.memoScope,
    tag: m5State.memoTag,
    q: m5State.memoQuery,
  });
  const res = await api(`/api/v1/studio/memos?${params.toString()}`);
  m5State.memos = res.memos || [];
  if (!m5State.activeMemoId || !m5State.memos.some((m) => m.id === m5State.activeMemoId)) {
    m5State.activeMemoId = m5State.memos[0] ? m5State.memos[0].id : "";
  }
  const allTags = Array.from(new Set(m5State.memos.flatMap((m) => m.tags || [])));

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
        <button class="btn btn-sm ${m5State.memoScope === "all" ? "btn-primary" : ""}" onclick="switchMemoScope('all')">全部可见</button>
        <button class="btn btn-sm ${m5State.memoScope === "mine" ? "btn-primary" : ""}" onclick="switchMemoScope('mine')">🔒 我的私有/个人</button>
        <button class="btn btn-sm ${m5State.memoScope === "team" ? "btn-primary" : ""}" onclick="switchMemoScope('team')">🌐 团队共享备忘录</button>
        <select class="input-field" style="width:auto;padding:4px 8px;" onchange="filterMemoTag(this.value)">
          <option value="">全部标签</option>
          ${allTags.map((t) => `<option value="${escHtml(t)}" ${t === m5State.memoTag ? "selected" : ""}>#${escHtml(t)}</option>`).join("")}
        </select>
        <input id="memoSearchInput" class="input-field" style="width:180px;padding:5px 8px;" placeholder="搜索标题或正文…" value="${escHtml(m5State.memoQuery)}" />
      </div>
      <button class="btn btn-primary btn-sm" onclick="createNewMemoAction()">➕ 新建备忘录</button>
    </div>

    <div class="m5-split-layout" id="memoSplitBody">
      ${buildPersonalMemoSplitHtml()}
    </div>
  `;

  bindDebouncedImeSearch(
    document.getElementById("memoSearchInput"),
    (val) => {
      m5State.memoQuery = val;
      refreshPersonalMemoBody().catch((e) => toast(e.message));
    },
    280
  );
  bindPersonalMemoEditorPaste();
}

window.switchMemoScope = (sc) => {
  m5State.memoScope = sc;
  renderPersonalMemo(document.getElementById("workspaceViewport"));
};
window.filterMemoTag = (tag) => {
  m5State.memoTag = tag;
  renderPersonalMemo(document.getElementById("workspaceViewport"));
};
window.searchMemoInput = (q) => {
  m5State.memoQuery = q;
  if (m5State.memoSearchDebounceTimer) clearTimeout(m5State.memoSearchDebounceTimer);
  m5State.memoSearchDebounceTimer = setTimeout(() => {
    refreshPersonalMemoBody().catch((e) => toast(e.message));
  }, 280);
};
window.selectMemoItem = (id) => {
  m5State.activeMemoId = id;
  renderPersonalMemo(document.getElementById("workspaceViewport"));
};
window.createNewMemoAction = async () => {
  try {
    const res = await api("/api/v1/studio/memos", {
      method: "POST",
      body: JSON.stringify({ title: "新建备忘笔记", content: "", tags: ["随手记"] }),
    });
    m5State.activeMemoId = res.memo.id;
    renderPersonalMemo(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.scheduleMemoAutoSave = () => {
  const badge = document.getElementById("memoSaveStatusBadge");
  if (badge) badge.textContent = "输入中·防抖待存…";
  if (m5State.memoDebounceTimer) clearTimeout(m5State.memoDebounceTimer);
  m5State.memoDebounceTimer = setTimeout(async () => {
    const titleEl = document.getElementById("memoTitleInput");
    const tagsEl = document.getElementById("memoTagsInput");
    const contentEl = document.getElementById("memoContentInput");
    if (!titleEl || !contentEl || !m5State.activeMemoId) return;
    const tags = (tagsEl ? tagsEl.value : "")
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      await api("/api/v1/studio/memos", {
        method: "POST",
        body: JSON.stringify({
          id: m5State.activeMemoId,
          title: titleEl.value,
          content: contentEl.value,
          tags,
        }),
      });
      m5State.memoSaveStatus = "✓ 已自动保存";
      const b2 = document.getElementById("memoSaveStatusBadge");
      if (b2) b2.textContent = m5State.memoSaveStatus;
    } catch (e) {
      toast(e.message);
    }
  }, 650);
};
window.toggleMemoPinAction = async (id, pinned) => {
  const cur = m5State.memos.find((m) => m.id === id);
  if (!cur) return;
  await api("/api/v1/studio/memos", {
    method: "POST",
    body: JSON.stringify({ id, title: cur.title, content: cur.content, tags: cur.tags, pinned }),
  });
  renderPersonalMemo(document.getElementById("workspaceViewport"));
};
window.toggleMemoShareAction = async (memoId, shared) => {
  try {
    await api("/api/v1/studio/memos/share", {
      method: "POST",
      body: JSON.stringify({ memoId, shared, shareNote: shared ? "团队协作共享" : "" }),
    });
    toast(shared ? "🌐 已共享到团队备忘录！" : "↩ 已撤回共享，恢复为仅本人可见！");
    renderPersonalMemo(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.deleteMemoAction = async (memoId) => {
  try {
    await api("/api/v1/studio/memos/delete", {
      method: "POST",
      body: JSON.stringify({ memoId }),
    });
    m5State.activeMemoId = "";
    toast("备忘录已删除");
    renderPersonalMemo(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
async function doUploadMemoFile(fileObj, fallbackName) {
  if (!m5State.activeMemoId) return;
  const fd = new FormData();
  fd.append("memoId", m5State.activeMemoId);
  fd.append("file", fileObj, fileObj.name || fallbackName);
  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
  const res = await fetch(apiBase() + "/api/v1/studio/memos/upload", { method: "POST", headers, body: fd });
  const data = await res.json();
  if (!res.ok) {
    toast(data.error || "附件校验拦截");
    return;
  }
  toast("📎 附件魔数安全校验通过并已插入备忘录");
  renderPersonalMemo(document.getElementById("workspaceViewport"));
}
window.uploadMemoAttachmentFile = async (input) => {
  if (input.files && input.files[0]) {
    await doUploadMemoFile(input.files[0], input.files[0].name);
    input.value = "";
  }
};

// -------------------------------------------------------------------------
// A3. Drama Metrics Daily Report (drama-metrics · V4.1/V4.3 Iron Rules + SVG Chart)
// -------------------------------------------------------------------------
function fmtMetricNum(val, unverified = false) {
  if (val === null || val === undefined) return "-";
  const n = Number(val);
  if (n === 0 && unverified) return "0 (未核验)";
  if (n >= 100000000) return (n / 100000000).toFixed(2) + "亿";
  if (n >= 10000) return (n / 10000).toFixed(1).replace(/\.0$/, "") + "万";
  return String(n);
}

function buildDramaTrendSvg(drama) {
  const snaps = (drama && drama.snapshots) || [];
  if (!snaps.length) return `<div class="muted">暂无历史趋势点</div>`;
  const W = 560;
  const H = 170;
  const padX = 44;
  const padY = 24;
  const vals = snaps.map((s) => Number(s.heat ?? s.favorites ?? s.reservations ?? 0));
  const maxV = Math.max(1, ...vals);
  const minV = Math.min(...vals);
  const span = Math.max(1, maxV - minV);

  const pts = snaps.map((s, idx) => {
    const x = snaps.length === 1 ? W / 2 : padX + (idx * (W - padX * 2)) / (snaps.length - 1);
    const v = Number(s.heat ?? s.favorites ?? s.reservations ?? 0);
    const y = H - padY - ((v - minV) / span) * (H - padY * 2);
    return { x, y, date: s.date.slice(5), label: fmtMetricNum(v) };
  });
  const poly = pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
  const circles = pts
    .map(
      (p) => `<circle cx="${p.x.toFixed(1)}" cy="${p.y.toFixed(1)}" r="4.5" fill="var(--accent)" />
        <text x="${p.x.toFixed(1)}" y="${(p.y - 9).toFixed(1)}" font-size="11" fill="currentColor" text-anchor="middle">${escHtml(p.label)}</text>
        <text x="${p.x.toFixed(1)}" y="${H - 6}" font-size="11" fill="var(--muted)" text-anchor="middle">${escHtml(p.date)}</text>`
    )
    .join("");

  return `<svg viewBox="0 0 ${W} ${H}" style="width:100%;max-width:${W}px;height:auto;background:var(--surface);border-radius:10px;border:1px solid var(--border);">
    <polyline fill="none" stroke="var(--accent)" stroke-width="3" points="${poly}" />
    ${circles}
  </svg>`;
}

async function renderDramaMetrics(vp) {
  const res = await api(`/api/v1/studio/drama-metrics?group=${encodeURIComponent(m5State.dramaGroup)}`);
  m5State.dramas = res.dramas || [];
  if (!m5State.selectedDramaId || !m5State.dramas.some((d) => d.id === m5State.selectedDramaId)) {
    m5State.selectedDramaId = m5State.dramas[0] ? m5State.dramas[0].id : "";
  }
  const activeDrama = m5State.dramas.find((d) => d.id === m5State.selectedDramaId) || null;
  const groups = ["all", "连载主力剧", "新剧追踪", "待播预约季"];

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
        ${groups
          .map(
            (g) =>
              `<button class="btn btn-sm ${m5State.dramaGroup === g ? "btn-primary" : ""}" onclick="setDramaGroupFilter(${jsArg(g)})">${g === "all" ? "全部分组" : escHtml(g)}</button>`
          )
          .join("")}
        <span class="status-tag ok" title="遵循 5.5.98 V4.1 规范">✓ 未核验口径播放量已默认隐藏 · 历史记录永不删减</span>
      </div>
      <div style="display:flex;gap:8px;">
        <button class="btn btn-sm" onclick="toggleDramaBatchImport()">📥 文本 / CSV 批量解析导入</button>
        <a class="btn btn-primary btn-sm" href="${escHtml(authMediaUrl("/api/v1/studio/drama-metrics/export.csv"))}" download="huahua_drama_metrics_v6.csv">⬇ 导出 CSV 日报</a>
      </div>
    </div>

    ${
      m5State.dramaImportOpen
        ? `<div class="card" style="margin-bottom:14px;">
            <h3>📥 批量文本 / CSV 解析导入（自动按「完整剧名+明确季数」同日去重合并、新剧自动入队）</h3>
            <textarea id="dramaBatchInput" class="input-field" rows="4" placeholder="支持自然文本或 CSV，例如：\n杀手第五季 收藏5.8万 热度3920万\n镇北王第三季 预约18.2万\n2026-12-05,绝色生娇,1,650,14900000,0"></textarea>
            <div style="display:flex;justify-content:space-between;align-items:center;margin-top:8px;">
              <label style="font-size:13px;"><input type="checkbox" id="dramaMissingZeroChk" checked /> 预约缺失时记为 0 并标「未核验」（V4.3规范）</label>
              <button class="btn btn-primary btn-sm" onclick="submitDramaBatchImport()">执行解析并入账</button>
            </div>
          </div>`
        : ""
    }

    <div class="card" style="margin-bottom:14px;">
      <h3>➕ 单条快照登记 / 同日指标补录</h3>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(130px,1fr));gap:8px;margin-top:8px;">
        <input id="dmGroupInput" class="input-field" value="连载主力剧" placeholder="分组" />
        <input id="dmTitleInput" class="input-field" placeholder="完整剧名 (如 绝色生娇)" />
        <input id="dmSeasonInput" type="number" class="input-field" value="1" min="1" placeholder="季数" />
        <input id="dmDateInput" type="date" class="input-field" value="${new Date().toISOString().slice(0, 10)}" />
        <input id="dmFavInput" type="number" class="input-field" placeholder="收藏数 (可空)" />
        <input id="dmHeatInput" type="number" class="input-field" placeholder="热度值 (可空)" />
        <input id="dmResvInput" type="number" class="input-field" placeholder="预约数 (缺省记0未核验)" />
        <button class="btn btn-primary" onclick="submitSingleDramaSnapshot()">保存今日快照</button>
      </div>
    </div>

    <div class="grid-cards" style="margin-bottom:16px;">
      ${m5State.dramas
        .map((d) => {
          const last = d.snapshots && d.snapshots.length ? d.snapshots[d.snapshots.length - 1] : {};
          return `<div class="card" style="cursor:pointer;border-color:${d.id === m5State.selectedDramaId ? "var(--accent)" : "var(--border)"};" onclick="selectDramaCard(${jsArg(d.id)})">
            <div style="display:flex;justify-content:space-between;align-items:center;">
              <strong>《${escHtml(d.title)}》第 ${d.season} 季</strong>
              <span class="nav-badge">${escHtml(d.group)}</span>
            </div>
            <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:8px;margin:10px 0;text-align:center;background:var(--surface);padding:8px;border-radius:8px;">
              <div><div class="muted" style="font-size:11.5px;">收藏</div><strong>${escHtml(fmtMetricNum(last.favorites))}</strong></div>
              <div><div class="muted" style="font-size:11.5px;">热度</div><strong>${escHtml(fmtMetricNum(last.heat))}</strong></div>
              <div><div class="muted" style="font-size:11.5px;">预约</div><strong>${escHtml(fmtMetricNum(last.reservations, last.reservationUnverified))}</strong></div>
            </div>
            <div class="muted" style="font-size:12px;">最新快照：${escHtml(last.date || "-")} · 累计 ${d.snapshots.length} 天历史</div>
          </div>`;
        })
        .join("")}
    </div>

    ${
      activeDrama
        ? `<div class="card">
            <h3>📈 《${escHtml(activeDrama.title)}》第 ${activeDrama.season} 季 · 历史趋势曲线与台账明细</h3>
            <div style="margin:12px 0;">${buildDramaTrendSvg(activeDrama)}</div>
            <table class="table-clean">
              <thead><tr><th>快照日期</th><th>收藏数</th><th>热度值</th><th>预约数与核验口径</th></tr></thead>
              <tbody>
                ${activeDrama.snapshots
                  .slice()
                  .reverse()
                  .map(
                    (s) => `<tr>
                      <td><code>${escHtml(s.date)}</code></td>
                      <td>${escHtml(fmtMetricNum(s.favorites))}</td>
                      <td>${escHtml(fmtMetricNum(s.heat))}</td>
                      <td>${escHtml(fmtMetricNum(s.reservations, s.reservationUnverified))}</td>
                    </tr>`
                  )
                  .join("")}
              </tbody>
            </table>
          </div>`
        : ""
    }
  `;
}

window.setDramaGroupFilter = (g) => {
  m5State.dramaGroup = g;
  renderDramaMetrics(document.getElementById("workspaceViewport"));
};
window.selectDramaCard = (id) => {
  m5State.selectedDramaId = id;
  renderDramaMetrics(document.getElementById("workspaceViewport"));
};
window.toggleDramaBatchImport = () => {
  m5State.dramaImportOpen = !m5State.dramaImportOpen;
  renderDramaMetrics(document.getElementById("workspaceViewport"));
};
window.submitSingleDramaSnapshot = async () => {
  try {
    const parseOpt = (id) => {
      const v = document.getElementById(id).value.trim();
      return v === "" ? undefined : Number(v);
    };
    const res = await api("/api/v1/studio/drama-metrics", {
      method: "POST",
      body: JSON.stringify({
        group: document.getElementById("dmGroupInput").value.trim(),
        title: document.getElementById("dmTitleInput").value.trim(),
        season: Number(document.getElementById("dmSeasonInput").value || 1),
        date: document.getElementById("dmDateInput").value,
        favorites: parseOpt("dmFavInput"),
        heat: parseOpt("dmHeatInput"),
        reservations: parseOpt("dmResvInput"),
        missingReservationZero: parseOpt("dmResvInput") === undefined,
      }),
    });
    m5State.selectedDramaId = res.drama.id;
    toast(res.createdNew ? "✅ 新剧已入队并记录首日快照" : "✅ 已同日去重合并更新快照");
    renderDramaMetrics(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.submitDramaBatchImport = async () => {
  try {
    const rawText = document.getElementById("dramaBatchInput").value;
    const missingReservationZero = document.getElementById("dramaMissingZeroChk").checked;
    const res = await api("/api/v1/studio/drama-metrics/import", {
      method: "POST",
      body: JSON.stringify({ rawText, missingReservationZero }),
    });
    m5State.dramaImportOpen = false;
    toast(`✅ 成功解析导入 ${res.importedLines} 条（新增入队 ${res.newDramas} 部，同日合并 ${res.mergedDays} 条）`);
    renderDramaMetrics(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// -------------------------------------------------------------------------
// A4. Daily Work Tasks (daily-work · DESIGN.md 5.5.83 Four-Stage Timestamps)
// -------------------------------------------------------------------------
function buildDailyWorkTasksHtml() {
  const fmtTs = (ts) => (ts ? new Date(ts).toLocaleTimeString("zh-CN", { hour12: false }) : "未记录");
  return m5State.dailyTasks.length
    ? m5State.dailyTasks
        .map((t) => {
          const expanded = m5State.expandedTaskId === t.id;
          return `<div class="card" style="margin-bottom:10px;">
            <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
              <div style="display:flex;align-items:center;gap:10px;">
                <input type="checkbox" ${t.checkedAt ? "checked" : ""} onchange="triggerDailyStage(${jsArg(t.id)}, 'check')" style="width:18px;height:18px;cursor:pointer;" />
                <div>
                  <strong style="font-size:15px;">${escHtml(t.title)}</strong>
                  <div class="muted" style="font-size:12.5px;">负责人：${escHtml(t.assigneeName)} · 日期：<code>${escHtml(t.date)}</code> ${t.dramaName ? `· 剧目：《${escHtml(t.dramaName)}》` : ""}</div>
                </div>
              </div>
              <div style="display:flex;align-items:center;gap:8px;">
                ${
                  t.approved
                    ? `<span class="daily-pass-badge">✓ 已通过</span>`
                    : `<span class="status-tag warn">${escHtml(t.statusLabel)}</span>`
                }
                <button class="btn btn-sm" onclick="toggleExpandDailyTask(${jsArg(t.id)})">${expanded ? "收起编辑" : "内联编辑"}</button>
              </div>
            </div>

            ${t.detail ? `<p class="muted" style="margin:8px 0 6px 28px;">${escHtml(t.detail)}</p>` : ""}

            ${
              expanded
                ? `<div style="margin:10px 0 10px 28px;padding:10px;background:var(--surface);border-radius:8px;display:grid;grid-template-columns:1fr 1fr auto;gap:8px;">
                    <input id="dwEditTitle_${escHtml(t.id)}" class="input-field" value="${escHtml(t.title)}" />
                    <input id="dwEditDetail_${escHtml(t.id)}" class="input-field" value="${escHtml(t.detail || "")}" />
                    <button class="btn btn-primary btn-sm" onclick="saveInlineDailyTask(${jsArg(t.id)}, ${jsArg(t.date)}, ${jsArg(t.assigneeId)}, ${jsArg(t.assigneeName)})">保存修改</button>
                  </div>`
                : ""
            }

            <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:10px;padding-left:28px;">
              <button class="btn btn-sm" onclick="triggerDailyStage(${jsArg(t.id)}, 'check')">☑ 勾选 (${fmtTs(t.checkedAt)})</button>
              <button class="btn btn-sm" onclick="triggerDailyStage(${jsArg(t.id)}, 'morning_submit')">☀ 上午提交 (${fmtTs(t.morningSubmittedAt)})</button>
              <button class="btn btn-sm" onclick="triggerDailyStage(${jsArg(t.id)}, 'afternoon_verify')">✔ 下午核对通过 (${fmtTs(t.afternoonVerifiedAt)})</button>
              <button class="btn btn-sm" onclick="triggerDailyStage(${jsArg(t.id)}, 'asset_submit')">📦 资产提交 (${fmtTs(t.assetSubmittedAt)})</button>
            </div>
          </div>`;
        })
        .join("")
    : `<div class="card muted">当前筛选条件下暂无工作排期记录</div>`;
}

async function refreshDailyWorkList() {
  const listEl = document.getElementById("dailyTasksListContainer");
  if (!listEl) {
    return renderDailyWork(document.getElementById("workspaceViewport"));
  }
  const params = new URLSearchParams();
  if (m5State.dailyDate) params.set("date", m5State.dailyDate);
  if (m5State.dailyAssignee) params.set("assignee", m5State.dailyAssignee);
  const res = await api(`/api/v1/studio/daily-work?${params.toString()}`);
  m5State.dailyTasks = res.tasks || [];
  listEl.innerHTML = buildDailyWorkTasksHtml();
}

async function renderDailyWork(vp) {
  const params = new URLSearchParams();
  if (m5State.dailyDate) params.set("date", m5State.dailyDate);
  if (m5State.dailyAssignee) params.set("assignee", m5State.dailyAssignee);
  const res = await api(`/api/v1/studio/daily-work?${params.toString()}`);
  m5State.dailyTasks = res.tasks || [];

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <label class="muted">排期日期：</label>
        <input type="date" class="input-field" style="width:auto;" value="${escHtml(m5State.dailyDate)}" onchange="setDailyWorkFilter(this.value, m5State.dailyAssignee)" />
        <input id="dailyAssigneeFilterInput" class="input-field" style="width:170px;" placeholder="按人员筛选 (留空全员)" value="${escHtml(m5State.dailyAssignee)}" />
        <button class="btn btn-sm" onclick="setDailyWorkFilter('', '')">显示全部日期</button>
      </div>
      <span class="muted">独立四阶段记录：勾选 / 上午提交 / 下午核对通过 / 资产提交</span>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>📌 新增今日工作排期</h3>
      <div style="display:grid;grid-template-columns:2fr 2fr 1fr auto;gap:8px;margin-top:8px;">
        <input id="dwNewTitle" class="input-field" placeholder="工作排期事项标题（如：第35集粗剪双语字幕核对）" />
        <input id="dwNewDetail" class="input-field" placeholder="具体交付标准与备注说明…" />
        <input id="dwNewDrama" class="input-field" placeholder="关联剧名" />
        <button class="btn btn-primary" onclick="createDailyTaskAction()">添加任务</button>
      </div>
    </div>

    <div id="dailyTasksListContainer">
      ${buildDailyWorkTasksHtml()}
    </div>
  `;

  bindDebouncedImeSearch(
    document.getElementById("dailyAssigneeFilterInput"),
    (val) => {
      m5State.dailyAssignee = val;
      refreshDailyWorkList().catch((e) => toast(e.message));
    },
    280
  );
}

window.setDailyWorkFilter = (d, a) => {
  m5State.dailyDate = d;
  m5State.dailyAssignee = a;
  renderDailyWork(document.getElementById("workspaceViewport"));
};
window.toggleExpandDailyTask = (id) => {
  m5State.expandedTaskId = m5State.expandedTaskId === id ? "" : id;
  renderDailyWork(document.getElementById("workspaceViewport"));
};
window.createDailyTaskAction = async () => {
  try {
    const title = document.getElementById("dwNewTitle").value.trim();
    const detail = document.getElementById("dwNewDetail").value.trim();
    const dramaName = document.getElementById("dwNewDrama").value.trim();
    await api("/api/v1/studio/daily-work", {
      method: "POST",
      body: JSON.stringify({ date: m5State.dailyDate || new Date().toISOString().slice(0, 10), title, detail, dramaName }),
    });
    toast("✅ 工作排期已创建");
    renderDailyWork(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.saveInlineDailyTask = async (id, date, assigneeId, assigneeName) => {
  try {
    const title = document.getElementById("dwEditTitle_" + id).value;
    const detail = document.getElementById("dwEditDetail_" + id).value;
    await api("/api/v1/studio/daily-work", {
      method: "POST",
      body: JSON.stringify({ id, date, assigneeId, assigneeName, title, detail }),
    });
    m5State.expandedTaskId = "";
    toast("✅ 内联编辑已保存");
    renderDailyWork(document.getElementById("workspaceViewport"));
  } catch (e) {
    // Preserve input on failure per DESIGN.md 5.5.83!
    toast("保存未成功（输入已保留）：" + e.message);
  }
};
window.triggerDailyStage = async (taskId, stage) => {
  try {
    await api("/api/v1/studio/daily-work/stage", {
      method: "POST",
      body: JSON.stringify({ taskId, stage }),
    });
    renderDailyWork(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// -------------------------------------------------------------------------
// A5. Drama Collaboration Registry (drama-registry)
// -------------------------------------------------------------------------
async function renderDramaRegistry(vp) {
  const res = await api(`/api/v1/studio/drama-registry?stage=${encodeURIComponent(m5State.registryStage)}&overdue=${m5State.registryOverdueOnly ? "1" : "0"}`);
  m5State.registryItems = res.items || [];
  const stages = [
    { id: "all", label: "全部环节" },
    { id: "pending", label: "待制作" },
    { id: "roughcut", label: "粗剪中" },
    { id: "review", label: "审片中" },
    { id: "completed", label: "已成片" },
  ];

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
      <div style="display:flex;gap:6px;flex-wrap:wrap;">
        ${stages
          .map(
            (s) => `<button class="btn btn-sm ${m5State.registryStage === s.id ? "btn-primary" : ""}" onclick="setRegistryFilter(${jsArg(s.id)}, m5State.registryOverdueOnly)">${escHtml(s.label)}</button>`
          )
          .join("")}
      </div>
      <label style="font-size:13px;cursor:pointer;">
        <input type="checkbox" ${m5State.registryOverdueOnly ? "checked" : ""} onchange="setRegistryFilter(m5State.registryStage, this.checked)" />
        ⏰ 仅看逾期未成片项目
      </label>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>■ 新剧立项与人员指派</h3>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(130px,1fr));gap:8px;margin-top:8px;">
        <input id="regTitle" class="input-field" placeholder="剧集项目名称" />
        <input id="regSeason" type="number" class="input-field" value="1" min="1" placeholder="季数" />
        <input id="regTotalEp" type="number" class="input-field" value="80" min="1" placeholder="总集数" />
        <input id="regAsset" class="input-field" placeholder="资产师" />
        <input id="regAnim" class="input-field" placeholder="动画/剪辑师" />
        <input id="regRev" class="input-field" placeholder="审片人" />
        <input id="regDue" type="date" class="input-field" value="${new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10)}" />
        <button class="btn btn-primary" onclick="createRegistryProject()">登记立项</button>
      </div>
    </div>

    <div class="card">
      <table class="table-clean">
        <thead><tr><th>剧集项目</th><th>集数进度</th><th>资产 / 动画 / 审片</th><th>截止日期</th><th>当前环节流转</th></tr></thead>
        <tbody>
          ${
            m5State.registryItems.length
              ? m5State.registryItems
                  .map(
                    (it) => `<tr>
                      <td>
                        <strong>《${escHtml(it.title)}》第${it.season}季</strong>
                        ${it.isOverdue ? `<span class="status-tag err" style="margin-left:6px;">⏰ 已逾期</span>` : ""}
                        <div class="muted" style="font-size:12px;">${escHtml(it.notes || "")}</div>
                      </td>
                      <td>${it.deliveredEpisodes} / ${it.totalEpisodes} 集</td>
                      <td>资产:${escHtml(it.assetArtist)} · 动画:${escHtml(it.animator)} · 审片:${escHtml(it.reviewer)}</td>
                      <td><code>${escHtml(it.dueDate || "-")}</code></td>
                      <td>
                        <select class="input-field" style="width:auto;padding:4px 8px;" onchange="advanceRegistryStage(${jsArg(it.id)}, this.value)">
                          <option value="pending" ${it.stage === "pending" ? "selected" : ""}>待制作</option>
                          <option value="roughcut" ${it.stage === "roughcut" ? "selected" : ""}>粗剪中</option>
                          <option value="review" ${it.stage === "review" ? "selected" : ""}>审片中</option>
                          <option value="completed" ${it.stage === "completed" ? "selected" : ""}>已成片</option>
                        </select>
                      </td>
                    </tr>`
                  )
                  .join("")
              : `<tr><td colspan="5" class="muted">暂无匹配的协作台账项目</td></tr>`
          }
        </tbody>
      </table>
    </div>
  `;
}

window.setRegistryFilter = (stage, overdue) => {
  m5State.registryStage = stage;
  m5State.registryOverdueOnly = overdue;
  renderDramaRegistry(document.getElementById("workspaceViewport"));
};
window.createRegistryProject = async () => {
  try {
    await api("/api/v1/studio/drama-registry", {
      method: "POST",
      body: JSON.stringify({
        title: document.getElementById("regTitle").value.trim(),
        season: Number(document.getElementById("regSeason").value || 1),
        totalEpisodes: Number(document.getElementById("regTotalEp").value || 80),
        assetArtist: document.getElementById("regAsset").value.trim(),
        animator: document.getElementById("regAnim").value.trim(),
        reviewer: document.getElementById("regRev").value.trim(),
        dueDate: document.getElementById("regDue").value,
        stage: "pending",
      }),
    });
    toast("✅ 剧集立项已登记");
    renderDramaRegistry(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.advanceRegistryStage = async (id, nextStage) => {
  const cur = m5State.registryItems.find((x) => x.id === id);
  if (!cur) return;
  try {
    await api("/api/v1/studio/drama-registry", {
      method: "POST",
      body: JSON.stringify({ ...cur, stage: nextStage }),
    });
    toast("环节状态已流转更新");
    renderDramaRegistry(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// -------------------------------------------------------------------------
// A6. Review Workspace (review-workspace · Frame-Accurate Timepoint Annotations)
// -------------------------------------------------------------------------
async function refreshSandboxMediaList() {
  try {
    const res = await api("/api/v1/sandbox/files");
    m5State.sandboxFiles = res.files || [];
  } catch (_) {
    m5State.sandboxFiles = [];
  }
}

async function renderReviewWorkspace(vp) {
  const [revRes] = await Promise.all([api("/api/v1/studio/reviews"), refreshSandboxMediaList()]);
  m5State.reviewSessions = revRes.sessions || [];
  if (!m5State.activeReviewId || !m5State.reviewSessions.some((s) => s.id === m5State.activeReviewId)) {
    m5State.activeReviewId = m5State.reviewSessions[0] ? m5State.reviewSessions[0].id : "";
  }
  const sess = m5State.reviewSessions.find((s) => s.id === m5State.activeReviewId) || null;
  const videos = m5State.sandboxFiles.filter((f) => f.kind === "video");
  const activeVideoUrl = sess && sess.videoPath ? authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(sess.videoPath)}`) : (videos[0] ? authMediaUrl(videos[0].streamUrl) : "");

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <select class="input-field" style="width:auto;min-width:240px;" onchange="selectReviewSession(this.value)">
          ${m5State.reviewSessions.map((s) => `<option value="${escHtml(s.id)}" ${s.id === m5State.activeReviewId ? "selected" : ""}>《${escHtml(s.dramaTitle)}》${escHtml(s.episodeLabel)} (${(s.annotations || []).length}条批注)</option>`).join("")}
        </select>
        <button class="btn btn-sm" onclick="seedSandboxForM5('review-workspace')">🌱 生成沙箱演示样片</button>
      </div>
      <div style="display:flex;gap:6px;flex-wrap:wrap;">
        <input id="revNewDrama" class="input-field" style="width:140px;" placeholder="新审片剧名" />
        <input id="revNewEp" class="input-field" style="width:110px;" value="第02集" />
        <select id="revNewVideo" class="input-field" style="width:180px;">
          <option value="">关联沙箱成片 (可选)</option>
          ${videos.map((v) => `<option value="${escHtml(v.displayPath)}">${escHtml(v.name)}</option>`).join("")}
        </select>
        <button class="btn btn-primary btn-sm" onclick="createReviewSessionAction()">新建审片单</button>
      </div>
    </div>

    ${
      sess
        ? `<div class="m5-split-layout" style="grid-template-columns:1.1fr 1fr;">
            <div class="card">
              <h3>🎬 成片逐帧预览 · 《${escHtml(sess.dramaTitle)}》${escHtml(sess.episodeLabel)} (${sess.fps} FPS)</h3>
              ${
                activeVideoUrl
                  ? `<video id="reviewVideoPlayer" src="${escHtml(activeVideoUrl)}" controls style="width:100%;max-height:360px;background:#000;border-radius:10px;margin:10px 0;"></video>`
                  : `<div style="height:220px;background:#0f172a;color:#cbd5e1;border-radius:10px;display:flex;align-items:center;justify-content:center;margin:10px 0;">点击上方「🌱 生成沙箱演示样片」即可加载真实 MP4 视频逐帧打点</div>`
              }
              <div style="display:grid;grid-template-columns:auto 120px 1fr auto;gap:8px;align-items:center;">
                <button class="btn btn-sm" onclick="captureCurrentReviewTime()">⏱ 取当前帧</button>
                <input id="revTimeMsInput" type="number" class="input-field" value="1500" placeholder="毫秒 (ms)" />
                <input id="revContentInput" class="input-field" placeholder="输入精确到毫秒/帧的修改意见…" />
                <button class="btn btn-primary btn-sm" onclick="addReviewAnnotationAction(${jsArg(sess.id)})">打点批注</button>
              </div>
            </div>

            <div class="card" style="overflow-y:auto;max-height:600px;">
              <h3>📋 逐帧打点批注闭环（点击时间码直接跳转画面）</h3>
              ${
                (sess.annotations || []).length
                  ? sess.annotations
                      .map(
                        (a) => `<div class="m5-list-item" onclick="seekReviewPlayerToMs(${a.timestampMs})">
                          <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;">
                            <code style="font-weight:700;color:var(--accent);">▶ ${escHtml(a.timecode)}</code>
                            <select class="input-field" style="width:auto;padding:2px 6px;font-size:12px;" onclick="event.stopPropagation()" onchange="changeReviewAnnStatus(${jsArg(sess.id)}, ${jsArg(a.id)}, this.value)">
                              <option value="pending_fix" ${a.status === "pending_fix" ? "selected" : ""}>待修改</option>
                              <option value="fixed" ${a.status === "fixed" ? "selected" : ""}>已返修</option>
                              <option value="approved" ${a.status === "approved" ? "selected" : ""}>核验通过</option>
                            </select>
                          </div>
                          <div style="margin:6px 0;">${escHtml(a.content)}</div>
                          <div class="muted" style="font-size:12px;">批注人：${escHtml(a.authorName)} · 状态：<strong>${escHtml(a.statusLabel)}</strong></div>
                        </div>`
                      )
                      .join("")
                  : `<div class="muted">暂无批注，播放视频点击「打点批注」即可记录精确帧号</div>`
              }
            </div>
          </div>`
        : ""
    }
  `;
}

window.seedSandboxForM5 = async (returnToolId) => {
  try {
    await api("/api/v1/editing/sandbox/seed", { method: "POST", body: "{}" });
    toast("🌱 已在专属沙箱生成标准测试成片与封面素材");
    navigateTo(returnToolId);
  } catch (e) {
    toast(e.message);
  }
};
window.selectReviewSession = (id) => {
  m5State.activeReviewId = id;
  renderReviewWorkspace(document.getElementById("workspaceViewport"));
};
window.createReviewSessionAction = async () => {
  try {
    const res = await api("/api/v1/studio/reviews", {
      method: "POST",
      body: JSON.stringify({
        dramaTitle: document.getElementById("revNewDrama").value.trim() || "风雪断魂刀",
        episodeLabel: document.getElementById("revNewEp").value.trim(),
        videoPath: document.getElementById("revNewVideo").value,
        fps: 30,
      }),
    });
    m5State.activeReviewId = res.session.id;
    renderReviewWorkspace(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.captureCurrentReviewTime = () => {
  const v = document.getElementById("reviewVideoPlayer");
  const inp = document.getElementById("revTimeMsInput");
  if (v && inp) {
    inp.value = String(Math.round((v.currentTime || 0) * 1000));
  }
};
window.seekReviewPlayerToMs = (ms) => {
  const v = document.getElementById("reviewVideoPlayer");
  if (v) {
    v.currentTime = Number(ms || 0) / 1000.0;
    v.pause();
  }
};
window.addReviewAnnotationAction = async (sessionId) => {
  try {
    const v = document.getElementById("reviewVideoPlayer");
    const inp = document.getElementById("revTimeMsInput");
    const timestampMs = inp && inp.value !== "" ? Number(inp.value) : Math.round((v ? v.currentTime : 0) * 1000);
    const content = document.getElementById("revContentInput").value;
    await api("/api/v1/studio/reviews/annotate", {
      method: "POST",
      body: JSON.stringify({ sessionId, timestampMs, category: "画面审片", content }),
    });
    toast("✅ 帧精确批注已记录");
    renderReviewWorkspace(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.changeReviewAnnStatus = async (sessionId, annotationId, status) => {
  try {
    await api("/api/v1/studio/reviews/status", {
      method: "POST",
      body: JSON.stringify({ sessionId, annotationId, status }),
    });
    toast("返修核验状态已更新");
    renderReviewWorkspace(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// -------------------------------------------------------------------------
// Group B: 831 Assistant & Script Center (5 Tools)
// -------------------------------------------------------------------------
async function ensure831MetaLoaded() {
  const res = await api("/api/v1/831/meta");
  m5State.a831Meta = res;
  if (!m5State.a831SelectedProjectId && res.projects && res.projects.length) {
    m5State.a831SelectedProjectId = res.projects[0].id;
  }
  return res;
}

// B1. 831 Batch Analysis (831-batch-analysis · 5.5.88 / 5.5.91 / 5.5.95)
async function render831BatchAnalysis(vp) {
  const meta = await ensure831MetaLoaded();
  const sum = m5State.a831AnalysisResult;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <h3>📊 批量分析 · 831 分镜末秒精确统计与连续分组（5.5.91 / 5.5.95 规则）</h3>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:10px;margin-top:10px;">
        <div>
          <label class="muted">选择剧本文库作品</label>
          <select id="an831Proj" class="input-field" onchange="m5State.a831SelectedProjectId=this.value">
            ${(meta.projects || []).map((p) => `<option value="${escHtml(p.id)}" ${p.id === m5State.a831SelectedProjectId ? "selected" : ""}>${escHtml(p.title)} (${(p.chapters || []).length}章)</option>`).join("")}
          </select>
        </div>
        <div>
          <label class="muted">分镜模板（强校验）</label>
          <select id="an831Tpl" class="input-field" onchange="m5State.a831SelectedTemplateId=this.value">
            <option value="">-- 请选择分镜模板 --</option>
            ${(meta.templates || []).map((t) => `<option value="${escHtml(t.id)}" ${t.id === m5State.a831SelectedTemplateId ? "selected" : ""}>${escHtml(t.name)}${t.supported ? "（已适配）" : "（暂不支持）"}</option>`).join("")}
          </select>
        </div>
        <div>
          <label class="muted">自定义每人分钟数（默认30或35）</label>
          <input id="an831Mpp" type="number" class="input-field" value="${m5State.a831AnalysisMpp}" min="5" max="240" />
        </div>
        <div style="display:flex;align-items:flex-end;gap:8px;">
          <button class="btn btn-primary" onclick="run831AnalysisAction()">立即统计总长与分组</button>
        </div>
      </div>
      <div class="muted" style="margin-top:8px;font-size:12.5px;">
        💡 仅「通用831专用分镜7.2版」放行；自动识别 <code>0-6秒</code>、<code>0—6.5秒</code> 等最终末秒（中段笔误仍按末秒计入），空章与缺秒镜头明确列出待核对而不虚构时长。
      </div>
    </div>

    ${
      sum
        ? `
      <div class="stat-row">
        <div class="stat-box"><div class="muted">全剧已识别总时长</div><div class="stat-value">${escHtml(sum.formattedTotal)}</div><div class="muted">合计 ${sum.totalSeconds} 秒</div></div>
        <div class="stat-box"><div class="muted">已计时 / 总镜头</div><div class="stat-value">${sum.knownShots} / ${sum.totalShots}</div><div class="muted">缺秒待核对：${sum.missingShots} 镜</div></div>
        <div class="stat-box"><div class="muted">空分镜章节数</div><div class="stat-value">${(sum.emptyChapters || []).length}</div><div class="muted">${(sum.emptyChapters || []).length ? escHtml(sum.emptyChapters.join(", ")) : "无空章"}</div></div>
        <div class="stat-box"><div class="muted">连续不重叠分组</div><div class="stat-value">${(sum.groups || []).length} 组</div><div class="muted">按每人 ${sum.minutesPerPerson} 分钟划分</div></div>
      </div>

      ${
        (sum.pendingReviewNotes || []).length
          ? `<div class="card" style="margin-bottom:14px;border-color:#d97706;">
              <h3>⚠ 待人工核对清单（绝不捏造缺失时长）</h3>
              <ul style="margin:6px 0 0 18px;font-size:13px;">
                ${sum.pendingReviewNotes.map((n) => `<li>${escHtml(n)}</li>`).join("")}
              </ul>
            </div>`
          : ""
      }

      <div class="grid-cards" style="margin-bottom:14px;">
        ${(sum.targets || [])
          .map(
            (tg) => `<div class="card">
              <div style="display:flex;justify-content:space-between;">
                <strong>⏱ ${tg.minutes} 分钟范围节点</strong>
                <span class="status-tag ${tg.status === "short" ? "warn" : "ok"}">${escHtml(tg.status)}</span>
              </div>
              <p style="margin-top:8px;font-size:13px;">${escHtml(tg.description)}</p>
            </div>`
          )
          .join("")}
      </div>

      <div class="card" style="margin-bottom:14px;">
        <h3>👥 每人约 ${sum.minutesPerPerson} 分钟连续不重叠分组表</h3>
        <table class="table-clean">
          <thead><tr><th>组别</th><th>起始章节</th><th>结束章节</th><th>包含有效章数</th><th>组内总时长</th><th>核对状态</th></tr></thead>
          <tbody>
            ${(sum.groups || [])
              .map(
                (g) => `<tr>
                  <td><strong>${escHtml(g.assigneeLabel)}</strong></td>
                  <td>${escHtml(g.startChapter)}</td>
                  <td>${escHtml(g.endChapter)}</td>
                  <td>${g.chapterCount} 章</td>
                  <td><code>${escHtml(g.formattedTime)}</code> (${g.seconds}s)</td>
                  <td><span class="status-tag ${g.uncertain ? "warn" : "ok"}">${g.uncertain ? "含待核对镜头" : "完整可靠"}</span></td>
                </tr>`
              )
              .join("")}
          </tbody>
        </table>
      </div>
    `
        : `<div class="card muted">点击上方「立即统计总长与分组」查看 120/150/180 分钟范围与分组明细（尝试切换其他未适配模板可验证强拦截提示）。</div>`
    }
  `;
}

window.run831AnalysisAction = async () => {
  try {
    const projectId = document.getElementById("an831Proj").value;
    const templateId = document.getElementById("an831Tpl").value;
    const minutesPerPerson = Number(document.getElementById("an831Mpp").value || 35);
    m5State.a831SelectedProjectId = projectId;
    m5State.a831SelectedTemplateId = templateId;
    m5State.a831AnalysisMpp = minutesPerPerson;
    const res = await api("/api/v1/831/analysis/run", {
      method: "POST",
      body: JSON.stringify({ projectId, templateId, minutesPerPerson }),
    });
    m5State.a831AnalysisResult = res.summary;
    render831BatchAnalysis(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// B2. 831 Episode Download & Scheduled Continuous Retry (831-episode-download)
async function render831EpisodeDownload(vp) {
  const [meta, batchRes] = await Promise.all([ensure831MetaLoaded(), api("/api/v1/831/batches")]);
  m5State.a831Batches = batchRes.batches || [];
  const latestBatch = m5State.a831Batches[0] || null;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <h3>⬇ 剧集下载 & 定时持续续点生视频（默认统一网关 <code>https://w2.831xz.com</code>）</h3>
        <span class="nav-badge">积分场景：831_video_gen (失败/未点自动退分)</span>
      </div>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(175px,1fr));gap:10px;margin-top:10px;">
        <div>
          <label class="muted">831 网关地址（旧域名自动归一）</label>
          <input id="b831Gateway" class="input-field" value="https://w2.831xz.com" />
        </div>
        <div>
          <label class="muted">剧本作品</label>
          <select id="b831Proj" class="input-field">
            ${(meta.projects || []).map((p) => `<option value="${escHtml(p.id)}" ${p.id === m5State.a831SelectedProjectId ? "selected" : ""}>${escHtml(p.title)}</option>`).join("")}
          </select>
        </div>
        <div>
          <label class="muted">分镜模板（强校验）</label>
          <select id="b831Tpl" class="input-field">
            ${(meta.templates || []).map((t) => `<option value="${escHtml(t.id)}" ${t.id === "831-general-7.2" ? "selected" : ""}>${escHtml(t.name)}</option>`).join("")}
          </select>
        </div>
        <div>
          <label class="muted">开始章节/片段 (如 40-1 或 30)</label>
          <input id="b831Start" class="input-field" value="40-1" />
        </div>
        <div>
          <label class="muted">结束章节/片段 (如 40-3 或 35)</label>
          <input id="b831End" class="input-field" value="40-3" />
        </div>
        <div>
          <label class="muted">并发数 (1~16)</label>
          <input id="b831Conc" type="number" class="input-field" value="4" min="1" max="16" />
        </div>
        <div>
          <label class="muted">未来定时启动 (留空则立即)</label>
          <input id="b831Sched" type="datetime-local" class="input-field" />
        </div>
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-top:12px;">
        <div style="display:flex;gap:14px;flex-wrap:wrap;font-size:13px;">
          <label><input type="checkbox" id="b831ContChk" checked /> 开启失败持续续点模式</label>
          <label><input type="checkbox" id="b831Sim429Chk" /> 模拟尾镜 429 流控（演示部分退分与续点恢复）</label>
          <label><input type="checkbox" id="b831ByokChk" /> 本机自备凭据 (BYOK 零扣分)</label>
        </div>
        <button class="btn btn-primary" onclick="submit831BatchAction()">🚀 创建生视频 / 续点批次</button>
      </div>
    </div>

    ${
      latestBatch
        ? `<div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
              <div>
                <strong>当前批次 <code>${escHtml(latestBatch.id)}</code> · 网关 <code>${escHtml(latestBatch.gatewayUrl)}</code> · 状态：<span class="status-tag ok">${escHtml(latestBatch.state)}</span></strong>
                <div class="muted" style="font-size:12.5px;margin-top:3px;">
                  已成功：<strong>${latestBatch.successCount}</strong> · 失败待续点：<strong>${latestBatch.failedCount}</strong> · 预检拦截(>9图/缺秒)：<strong>${latestBatch.blockedCount}</strong>
                  · 实扣积分：<code>${fmtPoints(latestBatch.settledMicros)}</code>（自动退回：<code>${fmtPoints(latestBatch.refundedMicros)}</code>）
                </div>
              </div>
              <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
                <select class="input-field" style="width:auto;padding:4px 8px;" onchange="set831FailFilter(this.value)">
                  <option value="all" ${m5State.a831FailFilter === "all" ? "selected" : ""}>全部镜头 (${latestBatch.items.length})</option>
                  <option value="over_9_refs" ${m5State.a831FailFilter === "over_9_refs" ? "selected" : ""}>超 9 张参考图拦截</option>
                  <option value="unknown_duration" ${m5State.a831FailFilter === "unknown_duration" ? "selected" : ""}>秒数不明跳过</option>
                  <option value="transient_limit" ${m5State.a831FailFilter === "transient_limit" ? "selected" : ""}>429 流控待续点</option>
                </select>
                <button class="btn btn-primary btn-sm" onclick="control831Batch(${jsArg(latestBatch.id)}, 'enable_continuous')">↻ 持续续点</button>
                <button class="btn btn-danger btn-sm" onclick="control831Batch(${jsArg(latestBatch.id)}, 'stop')">⏹ 停止</button>
                <a class="btn btn-sm" href="${escHtml(authMediaUrl(`/api/v1/831/batches/report.html?batchId=${encodeURIComponent(latestBatch.id)}`))}" download>📄 导出 HTML 核验报告</a>
              </div>
            </div>

            <table class="table-clean">
              <thead><tr><th>章节</th><th>镜头</th><th>参考图数</th><th>时长</th><th>状态</th><th>说明 / 预检结果</th></tr></thead>
              <tbody>
                ${latestBatch.items
                  .filter((it) => m5State.a831FailFilter === "all" || it.failCategory === m5State.a831FailFilter)
                  .map(
                    (it) => `<tr>
                      <td>${escHtml(it.chapterTitle)}</td>
                      <td>${escHtml(it.shotTitle)}</td>
                      <td>${it.refImageCount} 张</td>
                      <td>${it.seconds != null ? `${it.seconds}s` : "-"}</td>
                      <td><span class="status-tag ${it.status === "success" || it.status === "skipped_success" ? "ok" : it.status === "blocked" ? "warn" : "err"}">${escHtml(it.status)}</span></td>
                      <td>${escHtml(it.reason || "")}</td>
                    </tr>`
                  )
                  .join("")}
              </tbody>
            </table>
          </div>`
        : ""
    }
  `;
}

window.set831FailFilter = (f) => {
  m5State.a831FailFilter = f;
  render831EpisodeDownload(document.getElementById("workspaceViewport"));
};
window.submit831BatchAction = async () => {
  try {
    const res = await api("/api/v1/831/batches", {
      method: "POST",
      body: JSON.stringify({
        gatewayUrl: document.getElementById("b831Gateway").value.trim(),
        projectId: document.getElementById("b831Proj").value,
        templateId: document.getElementById("b831Tpl").value,
        startChapter: document.getElementById("b831Start").value.trim(),
        endChapter: document.getElementById("b831End").value.trim(),
        concurrency: Number(document.getElementById("b831Conc").value || 4),
        scheduledAt: document.getElementById("b831Sched").value,
        continuousRetry: document.getElementById("b831ContChk").checked,
        simulateTransient: document.getElementById("b831Sim429Chk").checked,
        byok: document.getElementById("b831ByokChk").checked,
      }),
    });
    await refreshMembership();
    toast(`✅ 831 批次已创建（网关归一：${res.batch.gatewayUrl}）`);
    render831EpisodeDownload(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.control831Batch = async (batchId, action) => {
  try {
    await api("/api/v1/831/batches/control", {
      method: "POST",
      body: JSON.stringify({ batchId, action }),
    });
    await refreshMembership();
    toast(action === "stop" ? "⏹ 已停止持续续点" : "↻ 已执行续点恢复并同步积分结算");
    render831EpisodeDownload(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// B3. Add Script (831-add-script)
function build831AddScriptPreviewHtml(prev) {
  if (!prev) return "";
  return `<div class="card">
    <h3>✅ 解析预览：共拆出 ${(prev.chapters || []).length} 章 · 识别角色：${escHtml((prev.characters || []).join("、") || "无")}</h3>
    <table class="table-clean" style="margin-top:8px;">
      <thead><tr><th>章节号</th><th>章节标题</th><th>对白/动作行数</th><th>结构化分镜数</th></tr></thead>
      <tbody>
        ${(prev.chapters || []).map((c) => `<tr><td><code>${escHtml(c.code)}</code></td><td>${escHtml(c.name)}</td><td>${(c.lines || []).length} 行</td><td>${(c.shots || []).length} 镜</td></tr>`).join("")}
      </tbody>
    </table>
  </div>`;
}

async function render831AddScript(vp) {
  await ensure831MetaLoaded();
  const prev = m5State.a831AddPreview;
  const sampleText = `第1章 破庙拔刀\n林风：门外何人？\n沈青衣：是我，追兵已至断魂崖！\n【镜头1】0-6秒：风雪破庙木门震开，@material[char_lin] 按刀而立。\n【镜头2】0—7.5秒：沈青衣白衣踏雪掠入殿内，剑穗轻颤。\n\n第2章 寒江截击\n玄冥长老：留下残卷！\n【镜头1】0-8秒：寒江孤舟之上双剑交击，火花四溅。`;
  if (typeof m5State.a831DraftTitle !== "string") {
    m5State.a831DraftTitle = "《断魂刀外传·新上传剧本》";
  }
  if (typeof m5State.a831DraftBody !== "string") {
    m5State.a831DraftBody = sampleText;
  }

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <h3>➕ 添加剧本 · 多章节自动拆章与 7.2 场次分镜结构化入库</h3>
      <div style="display:grid;grid-template-columns:2fr 1fr auto;gap:10px;margin:10px 0;">
        <input id="addScpTitle" class="input-field" value="${escHtml(m5State.a831DraftTitle)}" placeholder="剧本名称" oninput="m5State.a831DraftTitle=this.value" />
        <label class="btn btn-sm" style="display:inline-flex;align-items:center;justify-content:center;cursor:pointer;">
          📂 导入本地 .txt / .md 文稿
          <input type="file" class="hidden" accept=".txt,.md" onchange="loadLocalScriptFile(this)" />
        </label>
        <button class="btn btn-sm" onclick="previewAddScriptAction(true)">🔍 结构化拆章预览</button>
      </div>
      <textarea id="addScpBody" class="input-field" rows="10" style="line-height:1.6;" oninput="m5State.a831DraftBody=this.value">${escHtml(m5State.a831DraftBody)}</textarea>
      <div style="display:flex;justify-content:flex-end;gap:10px;margin-top:10px;">
        <button class="btn btn-primary" onclick="previewAddScriptAction(false)">💾 正式保存至 831 共享剧本文库</button>
      </div>
    </div>

    <div id="addScpPreviewContainer">
      ${build831AddScriptPreviewHtml(prev)}
    </div>
  `;
}

window.loadLocalScriptFile = async (input) => {
  if (!input.files || !input.files[0]) return;
  const f = input.files[0];
  const txt = await f.text();
  const nextTitle = f.name.replace(/\.[^.]+$/, "");
  m5State.a831DraftTitle = nextTitle;
  m5State.a831DraftBody = txt;
  const titleEl = document.getElementById("addScpTitle");
  const bodyEl = document.getElementById("addScpBody");
  if (titleEl) titleEl.value = nextTitle;
  if (bodyEl) bodyEl.value = txt;
  input.value = "";
  toast(`📂 已导入本地剧本《${nextTitle}》（${txt.length} 字）`);
};
window.previewAddScriptAction = async (previewOnly) => {
  try {
    const title = document.getElementById("addScpTitle").value.trim();
    const manuscript = document.getElementById("addScpBody").value;
    m5State.a831DraftTitle = title;
    m5State.a831DraftBody = manuscript;
    const res = await api("/api/v1/831/scripts/add", {
      method: "POST",
      body: JSON.stringify({ title, manuscript, previewOnly }),
    });
    m5State.a831AddPreview = res.project;
    if (!previewOnly) {
      m5State.a831SelectedProjectId = res.project.id;
      toast("💾 已入库！现在可在「批量分析」和「剧本查看器」中直接使用");
    } else {
      toast(`✅ 拆章预览完成：共 ${(res.project && res.project.chapters ? res.project.chapters.length : 0)} 章，您的剧本正文已完整保留`);
    }
    const prevHost = document.getElementById("addScpPreviewContainer");
    if (prevHost) {
      prevHost.innerHTML = build831AddScriptPreviewHtml(m5State.a831AddPreview);
    } else {
      render831AddScript(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast(e.message);
  }
};

// B4. One-Click Script Download (831-script-download)
async function render831ScriptDownload(vp) {
  const meta = await ensure831MetaLoaded();
  const projId = m5State.a831SelectedProjectId || (meta.projects[0] && meta.projects[0].id) || "";

  vp.innerHTML = `
    <div class="card">
      <h3>📥 831 剧本一键打包下载（支持按章节区间导出 .txt / .md / .json 归档）</h3>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:10px;margin:14px 0;">
        <div>
          <label class="muted">选择剧本文库</label>
          <select id="dl831Proj" class="input-field" onchange="m5State.a831SelectedProjectId=this.value;render831ScriptDownload(document.getElementById('workspaceViewport'))">
            ${(meta.projects || []).map((p) => `<option value="${escHtml(p.id)}" ${p.id === projId ? "selected" : ""}>${escHtml(p.title)} (${(p.chapters || []).length}章)</option>`).join("")}
          </select>
        </div>
        <div>
          <label class="muted">起始章节 (留空表示首章)</label>
          <input id="dl831Start" class="input-field" placeholder="例如 30 或 40-1" />
        </div>
        <div>
          <label class="muted">结束章节 (留空表示末章)</label>
          <input id="dl831End" class="input-field" placeholder="例如 40-3" />
        </div>
      </div>
      <div style="display:flex;gap:10px;flex-wrap:wrap;">
        <button class="btn btn-primary" onclick="trigger831ArchiveDownload('txt')">⬇ 导出纯文本归档 (.txt)</button>
        <button class="btn" onclick="trigger831ArchiveDownload('md')">⬇ 导出 Markdown 排版稿 (.md)</button>
        <button class="btn" onclick="trigger831ArchiveDownload('json')">⬇ 导出分镜结构化包 (.json)</button>
      </div>
    </div>
  `;
}

window.trigger831ArchiveDownload = (format) => {
  const projectId = document.getElementById("dl831Proj").value;
  const startChapter = document.getElementById("dl831Start").value.trim();
  const endChapter = document.getElementById("dl831End").value.trim();
  const qs = new URLSearchParams({ projectId, startChapter, endChapter, format });
  window.open(authMediaUrl(`/api/v1/831/scripts/export?${qs.toString()}`), "_blank");
};

// B5. Script Viewer (script-viewer · Chapter Tree + Colored Roles + Cross-Chapter Search)
const ROLE_COLORS = ["#0f766e", "#b45309", "#6d28d9", "#be123c", "#1d4ed8", "#15803d"];

async function renderScriptViewer(vp) {
  const meta = await ensure831MetaLoaded();
  const projId = m5State.a831SelectedProjectId || (meta.projects[0] && meta.projects[0].id) || "";
  const projRes = projId ? await api(`/api/v1/831/projects?id=${encodeURIComponent(projId)}`) : { project: null };
  const proj = projRes.project;
  const chaps = (proj && proj.chapters) || [];
  if (!m5State.viewerChapterId || !chaps.some((c) => c.id === m5State.viewerChapterId)) {
    m5State.viewerChapterId = chaps[0] ? chaps[0].id : "";
  }
  const activeChap = chaps.find((c) => c.id === m5State.viewerChapterId) || null;
  const roleColorMap = new Map();
  ((proj && proj.characters) || []).forEach((r, idx) => roleColorMap.set(r, ROLE_COLORS[idx % ROLE_COLORS.length]));

  const highlightText = (txt) => {
    const safe = escHtml(txt);
    const q = m5State.viewerSearchQuery.trim();
    if (!q) return safe;
    const escQ = escHtml(q).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    return safe.replace(new RegExp(escQ, "gi"), (m) => `<mark style="background:#fde047;color:#111;padding:0 2px;border-radius:3px;">${m}</mark>`);
  };

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <select class="input-field" style="width:auto;min-width:240px;" onchange="switchViewerProject(this.value)">
          ${(meta.projects || []).map((p) => `<option value="${escHtml(p.id)}" ${p.id === projId ? "selected" : ""}>${escHtml(p.title)}</option>`).join("")}
        </select>
        <input id="viewerSearchInput" class="input-field" style="width:210px;" value="${escHtml(m5State.viewerSearchQuery)}" placeholder="跨章全文搜索角色或台词…" />
        <button class="btn btn-primary btn-sm" onclick="runViewerSearch(${jsArg(projId)})">🔍 跨章检索</button>
      </div>
      <div style="display:flex;gap:6px;align-items:center;">
        <span class="muted">字号：</span>
        ${[14, 16, 18].map((sz) => `<button class="btn btn-sm ${m5State.viewerFontSize === sz ? "btn-primary" : ""}" onclick="setViewerFontSize(${sz})">${sz}px</button>`).join("")}
      </div>
    </div>

    ${
      m5State.viewerSearchHits.length
        ? `<div class="card" style="margin-bottom:12px;max-height:170px;overflow-y:auto;">
            <strong>🔎 跨章命中 ${m5State.viewerSearchHits.length} 处（点击直接定位章节）：</strong>
            <div style="display:flex;flex-wrap:wrap;gap:6px;margin-top:6px;">
              ${m5State.viewerSearchHits
                .map(
                  (h) => `<button class="btn btn-sm" onclick="jumpViewerChapter(${jsArg(h.chapterId)})">${escHtml(h.chapterName)} #L${h.lineNo}：${escHtml(h.snippet.slice(0, 22))}</button>`
                )
                .join("")}
            </div>
          </div>`
        : ""
    }

    <div class="m5-split-layout" style="grid-template-columns:250px 1fr;">
      <div class="card" style="overflow-y:auto;max-height:620px;">
        <h3 style="margin-bottom:8px;">📑 章节目录树</h3>
        ${chaps
          .map(
            (c) => `<div class="m5-list-item ${c.id === m5State.viewerChapterId ? "active" : ""}" onclick="jumpViewerChapter(${jsArg(c.id)})">
              <strong>${escHtml(c.name)}</strong>
              <div class="muted" style="font-size:12px;">${(c.lines || []).length} 行台词 · ${(c.shots || []).length} 镜</div>
            </div>`
          )
          .join("")}
      </div>

      <div class="card" style="font-size:${m5State.viewerFontSize}px;line-height:1.8;">
        ${
          activeChap
            ? `<h2 style="margin-bottom:12px;">${escHtml(activeChap.name)}</h2>
              <div>
                ${(activeChap.lines || [])
                  .map((ln) =>
                    ln.kind === "dialogue"
                      ? `<div style="margin-bottom:10px;padding:8px 12px;background:var(--surface);border-radius:9px;border-left:4px solid ${roleColorMap.get(ln.character) || "var(--accent)"};">
                          <strong style="color:${roleColorMap.get(ln.character) || "var(--accent)"};">${escHtml(ln.character)}：</strong>
                          <span>「${highlightText(ln.text)}」</span>
                        </div>`
                      : `<p class="muted" style="margin-bottom:8px;">${highlightText(ln.text)}</p>`
                  )
                  .join("")}
              </div>
              ${
                (activeChap.shots || []).length
                  ? `<div style="margin-top:18px;padding-top:12px;border-top:1px solid var(--border);">
                      <h4>🎞 关联 7.2 分镜提示词（${activeChap.shots.length} 镜）</h4>
                      ${activeChap.shots.map((s) => `<div style="margin-top:8px;padding:8px 10px;background:var(--surface);border-radius:8px;font-size:13px;"><strong>${escHtml(s.title)}</strong>：${highlightText(s.videoPrompt)}</div>`).join("")}
                    </div>`
                  : ""
              }`
            : `<div class="muted">暂无章节内容</div>`
        }
      </div>
    </div>
  `;
}

window.switchViewerProject = (id) => {
  m5State.a831SelectedProjectId = id;
  m5State.viewerChapterId = "";
  m5State.viewerSearchHits = [];
  renderScriptViewer(document.getElementById("workspaceViewport"));
};
window.jumpViewerChapter = (cid) => {
  m5State.viewerChapterId = cid;
  renderScriptViewer(document.getElementById("workspaceViewport"));
};
window.setViewerFontSize = (sz) => {
  m5State.viewerFontSize = sz;
  renderScriptViewer(document.getElementById("workspaceViewport"));
};
window.runViewerSearch = async (projId) => {
  const q = document.getElementById("viewerSearchInput").value.trim();
  m5State.viewerSearchQuery = q;
  if (!q) {
    m5State.viewerSearchHits = [];
    renderScriptViewer(document.getElementById("workspaceViewport"));
    return;
  }
  const res = await api(`/api/v1/831/scripts/search?projectId=${encodeURIComponent(projId)}&q=${encodeURIComponent(q)}`);
  m5State.viewerSearchHits = res.hits || [];
  if (m5State.viewerSearchHits[0]) {
    m5State.viewerChapterId = m5State.viewerSearchHits[0].chapterId;
  }
  renderScriptViewer(document.getElementById("workspaceViewport"));
};

// -------------------------------------------------------------------------
// Group C: AI Creation, TTS Voice & Audio Tools (8 Tools)
// -------------------------------------------------------------------------

// C1. Combat Prompt (combat-prompt · Seedance 2.0 <=15s Continuous Sequence)
function renderCombatPrompt(vp) {
  const r = m5State.combatResult;
  const defaultStory = `暴风雪破庙中，林风拔出断魂长刀横挡玄冥长老的幽冥双掌，火星与积雪炸开；林风被震退撞裂石柱嘴角溢血，随即单手撑柱借力旋身跃起，与掠入庙门的沈青衣双剑合璧破开寒霜气浪，一剑劈碎玄冥长老护体黑盾将其逼退至庙门边缘。`;
  if (!m5State.combatDraft) {
    m5State.combatDraft = {
      style: "wuxia_sword",
      env: "风雪古刹青石庭院",
      totalSec: "36",
      materials: "char_linfeng, scene_temple",
      story: defaultStory,
    };
  }
  const cd = m5State.combatDraft;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <h3>⚔ Seedance 2.0 打戏提示词生成器（剧情事件节点自动切分 · 每段严格 ≤15 秒）</h3>
        <span class="nav-badge">积分场景：llm_prompt</span>
      </div>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(175px,1fr));gap:10px;margin:10px 0;">
        <div>
          <label class="muted">战斗动作流派</label>
          <select id="cbStyle" class="input-field" onchange="m5State.combatDraft.style=this.value">
            <option value="wuxia_sword" ${cd.style === "wuxia_sword" ? "selected" : ""}>武侠刀剑冷兵器对决</option>
            <option value="modern_mma" ${cd.style === "modern_mma" ? "selected" : ""}>现代近身格斗 (拳击/MMA)</option>
            <option value="super_chase" ${cd.style === "super_chase" ? "selected" : ""}>高能超凡追逐与特效战斗</option>
          </select>
        </div>
        <div>
          <label class="muted">场景环境设定</label>
          <input id="cbEnv" class="input-field" value="${escHtml(cd.env)}" oninput="m5State.combatDraft.env=this.value" />
        </div>
        <div>
          <label class="muted">目标总时长 (秒)</label>
          <input id="cbTotalSec" type="number" class="input-field" value="${escHtml(cd.totalSec)}" min="6" max="180" oninput="m5State.combatDraft.totalSec=this.value" />
        </div>
        <div>
          <label class="muted">参考图锚点 (@material, 逗号分隔)</label>
          <input id="cbMaterials" class="input-field" value="${escHtml(cd.materials)}" placeholder="如 char_main, scene_ref" oninput="m5State.combatDraft.materials=this.value" />
        </div>
      </div>
      <textarea id="cbStoryInput" class="input-field" rows="4" placeholder="输入原剧情打斗段落…" oninput="m5State.combatDraft.story=this.value">${escHtml(cd.story)}</textarea>
      <div style="display:flex;justify-content:space-between;align-items:center;margin-top:10px;flex-wrap:wrap;gap:8px;">
        <span class="muted">自动附带 2 秒黄金钩子、受击物理反馈、环境破坏与首尾连续衔接锚点</span>
        <div style="display:flex;gap:8px;">
          ${
            r && r.segments && r.segments.length
              ? `<button class="btn btn-sm" onclick="copyTextToClipboard(m5State.combatResult.combinedMarkdown)">📋 一键复制全部分镜</button>
                 <button class="btn btn-sm" onclick="pushCombatToCanvasAction()">▧ 推送至多人协作画布</button>`
              : ""
          }
          <button class="btn btn-primary" onclick="runCombatPromptGen()">⚡ 拆解生成连续打戏提示词</button>
        </div>
      </div>
    </div>

    ${
      r
        ? `<div class="card" style="margin-bottom:12px;border-color:var(--accent);">
            <strong>${escHtml(r.overview)}</strong>
          </div>
          <div class="grid-cards">
            ${(r.segments || [])
              .map(
                (s) => `<div class="card">
                  <div style="display:flex;justify-content:space-between;align-items:center;">
                    <strong>${escHtml(s.title)} · <code>${escHtml(s.timeRangeLabel)}</code></strong>
                    <span class="status-tag ok">${s.durationSec} 秒 (≤15s)</span>
                  </div>
                  <div class="muted" style="font-size:12px;margin:6px 0;">切分节点：${escHtml(s.turningPoint)}</div>
                  <pre style="white-space:pre-wrap;font-family:inherit;font-size:12.5px;background:var(--surface);padding:10px;border-radius:8px;line-height:1.55;">${escHtml(s.fullPrompt)}</pre>
                </div>`
              )
              .join("")}
          </div>`
        : ""
    }
  `;
}

window.copyTextToClipboard = async (txt) => {
  try {
    await navigator.clipboard.writeText(String(txt || ""));
    toast("📋 已复制到剪贴板");
  } catch (_) {
    toast("复制完成");
  }
};
window.runCombatPromptGen = async () => {
  try {
    const storyText = document.getElementById("cbStoryInput").value;
    const style = document.getElementById("cbStyle").value;
    const environment = document.getElementById("cbEnv").value;
    const totalSecRaw = document.getElementById("cbTotalSec").value;
    const matsRaw = document.getElementById("cbMaterials").value.trim();
    m5State.combatDraft = { style, env: environment, totalSec: totalSecRaw, materials: matsRaw, story: storyText };
    const materials = matsRaw
      ? matsRaw.split(/[,，]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name, usage: "角色与场景一致性视觉参考", mediaType: "image" }))
      : [];
    const res = await api("/api/v1/creation/combat-prompt", {
      method: "POST",
      body: JSON.stringify({
        storyText,
        style,
        environment,
        targetTotalSec: Number(totalSecRaw || 36),
        maxSegmentSec: 15,
        materials,
      }),
    });
    m5State.combatResult = res;
    await refreshMembership();
    toast(`✅ 已生成 ${res.segmentCount} 段连续打戏分镜（最大单段 ${res.maxSegmentUsed}s ≤ 15s）`);
    renderCombatPrompt(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.pushCombatToCanvasAction = async () => {
  if (!m5State.combatResult || !m5State.combatResult.segments) return;
  try {
    const res = await api("/api/v1/creation/combat-prompt/push-canvas", {
      method: "POST",
      body: JSON.stringify({ roomId: state.activeRoomId || "room-main-studio", segments: m5State.combatResult.segments }),
    });
    toast(`▧ 已推送 ${res.addedNodeIds.length} 个连续分镜节点至协作画布！`);
    navigateTo("yingce-collab-canvas");
  } catch (e) {
    toast(e.message);
  }
};

// C2. BGM Recommender (bgm-recommender)
function renderBgmRecommender(vp) {
  const r = m5State.bgmResult;
  if (!m5State.bgmDraft) {
    m5State.bgmDraft = {
      script: "破庙外雷声低沉，玄冥长老一步步逼近，林风握紧断魂刀屏住呼吸，下一秒刀光乍现激烈交锋！",
      tags: "古风悬疑, 拔刀爆发, 强卡点",
    };
  }
  const bd = m5State.bgmDraft;
  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;">
        <h3>🎵 BGM 智能推荐（情绪曲线 · BPM 测算 · 卡点切入方案）</h3>
        <span class="nav-badge">积分场景：llm_prompt</span>
      </div>
      <textarea id="bgmScriptInput" class="input-field" rows="4" style="margin:10px 0;" placeholder="粘贴剧本片段或情绪描述…" oninput="m5State.bgmDraft.script=this.value">${escHtml(bd.script)}</textarea>
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <input id="bgmTagsInput" class="input-field" style="max-width:340px;" value="${escHtml(bd.tags)}" placeholder="情绪标签" oninput="m5State.bgmDraft.tags=this.value" />
        <button class="btn btn-primary" onclick="runBgmRecommendAction()">🎵 分析情绪曲线并匹配曲库</button>
      </div>
    </div>

    ${
      r
        ? `<div class="card" style="margin-bottom:14px;">
            <h3>📈 识别主导情绪：${escHtml(r.dominantMood)} · 推荐配乐速度：<code>${escHtml(r.recommendedBpm)}</code></h3>
            <p class="muted" style="margin:6px 0 10px;">${escHtml(r.cuePointSummary)}</p>
            <table class="table-clean">
              <thead><tr><th>段落阶段</th><th>时间窗建议</th><th>情绪张力</th><th>目标 BPM</th><th>混音与切入建议</th></tr></thead>
              <tbody>
                ${(r.emotionCurve || []).map((c) => `<tr><td><strong>${escHtml(c.phase)}</strong></td><td><code>${escHtml(c.timeWindow)}</code></td><td>${escHtml(c.emotion)}</td><td>${c.targetBpm} BPM</td><td>${escHtml(c.mixAdvice)}</td></tr>`).join("")}
              </tbody>
            </table>
          </div>
          <div class="card">
            <h3>🎧 曲库匹配推荐曲目（点击直接试听）</h3>
            <div class="grid-cards" style="margin-top:10px;">
              ${(r.matchedTracks || [])
                .map(
                  (t) => `<div class="card" style="background:var(--surface);">
                    <strong>${escHtml(t.name)}</strong>
                    <div class="muted" style="font-size:12px;margin:4px 0;">分类：${escHtml(t.category)} · 时长：${t.durationSeconds}s ${t.bpm ? `· ${t.bpm} BPM` : ""}</div>
                    <audio controls preload="none" src="${escHtml(authMediaUrl(t.streamUrl))}" style="width:100%;height:34px;margin-top:6px;"></audio>
                  </div>`
                )
                .join("")}
            </div>
          </div>`
        : ""
    }
  `;
}

window.runBgmRecommendAction = async () => {
  try {
    const scriptExcerpt = document.getElementById("bgmScriptInput").value;
    const tagsRaw = document.getElementById("bgmTagsInput").value;
    m5State.bgmDraft = { script: scriptExcerpt, tags: tagsRaw };
    const moodTags = tagsRaw.split(/[,，]/).map((s) => s.trim()).filter(Boolean);
    const res = await api("/api/v1/creation/bgm-recommend", {
      method: "POST",
      body: JSON.stringify({ scriptExcerpt, moodTags }),
    });
    m5State.bgmResult = res;
    await refreshMembership();
    renderBgmRecommender(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// C3. AI Manga Assistant (ai-manga-assistant)
async function renderAiMangaAssistant(vp) {
  const res = await api("/api/v1/creation/manga/characters");
  m5State.mangaChars = res.characters || [];
  const mr = m5State.mangaResult;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;">
        <h3>🎨 AI 漫剧助手 · 角色固定外貌锚点卡管理</h3>
        <span class="nav-badge">积分场景：manga_gen</span>
      </div>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(140px,1fr));gap:8px;margin-top:10px;">
        <input id="mcName" class="input-field" placeholder="角色名 (如 陆小棠)" />
        <input id="mcTag" class="input-field" placeholder="@material[char_xt]" />
        <input id="mcHair" class="input-field" placeholder="发型发色 (如 双丸子头乌发)" />
        <input id="mcEyes" class="input-field" placeholder="瞳色神态 (如 灵动杏眼)" />
        <input id="mcOutfit" class="input-field" placeholder="固定服饰 (如 鹅黄劲装短裙)" />
        <input id="mcProp" class="input-field" placeholder="随身武器/道具" />
        <button class="btn btn-primary" onclick="saveMangaCharAction()">➕ 保存角色卡</button>
      </div>
      <div class="grid-cards" style="margin-top:12px;">
        ${m5State.mangaChars
          .map(
            (c) => `<div class="card" style="background:var(--surface);">
              <div style="display:flex;justify-content:space-between;">
                <strong>${escHtml(c.name)}</strong>
                <code>${escHtml(c.materialTag)}</code>
              </div>
              <div class="muted" style="font-size:12.5px;margin-top:6px;">
                发型：${escHtml(c.hair)} · 瞳色：${escHtml(c.eyes)}<br/>
                服饰：${escHtml(c.outfit)} ${c.weaponOrProp ? `· 道具：${escHtml(c.weaponOrProp)}` : ""}
              </div>
            </div>`
          )
          .join("")}
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>⚡ 批量分镜角色锚点自动注入（保持全剧人物外貌 100% 一致）</h3>
      <textarea id="mcShotsInput" class="input-field" rows="4" style="margin:8px 0;" oninput="m5State.mangaShotsDraft=this.value">${escHtml(
        typeof m5State.mangaShotsDraft === "string"
          ? m5State.mangaShotsDraft
          : "林风站在风雪庙门前按刀凝视远方\n沈青衣从飞檐飘然而下落在林风身侧，递过天机卷轴\n林风与沈青衣背靠背迎战黑衣追兵"
      )}</textarea>
      <div style="display:flex;justify-content:flex-end;">
        <button class="btn btn-primary" onclick="runMangaInjectAction()">🎨 一键注入角色锚点生成分镜词</button>
      </div>
    </div>

    ${
      mr
        ? `<div class="card">
            <h3>✅ 已注入角色一致性分镜提示词（共 ${(mr.shots || []).length} 条）</h3>
            ${(mr.shots || [])
              .map(
                (s) => `<div style="margin-top:10px;padding:10px;background:var(--surface);border-radius:8px;">
                  <div style="display:flex;justify-content:space-between;margin-bottom:4px;">
                    <strong>镜头 #${s.shotIndex}（识别角色：${escHtml((s.matchedRoles || []).join("、"))}）</strong>
                    <button class="btn btn-sm" onclick="copyTextToClipboard(${jsArg(s.consistentPrompt)})">复制</button>
                  </div>
                  <div style="font-size:13px;line-height:1.6;">${escHtml(s.consistentPrompt)}</div>
                </div>`
              )
              .join("")}
          </div>`
        : ""
    }
  `;
}

window.saveMangaCharAction = async () => {
  try {
    const shotsEl = document.getElementById("mcShotsInput");
    if (shotsEl) m5State.mangaShotsDraft = shotsEl.value;
    await api("/api/v1/creation/manga/characters", {
      method: "POST",
      body: JSON.stringify({
        name: document.getElementById("mcName").value.trim(),
        materialTag: document.getElementById("mcTag").value.trim(),
        hair: document.getElementById("mcHair").value.trim(),
        eyes: document.getElementById("mcEyes").value.trim(),
        outfit: document.getElementById("mcOutfit").value.trim(),
        weaponOrProp: document.getElementById("mcProp").value.trim(),
      }),
    });
    toast("✅ 漫剧角色锚点卡已保存");
    renderAiMangaAssistant(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.runMangaInjectAction = async () => {
  try {
    const rawVal = document.getElementById("mcShotsInput").value;
    m5State.mangaShotsDraft = rawVal;
    const rawShots = rawVal.split("\n").map((s) => s.trim()).filter(Boolean);
    const res = await api("/api/v1/creation/manga/generate", {
      method: "POST",
      body: JSON.stringify({ characterIds: m5State.mangaChars.map((c) => c.id), rawShots, ratio: "9:16" }),
    });
    m5State.mangaResult = res;
    await refreshMembership();
    toast("✅ 角色外貌锚点批量注入完成");
    renderAiMangaAssistant(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// C4. Cover Generator (cover-generator · SVG/PNG + Photoshop .jsx)
function renderCoverGenerator(vp) {
  const r = m5State.coverResult;
  if (!m5State.coverDraft) {
    m5State.coverDraft = {
      title: "风雪断魂刀",
      sub: "一刀斩尽天下敌 · 逆袭高燃",
      ratio: "9:16",
      palette: "jade_wuxia",
      start: "1",
      end: "3",
      prompt: "冷冽风雪古刹，主角仗刀逆光剪影，电影级体积光",
    };
  }
  const cvd = m5State.coverDraft;
  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;">
        <h3>🖌 剧集封面批量生成（9:16 / 16:9 / 4:5 海报直出 + Photoshop .jsx 自动化脚本）</h3>
        <span class="nav-badge">积分场景：image_gen</span>
      </div>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:10px;margin:10px 0;">
        <div><label class="muted">剧名大字</label><input id="covTitle" class="input-field" value="${escHtml(cvd.title)}" oninput="m5State.coverDraft.title=this.value" /></div>
        <div><label class="muted">爆款副标题</label><input id="covSub" class="input-field" value="${escHtml(cvd.sub)}" oninput="m5State.coverDraft.sub=this.value" /></div>
        <div><label class="muted">画幅比例</label>
          <select id="covRatio" class="input-field" onchange="m5State.coverDraft.ratio=this.value">
            <option value="9:16" ${cvd.ratio === "9:16" ? "selected" : ""}>9:16 竖屏短剧</option>
            <option value="16:9" ${cvd.ratio === "16:9" ? "selected" : ""}>16:9 横屏 2K</option>
            <option value="4:5" ${cvd.ratio === "4:5" ? "selected" : ""}>4:5 社媒海报</option>
          </select>
        </div>
        <div><label class="muted">视觉配色方案</label>
          <select id="covPalette" class="input-field" onchange="m5State.coverDraft.palette=this.value">
            <option value="jade_wuxia" ${cvd.palette === "jade_wuxia" ? "selected" : ""}>青玉武侠金</option>
            <option value="crimson_gold" ${cvd.palette === "crimson_gold" ? "selected" : ""}>赤焰黑金爽剧</option>
            <option value="night_neon" ${cvd.palette === "night_neon" ? "selected" : ""}>赛博深海霓虹</option>
            <option value="royal_purple" ${cvd.palette === "royal_purple" ? "selected" : ""}>紫金古言权谋</option>
          </select>
        </div>
        <div><label class="muted">起始集</label><input id="covStart" type="number" class="input-field" value="${escHtml(cvd.start)}" min="1" oninput="m5State.coverDraft.start=this.value" /></div>
        <div><label class="muted">结束集</label><input id="covEnd" type="number" class="input-field" value="${escHtml(cvd.end)}" min="1" oninput="m5State.coverDraft.end=this.value" /></div>
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;">
        <input id="covPrompt" class="input-field" style="max-width:420px;" value="${escHtml(cvd.prompt)}" placeholder="画面构图描述…" oninput="m5State.coverDraft.prompt=this.value" />
        <div style="display:flex;gap:8px;">
          ${r && r.photoshopJsx ? `<button class="btn btn-sm" onclick="downloadBlobText(m5State.coverResult.photoshopJsx, 'huahua_batch_cover.jsx', 'text/javascript')">⬇ 导出 Photoshop 批量脚本 (.jsx)</button>` : ""}
          <button class="btn btn-primary" onclick="runCoverGenerateAction()">🖌 批量生成剧集封面</button>
        </div>
      </div>
    </div>

    ${
      r
        ? `<div class="grid-cards">
            ${(r.posters || [])
              .map(
                (p, idx) => `<div class="card" style="text-align:center;">
                  <div style="max-width:230px;margin:0 auto 10px;border-radius:10px;overflow:hidden;border:1px solid var(--border);">${p.svgMarkup}</div>
                  <div style="display:flex;justify-content:center;gap:8px;">
                    <a class="btn btn-sm" href="${escHtml(p.pngDataURI || p.pngDataUri)}" download="${escHtml(r.dramaTitle)}_第${p.episode}集.png">⬇ PNG 底图</a>
                    <button class="btn btn-sm" onclick="downloadPosterSvgByIdx(${idx})">⬇ 矢量海报 (.svg)</button>
                  </div>
                </div>`
              )
              .join("")}
          </div>`
        : ""
    }
  `;
}

window.downloadBlobText = (content, fileName, mime) => {
  const blob = new Blob([content], { type: mime || "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = fileName;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
};
window.downloadPosterSvgByIdx = (idx) => {
  const p = m5State.coverResult && m5State.coverResult.posters && m5State.coverResult.posters[idx];
  if (!p) return;
  window.downloadBlobText(p.svgMarkup, `${m5State.coverResult.dramaTitle}_第${p.episode}集.svg`, "image/svg+xml;charset=utf-8");
};
window.runCoverGenerateAction = async () => {
  try {
    const title = document.getElementById("covTitle").value.trim();
    const sub = document.getElementById("covSub").value.trim();
    const ratio = document.getElementById("covRatio").value;
    const palette = document.getElementById("covPalette").value;
    const startRaw = document.getElementById("covStart").value;
    const endRaw = document.getElementById("covEnd").value;
    const prompt = document.getElementById("covPrompt").value.trim();
    m5State.coverDraft = { title, sub, ratio, palette, start: startRaw, end: endRaw, prompt };
    const res = await api("/api/v1/creation/covers/generate", {
      method: "POST",
      body: JSON.stringify({
        dramaTitle: title,
        subtitle: sub,
        aspectRatio: ratio,
        palette,
        episodeStart: Number(startRaw || 1),
        episodeEnd: Number(endRaw || 3),
        visualPrompt: prompt,
      }),
    });
    m5State.coverResult = res;
    await refreshMembership();
    toast(`✅ 已生成 ${res.posters.length} 张封面海报及配套 Photoshop .jsx 脚本`);
    renderCoverGenerator(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// C5. TTS Studio (tts-studio · VoxCPM + Harmonic WAV + Canvas Real-time Waveform)
async function renderTtsStudio(vp) {
  const res = await api("/api/v1/creation/tts/voices");
  m5State.ttsVoices = res.voices || [];
  m5State.ttsHistory = res.history || [];

  const voiceOpts = m5State.ttsVoices
    .map((v) => `<option value="${escHtml(v.id)}">${escHtml(v.name)} (${escHtml(v.styleTag)})</option>`)
    .join("");

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <h3>🎙 TTS 配音工作台 1 & 2 (VoxCPM 零样本克隆 + 内置谐波语音合成器 + Canvas 实时波形)</h3>
        <span class="nav-badge">积分场景：tts_synth</span>
      </div>

      <div style="padding:10px;background:var(--surface);border-radius:9px;margin:10px 0;display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <strong>🧬 上传参考音频克隆新音色：</strong>
        <input id="cloneVoiceName" class="input-field" style="width:160px;" placeholder="新音色名称 (如 反派少主)" />
        <input id="cloneVoiceTag" class="input-field" style="width:150px;" value="参考音频克隆" />
        <input id="cloneVoiceFile" type="file" accept=".wav,.mp3,.ogg,.m4a" style="font-size:12.5px;" />
        <button class="btn btn-sm" onclick="uploadVoiceCloneAction()">上传并克隆</button>
      </div>

      <div style="display:grid;grid-template-columns:130px 220px 120px 1fr;gap:8px;margin-bottom:8px;">
        <input id="ttsRole1" class="input-field" value="林风" />
        <select id="ttsVoice1" class="input-field">${voiceOpts}</select>
        <input id="ttsEmo1" class="input-field" value="冷峻果断" />
        <input id="ttsText1" class="input-field" value="门外风雪这么急，阁下还要藏头露尾吗？" />
      </div>
      <div style="display:grid;grid-template-columns:130px 220px 120px 1fr;gap:8px;margin-bottom:10px;">
        <input id="ttsRole2" class="input-field" value="沈青衣" />
        <select id="ttsVoice2" class="input-field">${voiceOpts}</select>
        <input id="ttsEmo2" class="input-field" value="清冷警惕" />
        <input id="ttsText2" class="input-field" value="林风小心，他的掌力带有玄冥寒毒！" />
      </div>

      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <input id="ttsVoxEndpoint" class="input-field" style="max-width:340px;" placeholder="可选：本机 VoxCPM 服务地址 (留空使用内置高保真合成)" />
        <button class="btn btn-primary" onclick="runTtsBatchSynthesize()">🎙 批量合成多角色配音 (.wav)</button>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>🌊 Canvas 实时音频波形可视化试听器</h3>
      <canvas id="ttsWaveformCanvas" class="waveform-canvas" width="760" height="72"></canvas>
      <audio id="ttsMasterAudio" controls style="width:100%;margin-top:8px;"></audio>
    </div>

    <div class="card">
      <h3>📜 已合成配音条目（点击「▶ 波形试听」同步驱动上方 Canvas 实时频谱包络）</h3>
      <table class="table-clean">
        <thead><tr><th>角色</th><th>选用音色</th><th>时长</th><th>台词正文</th><th>操作</th></tr></thead>
        <tbody>
          ${
            m5State.ttsHistory.length
              ? m5State.ttsHistory
                  .map(
                    (it, idx) => `<tr>
                      <td><strong>${escHtml(it.character)}</strong></td>
                      <td>${escHtml(it.voiceName)}</td>
                      <td><code>${it.durationSec}s</code></td>
                      <td>${escHtml(it.text)}</td>
                      <td style="display:flex;gap:6px;">
                        <button class="btn btn-primary btn-sm" onclick="playTtsItemOnCanvas(${idx})">▶ 波形试听</button>
                        <a class="btn btn-sm" href="${escHtml(authMediaUrl(it.audioUrl))}" download="${escHtml(it.character)}_${escHtml(it.id)}.wav">⬇ .wav</a>
                      </td>
                    </tr>`
                  )
                  .join("")
              : `<tr><td colspan="5" class="muted">点击上方「批量合成多角色配音」立即生成真实可播放 .wav 语音</td></tr>`
          }
        </tbody>
      </table>
    </div>
  `;

  if (m5State.ttsHistory[0]) {
    drawStaticWaveformPeaks("ttsWaveformCanvas", m5State.ttsHistory[0].waveformPeaks || [], 0);
  }
}

function drawStaticWaveformPeaks(canvasId, peaks, progressRatio = 0) {
  const cv = document.getElementById(canvasId);
  if (!cv) return;
  const ctx = cv.getContext("2d");
  const W = cv.width;
  const H = cv.height;
  ctx.clearRect(0, 0, W, H);
  const arr = peaks && peaks.length ? peaks : Array.from({ length: 64 }, (_, i) => 0.25 + 0.55 * Math.abs(Math.sin(i * 0.35)));
  const barW = W / arr.length;
  for (let i = 0; i < arr.length; i++) {
    const ratio = i / arr.length;
    const h = Math.max(4, arr[i] * (H - 12));
    ctx.fillStyle = ratio <= progressRatio ? "#16a34a" : "rgba(100, 116, 139, 0.42)";
    ctx.fillRect(i * barW + 1, (H - h) / 2, Math.max(2, barW - 2.5), h);
  }
}

window.playTtsItemOnCanvas = (idx) => {
  const item = m5State.ttsHistory[idx];
  const audio = document.getElementById("ttsMasterAudio");
  if (!item || !audio) return;
  audio.src = authMediaUrl(item.audioUrl);
  audio.play().catch(() => {});
  if (m5State.ttsWaveAnimId) cancelAnimationFrame(m5State.ttsWaveAnimId);
  const tick = () => {
    if (!document.getElementById("ttsWaveformCanvas")) return;
    const prog = audio.duration > 0 ? audio.currentTime / audio.duration : 0;
    drawStaticWaveformPeaks("ttsWaveformCanvas", item.waveformPeaks || [], prog);
    if (!audio.paused && !audio.ended) {
      m5State.ttsWaveAnimId = requestAnimationFrame(tick);
    }
  };
  audio.onplay = () => {
    m5State.ttsWaveAnimId = requestAnimationFrame(tick);
  };
  tick();
};

window.uploadVoiceCloneAction = async () => {
  const fileEl = document.getElementById("cloneVoiceFile");
  const name = document.getElementById("cloneVoiceName").value.trim();
  const styleTag = document.getElementById("cloneVoiceTag").value.trim();
  if (!fileEl.files || !fileEl.files[0]) {
    toast("请先选择参考音频文件 (.wav / .mp3 / .ogg / .m4a)");
    return;
  }
  const fd = new FormData();
  fd.append("name", name || "自定义克隆音色");
  fd.append("styleTag", styleTag);
  fd.append("file", fileEl.files[0]);
  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
  headers["X-Huahua-Machine-Id"] = resolveClientMachineId();
  const res = await fetch(apiBase() + "/api/v1/creation/tts/clone", { method: "POST", headers, body: fd });
  const data = await res.json();
  if (!res.ok) {
    const errCode = data.errorCode || data.code || "";
    if (res.status === 402 || errCode === "MACHINE_MISMATCH" || errCode === "MACHINE_FROZEN" || errCode === "ACCOUNT_MACHINE_BOUND") {
      openLicenseModal({ alertCode: errCode, alertMessage: data.error, quotaData: data });
    }
    toast(data.error || "音色克隆失败");
    return;
  }
  refreshLicenseStatus({ silent: true });
  toast("🧬 参考音色克隆入库成功：" + data.voice.name);
  renderTtsStudio(document.getElementById("workspaceViewport"));
};

window.runTtsBatchSynthesize = async () => {
  try {
    const lines = [
      {
        character: document.getElementById("ttsRole1").value,
        voiceId: document.getElementById("ttsVoice1").value,
        emotion: document.getElementById("ttsEmo1").value,
        text: document.getElementById("ttsText1").value,
        speed: 1.0,
      },
      {
        character: document.getElementById("ttsRole2").value,
        voiceId: document.getElementById("ttsVoice2").value,
        emotion: document.getElementById("ttsEmo2").value,
        text: document.getElementById("ttsText2").value,
        speed: 1.05,
      },
    ].filter((x) => x.text.trim() !== "");
    await api("/api/v1/creation/tts/synthesize", {
      method: "POST",
      body: JSON.stringify({
        voxCpmEndpoint: document.getElementById("ttsVoxEndpoint").value.trim(),
        lines,
      }),
    });
    await refreshMembership();
    toast("✅ 多角色 .wav 语音合成完成！");
    await renderTtsStudio(document.getElementById("workspaceViewport"));
    window.playTtsItemOnCanvas(0);
  } catch (e) {
    toast(e.message);
  }
};

// C6. Copywriting & Pure Go .docx Export (copywriting)
function renderCopywriting(vp) {
  const r = m5State.copyResult;
  const sample = `0-3秒：[音效：暴风雪破门声] 林风：“是谁在门外装神弄鬼？”\n3-6.5秒：（特写镜头推进）玄冥长老冷笑：“交出断魂残卷，饶你不死！”\n6.5-10秒：[屏幕道具：寒冰古卷发光] 沈青衣：“凭你也配染指师门信物！”`;
  if (!m5State.copyDraft) {
    m5State.copyDraft = {
      mode: "extract_72_dialogue",
      title: "《风雪断魂刀》第30集台词整理稿",
      inputText: sample,
    };
  }
  const cwd = m5State.copyDraft;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <h3>✍ 文案处理（7.2 纯净台词提取 · 字幕智能断句清洗 · 推剧解说词润色 · 原生 Word .docx 导出）</h3>
      <div style="display:grid;grid-template-columns:220px 1fr auto;gap:10px;margin:10px 0;">
        <select id="cwModeSelect" class="input-field" onchange="m5State.copyDraft.mode=this.value">
          <option value="extract_72_dialogue" ${cwd.mode === "extract_72_dialogue" ? "selected" : ""}>7.2 分镜提取纯净角色对白</option>
          <option value="clean_subtitles" ${cwd.mode === "clean_subtitles" ? "selected" : ""}>SRT 字幕去时间轴与智能断句</option>
          <option value="polish_promo" ${cwd.mode === "polish_promo" ? "selected" : ""}>爆款短剧解说推文润色</option>
        </select>
        <input id="cwTitleInput" class="input-field" value="${escHtml(cwd.title)}" placeholder="导出 Word 文档标题" oninput="m5State.copyDraft.title=this.value" />
        <button class="btn btn-primary" onclick="runCopywritingAction()">⚡ 执行文案处理</button>
      </div>
      <textarea id="cwInputText" class="input-field" rows="6" oninput="m5State.copyDraft.inputText=this.value">${escHtml(cwd.inputText)}</textarea>
    </div>

    ${
      r
        ? `<div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
              <strong>处理完成：共 ${r.lineCount} 行 · ${r.charCount} 字</strong>
              <div style="display:flex;gap:8px;">
                <button class="btn btn-sm" onclick="copyTextToClipboard(m5State.copyResult.processedText)">📋 复制结果</button>
                <button class="btn btn-primary btn-sm" onclick="downloadCopywritingDocx()">📄 导出 Microsoft Word (.docx)</button>
              </div>
            </div>
            <textarea id="cwOutputText" class="input-field" rows="8">${escHtml(r.processedText)}</textarea>
          </div>`
        : ""
    }
  `;
}

window.runCopywritingAction = async () => {
  try {
    const mode = document.getElementById("cwModeSelect").value;
    const title = document.getElementById("cwTitleInput").value.trim();
    const inputText = document.getElementById("cwInputText").value;
    m5State.copyDraft = { mode, title, inputText };
    const res = await api("/api/v1/creation/copywriting/process", {
      method: "POST",
      body: JSON.stringify({ mode, title, inputText }),
    });
    m5State.copyResult = res;
    renderCopywriting(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.downloadCopywritingDocx = async () => {
  try {
    const title = document.getElementById("cwTitleInput") ? document.getElementById("cwTitleInput").value.trim() : "花花文案导出";
    const text = document.getElementById("cwOutputText") ? document.getElementById("cwOutputText").value : (m5State.copyResult ? m5State.copyResult.processedText : "");
    const headers = { "Content-Type": "application/json" };
    if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
    const res = await fetch(apiBase() + "/api/v1/creation/copywriting/export.docx", {
      method: "POST",
      headers,
      body: JSON.stringify({ title, subtitle: "由花花工具箱 6.0 纯正 OpenXML 引擎生成", text }),
    });
    if (!res.ok) throw new Error("导出 .docx 失败");
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${title || "huahua_copywriting"}.docx`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 2000);
    toast("📄 Word (.docx) 文档已生成下载，可直接用 Office / WPS 打开！");
  } catch (e) {
    toast(e.message);
  }
};

// C7. Subtitle Removal (subtitle-removal · Visual Box + FFmpeg delogo + Sandbox + Billing)
async function renderSubtitleRemoval(vp) {
  await refreshSandboxMediaList();
  const videos = m5State.sandboxFiles.filter((f) => f.kind === "video");
  if (!m5State.subSelectedVideo && videos[0]) {
    m5State.subSelectedVideo = videos[0].displayPath;
  }
  const b = m5State.subBox;
  const activeVid = videos.find((v) => v.displayPath === m5State.subSelectedVideo);

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <h3>🧼 视频硬字幕区域擦除（可视化框选 + FFmpeg <code>delogo</code> 重绘 + 沙箱路径防护）</h3>
        <div style="display:flex;gap:8px;align-items:center;">
          <button class="btn btn-sm" onclick="seedSandboxForM5('subtitle-removal')">🌱 生成沙箱测试视频</button>
          <span class="nav-badge">积分场景：video_inpaint</span>
        </div>
      </div>

      <div class="m5-split-layout" style="grid-template-columns:360px 1fr;margin-top:12px;min-height:420px;">
        <div>
          <div class="sub-crop-stage" id="subCropStage">
            ${
              activeVid
                ? `<video src="${escHtml(authMediaUrl(activeVid.streamUrl))}" muted loop autoplay playsinline style="width:100%;height:100%;object-fit:cover;"></video>`
                : `<div style="padding:24px;color:#94a3b8;text-align:center;margin-top:120px;">请点击右上角「生成沙箱测试视频」加载源片</div>`
            }
            <div id="subCropOverlay" class="sub-crop-box" style="left:${b.x}%;top:${b.y}%;width:${b.width}%;height:${b.height}%;">
              硬字幕擦除框
            </div>
          </div>
        </div>

        <div class="card" style="background:var(--surface);">
          <div class="form-row">
            <label>选择沙箱内源视频文件（严格通过 SandboxResolver 防越界校验）</label>
            <select id="subVideoSelect" class="input-field" onchange="m5State.subSelectedVideo=this.value;renderSubtitleRemoval(document.getElementById('workspaceViewport'))">
              <option value="">-- 请选择源视频 --</option>
              ${videos.map((v) => `<option value="${escHtml(v.displayPath)}" ${v.displayPath === m5State.subSelectedVideo ? "selected" : ""}>${escHtml(v.displayPath)}</option>`).join("")}
            </select>
          </div>

          <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;margin:12px 0;">
            <div><label class="muted">X 起点 (%): <span id="subXVal">${b.x}</span>%</label><input type="range" min="1" max="90" value="${b.x}" style="width:100%;" oninput="updateSubCropBox('x', this.value)" /></div>
            <div><label class="muted">Y 起点 (%): <span id="subYVal">${b.y}</span>%</label><input type="range" min="1" max="92" value="${b.y}" style="width:100%;" oninput="updateSubCropBox('y', this.value)" /></div>
            <div><label class="muted">擦除宽度 (%): <span id="subWVal">${b.width}</span>%</label><input type="range" min="5" max="96" value="${b.width}" style="width:100%;" oninput="updateSubCropBox('width', this.value)" /></div>
            <div><label class="muted">擦除高度 (%): <span id="subHVal">${b.height}</span>%</label><input type="range" min="4" max="45" value="${b.height}" style="width:100%;" oninput="updateSubCropBox('height', this.value)" /></div>
          </div>

          <button class="btn btn-primary" onclick="runSubtitleRemovalAction()">🧼 执行 FFmpeg delogo 硬字幕擦除导出</button>

          ${
            m5State.subResult
              ? `<div class="card" style="margin-top:14px;">
                  <strong>✅ 擦除完成：<code>${escHtml(m5State.subResult.outputDisplayPath)}</code></strong>
                  <div class="muted" style="font-size:12px;">滤镜参数：<code>${escHtml(m5State.subResult.delogoFilter)}</code></div>
                  <video controls src="${escHtml(authMediaUrl(m5State.subResult.outputStreamUrl))}" style="width:100%;max-height:240px;margin-top:8px;border-radius:8px;background:#000;"></video>
                </div>`
              : ""
          }
        </div>
      </div>
    </div>
  `;
}

window.updateSubCropBox = (key, val) => {
  m5State.subBox[key] = Number(val);
  const b = m5State.subBox;
  if (b.x + b.width > 98) b.width = Math.max(5, 98 - b.x);
  if (b.y + b.height > 98) b.height = Math.max(4, 98 - b.y);
  const ov = document.getElementById("subCropOverlay");
  if (ov) {
    ov.style.left = b.x + "%";
    ov.style.top = b.y + "%";
    ov.style.width = b.width + "%";
    ov.style.height = b.height + "%";
  }
  const mapIds = { x: "subXVal", y: "subYVal", width: "subWVal", height: "subHVal" };
  const lbl = document.getElementById(mapIds[key]);
  if (lbl) lbl.textContent = String(b[key]);
};

window.runSubtitleRemovalAction = async () => {
  try {
    const inputVideoPath = document.getElementById("subVideoSelect").value;
    const b = m5State.subBox;
    const res = await api("/api/v1/creation/subtitle-removal", {
      method: "POST",
      body: JSON.stringify({
        inputVideoPath,
        unit: "percent",
        x: b.x,
        y: b.y,
        width: b.width,
        height: b.height,
      }),
    });
    m5State.subResult = res;
    await refreshMembership();
    toast("✅ 视频硬字幕区域已擦除并导出 MP4！");
    renderSubtitleRemoval(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// C8. Audio Library & LX Music (audio-library)
function buildAudioLibRowsHtml() {
  return m5State.audioItems.length
    ? m5State.audioItems
        .map(
          (it) => `<tr>
            <td><strong>${escHtml(it.name)}</strong></td>
            <td><span class="nav-badge">${escHtml(it.category)}</span></td>
            <td><code>${escHtml(it.extension)}</code></td>
            <td>${it.durationSeconds}s</td>
            <td>${it.source === "local_index" ? "本机索引库" : "内置可听库"}</td>
            <td><button class="btn btn-primary btn-sm" onclick="auditionLibraryTrack(${jsArg(it.streamUrl)}, ${jsArg(it.name)})">▶ 波形试听</button></td>
          </tr>`
        )
        .join("")
    : `<tr><td colspan="6" class="muted">暂无匹配的音效或配乐</td></tr>`;
}

async function refreshAudioLibraryTable() {
  const tbody = document.getElementById("audioLibTableBody");
  if (!tbody) {
    return renderAudioLibrary(document.getElementById("workspaceViewport"));
  }
  const qs = new URLSearchParams({ category: m5State.audioCat, q: m5State.audioQuery, limit: "60" });
  const res = await api(`/api/v1/creation/audio-library?${qs.toString()}`);
  m5State.audioMeta = res.meta || {};
  m5State.audioItems = res.items || [];
  tbody.innerHTML = buildAudioLibRowsHtml();
}

async function renderAudioLibrary(vp) {
  const qs = new URLSearchParams({ category: m5State.audioCat, q: m5State.audioQuery, limit: "60" });
  const res = await api(`/api/v1/creation/audio-library?${qs.toString()}`);
  m5State.audioMeta = res.meta || {};
  m5State.audioItems = res.items || [];
  const cats = m5State.audioMeta.categories || ["全部", "打斗音效", "转场音效", "环境音", "古风悬疑配乐", "都市情感配乐", "综艺卡点音效"];

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
        ${cats.map((c) => `<button class="btn btn-sm ${m5State.audioCat === c ? "btn-primary" : ""}" onclick="setAudioLibCategory(${jsArg(c)})">${escHtml(c)}</button>`).join("")}
      </div>
      <div style="display:flex;gap:8px;align-items:center;">
        <input id="audioLibSearchInput" class="input-field" style="width:200px;" placeholder="检索音效或配乐关键词…" value="${escHtml(m5State.audioQuery)}" />
        ${
          m5State.audioMeta.localMode
            ? `<button class="btn btn-sm" onclick="launchLxMusicAction()">🎵 唤起本机洛雪音乐</button>`
            : ""
        }
      </div>
    </div>

    <div class="card" style="margin-bottom:12px;">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;">
        <strong>🎧 Canvas 秒级试听台</strong>
        <span class="muted">
          内置精选库 ${m5State.audioMeta.builtinCount || 0} 项
          ${m5State.audioMeta.mountedIndexCount ? ` · 已自动挂载本机《${escHtml(m5State.audioMeta.mountedIndexLabel)}》${m5State.audioMeta.mountedIndexCount} 条索引` : ""}
        </span>
      </div>
      <canvas id="libWaveformCanvas" class="waveform-canvas" width="760" height="64"></canvas>
      <audio id="libAudioPlayer" controls style="width:100%;margin-top:8px;"></audio>
    </div>

    <div class="card">
      <table class="table-clean">
        <thead><tr><th>音效 / 配乐名称</th><th>分类</th><th>格式</th><th>时长</th><th>来源</th><th>试听</th></tr></thead>
        <tbody id="audioLibTableBody">
          ${buildAudioLibRowsHtml()}
        </tbody>
      </table>
    </div>
  `;
  drawStaticWaveformPeaks("libWaveformCanvas", [], 0);
  bindDebouncedImeSearch(
    document.getElementById("audioLibSearchInput"),
    (val) => {
      m5State.audioQuery = val;
      refreshAudioLibraryTable().catch((e) => toast(e.message));
    },
    280
  );
}

window.setAudioLibCategory = (c) => {
  m5State.audioCat = c;
  renderAudioLibrary(document.getElementById("workspaceViewport"));
};
window.searchAudioLibInput = (q) => {
  m5State.audioQuery = q;
  if (m5State.audioSearchDebounceTimer) clearTimeout(m5State.audioSearchDebounceTimer);
  m5State.audioSearchDebounceTimer = setTimeout(() => {
    refreshAudioLibraryTable().catch((e) => toast(e.message));
  }, 280);
};
window.auditionLibraryTrack = (streamUrl, name) => {
  const audio = document.getElementById("libAudioPlayer");
  if (!audio) return;
  audio.src = authMediaUrl(streamUrl);
  audio.play().catch(() => {});
  let seed = 0;
  for (let i = 0; i < name.length; i++) seed = (seed * 31 + name.charCodeAt(i)) & 0xffff;
  const peaks = Array.from({ length: 68 }, (_, i) => 0.18 + 0.72 * Math.abs(Math.sin((i + seed) * 0.43)));
  const anim = () => {
    if (!document.getElementById("libWaveformCanvas")) return;
    const prog = audio.duration > 0 ? audio.currentTime / audio.duration : 0;
    drawStaticWaveformPeaks("libWaveformCanvas", peaks, prog);
    if (!audio.paused && !audio.ended) requestAnimationFrame(anim);
  };
  audio.onplay = () => requestAnimationFrame(anim);
  anim();
};
window.launchLxMusicAction = async () => {
  try {
    const res = await api("/api/v1/creation/audio-library/launch-lxmusic", { method: "POST", body: "{}" });
    toast(res.message || "已执行洛雪音乐唤起");
  } catch (e) {
    toast(e.message);
  }
};

// -------------------------------------------------------------------------
// Group D: Desktop Pet & Entertainment Suite (2 Tools)
// -------------------------------------------------------------------------

// D1. Desktop Pet & Whale Musume (desktop-pet · Native .NET 10 Overlay + Browser Companion)
function isInsideWebView2Shell() {
  return Boolean(window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function");
}

function syncDesktopPetWindowAndCompanion(petCfg) {
  if (!petCfg) return;
  m5State.petConfig = petCfg;

  // 1. Dispatch real postMessage to .NET 10 WinForms Per-Pixel Alpha Transparent TopMost Overlay Window!
  postDesktopShellMessage({
    type: "desktop_pet_update",
    enabled: Boolean(petCfg.enabled),
    character: petCfg.characterId || "huahua-kitten",
    characterName: petCfg.characterName || "花花灵动小猫",
    action: petCfg.action || "idle",
    sizePx: Number(petCfg.sizePx || 205),
    topMost: petCfg.topMost !== false,
  });

  // 2. Pure browser fallback companion so browser users also see the interactive pet!
  const host = document.getElementById("browserPetHost");
  if (!host) return;
  if (!petCfg.enabled || isInsideWebView2Shell()) {
    host.classList.add("hidden");
    return;
  }
  host.classList.remove("hidden");
  const sz = Math.max(120, Math.min(360, Number(petCfg.sizePx || 205)));
  const isWhale = petCfg.characterId === "whale-musume";
  const fill = isWhale ? "#dbeafe" : "#fef3c7";
  const accent = isWhale ? "#2563eb" : "#16a34a";
  const badge = isWhale ? "🐋 鲸鱼娘" : "🐱 花花桌宠";
  host.style.width = sz + "px";
  host.style.height = sz + "px";
  host.innerHTML = `
    <svg viewBox="0 0 205 205" width="${sz}" height="${sz}">
      <ellipse cx="102" cy="184" rx="48" ry="9" fill="rgba(0,0,0,0.18)"/>
      <circle cx="102" cy="112" r="56" fill="${fill}" stroke="#1e293b" stroke-width="3.5"/>
      ${isWhale ? `<path d="M46 112 A56 56 0 0 1 158 112 Z" fill="${accent}" opacity="0.85"/>` : `<polygon points="58,72 72,38 88,62" fill="${fill}" stroke="#1e293b" stroke-width="3"/><polygon points="146,72 132,38 116,62" fill="${fill}" stroke="#1e293b" stroke-width="3"/>`}
      <circle cx="84" cy="108" r="6.5" fill="#1e293b"/><circle cx="120" cy="108" r="6.5" fill="#1e293b"/>
      <circle cx="86" cy="106" r="2.2" fill="#fff"/><circle cx="122" cy="106" r="2.2" fill="#fff"/>
      <ellipse cx="70" cy="120" rx="8" ry="4.5" fill="#fda4af"/><ellipse cx="134" cy="120" rx="8" ry="4.5" fill="#fda4af"/>
      <path d="M93 120 Q98 126 102 120 Q107 126 112 120" fill="none" stroke="#1e293b" stroke-width="2.8" stroke-linecap="round"/>
      <rect x="34" y="10" width="136" height="24" rx="12" fill="#182a20" opacity="0.88"/>
      <text x="102" y="26" fill="#fff" font-size="11.5" font-weight="bold" text-anchor="middle">${escHtml(badge)} · ${escHtml(petCfg.action)}</text>
    </svg>
  `;
}

function initDesktopPetBrowserBindings() {
  const host = document.getElementById("browserPetHost");
  if (host) {
    let dragging = false;
    let sx = 0, sy = 0, ox = 0, oy = 0;
    host.addEventListener("mousedown", (e) => {
      dragging = true;
      const rect = host.getBoundingClientRect();
      sx = e.clientX;
      sy = e.clientY;
      ox = rect.left;
      oy = rect.top;
      host.style.right = "auto";
      host.style.bottom = "auto";
      host.style.left = ox + "px";
      host.style.top = oy + "px";
    });
    window.addEventListener("mousemove", (e) => {
      if (!dragging) return;
      host.style.left = ox + (e.clientX - sx) + "px";
      host.style.top = oy + (e.clientY - sy) + "px";
    });
    window.addEventListener("mouseup", () => {
      dragging = false;
    });
    host.addEventListener("dblclick", () => {
      updateDesktopPetPatch({ action: "jump" });
      toast("🐾 桌宠开心跳了一下！");
    });
  }

  // Listen for native right-click menu changes from .NET 10 DesktopPetOverlayForm!
  if (window.chrome && window.chrome.webview && typeof window.chrome.webview.addEventListener === "function") {
    window.chrome.webview.addEventListener("message", async (ev) => {
      try {
        const msg = typeof ev.data === "string" ? JSON.parse(ev.data) : ev.data;
        if (msg && msg.type === "desktop_pet_native_sync") {
          const res = await api("/api/v1/ecosystem/pets/state", {
            method: "POST",
            body: JSON.stringify({
              enabled: msg.enabled,
              characterId: msg.characterId,
              action: msg.action,
              sizePx: msg.sizePx,
              topMost: msg.topMost,
            }),
          });
          m5State.petConfig = res.state;
          if (state.activeToolId === "desktop-pet") {
            renderDesktopPet(document.getElementById("workspaceViewport"));
          }
        }
      } catch (_) {}
    });
  }
}

async function renderDesktopPet(vp) {
  const res = await api(`/api/v1/ecosystem/pets?q=${encodeURIComponent(m5State.petQuery)}&limit=60`);
  m5State.petCatalog = res.characters || [];
  m5State.petTotalCount = res.totalCount || m5State.petCatalog.length;
  m5State.petConfig = res.state;
  syncDesktopPetWindowAndCompanion(m5State.petConfig);
  const cfg = m5State.petConfig;

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3>🐾 花花桌宠 & 鲸鱼娘（共收录 ${m5State.petTotalCount} 项开源桌宠角色 · 默认 205px 独立透明置顶窗口）</h3>
          <div class="muted" style="font-size:12.5px;">桌面壳下通过 WebView2 驱动 Windows 原生分层抗锯齿透明置顶窗口（支持鼠标拖拽与右键快捷菜单）；浏览器模式下自动启用右下角悬浮桌宠。</div>
        </div>
        <button class="btn ${cfg.enabled ? "btn-danger" : "btn-primary"}" onclick="updateDesktopPetPatch({ enabled: ${!cfg.enabled} })">
          ${cfg.enabled ? "🙈 隐藏桌面宠物" : "✨ 召唤桌面宠物"}
        </button>
      </div>

      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));gap:12px;margin-top:14px;padding-top:12px;border-top:1px solid var(--border);">
        <div>
          <label class="muted">当前角色：<strong>${escHtml(cfg.characterName)}</strong></label>
          <div style="display:flex;gap:6px;margin-top:6px;flex-wrap:wrap;">
            ${["idle", "wave", "jump", "focus"]
              .map(
                (act) => `<button class="btn btn-sm ${cfg.action === act ? "btn-primary" : ""}" onclick="updateDesktopPetPatch({ action: ${jsArg(act)} })">${act === "idle" ? "待机呼吸" : act === "wave" ? "元气挥手" : act === "jump" ? "开心跳跃" : "专注陪剪"}</button>`
              )
              .join("")}
          </div>
        </div>
        <div>
          <label class="muted">自由缩放尺寸：<strong>${cfg.sizePx} px</strong> (120px ~ 360px)</label>
          <div style="display:flex;gap:8px;align-items:center;margin-top:6px;">
            <input type="range" min="120" max="360" value="${cfg.sizePx}" style="flex:1;" onchange="updateDesktopPetPatch({ sizePx: Number(this.value) })" />
            <button class="btn btn-sm" onclick="updateDesktopPetPatch({ sizePx: 205 })">重置 205px</button>
          </div>
        </div>
        <div style="display:flex;align-items:center;gap:10px;">
          <label style="cursor:pointer;"><input type="checkbox" ${cfg.topMost ? "checked" : ""} onchange="updateDesktopPetPatch({ topMost: this.checked })" /> 📌 窗口始终置顶 (TopMost)</label>
        </div>
      </div>
    </div>

    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;flex-wrap:wrap;gap:8px;">
        <h3>📚 桌宠角色库（展示作者与开源许可证）</h3>
        <input id="petCatalogSearchInput" class="input-field" style="width:240px;" placeholder="搜索花花小猫 / 鲸鱼娘 / 柯基 / DSH…" value="${escHtml(m5State.petQuery)}" />
      </div>
      <div class="grid-cards" id="petCatalogGridContainer">
        ${m5State.petCatalog
          .map(
            (p) => `<div class="card" style="background:var(--surface);border-color:${p.id === cfg.characterId ? "var(--accent)" : "var(--border)"};">
              <div style="display:flex;justify-content:space-between;align-items:center;">
                <strong>${escHtml(p.avatar || "🐾")} ${escHtml(p.name)}</strong>
                <span class="nav-badge">${escHtml(p.license)}</span>
              </div>
              <div class="muted" style="font-size:12px;margin:6px 0;">来源：${escHtml(p.source)} · 作者：${escHtml(p.author)} · ${p.frames} 帧</div>
              <button class="btn ${p.id === cfg.characterId ? "btn-primary" : ""} btn-sm" onclick="updateDesktopPetPatch({ enabled: true, characterId: ${jsArg(p.id)} })">
                ${p.id === cfg.characterId ? "✓ 当前陪伴中" : "切换为此桌宠"}
              </button>
            </div>`
          )
          .join("")}
      </div>
    </div>
  `;

  bindDebouncedImeSearch(
    document.getElementById("petCatalogSearchInput"),
    (val) => {
      m5State.petQuery = val;
      refreshDesktopPetCatalog().catch((e) => toast(e.message));
    },
    280
  );
}

async function refreshDesktopPetCatalog() {
  const grid = document.getElementById("petCatalogGridContainer");
  if (!grid) {
    return renderDesktopPet(document.getElementById("workspaceViewport"));
  }
  const res = await api(`/api/v1/ecosystem/pets?q=${encodeURIComponent(m5State.petQuery)}&limit=60`);
  m5State.petCatalog = res.characters || [];
  m5State.petTotalCount = res.totalCount || m5State.petCatalog.length;
  const cfg = res.state || m5State.petConfig || {};
  grid.innerHTML = m5State.petCatalog
    .map(
      (p) => `<div class="card" style="background:var(--surface);border-color:${p.id === cfg.characterId ? "var(--accent)" : "var(--border)"};">
        <div style="display:flex;justify-content:space-between;align-items:center;">
          <strong>${escHtml(p.avatar || "🐾")} ${escHtml(p.name)}</strong>
          <span class="nav-badge">${escHtml(p.license)}</span>
        </div>
        <div class="muted" style="font-size:12px;margin:6px 0;">来源：${escHtml(p.source)} · 作者：${escHtml(p.author)} · ${p.frames} 帧</div>
        <button class="btn ${p.id === cfg.characterId ? "btn-primary" : ""} btn-sm" onclick="updateDesktopPetPatch({ enabled: true, characterId: ${jsArg(p.id)} })">
          ${p.id === cfg.characterId ? "✓ 当前陪伴中" : "切换为此桌宠"}
        </button>
      </div>`
    )
    .join("");
}

window.searchPetCatalogInput = (q) => {
  m5State.petQuery = q;
  if (m5State.petSearchDebounceTimer) clearTimeout(m5State.petSearchDebounceTimer);
  m5State.petSearchDebounceTimer = setTimeout(() => {
    refreshDesktopPetCatalog().catch((e) => toast(e.message));
  }, 280);
};
window.updateDesktopPetPatch = async (patch) => {
  try {
    const res = await api("/api/v1/ecosystem/pets/state", {
      method: "POST",
      body: JSON.stringify(patch),
    });
    syncDesktopPetWindowAndCompanion(res.state);
    if (state.activeToolId === "desktop-pet") {
      renderDesktopPet(document.getElementById("workspaceViewport"));
    }
  } catch (e) {
    toast(e.message);
  }
};

// D2. Entertainment Suite (entertainment-suite · MiniGames 2048 & Snake + Huahua Film + Piik Screen Share)
async function renderEntertainmentSuite(vp) {
  const [lbRes, filmRes, piikRes] = await Promise.all([
    api("/api/v1/ecosystem/games/leaderboard"),
    api("/api/v1/ecosystem/film/progress"),
    api("/api/v1/ecosystem/piik/rooms"),
    refreshSandboxMediaList(),
  ]);
  m5State.leaderboards = lbRes.leaderboards || { huahua_2048: [], huahua_snake: [] };
  m5State.filmHistory = filmRes.history || [];
  m5State.piikRooms = piikRes.rooms || [];

  vp.innerHTML = `
    <div class="seg-tabs" style="margin-bottom:14px;">
      <button class="${m5State.entTab === "games" ? "active" : ""}" onclick="switchEntTab('games')">🎮 本地休闲游戏大厅 (2048 / 贪吃蛇排行榜)</button>
      <button class="${m5State.entTab === "film" ? "active" : ""}" onclick="switchEntTab('film')">🎞 花花影视播放器 (倍速 / 画中画 / 记忆续播)</button>
      <button class="${m5State.entTab === "piik" ? "active" : ""}" onclick="switchEntTab('piik')">🖥 Piik 团队低延迟屏幕共享 (WebSocket 信令室)</button>
    </div>
    <div id="entTabBody"></div>
  `;

  const body = document.getElementById("entTabBody");
  if (m5State.entTab === "games") paintMiniGamesHall(body);
  else if (m5State.entTab === "film") paintHuahuaFilmPlayer(body);
  else paintPiikScreenShare(body);
}

window.switchEntTab = (tab) => {
  if (tab !== "games" && m5State.snake.timer) {
    clearInterval(m5State.snake.timer);
    m5State.snake.timer = null;
    m5State.snake.running = false;
  }
  m5State.entTab = tab;
  renderEntertainmentSuite(document.getElementById("workspaceViewport"));
};

// --- Tab 1: Playable 2048 & Snake + Server GameScoreJournal ---
function init2048IfNeeded(reset = false) {
  if (!reset && m5State.g2048.board.length === 16) return;
  m5State.g2048 = { board: Array(16).fill(0), score: 0, over: false };
  spawn2048Tile();
  spawn2048Tile();
}

function spawn2048Tile() {
  const empties = [];
  m5State.g2048.board.forEach((v, i) => {
    if (v === 0) empties.push(i);
  });
  if (!empties.length) return;
  const pick = empties[Math.floor(Math.random() * empties.length)];
  m5State.g2048.board[pick] = Math.random() < 0.9 ? 2 : 4;
}

function slide2048Row(row) {
  const nonZero = row.filter((x) => x > 0);
  const out = [];
  let gained = 0;
  for (let i = 0; i < nonZero.length; i++) {
    if (i + 1 < nonZero.length && nonZero[i] === nonZero[i + 1]) {
      const merged = nonZero[i] * 2;
      out.push(merged);
      gained += merged;
      i++;
    } else {
      out.push(nonZero[i]);
    }
  }
  while (out.length < 4) out.push(0);
  return { out, gained };
}

window.move2048 = (dir) => {
  init2048IfNeeded(false);
  const b = m5State.g2048.board.slice();
  let moved = false;
  let totalGain = 0;

  const getIdx = (r, c) => r * 4 + c;
  for (let i = 0; i < 4; i++) {
    let line = [];
    for (let j = 0; j < 4; j++) {
      if (dir === "left") line.push(b[getIdx(i, j)]);
      else if (dir === "right") line.push(b[getIdx(i, 3 - j)]);
      else if (dir === "up") line.push(b[getIdx(j, i)]);
      else if (dir === "down") line.push(b[getIdx(3 - j, i)]);
    }
    const { out, gained } = slide2048Row(line);
    totalGain += gained;
    for (let j = 0; j < 4; j++) {
      const idx = dir === "left" ? getIdx(i, j) : dir === "right" ? getIdx(i, 3 - j) : dir === "up" ? getIdx(j, i) : getIdx(3 - j, i);
      if (b[idx] !== out[j]) moved = true;
      b[idx] = out[j];
    }
  }
  if (moved) {
    m5State.g2048.board = b;
    m5State.g2048.score += totalGain;
    spawn2048Tile();
    paint2048BoardCells();
  }
};

function paint2048BoardCells() {
  const host = document.getElementById("board2048Host");
  const scEl = document.getElementById("score2048Val");
  if (scEl) scEl.textContent = String(m5State.g2048.score);
  if (!host) return;
  const tileBg = (v) => (v === 0 ? "#475569" : v <= 4 ? "#0f766e" : v <= 16 ? "#15803d" : v <= 64 ? "#b45309" : "#be123c");
  host.innerHTML = m5State.g2048.board
    .map((v) => `<div class="game-2048-cell" style="background:${tileBg(v)};">${v || ""}</div>`)
    .join("");
}

window.reset2048Game = () => {
  init2048IfNeeded(true);
  paint2048BoardCells();
};

window.submitGameScoreAction = async (gameId, score, maxTileOrLv) => {
  try {
    const res = await api("/api/v1/ecosystem/games/score", {
      method: "POST",
      body: JSON.stringify({ gameId, game: gameId, score, maxTileOrLv }),
    });
    m5State.leaderboards = res.leaderboards;
    toast(`🏆 分数 ${score} 已写入服务端排行榜 GameScoreJournal！`);
    if (typeof window.renderM8EntertainmentSuite === "function" && document.getElementById("m8ArcadeStage")) {
      window.renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
    } else {
      const body = document.getElementById("m8ArcadeStage") || document.getElementById("entTabBody");
      if (body && m5State.entTab === "games") paintMiniGamesHall(body);
    }
  } catch (e) {
    toast(e.message);
  }
};

window.startSnakeArcade = () => {
  if (m5State.snake.timer) clearInterval(m5State.snake.timer);
  m5State.snake = {
    cells: [[8, 10], [7, 10], [6, 10]],
    dir: [1, 0],
    nextDir: [1, 0],
    food: [14, 10],
    score: 0,
    running: true,
    timer: null,
  };
  m5State.snake.timer = setInterval(stepSnakeFrame, 125);
  drawSnakeCanvas();
};

window.steerSnake = (dx, dy) => {
  const [cx, cy] = m5State.snake.dir;
  if (cx + dx === 0 && cy + dy === 0) return;
  m5State.snake.nextDir = [dx, dy];
};

function stepSnakeFrame() {
  const s = m5State.snake;
  if (!s.running) return;
  s.dir = s.nextDir;
  const head = [s.cells[0][0] + s.dir[0], s.cells[0][1] + s.dir[1]];
  if (head[0] < 0 || head[0] >= 20 || head[1] < 0 || head[1] >= 16 || s.cells.some((c) => c[0] === head[0] && c[1] === head[1])) {
    clearInterval(s.timer);
    s.timer = null;
    s.running = false;
    toast(`🐍 贪吃蛇本局结束！得分：${s.score}`);
    if (s.score > 0) {
      window.submitGameScoreAction("huahua_snake", s.score, Math.floor(s.score / 50) + 1);
    }
    drawSnakeCanvas();
    return;
  }
  s.cells.unshift(head);
  if (head[0] === s.food[0] && head[1] === s.food[1]) {
    s.score += 10;
    s.food = [Math.floor(Math.random() * 20), Math.floor(Math.random() * 16)];
  } else {
    s.cells.pop();
  }
  const scEl = document.getElementById("snakeScoreVal");
  if (scEl) scEl.textContent = String(s.score);
  drawSnakeCanvas();
}

function drawSnakeCanvas() {
  const cv = document.getElementById("snakeCanvas");
  if (!cv) return;
  const ctx = cv.getContext("2d");
  ctx.fillStyle = "#0f172a";
  ctx.fillRect(0, 0, cv.width, cv.height);
  const cell = 16;
  const s = m5State.snake;
  ctx.fillStyle = "#ef4444";
  ctx.fillRect(s.food[0] * cell + 2, s.food[1] * cell + 2, cell - 4, cell - 4);
  (s.cells || []).forEach((c, idx) => {
    ctx.fillStyle = idx === 0 ? "#4ade80" : "#16a34a";
    ctx.fillRect(c[0] * cell + 1, c[1] * cell + 1, cell - 2, cell - 2);
  });
}

function paintMiniGamesHall(container) {
  init2048IfNeeded(false);
  const lb2048 = m5State.leaderboards.huahua_2048 || [];
  const lbSnake = m5State.leaderboards.huahua_snake || [];
  const maxTile = Math.max(2, ...m5State.g2048.board);

  container.innerHTML = `
    <div class="m5-split-layout" style="grid-template-columns:1.25fr 1fr;">
      <div class="card" style="text-align:center;">
        <div style="display:flex;justify-content:center;gap:8px;margin-bottom:10px;">
          <button class="btn btn-sm ${m5State.activeGame === "2048" ? "btn-primary" : ""}" onclick="m5State.activeGame='2048';if(typeof m8State!=='undefined')m8State.arcade.game='g2048';paintMiniGamesHall(document.getElementById('m8ArcadeStage')||document.getElementById('entTabBody'))">🧩 花花 2048 方块合成</button>
          <button class="btn btn-sm ${m5State.activeGame === "snake" ? "btn-primary" : ""}" onclick="m5State.activeGame='snake';if(typeof m8State!=='undefined')m8State.arcade.game='snake';paintMiniGamesHall(document.getElementById('m8ArcadeStage')||document.getElementById('entTabBody'))">🐍 花花贪吃蛇街机</button>
        </div>

        ${
          m5State.activeGame === "2048"
            ? `<div>
                <div style="margin-bottom:6px;">当前分数：<strong id="score2048Val">${m5State.g2048.score}</strong>（支持键盘方向键 / WASD 或下方按钮操控）</div>
                <div id="board2048Host" class="game-2048-board"></div>
                <div style="display:flex;justify-content:center;gap:6px;margin:8px 0;">
                  <button class="btn btn-sm" onclick="move2048('up')">↑ 上</button>
                  <button class="btn btn-sm" onclick="move2048('left')">← 左</button>
                  <button class="btn btn-sm" onclick="move2048('down')">↓ 下</button>
                  <button class="btn btn-sm" onclick="move2048('right')">→ 右</button>
                </div>
                <div style="display:flex;justify-content:center;gap:8px;margin-top:8px;">
                  <button class="btn btn-sm" onclick="reset2048Game()">重新开局</button>
                  <button class="btn btn-primary btn-sm" onclick="submitGameScoreAction('huahua_2048', m5State.g2048.score, ${maxTile})">🏆 上传当前分数至排行榜</button>
                </div>
              </div>`
            : `<div>
                <div style="margin-bottom:6px;">街机分数：<strong id="snakeScoreVal">${m5State.snake.score}</strong></div>
                <canvas id="snakeCanvas" width="320" height="256" style="border-radius:10px;border:2px solid var(--border);background:#0f172a;display:block;margin:0 auto;"></canvas>
                <div style="display:flex;justify-content:center;gap:6px;margin:8px 0;">
                  <button class="btn btn-sm" onclick="steerSnake(0,-1)">↑</button>
                  <button class="btn btn-sm" onclick="steerSnake(-1,0)">←</button>
                  <button class="btn btn-sm" onclick="steerSnake(0,1)">↓</button>
                  <button class="btn btn-sm" onclick="steerSnake(1,0)">→</button>
                </div>
                <button class="btn btn-primary btn-sm" onclick="startSnakeArcade()">▶ 开始 / 重开贪吃蛇</button>
              </div>`
        }
      </div>

      <div class="card">
        <h3>🏆 团队排行榜 (GameScoreJournal 持久化)</h3>
        <h4 style="margin:10px 0 4px;">🧩 花花 2048 榜</h4>
        <table class="table-clean" style="margin-bottom:14px;">
          <thead><tr><th>名次</th><th>成员</th><th>分数</th></tr></thead>
          <tbody>${lb2048.slice(0, 6).map((e, i) => `<tr><td>#${i + 1}</td><td>${escHtml(e.displayName)}</td><td><strong>${e.score}</strong></td></tr>`).join("")}</tbody>
        </table>
        <h4 style="margin:10px 0 4px;">🐍 贪吃蛇街机榜</h4>
        <table class="table-clean">
          <thead><tr><th>名次</th><th>成员</th><th>分数</th></tr></thead>
          <tbody>${lbSnake.slice(0, 6).map((e, i) => `<tr><td>#${i + 1}</td><td>${escHtml(e.displayName)}</td><td><strong>${e.score}</strong></td></tr>`).join("")}</tbody>
        </table>
      </div>
    </div>
  `;

  if (m5State.activeGame === "2048") paint2048BoardCells();
  else drawSnakeCanvas();
}

// --- Tab 2: Huahua Film Player (Playback Speed + PiP + Resume Progress) ---
function paintHuahuaFilmPlayer(container) {
  const videos = m5State.sandboxFiles.filter((f) => f.kind === "video");
  if (!m5State.activeFilmUrl && videos[0]) {
    m5State.activeFilmUrl = authMediaUrl(videos[0].streamUrl);
    m5State.activeFilmKey = videos[0].displayPath;
    m5State.activeFilmTitle = videos[0].name;
  }

  container.innerHTML = `
    <div class="m5-split-layout" style="grid-template-columns:1.35fr 1fr;">
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
          <h3>🎞 花花影视播放器 · ${escHtml(m5State.activeFilmTitle || "成片样片放映室")}</h3>
          <div style="display:flex;gap:6px;align-items:center;">
            <select class="input-field" style="width:auto;padding:4px 8px;" onchange="setFilmPlaybackRate(this.value)">
              <option value="0.75">0.75x 慢速审看</option>
              <option value="1" selected>1.0x 原速</option>
              <option value="1.25">1.25x 倍速</option>
              <option value="1.5">1.5x 倍速</option>
              <option value="2">2.0x 极速</option>
            </select>
            <button class="btn btn-sm" onclick="toggleFilmPiP()">🗔 画中画 (PiP)</button>
            <button class="btn btn-sm" onclick="seedSandboxForM5('entertainment-suite')">🌱 载入沙箱样片</button>
          </div>
        </div>

        ${
          m5State.activeFilmUrl
            ? `<video id="huahuaFilmVideo" controls src="${escHtml(m5State.activeFilmUrl)}" style="width:100%;max-height:420px;background:#000;border-radius:10px;"></video>`
            : `<div style="height:260px;background:#0f172a;color:#94a3b8;border-radius:10px;display:flex;align-items:center;justify-content:center;">点击右上角「载入沙箱样片」或粘贴下方流媒体地址播放</div>`
        }

        <div style="display:flex;gap:8px;margin-top:10px;">
          <input id="customStreamInput" class="input-field" placeholder="输入 MP4 / WebM 流媒体地址或选择右侧沙箱视频…" />
          <button class="btn btn-primary btn-sm" onclick="loadCustomFilmStream()">加载播放</button>
        </div>
      </div>

      <div class="card">
        <h3>📂 沙箱片源与历史续播记忆</h3>
        <div style="margin-bottom:12px;">
          ${videos.map((v) => `<button class="btn btn-sm" style="margin:0 6px 6px 0;" onclick="playSandboxFilm(${jsArg(v.displayPath)}, ${jsArg(v.name)}, ${jsArg(v.streamUrl)})">🎬 ${escHtml(v.name)}</button>`).join("") || `<span class="muted">暂无沙箱视频</span>`}
        </div>
        <h4>⏱ 上次观看进度（点击一键断点续播）</h4>
        ${
          m5State.filmHistory.length
            ? m5State.filmHistory
                .map(
                  (h) => `<div class="m5-list-item" onclick="resumeFilmFromHistory(${jsArg(h.videoKey)}, ${jsArg(h.title)}, ${h.positionSec}, ${h.playbackRate})">
                    <strong>${escHtml(h.title)}</strong>
                    <div class="muted" style="font-size:12px;">记忆位置：${h.positionSec.toFixed(1)}s / ${(h.durationSec || 0).toFixed(1)}s · 倍速 ${h.playbackRate}x</div>
                  </div>`
                )
                .join("")
            : `<div class="muted">播放视频时自动向服务端记忆进度</div>`
        }
      </div>
    </div>
  `;

  const vid = document.getElementById("huahuaFilmVideo");
  if (vid) {
    let lastSaved = 0;
    vid.addEventListener("timeupdate", () => {
      const now = Date.now();
      if (now - lastSaved < 3500 || !m5State.activeFilmKey) return;
      lastSaved = now;
      api("/api/v1/ecosystem/film/progress", {
        method: "POST",
        body: JSON.stringify({
          videoKey: m5State.activeFilmKey,
          title: m5State.activeFilmTitle || m5State.activeFilmKey,
          positionSec: vid.currentTime || 0,
          durationSec: vid.duration || 0,
          playbackRate: vid.playbackRate || 1,
        }),
      }).catch(() => {});
    });
  }
}

window.playSandboxFilm = (key, title, streamUrl) => {
  m5State.activeFilmKey = key;
  m5State.activeFilmTitle = title;
  m5State.activeFilmUrl = authMediaUrl(streamUrl);
  paintHuahuaFilmPlayer(document.getElementById("entTabBody"));
};
window.loadCustomFilmStream = () => {
  const url = document.getElementById("customStreamInput").value.trim();
  if (!url) return;
  m5State.activeFilmKey = url;
  m5State.activeFilmTitle = "外部流媒体片源";
  m5State.activeFilmUrl = url;
  paintHuahuaFilmPlayer(document.getElementById("entTabBody"));
};
window.resumeFilmFromHistory = (videoKey, title, posSec, rate) => {
  m5State.activeFilmKey = videoKey;
  m5State.activeFilmTitle = title;
  m5State.activeFilmUrl = /^https?:\/\//i.test(videoKey) ? videoKey : authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(videoKey)}`);
  paintHuahuaFilmPlayer(document.getElementById("entTabBody"));
  setTimeout(() => {
    const v = document.getElementById("huahuaFilmVideo");
    if (v) {
      v.currentTime = Number(posSec || 0);
      v.playbackRate = Number(rate || 1);
      v.play().catch(() => {});
    }
  }, 180);
};
window.setFilmPlaybackRate = (val) => {
  const v = document.getElementById("huahuaFilmVideo");
  if (v) v.playbackRate = Number(val || 1);
};
window.toggleFilmPiP = async () => {
  const v = document.getElementById("huahuaFilmVideo");
  if (!v) return;
  try {
    if (document.pictureInPictureElement) await document.exitPictureInPicture();
    else if (v.requestPictureInPicture) await v.requestPictureInPicture();
  } catch (e) {
    toast("当前环境画中画提示：" + e.message);
  }
};

// --- Tab 3: Piik Team Screen Share (getDisplayMedia + WebSocket Signaling & Live Frame Sync) ---
function stopPiikBroadcastAndSocket() {
  if (m5State.piikBroadcastTimer) {
    clearInterval(m5State.piikBroadcastTimer);
    m5State.piikBroadcastTimer = null;
  }
  if (m5State.piikCaptureStream) {
    try {
      m5State.piikCaptureStream.getTracks().forEach((t) => t.stop());
    } catch (_) {}
    m5State.piikCaptureStream = null;
  }
  m5State.piikSharingMode = "";
  if (m5State.piikWs) {
    try {
      m5State.piikWs.close();
    } catch (_) {}
    m5State.piikWs = null;
  }
}

function connectPiikRoomSocket(roomId) {
  stopPiikBroadcastAndSocket();
  m5State.activePiikRoomId = roomId;
  const wsUrl = buildWsUrl(`/ws/piik?roomId=${encodeURIComponent(roomId)}`);
  const sock = new WebSocket(wsUrl);
  m5State.piikWs = sock;

  sock.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data);
      if (msg.type === "piik_welcome" || msg.type === "piik_peers") {
        if (msg.selfPeerId) m5State.piikSelfPeerId = msg.selfPeerId;
        m5State.piikPeers = msg.peers || [];
        const peerEl = document.getElementById("piikPeersBadge");
        if (peerEl) peerEl.textContent = `在线成员：${m5State.piikPeers.length} 人`;
      } else if (msg.type === "screen_frame" && msg.dataUrl) {
        const img = document.getElementById("piikRemoteScreenImg");
        const hint = document.getElementById("piikRemoteStatus");
        if (img) {
          img.src = msg.dataUrl;
          img.style.display = "block";
        }
        if (hint) {
          hint.textContent = `正在接收 ${msg.senderName || "成员"} 的实时共享画面`;
        }
      }
    } catch (_) {}
  };
}

function paintPiikScreenShare(container) {
  container.innerHTML = `
    <div class="card" style="margin-bottom:12px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <select id="piikRoomSelect" class="input-field" style="width:auto;min-width:250px;" onchange="switchPiikRoom(this.value)">
          ${m5State.piikRooms.map((r) => `<option value="${escHtml(r.roomId)}" ${r.roomId === m5State.activePiikRoomId ? "selected" : ""}>🖥 ${escHtml(r.title)} (${r.onlinePeers}人)</option>`).join("")}
        </select>
        <span class="status-tag ok" id="piikPeersBadge">在线成员：连接中…</span>
      </div>
      <div style="display:flex;gap:6px;flex-wrap:wrap;">
        <input id="newPiikRoomTitle" class="input-field" style="width:170px;" placeholder="新建共享房间名…" />
        <button class="btn btn-sm" onclick="createPiikRoomAction()">➕ 创建房间</button>
        <button class="btn btn-primary btn-sm" onclick="startPiikDisplayCapture()">📡 共享我的屏幕 (getDisplayMedia)</button>
        <button class="btn btn-sm" onclick="startPiikSyntheticDemoStream()">🧪 发送演播测试信号</button>
      </div>
    </div>

    <div class="card" style="text-align:center;min-height:360px;background:#0f172a;color:#e2e8f0;display:flex;flex-direction:column;align-items:center;justify-content:center;">
      <div id="piikRemoteStatus" style="margin-bottom:10px;font-size:13px;color:#94a3b8;">已接入 Piik WebSocket 实时信令房间（发起桌面共享或演播信号后，同房间所有客户端低延迟同步画面）</div>
      <video id="piikLocalVideo" autoplay muted playsinline style="max-width:100%;max-height:360px;border-radius:8px;display:none;"></video>
      <img id="piikRemoteScreenImg" alt="Piik Live Screen" style="max-width:100%;max-height:380px;border-radius:8px;display:none;border:1px solid #334155;" />
    </div>
  `;

  connectPiikRoomSocket(m5State.activePiikRoomId);
}

window.switchPiikRoom = (roomId) => {
  connectPiikRoomSocket(roomId);
};
window.createPiikRoomAction = async () => {
  try {
    const title = document.getElementById("newPiikRoomTitle").value.trim() || "审片同步共享室";
    const res = await api("/api/v1/ecosystem/piik/rooms", {
      method: "POST",
      body: JSON.stringify({ title }),
    });
    m5State.activePiikRoomId = res.room.roomId;
    renderEntertainmentSuite(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};
window.startPiikDisplayCapture = async () => {
  try {
    if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia) {
      toast("当前窗口环境不支持 getDisplayMedia，已自动为您开启演播测试信号");
      window.startPiikSyntheticDemoStream();
      return;
    }
    const stream = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 10 }, audio: false });
    m5State.piikCaptureStream = stream;
    const vid = document.getElementById("piikLocalVideo");
    if (vid) {
      vid.srcObject = stream;
      vid.style.display = "block";
    }
    const offCv = document.createElement("canvas");
    offCv.width = 640;
    offCv.height = 360;
    const offCtx = offCv.getContext("2d");

    if (m5State.piikBroadcastTimer) clearInterval(m5State.piikBroadcastTimer);
    m5State.piikBroadcastTimer = setInterval(() => {
      if (!vid || vid.readyState < 2 || !m5State.piikWs || m5State.piikWs.readyState !== 1) return;
      offCtx.drawImage(vid, 0, 0, offCv.width, offCv.height);
      const dataUrl = offCv.toDataURL("image/jpeg", 0.58);
      m5State.piikWs.send(JSON.stringify({ type: "screen_frame", dataUrl }));
    }, 280);
    toast("📡 正在向同房间成员实时广播桌面画面！");
  } catch (e) {
    toast("屏幕捕获取消或受限：" + e.message);
  }
};
window.startPiikSyntheticDemoStream = () => {
  const offCv = document.createElement("canvas");
  offCv.width = 640;
  offCv.height = 360;
  const ctx = offCv.getContext("2d");
  let tick = 0;
  if (m5State.piikBroadcastTimer) clearInterval(m5State.piikBroadcastTimer);
  m5State.piikBroadcastTimer = setInterval(() => {
    tick++;
    ctx.fillStyle = "#111827";
    ctx.fillRect(0, 0, 640, 360);
    ctx.fillStyle = "#16a34a";
    ctx.fillRect(40 + ((tick * 14) % 480), 140, 110, 72);
    ctx.fillStyle = "#f8fafc";
    ctx.font = "bold 20px Microsoft YaHei UI, sans-serif";
    ctx.fillText(`Piik 实时审片共享信号 · 帧 #${tick} · ${new Date().toLocaleTimeString()}`, 48, 72);
    const dataUrl = offCv.toDataURL("image/jpeg", 0.7);
    const img = document.getElementById("piikRemoteScreenImg");
    if (img) {
      img.src = dataUrl;
      img.style.display = "block";
    }
    if (m5State.piikWs && m5State.piikWs.readyState === 1) {
      m5State.piikWs.send(JSON.stringify({ type: "screen_frame", dataUrl }));
    }
  }, 300);
  toast("🧪 已启动 Piik 实时帧同步演播流");
};


async function boot() {
  // Support ?remoteServer=... query preset from Desktop Shell CLI args
  const urlParams = new URLSearchParams(location.search);
  const remotePreset = urlParams.get("remoteServer");
  if (remotePreset) {
    state.conn.mode = "remote";
    state.conn.remoteUrl = remotePreset.replace(/\/+$/, "");
    saveConn();
  }
  const paidOrder = urlParams.get("paid_order");
  if (paidOrder) {
    setTimeout(() => toast(`已从收银台返回订单 ${paidOrder}，正在同步入账状态`), 400);
  }

  bindDebouncedImeSearch(
    document.getElementById("toolSearchInput"),
    (val) => {
      state.search = val;
      renderSidebar();
    },
    120
  );
  document.getElementById("sidebarWalletPill").onclick = () => navigateTo("membership-center");
  document.getElementById("quickRechargeBtn").onclick = () => navigateTo("recharge-center");
  const machPill = document.getElementById("machineLicensePill");
  if (machPill) machPill.onclick = () => openLicenseModal();
  const copyTopMidBtn = document.getElementById("copyTopMachineIdBtn");
  if (copyTopMidBtn) {
    copyTopMidBtn.onclick = (ev) => {
      copyMachineIdToClipboard(ev);
      openLicenseModal();
    };
  }
  const closeLicBtn = document.getElementById("closeLicenseModalBtn");
  if (closeLicBtn) closeLicBtn.onclick = () => closeLicenseModal();
  document.getElementById("connModeBtn").onclick = () => openConnModal();
  document.getElementById("sidebarModeIndicator").onclick = () => openConnModal();
  document.getElementById("closeConnModalBtn").onclick = () => closeConnModal();
  document.getElementById("closePayModalBtn").onclick = () => closePayModal();
  document.getElementById("closeCanvasModalBtn").onclick = () => closeCanvasModal();
  const closeChatBtn = document.getElementById("closeChatModalBtn");
  if (closeChatBtn) closeChatBtn.onclick = () => closeChatModal();
  const closeLbBtn = document.getElementById("closeChatLightboxBtn");
  if (closeLbBtn) closeLbBtn.onclick = () => closeChatMediaLightbox();

  initGlobalChatDrawerBindings();
  initDesktopPetBrowserBindings();
  window.addEventListener("focus", () => {
    if (isActivelyReadingChannel(state.activeChannelId)) {
      const last = state.chatMessages[state.chatMessages.length - 1];
      markChannelReadSilently(state.activeChannelId, last ? last.seqId : 0);
    }
    if (computeTotalChatUnreads().unread === 0) {
      postDesktopShellMessage({ type: "chat_clear_attention" });
    }
  });

  // Global keyboard shortcuts for Infinite Canvas 2.0 & Huahua Frame-Accurate Timeline (Space pan + Ctrl+Z / Ctrl+Y)
  window.addEventListener("keydown", (e) => {
    const tag = (e.target && e.target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
    if (state.activeToolId === "entertainment-suite" && m5State.entTab === "games") {
      const k = e.key.toLowerCase();
      if (m5State.activeGame === "2048") {
        if (k === "arrowup" || k === "w") { e.preventDefault(); move2048("up"); }
        else if (k === "arrowdown" || k === "s") { e.preventDefault(); move2048("down"); }
        else if (k === "arrowleft" || k === "a") { e.preventDefault(); move2048("left"); }
        else if (k === "arrowright" || k === "d") { e.preventDefault(); move2048("right"); }
      } else if (m5State.activeGame === "snake" && m5State.snake.running) {
        if (k === "arrowup" || k === "w") { e.preventDefault(); steerSnake(0, -1); }
        else if (k === "arrowdown" || k === "s") { e.preventDefault(); steerSnake(0, 1); }
        else if (k === "arrowleft" || k === "a") { e.preventDefault(); steerSnake(-1, 0); }
        else if (k === "arrowright" || k === "d") { e.preventDefault(); steerSnake(1, 0); }
      }
      return;
    }
    if (state.activeToolId === "huahua-edit") {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
        e.preventDefault();
        runHuahuaOp({ op: "undo" });
      } else if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.shiftKey && e.key.toLowerCase() === "z"))) {
        e.preventDefault();
        runHuahuaOp({ op: "redo" });
      }
      return;
    }
    if (state.activeToolId !== "yingce-collab-canvas") return;
    if (e.code === "Space") {
      state.spacePressed = true;
      const st = document.getElementById("collabStage");
      if (st) st.classList.add("panning");
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !e.shiftKey) {
      e.preventDefault();
      applyUndoRedo(true);
    } else if ((e.ctrlKey || e.metaKey) && (e.key.toLowerCase() === "y" || (e.shiftKey && e.key.toLowerCase() === "z"))) {
      e.preventDefault();
      applyUndoRedo(false);
    }
  });
  window.addEventListener("keyup", (e) => {
    if (e.code === "Space") {
      state.spacePressed = false;
      const st = document.getElementById("collabStage");
      if (st && state.canvasTool !== "pan") st.classList.remove("panning");
    }
  });

  document.querySelectorAll("#themeSwitcher button").forEach((btn) => {
    btn.onclick = () => {
      document.querySelectorAll("#themeSwitcher button").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      document.documentElement.setAttribute("data-theme", btn.dataset.themeId);
    };
  });

  await syncEngineAndWorkspace();
  try {
    const petRes = await api("/api/v1/ecosystem/pets/state");
    if (petRes && petRes.state) syncDesktopPetWindowAndCompanion(petRes.state);
  } catch (_) {}
}

// ============================================================================
// M14: Skill 技能库与制作流程规范 SOP (skill-hub · 上传/打包下载/一键导入无限画布)
// ============================================================================
const skillHubState = {
  items: [],
  categories: [],
  rooms: [],
  filterKind: "",
  filterCategory: "",
  query: "",
  selectedRoomId: "room-main-studio",
  showCreateForm: false,
};

async function renderSkillHubPage(vp) {
  vp.innerHTML = `<div class="card"><div class="muted">正在加载 Skill 技能库与制作流程规范 SOP…</div></div>`;
  try {
    const qs = new URLSearchParams();
    if (skillHubState.filterKind) qs.set("kind", skillHubState.filterKind);
    if (skillHubState.filterCategory) qs.set("category", skillHubState.filterCategory);
    if (skillHubState.query.trim()) qs.set("q", skillHubState.query.trim());
    const [listRes, catRes, roomRes] = await Promise.all([
      api("/api/v1/skills" + (qs.toString() ? "?" + qs.toString() : "")),
      api("/api/v1/skills/categories").catch(() => ({ categories: [] })),
      api("/api/v1/collab/rooms").catch(() => ({ rooms: [] })),
    ]);
    skillHubState.items = Array.isArray(listRes.items) ? listRes.items : [];
    skillHubState.categories = Array.isArray(catRes.categories) ? catRes.categories : [];
    skillHubState.rooms = Array.isArray(roomRes.rooms) ? roomRes.rooms : [];
    if (skillHubState.rooms.length > 0 && !skillHubState.rooms.some((r) => r.id === skillHubState.selectedRoomId)) {
      skillHubState.selectedRoomId = skillHubState.rooms[0].id;
    }
  } catch (err) {
    vp.innerHTML = `<div class="card"><h3>🧩 Skill 技能库与流程规范</h3><div class="muted">加载失败：${escHtml(err.message)}</div></div>`;
    return;
  }

  const roomOptions =
    skillHubState.rooms.length > 0
      ? skillHubState.rooms
          .map(
            (r) =>
              `<option value="${escHtml(r.id)}" ${r.id === skillHubState.selectedRoomId ? "selected" : ""}>${escHtml(r.name || r.id)} (${escHtml(r.id)})</option>`
          )
          .join("")
      : `<option value="room-main-studio">默认无限画布主房间 (room-main-studio)</option>`;

  const catOptions = [
    `<option value="">全部分类</option>`,
    ...skillHubState.categories.map(
      (c) =>
        `<option value="${escHtml(c.name)}" ${c.name === skillHubState.filterCategory ? "selected" : ""}>${escHtml(c.name)} (${c.totalCount || 0})</option>`
    ),
  ].join("");

  const cardsHtml =
    skillHubState.items.length === 0
      ? `<div class="card"><div class="muted">当前筛选条件下暂无 Skill 或流程规范，点击上方「＋ 自由上传 Skill / SOP」即可发布。</div></div>`
      : skillHubState.items
          .map((item) => {
            const kindLabel = item.kind === "workflow_sop" ? "流程规范 SOP" : "Skill 技能包";
            const nodeCount = Array.isArray(item.canvasNodes) ? item.canvasNodes.length : 0;
            const stepCount = Array.isArray(item.sopSteps) ? item.sopSteps.length : 0;
            const tagsHtml = (item.tags || [])
              .slice(0, 6)
              .map((t) => `<span class="status-tag" style="margin-right:4px;">#${escHtml(t)}</span>`)
              .join("");
            return `
              <div class="card" style="margin-bottom:10px;">
                <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:12px;flex-wrap:wrap;">
                  <div style="min-width:0;flex:1;">
                    <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
                      <strong style="font-size:15px;">${escHtml(item.name)}</strong>
                      <span class="status-tag ok">${escHtml(kindLabel)}</span>
                      <span class="status-tag">${escHtml(item.category || "通用工具")}</span>
                      <span class="muted" style="font-size:12px;">v${escHtml(item.version || "1.0.0")} · 作者：${escHtml(item.authorName || "团队")}</span>
                    </div>
                    <p style="margin:6px 0 8px;font-size:13px;">${escHtml(item.purpose || "暂无用途简介")}</p>
                    <div class="muted" style="font-size:12px;display:flex;gap:12px;flex-wrap:wrap;align-items:center;">
                      <span>📐 画布节点模板：${nodeCount > 0 ? nodeCount + " 个" : "自动合成"}</span>
                      <span>📋 SOP 步骤：${stepCount} 步</span>
                      <span>⬇ 下载：${item.downloads || 0}</span>
                      <span>⚡ 导入画布：${item.importsCount || 0}</span>
                      <span>👍 点赞：${item.likes || 0}</span>
                    </div>
                    ${tagsHtml ? `<div style="margin-top:6px;">${tagsHtml}</div>` : ""}
                  </div>
                  <div style="display:flex;flex-direction:column;gap:6px;min-width:190px;">
                    <button class="btn btn-primary btn-sm" data-skill-import="${escHtml(item.id)}">⚡ 一键导入无限画布</button>
                    <div style="display:flex;gap:6px;">
                      <button class="btn btn-sm" style="flex:1;" data-skill-dl="${escHtml(item.id)}" data-fmt="zip">⬇ .zip</button>
                      <button class="btn btn-sm" style="flex:1;" data-skill-dl="${escHtml(item.id)}" data-fmt="md">⬇ .md</button>
                      <button class="btn btn-sm" style="flex:1;" data-skill-dl="${escHtml(item.id)}" data-fmt="json">⬇ .json</button>
                    </div>
                    <button class="btn btn-sm" data-skill-like="${escHtml(item.id)}">👍 点赞 (${item.likes || 0})</button>
                  </div>
                </div>
              </div>
            `;
          })
          .join("");

  vp.innerHTML = `
    <div class="card" style="margin-bottom:12px;">
      <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap;">
        <div>
          <h3 style="margin:0 0 4px;">🧩 Skill 技能库与制作流程规范 SOP</h3>
          <div class="muted">自由上传团队 Skill / 制作流程方法规范、一键打包下载（.zip / .md / .json）并自动合成节点图导入影策无限画布。</div>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;">
          <label class="muted" style="font-size:12px;">导入目标画布：</label>
          <select id="skillTargetRoomSelect" class="input-field" style="width:auto;min-width:200px;">${roomOptions}</select>
          <button class="btn btn-primary btn-sm" id="skillToggleCreateBtn">${skillHubState.showCreateForm ? "收起上传表单" : "＋ 自由上传 Skill / SOP"}</button>
        </div>
      </div>

      <div style="display:flex;gap:8px;margin-top:12px;flex-wrap:wrap;align-items:center;">
        <select id="skillKindFilter" class="input-field" style="width:auto;">
          <option value="" ${skillHubState.filterKind === "" ? "selected" : ""}>全部类型</option>
          <option value="skill" ${skillHubState.filterKind === "skill" ? "selected" : ""}>Skill 技能包</option>
          <option value="workflow_sop" ${skillHubState.filterKind === "workflow_sop" ? "selected" : ""}>流程制作规范 SOP</option>
        </select>
        <select id="skillCategoryFilter" class="input-field" style="width:auto;">${catOptions}</select>
        <input id="skillSearchInput" class="input-field" style="flex:1;min-width:180px;" placeholder="搜索名称、用途、提示词或标签…" value="${escHtml(skillHubState.query)}" />
        <button class="btn btn-sm" id="skillSearchBtn">🔍 查询</button>
        <label class="btn btn-sm" style="cursor:pointer;">
          📦 上传 .md/.json 技能包
          <input type="file" id="skillPackageFileInput" accept=".md,.markdown,.json" class="hidden" />
        </label>
      </div>
    </div>

    ${
      skillHubState.showCreateForm
        ? `<div class="card" style="margin-bottom:12px;">
            <h4 style="margin:0 0 10px;">📤 发布新 Skill / 制作流程规范 SOP</h4>
            <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px;">
              <div>
                <label class="muted">名称 *</label>
                <input id="newSkillName" class="input-field" placeholder="例如：海外霸总漫剧开场三镜头 SOP" />
              </div>
              <div>
                <label class="muted">类型</label>
                <select id="newSkillKind" class="input-field">
                  <option value="skill">Skill 技能包</option>
                  <option value="workflow_sop">流程制作规范 SOP</option>
                </select>
              </div>
              <div>
                <label class="muted">分类</label>
                <input id="newSkillCategory" class="input-field" value="视频生图工作流" placeholder="分镜剧本 / 剪辑成片SOP…" />
              </div>
              <div>
                <label class="muted">标签（逗号分隔）</label>
                <input id="newSkillTags" class="input-field" placeholder="漫剧,分镜,Seedance" />
              </div>
            </div>
            <div style="margin-top:8px;">
              <label class="muted">用途与核心说明 *</label>
              <input id="newSkillPurpose" class="input-field" placeholder="简要说明该 Skill 或制作规范解决什么问题、何时使用" />
            </div>
            <div style="margin-top:8px;">
              <label class="muted">使用指南 / 制作方法规范 (Markdown) *</label>
              <textarea id="newSkillGuide" class="input-field" rows="3" placeholder="1. 输入原剧本...\n2. 套用角色一致性锚点...\n3. 导出至剪映时间线..."></textarea>
            </div>
            <div style="margin-top:8px;">
              <label class="muted">核心提示词模板（可选，导入无限画布时自动注入节点 Prompt）</label>
              <textarea id="newSkillPrompt" class="input-field" rows="2" placeholder="可选：输入标准分镜/视觉提示词模板…"></textarea>
            </div>
            <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:10px;">
              <button class="btn btn-sm" id="cancelCreateSkillBtn">取消</button>
              <button class="btn btn-primary btn-sm" id="submitCreateSkillBtn">立即发布入库</button>
            </div>
          </div>`
        : ""
    }

    <div>${cardsHtml}</div>
  `;

  const roomSel = document.getElementById("skillTargetRoomSelect");
  if (roomSel) {
    roomSel.onchange = () => {
      skillHubState.selectedRoomId = roomSel.value || "room-main-studio";
    };
  }
  const toggleBtn = document.getElementById("skillToggleCreateBtn");
  if (toggleBtn) {
    toggleBtn.onclick = () => {
      skillHubState.showCreateForm = !skillHubState.showCreateForm;
      renderSkillHubPage(vp);
    };
  }
  const kindSel = document.getElementById("skillKindFilter");
  if (kindSel) {
    kindSel.onchange = () => {
      skillHubState.filterKind = kindSel.value;
      renderSkillHubPage(vp);
    };
  }
  const catSel = document.getElementById("skillCategoryFilter");
  if (catSel) {
    catSel.onchange = () => {
      skillHubState.filterCategory = catSel.value;
      renderSkillHubPage(vp);
    };
  }
  const searchBtn = document.getElementById("skillSearchBtn");
  const searchInput = document.getElementById("skillSearchInput");
  if (searchBtn && searchInput) {
    const runSearch = () => {
      skillHubState.query = searchInput.value;
      renderSkillHubPage(vp);
    };
    searchBtn.onclick = runSearch;
    searchInput.onkeydown = (e) => {
      if (e.key === "Enter") runSearch();
    };
  }
  const pkgInput = document.getElementById("skillPackageFileInput");
  if (pkgInput) {
    pkgInput.onchange = async () => {
      const f = pkgInput.files && pkgInput.files[0];
      if (!f) return;
      try {
        const fd = new FormData();
        fd.append("file", f);
        const headers = {};
        if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
        const clientMid = resolveClientMachineId();
        if (clientMid) headers["X-Huahua-Machine-Id"] = clientMid;
        const resp = await fetch(apiBase() + "/api/v1/skills/upload-package", {
          method: "POST",
          headers,
          body: fd,
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) throw new Error(data.error || "技能包上传失败");
        toast(`已上传技能包「${(data.skill && data.skill.name) || f.name}」`);
        renderSkillHubPage(vp);
      } catch (err) {
        toast("上传失败：" + err.message);
      }
    };
  }

  const cancelBtn = document.getElementById("cancelCreateSkillBtn");
  if (cancelBtn) {
    cancelBtn.onclick = () => {
      skillHubState.showCreateForm = false;
      renderSkillHubPage(vp);
    };
  }
  const submitBtn = document.getElementById("submitCreateSkillBtn");
  if (submitBtn) {
    submitBtn.onclick = async () => {
      const name = (document.getElementById("newSkillName")?.value || "").trim();
      const purpose = (document.getElementById("newSkillPurpose")?.value || "").trim();
      const usageGuide = (document.getElementById("newSkillGuide")?.value || "").trim();
      if (!name || !purpose) {
        toast("请填写名称与用途简介");
        return;
      }
      const rawTags = (document.getElementById("newSkillTags")?.value || "").trim();
      const tags = rawTags
        ? rawTags.split(/[,，]/).map((s) => s.trim()).filter(Boolean)
        : [];
      try {
        await api("/api/v1/skills", {
          method: "POST",
          body: JSON.stringify({
            name,
            kind: document.getElementById("newSkillKind")?.value || "skill",
            category: (document.getElementById("newSkillCategory")?.value || "").trim() || "通用工具",
            purpose,
            usageGuide: usageGuide || purpose,
            promptTemplate: (document.getElementById("newSkillPrompt")?.value || "").trim(),
            tags,
            visibility: "public",
          }),
        });
        skillHubState.showCreateForm = false;
        toast(`已发布「${name}」到 Skill 技能库`);
        renderSkillHubPage(vp);
      } catch (err) {
        toast("发布失败：" + err.message);
      }
    };
  }

  vp.querySelectorAll("[data-skill-import]").forEach((btn) => {
    btn.onclick = async () => {
      const skillId = btn.getAttribute("data-skill-import");
      const targetRoomId = skillHubState.selectedRoomId || "room-main-studio";
      btn.disabled = true;
      try {
        const res = await api("/api/v1/skills/import-canvas", {
          method: "POST",
          body: JSON.stringify({
            skillId,
            targetRoomId,
            anchorX: 160,
            anchorY: 160,
          }),
        });
        const imp = res.import || {};
        const nCnt = Array.isArray(imp.nodes) ? imp.nodes.length : 0;
        const eCnt = Array.isArray(imp.edges) ? imp.edges.length : 0;
        toast(`已一键导入 ${nCnt} 个节点与 ${eCnt} 条连线至无限画布 (${targetRoomId})`);
        renderSkillHubPage(vp);
      } catch (err) {
        toast("导入画布失败：" + err.message);
        btn.disabled = false;
      }
    };
  });

  vp.querySelectorAll("[data-skill-dl]").forEach((btn) => {
    btn.onclick = async () => {
      const skillId = btn.getAttribute("data-skill-dl");
      const fmt = btn.getAttribute("data-fmt") || "zip";
      try {
        const headers = {};
        if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
        const clientMid = resolveClientMachineId();
        if (clientMid) headers["X-Huahua-Machine-Id"] = clientMid;
        const resp = await fetch(
          apiBase() + `/api/v1/skills/download?id=${encodeURIComponent(skillId)}&format=${encodeURIComponent(fmt)}`,
          { headers }
        );
        if (!resp.ok) {
          const errData = await resp.json().catch(() => ({}));
          throw new Error(errData.error || `HTTP ${resp.status}`);
        }
        const blob = await resp.blob();
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `${skillId}.${fmt}`;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        toast(`已开始下载技能包 (${fmt.toUpperCase()})`);
      } catch (err) {
        toast("下载失败：" + err.message);
      }
    };
  });

  vp.querySelectorAll("[data-skill-like]").forEach((btn) => {
    btn.onclick = async () => {
      const skillId = btn.getAttribute("data-skill-like");
      try {
        await api("/api/v1/skills/like", {
          method: "POST",
          body: JSON.stringify({ skillId, action: "toggle" }),
        });
        renderSkillHubPage(vp);
      } catch (err) {
        toast("操作失败：" + err.message);
      }
    };
  });
}

boot().catch((err) => {
  document.getElementById("statusEngineText").textContent = "内核连接异常：" + err.message;
});
