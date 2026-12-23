// 走查脚本共用：打开后台和剪辑端、截图时检查溢出和报错、对账
const { chromium } = require('playwright'); const fs = require('fs'); const assert = require('assert');
module.exports = async (W, out) => {
  fs.mkdirSync(out, { recursive: true });
  const env = Object.fromEntries(fs.readFileSync(W + '/data/secrets.env', 'utf8').trim().split('\n').map((l) => l.split(/=(.*)/s))); const token = fs.readFileSync(W + '/data/cut/mcp-token', 'utf8').trim();
  const A = 'http://127.0.0.1:18661', C = 'http://127.0.0.1:18688'; const errors = [], bad = [];
  const b = await chromium.launch(); const ctx = await b.newContext({ viewport: { width: 1600, height: 1000 } }); const pages = {};
  const page = async (k, url) => { const p = pages[k] = await ctx.newPage(); p.setDefaultTimeout(9000); p.on('pageerror', (e) => errors.push(k + ' ' + e.message)); await p.addInitScript(() => localStorage.setItem('cut-splash-off', '1')); await p.goto(url); return p; };
  // 界面里不该出现的东西：内部编号、程序员用语
  const WORDS = /agent_[a-z]+|cut\.[a-z]+|undefined|NaN|\[object|Invalid Date|响应流|格式无效|幂等|\bnull\b/;
  const shot = async (p, n, q = 84) => {
    await p.waitForTimeout(350); const [w, i, t] = await p.evaluate(() => [document.documentElement.scrollWidth, innerWidth, document.body.innerText]);
    if (w > i) bad.push(`${n} 横向溢出 ${w}>${i}`); const m = t.match(WORDS); if (m) bad.push(`${n} 出现「${m[0]}」：${t.slice(Math.max(0, m.index - 20), m.index + 30).replace(/\n/g, ' ')}`);
    await p.screenshot({ path: `${out}/${n}.jpg`, type: 'jpeg', quality: q });
  };
  const cut = async (path) => (await ctx.request.get(C + path, { headers: { 'X-Cut-Token': token }, timeout: 300000 })).json();
  let auth; const admin = async (path, body, method) => {
    auth ||= (await (await ctx.request.post(A + '/api/v1/auth/login', { data: { username: env.HUAHUA_ADMIN_USER, password: env.HUAHUA_ADMIN_PASSWORD } })).json()).token;
    return (await ctx.request.fetch(A + path, { method: method || (body ? 'POST' : 'GET'), data: body, headers: { Authorization: 'Bearer ' + auth, 'X-Admin-Reason': 'configuration' } })).json();
  };
  const books = async () => {
    const x = (v) => (v || 0) / 1e6; const w = await cut('/api/cut/cloud/wallet'); const r = (await cut('/api/cut/cloud/receipts')).items?.[0]; const t = (await admin('/api/v1/webmaster/agent-skills')).tasks?.[0] || {};
    return { 可用: x(w.balanceMicros), 冻结: x(w.reservedMicros), 近30天: x(w.used30dMicros), 明细: r && `${r.skillName} ${r.billingStatus} ${x(r.micros)}`, 后台: t.taskId && `${t.state} 冻${x(t.heldMicros)} 扣${x(t.chargedMicros)} 退${x(t.releasedMicros)}`, 调用: t.calls, 看图: t.images };
  };
  const done = async (err) => {
    if (err) { console.log('ERR', err.message.slice(0, 900)); for (const [k, p] of Object.entries(pages)) await p.screenshot({ path: `${out}/err-${k}.png` }).catch(() => 0); }
    await b.close(); const n = errors.length + bad.length; console.log(n ? ['发现问题', ...new Set([...errors, ...bad])].join('\n') : '没有页面报错、横向溢出和内部字段'); process.exit(n || err ? 1 : 0);
  };
  return { env, token, A, C, ctx, pages, page, shot, books, cut, admin, done, assert, fs, W };
};
