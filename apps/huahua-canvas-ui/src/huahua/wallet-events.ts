// HC-06 · 花花积分：前端事件与充值入口（不引入 antd / React，供 request.ts、policy.ts 这类底层模块使用）。
import { postToHost } from "./host-bridge";

/** 打开「花花积分」弹窗（余额 + 近期消耗 + 去充值）。 */
export const HUAHUA_WALLET_OPEN_EVENT = "huahua:wallet:open";
/** 生成被拦下：花花积分不足。detail = { message, requiredMicrocredits?, availableMicrocredits? } */
export const HUAHUA_INSUFFICIENT_EVENT = "huahua:credits:insufficient";
/** 后端在余额不足时返回的 reason（引擎 internal/huahua/credits.go）。 */
export const HUAHUA_INSUFFICIENT_REASON = "huahua_insufficient_credits";
/** 花花官方统一算力网关在画布引擎里的渠道 ID（internal/huahua/sync.go 固定值）。 */
export const HUAHUA_OFFICIAL_CHANNEL_ID = "CHANNEL_HUAHUA_OFFICIAL";
/** 宿主（工具箱）的充值中心地址：画布不在工具箱里打开时直接跳转。 */
export const HUAHUA_RECHARGE_URL = "/?tool=recharge-center";

export type HuahuaInsufficientDetail = { message: string; requiredMicrocredits?: number; availableMicrocredits?: number };

/** 打开花花工具箱「充值中心」：在工具箱里由宿主处理；独立打开时新窗口打开工具箱充值中心。 */
export function openHuahuaRecharge(category: "all" | "credits" | "storage" = "credits") {
    if (postToHost({ type: "huahua:open-recharge", category })) return;
    const opened = window.open(HUAHUA_RECHARGE_URL, "HuahuaRechargeCenter");
    if (!opened) window.location.href = HUAHUA_RECHARGE_URL;
}

export function openHuahuaWallet() {
    window.dispatchEvent(new CustomEvent(HUAHUA_WALLET_OPEN_EVENT));
}

let lastInsufficientAt = 0;

/** request.ts 在每个接口错误上调用：余额不足时弹出「花花积分不足」对话框（1 秒内只弹一次）。 */
export function notifyHuahuaApiError(reason: string | undefined, message: string, details?: unknown) {
    if (reason !== HUAHUA_INSUFFICIENT_REASON || typeof window === "undefined") return;
    const now = Date.now();
    if (now - lastInsufficientAt < 1000) return;
    lastInsufficientAt = now;
    const data = (details && typeof details === "object" ? details : {}) as Partial<HuahuaInsufficientDetail>;
    window.dispatchEvent(
        new CustomEvent<HuahuaInsufficientDetail>(HUAHUA_INSUFFICIENT_EVENT, {
            detail: { message, requiredMicrocredits: data.requiredMicrocredits, availableMicrocredits: data.availableMicrocredits },
        }),
    );
}
