// HC-28 · 涨价确认弹窗，以及已打开页面的价格刷新（每 10 秒、回到页面时、被服务端拒绝时）。
import { Button } from "antd";
import { useCallback, useEffect, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { http } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";
import { applyHuahuaPriceState, hideHuahuaPriceNotice, releaseHuahuaPriceNotice, useHuahuaPriceNotice, useHuahuaPriceVersion, type HuahuaPriceState } from "./price";

const POLL_MS = 10_000;
const readState = () => http.get<HuahuaPriceState>("/huahua/price-state");

export function HuahuaPriceNoticeHost() {
    const userId = useUserStore((state) => state.user?.id);
    const notice = useHuahuaPriceNotice();
    const version = useHuahuaPriceVersion();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!userId) return;
        let stopped = false;
        const refresh = () => {
            if (document.visibilityState === "hidden") return;
            // 读不到时保持现状，下次再读；真正扣费前服务端还会核对
            readState().then((state) => !stopped && applyHuahuaPriceState(state), () => undefined);
        };
        refresh();
        const timer = window.setInterval(refresh, POLL_MS);
        window.addEventListener("focus", refresh);
        document.addEventListener("visibilitychange", refresh);
        return () => {
            stopped = true;
            window.clearInterval(timer);
            window.removeEventListener("focus", refresh);
            document.removeEventListener("visibilitychange", refresh);
        };
    }, [userId]);

    useEffect(() => {
        if (version > 0) window.dispatchEvent(new CustomEvent("wallet:updated"));
    }, [version]);

    const confirm = useCallback(async () => {
        setBusy(true);
        setError("");
        try {
            const state = await readState();
            if (state.billingEnabled && !state.acked) await http.post("/huahua/price-ack", { epoch: state.epoch });
            releaseHuahuaPriceNotice();
        } catch (e) {
            setError(e instanceof Error ? e.message : "确认没有成功，请重试");
        } finally {
            setBusy(false);
        }
    }, []);

    return (
        <AppModal
            open={Boolean(notice)}
            onCancel={hideHuahuaPriceNotice}
            maskClosable={false}
            width={440}
            title="价格已更新"
            footer={
                <Button type="primary" loading={busy} onClick={() => void confirm()}>
                    知道了
                </Button>
            }
        >
            <div data-testid="huahua-price-notice">
                <p>{notice?.message}</p>
                <p>点「知道了」不会扣积分，也不会开始生成。要生成请再点一次生成按钮。</p>
                {error ? <p role="alert">{error}</p> : null}
            </div>
        </AppModal>
    );
}
