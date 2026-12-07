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
			_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>需要管理员鉴权</title></head><body style="font-family:system-ui,sans-serif;background:#0b1120;color:#e2e8f0;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0"><div style="max-width:460px;background:#111827;border:1px solid #1f2937;border-radius:16px;padding:32px;text-align:center"><h2 style="margin-top:0;color:#f87171">访问受限 (` + http.StatusText(pe.HTTPStatus) + `)</h2><p style="color:#94a3b8;line-height:1.6">` + html.EscapeString(pe.Message) + `</p><div style="display:flex;gap:10px;justify-content:center;flex-wrap:wrap;margin-top:18px"><a href="/website/" style="display:inline-block;padding:10px 20px;border-radius:10px;background:#d9822b;color:#fff;text-decoration:none;font-weight:600">前往官网登录管理员账号</a><a href="/portal" style="display:inline-block;padding:10px 20px;border-radius:10px;background:#3b82f6;color:#fff;text-decoration:none;font-weight:600">前往门户登录</a></div></div></body></html>`))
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
        <button class="btn secondary" style="width:100%;margin-top:10px;display:flex;align-items:center;justify-content:center;gap:8px" id="portalGoogleBtn" onclick="startGoogleLogin()">
          <span style="font-weight:800;color:#60a5fa">G</span> 使用 Google 邮箱一键登录
        </button>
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
      <div class="card" id="machineVerifyCard" style="border-color:rgba(99,102,241,.55)">
        <h3>一机一码 · 获取注册绑定验证码</h3>
        <p class="muted">将花花工具箱客户端显示的本机硬件码粘贴到下方，系统将生成 15 分钟内有效的专属绑定验证码（HHV-...），返回客户端输入即可完成账号注册与本机绑定。</p>
        <div class="field">
          <label>客户端本机码（Machine ID）</label>
          <input class="input" id="mvMachineInput" placeholder="如 HHM-XXXX-XXXX-XXXX-XXXX" />
        </div>
        <button class="btn" style="width:100%" onclick="issueMachineVerifyCode()">匹配本机码并生成验证码</button>
        <div id="mvResultBox" class="hidden" style="margin-top:14px;padding:14px;border-radius:12px;background:rgba(16,185,129,.12);border:1px solid rgba(16,185,129,.4)">
          <div class="muted" style="margin-bottom:4px">您的专属注册绑定验证码（15 分钟有效）：</div>
          <div class="row" style="justify-content:space-between;gap:10px">
            <code id="mvCodeOut" style="font-size:20px;font-weight:800;letter-spacing:1.5px;color:#6ee7b7"></code>
            <button class="btn secondary" type="button" onclick="copyMachineVerifyCode()">复制验证码</button>
          </div>
        </div>
        <div class="msg" id="mvMsg"></div>
      </div>

      <div class="card">
        <h3>客户端安装包下载</h3>
        <p class="muted">在网页端完成一机一码校验后，下载桌面客户端登录即可共享全部权益与配套组件。</p>
        <div class="row" style="flex-wrap:wrap;margin-top:14px">
          <a class="btn" id="dlWinLink" href="#">下载 Windows 客户端 (x64)</a>
          <a class="btn secondary" id="dlMacLink" href="#">下载 macOS 客户端</a>
        </div>
        <hr style="border:none;border-top:1px solid var(--border);margin:18px 0" />
        <h4 style="margin:0 0 8px">个人设备授权状态查询</h4>
        <div class="field"><label>设备机器码（可留空查最近登录设备）</label><input class="input" id="devMachineInput" placeholder="HHM-XXXX-XXXX-XXXX-XXXX" /></div>
        <button class="btn secondary" onclick="queryDeviceStatus()">查询设备授权状态</button>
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
        localStorage.setItem('hh-auth-token', tok);
        document.cookie = 'huahua_portal_token=' + encodeURIComponent(tok) + '; path=/; SameSite=Lax' + (location.protocol === 'https:' ? '; Secure' : '');
      } else {
        localStorage.removeItem('huahua_portal_token');
        localStorage.removeItem('hh-auth-token');
        document.cookie = 'huahua_portal_token=; path=/; Max-Age=0';
      }
      refreshMe();
    }

    function startGoogleLogin() {
      const url = '/api/v1/portal/auth/google/start?returnTo=' + encodeURIComponent('/portal') + '&mode=popup';
      const w = 500, h = 620;
      const left = Math.max(0, (screen.width - w) / 2), top = Math.max(0, (screen.height - h) / 2);
      const pop = window.open(url, 'huahua_google_oauth', 'width=' + w + ',height=' + h + ',left=' + left + ',top=' + top);
      if (!pop) { window.location.href = '/api/v1/portal/auth/google/start?returnTo=' + encodeURIComponent('/portal') + '&mode=redirect'; }
    }

    async function exchangeOAuthCode(code) {
      try {
        const data = await api('/api/v1/portal/auth/oauth/exchange', { method: 'POST', body: JSON.stringify({ code }) });
        setToken(data.accessToken || data.token);
        showMsg('loginMsg', 'ok', 'Google 邮箱一键登录成功！欢迎 ' + (data.user?.displayName || data.user?.email || ''));
      } catch (e) { showMsg('loginMsg', 'err', e.message); }
    }

    window.addEventListener('message', function (ev) {
      if (ev.origin !== window.location.origin) return;
      if (ev.data && ev.data.type === 'huahua:oauth:code') {
        if (ev.data.code) exchangeOAuthCode(ev.data.code);
        else if (ev.data.error) showMsg('loginMsg', 'err', ev.data.error);
      }
    });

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
          div.innerHTML = '<div style="font-weight:700">' + escHtml(p.name) + '</div><div class="price">¥' + escHtml((p.amountFen/100).toFixed(2)) + (p.bonusFen > 0 ? ' <span class="badge ok" style="font-size:11px;margin-left:4px">+赠 ¥' + escHtml((p.bonusFen/100).toFixed(p.bonusFen%100===0?0:2)) + '</span>' : '') + '</div><div class="muted">积分：' + escHtml(p.points + (p.bonusPoints||0)) + '</div>';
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
          '<tr><td>' + escHtml(o.orderNo) + '</td><td>' + escHtml(o.productName) + '</td><td>¥' + escHtml((o.amountCents/100).toFixed(2)) + (o.bonusFen > 0 ? ' <span class="badge ok">+赠¥' + escHtml((o.bonusFen/100).toFixed(o.bonusFen%100===0?0:2)) + '</span>' : '') + '</td><td>' + escHtml(o.channel) + '</td><td>' + escHtml(o.clientChannel === 'web' ? '网页端' : '桌面 App') + '</td><td>' + escHtml(o.status) + '</td></tr>'
        ).join('');
      } catch (e) {}
    }

    async function issueMachineVerifyCode() {
      const m = (document.getElementById('mvMachineInput').value || '').trim();
      if (!m) { showMsg('mvMsg', 'err', '请先粘贴客户端显示的本机设备码（HHM-...）'); return; }
      try {
        const data = await api('/api/v1/portal/machine-code/issue', { method: 'POST', body: JSON.stringify({ machineId: m }) });
        document.getElementById('mvCodeOut').textContent = data.verifyCode || '';
        document.getElementById('mvResultBox').classList.remove('hidden');
        showMsg('mvMsg', 'ok', data.message || '绑定验证码已生成，请返回客户端输入');
      } catch (e) { showMsg('mvMsg', 'err', e.message); }
    }

    function copyMachineVerifyCode() {
      const code = (document.getElementById('mvCodeOut').textContent || '').trim();
      if (!code) return;
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(code).then(() => showMsg('mvMsg', 'ok', '已复制验证码：' + code));
      } else {
        showMsg('mvMsg', 'info', '请手动复制验证码：' + code);
      }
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
          (data.wallet ? ('<div>会员等级：<b>' + escHtml(data.wallet.planName) + '</b> · 可用积分：<b>' + escHtml(data.wallet.totalPoints) + '</b> · 赠送金额余额：<b>¥' + escHtml(Number(data.wallet.giftBalanceYuan || 0).toFixed(2)) + '</b></div>') : '');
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

      const params = new URLSearchParams(window.location.search);
      const qMachine = (params.get('machineId') || '').trim();
      if (qMachine) {
        const mvIn = document.getElementById('mvMachineInput');
        if (mvIn) mvIn.value = qMachine;
      }
      if (window.location.hash === '#machine-verify' || qMachine) {
        switchTab('device');
      }

      // Take over WeChat OAuth2 redirect callback (?wechat_state=...) and Google OAuth (?oauth_code=...)
      const oauthCode = (params.get('oauth_code') || '').trim();
      const oauthErr = (params.get('oauth_error') || '').trim();
      if (oauthCode || oauthErr) {
        try { window.history.replaceState({}, document.title, window.location.pathname); } catch (_) {}
        if (oauthCode) await exchangeOAuthCode(oauthCode);
        else if (oauthErr) showMsg('loginMsg', 'err', oauthErr);
      }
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
  <title>花花工具箱 · 后端管理控制台</title>
  <style>
    :root {
      --bg:#060a12; --panel:#111827; --card:#0f172a; --border:#1f2937; --text:#f1f5f9;
      --muted:#94a3b8; --primary:#d9822b; --blue:#3b82f6; --green:#10b981; --amber:#f59e0b; --paid:#ec4899; --red:#ef4444;
    }
    * { box-sizing:border-box; }
    body { margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif; background:radial-gradient(circle at top right, #1c1917 0%, var(--bg) 50%); color:var(--text); min-height:100vh; }
    a { color:#93c5fd; text-decoration:none; }
    .top {
      display:flex; justify-content:space-between; align-items:center; gap:14px; flex-wrap:wrap;
      padding:14px 28px; border-bottom:1px solid var(--border); background:rgba(11,18,32,.92); backdrop-filter:blur(10px);
      position:sticky; top:0; z-index:20;
    }
    .top-brand { display:flex; align-items:center; gap:10px; }
    .top-links { display:flex; align-items:center; gap:10px; flex-wrap:wrap; }
    .pill-link {
      display:inline-flex; align-items:center; gap:6px; padding:7px 13px; border-radius:9px;
      border:1px solid var(--border); background:#131c2e; color:#e2e8f0; font-size:13px; font-weight:600;
    }
    .pill-link:hover { border-color:var(--primary); color:#fff; }
    .wrap { max-width:1240px; margin:22px auto; padding:0 20px 72px; }
    .tabs { display:flex; gap:8px; flex-wrap:wrap; margin-bottom:20px; }
    .tab {
      background:var(--panel); color:var(--muted); border:1px solid var(--border);
      padding:10px 18px; border-radius:10px; cursor:pointer; font-size:14px; font-weight:600;
    }
    .tab.active { background:linear-gradient(135deg, #d9822b, #b45309); color:#fff; border-color:transparent; }
    .grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(240px,1fr)); gap:16px; margin-bottom:18px; }
    .grid-2 { display:grid; grid-template-columns:repeat(auto-fit,minmax(420px,1fr)); gap:18px; }
    .card { background:var(--panel); border:1px solid var(--border); border-radius:14px; padding:20px; margin-bottom:18px; box-shadow:0 10px 28px rgba(0,0,0,.22); }
    .card h3 { margin:0 0 8px; font-size:17px; display:flex; align-items:center; gap:8px; flex-wrap:wrap; }
    .kpi { font-size:26px; font-weight:800; color:#f59e0b; margin:6px 0; }
    .muted { color:var(--muted); font-size:13px; line-height:1.55; }
    .field { margin-bottom:12px; }
    .field label { display:block; font-size:12.5px; color:#cbd5e1; margin-bottom:5px; }
    .input, select, textarea {
      width:100%; padding:10px 12px; border-radius:8px; border:1px solid var(--border);
      background:#0b1220; color:var(--text); font-size:13.5px; font-family:inherit; outline:none;
    }
    textarea { min-height:84px; resize:vertical; font-family:ui-monospace,Consolas,monospace; font-size:12px; }
    .input:focus, select:focus, textarea:focus { border-color:var(--primary); }
    .row { display:flex; gap:10px; align-items:center; flex-wrap:wrap; }
    .btn {
      padding:9px 16px; border-radius:9px; border:none; background:linear-gradient(135deg,#d9822b,#b45309);
      color:#fff; font-weight:600; font-size:13.5px; cursor:pointer; white-space:nowrap;
    }
    .btn.blue { background:linear-gradient(135deg,#3b82f6,#4f46e5); }
    .btn.secondary { background:#1e293b; border:1px solid var(--border); color:#e2e8f0; }
    .btn.sm { padding:6px 12px; font-size:12.5px; }
    .btn:disabled { opacity:.55; cursor:not-allowed; }
    .badge {
      display:inline-flex; align-items:center; gap:4px; padding:3px 9px; border-radius:999px;
      font-size:11.5px; font-weight:600; background:rgba(148,163,184,.14); color:#cbd5e1; border:1px solid rgba(148,163,184,.28);
    }
    .badge.ok { background:rgba(16,185,129,.15); color:#6ee7b7; border-color:rgba(16,185,129,.35); }
    .badge.warn { background:rgba(245,158,11,.15); color:#fcd34d; border-color:rgba(245,158,11,.35); }
    .badge.paid { background:rgba(236,72,153,.15); color:#f9a8d4; border-color:rgba(236,72,153,.35); }
    .msg { margin-top:10px; padding:9px 12px; border-radius:9px; font-size:13px; display:none; }
    .msg.show { display:block; }
    .msg.ok { background:rgba(16,185,129,.15); border:1px solid rgba(16,185,129,.35); color:#6ee7b7; }
    .msg.err { background:rgba(239,68,68,.15); border:1px solid rgba(239,68,68,.35); color:#fca5a5; }
    table { width:100%; border-collapse:collapse; font-size:13px; }
    th, td { text-align:left; padding:10px 8px; border-bottom:1px solid var(--border); vertical-align:middle; }
    th { color:var(--muted); font-weight:600; }
    .hidden { display:none !important; }
    .code-copy {
      display:flex; align-items:center; justify-content:space-between; gap:8px;
      background:#0b1220; border:1px solid var(--border); border-radius:9px; padding:8px 12px;
      font-family:ui-monospace,Consolas,monospace; font-size:12px; color:#93c5fd; word-break:break-all;
    }
    .seg { display:inline-flex; border:1px solid var(--border); border-radius:8px; overflow:hidden; background:#0b1220; }
    .seg button {
      border:none; background:transparent; color:var(--muted); padding:6px 10px; font-size:12px; font-weight:600; cursor:pointer;
    }
    .seg button.active[data-t="free_forever"] { background:rgba(16,185,129,.22); color:#6ee7b7; }
    .seg button.active[data-t="trial_then_paid"] { background:rgba(245,158,11,.24); color:#fcd34d; }
    .seg button.active[data-t="paid_only"] { background:rgba(236,72,153,.24); color:#f9a8d4; }
    .rule-row.dirty { background:rgba(217,130,43,.09); }
    .guide-box {
      margin-top:12px; padding:12px 14px; border-radius:10px; background:#0b1220;
      border:1px dashed #334155; font-size:12.5px; color:#cbd5e1; line-height:1.65;
    }
    .pay-card { background:var(--card); border:1px solid var(--border); border-radius:12px; padding:16px; }
    @media (max-width:640px) { .grid-2 { grid-template-columns:1fr; } }
  </style>
</head>
<body>
  <header class="top">
    <div class="top-brand">
      <strong>🐾 花花工具箱 · 美服建站管理后台</strong>
      <span class="badge ok">管理员：__ADMIN_NAME__</span>
    </div>
    <div class="top-links">
      <a class="pill-link" style="border-color:#d9822b;background:rgba(217,130,43,.18);color:#fde68a" href="/admin/">🚀 进入站长全能总控台 /admin/</a>
      <a class="pill-link" href="/website/">返回官网 /website/</a>
      <a class="pill-link" href="/">云端工作台</a>
      <a class="pill-link" href="/portal">返回前台门户</a>
    </div>
  </header>

  <main class="wrap">
    <div class="tabs" id="adminTabs">
      <button class="tab active" data-tab="overview" onclick="switchAdminTab('overview')">1. 概览与站点</button>
      <button class="tab" data-tab="entitlements" onclick="switchAdminTab('entitlements')">2. 工具付费策略与独立下载</button>
      <button class="tab" data-tab="payments" onclick="switchAdminTab('payments')">3. 五大付费渠道配置</button>
      <button class="tab" data-tab="oauth" onclick="switchAdminTab('oauth')">4. 微信扫码 &amp; Google 登录</button>
      <button class="tab" data-tab="billing" onclick="switchAdminTab('billing')">5. 会员套餐与充值赠金</button>
    </div>

    <!-- TAB 1: Overview & Site Config & Users -->
    <section id="pane-overview">
      <div class="grid" id="kpiGrid"></div>

      <div class="card">
        <h3>美服建站配置</h3>
        <div class="grid">
          <div class="field"><label>站点名称</label><input class="input" id="cfgName" /></div>
          <div class="field"><label>节点标签</label><input class="input" id="cfgRegion" /></div>
          <div class="field"><label>Windows 安装包地址</label><input class="input" id="cfgWinUrl" /></div>
          <div class="field"><label>公告内容</label><input class="input" id="cfgAnn" /></div>
        </div>
        <div class="row" style="margin-bottom:14px">
          <label><input type="checkbox" id="cfgAllowReg" /> 允许新用户开放自由注册（含 Google 一键注册）</label>
          <label><input type="checkbox" id="cfgRequireWxBind" /> 微信首次扫码强制绑定手机号</label>
        </div>
        <button class="btn" onclick="saveSiteConfig()">保存站点配置</button>
        <span id="cfgSaveMsg" class="muted" style="margin-left:12px"></span>
      </div>

      <div class="card">
        <h3>注册用户与第三方登录绑定列表</h3>
        <div style="overflow-x:auto">
          <table>
            <thead><tr><th>用户ID</th><th>用户名</th><th>手机号 / 邮箱</th><th>角色</th><th>微信 / Google 绑定</th><th>注册方式</th></tr></thead>
            <tbody id="userRows"></tbody>
          </table>
        </div>
      </div>

      <div class="card">
        <h3>数据库连接与第三方集成状态</h3>
        <pre id="infraStatus" style="background:#0b1220;padding:12px;border-radius:10px;overflow:auto;font-size:12px;color:#cbd5e1">加载中...</pre>
      </div>
    </section>

    <!-- TAB 2: 45-Tool Paid Tier & Standalone Download Matrix -->
    <section id="pane-entitlements" class="hidden">
      <div class="card">
        <div class="row" style="justify-content:space-between;margin-bottom:10px">
          <div>
            <h3>⚙ 工具付费策略与独立下载矩阵（后端权威控制）</h3>
            <div class="muted">仅管理员可在后端修改；保存后立即持久化到服务端并实时同步到 <code>/website/</code> 官网、独立下载中心与客户端 402 鉴权网关。</div>
          </div>
          <div class="row">
            <button class="btn secondary sm" onclick="resetEntitlementDefaults()">重置官方默认</button>
            <button class="btn" id="entSaveBtn" onclick="saveEntitlementChanges()">保存变更并同步官网</button>
          </div>
        </div>
        <div class="row" id="entSummaryBadges" style="margin-bottom:14px"></div>
        <div class="row" style="margin-bottom:14px">
          <input class="input" id="entSearch" style="max-width:260px" placeholder="搜索工具名称或 featureId…" oninput="renderEntitlementTable()" />
          <select id="entGroupFilter" style="max-width:190px" onchange="renderEntitlementTable()">
            <option value="all">全部分组</option>
          </select>
          <select id="entTierFilter" style="max-width:170px" onchange="renderEntitlementTable()">
            <option value="all">全部收费档位</option>
            <option value="free_forever">仅永久免费</option>
            <option value="trial_then_paid">仅试后付费</option>
            <option value="paid_only">仅付费专享</option>
            <option value="standalone">仅已上架独立下载</option>
          </select>
          <button class="btn secondary sm" onclick="batchSetEntTier('free_forever')">筛选结果批设免费</button>
          <button class="btn secondary sm" onclick="batchSetEntTier('trial_then_paid')">批设试后付费</button>
          <button class="btn secondary sm" onclick="batchSetEntTier('paid_only')">批设付费专享</button>
        </div>
        <div class="msg" id="entMsg"></div>
        <div style="overflow-x:auto;max-height:620px;overflow-y:auto;border:1px solid var(--border);border-radius:10px">
          <table>
            <thead style="position:sticky;top:0;background:#0b1220;z-index:2">
              <tr><th>工具名称 / ID</th><th>分组</th><th>收费档位（后端权威）</th><th>独立下载</th><th>云端防破解</th></tr>
            </thead>
            <tbody id="entTableBody"><tr><td colspan="5" class="muted">加载 45 项策略中…</td></tr></tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- TAB 3: Five Payment Channels Configuration -->
    <section id="pane-payments" class="hidden">
      <div class="card">
        <div class="row" style="justify-content:space-between">
          <div>
            <h3>💳 五大付费渠道配置（AES-256-GCM 加密存储 · 仅后端可见）</h3>
            <div class="muted">配置微信支付 Native V3、支付宝、易支付、虎皮椒或支付FM 的商户密钥并勾选启用后，官网 <code>/website/</code> 与客户端收银台自动开放对应渠道出码。</div>
          </div>
          <label class="badge warn" style="cursor:pointer;padding:6px 12px">
            <input type="checkbox" id="paySandboxToggle" onchange="togglePaySandbox(this.checked)" />
            允许服务端沙盒测试支付（生产请关闭）
          </label>
        </div>
        <div style="margin-top:12px">
          <div class="muted" style="margin-bottom:4px">异步回调地址模板（复制到各支付商户后台）：</div>
          <div class="code-copy"><span id="payNotifyBase">加载中…</span><button class="btn secondary sm" onclick="copyTextById('payNotifyBase')">复制前缀</button></div>
        </div>
        <div class="msg" id="payAdminMsg"></div>
      </div>

      <div class="grid-2" id="payProvidersGrid"></div>

      <div class="card" style="margin-top:18px">
        <div class="row" style="justify-content:space-between">
          <h3>最近支付回调验签审计日志</h3>
          <button class="btn secondary sm" onclick="loadPaymentNotifications()">刷新审计日志</button>
        </div>
        <div style="overflow-x:auto">
          <table>
            <thead><tr><th>时间</th><th>渠道</th><th>商户订单号</th><th>金额</th><th>状态</th><th>备注</th></tr></thead>
            <tbody id="payNotifBody"><tr><td colspan="6" class="muted">加载中…</td></tr></tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- TAB 4: WeChat QR & Google Email One-Click OAuth Config -->
    <section id="pane-oauth" class="hidden">
      <div class="grid-2">
        <!-- WeChat Open Platform -->
        <div class="card">
          <h3>💬 微信开放平台扫码登录 <span class="badge" id="wxStatusBadge">检测中</span></h3>
          <p class="muted">使用微信开放平台（网站应用）<code>snsapi_login</code> 真实扫码登录；密钥采用主密钥 AES-256-GCM 加密保存，保存后 <code>/website/</code> 官网立即生效无需重启。</p>

          <div class="field">
            <label><input type="checkbox" id="oauthWxEnabled" /> 启用微信开放平台扫码登录</label>
          </div>
          <div class="field">
            <label>微信开放平台 AppID（网站应用）</label>
            <input class="input" id="oauthWxAppId" placeholder="例如 wx1234567890abcdef" />
          </div>
          <div class="field">
            <label>微信开放平台 AppSecret <span class="muted" id="oauthWxSecHint"></span></label>
            <input class="input" id="oauthWxSecret" type="password" placeholder="留空表示保留已保存密钥，输入新值将加密更新" autocomplete="new-password" />
          </div>
          <div class="field">
            <label>自定义授权回调地址 Redirect URI（留空自动使用下方默认地址）</label>
            <input class="input" id="oauthWxRedirect" placeholder="留空则自动派生当前域名回调地址" />
          </div>
          <div class="field">
            <label>当前生效回调地址（请配置到微信开放平台）：</label>
            <div class="code-copy"><span id="oauthWxEffUri">-</span><button class="btn secondary sm" onclick="copyTextById('oauthWxEffUri')">复制</button></div>
          </div>
          <div class="field">
            <label><input type="checkbox" id="oauthWxDevMock" /> 开启测试环境模拟扫码（仅无 AppID 联调时临时启用，生产务必关闭）</label>
          </div>
          <button class="btn" onclick="saveOAuthConfig('wechat')">AES-256-GCM 加密保存微信登录配置</button>
          <div class="msg" id="wxOAuthMsg"></div>

          <div class="guide-box">
            <b>微信开放平台对接清单：</b><br/>
            1. 登录 <code>open.weixin.qq.com</code> → 管理中心 → 网站应用 → 创建并通过审核；<br/>
            2. 将「授权回调域」设置为您的站点域名（如 <code>huahua-toolbox.duckdns.org</code>，不带 https://）；<br/>
            3. 复制网站应用的 <code>AppID</code> 与 <code>AppSecret</code> 填入上方并保存，官网扫码弹窗即刻切换为真实微信二维码。
          </div>
        </div>

        <!-- Google Email One-Click Login -->
        <div class="card">
          <h3>📧 Google 邮箱一键登录 <span class="badge" id="ggStatusBadge">检测中</span></h3>
          <p class="muted">支持标准 Google OAuth 2.0 弹窗/跳转登录 + Google Identity Services 一键登录（One-Tap），自动校验 Verified Email 并同步花花统一账号与 100 体验积分。</p>

          <div class="field">
            <label><input type="checkbox" id="oauthGgEnabled" /> 启用 Google 邮箱一键登录</label>
          </div>
          <div class="field">
            <label>Google OAuth 2.0 Client ID</label>
            <input class="input" id="oauthGgClientId" placeholder="例如 1234567890-xxxx.apps.googleusercontent.com" />
          </div>
          <div class="field">
            <label>Google OAuth 2.0 Client Secret <span class="muted" id="oauthGgSecHint"></span></label>
            <input class="input" id="oauthGgSecret" type="password" placeholder="留空表示保留已保存密钥，输入新值将加密更新" autocomplete="new-password" />
          </div>
          <div class="field">
            <label>自定义授权重定向 URI（留空自动使用下方默认地址）</label>
            <input class="input" id="oauthGgRedirect" placeholder="留空则自动派生当前域名回调地址" />
          </div>
          <div class="field">
            <label>已获授权的重定向 URI（复制到 Google Cloud Console）：</label>
            <div class="code-copy"><span id="oauthGgEffUri">-</span><button class="btn secondary sm" onclick="copyTextById('oauthGgEffUri')">复制</button></div>
          </div>
          <div class="field">
            <label>已获授权的 JavaScript 来源（用于 Google 一键登录 One-Tap）：</label>
            <div class="code-copy"><span id="oauthGgJsOrigin">-</span><button class="btn secondary sm" onclick="copyTextById('oauthGgJsOrigin')">复制</button></div>
          </div>
          <button class="btn blue" onclick="saveOAuthConfig('google')">AES-256-GCM 加密保存 Google 登录配置</button>
          <div class="msg" id="ggOAuthMsg"></div>

          <div class="guide-box">
            <b>Google Cloud Console 配置清单：</b><br/>
            1. 打开 <code>console.cloud.google.com/apis/credentials</code> → 创建凭据 → OAuth 客户端 ID → <b>Web 应用</b>；<br/>
            2. 在「已获授权的 JavaScript 来源」添加上方 JS 来源（如 <code>https://huahua-toolbox.duckdns.org</code>）；<br/>
            3. 在「已获授权的重定向 URI」添加上方回调地址（<code>.../api/v1/portal/auth/google/callback</code>）；<br/>
            4. 复制 <code>Client ID</code> 与 <code>Client Secret</code> 填入上方保存，官网登录弹窗即可一键使用 Google 邮箱登录。
          </div>
        </div>
      </div>
    </section>

    <!-- TAB 5: Membership Pricing, Recharge Packs, Bonus Amount & Direct Admin Grant -->
    <section id="pane-billing" class="hidden">
      <div class="card">
        <div class="row" style="justify-content:space-between;margin-bottom:10px">
          <div>
            <h3>💰 会员套餐、充值档位与赠送金额配置（网页 + App 实时同步）</h3>
            <div class="muted">在此修改任何套餐价格、基础积分、赠送积分或「赠送金额（元）」并保存后，官网 <code>/website/</code> 与 Windows 桌面端收银台立即同步最新价格与赠金，用户支付成功自动记入 Web + App 同一份账单。</div>
          </div>
          <div class="row">
            <button class="btn secondary sm" onclick="resetBillingCatalog()">恢复官方默认</button>
            <button class="btn" id="billingSaveBtn" onclick="saveBillingCatalog()">保存全部定价与赠金</button>
          </div>
        </div>
        <div class="grid" style="margin-top:14px">
          <div class="field">
            <label>新用户注册自动赠送积分</label>
            <input class="input" id="catWelcomePts" type="number" min="0" step="10" value="100" />
          </div>
          <div class="field">
            <label>新用户注册自动赠送金额（元）</label>
            <input class="input" id="catWelcomeBonusYuan" type="number" min="0" step="1" value="0" />
          </div>
        </div>
        <div class="msg" id="billingCatalogMsg"></div>
        <div style="overflow-x:auto;border:1px solid var(--border);border-radius:10px;margin-top:12px">
          <table>
            <thead style="background:#0b1220">
              <tr>
                <th>商品 ID / 类型</th>
                <th>商品名称</th>
                <th style="width:110px">实付金额(元)</th>
                <th style="width:105px">基础积分</th>
                <th style="width:105px">赠送积分</th>
                <th style="width:110px">赠送金额(元)</th>
                <th style="width:130px">展示角标</th>
                <th style="width:72px">上架</th>
              </tr>
            </thead>
            <tbody id="billingProductsBody"><tr><td colspan="8" class="muted">加载中…</td></tr></tbody>
          </table>
        </div>
      </div>

      <div class="card">
        <h3>🎁 管理员手动发放积分 / 赠送金额（实时写入同一份账单）</h3>
        <p class="muted">支持为指定会员直接充入永久积分与赠送金额，操作结果会立刻同步到该用户的网页端与桌面 App 账户余额与统一账单流水中。</p>
        <div class="grid">
          <div class="field">
            <label>选择目标用户（或填写下方 ID/用户名）</label>
            <select id="grantUserSelect" onchange="if(this.value) document.getElementById('grantUserTarget').value=this.value">
              <option value="">— 从已注册用户选择 —</option>
            </select>
          </div>
          <div class="field">
            <label>目标用户 ID 或用户名</label>
            <input class="input" id="grantUserTarget" placeholder="例如 usr_xxx 或用户名" />
          </div>
          <div class="field">
            <label>发放永久积分</label>
            <input class="input" id="grantPointsInput" type="number" min="0" step="10" value="100" />
          </div>
          <div class="field">
            <label>发放赠送金额（元）</label>
            <input class="input" id="grantBonusYuanInput" type="number" min="0" step="1" value="10" />
          </div>
        </div>
        <div class="field">
          <label>账单备注（将显示在用户的 Web+App 统一账单流水中）</label>
          <input class="input" id="grantNoteInput" placeholder="例如：开业大促补贴 / 合作剧组赠金" />
        </div>
        <button class="btn blue" id="grantSubmitBtn" onclick="submitAdminGrant()">立即发放并计入统一账单</button>
        <div class="msg" id="grantMsg"></div>
      </div>
    </section>
  </main>

  <script>
    const token = localStorage.getItem('huahua_portal_token') || localStorage.getItem('hh-auth-token') || new URLSearchParams(location.search).get('token') || '';
    const entState = { rules: [], draft: {}, loaded: false };
    const payState = { providers: [], loaded: false };
    const oauthState = { loaded: false };
    const billingState = { products: [], loaded: false, users: [] };

    function escHtml(v) {
      return String(v == null ? '' : v)
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
    }

    function showAdminMsg(id, type, text) {
      const el = document.getElementById(id);
      if (!el) return;
      el.className = 'msg show ' + type;
      el.textContent = text;
    }

    function copyTextById(id) {
      const el = document.getElementById(id);
      if (!el) return;
      const txt = el.textContent.trim();
      if (!txt || txt === '-') return;
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(txt).then(() => alert('已复制：' + txt)).catch(() => prompt('请手动复制：', txt));
      } else {
        prompt('请手动复制：', txt);
      }
    }

    async function adminApi(path, opts = {}) {
      const headers = Object.assign({ 'Content-Type': 'application/json' }, opts.headers || {});
      if (token) headers['Authorization'] = 'Bearer ' + token;
      const res = await fetch(path, Object.assign({ credentials: 'same-origin' }, opts, { headers }));
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
      return data;
    }

    function switchAdminTab(tab) {
      document.querySelectorAll('#adminTabs .tab').forEach(b => b.classList.toggle('active', b.dataset.tab === tab));
      ['overview', 'entitlements', 'payments', 'oauth', 'billing'].forEach(p => {
        document.getElementById('pane-' + p).classList.toggle('hidden', p !== tab);
      });
      if (tab === 'entitlements' && !entState.loaded) loadEntitlements();
      if (tab === 'payments' && !payState.loaded) { loadPaymentProviders(); loadPaymentNotifications(); }
      if (tab === 'oauth' && !oauthState.loaded) loadOAuthConfig();
      if (tab === 'billing' && !billingState.loaded) loadBillingCatalog();
    }

    async function loadOverview() {
      const d = await adminApi('/api/v1/portal/admin/overview');
      const st = d.database.stats || {};
      const integ = d.integrations || {};
      document.getElementById('kpiGrid').innerHTML = [
        ['数据库引擎', String(st.activeDriver || '') + (st.fallbackActive ? ' (降级)' : '')],
        ['注册用户数', d.totalUsers],
        ['第三方登录绑定', st.oauthBindingsCount || 0],
        ['支付渠道已启用', (d.paymentProviders || []).filter(p => p.configured && p.enabled).length + ' / 5'],
        ['微信 / Google 登录', (integ.wechatEnabled ? '微信✓' : '微信待配') + ' · ' + (integ.googleEnabled ? 'Google✓' : 'Google待配')]
      ].map(([k,v]) => '<div class="card" style="margin-bottom:0"><div class="muted">' + escHtml(k) + '</div><div class="kpi" style="font-size:21px">' + escHtml(v) + '</div></div>').join('');
      document.getElementById('infraStatus').textContent = JSON.stringify({ database: d.database, integrations: d.integrations, licensing: d.licensingSummary }, null, 2);
      if (d.siteConfig) {
        document.getElementById('cfgName').value = d.siteConfig.siteName || '';
        document.getElementById('cfgRegion').value = d.siteConfig.regionTag || '';
        document.getElementById('cfgWinUrl').value = d.siteConfig.downloadWinUrl || '';
        document.getElementById('cfgAnn').value = d.siteConfig.announcement || '';
        document.getElementById('cfgAllowReg').checked = !!d.siteConfig.allowFreeRegister;
        document.getElementById('cfgRequireWxBind').checked = !!d.siteConfig.requireWeChatPhoneBind;
      }
      billingState.users = Array.isArray(d.users) ? d.users : [];
      const grantSel = document.getElementById('grantUserSelect');
      if (grantSel) {
        grantSel.innerHTML = '<option value="">— 从已注册用户选择 —</option>' + billingState.users.map(u =>
          '<option value="' + escHtml(u.id) + '">' + escHtml(u.displayName || u.username) + ' (' + escHtml(u.username) + ' · ' + escHtml(u.id) + ')</option>'
        ).join('');
      }
      document.getElementById('userRows').innerHTML = (d.users || []).map(u => {
        const contact = [u.phoneMasked, u.email].filter(Boolean).join(' / ') || '-';
        const wxStr = u.wechatBound ? ('微信: ' + escHtml(u.wechatNickname || '已绑')) : '微信: 未绑';
        const ggStr = u.googleBound ? ('Google: ' + escHtml(u.googleEmail || u.email || '已绑')) : 'Google: 未绑';
        return '<tr><td><code>' + escHtml(u.id) + '</code></td><td><b>' + escHtml(u.username) + '</b></td><td>' + escHtml(contact) + '</td><td>' + escHtml(u.role) + '</td><td>' + wxStr + ' · ' + ggStr + '</td><td>' + escHtml(u.registeredVia) + '</td></tr>';
      }).join('') || '<tr><td colspan="6" class="muted">暂无注册用户</td></tr>';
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
            allowFreeRegister: document.getElementById('cfgAllowReg').checked,
            requireWeChatPhoneBind: document.getElementById('cfgRequireWxBind').checked
          })
        });
        msg.textContent = '配置已保存！';
      } catch (e) { msg.textContent = '保存失败：' + e.message; }
    }

    /* ─── Tab 2: 45-Tool Paid Feature Matrix ─── */
    async function loadEntitlements() {
      try {
        const d = await adminApi('/api/v1/admin/entitlement/rules');
        entState.rules = Array.isArray(d.rules) ? d.rules : [];
        entState.draft = {};
        const groups = new Set();
        entState.rules.forEach(r => {
          groups.add(r.group || '未分组');
          entState.draft[r.featureId] = {
            unlockTier: r.unlockTier,
            standaloneDownloadable: !!r.standaloneDownloadable,
            cloudCoreProtected: !!r.cloudCoreProtected
          };
        });
        const sel = document.getElementById('entGroupFilter');
        sel.innerHTML = '<option value="all">全部分组</option>' + [...groups].map(g => '<option value="' + escHtml(g) + '">' + escHtml(g) + '</option>').join('');
        entState.loaded = true;
        renderEntitlementTable();
      } catch (e) {
        showAdminMsg('entMsg', 'err', '加载 45 项策略失败：' + e.message);
      }
    }

    function getEntDirtyIds() {
      return entState.rules.filter(r => {
        const dr = entState.draft[r.featureId];
        return dr && (dr.unlockTier !== r.unlockTier || dr.standaloneDownloadable !== !!r.standaloneDownloadable || dr.cloudCoreProtected !== !!r.cloudCoreProtected);
      }).map(r => r.featureId);
    }

    function getFilteredEntRules() {
      const q = (document.getElementById('entSearch').value || '').trim().toLowerCase();
      const grp = document.getElementById('entGroupFilter').value;
      const tier = document.getElementById('entTierFilter').value;
      return entState.rules.filter(r => {
        const dr = entState.draft[r.featureId];
        if (grp !== 'all' && (r.group || '未分组') !== grp) return false;
        if (tier === 'standalone' && !dr.standaloneDownloadable) return false;
        if (tier !== 'all' && tier !== 'standalone' && dr.unlockTier !== tier) return false;
        if (q && !(r.name + ' ' + r.featureId + ' ' + (r.group || '')).toLowerCase().includes(q)) return false;
        return true;
      });
    }

    function renderEntitlementTable() {
      const vals = Object.values(entState.draft);
      const freeN = vals.filter(v => v.unlockTier === 'free_forever').length;
      const trialN = vals.filter(v => v.unlockTier === 'trial_then_paid').length;
      const paidN = vals.filter(v => v.unlockTier === 'paid_only').length;
      const saN = vals.filter(v => v.standaloneDownloadable).length;
      const dirtyN = getEntDirtyIds().length;
      document.getElementById('entSummaryBadges').innerHTML =
        '<span class="badge">全部 ' + vals.length + ' 项</span>' +
        '<span class="badge ok">永久免费 ' + freeN + '</span>' +
        '<span class="badge warn">试后付费 ' + trialN + '</span>' +
        '<span class="badge paid">付费专享 ' + paidN + '</span>' +
        '<span class="badge">独立下载 ' + saN + '</span>' +
        (dirtyN ? '<span class="badge warn">未保存修改 ' + dirtyN + ' 项</span>' : '');

      const list = getFilteredEntRules();
      const dirtySet = new Set(getEntDirtyIds());
      document.getElementById('entTableBody').innerHTML = list.map(r => {
        const dr = entState.draft[r.featureId];
        const fid = escHtml(r.featureId);
        return '<tr class="rule-row' + (dirtySet.has(r.featureId) ? ' dirty' : '') + '">' +
          '<td><b>' + escHtml(r.name) + '</b><div class="muted" style="font-size:11.5px"><code>' + fid + '</code></div></td>' +
          '<td><span class="muted">' + escHtml(r.group || '-') + '</span></td>' +
          '<td><div class="seg">' +
            '<button type="button" data-t="free_forever" class="' + (dr.unlockTier === 'free_forever' ? 'active' : '') + '" onclick="setEntField(\'' + fid + '\',\'unlockTier\',\'free_forever\')">永久免费</button>' +
            '<button type="button" data-t="trial_then_paid" class="' + (dr.unlockTier === 'trial_then_paid' ? 'active' : '') + '" onclick="setEntField(\'' + fid + '\',\'unlockTier\',\'trial_then_paid\')">试后付费</button>' +
            '<button type="button" data-t="paid_only" class="' + (dr.unlockTier === 'paid_only' ? 'active' : '') + '" onclick="setEntField(\'' + fid + '\',\'unlockTier\',\'paid_only\')">付费专享</button>' +
          '</div></td>' +
          '<td><label style="cursor:pointer"><input type="checkbox" ' + (dr.standaloneDownloadable ? 'checked' : '') + ' onchange="setEntField(\'' + fid + '\',\'standaloneDownloadable\',this.checked)" /> 上架独立下载</label></td>' +
          '<td><label style="cursor:pointer"><input type="checkbox" ' + (dr.cloudCoreProtected ? 'checked' : '') + ' onchange="setEntField(\'' + fid + '\',\'cloudCoreProtected\',this.checked)" /> 云端保护</label></td>' +
        '</tr>';
      }).join('') || '<tr><td colspan="5" class="muted">没有匹配的工具</td></tr>';
    }

    function setEntField(fid, key, val) {
      if (!entState.draft[fid]) return;
      entState.draft[fid][key] = val;
      renderEntitlementTable();
    }

    function batchSetEntTier(tier) {
      getFilteredEntRules().forEach(r => { entState.draft[r.featureId].unlockTier = tier; });
      renderEntitlementTable();
    }

    async function saveEntitlementChanges() {
      const dirty = getEntDirtyIds();
      if (!dirty.length) { showAdminMsg('entMsg', 'ok', '当前没有未保存的策略变更'); return; }
      const btn = document.getElementById('entSaveBtn');
      btn.disabled = true;
      try {
        const rules = dirty.map(fid => ({
          featureId: fid,
          unlockTier: entState.draft[fid].unlockTier,
          standaloneDownloadable: entState.draft[fid].standaloneDownloadable,
          cloudCoreProtected: entState.draft[fid].cloudCoreProtected
        }));
        await adminApi('/api/v1/admin/entitlement/rules/batch', { method: 'POST', body: JSON.stringify({ rules }) });
        await loadEntitlements();
        showAdminMsg('entMsg', 'ok', '已成功写入服务端并同步 ' + rules.length + ' 项工具付费/独立下载策略！刷新官网 /website/ 即可看到最新配置。');
      } catch (e) {
        showAdminMsg('entMsg', 'err', '保存失败：' + e.message);
      } finally {
        btn.disabled = false;
      }
    }

    async function resetEntitlementDefaults() {
      if (!confirm('确认将全部 ' + entState.rules.length + ' 项功能重置为官方默认收费档位与独立下载策略吗？')) return;
      try {
        await adminApi('/api/v1/admin/entitlement/rules', { method: 'POST', body: JSON.stringify({ resetDefaults: true }) });
        await loadEntitlements();
        showAdminMsg('entMsg', 'ok', '已重置全部 ' + entState.rules.length + ' 项功能为官方默认策略。');
      } catch (e) { showAdminMsg('entMsg', 'err', '重置失败：' + e.message); }
    }

    /* ─── Tab 3: Five Payment Channels ─── */
    async function loadPaymentProviders() {
      try {
        const d = await adminApi('/api/v1/admin/payment/providers');
        payState.providers = Array.isArray(d.providers) ? d.providers : [];
        payState.loaded = true;
        document.getElementById('payNotifyBase').textContent = (d.notifyBaseUrl || (location.origin + '/api/v1/payment/notify/')) + '{provider}';
        document.getElementById('paySandboxToggle').checked = !!d.sandboxEnabled;
        renderPaymentProviders();
      } catch (e) {
        showAdminMsg('payAdminMsg', 'err', '加载支付渠道失败：' + e.message);
      }
    }

    function renderPaymentProviders() {
      const grid = document.getElementById('payProvidersGrid');
      grid.innerHTML = payState.providers.map(p => {
        const pid = escHtml(p.id);
        const statusBadge = (p.configured && p.enabled)
          ? '<span class="badge ok">已启用 · v' + escHtml(p.version || 1) + '</span>'
          : (p.configured ? '<span class="badge warn">已配置 · 未启用</span>' : '<span class="badge">待配置密钥</span>');
        const fieldsHtml = (p.fields || []).map(f => {
          const fk = escHtml(f.key);
          const inputId = 'pf_' + pid + '_' + fk;
          const hasSec = !!(p.hasSecrets && p.hasSecrets[f.key]);
          const maskedVal = (p.maskedValues && p.maskedValues[f.key]) || '';
          const isPem = /pem|cert|private|public/i.test(f.key);
          const hint = f.secret && hasSec ? (' <span class="badge ok">已保存 ' + escHtml(maskedVal) + '</span>') : '';
          const reqMark = f.required ? ' <span style="color:#f87171">*</span>' : '';
          const ph = f.secret && hasSec ? '留空将保留已加密存储的密钥' : (f.placeholder || f.default || '');
          const curVal = f.secret ? '' : (maskedVal || f.default || '');
          const ctrl = isPem
            ? '<textarea id="' + inputId + '" data-pf-key="' + fk + '" data-secret="' + (f.secret ? '1' : '0') + '" data-has-sec="' + (hasSec ? '1' : '0') + '" placeholder="' + escHtml(ph) + '">' + escHtml(curVal) + '</textarea>'
            : '<input class="input" id="' + inputId + '" type="' + (f.secret ? 'password' : 'text') + '" autocomplete="new-password" data-pf-key="' + fk + '" data-secret="' + (f.secret ? '1' : '0') + '" data-has-sec="' + (hasSec ? '1' : '0') + '" value="' + escHtml(curVal) + '" placeholder="' + escHtml(ph) + '" />';
          return '<div class="field"><label>' + escHtml(f.label) + reqMark + hint + '</label>' + ctrl + '</div>';
        }).join('');
        return '<div class="pay-card" id="payCard_' + pid + '">' +
          '<div class="row" style="justify-content:space-between;margin-bottom:10px"><div><b>' + escHtml(p.name) + '</b> <span class="badge">' + escHtml(p.badge || p.id) + '</span></div>' + statusBadge + '</div>' +
          '<div class="muted" style="margin-bottom:10px;font-size:12px">回调地址：<code>' + escHtml(location.origin + '/api/v1/payment/notify/' + p.id) + '</code></div>' +
          fieldsHtml +
          '<div class="row" style="justify-content:space-between;margin-top:12px">' +
            '<label style="cursor:pointer"><input type="checkbox" id="payEn_' + pid + '" ' + (p.enabled ? 'checked' : '') + ' /> 启用该支付渠道</label>' +
            '<button class="btn sm" onclick="savePaymentProvider(\'' + pid + '\')">AES-256-GCM 加密保存</button>' +
          '</div>' +
          '<div class="msg" id="payMsg_' + pid + '"></div>' +
        '</div>';
      }).join('');
    }

    async function savePaymentProvider(providerId) {
      const card = document.getElementById('payCard_' + providerId);
      if (!card) return;
      const cfg = {};
      card.querySelectorAll('[data-pf-key]').forEach(el => {
        const k = el.dataset.pfKey;
        const val = (el.value || '').trim();
        if (el.dataset.secret === '1' && val === '' && el.dataset.hasSec === '1') {
          cfg[k] = '__KEEP_EXISTING__';
        } else {
          cfg[k] = val;
        }
      });
      const enabled = !!document.getElementById('payEn_' + providerId).checked;
      try {
        await adminApi('/api/v1/admin/payment/providers/' + encodeURIComponent(providerId), {
          method: 'POST',
          body: JSON.stringify({ providerId, enabled, config: cfg })
        });
        await loadPaymentProviders();
        await loadOverview();
        showAdminMsg('payMsg_' + providerId, 'ok', '渠道密钥已通过 AES-256-GCM 加密保存并生效！');
      } catch (e) {
        showAdminMsg('payMsg_' + providerId, 'err', '保存失败：' + e.message);
      }
    }

    async function togglePaySandbox(enabled) {
      try {
        await adminApi('/api/v1/admin/payment/sandbox', { method: 'POST', body: JSON.stringify({ enabled }) });
        showAdminMsg('payAdminMsg', 'ok', enabled ? '已开启服务端沙盒测试支付（仅用于联调）' : '已关闭服务端沙盒支付（生产安全模式）');
      } catch (e) { showAdminMsg('payAdminMsg', 'err', e.message); }
    }

    async function loadPaymentNotifications() {
      try {
        const d = await adminApi('/api/v1/admin/payment/notifications');
        const list = Array.isArray(d.notifications) ? d.notifications : [];
        document.getElementById('payNotifBody').innerHTML = list.map(n =>
          '<tr><td>' + escHtml(n.createdAt || '-') + '</td><td>' + escHtml(n.providerId) + '</td><td><code>' + escHtml(n.merchantOrderNo || '-') + '</code></td><td>¥' + escHtml(((n.amountFen || 0) / 100).toFixed(2)) + '</td><td>' + escHtml(n.status) + '</td><td>' + escHtml(n.error || '-') + '</td></tr>'
        ).join('') || '<tr><td colspan="6" class="muted">暂无支付回调记录</td></tr>';
      } catch (e) {}
    }

    /* ─── Tab 4: WeChat & Google OAuth Config ─── */
    async function loadOAuthConfig() {
      try {
        const d = await adminApi('/api/v1/portal/admin/oauth-config');
        oauthState.loaded = true;
        const wx = d.wechat || {};
        document.getElementById('oauthWxEnabled').checked = !!wx.enabled;
        document.getElementById('oauthWxAppId').value = wx.appId || '';
        document.getElementById('oauthWxSecret').value = '';
        document.getElementById('oauthWxSecHint').textContent = wx.hasSecret ? ('（已加密保存：' + wx.secretMasked + '）') : '（未配置）';
        document.getElementById('oauthWxRedirect').value = wx.redirectUri || '';
        document.getElementById('oauthWxEffUri').textContent = wx.effectiveRedirectUri || '-';
        document.getElementById('oauthWxDevMock').checked = !!wx.devMock;
        const wxBadge = document.getElementById('wxStatusBadge');
        wxBadge.className = 'badge ' + (wx.officialReady ? 'ok' : 'warn');
        wxBadge.textContent = wx.officialReady ? '官方扫码已就绪' : (wx.devMock ? '测试模拟模式' : '待配置 AppID / Secret');

        const gg = d.google || {};
        document.getElementById('oauthGgEnabled').checked = !!gg.enabled;
        document.getElementById('oauthGgClientId').value = gg.clientId || '';
        document.getElementById('oauthGgSecret').value = '';
        document.getElementById('oauthGgSecHint').textContent = gg.hasSecret ? ('（已加密保存：' + gg.secretMasked + '）') : '（未配置）';
        document.getElementById('oauthGgRedirect').value = gg.redirectUri || '';
        document.getElementById('oauthGgEffUri').textContent = gg.effectiveRedirectUri || '-';
        document.getElementById('oauthGgJsOrigin').textContent = gg.jsOrigin || d.publicOrigin || location.origin;
        const ggBadge = document.getElementById('ggStatusBadge');
        ggBadge.className = 'badge ' + (gg.ready ? 'ok' : 'warn');
        ggBadge.textContent = gg.ready ? 'Google 一键登录已就绪' : '待配置 Client ID / Secret';
      } catch (e) {
        showAdminMsg('wxOAuthMsg', 'err', '加载登录配置失败：' + e.message);
      }
    }

    async function saveOAuthConfig(provider) {
      const payload = {};
      if (provider === 'wechat') {
        payload.wechat = {
          enabled: document.getElementById('oauthWxEnabled').checked,
          appId: document.getElementById('oauthWxAppId').value.trim(),
          appSecret: document.getElementById('oauthWxSecret').value.trim(),
          redirectUri: document.getElementById('oauthWxRedirect').value.trim(),
          devMock: document.getElementById('oauthWxDevMock').checked
        };
      } else {
        payload.google = {
          enabled: document.getElementById('oauthGgEnabled').checked,
          clientId: document.getElementById('oauthGgClientId').value.trim(),
          clientSecret: document.getElementById('oauthGgSecret').value.trim(),
          redirectUri: document.getElementById('oauthGgRedirect').value.trim()
        };
      }
      const msgId = provider === 'wechat' ? 'wxOAuthMsg' : 'ggOAuthMsg';
      try {
        await adminApi('/api/v1/portal/admin/oauth-config', { method: 'PUT', body: JSON.stringify(payload) });
        await loadOAuthConfig();
        await loadOverview();
        showAdminMsg(msgId, 'ok', (provider === 'wechat' ? '微信扫码登录' : 'Google 邮箱一键登录') + '配置已 AES-256-GCM 加密保存，官网 /website/ 已即时生效！');
      } catch (e) {
        showAdminMsg(msgId, 'err', '保存失败：' + e.message);
      }
    }

    /* ─── Tab 5: Membership Pricing, Bonus Amount & Admin Grant ─── */
    async function loadBillingCatalog() {
      try {
        const d = await adminApi('/api/v1/portal/admin/membership/catalog');
        billingState.products = Array.isArray(d.products) ? d.products : [];
        billingState.loaded = true;
        const st = d.settings || {};
        document.getElementById('catWelcomePts').value = st.welcomePoints != null ? st.welcomePoints : 100;
        document.getElementById('catWelcomeBonusYuan').value = ((st.welcomeBonusFen || 0) / 100).toFixed(2).replace(/\.00$/, '');
        renderBillingProducts();
      } catch (e) {
        showAdminMsg('billingCatalogMsg', 'err', '加载套餐与赠金配置失败：' + e.message);
      }
    }

    function renderBillingProducts() {
      const tb = document.getElementById('billingProductsBody');
      if (!tb) return;
      tb.innerHTML = billingState.products.map(p => {
        const pid = escHtml(p.id);
        const kindTag = (p.kind === 'membership' || p.kind === 'subscription') ? '<span class="badge warn">会员订阅</span>' : '<span class="badge ok">永久积分包</span>';
        const amtYuan = ((p.amountFen || 0) / 100).toFixed(2).replace(/\.00$/, '');
        const bonusYuan = ((p.bonusFen || 0) / 100).toFixed(2).replace(/\.00$/, '');
        return '<tr data-prod-id="' + pid + '">' +
          '<td><code>' + pid + '</code><div style="margin-top:4px">' + kindTag + '</div></td>' +
          '<td><input class="input" data-f="name" value="' + escHtml(p.name || '') + '" /></td>' +
          '<td><input class="input" data-f="amountYuan" type="number" min="0.01" step="1" value="' + escHtml(amtYuan) + '" /></td>' +
          '<td><input class="input" data-f="points" type="number" min="0" step="10" value="' + escHtml(p.points || 0) + '" /></td>' +
          '<td><input class="input" data-f="bonusPoints" type="number" min="0" step="10" value="' + escHtml(p.bonusPoints || 0) + '" /></td>' +
          '<td><input class="input" data-f="bonusYuan" type="number" min="0" step="1" value="' + escHtml(bonusYuan) + '" /></td>' +
          '<td><input class="input" data-f="badge" value="' + escHtml(p.badge || '') + '" placeholder="如：立赠 ¥18" /></td>' +
          '<td><input type="checkbox" data-f="enabled" ' + (p.enabled !== false ? 'checked' : '') + ' /></td>' +
        '</tr>';
      }).join('') || '<tr><td colspan="8" class="muted">暂无商品</td></tr>';
    }

    async function saveBillingCatalog() {
      const btn = document.getElementById('billingSaveBtn');
      btn.disabled = true;
      try {
        const rows = document.querySelectorAll('#billingProductsBody tr[data-prod-id]');
        const products = [];
        rows.forEach(tr => {
          const id = tr.dataset.prodId;
          const orig = billingState.products.find(x => x.id === id) || {};
          const getV = f => tr.querySelector('[data-f="' + f + '"]');
          const amountFen = Math.round(parseFloat(getV('amountYuan').value || '0') * 100);
          const bonusFen = Math.round(parseFloat(getV('bonusYuan').value || '0') * 100);
          products.push({
            id: id,
            name: (getV('name').value || '').trim() || orig.name,
            kind: orig.kind || 'points_pack',
            planId: orig.planId || '',
            amountFen: amountFen,
            points: Math.max(0, parseInt(getV('points').value || '0', 10) || 0),
            bonusPoints: Math.max(0, parseInt(getV('bonusPoints').value || '0', 10) || 0),
            bonusFen: Math.max(0, bonusFen),
            badge: (getV('badge').value || '').trim(),
            enabled: !!getV('enabled').checked
          });
        });
        const welcomePoints = Math.max(0, parseInt(document.getElementById('catWelcomePts').value || '0', 10) || 0);
        const welcomeBonusFen = Math.max(0, Math.round(parseFloat(document.getElementById('catWelcomeBonusYuan').value || '0') * 100));
        await adminApi('/api/v1/portal/admin/membership/catalog', {
          method: 'PUT',
          body: JSON.stringify({ welcomePoints, welcomeBonusFen, products })
        });
        await loadBillingCatalog();
        showAdminMsg('billingCatalogMsg', 'ok', '会员套餐、充值档位与赠送金额已保存到服务端！官网 /website/ 与桌面端收银台已即时同步最新定价。');
      } catch (e) {
        showAdminMsg('billingCatalogMsg', 'err', '保存失败：' + e.message);
      } finally {
        btn.disabled = false;
      }
    }

    async function resetBillingCatalog() {
      if (!confirm('确认恢复全部会员套餐、充值档位与赠送金额为官方默认设置吗？')) return;
      try {
        await adminApi('/api/v1/portal/admin/membership/catalog', {
          method: 'PUT',
          body: JSON.stringify({ resetDefaults: true })
        });
        await loadBillingCatalog();
        showAdminMsg('billingCatalogMsg', 'ok', '已恢复官方默认定价与赠金方案。');
      } catch (e) {
        showAdminMsg('billingCatalogMsg', 'err', '恢复失败：' + e.message);
      }
    }

    async function submitAdminGrant() {
      const target = (document.getElementById('grantUserTarget').value || '').trim();
      const points = Math.max(0, parseInt(document.getElementById('grantPointsInput').value || '0', 10) || 0);
      const bonusFen = Math.max(0, Math.round(parseFloat(document.getElementById('grantBonusYuanInput').value || '0') * 100));
      const note = (document.getElementById('grantNoteInput').value || '').trim();
      if (!target) { showAdminMsg('grantMsg', 'err', '请选择或填写目标用户 ID / 用户名'); return; }
      const btn = document.getElementById('grantSubmitBtn');
      btn.disabled = true;
      try {
        const body = target.startsWith('usr_') || target === 'local-admin'
          ? { userId: target, points, bonusFen, note }
          : { username: target, points, bonusFen, note };
        const d = await adminApi('/api/v1/portal/admin/membership/grant', {
          method: 'POST',
          body: JSON.stringify(body)
        });
        const w = d.wallet || {};
        showAdminMsg('grantMsg', 'ok', '发放成功！该用户当前总积分 ' + (w.totalPoints ?? '-') + ' · 赠送金额余额 ¥' + Number(w.giftBalanceYuan || 0).toFixed(2) + '（已实时记入 Web+App 统一账单）');
      } catch (e) {
        showAdminMsg('grantMsg', 'err', '发放失败：' + e.message);
      } finally {
        btn.disabled = false;
      }
    }

    loadOverview().catch(e => { document.getElementById('infraStatus').textContent = '加载失败：' + e.message; });
  </script>
</body>
</html>`
