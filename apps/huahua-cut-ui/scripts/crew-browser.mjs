// 多光标浏览器验收：node scripts/crew-browser.mjs <cut-engine> <dist> <截图目录>
// 需要 ffmpeg 和预装的 Playwright。自己起一个引擎，用临时目录，跑完就退出。
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
const { chromium } = createRequire(import.meta.url)("playwright");

const [engine, ui, shots] = process.argv.slice(2).map((p) => resolve(p));
const root = new URL("../../../", import.meta.url).pathname;
const tmp = mkdtempSync(join(tmpdir(), "crew-"));
const data = join(tmp, "data"), media = join(tmp, "media");
mkdirSync(media); mkdirSync(shots, { recursive: true });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const styles = join(root, "apps/workspace-web/yingce-canvas/short-drama-styles");
const names = ["归来庭院", "花径长廊", "雨窗特写", "茶室对话", "夜市相遇", "河岸夜景"];
const pics = readdirSync(styles).filter((f) => f.endsWith(".jpg")).slice(0, names.length);
const ff = (...a) => execFileSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", ...a]);
pics.forEach((f, i) => ff("-loop", "1", "-i", join(styles, f), "-f", "lavfi", "-i", `sine=frequency=${300 + i * 60}`, "-t", "12", "-r", "15", "-vf", "scale=640:-2,crop=trunc(iw/2)*2:trunc(ih/2)*2", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", join(media, names[i] + ".mp4")));
ff("-f", "lavfi", "-i", "sine=frequency=520:duration=40", join(media, "紧张配乐.mp3"));

const proc = spawn(engine, ["--data", data, "--ui", ui, "--addr", "127.0.0.1:18697"], { stdio: "ignore", env: { ...process.env, HUAHUA_CUT_CLOUD_URL: "http://127.0.0.1:9" } });
let browser;
try {
  let info;
  for (let i = 0; i < 100 && !info; i++) { await sleep(100); try { info = JSON.parse(readFileSync(join(data, "engine.json"), "utf8")); } catch { /* 还没起来 */ } }
  const api = async (method, path, body) => {
    const r = await fetch(info.url + "/api/cut" + path, { method, headers: { Authorization: "Bearer " + info.token, "Content-Type": "application/json" }, body: body && JSON.stringify(body) });
    const j = await r.json();
    if (!r.ok) throw Object.assign(new Error(j.error), { status: r.status });
    return j;
  };
  const events = [];
  (async () => {
    const r = await fetch(info.url + "/api/cut/events?token=" + info.token);
    let buf = "";
    for await (const chunk of r.body.pipeThrough(new TextDecoderStream())) {
      buf += chunk;
      for (let i; (i = buf.indexOf("\n\n")) >= 0; buf = buf.slice(i + 2)) if (buf.startsWith("data: ")) events.push(JSON.parse(buf.slice(6, i)));
    }
  })().catch(() => undefined);

  const { id } = await api("POST", "/projects", { name: "霸总归来 第1集", ratio: "9:16" });
  await api("POST", `/projects/${id}/media`, { paths: [...names.map((n) => n + ".mp4"), "紧张配乐.mp3"].map((f) => join(media, f)) });
  let p = (await api("GET", `/projects/${id}`)).project;
  const mid = (n) => p.media.find((m) => m.name.startsWith(n)).id;
  const ops = async (...o) => { const r = await api("POST", `/projects/${id}/ops`, { ops: o.map(([type, args]) => ({ type, args })) }); p = r.project; return r.results; };
  const S = 1e6;
  const first = await ops(
    ...names.slice(0, 4).map((n) => ["add_clip", { mediaId: mid(n), durationUs: 5 * S }]),
    ["add_track", { kind: "video", name: "画中画" }], ["add_track", { kind: "audio", name: "音乐", audioRole: "music" }],
    ["set_captions", { cues: [{ startUs: S, durationUs: 2 * S, text: "三年了，我回来了" }] }]);
  const clips = first.slice(0, 4).map((r) => r.clipIds[0]), pip = first[4].trackId, bgm = first[5].trackId;
  await ops(["add_clip", { mediaId: mid("紧张配乐"), trackId: bgm, startUs: 0, durationUs: 30 * S }]);
  const music = p.tracks.find((t) => t.id === bgm).clips[0].id;
  const steps = [
    ["补进夜市", "add_clip", { mediaId: mid("夜市相遇"), durationUs: 4 * S }],
    ["叠加河岸", "add_clip", { mediaId: mid("河岸夜景"), trackId: pip, startUs: 12 * S, durationUs: 4 * S }],
    ["写字幕", "set_captions", { cues: [{ startUs: 8 * S, durationUs: 2 * S, text: "你还知道回来？" }] }],
    ["压低配乐", "mix_audio", { action: "duck", clipIds: [music] }],
    ["调色", "set_clip", { clipId: clips[1], patch: { grade: { look: "", intensity: 1, exposure: 0.1, contrast: 0.1, saturation: 0, temperature: 0, tint: 0, highlights: 0, shadows: 0 } } }],
    ["压暗原声", "set_clip", { clipId: clips[2], patch: { volume: 0.6 } }],
    ["开头加转场", "set_clip", { clipId: clips[3], patch: { transitionIn: { kind: "dissolve", durationUs: S / 2 } } }],
    ["加标题", "add_text", { text: "霸总归来", trackId: "", startUs: 0, durationUs: 3 * S }],
    ["修剪开头", "trim_clip", { clipId: clips[0], side: "left", toUs: S }],
    ["再叠一段", "add_clip", { mediaId: mid("花径长廊"), trackId: pip, startUs: 4 * S, durationUs: 3 * S }],
    ["再写字幕", "set_captions", { cues: [{ startUs: 14 * S, durationUs: 2 * S, text: "进来说话" }] }],
    ["淡出", "set_clip", { clipId: clips[1], patch: { fadeOutUs: S / 2 } }],
  ].map(([label, type, args]) => ({ label, op: { type, args } }));
  let rpc = 0;
  const submit = async (title, list = steps) => {
    const r = await fetch(info.url + "/mcp", { method: "POST", headers: { Authorization: "Bearer " + info.token, "Content-Type": "application/json" }, body: JSON.stringify({ jsonrpc: "2.0", id: ++rpc, method: "tools/call", params: { name: "submit_edit_plan", arguments: { projectId: id, title, steps: list } } }) });
    const j = await r.json();
    assert.ok(!j.result.isError, j.result.content?.[0]?.text);
    const out = JSON.parse(j.result.content[0].text);
    return out.planId ?? out.id;
  };
  const planOf = async (pid) => (await api("GET", `/plans?projectId=${id}`)).plans.find((x) => x.id === pid);
  const ended = async (pid) => { for (let i = 0; i < 400; i++) { const x = await planOf(pid); if (["done", "failed", "stopped"].includes(x.status)) return x; await sleep(25); } throw new Error("计划没有结束"); };
  const content = async () => { const x = (await api("GET", `/projects/${id}`)).project; delete x.rev; delete x.updatedAt; return JSON.stringify(x); };

  browser = await chromium.launch();
  const quick = (p) => (p.setDefaultTimeout(8000), p);
  const open = async (opt = {}) => {
    const page = quick(await browser.newPage({ viewport: { width: 1600, height: 1000 }, ...opt }));
    await page.addInitScript(() => { localStorage.setItem("cut-splash-off", "1"); localStorage.setItem("cut-dock-tab", "chat"); });
    page.on("pageerror", (e) => { throw e; });
    await page.goto(`${info.url}/?token=${info.token}`);
    await page.locator(".draft").first().click({ timeout: 3000 }).catch(() => undefined); // 已经打开过的草稿会直接进入
    await page.waitForSelector("[data-media-id] img");
    await page.evaluate(() => document.querySelector(".modal-mask button, .hh-layer button[aria-label=关闭]")?.click());
    return page;
  };
  const page = await open();
  // 每一帧检查：标签不重叠、不出窗口
  await page.evaluate(() => {
    const log = (window.crewLog = { frames: 0, most: 0, overlaps: 0, outside: 0, roles: {}, fromCard: 0, thumbs: 0 });
    const seen = new Set();
    const tick = () => {
      requestAnimationFrame(tick);
      const cs = [...document.querySelectorAll(".crew-cursor")].filter((c) => c.style.transform);
      if (!cs.length) return;
      log.frames++; log.most = Math.max(log.most, cs.length); log.thumbs = Math.max(log.thumbs, document.querySelectorAll(".crew-thumb img").length);
      const b = cs.map((c) => c.querySelector(".crew-label").getBoundingClientRect());
      b.forEach((x, i) => {
        if (x.left < 0 || x.top < 0 || x.right > innerWidth || x.bottom > innerHeight) log.outside++;
        for (const y of b.slice(i + 1)) if (x.left < y.right - .5 && y.left < x.right - .5 && x.top < y.bottom - .5 && y.top < x.bottom - .5) log.overlaps++;
      });
      for (const c of cs) {
        log.roles[c.dataset.role] = getComputedStyle(c.querySelector(".crew-label")).backgroundColor;
        const key = c.dataset.crew + c.querySelector(".crew-label").textContent;
        if (c.dataset.role === "media" && c.dataset.phase === "travel" && !seen.has(key)) {
          seen.add(key);
          const at = c.querySelector("svg:last-of-type").getBoundingClientRect(), lib = document.querySelector("[data-crew-library]").getBoundingClientRect();
          if (at.left <= lib.right) log.fromCard++;
        }
      }
    };
    tick();
  });

  // ---- 1. 执行到一半停止：Esc ----
  const before = await content();
  let plan = await submit("按鼓点重排第 1 集");
  await api("POST", `/plans/${plan}/approve`, { cursors: 6, pace: 1 });
  await page.waitForSelector(".crew-label");
  await sleep(430); await page.screenshot({ path: join(shots, "AE-03-1-出发.jpg"), type: "jpeg", quality: 82 });
  await sleep(480); await page.screenshot({ path: join(shots, "AE-03-2-落点.jpg"), type: "jpeg", quality: 82 });
  await page.waitForFunction(() => document.querySelectorAll(".crew-cursor[data-phase=travel]").length >= 3);
  await sleep(350); await page.screenshot({ path: join(shots, "AE-03-3-第二轮.jpg"), type: "jpeg", quality: 82 });
  assert.notEqual(await content(), before, "这时应已写入一部分");
  await assert.rejects(ops(["add_marker", { atUs: 0 }]), /正在执行/);
  await page.keyboard.press("Escape");
  const stopped = await ended(plan);
  assert.equal(stopped.status, "stopped");
  assert.equal(stopped.error, "已停止，时间线已恢复");
  assert.equal(await content(), before, "停止后应与执行前一致");
  await sleep(400);
  assert.equal(await page.locator(".crew-cursor").count(), 0);
  await page.screenshot({ path: join(shots, "AE-03-4-停止后恢复.jpg"), type: "jpeg", quality: 82 });

  // ---- 2. 完整执行：事件证明时间重叠 ----
  events.length = 0;
  plan = await submit("按鼓点重排第 1 集");
  await api("POST", `/plans/${plan}/approve`, { cursors: 6, pace: 1 });
  assert.equal((await ended(plan)).status, "done");
  await sleep(300);
  const spans = {};
  for (const e of events) if (e.type === "plan.step" && e.data.planId === plan) {
    const s = (spans[e.data.index] ??= {});
    s[e.data.phase] = e.at; s.role = e.data.roleName; s.verb = e.data.verb; s.cursor = e.data.cursor;
  }
  const t0 = Math.min(...Object.values(spans).map((s) => s.travel));
  let most = 0;
  for (const s of Object.values(spans)) most = Math.max(most, Object.values(spans).filter((o) => o.travel <= s.travel && s.travel < o.land).length);
  console.log("步骤  光标  出发ms  写入ms  动作");
  for (const [i, s] of Object.entries(spans)) console.log(String(+i + 1).padStart(3), String(s.cursor + 1).padStart(5), String(s.travel - t0).padStart(7), String(s.land - t0).padStart(7), ` ${s.role} · ${s.verb}`);
  assert.equal(Object.keys(spans).length, 12);
  assert.ok(most >= 5, `最多同时 ${most} 个`);
  await api("POST", `/plans/${plan}/undo`);
  assert.equal(await content(), before, "整组一次撤销");

  const log = await page.evaluate(() => window.crewLog);
  console.log("最多同时", most, "个光标；界面逐帧", JSON.stringify(log));
  assert.ok(log.frames > 50 && log.most >= 5 && log.overlaps === 0 && log.outside === 0 && log.fromCard >= 3 && log.thumbs >= 1);

  // ---- 3. 执行中：不能拖动片段；滚动后暂停跟随 ----
  plan = await submit("执行中操作");
  await api("POST", `/plans/${plan}/approve`, { cursors: 1, pace: 1 });
  await page.waitForSelector(".crew-label");
  const box = await page.locator(".tl-scroll canvas").boundingBox();
  const zoom = await page.locator("[aria-label=时间线缩放]").inputValue();
  await page.keyboard.press("Control+=");
  assert.notEqual(await page.locator("[aria-label=时间线缩放]").inputValue(), zoom, "执行中可以缩放");
  await page.mouse.move(box.x + 120, box.y + 150); await page.mouse.down(); await page.mouse.move(box.x + 320, box.y + 150, { steps: 4 }); await page.mouse.up();
  await page.getByLabel("搜索素材").focus(); // 焦点在输入框里，Esc 同样要能停
  await page.keyboard.press("Escape");
  assert.equal((await ended(plan)).status, "stopped");
  assert.equal(await content(), before);

  // ---- 弹出菜单开着时 Esc 先关菜单，不停止执行 ----
  const menus = [
    ["Skill 列表", ".skill-pop", () => page.locator(".skill-btn").click()],
    ["引用素材", ".cadd-pop", () => page.locator(".cadd [aria-label=添加参考]").click()],
    ["时间线更多", ".hh-pop.tl-menu", () => page.locator(".tl-more button").click()],
    ["片段右键菜单", ".menu:not(.tl-menu)", async () => { const head = await page.locator(".tl-head", { hasText: "V1" }).boundingBox(); await page.mouse.click(box.x + 60, head.y + head.height / 2, { button: "right" }); }],
    ["导出队列", ".xq-pop", () => page.locator(".xq-btn").click()],
    ["账号菜单", ".avm-pop", () => page.locator(".avm-btn").click()],
  ];
  plan = await submit("菜单与 Esc");
  await api("POST", `/plans/${plan}/approve`, { cursors: 1, pace: 1 });
  await page.waitForSelector(".crew-label");
  await api("POST", `/plans/${plan}/pause`); // 暂停着也算执行中，菜单可以逐个试
  const status = async () => (await api("GET", `/plans?projectId=${id}`)).plans.find((p) => p.id === plan).status;
  // 6.9.22 起仅开放 MCP，对话输入框不显示，它的两个菜单也就打不开；重新开放后自动恢复检查
  const locked = await page.locator(".skill-btn").count() ? [] : ["Skill 列表", "引用素材"];
  if (locked.length) console.log("没有检查（界面已锁定）：", locked.join("、"));
  for (const [name, sel, open] of menus.filter((m) => !locked.includes(m[0]))) {
    await open();
    await page.locator(sel).first().waitFor();
    await page.keyboard.press("Escape");
    await page.waitForFunction((s) => !document.querySelector(s), sel, { timeout: 3000 }).catch(() => assert.fail(`${name}：Esc 没有关掉`));
    assert.ok(["running", "paused"].includes(await status()), `${name}：Esc 不该停止执行`);
  }
  await page.keyboard.press("Escape");
  assert.equal((await ended(plan)).status, "stopped", "菜单都关了，Esc 停止执行");
  assert.equal(await content(), before);
  console.log("Esc 先关菜单：", menus.map((m) => m[0]).filter((n) => !locked.includes(n)).join("、"));

  // ---- 4. 三种样式 ----
  const settings = await api("GET", "/settings");
  assert.deepEqual([settings.cursors, settings.pace, settings.cursorStyle], [6, 2, "arrow"]);
  for (const [style, w, h] of [["compact", 12, 16], ["crosshair", 19, 19], ["arrow", 19, 24]]) {
    await api("PUT", "/settings", { ...settings, cursorStyle: style });
    plan = await submit(style, steps.slice(0, 6));
    await api("POST", `/plans/${plan}/approve`, { cursors: 6, pace: 1 });
    await page.waitForSelector(`.crew[data-cursor-style=${style}] .crew-label`);
    const size = await page.locator(".crew-cursor > svg").first().evaluate((e) => [e.width.baseVal.value, e.height.baseVal.value]);
    assert.deepEqual(size, [w, h]);
    if (style !== "arrow") { await sleep(550); await page.screenshot({ path: join(shots, `AE-03-样式-${style}.jpg`), type: "jpeg", quality: 82 }); }
    await api("POST", `/plans/${plan}/stop`);
    await ended(plan);
  }
  // ---- 预览里压低音乐：主轨原声 0–20 秒，配乐到 30 秒 ----
  await page.evaluate(() => {
    const d = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, "volume");
    Object.defineProperty(HTMLMediaElement.prototype, "volume", { ...d, set(v) { if (this.tagName === "AUDIO") window.musicVolume = v; d.set.call(this, v); } });
    document.activeElement?.blur();
  });
  const volumeAt = async (sec) => {
    await page.keyboard.press("Home");
    for (let i = 0; i < sec; i++) await page.keyboard.press("Shift+ArrowRight");
    await page.evaluate(() => { window.musicVolume = undefined; });
    await page.waitForFunction(() => window.musicVolume !== undefined);
    return page.evaluate(() => window.musicVolume);
  };
  assert.equal(await volumeAt(5), 1);
  await ops(["mix_audio", { action: "duck", clipIds: [music] }]);
  await page.waitForFunction(() => window.musicVolume < 0.26);
  const loud = [await volumeAt(5), await volumeAt(25)];
  assert.ok(Math.abs(loud[0] - 10 ** (-12 / 20)) < 1e-3 && loud[1] === 1, `预览音量 ${loud}`);
  const { spans: voices } = await api("GET", `/projects/${id}/voice-spans`);
  assert.ok(voices.length === 1 && voices[0][0] === 0 && Math.abs(voices[0][1] - 20 * S) < 0.1 * S, JSON.stringify(voices));
  console.log("预览音量：人声处", loud[0].toFixed(3), "人声后", loud[1]);
  await api("POST", `/projects/${id}/undo`);
  await page.close();

  // ---- 5. 减少动态效果：光标直接在落点 ----
  const calm = await open({ reducedMotion: "reduce" });
  plan = await submit("减少动态效果", steps.slice(1, 5));
  await api("POST", `/plans/${plan}/approve`, { cursors: 4, pace: 1 });
  await calm.waitForFunction(() => document.querySelector(".crew-cursor")?.style.transform);
  const at = () => calm.locator(".crew-cursor").first().evaluate((e) => e.style.transform);
  const a = await at(); await sleep(250);
  assert.equal(await at(), a, "不应移动");
  assert.equal((await ended(plan)).status, "done");
  await api("POST", `/plans/${plan}/undo`);
  // 从界面点执行时，引擎也不再等待
  plan = await submit("直接写入", steps.slice(0, 8));
  await calm.locator("[data-stream] .plan-apply").first().click();
  const t = Date.now();
  await ended(plan);
  console.log("减少动态效果时 8 步用时", Date.now() - t, "ms");
  assert.ok(Date.now() - t < 900);
  console.log("浏览器验收通过");
} finally {
  await browser?.close();
  proc.kill();
  await sleep(200);
  rmSync(tmp, { recursive: true, force: true });
}
