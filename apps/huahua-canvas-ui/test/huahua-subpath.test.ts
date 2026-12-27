// HC-23：花花部署在子路径 /yingce-canvas 下，凡是拿地址和「/api/…」「路由路径」比较的地方都要认得带前缀的地址。
import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { withHuahuaApiPrefix } from "../src/huahua/brand";

const src = (file: string) => readFileSync(resolve(import.meta.dir, "../src", file), "utf8");
const regexIn = (file: string, marker: RegExp) => {
    const hit = src(file).match(marker);
    if (!hit) throw new Error(`${file} 里没找到要检查的正则`);
    return new RegExp(hit[1]);
};

describe("子路径部署", () => {
    test("画布封面拼图认得带前缀的引擎地址", () => {
        const pattern = regexIn("components/canvas/canvas-project-card.tsx", /return Boolean\(value && \/(.+)\/\.test\(value\)\)/);
        for (const url of ["/yingce-canvas/api/resources/a1/file", "/api/resources/a1/file", "https://cdn.example/a.png", "blob:x"]) expect(pattern.test(url)).toBe(true);
        for (const url of ["/canvas/abc", "javascript:alert(1)", "/a/b/api/x"]) expect(pattern.test(url)).toBe(false);
    });

    test("创作历史认得带前缀的稳定资源地址", () => {
        const pattern = regexIn("services/creation-history-media.ts", /fallback\.match\(\/(.+)\/\);/);
        expect("/yingce-canvas/api/resources/a1/file".match(pattern)?.[1]).toBe("a1");
        expect("/api/resources/a1/file?x=1".match(pattern)?.[1]).toBe("a1");
        expect("https://other.example/api/resources/a1/file".match(pattern)).toBeNull();
    });

    test("读浏览器地址的地方先去掉部署前缀", () => {
        expect(src("services/site-traffic.ts")).toContain("stripAppBase(location.pathname)");
        expect(src("components/canvas/canvas-cloud-agent-panel.tsx")).not.toMatch(/`\$\{window\.location\.pathname\}/);
    });

    test("只读分享、发现画布返回的地址整份补前缀", () => {
        for (const file of ["services/api/canvas-share.ts", "services/api/discover.ts"]) expect(src(file)).toContain(".then(withHuahuaApiPrefixDeep)");
        expect(withHuahuaApiPrefix("/api/public/canvas-shares/t/resources/r/file", "/yingce-canvas/api")).toBe("/yingce-canvas/api/public/canvas-shares/t/resources/r/file");
    });
});
