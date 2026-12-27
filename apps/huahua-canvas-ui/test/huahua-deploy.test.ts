import { describe, expect, test } from "bun:test";
import { fileURLToPath } from "node:url";

import { replaceBrandText, rewritePublicPaths } from "../build/huahua-deploy";

const publicDir = fileURLToPath(new URL("../public", import.meta.url));
const rewrite = (code: string) => rewritePublicPaths(code, "/yingce-canvas/", publicDir);

describe("花花画布 · public 根路径补前缀", () => {
    test("指向 public 文件的路径补上 /yingce-canvas", () => {
        expect(rewrite('a="/logo.svg"')).toBe('a="/yingce-canvas/logo.svg"');
        expect(rewrite("a=`/themes/longying-ink/assets-empty-1.webp`")).toBe("a=`/yingce-canvas/themes/longying-ink/assets-empty-1.webp`");
        expect(rewrite("a=`/short-drama-styles/${id}.jpg`")).toBe("a=`/yingce-canvas/short-drama-styles/${id}.jpg`");
        expect(rewrite("a=`/canvas/models/facecap.glb`")).toBe("a=`/yingce-canvas/canvas/models/facecap.glb`");
        expect(rewrite("a=`/welcome/credits.html#${id}`")).toBe("a=`/yingce-canvas/welcome/credits.html#${id}`");
        expect(rewrite('a="/inspirations/seedance.json"')).toBe('a="/yingce-canvas/inspirations/seedance.json"');
        expect(rewrite("b{mask:url(/logo.svg) center}")).toBe("b{mask:url(/yingce-canvas/logo.svg) center}");
        expect(rewrite('b{mask:url("/brand/huahua-logo-128.png")}')).toBe('b{mask:url("/yingce-canvas/brand/huahua-logo-128.png")}');
    });

    test("路由与接口路径不改", () => {
        for (const code of ["a=`/canvas/${id}`", 'a="/canvas"', 'a="/welcome"', 'a="/images/generations"', 'a="/assets/batch"', 'a="/settings?section=models"', "a=`/api/resources/${id}/file`"]) {
            expect(rewrite(code)).toBe(code);
        }
    });

    test("已有前缀或外链不重复处理", () => {
        for (const code of ['a="/yingce-canvas/logo.svg"', 'a="https://example.com/icons/a.svg"']) expect(rewrite(code)).toBe(code);
    });
});

describe("花花画布 · 品牌文案替换", () => {
    test("中文品牌替换且不出现重复词", () => {
        expect(replaceBrandText("与小影讨论、打开小影助手、小影制作助手")).toBe("与花花助手讨论、打开花花助手、花花制作助手");
        expect(replaceBrandText("在线影策画布、影策画布、影策工作台")).toBe("在线花花画布、花花画布、花花画布工作台");
    });

    test("外文 Yingce 只在 i18n 目录里替换", () => {
        expect(replaceBrandText('defaultAuthor: "Yingce creator"', true)).toBe('defaultAuthor: "HuahuaCanvas creator"');
        expect(replaceBrandText("%LOCALAPPDATA%\\YingceBridge\\bin", true)).toBe("%LOCALAPPDATA%\\YingceBridge\\bin");
        expect(replaceBrandText('ua = "Yingce/1.0"')).toBe('ua = "Yingce/1.0"');
    });
});
