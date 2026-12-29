// mcp-stream.mjs 用的工具：起引擎、造素材、真实 MCP 客户端（stdio / HTTP）、逐帧记录界面。
import { execFile, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { createConnection, createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { promisify } from "node:util";

const { chromium } = createRequire(import.meta.url)("playwright");
export const S = 1e6;
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export async function until(what, fn, ms = 15000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(20)) {
    const v = await fn();
    if (v) return v;
  }
  throw new Error("等不到：" + what);
}

const two = (n) => String(n).padStart(2, "0");
export const SHOTS = Array.from({ length: 12 }, (_, i) => "镜" + two(i + 1));
export const OVERLAYS = Array.from({ length: 4 }, (_, i) => "空镜" + two(i + 1));
export const SFX = Array.from({ length: 6 }, (_, i) => "音效" + two(i + 1));

/** 第 i 个素材的纯色 */
export const colorOf = (i) => ((i * 2654435 + 4210752) % 0xffffff).toString(16).padStart(6, "0");

/** 素材都很短，几个 ffmpeg 同时跑 */
async function makeMedia(dir) {
  const ff = (...a) => promisify(execFile)("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", ...a]);
  const video = (name, i) => ff("-f", "lavfi", "-i", `color=c=0x${colorOf(i)}:s=180x320:r=10:d=5`,
    "-f", "lavfi", "-i", `sine=frequency=${220 + i * 30}:duration=5`, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", join(dir, name + ".mp4"));
  const jobs = [...SHOTS, ...OVERLAYS].map((n, i) => () => video(n, i));
  SFX.forEach((n, i) => jobs.push(() => ff("-f", "lavfi", "-i", `sine=frequency=${500 + i * 90}:duration=2`, join(dir, n + ".wav"))));
  jobs.push(() => ff("-f", "lavfi", "-i", "sine=frequency=140:duration=60", join(dir, "配乐.wav")));
  await Promise.all(Array.from({ length: 4 }, async () => { for (let j; (j = jobs.shift());) await j(); }));
  return [...SHOTS.map((n) => n + ".mp4"), ...OVERLAYS.map((n) => n + ".mp4"), ...SFX.map((n) => n + ".wav"), "配乐.wav"].map((f) => join(dir, f));
}

export async function boot(engine, ui) {
  const tmp = mkdtempSync(join(tmpdir(), "mcp-stream-")), data = join(tmp, "data"), dir = join(tmp, "media");
  mkdirSync(dir);
  const media = await makeMedia(dir);
  const proc = spawn(engine, ["--data", data, "--ui", ui, "--addr", "127.0.0.1:0"], { stdio: "ignore", env: { ...process.env, HUAHUA_CUT_CLOUD_URL: "http://127.0.0.1:9" } });
  const info = await until("引擎启动", () => { try { return JSON.parse(readFileSync(join(data, "engine.json"), "utf8")); } catch { return undefined; } });
  const api = async (method, path, body) => {
    const r = await fetch(info.url + "/api/cut" + path, { method, headers: { Authorization: "Bearer " + info.token, "Content-Type": "application/json" }, body: body && JSON.stringify(body) });
    const j = await r.json();
    if (!r.ok) throw Object.assign(new Error(j.error), { status: r.status });
    return j;
  };
  const settings = { ...(await api("GET", "/settings")), soundMode: "local", editingSkill: "manju-bilingual", requirePlanApproval: false };
  await api("PUT", "/settings", settings);
  return { tmp, data, media, proc, info, api, settings, engine, close: async () => { proc.kill(); await sleep(150); rmSync(tmp, { recursive: true, force: true }); } };
}

// ---------- MCP 客户端 ----------

const unwrap = (r) => {
  const text = r.content?.[0]?.text ?? "";
  if (r.isError) throw new Error(text);
  try { return JSON.parse(text); } catch { return text; }
};

/** 逐行 JSON-RPC 的 stdio 客户端，和编程工具连花花剪辑的方式一样：启动 cut-engine mcp-stdio */
async function stdioClient(env, name) {
  const child = spawn(env.engine, ["mcp-stdio"], { stdio: ["pipe", "pipe", "ignore"], env: { ...process.env, HUAHUA_CUT_DATA: env.data } });
  const waiting = new Map();
  createInterface({ input: child.stdout }).on("line", (line) => { const m = JSON.parse(line); waiting.get(m.id)?.(m); waiting.delete(m.id); });
  let id = 0;
  const send = (m) => child.stdin.write(JSON.stringify({ jsonrpc: "2.0", ...m }) + "\n");
  return wrap(name, (method, params) => { const n = ++id; const p = new Promise((r) => waiting.set(n, r)); send({ id: n, method, params }); return Object.assign(p, { id: n }); }, send, () => child.kill());
}

async function httpClient(env, name) {
  let id = 0, sid;
  const post = async (m) => {
    const r = await fetch(env.info.url + "/mcp", { method: "POST", headers: { Authorization: "Bearer " + env.info.token, "Content-Type": "application/json", Accept: "application/json, text/event-stream", ...(sid ? { "Mcp-Session-Id": sid } : {}) }, body: JSON.stringify({ jsonrpc: "2.0", ...m }) });
    sid ??= r.headers.get("mcp-session-id");
    return r.status === 202 ? undefined : r.json();
  };
  return wrap(name, (method, params) => { const n = ++id; return Object.assign(post({ id: n, method, params }), { id: n }); }, post, () => undefined);
}

async function wrap(name, request, notify, close) {
  await request("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name, version: "1" } });
  await notify({ method: "notifications/initialized" });
  return { call: async (tool, args) => { const m = await request("tools/call", { name: tool, arguments: args }); if (m.error) throw new Error(m.error.message); return unwrap(m.result); }, request, notify, close };
}

/** MCP_SDK 指向装了 @modelcontextprotocol/sdk 的目录时，改用官方客户端 */
async function sdkClient(kind, env, name) {
  const from = join(process.env.MCP_SDK, "node_modules/@modelcontextprotocol/sdk/dist/esm/client");
  const { Client } = await import(join(from, "index.js"));
  const transport = kind === "stdio"
    ? new (await import(join(from, "stdio.js"))).StdioClientTransport({ command: env.engine, args: ["mcp-stdio"], env: { ...process.env, HUAHUA_CUT_DATA: env.data } })
    : new (await import(join(from, "streamableHttp.js"))).StreamableHTTPClientTransport(new URL(env.info.url + "/mcp"), { requestInit: { headers: { Authorization: "Bearer " + env.info.token } } });
  const c = new Client({ name, version: "1" });
  await c.connect(transport);
  return { call: async (tool, args) => unwrap(await c.callTool({ name: tool, arguments: args })), close: () => c.close() };
}

export const connect = (kind, env, name) => (process.env.MCP_SDK ? sdkClient(kind, env, name) : kind === "stdio" ? stdioClient(env, name) : httpClient(env, name));

// ---------- 界面 ----------

/** 打开界面并逐帧记录：几个光标、几个在移动、每段文字第一次画到时间线上的时刻 */
/** slowEvents：事件流晚这么多毫秒才连上，模拟界面刚打开的那一刻 */
export async function openUI(env, { width = 1600, height = 1000, scale = 1, url = env.info.url, slowEvents = 0 } = {}) {
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: scale });
  page.setDefaultTimeout(8000);
  const errors = [];
  if (slowEvents) await page.route("**/api/cut/events*", async (r) => { await sleep(slowEvents); await r.continue(); });
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(() => {
    localStorage.setItem("cut-splash-off", "1");
    window.rec = { frames: [], paints: {}, at: {}, seen: {}, lands: [], views: [], stage: [] };
    window.vt = []; // 细账，设 TRACE=1 时打印
    let frame = 0; // 屏幕刷新到第几次
    // 引擎每次写入的时刻
    const Real = window.EventSource;
    window.EventSource = class extends Real {
      constructor(...a) { super(...a); this.addEventListener("message", (m) => { const ev = JSON.parse(m.data); if (ev.type === "mcp.step" || ev.type === "plan.patch") window.rec.lands.push(ev.at); window.vt.push([Date.now(), "收到", ev.type, ev.label || ev.data?.status || "", "写入@" + ev.at, "版本" + ev.rev, "第" + frame + "帧"]); }); }
    };
    // 认时间线上画了哪几段，靠的是片段上的名字。缩得小时名字会截断成「…」，分不清是哪一段，
    // 所以只在时间线的画布上让名字永远「放得下」：片段画没画、什么时候画都不受影响，每一段都认得出。
    const mine = /^(镜|空镜|音效|配乐|Line|对白|标题)/, onTimeline = (c) => c.isConnected && !!c.closest(".tl-scroll");
    const f = CanvasRenderingContext2D.prototype.fillText, m = CanvasRenderingContext2D.prototype.measureText;
    CanvasRenderingContext2D.prototype.measureText = function (t) { return mine.test(t) && onTimeline(this.canvas) ? { width: -1e6 } : m.call(this, t); };
    CanvasRenderingContext2D.prototype.fillText = function (t, ...a) {
      if (mine.test(t) && onTimeline(this.canvas)) { const n = t.replace(/\.\w+$/, ""); if (!window.rec.paints[n]) window.vt.push([Date.now(), "画出", n, "x=" + Math.round(a[0]), "第" + frame + "帧", "滚到" + Math.round(document.querySelector(".tl-scroll").scrollLeft)]); window.rec.paints[n] ??= Date.now(); window.rec.at[n] ??= frame; }
      if (mine.test(t) && onTimeline(this.canvas)) { // 画布上下滚出去的行照样会画，真正落在视野里才算看得见
        const n = t.replace(/\.\w+$/, ""), k = this.getTransform(), y = (k.d * a[1] + k.f) / k.a, x = (k.a * a[0] + k.e) / k.a;
        if (window.rec.seen[n] === undefined && y > 27 && y < this.canvas.clientHeight && x < this.canvas.clientWidth) { window.rec.seen[n] = frame; window.vt.push([Date.now(), "看见", n, "第" + frame + "帧", "上下滚到" + document.querySelector(".tl-scroll").scrollTop]); }
      }
      return f.call(this, t, ...a);
    };
    // 视频元素什么时候开始读、什么时候能看：设 TRACE=1 时打印，查画面为什么来得晚
    const make = Document.prototype.createElement, ids = window.vt;
    let no = 0;
    Document.prototype.createElement = function (tag, ...a) {
      const el = make.call(this, tag, ...a);
      if (tag === "video") { const id = "v" + ++no; for (const e of ["loadstart", "loadedmetadata", "loadeddata", "seeking", "seeked", "emptied", "error"]) el.addEventListener(e, () => ids.push([Date.now(), id, e, el.currentTime.toFixed(2), (el.getAttribute("src") || "").slice(-24)])); }
      return el;
    };
    // 播放器正中间的颜色，变了才记
    const eye = Object.assign(document.createElement("canvas"), { width: 1, height: 1 }).getContext("2d", { willReadFrequently: true });
    const look = () => {
      const stage = document.querySelector(".stagebox canvas");
      if (!stage) return;
      eye.drawImage(stage, stage.width / 2, stage.height * 0.3, 1, 1, 0, 0, 1, 1);
      const rgb = [...eye.getImageData(0, 0, 1, 1).data.slice(0, 3)].join();
      if (window.rec.stage.at(-1)?.[1] !== rgb) window.rec.stage.push([Date.now(), rgb]);
    };
    const tick = () => {
      requestAnimationFrame(tick);
      frame++;
      look();
      const cs = [...document.querySelectorAll(".crew-cursor")];
      const last = window.rec.frames.at(-1);
      const moving = cs.filter((c) => c.dataset.phase === "travel" && c.style.transform);
      const row = [Date.now(), cs.length, moving.length, [...new Set(moving.map((c) => c.querySelector(".crew-label")?.textContent))].join("|")];
      const view = document.querySelector(".tl-scroll"), zoom = document.querySelector("[aria-label=时间线缩放]")?.value;
      const at = `${Math.round(Math.exp(zoom) * 10) / 10}px/s@${Math.round(view?.scrollLeft)}`;
      if (window.rec.views.at(-1)?.[1] !== at) window.rec.views.push([Date.now(), at]);
      if (!last || last[1] !== row[1] || last[2] !== row[2] || last[3] !== row[3]) window.rec.frames.push(row);
    };
    tick();
  });
  await page.goto(`${url}/?token=${env.info.token}`);
  await page.waitForSelector(".topbar");
  const reset = () => page.evaluate(() => { window.rec.frames = []; window.rec.paints = {}; window.rec.at = {}; window.rec.seen = {}; window.rec.lands = []; window.rec.views = []; window.rec.stage = []; });
  const record = () => page.evaluate(() => window.rec);
  return { browser, page, errors, reset, record, close: () => browser.close() };
}

/** 界面和引擎之间的一段线，可以拔掉再插上 */
export async function wire(env) {
  const target = new URL(env.info.url), socks = new Set();
  let cut = false;
  const server = createServer((a) => {
    if (cut) return a.destroy();
    const b = createConnection(Number(target.port), target.hostname);
    for (const s of [a, b]) { socks.add(s); s.on("error", () => undefined); s.on("close", () => { socks.delete(s); a.destroy(); b.destroy(); }); }
    a.pipe(b); b.pipe(a);
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return { url: `http://127.0.0.1:${server.address().port}`, async unplug(ms) { cut = true; for (const s of socks) s.destroy(); await sleep(ms); cut = false; }, close: () => { cut = true; for (const s of socks) s.destroy(); server.close(); } };
}

/** 每一秒：最多几个光标、几个在移动、新出现了哪些片段 */
export function perSecond(rec, t0) {
  const rows = [];
  const at = (t) => (rows[Math.max(0, Math.floor((t - t0) / 1000))] ??= { cursors: 0, moving: 0, clips: [] });
  for (const [t, n, m] of rec.frames) { const r = at(t); r.cursors = Math.max(r.cursors, n); r.moving = Math.max(r.moving, m); }
  for (const [text, t] of Object.entries(rec.paints).sort((a, b) => a[1] - b[1])) at(t).clips.push(`${text}@${t - t0}`);
  return Array.from(rows, (r, i) => ({ 秒: i, 光标: r?.cursors ?? 0, 移动中: r?.moving ?? 0, 新片段: r?.clips.join(" ") ?? "" }));
}

/** 同一帧里最多一起冒出来几段。按屏幕刷新的次数算，不按毫秒猜：机器忙时一帧可以很长 */
export function burst(rec, which = "at") {
  const n = {};
  for (const f of Object.values(rec[which])) n[f] = (n[f] || 0) + 1;
  return Math.max(...Object.values(n));
}

/** 引擎相邻两次写入最少隔多少毫秒 */
export const closest = (rec) => Math.min(...rec.lands.map((t, i) => (i ? t - rec.lands[i - 1] : Infinity)));

// ---------- 短剧 ----------

/** 约 40 步的双语短剧：12 个镜头、4 段空镜、10 组双语字幕、6 条音效、配乐、标题 */
export function drama(mid) {
  const out = { 镜头: [], 字幕: [], 声音: [] };
  SHOTS.forEach((n) => out.镜头.push(["放" + n, "add_clip", { mediaId: mid(n), inUs: S / 2, durationUs: 4 * S }]));
  OVERLAYS.forEach((n, i) => out.镜头.push(["盖" + n, "add_overlay", { mediaId: mid(n), startUs: (4 + i * 11) * S, durationUs: 2 * S }]));
  out.字幕.push(["片名", "add_text", { text: "标题 归来", startUs: 0, durationUs: 3 * S, y: 0.4 }]);
  for (let i = 0; i < 6; i++) out.字幕.push([`写对白 ${i + 1}`, "add_text", { text: "对白" + two(i + 1), startUs: (4 + i * 7) * S, durationUs: 3 * S }]);
  out.字幕.push(["写双语字幕", "set_captions", { replace: true, cues: Array.from({ length: 12 }, (_, i) => ({ startUs: i * 4 * S + S / 2, durationUs: 3 * S, text: "Line " + two(i + 1) })) }]);
  out.声音.push(["铺配乐", "add_clip", { mediaId: mid("配乐"), startUs: 0, durationUs: 48 * S }]);
  SFX.forEach((n, i) => out.声音.push(["放" + n, "add_clip", { mediaId: mid(n), startUs: (3 + i * 7) * S, durationUs: 1.5 * S }]));
  for (let i = 0; i < 8; i++) out.声音.push([`标记 ${i + 1}`, "add_marker", { atUs: i * 5 * S, label: "落点" + (i + 1) }]);
  return out;
}
export const toOps = (rows) => rows.map(([, type, args]) => ({ type, args }));
export const toSteps = (rows, group) => rows.map(([label, type, args]) => ({ label, group, op: { type, args } }));

/** 去掉编号和时间后的全部内容：编号按出现先后改成序号，引用关系仍可比 */
export function canonical(p) {
  const { id: _, name: _n, rev: _r, updatedAt: _u, createdAt: _c, cover: _v, ...rest } = p;
  rest.media = p.media.map(({ addedAt: _a, ...m }) => m); // 导入的时刻，两份草稿本来就不同
  const names = new Map();
  const s = JSON.stringify({ ...rest, media: rest.media.map((m) => ({ ...m, id: "m:" + m.name })), markers: [...(rest.markers ?? [])].sort((a, b) => a.atUs - b.atUs) });
  const media = new Map(p.media.map((m) => [m.id, "m:" + m.name]));
  return s.replace(/"([a-z]{1,8}_[0-9a-z_]{6,})"/g, (_m, id) => { if (!names.has(id)) names.set(id, media.get(id) ?? "#" + names.size); return `"${names.get(id)}"`; });
}
