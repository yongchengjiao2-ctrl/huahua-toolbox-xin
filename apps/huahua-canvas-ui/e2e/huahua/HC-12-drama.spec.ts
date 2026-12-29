// HC-12 走查：短剧流水线（项目、小说上传、拆集、剧本、设定、分镜、逐段视频、首尾帧衔接、成片）。
//
// 前提：按 e2e/huahua/README.md 起好整套环境（引擎二进制放在 tools/yingce-engine/，否则找不到官方模型插件、没有可用模型）。
// 模型调用走 core-engine 内置演练网关（不需要真实上游 Key）：文本回占位 JSON、图片回 PNG、视频回内置 MP4 样片。
// 运行：SHOT_DIR=../../docs/huahua-canvas/reports/HC-12 SHOT_SCALE=2 node $(npm root -g)/playwright/cli.js test -c e2e/huahua HC-12
// 每次运行新建作品，可重复跑。需要本机 ffmpeg（准备「采用为剧情段视频」用的测试视频）。
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test, type Page } from "playwright/test";
import { BASE, openCanvasContext, shot, toolboxToken } from "./helpers";

const WORK = mkdtempSync(join(tmpdir(), "hc12-"));
type Result = { id: string; name: string; ok: boolean; note: string };
const results: Result[] = [];
const record = (id: string, name: string, ok: boolean, note = "") => {
    results.push({ id, name, ok, note });
    console.log(`${ok ? "✅" : "❌"} ${id} ${name}${note ? `：${note}` : ""}`);
};
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function api(token: string, method: string, path: string, body?: unknown) {
    const headers: Record<string, string> = { Cookie: `huahua_canvas_token=${token}` };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await fetch(`${BASE}/yingce-canvas/api${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    const text = await res.text();
    let parsed: any;
    try {
        parsed = JSON.parse(text);
    } catch {
        throw new Error(`${method} ${path} 返回非 JSON：${res.status} ${text.slice(0, 200)}`);
    }
    if (!res.ok || (typeof parsed.code === "number" && parsed.code !== 0)) throw new Error(`${method} ${path} 失败：${res.status} ${text.slice(0, 300)}`);
    return parsed.data ?? parsed;
}

async function waitFor<T>(label: string, fn: () => Promise<T | undefined | null | false>, timeout = 120_000, every = 2000): Promise<T> {
    const deadline = Date.now() + timeout;
    for (;;) {
        const value = await fn();
        if (value) return value as T;
        if (Date.now() > deadline) throw new Error(`等待超时：${label}`);
        await sleep(every);
    }
}

async function tab(page: Page, name: string) {
    await page.locator("button:visible, [role=tab]:visible, [role=radio]:visible").filter({ hasText: new RegExp(`^\\s*${name}\\s*$`) }).first().click();
    await page.waitForTimeout(1500);
}

const NOVEL = [
    "第1章 出城",
    "清晨，城门缓缓打开。少女林小满背着行囊走出城门，回头望向城楼上的父亲。父亲挥手说：“路上小心。”小满点点头：“我会回来的。”",
    "",
    "第2章 茶棚",
    "她沿着官道走了半日，在茶棚里遇见一个说书人。说书人笑道：“姑娘要去京城？那可远着呢。”小满把木箱放在桌上，要了一碗粗茶。",
    "",
].join("\n");

test.setTimeout(1_200_000);

test("HC-12 短剧流水线走查（D01–D20）", async ({ browser }) => {
    const token = await toolboxToken();
    const { context, page, errors } = await openCanvasContext(browser, undefined, "/yingce-canvas/projects");
    const badResponses: string[] = [];
    page.on("response", (res) => {
        if (res.url().includes("/yingce-canvas/api/") && res.status() >= 400) badResponses.push(`${res.status()} ${res.request().method()} ${new URL(res.url()).pathname}`);
    });

    // D01 作品列表与状态筛选
    // 全新数据目录里一部作品都没有时只显示空状态（没有状态筛选），这时跳过筛选检查（HC-11 用全新数据目录复跑时发现）
    const allFilter = page.getByRole("radio", { name: /^全部/ }).first();
    await expect(allFilter.or(page.getByRole("heading", { name: "拖入一本小说，开始做短剧" }))).toBeVisible({ timeout: 60_000 });
    if (await allFilter.isVisible()) {
        await page.getByRole("radio", { name: /^已暂停/ }).first().click();
        await page.waitForTimeout(800);
        await shot(page, "D01-projects-paused");
        await allFilter.click();
        await page.waitForTimeout(800);
        await shot(page, "D01-projects");
        record("D01", "短剧作品列表、状态筛选（全部/制作中/已暂停/未开始）", true);
    } else {
        await shot(page, "D01-projects-empty");
        record("D01", "短剧作品列表（空数据目录：只有空状态，无筛选）", true);
    }

    // D02 新建：三种来源（小说原文/剧本/分镜）
    await page.goto("/yingce-canvas/projects/new");
    await expect(page.getByText("小说原文", { exact: true })).toBeVisible({ timeout: 30_000 });
    await page.getByText("剧本", { exact: true }).first().click();
    await shot(page, "D02-source-script");
    await page.getByText("分镜", { exact: true }).first().click();
    await shot(page, "D02-source-storyboard");
    await page.getByText("小说原文", { exact: true }).click();
    record("D02", "新建短剧：小说原文 / 剧本 / 分镜三种来源切换", true);

    // D03 粘贴正文入口
    await page.getByText("没有文件？直接粘贴").click();
    await page.waitForTimeout(800);
    await shot(page, "D03-paste");
    const pasteBox = page.locator("textarea:visible").first();
    const pasteVisible = await pasteBox.isVisible().catch(() => false);
    record("D03", "没有文件时直接粘贴正文", pasteVisible, pasteVisible ? "出现正文输入框" : "没有出现输入框");
    await page.goto("/yingce-canvas/projects/new");
    await expect(page.getByText("小说原文", { exact: true })).toBeVisible({ timeout: 30_000 });

    // D04 上传小说 → 按「第 N 章」拆出章节（拆集：按章分集）
    const novelFile = join(WORK, "hc12-novel.txt");
    writeFileSync(novelFile, NOVEL);
    await page.locator("input[type=file]").setInputFiles(novelFile);
    await expect(page.getByRole("button", { name: /第2章 茶棚/ })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("button", { name: /第1章 出城/ })).toBeVisible();
    await shot(page, "D04-upload-chapters");
    record("D04", "上传小说 TXT，按「第 N 章」识别出 2 章，默认按章分集", true);

    // D05 制作设置：资产方案选三视图设定板、作品名称，开始改编
    const name = `HC12 走查 ${new Date().toISOString().slice(11, 19).replace(/:/g, "")}`;
    await page.getByText("三视图设定板", { exact: false }).first().click();
    const nameInput = page.getByPlaceholder("作品名称");
    await nameInput.fill(name);
    await shot(page, "D05-settings");
    await page.getByRole("button", { name: "开始改编剧本与分镜" }).click();
    await page.waitForURL(/\/projects\/[0-9a-f]{32}/, { timeout: 60_000 });
    const projectId = new URL(page.url()).pathname.match(/projects\/([0-9a-f]{32})/)![1];
    const created = await api(token, "GET", `/dramas/${projectId}`);
    const assetMode = created.production?.settings?.assets?.mode;
    record("D05", "制作设置（三视图设定板、作品名称）→ 开始改编剧本与分镜", created.project?.name === name, `资产方案 ${assetMode}`);

    // D06 作品圣经 → 分集规划 → 剧本（演练网关回占位 JSON）
    const planned = await waitFor("剧本与分镜", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}`);
        const episodes = detail.episodes || [];
        return episodes.length >= 1 && episodes.every((e: any) => ["prompts", "review", "video", "render", "done"].includes(e.stage)) ? detail : undefined;
    }, 180_000);
    await page.reload();
    await expect(page.getByText("总进度").first()).toBeVisible({ timeout: 60_000 });
    await shot(page, "D06-overview");
    record("D06", "作品圣经 → 拆集 → 改编剧本（总览显示四个阶段进度）", true, `${planned.episodes.length} 集`);

    await tab(page, "剧本");
    await shot(page, "D07-script");
    const firstEpisode = planned.episodes[0];
    const episodeDetail = await api(token, "GET", `/dramas/${projectId}/episodes/${firstEpisode.id}`);
    record("D07", "剧本页：分集列表、镜头数、编辑原文/重新改编入口", episodeDetail.shots.length >= 3, `第 1 集 ${episodeDetail.shots.length} 镜`);

    // D08 设定：角色/道具/场景，生成全部参考图
    await tab(page, "资产");
    await expect(page.getByText(/角色\s*\d/).first()).toBeVisible();
    const castBefore = (await api(token, "GET", `/dramas/${projectId}/cast`)).cast as any[];
    const kinds = new Set(castBefore.map((c) => c.kind));
    await shot(page, "D08-assets");
    record("D08", "设定：角色 / 道具 / 场景", kinds.has("character") && kinds.has("scene"), [...kinds].join("、"));
    await page.getByRole("button", { name: "生成全部参考图" }).click();
    await page.waitForTimeout(800);
    const confirm = page.getByRole("button", { name: /^(确认|确定|开始生成|生成)/ }).last();
    if (await confirm.isVisible().catch(() => false)) await confirm.click();
    const castReady = await waitFor("参考图生成", async () => {
        const cast = (await api(token, "GET", `/dramas/${projectId}/cast`)).cast as any[];
        return cast.length && cast.every((c) => c.imageStatus === "ready") ? cast : undefined;
    }, 180_000);
    await page.reload();
    await tab(page, "资产");
    await page.waitForTimeout(1500);
    await shot(page, "D09-assets-images");
    record("D09", "生成全部参考图（三视图设定板方案）", true, `${castReady.length} 个设定全部出图`);

    // D10 锁定设定
    const character = castReady.find((c) => c.kind === "character")!;
    await api(token, "PATCH", `/dramas/${projectId}/cast/${character.id}`, { locked: true, revision: character.revision });
    const lockedCast = ((await api(token, "GET", `/dramas/${projectId}/cast`)).cast as any[]).find((c) => c.id === character.id);
    await page.reload();
    await tab(page, "资产");
    await shot(page, "D10-locked");
    record("D10", "锁定设定（锁定后批量重生成跳过）", lockedCast?.locked === true);

    // D11 分镜：修改一镜的动作描述
    const target = episodeDetail.shots[0];
    await api(token, "PATCH", `/dramas/${projectId}/shots/${target.id}`, { action: "城门前，晨光照在脸上（HC-12 修改）", revision: target.revision });
    const afterShot = (await api(token, "GET", `/dramas/${projectId}/episodes/${firstEpisode.id}`)).shots.find((s: any) => s.id === target.id);
    await tab(page, "片场");
    await shot(page, "D11-board");
    // 改镜头后本段提示词标记为「需要核对」（按设计），保存完整提示词后回到审阅。
    const conflicted = await waitFor("提示词待核对", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}/episodes/${firstEpisode.id}`);
        return detail.segments[0].promptStatus === "conflict" ? detail.segments[0] : undefined;
    }, 30_000, 1000);
    await api(token, "PATCH", `/dramas/${projectId}/episodes/${firstEpisode.id}/segments/0`, { videoPromptOverride: "城门前，晨光照在演练主角脸上，镜头缓缓推近（HC-12 修改）", expectedRevision: conflicted.revision });
    record("D11", "片场分镜：修改镜头内容 → 提示词标为待核对 → 保存提示词", String(afterShot?.action || "").includes("HC-12 修改"), `修改后提示词状态 ${conflicted.promptStatus}`);

    // D12 审阅：通过本集审阅
    await waitFor("本集进入审阅", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}`);
        return detail.episodes[0].stage === "review" ? detail : undefined;
    }, 120_000);
    await page.reload();
    await tab(page, "片场");
    await page.getByRole("button", { name: "通过本集审阅" }).click();
    await page.waitForTimeout(800);
    const approveConfirm = page.getByRole("dialog").getByRole("button", { name: /通过|确认|确定/ }).last();
    if (await approveConfirm.isVisible().catch(() => false)) await approveConfirm.click();
    const approved = await waitFor("审阅通过", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}`);
        return detail.episodes[0].approved ? detail : undefined;
    }, 30_000);
    await shot(page, "D12-approved");
    record("D12", "通过本集审阅", approved.episodes[0].approved === true);

    // D13 逐段视频：放行出片（花钱前的确认）→ 每段视频
    await api(token, "POST", `/dramas/${projectId}/media/release`, { target: "episodes", episodeIds: [firstEpisode.id] });
    const rendered = await waitFor("逐段视频", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}/episodes/${firstEpisode.id}`);
        if (detail.segments.some((s: any) => s.videoStatus === "failed")) throw new Error(`段视频失败：${detail.segments.map((s: any) => `${s.index}:${s.videoStatus}:${s.videoError || ""}`).join(" | ")}`);
        return detail.segments.length && detail.segments.every((s: any) => s.videoStatus === "ready") ? detail : undefined;
    }, 300_000, 3000);
    await page.reload();
    await tab(page, "片场");
    await shot(page, "D13-segment-videos");
    record("D13", "放行出片 → 逐段生成视频（演练网关 MP4）", true, `${rendered.segments.length} 段全部就绪`);

    // D14 首尾帧衔接：分镜表 3 段、逐段尾帧续接，出片后核对第 n 段首帧 = 第 n-1 段尾帧
    const chain = await api(token, "POST", "/dramas", {
        name: `HC12 衔接 ${Date.now()}`,
        chapters: [{ title: "第一集", text: "镜号,时长,画面,台词\n1,4,清晨的城门缓缓打开,\n2,4,少女背着行囊走出城门,\n3,4,她回头望向城楼," }],
        settings: { passthrough: true, videoContinuity: "tail_frame" },
        budgetMicrocredits: 0, start: false, sourceFormat: "storyboard", episodeMode: "chapter",
    });
    const chainId = chain.project.id;
    await api(token, "POST", `/dramas/${chainId}/start`);
    const chainEp = await waitFor("衔接作品分镜", async () => {
        const detail = await api(token, "GET", `/dramas/${chainId}`);
        const e = detail.episodes?.[0];
        return e?.stage === "review" && e.stats.segments >= 3 ? e : undefined;
    }, 60_000, 1000);
    await api(token, "POST", `/dramas/${chainId}/episodes/${chainEp.id}/approve`);
    await api(token, "POST", `/dramas/${chainId}/media/release`, { target: "episodes", episodeIds: [chainEp.id] });
    const chained = await waitFor("逐段尾帧续接出片", async () => {
        const detail = await api(token, "GET", `/dramas/${chainId}/episodes/${chainEp.id}`);
        if (detail.segments.some((s: any) => s.videoStatus === "failed")) throw new Error(`段视频失败：${detail.segments.map((s: any) => `${s.index}:${s.videoError || ""}`).join(" | ")}`);
        return detail.segments.length >= 3 && detail.segments.every((s: any) => s.videoStatus === "ready" && s.tailFrameResourceId) ? detail : undefined;
    }, 300_000, 3000);
    const links = chained.segments.slice(1).map((s: any, i: number) => s.request?.operation === "image_to_video" && s.request?.firstFrameResourceId === chained.segments[i].tailFrameResourceId);
    await page.goto(`/yingce-canvas/projects/${chainId}/e/${chainEp.id}`);
    await tab(page, "片场");
    await page.waitForTimeout(1500);
    await shot(page, "D14-continuity");
    record("D14", "首尾帧衔接（逐段尾帧续接：第 n 段首帧 = 第 n-1 段尾帧）", links.length === 2 && links.every(Boolean), `${chained.segments.length} 段；衔接 ${links.map((ok: boolean) => (ok ? "✓" : "✗")).join("")}；修复前第 2 段起报「服务器本地存储尚未配置服务器访问地址」`);
    await api(token, "DELETE", `/dramas/${chainId}`);

    // D15 成片页
    await waitFor("待合成", async () => {
        const detail = await api(token, "GET", `/dramas/${projectId}`);
        return ["render", "done"].includes(detail.episodes[0].stage) ? detail : undefined;
    }, 60_000);
    await page.goto(`/yingce-canvas/projects/${projectId}/e/${firstEpisode.id}`);
    await tab(page, "成片");
    await page.waitForTimeout(2500);
    await shot(page, "D15-final");
    record("D15", "成片页（时间线按段排好，本机合成/导出见 HC-15）", true);

    // D16 暂停 / 继续
    await api(token, "POST", `/dramas/${projectId}/pause`);
    const paused = await api(token, "GET", `/dramas/${projectId}`);
    await api(token, "POST", `/dramas/${projectId}/start`);
    const resumed = await api(token, "GET", `/dramas/${projectId}`);
    record("D16", "暂停 / 继续制作", paused.production.status === "paused" && resumed.production.status === "running");

    // D17 资产包导出
    const pkg = await fetch(`${BASE}/yingce-canvas/api/dramas/${projectId}/asset-package`, { method: "POST", headers: { Cookie: `huahua_canvas_token=${token}`, "Content-Type": "application/x-www-form-urlencoded" }, body: `episodeId=${firstEpisode.id}&media=1&prompts=1` });
    const pkgType = pkg.headers.get("content-type") || "";
    const pkgSize = (await pkg.arrayBuffer()).byteLength;
    record("D17", "导出资产包", pkg.ok && pkgSize > 0, `HTTP ${pkg.status} ${pkgType} ${pkgSize} 字节`);

    // D18 连续「采用为剧情段视频」×5 轮（HC-15 发现的 failed 且无原因）
    const adoptRounds: string[] = [];
    const clips = [0, 1, 2].map((i) => {
        const file = join(WORK, `adopt${i}.mp4`);
        execFileSync("ffmpeg", ["-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=540x960:rate=24:duration=4", "-f", "lavfi", "-i", `sine=frequency=${440 + i * 220}:duration=4`, "-c:v", "libvpx-vp9", "-b:v", "300k", "-deadline", "realtime", "-cpu-used", "8", "-pix_fmt", "yuv420p", "-c:a", "libopus", "-shortest", file]);
        return file;
    });
    let adoptOK = true;
    for (let round = 0; round < 5; round++) {
        const storyboard = "镜号,时长,画面,台词\n1,4,清晨的城门缓缓打开,\n2,4,少女背着行囊走出城门,我终于要出发了\n3,4,她回头望向城楼,再见了";
        const drama = await api(token, "POST", "/dramas", { name: `HC12 采用 ${Date.now()}`, chapters: [{ title: "第一集", text: storyboard }], settings: { passthrough: true }, budgetMicrocredits: 0, start: false, sourceFormat: "storyboard", episodeMode: "chapter" });
        const pid = drama.project.id;
        await api(token, "POST", `/dramas/${pid}/start`);
        const ep = await waitFor("直通分镜", async () => {
            const detail = await api(token, "GET", `/dramas/${pid}`);
            const e = detail.episodes?.[0];
            return e?.stage === "review" && e.stats.segments >= 3 ? e : undefined;
        }, 60_000, 1000);
        await api(token, "POST", `/dramas/${pid}/episodes/${ep.id}/approve`);
        const ids: string[] = [];
        for (const clip of clips) {
            const form = new FormData();
            form.append("kind", "video");
            form.append("durationMs", "4000");
            form.append("width", "540");
            form.append("height", "960");
            form.append("file", new Blob([readFileSync(clip)], { type: "video/mp4" }), "clip.mp4");
            const res = await fetch(`${BASE}/yingce-canvas/api/resources`, { method: "POST", headers: { Cookie: `huahua_canvas_token=${token}` }, body: form });
            ids.push((await res.json()).data.resource.id);
        }
        const adopted: string[] = [];
        for (const [index, resourceId] of ids.entries()) {
            try {
                const r = await api(token, "PUT", `/dramas/${pid}/episodes/${ep.id}/segments/${index}/video`, { resourceId, cascade: false });
                adopted.push(r.adopted ? "ok" : "no");
            } catch (error) {
                adopted.push(String(error).slice(0, 80));
            }
        }
        await sleep(4000);
        const detail = await api(token, "GET", `/dramas/${pid}/episodes/${ep.id}`);
        const states = detail.segments.map((s: any) => `${s.videoStatus}${s.videoError ? `(${s.videoError})` : ""}`);
        const ok = adopted.every((a) => a === "ok") && detail.segments.every((s: any) => s.videoStatus === "ready");
        adoptOK &&= ok;
        adoptRounds.push(`${round + 1}:${ok ? "ok" : `${adopted.join(",")} → ${states.join(",")}`}`);
        if (round === 4) {
            await page.goto(`/yingce-canvas/projects/${pid}/e/${ep.id}`);
            await tab(page, "片场");
            await shot(page, "D18-adopted");
        }
        await api(token, "DELETE", `/dramas/${pid}`);
    }
    record("D18", "连续「采用为剧情段视频」（3 段 × 5 轮，无重新采用兜底）", adoptOK, adoptRounds.join(" "));

    // D19 Agent 入口与「在画布中打开本集」
    await page.goto(`/yingce-canvas/projects/${projectId}`);
    await tab(page, "剧本");
    const openCanvas = page.getByRole("button", { name: "在画布中打开本集" });
    const canvasEntry = await openCanvas.isVisible().catch(() => false);
    record("D19", "剧本页「在画布中打开本集」入口", canvasEntry, "画布精修本身见 HC-10/HC-11");

    // D20 删除作品
    await api(token, "DELETE", `/dramas/${projectId}`);
    const list = await api(token, "GET", "/dramas?limit=100");
    const stillThere = (list.items || []).some((item: any) => (item.id || item.project?.id) === projectId);
    record("D20", "删除作品", !stillThere);

    writeFileSync(join(process.env.SHOT_DIR || WORK, "HC-12-results.json"), JSON.stringify({ results, pageErrors: errors, badResponses }, null, 2));
    console.log("pageErrors", JSON.stringify(errors));
    console.log("badResponses", JSON.stringify(badResponses));
    await context.close();
    expect(results.filter((r) => !r.ok).map((r) => r.id)).toEqual([]);
    expect(errors).toEqual([]);
});
