// 外接工具设蒙版：真实 MCP 客户端 + 真实浏览器。用法 node mcp.mjs <cut-engine> <dist> <输出目录>；输出目录/jy 里留下剪映草稿，供 pyJianYingDraft 读回
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import { boot, connect, openUI, S, sleep, until } from "../../../../apps/huahua-cut-ui/scripts/mcp-stream-lib.mjs";
const [engine, dist, out] = process.argv.slice(2).map((p) => resolve(p)); mkdirSync(out + "/jy", { recursive: true });
const env = await boot(engine, dist), ui = await openUI(env), c = await connect("http", env, "蒙版走查"), { api } = env;
const p = await c.call("create_project", { name: "蒙版", ratio: "9:16" }), r = await c.call("import_media", { projectId: p.id, paths: env.media });
const vids = r.imported.filter((m) => m.kind === "video"), shapes = ["linear", "mirror", "circle", "rect", "heart", "star"], step = (label, type, args) => ({ label, group: "镜头", op: { type, args } });
const tr = await c.call("add_track", { projectId: p.id, kind: "video", name: "画中画" }), top = (await api("GET", `/projects/${p.id}`)).project.tracks.find((t) => t.name === "画中画").id;
const steps = shapes.flatMap((shape, i) => [
  { ...step(`主轨 ${i + 1}`, "add_clip", { mediaId: vids[i].id, durationUs: S }) }, { ...step(`画中画 ${i + 1}`, "add_clip", { mediaId: vids[i + 1].id, trackId: top, startUs: i * S, durationUs: S }), ref: "p" + i },
  step(`${shape} 蒙版`, "set_clip", { clipId: "$p" + i, patch: { mask: { shape, feather: 0.1, ...(shape === "rect" ? { w: 0.6, h: 0.4, round: 0.3 } : {}) } } }),
  step(`蒙版移动 ${i + 1}`, "add_keyframe", { clipId: "$p" + i, property: "maskX", atUs: 0, value: -0.5 }), step(`蒙版移动 ${i + 1}`, "add_keyframe", { clipId: "$p" + i, property: "maskX", atUs: S, value: 0.5 })]);
await ui.page.getByRole('button', { name: '去看看' }).click({ timeout: 2000 }).catch(() => {}); /* 草稿有时已经自己打开，没有这个按钮 */ await ui.page.locator('.tl-scroll canvas').waitFor(); await sleep(500);
const pageErrs = []; ui.page.on('pageerror', (e) => pageErrs.push(e.message)); let shotDone; const plan = await c.call("submit_edit_plan", { projectId: p.id, title: "六种蒙版", steps });
const done = await until("计划完成", async () => { const x = (await api("GET", `/plans?projectId=${p.id}`)).plans.find((x) => x.id === plan.planId); if (!shotDone && x.steps.filter((s) => s.status === "done").length > 14) { shotDone = true; await ui.page.screenshot({ path: out + "/执行中.jpg", type: "jpeg", quality: 82 }); } return ["done", "failed", "stopped"].includes(x.status) && x; }, 60000);
assert.equal(done.status, "done", done.error); const lanes = new Set(done.steps.map((s) => s.cursor)); assert.ok(lanes.size > 1, "应由多个光标执行");
const clips = async () => (await api("GET", `/projects/${p.id}`)).project.tracks.find((t) => t.id === top).clips;
const l = await clips(); assert.deepEqual(l.map((x) => x.mask?.shape), shapes); assert.ok(l.every((x) => x.keyframes.length === 2)); assert.ok(done.steps.some((s) => s.verb === "调整蒙版"), JSON.stringify(done.steps[2]));
const one = await c.call("set_clip", { projectId: p.id, clipId: l[3].id, patch: { mask: { h: 0.9 } } }); let m = (await clips())[3].mask; assert.deepEqual([m.shape, m.w, m.h, m.round], ["rect", 0.6, 0.9, 0.3], "只改给出的字段");
await assert.rejects(c.call("set_clip", { projectId: p.id, clipId: l[0].id, patch: { mask: { shape: "cloud" } } }), /circle/); await c.call("set_clip", { projectId: p.id, clipId: l[5].id, patch: { mask: null } }); assert.equal((await clips())[5].mask, undefined);
await ui.page.keyboard.press("Home"); for (let i = 0; i < 2; i++) await ui.page.keyboard.press("Shift+ArrowRight"); await sleep(500); await ui.page.screenshot({ path: out + "/mcp.jpg", type: "jpeg", quality: 82 });
for (const [name, more] of [["蒙版草稿", {}], ["蒙版区域", { startUs: 1.5 * S, endUs: 4 * S }]]) { const j = await api("POST", "/exports", { projectId: p.id, options: { name, format: "jianying", dir: out + "/jy", ...more } }), id = (j.job || j).id; const x = await until("剪映草稿", async () => { const e = await api("GET", "/exports"), y = (e.jobs || e).find((v) => v.id === id); return ["done", "failed"].includes(y.status) && y; }, 40000); assert.equal(x.status, "done", x.error); console.log(name, x.output, (x.warnings || []).join("；")); }
assert.deepEqual(pageErrs, []); console.log(`✓ MCP：${steps.length} 步由 ${lanes.size} 个光标执行，六种蒙版和关键帧写入；局部修改、报错、清除、剪映草稿都对`); await env.close(); process.exit(0);
