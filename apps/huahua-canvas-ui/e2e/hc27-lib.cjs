// HC-27 端到端脚本的公共部分：账号、素材、登录、读服务端画布。
const { chromium } = require('playwright');
const fs = require('fs');
const path = require('path');
const { makePNG } = require('./hc08-assets-e2e.cjs');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
const OUT = process.argv[2] || '.';
fs.mkdirSync(OUT, { recursive: true });
const USER = { username: 'huahua_e2e', password: 'E2e-pass-2026', displayName: '花花测试员' };
const USER2 = { username: 'huahua_e2e2', password: 'E2e-pass-2026', displayName: '花花测试员二' };
const log = (...a) => console.log(...a);
const shot = async (p, name) => { await p.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };
const check = (ok, msg) => { log(ok ? '✅' : '❌', msg); if (!ok) process.exitCode = 1; return ok; };
const json = { 'content-type': 'application/json' };
const post = (url, body, headers = {}) => fetch(BASE + url, { method: 'POST', headers: { ...json, ...headers }, body: JSON.stringify(body) });

async function token(account) {
  const login = async () => { const j = await (await post('/api/v1/auth/login', account)).json(); return j.token || j.accessToken || ''; };
  let t = await login();
  if (!t) {
    const r = await post('/api/v1/auth/register', account);
    if (r.status === 410) { // 云端模式由站长建账号
      const a = await (await post('/api/v1/auth/login', { username: process.env.ADMIN_USER, password: process.env.ADMIN_PASS })).json();
      await post('/api/v1/admin/users/create', { ...account, role: 'member' }, { Authorization: `Bearer ${a.token}` });
    }
    t = await login();
  }
  if (!t) throw new Error('无法登录 ' + account.username);
  return t;
}
function makeWAV(seconds = 2) {
  const n = 24000 * seconds, b = Buffer.alloc(44 + n * 2);
  b.write('RIFF', 0); b.writeUInt32LE(36 + n * 2, 4); b.write('WAVEfmt ', 8); b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22);
  b.writeUInt32LE(24000, 24); b.writeUInt32LE(48000, 28); b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34); b.write('data', 36); b.writeUInt32LE(n * 2, 40);
  for (let i = 0; i < n; i++) b.writeInt16LE(Math.round(9000 * Math.sin((i * 440 * 2 * Math.PI) / 24000)), 44 + i * 2);
  return b;
}
const FILES = {
  image: () => [['正面.png', 'image/png', makePNG(384, 512)]],
  multi: () => [['正面.png', 'image/png', makePNG(384, 512)], ['侧面.png', 'image/png', makePNG(320, 480)]],
  voice: () => [['声音.wav', 'audio/wav', makeWAV()]],
  video: () => [['片段.mp4', 'video/mp4', fs.readFileSync(path.join(__dirname, '../public/doll/mascot-wave.mp4'))]],
};
async function upload(tok, kind, name, visibility = 'local') {
  const form = new FormData();
  form.append('kind', kind === 'multi' ? 'image' : kind); form.append('name', name); form.append('visibility', visibility);
  if (kind === 'voice') form.append('voiceSampleText', '今夜谁也别想踏出这座城');
  for (const [file, type, data] of FILES[kind]()) { form.append('files', new Blob([data], { type }), file); form.append('roleLabels', file.split('.')[0]); }
  const r = await fetch(BASE + '/api/v1/assets/upload', { method: 'POST', headers: { Authorization: 'Bearer ' + tok }, body: form });
  const j = await r.json();
  if (!j.asset) throw new Error('上传失败 ' + JSON.stringify(j).slice(0, 200));
  return j.asset;
}
const get = async (tok, url) => { const r = await fetch(BASE + url, { headers: { Authorization: 'Bearer ' + tok } }); return { status: r.status, body: await r.json().catch(() => ({})) }; };

async function loginUI(p, account = USER) {
  p.setDefaultTimeout(15000);
  await p.addInitScript(() => { try { localStorage.setItem('huahua_onboarding_v694_interactive', '1'); } catch {} });
  await p.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await p.waitForTimeout(2500);
  const esc = p.getByText('ESC 直达登录');
  if (await esc.count()) await esc.click();
  await p.getByPlaceholder('请输入邮箱或用户名').fill(account.username);
  await p.getByPlaceholder('请输入密码').fill(account.password);
  await p.getByRole('button', { name: '登录', exact: true }).click();
  await p.locator('[data-tour-id="tour-nav-create"]').first().waitFor({ timeout: 30000 });
  await p.locator('.hh-sd-splash').waitFor({ state: 'detached', timeout: 20000 }).catch(() => {});
  await p.waitForTimeout(800);
}
const frame = (p) => p.frames().find((f) => f.url().includes('/yingce-canvas/'));
async function waitFrame(p) { for (let i = 0; i < 80; i++) { const f = frame(p); if (f) return f; await p.waitForTimeout(250); } throw new Error('画布没有打开'); }
const canvasId = (f) => { const m = /\/canvas\/([^/?#]+)/.exec(f.url()); return m ? decodeURIComponent(m[1]) : ''; };
const serverCanvas = (f, id) => f.evaluate(async (x) => (await (await fetch('/yingce-canvas/api/canvas-projects/' + encodeURIComponent(x), { cache: 'no-store' })).json().catch(() => null))?.data?.project ?? null, id);
async function waitServer(f, id, ok, ms = 25000) {
  const end = Date.now() + ms; let last;
  while (Date.now() < end) { last = await serverCanvas(f, id).catch(() => null); if (last && ok(last)) return last; await new Promise((r) => setTimeout(r, 400)); }
  return last;
}
/** 点完「入画布」以后：等选择框 → 选目标 → 等成功提示。返回所在画布 id。 */
async function choose(p, target = 'new') {
  const f = await waitFrame(p);
  const box = f.getByTestId('huahua-incoming');
  await box.waitFor({ timeout: 70000 }); // 全新数据目录第一次打开画布，引擎要先灌内置数据
  const before = canvasId(f);
  const items = box.locator('button');
  if (target === 'new') await items.first().click(); else await items.filter({ hasText: target }).first().click();
  await f.locator('.ant-message-notice', { hasText: /已把「/ }).first().waitFor({ timeout: 25000 });
  return { f, id: canvasId(f), before };
}
module.exports = { chromium, post, BASE, OUT, USER, USER2, log, shot, check, token, upload, get, loginUI, frame, waitFrame, canvasId, serverCanvas, waitServer, choose };
