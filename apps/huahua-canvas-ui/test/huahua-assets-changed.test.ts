import { describe, expect, test } from "bun:test";

import { HUAHUA_ASSETS_CHANNEL, notifyHuahuaAssetsChanged } from "../src/huahua/host-bridge";

describe("HC-09b 素材库变化通知", () => {
    test("存回素材后经 BroadcastChannel 广播 huahua:assets-changed", async () => {
        const listener = new BroadcastChannel(HUAHUA_ASSETS_CHANNEL);
        const received = new Promise<unknown>((resolve) => {
            listener.onmessage = (event) => resolve(event.data);
        });
        notifyHuahuaAssetsChanged("asset_1", "video");
        const data = await Promise.race([received, new Promise((resolve) => setTimeout(() => resolve("timeout"), 2000))]);
        listener.close();
        expect(data).toEqual({ type: "huahua:assets-changed", assetId: "asset_1", kind: "video" });
    });
});
