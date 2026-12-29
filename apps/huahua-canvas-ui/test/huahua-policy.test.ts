import { describe, expect, test } from "bun:test";

import { applyHuahuaAppearance, applyHuahuaFeaturePolicy } from "@/huahua/policy";
import { appUrl, stripAppBase } from "@/huahua/brand";
import { normalizePublicAppearance } from "@/stores/use-appearance-store";
import { defaultFeatureAvailability } from "@/stores/use-user-store";

describe("花花画布 · 功能开关兜底", () => {
    test("后端忘了关的入口前端也关掉", () => {
        const features = applyHuahuaFeaturePolicy({ ...defaultFeatureAvailability, welcomeEnabled: true, customChannelsEnabled: true, frontendModelsEnabled: true, shortDramaEnabled: true });
        expect(features.welcomeEnabled).toBe(false);
        expect(features.customChannelsEnabled).toBe(false);
        expect(features.frontendModelsEnabled).toBe(false);
        expect(features.shortDramaEnabled).toBe(true);
    });
});

describe("花花画布 · 外观", () => {
    test("上游默认品牌换成花花画布、小猫 Logo 与花花主题", () => {
        const appearance = normalizePublicAppearance({ brandName: "影策", brandSlug: "open-ai-canvas", logoUrl: "/logo.svg", configured: false });
        expect(appearance.brandName).toBe("花花画布");
        expect(appearance.brandSlug).toBe("huahua-canvas");
        expect(appearance.logoUrl).toMatch(/\/brand\/huahua-logo-128\.png$/);
        expect(appearance.logoConfigured).toBe(true);
        expect(appearance.activeSkin.id).toBe("huahua");
        expect(appearance.seoDescription).not.toContain("影策");
    });

    test("画布助手名：上游默认「影策」换成花花画布，站长自定义的名字不动（HC-10）", () => {
        const upstream = normalizePublicAppearance({ canvas: { agentName: "影策" } as never });
        expect(upstream.canvas?.agentName).toBe("花花画布");
        const custom = normalizePublicAppearance({ canvas: { agentName: "小花" } as never });
        expect(custom.canvas?.agentName).toBe("小花");
    });

    test("站长自定义的品牌、Logo 和皮肤保持不变", () => {
        const base = normalizePublicAppearance({});
        const custom = applyHuahuaAppearance({ ...base, brandName: "我的画布", brandSlug: "my-canvas", logoUrl: "/uploads/logo.png", logoConfigured: true, configured: true, activeSkin: { ...base.activeSkin, id: "longying-ink" } });
        expect(custom.brandName).toBe("我的画布");
        expect(custom.brandSlug).toBe("my-canvas");
        expect(custom.logoUrl).toBe("/uploads/logo.png");
        expect(custom.activeSkin.id).toBe("longying-ink");
    });
});

describe("花花画布 · 部署前缀工具", () => {
    test("测试环境没有 base 时原样返回", () => {
        expect(appUrl("/settings")).toBe(`${import.meta.env.BASE_URL?.replace(/\/+$/, "") ?? ""}/settings`);
        expect(stripAppBase("/canvas/abc")).toBe("/canvas/abc");
    });
});
