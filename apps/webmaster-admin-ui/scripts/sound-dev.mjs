/* 开发和走查用：每次走查前重启它，改过的设置会留在内存里。
 * 起一个只监听 127.0.0.1 的站点，声音设计的后台接口用内存假数据，其余 /api 转给真的 core-engine。
 *   node scripts/sound-dev.mjs [端口=5191] [core-engine 地址=http://127.0.0.1:18661] [--empty]
 * 加 --sound=http://127.0.0.1:8799：声音设计接口改为转给 cmd/sound-mock（真任务库和流程）。
 * 不参与构建，不进安装包。--empty：什么都没配置、没有订单。 */
import http from "node:http";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

const args = process.argv.slice(2);
const empty = args.includes("--empty");
const mock = args.find((a) => a.startsWith("--sound="))?.slice(8);
const [port = 5191, core = "http://127.0.0.1:18661"] = args.filter((a) => !a.startsWith("--"));
const NEXT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../webmaster-admin/next");
const KINDS = ["fx", "foley", "music", "voice", "ambience"];
const users = [
  { id: "u_1", username: "siteadmin", displayName: "站长" },
  { id: "u_2", username: "huahua", displayName: "花花" },
  { id: "u_3", username: "test01", displayName: "测试一号" },
  { id: "u_4", username: "test02", displayName: "测试二号" },
];
const price = { fx: 0.3, foley: 0.3, music: 0.4, voice: 0.4, ambience: 0.2 };
let rev = 1;
let billing = true;
const secrets = { apiKey: empty ? "" : "x", accessKey: empty ? "" : "x", secretKey: empty ? "" : "x" };
let cfg = {
  mode: empty ? "off" : "test",
  testerIds: empty ? [] : ["u_1", "u_3"],
  model: empty ? "" : "seed-audio-test",
  bucket: empty ? "" : "huahua-sound-tmp",
  baseMicros: empty ? null : 500000,
  splitMicros: empty ? null : 200000,
  splitOpen: !empty,
  kinds: Object.fromEntries(KINDS.map((k) => [k, { open: !empty, micros: empty ? null : price[k] * 1e6 }])),
  cost: { generateYuanPerMin: 6, splitYuanPerMin: 0.35 },
};
const view = () => {
  const { testerIds, bucket, ...rest } = cfg;
  return { version: "v" + rev, ...rest, testers: testerIds.map((id) => users.find((u) => u.id === id)).filter(Boolean), hasKey: !!secrets.apiKey, storage: { bucket, hasKey: !!secrets.accessKey }, missing: billing ? [] : [{ code: "billing", message: "服务器没有开启积分扣费" }], warnings: billing ? [] : ["服务器现在没有开启积分计费"] };
};
const line = (id, sec) => ({ id, micros: Math.round((id === "base" ? 0.5 : id === "split" ? 0.2 : price[id]) * sec * 1e6) });
// 第一单的人声是空的：不交付、不收费
const silent = (o) => ({ ...o, empty: ["voice"], tracks: o.tracks.filter((t) => t.kind !== "voice"), chargedMicros: o.chargedMicros - line("voice", o.durationUs / 1e6).micros });
const orders = empty
  ? []
  : Array.from({ length: 47 }, (_, i) => {
      const sets = [KINDS, ["music"], ["foley", "ambience"], ["fx", "voice"], ["fx", "foley", "music"]];
      const kinds = sets[i % 5];
      const sec = [9.96, 15, 8, 22.4, 31.5][i % 5];
      const action = i % 7 === 6 ? "split" : "design";
      const status = i === 3 ? "splitting" : i % 5 === 2 ? "failed" : i % 11 === 8 ? "partial" : "ready";
      const lines = action === "split" ? kinds.map((k) => ({ id: k, micros: line("split", sec).micros })) : ["base", ...kinds].map((k) => line(k, sec));
      const total = lines.reduce((n, l) => n + l.micros, 0);
      const held = i % 4 === 1 ? Math.ceil(total * 0.9) : total;
      const charged = status === "ready" ? held : status === "partial" ? lines[0].micros : 0;
      const done = status === "ready" ? [...(action === "design" ? ["full"] : []), ...(kinds.length > 1 || action === "split" ? kinds : [])] : status === "partial" ? ["full"] : [];
      const u = users[i % 4];
      const review = i % 15 === 12;
      return {
        jobId: "snd_" + String(9000 - i), requestId: "req_" + (5000 - i), action, kinds, durationUs: sec * 1e6, status, startedMs: 0, expectedMs: 0,
        tracks: done.map((kind) => ({ kind, durationUs: sec * 1e6, bytes: 1, sha256: "" })), lines, reservedMicros: held, chargedMicros: charged,
        error: status === "failed" ? { code: "failed", message: review ? "生成结果不确定，积分已全部退回" : "这段画面没有生成成功，积分已全部退回" } : undefined,
        createdMs: Date.now() - i * 5.3e6 - 6e5, userId: u.id, username: u.username, costYuanE6: status === "failed" && !review ? 0 : Math.round((sec / 60) * (action === "split" ? 0 : 6) * 1e6 + (sec / 60) * 0.35 * 1e6 * (kinds.length > 1 ? kinds.length : 0)), needsReview: review,
      };
    }).map((o, i) => (i === 0 ? silent(o) : o));

const send = (res, code, body) => (res.writeHead(code, { "Content-Type": "application/json", "Cache-Control": "no-store" }), res.end(JSON.stringify(body)));
const fail = (res, code, id, message) => send(res, code, { error: { code: id, message } });
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

async function sound(req, res, url, body) {
  const p = url.pathname.replace("/api/v1/cut/admin/sound", "");
  const q = url.searchParams;
  if (p === "/config" && req.method === "GET") return send(res, 200, view());
  if (p === "/config" && req.method === "PUT") {
    const b = JSON.parse(body);
    if (b.version !== "v" + rev) return fail(res, 409, "version_conflict", "设置已被别人改过");
    if (b.mode === "live" && !b.confirmLive) return fail(res, 400, "confirm_required", "切到正式运营要再确认一次");
    if (b.apiKey) secrets.apiKey = "x";
    if (b.storage.accessKey) secrets.accessKey = "x";
    const { version: _v, apiKey: _a, confirmLive: _c, storage, missing: _m, warnings: _w, ...rest } = b;
    cfg = { ...cfg, ...rest, bucket: storage.bucket };
    rev++;
    return send(res, 200, view());
  }
  // 只给走查用：假装别人改了一次
  if (p === "/_bump") return rev++, send(res, 200, {});
  // 只给走查用：切换服务器有没有开积分扣费
  if (p === "/_billing") return (billing = !billing), send(res, 200, {});
  if (p === "/check") {
    await wait(300);
    return send(res, 200, JSON.parse(body).target === "seed" ? { ok: true, checked: ["密钥格式", "接口能连上"], skipped: ["是否开通了模型"], message: "" } : { ok: true, checked: ["桶存在", "权限是私有", "能写入和删除"], skipped: [], message: "" });
  }
  if (p === "/users") return send(res, 200, { items: users.filter((u) => (u.username + u.displayName + u.id).includes(q.get("q") || "")) });
  if (p === "/orders") {
    const st = q.get("state");
    const list = orders.filter((o) => !st || (st === "failed" ? o.status === "failed" : o.needsReview));
    const at = q.get("before") ? list.findIndex((o) => o.jobId === q.get("before")) + 1 : 0;
    return send(res, 200, { items: list.slice(at, at + Number(q.get("limit") || 20)) });
  }
  if (p === "/usage") {
    const sum = (f) => orders.reduce((n, o) => n + f(o), 0);
    const count = (s) => orders.filter((o) => o.status === s).length;
    return send(res, 200, { days: Number(q.get("days")), orders: orders.length, ready: count("ready"), partial: count("partial"), failed: count("failed"), review: orders.filter((o) => o.needsReview).length, chargedMicros: sum((o) => o.chargedMicros), refundedMicros: sum((o) => (o.status === "splitting" ? 0 : o.reservedMicros - o.chargedMicros)), costYuanE6: sum((o) => o.costYuanE6) });
  }
  return fail(res, 404, "not_found", "没有这个接口");
}

const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".png": "image/png", ".svg": "image/svg+xml", ".woff2": "font/woff2" };
http
  .createServer(async (req, res) => {
    const url = new URL(req.url, "http://127.0.0.1");
    const chunks = [];
    for await (const c of req) chunks.push(c);
    const body = Buffer.concat(chunks);
    const isSound = url.pathname.startsWith("/api/v1/cut/admin/sound/");
    if (isSound && !mock) return sound(req, res, url, body.toString());
    if (url.pathname.startsWith("/admin/next/")) {
      const file = path.join(NEXT, path.normalize(url.pathname.slice("/admin/next/".length) || "index.html"));
      if (!file.startsWith(NEXT)) return res.writeHead(404).end();
      return readFile(file).then(
        (d) => (res.writeHead(200, { "Content-Type": TYPES[path.extname(file)] || "application/octet-stream" }), res.end(d)),
        () => res.writeHead(404).end(),
      );
    }
    const up = http.request((isSound ? mock : core) + req.url, { method: req.method, headers: req.headers }, (r) => (res.writeHead(r.statusCode, r.headers), r.pipe(res)));
    up.on("error", () => fail(res, 502, "core_down", "core-engine 没有启动"));
    up.end(body);
  })
  .listen(Number(port), "127.0.0.1", () => console.log(`http://127.0.0.1:${port}/admin/next/#/sound`));
