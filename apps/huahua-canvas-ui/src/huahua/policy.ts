// 花花画布对上游行为的集中覆盖：功能开关兜底、品牌外观、充值入口。
// 以后端 /features 为准；这里是前端兜底，后端忘了关的入口前端也不显示。
import { message } from "antd";

import type { PublicAppearance } from "@/services/api/appearance";
import type { FeatureAvailability } from "@/stores/use-user-store";
import { HUAHUA_BRAND, HUAHUA_LOGO } from "./brand";
import { postToHost } from "./host-bridge";
import { HUAHUA_SKIN } from "@/themes/huahua/skin";

/**
 * 隐藏：上游欢迎页、用户自建渠道（含 Key 设置）、前台模型直连。
 * 注册、找回密码、登录界面由路由兜底隐藏（见 huahua/auth-gate.tsx）；充值与支付见 interceptWorkspaceWallet。
 */
export function applyHuahuaFeaturePolicy(features: FeatureAvailability): FeatureAvailability {
    return {
        ...features,
        welcomeEnabled: false,
        customChannelsEnabled: false,
        frontendModelsEnabled: false,
    };
}

const UPSTREAM_BRAND_NAMES = new Set(["", "影策", "Yingce", "open-ai-canvas", "Open AI Canvas"]);
const UPSTREAM_BRAND_SLUGS = new Set(["", "open-ai-canvas", "yingce"]);

function isUpstreamLogo(url: string) {
    return !url || /(?:^|\/)logo\.svg(?:$|\?)/.test(url) || /\/brand\/huahua-face-\d+\.png$/.test(url);
}

/**
 * 外观：站点没有自定义时用花花品牌；后端返回的上游默认值（「影策」、/logo.svg）也换成花花。
 * 主题：没选皮肤（经典黑白）时默认用「花花」主题包。站长在后台自己选的皮肤和上传的 Logo 照常生效。
 */
export function applyHuahuaAppearance(appearance: PublicAppearance): PublicAppearance {
    const next = { ...appearance };
    if (!next.configured || UPSTREAM_BRAND_NAMES.has(next.brandName.trim())) {
        next.brandName = HUAHUA_BRAND.name;
        if (UPSTREAM_BRAND_NAMES.has(next.seoTitle.trim()) || /影策/.test(next.seoTitle)) next.seoTitle = HUAHUA_BRAND.name;
        if (!next.seoDescription || /影策/.test(next.seoDescription)) next.seoDescription = HUAHUA_BRAND.description;
        if (/影策/.test(next.footerCopyright)) next.footerCopyright = HUAHUA_BRAND.copyright();
    }
    if (!next.configured || UPSTREAM_BRAND_SLUGS.has(next.brandSlug)) next.brandSlug = HUAHUA_BRAND.slug;
    if (!next.logoConfigured || isUpstreamLogo(next.logoUrl)) {
        next.logoUrl = HUAHUA_LOGO.medium;
        next.darkLogoUrl = HUAHUA_LOGO.medium;
        next.logoConfigured = true;
        next.darkLogoConfigured = true;
        next.logoFrameEnabled = false;
    }
    if (next.activeSkin.id === "classic") {
        next.activeSkin = HUAHUA_SKIN;
        next.skinId = HUAHUA_SKIN.id;
    }
    return next;
}

/**
 * 充值与支付：花花画布不开上游钱包与支付，积分统一走花花账本（HC-06）。
 * 打开钱包时改为请宿主打开「充值中心」；宿主还没处理这个消息时给出提示。返回 true 表示已接管。
 */
export function interceptWorkspaceWallet(detail: { category?: "all" | "credits" | "storage" } = {}): boolean {
    postToHost({ type: "huahua:open-recharge", category: detail.category ?? "all" });
    void message.info(`积分与充值请在${HUAHUA_BRAND.hostName}的「充值中心」办理`);
    return true;
}
