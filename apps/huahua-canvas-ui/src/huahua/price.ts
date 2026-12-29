// HC-28 · 不扣用户没看到的价格。
//   - 页面每显示一次报价就记下来，提交生成时随请求带上；服务端发现实际要扣的更多就拒绝（huahua_price_changed）。
//   - 开始收费或涨价时弹窗说明。用户点「知道了」之前，本页所有生成（含批量、自动连发）都不会发出，避免拿着刚刷新的新报价自动通过。
// 这里不引入 React 组件和 http，供 request.ts 这类底层模块使用；弹窗与定时刷新在 price-notice.tsx。
import { useSyncExternalStore } from "react";

export const HUAHUA_PRICE_CHANGED_REASON = "huahua_price_changed";
export const HUAHUA_SEEN_QUOTES_HEADER = "X-Huahua-Seen-Quotes";
const MAX_SEEN = 40;

export type HuahuaPriceState = { billingEnabled: boolean; epoch: number; acked: boolean; version: string };
export type HuahuaPriceNotice = { message: string; requiredMicrocredits: number };

const seen = new Map<string, number>();
const listeners = new Set<() => void>();
let version = 0;
let serverVersion = "";
let notice: HuahuaPriceNotice | null = null;
let noticeVisible = false;

function emit() {
    for (const listener of listeners) listener();
}
function subscribe(listener: () => void) {
    listeners.add(listener);
    return () => void listeners.delete(listener);
}

/** 记下页面显示过的报价。最近用过的排在后面，超出上限先丢最旧的。 */
export function rememberHuahuaQuote(quote: unknown) {
    const q = quote as { huahuaQuoteKey?: string; amountMicrocredits?: number } | null;
    if (!q?.huahuaQuoteKey || !Number.isSafeInteger(q.amountMicrocredits)) return;
    seen.delete(q.huahuaQuoteKey);
    seen.set(q.huahuaQuoteKey, q.amountMicrocredits as number);
    for (const key of seen.keys()) {
        if (seen.size <= MAX_SEEN) break;
        seen.delete(key);
    }
}

const GENERATION_POST = /^\/(tasks|tasks\/[^/]+\/retry|workbench\/tasks|agent\/runs|agent\/runs\/[^/]+\/messages|creation-runs\/[^/]+\/execute)$/;

/** request.ts 在发请求前调用：生成类提交返回要带的请求头；还有没确认的涨价时返回提示，请求不发出。 */
export function huahuaGenerationGuard(method: string | undefined, url: string | undefined): { headers?: Record<string, string>; blocked?: string } {
    if (method?.toLowerCase() !== "post" || !GENERATION_POST.test((url || "").split("?")[0])) return {};
    if (notice) {
        noticeVisible = true;
        emit();
        return { blocked: notice.message };
    }
    return seen.size ? { headers: { [HUAHUA_SEEN_QUOTES_HEADER]: [...seen].map(([key, amount]) => `${key}:${amount}`).join(",") } } : {};
}

function raise(next: HuahuaPriceNotice) {
    // 已经有带具体金额的提示时，不要被笼统的提示盖掉
    if (!notice || next.requiredMicrocredits > 0) notice = next;
    noticeVisible = true;
}

/** request.ts 在接口报错时调用。 */
export function notifyHuahuaPriceError(reason: string | undefined, message: string, details?: unknown) {
    if (reason !== HUAHUA_PRICE_CHANGED_REASON) return;
    const required = (details as { requiredMicrocredits?: number } | null)?.requiredMicrocredits;
    raise({ message: message || "价格已更新，请确认后再生成", requiredMicrocredits: Number(required) || 0 });
    version += 1; // 让页面上的报价立刻刷新
    emit();
}

/** 定时读到的服务端价格状态。版本变了就刷新报价；还没确认过涨价就弹窗。 */
export function applyHuahuaPriceState(state: HuahuaPriceState) {
    const changed = Boolean(serverVersion) && serverVersion !== state.version;
    serverVersion = state.version;
    const mustAsk = state.billingEnabled && !state.acked;
    if (mustAsk && !notice) raise({ message: "积分收费已开启或价格已更新。之后的生成、画布助手和短剧制作会按页面显示的价格扣积分。", requiredMicrocredits: 0 });
    if (!state.billingEnabled) notice = null; // 站长又关掉了收费，不用再确认
    if (!notice) noticeVisible = false;
    if (changed) version += 1;
    if (changed || mustAsk || !state.billingEnabled) emit();
}

/** 用户点了「知道了」。 */
export function releaseHuahuaPriceNotice() {
    notice = null;
    noticeVisible = false;
    version += 1;
    emit();
}

/** 只关弹窗，不算确认：下次点生成会再弹。 */
export function hideHuahuaPriceNotice() {
    noticeVisible = false;
    emit();
}

const visibleNotice = () => (noticeVisible ? notice : null);
const currentVersion = () => version;

export function useHuahuaPriceNotice() {
    return useSyncExternalStore(subscribe, visibleNotice, visibleNotice);
}

/** 报价的刷新版本：放进取报价的 effect 依赖里，价格变化时已打开的页面会重新取报价。 */
export function useHuahuaPriceVersion() {
    return useSyncExternalStore(subscribe, currentVersion, currentVersion);
}

/** 仅供测试。 */
export function resetHuahuaPriceForTest() {
    seen.clear();
    version = 0;
    serverVersion = "";
    notice = null;
    noticeVisible = false;
}
