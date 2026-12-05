package usportal

import (
	"html"
	"net/http"
	"strings"
)

func (s *Service) handlePortalStorefrontPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	cfg, _ := s.store.GetSiteConfig(r.Context())
	if cfg == nil {
		cfg = DefaultSiteConfig(s.now())
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	page := strings.ReplaceAll(portalStorefrontHTML, "__SITE_NAME__", html.EscapeString(cfg.SiteName))
	page = strings.ReplaceAll(page, "__SITE_SUBTITLE__", html.EscapeString(cfg.Subtitle))
	page = strings.ReplaceAll(page, "__REGION_TAG__", html.EscapeString(cfg.RegionTag))
	_, _ = w.Write([]byte(page))
}

func (s *Service) handlePortalAdminPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writePortalErr(w, newPortalError(http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "仅支持 GET 请求", nil))
		return
	}
	adminUser, err := s.requireAdmin(r)
	if err != nil {
		// Strictly return 401 (unauthenticated) or 403 (non-admin) before rendering any admin HTML
		var pe *PortalError
		if err != nil {
			if p, ok := err.(*PortalError); ok {
				pe = p
			}
		}
		if pe == nil {
			pe = newPortalError(http.StatusUnauthorized, ErrCodeUnauthorized, "需要管理员登录鉴权", nil)
		}
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(pe.HTTPStatus)
			_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>需要管理员鉴权</title></head><body style="font-family:system-ui,sans-serif;background:#0b1120;color:#e2e8f0;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0"><div style="max-width:460px;background:#111827;border:1px solid #1f2937;border-radius:16px;padding:32px;text-align:center"><h2 style="margin-top:0;color:#f87171">访问受限 (` + http.StatusText(pe.HTTPStatus) + `)</h2><p style="color:#94a3b8;line-height:1.6">` + html.EscapeString(pe.Message) + `</p><a href="/portal" style="display:inline-block;margin-top:16px;padding:10px 20px;border-radius:10px;background:#3b82f6;color:#fff;text-decoration:none">返回前台使用管理员账号登录</a></div></body></html>`))
			return
		}
		writePortalErr(w, pe)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	page := strings.ReplaceAll(portalAdminHTML, "__ADMIN_NAME__", html.EscapeString(adminUser.DisplayName))
	_, _ = w.Write([]byte(page))
}

const portalStorefrontHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>__SITE_NAME__</title>
  <style>
    :root {
      --bg: #070b14; --panel: #111827; --card: #161f33; --border: #24304a;
      --text: #f1f5f9; --muted: #94a3b8; --primary: #3b82f6; --primary-2: #6366f1;
      --green: #10b981; --amber: #f59e0b; --red: #ef4444; --wechat: #07c160;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
      background: radial-gradient(circle at top right, #172554 0%, var(--bg) 52%);
      color: var(--text); min-height: 100vh;
    }
    a { color: #93c5fd; text-decoration: none; }
    .topbar {
      display: flex; align-items: center; justify-content: space-between; gap: 16px;
      padding: 16px 28px; border-bottom: 1px solid var(--border);
      background: rgba(7, 11, 20, 0.85); backdrop-filter: blur(12px); position: sticky; top: 0; z-index: 20;
    }
    .brand { display: flex; align-items: center; gap: 12px; }
    .logo {
      width: 38px; height: 38px; border-radius: 10px;
      background: linear-gradient(135deg, var(--primary), var(--primary-2));
      display: grid; place-items: center; font-weight: 800; font-size: 18px;
    }
    .badge {
      display: inline-block; padding: 3px 10px; border-radius: 999px; font-size: 12px;
      background: rgba(59,130,246,.16); color: #93c5fd; border: 1px solid rgba(59,130,246,.35);
    }
    .badge.green { background: rgba(16,185,129,.15); color: #6ee7b7; border-color: rgba(16,185,129,.35); }
    .badge.amber { background: rgba(245,158,11,.15); color: #fcd34d; border-color: rgba(245,158,11,.35); }
    .container { max-width: 1120px; margin: 28px auto; padding: 0 20px 60px; }
    .banner {
      background: linear-gradient(90deg, rgba(59,130,246,.14), rgba(99,102,241,.14));
      border: 1px solid rgba(99,102,241,.35); border-radius: 14px; padding: 14px 18px;
      margin-bottom: 22px; display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap;
    }
    .tabs { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 20px; }
    .tab {
      background: var(--panel); color: var(--muted); border: 1px solid var(--border);
      padding: 10px 18px; border-radius: 10px; cursor: pointer; font-size: 14px; font-weight: 600;
    }
    .tab.active { background: linear-gradient(135deg, var(--primary), var(--primary-2)); color: #fff; border-color: transparent; }
    .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 20px; }
    .card {
      background: var(--panel); border: 1px solid var(--border); border-radius: 16px;
      padding: 22px; box-shadow: 0 12px 32px rgba(0,0,0,.28);
    }
    .card h3 { margin: 0 0 8px; font-size: 18px; }
    .muted { color: var(--muted); font-size: 13px; line-height: 1.6; }
    .field { margin-bottom: 14px; }
    .field label { display: block; font-size: 13px; color: #cbd5e1; margin-bottom: 6px; }
    .input, select {
      width: 100%; padding: 11px 13px; border-radius: 10px; border: 1px solid var(--border);
      background: #0b1220; color: var(--text); font-size: 14px; outline: none;
    }
    .input:focus { border-color: var(--primary); }
    .row { display: flex; gap: 10px; align-items: center; }
    .btn {
      padding: 11px 16px; border-radius: 10px; border: none; cursor: pointer;
      background: linear-gradient(135deg, var(--primary), var(--primary-2));
      color: #fff; font-weight: 600; font-size: 14px; white-space: nowrap;
    }
    .btn.secondary { background: #1e293b; border: 1px solid var(--border); color: var(--text); }
    .btn.wechat { background: var(--wechat); color: #fff; }
    .btn:disabled { opacity: .55; cursor: not-allowed; }
    .msg {
      margin-top: 12px; padding: 10px 12px; border-radius: 10px; font-size: 13px; display: none; word-break: break-all;
    }
    .msg.show { display: block; }
    .msg.ok { background: rgba(16,185,129,.15); border: 1px solid rgba(16,185,129,.4); color: #6ee7b7; }
    .msg.err { background: rgba(239,68,68,.15); border: 1px solid rgba(239,68,68,.4); color: #fca5a5; }
    .msg.info { background: rgba(59,130,246,.15); border: 1px solid rgba(59,130,246,.4); color: #bfdbfe; }
    .qr-box {
      width: 244px; min-height: 244px; margin: 14px auto; background: #fff; border-radius: 14px;
      padding: 12px; display: grid; place-items: center; color: #334155;
    }
    .prod-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 12px; margin: 14px 0; }
    .prod-card {
      background: var(--card); border: 1px solid var(--border); border-radius: 12px; padding: 14px; cursor: pointer;
    }
    .prod-card.selected { border-color: var(--primary); box-shadow: 0 0 0 2px rgba(59,130,246,.28); }
    .price { font-size: 22px; font-weight: 800; color: #60a5fa; margin: 6px 0; }
    table { width: 100%; border-collapse: collapse; font-size: 13px; margin-top: 12px; }
    th, td { text-align: left; padding: 10px 8px; border-bottom: 1px solid var(--border); }
    th { color: var(--muted); font-weight: 600; }
    .hidden { display: none !important; }
    .modal-mask {
      position: fixed; inset: 0; background: rgba(2,6,23,.78); display: flex; align-items: center; justify-content: center;
      z-index: 50; padding: 20px;
    }
    .modal {
      width: 100%; max-width: 440px; background: var(--panel); border: 1px solid var(--border);
      border-radius: 18px; padding: 24px;
    }
  </style>
</head>
<body>
  <header class="topbar">
    <div class="brand">
      <div class="logo">花</div>
      <div>
        <div style="font-weight:700;font-size:16px" id="siteTitle">__SITE_NAME__</div>
        <div class="muted" style="font-size:12px" id="siteSubtitle">__SITE_SUBTITLE__</div>
      </div>
      <span class="badge">__REGION_TAG__</span>
    </div>
    <div class="row" id="userBar">
      <span class="muted" id="authStateText">未登录</span>
      <a class="btn secondary hidden" id="adminLink" href="/portal/admin">管理后台</a>
      <button class="btn secondary hidden" id="logoutBtn" onclick="logout()">退出登录</button>
    </div>
  </header>

  <main class="container">
    <div class="banner">
      <div id="siteAnnouncement" style="font-size:13px">正在加载美服节点信息...</div>
      <div class="row">
        <a class="badge green" href="/">进入云端工作台</a>
        <span class="badge amber" id="envModeBadge">mode</span>
      </div>
    </div>

    <div class="tabs">
      <button class="tab active" data-tab="auth" onclick="switchTab('auth')">1. 自由注册 / 登录</button>
      <button class="tab" data-tab="wechat" onclick="switchTab('wechat')">2. 微信扫码登录 (绑手机)</button>
      <button class="tab" data-tab="pay" onclick="switchTab('pay')">3. 网页收银台 &amp; 双端订单</button>
      <button class="tab" data-tab="device" onclick="switchTab('device')">4. 客户端下载 &amp; 一机一码</button>
    </div>

    <!-- TAB 1: Free Register + Login -->
    <section id="tab-auth" class="grid">
      <div class="card">
        <h3>开放自由注册</h3>
        <p class="muted">网页注册后自动同步客户端账号与体验积分钱包，支持直接在 Windows 桌面端登录。</p>
        <div class="field"><label>手机号（大陆11位或 +国际区号）</label><input class="input" id="regPhone" placeholder="如 13800138000" /></div>
        <div class="field">
          <label>短信验证码</label>
          <div class="row">
            <input class="input" id="regSms" placeholder="6位数字验证码" />
            <button class="btn secondary" id="regSmsBtn" onclick="sendSMS('regPhone','register','regMsg','regSmsBtn')">获取验证码</button>
          </div>
        </div>
        <div class="field"><label>用户名（3~48位字母数字）</label><input class="input" id="regUser" placeholder="如 creator_01" /></div>
        <div class="field"><label>登录密码（至少6位）</label><input class="input" id="regPass" type="password" placeholder="请输入安全密码" /></div>
        <div class="field"><label>昵称（可选）</label><input class="input" id="regNick" placeholder="展示名称" /></div>
        <button class="btn" style="width:100%" onclick="doRegister()">立即自由注册并登录</button>
        <div class="msg" id="regMsg"></div>
      </div>

      <div class="card">
        <h3>账号密码 / 短信快捷登录</h3>
        <p class="muted">支持用户名或已绑定手机号登录，可透传机器码校验一机一码授权状态。</p>
        <div class="field">
          <label>登录方式</label>
          <select id="loginMode" onchange="toggleLoginMode()">
            <option value="password">用户名 / 手机号 + 密码</option>
            <option value="sms">手机号 + 短信验证码</option>
          </select>
        </div>
        <div class="field"><label>账号 / 手机号</label><input class="input" id="loginAccount" placeholder="用户名或手机号" /></div>
        <div class="field" id="loginPassWrap"><label>密码</label><input class="input" id="loginPass" type="password" placeholder="请输入密码" /></div>
        <div class="field hidden" id="loginSmsWrap">
          <label>短信验证码</label>
          <div class="row">
            <input class="input" id="loginSms" placeholder="6位验证码" />
            <button class="btn secondary" id="loginSmsBtn" onclick="sendSMS('loginAccount','login','loginMsg','loginSmsBtn')">获取验证码</button>
          </div>
        </div>
        <div class="field"><label>设备机器码（可选，格式 HHM-XXXX-...）</label><input class="input" id="loginMachine" placeholder="可留空" /></div>
        <button class="btn" style="width:100%" onclick="doLogin()">登录账号</button>
        <div class="msg" id="loginMsg"></div>
      </div>
    </section>

    <!-- TAB 2: WeChat QR + Mandatory Phone Binding -->
    <section id="tab-wechat" class="grid hidden">
      <div class="card">
        <h3>微信扫码登录（强制绑定手机号）</h3>
        <p class="muted">首次微信扫码授权后必须完成手机号短信验证；若手机号已注册账号将自动安全合号，若已绑定其他微信将拦截防盗绑。</p>
        <div class="qr-box" id="wxQrBox">点击下方按钮生成扫码二维码</div>
        <div class="row" style="justify-content:center;flex-wrap:wrap">
          <button class="btn wechat" onclick="createWeChatQR()">生成 / 刷新微信二维码</button>
          <button class="btn secondary hidden" id="wxMockBtn" onclick="mockWeChatScan()">美服测试：模拟微信扫码确认</button>
        </div>
        <div class="field hidden" id="wxMockOpenIdWrap" style="margin-top:12px">
          <label>测试模拟微信号标识（仅 HUAHUA_WECHAT_DEV_MOCK=true 可用）</label>
          <input class="input" id="wxMockOpenId" value="wx_test_openid_001" />
        </div>
        <div class="msg" id="wxMsg"></div>
      </div>

      <div class="card">
        <h3>当前登录身份与钱包概览</h3>
        <div id="meSummary" class="muted">请先完成注册、登录或微信扫码绑定手机号。</div>
      </div>
    </section>

    <!-- TAB 3: Web + App Unified Cashier -->
    <section id="tab-pay" class="hidden">
      <div class="card" style="margin-bottom:20px">
        <h3>网页端统一收银台（与 App 内余额 / 会员秒级同步）</h3>
        <p class="muted">选择套餐与支付渠道，发起网页端统一下单（clientChannel=web）；支付到账后 Windows 客户端即时生效。</p>
        <div class="prod-grid" id="productGrid"></div>
        <div class="row" style="flex-wrap:wrap;margin-top:12px">
          <select id="payProvider" style="max-width:300px"></select>
          <button class="btn" onclick="createPayOrder()">发起网页端支付订单</button>
        </div>
        <div class="msg" id="payMsg"></div>
        <div id="payCheckoutBox" class="hidden" style="margin-top:16px;padding:16px;border:1px solid var(--border);border-radius:12px;background:#0b1220">
          <div class="row" style="justify-content:space-between;flex-wrap:wrap">
            <div>
              <div style="font-weight:700" id="coOrderNo">订单号</div>
              <div class="muted" id="coOrderMeta"></div>
              <div style="margin-top:8px"><a id="coPayLink" target="_blank" rel="noopener">打开支付跳转链接</a></div>
            </div>
            <div id="coQrWrap" style="background:#fff;padding:8px;border-radius:10px"></div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="row" style="justify-content:space-between">
          <h3 style="margin:0">我的全端充值订单（Web + Desktop App）</h3>
          <button class="btn secondary" onclick="loadMyOrders()">刷新订单与积分</button>
        </div>
        <table>
          <thead><tr><th>订单号</th><th>商品</th><th>金额</th><th>支付渠道</th><th>来源端</th><th>状态</th></tr></thead>
          <tbody id="orderTableBody"><tr><td colspan="6" class="muted">登录后自动加载订单...</td></tr></tbody>
        </table>
      </div>
    </section>

    <!-- TAB 4: Client Download & Device Licensing -->
    <section id="tab-device" class="grid hidden">
      <div class="card">
        <h3>客户端安装包下载</h3>
        <p class="muted">在网页端完成注册与充值后，下载桌面客户端登录即可共享全部权益与一机一码授权。</p>
        <div class="row" style="flex-wrap:wrap;margin-top:14px">
          <a class="btn" id="dlWinLink" href="#">下载 Windows 客户端 (x64)</a>
          <a class="btn secondary" id="dlMacLink" href="#">下载 macOS 客户端</a>
        </div>
      </div>

      <div class="card">
        <h3>个人设备一机一码状态查询</h3>
        <div class="field"><label>设备机器码（可留空查最近登录设备）</label><input class="input" id="devMachineInput" placeholder="HHM-XXXX-XXXX-XXXX-XXXX" /></div>
        <button class="btn" onclick="queryDeviceStatus()">查询设备授权状态</button>
        <div class="msg" id="devMsg"></div>
      </div>
    </section>
  </main>

  <!-- Mandatory Phone Binding Wizard Modal after WeChat Scan -->
  <div id="bindPhoneModal" class="modal-mask hidden">
    <div class="modal">
      <h3 style="margin-top:0">微信已授权 · 请绑定手机号</h3>
      <p class="muted" id="bindWeChatHint">为保障账号资产与双端同步，请验证手机号完成登录。</p>
      <div class="field"><label>手机号</label><input class="input" id="bindPhoneInput" placeholder="13800138000" /></div>
      <div class="field">
        <label>短信验证码（绑定专用）</label>
        <div class="row">
          <input class="input" id="bindSmsInput" placeholder="6位验证码" />
          <button class="btn secondary" id="bindSmsBtn" onclick="sendSMS('bindPhoneInput','bind_phone','bindMsg','bindSmsBtn')">获取验证码</button>
        </div>
      </div>
      <div class="field"><label>设置账号密码（可选，用于客户端密码登录）</label><input class="input" id="bindPassInput" type="password" placeholder="留空则仅用微信/短信登录" /></div>
      <div class="row" style="justify-content:flex-end">
        <button class="btn secondary" onclick="closeBindModal()">取消</button>
        <button class="btn wechat" onclick="submitWeChatBindPhone()">确认绑定并登录</button>
      </div>
      <div class="msg" id="bindMsg"></div>
    </div>
  </div>

  <script>
    const state = {
      token: localStorage.getItem('huahua_portal_token') || '',
      wxState: '', wxPollTimer: null, bindToken: '',
      selectedProductId: '', payPollTimer: null, activeOrderNo: ''
    };

    function escHtml(v) {
      return String(v == null ? '' : v)
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
    }

    function safeHref(raw) {
      const s = String(raw || '').trim();
      if (!s) return '#';
      if (s.startsWith('/') && !s.startsWith('//') && !s.startsWith('/\\')) return s;
      try {
        const u = new URL(s);
        if (u.protocol === 'https:' || u.protocol === 'http:') return u.href;
      } catch (_) {}
      return '#';
    }

    function renderQrImg(container, svgStr, altText) {
      if (!container) return;
      container.textContent = '';
      if (!svgStr) return;
      const img = document.createElement('img');
      img.alt = altText || '二维码';
      img.style.width = '220px';
      img.style.height = '220px';
      img.style.display = 'block';
      img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(String(svgStr));
      container.appendChild(img);
    }

    function stopWxPoll() {
      if (state.wxPollTimer) {
        clearInterval(state.wxPollTimer);
        state.wxPollTimer = null;
      }
    }

    function stopPayPoll() {
      if (state.payPollTimer) {
        clearInterval(state.payPollTimer);
        state.payPollTimer = null;
      }
    }

    function setToken(tok) {
      state.token = tok || '';
      if (tok) {
        localStorage.setItem('huahua_portal_token', tok);
        document.cookie = 'huahua_portal_token=' + encodeURIComponent(tok) + '; path=/; SameSite=Lax';
      } else {
        localStorage.removeItem('huahua_portal_token');
        document.cookie = 'huahua_portal_token=; path=/; Max-Age=0';
      }
      refreshMe();
    }

    function showMsg(id, type, text) {
      const el = document.getElementById(id);
      if (!el) return;
      el.className = 'msg show ' + type;
      el.textContent = text;
    }

    async function api(path, opts = {}) {
      const headers = Object.assign({ 'Content-Type': 'application/json' }, opts.headers || {});
      if (state.token) headers['Authorization'] = 'Bearer ' + state.token;
      const res = await fetch(path, Object.assign({}, opts, { headers }));
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
      return data;
    }

    function switchTab(name) {
      if (name !== 'wechat') stopWxPoll();
      if (name !== 'pay') stopPayPoll();
      document.querySelectorAll('.tab').forEach(b => b.classList.toggle('active', b.dataset.tab === name));
      ['auth','wechat','pay','device'].forEach(t => {
        document.getElementById('tab-' + t).classList.toggle('hidden', t !== name);
      });
      if (name === 'pay') { loadCatalog(); if (state.token) loadMyOrders(); }
    }

    function toggleLoginMode() {
      const m = document.getElementById('loginMode').value;
      document.getElementById('loginPassWrap').classList.toggle('hidden', m !== 'password');
      document.getElementById('loginSmsWrap').classList.toggle('hidden', m !== 'sms');
    }

    async function sendSMS(phoneInputId, scene, msgId, btnId) {
      const phone = document.getElementById(phoneInputId).value.trim();
      const btn = document.getElementById(btnId);
      try {
        btn.disabled = true;
        const data = await api('/api/v1/portal/sms/send', { method: 'POST', body: JSON.stringify({ phone, scene }) });
        showMsg(msgId, 'ok', data.devHint || ('验证码已发送至 ' + data.phoneMasked + '，5分钟有效'));
        let sec = data.cooldownSec || 60;
        const timer = setInterval(() => {
          sec--;
          btn.textContent = sec > 0 ? (sec + 's 后重发') : '获取验证码';
          if (sec <= 0) { clearInterval(timer); btn.disabled = false; }
        }, 1000);
      } catch (e) {
        btn.disabled = false;
        showMsg(msgId, 'err', e.message);
      }
    }

    async function doRegister() {
      try {
        const data = await api('/api/v1/portal/auth/register', {
          method: 'POST',
          body: JSON.stringify({
            phone: document.getElementById('regPhone').value.trim(),
            smsCode: document.getElementById('regSms').value.trim(),
            username: document.getElementById('regUser').value.trim(),
            password: document.getElementById('regPass').value,
            displayName: document.getElementById('regNick').value.trim()
          })
        });
        setToken(data.accessToken);
        showMsg('regMsg', 'ok', '注册成功！欢迎 ' + data.user.displayName + '（已同步客户端账号）');
      } catch (e) { showMsg('regMsg', 'err', e.message); }
    }

    async function doLogin() {
      const loginType = document.getElementById('loginMode').value;
      try {
        const data = await api('/api/v1/portal/auth/login', {
          method: 'POST',
          body: JSON.stringify({
            loginType,
            account: document.getElementById('loginAccount').value.trim(),
            phone: document.getElementById('loginAccount').value.trim(),
            password: document.getElementById('loginPass').value,
            smsCode: document.getElementById('loginSms').value.trim(),
            machineId: document.getElementById('loginMachine').value.trim()
          })
        });
        setToken(data.accessToken);
        showMsg('loginMsg', 'ok', '登录成功！当前用户：' + data.user.displayName);
      } catch (e) { showMsg('loginMsg', 'err', e.message); }
    }

    async function createWeChatQR() {
      stopWxPoll();
      try {
        const data = await api('/api/v1/portal/auth/wechat/qr', { method: 'POST', body: JSON.stringify({ clientChannel: 'web' }) });
        state.wxState = data.state;
        renderQrImg(document.getElementById('wxQrBox'), data.qrSvg, '微信扫码登录二维码');
        document.getElementById('wxMockBtn').classList.toggle('hidden', !data.mockAvailable);
        document.getElementById('wxMockOpenIdWrap').classList.toggle('hidden', !data.mockAvailable);
        showMsg('wxMsg', 'info', '二维码已生成（模式：' + data.mode + '），请使用微信扫码确认...');
        state.wxPollTimer = setInterval(pollWeChat, 2000);
      } catch (e) { showMsg('wxMsg', 'err', e.message); }
    }

    async function mockWeChatScan() {
      if (!state.wxState) return;
      try {
        const oid = document.getElementById('wxMockOpenId').value.trim() || 'wx_test_openid_001';
        await api('/api/v1/portal/auth/wechat/mock-scan', {
          method: 'POST',
          body: JSON.stringify({ state: state.wxState, action: 'confirm', openId: oid, unionId: 'u_' + oid, nickname: '美服测试微信用户' })
        });
        await pollWeChat();
      } catch (e) { showMsg('wxMsg', 'err', e.message); }
    }

    async function pollWeChat() {
      if (!state.wxState) { stopWxPoll(); return; }
      try {
        const data = await api('/api/v1/portal/auth/wechat/poll?state=' + encodeURIComponent(state.wxState));
        if (data.status === 'need_bind_phone') {
          stopWxPoll();
          state.bindToken = data.bindToken;
          document.getElementById('bindWeChatHint').textContent =
            '微信【' + (data.wechatProfile?.nickname || '微信用户') + '】授权成功！请绑定手机号完成最后一步。';
          document.getElementById('bindPhoneModal').classList.remove('hidden');
          showMsg('wxMsg', 'info', '微信已授权，请在弹窗中完成手机号绑定。');
          return false;
        } else if (data.status === 'authenticated') {
          stopWxPoll();
          setToken(data.accessToken);
          showMsg('wxMsg', 'ok', '微信登录成功！欢迎回来 ' + (data.user?.displayName || ''));
          return false;
        } else if (data.status === 'expired') {
          stopWxPoll();
          state.wxState = '';
          showMsg('wxMsg', 'err', '二维码已过期，请点击刷新重新生成。');
          return false;
        }
        return true;
      } catch (e) {
        stopWxPoll();
        showMsg('wxMsg', 'err', '微信扫码状态轮询中断：' + e.message);
        return false;
      }
    }

    function closeBindModal() { document.getElementById('bindPhoneModal').classList.add('hidden'); }

    async function submitWeChatBindPhone() {
      try {
        const data = await api('/api/v1/portal/auth/wechat/bind-phone', {
          method: 'POST',
          body: JSON.stringify({
            bindToken: state.bindToken,
            phone: document.getElementById('bindPhoneInput').value.trim(),
            smsCode: document.getElementById('bindSmsInput').value.trim(),
            password: document.getElementById('bindPassInput').value
          })
        });
        closeBindModal();
        setToken(data.accessToken);
        showMsg('wxMsg', 'ok', (data.merged ? '已自动合并至原手机账号并登录！' : '手机号绑定并注册成功！') + ' 用户：' + data.user.displayName);
      } catch (e) { showMsg('bindMsg', 'err', e.message); }
    }

    async function loadCatalog() {
      try {
        const data = await api('/api/v1/portal/pay/catalog');
        const grid = document.getElementById('productGrid');
        grid.innerHTML = '';
        (data.products || []).forEach((p, idx) => {
          if (!state.selectedProductId && idx === 0) state.selectedProductId = p.id;
          const div = document.createElement('div');
          div.className = 'prod-card' + (state.selectedProductId === p.id ? ' selected' : '');
          div.innerHTML = '<div style="font-weight:700">' + escHtml(p.name) + '</div><div class="price">¥' + escHtml((p.amountFen/100).toFixed(2)) + '</div><div class="muted">积分：' + escHtml(p.points + (p.bonusPoints||0)) + '</div>';
          div.onclick = () => { state.selectedProductId = p.id; loadCatalog(); };
          grid.appendChild(div);
        });
        const sel = document.getElementById('payProvider');
        sel.innerHTML = '';
        (data.providers || []).forEach(pr => {
          const opt = document.createElement('option');
          opt.value = pr.id;
          opt.textContent = pr.name + (pr.enabled ? ' [已启用]' : ' [待配置]');
          sel.appendChild(opt);
        });
      } catch (e) { showMsg('payMsg', 'err', e.message); }
    }

    async function createPayOrder() {
      if (!state.token) { showMsg('payMsg', 'err', '请先登录后再发起充值'); return; }
      try {
        const data = await api('/api/v1/portal/pay/create', {
          method: 'POST',
          body: JSON.stringify({
            productId: state.selectedProductId,
            channel: document.getElementById('payProvider').value,
            clientChannel: 'web'
          })
        });
        state.activeOrderNo = data.orderNo;
        document.getElementById('payCheckoutBox').classList.remove('hidden');
        document.getElementById('coOrderNo').textContent = '订单号：' + data.orderNo;
        document.getElementById('coOrderMeta').textContent = data.productName + ' · ¥' + (data.amountCents/100).toFixed(2) + ' · 渠道：' + data.channel + ' · 状态：' + data.status;
        const link = document.getElementById('coPayLink');
        const checkedPayHref = safeHref(data.payUrl);
        link.href = checkedPayHref;
        if (checkedPayHref !== '#') {
          link.classList.remove('hidden');
          link.textContent = '点击跳转支付页面';
        } else {
          link.classList.add('hidden');
        }
        renderQrImg(document.getElementById('coQrWrap'), data.qrSvg || '', '订单支付二维码');
        showMsg('payMsg', 'ok', '下单成功！订单 ' + data.orderNo + ' 已创建，正在等待支付回调同步...');
        loadMyOrders();
        stopPayPoll();
        state.payPollTimer = setInterval(pollActiveOrder, 3000);
      } catch (e) { showMsg('payMsg', 'err', e.message); }
    }

    async function pollActiveOrder() {
      if (!state.activeOrderNo || !state.token) { stopPayPoll(); return; }
      try {
        const data = await api('/api/v1/portal/pay/order?orderNo=' + encodeURIComponent(state.activeOrderNo));
        const st = String(data.order?.status || '');
        if (st === 'credited') {
          stopPayPoll();
          showMsg('payMsg', 'ok', '支付已到账！当前可用积分：' + (data.wallet?.totalPoints ?? ''));
          loadMyOrders(); refreshMe();
        } else if (st === 'expired' || st === 'failed' || st === 'create_failed' || st === 'closed') {
          stopPayPoll();
          showMsg('payMsg', 'err', '订单已进入终态：' + st);
          loadMyOrders();
        }
      } catch (e) {
        stopPayPoll();
        showMsg('payMsg', 'err', '订单状态轮询中断：' + e.message);
      }
    }

    async function loadMyOrders() {
      if (!state.token) return;
      try {
        const data = await api('/api/v1/portal/pay/orders?page=1&pageSize=20');
        const tb = document.getElementById('orderTableBody');
        if (!data.orders || !data.orders.length) {
          tb.innerHTML = '<tr><td colspan="6" class="muted">暂无充值记录</td></tr>';
          return;
        }
        tb.innerHTML = data.orders.map(o =>
          '<tr><td>' + escHtml(o.orderNo) + '</td><td>' + escHtml(o.productName) + '</td><td>¥' + escHtml((o.amountCents/100).toFixed(2)) + '</td><td>' + escHtml(o.channel) + '</td><td>' + escHtml(o.clientChannel) + '</td><td>' + escHtml(o.status) + '</td></tr>'
        ).join('');
      } catch (e) {}
    }

    async function queryDeviceStatus() {
      if (!state.token) { showMsg('devMsg', 'err', '请先登录后查询设备一机一码状态'); return; }
      const m = document.getElementById('devMachineInput').value.trim();
      try {
        const q = m ? ('?machineId=' + encodeURIComponent(m)) : '';
        const data = await api('/api/v1/portal/device/status' + q);
        showMsg('devMsg', 'ok', JSON.stringify(data.status || data));
      } catch (e) { showMsg('devMsg', 'err', e.message); }
    }

    async function refreshMe() {
      const bar = document.getElementById('authStateText');
      const logoutBtn = document.getElementById('logoutBtn');
      const adminLink = document.getElementById('adminLink');
      const summary = document.getElementById('meSummary');
      if (!state.token) {
        bar.textContent = '未登录';
        logoutBtn.classList.add('hidden');
        adminLink.classList.add('hidden');
        summary.textContent = '尚未登录。';
        return;
      }
      try {
        const data = await api('/api/v1/portal/auth/me');
        const u = data.user;
        bar.textContent = u.displayName + ' (' + (u.phoneMasked || u.username) + ')';
        logoutBtn.classList.remove('hidden');
        adminLink.classList.toggle('hidden', u.role !== 'admin');
        summary.innerHTML =
          '<div>账号：<b>' + escHtml(u.username) + '</b> · 角色：<b>' + escHtml(u.role) + '</b></div>' +
          '<div>绑定手机：<b>' + escHtml(u.phoneMasked || '未绑定') + '</b> · 微信绑定：<b>' + (u.wechatBound ? ('已绑 (' + escHtml(u.wechatNickname || '微信') + ')') : '未绑定') + '</b></div>' +
          (data.wallet ? ('<div>会员等级：<b>' + escHtml(data.wallet.planName) + '</b> · 可用积分：<b>' + escHtml(data.wallet.totalPoints) + '</b></div>') : '');
      } catch (e) {
        setToken('');
      }
    }

    function logout() { stopWxPoll(); stopPayPoll(); setToken(''); }

    async function initSite() {
      try {
        const info = await api('/api/v1/portal/site-info');
        if (info.siteConfig) {
          document.getElementById('siteTitle').textContent = info.siteConfig.siteName;
          document.getElementById('siteSubtitle').textContent = info.siteConfig.subtitle;
          document.getElementById('siteAnnouncement').textContent = info.siteConfig.announcement;
          document.getElementById('dlWinLink').href = safeHref(info.siteConfig.downloadWinUrl);
          document.getElementById('dlMacLink').href = safeHref(info.siteConfig.downloadMacUrl);
        }
        document.getElementById('envModeBadge').textContent = 'mode: ' + info.mode;
      } catch (e) {}
      await refreshMe();

      // Take over WeChat OAuth2 redirect callback (?wechat_state=...)
      const params = new URLSearchParams(window.location.search);
      const callbackWxState = (params.get('wechat_state') || '').trim();
      if (callbackWxState) {
        try {
          window.history.replaceState({}, document.title, window.location.pathname);
        } catch (_) {}
        switchTab('wechat');
        state.wxState = callbackWxState;
        showMsg('wxMsg', 'info', '正在确认微信授权状态...');
        const shouldContinue = await pollWeChat();
        if (shouldContinue && state.wxState) {
          stopWxPoll();
          state.wxPollTimer = setInterval(pollWeChat, 2000);
        }
      }
    }
    initSite();
  </script>
</body>
</html>`

const portalAdminHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>花花工具箱 · 建站管理后台</title>
  <style>
    :root { --bg:#060a12; --panel:#111827; --border:#1f2937; --text:#f1f5f9; --muted:#94a3b8; --primary:#3b82f6; --green:#10b981; }
    * { box-sizing:border-box; }
    body { margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC",sans-serif; background:var(--bg); color:var(--text); }
    .top { display:flex; justify-content:space-between; align-items:center; padding:16px 28px; border-bottom:1px solid var(--border); background:#0b1220; }
    .wrap { max-width:1180px; margin:24px auto; padding:0 20px 60px; }
    .grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(260px,1fr)); gap:16px; margin-bottom:20px; }
    .card { background:var(--panel); border:1px solid var(--border); border-radius:14px; padding:18px; margin-bottom:18px; }
    .kpi { font-size:26px; font-weight:800; color:#60a5fa; margin:6px 0; }
    .muted { color:var(--muted); font-size:13px; }
    .input { width:100%; padding:10px 12px; border-radius:8px; border:1px solid var(--border); background:#0b1220; color:var(--text); margin-top:4px; }
    .btn { padding:10px 16px; border-radius:8px; border:none; background:var(--primary); color:#fff; font-weight:600; cursor:pointer; }
    table { width:100%; border-collapse:collapse; font-size:13px; }
    th, td { text-align:left; padding:10px 8px; border-bottom:1px solid var(--border); }
    th { color:var(--muted); }
  </style>
</head>
<body>
  <header class="top">
    <div><strong>花花工具箱 · 美服建站管理后台</strong> <span class="muted">（管理员：__ADMIN_NAME__）</span></div>
    <div><a href="/portal" style="color:#93c5fd;text-decoration:none">返回前台门户</a></div>
  </header>
  <main class="wrap">
    <div class="grid" id="kpiGrid"></div>
    <div class="card">
      <h3 style="margin-top:0">数据库连接与第三方集成状态</h3>
      <pre id="infraStatus" style="background:#0b1220;padding:12px;border-radius:10px;overflow:auto;font-size:12px;color:#cbd5e1">加载中...</pre>
    </div>
    <div class="card">
      <h3 style="margin-top:0">美服建站配置</h3>
      <div class="grid">
        <div><label class="muted">站点名称</label><input class="input" id="cfgName" /></div>
        <div><label class="muted">节点标签</label><input class="input" id="cfgRegion" /></div>
        <div><label class="muted">Windows 安装包地址</label><input class="input" id="cfgWinUrl" /></div>
        <div><label class="muted">公告内容</label><input class="input" id="cfgAnn" /></div>
      </div>
      <div style="margin-bottom:12px"><label><input type="checkbox" id="cfgAllowReg" /> 允许新用户开放自由注册</label></div>
      <button class="btn" onclick="saveSiteConfig()">保存站点配置</button>
      <span id="cfgSaveMsg" class="muted" style="margin-left:12px"></span>
    </div>
    <div class="card">
      <h3 style="margin-top:0">注册用户与微信绑定列表</h3>
      <table>
        <thead><tr><th>用户ID</th><th>用户名</th><th>手机号(脱敏)</th><th>角色</th><th>微信绑定</th><th>注册方式</th></tr></thead>
        <tbody id="userRows"></tbody>
      </table>
    </div>
  </main>
  <script>
    const token = localStorage.getItem('huahua_portal_token') || new URLSearchParams(location.search).get('token') || '';
    function escHtml(v) {
      return String(v == null ? '' : v)
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
    }
    async function adminApi(path, opts = {}) {
      const headers = Object.assign({ 'Content-Type': 'application/json' }, opts.headers || {});
      if (token) headers['Authorization'] = 'Bearer ' + token;
      const res = await fetch(path, Object.assign({}, opts, { headers }));
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
      return data;
    }
    async function loadOverview() {
      const d = await adminApi('/api/v1/portal/admin/overview');
      const st = d.database.stats || {};
      document.getElementById('kpiGrid').innerHTML = [
        ['数据库引擎', String(st.activeDriver || '') + (st.fallbackActive ? ' (降级)' : '')],
        ['注册用户数', d.totalUsers],
        ['微信绑定数', st.oauthBindingsCount || 0],
        ['全端订单记录', st.orderMetasCount || 0]
      ].map(([k,v]) => '<div class="card"><div class="muted">' + escHtml(k) + '</div><div class="kpi">' + escHtml(v) + '</div></div>').join('');
      document.getElementById('infraStatus').textContent = JSON.stringify({ database: d.database, integrations: d.integrations, licensing: d.licensingSummary }, null, 2);
      if (d.siteConfig) {
        document.getElementById('cfgName').value = d.siteConfig.siteName || '';
        document.getElementById('cfgRegion').value = d.siteConfig.regionTag || '';
        document.getElementById('cfgWinUrl').value = d.siteConfig.downloadWinUrl || '';
        document.getElementById('cfgAnn').value = d.siteConfig.announcement || '';
        document.getElementById('cfgAllowReg').checked = !!d.siteConfig.allowFreeRegister;
      }
      document.getElementById('userRows').innerHTML = (d.users || []).map(u =>
        '<tr><td>' + escHtml(u.id) + '</td><td>' + escHtml(u.username) + '</td><td>' + escHtml(u.phoneMasked || '-') + '</td><td>' + escHtml(u.role) + '</td><td>' + (u.wechatBound ? ('已绑定 (' + escHtml(u.wechatNickname || '') + ')') : '未绑定') + '</td><td>' + escHtml(u.registeredVia) + '</td></tr>'
      ).join('') || '<tr><td colspan="6" class="muted">暂无注册用户</td></tr>';
    }
    async function saveSiteConfig() {
      const msg = document.getElementById('cfgSaveMsg');
      try {
        await adminApi('/api/v1/portal/admin/site-config', {
          method: 'PUT',
          body: JSON.stringify({
            siteName: document.getElementById('cfgName').value,
            regionTag: document.getElementById('cfgRegion').value,
            downloadWinUrl: document.getElementById('cfgWinUrl').value,
            announcement: document.getElementById('cfgAnn').value,
            allowFreeRegister: document.getElementById('cfgAllowReg').checked
          })
        });
        msg.textContent = '配置已保存！';
      } catch (e) { msg.textContent = '保存失败：' + e.message; }
    }
    loadOverview().catch(e => { document.getElementById('infraStatus').textContent = '加载失败：' + e.message; });
  </script>
</body>
</html>`
