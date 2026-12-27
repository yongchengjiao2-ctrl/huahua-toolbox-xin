// HC-14：创作历史的取消按钮、插件清单品牌名、内置技能封面地址。
import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { replaceBrandDeep, withHuahuaApiPrefix } from "@/huahua/brand";
import { SkillShowcaseCover } from "@/pages/skills/skill-showcase-cover";
import { resultMediaUrls } from "@/pages/tasks/task-detail-modal";
import { TaskGridCard } from "@/pages/tasks/task-grid-card";
import { TaskListRow } from "@/pages/tasks/task-list-row";
import type { GenerationTask } from "@/services/api/task-center";
import { defaultConfig } from "@/stores/use-config-store";

const task = (patch: Partial<GenerationTask>): GenerationTask => ({ id: "t", type: "canvas_image", status: "queued", prompt: "样例", attempts: 1, createdAt: "2026-12-27T00:00:00Z", updatedAt: "2026-12-27T00:00:00Z", ...patch });
const noop = () => {};
const row = (item: GenerationTask) =>
    renderToStaticMarkup(<TaskListRow task={item} canvasById={new Map()} projectNameById={new Map()} effectiveConfig={defaultConfig} creditsEnabled={false} actingId="" onOpen={noop} onRetry={noop} onCancel={noop} onPreview={noop} />);
const card = (item: GenerationTask) => renderToStaticMarkup(<TaskGridCard task={item} effectiveConfig={defaultConfig} actingId="" onOpen={noop} onRetry={noop} onCancel={noop} />);

describe("创作历史取消任务", () => {
    test("还没提交到模型的任务可以取消", () => {
        for (const html of [row(task({ status: "queued" })), card(task({ status: "queued" }))]) {
            expect(html).toContain('aria-label="取消任务"');
            expect(html).not.toContain('aria-label="重试任务"');
        }
    });
    test("已提交上游、已结束的任务不显示取消", () => {
        for (const item of [task({ status: "running", providerRequestId: "up-1" }), task({ status: "succeeded" }), task({ status: "failed" }), task({ status: "cancelled" })]) {
            expect(row(item)).not.toContain('aria-label="取消任务"');
            expect(card(item)).not.toContain('aria-label="取消任务"');
        }
    });
});

test("插件清单里的上游品牌名换成花花画布，标识与地址不变", () => {
    expect(replaceBrandDeep({ id: "yingce-x", author: "OpenAI / 影策", n: 1, off: false, none: null, docs: [{ body: "在影策画布里" }] })).toEqual({ id: "yingce-x", author: "OpenAI / 花花画布", n: 1, off: false, none: null, docs: [{ body: "在花花画布里" }] });
});

test("技能封面：外链原样使用", () => {
    expect(renderToStaticMarkup(<SkillShowcaseCover variant="card" media={[{ type: "image", showcaseUri: "", showcaseUrl: "https://example.com/a.webp" }]} />)).toContain('src="https://example.com/a.webp"');
});

test("任务结果里的引擎资源地址能识别成可预览媒体", () => {
    const url = "/api/resources/abc123/file";
    expect(resultMediaUrls(JSON.stringify({ mode: "video", video: { url, resourceId: "abc123", storageKey: "resource:abc123" } }))).toEqual([withHuahuaApiPrefix(url)]);
    expect(withHuahuaApiPrefix(url, "/yingce-canvas/api")).toBe("/yingce-canvas/api/resources/abc123/file");
    expect(resultMediaUrls(JSON.stringify({ text: "见 /api/resources/abc123/file 说明" }))).toEqual([]);
});
