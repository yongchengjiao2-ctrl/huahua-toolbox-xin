import { afterEach, describe, expect, test } from "bun:test";

import { describeHuahuaResourceProgress, explainHuahuaResourceError, huahuaResourcePath, onHuahuaResourceNotice, withHuahuaResources, type HuahuaResourceNotice } from "../src/huahua/resource-download";

const originalFetch = globalThis.fetch;
const originalLocation = Object.getOwnPropertyDescriptor(globalThis, "location");
Object.defineProperty(globalThis, "location", { configurable: true, value: new URL("http://127.0.0.1:18790/yingce-canvas/canvas") });

function respond(body: unknown) {
    const urls: string[] = [];
    globalThis.fetch = (async (url: string) => {
        urls.push(String(url));
        return new Response(JSON.stringify(body));
    }) as unknown as typeof fetch;
    return urls;
}

afterEach(() => {
    globalThis.fetch = originalFetch;
});

describe("HC-19 大文件按需下载提示", () => {
    test("只认画布自己的静态文件", () => {
        expect(huahuaResourcePath("/yingce-canvas/lighting-presets/sunset.png?x=1")).toBe("lighting-presets/sunset.png");
        expect(huahuaResourcePath("/yingce-canvas/api/resources/1/file")).toBe("");
        expect(huahuaResourcePath("/yingce-canvas/hh-assets/media/1/2")).toBe("");
        expect(huahuaResourcePath("https://example.com/yingce.png")).toBe("");
    });

    test("下载失败换成中文原因，其他失败保持原样", async () => {
        const cause = new Error("wasm failed");
        const urls = respond({ state: "failed", message: "视频处理组件下载失败，请检查网络后重试" });
        const error = (await explainHuahuaResourceError(["/yingce-canvas/assets/a.wasm"], cause)) as Error;
        expect(error.message).toBe("视频处理组件下载失败，请检查网络后重试");
        expect(error.cause).toBe(cause);
        expect(urls).toEqual(["/yingce-canvas/hh-resources/status?path=assets%2Fa.wasm"]);
        respond({ state: "bundled" });
        expect(await explainHuahuaResourceError(["/yingce-canvas/assets/a.wasm"], cause)).toBe(cause);
    });

    test("超过 1 秒显示进度，完成后收起；很快完成时不查询", async () => {
        const notices: HuahuaResourceNotice[] = [];
        const stop = onHuahuaResourceNotice((notice) => notices.push(notice));
        const quick = respond({ state: "downloading", label: "视频处理组件", received: 50, total: 200 });
        expect(await withHuahuaResources(["/yingce-canvas/assets/a.wasm"], async () => 1)).toBe(1);
        expect(quick).toEqual([]);
        await withHuahuaResources(["/yingce-canvas/assets/a.wasm"], () => new Promise((resolve) => setTimeout(resolve, 1300)));
        stop();
        expect(notices).toEqual([{ type: "loading", content: "首次使用，正在下载视频处理组件 25%" }, { type: "done" }]);
        expect(describeHuahuaResourceProgress([{ state: "bundled" }, null])).toBe("");
    });
});

if (originalLocation) Object.defineProperty(globalThis, "location", originalLocation);
