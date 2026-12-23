// 后台逐页：深浅两套各走一遍，量文字对比度和横向溢出。用法 node admin.cjs <输出目录>；先跑 start.sh、后台 npm run build
const { chromium } = require('playwright'); const fs = require('fs'); const out = process.argv[2] || '/tmp/hh/admin'; fs.mkdirSync(out, { recursive: true });
const PAGES = ['overview', 'users', 'orders', 'ledger', 'pricing', 'payments', 'launch', 'features', 'agents', 'agents/publish', 'agents/tasks', 'channels', 'runtime', 'report', 'support', 'website', 'system'];
// 每个直接含文字的元素：文字色与向上叠出来的底色的对比度
const audit = () => {
  const cv = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const rgba = (c) => { cv.clearRect(0, 0, 1, 1); cv.fillStyle = c; cv.fillRect(0, 0, 1, 1); const d = cv.getImageData(0, 0, 1, 1).data; return [d[0], d[1], d[2], d[3] / 255]; };
  const over = (a, b) => [0, 1, 2].map((i) => a[i] * a[3] + b[i] * (1 - a[3])).concat(1);
  const lum = (c) => { const f = c.slice(0, 3).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * f[0] + 0.7152 * f[1] + 0.0722 * f[2]; };
  const bad = new Map(); let n = 0;
  for (const e of document.body.querySelectorAll('*')) {
    if (![...e.childNodes].some((t) => t.nodeType === 3 && t.data.trim())) continue;
    const r = e.getBoundingClientRect(), s = getComputedStyle(e); if (!r.width || !r.height || s.visibility === 'hidden' || r.bottom < 0 || parseFloat(s.fontSize) < 2) continue;
    if (e.closest(':disabled,[aria-disabled=true],option')) continue;
    let op = 1, skip = false; const layers = []; for (let x = e; x; x = x.parentElement) { const c = getComputedStyle(x); op *= +c.opacity; if (c.backgroundImage !== 'none' && c.backgroundImage.includes('url')) skip = true; layers.push(rgba(c.backgroundColor)); }
    if (skip || op < 0.35) continue; let bg = [0, 0, 0, 1]; for (const l of layers.reverse()) bg = over(l, bg);
    let fg = rgba(s.color); fg = over([fg[0], fg[1], fg[2], fg[3] * op], bg); const a = lum(fg), b = lum(bg), k = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05); n++;
    const big = parseFloat(s.fontSize) >= 18.6 && +s.fontWeight >= 600; if (k < (big ? 3 : 4.5)) { const key = `${k.toFixed(1)} ${e.tagName.toLowerCase()}.${String(e.className.baseVal ?? e.className).split(' ').slice(0, 2).join('.')}`; if (!bad.has(key)) bad.set(key, e.textContent.trim().slice(0, 14)); }
  }
  return [n, [...bad].map(([k, v]) => `${k}「${v}」`)];
};
module.exports = { audit };
if (require.main === module) (async () => {
  const b = await chromium.launch(); const errs = [];
  const run = async (theme) => {
    const c = await b.newContext({ viewport: { width: 1600, height: 1000 } }); const p = await c.newPage(); p.on('pageerror', (e) => errs.push(e.message));
    await p.addInitScript((t) => localStorage.setItem('hh-admin-theme', t), theme);
    await p.goto('http://127.0.0.1:18661/admin/next/'); await p.waitForSelector('.adm-login__form'); await p.waitForTimeout(400); await p.screenshot({ path: `${out}/${theme}-login.jpg`, type: 'jpeg', quality: 88 }); console.log(theme, 'login', JSON.stringify(await p.evaluate(audit)));
    await p.locator('input').nth(0).fill('siteadmin'); await p.locator('input[type=password]').fill('Admin@2026x'); await p.locator('button[type=submit]').click(); await p.waitForSelector('.adm-shell');
    for (const g of PAGES) { await p.goto('http://127.0.0.1:18661/admin/next/#/' + g); await p.waitForTimeout(1100); const o = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth); await p.screenshot({ path: `${out}/${theme}-${g.replace('/', '-')}.jpg`, type: 'jpeg', quality: 88 }); const [n, bad] = await p.evaluate(audit); console.log(theme, g, n + ' 处文字', o ? '横向溢出 ' + o : '', bad.length ? JSON.stringify(bad) : '对比度全过'); }
  };
  await Promise.all([run('dark'), run('light')]); console.log('errors', errs); await b.close();
})();
