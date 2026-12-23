// 调色轮浏览器验收：node scripts/tone-browser.mjs <cut-engine> <dist> <截图目录>
// 真实页面里比对预览画布与导出视频的像素，再用鼠标和键盘操作三个色轮。自己起引擎，用临时目录。
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { toneOf, toneShift } from "../src/editor/tone.ts";
const { chromium } = createRequire(import.meta.url)("playwright");

const [engine, ui, shots] = process.argv.slice(2).map((p) => resolve(p));
const root = new URL("../../../", import.meta.url).pathname;
const tmp = mkdtempSync(join(tmpdir(), "tone-"));
const data = join(tmp, "data");
mkdirSync(shots, { recursive: true });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const ff = (...a) => execFileSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", ...a], { maxBuffer: 1 << 28 });

const COLS = 8, ROWS = 4, PW = 1280, PH = 720;
const patch = (i) => [(i * 8) % 256, (i * 37) % 256, 255 - ((i * 61) % 256), i % 5 === 4 ? 128 : 255]; // 每五格一格半透明
const buf = Buffer.alloc(PW * PH * 4);
for (let y = 0; y < PH; y++) for (let x = 0; x < PW; x++) buf.set(patch(Math.floor((y * ROWS) / PH) * COLS + Math.floor((x * COLS) / PW)), (y * PW + x) * 4);
execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", `${PW}x${PH}`, "-i", "-", join(tmp, "色块.png")], { input: buf });
const styles = join(root, "apps/workspace-web/yingce-canvas/short-drama-styles");
ff("-loop", "1", "-i", join(styles, readdirSync(styles).filter((f) => f.endsWith(".jpg"))[4]), "-t", "6", "-r", "25", "-vf", "scale=1280:720:force_original_aspect_ratio=increase,crop=1280:720", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", join(tmp, "茶室对话.mp4"));

const proc = spawn(engine, ["--data", data, "--ui", ui, "--addr", "127.0.0.1:18698"], { stdio: "ignore", env: { ...process.env, HUAHUA_CUT_CLOUD_URL: "http://127.0.0.1:9" } });
let browser;
try {
  let info;
  for (let i = 0; i < 100 && !info; i++) { await sleep(100); try { info = JSON.parse(readFileSync(join(data, "engine.json"), "utf8")); } catch { /* 还没起来 */ } }
  const api = async (method, path, body) => {
    const r = await fetch(info.url + "/api/cut" + path, { method, headers: { Authorization: "Bearer " + info.token, "Content-Type": "application/json" }, body: body && JSON.stringify(body) });
    const j = await r.json();
    assert.ok(r.ok, j.error);
    return j;
  };
  const { id } = await api("POST", "/projects", { name: "霸总归来 第1集", ratio: "16:9" });
  let p = (await api("POST", `/projects/${id}/media`, { paths: [join(tmp, "色块.png"), join(tmp, "茶室对话.mp4")] })).project;
  const mid = (n) => p.media.find((m) => m.name.startsWith(n)).id;
  const ops = async (...o) => { const r = await api("POST", `/projects/${id}/ops`, { ops: o.map(([type, args]) => ({ type, args })) }); p = r.project; return r.results; };
  const S = 1e6;
  const full = { look: "", intensity: 1, exposure: 0, contrast: 0, saturation: 0, temperature: 0, tint: 0, highlights: 0, shadows: 0 };
  const cases = [
    ["未调色", {}],
    ["阴影提亮", { shadows: 1 }],
    ["三段明暗", { shadows: -0.6, midtones: 0.5, highlights: -0.8 }],
    ["三个轮", { shadowWheel: { x: -0.5, y: -0.6 }, midtoneWheel: { x: 0.4, y: 0.2 }, highlightWheel: { x: 0.9, y: 0.1 } }],
    ["叠加曝光对比饱和", { exposure: 0.2, contrast: 0.3, saturation: -0.3, shadows: 0.4, highlightWheel: { x: 0, y: 1 } }],
  ];
  const kf = [{ atUs: 0, property: "opacity", value: 1 }, { atUs: S, property: "opacity", value: 0.4 }]; // 最后一段再带透明度关键帧
  const made = await ops(...cases.map(() => ["add_clip", { mediaId: mid("色块"), durationUs: S }]), ["add_clip", { mediaId: mid("茶室"), durationUs: 5 * S }]);
  const ids = made.map((r) => r.clipIds[0]);
  await ops(...cases.map(([, g], i) => ["set_clip", { clipId: ids[i], patch: { grade: { ...full, ...g }, ...(i === 4 ? { keyframes: kf } : {}) } }]));

  const job = await api("POST", "/exports", { projectId: id, options: { dir: tmp, resolution: "720", quality: "max", fps: 25, format: "mp4", codec: "h264" } });
  let out;
  for (let i = 0; i < 300 && !out; i++) { await sleep(100); const j = (await api("GET", "/exports")).jobs.find((x) => x.id === job.id); assert.notEqual(j.status, "failed", j.error); if (j.status === "done") out = j.output; }

  await api("POST", `/projects/${id}/open`); // 界面启动时直接进入这个草稿
  browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
  page.setDefaultTimeout(8000);
  page.on("pageerror", (e) => { throw e; });
  await page.addInitScript(() => localStorage.setItem("cut-splash-off", "1"));
  await page.goto(`${info.url}/?token=${info.token}`);
  await page.waitForSelector("[data-media-id] img");
  const canvas = page.locator(".player canvas").first();
  const seek = async (frames, seconds) => {
    await page.evaluate(() => document.activeElement?.blur());
    await page.keyboard.press("Home");
    for (let i = 0; i < seconds; i++) await page.keyboard.press("Shift+ArrowRight");
    for (let i = 0; i < frames; i++) await page.keyboard.press("ArrowRight");
    await sleep(350);
  };
  const centers = Array.from({ length: COLS * ROWS }, (_, i) => [((i % COLS) + 0.5) / COLS, (Math.floor(i / COLS) + 0.5) / ROWS]);
  const preview = () => canvas.evaluate((c, pts) => { const g = c.getContext("2d"); return pts.map(([x, y]) => [...g.getImageData(Math.floor(x * c.width), Math.floor(y * c.height), 1, 1).data].slice(0, 3)); }, centers);
  const clamp = (v) => Math.min(1, Math.max(0, v));
  for (let k = 0; k < cases.length; k++) {
    await seek(12, k);
    const a = await preview();
    const frame = ff("-ss", String(k + 12 / 25), "-i", out, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-");
    let gap = 0, off = 0;
    centers.forEach(([x, y], i) => {
      const o = (Math.floor(y * 720) * 1280 + Math.floor(x * 1280)) * 3;
      const t = toneOf(cases[k][1]), c = patch(i);
      const l = (0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]) / 255;
      a[i].forEach((v, ch) => {
        gap = Math.max(gap, Math.abs(v - frame[o + ch]));
        if (k < 4) off = Math.max(off, Math.abs(v - (clamp(c[ch] / 255 + (t ? toneShift(t, ch, l) : 0)) * 255 * c[3]) / 255));
      });
    });
    console.log(`${cases[k][0]}：预览与导出最大相差 ${gap} 级${k < 4 ? `，预览与公式 ${off.toFixed(1)} 级` : ""}`);
    assert.ok(gap <= 8 && off <= 3, cases[k][0]);
  }

  // ---- 操作色轮 ----
  await seek(10, 6);
  const tl = await page.locator(".tl-scroll canvas").boundingBox();
  const gradeOf = async () => { const c = (await api("GET", `/projects/${id}`)).project.tracks.flatMap((t) => t.clips).find((x) => x.id === ids[5]); return c.grade; };
  await page.mouse.click(tl.x + 14 + 8 * 80, tl.y + 100); // V1 上 5 秒之后的那一段
  await page.waitForSelector(".dials");
  const wheels = page.locator(".dial__ring");
  assert.equal(await wheels.count(), 3);
  assert.deepEqual(await wheels.evaluateAll((e) => e.map((x) => x.getAttribute("aria-label"))), ["阴影偏色", "中间调偏色", "高光偏色"]);
  for (const n of ["阴影明暗", "中间调明暗", "高光明暗", "色温", "色调", "曝光", "对比度", "饱和度"]) assert.ok(await page.locator(`.insp input[aria-label="${n}"]`).first().isVisible(), n);
  await wheels.first().scrollIntoViewIfNeeded();
  await page.screenshot({ path: join(shots, "AE-06-1-调色前.jpg"), type: "jpeg", quality: 82 });
  const drag = async (i, x, y) => {
    const b = await wheels.nth(i).boundingBox(), R = b.width / 2 - 6, cx = b.x + b.width / 2, cy = b.y + b.height / 2;
    await page.mouse.move(cx, cy); await page.mouse.down(); await page.mouse.move(cx + (x * R) / 2, cy + (y * R) / 2); await page.mouse.move(cx + x * R, cy + y * R, { steps: 4 }); await page.mouse.up(); await sleep(150);
  };
  await drag(0, -0.4, -0.55);
  await drag(1, 0.25, 0.1);
  await drag(2, 3, 1); // 拖出圈外：停在边上
  let g = await gradeOf();
  assert.ok(Math.abs(g.shadowWheel.x + 0.4) < 0.04 && Math.abs(g.shadowWheel.y + 0.55) < 0.04, JSON.stringify(g));
  assert.ok(Math.abs(Math.hypot(g.highlightWheel.x, g.highlightWheel.y) - 1) < 0.02);
  const level = page.locator('.insp input[aria-label="阴影明暗"]');
  await level.focus();
  for (let i = 0; i < 20; i++) await page.keyboard.press("ArrowRight");
  await sleep(200);
  assert.ok((await gradeOf()).shadows > 0.1);
  await page.screenshot({ path: join(shots, "AE-06-2-三个色轮.jpg"), type: "jpeg", quality: 82 });
  await page.locator(".insp .dials").evaluate((e) => e.scrollIntoView({ block: "center" }));
  const area = await page.locator(".insp").boundingBox();
  await page.screenshot({ path: join(shots, "AE-06-3-色轮近看.jpg"), type: "jpeg", quality: 88, clip: { x: area.x, y: Math.max(area.y, 60), width: area.width, height: Math.min(620, area.height) } });
  // 键盘、双击、撤销
  await wheels.nth(1).focus();
  const x0 = (await gradeOf()).midtoneWheel.x;
  await page.keyboard.press("Shift+ArrowLeft"); await sleep(150);
  assert.ok(Math.abs((await gradeOf()).midtoneWheel.x - (x0 - 0.1)) < 0.011);
  assert.match(await wheels.nth(1).getAttribute("aria-valuetext"), /^偏/);
  await wheels.nth(2).dblclick(); await sleep(200);
  g = await gradeOf();
  assert.ok(!g.highlightWheel && g.shadowWheel, "双击只复位这一个轮");
  await wheels.nth(1).focus();
  await page.keyboard.press("Home"); await sleep(150);
  assert.ok(!(await gradeOf()).midtoneWheel);
  await page.evaluate(() => document.activeElement?.blur());
  await page.keyboard.press("Control+z"); await sleep(200);
  assert.ok((await gradeOf()).midtoneWheel, "一步撤销");
  // 重置全部
  await page.locator(".more-fields > summary").filter({ hasText: "滤镜" }).click();
  await page.getByRole("button", { name: "重置调色" }).click(); await sleep(200);
  g = await gradeOf();
  assert.equal(toneOf(g), undefined);
  // 多选：给另一段加过三段调色后批量改大小，调色不受影响
  await ops(["set_clip", { clipId: ids[5], patch: { grade: { midtones: 0.3 } } }], ["set_clip", { clipId: ids[5], patch: { transform: { scale: 1.2 } } }], ["split_clip", { clipId: ids[5], atUs: 7 * S }]);
  const halves = p.tracks.flatMap((t) => t.clips).filter((c) => c.kind === "video");
  assert.ok(halves.length === 2 && halves.every((c) => c.grade.midtones === 0.3), "切开后两半都保留");
  await page.locator(".tl-scroll canvas").click({ position: { x: 5, y: 40 } });
  await page.keyboard.press("Control+a");
  await page.waitForSelector(".multi-inspector");
  console.log("调色轮浏览器验收通过");
} finally {
  await browser?.close();
  proc.kill();
  await sleep(200);
  rmSync(tmp, { recursive: true, force: true });
}
