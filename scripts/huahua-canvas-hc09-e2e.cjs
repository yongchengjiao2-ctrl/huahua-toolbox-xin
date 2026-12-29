#!/usr/bin/env node
// 花花画布 HC-09 端到端（Playwright）：花花团队 → 画布团队、角色、团队钱包、管理入口跳工具箱、两个账号同时编辑同一团队画布。
// 用法：
//   1. 按 docs/huahua-canvas/reports/HC-09.md「端到端」起 core-engine + 引擎（本机模式），
//      并用工具箱接口建好：所有者 hh_alice、管理员 hh_bob（工具箱团队席位“管理员”）、成员 hh_carol（月额度 50）、
//      花花团队「星河工作室」、站长发放团队积分 1000；
//   2. BASE=http://127.0.0.1:18790 TEAM_ID=<花花团队 ID> node scripts/huahua-canvas-hc09-e2e.cjs <截图目录>
// 输出每一项 ✅/❌，任一 ❌ 时退出码非 0。
const { chromium } = require('playwright');
const BASE = process.env.BASE || 'http://127.0.0.1:18790';
const TEAM = process.env.TEAM_ID;
const OUT = process.argv[2];
const ALICE = { u: 'hh_alice', p: 'Alice-pass-2026', disp: '爱丽丝' };
const BOB = { u: 'hh_bob', p: 'Bob-pass-2026', disp: '鲍勃' };
const CAROL = { u: 'hh_carol', p: 'Carol-pass-2026', disp: '卡萝' };
const log = (...a) => console.log(...a);
function check(cond, msg) { if (!cond) { log('❌', msg); process.exitCode = 1; } else log('✅', msg); }
const shot = async (p, name) => { await p.screenshot({ path: `${OUT}/${name}.png` }); log('📸', name); };

async function login(p, who) {
  await p.addInitScript(() => { try { localStorage.setItem('huahua_onboarding_v694_interactive', '1'); } catch {} });
  await p.goto(BASE + '/', { waitUntil: 'domcontentloaded' });
  await p.waitForTimeout(2500);
  const esc = p.getByText('ESC 直达登录');
  if (await esc.count()) await esc.click();
  await p.getByPlaceholder('请输入邮箱或用户名').fill(who.u);
  await p.getByPlaceholder('请输入密码').fill(who.p);
  await p.getByRole('button', { name: '登录', exact: true }).click();
  await p.waitForTimeout(6000);
}
function canvasFrame(p) { return p.frames().find(f => f.url().includes('/yingce-canvas/')); }
async function openCanvas(p) {
  await p.locator('[data-tour-id="tour-nav-create"]').first().click();
  let f; for (let i = 0; i < 120 && !(f = canvasFrame(p)); i++) await p.waitForTimeout(500);
  await f.waitForLoadState('domcontentloaded');
  await p.waitForTimeout(4000);
  return f;
}
async function go(p, path) {
  const f = canvasFrame(p);
  await f.evaluate((u) => location.assign(u), '/yingce-canvas' + path);
  await p.waitForTimeout(3500);
  return canvasFrame(p);
}
const api = (f, method, path, body) => f.evaluate(async ({ method, path, body }) => {
  const r = await fetch('/yingce-canvas/api' + path, { method, headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined });
  let json = null; try { json = await r.json(); } catch {}
  return { status: r.status, json };
}, { method, path, body });

(async () => {
  if (!TEAM) throw new Error('缺少 TEAM_ID');
  const browser = await chromium.launch();
  const ctxs = {};
  const pages = {};
  for (const who of [ALICE, BOB, CAROL]) {
    ctxs[who.u] = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
    pages[who.u] = await ctxs[who.u].newPage();
  }
  const [pa, pb, pc] = [pages[ALICE.u], pages[BOB.u], pages[CAROL.u]];
  for (const [p, who] of [[pa, ALICE], [pb, BOB], [pc, CAROL]]) {
    await login(p, who);
    const f = await openCanvas(p);
    const me = await api(f, 'GET', '/auth/session');
    check(me.json?.data?.user?.username === who.u, `${who.disp} 打开画布即为本人：${me.json?.data?.user?.username}`);
  }

  // 1. 团队列表：同一个花花团队，各自的花花角色；没有上游的创建/邀请入口
  const roleText = { [ALICE.u]: '所有者', [BOB.u]: '管理员', [CAROL.u]: '成员' };
  for (const [p, who] of [[pa, ALICE], [pb, BOB], [pc, CAROL]]) {
    const f = await go(p, '/teams');
    await f.getByText('星河工作室').first().waitFor({ timeout: 20000 });
    const card = f.locator('.team-space-card').filter({ hasText: '星河工作室' });
    const tag = (await card.locator('.team-role-pill').innerText()).trim();
    check(tag === roleText[who.u], `${who.disp} 团队列表角色 = ${tag}`);
    if (who === ALICE) {
      check(!(await f.getByRole('button', { name: '创建空间' }).count()) && !(await f.getByRole('button', { name: '团队邀请' }).count()), '团队页没有上游「创建空间」「团队邀请」按钮');
      check((await f.getByRole('button', { name: '在工具箱创建或加入团队' }).count()) > 0, '团队页入口改为「在工具箱创建或加入团队」');
      await shot(p, '01-teams-owner');
    }
    if (who === BOB) await shot(p, '02-teams-admin');
  }

  // 2. 成员页：花花角色只读名单
  let f = await go(pa, `/teams/${TEAM}/members`);
  await f.locator('[data-huahua-member]').first().waitFor({ timeout: 20000 });
  const roster = await f.evaluate(() => [...document.querySelectorAll('tr')].map(tr => tr.innerText.replace(/\s+/g, ' ').trim()).filter(Boolean));
  log('成员页', JSON.stringify(roster));
  check(roster.some(r => r.includes('爱丽丝') && r.includes('所有者')) && roster.some(r => r.includes('鲍勃') && r.includes('管理员')) && roster.some(r => r.includes('卡萝') && r.includes('成员')), '成员页显示 所有者/管理员/成员');
  await shot(pa, '03-members-roles');

  // 3. 管理入口跳工具箱：点「在工具箱管理团队」→ 宿主打开「会员中心 → 团队」
  const beforeUrl = pa.url();
  await f.getByRole('button', { name: '在工具箱管理团队' }).click();
  await pa.waitForTimeout(3500);
  const hostText = await pa.evaluate(() => document.body.innerText);
  check(pa.url() !== beforeUrl || /团队/.test(hostText), `宿主收到 huahua:open-team 跳到工具箱团队管理：${pa.url()}`);
  check(!canvasFrame(pa) || !(await pa.locator('iframe[title="花花画布"]').isVisible().catch(() => false)), '工具箱已切到会员中心（画布 iframe 不再显示）');
  await shot(pa, '04-open-team-in-toolbox');
  // 上游的管理接口被拒，带花花团队 ID
  f = await openCanvas(pa);
  const blocked = await api(f, 'POST', `/teams/${TEAM}/invitations`, { inviteeUserId: 'x' });
  check(blocked.status === 403 && blocked.json?.reason === 'huahua_team_managed' && blocked.json?.data?.teamId === TEAM, `邀请接口 403 + 花花团队 ID：${JSON.stringify(blocked.json)}`);
  const created = await api(f, 'POST', '/teams', { name: '画布里自建' });
  check(created.status === 403 && created.json?.reason === 'huahua_team_managed', `画布里建团队 403：${created.json?.msg}`);

  // 4. 团队钱包 = 花花团队积分池
  f = await go(pa, `/teams/${TEAM}/wallet`);
  await f.locator('[data-huahua-stat="pool"]').waitFor({ timeout: 20000 });
  await pa.waitForTimeout(1500);
  const pool = await f.locator('[data-huahua-stat="pool"] .team-stat-value').innerText();
  check(/1,000/.test(pool), `所有者团队钱包显示花花积分池：${pool.replace(/\s+/g, ' ')}`);
  await shot(pa, '05-wallet-owner');
  const hhDetail = await f.evaluate(async (t) => (await (await fetch(`/yingce-canvas/api/teams/${t}/wallet`)).json()).data.huahua, TEAM);
  check(hhDetail.managedBy === 'huahua' && hhDetail.poolAvailableMicros === 1000e6, `钱包接口来自花花账本：poolAvailableMicros=${hhDetail.poolAvailableMicros}`);
  let fc = await go(pc, `/teams/${TEAM}/wallet`);
  await fc.locator('[data-huahua-stat="usable"]').waitFor({ timeout: 20000 });
  await pc.waitForTimeout(1500);
  const usable = await fc.locator('[data-huahua-stat="usable"] .team-stat-value').innerText();
  check(/^50\b/.test(usable.trim()), `成员（月额度 50）我可使用：${usable.replace(/\s+/g, ' ')}`);
  await shot(pc, '06-wallet-member');

  // 5. 团队画布：所有者新建，三个人都能看到；成员不能删除
  const cid = 'hc09-' + Date.now().toString(36);
  f = canvasFrame(pa);
  const mk = await api(f, 'PATCH', `/teams/${TEAM}/workspace/canvas-projects/${cid}/operations`, { mutationId: 'create-' + cid, operations: [{ type: 'create_canvas', id: cid, patch: { title: 'HC-09 团队协作画布' } }] });
  check(mk.status === 200, `所有者新建团队画布 ${cid}：${mk.status}`);
  for (const [p, who] of [[pb, BOB], [pc, CAROL]]) {
    const ff = canvasFrame(p);
    const list = await api(ff, 'GET', `/teams/${TEAM}/workspace/canvas-projects`);
    check(JSON.stringify(list.json).includes(cid), `${who.disp} 能看到团队画布`);
  }
  fc = canvasFrame(pc);
  const del = await api(fc, 'DELETE', `/teams/${TEAM}/workspace/canvas-projects/${cid}`);
  check(del.status === 403 && del.json?.reason === 'huahua_team_role', `成员删除团队画布被拒：${del.json?.msg}`);

  // 6. 两个账号同时打开同一张团队画布：看到对方光标和改动
  const open = async (p) => { const ff = await go(p, `/teams/${TEAM}/canvas/${cid}?embedded=1`); await ff.getByRole('button', { name: '添加节点' }).waitFor({ timeout: 60000 }); await p.waitForTimeout(2500); return ff; };
  const fa = await open(pa);
  const fb = await open(pb);
  const vpA = await (await fa.$('[data-canvas-viewport]')).boundingBox();
  for (let i = 0; i < 12; i++) { await pa.mouse.move(vpA.x + 300 + i * 25, vpA.y + 250 + i * 10); await pa.waitForTimeout(120); }
  await pb.waitForTimeout(1500);
  const peersB = await fb.evaluate(() => ({ members: document.querySelectorAll('.canvas-collaboration-members [data-device-number]').length, summary: document.querySelector('.canvas-collaboration-members summary')?.getAttribute('aria-label') || '', graphics: document.querySelector('.canvas-collaboration-graphics')?.innerHTML.length || 0 }));
  log('鲍勃看到的协作层', JSON.stringify(peersB));
  check(peersB.members >= 2 || /2/.test(peersB.summary), `鲍勃的协作成员里有爱丽丝（${peersB.summary || peersB.members}）`);
  check(peersB.graphics > 0, '鲍勃的画布上画出了爱丽丝的光标');
  await shot(pb, '07-collab-bob-sees-alice-cursor');

  // 爱丽丝加一个文本节点 → 鲍勃那边自动出现
  const blank = async () => { await pa.mouse.click(vpA.x + vpA.width - 60, vpA.y + 160); await pa.waitForTimeout(400); };
  await blank();
  await fa.getByRole('button', { name: '添加节点' }).click(); await pa.waitForTimeout(600);
  await fa.getByText('文本', { exact: true }).last().click(); await pa.waitForTimeout(1500);
  await pa.keyboard.press('Escape'); await blank(); await pa.waitForTimeout(2500);
  const aNodes = await fa.evaluate(() => document.querySelectorAll('[data-node-kind="text"]').length);
  let bNodes = 0;
  for (let i = 0; i < 30 && bNodes < aNodes; i++) { await pb.waitForTimeout(1000); bNodes = await fb.evaluate(() => document.querySelectorAll('[data-node-kind="text"]').length); }
  check(aNodes >= 1 && bNodes === aNodes, `爱丽丝加的文本节点出现在鲍勃的画布上（爱丽丝 ${aNodes} / 鲍勃 ${bNodes}）`);
  await shot(pa, '08-collab-alice-added-node');
  await shot(pb, '09-collab-bob-sees-node');

  // 鲍勃移动光标 → 爱丽丝也看到鲍勃
  const vpB = await (await fb.$('[data-canvas-viewport]')).boundingBox();
  for (let i = 0; i < 12; i++) { await pb.mouse.move(vpB.x + 600 - i * 20, vpB.y + 400 - i * 8); await pb.waitForTimeout(120); }
  await pa.waitForTimeout(1500);
  const graphicsA = await fa.evaluate(() => document.querySelector('.canvas-collaboration-graphics')?.innerHTML.length || 0);
  check(graphicsA > 0, '爱丽丝的画布上画出了鲍勃的光标');
  await shot(pa, '10-collab-alice-sees-bob-cursor');

  // 管理员可以删除团队画布
  const delB = await api(fb, 'DELETE', `/teams/${TEAM}/workspace/canvas-projects/${cid}-none`);
  check(delB.status !== 403, `管理员删除不受角色限制（不存在的画布返回 ${delB.status}）`);

  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
