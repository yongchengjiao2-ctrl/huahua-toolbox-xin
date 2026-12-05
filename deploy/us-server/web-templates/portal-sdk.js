/**
 * 花花工具箱 6.0 · 门户前后台解耦 REST API SDK (portal-sdk.js)
 * 用途：用户后续使用 Next.js / Vue / React / 原生静态站定制官网前台与管理后台时，
 * 可直接复用本客户端对接美国服务器后端的自由注册、微信扫码绑手机、网页收银台与后台管理接口。
 */
export class HuahuaPortalClient {
  constructor(baseUrl = '') {
    this.baseUrl = baseUrl.replace(/\/+$/, '');
    this.token = '';
  }

  setToken(token) {
    this.token = token || '';
  }

  async request(path, options = {}) {
    const headers = Object.assign({ 'Content-Type': 'application/json' }, options.headers || {});
    if (this.token) {
      headers['Authorization'] = `Bearer ${this.token}`;
    }
    const resp = await fetch(`${this.baseUrl}${path}`, Object.assign({}, options, { headers }));
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const err = new Error(data.error || `HTTP ${resp.status}`);
      err.status = resp.status;
      err.code = data.code || data.errorCode || '';
      err.payload = data;
      throw err;
    }
    return data;
  }

  // 1. 短信验证码（scene: 'register' | 'bind_phone' | 'login'）
  sendSMS(phone, scene) {
    return this.request('/api/v1/portal/sms/send', {
      method: 'POST',
      body: JSON.stringify({ phone, scene }),
    });
  }

  // 2. 自由注册 & 开放登录
  register({ username, password, phone, smsCode, displayName = '', machineId = '' }) {
    return this.request('/api/v1/portal/auth/register', {
      method: 'POST',
      body: JSON.stringify({ username, password, phone, smsCode, displayName, machineId }),
    });
  }

  loginWithPassword({ account, password, machineId = '' }) {
    return this.request('/api/v1/portal/auth/login', {
      method: 'POST',
      body: JSON.stringify({ loginType: 'password', account, password, machineId }),
    });
  }

  loginWithSMS({ phone, smsCode, machineId = '' }) {
    return this.request('/api/v1/portal/auth/login', {
      method: 'POST',
      body: JSON.stringify({ loginType: 'sms', phone, smsCode, machineId }),
    });
  }

  getMe() {
    return this.request('/api/v1/portal/auth/me');
  }

  // 3. 微信扫码登录 + 强制绑定手机号闭环
  createWeChatQR({ clientChannel = 'web', machineId = '' } = {}) {
    return this.request('/api/v1/portal/auth/wechat/qr', {
      method: 'POST',
      body: JSON.stringify({ clientChannel, machineId }),
    });
  }

  pollWeChatQR(state) {
    return this.request(`/api/v1/portal/auth/wechat/poll?state=${encodeURIComponent(state)}`);
  }

  bindPhoneForWeChat({ bindToken, phone, smsCode, password = '', username = '', displayName = '', machineId = '' }) {
    return this.request('/api/v1/portal/auth/wechat/bind-phone', {
      method: 'POST',
      body: JSON.stringify({ bindToken, phone, smsCode, password, username, displayName, machineId }),
    });
  }

  // 4. 网页端 + App 内双端统一收银台
  getPayCatalog() {
    return this.request('/api/v1/portal/pay/catalog');
  }

  createPayOrder({ productId, channel, clientChannel = 'web', machineId = '' }) {
    return this.request('/api/v1/portal/pay/create', {
      method: 'POST',
      body: JSON.stringify({ productId, channel, clientChannel, machineId }),
    });
  }

  getPayOrder(orderNo) {
    return this.request(`/api/v1/portal/pay/order?orderNo=${encodeURIComponent(orderNo)}`);
  }

  listPayOrders({ page = 1, pageSize = 20, clientChannel = '' } = {}) {
    const q = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (clientChannel) q.set('clientChannel', clientChannel);
    return this.request(`/api/v1/portal/pay/orders?${q.toString()}`);
  }

  // 5. 一机一码设备状态 & 管理员后台
  getDeviceStatus(machineId = '') {
    const q = machineId ? `?machineId=${encodeURIComponent(machineId)}` : '';
    return this.request(`/api/v1/portal/device/status${q}`);
  }

  getAdminOverview() {
    return this.request('/api/v1/portal/admin/overview');
  }

  updateSiteConfig(patch) {
    return this.request('/api/v1/portal/admin/site-config', {
      method: 'PUT',
      body: JSON.stringify(patch),
    });
  }
}
