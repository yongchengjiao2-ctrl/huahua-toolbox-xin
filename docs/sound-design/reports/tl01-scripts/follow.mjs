// 边写边剪时的上下跟随：声音轨在视野外，MCP 往上面放 6 段。真实鼠标，1280×720。
// 用法 node follow.mjs <cut-engine> <界面 dist> <截图目录>
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { boot, burst, connect, openUI, S, SFX, sleep, toOps, toSteps, until } from "../../../../apps/huahua-cut-ui/scripts/mcp-stream-lib.mjs";
const [engine, dist, out] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const env = await boot(engine, dist), c = await connect("stdio", env, "Codex");
let ui, page; // 每一项用新打开的界面：刚动过手时不会自动切到新草稿
const top = () => page.locator(".tl-scroll").evaluate((e) => e.scrollTop), all = async (id) => (await env.api("GET", `/projects/${id}`)).project;
let bad = 0;
async function run(name, { before = async () => 0, during = async () => 0, after = async () => 0, check }) {
  ui = await openUI(env, { width: 1280, height: 720 });
  page = ui.page;
  await page.waitForSelector(".topbar__brand");
  await sleep(500);
  const p = await c.call("create_project", { name, ratio: "9:16" }), r = await c.call("import_media", { projectId: p.id, paths: env.media }), mid = (n) => r.imported.find((m) => m.name.startsWith(n)).id;
  await page.waitForSelector(`.tab.on[data-draft-tab="${p.id}"]`);
  // 四条字幕轨加主轨，把声音轨挤到视野外
  await env.api("POST", `/projects/${p.id}/ops`, { ops: [...[1, 2, 3, 4].map(() => ({ type: "add_track", args: { kind: "text" } })), { type: "add_clip", args: { mediaId: mid("镜01"), durationUs: 4 * S } }] });
  await sleep(700);
  await page.locator(".tl-scroll").evaluate((e) => (e.scrollTop = 0));
  await sleep(300);
  const box = await page.locator(".tl-scroll canvas").boundingBox();
  await before(box);
  await ui.reset();
  const plan = await c.call("batch_edit", { projectId: p.id, async: true, ops: toOps(SFX.map((n, i) => ["放" + n, "add_clip", { mediaId: mid(n), startUs: i * 2 * S, durationUs: 1.5 * S }])) });
  await during(box);
  await until("写完", async () => (await env.api("GET", `/plans?projectId=${p.id}`)).plans.find((x) => x.id === plan.planId)?.status === "done");
  await sleep(300);
  const rec = await ui.record(), at = await top(), n = (await all(p.id)).tracks.flatMap((t) => t.clips).length;
  await page.screenshot({ path: `${out}/跟随-${name}.jpg`, type: "jpeg", quality: 82 });
  await after(box);
  try { assert.equal(n, 7, "写入一段不少"); check(rec, at); console.log("✓", name); } catch (e) { bad++; console.log("✗", name, e.message.split("\n")[0], at, JSON.stringify(rec.seen)); }
  assert.deepEqual(ui.errors, []);
  await ui.close();
}
const still = (_, at) => assert.equal(at, 0, "不能替用户滚");
const only = process.env.ONLY;
if (!only) await run("平时", { check: (rec, at) => { assert.ok(at > 0, "要滚过去"); assert.equal(burst(rec, "seen"), 1, "一段一段露出来"); assert.deepEqual(SFX.filter((n) => rec.seen[n] === undefined), [], "每段都看得见"); } });
if (!only) await run("自己滚动过", { during: async (b) => { await page.waitForSelector(".crew-cursor", { state: "attached" }); await page.mouse.move(b.x + 300, b.y + 100); await page.mouse.wheel(0, 30); await sleep(60); await page.mouse.wheel(0, -900); }, check: still });
if (!only) await run("按着鼠标", { before: async (b) => { await page.mouse.move(b.x + 700, b.y + 60); await page.mouse.down(); await page.mouse.move(b.x + 740, b.y + 70, { steps: 3 }); await sleep(2000); }, check: still, after: () => page.mouse.up() });
const rec0 = (rec, n) => rec.seen[n] !== undefined;
// 第一组：导入素材那一版断档；第二组：上一批结束时的重读抢在前面
for (const [slowBy, lateBy] of process.env.SLOW ? [[+process.env.SLOW, +process.env.LATE]] : [[6, 700], [14, 350]]) { // 分两批提交，中间又导入一次素材；整份重读的请求晚一会儿才发出去，浏览器降速，和机器忙时一样
  ui = await openUI(env, { width: 1280, height: 720 });
  await ui.page.waitForSelector(".topbar__brand");
  await sleep(500);
  const p = await c.call("create_project", { name: "分批", ratio: "9:16" }), r = await c.call("import_media", { projectId: p.id, paths: env.media }), mid = (n) => r.imported.find((m) => m.name.startsWith(n)).id;
  await ui.page.waitForSelector(`.tab.on[data-draft-tab="${p.id}"]`);
  await sleep(700);
  let late = 0;
  await ui.page.route(new RegExp(`/projects/${p.id}(\\?.*)?$`), async (q) => { late++; await sleep(lateBy); await q.continue(); });
  await (await ui.page.context().newCDPSession(ui.page)).send("Emulation.setCPUThrottlingRate", { rate: slowBy });
  await ui.reset();
  const put = (i) => toSteps(SFX.slice(i, i + 3).map((n, k) => ["放" + n, "add_clip", { mediaId: mid(n), startUs: (i + k) * 2 * S, durationUs: 1.5 * S }]), "声音");
  const ended = (id) => until("写完", async () => (await env.api("GET", `/plans?projectId=${p.id}`)).plans.find((x) => x.id === id)?.status === "done");
  const one = await c.call("submit_edit_plan", { projectId: p.id, title: "第一批", steps: put(0) });
  await ended(one.planId);
  await c.call("import_media", { projectId: p.id, paths: env.media.slice(0, 1) });
  const two = await c.call("submit_edit_plan", { title: "第二批", continueFrom: one.planId, steps: put(3) });
  await ended(two.planId);
  await until("显示完", async () => { const r = await ui.record(); return SFX.every((n) => rec0(r, n)); }, 12000).catch(() => undefined);
  await sleep(300);
  const rec = await ui.record();
  try { assert.ok(late > 0, "没拦到重读，这一项等于没测"); assert.deepEqual(SFX.filter((n) => rec.seen[n] === undefined), [], "每段都看得见"); assert.equal(burst(rec, "seen"), 1, "一段一段露出来"); assert.deepEqual(ui.errors, []); console.log(`✓ 分批提交、重读很慢（降速 ${slowBy} 倍）`); } catch (e) { bad++; console.log(`✗ 分批提交、重读很慢（降速 ${slowBy} 倍）`, e.message.split("\n")[0], JSON.stringify(rec.seen)); }
  await ui.close();
}
await env.api("PUT", "/settings", { ...env.settings, followOff: true });
await sleep(300);
if (!only) await run("关掉跟随", { check: still });
c.close();
await env.close();
console.log(bad ? `${bad} 项没过` : "走查通过");
process.exit(bad ? 1 : 0);
