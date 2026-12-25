'use strict';
const el = id => document.getElementById(id);
const bind = new URLSearchParams(location.search).get('bind') === '1';
if (bind) {
  el('google').hidden = true;
  el('title').textContent = document.title = '为原账号绑定邮箱';
  el('sub').textContent = '输入原账号和密码，验证你的常用邮箱。';
  el('userLabel').textContent = '原用户名';
  el('username').removeAttribute('pattern');
  el('username').placeholder = '原账号的用户名';
  el('passLabel').textContent = '原登录密码';
  el('password').autocomplete = 'current-password';
  el('submit').textContent = '确认绑定';
  el('forgot').hidden = false;
  el('forgot').onclick = () => {
    // 邮箱只放在本标签页的临时存储里，不进网址
    try { if (el('email').value.trim()) sessionStorage.setItem('hh-reset-email', el('email').value.trim()); } catch(e) { /* 存不了就在找回页重填 */ }
  };
  el('switch').href = 'register.html';
  el('switch').textContent = '注册新账号';
}
function notice(text, ok=false) {
  el('notice').textContent = text;
  el('notice').className = ok ? 'ok' : '';
}
async function post(path, data) {
  const res = await fetch('/api/v1/portal/'+path, {
    method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(data)
  });
  const result = await res.json();
  if (!res.ok) throw new Error(result.error || '操作失败，请稍后重试');
  return result;
}
el('reveal').onclick = () => {
  const show = el('password').type === 'password';
  el('password').type = show ? 'text' : 'password';
  el('reveal').textContent = show ? '隐藏' : '显示';
};
el('email').oninput = () => {el('emailCode').value = '';notice('');};
el('send').onclick = async () => {
  if (!el('email').reportValidity()) return;
  const btn = el('send');
  btn.disabled = true;
  btn.textContent = '发送中…';
  el('email').readOnly = true;
  try {
    const res = await post('email/send',{email:el('email').value.trim()});
    notice('验证码已发送，5 分钟内有效。请检查收件箱和垃圾邮件。',true);
    el('emailCode').focus();
    let left = res.cooldownSec || 60;
    btn.textContent = left+' 秒后重发';
    const timer=setInterval(()=>{
      btn.textContent = --left+' 秒后重发';
      if (!left) {clearInterval(timer);btn.disabled=false;btn.textContent='重新获取';}
    },1000);
  } catch(e) {notice(e.message);btn.disabled=false;btn.textContent='重新获取';}
  finally {el('email').readOnly=false;}
};
el('form').onsubmit = async event => {
  event.preventDefault();
  el('submit').disabled = true;
  try {
    const data = Object.fromEntries(new FormData(el('form')));
    const res = await post('auth/register',{...data,bind});
    if (bind) {
      el('form').hidden=true;
      el('title').textContent='邮箱已绑定';
      el('sub').textContent='现在可以使用邮箱或用户名登录。';
      el('switch').href='./#login';
      el('switch').textContent='去登录';
    } else {
      if (!res.accessToken) throw new Error('请返回官网登录');
      localStorage.setItem('hh-auth-token',res.accessToken);
      location.replace('./');
    }
  } catch(e) {notice(e.message);el('submit').disabled=false;}
};
fetch('/api/v1/portal/site-info').then(r=>r.json()).then(info=>{
  el('google').hidden = bind || info.googleEnabled === false;
  if (!bind && info.googleEnabled === false) el('sub').textContent = '用常用邮箱注册，接收 6 位验证码。';
  if (!info.emailConfigured) notice('验证邮件尚未开通，请联系站长。');
}).catch(()=>notice('暂时无法连接服务，请稍后重试。'));
