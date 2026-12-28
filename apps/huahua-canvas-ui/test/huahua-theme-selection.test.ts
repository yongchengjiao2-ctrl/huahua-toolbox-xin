import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const read = (path: string) => readFileSync(new URL(path, import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

describe("花花主题的选中文字底色（HC-25）", () => {
    test("默认主题不再写命中所有元素的 ::selection，只提供颜色变量", () => {
        const theme = read("../src/themes/huahua/theme.css");
        expect(theme).not.toContain("::selection");
        expect(theme).toContain("--selection-background: color-mix(in srgb, var(--huahua-accent) 28%, transparent);");
    });

    test("全局 ::selection 优先读变量，其他皮肤仍用原来的颜色", () => {
        expect(read("../src/styles/globals.css")).toContain("background: var(--selection-background, color-mix(in srgb, var(--workspace-accent) 22%, transparent));");
    });
});
