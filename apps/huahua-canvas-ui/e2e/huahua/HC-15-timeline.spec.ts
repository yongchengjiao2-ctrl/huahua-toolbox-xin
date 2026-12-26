// HC-15 走查：时间线剪辑、拆分修剪、字幕、成片导出、音频分轨（花花画布，真实 core-engine + yingce-engine）。
//
// 前提：按 e2e/huahua/README.md 起好整套环境。脚本自己准备数据：
//   1. 用分镜表（直通保真）新建一部短剧，确认剧情段后得到 3 段；
//   2. 本机 ffmpeg 生成 3 段 4 秒测试视频（VP9 + Opus 的 MP4：容器里的 Chromium 不带 H.264 解码）、配乐、画中画、SRT，
//      上传为资源后「采用为剧情段视频」；
//   3. 打开「成片」页逐项操作（T01–T24，对应报告 docs/huahua-canvas/reports/HC-15.md 功能清单）。
// 需要本机 ffmpeg / ffprobe / unzip。运行见 README（SHOT_DIR 设到 docs/huahua-canvas/reports/HC-15 即落截图）。
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test } from "playwright/test";
import { BASE, USER, openCanvasContext, shot, toolboxToken } from "./helpers";

const OUT = process.env.SHOT_DIR || mkdtempSync(join(tmpdir(), "hc15-"));
mkdirSync(OUT, { recursive: true });
const WORK = mkdtempSync(join(tmpdir(), "hc15-media-"));
void USER;
type Result = { id: string; name: string; ok: boolean; note: string };
const results: Result[] = [];
const log = (...args: unknown[]) => console.log(...args);

async function json(path: string, init: RequestInit & { token?: string } = {}) {
    const headers = new Headers(init.headers);
    if (init.token) headers.set("Cookie", `huahua_canvas_token=${init.token}`);
    if (init.body && typeof init.body === "string") headers.set("Content-Type", "application/json");
    const res = await fetch(BASE + path, { ...init, headers });
    const text = await res.text();
    let body: any;
    try {
        body = JSON.parse(text);
    } catch {
        throw new Error(`${path} 返回非 JSON：${res.status} ${text.slice(0, 200)}`);
    }
    if (!res.ok || (typeof body.code === "number" && body.code !== 0)) throw new Error(`${path} 失败：${res.status} ${text.slice(0, 300)}`);
    return body.data ?? body;
}
const api = (token: string, method: string, path: string, body?: unknown) => json(`/yingce-canvas/api${path}`, { method, token, body: body === undefined ? undefined : JSON.stringify(body) });

function ffmpeg(args: string[]) {
    execFileSync("ffmpeg", ["-loglevel", "error", "-y", ...args]);
}
function makeMedia() {
    const colors = ["red", "green", "blue"];
    const freqs = [440, 660, 880];
    const files: string[] = [];
    colors.forEach((color, i) => {
        const file = join(WORK, `seg${i}.mp4`);
        ffmpeg(["-f", "lavfi", "-i", "testsrc2=size=540x960:rate=24:duration=4", "-f", "lavfi", "-i", `sine=frequency=${freqs[i]}:duration=4`, "-vf", `drawbox=c=${color}@0.5:t=fill`, "-c:v", "libvpx-vp9", "-b:v", "600k", "-deadline", "realtime", "-cpu-used", "8", "-pix_fmt", "yuv420p", "-c:a", "libopus", "-shortest", file]);
        files.push(file);
    });
    const music = join(WORK, "music.mp3");
    ffmpeg(["-f", "lavfi", "-i", "sine=frequency=330:duration=10", "-c:a", "libmp3lame", music]);
    const overlay = join(WORK, "overlay.mp4");
    ffmpeg(["-f", "lavfi", "-i", "smptebars=size=320x240:rate=24:duration=3", "-c:v", "libvpx-vp9", "-b:v", "300k", "-deadline", "realtime", "-cpu-used", "8", "-pix_fmt", "yuv420p", "-an", overlay]);
    const srt = join(WORK, "import.srt");
    writeFileSync(srt, "1\n00:00:03,200 --> 00:00:04,000\n导入的第一句字幕\n\n2\n00:00:06,000 --> 00:00:06,800\n导入的第二句字幕\n");
    return { segments: files, music, overlay, srt };
}

async function uploadVideo(token: string, file: string, durationMs: number) {
    const form = new FormData();
    form.append("kind", "video");
    form.append("durationMs", String(durationMs));
    form.append("width", "540");
    form.append("height", "960");
    form.append("file", new Blob([readFileSync(file)], { type: "video/mp4" }), file.split("/").pop());
    const res = await fetch(`${BASE}/yingce-canvas/api/resources`, { method: "POST", headers: { Cookie: `huahua_canvas_token=${token}` }, body: form });
    const body = await res.json();
    if (!body.data?.resource?.id) throw new Error(`上传失败：${JSON.stringify(body).slice(0, 300)}`);
    return body.data.resource.id as string;
}

async function seedDrama(token: string, media: ReturnType<typeof makeMedia>) {
    const storyboard = "镜号,时长,画面,台词\n1,4,清晨的城门缓缓打开,\n2,4,少女背着行囊走出城门,我终于要出发了\n3,4,她回头望向城楼,再见了";
    const created = await api(token, "POST", "/dramas", {
        name: `HC15 剪辑走查 ${new Date().toISOString().slice(11, 19)}`,
        chapters: [{ title: "第一集", text: storyboard }],
        settings: { passthrough: true },
        budgetMicrocredits: 0,
        start: false,
        sourceFormat: "storyboard",
        episodeMode: "chapter",
    });
    const projectId: string = created.project.id;
    await api(token, "POST", `/dramas/${projectId}/start`);
    let episodeId = "";
    for (let i = 0; i < 60 && !episodeId; i++) {
        const detail = await api(token, "GET", `/dramas/${projectId}`);
        const episode = detail.episodes?.[0];
        if (episode?.stats?.segments >= 3 && episode.stage === "review") episodeId = episode.id;
        else await new Promise((resolve) => setTimeout(resolve, 1000));
    }
    if (!episodeId) throw new Error("直通分镜没有在 60 秒内拆出 3 个剧情段");
    // 确认剧情段（相当于在「片场」点确认），之后本集进入出片阶段，三段都就绪后进入「待本机合成」。
    await api(token, "POST", `/dramas/${projectId}/episodes/${episodeId}/approve`);
    const resources: string[] = [];
    for (const [index, file] of media.segments.entries()) {
        const resourceId = await uploadVideo(token, file, 4000);
        resources.push(resourceId);
        await api(token, "PUT", `/dramas/${projectId}/episodes/${episodeId}/segments/${index}/video`, { resourceId, cascade: false });
    }
    // 连续采用时偶尔有一段被标成 failed 且没有原因（报告「发现的其他问题」第 1 条，交 HC-12）：重新采用一次。
    const readopted: number[] = [];
    for (let attempt = 0; attempt < 3; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 1500));
        const detail = await api(token, "GET", `/dramas/${projectId}/episodes/${episodeId}`);
        const bad = detail.segments.filter((segment: any) => segment.videoStatus !== "ready");
        if (!bad.length) break;
        for (const segment of bad) {
            readopted.push(segment.index);
            await api(token, "PUT", `/dramas/${projectId}/episodes/${episodeId}/segments/${segment.index}/video`, { resourceId: resources[segment.index], cascade: false });
        }
    }
    return { projectId, episodeId, readopted };
}

test.setTimeout(1_800_000);

test("HC-15 成片剪辑走查（T01–T24）", async ({ browser }) => {
    const token = await toolboxToken();
    const media = makeMedia();
    const { projectId, episodeId, readopted } = await seedDrama(token, media);
    log("短剧", projectId, "第 1 集", episodeId, readopted.length ? `重新采用了第 ${readopted.map((i) => i + 1).join("、")} 段` : "三段一次采用成功");

    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, acceptDownloads: true });
    await context.addCookies([{ name: "huahua_canvas_token", value: token, url: BASE }]);
    const page = await context.newPage();
    const pageErrors: string[] = [];
    const badResponses: string[] = [];
    page.on("pageerror", (error: Error) => pageErrors.push(error.message));
    page.on("response", (res: any) => {
        if (res.status() >= 400 && /\/(api|yingce-canvas\/api)\//.test(res.url())) badResponses.push(`${res.status()} ${res.url().split("?")[0]}`);
    });

    let shotIndex = 0;
    async function shot(name: string) {
        const file = `${String(++shotIndex).padStart(2, "0")}-${name}.png`;
        await page.screenshot({ path: join(OUT, file) });
        return file;
    }
    async function step(id: string, name: string, run: () => Promise<string | void>) {
        try {
            const note = (await run()) || "";
            const file = await shot(id);
            results.push({ id, name, ok: true, note: `${note}${note ? "；" : ""}截图 ${file}` });
            log("✅", id, name, note);
        } catch (error) {
            let file = "";
            try {
                file = await shot(`${id}-fail`);
            } catch {
                /* 页面已关 */
            }
            const lines = error instanceof Error ? error.message.split("\n") : [String(error)];
            const note = [lines[0], ...lines.filter((line) => /intercepts pointer|not enabled|not visible|waiting for/.test(line)).slice(-2)].join(" / ");
            results.push({ id, name, ok: false, note: `${note}；截图 ${file}` });
            log("❌", id, name, note);
        }
    }
    const status = () => page.locator(".cut-save[role=status]").first();
    const clipCount = async () => Number((await page.locator(".cut-timeline .cut-time").first().innerText()).match(/(\d+) 段/)?.[1] ?? NaN);
    const totalText = async () => (await page.locator(".cut-timeline .cut-time").first().innerText()).split("·")[1]?.trim();
    const tab = (label: string) => page.locator(".cut-panel-tabs button", { hasText: label });

    // ---------- 成片剪辑 ----------
    await step("T01", "打开「成片」页：时间线按分镜排好 3 段、缩略图与预览可解码", async () => {
        await page.goto(`${BASE}/yingce-canvas/projects/${projectId}/e/${episodeId}?tab=final`, { waitUntil: "domcontentloaded" });
        await page.locator(".cut-timeline").waitFor({ timeout: 60000 });
        await page.waitForFunction(() => /3 段/.test(document.querySelector(".cut-timeline .cut-time")?.textContent || ""), null, { timeout: 60000 });
        await page.waitForFunction(() => {
            const video = document.querySelector<HTMLVideoElement>('video[aria-label="剪辑预览"]');
            return !!video && video.readyState >= 2 && video.videoWidth > 0;
        }, null, { timeout: 30000 });
        const decodeError = await page.getByText("无法解码当前视频").count();
        if (decodeError) throw new Error("预览显示「无法解码当前视频」");
        return `时间线 ${await clipCount()} 段 · ${await totalText()}`;
    });

    await step("T02", "原声波形：点击原声块读取波形（服务器素材按需读取，避免一打开就下载全部源文件）", async () => {
        const blocks = page.locator(".cut-source-audio .cut-source-wave");
        for (let i = 0; i < (await blocks.count()); i++) await blocks.nth(i).click();
        await page.waitForFunction(() => !document.querySelector(".cut-source-audio")?.textContent?.includes("读取原声波形"), null, { timeout: 30000 });
        const failed = await page.locator(".cut-source-audio").getByText(/失败|无法/).count();
        if (failed) throw new Error("原声波形读取失败");
    });

    await step("T03", "播放 / 暂停、逐帧、上一片段 / 下一片段", async () => {
        const timecode = page.locator(".cut-viewer .cut-timecode").first();
        await page.locator('input[aria-label="时间线播放头"]').fill("0");
        await page.getByRole("button", { name: "播放剪辑" }).click();
        await page.waitForTimeout(1500);
        await page.getByRole("button", { name: "暂停预览" }).click();
        const afterPlay = await timecode.innerText();
        if (/^00:00:00:00/.test(afterPlay)) throw new Error(`播放后时间码没动：${afterPlay}`);
        await page.getByRole("button", { name: "下一帧" }).click();
        const afterFrame = await timecode.innerText();
        await page.getByRole("button", { name: "下一片段" }).click();
        const afterNext = await timecode.innerText();
        if (!afterNext.startsWith("00:00:04")) throw new Error(`下一片段应跳到第 2 段起点 00:00:04，实际 ${afterNext}`);
        await page.getByRole("button", { name: "上一帧" }).click();
        const afterPrevFrame = await timecode.innerText();
        await page.getByRole("button", { name: "上一片段" }).click();
        const afterPrev = await timecode.innerText();
        if (!afterPrev.startsWith("00:00:00:00")) throw new Error(`上一片段应回到 00:00:00:00，实际 ${afterPrev}（上一帧后 ${afterPrevFrame}）`);
        return `播放 1.5 秒后 ${afterPlay.split("/")[0].trim()}，下一帧 ${afterFrame.split("/")[0].trim()}，下一片段 ${afterNext.split("/")[0].trim()}`;
    });

    await step("T04", "时间线播放头拖动、放大 / 缩小、吸附开关", async () => {
        const head = page.locator('input[aria-label="时间线播放头"]');
        await head.fill("6000");
        const timecode = await page.locator(".cut-viewer .cut-timecode").first().innerText();
        if (!timecode.startsWith("00:00:06")) throw new Error(`播放头定位到 6 秒，时间码 ${timecode}`);
        await page.getByRole("button", { name: "放大时间线" }).click();
        await page.getByRole("button", { name: "放大时间线" }).click();
        const zoom = await page.locator(".cut-zoom output").innerText();
        if (zoom !== "4×") throw new Error(`放大两次应为 4×，实际 ${zoom}`);
        await page.getByRole("button", { name: "缩小时间线" }).click();
        await page.getByRole("button", { name: "缩小时间线" }).click();
        const snap = page.locator("button.cut-snap");
        const before = await snap.getAttribute("aria-pressed");
        await snap.click();
        const after = await snap.getAttribute("aria-pressed");
        await snap.click();
        if (before === after) throw new Error("吸附开关没有切换");
        return `播放头 ${timecode.split("/")[0].trim()}，缩放 1×→4×→1×，吸附 ${before}→${after}`;
    });

    await step("T05", "在播放头拆分（按钮与 Ctrl+B）", async () => {
        await page.locator('input[aria-label="时间线播放头"]').fill("2000");
        await page.getByRole("button", { name: /^拆分/ }).click();
        await page.waitForFunction(() => /4 段/.test(document.querySelector(".cut-timeline .cut-time")?.textContent || ""));
        await page.locator('input[aria-label="时间线播放头"]').fill("9000");
        await page.locator(".cut-workspace, [aria-label=本集剪辑工作区]").first().focus();
        await page.keyboard.press("Control+b");
        await page.waitForFunction(() => /5 段/.test(document.querySelector(".cut-timeline .cut-time")?.textContent || ""), null, { timeout: 5000 });
        return `拆分后 ${await clipCount()} 段，总长不变 ${await totalText()}`;
    });

    await step("T06", "撤销 / 重做（按钮与快捷键）", async () => {
        await page.getByRole("button", { name: "撤销" }).click();
        if ((await clipCount()) !== 4) throw new Error(`撤销后应为 4 段，实际 ${await clipCount()}`);
        await page.keyboard.press("Control+z");
        if ((await clipCount()) !== 3) throw new Error(`再撤销应回到 3 段，实际 ${await clipCount()}`);
        await page.getByRole("button", { name: "重做" }).click();
        await page.keyboard.press("Control+Shift+z");
        if ((await clipCount()) !== 5) throw new Error(`重做两次应为 5 段，实际 ${await clipCount()}`);
        return "5→4→3→4→5";
    });

    await step("T07", "等分当前片段", async () => {
        await page.locator('input[aria-label="时间线播放头"]').fill("5000");
        await page.getByRole("button", { name: /等分/ }).click();
        await page.locator('input[aria-label="等分段数"]').fill("2");
        await page.getByRole("button", { name: /^等分为 2 段$/ }).click();
        await page.waitForFunction(() => /6 段/.test(document.querySelector(".cut-timeline .cut-time")?.textContent || ""), null, { timeout: 5000 });
        return `${await clipCount()} 段 · ${await totalText()}`;
    });

    await step("T08", "复制片段、移除片段（按钮与 Delete）", async () => {
        const before = await clipCount();
        await page.getByRole("button", { name: "复制片段" }).click();
        const copied = await clipCount();
        const totalCopied = await totalText();
        await page.getByRole("button", { name: "移除当前片段" }).click();
        const removed = await clipCount();
        if (copied !== before + 1 || removed !== before) throw new Error(`复制/移除段数不对：${before}→${copied}→${removed}`);
        return `${before}→${copied}（${totalCopied}）→${removed}`;
    });

    await step("T09", "精剪：入点 / 出点、片段字幕、原声音量", async () => {
        await tab("精剪").click();
        const inspector = page.locator(".cut-inspector");
        const numbers = inspector.locator("input.ant-input-number-input");
        const labels = await inspector.locator("label").allInnerTexts();
        const before = await totalText();
        await numbers.first().fill("0.5");
        await numbers.first().press("Enter");
        await page.waitForTimeout(300);
        const after = await totalText();
        if (before === after) throw new Error(`修改入点后总长没变：${before}（面板字段：${labels.join(" | ")}）`);
        const volume = inspector.locator('[aria-label="原声音量"]');
        if (await volume.count()) {
            await volume.first().focus();
            await page.keyboard.press("ArrowLeft");
        }
        return `总长 ${before} → ${after}`;
    });

    await step("T10", "画面：播放速度、构图（裁剪 / 铺满、缩放、关键帧）、淡入淡出", async () => {
        await tab("画面").click();
        const before = await totalText();
        await page.getByRole("button", { name: "2 倍速" }).click();
        const fast = await totalText();
        if (before === fast) throw new Error("2 倍速后总长没变");
        await page.getByRole("button", { name: "1 倍速" }).click();
        await page.locator(".cut-choices[aria-label=快捷构图比例] button").nth(1).click();
        await page.getByRole("button", { name: "添加构图关键帧" }).click().catch(() => undefined);
        const keys = await page.locator('[aria-label^="定位关键帧"]').count();
        const fades = page.locator(".cut-inspector input.ant-input-number-input");
        await fades.nth((await fades.count()) - 2).fill("0.5");
        await fades.nth((await fades.count()) - 2).press("Enter");
        return `2 倍速：${before}→${fast}；构图关键帧 ${keys} 个`;
    });

    await step("T11", "黑底字卡：在播放头插入", async () => {
        const before = await clipCount();
        await page.getByRole("button", { name: /黑底字卡/ }).click();
        await page.locator('input[aria-label="字卡文字"]').fill("次日清晨 · 城外");
        await page.getByRole("button", { name: "插入时间线" }).click();
        // 字卡由 ffmpeg.wasm 在本机渲染成一段视频，完成后才上轨。
        await page.waitForFunction((n) => Number((document.querySelector(".cut-timeline .cut-time")?.textContent || "").match(/(\d+) 段/)?.[1]) === n, before + 1, { timeout: 120000 }).catch(() => undefined);
        const after = await clipCount();
        if (after !== before + 1) throw new Error(`字卡插入后段数 ${before}→${after}`);
        return `${before}→${after} 段`;
    });

    await step("T12", "字幕：在播放头新增、编辑、删除", async () => {
        await page.locator('input[aria-label="时间线播放头"]').fill("500");
        await tab("字幕").click();
        await page.getByRole("button", { name: "在播放头新增字幕" }).click();
        await page.locator('textarea[aria-label="字幕文字"]').fill("城门开了");
        await page.getByRole("button", { name: "添加到字幕轨" }).click();
        await page.locator('[aria-label^="编辑字幕 城门开了"]').waitFor({ timeout: 5000 });
        await page.locator('textarea[aria-label="字幕文字"]').fill("城门缓缓打开");
        await page.getByRole("button", { name: "保存字幕" }).click();
        await page.locator('[aria-label^="编辑字幕 城门缓缓打开"]').waitFor({ timeout: 5000 });
        await page.locator('input[aria-label="时间线播放头"]').fill("3000");
        await page.getByRole("button", { name: "在播放头新增字幕" }).click();
        await page.locator('textarea[aria-label="字幕文字"]').fill("临时字幕");
        await page.getByRole("button", { name: "添加到字幕轨" }).click();
        await page.getByRole("button", { name: "删除字幕" }).click();
        if (await page.locator('[aria-label^="编辑字幕 临时字幕"]').count()) throw new Error("删除后字幕仍在");
        return `字幕轨 ${await page.locator('[aria-label^="编辑字幕"]').count()} 条`;
    });

    await step("T13", "字幕：导入 SRT、导出 SRT", async () => {
        await page.locator('input[aria-label="本机 SRT 字幕"]').setInputFiles(media.srt);
        await page.locator('[aria-label^="编辑字幕 导入的第一句字幕"]').waitFor({ timeout: 5000 });
        const download = page.waitForEvent("download");
        await page.getByRole("button", { name: "导出 SRT" }).click();
        const file = await download;
        const saved = join(OUT, "HC-15-export.srt");
        await file.saveAs(saved);
        const text = readFileSync(saved, "utf8");
        if (!text.includes("城门缓缓打开") || !text.includes("导入的第二句字幕") || !/-->/.test(text)) throw new Error(`导出的 SRT 内容不对：${text.slice(0, 200)}`);
        return `导出 ${file.suggestedFilename()}，${text.trim().split(/\n\s*\n/).length} 条`;
    });

    await step("T14", "混音：导入配乐、配乐起点 / 音量、移除配乐", async () => {
        await tab("混音").click();
        await page.locator('input[aria-label="本机配乐文件"]').setInputFiles(media.music);
        await page.locator('[aria-label^="调整配乐"]').waitFor({ timeout: 30000 });
        const start = page.locator('[aria-label="配乐起点"]');
        if (await start.count()) {
            await start.fill("1");
            await start.press("Enter");
        }
        return `配乐已上轨：${await page.locator('[aria-label^="调整配乐"]').first().getAttribute("aria-label")}`;
    });

    await step("T15", "混音：渲染混音试听（ffmpeg.wasm）", async () => {
        const listen = page.getByRole("button", { name: /混音试听|试听/ }).first();
        await listen.click();
        await page.waitForFunction(() => !document.querySelector(".cut-task-progress, [role=progressbar]"), null, { timeout: 180000 });
        const err = await page.locator(".cut-notice[role=alert]").allInnerTexts();
        if (err.length) throw new Error(`混音试听失败：${err.join(" / ")}`);
        await page.waitForTimeout(1000);
    });

    await step("T16", "画中画：导入视频叠加、调整位置与大小", async () => {
        await tab("画中画").click();
        await page.locator('input[aria-label="本机画中画文件"]').setInputFiles(media.overlay);
        await page.locator('[aria-label^="调整画中画"]').waitFor({ timeout: 30000 });
        const corner = page.locator('[aria-label="画中画位置"]');
        if (await corner.count()) await corner.click().catch(() => undefined);
        await page.keyboard.press("Escape");
        return "画中画已上轨";
    });

    await step("T17", "素材：追加本集分镜段、导入本机视频", async () => {
        await tab("素材").click();
        const before = await clipCount();
        await page.locator('button[aria-label^="追加第 1 段"]').first().click();
        await page.waitForTimeout(400);
        await page.locator('input[aria-label="本机视频文件"]').setInputFiles(media.segments[2]);
        await page.waitForFunction((n) => Number((document.querySelector(".cut-timeline .cut-time")?.textContent || "").match(/(\d+) 段/)?.[1]) >= n, before + 2, { timeout: 30000 });
        return `${before}→${await clipCount()} 段`;
    });

    await step("T18", "草稿：自动保存到本机，刷新后恢复", async () => {
        await page.waitForFunction(() => document.querySelector(".cut-save[role=status]")?.textContent?.includes("已保存到本机"), null, { timeout: 15000 });
        const before = `${await clipCount()} 段 · ${await totalText()}`;
        await page.reload({ waitUntil: "domcontentloaded" });
        await page.locator(".cut-timeline").waitFor({ timeout: 60000 });
        await page.waitForFunction(() => document.querySelector(".cut-save[role=status]")?.textContent?.includes("已恢复本机草稿"), null, { timeout: 30000 });
        const after = `${await clipCount()} 段 · ${await totalText()}`;
        if (before !== after) throw new Error(`刷新前 ${before}，刷新后 ${after}`);
        const cues = await page.locator('[aria-label^="编辑字幕"]').count();
        return `${after}，字幕 ${cues} 条，状态「${await status().innerText()}」`;
    });

    await step("T19", "下载工程（Timeline Studio .timeline）", async () => {
        const download = page.waitForEvent("download", { timeout: 120000 });
        await page.getByRole("button", { name: "下载工程" }).click();
        const file = await download;
        const saved = join(OUT, "HC-15-project.timeline");
        await file.saveAs(saved);
        const size = readFileSync(saved).length;
        if (size < 1000) throw new Error(`工程文件太小：${size} 字节`);
        return `${file.suggestedFilename()}，${(size / 1024).toFixed(0)} KB`;
    });

    await step("T20", "本机导出 MP4（ffmpeg.wasm 合成剪辑版）", async () => {
        const download = page.waitForEvent("download", { timeout: 300000 });
        await page.getByRole("button", { name: "本机导出 MP4" }).click();
        const file = await download;
        const saved = join(OUT, "HC-15-cut.mp4");
        await file.saveAs(saved);
        const probe = execFileSync("ffprobe", ["-v", "error", "-show_entries", "format=duration:stream=codec_type,codec_name,width,height", "-of", "compact", saved]).toString().trim();
        if (!/codec_type=video/.test(probe) || !/codec_type=audio/.test(probe)) throw new Error(`导出文件缺少音视频流：${probe}`);
        return `${file.suggestedFilename()}：${probe.replace(/\n/g, "；")}`;
    });

    await step("T21", "上传并保存为本集成片 → 预览原始成片 / 下载成片", async () => {
        const saveButton = page.getByRole("button", { name: "上传并保存为本集成片" });
        if (!(await saveButton.count())) {
            const stage = (await api(token, "GET", `/dramas/${projectId}/episodes/${episodeId}`)).episode.stage;
            throw new Error(`导出后没有「上传并保存为本集成片」按钮（本集阶段 ${stage}）`);
        }
        await saveButton.click();
        await page.getByText("已保存为本集成片").waitFor({ timeout: 120000 });
        const detail = await api(token, "GET", `/dramas/${projectId}/episodes/${episodeId}`);
        if (!detail.episode.finalResourceId) throw new Error("服务端本集没有成片资源");
        const download = page.waitForEvent("download", { timeout: 60000 });
        await page.getByRole("button", { name: "下载成片" }).click();
        const file = await download;
        const saved = join(OUT, "HC-15-final.mp4");
        await file.saveAs(saved);
        return `成片资源 ${detail.episode.finalResourceId}，本集阶段 ${detail.episode.stage}，下载 ${file.suggestedFilename()} ${(readFileSync(saved).length / 1024).toFixed(0)} KB`;
    });

    await step("T22", "继续剪辑 / 预览版本切换", async () => {
        await page.getByRole("button", { name: "继续剪辑" }).click();
        await page.locator(".cut-timeline").waitFor();
        // 剪辑中可切回「原始成片」查看已保存的成片；切过去后回到成片审阅界面，再点「继续剪辑」回来。
        const toggle = page.locator("[aria-label=预览版本]");
        await toggle.getByText("原始成片").click();
        await page.getByRole("button", { name: "下载成片" }).waitFor({ timeout: 10000 });
        await page.getByRole("button", { name: "继续剪辑" }).click();
        await page.locator(".cut-timeline").waitFor();
        return `剪辑 ⇄ 原始成片切换正常，时间线 ${await clipCount()} 段`;
    });

    await step("T23", "分镜合成：按分镜在本机合成 MP4", async () => {
        await page.locator("details.cut-original summary").click();
        const download = page.waitForEvent("download", { timeout: 300000 });
        await page.getByRole("button", { name: "按分镜在本机合成 MP4" }).click();
        const file = await download;
        const saved = join(OUT, "HC-15-storyboard.mp4");
        await file.saveAs(saved);
        const duration = execFileSync("ffprobe", ["-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", saved]).toString().trim();
        return `${file.suggestedFilename()}，时长 ${duration} 秒`;
    });

    await step("T24", "导出剪映草稿", async () => {
        await page.getByRole("button", { name: "导出剪映草稿" }).click();
        await page.waitForTimeout(3000);
        const panelText = (await page.locator("details.cut-original").innerText()).replace(/\s+/g, " ").slice(0, 200);
        // 「Windows 路径示例」填的是带「你的用户名」的示例，必须换成实际用户名才能检查（按设计）。
        await page.getByRole("button", { name: "Windows 路径示例" }).click();
        const root = page.locator("details.cut-original input[type=text], details.cut-original input:not([type])").first();
        await root.fill((await root.inputValue()).replace("你的用户名", "huahua"));
        await page.getByRole("button", { name: "检查导出内容" }).click();
        await page.getByRole("button", { name: "确认并请求下载" }).waitFor({ timeout: 60000 });
        // 有缺段或旧版本视频时要先勾选确认（成片保存后各段会标为旧版本）。
        const confirms = page.locator(".drama-transfer-options input[type=checkbox]:not(:checked), details.cut-original label:has-text('确认') input[type=checkbox]:not(:checked)");
        for (let i = await confirms.count(); i > 0; i--) await confirms.first().check();
        const summary = (await page.locator("details.cut-original").innerText()).match(/可导出[^\n]*/)?.[0] ?? panelText;
        const download = page.waitForEvent("download", { timeout: 120000 }).catch(() => null);
        await page.getByRole("button", { name: "确认并请求下载" }).click();
        const file = await download;
        if (!file) throw new Error(`没有下载剪映草稿：${summary}`);
        const saved = join(OUT, file.suggestedFilename());
        await file.saveAs(saved);
        const entries = execFileSync("unzip", ["-l", saved]).toString().trim().split("\n").slice(-1)[0].trim();
        return `${summary}；${file.suggestedFilename()} ${(readFileSync(saved).length / 1024).toFixed(0)} KB（${entries}）`;
    });

    writeFileSync(join(OUT, "HC-15-results.json"), JSON.stringify({ projectId, episodeId, readopted, results, pageErrors, badResponses: [...new Set(badResponses)] }, null, 2));
    log("pageErrors", JSON.stringify(pageErrors));
    log("badResponses", JSON.stringify([...new Set(badResponses)]));
    await context.close();
    expect(results.filter((item) => !item.ok).map((item) => `${item.id} ${item.note}`)).toEqual([]);
    expect(pageErrors).toEqual([]);
});

// 画布上的视频节点：音频分轨（提取音频）、提取画面、截取参考片段（只打开对话框，不发起计费生成）。
test("HC-15 画布视频节点：提取音频 / 提取画面 / 参考片段（T25–T27）", async ({ browser }) => {
    const { context, page, errors } = await openCanvasContext(browser);
    const video = join(WORK, "node.mp4");
    ffmpeg(["-f", "lavfi", "-i", "testsrc2=size=540x960:rate=24:duration=4", "-f", "lavfi", "-i", "sine=frequency=520:duration=4", "-c:v", "libvpx-vp9", "-b:v", "600k", "-deadline", "realtime", "-cpu-used", "8", "-pix_fmt", "yuv420p", "-c:a", "libopus", "-shortest", video]);
    await page.getByRole("button", { name: "新建画布" }).first().click();
    await page.getByRole("button", { name: "添加节点" }).waitFor({ timeout: 60_000 });
    await page.waitForTimeout(1500);
    const viewport = (await page.locator("[data-canvas-viewport]").boundingBox())!;
    await page.mouse.click(viewport.x + viewport.width - 60, viewport.y + 160);
    await page.getByRole("button", { name: "添加节点" }).click();
    await page.getByText("视频", { exact: true }).last().click();
    await page.keyboard.press("Escape");
    const node = page.locator('[data-node-kind="video"]').first();
    await node.click();
    const chooser = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: /上传视频/ }).first().click();
    await (await chooser).setFiles(video);
    await page.getByRole("button", { name: "视频工具" }).waitFor({ timeout: 60_000 }).catch(async () => {
        await node.click();
    });
    const tools = async (item: string) => {
        await node.click();
        await page.getByRole("button", { name: "视频工具" }).click();
        await page.getByText(item, { exact: true }).last().click();
    };

    await tools("提取音频");
    await page.getByRole("button", { name: "使用全部" }).click();
    await page.getByRole("button", { name: "保存声音样本" }).click();
    await page.locator('[data-node-kind="audio"]').first().waitFor({ timeout: 120_000 });
    await page.waitForTimeout(1500);
    await shot(page, "25-canvas-extract-audio");
    log("✅ T25 提取音频：新建音频节点并连线");

    await tools("提取画面");
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "首帧" }).click();
    await dialog.getByRole("button", { name: "尾帧" }).click();
    await shot(page, "26-canvas-extract-frames-dialog");
    await dialog.getByRole("button", { name: "提取 2 帧" }).click();
    await expect(page.locator('[data-node-id][data-node-kind="image"]')).toHaveCount(2, { timeout: 120_000 });
    await shot(page, "26-canvas-extract-frames");
    log("✅ T26 提取画面：首帧、尾帧 → 2 个图片节点");

    await node.click();
    await page.getByRole("button", { name: "参考片段" }).click();
    await page.getByRole("dialog").waitFor();
    await shot(page, "27-canvas-reference-clip");
    await page.getByRole("dialog").getByRole("button", { name: "取消" }).click();
    log("✅ T27 参考片段：截取对话框可打开（确认会发起计费的视频生成，走查只到对话框）");

    expect(errors.filter((line) => !/\/assets\/|agent\/profile|sync-status/.test(line))).toEqual([]);
    await context.close();
});
