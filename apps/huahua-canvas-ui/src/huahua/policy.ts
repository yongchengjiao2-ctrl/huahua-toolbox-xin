// 花花画布对上游行为的集中覆盖：功能开关兜底、品牌外观、充值入口。
// 以后端 /features 为准；这里是前端兜底，后端忘了关的入口前端也不显示。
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
 * 打开钱包时改为请宿主打开「充值中心」；宿主还没处理这个消息时给出提示。返回 true 表示已接管。
 */
export function interceptWorkspaceWallet(detail: { category?: "all" | "credits" | "storage" } = {}): boolean {
    postToHost({ type: "huahua:open-recharge", category: detail.category ?? "all" });
    // 动态加载：本模块被 use-user-store 引用，静态引入 antd 会把它拉进所有 store 的依赖里。
    void import("antd").then(({ message }) => message.info(`积分与充值请在${HUAHUA_BRAND.hostName}的「充值中心」办理`)).catch(() => undefined);
    return true;
}
