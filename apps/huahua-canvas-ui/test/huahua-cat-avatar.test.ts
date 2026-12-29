import { expect, test } from "bun:test";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { isLegacyMascotFile, rewritePublicPaths } from "../build/huahua-deploy";
import { HUAHUA_CAT_CHOICE, HUAHUA_CAT_ID, HUAHUA_CAT_IMAGE, huahuaCatHeight, isHuahuaCat, withHuahuaDefaultAvatar } from "../src/huahua/cat-avatar";
import { AGENT_AVATAR_PRESETS, DEFAULT_CANVAS_APPEARANCE } from "../src/lib/canvas/agent-appearance";
import { resolvePersonalCanvasAppearance } from "../src/stores/use-appearance-preferences-store";

const publicDir = resolve(import.meta.dir, "../public");

test("没改过形象时显示花花小猫，上传过或选过别的不变", () => {
    expect(isHuahuaCat(withHuahuaDefaultAvatar(DEFAULT_CANVAS_APPEARANCE))).toBe(true);
    for (const own of [
        { ...DEFAULT_CANVAS_APPEARANCE, avatarBundleResourceId: "site-bundle" },
        { ...DEFAULT_CANVAS_APPEARANCE, avatarType: "orb" as const },
        { ...DEFAULT_CANVAS_APPEARANCE, avatarType: "live2d" as const, live2dResourceId: "m", live2dEntry: "a.model3.json" },
    ])
        expect(withHuahuaDefaultAvatar(own)).toBe(own);
    const robot = withHuahuaDefaultAvatar(resolvePersonalCanvasAppearance(DEFAULT_CANVAS_APPEARANCE, "preset:robot"));
    expect(robot.avatarImage).toBe("/doll/presets/robot.webp");
});

test("小猫排在可选形象第一个，其他形象都保留", () => {
    expect(AGENT_AVATAR_PRESETS.map((preset) => preset.id)).toEqual([HUAHUA_CAT_ID, "bluefox", "orangecat", "robot", "whitefox"]);
    expect(AGENT_AVATAR_PRESETS[0].image).toBe(HUAHUA_CAT_IMAGE);
    expect(isHuahuaCat(resolvePersonalCanvasAppearance({ ...DEFAULT_CANVAS_APPEARANCE, avatarBundleResourceId: "site" }, HUAHUA_CAT_CHOICE))).toBe(true);
    expect(huahuaCatHeight(220)).toBe(132);
});

test("小猫图是带透明通道的 WebP，部署前缀会补上", () => {
    const file = resolve(publicDir, `.${HUAHUA_CAT_IMAGE}`);
    const bytes = readFileSync(file);
    expect(bytes.subarray(8, 12).toString()).toBe("WEBP");
    expect(bytes.subarray(12, 16).toString()).toBe("VP8X");
    expect(bytes[20] & 0x10).toBe(0x10);
    expect(rewritePublicPaths(`"${HUAHUA_CAT_IMAGE}"`, "/yingce-canvas/", publicDir)).toBe(`"/yingce-canvas${HUAHUA_CAT_IMAGE}"`);
});

test("蓝发小人的视频、占位图和清单不进产物，可选形象保留", () => {
    const removed = readdirSync(resolve(publicDir, "doll")).filter(isLegacyMascotFile);
    expect(removed).toHaveLength(14);
    expect(removed.every((name) => existsSync(resolve(publicDir, "doll", name)))).toBe(true);
    expect(isLegacyMascotFile("presets")).toBe(false);
    expect(isLegacyMascotFile("bluefox.webp")).toBe(false);
});
