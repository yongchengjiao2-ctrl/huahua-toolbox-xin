// 执行计划时，画面上点、拖、双击都不抢播放头、不选中、不改草稿；执行完恢复可点。用法 node plan.mjs <cut-engine> <界面 dist>
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { boot, connect, drama, openUI, sleep, toOps, until } from "../../../../apps/huahua-cut-ui/scripts/mcp-stream-lib.mjs";
const [engine, dist] = process.argv.slice(2).map((p) => resolve(p)), env = await boot(engine, dist), ui = await openUI(env, {}), http = await connect("http", env, "Claude Code"), pg = ui.page;
const p = await http.call("create_project", { name: "执行中点画面", ratio: "9:16" }), r = await http.call("import_media", { projectId: p.id, paths: env.media });
await pg.waitForSelector(`.tab.on[data-draft-tab="${p.id}"]`);
const steps = drama((n) => r.imported.find((m) => m.name.startsWith(n)).id), run = await http.call("batch_edit", { projectId: p.id, async: true, ops: toOps(Object.values(steps).flat()) });
await pg.waitForFunction(() => Number(document.querySelector("[data-mcp-preview]")?.dataset.mcpPreview) >= 3);
const q = await pg.locator(".stagebox canvas").first().boundingBox(), x = q.x + q.width / 2, y = q.y + q.height / 2, tc = () => pg.locator(".pbar .tc").innerText(), t0 = await tc();
await pg.mouse.click(x, y); await pg.mouse.move(x, y); await pg.mouse.down(); await pg.mouse.move(x + 60, y + 40, { steps: 5 }); await pg.mouse.up(); await pg.mouse.dblclick(x, q.y + q.height * 0.8);
assert.equal(await pg.locator(".crew-follow").count(), 0, "点画面不应停止跟随");
assert.equal(await pg.locator(".stage-text, .sbox:not([hidden])").count(), 0, "执行中不出现选框和改字框");
const done = await until("计划结束", async () => (await env.api("GET", `/plans?projectId=${p.id}`)).plans.find((v) => v.id === run.planId && ["done", "failed", "stopped"].includes(v.status)), 30000);
assert.equal(done.status, "done"); assert.notEqual(await tc(), t0, "播放头应该一直跟着执行走"); await sleep(500);
if (await pg.locator(".player.big").count()) await pg.keyboard.press("Escape");
await pg.locator(".tl-scroll canvas").click({ position: { x: 60, y: 10 } }); await sleep(300); await pg.mouse.click(x, y); await sleep(400);
assert.equal(await pg.locator(".sbox:not([hidden])").count(), 1, "执行完恢复可点");
console.log("通过：执行中不抢光标，执行完可以点选"); process.exit(0);
