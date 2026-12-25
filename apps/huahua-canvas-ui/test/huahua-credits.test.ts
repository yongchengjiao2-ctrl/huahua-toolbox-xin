import { describe, expect, test } from "bun:test";

import { applyHuahuaFeaturePolicy, interceptWorkspaceWallet } from "@/huahua/policy";
import { HUAHUA_INSUFFICIENT_EVENT, HUAHUA_INSUFFICIENT_REASON, HUAHUA_WALLET_OPEN_EVENT, notifyHuahuaApiError } from "@/huahua/wallet-events";
import { defaultFeatureAvailability } from "@/stores/use-user-store";

// bun test 没有 DOM：与 creation-task-recovery.test.ts 一样给一个最小的 window（事件 + window.open）。
if (typeof globalThis.window?.dispatchEvent !== "function") {
    const stub = Object.assign(new EventTarget(), { self: null as unknown, top: null as unknown, open: () => null, location: { href: "", origin: "http://127.0.0.1" } });
    stub.self = stub;
    stub.top = stub; // 不在 iframe 里：充值走 window.open
    Object.defineProperty(globalThis, "window", { configurable: true, value: stub });
}

function capture(type: string) {
    const seen: unknown[] = [];
    const handler = (e: Event) => seen.push((e as CustomEvent).detail ?? true);
    window.addEventListener(type, handler);
    return { seen, stop: () => window.removeEventListener(type, handler) };
}

describe("花花画布 · 积分统一（HC-06）", () => {
    test("画布显示积分与报价（数据来自花花账本），即使引擎内部积分关闭", () => {
        expect(applyHuahuaFeaturePolicy({ ...defaultFeatureAvailability, creditsEnabled: false }).creditsEnabled).toBe(true);
    });

    test("钱包入口打开花花积分弹窗；充值、兑换、存储入口交给工具箱充值中心", () => {
        const wallet = capture(HUAHUA_WALLET_OPEN_EVENT);
        const opened: string[] = [];
        const originalOpen = window.open;
        window.open = ((url?: string | URL) => {
            opened.push(String(url));
            return {} as Window;
        }) as typeof window.open;
        try {
            expect(interceptWorkspaceWallet()).toBe(true);
            expect(wallet.seen.length).toBe(1);
            interceptWorkspaceWallet({ tab: "topup", category: "credits" });
            interceptWorkspaceWallet({ tab: "redeem" });
            interceptWorkspaceWallet({ category: "storage" });
            expect(wallet.seen.length).toBe(1);
            expect(opened).toEqual(["/?tool=recharge-center", "/?tool=recharge-center", "/?tool=recharge-center"]);
        } finally {
            window.open = originalOpen;
            wallet.stop();
        }
    });

    test("后端返回余额不足时弹出「去充值」，其他错误不弹", () => {
        const insufficient = capture(HUAHUA_INSUFFICIENT_EVENT);
        notifyHuahuaApiError("internal", "系统处理失败");
        notifyHuahuaApiError(HUAHUA_INSUFFICIENT_REASON, "花花积分不足：本次生成需要 6 积分", { requiredMicrocredits: 6_000_000, availableMicrocredits: 1_000_000 });
        insufficient.stop();
        expect(insufficient.seen).toEqual([{ message: "花花积分不足：本次生成需要 6 积分", requiredMicrocredits: 6_000_000, availableMicrocredits: 1_000_000 }]);
    });
});

describe("花花画布 · 引擎资源地址补接口前缀", () => {
    test("/api/ 开头的签名地址补 /yingce-canvas 前缀，其它地址不动", async () => {
        const { withHuahuaApiPrefix } = await import("@/huahua/brand");
        const base = "/yingce-canvas/api";
        expect(withHuahuaApiPrefix("/api/public/resources/r1/file?expires=1&signature=s", base)).toBe("/yingce-canvas/api/public/resources/r1/file?expires=1&signature=s");
        expect(withHuahuaApiPrefix("/yingce-canvas/api/resources/r1/file", base)).toBe("/yingce-canvas/api/resources/r1/file");
        expect(withHuahuaApiPrefix("https://cdn.example.com/a.png", base)).toBe("https://cdn.example.com/a.png");
        expect(withHuahuaApiPrefix("/api/public/resources/r1/file", "/api")).toBe("/api/public/resources/r1/file");
    });
});
