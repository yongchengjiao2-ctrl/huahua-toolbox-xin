'use strict';
const el = id => document.getElementById(id);
const fromApp = new URLSearchParams(location.search).get('from') === 'app';
const store = {
  get(k) { try { return sessionStorage.getItem(k) || ''; } catch(e) { return ''; } },
  set(k,v) { try { sessionStorage.setItem(k,v); } catch(e) { /* 存不了就让用户重填 */ } },
  del(k) { try { sessionStorage.removeItem(k); } catch(e) { /* ignore */ } }
};
const OFFLINE = '网络连接不上，请检查网络后重试。';
let busy = false;
let cooldown = 0;
let sentTo = '';

function notice(text, ok=false) {
  el('notice').textContent = text;
  el('notice').className = ok ? 'ok' : '';
}
function fail(id, text) {
  notice(text);
  el(id).focus();
}
function unavailable() {
  stopCooldown();
  el('form').hidden = el('googleSet').hidden = true;
  el('title').textContent = '暂时不能自助找回';
  el('sub').textContent = '请联系客服，由站长帮你重置密码。';
  el('go').hidden = false;
  el('go').href = './#contact';
  el('go').textContent = '联系客服';
}
/* 返回 {status, data}；断网或超时 status 为 0。旧服务器没有这两个接口，会回 401/404 或网页。 */
async function post(path, body) {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), 30000);
  try {
    const res = await fetch('/api/v1/portal/password/'+path, {
      method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body), signal:ctl.signal
    });
    const data = await res.json().catch(() => null);
    return {status:res.status, data};
  } catch(e) {
    return {status:0, data:null};
  } finally { clearTimeout(timer); }
}
const missing = r => [401,404,405,410,501,503].includes(r.status) || (r.status === 200 && !(r.data && r.data.ok));
const reason = (r, fallback) => (r.data && typeof r.data.error === 'string' && r.data.error) || fallback;

const email = () => el('email').value.trim();
const emailOk = () => email() && el('email').checkValidity();
/* 粘贴的验证码可能带空格、全角数字或“验证码：”字样 */
const cleanCode = v => v.normalize('NFKC').replace(/\D/g,'').slice(0,6);

function stopCooldown() {
  clearInterval(cooldown);
  cooldown = 0;
  el('send').disabled = false;
  el('send').textContent = sentTo ? '重新获取' : '获取验证码';
}
function startCooldown(sec) {
  clearInterval(cooldown);
  const until = Date.now() + sec*1000;
  const tick = () => {
    const left = Math.ceil((until - Date.now())/1000);
    if (left <= 0) return stopCooldown();
    el('send').disabled = true;
    el('send').textContent = left+' 秒后重发';
  };
  cooldown = setInterval(tick,500);
  tick();
}

el('reveal').onclick = () => {
  const show = el('password').type === 'password';
  el('password').type = el('confirm').type = show ? 'text' : 'password';
  el('reveal').textContent = show ? '隐藏' : '显示';
  el('reveal').setAttribute('aria-label', show ? '隐藏密码' : '显示密码');
};
el('email').oninput = () => {
  el('emailCode').value = '';
  notice('');
  // 换了邮箱就不用再等上一个邮箱的倒计时
  if (cooldown && email() !== sentTo) { sentTo = ''; stopCooldown(); }
};
el('emailCode').addEventListener('input', e => {
  if (!e.isComposing) el('emailCode').value = cleanCode(el('emailCode').value);
});
el('emailCode').addEventListener('compositionend', () => {
  el('emailCode').value = cleanCode(el('emailCode').value);
});

el('send').onclick = async () => {
  if (!emailOk()) return fail('email','请填写正确的邮箱地址。');
  const btn = el('send');
  btn.disabled = true;
  btn.textContent = '发送中…';
  el('email').readOnly = true;
  notice('');
  const to = email();
  const r = await post('send',{email:to});
  el('email').readOnly = false;
  if (missing(r)) return unavailable();
  if (r.status === 200) {
    sentTo = to;
    startCooldown(Number(r.data.cooldownSec) || 60);
    notice('如果这个邮箱绑定过账号，验证码已经发出，5 分钟内有效。没收到请看看垃圾邮件。',true);
    el('emailCode').focus();
    return;
  }
  if (r.status === 429) {
    sentTo = to;
    startCooldown(Number(r.data && r.data.cooldownSec) || 60);
    return notice(reason(r,'获取得太频繁了，请稍后再试。'));
  }
  stopCooldown();
  notice(r.status ? reason(r,'验证码没有发出去，请稍后重试。') : OFFLINE);
};

el('form').onsubmit = async event => {
  event.preventDefault();
  if (busy) return;
  const code = cleanCode(el('emailCode').value);
  const password = el('password').value;
  if (!emailOk()) return fail('email','请填写正确的邮箱地址。');
  if (code.length !== 6) return fail('emailCode','请填写邮件里的 6 位验证码。');
  const size = [...password].length;
  if (size < 6 || size > 128) return fail('password','新密码需要 6–128 位。');
  if (password !== el('confirm').value) return fail('confirm','两次输入的新密码不一样，请重新输入。');
  busy = true;
  el('submit').disabled = true;
  el('submit').textContent = '正在重置…';
  notice('');
  const to = email();
  const r = await post('reset',{email:to, emailCode:code, password});
  busy = false;
  el('submit').disabled = false;
  el('submit').textContent = '重置密码';
  if (missing(r)) return unavailable();
  if (r.status === 200) return done(to);
  // 没收到结果时服务器可能已经改好了
  if (!r.status) return notice('没有收到服务器的结果。请检查网络后重试；如果提示验证码失效，先试试用新密码登录。');
  const msg = reason(r, r.status === 429 ? '操作太频繁了，请稍后再试。' : '重置没有成功，请稍后重试。');
  if (r.status === 400 && msg.includes('验证码')) {
    el('emailCode').value = '';
    return fail('emailCode',msg);
  }
  notice(msg);
};

function done(account) {
  stopCooldown();
  // 旧令牌已经失效，清掉本机残留的登录状态
  try {
    localStorage.removeItem('hh-auth-token');
    localStorage.removeItem('huahua_portal_token');
    document.cookie = 'huahua_portal_token=; path=/; Max-Age=0';
  } catch(e) { /* ignore */ }
  store.del('hh-reset-email');
  store.set('hh-login-email',account);
  el('form').reset();
  el('form').hidden = true;
  el('help').hidden = true;
  el('title').textContent = '密码已重置';
  el('sub').textContent = '这个账号在其他设备上会退出登录，请用新密码重新登录。' + (fromApp ? '客户端里也请输入新密码。' : '');
  el('go').hidden = false;
  el('title').focus();
}

el('email').value = store.get('hh-reset-email');
store.del('hh-reset-email');
fetch('/api/v1/portal/site-info').then(async r => {
  const info = await r.json().catch(() => null);
  if (!info) { if (r.status < 500) unavailable(); return; }
  el('googleHelp').hidden = info.googleEnabled !== true;
  if (info.passwordResetEnabled !== true) unavailable();
}).catch(() => notice(OFFLINE));
