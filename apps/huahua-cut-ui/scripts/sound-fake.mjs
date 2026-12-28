// 声音设计的假服务，只给界面走查用：挡在真的剪辑引擎前面，/api/cut/sound/* 自己答，其余原样转给引擎。
// 不进正式程序，也没有任何开关能让正式程序用到它。
// 用法：node scripts/sound-fake.mjs <引擎地址> <token> [端口]。打开「READY」后面的地址就是带假服务的剪辑软件。
// 走查脚本用 POST /__fake 改状态：{config:{…}, loggedIn, online, balance, speed, outcome:"done"|"partial"|"failed"|"needsPlace", raisePrice}
import http from "node:http";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";

const [ENGINE, TOKEN, PORT] = [process.argv[2], process.argv[3], +(process.argv[4] || 0)];
const up = new URL(ENGINE), KINDS = [["fx", "特殊音效", "sfx"], ["foley", "拟音", "sfx"], ["music", "音乐", "music"], ["voice", "人声", "dialogue"], ["ambience", "环境声", "ambience"]];
const DIR = fs.mkdtempSync(path.join(os.tmpdir(), "sound-fake-"));
const S = {
  loggedIn: true, online: true, balance: 1280e6, speed: 1, outcome: "done", raisePrice: false,
  config: { version: "v1", mode: "live", open: true, reason: "", minDesignUs: 4e6, minSplitUs: 2e6, maxUs: 60e6, baseMicros: 500000, splitMicros: 200000, splitOpen: true, discountPpm: 1000000,
    kinds: KINDS.map(([id, name], i) => ({ id, name, open: true, micros: [300000, 300000, 400000, 400000, 200000][i] })) },
};
const quotes = new Map(), jobs = new Map(), clipTag = new Map(), trackTag = new Map(), wrote = new Map(), designs = new Map();
const fail = (status, code, message) => Object.assign(new Error(message), { status, code });

const engine = async (method, p, body) => {
  const r = await fetch(ENGINE + p, { method, headers: { "Content-Type": "application/json", "X-Cut-Token": TOKEN }, body: body && JSON.stringify(body) }), j = await r.json();
  if (!r.ok) throw new Error(p + JSON.stringify(j));
  return j;
};
/** 引擎还不认识的两个标记，由这里补在回应里 */
const tag = (v) => {
  if (Array.isArray(v)) return v.forEach(tag);
  if (!v || typeof v !== "object") return;
  if (Array.isArray(v.clips) && trackTag.has(v.id)) v.soundKind = trackTag.get(v.id);
  if (v.mediaId && clipTag.has(v.id)) v.soundDesign = clipTag.get(v.id);
  if (Array.isArray(v.clipIds) && "locked" in v && v.over) { v.soundOverlaps = v.over; delete v.over; }
  if (Array.isArray(v.tracks) && Array.isArray(v.media) && v.id) v.soundDesigns = [...designs.values()].filter((d) => d.projectId === v.id);
  Object.values(v).forEach(tag);
};
const line = (micros, us) => Number((BigInt(micros) * BigInt(us) + 999999n) / 1000000n);
function price({ action, kinds, durationUs }) {
  const c = S.config, rate = (k) => c.kinds.find((x) => x.id === k).micros;
  const lines = action === "split" ? kinds.map((k) => ({ id: k, micros: line(c.splitMicros, durationUs) })) : [{ id: "base", micros: line(c.baseMicros, durationUs) }, ...kinds.map((k) => ({ id: k, micros: line(rate(k), durationUs) }))];
  const totalMicros = lines.reduce((n, l) => n + l.micros, 0);
  return { lines, totalMicros, payableMicros: Number((BigInt(totalMicros) * BigInt(c.discountPpm)) / 1000000n) };
}

/** 各类听起来、看起来都不一样 */
function sound(kind, seconds, seed) {
  const f = path.join(DIR, `${kind}-${seed}-${randomUUID().slice(0, 6)}.wav`), hit = (every, off, k) => `exp(-${k}*mod(t+${off},${every}))`;
  const e = {
    full: `0.5*(random(0)*2-1)*(0.45+0.35*pow(sin(1.9*t),2)+0.6*${hit(1.02, 0.6 + seed / 9, 9)})+0.12*sin(2*PI*110*t)`,
    fx: `0.9*(random(0)*2-1)*${hit(3.6, 2.8 + seed / 5, 2.4)}`, foley: `0.85*(random(0)*2-1)*${hit(0.92, 0.45 + seed / 9, 7)}`,
    music: `(0.28+0.2*pow(sin(1.8*t+${seed}),2))*(sin(2*PI*196*t)+0.5*sin(2*PI*294*t))`,
    voice: `0.6*(random(0)*2-1)*${hit(0.6, 0.1, 6)}*gt(mod(t,4.3),2.6)`, ambience: `0.3*(random(0)*2-1)*(0.8+0.2*sin(0.9*t))`,
  }[kind];
  execFileSync("ffmpeg", ["-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", `aevalsrc='${e.replaceAll(",", "\\,")}':d=${seconds}:s=48000`, f]);
  return f;
}

async function write(j) {
  const U = "/api/cut/projects/" + j.projectId, name = (k) => (k === "full" ? "完整音轨" : KINDS.find((x) => x[0] === k)[1]);
  const files = j.kinds.map((k) => sound(k, j.durationUs / 1e6, j.version)), before = (await engine("GET", U)).project;
  await engine("POST", U + "/media", { paths: files });
  const p = (await engine("GET", U)).project, media = files.map((f) => p.media.find((m) => m.path === f || m.name === path.basename(f)));
  let steps = 0;
  if (j.version > 1) { // 换掉同一批轨道上的内容
    const ops = j.kinds.map((k, i) => ({ type: "add_clip", args: { mediaId: media[i].id, trackId: before.tracks.find((t) => t.clips.some((c) => clipTag.get(c.id)?.designId === j.designId && clipTag.get(c.id).kind === k))?.id, startUs: j.startUs, durationUs: j.durationUs } }));
    const old = before.tracks.flatMap((t) => t.clips).filter((c) => clipTag.get(c.id)?.designId === j.designId).map((c) => c.id);
    const r = await engine("POST", U + "/ops", { label: "写入声音", ops: [{ type: "delete_clips", args: { clipIds: old } }, ...ops] });
    j.kinds.forEach((k, i) => clipTag.set(r.results[i + 1].clipIds[0], { designId: j.designId, version: j.version, kind: k }));
    steps = 1;
  } else {
    const t = await engine("POST", U + "/ops", { label: "写入声音", ops: j.kinds.map((k) => ({ type: "add_track", args: { kind: "audio", name: name(k), audioRole: k === "full" ? "sfx" : KINDS.find((x) => x[0] === k)[2] } })) });
    const quiet = (k) => (j.action === "split" ? true : j.kinds.length > 1 && k !== "full");
    const r = await engine("POST", U + "/ops", { label: "写入声音", ops: j.kinds.flatMap((k, i) => [{ type: "add_clip", args: { mediaId: media[i].id, trackId: t.results[i].trackId, startUs: j.startUs, durationUs: j.durationUs } }, ...(quiet(k) ? [{ type: "set_track", args: { trackId: t.results[i].trackId, muted: true } }] : [])]) });
    let n = 0;
    j.kinds.forEach((k, i) => { trackTag.set(t.results[i].trackId, k); clipTag.set(r.results[n].clipIds[0], { designId: j.designId, version: j.version, kind: k }); n += quiet(k) ? 2 : 1; });
    steps = 2;
  }
  j.tracks = media.map((m, i) => ({ kind: j.kinds[i], mediaId: m.id, durationUs: j.durationUs, volume: 1 }));
  const d = designs.get(j.designId) || { id: j.designId, projectId: j.projectId, action: j.action, startUs: j.startUs, durationUs: j.durationUs, versions: [] };
  d.current = j.version;
  d.versions.push({ version: j.version, kinds: j.kinds.filter((k) => k !== "full"), partial: S.outcome === "partial", tracks: j.tracks, createdAt: new Date().toISOString() });
  designs.set(j.designId, d);
  wrote.set(j.projectId, { rev: (await engine("GET", U)).project.rev, steps });
}

const nap = (s) => new Promise((ok) => setTimeout(ok, s * 1000));
async function run(j) {
  const plan = j.action === "split" ? [["read", 0.5], ["split", 4], ["write", 0.4]] : [["read", 0.5], ["generate", 4], ...(j.kinds.length > 1 ? [["split", 4]] : []), ["mix", 0.7], ["write", 0.4]];
  const total = plan.reduce((n, x) => n + x[1], 0);
  let done = 0;
  for (const [step, s] of plan) {
    j.step = step;
    for (let t = 0; t < s; t += 0.1) {
      j.percent = Math.min(95, Math.round(((done + t) / total) * 100));
      while (S.hold && j.step === S.hold.step && j.percent >= S.hold.percent) await nap(0.05);
      await nap(0.1 / S.speed);
      if (S.outcome === "failed" && step === "generate" && t > s / 2) { S.balance += j.payableMicros; return Object.assign(j, { step: "failed", chargedMicros: 0, balanceMicros: S.balance, error: { code: "failed", message: "这次没有生成出可用的声音，积分已全部退回" } }); }
    }
    done += s;
  }
  if (S.outcome === "partial" && j.kinds.length > 1) j.kinds = ["full"];
  if (S.outcome === "needsPlace") return Object.assign(j, { step: "needsPlace", percent: 100, chargedMicros: j.payableMicros, balanceMicros: S.balance, error: { code: "moved", message: "原来的片段已经改动，声音先存进了素材库" } });
  await finish(j);
}
async function finish(j) {
  await write(j);
  const base = j.lines.find((l) => l.id === "base")?.micros || 0;
  j.chargedMicros = S.outcome === "partial" ? base : j.payableMicros;
  S.balance += j.payableMicros - j.chargedMicros;
  Object.assign(j, { step: S.outcome === "partial" ? "partial" : "done", percent: 100, estimated: false, balanceMicros: S.balance, ...(S.outcome === "partial" ? { error: { code: "split_failed", message: "分轨没拆成" } } : {}) });
}
const show = ({ lines, kinds, picked, ...j }) => ({ ...j, kinds: picked });

async function sound_(req, url, a) {
  const p = url.pathname.slice("/api/cut/sound".length);
  if (p === "/config") return { ...S.config, loggedIn: S.loggedIn, online: S.online, balanceMicros: S.loggedIn && S.online ? S.balance : null, ...(S.loggedIn && S.online ? {} : { open: false }) };
  if (!S.online) throw fail(503, "offline", "连不上花花服务，检查网络后再试");
  if (!S.loggedIn) throw fail(401, "login", "请先在花花工具箱里登录");
  if (req.method === "GET" && p === "/jobs") return { items: [...jobs.values()].filter((j) => j.projectId === url.searchParams.get("projectId")).map(show) };
  const [, id, act] = /^\/jobs\/([^/]+)(\/place)?$/.exec(p) || [];
  if (id && !act) return show(jobs.get(id) || (() => { throw fail(404, "not_found", "没有这个任务"); })());
  if (act) { const j = jobs.get(id); j.startUs = a.startUs; S.outcome = "done"; j.step = "write"; await finish(j); return show(j); }
  if (p === "/quote") {
    if (S.raisePrice) { S.raisePrice = false; S.config.baseMicros += 100000; S.config.version += "x"; }
    const startUs = Math.round(a.startUs), durationUs = Math.round(a.endUs - a.startUs), q = { quoteId: randomUUID(), ...price({ ...a, durationUs }), balanceMicros: S.balance, tracks: a.action === "split" || a.kinds.length === 1 ? a.kinds.length : a.kinds.length + 1, expiresAt: new Date(Date.now() + 3e5).toISOString(), configVersion: S.config.version, startUs, durationUs };
    quotes.set(q.quoteId, { ...q, action: a.action, kinds: a.kinds });
    return q;
  }
  if (p === "/jobs") {
    const old = [...jobs.values()].find((j) => j.requestId === a.requestId);
    if (old) return show(old);
    const q = quotes.get(a.quoteId);
    if (!q) throw fail(409, "quote_expired", "报价已过期，请重新核对");
    if (q.configVersion !== S.config.version || S.refusePrice) { S.refusePrice = false; throw fail(409, "price_changed", "价格刚刚变了，请重新确认"); }
    const busy = [...jobs.values()].find((j) => j.projectId === a.projectId && j.action === q.action && !["done", "partial", "failed", "needsPlace"].includes(j.step) && j.startUs < q.startUs + q.durationUs && q.startUs < j.startUs + j.durationUs);
    if (busy && !a.confirmDuplicate) throw Object.assign(fail(409, "same_running", "这一段正在生成，没有重复下单，也没有再扣积分"), { jobId: busy.jobId });
    if (S.balance < q.payableMicros) throw fail(402, "insufficient", "积分不足");
    quotes.delete(a.quoteId);
    S.balance -= q.payableMicros;
    const designId = a.replaceDesignId || randomUUID(), version = 1 + [...jobs.values()].filter((j) => j.designId === designId).length;
    const kinds = q.action === "design" && q.kinds.length > 1 ? ["full", ...q.kinds] : q.kinds;
    const j = { jobId: randomUUID(), requestId: a.requestId, projectId: a.projectId, designId, version, action: q.action, startUs: q.startUs, durationUs: q.durationUs, step: "read", percent: 0, estimated: true, tracks: null, payableMicros: q.payableMicros, chargedMicros: 0, balanceMicros: S.balance, lines: q.lines, kinds, picked: q.kinds };
    jobs.set(j.jobId, j);
    run(j).catch((e) => Object.assign(j, { step: "failed", error: { code: "fake", message: String(e.message).slice(0, 200) } }));
    return show(j);
  }
  if (p === "/versions") {
    const U = "/api/cut/projects/" + a.projectId, P = (await engine("GET", U)).project, d = designs.get(a.designId), want = d.versions.find((v) => v.version === a.version).tracks, old = P.tracks.flatMap((t) => t.clips.map((c) => ({ t, c }))).filter((x) => clipTag.get(x.c.id)?.designId === a.designId);
    const list = want.map((w) => ({ w, o: old.find((x) => clipTag.get(x.c.id).kind === w.kind) })).filter((x) => x.o);
    const r = await engine("POST", U + "/ops", { label: `换成第 ${a.version} 版`, ops: [{ type: "delete_clips", args: { clipIds: old.map((x) => x.c.id) } }, ...list.map(({ w, o }) => ({ type: "add_clip", args: { mediaId: w.mediaId, trackId: o.t.id, startUs: o.c.startUs, durationUs: o.c.durationUs } }))] });
    list.forEach(({ w }, i) => clipTag.set(r.results[i + 1].clipIds[0], { designId: a.designId, version: a.version, kind: w.kind }));
    d.current = a.version;
    return engine("GET", U);
  }
  if (p === "/relabel") {
    const U = "/api/cut/projects/" + a.projectId, P = (await engine("GET", U)).project, t = P.tracks.find((t) => t.clips.some((c) => c.id === a.clipId)), k = KINDS.find((x) => x[0] === a.kind);
    await engine("POST", U + "/ops", { label: "改类别", ops: [{ type: "set_track", args: { trackId: t.id, name: k[1], audioRole: k[2] } }] });
    trackTag.set(t.id, a.kind); clipTag.set(a.clipId, { ...clipTag.get(a.clipId), kind: a.kind });
    return engine("GET", U);
  }
  if (p === "/recharge") return S.recharged = true, { ok: true };
  throw fail(404, "not_found", "没有这个接口");
}

const read = (req) => new Promise((ok) => { const b = []; req.on("data", (d) => b.push(d)).on("end", () => ok(Buffer.concat(b))); });
const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://x"), body = await read(req);
  const send = (status, v) => { tag(v); const b = Buffer.from(JSON.stringify(v)); res.writeHead(status, { "Content-Type": "application/json; charset=utf-8", "Content-Length": b.length }).end(b); };
  try {
    if (url.pathname === "/__fake") {
      const { config, ...rest } = JSON.parse(body.toString() || "{}");
      Object.assign(S, rest); Object.assign(S.config, config);
      if (config) S.config.version += "+";
      return send(200, { ...S, jobs: [...jobs.values()].map(show) });
    }
    if (url.pathname.startsWith("/api/cut/sound/")) return send(200, await sound_(req, url, body.length ? JSON.parse(body) : {}));
    const undo = /^\/api\/cut\/projects\/([^/]+)\/undo$/.exec(url.pathname), w = undo && wrote.get(undo[1]);
    if (w && w.steps > 1 && (await engine("GET", "/api/cut/projects/" + undo[1])).project.rev === w.rev) { wrote.delete(undo[1]); for (let i = 1; i < w.steps; i++) await engine("POST", url.pathname); }
  } catch (e) {
    return send(e.status || 500, { error: e.message, code: e.code || "fake", ...(e.jobId ? { jobId: e.jobId } : {}) });
  }
  const headers = { ...req.headers, host: up.host, ...(req.headers.origin ? { origin: up.origin } : {}) };
  delete headers.referer;
  const out = http.request({ host: up.hostname, port: up.port, method: req.method, path: req.url, headers }, async (r) => {
    if (/application\/json/.test(r.headers["content-type"] || "") && /\/projects\//.test(url.pathname) && clipTag.size) {
      const v = JSON.parse((await read(r)).toString());
      if (url.pathname.endsWith("/echoes")) {
        const T = (await engine("GET", url.pathname.replace(/\/echoes$/, ""))).project.tracks.filter((t) => !t.muted), on = (full) => T.flatMap((t) => t.clips.filter((c) => clipTag.has(c.id) && (clipTag.get(c.id).kind === "full") === full).map((c) => ({ t, c })));
        v.over = on(true).flatMap(({ c }) => { const o = on(false).filter((x) => clipTag.get(x.c.id).designId === clipTag.get(c.id).designId); return o.length ? [{ designId: clipTag.get(c.id).designId, source: c.id, clipIds: o.map((x) => x.c.id), trackIds: o.map((x) => x.t.id), text: "完整音轨和分轨同时开着，声音会叠在一起" }] : []; });
      }
      return send(r.statusCode, v);
    }
    res.writeHead(r.statusCode, r.headers);
    r.pipe(res);
    res.on("close", () => r.destroy());
  });
  out.on("error", () => res.destroy());
  out.end(body);
});
server.listen(PORT, "127.0.0.1", () => console.log(`READY http://127.0.0.1:${server.address().port}`));
process.on("exit", () => fs.rmSync(DIR, { recursive: true, force: true }));
for (const s of ["SIGINT", "SIGTERM"]) process.on(s, () => process.exit(0));
