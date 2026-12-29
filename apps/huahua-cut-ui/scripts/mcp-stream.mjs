// AE-11 走查：真实 MCP 客户端 + 真实浏览器，剪一集约 40 步的双语短剧。约 1 分钟。
// node scripts/mcp-stream.mjs <cut-engine> <dist> <截图目录>
// 需要 ffmpeg 和预装的 Playwright。自己起引擎，用临时目录，跑完就退出。
// 设 MCP_SDK=<装了 @modelcontextprotocol/sdk 的目录> 时改用官方客户端。
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { boot, burst, canonical, closest, colorOf, connect, drama, openUI, OVERLAYS, perSecond, S, SFX, SHOTS, sleep, toOps, toSteps, until, wire } from "./mcp-stream-lib.mjs";

const [engine, dist, shots] = process.argv.slice(2).map((p) => resolve(p));
mkdirSync(shots, { recursive: true });
const began = Date.now();
const env = await boot(engine, dist);
// ---- 0. 界面刚打开、事件流还没连上时，工具就新建了草稿：连上以后照样切过去 ----
{
  const early = await connect("stdio", env, "Codex"), late = await openUI(env, { slowEvents: 1500 });
  const p = await early.call("create_project", { name: "刚打开", ratio: "9:16" });
  await late.page.waitForSelector(`.tab.on[data-draft-tab="${p.id}"]`);
  assert.deepEqual(late.errors, []);
  await late.close();
  early.close();
  await env.api("DELETE", `/projects/${p.id}`);
}
const line = await wire(env);
let ui = await openUI(env, { url: line.url });
const { api } = env;
const project = async (id) => (await api("GET", `/projects/${id}`)).project;
const clips = (p) => p.tracks.reduce((n, t) => n + t.clips.length, 0);
const plans = async (id) => (await api("GET", `/plans?projectId=${id}`)).plans;
const over = ["done", "failed", "stopped", "discarded"];
const ended = (id, plan) => until("计划结束", async () => (await plans(id)).find((p) => p.id === plan && over.includes(p.status)));
const shot = (name) => ui.page.screenshot({ path: join(shots, name), type: "jpeg", quality: 82 });
/** 批量已经放上去至少 n 步 */
const landed = (n) => ui.page.waitForFunction((n) => Number(document.querySelector("[data-mcp-preview]")?.dataset.mcpPreview) >= n, n);
const onScreen = (id) => ui.page.waitForSelector(`.tab.on[data-draft-tab="${id}"]`);

/** 新建草稿、导入素材，返回短剧步骤 */
async function draft(c, name) {
  const p = await c.call("create_project", { name, ratio: "9:16" });
  const r = await c.call("import_media", { projectId: p.id, paths: env.media });
  assert.equal(r.failed?.length ?? 0, 0);
  const steps = drama((n) => r.imported.find((m) => m.name.startsWith(n)).id);
  return { id: p.id, steps, all: Object.values(steps).flat() };
}

/** 不演示、按顺序逐步执行的结果 */
let plain;
async function expected(c) {
  if (plain) return plain;
  const p = await api("POST", "/projects", { name: "对照", ratio: "9:16" });
  const r = await api("POST", `/projects/${p.id}/media`, { paths: env.media });
  const steps = drama((n) => r.imported.find((m) => m.name.startsWith(n)).id);
  const blank = canonical(await project(p.id));
  await api("POST", `/projects/${p.id}/ops`, { ops: toOps(Object.values(steps).flat()) });
  return (plain = { blank, done: canonical(await project(p.id)), clips: clips(await project(p.id)) });
}

/** 短剧里的全部 42 段 */
const ALL = [...SHOTS, ...OVERLAYS, ...SFX, "配乐", "标题 归来", ...Array.from({ length: 6 }, (_, i) => `对白0${i + 1}`), ...Array.from({ length: 12 }, (_, i) => `Line ${String(i + 1).padStart(2, "0")}`)];
/** 画面上逐个出现、几个光标同时在动、结果一致、一次撤销 */
async function check(title, id, t0, returned) {
  await sleep(250);
  const rec = await ui.record(), want = await expected();
  const names = Object.entries(rec.paints).sort((a, b) => a[1] - b[1]);
  const most = Math.max(...rec.frames.map((f) => f[2]));
  let three = 0; // 至少三个光标同时在移动的总时长
  rec.frames.forEach((f, i) => { if (f[2] >= 3) three += (rec.frames[i + 1]?.[0] ?? f[0]) - f[0]; });
  console.log(`\n== ${title}：返回 ${returned} 毫秒，最多 ${most} 个光标同时在移动，三个以上共 ${three} 毫秒，画面上先后出现 ${names.length} 段`);
  console.table(perSecond(rec, t0));
  console.log("时间线缩放和位置：", rec.views.map(([t, v]) => `${t - t0}ms ${v}`).join("，"));
  if (process.env.TRACE) console.log("细账：\n", (await ui.page.evaluate(() => window.vt || [])).filter(([t]) => t >= t0 && t < t0 + 4500).map(([t, ...r]) => `${t - t0} ${r.join(" ")}`).join("\n"));
  assert.ok(most >= 3 && three > 1500, "应有三个以上光标同时在动");
  assert.equal(burst(rec), 1, "不能有两段在同一帧冒出来");
  assert.equal(burst(rec, "seen"), 1, "轨道滚进视野时，不能有两段一起露出来");
  assert.deepEqual(ALL.filter((n) => rec.seen[n] === undefined), [], "每一段都要落在看得见的地方");
  assert.ok(rec.lands.length >= 30 && closest(rec) >= 45, `引擎要一段一段地写：写了 ${rec.lands.length} 次，最近的两次只隔 ${closest(rec)} 毫秒`);
  assert.deepEqual(ALL.filter((n) => !rec.paints[n]), [], "每一段都要在时间线上出现过");
  // 播放器跟着看得到画面：第一个镜头落下后 1 秒内出现它的颜色，之后陆续换成别的镜头
  const near = (rgb, i) => rgb.split(",").every((v, k) => Math.abs(v - parseInt(colorOf(i).slice(k * 2, k * 2 + 2), 16)) < 14);
  const first = rec.stage.find(([t, c]) => t >= rec.paints["镜01"] - 50 && near(c, 0))?.[0] - rec.paints["镜01"];
  const seen = new Set(rec.stage.flatMap(([, c]) => Array.from({ length: 16 }, (_, i) => i).filter((i) => near(c, i))));
  console.log(`播放器：第一个镜头落下 ${first} 毫秒后看到它，执行中一共看到 ${seen.size} 个画面`);
  const who = (c) => { const i = Array.from({ length: 16 }, (_, k) => k).find((k) => near(c, k)); return i === undefined ? c : [...SHOTS, ...OVERLAYS][i]; };
  console.log("播放器先后显示：", rec.stage.slice(0, 14).map(([t, c]) => `${who(c)}@${t - t0}`).join(" "));
  assert.ok(first <= 1000, "第一个镜头落下 1 秒内播放器要出现它的画面");
  assert.ok(seen.size >= 5, "播放器要跟着换画面");
  const now = await project(id);
  assert.equal(canonical(now), want.done, "最终时间线应与不演示时逐字段一致");
}

try {
  // ---- 1. 界面停在首页，stdio 客户端新建草稿：自动切过去；batch_edit 39 步 ----
  const stdio = await connect("stdio", env, "Codex");
  await ui.page.waitForSelector(".topbar__brand");
  let d = await draft(stdio, "霸总归来 · 第 1 集");
  await onScreen(d.id);
  await ui.reset();
  let t0 = Date.now();
  const batch = stdio.call("batch_edit", { projectId: d.id, label: "第 1 集初剪", ops: toOps(d.all) });
  batch.catch(() => undefined);
  await sleep(1500);
  await shot("AE-11-1-批量执行中.jpg");
  assert.doesNotMatch(await ui.page.locator(".draft-info").innerText(), /还没有片段/, "信息栏跟着临时时间线");
  assert.equal(await ui.page.locator(".tl-run").count(), 0, "计划面板开着，时间线上不重复显示进度");
  assert.equal(clips(await project(d.id)), 0, "临时时间线不能写进草稿");
  const r = await batch;
  assert.equal(r.results.length, d.all.length);
  await check(`stdio batch_edit ${d.all.length} 步`, d.id, t0, Date.now() - t0);
  await stdio.call("undo", { projectId: d.id });
  assert.equal(canonical(await project(d.id)), (await expected()).blank, "撤销一次回到原样");

  // ---- 2. HTTP 客户端，submit_edit_plan 一份 39 步 ----
  const http = await connect("http", env, "Claude Code");
  d = await draft(http, "霸总归来 · 第 2 集");
  await onScreen(d.id);
  await ui.reset();
  t0 = Date.now();
  let plan = await http.call("submit_edit_plan", { projectId: d.id, title: "第 2 集初剪", steps: toSteps(d.all, "镜头") });
  const back = Date.now() - t0;
  assert.equal((await ended(d.id, plan.planId)).status, "done");
  await check(`HTTP submit_edit_plan ${d.all.length} 步`, d.id, t0, back);
  await http.call("undo", { projectId: d.id });
  assert.equal(canonical(await project(d.id)), (await expected()).blank, "撤销一次回到原样");

  // ---- 3. 边想边提交：镜头 → 字幕 → 声音，每批想一会儿；合成一张卡 ----
  d = await draft(http, "霸总归来 · 第 3 集");
  await onScreen(d.id);
  await ui.reset();
  t0 = Date.now();
  let last;
  for (const [group, rows] of Object.entries(d.steps)) {
    last = await http.call("submit_edit_plan", { title: `第 1 场 · ${group}`, ...(last ? { continueFrom: last.planId } : {}), steps: toSteps(rows, group) });
    await sleep(500);
    if (group === "镜头") { // 第一批还在做，接着导入下一批要用的素材
      const more = await http.call("import_media", { paths: [env.media[0]] });
      assert.equal(more.existing, 1, "连续提交之间照常能导入");
    }
  }
  await until("第三批开始", async () => (await plans(d.id)).find((p) => p.id === last.planId && p.status !== "queued"));
  await sleep(500);
  assert.equal(await ui.page.locator("[data-stream]").count(), 1, "几批合成一张计划卡");
  assert.match(await ui.page.locator("[data-stream] .pc__n").innerText(), /第 \d+ 步，共 39 步/);
  await shot("AE-11-2-分批提交.jpg");
  await ui.page.setViewportSize({ width: 1280, height: 720 });
  await sleep(250);
  await shot("AE-11-3-1280x720.jpg");
  const wide = await ui.page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(wide <= 0, "1280 宽不能横向溢出");
  await ui.page.setViewportSize({ width: 1600, height: 1000 });
  await ended(d.id, last.planId);
  await check("HTTP 分三批提交", d.id, t0, "—");
  const firstClip = Math.min(...Object.values((await ui.record()).paints)) - t0;
  assert.ok(firstClip < 1000, `第一批提交后 ${firstClip} 毫秒才看到第一个镜头`);
  await ui.page.getByRole("button", { name: "撤销整组" }).click();
  await until("整组撤销", async () => canonical(await project(d.id)) === plain.blank);

  // ---- 4. 停止：画面和草稿都撤回，工具知道是用户停的 ----
  const blank = canonical(await project(d.id));
  const halted = http.call("batch_edit", { projectId: d.id, ops: toOps(d.all) }).catch((e) => e);
  await landed(4);
  const drawer = ui.page.locator(".tb-agent");
  await drawer.click();
  await ui.page.waitForSelector(".tl-run");
  await shot("AE-11-9-面板收起.jpg");
  await drawer.click();
  await ui.page.locator("[data-stream]").first().getByRole("button", { name: "停止执行" }).click();
  assert.match((await halted).message, /用户在花花剪辑里停止了/);
  await ui.page.waitForSelector("[data-mcp-preview]", { state: "detached" });
  assert.equal(canonical(await project(d.id)), blank, "停止后不留半成品");
  await sleep(200);
  assert.match(await ui.page.locator(".draft-info").innerText(), /还没有片段/, "撤回后信息栏一起恢复");
  assert.equal((await ui.record()).stage.at(-1)[1], "0,0,0", "撤回后播放器一起恢复");

  // ---- 5. 执行中自己滚动：停止跟随，一键恢复；再断线重连、调速度、立即完成 ----
  const slow = await http.call("batch_edit", { projectId: d.id, async: true, ops: toOps([...d.steps.镜头, ...d.steps.字幕]) }); // 够长：机器忙时点得慢，断线那一刻也还没写完
  assert.equal(slow.status, "running");
  await landed(2);
  const canvas = await ui.page.locator(".tl-scroll canvas").boundingBox();
  await ui.page.mouse.move(canvas.x + 300, canvas.y + 100);
  await ui.page.mouse.wheel(0, 60);
  await ui.page.waitForSelector(".crew-follow");
  await shot("AE-11-4-停止跟随.jpg");
  await ui.page.locator(".crew-follow").click();
  await ui.page.waitForSelector(".crew-follow", { state: "detached" });
  await ui.reset();
  const cutAt = Date.now();
  await line.unplug(700);
  const during = (await plans(d.id)).find((p) => p.id === slow.planId);
  assert.equal(during.status, "running", "断线一小会儿不能直接写完");
  await until("重连后又看到光标", async () => (await ui.record()).frames.some((f) => f[0] > cutAt + 700 && f[2] >= 1));
  console.log(`\n== 断线重连：${Date.now() - cutAt} 毫秒后光标继续`);
  const card = ui.page.locator("[data-stream]").first();
  await card.getByRole("button", { name: "暂停" }).click();
  await card.getByRole("button", { name: "继续" }).waitFor();
  await card.getByRole("button", { name: "立即完成" }).click();
  const quickly = Date.now();
  const got = await http.call("get_edit_plan_status", { planId: slow.planId, waitMs: 5000 });
  assert.equal(got.status === "done" || (await ended(d.id, slow.planId)).status === "done", true);
  assert.ok(Date.now() - quickly < 1000, "立即完成要直接跳到结果");

  // ---- 6. 单步同时发：几个光标一起，按先后 ----
  await ui.reset();
  await Promise.all([1, 2, 3, 4, 5, 6].map((n) => http.call("add_marker", { projectId: d.id, atUs: n * S, label: "单步" + n })));
  await sleep(150);
  const singles = Math.max(...(await ui.record()).frames.map((f) => f[2]));
  assert.ok(singles >= 3, `同时发的单步只有 ${singles} 个光标`);
  assert.equal((await project(d.id)).markers.length, 6);

  // ---- 7. 用户正在改别的草稿：不抢走，给入口 ----
  await ui.page.getByLabel("搜索素材").fill("正在找素材");
  const other = await draft(http, "霸总归来 · 第 4 集");
  const away = http.call("batch_edit", { ops: toOps(other.steps.镜头) });
  away.catch(() => undefined); // 前面的断言先失败时，不要被它盖住
  await ui.page.waitForSelector(".elsewhere");
  await sleep(600);
  assert.match((await ui.page.locator(".elsewhere").innerText()).replace(/\n/g, ""), /AI 正在剪辑《霸总归来 · 第 4 集》/);
  assert.equal(await ui.page.locator(".tab.on").getAttribute("data-draft-tab"), d.id, "不能把用户从正在改的草稿里拉走");
  await shot("AE-11-5-去看看.jpg");
  await ui.page.getByRole("button", { name: "去看看" }).click();
  await onScreen(other.id);
  await ui.page.waitForSelector(".crew-label");
  await away;
  assert.equal(clips(await project(other.id)), 16, "没写草稿编号时也要落在工具自己新建的草稿上");

  // ---- 8. 需要确认：没点执行就不动；几批一次确认 ----
  await api("PUT", "/settings", { ...env.settings, requirePlanApproval: true });
  const held = canonical(await project(other.id));
  const a = await http.call("submit_edit_plan", { title: "字幕", steps: toSteps(other.steps.字幕, "字幕") });
  const b = await http.call("submit_edit_plan", { title: "声音", steps: toSteps(other.steps.声音, "音频") });
  assert.deepEqual([a.status, b.status], ["pending", "pending"]);
  await sleep(500);
  assert.equal(canonical(await project(other.id)), held, "没有确认就动了时间线");
  await ui.page.getByText("查看每一批").first().click();
  await ui.page.locator(".pc__bl details", { hasText: "声音" }).locator("summary").click();
  assert.match(await ui.page.locator(".pc__bl details[open]").innerText(), /铺配乐/, "确认前看得到每一步");
  await shot("AE-11-6-等待确认.jpg");
  await ui.page.locator("[data-stream] .plan-apply").first().click();
  assert.equal((await ended(other.id, b.planId)).status, "done");
  assert.equal(canonical(await project(other.id)), plain.done);
  await api("PUT", "/settings", env.settings);

  // ---- 9. 界面关掉：照样能做，而且很快 ----
  assert.deepEqual(ui.errors, []);
  await ui.close();
  ui = undefined;
  await sleep(5200); // 过了重连的等待时间
  d = await draft(stdio, "关掉界面");
  t0 = Date.now();
  await stdio.call("batch_edit", { projectId: d.id, ops: toOps(d.all) });
  const hidden = Date.now() - t0;
  console.log(`\n== 界面关闭：${d.all.length} 步用时 ${hidden} 毫秒`);
  assert.ok(hidden < 1500);
  assert.equal(canonical(await project(d.id)), plain.done);
  stdio.close(); http.close();
  console.log(`\n走查通过，用时 ${Math.round((Date.now() - began) / 1000)} 秒`);
} catch (e) {
  if (ui) await shot("失败时.jpg").catch(() => undefined);
  throw e;
} finally {
  await ui?.close();
  line.close();
  await env.close();
}
