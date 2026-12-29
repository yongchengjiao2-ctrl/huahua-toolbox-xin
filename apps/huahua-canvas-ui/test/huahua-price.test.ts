import { beforeEach, describe, expect, test } from "bun:test";

import { applyHuahuaPriceState, HUAHUA_PRICE_CHANGED_REASON, HUAHUA_SEEN_QUOTES_HEADER, huahuaGenerationGuard, notifyHuahuaPriceError, releaseHuahuaPriceNotice, rememberHuahuaQuote, resetHuahuaPriceForTest } from "@/huahua/price";

const state = (over = {}) => ({ billingEnabled: true, epoch: 1, acked: true, version: "a", ...over });
const header = (url = "/tasks") => huahuaGenerationGuard("post", url).headers?.[HUAHUA_SEEN_QUOTES_HEADER];

describe("花花画布 · 不扣用户没看到的价格（HC-28）", () => {
    beforeEach(resetHuahuaPriceForTest);

    test("生成类提交带上显示过的报价，同一参数以最后显示的为准；其他请求不带", () => {
        rememberHuahuaQuote({ huahuaQuoteKey: "k1", amountMicrocredits: 0 });
        rememberHuahuaQuote({ huahuaQuoteKey: "k2", amountMicrocredits: 5 });
        rememberHuahuaQuote({ huahuaQuoteKey: "k1", amountMicrocredits: 6 });
        rememberHuahuaQuote({ amountMicrocredits: 9 });
        expect(header()).toBe("k2:5,k1:6");
        expect(header("/tasks/abc/retry")).toBe("k2:5,k1:6");
        expect(header("/tasks/quote")).toBeUndefined();
        expect(huahuaGenerationGuard("get", "/tasks")).toEqual({});
    });

    test("报价很多时只留最近的 40 条", () => {
        for (let i = 0; i < 60; i++) rememberHuahuaQuote({ huahuaQuoteKey: `k${i}`, amountMicrocredits: i });
        const items = header()!.split(",");
        expect(items.length).toBe(40);
        expect(items[39]).toBe("k59:59");
    });

    test("被拒绝后，确认之前本页所有生成都不发出（批量、自动连发也一样）", () => {
        notifyHuahuaPriceError("internal", "其他错误");
        expect(huahuaGenerationGuard("post", "/tasks").blocked).toBeUndefined();
        notifyHuahuaPriceError(HUAHUA_PRICE_CHANGED_REASON, "这次要用 6 积分", { requiredMicrocredits: 6_000_000 });
        rememberHuahuaQuote({ huahuaQuoteKey: "k1", amountMicrocredits: 6_000_000 }); // 报价已经自动刷新
        for (const url of ["/tasks", "/tasks/x/retry", "/agent/runs", "/workbench/tasks"]) expect(huahuaGenerationGuard("post", url).blocked).toContain("6 积分");
        releaseHuahuaPriceNotice();
        expect(header()).toBe("k1:6000000");
    });

    test("定时读到涨价要确认；笼统提示不盖掉具体金额；站长关掉收费后自动解除", () => {
        applyHuahuaPriceState(state());
        expect(huahuaGenerationGuard("post", "/tasks").blocked).toBeUndefined();
        notifyHuahuaPriceError(HUAHUA_PRICE_CHANGED_REASON, "这次要用 6 积分", { requiredMicrocredits: 6 });
        applyHuahuaPriceState(state({ epoch: 2, acked: false, version: "b" }));
        expect(huahuaGenerationGuard("post", "/tasks").blocked).toContain("6 积分");
        applyHuahuaPriceState(state({ billingEnabled: false, version: "c" }));
        expect(huahuaGenerationGuard("post", "/tasks").blocked).toBeUndefined();
        applyHuahuaPriceState(state({ epoch: 3, acked: false, version: "d" }));
        expect(huahuaGenerationGuard("post", "/tasks").blocked).toContain("积分收费已开启");
    });
});
