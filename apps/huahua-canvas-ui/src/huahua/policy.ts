// 花花画布对上游行为的集中覆盖：功能开关兜底、品牌外观、充值入口。
// 以后端 /features 为准；这里是前端兜底，后端忘了关的入口前端也不显示。
import type { PublicAppearance } from "@/services/api/appearance";
import type { FeatureAvailability } from "@/stores/use-user-store";
import { HUAHUA_BRAND, HUAHUA_LOGO } from "./brand";
import { openHuahuaRecharge, openHuahuaWallet } from "./wallet-events";
import { HUAHUA_SKIN } from "@/themes/huahua/skin";

/** 花花画布只用工具箱账号单点登录：注册、登录、密码、邮箱、手机号等账号界面都不在画布里出现。 */
export const HUAHUA_SSO_ONLY = true;

/** 积分与收入在花花积分账本里，引擎自己的余额、消耗、成本恒为 0：运行总览不显示这几项（HC-17）。 */
export const HUAHUA_CREDITS_EXTERNAL = true;

/**
 * 隐藏：上游欢迎页、用户自建渠道（含 Key 设置）、前台模型直连。
 * 注册、找回密码、登录界面由路由兜底隐藏（见 huahua/auth-gate.tsx）；充值与支付见 interceptWorkspaceWallet。
 */
export function applyHuahuaFeaturePolicy(features: FeatureAvailability): FeatureAvailability {
    return {
        ...features,
        welcomeEnabled: false,
        // HC-06：画布里的积分显示与生成前报价打开，数据来自花花账本（引擎 /wallet、/quote 已改读 core-engine）；
        // 引擎内部的上游积分仍关闭，不会重复扣费。
        creditsEnabled: true,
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
    // 只替换上游默认值：站长自己填的品牌名、slug、Logo 不动（不看 configured，后端没配置时返回的就是上游默认值）。
    if (UPSTREAM_BRAND_NAMES.has(next.brandName.trim())) next.brandName = HUAHUA_BRAND.name;
    if (UPSTREAM_BRAND_NAMES.has(next.seoTitle.trim()) || /影策/.test(next.seoTitle)) next.seoTitle = next.brandName;
    if (!next.seoDescription || /影策/.test(next.seoDescription)) next.seoDescription = next.brandName === HUAHUA_BRAND.name ? HUAHUA_BRAND.description : `${next.brandName}，面向 AI 影视与短剧创作的工作台。`;
    if (/影策/.test(next.footerCopyright)) next.footerCopyright = next.brandName === HUAHUA_BRAND.name ? HUAHUA_BRAND.copyright() : next.footerCopyright.replace(/影策/g, next.brandName);
    if (UPSTREAM_BRAND_SLUGS.has(next.brandSlug)) next.brandSlug = HUAHUA_BRAND.slug;
    if (!next.logoConfigured || isUpstreamLogo(next.logoUrl)) {
        next.logoUrl = HUAHUA_LOGO.medium;
        next.darkLogoUrl = HUAHUA_LOGO.medium;
        next.logoConfigured = true;
        next.darkLogoConfigured = true;
        next.logoFrameEnabled = false;
    }
    // 画布助手名：后端没配置时返回上游默认「影策」（Agent 悬浮形象的「打开/收起…」、输入框提示里会读出来）。
    if (next.canvas && UPSTREAM_BRAND_NAMES.has((next.canvas.agentName ?? "").trim())) next.canvas = { ...next.canvas, agentName: HUAHUA_BRAND.name };
    if (next.activeSkin.id === "classic") {
        next.activeSkin = HUAHUA_SKIN;
        next.skinId = HUAHUA_SKIN.id;
    }
    return next;
}

/**
 * 充值与支付：花花画布不开上游钱包与支付，积分统一走花花账本（HC-06）。
 * 「充值」类入口（tab=topup、存储空间）直接请宿主打开工具箱「充值中心」；其余钱包入口打开「花花积分」弹窗
 * （余额、近期消耗、去充值）。上游兑换码、签到不出现。返回 true 表示已接管。
 */
export function interceptWorkspaceWallet(detail: { tab?: string; category?: "all" | "credits" | "storage" } = {}): boolean {
    if (detail.tab === "topup" || detail.tab === "redeem" || detail.tab === "orders" || detail.category === "storage") {
        openHuahuaRecharge(detail.category ?? "credits");
    } else {
        openHuahuaWallet();
    }
    return true;
}

/** 功能开放页里锁定的开关（与引擎 internal/huahua/lockdown.go 的 lockedFeatures 一致）。 */
const LOCKED_FEATURES: Record<string, string> = {
    creditsEnabled: "积分统一走花花积分账本，画布里不单独开关。",
    teamsEnabled: "团队来自花花工具箱「会员中心 → 团队」，自动同步，始终可用。",
    customChannelsEnabled: "花花画布不支持用户自建渠道和自填 Key。",
    frontendModelsEnabled: "模型由花花站长后台「AI 服务 → 花花画布」统一配置。",
};

export function huahuaLockedFeature(key: string): string | undefined {
    return LOCKED_FEATURES[key];
}
