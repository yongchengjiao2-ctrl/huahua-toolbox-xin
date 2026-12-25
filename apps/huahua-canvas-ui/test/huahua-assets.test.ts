import { afterEach, describe, expect, test } from "bun:test";

import { HUAHUA_ASSETS_BASE, huahuaAssetListUrl, huahuaUploadFileName, listHuahuaAssets, saveToHuahuaAssets, type HuahuaAsset } from "@/huahua/assets";
import { huahuaAssetToPickerItem } from "@/huahua/asset-picker-source";

const realFetch = globalThis.fetch;
afterEach(() => {
    globalThis.fetch = realFetch;
});

const sample: HuahuaAsset = { id: "ast_ima_1", name: "女主定妆", kind: "image", visibility: "local", shared: false, mine: true, width: 768, height: 1024, mediaUrl: "/yingce-canvas/hh-assets/media/ast_ima_1/f01", tags: ["女主"] };

describe("花花素材库 · 接口地址", () => {
    test("挂在画布前缀下（同源，带画布 Cookie）", () => {
        expect(HUAHUA_ASSETS_BASE).toBe("/yingce-canvas/hh-assets");
    });
    test("类型、范围、搜索、分页都交给服务端", () => {
        const url = new URL(huahuaAssetListUrl({ kind: "audio", scope: "mine", q: " 旁白 ", page: 3, pageSize: 20 }), "http://x");
        expect(url.pathname).toBe("/yingce-canvas/hh-assets/list");
        expect(Object.fromEntries(url.searchParams)).toEqual({ kind: "audio", scope: "mine", q: "旁白", page: "3", pageSize: "20" });
        const all = new URL(huahuaAssetListUrl({ kind: "all" }), "http://x");
        expect(all.searchParams.has("kind")).toBe(false);
        expect(all.searchParams.get("scope")).toBe("all");
    });
    test("读失败时给出服务端的中文错误", async () => {
        globalThis.fetch = (async () => new Response(JSON.stringify({ ok: false, error: "请从花花工具箱登录后再使用花花素材库" }), { status: 401 })) as unknown as typeof fetch;
        await expect(listHuahuaAssets()).rejects.toThrow("请从花花工具箱登录后再使用花花素材库");
    });
});

describe("花花素材库 · 存回", () => {
    test("生成结果没有文件名时按类型补扩展名", () => {
        expect(huahuaUploadFileName("一只 小猫", "image", "image/webp")).toBe("一只_小猫.webp");
        expect(huahuaUploadFileName("片段", "video", "")).toBe("片段.mp4");
        expect(huahuaUploadFileName("x", "audio", "audio/mpeg", "voice.wav")).toBe("voice.wav");
    });
    test("带上来源画布、节点、模型，默认只给自己", async () => {
        let sent: FormData | undefined;
        let url = "";
        globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
            url = String(input);
            sent = init?.body as FormData;
            return new Response(JSON.stringify({ ok: true, asset: { ...sample, name: "生成图" } }), { status: 201 });
        }) as unknown as typeof fetch;
        const asset = await saveToHuahuaAssets({ blob: new Blob([new Uint8Array([1, 2, 3])], { type: "image/png" }), kind: "image", name: "生成图", prompt: "小猫", model: "gpt-image-1", canvasId: "c-1", canvasName: "联调", nodeId: "image-1" });
        expect(url).toBe("/yingce-canvas/hh-assets/save");
        expect(asset.name).toBe("生成图");
        expect(sent?.get("visibility")).toBe("local");
        expect(sent?.get("model")).toBe("gpt-image-1");
        expect(sent?.get("canvasId")).toBe("c-1");
        expect(sent?.get("canvasName")).toBe("联调");
        expect(sent?.get("nodeId")).toBe("image-1");
        expect((sent?.get("file") as File).name).toBe("生成图.png");
    });
});

describe("花花素材库 · 选择器条目", () => {
    test("图片带缩略图，条目 id 不与本机素材冲突", () => {
        const item = huahuaAssetToPickerItem(sample);
        expect(item.id).toBe("huahua:ast_ima_1");
        expect(item.mediaKind).toBe("image");
        expect(item.imageUrl).toBe(sample.mediaUrl);
        expect(item.description).toContain("768×1024");
        expect(item.huahuaAsset).toBe(sample);
    });
    test("声音不拿音频地址当图片", () => {
        const item = huahuaAssetToPickerItem({ ...sample, kind: "audio", mine: false, shared: true, authorName: "花花官方", durationSec: 6.4 });
        expect(item.imageUrl).toBeUndefined();
        expect(item.kindLabel).toBe("声音");
        expect(item.description).toBe("花花官方 · 共享 · 6.4s");
    });
});

describe("花花画布 · 引擎资源地址补部署前缀", () => {
    test("/api/public/resources 补成 /yingce-canvas/api/…；根部署和绝对地址不变", async () => {
        const { huahuaPrefixEngineApiPath } = await import("@/services/api/resources");
        expect(huahuaPrefixEngineApiPath("/api/public/resources/abc/file?signature=x", "/yingce-canvas/api")).toBe("/yingce-canvas/api/public/resources/abc/file?signature=x");
        expect(huahuaPrefixEngineApiPath("/api/public/resources/abc/file", "/api")).toBe("/api/public/resources/abc/file");
        expect(huahuaPrefixEngineApiPath("/yingce-canvas/api/resources/abc/file", "/yingce-canvas/api")).toBe("/yingce-canvas/api/resources/abc/file");
        expect(huahuaPrefixEngineApiPath("/api/x", "/yingce-canvas/api/")).toBe("/yingce-canvas/api/x");
    });
});
